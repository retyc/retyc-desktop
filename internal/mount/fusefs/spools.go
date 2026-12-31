package fusefs

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/retyc/retyc-cli/core/vfs"
)

// The registry of the files open for writing.
//
// An openSpool is in FS.spools, under its dataroom and path, from the open
// that creates it until either its file is unlinked (it is then removed at
// once, and is a local file for its handles) or the release of its last
// handle has sent and closed it. While that last release runs, the spool
// stays registered with closing set, so that an open of the same path
// neither creates a second spool on the version being replaced nor reads a
// stale one: it waits for done and resolves the path again.
//
// Whoever acts on a spool it found while resolving a path pins it first
// (FS.pin): a reference taken under the lock, refused for a spool that is
// closing or no longer registered there (errStale, on which the operation
// resolves again). A pinned spool cannot start closing under its user.

// errStale is the error of an operation that found a spool that went away
// (closed, unlinked, renamed) before it could take a reference: the path is
// resolved again.
var errStale = errors.New("the spool changed under the operation")

// maxAttempts bounds the resolutions of one operation that keeps finding
// spools going away; past it the operation answers EBUSY.
const maxAttempts = 16

// spoolKey names a file open for writing: its dataroom and its path there.
type spoolKey struct {
	drID, path string
}

// openSpool is a file open for writing: one vfs.Spool shared by every handle
// opened on the file while it is open for writing (those that only read it
// included: they read what is being written). The fields but spool and done
// are guarded by FS.mu.
type openSpool struct {
	drID string
	// path is the path of the file in its dataroom; it follows renames.
	path  string
	spool vfs.Spool
	// refs is the number of handles and pins on the spool.
	refs int
	// unlinked: the file was removed while open; the spool is a local file,
	// no longer registered.
	unlinked bool
	// local: a local file (Options.LocalFiles), never sent. The FS holds a
	// reference on it, dropped when it is unlinked or renamed to a name
	// that is not local.
	local bool
	// missing is what writes that failed did not store (see noteWrite), and
	// writeErr the error of the last of them.
	missing []span
	// whole: what the spool holds is all here. Until a write succeeds, a spool
	// opened on a version may still have to download it, and its size alone
	// tells nothing. Meanwhile stored is what a write from the start, meant to
	// replace the version, could store of itself (see keep).
	whole    bool
	stored   int64
	writeErr error
	// closing: the last reference is gone and the spool is being sent and
	// closed (or Shutdown took it). done is closed once that is over.
	closing bool
	done    chan struct{}
}

func newOpenSpool(drID, sub string, spool vfs.Spool) *openSpool {
	return &openSpool{drID: drID, path: sub, spool: spool, refs: 1, done: make(chan struct{})}
}

// spoolAt returns the spool registered for the file at sub, nil when there
// is none. It may be closing.
func (f *FS) spoolAt(drID, sub string) *openSpool {
	f.mu.Lock()
	defer f.mu.Unlock()

	return f.spools[spoolKey{drID, sub}]
}

// liveSpoolAt is spoolAt, waiting for a spool that is closing to be gone
// (its content then is at the API): the caller sees either a live spool or
// the file as the API holds it.
func (f *FS) liveSpoolAt(ctx context.Context, drID, sub string) *openSpool {
	for {
		f.mu.Lock()
		sp := f.spools[spoolKey{drID, sub}]
		closing := sp != nil && sp.closing
		f.mu.Unlock()
		if !closing {
			return sp
		}
		select {
		case <-sp.done:
		case <-ctx.Done():
			return nil
		}
	}
}

// pin takes a reference on sp, the spool a resolution found at sub: errStale
// when it is closing or no longer the one registered there. The reference
// is dropped with dropRef.
func (f *FS) pin(sp *openSpool, sub string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closing {
		return errGoingAway
	}
	if sp.closing || f.spools[spoolKey{sp.drID, sub}] != sp {
		return errStale
	}
	sp.refs++

	return nil
}

