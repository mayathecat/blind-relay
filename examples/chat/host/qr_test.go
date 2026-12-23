package main

import (
	"strings"
	"testing"

	"rsc.io/qr"
)

// The drawing, read back module by module, is the code qr.Encode made.
func TestQRTextDrawsTheCode(t *testing.T) {
	link := "https://example.github.io/blind-relay/#k=AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8&r=wss%3A%2F%2Frelay.example.com%2Fv1%2Fconnect"
	text, err := qrText(link)
	if err != nil {
		t.Fatal(err)
	}
	code, err := qr.Encode(link, qr.L)
	if err != nil {
		t.Fatal(err)
	}
	const quiet = 4
	width := code.Size + 2*quiet
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	if want := (width + 1) / 2; len(lines) != want {
		t.Fatalf("%d lines, want %d", len(lines), want)
	}
	for i, line := range lines {
		line = strings.TrimSuffix(strings.TrimPrefix(line, "\x1b[30;107m"), "\x1b[0m")
		cells := []rune(line)
		if len(cells) != width {
			t.Fatalf("line %d is %d wide, want %d", i, len(cells), width)
		}
		for j, c := range cells {
			x, y := j-quiet, 2*i-quiet
			top := strings.ContainsRune("▀█", c)
			bottom := strings.ContainsRune("▄█", c)
			if top != black(code, x, y) || bottom != black(code, x, y+1) {
				t.Fatalf("module (%d, %d) drawn wrong: %q", x, y, c)
			}
		}
	}
}

func black(c *qr.Code, x, y int) bool {
	return x >= 0 && y >= 0 && x < c.Size && y < c.Size && c.Black(x, y)
}
