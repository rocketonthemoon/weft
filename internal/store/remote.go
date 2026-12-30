package store

import (
	"context"
	"database/sql"
	"errors"
)

// RemoteDevice is a paired remote device stored in SQLite. TokenHash is always the lowercase hex SHA-256 digest of the
// random 256-bit bearer/cookie token; the raw token is never persisted.
type RemoteDevice struct {
	ID        string
	Label     string
	TokenHash string
	Scope     string // read, approve, prompt
	State     string // active, revoked
	Addr      string
	UA        string
	CreatedAt int64 // Unix milliseconds
	LastSeen  int64 // Unix milliseconds
	RevokedAt int64 // Unix milliseconds, 0 if active
}

// RemoteNonce is a single-use approval token bound to one device, project, thread, entry, choice, and normalized prompt hash.
type RemoteNonce struct {
	Nonce       string
	DeviceID    string
	ProjectID   int64
	ThreadID    string
	EntryID     int
	ChoiceID    string
	WordsSHA256 string
	ExpiresAt   int64 // Unix milliseconds
	UsedAt      int64 // Unix milliseconds, 0 if unused
}

// RemoteAuditRow is one audit preview entry stored in SQLite.
type RemoteAuditRow struct {
	ID     int64
	TS     int64 // Unix milliseconds
	Actor  string
	Action string
	Target string
	Result string
	Detail string
}

// SetRemoteSetting saves a remote control preference or state flag.
func (s *Store) SetRemoteSetting(ctx context.Context, key, value string) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO remote_settings (key, value) VALUES (?, ?)
		ON CONFLICT (key) DO UPDATE SET value = excluded.value`, key, value)
	return err
}

// RemoteSetting reads a remote control preference or state flag.
func (s *Store) RemoteSetting(ctx context.Context, key string) (value string, ok bool, err error) {
	err = s.db.QueryRowContext(ctx, "SELECT value FROM remote_settings WHERE key = ?", key).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	return value, err == nil, err
}

// SaveRemoteDevice inserts or updates a paired remote device record.
func (s *Store) SaveRemoteDevice(ctx context.Context, d RemoteDevice) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO remote_devices (id, label, token_hash, scope, state, addr, ua, created_at, last_seen, revoked_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (id) DO UPDATE SET
			label = excluded.label,
			token_hash = excluded.token_hash,
			scope = excluded.scope,
			state = excluded.state,
			addr = excluded.addr,
			ua = excluded.ua,
			last_seen = excluded.last_seen,
			revoked_at = excluded.revoked_at`,
		d.ID, d.Label, d.TokenHash, d.Scope, d.State, d.Addr, d.UA, d.CreatedAt, d.LastSeen, d.RevokedAt)
	return err
}

// RemoteDeviceByTokenHash returns an active paired device matching tokenHash, or (RemoteDevice{}, false, nil).
func (s *Store) RemoteDeviceByTokenHash(ctx context.Context, tokenHash string) (RemoteDevice, bool, error) {
	var d RemoteDevice
	err := s.db.QueryRowContext(ctx, `SELECT id, label, token_hash, scope, state, addr, ua, created_at, last_seen, revoked_at
		FROM remote_devices
		WHERE token_hash = ? AND state = 'active' AND revoked_at = 0`, tokenHash).
		Scan(&d.ID, &d.Label, &d.TokenHash, &d.Scope, &d.State, &d.Addr, &d.UA, &d.CreatedAt, &d.LastSeen, &d.RevokedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return RemoteDevice{}, false, nil
	}
	return d, err == nil, err
}

// RemoteDeviceByID returns a remote device by its ID regardless of state.
func (s *Store) RemoteDeviceByID(ctx context.Context, id string) (RemoteDevice, bool, error) {
	var d RemoteDevice
	err := s.db.QueryRowContext(ctx, `SELECT id, label, token_hash, scope, state, addr, ua, created_at, last_seen, revoked_at
		FROM remote_devices WHERE id = ?`, id).
		Scan(&d.ID, &d.Label, &d.TokenHash, &d.Scope, &d.State, &d.Addr, &d.UA, &d.CreatedAt, &d.LastSeen, &d.RevokedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return RemoteDevice{}, false, nil
	}
	return d, err == nil, err
}

