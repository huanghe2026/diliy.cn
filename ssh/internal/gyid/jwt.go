package gyid

import (
	"errors"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// SessionClaims 是 Geoyuan Web/Mobile 的 session JWT claims。
// 使用 HMAC SHA-256 签名，key 复用 SERVER_MASTER_KEY 前 32 字节
// （Phase 1 SSH 入口和 Phase 2/3 Web/Mobile 共享同一把 key）。
type SessionClaims struct {
	GyID       string `json:"gyid"`
	Username   string `json:"username"`
	UserID     int64  `json:"uid"`
	EntryType  string `json:"entry"`
	Confidence float64 `json:"conf"`
	jwt.RegisteredClaims
}

// JWTService 封装 JWT sign/verify，依赖 master key
type JWTService struct {
	key       []byte
	issuer    string
	ttl       time.Duration
}

// NewJWTService 构造 JWTService。masterKey 复用 GyID 的 HMAC key。
func NewJWTService(masterKey []byte) *JWTService {
	return &JWTService{
		key:    masterKey,
		issuer: "geoyuan",
		ttl:    1 * time.Hour,
	}
}

// Sign 签发 session JWT。claims 里嵌入了 GyID + username + entry，
// 后续 /api/v1/auth/me 等端点验签后直接取 GyID 即可。
func (j *JWTService) Sign(result *VerifyResult) (string, error) {
	now := time.Now()
	claims := SessionClaims{
		GyID:       result.GyID,
		Username:   result.Username,
		UserID:     result.UserID,
		EntryType:  string(result.EntryType),
		Confidence: result.Confidence,
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(now.Add(j.ttl)),
			IssuedAt:  jwt.NewNumericDate(now),
			Issuer:    j.issuer,
			Subject:   result.Username,
			// audience 留空 = 所有入口都能用（SSH 不验 JWT，只用 GyID）
		},
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString(j.key)
}

// Verify 验签并解析 claims。expired / invalid / wrong-sig 都返回 error。
func (j *JWTService) Verify(tokenStr string) (*SessionClaims, error) {
	if tokenStr == "" {
		return nil, ErrJWTNoAuth
	}
	claims := &SessionClaims{}
	token, err := jwt.ParseWithClaims(tokenStr, claims, func(t *jwt.Token) (any, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, ErrJWTInvalid
		}
		return j.key, nil
	})
	if err != nil || !token.Valid {
		if errors.Is(err, jwt.ErrTokenExpired) {
			return nil, ErrJWTExpired
		}
		return nil, ErrJWTInvalid
	}
	return claims, nil
}

// ─── 额外错误 ───
var ErrJWTExpired = errors.New("session token expired")
