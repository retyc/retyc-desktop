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
	// RevokeStored ends on the identity provider the login stored in the
	// vault, if any, without a session (a logout from an Error state).
	RevokeStored(ctx context.Context) error
	// ForgetIdentity removes the stored identity.
	ForgetIdentity() error
	// ForgetAll removes the stored identity and login token.
	ForgetAll() error
	// AskVaultAgain forgets that the user refused the key of the vault: they
	// ask for something that needs it.
	AskVaultAgain()
	// AbandonVault ends the waits for the user to allow the key of the vault:
	// the agent is stopping.
	AbandonVault()
	// WebURL returns the web application, "" when unknown.
	WebURL(ctx context.Context) string
}

// Login is a device login waiting for its approval in the browser.
type Login interface {
	// Prompt is what the user needs to approve it.
	Prompt() LoginPrompt
	// Wait returns the session once the login is approved:
	// ErrLoginExpired, ErrLoginDenied, the error of ctx. A login approved
	// after ctx ended is revoked, not stored.
	Wait(ctx context.Context) (Session, error)
}

// Session is a logged-in user.
type Session interface {
	// Unlock unlocks the user's key: from the vault when passphrase is nil
	// (ErrNeedPassphrase when it holds no identity of the active key),
	// with passphrase otherwise, the identity being stored then.
	// ErrWrongPassphrase, ErrNoActiveKey, ErrSessionEnded, ErrForbidden,
	// ErrOffline, ErrVault.
	Unlock(ctx context.Context, passphrase []byte) error
	// Prepare readies the session for a use without the drive, which needs
	// no unlocked key: it checks that the account has an active key, and
	// remembers which one the vault holds the identity of, if any, for
	// CheckKey. An identity of another key is wiped; none is not an error.
	// ErrNoActiveKey, ErrSessionEnded, ErrForbidden, ErrOffline, ErrVault.
	Prepare(ctx context.Context) error
	// Mount mounts the drive of the unlocked key and returns its mount
	// point. ErrDriverMissing.
	Mount(ctx context.Context) (string, error)
	// Unmount removes the drive and forgets the unlocked key. Without
	// force it is refused (ErrBusy, nothing changes) while files are open
	// for writing. mount.ErrNotMounted when there is no drive;
	// ErrUnmountFailed when the drive may still be there (the session
	// keeps it, and Unmount may be called again).
	Unmount(ctx context.Context, force bool) error
	// Mounted reports whether the drive is still served: false once the
	// mount ended without Unmount (the volume removed from outside).
	Mounted() bool
	// LocalFiles returns how many local files (mount.local_files) hold
	// something an unmount would lose.
	LocalFiles() int
	// CheckKey compares the active key of the account with the unlocked
	// one (spec § 8.3): ErrKeyChanged, ErrNoActiveKey, ErrSessionEnded,
	// ErrForbidden, ErrOffline.
	CheckKey(ctx context.Context) error
	// Revoke ends the login on the identity provider.
	Revoke(ctx context.Context) error
	// Close releases the session, after Unmount.
	Close()
}

// AccountSession is a Session that knows the e-mail of its account, which
// the interface shows. Optional: a Session without it shows none.
type AccountSession interface {
	// Account returns the e-mail of the account, "" when unknown. It does
	// not block (known some time after Unlock or Prepare succeeded).
	Account() string
}

// Options tunes an Agent. Zero values take the defaults.
type Options struct {
	// NoMount runs the agent without the drive: once logged in it is Ready,
	// never Locked nor Mounted, and the passphrase is not asked.
	NoMount bool
	// CheckInterval is the period of the key check of spec § 8.3; 5
	// minutes by default.
	CheckInterval time.Duration
	// RetryInterval is the period of the attempts while Offline, and of the
	// unmounts waiting for files to be closed; 30 seconds by default.
	RetryInterval time.Duration
	// WatchInterval is how often the mount is watched for an end it did
	// not ask for; 5 seconds by default.
	WatchInterval time.Duration
	// MinCheckGap is the least time between two key checks asked by
	// CheckSoon; a minute by default.
	MinCheckGap time.Duration
	// OnSessionEnd is called each time a session is dropped, whoever ends it:
	// what belongs to its account must go. It must not call the agent, but for
	// Status and Session.
	OnSessionEnd func()
	// Logf receives the transitions, with states and problem codes only.
	// nil discards them.
	Logf func(format string, args ...any)
}

