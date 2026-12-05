package pdfutil

import (
	"bytes"
	"fmt"
	"image/color"
	"strconv"
	"testing"
)

// boxes reads each page's MediaBox, in page order, through the PDF's (newest) xref.
func boxes(t *testing.T, pdf []byte) [][4]float64 {
	t.Helper()
	m := startxrefRe.FindSubmatch(pdf)
	if m == nil {
		t.Fatal("no startxref")
	}
	at, _ := strconv.Atoi(string(m[1]))
	offsets, trailer, err := readXref(pdf, at)
	if err != nil {
		t.Fatal(err)
	}
	obj := func(n int) string {
		rest := pdf[offsets[n]:]
		head := fmt.Sprintf("%d 0 obj", n)
		if !bytes.HasPrefix(rest, []byte(head)) {
			t.Fatalf("object %d not at its offset", n)
		}
		return string(rest[len(head):bytes.Index(rest, []byte("endobj"))])
	}
	root, _ := strconv.Atoi(refRe.FindStringSubmatch(trailer[bytes.Index([]byte(trailer), []byte("/Root")):])[1])
	pagesN, _ := strconv.Atoi(refRe.FindStringSubmatch(obj(root))[1])
	var out [][4]float64
	for _, k := range refRe.FindAllStringSubmatch(obj(pagesN)[bytes.Index([]byte(obj(pagesN)), []byte("/Kids")):], -1) {
		n, _ := strconv.Atoi(k[1])
		mb := mediaBoxRe.FindStringSubmatch(obj(n))
		var b [4]float64
		for i := range b {
			b[i], _ = strconv.ParseFloat(mb[i+1], 64)
		}
		out = append(out, b)
	}
	return out
}

func TestFitPagesCropsEachPageToItsSize(t *testing.T) {
	in, err := WriteImages([]Page{
		{PNG: pngOf(t, 2, 2, color.White), Width: 294, Height: 635.04},
		{PNG: pngOf(t, 2, 2, color.White), Width: 600, Height: 450},
		{PNG: pngOf(t, 2, 2, color.White), Width: 292.08, Height: 700},
	})
	if err != nil {
		t.Fatal(err)
	}
	out := FitPages(in, []Size{{293.25, 633.75}, {600, 450}, {293.25, 699.5}})
	if !bytes.HasPrefix(out, in) {
		t.Fatal("the original bytes must be kept (an incremental update appends)")
	}
	got := boxes(t, out)
	want := [][4]float64{
		{0, 1.29, 293.25, 635.04}, // larger sheet: cropped from the right and the bottom, top-left kept
		{0, 0, 600, 450},          // already right
		{0, 0.5, 292.08, 700},     // narrower than asked: kept as it is
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("boxes = %v, want %v", got, want)
	}
	// It can be applied again (it follows the /Prev chain).
	again := FitPages(out, []Size{{100, 100}, {600, 450}, {293.25, 699.5}})
	if got := boxes(t, again); got[0] != [4]float64{0, 535.04, 100, 635.04} {
		t.Fatalf("second update: %v", got[0])
	}
}

func TestFitPagesLeavesAnUnexpectedPDFAlone(t *testing.T) {
	in, err := WriteImages([]Page{{PNG: pngOf(t, 1, 1, color.White), Width: 100, Height: 100}})
	if err != nil {
		t.Fatal(err)
	}
	if out := FitPages(in, []Size{{50, 50}, {50, 50}}); !bytes.Equal(out, in) {
		t.Error("page count differs from the sizes: want it unchanged")
	}
	if out := FitPages([]byte("not a pdf"), []Size{{50, 50}}); string(out) != "not a pdf" {
		t.Error("garbage: want it unchanged")
	}
}
