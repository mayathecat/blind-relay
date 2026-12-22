package relay

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// The admin socket takes one JSON request per connection and answers with one
// JSON response. Only root and the relay's own user may connect.

type adminRequest struct {
	Command string   `json:"command"` // invite, list, revoke or stats
	Name    string   `json:"name,omitempty"`
	Expiry  Duration `json:"expiry,omitempty"` // invite; 0 is the default
}

type adminResponse struct {
	Error   string    `json:"error,omitempty"`
	Code    string    `json:"code,omitempty"`    // invite
	Expires time.Time `json:"expires,omitzero"`  // invite
	Rows    []ListRow `json:"rows,omitempty"`    // list
	Passes  int       `json:"passes,omitempty"`  // revoke
	Invites int       `json:"invites,omitempty"` // revoke
	Stats   *Stats    `json:"stats,omitempty"`   // stats
}

// Stats is what's open right now, from the channel table.
type Stats struct {
	Channels    int        `json:"channels"`
	MaxChannels int        `json:"max_channels"`
	Clients     int        `json:"clients"`
	Rows        []StatsRow `json:"rows"` // by name
}

// StatsRow is the open channels and clients of the passes with one name.
type StatsRow struct {
	Name     string `json:"name"`
	Channels int    `json:"channels"`
	Clients  int    `json:"clients"`
}

// stats sums the open channels by the name of their host's pass, sorted by name.
func stats(s State, open []openChannel, maxChannels int) Stats {
	names := map[string]string{}
	for _, p := range s.Passes {
		names[p.SHA256] = p.Name
	}
	byName := map[string]StatsRow{}
	clients := 0
	for _, c := range open {
		name := names[c.passHash] // a pass pruned while its host is connected: ""
		row := byName[name]
		row.Name, row.Channels = name, row.Channels+1
		if c.client {
			row.Clients++
			clients++
		}
		byName[name] = row
	}
	rows := slices.SortedFunc(maps.Values(byName), func(a, b StatsRow) int { return strings.Compare(a.Name, b.Name) })
	if rows == nil {
		rows = []StatsRow{}
	}
	return Stats{Channels: len(open), MaxChannels: maxChannels, Clients: clients, Rows: rows}
}

// ListRow is one pass or invite, without secrets or hashes.
type ListRow struct {
	Name      string     `json:"name"`
	Kind      string     `json:"kind"` // invite or pass
	Status    string     `json:"status"`
	Created   time.Time  `json:"created"`
	Expires   *time.Time `json:"expires,omitempty"`    // invites
	LastUsed  *time.Time `json:"last_used,omitempty"`  // passes
	ThisMonth *Usage     `json:"this_month,omitempty"` // passes
	LastMonth *Usage     `json:"last_month,omitempty"` // passes
}

// listRows lists passes and invites, oldest first. Usage is for now's month
// and the one before.
func listRows(s State, now time.Time) []ListRow {
	rows := make([]ListRow, 0, len(s.Passes)+len(s.Invites))
	for _, i := range s.Invites {
		rows = append(rows, ListRow{Name: i.Name, Kind: "invite", Status: i.Status(now), Created: i.Created, Expires: &i.Expires})
	}
	for _, p := range s.Passes {
		this, last := p.UsageIn(Month(now)), p.UsageIn(PreviousMonth(now))
		rows = append(rows, ListRow{Name: p.Name, Kind: "pass", Status: p.Status(), Created: p.Created, LastUsed: p.LastUsed, ThisMonth: &this, LastMonth: &last})
	}
	slices.SortStableFunc(rows, func(a, b ListRow) int { return a.Created.Compare(b.Created) })
	return rows
}

// listenAdmin opens the admin socket, readable and writable by its owner only.
func listenAdmin(path string) (net.Listener, error) {
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	ln, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(path, 0o600); err != nil {
		ln.Close()
		return nil, err
	}
	return ln, nil
}

// serveAdmin answers requests on ln until it's closed.
func (s *Server) serveAdmin(ln net.Listener) {
	for {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		go s.adminConn(conn.(*net.UnixConn))
	}
}

