package fusefs

import (
	"context"
	"errors"
	"path"
	"strings"
	"time"

	"github.com/retyc/retyc-cli/core/api"
	"github.com/retyc/retyc-cli/core/vfs"

	"github.com/retyc/retyc-desktop/internal/winname"
)

// kind tells what a path names.
type kind int

const (
	// kindRoot: "/", the folder of the datarooms.
	kindRoot kind = iota
	// kindDataroom: "/<dataroom>", the root of a dataroom.
	kindDataroom
	// kindNode: "/<dataroom>/...", a node of a dataroom, or a file being
	// written there that the API does not hold yet (a pending spool).
	kindNode
)

// target is a path resolved.
type target struct {
	kind kind
	// drID and drName are the dataroom and the display name it is presented
	// under; empty for the root.
	drID, drName string
	// sub is the path inside the dataroom, as the tree names it (the case of
	// the names as stored): "/" for the dataroom root.
	sub string
	// node is the node at sub, for kindNode. A pending spool has none: sp is
	// set and node is zero.
	node vfs.Node
	sp   *openSpool
}

// isDir reports whether the target is a folder.
func (t target) isDir() bool {
	return t.kind != kindNode || (t.sp == nil && t.node.Type == vfs.TypeDir)
}

// fullPath is the mount path of the target, in the case of the names as
// stored (see Getpath).
func (t target) fullPath() string {
	if t.kind == kindRoot {
		return "/"
	}
	if t.sub == "/" {
		return "/" + t.drName
	}

	return "/" + t.drName + t.sub
}

// splitMount splits a mount path into its components; "/" has none.
func splitMount(p string) []string {
	p = path.Clean("/" + p)
	if p == "/" {
		return nil
	}

	return strings.Split(p[1:], "/")
}

// validName reports whether name can be presented as one path component.
// A name with a slash would be an unreachable entry (the WebDAV adapter skips
// it too). The characters Windows reserves (\ : * ? " < > |) are not
// refused: the FUSE layer of WinFsp maps them to the private use area and
// back. No system has a NUL in a name: the FUSE layer would cut the name
// there, and show another one. See Options.WindowsNames for the rest.
func (f *FS) validName(name string) bool {
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\x00") {
		return false
	}

	return !f.opts.WindowsNames ||
		!winname.IsDevice(name) && strings.IndexFunc(name, func(r rune) bool { return r < ' ' }) < 0
}

// resolve resolves the mount path p.
//
// Names are matched as given first, then without regard to case (see
// foldResolve): Windows programs expect a case-insensitive filesystem, and
// the API names are case-sensitive. A file being written through this mount
// is found from its spool, ahead of the API, which may not hold it yet.
func (f *FS) resolve(ctx context.Context, p string) (target, error) {
	comps := splitMount(p)
	if len(comps) == 0 {
		return target{kind: kindRoot}, nil
	}
	for _, comp := range comps {
		if !f.validName(comp) {
			// Not listed, so not there.
			return target{}, vfs.ErrNotExist
		}
	}
	drID, drName, err := f.dataroom(ctx, comps[0])
	if err != nil {
		return target{}, err
	}
	t := target{kind: kindDataroom, drID: drID, drName: drName, sub: "/"}
	if len(comps) == 1 {
		return t, nil
	}
	t.kind = kindNode
	t.sub = "/" + strings.Join(comps[1:], "/")
	if sp := f.liveSpoolAt(ctx, drID, t.sub); sp != nil {
		return f.spoolTarget(t, sp), nil
	}
	parent, name := vfs.SplitPath(t.sub)
	node, err := f.tree.Lookup(ctx, drID, parent, name)
	switch {
	case err == nil:
		t.node = node

		return t, nil
	case !errors.Is(err, vfs.ErrNotExist):
		return target{}, err
	}

	return f.foldResolve(ctx, t, comps[1:])
}

// spoolTarget is t answered from the spool sp: the node the API holds of it,
// or none for a pending file.
func (f *FS) spoolTarget(t target, sp *openSpool) target {
	t.sp = sp
	f.mu.Lock()
	t.sub = sp.path
	f.mu.Unlock()
	if node, exists := sp.spool.Node(); exists {
		t.node = node
	}

	return t
}

