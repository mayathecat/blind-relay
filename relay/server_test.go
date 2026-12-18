package relay

// Integration tests: a real relay over HTTP with real WebSocket peers.

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
)

const testPass = "test-pass"

// testConfig has a short handshake timeout and keep-alive slow enough that
// test peers, which only read when a test asks them to, aren't pinged out.
func testConfig() Config {
	c := DefaultConfig()
	c.HandshakeTimeout = Duration(200 * time.Millisecond)
	c.PingInterval = Duration(time.Minute)
	c.WriteTimeout = Duration(time.Second)
	c.HandshakesPerIPPerMinute = 1000 // all test peers come from 127.0.0.1
	c.ConnectionsPerIP = 1000
	return c
}

// logBuffer collects the relay's log lines; safe for concurrent use.
type logBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *logBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *logBuffer) lines() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return strings.Split(strings.TrimSpace(b.buf.String()), "\n")
}

// startRelay starts a relay whose state has the relay pass testPass, named "test".
func startRelay(t *testing.T, cfg Config) (*Server, *httptest.Server, *logBuffer) {
	t.Helper()
	logs := &logBuffer{}
	cfg.StateFile = filepath.Join(t.TempDir(), "state.json")
	state := emptyState()
	state.Passes = []Pass{{Name: "test", SHA256: hashString(testPass), Created: t0}}
	if err := writeState(cfg.StateFile, state); err != nil {
		t.Fatal(err)
	}
	s, err := NewServer(cfg, slog.New(slog.NewJSONHandler(logs, nil)))
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(ts.Close)
	return s, ts, logs
}

func wsURL(ts *httptest.Server) string {
	return "ws" + strings.TrimPrefix(ts.URL, "http") + "/v1/connect"
}

func timeout(t *testing.T) context.Context {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func dial(t *testing.T, ts *httptest.Server) *websocket.Conn {
	t.Helper()
	conn, _, err := websocket.Dial(timeout(t), wsURL(ts), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.CloseNow() })
	return conn
}

// dialFrom dials as if through Caddy from ip: the test client connects from 127.0.0.1.
func dialFrom(t *testing.T, ts *httptest.Server, ip string) *websocket.Conn {
	t.Helper()
	opts := &websocket.DialOptions{HTTPHeader: http.Header{"X-Forwarded-For": {ip}}}
	conn, _, err := websocket.Dial(timeout(t), wsURL(ts), opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.CloseNow() })
	return conn
}

func hostHello(channel string) string {
	return `{"v":1,"role":"host","channel":"` + channel + `","pass":"` + testPass + `"}`
}

func clientHello(channel string) string {
	return `{"v":1,"role":"client","channel":"` + channel + `"}`
}

func sendText(t *testing.T, conn *websocket.Conn, msg string) {
	t.Helper()
	if err := conn.Write(timeout(t), websocket.MessageText, []byte(msg)); err != nil {
		t.Fatal(err)
	}
}

func sendBinary(t *testing.T, conn *websocket.Conn, msg string) {
	t.Helper()
	if err := conn.Write(timeout(t), websocket.MessageBinary, []byte(msg)); err != nil {
		t.Fatal(err)
	}
}

func expect(t *testing.T, conn *websocket.Conn, typ websocket.MessageType, want string) {
	t.Helper()
	gotType, got, err := conn.Read(timeout(t))
	if err != nil {
		t.Fatalf("waiting for %q: %v", want, err)
	}
	if gotType != typ || string(got) != want {
		t.Fatalf("got %v %q, want %v %q", gotType, got, typ, want)
	}
}

func expectClose(t *testing.T, conn *websocket.Conn, code websocket.StatusCode) {
	t.Helper()
	for {
		_, _, err := conn.Read(timeout(t))
		if err == nil {
			continue
		}
		if got := websocket.CloseStatus(err); got != code {
			t.Fatalf("closed with %d (%v), want %d", got, err, code)
		}
		return
	}
}

