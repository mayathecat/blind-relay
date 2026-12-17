package relay

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
)

// Passes is the set of valid relay pass hashes (lowercase hex SHA-256 of the pass string).
type Passes map[string]struct{}

var hashLine = regexp.MustCompile(`^[0-9a-f]{64}$`)

// ParsePasses reads a hashes file: one hash per line; blank lines and lines starting with # are ignored.
func ParsePasses(r io.Reader) (Passes, error) {
	passes := Passes{}
	scanner := bufio.NewScanner(r)
	for n := 1; scanner.Scan(); n++ {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if !hashLine.MatchString(line) {
			return nil, fmt.Errorf("line %d: not a lowercase hex SHA-256", n)
		}
		passes[line] = struct{}{}
	}
	return passes, scanner.Err()
}

// LoadPasses reads the hashes file at path.
func LoadPasses(path string) (Passes, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	passes, err := ParsePasses(f)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return passes, nil
}

// Valid reports whether pass is one of the relay passes.
func (p Passes) Valid(pass string) bool {
	sum := sha256.Sum256([]byte(pass))
	_, ok := p[hex.EncodeToString(sum[:])]
	return ok
}
