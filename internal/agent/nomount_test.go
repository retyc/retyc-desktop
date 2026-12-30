package agent

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/retyc/retyc-desktop/internal/mount"
)

// The agent without the drive (Options.NoMount). The mount of the session
// always fails with ErrDriverMissing: nothing may call it.

func newNoMountAgent(t *testing.T, b *fakeBackend) *Agent {
	t.Helper()
	a, _ := newAgentWith(t, b, Options{NoMount: true})

	return a
}

// noDriveSession is a session without unlocked key nor driver.
func noDriveSession() *fakeSession {
	return &fakeSession{unlockErr: ErrNeedPassphrase, mountErr: ErrDriverMissing}
}

// recordStates returns the states a goes through from now on.
func recordStates(a *Agent) func() []State {
	var mu sync.Mutex
	var seen []State
	a.Subscribe(func(st Status) {
		mu.Lock()
		defer mu.Unlock()
		seen = append(seen, st.State)
	})

	return func() []State {
		mu.Lock()
		defer mu.Unlock()

		return append([]State{}, seen...)
	}
}

func TestNoMountResume(t *testing.T) {
	s := noDriveSession()
	s.account = "alice@example.test"
	b := &fakeBackend{session: s}
	a := newNoMountAgent(t, b)
	if !a.Status().NoMount {
		t.Fatal("NoMount is not in the status before Start")
	}
	seen := recordStates(a)
	a.Start()
	st := a.Status()
	if !is(Ready, NoProblem)(st) || st.Drive != "" || !st.NoMount || st.Account != "alice@example.test" {
		t.Fatalf("status = %+v", st)
	}
	for _, state := range seen() {
		if state != Disconnected && state != Ready {
			t.Fatalf("states seen = %v", seen())
		}
	}
	if err := a.Unlock([]byte("x")); !errors.Is(err, ErrNotNow) {
		t.Fatalf("Unlock = %v", err)
	}
	if err := a.Remount(true); !errors.Is(err, ErrNotNow) {
		t.Fatalf("Remount = %v", err)
	}
	if all, id := b.counts(); all != 0 || id != 0 {
		t.Fatalf("the vault was wiped (%d, %d)", all, id)
	}
}

func TestNoMountLogin(t *testing.T) {
	login := &fakeLogin{result: noDriveSession(), release: make(chan struct{})}
	a := newNoMountAgent(t, &fakeBackend{resumeErr: ErrNotLoggedIn, login: login})
	a.Start()
	if st := a.Status(); !is(Disconnected, NoProblem)(st) {
		t.Fatalf("status = %+v", st)
	}
	if _, err := a.Login(); err != nil {
		t.Fatal(err)
	}
	close(login.release)
	st := waitFor(t, a, "ready after the login", is(Ready, NoProblem))
	if st.Login != nil {
		t.Fatalf("the prompt outlived the login: %+v", st)
	}
	a.SetAccount("alice@example.test")
	if st := a.Status(); st.Account != "alice@example.test" {
		t.Fatalf("after SetAccount: %+v", st)
	}
}

func TestNoMountKeyChangedStaysReady(t *testing.T) {
	s := noDriveSession()
	b := &fakeBackend{session: s, forgetErr: errors.New("access denied")}
	a := newNoMountAgent(t, b)
	a.Start()
	seen := recordStates(a)
	s.set(func(s *fakeSession) { s.checkErr = ErrKeyChanged })

	// The vault refuses: the session keeps the key, the wipe is tried again.
	wiped := func(n int) func(Status) bool {
		return func(Status) bool {
			_, id := b.counts()

			return id >= n
		}
	}
	waitFor(t, a, "the wipe tried again", wiped(2))
	s.get(func(s *fakeSession) {
		if len(s.unmounts) != 0 {
			t.Fatal("the session forgot a key whose identity is still stored")
		}
	})

	b.set(func(b *fakeBackend) { b.forgetErr = nil })
	waitFor(t, a, "the key forgotten by the session", func(Status) bool {
		var n int
		s.get(func(s *fakeSession) { n = len(s.unmounts) })

		return n > 0
	})
	s.set(func(s *fakeSession) { s.checkErr = nil })
	if st := a.Status(); !is(Ready, NoProblem)(st) {
		t.Fatalf("status = %+v", st)
	}
	for _, state := range seen() {
		if state != Ready {
			t.Fatalf("states seen = %v", seen())
		}
	}
	if all, _ := b.counts(); all != 0 {
		t.Fatal("the login was wiped")
	}
}

func TestNoMountNoActiveKey(t *testing.T) {
	s := noDriveSession()
	s.prepareErr = ErrNoActiveKey
	b := &fakeBackend{session: s, webURL: "https://app.test/"}
	a := newNoMountAgent(t, b)
	a.Start()
	if st := a.Status(); !is(Error, ProblemNoKey)(st) || st.WebURL != "https://app.test/" {
		t.Fatalf("status = %+v", st)
	}
	s.set(func(s *fakeSession) { s.prepareErr = nil })
	a.Retry()
	if st := a.Status(); !is(Ready, NoProblem)(st) || st.WebURL != "" {
		t.Fatalf("after Retry: %+v", st)
	}
	// The key is removed while the agent runs.
	s.set(func(s *fakeSession) { s.checkErr = ErrNoActiveKey })
	waitFor(t, a, "the missing key reported", is(Error, ProblemNoKey))
	if _, id := b.counts(); id == 0 {
		t.Fatal("the identity was not wiped")
	}
}

