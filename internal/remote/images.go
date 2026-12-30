package remote

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"strings"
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

// ValidateAndStripImages enforces count, byte, dimension, pixel, and magic-byte allowlist (PNG/JPEG/WebP only),
// ignoring client-supplied MIME types, and strips EXIF/XMP/text/comment metadata using pure Go stdlib parsers.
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
		// Reject obviously oversized base64 before allocating full decode buffer.
		maxB64 := base64.StdEncoding.EncodedLen(MaxDecodedImageBytes) + 64
		if len(rawB64) > maxB64 {
			return ValidatedImagesResult{}, fmt.Errorf("image %d exceeds %d MiB limit", i+1, MaxDecodedImageBytes>>20)
		}
		decoded, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(strings.ReplaceAll(rawB64, "\n", ""), "\r", ""))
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
			return ValidatedImagesResult{}, fmt.Errorf("image %d: invalid image header", i+1)
		}
		if w <= 0 || h <= 0 || w > MaxImageDimension || h > MaxImageDimension || int64(w)*int64(h) > MaxImagePixels {
			return ValidatedImagesResult{}, fmt.Errorf("image %d dimensions (%dx%d) exceed limit (%dx%d, 16 MP)", i+1, w, h, MaxImageDimension, MaxImageDimension)
		}
		stripped, err := stripImageMetadata(decoded, mime)
		if err != nil {
			return ValidatedImagesResult{}, fmt.Errorf("image %d: failed to strip metadata", i+1)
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

func cleanImageName(name string, idx int) string {
	n := strings.TrimSpace(name)
	n = strings.ReplaceAll(n, "\\", "/")
	if last := strings.LastIndexByte(n, '/'); last >= 0 {
		n = n[last+1:]
	}
	if n == "" {
		return fmt.Sprintf("photo-%d", idx+1)
	}
	if len(n) > 80 {
		n = n[:80]
	}
	return n
}

func sniffAllowedImageMime(data []byte) (string, error) {
	if len(data) < 12 {
		return "", errors.New("unsupported or truncated image format")
	}
	// PNG signature
	if bytes.HasPrefix(data, []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a}) {
		return "image/png", nil
	}
	// JPEG SOI + marker prefix
	if len(data) >= 3 && data[0] == 0xff && data[1] == 0xd8 && data[2] == 0xff {
		return "image/jpeg", nil
	}
	// WebP: RIFF....WEBP
	if bytes.HasPrefix(data, []byte("RIFF")) && bytes.Equal(data[8:12], []byte("WEBP")) {
		return "image/webp", nil
	}
	// Explicitly describe common rejected formats for clearer errors.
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
		return 0, 0, err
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
		if payloadEnd > len(data) {
			return 0, 0, errors.New("truncated webp chunk")
		}
		payload := data[payloadStart:payloadEnd]
		switch tag {
		case "VP8X":
			if len(payload) < 10 {
				return 0, 0, errors.New("invalid vp8x")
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

// stripPNGMetadata removes eXIf, tEXt, iTXt, zTXt, and tIME chunks from a PNG file.
func stripPNGMetadata(data []byte) ([]byte, error) {
	if len(data) < 8 || !bytes.HasPrefix(data, []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a}) {
		return nil, errors.New("invalid png")
	}
	var out bytes.Buffer
	out.Write(data[:8])
	off := 8
	for off+12 <= len(data) {
		length := int(binary.BigEndian.Uint32(data[off : off+4]))
		chunkType := string(data[off+4 : off+8])
		end := off + 12 + length
		if end > len(data) || end < off {
			return nil, errors.New("truncated png chunk")
		}
		switch chunkType {
		case "eXIf", "tEXt", "iTXt", "zTXt", "tIME":
			// Strip metadata chunk.
		default:
			out.Write(data[off:end])
		}
		off = end
		if chunkType == "IEND" {
			break
		}
	}
	return out.Bytes(), nil
}

// stripJPEGMetadata removes APP1..APP15 (EXIF/XMP/IPTC/ICC profiles etc.) and COM markers.
func stripJPEGMetadata(data []byte) ([]byte, error) {
	if len(data) < 4 || data[0] != 0xff || data[1] != 0xd8 {
		return nil, errors.New("invalid jpeg")
	}
	var out bytes.Buffer
	out.Write(data[:2])
	off := 2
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
		// EOI
		if marker == 0xd9 {
			out.Write([]byte{0xff, 0xd9})
			return out.Bytes(), nil
		}
		// Standalone restart markers or TEM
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
		// SOS: copy remaining entropy-coded image stream through EOI verbatim.
		if marker == 0xda {
			out.Write([]byte{0xff, marker})
			out.Write(data[off:])
			return out.Bytes(), nil
		}
		// Strip APP1..APP15 (0xE1..0xEF) and COM (0xFE).
		if (marker >= 0xe1 && marker <= 0xef) || marker == 0xfe {
			off += segLen
			continue
		}
		out.Write([]byte{0xff, marker})
		out.Write(data[off : off+segLen])
		off += segLen
	}
	return out.Bytes(), nil
}

// stripWebPMetadata drops EXIF and XMP RIFF chunks and clears their flags in VP8X.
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
		if payloadEnd > len(data) {
			return nil, errors.New("truncated webp chunk")
		}
		pad := size & 1
		totalEnd := payloadEnd + pad
		if totalEnd > len(data) {
			totalEnd = payloadEnd
		}
		if tag == "EXIF" || tag == "XMP " {
			off = totalEnd
			continue
		}
		payload := data[payloadStart:payloadEnd]
		if tag == "VP8X" && len(payload) >= 1 {
			cp := append([]byte(nil), payload...)
			cp[0] &^= 0x0c // clear EXIF (0x08) and XMP (0x04) feature bits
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
