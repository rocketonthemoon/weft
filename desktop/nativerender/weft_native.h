// C side of the native renderer page (see page_cgo.go). Every call returns at once and finishes on the UI
// thread, reporting back through weftNativeDone(id, data, len, err, page).
#ifndef WEFT_NATIVE_H
#define WEFT_NATIVE_H
#include <stdint.h>

void weft_page_new(uintptr_t id, int width, int height);
void weft_page_set_size(void *page, uintptr_t id, int width, int height);
void weft_page_navigate(void *page, uintptr_t id, const char *url);
void weft_page_eval(void *page, uintptr_t id, const char *body);
void weft_page_capture(void *page, uintptr_t id, double x, double y, double w, double h, double scale);
// Zooms the page by zoom (CSS pixels drawn as zoom device pixels) and sizes the view to width×height device
// pixels. Only WebKitGTK zooms: elsewhere it does nothing.
void weft_page_set_zoom(void *page, uintptr_t id, double zoom, int width, int height);
// Prints the page to a PDF of one width×height (CSS pixels) sheet per page the engine lays out, with backgrounds,
// and reports the PDF's bytes.
void weft_page_print(void *page, uintptr_t id, double width, double height);
void weft_page_close(void *page);

// A capture may come back as raw pixels rather than a PNG: this header, then height rows of width pixels,
// each premultiplied ARGB in a native-endian uint32 (Cairo's ARGB32), with no padding.
#define WEFT_RAW_MAGIC "WRAW"
typedef struct {
  char magic[4];
  int32_t width, height;
} WeftRaw;

// For programs without a UI loop of their own (tests): runs it on the calling (main) thread until quit.
int weft_loop_init(void);
void weft_loop_run(void);
void weft_loop_quit(void);

#define WEFT_ERR_CRASHED "weft:web-process-crashed"
#endif
