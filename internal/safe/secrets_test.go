package safe

import "testing"

func TestHoldsSecrets(t *testing.T) {
	for _, n := range []string{".env", "a/.env.local", ".env.bak", "passwords.kdbx", "service-account.json", ".credentials.json", "id_rsa", "id_rsa.bak", "k/id_ed25519.old",
		".config/gh/hosts.yml", "x/.config/gcloud/a", ".ssh/config", "server.PEM", "id_rsa.", "id_rsa:x", "a\\.npmrc", "db.key~", "terraform.tfstate.backup"} {
		if !HoldsSecrets(n) {
			t.Errorf("%s is not known", n)
		}
	}
	for _, n := range []string{".env.example", ".env.dist", "id_rsa.pub", "src/token.ts", "keyboard.md", "secrets.md", ".config/app.json", "gh/hosts.yml", "environment.ts", ""} {
		if HoldsSecrets(n) {
			t.Errorf("%s is no secret", n)
		}
	}
}
