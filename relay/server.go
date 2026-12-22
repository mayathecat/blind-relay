package relay

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
)

// Server serves /v1/connect, /v1/redeem and /healthz, and the admin socket.
type Server struct {
	cfg       Config
	store     *store
	log       *slog.Logger
	hub       *hub
	ips       *ipLimits
	failures  *failureLimits // failed redemptions
	frameRate rate
	byteRate  rate
}

// NewServer opens the state file (a missing one is an empty state) and prunes it.
func NewServer(cfg Config, log *slog.Logger) (*Server, error) {
	st, err := openStore(cfg.StateFile)
	if err != nil {
		return nil, err
	}
	s := newServer(cfg, st, log)
	s.prune()
	return s, nil
}

func newServer(cfg Config, st *store, log *slog.Logger) *Server {
	return &Server{
		cfg:       cfg,
		store:     st,
		log:       log,
		hub:       newHub(),
		ips:       newIPLimits(rate{float64(cfg.HandshakesPerIPPerMinute), time.Minute}, int(cfg.ConnectionsPerIP)),
		failures:  newFailureLimits(rate{float64(cfg.RedeemFailuresPerIPPerHour), time.Hour}, rate{float64(cfg.RedeemFailuresPerHour), time.Hour}, time.Now()),
		frameRate: rate{float64(cfg.ChannelFramesPerSecond), time.Second},
		byteRate:  rate{float64(cfg.ChannelBytesPerMinute), time.Minute},
	}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/connect", s.connect)
	mux.HandleFunc("POST /v1/redeem", s.redeem)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {})
	return mux
}

// peer is one connection. Writes are serialized by mu, so a connection's
// "ready" frame always comes before anything forwarded to it.
type peer struct {
	conn         *websocket.Conn
	writeTimeout time.Duration
	passHash     string // a host's relay pass; set before it joins
	mu           sync.Mutex

	closeCode atomic.Int32 // the first code the relay closed it with
	bytesIn   atomic.Int64 // data bytes received from the peer
	bytesOut  atomic.Int64 // data bytes forwarded to the peer
	reported  atomic.Int64 // bytes in and out already added to the pass's usage
}

// unreported returns the bytes in and out since the last call, and marks them
// reported. Safe to call from the connection and from a save at the same time.
func (p *peer) unreported() int64 {
	for {
		prev, total := p.reported.Load(), p.bytesIn.Load()+p.bytesOut.Load()
		if total <= prev {
			return 0
		}
		if p.reported.CompareAndSwap(prev, total) {
			return total - prev
		}
	}
}

// reportUsage adds a host's bytes since the last report to its pass's usage.
func (s *Server) reportUsage(host *peer) {
	s.store.addUsage(host.passHash, Usage{Bytes: host.unreported()})
}

func (p *peer) send(typ websocket.MessageType, data []byte) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.write(typ, data)
}

// write needs mu held. A write that times out closes the connection.
func (p *peer) write(typ websocket.MessageType, data []byte) error {
	ctx, cancel := context.WithTimeout(context.Background(), p.writeTimeout)
	defer cancel()
	err := p.conn.Write(ctx, typ, data)
	if err == nil && typ == websocket.MessageBinary {
		p.bytesOut.Add(int64(len(data)))
	}
	return err
}

func (p *peer) close(code websocket.StatusCode, reason string) {
	p.closeCode.CompareAndSwap(0, int32(code))
	p.conn.Close(code, reason)
}

// errClosed: the relay closed the connection with one of its codes.
var errClosed = errors.New("closed by the relay")

func (s *Server) connect(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	// Any origin: a peer proves itself with the channel ID and relay pass, not cookies.
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		return
	}
	defer conn.CloseNow()
	conn.SetReadLimit(-1) // readFrame enforces max_frame_bytes, with our close code
	p := &peer{conn: conn, writeTimeout: time.Duration(s.cfg.WriteTimeout)}

	hello, err := s.serve(clientIP(r), p)
	s.logConnection(hello, p, err, time.Since(start))
}

