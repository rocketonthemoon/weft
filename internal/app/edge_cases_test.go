package app

import (
	"context"
	"errors"
	"testing"

	"github.com/rocketonthemoon/weft/internal/model"
)

// With no project document loaded, edits answer 409 instead of dereferencing a nil document.
func TestNoOpenDocumentIsAnErrorNotAPanic(t *testing.T) {
	a := newTestApp(t)
	a.Active().docMu.Lock()
	a.Active().state = nil
	a.Active().publishSnapshotLocked()
	a.Active().docMu.Unlock()
	ctx := context.Background()

	check := func(name string, err error) {
		t.Helper()
		var he *model.HttpError
		if !errors.As(err, &he) || he.Status != 409 {
			t.Errorf("%s: err=%v, want 409", name, err)
		}
	}
	_, err := a.Active().CreatePage(ctx, "P", "api")
	check("CreatePage", err)
	_, err = a.Active().SwitchPage(ctx, "x", "api")
	check("SwitchPage", err)
	check("FocusNodes", a.Active().FocusNodes(ctx, []string{"x"}, false))
	_, err = a.Active().AuditArtboards(ctx, AuditArtboardsOpts{})
	check("AuditArtboards", err)
}

func TestRenderHost(t *testing.T) {
	for in, want := range map[string]string{
		"":            "127.0.0.1",
		"0.0.0.0":     "127.0.0.1",
		"::":          "127.0.0.1",
		"localhost":   "127.0.0.1",
		"127.0.0.1":   "127.0.0.1",
		"::1":         "::1",
		"[::1]":       "::1",
		"192.168.1.5": "192.168.1.5",
	} {
		if got := RenderHost(in); got != want {
			t.Errorf("RenderHost(%q)=%q, want %q", in, got, want)
		}
	}
}
