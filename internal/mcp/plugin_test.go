package mcp_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The Claude Code plugin (plugins/weft) teaches agents to call these tools by name: keep it in step with the server.
func TestClaudeCodePluginMatchesTools(t *testing.T) {
	root := filepath.Join("..", "..")
	for _, f := range []string{".claude-plugin/marketplace.json", "plugins/weft/.claude-plugin/plugin.json", "plugins/weft/.mcp.json"} {
		raw, err := os.ReadFile(filepath.Join(root, f))
		if err != nil {
			t.Fatal(err)
		}
		var v map[string]any
		if err := json.Unmarshal(raw, &v); err != nil {
			t.Fatalf("%s: %v", f, err)
		}
	}
	skills, _ := filepath.Glob(filepath.Join(root, "plugins/weft/skills/*/SKILL.md"))
	if len(skills) < 4 {
		t.Fatalf("expected the plugin's skills, found %v", skills)
	}
	call := regexp.MustCompile("\\b([a-z]+(?:_[a-z]+)+)\\(")
	for _, path := range skills {
		raw, _ := os.ReadFile(path)
		body := string(raw)
		dir := filepath.Base(filepath.Dir(path))
		if !strings.HasPrefix(body, "---\nname: "+dir+"\ndescription: ") || strings.Count(body, "\n---\n") < 1 {
			t.Fatalf("%s: frontmatter must start with name: %s and a description", path, dir)
		}
		for _, m := range call.FindAllStringSubmatch(body, -1) {
			if !slices.Contains(expectedTools, m[1]) {
				t.Errorf("%s calls %s(), which isn't an MCP tool", dir, m[1])
			}
		}
	}
}