// The bounds of the operations of the agent. An unmount is bounded by the
// session (mount.drain_timeout).
const (
	networkTimeout = time.Minute
	mountTimeout   = 2 * time.Minute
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

	// ops serializes the operations; it guards the fields up to mu.
	ops     sync.Mutex
	session Session
	closed  bool
	// otherKeyring is set while the vault holds a login that the keyring of this
	// session does not open.
	otherKeyring bool
	// lastCheck and lastTry are when the key was last checked and when an
	// attempt (offline, unmount waiting) was last made.
	lastCheck, lastTry time.Time

	mu     sync.Mutex
	status Status
	// live is session, for Session, which must not wait for an operation.
	live      Session
	pending   *eviction
	checkSoon bool
	loginSeq  int
	loginStop context.CancelFunc
	listeners []func(Status)
	// notifyMu keeps the listeners called in the order of the changes.
	notifyMu sync.Mutex
}

// eviction is an unmount that did not happen (files open, WinFsp not
// stopping), tried again until it succeeds; then the agent moves to target
// with problem, or mounts again (remount).
type eviction struct {
	target  State
	problem Problem
	remount bool
	// logout finishes a logout once unmounted.
	logout bool
}

// New returns an Agent, Disconnected until Start.
func New(b Backend, opts Options) *Agent {
	if opts.CheckInterval <= 0 {
		opts.CheckInterval = 5 * time.Minute
	}
	if opts.RetryInterval <= 0 {
		opts.RetryInterval = 30 * time.Second
	}
	if opts.WatchInterval <= 0 {
		opts.WatchInterval = 5 * time.Second
	}
	if opts.MinCheckGap <= 0 {
		opts.MinCheckGap = time.Minute
	}
	if opts.Logf == nil {
		opts.Logf = func(string, ...any) {}
	}
	ctx, cancel := context.WithCancel(context.Background())

	return &Agent{
		backend: b, opts: opts, ctx: ctx, cancel: cancel,
		wake:   make(chan struct{}, 1),
		status: Status{State: Disconnected, Activity: Starting, NoMount: opts.NoMount},
	}
}

// Subscribe calls fn with every new status, in order. fn must return
// quickly and must not call the methods of the Agent that change its state.
func (a *Agent) Subscribe(fn func(Status)) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.listeners = append(a.listeners, fn)
}

// Session returns the session, nil while logged out. It does not block. The
// session may end at any time: its requests then fail.
func (a *Agent) Session() Session {
	a.mu.Lock()
	defer a.mu.Unlock()

	return a.live
}

