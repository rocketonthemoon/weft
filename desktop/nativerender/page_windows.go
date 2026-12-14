//go:build windows

package nativerender

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"runtime"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/wailsapp/go-webview2/pkg/edge"
	"github.com/wailsapp/go-webview2/webviewloader"
	"golang.org/x/sys/windows"

	"github.com/rocketonthemoon/weft/internal/renderer"
)

// WebView2 is Chromium, so this page speaks the same DevTools protocol as headless Chrome, through
// ICoreWebView2::CallDevToolsProtocolMethod on a hidden WebView2 instead of a debugging socket.

const (
	engine               = "WebView2"
	captureNeedsViewport = false

	newPageTimeout  = 30 * time.Second
	navigateTimeout = 10 * time.Second
	callTimeout     = 60 * time.Second
	closeTimeout    = 5 * time.Second

	// Vtable slots (IUnknown's three first) from the WebView2 SDK's WebView2.h.
	slotQueryInterface             = 0
	slotRelease                    = 2
	slotCallDevToolsProtocolMethod = 3 + 33 // ICoreWebView2
	slotGetBrowserProcessID        = 3 + 34 // ICoreWebView2::get_BrowserProcessId
	slotPutMemoryUsageTargetLevel  = 120    // ICoreWebView2_19::put_MemoryUsageTargetLevel
	slotControllerClose            = 3 + 21 // ICoreWebView2Controller

	wmRunQueued = 0x8000 + 1 // WM_APP + 1, posted to the page's thread to run queued work
)

// IID_ICoreWebView2_19 {6921F954-79B0-437F-A997-C85811897C68} (WebView2 Runtime 116+).
var iidICoreWebView2_19 = windows.GUID{
	Data1: 0x6921F954,
	Data2: 0x79B0,
	Data3: 0x437F,
	Data4: [8]byte{0xA9, 0x97, 0xC8, 0x58, 0x11, 0x89, 0x7C, 0x68},
}

var (
	user32               = windows.NewLazySystemDLL("user32.dll")
	kernel32             = windows.NewLazySystemDLL("kernel32.dll")
	procRegisterClassExW = user32.NewProc("RegisterClassExW")
	procCreateWindowExW  = user32.NewProc("CreateWindowExW")
	procDefWindowProcW   = user32.NewProc("DefWindowProcW")
	procShowWindow       = user32.NewProc("ShowWindow")
	procDestroyWindow    = user32.NewProc("DestroyWindow")
	procGetMessageW      = user32.NewProc("GetMessageW")
	procTranslateMessage = user32.NewProc("TranslateMessage")
	procDispatchMessageW = user32.NewProc("DispatchMessageW")
	procPostThreadMsgW   = user32.NewProc("PostThreadMessageW")
	procPostQuitMessage  = user32.NewProc("PostQuitMessage")
	procGetModuleHandleW = kernel32.NewProc("GetModuleHandleW")

	registerClass sync.Once
	classErr      error
	className     = windows.StringToUTF16Ptr("WeftRenderHost")
)

func engineInstalled() bool {
	v, err := webviewloader.GetAvailableCoreWebView2BrowserVersionString("")
	return err == nil && v != ""
}

type wndClassEx struct {
	size       uint32
	style      uint32
	wndProc    uintptr
	clsExtra   int32
	wndExtra   int32
	instance   uintptr
	icon       uintptr
	cursor     uintptr
	background uintptr
	menuName   *uint16
	className  *uint16
	iconSm     uintptr
}

type msg struct {
	hwnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	ptX     int32
	ptY     int32
	private uint32
}

