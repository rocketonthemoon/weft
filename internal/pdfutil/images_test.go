package pdfutil

import (
	"bytes"
	"compress/zlib"
	"image"
	"image/color"
	"image/png"
	"io"
	"regexp"
	"strconv"
	"testing"
)

func pngOf(t *testing.T, w, h int, c color.Color) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, c)
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestWriteOnePagePerImageWithItsSize(t *testing.T) {
	out, err := WriteImages([]Page{
		{PNG: pngOf(t, 8, 6, color.NRGBA{R: 76, G: 125, B: 255, A: 255}), Width: 300, Height: 225},
		{PNG: pngOf(t, 4, 2, color.NRGBA{R: 255, A: 128}), Width: 150, Height: 90.5},
	})
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	if !bytes.HasPrefix(out, []byte("%PDF-1.4\n")) || !bytes.HasSuffix(out, []byte("%%EOF\n")) {
		t.Fatalf("not a PDF: %q…", s[:20])
	}
	if got := regexp.MustCompile(`/Type /Page /`).FindAllString(s, -1); len(got) != 2 {
		t.Fatalf("pages = %d, want 2", len(got))
	}
	for _, want := range []string{"/Count 2", "/MediaBox [0 0 300 225]", "/MediaBox [0 0 150 90.5]", "/Width 8 /Height 6", "/Width 4 /Height 2"} {
		if !bytes.Contains(out, []byte(want)) {
			t.Errorf("missing %q", want)
		}
	}
	if n := bytes.Count(out, []byte("/SMask")); n != 1 {
		t.Errorf("soft masks = %d, want 1 (only the translucent page)", n)
	}

	// The xref offsets point at their objects.
	m := regexp.MustCompile(`startxref\n(\d+)`).FindStringSubmatch(s)
	xref, _ := strconv.Atoi(m[1])
	if !bytes.HasPrefix(out[xref:], []byte("xref\n")) {
		t.Fatal("startxref does not point at the xref table")
	}
	entries := regexp.MustCompile(`(\d{10}) 00000 n `).FindAllStringSubmatch(s[xref:], -1)
	for i, e := range entries {
		off, _ := strconv.Atoi(e[1])
		if want := strconv.Itoa(i+1) + " 0 obj"; !bytes.HasPrefix(out[off:], []byte(want)) {
			t.Fatalf("xref entry %d points at %q", i+1, out[off:off+10])
		}
	}

	// The first image's pixels decode back to its color.
	img := regexp.MustCompile(`(?s)/Width 8 /Height 6 /ColorSpace /DeviceRGB /BitsPerComponent 8 /Filter /FlateDecode /Length (\d+) >>\nstream\n`).FindStringSubmatchIndex(s)
	n, _ := strconv.Atoi(s[img[2]:img[3]])
	zr, err := zlib.NewReader(bytes.NewReader(out[img[1] : img[1]+n]))
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(zr)
	if len(raw) != 8*6*3 || raw[0] != 76 || raw[1] != 125 || raw[2] != 255 {
		t.Fatalf("pixels = %d bytes starting %v", len(raw), raw[:3])
	}
}

func TestWriteRejectsNoPagesAndBadInput(t *testing.T) {
	if _, err := WriteImages(nil); err == nil {
		t.Error("no pages: want an error")
	}
	if _, err := WriteImages([]Page{{PNG: []byte("nope"), Width: 10, Height: 10}}); err == nil {
		t.Error("not a PNG: want an error")
	}
	if _, err := WriteImages([]Page{{PNG: pngOf(t, 1, 1, color.White), Width: 0, Height: 10}}); err == nil {
		t.Error("no size: want an error")
	}
}
