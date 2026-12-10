package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/rocketonthemoon/weft/internal/audit"
	"github.com/rocketonthemoon/weft/internal/components"
	"github.com/rocketonthemoon/weft/internal/designtokens"
	"github.com/rocketonthemoon/weft/internal/history"
	"github.com/rocketonthemoon/weft/internal/htmlimport"
	"github.com/rocketonthemoon/weft/internal/icons"
	"github.com/rocketonthemoon/weft/internal/model"
	"github.com/rocketonthemoon/weft/internal/renderer"
	"github.com/rocketonthemoon/weft/internal/rootcss"
	"github.com/rocketonthemoon/weft/internal/types"
)

const maxArtboardSize = 100_000

var (
	reNumericOrPx = regexp.MustCompile(`^\s*-?\d*\.?\d+(px)?\s*$`)
	reTrailingPx  = regexp.MustCompile(`px$`)
)

var artboardDefaults = types.StyleMap{
	"position":        "absolute",
	"left":            "0px",
	"top":             "0px",
	"width":           "390px",
	"height":          "844px",
	"backgroundColor": "#ffffff",
	"overflow":        "hidden",
}

var artboardDefaultOrder = []string{
	"position", "left", "top", "width", "height", "backgroundColor", "overflow",
}

// requireDocLocked returns a 409 when no project document is loaded (between a failed open and the next one,
// or while a desktop workspace is switching), instead of letting callers dereference a nil a.state.
func (a *Project) requireDocLocked() error {
	if a.state == nil {
		return model.NewHttpError(409, "No project is open")
	}
	return nil
}

func (a *Project) peekNodesLocked() map[string]*types.Layer {
	if n := a.History.PeekNodes(); n != nil {
		return n
	}
	if a.state != nil {
		return a.state.Nodes
	}
	return nil
}

func (a *Project) peekNodeLocked(id string) *types.Layer {
	if n := a.History.PeekNode(id); n != nil {
		return n
	}
	if a.state != nil {
		return a.state.Nodes[id]
	}
	return nil
}

func (a *Project) isPageLocked(id string) bool {
	return a.state != nil && slices.Contains(a.state.Pages, id)
}

func (a *Project) safeOrErrPageOfLocked(id string) string {
	pid, err := a.pageOfLocked(id)
	if err != nil {
		return ""
	}
	return pid
}

func (a *Project) pageNamedItemsLocked() []model.NamedItem {
	items := make([]model.NamedItem, 0, len(a.state.Pages))
	for _, pid := range a.state.Pages {
		if n := a.state.Nodes[pid]; n != nil {
			items = append(items, model.NamedItem{ID: n.ID, Name: n.Name})
		}
	}
	return items
}

func (a *Project) nonPageNamedItemsLocked() []model.NamedItem {
	items := make([]model.NamedItem, 0, len(a.state.Nodes))
	for id, n := range a.state.Nodes {
		if n != nil && !a.isPageLocked(id) {
			items = append(items, model.NamedItem{ID: n.ID, Name: n.Name})
		}
	}
	return items
}

func (a *Project) getPageLocked(id string) (*types.Layer, error) {
	if !a.isPageLocked(id) {
		hint := model.DidYouMean("page", id, a.pageNamedItemsLocked())
		notPage := ""
		if hint == "" && a.state != nil && a.state.Nodes[id] != nil {
			if p, err := a.pageOfLocked(id); err == nil {
				notPage = fmt.Sprintf(" (that's a layer, not a page; its page is %s)", p)
			}
		}
		return nil, model.NewHttpError(404, fmt.Sprintf(`Page "%s" not found%s`, id, hint+notPage))
	}
	return a.state.Nodes[id], nil
}

func (a *Project) getNodeLocked(id string) (*types.Layer, error) {
	if a.state == nil {
		return nil, model.NewHttpError(404, fmt.Sprintf(`Node "%s" not found`, id))
	}
	if n, ok := a.state.Nodes[id]; ok && n != nil {
		return n, nil
	}
	hint := model.DidYouMean("layer", id, a.nonPageNamedItemsLocked())
	suffix := hint
	if suffix == "" {
		suffix = " (it was deleted, or it belongs to another project)"
	}
	return nil, model.NewHttpError(404, fmt.Sprintf(`Node "%s" not found in the open project "%s"%s`, id, a.state.Name, suffix))
}

func (a *Project) pageOfLocked(id string) (string, error) {
	nodes := a.peekNodesLocked()
	n := nodes[id]
	if n == nil {
		var err error
		n, err = a.getNodeLocked(id)
		if err != nil {
			return "", err
		}
	}
	for n.ParentID != nil && *n.ParentID != "" {
		parent := nodes[*n.ParentID]
		if parent == nil {
			return "", model.NewHttpError(404, fmt.Sprintf(`Parent "%s" not found`, *n.ParentID))
		}
		n = parent
	}
	return n.ID, nil
}

func (a *Project) artboardOfLocked(id string) (string, error) {
	nodes := a.peekNodesLocked()
	n := nodes[id]
	if n == nil {
		var err error
		n, err = a.getNodeLocked(id)
		if err != nil {
			return "", err
		}
	}
	if a.isPageLocked(n.ID) {
		return "", model.NewHttpError(400, "A page is not inside an artboard")
	}
	for n.ParentID != nil && !a.isPageLocked(*n.ParentID) {
		parent := nodes[*n.ParentID]
		if parent == nil {
			return "", model.NewHttpError(404, fmt.Sprintf(`Parent "%s" not found`, *n.ParentID))
		}
		n = parent
	}
	return n.ID, nil
}

// ArtboardOf returns the containing top-level artboard ID for node id.
func (a *Project) ArtboardOf(id string) (string, error) {
	a.docMu.Lock()
	defer a.docMu.Unlock()
	return a.artboardOfLocked(id)
}

// PageOf returns the containing root page ID for node id.
func (a *Project) PageOf(id string) (string, error) {
	a.docMu.Lock()
	defer a.docMu.Unlock()
	return a.pageOfLocked(id)
}

// GetNode returns a cloned Layer by ID or a 404 HttpError with suggestions.
func (a *Project) GetNode(id string) (*types.Layer, error) {
	a.docMu.Lock()
	defer a.docMu.Unlock()
	n, err := a.getNodeLocked(id)
	if err != nil {
		return nil, err
	}
	return history.CloneLayer(n), nil
}

// IsPage reports whether id is a page in the open project.
func (a *Project) IsPage(id string) bool {
	a.docMu.Lock()
	defer a.docMu.Unlock()
	return a.isPageLocked(id)
}

func (a *Project) isAncestorLocked(ancestorID, id string) bool {
	nodes := a.peekNodesLocked()
	cur := nodes[id]
	for cur != nil {
		if cur.ID == ancestorID {
			return true
		}
		if cur.ParentID == nil || *cur.ParentID == "" {
			break
		}
		cur = nodes[*cur.ParentID]
	}
	return false
}

func (a *Project) nestErrorLocked(parent *types.Layer, childTag string, artboard bool) string {
	if parent == nil {
		return "its parent layer no longer exists"
	}
	_, childSVG := model.SVGTags[childTag]
	if a.isPageLocked(parent.ID) {
		if childSVG && childTag != "svg" {
			return fmt.Sprintf("<%s> must be inside an <svg> or <g>", childTag)
		}
		return ""
	}
	if artboard {
		return "Artboards stay at the top level of a page; move it to a page or move its layers instead"
	}
	if _, isVoid := model.VoidTags[parent.Tag]; isVoid {
		return fmt.Sprintf("<%s> can't contain child layers", parent.Tag)
	}
	if _, parentSVG := model.SVGTags[parent.Tag]; parentSVG {
		if !childSVG {
			return fmt.Sprintf("<%s> can't go inside <%s>; only SVG elements can", childTag, parent.Tag)
		}
		switch parent.Tag {
		case "svg", "g", "defs", "clipPath", "mask":
			return ""
		case "linearGradient", "radialGradient":
			if childTag != "stop" {
				return fmt.Sprintf("<%s> can only contain <stop> elements", parent.Tag)
			}
			return ""
		case "filter":
			if childTag != "feGaussianBlur" {
				return "<filter> currently only supports <feGaussianBlur> children"
			}
			return ""
		default:
			return fmt.Sprintf("<%s> can't contain child layers; use an <svg> or <g>", parent.Tag)
		}
	}
	if childSVG && childTag != "svg" {
		return fmt.Sprintf("<%s> must be inside an <svg> or <g>", childTag)
	}
	return ""
}

func (a *Project) assertCanNestLocked(parent *types.Layer, childTag string, artboard bool) error {
	if why := a.nestErrorLocked(parent, childTag, artboard); why != "" {
		return model.NewHttpError(400, why)
	}
	return nil
}

func (a *Project) insertChildLocked(parent *types.Layer, id string, index *int) {
	a.History.TouchNode(parent.ID)
	idx := len(parent.Children)
	if index != nil {
		idx = *index
		if idx < 0 {
			idx = 0
		}
		if idx > len(parent.Children) {
			idx = len(parent.Children)
		}
	}
	parent.Children = slices.Insert(parent.Children, idx, id)
	if parent.LinkedGroupID != "" && parent.ParentID != nil && a.isPageLocked(*parent.ParentID) {
		a.syncLinkedChildrenOrDeferLocked(a.state, parent.ID)
	}
}

func (a *Project) syncLinkedChildrenLocked(s *types.Doc, abID string) {
	rawNodes := a.peekNodesLocked()
	if s != a.state || rawNodes == nil {
		rawNodes = s.Nodes
	}
	ab := rawNodes[abID]
	if ab == nil || ab.LinkedGroupID == "" || ab.ParentID == nil || !slices.Contains(s.Pages, *ab.ParentID) {
		return
	}
	for _, sib := range a.Linked.Artboards(s, ab.LinkedGroupID, rawNodes) {
		if sib.ID != abID {
			if liveSib := s.Nodes[sib.ID]; liveSib != nil {
				a.History.TouchNode(sib.ID)
				liveSib.Children = slices.Clone(ab.Children)
			}
		}
	}
}

func (a *Project) syncLinkedChildrenOrDeferLocked(s *types.Doc, abID string) {
	if a.deferredLinkedParents != nil {
		a.deferredLinkedParents[abID] = struct{}{}
		return
	}
	a.syncLinkedChildrenLocked(s, abID)
}

func (a *Project) flushDeferredLinkedSyncLocked() {
	if len(a.deferredLinkedParents) == 0 {
		return
	}
	for pid := range a.deferredLinkedParents {
		a.syncLinkedChildrenLocked(a.state, pid)
	}
	clear(a.deferredLinkedParents)
}

func (a *Project) withDeferredLinkedSyncLocked(fn func() error) error {
	if a.deferredLinkedParents != nil {
		return fn()
	}
	pending := map[string]struct{}{}
	a.deferredLinkedParents = pending
	ok := false
	defer func() {
		a.deferredLinkedParents = nil
		if ok {
			for pid := range pending {
				a.syncLinkedChildrenLocked(a.state, pid)
			}
		}
	}()
	if err := fn(); err != nil {
		return err
	}
	ok = true
	return nil
}

func (a *Project) runBatchLocked(ctx context.Context, source string, fn func() error, meta *history.EditMeta) error {
	// History rolls back layers, not comments: put back any thread the batch re-pinned if it fails.
	type pin struct {
		nodeID string
		trail  []string
	}
	var pins map[string]pin
	if a.state != nil && len(a.state.Comments) > 0 {
		pins = make(map[string]pin, len(a.state.Comments))
		for _, c := range a.state.Comments {
			pins[c.ID] = pin{c.NodeID, slices.Clone(c.PinTrail)}
		}
	}
	err := a.History.Batch(ctx, source, func() error {
		return a.withDeferredLinkedSyncLocked(fn)
	}, meta)
	if err != nil && pins != nil && a.state != nil {
		for i := range a.state.Comments {
			c := &a.state.Comments[i]
			if p, ok := pins[c.ID]; ok {
				c.NodeID, c.PinTrail = p.nodeID, p.trail
			}
		}
	}
	return err
}

func (a *Project) linkedSourceLocked(parentID string) string {
	if parentID == "" {
		return parentID
	}
	nodes := a.peekNodesLocked()
	p := nodes[parentID]
	if p == nil || p.LinkedGroupID == "" || p.ParentID == nil || !a.isPageLocked(*p.ParentID) {
		return parentID
	}
	sibs := a.Linked.Artboards(a.state, p.LinkedGroupID, nodes)
	if len(sibs) > 0 && sibs[0].ID != "" {
		return sibs[0].ID
	}
	return parentID
}

func parsePxFloat(s string, fallback float64) float64 {
	if s == "" {
		return fallback
	}
	trimmed := strings.TrimSpace(s)
	trimmed = strings.TrimSuffix(trimmed, "px")
	v, err := strconv.ParseFloat(trimmed, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return fallback
	}
	return v
}

// ArtboardSize returns parsed pixel dimensions (defaulting to 1280x900 for non-px/auto artboards).
func (a *Project) ArtboardSize(id string) (width float64, height float64) {
	w, h, _, _ := a.ArtboardSizeFixed(id)
	return w, h
}

// ArtboardSizeFixed returns parsed pixel dimensions (defaulting to 1280x900 for non-px/auto artboards)
// and whether width and height are explicit positive pixel values.
func (a *Project) ArtboardSizeFixed(id string) (width float64, height float64, fixedW bool, fixedH bool) {
	a.docMu.Lock()
	defer a.docMu.Unlock()
	return a.artboardSizeFixedLocked(id)
}

func (a *Project) artboardSizeLocked(id string) (float64, float64) {
	w, h, _, _ := a.artboardSizeFixedLocked(id)
	return w, h
}

func (a *Project) artboardSizeFixedLocked(id string) (float64, float64, bool, bool) {
	n := a.peekNodeLocked(id)
	if n == nil && a.state != nil {
		n = a.state.Nodes[id]
	}
	if n == nil {
		return 1280, 900, false, false
	}
	wStr := n.Styles["width"]
	hStr := n.Styles["height"]
	w, errW := strconv.ParseFloat(strings.TrimSuffix(strings.TrimSpace(wStr), "px"), 64)
	h, errH := strconv.ParseFloat(strings.TrimSuffix(strings.TrimSpace(hStr), "px"), 64)
	outW, fixedW := 1280.0, false
	if reTrailingPx.MatchString(wStr) && errW == nil && w > 0 {
		outW, fixedW = w, true
	}
	outH, fixedH := 900.0, false
	if reTrailingPx.MatchString(hStr) && errH == nil && h > 0 {
		outH, fixedH = h, true
	}
	return outW, outH, fixedW, fixedH
}

