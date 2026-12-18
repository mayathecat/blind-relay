package relay

import (
	"encoding/base64"
	"regexp"
	"testing"
)

func TestNewInviteCode(t *testing.T) {
	shape := regexp.MustCompile(`^[0-9A-HJKMNP-TV-Z]{4}(-[0-9A-HJKMNP-TV-Z]{4}){3}$`)
	seen := map[string]bool{}
	for range 100 {
		code := NewInviteCode()
		if !shape.MatchString(code) {
			t.Fatalf("code %q isn't 4 groups of 4 Crockford characters", code)
		}
		if seen[code] {
			t.Fatalf("code %q came twice", code)
		}
		seen[code] = true
		if n, ok := NormalizeCode(code); !ok || FormatCode(n) != code {
			t.Fatalf("code %q doesn't round-trip: %q %v", code, n, ok)
		}
	}
}

func TestNewPass(t *testing.T) {
	a, b := NewPass(), NewPass()
	raw, err := base64.RawURLEncoding.DecodeString(a)
	if err != nil || len(raw) != 32 {
		t.Fatalf("pass %q isn't 32 bytes of base64url", a)
	}
	if a == b {
		t.Fatal("two passes are equal")
	}
}

func TestNormalizeCode(t *testing.T) {
	const want = "K7QM2XWP9HJD4RTC"
	for _, typed := range []string{
		"K7QM-2XWP-9HJD-4RTC",
		"K7QM2XWP9HJD4RTC",
		"k7qm 2xwp 9hjd 4rtc",
		" k7qm-2xwp-9hjd-4rtc ",
	} {
		if got, ok := NormalizeCode(typed); !ok || got != want {
			t.Errorf("NormalizeCode(%q) = %q, %v; want %q", typed, got, ok, want)
		}
	}
	aliases := map[string]string{
		"O000-0000-0000-0000": "0000000000000000",
		"o000-0000-0000-0000": "0000000000000000",
		"I1L1-1111-1111-1111": "1111111111111111",
		"il11-1111-1111-1111": "1111111111111111",
	}
	for typed, want := range aliases {
		if got, ok := NormalizeCode(typed); !ok || got != want {
			t.Errorf("NormalizeCode(%q) = %q, %v; want %q", typed, got, ok, want)
		}
	}
	for _, typed := range []string{
		"",
		"K7QM-2XWP-9HJD-4RT",   // 15
		"K7QM-2XWP-9HJD-4RTCX", // 17
		"K7QM-2XWP-9HJD-4RTU",  // U isn't Crockford
		"K7QM_2XWP_9HJD_4RTC",
		"K7QM-2XWP-9HJD-4RT!",
	} {
		if got, ok := NormalizeCode(typed); ok {
			t.Errorf("NormalizeCode(%q) = %q, accepted", typed, got)
		}
	}
}

func TestFormatCode(t *testing.T) {
	if got := FormatCode("K7QM2XWP9HJD4RTC"); got != "K7QM-2XWP-9HJD-4RTC" {
		t.Fatalf("got %q", got)
	}
}