func (s *Server) adminConn(conn *net.UnixConn) {
	defer conn.Close()
	uid, known, err := peerUID(conn)
	if err != nil || !allowedPeer(uid, known, os.Getuid()) {
		s.log.Warn("admin", "result", "refused: not root or the relay's user")
		return
	}
	_ = conn.SetDeadline(time.Now().Add(time.Duration(s.cfg.WriteTimeout)))
	var req adminRequest
	if err := json.NewDecoder(conn).Decode(&req); err != nil {
		return
	}
	resp := s.admin(req, time.Now().UTC().Truncate(time.Second))
	result := "ok"
	if resp.Error != "" {
		result = resp.Error
	}
	s.log.Info("admin", "action", req.Command, "name", req.Name, "result", result)
	_ = json.NewEncoder(conn).Encode(resp)
}

// allowedPeer: root and the relay's own user. Where the peer's UID isn't
// known (not Linux), the socket's mode is the only check.
func allowedPeer(uid uint32, known bool, self int) bool {
	return !known || uid == 0 || int(uid) == self
}

func (s *Server) admin(req adminRequest, now time.Time) adminResponse {
	switch req.Command {
	case "invite":
		return s.invite(req.Name, time.Duration(req.Expiry), now)
	case "list":
		return adminResponse{Rows: listRows(s.store.current(), now)}
	case "revoke":
		return s.revoke(req.Name, now)
	case "stats":
		st := stats(s.store.current(), s.hub.open(), int(s.cfg.MaxChannels))
		return adminResponse{Stats: &st}
	}
	return adminResponse{Error: fmt.Sprintf("unknown command %q", req.Command)}
}

func (s *Server) invite(name string, expiry time.Duration, now time.Time) adminResponse {
	if !ValidName(name) {
		return adminResponse{Error: errBadName.Error()}
	}
	if expiry == 0 {
		expiry = time.Duration(s.cfg.InviteExpiry)
	}
	if expiry < 0 || expiry > time.Duration(s.cfg.InviteMaxExpiry) {
		return adminResponse{Error: "expiry: at most " + formatDays(time.Duration(s.cfg.InviteMaxExpiry))}
	}
	code := NewInviteCode()
	normalized, _ := NormalizeCode(code)
	expires := now.Add(expiry)
	err := s.store.update(func(st State) (State, error) {
		return st.WithInvite(name, hashString(normalized), now, expires), nil
	})
	if err != nil {
		return adminResponse{Error: "saving the state: " + err.Error()}
	}
	return adminResponse{Code: code, Expires: expires}
}

// revoke revokes a name's passes and pending invites and closes its hosts with 4401.
func (s *Server) revoke(name string, now time.Time) adminResponse {
	var passes []string
	var invites int
	err := s.store.update(func(st State) (State, error) {
		next, p, i := st.Revoke(name, now)
		passes, invites = p, i
		return next, nil
	})
	if err != nil {
		return adminResponse{Error: "saving the state: " + err.Error()}
	}
	for _, p := range s.hub.hostsWith(passes) {
		go p.close(CodeInvalidPass, "relay pass revoked") // doesn't wait for the close handshake
	}
	if len(passes) == 0 && invites == 0 {
		return adminResponse{Error: fmt.Sprintf("no active passes or pending invites for %s", name)}
	}
	return adminResponse{Passes: len(passes), Invites: invites}
}

// adminCall sends one request to the relay's admin socket.
func adminCall(socket string, req adminRequest) (adminResponse, error) {
	conn, err := net.Dial("unix", socket)
	if err != nil {
		return adminResponse{}, fmt.Errorf("is the relay running, and are you root? %w", err)
	}
	defer conn.Close()
	if err := json.NewEncoder(conn).Encode(req); err != nil {
		return adminResponse{}, err
	}
	var resp adminResponse
	if err := json.NewDecoder(conn).Decode(&resp); err != nil {
		return adminResponse{}, fmt.Errorf("no answer from the relay: %w", err)
	}
	if resp.Error != "" {
		return resp, errors.New(resp.Error)
	}
	return resp, nil
}

var daysRule = regexp.MustCompile(`^([1-9][0-9]{0,3})d$`)

// ParseDays reads a number of whole days, such as 7d.
func ParseDays(s string) (time.Duration, error) {
	m := daysRule.FindStringSubmatch(s)
	if m == nil {
		return 0, fmt.Errorf("%q: give whole days, such as 7d", s)
	}
	n, _ := strconv.Atoi(m[1])
	return time.Duration(n) * 24 * time.Hour, nil
}

func formatDays(d time.Duration) string {
	return strconv.Itoa(int(d/(24*time.Hour))) + "d"
}
