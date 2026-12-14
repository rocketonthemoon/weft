package videoutil

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
)

// VideoCodec identifies the Matroska/WebM video CodecID written into TrackEntry.
type VideoCodec string

const (
	CodecVP8 VideoCodec = "V_VP8"
	CodecVP9 VideoCodec = "V_VP9"
)

// Chunk is a single encoded video frame produced by an encoder (such as Chromium WebCodecs VideoEncoder).
type Chunk struct {
	TimestampUs int64
	Keyframe    bool
	Data        []byte
}

// WebMConfig configures container metadata for MuxWebM.
type WebMConfig struct {
	Width      int
	Height     int
	FPS        int
	Codec      VideoCodec
	DurationMs float64
}

// MuxWebM packages encoded VP8 or VP9 video chunks into a seekable WebM (Matroska EBML) container.
func MuxWebM(cfg WebMConfig, chunks []Chunk) ([]byte, error) {
	if cfg.Width < 2 || cfg.Height < 2 {
		return nil, fmt.Errorf("videoutil: invalid frame dimensions %dx%d", cfg.Width, cfg.Height)
	}
	if cfg.FPS <= 0 {
		cfg.FPS = 30
	}
	if cfg.Codec == "" {
		cfg.Codec = CodecVP8
	}
	if cfg.Codec != CodecVP8 && cfg.Codec != CodecVP9 {
		return nil, fmt.Errorf("videoutil: unsupported codec %q", cfg.Codec)
	}
	if len(chunks) == 0 {
		return nil, errors.New("videoutil: no video chunks to mux")
	}

	durationMs := cfg.DurationMs
	if durationMs <= 0 {
		lastMs := float64(chunks[len(chunks)-1].TimestampUs) / 1000.0
		frameDurMs := 1000.0 / float64(cfg.FPS)
		durationMs = math.Max(frameDurMs, lastMs+frameDurMs)
	}

	var out bytes.Buffer

	// 1. EBML header
	var ebmlBody bytes.Buffer
	writeElUint(&ebmlBody, []byte{0x42, 0x86}, 1)                 // EBMLVersion
	writeElUint(&ebmlBody, []byte{0x42, 0xF7}, 1)                 // EBMLReadVersion
	writeElUint(&ebmlBody, []byte{0x42, 0xF2}, 4)                 // EBMLMaxIDLength
	writeElUint(&ebmlBody, []byte{0x42, 0xF3}, 8)                 // EBMLMaxSizeLength
	writeElBytes(&ebmlBody, []byte{0x42, 0x82}, []byte("webm"))   // DocType
	writeElUint(&ebmlBody, []byte{0x42, 0x87}, 4)                 // DocTypeVersion
	writeElUint(&ebmlBody, []byte{0x42, 0x85}, 2)                 // DocTypeReadVersion
	writeElBytes(&out, []byte{0x1A, 0x45, 0xDF, 0xA3}, ebmlBody.Bytes())

	// 2. Segment payload (built first so Segment gets an exact size and Cues holds exact Cluster offsets)
	var segBody bytes.Buffer

	// 2a. Info
	var infoBody bytes.Buffer
	writeElUint(&infoBody, []byte{0x2A, 0xD7, 0xB1}, 1_000_000) // TimestampScale = 1ms
	writeElBytes(&infoBody, []byte{0x4D, 0x80}, []byte("weft")) // MuxingApp
	writeElBytes(&infoBody, []byte{0x57, 0x41}, []byte("weft")) // WritingApp
	writeElFloat64(&infoBody, []byte{0x44, 0x89}, durationMs)   // Duration (ms)
	writeElBytes(&segBody, []byte{0x15, 0x49, 0xA9, 0x66}, infoBody.Bytes())

	// 2b. Tracks
	var videoBody bytes.Buffer
	writeElUint(&videoBody, []byte{0xB0}, uint64(cfg.Width))  // PixelWidth
	writeElUint(&videoBody, []byte{0xBA}, uint64(cfg.Height)) // PixelHeight

	var trackEntry bytes.Buffer
	writeElUint(&trackEntry, []byte{0xD7}, 1)                                          // TrackNumber
	writeElUint(&trackEntry, []byte{0x73, 0xC5}, 1)                                    // TrackUID
	writeElUint(&trackEntry, []byte{0x9C}, 0)                                          // FlagLacing = 0
	writeElUint(&trackEntry, []byte{0x83}, 1)                                          // TrackType = video (1)
	writeElBytes(&trackEntry, []byte{0x86}, []byte(cfg.Codec))                         // CodecID
	writeElUint(&trackEntry, []byte{0x23, 0xE3, 0x83}, uint64(1_000_000_000/cfg.FPS))  // DefaultDuration (ns)
	writeElBytes(&trackEntry, []byte{0xE0}, videoBody.Bytes())                         // Video

	var tracksBody bytes.Buffer
	writeElBytes(&tracksBody, []byte{0xAE}, trackEntry.Bytes())
	writeElBytes(&segBody, []byte{0x16, 0x54, 0xAE, 0x6B}, tracksBody.Bytes())

	// 2c. Clusters (start a new cluster on keyframes or when relTs exceeds 30s)
	type cueEntry struct {
		timeMs uint64
		pos    uint64
	}
	var cues []cueEntry

	var clusterBody bytes.Buffer
	var clusterStartMs int64
	clusterOpen := false

	flushCluster := func() {
		if !clusterOpen {
			return
		}
		cues = append(cues, cueEntry{
			timeMs: uint64(clusterStartMs),
			pos:    uint64(segBody.Len()),
		})
		writeElBytes(&segBody, []byte{0x1F, 0x43, 0xB6, 0x75}, clusterBody.Bytes())
		clusterBody.Reset()
		clusterOpen = false
	}

	for i, ch := range chunks {
		tsMs := ch.TimestampUs / 1000
		if tsMs < 0 {
			tsMs = 0
		}
		if i > 0 && clusterOpen {
			rel := tsMs - clusterStartMs
			if ch.Keyframe || rel > 30_000 || rel < 0 {
				flushCluster()
			}
		}
		if !clusterOpen {
			clusterStartMs = tsMs
			writeElUint(&clusterBody, []byte{0xE7}, uint64(clusterStartMs)) // Cluster Timestamp
			clusterOpen = true
		}

		relTs := int16(tsMs - clusterStartMs)
		var flags byte
		if ch.Keyframe {
			flags = 0x80
		}
		var block bytes.Buffer
		block.WriteByte(0x81) // TrackNumber = 1 as VINT
		var tsBuf [2]byte
		binary.BigEndian.PutUint16(tsBuf[:], uint16(relTs))
		block.Write(tsBuf[:])
		block.WriteByte(flags)
		block.Write(ch.Data)
		writeElBytes(&clusterBody, []byte{0xA3}, block.Bytes()) // SimpleBlock
	}
	flushCluster()

	// 2d. Cues
	if len(cues) > 0 {
		var cuesBody bytes.Buffer
		for _, c := range cues {
			var posBody bytes.Buffer
			writeElUint(&posBody, []byte{0xF7}, 1)     // CueTrack
			writeElUint(&posBody, []byte{0xF1}, c.pos) // CueClusterPosition (relative to Segment data start)

			var pointBody bytes.Buffer
			writeElUint(&pointBody, []byte{0xB3}, c.timeMs) // CueTime
			writeElBytes(&pointBody, []byte{0xB7}, posBody.Bytes())
			writeElBytes(&cuesBody, []byte{0xBB}, pointBody.Bytes())
		}
		writeElBytes(&segBody, []byte{0x1C, 0x53, 0xBB, 0x6B}, cuesBody.Bytes())
	}

	writeElBytes(&out, []byte{0x18, 0x53, 0x80, 0x67}, segBody.Bytes())
	return out.Bytes(), nil
}