// setSession changes the session. ops is held.
func (a *Agent) setSession(s Session) {
	ended := a.session != nil && a.session != s
	a.session = s
	a.otherKeyring = a.otherKeyring && s == nil // replaced by the one of s
	a.mu.Lock()
	a.live = s
	a.mu.Unlock()
	if ended && a.opts.OnSessionEnd != nil {
		a.opts.OnSessionEnd()
	}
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
	if a.status.Problem != ProblemOtherKeyring {
		a.status.LoginProblem = NoProblem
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

// set moves to state with problem, idle, the drive gone unless the state
// keeps it (Mounted, Offline).
func (a *Agent) set(state State, problem Problem) {
	a.update(func(s *Status) {
		s.State, s.Activity, s.Problem = state, Idle, problem
		if state != Mounted && state != Offline {
			s.Drive = ""
		}
		if state == Disconnected {
			s.Account = ""
		}
	})
}

// setKeepDrive moves to state with problem, idle, the drive kept: it is
// still there.
func (a *Agent) setKeepDrive(state State, problem Problem) {
	a.update(func(s *Status) { s.State, s.Activity, s.Problem = state, Idle, problem })
}

func (a *Agent) activity(act Activity) {
	a.update(func(s *Status) { s.Activity = act })
}

// Start reads the stored session and, when it is there, unlocks the key
// from the vault and mounts, without asking anything. It returns once the
// agent has settled (Mounted, or Ready without the drive, Locked,
// Disconnected, Offline or Error) and starts the periodic work.
func (a *Agent) Start() {
	a.wg.Add(1)
	go a.loop()
	a.ops.Lock()
	defer a.ops.Unlock()
	if !a.closed {
		a.resume()
	}
}

// Retry tries again what failed: an unmount, the stored session, the
// unlock from the vault, the key check.
func (a *Agent) Retry() {
	a.ops.Lock()
	defer a.ops.Unlock()
	if a.closed || a.Status().Activity == WaitingLogin {
		return
	}
	a.mu.Lock()
	pending := a.pending
	a.mu.Unlock()
	a.backend.AskVaultAgain()
	switch {
	case pending != nil:
		a.evict(*pending)
	case a.session == nil:
		a.resume()
	case a.Status().Drive == "":
		a.settle()
	default:
		a.checkKey()
	}
}

// CheckSoon asks for a key check now (the mount met an authentication or
// decryption error), at most once per MinCheckGap.
func (a *Agent) CheckSoon() {
	a.mu.Lock()
	a.checkSoon = true
	a.mu.Unlock()
	a.poke()
}

// WebApp returns the address of the web application, "" when unknown (the
// API cannot be reached, or does not say).
func (a *Agent) WebApp(ctx context.Context) string {
	return a.backend.WebURL(ctx)
}

// SetAccount shows the e-mail of the account once it is known, when the
// agent is already Mounted or Ready (the session fetches it in the
// background).
func (a *Agent) SetAccount(email string) {
	a.update(func(s *Status) {
		if s.State.settled() && s.Account == "" {
			s.Account = email
		}
	})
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
	a.backend.AskVaultAgain()
	ctx, stop := context.WithCancel(a.ctx)
	sctx, cancel := context.WithTimeout(ctx, networkTimeout)
	l, err := a.backend.StartLogin(sctx)
	cancel()
	if err != nil {
		stop()
		problem := ProblemLoginFailed
		switch {
		case errors.Is(err, ErrOffline):
			problem = ProblemUnreachable
		case errors.Is(err, ErrUpgradeRequired):
			problem = ProblemUpgrade
		case errors.Is(err, ErrVault):
			problem = vaultProblem(err)
		}
		a.opts.Logf("agent: login could not start: %s", errClass(err))
		a.notLoggedIn(problem)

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
		a.dropLogin(s, current)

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
		case errors.Is(err, ErrVault):
			problem = vaultProblem(err)
		default:
			a.opts.Logf("agent: login failed: %s", errClass(err))
		}
		a.notLoggedIn(problem)

		return
	}
	a.setSession(s)
	a.settle()
}

// notLoggedIn ends a login that did not complete, problem telling why: back to
// Disconnected, or to the former login when the vault still holds one that
// cannot be read. ops is held.
func (a *Agent) notLoggedIn(problem Problem) {
	if !a.otherKeyring {
		a.set(Disconnected, problem)

		return
	}
	a.update(func(s *Status) {
		s.State, s.Activity, s.Problem, s.LoginProblem = Error, Idle, ProblemOtherKeyring, problem
	})
}

// dropLogin drops the session of a login that was cancelled (CancelLogin,
// Logout, Close) or superseded. A session approved meanwhile stored its
// token: unless the agent is closing (the token then serves the next
// start), the login is revoked and the vault wiped, when no other session
// or login took its place. ops is held.
func (a *Agent) dropLogin(s Session, current bool) {
	if s != nil {
		a.otherKeyring = false // its token took the place of the former one
		a.mu.Lock()
		waiting := a.loginStop != nil
		a.mu.Unlock()
		if !a.closed && a.session == nil && !waiting {
			ctx, cancel := context.WithTimeout(a.ctx, revokeTimeout)
			if err := s.Revoke(ctx); err != nil {
				a.opts.Logf("agent: revoke of a dropped login: %s", errClass(err))
			}
			cancel()
			if err := a.backend.ForgetAll(); err != nil {
				a.opts.Logf("agent: wiping the vault: %s", errClass(err))
			}
		}
		s.Close()
	}
	if current && !a.closed {
		a.notLoggedIn(NoProblem)
	}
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

// UnlockKey unlocks the key for a use other than the drive, without changing
// the state: from the vault when passphrase is nil (ErrNeedPassphrase when it
// has to be asked), with passphrase otherwise, which it wipes. The errors are
// those of Session.Unlock, and ErrNotNow.
//
// With the drive, the key is the one of the drive: once mounted it is only
// checked (ErrKeyChanged), and while Locked a passphrase unlocks and mounts, as
// Unlock does.
func (a *Agent) UnlockKey(passphrase []byte) error {
	defer clear(passphrase)
	a.ops.Lock()
	defer a.ops.Unlock()
	if a.closed || a.session == nil {
		return ErrNotNow
	}
	if passphrase != nil && len(passphrase) == 0 {
		return ErrWrongPassphrase
	}
	if passphrase != nil {
		a.backend.AskVaultAgain() // the vault is to keep the key
	}
	ctx, cancel := context.WithTimeout(a.ctx, networkTimeout)
	defer cancel()
	st := a.Status()
	switch {
	case a.opts.NoMount:
		return a.session.Unlock(ctx, passphrase)
	case st.Drive != "":
		return a.session.CheckKey(ctx)
	case st.State == Locked && passphrase == nil:
		return ErrNeedPassphrase
	case st.State == Locked:
		return a.unlockAndMount(passphrase)
	}

	return ErrNotNow
}

// unmountNow unmounts for a user's request (logout, quit, remount): ErrBusy
// changes nothing; ErrUnmountFailed puts the agent in Error with the drive
// kept. ops is held.
func (a *Agent) unmountNow(force bool) error {
	if a.session == nil || a.Status().Drive == "" {
		return nil
	}
	if !force && a.session.LocalFiles() > 0 {
		// Never sent, they go with the drive: the user decides.
		return ErrLocalFiles
	}
	a.activity(Unmounting)
	err := a.session.Unmount(a.ctx, force)
	switch {
	case err == nil, errors.Is(err, mount.ErrNotMounted):
		a.update(func(s *Status) { s.Drive = "" })

		return nil
	case errors.Is(err, ErrBusy):
		a.activity(Idle)

		return err
	}
	a.opts.Logf("agent: unmount: %s", errClass(err))
	a.setKeepDrive(Error, ProblemUnmount)

	return fmt.Errorf("%w: %w", ErrUnmountFailed, err)
}

// BusySession is a Session that tells how many files are open for writing on
// its drive.
type BusySession interface {
	Busy() int
}

// CheckUnmount returns what would refuse a Logout or a Stop now, ErrBusy or
// ErrLocalFiles, and changes nothing: a caller asks before what it cannot undo.
func (a *Agent) CheckUnmount(force bool) error {
	if force || a.opts.NoMount {
		return nil // without waiting for ops, which a question to the user may hold
	}
	a.ops.Lock()
	defer a.ops.Unlock()
	if a.session == nil || a.Status().Drive == "" {
		return nil
	}
	if a.session.LocalFiles() > 0 {
		return ErrLocalFiles
	}
	if s, ok := a.session.(BusySession); ok && s.Busy() > 0 {
		return ErrBusy
	}

	return nil
}

// Logout unmounts, ends the login on the identity provider and wipes the
// identity and the token (spec § 8.3). Without force, files open for
// writing refuse it (ErrBusy) and nothing changes. A drive that does not
// unmount (ErrUnmountFailed) stops it, nothing wiped: the drive would go
// on serving files of a session that no longer exists. When the vault
// cannot be wiped the agent is in Error (ProblemVault) and the error is
// returned.
func (a *Agent) Logout(force bool) error {
	a.CancelLogin()
	a.ops.Lock()
	defer a.ops.Unlock()
	if a.closed {
		return ErrNotNow
	}
	if err := a.unmountNow(force); err != nil {
		if errors.Is(err, ErrUnmountFailed) {
			a.mu.Lock()
			a.pending = &eviction{logout: true}
			a.mu.Unlock()
		}

		return err
	}

	return a.finishLogout()
}

// finishLogout ends a logout once the drive is gone. ops is held.
func (a *Agent) finishLogout() error {
	ctx, cancel := context.WithTimeout(a.ctx, revokeTimeout)
	defer cancel()
	var revokeErr error
	if s := a.session; s != nil {
		revokeErr = s.Revoke(ctx)
		s.Close()
		a.setSession(nil)
	} else {
		revokeErr = a.backend.RevokeStored(ctx)
	}
	problem := NoProblem
	if revokeErr != nil {
		// The logout goes on: nothing of the login stays on this machine.
		a.opts.Logf("agent: revoke at logout: %s", errClass(revokeErr))
		problem = ProblemRevoke
	}
	a.mu.Lock()
	a.pending = nil
	a.mu.Unlock()
	if err := a.backend.ForgetAll(); err != nil {
		a.opts.Logf("agent: wiping the vault: %s", errClass(err))
		a.set(Error, vaultProblem(err))

		return errors.Join(ErrVault, err)
	}
	a.otherKeyring = false
	a.set(Disconnected, problem)

	return nil
}

// Remount unmounts and mounts again, for settings that apply at the next
// mount. Without force, files open for writing (ErrBusy) or local files
// (ErrLocalFiles) refuse it. Offline it is refused (ErrOffline): the drive
// could not come back.
func (a *Agent) Remount(force bool) error {
	a.ops.Lock()
	defer a.ops.Unlock()
	st := a.Status()
	if a.closed || a.session == nil || st.Drive == "" {
		return ErrNotNow
	}
	if st.State == Offline {
		return ErrOffline
	}
	if err := a.unmountNow(force); err != nil {
		if errors.Is(err, ErrUnmountFailed) {
			a.mu.Lock()
			a.pending = &eviction{remount: true}
			a.mu.Unlock()
		}

		return err
	}
	a.mu.Lock()
	a.pending = nil
	a.mu.Unlock()

	return a.unlockAndMount(nil)
}

// Stop ends the agent for the user quitting it: the drive is unmounted,
// refused while files are open for writing or local files hold something,
// unless force (ErrBusy, ErrLocalFiles: nothing changes, the agent runs on). Nothing is wiped: the next start resumes
// the session.
func (a *Agent) Stop(force bool) error {
	if a.opts.NoMount { // nothing refuses the stop: the vault is of no use any more
		a.backend.AbandonVault() // its question to the user may hold ops
	}
	a.ops.Lock()
	if a.closed {
		a.ops.Unlock()

		return nil
	}
	if err := a.unmountNow(force); errors.Is(err, ErrBusy) || errors.Is(err, ErrLocalFiles) {
		a.ops.Unlock()

		return err
	} else if err != nil {
		a.opts.Logf("agent: unmount at exit: %s", errClass(err))
	}
	a.ops.Unlock()

	return a.Close(context.Background())
}

// Close stops the agent: the drive is unmounted, the files still open being
// sent within the drain time of the session. Nothing is wiped. ctx bounds
// the wait for the operation in progress to give way.
func (a *Agent) Close(ctx context.Context) error {
	a.backend.AbandonVault()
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
			a.setSession(nil)
		}
	}
	a.ops.Unlock()
	a.wg.Wait()

	return err
}

