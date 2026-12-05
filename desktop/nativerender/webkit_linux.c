// WebKitGTK page for the native renderer: an offscreen GTK window holding a WebKitWebView.
// All WebKit calls run on the GTK main thread (the app's, or weft_loop_run's in tests).
#include <math.h>
#include <string.h>
#include <unistd.h>
#include <glib/gstdio.h>
#include <gtk/gtk.h>
#include <webkit2/webkit2.h>
#include "weft_native.h"
#include "_cgo_export.h"

typedef struct {
  GtkWidget *window;
  WebKitWebView *view;
  uintptr_t nav_id;     // pending Navigate, finished by its load's FINISHED
  gboolean nav_started; // STARTED seen since load_uri: a FINISHED before it belongs to a cancelled older load
  gboolean crashed;
} Page;

typedef struct {
  uintptr_t id;
  Page *page;
  char *str;
  int w, h;
  double x, y, cw, ch, scale;
} Req;

// post queues fn to run on the GTK main thread. Not g_main_context_invoke: while no thread owns the default
// context (before gtk_main starts, as when RunLoop's tests begin), that runs fn at once on the calling thread,
// and WebKit created off its main thread later aborts on RELEASE_ASSERT(RunLoop::isMain()).
static void post(GSourceFunc fn, gpointer data) { g_idle_add_full(G_PRIORITY_DEFAULT, fn, data, NULL); }

static Req *req_new(uintptr_t id, void *page) {
  Req *r = g_new0(Req, 1);
  r->id = id;
  r->page = page;
  return r;
}

static void req_free(Req *r) {
  g_free(r->str);
  g_free(r);
}

static void done(uintptr_t id, const void *data, int len, const char *err, void *page) {
  weftNativeDone(id, (void *)data, len, (char *)err, page);
}

static gboolean crashed(Req *r) {
  if (!r->page->crashed) return FALSE;
  done(r->id, NULL, 0, WEFT_ERR_CRASHED, NULL);
  req_free(r);
  return TRUE;
}

static void on_load_changed(WebKitWebView *view, WebKitLoadEvent ev, gpointer data) {
  Page *p = data;
  if (ev == WEBKIT_LOAD_STARTED) p->nav_started = TRUE;
  if (ev != WEBKIT_LOAD_FINISHED || !p->nav_started) return;
  if (p->nav_id) {
    uintptr_t id = p->nav_id;
    p->nav_id = 0;
    done(id, NULL, 0, NULL, NULL);
  }
}

static void on_crashed(WebKitWebView *view, WebKitWebProcessTerminationReason reason, gpointer data) {
  Page *p = data;
  p->crashed = TRUE;
  if (p->nav_id) {
    uintptr_t id = p->nav_id;
    p->nav_id = 0;
    done(id, NULL, 0, WEFT_ERR_CRASHED, NULL);
  }
}

static void resize(Page *p, int w, int h) {
  gtk_widget_set_size_request(GTK_WIDGET(p->view), w, h);
  gtk_window_resize(GTK_WINDOW(p->window), w, h);
}

static gboolean do_new(gpointer data) {
  Req *r = data;
  Page *p = g_new0(Page, 1);
  // Nothing a render loads is kept: no cookies, cache or storage on disk.
  WebKitWebContext *ctx = webkit_web_context_new_ephemeral();
  p->view = WEBKIT_WEB_VIEW(webkit_web_view_new_with_context(ctx));
  g_object_unref(ctx);
  WebKitSettings *s = webkit_web_view_get_settings(p->view);
  G_GNUC_BEGIN_IGNORE_DEPRECATIONS
  webkit_settings_set_hardware_acceleration_policy(s, WEBKIT_HARDWARE_ACCELERATION_POLICY_NEVER);
  G_GNUC_END_IGNORE_DEPRECATIONS
  p->window = gtk_offscreen_window_new();
  gtk_container_add(GTK_CONTAINER(p->window), GTK_WIDGET(p->view));
  resize(p, r->w, r->h);
  g_signal_connect(p->view, "load-changed", G_CALLBACK(on_load_changed), p);
  g_signal_connect(p->view, "web-process-terminated", G_CALLBACK(on_crashed), p);
  gtk_widget_show_all(p->window);
  done(r->id, NULL, 0, NULL, p);
  req_free(r);
  return G_SOURCE_REMOVE;
}

