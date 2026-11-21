// Package mount is the mount adapter abstraction of the agent (spec § 5): one
// interface, one implementation per mechanism. Windows mounts through WinFsp
// (package winfsp), over the platform-neutral filesystem of package fusefs.
package mount

import (
	"context"
	"errors"
	"fmt"
)

// State is where a Mounter stands.
type State int

// The states of a Mounter.
const (
	// Unmounted: nothing is mounted, Mount may be called.
	Unmounted State = iota
	// Mounting: Mount is running.
	Mounting
	// Mounted: the datarooms are reachable at the mount point.
	Mounted
	// Unmounting: Unmount is running; the files still open are being sent.
	// An Unmount that gave up waiting for the volume to go leaves the
	// Mounter Unmounting (State returns the error) until it is gone.
	Unmounting
	// Failed: the last Mount or the mount itself failed. Mount may be called
	// again.
	Failed
)

// String names the state, for logs and the UI.
func (s State) String() string {
	switch s {
	case Unmounted:
		return "unmounted"
	case Mounting:
		return "mounting"
	case Mounted:
		return "mounted"
	case Unmounting:
		return "unmounting"
	case Failed:
		return "failed"
	}

	return fmt.Sprintf("State(%d)", int(s))
}

// ErrAlreadyMounted is returned by Mount on a Mounter that is not unmounted.
var ErrAlreadyMounted = errors.New("already mounted")

// ErrNotMounted is returned by Unmount on a Mounter that holds no mount.
var ErrNotMounted = errors.New("not mounted")

// ErrBusy is returned by an Unmount that is not forced while files are open
// for writing: the mount stays, and the refusal is reported to the user
// (spec § 8.4), never forced in silence.
var ErrBusy = errors.New("files are open for writing")

// Mounter mounts the datarooms of one session at a mount point.
//
// A Mounter is safe for concurrent use. It mounts once at a time: Mount on a
// mounted Mounter is ErrAlreadyMounted.
type Mounter interface {
	// Mount mounts at point and returns once the mount is reachable, or
	// failed. ctx bounds the mounting only, not the life of the mount. An
	// empty point lets the implementation choose (a free drive letter); the
	// point actually used is returned.
	Mount(ctx context.Context, point string) (string, error)
	// Unmount removes the mount. Without force it is refused (ErrBusy,
	// nothing changes) while files are open for writing. With force the
	// files still open are sent within ctx, and a file that could not be is
	// reported in the error; force is for the end of the session or of the
	// agent. ErrNotMounted when there is none. The Mounter is reported
	// Unmounted only once the volume is gone.
	Unmount(ctx context.Context, force bool) error
	// State reports where the Mounter stands, and the error of a Failed
	// state.
	State() (State, error)
}
