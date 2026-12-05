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

// streamPixels returns the decompressed samples of the first image stream with the given dictionary prefix.
func streamPixels(t *testing.T, out []byte, dictRE string) []byte {
	t.Helper()
	s := string(out)
	m := regexp.MustCompile(`(?s)` + dictRE + `[^>]*/Length (\d+) >>\nstream\n`).FindStringSubmatchIndex(s)
	if m == nil {
		t.Fatalf("no stream matching %q", dictRE)
	}
	n, _ := strconv.Atoi(s[m[2]:m[3]])
	zr, err := zlib.NewReader(bytes.NewReader(out[m[1] : m[1]+n]))
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(zr)
	return raw
}

func TestWriteImagesTakesDecodedImages(t *testing.T) {
	// Premultiplied: half-transparent red is stored as (128, 0, 0, 128) and written straight, as (255, 0, 0).
	rgba := image.NewRGBA(image.Rect(0, 0, 3, 2))
	for i := 0; i < len(rgba.Pix); i += 4 {
		copy(rgba.Pix[i:], []byte{128, 0, 0, 128})
	}
	rgba.Pix[0], rgba.Pix[3] = 0, 0 // one transparent pixel
	opaque := image.NewNRGBA(image.Rect(0, 0, 2, 2))
	for i := 0; i < len(opaque.Pix); i += 4 {
		copy(opaque.Pix[i:], []byte{10, 20, 30, 255})
	}
	out, err := WriteImages([]Page{{Image: rgba, Width: 3, Height: 2}, {Image: opaque, Width: 2, Height: 2}})
	if err != nil {
		t.Fatal(err)
	}
	rgb := streamPixels(t, out, `/Width 3 /Height 2 /ColorSpace /DeviceRGB`)
	if len(rgb) != 18 || rgb[0] != 0 || rgb[3] != 255 || rgb[4] != 0 {
		t.Fatalf("straight RGB = %v", rgb)
	}
	alpha := streamPixels(t, out, `/Width 3 /Height 2 /ColorSpace /DeviceGray`)
	if len(alpha) != 6 || alpha[0] != 0 || alpha[1] != 128 {
		t.Fatalf("alpha = %v", alpha)
	}
	if n := bytes.Count(out, []byte("/SMask")); n != 1 {
		t.Errorf("soft masks = %d, want 1: an opaque image needs none", n)
	}
	if rgb := streamPixels(t, out, `/Width 2 /Height 2 /ColorSpace /DeviceRGB`); !bytes.Equal(rgb[:3], []byte{10, 20, 30}) {
		t.Fatalf("NRGBA pixels = %v", rgb)
	}
}

func TestImageWriterKeepsPageOrder(t *testing.T) {
	// Pages of different sizes take different times to prepare; they must still come out in the order added.
	iw := NewImageWriter()
	for i := 1; i <= 40; i++ {
		side := 1 + (40-i)*7
		if err := iw.Add(Page{PNG: pngOf(t, side, 1, color.NRGBA{R: uint8(i), A: 255}), Width: float64(i), Height: 1}); err != nil {
			t.Fatal(err)
		}
	}
	out, err := iw.Finish()
	if err != nil {
		t.Fatal(err)
	}
	boxes := regexp.MustCompile(`/MediaBox \[0 0 (\d+) 1\]`).FindAllStringSubmatch(string(out), -1)
	kids := regexp.MustCompile(`/Kids \[ ([^\]]*)\]`).FindStringSubmatch(string(out))
	if len(boxes) != 40 || kids == nil {
		t.Fatalf("pages = %d", len(boxes))
	}
	// The page tree lists the pages in the order added: page i is i points wide.
	for i, ref := range regexp.MustCompile(`(\d+) 0 R`).FindAllStringSubmatch(kids[1], -1) {
		m := regexp.MustCompile(`(?m)^` + ref[1] + ` 0 obj\n<< /Type /Page [^\n]*/MediaBox \[0 0 (\d+) 1\]`).FindStringSubmatch(string(out))
		if m == nil || m[1] != strconv.Itoa(i+1) {
			t.Fatalf("page %d is %v", i+1, m)
		}
	}
}

func TestImageWriterReportsABadPage(t *testing.T) {
	iw := NewImageWriter()
	_ = iw.Add(Page{PNG: pngOf(t, 2, 2, color.White), Width: 1, Height: 1})
	_ = iw.Add(Page{PNG: []byte("not a png"), Width: 1, Height: 1})
	_ = iw.Add(Page{PNG: pngOf(t, 2, 2, color.White), Width: 1, Height: 1})
	if _, err := iw.Finish(); err == nil || !regexp.MustCompile(`page 2`).MatchString(err.Error()) {
		t.Fatalf("err = %v, want one naming page 2", err)
	}
	if err := NewImageWriter().Add(Page{PNG: pngOf(t, 1, 1, color.White)}); err == nil {
		t.Fatal("a page with no size should be refused")
	}
}
