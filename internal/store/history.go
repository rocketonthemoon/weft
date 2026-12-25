package store

import (
	"context"
	"database/sql"
)

// Op is one thing that was done to files of a project.
type Op struct {
	ID    int64
	What  string // "save", "replace", ...
	Who   string // "" for the person, else the agent's name
	Made  int64  // Unix milliseconds
	Open  bool   // it was cut off, or still goes on
	Files []OpFile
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
	for _, f := range files {
		if _, err := tx.ExecContext(ctx, "INSERT INTO history_files (op_id, path, before, after, mode) VALUES (?, ?, ?, ?, ?)", id, f.Path, f.Before, f.After, f.Mode); err != nil {
			return err
		}
	}
	return nil
}

// EndOp closes it with the files that it changed in the end. Without any it is forgotten.
func (s *Store) EndOp(ctx context.Context, id int64, files []OpFile) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if len(files) == 0 {
		_, err = tx.ExecContext(ctx, "DELETE FROM history_ops WHERE id = ?", id)
	} else {
		if _, err = tx.ExecContext(ctx, "DELETE FROM history_files WHERE op_id = ?", id); err == nil {
			err = addFiles(ctx, tx, id, files)
		}
		if err == nil {
			_, err = tx.ExecContext(ctx, "UPDATE history_ops SET open = 0 WHERE id = ?", id)
		}
	}
	if err != nil {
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
	return s.ops(ctx, "o.project_id = ? AND o.open = 0 AND f.path = ?", project, path)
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

// ClearHistory forgets all that was done to files of a project.
func (s *Store) ClearHistory(ctx context.Context, project int64) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM history_ops WHERE project_id = ?", project)
	return err
}