func artboardRect(st types.StyleMap) (x, y, w, h float64) {
	return parsePxFloat(st["left"], 0), parsePxFloat(st["top"], 0), parsePxFloat(st["width"], 390), parsePxFloat(st["height"], 844)
}

func formatPxVal(v any, fallback string) string {
	switch x := v.(type) {
	case int:
		return fmt.Sprintf("%dpx", x)
	case float64:
		return fmt.Sprintf("%gpx", x)
	case string:
		if strings.TrimSpace(x) != "" {
			return x
		}
	}
	return fallback
}

func (a *Project) overlappingArtboardLocked(pageID string, board *types.Layer, ignoreID string) *types.Layer {
	nodes := a.peekNodesLocked()
	page := nodes[pageID]
	if page == nil {
		return nil
	}
	rx, ry, rw, rh := artboardRect(board.Styles)
	for _, cid := range page.Children {
		if cid == ignoreID || cid == board.ID {
			continue
		}
		o := nodes[cid]
		if o == nil {
			continue
		}
		ox, oy, ow, oh := artboardRect(o.Styles)
		if rx < ox+ow && ox < rx+rw && ry < oy+oh && oy < ry+rh {
			return o
		}
	}
	return nil
}

func (a *Project) artboardOverlapsLocked(pageID string, board *types.Layer, ignoreID string) bool {
	return a.overlappingArtboardLocked(pageID, board, ignoreID) != nil
}

func (a *Project) nextNonOverlappingPosLocked(pageID string, w, h any) (int, int) {
	px, py := a.nextArtboardPositionTupleLocked(pageID)
	wStr := formatPxVal(w, "390px")
	hStr := formatPxVal(h, "844px")
	nodes := a.peekNodesLocked()
	page := nodes[pageID]
	maxTries := 2
	if page != nil {
		maxTries += len(page.Children)
	}
	for i := 0; i < maxTries; i++ {
		probe := &types.Layer{Styles: types.StyleMap{
			"left":   fmt.Sprintf("%dpx", px),
			"top":    fmt.Sprintf("%dpx", py),
			"width":  wStr,
			"height": hStr,
		}}
		hit := a.overlappingArtboardLocked(pageID, probe, "")
		if hit == nil {
			break
		}
		ox, _, ow, _ := artboardRect(hit.Styles)
		nextX := int(math.Round(ox + ow + 80))
		if nextX <= px {
			nextX = px + int(math.Round(parsePxFloat(wStr, 390))) + 80
		}
		px = nextX
	}
	return px, py
}

func (a *Project) nextArtboardPositionTupleLocked(pageID string) (int, int) {
	if pageID == "" {
		pageID = a.state.RootID
	}
	nodes := a.peekNodesLocked()
	page := nodes[pageID]
	if page == nil || len(page.Children) == 0 {
		return 0, 0
	}
	top := math.Inf(1)
	right := math.Inf(-1)
	for _, id := range page.Children {
		n := nodes[id]
		if n == nil {
			continue
		}
		t := parsePxFloat(n.Styles["top"], 0)
		r := parsePxFloat(n.Styles["left"], 0) + parsePxFloat(n.Styles["width"], 390)
		if t < top {
			top = t
		}
		if r > right {
			right = r
		}
	}
	if math.IsInf(top, 1) {
		return 0, 0
	}
	return int(math.Round(right + 80)), int(math.Round(top))
}

// ---------------------------------------------------------------------------
// Pages CRUD
// ---------------------------------------------------------------------------

// CreatePage appends a new empty page and switches RootID to it.
func (a *Project) CreatePage(ctx context.Context, name, source string) (types.Layer, error) {
	if source == "" {
		source = "api"
	}
	a.docMu.Lock()
	defer a.docMu.Unlock()
	if err := a.requireDocLocked(); err != nil {
		return types.Layer{}, err
	}

	nextName := model.CleanName(name, fmt.Sprintf("Page %d", len(a.state.Pages)+1))
	tool := "New page"
	if source == "mcp" {
		tool = "create_page"
	}
	var created types.Layer
	err := a.History.Mutate(ctx, source, func(s *types.Doc) error {
		page := model.EmptyPage(nextName, "")
		a.History.TouchNode(page.ID)
		s.Nodes[page.ID] = &page
		s.Pages = append(slices.Clone(s.Pages), page.ID)
		s.RootID = page.ID
		created = page
		return nil
	}, &history.EditMeta{Tool: tool, Target: nextName})
	if err == nil {
		a.App.setAgentPage(ctx, a.id, created.ID)
	}
	return created, err
}

// SwitchPage sets state.RootID to page id without adding an undo entry.
func (a *Project) SwitchPage(ctx context.Context, id, source string) (types.Layer, error) {
	if source == "" {
		source = "api"
	}
	a.docMu.Lock()
	defer a.docMu.Unlock()
	layer, err := a.switchPageLocked(id, source)
	if err == nil {
		a.App.setAgentPage(ctx, a.id, id)
	}
	return layer, err
}

func (a *Project) switchPageLocked(id, source string) (types.Layer, error) {
	if err := a.requireDocLocked(); err != nil {
		return types.Layer{}, err
	}
	if _, err := a.getPageLocked(id); err != nil {
		return types.Layer{}, err
	}
	if a.state.RootID != id {
		baseVer := a.state.Version
		a.state.RootID = id
		a.Presence.SetUISelection(nil)
		a.publishSnapshotLocked()
		a.Projects.Persist(a.id, a.PublishedState, false)
		a.SSE.BroadcastPatch(source, a.state, []string{}, baseVer)
	}
	return *history.CloneLayer(a.state.Nodes[id]), nil
}

// UpdatePage renames or reorders a page.
func (a *Project) UpdatePage(ctx context.Context, id string, name *string, index *int, source string) (types.Layer, error) {
	if source == "" {
		source = "api"
	}
	a.docMu.Lock()
	defer a.docMu.Unlock()

	page, err := a.getPageLocked(id)
	if err != nil {
		return types.Layer{}, err
	}
	target := page.Name
	if name != nil {
		target = model.CleanName(*name, page.Name)
	}
	tool := "Update page"
	if source == "mcp" {
		tool = "update_page"
	}
	var updated types.Layer
	err = a.History.Mutate(ctx, source, func(s *types.Doc) error {
		p := s.Nodes[id]
		if name != nil {
			a.History.TouchNode(id)
			p.Name = model.CleanName(*name, p.Name)
		}
		if index != nil {
			filtered := make([]string, 0, len(s.Pages))
			for _, pid := range s.Pages {
				if pid != id {
					filtered = append(filtered, pid)
				}
			}
			pos := *index
			if pos < 0 {
				pos = 0
			}
			if pos > len(filtered) {
				pos = len(filtered)
			}
			s.Pages = slices.Insert(filtered, pos, id)
		}
		updated = *history.CloneLayer(p)
		return nil
	}, &history.EditMeta{Tool: tool, Target: target})
	return updated, err
}

// DeletePage removes a page (detaching any linked artboard siblings first) and switches RootID if needed.
func (a *Project) DeletePage(ctx context.Context, id, source string) (string, error) {
	if source == "" {
		source = "api"
	}
	a.docMu.Lock()
	defer a.docMu.Unlock()

	page, err := a.getPageLocked(id)
	if err != nil {
		return "", err
	}
	if len(a.state.Pages) <= 1 {
		return "", model.NewHttpError(400, "A project needs at least one page")
	}
	tool := "Delete page"
	if source == "mcp" {
		tool = "delete_page"
	}
	err = a.History.Mutate(ctx, source, func(s *types.Doc) error {
		a.flushDeferredLinkedSyncLocked()
		pageNode := s.Nodes[id]
		if pageNode != nil {
			for _, abID := range slices.Clone(pageNode.Children) {
				ab := s.Nodes[abID]
				if ab == nil || ab.LinkedGroupID == "" {
					continue
				}
				allSibs := a.Linked.Artboards(s, ab.LinkedGroupID, a.peekNodesLocked())
				var otherSiblings []*types.Layer
				for _, sib := range allSibs {
					if sib.ID != abID && (sib.ParentID == nil || *sib.ParentID != id) {
						otherSiblings = append(otherSiblings, sib)
					}
				}
				if len(otherSiblings) > 0 {
					a.History.TouchNode(id)
					pageNode.Children = slices.DeleteFunc(pageNode.Children, func(c string) bool { return c == abID })
					a.detachLinkedArtboardLocked(s, abID, id, otherSiblings, nil)
				}
			}
		}

		// Iterative walk (a deep tree can't blow the stack) with the comments indexed by layer once, instead
		// of scanning every comment for every deleted layer.
		commentsByNode := map[string][]int{}
		for i := range s.Comments {
			if nid := s.Comments[i].NodeID; nid != "" {
				commentsByNode[nid] = append(commentsByNode[nid], i)
			}
		}
		seen := map[string]bool{}
		stack := []string{id}
		for len(stack) > 0 {
			nid := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if seen[nid] {
				continue
			}
			seen[nid] = true
			cur := s.Nodes[nid]
			if cur == nil {
				continue
			}
			stack = append(stack, cur.Children...)
			for _, i := range commentsByNode[nid] {
				if s.Comments[i].LayerName == "" {
					s.Comments[i].LayerName = cur.Name
				}
				if s.Comments[i].PageID == "" {
					s.Comments[i].PageID = id
				}
			}
			a.History.TouchNode(nid)
			delete(s.Nodes, nid)
		}
		s.Pages = slices.DeleteFunc(s.Pages, func(p string) bool { return p == id })
		if s.RootID == id && len(s.Pages) > 0 {
			s.RootID = s.Pages[0]
		}
		a.Linked.Invalidate()
		return nil
	}, &history.EditMeta{Tool: tool, Target: page.Name})
	if err != nil {
		return "", err
	}
	return id, nil
}

// ---------------------------------------------------------------------------
// Nodes CRUD & Artboards
// ---------------------------------------------------------------------------

// CreateNodeInput defines fields for App.CreateNode.
type CreateNodeInput struct {
	ParentID   string
	Tag        string
	Name       string
	Text       string
	HasText    bool
	Styles     map[string]any
	StyleOrder []string
	Attrs      map[string]any
	AttrOrder  []string
	Classes    []string
	HasClass   bool
	Index      *int
}

// CreateNode validates, creates, and inserts a new layer (or artboard if parent is a page).
func (a *Project) CreateNode(ctx context.Context, input CreateNodeInput, source string, meta *history.EditMeta) (*types.Layer, error) {
	if source == "" {
		source = "api"
	}
	a.docMu.Lock()
	defer a.docMu.Unlock()
	return a.createNodeLocked(ctx, input, source, meta)
}

func (a *Project) createNodeLocked(ctx context.Context, input CreateNodeInput, source string, meta *history.EditMeta) (*types.Layer, error) {
	rawParentID := strings.TrimSpace(input.ParentID)
	if rawParentID == "" {
		rawParentID = a.App.resolveAgentPageLocked(ctx, a.id, a.state)
	}
	parentID := a.linkedSourceLocked(rawParentID)
	parent := a.peekNodeLocked(parentID)
	if parent == nil {
		var err error
		parent, err = a.getNodeLocked(parentID)
		if err != nil {
			return nil, err
		}
	}
	if pid, err := a.pageOfLocked(parent.ID); err == nil {
		a.App.pinAgentPageIfUnset(ctx, a.id, pid)
	}

	tag, err := model.CleanTag(input.Tag)
	if err != nil {
		return nil, err
	}
	if err := a.assertCanNestLocked(parent, tag, false); err != nil {
		return nil, err
	}

	styles, styleOrder, err := model.MergeStylesOrdered(nil, nil, input.Styles, input.StyleOrder)
	if err != nil {
		return nil, err
	}
	isTop := a.isPageLocked(parent.ID)
	if isTop {
		merged := maps.Clone(artboardDefaults)
		for k, v := range styles {
			merged[k] = v
		}
		styles = merged
		styleOrder = types.MergeKeyOrder(artboardDefaultOrder, styleOrder, styles)
	}
	attrs, attrOrder, err := model.MergeAttrsOrdered(nil, nil, input.Attrs, input.AttrOrder, tag)
	if err != nil {
		return nil, err
	}
	var classes []string
	if input.HasClass || input.Classes != nil {
		cleaned, err := model.CleanClassList(input.Classes)
		if err != nil {
			return nil, err
		}
		defined, err := a.DesignSystem.DefinedClasses(cleaned)
		if err != nil {
			return nil, err
		}
		classes = defined
	}

	nodeName := model.CleanName(input.Name, tag)
	text := model.CleanText(input.Text)
	if model.HoldsNoText(tag) {
		if strings.TrimSpace(text) != "" {
			return nil, model.NewHttpError(400, fmt.Sprintf("<%s> can't hold text", tag))
		}
		text = ""
	}

	if meta == nil {
		toolFallback := "Draw Rect"
		if isTop {
			toolFallback = "Draw Frame"
		} else if tag == "p" && input.HasText {
			toolFallback = "Create Text"
		}
		tool := toolFallback
		if source == "mcp" {
			tool = "create_node"
		}
		meta = &history.EditMeta{Tool: tool, Target: nodeName}
	}

	var created *types.Layer
	err = a.History.Mutate(ctx, source, func(s *types.Doc) error {
		id := model.NewID()
		pid := parent.ID
		groupID := parent.LinkedGroupID
		layer := &types.Layer{
			ID:            id,
			Name:          nodeName,
			Tag:           tag,
			ParentID:      &pid,
			Children:      []string{},
			Text:          text,
			Styles:        styles,
			StyleOrder:    styleOrder,
			Attrs:         attrs,
			AttrOrder:     attrOrder,
			LinkedGroupID: groupID,
		}
		if len(classes) > 0 {
			layer.Classes = classes
		}
		a.History.TouchNode(id)
		s.Nodes[id] = layer
		a.insertChildLocked(s.Nodes[parent.ID], id, input.Index)
		created = history.CloneLayer(layer)
		return nil
	}, meta)
	return created, err
}

// UpdateNodeOpts configures App.UpdateNode.
type UpdateNodeOpts struct {
	SkipOverrideTracking bool
	StyleOrder           []string
	AttrOrder            []string
	Meta                 *history.EditMeta
}

// UpdateNode applies partial layer updates (styles, attrs, classes, text, name, tag, reparenting, detachComponent).
func (a *Project) UpdateNode(ctx context.Context, id string, patch map[string]any, source string, opts *UpdateNodeOpts) (*types.Layer, error) {
	if source == "" {
		source = "api"
	}
	a.docMu.Lock()
	defer a.docMu.Unlock()
	return a.updateNodeLocked(ctx, id, patch, source, opts)
}

func asAnyMap(v any) map[string]any {
	if m, ok := v.(map[string]any); ok {
		return m
	}
	return nil
}