// foldResolve resolves the components of t inside its dataroom one by one,
// each matched as given, else to the first name of its folder equal to it
// without regard to case. It costs a listing of each folder whose name was
// not found as given (cached by the tree for its TTL): it only runs once the
// name as given is known to be missing.
func (f *FS) foldResolve(ctx context.Context, t target, comps []string) (target, error) {
	cur := "/"
	var node vfs.Node
	for i, comp := range comps {
		if i > 0 && node.Type != vfs.TypeDir {
			return target{}, vfs.ErrNotDir
		}
		n, err := f.tree.Lookup(ctx, t.drID, cur, comp)
		if errors.Is(err, vfs.ErrNotExist) {
			n, err = f.foldLookup(ctx, t.drID, cur, comp)
		}
		if err != nil {
			return target{}, err
		}
		node = n
		cur = path.Join(cur, n.Name)
	}
	t.sub, t.node = cur, node
	if sp := f.liveSpoolAt(ctx, t.drID, cur); sp != nil {
		return f.spoolTarget(t, sp), nil
	}

	return t, nil
}

// foldLookup finds name in the folder dir without regard to case: in its
// listing, then among the files being written there.
func (f *FS) foldLookup(ctx context.Context, drID, dir, name string) (vfs.Node, error) {
	nodes, err := f.tree.ReadDir(ctx, drID, dir)
	if err != nil {
		return vfs.Node{}, err
	}
	for _, n := range nodes {
		if n.Type != vfs.TypeSymlink && f.validName(n.Name) && strings.EqualFold(n.Name, name) {
			return n, nil
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	for key, sp := range f.spools {
		if key.drID == drID && strings.EqualFold(key.path, path.Join(dir, name)) {
			_, base := vfs.SplitPath(sp.path)

			return vfs.Node{Name: base, Type: vfs.TypeFile}, nil
		}
	}

	return vfs.Node{}, vfs.ErrNotExist
}

// dataroom resolves the first component of a path: the display name of a
// dataroom, as given, else without regard to case.
func (f *FS) dataroom(ctx context.Context, name string) (id, displayName string, err error) {
	id, err = f.tree.DataroomByName(ctx, name)
	if err == nil {
		return id, name, nil
	}
	if !errors.Is(err, vfs.ErrNotExist) {
		return "", "", err
	}
	list, err := f.tree.Datarooms(ctx)
	if err != nil {
		return "", "", err
	}
	for _, dr := range list {
		if f.validName(dr.DisplayName) && strings.EqualFold(dr.DisplayName, name) {
			return dr.ID, dr.DisplayName, nil
		}
	}

	return "", "", vfs.ErrNotExist
}

// resolveParent resolves the folder that is to hold the last component of p,
// and returns that component as given: what Create, Mkdir and the
// destination of Rename name. The root holds datarooms only, which this
// mount does not create: EACCES.
func (f *FS) resolveParent(ctx context.Context, p string) (target, string, Errno) {
	comps := splitMount(p)
	if len(comps) < 2 {
		return target{}, "", EACCES
	}
	name := comps[len(comps)-1]
	if !f.validName(name) {
		return target{}, "", EINVAL
	}
	parent, err := f.resolve(ctx, "/"+strings.Join(comps[:len(comps)-1], "/"))
	if err != nil {
		return target{}, "", f.errno(err)
	}
	if !parent.isDir() {
		return target{}, "", ENOTDIR
	}

	return parent, name, OK
}

// accessCache keeps, per dataroom, whether the user may write in it.
type accessCache struct {
	entries map[string]accessEntry
}

type accessEntry struct {
	access vfs.Access
	at     time.Time
}

// writable checks that the user may write in the dataroom before a write is
// started: a write on Windows is only sent when its file is closed, whose
// error no program sees, so a refusal must come at the open. A viewer is
// EACCES ("access denied"), a dataroom whose owner's plan refuses writes
// EROFS ("write protected"). The answer is kept for Options.AccessTTL. When
// the API cannot tell, the write goes on and the API decides.
func (f *FS) writable(ctx context.Context, drID string) Errno {
	if f.opts.ReadOnly {
		return EROFS
	}
	now := f.opts.Now()
	f.mu.Lock()
	e, ok := f.access.entries[drID]
	f.mu.Unlock()
	if !ok || now.Sub(e.at) >= f.opts.AccessTTL {
		a, err := f.tree.Access(ctx, drID)
		if err != nil {
			f.logf("the access of dataroom %s could not be read, writes are let through: %s", drID, f.errno(err))

			return OK
		}
		e = accessEntry{access: a, at: now}
		f.mu.Lock()
		f.access.entries[drID] = e
		f.mu.Unlock()
	}
	switch {
	case !e.access.ReadOnly:
		return OK
	case e.access.Role == api.RoleViewer:
		return EACCES
	default:
		return EROFS
	}
}
