// Package auth hashes passwords and bearer tokens. There is no login bypass.
package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"sync"

	"golang.org/x/crypto/bcrypt"
)

const (
	// SessionCookie is the browser session cookie name.
	SessionCookie = "order_session"
	// CSRFHeader must be set on cookie-authenticated mutations.
	CSRFHeader = "X-Order-Client"
	// CSRFValue is the only accepted CSRF header value.
	CSRFValue = "dashboard"

	// DefaultCost is the bcrypt cost used for admin passwords.
	DefaultCost = bcrypt.DefaultCost

	prefixEnroll  = "oe_"
	prefixAgent   = "oa_"
	prefixSession = "os_"
)

// ErrPasswordShort is returned when a password is below the minimum length.
var ErrPasswordShort = errors.New("password must be at least 10 characters")

const minPasswordLen = 10

// HashPassword returns a bcrypt hash. cost must be bcrypt.MinCost or higher.
func HashPassword(password string, cost int) (string, error) {
	if len(password) < minPasswordLen {
		return "", ErrPasswordShort
	}
	if cost < bcrypt.MinCost {
		cost = DefaultCost
	}
	b, err := bcrypt.GenerateFromPassword([]byte(password), cost)
	if err != nil {
		return "", fmt.Errorf("hash password: %w", err)
	}
	return string(b), nil
}

var (
	dummyOnce sync.Once
	dummyHash []byte
)

func loadDummy() {
	dummyOnce.Do(func() {
		h, err := bcrypt.GenerateFromPassword([]byte("order-timing-pad"), DefaultCost)
		if err != nil {
			panic("order: bcrypt dummy: " + err.Error())
		}
		dummyHash = h
	})
}

// CheckPassword compares a password to a bcrypt hash. missingUser still burns
// a bcrypt comparison so unknown usernames are not faster to reject.
func CheckPassword(hash, password string, missingUser bool) error {
	loadDummy()
	if missingUser || hash == "" {
		_ = bcrypt.CompareHashAndPassword(dummyHash, []byte(password))
		return errors.New("mismatch")
	}
	if err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)); err != nil {
		return err
	}
	return nil
}

// HashToken is the SHA-256 hex digest stored for session, enrollment, and agent tokens.
func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// TokenEqual compares two hex digests in constant time.
func TokenEqual(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

func randomToken(prefix string) (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return prefix + hex.EncodeToString(buf), nil
}

// NewSessionToken returns a new unguessable session token.
func NewSessionToken() (string, error) { return randomToken(prefixSession) }

// NewEnrollmentToken returns a new single-use enrollment token.
func NewEnrollmentToken() (string, error) { return randomToken(prefixEnroll) }

// NewAgentToken returns a new agent credential.
func NewAgentToken() (string, error) { return randomToken(prefixAgent) }
