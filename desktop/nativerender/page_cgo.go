//go:build (darwin || linux) && cgo

package nativerender

/*
#include <stdlib.h>
#include "weft_native.h"
*/
import "C"

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"math"
	"sync"
	"time"
	"unsafe"

	"github.com/rocketonthemoon/weft/internal/renderer"
)

const (
	newPageTimeout  = 15 * time.Second
	navigateTimeout = 10 * time.Second // the same as headless Chrome's page load timeout: carry on after it
	resizeTimeout   = 2 * time.Second
)

type result struct {
	data []byte
	err  error
	page unsafe.Pointer
}

var (
	callsMu sync.Mutex
	nextID  uintptr
	calls   = map[uintptr]chan result{}
)

func newCall() (uintptr, chan result) {
	callsMu.Lock()
	defer callsMu.Unlock()
	nextID++
	ch := make(chan result, 1)
	calls[nextID] = ch
	return nextID, ch
}

func cancelCall(id uintptr) {
	callsMu.Lock()
	delete(calls, id)
	callsMu.Unlock()
}

//export weftNativeDone
func weftNativeDone(id C.uintptr_t, data unsafe.Pointer, n C.int, errMsg *C.char, page unsafe.Pointer) {
	callsMu.Lock()
	ch := calls[uintptr(id)]
	delete(calls, uintptr(id))
	callsMu.Unlock()
	if ch == nil {
		return
	}
	var r result
	if data != nil && n > 0 {
		r.data = C.GoBytes(data, n)
	}
	if errMsg != nil {
		msg := C.GoString(errMsg)
		if msg == C.WEFT_ERR_CRASHED {
			r.err = &renderer.ConnectionLostError{Msg: "the web view's content process ended"}
		} else {
			r.err = errors.New(msg)
		}
	}
	r.page = page
	ch <- r
}

func wait(ctx context.Context, id uintptr, ch chan result, timeout time.Duration, what string) (result, error) {
	t := time.NewTimer(timeout)
	defer t.Stop()
	select {
	case r := <-ch:
		return r, r.err
	case <-ctx.Done():
		cancelCall(id)
		return result{}, ctx.Err()
	case <-t.C:
		cancelCall(id)
		return result{}, &renderer.ConnectionLostError{Msg: what + " timed out"}
	}
}

type page struct {
	p      unsafe.Pointer
	w, h   int
	loaded bool
}

// NewPage opens a hidden web view on the app's UI thread. It needs that thread's event loop running: the
// Wails app's, or RunLoop's.
func NewPage(ctx context.Context) (renderer.Page, error) {
	id, ch := newCall()
	C.weft_page_new(C.uintptr_t(id), 800, 600)
	r, err := wait(ctx, id, ch, newPageTimeout, "opening the web view")
	if err != nil {
		return nil, err
	}
	return &page{p: r.page, w: 800, h: 600}, nil
}

func (pg *page) resize(ctx context.Context, w, h int) error {
	id, ch := newCall()
	C.weft_page_set_size(pg.p, C.uintptr_t(id), C.int(w), C.int(h))
	if _, err := wait(ctx, id, ch, resizeTimeout, "resizing the web view"); err != nil {
		return err
	}
	pg.w, pg.h = w, h
	return nil
}

func (pg *page) SetViewport(ctx context.Context, width, height int) error {
	if err := pg.resize(ctx, width, height); err != nil {
		return err
	}
	if !pg.loaded {
		return nil
	}
	// The web content learns the new size asynchronously; wait until the page lays out at it.
	expr := fmt.Sprintf(`new Promise((r) => { const t0 = performance.now(); const f = () => (innerWidth === %d && innerHeight === %d) || performance.now() - t0 > 1500 ? requestAnimationFrame(() => r(true)) : requestAnimationFrame(f); f(); })`, width, height)
	_, err := pg.Eval(ctx, expr)
	return err
}

func (pg *page) Navigate(ctx context.Context, url string) error {
	cURL := C.CString(url)
	defer C.free(unsafe.Pointer(cURL))
	id, ch := newCall()
	C.weft_page_navigate(pg.p, C.uintptr_t(id), cURL)
	_, err := wait(ctx, id, ch, navigateTimeout, "loading the page")
	var lost *renderer.ConnectionLostError
	if errors.As(err, &lost) && lost.Msg == "loading the page timed out" {
		err = nil // like headless Chrome: render what has loaded so far
	}
	if err == nil {
		pg.loaded = true
	}
	return err
}

