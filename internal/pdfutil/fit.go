package pdfutil

import (
	"bytes"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
)

// Size is a page size in points.
type Size struct{ Width, Height float64 }

var (
	startxrefRe = regexp.MustCompile(`startxref\s+(\d+)\s+%%EOF\s*$`)
	xrefSubRe   = regexp.MustCompile(`^(\d+) (\d+)$`)
	refRe       = regexp.MustCompile(`(\d+) 0 R`)
	mediaBoxRe  = regexp.MustCompile(`/MediaBox\s*\[\s*([-0-9.]+)\s+([-0-9.]+)\s+([-0-9.]+)\s+([-0-9.]+)\s*\]`)
	prevRe      = regexp.MustCompile(`\s*/Prev\s+\d+`)
)

// FitPages crops the pages of a PDF Chrome printed to want, one size per page in page order.
//
// Chrome lays each page out at the size its @page rule asks for, then rounds the sheet to a grid of its own, so a
// sheet can come out a little larger than the page and show a white hairline along its right or bottom edge, or a
// little smaller, which makes Chrome shrink the content to fit. The export asks for pages 1 px larger than the
// artboard, so Chrome never shrinks; FitPages then crops each page's box to want, keeping the top-left corner, where
// Chrome draws from.
//
// The original bytes are kept: the corrected page objects are appended as an incremental update (a new xref section
// that points back to the old one). FitPages returns pdf unchanged when it cannot read the PDF's structure (one
// classic xref table and trailer, as Chrome writes) or the PDF has a different number of pages than want.
func FitPages(pdf []byte, want []Size) []byte {
	out, err := fitPages(pdf, want)
	if err != nil {
		return pdf
	}
	return out
}

func fitPages(pdf []byte, want []Size) ([]byte, error) {
	m := startxrefRe.FindSubmatch(pdf)
	if m == nil {
		return nil, fmt.Errorf("no startxref")
	}
	xrefAt, _ := strconv.Atoi(string(m[1]))
	offsets, trailer, err := readXref(pdf, xrefAt)
	if err != nil {
		return nil, err
	}
	object := func(n int) (string, error) {
		off, ok := offsets[n]
		if !ok || off >= len(pdf) {
			return "", fmt.Errorf("object %d not in xref", n)
		}
		rest := pdf[off:]
		head := fmt.Sprintf("%d 0 obj", n)
		if !bytes.HasPrefix(rest, []byte(head)) {
			return "", fmt.Errorf("object %d not at its offset", n)
		}
		end := bytes.Index(rest, []byte("endobj"))
		if end < 0 {
			return "", fmt.Errorf("object %d has no end", n)
		}
		return string(rest[len(head):end]), nil
	}
	ref := func(dict, key string) (int, error) {
		mm := regexp.MustCompile(regexp.QuoteMeta(key) + `\s+(\d+) 0 R`).FindStringSubmatch(dict)
		if mm == nil {
			return 0, fmt.Errorf("no %s", key)
		}
		return strconv.Atoi(mm[1])
	}

	root, err := ref(trailer, "/Root")
	if err != nil {
		return nil, err
	}
	catalog, err := object(root)
	if err != nil {
		return nil, err
	}
	pagesRoot, err := ref(catalog, "/Pages")
	if err != nil {
		return nil, err
	}
	// Walk the page tree in order.
	var pages []int
	var walk func(n, depth int) error
	walk = func(n, depth int) error {
		if depth > 32 {
			return fmt.Errorf("page tree too deep")
		}
		body, err := object(n)
		if err != nil {
			return err
		}
		if strings.Contains(body, "/Type /Pages") || strings.Contains(body, "/Type/Pages") {
			kids := regexp.MustCompile(`/Kids\s*\[([^\]]*)\]`).FindStringSubmatch(body)
			if kids == nil {
				return fmt.Errorf("pages node %d has no kids", n)
			}
			for _, k := range refRe.FindAllStringSubmatch(kids[1], -1) {
				kn, _ := strconv.Atoi(k[1])
				if err := walk(kn, depth+1); err != nil {
					return err
				}
			}
			return nil
		}
		pages = append(pages, n)
		return nil
	}
	if err := walk(pagesRoot, 0); err != nil {
		return nil, err
	}
	if len(pages) != len(want) {
		return nil, fmt.Errorf("%d pages for %d sizes", len(pages), len(want))
	}

	var buf bytes.Buffer
	buf.Write(pdf)
	if !bytes.HasSuffix(pdf, []byte("\n")) {
		buf.WriteByte('\n')
	}
	newOffsets := map[int]int{}
	for i, n := range pages {
		body, err := object(n)
		if err != nil {
			return nil, err
		}
		mb := mediaBoxRe.FindStringSubmatchIndex(body)
		if mb == nil {
			return nil, fmt.Errorf("page %d has no MediaBox", i+1)
		}
		var v [4]float64
		for j := range v {
			v[j], err = strconv.ParseFloat(body[mb[2+2*j]:mb[3+2*j]], 64)
			if err != nil {
				return nil, err
			}
		}
		w := math.Min(v[2]-v[0], want[i].Width)
		h := math.Min(v[3]-v[1], want[i].Height)
		box := fmt.Sprintf("/MediaBox [%s %s %s %s]", fnum(v[0]), fnum(v[3]-h), fnum(v[0]+w), fnum(v[3]))
		newOffsets[n] = buf.Len()
		fmt.Fprintf(&buf, "%d 0 obj%s%s%sendobj\n", n, body[:mb[0]], box, body[mb[1]:])
	}

	xref := buf.Len()
	buf.WriteString("xref\n0 1\n0000000000 65535 f \n")
	for _, n := range pages {
		fmt.Fprintf(&buf, "%d 1\n%010d 00000 n \n", n, newOffsets[n])
	}
	t := prevRe.ReplaceAllString(trailer, "")
	t = strings.TrimSuffix(strings.TrimSpace(t), ">>")
	fmt.Fprintf(&buf, "trailer\n%s\n/Prev %d>>\nstartxref\n%d\n%%%%EOF\n", t, xrefAt, xref)
	return buf.Bytes(), nil
}