void weft_page_new(uintptr_t id, int width, int height) {
  Req *r = req_new(id, NULL);
  r->w = width;
  r->h = height;
  post(do_new, r);
}

static gboolean do_set_size(gpointer data) {
  Req *r = data;
  if (crashed(r)) return G_SOURCE_REMOVE;
  resize(r->page, r->w, r->h);
  done(r->id, NULL, 0, NULL, NULL);
  req_free(r);
  return G_SOURCE_REMOVE;
}

void weft_page_set_size(void *page, uintptr_t id, int width, int height) {
  Req *r = req_new(id, page);
  r->w = width;
  r->h = height;
  post(do_set_size, r);
}

static gboolean do_navigate(gpointer data) {
  Req *r = data;
  Page *p = r->page;
  if (crashed(r)) return G_SOURCE_REMOVE;
  if (p->nav_id) { // the previous one timed out on the Go side; let it go
    done(p->nav_id, NULL, 0, NULL, NULL);
    p->nav_id = 0;
  }
  p->nav_id = r->id;
  p->nav_started = FALSE;
  webkit_web_view_load_uri(p->view, r->str);
  req_free(r);
  return G_SOURCE_REMOVE;
}

void weft_page_navigate(void *page, uintptr_t id, const char *url) {
  Req *r = req_new(id, page);
  r->str = g_strdup(url);
  post(do_navigate, r);
}

static void eval_done(GObject *src, GAsyncResult *res, gpointer data) {
  Req *r = data;
  GError *err = NULL;
  JSCValue *v = webkit_web_view_call_async_javascript_function_finish(WEBKIT_WEB_VIEW(src), res, &err);
  if (!v) {
    done(r->id, NULL, 0, r->page->crashed ? WEFT_ERR_CRASHED : (err && err->message ? err->message : "evaluate failed"), NULL);
    g_clear_error(&err);
  } else {
    char *s = jsc_value_to_string(v);
    done(r->id, s, (int)strlen(s), NULL, NULL);
    g_free(s);
    g_object_unref(v);
  }
  req_free(r);
}

static gboolean do_eval(gpointer data) {
  Req *r = data;
  if (crashed(r)) return G_SOURCE_REMOVE;
  webkit_web_view_call_async_javascript_function(r->page->view, r->str, -1, NULL, NULL, NULL, NULL, eval_done, r);
  return G_SOURCE_REMOVE;
}

void weft_page_eval(void *page, uintptr_t id, const char *body) {
  Req *r = req_new(id, page);
  r->str = g_strdup(body);
  post(do_eval, r);
}

