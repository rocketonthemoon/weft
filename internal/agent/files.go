package agent

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/rocketonthemoon/weft/internal/restore"
)

const (
	working   = Refused("The agent is still working. Stop it first, or wait until it is done.")
	otherView = Refused("The file has changed since you looked. Look at it again first.")
	maxText   = 2 << 20
)

// look finds out what a turn changed so far.
//
// A turn owns a file if its agent said that it changes it. If it also ran something that can change any file, such as
// a command, it owns everything that changed and that no other thread owns. So what the person changes in the meantime
// stays theirs, except while commands run, when nobody can tell.
func (m *Manager) look(t *thread) error {
	m.files.Lock()
	defer m.files.Unlock()
	ctx := context.Background()
	m.mu.Lock()
	id, before, over := t.turn, t.before, !t.inTurn
	m.mu.Unlock()
	if over { // a look that comes late: what changed since then is the person's
		return nil
	}
	if before == "" {
		return nil // the next turn has begun, and has not changed anything yet
	}
	if m.looking != nil {
		m.looking()
	}
	now, err := m.undo.Take(ctx)
	if err != nil {
		return err
	}
	list, lost, err := m.undo.Changes(ctx, before, now)
	if err != nil {
		return err
	}
	m.mu.Lock()
	if t.turn != id || !t.inTurn { // the turn ended meanwhile, and looked by itself at its end
		m.mu.Unlock()
		return nil
	}
	t.lastTree = now
	t.lost = slices.DeleteFunc(lost, func(p string) bool {
		return !t.ran && !t.touched[p] && !(strings.HasSuffix(p, "/") && slices.ContainsFunc(slices.Collect(maps.Keys(t.touched)), func(f string) bool { return strings.HasPrefix(f, p) }))
	})
	m.own(t, id, list)
	m.mu.Unlock()
	m.count(ctx, t)
	return nil
}

// own notes what a turn changed, out of all that changed since it began. m.mu is held.
func (m *Manager) own(t *thread, id int, list []restore.Change) {
	turn := t.changes[id]
	if turn == nil {
		turn = map[string]restore.Change{}
	}
	seen := map[string]bool{}
	for _, c := range list {
		if !t.touched[c.Path] {
			other := slices.ContainsFunc(m.threads, func(o *thread) bool { return o != t && o.touched[c.Path] && (o.inTurn || o.endedAt.After(t.began)) })
			if !t.ran || other {
				continue
			}
		}
		seen[c.Path] = true
		if kept, ok := t.kept[c.Path]; ok {
			if c.New == kept {
				continue
			}
			delete(t.kept, c.Path)
			turn[c.Path] = c
			t.setPending(restore.Change{Path: c.Path, Old: kept, New: c.New})
			continue
		}
		p, waits := t.pending[c.Path]
		if _, again := turn[c.Path]; !waits || (!again && p.New != c.Old) {
			// If the person changed the file between two turns, rejecting must not lose that: it goes back to theirs.
			p = restore.Change{Path: c.Path, Old: c.Old}
		}
		p.New = c.New
		turn[c.Path] = c
		t.setPending(p)
	}
	for path, c := range turn {
		if !seen[path] { // the agent took it back itself
			delete(turn, path)
			if kept, ok := t.kept[path]; ok {
				delete(t.kept, path)
				if c.Old != kept {
					t.setPending(restore.Change{Path: path, Old: kept, New: c.Old})
				}
			} else if p, ok := t.pending[path]; ok {
				p.New = c.Old
				t.setPending(p)
			}
		}
	}
	if len(turn) > 0 {
		t.changes[id] = turn
	} else {
		delete(t.changes, id)
	}
	m.markUndo(t)
}

func (t *thread) setPending(p restore.Change) {
	if p.Old == p.New {
		delete(t.pending, p.Path)
	} else {
		t.pending[p.Path] = p
	}
}

// markUndo sets which requests can be undone.
func (m *Manager) markUndo(t *thread) {
	for _, e := range t.entries {
		if can := len(t.changes[e.ID]) > 0; e.Type == "user" && e.Undo != can {
			e.Undo = can
			m.entryChanged(t, e)
		}
	}
}

