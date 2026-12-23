// Command host is the host side of the sample chat: a terminal that chats
// with a browser through the relay, end-to-end encrypted. The relay sees only
// ciphertext. See ../README.md.
//
//	RELAY_PASS=... go run . [-url wss://relay.example.com/v1/connect] [-page URL] [-new-key]
//
// With an https:// page, it also prints the pairing link as a QR code.
package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	mrand "math/rand/v2"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/coder/websocket"
)

func main() {
	relayURL := flag.String("url", "ws://127.0.0.1:8080/v1/connect", "the relay's WebSocket URL")
	page := flag.String("page", "", "where the browser page is served (default: the local ../web/index.html)")
	newKey := flag.Bool("new-key", false, "make a new pairing key, which unpairs the browser")
	flag.Parse()
	pass := os.Getenv("RELAY_PASS")
	if pass == "" || flag.NArg() > 0 {
		fmt.Fprintln(os.Stderr, "Set RELAY_PASS to your relay pass. Flags: -url, -page, -new-key.")
		os.Exit(2)
	}
	if err := start(*relayURL, *page, pass, *newKey); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func start(relayURL, page, pass string, newKey bool) error {
	if page == "" {
		abs, err := filepath.Abs("../web/index.html")
		if err != nil {
			return err
		}
		page = (&url.URL{Scheme: "file", Path: abs}).String()
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	key, err := loadKey(filepath.Join(home, ".config", "relay-chat", "key"), newKey)
	if err != nil {
		return err
	}
	link := pairingLink(page, key, relayURL)
	fmt.Println("Open this link in the browser to pair. It carries the key: keep it to yourself.")
	fmt.Println("  " + link)
	if strings.HasPrefix(page, "https://") { // a phone can open it: show it as a QR code too
		code, err := qrText(link)
		if err != nil {
			return err
		}
		fmt.Print("Or scan it with the phone's camera:\n\n" + code + "\n")
	}
	fmt.Println("Type a line and press Enter to send it; Ctrl-D quits.")
	cfg := config{relayURL: relayURL, pass: pass, key: key, minBackoff: time.Second, maxBackoff: time.Minute}
	return run(context.Background(), cfg, readLines(os.Stdin), os.Stdout)
}

// loadKey reads the pairing key, or makes one if there's none or fresh is set.
func loadKey(path string, fresh bool) ([]byte, error) {
	if !fresh {
		key, err := os.ReadFile(path)
		if err == nil && len(key) == 32 {
			return key, nil
		}
		if err == nil {
			return nil, fmt.Errorf("%s isn't a pairing key: make a new one with -new-key", path)
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
	}
	key := make([]byte, 32)
	rand.Read(key) // never fails
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	return key, os.WriteFile(path, key, 0o600)
}

// pairingLink carries the key and relay in the fragment, which browsers never send to a server.
func pairingLink(page string, key []byte, relayURL string) string {
	return page + "#k=" + base64.RawURLEncoding.EncodeToString(key) + "&r=" + url.QueryEscape(relayURL)
}

// readLines sends stdin's lines and closes the channel at the end of input.
func readLines(r io.Reader) <-chan string {
	lines := make(chan string)
	go func() {
		defer close(lines)
		sc := bufio.NewScanner(r)
		sc.Buffer(nil, 4*maxMessage) // longer lines are refused with a message, not cut
		for sc.Scan() {
			lines <- sc.Text()
		}
	}()
	return lines
}

type config struct {
	relayURL, pass         string
	key                    []byte
	minBackoff, maxBackoff time.Duration
}

// seqs are the sequence numbers so far: the last one sent and the highest
// received. They carry over reconnects.
type seqs struct{ sent, seen uint64 }

// Close codes after which retrying can't help.
var stopCodes = map[websocket.StatusCode]bool{
	4400: true, // a bug in this program
	4401: true, // the relay pass is wrong or revoked
	4409: true, // another host with the same pairing key took over
}

var meanings = map[websocket.StatusCode]string{
	4400: "protocol error",
	4401: "invalid relay pass",
	4404: "host offline",
	4408: "handshake timeout",
	4409: "replaced by another host with the same pairing key",
	4413: "frame too large",
	4429: "rate limit exceeded, or the relay is full",
	1006: "connection lost",
}

// errQuit: the input ended (Ctrl-D).
var errQuit = errors.New("quit")

// run connects to the relay and reconnects with backoff until the input ends
// (nil) or the relay refuses in a way retrying can't fix.
func run(ctx context.Context, cfg config, lines <-chan string, out io.Writer) error {
	k := hostKeys(cfg.key)
	var s seqs
	for attempt := 0; ; attempt++ {
		var ready bool
		var err error
		s, ready, err = session(ctx, cfg, k, s, lines, out)
		if errors.Is(err, errQuit) {
			return nil
		}
		if code := websocket.CloseStatus(err); code != -1 {
			fmt.Fprintf(out, "relay: closed: %d %s\n", code, meanings[code])
			if stopCodes[code] {
				return fmt.Errorf("stopped: %d %s", code, meanings[code])
			}
		} else {
			fmt.Fprintf(out, "relay: %v\n", err)
		}
		if ready {
			attempt = 0
		}
		if err := wait(ctx, backoff(cfg, attempt), lines, out); err != nil {
			return nil // the input ended while waiting
		}
	}
}

// backoff doubles from minBackoff up to maxBackoff, with jitter: half of it is random.
func backoff(cfg config, attempt int) time.Duration {
	d := cfg.maxBackoff
	if attempt < 30 {
		d = min(cfg.maxBackoff, cfg.minBackoff<<attempt)
	}
	return d/2 + mrand.N(d/2+1)
}

// wait waits d, refusing lines meanwhile. It returns errQuit if the input ends.
func wait(ctx context.Context, d time.Duration, lines <-chan string, out io.Writer) error {
	fmt.Fprintf(out, "relay: reconnecting in %s\n", d.Round(100*time.Millisecond))
	timer := time.NewTimer(d)
	defer timer.Stop()
	for {
		select {
		case <-timer.C:
			return nil
		case <-ctx.Done():
			return errQuit
		case _, ok := <-lines:
			if !ok {
				return errQuit
			}
			fmt.Fprintln(out, "not sent: not connected to the relay")
		}
	}
}

type frame struct {
	typ  websocket.MessageType
	data []byte
	err  error
}

// control is a text frame from the relay.
type control struct {
	Type       string `json:"type"`        // ready or peer
	PeerOnline bool   `json:"peer_online"` // ready
	Online     bool   `json:"online"`      // peer
}

// session runs one connection until it ends. It returns the sequence numbers
// so far, whether the relay said ready, and what ended it (errQuit: the input).
// Only this goroutine writes to out and to the connection.
func session(ctx context.Context, cfg config, k keys, s seqs, lines <-chan string, out io.Writer) (seqs, bool, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, cfg.relayURL, nil)
	if err != nil {
		return s, false, err
	}
	defer conn.CloseNow()
	conn.SetReadLimit(2 << 20)
	hello, _ := json.Marshal(map[string]any{"v": 1, "role": "host", "channel": k.channel, "pass": cfg.pass})
	if err := write(ctx, conn, websocket.MessageText, hello); err != nil {
		return s, false, err
	}

	frames := make(chan frame)
	go func() { // ends when the connection does: CloseNow or cancel stop Read
		for {
			typ, data, err := conn.Read(ctx)
			select {
			case frames <- frame{typ, data, err}:
			case <-ctx.Done():
				return
			}
			if err != nil {
				return
			}
		}
	}()

	ready, online := false, false
	for {
		select {
		case line, ok := <-lines:
			if !ok {
				conn.Close(websocket.StatusNormalClosure, "bye")
				return s, ready, errQuit
			}
			switch {
			case !online:
				fmt.Fprintln(out, "not sent: the browser is offline")
			case len(line) > maxMessage:
				fmt.Fprintf(out, "not sent: longer than %d bytes\n", maxMessage)
			default:
				s.sent = nextSeq(s.sent, time.Now())
				if err := write(ctx, conn, websocket.MessageBinary, sealRandom(k.send, s.sent, line)); err != nil {
					return s, ready, err
				}
			}
		case f := <-frames:
			if f.err != nil {
				return s, ready, f.err
			}
			if f.typ == websocket.MessageText {
				var c control
				_ = json.Unmarshal(f.data, &c)
				switch c.Type {
				case "ready":
					ready, online = true, c.PeerOnline
					fmt.Fprintf(out, "relay: connected, the browser is %s\n", onOff(online))
				case "peer":
					online = c.Online
					fmt.Fprintf(out, "peer: the browser is %s\n", onOff(online))
				}
				continue
			}
			seq, msg, ok := receive(k.recv, f.data, s.seen)
			if !ok {
				fmt.Fprintln(out, "dropped a frame: it didn't decrypt, or was a replay")
				continue
			}
			s.seen = seq
			fmt.Fprintln(out, "< "+msg)
		}
	}
}

func write(ctx context.Context, conn *websocket.Conn, typ websocket.MessageType, data []byte) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	return conn.Write(ctx, typ, data)
}

func onOff(online bool) string {
	if online {
		return "online"
	}
	return "offline"
}
