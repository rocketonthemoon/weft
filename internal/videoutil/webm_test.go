package videoutil

import (
	"bytes"
	"encoding/binary"
	"math"
	"testing"
)

type ebmlElem struct {
	id   uint32
	data []byte
}

func readEBMLElem(b []byte) (ebmlElem, int, error) {
	if len(b) < 2 {
		return ebmlElem{}, 0, errShort("element")
	}
	// Element ID width from leading 1-bit
	idLen := 0
	for bit := 0; bit < 4; bit++ {
		if b[0]&(0x80>>bit) != 0 {
			idLen = bit + 1
			break
		}
	}
	if idLen == 0 || len(b) < idLen+1 {
		return ebmlElem{}, 0, errShort("id")
	}
	var id uint32
	for i := 0; i < idLen; i++ {
		id = (id << 8) | uint32(b[i])
	}

	szPos := idLen
	szLen := 0
	for bit := 0; bit < 8; bit++ {
		if b[szPos]&(0x80>>bit) != 0 {
			szLen = bit + 1
			break
		}
	}
	if szLen == 0 || len(b) < szPos+szLen {
		return ebmlElem{}, 0, errShort("size")
	}
	mask := byte(0xFF >> szLen)
	size := uint64(b[szPos] & mask)
	for i := 1; i < szLen; i++ {
		size = (size << 8) | uint64(b[szPos+i])
	}
	dataStart := szPos + szLen
	end := dataStart + int(size)
	if end > len(b) {
		return ebmlElem{}, 0, errShort("payload")
	}
	return ebmlElem{id: id, data: b[dataStart:end]}, end, nil
}

type errShort string

func (e errShort) Error() string { return "short " + string(e) }

func walkEBML(t *testing.T, b []byte) []ebmlElem {
	t.Helper()
	var out []ebmlElem
	for off := 0; off < len(b); {
		el, next, err := readEBMLElem(b[off:])
		if err != nil {
			t.Fatalf("EBML parse error at %d: %v", off, err)
		}
		out = append(out, el)
		off += next
	}
	return out
}

func TestMuxWebMVideosAndCues(t *testing.T) {
	chunks := []Chunk{
		{TimestampUs: 0, Keyframe: true, Data: []byte{0x10, 0x02, 0x00, 0x9d, 0x01, 0x2a}},
		{TimestampUs: 33_333, Keyframe: false, Data: []byte{0x11, 0x00, 0x01}},
		{TimestampUs: 1_000_000, Keyframe: true, Data: []byte{0x10, 0x02, 0x00, 0x9d, 0x01, 0x2a}},
	}
	webm, err := MuxWebM(WebMConfig{
		Width:      1280,
		Height:     720,
		FPS:        30,
		Codec:      CodecVP9,
		DurationMs: 1033.333,
	}, chunks)
	if err != nil {
		t.Fatalf("MuxWebM failed: %v", err)
	}
	if !bytes.Contains(webm[:48], []byte("webm")) {
		t.Fatalf("missing webm DocType in header")
	}
	if !bytes.Contains(webm, []byte("V_VP9")) {
		t.Fatalf("missing V_VP9 CodecID")
	}

	top := walkEBML(t, webm)
	if len(top) != 2 || top[0].id != 0x1A45DFA3 || top[1].id != 0x18538067 {
		t.Fatalf("unexpected top-level EBML elements: %+v", len(top))
	}

	seg := top[1].data
	segChildren := walkEBML(t, seg)
	var clusterOffsets []uint64
	var cuesData []byte
	var durationRead float64
	offset := 0
	for _, el := range segChildren {
		if el.id == 0x1F43B675 {
			clusterOffsets = append(clusterOffsets, uint64(offset))
		}
		if el.id == 0x1C53BB6B {
			cuesData = el.data
		}
		if el.id == 0x1549A966 {
			for _, ie := range walkEBML(t, el.data) {
				if ie.id == 0x4489 && len(ie.data) == 8 {
					durationRead = math.Float64frombits(binary.BigEndian.Uint64(ie.data))
				}
			}
		}
		_, n, _ := readEBMLElem(seg[offset:])
		offset += n
	}

	if len(clusterOffsets) != 2 {
		t.Fatalf("expected 2 clusters (one per keyframe), got %d", len(clusterOffsets))
	}
	if math.Abs(durationRead-1033.333) > 0.01 {
		t.Fatalf("expected Duration ~1033.333, got %v", durationRead)
	}

	cuePoints := walkEBML(t, cuesData)
	if len(cuePoints) != 2 {
		t.Fatalf("expected 2 CuePoints, got %d", len(cuePoints))
	}
	for i, cp := range cuePoints {
		for _, sub := range walkEBML(t, cp.data) {
			if sub.id == 0xB7 {
				for _, posEl := range walkEBML(t, sub.data) {
					if posEl.id == 0xF1 {
						var pos uint64
						for _, by := range posEl.data {
							pos = (pos << 8) | uint64(by)
						}
						if pos != clusterOffsets[i] {
							t.Fatalf("cue %d cluster position = %d, want %d", i, pos, clusterOffsets[i])
						}
					}
				}
			}
		}
	}
}

func TestMuxWebMValidation(t *testing.T) {
	if _, err := MuxWebM(WebMConfig{Width: 1, Height: 100}, []Chunk{{Data: []byte{1}}}); err == nil {
		t.Fatal("expected error for tiny width")
	}
	if _, err := MuxWebM(WebMConfig{Width: 100, Height: 100, Codec: "H264"}, []Chunk{{Data: []byte{1}}}); err == nil {
		t.Fatal("expected error for unsupported codec")
	}
	if _, err := MuxWebM(WebMConfig{Width: 100, Height: 100}, nil); err == nil {
		t.Fatal("expected error for empty chunks")
	}
}