// lookSoon looks after a tool that may have changed something, while the turn goes on. m.mu is held.
func (m *Manager) lookSoon(t *thread) {
	if t.refresh || !t.inTurn || t.before == "" || m.closed {
		return
	}
	t.refresh = true
	doing := t.doing
	m.turns.Go(func() {
		timer := time.NewTimer(200 * time.Millisecond)
		defer timer.Stop()
		if doing != nil {
			select {
			case <-timer.C:
			case <-doing.Done():
				m.mu.Lock()
				t.refresh = false
				m.mu.Unlock()
				return
			}
		} else {
			<-timer.C
		}
		m.mu.Lock()
		t.refresh = false
		closed := m.closed || !t.inTurn
		m.mu.Unlock()
		if !closed {
			_ = m.look(t) // the end of the turn looks again and reports what is wrong
		}
	})
}

// count sets the list of changed files with their number of lines.
func (m *Manager) count(ctx context.Context, t *thread) {
	m.mu.Lock()
	pending, before := maps.Clone(t.pending), t.counted
	m.mu.Unlock()
	files, counted := []File{}, map[restore.Change]File{}
	if len(pending) > 0 {
		if err := m.openUndo(ctx); err != nil {
			return
		}
		// This runs after each command of an agent, so only what changed since the last time is compared.
		var fresh []restore.Change
		for _, path := range slices.Sorted(maps.Keys(pending)) {
			c := pending[path]
			if f, ok := before[c]; ok {
				counted[c] = f
			} else {
				fresh = append(fresh, c)
			}
		}
		for some := range slices.Chunk(fresh, atOnce) {
			list, err := m.compareAll(ctx, some)
			for i, c := range some {
				if err == nil {
					counted[c] = list[i].File
				} else if f, err := m.compare(ctx, c.Path, c.Old, c.New); err == nil { // one is missing: the others still count
					counted[c] = f.File
				}
			}
		}
		for _, path := range slices.Sorted(maps.Keys(pending)) {
			if f, ok := counted[pending[path]]; ok {
				files = append(files, f)
			}
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if !maps.Equal(t.pending, pending) {
		return // pending changed while counting; a newer count will update the view
	}
	if !maps.Equal(counted, before) {
		t.head.Look++
	}
	t.counted, t.head.Files = counted, files
	m.headChanged(t)
}

func (m *Manager) compare(ctx context.Context, path string, old, now restore.Entry) (Review, error) {
	list, err := m.compareAll(ctx, []restore.Change{{Path: path, Old: old, New: now}})
	if err != nil {
		return Review{}, err
	}
	return list[0], nil
}

// atOnce is how many files compareAll gets at most: all their texts are in memory together.
const atOnce = 50

func (m *Manager) compareAll(ctx context.Context, list []restore.Change) ([]Review, error) {
	var need []restore.Entry
	for _, c := range list {
		need = append(need, c.Old, c.New)
	}
	texts, err := m.undo.Texts(ctx, need, maxText)
	if err != nil {
		return nil, err
	}
	out := make([]Review, len(list))
	for i, c := range list {
		a, okA := texts[c.Old]
		b, okB := texts[c.New]
		out[i] = review(c.Path, c.Old, c.New, a, b, okA && okB)
	}
	return out, nil
}

// review compares a file as it was, a, with how it is, b. short is false if one of them is too long for that.
func review(path string, old, now restore.Entry, a, b string, short bool) Review {
	sum := sha256.Sum256([]byte(string(old) + "\x00" + string(now)))
	r := Review{File: File{Path: path, Kind: "changed"}, Rev: hex.EncodeToString(sum[:12]), Hunks: []Hunk{}}
	if old == "" {
		r.Kind = "added"
	}
	if now == "" {
		r.Kind = "deleted"
	}
	if !short || strings.Contains(a, "\x00") || strings.Contains(b, "\x00") ||
		strings.HasPrefix(string(old), "120000") || strings.HasPrefix(string(now), "120000") {
		r.Binary = true
		return r
	}
	d := Compare(path, a, b)
	r.Plus, r.Minus, r.Hunks = d.Plus, d.Minus, d.Hunks
	return r
}

func (m *Manager) texts(ctx context.Context, old, now restore.Entry) (a, b string, err error) {
	if a, err = m.undo.Text(ctx, old); err == nil {
		b, err = m.undo.Text(ctx, now)
	}
	return a, b, err
}

// atRest finds a thread for a change to its files, and takes a fresh look at them. m.files is held.
func (m *Manager) atRest(ctx context.Context, id string) (t *thread, now string, err error) {
	m.mu.Lock()
	t, err = m.find(id)
	if err == nil && t.inTurn {
		err = working
	}
	m.mu.Unlock()
	if err == nil {
		err = m.openUndo(ctx)
	}
	if err == nil {
		now, err = m.undo.Take(ctx)
	}
	return t, now, err
}

// Review compares the files of a thread that wait for the person, as they are now.
func (m *Manager) Review(ctx context.Context, id string) ([]Review, error) {
	if err := m.ready(ctx, id); err != nil {
		return nil, err
	}
	m.files.Lock()
	defer m.files.Unlock()
	m.mu.Lock()
	t, err := m.find(id)
	if err != nil {
		m.mu.Unlock()
		return nil, err
	}
	pending := maps.Clone(t.pending)
	m.mu.Unlock()
	out := []Review{}
	if len(pending) == 0 {
		return out, nil
	}
	if err := m.openUndo(ctx); err != nil {
		return nil, err
	}
	now, err := m.undo.Take(ctx)
	if err != nil {
		return nil, err
	}
	paths := slices.Sorted(maps.Keys(pending))
	on, err := m.undo.Entries(ctx, now, paths)
	if err != nil {
		return nil, err
	}
	var changed []restore.Change
	for _, path := range paths {
		if on[path] != pending[path].Old {
			changed = append(changed, restore.Change{Path: path, Old: pending[path].Old, New: on[path]})
		}
	}
	for some := range slices.Chunk(changed, atOnce) {
		list, err := m.compareAll(ctx, some)
		if err != nil {
			return nil, err
		}
		out = append(out, list...)
	}
	for i, r := range out {
		disk := changed[i].New
		if left := pending[r.Path].New; left != disk && !r.Binary {
			theirs, now, err := m.texts(ctx, left, disk)
			if err != nil {
				return nil, err
			}
			Diff{Hunks: r.Hunks}.markYours(theirs, now)
		}
	}
	return out, nil
}

// Keep accepts the changes of a thread to a file, or to all if path is "".
func (m *Manager) Keep(ctx context.Context, id, path string) error {
	if err := m.ready(ctx, id); err != nil {
		return err
	}
	m.files.Lock()
	defer m.files.Unlock()
	m.mu.Lock()
	t, err := m.find(id)
	var paths []string
	var inTurn bool
	if err == nil && t.inTurn {
		inTurn = true
		for p := range t.pending {
			if path == "" || p == path {
				paths = append(paths, p)
			}
		}
	}
	m.mu.Unlock()
	if err != nil {
		return err
	}
	// Record the live disk entries while inTurn so Review and Keep agree even before the next look().
	var disk map[string]restore.Entry
	if inTurn && len(paths) > 0 && m.openUndo(ctx) == nil {
		if now, err := m.undo.Take(ctx); err == nil {
			if on, err := m.undo.Entries(ctx, now, paths); err == nil {
				disk = on
			}
		}
	}
	m.mu.Lock()
	if inTurn && t.inTurn {
		if t.kept == nil {
			t.kept = map[string]restore.Entry{}
		}
		for _, p := range paths {
			c, ok := t.pending[p]
			if !ok {
				continue
			}
			entry := c.New
			if disk != nil {
				entry = disk[p] // absent key == "" means the file was deleted on disk
			}
			t.kept[p] = entry
		}
	}
	maps.DeleteFunc(t.pending, func(p string, _ restore.Change) bool { return path == "" || p == path })
	t.back = nil
	m.save(t)
	m.mu.Unlock()
	m.count(context.WithoutCancel(ctx), t)
	return nil
}

// Reject puts a file, or all if path is "", back to how it was before the agent changed it. Files that somebody
// changed after the agent are left alone and returned.
func (m *Manager) Reject(ctx context.Context, id, path string) (left []string, err error) {
	if err := m.ready(ctx, id); err != nil {
		return nil, err
	}
	m.stopChecks(id) // what they look at is about to change
	m.files.Lock()
	defer m.files.Unlock()
	t, now, err := m.atRest(ctx, id)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	pending := maps.Clone(t.pending)
	back := &rejected{pending: pending, changes: map[int]map[string]restore.Change{}, tell: slices.Clone(t.tell)}
	for turn, set := range t.changes {
		back.changes[turn] = maps.Clone(set)
	}
	m.mu.Unlock()
	was, put := map[string]restore.Entry{}, map[string]restore.Entry{}
	paths := slices.Sorted(maps.Keys(pending))
	if path != "" {
		paths = slices.DeleteFunc(paths, func(p string) bool { return p != path })
	}
	on, err := m.undo.Entries(ctx, now, paths)
	if err != nil {
		return nil, err
	}
	for _, p := range paths {
		disk := on[p]
		if disk != pending[p].New {
			left = append(left, p)
			continue
		}
		was[p], put[p] = disk, pending[p].Old
	}
	back.is, back.was = put, was
	err = m.put(ctx, t, was, put, "The person rejected your changes to ", func() {
		t.back = back
		t.taken()
		if n := len(t.entries); n > 0 {
			m.entryChanged(t, t.entries[n-1])
		}
		m.headChanged(t)
	})
	return left, err
}

// rejected is what Reject did: how the files are since then, how they were, and what was known about them.
type rejected struct {
	is, was map[string]restore.Entry
	pending map[string]restore.Change
	changes map[int]map[string]restore.Change
	tell    []string
}

// Unreject brings back what the person rejected last. They wait for review again. If somebody changed one of the files
// since, nothing is written.
func (m *Manager) Unreject(ctx context.Context, id string) error {
	if err := m.ready(ctx, id); err != nil {
		return err
	}
	m.stopChecks(id) // what they look at is about to change
	m.files.Lock()
	defer m.files.Unlock()
	t, now, err := m.atRest(ctx, id)
	if err != nil {
		return err
	}
	m.mu.Lock()
	b := t.back
	m.mu.Unlock()
	if b == nil {
		return Refused("Something else happened since, so weft can't bring the changes back. Earlier versions are in the History of each file.")
	}
	paths := slices.Sorted(maps.Keys(b.is))
	on, err := m.undo.Entries(ctx, now, paths)
	if err != nil {
		return err
	}
	for _, p := range paths {
		if on[p] != b.is[p] {
			return Refused(p + " changed since then, so weft can't bring the changes back. Earlier versions are in its History.")
		}
	}
	if err := m.write(ctx, b.is, b.was); err != nil {
		return err
	}
	m.mu.Lock()
	t.pending, t.changes, t.tell, t.back = b.pending, b.changes, b.tell, nil
	m.markUndo(t)
	m.save(t)
	m.mu.Unlock()
	m.count(context.WithoutCancel(ctx), t)
	return nil
}

// put writes files and keeps what is known about them right. m.files is held.
func (m *Manager) put(ctx context.Context, t *thread, was, files map[string]restore.Entry, tell string, done func()) error {
	if len(files) == 0 {
		return nil
	}
	if err := m.write(ctx, was, files); err != nil {
		return err
	}
	m.mu.Lock()
	t.back = nil
	if done != nil {
		done()
	}
	for path, e := range files {
		if p, ok := t.pending[path]; ok && p.New == was[path] {
			p.New = e
			t.setPending(p)
		}
		// The last turn that changed the file now ends with this, so that it can still be undone.
		for _, id := range slices.Backward(slices.Sorted(maps.Keys(t.changes))) {
			c, ok := t.changes[id][path]
			if !ok {
				continue
			}
			if c.New == was[path] {
				if c.New = e; c.New == c.Old {
					delete(t.changes[id], path)
				} else {
					t.changes[id][path] = c
				}
			}
			break
		}
	}
	names := slices.Sorted(maps.Keys(files))
	t.tell = append(t.tell, tell+strings.Join(names, ", ")+".")
	m.markUndo(t)
	m.save(t)
	m.mu.Unlock()
	m.count(context.WithoutCancel(ctx), t)
	return nil
}

// Hunk keeps or rejects one place of a file. rev is what the person looked at.
func (m *Manager) Hunk(ctx context.Context, id, path, rev string, n int, keep bool) error {
	if err := m.ready(ctx, id); err != nil {
		return err
	}
	m.files.Lock()
	defer m.files.Unlock()
	t, now, err := m.atRest(ctx, id)
	if err != nil {
		return err
	}
	m.mu.Lock()
	p, ok := t.pending[path]
	m.mu.Unlock()
	if !ok {
		return otherView
	}
	disk, err := m.undo.Entry(ctx, now, path)
	if err != nil {
		return err
	}
	r, err := m.compare(ctx, path, p.Old, disk)
	if err != nil {
		return err
	}
	if r.Rev != rev || n < 0 || n >= len(r.Hunks) {
		return otherView
	}
	if !keep {
		m.stopChecks(id) // what they look at is about to change
	}
	a, b, err := m.texts(ctx, p.Old, disk)
	if err != nil {
		return err
	}
	d := Diff{Hunks: r.Hunks}
	if keep {
		text, to := d.with(a, n), disk
		if text != b {
			like := p.Old
			if like == "" {
				like = disk
			}
			if to, err = m.undo.Save(ctx, like, text); err != nil {
				return err
			}
		}
		m.mu.Lock()
		p.Old = to
		if p.New != disk && to == disk { // all of it is kept, with what the person changed
			p.New = disk
		}
		t.setPending(p)
		t.back = nil
		m.save(t)
		m.mu.Unlock()
		m.count(context.WithoutCancel(ctx), t)
		return nil
	}
	text, to := d.without(a, b, n), p.Old
	if text != a {
		like := disk
		if like == "" {
			like = p.Old
		}
		if to, err = m.undo.Save(ctx, like, text); err != nil {
			return err
		}
	}
	return m.put(ctx, t, map[string]restore.Entry{path: disk}, map[string]restore.Entry{path: to}, "The person rejected a part of your changes to ", nil)
}

// Undo takes back what the agent changed since a request, that one included. Files that somebody else changed since
// are left alone and returned.
func (m *Manager) Undo(ctx context.Context, id string, entry int) (left []string, err error) {
	if err := m.ready(ctx, id); err != nil {
		return nil, err
	}
	m.stopChecks(id) // what they look at is about to change
	m.files.Lock()
	defer m.files.Unlock()
	t, now, err := m.atRest(ctx, id)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	first, last, broken := map[string]restore.Entry{}, map[string]restore.Entry{}, map[string]bool{}
	for _, turn := range slices.Sorted(maps.Keys(t.changes)) {
		if turn < entry {
			continue
		}
		for path, c := range t.changes[turn] {
			if _, ok := first[path]; !ok {
				first[path] = c.Old
			} else if last[path] != c.Old {
				broken[path] = true
			}
			last[path] = c.New
		}
	}
	m.mu.Unlock()
	if len(first) == 0 {
		return nil, Refused("There is nothing to undo there.")
	}
	was, put := map[string]restore.Entry{}, map[string]restore.Entry{}
	paths := slices.Sorted(maps.Keys(first))
	on, err := m.undo.Entries(ctx, now, paths)
	if err != nil {
		return nil, err
	}
	for _, path := range paths {
		disk := on[path]
		if broken[path] || disk != last[path] {
			left = append(left, path)
			continue
		}
		was[path], put[path] = disk, first[path]
	}
	if len(put) == 0 {
		return left, nil
	}
	return left, m.put(ctx, t, was, put, "The person undid your changes to ", func() {
		for turn, set := range t.changes {
			if turn >= entry {
				maps.DeleteFunc(set, func(path string, _ restore.Change) bool { _, ok := put[path]; return ok })
				if len(set) == 0 {
					delete(t.changes, turn)
				}
			}
		}
		t.taken()
		text := "Undid the changes to " + files(len(put)) + "."
		for _, turn := range slices.Sorted(maps.Keys(t.gitAt)) {
			if turn >= entry {
				if t.gitAt[turn] != m.gitNow() {
					text += " Commits and branches made since then are still there."
				}
				break
			}
		}
		m.note(t, text)
	})
}

// gitNow says which branch and commit the project is at, "" if it has no git folder of its own.
func (m *Manager) gitNow() string {
	read := func(name string) string {
		b, _ := os.ReadFile(filepath.Join(m.dir, ".git", filepath.FromSlash(name)))
		return strings.TrimSpace(string(b))
	}
	head := read("HEAD")
	name, is := strings.CutPrefix(head, "ref: ")
	if !is || !filepath.IsLocal(filepath.FromSlash(name)) {
		return head
	}
	at := read(name)
	if at == "" {
		for l := range strings.Lines(read("packed-refs")) {
			if id, ref, _ := strings.Cut(strings.TrimSpace(l), " "); ref == name {
				at = id
			}
		}
	}
	return name + " " + at
}

func files(n int) string {
	if n == 1 {
		return "1 file"
	}
	return fmt.Sprintf("%d files", n)
}
