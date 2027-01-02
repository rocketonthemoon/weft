package safe

import (
	"slices"
	"strings"
)

var (
	secretDirs  = []string{".ssh", ".aws", ".gnupg", ".kube", ".docker", ".azure", ".password-store"}
	secretBelow = []string{".config/gh", ".config/gcloud", ".config/op"}
	secretFiles = []string{"credentials", "credentials.json", ".credentials.json", ".credentials", ".git-credentials",
		".npmrc", ".pypirc", ".netrc", "_netrc", ".pgpass", ".my.cnf", ".htpasswd", ".envrc", ".dev.vars", "kubeconfig",
		"secrets.yml", "secrets.yaml", "secrets.json", "secrets.toml", "service-account.json", "serviceaccount.json", "service_account.json"}
	secretKeys = []string{"id_rsa", "id_ed25519", "id_dsa", "id_ecdsa"}
	secretEnds = []string{".pem", ".key", ".p12", ".pfx", ".jks", ".keystore", ".kdbx", ".kdb", ".ppk", ".tfstate", ".tfstate.backup", ".tfvars"}
	// A copy of a file with secrets has them too.
	copyEnds = []string{".bak", ".backup", ".old", ".orig", ".save", ".copy", "~"}
)

// HoldsSecrets reports whether a file usually holds secrets by its name: keys, sign-ins and settings with passwords.
// It is the one list for all of weft.
func HoldsSecrets(name string) bool {
	clean := strings.ToLower(strings.ReplaceAll(name, "\\", "/"))
	parts := strings.Split(clean, "/")
	for i, part := range parts { // Windows reads "id_rsa." and "id_rsa:x" as the same file
		part, _, _ = strings.Cut(part, ":")
		parts[i] = strings.TrimRight(part, ". ")
	}
	base, dirs := parts[len(parts)-1], parts[:len(parts)-1]
	for _, end := range copyEnds {
		if cut := strings.TrimSuffix(base, end); cut != "" {
			base = cut
		}
	}
	if base == ".env" || strings.HasPrefix(base, ".env.") {
		return !slices.Contains([]string{".env.example", ".env.sample", ".env.template", ".env.dist"}, base)
	}
	key := slices.ContainsFunc(secretKeys, func(k string) bool {
		return base == k || strings.HasPrefix(base, k+".") && !strings.HasSuffix(base, ".pub")
	})
	below := "/" + strings.Join(dirs, "/") + "/"
	return key || slices.Contains(secretFiles, base) ||
		slices.ContainsFunc(secretEnds, func(end string) bool { return strings.HasSuffix(base, end) }) ||
		slices.ContainsFunc(dirs, func(dir string) bool { return slices.Contains(secretDirs, dir) }) ||
		slices.ContainsFunc(secretBelow, func(dir string) bool { return strings.Contains(below, "/"+dir+"/") })
}
