// Package app wires all weft backend subsystems into a zero-global App runtime
// suitable for CLI HTTP/MCP servers, stdio MCP adapters, and desktop Wails hosting.
package app

import (
	"bytes"
	"encoding/json"
	"sync"

	"github.com/rocketonthemoon/weft/internal/types"
)

// SSEMessage represents a single formatted Server-Sent Event frame.
type SSEMessage struct {
	Event string
	Data  []byte
	frame []byte // the wire frame, formatted once by dispatch and shared (read-only) by every client
}

// FormatFrame returns the wire-format SSE frame bytes ("event: ...\ndata: ...\n\n"). The bytes may be shared
// with other clients: don't modify them.
func (m SSEMessage) FormatFrame() []byte {
	if m.frame != nil {
		return m.frame
	}
	return formatFrame(m.Event, m.Data)
}

func formatFrame(event string, data []byte) []byte {
	b := make([]byte, 0, len(event)+len(data)+17)
	b = append(b, "event: "...)
	b = append(b, event...)
	b = append(b, "\ndata: "...)
	b = append(b, data...)
	return append(b, "\n\n"...)
}

// SSEClient represents one subscribed SSE listener (either a full editor tab or a preview listener).
type SSEClient struct {
	Editor bool
	// Project is the project this client shows; "" follows the active project (Projects.ActiveID).
	Project string
	ch      chan SSEMessage
	hub     *SSEHub
	once    sync.Once
}

// Messages exposes the read-only channel of SSE events queued for this client.
func (c *SSEClient) Messages() <-chan SSEMessage {
	return c.ch
}

// Close unsubscribes and closes the client stream cleanly.
func (c *SSEClient) Close() {
	c.hub.RemoveClient(c)
}

// SSEHub manages active SSE subscribers and tracks diff baselines for state/patch events.
//
// Events are either workspace-wide (projects, fonts, activity: every client) or about one project (state,
// patch, history, comments, presence, focus, editor-tab requests: the clients showing that project). A
// client either names its project or follows the active one.
//
// Each project's rootCss/components baseline is shared by that project's clients, so it is only correct if
// every one of them has received every patch. dispatch guarantees that by disconnecting (rather than
// skipping) a client whose queue overflows; a client that reconnects starts from a full "state" snapshot.
type SSEHub struct {
	onEvent func(event string, data any)
	active  func() string // the active project id; set by App

	mu        sync.Mutex
	clients   map[*SSEClient]struct{}
	baselines map[string]*patchBaseline
}

type patchBaseline struct {
	rootCss    []byte
	components []byte
	icons      []byte
}

// NewSSEHub constructs an isolated SSEHub with an optional desktop/observer callback.
func NewSSEHub(onEvent func(event string, data any)) *SSEHub {
	return &SSEHub{
		onEvent:   onEvent,
		clients:   map[*SSEClient]struct{}{},
		baselines: map[string]*patchBaseline{},
	}
}

func (h *SSEHub) activeID() string {
	if h.active == nil {
		return ""
	}
	return h.active()
}

// baselineLocked returns project id's patch baseline; callers hold h.mu.
func (h *SSEHub) baselineLocked(id string) *patchBaseline {
	b := h.baselines[id]
	if b == nil {
		b = &patchBaseline{}
		h.baselines[id] = b
	}
	return b
}

// AddClient subscribes a new SSE client showing project ("" follows the active project). Editor clients also
// receive "measure"/"audit" requests for their project.
func (h *SSEHub) AddClient(editor bool, project ...string) *SSEClient {
	c := &SSEClient{
		Editor: editor,
		ch:     make(chan SSEMessage, 256),
		hub:    h,
	}
	if len(project) > 0 {
		c.Project = project[0]
	}
	h.mu.Lock()
	h.clients[c] = struct{}{}
	h.mu.Unlock()
	return c
}

