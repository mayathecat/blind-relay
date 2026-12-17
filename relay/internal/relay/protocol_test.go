package relay

import (
	"encoding/base64"
	"strings"
	"testing"
)

var testChannel = base64.RawURLEncoding.EncodeToString([]byte(strings.Repeat("c", 32)))

func TestParseHello(t *testing.T) {
	tests := []struct {
		name  string
		hello string
		ok    bool
	}{
		{"host", `{"v":1,"role":"host","channel":"` + testChannel + `","pass":"p"}`, true},
		{"client", `{"v":1,"role":"client","channel":"` + testChannel + `"}`, true},
		{"unknown fields ignored", `{"v":1,"role":"client","channel":"` + testChannel + `","x":1}`, true},
		{"not JSON", `hello`, false},
		{"missing version", `{"role":"client","channel":"` + testChannel + `"}`, false},
		{"version 2", `{"v":2,"role":"client","channel":"` + testChannel + `"}`, false},
		{"unknown role", `{"v":1,"role":"admin","channel":"` + testChannel + `"}`, false},
		{"missing channel", `{"v":1,"role":"client"}`, false},
		{"channel 31 bytes", `{"v":1,"role":"client","channel":"` + base64.RawURLEncoding.EncodeToString(make([]byte, 31)) + `"}`, false},
		{"channel 33 bytes", `{"v":1,"role":"client","channel":"` + base64.RawURLEncoding.EncodeToString(make([]byte, 33)) + `"}`, false},
		{"channel with padding", `{"v":1,"role":"client","channel":"` + base64.URLEncoding.EncodeToString(make([]byte, 32)) + `"}`, false},
		{"channel standard base64", `{"v":1,"role":"client","channel":"` + strings.Repeat("+", 43) + `"}`, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ParseHello([]byte(tt.hello))
			if (err == nil) != tt.ok {
				t.Fatalf("ParseHello(%s) error = %v, want ok %v", tt.hello, err, tt.ok)
			}
		})
	}
}

func TestControlMessages(t *testing.T) {
	if got := string(readyMessage(true)); got != `{"type":"ready","peer_online":true}` {
		t.Errorf("readyMessage = %s", got)
	}
	if got := string(peerMessage(false)); got != `{"type":"peer","online":false}` {
		t.Errorf("peerMessage = %s", got)
	}
}