// resume reads the stored session and goes on to unlock. ops is held.
func (a *Agent) resume() {
	a.otherKeyring = false
	a.lastTry = time.Now()
	a.activity(Starting)
	ctx, cancel := context.WithTimeout(a.ctx, networkTimeout)
	s, err := a.backend.Resume(ctx)
	cancel()
	switch {
	case err == nil:
		a.setSession(s)
		a.settle()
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

// settle brings a logged-in session to its resting state: Mounted from the
// identity of the vault, or Ready without the drive. ops is held.
func (a *Agent) settle() {
	if a.opts.NoMount {
		a.prepare()

		return
	}
	_ = a.unlockAndMount(nil)
}

// prepare brings the session to Ready (Options.NoMount). The attempts while
// Offline show nothing until they succeed. ops is held.
func (a *Agent) prepare() {
	a.lastTry = time.Now()
	if a.Status().State != Offline {
		a.activity(Starting)
	}
	ctx, cancel := context.WithTimeout(a.ctx, networkTimeout)
	err := a.session.Prepare(ctx)
	cancel()
	switch {
	case err == nil:
	case errors.Is(err, ErrSessionEnded), errors.Is(err, ErrNotLoggedIn):
		a.endSession()

		return
	default:
		a.fail(err, ProblemInternal)

		return
	}
	a.lastCheck = time.Now()
	as, _ := a.session.(AccountSession)
	a.update(func(s *Status) {
		s.State, s.Activity, s.Problem = Ready, Idle, NoProblem
		if as != nil {
			// Read here, not before: an e-mail that becomes known
			// meanwhile is either read now or given to SetAccount after.
			s.Account = as.Account()
		}
	})
}

// unlockAndMount unlocks the key, from the vault when passphrase is nil, and
// mounts. ops is held.
func (a *Agent) unlockAndMount(passphrase []byte) error {
	a.lastTry = time.Now()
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
	a.lastCheck = time.Now()
	account := ""
	if as, ok := a.session.(AccountSession); ok {
		account = as.Account()
	}
	a.update(func(s *Status) {
		s.State, s.Activity, s.Problem, s.Drive, s.Account = Mounted, Idle, NoProblem, drive, account
	})

	return nil
}

// checkKey runs the key check of spec § 8.3. ops is held.
func (a *Agent) checkKey() {
	a.lastCheck = time.Now()
	a.mu.Lock()
	a.checkSoon = false
	a.mu.Unlock()
	ctx, cancel := context.WithTimeout(a.ctx, networkTimeout)
	err := a.session.CheckKey(ctx)
	cancel()
	if a.opts.NoMount {
		a.checkedReady(err)

		return
	}
	switch {
	case err == nil:
		if st := a.Status(); st.State == Offline {
			a.set(Mounted, NoProblem)
		}
	case errors.Is(err, ErrOffline):
		a.lastTry = time.Now()
		a.set(Offline, ProblemUnreachable)
	case errors.Is(err, ErrKeyChanged), errors.Is(err, ErrNoActiveKey):
		if ferr := a.backend.ForgetIdentity(); ferr != nil {
			a.opts.Logf("agent: wiping the identity: %s", errClass(ferr))
		}
		a.evict(eviction{target: Locked, problem: ProblemKeyChanged})
	case errors.Is(err, ErrSessionEnded), errors.Is(err, ErrNotLoggedIn):
		if ferr := a.backend.ForgetAll(); ferr != nil {
			a.opts.Logf("agent: wiping the vault: %s", errClass(ferr))
		}
		a.evict(eviction{target: Disconnected, problem: ProblemSessionEnded})
	case errors.Is(err, ErrForbidden):
		a.evict(eviction{target: Error, problem: ProblemForbidden})
	default:
		a.opts.Logf("agent: key check: %s", errClass(err))
	}
}

// checkedReady follows the outcome err of a key check while Ready: there is
// no drive to unmount, and a changed key only wipes the identity. ops is
// held.
func (a *Agent) checkedReady(err error) {
	switch {
	case err == nil:
	case errors.Is(err, ErrKeyChanged):
		a.dropIdentity()
	case errors.Is(err, ErrNoActiveKey):
		a.dropIdentity()
		a.fail(err, ProblemInternal)
	case errors.Is(err, ErrSessionEnded), errors.Is(err, ErrNotLoggedIn):
		a.endSession()
	case errors.Is(err, ErrOffline), errors.Is(err, ErrForbidden):
		a.lastTry = time.Now()
		a.fail(err, ProblemInternal)
	default:
		a.opts.Logf("agent: key check: %s", errClass(err))
	}
}

// dropIdentity wipes the identity of a key that is no longer the active one.
// When the vault refuses, the session keeps knowing it: the next check finds
// the change again and tries again. ops is held; there is no drive.
func (a *Agent) dropIdentity() {
	if err := a.backend.ForgetIdentity(); err != nil {
		a.opts.Logf("agent: wiping the identity: %s", errClass(err))

		return
	}
	a.opts.Logf("agent: the key is not the active one any more, no identity of it is kept")
	// Without a drive, Unmount only forgets the key.
	if err := a.session.Unmount(a.ctx, false); err != nil && !errors.Is(err, mount.ErrNotMounted) {
		a.opts.Logf("agent: forgetting the key: %s", errClass(err))
	}
}

// evict unmounts and moves to the target of ev, or mounts again. While
// files are open for writing the drive stays, with ProblemFilesOpen, and
// the unmount is tried again (never forced in silence, spec § 8.4); a drive
// that does not unmount is Error (ProblemUnmount), tried again too. ops is
// held.
func (a *Agent) evict(ev eviction) {
	a.lastTry = time.Now()
	if a.session == nil {
		// The session went meanwhile (ended, logged out): nothing to
		// unmount any more.
		a.mu.Lock()
		a.pending = nil
		a.mu.Unlock()
		a.set(ev.target, ev.problem)

		return
	}
	a.activity(Unmounting)
	err := a.session.Unmount(a.ctx, false)
	switch {
	case errors.Is(err, ErrBusy):
		a.mu.Lock()
		a.pending = &ev
		a.mu.Unlock()
		a.update(func(s *Status) { s.Activity, s.Problem = Idle, ProblemFilesOpen })

		return
	case err != nil && !errors.Is(err, mount.ErrNotMounted):
		a.opts.Logf("agent: unmount: %s", errClass(err))
		a.mu.Lock()
		a.pending = &ev
		a.mu.Unlock()
		a.setKeepDrive(Error, ProblemUnmount)

		return
	}
	a.mu.Lock()
	a.pending = nil
	a.mu.Unlock()
	a.update(func(s *Status) { s.Drive = "" })
	switch {
	case ev.logout:
		_ = a.finishLogout()
	case ev.remount:
		_ = a.unlockAndMount(nil)
	case ev.target == Disconnected:
		a.session.Close()
		a.setSession(nil)
		a.set(Disconnected, ev.problem)
	default:
		a.set(ev.target, ev.problem)
	}
}

// mountEnded handles a drive that went away without Unmount (removed from
// outside, WinFsp stopped): the session forgets it, the agent reports it;
// Retry mounts again. ops is held.
func (a *Agent) mountEnded() {
	a.opts.Logf("agent: the drive ended on its own")
	if err := a.session.Unmount(a.ctx, true); err != nil && !errors.Is(err, mount.ErrNotMounted) {
		a.opts.Logf("agent: unmount of an ended drive: %s", errClass(err))
	}
	a.set(Error, ProblemMount)
}

// endSession forgets a session the identity provider refused for good.
// ops is held; there is no drive.
func (a *Agent) endSession() {
	a.mu.Lock()
	a.pending = nil
	a.mu.Unlock()
	if a.session != nil {
		a.session.Close()
		a.setSession(nil)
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
		problem = vaultProblem(err)
	case errors.Is(err, ErrOffline):
		state, problem = Offline, ProblemUnreachable
	case errors.Is(err, ErrUpgradeRequired):
		problem = ProblemUpgrade
	case errors.Is(err, ErrNoActiveKey):
		problem = ProblemNoKey
	case errors.Is(err, ErrDriverMissing):
		problem = ProblemDriver
	case errors.Is(err, ErrForbidden):
		problem = ProblemForbidden
	case errors.Is(err, ErrSpool):
		problem = ProblemSpool
	}
	a.otherKeyring = problem == ProblemOtherKeyring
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
		s.State, s.Activity, s.Problem, s.WebURL, s.LoginProblem = state, Idle, problem, webURL, NoProblem
		if state != Offline {
			s.Drive = ""
		}
	})
}

