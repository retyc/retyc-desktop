// Package fusefs is the platform-neutral filesystem the FUSE mounts of the
// agent serve: a path-based adapter over core/vfs of retyc-cli, shaped after
// the FileSystemInterface of cgofuse (one method per FUSE operation, paths in
// the POSIX form, file handles as integers) without importing it, so that it
// builds and is tested anywhere. Package winfsp is the thin glue that hands
// it to cgofuse on Windows.
//
// The tree it presents is the one of the WebDAV adapter of retyc-cli
// (pkg/dav), less its "dataroom" section: the root holds one folder per
// dataroom, named after its display name (vfs.DataroomInfo.DisplayName,
// unique), and each folder is the tree of that dataroom.
//
// Behaviour rules, those of the Linux driver of retyc-cli (pkg/retycfs):
//
//   - no data cache: a file open for reading reads its version through a
//     vfs.File, which holds two chunks at most and nothing on disk;
//   - every write goes through a vfs.Spool: one per open file, shared by the
//     handles that write it, sent as a new version when a writing handle is
//     flushed and, if still dirty, when the last handle is released;
//   - one errno table (errno.go);
//   - nothing of a name reaches the logs: dataroom, node and version IDs,
//     and errno names, only.
package fusefs

import (
	"context"
	"sync"
	"time"

	"github.com/retyc/retyc-cli/core/vfs"

	"github.com/retyc/retyc-desktop/internal/unsent"
)

// Options configures an FS.
type Options struct {
	// Logf receives what the FS has to tell its operator: an upload that
	// failed at release, a refusal it could not check. Messages name
	// datarooms, nodes and versions by ID and errors by errno name, never a
	// file or a dataroom by its name. nil discards them.
	Logf func(format string, args ...any)
	// AccessTTL is how long the answer to "may the user write in this
	// dataroom" is kept; zero means a minute.
	AccessTTL time.Duration
	// Now replaces time.Now, for tests.
	Now func() time.Time
	// ReadOnly refuses every change (EROFS): the mount is read only
	// (mount.read_only).
	ReadOnly bool
	// LocalFiles are glob patterns (path.Match) on the name of a file
	// (mount.local_files): a file created under such a name is a local file,
	// kept in its spool and never sent to the API, until it is removed, the
	// mount ends, or it is renamed to a name that matches no pattern (it is
	// sent then). Editors' swap and lock files are the use. The match
	// ignores case, as Windows names do.
	LocalFiles []string
	// OnAuthError is called when an operation meets a refusal of the login
	// or of the account (401, 403, a refresh refused) or a decryption that
	// found no identity: the key or the login may have changed (spec
	// § 8.3). It must return quickly. nil ignores them.
	OnAuthError func()
	// Keep keeps on this machine a file that could not be sent at its last
	// close or at Shutdown, and tells what became of it: the spool is left as
	// it is if unsent.Held or unsent.Exposed. nil keeps nothing, and the
	// changes are lost.
	Keep func(unsent.File) unsent.Outcome
	// WindowsNames leaves out the names Windows cannot open (control
	// characters, devices such as NUL or COM1) and refuses to create them.
	// The other systems show them.
	WindowsNames bool
}

// Open flags, as the glue translates them from those of its FUSE layer.
const (
	// FlagWrite: opened for writing (O_WRONLY or O_RDWR).
	FlagWrite = 1 << iota
	// FlagAppend: writes go to the end of the file (O_APPEND).
	FlagAppend
	// FlagTrunc: the file starts empty (O_TRUNC).
	FlagTrunc
	// FlagExcl: Create fails when the name exists (O_EXCL).
	FlagExcl
)

// NoHandle is the file handle of an operation made on a path alone: the
// value cgofuse passes when there is no fuse_file_info.
const NoHandle = ^uint64(0)

// Stat is the attributes of a file or folder, which the glue copies into the
// stat structure of its FUSE layer.
type Stat struct {
	Dir bool
	// Perm is the permission bits (dirPerm for a folder, filePerm for a file).
	Perm uint32
	Size int64
	// Mtime is the modification time; Birthtime the creation time, Mtime
	// when unknown.
	Mtime, Birthtime time.Time
}

// Statfs is the volume information, in blocks of BlockSize bytes.
type Statfs struct {
	BlockSize  uint64
	Blocks     uint64
	BlocksFree uint64
	NameMax    uint64
}

// FS is the filesystem. It is safe for concurrent use: a FUSE layer calls it
// from several threads.
type FS struct {
	tree boundedTree
	opts Options
	// ctx is the context of every request to the API: it ends with Shutdown.
	ctx    context.Context
	cancel context.CancelFunc

	mu      sync.Mutex
	handles map[uint64]*handle
	nextFH  uint64
	// spools are the files open for writing, by dataroom and path (see
	// openSpool).
	spools map[spoolKey]*openSpool
	// closing is set by Shutdown: no new spool is opened.
	closing bool

	access accessCache
}

// New returns the filesystem of tree. tree must have been built with
// vfs.Options.HideSymlinks: the mount presents no symbolic link. The FS does
// not own tree: whoever built it closes it, after Shutdown.
func New(tree *vfs.FS, opts Options) *FS {
	if opts.AccessTTL == 0 {
		opts.AccessTTL = time.Minute
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	ctx, cancel := context.WithCancel(context.Background())

	return &FS{
		tree:    boundedTree{tree},
		opts:    opts,
		ctx:     ctx,
		cancel:  cancel,
		handles: make(map[uint64]*handle),
		spools:  make(map[spoolKey]*openSpool),
		access:  accessCache{entries: make(map[string]accessEntry)},
	}
}

// logf reports through Options.Logf.
func (f *FS) logf(format string, args ...any) {
	if f.opts.Logf != nil {
		f.opts.Logf(format, args...)
	}
}

// TreeOptions returns opts with what the FS needs of its tree: no symbolic
// links (Windows would need a privilege to follow them, and the WebDAV
// adapter presents none either), and the negative cache every front end
// uses (vfs.DefaultNegativeTTL) when opts sets none. MaxStale is left as
// given: zero, its default, is the close-to-open consistency of the Linux
// driver, a file opened being looked up again once its listing expired.
func TreeOptions(opts vfs.Options) vfs.Options {
	opts.HideSymlinks = true
	if opts.NegativeTTL == 0 {
		opts.NegativeTTL = vfs.DefaultNegativeTTL
	}

	return opts
}
