//go:build windows

package main

import (
	"github.com/retyc/retyc-cli/core/vfs"

	"github.com/retyc/retyc-desktop/internal/mount"
	"github.com/retyc/retyc-desktop/internal/mount/fusefs"
	"github.com/retyc/retyc-desktop/internal/mount/winfsp"
)

// newMounter returns the WinFsp mounter.
func newMounter(tree *vfs.FS, logf func(string, ...any), network bool) (mount.Mounter, error) {
	return winfsp.New(tree, winfsp.Options{FS: fusefs.Options{Logf: logf}, NetworkMode: network}), nil
}