// RemoteDevices lists all active remote devices (newest first).
func (s *Store) RemoteDevices(ctx context.Context) ([]RemoteDevice, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, label, token_hash, scope, state, addr, ua, created_at, last_seen, revoked_at
		FROM remote_devices
		WHERE state = 'active' AND revoked_at = 0
		ORDER BY created_at DESC, id`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	list := []RemoteDevice{}
	for rows.Next() {
		var d RemoteDevice
		if err := rows.Scan(&d.ID, &d.Label, &d.TokenHash, &d.Scope, &d.State, &d.Addr, &d.UA, &d.CreatedAt, &d.LastSeen, &d.RevokedAt); err != nil {
			return nil, err
		}
		list = append(list, d)
	}
	return list, rows.Err()
}

// SetRemoteDeviceScope updates the scope of an active paired device.
func (s *Store) SetRemoteDeviceScope(ctx context.Context, id, scope string) (bool, error) {
	res, err := s.db.ExecContext(ctx, `UPDATE remote_devices SET scope = ? WHERE id = ? AND state = 'active' AND revoked_at = 0`, scope, id)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// TouchRemoteDevice updates last_seen for an active device.
func (s *Store) TouchRemoteDevice(ctx context.Context, id string, ts int64) error {
	_, err := s.db.ExecContext(ctx, `UPDATE remote_devices SET last_seen = ? WHERE id = ? AND state = 'active' AND revoked_at = 0`, ts, id)
	return err
}

// RevokeRemoteDevice marks a device as revoked and records revoked_at.
func (s *Store) RevokeRemoteDevice(ctx context.Context, id string, ts int64) (bool, error) {
	res, err := s.db.ExecContext(ctx, `UPDATE remote_devices SET state = 'revoked', revoked_at = ? WHERE id = ? AND state = 'active' AND revoked_at = 0`, ts, id)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// PutRemoteNonce inserts a single-use approval nonce.
func (s *Store) PutRemoteNonce(ctx context.Context, n RemoteNonce) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO remote_nonces (nonce, device_id, project_id, thread_id, entry_id, choice_id, words_sha256, expires_at, used_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, 0)`,
		n.Nonce, n.DeviceID, n.ProjectID, n.ThreadID, n.EntryID, n.ChoiceID, n.WordsSHA256, n.ExpiresAt)
	return err
}

// ConsumeRemoteNonce atomically marks a nonce as used if and only if it belongs to deviceID, is unused, and has not expired.
func (s *Store) ConsumeRemoteNonce(ctx context.Context, nonce, deviceID string, nowMS int64) (RemoteNonce, bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return RemoteNonce{}, false, err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx, `UPDATE remote_nonces
		SET used_at = ?
		WHERE nonce = ? AND device_id = ? AND used_at = 0 AND expires_at > ?`,
		nowMS, nonce, deviceID, nowMS)
	if err != nil {
		return RemoteNonce{}, false, err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return RemoteNonce{}, false, err
	}
	if affected != 1 {
		return RemoteNonce{}, false, nil
	}
	var n RemoteNonce
	err = tx.QueryRowContext(ctx, `SELECT nonce, device_id, project_id, thread_id, entry_id, choice_id, words_sha256, expires_at, used_at
		FROM remote_nonces WHERE nonce = ?`, nonce).
		Scan(&n.Nonce, &n.DeviceID, &n.ProjectID, &n.ThreadID, &n.EntryID, &n.ChoiceID, &n.WordsSHA256, &n.ExpiresAt, &n.UsedAt)
	if err != nil {
		return RemoteNonce{}, false, err
	}
	if err := tx.Commit(); err != nil {
		return RemoteNonce{}, false, err
	}
	return n, true, nil
}

