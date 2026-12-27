package store

import "context"

// Schedule is something that an agent does at set times.
type Schedule struct {
	ID   int64
	Body string // JSON
}

// Schedules lists those of a project, the oldest first.
func (s *Store) Schedules(ctx context.Context, project int64) ([]Schedule, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id, body FROM schedules WHERE project_id = ? ORDER BY id", project)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var list []Schedule
	for rows.Next() {
		var x Schedule
		if err := rows.Scan(&x.ID, &x.Body); err != nil {
			return nil, err
		}
		list = append(list, x)
	}
	return list, rows.Err()
}

// SaveSchedule saves one. A new one has the id 0, and gets one.
func (s *Store) SaveSchedule(ctx context.Context, project int64, x Schedule) (int64, error) {
	if x.ID == 0 {
		r, err := s.db.ExecContext(ctx, "INSERT INTO schedules (project_id, body) VALUES (?, ?)", project, x.Body)
		if err != nil {
			return 0, err
		}
		return r.LastInsertId()
	}
	_, err := s.db.ExecContext(ctx, "UPDATE schedules SET body = ? WHERE id = ? AND project_id = ?", x.Body, x.ID, project)
	return x.ID, err
}

// RemoveSchedule deletes one.
func (s *Store) RemoveSchedule(ctx context.Context, project, id int64) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM schedules WHERE id = ? AND project_id = ?", id, project)
	return err
}
