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

// ─── Invite Pending（二维码设备邀请） ───

// InvitePendingRow 对应 gyid_invite_pending 表
type InvitePendingRow struct {
	InviteToken string
	SessionID   string
	Username    string
	DeviceUUID  string
	CreatedAt   string
	ExpiresAt   string
	AcceptedAt  string // NULL = 未 accept
	AcceptedBy  string // NULL = 未 accept
}

// CreateInvitePending 插入一条新的邀请记录
func (s *Store) CreateInvitePending(token, sessionID, username, deviceUUID string, ttl time.Duration) (*InvitePendingRow, error) {
	now := time.Now().UTC()
	expire := now.Add(ttl)
	row := &InvitePendingRow{
		InviteToken: token,
		SessionID:   sessionID,
		Username:    username,
		DeviceUUID:  deviceUUID,
		CreatedAt:   now.Format(time.RFC3339),
		ExpiresAt:   expire.Format(time.RFC3339),
	}
	_, err := s.db.Exec(
		`INSERT OR REPLACE INTO gyid_invite_pending
		 (invite_token, session_id, username, device_uuid, created_at, expires_at, accepted_at, accepted_by)
		 VALUES (?, ?, ?, ?, ?, ?, NULL, NULL)`,
		token, sessionID, username, deviceUUID, row.CreatedAt, row.ExpiresAt,
	)
	return row, err
}

// GetInviteByToken 按 invite_token 查；不存在或已 accept 都返回 nil（调用方判断）
func (s *Store) GetInviteByToken(token string) (*InvitePendingRow, error) {
	r := &InvitePendingRow{}
	err := s.db.QueryRow(
		`SELECT invite_token, session_id, username, device_uuid, created_at, expires_at, accepted_at, accepted_by
		 FROM gyid_invite_pending WHERE invite_token = ?`, token,
	).Scan(&r.InviteToken, &r.SessionID, &r.Username, &r.DeviceUUID,
		&r.CreatedAt, &r.ExpiresAt, &r.AcceptedAt, &r.AcceptedBy)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return r, err
}

// GetInviteBySession 按 session_id 查（gyid-complete 里用）
func (s *Store) GetInviteBySession(sessionID string) (*InvitePendingRow, error) {
	r := &InvitePendingRow{}
	err := s.db.QueryRow(
		`SELECT invite_token, session_id, username, device_uuid, created_at, expires_at, accepted_at, accepted_by
		 FROM gyid_invite_pending WHERE session_id = ?`, sessionID,
	).Scan(&r.InviteToken, &r.SessionID, &r.Username, &r.DeviceUUID,
		&r.CreatedAt, &r.ExpiresAt, &r.AcceptedAt, &r.AcceptedBy)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return r, err
}

// AcceptInvite 设置 accepted_at + accepted_by
// 如果已被 accept 过返回 ErrInviteAlreadyAccepted
var ErrInviteAlreadyAccepted = errors.New("invite already accepted")
var ErrInviteExpired = errors.New("invite expired")

func (s *Store) AcceptInvite(token, acceptorUsername string) error {
	r, err := s.GetInviteByToken(token)
	if err != nil || r == nil {
		return sql.ErrNoRows
	}
	if r.AcceptedAt != "" {
		return ErrInviteAlreadyAccepted
	}
	now := time.Now().UTC()
	if now.After(parseRFC3339(r.ExpiresAt)) {
		return ErrInviteExpired
	}
	_, err = s.db.Exec(
		`UPDATE gyid_invite_pending SET accepted_at = ?, accepted_by = ? WHERE invite_token = ?`,
		now.Format(time.RFC3339), acceptorUsername, token,
	)
	return err
}

// HasAcceptedInviteFor 检查某 device_uuid 是否已经在指定 username 下有已 accept 的邀请
// 用于：同一设备（同 device_uuid）再次登录时跳过 invite 检查
func (s *Store) HasAcceptedInviteFor(username, deviceUUID string) bool {
	var count int
	err := s.db.QueryRow(
		`SELECT COUNT(*) FROM gyid_invite_pending
		 WHERE username = ? AND device_uuid = ? AND accepted_at IS NOT NULL`,
		username, deviceUUID,
	).Scan(&count)
	if err != nil {
		return false
	}
	return count > 0
}

// DeleteBinding 删除一条绑定（按 username + binding_id）；返回影响行数（0 = 不存在或不属于此用户）
func (s *Store) DeleteBinding(username string, bindingID int64) (int64, error) {
	res, err := s.db.Exec(`DELETE FROM gyid_binding WHERE id = ? AND username = ?`, bindingID, username)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// parseRFC3339 简单封装（SQLite 存 RFC3339）
func parseRFC3339(s string) time.Time {
	t, _ := time.Parse(time.RFC3339, s)
	return t
}
