package fusefs

import (
	"context"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/retyc/retyc-cli/core/vfs"
)

// Getpath returns p in the case of the names as stored: what a
// case-insensitive FUSE layer (WinFsp) asks to report the true name of a
// file opened under another case.
func (f *FS) Getpath(p string, _ uint64) (Errno, string) {
	t, err := f.resolve(f.ctx, p)
	if err != nil {
		return f.errno(err), ""
	}

	return OK, t.fullPath()
}

// Opendir checks that p is a folder. Directory handles carry nothing:
// Readdir lists the folder through the cache of the tree.
func (f *FS) Opendir(p string) (Errno, uint64) {
	t, err := f.resolve(f.ctx, p)
	switch {
	case err != nil:
		return f.errno(err), NoHandle
	case !t.isDir():
		return ENOTDIR, NoHandle
	}

	return OK, 0
}

// Releasedir releases what Opendir opened: nothing.
func (f *FS) Releasedir(_ string, _ uint64) Errno { return OK }

// Readdir lists the folder at p: the datarooms at the root, the nodes of a
// folder elsewhere, with the files being written there that the API does not
// hold yet. Every entry comes with its attributes (readdir-plus), so that
// the FUSE layer does not ask for them one by one. Symbolic links, and names
// that cannot be one path component, are left out.
//
// fill returns false when the buffer of the FUSE layer is full; the listing
// is given whole, with no offset, which every FUSE layer accepts.
func (f *FS) Readdir(p string, fill func(name string, st *Stat, ofst int64) bool, _ int64, _ uint64) Errno {
	ctx := f.ctx
	t, err := f.resolve(ctx, p)
	switch {
	case err != nil:
		return f.errno(err)
	case !t.isDir():
		return ENOTDIR
	}
	dot := Stat{Dir: true, Perm: dirPerm}
	if !fill(".", &dot, 0) || !fill("..", &dot, 0) {
		return OK
	}
	if t.kind == kindRoot {
		return f.readRoot(ctx, fill)
	}
	nodes, err := f.tree.ReadDir(ctx, t.drID, t.sub)
	if err != nil {
		return f.errno(err)
	}
	listed := make(map[string]bool, len(nodes))
	for _, n := range nodes {
		listed[n.Name] = true
		if n.Type == vfs.TypeSymlink || !f.validName(n.Name) {
			continue
		}
		st := nodeStat(n)
		if sp := f.spoolAt(t.drID, path.Join(t.sub, n.Name)); sp != nil {
			st = spoolStat(sp)
		}
		if !fill(n.Name, &st, 0) {
			return OK
		}
	}
	for _, pe := range f.pendingIn(t.drID, t.sub, listed) {
		st := spoolStat(pe.sp)
		if !fill(pe.name, &st, 0) {
			return OK
		}
	}

	return OK
}

// readRoot lists the datarooms.
func (f *FS) readRoot(ctx context.Context, fill func(name string, st *Stat, ofst int64) bool) Errno {
	list, err := f.tree.Datarooms(ctx)
	if err != nil {
		return f.errno(err)
	}
	for _, dr := range list {
		if !f.validName(dr.DisplayName) {
			continue
		}
		st := Stat{Dir: true, Perm: dirPerm}
		if !fill(dr.DisplayName, &st, 0) {
			break
		}
	}

	return OK
}

// pending is a file being written that a listing does not name.
type pending struct {
	name string
	sp   *openSpool
}

// pendingIn returns the files being written in the folder dir that listed
// does not name (the API does not hold them yet), sorted by name, with their
// spools as registered when it was called.
func (f *FS) pendingIn(drID, dir string, listed map[string]bool) []pending {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []pending
	for key, sp := range f.spools {
		parent, name := vfs.SplitPath(key.path)
		if key.drID == drID && parent == dir && !listed[name] {
			out = append(out, pending{name: name, sp: sp})
		}
	}
	slices.SortFunc(out, func(a, b pending) int { return strings.Compare(a.name, b.name) })

	return out
}

