package fusefs

import (
	"errors"
	"io"
	"path"

	"github.com/retyc/retyc-cli/core/vfs"
)

// handle is an open file.
type handle struct {
	drID string
	// sub is the path the handle was opened on (not updated by renames):
	// where Getattr looks for a spool a handle that reads a version shares
	// its file with.
	sub string
	// Exactly one of file and sp is set: file reads one version, sp is the
	// spool of a file open for writing.
	file vfs.File
	sp   *openSpool
	// writable: opened for writing; appends: with O_APPEND.
	writable, appends bool
}

// maxHandles caps the files open at once: far more than programs open, few
// enough for a program that leaks them not to exhaust the memory.
const maxHandles = 16384

// full reports whether no more file may be opened. It is asked before an open
// has any effect; opens running together may go a little over.
func (f *FS) full() bool {
	f.mu.Lock()
	defer f.mu.Unlock()

	return len(f.handles) >= maxHandles
}

// addHandle registers h and returns its number.
func (f *FS) addHandle(h *handle) uint64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.nextFH++
	f.handles[f.nextFH] = h

	return f.nextFH
}

// handleOf returns the handle fh, nil when there is none.
func (f *FS) handleOf(fh uint64) *handle {
	f.mu.Lock()
	defer f.mu.Unlock()

	return f.handles[fh]
}

// Open opens the file at p. Opened for writing, or with O_TRUNC, it gets the
// spool of the file; opened for reading, the spool when the file is being
// written here, otherwise the version the file has now (close-to-open: the
// node is looked up at each open).
func (f *FS) Open(p string, flags int) (Errno, uint64) {
	if f.full() {
		return EMFILE, NoHandle
	}
	for range maxAttempts {
		e, fh, err := f.open(p, flags)
		if !errors.Is(err, errStale) {
			return e, fh
		}
	}

	return EBUSY, NoHandle
}

// open is one attempt of Open; errStale asks for another.
func (f *FS) open(p string, flags int) (Errno, uint64, error) {
	ctx := f.ctx
	t, err := f.resolve(ctx, p)
	if err != nil {
		return f.errno(err), NoHandle, err
	}
	if t.isDir() {
		return EISDIR, NoHandle, nil
	}
	write := flags&(FlagWrite|FlagTrunc) != 0
	if write {
		if e := f.writable(ctx, t.drID); e != OK {
			return e, NoHandle, nil
		}
	}
	if write || t.sp != nil {
		sp, err := f.joinSpool(ctx, t, flags&FlagTrunc != 0, false, false)
		if err != nil {
			return f.errno(err), NoHandle, err
		}

		return OK, f.addHandle(&handle{
			drID: t.drID, sub: t.sub, sp: sp, writable: flags&FlagWrite != 0, appends: flags&FlagAppend != 0,
		}), nil
	}
	file, err := f.tree.Open(ctx, t.drID, t.node)
	if err != nil {
		return f.errno(err), NoHandle, nil
	}

	return OK, f.addHandle(&handle{drID: t.drID, sub: t.sub, file: file}), nil
}

// Create creates the file at p and opens it for writing. Nothing is sent to
// the API before the file is flushed: until then it exists in its spool only
// (a pending spool), which Getattr, Readdir and Open answer from. A name that
// exists, in any case, is opened and emptied, unless FlagExcl (EEXIST, which
// is what WinFsp asks: O_CREAT|O_EXCL; of two creations racing, one wins).
func (f *FS) Create(p string, flags int, _ uint32) (Errno, uint64) {
	if f.full() {
		return EMFILE, NoHandle
	}
	for range maxAttempts {
		e, fh, err := f.create(p, flags)
		if !errors.Is(err, errStale) {
			return e, fh
		}
	}

	return EBUSY, NoHandle
}

