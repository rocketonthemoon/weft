package remote

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	_ "image/png"
	"strings"
	"unicode/utf8"

	"github.com/rocketonthemoon/weft/internal/agent"
)

const (
	// MaxImagesPerRequest caps attached photos per message.
	MaxImagesPerRequest = 4
	// MaxDecodedImageBytes caps decoded bytes per image (4 MiB).
	MaxDecodedImageBytes = 4 << 20
	// MaxTotalDecodedImageBytes caps total decoded bytes across all images in one request (16 MiB).
	MaxTotalDecodedImageBytes = 16 << 20
	// MaxImageDimension caps width and height in pixels.
	MaxImageDimension = 4096
	// MaxImagePixels caps total pixel count (16 MP).
	MaxImagePixels = 16_000_000
	// MaxImageRequestBody is the route-scoped body cap for thread/send and thread/new (24 MiB).
	MaxImageRequestBody = 24 << 20
	// MaxPromptTextBytes caps remote prompt text (256 KiB).
	MaxPromptTextBytes = 256 << 10
)

// RemoteImageInput is the client JSON payload for an attached photo.
type RemoteImageInput struct {
	Data string `json:"data"`
	Mime string `json:"mime,omitempty"` // ignored: server sniffs magic bytes only
	Name string `json:"name,omitempty"`
}

// ValidatedImagesResult holds validated, metadata-stripped attachments plus audit totals.
type ValidatedImagesResult struct {
	Images     []ImageAttachment
	TotalBytes int
}

// ValidateAndStripImages enforces count, byte, dimension, pixel, structural integrity, animation, and magic-byte allowlist
// (PNG/JPEG/WebP only), ignoring client MIME types, and strips EXIF/XMP/text/comment metadata using pure Go stdlib.
func ValidateAndStripImages(in []RemoteImageInput) (ValidatedImagesResult, error) {
	if len(in) == 0 {
		return ValidatedImagesResult{}, nil
	}
	if len(in) > MaxImagesPerRequest {
		return ValidatedImagesResult{}, fmt.Errorf("too many images (max %d per message)", MaxImagesPerRequest)
	}
	out := make([]ImageAttachment, 0, len(in))
	total := 0
	for i, item := range in {
		rawB64 := strings.TrimSpace(item.Data)
		if rawB64 == "" {
			return ValidatedImagesResult{}, fmt.Errorf("image %d is empty", i+1)
		}
		if idx := strings.Index(rawB64, ","); strings.HasPrefix(strings.ToLower(rawB64), "data:") && idx > 0 {
			rawB64 = rawB64[idx+1:]
		}
		rawB64 = stripASCIIWhitespace(rawB64)
		maxB64 := base64.StdEncoding.EncodedLen(MaxDecodedImageBytes) + 64
		if len(rawB64) > maxB64 {
			return ValidatedImagesResult{}, fmt.Errorf("image %d exceeds %d MiB limit", i+1, MaxDecodedImageBytes>>20)
		}
		decoded, err := base64.StdEncoding.DecodeString(rawB64)
		if err != nil {
			return ValidatedImagesResult{}, fmt.Errorf("image %d has invalid base64 data", i+1)
		}
		if len(decoded) == 0 {
			return ValidatedImagesResult{}, fmt.Errorf("image %d is empty", i+1)
		}
		if len(decoded) > MaxDecodedImageBytes {
			return ValidatedImagesResult{}, fmt.Errorf("image %d exceeds %d MiB limit", i+1, MaxDecodedImageBytes>>20)
		}
		mime, err := sniffAllowedImageMime(decoded)
		if err != nil {
			return ValidatedImagesResult{}, fmt.Errorf("image %d: %w", i+1, err)
		}
		w, h, err := decodeImageDimensions(decoded, mime)
		if err != nil {
			return ValidatedImagesResult{}, fmt.Errorf("image %d: %w", i+1, err)
		}
		if w <= 0 || h <= 0 || w > MaxImageDimension || h > MaxImageDimension || int64(w)*int64(h) > MaxImagePixels {
			return ValidatedImagesResult{}, fmt.Errorf("image %d dimensions (%dx%d) exceed limit (%dx%d, 16 MP)", i+1, w, h, MaxImageDimension, MaxImageDimension)
		}
		stripped, err := stripImageMetadata(decoded, mime)
		if err != nil {
			return ValidatedImagesResult{}, fmt.Errorf("image %d: %w", i+1, err)
		}
		if len(stripped) > MaxDecodedImageBytes {
			return ValidatedImagesResult{}, fmt.Errorf("image %d exceeds %d MiB limit", i+1, MaxDecodedImageBytes>>20)
		}
		total += len(stripped)
		if total > MaxTotalDecodedImageBytes {
			return ValidatedImagesResult{}, fmt.Errorf("total image size exceeds %d MiB limit", MaxTotalDecodedImageBytes>>20)
		}
		name := cleanImageName(item.Name, i)
		out = append(out, ImageAttachment{
			Data: base64.StdEncoding.EncodeToString(stripped),
			Mime: mime,
			Name: name,
		})
	}
	return ValidatedImagesResult{Images: out, TotalBytes: total}, nil
}

