package agent

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/retyc/retyc-desktop/internal/mount"
)

// Backend logs in and keeps the secrets of the user.
type Backend interface {
	// Resume returns the session of the stored login: ErrNotLoggedIn when
	// there is none, ErrSessionEnded when the identity provider refuses it
	// for good, ErrVault, ErrOffline, ErrUpgradeRequired.
	Resume(ctx context.Context) (Session, error)
	// StartLogin starts a device login.
	StartLogin(ctx context.Context) (Login, error)
	// ForgetIdentity removes the stored identity.
	ForgetIdentity() error
	// ForgetAll removes the stored identity and login token.
	ForgetAll() error
	// WebURL returns the web application, "" when unknown.
	WebURL(ctx context.Context) string
}

// Login is a device login waiting for its approval in the browser.
type Login interface {
	// Prompt is what the user needs to approve it.
	Prompt() LoginPrompt
	// Wait returns the session once the login is approved:
	// ErrLoginExpired, ErrLoginDenied, the error of ctx.
	Wait(ctx context.Context) (Session, error)
}

// Session is a logged-in user.
type Session interface {
	// Unlock unlocks the user's key: from the vault when passphrase is nil
	// (ErrNeedPassphrase when it holds no identity of the active key),
	// with passphrase otherwise, the identity being stored then.
	// ErrWrongPassphrase, ErrNoActiveKey, ErrSessionEnded, ErrOffline,
	// ErrVault.
	Unlock(ctx context.Context, passphrase []byte) error
	// Mount mounts the drive of the unlocked key and returns its mount
	// point. ErrDriverMissing.
	Mount(ctx context.Context) (string, error)
	// Unmount removes the drive and forgets the unlocked key. Without
	// force it is refused (ErrBusy, nothing changes) while files are open
	// for writing. mount.ErrNotMounted when there is no drive.
	Unmount(ctx context.Context, force bool) error
	// CheckKey compares the active key of the account with the unlocked
	// one (spec § 8.3): ErrKeyChanged, ErrSessionEnded, ErrOffline.
	CheckKey(ctx context.Context) error
	// Revoke ends the login on the identity provider.
	Revoke(ctx context.Context) error
	// Close releases the session, after Unmount.
	Close()
}

// Options tunes an Agent. Zero values take the defaults.
type Options struct {
	// CheckInterval is the period of the key check of spec § 8.3; 5
	// minutes by default.
	CheckInterval time.Duration
	// RetryInterval is the period of the attempts while Offline, and of the
	// unmounts waiting for files to be closed; 30 seconds by default.
	RetryInterval time.Duration
	// Logf receives the transitions, with states and problem codes only.
	// nil discards them.
	Logf func(format string, args ...any)
}

// The bounds of the operations of the agent.
const (
	networkTimeout = time.Minute
	mountTimeout   = 2 * time.Minute
	unmountTimeout = 2 * time.Minute
	revokeTimeout  = 10 * time.Second
)

// Agent is the state machine. Its methods are safe for concurrent use; the
// ones that change the state run one at a time and may block (network,
// scrypt, mount): call them off the interface's thread.
type Agent struct {
	backend Backend
	opts    Options
	ctx     context.Context
	cancel  context.CancelFunc
	wake    chan struct{}
	wg      sync.WaitGroup

	// ops serializes the operations; it guards session and closed.
	ops     sync.Mutex
	session Session
	closed  bool

	mu        sync.Mutex
	status    Status
	pending   *eviction
	loginSeq  int
	loginStop context.CancelFunc
	listeners []func(Status)
	// notifyMu keeps the listeners called in the order of the changes.
	notifyMu sync.Mutex
}

// eviction is an unmount refused because files are open, tried again until
// it succeeds.
type eviction struct {
	target  State
	problem Problem
}

// New returns an Agent, Disconnected until Start.
func New(b Backend, opts Options) *Agent {
	if opts.CheckInterval <= 0 {
		opts.CheckInterval = 5 * time.Minute
	}
	if opts.RetryInterval <= 0 {
		opts.RetryInterval = 30 * time.Second
	}
	if opts.Logf == nil {
		opts.Logf = func(string, ...any) {}
	}
	ctx, cancel := context.WithCancel(context.Background())

	return &Agent{
		backend: b, opts: opts, ctx: ctx, cancel: cancel,
		wake:   make(chan struct{}, 1),
		status: Status{State: Disconnected, Activity: Starting},
	}
}

