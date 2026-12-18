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
// are kept in memory until the next save.
type store struct {
	path string

	mu       sync.Mutex
	state    State
	lastUsed map[string]time.Time // pass hash -> last use, not saved yet
}

// openStore reads the state file; a missing file is an empty state.
func openStore(path string) (*store, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return &store{path: path, state: emptyState(), lastUsed: map[string]time.Time{}}, nil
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
	return &store{path: path, state: s, lastUsed: map[string]time.Time{}}, nil
}

// update applies f, saves the result with the pass uses so far and makes it
// the state. If f or the save fails, the state stays as it was.
func (st *store) update(f func(State) (State, error)) error {
	st.mu.Lock()
	defer st.mu.Unlock()
	next, err := f(st.state.WithLastUsed(st.lastUsed))
	if err != nil {
		return err
	}
	if err := writeState(st.path, next); err != nil {
		return err
	}
	st.state, st.lastUsed = next, map[string]time.Time{}
	return nil
}

// flush saves the pass uses, if there are any.
func (st *store) flush() error {
	st.mu.Lock()
	pending := len(st.lastUsed) > 0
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

func (st *store) activePass(hash string) bool {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.state.ActivePass(hash)
}

// current returns the state with the pass uses so far.
func (st *store) current() State {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.state.WithLastUsed(st.lastUsed)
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
