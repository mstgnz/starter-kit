// Package security holds the constant-time comparisons and the opaque token helpers, so
// every call site uses the same primitives (the tokens: R-SECURITY-18).
package security

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
)

// TokenBytes is the size of every opaque token: refresh, invite and reset.
const TokenBytes = 32

// ConstantTimeEq compares two byte slices without leaking where they differ.
func ConstantTimeEq(a, b []byte) bool { return hmac.Equal(a, b) }

// ConstantTimeStringEq is ConstantTimeEq for strings.
func ConstantTimeStringEq(a, b string) bool { return hmac.Equal([]byte(a), []byte(b)) }

// HMACSHA256Hex returns the hex HMAC-SHA256 of data under key.
func HMACSHA256Hex(key, data []byte) string {
	m := hmac.New(sha256.New, key)
	m.Write(data)
	return hex.EncodeToString(m.Sum(nil))
}

// NewOpaqueToken returns a random token for the client and the SHA-256 hash the database
// keeps. The raw value is never stored or logged.
func NewOpaqueToken() (raw string, hash []byte) {
	b := make([]byte, TokenBytes)
	// Since Go 1.24 rand.Read never returns an error; it crashes the program itself when
	// the system source fails. The check stays so the contract is visible.
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	raw = base64.RawURLEncoding.EncodeToString(b)
	return raw, HashToken(raw)
}

// HashToken returns the SHA-256 of a raw token, the form the database stores.
func HashToken(raw string) []byte {
	sum := sha256.Sum256([]byte(raw))
	return sum[:]
}

// ErrMalformedToken is returned for a value that cannot be a token this package issued.
var ErrMalformedToken = errors.New("malformed token")

// CheckTokenShape rejects a raw token that is not TokenBytes of base64url, so garbage
// never reaches a database lookup.
func CheckTokenShape(raw string) error {
	b, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil || len(b) != TokenBytes {
		return ErrMalformedToken
	}
	return nil
}
