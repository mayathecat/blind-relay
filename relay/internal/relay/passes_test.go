package relay

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"
)

func hashOf(pass string) string {
	sum := sha256.Sum256([]byte(pass))
	return hex.EncodeToString(sum[:])
}

func TestParsePasses(t *testing.T) {
	file := "# alice\n" + hashOf("alice-pass") + "\n\n  " + hashOf("bob-pass") + "  \n"
	passes, err := ParsePasses(strings.NewReader(file))
	if err != nil {
		t.Fatal(err)
	}
	for _, pass := range []string{"alice-pass", "bob-pass"} {
		if !passes.Valid(pass) {
			t.Errorf("Valid(%q) = false", pass)
		}
	}
	for _, pass := range []string{"", "eve-pass", hashOf("alice-pass")} {
		if passes.Valid(pass) {
			t.Errorf("Valid(%q) = true", pass)
		}
	}
}

func TestParsePassesRejectsBadLines(t *testing.T) {
	for _, line := range []string{
		"not-a-hash",
		strings.ToUpper(hashOf("x")),
		hashOf("x")[:63],
		hashOf("x") + " alice",
	} {
		if _, err := ParsePasses(strings.NewReader(line)); err == nil {
			t.Errorf("ParsePasses(%q) succeeded", line)
		}
	}
}

func TestParsePassesErrorHidesLine(t *testing.T) {
	_, err := ParsePasses(strings.NewReader("\nsecret-looking-line"))
	if err == nil || strings.Contains(err.Error(), "secret") || !strings.Contains(err.Error(), "line 2") {
		t.Fatalf("error = %v", err)
	}
}

func TestEmptyPassesFileAcceptsNoPass(t *testing.T) {
	passes, err := ParsePasses(strings.NewReader(""))
	if err != nil || passes.Valid("") {
		t.Fatalf("passes = %v, err = %v", passes, err)
	}
}
