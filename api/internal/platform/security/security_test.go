package security

import (
	"bytes"
	"errors"
	"testing"
)

func TestOpaqueToken_ShapeAndHash(t *testing.T) {
	raw, hash := NewOpaqueToken()
	if err := CheckTokenShape(raw); err != nil {
		t.Fatalf("own token rejected: %v", err)
	}
	if !bytes.Equal(hash, HashToken(raw)) || len(hash) != 32 {
		t.Fatal("hash is not the SHA-256 of the raw token")
	}
	other, _ := NewOpaqueToken()
	if other == raw {
		t.Fatal("two tokens are equal")
	}
	for _, bad := range []string{"", "short", raw + "A", "!!" + raw[2:], raw[:len(raw)-1]} {
		if !errors.Is(CheckTokenShape(bad), ErrMalformedToken) {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestConstantTime(t *testing.T) {
	if !ConstantTimeEq([]byte("abc"), []byte("abc")) || ConstantTimeEq([]byte("abc"), []byte("abd")) {
		t.Fatal("ConstantTimeEq")
	}
	if !ConstantTimeStringEq("abc", "abc") || ConstantTimeStringEq("abc", "ab") {
		t.Fatal("ConstantTimeStringEq")
	}
	// RFC 4231 test case 2.
	got := HMACSHA256Hex([]byte("Jefe"), []byte("what do ya want for nothing?"))
	if got != "5bdcc146bf60754e6a042426089575c75a003f089d2739839dec58b964ec3843" {
		t.Fatalf("HMAC = %s", got)
	}
}
