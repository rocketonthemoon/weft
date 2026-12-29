package agent

import (
	"context"
	"maps"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/rocketonthemoon/weft/internal/history"
	"github.com/rocketonthemoon/weft/internal/restore"
)

const saveEvery = 2 * time.Second

// work is what is saved of a turn while it runs. If it is still there when the thread is opened, weft did not get to
// the end of the turn: it was killed, or the computer went off.
type work struct {
	Turn    int                      `json:"turn"`
	Before  string                   `json:"before"`
	Touched []string                 `json:"touched,omitempty"`
	Kept    map[string]restore.Entry `json:"kept,omitempty"`
	Ran     bool                     `json:"ran,omitempty"`
	Seen    int64                    `json:"seen"` // when weft was still there
}

func (t *thread) work() *work {
	if t.cut != nil {
		return t.cut
	}
	if !t.inTurn {
		return nil
	}
	var kept map[string]restore.Entry
	if len(t.kept) > 0 {
		kept = maps.Clone(t.kept)
	}
	return &work{t.turn, t.before, slices.Sorted(maps.Keys(t.touched)), kept, t.ran, time.Now().UnixMilli()}
}

// touch notes files that an agent is about to change, before it does. m.mu is held.
func (m *Manager) touch(t *thread, ran bool, paths ...string) {
	news := ran && !t.ran
	t.ran = t.ran || ran
	for _, p := range paths {
		news = news || !t.touched[p]
		t.touched[p] = true
	}
	if news && t.inTurn {
		m.save(t)
	}
}

// keepSaving saves a thread again and again during a turn, until done.
func (m *Manager) keepSaving(t *thread, done <-chan struct{}) {
	tick := time.NewTicker(saveEvery)
	defer tick.Stop()
	for {
		select {
		case <-done:
			return
		case <-tick.C:
			m.mu.Lock()
			if t.inTurn {
				m.save(t)
			}
			m.mu.Unlock()
		}
	}
}

// ready finds out what a turn did that was cut off, before anything else happens to its thread.
func (m *Manager) ready(ctx context.Context, id string) error {
	m.mu.Lock()
	t, err := m.find(id)
	cut := err == nil && t.cut != nil
	m.mu.Unlock()
	if !cut {
		return err
	}
	m.files.Lock()
	defer m.files.Unlock()
	m.mu.Lock()
	w := t.cut
	m.mu.Unlock()
	if w == nil { // somebody was faster
		return nil
	}
	list, late, problem := m.since(context.WithoutCancel(ctx), w)

	m.mu.Lock()
	defer m.mu.Unlock()
	t.cut = nil
	t.turn, t.ran = w.Turn, w.Ran
	clear(t.touched)
	for _, p := range w.Touched {
		t.touched[p] = true
	}
	clear(t.kept)
	if len(w.Kept) > 0 {
		if t.kept == nil {
			t.kept = map[string]restore.Entry{}
		}
		maps.Copy(t.kept, w.Kept)
	}
	for _, e := range t.entries {
		if e.Tool != nil && (e.Tool.Status == "pending" || e.Tool.Status == "in_progress") {
			e.Tool.Status, e.Tool.Choices, e.Tool.Always = "stopped", nil, ""
			m.entryChanged(t, e)
		}
	}
	said := "weft was closed while the agent worked, so its answer stops here. "
	if problem != nil {
		said += "weft can't tell which files it changed: " + problem.Error()
	} else {
		if w.Before != "" {
			// What somebody changed later is not the agent's. What the agent did to such a file before stays known.
			mine := []restore.Change{}
			for _, c := range list {
				if late[c.Path] {
					old, ok := t.changes[w.Turn][c.Path]
					if !ok {
						continue
					}
					c = old
				}
				mine = append(mine, c)
			}
			m.own(t, w.Turn, mine)
		}
		clear(t.kept)
		switch n := len(t.changes[w.Turn]); n {
		case 0:
			said += "It had not changed any file."
		default:
			said += "It had changed " + files(n) + ", which you can look at, keep or undo as always."
		}
	}
	t.tell = append(t.tell, "weft was closed while you worked, so your last answer was cut off.")
	m.note(t, said)
	m.save(t)
	return nil
}

