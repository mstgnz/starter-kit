// Package accesstoken signs and verifies the 15-minute access JWT (security-auth.md §3):
// HS256 pinned, iss, aud and exp required, iat in microseconds.
package accesstoken

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"uuid"

	"github.com/golang-jwt/jwt/v5"
)

// TTL is the access token lifetime.
const TTL = 15 * time.Minute

// MinSecretBytes is the shortest HS256 secret accepted.
const MinSecretBytes = 32

// wireClaims is the token body. Its iat field shadows the embedded one: it carries the
// microseconds of the database clock the revocation floor is stamped with, as a decimal
// NumericDate (RFC 7519 §2 allows a fraction), and parses without float rounding.
type wireClaims struct {
	jwt.RegisteredClaims
	IssuedAt microTime `json:"iat"`
}

// GetIssuedAt serves the library's optional iat check, which Verify does not enable.
func (c wireClaims) GetIssuedAt() (*jwt.NumericDate, error) {
	return jwt.NewNumericDate(c.IssuedAt.Time), nil
}

// microTime is a NumericDate with exactly six fraction digits.
type microTime struct{ time.Time }

func (m microTime) MarshalJSON() ([]byte, error) {
	us := m.UnixMicro()
	if us < 0 {
		return nil, fmt.Errorf("iat before the epoch: %v", m.Time)
	}
	return fmt.Appendf(nil, "%d.%06d", us/1_000_000, us%1_000_000), nil
}

func (m *microTime) UnmarshalJSON(b []byte) error {
	whole, frac, _ := strings.Cut(string(b), ".")
	if !digits(whole) || len(frac) > 6 || (frac != "" && !digits(frac)) {
		return fmt.Errorf("iat %q is not a decimal NumericDate", b)
	}
	sec, err := strconv.ParseInt(whole, 10, 64)
	if err != nil {
		return fmt.Errorf("iat seconds: %w", err)
	}
	var us int64
	if frac != "" {
		if us, err = strconv.ParseInt(frac+strings.Repeat("0", 6-len(frac)), 10, 64); err != nil {
			return fmt.Errorf("iat fraction: %w", err)
		}
	}
	m.Time = time.UnixMicro(sec*1_000_000 + us).UTC()
	return nil
}

func digits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// Claims is what a verified token carries.
type Claims struct {
	UserID   uuid.UUID
	IssuedAt time.Time
	Expires  time.Time
	ID       string
}

// Issuer signs and verifies tokens with one secret.
type Issuer struct {
	secret   []byte
	issuer   string
	audience string
	now      func() time.Time
}

// ErrInvalid covers every verification failure; the caller answers 401 without detail.
var ErrInvalid = errors.New("invalid access token")

// ErrWeakSecret is returned by New for a secret under MinSecretBytes.
var ErrWeakSecret = errors.New("jwt secret too short")

// New returns an Issuer. iss and aud must be non-empty.
func New(secret []byte, iss, aud string) (*Issuer, error) {
	if len(secret) < MinSecretBytes {
		return nil, ErrWeakSecret
	}
	if iss == "" || aud == "" {
		return nil, errors.New("jwt issuer and audience are required")
	}
	return &Issuer{secret: secret, issuer: iss, audience: aud, now: time.Now}, nil
}

// Sign returns a token for userID issued at issuedAt, and its expiry. The caller passes the
// database clock, so iat and the revocation floor come from the same clock.
func (i *Issuer) Sign(userID uuid.UUID, issuedAt time.Time) (string, time.Time, error) {
	// exp travels in whole seconds; the expiry returned is the one the token carries.
	exp := issuedAt.Add(TTL).Truncate(time.Second)
	claims := wireClaims{
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    i.issuer,
			Subject:   userID.String(),
			Audience:  jwt.ClaimStrings{i.audience},
			ExpiresAt: jwt.NewNumericDate(exp),
			ID:        uuid.NewV7().String(),
		},
		IssuedAt: microTime{issuedAt.Truncate(time.Microsecond)},
	}
	s, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(i.secret)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("sign access token: %w", err)
	}
	return s, exp, nil
}

// Verify checks the signature, the pinned algorithm, iss, aud and exp, and that sub and
// iat are present.
func (i *Issuer) Verify(token string) (Claims, error) {
	var wc wireClaims
	_, err := jwt.ParseWithClaims(token, &wc, func(*jwt.Token) (any, error) { return i.secret, nil },
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithIssuer(i.issuer),
		jwt.WithAudience(i.audience),
		jwt.WithExpirationRequired(),
		jwt.WithTimeFunc(i.now),
	)
	if err != nil {
		return Claims{}, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	if wc.IssuedAt.IsZero() || wc.ExpiresAt == nil {
		return Claims{}, fmt.Errorf("%w: iat missing", ErrInvalid)
	}
	id, err := uuid.Parse(wc.Subject)
	if err != nil {
		return Claims{}, fmt.Errorf("%w: bad sub", ErrInvalid)
	}
	return Claims{UserID: id, IssuedAt: wc.IssuedAt.Time, Expires: wc.ExpiresAt.Time, ID: wc.ID}, nil
}