// joinSpool returns the spool of the file t names, with one more reference:
//
//   - t.sp set (the resolution found one): that spool, pinned;
//   - otherwise a spool another open registered since, unless excl (then
//     ErrExist);
//   - otherwise a new one: on t.node, or pending (no node, the file is only
//     created by its first flush) when create. Only Create opens a pending
//     spool: an open that lost the spool it found must not make a new empty
//     file of it.
//
// truncate empties the spool. errStale: resolve again.
func (f *FS) joinSpool(ctx context.Context, t target, truncate, create, excl bool) (*openSpool, error) {
	if t.sp != nil {
		if err := f.pin(t.sp, t.sub); err != nil {
			return nil, err
		}

		return t.sp, f.truncateJoined(t.sp, truncate)
	}
	if sp, err := f.joinRegistered(ctx, t, excl); sp != nil || err != nil {
		if err != nil {
			return nil, err
		}

		return sp, f.truncateJoined(sp, truncate)
	}
	var existing *vfs.Node
	if !create {
		existing = &t.node
	}
	spool, err := f.tree.OpenSpool(ctx, t.drID, t.sub, existing, truncate)
	if err != nil {
		return nil, fmt.Errorf("open spool: %w", err)
	}
	key := spoolKey{t.drID, t.sub}
	f.mu.Lock()
	switch cur := f.spools[key]; {
	case f.closing:
		err = errGoingAway
	case cur != nil && excl:
		err = vfs.ErrExist
	case cur != nil:
		err = errStale
	}
	if err != nil {
		f.mu.Unlock()
		_ = spool.Close()

		return nil, err
	}
	sp := newOpenSpool(t.drID, t.sub, spool)
	sp.whole = create || truncate
	f.spools[key] = sp
	f.mu.Unlock()

	return sp, nil
}

// joinRegistered returns the spool registered at t.sub since t was resolved,
// with one more reference; nil and no error when there is none.
func (f *FS) joinRegistered(ctx context.Context, t target, excl bool) (*openSpool, error) {
	f.mu.Lock()
	if f.closing {
		f.mu.Unlock()

		return nil, errGoingAway
	}
	cur := f.spools[spoolKey{t.drID, t.sub}]
	switch {
	case cur == nil:
		f.mu.Unlock()

		return nil, nil
	case excl:
		f.mu.Unlock()

		return nil, vfs.ErrExist
	case cur.closing:
		f.mu.Unlock()
		select {
		case <-cur.done:
		case <-ctx.Done():
		}

		return nil, errStale
	}
	cur.refs++
	f.mu.Unlock()

	return cur, nil
}

// truncateJoined empties a spool an open with O_TRUNC joined. On failure the
// reference it took is dropped.
func (f *FS) truncateJoined(sp *openSpool, truncate bool) error {
	if !truncate {
		return nil
	}
	if err := f.truncateSpool(sp, 0); err != nil {
		_ = f.dropRef(f.ctx, sp)

		return fmt.Errorf("truncate: %w", err)
	}

	return nil
}

// dropRef drops one reference on sp. The last one sends what the spool
// holds (unless it was unlinked) and closes it: the error is the one of that
// upload. A spool Shutdown took is left to it.
func (f *FS) dropRef(ctx context.Context, sp *openSpool) error {
	f.mu.Lock()
	sp.refs--
	if sp.refs > 0 || sp.closing {
		f.mu.Unlock()

		return nil
	}
	sp.closing = true
	f.mu.Unlock()

	err := f.sendAndClose(ctx, sp, "release")
	f.forget(sp)

	return err
}

// forget unregisters sp once it is closed and wakes those waiting for it.
func (f *FS) forget(sp *openSpool) {
	f.mu.Lock()
	key := spoolKey{sp.drID, sp.path}
	if f.spools[key] == sp {
		delete(f.spools, key)
	}
	f.mu.Unlock()
	close(sp.done)
}

// send flushes the spool when it is dirty (an unlinked spool never is). A
// local file is never sent, nor one a failed write left incomplete: the
// version at the API is worth more.
func (f *FS) send(ctx context.Context, sp *openSpool) error {
	f.mu.Lock()
	local, incomplete, writeErr := sp.local, len(sp.missing) > 0, sp.writeErr
	f.mu.Unlock()
	if local || !sp.spool.Dirty() {
		return nil
	}
	if incomplete {
		return fmt.Errorf("part of the file could not be written: %w", writeErr)
	}
	if _, err := sp.spool.Flush(ctx); err != nil {
		return fmt.Errorf("flush: %w", err)
	}

	return nil
}

