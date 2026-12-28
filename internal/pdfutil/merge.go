package pdfutil

import (
	"bytes"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
)

var (
	objRefRe   = regexp.MustCompile(`\b(\d+)\s+(\d+)\s+R\b`)
	streamRe   = regexp.MustCompile(`>>\s*stream(\r\n|\n|\r)`)
	lengthRe   = regexp.MustCompile(`/Length\s+(\d+)(\s+(\d+)\s+R)?`)
	parentRe   = regexp.MustCompile(`/Parent\s+(\d+\s+\d+\s+R|null)`)
	versionRe  = regexp.MustCompile(`^%PDF-1\.(\d)`)
	inheritKey = []string{"/Resources", "/MediaBox", "/CropBox", "/Rotate"}
)

// Merge joins PDFs into one, their pages in order. It reads PDFs whose cross-reference data is a classic xref table
// (as Chrome, WebKit and Quartz write them), and returns an error for any other.
//
// Each document's objects are copied with new numbers, except its catalog, page tree and document info: the merged
// PDF has a catalog and one flat page tree of its own. A page gets the attributes it inherited from its old page tree
// (resources, boxes, rotation) written into it.
func Merge(pdfs [][]byte) ([]byte, error) {
	if len(pdfs) == 0 {
		return nil, errors.New("pdfutil: nothing to merge")
	}
	var buf bytes.Buffer
	minor := 4
	for _, p := range pdfs {
		if m := versionRe.FindSubmatch(p); m != nil {
			minor = max(minor, int(m[1][0]-'0'))
		}
	}
	fmt.Fprintf(&buf, "%%PDF-1.%d\n%%\xe2\xe3\xcf\xd3\n", minor)
	offsets := []int{0, 0, 0} // 1 is the catalog and 2 the page tree, written last
	var kids []int
	for i, p := range pdfs {
		d, err := readDoc(p)
		if err != nil {
			return nil, fmt.Errorf("pdfutil: document %d: %w", i+1, err)
		}
		pages, inherited, skip, err := d.pageTree()
		if err != nil {
			return nil, fmt.Errorf("pdfutil: document %d: %w", i+1, err)
		}
		nums := make([]int, 0, len(d.offsets))
		for n := range d.offsets {
			if !skip[n] {
				nums = append(nums, n)
			}
		}
		sort.Ints(nums)
		renum := make(map[int]int, len(nums))
		for _, n := range nums {
			renum[n] = len(offsets)
			offsets = append(offsets, 0)
		}
		rewrite := func(b []byte) []byte {
			return objRefRe.ReplaceAllFunc(b, func(ref []byte) []byte {
				n := 0
				for _, c := range ref {
					if c < '0' || c > '9' {
						break
					}
					n = n*10 + int(c-'0')
				}
				if nn, ok := renum[n]; ok {
					return fmt.Appendf(nil, "%d 0 R", nn)
				}
				return []byte("null") // a reference to an object left out (or missing) reads as null
			})
		}
		isPage := map[int]bool{}
		for _, n := range pages {
			isPage[n] = true
			kids = append(kids, renum[n])
		}
		for _, n := range nums {
			head, tail, err := d.object(n)
			if err != nil {
				return nil, fmt.Errorf("pdfutil: document %d: %w", i+1, err)
			}
			if isPage[n] && inherited[n] != "" {
				head = insertIntoDict(head, inherited[n])
			}
			head = rewrite(head)
			if isPage[n] {
				head = parentRe.ReplaceAll(head, []byte("/Parent 2 0 R"))
			}
			offsets[renum[n]] = buf.Len()
			fmt.Fprintf(&buf, "%d 0 obj\n", renum[n])
			buf.Write(head)
			buf.Write(tail)
			buf.WriteString("\nendobj\n")
		}
	}
	if len(kids) == 0 {
		return nil, errors.New("pdfutil: no pages to merge")
	}
	offsets[1] = buf.Len()
	buf.WriteString("1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n")
	offsets[2] = buf.Len()
	buf.WriteString("2 0 obj\n<< /Type /Pages /Kids [")
	for _, k := range kids {
		fmt.Fprintf(&buf, " %d 0 R", k)
	}
	fmt.Fprintf(&buf, " ] /Count %d >>\nendobj\n", len(kids))
	xref := buf.Len()
	fmt.Fprintf(&buf, "xref\n0 %d\n0000000000 65535 f \n", len(offsets))
	for _, off := range offsets[1:] {
		fmt.Fprintf(&buf, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&buf, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offsets), xref)
	return buf.Bytes(), nil
}

