package accesstoken

import (
	"encoding/json"
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/golang-jwt/jwt/v5"
)

var secret = []byte("0123456789abcdef0123456789abcdef")

func newIssuer(t *testing.T) *Issuer {
	t.Helper()
	i, err := New(secret, "api", "panel")
	if err != nil {
		t.Fatal(err)
	}
	return i
}

func TestNew_Refusals(t *testing.T) {
	if _, err := New(secret[:31], "api", "panel"); !errors.Is(err, ErrWeakSecret) {
		t.Fatalf("short secret: err = %v", err)
	}
	if _, err := New(secret, "", "panel"); err == nil {
		t.Fatal("empty issuer accepted")
	}
	if _, err := New(secret, "api", ""); err == nil {
		t.Fatal("empty audience accepted")
	}
}

func TestSignVerify_RoundTrip(t *testing.T) {
	i := newIssuer(t)
	id := uuid.NewV7()
	issued := time.Now().UTC().Truncate(time.Microsecond)
	tok, exp, err := i.Sign(id, issued)
	if err != nil {
		t.Fatal(err)
	}
	c, err := i.Verify(tok)
	if err != nil {
		t.Fatal(err)
	}
	if c.UserID != id || !c.IssuedAt.Equal(issued) || !c.Expires.Equal(exp) || c.ID == "" {
		t.Fatalf("claims = %+v, issued %v, exp %v", c, issued, exp)
	}
	if exp.Sub(issued) > TTL || exp.Sub(issued) <= TTL-time.Second {
		t.Fatalf("exp %v is not TTL after %v", exp, issued)
	}
}

// The revocation floor is compared to iat to the microsecond, so iat must come back
// exactly as signed. A float NumericDate loses the last digit on many values.
func TestIssuedAt_ExactToTheMicrosecond(t *testing.T) {
	i := newIssuer(t)
	base := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	for us := range 2000 {
		issued := base.Add(time.Duration(us*997) * time.Microsecond)
		tok, _, err := i.Sign(uuid.NewV7(), issued)
		if err != nil {
			t.Fatal(err)
		}
		i.now = func() time.Time { return issued }
		c, err := i.Verify(tok)
		if err != nil {
			t.Fatal(err)
		}
		if !c.IssuedAt.Equal(issued) {
			t.Fatalf("iat %v came back as %v", issued, c.IssuedAt)
		}
	}
}

func sign(t *testing.T, m jwt.SigningMethod, key any, claims jwt.MapClaims) string {
	t.Helper()
	s, err := jwt.NewWithClaims(m, claims).SignedString(key)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestVerify_Rejections(t *testing.T) {
	i := newIssuer(t)
	now := time.Now()
	good := func() jwt.MapClaims {
		return jwt.MapClaims{
			"iss": "api", "aud": "panel", "sub": uuid.NewV7().String(),
			"iat": json.Number("1765022400.5"), "exp": now.Add(time.Minute).Unix(),
		}
	}
	if _, err := i.Verify(sign(t, jwt.SigningMethodHS256, secret, good())); err != nil {
		t.Fatalf("baseline rejected: %v", err)
	}
	with := func(k string, v any) jwt.MapClaims {
		c := good()
		if v == nil {
			delete(c, k)
		} else {
			c[k] = v
		}
		return c
	}
	cases := map[string]string{
		"alg none":       sign(t, jwt.SigningMethodNone, jwt.UnsafeAllowNoneSignatureType, good()),
		"HS512":          sign(t, jwt.SigningMethodHS512, secret, good()),
		"other secret":   sign(t, jwt.SigningMethodHS256, []byte("another-secret-of-thirty-two-byt"), good()),
		"wrong issuer":   sign(t, jwt.SigningMethodHS256, secret, with("iss", "evil")),
		"wrong audience": sign(t, jwt.SigningMethodHS256, secret, with("aud", "web")),
		"expired":        sign(t, jwt.SigningMethodHS256, secret, with("exp", now.Add(-time.Minute).Unix())),
		"no exp":         sign(t, jwt.SigningMethodHS256, secret, with("exp", nil)),
		"no iat":         sign(t, jwt.SigningMethodHS256, secret, with("iat", nil)),
		"exponent iat":   sign(t, jwt.SigningMethodHS256, secret, with("iat", json.Number("1.7e9"))),
		"negative iat":   sign(t, jwt.SigningMethodHS256, secret, with("iat", json.Number("-5"))),
		"7 digit iat":    sign(t, jwt.SigningMethodHS256, secret, with("iat", json.Number("1765022400.1234567"))),
		"string iat":     sign(t, jwt.SigningMethodHS256, secret, with("iat", "1765022400")),
		"bad sub":        sign(t, jwt.SigningMethodHS256, secret, with("sub", "42")),
		"garbage":        "not.a.token",
	}
	for name, tok := range cases {
		if _, err := i.Verify(tok); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

func TestMicroTime_RefusesTimesBeforeTheEpoch(t *testing.T) {
	if _, err := (microTime{time.Unix(-1, 0)}).MarshalJSON(); err == nil {
		t.Fatal("negative time marshalled")
	}
	var m microTime
	if err := m.UnmarshalJSON([]byte("1765022400.05")); err != nil || m.Nanosecond() != 50_000_000 {
		t.Fatalf("short fraction: %v %v", m.Time, err)
	}
	if err := m.UnmarshalJSON([]byte("99999999999999999999")); err == nil {
		t.Fatal("overflowing seconds accepted")
	}
}
