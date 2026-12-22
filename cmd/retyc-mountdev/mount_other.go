//go:build !windows

package main

import (
	"errors"

	"github.com/retyc/retyc-cli/core/vfs"

	"github.com/retyc/retyc-desktop/internal/mount"
)

// newMounter has no mount to offer outside Windows yet: the Linux driver of
// retyc-cli (`retyc fs mount`) and FUSE-T come in later lots.
func newMounter(_ *vfs.FS, _ func(string, ...any), _ bool) (mount.Mounter, error) {
	return nil, errors.New("retyc-mountdev mounts on Windows only (WinFsp)")
}
