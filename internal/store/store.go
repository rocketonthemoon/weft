// Package store keeps weft's own state in one SQLite file: projects, choices, and later run plans, agents and
// threads. A project's code and git history stay in the project, and secrets in the system's key store.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite" // the SQLite driver, in Go: no C compiler is needed
)

// steps are the changes of the tables, in order. The file remembers in user_version how many have run.
// Never edit a step that was released: add one.
var steps = []string{
	`CREATE TABLE projects (
		id INTEGER PRIMARY KEY,
		folder TEXT NOT NULL UNIQUE,
		name TEXT NOT NULL,
		opened_at INTEGER NOT NULL
	) STRICT;
	CREATE TABLE settings (
		key TEXT PRIMARY KEY,
		value TEXT NOT NULL
	) STRICT, WITHOUT ROWID;`,
	// What the person approved to run, as it was then.
	`CREATE TABLE run_plans (
		project_id INTEGER PRIMARY KEY REFERENCES projects (id) ON DELETE CASCADE,
		plan TEXT NOT NULL,
		approved_at INTEGER NOT NULL
	) STRICT;`,
	// config is JSON without secrets; those are in the system's key store.
	`CREATE TABLE agents (
		id TEXT PRIMARY KEY,
		config TEXT NOT NULL,
		added_at INTEGER NOT NULL
	) STRICT;
	CREATE TABLE threads (
		id TEXT PRIMARY KEY,
		project_id INTEGER NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
		agent TEXT NOT NULL,
		title TEXT NOT NULL,
		updated_at INTEGER NOT NULL,
		body TEXT NOT NULL
	) STRICT;
	CREATE TABLE allowed (
		project_id INTEGER NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
		what TEXT NOT NULL,
		PRIMARY KEY (project_id, what)
	) STRICT, WITHOUT ROWID;
	CREATE INDEX threads_of_project ON threads (project_id, updated_at DESC);`,
	// Notes on pages, which weft no longer has. What people wrote stays here.
	`CREATE TABLE comments (
		id INTEGER PRIMARY KEY,
		project_id INTEGER NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
		page TEXT NOT NULL,
		spot TEXT NOT NULL,
		text TEXT NOT NULL,
		made_at INTEGER NOT NULL,
		solved INTEGER NOT NULL DEFAULT 0
	) STRICT;
	CREATE INDEX comments_of_project ON comments (project_id, id);`,
	// What weft did to files. The contents are beside this file, by their names; '' is no file, '?' is not known yet.
	// An open one was cut off, or still goes on. A path is seen from the project's folder, with /.
	`CREATE TABLE history_ops (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		project_id INTEGER NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
		what TEXT NOT NULL,
		who TEXT NOT NULL,
		made_at INTEGER NOT NULL,
		open INTEGER NOT NULL DEFAULT 1
	) STRICT;
	CREATE TABLE history_files (
		op_id INTEGER NOT NULL REFERENCES history_ops (id) ON DELETE CASCADE,
		path TEXT NOT NULL,
		before TEXT NOT NULL,
		after TEXT NOT NULL,
		mode INTEGER NOT NULL,
		PRIMARY KEY (op_id, path)
	) STRICT, WITHOUT ROWID;
	CREATE INDEX history_of_project ON history_ops (project_id, id);
	CREATE INDEX history_of_file ON history_files (path, op_id);`,
	`ALTER TABLE comments ADD COLUMN made_by TEXT NOT NULL DEFAULT ''`,
	// The thread whose agent started this one.
	`ALTER TABLE threads ADD COLUMN parent TEXT NOT NULL DEFAULT ''`,
	// JSON: which agent has the comment, in which thread, and since when.
	`ALTER TABLE comments ADD COLUMN asked TEXT NOT NULL DEFAULT ''`,
	// What was said in a thread, one by one, so that only what changed is written while an agent works. Threads from before
	// have it in their body until they are saved again.
	`CREATE TABLE thread_entries (
		thread_id TEXT NOT NULL REFERENCES threads (id) ON DELETE CASCADE,
		id INTEGER NOT NULL,
		body TEXT NOT NULL,
		PRIMARY KEY (thread_id, id)
	) STRICT;`,
	// What agents do at set times. body is JSON.
	`CREATE TABLE schedules (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		project_id INTEGER NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
		body TEXT NOT NULL
	) STRICT;
	CREATE INDEX schedules_of_project ON schedules (project_id, id);`,
	// Remote PWA access: settings, paired devices (SHA-256 token hashes only), single-use nonces, and audit preview rows.
	`CREATE TABLE remote_settings (
		key TEXT PRIMARY KEY,
		value TEXT NOT NULL
	) STRICT, WITHOUT ROWID;
	CREATE TABLE remote_devices (
		id TEXT PRIMARY KEY,
		label TEXT NOT NULL,
		token_hash TEXT NOT NULL UNIQUE,
		scope TEXT NOT NULL,
		state TEXT NOT NULL,
		addr TEXT NOT NULL DEFAULT '',
		ua TEXT NOT NULL DEFAULT '',
		created_at INTEGER NOT NULL,
		last_seen INTEGER NOT NULL,
		revoked_at INTEGER NOT NULL DEFAULT 0
	) STRICT;
	CREATE TABLE remote_nonces (
		nonce TEXT PRIMARY KEY,
		device_id TEXT NOT NULL,
		project_id INTEGER NOT NULL,
		thread_id TEXT NOT NULL,
		entry_id INTEGER NOT NULL,
		choice_id TEXT NOT NULL,
		words_sha256 TEXT NOT NULL,
		expires_at INTEGER NOT NULL,
		used_at INTEGER NOT NULL DEFAULT 0
	) STRICT, WITHOUT ROWID;
	CREATE INDEX remote_nonces_thread ON remote_nonces (thread_id, entry_id);
	CREATE TABLE remote_audit (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		ts INTEGER NOT NULL,
		actor TEXT NOT NULL,
		action TEXT NOT NULL,
		target TEXT NOT NULL,
		result TEXT NOT NULL,
		detail TEXT NOT NULL DEFAULT ''
	) STRICT;
	CREATE INDEX remote_audit_ts ON remote_audit (id DESC);`,
	// Variations that an agent shows in the preview, so that the bar to flip them survives a restart. variants is JSON, with
	// the original first; a set belongs to the thread whose agent made it. Its id is also the name in the page's localStorage.
	`CREATE TABLE variation_sets (
		project_id INTEGER NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
		id TEXT NOT NULL,
		thread_id TEXT NOT NULL,
		title TEXT NOT NULL,
		variants TEXT NOT NULL,
		active TEXT NOT NULL,
		updated_at INTEGER NOT NULL,
		PRIMARY KEY (project_id, id)
	) STRICT, WITHOUT ROWID;
	CREATE INDEX variation_sets_of_thread ON variation_sets (thread_id);`,
}

