package validate

import (
	"strings"
	"testing"
)

func TestEmail(t *testing.T) {
	if NormalizeEmail("  A.B@Example.COM ") != "a.b@example.com" {
		t.Fatal("NormalizeEmail")
	}
	good := []string{"a@x.test", "first.last+tag@sub.example.com"}
	bad := []string{"", "plain", "A Name <a@x.test>", "a@x.test, b@x.test", "a@", strings.Repeat("a", 250) + "@x.test", "<a@x.test>"}
	for _, s := range good {
		if !Email(s) {
			t.Errorf("%q rejected", s)
		}
	}
	for _, s := range bad {
		if Email(s) {
			t.Errorf("%q accepted", s)
		}
	}
}

func TestName(t *testing.T) {
	good := []string{"A", "Ayşe Öztürk", strings.Repeat("ş", NameMaxRunes)}
	bad := []string{"", "tab\there", "nul\x00", "c1\u0085", strings.Repeat("a", NameMaxRunes+1), "bad\xffutf8"}
	for _, s := range good {
		if !Name(s) {
			t.Errorf("%q rejected", s)
		}
	}
	for _, s := range bad {
		if Name(s) {
			t.Errorf("%q accepted", s)
		}
	}
}

func TestPassword(t *testing.T) {
	cases := map[string]bool{
		strings.Repeat("a", PasswordMinBytes-1): false,
		strings.Repeat("a", PasswordMinBytes):   true,
		strings.Repeat("a", PasswordMaxBytes):   true,
		strings.Repeat("a", PasswordMaxBytes+1): false,
	}
	for p, want := range cases {
		if Password(p) != want {
			t.Errorf("len %d: got %v", len(p), !want)
		}
	}
}