func stripASCIIWhitespace(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := range len(s) {
		c := s[i]
		if c == '\r' || c == '\n' || c == ' ' || c == '\t' {
			continue
		}
		b.WriteByte(c)
	}
	return b.String()
}

func cleanRuneLimit(s string, maxRunes int) string {
	s = agent.Clean(s)
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) > maxRunes {
		r := []rune(s)
		return string(r[:maxRunes])
	}
	return s
}

func cleanImageName(name string, idx int) string {
	n := strings.ReplaceAll(strings.TrimSpace(name), "\\", "/")
	if last := strings.LastIndexByte(n, '/'); last >= 0 {
		n = n[last+1:]
	}
	n = cleanRuneLimit(n, 80)
	if n == "" {
		return fmt.Sprintf("photo-%d", idx+1)
	}
	return n
}

func sniffAllowedImageMime(data []byte) (string, error) {
	if len(data) < 12 {
		return "", errors.New("unsupported or truncated image format")
	}
	if bytes.HasPrefix(data, []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a}) {
		return "image/png", nil
	}
	if len(data) >= 3 && data[0] == 0xff && data[1] == 0xd8 && data[2] == 0xff {
		return "image/jpeg", nil
	}
	if bytes.HasPrefix(data, []byte("RIFF")) && bytes.Equal(data[8:12], []byte("WEBP")) {
		return "image/webp", nil
	}
	if bytes.HasPrefix(data, []byte("GIF87a")) || bytes.HasPrefix(data, []byte("GIF89a")) {
		return "", errors.New("GIF images are not supported (use PNG, JPEG, or WebP)")
	}
	if len(data) >= 12 && bytes.Equal(data[4:8], []byte("ftyp")) {
		return "", errors.New("HEIC/HEIF/AVIF images are not supported (use PNG, JPEG, or WebP)")
	}
	head := strings.ToLower(strings.TrimSpace(string(data[:min(len(data), 128)])))
	if strings.HasPrefix(head, "<svg") || strings.HasPrefix(head, "<?xml") || strings.HasPrefix(head, "<!doctype") || strings.HasPrefix(head, "<html") {
		return "", errors.New("SVG, HTML, and XML files are not allowed")
	}
	return "", errors.New("only PNG, JPEG, and WebP images are allowed")
}

func decodeImageDimensions(data []byte, mime string) (int, int, error) {
	if mime == "image/webp" {
		return parseWebPDimensions(data)
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return 0, 0, errors.New("invalid image header")
	}
	return cfg.Width, cfg.Height, nil
}

func parseWebPDimensions(data []byte) (int, int, error) {
	if len(data) < 20 || !bytes.HasPrefix(data, []byte("RIFF")) || !bytes.Equal(data[8:12], []byte("WEBP")) {
		return 0, 0, errors.New("invalid webp")
	}
	off := 12
	for off+8 <= len(data) {
		tag := string(data[off : off+4])
		size := int(binary.LittleEndian.Uint32(data[off+4 : off+8]))
		payloadStart := off + 8
		payloadEnd := payloadStart + size
		if payloadEnd > len(data) || payloadEnd < payloadStart {
			return 0, 0, errors.New("truncated webp chunk")
		}
		payload := data[payloadStart:payloadEnd]
		switch tag {
		case "VP8X":
			if len(payload) < 10 {
				return 0, 0, errors.New("invalid vp8x")
			}
			// Reject animated WebP (animation flag bit 0x02).
			if payload[0]&0x02 != 0 {
				return 0, 0, errors.New("animated WebP images are not supported")
			}
			w := 1 + int(payload[4]) | (int(payload[5]) << 8) | (int(payload[6]) << 16)
			h := 1 + int(payload[7]) | (int(payload[8]) << 8) | (int(payload[9]) << 16)
			return w, h, nil
		case "VP8L":
			if len(payload) < 5 || payload[0] != 0x2f {
				return 0, 0, errors.New("invalid vp8l")
			}
			bits := binary.LittleEndian.Uint32(payload[1:5])
			w := int(bits&0x3fff) + 1
			h := int((bits>>14)&0x3fff) + 1
			return w, h, nil
		case "VP8 ":
			if len(payload) < 10 || payload[3] != 0x9d || payload[4] != 0x01 || payload[5] != 0x2a {
				return 0, 0, errors.New("invalid vp8")
			}
			w := int(binary.LittleEndian.Uint16(payload[6:8]) & 0x3fff)
			h := int(binary.LittleEndian.Uint16(payload[8:10]) & 0x3fff)
			return w, h, nil
		case "ANIM":
			return 0, 0, errors.New("animated WebP images are not supported")
		}
		off = payloadEnd + (size & 1)
	}
	return 0, 0, errors.New("no webp image chunk")
}