// join dials, sends hello and expects "ready".
func join(t *testing.T, ts *httptest.Server, hello string, peerOnline bool) *websocket.Conn {
	t.Helper()
	conn := dial(t, ts)
	sendText(t, conn, hello)
	expect(t, conn, websocket.MessageText, string(readyMessage(peerOnline)))
	return conn
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestForwardBothWays(t *testing.T) {
	_, ts, _ := startRelay(t, testConfig())
	host := join(t, ts, hostHello(testChannel), false)
	client := join(t, ts, clientHello(testChannel), true)
	expect(t, host, websocket.MessageText, `{"type":"peer","online":true}`)

	sendBinary(t, host, "to client")
	expect(t, client, websocket.MessageBinary, "to client")
	sendBinary(t, client, "to host")
	expect(t, host, websocket.MessageBinary, "to host")
}

func TestChannelsAreSeparate(t *testing.T) {
	_, ts, _ := startRelay(t, testConfig())
	other := strings.Repeat("A", 43)
	hostA := join(t, ts, hostHello(testChannel), false)
	hostB := join(t, ts, hostHello(other), false)
	clientB := join(t, ts, clientHello(other), true)
	expect(t, hostB, websocket.MessageText, `{"type":"peer","online":true}`)

	sendBinary(t, hostA, "for nobody")
	sendBinary(t, hostB, "for B")
	expect(t, clientB, websocket.MessageBinary, "for B")
}

func TestClientWithoutHostIsRefused(t *testing.T) {
	_, ts, _ := startRelay(t, testConfig())
	conn := dial(t, ts)
	sendText(t, conn, clientHello(testChannel))
	expectClose(t, conn, CodeHostOffline)
}

func TestHandshakeErrors(t *testing.T) {
	_, ts, _ := startRelay(t, testConfig())
	tests := []struct {
		name  string
		send  func(*websocket.Conn)
		close websocket.StatusCode
	}{
		{"bad JSON", func(c *websocket.Conn) { sendText(t, c, "hi") }, CodeProtocolError},
		{"version 2", func(c *websocket.Conn) {
			sendText(t, c, strings.Replace(clientHello(testChannel), `"v":1`, `"v":2`, 1))
		}, CodeProtocolError},
		{"binary hello", func(c *websocket.Conn) { sendBinary(t, c, hostHello(testChannel)) }, CodeProtocolError},
		{"wrong pass", func(c *websocket.Conn) {
			sendText(t, c, strings.Replace(hostHello(testChannel), testPass, "wrong", 1))
		}, CodeInvalidPass},
		{"no pass", func(c *websocket.Conn) {
			sendText(t, c, `{"v":1,"role":"host","channel":"`+testChannel+`"}`)
		}, CodeInvalidPass},
		{"no hello", func(*websocket.Conn) {}, CodeHandshakeTimeout},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			conn := dial(t, ts)
			tt.send(conn)
			expectClose(t, conn, tt.close)
		})
	}
}

func TestTextFrameAfterHandshakeIsProtocolError(t *testing.T) {
	_, ts, _ := startRelay(t, testConfig())
	host := join(t, ts, hostHello(testChannel), false)
	sendText(t, host, `{"type":"ready"}`)
	expectClose(t, host, CodeProtocolError)
}

func TestHostLeavingClosesClient(t *testing.T) {
	_, ts, _ := startRelay(t, testConfig())
	host := join(t, ts, hostHello(testChannel), false)
	client := join(t, ts, clientHello(testChannel), true)

	host.Close(websocket.StatusNormalClosure, "")
	expectClose(t, client, CodeHostOffline)
}

func TestClientLeavingIsReported(t *testing.T) {
	_, ts, _ := startRelay(t, testConfig())
	host := join(t, ts, hostHello(testChannel), false)
	client := join(t, ts, clientHello(testChannel), true)
	expect(t, host, websocket.MessageText, `{"type":"peer","online":true}`)

	client.Close(websocket.StatusNormalClosure, "")
	expect(t, host, websocket.MessageText, `{"type":"peer","online":false}`)
}

