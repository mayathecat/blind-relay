package main

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"log/slog"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"relay"
)

func testRelay(t *testing.T) string {
	t.Helper()
	srv := testServer(t, relay.DefaultConfig(), "test-pass")
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return "ws" + strings.TrimPrefix(ts.URL, "http") + "/v1/connect"
}

// testServer is a relay whose state has one relay pass.
func testServer(t *testing.T, cfg relay.Config, pass string) *relay.Server {
	t.Helper()
	sum := sha256.Sum256([]byte(pass))
	cfg.StateFile = filepath.Join(t.TempDir(), "state.json")
	state := `{"version":1,"invites":[],"passes":[{"name":"test","sha256":"` + hex.EncodeToString(sum[:]) + `","created":"2026-12-18T00:00:00Z"}]}`
	if err := os.WriteFile(cfg.StateFile, []byte(state), 0o600); err != nil {
		t.Fatal(err)
	}
	srv, err := relay.NewServer(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	return srv
}

// peerRun runs a peer in the background. Write lines to in; read its output from lines.
type peerRun struct {
	in    *io.PipeWriter
	lines chan string
	code  chan websocket.StatusCode
}

func start(url string, hello []byte) peerRun {
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	p := peerRun{inW, make(chan string, 100), make(chan websocket.StatusCode, 1)}
	go func() {
		p.code <- run(context.Background(), url, hello, inR, outW)
		outW.Close()
	}()
	go func() {
		s := bufio.NewScanner(outR)
		for s.Scan() {
			p.lines <- s.Text()
		}
	}()
	return p
}

func (p peerRun) expect(t *testing.T, want string) {
	t.Helper()
	select {
	case got := <-p.lines:
		if got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for %q", want)
	}
}

func (p peerRun) send(t *testing.T, line string) {
	t.Helper()
	if _, err := io.WriteString(p.in, line+"\n"); err != nil {
		t.Fatal(err)
	}
}

func TestHostAndClientTalk(t *testing.T) {
	url, channel := testRelay(t), newChannel()
	host := start(url, hello(relay.Host, channel, "test-pass"))
	host.expect(t, "relay: ready, peer offline")
	client := start(url, hello(relay.Client, channel, "ignored"))
	client.expect(t, "relay: ready, peer online")
	host.expect(t, "relay: peer online")

	client.send(t, "hello host")
	host.expect(t, "peer: hello host")
	host.send(t, "hello client")
	client.expect(t, "peer: hello client")

	client.in.Close() // end of stdin closes normally
	client.expect(t, "closed: 1000 normal")
	if code := <-client.code; code != websocket.StatusNormalClosure {
		t.Fatalf("client code %d", code)
	}
	host.expect(t, "relay: peer offline")
	host.in.Close()
	host.expect(t, "closed: 1000 normal")
}

func TestHostLeavingClosesClient(t *testing.T) {
	url, channel := testRelay(t), newChannel()
	host := start(url, hello(relay.Host, channel, "test-pass"))
	host.expect(t, "relay: ready, peer offline")
	client := start(url, hello(relay.Client, channel, ""))
	client.expect(t, "relay: ready, peer online")

	host.in.Close()
	client.expect(t, "closed: 4404 host offline")
	if code := <-client.code; code != relay.CodeHostOffline {
		t.Fatalf("client code %d", code)
	}
}

func TestRefusals(t *testing.T) {
	url := testRelay(t)
	for _, c := range []struct {
		hello []byte
		want  string
	}{
		{hello(relay.Host, newChannel(), "wrong"), "closed: 4401 invalid relay pass"},
		{hello(relay.Client, newChannel(), ""), "closed: 4404 host offline"},
		{[]byte(`{"v":2}`), "closed: 4400 protocol error"},
	} {
		start(url, c.hello).expect(t, c.want)
	}
}

func TestHelloLeavesThePassOutForClients(t *testing.T) {
	if got := string(hello(relay.Client, "c", "secret")); strings.Contains(got, "secret") || strings.Contains(got, "pass") {
		t.Fatalf("client hello: %s", got)
	}
	if got := string(hello(relay.Host, "c", "secret")); !strings.Contains(got, `"pass":"secret"`) {
		t.Fatalf("host hello: %s", got)
	}
}

func TestDescribe(t *testing.T) {
	for code, want := range map[websocket.StatusCode]string{
		4429: "4429 rate limited, or the relay is full",
		-1:   "1006 no close frame (connection lost)",
		1011: "1011",
	} {
		if got := describe(code); got != want {
			t.Errorf("describe(%d) = %q, want %q", code, got, want)
		}
	}
}