func stripImageMetadata(data []byte, mime string) ([]byte, error) {
	switch mime {
	case "image/png":
		return stripPNGMetadata(data)
	case "image/jpeg":
		return stripJPEGMetadata(data)
	case "image/webp":
		return stripWebPMetadata(data)
	default:
		return nil, errors.New("unsupported image format")
	}
}

// stripPNGMetadata requires valid IHDR and IEND chunks and removes eXIf, tEXt, iTXt, zTXt, and tIME chunks.
func stripPNGMetadata(data []byte) ([]byte, error) {
	if len(data) < 8 || !bytes.HasPrefix(data, []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a}) {
		return nil, errors.New("invalid png")
	}
	var out bytes.Buffer
	out.Write(data[:8])
	off := 8
	sawIHDR, sawIEND := false, false
	for off+12 <= len(data) {
		length := int(binary.BigEndian.Uint32(data[off : off+4]))
		chunkType := string(data[off+4 : off+8])
		end := off + 12 + length
		if end > len(data) || end < off {
			return nil, errors.New("truncated png chunk")
		}
		if chunkType == "IHDR" {
			sawIHDR = true
		}
		switch chunkType {
		case "eXIf", "tEXt", "iTXt", "zTXt", "tIME":
			// Strip metadata chunk.
		default:
			out.Write(data[off:end])
		}
		off = end
		if chunkType == "IEND" {
			sawIEND = true
			break
		}
	}
	if !sawIHDR || !sawIEND {
		return nil, errors.New("truncated or corrupt PNG (missing IHDR/IEND)")
	}
	return out.Bytes(), nil
}

// jpegEXIFOrientation extracts the TIFF Orientation tag (0x0112) from an APP1 Exif segment if present.
func jpegEXIFOrientation(seg []byte) int {
	if len(seg) < 14 || !bytes.HasPrefix(seg, []byte("Exif\x00\x00")) {
		return 1
	}
	tiff := seg[6:]
	var bo binary.ByteOrder
	switch string(tiff[0:2]) {
	case "II":
		bo = binary.LittleEndian
	case "MM":
		bo = binary.BigEndian
	default:
		return 1
	}
	if bo.Uint16(tiff[2:4]) != 42 {
		return 1
	}
	ifdOff := int(bo.Uint32(tiff[4:8]))
	if ifdOff < 8 || ifdOff+2 > len(tiff) {
		return 1
	}
	count := int(bo.Uint16(tiff[ifdOff : ifdOff+2]))
	for i := range count {
		ent := ifdOff + 2 + i*12
		if ent+12 > len(tiff) {
			break
		}
		if bo.Uint16(tiff[ent:ent+2]) == 0x0112 && bo.Uint16(tiff[ent+2:ent+4]) == 3 {
			return int(bo.Uint16(tiff[ent+8 : ent+10]))
		}
	}
	return 1
}

// applyOrientation rotates/flips a decoded image according to EXIF orientation (2..8).
func applyOrientation(src image.Image, orient int) image.Image {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	switch orient {
	case 2: // flip H
		dst := image.NewRGBA(image.Rect(0, 0, w, h))
		for y := range h {
			for x := range w {
				dst.Set(w-1-x, y, src.At(b.Min.X+x, b.Min.Y+y))
			}
		}
		return dst
	case 3: // rotate 180
		dst := image.NewRGBA(image.Rect(0, 0, w, h))
		for y := range h {
			for x := range w {
				dst.Set(w-1-x, h-1-y, src.At(b.Min.X+x, b.Min.Y+y))
			}
		}
		return dst
	case 6: // rotate 90 CW
		dst := image.NewRGBA(image.Rect(0, 0, h, w))
		for y := range h {
			for x := range w {
				dst.Set(h-1-y, x, src.At(b.Min.X+x, b.Min.Y+y))
			}
		}
		return dst
	case 8: // rotate 270 CW
		dst := image.NewRGBA(image.Rect(0, 0, h, w))
		for y := range h {
			for x := range w {
				dst.Set(y, w-1-x, src.At(b.Min.X+x, b.Min.Y+y))
			}
		}
		return dst
	default:
		return src
	}
}

