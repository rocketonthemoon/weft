package source

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
)

// page writes some code, and the elements that a page shows of it, more or less.
func page(r *rand.Rand, n int) (code string, nodes []Element, ups []int) {
	names := []string{"li", "b", "a", "p"}
	kids := make([]string, n)
	for i := range kids {
		kids[i] = names[r.IntN(len(names))]
	}
	var b strings.Builder
	b.WriteString("<!doctype html><html><body><ul class=\"list\">")
	for i, k := range kids {
		fmt.Fprintf(&b, "<%s class=\"c%d\"><i>Item %d</i></%s>", k, i%3, i/2, k)
	}
	b.WriteString("</ul></body></html>")
	for range r.IntN(3) { // the page did something with it
		kids = append(kids, names[r.IntN(len(names))])
	}
	nodes, ups = []Element{{Tag: "body", Kids: []string{"ul"}}, {Tag: "ul", Classes: []string{"list"}, Kids: kids}}, []int{-1, 0}
	nth := map[string]int{}
	for i, k := range kids {
		nodes, ups = append(nodes, Element{Tag: k, Classes: []string{fmt.Sprint("c", i%3)}, Kids: []string{"i"}, Nth: nth[k]}), append(ups, 1)
		nodes, ups = append(nodes, Element{Tag: "i", Text: fmt.Sprint("Item ", i/2)}), append(ups, len(nodes)-1)
		nth[k]++
	}
	return b.String(), nodes, ups
}

func places(t *testing.T, tags []*Tag, nodes []Element, ups []int) (out []string) {
	t.Helper()
	for i := range nodes {
		var path []Element
		for at := i; at >= 0; at = ups[at] {
			path = append(path, nodes[at])
		}
		f := Sorted(tags).Find("/", path)
		s := fmt.Sprint(f.Sure, f.Also)
		if f.Tag != nil {
			s += fmt.Sprint(" ", f.Tag.Line, ":", f.Tag.Col)
		}
		out = append(out, s)
	}
	return out
}

// What is remembered of the elements around others changes no answer.
func TestRemember(t *testing.T) {
	for seed := range uint64(40) {
		code, nodes, ups := page(rand.New(rand.NewPCG(seed, 1)), 1+int(seed))
		tags, err := project(t, map[string]string{"index.html": code}).Tags()
		if err != nil {
			t.Fatal(err)
		}
		plain := places(t, tags, nodes, ups)
		for i := range nodes {
			nodes[i].Remember()
		}
		if again := places(t, tags, nodes, ups); strings.Join(plain, "\n") != strings.Join(again, "\n") {
			t.Fatalf("%d:\n%s\n\n%s", seed, plain, again)
		}
	}
}
