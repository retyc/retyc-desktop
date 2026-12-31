package fusefs

import (
	"context"
	"errors"
	"os"

	"github.com/retyc/retyc-cli/core/api"
	"github.com/retyc/retyc-cli/core/auth"
	"github.com/retyc/retyc-cli/core/vfs"
)

// Errno is the error of an operation, in the vocabulary of FUSE. Its values
// are this package's own, not those of any platform: the glue of a binding
// maps each to the constant its FUSE layer expects (cgofuse defines other
// numbers on Windows than on Linux). Zero is success.
type Errno int

// The errors an operation answers.
const (
	OK Errno = iota
	EPERM
	ENOENT
	EIO
	EBADF
	EACCES
	EBUSY
	EEXIST
	EXDEV
	ENOTDIR
	EISDIR
	EINVAL
	ENOSPC
	EROFS
	ENOTEMPTY
	ENOTSUP
	ENAMETOOLONG
	EINTR
	ENOTCONN
	EMFILE
)

var errnoNames = [...]string{
	OK: "OK", EPERM: "EPERM", ENOENT: "ENOENT", EIO: "EIO", EBADF: "EBADF", EACCES: "EACCES", EBUSY: "EBUSY",
	EEXIST: "EEXIST", EXDEV: "EXDEV", ENOTDIR: "ENOTDIR", EISDIR: "EISDIR", EINVAL: "EINVAL", ENOSPC: "ENOSPC",
	EROFS: "EROFS", ENOTEMPTY: "ENOTEMPTY", ENOTSUP: "ENOTSUP", ENAMETOOLONG: "ENAMETOOLONG", EINTR: "EINTR",
	ENOTCONN: "ENOTCONN", EMFILE: "EMFILE",
}

// String names the errno. It is what the logs print of a failure: a name, a
// path or an API answer never reaches them.
func (e Errno) String() string {
	if e >= 0 && int(e) < len(errnoNames) {
		return errnoNames[e]
	}

	return "EUNKNOWN"
}

// errGoingAway refuses what would start a new write once the shutdown began:
// ENOTCONN, which is what the mount answers a moment later.
var errGoingAway = errors.New("the filesystem is being unmounted")

// The HTTP statuses read from an *api.HTTPError.
const (
	statusUnauthorized = 401
	statusForbidden    = 403
)

// toErrno maps an error of core/vfs, or one of the API that crossed it, to the
// errno of the operation. It is the only place that does, and follows the
// table of the Linux driver of retyc-cli (pkg/retycfs, errno.go), which is
// unexported and Linux-only: see the order rules there. The differences:
//
//   - a cancelled request is EIO, not EINTR: the context of an operation
//     only ends here when the mount is going away, and Windows has no
//     interrupted system call to restart;
//   - there are no symbolic links on this mount (vfs.Options.HideSymlinks), so
//     ErrSymlinkUnsupported never reaches a caller; it is EPERM as there.
//
// Whatever is not recognised is EIO. An errno wrapped in the error (that of
// the HTTP client) is never passed on, but the one of a full disk (diskFull):
// it says nothing true of the file.
func toErrno(err error) Errno {
	switch {
	case err == nil:
		return OK
	case errors.Is(err, errGoingAway):
		return ENOTCONN
	case errors.Is(err, api.ErrRateLimited), errors.Is(err, context.Canceled),
		errors.Is(err, api.ErrChunkMissing), errors.Is(err, vfs.ErrChunkLayout), errors.Is(err, vfs.ErrClosed):
		return EIO
	case errors.Is(err, vfs.ErrNotEmpty):
		return ENOTEMPTY
	case errors.Is(err, vfs.ErrIsDir):
		return EISDIR
	case errors.Is(err, vfs.ErrNotDir), errors.Is(err, os.ErrInvalid):
		return ENOTDIR
	case errors.Is(err, vfs.ErrNotFile), errors.Is(err, vfs.ErrNegativeOffset), errors.Is(err, vfs.ErrSameNode):
		return EINVAL
	case errors.Is(err, vfs.ErrStorageExceeded), errors.Is(err, vfs.ErrSpoolFull), diskFull(err):
		return ENOSPC
	case errors.Is(err, vfs.ErrNameBeingDeleted), errors.Is(err, api.ErrLocked):
		return EBUSY
	case errors.Is(err, vfs.ErrReplaceUnsupported):
		return ENOTSUP
	case errors.Is(err, vfs.ErrSymlinkUnsupported):
		return EPERM
	}

	return toErrnoAccess(err)
}

// toErrnoAccess is the second half of toErrno: refusals, then what names
// nothing.
func toErrnoAccess(err error) Errno {
	switch {
	case errors.Is(err, vfs.ErrReadOnly):
		// Matches vfs.ErrForbidden too: the role allows the write, the
		// owner's plan does not.
		return EROFS
	case errors.Is(err, vfs.ErrForbidden), errors.Is(err, vfs.ErrUnauthenticated),
		errors.Is(err, auth.ErrNoToken), errors.Is(err, auth.ErrNoRefreshToken):
		return EACCES
	case errors.Is(err, vfs.ErrNotExist), errors.Is(err, api.ErrNotFound), errors.Is(err, api.ErrGone):
		return ENOENT
	case errors.Is(err, vfs.ErrExist), errors.Is(err, api.ErrConflict):
		return EEXIST
	}

	// Path resolution returns the API's refusals as they are, without a vfs
	// sentinel: their status is read here.
	var httpErr *api.HTTPError
	if errors.As(err, &httpErr) && (httpErr.Status == statusUnauthorized || httpErr.Status == statusForbidden) {
		return EACCES
	}

	return EIO
}