// Subscribe calls fn with every new status, in order. fn must return
// quickly and must not call the methods of the Agent that change its state.
func (a *Agent) Subscribe(fn func(Status)) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.listeners = append(a.listeners, fn)
}

// Status returns the current status.
func (a *Agent) Status() Status {
	a.mu.Lock()
	defer a.mu.Unlock()

	return a.statusLocked()
}

func (a *Agent) statusLocked() Status {
	st := a.status
	if st.Login != nil {
		p := *st.Login
		st.Login = &p
	}

	return st
}

// update changes the status with fn and tells the listeners.
func (a *Agent) update(fn func(*Status)) {
	a.mu.Lock()
	before := a.status
	fn(&a.status)
	if a.status.Activity != WaitingLogin {
		a.status.Login = nil
	}
	if a.status.Problem != ProblemNoKey {
		a.status.WebURL = ""
	}
	st := a.statusLocked()
	listeners := append([]func(Status){}, a.listeners...)
	a.notifyMu.Lock()
	a.mu.Unlock()
	defer a.notifyMu.Unlock()
	if before.State != st.State || before.Problem != st.Problem {
		a.opts.Logf("agent: %s -> %s (problem %q)", before.State, st.State, st.Problem)
	}
	for _, l := range listeners {
		l(st)
	}
}

// set moves to state with problem, idle.
func (a *Agent) set(state State, problem Problem) {
	a.update(func(s *Status) {
		s.State, s.Activity, s.Problem = state, Idle, problem
		if state != Mounted && state != Offline {
			s.Drive = ""
		}
	})
}

func (a *Agent) activity(act Activity) {
	a.update(func(s *Status) { s.Activity = act })
}

// Start reads the stored session and, when it is there, unlocks the key
// from the vault and mounts, without asking anything. It returns once the
// agent has settled (Mounted, Locked, Disconnected, Offline or Error) and
// starts the periodic checks.
func (a *Agent) Start() {
	a.wg.Add(1)
	go a.loop()
	a.ops.Lock()
	defer a.ops.Unlock()
	if !a.closed {
		a.resume()
	}
}

// Retry tries again what failed: the stored session, the unlock from the
// vault, the key check.
func (a *Agent) Retry() {
	a.ops.Lock()
	defer a.ops.Unlock()
	if a.closed || a.Status().Activity == WaitingLogin {
		return
	}
	switch {
	case a.session == nil:
		a.resume()
	case a.Status().Drive == "":
		_ = a.unlockAndMount(nil)
	default:
		a.checkKey()
	}
}

// Login starts a device login and returns what the user needs to approve
// it; the agent then waits for the approval (WaitingLogin) and goes on to
// unlock. A login already waiting is returned as it is.
func (a *Agent) Login() (LoginPrompt, error) {
	a.ops.Lock()
	defer a.ops.Unlock()
	if st := a.Status(); st.Activity == WaitingLogin && st.Login != nil {
		return *st.Login, nil
	}
	if a.closed || a.session != nil {
		return LoginPrompt{}, ErrNotNow
	}
	a.activity(Starting)
	ctx, stop := context.WithCancel(a.ctx)
	sctx, cancel := context.WithTimeout(ctx, networkTimeout)
	l, err := a.backend.StartLogin(sctx)
	cancel()
	if err != nil {
		stop()
		problem := ProblemLoginFailed
		if errors.Is(err, ErrOffline) {
			problem = ProblemUnreachable
		}
		a.opts.Logf("agent: login could not start: %s", errClass(err))
		a.set(Disconnected, problem)

		return LoginPrompt{}, err
	}
	prompt := l.Prompt()
	a.mu.Lock()
	a.loginSeq++
	seq := a.loginSeq
	a.loginStop = stop
	a.mu.Unlock()
	a.update(func(s *Status) {
		s.State, s.Activity, s.Problem, s.Login = Disconnected, WaitingLogin, NoProblem, &prompt
	})
	a.wg.Add(1)
	go a.waitLogin(ctx, stop, seq, l)

	return prompt, nil
}