func asIntPtr(v any) (*int, bool) {
	switch x := v.(type) {
	case int:
		return &x, true
	case int64:
		n := int(x)
		return &n, true
	case float64:
		if math.IsNaN(x) || math.Mod(x, 1) != 0 {
			return nil, false
		}
		n := int(x)
		return &n, true
	default:
		return nil, false
	}
}

func (a *Project) updateNodeLocked(ctx context.Context, id string, patch map[string]any, source string, opts *UpdateNodeOpts) (*types.Layer, error) {
	node, err := a.getNodeLocked(id)
	if err != nil {
		return nil, err
	}

	if detach, _ := patch["detachComponent"].(bool); detach {
		meta := (*history.EditMeta)(nil)
		if opts != nil {
			meta = opts.Meta
		}
		if meta == nil {
			meta = &history.EditMeta{Tool: "detach_component", Target: node.Name, NodeIDs: []string{id}}
		}
		var out *types.Layer
		err := a.History.Mutate(ctx, source, func(s *types.Doc) error {
			target := s.Nodes[id]
			rootID := target.ComponentRootID
			if rootID == "" {
				rootID = target.ID
			}
			for nid, item := range a.peekNodesLocked() {
				if item.ID == rootID || item.ComponentRootID == rootID {
					live := s.Nodes[nid]
					if live != nil {
						a.History.TouchNode(nid)
						live.ComponentID = ""
						live.ComponentRootID = ""
						live.ComponentKey = ""
						live.ComponentOverrides = nil
					}
				}
			}
			out = history.CloneLayer(target)
			return nil
		}, meta)
		return out, err
	}

	var (
		hasName    bool
		nextName   string
		hasTag     bool
		nextTag    string
		hasText    bool
		nextText   string
		clearText  bool
		hasStyles      bool
		nextStyles     types.StyleMap
		nextStyleOrder []string
		hasAttrs       bool
		nextAttrs      types.StyleMap
		nextAttrOrder  []string
		hasClasses bool
		nextClass  []string
	)

	if rawName, ok := patch["name"]; ok {
		hasName = true
		s, _ := rawName.(string)
		nextName = model.CleanName(s, node.Name)
	}
	if rawTag, ok := patch["tag"]; ok {
		tagStr, _ := rawTag.(string)
		cleanedTag, err := model.CleanTag(tagStr)
		if err != nil {
			return nil, err
		}
		if len(node.Children) > 0 && cleanedTag != node.Tag {
			if _, isVoid := model.VoidTags[cleanedTag]; isVoid {
				return nil, model.NewHttpError(400, fmt.Sprintf("<%s> can't contain child layers; move or delete them first", cleanedTag))
			}
			_, toSVG := model.SVGTags[cleanedTag]
			_, wasSVG := model.SVGTags[node.Tag]
			if toSVG != wasSVG {
				return nil, model.NewHttpError(400, "Can't switch between HTML and SVG tags while the layer has children")
			}
		}
		hasTag = true
		nextTag = cleanedTag
	}
	finalTag := node.Tag
	if hasTag {
		finalTag = nextTag
	}
	if rawText, ok := patch["text"]; ok {
		txt, _ := rawText.(string)
		nextText = model.CleanText(txt)
		if model.HoldsNoText(finalTag) && strings.TrimSpace(nextText) != "" {
			return nil, model.NewHttpError(400, fmt.Sprintf("<%s> can't hold text", finalTag))
		}
		hasText = true
	}
	if hasTag && model.HoldsNoText(nextTag) && node.Text != "" {
		clearText = true
	}
	if rawStyles, ok := patch["styles"]; ok {
		replaceStyles, _ := patch["replaceStyles"].(bool)
		base := node.Styles
		var baseOrder []string
		if replaceStyles {
			base = nil
		} else {
			baseOrder = node.StyleOrder
		}
		var patchOrder []string
		if opts != nil {
			patchOrder = opts.StyleOrder
		}
		var err error
		nextStyles, nextStyleOrder, err = model.MergeStylesOrdered(base, baseOrder, asAnyMap(rawStyles), patchOrder)
		if err != nil {
			return nil, err
		}
		hasStyles = true
	}
	if rawAttrs, ok := patch["attrs"]; ok {
		var patchAttrOrder []string
		if opts != nil {
			patchAttrOrder = opts.AttrOrder
		}
		var err error
		nextAttrs, nextAttrOrder, err = model.MergeAttrsOrdered(node.Attrs, node.AttrOrder, asAnyMap(rawAttrs), patchAttrOrder, finalTag)
		if err != nil {
			return nil, err
		}
		hasAttrs = true
	}

	_, hasSetClasses := patch["classes"]
	_, hasAddClasses := patch["addClasses"]
	_, hasRmClasses := patch["removeClasses"]
	if hasSetClasses || hasAddClasses || hasRmClasses {
		hasClasses = true
		if hasSetClasses {
			cleaned, err := model.CleanClassList(patch["classes"])
			if err != nil {
				return nil, err
			}
			defined, err := a.DesignSystem.DefinedClasses(cleaned)
			if err != nil {
				return nil, err
			}
			nextClass = defined
		} else {
			nextClass = slices.Clone(node.Classes)
		}
		if hasRmClasses {
			rmList, err := model.CleanClassList(patch["removeClasses"])
			if err != nil {
				return nil, err
			}
			rmSet := map[string]bool{}
			for _, c := range rmList {
				rmSet[c] = true
			}
			nextClass = slices.DeleteFunc(nextClass, func(c string) bool { return rmSet[c] })
		}
		if hasAddClasses {
			rawAdd, err := model.CleanClassList(patch["addClasses"])
			if err != nil {
				return nil, err
			}
			addDef, err := a.DesignSystem.DefinedClasses(rawAdd)
			if err != nil {
				return nil, err
			}
			for _, c := range addDef {
				if !slices.Contains(nextClass, c) {
					nextClass = append(nextClass, c)
				}
			}
			nextClass, err = model.CleanClassList(nextClass)
			if err != nil {
				return nil, err
			}
		}
	}

	_, hasParentPatch := patch["parentId"]
	rawIndex, hasIndexPatch := patch["index"]
	moving := hasParentPatch || hasIndexPatch
	var targetParentStr string
	var moveIndex *int
	if hasIndexPatch {
		moveIndex, _ = asIntPtr(rawIndex)
	}
	if moving {
		if a.isPageLocked(id) {
			return nil, model.NewHttpError(400, "Pages are reordered with pages")
		}
		curParent := ""
		if node.ParentID != nil {
			curParent = *node.ParentID
		}
		rawTargetParent := curParent
		if hasParentPatch {
			if s, ok := patch["parentId"].(string); ok && s != "" {
				rawTargetParent = s
			}
		}
		targetParentStr = a.linkedSourceLocked(rawTargetParent)
		if targetParentStr == "" {
			targetParentStr = rawTargetParent
		}
		target := a.peekNodeLocked(targetParentStr)
		if target == nil {
			target, err = a.getNodeLocked(targetParentStr)
			if err != nil {
				return nil, err
			}
		}
		if a.isAncestorLocked(id, target.ID) {
			return nil, model.NewHttpError(400, "Cannot move a node inside itself")
		}
		if target.ID != curParent {
			allowArtboardNest, _ := patch["allowArtboardNest"].(bool)
			if err := a.assertCanNestLocked(target, finalTag, !allowArtboardNest && a.isPageLocked(curParent)); err != nil {
				return nil, err
			}
		}
	}
	if hasTag && nextTag != node.Tag {
		curParent := ""
		if node.ParentID != nil {
			curParent = *node.ParentID
		}
		if !(moving && targetParentStr != curParent) {
			pNode := a.peekNodeLocked(curParent)
			if pNode == nil && curParent != "" {
				pNode, err = a.getNodeLocked(curParent)
				if err != nil {
					return nil, err
				}
			}
			if err := a.assertCanNestLocked(pNode, nextTag, false); err != nil {
				return nil, err
			}
		}
	}

	uiTool := "Edit layer"
	switch {
	case moving:
		uiTool = "Move layer"
	case hasText && !hasStyles:
		uiTool = "Edit text"
	case hasName && !hasStyles:
		uiTool = "Rename"
	case hasStyles:
		uiTool = "Edit styles"
	case hasClasses:
		uiTool = "Edit classes"
	case hasTag:
		uiTool = "Change tag"
	}

	skipOverride := opts != nil && opts.SkipOverrideTracking
	var nextOverrides *types.ComponentOverrides
	hasOverrides := false
	if !skipOverride && node.ComponentID != "" && node.ComponentKey != "" {
		nextOverrides = components.TrackNodeOverrides(node, patch, nextStyles)
		if nextOverrides != nil {
			hasOverrides = true
		}
	}

	var meta *history.EditMeta
	if opts != nil && opts.Meta != nil {
		meta = opts.Meta
	} else if source != "mcp" {
		targetLabel := node.Name
		if hasName && nextName != "" {
			targetLabel = nextName
		}
		meta = &history.EditMeta{Tool: uiTool, Target: targetLabel, NodeIDs: []string{id}}
	}

	var out *types.Layer
	err = a.History.Mutate(ctx, source, func(s *types.Doc) error {
		a.History.TouchNode(id)
		n := s.Nodes[id]
		if hasName {
			n.Name = nextName
		}
		if hasTag {
			n.Tag = nextTag
		}
		if hasText {
			n.Text = nextText
		}
		if clearText {
			n.Text = ""
		}
		if hasStyles {
			n.Styles = nextStyles
			n.StyleOrder = nextStyleOrder
		}
		if hasAttrs {
			n.Attrs = nextAttrs
			n.AttrOrder = nextAttrOrder
		}
		if hasClasses {
			if len(nextClass) == 0 {
				n.Classes = nil
			} else {
				n.Classes = nextClass
			}
		}
		if hasOverrides {
			n.ComponentOverrides = nextOverrides
		}
		if moving {
			oldParentID := ""
			if n.ParentID != nil {
				oldParentID = *n.ParentID
			}
			if oldParent := s.Nodes[oldParentID]; oldParent != nil {
				a.History.TouchNode(oldParentID)
				oldParent.Children = slices.DeleteFunc(oldParent.Children, func(c string) bool { return c == id })
				if oldParent.LinkedGroupID != "" && oldParent.ParentID != nil && a.isPageLocked(*oldParent.ParentID) {
					a.syncLinkedChildrenOrDeferLocked(s, oldParent.ID)
				}
			}
			wasArtboard := a.isPageLocked(oldParentID)
			rawTarget := oldParentID
			if hasParentPatch {
				if ps, ok := patch["parentId"].(string); ok && ps != "" {
					rawTarget = ps
				}
			}
			destParent := a.linkedSourceLocked(rawTarget)
			if destParent == "" {
				destParent = rawTarget
			}
			n.ParentID = &destParent
			if destNode := a.peekNodeLocked(destParent); destNode != nil && destNode.LinkedGroupID != "" {
				n.LinkedGroupID = destNode.LinkedGroupID
			} else {
				n.LinkedGroupID = ""
			}
			if wasArtboard || a.isPageLocked(destParent) {
				a.Linked.Invalidate()
			}

			// If moved out of its component instance subtree, detach from that component instance.
			if n.ComponentRootID != "" && n.ComponentRootID != id {
				inside := false
				nodes := a.peekNodesLocked()
				for p := nodes[destParent]; p != nil; {
					if p.ID == n.ComponentRootID {
						inside = true
						break
					}
					if p.ParentID == nil || *p.ParentID == "" {
						break
					}
					p = nodes[*p.ParentID]
				}
				if !inside {
					root := n.ComponentRootID
					var detachFn func(nid string)
					detachFn = func(nid string) {
						x := s.Nodes[nid]
						if x == nil || x.ComponentRootID != root {
							return
						}
						a.History.TouchNode(nid)
						x.ComponentID = ""
						x.ComponentRootID = ""
						x.ComponentKey = ""
						x.ComponentOverrides = nil
						for _, c := range x.Children {
							detachFn(c)
						}
					}
					detachFn(id)
				}
			}

			styleMap := asAnyMap(patch["styles"])
			placed := styleMap != nil && (styleMap["left"] != nil || styleMap["top"] != nil)
			isNowArtboard := a.isPageLocked(destParent)
			var extraOrder []string
			if isNowArtboard && !wasArtboard && !placed {
				px, py := a.nextArtboardPositionTupleLocked(destParent)
				if n.Styles == nil {
					n.Styles = types.StyleMap{}
				}
				n.Styles["position"] = "absolute"
				n.Styles["left"] = fmt.Sprintf("%dpx", px)
				n.Styles["top"] = fmt.Sprintf("%dpx", py)
				extraOrder = append(extraOrder, "position", "left", "top")
			}
			if isNowArtboard && !wasArtboard && !placed && len(n.Children) == 0 && len(n.Classes) == 0 {
				if n.Styles == nil {
					n.Styles = types.StyleMap{}
				}
				if _, hasBG := n.Styles["background"]; !hasBG {
					if _, hasBGC := n.Styles["backgroundColor"]; !hasBGC {
						if _, hasBGI := n.Styles["backgroundImage"]; !hasBGI {
							n.Styles["backgroundColor"] = artboardDefaults["backgroundColor"]
							extraOrder = append(extraOrder, "backgroundColor")
						}
					}
				}
				_, hasOV := n.Styles["overflow"]
				_, hasOVX := n.Styles["overflowX"]
				_, hasOVY := n.Styles["overflowY"]
				if !hasOV && !hasOVX && !hasOVY {
					n.Styles["overflow"] = artboardDefaults["overflow"]
					extraOrder = append(extraOrder, "overflow")
				}
			}
			a.insertChildLocked(s.Nodes[destParent], id, moveIndex)
			if isNowArtboard && n.Styles["position"] != "absolute" {
				if n.Styles == nil {
					n.Styles = types.StyleMap{}
				}
				n.Styles["position"] = "absolute"
				n.Styles["left"] = "0px"
				n.Styles["top"] = "0px"
				extraOrder = append(extraOrder, "position", "left", "top")
			}
			if len(extraOrder) > 0 {
				n.StyleOrder = types.MergeKeyOrder(n.StyleOrder, extraOrder, n.Styles)
			}
		}
		out = history.CloneLayer(n)
		return nil
	}, meta)
	return out, err
}

func (a *Project) documentOrderLocked() []*types.Layer {
	out := make([]*types.Layer, 0, len(a.state.Nodes))
	var walk func(id string)
	walk = func(id string) {
		n := a.state.Nodes[id]
		if n == nil {
			return
		}
		out = append(out, n)
		for _, c := range n.Children {
			walk(c)
		}
	}
	for _, pid := range a.state.Pages {
		walk(pid)
	}
	return out
}

