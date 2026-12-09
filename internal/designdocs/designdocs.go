// Package designdocs persists workspace-level Design.md specification documents on disk.
// Stored under <DataDir>/design-docs/ so both the UI and MCP agents can read and author named
// Design.md guidelines across every project in the workspace.
package designdocs

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/rocketonthemoon/weft/internal/model"
)

const (
	// MaxContentBytes caps each Design.md document at 512 KiB.
	MaxContentBytes = 512 << 10
)

var reSlugNonAlnum = regexp.MustCompile(`[^a-z0-9]+`)

// Meta describes a stored Design.md file without duplicating its markdown body.
type Meta struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Slug      string `json:"slug"`
	Summary   string `json:"summary,omitempty"`
	Bytes     int    `json:"bytes"`
	Lines     int    `json:"lines"`
	CreatedAt string `json:"createdAt"`
	UpdatedAt string `json:"updatedAt"`
}

// Doc is a full Design.md specification document with markdown content.
type Doc struct {
	Meta
	Content string `json:"content"`
}

// SaveInput creates or updates a Design.md document.
// Nil Name/Content on update preserves the existing value.
type SaveInput struct {
	ID      string  `json:"id,omitempty"`
	Name    *string `json:"name,omitempty"`
	Content *string `json:"content,omitempty"`
}

type entry struct {
	meta    Meta
	content string
}

// Store persists named Design.md documents in dir (<DataDir>/design-docs) with an in-memory cache.
type Store struct {
	mu    sync.RWMutex
	dir   string
	items map[string]entry
	order []string // newest UpdatedAt first
}

// NewStore creates a Design.md store rooted at dir (empty string runs in-memory).
func NewStore(dir string) *Store {
	return &Store{
		dir:   dir,
		items: map[string]entry{},
	}
}

// Load reads index.json and markdown files from disk (safe when the directory does not exist yet).
func (s *Store) Load() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.items = map[string]entry{}
	s.order = nil
	if s.dir == "" {
		return nil
	}
	b, err := os.ReadFile(filepath.Join(s.dir, "index.json"))
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	var list []Meta
	if err := json.Unmarshal(b, &list); err != nil {
		return err
	}
	for _, m := range list {
		if !model.IDRe.MatchString(m.ID) {
			continue
		}
		mdBytes, err := os.ReadFile(filepath.Join(s.dir, m.ID+".md"))
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		content := string(mdBytes)
		m.Name = cleanDocName(m.Name, "Untitled")
		m.Slug = slugify(m.Name)
		m.Bytes = len(content)
		m.Lines = countLines(content)
		m.Summary = extractSummary(content)
		s.items[m.ID] = entry{meta: m, content: content}
		s.order = append(s.order, m.ID)
	}
	s.sortOrderLocked()
	return nil
}

// List returns metadata for all Design.md docs ordered newest first, optionally filtered by query.
func (s *Store) List(query string) []Meta {
	s.mu.RLock()
	defer s.mu.RUnlock()
	q := strings.ToLower(strings.TrimSpace(query))
	out := make([]Meta, 0, len(s.order))
	for _, id := range s.order {
		e, ok := s.items[id]
		if !ok {
			continue
		}
		if q != "" && !matchesDoc(e, q) {
			continue
		}
		out = append(out, e.meta)
	}
	return out
}

// Get retrieves a Design.md document by ID, exact name (case-insensitive), or slug (with optional .md suffix).
func (s *Store) Get(idOrName string) (*Doc, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	e, ok := s.resolveLocked(idOrName)
	if !ok {
		return nil, model.NewHttpError(404, "Design.md not found")
	}
	return &Doc{Meta: e.meta, Content: e.content}, nil
}

// Save creates or updates a Design.md document and flushes it atomically to disk.
func (s *Store) Save(in SaveInput) (*Doc, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now().UTC().Format(time.RFC3339Nano)
	id := strings.TrimSpace(in.ID)
	var prev *entry
	isNew := id == ""
	if !isNew {
		if !model.IDRe.MatchString(id) {
			return nil, model.NewHttpError(400, "Invalid design doc id")
		}
		if existing, ok := s.items[id]; ok {
			cp := existing
			prev = &cp
		} else {
			isNew = true
		}
	}
	if id == "" {
		id = newID()
	}

	name := ""
	if prev != nil {
		name = prev.meta.Name
	}
	if in.Name != nil {
		trimmed := strings.TrimSpace(*in.Name)
		if trimmed == "" && prev != nil {
			return nil, model.NewHttpError(400, "Design.md name cannot be empty")
		}
		name = cleanDocName(trimmed, "Untitled")
	} else if name == "" {
		name = s.uniqueDefaultNameLocked("Untitled")
	}

	if conflict := s.findNameConflictLocked(id, name); conflict != "" {
		return nil, model.NewHttpError(409, fmt.Sprintf("A Design.md named %q already exists (%s)", name, conflict))
	}

	content := ""
	if prev != nil {
		content = prev.content
	}
	if in.Content != nil {
		if len(*in.Content) > MaxContentBytes {
			return nil, model.NewHttpError(413, fmt.Sprintf("Design.md exceeds %d KB limit", MaxContentBytes/1024))
		}
		content = *in.Content
	}

	createdAt := now
	if prev != nil && prev.meta.CreatedAt != "" {
		createdAt = prev.meta.CreatedAt
	}

	meta := Meta{
		ID:        id,
		Name:      name,
		Slug:      slugify(name),
		Summary:   extractSummary(content),
		Bytes:     len(content),
		Lines:     countLines(content),
		CreatedAt: createdAt,
		UpdatedAt: now,
	}

	if s.dir != "" {
		if err := writeAtomicBytes(filepath.Join(s.dir, id+".md"), []byte(content)); err != nil {
			return nil, err
		}
	}
	s.items[id] = entry{meta: meta, content: content}
	if !slices.Contains(s.order, id) {
		s.order = append(s.order, id)
	}
	s.sortOrderLocked()
	if err := s.writeIndexLocked(); err != nil {
		return nil, err
	}
	return &Doc{Meta: meta, Content: content}, nil
}

