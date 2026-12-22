package relay

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// adminSocket serves s's admin socket in a short temporary directory (socket
// paths are limited to about 100 bytes) and returns its path.
func adminSocket(t *testing.T, s *Server) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "relay")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	path := filepath.Join(dir, "admin.sock")
	ln, err := listenAdmin(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go s.serveAdmin(ln)
	return path
}

func TestAdminSocketIsOwnerOnly(t *testing.T) {
	s, _, _ := startRelay(t, testConfig())
	path := adminSocket(t, s)
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode()&os.ModeSocket == 0 || info.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v, want a socket with 600", info.Mode())
	}
}

func TestAdminSocketReplacesStaleSocket(t *testing.T) {
	s, _, _ := startRelay(t, testConfig())
	path := adminSocket(t, s)
	ln, err := listenAdmin(path) // as after a crash: the old socket file is still there
	if err != nil {
		t.Fatal(err)
	}
	ln.Close()
}

func TestAllowedPeer(t *testing.T) {
	const relayUID = 998
	for _, tt := range []struct {
		uid   uint32
		known bool
		want  bool
	}{
		{0, true, true},        // root
		{relayUID, true, true}, // the relay's user
		{1000, true, false},    // anyone else
		{1000, false, true},    // not Linux: the socket's mode decides
	} {
		if got := allowedPeer(tt.uid, tt.known, relayUID); got != tt.want {
			t.Errorf("allowedPeer(%d, %v) = %v", tt.uid, tt.known, got)
		}
	}
}