// since tells what changed since a turn began, and which of it only after weft was gone.
func (m *Manager) since(ctx context.Context, w *work) (list []restore.Change, late map[string]bool, err error) {
	if w.Before == "" {
		return nil, nil, nil
	}
	if err := m.openUndo(ctx); err != nil {
		return nil, nil, err
	}
	now, err := m.undo.Take(ctx)
	if err != nil {
		return nil, nil, err
	}
	if list, _, err = m.undo.Changes(ctx, w.Before, now); err != nil {
		return nil, nil, err
	}
	late = map[string]bool{}
	end := time.UnixMilli(w.Seen).Add(5 * saveEvery)
	for _, c := range list {
		late[c.Path] = m.changedAt(c.Path).After(end)
	}
	return list, late, nil
}

// write puts files back through the history: if weft is stopped in the middle, the rest can still be done.
func (m *Manager) write(ctx context.Context, was, to map[string]restore.Entry) error {
	mode := func(e restore.Entry) string { s, _, _ := strings.Cut(string(e), " "); return s }
	// All texts are asked for in a few goes: to start git for each file is what takes long.
	sums := map[restore.Entry]string{"": ""}
	ask := func(list map[string]restore.Entry, use func([]string) ([]string, error)) error {
		var all []restore.Entry
		for p, e := range list {
			if _, ok := sums[e]; !ok && mode(e) != "120000" && mode(was[p]) != "120000" && mode(to[p]) != "120000" {
				sums[e] = ""
				all = append(all, e)
			}
		}
		slices.Sort(all)
		for some := range slices.Chunk(all, atOnce) {
			texts, err := m.undo.Texts(ctx, some, 1<<20)
			if err != nil {
				return err
			}
			var small []restore.Entry
			var list []string
			for _, e := range some {
				if text, ok := texts[e]; ok {
					small, list = append(small, e), append(list, text)
					continue
				}
				text, err := m.undo.Text(ctx, e) // a large one, by itself
				if err != nil {
					return err
				}
				name, err := use([]string{text})
				if err != nil {
					return err
				}
				sums[e] = name[0]
			}
			names, err := use(list)
			if err != nil {
				return err
			}
			for i, e := range small {
				sums[e] = names[i]
			}
		}
		return nil
	}
	if err := ask(to, m.Book.KeepAll); err != nil {
		return err
	}
	// What the files hold now is kept by the history itself. Here it must only be known.
	if err := ask(was, func(texts []string) (out []string, err error) {
		for _, text := range texts {
			out = append(out, history.SumOf([]byte(text)))
		}
		return out, nil
	}); err != nil {
		return err
	}
	edits, byGit, links := []history.Edit{}, map[string]restore.Entry{}, map[string]restore.Entry{}
	for _, p := range slices.Sorted(maps.Keys(to)) {
		a, b := was[p], to[p]
		if mode(a) == "120000" || mode(b) == "120000" {
			links[p] = b
			continue
		}
		e := history.Edit{Path: p, Was: sums[a], To: sums[b], Perm: 0o644}
		if a != "" && b != "" && mode(a) != mode(b) { // only git knows how to change whether it can be run
			e.To, byGit[p] = history.Unknown, b
		}
		switch {
		case mode(b) == "100755":
			e.Perm = 0o755
		case strings.HasPrefix(path.Base(p), ".env"):
			e.Perm = 0o600
		}
		edits = append(edits, e)
	}
	wctx := context.WithoutCancel(ctx)
	var during func() error
	if len(byGit) > 0 {
		during = func() error { return m.undo.Put(wctx, byGit) }
	}
	if _, err := m.Book.Do(wctx, "undo", "", edits, during); err != nil {
		return err
	}
	for p, e := range to {
		if e == "" {
			m.undo.Clean(p)
		}
	}
	if len(links) > 0 {
		return m.undo.Put(wctx, links)
	}
	return nil
}
