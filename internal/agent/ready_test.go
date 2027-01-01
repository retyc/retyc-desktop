package agent

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"
)

// lockedSession is a session without unlocked key.
func lockedSession() *fakeSession { return &fakeSession{unlockErr: ErrNeedPassphrase} }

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

func TestReadyResume(t *testing.T) {
	s := lockedSession()
	s.account = "alice@example.test"
	b := &fakeBackend{session: s}
	a, _ := newAgent(t, b)
	seen := recordStates(a)
	a.Start()
	st := a.Status()
	if !is(Ready, NoProblem)(st) || st.Account != "alice@example.test" {
		t.Fatalf("status = %+v", st)
	}
	for _, state := range seen() {
		if state != Disconnected && state != Ready {
			t.Fatalf("states seen = %v", seen())
		}
	}
	if all, id := b.counts(); all != 0 || id != 0 {
		t.Fatalf("the vault was wiped (%d, %d)", all, id)
	}
}

func TestReadyKeyChangedStaysReady(t *testing.T) {
	s := lockedSession()
	b := &fakeBackend{session: s, forgetErr: errors.New("access denied")}
	a, _ := newAgent(t, b)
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
		if s.forgets != 0 {
			t.Fatal("the session forgot a key whose identity is still stored")
		}
	})

	b.set(func(b *fakeBackend) { b.forgetErr = nil })
	waitFor(t, a, "the key forgotten by the session", func(Status) bool {
		var n int
		s.get(func(s *fakeSession) { n = s.forgets })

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

func TestReadyNoActiveKey(t *testing.T) {
	s := lockedSession()
	s.prepareErr = ErrNoActiveKey
	b := &fakeBackend{session: s, webURL: "https://app.test/"}
	a, _ := newAgent(t, b)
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

func TestReadyOfflineThenBack(t *testing.T) {
	s := lockedSession()
	b := &fakeBackend{session: s}
	a, _ := newAgent(t, b)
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

func TestReadyStartOfflineThenBack(t *testing.T) {
	b := &fakeBackend{resumeErr: ErrOffline}
	a, _ := newAgent(t, b)
	a.Start()
	if st := a.Status(); !is(Offline, ProblemUnreachable)(st) {
		t.Fatalf("status = %+v", st)
	}
	b.set(func(b *fakeBackend) { b.resumeErr, b.session = nil, lockedSession() })
	waitFor(t, a, "ready after the network is back", is(Ready, NoProblem))
}

func TestReadySessionEnded(t *testing.T) {
	for name, end := range map[string]func(s *fakeSession){
		"check":   func(s *fakeSession) { s.checkErr = fmt.Errorf("refresh: %w", ErrSessionEnded) },
		"offline": func(s *fakeSession) { s.checkErr, s.prepareErr = ErrOffline, ErrSessionEnded },
	} {
		t.Run(name, func(t *testing.T) {
			s := lockedSession()
			b := &fakeBackend{session: s}
			a, _ := newAgent(t, b)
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

func TestReadyForbidden(t *testing.T) {
	s := lockedSession()
	a, _ := newAgent(t, &fakeBackend{session: s})
	a.Start()
	s.set(func(s *fakeSession) { s.checkErr = ErrForbidden })
	waitFor(t, a, "the refusal reported", is(Error, ProblemForbidden))
	s.set(func(s *fakeSession) { s.checkErr = nil })
	a.Retry()
	if st := a.Status(); !is(Ready, NoProblem)(st) {
		t.Fatalf("after Retry: %+v", st)
	}
}

func TestReadyLogout(t *testing.T) {
	s := lockedSession()
	b := &fakeBackend{session: s}
	a, _ := newAgent(t, b)
	a.Start()
	if err := a.Logout(); err != nil {
		t.Fatal(err)
	}
	if st := a.Status(); !is(Disconnected, NoProblem)(st) {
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

func TestReadyClose(t *testing.T) {
	s := lockedSession()
	b := &fakeBackend{session: s}
	a, _ := newAgent(t, b)
	a.Start()
	a.Close()
	a.Close() // a second time changes nothing
	s.get(func(s *fakeSession) {
		if s.closed != 1 || s.revoked != 0 {
			t.Fatalf("closed %d, revoked %d", s.closed, s.revoked)
		}
	})
	if all, id := b.counts(); all != 0 || id != 0 {
		t.Fatal("quitting wiped the vault")
	}
	if err := a.Logout(); !errors.Is(err, ErrNotNow) {
		t.Fatalf("Logout after Close = %v", err)
	}
}

func TestReadyCheckSoon(t *testing.T) {
	s := lockedSession()
	a := New(&fakeBackend{session: s}, Options{
		CheckInterval: time.Hour, TickInterval: time.Hour, MinCheckGap: time.Millisecond,
	})
	t.Cleanup(a.Close)
	a.Start()
	time.Sleep(5 * time.Millisecond)
	s.set(func(s *fakeSession) { s.checkErr = ErrForbidden })
	a.CheckSoon()
	waitFor(t, a, "the check asked for", is(Error, ProblemForbidden))
}
