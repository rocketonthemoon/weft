package remote

import (
	"path"
	"regexp"
	"strings"

	"github.com/rocketonthemoon/weft/internal/agent"
)

const redactedToken = "[REDACTED]"

var (
	rePEMBlock = regexp.MustCompile(`(?s)-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----.*?(?:-----END [A-Z0-9 ]*PRIVATE KEY-----|$)`)
	reAWSKey   = regexp.MustCompile(`\b(?:AKIA|ASIA)[0-9A-Z]{16}\b`)
	reGitHub   = regexp.MustCompile(`\b(?:gh[pousr]_[A-Za-z0-9_]{20,}|github_pat_[A-Za-z0-9_]{20,})\b`)
	reOpenAI   = regexp.MustCompile(`\bsk-(?:ant-|proj-)?[A-Za-z0-9_-]{16,}\b`)
	reStripe   = regexp.MustCompile(`\b(?:sk|pk|rk)_(?:live|test)_[A-Za-z0-9]{16,}\b`)
	reSlack    = regexp.MustCompile(`\bxox[baprs]-[A-Za-z0-9-]{10,}\b`)
	reBearer   = regexp.MustCompile(`(?i)(\bBearer\s+)[A-Za-z0-9._~+/=-]{12,}`)
	reKVSecret = regexp.MustCompile(`(?i)(\b(?:api[_-]?key|secret|token|password|passwd|client[_-]?secret|access[_-]?key|private[_-]?key)\b\s*[:=]\s*["']?)([^\s"',;}\]]{6,})`)
	reURLAuth  = regexp.MustCompile(`(https?://)[^/@\s:]+:[^/@\s]+@`)
	reURLQuery = regexp.MustCompile(`(?i)([?&](?:token|access_token|api_key|apikey|key|secret|sig|signature|password|passwd|auth)=)([^&\s"'#]+)`)
)

// IsRiskyPath mirrors agent.riskyWorktreePaths secret file heuristics and adds common credential files.
func IsRiskyPath(p string) bool {
	clean := strings.ReplaceAll(p, "\\", "/")
	base := strings.ToLower(path.Base(clean))
	if (base == ".env" || strings.HasPrefix(base, ".env.")) &&
		base != ".env.example" && base != ".env.sample" && base != ".env.template" {
		return true
	}
	if strings.HasSuffix(base, ".pem") || strings.HasSuffix(base, ".key") ||
		strings.HasSuffix(base, ".p12") || strings.HasSuffix(base, ".pfx") ||
		strings.HasSuffix(base, ".jks") || strings.HasSuffix(base, ".keystore") {
		return true
	}
	switch base {
	case "id_rsa", "id_ed25519", "id_dsa", "id_ecdsa",
		"credentials.json", ".npmrc", ".pypirc", ".netrc", "kubeconfig":
		return true
	}
	return false
}

// RedactText always applies agent.Plain to neutralize invisible/bidi characters, and when enabled scrubs common secret
// formats (AWS, GitHub, OpenAI/Anthropic, Stripe, Slack, Bearer, PEM, key=/token=/password=/secret=, URL userinfo & query tokens).
func RedactText(s string, enabled bool) (string, bool) {
	out := agent.Plain(s)
	if !enabled || out == "" {
		return out, false
	}
	redacted := false
	replace := func(re *regexp.Regexp, repl string) {
		next := re.ReplaceAllString(out, repl)
		if next != out {
			out = next
			redacted = true
		}
	}
	replace(rePEMBlock, "[REDACTED PRIVATE KEY]")
	replace(reAWSKey, redactedToken)
	replace(reGitHub, redactedToken)
	replace(reOpenAI, redactedToken)
	replace(reStripe, redactedToken)
	replace(reSlack, redactedToken)
	replace(reBearer, "${1}"+redactedToken)
	replace(reKVSecret, "${1}"+redactedToken)
	replace(reURLAuth, "${1}"+redactedToken+"@")
	replace(reURLQuery, "${1}"+redactedToken)
	return out, redacted
}

// ClampDiffLines constrains maxLines to the allowed range.
func ClampDiffLines(n int) int {
	if n == 0 {
		return DefaultMaxDiffLines
	}
	if n < MinMaxDiffLines {
		return MinMaxDiffLines
	}
	if n > MaxMaxDiffLines {
		return MaxMaxDiffLines
	}
	return n
}

// RedactDiff masks risky secret files entirely, redacts secrets in patch text, and truncates to maxLines.
func RedactDiff(filePath, patch string, maxLines int, enabled bool) (out string, redacted bool, truncated bool) {
	if enabled && IsRiskyPath(filePath) {
		return "[redacted: sensitive file path]", true, false
	}
	out, redacted = RedactText(patch, enabled)
	limit := ClampDiffLines(maxLines)
	if out == "" {
		return "", redacted, false
	}
	lines := strings.Split(out, "\n")
	if len(lines) > limit {
		lines = lines[:limit]
		out = strings.Join(lines, "\n") + "\n… (truncated)"
		truncated = true
	}
	return out, redacted, truncated
}