// UpdateNodesMatchingOpts configures bulk layer filtering and updating.
type UpdateNodesMatchingOpts struct {
	ArtboardIDs   []string       `json:"artboardIds,omitempty"`
	PageID        string         `json:"pageId,omitempty"`
	Query         string         `json:"query,omitempty"`
	Tag           string         `json:"tag,omitempty"`
	HasClass      string         `json:"hasClass,omitempty"`
	Classes       []string       `json:"classes,omitempty"`
	HasClasses    bool           `json:"-"`
	AddClasses    []string       `json:"addClasses,omitempty"`
	RemoveClasses []string       `json:"removeClasses,omitempty"`
	Styles        map[string]any `json:"styles,omitempty"`
	StyleOrder    []string       `json:"-"`
	ReplaceStyles bool           `json:"replaceStyles,omitempty"`
	Attrs         map[string]any `json:"attrs,omitempty"`
	AttrOrder     []string       `json:"-"`
}

// UpdateNodesMatchingResult summarizes bulk update results.
type UpdateNodesMatchingResult struct {
	Matched int      `json:"matched"`
	Updated int      `json:"updated"`
	NodeIDs []string `json:"nodeIds"`
}

// UpdateNodesMatching filters matching non-page nodes and updates them in one undo batch.
func (a *Project) UpdateNodesMatching(ctx context.Context, opts UpdateNodesMatchingOpts, source string) (UpdateNodesMatchingResult, error) {
	if source == "" {
		source = "mcp"
	}
	a.docMu.Lock()
	defer a.docMu.Unlock()

	var filterArtboards map[string]bool
	if len(opts.ArtboardIDs) > 0 {
		filterArtboards = make(map[string]bool, len(opts.ArtboardIDs))
		for _, aid := range opts.ArtboardIDs {
			n, err := a.getNodeLocked(aid)
			if err != nil {
				return UpdateNodesMatchingResult{}, err
			}
			filterArtboards[n.ID] = true
		}
	}
	if opts.PageID != "" {
		if _, err := a.getPageLocked(opts.PageID); err != nil {
			return UpdateNodesMatchingResult{}, err
		}
	}
	qTrim := strings.TrimSpace(opts.Query)
	if len(filterArtboards) == 0 && opts.PageID == "" && qTrim == "" && opts.Tag == "" && opts.HasClass == "" {
		return UpdateNodesMatchingResult{}, model.NewHttpError(400, "Provide at least one filter (artboardIds, pageId, query, tag, or hasClass)")
	}
	var tagFilter string
	if opts.Tag != "" {
		cleaned, err := model.CleanTag(opts.Tag)
		if err != nil {
			return UpdateNodesMatchingResult{}, err
		}
		tagFilter = cleaned
	}
	var classFilter string
	if opts.HasClass != "" {
		cl, err := model.CleanClassList([]string{strings.TrimPrefix(opts.HasClass, ".")})
		if err != nil {
			return UpdateNodesMatchingResult{}, err
		}
		if len(cl) > 0 {
			classFilter = cl[0]
		}
	}
	q := strings.ToLower(qTrim)

	hasPatch := opts.HasClasses || opts.Classes != nil || len(opts.AddClasses) > 0 || len(opts.RemoveClasses) > 0 || opts.Styles != nil || opts.Attrs != nil
	if !hasPatch {
		return UpdateNodesMatchingResult{}, model.NewHttpError(400, "Provide at least one change (classes, addClasses, removeClasses, styles, or attrs)")
	}

	patch := map[string]any{}
	if opts.HasClasses || opts.Classes != nil {
		patch["classes"] = opts.Classes
	}
	if len(opts.AddClasses) > 0 {
		patch["addClasses"] = opts.AddClasses
	}
	if len(opts.RemoveClasses) > 0 {
		patch["removeClasses"] = opts.RemoveClasses
	}
	if opts.Styles != nil {
		patch["styles"] = opts.Styles
	}
	if opts.ReplaceStyles {
		patch["replaceStyles"] = true
	}
	if opts.Attrs != nil {
		patch["attrs"] = opts.Attrs
	}

	var matched []string
	for _, n := range a.documentOrderLocked() {
		if a.isPageLocked(n.ID) {
			continue
		}
		if opts.PageID != "" {
			if p, err := a.pageOfLocked(n.ID); err != nil || p != opts.PageID {
				continue
			}
		}
		if len(filterArtboards) > 0 {
			ab, err := a.artboardOfLocked(n.ID)
			if err != nil || !filterArtboards[ab] {
				continue
			}
		}
		if tagFilter != "" && n.Tag != tagFilter {
			continue
		}
		if classFilter != "" && !slices.Contains(n.Classes, classFilter) {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(n.Name), q) && !strings.Contains(strings.ToLower(n.Text), q) && n.ID != opts.Query {
			continue
		}
		matched = append(matched, n.ID)
	}
	if len(matched) == 0 {
		return UpdateNodesMatchingResult{Matched: 0, Updated: 0, NodeIDs: []string{}}, nil
	}

	targetName := fmt.Sprintf("%d layers", len(matched))
	if len(matched) == 1 {
		if n := a.state.Nodes[matched[0]]; n != nil {
			targetName = n.Name
		}
	}
	tool := "Batch edit"
	if source == "mcp" {
		tool = "update_nodes_matching"
	}
	var updOpts *UpdateNodeOpts
	if len(opts.StyleOrder) > 0 || len(opts.AttrOrder) > 0 {
		updOpts = &UpdateNodeOpts{StyleOrder: opts.StyleOrder, AttrOrder: opts.AttrOrder}
	}
	err := a.runBatchLocked(ctx, source, func() error {
		for _, id := range matched {
			if _, err := a.updateNodeLocked(ctx, id, patch, source, updOpts); err != nil {
				return err
			}
		}
		return nil
	}, &history.EditMeta{Tool: tool, Target: targetName, NodeIDs: matched})
	if err != nil {
		return UpdateNodesMatchingResult{}, err
	}
	return UpdateNodesMatchingResult{
		Matched: len(matched),
		Updated: len(matched),
		NodeIDs: matched,
	}, nil
}

func (a *Project) detachLinkedArtboardLocked(s *types.Doc, id, pid string, siblings []*types.Layer, removed *[]string) {
	target := s.Nodes[id]
	if target == nil {
		return
	}
	groupID := target.LinkedGroupID
	nextCanonical := siblings[0]
	for _, cid := range target.Children {
		if child := s.Nodes[cid]; child != nil && child.ParentID != nil && *child.ParentID == id {
			a.History.TouchNode(cid)
			newPID := nextCanonical.ID
			child.ParentID = &newPID
		}
	}
	for i := range s.Comments {
		if s.Comments[i].NodeID == id {
			if s.Comments[i].LayerName == "" {
				s.Comments[i].LayerName = target.Name
			}
			if s.Comments[i].PageID == "" {
				s.Comments[i].PageID = pid
			}
		}
	}
	if removed != nil {
		*removed = append(*removed, id)
	}
	a.History.TouchNode(id)
	delete(s.Nodes, id)
	a.Linked.Invalidate()

	remaining := a.Linked.Artboards(s, groupID, nil)
	if len(remaining) == 1 {
		seen := map[string]bool{}
		var clearGroup func(nid string)
		clearGroup = func(nid string) {
			if seen[nid] {
				return
			}
			seen[nid] = true
			cur := s.Nodes[nid]
			if cur == nil {
				return
			}
			a.History.TouchNode(nid)
			cur.LinkedGroupID = ""
			for _, c := range cur.Children {
				clearGroup(c)
			}
		}
		clearGroup(remaining[0].ID)
		a.Linked.Invalidate()
	}
}

// DeleteNode deletes node id (and its subtree, unless detaching a linked artboard).
func (a *Project) DeleteNode(ctx context.Context, id, source string) ([]string, error) {
	if source == "" {
		source = "api"
	}
	a.docMu.Lock()
	defer a.docMu.Unlock()
	return a.deleteNodeLocked(ctx, id, source)
}

func (a *Project) deleteNodeLocked(ctx context.Context, id, source string) ([]string, error) {
	if a.isPageLocked(id) {
		return nil, model.NewHttpError(400, "Use pages({ action: \"delete\" }) to remove a page")
	}
	node, err := a.getNodeLocked(id)
	if err != nil {
		return nil, err
	}
	parentID := ""
	if node.ParentID != nil {
		parentID = *node.ParentID
	}

	var meta *history.EditMeta
	if source != "mcp" {
		meta = &history.EditMeta{Tool: "Delete", Target: node.Name, NodeIDs: []string{id}}
	}

	var removed []string
	err = a.History.Mutate(ctx, source, func(s *types.Doc) error {
		pid, err := a.pageOfLocked(id)
		if err != nil {
			return err
		}
		target := s.Nodes[id]
		var siblings []*types.Layer
		if target != nil && target.LinkedGroupID != "" && slices.Contains(s.Pages, parentID) {
			for _, sib := range a.Linked.Artboards(s, target.LinkedGroupID, a.peekNodesLocked()) {
				if sib.ID != id {
					siblings = append(siblings, sib)
				}
			}
		}
		if pNode := s.Nodes[parentID]; pNode != nil {
			a.History.TouchNode(parentID)
			pNode.Children = slices.DeleteFunc(pNode.Children, func(c string) bool { return c == id })
			a.syncLinkedChildrenOrDeferLocked(s, parentID)
		}
		if slices.Contains(s.Pages, parentID) {
			a.Linked.Invalidate()
		}
		if len(siblings) > 0 {
			a.flushDeferredLinkedSyncLocked()
			a.detachLinkedArtboardLocked(s, id, pid, siblings, &removed)
			return nil
		}
		seen := map[string]bool{}
		var drop func(nid string)
		drop = func(nid string) {
			if seen[nid] {
				return
			}
			seen[nid] = true
			cur := s.Nodes[nid]
			if cur == nil {
				return
			}
			for _, c := range cur.Children {
				drop(c)
			}
			for i := range s.Comments {
				if s.Comments[i].NodeID == nid {
					if s.Comments[i].LayerName == "" {
						s.Comments[i].LayerName = cur.Name
					}
					if s.Comments[i].PageID == "" {
						s.Comments[i].PageID = pid
					}
				}
			}
			removed = append(removed, nid)
			a.History.TouchNode(nid)
			delete(s.Nodes, nid)
		}
		drop(id)
		if source == "mcp" {
			repinCommentsToParent(s, removed, parentID)
		}
		return nil
	}, meta)
	return removed, err
}

// DuplicateNode clones a layer (or creates an independent artboard copy if parent is a page).
func (a *Project) DuplicateNode(ctx context.Context, id, source string) (*types.Layer, error) {
	if source == "" {
		source = "api"
	}
	a.docMu.Lock()
	defer a.docMu.Unlock()
	return a.duplicateNodeLocked(ctx, id, source, nil)
}

func (a *Project) duplicateNodeLocked(ctx context.Context, id, source string, meta *history.EditMeta) (*types.Layer, error) {
	if a.isPageLocked(id) {
		return nil, model.NewHttpError(400, "Pages cannot be duplicated")
	}
	node, err := a.getNodeLocked(id)
	if err != nil {
		return nil, err
	}
	parentID := ""
	if node.ParentID != nil {
		parentID = *node.ParentID
	}

	if meta == nil && source != "mcp" {
		meta = &history.EditMeta{Tool: "Duplicate", Target: node.Name}
	}

	var dupOut *types.Layer
	err = a.History.Mutate(ctx, source, func(s *types.Doc) error {
		newRootOf := map[string]string{}
		stripLinked := a.isPageLocked(parentID)

		var copySubtree func(srcID, destParentID string) string
		copySubtree = func(srcID, destParentID string) string {
			src := s.Nodes[srcID]
			nid := model.NewID()
			cloned := history.CloneLayer(src)
			cloned.ID = nid
			cloned.ParentID = &destParentID
			cloned.Children = []string{}
			if stripLinked {
				cloned.LinkedGroupID = ""
			}
			if src.ComponentID != "" && src.ComponentRootID == "" {
				newRootOf[srcID] = nid
			}
			if cloned.ComponentRootID != "" {
				if mapped, ok := newRootOf[cloned.ComponentRootID]; ok {
					cloned.ComponentRootID = mapped
				} else {
					cloned.ComponentID = ""
					cloned.ComponentKey = ""
					cloned.ComponentRootID = ""
					cloned.ComponentOverrides = nil
				}
			}
			a.History.TouchNode(nid)
			s.Nodes[nid] = cloned
			children := make([]string, 0, len(src.Children))
			for _, c := range src.Children {
				if s.Nodes[c] != nil {
					children = append(children, copySubtree(c, nid))
				}
			}
			s.Nodes[nid].Children = children
			return nid
		}

		nid := copySubtree(id, parentID)
		dup := s.Nodes[nid]
		dup.Name = node.Name + " copy"
		if dup.Styles["position"] == "absolute" {
			top := a.isPageLocked(parentID)
			dx := 16.0
			if top {
				dx = parsePxFloat(dup.Styles["width"], 0) + 80
			}
			dup.Styles["left"] = fmt.Sprintf("%gpx", parsePxFloat(dup.Styles["left"], 0)+dx)
			if !top {
				dup.Styles["top"] = fmt.Sprintf("%gpx", parsePxFloat(dup.Styles["top"], 0)+16)
			} else if a.artboardOverlapsLocked(parentID, dup, id) {
				px, py := a.nextArtboardPositionTupleLocked(parentID)
				dup.Styles["left"] = fmt.Sprintf("%dpx", px)
				dup.Styles["top"] = fmt.Sprintf("%dpx", py)
			}
		}
		parentNode := s.Nodes[parentID]
		idx := slices.Index(parentNode.Children, id) + 1
		a.insertChildLocked(parentNode, nid, &idx)
		dupOut = history.CloneLayer(dup)
		return nil
	}, meta)
	return dupOut, err
}

func checkArtboardSize(label string, v any) error {
	if v == nil {
		return nil
	}
	var px *float64
	switch x := v.(type) {
	case int:
		f := float64(x)
		px = &f
	case float64:
		px = &x
	case string:
		if reNumericOrPx.MatchString(x) {
			f, err := strconv.ParseFloat(strings.TrimSuffix(strings.TrimSpace(x), "px"), 64)
			if err == nil {
				px = &f
			}
		}
	}
	if px != nil && !(*px > 0 && *px <= maxArtboardSize) {
		raw, _ := json.Marshal(v)
		return model.NewHttpError(400, fmt.Sprintf("Artboard %s must be between 1 and %dpx (got %s)", label, maxArtboardSize, string(raw)))
	}
	return nil
}

