package gyid

import "errors"

// Challenge 相关错误
var (
	ErrChallengeNotFound = errors.New("challenge not found or already consumed")
	ErrChallengeExpired  = errors.New("challenge expired")
	ErrChallengeMismatch = errors.New("challenge mismatch")
	ErrUsernameMismatch  = errors.New("username mismatch with init request")
)

// JWT 相关错误
var (
	ErrJWTInvalid = errors.New("session token invalid or expired")
	ErrJWTNoAuth  = errors.New("no session token provided")
)