// readXref reads the classic xref table at off and the trailer after it, then the older sections its /Prev chain
// points to (a newer entry wins). The trailer returned is the newest.
func readXref(pdf []byte, off int) (map[int]int, string, error) {
	offsets := map[int]int{}
	var newest string
	for i := 0; off > 0; i++ {
		if i > 64 {
			return nil, "", fmt.Errorf("xref chain too long")
		}
		section, trailer, err := readXrefSection(pdf, off)
		if err != nil {
			return nil, "", err
		}
		for n, o := range section {
			if _, ok := offsets[n]; !ok {
				offsets[n] = o
			}
		}
		if i == 0 {
			newest = trailer
		}
		off = 0
		if m := regexp.MustCompile(`/Prev\s+(\d+)`).FindStringSubmatch(trailer); m != nil {
			off, _ = strconv.Atoi(m[1])
		}
	}
	return offsets, newest, nil
}

// readXrefSection reads one classic xref table at off and the trailer dictionary after it.
func readXrefSection(pdf []byte, off int) (map[int]int, string, error) {
	if off <= 0 || off >= len(pdf) || !bytes.HasPrefix(pdf[off:], []byte("xref")) {
		return nil, "", fmt.Errorf("no xref table at %d", off)
	}
	end := bytes.Index(pdf[off:], []byte("trailer"))
	if end < 0 {
		return nil, "", fmt.Errorf("no trailer")
	}
	lines := strings.Split(strings.ReplaceAll(string(pdf[off+4:off+end]), "\r", "\n"), "\n")
	offsets := map[int]int{}
	obj := 0
	for _, ln := range lines {
		ln = strings.TrimSpace(ln)
		if ln == "" {
			continue
		}
		if sm := xrefSubRe.FindStringSubmatch(ln); sm != nil {
			obj, _ = strconv.Atoi(sm[1])
			continue
		}
		f := strings.Fields(ln)
		if len(f) != 3 {
			return nil, "", fmt.Errorf("bad xref line %q", ln)
		}
		if f[2] == "n" {
			o, err := strconv.Atoi(f[0])
			if err != nil {
				return nil, "", err
			}
			offsets[obj] = o
		}
		obj++
	}
	rest := pdf[off+end+len("trailer"):]
	s := bytes.Index(rest, []byte("<<"))
	e := bytes.Index(rest, []byte("startxref"))
	if s < 0 || e < s {
		return nil, "", fmt.Errorf("bad trailer")
	}
	return offsets, strings.TrimSpace(string(rest[s:e])), nil
}

func fnum(f float64) string {
	s := strconv.FormatFloat(math.Round(f*1000)/1000, 'f', -1, 64)
	if s == "-0" {
		return "0"
	}
	return s
}
