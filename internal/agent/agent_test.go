package agent

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/retyc/retyc-desktop/internal/mount"
)

// fakeBackend and fakeSession script the answers of the backend. Each field
// is read under mu at the time of the call.
type fakeBackend struct {
	mu          sync.Mutex
	resumeErr   error
	session     *fakeSession
	startErr    error
	login       *fakeLogin
	forgotAll   int
	forgotID    int
	forgetErr   error
	webURL      string
	resumeCalls int
}

func (b *fakeBackend) Resume(context.Context) (Session, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.resumeCalls++
	if b.resumeErr != nil {
		return nil, b.resumeErr
	}

	return b.session, nil
}

func (b *fakeBackend) StartLogin(context.Context) (Login, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.startErr != nil {
		return nil, b.startErr
	}

	return b.login, nil
}

func (b *fakeBackend) ForgetIdentity() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.forgotID++

	return b.forgetErr
}

func (b *fakeBackend) ForgetAll() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.forgotAll++

	return b.forgetErr
}

func (b *fakeBackend) WebURL(context.Context) string { return b.webURL }

func (b *fakeBackend) set(fn func(b *fakeBackend)) {
	b.mu.Lock()
	defer b.mu.Unlock()
	fn(b)
}

func (b *fakeBackend) counts() (forgotAll, forgotID int) {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.forgotAll, b.forgotID
}

type fakeLogin struct {
	result  *fakeSession
	err     error
	release chan struct{}
}

func (l *fakeLogin) Prompt() LoginPrompt {
	return LoginPrompt{UserCode: "ABCD-EFGH", URL: "https://idp.test/device?user_code=ABCD-EFGH"}
}

func (l *fakeLogin) Wait(ctx context.Context) (Session, error) {
	select {
	case <-l.release:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if l.err != nil {
		return nil, l.err
	}

	return l.result, nil
}

type fakeSession struct {
	mu          sync.Mutex
	unlockErr   error // for a nil passphrase
	passphrase  string
	passErr     error // for a passphrase, when not nil
	mountErr    error
	unmountErr  error
	checkErr    error
	unlocked    bool
	mounted     bool
	unmounts    []bool
	revoked     int
	closed      int
	checks      int
	seenPassLen int
}

func (s *fakeSession) Unlock(_ context.Context, passphrase []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if passphrase == nil {
		if s.unlockErr != nil {
			return s.unlockErr
		}
		s.unlocked = true

		return nil
	}
	s.seenPassLen = len(passphrase)
	if s.passErr != nil {
		return s.passErr
	}
	if string(passphrase) != s.passphrase {
		return fmt.Errorf("unlock: %w", ErrWrongPassphrase)
	}
	s.unlocked = true
	s.unlockErr = nil

	return nil
}

func (s *fakeSession) Mount(context.Context) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.mountErr != nil {
		return "", s.mountErr
	}
	s.mounted = true

	return "R:", nil
}

func (s *fakeSession) Unmount(_ context.Context, force bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.unmounts = append(s.unmounts, force)
	if !s.mounted {
		return mount.ErrNotMounted
	}
	if s.unmountErr != nil && !force {
		return s.unmountErr
	}
	s.mounted, s.unlocked = false, false

	return nil
}

func (s *fakeSession) CheckKey(context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.checks++

	return s.checkErr
}

func (s *fakeSession) Revoke(context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.revoked++

	return nil
}

func (s *fakeSession) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed++
}

func (s *fakeSession) set(fn func(s *fakeSession)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	fn(s)
}

func (s *fakeSession) get(fn func(s *fakeSession)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	fn(s)
}

// newAgent returns an agent over b with short periods, closed at the end
// of the test, and a log of its messages.
func newAgent(t *testing.T, b *fakeBackend) (*Agent, *strings.Builder) {
	t.Helper()
	var mu sync.Mutex
	var log strings.Builder
	a := New(b, Options{
		CheckInterval: 20 * time.Millisecond,
		RetryInterval: 10 * time.Millisecond,
		Logf: func(format string, args ...any) {
			mu.Lock()
			defer mu.Unlock()
			fmt.Fprintf(&log, format+"\n", args...)
		},
	})
	t.Cleanup(func() { _ = a.Close(context.Background()) })

	return a, &log
}

