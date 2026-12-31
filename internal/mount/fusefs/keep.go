package fusefs

import (
	"context"
	"errors"
	"io"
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
	if n > 0 && (err == nil || off > 0) {
		sp.whole = true // the version came in first, or was replaced
	} else if off == 0 {
		sp.stored = max(sp.stored, int64(n))
	}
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
	f.mu.Lock()
	defer f.mu.Unlock()
	sp.stored = min(sp.stored, size)
	if size == 0 {
		sp.missing, sp.writeErr = nil, nil
		sp.whole = true
	}

	return nil
}

// keepTimeout bounds the wait for the files kept while the filesystem ends.
const keepTimeout = 2 * time.Minute

// readTimeout bounds the first read of a spool to keep.
const readTimeout = 15 * time.Second

// keep hands the content of sp, whose upload was given up, to Options.Keep, and
// closes the spool, which deletes its file, once it is of no use. It takes no
// context: the one of the upload may have ended.
//
// The file of a spool opened on a version holds nothing of it until it is
// downloaded: zeros, which must not pass for the user's file. So:
//
//   - a program wrote it (or created or emptied it): all is here, it is kept;
//   - its only write replaced the file from the start and was cut short: what
//     that write stored is kept, as incomplete, without what followed;
//   - only its size changed: it is kept if the version can be downloaded now.
//     Otherwise there is nothing of the user's to keep, the version at the API
//     is as it was, and Options.Keep is given no content, to tell so.
func (f *FS) keep(sp *openSpool) unsent.Outcome {
	f.mu.Lock()
	file := unsent.File{Name: path.Base(sp.path), Incomplete: len(sp.missing) > 0}
	whole, stored := sp.whole, sp.stored
	f.mu.Unlock()
	here := whole
	switch {
	case whole:
	case stored > 0:
		// Below what was stored, a truncation drops the version, and downloads
		// nothing.
		file.Incomplete = true
		here = sp.spool.Truncate(stored) == nil
	default:
		here = download(sp) == nil
	}
	file.ModTime = sp.spool.ModTime()
	if here {
		file.Size, file.Content = sp.spool.Size(), sp.spool
	}
	out := f.opts.Keep(file)
	if out == unsent.Saved || out == unsent.Unchanged {
		_ = sp.spool.Close()
	}

	return out
}

// download makes sp bring in its version, by a first read, which the API that
// just failed may never answer. The Close of the spool interrupts it then.
func download(sp *openSpool) error {
	read := make(chan error, 1)
	go func() {
		_, err := sp.spool.ReadAt(make([]byte, 1), 0)
		if errors.Is(err, io.EOF) {
			err = nil
		}
		read <- err
	}()
	select {
	case err := <-read:
		return err
	case <-time.After(readTimeout):
		return context.DeadlineExceeded
	}
}