// hiddenWindow is a tool window parked off screen to host the web view: WebView2 needs a parent window, and
// keeps rendering one that is shown (if off screen) where it would pause a hidden one.
func hiddenWindow() (uintptr, error) {
	instance, _, _ := procGetModuleHandleW.Call(0)
	registerClass.Do(func() {
		wc := wndClassEx{wndProc: procDefWindowProcW.Addr(), instance: instance, className: className}
		wc.size = uint32(unsafe.Sizeof(wc))
		if r, _, err := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc))); r == 0 {
			classErr = fmt.Errorf("RegisterClassExW: %w", err)
		}
	})
	if classErr != nil {
		return 0, classErr
	}
	const (
		wsPopup          = 0x80000000
		wsExToolWindow   = 0x00000080
		wsExNoActivate   = 0x08000000
		swShowNoActivate = 4
	)
	hwnd, _, err := procCreateWindowExW.Call(wsExToolWindow|wsExNoActivate, uintptr(unsafe.Pointer(className)), 0, wsPopup,
		uintptr(int32ToUintptr(-32000)), uintptr(int32ToUintptr(-32000)), 1280, 800, 0, 0, instance, 0)
	if hwnd == 0 {
		return 0, fmt.Errorf("CreateWindowExW: %w", err)
	}
	procShowWindow.Call(hwnd, swShowNoActivate)
	return hwnd, nil
}

func int32ToUintptr(v int32) uintptr { return uintptr(uint32(v)) }

// --- COM completion handler for CallDevToolsProtocolMethod -------------------------------------------------

type cdpHandler struct {
	vtbl *cdpHandlerVtbl
	refs int32
	pg   *page
	id   uint64
}

type cdpHandlerVtbl struct {
	queryInterface uintptr
	addRef         uintptr
	release        uintptr
	invoke         uintptr
}

var (
	handlerVtbl = &cdpHandlerVtbl{
		queryInterface: syscall.NewCallback(func(this *cdpHandler, _ uintptr, out *uintptr) uintptr {
			*out = uintptr(unsafe.Pointer(this))
			this.refs++
			return 0
		}),
		addRef: syscall.NewCallback(func(this *cdpHandler) uintptr {
			this.refs++
			return uintptr(this.refs)
		}),
		release: syscall.NewCallback(func(this *cdpHandler) uintptr {
			this.refs--
			if this.refs <= 0 {
				liveHandlers.Delete(this)
			}
			return uintptr(max(this.refs, 0))
		}),
		invoke: syscall.NewCallback(func(this *cdpHandler, errorCode uintptr, result *uint16) uintptr {
			text := ""
			if result != nil {
				text = windows.UTF16PtrToString(result)
			}
			var err error
			if int32(errorCode) < 0 {
				err = cdpError(text, errorCode)
			}
			this.pg.finish(this.id, []byte(text), err)
			return 0
		}),
	}
	// Handlers are Go memory held by WebView2 until it releases them: keep them reachable until then.
	liveHandlers sync.Map
)

func cdpError(text string, hr uintptr) error {
	var e struct {
		Message string `json:"message"`
	}
	if json.Unmarshal([]byte(text), &e) == nil && e.Message != "" {
		return errors.New(e.Message)
	}
	return fmt.Errorf("DevTools call failed (HRESULT %#x)", uint32(hr))
}

// --- page ---------------------------------------------------------------------------------------------------

type callResult struct {
	data []byte
	err  error
}

type page struct {
	threadID uint32
	work     chan func()
	quit     chan struct{}
	done     chan struct{}
	dataDir  string

	chromium    *edge.Chromium
	controller  *edge.ICoreWebView2Controller
	webview     unsafe.Pointer // ICoreWebView2*
	webview19   unsafe.Pointer // ICoreWebView2_19* (optional; nil on runtimes older than 116)
	browserPID  uint32
	browserProc windows.Handle
	browserJob  windows.Handle

	mu        sync.Mutex
	closeOnce sync.Once
	nextID    uint64
	pending   map[uint64]chan callResult
	navDone   chan struct{}
	viewW     int
	viewH     int
	crashed   bool
}