// CancelLogin abandons the login waiting for its approval.
func (a *Agent) CancelLogin() {
	a.mu.Lock()
	stop := a.loginStop
	a.mu.Unlock()
	if stop != nil {
		stop()
	}
}

func (a *Agent) waitLogin(ctx context.Context, stop context.CancelFunc, seq int, l Login) {
	defer a.wg.Done()
	defer stop()
	s, err := l.Wait(ctx)

	a.ops.Lock()
	defer a.ops.Unlock()
	a.mu.Lock()
	current := a.loginSeq == seq && a.loginStop != nil
	if current {
		a.loginStop = nil
	}
	a.mu.Unlock()
	if !current || a.closed || ctx.Err() != nil {
		// Superseded, or cancelled (CancelLogin, Logout, Close): a session
		// approved meanwhile is dropped.
		if s != nil {
			s.Close()
		}
		if current && !a.closed {
			a.set(Disconnected, NoProblem)
		}

		return
	}
	if err != nil {
		problem := ProblemLoginFailed
		switch {
		case errors.Is(err, ErrLoginExpired):
			problem = ProblemLoginExpired
		case errors.Is(err, ErrLoginDenied):
			problem = ProblemLoginDenied
		case errors.Is(err, ErrOffline):
			problem = ProblemUnreachable
		default:
			a.opts.Logf("agent: login failed: %s", errClass(err))
		}
		a.set(Disconnected, problem)

		return
	}
	a.session = s
	_ = a.unlockAndMount(nil)
}

// Unlock unlocks the key with the passphrase, which it wipes, and mounts.
// ErrWrongPassphrase leaves the agent Locked.
func (a *Agent) Unlock(passphrase []byte) error {
	defer clear(passphrase)
	a.ops.Lock()
	defer a.ops.Unlock()
	if a.closed || a.session == nil || a.Status().State != Locked {
		return ErrNotNow
	}
	if len(passphrase) == 0 {
		a.set(Locked, ProblemWrongPassphrase)

		return ErrWrongPassphrase
	}

	return a.unlockAndMount(passphrase)
}

// Logout unmounts, ends the login on the identity provider and wipes the
// identity and the token (spec § 8.3). Without force, files open for
// writing refuse it (ErrBusy) and nothing changes. When the vault cannot be
// wiped the agent is in Error (ProblemVault) and the error is returned.
func (a *Agent) Logout(force bool) error {
	a.CancelLogin()
	a.ops.Lock()
	defer a.ops.Unlock()
	if a.closed {
		return ErrNotNow
	}
	if s := a.session; s != nil {
		if a.Status().Drive != "" {
			a.activity(Unmounting)
			ctx, cancel := context.WithTimeout(a.ctx, unmountTimeout)
			err := s.Unmount(ctx, force)
			cancel()
			if errors.Is(err, ErrBusy) {
				a.activity(Idle)

				return err
			}
			if err != nil && !errors.Is(err, mount.ErrNotMounted) {
				a.opts.Logf("agent: unmount at logout: %s", errClass(err))
			}
		}
		ctx, cancel := context.WithTimeout(a.ctx, revokeTimeout)
		if err := s.Revoke(ctx); err != nil {
			a.opts.Logf("agent: revoke at logout: %s", errClass(err))
		}
		cancel()
		s.Close()
		a.session = nil
	}
	a.mu.Lock()
	a.pending = nil
	a.mu.Unlock()
	if err := a.backend.ForgetAll(); err != nil {
		a.opts.Logf("agent: wiping the vault: %s", errClass(err))
		a.set(Error, ProblemVault)

		return errors.Join(ErrVault, err)
	}
	a.set(Disconnected, NoProblem)

	return nil
}

// Close stops the agent: the drive is unmounted, the files still open being
// sent within ctx. Nothing is wiped: the next start resumes the session.
func (a *Agent) Close(ctx context.Context) error {
	a.cancel()
	a.ops.Lock()
	var err error
	if !a.closed {
		a.closed = true
		if s := a.session; s != nil {
			if a.Status().Drive != "" {
				a.activity(Unmounting)
				err = s.Unmount(ctx, true)
				if errors.Is(err, mount.ErrNotMounted) {
					err = nil
				}
			}
			s.Close()
			a.session = nil
		}
	}
	a.ops.Unlock()
	a.wg.Wait()

	return err
}

