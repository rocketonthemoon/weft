package live

import (
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/rocketonthemoon/weft/internal/source"
)

func TestEditingTheCode(t *testing.T) {
	dir := t.TempDir()
	page := `<!doctype html><link rel=stylesheet href=a.css><ul><li class="trip">One</li></ul>`
	css := ".trip { border-radius: 12px; }\n"
	file(t, filepath.Join(dir, "index.html"), page)
	file(t, filepath.Join(dir, "a.css"), css)
	file(t, filepath.Join(dir, ".next", "a.css"), css) // built from the other one
	s, _ := server(t)
	open := post2(t, s, dir)
	q := "?project=" + strconv.FormatInt(open.Project.ID, 10)
	nodes := []map[string]any{
		{"up": -1, "tag": "body", "kids": []string{"ul"}},
		{"up": 0, "tag": "ul", "kids": []string{"li"}},
		{"up": 1, "tag": "li", "classes": []string{"trip"}, "text": "One"},
	}
	var places []place
	ask(t, s, "POST", "/live/source"+q, map[string]any{"page": "/", "nodes": nodes, "ask": []int{2, -1, 99}}, &places, http.StatusOK)
	if len(places) != 3 || places[0].Sure != "exact" || places[0].File != "index.html" || places[1].Sure != "unknown" || places[2].Sure != "unknown" {
		t.Fatalf("%+v", places)
	}
	edit := map[string]any{"page": "/", "nodes": nodes, "want": map[string]any{"property": "border-radius", "value": "24px", "selector": ".trip"}}
	ask(t, s, "POST", "/live/edit?project=999", edit, nil, http.StatusConflict)
	var done struct {
		ID   int
		File string
		Line int
		No   string
	}
	ask(t, s, "POST", "/live/edit"+q, edit, &done, http.StatusOK)
	if got, _ := os.ReadFile(filepath.Join(dir, "a.css")); string(got) != ".trip { border-radius: 24px; }\n" || done.File != "a.css" || done.Line != 1 {
		t.Fatalf("%s %+v", got, done)
	}
	// What changed since is not overwritten by taking the change back.
	file(t, filepath.Join(dir, "a.css"), "mine")
	ask(t, s, "POST", "/live/edit/undo"+q, map[string]int{"id": done.ID}, nil, http.StatusConflict)
	file(t, filepath.Join(dir, "a.css"), ".trip { border-radius: 24px; }\n")
	ask(t, s, "POST", "/live/edit/undo"+q, map[string]int{"id": done.ID}, nil, http.StatusOK)
	if got, _ := os.ReadFile(filepath.Join(dir, "a.css")); string(got) != css {
		t.Fatalf("%s", got)
	}

	// A link that leads out of the project is not followed.
	outside := filepath.Join(t.TempDir(), "b.css")
	file(t, outside, css)
	if err := os.Remove(filepath.Join(dir, "a.css")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "a.css")); err != nil {
		t.Skip(err)
	}
	ask(t, s, "POST", "/live/edit"+q, edit, &done, http.StatusOK)
	if got, _ := os.ReadFile(outside); string(got) != css || done.No == "" {
		t.Fatalf("%s %+v", got, done)
	}
}

func TestFindInTemplates(t *testing.T) {
	dir := t.TempDir()
	file(t, filepath.Join(dir, "src/main/resources/static/index.html"), "<!doctype html>\n<div class=\"active-shell\"></div>\n")
	file(t, filepath.Join(dir, "src/main/resources/static/app.js"), "function render() {\n  return `<button class=\"active pl-play-btn\" id=\"playHero\">Play</button>`;\n}\n")
	file(t, filepath.Join(dir, "src/main/resources/static/styles.css"), ".pl-play-btn { background: green; }\n")
	file(t, filepath.Join(dir, "target/classes/static/app.js"), "function render() {\n  return `<button class=\"active pl-play-btn\" id=\"playHero\">Play</button>`;\n}\n")

	files := []string{
		"target/classes/static/app.js",
		"src/main/resources/static/styles.css",
		"src/main/resources/static/index.html",
		"src/main/resources/static/app.js",
	}

	// Distinctive hyphenated class resolves to app.js line 2 rather than styles.css or target/ or index.html's active-shell.
	gotFile, gotLine := findInTemplates(dir, files, source.Element{Tag: "button", Classes: []string{"active", "pl-play-btn"}})
	if gotFile != "src/main/resources/static/app.js" || gotLine != 2 {
		t.Fatalf("class lookup got %q:%d, want src/main/resources/static/app.js:2", gotFile, gotLine)
	}

	// ID lookup resolves to app.js line 2.
	gotFile, gotLine = findInTemplates(dir, files, source.Element{Tag: "button", Attrs: map[string]string{"id": "playHero"}})
	if gotFile != "src/main/resources/static/app.js" || gotLine != 2 {
		t.Fatalf("id lookup got %q:%d, want src/main/resources/static/app.js:2", gotFile, gotLine)
	}

	// Token boundary prevents "active" matching "active-shell".
	gotFile, gotLine = findInTemplates(dir, files, source.Element{Tag: "div", Classes: []string{"active"}})
	if gotFile != "src/main/resources/static/app.js" || gotLine != 2 {
		t.Fatalf("token boundary lookup got %q:%d, want src/main/resources/static/app.js:2", gotFile, gotLine)
	}

	// Stylesheet #id match must never shadow a markup/script class match, and vendor/ must be skipped.
	file(t, filepath.Join(dir, "vendor/ui.html"), `<div id="cardId" class="card-unique"></div>`)
	file(t, filepath.Join(dir, "templates/view.ejs"), `<div class="card-unique"></div>`)
	file(t, filepath.Join(dir, "styles/card.css"), `#cardId { color: red; }`)
	gotFile, gotLine = findInTemplates(dir, []string{"vendor/ui.html", "styles/card.css", "templates/view.ejs"}, source.Element{
		Tag:     "div",
		Attrs:   map[string]string{"id": "cardId"},
		Classes: []string{"card-unique"},
	})
	if gotFile != "templates/view.ejs" || gotLine != 1 {
		t.Fatalf("markup priority & vendor skip got %q:%d, want templates/view.ejs:1", gotFile, gotLine)
	}
}

