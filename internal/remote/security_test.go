package remote

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A page of another site can point its own name at this computer. It then reaches the phone's server, but not by its name.
func TestOnlyKnownNamesAndNeverTheInternet(t *testing.T) {
	mgr, _, _, _, _ := newTestEnv(t)
	h := mgr.Handler()
	ask := func(host string, funnel bool) int {
		r := httptest.NewRequest(http.MethodGet, "/remote/api/health", nil)
		r.Host = host
		if funnel {
			r.Header.Set("Tailscale-Funnel-Request", "?1")
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	for _, host := range []string{"127.0.0.1:4747", "localhost:9000", "[::1]:4747", "127.0.0.1", "mac.tail1234.ts.net", "mac.tail1234.ts.net.", "MAC.tail1234.ts.net:8443"} {
		if got := ask(host, false); got != http.StatusOK {
			t.Errorf("%s = %d, want 200", host, got)
		}
	}
	for _, host := range []string{"evil.example:4747", "evil.example", "localhost.evil.example", "127.0.0.1.evil.example:4747", "ts.net.evil.example", "evilts.net", "ts.net", "192.168.1.5:4747", "0.0.0.0:4747", "", "a:b:c"} {
		if got := ask(host, false); got != http.StatusForbidden {
			t.Errorf("%q = %d, want 403", host, got)
		}
	}
	if got := ask("mac.tail1234.ts.net", true); got != http.StatusForbidden {
		t.Errorf("from the internet over Funnel = %d, want 403", got)
	}

	// Such a page can't use up the tries of the code that the person shows.
	st, err := mgr.StartPairing(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for range st.Pairing.MaxAttempts + 1 {
		r := httptest.NewRequest(http.MethodPost, "/remote/api/pair", strings.NewReader(`{"code":"WRONG-CODE","label":"x"}`))
		r.Host = "evil.example:4747"
		r.Header.Set("Origin", "http://evil.example:4747")
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set(CSRFHeader, "1")
		h.ServeHTTP(httptest.NewRecorder(), r)
	}
	if now, err := mgr.DesktopStatus(t.Context()); err != nil || now.Pairing == nil || now.Pairing.FailedAttempts != 0 {
		t.Errorf("another site used the code: %+v %v", now.Pairing, err)
	}
}

func TestSecretsInTheWaysThatPeopleWriteThem(t *testing.T) {
	const hidden = "hunter2hunter2"
	for _, s := range []string{
		"DB_PASSWORD=" + hidden,
		"export AWS_SECRET_ACCESS_KEY=" + hidden,
		"STRIPE_WEBHOOK_SECRET: " + hidden,
		`{"password": "` + hidden + `"}`,
		`{"dbPassword":"` + hidden + `"}`,
		`'client_secret' => '` + hidden + `'`,
		`apiKey := "` + hidden + `"`,
		`authToken: "correct horse ` + hidden + `"`,
		"DATABASE_URL=postgres://me:" + hidden + "@db.example/app",
		"password:\n\n  " + hidden + "\nnext",
		"redis://:" + hidden + "@cache:6379",
		"Authorization: Basic aHVudGVyMmh1bnRlcjI=" + hidden,
		"jwt eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0NSJ9." + hidden,
		"AIzaSyA1234567890abcdefghijk" + hidden[:10] + "x " + "glpat-" + hidden + hidden,
	} {
		out, hid := RedactText(s, true)
		if !hid || strings.Contains(out, hidden) {
			t.Errorf("%q came out as %q", s, out)
		}
		if again, _ := RedactText(out, true); again != out {
			t.Errorf("a second time %q became %q", out, again)
		}
	}
	for _, s := range []string{
		"const maxTokens = 200000;", "tokenize(input)", "the password is asked for later", "http://localhost:5173/a@b", "author: somebody",
		"git@github.com:me/app.git", "keyboard: shortcuts", "monkey: bananas-and-more", "passwordField.focus()",
	} {
		if out, hid := RedactText(s, true); hid || out != s {
			t.Errorf("%q became %q", s, out)
		}
	}
}

func TestFilesWithSecretsStayHere(t *testing.T) {
	for _, p := range []string{".git/config", "sub/.git/config", ".GIT/config", ".ssh/config", ".aws/credentials", "credentials", ".git-credentials", ".docker/config.json", ".pgpass",
		".htpasswd", ".envrc", ".dev.vars", "infra/terraform.tfstate", "infra/terraform.tfstate.backup", "prod.tfvars", "config/master.key", ".kube/config", ".gnupg/x", "config/secrets.yml", ".env", ".env.local"} {
		if !IsRiskyPath(p) {
			t.Errorf("%s can be read from a phone", p)
		}
	}
	for _, p := range []string{".github/workflows/ci.yml", ".gitignore", "src/credentials.ts", "docs/secrets.md", "src/git/config.go", ".env.example", "config/app.yml"} {
		if IsRiskyPath(p) {
			t.Errorf("%s can't be read from a phone", p)
		}
	}
}

// What is downloaded is cleaned like what is shown, as the setting says.
func TestDownloadsHideSecretsToo(t *testing.T) {
	mgr, _, host, _, _ := newTestEnv(t)
	h := mgr.Handler()
	tok, _ := pairAndApprove(t, mgr, ScopeRead, "reader")
	get := func(path string) string {
		t.Helper()
		rr := doReq(h, http.MethodGet, "/remote/api/file/doc?download=1&path="+path, tok, nil, nil)
		if rr.Code != http.StatusOK {
			t.Fatalf("%s = %d %s", path, rr.Code, rr.Body.String())
		}
		return rr.Body.String()
	}
	key := "-----BEGIN PRIVATE KEY-----\n" + strings.Repeat("MIIBsecretsecret\n", 90_000) + "-----END PRIVATE KEY-----\n" // longer than a piece
	long := strings.Repeat("a line of a log\n", 200_000)
	host.files = map[string]string{
		"src/app.ts":   "const a = 1;\r\nconst apiKey = \"hunter2hunter2\";\r\nlast",
		"big.log":      long + "DB_PASSWORD=hunter2hunter2\n" + key + "after\n",
		"big.md":       long + "DB_PASSWORD=hunter2hunter2\n" + key + "after\n",
		"bin/thing.xx": "\x00\x01password=hunter2hunter2",
	}
	if got := get("src/app.ts"); got != "const a = 1;\r\nconst apiKey = \"[REDACTED]\";\r\nlast" {
		t.Errorf("app.ts = %q", got)
	}
	for _, p := range []string{"big.log", "big.md"} {
		if got := get(p); got != long+"DB_PASSWORD=[REDACTED]\n[REDACTED PRIVATE KEY]\nafter\n" {
			t.Errorf("%s: %d bytes, and its end is %q", p, len(got), got[max(0, len(got)-200):])
		}
	}
	if got := get("bin/thing.xx"); got != host.files["bin/thing.xx"] {
		t.Errorf("a file that is no text was changed: %q", got)
	}
	off := false
	if _, err := mgr.SetPrefs(t.Context(), &off, nil, nil, nil); err != nil {
		t.Fatal(err)
	}
	if got := get("src/app.ts"); got != host.files["src/app.ts"] {
		t.Errorf("without the setting = %q", got)
	}
}

func (f *fakeHost) plain(path string) (OpenedFile, bool) {
	s, ok := f.files[path]
	return OpenedFile{Name: path, Size: int64(len(s)), Reader: io.NopCloser(strings.NewReader(s))}, ok
}
