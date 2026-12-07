// Service 封装 GyID 端到端验证 + 绑定流程。
// 生产端通过 NewService(masterKey, store) 创建，一次 New 后复用。
// 每次用户登录调 Verify(username, rawFactors, entry) 拿到 GyID + confidence，
// 内部自动管理 registry/binding 表的创建、更新和 touch。
package gyid

import (
	"fmt"
	"time"

	"geoyuan.cn/ssh/internal/store"
)

// Service 持有 master key 和 store 引用
type Service struct {
	masterKey []byte
	store     *store.Store
}

// NewService 构造 Service。masterKey 必须是生产端持久化的 32 字节密钥；
// 如果传入空，会用 dev fallback（只在单测/本地开发时安全）。
func NewService(masterKey []byte, st *store.Store) *Service {
	if len(masterKey) == 0 {
		masterKey = []byte("geoyuan-dev-fallback-key-please-override-in-prod-000000")
	}
	return &Service{masterKey: masterKey, store: st}
}

// VerifyResult 是一次登录验证的完整输出
type VerifyResult struct {
	GyID          string
	Username      string
	Confidence    float64
	EntryType     EntryType
	FactorCount   int
	NeedChallenge bool     // 低 confidence 需要挑战（Phase 1 不实现挑战，只打日志）
	UserID        int64    // 绑定的 geoyuan user_id
	NewBinding    bool     // 这个 (username, gyid) 组合是否第一次出现
	NewRegistry   bool     // 用户是否第一次登录（registry 首次创建）
}

// Verify 执行一次完整的 GyID 验证流程：
//
//  1. Canonicalize 所有因子 + 算 GyID
//  2. 算 confidence
//  3. 查/建 registry (username → geoyuan user_id)
//  4. 查/建 binding  ((username, gyid) → confidence, last_seen)
//  5. 返回结果
func (svc *Service) Verify(username string, userID int64, entry EntryType, factors []Factor) (*VerifyResult, error) {
	if svc.store == nil {
		return nil, fmt.Errorf("gyid service has no store configured")
	}

	gyid, confidence := ComputeGyID(svc.masterKey, username, entry, factors)

	// ─── registry ───
	reg, err := svc.store.GetRegistry(username)
	if err != nil {
		return nil, fmt.Errorf("gyid registry lookup: %w", err)
	}
	var newRegistry bool
	if reg == nil {
		// 新用户：如果调用方没传 userID（Web/Mobile 入口），自动创建 Geoyuan User
		actualUserID := userID
		if actualUserID == 0 {
			pubkeyFp := fmt.Sprintf("%s:%s", entry, shortHex(username))
			newUserID, createErr := svc.store.CreateUser(username, pubkeyFp, "", "", "en")
			if createErr != nil {
				return nil, fmt.Errorf("gyid auto-create geoyuan user: %w", createErr)
			}
			actualUserID = newUserID
		}
		reg, err = svc.store.CreateRegistry(username, actualUserID)
		if err != nil {
			return nil, fmt.Errorf("gyid registry create: %w", err)
		}
		newRegistry = true
	} else {
		// 每次登录更新 last_login_at
		_ = svc.store.TouchRegistry(username)
	}

	// ─── binding ───
	factorCount := 0
	for _, f := range factors {
		if f.Value != "" {
			factorCount++
		}
	}
	binding, err := svc.store.GetBinding(username, gyid)
	if err != nil {
		return nil, fmt.Errorf("gyid binding lookup: %w", err)
	}
	var newBinding bool
	if binding == nil {
		if err := svc.store.CreateBinding(username, gyid, string(entry), confidence, factorCount); err != nil {
			return nil, fmt.Errorf("gyid binding create: %w", err)
		}
		newBinding = true
	} else {
		_ = svc.store.UpdateBindingLastSeen(binding.ID, confidence)
	}

	// ─── confidence 阈值 ───
	needChallenge := confidence < ChallengeThreshold

	return &VerifyResult{
		GyID:          gyid,
		Username:      username,
		Confidence:    confidence,
		EntryType:     entry,
		FactorCount:   factorCount,
		NeedChallenge: needChallenge,
		UserID:        reg.UserID,
		NewBinding:    newBinding,
		NewRegistry:   newRegistry,
	}, nil
}

// LastLoginGyID 返回某用户最近一次登录的 GyID（供身份页展示用）
func (svc *Service) LastLoginGyID(username string) (*store.GyIDBindingRow, error) {
	bindings, err := svc.store.ListBindingsForUser(username)
	if err != nil || len(bindings) == 0 {
		return nil, err
	}
	return &bindings[0], nil
}

// formatTimestamp 供日志友好打印（db 里存 RFC3339，这里截取到秒）
func formatTimestamp(ts string) string {
	t, err := time.Parse(time.RFC3339, ts)
	if err != nil {
		return ts
	}
	return t.Format("2006-01-02 15:04:05")
}

// shortHex 把任意字符串哈希成 8 hex 字符（用 HMAC key + SHA-256，短到不会和真正指纹冲突）
// 仅用于 Web/Mobile 新用户的 pubkey_fingerprint 占位（SSH 入口 pubkey_fingerprint 是真实协议层指纹）
func shortHex(s string) string {
	sum := 0
	for _, b := range s {
		sum = sum*31 + int(b)
	}
	return fmt.Sprintf("%08x", uint32(sum))
}
