package store

import (
	"database/sql"
	"errors"
	"time"
)

// GyIDRegistryRow 对应 gyid_registry 表（用户名 → user_id 绑定）
type GyIDRegistryRow struct {
	ID           int64
	Username     string
	UserID       int64
	RegisteredAt string
	LastLoginAt  string
}

// GyIDBindingRow 对应 gyid_binding 表（一个用户名可绑定多个 GyID）
type GyIDBindingRow struct {
	ID           int64
	Username     string
	GyID         string
	EntryType    string
	Confidence   float64
	FactorCount  int
	FirstSeen    string
	LastSeen     string
}

// GetRegistry 按用户名查 registry，不存在返回 (nil, nil)
func (s *Store) GetRegistry(username string) (*GyIDRegistryRow, error) {
	r := &GyIDRegistryRow{}
	err := s.db.QueryRow(
		`SELECT id, username, user_id, registered_at, last_login_at FROM gyid_registry WHERE username = ?`,
		username,
	).Scan(&r.ID, &r.Username, &r.UserID, &r.RegisteredAt, &r.LastLoginAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return r, err
}

// CreateRegistry 创建 registry 条目（新用户首次登录时调用）
func (s *Store) CreateRegistry(username string, userID int64) (*GyIDRegistryRow, error) {
	now := time.Now().UTC().Format(time.RFC3339)
	res, err := s.db.Exec(
		`INSERT INTO gyid_registry (username, user_id, registered_at, last_login_at) VALUES (?, ?, ?, ?)`,
		username, userID, now, now,
	)
	if err != nil {
		return nil, err
	}
	id, _ := res.LastInsertId()
	return &GyIDRegistryRow{
		ID: id, Username: username, UserID: userID,
		RegisteredAt: now, LastLoginAt: now,
	}, nil
}

// TouchRegistry 更新 last_login_at（每次登录调用）
func (s *Store) TouchRegistry(username string) error {
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := s.db.Exec(`UPDATE gyid_registry SET last_login_at = ? WHERE username = ?`, now, username)
	return err
}

// GetBinding 查 (username, gyid) 绑定；不存在返回 (nil, nil)
func (s *Store) GetBinding(username, gyid string) (*GyIDBindingRow, error) {
	b := &GyIDBindingRow{}
	err := s.db.QueryRow(
		`SELECT id, username, gyid, entry_type, confidence, factor_count, first_seen, last_seen FROM gyid_binding WHERE username = ? AND gyid = ?`,
		username, gyid,
	).Scan(&b.ID, &b.Username, &b.GyID, &b.EntryType, &b.Confidence, &b.FactorCount, &b.FirstSeen, &b.LastSeen)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return b, err
}

// ListBindingsForUser 列出某用户所有已知 GyID 绑定
func (s *Store) ListBindingsForUser(username string) ([]GyIDBindingRow, error) {
	rows, err := s.db.Query(
		`SELECT id, username, gyid, entry_type, confidence, factor_count, first_seen, last_seen FROM gyid_binding WHERE username = ? ORDER BY last_seen DESC`,
		username,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []GyIDBindingRow
	for rows.Next() {
		var b GyIDBindingRow
		if err := rows.Scan(&b.ID, &b.Username, &b.GyID, &b.EntryType, &b.Confidence, &b.FactorCount, &b.FirstSeen, &b.LastSeen); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// CreateBinding 创建新的 (username, gyid) 绑定
func (s *Store) CreateBinding(username, gyid, entryType string, confidence float64, factorCount int) error {
	now := time.Now().UTC().Format(time.RFC3339)
	// 忽略 UNIQUE 冲突（并发时可能已被插入）
	_, err := s.db.Exec(
		`INSERT OR IGNORE INTO gyid_binding (username, gyid, entry_type, confidence, factor_count, first_seen, last_seen) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		username, gyid, entryType, confidence, factorCount, now, now,
	)
	return err
}

// UpdateBindingLastSeen 更新绑定的 last_seen + 刷新 confidence（同 GyID 不同次登录置信度可能变）
func (s *Store) UpdateBindingLastSeen(bindingID int64, confidence float64) error {
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := s.db.Exec(
		`UPDATE gyid_binding SET last_seen = ?, confidence = ? WHERE id = ?`,
		now, confidence, bindingID,
	)
	return err
}