// sendAndClose sends what sp holds and closes it. A file that could not be
// sent is kept on this machine (Options.Keep). A failure is logged with IDs
// and an errno name only.
func (f *FS) sendAndClose(ctx context.Context, sp *openSpool, when string) error {
	err := f.send(ctx, sp)
	if err == nil || !sp.spool.Dirty() {
		// Not dirty after a failure: a flush that ran beside sent it.
		_ = sp.spool.Close()

		return nil
	}
	node, _ := sp.spool.Node()
	if f.opts.Keep == nil {
		_ = sp.spool.Close()
		f.logf("a file could not be sent at %s, its changes are lost: dataroom %s, node %s: %s",
			when, sp.drID, node.ID, f.errno(err))
	} else {
		out := f.keep(sp)
		f.logf("a file could not be sent at %s, %s: dataroom %s, node %s: %s", when, out, sp.drID, node.ID, f.errno(err))
	}

	return fmt.Errorf("%w: %s", errUploadLost, f.errno(err))
}

// errUploadLost is the error of a spool that could not be sent at its
// release or at Shutdown.
var errUploadLost = errors.New("a file could not be sent")

// spoolsUnderLocked returns the spools of the files at or below sub, for a
// rename of sub. The caller holds f.mu.
func (f *FS) spoolsUnderLocked(drID, sub string) []*openSpool {
	var out []*openSpool
	for key, sp := range f.spools {
		if key.drID == drID && (key.path == sub || strings.HasPrefix(key.path, sub+"/")) {
			out = append(out, sp)
		}
	}

	return out
}

// Seal prepares an unmount that must not lose writes: when no file is open
// for writing (no spool, registered, unlinked or being sent), it refuses
// every new open for writing from then on and returns 0. Otherwise it
// changes nothing and returns the number of files open for writing: the
// caller reports the unmount refused (spec § 8.4). Local files do not count:
// nothing of them would be sent anyway.
func (f *FS) Seal() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	busy := f.busyLocked()
	if busy == 0 {
		f.closing = true
	}

	return busy
}

// Busy returns how many files are open for writing, as Seal counts them, and
// changes nothing.
func (f *FS) Busy() int {
	f.mu.Lock()
	defer f.mu.Unlock()

	return f.busyLocked()
}

// busyLocked counts the files open for writing. The caller holds f.mu.
func (f *FS) busyLocked() int {
	busy := make(map[*openSpool]bool)
	for _, sp := range f.spools {
		if !sp.local {
			busy[sp] = true
		}
	}
	for _, h := range f.handles {
		if h.sp != nil && !h.sp.local {
			busy[h.sp] = true
		}
	}

	return len(busy)
}

// Shutdown ends the filesystem: no new spool is opened from its start; the
// files still open are sent (their spools, dirty or pending) and closed,
// within ctx; the releases already sending are waited for, within ctx; then
// the requests still in flight are cancelled, and what they could not send is
// kept on this machine before Shutdown returns. Every handle is gone: a FUSE
// layer that still calls with one gets EBADF. It returns errUploadLost,
// with the errno name, when a file could not be sent, or the error of ctx
// when the uploads did not end in time.
func (f *FS) Shutdown(ctx context.Context) error {
	files, mine, theirs := f.takeAll()
	for _, file := range files {
		_ = file.Close()
	}
	var first error
	for _, sp := range mine {
		if err := f.sendAndClose(ctx, sp, "shutdown"); err != nil && first == nil {
			first = err
		}
		f.forget(sp)
	}
	var late []*openSpool
	for _, sp := range theirs {
		select {
		case <-sp.done:
		case <-ctx.Done():
			late = append(late, sp)
			if first == nil {
				first = fmt.Errorf("waiting for the uploads of the files closed: %w", ctx.Err())
			}
		}
	}
	f.cancel()
	// The process may end once this returns.
	giveUp := time.After(keepTimeout)
	for _, sp := range late {
		select {
		case <-sp.done:
		case <-giveUp:
			return first
		}
	}

	return first
}

// takeAll seals the filesystem and takes what Shutdown ends: the versions
// open for reading, the spools it sends itself (mine, marked closing), and
// those a release is already sending (theirs). The handles are forgotten.
func (f *FS) takeAll() (files []vfs.File, mine, theirs []*openSpool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closing = true
	take := func(sp *openSpool) {
		if sp.closing {
			theirs = append(theirs, sp)

			return
		}
		sp.closing = true
		mine = append(mine, sp)
	}
	for _, sp := range f.spools {
		take(sp)
	}
	for _, h := range f.handles {
		if h.file != nil {
			files = append(files, h.file)
		} else if h.sp.unlinked && !h.sp.closing {
			take(h.sp)
		}
	}
	f.handles = make(map[uint64]*handle)

	return files, mine, theirs
}
