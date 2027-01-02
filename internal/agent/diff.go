package agent

import (
	"strings"
	"unicode/utf8"

	"github.com/sergi/go-diff/diffmatchpatch"
)

// Diff is a change to a file as lines.
type Diff struct {
	Path  string `json:"path"`
	Plus  int    `json:"plus"`
	Minus int    `json:"minus"`
	Hunks []Hunk `json:"hunks"`
}

// Hunk is one place that changed, with some lines around it.
type Hunk struct {
	OldLine int    `json:"oldLine"`
	NewLine int    `json:"newLine"`
	Lines   []Line `json:"lines"`
	Yours   bool   `json:"yours,omitempty"` // the person changed this place too, after the agent

	from, to int      // the changed lines in the old text, without the lines around
	text     []string // what is there in the new text
	at       int      // where that starts in the new text
}

// Line is a line of a hunk. Op is " ", "+" or "-".
type Line struct {
	Op   string `json:"op"`
	Text string `json:"text"`
}

const around = 3

// split keeps every byte: joined, the parts are s again.
func split(s string) []string {
	l := strings.SplitAfter(s, "\n")
	if l[len(l)-1] == "" {
		l = l[:len(l)-1]
	}
	return l
}

// Compare finds the places that differ. Changes closer than the lines shown around them are still separate places if
// there is an unchanged line between them, so that each can be kept or rejected.
func Compare(path, old, now string) Diff {
	d := Diff{Path: path, Hunks: []Hunk{}}
	a, b := split(old), split(now)
	m := diffmatchpatch.New()
	ra, rb, _ := m.DiffLinesToRunes(old, now)
	oldAt, newAt := 0, 0
	var open *Hunk
	for _, p := range m.DiffMainRunes(ra, rb, false) {
		n := utf8.RuneCountInString(p.Text)
		if p.Type == diffmatchpatch.DiffEqual {
			open = nil
			oldAt += n
			newAt += n
			continue
		}
		if open == nil {
			d.Hunks = append(d.Hunks, Hunk{from: oldAt, to: oldAt, at: newAt})
			open = &d.Hunks[len(d.Hunks)-1]
		}
		if p.Type == diffmatchpatch.DiffDelete {
			oldAt += n
			open.to = oldAt
			d.Minus += n
		} else {
			open.text = append(open.text, b[newAt:newAt+n]...)
			newAt += n
			d.Plus += n
		}
	}
	for i := range d.Hunks {
		h := &d.Hunks[i]
		first := max(0, h.from-around)
		if i > 0 {
			first = max(first, d.Hunks[i-1].to)
		}
		last := min(len(a), h.to+around)
		if i+1 < len(d.Hunks) {
			last = min(last, d.Hunks[i+1].from)
		}
		h.OldLine = first + 1
		h.NewLine = h.at - (h.from - first) + 1
		show := func(op string, l []string) {
			for _, s := range l {
				h.Lines = append(h.Lines, Line{op, marked(strings.TrimRight(s, "\r\n"))})
			}
		}
		show(" ", a[first:h.from])
		show("-", a[h.from:h.to])
		show("+", h.text)
		show(" ", a[h.to:last])
	}
	return d
}

// markYours finds the places that the person changed after the agent had written the text left. d is of the text now.
func (d Diff) markYours(left, now string) {
	for _, own := range Compare("", left, now).Hunks {
		from, to := own.at, own.at+len(own.text)
		for i := range d.Hunks {
			h := &d.Hunks[i]
			start, end := h.at, h.at+len(h.text)
			if from == to || start == end { // something is only gone there: the place alone counts
				h.Yours = h.Yours || (from <= end && to >= start)
			} else {
				h.Yours = h.Yours || (from < end && to > start)
			}
		}
	}
}

// without returns now as if change n had not been made; with returns old as if only change n had been made.
func (d Diff) without(old, now string, n int) string {
	h := d.Hunks[n]
	a, b := split(old), split(now)
	return strings.Join(b[:h.at], "") + strings.Join(a[h.from:h.to], "") + strings.Join(b[h.at+len(h.text):], "")
}

func (d Diff) with(old string, n int) string {
	h := d.Hunks[n]
	a := split(old)
	return strings.Join(a[:h.from], "") + strings.Join(h.text, "") + strings.Join(a[h.to:], "")
}
