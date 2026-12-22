package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// syncBuffer is the host's output, read by the test while the host writes it.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

var testKey = bytes.Repeat([]byte{7}, 32)

// fakeRelay serves each connection with the next handler, in order.
func fakeRelay(t *testing.T, handlers ...func(t *testing.T, conn *websocket.Conn)) string {
	t.Helper()
	next := make(chan func(*testing.T, *websocket.Conn), len(handlers))
	for _, h := range handlers {
		next <- h
	}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		select {
		case h := <-next:
			h(t, conn)
		default:
			t.Error("more connections than expected")
		}
	}))
	t.Cleanup(ts.Close)
	return "ws" + strings.TrimPrefix(ts.URL, "http")
}

func ctx(t *testing.T) context.Context {
	c, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	t.Cleanup(cancel)
	return c
}

// expectHello reads the host's hello and checks it.
func expectHello(t *testing.T, conn *websocket.Conn) {
	t.Helper()
	typ, data, err := conn.Read(ctx(t))
	if err != nil || typ != websocket.MessageText {
		t.Errorf("hello: %v %v", typ, err)
		return
	}
	var h map[string]any
	_ = json.Unmarshal(data, &h)
	want := map[string]any{"v": 1.0, "role": "host", "channel": hostKeys(testKey).channel, "pass": "p"}
	for k, v := range want {
		if h[k] != v {
			t.Errorf("hello %s = %v, want %v", k, h[k], v)
		}
	}
}

func send(t *testing.T, conn *websocket.Conn, typ websocket.MessageType, data string) {
	t.Helper()
	if err := conn.Write(ctx(t), typ, []byte(data)); err != nil {
		t.Error(err)
	}
}

func startHost(t *testing.T, url string) (chan string, *syncBuffer, chan error) {
	cfg := config{relayURL: url, pass: "p", key: testKey, minBackoff: 10 * time.Millisecond, maxBackoff: 20 * time.Millisecond}
	lines, out, done := make(chan string), &syncBuffer{}, make(chan error, 1)
	go func() { done <- run(context.Background(), cfg, lines, out) }()
	return lines, out, done
}

func finished(t *testing.T, done chan error) error {
	t.Helper()
	select {
	case err := <-done:
		return err
	case <-time.After(3 * time.Second):
		t.Fatal("the host didn't stop")
		return nil
	}
}

func TestChat(t *testing.T) {
	browserSend := newAEAD(derive(testKey, infoClientToHost))
	browserRecv := newAEAD(derive(testKey, infoHostToClient))
	got := make(chan string, 1)
	url := fakeRelay(t, func(t *testing.T, conn *websocket.Conn) {
		expectHello(t, conn)
		send(t, conn, websocket.MessageText, `{"type":"ready","peer_online":false}`)
		send(t, conn, websocket.MessageText, `{"type":"peer","online":true}`)
		frame := sealRandom(browserSend, 5, "hi from the browser")
		send(t, conn, websocket.MessageBinary, string(frame))
		send(t, conn, websocket.MessageBinary, string(frame)) // a replay
		_, data, err := conn.Read(ctx(t))
		if err != nil {
			t.Error(err)
			return
		}
		_, msg, ok := receive(browserRecv, data, 0)
		if !ok {
			t.Error("the browser can't open the host's frame")
		}
		got <- msg
		_, _, err = conn.Read(ctx(t))
		if websocket.CloseStatus(err) != websocket.StatusNormalClosure {
			t.Errorf("host closed with %v", err)
		}
	})
	lines, out, done := startHost(t, url)
	waitFor(t, "the message", func() bool { return strings.Contains(out.String(), "< hi from the browser\n") })
	waitFor(t, "the replay dropped", func() bool { return strings.Contains(out.String(), "dropped a frame") })
	lines <- "hi from the host"
	if msg := <-got; msg != "hi from the host" {
		t.Errorf("the browser got %q", msg)
	}
	close(lines)
	if err := finished(t, done); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"relay: connected, the browser is offline", "peer: the browser is online"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
}

func TestNotSentWhileTheBrowserIsOffline(t *testing.T) {
	url := fakeRelay(t, func(t *testing.T, conn *websocket.Conn) {
		expectHello(t, conn)
		send(t, conn, websocket.MessageText, `{"type":"ready","peer_online":false}`)
		_, _, _ = conn.Read(ctx(t)) // until the host closes
	})
	lines, out, done := startHost(t, url)
	waitFor(t, "ready", func() bool { return strings.Contains(out.String(), "relay: connected") })
	lines <- "hello?"
	close(lines)
	finished(t, done)
	if !strings.Contains(out.String(), "not sent: the browser is offline") {
		t.Errorf("output:\n%s", out)
	}
}

func TestReconnects(t *testing.T) {
	url := fakeRelay(t,
		func(t *testing.T, conn *websocket.Conn) {
			expectHello(t, conn)
			conn.Close(4429, "relay full")
		},
		func(t *testing.T, conn *websocket.Conn) {
			expectHello(t, conn)
			send(t, conn, websocket.MessageText, `{"type":"ready","peer_online":true}`)
			_, _, _ = conn.Read(ctx(t))
		},
	)
	lines, out, done := startHost(t, url)
	waitFor(t, "the second connection", func() bool { return strings.Contains(out.String(), "relay: connected, the browser is online") })
	close(lines)
	if err := finished(t, done); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "relay: closed: 4429 rate limit exceeded, or the relay is full") {
		t.Errorf("output:\n%s", out)
	}
}

func TestStopsOnInvalidPass(t *testing.T) {
	url := fakeRelay(t, func(t *testing.T, conn *websocket.Conn) {
		expectHello(t, conn)
		conn.Close(4401, "invalid relay pass")
	})
	_, out, done := startHost(t, url)
	err := finished(t, done)
	if err == nil || !strings.Contains(err.Error(), "4401") {
		t.Fatalf("run: %v\n%s", err, out)
	}
}

func TestBackoff(t *testing.T) {
	cfg := config{minBackoff: time.Second, maxBackoff: time.Minute}
	for attempt, max := range map[int]time.Duration{0: time.Second, 3: 8 * time.Second, 6: time.Minute, 100: time.Minute} {
		for range 20 {
			if d := backoff(cfg, attempt); d < max/2 || d > max {
				t.Errorf("attempt %d: %s, want %s to %s", attempt, d, max/2, max)
			}
		}
	}
}

func TestLoadKey(t *testing.T) {
	path := filepath.Join(t.TempDir(), "dir", "key")
	a, err := loadKey(path, false)
	if err != nil || len(a) != 32 {
		t.Fatalf("new key: %v", err)
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", info.Mode().Perm())
	}
	b, _ := loadKey(path, false)
	c, _ := loadKey(path, true)
	if !bytes.Equal(a, b) || bytes.Equal(a, c) {
		t.Error("the key wasn't kept, or -new-key didn't make a new one")
	}
	os.WriteFile(path, []byte("short"), 0o600)
	if _, err := loadKey(path, false); err == nil {
		t.Error("a broken key file was accepted")
	}
}

func TestPairingLink(t *testing.T) {
	got := pairingLink("https://example.com/chat/", testKey, "wss://relay.example.com/v1/connect")
	want := "https://example.com/chat/#k=BwcHBwcHBwcHBwcHBwcHBwcHBwcHBwcHBwcHBwcHBwc&r=wss%3A%2F%2Frelay.example.com%2Fv1%2Fconnect"
	if got != want {
		t.Errorf("%s\nwant %s", got, want)
	}
}
