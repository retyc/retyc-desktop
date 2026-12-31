package session

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/retyc/retyc-desktop/internal/agent"
	"github.com/retyc/retyc-desktop/internal/vault"
)

func TestPrepareWithoutIdentity(t *testing.T) {
	idp := newFakeIDP(t)
	e := newEnv(t, idp, nil)
	known := make(chan string, 1)
	e.backend.SetOnAccount(func(email string) { known <- email })
	s := e.login(t)
	if err := s.Prepare(ctx(t)); err != nil {
		t.Fatalf("Prepare = %v", err)
	}
	select {
	case got := <-known:
		if got != "alice@example.test" {
			t.Fatalf("SetOnAccount got %q", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the account e-mail was never handed over")
	}
	// No identity stored: a changed passphrase concerns nothing here.
	idp.setPassphrase("new passphrase")
	if err := s.CheckKey(ctx(t)); err != nil {
		t.Fatalf("CheckKey = %v", err)
	}
	idp.with(func(f *fakeIDP) { f.key = nil })
	if err := s.Prepare(ctx(t)); !errors.Is(err, agent.ErrNoActiveKey) {
		t.Fatalf("Prepare without key = %v", err)
	}
}

func TestPrepareKeepsThenWipesTheIdentity(t *testing.T) {
	idp := newFakeIDP(t)
	e := newEnv(t, idp, nil)
	if err := e.login(t).Unlock(ctx(t), []byte(passphrase)); err != nil {
		t.Fatal(err)
	}
	as, err := e.backend.Resume(ctx(t))
	if err != nil {
		t.Fatal(err)
	}
	s := as.(*Session)
	if err := s.Prepare(ctx(t)); err != nil {
		t.Fatalf("Prepare = %v", err)
	}
	if id, err := e.vault.LoadIdentity(); err != nil || id.Secret != idp.identitySecret {
		t.Fatalf("the stored identity was not kept: %v", err)
	}
	if s.identity != nil || s.key == nil || s.key.Secret != "" {
		t.Fatal("the identity stays in memory without the drive")
	}

	// Changed while the agent runs, then while it does not.
	idp.setPassphrase("new passphrase")
	if err := s.CheckKey(ctx(t)); !errors.Is(err, agent.ErrKeyChanged) {
		t.Fatalf("CheckKey = %v", err)
	}
	if err := s.Prepare(ctx(t)); err != nil {
		t.Fatalf("Prepare after the change = %v", err)
	}
	if _, err := e.vault.LoadIdentity(); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the stale identity is still stored: %v", err)
	}
	if err := s.CheckKey(ctx(t)); err != nil {
		t.Fatalf("CheckKey once wiped = %v", err)
	}
}

func TestPrepareUnreadableIdentity(t *testing.T) {
	idp := newFakeIDP(t)
	dir := filepath.Join(t.TempDir(), "vault")
	e := newEnv(t, idp, vault.New(dir, newSealer(t)))
	s := e.login(t)
	// Sealed by another key: it cannot be opened.
	if err := vault.New(dir, newSealer(t)).SaveIdentity(&vault.Identity{KeyID: "key-1"}); err != nil {
		t.Fatal(err)
	}
	if err := s.Prepare(ctx(t)); err != nil {
		t.Fatalf("Prepare = %v", err)
	}
	if _, err := e.vault.LoadIdentity(); err == nil || errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the unreadable identity was removed: %v", err)
	}
}

// TestAgentWithoutMount runs the agent without the drive over the real
// session: Ready after the login, the key changed, a new start.
func TestAgentWithoutMount(t *testing.T) {
	idp := newFakeIDP(t)
	e := newEnv(t, idp, nil)
	if err := e.login(t).Unlock(ctx(t), []byte(passphrase)); err != nil {
		t.Fatal(err)
	}
	a := agent.New(e.backend, agent.Options{
		NoMount: true, CheckInterval: 20 * time.Millisecond, WatchInterval: 2 * time.Millisecond,
	})
	defer func() { _ = a.Close(context.Background()) }()
	a.Start()
	if st := a.Status(); st.State != agent.Ready || st.Drive != "" {
		t.Fatalf("status = %+v", st)
	}
	idp.setPassphrase("new passphrase")
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := e.vault.LoadIdentity(); errors.Is(err, os.ErrNotExist) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the identity of the former key is still stored")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if st := a.Status(); st.State != agent.Ready || st.Problem != agent.NoProblem {
		t.Fatalf("after the key changed: %+v", st)
	}
	e.mounter.mu.Lock()
	defer e.mounter.mu.Unlock()
	if e.mounter.mounted {
		t.Fatal("a drive was mounted")
	}
}

func TestPrepareNoActiveKeyWipesTheIdentity(t *testing.T) {
	idp := newFakeIDP(t)
	e := newEnv(t, idp, nil)
	s := e.login(t)
	if err := s.Unlock(ctx(t), []byte(passphrase)); err != nil {
		t.Fatal(err)
	}
	idp.with(func(f *fakeIDP) { f.key = nil })
	if err := s.Prepare(ctx(t)); !errors.Is(err, agent.ErrNoActiveKey) {
		t.Fatalf("Prepare = %v", err)
	}
	if _, err := e.vault.LoadIdentity(); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the identity of the deleted key is still stored: %v", err)
	}
}
