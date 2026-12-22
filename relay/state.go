package relay

import (
	"errors"
	"regexp"
	"slices"
	"time"
)

// State is who may use the relay: relay passes and invites, as stored in the
// state file. It's a value: every change returns a new State.
type State struct {
	Version int      `json:"version"`
	Passes  []Pass   `json:"passes"`
	Invites []Invite `json:"invites"`
}

// Pass is a relay pass, stored as the SHA-256 of the pass.
type Pass struct {
	Name     string     `json:"name"`
	SHA256   string     `json:"sha256"`
	Created  time.Time  `json:"created"`
	LastUsed *time.Time `json:"last_used"`
	Revoked  *time.Time `json:"revoked"`
	Usage    []Usage    `json:"usage,omitempty"` // newest month first, at most usageMonths
}

// Usage is a pass's connections and data bytes (both directions) in a month.
type Usage struct {
	Month       string `json:"month"` // YYYY-MM, UTC
	Connections int64  `json:"connections"`
	Bytes       int64  `json:"bytes"`
}

// usageMonths: this month and last month.
const usageMonths = 2

// Month is t's month in UTC, as YYYY-MM.
func Month(t time.Time) string {
	return t.UTC().Format("2006-01")
}

// PreviousMonth is the month before t's, in UTC, as YYYY-MM.
func PreviousMonth(t time.Time) string {
	y, m, _ := t.UTC().Date()
	return Month(time.Date(y, m-1, 1, 0, 0, 0, 0, time.UTC))
}

// Invite is an invite code, stored as the SHA-256 of the normalized code.
type Invite struct {
	Name     string     `json:"name"`
	SHA256   string     `json:"sha256"`
	Created  time.Time  `json:"created"`
	Expires  time.Time  `json:"expires"`
	Redeemed *time.Time `json:"redeemed"`
	Revoked  *time.Time `json:"revoked"`
}

const stateVersion = 1

func emptyState() State {
	return State{Version: stateVersion, Passes: []Pass{}, Invites: []Invite{}}
}

var nameRule = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)

var errBadName = errors.New("a name is 1 to 64 characters: a-z, 0-9, '.', '_' and '-', starting with a letter or digit")

// ValidName reports whether name can label passes and invites.
func ValidName(name string) bool {
	return nameRule.MatchString(name)
}

// Status is pending, redeemed, expired or revoked.
func (i Invite) Status(now time.Time) string {
	switch {
	case i.Revoked != nil:
		return "revoked"
	case i.Redeemed != nil:
		return "redeemed"
	case !now.Before(i.Expires):
		return "expired"
	}
	return "pending"
}

// Status is active or revoked.
func (p Pass) Status() string {
	if p.Revoked != nil {
		return "revoked"
	}
	return "active"
}

// WithInvite adds an invite.
func (s State) WithInvite(name, codeHash string, now, expires time.Time) State {
	s.Invites = append(slices.Clone(s.Invites), Invite{Name: name, SHA256: codeHash, Created: now, Expires: expires})
	return s
}

// Redeem uses up a pending invite and adds a pass with the invite's name. It
// returns the name and false if no pending invite has codeHash.
func (s State) Redeem(codeHash, passHash string, now time.Time) (State, string, bool) {
	i := slices.IndexFunc(s.Invites, func(inv Invite) bool {
		return inv.SHA256 == codeHash && inv.Status(now) == "pending"
	})
	if i < 0 {
		return s, "", false
	}
	invites := slices.Clone(s.Invites)
	invites[i].Redeemed = &now
	name := invites[i].Name
	s.Invites = invites
	s.Passes = append(slices.Clone(s.Passes), Pass{Name: name, SHA256: passHash, Created: now})
	return s, name, true
}

// Revoke revokes the active passes and pending invites named name. It returns
// the hashes of the passes it revoked and the number of invites.
func (s State) Revoke(name string, now time.Time) (State, []string, int) {
	var passes []string
	invites := 0
	s.Passes = mapSlice(s.Passes, func(p Pass) Pass {
		if p.Name == name && p.Revoked == nil {
			passes = append(passes, p.SHA256)
			p.Revoked = &now
		}
		return p
	})
	s.Invites = mapSlice(s.Invites, func(i Invite) Invite {
		if i.Name == name && i.Status(now) == "pending" {
			invites++
			i.Revoked = &now
		}
		return i
	})
	return s, passes, invites
}

// Prune deletes invites and passes that ended (expired, redeemed or revoked)
// more than keep ago.
func (s State) Prune(now time.Time, keep time.Duration) State {
	before := now.Add(-keep)
	old := func(t *time.Time) bool { return t != nil && t.Before(before) }
	s.Passes = slices.DeleteFunc(slices.Clone(s.Passes), func(p Pass) bool { return old(p.Revoked) })
	s.Invites = slices.DeleteFunc(slices.Clone(s.Invites), func(i Invite) bool {
		return old(i.Redeemed) || old(i.Revoked) || (i.Redeemed == nil && i.Revoked == nil && i.Expires.Before(before))
	})
	return s
}

// ActivePass reports whether passHash is an active pass.
func (s State) ActivePass(passHash string) bool {
	return slices.ContainsFunc(s.Passes, func(p Pass) bool { return p.SHA256 == passHash && p.Revoked == nil })
}

// WithLastUsed sets the last use of the passes in used.
func (s State) WithLastUsed(used map[string]time.Time) State {
	s.Passes = mapSlice(s.Passes, func(p Pass) Pass {
		if t, ok := used[p.SHA256]; ok {
			p.LastUsed = &t
		}
		return p
	})
	return s
}

// WithUsage adds the usage in add (by pass hash; Month is ignored) to month.
// A new month starts a new entry; older entries beyond usageMonths are dropped.
func (s State) WithUsage(add map[string]Usage, month string) State {
	s.Passes = mapSlice(s.Passes, func(p Pass) Pass {
		u, ok := add[p.SHA256]
		if !ok {
			return p
		}
		current := Usage{Month: month}
		rest := p.Usage
		if len(rest) > 0 && rest[0].Month == month {
			current, rest = rest[0], rest[1:]
		}
		current.Connections += u.Connections
		current.Bytes += u.Bytes
		p.Usage = append([]Usage{current}, rest[:min(len(rest), usageMonths-1)]...)
		return p
	})
	return s
}

// UsageIn is the pass's usage in month, zero if there's none.
func (p Pass) UsageIn(month string) Usage {
	for _, u := range p.Usage {
		if u.Month == month {
			return u
		}
	}
	return Usage{Month: month}
}

func mapSlice[T any](in []T, f func(T) T) []T {
	out := make([]T, len(in))
	for i, v := range in {
		out[i] = f(v)
	}
	return out
}
