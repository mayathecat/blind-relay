package relay

// Integration tests: a real relay over HTTP with real WebSocket peers.

import (
	"context"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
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
	return c
}

func startRelay(t *testing.T, cfg Config) (*Server, *httptest.Server) {
	t.Helper()
	s := NewServer(cfg, Passes{hashOf(testPass): {}})
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(ts.Close)
	return s, ts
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
	_, ts := startRelay(t, testConfig())
	host := join(t, ts, hostHello(testChannel), false)
	client := join(t, ts, clientHello(testChannel), true)
	expect(t, host, websocket.MessageText, `{"type":"peer","online":true}`)

	sendBinary(t, host, "to client")
	expect(t, client, websocket.MessageBinary, "to client")
	sendBinary(t, client, "to host")
	expect(t, host, websocket.MessageBinary, "to host")
}

func TestChannelsAreSeparate(t *testing.T) {
	_, ts := startRelay(t, testConfig())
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
	_, ts := startRelay(t, testConfig())
	conn := dial(t, ts)
	sendText(t, conn, clientHello(testChannel))
	expectClose(t, conn, CodeHostOffline)
}

func TestHandshakeErrors(t *testing.T) {
	_, ts := startRelay(t, testConfig())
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
	_, ts := startRelay(t, testConfig())
	host := join(t, ts, hostHello(testChannel), false)
	sendText(t, host, `{"type":"ready"}`)
	expectClose(t, host, CodeProtocolError)
}

func TestHostLeavingClosesClient(t *testing.T) {
	_, ts := startRelay(t, testConfig())
	host := join(t, ts, hostHello(testChannel), false)
	client := join(t, ts, clientHello(testChannel), true)

	host.Close(websocket.StatusNormalClosure, "")
	expectClose(t, client, CodeHostOffline)
}

func TestClientLeavingIsReported(t *testing.T) {
	_, ts := startRelay(t, testConfig())
	host := join(t, ts, hostHello(testChannel), false)
	client := join(t, ts, clientHello(testChannel), true)
	expect(t, host, websocket.MessageText, `{"type":"peer","online":true}`)

	client.Close(websocket.StatusNormalClosure, "")
	expect(t, host, websocket.MessageText, `{"type":"peer","online":false}`)
}

func TestFramesToAbsentPeerAreDropped(t *testing.T) {
	_, ts := startRelay(t, testConfig())
	host := join(t, ts, hostHello(testChannel), false)
	sendBinary(t, host, "dropped")

	client := join(t, ts, clientHello(testChannel), true)
	expect(t, host, websocket.MessageText, `{"type":"peer","online":true}`)
	sendBinary(t, host, "kept")
	expect(t, client, websocket.MessageBinary, "kept")
}

func TestNewHostReplacesOld(t *testing.T) {
	_, ts := startRelay(t, testConfig())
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
	_, ts := startRelay(t, testConfig())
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
	s, ts := startRelay(t, cfg)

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
	s2, ts2 := startRelay(t, cfg)
	join(t, ts2, hostHello(testChannel), false)
	waitFor(t, "the silent host to be closed", func() bool { return s2.hub.size() == 0 })
	if s.hub.size() != 1 {
		t.Fatal("the answering host was closed")
	}
}

func TestNothingLeaks(t *testing.T) {
	s, ts := startRelay(t, testConfig())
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
	_, ts := startRelay(t, testConfig())
	for path, want := range map[string]int{
		"/healthz":      http.StatusOK,
		"/":             http.StatusNotFound,
		"/v1/connect/x": http.StatusNotFound,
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
