package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// Op is one thing that was done to files of a project.
type Op struct {
	ID    int64
	What  string // "save", "replace", ...
	Who   string // "" for the person, else the agent's name
	Made  int64  // Unix milliseconds
	Open  bool   // it was cut off, or still goes on
	Files []OpFile
	Count int // total files in this Op (populated by OpsOf)
}

// OpFile is what an Op did to one file. Before and After name its contents.
type OpFile struct {
	Path, Before, After string
	Mode                uint32 // of the file before
}

// BeginOp remembers what is about to be done.
func (s *Store) BeginOp(ctx context.Context, project int64, op Op) (id int64, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	if err := tx.QueryRowContext(ctx, "INSERT INTO history_ops (project_id, what, who, made_at) VALUES (?, ?, ?, ?) RETURNING id",
		project, op.What, op.Who, s.now().UnixMilli()).Scan(&id); err != nil {
		return 0, err
	}
	if err := addFiles(ctx, tx, id, op.Files); err != nil {
		return 0, err
	}
	return id, tx.Commit()
}

func addFiles(ctx context.Context, tx *sql.Tx, id int64, files []OpFile) error {
	if len(files) == 0 {
		return nil
	}
	const q = "INSERT INTO history_files (op_id, path, before, after, mode) VALUES (?, ?, ?, ?, ?)"
	if len(files) == 1 {
		f := files[0]
		_, err := tx.ExecContext(ctx, q, id, f.Path, f.Before, f.After, f.Mode)
		return err
	}
	stmt, err := tx.PrepareContext(ctx, q)
	if err != nil {
		return err
	}
	for _, f := range files {
		if _, err := stmt.ExecContext(ctx, id, f.Path, f.Before, f.After, f.Mode); err != nil {
			_ = stmt.Close()
			return err
		}
	}
	return stmt.Close()
}

// EndOp closes it with the files that it changed in the end. Without any it is forgotten.
func (s *Store) EndOp(ctx context.Context, id int64, files []OpFile) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if len(files) == 0 {
		if _, err = tx.ExecContext(ctx, "DELETE FROM history_ops WHERE id = ?", id); err != nil {
			return err
		}
		return tx.Commit()
	}
	rows, err := tx.QueryContext(ctx, "SELECT path, before, after, mode FROM history_files WHERE op_id = ?", id)
	if err != nil {
		return err
	}
	existing := make(map[string]OpFile, len(files))
	for rows.Next() {
		var f OpFile
		if err := rows.Scan(&f.Path, &f.Before, &f.After, &f.Mode); err != nil {
			_ = rows.Close()
			return err
		}
		existing[f.Path] = f
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	var upd, ins, del *sql.Stmt
	closeStmts := func() error {
		var e error
		for _, st := range []*sql.Stmt{upd, ins, del} {
			if st != nil {
				e = errors.Join(e, st.Close())
			}
		}
		upd, ins, del = nil, nil, nil
		return e
	}
	defer func() { _ = closeStmts() }()
	for _, f := range files {
		if cur, ok := existing[f.Path]; ok {
			delete(existing, f.Path)
			if cur == f {
				continue
			}
			if upd == nil {
				upd, err = tx.PrepareContext(ctx, "UPDATE history_files SET before = ?, after = ?, mode = ? WHERE op_id = ? AND path = ?")
				if err != nil {
					return err
				}
			}
			if _, err = upd.ExecContext(ctx, f.Before, f.After, f.Mode, id, f.Path); err != nil {
				return err
			}
		} else {
			if ins == nil {
				ins, err = tx.PrepareContext(ctx, "INSERT INTO history_files (op_id, path, before, after, mode) VALUES (?, ?, ?, ?, ?)")
				if err != nil {
					return err
				}
			}
			if _, err = ins.ExecContext(ctx, id, f.Path, f.Before, f.After, f.Mode); err != nil {
				return err
			}
		}
	}
	if len(existing) > 0 {
		del, err = tx.PrepareContext(ctx, "DELETE FROM history_files WHERE op_id = ? AND path = ?")
		if err != nil {
			return err
		}
		for p := range existing {
			if _, err = del.ExecContext(ctx, id, p); err != nil {
				return err
			}
		}
	}
	if err = closeStmts(); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE history_ops SET open = 0 WHERE id = ?", id); err != nil {
		return err
	}
	return tx.Commit()
}

// Op reads one of a project. ok is false if there is none.
func (s *Store) Op(ctx context.Context, project, id int64) (op Op, ok bool, err error) {
	list, err := s.ops(ctx, "o.project_id = ? AND o.id = ?", project, id)
	if err != nil || len(list) == 0 {
		return Op{}, false, err
	}
	return list[0], true, nil
}

// OpenOps lists what was cut off, the oldest first.
func (s *Store) OpenOps(ctx context.Context, project int64) ([]Op, error) {
	return s.ops(ctx, "o.project_id = ? AND o.open = 1", project)
}

