//go:build darwin || linux

package handover

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"sync/atomic"

	"golang.org/x/sys/unix"
)

// Launch is what a launch asks for.
type Launch struct {
	// Hidden is the launch at session start: it has nothing to give.
	Hidden bool
	// Send is a launch that sends Paths, which may be empty (Linux: on macOS an
	// empty one shows the window).
	Send bool
	// Paths are the absolute paths to send.
	Paths []string
	// Token is the one the launcher gave to this launch, for the window to come
	// to the front (Linux).
	Token string
}

// Gate is the Peer of macOS and Linux. The agent holds a lock on a file as long
// as it lives, which the system drops with the process, even a killed one; the
// first byte of a second file tells the others where it stands. What another
// launch gives goes through the system: LaunchServices on macOS, the session bus
// on Linux (deliver).
//
// The state outlives the agent that wrote it. A lock on its file covers the
// claim of the session with the first state written, and each read: a launch
// never takes what a former agent left for the state of the current one.
//
// On Linux two launches may not agree on the place of the lock: the name of the
// agent on the session bus decides (claimName, foreignState).
type Gate struct {
	id     string
	launch Launch
	file   *os.File // locked by the agent
	state  *os.File // locked for a moment, see Gate
	owned  bool
	// now is the State that the agent tells, and name what holds its name on the
	// bus, nil without one (Linux).
	now  atomic.Int32
	name io.Closer
	// open calls the system, for deliver.
	open opener
}

// NewGate returns the gate of the application id, whose lock is the file lock,
// for the launch l.
func NewGate(lock, id string, l Launch) (*Gate, error) {
	if err := os.MkdirAll(filepath.Dir(lock), 0o700); err != nil { //nolint:gosec // G703: a folder of the agent
		return nil, err
	}
	// Closed on exec: a program the agent starts does not keep the lock.
	f, err := os.OpenFile(lock, os.O_RDWR|os.O_CREATE, 0o600) //nolint:gosec // G304: a file of the agent
	if err != nil {
		return nil, err
	}
	state, err := os.OpenFile(lock+stateSuffix, os.O_RDWR|os.O_CREATE, 0o600) //nolint:gosec // G304: the same
	if err != nil {
		_ = f.Close()

		return nil, err
	}

	return &Gate{id: id, launch: l, file: f, state: state, open: openAgent}, nil
}

// stateSuffix ends the name of the file of the state, after the one of the lock.
const stateSuffix = ".state"

// flock locks or unlocks f, and reports whether it did.
func flock(f *os.File, how int) bool {
	for {
		if err := unix.Flock(int(f.Fd()), how); !errors.Is(err, unix.EINTR) {
			return err == nil
		}
	}
}

// Claim implements Peer.
func (g *Gate) Claim() bool {
	if g.owned || !flock(g.state, unix.LOCK_EX) {
		return g.owned
	}
	defer flock(g.state, unix.LOCK_UN)
	if !flock(g.file, unix.LOCK_EX|unix.LOCK_NB) {
		return false
	}
	g.now.Store(int32(Starting))
	if !g.claimName() {
		flock(g.file, unix.LOCK_UN)

		return false
	}
	g.owned = true
	g.tell(Starting) // the last agent left its own state

	return true
}

// Release gives up what Claim took.
func (g *Gate) Release() {
	if g.owned {
		g.owned = false
		if g.name != nil {
			_ = g.name.Close()
			g.name = nil
		}
		flock(g.file, unix.LOCK_UN)
	}
}

// State implements Peer. An agent that is gone is Closing: what it was given
// may be lost, and this launch may take over.
func (g *Gate) State() State {
	if !flock(g.state, unix.LOCK_EX) {
		return Starting
	}
	defer flock(g.state, unix.LOCK_UN)
	// Claim waits meanwhile: this lock never makes it fail.
	if !g.owned && flock(g.file, unix.LOCK_EX|unix.LOCK_NB) {
		flock(g.file, unix.LOCK_UN)

		return g.foreignState()
	}
	var b [1]byte
	if _, err := g.state.ReadAt(b[:], 0); err != nil {
		return Starting
	}

	return known(State(b[0] - '0'))
}

// known returns s, or Starting when it is not a State.
func known(s State) State {
	switch s {
	case Listening, Closing, Failed:
		return s
	case Starting:
	}

	return Starting
}

// tell writes the state of the agent, which this process is.
func (g *Gate) tell(s State) {
	if g.owned {
		g.now.Store(int32(s))                               //nolint:gosec // G115: one of the four states
		_, err := g.state.WriteAt([]byte{'0' + byte(s)}, 0) //nolint:gosec // G115: one of the four states
		_ = err                                             // the other launches wait, then say so
	}
}

// Deliver implements Peer: the paths to send, or a request to show the window.
func (g *Gate) Deliver() bool { return g.launch.Hidden || g.deliver() }

// SetListening tells the other launches that the agent takes what they give.
func (g *Gate) SetListening() { g.tell(Listening) }

// SetClosing tells the other launches whether the agent is quitting: they then
// wait for its end, and take over.
func (g *Gate) SetClosing(closing bool) {
	if closing {
		g.tell(Closing)
	} else {
		g.tell(Listening)
	}
}

// SetFailed tells the other launches that the agent cannot start: they exit,
// the user is told once.
func (g *Gate) SetFailed() { g.tell(Failed) }

// FirstToTell reports whether this launch is the one to tell the user of a
// time-out: always, a whole selection makes one launch.
func (g *Gate) FirstToTell() bool { return true }
