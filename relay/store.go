package relay

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// store holds the State and its file: with the channel table, the relay's
// only shared state. A change is on disk before it takes effect. Pass uses
// and usage are kept in memory until the next save.
type store struct {
	path string

	mu       sync.Mutex
	state    State
	lastUsed map[string]time.Time // pass hash -> last use, not saved yet
	usage    map[string]Usage     // pass hash -> usage, not saved yet
}

func newStore(path string, s State) *store {
	return &store{path: path, state: s, lastUsed: map[string]time.Time{}, usage: map[string]Usage{}}
}

// openStore reads the state file; a missing file is an empty state.
func openStore(path string) (*store, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return newStore(path, emptyState()), nil
	}
	if err != nil {
		return nil, err
	}
	var s State
	if err := json.Unmarshal(data, &s); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if s.Version != stateVersion {
		return nil, fmt.Errorf("%s: unsupported version %d", path, s.Version)
	}
	return newStore(path, s), nil
}

// update applies f, saves the result with the pass uses and usage so far and
// makes it the state. If f or the save fails, the state stays as it was.
func (st *store) update(f func(State) (State, error)) error {
	st.mu.Lock()
	defer st.mu.Unlock()
	next, err := f(st.withPending())
	if err != nil {
		return err
	}
	if err := writeState(st.path, next); err != nil {
		return err
	}
	st.state, st.lastUsed, st.usage = next, map[string]time.Time{}, map[string]Usage{}
	return nil
}

// withPending is the state with the pass uses and usage not saved yet; usage
// counts for the current month. Needs mu held.
func (st *store) withPending() State {
	return st.state.WithLastUsed(st.lastUsed).WithUsage(st.usage, Month(time.Now()))
}

// flush saves the pass uses and usage, if there are any.
func (st *store) flush() error {
	st.mu.Lock()
	pending := len(st.lastUsed) > 0 || len(st.usage) > 0
	st.mu.Unlock()
	if !pending {
		return nil
	}
	return st.update(func(s State) (State, error) { return s, nil })
}

// usePass reports whether pass is an active relay pass and records its use.
// It returns the pass's hash.
func (st *store) usePass(pass string, now time.Time) (string, bool) {
	hash := hashString(pass)
	st.mu.Lock()
	defer st.mu.Unlock()
	if !st.state.ActivePass(hash) {
		return "", false
	}
	st.lastUsed[hash] = now
	return hash, true
}

// addUsage records connections and bytes for the pass with hash, until the next save.
func (st *store) addUsage(hash string, u Usage) {
	if u.Connections == 0 && u.Bytes == 0 {
		return
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	sum := st.usage[hash]
	st.usage[hash] = Usage{Connections: sum.Connections + u.Connections, Bytes: sum.Bytes + u.Bytes}
}

func (st *store) activePass(hash string) bool {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.state.ActivePass(hash)
}

// current returns the state with the pass uses and usage so far.
func (st *store) current() State {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.withPending()
}

// writeState writes the state file atomically: a crash leaves the old file or the new one.
func writeState(path string, s State) error {
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".state-*.tmp") // mode 600
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // fails harmlessly after the rename
	_, err = tmp.Write(append(data, '\n'))
	if err == nil {
		err = tmp.Sync()
	}
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		return err
	}
	dir, err := os.Open(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync() // the rename itself
}
