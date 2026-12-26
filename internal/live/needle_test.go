package live

import (
	"bytes"
	"fmt"
	"math/rand"
	"regexp"
	"testing"
	"unicode/utf8"
)

// eachSlow is each as it was.
func (q *query) eachSlow(text []byte, fn func(line int, row []byte, at []int)) {
	for i := 1; len(text) > 0; i++ {
		row, rest, _ := bytes.Cut(text, []byte("\n"))
		text = rest
		row = bytes.TrimSuffix(row, []byte("\r"))
		for _, at := range q.re.FindAllSubmatchIndex(row, -1) {
			if at[0] == at[1] {
				continue
			}
			if q.Word {
				before, _ := utf8.DecodeLastRune(row[:at[0]])
				after, _ := utf8.DecodeRune(row[at[1]:])
				if inWord(before) || inWord(after) {
					continue
				}
			}
			fn(i, row, at)
		}
	}
}

func TestNeedleFindsTheSame(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	bits := []string{"a", "b", "K", "k", "s", "S", "ſ", "\u212a", "é", "É", "\n", "\r\n", "ab", "AB", " ", "_", "1", "Z", "z", "\n\n"}
	pat := []string{"a", "b", "k", "s", "é", "z", "ab", "_", " ", "1"}
	rx := []string{"a+", "(ab)?", "[az]", "b{2,3}", "(a|b)", "\\w", "z", "ab", ".", "^", "$", "(?:ab)+", "k"}
	hits := 0
	for range 300000 {
		var text []byte
		for range r.Intn(25) {
			text = append(text, bits[r.Intn(len(bits))]...)
		}
		q := query{Case: r.Intn(2) == 0, Word: r.Intn(3) == 0, Regex: r.Intn(2) == 0}
		for range 1 + r.Intn(3) {
			if q.Regex {
				q.Text += rx[r.Intn(len(rx))]
			} else {
				q.Text += pat[r.Intn(len(pat))]
			}
		}
		if _, err := regexp.Compile(q.Text); q.Regex && err != nil {
			continue
		}
		if err := q.ready(); err != nil {
			t.Fatal(err)
		}
		a, b := "", ""
		q.each(text, func(l int, row []byte, at []int) { a += fmt.Sprint(l, string(row), at, cap(text)-cap(row)); hits++ })
		q.eachSlow(text, func(l int, row []byte, at []int) { b += fmt.Sprint(l, string(row), at, cap(text)-cap(row)) })
		if a != b {
			t.Fatalf("%+v in %q\n%s\n%s", q, text, a, b)
		}
	}
	if hits < 10000 {
		t.Fatal(hits)
	}
}