// insertIntoDict adds entries just inside the end of the dictionary that head (an object's text before any stream)
// holds.
func insertIntoDict(head []byte, entries string) []byte {
	end := bytes.LastIndex(head, []byte(">>"))
	if end < 0 {
		return head
	}
	out := make([]byte, 0, len(head)+len(entries)+2)
	out = append(out, head[:end]...)
	out = append(out, ' ')
	out = append(out, entries...)
	out = append(out, ' ')
	return append(out, head[end:]...)
}

type doc struct {
	pdf     []byte
	offsets map[int]int
	trailer string
}

func readDoc(pdf []byte) (*doc, error) {
	m := startxrefRe.FindSubmatch(pdf)
	if m == nil {
		return nil, errors.New("no startxref")
	}
	at, _ := strconv.Atoi(string(m[1]))
	offsets, trailer, err := readXref(pdf, at)
	if err != nil {
		return nil, err
	}
	return &doc{pdf: pdf, offsets: offsets, trailer: trailer}, nil
}

func matchObjHeader(b []byte, want int) int {
	i := 0
	isWS := func(c byte) bool { return c == ' ' || c == '\t' || c == '\r' || c == '\n' || c == '\f' || c == '\v' }
	for i < len(b) && isWS(b[i]) {
		i++
	}
	start := i
	num := 0
	for i < len(b) && b[i] >= '0' && b[i] <= '9' {
		num = num*10 + int(b[i]-'0')
		i++
	}
	if i == start || num != want {
		return -1
	}
	ws := i
	for i < len(b) && isWS(b[i]) {
		i++
	}
	if i == ws {
		return -1
	}
	gen := i
	for i < len(b) && b[i] >= '0' && b[i] <= '9' {
		i++
	}
	if i == gen {
		return -1
	}
	ws = i
	for i < len(b) && isWS(b[i]) {
		i++
	}
	if i == ws || !bytes.HasPrefix(b[i:], []byte("obj")) {
		return -1
	}
	return i + 3
}

// object returns object n's text after "n g obj": head, up to and including its dictionary when it is a stream, and
// tail, the stream ("stream", its data and "endstream") or nothing.
func (d *doc) object(n int) (head, tail []byte, err error) {
	off, ok := d.offsets[n]
	if !ok || off >= len(d.pdf) {
		return nil, nil, fmt.Errorf("object %d not in xref", n)
	}
	rest := d.pdf[off:]
	endHdr := matchObjHeader(rest, n)
	if endHdr < 0 {
		return nil, nil, fmt.Errorf("object %d not at its offset", n)
	}
	rest = rest[endHdr:]
	end := bytes.Index(rest, []byte("endobj"))
	s := streamRe.FindSubmatchIndex(rest)
	if s == nil || (end >= 0 && end < s[0]) {
		if end < 0 {
			return nil, nil, fmt.Errorf("object %d has no end", n)
		}
		return bytes.TrimSpace(rest[:end]), nil, nil
	}
	head = rest[:s[0]+2] // through the dictionary's ">>"
	dataAt := s[1]
	length := -1
	if lm := lengthRe.FindSubmatch(head); lm != nil {
		if lm[2] == nil {
			length, _ = strconv.Atoi(string(lm[1]))
		} else if ln, err := strconv.Atoi(string(lm[1])); err == nil {
			if lh, _, err := d.object(ln); err == nil {
				length, _ = strconv.Atoi(string(bytes.TrimSpace(lh)))
			}
		}
	}
	var dataEnd int
	if length >= 0 && dataAt+length <= len(rest) && bytes.HasPrefix(bytes.TrimLeft(rest[dataAt+length:], "\r\n"), []byte("endstream")) {
		dataEnd = dataAt + length
	} else if e := bytes.Index(rest[dataAt:], []byte("endstream")); e >= 0 {
		dataEnd = dataAt + e // no usable length: the data ends at "endstream" (less the line break before it)
		for dataEnd > dataAt && (rest[dataEnd-1] == '\n' || rest[dataEnd-1] == '\r') {
			dataEnd--
		}
		length = dataEnd - dataAt
	} else {
		return nil, nil, fmt.Errorf("object %d: stream has no end", n)
	}
	// A /Length given as a reference becomes a number, so the merged stream needs no other object.
	if lm := lengthRe.FindSubmatchIndex(head); lm != nil && lm[4] >= 0 {
		head = append(append(append([]byte{}, head[:lm[0]]...), fmt.Appendf(nil, "/Length %d", length)...), head[lm[1]:]...)
	}
	tail = append(append([]byte("\nstream\n"), rest[dataAt:dataEnd]...), "\nendstream"...)
	return head, tail, nil
}

