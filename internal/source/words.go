package source

import (
	"html"
	"strings"
)

// Words tells whether weft can change what an element says: "fixed", "code" when it is worked out, "parts" when it
// stands in several places, or "" when the tag says nothing.
func (t *Tag) Words() string {
	switch {
	case t.Says:
		return "code"
	case len(t.Runs) > 1:
		return "parts"
	case len(t.Runs) == 1:
		return "fixed"
	}
	return ""
}

// Say finds the place of an element's words and writes others there. Now is what the page shows without the change.
func (x *Index) Say(tag *Tag, now, words string) (Edit, error) {
	switch tag.Words() {
	case "", "code":
		return Edit{}, No{Why: "These words come from data or code."}
	case "parts":
		return Edit{}, No{Why: "These words stand in several parts."}
	}
	words = strings.Join(strings.Fields(words), " ")
	if words == "" {
		return Edit{}, No{Why: "weft does not leave an element without words."}
	}
	if strings.ContainsAny(words, "{}") {
		return Edit{}, No{Why: "In the code { and } can mean something else."}
	}
	if tag.Texts[0] != strings.Join(strings.Fields(now), " ") {
		return Edit{}, No{Why: "The page says something else than the code."}
	}
	text, err := x.read(tag.File)
	if err != nil {
		return Edit{}, err
	}
	r := tag.Runs[0]
	if r.To > len(text) || clean(text[r.From:r.To]) != tag.Texts[0] {
		return Edit{}, No{Why: "The file is being changed right now. Try again."}
	}
	old := text[r.From:r.To]
	if strings.ContainsAny(html.UnescapeString(old), "\u00a0\u202f\u2009") {
		return Edit{}, No{Why: "These words hold special spaces."}
	}
	if r.Quote == 0 {
		words = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(words)
	} else {
		q := string(r.Quote)
		words = strings.NewReplacer("\\", "\\\\", q, "\\"+q).Replace(words)
	}
	const space = " \t\r\n\f"
	from := r.From + len(old) - len(strings.TrimLeft(old, space))
	to := r.To - (len(old) - len(strings.TrimRight(old, space)))
	return Edit{tag.File, from, to, words}, nil
}
