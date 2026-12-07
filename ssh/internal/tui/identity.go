package tui

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"geoyuan.cn/ssh/internal/store"
)

// EnsureUser returns the identity bound to the SSH public-key fingerprint.
// A first connection gets an automatically generated Geoyuan ID. Team quiz
// approval is deliberately separate from access to Geoyuan card features.
func EnsureUser(s *store.Store, fingerprint string) (*store.User, bool, error) {
	if s == nil {
		return nil, false, errors.New("store is unavailable")
	}
	if user, err := s.GetUserByFingerprint(fingerprint); err != nil {
		return nil, false, err
	} else if user != nil {
		return user, false, nil
	}

	for attempt := 0; attempt < 5; attempt++ {
		var suffix [5]byte
		if _, err := rand.Read(suffix[:]); err != nil {
			return nil, false, fmt.Errorf("generate Geoyuan ID: %w", err)
		}
		username := "gy-" + hex.EncodeToString(suffix[:])
		_, err := s.CreateUser(username, fingerprint, "", "", "zh")
		if err == nil {
			user, lookupErr := s.GetUserByFingerprint(fingerprint)
			if lookupErr != nil {
				return nil, false, lookupErr
			}
			return user, true, nil
		}

		// A generated name can collide with an existing account. A fingerprint
		// unique violation means another request already created this identity.
		if user, lookupErr := s.GetUserByFingerprint(fingerprint); lookupErr == nil && user != nil {
			return user, false, nil
		}
		if existing, lookupErr := s.GetUserByUsername(username); lookupErr == nil && existing != nil {
			continue
		}
		// SQLite may report a fingerprint conflict as a generic UNIQUE error.
		// Re-read once before failing so concurrent first logins converge.
		if strings.Contains(err.Error(), "UNIQUE") || strings.Contains(err.Error(), "constraint") {
			if user, lookupErr := s.GetUserByFingerprint(fingerprint); lookupErr == nil && user != nil {
				return user, false, nil
			}
		}
		return nil, false, err
	}
	return nil, false, errors.New("could not allocate a unique Geoyuan ID after 5 attempts")
}
