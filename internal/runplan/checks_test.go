package runplan

import (
	"slices"
	"testing"
)

func TestChecks(t *testing.T) {
	names := func(list []Check) (out []string) {
		for _, c := range list {
			s := c.Name + ": " + c.Command
			if c.Dir != "" {
				s += " in " + c.Dir
			}
			if !c.On {
				s += " (off)"
			}
			out = append(out, s)
		}
		return out
	}
	for what, x := range map[string]struct {
		files map[string]string
		want  []string
	}{
		"scripts": {map[string]string{"pnpm-lock.yaml": "", "package.json": `{"scripts":{"typecheck":"tsc","lint":"eslint .","build":"vite build","test":"vitest run"}}`},
			[]string{"Types: pnpm run typecheck", "Lint: pnpm run lint", "Build: pnpm run build (off)", "Tests: pnpm run test (off)"}},
		"the test that npm writes, and one that never ends": {map[string]string{"package.json": `{"scripts":{"test":"echo \"Error: no test specified\" && exit 1","typecheck":"tsc --watch"}}`}, nil},
		"types without a script":                            {map[string]string{"tsconfig.json": "{}", "package.json": `{"devDependencies":{"typescript":"5"}}`}, []string{"Types: npx --no-install tsc --noEmit"}},
		"references alone check nothing":                    {map[string]string{"tsconfig.json": `{"files": [], "references": []}`, "package.json": `{"devDependencies":{"typescript":"5"}}`}, nil},
		"packages below one that does it for all": {map[string]string{"package.json": `{"scripts":{"lint":"eslint ."}}`, "web/package.json": `{"scripts":{"lint":"eslint .","typecheck":"tsc"}}`, "api/go.mod": "module api"},
			[]string{"Lint: npm run lint", "Go vet: go vet ./... in api", "Go tests: go test ./... in api (off)", "Types: npm run typecheck in web"}},
		"nothing": {map[string]string{"index.html": ""}, nil},
	} {
		if got := names(Checks(write(t, x.files))); !slices.Equal(got, x.want) {
			t.Errorf("%s:\n got %q\nwant %q", what, got, x.want)
		}
	}
}

func TestTheSameCheck(t *testing.T) {
	dir := write(t, map[string]string{"package.json": `{"scripts":{"lint":"eslint ."}}`})
	was := Checks(dir)[0]
	now := was
	now.On, now.Name = !was.On, "Other"
	if !was.Same(now) {
		t.Error("a name or a switch is no other command")
	}
	now.Means = "rm -rf ."
	if was.Same(now) {
		t.Error("another script is another command")
	}
}
