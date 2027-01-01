package agent

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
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
	revokedRaw  int
	askedAgain  int
	revokeErr   error // of RevokeStored
	// asking, when set, is closed by AbandonVault: Resume waits for it, as for
	// a user who does not answer.
	asking chan struct{}
	asked  chan struct{} // closed once Resume waits
}

func (b *fakeBackend) RevokeStored(context.Context) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.revokedRaw++

	return b.revokeErr
}

func (b *fakeBackend) Resume(context.Context) (Session, error) {
	if b.asking != nil {
		close(b.asked)
		<-b.asking

		return nil, errors.New("abandoned")
	}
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

func (b *fakeBackend) AskVaultAgain() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.askedAgain++
}

func (b *fakeBackend) AbandonVault() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.asking == nil {
		return
	}
	select {
	case <-b.asking:
	default:
		close(b.asking)
	}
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
	// late returns the session only once ctx is done: an approval racing
	// a cancellation.
	late bool
}

func (l *fakeLogin) Prompt() LoginPrompt {
	return LoginPrompt{UserCode: "ABCD-EFGH", URL: "https://idp.test/device?user_code=ABCD-EFGH"}
}

func (l *fakeLogin) Wait(ctx context.Context) (Session, error) {
	if l.late {
		<-ctx.Done()

		return l.result, nil
	}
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
	checkErr    error
	unlocked    bool
	forgets     int // calls of ForgetKey
	revoked     int
	revokeErr   error
	closed      int
	checks      int
	prepares    int
	prepareErr  error
	seenPassLen int
	account     string
}

// Account implements AccountSession.
func (s *fakeSession) Account() string {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.account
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

func (s *fakeSession) Prepare(context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.prepares++

	return s.prepareErr
}

func (s *fakeSession) ForgetKey() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.forgets++
	s.unlocked = false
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

	return s.revokeErr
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

	return newAgentWith(t, b, Options{})
}

