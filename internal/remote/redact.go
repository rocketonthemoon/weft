package remote

import (
	"bufio"
	"errors"
	"io"
	"regexp"
	"slices"
	"strings"

	"github.com/rocketonthemoon/weft/internal/agent"
	"github.com/rocketonthemoon/weft/internal/safe"
)

const redactedToken = "[REDACTED]"

// secretNames end the names of settings that hold a secret: token, DB_PASSWORD, "clientSecret".
const secretNames = `(?:api[_-]?key|secret|token|password|passwd|passphrase|access[_-]?key|private[_-]?key)`

const gives = `\s*(?::=|=>|[:=])\s*`

var (
	rePEMBlock = regexp.MustCompile(`(?s)-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----.*?(?:-----END [A-Z0-9 ]*PRIVATE KEY-----|$)`)
	rePEMEnd   = regexp.MustCompile(`-----END [A-Z0-9 ]*PRIVATE KEY-----`)
	// What is a secret by its looks.
	reTokens = []*regexp.Regexp{
		regexp.MustCompile(`\b(?:AKIA|ASIA)[0-9A-Z]{16}\b`),                                    // AWS
		regexp.MustCompile(`\b(?:gh[pousr]_[A-Za-z0-9_]{20,}|github_pat_[A-Za-z0-9_]{20,})\b`), // GitHub
		regexp.MustCompile(`\bsk-(?:ant-|proj-)?[A-Za-z0-9_-]{16,}\b`),                         // OpenAI, Anthropic
		regexp.MustCompile(`\b(?:sk|pk|rk)_(?:live|test)_[A-Za-z0-9]{16,}\b`),                  // Stripe
		regexp.MustCompile(`\bxox[baprs]-[A-Za-z0-9-]{10,}\b`),                                 // Slack
		regexp.MustCompile(`\bAIza[0-9A-Za-z_-]{35}`),                                          // Google
		regexp.MustCompile(`\bglpat-[A-Za-z0-9_-]{20,}`),                                       // GitLab
		regexp.MustCompile(`\b(?:npm|hf)_[A-Za-z0-9]{30,}\b`),                                  // npm, Hugging Face
		regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{8,}\.eyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]+`),     // a signed token (JWT)
	}
	reBearer   = regexp.MustCompile(`(?i)((?:\bAuthorization["']?\s*[:=]\s*["']?)?\bBearer\s+)([A-Za-z0-9._~+/=-]{12,})`)
	reBasic    = regexp.MustCompile(`(?i)(\bAuthorization["']?\s*[:=]\s*["']?Basic\s+)([A-Za-z0-9+/=_-]{6,})`)
	reURLAuth  = regexp.MustCompile(`(?i)(\b[a-z][a-z0-9+.-]*://)([^/@\s:"']*:[^/@\s"']+)@`)
	reURLQuery = regexp.MustCompile(`(?i)([?&](?:token|access_token|api_key|apikey|key|secret|sig|signature|password|passwd|auth)=)([^&\s"'#]+)`)
	// What is a secret by its name. A longer name such as maxToken counts if words are set apart in it, or if a text in quotes follows.
	reNamed = []*regexp.Regexp{
		regexp.MustCompile(`(?i)([a-z0-9_.-]*` + secretNames + `["']?` + gives + `")([^"\r\n]{6,})`),
		regexp.MustCompile(`(?i)([a-z0-9_.-]*` + secretNames + `["']?` + gives + `')([^'\r\n]{6,})`),
		regexp.MustCompile(`(?i)(\b(?:_?auth|(?:[a-z0-9]+[_-])*)` + secretNames + `\b` + gives + `["']?)([^\s"',;}\]]{6,})`),
	}
	reSecretName = regexp.MustCompile(`(?i)` + secretNames + `$`)
)

// IsRiskyPath reports whether a file usually holds secrets: keys, sign-ins, settings with passwords, and all that is git's own.
func IsRiskyPath(p string) bool {
	return safe.InGit(strings.ToLower(strings.ReplaceAll(p, "\\", "/"))) || safe.HoldsSecrets(p)
}

// IsSecretName reports whether a setting of that name holds a secret.
func IsSecretName(name string) bool { return reSecretName.MatchString(name) }

// RedactText always applies agent.Plain to neutralize invisible/bidi characters, and when enabled scrubs common secret
// formats: known kinds of keys and tokens, sign-ins in addresses and headers, and what a name such as DB_PASSWORD gives.
func RedactText(s string, enabled bool) (string, bool) {
	out := agent.Plain(s)
	if !enabled || out == "" {
		return out, false
	}
	return hideSecrets(out)
}

// RedactAsked is RedactText for what a person is asked to allow. whole says that nothing but a secret was hidden. If it is
// false, something else may be behind the sign, such as another command, and nobody can allow what they don't see.
// In a command of a shell more counts than in a file: there the word behind "TOKEN= " is a program.
func RedactAsked(s string, enabled, command bool) (out string, whole bool) {
	out = agent.Plain(s)
	if !enabled || out == "" {
		return out, true
	}
	h := hider{command: command}
	out, _ = h.hide(out)
	return out, !h.more
}

// hider takes secrets out of a text. more is set if it took out something that can be more than a secret.
type hider struct{ command, more bool }

var (
	// A value that only points to a secret, and holds code: $(gh auth token), ${TOKEN}, $TOKEN. It is no secret itself.
	reCode = regexp.MustCompile("^(?:`|\\$\\(|\\$\\{|\\$[A-Z_][A-Z0-9_]*(?:[^A-Za-z0-9_]|$))")
	// What can't be anything but a value, in a shell and elsewhere.
	rePlainWord  = regexp.MustCompile(`^[A-Za-z0-9_+=:@%-][A-Za-z0-9._~+/=:@%-]*$`)
	rePlainValue = regexp.MustCompile("^[^$`'\"\\\\;|&<>(){}\\[\\]\r\n]+$")
)

// sign is what stands for the value behind a prefix such as "token=".
func (h *hider) sign(prefix, value string) string {
	gap := prefix[strings.LastIndexAny(prefix, ":=>")+1:]
	switch {
	case strings.Contains(prefix, "\n"):
		h.more = true
	case h.command && reBearerWord.MatchString(prefix) && !reSignIn.MatchString(prefix): // it can be the name of a file here
		h.more = true
	case h.command && (!rePlainWord.MatchString(value) || strings.Contains(value, "..")):
		h.more = true
	case h.command && !strings.HasSuffix(strings.TrimRight(prefix, " \t"), ":") && strings.TrimLeft(gap, " \t") != gap && !reSignIn.MatchString(prefix):
		h.more = true
	case !h.command && !rePlainValue.MatchString(value):
		h.more = true
	}
	return redactedToken
}

var (
	reBearerWord = regexp.MustCompile(`(?i)\bBearer\s+$`)
	reSignIn     = regexp.MustCompile(`(?i)Authorization["']?\s*[:=]\s*["']?(?:Bearer|Basic)\s+$`)
)

// secretHints are in every line that any of the patterns finds something in. Most lines have none, and looking for these is fast.
var secretHints = []string{"key", "secret", "token", "passw", "passphrase", "auth", "bearer", "://", "sig", "akia", "asia", "gh", "sk-",
	"_live_", "_test_", "xox", "aiza", "glpat-", "npm_", "hf_", "eyj"}

func hideSecrets(s string) (string, bool) { return new(hider).hide(s) }

func (h *hider) hide(s string) (string, bool) {
	s0 := s
	s = rePEMBlock.ReplaceAllStringFunc(s, func(string) string {
		h.more = true // between its first and its last line can be anything
		return "[REDACTED PRIVATE KEY]"
	})
	var b strings.Builder
	cold, hot := 0, -1 // where the lines start that hold nothing, and where those start that may
	for at := 0; at < len(s); {
		end := len(s)
		if i := strings.IndexByte(s[at:], '\n'); i >= 0 {
			end = at + i + 1
		}
		line := strings.ToLower(s[at:end])
		switch hint := slices.ContainsFunc(secretHints, func(h string) bool { return strings.Contains(line, h) }); {
		case hint && hot < 0:
			b.WriteString(s[cold:at])
			hot = at
		case !hint && hot >= 0 && strings.TrimSpace(line) != "": // the value can stand below its name
			b.WriteString(h.hideInLines(s[hot:end]))
			cold, hot = end, -1
		}
		at = end
	}
	if hot >= 0 {
		b.WriteString(h.hideInLines(s[hot:]))
	} else {
		b.WriteString(s[cold:])
	}
	return b.String(), b.String() != s0
}

func (h *hider) hideInLines(out string) string {
	for _, re := range reTokens {
		out = re.ReplaceAllString(out, redactedToken)
	}
	for _, re := range append([]*regexp.Regexp{reBearer, reBasic, reURLQuery, reURLAuth}, reNamed...) {
		out = re.ReplaceAllStringFunc(out, func(all string) string {
			m := re.FindStringSubmatch(all)
			if m == nil || strings.HasPrefix(m[2], "[REDACTED") || reCode.MatchString(m[2]) {
				return all
			}
			return m[1] + h.sign(m[1], m[2]) + all[len(m[1])+len(m[2]):]
		})
	}
	return out
}

// copyHidden copies a text without its secrets. It can be very long, so it goes in pieces of whole lines.
func copyHidden(w io.Writer, from io.Reader) error {
	const piece = 1 << 20
	r := bufio.NewReaderSize(from, 64<<10)
	var b strings.Builder
	flush := func() error {
		out, _ := hideSecrets(b.String())
		b.Reset()
		_, err := io.WriteString(w, out)
		return err
	}
	inKey := false // a private key takes many lines, and can go on over the end of a piece
	for {
		line, err := r.ReadString('\n')
		if inKey {
			if at := rePEMEnd.FindStringIndex(line); at != nil {
				line, inKey = line[at[1]:], false
			} else {
				line = ""
			}
		}
		if strings.Contains(line, "PRIVATE KEY-----") {
			line, _ = hideSecrets(line)
			inKey = strings.HasSuffix(line, "[REDACTED PRIVATE KEY]")
		}
		b.WriteString(line)
		if b.Len() >= piece || err != nil {
			if err := flush(); err != nil {
				return err
			}
		}
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
	}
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
