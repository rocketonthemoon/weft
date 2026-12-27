package runplan

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWhatACheckStandsFor(t *testing.T) {
	dir := t.TempDir()
	for name, text := range map[string]string{
		"Makefile":      ".PHONY: test all\nGO := go\nall: test\n\ntest: lint build # both\n\t@$(GO) test \\\n\t  ./...\n\nlint:\n\t-golint .\nbuild: test ; go build\n",
		"justfile":      "set shell := [\"sh\"]\n\n# all\ncheck fast='yes': fmt\n    cargo check\n\n@fmt:\n    cargo fmt --check\n",
		"composer.json": `{"scripts":{"test":["@lint","phpunit"],"lint":"phpcs"}}`,
		"package.json":  `{"scripts":{"test":"vitest run"}}`,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for command, want := range map[string]string{
		"make test":           "golint . && go build && $(GO) test ./...",
		"make":                "golint . && go build && $(GO) test ./...",
		"make lint":           "golint .",
		"make nothing":        "",
		"make test && rm x":   "",
		"just check":          "cargo fmt --check && cargo check",
		"composer test":       "@lint && phpunit",
		"composer run lint":   "phpcs",
		"npm test":            "vitest run",
		"cargo test":          "",
		"composer run-script": "",
	} {
		c := Check{Command: command}
		if ExplainCheck(dir, &c); c.Means != want {
			t.Errorf("%s: %q, not %q", command, c.Means, want)
		}
	}
}
