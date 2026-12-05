//go:build linux && cgo

package nativerender

const (
	engine = "WebKitGTK"
	// WebKitGTK snapshots the whole document, so a clip past the viewport needs no resize.
	captureNeedsViewport = false
	// WebKitGTK snapshots at one device pixel per CSS pixel: Capture zooms the page for a larger scale.
	captureZooms = true
)

// The engine ships with the OS (and with the Wails app that links it).
func engineInstalled() bool { return true }