// serve runs one connection from admission to the end. It returns the hello
// (zero if there was none) and the error that ended the connection.
func (s *Server) serve(ip string, p *peer) (Hello, error) {
	if !s.ips.admit(ip, time.Now()) {
		p.close(CodeRateLimited, "rate limit exceeded")
		return Hello{}, errClosed
	}
	defer s.ips.release(ip)

	hello, err := s.handshake(p)
	if err != nil {
		return Hello{}, err
	}
	if !s.join(hello, p) {
		return hello, errClosed
	}
	defer s.leave(hello, p)
	if hello.Role == Host {
		s.store.addUsage(p.passHash, Usage{Connections: 1})
		defer s.reportUsage(p)
	}
	// A revocation between the handshake and join didn't find this host in the
	// channel table; now that it's there, a later one will.
	if hello.Role == Host && !s.store.activePass(p.passHash) {
		p.close(CodeInvalidPass, "relay pass revoked")
		return hello, errClosed
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go s.keepAlive(ctx, p)
	return hello, s.forward(ctx, hello, p)
}

// readFrame reads one frame, closing the connection with 4413 if it's too large.
func (s *Server) readFrame(ctx context.Context, p *peer) (websocket.MessageType, []byte, error) {
	typ, r, err := p.conn.Reader(ctx)
	if err != nil {
		return 0, nil, err
	}
	data, err := io.ReadAll(io.LimitReader(r, s.cfg.MaxFrameBytes+1))
	if err != nil {
		return 0, nil, err
	}
	if int64(len(data)) > s.cfg.MaxFrameBytes {
		p.close(CodeFrameTooLarge, "frame too large")
		return 0, nil, errClosed
	}
	return typ, data, nil
}

// handshake reads and checks the hello frame. On failure it closes the connection.
func (s *Server) handshake(p *peer) (Hello, error) {
	// Not a Read deadline: an expired Read context closes the connection without our code.
	timer := time.AfterFunc(time.Duration(s.cfg.HandshakeTimeout), func() {
		p.close(CodeHandshakeTimeout, "handshake timeout")
	})
	typ, data, err := s.readFrame(context.Background(), p)
	if !timer.Stop() {
		return Hello{}, errClosed
	}
	if err != nil {
		return Hello{}, err
	}
	if typ != websocket.MessageText {
		p.close(CodeProtocolError, "hello must be a text frame")
		return Hello{}, errClosed
	}
	hello, err := ParseHello(data)
	if err != nil {
		p.close(CodeProtocolError, err.Error())
		return Hello{}, errClosed
	}
	if hello.Role == Host {
		hash, ok := s.store.usePass(hello.Pass, time.Now())
		if !ok {
			p.close(CodeInvalidPass, "invalid relay pass")
			return Hello{}, errClosed
		}
		p.passHash = hash
	}
	return hello, nil
}

var refusals = map[websocket.StatusCode]string{
	CodeHostOffline: "host offline",
	CodeRateLimited: "relay full",
}

// join admits p to its channel, replaces an older connection with the same
// role, sends "ready" to p and tells the other side.
func (s *Server) join(h Hello, p *peer) bool {
	p.mu.Lock() // held until "ready" is written, so forwarded frames wait for it
	replaced, other, refused := s.hub.join(h.Channel, h.Role, p, int(s.cfg.MaxChannels))
	if refused != 0 {
		p.mu.Unlock()
		p.close(refused, refusals[refused])
		return false
	}
	err := p.write(websocket.MessageText, readyMessage(other != nil))
	p.mu.Unlock()

	if replaced != nil {
		go replaced.close(CodeReplaced, "replaced")
	}
	if other != nil {
		if replaced != nil {
			_ = other.send(websocket.MessageText, peerMessage(false))
		}
		_ = other.send(websocket.MessageText, peerMessage(true))
	}
	if err != nil {
		s.leave(h, p)
		return false
	}
	return true
}

// leave removes p from its channel. A host leaving closes its client; a
// client leaving is reported to the host.
func (s *Server) leave(h Hello, p *peer) {
	other, left := s.hub.leave(h.Channel, h.Role, p)
	if !left || other == nil {
		return
	}
	if h.Role == Host {
		other.close(CodeHostOffline, "host offline")
	} else {
		_ = other.send(websocket.MessageText, peerMessage(false))
	}
}

// forward sends each binary frame to the other side, or drops it if there's
// none. Going over the channel's rate limits closes this connection only.
func (s *Server) forward(ctx context.Context, h Hello, p *peer) error {
	now := time.Now()
	frames, bytes := fullBucket(s.frameRate, now), fullBucket(s.byteRate, now)
	for {
		typ, data, err := s.readFrame(ctx, p)
		if err != nil {
			return err
		}
		if typ != websocket.MessageBinary {
			p.close(CodeProtocolError, "text frame from peer")
			return errClosed
		}
		p.bytesIn.Add(int64(len(data)))

		now := time.Now()
		var framesOK, bytesOK bool
		frames, framesOK = frames.take(s.frameRate, 1, now)
		bytes, bytesOK = bytes.take(s.byteRate, float64(len(data)), now)
		if !framesOK || !bytesOK {
			p.close(CodeRateLimited, "rate limit exceeded")
			return errClosed
		}
		if other := s.hub.other(h.Channel, h.Role); other != nil {
			_ = other.send(websocket.MessageBinary, data)
		}
	}
}

// keepAlive pings until ctx ends. A missing pong closes the connection.
func (s *Server) keepAlive(ctx context.Context, p *peer) {
	ticker := time.NewTicker(time.Duration(s.cfg.PingInterval))
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			pingCtx, cancel := context.WithTimeout(ctx, time.Duration(s.cfg.PongTimeout))
			err := p.conn.Ping(pingCtx)
			cancel()
			if err != nil {
				p.conn.CloseNow()
				return
			}
		}
	}
}

// logConnection writes the connection's metadata. Never payloads, relay
// passes, full channel IDs or source IPs.
func (s *Server) logConnection(h Hello, p *peer, err error, duration time.Duration) {
	s.log.Info("connection",
		"role", string(h.Role),
		"channel", channelTag(h.Channel),
		"close_code", closeCode(p, err),
		"duration_ms", duration.Milliseconds(),
		"bytes_in", p.bytesIn.Load(),
		"bytes_out", p.bytesOut.Load(),
	)
}

// channelTag is the first 8 hex characters of SHA-256(channel ID), or "" without a channel.
func channelTag(channel string) string {
	id, err := base64.RawURLEncoding.DecodeString(channel)
	if channel == "" || err != nil {
		return ""
	}
	sum := sha256.Sum256(id)
	return hex.EncodeToString(sum[:])[:8]
}

// closeCode is the relay's code, else the peer's, else 1006 (no close frame).
func closeCode(p *peer, err error) int {
	if code := p.closeCode.Load(); code != 0 {
		return int(code)
	}
	if code := websocket.CloseStatus(err); code != -1 {
		return int(code)
	}
	return int(websocket.StatusAbnormalClosure)
}
