// Package auth implements password hashing and token generation.
package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"golang.org/x/crypto/bcrypt"
)

// MaxPasswordBytes is bcrypt's input limit.
const MaxPasswordBytes = 72

// ErrPasswordTooLong is returned when a password exceeds bcrypt's input limit.
var ErrPasswordTooLong = errors.New("password must be at most 72 bytes")

// HashPassword returns a bcrypt hash for a new password.
func HashPassword(password string) (string, error) {
	if len(password) == 0 {
		return "", errors.New("password must not be empty")
	}
	if len(password) > MaxPasswordBytes {
		return "", ErrPasswordTooLong
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return "", err
	}
	return string(hash), nil
}

// VerifyPassword checks password against a stored hash. Legacy Cacao databases
// stored an unsalted SHA-256 of "username:password"; such hashes are accepted once
// and the caller should replace them with a bcrypt hash when needsRehash is true.
func VerifyPassword(username, password, stored string) (ok, needsRehash bool) {
	if strings.HasPrefix(stored, "$2a$") || strings.HasPrefix(stored, "$2b$") || strings.HasPrefix(stored, "$2y$") {
		return bcrypt.CompareHashAndPassword([]byte(stored), []byte(password)) == nil, false
	}
	legacy := legacyHash(username, password)
	if len(stored) == len(legacy) && subtle.ConstantTimeCompare([]byte(stored), []byte(legacy)) == 1 {
		return true, true
	}
	return false, false
}

// LegacyHash reproduces the original Cacao password hash for migration checks.
func LegacyHash(username, password string) string { return legacyHash(username, password) }

func legacyHash(username, password string) string {
	sum := sha256.Sum256([]byte(username + ":" + password))
	return hex.EncodeToString(sum[:])
}

const tokenAlphabet = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"

// NewToken returns 32 random bytes encoded as hex.
func NewToken() string {
	buffer := make([]byte, 32)
	if _, err := rand.Read(buffer); err != nil {
		panic(fmt.Sprintf("crypto/rand failed: %v", err))
	}
	return hex.EncodeToString(buffer)
}

// RandomString returns a cryptographically random alphanumeric string.
func RandomString(n int) string {
	if n <= 0 {
		return ""
	}
	buffer := make([]byte, n)
	random := make([]byte, n)
	if _, err := rand.Read(random); err != nil {
		panic(fmt.Sprintf("crypto/rand failed: %v", err))
	}
	for i := range buffer {
		buffer[i] = tokenAlphabet[int(random[i])%len(tokenAlphabet)]
	}
	return string(buffer)
}
