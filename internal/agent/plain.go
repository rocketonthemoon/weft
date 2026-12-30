package agent

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"

	"github.com/rocketonthemoon/weft/internal/term"
)

var (
	emptyLines = regexp.MustCompile(`\n(?:[ \t]*\n){3,}`)
	manySpaces = regexp.MustCompile(`[ \t]{40,}`)
)

// Plain is a text of an agent as the person can judge it: characters that can't be seen, or that turn the order of the
// others around, show as what they are, and a lot of nothing does not push the rest out of sight.
func Plain(text string) string {
	var b strings.Builder
	last := ' '
	for _, r := range strings.ReplaceAll(text, "\r\n", "\n") {
		joins := r == 0x200d && (unicode.Is(unicode.So, last) || unicode.Is(unicode.Mn, last) || unicode.Is(unicode.Sk, last)) // in an emoji
		if r != '\n' && r != '\t' && !joins && (unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == 0x2028 || r == 0x2029 || r == 0x3164 || r == 0x115f) {
			fmt.Fprintf(&b, "⟨U+%04X⟩", r)
		} else {
			b.WriteRune(r)
		}
		last = r
	}
	out := emptyLines.ReplaceAllStringFunc(b.String(), func(s string) string {
		return fmt.Sprintf("\n⟨%d empty lines⟩\n", strings.Count(s, "\n")-1)
	})
	return manySpaces.ReplaceAllStringFunc(out, func(s string) string { return fmt.Sprintf(" ⟨%d spaces⟩ ", len(s)) })
}

// Clean removes ANSI escape sequences, control characters (except newline and tab),
// and bidi/invisible formatting runes so untrusted text is safe to store and display.
func Clean(text string) string {
	plain := term.Plain([]byte(text))
	var b strings.Builder
	b.Grow(len(plain))
	last := ' '
	for _, r := range plain {
		joins := r == 0x200d && (unicode.Is(unicode.So, last) || unicode.Is(unicode.Mn, last) || unicode.Is(unicode.Sk, last))
		if r != '\n' && r != '\t' && !joins && (unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == 0x2028 || r == 0x2029 || r == 0x3164 || r == 0x115f) {
			continue
		}
		b.WriteRune(r)
		last = r
	}
	return b.String()
}
