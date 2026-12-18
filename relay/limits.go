package relay

import (
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

// rate allows n tokens per period, in bursts of up to n.
type rate struct {
	n      float64
	period time.Duration
}

// bucket is a token bucket. It's a value: take returns the next bucket.
type bucket struct {
	tokens float64
	last   time.Time
}

func fullBucket(r rate, now time.Time) bucket {
	return bucket{tokens: r.n, last: now}
}

// take removes n tokens if there are enough.
func (b bucket) take(r rate, n float64, now time.Time) (bucket, bool) {
	tokens := b.refilled(r, now)
	if tokens < n {
		return bucket{tokens: tokens, last: now}, false
	}
	return bucket{tokens: tokens - n, last: now}, true
}

func (b bucket) refilled(r rate, now time.Time) float64 {
	elapsed := max(now.Sub(b.last), 0)
	return min(r.n, b.tokens+r.n*elapsed.Seconds()/r.period.Seconds())
}

// ipLimits limits handshakes and open connections per source IP.
type ipLimits struct {
	handshakes rate
	maxOpen    int

	mu     sync.Mutex
	ips    map[string]ipState
	pruned time.Time
}

type ipState struct {
	handshakes bucket
	open       int
}

func newIPLimits(handshakes rate, maxOpen int) *ipLimits {
	return &ipLimits{handshakes: handshakes, maxOpen: maxOpen, ips: map[string]ipState{}}
}

// admit counts a new connection from ip. If it returns true, call release when the connection ends.
func (l *ipLimits) admit(ip string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.prune(now)
	st, found := l.ips[ip]
	if !found {
		st = ipState{handshakes: fullBucket(l.handshakes, now)}
	}
	b, ok := st.handshakes.take(l.handshakes, 1, now)
	ok = ok && st.open < l.maxOpen
	open := st.open
	if ok {
		open++
	}
	l.ips[ip] = ipState{handshakes: b, open: open}
	return ok
}

func (l *ipLimits) release(ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	st := l.ips[ip]
	l.ips[ip] = ipState{handshakes: st.handshakes, open: st.open - 1}
}

// prune forgets, at most once a minute, IPs with no open connections and a full bucket.
func (l *ipLimits) prune(now time.Time) {
	if now.Sub(l.pruned) < time.Minute {
		return
	}
	l.pruned = now
	for ip, st := range l.ips {
		if st.open == 0 && st.handshakes.refilled(l.handshakes, now) >= l.handshakes.n {
			delete(l.ips, ip)
		}
	}
}

func (l *ipLimits) size() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.ips)
}

// clientIP is the TCP peer address or, on a connection from Caddy (127.0.0.1),
// the last X-Forwarded-For address. Caddy has no trusted proxies, so it
// replaces a client's own X-Forwarded-For with the client's address.
func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	values := r.Header.Values("X-Forwarded-For")
	if host != "127.0.0.1" || len(values) == 0 {
		return host
	}
	parts := strings.Split(values[len(values)-1], ",")
	return strings.TrimSpace(parts[len(parts)-1])
}

// failureLimits counts failed attempts per source IP and from all IPs; an IP
// is refused while either has no tokens left. Successes aren't counted.
type failureLimits struct {
	perIP, all rate

	mu     sync.Mutex
	ips    map[string]bucket
	total  bucket
	pruned time.Time
}

func newFailureLimits(perIP, all rate, now time.Time) *failureLimits {
	return &failureLimits{perIP: perIP, all: all, ips: map[string]bucket{}, total: fullBucket(all, now)}
}

// allowed reports whether ip may make another attempt.
func (l *failureLimits) allowed(ip string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	b, found := l.ips[ip]
	return (!found || b.refilled(l.perIP, now) >= 1) && l.total.refilled(l.all, now) >= 1
}

// fail counts a failed attempt from ip.
func (l *failureLimits) fail(ip string, now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.prune(now)
	b, found := l.ips[ip]
	if !found {
		b = fullBucket(l.perIP, now)
	}
	l.ips[ip], _ = b.take(l.perIP, 1, now)
	l.total, _ = l.total.take(l.all, 1, now)
}

// prune forgets, at most once a minute, IPs whose bucket is full again.
func (l *failureLimits) prune(now time.Time) {
	if now.Sub(l.pruned) < time.Minute {
		return
	}
	l.pruned = now
	for ip, b := range l.ips {
		if b.refilled(l.perIP, now) >= l.perIP.n {
			delete(l.ips, ip)
		}
	}
}
