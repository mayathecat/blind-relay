package main

import (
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

	"relay"
)

func TestRunAgainstLocalRelay(t *testing.T) {
	cfg := relay.DefaultConfig()
	cfg.HandshakesPerIPPerMinute = 1000
	cfg.ConnectionsPerIP = 1000
	srv := testServer(t, cfg, "load-pass")
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	r := run(options{
		url:      "ws" + strings.TrimPrefix(ts.URL, "http") + "/v1/connect",
		pass:     "load-pass",
		channels: 5,
		rate:     20,
		size:     64,
		duration: 500 * time.Millisecond,
		ramp:     100,
	})
	if r.connected != 5 || len(r.refused) != 0 || len(r.closed) != 0 {
		t.Fatalf("result: %+v", r)
	}
	if r.sent < 5*2*5 || r.received != r.sent || len(r.latencies) != r.received {
		t.Fatalf("sent %d, received %d, latencies %d", r.sent, r.received, len(r.latencies))
	}
}

func TestRunReportsRefusedChannels(t *testing.T) {
	cfg := relay.DefaultConfig()
	srv := testServer(t, cfg, "load-pass")
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	r := run(options{
		url: "ws" + strings.TrimPrefix(ts.URL, "http") + "/v1/connect", pass: "wrong",
		channels: 2, rate: 1, size: 8, duration: 100 * time.Millisecond, ramp: 100,
	})
	if r.connected != 0 || r.refused[int(relay.CodeInvalidPass)] != 2 {
		t.Fatalf("result: %+v", r)
	}
}

func TestResultString(t *testing.T) {
	r := result{connected: 1, sent: 3, received: 2, latencies: []time.Duration{3 * time.Millisecond, time.Millisecond}}
	s := r.String()
	for _, want := range []string{"lost: 1", "p50: 1ms", "max: 3ms"} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q in:\n%s", want, s)
		}
	}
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