// vaultProblem is the problem of err, a failure of the vault.
func vaultProblem(err error) Problem {
	switch {
	case errors.Is(err, ErrNoKeyring):
		return ProblemKeyring
	case errors.Is(err, ErrOtherKeyring):
		return ProblemOtherKeyring
	}

	return ProblemVault
}

// loop runs the periodic work (tick) every WatchInterval, and at once when
// poked.
func (a *Agent) loop() {
	defer a.wg.Done()
	t := time.NewTicker(a.opts.WatchInterval)
	defer t.Stop()
	for {
		select {
		case <-a.ctx.Done():
			return
		case <-a.wake:
		case <-t.C:
		}
		a.tick()
	}
}

// poke makes the loop run a tick now.
func (a *Agent) poke() {
	select {
	case a.wake <- struct{}{}:
	default:
	}
}

// tick does what is due: the watch of the mount, an unmount waiting, the
// key check while Mounted or Ready (periodic, or asked by CheckSoon), the attempts
// while Offline. An operation in progress makes it wait for the next tick.
func (a *Agent) tick() {
	if !a.ops.TryLock() {
		return
	}
	defer a.ops.Unlock()
	if a.closed {
		return
	}
	now := time.Now()
	a.mu.Lock()
	pending, soon := a.pending, a.checkSoon
	a.mu.Unlock()
	st := a.Status()
	retryDue := now.Sub(a.lastTry) >= a.opts.RetryInterval
	checkDue := now.Sub(a.lastCheck) >= a.opts.CheckInterval ||
		soon && now.Sub(a.lastCheck) >= a.opts.MinCheckGap
	switch {
	case st.Activity != Idle:
	case pending != nil:
		if retryDue {
			a.evict(*pending)
		}
	case a.session != nil && st.Drive != "" && !a.session.Mounted():
		a.mountEnded()
	case st.State.settled() && checkDue:
		a.checkKey()
	case st.State == Offline && retryDue:
		a.retryOffline(st)
	}
}

// retryOffline tries again what the network stopped. ops is held.
func (a *Agent) retryOffline(st Status) {
	switch {
	case a.session == nil:
		a.resume()
	case st.Drive == "":
		a.settle()
	default:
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
		{ErrNoKeyring, "no-keyring"},
		{ErrOtherKeyring, "other-keyring"},
		{ErrVault, "vault"},
		{ErrOffline, "offline"},
		{ErrSessionEnded, "session-ended"},
		{ErrNotLoggedIn, "not-logged-in"},
		{ErrUpgradeRequired, "upgrade-required"},
		{ErrNoActiveKey, "no-active-key"},
		{ErrKeyChanged, "key-changed"},
		{ErrDriverMissing, "driver-missing"},
		{ErrBusy, "busy"},
		{ErrForbidden, "forbidden"},
		{ErrUnmountFailed, "unmount-failed"},
		{ErrSpool, "spool-dir"},
		{ErrLocalFiles, "local-files"},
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
