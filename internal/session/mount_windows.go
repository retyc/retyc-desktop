//go:build windows

package session

import (
	"errors"
	"fmt"

	"github.com/retyc/retyc-cli/core/vfs"

	"github.com/retyc/retyc-desktop/internal/agent"
	"github.com/retyc/retyc-desktop/internal/mount"
	"github.com/retyc/retyc-desktop/internal/mount/winfsp"
)

// platformMounter mounts through WinFsp, as a local disk labelled "Retyc".
func platformMounter(tree *vfs.FS, opts MountOptions) mount.Mounter {
	return winfsp.New(tree, winfsp.Options{
		Logf: opts.Logf, ReadOnly: opts.ReadOnly, LocalFiles: opts.LocalFiles, FirstDrive: opts.FirstDrive,
	})
}

// mapMountError reports a missing WinFsp as agent.ErrDriverMissing.
func mapMountError(err error) error {
	if errors.Is(err, winfsp.ErrWinFspMissing) {
		return fmt.Errorf("%w: %w", agent.ErrDriverMissing, err)
	}

	return err
}
