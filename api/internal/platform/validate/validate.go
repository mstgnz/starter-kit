// Package validate holds the input rules shared by the handlers. Lengths are checked
// here, where the error message can name the field.
package validate

import (
	"net/mail"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Password bounds in bytes: 12 is the NIST floor the security rules prefer, 72 is the most
// bcrypt reads. No composition rules (NIST SP 800-63B).
const (
	PasswordMinBytes = 12
	PasswordMaxBytes = 72
	NameMaxRunes     = 200
	EmailMaxBytes    = 254
)

// NormalizeEmail trims and lower-cases an address. The schema stores emails lower-case.
func NormalizeEmail(s string) string {
	return strings.ToLower(strings.TrimSpace(s))
}

// Email reports whether s is one bare address (no display name), already normalized.
func Email(s string) bool {
	if s == "" || len(s) > EmailMaxBytes {
		return false
	}
	addr, err := mail.ParseAddress(s)
	if err != nil {
		return false
	}
	return addr.Name == "" && addr.Address == s
}

// Name reports whether s, already trimmed, is 1 to NameMaxRunes characters of valid UTF-8
// with no control characters.
func Name(s string) bool {
	if s == "" || !utf8.ValidString(s) || utf8.RuneCountInString(s) > NameMaxRunes {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}

// Password reports whether p fits the length policy.
func Password(p string) bool {
	return len(p) >= PasswordMinBytes && len(p) <= PasswordMaxBytes
}