// CreateArtboardOpts configures App.CreateArtboard.
type CreateArtboardOpts struct {
	Name          string         `json:"name,omitempty"`
	Width         any            `json:"width,omitempty"`
	Height        any            `json:"height,omitempty"`
	X             *float64       `json:"x,omitempty"`
	Y             *float64       `json:"y,omitempty"`
	Styles        map[string]any `json:"styles,omitempty"`
	StyleOrder    []string       `json:"-"`
	PageID        string         `json:"pageId,omitempty"`
	LinkedTo      string         `json:"linkedTo,omitempty"`
	PreviewWidths []int          `json:"previewWidths,omitempty"`
}

// CreateArtboard creates a new artboard (or linked sibling artboard) on the active/specified page.
func (a *Project) CreateArtboard(ctx context.Context, opts CreateArtboardOpts, source string) (*types.Layer, error) {
	created, _, err := a.CreateArtboardWithWarnings(ctx, opts, source)
	return created, err
}

// CreateArtboardWithWarnings creates an artboard on the resolved/pinned page and prevents silent overlaps.
func (a *Project) CreateArtboardWithWarnings(ctx context.Context, opts CreateArtboardOpts, source string) (*types.Layer, []string, error) {
	if source == "" {
		source = "mcp"
	}
	a.docMu.Lock()
	defer a.docMu.Unlock()

	w := opts.Width
	if w == nil {
		w = 390
	}
	h := opts.Height
	if h == nil {
		h = 844
	}
	if err := checkArtboardSize("width", w); err != nil {
		return nil, nil, err
	}
	if err := checkArtboardSize("height", h); err != nil {
		return nil, nil, err
	}

	pageID := strings.TrimSpace(opts.PageID)
	if pageID != "" {
		p, err := a.getPageLocked(pageID)
		if err != nil {
			return nil, nil, err
		}
		pageID = p.ID
		a.App.setAgentPage(ctx, a.id, pageID)
	} else {
		pageID = a.App.resolveAgentPageLocked(ctx, a.id, a.state)
	}

	var warnings []string
	px, py := a.nextNonOverlappingPosLocked(pageID, w, h)
	leftVal := any(px)
	if opts.X != nil {
		leftVal = *opts.X
	}
	topVal := any(py)
	if opts.Y != nil {
		topVal = *opts.Y
	}
	probe := &types.Layer{Styles: types.StyleMap{
		"left":   formatPxVal(leftVal, "0px"),
		"top":    formatPxVal(topVal, "0px"),
		"width":  formatPxVal(w, "390px"),
		"height": formatPxVal(h, "844px"),
	}}
	if hit := a.overlappingArtboardLocked(pageID, probe, ""); hit != nil {
		warnings = append(warnings, fmt.Sprintf(
			"Requested position (%s, %s) overlapped existing artboard %q (%s); placed at (%d, %d) instead.",
			formatPxVal(leftVal, "0px"), formatPxVal(topVal, "0px"), hit.Name, hit.ID, px, py,
		))
		leftVal = px
		topVal = py
	}

	var cleanPreviewWidths []int
	for _, pw := range opts.PreviewWidths {
		if pw > 0 && pw <= maxArtboardSize {
			cleanPreviewWidths = append(cleanPreviewWidths, pw)
		}
	}

	name := opts.Name
	if name == "" {
		name = "Frame"
	}
	targetName := model.CleanName(name, "Frame")
	tool := "Draw Frame"
	if source == "mcp" {
		tool = "create_artboard"
	}

	mergedStyles := map[string]any{}
	var mergedOrder []string
	for _, k := range types.OrderedAnyKeys(opts.Styles, opts.StyleOrder) {
		mergedStyles[k] = opts.Styles[k]
		mergedOrder = append(mergedOrder, k)
	}
	for _, k := range []string{"width", "height", "left", "top"} {
		if _, seen := mergedStyles[k]; !seen {
			mergedOrder = append(mergedOrder, k)
		}
	}
	mergedStyles["width"] = w
	mergedStyles["height"] = h
	mergedStyles["left"] = leftVal
	mergedStyles["top"] = topVal

	var created *types.Layer
	err := a.runBatchLocked(ctx, source, func() error {
		ab, err := a.createNodeLocked(ctx, CreateNodeInput{
			ParentID:   pageID,
			Tag:        "div",
			Name:       name,
			Styles:     mergedStyles,
			StyleOrder: mergedOrder,
		}, source, nil)
		if err != nil {
			return err
		}
		liveAb := a.state.Nodes[ab.ID]
		if opts.LinkedTo != "" {
			srcNode, err := a.getNodeLocked(opts.LinkedTo)
			if err != nil {
				return err
			}
			if !a.isPageLocked(srcNode.ID) && srcNode.ParentID != nil && slices.Contains(a.state.Pages, *srcNode.ParentID) {
				groupID := srcNode.LinkedGroupID
				if groupID == "" {
					groupID = model.NewID()
				}
				a.History.TouchNode(srcNode.ID)
				srcNode.LinkedGroupID = groupID
				seen := map[string]bool{}
				var stamp func(nid string)
				stamp = func(nid string) {
					if seen[nid] {
						return
					}
					seen[nid] = true
					n := a.state.Nodes[nid]
					if n == nil {
						return
					}
					if nid != srcNode.ID {
						a.History.TouchNode(nid)
						n.LinkedGroupID = groupID
					}
					for _, c := range n.Children {
						stamp(c)
					}
				}
				stamp(srcNode.ID)
				liveAb.LinkedGroupID = groupID
				liveAb.Children = slices.Clone(srcNode.Children)
				a.Linked.Invalidate()
			}
		}
		if len(cleanPreviewWidths) > 0 {
			liveAb.PreviewWidths = cleanPreviewWidths
		}
		created = history.CloneLayer(liveAb)
		return nil
	}, &history.EditMeta{Tool: tool, Target: targetName, Artboard: targetName})
	return created, warnings, err
}

// ---------------------------------------------------------------------------
// HTML Import & Tree Outline
// ---------------------------------------------------------------------------

type artboardRowCursor struct {
	count int
	top   float64
	right float64
}

func (a *Project) artboardRowCursorLocked(pageID string) *artboardRowCursor {
	nodes := a.peekNodesLocked()
	page := nodes[pageID]
	if page == nil || len(page.Children) == 0 {
		return &artboardRowCursor{}
	}
	top := math.Inf(1)
	right := math.Inf(-1)
	for _, id := range page.Children {
		n := nodes[id]
		if n == nil {
			continue
		}
		t := parsePxFloat(n.Styles["top"], 0)
		r := parsePxFloat(n.Styles["left"], 0) + parsePxFloat(n.Styles["width"], 390)
		if t < top {
			top = t
		}
		if r > right {
			right = r
		}
	}
	return &artboardRowCursor{count: len(page.Children), top: top, right: right}
}

func advanceRowCursor(cur *artboardRowCursor, st types.StyleMap) {
	t := parsePxFloat(st["top"], 0)
	r := parsePxFloat(st["left"], 0) + parsePxFloat(st["width"], 390)
	if cur.count == 0 || t < cur.top {
		cur.top = t
	}
	if cur.count == 0 || r > cur.right {
		cur.right = r
	}
	cur.count++
}

func specTag(spec types.LayerSpec) string {
	tag, err := model.CleanTag(spec.Tag)
	if err != nil {
		return "div"
	}
	return tag
}

func (a *Project) addSubtreeLocked(
	spec types.LayerSpec,
	parentID string,
	index *int,
	warnings *[]string,
	defined map[string]bool,
	abCursor *artboardRowCursor,
) (string, error) {
	if spec.Component != "" {
		if comp, ok := a.state.Components[spec.Component]; ok {
			overrides := components.ExtractComponentOverridesFromSpec(spec)
			rootName := ""
			if spec.Name != "" && spec.Name != "Frame" {
				rootName = spec.Name
			}
			rootID, _ := a.Components.InstantiateIntoState(comp, parentID, index, overrides, rootName, warnings)
			if abCursor != nil && a.isPageLocked(parentID) {
				if rootNode := a.state.Nodes[rootID]; rootNode != nil {
					advanceRowCursor(abCursor, rootNode.Styles)
				}
			}
			return rootID, nil
		}
		*warnings = append(*warnings, fmt.Sprintf(`Component "%s" is not registered; built as a regular layer`, spec.Component))
	}

	parent, err := a.getNodeLocked(parentID)
	if err != nil {
		return "", err
	}
	label := model.CleanName(spec.Name, spec.Tag)
	tag, err := model.CleanTag(spec.Tag)
	if err != nil {
		*warnings = append(*warnings, fmt.Sprintf("%s: %s; using div", label, err.Error()))
		tag = "div"
	}

	styles, styleOrder := model.LenientMergeOrdered(model.MergeStyles, spec.Styles, spec.StyleOrder, warnings, label)
	isTopArtboard := a.isPageLocked(parent.ID)
	if isTopArtboard {
		var px, py int
		if abCursor != nil {
			if abCursor.count > 0 {
				px = int(math.Round(abCursor.right + 80))
				py = int(math.Round(abCursor.top))
			}
		} else {
			px, py = a.nextArtboardPositionTupleLocked(parent.ID)
		}
		merged := types.StyleMap{
			"left":            fmt.Sprintf("%dpx", px),
			"top":             fmt.Sprintf("%dpx", py),
			"width":           "390px",
			"height":          "fit-content",
			"backgroundColor": "#ffffff",
			"overflow":        "hidden",
		}
		for k, v := range styles {
			merged[k] = v
		}
		merged["position"] = "absolute"
		if hit := a.overlappingArtboardLocked(parent.ID, &types.Layer{Styles: merged}, ""); hit != nil {
			nx, ny := a.nextNonOverlappingPosLocked(parent.ID, merged["width"], merged["height"])
			*warnings = append(*warnings, fmt.Sprintf(
				"%s: position (%s, %s) overlapped existing artboard %q (%s); placed at (%d, %d) instead.",
				label, merged["left"], merged["top"], hit.Name, hit.ID, nx, ny,
			))
			merged["left"] = fmt.Sprintf("%dpx", nx)
			merged["top"] = fmt.Sprintf("%dpx", ny)
		}
		styles = merged
		defOrder := []string{"left", "top", "width", "height", "backgroundColor", "overflow"}
		styleOrder = types.MergeKeyOrder(defOrder, append(slices.Clone(styleOrder), "position"), styles)
	}

	attrs, attrOrder := model.LenientMergeOrdered(func(b types.StyleMap, p map[string]any) (types.StyleMap, error) {
		return model.MergeAttrs(b, p, tag)
	}, spec.Attrs, spec.AttrOrder, warnings, label)

	id := model.NewID()
	noText := model.HoldsNoText(tag)
	text := model.CleanText(spec.Text)
	if noText && strings.TrimSpace(text) != "" {
		previewText := text
		if len(previewText) > 40 {
			previewText = previewText[:37] + "…"
		}
		*warnings = append(*warnings, fmt.Sprintf(`%s: <%s> can't hold text; dropped "%s"`, label, tag, previewText))
		text = ""
	}
	if noText {
		text = ""
	}

	pid := parent.ID
	node := &types.Layer{
		ID:            id,
		Name:          label,
		Tag:           tag,
		ParentID:      &pid,
		Children:      []string{},
		Text:          text,
		Styles:        styles,
		StyleOrder:    styleOrder,
		Attrs:         attrs,
		AttrOrder:     attrOrder,
		LinkedGroupID: parent.LinkedGroupID,
	}
	if spec.Slot != "" && model.SlotNameRe.MatchString(spec.Slot) {
		node.Slot = spec.Slot
	}

	var classes []string
	for _, c := range spec.Classes {
		combined := append(slices.Clone(classes), c)
		cleaned, err := model.CleanClassList(combined)
		if err != nil {
			*warnings = append(*warnings, fmt.Sprintf("%s: %s", label, err.Error()))
		} else {
			classes = cleaned
		}
	}
	if defined == nil {
		defined = map[string]bool{}
		for _, c := range rootcss.DefinedClasses(&a.state.RootCss) {
			defined[c] = true
		}
	}
	var missing []string
	var kept []string
	for _, c := range classes {
		if !defined[c] {
			missing = append(missing, c)
		} else {
			kept = append(kept, c)
		}
	}
	if len(missing) > 0 {
		dotted := make([]string, len(missing))
		for i, c := range missing {
			dotted[i] = "." + c
		}
		verb, pron := "aren't", "them"
		if len(missing) == 1 {
			verb, pron = "isn't", "it"
		}
		*warnings = append(*warnings, fmt.Sprintf("%s: %s %s in the root CSS; add %s with root_css first. Dropped", label, strings.Join(dotted, ", "), verb, pron))
	}
	if len(kept) > 0 {
		node.Classes = kept
	}

	a.History.TouchNode(id)
	a.state.Nodes[id] = node
	a.insertChildLocked(a.state.Nodes[parent.ID], id, index)
	if isTopArtboard && abCursor != nil {
		advanceRowCursor(abCursor, styles)
	}

	for _, child := range spec.Children {
		if why := a.nestErrorLocked(a.state.Nodes[id], specTag(child), false); why != "" {
			*warnings = append(*warnings, fmt.Sprintf("%s: %s; skipped", model.CleanName(child.Name, child.Tag), why))
			continue
		}
		if _, err := a.addSubtreeLocked(child, id, nil, warnings, defined, nil); err != nil {
			return "", err
		}
	}
	return id, nil
}

// WriteHTMLOpts configures App.WriteHTML.
type WriteHTMLOpts struct {
	HTML         string `json:"html"`
	ParentID     string `json:"parentId,omitempty"`
	TargetNodeID string `json:"targetNodeId,omitempty"`
	Mode         string `json:"mode,omitempty"`
	Index        *int   `json:"index,omitempty"`
	Lint         *bool  `json:"lint,omitempty"`
}

// WriteHTMLCreated summarizes one root layer created by WriteHTML.
type WriteHTMLCreated struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Tag  string `json:"tag"`
}

// WriteHTMLResult is returned by App.WriteHTML.
type WriteHTMLResult struct {
	Created  []WriteHTMLCreated `json:"created"`
	Layers   int                `json:"layers"`
	ParentID string             `json:"parentId"`
	Warnings []string           `json:"warnings"`
}

