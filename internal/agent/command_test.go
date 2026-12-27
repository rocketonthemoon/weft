package agent

import (
	"strings"
	"testing"
)

// Codex knows a command only by the first part of a message and Claude only by the last.
func TestCommandIsOnePart(t *testing.T) {
	b := newBench(t, nil)
	b.start()
	b.write("docs/a.md", "a")
	send := func(r Request) string {
		b.must(b.m.Ask(b.thread, r))
		_, list := b.until(Idle)
		for i := len(list) - 1; i >= 0; i-- {
			if list[i].Type == "text" {
				return list[i].Text
			}
		}
		t.Fatal("no answer")
		return ""
	}
	b.ask("write app.txt new")
	_, err := b.m.Reject(t.Context(), b.thread, "")
	b.must(err)
	about := &About{Page: "/about", Source: "about.html:3"}
	s := send(Request{Text: "/tidy @docs/a.md\ntell", Files: []string{"docs/a.md", "my notes.md"}, About: about})
	if strings.Count(s, `"type":"text"`) != 1 || strings.Contains(s, "resource_link") {
		t.Errorf("a command is in several parts: %s", s)
	}
	for _, want := range []string{`"/tidy @docs/a.md`, `my notes.md`, "about.html:3"} {
		if !strings.Contains(s, want) {
			t.Errorf("%q is missing: %s", want, s)
		}
	}
	if strings.Count(s, "docs/a.md") != 1 || strings.Contains(s, "Since your last answer") {
		t.Errorf("more than the command: %s", s)
	}
	s = send(Request{Text: "/tidy\ntell", Marks: []Mark{
		{About: About{Page: "/", Source: "index.html:4"}, Label: "Heading", Image: &Image{Data: "aGk=", Mime: "image/png"}},
		{About: About{Page: "/about", Source: "about.html:7"}, Label: "Area"},
	}})
	if strings.Count(s, `"type":"text"`) != 1 || strings.Count(s, `"type":"image"`) != 1 || !strings.Contains(s, `"/tidy`) || strings.Index(s, "index.html:4") > strings.Index(s, "about.html:7") {
		t.Errorf("a command with marked places: %s", s)
	}
	// What came to nothing is told with the next words, and a page's address is no command.
	s = send(Request{Text: "/about is too wide\ntell", Files: []string{"docs/a.md"}})
	if !strings.Contains(s, "Since your last answer") || !strings.Contains(s, "resource_link") {
		t.Errorf("not told what was rejected: %s", s)
	}
}

func TestAPageIsNotAnArea(t *testing.T) {
	b := newBench(t, nil)
	b.start()
	b.must(b.m.Ask(b.thread, Request{Text: "tell", About: &About{Page: "/about"}}))
	_, list := b.until(Idle)
	if s := list[len(list)-1].Text; !strings.Contains(s, "means the page /about") || strings.Contains(s, "marked") {
		t.Errorf("the agent hears %s", s)
	}
}
