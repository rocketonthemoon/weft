// Package pdfutil writes and adjusts PDFs for export: a PDF of page images (the fallback when the renderer
// cannot print), merging the PDFs of an engine that prints a sheet at a time, and fitting the page boxes of a
// printed PDF to the sizes that were asked for.
package pdfutil

import (
	"bytes"
	"compress/zlib"
	"errors"
	"fmt"
	"image"
	"image/png"
	"runtime"
	"sync"
)

// Page is one PDF page: an image drawn over the whole page, which is Width×Height points (1/72 inch). The image
// is Image when set, else PNG decoded.
type Page struct {
	PNG    []byte
	Image  image.Image
	Width  float64
	Height float64
}

// WriteImages builds a PDF with one page per entry, in order. Transparent pixels stay transparent (a soft mask).
func WriteImages(pages []Page) ([]byte, error) {
	if len(pages) == 0 {
		return nil, errors.New("pdfutil: no pages")
	}
	iw := NewImageWriter()
	for _, p := range pages {
		if err := iw.Add(p); err != nil {
			iw.Abort()
			return nil, err
		}
	}
	return iw.Finish()
}

// ImageWriter builds a PDF of image pages one page at a time, so a caller need not hold every page's pixels at
// once: Add prepares a page (decoding, converting and compressing its pixels) in the background, several pages at
// a time, and the pages are written in the order they were added. Finish returns the PDF; Abort gives up.
type ImageWriter struct {
	w     writer
	next  int // the next free object number
	kids  []int
	slots chan struct{}  // one per page being prepared: Add waits for a free one
	queue chan *prepared // pages in order, consumed by the writing goroutine
	done  chan error     // the writing goroutine's result
}

type prepared struct {
	n, page, content, image, mask int
	ready                         chan struct{}
	width, height                 float64
	pw, ph                        int
	rgb, alpha                    []byte // compressed
	err                           error
}

// NewImageWriter starts a PDF of image pages.
func NewImageWriter() *ImageWriter {
	workers := max(1, min(runtime.GOMAXPROCS(0), 8))
	iw := &ImageWriter{
		next:  3, // 1 is the catalog, 2 the page tree; both are written last
		slots: make(chan struct{}, workers),
		queue: make(chan *prepared, workers),
		done:  make(chan error, 1),
	}
	iw.w.offsets = make([]int, 2)
	iw.w.buf.WriteString("%PDF-1.4\n%\xe2\xe3\xcf\xd3\n")
	go iw.writeAll()
	return iw
}

// Add queues p as the next page, waiting while as many pages as there are workers are being prepared. A page
// that cannot be read (a bad PNG) fails Finish.
func (iw *ImageWriter) Add(p Page) error {
	n := len(iw.kids) + 1
	if p.Width <= 0 || p.Height <= 0 {
		return fmt.Errorf("pdfutil: page %d has no size", n)
	}
	// Every page takes four object numbers, its soft mask's unused when it has none.
	pp := &prepared{n: n, page: iw.next, content: iw.next + 1, image: iw.next + 2, mask: iw.next + 3, ready: make(chan struct{}), width: p.Width, height: p.Height}
	iw.next += 4
	iw.kids = append(iw.kids, pp.page)
	iw.slots <- struct{}{}
	go func() {
		defer close(pp.ready)
		pp.err = prepare(pp, p)
	}()
	iw.queue <- pp
	return nil
}

func prepare(pp *prepared, p Page) error {
	img := p.Image
	if img == nil {
		var err error
		if img, err = png.Decode(bytes.NewReader(p.PNG)); err != nil {
			return fmt.Errorf("pdfutil: page %d: %w", pp.n, err)
		}
	}
	b := img.Bounds()
	pp.pw, pp.ph = b.Dx(), b.Dy()
	rgb, alpha := pixels(img)
	var wg sync.WaitGroup
	if alpha != nil {
		wg.Add(1)
		go func() { defer wg.Done(); pp.alpha = deflate(alpha) }()
	}
	pp.rgb = deflate(rgb)
	wg.Wait()
	return nil
}

func (iw *ImageWriter) writeAll() {
	var err error
	for pp := range iw.queue {
		<-pp.ready
		<-iw.slots
		if err == nil {
			err = pp.err
		}
		if err != nil {
			continue // drain the rest so every preparing goroutine can finish
		}
		w := &iw.w
		w.object(pp.page, fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 %s %s] /Resources << /XObject << /Im0 %d 0 R >> >> /Contents %d 0 R >>",
			num(pp.width), num(pp.height), pp.image, pp.content))
		w.stream(pp.content, "", []byte(fmt.Sprintf("q %s 0 0 %s 0 0 cm /Im0 Do Q", num(pp.width), num(pp.height))), "")
		mask := ""
		if pp.alpha != nil {
			mask = fmt.Sprintf(" /SMask %d 0 R", pp.mask)
		}
		w.stream(pp.image, fmt.Sprintf("/Type /XObject /Subtype /Image /Width %d /Height %d /ColorSpace /DeviceRGB /BitsPerComponent 8%s", pp.pw, pp.ph, mask), pp.rgb, " /Filter /FlateDecode")
		if pp.alpha != nil {
			w.stream(pp.mask, fmt.Sprintf("/Type /XObject /Subtype /Image /Width %d /Height %d /ColorSpace /DeviceGray /BitsPerComponent 8", pp.pw, pp.ph), pp.alpha, " /Filter /FlateDecode")
		} else {
			w.object(pp.mask, "null") // keeps the object numbers dense
		}
	}
	iw.done <- err
}

