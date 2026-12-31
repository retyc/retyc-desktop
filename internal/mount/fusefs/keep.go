package fusefs

import (
	"context"
	"path"
	"time"

	"github.com/retyc/retyc-desktop/internal/unsent"
)

// What a failed write leaves out of a file, and what is done of a file that
// could not be sent.

// span is the bytes [from, to) of a file.
type span struct{ from, to int64 }

// noteWrite records the outcome of a write of size bytes at off, n of them
// stored. What a failed write did not store is missing until a later write
// stores it (the program tried again) or the file is emptied (it starts over).
// A truncation above zero does not count: it may only be the program setting
// the size it believes it wrote.
func (f *FS) noteWrite(sp *openSpool, off int64, n, size int, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(sp.missing) > 0 && n > 0 {
		sp.missing = without(sp.missing, span{off, off + int64(n)})
	}
	if err != nil && n < size {
		lost := span{off + int64(n), off + int64(size)}
		sp.missing = append(without(sp.missing, lost), lost)
		sp.writeErr = err
	}
}

// without returns spans less the bytes of cut.
func without(spans []span, cut span) []span {
	var out []span
	for _, s := range spans {
		if s.from < min(s.to, cut.from) {
			out = append(out, span{s.from, min(s.to, cut.from)})
		}
		if max(s.from, cut.to) < s.to {
			out = append(out, span{max(s.from, cut.to), s.to})
		}
	}

	return out
}

// truncateSpool sets the size of sp.
func (f *FS) truncateSpool(sp *openSpool, size int64) error {
	if err := sp.spool.Truncate(size); err != nil {
		return err
	}
	if size == 0 {
		f.mu.Lock()
		sp.missing, sp.writeErr = nil, nil
		f.mu.Unlock()
	}

	return nil
}

// keepTimeout bounds the wait for the files kept while the filesystem ends.
const keepTimeout = 2 * time.Minute

// readTimeout bounds the first read of a spool to keep.
const readTimeout = 15 * time.Second

// keep hands the content of sp, whose upload was given up, to Options.Keep, and
// closes the spool, which deletes its file, only once a copy is safe. It takes
// no context: the one of the upload may have ended.
func (f *FS) keep(sp *openSpool) unsent.Outcome {
	f.mu.Lock()
	file := unsent.File{Name: path.Base(sp.path), Incomplete: len(sp.missing) > 0}
	f.mu.Unlock()
	file.ModTime, file.Size, file.Content = sp.spool.ModTime(), sp.spool.Size(), sp.spool
	if err := readable(sp); err != nil {
		file.Content = unreadable{err}
	}
	out := f.opts.Keep(file)
	if out == unsent.Saved {
		_ = sp.spool.Close()
	}

	return out
}

// readable reads the first byte of sp. A file truncated but never written nor
// read still has its version to download, at the first read, which the API
// that just failed may never answer.
func readable(sp *openSpool) error {
	if sp.spool.Size() == 0 {
		return nil
	}
	read := make(chan error, 1)
	go func() {
		_, err := sp.spool.ReadAt(make([]byte, 1), 0)
		read <- err
	}()
	select {
	case err := <-read:
		return err
	case <-time.After(readTimeout):
		return context.DeadlineExceeded
	}
}

// unreadable is the content of a spool that cannot be read.
type unreadable struct{ err error }

func (u unreadable) ReadAt([]byte, int64) (int, error) { return 0, u.err }