// Mkdir creates the folder at p.
func (f *FS) Mkdir(p string, _ uint32) Errno {
	ctx := f.ctx
	// A name taken in another case is taken: Windows would see one name.
	switch _, err := f.resolve(ctx, p); {
	case err == nil:
		return EEXIST
	case !errors.Is(err, vfs.ErrNotExist):
		return f.errno(err)
	}
	parent, name, e := f.resolveParent(ctx, p)
	if e != OK {
		return e
	}
	if e := f.writable(ctx, parent.drID); e != OK {
		return e
	}
	_, err := f.tree.Mkdir(ctx, parent.drID, path.Join(parent.sub, name))

	return f.errno(err)
}

// Rmdir removes the empty folder at p. A dataroom is never removed here.
func (f *FS) Rmdir(p string) Errno {
	ctx := f.ctx
	t, err := f.resolve(ctx, p)
	switch {
	case err != nil:
		return f.errno(err)
	case t.kind != kindNode:
		return EACCES
	case !t.isDir():
		return ENOTDIR
	}
	if e := f.writable(ctx, t.drID); e != OK {
		return e
	}
	f.mu.Lock()
	inside := len(f.spoolsUnderLocked(t.drID, t.sub)) > 0
	f.mu.Unlock()
	if inside {
		// Files being written, or local files, that the API does not hold.
		return ENOTEMPTY
	}

	return f.logged("rmdir", t.drID, f.errno(f.tree.Remove(ctx, t.drID, t.sub, false)))
}

// logged reports a failure of an operation whose result WinFsp does not
// pass on (a delete is made at the cleanup of a handle, which returns
// nothing), by dataroom ID and errno name, and returns e.
func (f *FS) logged(op, drID string, e Errno) Errno {
	if e != OK {
		f.logf("%s failed: dataroom %s: %s", op, drID, e)
	}

	return e
}

// Unlink removes the file at p. A file open for writing is removed at the
// API when it holds it, and its spool becomes a local file that its handles
// go on reading and writing and that nothing sends any more (vfs.Spool's
// Unlinked): Windows deletes a file on the cleanup of a handle, before its
// close, and a temporary file is often deleted while open.
func (f *FS) Unlink(p string) Errno {
	for range maxAttempts {
		e, err := f.unlink(p)
		if !errors.Is(err, errStale) {
			return e
		}
	}

	return f.logged("unlink", "", EBUSY)
}

// unlink is one attempt of Unlink; errStale asks for another.
func (f *FS) unlink(p string) (Errno, error) {
	ctx := f.ctx
	t, err := f.resolve(ctx, p)
	switch {
	case err != nil:
		return f.errno(err), nil
	case t.isDir():
		return EISDIR, nil
	}
	if e := f.writable(ctx, t.drID); e != OK {
		return e, nil
	}
	if t.sp == nil {
		return f.logged("unlink", t.drID, f.errno(f.tree.Remove(ctx, t.drID, t.sub, false))), nil
	}
	// Pinned, the spool cannot be closed (and its file created by its last
	// flush) before it is told it was unlinked: Unlinked cancels a flush in
	// flight, or deletes what one created.
	if err := f.pin(t.sp, t.sub); err != nil {
		return f.errno(err), err
	}
	defer func() { _ = f.dropRef(ctx, t.sp) }()
	if _, exists := t.sp.spool.Node(); exists {
		if err := f.tree.Remove(ctx, t.drID, t.sub, false); err != nil {
			return f.logged("unlink", t.drID, f.errno(err)), nil
		}
	}
	t.sp.spool.Unlinked()
	f.mu.Lock()
	t.sp.unlinked = true
	key := spoolKey{t.drID, t.sp.path}
	if f.spools[key] == t.sp {
		delete(f.spools, key)
	}
	wasLocal := t.sp.local
	t.sp.local = false
	f.mu.Unlock()
	if wasLocal {
		_ = f.dropRef(ctx, t.sp)
	}

	return OK, nil
}

