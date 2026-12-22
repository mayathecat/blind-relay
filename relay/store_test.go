package relay

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func tempStore(t *testing.T) (*store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "state.json")
	st, err := openStore(path)
	if err != nil {
		t.Fatal(err)
	}
	return st, path
}

func addInvite(t *testing.T, st *store, name, code string) {
	t.Helper()
	err := st.update(func(s State) (State, error) {
		return s.WithInvite(name, hashString(code), t0, t0.Add(day)), nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestStoreMissingFileIsEmpty(t *testing.T) {
	st, path := tempStore(t)
	if s := st.current(); len(s.Passes)+len(s.Invites) != 0 {
		t.Fatal("not empty")
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("opening created the file")
	}
}

func TestStoreSurvivesRestart(t *testing.T) {
	st, path := tempStore(t)
	addInvite(t, st, "alice", "CODE")
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v, want 600", info.Mode().Perm())
	}
	again, err := openStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := again.current().Invites; len(got) != 1 || got[0].Name != "alice" || !got[0].Expires.Equal(t0.Add(day)) {
		t.Fatalf("after restart: %+v", got)
	}
}

func TestStoreFailedSaveKeepsState(t *testing.T) {
	st, path := tempStore(t)
	addInvite(t, st, "alice", "CODE")
	before, _ := os.ReadFile(path)

	if err := os.Chmod(filepath.Dir(path), 0o500); err != nil { // no new files: the save fails
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(filepath.Dir(path), 0o700) })
	err := st.update(func(s State) (State, error) {
		return s.WithInvite("bob", hashString("CODE2"), t0, t0.Add(day)), nil
	})
	if err == nil {
		t.Fatal("save into a read-only directory succeeded")
	}
	if got := st.current().Invites; len(got) != 1 {
		t.Fatalf("state changed after a failed save: %d invites", len(got))
	}
	if after, _ := os.ReadFile(path); string(after) != string(before) {
		t.Fatal("file changed after a failed save")
	}
}

func TestStoreIgnoresHalfWrittenTempFile(t *testing.T) {
	st, path := tempStore(t)
	addInvite(t, st, "alice", "CODE")
	// A crash during a write leaves a temporary file, never a half-written state file.
	if err := os.WriteFile(filepath.Join(filepath.Dir(path), ".state-123.tmp"), []byte(`{"vers`), 0o600); err != nil {
		t.Fatal(err)
	}
	again, err := openStore(path)
	if err != nil || len(again.current().Invites) != 1 {
		t.Fatalf("reopen: %v", err)
	}
	addInvite(t, again, "bob", "CODE2")
}

func TestStoreRefusesBadFiles(t *testing.T) {
	for name, content := range map[string]string{
		"not JSON":      `{"version":`,
		"other version": `{"version":2,"passes":[],"invites":[]}`,
	} {
		path := filepath.Join(t.TempDir(), "state.json")
		os.WriteFile(path, []byte(content), 0o600)
		if _, err := openStore(path); err == nil {
			t.Errorf("%s: opened", name)
		}
	}
}

func TestStoreUpdateErrorKeepsState(t *testing.T) {
	st, path := tempStore(t)
	addInvite(t, st, "alice", "CODE")
	before, _ := os.ReadFile(path)
	err := st.update(func(s State) (State, error) {
		return s.WithInvite("bob", "x", t0, t0), errors.New("no")
	})
	if err == nil || len(st.current().Invites) != 1 {
		t.Fatal("a failed change took effect")
	}
	if after, _ := os.ReadFile(path); string(after) != string(before) {
		t.Fatal("a failed change was saved")
	}
}

func TestStorePassUseIsSavedLater(t *testing.T) {
	st, path := tempStore(t)
	addInvite(t, st, "alice", "CODE")
	st.update(func(s State) (State, error) {
		s, _, _ = s.Redeem(hashString("CODE"), hashString("pass"), t0)
		return s, nil
	})
	if _, ok := st.usePass("wrong", t0); ok {
		t.Fatal("a wrong pass was accepted")
	}
	used := t0.Add(time.Hour)
	hash, ok := st.usePass("pass", used)
	if !ok || hash != hashString("pass") {
		t.Fatal("the pass was refused")
	}
	if !st.activePass(hash) {
		t.Fatal("activePass is false")
	}
	if p := st.current().Passes[0]; p.LastUsed == nil || !p.LastUsed.Equal(used) {
		t.Fatal("current state has no last use")
	}
	if again, _ := openStore(path); again.current().Passes[0].LastUsed != nil {
		t.Fatal("the use was saved right away")
	}
	if err := st.flush(); err != nil {
		t.Fatal(err)
	}
	if again, _ := openStore(path); again.current().Passes[0].LastUsed == nil {
		t.Fatal("flush didn't save the use")
	}
}

func TestDevStateHasTheDevPass(t *testing.T) {
	st, err := openStore("state.dev.json")
	if err != nil {
		t.Fatal(err)
	}
	if !st.current().ActivePass(hashString("dev-pass")) {
		t.Fatal(`"dev-pass" isn't an active pass in state.dev.json`)
	}
}

func TestStoreKeepsUsageAcrossRestart(t *testing.T) {
	st, path := tempStore(t)
	h := hashString("pass")
	err := st.update(func(s State) (State, error) {
		s.Passes = []Pass{{Name: "alice", SHA256: h, Created: t0}}
		return s, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	st.addUsage(h, Usage{Connections: 1, Bytes: 5})
	st.addUsage(h, Usage{Bytes: 7})
	st.addUsage(h, Usage{}) // nothing: no pending save
	if err := st.flush(); err != nil {
		t.Fatal(err)
	}
	again, err := openStore(path)
	if err != nil {
		t.Fatal(err)
	}
	want := Usage{Month: Month(time.Now()), Connections: 1, Bytes: 12}
	if got := again.current().Passes[0].Usage; len(got) != 1 || got[0] != want {
		t.Fatalf("after restart: %v, want %v", got, want)
	}
}