// ErrNewer means that a newer weft wrote the file. This one must not touch it.
var ErrNewer = errors.New("this data was saved by a newer version of weft")

const sqliteBusy = 5

// Store is weft's open state file.
type Store struct {
	db  *sql.DB
	now func() time.Time
}

// Project is a folder the person opened.
type Project struct {
	ID       int64  `json:"id"`
	Folder   string `json:"folder"`
	Name     string `json:"name"`
	OpenedAt int64  `json:"openedAt"` // Unix milliseconds
}

// Open opens the state file, creates it if needed, and brings its tables up to date.
func Open(ctx context.Context, file string) (*Store, error) {
	return open(ctx, file, steps)
}

func open(ctx context.Context, file string, steps []string) (*Store, error) {
	file, err := filepath.Abs(file)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return nil, err
	}
	// Create it first, so that only this user can read it.
	f, err := os.OpenFile(file, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := f.Close(); err != nil {
		return nil, err
	}
	path := filepath.ToSlash(file)
	if path[0] != '/' { // C:/...
		path = "/" + path
	}
	q := url.Values{}
	q.Add("_pragma", "busy_timeout(5000)") // another window may be writing
	q.Add("_pragma", "journal_mode(WAL)")
	q.Add("_pragma", "synchronous(NORMAL)")
	q.Add("_pragma", "foreign_keys(1)")
	q.Set("_txlock", "immediate")
	db, err := sql.Open("sqlite", (&url.URL{Scheme: "file", Path: path, RawQuery: q.Encode()}).String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	s := &Store{db: db, now: time.Now}
	// Another window may be opening the file at the same moment. While one of them switches it to WAL, SQLite
	// refuses the other at once instead of waiting.
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		err = s.upgrade(ctx, file, steps)
		var busy interface{ Code() int }
		if err == nil || !errors.As(err, &busy) || busy.Code()&0xff != sqliteBusy || time.Now().After(end) {
			break
		}
	}
	if err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("open %s: %w", file, err)
	}
	return s, nil
}