// RemoveClient unsubscribes c and closes its message channel idempotently.
func (h *SSEHub) RemoveClient(c *SSEClient) {
	if c == nil {
		return
	}
	c.once.Do(func() {
		// Close c.ch under h.mu so non-blocking sends in dispatch cannot race with close(c.ch).
		h.mu.Lock()
		delete(h.clients, c)
		close(c.ch)
		h.mu.Unlock()
	})
}

// shows reports whether client c shows project id, given the active project.
func (c *SSEClient) shows(id, active string) bool {
	return c.Project == id || (c.Project == "" && id == active)
}

// Watching reports whether any client shows project id (named, or following it while it is active).
func (h *SSEHub) Watching(id string) bool {
	active := h.activeID()
	h.mu.Lock()
	defer h.mu.Unlock()
	for c := range h.clients {
		if c.shows(id, active) {
			return true
		}
	}
	return false
}

// ClientCount returns total connected SSE clients.
func (h *SSEHub) ClientCount() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.clients)
}

// EditorCount returns the connected full editor tabs showing project id.
func (h *SSEHub) EditorCount(id string) int {
	active := h.activeID()
	h.mu.Lock()
	defer h.mu.Unlock()
	n := 0
	for c := range h.clients {
		if c.Editor && c.shows(id, active) {
			n++
		}
	}
	return n
}

// dispatch sends event to every client (project "") or to the clients showing project.
func (h *SSEHub) dispatch(project, event string, data any, editorsOnly bool) {
	payload, err := json.Marshal(data)
	if err != nil {
		return
	}
	msg := SSEMessage{Event: event, Data: payload, frame: formatFrame(event, payload)}
	active := ""
	if project != "" {
		active = h.activeID()
	}

	var lagged []*SSEClient
	h.mu.Lock()
	for c := range h.clients {
		if (!editorsOnly || c.Editor) && (project == "" || c.shows(project, active)) {
			select {
			case c.ch <- msg:
			default:
				// The client's queue is full: it is too slow or stalled. Silently skipping this one event
				// would leave it permanently out of date (a missed comments/history/projects push is never
				// re-sent, and a missed final patch is only noticed at the next edit), so end its stream
				// instead. The browser's EventSource reconnects and receives a fresh full snapshot.
				lagged = append(lagged, c)
			}
		}
	}
	h.mu.Unlock()
	for _, c := range lagged {
		h.RemoveClient(c)
	}

	// The desktop window shows the active project.
	if !editorsOnly && h.onEvent != nil && (project == "" || project == active) {
		h.onEvent(event, data)
	}
}

// SendEvent broadcasts a workspace-wide SSE event to all connected clients.
func (h *SSEHub) SendEvent(event string, data any) {
	h.dispatch("", event, data, false)
}

// SendProjectEvent sends an SSE event to the clients showing project id.
func (h *SSEHub) SendProjectEvent(id, event string, data any) {
	h.dispatch(id, event, data, false)
}

// SendEditorEvent sends an SSE event only to the full editor tabs showing project id (e.g. "measure").
func (h *SSEHub) SendEditorEvent(id, event string, data any) {
	h.dispatch(id, event, data, true)
}

// ForgetProject drops project id's patch baseline (the project was closed).
func (h *SSEHub) ForgetProject(id string) {
	h.mu.Lock()
	delete(h.baselines, id)
	h.mu.Unlock()
}

// BroadcastState sends a full "state" snapshot and records RootCss/Components baselines for subsequent patches.
func (h *SSEHub) BroadcastState(source string, doc *types.Doc) {
	if doc == nil {
		return
	}
	rcBytes, _ := json.Marshal(doc.RootCss)
	compBytes, _ := json.Marshal(doc.Components)
	iconBytes, _ := json.Marshal(doc.Icons)

	h.mu.Lock()
	b := h.baselineLocked(doc.ID)
	b.rootCss = rcBytes
	b.components = compBytes
	b.icons = iconBytes
	h.mu.Unlock()

	h.SendProjectEvent(doc.ID, "state", map[string]any{
		"source": source,
		"state":  doc,
	})
}