// pageTree returns the document's pages in order, each page's inherited attributes it lacks (as dictionary entries
// to add), and the objects the merge leaves out: the catalog, the page tree's inner nodes and the document info.
func (d *doc) pageTree() (pages []int, inherited map[int]string, skip map[int]bool, err error) {
	refOf := func(dict []byte, key string) (int, bool) {
		m := regexp.MustCompile(regexp.QuoteMeta(key) + `\s+(\d+)\s+\d+\s+R`).FindSubmatch(dict)
		if m == nil {
			return 0, false
		}
		n, _ := strconv.Atoi(string(m[1]))
		return n, true
	}
	skip = map[int]bool{}
	inherited = map[int]string{}
	trailer := []byte(d.trailer)
	root, ok := refOf(trailer, "/Root")
	if !ok {
		return nil, nil, nil, errors.New("no /Root")
	}
	skip[root] = true
	if info, ok := refOf(trailer, "/Info"); ok {
		skip[info] = true
	}
	catalog, _, err := d.object(root)
	if err != nil {
		return nil, nil, nil, err
	}
	top, ok := refOf(catalog, "/Pages")
	if !ok {
		return nil, nil, nil, errors.New("no /Pages")
	}
	var walk func(n, depth int, inh map[string]string) error
	walk = func(n, depth int, inh map[string]string) error {
		if depth > 32 {
			return errors.New("page tree too deep")
		}
		body, _, err := d.object(n)
		if err != nil {
			return err
		}
		if !regexp.MustCompile(`/Type\s*/Pages\b`).Match(body) {
			pages = append(pages, n)
			var extra []byte
			for _, k := range inheritKey {
				if v, ok := inh[k]; ok && dictValue(body, k) == "" {
					extra = fmt.Appendf(extra, "%s %s ", k, v)
				}
			}
			inherited[n] = string(bytes.TrimSpace(extra))
			return nil
		}
		skip[n] = true
		next := make(map[string]string, len(inh))
		for k, v := range inh {
			next[k] = v
		}
		for _, k := range inheritKey {
			if v := dictValue(body, k); v != "" {
				next[k] = v
			}
		}
		kids := regexp.MustCompile(`/Kids\s*\[([^\]]*)\]`).FindSubmatch(body)
		if kids == nil {
			return fmt.Errorf("pages node %d has no kids", n)
		}
		for _, k := range objRefRe.FindAllSubmatch(kids[1], -1) {
			kn, _ := strconv.Atoi(string(k[1]))
			if err := walk(kn, depth+1, next); err != nil {
				return err
			}
		}
		return nil
	}
	if err := walk(top, 0, nil); err != nil {
		return nil, nil, nil, err
	}
	return pages, inherited, skip, nil
}

// dictValue returns the value of key in the top level of the dictionary that body holds: a reference, a nested
// dictionary, an array or a single token. It returns "" when key is not there.
func dictValue(body []byte, key string) string {
	depth := 0
	for i := 0; i < len(body); i++ {
		switch {
		case bytes.HasPrefix(body[i:], []byte("<<")):
			depth++
			i++
		case bytes.HasPrefix(body[i:], []byte(">>")):
			depth--
			i++
		case body[i] == '[':
			depth++
		case body[i] == ']':
			depth--
		case depth == 1 && bytes.HasPrefix(body[i:], []byte(key)) && (i+len(key) == len(body) || !isNameChar(body[i+len(key)])):
			return valueAt(bytes.TrimLeft(body[i+len(key):], " \t\r\n"))
		}
	}
	return ""
}

func isNameChar(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-' || c == '.'
}

// valueAt returns the PDF value at the start of b.
func valueAt(b []byte) string {
	if m := regexp.MustCompile(`^\d+\s+\d+\s+R\b`).Find(b); m != nil {
		return string(m)
	}
	open, closing := "", ""
	switch {
	case bytes.HasPrefix(b, []byte("<<")):
		open, closing = "<<", ">>"
	case bytes.HasPrefix(b, []byte("[")):
		open, closing = "[", "]"
	}
	if open != "" {
		depth := 0
		for i := 0; i < len(b); {
			switch {
			case bytes.HasPrefix(b[i:], []byte(open)):
				depth++
				i += len(open)
			case bytes.HasPrefix(b[i:], []byte(closing)):
				depth--
				i += len(closing)
				if depth == 0 {
					return string(b[:i])
				}
			default:
				i++
			}
		}
		return ""
	}
	end := bytes.IndexAny(b, " \t\r\n/>]")
	if end < 0 {
		end = len(b)
	}
	return string(b[:end])
}