// OpsOf lists what was done to one file, the oldest first. Files holds only this file.
func (s *Store) OpsOf(ctx context.Context, project int64, path string) ([]Op, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT o.id, o.what, o.who, o.made_at, o.open, f.path, f.before, f.after, f.mode,
		(SELECT count(*) FROM history_files WHERE op_id = o.id)
		FROM history_ops o JOIN history_files f ON f.op_id = o.id
		WHERE o.project_id = ? AND o.open = 0 AND f.path = ? ORDER BY o.id, f.path`, project, path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	list := []Op{}
	for rows.Next() {
		var o Op
		var f OpFile
		if err := rows.Scan(&o.ID, &o.What, &o.Who, &o.Made, &o.Open, &f.Path, &f.Before, &f.After, &f.Mode, &o.Count); err != nil {
			return nil, err
		}
		o.Files = []OpFile{f}
		list = append(list, o)
	}
	return list, rows.Err()
}

func (s *Store) ops(ctx context.Context, where string, args ...any) ([]Op, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT o.id, o.what, o.who, o.made_at, o.open, f.path, f.before, f.after, f.mode
		FROM history_ops o JOIN history_files f ON f.op_id = o.id WHERE `+where+" ORDER BY o.id, f.path", args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	list := []Op{}
	for rows.Next() {
		var o Op
		var f OpFile
		if err := rows.Scan(&o.ID, &o.What, &o.Who, &o.Made, &o.Open, &f.Path, &f.Before, &f.After, &f.Mode); err != nil {
			return nil, err
		}
		if n := len(list); n == 0 || list[n-1].ID != o.ID {
			list = append(list, o)
		}
		last := &list[len(list)-1]
		last.Files = append(last.Files, f)
	}
	return list, rows.Err()
}

// OpFiles counts the files of an Op.
func (s *Store) OpFiles(ctx context.Context, id int64) (n int, err error) {
	err = s.db.QueryRowContext(ctx, "SELECT count(*) FROM history_files WHERE op_id = ?", id).Scan(&n)
	return n, err
}

// GoneFiles lists files that something deleted and nothing brought back, the last first.
func (s *Store) GoneFiles(ctx context.Context, project int64, most int) ([]OpFile, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT f.path, f.before FROM history_files f JOIN (
			SELECT f.path AS path, max(o.id) AS id FROM history_ops o JOIN history_files f ON f.op_id = o.id
			WHERE o.project_id = ? AND o.open = 0 GROUP BY f.path
		) last ON last.path = f.path AND last.id = f.op_id
		JOIN history_ops o ON o.id = f.op_id
		WHERE f.after = '' AND o.what != 'rename' ORDER BY f.op_id DESC, f.path LIMIT ?`, project, most)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	list := []OpFile{}
	for rows.Next() {
		var f OpFile
		if err := rows.Scan(&f.Path, &f.Before); err != nil {
			return nil, err
		}
		list = append(list, f)
	}
	return list, rows.Err()
}

// JoinSave makes one entry of two savings of a file that follow within a short time, the way editors do it. id is the later one.
func (s *Store) JoinSave(ctx context.Context, project, id int64, path string, within time.Duration) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var last int64
	var before string
	var mode uint32
	// Only the entry right before it, and only if it was a saving of this one file by the person.
	err = tx.QueryRowContext(ctx, `SELECT o.id, f.before, f.mode FROM history_ops o JOIN history_files f ON f.op_id = o.id
		JOIN history_files n ON n.op_id = ? AND n.path = f.path
		WHERE o.id = (SELECT max(o.id) FROM history_ops o JOIN history_files f ON f.op_id = o.id WHERE o.project_id = ? AND f.path = ? AND o.id < ?)
			AND f.path = ? AND o.what = 'save' AND o.who = '' AND o.open = 0 AND o.made_at >= ? AND f.after = n.before AND f.before != n.after
			AND (SELECT count(*) FROM history_files WHERE op_id = o.id) = 1`,
		id, project, path, id, path, s.now().Add(-within).UnixMilli()).Scan(&last, &before, &mode)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	} else if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE history_files SET before = ?, mode = ? WHERE op_id = ? AND path = ?", before, mode, id, path); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM history_ops WHERE id = ?", last); err != nil {
		return err
	}
	return tx.Commit()
}

// TrimHistory forgets all but the last entries of each file, and tells which contents are still named. What was cut off stays.
func (s *Store) TrimHistory(ctx context.Context, project int64, most int) (map[string]bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `DELETE FROM history_files WHERE (op_id, path) IN (SELECT op_id, path FROM (
			SELECT f.op_id, f.path, row_number() OVER (PARTITION BY f.path ORDER BY f.op_id DESC) AS n
			FROM history_ops o JOIN history_files f ON f.op_id = o.id WHERE o.project_id = ? AND o.open = 0) WHERE n > ?)`, project, most); err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM history_ops WHERE project_id = ? AND open = 0 AND NOT EXISTS (SELECT 1 FROM history_files WHERE op_id = id)", project); err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT f.before FROM history_ops o JOIN history_files f ON f.op_id = o.id WHERE o.project_id = ?
		UNION SELECT f.after FROM history_ops o JOIN history_files f ON f.op_id = o.id WHERE o.project_id = ?`, project, project)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	named := map[string]bool{}
	for rows.Next() {
		var sum string
		if err := rows.Scan(&sum); err != nil {
			return nil, err
		}
		named[sum] = true
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, err
	}
	return named, tx.Commit()
}

// ClearHistory forgets all that was done to files of a project.
func (s *Store) ClearHistory(ctx context.Context, project int64) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM history_ops WHERE project_id = ?", project)
	return err
}
