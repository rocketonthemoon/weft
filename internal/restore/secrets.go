package restore

import (
	"path"
	"strings"
)

var secretDirs = []string{".ssh", ".aws", ".kube", ".docker"}

var privateKeyPrefixes = []string{"id_rsa", "id_ed25519", "id_ecdsa", "id_dsa"}

var envTemplateNames = []string{".env.example", ".env.sample", ".env.template", ".env.dist"}

func normalizeSlashLower(name string) string {
	s := strings.ToLower(strings.ReplaceAll(name, "\\", "/"))
	s = strings.TrimPrefix(s, "/")
	return path.Clean(s)
}

// IsSecretDirOrKey reports whether name is inside a credential directory or is a private key file.
// Public keys (*.pub) outside credential directories are not excluded. Matching is case-insensitive
// and slash-normalized.
func IsSecretDirOrKey(name string) bool {
	norm := normalizeSlashLower(name)
	if norm == "." || norm == "" {
		return false
	}
	parts := strings.Split(norm, "/")
	for i, seg := range parts {
		for _, dir := range secretDirs {
			if seg == dir {
				return true
			}
		}
		if seg == ".config" && i+1 < len(parts) && parts[i+1] == "gcloud" {
			return true
		}
	}
	base := parts[len(parts)-1]
	if strings.HasSuffix(base, ".pub") {
		return false
	}
	if strings.HasSuffix(base, ".pem") || strings.HasSuffix(base, ".key") {
		return true
	}
	for _, prefix := range privateKeyPrefixes {
		if base == prefix || strings.HasPrefix(base, prefix+".") {
			return true
		}
	}
	return false
}

// IsEnvFile reports whether name's basename is .env or .env.*, excluding common non-secret templates
// (.env.example, .env.sample, .env.template, .env.dist). Matching is case-insensitive and slash-normalized.
func IsEnvFile(name string) bool {
	norm := normalizeSlashLower(name)
	if norm == "." || norm == "" {
		return false
	}
	base := path.Base(norm)
	for _, tpl := range envTemplateNames {
		if base == tpl {
			return false
		}
	}
	return base == ".env" || strings.HasPrefix(base, ".env.")
}
