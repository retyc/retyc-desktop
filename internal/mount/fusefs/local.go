package fusefs

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path"
	"strings"

	"filippo.io/age"

	"github.com/retyc/retyc-cli/core/api"
	"github.com/retyc/retyc-cli/core/auth"
	"github.com/retyc/retyc-cli/core/vfs"
)

// errno maps err to its errno, telling Options.OnAuthError of a refusal of
// the login or of a decryption failure first.
func (f *FS) errno(err error) Errno {
	if err != nil && f.opts.OnAuthError != nil && authFailure(err) {
		f.opts.OnAuthError()
	}

	return toErrno(err)
}

// authFailure reports whether err may mean that the login or the key
// changed: a 401 or 403 of the API, the login refused, a decryption that
// found no identity.
func authFailure(err error) bool {
	var httpErr *api.HTTPError
	var refused *auth.RefreshError
	var nomatch *age.NoIdentityMatchError
	switch {
	case errors.As(err, &httpErr):
		return httpErr.Status == http.StatusUnauthorized || httpErr.Status == http.StatusForbidden
	case errors.Is(err, vfs.ErrUnauthenticated), errors.Is(err, auth.ErrNoRefreshToken),
		errors.As(err, &refused), errors.As(err, &nomatch):
		return true
	}

	return false
}

// isLocal reports whether a file named name is a local file
// (Options.LocalFiles), regardless of case.
func (f *FS) isLocal(name string) bool {
	name = strings.ToLower(name)
	for _, pattern := range f.opts.LocalFiles {
		if ok, err := path.Match(strings.ToLower(pattern), name); err == nil && ok {
			return true
		}
	}

	return false
}

// makeLocal makes sp, the spool of a file just created, a local file: never
// sent, and kept by a reference of the FS once its handles are closed.
func (f *FS) makeLocal(sp *openSpool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !sp.local {
		sp.local = true
		sp.refs++
	}
}

// LocalFiles returns the number of local files that hold something: what
// an unmount would lose.
func (f *FS) LocalFiles() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, sp := range f.spools {
		if sp.local && sp.spool.Size() > 0 {
			n++
		}
	}

	return n
}

// discardLocal removes the local file sp, replaced by a rename: its handles
// go on with an unlinked file.
func (f *FS) discardLocal(ctx context.Context, sp *openSpool) {
	sp.spool.Unlinked()
	f.mu.Lock()
	key := spoolKey{sp.drID, sp.path}
	if f.spools[key] == sp {
		delete(f.spools, key)
	}
	sp.unlinked = true
	wasLocal := sp.local
	sp.local = false
	f.mu.Unlock()
	if wasLocal {
		_ = f.dropRef(ctx, sp)
	}
}

// publishLocal sends the local file sp, renamed from old to a name that is
// not local or that the dataroom holds: it becomes an ordinary file. When
// the upload fails and the API holds nothing of it, it is a local file again,
// under its old name, and the error is the one of the upload (retycfs does
// the same).
func (f *FS) publishLocal(ctx context.Context, sp *openSpool, old string) error {
	f.mu.Lock()
	sp.local = false
	f.mu.Unlock()
	err := f.send(ctx, sp)
	if err == nil {
		// The reference of the FS: the file is the handles' now.
		return f.dropRef(ctx, sp)
	}
	if _, exists := sp.spool.Node(); !exists {
		_ = sp.spool.Rename(ctx, old, func(bool) error { return nil })
		f.mu.Lock()
		key := spoolKey{sp.drID, sp.path}
		if f.spools[key] == sp {
			delete(f.spools, key)
			f.spools[spoolKey{sp.drID, old}] = sp
		}
		sp.path, sp.local = old, true
		f.mu.Unlock()
	} else {
		_ = f.dropRef(ctx, sp)
	}

	return fmt.Errorf("sending a local file renamed: %w", err)
}