// WriteHTML parses an HTML/JSX snippet, expands icons and component instances, validates nesting, and inserts nodes in one undo step.
func (a *Project) WriteHTML(ctx context.Context, opts WriteHTMLOpts, source string) (WriteHTMLResult, error) {
	if source == "" {
		source = "mcp"
	}
	a.docMu.Lock()
	defer a.docMu.Unlock()

	rawSpecs, warnings := htmlimport.HTMLToSpecs(opts.HTML)
	if len(rawSpecs) == 0 {
		return WriteHTMLResult{}, model.NewHttpError(400, "No elements found in html")
	}
	specs := icons.ExpandIconSpecs(rawSpecs, a.state.Icons, &warnings)
	if len(specs) == 0 {
		msg := "No elements found in html"
		if len(warnings) > 0 {
			msg = warnings[0]
		}
		return WriteHTMLResult{}, model.NewHttpError(400, msg)
	}

	mode := opts.Mode
	if mode == "" {
		mode = "insert-children"
	}
	parent := strings.TrimSpace(opts.ParentID)
	if parent == "" && mode != "replace" {
		parent = a.App.resolveAgentPageLocked(ctx, a.id, a.state)
	}
	at := opts.Index
	replaceTargetName := ""

	if mode == "replace" {
		if opts.TargetNodeID == "" {
			return WriteHTMLResult{}, model.NewHttpError(400, "targetNodeId is required for mode=replace")
		}
		target, err := a.getNodeLocked(opts.TargetNodeID)
		if err != nil {
			return WriteHTMLResult{}, err
		}
		if a.isPageLocked(target.ID) {
			return WriteHTMLResult{}, model.NewHttpError(400, "A page cannot be replaced")
		}
		replaceTargetName = target.Name
		if target.ParentID != nil {
			parent = *target.ParentID
		}
		if pNode := a.state.Nodes[parent]; pNode != nil {
			idx := slices.Index(pNode.Children, target.ID)
			at = &idx
		}
		if a.isPageLocked(parent) {
			for i := range specs {
				if specs[i].Styles == nil {
					specs[i].Styles = map[string]any{}
				}
				if _, ok := specs[i].Styles["left"]; !ok {
					if v, has := target.Styles["left"]; has {
						specs[i].Styles["left"] = v
						specs[i].StyleOrder = append(specs[i].StyleOrder, "left")
					}
				}
				if _, ok := specs[i].Styles["top"]; !ok {
					if v, has := target.Styles["top"]; has {
						specs[i].Styles["top"] = v
						specs[i].StyleOrder = append(specs[i].StyleOrder, "top")
					}
				}
			}
		}
	}

	parent = a.linkedSourceLocked(parent)
	parentNode, err := a.getNodeLocked(parent)
	if err != nil {
		return WriteHTMLResult{}, err
	}
	if pid, err := a.pageOfLocked(parentNode.ID); err == nil {
		a.App.pinAgentPageIfUnset(ctx, a.id, pid)
	}
	for _, sp := range specs {
		if err := a.assertCanNestLocked(parentNode, specTag(sp), false); err != nil {
			return WriteHTMLResult{}, err
		}
	}

	firstLabel := model.CleanName(specs[0].Name, specs[0].Tag)
	targetLabel := firstLabel
	if mode == "replace" {
		if len(specs) != 1 {
			targetLabel = replaceTargetName
		}
	} else if len(specs) != 1 {
		if a.isPageLocked(parent) {
			targetLabel = fmt.Sprintf("%d artboards", len(specs))
		} else {
			targetLabel = parentNode.Name
		}
	}

	defined := map[string]bool{}
	for _, c := range rootcss.DefinedClasses(&a.state.RootCss) {
		defined[c] = true
	}

	var createdIDs []string
	err = a.runBatchLocked(ctx, source, func() error {
		var pinned []pinnedComment
		if mode == "replace" && opts.TargetNodeID != "" {
			pinned = commentsInSubtree(a.state, opts.TargetNodeID)
			if _, err := a.deleteNodeLocked(ctx, opts.TargetNodeID, source); err != nil {
				return err
			}
		}

		var abCursor *artboardRowCursor
		if a.isPageLocked(parent) {
			abCursor = a.artboardRowCursorLocked(parent)
		}
		createdIDs = make([]string, 0, len(specs))
		for i, sp := range specs {
			var idx *int
			if at != nil {
				v := *at + i
				idx = &v
			}
			cid, err := a.addSubtreeLocked(sp, parent, idx, &warnings, defined, abCursor)
			if err != nil {
				return err
			}
			createdIDs = append(createdIDs, cid)
		}
		carryCommentsOver(a.state, pinned, opts.TargetNodeID, createdIDs)
		return nil
	}, &history.EditMeta{Tool: "write_html", Target: targetLabel})
	if err != nil {
		return WriteHTMLResult{}, err
	}

	var countAll func(id string) int
	countAll = func(id string) int {
		n := a.state.Nodes[id]
		if n == nil {
			return 0
		}
		total := 1
		for _, c := range n.Children {
			total += countAll(c)
		}
		return total
	}
	var subtree func(id string) []string
	subtree = func(id string) []string {
		n := a.state.Nodes[id]
		if n == nil {
			return nil
		}
		res := []string{id}
		for _, c := range n.Children {
			res = append(res, subtree(c)...)
		}
		return res
	}

	var allIDs []string
	totalLayers := 0
	createdList := make([]WriteHTMLCreated, 0, len(createdIDs))
	for _, cid := range createdIDs {
		totalLayers += countAll(cid)
		allIDs = append(allIDs, subtree(cid)...)
		if n := a.state.Nodes[cid]; n != nil {
			createdList = append(createdList, WriteHTMLCreated{ID: n.ID, Name: n.Name, Tag: n.Tag})
		}
	}

	lintEnabled := true
	if opts.Lint != nil {
		lintEnabled = *opts.Lint
	}
	warnings = append(warnings, a.DesignSystem.RootCssHints(allIDs, a.state, designtokens.LintOptions{Lint: &lintEnabled})...)
	if warnings == nil {
		warnings = []string{}
	}

	return WriteHTMLResult{
		Created:  createdList,
		Layers:   totalLayers,
		ParentID: parent,
		Warnings: warnings,
	}, nil
}

// Outline returns an indented tree outline starting at nodeID (defaults to RootID).
func (a *Project) Outline(nodeID string, depth, maxLines, maxChildren int) (string, error) {
	return a.OutlineCtx(context.Background(), nodeID, depth, maxLines, maxChildren)
}

// OutlineCtx returns an indented tree outline starting at nodeID (defaults to caller's effective page).
func (a *Project) OutlineCtx(ctx context.Context, nodeID string, depth, maxLines, maxChildren int) (string, error) {
	a.docMu.Lock()
	defer a.docMu.Unlock()

	if nodeID == "" {
		nodeID = a.App.resolveAgentPageLocked(ctx, a.id, a.state)
	}
	root, err := a.getNodeLocked(nodeID)
	if err != nil {
		return "", err
	}
	if depth < 0 {
		depth = 4
	}
	if maxLines <= 0 {
		maxLines = 400
	}
	if maxChildren <= 0 {
		maxChildren = 40
	}

	var lines []string
	cut := false
	var walk func(id string, lvl int)
	walk = func(id string, lvl int) {
		if len(lines) >= maxLines {
			cut = true
			return
		}
		n := a.state.Nodes[id]
		if n == nil {
			return
		}
		size := ""
		if n.Styles["width"] != "" || n.Styles["height"] != "" {
			w := n.Styles["width"]
			if w == "" {
				w = "auto"
			}
			h := n.Styles["height"]
			if h == "" {
				h = "auto"
			}
			size = fmt.Sprintf(" [%s x %s]", w, h)
		}
		txt := ""
		if n.Text != "" {
			preview := n.Text
			if len(preview) > 40 {
				preview = preview[:37] + "..."
			}
			txt = fmt.Sprintf(` "%s"`, preview)
		}
		hidden := ""
		if lvl >= depth && len(n.Children) > 0 {
			hidden = fmt.Sprintf(" (+%d children)", len(n.Children))
		}
		tagLabel := n.Tag
		if a.isPageLocked(id) {
			tagLabel = "page"
		}
		lines = append(lines, fmt.Sprintf("%s%s <%s> %s%s%s%s", strings.Repeat("  ", lvl), id, tagLabel, n.Name, size, txt, hidden))
		if lvl >= depth {
			return
		}
		lim := len(n.Children)
		if lim > maxChildren {
			lim = maxChildren
		}
		for _, c := range n.Children[:lim] {
			walk(c, lvl+1)
		}
		if len(n.Children) > maxChildren && len(lines) < maxLines {
			lines = append(lines, fmt.Sprintf(`%s… %d more children of %s (inspect_nodes({ nodeId: "%s", include: ["children"], offset: %d }))`,
				strings.Repeat("  ", lvl+1), len(n.Children)-maxChildren, n.Name, id, maxChildren))
		}
	}
	walk(root.ID, 0)
	if cut {
		lines = append(lines, fmt.Sprintf("… outline cut at %d lines; pass a deeper nodeId or a smaller depth", maxLines))
	}
	return strings.Join(lines, "\n"), nil
}

// ---------------------------------------------------------------------------
// Visual Audit & ExplainAudit
// ---------------------------------------------------------------------------

// AuditArtboardsOpts configures App.AuditArtboards.
type AuditArtboardsOpts struct {
	NodeIDs         []string `json:"nodeIds,omitempty"`
	Width           int      `json:"width,omitempty"`
	CheckContrast   bool     `json:"checkContrast,omitempty"`
	CheckTapTargets *bool    `json:"checkTapTargets,omitempty"`
}

// AuditArtboards runs cached/headless DOM diagnostics across selected or current-page artboards.
func (a *Project) AuditArtboards(ctx context.Context, opts AuditArtboardsOpts) (map[string]any, error) {
	type abTask struct {
		id         string
		name       string
		width      float64
		height     float64
		key        string
		contentKey string
	}

	a.docMu.Lock()
	if err := a.requireDocLocked(); err != nil {
		a.docMu.Unlock()
		return nil, err
	}
	activePageID := a.resolveAgentPageLocked(ctx, a.id, a.state)
	var rawIDs []string
	if len(opts.NodeIDs) > 0 {
		rawIDs = opts.NodeIDs
	} else if activePageID == a.state.RootID {
		for _, id := range a.Presence.GetUISelection().IDs {
			if a.state.Nodes[id] != nil && !a.isPageLocked(id) {
				rawIDs = append(rawIDs, id)
			}
		}
	}

	var artboards []string
	seen := map[string]bool{}
	pushAb := func(ab string) {
		if ab != "" && !seen[ab] {
			seen[ab] = true
			artboards = append(artboards, ab)
			if node := a.state.Nodes[ab]; node != nil && node.LinkedGroupID != "" {
				for _, sib := range a.Linked.Artboards(a.state, node.LinkedGroupID, nil) {
					if sib.ID != ab && !seen[sib.ID] {
						seen[sib.ID] = true
						artboards = append(artboards, sib.ID)
					}
				}
			}
		}
	}

	if len(rawIDs) > 0 {
		for _, id := range rawIDs {
			if _, err := a.getNodeLocked(id); err != nil {
				a.docMu.Unlock()
				return nil, err
			}
			if a.isPageLocked(id) {
				for _, cid := range a.state.Nodes[id].Children {
					pushAb(cid)
				}
			} else {
				ab, err := a.artboardOfLocked(id)
				if err != nil {
					a.docMu.Unlock()
					return nil, err
				}
				pushAb(ab)
			}
		}
	} else if rootNode := a.state.Nodes[activePageID]; rootNode != nil {
		for _, cid := range rootNode.Children {
			pushAb(cid)
		}
	}

	if len(artboards) == 0 {
		a.docMu.Unlock()
		return nil, model.NewHttpError(400, "Canvas is empty")
	}

	tasks := make([]abTask, 0, len(artboards))
	fontsRev := int(a.fontsRev.Load())
	assetsRev := int(a.assetsRev.Load())
	for _, ab := range artboards {
		w, h := a.artboardSizeLocked(ab)
		effW := int(math.Round(w))
		oStr := ""
		if opts.Width > 0 {
			effW = opts.Width
			oStr = strconv.Itoa(opts.Width)
		}
		tapEnabled := effW <= 480
		if opts.CheckTapTargets != nil {
			tapEnabled = *opts.CheckTapTargets
		}
		cBit, tBit := 0, 0
		if opts.CheckContrast {
			cBit = 1
		}
		if tapEnabled {
			tBit = 1
		}
		cKey := a.ContentHasher.KeyFor(a.state, ab, fontsRev, assetsRev)
		auditKey := fmt.Sprintf("%s|w=%d|o=%s|c=%d|t=%d", cKey, effW, oStr, cBit, tBit)
		name := ""
		if n := a.state.Nodes[ab]; n != nil {
			name = n.Name
		}
		tasks = append(tasks, abTask{id: ab, name: name, width: w, height: h, key: auditKey, contentKey: cKey})
	}
	a.docMu.Unlock()

	detail := fmt.Sprintf("%d artboards", len(tasks))
	if len(tasks) == 1 {
		detail = tasks[0].name
	}
	a.Presence.Look(ctx, artboards, "audit_artboard", detail)

	// Run Chrome audits without holding docMu (Chrome requests /render/:id concurrently).
	reports := make([]map[string]any, len(tasks))
	rendered := make([]map[string]any, len(tasks)) // raw reports from Chrome this call, to cache below
	for i, t := range tasks {
		report, ok := a.AuditCache.Get(t.key)
		if !ok {
			var err error
			if a.Renderer.Available() {
				report, err = a.Renderer.Audit(ctx, renderer.AuditOpts{
					ArtboardID:      t.id,
					Width:           t.width,
					Height:          t.height,
					WidthOverride:   opts.Width,
					CheckContrast:   opts.CheckContrast,
					CheckTapTargets: opts.CheckTapTargets,
				})
			} else {
				err = errNoRenderer
			}
			if err == nil {
				rendered[i] = report
			} else if ctx.Err() == nil {
				// No headless browser (or it failed): an open editor tab showing this artboard can run the same
				// audit on its canvas. Not cached, so a later headless render replaces it.
				if tabReport := a.auditArtboardInTab(ctx, t.id, t.width, opts); tabReport != nil {
					report, err = tabReport, nil
				}
			}
			if err != nil {
				return nil, err
			}
		}
		reports[i] = report // AuditCache copies on Get and Set, so annotating it below doesn't touch the cache
	}

	a.docMu.Lock()
	defer a.docMu.Unlock()
	if err := a.requireDocLocked(); err != nil {
		return nil, err
	}
	// Chrome rendered /render/:id after docMu was released. Cache a report only if the artboard's content is
	// still what its key was computed from; otherwise the key would point at a render of newer content.
	for i, t := range tasks {
		if rendered[i] != nil && a.ContentHasher.KeyFor(a.state, t.id, int(a.fontsRev.Load()), int(a.assetsRev.Load())) == t.contentKey {
			a.AuditCache.Set(t.key, rendered[i])
		}
	}

	summary := map[string]int{
		"brokenImages":  0,
		"overflows":     0,
		"missingFonts":  0,
		"missingGlyphs": 0,
		"tapTargets":    0,
		"lowContrast":   0,
		"overlaps":      0,
		"stacking":      0,
	}
	audits := make([]map[string]any, 0, len(tasks))
	allOK := true
	overlapsTruncated := false
	stackingTruncated := false

	for i, t := range tasks {
		rep := reports[i]
		if rep == nil {
			rep = map[string]any{}
		}
		rep["artboardId"] = t.id
		a.explainAuditLocked(rep)
		if sMap, ok := rep["summary"].(map[string]any); ok {
			for k := range summary {
				summary[k] += intFromAny(sMap[k])
			}
		} else if sMapInt, ok := rep["summary"].(map[string]int); ok {
			for k := range summary {
				summary[k] += sMapInt[k]
			}
		}
		entry := maps.Clone(rep)
		entry["artboardId"] = t.id
		if n := a.state.Nodes[t.id]; n != nil {
			entry["name"] = n.Name
		} else {
			entry["name"] = t.name
		}
		if okVal, _ := rep["ok"].(bool); !okVal {
			allOK = false
		}
		if ot, _ := rep["overlapsTruncated"].(bool); ot {
			overlapsTruncated = true
		}
		if st, _ := rep["stackingTruncated"].(bool); st {
			stackingTruncated = true
		}
		audits = append(audits, entry)
	}

	out := map[string]any{
		"ok":      allOK,
		"summary": summary,
		"audits":  audits,
	}
	if overlapsTruncated {
		out["overlapsTruncated"] = true
	}
	if stackingTruncated {
		out["stackingTruncated"] = true
	}
	return out, nil
}