// resume reads the stored session and goes on to unlock. ops is held.
func (a *Agent) resume() {
	a.activity(Starting)
	ctx, cancel := context.WithTimeout(a.ctx, networkTimeout)
	s, err := a.backend.Resume(ctx)
	cancel()
	switch {
	case err == nil:
		a.session = s
		_ = a.unlockAndMount(nil)
	case errors.Is(err, ErrNotLoggedIn):
		// Not "logged out by the vault failing": that is ErrVault.
		if ferr := a.backend.ForgetAll(); ferr != nil {
			a.opts.Logf("agent: wiping the vault: %s", errClass(ferr))
		}
		a.set(Disconnected, NoProblem)
	case errors.Is(err, ErrSessionEnded):
		a.endSession()
	default:
		a.fail(err, ProblemInternal)
	}
}

// unlockAndMount unlocks the key, from the vault when passphrase is nil, and
// mounts. ops is held.
func (a *Agent) unlockAndMount(passphrase []byte) error {
	a.activity(Unlocking)
	ctx, cancel := context.WithTimeout(a.ctx, networkTimeout)
	err := a.session.Unlock(ctx, passphrase)
	cancel()
	switch {
	case err == nil:
	case errors.Is(err, ErrNeedPassphrase):
		a.set(Locked, NoProblem)

		return err
	case errors.Is(err, ErrWrongPassphrase):
		a.set(Locked, ProblemWrongPassphrase)

		return err
	case errors.Is(err, ErrSessionEnded), errors.Is(err, ErrNotLoggedIn):
		a.endSession()

		return err
	case errors.Is(err, ErrOffline) && passphrase != nil:
		a.set(Locked, ProblemUnreachable)

		return err
	default:
		a.fail(err, ProblemInternal)

		return err
	}

	a.activity(Mounting)
	ctx, cancel = context.WithTimeout(a.ctx, mountTimeout)
	drive, err := a.session.Mount(ctx)
	cancel()
	if err != nil {
		a.fail(err, ProblemMount)

		return err
	}
	a.update(func(s *Status) {
		s.State, s.Activity, s.Problem, s.Drive = Mounted, Idle, NoProblem, drive
	})
	a.poke()

	return nil
}

// checkKey runs the key check of spec § 8.3. ops is held.
func (a *Agent) checkKey() {
	ctx, cancel := context.WithTimeout(a.ctx, networkTimeout)
	err := a.session.CheckKey(ctx)
	cancel()
	switch {
	case err == nil:
		if st := a.Status(); st.State == Offline {
			a.set(Mounted, NoProblem)
		}
	case errors.Is(err, ErrOffline):
		a.set(Offline, ProblemUnreachable)
	case errors.Is(err, ErrKeyChanged), errors.Is(err, ErrNoActiveKey):
		if ferr := a.backend.ForgetIdentity(); ferr != nil {
			a.opts.Logf("agent: wiping the identity: %s", errClass(ferr))
		}
		a.evict(Locked, ProblemKeyChanged)
	case errors.Is(err, ErrSessionEnded), errors.Is(err, ErrNotLoggedIn):
		if ferr := a.backend.ForgetAll(); ferr != nil {
			a.opts.Logf("agent: wiping the vault: %s", errClass(ferr))
		}
		a.evict(Disconnected, ProblemSessionEnded)
	default:
		a.opts.Logf("agent: key check: %s", errClass(err))
	}
}

// evict unmounts and moves to target. While files are open for writing the
// drive stays, with ProblemFilesOpen, and the unmount is tried again (never
// forced in silence, spec § 8.4). ops is held.
func (a *Agent) evict(target State, problem Problem) {
	a.activity(Unmounting)
	ctx, cancel := context.WithTimeout(a.ctx, unmountTimeout)
	err := a.session.Unmount(ctx, false)
	cancel()
	if errors.Is(err, ErrBusy) {
		a.mu.Lock()
		a.pending = &eviction{target: target, problem: problem}
		a.mu.Unlock()
		a.update(func(s *Status) { s.Activity, s.Problem = Idle, ProblemFilesOpen })
		a.poke()

		return
	}
	if err != nil && !errors.Is(err, mount.ErrNotMounted) {
		a.opts.Logf("agent: unmount: %s", errClass(err))
	}
	a.mu.Lock()
	a.pending = nil
	a.mu.Unlock()
	if target == Disconnected {
		a.session.Close()
		a.session = nil
	}
	a.set(target, problem)
}

