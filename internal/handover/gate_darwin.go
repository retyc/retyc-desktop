package handover

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"golang.org/x/sys/unix"
)

// openTimeout bounds one call to LaunchServices.
const openTimeout = 20 * time.Second

// Launch is what a launch asks for on macOS.
type Launch struct {
	// Hidden is the launch at session start: it has nothing to give.
	Hidden bool
	// Paths are the absolute paths to send.
	Paths []string
}

// Gate is the Peer of macOS. The agent holds a lock on a file as long as it
// lives, which the system drops with the process, even a killed one; the first
// byte of a second file tells the others where it stands. LaunchServices
// carries what another launch gives, as events of the application: it knows the
// agent by its bundle, however it was started.
//
// The state outlives the agent that wrote it. A lock on its file covers the
// claim of the session with the first state written, and each read: a launch
// never takes what a former agent left for the state of the current one.
//
// It is for the launches of the executable itself: LaunchServices starts one
// process only for the ones of the Finder.
type Gate struct {
	bundleID string
	launch   Launch
	file     *os.File // locked by the agent
	state    *os.File // locked for a moment, see Gate
	owned    bool
	// open runs /usr/bin/open.
	open func(args ...string) error
}

// NewGate returns the gate of the application bundleID, whose lock is the file
// lock, for the launch l.
func NewGate(lock, bundleID string, l Launch) (*Gate, error) {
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

	return &Gate{bundleID: bundleID, launch: l, file: f, state: state, open: openCommand}, nil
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

func openCommand(args ...string) error {
	ctx, cancel := context.WithTimeout(context.Background(), openTimeout)
	defer cancel()

	return exec.CommandContext(ctx, "/usr/bin/open", args...).Run() //nolint:gosec // G204: absolute paths, never options
}

// Claim implements Peer.
func (g *Gate) Claim() bool {
	if g.owned || !flock(g.state, unix.LOCK_EX) {
		return g.owned
	}
	defer flock(g.state, unix.LOCK_UN)
	if flock(g.file, unix.LOCK_EX|unix.LOCK_NB) {
		g.owned = true
		g.tell(Starting) // the last agent left its own state
	}

	return g.owned
}

// Release gives up what Claim took.
func (g *Gate) Release() {
	if g.owned {
		g.owned = false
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

		return Closing
	}
	var b [1]byte
	if _, err := g.state.ReadAt(b[:], 0); err != nil {
		return Starting
	}
	switch s := State(b[0] - '0'); s {
	case Listening, Closing, Failed:
		return s
	case Starting:
	}

	return Starting
}

// tell writes the state of the agent, which this process is.
func (g *Gate) tell(s State) {
	if g.owned {
		_, err := g.state.WriteAt([]byte{'0' + byte(s)}, 0) //nolint:gosec // G115: one of the four states
		_ = err                                             // the other launches wait, then say so
	}
}

// Deliver implements Peer: the paths to send, or a request to show the window.
func (g *Gate) Deliver() bool {
	if g.launch.Hidden {
		return true
	}

	return g.open(openArgs(g.bundleID, g.launch.Paths)...) == nil
}

// openArgs returns the arguments of open for paths. One that does not exist
// would make it refuse them all. An absolute path cannot be read as an option.
func openArgs(bundleID string, paths []string) []string {
	args := []string{"-b", bundleID}
	for _, p := range paths {
		if _, err := os.Lstat(p); err == nil && filepath.IsAbs(p) {
			args = append(args, p)
		}
	}

	return args
}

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
// time-out: always, a whole selection makes one launch on macOS.
func (g *Gate) FirstToTell() bool { return true }