// Rename renames or moves oldpath to newpath, replacing a file there (the
// FUSE layer refuses beforehand what the program asked not to replace). A
// destination that exists in another case is that file: it is the one
// replaced, under its stored name, unless it is the source itself (a change
// of case). A move to another dataroom is EXDEV: the API moves nodes inside
// a dataroom only. What Windows makes of EXDEV (Explorer copying then
// deleting, or reporting an error) is to be checked on Windows.
func (f *FS) Rename(oldpath, newpath string) Errno {
	for range maxAttempts {
		e, err := f.rename(oldpath, newpath)
		if !errors.Is(err, errStale) {
			return e
		}
	}

	return EBUSY
}

// rename is one attempt of Rename; errStale asks for another.
func (f *FS) rename(oldpath, newpath string) (Errno, error) {
	ctx := f.ctx
	src, err := f.resolve(ctx, oldpath)
	if err != nil {
		return f.errno(err), nil
	}
	if src.kind != kindNode {
		return EACCES, nil
	}
	parent, name, e := f.resolveParent(ctx, newpath)
	switch {
	case e != OK:
		return e, nil
	case parent.drID != src.drID:
		return EXDEV, nil
	}
	if e := f.writable(ctx, src.drID); e != OK {
		return e, nil
	}
	dst, held, err := f.renameDestination(ctx, src, newpath, path.Join(parent.sub, name))
	if err != nil {
		return f.errno(err), nil
	}
	if dst == src.sub {
		return OK, nil
	}
	if over := f.spoolAt(src.drID, dst); over != nil {
		f.mu.Lock()
		local := over.local
		f.mu.Unlock()
		if !local {
			// The destination is being written here: replacing it would
			// leave its handles writing a file that no longer exists.
			return EBUSY, nil
		}
		// A local file there is replaced, at no request.
		f.discardLocal(ctx, over)
	}
	if src.sp != nil {
		err := f.renameSpool(ctx, src, dst, held)
		if errors.Is(err, errStale) {
			return OK, err
		}

		return f.errno(err), nil
	}
	if err := f.tree.Rename(ctx, src.drID, src.sub, dst, true); err != nil {
		return f.errno(err), nil
	}
	f.moveSpools(src.drID, src.sub, dst)

	return OK, nil
}

// renameDestination returns the path a rename of src to newpath goes to:
// asked, the path of the parent as stored joined with the name as given;
// the stored path of a file that newpath names in another case, unless that
// file is src. held reports that the API holds a node at that path.
func (f *FS) renameDestination(ctx context.Context, src target, newpath, asked string) (string, bool, error) {
	dst, err := f.resolve(ctx, newpath)
	switch {
	case errors.Is(err, vfs.ErrNotExist):
		return asked, false, nil
	case err != nil:
		return "", false, err
	case dst.sub == src.sub || (dst.sp != nil && dst.sp == src.sp) ||
		(dst.node.ID != "" && dst.node.ID == src.node.ID):
		return asked, false, nil
	}
	held := dst.node.ID != ""
	if dst.sp != nil {
		_, held = dst.sp.spool.Node()
	}

	return dst.sub, held, nil
}

// renameSpool renames a file open for writing: at the API when it holds the
// file, then in the spool, which sends the file to its new path from then on
// (vfs.Spool's Rename does both with the flushes excluded). The spool is
// pinned meanwhile; it is registered under its new path only if it still is
// under its old one (not unlinked meanwhile).
func (f *FS) renameSpool(ctx context.Context, src target, dst string, held bool) error {
	sp := src.sp
	if err := f.pin(sp, src.sub); err != nil {
		return err
	}
	defer func() { _ = f.dropRef(ctx, sp) }()
	err := sp.spool.Rename(ctx, dst, func(exists bool) error {
		if !exists {
			return nil
		}

		return f.tree.Rename(ctx, src.drID, src.sub, dst, true)
	})
	if err != nil {
		return fmt.Errorf("rename: %w", err)
	}
	f.mu.Lock()
	old := spoolKey{src.drID, sp.path}
	sp.path = dst
	if f.spools[old] == sp {
		delete(f.spools, old)
		f.spools[spoolKey{src.drID, dst}] = sp
	}
	// A local file stays one under a local name the dataroom does not
	// hold. Under any other name, or over a node of the API, it becomes an
	// ordinary file, sent now (an editor saving through a temporary name).
	publish := sp.local && (held || !f.isLocal(path.Base(dst)))
	f.mu.Unlock()
	if publish {
		return f.publishLocal(ctx, sp, src.sub)
	}

	return nil
}