// NewPage opens a hidden WebView2 on a thread of its own, with a message loop of its own.
func NewPage(ctx context.Context) (renderer.Page, error) {
	if !engineInstalled() {
		return nil, errors.New("the WebView2 runtime is not installed")
	}
	dataDir, err := os.MkdirTemp("", "weft-render-")
	if err != nil {
		return nil, err
	}
	pg := &page{
		work:    make(chan func(), 16),
		quit:    make(chan struct{}),
		done:    make(chan struct{}),
		dataDir: dataDir,
		pending: map[uint64]chan callResult{},
	}
	ready := make(chan error, 1)
	go pg.run(ready)
	t := time.NewTimer(newPageTimeout)
	defer t.Stop()
	select {
	case err := <-ready:
		if err != nil {
			pg.Close()
			return nil, err
		}
		return pg, nil
	case <-ctx.Done():
		pg.Close()
		return nil, ctx.Err()
	case <-t.C:
		pg.Close()
		return nil, &renderer.ConnectionLostError{Msg: "opening the WebView2 timed out"}
	}
}

func (pg *page) run(ready chan<- error) {
	runtime.LockOSThread() // WebView2 and its window belong to this thread; it exits with the goroutine
	defer func() {
		if r := recover(); r != nil {
			select {
			case ready <- fmt.Errorf("WebView2 failed: %v", r):
			default:
			}
		}
		pg.failAll(&renderer.ConnectionLostError{Msg: "the WebView2 page closed"})
		close(pg.done)
	}()
	_ = windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED)
	defer windows.CoUninitialize()
	pg.mu.Lock()
	pg.threadID = windows.GetCurrentThreadId()
	pg.mu.Unlock()

	hwnd, err := hiddenWindow()
	if err != nil {
		ready <- err
		return
	}
	defer procDestroyWindow.Call(hwnd)

	var initErr error
	ch := edge.NewChromium()
	ch.DataPath = pg.dataDir
	ch.AdditionalBrowserArgs = []string{
		"--disable-gpu",
		"--disable-background-networking",
		"--disable-component-update",
		"--disable-sync",
		"--disable-background-timer-throttling",
		"--disable-renderer-backgrounding",
		"--disable-backgrounding-occluded-windows",
		"--disable-features=CalculateNativeWinOcclusion",
		"--disable-gpu-vsync",
	}
	ch.SetErrorCallback(func(err error) {
		if initErr == nil {
			initErr = err
		}
	})
	ch.NavigationCompletedCallback = func(*edge.ICoreWebView2, *edge.ICoreWebView2NavigationCompletedEventArgs) { pg.navigated() }
	ch.ProcessFailedCallback = func(*edge.ICoreWebView2, *edge.ICoreWebView2ProcessFailedEventArgs) {
		pg.mu.Lock()
		pg.crashed = true
		pg.viewW, pg.viewH = 0, 0
		pg.mu.Unlock()
		pg.navigated()
		pg.failAll(&renderer.ConnectionLostError{Msg: "the WebView2 content process ended"})
	}
	ch.Embed(hwnd) // runs this thread's message loop until the web view is ready
	controller := ch.GetController()
	if controller == nil {
		if initErr == nil {
			initErr = errors.New("WebView2 did not start")
		}
		ready <- initErr
		return
	}
	ch.Resize()
	wv, err := controller.GetCoreWebView2()
	if err != nil || wv == nil {
		ready <- fmt.Errorf("WebView2: %v", err)
		return
	}
	var wv19 unsafe.Pointer
	if hr := vtblCall(unsafe.Pointer(wv), slotQueryInterface, uintptr(unsafe.Pointer(&iidICoreWebView2_19)), uintptr(unsafe.Pointer(&wv19))); int32(hr) >= 0 {
		pg.webview19 = wv19
	}
	var browserPID uint32
	if hr := vtblCall(unsafe.Pointer(wv), slotGetBrowserProcessID, uintptr(unsafe.Pointer(&browserPID))); int32(hr) >= 0 && browserPID != 0 {
		procH, jobH := attachBrowserProcess(browserPID)
		pg.mu.Lock()
		pg.browserPID = browserPID
		pg.browserProc = procH
		pg.browserJob = jobH
		pg.mu.Unlock()
	}
	pg.chromium, pg.controller, pg.webview = ch, controller, unsafe.Pointer(wv)
	ready <- nil

	var m msg
	for {
		r, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		if m.hwnd == 0 && m.message == wmRunQueued {
			pg.runQueued()
			continue
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
	ch.ShuttingDown()
	if pg.webview19 != nil {
		vtblCall(pg.webview19, slotRelease)
		pg.webview19 = nil
	}
	vtblCall(unsafe.Pointer(controller), slotControllerClose)
	if pg.webview != nil {
		vtblCall(pg.webview, slotRelease)
		pg.webview = nil
	}
}

func (pg *page) runQueued() {
	for {
		select {
		case fn := <-pg.work:
			fn()
		default:
			return
		}
	}
}

// onThread runs fn on the page's thread.
func (pg *page) onThread(fn func()) error {
	select {
	case <-pg.quit:
		return &renderer.ConnectionLostError{Msg: "the WebView2 page closed"}
	case pg.work <- fn:
	}
	pg.mu.Lock()
	tid := pg.threadID
	pg.mu.Unlock()
	procPostThreadMsgW.Call(uintptr(tid), wmRunQueued, 0, 0)
	return nil
}

func vtblCall(obj unsafe.Pointer, slot int, args ...uintptr) uintptr {
	vtbl := *(**[256]uintptr)(obj)
	hr, _, _ := syscall.SyscallN(vtbl[slot], append([]uintptr{uintptr(obj)}, args...)...)
	return hr
}

// SetLowMemory adjusts ICoreWebView2_19::put_MemoryUsageTargetLevel on the page thread so an idle
// render host swaps out working set without terminating its process tree, and restores NORMAL on active jobs.
func (pg *page) SetLowMemory(low bool) {
	level := uintptr(0) // COREWEBVIEW2_MEMORY_USAGE_TARGET_LEVEL_NORMAL
	if low {
		level = 1 // COREWEBVIEW2_MEMORY_USAGE_TARGET_LEVEL_LOW
	}
	done := make(chan struct{})
	if err := pg.onThread(func() {
		defer close(done)
		if pg.webview19 != nil {
			vtblCall(pg.webview19, slotPutMemoryUsageTargetLevel, level)
		}
	}); err != nil {
		return
	}
	t := time.NewTimer(time.Second)
	defer t.Stop()
	select {
	case <-done:
	case <-pg.quit:
	case <-t.C:
	}
}

func (pg *page) finish(id uint64, data []byte, err error) {
	pg.mu.Lock()
	ch := pg.pending[id]
	delete(pg.pending, id)
	pg.mu.Unlock()
	if ch != nil {
		ch <- callResult{data, err}
	}
}

func (pg *page) cancelPending(id uint64) {
	pg.mu.Lock()
	delete(pg.pending, id)
	pg.mu.Unlock()
}

func (pg *page) failAll(err error) {
	pg.mu.Lock()
	pending := pg.pending
	pg.pending = map[uint64]chan callResult{}
	pg.mu.Unlock()
	for _, ch := range pending {
		ch <- callResult{nil, err}
	}
}

func (pg *page) navigated() {
	pg.mu.Lock()
	ch := pg.navDone
	pg.navDone = nil
	pg.mu.Unlock()
	if ch != nil {
		close(ch)
	}
}

// cdp calls a DevTools protocol method and returns its result object.
func (pg *page) cdp(ctx context.Context, method string, params any) (json.RawMessage, error) {
	pj, err := json.Marshal(params)
	if err != nil {
		return nil, err
	}
	pg.mu.Lock()
	if pg.crashed {
		pg.mu.Unlock()
		return nil, &renderer.ConnectionLostError{Msg: "the WebView2 content process ended"}
	}
	pg.nextID++
	id := pg.nextID
	ch := make(chan callResult, 1)
	pg.pending[id] = ch
	pg.mu.Unlock()

	if err := pg.onThread(func() {
		m16, _ := windows.UTF16PtrFromString(method)
		p16, _ := windows.UTF16PtrFromString(string(pj))
		h := &cdpHandler{vtbl: handlerVtbl, refs: 1, pg: pg, id: id}
		liveHandlers.Store(h, struct{}{})
		hr := vtblCall(pg.webview, slotCallDevToolsProtocolMethod, uintptr(unsafe.Pointer(m16)), uintptr(unsafe.Pointer(p16)), uintptr(unsafe.Pointer(h)))
		runtime.KeepAlive(m16)
		runtime.KeepAlive(p16)
		if h.refs--; h.refs <= 0 { // our reference; WebView2 holds its own until it has called Invoke
			liveHandlers.Delete(h)
		}
		if int32(hr) < 0 {
			pg.finish(id, nil, fmt.Errorf("%s: HRESULT %#x", method, uint32(hr)))
		}
	}); err != nil {
		pg.finish(id, nil, err)
	}
	t := time.NewTimer(callTimeout)
	defer t.Stop()
	select {
	case r := <-ch:
		return r.data, r.err
	case <-ctx.Done():
		pg.cancelPending(id)
		return nil, ctx.Err()
	case <-t.C:
		pg.cancelPending(id)
		return nil, &renderer.ConnectionLostError{Msg: method + " timed out"}
	}
}

func (pg *page) SetViewport(ctx context.Context, width, height int) error {
	pg.mu.Lock()
	same := !pg.crashed && pg.viewW == width && pg.viewH == height
	pg.mu.Unlock()
	if same {
		return nil
	}
	_, err := pg.cdp(ctx, "Emulation.setDeviceMetricsOverride", map[string]any{
		"width": width, "height": height, "deviceScaleFactor": 1, "mobile": false,
	})
	if err == nil {
		pg.mu.Lock()
		pg.viewW, pg.viewH = width, height
		pg.mu.Unlock()
	}
	return err
}

func (pg *page) Navigate(ctx context.Context, url string) error {
	done := make(chan struct{})
	pg.mu.Lock()
	pg.navDone = done
	pg.mu.Unlock()
	if err := pg.onThread(func() { pg.chromium.Navigate(url) }); err != nil {
		return err
	}
	t := time.NewTimer(navigateTimeout)
	defer t.Stop()
	select {
	case <-done:
	case <-t.C: // like headless Chrome: render what has loaded so far
	case <-ctx.Done():
		return ctx.Err()
	}
	pg.mu.Lock()
	crashed := pg.crashed
	pg.mu.Unlock()
	if crashed {
		return &renderer.ConnectionLostError{Msg: "the WebView2 content process ended"}
	}
	return nil
}

func (pg *page) Eval(ctx context.Context, expression string) (json.RawMessage, error) {
	raw, err := pg.cdp(ctx, "Runtime.evaluate", map[string]any{
		"expression": expression, "awaitPromise": true, "returnByValue": true,
	})
	if err != nil {
		return nil, err
	}
	return renderer.EvaluateResult(raw)
}

func (pg *page) Capture(ctx context.Context, clip renderer.Clip, scale float64) ([]byte, error) {
	return pg.captureEncoded(ctx, "png", 0, clip, scale)
}

// CaptureJPEG returns a JPEG screenshot of clip for high-throughput video frame capture.
func (pg *page) CaptureJPEG(ctx context.Context, clip renderer.Clip, scale float64, quality int) ([]byte, error) {
	return pg.captureEncoded(ctx, "jpeg", quality, clip, scale)
}

func (pg *page) captureEncoded(ctx context.Context, format string, quality int, clip renderer.Clip, scale float64) ([]byte, error) {
	if scale <= 0 {
		scale = 1
	}
	params := map[string]any{
		"format":                format,
		"captureBeyondViewport": true,
		"clip":                  map[string]any{"x": clip.X, "y": clip.Y, "width": clip.Width, "height": clip.Height, "scale": scale},
	}
	if format == "jpeg" && quality > 0 {
		params["quality"] = quality
	}
	raw, err := pg.cdp(ctx, "Page.captureScreenshot", params)
	if err != nil {
		return nil, err
	}
	var shot struct {
		Data string `json:"data"`
	}
	if err := json.Unmarshal(raw, &shot); err != nil {
		return nil, err
	}
	return base64.StdEncoding.DecodeString(shot.Data)
}

// PrintPDF prints the document to a vector PDF through the DevTools protocol, as headless Chrome does: one sheet per
// CSS page, at the sizes its @page rules give (renderer.PDFPrinter).
func (pg *page) PrintPDF(ctx context.Context) ([]byte, error) {
	pg.mu.Lock()
	pg.viewW, pg.viewH = 0, 0
	pg.mu.Unlock()
	raw, err := pg.cdp(ctx, "Page.printToPDF", map[string]any{
		"printBackground":   true,
		"preferCSSPageSize": true,
		"marginTop":         0,
		"marginBottom":      0,
		"marginLeft":        0,
		"marginRight":       0,
	})
	if err != nil {
		return nil, err
	}
	var res struct {
		Data string `json:"data"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return nil, err
	}
	return base64.StdEncoding.DecodeString(res.Data)
}

func attachBrowserProcess(pid uint32) (proc, job windows.Handle) {
	proc, err := windows.OpenProcess(windows.SYNCHRONIZE|windows.PROCESS_TERMINATE|windows.PROCESS_SET_QUOTA, false, pid)
	if err != nil || proc == 0 {
		return 0, 0
	}
	job, err = windows.CreateJobObject(nil, nil)
	if err != nil || job == 0 {
		return proc, 0
	}
	var info windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err := windows.SetInformationJobObject(
		job,
		windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)),
		uint32(unsafe.Sizeof(info)),
	); err != nil {
		_ = windows.CloseHandle(job)
		return proc, 0
	}
	if err := windows.AssignProcessToJobObject(job, proc); err != nil {
		_ = windows.CloseHandle(job)
		return proc, 0
	}
	return proc, job
}

func (pg *page) waitAndTerminateBrowser() {
	pg.mu.Lock()
	proc := pg.browserProc
	job := pg.browserJob
	pg.browserProc = 0
	pg.browserJob = 0
	pg.mu.Unlock()

	if proc != 0 {
		event, err := windows.WaitForSingleObject(proc, 1500)
		if err != nil || event != windows.WAIT_OBJECT_0 {
			if job != 0 {
				_ = windows.TerminateJobObject(job, 1)
			}
			_ = windows.TerminateProcess(proc, 1)
			_, _ = windows.WaitForSingleObject(proc, 1000)
		}
		_ = windows.CloseHandle(proc)
	} else if job != 0 {
		_ = windows.TerminateJobObject(job, 1)
	}
	if job != 0 {
		_ = windows.CloseHandle(job)
	}
}

func (pg *page) Close() {
	pg.closeOnce.Do(func() {
		_ = pg.onThread(func() { procPostQuitMessage.Call(0) })
		close(pg.quit)
		t := time.NewTimer(closeTimeout)
		defer t.Stop()
		select {
		case <-pg.done:
		case <-t.C:
		}
		pg.waitAndTerminateBrowser()
		if !removeDataDir(pg.dataDir) {
			go removeDataDirDelayed(pg.dataDir)
		}
	})
}

// removeDataDir deletes the page's WebView2 profile once its browser processes have released locks on it.
func removeDataDir(dir string) bool {
	if dir == "" {
		return true
	}
	for _, d := range []time.Duration{0, 50 * time.Millisecond, 100 * time.Millisecond, 200 * time.Millisecond, 400 * time.Millisecond, 800 * time.Millisecond} {
		if d > 0 {
			time.Sleep(d)
		}
		if os.RemoveAll(dir) == nil {
			return true
		}
	}
	return false
}

func removeDataDirDelayed(dir string) {
	for _, d := range []time.Duration{time.Second, 2 * time.Second, 4 * time.Second} {
		time.Sleep(d)
		if os.RemoveAll(dir) == nil {
			return
		}
	}
}

// RunLoop runs fn: each WebView2 page runs a message loop on a thread of its own.
func RunLoop(fn func() int) int { return fn() }
