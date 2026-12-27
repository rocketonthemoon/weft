package source

import (
	"math/rand"
	"regexp"
	"strings"
	"testing"
)

// An index that rested knows the same afterwards.
func TestRest(t *testing.T) {
	x := project(t, map[string]string{"a.html": "<p>Hi</p>", "b.html": "<b>You</b>"})
	was, err := x.Tags()
	if err != nil || len(was) != 2 {
		t.Fatal(was, err)
	}
	if x.Rest(3) {
		t.Fatal("too few to be worth it")
	}
	if !x.Rest(2) || x.Rest(0) {
		t.Fatal("it rests once")
	}
	if now, err := x.Tags(); err != nil || words(now) != words(was) {
		t.Fatal(now, err)
	}
}

// The quick looks say the same as the patterns that they stand for.
func TestQuickLooks(t *testing.T) {
	was := regexp.MustCompile(`(?:^|[(\[{},;=?:&|!>]|\b(?:return|default|yield|await|case|do|else|typeof|in|of))$`)
	letters := regexp.MustCompile(`[\p{L}\p{N}]`)
	parts := []string{"return", "default", "yield", "await", "case", "do", "else", "typeof", "in", "of", "x", "$", "_", "9", " ", "\n", "\f", ".", "(", ")", "[", "]", "{", "}", ",", ";", "=", "?", ":", "&", "|", "!", ">", "<", "/", "é", "½", "中", "\"", "'", "`", "\"a\"}", "`b` }", "a b", "\\", "\xff", "—"}
	r := rand.New(rand.NewSource(3))
	yes, words := 0, 0
	for range 200_000 {
		var b strings.Builder
		for range r.Intn(6) {
			b.WriteString(parts[r.Intn(len(parts))])
		}
		s := b.String()
		if before(s) != was.MatchString(s) {
			t.Fatalf("before %q", s)
		}
		if hasLetter(s) != letters.MatchString(s) {
			t.Fatalf("letters %q", s)
		}
		x := scanner{text: s}
		if a, b := x.words(500) != nil, onlyText.MatchString(s); a != b {
			t.Fatalf("words %q", s)
		} else if a {
			words++
		}
		if before(s) {
			yes++
		}
	}
	if yes < 1000 || words < 100 {
		t.Fatal(yes, words)
	}
}
