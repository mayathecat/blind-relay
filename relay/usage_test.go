package relay

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func usageNow(s *Server) Usage {
	return s.store.current().Passes[0].UsageIn(Month(time.Now()))
}

func TestUsageIsCountedForTheHostsPass(t *testing.T) {
	s, ts, logs := startRelay(t, testConfig())
	host := join(t, ts, hostHello(testChannel), false)
	client := join(t, ts, clientHello(testChannel), true)
	expect(t, host, websocket.MessageText, `{"type":"peer","online":true}`)

	sendBinary(t, host, "to client") // 9 bytes
	expect(t, client, websocket.MessageBinary, "to client")
	sendBinary(t, client, "to host") // 7 bytes
	expect(t, host, websocket.MessageBinary, "to host")

	want := Usage{Month: Month(time.Now()), Connections: 1, Bytes: 16}
	waitFor(t, "16 bytes", func() bool { s.save(); return usageNow(s) == want })
	data, err := os.ReadFile(s.cfg.StateFile)
	if err != nil || !strings.Contains(string(data), `"bytes": 16`) {
		t.Fatalf("not saved: %v\n%s", err, data)
	}

	s.save() // no traffic since: nothing added
	if got := usageNow(s); got != want {
		t.Fatalf("after a second save: %v, want %v", got, want)
	}

	sendBinary(t, host, "abc") // still connected: counted at the next save, once
	expect(t, client, websocket.MessageBinary, "abc")
	want.Bytes = 19
	waitFor(t, "19 bytes", func() bool { s.save(); return usageNow(s) == want })

	sendBinary(t, client, "xy") // counted when the host leaves, without a save
	expect(t, host, websocket.MessageBinary, "xy")
	host.Close(websocket.StatusNormalClosure, "")
	waitFor(t, "an empty channel table", func() bool { return s.hub.size() == 0 })
	want.Bytes = 21
	waitFor(t, "21 bytes", func() bool { return usageNow(s) == want })

	join(t, ts, hostHello(testChannel), false)
	want.Connections = 2
	waitFor(t, "2 connections", func() bool { return usageNow(s) == want })

	for _, line := range logs.lines() {
		if strings.Contains(line, `"connection"`) && (strings.Contains(line, `"test"`) || strings.Contains(line, hashString(testPass))) {
			t.Errorf("connection log names the pass: %s", line)
		}
	}
}

func TestStatsOverTheAdminSocket(t *testing.T) {
	s, ts, _ := startRelay(t, testConfig())
	path := adminSocket(t, s)
	host := join(t, ts, hostHello(testChannel), false)
	join(t, ts, clientHello(testChannel), true)
	expect(t, host, websocket.MessageText, `{"type":"peer","online":true}`)
	join(t, ts, hostHello(strings.Repeat("A", 43)), false)

	resp, err := adminCall(path, adminRequest{Command: "stats"})
	if err != nil {
		t.Fatal(err)
	}
	want := Stats{Channels: 2, MaxChannels: int(testConfig().MaxChannels), Clients: 1, Rows: []StatsRow{{"test", 2, 1}}}
	if got := *resp.Stats; got.Channels != want.Channels || got.Clients != want.Clients || got.MaxChannels != want.MaxChannels || len(got.Rows) != 1 || got.Rows[0] != want.Rows[0] {
		t.Fatalf("stats: %+v, want %+v", got, want)
	}
}
