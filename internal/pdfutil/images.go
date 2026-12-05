// Package pdfutil writes and adjusts PDFs for export: a PDF of page images (the fallback when the renderer
// cannot print), and fitting the page boxes of a PDF Chrome printed to the sizes that were asked for.
package pdfutil

import (
	"bytes"
	"compress/zlib"
	"errors"
	"fmt"
	"image"
	"image/png"
)

// Page is one PDF page: a PNG drawn over the whole page, which is Width×Height points (1/72 inch).
type Page struct {
	PNG    []byte
	Width  float64
	Height float64
}

// WriteImages builds a PDF with one page per entry, in order. Transparent pixels stay transparent (a soft mask).
func WriteImages(pages []Page) ([]byte, error) {
	if len(pages) == 0 {
		return nil, errors.New("pdfutil: no pages")
	}
	w := &writer{}
	w.buf.WriteString("%PDF-1.4\n%\xe2\xe3\xcf\xd3\n")
	// Object numbers: 1 catalog, 2 page tree, then per page: page, content, image, and a mask when needed.
	w.offsets = make([]int, 2)
	kids := make([]int, 0, len(pages))
	next := 3
	type planned struct{ page, content, image, mask int }
	plans := make([]planned, len(pages))
	decoded := make([]image.Image, len(pages))
	for i, p := range pages {
		if p.Width <= 0 || p.Height <= 0 {
			return nil, fmt.Errorf("pdfutil: page %d has no size", i+1)
		}
		img, err := png.Decode(bytes.NewReader(p.PNG))
		if err != nil {
			return nil, fmt.Errorf("pdfutil: page %d: %w", i+1, err)
		}
		decoded[i] = img
		pl := planned{page: next, content: next + 1, image: next + 2}
		next += 3
		if hasAlpha(img) {
			pl.mask = next
			next++
		}
		plans[i] = pl
		kids = append(kids, pl.page)
	}

	w.object(1, "<< /Type /Catalog /Pages 2 0 R >>")
	var kb bytes.Buffer
	for _, k := range kids {
		fmt.Fprintf(&kb, "%d 0 R ", k)
	}
	w.object(2, fmt.Sprintf("<< /Type /Pages /Kids [ %s] /Count %d >>", kb.String(), len(kids)))

	for i, p := range pages {
		pl, img := plans[i], decoded[i]
		b := img.Bounds()
		w.object(pl.page, fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 %s %s] /Resources << /XObject << /Im0 %d 0 R >> >> /Contents %d 0 R >>",
			num(p.Width), num(p.Height), pl.image, pl.content))
		w.stream(pl.content, "", []byte(fmt.Sprintf("q %s 0 0 %s 0 0 cm /Im0 Do Q", num(p.Width), num(p.Height))), false)
		rgb, alpha := pixels(img)
		mask := ""
		if pl.mask != 0 {
			mask = fmt.Sprintf(" /SMask %d 0 R", pl.mask)
		}
		w.stream(pl.image, fmt.Sprintf("/Type /XObject /Subtype /Image /Width %d /Height %d /ColorSpace /DeviceRGB /BitsPerComponent 8%s", b.Dx(), b.Dy(), mask), rgb, true)
		if pl.mask != 0 {
			w.stream(pl.mask, fmt.Sprintf("/Type /XObject /Subtype /Image /Width %d /Height %d /ColorSpace /DeviceGray /BitsPerComponent 8", b.Dx(), b.Dy()), alpha, true)
		}
	}

	xref := w.buf.Len()
	fmt.Fprintf(&w.buf, "xref\n0 %d\n0000000000 65535 f \n", len(w.offsets))
	for _, off := range w.offsets[1:] {
		fmt.Fprintf(&w.buf, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&w.buf, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(w.offsets), xref)
	return w.buf.Bytes(), nil
}

type writer struct {
	buf     bytes.Buffer
	offsets []int // offsets[n] is where object n starts; offsets[0] is unused
}

func (w *writer) object(n int, body string) {
	w.mark(n)
	fmt.Fprintf(&w.buf, "%d 0 obj\n%s\nendobj\n", n, body)
}

func (w *writer) stream(n int, dict string, data []byte, compress bool) {
	w.mark(n)
	filter := ""
	if compress {
		var z bytes.Buffer
		zw := zlib.NewWriter(&z)
		_, _ = zw.Write(data)
		_ = zw.Close()
		data = z.Bytes()
		filter = " /Filter /FlateDecode"
	}
	fmt.Fprintf(&w.buf, "%d 0 obj\n<< %s%s /Length %d >>\nstream\n", n, dict, filter, len(data))
	w.buf.Write(data)
	w.buf.WriteString("\nendstream\nendobj\n")
}

func (w *writer) mark(n int) {
	for len(w.offsets) <= n {
		w.offsets = append(w.offsets, 0)
	}
	w.offsets[n] = w.buf.Len()
}

func num(f float64) string {
	s := fmt.Sprintf("%.3f", f)
	for s[len(s)-1] == '0' {
		s = s[:len(s)-1]
	}
	if s[len(s)-1] == '.' {
		s = s[:len(s)-1]
	}
	return s
}

func hasAlpha(img image.Image) bool {
	if o, ok := img.(interface{ Opaque() bool }); ok {
		return !o.Opaque()
	}
	return true
}

// pixels returns the image's straight (not premultiplied) RGB samples and its alpha channel.
func pixels(img image.Image) (rgb, alpha []byte) {
	b := img.Bounds()
	rgb = make([]byte, 0, b.Dx()*b.Dy()*3)
	alpha = make([]byte, 0, b.Dx()*b.Dy())
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			r, g, bl, a := img.At(x, y).RGBA()
			if a > 0 && a < 0xffff {
				r, g, bl = r*0xffff/a, g*0xffff/a, bl*0xffff/a
			}
			rgb = append(rgb, byte(r>>8), byte(g>>8), byte(bl>>8))
			alpha = append(alpha, byte(a>>8))
		}
	}
	return rgb, alpha
}
