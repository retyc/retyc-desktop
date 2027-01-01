// Package agent is the state machine of the Retyc Desktop agent (spec § 8.2):
// one session of one user, from the login to the logout. It knows nothing of
// the interface, which follows it through Subscribe and drives it through its
// methods, nor of the API: a Backend logs in and keeps the secrets (package
// session).
package agent

import (
	"errors"
	"fmt"
)

// State is the state of the agent (spec § 8.2).
type State int

// The states of the agent.
const (
	// Disconnected: no login. The interface offers to log in.
	Disconnected State = iota
	// Ready: logged in. The key may be locked: nothing the agent does by itself
	// needs it.
	Ready
	// Offline: the API cannot be reached; the agent tries again.
	Offline
	// Error: something the user has to act on (Problem says what).
	Error
)

// String names the state, for the logs.
func (s State) String() string {
	switch s {
	case Disconnected:
		return "disconnected"
	case Ready:
		return "ready"
	case Offline:
		return "offline"
	case Error:
		return "error"
	}

	return fmt.Sprintf("State(%d)", int(s))
}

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
	// ProblemForbidden: the API refuses the account although the login is
	// valid (403) (Error).
	ProblemForbidden Problem = "forbidden"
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
	// LoginProblem is why the login that was to replace an unreadable one failed,
	// with ProblemOtherKeyring; "" when it did not, or was cancelled.
	LoginProblem Problem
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
	// ErrForbidden: the API refuses the account (403) with a valid login.
	ErrForbidden = errors.New("access forbidden")
	// ErrNotNow: the call does not apply to the current state.
	ErrNotNow = errors.New("not possible in this state")
)
