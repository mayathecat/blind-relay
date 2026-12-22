package relay

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func TestMainHelp(t *testing.T) {
	for _, args := range [][]string{{"help"}, {"--help"}, {"admin", "help"}} {
		var out, errOut bytes.Buffer
		if code := Main(args, &out, &errOut); code != 0 || !strings.Contains(out.String(), "relay admin") {
			t.Errorf("%v: %d %q", args, code, out.String())
		}
	}
	for _, args := range [][]string{{}, {"nope"}, {"admin"}, {"admin", "nope"}, {"admin", "invite"}} {
		var out, errOut bytes.Buffer
		if code := Main(args, &out, &errOut); code != 2 || !strings.Contains(errOut.String(), "Usage") {
			t.Errorf("%v: %d %q", args, code, errOut.String())
		}
	}
}

func TestParseAdmin(t *testing.T) {
	for _, tt := range []struct {
		args []string
		want adminRequest
	}{
		{[]string{"invite", "--name", "alice"}, adminRequest{Command: "invite", Name: "alice"}},
		{[]string{"invite", "-name", "alice", "-expires", "7d"}, adminRequest{Command: "invite", Name: "alice", Expiry: Duration(7 * 24 * time.Hour)}},
		{[]string{"list"}, adminRequest{Command: "list"}},
		{[]string{"revoke", "alice"}, adminRequest{Command: "revoke", Name: "alice"}},
	} {
		got, err := parseAdmin(tt.args[0], tt.args[1:])
		if err != nil || got != tt.want {
			t.Errorf("%v: %+v %v", tt.args, got, err)
		}
	}
	for _, args := range [][]string{
		{"invite"},
		{"invite", "--name", "alice", "extra"},
		{"invite", "--name", "alice", "--expires", "7"},
		{"invite", "--name", "alice", "--expires", "1w"},
		{"invite", "--name", "alice", "--expires", "0d"},
		{"list", "x"},
		{"revoke"},
		{"revoke", "a", "b"},
		{"delete", "a"},
	} {
		if _, err := parseAdmin(args[0], args[1:]); err == nil {
			t.Errorf("%v: accepted", args)
		}
	}
}

func TestParseDays(t *testing.T) {
	if d, err := ParseDays("30d"); err != nil || d != 30*24*time.Hour {
		t.Fatalf("30d: %v %v", d, err)
	}
	for _, s := range []string{"", "d", "0d", "-1d", "1.5d", "7", "7h", "07d"} {
		if _, err := ParseDays(s); err == nil {
			t.Errorf("%q accepted", s)
		}
	}
}

func TestFormatAdmin(t *testing.T) {
	at := func(s string) *time.Time {
		v, _ := time.Parse(timeLayout, s)
		return &v
	}
	invite := formatAdmin(adminRequest{Command: "invite", Name: "alice"}, adminResponse{Code: "K7QM-2XWP-9HJD-4RTC", Expires: *at("2026-12-25 10:00")})
	if want := "Invite for alice, expires 2026-12-25 10:00 UTC:\n  K7QM-2XWP-9HJD-4RTC\n"; invite != want {
		t.Errorf("invite:\n%s\nwant:\n%s", invite, want)
	}
	revoke := formatAdmin(adminRequest{Command: "revoke", Name: "alice"}, adminResponse{Passes: 1, Invites: 1})
	if want := "Revoked 1 pass and 1 invite for alice.\n"; revoke != want {
		t.Errorf("revoke: %q", revoke)
	}
	if got := formatAdmin(adminRequest{Command: "revoke", Name: "bob"}, adminResponse{Passes: 2}); got != "Revoked 2 passes and 0 invites for bob.\n" {
		t.Errorf("revoke: %q", got)
	}
	list := formatAdmin(adminRequest{Command: "list"}, adminResponse{Rows: []ListRow{
		{Name: "alice", Kind: "invite", Status: "pending", Created: *at("2026-12-18 10:00"), Expires: at("2026-12-25 10:00")},
		{Name: "bob", Kind: "pass", Status: "active", Created: *at("2026-12-10 09:12"), LastUsed: at("2026-12-18 08:55"),
			ThisMonth: &Usage{Connections: 41, Bytes: 1_832_004_512}, LastMonth: &Usage{Connections: 12, Bytes: 90_311_220}},
		{Name: "carol", Kind: "pass", Status: "active", Created: *at("2026-12-11 09:00"), ThisMonth: &Usage{}, LastMonth: &Usage{}},
	}})
	want := `NAME   KIND    STATUS   CREATED           EXPIRES / LAST USED  THIS MONTH        LAST MONTH
alice  invite  pending  2026-12-18 10:00  2026-12-25 10:00     -                 -
bob    pass    active   2026-12-10 09:12  2026-12-18 08:55     1.8 GB, 41 conn.  90.3 MB, 12 conn.
carol  pass    active   2026-12-11 09:00  -                    0 B, 0 conn.      0 B, 0 conn.
`
	if list != want {
		t.Errorf("list:\n%s\nwant:\n%s", list, want)
	}
	stats := formatAdmin(adminRequest{Command: "stats"}, adminResponse{Stats: &Stats{Channels: 3, MaxChannels: 1000, Clients: 2, Rows: []StatsRow{
		{Name: "alice", Channels: 2, Clients: 1}, {Name: "carol", Channels: 1, Clients: 1},
	}}})
	want = `Open channels: 3 of 1000, clients online: 2

NAME   CHANNELS  CLIENTS
alice  2         1
carol  1         1
`
	if stats != want {
		t.Errorf("stats:\n%s\nwant:\n%s", stats, want)
	}
	if got := formatAdmin(adminRequest{Command: "stats"}, adminResponse{Stats: &Stats{MaxChannels: 1000, Rows: []StatsRow{}}}); got != "Open channels: 0 of 1000, clients online: 0\n" {
		t.Errorf("stats, none open: %q", got)
	}
}

func TestFormatBytes(t *testing.T) {
	for n, want := range map[int64]string{
		0: "0 B", 999: "999 B", 1000: "1.0 kB", 1_832_004_512: "1.8 GB", 999_960: "1.0 MB",
		1_000_000_000_000: "1.0 TB", 12_345_000_000_000_000: "12345.0 TB",
	} {
		if got := formatBytes(n); got != want {
			t.Errorf("formatBytes(%d) = %q, want %q", n, got, want)
		}
	}
}

func TestParseStats(t *testing.T) {
	if req, err := parseAdmin("stats", nil); err != nil || req.Command != "stats" {
		t.Fatalf("stats: %+v %v", req, err)
	}
	if _, err := parseAdmin("stats", []string{"x"}); err == nil {
		t.Fatal("stats with an argument accepted")
	}
}