// ExplainAudit annotates audit findings with layer/parent names and container overflow root-causes.
func (a *Project) ExplainAudit(report map[string]any) map[string]any {
	a.docMu.Lock()
	defer a.docMu.Unlock()
	return a.explainAuditLocked(report)
}

func (a *Project) explainAuditLocked(report map[string]any) map[string]any {
	if report == nil || a.state == nil {
		return report
	}
	if errVal, has := report["error"]; has && errVal != nil && errVal != "" && errVal != false {
		return report
	}

	named := func(raw any) []map[string]any {
		items := sliceOfMaps(raw)
		out := make([]map[string]any, 0, len(items))
		for _, f := range items {
			cp := maps.Clone(f)
			if nid, _ := cp["nodeId"].(string); nid != "" {
				if n := a.state.Nodes[nid]; n != nil {
					cp["name"] = n.Name
				}
			}
			out = append(out, cp)
		}
		return out
	}

	for _, k := range []string{"brokenImages", "missingGlyphs", "tapTargets", "lowContrast"} {
		report[k] = named(report[k])
	}

	pairName := func(raw any) []map[string]any {
		items := sliceOfMaps(raw)
		out := make([]map[string]any, 0, len(items))
		for _, p := range items {
			cp := maps.Clone(p)
			cp["artboardId"] = report["artboardId"]
			if aID, _ := cp["a"].(string); aID != "" {
				if n := a.state.Nodes[aID]; n != nil {
					cp["aName"] = n.Name
				}
			}
			if bID, _ := cp["b"].(string); bID != "" {
				if n := a.state.Nodes[bID]; n != nil {
					cp["bName"] = n.Name
				}
			}
			if pID, _ := cp["parentId"].(string); pID != "" {
				if n := a.state.Nodes[pID]; n != nil {
					cp["parentName"] = n.Name
				}
			}
			out = append(out, cp)
		}
		return out
	}
	report["overlaps"] = pairName(report["overlaps"])
	report["stacking"] = pairName(report["stacking"])

	overflows := named(report["overflows"])
	ids := make([]string, 0, len(overflows))
	for _, o := range overflows {
		if nid, _ := o["nodeId"].(string); nid != "" {
			ids = append(ids, nid)
		}
	}
	effects := map[string]bool{}
	for _, o := range overflows {
		if typ, _ := o["type"].(string); typ != "horizontal-overflow" {
			continue
		}
		nid, _ := o["nodeId"].(string)
		var inside []string
		for _, cid := range ids {
			if cid != nid && a.state.Nodes[cid] != nil && a.isAncestorLocked(nid, cid) {
				inside = append(inside, cid)
			}
		}
		if len(inside) > 0 {
			o["causedBy"] = inside
			effects[nid] = true
		}
	}
	rootOverflows := 0
	for _, o := range overflows {
		if cb, ok := o["causedBy"].([]string); ok && len(cb) > 0 {
			filtered := make([]string, 0, len(cb))
			for _, cid := range cb {
				if !effects[cid] {
					filtered = append(filtered, cid)
				}
			}
			o["causedBy"] = filtered
		} else {
			rootOverflows++
		}
	}
	report["overflows"] = overflows

	if sMap, ok := report["summary"].(map[string]any); ok {
		sMap["overflows"] = rootOverflows
		report["ok"] = intFromAny(sMap["brokenImages"]) == 0 &&
			rootOverflows == 0 &&
			intFromAny(sMap["missingFonts"]) == 0 &&
			intFromAny(sMap["missingGlyphs"]) == 0 &&
			intFromAny(sMap["tapTargets"]) == 0 &&
			intFromAny(sMap["lowContrast"]) == 0
	}
	return report
}

func sliceOfMaps(raw any) []map[string]any {
	switch s := raw.(type) {
	case []map[string]any:
		return s
	case []any:
		out := make([]map[string]any, 0, len(s))
		for _, item := range s {
			if m, ok := item.(map[string]any); ok {
				out = append(out, m)
			}
		}
		return out
	default:
		return nil
	}
}

func intFromAny(v any) int {
	switch x := v.(type) {
	case int:
		return x
	case int64:
		return int(x)
	case float64:
		return int(x)
	default:
		return 0
	}
}

// StyleUpdateItem describes one batch entry for UpdateStyles.
type StyleUpdateItem struct {
	NodeIDs    []string
	Styles     map[string]any
	StyleOrder []string
}

// UpdateStyles applies style patches across multiple node lists in one undo step.
func (a *Project) UpdateStyles(ctx context.Context, updates []StyleUpdateItem, lint bool, source string) (touched []string, hints []string, err error) {
	if source == "" {
		source = "mcp"
	}
	a.docMu.Lock()
	defer a.docMu.Unlock()

	var targetIDs []string
	styleProps := map[string]struct{}{}
	var firstKeys []string
	for _, u := range updates {
		targetIDs = append(targetIDs, u.NodeIDs...)
		for _, k := range types.OrderedAnyKeys(u.Styles, u.StyleOrder) {
			if _, seen := styleProps[k]; !seen {
				styleProps[k] = struct{}{}
				if len(firstKeys) < 3 {
					firstKeys = append(firstKeys, k)
				}
			}
		}
	}
	targetName := fmt.Sprintf("%d layers", len(targetIDs))
	if len(targetIDs) == 1 && a.state != nil && a.state.Nodes[targetIDs[0]] != nil {
		targetName = a.state.Nodes[targetIDs[0]].Name
	}

	err = a.runBatchLocked(ctx, source, func() error {
		for _, u := range updates {
			var uOpts *UpdateNodeOpts
			if len(u.StyleOrder) > 0 {
				uOpts = &UpdateNodeOpts{StyleOrder: u.StyleOrder}
			}
			for _, id := range u.NodeIDs {
				n, err := a.updateNodeLocked(ctx, id, map[string]any{"styles": u.Styles}, source, uOpts)
				if err != nil {
					return err
				}
				touched = append(touched, n.ID)
			}
		}
		return nil
	}, &history.EditMeta{
		Tool:    "update_styles",
		Target:  targetName,
		NodeIDs: targetIDs,
	})
	if err != nil {
		return nil, nil, err
	}
	a.Presence.Touch(ctx, touched, "update_styles", strings.Join(firstKeys, ", "))
	if len(styleProps) > 0 {
		hints = a.DesignSystem.RootCssHints(touched, a.state, designtokens.LintOptions{Lint: &lint, Props: styleProps})
	}
	return touched, hints, nil
}

// NodeBatchUpdateItem describes one entry for UpdateNodeBatch.
type NodeBatchUpdateItem struct {
	NodeID     string
	Patch      map[string]any
	StyleOrder []string
	AttrOrder  []string
}

// UpdateNodeBatch applies heterogeneous patches to multiple nodes in one undo step.
func (a *Project) UpdateNodeBatch(ctx context.Context, updates []NodeBatchUpdateItem, source string) (updated []*types.Layer, hints []string, err error) {
	if source == "" {
		source = "mcp"
	}
	a.docMu.Lock()
	defer a.docMu.Unlock()

	targetIDs := make([]string, len(updates))
	styleProps := map[string]struct{}{}
	hasStyles := false
	for i, u := range updates {
		targetIDs[i] = u.NodeID
		if st := asAnyMap(u.Patch["styles"]); st != nil {
			hasStyles = true
			for k := range st {
				styleProps[k] = struct{}{}
			}
		}
	}
	patches := make([]map[string]any, len(updates))
	for i, u := range updates {
		patches[i] = u.Patch
	}
	tool := UpdateToolName(patches...)
	targetName := fmt.Sprintf("%d layers", len(targetIDs))
	if len(targetIDs) == 1 {
		if nm, ok := updates[0].Patch["name"].(string); ok && nm != "" {
			targetName = nm
		} else if a.state != nil && a.state.Nodes[targetIDs[0]] != nil {
			targetName = a.state.Nodes[targetIDs[0]].Name
		} else {
			targetName = ""
		}
	}

	err = a.runBatchLocked(ctx, source, func() error {
		for _, u := range updates {
			var uOpts *UpdateNodeOpts
			if len(u.StyleOrder) > 0 || len(u.AttrOrder) > 0 {
				uOpts = &UpdateNodeOpts{StyleOrder: u.StyleOrder, AttrOrder: u.AttrOrder}
			}
			n, err := a.updateNodeLocked(ctx, u.NodeID, u.Patch, source, uOpts)
			if err != nil {
				return err
			}
			updated = append(updated, n)
		}
		return nil
	}, &history.EditMeta{
		Tool:    tool,
		Target:  targetName,
		NodeIDs: targetIDs,
	})
	if err != nil {
		return nil, nil, err
	}
	a.Presence.Touch(ctx, targetIDs, tool, targetName)
	if hasStyles {
		hints = a.DesignSystem.RootCssHints(targetIDs, a.state, designtokens.LintOptions{Props: styleProps})
	}
	return updated, hints, nil
}

// TextUpdateItem describes one entry for SetTextContent.
type TextUpdateItem struct {
	NodeID string
	Text   string
}

// SetTextContent sets text on one or more layers in a single undo step.
func (a *Project) SetTextContent(ctx context.Context, updates []TextUpdateItem, source string) (int, error) {
	if source == "" {
		source = "mcp"
	}
	a.docMu.Lock()
	defer a.docMu.Unlock()

	targetIDs := make([]string, len(updates))
	for i, u := range updates {
		targetIDs[i] = u.NodeID
	}
	targetName := fmt.Sprintf("%d layers", len(targetIDs))
	if len(targetIDs) == 1 && a.state != nil && a.state.Nodes[targetIDs[0]] != nil {
		targetName = a.state.Nodes[targetIDs[0]].Name
	} else if len(targetIDs) == 1 {
		targetName = ""
	}

	err := a.runBatchLocked(ctx, source, func() error {
		for _, u := range updates {
			if _, err := a.updateNodeLocked(ctx, u.NodeID, map[string]any{"text": u.Text}, source, nil); err != nil {
				return err
			}
		}
		return nil
	}, &history.EditMeta{
		Tool:    "set_text_content",
		Target:  targetName,
		NodeIDs: targetIDs,
	})
	if err != nil {
		return 0, err
	}
	a.Presence.Touch(ctx, targetIDs, "set_text_content", targetName)
	return len(updates), nil
}

// RenameUpdateItem describes one entry for RenameNodes.
type RenameUpdateItem struct {
	NodeID string
	Name   string
}

// RenameNodes renames one or more layers in a single undo step.
func (a *Project) RenameNodes(ctx context.Context, updates []RenameUpdateItem, source string) (int, error) {
	if source == "" {
		source = "mcp"
	}
	a.docMu.Lock()
	defer a.docMu.Unlock()

	targetIDs := make([]string, len(updates))
	for i, u := range updates {
		targetIDs[i] = u.NodeID
	}
	targetName := fmt.Sprintf("%d layers", len(updates))
	if len(updates) == 1 {
		targetName = updates[0].Name
	}

	err := a.runBatchLocked(ctx, source, func() error {
		for _, u := range updates {
			if _, err := a.updateNodeLocked(ctx, u.NodeID, map[string]any{"name": u.Name}, source, nil); err != nil {
				return err
			}
		}
		return nil
	}, &history.EditMeta{
		Tool:    "rename_nodes",
		Target:  targetName,
		NodeIDs: targetIDs,
	})
	if err != nil {
		return 0, err
	}
	return len(updates), nil
}

// DuplicateNodes duplicates nodeIDs next to the originals in one undo step.
func (a *Project) DuplicateNodes(ctx context.Context, nodeIDs []string, source string) ([]*types.Layer, error) {
	if source == "" {
		source = "mcp"
	}
	a.docMu.Lock()
	defer a.docMu.Unlock()

	targetName := fmt.Sprintf("%d layers", len(nodeIDs))
	if len(nodeIDs) == 1 {
		if a.state != nil && a.state.Nodes[nodeIDs[0]] != nil {
			targetName = a.state.Nodes[nodeIDs[0]].Name
		} else {
			targetName = ""
		}
	}

	var created []*types.Layer
	var createdIDs []string
	err := a.runBatchLocked(ctx, source, func() error {
		for _, id := range nodeIDs {
			dup, err := a.duplicateNodeLocked(ctx, id, source, nil)
			if err != nil {
				return err
			}
			created = append(created, dup)
			createdIDs = append(createdIDs, dup.ID)
		}
		return nil
	}, &history.EditMeta{
		Tool:   "duplicate_nodes",
		Target: targetName,
	})
	if err != nil {
		return nil, err
	}
	a.Presence.Touch(ctx, createdIDs, "duplicate_nodes", targetName)
	return created, nil
}

// DeleteArtboard validates nodeID is a top-level artboard and deletes it in one undo step.
func (a *Project) DeleteArtboard(ctx context.Context, nodeID, source string) ([]string, error) {
	if source == "" {
		source = "mcp"
	}
	a.docMu.Lock()
	defer a.docMu.Unlock()

	var n *types.Layer
	if a.state != nil {
		n = a.state.Nodes[nodeID]
	}
	if n == nil {
		return nil, model.NewHttpError(404, fmt.Sprintf(`Node "%s" not found`, nodeID))
	}
	if n.ParentID == nil || !a.isPageLocked(*n.ParentID) {
		return nil, model.NewHttpError(400, fmt.Sprintf(`Node "%s" is not an artboard (artboards are direct children of a page — see get_basic_info's artboards list)`, nodeID))
	}
	targetName := n.Name
	if targetName == "" {
		targetName = "Artboard"
	}
	var deleted []string
	err := a.runBatchLocked(ctx, source, func() error {
		d, err := a.deleteNodeLocked(ctx, nodeID, source)
		if err != nil {
			return err
		}
		deleted = d
		return nil
	}, &history.EditMeta{
		Tool:   "delete_artboard",
		Target: targetName,
	})
	return deleted, err
}

