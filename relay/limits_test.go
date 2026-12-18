package relay

import (
	"net/http"
	"testing"
	"time"
)

var t0 = time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)

func TestBucket(t *testing.T) {
	r := rate{n: 3, period: time.Second}
	b := fullBucket(r, t0)
	var ok bool
	for i := range 3 {
		if b, ok = b.take(r, 1, t0); !ok {
			t.Fatalf("take %d refused", i+1)
		}
	}
	if _, ok = b.take(r, 1, t0); ok {
		t.Fatal("4th take in the same instant allowed")
	}
	if _, ok = b.take(r, 1, t0.Add(333*time.Millisecond)); ok {
		t.Fatal("allowed before a full token refilled")
	}
	if b, ok = b.take(r, 1, t0.Add(334*time.Millisecond)); !ok {
		t.Fatal("refused after a token refilled")
	}
	if _, ok = b.take(r, 4, t0.Add(time.Hour)); ok {
		t.Fatal("refill went over the burst size")
	}
	if _, ok = b.take(r, 3, t0.Add(time.Hour)); !ok {
		t.Fatal("refused a full burst after an hour")
	}
}

func TestBucketIsAValue(t *testing.T) {
	r := rate{n: 1, period: time.Second}
	b := fullBucket(r, t0)
	b.take(r, 1, t0)
	if _, ok := b.take(r, 1, t0); !ok {
		t.Fatal("take changed the bucket it was called on")
	}
}

func TestBucketClockGoingBack(t *testing.T) {
	r := rate{n: 1, period: time.Second}
	b, _ := fullBucket(r, t0).take(r, 1, t0)
	if _, ok := b.take(r, 1, t0.Add(-time.Hour)); ok {
		t.Fatal("going back in time refilled the bucket")
	}
}

func TestIPLimitsHandshakes(t *testing.T) {
	l := newIPLimits(rate{n: 2, period: time.Minute}, 100)
	if !l.admit("a", t0) || !l.admit("a", t0) {
		t.Fatal("first two handshakes refused")
	}
	if l.admit("a", t0) {
		t.Fatal("3rd handshake in a minute allowed")
	}
	if !l.admit("b", t0) {
		t.Fatal("another IP was limited")
	}
	if !l.admit("a", t0.Add(30*time.Second)) {
		t.Fatal("refused after a token refilled")
	}
}

func TestIPLimitsOpenConnections(t *testing.T) {
	l := newIPLimits(rate{n: 100, period: time.Minute}, 2)
	l.admit("a", t0)
	l.admit("a", t0)
	if l.admit("a", t0) {
		t.Fatal("3rd open connection allowed")
	}
	l.release("a")
	if !l.admit("a", t0) {
		t.Fatal("refused after a connection closed")
	}
}

func TestIPLimitsPrune(t *testing.T) {
	l := newIPLimits(rate{n: 2, period: time.Minute}, 10)
	l.admit("open", t0)
	l.admit("closed", t0)
	l.release("closed")

	l.admit("new", t0.Add(30*time.Second)) // within the minute: no prune yet
	if l.size() != 3 {
		t.Fatalf("size = %d, want 3", l.size())
	}
	l.admit("new", t0.Add(2*time.Minute))
	if l.size() != 2 {
		t.Fatalf("size = %d, want 2: the closed IP with a full bucket is forgotten", l.size())
	}
}

func TestClientIP(t *testing.T) {
	tests := []struct {
		name   string
		remote string
		xff    []string
		want   string
	}{
		{"no header", "192.0.2.1:5000", nil, "192.0.2.1"},
		{"ipv6", "[2001:db8::1]:5000", nil, "2001:db8::1"},
		{"from Caddy", "127.0.0.1:5000", []string{"198.51.100.7"}, "198.51.100.7"},
		{"spoofed first entry", "127.0.0.1:5000", []string{"10.0.0.1, 198.51.100.7"}, "198.51.100.7"},
		{"two headers", "127.0.0.1:5000", []string{"10.0.0.1", "198.51.100.7"}, "198.51.100.7"},
		{"forged, not from Caddy", "192.0.2.1:5000", []string{"198.51.100.7"}, "192.0.2.1"},
		{"forged, other loopback", "127.0.0.2:5000", []string{"198.51.100.7"}, "127.0.0.2"},
		{"forged, ipv6 loopback", "[::1]:5000", []string{"198.51.100.7"}, "::1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := &http.Request{RemoteAddr: tt.remote, Header: http.Header{"X-Forwarded-For": tt.xff}}
			if got := clientIP(r); got != tt.want {
				t.Fatalf("clientIP = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestFailureLimitsPerIP(t *testing.T) {
	l := newFailureLimits(rate{n: 2, period: time.Hour}, rate{n: 100, period: time.Hour}, t0)
	for range 2 {
		if !l.allowed("a", t0) {
			t.Fatal("refused before 2 failures")
		}
		l.fail("a", t0)
	}
	if l.allowed("a", t0) {
		t.Fatal("allowed after 2 failures")
	}
	if !l.allowed("b", t0) {
		t.Fatal("another IP was limited")
	}
	if !l.allowed("a", t0.Add(30*time.Minute)) {
		t.Fatal("refused after a token refilled")
	}
}

func TestFailureLimitsAll(t *testing.T) {
	l := newFailureLimits(rate{n: 10, period: time.Hour}, rate{n: 3, period: time.Hour}, t0)
	l.fail("a", t0)
	l.fail("b", t0)
	l.fail("c", t0)
	if l.allowed("d", t0) {
		t.Fatal("allowed after 3 failures from all IPs")
	}
	if !l.allowed("d", t0.Add(20*time.Minute)) {
		t.Fatal("refused after a token refilled")
	}
}

func TestFailureLimitsPrune(t *testing.T) {
	l := newFailureLimits(rate{n: 2, period: time.Hour}, rate{n: 100, period: time.Hour}, t0)
	l.fail("a", t0)
	l.fail("b", t0.Add(59*time.Minute))
	l.fail("c", t0.Add(61*time.Minute)) // prunes a, whose bucket is full again
	if len(l.ips) != 2 {
		t.Fatalf("%d IPs kept, want 2", len(l.ips))
	}
}