static void snapshot_done(GObject *src, GAsyncResult *res, gpointer data) {
  Req *r = data;
  GError *err = NULL;
  cairo_surface_t *snap = webkit_web_view_get_snapshot_finish(WEBKIT_WEB_VIEW(src), res, &err);
  if (!snap) {
    done(r->id, NULL, 0, r->page->crashed ? WEFT_ERR_CRASHED : (err && err->message ? err->message : "snapshot failed"), NULL);
    g_clear_error(&err);
    req_free(r);
    return;
  }
  int w = (int)lround(r->cw * r->scale), h = (int)lround(r->ch * r->scale);
  if (w < 1) w = 1;
  if (h < 1) h = 1;
  // The snapshot is the whole document from its top-left corner; crop the clip out of it, scaled, straight into
  // the reply: a WeftRaw header and then the rows, premultiplied ARGB32 in native byte order. Go encodes the PNG,
  // off this (the UI) thread.
  size_t stride = (size_t)w * 4, len = sizeof(WeftRaw) + stride * (size_t)h;
  unsigned char *buf = g_try_malloc0(len);
  if (!buf) {
    done(r->id, NULL, 0, "not enough memory for the capture", NULL);
    cairo_surface_destroy(snap);
    req_free(r);
    return;
  }
  WeftRaw *hdr = (WeftRaw *)buf;
  memcpy(hdr->magic, WEFT_RAW_MAGIC, 4);
  hdr->width = w;
  hdr->height = h;
  cairo_surface_t *out = cairo_image_surface_create_for_data(buf + sizeof(WeftRaw), CAIRO_FORMAT_ARGB32, w, h, (int)stride);
  cairo_t *cr = cairo_create(out);
  if (r->scale != 1) cairo_scale(cr, r->scale, r->scale);
  cairo_set_source_surface(cr, snap, -r->x, -r->y);
  cairo_pattern_set_filter(cairo_get_source(cr), r->scale == 1 ? CAIRO_FILTER_NEAREST : CAIRO_FILTER_GOOD);
  cairo_set_operator(cr, CAIRO_OPERATOR_SOURCE);
  cairo_paint(cr);
  cairo_destroy(cr);
  cairo_surface_flush(out);
  cairo_status_t st = cairo_surface_status(out);
  cairo_surface_destroy(out);
  cairo_surface_destroy(snap);
  if (st != CAIRO_STATUS_SUCCESS) done(r->id, NULL, 0, cairo_status_to_string(st), NULL);
  else if (len > G_MAXINT) done(r->id, NULL, 0, "the capture is too large", NULL);
  else done(r->id, buf, (int)len, NULL, NULL);
  g_free(buf);
  req_free(r);
}

static gboolean do_capture(gpointer data) {
  Req *r = data;
  if (crashed(r)) return G_SOURCE_REMOVE;
  webkit_web_view_get_snapshot(r->page->view, WEBKIT_SNAPSHOT_REGION_FULL_DOCUMENT, WEBKIT_SNAPSHOT_OPTIONS_NONE, NULL, snapshot_done, r);
  return G_SOURCE_REMOVE;
}

void weft_page_capture(void *page, uintptr_t id, double x, double y, double w, double h, double scale) {
  Req *r = req_new(id, page);
  r->x = x;
  r->y = y;
  r->cw = w;
  r->ch = h;
  r->scale = scale;
  post(do_capture, r);
}

static gboolean do_set_zoom(gpointer data) {
  Req *r = data;
  if (crashed(r)) return G_SOURCE_REMOVE;
  webkit_web_view_set_zoom_level(r->page->view, r->scale);
  resize(r->page, r->w, r->h);
  done(r->id, NULL, 0, NULL, NULL);
  req_free(r);
  return G_SOURCE_REMOVE;
}

void weft_page_set_zoom(void *page, uintptr_t id, double zoom, int width, int height) {
  Req *r = req_new(id, page);
  r->scale = zoom;
  r->w = width;
  r->h = height;
  post(do_set_zoom, r);
}

typedef struct {
  Req *req;
  char *path;
  gboolean failed;
} PrintJob;

static void print_finished(WebKitPrintOperation *op, gpointer data) {
  PrintJob *j = data;
  if (!j->failed) {
    gchar *pdf = NULL;
    gsize len = 0;
    GError *err = NULL;
    if (g_file_get_contents(j->path, &pdf, &len, &err) && len > 0 && len <= G_MAXINT) done(j->req->id, pdf, (int)len, NULL, NULL);
    else done(j->req->id, NULL, 0, err && err->message ? err->message : "the printed PDF is missing or too large", NULL);
    g_clear_error(&err);
    g_free(pdf);
  }
  g_unlink(j->path);
  g_free(j->path);
  req_free(j->req);
  g_free(j);
  g_object_unref(op);
}

