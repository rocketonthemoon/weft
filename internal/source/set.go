package source

import (
	"slices"
	"strings"
)

// Set is all tags of a project, sorted by what they can be on a page. So each element is compared with a few of them.
type Set struct {
	tags  []*Tag
	files map[string][]*Tag
	names map[string]*named // by the element that they become, in small letters
	then  map[[2]string][]*Tag
}

type named struct {
	free  []int32 // places in tags of those without a class that is always there
	class map[string][]int32
}

// Sorted sorts tags. Their order stays.
func Sorted(tags []*Tag) *Set {
	x := &Set{tags: tags, files: map[string][]*Tag{}, names: map[string]*named{}, then: map[[2]string][]*Tag{}}
	often := map[string]int{}
	for from := 0; from < len(tags); {
		to := from + 1
		for to < len(tags) && tags[to].File == tags[from].File {
			to++
		}
		x.files[tags[from].File] = append(x.files[tags[from].File], tags[from:to]...)
		from = to
	}
	for _, t := range tags {
		for _, c := range t.look().fixed {
			often[c]++
		}
	}
	for i, t := range tags {
		name := t.look().name
		if name == "" {
			continue
		}
		name = strings.ToLower(name)
		n := x.names[name]
		if n == nil {
			n = &named{class: map[string][]int32{}}
			x.names[name] = n
		}
		best := ""
		for _, c := range t.look().fixed { // the one that the fewest others have
			if best == "" || often[c] < often[best] {
				best = c
			}
		}
		if best == "" {
			n.free = append(n.free, int32(i))
		} else {
			n.class[best] = append(n.class[best], int32(i))
		}
	}
	return x
}

// could gives the tags that can have made an element, in their order. All others can't.
func (x *Set) could(e Element) []*Tag {
	n := x.names[strings.ToLower(e.Tag)]
	if n == nil {
		return nil
	}
	places := slices.Clone(n.free)
	for i, c := range e.Classes {
		if !slices.Contains(e.Classes[:i], c) {
			places = append(places, n.class[c]...)
		}
	}
	slices.Sort(places)
	out := make([]*Tag, len(places))
	for i, p := range places {
		out[i] = x.tags[p]
	}
	return out
}

// filesOf gives the tags of the file that a page names. The page can say more folders than the project has; the longest name counts.
func (x *Set) filesOf(says string) []*Tag {
	says = strings.ReplaceAll(says, "\\", "/")
	for {
		if t := x.files[says]; len(t) > 0 {
			return t
		}
		_, rest, ok := strings.Cut(says, "/")
		if !ok {
			return nil
		}
		says = rest
	}
}

// scan is Scan that remembers: a page asks about many elements of the same file.
func (x *Set) scan(name, code string) []*Tag {
	k := [2]string{name, code}
	t, ok := x.then[k]
	if !ok {
		if len(x.then) > 200 {
			clearMap(x.then)
		}
		t = Scan(name, code)
		x.then[k] = t
	}
	return t
}

func clearMap(m map[[2]string][]*Tag) {
	for k := range m {
		delete(m, k)
	}
}