// Delete removes a Design.md document by ID, name, or slug.
func (s *Store) Delete(idOrName string) (*Meta, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.resolveLocked(idOrName)
	if !ok {
		return nil, model.NewHttpError(404, "Design.md not found")
	}
	id := e.meta.ID
	delete(s.items, id)
	s.order = slices.DeleteFunc(s.order, func(x string) bool { return x == id })
	if s.dir != "" {
		_ = os.Remove(filepath.Join(s.dir, id+".md"))
	}
	if err := s.writeIndexLocked(); err != nil {
		return nil, err
	}
	m := e.meta
	return &m, nil
}

func (s *Store) resolveLocked(idOrName string) (entry, bool) {
	q := strings.TrimSpace(idOrName)
	if q == "" {
		return entry{}, false
	}
	if e, ok := s.items[q]; ok {
		return e, true
	}
	trimmedExt := trimMDExt(q)
	low := strings.ToLower(trimmedExt)
	slugQ := slugify(trimmedExt)
	for _, id := range s.order {
		e := s.items[id]
		if strings.ToLower(trimMDExt(e.meta.Name)) == low {
			return e, true
		}
	}
	for _, id := range s.order {
		e := s.items[id]
		if e.meta.Slug == slugQ && slugQ != "" {
			return e, true
		}
	}
	return entry{}, false
}

func (s *Store) findNameConflictLocked(selfID, name string) string {
	want := strings.ToLower(trimMDExt(name))
	for _, id := range s.order {
		if id == selfID {
			continue
		}
		if e, ok := s.items[id]; ok && strings.ToLower(trimMDExt(e.meta.Name)) == want {
			return e.meta.Name
		}
	}
	return ""
}

func (s *Store) uniqueDefaultNameLocked(base string) string {
	if s.findNameConflictLocked("", base) == "" {
		return base
	}
	for i := 2; i < 1000; i++ {
		cand := fmt.Sprintf("%s %d", base, i)
		if s.findNameConflictLocked("", cand) == "" {
			return cand
		}
	}
	return base
}

func (s *Store) sortOrderLocked() {
	slices.SortStableFunc(s.order, func(a, b string) int {
		ma, mb := s.items[a].meta, s.items[b].meta
		if ma.UpdatedAt == mb.UpdatedAt {
			return strings.Compare(ma.ID, mb.ID)
		}
		if ma.UpdatedAt > mb.UpdatedAt {
			return -1
		}
		return 1
	})
}

func (s *Store) writeIndexLocked() error {
	if s.dir == "" {
		return nil
	}
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return err
	}
	list := make([]Meta, 0, len(s.order))
	for _, id := range s.order {
		if e, ok := s.items[id]; ok {
			list = append(list, e.meta)
		}
	}
	b, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomicBytes(filepath.Join(s.dir, "index.json"), b)
}

func writeAtomicBytes(dst string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	tmp := fmt.Sprintf("%s.tmp.%d", dst, time.Now().UnixNano())
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func newID() string {
	var b [4]byte
	_, _ = rand.Read(b[:])
	return "dd-" + hex.EncodeToString(b[:])
}

func trimMDExt(s string) string {
	s = strings.TrimSpace(s)
	low := strings.ToLower(s)
	switch {
	case strings.HasSuffix(low, ".design.md"):
		return strings.TrimSpace(s[:len(s)-len(".design.md")])
	case strings.HasSuffix(low, ".markdown"):
		return strings.TrimSpace(s[:len(s)-len(".markdown")])
	case strings.HasSuffix(low, ".md"):
		return strings.TrimSpace(s[:len(s)-len(".md")])
	default:
		return s
	}
}

func cleanDocName(raw, fallback string) string {
	s := model.CleanName(raw, fallback)
	if len([]rune(s)) > 96 {
		s = strings.TrimSpace(string([]rune(s)[:96]))
	}
	if s == "" {
		return fallback
	}
	return s
}

func slugify(name string) string {
	s := strings.ToLower(trimMDExt(name))
	s = reSlugNonAlnum.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	if s == "" {
		return "design"
	}
	return s
}

func countLines(content string) int {
	if content == "" {
		return 0
	}
	return strings.Count(content, "\n") + 1
}

func extractSummary(content string) string {
	for _, rawLine := range strings.Split(content, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || line == "---" || strings.HasPrefix(line, "```") {
			continue
		}
		if strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimLeft(line, "-*> ")
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if len([]rune(line)) > 140 {
			return strings.TrimSpace(string([]rune(line)[:137])) + "..."
		}
		return line
	}
	return ""
}

func matchesDoc(e entry, q string) bool {
	return strings.Contains(strings.ToLower(e.meta.Name), q) ||
		strings.Contains(e.meta.Slug, q) ||
		strings.Contains(strings.ToLower(e.content), q)
}