// waitFor waits until the status satisfies ok.
func waitFor(t *testing.T, a *Agent, what string, ok func(Status) bool) Status {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if st := a.Status(); ok(st) {
			return st
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("waiting for %s: status %+v", what, a.Status())

	return Status{}
}

func is(state State, problem Problem) func(Status) bool {
	return func(s Status) bool { return s.State == state && s.Problem == problem && s.Activity == Idle }
}

func TestStartWithoutLogin(t *testing.T) {
	b := &fakeBackend{resumeErr: fmt.Errorf("token: %w", ErrNotLoggedIn)}
	a, _ := newAgent(t, b)
	a.Start()
	if st := a.Status(); !is(Disconnected, NoProblem)(st) {
		t.Fatalf("status = %+v", st)
	}
	if all, _ := b.counts(); all != 1 {
		t.Fatalf("ForgetAll calls = %d, want 1 (no stale identity left)", all)
	}
}

func TestStartSilentMount(t *testing.T) {
	s := &fakeSession{}
	b := &fakeBackend{session: s}
	a, _ := newAgent(t, b)
	var mu sync.Mutex
	var seen []State
	a.Subscribe(func(st Status) {
		mu.Lock()
		defer mu.Unlock()
		if len(seen) == 0 || seen[len(seen)-1] != st.State {
			seen = append(seen, st.State)
		}
	})
	a.Start()
	st := a.Status()
	if !is(Mounted, NoProblem)(st) || st.Drive != "R:" {
		t.Fatalf("status = %+v", st)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(seen) != 2 || seen[1] != Mounted {
		t.Fatalf("states seen = %v", seen)
	}
}

func TestStartVaultFailureKeepsSecrets(t *testing.T) {
	b := &fakeBackend{resumeErr: fmt.Errorf("%w: %w", ErrVault, errors.New("CryptUnprotectData"))}
	a, _ := newAgent(t, b)
	a.Start()
	if st := a.Status(); !is(Error, ProblemVault)(st) {
		t.Fatalf("status = %+v", st)
	}
	if all, id := b.counts(); all != 0 || id != 0 {
		t.Fatalf("a vault failure wiped the vault (%d, %d)", all, id)
	}
	// Retry once the vault answers.
	b.set(func(b *fakeBackend) { b.resumeErr, b.session = nil, &fakeSession{} })
	a.Retry()
	if st := a.Status(); !is(Mounted, NoProblem)(st) {
		t.Fatalf("after Retry: %+v", st)
	}
}

func TestStartSessionEnded(t *testing.T) {
	b := &fakeBackend{resumeErr: ErrSessionEnded}
	a, _ := newAgent(t, b)
	a.Start()
	if st := a.Status(); !is(Disconnected, ProblemSessionEnded)(st) {
		t.Fatalf("status = %+v", st)
	}
	if all, _ := b.counts(); all != 1 {
		t.Fatalf("ForgetAll calls = %d", all)
	}
}

func TestStartOfflineThenBack(t *testing.T) {
	b := &fakeBackend{resumeErr: ErrOffline}
	a, _ := newAgent(t, b)
	a.Start()
	if st := a.Status(); !is(Offline, ProblemUnreachable)(st) {
		t.Fatalf("status = %+v", st)
	}
	b.set(func(b *fakeBackend) { b.resumeErr, b.session = nil, &fakeSession{} })
	waitFor(t, a, "mounted after the network is back", is(Mounted, NoProblem))
}

func TestPassphraseFlow(t *testing.T) {
	s := &fakeSession{unlockErr: ErrNeedPassphrase, passphrase: "right"}
	a, _ := newAgent(t, &fakeBackend{session: s})
	a.Start()
	if st := a.Status(); !is(Locked, NoProblem)(st) {
		t.Fatalf("status = %+v", st)
	}

	wrong := []byte("wrong")
	if err := a.Unlock(wrong); !errors.Is(err, ErrWrongPassphrase) {
		t.Fatalf("Unlock(wrong) = %v", err)
	}
	if st := a.Status(); !is(Locked, ProblemWrongPassphrase)(st) {
		t.Fatalf("after a wrong passphrase: %+v", st)
	}
	if string(wrong) != "\x00\x00\x00\x00\x00" {
		t.Fatalf("the passphrase was not wiped: %q", wrong)
	}
	if err := a.Unlock(nil); !errors.Is(err, ErrWrongPassphrase) {
		t.Fatalf("Unlock(empty) = %v", err)
	}

	if err := a.Unlock([]byte("right")); err != nil {
		t.Fatalf("Unlock(right) = %v", err)
	}
	if st := a.Status(); !is(Mounted, NoProblem)(st) || st.Drive != "R:" {
		t.Fatalf("after the right passphrase: %+v", st)
	}
	if err := a.Unlock([]byte("right")); !errors.Is(err, ErrNotNow) {
		t.Fatalf("Unlock while mounted = %v", err)
	}
}

func TestUnlockOfflineStaysLocked(t *testing.T) {
	s := &fakeSession{unlockErr: ErrNeedPassphrase, passErr: ErrOffline}
	a, _ := newAgent(t, &fakeBackend{session: s})
	a.Start()
	if err := a.Unlock([]byte("x")); !errors.Is(err, ErrOffline) {
		t.Fatalf("Unlock = %v", err)
	}
	if st := a.Status(); !is(Locked, ProblemUnreachable)(st) {
		t.Fatalf("status = %+v", st)
	}
}

func TestNoActiveKey(t *testing.T) {
	s := &fakeSession{unlockErr: ErrNoActiveKey}
	a, _ := newAgent(t, &fakeBackend{session: s, webURL: "https://app.test/"})
	a.Start()
	st := a.Status()
	if !is(Error, ProblemNoKey)(st) || st.WebURL != "https://app.test/" {
		t.Fatalf("status = %+v", st)
	}
	// The key is created in the web application, then Retry.
	s.set(func(s *fakeSession) { s.unlockErr = ErrNeedPassphrase })
	a.Retry()
	if st := a.Status(); !is(Locked, NoProblem)(st) || st.WebURL != "" {
		t.Fatalf("after Retry: %+v", st)
	}
}

func TestDriverMissing(t *testing.T) {
	s := &fakeSession{mountErr: fmt.Errorf("mount: %w", ErrDriverMissing)}
	a, _ := newAgent(t, &fakeBackend{session: s})
	a.Start()
	if st := a.Status(); !is(Error, ProblemDriver)(st) {
		t.Fatalf("status = %+v", st)
	}
	s.set(func(s *fakeSession) { s.mountErr = errors.New("WinFsp refused") })
	a.Retry()
	if st := a.Status(); !is(Error, ProblemMount)(st) {
		t.Fatalf("status = %+v", st)
	}
}

func TestLoginFlow(t *testing.T) {
	s := &fakeSession{unlockErr: ErrNeedPassphrase}
	login := &fakeLogin{result: s, release: make(chan struct{})}
	b := &fakeBackend{resumeErr: ErrNotLoggedIn, login: login}
	a, _ := newAgent(t, b)
	a.Start()

	prompt, err := a.Login()
	if err != nil || prompt.UserCode != "ABCD-EFGH" {
		t.Fatalf("Login = %+v, %v", prompt, err)
	}
	st := a.Status()
	if st.State != Disconnected || st.Activity != WaitingLogin || st.Login == nil || st.Login.URL == "" {
		t.Fatalf("waiting status = %+v", st)
	}
	again, err := a.Login()
	if err != nil || again != prompt {
		t.Fatalf("second Login = %+v, %v", again, err)
	}

	close(login.release)
	st = waitFor(t, a, "locked after the login", is(Locked, NoProblem))
	if st.Login != nil {
		t.Fatalf("the prompt outlived the login: %+v", st)
	}
	if _, err := a.Login(); !errors.Is(err, ErrNotNow) {
		t.Fatalf("Login while logged in = %v", err)
	}
}

func TestLoginOutcomes(t *testing.T) {
	cases := []struct {
		err  error
		want Problem
	}{
		{ErrLoginExpired, ProblemLoginExpired},
		{ErrLoginDenied, ProblemLoginDenied},
		{ErrOffline, ProblemUnreachable},
		{errors.New("boom"), ProblemLoginFailed},
	}
	for _, tc := range cases {
		t.Run(string(tc.want), func(t *testing.T) {
			login := &fakeLogin{err: tc.err, release: make(chan struct{})}
			a, _ := newAgent(t, &fakeBackend{resumeErr: ErrNotLoggedIn, login: login})
			a.Start()
			if _, err := a.Login(); err != nil {
				t.Fatal(err)
			}
			close(login.release)
			waitFor(t, a, "the login outcome", is(Disconnected, tc.want))
		})
	}
}

func TestLoginCancel(t *testing.T) {
	login := &fakeLogin{release: make(chan struct{})}
	a, _ := newAgent(t, &fakeBackend{resumeErr: ErrNotLoggedIn, login: login})
	a.Start()
	if _, err := a.Login(); err != nil {
		t.Fatal(err)
	}
	a.CancelLogin()
	waitFor(t, a, "the login cancelled", is(Disconnected, NoProblem))
}

func TestLoginStartFails(t *testing.T) {
	a, _ := newAgent(t, &fakeBackend{resumeErr: ErrNotLoggedIn, startErr: ErrOffline})
	a.Start()
	if _, err := a.Login(); !errors.Is(err, ErrOffline) {
		t.Fatalf("Login = %v", err)
	}
	if st := a.Status(); !is(Disconnected, ProblemUnreachable)(st) {
		t.Fatalf("status = %+v", st)
	}
}

func TestLogout(t *testing.T) {
	s := &fakeSession{unmountErr: fmt.Errorf("unmount: %w (1)", mount.ErrBusy)}
	b := &fakeBackend{session: s}
	a, _ := newAgent(t, b)
	a.Start()

	if err := a.Logout(false); !errors.Is(err, ErrBusy) {
		t.Fatalf("Logout with files open = %v", err)
	}
	if st := a.Status(); !is(Mounted, NoProblem)(st) {
		t.Fatalf("a refused logout changed the status: %+v", st)
	}
	if all, _ := b.counts(); all != 0 {
		t.Fatal("a refused logout wiped the vault")
	}

	if err := a.Logout(true); err != nil {
		t.Fatalf("forced Logout = %v", err)
	}
	if st := a.Status(); !is(Disconnected, NoProblem)(st) || st.Drive != "" {
		t.Fatalf("after Logout: %+v", st)
	}
	s.get(func(s *fakeSession) {
		if s.revoked != 1 || s.closed != 1 || s.mounted {
			t.Fatalf("session after Logout: %+v", s)
		}
	})
	if all, _ := b.counts(); all != 1 {
		t.Fatalf("ForgetAll calls = %d", all)
	}
}

func TestLogoutVaultFailure(t *testing.T) {
	b := &fakeBackend{session: &fakeSession{}, forgetErr: errors.New("access denied")}
	a, _ := newAgent(t, b)
	a.Start()
	if err := a.Logout(false); !errors.Is(err, ErrVault) {
		t.Fatalf("Logout = %v", err)
	}
	if st := a.Status(); !is(Error, ProblemVault)(st) {
		t.Fatalf("status = %+v", st)
	}
}

func TestLogoutWhileWaitingLogin(t *testing.T) {
	login := &fakeLogin{result: &fakeSession{}, release: make(chan struct{})}
	a, _ := newAgent(t, &fakeBackend{resumeErr: ErrNotLoggedIn, login: login})
	a.Start()
	if _, err := a.Login(); err != nil {
		t.Fatal(err)
	}
	if err := a.Logout(false); err != nil {
		t.Fatal(err)
	}
	close(login.release)
	time.Sleep(20 * time.Millisecond)
	if st := a.Status(); !is(Disconnected, NoProblem)(st) {
		t.Fatalf("status = %+v", st)
	}
}

func TestKeyCheckPassphraseChanged(t *testing.T) {
	s := &fakeSession{}
	b := &fakeBackend{session: s}
	a, _ := newAgent(t, b)
	a.Start()
	s.set(func(s *fakeSession) { s.checkErr = ErrKeyChanged })
	waitFor(t, a, "locked after the key changed", is(Locked, ProblemKeyChanged))
	if _, id := b.counts(); id == 0 {
		t.Fatal("the identity was not wiped")
	}
	s.get(func(s *fakeSession) {
		if s.mounted || s.closed != 0 {
			t.Fatalf("session = %+v; want unmounted and kept", s)
		}
	})
}

func TestKeyCheckWaitsForOpenFiles(t *testing.T) {
	s := &fakeSession{unmountErr: mount.ErrBusy}
	a, _ := newAgent(t, &fakeBackend{session: s})
	a.Start()
	s.set(func(s *fakeSession) { s.checkErr = ErrKeyChanged })
	waitFor(t, a, "the unmount waiting for files", is(Mounted, ProblemFilesOpen))
	s.get(func(s *fakeSession) {
		for _, force := range s.unmounts {
			if force {
				t.Fatal("an unmount was forced in silence")
			}
		}
	})
	s.set(func(s *fakeSession) { s.unmountErr = nil })
	waitFor(t, a, "locked once the files are closed", is(Locked, ProblemKeyChanged))
}

func TestKeyCheckSessionEnded(t *testing.T) {
	s := &fakeSession{}
	b := &fakeBackend{session: s}
	a, _ := newAgent(t, b)
	a.Start()
	s.set(func(s *fakeSession) { s.checkErr = fmt.Errorf("refresh: %w", ErrSessionEnded) })
	waitFor(t, a, "disconnected after the session ended", is(Disconnected, ProblemSessionEnded))
	if all, _ := b.counts(); all == 0 {
		t.Fatal("the vault was not wiped")
	}
	s.get(func(s *fakeSession) {
		if s.closed != 1 {
			t.Fatalf("session closed %d times", s.closed)
		}
	})
}

func TestKeyCheckOffline(t *testing.T) {
	s := &fakeSession{}
	b := &fakeBackend{session: s}
	a, _ := newAgent(t, b)
	a.Start()
	s.set(func(s *fakeSession) { s.checkErr = ErrOffline })
	st := waitFor(t, a, "offline", is(Offline, ProblemUnreachable))
	if st.Drive != "R:" {
		t.Fatalf("the drive left while offline: %+v", st)
	}
	if all, id := b.counts(); all != 0 || id != 0 {
		t.Fatal("going offline wiped the vault")
	}
	s.set(func(s *fakeSession) { s.checkErr = nil })
	waitFor(t, a, "mounted again", is(Mounted, NoProblem))
}

func TestCloseUnmountsForcedAndKeepsSecrets(t *testing.T) {
	s := &fakeSession{unmountErr: mount.ErrBusy}
	b := &fakeBackend{session: s}
	a := New(b, Options{})
	a.Start()
	if err := a.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	s.get(func(s *fakeSession) {
		if s.mounted || len(s.unmounts) != 1 || !s.unmounts[0] || s.closed != 1 || s.revoked != 0 {
			t.Fatalf("session after Close: %+v", s)
		}
	})
	if all, id := b.counts(); all != 0 || id != 0 {
		t.Fatal("Close wiped the vault")
	}
	if err := a.Logout(true); !errors.Is(err, ErrNotNow) {
		t.Fatalf("Logout after Close = %v", err)
	}
}

func TestLogsCarryNoErrorText(t *testing.T) {
	secret := "dataroom-Confidential-Name"
	s := &fakeSession{mountErr: errors.New("mount of " + secret)}
	a, log := newAgent(t, &fakeBackend{session: s})
	a.Start()
	_ = a.Close(context.Background())
	if strings.Contains(log.String(), secret) {
		t.Fatalf("the log quotes an error text: %s", log.String())
	}
	if !strings.Contains(log.String(), "error") {
		t.Fatalf("log = %q", log.String())
	}
}
