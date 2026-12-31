// Package agent is the state machine of the Retyc Desktop agent (spec § 8.2):
// one session of one user, from the login to the mounted drive. It knows
// nothing of the interface, which follows it through Subscribe and drives it
// through its methods, nor of the API: a Backend logs in, keeps the secrets
// and mounts (package session).
package agent

import (
	"errors"
	"fmt"

	"github.com/retyc/retyc-desktop/internal/mount"
)

// State is the state of the agent (spec § 8.2).
type State int

// The states of the agent.
const (
	// Disconnected: no login. The interface offers to log in.
	Disconnected State = iota
	// Locked: logged in, the key is not unlocked. The interface asks for
	// the passphrase.
	Locked
	// Mounted: the drive is there.
	Mounted
	// Ready: logged in, without a drive (Options.NoMount). The key may be
	// locked: nothing the agent does then needs it.
	Ready
	// Offline: the API cannot be reached. The drive stays if it was
	// mounted (its operations fail cleanly); the agent tries again.
	Offline
	// Error: something the user has to act on (Problem says what).
	Error
)

// String names the state, for the logs.
func (s State) String() string {
	switch s {
	case Disconnected:
		return "disconnected"
	case Locked:
		return "locked"
	case Mounted:
		return "mounted"
	case Ready:
		return "ready"
	case Offline:
		return "offline"
	case Error:
		return "error"
	}

	return fmt.Sprintf("State(%d)", int(s))
}

// settled reports whether the agent runs normally in s: Mounted, or Ready
// without the drive.
func (s State) settled() bool { return s == Mounted || s == Ready }

// Activity is what the agent is doing in its state.
type Activity int

// The activities of the agent.
const (
	// Idle: nothing running.
	Idle Activity = iota
	// Starting: reading the stored session.
	Starting
	// WaitingLogin: the login is to be approved in the browser
	// (Status.Login).
	WaitingLogin
	// Unlocking: the key is being unlocked (a scrypt, about a second).
	Unlocking
	// Mounting: the drive is being mounted.
	Mounting
	// Unmounting: the drive is being unmounted.
	Unmounting
)

// String names the activity, for the logs.
func (a Activity) String() string {
	switch a {
	case Idle:
		return "idle"
	case Starting:
		return "starting"
	case WaitingLogin:
		return "waiting-login"
	case Unlocking:
		return "unlocking"
	case Mounting:
		return "mounting"
	case Unmounting:
		return "unmounting"
	}

	return fmt.Sprintf("Activity(%d)", int(a))
}

// Problem says what went wrong, for the interface to explain it and offer
// an action. Empty when nothing did.
type Problem string

// The problems the agent reports.
const (
	NoProblem Problem = ""
	// ProblemVault: the vault could not be read or written (Error). Nothing
	// was wiped: the session may still be there.
	ProblemVault Problem = "vault"
	// ProblemKeyring: the system has nothing to keep the secrets in, which the
	// user has to install or to start (Disconnected or Error, Linux). Nothing
	// was wiped.
	ProblemKeyring Problem = "keyring"
	// ProblemOtherKeyring: the stored login needs a key that the keyring of this
	// session does not have (Error, Linux). Nothing was wiped: a new login or a
	// logout replaces it.
	ProblemOtherKeyring Problem = "other-keyring"
	// ProblemNoKey: the account has no active key (Error): it is created
	// in the web application (Status.WebURL).
	ProblemNoKey Problem = "no-key"
	// ProblemWrongPassphrase: the passphrase did not unlock the key
	// (Locked).
	ProblemWrongPassphrase Problem = "wrong-passphrase"
	// ProblemKeyChanged: the passphrase or the key changed in the web
	// application; the passphrase is asked again (Locked).
	ProblemKeyChanged Problem = "key-changed"
	// ProblemSessionEnded: the login was refused for good (account
	// disabled, session revoked): log in again (Disconnected).
	ProblemSessionEnded Problem = "session-ended"
	// ProblemLoginExpired: the login was not approved in time
	// (Disconnected).
	ProblemLoginExpired Problem = "login-expired"
	// ProblemLoginDenied: the login was refused in the browser
	// (Disconnected).
	ProblemLoginDenied Problem = "login-denied"
	// ProblemLoginFailed: the login failed otherwise (Disconnected).
	ProblemLoginFailed Problem = "login-failed"
	// ProblemUnreachable: the API cannot be reached.
	ProblemUnreachable Problem = "unreachable"
	// ProblemUpgrade: the API refuses this version (Error).
	ProblemUpgrade Problem = "upgrade-required"
	// ProblemDriver: the mount driver (WinFsp) is not installed (Error).
	ProblemDriver Problem = "driver-missing"
	// ProblemMount: the drive could not be mounted (Error).
	ProblemMount Problem = "mount-failed"
	// ProblemFilesOpen: the drive is to be unmounted (key changed, session
	// ended) but files are open for writing; the agent tries again
	// (Mounted).
	ProblemFilesOpen Problem = "files-open"
	// ProblemUnmount: the drive did not unmount (WinFsp not stopping);
	// it may still be there (Error, the drive kept). The agent tries again.
	ProblemUnmount Problem = "unmount-failed"
	// ProblemForbidden: the API refuses the account although the login is
	// valid (403): the drive is unmounted (Error).
	ProblemForbidden Problem = "forbidden"
	// ProblemSpool: the folder of the files being written cannot be
	// created or written (Error): no write could work.
	ProblemSpool Problem = "spool-dir"
	// ProblemRevoke: logged out of this machine, but the login could not be
	// ended on the server, where it may still be valid (Disconnected).
	ProblemRevoke Problem = "revoke-failed"
	// ProblemInternal: anything else (Error); trying again may help.
	ProblemInternal Problem = "internal"
)

