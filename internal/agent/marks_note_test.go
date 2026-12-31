package agent

import (
	"strings"
	"testing"
)

func TestMarkNotes(t *testing.T) {
	t.Parallel()
	r := Request{Text: "fix", Marks: []Mark{
		{About: About{Page: "/trips", Element: "row 1043", Source: "TripRow.tsx"}, Label: "Row", Note: "  too tight\nmake it 8px  ", Image: &Image{Data: "b25l", Mime: "image/png"}},
		{About: About{Page: "/prices", Element: "the total"}, Label: "Text"},
		{About: About{Page: "/prices"}, Label: "Area", Note: "   "},
	}}
	got := r.inWords().Text
	note := "The person's note on this place: too tight\nmake it 8px"
	at := strings.Index(got, note)
	if at < 0 {
		t.Fatalf("the note is not in %s", got)
	}
	// The note stands inside its own place: after its element and source, before the next place.
	for _, c := range []struct{ before, after string }{{"Place 1 of 3", "row 1043"}, {"row 1043", "TripRow.tsx"}, {"TripRow.tsx", note}, {note, "Place 2 of 3"}} {
		if strings.Index(got, c.before) >= strings.Index(got, c.after) {
			t.Errorf("%q should come before %q in %s", c.before, c.after, got)
		}
	}
	if n := strings.Count(got, "The person's note"); n != 1 {
		t.Errorf("only the first place has a note, found %d in %s", n, got)
	}
}

func TestMarkNoteBlocksAndLimit(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("é", maxNote+50)
	r := Request{Marks: []Mark{{About: About{Page: "/"}, Note: long, Image: &Image{Data: "b25l", Mime: "image/png"}}}}
	m := &Manager{}
	blocks := m.blocks(r, true)
	if len(blocks) != 2 {
		t.Fatalf("one text and one picture were expected: %d", len(blocks))
	}
	if got := cleanNote(long); len([]rune(got)) != maxNote+1 || !strings.HasSuffix(got, "…") {
		t.Errorf("the note is not cut: %d", len([]rune(got)))
	}
	if got := (&Mark{About: About{Page: "/"}}).says("", true, false); strings.Contains(got, "note") {
		t.Errorf("a mark without a note says nothing of one: %s", got)
	}
}
