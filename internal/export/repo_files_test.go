package export

import (
	"strings"
	"testing"

	"github.com/rocketonthemoon/weft/internal/model"
	"github.com/rocketonthemoon/weft/internal/types"
)

func TestRepoReadmeEscapesNamesAndListsScreens(t *testing.T) {
	md := repoReadme("Shop | <b>App</b>", []manifestPage{
		{name: "Home", dir: "home", items: []manifestItem{{name: "Main [v2]", fileBase: "home/main-v2", width: "390px", height: "844px"}}},
		{name: "Empty", dir: "empty"},
	}, false)
	for _, want := range []string{
		"# Shop \\| &lt;b&gt;App&lt;/b&gt;\n",
		"| Main \\[v2\\] | 390px × 844px | [home/main-v2.html](home/main-v2.html) |",
		"### Empty\n\nNo artboards on this page.",
		"**`.weft/`**",
	} {
		if !strings.Contains(md, want) {
			t.Fatalf("README missing %q:\n%s", want, md)
		}
	}
	if strings.Contains(md, "Latest checkpoint") || strings.Contains(md, "UTC") {
		t.Fatal("README names a checkpoint or time, so it would change on every commit")
	}
	if strings.Contains(md, "icons.svg") {
		t.Fatal("README mentions icons.svg without icons")
	}
}

// A page named "Nodes" must not get the old checkpoint layout's "nodes/" folder: checkpoints drop files under it,
// so its screens would be missing while the README links to them.
func TestRepoFilesKeepAPageNamedNodesOutOfTheLegacyFolder(t *testing.T) {
	doc := model.EmptyProject("p1", "Nodes test")
	page := doc.Nodes[doc.Pages[0]]
	page.Name = "Nodes"
	pid := page.ID
	doc.Nodes["ab1"] = &types.Layer{ID: "ab1", Name: "Home", Tag: "div", ParentID: &pid, Children: []string{},
		Styles: types.StyleMap{"width": "390px", "height": "844px"}, Attrs: types.StyleMap{}}
	page.Children = append(page.Children, "ab1")

	entries, err := New(Deps{GetState: func() *types.Doc { return &doc }}).RepoFiles(&doc)
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	var readme string
	for _, e := range entries {
		if e.Name == "nodes" || strings.HasPrefix(e.Name, "nodes/") {
			t.Fatalf("file %q is in the legacy nodes/ folder", e.Name)
		}
		names[e.Name] = true
		if e.Name == "README.md" {
			readme = e.Text
		}
	}
	if !names["nodes-2/home.html"] {
		t.Fatalf("no nodes-2/home.html among %v", names)
	}
	if !strings.Contains(readme, "(nodes-2/home.html)") {
		t.Fatalf("README does not link the screen:\n%s", readme)
	}
}