func (s *Store) upgrade(ctx context.Context, file string, steps []string) error {
	var have int
	if err := s.db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&have); err != nil {
		return err
	}
	if have > len(steps) {
		return ErrNewer
	}
	if have == len(steps) {
		return nil
	}
	if have > 0 {
		// Keep the file as it was before the change. VACUUM INTO needs a file that isn't there.
		backup := fmt.Sprintf("%s.v%d.bak", file, have)
		if err := os.Remove(backup); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if _, err := s.db.ExecContext(ctx, "VACUUM INTO ?", backup); err != nil {
			return fmt.Errorf("back up: %w", err)
		}
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	// Another window may have upgraded while this one waited for the lock.
	if err := tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&have); err != nil {
		return err
	}
	for ; have < len(steps); have++ {
		if _, err := tx.ExecContext(ctx, steps[have]); err != nil {
			return fmt.Errorf("step %d: %w", have+1, err)
		}
	}
	if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", have)); err != nil {
		return err
	}
	return tx.Commit()
}

// Close closes the file.
func (s *Store) Close() error { return s.db.Close() }

// OpenProject remembers that the person opened folder now.
func (s *Store) OpenProject(ctx context.Context, folder string) (Project, error) {
	folder, err := filepath.Abs(folder)
	if err != nil {
		return Project{}, err
	}
	p := Project{Folder: folder, Name: filepath.Base(folder), OpenedAt: s.now().UnixMilli()}
	err = s.db.QueryRowContext(ctx, `INSERT INTO projects (folder, name, opened_at) VALUES (?, ?, ?)
		ON CONFLICT (folder) DO UPDATE SET opened_at = excluded.opened_at
		RETURNING id, name`, p.Folder, p.Name, p.OpenedAt).Scan(&p.ID, &p.Name)
	return p, err
}

// Projects lists the known projects, the last opened first.
func (s *Store) Projects(ctx context.Context) ([]Project, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id, folder, name, opened_at FROM projects ORDER BY opened_at DESC, id DESC")
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	list := []Project{}
	for rows.Next() {
		var p Project
		if err := rows.Scan(&p.ID, &p.Folder, &p.Name, &p.OpenedAt); err != nil {
			return nil, err
		}
		list = append(list, p)
	}
	return list, rows.Err()
}

// ApproveRunPlan remembers the plan (JSON) that the person approved for a project.
func (s *Store) ApproveRunPlan(ctx context.Context, project int64, plan string) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO run_plans (project_id, plan, approved_at) VALUES (?, ?, ?)
		ON CONFLICT (project_id) DO UPDATE SET plan = excluded.plan, approved_at = excluded.approved_at`, project, plan, s.now().UnixMilli())
	return err
}

// ApprovedRunPlan returns the plan that was approved, or "" if there is none.
func (s *Store) ApprovedRunPlan(ctx context.Context, project int64) (plan string, err error) {
	err = s.db.QueryRowContext(ctx, "SELECT plan FROM run_plans WHERE project_id = ?", project).Scan(&plan)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return plan, err
}

// Agents lists the agents that the person added, as JSON, the first added first.
func (s *Store) Agents(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT config FROM agents ORDER BY added_at, id")
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var list []string
	for rows.Next() {
		var c string
		if err := rows.Scan(&c); err != nil {
			return nil, err
		}
		list = append(list, c)
	}
	return list, rows.Err()
}

// SaveAgent adds or changes an agent.
func (s *Store) SaveAgent(ctx context.Context, id, config string) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO agents (id, config, added_at) VALUES (?, ?, ?)
		ON CONFLICT (id) DO UPDATE SET config = excluded.config`, id, config, s.now().UnixMilli())
	return err
}

// RemoveAgent forgets an agent. Its threads stay readable.
func (s *Store) RemoveAgent(ctx context.Context, id string) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM agents WHERE id = ?", id)
	return err
}

// Thread is a conversation with an agent. Body is JSON that only package agent reads.
type Thread struct {
	ID, Agent, Title string
	Parent           string // the thread whose agent started it, or ""
	Updated          int64  // Unix milliseconds
	Body             string
	Goal             string        // read from Body, "" for none
	Entries          []ThreadEntry // to save: the ones that are new or changed
}

// ThreadEntry is one thing in a thread. Body is JSON that only package agent reads.
type ThreadEntry struct {
	ID   int
	Body string
}