// DeleteNodes verifies all nodeIDs exist, then deletes them (and descendants) in one undo step.
func (a *Project) DeleteNodes(ctx context.Context, nodeIDs []string, source string) ([]string, error) {
	if source == "" {
		source = "mcp"
	}
	a.docMu.Lock()
	defer a.docMu.Unlock()

	var missing []string
	for _, id := range nodeIDs {
		if a.state == nil || a.state.Nodes[id] == nil {
			missing = append(missing, fmt.Sprintf(`"%s"`, id))
		}
	}
	if len(missing) > 0 {
		plural := ""
		if len(missing) > 1 {
			plural = "s"
		}
		return nil, model.NewHttpError(404, fmt.Sprintf("Node%s %s not found; nothing was deleted", plural, strings.Join(missing, ", ")))
	}

	targetName := fmt.Sprintf("%d layers", len(nodeIDs))
	if len(nodeIDs) == 1 {
		targetName = a.state.Nodes[nodeIDs[0]].Name
		if targetName == "" {
			targetName = "Layer"
		}
	}

	var deleted []string
	err := a.runBatchLocked(ctx, source, func() error {
		for _, id := range nodeIDs {
			if a.state.Nodes[id] == nil {
				continue
			}
			d, err := a.deleteNodeLocked(ctx, id, source)
			if err != nil {
				return err
			}
			deleted = append(deleted, d...)
		}
		return nil
	}, &history.EditMeta{
		Tool:   "delete_nodes",
		Target: targetName,
	})
	return deleted, err
}

// MoveNodes deduplicates nodeIDs and reparents them into parentID in order within one undo step.
func (a *Project) MoveNodes(ctx context.Context, given []string, parentID string, index *int, source string) (int, error) {
	if source == "" {
		source = "mcp"
	}
	seen := map[string]bool{}
	nodeIDs := make([]string, 0, len(given))
	for _, id := range given {
		if !seen[id] {
			seen[id] = true
			nodeIDs = append(nodeIDs, id)
		}
	}

	a.docMu.Lock()
	defer a.docMu.Unlock()

	targetName := fmt.Sprintf("%d layers", len(nodeIDs))
	if len(nodeIDs) == 1 {
		if a.state != nil && a.state.Nodes[nodeIDs[0]] != nil {
			targetName = a.state.Nodes[nodeIDs[0]].Name
		} else {
			targetName = ""
		}
	}

	err := a.runBatchLocked(ctx, source, func() error {
		for i, id := range nodeIDs {
			patch := map[string]any{"parentId": parentID}
			if index != nil {
				patch["index"] = *index + i
			}
			if _, err := a.updateNodeLocked(ctx, id, patch, source, nil); err != nil {
				return err
			}
		}
		return nil
	}, &history.EditMeta{
		Tool:    "move_nodes",
		Target:  targetName,
		NodeIDs: nodeIDs,
	})
	if err != nil {
		return 0, err
	}
	a.Presence.Touch(ctx, nodeIDs, "move_nodes", targetName)
	return len(nodeIDs), nil
}


// NodeBatchOp describes a single editor batch operation for POST /api/nodes/batch.
type NodeBatchOp struct {
	Op         string         `json:"op"`
	ID         string         `json:"id"`
	Ref        string         `json:"ref,omitempty"`
	ParentID   string         `json:"parentId,omitempty"`
	Tag        string         `json:"tag,omitempty"`
	Name       string         `json:"name,omitempty"`
	Text       *string        `json:"text,omitempty"`
	Styles     map[string]any `json:"styles,omitempty"`
	Attrs      map[string]any `json:"attrs,omitempty"`
	Classes    *[]string      `json:"classes,omitempty"`
	Index      *int           `json:"index,omitempty"`
	Patch      map[string]any `json:"patch"`
	StyleOrder []string       `json:"-"`
	AttrOrder  []string       `json:"-"`
}

// NodesBatch runs 1-500 create/update/delete/duplicate operations as a single undo step.
// Earlier "create" ops with a Ref (e.g. "$svg") can be referenced by later ops' ParentID,
// ID, or Patch["parentId"] within the same batch.
func (a *Project) NodesBatch(ctx context.Context, ops []NodeBatchOp, source string) ([]any, error) {
	return a.NodesBatchAs(ctx, ops, source, "", "")
}

// NodesBatchAs is NodesBatch with the history step named by tool and target (e.g. "Union", "Card"); empty keeps
// the defaults (Create / Edit / Delete and the layer name or count).
func (a *Project) NodesBatchAs(ctx context.Context, ops []NodeBatchOp, source, tool, target string) ([]any, error) {
	if len(ops) == 0 || len(ops) > 500 {
		return nil, model.NewHttpError(400, "ops: a list of 1–500 operations")
	}
	if source == "" {
		source = "api"
	}
	a.docMu.Lock()
	defer a.docMu.Unlock()

	ids := make([]string, len(ops))
	existingIDs := make([]string, 0, len(ops))
	kinds := map[string]struct{}{}
	for i, op := range ops {
		ids[i] = op.ID
		kinds[op.Op] = struct{}{}
		if op.ID != "" && a.state != nil && a.state.Nodes[op.ID] != nil {
			existingIDs = append(existingIDs, op.ID)
		}
	}
	opLabels := map[string]string{
		"create":    "Create",
		"update":    "Edit",
		"delete":    "Delete",
		"duplicate": "Duplicate",
	}
	label := "Edit"
	if len(kinds) == 1 {
		for k := range kinds {
			if v, ok := opLabels[k]; ok {
				label = v
			}
		}
	}
	batchTarget := fmt.Sprintf("%d layers", len(ops))
	if len(ops) == 1 {
		batchTarget = "1 layer"
		if ops[0].Op == "create" {
			fallback := ops[0].Tag
			if fallback == "" {
				fallback = "div"
			}
			batchTarget = model.CleanName(ops[0].Name, fallback)
		} else if a.state != nil && a.state.Nodes[ids[0]] != nil {
			batchTarget = a.state.Nodes[ids[0]].Name
		}
	}

	if tool != "" {
		label = tool
	}
	if target != "" {
		batchTarget = target
	}
	meta := &history.EditMeta{
		Tool:    label,
		Target:  batchTarget,
		NodeIDs: existingIDs,
	}
	results := make([]any, 0, len(ops))
	err := a.runBatchLocked(ctx, source, func() error {
		refs := map[string]string{}
		batchIDs := slices.Clone(existingIDs)
		resolveRef := func(raw string) (string, error) {
			if !strings.HasPrefix(raw, "$") {
				return raw, nil
			}
			resolved, ok := refs[raw]
			if !ok {
				return "", model.NewHttpError(400, fmt.Sprintf(`Unknown batch ref %q`, raw))
			}
			return resolved, nil
		}
		for i, op := range ops {
			id := ids[i]
			switch op.Op {
			case "create":
				parentID, err := resolveRef(op.ParentID)
				if err != nil {
					return err
				}
				in := CreateNodeInput{
					ParentID:   parentID,
					Tag:        op.Tag,
					Name:       op.Name,
					Styles:     op.Styles,
					StyleOrder: op.StyleOrder,
					Attrs:      op.Attrs,
					AttrOrder:  op.AttrOrder,
					Index:      op.Index,
				}
				if op.Text != nil {
					in.HasText = true
					in.Text = *op.Text
				}
				if op.Classes != nil {
					in.HasClass = true
					in.Classes = *op.Classes
				}
				n, err := a.createNodeLocked(ctx, in, source, nil)
				if err != nil {
					return err
				}
				if ref := strings.TrimSpace(op.Ref); ref != "" {
					key := ref
					if !strings.HasPrefix(key, "$") {
						key = "$" + key
					}
					if _, exists := refs[key]; exists {
						return model.NewHttpError(400, fmt.Sprintf(`Duplicate batch ref %q`, op.Ref))
					}
					refs[key] = n.ID
				}
				batchIDs = append(batchIDs, n.ID)
				results = append(results, n)
			case "update":
				resolvedID, err := resolveRef(id)
				if err != nil {
					return err
				}
				p := op.Patch
				if p == nil {
					p = map[string]any{}
				}
				if rawPid, ok := p["parentId"].(string); ok && strings.HasPrefix(rawPid, "$") {
					resolvedPid, err := resolveRef(rawPid)
					if err != nil {
						return err
					}
					p = maps.Clone(p)
					p["parentId"] = resolvedPid
				}
				var uOpts *UpdateNodeOpts
				if len(op.StyleOrder) > 0 || len(op.AttrOrder) > 0 {
					uOpts = &UpdateNodeOpts{StyleOrder: op.StyleOrder, AttrOrder: op.AttrOrder}
				}
				n, err := a.updateNodeLocked(ctx, resolvedID, p, source, uOpts)
				if err != nil {
					return err
				}
				results = append(results, n)
			case "delete":
				resolvedID, err := resolveRef(id)
				if err != nil {
					return err
				}
				if a.state == nil || a.state.Nodes[resolvedID] == nil {
					results = append(results, map[string]any{"deleted": []string{}})
					continue
				}
				removed, err := a.deleteNodeLocked(ctx, resolvedID, source)
				if err != nil {
					return err
				}
				if removed == nil {
					removed = []string{}
				}
				results = append(results, map[string]any{"deleted": removed})
			case "duplicate":
				resolvedID, err := resolveRef(id)
				if err != nil {
					return err
				}
				n, err := a.duplicateNodeLocked(ctx, resolvedID, source, nil)
				if err != nil {
					return err
				}
				results = append(results, n)
			default:
				return model.NewHttpError(400, fmt.Sprintf(`Unknown op %q (use create, update, delete or duplicate)`, op.Op))
			}
		}
		meta.NodeIDs = batchIDs
		return nil
	}, meta)
	if err != nil {
		return nil, err
	}
	return results, nil
}

// errNoRenderer is returned when an audit needs a headless render and none is available.
var errNoRenderer = errors.New("no Chrome/Chromium/Edge found for rendering, and no open editor tab could audit this artboard — set CHROME_PATH or open the project in weft")

// auditArtboardInTab audits artboard id in an open editor tab. A tab lays the artboard out at its own width only,
// so an audit at another width (opts.Width) can't be answered there.
func (a *Project) auditArtboardInTab(ctx context.Context, id string, width float64, opts AuditArtboardsOpts) map[string]any {
	own := int(math.Round(width))
	if opts.Width > 0 && opts.Width != own {
		return nil
	}
	rep := a.AuditInTab(ctx, audit.DomAuditOptions{
		ArtboardID:      id,
		Width:           own,
		CheckContrast:   opts.CheckContrast,
		CheckTapTargets: opts.CheckTapTargets,
	})
	if rep == nil {
		return nil
	}
	if _, failed := rep["error"]; failed {
		return nil
	}
	rep["renderedIn"] = "editor"
	return rep
}

// repinCommentsToParent moves the threads pinned to layers an agent just deleted onto the deleted layer's parent,
// so they stay on the canvas instead of showing "Layer deleted". An artboard's threads (parent is a page) stay put.
func repinCommentsToParent(s *types.Doc, removed []string, parentID string) {
	if parentID == "" || slices.Contains(s.Pages, parentID) || s.Nodes[parentID] == nil {
		return
	}
	for i := range s.Comments {
		if slices.Contains(removed, s.Comments[i].NodeID) {
			types.RepinComment(&s.Comments[i], parentID)
		}
	}
}

// pinnedComment remembers a thread pinned inside a layer that write_html mode "replace" is about to rebuild.
type pinnedComment struct {
	commentID string
	nodeID    string
	name      string
	tag       string
	trail     []string
}

func commentsInSubtree(s *types.Doc, rootID string) []pinnedComment {
	inside := map[string]bool{}
	var walk func(id string)
	walk = func(id string) {
		n := s.Nodes[id]
		if n == nil || inside[id] {
			return
		}
		inside[id] = true
		for _, c := range n.Children {
			walk(c)
		}
	}
	walk(rootID)
	var out []pinnedComment
	for _, c := range s.Comments {
		if !inside[c.NodeID] {
			continue
		}
		n := s.Nodes[c.NodeID]
		out = append(out, pinnedComment{commentID: c.ID, nodeID: c.NodeID, name: n.Name, tag: n.Tag, trail: slices.Clone(c.PinTrail)})
	}
	return out
}

// carryCommentsOver re-pins threads from a replaced layer onto its replacement: the replaced layer's own threads
// go to the first new root, a descendant's to the new layer with the same name (and tag, when one matches), else
// to the first new root. Undo moves them back (see types.RepinComment).
func carryCommentsOver(s *types.Doc, pinned []pinnedComment, oldRoot string, created []string) {
	if len(pinned) == 0 || len(created) == 0 || s.Nodes[created[0]] == nil {
		return
	}
	var order []*types.Layer
	var walk func(id string)
	walk = func(id string) {
		n := s.Nodes[id]
		if n == nil {
			return
		}
		order = append(order, n)
		for _, c := range n.Children {
			walk(c)
		}
	}
	for _, id := range created {
		walk(id)
	}
	match := func(p pinnedComment) string {
		if p.nodeID == oldRoot || p.name == "" {
			return created[0]
		}
		fallback := ""
		for _, n := range order {
			if n.Name != p.name {
				continue
			}
			if n.Tag == p.tag {
				return n.ID
			}
			if fallback == "" {
				fallback = n.ID
			}
		}
		if fallback != "" {
			return fallback
		}
		return created[0]
	}
	for _, p := range pinned {
		for i := range s.Comments {
			c := &s.Comments[i]
			if c.ID != p.commentID {
				continue
			}
			// deleteNodeLocked may already have moved it to the parent: start again from where it was.
			c.NodeID, c.PinTrail = p.nodeID, p.trail
			types.RepinComment(c, match(p))
		}
	}
}

// UpdateToolName names an update_node step in history by what it changed: "rename_nodes" when every patch only
// renames, "set_text_content" when every patch only sets text, else "update_node". The History panel labels
// steps by this name (Renamed / Edited text / Edited).
func UpdateToolName(patches ...map[string]any) string {
	only := func(key string) bool {
		for _, p := range patches {
			if _, ok := p[key]; !ok || len(p) != 1 {
				return false
			}
		}
		return len(patches) > 0
	}
	switch {
	case only("name"):
		return "rename_nodes"
	case only("text"):
		return "set_text_content"
	}
	return "update_node"
}
