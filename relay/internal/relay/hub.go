package relay

import "sync"

// hub is the channel table: the relay's only shared state.
// Peers are compared by identity, so a replaced connection can't remove its replacement.
type hub struct {
	mu       sync.Mutex
	channels map[string]channel
}

// channel is a value: the hub replaces it instead of mutating it.
type channel struct {
	host, client *peer
}

func newHub() *hub {
	return &hub{channels: map[string]channel{}}
}

func (c channel) get(r Role) *peer {
	if r == Host {
		return c.host
	}
	return c.client
}

func (c channel) with(r Role, p *peer) channel {
	if r == Host {
		return channel{host: p, client: c.client}
	}
	return channel{host: c.host, client: p}
}

func (r Role) other() Role {
	if r == Host {
		return Client
	}
	return Host
}

// join puts p on the channel. It returns the peer p replaces and the other side.
// A client is refused (ok false) when the channel has no host.
func (h *hub) join(id string, r Role, p *peer) (replaced, other *peer, ok bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	c := h.channels[id]
	if r == Client && c.host == nil {
		return nil, nil, false
	}
	h.channels[id] = c.with(r, p)
	return c.get(r), c.get(r.other()), true
}

// leave removes p if it's still on the channel and returns the other side.
// A host leaving removes the whole channel.
func (h *hub) leave(id string, r Role, p *peer) (other *peer, left bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	c, found := h.channels[id]
	if !found || c.get(r) != p {
		return nil, false
	}
	if r == Host {
		delete(h.channels, id)
	} else {
		h.channels[id] = c.with(Client, nil)
	}
	return c.get(r.other()), true
}

// other returns the peer on the other side of the channel, or nil.
func (h *hub) other(id string, r Role) *peer {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.channels[id].get(r.other())
}

func (h *hub) size() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.channels)
}
