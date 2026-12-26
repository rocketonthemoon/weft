package store

import "context"

// Usage is what agents used on a day in a project. What an agent does not tell is 0.
type Usage struct {
	Day      string  `json:"day"` // as 2026-12-26, where the person is
	Project  int64   `json:"project"`
	Name     string  `json:"name"` // of the project; "" once it is gone
	Agent    string  `json:"agent"`
	Model    string  `json:"model"`
	Turns    int64   `json:"turns"`
	Ms       int64   `json:"ms"`     // of work, without the wait for the person
	Waited   int64   `json:"waited"` // for the person
	Told     int64   `json:"told"`   // turns of which the agent told the tokens
	Total    int64   `json:"total"`
	Input    int64   `json:"input"`
	Output   int64   `json:"output"`
	Read     int64   `json:"read"`    // from the agent's cache
	Written  int64   `json:"written"` // to it
	Cost     float64 `json:"cost"`
	Currency string  `json:"currency"`
}

// AddUsage adds what one turn used.
func (s *Store) AddUsage(ctx context.Context, u Usage) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO usage (day, project_id, agent, model, currency, turns, ms, waited, told, total, input, output, read, written, cost)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (day, project_id, agent, model, currency) DO UPDATE SET turns = turns + excluded.turns, ms = ms + excluded.ms, waited = waited + excluded.waited,
			told = told + excluded.told, total = total + excluded.total, input = input + excluded.input, output = output + excluded.output, read = read + excluded.read, written = written + excluded.written, cost = cost + excluded.cost`,
		u.Day, u.Project, u.Agent, u.Model, u.Currency, u.Turns, u.Ms, u.Waited, u.Told, u.Total, u.Input, u.Output, u.Read, u.Written, u.Cost)
	return err
}

// Usage lists what was used since a day, the oldest first.
func (s *Store) Usage(ctx context.Context, since string) ([]Usage, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT day, project_id, coalesce(name, ''), agent, model, currency, turns, ms, waited, told, total, input, output, read, written, cost
		FROM usage LEFT JOIN projects ON projects.id = project_id WHERE day >= ? ORDER BY day, project_id, agent, model, currency`, since)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	list := []Usage{}
	for rows.Next() {
		var u Usage
		if err := rows.Scan(&u.Day, &u.Project, &u.Name, &u.Agent, &u.Model, &u.Currency, &u.Turns, &u.Ms, &u.Waited, &u.Told, &u.Total, &u.Input, &u.Output, &u.Read, &u.Written, &u.Cost); err != nil {
			return nil, err
		}
		list = append(list, u)
	}
	return list, rows.Err()
}
