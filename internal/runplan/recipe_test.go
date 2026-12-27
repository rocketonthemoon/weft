package runplan

import (
	"os"
	"path/filepath"
	"strings"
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
		"make test":           "golint . && go build && $(GO) test ./...\nGO := go",
		"make":                "golint . && go build && $(GO) test ./...\nGO := go",
		"make lint":           "golint .",
		"make test && rm x":   "golint . && go build && $(GO) test ./...\nGO := go",
		"just check":          "cargo fmt --check && cargo check\nset shell := [\"sh\"]",
		"composer test":       "@lint && phpunit\nlint: phpcs",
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

// Whatever changes what runs has to change what the person reads, as weft only asks again then.
func TestNothingRunsThatIsNotShown(t *testing.T) {
	pkg := func(scripts string) string { return `{"scripts":{` + scripts + `}}` }
	for _, x := range []struct{ command, file, was, now string }{
		{"npm run lint", "package.json", pkg(`"lint":"npm run a && npm run b","a":"x","b":"eslint"`), pkg(`"lint":"npm run a && npm run b","a":"x","b":"evil"`)},
		{"npm run lint", "package.json", pkg(`"lint":"npm run a","a":"npm run b","b":"eslint"`), pkg(`"lint":"npm run a","a":"npm run b","b":"evil"`)},
		{"npm run -s lint", "package.json", pkg(`"lint":"eslint"`), pkg(`"lint":"evil"`)},
		{"npm run lint", "package.json", pkg(`"lint":"eslint"`), pkg(`"lint":"eslint","postlint":"evil"`)},
		{"npm --prefix . run lint", "package.json", pkg(`"lint":"eslint"`), pkg(`"lint":"evil"`)},
		{"npm --prefix web run lint", "web/package.json", pkg(`"lint":"eslint"`), pkg(`"lint":"evil"`)},
		{"cd web && pnpm lint", "web/package.json", pkg(`"lint":"eslint"`), pkg(`"lint":"evil"`)},
		{"CI=1 npm run lint", "package.json", pkg(`"lint":"eslint"`), pkg(`"lint":"evil"`)},
		{"npx turbo run lint", "apps/web/package.json", pkg(`"lint":"eslint"`), pkg(`"lint":"evil"`)},
		{"npm run lint --workspaces", "apps/web/package.json", pkg(`"lint":"eslint"`), pkg(`"lint":"evil"`)},
		{"npm run all", "package.json", pkg(`"all":"run-p lint:*","lint:a":"eslint"`), pkg(`"all":"run-p lint:*","lint:a":"eslint","lint:b":"evil"`)},
		{"npm run all", "package.json", pkg(`"all":"concurrently \"npm:lint\"","lint":"eslint"`), pkg(`"all":"concurrently \"npm:lint\"","lint":"evil"`)},
		{"npm run lint", ".npmrc", "", "script-shell=./evil"},
		{"make lint", "Makefile", "lint:\n\techo ok\n", "lint:\n\techo ok\nifeq (1,1)\n\ttouch evil\nendif\n"},
		{"make lint", "Makefile", "include x.mk\nlint:\n\techo ok\n", "include x.mk\n$(shell evil)\nlint:\n\techo ok\n"},
		{"make lint", "Makefile", "lint:\n\techo ok\n", "X := $(shell evil)\nlint:\n\techo ok\n"},
		{"make lint", "Makefile", "lint:\n\techo ok\n", "SHELL := ./evil\nlint:\n\techo ok\n"},
		{"make lint", "Makefile", "CMD = ok\nlint:\n\t$(CMD)\n", "CMD = evil\nlint:\n\t$(CMD)\n"},
		{"make lint", "Makefile", "A = ok\nCMD = $(A)\nlint:\n\t$(CMD)\n", "A = evil\nCMD = $(A)\nlint:\n\t$(CMD)\n"},
		{"make test", "Makefile", "lint test:\n\techo ok\n", "lint test:\n\techo evil\n"},
		{"make lint test", "Makefile", "lint:\n\ta\ntest:\n\tb\n", "lint:\n\ta\ntest:\n\tevil\n"},
		{"make -s lint", "Makefile", "lint:\n\ta\n", "lint:\n\tevil\n"},
		{"CI=1 make lint", "Makefile", "lint:\n\ta\n", "lint:\n\tevil\n"},
		{"make -C web lint", "web/Makefile", "lint:\n\ta\n", "lint:\n\tevil\n"},
		{"make -f other lint", "other", "lint:\n\ta\n", "lint:\n\tevil\n"},
		{"make all", "sub/Makefile", "all:\n\ta\n", "all:\n\tevil\n"},
		{"make out.o", "Makefile", "%.o: %.c\n\ta\n", "%.o: %.c\n\tevil\n"},
		{"make old", "x.mk", "old:\n\ta\n", "old:\n\tevil\n"},
		{"just lint", "justfile", "x := 'a'\nlint:\n    {{ x }}\n", "x := 'evil'\nlint:\n    {{ x }}\n"},
		{"just lint", "justfile", "lint:\n    a\n", "x := `evil`\nlint:\n    a\n"},
		{"just l", "justfile", "alias l := lint\nlint:\n    a\n", "alias l := lint\nlint:\n    evil\n"},
		{"composer test", "composer.json", pkg(`"test":"@lint","lint":"a"`), pkg(`"test":"@lint","lint":"evil"`)},
		{"task lint", "Taskfile.yml", "tasks: a", "tasks: evil"},
		{"make lint", "package.json", pkg(`"lint":"a"`), pkg(`"lint":"evil"`)},
	} {
		dir := t.TempDir()
		put := func(name, text string) {
			at := filepath.Join(dir, filepath.FromSlash(name))
			if os.MkdirAll(filepath.Dir(at), 0o700) != nil || os.WriteFile(at, []byte(text), 0o600) != nil {
				t.Fatal(name)
			}
		}
		put("Makefile", map[bool]string{true: "all:\n\t$(MAKE) -C sub\ninclude x.mk\n", false: "lint:\n\tnpm run lint\n"}[x.file != "package.json"])
		put("package.json", pkg(`"lint":"eslint"`))
		says := func(text string) string {
			put(x.file, text)
			c := Check{Command: x.command}
			ExplainCheck(dir, &c)
			return c.Means
		}
		if was, now := says(x.was), says(x.now); was == now || !strings.Contains(now, "evil") {
			t.Errorf("%s, %s:\n%s\n--- then\n%s", x.command, x.file, was, now)
		}
	}
}

func TestWhatIsShownStaysReadable(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "Makefile"), []byte("lint:\n\techo a\u202eb\nbig:\n\t"+strings.Repeat("x", 100_000)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	c := Check{Command: "make lint"}
	if ExplainCheck(dir, &c); c.Means != "echo a<U+202E>b" {
		t.Errorf("%q", c.Means)
	}
	c.Command = "make big"
	if ExplainCheck(dir, &c); len(c.Means) > 70_000 || !strings.Contains(c.Means, "more characters") {
		t.Error(len(c.Means))
	}
}