// LoginPrompt is what the user needs to approve a login in the browser.
type LoginPrompt struct {
	// UserCode is the code the identity provider shows to compare.
	UserCode string
	// URL is the verification page, with the code when the provider gives
	// one.
	URL string
}

// Status is a snapshot of the agent.
type Status struct {
	State    State
	Activity Activity
	Problem  Problem
	// NoMount: the agent runs without the drive (Options.NoMount). It never
	// changes; the interface leaves out what only concerns the drive.
	NoMount bool
	// LoginProblem is why the login that was to replace an unreadable one failed,
	// with ProblemOtherKeyring; "" when it did not, or was cancelled.
	LoginProblem Problem
	// Drive is the mount point ("R:") while a drive is mounted.
	Drive string
	// Login is set while Activity is WaitingLogin.
	Login *LoginPrompt
	// WebURL is the web application, set with ProblemNoKey when known.
	WebURL string
	// Account is the e-mail of the logged-in account, for display only
	// (never logged); "" when unknown or Disconnected.
	Account string
}

// The errors a Backend and a Session report, which the agent maps to its
// states. They are wrapped: test them with errors.Is.
var (
	// ErrNotLoggedIn: no stored login.
	ErrNotLoggedIn = errors.New("not logged in")
	// ErrSessionEnded: the login was refused for good by the identity
	// provider.
	ErrSessionEnded = errors.New("session ended")
	// ErrVault: the vault failed (anything but empty).
	ErrVault = errors.New("vault unavailable")
	// ErrNoKeyring comes with ErrVault when the system has nothing to keep the
	// secrets in.
	ErrNoKeyring = errors.New("no keyring")
	// ErrOtherKeyring comes with ErrVault when the keyring of the session does
	// not have the key of the stored login.
	ErrOtherKeyring = errors.New("another keyring")
	// ErrOffline: the API or the identity provider cannot be reached.
	ErrOffline = errors.New("API unreachable")
	// ErrUpgradeRequired: the API refuses this version (426).
	ErrUpgradeRequired = errors.New("upgrade required")
	// ErrNeedPassphrase: the vault holds no identity for the active key.
	ErrNeedPassphrase = errors.New("passphrase needed")
	// ErrWrongPassphrase: the passphrase does not unlock the key.
	ErrWrongPassphrase = errors.New("wrong passphrase")
	// ErrNoActiveKey: the account has no active key.
	ErrNoActiveKey = errors.New("no active key")
	// ErrKeyChanged: the active key is not the one unlocked (passphrase
	// changed, key replaced).
	ErrKeyChanged = errors.New("key changed")
	// ErrLoginExpired: the device code expired before approval.
	ErrLoginExpired = errors.New("login expired")
	// ErrLoginDenied: the user refused the login.
	ErrLoginDenied = errors.New("login denied")
	// ErrDriverMissing: the mount driver is not installed.
	ErrDriverMissing = errors.New("mount driver missing")
	// ErrForbidden: the API refuses the account (403) with a valid login.
	ErrForbidden = errors.New("access forbidden")
	// ErrUnmountFailed: the drive did not unmount and may still be there.
	ErrUnmountFailed = errors.New("unmount failed")
	// ErrSpool: the folder of the files being written is unusable.
	ErrSpool = errors.New("spool directory unusable")
	// ErrLocalFiles: local files (mount.local_files) hold something an
	// unmount would lose.
	ErrLocalFiles = errors.New("local files would be lost")
	// ErrBusy: files are open for writing on the drive.
	ErrBusy = mount.ErrBusy
	// ErrNotNow: the call does not apply to the current state.
	ErrNotNow = errors.New("not possible in this state")
)