func (pg *page) Eval(ctx context.Context, expression string) (json.RawMessage, error) {
	// Run as the body of an async function, so a returned promise is awaited; the value comes back as JSON.
	body := C.CString("return JSON.stringify(await (\n" + expression + "\n)) ?? \"null\";")
	defer C.free(unsafe.Pointer(body))
	id, ch := newCall()
	C.weft_page_eval(pg.p, C.uintptr_t(id), body)
	r, err := wait(ctx, id, ch, 60*time.Second, "evaluating script")
	if err != nil {
		return nil, err
	}
	if !json.Valid(r.data) {
		return nil, fmt.Errorf("evaluate returned invalid JSON: %.80q", r.data)
	}
	return json.RawMessage(r.data), nil
}

func (pg *page) Capture(ctx context.Context, clip renderer.Clip, scale float64) ([]byte, error) {
	data, err := pg.capture(ctx, clip, scale)
	if err != nil || !isRaw(data) {
		return data, err
	}
	img, err := rawImage(data)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// CaptureImage is Capture without the PNG: the pixels as they come from the engine.
func (pg *page) CaptureImage(ctx context.Context, clip renderer.Clip, scale float64) (image.Image, error) {
	data, err := pg.capture(ctx, clip, scale)
	if err != nil {
		return nil, err
	}
	if isRaw(data) {
		return rawImage(data)
	}
	return png.Decode(bytes.NewReader(data))
}

// capture returns clip at scale as the engine gives it: a PNG, or raw pixels (see rawImage).
func (pg *page) capture(ctx context.Context, clip renderer.Clip, scale float64) ([]byte, error) {
	if scale <= 0 {
		scale = 1
	}
	// Some engines only snapshot what is inside the view: grow it to cover the clip for the capture.
	needW := int(math.Ceil(clip.X + clip.Width))
	needH := int(math.Ceil(clip.Y + clip.Height))
	if captureNeedsViewport && (needW > pg.w || needH > pg.h) {
		w0, h0 := pg.w, pg.h
		if err := pg.SetViewport(ctx, max(w0, needW), max(h0, needH)); err != nil {
			return nil, err
		}
		defer func() { _ = pg.SetViewport(context.WithoutCancel(ctx), w0, h0) }()
	}
	// Others snapshot at one device pixel per CSS pixel, and scaling that up blurs it: draw the page at the scale
	// instead (zoomed, in a view as much larger, so the layout keeps its CSS size) and capture that.
	if captureZooms && scale > 1 && pg.loaded && pg.fitsZoomed(ctx, scale) {
		if err := pg.zoom(ctx, scale); err != nil {
			return nil, err
		}
		defer func() { _ = pg.zoom(context.WithoutCancel(ctx), 1) }()
		clip = renderer.Clip{X: clip.X * scale, Y: clip.Y * scale, Width: clip.Width * scale, Height: clip.Height * scale}
		scale = 1
	}
	id, ch := newCall()
	C.weft_page_capture(pg.p, C.uintptr_t(id), C.double(clip.X), C.double(clip.Y), C.double(clip.Width), C.double(clip.Height), C.double(scale))
	r, err := wait(ctx, id, ch, 30*time.Second, "capturing the page")
	if err != nil {
		return nil, err
	}
	return r.data, nil
}

// The engine snapshots the whole document, so zoomed it must still fit a snapshot: Cairo's limit on a side
// (32767 pixels), and a size that keeps the snapshot's memory in bounds (256 MB).
const (
	maxSnapshotSide   = 32000
	maxSnapshotPixels = 64 << 20
)

// fitsZoomed reports whether the document, zoomed by zoom, fits a snapshot.
func (pg *page) fitsZoomed(ctx context.Context, zoom float64) bool {
	raw, err := pg.Eval(ctx, `[Math.max(innerWidth, document.documentElement.scrollWidth), Math.max(innerHeight, document.documentElement.scrollHeight)]`)
	var size [2]float64
	if err != nil || json.Unmarshal(raw, &size) != nil {
		return false
	}
	w, h := size[0]*zoom, size[1]*zoom
	return w <= maxSnapshotSide && h <= maxSnapshotSide && w*h <= maxSnapshotPixels
}

// zoom draws the page at zoom device pixels per CSS pixel, keeping its CSS viewport, and waits until it lays out so.
func (pg *page) zoom(ctx context.Context, zoom float64) error {
	id, ch := newCall()
	C.weft_page_set_zoom(pg.p, C.uintptr_t(id), C.double(zoom), C.int(math.Round(float64(pg.w)*zoom)), C.int(math.Round(float64(pg.h)*zoom)))
	if _, err := wait(ctx, id, ch, resizeTimeout, "zooming the web view"); err != nil {
		return err
	}
	expr := fmt.Sprintf(`new Promise((r) => { const t0 = performance.now(); const f = () => (Math.abs(innerWidth - %d) <= 1 && Math.abs(innerHeight - %d) <= 1) || performance.now() - t0 > 1500 ? requestAnimationFrame(() => r(true)) : requestAnimationFrame(f); f(); })`, pg.w, pg.h)
	_, err := pg.Eval(ctx, expr)
	return err
}

func isRaw(data []byte) bool { return len(data) >= rawHeader && string(data[:4]) == C.WEFT_RAW_MAGIC }

const rawHeader = int(unsafe.Sizeof(C.WeftRaw{}))

// rawImage turns a raw capture (a WeftRaw header, then premultiplied ARGB32 rows) into an image.RGBA, which is
// premultiplied too: only the byte order changes.
func rawImage(data []byte) (*image.RGBA, error) {
	w := int(int32(binary.NativeEndian.Uint32(data[4:])))
	h := int(int32(binary.NativeEndian.Uint32(data[8:])))
	px := data[rawHeader:]
	if w <= 0 || h <= 0 || len(px) != w*h*4 {
		return nil, fmt.Errorf("capture: %d bytes of pixels for %d×%d", len(px), w, h)
	}
	// Split across cores: a large capture is tens of millions of pixels.
	var wg sync.WaitGroup
	const chunk = 1 << 20 // pixels
	for start := 0; start < len(px); start += chunk * 4 {
		wg.Add(1)
		go func(p []byte) {
			defer wg.Done()
			argbToRGBA(p)
		}(px[start:min(len(px), start+chunk*4)])
	}
	wg.Wait()
	return &image.RGBA{Pix: px, Stride: w * 4, Rect: image.Rect(0, 0, w, h)}, nil
}

// argbToRGBA reorders native-endian ARGB32 words into R, G, B, A bytes in place.
func argbToRGBA(px []byte) {
	if littleEndian { // the bytes are B, G, R, A
		for i := 0; i+3 < len(px); i += 4 {
			px[i], px[i+2] = px[i+2], px[i]
		}
		return
	}
	for i := 0; i+3 < len(px); i += 4 { // A, R, G, B
		px[i], px[i+1], px[i+2], px[i+3] = px[i+1], px[i+2], px[i+3], px[i]
	}
}

var littleEndian = binary.NativeEndian.Uint16([]byte{1, 0}) == 1

func (pg *page) Close() {
	if pg.p != nil {
		C.weft_page_close(pg.p)
		pg.p = nil
	}
}

// RunLoop runs the UI event loop on the calling goroutine, which must be the main one locked to the main
// thread (runtime.LockOSThread in an init function), while fn runs on another goroutine. It returns fn's
// result once fn returns. For programs with no UI loop of their own, such as tests; the desktop app has
// Wails's.
func RunLoop(fn func() int) int {
	if C.weft_loop_init() == 0 {
		return fn()
	}
	code := make(chan int, 1)
	go func() {
		code <- fn()
		C.weft_loop_quit()
	}()
	if beforeLoop != nil {
		beforeLoop()
	}
	C.weft_loop_run()
	return <-code
}

// PrintSheet prints the document to a PDF on width×height CSS-pixel sheets (renderer.SheetPrinter).
func (pg *page) PrintSheet(ctx context.Context, width, height float64) ([]byte, error) {
	// An engine that only draws what is inside the view prints only that, too: grow the view to cover the sheet.
	needW, needH := int(math.Ceil(width)), int(math.Ceil(height))
	if captureNeedsViewport && (needW > pg.w || needH > pg.h) {
		w0, h0 := pg.w, pg.h
		if err := pg.SetViewport(ctx, max(w0, needW), max(h0, needH)); err != nil {
			return nil, err
		}
		defer func() { _ = pg.SetViewport(context.WithoutCancel(ctx), w0, h0) }()
	}
	id, ch := newCall()
	C.weft_page_print(pg.p, C.uintptr_t(id), C.double(width), C.double(height))
	r, err := wait(ctx, id, ch, 60*time.Second, "printing the page")
	if err != nil {
		return nil, err
	}
	if !bytes.HasPrefix(r.data, []byte("%PDF-")) {
		return nil, fmt.Errorf("printing returned %d bytes that are not a PDF", len(r.data))
	}
	return r.data, nil
}
