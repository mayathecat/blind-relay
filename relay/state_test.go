package relay

import (
	"reflect"
	"testing"
	"time"
)

const day = 24 * time.Hour

func stateWithInvite(name, code string) State {
	return emptyState().WithInvite(name, hashString(code), t0, t0.Add(7*day))
}

func TestValidName(t *testing.T) {
	for _, name := range []string{"alice", "alice-macbook", "a", "bob.2", "x_y", "0"} {
		if !ValidName(name) {
			t.Errorf("%q refused", name)
		}
	}
	for _, name := range []string{"", "Alice", "-a", ".a", "a b", "a/b", "ä", string(make([]byte, 65))} {
		if ValidName(name) {
			t.Errorf("%q accepted", name)
		}
	}
}

func TestRedeem(t *testing.T) {
	s := stateWithInvite("alice", "CODE")
	s2, name, ok := s.Redeem(hashString("CODE"), hashString("pass"), t0.Add(day))
	if !ok || name != "alice" {
		t.Fatalf("Redeem = %q, %v", name, ok)
	}
	if !s2.ActivePass(hashString("pass")) || s2.Passes[0].Name != "alice" {
		t.Fatal("no active pass for alice")
	}
	if got := s2.Invites[0].Status(t0.Add(day)); got != "redeemed" {
		t.Fatalf("invite is %s", got)
	}
	if s.Invites[0].Redeemed != nil || len(s.Passes) != 0 {
		t.Fatal("Redeem changed the state it was called on")
	}
	if _, _, ok := s2.Redeem(hashString("CODE"), hashString("pass2"), t0.Add(day)); ok {
		t.Fatal("a code was redeemed twice")
	}
}

func TestRedeemRefuses(t *testing.T) {
	s := stateWithInvite("alice", "CODE")
	revoked, _, _ := s.Revoke("alice", t0)
	for name, tt := range map[string]struct {
		s    State
		code string
		now  time.Time
	}{
		"unknown":          {s, "OTHER", t0},
		"expired":          {s, "CODE", t0.Add(7 * day)},
		"revoked":          {revoked, "CODE", t0},
		"hash, not a code": {State{Invites: []Invite{{SHA256: "CODE", Expires: t0.Add(day)}}}, "CODE", t0},
	} {
		if _, _, ok := tt.s.Redeem(hashString(tt.code), hashString("pass"), tt.now); ok {
			t.Errorf("%s: redeemed", name)
		}
	}
	if _, _, ok := s.Redeem(hashString("CODE"), hashString("pass"), t0.Add(7*day-time.Second)); !ok {
		t.Error("refused a second before it expires")
	}
}

func TestRevoke(t *testing.T) {
	s := stateWithInvite("alice", "A1")
	s, _, _ = s.Redeem(hashString("A1"), hashString("pass-1"), t0)
	s = s.WithInvite("alice", hashString("A2"), t0, t0.Add(day))
	s, _, _ = s.Redeem(hashString("A2"), hashString("pass-2"), t0)
	s = s.WithInvite("alice", hashString("A3"), t0, t0.Add(day))
	s = s.WithInvite("alice", hashString("A4"), t0, t0.Add(time.Hour)) // expired by then
	s = s.WithInvite("bob", hashString("B1"), t0, t0.Add(day))
	s, _, _ = s.Redeem(hashString("B1"), hashString("pass-b"), t0)

	now := t0.Add(2 * time.Hour)
	got, passes, invites := s.Revoke("alice", now)
	if !reflect.DeepEqual(passes, []string{hashString("pass-1"), hashString("pass-2")}) || invites != 1 {
		t.Fatalf("revoked passes %v, %d invites; want 2 passes, 1 invite", passes, invites)
	}
	if got.ActivePass(hashString("pass-1")) || got.ActivePass(hashString("pass-2")) {
		t.Fatal("alice's passes still active")
	}
	if !got.ActivePass(hashString("pass-b")) {
		t.Fatal("bob's pass revoked")
	}
	if st := got.Invites[3].Status(now); st != "expired" {
		t.Fatalf("an expired invite became %s", st)
	}
	if !s.ActivePass(hashString("pass-1")) {
		t.Fatal("Revoke changed the state it was called on")
	}
	if _, passes, invites := got.Revoke("alice", now); len(passes) != 0 || invites != 0 {
		t.Fatal("revoking again found something")
	}
}

