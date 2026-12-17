// Package relay matches a host and a client by channel and forwards binary
// frames between them. See docs/specs/relay-service-spec.md.
package relay

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/coder/websocket"
)

// Close codes sent to peers.
const (
	CodeProtocolError    websocket.StatusCode = 4400
	CodeInvalidPass      websocket.StatusCode = 4401
	CodeHostOffline      websocket.StatusCode = 4404
	CodeHandshakeTimeout websocket.StatusCode = 4408
	CodeReplaced         websocket.StatusCode = 4409
	CodeFrameTooLarge    websocket.StatusCode = 4413
	CodeRateLimited      websocket.StatusCode = 4429
)

// Role of a peer on a channel.
type Role string

const (
	Host   Role = "host"
	Client Role = "client"
)

// Hello is the first frame a peer sends.
type Hello struct {
	V       int    `json:"v"`
	Role    Role   `json:"role"`
	Channel string `json:"channel"`
	Pass    string `json:"pass"`
}

const channelIDBytes = 32

// ParseHello validates a hello frame. It doesn't check the relay pass.
func ParseHello(data []byte) (Hello, error) {
	var h Hello
	if err := json.Unmarshal(data, &h); err != nil {
		return Hello{}, errors.New("hello is not valid JSON")
	}
	if h.V != 1 {
		return Hello{}, fmt.Errorf("unsupported version %d", h.V)
	}
	if h.Role != Host && h.Role != Client {
		return Hello{}, errors.New("unknown role")
	}
	id, err := base64.RawURLEncoding.DecodeString(h.Channel)
	if err != nil || len(id) != channelIDBytes {
		return Hello{}, errors.New("channel is not 32 bytes of base64url")
	}
	return h, nil
}

func readyMessage(peerOnline bool) []byte {
	return mustJSON(struct {
		Type       string `json:"type"`
		PeerOnline bool   `json:"peer_online"`
	}{"ready", peerOnline})
}

func peerMessage(online bool) []byte {
	return mustJSON(struct {
		Type   string `json:"type"`
		Online bool   `json:"online"`
	}{"peer", online})
}

func mustJSON(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err) // only fixed structs of bools and strings are marshalled
	}
	return b
}
