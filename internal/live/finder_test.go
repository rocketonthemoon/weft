package live

import (
	"fmt"
	"math/rand"
	"slices"
	"strings"
	"testing"
)

func findFilesSlow(all []string, q string) []string {
	words := strings.Fields(strings.ToLower(q))
	all = slices.DeleteFunc(slices.Clone(all), func(f string) bool {
		f2 := strings.ToLower(f)
		return slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(f2, w) })
	})
	score := func(f string) int {
		n := len(f)
		if len(words) > 0 && strings.Contains(strings.ToLower(f[strings.LastIndex(f, "/")+1:]), words[len(words)-1]) {
			n -= 1000
		}
		return n
	}
	slices.SortStableFunc(all, func(a, b string) int { return score(a) - score(b) })
	return append([]string{}, all[:min(len(all), 30)]...)
}

func TestFinderStartsWithFilesThatPeopleWrite(t *testing.T) {
	got := findFiles([]string{".gitignore", "bun.lock", "package-lock.json", "src/clock.ts", "README.md"}, "")
	if want := []string{"README.md", "src/clock.ts", "bun.lock", ".gitignore", "package-lock.json"}; !slices.Equal(got, want) {
		t.Fatal(got)
	}
	if got := findFiles([]string{"src/lock.ts", "bun.lock"}, "lock"); got[0] != "bun.lock" {
		t.Fatal(got)
	}
}

func TestFinderFindsTheSame(t *testing.T) {
	r := rand.New(rand.NewSource(2))
	bit := func() string { return []string{"a", "B", "ab", "Ba", "/", "x/", "É", "k"}[r.Intn(8)] }
	for range 3000 {
		var all []string
		for range r.Intn(120) {
			n := ""
			for range 1 + r.Intn(6) {
				n += bit()
			}
			all = append(all, n)
		}
		q := ""
		for range r.Intn(4) {
			q += []string{"a", "b", " ", "ab", "é"}[r.Intn(5)]
		}
		if a, b := findFiles(all, q), findFilesSlow(all, q); fmt.Sprint(a) != fmt.Sprint(b) {
			t.Fatalf("%q\n%v\n%v", q, a, b)
		}
	}
}
