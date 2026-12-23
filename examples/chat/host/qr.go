package main

import (
	"strings"

	"rsc.io/qr"
)

// qrText draws s as a QR code for the terminal, black on white whatever the
// terminal's colors. Each line holds two rows of modules (half blocks), with
// the 4-module quiet zone scanners need around the code.
func qrText(s string) (string, error) {
	code, err := qr.Encode(s, qr.L)
	if err != nil {
		return "", err
	}
	const quiet = 4
	dark := func(x, y int) bool {
		return x >= 0 && y >= 0 && x < code.Size && y < code.Size && code.Black(x, y)
	}
	glyphs := [2][2]string{{" ", "▄"}, {"▀", "█"}} // [top dark][bottom dark]
	var b strings.Builder
	for y := -quiet; y < code.Size+quiet; y += 2 {
		b.WriteString("\x1b[30;107m") // black on bright white
		for x := -quiet; x < code.Size+quiet; x++ {
			b.WriteString(glyphs[bit(dark(x, y))][bit(dark(x, y+1))])
		}
		b.WriteString("\x1b[0m\n")
	}
	return b.String(), nil
}

func bit(b bool) int {
	if b {
		return 1
	}
	return 0
}