func TestFramesToAbsentPeerAreDropped(t *testing.T) {
	_, ts, _ := startRelay(t, testConfig())
	host := join(t, ts, hostHello(testChannel), false)
	sendBinary(t, host, "dropped")

	client := join(t, ts, clientHello(testChannel), true)
	expect(t, host, websocket.MessageText, `{"type":"peer","online":true}`)
	sendBinary(t, host, "kept")
	expect(t, client, websocket.MessageBinary, "kept")
}

func TestNewHostReplacesOld(t *testing.T) {
	_, ts, _ := startRelay(t, testConfig())
	host1 := join(t, ts, hostHello(testChannel), false)
	client := join(t, ts, clientHello(testChannel), true)

	host2 := join(t, ts, hostHello(testChannel), true)
	expectClose(t, host1, CodeReplaced)
	expect(t, client, websocket.MessageText, `{"type":"peer","online":false}`)
	expect(t, client, websocket.MessageText, `{"type":"peer","online":true}`)

	sendBinary(t, client, "to new host")
	expect(t, host2, websocket.MessageBinary, "to new host")
}

func TestNewClientReplacesOld(t *testing.T) {
	_, ts, _ := startRelay(t, testConfig())
	host := join(t, ts, hostHello(testChannel), false)
	client1 := join(t, ts, clientHello(testChannel), true)
	expect(t, host, websocket.MessageText, `{"type":"peer","online":true}`)

	client2 := join(t, ts, clientHello(testChannel), true)
	expectClose(t, client1, CodeReplaced)
	expect(t, host, websocket.MessageText, `{"type":"peer","online":false}`)
	expect(t, host, websocket.MessageText, `{"type":"peer","online":true}`)

	sendBinary(t, host, "to new client")
	expect(t, client2, websocket.MessageBinary, "to new client")
}

func TestKeepAlive(t *testing.T) {
	cfg := testConfig()
	cfg.PingInterval = Duration(30 * time.Millisecond)
	cfg.PongTimeout = Duration(50 * time.Millisecond)
	s, ts, _ := startRelay(t, cfg)

	// A host that reads answers pings and stays.
	alive := join(t, ts, hostHello(testChannel), false)
	go func() {
		for {
			if _, _, err := alive.Read(context.Background()); err != nil {
				return
			}
		}
	}()
	time.Sleep(200 * time.Millisecond)
	join(t, ts, clientHello(testChannel), true)

	// A host that stops reading never answers and is closed.
	s2, ts2, _ := startRelay(t, cfg)
	join(t, ts2, hostHello(testChannel), false)
	waitFor(t, "the silent host to be closed", func() bool { return s2.hub.size() == 0 })
	if s.hub.size() != 1 {
		t.Fatal("the answering host was closed")
	}
}

func TestNothingLeaks(t *testing.T) {
	s, ts, _ := startRelay(t, testConfig())
	before := runtime.NumGoroutine()

	host := join(t, ts, hostHello(testChannel), false)
	client := join(t, ts, clientHello(testChannel), true)
	host2 := join(t, ts, hostHello(testChannel), true)
	expectClose(t, host, CodeReplaced)
	sendBinary(t, client, "x")
	host2.CloseNow()
	expectClose(t, client, CodeHostOffline)

	waitFor(t, "connections to end", func() bool {
		return runtime.NumGoroutine() <= before
	})
	if s.hub.size() != 0 {
		t.Fatalf("hub has %d channels", s.hub.size())
	}
}

