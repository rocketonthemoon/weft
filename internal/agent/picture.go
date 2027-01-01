package agent

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/jpeg"
	_ "image/png" // what agents send

	acp "github.com/coder/acp-go-sdk"
)

const (
	widest       = 1000 // of a picture in the thread, in pixels
	mostPixels   = 50_000_000
	mostPictures = 40 // that a thread keeps of what the agent looked at
)

// pictures are what a tool call gave to look at, small enough to keep. That takes a moment, so m.mu is not held.
func pictures(content []acp.ToolCallContent) (list []Image) {
	for _, c := range content {
		if c.Content != nil && c.Content.Content.Image != nil {
			if p := smaller(c.Content.Content.Image.Data); p != nil {
				list = append(list, *p)
			}
		}
	}
	return list
}

// smaller is nil for what is no picture.
func smaller(data string) *Image {
	raw, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		return nil
	}
	if c, _, err := image.DecodeConfig(bytes.NewReader(raw)); err != nil || c.Width < 1 || c.Height < 1 || c.Width*c.Height > mostPixels {
		return nil
	}
	from, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil
	}
	b := from.Bounds()
	w, h := b.Dx(), b.Dy()
	if most := max(w, h); most > widest {
		w, h = max(1, w*widest/most), max(1, h*widest/most)
	}
	to := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		y0, y1 := b.Min.Y+y*b.Dy()/h, b.Min.Y+max((y+1)*b.Dy()/h, y*b.Dy()/h+1)
		for x := range w {
			x0, x1 := b.Min.X+x*b.Dx()/w, b.Min.X+max((x+1)*b.Dx()/w, x*b.Dx()/w+1)
			var r, g, bl, a, n uint32
			for v := y0; v < y1; v++ {
				for u := x0; u < x1; u++ {
					cr, cg, cb, ca := from.At(u, v).RGBA()
					r, g, bl, a, n = r+cr>>8, g+cg>>8, bl+cb>>8, a+ca>>8, n+1
				}
			}
			under := 255 - a/n                                                                             // what is see-through lies on white
			to.SetRGBA(x, y, color.RGBA{uint8(r/n + under), uint8(g/n + under), uint8(bl/n + under), 255}) // #nosec G115 -- at most 255
		}
	}
	var out bytes.Buffer
	if jpeg.Encode(&out, to, &jpeg.Options{Quality: 80}) != nil {
		return nil
	}
	return &Image{Data: base64.StdEncoding.EncodeToString(out.Bytes()), Mime: "image/jpeg"}
}

// looked keeps the pictures of a step. m.mu is held.
func (m *Manager) looked(t *thread, e *Entry, seen []Image) {
	if len(seen) > 0 {
		e.Tool.Images = seen
		m.fewer(t)
	}
}

// fewer lets go of the oldest pictures of what the agent looked at. m.mu is held.
func (m *Manager) fewer(t *thread) {
	n := 0
	for i := len(t.entries) - 1; i >= 0; i-- {
		e := t.entries[i]
		if e.Tool == nil || len(e.Tool.Images) == 0 {
			continue
		}
		if n += len(e.Tool.Images); n > mostPictures {
			e.Tool.Images = nil
			m.entryChanged(t, e)
			return // the ones before are gone already
		}
	}
}
