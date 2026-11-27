package core

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"strings"
)

const (
	DefaultAuthUsername = "dariusdb"
	DefaultAuthPassword = "admin"

	authHashScheme = "pbkdf2-sha256"
	authIterations = 100000
	authSaltBytes  = 16
	authKeyBytes   = 32
)

// AuthSettings persists the app login username and salted PBKDF2-SHA256 password hash.
// When omitted or empty, Darius DB transparently uses DefaultAuthUsername / DefaultAuthPassword.
type AuthSettings struct {
	Username     string `json:"username,omitempty"`
	PasswordHash string `json:"passwordHash,omitempty"`
}

// AuthStatus is the safe authentication state exposed to the frontend UI (never includes password hashes).
type AuthStatus struct {
	Authenticated bool   `json:"authenticated"`
	Username      string `json:"username"`
	IsDefault     bool   `json:"isDefault"`
}

// EffectiveAuthUsername returns the configured login username, falling back to DefaultAuthUsername.
func EffectiveAuthUsername(a *AuthSettings) string {
	if a != nil {
		if u := strings.TrimSpace(a.Username); u != "" {
			return u
		}
	}
	return DefaultAuthUsername
}

// IsDefaultAuthCredentials reports whether the current settings still use the default username and password.
func IsDefaultAuthCredentials(a *AuthSettings) bool {
	if a == nil || (strings.TrimSpace(a.Username) == "" && strings.TrimSpace(a.PasswordHash) == "") {
		return true
	}
	return VerifyCredentials(a, DefaultAuthUsername, DefaultAuthPassword)
}

// HashAuthPassword generates a salted PBKDF2-SHA256 password hash string.
func HashAuthPassword(password string) (string, error) {
	if password == "" {
		return "", errors.New("password cannot be empty")
	}
	salt := make([]byte, authSaltBytes)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	dk, err := pbkdf2.Key(sha256.New, password, salt, authIterations, authKeyBytes)
	if err != nil {
		return "", err
	}
	return authHashScheme + "$" + hex.EncodeToString(salt) + "$" + hex.EncodeToString(dk), nil
}

// VerifyAuthPassword checks password against a stored PBKDF2-SHA256 hash using constant-time comparison.
func VerifyAuthPassword(password, encoded string) bool {
	parts := strings.Split(strings.TrimSpace(encoded), "$")
	if len(parts) != 3 || parts[0] != authHashScheme {
		return false
	}
	salt, err := hex.DecodeString(parts[1])
	if err != nil || len(salt) == 0 {
		return false
	}
	expected, err := hex.DecodeString(parts[2])
	if err != nil || len(expected) == 0 {
		return false
	}
	derived, err := pbkdf2.Key(sha256.New, password, salt, authIterations, len(expected))
	if err != nil {
		return false
	}
	return subtle.ConstantTimeCompare(derived, expected) == 1
}

// VerifyCredentials checks the provided username and password against AuthSettings
// (falling back to DefaultAuthUsername / DefaultAuthPassword when unset).
func VerifyCredentials(a *AuthSettings, username, password string) bool {
	expectedUser := EffectiveAuthUsername(a)
	userMatch := subtle.ConstantTimeCompare(
		[]byte(strings.ToLower(strings.TrimSpace(username))),
		[]byte(strings.ToLower(expectedUser)),
	) == 1

	var passMatch bool
	if a != nil && strings.TrimSpace(a.PasswordHash) != "" {
		passMatch = VerifyAuthPassword(password, a.PasswordHash)
	} else {
		passMatch = subtle.ConstantTimeCompare([]byte(password), []byte(DefaultAuthPassword)) == 1
	}
	return userMatch && passMatch
}
