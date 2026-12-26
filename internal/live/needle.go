package live

import (
	"bytes"
	"regexp/syntax"
	"strings"
)

// needle is a text that has to stand in a row before an expression can fit there. Looking for it first is many times
// faster than asking the expression about every row.
type needle struct {
	text string // in small letters if fold
	fold bool
	rare int // the place in text of the byte that is seldom in code
}

// How often letters stand in code, the most seldom first. Others count as seldom.
const seldom = "zqjxvkwybghfmpdulcsnoraite "

func rarest(s string) int {
	best, at := 1<<30, 0
	for i := range len(s) {
		if n := strings.IndexByte(seldom, s[i]|0x20); n < best {
			best, at = n, i
		}
	}
	return at
}

// plainFold tells bytes that have only one other form. k and s have a third one outside of ASCII.
func plainFold(r rune) bool { return r < 0x80 && r != 'k' && r != 'K' && r != 's' && r != 'S' }

// needleOf finds the longest text that everything that fits holds.
func needleOf(re *syntax.Regexp) (n needle) {
	better := func(m needle) {
		if len(m.text) > len(n.text) {
			n = m
		}
	}
	switch re.Op {
	case syntax.OpLiteral:
		if re.Flags&syntax.FoldCase == 0 {
			n = needle{text: string(re.Rune)}
			break
		}
		from := 0
		for i := 0; i <= len(re.Rune); i++ {
			if i == len(re.Rune) || !plainFold(re.Rune[i]) {
				better(needle{text: strings.ToLower(string(re.Rune[from:i])), fold: true})
				from = i + 1
			}
		}
	case syntax.OpCapture, syntax.OpPlus:
		return needleOf(re.Sub[0])
	case syntax.OpRepeat:
		if re.Min > 0 {
			return needleOf(re.Sub[0])
		}
	case syntax.OpConcat:
		for _, s := range re.Sub {
			better(needleOf(s))
		}
	}
	n.rare = rarest(n.text)
	return n
}

// in finds the needle in a text, from a place on. next remembers where each form of the rare byte comes next.
func (n *needle) in(text []byte, from int, next *[2]int) int {
	if !n.fold {
		i := bytes.Index(text[from:], []byte(n.text))
		if i < 0 {
			return -1
		}
		return from + i
	}
	c := n.text[n.rare]
	forms := [2]byte{c, c}
	if c >= 'a' && c <= 'z' {
		forms[1] = c - 32
	}
	at := from + n.rare
	for {
		for f := range forms {
			if next[f] < at && next[f] >= 0 {
				if at > len(text) {
					return -1
				}
				if next[f] = bytes.IndexByte(text[at:], forms[f]); next[f] >= 0 {
					next[f] += at
				}
			}
			if forms[0] == forms[1] {
				next[1] = next[0]
			}
		}
		i := next[0]
		if i < 0 || next[1] >= 0 && next[1] < i {
			i = next[1]
		}
		start := i - n.rare
		if i < 0 || start+len(n.text) > len(text) {
			return -1
		}
		same := true
		for k := range len(n.text) {
			b := text[start+k]
			if b >= 'A' && b <= 'Z' {
				b |= 0x20
			}
			if b != n.text[k] {
				same = false
				break
			}
		}
		if same {
			return start
		}
		at = i + 1
	}
}