func TestPrune(t *testing.T) {
	keep := 30 * day
	s := emptyState().
		WithInvite("expired-long-ago", "h1", t0, t0.Add(day)).
		WithInvite("expired-lately", "h2", t0, t0.Add(20*day)).
		WithInvite("pending", "h3", t0, t0.Add(60*day)).
		WithInvite("redeemed-long-ago", "h4", t0, t0.Add(60*day)).
		WithInvite("revoked-long-ago", "h5", t0, t0.Add(60*day))
	s, _, _ = s.Redeem("h4", "p4", t0)
	s, _, _ = s.Revoke("revoked-long-ago", t0)
	s = s.WithInvite("revoked-pass", "h6", t0, t0.Add(60*day))
	s, _, _ = s.Redeem("h6", "p6", t0)
	s, _, _ = s.Revoke("revoked-pass", t0)
	s = s.WithInvite("active-pass", "h7", t0, t0.Add(60*day))
	s, _, _ = s.Redeem("h7", "p7", t0)

	got := s.Prune(t0.Add(40*day), keep)
	var invites, passes []string
	for _, i := range got.Invites {
		invites = append(invites, i.Name)
	}
	for _, p := range got.Passes {
		passes = append(passes, p.Name)
	}
	if want := []string{"expired-lately", "pending"}; !reflect.DeepEqual(invites, want) {
		t.Errorf("invites %v, want %v", invites, want)
	}
	if want := []string{"redeemed-long-ago", "active-pass"}; !reflect.DeepEqual(passes, want) {
		t.Errorf("passes %v, want %v", passes, want)
	}
	if len(s.Invites) != 7 {
		t.Error("Prune changed the state it was called on")
	}
}

func TestWithLastUsed(t *testing.T) {
	s := stateWithInvite("alice", "CODE")
	s, _, _ = s.Redeem(hashString("CODE"), hashString("pass"), t0)
	used := t0.Add(time.Hour)
	got := s.WithLastUsed(map[string]time.Time{hashString("pass"): used, "unknown": used})
	if got.Passes[0].LastUsed == nil || !got.Passes[0].LastUsed.Equal(used) {
		t.Fatal("last use not set")
	}
	if s.Passes[0].LastUsed != nil {
		t.Fatal("WithLastUsed changed the state it was called on")
	}
}

func TestWithUsage(t *testing.T) {
	a, b := hashString("a"), hashString("b")
	s := State{Passes: []Pass{{Name: "a", SHA256: a}, {Name: "b", SHA256: b}}}
	add := func(s State, month string, conns, bytes int64) State {
		return s.WithUsage(map[string]Usage{a: {Connections: conns, Bytes: bytes}, "unknown": {Connections: 9}}, month)
	}

	s1 := add(s, "2026-11", 1, 100)
	s2 := add(s1, "2026-11", 2, 50)
	s3 := add(s2, "2026-12", 1, 7)
	s4 := add(s3, "2027-01", 0, 1)

	for name, tt := range map[string]struct {
		got, want []Usage
	}{
		"first":       {s1.Passes[0].Usage, []Usage{{"2026-11", 1, 100}}},
		"same month":  {s2.Passes[0].Usage, []Usage{{"2026-11", 3, 150}}},
		"new month":   {s3.Passes[0].Usage, []Usage{{"2026-12", 1, 7}, {"2026-11", 3, 150}}},
		"at most two": {s4.Passes[0].Usage, []Usage{{"2027-01", 0, 1}, {"2026-12", 1, 7}}},
		"not in add":  {s4.Passes[1].Usage, nil},
	} {
		if !reflect.DeepEqual(tt.got, tt.want) {
			t.Errorf("%s: %v, want %v", name, tt.got, tt.want)
		}
	}
	if s.Passes[0].Usage != nil || len(s2.Passes[0].Usage) != 1 || s2.Passes[0].Usage[0].Connections != 3 {
		t.Fatal("WithUsage changed the state it was called on")
	}
}

func TestUsageIn(t *testing.T) {
	p := Pass{Usage: []Usage{{"2026-12", 1, 7}, {"2026-11", 3, 150}}}
	if got := p.UsageIn("2026-11"); got != (Usage{"2026-11", 3, 150}) {
		t.Errorf("2026-11: %v", got)
	}
	if got := p.UsageIn("2027-01"); got != (Usage{Month: "2027-01"}) {
		t.Errorf("2027-01: %v", got)
	}
}

func TestMonths(t *testing.T) {
	jan := time.Date(2027, 1, 31, 23, 0, 0, 0, time.UTC)
	if Month(jan) != "2027-01" || PreviousMonth(jan) != "2026-12" {
		t.Errorf("Month %s, PreviousMonth %s", Month(jan), PreviousMonth(jan))
	}
	if got := Month(jan.In(time.FixedZone("+02", 2*3600))); got != "2027-01" {
		t.Errorf("Month in another zone: %s", got)
	}
}