func TestHTTPRoutes(t *testing.T) {
	_, ts, _ := startRelay(t, testConfig())
	for path, want := range map[string]int{
		"/healthz":      http.StatusOK,
		"/":             http.StatusNotFound,
		"/v1/connect/x": http.StatusNotFound,
		"/v1/redeem":    http.StatusMethodNotAllowed,
	} {
		resp, err := http.Get(ts.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != want {
			t.Errorf("GET %s = %d, want %d", path, resp.StatusCode, want)
		}
	}
}

func TestFrameTooLarge(t *testing.T) {
	cfg := testConfig()
	cfg.MaxFrameBytes = 200 // room for the hello
	_, ts, _ := startRelay(t, cfg)

	host := join(t, ts, hostHello(testChannel), false)
	client := join(t, ts, clientHello(testChannel), true)
	sendBinary(t, host, strings.Repeat("x", 200)) // exactly the limit: forwarded
	expect(t, client, websocket.MessageBinary, strings.Repeat("x", 200))
	sendBinary(t, host, strings.Repeat("x", 201))
	expectClose(t, host, CodeFrameTooLarge)
}

func TestHelloTooLarge(t *testing.T) {
	cfg := testConfig()
	cfg.MaxFrameBytes = 10
	_, ts, _ := startRelay(t, cfg)

	conn := dial(t, ts)
	sendText(t, conn, hostHello(testChannel))
	expectClose(t, conn, CodeFrameTooLarge)
}

func TestChannelFrameRate(t *testing.T) {
	cfg := testConfig()
	cfg.ChannelFramesPerSecond = 3
	_, ts, _ := startRelay(t, cfg)
	host := join(t, ts, hostHello(testChannel), false)
	client := join(t, ts, clientHello(testChannel), true)
	expect(t, host, websocket.MessageText, `{"type":"peer","online":true}`)

	for range 4 {
		sendBinary(t, client, "x")
	}
	expectClose(t, client, CodeRateLimited)
	for range 3 {
		expect(t, host, websocket.MessageBinary, "x")
	}
	expect(t, host, websocket.MessageText, `{"type":"peer","online":false}`)
}

func TestChannelRateIsPerDirection(t *testing.T) {
	cfg := testConfig()
	cfg.ChannelFramesPerSecond = 2
	_, ts, _ := startRelay(t, cfg)
	host := join(t, ts, hostHello(testChannel), false)
	client := join(t, ts, clientHello(testChannel), true)
	expect(t, host, websocket.MessageText, `{"type":"peer","online":true}`)

	for _, msg := range []string{"h1", "h2"} {
		sendBinary(t, host, msg)
		expect(t, client, websocket.MessageBinary, msg)
	}
	for _, msg := range []string{"c1", "c2"} {
		sendBinary(t, client, msg)
		expect(t, host, websocket.MessageBinary, msg)
	}
}

func TestChannelByteRate(t *testing.T) {
	cfg := testConfig()
	cfg.ChannelBytesPerMinute = 10
	_, ts, _ := startRelay(t, cfg)
	host := join(t, ts, hostHello(testChannel), false)

	sendBinary(t, host, "123456")
	sendBinary(t, host, "123456")
	expectClose(t, host, CodeRateLimited)
}

func TestHandshakesPerIP(t *testing.T) {
	cfg := testConfig()
	cfg.HandshakesPerIPPerMinute = 2
	_, ts, _ := startRelay(t, cfg)

	join(t, ts, hostHello(testChannel), false)
	join(t, ts, hostHello(strings.Repeat("B", 43)), false)
	expectClose(t, dial(t, ts), CodeRateLimited)
}

// Behind Caddy every connection comes from 127.0.0.1: the limits go by X-Forwarded-For.
func TestHandshakesPerForwardedIP(t *testing.T) {
	cfg := testConfig()
	cfg.HandshakesPerIPPerMinute = 1
	_, ts, _ := startRelay(t, cfg)

	a := dialFrom(t, ts, "198.51.100.1")
	sendText(t, a, hostHello(testChannel))
	expect(t, a, websocket.MessageText, string(readyMessage(false)))
	expectClose(t, dialFrom(t, ts, "198.51.100.1"), CodeRateLimited)

	b := dialFrom(t, ts, "198.51.100.2")
	sendText(t, b, clientHello(testChannel))
	expect(t, b, websocket.MessageText, string(readyMessage(true)))
}

func TestConnectionsPerIP(t *testing.T) {
	cfg := testConfig()
	cfg.ConnectionsPerIP = 1
	_, ts, _ := startRelay(t, cfg)

	a := dialFrom(t, ts, "198.51.100.1")
	sendText(t, a, hostHello(testChannel))
	expect(t, a, websocket.MessageText, string(readyMessage(false)))

	expectClose(t, dialFrom(t, ts, "198.51.100.1"), CodeRateLimited)

	b := dialFrom(t, ts, "198.51.100.2")
	sendText(t, b, clientHello(testChannel))
	expect(t, b, websocket.MessageText, string(readyMessage(true)))
}

func TestMaxChannels(t *testing.T) {
	cfg := testConfig()
	cfg.MaxChannels = 1
	_, ts, _ := startRelay(t, cfg)

	join(t, ts, hostHello(testChannel), false)
	conn := dial(t, ts)
	sendText(t, conn, hostHello(strings.Repeat("B", 43)))
	expectClose(t, conn, CodeRateLimited)
	join(t, ts, clientHello(testChannel), true)
}

func TestLogs(t *testing.T) {
	s, ts, logs := startRelay(t, testConfig())
	const payload = "SECRET-PAYLOAD"

	bad := dial(t, ts)
	sendText(t, bad, strings.Replace(hostHello(testChannel), testPass, testPass+"x", 1))
	expectClose(t, bad, CodeInvalidPass)

	host := join(t, ts, hostHello(testChannel), false)
	client := join(t, ts, clientHello(testChannel), true)
	expect(t, host, websocket.MessageText, `{"type":"peer","online":true}`)
	sendBinary(t, host, payload)
	expect(t, client, websocket.MessageBinary, payload)
	client.Close(websocket.StatusNormalClosure, "")
	expect(t, host, websocket.MessageText, `{"type":"peer","online":false}`)
	host.Close(websocket.StatusNormalClosure, "")

	waitFor(t, "3 log lines", func() bool { return len(logs.lines()) == 3 && s.hub.size() == 0 })
	all := strings.Join(logs.lines(), "\n")
	for _, secret := range []string{payload, testPass, testChannel, "127.0.0.1"} {
		if strings.Contains(all, secret) {
			t.Errorf("logs contain %q:\n%s", secret, all)
		}
	}

	type entry struct {
		Msg       string `json:"msg"`
		Role      string `json:"role"`
		Channel   string `json:"channel"`
		CloseCode int    `json:"close_code"`
		BytesIn   int    `json:"bytes_in"`
		BytesOut  int    `json:"bytes_out"`
	}
	got := map[string]entry{}
	for _, line := range logs.lines() {
		var e entry
		if err := json.Unmarshal([]byte(line), &e); err != nil || !strings.Contains(line, `"duration_ms":`) {
			t.Fatalf("bad log line: %s", line)
		}
		got[e.Role] = e
	}
	tag := channelTag(testChannel)
	want := map[string]entry{
		"":       {"connection", "", "", 4401, 0, 0},
		"host":   {"connection", "host", tag, 1000, len(payload), 0},
		"client": {"connection", "client", tag, 1000, 0, len(payload)},
	}
	for role, w := range want {
		if got[role] != w {
			t.Errorf("log for role %q = %+v, want %+v", role, got[role], w)
		}
	}
}

func TestChannelTag(t *testing.T) {
	if got := channelTag(testChannel); len(got) != 8 || strings.Contains(testChannel, got) {
		t.Fatalf("channelTag = %q", got)
	}
	if channelTag("") != "" {
		t.Fatal("no channel should give an empty tag")
	}
}