// moveSpools follows the move of the folder from to to: the files open for
// writing below it are sent to their new paths.
func (f *FS) moveSpools(drID, from, to string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, sp := range f.spoolsUnderLocked(drID, from) {
		delete(f.spools, spoolKey{drID, sp.path})
		sp.path = to + sp.path[len(from):]
		sp.spool.SetPath(sp.path)
		f.spools[spoolKey{drID, sp.path}] = sp
	}
}

// Utimens sets the modification time of a file (tmsp[1]; tmsp[0], the
// access time, is not kept). A file open for writing has it set in its
// spool; a folder, a dataroom or the root keep theirs, and the call succeeds:
// Windows sets the times of what it copies, and failing it fails the copy.
func (f *FS) Utimens(p string, tmsp []time.Time) Errno {
	if len(tmsp) < 2 {
		return OK
	}
	for range maxAttempts {
		e, err := f.utimens(p, tmsp[1])
		if !errors.Is(err, errStale) {
			return e
		}
	}

	return EBUSY
}

// utimens is one attempt of Utimens; errStale asks for another: the spool was
// closed meanwhile, and the file is at the API, dated there.
func (f *FS) utimens(p string, mtime time.Time) (Errno, error) {
	ctx := f.ctx
	t, err := f.resolve(ctx, p)
	switch {
	case err != nil:
		return f.errno(err), nil
	case t.isDir():
		return OK, nil
	}
	if e := f.writable(ctx, t.drID); e != OK {
		return e, nil
	}
	if t.sp == nil {
		return f.errno(f.tree.SetModTime(ctx, t.drID, t.sub, mtime)), nil
	}
	if err := f.pin(t.sp, t.sub); err != nil {
		return f.errno(err), err
	}
	err = t.sp.spool.SetModTime(ctx, mtime)
	_ = f.dropRef(ctx, t.sp)

	return f.errno(err), nil
}

// Chmod does nothing: modes are not presented (see filePerm). It succeeds,
// so that a copy that carries modes does not fail.
func (f *FS) Chmod(_ string, _ uint32) Errno { return OK }

// Chown does nothing: every file belongs to the user who mounted.
func (f *FS) Chown(_ string, _, _ uint32) Errno { return OK }

// Access lets everything through: the API decides each operation.
func (f *FS) Access(_ string, _ uint32) Errno { return OK }

// The volume presented when there is no quota to tell: Windows refuses to
// copy a file larger than the free space a volume reports, and the root is
// not one dataroom.
const (
	statfsBlockSize   = 4096
	nominalVolumeSize = 1 << 50 // 1 PiB
	maxNameLength     = 255
)

// Statfs reports the volume: the storage counters of the dataroom of p when
// the API has them (vfs.FS.Quota), a nominal volume otherwise. WinFsp asks
// for the root, so the drive shows the nominal volume.
func (f *FS) Statfs(p string, st *Statfs) Errno {
	*st = Statfs{
		BlockSize: statfsBlockSize, NameMax: maxNameLength,
		Blocks: nominalVolumeSize / statfsBlockSize, BlocksFree: nominalVolumeSize / statfsBlockSize,
	}
	t, err := f.resolve(f.ctx, p)
	if err != nil {
		if errors.Is(err, vfs.ErrNotExist) {
			return ENOENT
		}

		return OK
	}
	if t.kind == kindRoot {
		return OK
	}
	used, free, ok := f.tree.Quota(f.ctx, t.drID)
	if !ok || used < 0 || free < 0 {
		return OK
	}
	// Each fits an int64: their sum may not, but fits a uint64.
	st.Blocks = (uint64(used) + uint64(free)) / statfsBlockSize
	st.BlocksFree = uint64(free) / statfsBlockSize

	return OK
}