// create is one attempt of Create; errStale asks for another.
func (f *FS) create(p string, flags int) (Errno, uint64, error) {
	ctx := f.ctx
	t, err := f.resolve(ctx, p)
	switch {
	case err == nil && (flags&FlagExcl != 0 || t.isDir()):
		return EEXIST, NoHandle, nil
	case err == nil:
		return f.open(p, flags|FlagWrite|FlagTrunc)
	case !errors.Is(err, vfs.ErrNotExist):
		return f.errno(err), NoHandle, nil
	}
	parent, name, e := f.resolveParent(ctx, p)
	if e != OK {
		return e, NoHandle, nil
	}
	if e := f.writable(ctx, parent.drID); e != OK {
		return e, NoHandle, nil
	}
	t = target{kind: kindNode, drID: parent.drID, drName: parent.drName, sub: path.Join(parent.sub, name)}
	sp, err := f.joinSpool(ctx, t, true, true, flags&FlagExcl != 0)
	if err != nil {
		return f.errno(err), NoHandle, err
	}
	if f.isLocal(name) {
		f.makeLocal(sp)
	}

	return OK, f.addHandle(&handle{
		drID: t.drID, sub: t.sub, sp: sp, writable: true, appends: flags&FlagAppend != 0,
	}), nil
}

// Read reads from the handle at ofst and returns the number of bytes read,
// or a negative errno.
func (f *FS) Read(_ string, buff []byte, ofst int64, fh uint64) int {
	h := f.handleOf(fh)
	if h == nil {
		return -int(EBADF)
	}
	var n int
	var err error
	if h.sp != nil {
		n, err = h.sp.spool.ReadAt(buff, ofst)
	} else {
		n, err = h.file.ReadAtContext(f.ctx, buff, ofst)
	}
	if err != nil && !errors.Is(err, io.EOF) {
		return -int(f.errno(err))
	}

	return n
}

// Write writes to the spool of the handle and returns the number of bytes
// written, or a negative errno. Nothing goes to the API before a flush. A
// write stored in part only (a full disk) is an error, not a short count: few
// programs on Windows look at the count. The file is not sent while something
// of it is missing (see noteWrite).
func (f *FS) Write(_ string, buff []byte, ofst int64, fh uint64) int {
	h := f.handleOf(fh)
	if h == nil || h.sp == nil || !h.writable {
		return -int(EBADF)
	}
	if h.appends {
		ofst = h.sp.spool.Size()
	}
	n, err := h.sp.spool.WriteAt(buff, ofst)
	f.noteWrite(h.sp, ofst, n, len(buff), err)
	if err != nil {
		return -int(f.errno(err))
	}

	return n
}

// Flush is the close of one handle: a handle that writes sends the spool
// when it has something to send, and the error is the one of the upload. A
// handle that reads sends nothing: closing it must not store a version of
// what another handle is still writing.
func (f *FS) Flush(_ string, fh uint64) Errno {
	h := f.handleOf(fh)
	if h == nil {
		return EBADF
	}
	if h.sp == nil || !h.writable {
		return OK
	}
	e := f.errno(f.send(f.ctx, h.sp))
	if e != OK {
		// WinFsp flushes from Close, whose result no program sees.
		node, _ := h.sp.spool.Node()
		f.logf("a file could not be sent at its close: dataroom %s, node %q: %s", h.drID, node.ID, e)
	}

	return e
}

// Fsync sends the spool of a handle that writes, like Flush.
func (f *FS) Fsync(p string, _ bool, fh uint64) Errno {
	return f.Flush(p, fh)
}

// Release closes the handle. The release of the last handle on a spool sends
// what is left to send, which a failed flush left, then closes it: a failure
// then is lost for the program, which closed the file already, and is
// reported through Options.Logf.
func (f *FS) Release(_ string, fh uint64) Errno {
	f.mu.Lock()
	h := f.handles[fh]
	delete(f.handles, fh)
	f.mu.Unlock()
	if h == nil {
		return EBADF
	}
	if h.file != nil {
		_ = h.file.Close()

		return OK
	}
	_ = f.dropRef(f.ctx, h.sp)

	return OK
}

