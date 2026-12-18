package relay

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"encoding/base64"
	"encoding/hex"
	"strings"
)

// Invite codes: 80 random bits as 16 Crockford base32 characters, shown in
// groups of 4 (K7QM-2XWP-9HJD-4RTC).
const (
	codeBytes = 10
	codeChars = 16
	passBytes = 32
)

var crockford = base32.NewEncoding("0123456789ABCDEFGHJKMNPQRSTVWXYZ").WithPadding(base32.NoPadding)

// NewInviteCode returns a new code, formatted for the admin.
func NewInviteCode() string {
	return FormatCode(crockford.EncodeToString(randomBytes(codeBytes)))
}

// NewPass returns a new relay pass: 32 random bytes, base64url without padding.
func NewPass() string {
	return base64.RawURLEncoding.EncodeToString(randomBytes(passBytes))
}

func randomBytes(n int) []byte {
	b := make([]byte, n)
	_, _ = rand.Read(b) // never fails (crypto/rand panics instead)
	return b
}

// FormatCode puts a dash after every 4 characters of a normalized code.
func FormatCode(code string) string {
	groups := make([]string, 0, len(code)/4+1)
	for i := 0; i < len(code); i += 4 {
		groups = append(groups, code[i:min(i+4, len(code))])
	}
	return strings.Join(groups, "-")
}

var crockfordAliases = strings.NewReplacer(" ", "", "-", "", "O", "0", "I", "1", "L", "1")

// NormalizeCode turns what a user typed into the code's canonical form:
// uppercase, without spaces and dashes, with O read as 0 and I and L as 1.
// It reports whether the result is a well-formed code.
func NormalizeCode(typed string) (string, bool) {
	code := crockfordAliases.Replace(strings.ToUpper(typed))
	if len(code) != codeChars {
		return "", false
	}
	if _, err := crockford.DecodeString(code); err != nil {
		return "", false
	}
	return code, true
}

// hashString is the lowercase hex SHA-256 of s: how codes and passes are stored.
func hashString(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}
