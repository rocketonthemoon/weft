package agent

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"testing"

	acp "github.com/coder/acp-go-sdk"
)

// What an agent looked at stays in the thread, small, and not for ever.
func TestPicturesOfSteps(t *testing.T) {
	big := image.NewNRGBA(image.Rect(0, 0, 2000, 1000))
	big.Set(0, 0, color.NRGBA{A: 0})
	for y := range 1000 {
		for x := 1000; x < 2000; x++ {
			big.Set(x, y, color.NRGBA{R: 200, A: 255})
		}
	}
	var raw bytes.Buffer
	if err := png.Encode(&raw, big); err != nil {
		t.Fatal(err)
	}
	data := base64.StdEncoding.EncodeToString(raw.Bytes())
	list := pictures([]acp.ToolCallContent{acp.ToolContent(acp.ImageBlock(data, "image/png")), acp.ToolContent(acp.ImageBlock("bm8=", "image/png")), acp.ToolContent(acp.TextBlock("x"))})
	if len(list) != 1 {
		t.Fatalf("%d pictures", len(list))
	}
	b, _ := base64.StdEncoding.DecodeString(list[0].Data)
	got, _, err := image.Decode(bytes.NewReader(b))
	if err != nil || got.Bounds().Dx() != 1000 || got.Bounds().Dy() != 500 {
		t.Fatalf("%v %v", err, got.Bounds())
	}
	if r, _, _, _ := got.At(100, 100).RGBA(); r>>8 < 250 {
		t.Errorf("what is see-through should be white: %d", r>>8)
	}
	if r, g, _, _ := got.At(900, 100).RGBA(); r>>8 < 190 || g>>8 > 12 {
		t.Errorf("%d %d", r>>8, g>>8)
	}
	b2 := newBench(t, nil)
	b2.start()
	b2.m.mu.Lock()
	defer b2.m.mu.Unlock()
	th := b2.m.threads[0]
	for range mostPictures + 3 {
		b2.m.looked(th, th.add(&Entry{Type: "tool", Tool: &Tool{}}), list)
	}
	n := 0
	for _, e := range th.entries {
		n += len(e.Tool.Images)
	}
	if n != mostPictures || len(th.entries[0].Tool.Images) != 0 {
		t.Errorf("%d are kept", n)
	}
}