// Finish waits for the pages added and returns the PDF.
func (iw *ImageWriter) Finish() ([]byte, error) {
	close(iw.queue)
	if err := <-iw.done; err != nil {
		return nil, err
	}
	if len(iw.kids) == 0 {
		return nil, errors.New("pdfutil: no pages")
	}
	w := &iw.w
	w.object(1, "<< /Type /Catalog /Pages 2 0 R >>")
	var kb bytes.Buffer
	for _, k := range iw.kids {
		fmt.Fprintf(&kb, "%d 0 R ", k)
	}
	w.object(2, fmt.Sprintf("<< /Type /Pages /Kids [ %s] /Count %d >>", kb.String(), len(iw.kids)))
	xref := w.buf.Len()
	fmt.Fprintf(&w.buf, "xref\n0 %d\n0000000000 65535 f \n", len(w.offsets))
	for _, off := range w.offsets[1:] {
		fmt.Fprintf(&w.buf, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&w.buf, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(w.offsets), xref)
	return w.buf.Bytes(), nil
}

// Abort stops the PDF after the pages being prepared finish, discarding it.
func (iw *ImageWriter) Abort() {
	close(iw.queue)
	<-iw.done
}

func deflate(data []byte) []byte {
	var z bytes.Buffer
	zw, _ := zlib.NewWriterLevel(&z, zlib.DefaultCompression)
	_, _ = zw.Write(data)
	_ = zw.Close()
	return z.Bytes()
}

type writer struct {
	buf     bytes.Buffer
	offsets []int // offsets[n] is where object n starts; offsets[0] is unused
}

func (w *writer) object(n int, body string) {
	w.mark(n)
	fmt.Fprintf(&w.buf, "%d 0 obj\n%s\nendobj\n", n, body)
}

func (w *writer) stream(n int, dict string, data []byte, filter string) {
	w.mark(n)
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

// pixels returns the image's straight (not premultiplied) RGB samples, and its alpha channel unless every pixel
// is opaque.
func pixels(img image.Image) (rgb, alpha []byte) {
	b := img.Bounds()
	n := b.Dx() * b.Dy()
	rgb = make([]byte, n*3)
	alpha = make([]byte, n)
	opaque := true
	switch m := img.(type) {
	case *image.RGBA: // premultiplied
		i := 0
		for y := b.Min.Y; y < b.Max.Y; y++ {
			row := m.Pix[m.PixOffset(b.Min.X, y):][:b.Dx()*4]
			for x := 0; x < len(row); x, i = x+4, i+1 {
				r, g, bl, a := row[x], row[x+1], row[x+2], row[x+3]
				if a != 0xff {
					opaque = false
					if a != 0 {
						r, g, bl = unpremul(r, a), unpremul(g, a), unpremul(bl, a)
					}
				}
				rgb[i*3], rgb[i*3+1], rgb[i*3+2], alpha[i] = r, g, bl, a
			}
		}
	case *image.NRGBA:
		i := 0
		for y := b.Min.Y; y < b.Max.Y; y++ {
			row := m.Pix[m.PixOffset(b.Min.X, y):][:b.Dx()*4]
			for x := 0; x < len(row); x, i = x+4, i+1 {
				a := row[x+3]
				opaque = opaque && a == 0xff
				rgb[i*3], rgb[i*3+1], rgb[i*3+2], alpha[i] = row[x], row[x+1], row[x+2], a
			}
		}
	default:
		i := 0
		for y := b.Min.Y; y < b.Max.Y; y++ {
			for x := b.Min.X; x < b.Max.X; x, i = x+1, i+1 {
				r, g, bl, a := img.At(x, y).RGBA()
				if a > 0 && a < 0xffff {
					r, g, bl = r*0xffff/a, g*0xffff/a, bl*0xffff/a
				}
				opaque = opaque && a == 0xffff
				rgb[i*3], rgb[i*3+1], rgb[i*3+2], alpha[i] = byte(r>>8), byte(g>>8), byte(bl>>8), byte(a>>8)
			}
		}
	}
	if opaque {
		return rgb, nil
	}
	return rgb, alpha
}

func unpremul(c, a byte) byte {
	return byte((uint32(c)*0xff + uint32(a)/2) / uint32(a))
}