func TestNoMountOfflineThenBack(t *testing.T) {
	s := noDriveSession()
	b := &fakeBackend{session: s}
	a := newNoMountAgent(t, b)
	a.Start()
	s.set(func(s *fakeSession) { s.checkErr, s.prepareErr = ErrOffline, ErrOffline })
	waitFor(t, a, "offline", is(Offline, ProblemUnreachable))

	// The attempts are silent.
	var mu sync.Mutex
	busy := false
	a.Subscribe(func(st Status) {
		mu.Lock()
		defer mu.Unlock()
		busy = busy || st.Activity != Idle
	})
	var before int
	s.get(func(s *fakeSession) { before = s.prepares })
	waitFor(t, a, "two attempts", func(Status) bool {
		var n int
		s.get(func(s *fakeSession) { n = s.prepares })

		return n >= before+2
	})
	s.set(func(s *fakeSession) { s.checkErr, s.prepareErr = nil, nil })
	waitFor(t, a, "ready again", is(Ready, NoProblem))
	mu.Lock()
	defer mu.Unlock()
	if busy {
		t.Fatal("an attempt while offline showed an activity")
	}
	if all, id := b.counts(); all != 0 || id != 0 {
		t.Fatal("going offline wiped the vault")
	}
}

func TestNoMountStartOfflineThenBack(t *testing.T) {
	b := &fakeBackend{resumeErr: ErrOffline}
	a := newNoMountAgent(t, b)
	a.Start()
	if st := a.Status(); !is(Offline, ProblemUnreachable)(st) {
		t.Fatalf("status = %+v", st)
	}
	b.set(func(b *fakeBackend) { b.resumeErr, b.session = nil, noDriveSession() })
	waitFor(t, a, "ready after the network is back", is(Ready, NoProblem))
}

func TestNoMountSessionEnded(t *testing.T) {
	for name, end := range map[string]func(s *fakeSession){
		"check":   func(s *fakeSession) { s.checkErr = fmt.Errorf("refresh: %w", ErrSessionEnded) },
		"offline": func(s *fakeSession) { s.checkErr, s.prepareErr = ErrOffline, ErrSessionEnded },
	} {
		t.Run(name, func(t *testing.T) {
			s := noDriveSession()
			b := &fakeBackend{session: s}
			a := newNoMountAgent(t, b)
			a.Start()
			s.set(end)
			waitFor(t, a, "disconnected after the session ended", is(Disconnected, ProblemSessionEnded))
			if all, _ := b.counts(); all == 0 {
				t.Fatal("the vault was not wiped")
			}
			s.get(func(s *fakeSession) {
				if s.closed != 1 {
					t.Fatalf("session closed %d times", s.closed)
				}
			})
		})
	}
}

func TestNoMountForbidden(t *testing.T) {
	s := noDriveSession()
	a := newNoMountAgent(t, &fakeBackend{session: s})
	a.Start()
	s.set(func(s *fakeSession) { s.checkErr = ErrForbidden })
	waitFor(t, a, "the refusal reported", is(Error, ProblemForbidden))
	s.set(func(s *fakeSession) { s.checkErr = nil })
	a.Retry()
	if st := a.Status(); !is(Ready, NoProblem)(st) {
		t.Fatalf("after Retry: %+v", st)
	}
}

func TestNoMountLogout(t *testing.T) {
	s := noDriveSession()
	b := &fakeBackend{session: s}
	a := newNoMountAgent(t, b)
	a.Start()
	if err := a.Logout(false); err != nil {
		t.Fatal(err)
	}
	if st := a.Status(); !is(Disconnected, NoProblem)(st) || !st.NoMount {
		t.Fatalf("after Logout: %+v", st)
	}
	s.get(func(s *fakeSession) {
		if s.revoked != 1 || s.closed != 1 {
			t.Fatalf("session after Logout: revoked %d, closed %d", s.revoked, s.closed)
		}
	})
	if all, _ := b.counts(); all != 1 {
		t.Fatalf("ForgetAll calls = %d", all)
	}
}

func TestNoMountQuit(t *testing.T) {
	for name, quit := range map[string]func(a *Agent) error{
		"Stop":  func(a *Agent) error { return a.Stop(false) },
		"Close": func(a *Agent) error { return a.Close(context.Background()) },
	} {
		t.Run(name, func(t *testing.T) {
			s := noDriveSession()
			s.unmountErr = mount.ErrBusy
			b := &fakeBackend{session: s}
			a := newNoMountAgent(t, b)
			a.Start()
			if err := quit(a); err != nil {
				t.Fatal(err)
			}
			s.get(func(s *fakeSession) {
				if len(s.unmounts) != 0 || s.closed != 1 || s.revoked != 0 {
					t.Fatalf("unmounts %v, closed %d, revoked %d", s.unmounts, s.closed, s.revoked)
				}
			})
			if all, id := b.counts(); all != 0 || id != 0 {
				t.Fatal("quitting wiped the vault")
			}
		})
	}
}

func TestNoMountCheckSoon(t *testing.T) {
	s := noDriveSession()
	a := New(&fakeBackend{session: s}, Options{
		NoMount: true, CheckInterval: time.Hour, WatchInterval: time.Hour, MinCheckGap: time.Millisecond,
	})
	t.Cleanup(func() { _ = a.Close(context.Background()) })
	a.Start()
	time.Sleep(5 * time.Millisecond)
	s.set(func(s *fakeSession) { s.checkErr = ErrForbidden })
	a.CheckSoon()
	waitFor(t, a, "the check asked for", is(Error, ProblemForbidden))
}