func TestAdminOverTheSocket(t *testing.T) {
	s, ts, logs := startRelay(t, testConfig())
	path := adminSocket(t, s)

	resp, err := adminCall(path, adminRequest{Command: "invite", Name: "alice", Expiry: Duration(48 * time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	if d := time.Until(resp.Expires); d < 47*time.Hour || d > 48*time.Hour {
		t.Fatalf("expires in %v, want 48h", d)
	}
	if status, _ := post(t, ts, "198.51.100.1", codeBody(resp.Code)); status != 200 {
		t.Fatalf("redeeming the invite: %d", status)
	}
	adminCall(path, adminRequest{Command: "invite", Name: "bob"})

	list, err := adminCall(path, adminRequest{Command: "list"})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, r := range list.Rows {
		got = append(got, r.Name+" "+r.Kind+" "+r.Status)
	}
	want := []string{"test pass active", "alice invite redeemed", "bob invite pending", "alice pass active"} // same second: invites first
	if strings.Join(got, ", ") != strings.Join(want, ", ") {
		t.Fatalf("list: %v, want %v", got, want)
	}

	revoked, err := adminCall(path, adminRequest{Command: "revoke", Name: "alice"})
	if err != nil || revoked.Passes != 1 || revoked.Invites != 0 {
		t.Fatalf("revoke: %+v %v", revoked, err)
	}
	if _, err := adminCall(path, adminRequest{Command: "revoke", Name: "alice"}); err == nil {
		t.Fatal("revoking again succeeded")
	}

	for _, line := range logs.lines() {
		if strings.Contains(line, resp.Code) {
			t.Fatalf("the code is in the logs: %s", line)
		}
	}
	if all := strings.Join(logs.lines(), "\n"); !strings.Contains(all, `"msg":"admin","action":"invite","name":"alice","result":"ok"`) {
		t.Fatalf("no log of the invite:\n%s", all)
	}
}

func TestAdminRefuses(t *testing.T) {
	cfg := testConfig()
	cfg.InviteMaxExpiry = Duration(30 * 24 * time.Hour)
	s, _, _ := startRelay(t, cfg)
	path := adminSocket(t, s)
	for name, req := range map[string]adminRequest{
		"bad name":          {Command: "invite", Name: "Alice"},
		"no name":           {Command: "invite"},
		"too long":          {Command: "invite", Name: "alice", Expiry: Duration(31 * 24 * time.Hour)},
		"unknown command":   {Command: "delete", Name: "alice"},
		"nothing to revoke": {Command: "revoke", Name: "nobody"},
	} {
		if _, err := adminCall(path, req); err == nil {
			t.Errorf("%s: succeeded", name)
		}
	}
	if n := len(s.store.current().Invites); n != 0 {
		t.Fatalf("%d invites made", n)
	}
}

func TestInviteDefaultExpiry(t *testing.T) {
	s, _, _ := startRelay(t, testConfig())
	now := time.Now().UTC().Truncate(time.Second)
	resp := s.invite("alice", 0, now)
	if !resp.Expires.Equal(now.Add(7 * 24 * time.Hour)) {
		t.Fatalf("expires %v, want in 7 days", resp.Expires)
	}
}

func TestAdminCallWithoutRelay(t *testing.T) {
	if _, err := adminCall(filepath.Join(t.TempDir(), "none.sock"), adminRequest{Command: "list"}); err == nil {
		t.Fatal("no error without a relay")
	}
}

func TestMainAdminEndToEnd(t *testing.T) {
	s, _, _ := startRelay(t, testConfig())
	path := adminSocket(t, s)
	config := filepath.Join(t.TempDir(), "config.json")
	os.WriteFile(config, []byte(`{"state_file":"unused","admin_socket":"`+path+`"}`), 0o600)

	run := func(args ...string) (int, string, string) {
		var out, errOut bytes.Buffer
		code := Main(args, &out, &errOut)
		return code, out.String(), errOut.String()
	}
	code, out, _ := run("admin", "-config", config, "invite", "--name", "alice", "--expires", "7d")
	if code != 0 || !strings.HasPrefix(out, "Invite for alice, expires ") || !strings.HasSuffix(out, " UTC:\n  "+strings.TrimSpace(out[strings.LastIndex(out, " ")+1:])+"\n") {
		t.Fatalf("invite: %d %q", code, out)
	}
	code, out, _ = run("admin", "-config", config, "list")
	if code != 0 || !strings.HasPrefix(out, "NAME ") || !strings.Contains(out, "alice") {
		t.Fatalf("list: %d %q", code, out)
	}
	code, out, _ = run("admin", "-config", config, "revoke", "alice")
	if code != 0 || out != "Revoked 0 passes and 1 invite for alice.\n" {
		t.Fatalf("revoke: %d %q", code, out)
	}
	code, _, errOut := run("admin", "-config", config, "revoke", "alice")
	if code != 1 || !strings.Contains(errOut, "no active passes or pending invites for alice") {
		t.Fatalf("revoke again: %d %q", code, errOut)
	}
}

func TestStats(t *testing.T) {
	a, b := hashString("a"), hashString("b")
	s := State{Passes: []Pass{{Name: "alice", SHA256: a}, {Name: "alice", SHA256: b}, {Name: "bob", SHA256: hashString("c")}}}
	got := stats(s, []openChannel{{a, true}, {b, false}, {"pruned", true}}, 10)
	want := Stats{Channels: 3, MaxChannels: 10, Clients: 2, Rows: []StatsRow{{"", 1, 1}, {"alice", 2, 1}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("stats: %+v, want %+v", got, want)
	}
	if got := stats(s, nil, 10); got.Channels != 0 || got.Rows == nil || len(got.Rows) != 0 {
		t.Fatalf("none open: %+v", got)
	}
}

func TestListRowsUsage(t *testing.T) {
	now := time.Date(2027, 1, 5, 0, 0, 0, 0, time.UTC)
	s := State{Passes: []Pass{
		{Name: "a", Usage: []Usage{{"2027-01", 2, 20}, {"2026-12", 1, 10}}},
		{Name: "b", Usage: []Usage{{"2026-12", 1, 10}}},
		{Name: "c", Usage: []Usage{{"2026-11", 1, 10}}},
	}}
	for i, want := range [][2]Usage{
		{{"2027-01", 2, 20}, {"2026-12", 1, 10}},
		{{Month: "2027-01"}, {"2026-12", 1, 10}},
		{{Month: "2027-01"}, {Month: "2026-12"}},
	} {
		r := listRows(s, now)[i]
		if *r.ThisMonth != want[0] || *r.LastMonth != want[1] {
			t.Errorf("%s: %v %v, want %v", r.Name, *r.ThisMonth, *r.LastMonth, want)
		}
	}
}
