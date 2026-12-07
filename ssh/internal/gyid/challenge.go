package gyid

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"sync"
	"time"
)

// ChallengeStore 是进程内 challenge 管理（防重放攻击）。
// 每发起一次 gyid-init，就生成一个 challenge，客户端必须在 2min 内回传。
// session_id 保证客户端不会把别人的 challenge 绑到自己身上。
// 单机进程内 map 足够（API 目前是单实例），将来横向扩展可换 Redis。
type ChallengeStore struct {
	mu   sync.RWMutex
	data map[string]*ChallengeEntry // session_id → entry
	ttl  time.Duration
}

type ChallengeEntry struct {
	SessionID string    // 随机 UUID
	Challenge string    // base64(random 16 bytes)
	Username  string
	ServerIP  string    // 服务器端记录，防止客户端 spoof src_ip
	ServerUA  string    // 服务器端记录，防止 spoof
	ExpiresAt time.Time
}

// NewChallengeStore 创建带自动清理的 challenge store。
func NewChallengeStore(ttl time.Duration) *ChallengeStore {
	s := &ChallengeStore{data: make(map[string]*ChallengeEntry), ttl: ttl}
	go s.cleanupLoop()
	return s
}

// Create 生成 session_id + challenge，存入 map，返回 entry。
func (s *ChallengeStore) Create(username, serverIP, serverUA string) *ChallengeEntry {
	challengeBytes := make([]byte, 16)
	rand.Read(challengeBytes)
	sessionID := newSessionID()
	entry := &ChallengeEntry{
		SessionID: sessionID,
		Challenge: base64.StdEncoding.EncodeToString(challengeBytes),
		Username:  username,
		ServerIP:  serverIP,
		ServerUA:  serverUA,
		ExpiresAt: time.Now().Add(s.ttl),
	}
	s.mu.Lock()
	s.data[sessionID] = entry
	s.mu.Unlock()
	return entry
}

// Consume 取出 entry 并验证（一次性消费，防止重放）。
// 返回 (entry, nil) 或 (nil, error)。
func (s *ChallengeStore) Consume(sessionID, challenge, username string) (*ChallengeEntry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	entry, ok := s.data[sessionID]
	if !ok {
		return nil, ErrChallengeNotFound
	}
	// 一次性消费：无论成功与否都删除
	delete(s.data, sessionID)

	if time.Now().After(entry.ExpiresAt) {
		return nil, ErrChallengeExpired
	}
	if entry.Challenge != challenge {
		return nil, ErrChallengeMismatch
	}
	if entry.Username != username {
		return nil, ErrUsernameMismatch
	}
	return entry, nil
}

// ─── 后台清理 ───
func (s *ChallengeStore) cleanupLoop() {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for range ticker.C {
		s.mu.Lock()
		now := time.Now()
		for id, e := range s.data {
			if e.ExpiresAt.Before(now) {
				delete(s.data, id)
			}
		}
		s.mu.Unlock()
	}
}

// session_id 生成（简化：时间戳 + 随机后缀）
func newSessionID() string {
	b := make([]byte, 8)
	rand.Read(b)
	return fmt.Sprintf("sess-%d-%s", time.Now().UnixNano(), encodeHexShort(b))
}

func encodeHexShort(b []byte) string {
	const hex = "0123456789abcdef"
	out := make([]byte, len(b)*2)
	for i, v := range b {
		out[i*2] = hex[v>>4]
		out[i*2+1] = hex[v&0xf]
	}
	return string(out)
}
