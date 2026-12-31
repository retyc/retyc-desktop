package session

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/retyc/retyc-cli/core/vfs"

	"github.com/retyc/retyc-desktop/internal/agent"
	"github.com/retyc/retyc-desktop/internal/mount"
	"github.com/retyc/retyc-desktop/internal/mount/fusefs"
	"github.com/retyc/retyc-desktop/internal/settings"
	"github.com/retyc/retyc-desktop/internal/unsent"
)

// The bounds of an unmount: WinFsp stopping, and the files still open being
// sent when it is forced (mount.drain_timeout; 0 does not wait for them,
// which still leaves WinFsp minDrain to stop).
const (
	unmountTimeout = 2 * time.Minute
	minDrain       = 5 * time.Second
)

// Mount implements agent.Session: the datarooms of the unlocked key, one
// folder each, with the settings in force (cache, read only, local files,
// spool directory, drive letter, API client options).
func (s *Session) Mount(ctx context.Context) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.identity == nil {
		return "", agent.ErrNeedPassphrase
	}
	if s.mounter != nil {
		return "", mount.ErrAlreadyMounted
	}
	c := s.b.cfg.Settings()
	ApplyLive(c)
	logf := fusefs.SafeLogf(s.b.logf)
	spoolDir, err := s.b.spoolDir(c)
	if err != nil {
		return "", err
	}
	opts := fusefs.TreeOptions(vfs.Options{
		Identity:          s.identity,
		Logf:              logf,
		SpoolDir:          spoolDir,
		TTL:               c.Cache.TTL.D(),
		MaxStale:          c.Cache.MaxStale.D(),
		ListConcurrency:   c.API.Concurrency.List,
		UploadConcurrency: c.API.Concurrency.Upload,
	})
	// Zero is a value of cache.negative_ttl (no negative cache), which
	// TreeOptions would replace.
	opts.NegativeTTL = c.Cache.NegativeTTL.D()
	tree := vfs.New(s.newClient(c), opts)

	fixed, _ := settings.ParseDrive(c.Desktop.Drive)
	first := byte('R')
	if fixed == "" && s.b.cfg.Drives != nil {
		if last, err := settings.ParseDrive(s.b.cfg.Drives.LastDrive()); err == nil && last != "" {
			first = last[0]
		}
	}
	var keep func(unsent.File) unsent.Outcome
	if s.b.cfg.Unsent != nil {
		keep = s.b.cfg.Unsent.Keeper(spoolDir)
	}
	m := s.b.cfg.NewMounter(tree, MountOptions{
		Logf: logf, ReadOnly: c.Mount.ReadOnly, LocalFiles: c.Mount.LocalFiles, FirstDrive: first,
		OnAuthError: s.b.suspect, Keep: keep,
	})
	point, err := m.Mount(ctx, fixed)
	if err != nil {
		_ = tree.Close()

		return "", fmt.Errorf("mount: %w", mapMountError(err))
	}
	if fixed == "" && s.b.cfg.Drives != nil {
		s.b.cfg.Drives.SetLastDrive(point)
	}
	s.tree, s.mounter = tree, m

	return point, nil
}

// spoolDir readies the spool directory of a mount. A chosen one is remembered:
// a file may wait there once the settings name another.
func (b *Backend) spoolDir(c settings.Config) (string, error) {
	dir := c.Mount.SpoolDir
	if dir == "" {
		dir = b.cfg.DefaultSpoolDir
	}
	if dir == "" {
		return "", nil
	}
	// Every write goes through it: a missing or read-only directory would fail
	// them all.
	if err := settings.CheckSpoolDir(dir); err != nil {
		return "", fmt.Errorf("%w: %w", agent.ErrSpool, err)
	}
	if c.Mount.SpoolDir != "" && b.cfg.Drives != nil {
		b.cfg.Drives.UseSpoolDir(dir)
	}

	return dir, nil
}

// filesystem returns the options of the filesystem of the mount. It is here,
// not beside the mounter, for the tests of every platform to check it.
func (o MountOptions) filesystem() fusefs.Options {
	return fusefs.Options{
		Logf: o.Logf, ReadOnly: o.ReadOnly, LocalFiles: o.LocalFiles, OnAuthError: o.OnAuthError, Keep: o.Keep,
	}
}

// LocalFiles implements agent.Session: the local files an unmount would
// lose.
func (s *Session) LocalFiles() int {
	s.mu.Lock()
	m := s.mounter
	s.mu.Unlock()
	if counter, ok := m.(interface{ LocalFiles() int }); ok {
		return counter.LocalFiles()
	}

	return 0
}

// Busy implements agent.BusySession.
func (s *Session) Busy() int {
	s.mu.Lock()
	m := s.mounter
	s.mu.Unlock()
	if counter, ok := m.(interface{ Busy() int }); ok {
		return counter.Busy()
	}

	return 0
}

// waitStopped waits, within ctx, for m to leave Unmounting, and returns its
// state.
func waitStopped(ctx context.Context, m mount.Mounter) mount.State {
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for {
		st, _ := m.State()
		if st != mount.Unmounting {
			return st
		}
		select {
		case <-ctx.Done():
			return st
		case <-tick.C:
		}
	}
}

// Mounted implements agent.Session.
func (s *Session) Mounted() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.mounter == nil {
		return false
	}
	st, _ := s.mounter.State()

	return st == mount.Mounted
}

// Unmount implements agent.Session. A forced unmount waits for the files
// still open to be sent for mount.drain_timeout. When WinFsp does not stop
// (the mounter stays Unmounting), the session keeps the mounter, so that
// the drive is neither forgotten nor mounted again on another letter:
// ErrUnmountFailed, and Unmount may be called again.
func (s *Session) Unmount(ctx context.Context, force bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.mounter == nil {
		s.forgetKey()

		return mount.ErrNotMounted
	}
	timeout := unmountTimeout
	if force {
		timeout = max(s.b.cfg.Settings().Mount.DrainTimeout.D(), minDrain)
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	err := s.mounter.Unmount(ctx, force)
	if errors.Is(err, mount.ErrBusy) {
		return err
	}
	// A mount that ended on its own, or an unmount that gave up waiting,
	// is still sending what its files held: the tree stays until then.
	st := waitStopped(ctx, s.mounter)
	if st == mount.Unmounting || st == mount.Mounted {
		if err == nil || errors.Is(err, mount.ErrNotMounted) {
			err = errors.New("the drive is still being unmounted")
		}

		return fmt.Errorf("%w: %w", agent.ErrUnmountFailed, err)
	}
	_ = s.tree.Close()
	s.tree, s.mounter = nil, nil
	s.forgetKey()
	if errors.Is(err, mount.ErrNotMounted) {
		return err
	}
	if err != nil {
		// Unmounted, but files could not be sent within the drain time.
		s.b.logf("session: files could not be sent at unmount")
	}

	return nil
}
