// Package illustrations manages weft's workspace-level Illustration Store:
// saving dual-format illustrations (editable Playground layers + web-ready SVG/PNG composites)
// under <DataDir>/illustrations/ for reuse across projects.
package illustrations

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/rocketonthemoon/weft/internal/artstruct"
	"github.com/rocketonthemoon/weft/internal/model"
)

const (
	MaxIllustrations = 500
	MaxAssetFileBytes = 20 * 1024 * 1024
)

var (
	reFileSafe     = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,80}$`)
	reUnsafeSVGTag = regexp.MustCompile(`(?i)<script\b|on[a-z]+\s*=|javascript:|<\s*(?:iframe|object|embed|foreignobject)\b`)
	validKinds     = map[string]struct{}{"vector": {}, "paint": {}, "hybrid": {}}
	validLayerKind = map[string]struct{}{"paint": {}, "vector": {}, "reference": {}}
)

// Meta is the lightweight catalog metadata returned in Illustration Store listings.
type Meta struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	Tags           []string `json:"tags,omitempty"`
	Kind           string   `json:"kind"` // "vector" | "paint" | "hybrid"
	Width          int      `json:"width"`
	Height         int      `json:"height"`
	CompositeAsset string   `json:"compositeAsset,omitempty"`
	PreviewSVG     string   `json:"previewSvg,omitempty"`
	HasArtStruct   bool     `json:"hasArtStruct,omitempty"`
	LayerCount     int      `json:"layerCount"`
	CreatedAt      string   `json:"createdAt"`
	UpdatedAt      string   `json:"updatedAt"`
}

// PlaygroundLayer persists an editable layer inside the Illustrations Playground.
type PlaygroundLayer struct {
	ID        string  `json:"id"`
	Name      string  `json:"name"`
	Type      string  `json:"type"` // "paint" | "vector" | "reference"
	Visible   bool    `json:"visible"`
	Locked    bool    `json:"locked"`
	AlphaLock bool    `json:"alphaLock,omitempty"`
	ClipBelow bool    `json:"clipBelow,omitempty"`
	Opacity   float64 `json:"opacity"`
	BlendMode string  `json:"blendMode,omitempty"`
	AssetFile string  `json:"assetFile,omitempty"`
	SVGMarkup string  `json:"svgMarkup,omitempty"`
}

// Item is the complete stored illustration (catalog metadata + editable Playground layers + web SVG).
type Item struct {
	Meta
	SVGMarkup string            `json:"svgMarkup,omitempty"`
	Layers    []PlaygroundLayer `json:"layers"`
	ArtStruct *artstruct.Spec   `json:"artStruct,omitempty"`
}

// SaveLayerInput carries one layer (with optional base64/data-URL PNG payload) for Save.
type SaveLayerInput struct {
	ID        string  `json:"id"`
	Name      string  `json:"name"`
	Type      string  `json:"type"`
	Visible   bool    `json:"visible"`
	Locked    bool    `json:"locked"`
	AlphaLock bool    `json:"alphaLock,omitempty"`
	ClipBelow bool    `json:"clipBelow,omitempty"`
	Opacity   float64 `json:"opacity"`
	BlendMode string  `json:"blendMode,omitempty"`
	AssetFile string  `json:"assetFile,omitempty"`
	ImageData string  `json:"imageData,omitempty"` // PNG/WebP data URL or base64
	SVGMarkup string  `json:"svgMarkup,omitempty"`
}

// SaveInput is the request payload for creating or updating a stored illustration.
type SaveInput struct {
	ID            string           `json:"id,omitempty"`
	Name          string           `json:"name"`
	Tags          []string         `json:"tags,omitempty"`
	Kind          string           `json:"kind"`
	Width         int              `json:"width"`
	Height        int              `json:"height"`
	CompositeData string           `json:"compositeData,omitempty"` // PNG/WebP data URL or base64
	SVGMarkup     string           `json:"svgMarkup,omitempty"`
	Layers        []SaveLayerInput `json:"layers,omitempty"`
	ArtStruct     *artstruct.Spec  `json:"artStruct,omitempty"`
}

// Store persists workspace illustrations on disk with in-memory index caching.
type Store struct {
	mu      sync.RWMutex
	dir     string
	items   map[string]Meta
	order   []string // newest first
}

// NewStore creates an Illustration Store rooted at dir (e.g. <DataDir>/illustrations).
func NewStore(dir string) *Store {
	return &Store{
		dir:   dir,
		items: map[string]Meta{},
	}
}

// Load reads index.json from disk (safe when the directory does not exist yet).
func (s *Store) Load() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.items = map[string]Meta{}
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
		s.items[m.ID] = m
		s.order = append(s.order, m.ID)
	}
	s.sortOrderLocked()
	return nil
}

func (s *Store) sortOrderLocked() {
	slices.SortStableFunc(s.order, func(a, b string) int {
		ma, mb := s.items[a], s.items[b]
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
		if m, ok := s.items[id]; ok {
			list = append(list, m)
		}
	}
	return writeAtomicJSON(filepath.Join(s.dir, "index.json"), list)
}

func writeAtomicJSON(dst string, val any) error {
	b, err := json.MarshalIndent(val, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomicBytes(dst, b)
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

func cleanTags(raw []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, t := range raw {
		c := strings.TrimSpace(t)
		if c == "" {
			continue
		}
		if len([]rune(c)) > 32 {
			c = string([]rune(c)[:32])
		}
		low := strings.ToLower(c)
		if !seen[low] {
			seen[low] = true
			out = append(out, c)
		}
		if len(out) >= 12 {
			break
		}
	}
	return out
}

func decodeImagePayload(raw string) ([]byte, string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil, "", nil
	}
	if strings.HasPrefix(s, "data:") {
		idx := strings.Index(s, ",")
		if idx == -1 {
			return nil, "", model.NewHttpError(400, "Invalid image data URL")
		}
		s = s[idx+1:]
	}
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return nil, "", model.NewHttpError(400, "Invalid base64 image payload")
	}
	if len(b) == 0 {
		return nil, "", nil
	}
	if len(b) > MaxAssetFileBytes {
		return nil, "", model.NewHttpError(413, "Illustration image exceeds 20 MB limit")
	}
	if len(b) >= 8 && bytes.Equal(b[:8], []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}) {
		return b, "png", nil
	}
	if len(b) >= 12 && bytes.Equal(b[:4], []byte("RIFF")) && bytes.Equal(b[8:12], []byte("WEBP")) {
		return b, "webp", nil
	}
	return nil, "", model.NewHttpError(400, "Unsupported image format (use PNG or WebP)")
}

func cleanSVGMarkup(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", nil
	}
	if reUnsafeSVGTag.MatchString(s) {
		return "", model.NewHttpError(400, "Unsafe SVG content is not allowed")
	}
	return s, nil
}

// List returns matching illustrations sorted newest first.
func (s *Store) List(query, tag string) []Meta {
	s.mu.RLock()
	defer s.mu.RUnlock()
	q := strings.ToLower(strings.TrimSpace(query))
	t := strings.ToLower(strings.TrimSpace(tag))
	out := make([]Meta, 0, len(s.order))
	for _, id := range s.order {
		m, ok := s.items[id]
		if !ok {
			continue
		}
		if t != "" {
			hasTag := false
			for _, mt := range m.Tags {
				if strings.ToLower(mt) == t {
					hasTag = true
					break
				}
			}
			if !hasTag {
				continue
			}
		}
		if q != "" {
			match := strings.Contains(strings.ToLower(m.Name), q)
			if !match {
				for _, mt := range m.Tags {
					if strings.Contains(strings.ToLower(mt), q) {
						match = true
						break
					}
				}
			}
			if !match {
				continue
			}
		}
		out = append(out, m)
	}
	return out
}

// Get loads the full illustration item (including editable layers) from disk.
func (s *Store) Get(id string) (*Item, error) {
	if !model.IDRe.MatchString(id) {
		return nil, model.NewHttpError(400, "Invalid illustration id")
	}
	s.mu.RLock()
	_, ok := s.items[id]
	dir := s.dir
	s.mu.RUnlock()
	if !ok {
		return nil, model.NewHttpError(404, "Illustration not found")
	}
	b, err := os.ReadFile(filepath.Join(dir, "items", id+".json"))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, model.NewHttpError(404, "Illustration not found")
		}
		return nil, err
	}
	var item Item
	if err := json.Unmarshal(b, &item); err != nil {
		return nil, err
	}
	return &item, nil
}

// Save creates or updates an illustration and writes its assets + index atomically.
func (s *Store) Save(in SaveInput) (*Item, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now().UTC().Format(time.RFC3339Nano)
	id := strings.TrimSpace(in.ID)
	isNew := id == ""
	if isNew {
		if len(s.items) >= MaxIllustrations {
			return nil, model.NewHttpError(400, fmt.Sprintf("Illustration Store limit (%d) reached", MaxIllustrations))
		}
		id = "il-" + model.NewID()
	} else if !model.IDRe.MatchString(id) {
		return nil, model.NewHttpError(400, "Invalid illustration id")
	}

	var prevItem *Item
	createdAt := now
	if !isNew {
		if existingMeta, ok := s.items[id]; ok {
			createdAt = existingMeta.CreatedAt
			if b, err := os.ReadFile(filepath.Join(s.dir, "items", id+".json")); err == nil {
				var pit Item
				if json.Unmarshal(b, &pit) == nil {
					prevItem = &pit
				}
			}
		}
	}

	name := model.CleanName(in.Name, "Untitled Illustration")
	kind := strings.TrimSpace(strings.ToLower(in.Kind))
	if _, ok := validKinds[kind]; !ok {
		kind = "hybrid"
	}
	w, h := in.Width, in.Height
	if w <= 0 {
		w = 1024
	}
	if h <= 0 {
		h = 1024
	}
	if w > 8192 || h > 8192 {
		return nil, model.NewHttpError(400, "Illustration dimensions cannot exceed 8192px")
	}

	svgMarkup, err := cleanSVGMarkup(in.SVGMarkup)
	if err != nil {
		return nil, err
	}

	assetDir := filepath.Join(s.dir, "assets", id)
	usedFiles := map[string]bool{}

	compositeAsset := ""
	if in.CompositeData != "" {
		rawBytes, ext, err := decodeImagePayload(in.CompositeData)
		if err != nil {
			return nil, err
		}
		if len(rawBytes) > 0 {
			compositeAsset = fmt.Sprintf("composite-%d.%s", time.Now().UnixNano(), ext)
			if s.dir != "" {
				if err := writeAtomicBytes(filepath.Join(assetDir, compositeAsset), rawBytes); err != nil {
					return nil, err
				}
			}
			usedFiles[compositeAsset] = true
		}
	} else if prevItem != nil && prevItem.CompositeAsset != "" {
		compositeAsset = prevItem.CompositeAsset
		usedFiles[compositeAsset] = true
	}

	layers := make([]PlaygroundLayer, 0, len(in.Layers))
	for idx, lin := range in.Layers {
		lid := strings.TrimSpace(lin.ID)
		if lid == "" || !model.IDRe.MatchString(lid) {
			lid = fmt.Sprintf("layer-%d", idx+1)
		}
		ltype := strings.TrimSpace(strings.ToLower(lin.Type))
		if _, ok := validLayerKind[ltype]; !ok {
			ltype = "paint"
		}
		layerSVG, err := cleanSVGMarkup(lin.SVGMarkup)
		if err != nil {
			return nil, err
		}
		assetFile := strings.TrimSpace(lin.AssetFile)
		if lin.ImageData != "" {
			rawBytes, ext, err := decodeImagePayload(lin.ImageData)
			if err != nil {
				return nil, err
			}
			if len(rawBytes) > 0 {
				assetFile = fmt.Sprintf("%s-%d.%s", lid, time.Now().UnixNano(), ext)
				if s.dir != "" {
					if err := writeAtomicBytes(filepath.Join(assetDir, assetFile), rawBytes); err != nil {
						return nil, err
					}
				}
			}
		} else if assetFile != "" && !reFileSafe.MatchString(assetFile) {
			return nil, model.NewHttpError(400, "Invalid layer asset filename")
		}
		if assetFile != "" {
			usedFiles[assetFile] = true
		}
		op := lin.Opacity
		if op <= 0 && lin.Opacity == 0 {
			op = 1
		}
		if op > 1 {
			op = 1
		}
		layers = append(layers, PlaygroundLayer{
			ID:        lid,
			Name:      model.CleanName(lin.Name, fmt.Sprintf("Layer %d", idx+1)),
			Type:      ltype,
			Visible:   lin.Visible,
			Locked:    lin.Locked,
			AlphaLock: lin.AlphaLock,
			ClipBelow: lin.ClipBelow,
			Opacity:   op,
			BlendMode: strings.TrimSpace(lin.BlendMode),
			AssetFile: assetFile,
			SVGMarkup: layerSVG,
		})
	}

	// Clean up stale assets from previous save of this illustration.
	if s.dir != "" {
		if entries, err := os.ReadDir(assetDir); err == nil {
			for _, e := range entries {
				if !e.IsDir() && !usedFiles[e.Name()] {
					_ = os.Remove(filepath.Join(assetDir, e.Name()))
				}
			}
		}
	}

	spec := in.ArtStruct
	if spec == nil && prevItem != nil {
		spec = prevItem.ArtStruct
	}

	previewSVG := ""
	if svgMarkup != "" && (kind == "vector" || compositeAsset == "") {
		previewSVG = svgMarkup
	}
	item := Item{
		Meta: Meta{
			ID:             id,
			Name:           name,
			Tags:           cleanTags(in.Tags),
			Kind:           kind,
			Width:          w,
			Height:         h,
			CompositeAsset: compositeAsset,
			PreviewSVG:     previewSVG,
			HasArtStruct:   spec != nil,
			LayerCount:     len(layers),
			CreatedAt:      createdAt,
			UpdatedAt:      now,
		},
		SVGMarkup: svgMarkup,
		Layers:    layers,
		ArtStruct: spec,
	}

	if s.dir != "" {
		if err := writeAtomicJSON(filepath.Join(s.dir, "items", id+".json"), item); err != nil {
			return nil, err
		}
	}
	if _, existed := s.items[id]; !existed {
		s.order = append(s.order, id)
	}
	s.items[id] = item.Meta
	s.sortOrderLocked()
	if err := s.writeIndexLocked(); err != nil {
		return nil, err
	}
	return &item, nil
}

// UpdateMeta renames or updates tags on a saved illustration.
func (s *Store) UpdateMeta(id string, name *string, tags *[]string) (*Meta, error) {
	if !model.IDRe.MatchString(id) {
		return nil, model.NewHttpError(400, "Invalid illustration id")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	meta, ok := s.items[id]
	if !ok {
		return nil, model.NewHttpError(404, "Illustration not found")
	}
	itemPath := filepath.Join(s.dir, "items", id+".json")
	var item Item
	if b, err := os.ReadFile(itemPath); err == nil {
		_ = json.Unmarshal(b, &item)
	} else {
		item.Meta = meta
	}
	if name != nil {
		meta.Name = model.CleanName(*name, meta.Name)
		item.Name = meta.Name
	}
	if tags != nil {
		cleaned := cleanTags(*tags)
		meta.Tags = cleaned
		item.Tags = cleaned
	}
	meta.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	item.UpdatedAt = meta.UpdatedAt
	if s.dir != "" {
		if err := writeAtomicJSON(itemPath, item); err != nil {
			return nil, err
		}
	}
	s.items[id] = meta
	s.sortOrderLocked()
	if err := s.writeIndexLocked(); err != nil {
		return nil, err
	}
	return &meta, nil
}

// Delete removes an illustration and its private assets from disk.
func (s *Store) Delete(id string) error {
	if !model.IDRe.MatchString(id) {
		return model.NewHttpError(400, "Invalid illustration id")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.items[id]; !ok {
		return model.NewHttpError(404, "Illustration not found")
	}
	delete(s.items, id)
	s.order = slices.DeleteFunc(s.order, func(x string) bool { return x == id })
	if s.dir != "" {
		_ = os.Remove(filepath.Join(s.dir, "items", id+".json"))
		_ = os.RemoveAll(filepath.Join(s.dir, "assets", id))
	}
	return s.writeIndexLocked()
}

// AssetPath resolves a single-segment illustration asset path safely.
func (s *Store) AssetPath(id, file string) (string, bool) {
	if s.dir == "" || !model.IDRe.MatchString(id) || !reFileSafe.MatchString(file) {
		return "", false
	}
	p := filepath.Join(s.dir, "assets", id, file)
	if st, err := os.Stat(p); err != nil || st.IsDir() {
		return "", false
	}
	return p, true
}
