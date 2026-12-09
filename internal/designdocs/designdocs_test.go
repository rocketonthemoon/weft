package designdocs

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rocketonthemoon/weft/internal/model"
)

func strPtr(s string) *string { return &s }

func TestStoreCRUDAndLookup(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "design-docs")
	s := NewStore(dir)
	if err := s.Load(); err != nil {
		t.Fatalf("Load empty: %v", err)
	}
	if list := s.List(""); len(list) != 0 {
		t.Fatalf("expected empty list, got %d", len(list))
	}

	content := "# Acme Editorial\n\nWarm grayscale surfaces with crisp hairline borders.\n\n- Accent: `#e5e5e5`\n"
	created, err := s.Save(SaveInput{
		Name:    strPtr("Acme Editorial"),
		Content: strPtr(content),
	})
	if err != nil {
		t.Fatalf("Save create: %v", err)
	}
	if !strings.HasPrefix(created.ID, "dd-") || created.Slug != "acme-editorial" {
		t.Fatalf("unexpected id/slug: %+v", created)
	}
	if created.Summary != "Warm grayscale surfaces with crisp hairline borders." {
		t.Fatalf("unexpected summary: %q", created.Summary)
	}

	// Lookup by ID, exact case-insensitive name, or .md suffix / slug.
	for _, key := range []string{created.ID, "acme editorial", "Acme Editorial.md", "acme-editorial"} {
		got, err := s.Get(key)
		if err != nil {
			t.Fatalf("Get(%q): %v", key, err)
		}
		if got.Content != content {
			t.Fatalf("Get(%q) content mismatch", key)
		}
	}

	// Duplicate name is rejected with 409.
	if _, err := s.Save(SaveInput{Name: strPtr("acme editorial"), Content: strPtr("# Duplicate")}); err == nil {
		t.Fatalf("expected 409 duplicate name error")
	} else if he, ok := err.(*model.HttpError); !ok || he.Status != http.StatusConflict {
		t.Fatalf("expected HttpError 409, got %#v", err)
	}

	// Reload from disk verifies persistence (<id>.md + index.json).
	if _, err := os.Stat(filepath.Join(dir, created.ID+".md")); err != nil {
		t.Fatalf("expected markdown file on disk: %v", err)
	}
	reloaded := NewStore(dir)
	if err := reloaded.Load(); err != nil {
		t.Fatalf("reload: %v", err)
	}
	got, err := reloaded.Get("Acme Editorial")
	if err != nil || got.Content != content {
		t.Fatalf("reloaded Get failed: %+v, err=%v", got, err)
	}

	// Search filters by markdown content too.
	if hits := reloaded.List("hairline"); len(hits) != 1 || hits[0].ID != created.ID {
		t.Fatalf("expected content search hit, got %+v", hits)
	}

	// Partial update preserves existing content when nil.
	updated, err := reloaded.Save(SaveInput{
		ID:   created.ID,
		Name: strPtr("Acme v2"),
	})
	if err != nil {
		t.Fatalf("Save rename: %v", err)
	}
	if updated.Name != "Acme v2" || updated.Content != content {
		t.Fatalf("expected preserved content after rename: %+v", updated)
	}

	// Oversized payload fails cleanly.
	big := strings.Repeat("a", MaxContentBytes+1)
	if _, err := reloaded.Save(SaveInput{ID: created.ID, Content: &big}); err == nil {
		t.Fatalf("expected 413 for oversized content")
	}

	// Delete removes from disk & store.
	if _, err := reloaded.Delete("Acme v2"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, created.ID+".md")); !os.IsNotExist(err) {
		t.Fatalf("expected deleted markdown file, got err=%v", err)
	}
	if len(reloaded.List("")) != 0 {
		t.Fatalf("expected empty list after delete")
	}
}
