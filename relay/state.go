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

func mapSlice[T any](in []T, f func(T) T) []T {
	out := make([]T, len(in))
	for i, v := range in {
		out[i] = f(v)
	}
	return out
}