func TestDynamicTemplateSource(t *testing.T) {
	dir := t.TempDir()
	file(t, filepath.Join(dir, "index.html"), "<!doctype html>\n<div id=\"root\"></div>\n")
	file(t, filepath.Join(dir, "app.js"), "const row = () => `\n  <div class=\"lib-item\">Discover Weekly</div>\n`;\n")
	s, _ := server(t)
	open := post2(t, s, dir)
	q := "?project=" + strconv.FormatInt(open.Project.ID, 10)
	nodes := []map[string]any{
		{"up": -1, "tag": "body", "kids": []string{"div"}},
		{"up": 0, "tag": "div", "attrs": map[string]string{"id": "root"}, "kids": []string{"div"}},
		{"up": 1, "tag": "div", "classes": []string{"lib-item"}, "text": "Discover Weekly"},
	}
	var places []place
	ask(t, s, "POST", "/live/source"+q, map[string]any{"page": "/", "nodes": nodes, "ask": []int{2}}, &places, http.StatusOK)
	if len(places) != 1 || places[0].Sure != source.Likely || places[0].File != "app.js" || places[0].Line != 2 {
		t.Fatalf("got %+v, want likely app.js:2", places)
	}
}

func TestLikelyDirectCSSEdit(t *testing.T) {
	dir := t.TempDir()
	css := ".lib-item { border-radius: 12px; }\n"
	file(t, filepath.Join(dir, "index.html"), "<!doctype html>\n<link rel=stylesheet href=styles.css>\n<div id=\"root\"></div>\n")
	file(t, filepath.Join(dir, "app.js"), "const row = () => `\n  <div class=\"lib-item\">Discover Weekly</div>\n`;\n")
	file(t, filepath.Join(dir, "styles.css"), css)
	s, _ := server(t)
	open := post2(t, s, dir)
	q := "?project=" + strconv.FormatInt(open.Project.ID, 10)
	nodes := []map[string]any{
		{"up": -1, "tag": "body", "kids": []string{"div"}},
		{"up": 0, "tag": "div", "attrs": map[string]string{"id": "root"}, "kids": []string{"div"}},
		{"up": 1, "tag": "div", "classes": []string{"lib-item"}, "text": "Discover Weekly"},
	}
	var places []place
	ask(t, s, "POST", "/live/source"+q, map[string]any{"page": "/", "nodes": nodes, "ask": []int{2}}, &places, http.StatusOK)
	if len(places) != 1 || places[0].Sure != source.Likely {
		t.Fatalf("got %+v, want a likely place", places)
	}
	want := map[string]any{"property": "border-radius", "value": "24px", "selector": ".lib-item", "declared": "12px"}
	edit := func(w map[string]any) map[string]any { return map[string]any{"page": "/", "nodes": nodes, "want": w} }
	var done struct {
		ID   int
		File string
		Line int
		No   string
	}
	ask(t, s, "POST", "/live/edit"+q, edit(want), &done, http.StatusOK)
	if got, _ := os.ReadFile(filepath.Join(dir, "styles.css")); string(got) != ".lib-item { border-radius: 24px; }\n" || done.File != "styles.css" || done.Line != 1 || done.ID == 0 || done.No != "" {
		t.Fatalf("%s %+v", got, done)
	}
	ask(t, s, "POST", "/live/edit/undo"+q, map[string]int{"id": done.ID}, nil, http.StatusOK)
	if got, _ := os.ReadFile(filepath.Join(dir, "styles.css")); string(got) != css {
		t.Fatalf("not taken back: %s", got)
	}

	// Anything but a rule of a style sheet stays with the agent, and so does a rule that other elements share.
	for name, w := range map[string]map[string]any{
		"inline": {"property": "border-radius", "value": "24px", "inline": true, "selector": ".lib-item"},
		"words":  {"property": "words", "value": "Daily Mix"},
		"bare":   {"property": "border-radius", "value": "24px"},
		"shared": {"property": "border-radius", "value": "24px", "selector": ".lib-item", "others": 3},
	} {
		done.No, done.ID = "", 0
		ask(t, s, "POST", "/live/edit"+q, edit(w), &done, http.StatusOK)
		if got, _ := os.ReadFile(filepath.Join(dir, "styles.css")); string(got) != css || done.No == "" || done.ID != 0 {
			t.Fatalf("%s: %s %+v", name, got, done)
		}
	}
}