// stripJPEGMetadata validates SOS+EOI, preserves EXIF orientation if != 1 by decoding/re-encoding cleanly,
// and strips APP1..APP15 and COM segments.
func stripJPEGMetadata(data []byte) ([]byte, error) {
	if len(data) < 4 || data[0] != 0xff || data[1] != 0xd8 {
		return nil, errors.New("invalid jpeg")
	}
	var out bytes.Buffer
	out.Write(data[:2])
	off := 2
	orient := 1
	sawSOS, sawEOI := false, false
	for off < len(data) {
		if data[off] != 0xff {
			return nil, errors.New("invalid jpeg marker")
		}
		for off < len(data) && data[off] == 0xff {
			off++
		}
		if off >= len(data) {
			break
		}
		marker := data[off]
		off++
		if marker == 0xd9 {
			out.Write([]byte{0xff, 0xd9})
			sawEOI = true
			break
		}
		if marker == 0x01 || (marker >= 0xd0 && marker <= 0xd7) {
			out.Write([]byte{0xff, marker})
			continue
		}
		if off+2 > len(data) {
			return nil, errors.New("truncated jpeg segment")
		}
		segLen := int(binary.BigEndian.Uint16(data[off : off+2]))
		if segLen < 2 || off+segLen > len(data) {
			return nil, errors.New("invalid jpeg segment length")
		}
		if marker == 0xda {
			sawSOS = true
			rest := data[off:]
			if bytes.Contains(rest, []byte{0xff, 0xd9}) {
				sawEOI = true
			}
			out.Write([]byte{0xff, marker})
			out.Write(rest)
			break
		}
		if marker == 0xe1 && segLen > 2 {
			if o := jpegEXIFOrientation(data[off+2 : off+segLen]); o > 1 && o <= 8 {
				orient = o
			}
		}
		if (marker >= 0xe1 && marker <= 0xef) || marker == 0xfe {
			off += segLen
			continue
		}
		out.Write([]byte{0xff, marker})
		out.Write(data[off : off+segLen])
		off += segLen
	}
	if !sawSOS || !sawEOI {
		return nil, errors.New("truncated or corrupt JPEG (missing SOS/EOI)")
	}
	if orient > 1 {
		if decoded, err := jpeg.Decode(bytes.NewReader(out.Bytes())); err == nil {
			rotated := applyOrientation(decoded, orient)
			var reenc bytes.Buffer
			if err := jpeg.Encode(&reenc, rotated, &jpeg.Options{Quality: 88}); err == nil {
				return reenc.Bytes(), nil
			}
		}
	}
	return out.Bytes(), nil
}

// stripWebPMetadata rejects animated WebP, drops EXIF and XMP RIFF chunks, and clears their flags in VP8X.
func stripWebPMetadata(data []byte) ([]byte, error) {
	if len(data) < 12 || !bytes.HasPrefix(data, []byte("RIFF")) || !bytes.Equal(data[8:12], []byte("WEBP")) {
		return nil, errors.New("invalid webp")
	}
	var body bytes.Buffer
	body.WriteString("WEBP")
	off := 12
	for off+8 <= len(data) {
		tag := string(data[off : off+4])
		size := int(binary.LittleEndian.Uint32(data[off+4 : off+8]))
		payloadStart := off + 8
		payloadEnd := payloadStart + size
		if payloadEnd > len(data) || payloadEnd < payloadStart {
			return nil, errors.New("truncated webp chunk")
		}
		pad := size & 1
		totalEnd := payloadEnd + pad
		if totalEnd > len(data) {
			totalEnd = payloadEnd
		}
		if tag == "ANIM" || tag == "ANMF" {
			return nil, errors.New("animated WebP images are not supported")
		}
		if tag == "EXIF" || tag == "XMP " {
			off = totalEnd
			continue
		}
		payload := data[payloadStart:payloadEnd]
		if tag == "VP8X" && len(payload) >= 1 {
			if payload[0]&0x02 != 0 {
				return nil, errors.New("animated WebP images are not supported")
			}
			cp := append([]byte(nil), payload...)
			cp[0] &^= 0x0c
			payload = cp
		}
		body.WriteString(tag)
		var sz [4]byte
		binary.LittleEndian.PutUint32(sz[:], uint32(len(payload)))
		body.Write(sz[:])
		body.Write(payload)
		if len(payload)&1 == 1 {
			body.WriteByte(0)
		}
		off = totalEnd
	}
	var out bytes.Buffer
	out.WriteString("RIFF")
	var riffSize [4]byte
	binary.LittleEndian.PutUint32(riffSize[:], uint32(body.Len()))
	out.Write(riffSize[:])
	out.Write(body.Bytes())
	return out.Bytes(), nil
}
