package gyid

import (
	"testing"
	"time"
)

var testJWTKey = []byte("jwt-test-master-key-32bytes-please!!")

func TestChallengeCreateAndConsume(t *testing.T) {
	store := NewChallengeStore(5 * time.Minute)

	entry := store.Create("alice", "10.0.0.1", "test-agent")
	if entry.SessionID == "" || entry.Challenge == "" {
		t.Fatal("empty session_id or challenge")
	}

	// 正确 consume
	got, err := store.Consume(entry.SessionID, entry.Challenge, "alice")
	if err != nil {
		t.Fatalf("consume failed: %v", err)
	}
	if got.Username != "alice" || got.ServerIP != "10.0.0.1" {
		t.Fatalf("entry mismatch: %+v", got)
	}

	// 再次 consume 必须失败（一次性）
	if _, err := store.Consume(entry.SessionID, entry.Challenge, "alice"); err != ErrChallengeNotFound {
		t.Fatalf("expected not-found on re-consume, got %v", err)
	}
}

func TestChallengeMismatch(t *testing.T) {
	store := NewChallengeStore(5 * time.Minute)
	entry := store.Create("alice", "10.0.0.1", "")

	if _, err := store.Consume(entry.SessionID, "wrong-challenge", "alice"); err != ErrChallengeMismatch {
		t.Fatalf("expected mismatch, got %v", err)
	}
}

func TestChallengeUsernameMismatch(t *testing.T) {
	store := NewChallengeStore(5 * time.Minute)
	entry := store.Create("alice", "10.0.0.1", "")

	if _, err := store.Consume(entry.SessionID, entry.Challenge, "bob"); err != ErrUsernameMismatch {
		t.Fatalf("expected username mismatch, got %v", err)
	}
}

func TestChallengeExpired(t *testing.T) {
	store := NewChallengeStore(50 * time.Millisecond)
	entry := store.Create("alice", "10.0.0.1", "")
	time.Sleep(60 * time.Millisecond)

	if _, err := store.Consume(entry.SessionID, entry.Challenge, "alice"); err != ErrChallengeExpired {
		t.Fatalf("expected expired, got %v", err)
	}
}

func TestChallengeNotFound(t *testing.T) {
	store := NewChallengeStore(5 * time.Minute)
	if _, err := store.Consume("nonexistent", "xxx", "u"); err != ErrChallengeNotFound {
		t.Fatalf("expected not-found, got %v", err)
	}
}

func TestJWTSignAndVerify(t *testing.T) {
	jwtSvc := NewJWTService(testJWTKey)
	result := &VerifyResult{
		GyID:        "abcdef1234567890abcdef1234567890",
		Username:    "alice",
		UserID:      42,
		EntryType:   EntryWeb,
		Confidence:  0.72,
	}

	token, err := jwtSvc.Sign(result)
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	if token == "" {
		t.Fatal("empty token")
	}

	claims, err := jwtSvc.Verify(token)
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if claims.GyID != result.GyID || claims.Username != result.Username || claims.UserID != result.UserID {
		t.Fatalf("claims mismatch: %+v", claims)
	}
}

func TestJWTVerifyBadSignature(t *testing.T) {
	jwtGood := NewJWTService(testJWTKey)
	jwtBad := NewJWTService([]byte("different-key-32bytes-please-override!!"))

	token, _ := jwtGood.Sign(&VerifyResult{GyID: "aaa", Username: "u", UserID: 1, EntryType: EntryWeb})

	if _, err := jwtBad.Verify(token); err == nil {
		t.Fatal("expected verify failure with wrong key")
	}
}

func TestJWTVerifyExpired(t *testing.T) {
	// 用极短 TTL
	key := []byte("short-ttl-key-32bytes-please-override!!")
	jwtSvc := NewJWTService(key)
	jwtSvc.ttl = 30 * time.Millisecond

	token, _ := jwtSvc.Sign(&VerifyResult{GyID: "aaa", Username: "u", UserID: 1, EntryType: EntryWeb})
	time.Sleep(40 * time.Millisecond)

	if _, err := jwtSvc.Verify(token); err != ErrJWTExpired {
		t.Fatalf("expected expired, got %v", err)
	}
}

func TestJWTVerifyEmpty(t *testing.T) {
	jwtSvc := NewJWTService(testJWTKey)
	if _, err := jwtSvc.Verify(""); err != ErrJWTNoAuth {
		t.Fatalf("expected no-auth, got %v", err)
	}
}