// BroadcastPatch sends an incremental "patch" containing changed/deleted nodes plus RootCss, Components and Icons when modified.
// BroadcastPatchChanges sends a patch for a commit whose step says whether rootCss, components or icons changed.
// Unchanged ones aren't encoded at all (BroadcastPatch marshals both on every edit to compare them). A changed
// one is sent and the baseline cleared, so the next BroadcastPatch (undo/redo) compares against nothing and
// resends: a client never misses a value.
func (h *SSEHub) BroadcastPatchChanges(source string, doc *types.Doc, ids []string, baseVersion int, rootCssChanged, componentsChanged, iconsChanged bool) {
	if doc == nil {
		return
	}
	nodes := make(map[string]*types.Layer, len(ids))
	for _, id := range ids {
		nodes[id] = doc.Nodes[id]
	}
	if rootCssChanged || componentsChanged || iconsChanged {
		h.mu.Lock()
		b := h.baselineLocked(doc.ID)
		if rootCssChanged {
			b.rootCss = nil
		}
		if componentsChanged {
			b.components = nil
		}
		if iconsChanged {
			b.icons = nil
		}
		h.mu.Unlock()
	}
	payload := map[string]any{
		"source":            source,
		"id":                doc.ID,
		"baseVersion":       baseVersion,
		"version":           doc.Version,
		"name":              doc.Name,
		"linkedDesignDocId": doc.LinkedDesignDocID,
		"pages":             doc.Pages,
		"rootId":            doc.RootID,
		"nodes":             nodes,
	}
	if rootCssChanged {
		payload["rootCss"] = doc.RootCss
	}
	if componentsChanged {
		payload["components"] = doc.Components
	}
	if iconsChanged {
		payload["icons"] = doc.Icons
	}
	h.SendProjectEvent(doc.ID, "patch", payload)
}

func (h *SSEHub) BroadcastPatch(source string, doc *types.Doc, ids []string, baseVersion int) {
	if doc == nil {
		return
	}
	nodes := make(map[string]*types.Layer, len(ids))
	for _, id := range ids {
		if n, ok := doc.Nodes[id]; ok {
			nodes[id] = n
		} else {
			nodes[id] = nil
		}
	}

	rcBytes, _ := json.Marshal(doc.RootCss)
	compBytes, _ := json.Marshal(doc.Components)
	iconBytes, _ := json.Marshal(doc.Icons)

	h.mu.Lock()
	b := h.baselineLocked(doc.ID)
	sendRootCss := !bytes.Equal(rcBytes, b.rootCss)
	sendComponents := !bytes.Equal(compBytes, b.components)
	sendIcons := !bytes.Equal(iconBytes, b.icons)
	b.rootCss = rcBytes
	b.components = compBytes
	b.icons = iconBytes
	h.mu.Unlock()

	payload := map[string]any{
		"source":            source,
		"id":                doc.ID,
		"baseVersion":       baseVersion,
		"version":           doc.Version,
		"name":              doc.Name,
		"linkedDesignDocId": doc.LinkedDesignDocID,
		"pages":             doc.Pages,
		"rootId":            doc.RootID,
		"nodes":             nodes,
	}
	if sendRootCss {
		payload["rootCss"] = doc.RootCss
	}
	if sendComponents {
		payload["components"] = doc.Components
	}
	if sendIcons {
		payload["icons"] = doc.Icons
	}
	h.SendProjectEvent(doc.ID, "patch", payload)
}

// CloseAll disconnects all active SSE subscribers (used on shutdown).
func (h *SSEHub) CloseAll() {
	h.mu.Lock()
	all := make([]*SSEClient, 0, len(h.clients))
	for c := range h.clients {
		all = append(all, c)
	}
	h.mu.Unlock()
	for _, c := range all {
		h.RemoveClient(c)
	}
}