// Threads lists the threads of a project without their bodies, the last used first.
func (s *Store) Threads(ctx context.Context, project int64) ([]Thread, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id, agent, title, updated_at, parent, coalesce(CASE WHEN json_valid(body) THEN json_extract(body, '$.goal') END, '') FROM threads WHERE project_id = ? ORDER BY updated_at DESC, id", project)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var list []Thread
	for rows.Next() {
		var t Thread
		if err := rows.Scan(&t.ID, &t.Agent, &t.Title, &t.Updated, &t.Parent, &t.Goal); err != nil {
			return nil, err
		}
		list = append(list, t)
	}
	return list, rows.Err()
}

// ThreadBody reads the contents of a thread.
func (s *Store) ThreadBody(ctx context.Context, id string) (body string, err error) {
	err = s.db.QueryRowContext(ctx, "SELECT body FROM threads WHERE id = ?", id).Scan(&body)
	return body, err
}

// ThreadEntries reads what is in a thread, in its order.
func (s *Store) ThreadEntries(ctx context.Context, id string) ([]ThreadEntry, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id, body FROM thread_entries WHERE thread_id = ? ORDER BY id", id)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var list []ThreadEntry
	for rows.Next() {
		var e ThreadEntry
		if err := rows.Scan(&e.ID, &e.Body); err != nil {
			return nil, err
		}
		list = append(list, e)
	}
	return list, rows.Err()
}

// SaveThread saves a thread of a project. Entries that are not given stay as they are.
func (s *Store) SaveThread(ctx context.Context, project int64, t Thread) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `INSERT INTO threads (id, project_id, agent, title, updated_at, body, parent) VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (id) DO UPDATE SET title = excluded.title, updated_at = excluded.updated_at, body = excluded.body`,
		t.ID, project, t.Agent, t.Title, t.Updated, t.Body, t.Parent); err != nil {
		return err
	}
	if len(t.Entries) == 1 {
		e := t.Entries[0]
		if _, err := tx.ExecContext(ctx, `INSERT INTO thread_entries (thread_id, id, body) VALUES (?, ?, ?)
			ON CONFLICT (thread_id, id) DO UPDATE SET body = excluded.body`, t.ID, e.ID, e.Body); err != nil {
			return err
		}
	} else if len(t.Entries) > 1 {
		stmt, err := tx.PrepareContext(ctx, `INSERT INTO thread_entries (thread_id, id, body) VALUES (?, ?, ?)
			ON CONFLICT (thread_id, id) DO UPDATE SET body = excluded.body`)
		if err != nil {
			return err
		}
		for _, e := range t.Entries {
			if _, err := stmt.ExecContext(ctx, t.ID, e.ID, e.Body); err != nil {
				_ = stmt.Close()
				return err
			}
		}
		if err := stmt.Close(); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// RemoveThread deletes a thread.
func (s *Store) RemoveThread(ctx context.Context, id string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	// The variations of a thread go with it.
	if _, err := tx.ExecContext(ctx, "DELETE FROM variation_sets WHERE thread_id = ?", id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM threads WHERE id = ?", id); err != nil {
		return err
	}
	return tx.Commit()
}

// Allow remembers that agents may always do this in a project.
func (s *Store) Allow(ctx context.Context, project int64, what string) error {
	_, err := s.db.ExecContext(ctx, "INSERT INTO allowed (project_id, what) VALUES (?, ?) ON CONFLICT DO NOTHING", project, what)
	return err
}

// Disallow takes that back.
func (s *Store) Disallow(ctx context.Context, project int64, what string) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM allowed WHERE project_id = ? AND what = ?", project, what)
	return err
}

// Allowed lists what agents may always do in a project.
func (s *Store) Allowed(ctx context.Context, project int64) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT what FROM allowed WHERE project_id = ? ORDER BY what", project)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	list := []string{}
	for rows.Next() {
		var w string
		if err := rows.Scan(&w); err != nil {
			return nil, err
		}
		list = append(list, w)
	}
	return list, rows.Err()
}

// SetSetting saves a choice. Never a secret.
func (s *Store) SetSetting(ctx context.Context, key, value string) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO settings (key, value) VALUES (?, ?)
		ON CONFLICT (key) DO UPDATE SET value = excluded.value`, key, value)
	return err
}

// Setting reads a choice; ok is false if it was never made.
func (s *Store) Setting(ctx context.Context, key string) (value string, ok bool, err error) {
	err = s.db.QueryRowContext(ctx, "SELECT value FROM settings WHERE key = ?", key).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	return value, err == nil, err
}