// newAgentWith is newAgent with opts, whose periods and log are replaced.
func newAgentWith(t *testing.T, b *fakeBackend, opts Options) (*Agent, *strings.Builder) {
	t.Helper()
	var mu sync.Mutex
	var log strings.Builder
	a := New(b, Options{
		OnSessionEnd:  opts.OnSessionEnd,
		CheckInterval: 20 * time.Millisecond,
		RetryInterval: 10 * time.Millisecond,
		TickInterval:  2 * time.Millisecond,
		MinCheckGap:   time.Millisecond,
		Logf: func(format string, args ...any) {
			mu.Lock()
			defer mu.Unlock()
			fmt.Fprintf(&log, format+"\n", args...)
		},
	})
	t.Cleanup(func() { a.Close() })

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

func TestAccountShownWhileLoggedIn(t *testing.T) {
	b := &fakeBackend{session: &fakeSession{account: "alice@example.test"}}
	a, _ := newAgent(t, b)
	a.Start()
	if st := a.Status(); !is(Ready, NoProblem)(st) || st.Account != "alice@example.test" {
		t.Fatalf("status = %+v", st)
	}
	if err := a.Logout(); err != nil {
		t.Fatal(err)
	}
	if st := a.Status(); st.State != Disconnected || st.Account != "" {
		t.Fatalf("after the logout: %+v", st)
	}
}

func TestSetAccountWhenReady(t *testing.T) {
	b := &fakeBackend{session: &fakeSession{}}
	a, _ := newAgent(t, b)
	a.Start()
	if st := a.Status(); !is(Ready, NoProblem)(st) || st.Account != "" {
		t.Fatalf("status = %+v", st)
	}
	a.SetAccount("alice@example.test")
	if st := a.Status(); st.Account != "alice@example.test" {
		t.Fatalf("after SetAccount: %+v", st)
	}
	if err := a.Logout(); err != nil {
		t.Fatal(err)
	}
	a.SetAccount("late@example.test")
	if st := a.Status(); st.Account != "" {
		t.Fatalf("an e-mail shown while logged out: %+v", st)
	}
}

// The key of the login is in another keyring: nothing is wiped, and both a new
// login and a logout lead out.
func TestStartWithAnotherKeyring(t *testing.T) {
	start := func(b *fakeBackend) *Agent {
		b.resumeErr = fmt.Errorf("%w: %w", ErrVault, ErrOtherKeyring)
		a, _ := newAgent(t, b)
		a.Start()
		a.Retry()
		if st := a.Status(); !is(Error, ProblemOtherKeyring)(st) {
			t.Fatalf("status = %+v", st)
		}
		if all, id := b.counts(); all != 0 || id != 0 {
			t.Fatalf("the vault is wiped (%d, %d)", all, id)
		}

		return a
	}
	login := &fakeLogin{result: &fakeSession{}, release: make(chan struct{})}
	b := &fakeBackend{login: login}
	a := start(b)
	if _, err := a.Login(); err != nil {
		t.Fatalf("Login = %v", err)
	}
	close(login.release)
	waitFor(t, a, "the new login", is(Ready, NoProblem))
	if all, _ := b.counts(); all != 0 {
		t.Error("the new login is wiped")
	}

	// The former login cannot be read, so not revoked either.
	b = &fakeBackend{revokeErr: fmt.Errorf("%w: %w", ErrVault, ErrOtherKeyring)}
	a = start(b)
	if err := a.Logout(); err != nil {
		t.Fatalf("Logout = %v", err)
	}
	if all, _ := b.counts(); all != 1 || !is(Disconnected, ProblemRevoke)(a.Status()) {
		t.Errorf("after the logout: %d wipes, %+v", all, a.Status())
	}
	b.startErr = ErrOffline
	if _, err := a.Login(); err == nil || !is(Disconnected, ProblemUnreachable)(a.Status()) {
		t.Errorf("a login after the logout: %v, %+v", err, a.Status())
	}
}

// A login that does not complete leads back to the one that cannot be read, with
// its ways out, and tells why.
func TestLoginFailsWithAnotherKeyring(t *testing.T) {
	unread := fmt.Errorf("%w: %w", ErrVault, ErrOtherKeyring)
	back := func(want Problem) func(Status) bool {
		return func(s Status) bool { return is(Error, ProblemOtherKeyring)(s) && s.LoginProblem == want }
	}
	for name, c := range map[string]struct {
		start, wait error
		cancel      bool
		want        Problem
	}{
		"not started": {start: ErrOffline, want: ProblemUnreachable},
		"expired":     {wait: ErrLoginExpired, want: ProblemLoginExpired},
		"denied":      {wait: ErrLoginDenied, want: ProblemLoginDenied},
		"offline":     {wait: ErrOffline, want: ProblemUnreachable},
		"cancelled":   {cancel: true},
	} {
		t.Run(name, func(t *testing.T) {
			login := &fakeLogin{err: c.wait, release: make(chan struct{})}
			b := &fakeBackend{resumeErr: unread, startErr: c.start, login: login}
			a, _ := newAgent(t, b)
			a.Start()
			if _, err := a.Login(); (err != nil) != (c.start != nil) {
				t.Fatalf("Login = %v", err)
			}
			if c.cancel {
				a.CancelLogin()
			} else {
				close(login.release)
			}
			waitFor(t, a, "the former login", back(c.want))
			a.Retry()
			if st := a.Status(); !back(NoProblem)(st) {
				t.Errorf("after Retry: %+v", st)
			}
			if all, id := b.counts(); all != 0 || id != 0 {
				t.Errorf("the vault is wiped (%d, %d)", all, id)
			}
		})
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
	b.set(func(b *fakeBackend) {
		if b.askedAgain != 0 {
			t.Error("the agent asks the user again by itself")
		}
		b.resumeErr, b.session = nil, &fakeSession{}
	})
	a.Retry()
	if st := a.Status(); !is(Ready, NoProblem)(st) {
		t.Fatalf("after Retry: %+v", st)
	}
	b.set(func(b *fakeBackend) {
		if b.askedAgain != 1 {
			t.Errorf("Retry lets the vault ask %d times, want 1", b.askedAgain)
		}
	})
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
	st = waitFor(t, a, "ready after the login", is(Ready, NoProblem))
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
		{ErrVault, ProblemVault},
		{fmt.Errorf("%w: %w", ErrVault, ErrNoKeyring), ProblemKeyring},
		{fmt.Errorf("%w: %w", ErrVault, ErrOtherKeyring), ProblemOtherKeyring},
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

func TestLogoutRevokeFailure(t *testing.T) {
	offline := fmt.Errorf("revoke: %w", ErrOffline)
	check := func(t *testing.T, a *Agent, b *fakeBackend) {
		t.Helper()
		waitFor(t, a, "logged out, the server not told", is(Disconnected, ProblemRevoke))
		if all, _ := b.counts(); all != 1 {
			t.Fatalf("ForgetAll calls = %d", all)
		}
	}
	t.Run("session", func(t *testing.T) {
		b := &fakeBackend{session: &fakeSession{revokeErr: offline}}
		a, _ := newAgent(t, b)
		a.Start()
		if err := a.Logout(); err != nil {
			t.Fatalf("Logout = %v", err)
		}
		check(t, a, b)
	})
	t.Run("stored login", func(t *testing.T) {
		b := &fakeBackend{resumeErr: fmt.Errorf("%w: CryptUnprotectData", ErrVault), revokeErr: offline}
		a, _ := newAgent(t, b)
		a.Start()
		if err := a.Logout(); err != nil {
			t.Fatalf("Logout = %v", err)
		}
		check(t, a, b)
	})
}

func TestLogoutVaultFailure(t *testing.T) {
	b := &fakeBackend{session: &fakeSession{}, forgetErr: errors.New("access denied")}
	a, _ := newAgent(t, b)
	a.Start()
	if err := a.Logout(); !errors.Is(err, ErrVault) {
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
	if err := a.Logout(); err != nil {
		t.Fatal(err)
	}
	close(login.release)
	time.Sleep(20 * time.Millisecond)
	if st := a.Status(); !is(Disconnected, NoProblem)(st) {
		t.Fatalf("status = %+v", st)
	}
}

func TestLogsCarryNoErrorText(t *testing.T) {
	secret := "dataroom-Confidential-Name"
	s := &fakeSession{prepareErr: errors.New("preparing " + secret)}
	a, log := newAgent(t, &fakeBackend{session: s})
	a.Start()
	a.Close()
	if strings.Contains(log.String(), secret) {
		t.Fatalf("the log quotes an error text: %s", log.String())
	}
	if !strings.Contains(log.String(), "error") {
		t.Fatalf("log = %q", log.String())
	}
}

func TestDroppedLoginIsRevoked(t *testing.T) {
	// The login is approved while being cancelled: its token was stored.
	s := &fakeSession{}
	login := &fakeLogin{result: s, late: true}
	b := &fakeBackend{resumeErr: ErrNotLoggedIn, login: login}
	a, _ := newAgent(t, b)
	a.Start()
	if _, err := a.Login(); err != nil {
		t.Fatal(err)
	}
	a.CancelLogin()
	deadline := time.Now().Add(5 * time.Second)
	for {
		var revoked, closed int
		s.get(func(s *fakeSession) { revoked, closed = s.revoked, s.closed })
		if closed == 1 {
			if all, _ := b.counts(); revoked != 1 || all != 2 {
				t.Fatalf("dropped session: revoked %d, ForgetAll %d", revoked, all)
			}

			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the dropped session was not closed")
		}
		time.Sleep(2 * time.Millisecond)
	}
	if st := a.Status(); !is(Disconnected, NoProblem)(st) {
		t.Fatalf("status = %+v", st)
	}
}

func TestLogoutWithoutSessionRevokesStored(t *testing.T) {
	b := &fakeBackend{resumeErr: fmt.Errorf("%w: CryptUnprotectData", ErrVault)}
	a, _ := newAgent(t, b)
	a.Start()
	if err := a.Logout(); err != nil {
		t.Fatal(err)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.revokedRaw != 1 || b.forgotAll != 1 {
		t.Fatalf("RevokeStored %d, ForgetAll %d", b.revokedRaw, b.forgotAll)
	}
}

// TestSessionFollowsTheLogin: Session is there from the login to the logout,
// for what needs no unlocked key.
func TestSessionFollowsTheLogin(t *testing.T) {
	s := &fakeSession{}
	a, _ := newAgent(t, &fakeBackend{session: s})
	if a.Session() != nil {
		t.Fatal("a session before the start")
	}
	a.Start()
	if a.Session() != Session(s) {
		t.Fatalf("Session() = %v once logged in", a.Session())
	}
	if err := a.Logout(); err != nil {
		t.Fatal(err)
	}
	if a.Session() != nil {
		t.Fatal("a session after the logout")
	}
}

// TestSessionEndIsTold: whoever ends it, the user or the server.
func TestSessionEndIsTold(t *testing.T) {
	for name, end := range map[string]func(*Agent, *fakeSession){
		"logout": func(a *Agent, _ *fakeSession) { _ = a.Logout() },
		"revoked": func(a *Agent, s *fakeSession) {
			s.mu.Lock()
			s.checkErr = ErrSessionEnded
			s.mu.Unlock()
			a.CheckSoon()
		},
	} {
		t.Run(name, func(t *testing.T) {
			var ended atomic.Int32
			s := &fakeSession{}
			a, _ := newAgentWith(t, &fakeBackend{session: s}, Options{
				OnSessionEnd: func() { ended.Add(1) },
			})
			a.Start()
			if ended.Load() != 0 {
				t.Fatal("told at the start")
			}
			end(a, s)
			for deadline := time.Now().Add(5 * time.Second); ended.Load() == 0 && time.Now().Before(deadline); {
				time.Sleep(time.Millisecond)
			}
			if n := ended.Load(); n != 1 || a.Session() != nil {
				t.Fatalf("told %d times", n)
			}
		})
	}
}

// TestCloseWhileTheVaultAsks: the key of the vault may wait for the user, who
// quits instead of answering.
func TestCloseWhileTheVaultAsks(t *testing.T) {
	b := &fakeBackend{asking: make(chan struct{}), asked: make(chan struct{})}
	a, _ := newAgent(t, b)
	go a.Start()
	<-b.asked
	closed := make(chan struct{})
	go func() { // as « Quitter » does
		a.Close()
		close(closed)
	}()
	select {
	case <-closed:
	case <-time.After(5 * time.Second):
		t.Fatal("Close waits for the user")
	}
	if all, id := b.counts(); all != 0 || id != 0 {
		t.Error("the stored login was erased")
	}
}