static void print_failed(WebKitPrintOperation *op, GError *err, gpointer data) {
  PrintJob *j = data;
  j->failed = TRUE; // "finished" follows: it cleans up
  done(j->req->id, NULL, 0, j->req->page->crashed ? WEFT_ERR_CRASHED : (err && err->message ? err->message : "printing failed"), NULL);
}

static gboolean do_print(gpointer data) {
  Req *r = data;
  if (crashed(r)) return G_SOURCE_REMOVE;
  // WebKitGTK prints through GTK's "Print to File" printer to a file: a temporary one, read back when it is done.
  GError *err = NULL;
  char *path = NULL;
  int fd = g_file_open_tmp("weft-print-XXXXXX.pdf", &path, &err);
  if (fd < 0) {
    done(r->id, NULL, 0, err && err->message ? err->message : "no temporary file to print to", NULL);
    g_clear_error(&err);
    req_free(r);
    return G_SOURCE_REMOVE;
  }
  close(fd);
  char *uri = g_filename_to_uri(path, NULL, NULL);
  GtkPrintSettings *ps = gtk_print_settings_new();
  gtk_print_settings_set_printer(ps, "Print to File");
  gtk_print_settings_set(ps, GTK_PRINT_SETTINGS_OUTPUT_FILE_FORMAT, "pdf");
  gtk_print_settings_set(ps, GTK_PRINT_SETTINGS_OUTPUT_URI, uri);
  // On paper the sheet's size (CSS pixels are 3/4 of a point), without margins.
  GtkPaperSize *paper = gtk_paper_size_new_custom("weft", "weft", r->cw * 0.75, r->ch * 0.75, GTK_UNIT_POINTS);
  GtkPageSetup *setup = gtk_page_setup_new();
  gtk_page_setup_set_paper_size(setup, paper);
  gtk_page_setup_set_orientation(setup, GTK_PAGE_ORIENTATION_PORTRAIT);
  gtk_page_setup_set_top_margin(setup, 0, GTK_UNIT_POINTS);
  gtk_page_setup_set_bottom_margin(setup, 0, GTK_UNIT_POINTS);
  gtk_page_setup_set_left_margin(setup, 0, GTK_UNIT_POINTS);
  gtk_page_setup_set_right_margin(setup, 0, GTK_UNIT_POINTS);
  PrintJob *j = g_new0(PrintJob, 1);
  j->req = r;
  j->path = path;
  WebKitPrintOperation *op = webkit_print_operation_new(r->page->view);
  webkit_print_operation_set_print_settings(op, ps);
  webkit_print_operation_set_page_setup(op, setup);
  g_signal_connect(op, "finished", G_CALLBACK(print_finished), j);
  g_signal_connect(op, "failed", G_CALLBACK(print_failed), j);
  webkit_print_operation_print(op);
  gtk_paper_size_free(paper);
  g_object_unref(setup);
  g_object_unref(ps);
  g_free(uri);
  return G_SOURCE_REMOVE;
}

void weft_page_print(void *page, uintptr_t id, double width, double height) {
  Req *r = req_new(id, page);
  r->cw = width;
  r->ch = height;
  post(do_print, r);
}

static gboolean do_close(gpointer data) {
  Page *p = data;
  if (p->nav_id) done(p->nav_id, NULL, 0, WEFT_ERR_CRASHED, NULL);
  gtk_widget_destroy(p->window);
  g_free(p);
  return G_SOURCE_REMOVE;
}

void weft_page_close(void *page) { post(do_close, page); }

int weft_loop_init(void) { return gtk_init_check(NULL, NULL) ? 1 : 0; }
void weft_loop_run(void) { gtk_main(); }
static gboolean do_quit(gpointer data) {
  gtk_main_quit();
  return G_SOURCE_REMOVE;
}
void weft_loop_quit(void) { post(do_quit, NULL); }
