package pdfutil

import (
	"bytes"
	"fmt"
	"regexp"
	"strings"
	"testing"
)

// classicPDF writes a PDF from object bodies (object i+1 is objs[i]) with a classic xref table.
func classicPDF(root int, objs ...string) []byte {
	var b bytes.Buffer
	b.WriteString("%PDF-1.3\n")
	offs := make([]int, len(objs))
	for i, o := range objs {
		offs[i] = b.Len()
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	x := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(objs)+1)
	for _, o := range offs {
		fmt.Fprintf(&b, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root %d 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, root, x)
	return b.Bytes()
}

// pagesOf reads a PDF back: its pages' dictionaries in order, with each content stream's data.
func pagesOf(t *testing.T, pdf []byte) (pages []string, contents []string) {
	t.Helper()
	d, err := readDoc(pdf)
	if err != nil {
		t.Fatalf("merged PDF does not read back: %v", err)
	}
	nums, _, _, err := d.pageTree()
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range nums {
		head, _, err := d.object(n)
		if err != nil {
			t.Fatal(err)
		}
		pages = append(pages, string(head))
		c := regexp.MustCompile(`/Contents (\d+) 0 R`).FindStringSubmatch(string(head))
		if c == nil {
			contents = append(contents, "")
			continue
		}
		var cn int
		fmt.Sscan(c[1], &cn)
		_, tail, err := d.object(cn)
		if err != nil {
			t.Fatal(err)
		}
		contents = append(contents, strings.TrimSuffix(strings.TrimPrefix(string(tail), "\nstream\n"), "\nendstream"))
	}
	return pages, contents
}

func TestMergeKeepsPagesInOrderWithTheirContent(t *testing.T) {
	// Two pages; the second has a picture with a soft mask.
	a := classicPDF(1,
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R 4 0 R] /Count 2 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 100 50] /Contents 5 0 R >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 60] /Resources << /XObject << /Im0 6 0 R >> >> >>",
		"<< /Length 3 >>\nstream\nq Q\nendstream",
		"<< /Type /XObject /Subtype /Image /SMask 7 0 R /Length 1 >>\nstream\nx\nendstream",
		"<< /Type /XObject /Subtype /Image /Length 4 >>\nstream\nmask\nendstream",
	)
	// Quartz-style: resources and the media box inherited from the page tree, a /Length given by reference, and
	// "endobj" inside the stream data.
	data := "q endobj 1 0 0 1 0 0 cm Q"
	b := classicPDF(1,
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 /MediaBox [0 0 300 70] /Resources << /Font << /F1 6 0 R >> >> >>",
		"<< /Type /Page /Parent 2 0 R /Contents 4 0 R >>",
		"<< /Length 5 0 R >>\nstream\n"+data+"\nendstream",
		fmt.Sprint(len(data)),
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
	)
	out, err := Merge([][]byte{a, b})
	if err != nil {
		t.Fatal(err)
	}
	pages, contents := pagesOf(t, out)
	if len(pages) != 3 {
		t.Fatalf("pages = %d, want 3", len(pages))
	}
	for i, want := range []string{"/MediaBox [0 0 100 50]", "/MediaBox [0 0 200 60]", "/MediaBox [0 0 300 70]"} {
		if !strings.Contains(pages[i], want) || !strings.Contains(pages[i], "/Parent 2 0 R") {
			t.Errorf("page %d = %s, want %s under the new page tree", i+1, pages[i], want)
		}
	}
	if contents[0] != "q Q" {
		t.Errorf("content = %q, want the first page's own", contents[0])
	}
	if mask := regexp.MustCompile(`/SMask (\d+) 0 R`).FindSubmatch(out); mask == nil || !regexp.MustCompile(`(?s)\n`+string(mask[1])+` 0 obj\s+[^\n]*\nstream\nmask\n`).Match(out) {
		t.Error("the picture lost its soft mask")
	}
	if !regexp.MustCompile(`/Resources << /Font << /F1 \d+ 0 R >> >>`).MatchString(pages[2]) {
		t.Errorf("inherited resources not written into the page: %s", pages[2])
	}
	if contents[2] != data {
		t.Errorf("content = %q, want %q", contents[2], data)
	}
	if !regexp.MustCompile(`<< /Length \d+ >>\nstream`).Match(out) || bytes.Contains(out, []byte("/Length 5 0 R")) {
		t.Error("a /Length by reference should become a number")
	}
	if n := bytes.Count(out, []byte("/Type /Catalog")); n != 1 {
		t.Errorf("catalogs = %d, want 1", n)
	}
	// The merged PDF is one classic xref section, so FitPages can crop it.
	fit := FitPages(out, []Size{{100, 40}, {200, 60}, {300, 70}})
	if bytes.Equal(fit, out) {
		t.Fatal("FitPages could not read the merged PDF")
	}
}

func TestMergeRefusesWhatItCannotRead(t *testing.T) {
	if _, err := Merge(nil); err == nil {
		t.Error("merging nothing should fail")
	}
	if _, err := Merge([][]byte{[]byte("%PDF-1.5\nnot really\n")}); err == nil {
		t.Error("a PDF without a classic xref should fail")
	}
}
