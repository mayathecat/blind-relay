package relay

import (
	"context"
	"net/http"
	"sync"
	"time"

	"github.com/coder/websocket"
)

// Server serves /v1/connect and /healthz.
type Server struct {
	cfg    Config
	passes Passes
	hub    *hub
}

func NewServer(cfg Config, passes Passes) *Server {
	return &Server{cfg: cfg, passes: passes, hub: newHub()}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/connect", s.connect)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {})
	return mux
}

// peer is one connection. Writes are serialized by mu, so a connection's
// "ready" frame always comes before anything forwarded to it.
type peer struct {
	conn         *websocket.Conn
	writeTimeout time.Duration
	mu           sync.Mutex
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
	return p.conn.Write(ctx, typ, data)
}

func (s *Server) connect(w http.ResponseWriter, r *http.Request) {
	// Any origin: a peer proves itself with the channel ID and relay pass, not cookies.
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		return
	}
	defer conn.CloseNow()
	conn.SetReadLimit(s.cfg.MaxFrameBytes)

	hello, ok := s.handshake(conn)
	if !ok {
		return
	}
	p := &peer{conn: conn, writeTimeout: time.Duration(s.cfg.WriteTimeout)}
	if !s.join(hello, p) {
		return
	}
	defer s.leave(hello, p)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go s.keepAlive(ctx, conn)
	s.forward(ctx, hello, conn)
}

// handshake reads and checks the hello frame. On failure it closes the connection.
func (s *Server) handshake(conn *websocket.Conn) (Hello, bool) {
	// Not a Read deadline: an expired Read context closes the connection without our code.
	timer := time.AfterFunc(time.Duration(s.cfg.HandshakeTimeout), func() {
		conn.Close(CodeHandshakeTimeout, "handshake timeout")
	})
	typ, data, err := conn.Read(context.Background())
	if !timer.Stop() || err != nil {
		return Hello{}, false
	}
	if typ != websocket.MessageText {
		conn.Close(CodeProtocolError, "hello must be a text frame")
		return Hello{}, false
	}
	hello, err := ParseHello(data)
	if err != nil {
		conn.Close(CodeProtocolError, err.Error())
		return Hello{}, false
	}
	if hello.Role == Host && !s.passes.Valid(hello.Pass) {
		conn.Close(CodeInvalidPass, "invalid relay pass")
		return Hello{}, false
	}
	return hello, true
}

// join admits p to its channel, replaces an older connection with the same
// role, sends "ready" to p and tells the other side.
func (s *Server) join(h Hello, p *peer) bool {
	p.mu.Lock() // held until "ready" is written, so forwarded frames wait for it
	replaced, other, ok := s.hub.join(h.Channel, h.Role, p)
	if !ok {
		p.mu.Unlock()
		p.conn.Close(CodeHostOffline, "host offline")
		return false
	}
	err := p.write(websocket.MessageText, readyMessage(other != nil))
	p.mu.Unlock()

	if replaced != nil {
		go replaced.conn.Close(CodeReplaced, "replaced")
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
		other.conn.Close(CodeHostOffline, "host offline")
	} else {
		_ = other.send(websocket.MessageText, peerMessage(false))
	}
}

// forward sends each binary frame to the other side, or drops it if there's none.
func (s *Server) forward(ctx context.Context, h Hello, conn *websocket.Conn) {
	for {
		typ, data, err := conn.Read(ctx)
		if err != nil {
			return
		}
		if typ != websocket.MessageBinary {
			conn.Close(CodeProtocolError, "text frame from peer")
			return
		}
		if other := s.hub.other(h.Channel, h.Role); other != nil {
			_ = other.send(websocket.MessageBinary, data)
		}
	}
}

// keepAlive pings until ctx ends. A missing pong closes the connection.
func (s *Server) keepAlive(ctx context.Context, conn *websocket.Conn) {
	ticker := time.NewTicker(time.Duration(s.cfg.PingInterval))
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			pingCtx, cancel := context.WithTimeout(ctx, time.Duration(s.cfg.PongTimeout))
			err := conn.Ping(pingCtx)
			cancel()
			if err != nil {
				conn.CloseNow()
				return
			}
		}
	}
}