// ExpireRemoteNoncesForEntry marks all unused nonces for a thread entry as expired.
func (s *Store) ExpireRemoteNoncesForEntry(ctx context.Context, threadID string, entryID int, nowMS int64) error {
	_, err := s.db.ExecContext(ctx, `UPDATE remote_nonces SET used_at = ? WHERE thread_id = ? AND entry_id = ? AND used_at = 0`, nowMS, threadID, entryID)
	return err
}

// ExpireRemoteNoncesForThread marks all unused nonces for a thread as expired.
func (s *Store) ExpireRemoteNoncesForThread(ctx context.Context, threadID string, nowMS int64) error {
	_, err := s.db.ExecContext(ctx, `UPDATE remote_nonces SET used_at = ? WHERE thread_id = ? AND used_at = 0`, nowMS, threadID)
	return err
}

// ExpireRemoteNoncesForDevice marks all unused nonces for a device as expired.
func (s *Store) ExpireRemoteNoncesForDevice(ctx context.Context, deviceID string, nowMS int64) error {
	_, err := s.db.ExecContext(ctx, `UPDATE remote_nonces SET used_at = ? WHERE device_id = ? AND used_at = 0`, nowMS, deviceID)
	return err
}

// ExpireAllRemoteNonces marks all unused nonces as expired.
func (s *Store) ExpireAllRemoteNonces(ctx context.Context, nowMS int64) error {
	_, err := s.db.ExecContext(ctx, `UPDATE remote_nonces SET used_at = ? WHERE used_at = 0`, nowMS)
	return err
}

// PruneRemoteNonces deletes expired/used nonces older than cutoffMS.
func (s *Store) PruneRemoteNonces(ctx context.Context, cutoffMS int64) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM remote_nonces WHERE (used_at > 0 AND used_at < ?) OR expires_at < ?`, cutoffMS, cutoffMS)
	return err
}

// AppendRemoteAudit inserts an audit row into SQLite and returns its ID.
func (s *Store) AppendRemoteAudit(ctx context.Context, row RemoteAuditRow) (int64, error) {
	var id int64
	err := s.db.QueryRowContext(ctx, `INSERT INTO remote_audit (ts, actor, action, target, result, detail)
		VALUES (?, ?, ?, ?, ?, ?) RETURNING id`,
		row.TS, row.Actor, row.Action, row.Target, row.Result, row.Detail).Scan(&id)
	return id, err
}

// RemoteAudit lists the most recent limit audit rows (newest first).
func (s *Store) RemoteAudit(ctx context.Context, limit int) ([]RemoteAuditRow, error) {
	if limit <= 0 {
		limit = 20
	}
	if limit > 200 {
		limit = 200
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id, ts, actor, action, target, result, detail
		FROM remote_audit ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	list := []RemoteAuditRow{}
	for rows.Next() {
		var r RemoteAuditRow
		if err := rows.Scan(&r.ID, &r.TS, &r.Actor, &r.Action, &r.Target, &r.Result, &r.Detail); err != nil {
			return nil, err
		}
		list = append(list, r)
	}
	return list, rows.Err()
}

// ClearRemoteAudit deletes older audit preview rows while keeping the newest keepLatest rows.
func (s *Store) ClearRemoteAudit(ctx context.Context, keepLatest int) (int64, error) {
	if keepLatest < 0 {
		keepLatest = 0
	}
	var res sql.Result
	var err error
	if keepLatest == 0 {
		res, err = s.db.ExecContext(ctx, `DELETE FROM remote_audit`)
	} else {
		res, err = s.db.ExecContext(ctx, `DELETE FROM remote_audit WHERE id NOT IN (SELECT id FROM remote_audit ORDER BY id DESC LIMIT ?)`, keepLatest)
	}
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
