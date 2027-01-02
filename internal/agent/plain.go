package agent

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/rocketonthemoon/weft/internal/term"
)

var (
	emptyLines = regexp.MustCompile(`\n(?:[ \t]*\n){3,}`)
	manySpaces = regexp.MustCompile(`[ \t\x{a0}\x{2000}-\x{200a}\x{202f}\x{205f}\x{2800}\x{3000}]{40,}`) // U+2800 is braille without a dot
)

// unseen says whether a character can't be seen, or turns the order of the others around.
func unseen(r, last rune) bool {
	if r == 0x200d && (unicode.Is(unicode.So, last) || unicode.Is(unicode.Mn, last) || unicode.Is(unicode.Sk, last)) { // in an emoji
		return false
	}
	switch r {
	case '\n', '\t':
		return false
	case 0x2028, 0x2029, 0x3164, 0x115f, 0x1160, 0xffa0, 0x034f, 0x17b4, 0x17b5:
		return true
	}
	return unicode.IsControl(r) || unicode.Is(unicode.Cf, r)
}

// marked shows such characters as what they are.
func marked(text string) string {
	var b strings.Builder
	last := ' '
	for _, r := range text {
		if unseen(r, last) {
			fmt.Fprintf(&b, "⟨U+%04X⟩", r)
		} else {
			b.WriteRune(r)
		}
		last = r
	}
	return b.String()
}

// Plain is a text of an agent as the person can judge it: characters that can't be seen, or that turn the order of the
// others around, show as what they are, and a lot of nothing does not push the rest out of sight.
func Plain(text string) string {
	out := emptyLines.ReplaceAllStringFunc(marked(strings.ReplaceAll(text, "\r\n", "\n")), func(s string) string {
		return fmt.Sprintf("\n⟨%d empty lines⟩\n", strings.Count(s, "\n")-1)
	})
	return manySpaces.ReplaceAllStringFunc(out, func(s string) string { return fmt.Sprintf(" ⟨%d spaces⟩ ", utf8.RuneCountInString(s)) })
}

// Clean removes ANSI escape sequences, control characters (except newline and tab),
// and bidi/invisible formatting runes so untrusted text is safe to store and display.
func Clean(text string) string {
	plain := term.Plain([]byte(text))
	var b strings.Builder
	b.Grow(len(plain))
	last := ' '
	for _, r := range plain {
		if unseen(r, last) {
			continue
		}
		b.WriteRune(r)
		last = r
	}
	return b.String()
}