func writeElBytes(buf *bytes.Buffer, id []byte, data []byte) {
	buf.Write(id)
	writeVINT(buf, uint64(len(data)))
	buf.Write(data)
}

func writeElUint(buf *bytes.Buffer, id []byte, v uint64) {
	var tmp [8]byte
	binary.BigEndian.PutUint64(tmp[:], v)
	start := 0
	for start < 7 && tmp[start] == 0 {
		start++
	}
	writeElBytes(buf, id, tmp[start:])
}

func writeElFloat64(buf *bytes.Buffer, id []byte, v float64) {
	var tmp [8]byte
	binary.BigEndian.PutUint64(tmp[:], math.Float64bits(v))
	writeElBytes(buf, id, tmp[:])
}

func writeVINT(buf *bytes.Buffer, n uint64) {
	switch {
	case n < (1<<7)-1:
		buf.WriteByte(byte(0x80 | n))
	case n < (1<<14)-1:
		v := uint16(0x4000 | n)
		buf.WriteByte(byte(v >> 8))
		buf.WriteByte(byte(v))
	case n < (1<<21)-1:
		v := uint32(0x200000 | n)
		buf.WriteByte(byte(v >> 16))
		buf.WriteByte(byte(v >> 8))
		buf.WriteByte(byte(v))
	case n < (1<<28)-1:
		v := uint32(0x10000000 | n)
		buf.WriteByte(byte(v >> 24))
		buf.WriteByte(byte(v >> 16))
		buf.WriteByte(byte(v >> 8))
		buf.WriteByte(byte(v))
	default:
		var b [8]byte
		binary.BigEndian.PutUint64(b[:], (uint64(1)<<56)|n)
		buf.Write(b[:])
	}
}
