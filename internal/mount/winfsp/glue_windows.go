//go:build windows

package winfsp

import (
	"sync"
	"time"

	"github.com/winfsp/cgofuse/fuse"

	"github.com/retyc/retyc-desktop/internal/mount/fusefs"
)

// glue is the cgofuse filesystem: every operation goes to fusefs, with the
// flags, attributes and errors translated. Operations it does not override
// (links, symbolic links, extended attributes, mknod) answer ENOSYS from
// FileSystemBase: the mount has none of those.
type glue struct {
	fuse.FileSystemBase

	fs *fusefs.FS
	// ready is closed by Init, once WinFsp serves the volume.
	ready     chan struct{}
	readyOnce sync.Once
}

var (
	_ fuse.FileSystemInterface = (*glue)(nil)
	_ fuse.FileSystemGetpath   = (*glue)(nil)
)

// consts are the constants of cgofuse on Windows (see mapping.go). The
// errnos become NTSTATUS codes in WinFsp: ENOENT is
// STATUS_OBJECT_NAME_NOT_FOUND, EACCES STATUS_ACCESS_DENIED, EROFS
// STATUS_MEDIA_WRITE_PROTECTED...
var consts = &fuseConsts{
	errnos: map[fusefs.Errno]int{
		fusefs.EPERM: fuse.EPERM, fusefs.ENOENT: fuse.ENOENT, fusefs.EIO: fuse.EIO, fusefs.EBADF: fuse.EBADF,
		fusefs.EACCES: fuse.EACCES, fusefs.EBUSY: fuse.EBUSY, fusefs.EEXIST: fuse.EEXIST, fusefs.EXDEV: fuse.EXDEV,
		fusefs.ENOTDIR: fuse.ENOTDIR, fusefs.EISDIR: fuse.EISDIR, fusefs.EINVAL: fuse.EINVAL,
		fusefs.ENOSPC: fuse.ENOSPC, fusefs.EROFS: fuse.EROFS, fusefs.ENAMETOOLONG: fuse.ENAMETOOLONG,
		fusefs.ENOTEMPTY: fuse.ENOTEMPTY, fusefs.ENOTSUP: fuse.ENOTSUP, fusefs.EINTR: fuse.EINTR,
		fusefs.ENOTCONN: fuse.ENOTCONN, fusefs.EMFILE: fuse.EMFILE,
	},
	eio:      fuse.EIO,
	oAccMode: fuse.O_ACCMODE, oRdOnly: fuse.O_RDONLY, oAppend: fuse.O_APPEND, oTrunc: fuse.O_TRUNC, oExcl: fuse.O_EXCL,
	sIFDIR: fuse.S_IFDIR, sIFREG: fuse.S_IFREG,
}

func rc(e fusefs.Errno) int { return consts.rc(e) }

func flags(f int) int { return consts.flags(f) }

// statOf fills the stat of cgofuse.
func statOf(st *fusefs.Stat, out *fuse.Stat_t) {
	s := consts.statOf(st, time.Now())
	*out = fuse.Stat_t{
		Mode: s.mode, Nlink: s.nlink, Size: s.size, Blksize: s.blksize, Blocks: s.blocks,
		Mtim: fuse.NewTimespec(s.mtime), Atim: fuse.NewTimespec(s.atime), Ctim: fuse.NewTimespec(s.ctime),
		Birthtim: fuse.NewTimespec(s.btime),
	}
}

func (g *glue) Init() {
	g.readyOnce.Do(func() { close(g.ready) })
}

func (g *glue) Statfs(path string, stat *fuse.Statfs_t) int {
	var st fusefs.Statfs
	e := g.fs.Statfs(path, &st)
	if e != fusefs.OK {
		return rc(e)
	}
	*stat = fuse.Statfs_t{
		Bsize: st.BlockSize, Frsize: st.BlockSize, Blocks: st.Blocks,
		Bfree: st.BlocksFree, Bavail: st.BlocksFree, Namemax: st.NameMax,
	}

	return 0
}

func (g *glue) Getattr(path string, stat *fuse.Stat_t, fh uint64) int {
	var st fusefs.Stat
	if e := g.fs.Getattr(path, &st, fh); e != fusefs.OK {
		return rc(e)
	}
	statOf(&st, stat)

	return 0
}

func (g *glue) Getpath(path string, fh uint64) (int, string) {
	e, p := g.fs.Getpath(path, fh)

	return rc(e), p
}

func (g *glue) Opendir(path string) (int, uint64) {
	e, fh := g.fs.Opendir(path)

	return rc(e), fh
}

func (g *glue) Releasedir(path string, fh uint64) int {
	return rc(g.fs.Releasedir(path, fh))
}

func (g *glue) Readdir(
	path string, fill func(name string, stat *fuse.Stat_t, ofst int64) bool, ofst int64, fh uint64,
) int {
	var out fuse.Stat_t

	return rc(g.fs.Readdir(path, func(name string, st *fusefs.Stat, o int64) bool {
		statOf(st, &out)

		return fill(name, &out, o)
	}, ofst, fh))
}

func (g *glue) Open(path string, f int) (int, uint64) {
	e, fh := g.fs.Open(path, flags(f))

	return rc(e), fh
}

func (g *glue) Create(path string, f int, mode uint32) (int, uint64) {
	e, fh := g.fs.Create(path, flags(f), mode)

	return rc(e), fh
}

func (g *glue) Read(path string, buff []byte, ofst int64, fh uint64) int {
	return consts.rcCount(g.fs.Read(path, buff, ofst, fh))
}

func (g *glue) Write(path string, buff []byte, ofst int64, fh uint64) int {
	return consts.rcCount(g.fs.Write(path, buff, ofst, fh))
}

func (g *glue) Truncate(path string, size int64, fh uint64) int {
	return rc(g.fs.Truncate(path, size, fh))
}

func (g *glue) Flush(path string, fh uint64) int {
	return rc(g.fs.Flush(path, fh))
}

func (g *glue) Fsync(path string, datasync bool, fh uint64) int {
	return rc(g.fs.Fsync(path, datasync, fh))
}

func (g *glue) Release(path string, fh uint64) int {
	return rc(g.fs.Release(path, fh))
}

func (g *glue) Unlink(path string) int {
	return rc(g.fs.Unlink(path))
}

func (g *glue) Mkdir(path string, mode uint32) int {
	return rc(g.fs.Mkdir(path, mode))
}

func (g *glue) Rmdir(path string) int {
	return rc(g.fs.Rmdir(path))
}

func (g *glue) Rename(oldpath, newpath string) int {
	return rc(g.fs.Rename(oldpath, newpath))
}

func (g *glue) Utimens(path string, tmsp []fuse.Timespec) int {
	times := make([]time.Time, len(tmsp))
	for i := range tmsp {
		times[i] = tmsp[i].Time()
	}

	return rc(g.fs.Utimens(path, times))
}

func (g *glue) Chmod(path string, mode uint32) int {
	return rc(g.fs.Chmod(path, mode))
}

func (g *glue) Chown(path string, uid, gid uint32) int {
	return rc(g.fs.Chown(path, uid, gid))
}

func (g *glue) Access(path string, mask uint32) int {
	return rc(g.fs.Access(path, mask))
}
