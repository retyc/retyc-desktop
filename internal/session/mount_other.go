//go:build !windows

package session

import (
	"context"
	"errors"
	"runtime"

	"github.com/retyc/retyc-cli/core/vfs"

	"github.com/retyc/retyc-desktop/internal/mount"
)

// platformMounter has no mount to offer outside Windows: macOS has no drive
// (spec § 15), the Linux driver comes with lot 5.
func platformMounter(*vfs.FS, MountOptions) mount.Mounter {
	return unsupported{}
}

func mapMountError(err error) error { return err }

// unsupported is the Mounter of a platform without mount.
type unsupported struct{}

func (unsupported) Mount(context.Context, string) (string, error) {
	return "", errors.New("no mount on " + runtime.GOOS + " yet")
}

func (unsupported) Unmount(context.Context, bool) error { return mount.ErrNotMounted }

func (unsupported) State() (mount.State, error) { return mount.Unmounted, nil }
