// Command peer is a test peer: it joins a channel on the relay, sends each
// line of stdin as a binary frame and prints what arrives. Frames are plain
// text, not encrypted: it tests the relay, not the peers.
//
//	RELAY_PASS=... go run ./cmd/peer -role host        # prints a new channel ID
//	go run ./cmd/peer -role client -channel <channel ID>
package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"sync/atomic"

	"github.com/coder/websocket"

	"relay"
)

const maxLine = 2 << 20 // longer than the relay's 1 MiB frame limit, so 4413 can be tried

func main() {
	url := flag.String("url", "ws://127.0.0.1:8080/v1/connect", "relay URL")
	role := flag.String("role", "host", "host or client")
	channel := flag.String("channel", "", "channel ID (a host without one gets a new one)")
	flag.Parse()
	pass := os.Getenv("RELAY_PASS")
	if *role == string(relay.Host) && *channel == "" {
		*channel = newChannel()
	}
	if (*role != string(relay.Host) && *role != string(relay.Client)) || *channel == "" ||
		(*role == string(relay.Host) && pass == "") {
		fmt.Fprintln(os.Stderr, "-role host (with RELAY_PASS set) or -role client -channel <channel ID>")
		os.Exit(2)
	}
	fmt.Println("channel:", *channel)
	if code := run(context.Background(), *url, hello(relay.Role(*role), *channel, pass), os.Stdin, os.Stdout); code != websocket.StatusNormalClosure {
		os.Exit(1)
	}
}

func newChannel() string {
	id := make([]byte, 32)
	rand.Read(id) // never fails
	return base64.RawURLEncoding.EncodeToString(id)
}

func hello(role relay.Role, channel, pass string) []byte {
	if role == relay.Client {
		pass = "" // a client never sends the relay pass
	}
	b, _ := json.Marshal(struct {
		V       int        `json:"v"`
		Role    relay.Role `json:"role"`
		Channel string     `json:"channel"`
		Pass    string     `json:"pass,omitempty"`
	}{1, role, channel, pass})
	return b
}

// run joins with hello, sends each line of in, and writes what happens to out
// until the connection closes. It returns the close code; when in ends, it
// closes normally (1000).
func run(ctx context.Context, url string, hello []byte, in io.Reader, out io.Writer) websocket.StatusCode {
	conn, _, err := websocket.Dial(ctx, url, nil)
	if err != nil {
		fmt.Fprintln(out, "can't connect:", err)
		return -1
	}
	defer conn.CloseNow()
	conn.SetReadLimit(maxLine)
	if err := conn.Write(ctx, websocket.MessageText, hello); err != nil {
		fmt.Fprintln(out, "can't send hello:", err)
		return -1
	}

	var inEnded atomic.Bool
	go func() {
		lines := bufio.NewScanner(in)
		lines.Buffer(make([]byte, 64<<10), maxLine)
		for lines.Scan() {
			if conn.Write(ctx, websocket.MessageBinary, lines.Bytes()) != nil {
				return // the read loop reports why
			}
		}
		inEnded.Store(true)
		conn.Close(websocket.StatusNormalClosure, "")
	}()

	for {
		typ, data, err := conn.Read(ctx)
		if err != nil {
			code := websocket.CloseStatus(err)
			if inEnded.Load() {
				code = websocket.StatusNormalClosure
			}
			fmt.Fprintln(out, "closed:", describe(code))
			return code
		}
		if typ == websocket.MessageBinary {
			fmt.Fprintf(out, "peer: %s\n", data)
		} else {
			fmt.Fprintln(out, "relay:", control(data))
		}
	}
}

// control turns a control message from the relay into a line to show.
func control(data []byte) string {
	var m struct {
		Type       string `json:"type"`
		PeerOnline bool   `json:"peer_online"`
		Online     bool   `json:"online"`
	}
	if json.Unmarshal(data, &m) != nil {
		return string(data)
	}
	switch m.Type {
	case "ready":
		return "ready, " + online(m.PeerOnline)
	case "peer":
		return online(m.Online)
	}
	return string(data)
}

func online(on bool) string {
	if on {
		return "peer online"
	}
	return "peer offline"
}

var meanings = map[websocket.StatusCode]string{
	websocket.StatusNormalClosure: "normal",
	relay.CodeProtocolError:       "protocol error",
	relay.CodeInvalidPass:         "invalid relay pass",
	relay.CodeHostOffline:         "host offline",
	relay.CodeHandshakeTimeout:    "handshake timeout",
	relay.CodeReplaced:            "replaced by a newer connection",
	relay.CodeFrameTooLarge:       "frame too large",
	relay.CodeRateLimited:         "rate limited, or the relay is full",
}

func describe(code websocket.StatusCode) string {
	if code == -1 {
		return "1006 no close frame (connection lost)"
	}
	if m, ok := meanings[code]; ok {
		return fmt.Sprintf("%d %s", code, m)
	}
	return fmt.Sprint(int(code))
}