// Getattr returns the attributes of the file at p, or of the handle fh: a
// file being written is answered from its spool (its size grows as it is
// written, the API knows nothing of it yet).
func (f *FS) Getattr(p string, st *Stat, fh uint64) Errno {
	if fh != NoHandle {
		if h := f.handleOf(fh); h != nil {
			switch sp := f.spoolAt(h.drID, h.sub); {
			case h.sp != nil:
				*st = spoolStat(h.sp)
			case sp != nil:
				// WinFsp keeps one set of attributes per file: a handle
				// that reads a version answers with the file as it is
				// being written.
				*st = spoolStat(sp)
			default:
				*st = nodeStat(h.file.Node())
			}

			return OK
		}
	}
	t, err := f.resolve(f.ctx, p)
	if err != nil {
		return f.errno(err)
	}
	*st = targetStat(t)

	return OK
}

// The permission bits presented: the owner only (the user who mounted,
// uid=-1 on WinFsp), so that the security descriptor WinFsp derives from
// them grants nothing to the group or to Everyone. The execute bit is kept
// on files: Windows maps it to the right to run a program. A stored POSIX
// mode is not presented: a file stored 0444 by a Linux client would refuse
// writes the API accepts.
const (
	dirPerm  = 0o700
	filePerm = 0o700
)

func targetStat(t target) Stat {
	switch {
	case t.sp != nil:
		return spoolStat(t.sp)
	case t.kind == kindNode:
		return nodeStat(t.node)
	}

	return Stat{Dir: true, Perm: dirPerm}
}

func nodeStat(n vfs.Node) Stat {
	st := Stat{Perm: filePerm, Size: max(n.Size, 0), Mtime: n.ModTime, Birthtime: n.CreatedAt}
	if n.Type == vfs.TypeDir {
		st.Dir, st.Perm, st.Size = true, dirPerm, 0
	}
	if st.Birthtime.IsZero() {
		st.Birthtime = st.Mtime
	}

	return st
}

func spoolStat(sp *openSpool) Stat {
	st := Stat{Perm: filePerm, Size: sp.spool.Size(), Mtime: sp.spool.ModTime()}
	node, exists := sp.spool.Node()
	st.Birthtime = st.Mtime
	if exists && !node.CreatedAt.IsZero() {
		st.Birthtime = node.CreatedAt
	}

	return st
}

// Truncate sets the size of the file: of the spool of the handle fh, or of
// the file at p. A file open for writing is truncated in its spool, which its
// handles send; one that is not is truncated in a spool of its own, sent at
// once (a new version), unless it has the size asked.
func (f *FS) Truncate(p string, size int64, fh uint64) Errno {
	if fh != NoHandle {
		if h := f.handleOf(fh); h != nil && h.sp != nil {
			if !h.writable {
				return EBADF
			}

			return f.errno(f.truncateSpool(h.sp, size))
		}
	}
	for range maxAttempts {
		e, err := f.truncate(p, size)
		if !errors.Is(err, errStale) {
			return e
		}
	}

	return EBUSY
}

// truncate is one attempt of a Truncate by path; errStale asks for another.
func (f *FS) truncate(p string, size int64) (Errno, error) {
	ctx := f.ctx
	t, err := f.resolve(ctx, p)
	switch {
	case err != nil:
		return f.errno(err), nil
	case t.isDir():
		return EISDIR, nil
	case t.sp == nil && t.node.Size == size:
		return OK, nil
	}
	if e := f.writable(ctx, t.drID); e != OK {
		return e, nil
	}
	sp, err := f.joinSpool(ctx, t, size == 0, false, false)
	if err != nil {
		return f.errno(err), err
	}
	if err := f.truncateSpool(sp, size); err != nil {
		_ = f.dropRef(ctx, sp)

		return f.errno(err), nil
	}

	return f.errno(f.dropRef(ctx, sp)), nil
}
