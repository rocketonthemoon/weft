package store

import "context"

// VariationSet is a set of versions of one element that an agent wrote as real code and shows in the preview. Variants
// is JSON that only package live reads, the original first. The ID is also the name of the choice in the page's
// localStorage, so it is one per project. A set belongs to the thread of the agent that made it.
type VariationSet struct {
	ID, Thread, Title string
	Variants          string // JSON
	Active            string // the id of the version that shows
	Updated           int64  // Unix milliseconds
}

// VariationSets lists those of a project, the oldest first. A thread of "" is any.
func (s *Store) VariationSets(ctx context.Context, project int64, thread string) ([]VariationSet, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, thread_id, title, variants, active, updated_at FROM variation_sets
		WHERE project_id = ? AND (? = '' OR thread_id = ?) ORDER BY updated_at, id`, project, thread, thread)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	list := []VariationSet{}
	for rows.Next() {
		var x VariationSet
		if err := rows.Scan(&x.ID, &x.Thread, &x.Title, &x.Variants, &x.Active, &x.Updated); err != nil {
			return nil, err
		}
		list = append(list, x)
	}
	return list, rows.Err()
}

// SaveVariationSet adds a set or replaces the one with its id. It then belongs to x.Thread.
func (s *Store) SaveVariationSet(ctx context.Context, project int64, x VariationSet) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO variation_sets (project_id, id, thread_id, title, variants, active, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (project_id, id) DO UPDATE SET thread_id = excluded.thread_id, title = excluded.title, variants = excluded.variants,
		active = excluded.active, updated_at = excluded.updated_at`, project, x.ID, x.Thread, x.Title, x.Variants, x.Active, s.now().UnixMilli())
	return err
}

// SelectVariation says which version of a set of the thread shows. It is false if the thread has no such set.
func (s *Store) SelectVariation(ctx context.Context, project int64, thread, set, active string) (bool, error) {
	r, err := s.db.ExecContext(ctx, "UPDATE variation_sets SET active = ?, updated_at = ? WHERE project_id = ? AND thread_id = ? AND id = ?",
		active, s.now().UnixMilli(), project, thread, set)
	if err != nil {
		return false, err
	}
	n, err := r.RowsAffected()
	return n > 0, err
}

// RemoveVariationSets deletes a set of the thread, or all of its sets if set is "". It says how many went.
func (s *Store) RemoveVariationSets(ctx context.Context, project int64, thread, set string) (int64, error) {
	r, err := s.db.ExecContext(ctx, "DELETE FROM variation_sets WHERE project_id = ? AND thread_id = ? AND (? = '' OR id = ?)", project, thread, set, set)
	if err != nil {
		return 0, err
	}
	return r.RowsAffected()
}