// endSession forgets a session the identity provider refused for good.
// ops is held; there is no drive.
func (a *Agent) endSession() {
	if a.session != nil {
		a.session.Close()
		a.session = nil
	}
	if err := a.backend.ForgetAll(); err != nil {
		a.opts.Logf("agent: wiping the vault: %s", errClass(err))
	}
	a.set(Disconnected, ProblemSessionEnded)
}

// fail moves to the state err calls for; otherwise to Error with fallback.
func (a *Agent) fail(err error, fallback Problem) {
	state, problem := Error, fallback
	switch {
	case errors.Is(err, ErrVault):
		problem = ProblemVault
	case errors.Is(err, ErrOffline):
		state, problem = Offline, ProblemUnreachable
	case errors.Is(err, ErrUpgradeRequired):
		problem = ProblemUpgrade
	case errors.Is(err, ErrNoActiveKey):
		problem = ProblemNoKey
	case errors.Is(err, ErrDriverMissing):
		problem = ProblemDriver
	}
	if problem == fallback {
		a.opts.Logf("agent: %s", errClass(err))
	}
	webURL := ""
	if problem == ProblemNoKey {
		ctx, cancel := context.WithTimeout(a.ctx, networkTimeout)
		webURL = a.backend.WebURL(ctx)
		cancel()
	}
	a.update(func(s *Status) {
		s.State, s.Activity, s.Problem, s.WebURL = state, Idle, problem, webURL
		if state != Offline {
			s.Drive = ""
		}
	})
	if state == Offline {
		a.poke()
	}
}

// loop runs the periodic work: the key check while Mounted, the attempts
// while Offline, the unmounts waiting for files to be closed.
func (a *Agent) loop() {
	defer a.wg.Done()
	t := time.NewTimer(a.nextDelay())
	defer t.Stop()
	for {
		select {
		case <-a.ctx.Done():
			return
		case <-a.wake:
		case <-t.C:
			a.tick()
		}
		t.Reset(a.nextDelay())
	}
}

// poke makes the loop compute its next delay again.
func (a *Agent) poke() {
	select {
	case a.wake <- struct{}{}:
	default:
	}
}

func (a *Agent) nextDelay() time.Duration {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.pending != nil || a.status.State == Offline {
		return a.opts.RetryInterval
	}

	return a.opts.CheckInterval
}

func (a *Agent) tick() {
	a.ops.Lock()
	defer a.ops.Unlock()
	if a.closed {
		return
	}
	a.mu.Lock()
	pending := a.pending
	a.mu.Unlock()
	if pending != nil {
		a.evict(pending.target, pending.problem)

		return
	}
	st := a.Status()
	switch {
	case st.Activity != Idle:
	case st.State == Mounted:
		a.checkKey()
	case st.State == Offline && a.session == nil:
		a.resume()
	case st.State == Offline && st.Drive == "":
		_ = a.unlockAndMount(nil)
	case st.State == Offline:
		a.checkKey()
	}
}

// errClass names the class of err for the logs: the sentinel it wraps, never
// its text, which may quote what a server answered.
func errClass(err error) string {
	for _, c := range []struct {
		err  error
		name string
	}{
		{ErrVault, "vault"},
		{ErrOffline, "offline"},
		{ErrSessionEnded, "session-ended"},
		{ErrNotLoggedIn, "not-logged-in"},
		{ErrUpgradeRequired, "upgrade-required"},
		{ErrNoActiveKey, "no-active-key"},
		{ErrKeyChanged, "key-changed"},
		{ErrDriverMissing, "driver-missing"},
		{ErrBusy, "busy"},
		{context.DeadlineExceeded, "timeout"},
		{context.Canceled, "canceled"},
	} {
		if errors.Is(err, c.err) {
			return c.name
		}
	}
	root := err
	for next := errors.Unwrap(root); next != nil; next = errors.Unwrap(root) {
		root = next
	}

	return fmt.Sprintf("other error (%T)", root)
}
