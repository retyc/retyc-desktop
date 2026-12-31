// Package unsent keeps on this machine the files of the drive that could not
// be sent. On Windows a program has closed its file, and was told all is well,
// before the upload runs: when the upload fails, the spool holds the only copy
// of what the user saved.
//
// Such a file is copied, in clear and under its own name, to a folder of the
// user's, which nothing here ever empties. There is no automatic retry. When
// the copy fails (a full disk), the spool stays where it is with a record
// beside it, which keeps the purge of the next start away (Held), and Recover
// moves it to the folder then.
//
// Nothing of a name reaches the logs.
package unsent

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
)

// File is a file that could not be sent.
type File struct {
	// Name is the name it has on the drive, chosen by a program or read from
	// the server: it is sanitized here.
	Name    string
	ModTime time.Time
	Size    int64
	// Content is nil when nothing of the user's is here: only the size of the
	// file changed, and the version it applies to was never downloaded.
	Content io.ReaderAt
	// Incomplete: a write of the file failed, so part of it is missing. Its
	// name says so.
	Incomplete bool
}

// Outcome is what became of a File.
type Outcome int

// The outcomes.
const (
	// Saved: the folder holds a copy, the spool is of no use any more.
	Saved Outcome = iota
	// Held: the copy failed. The spool must stay where it is; the next start
	// moves it to the folder.
	Held
	// Exposed: the copy failed, and so did the record that protects the spool:
	// the next start will purge it.
	Exposed
	// Unchanged: there was nothing to keep, and the version on the server is
	// intact.
	Unchanged
)

// String says the outcome in the words of a log line.
func (o Outcome) String() string {
	switch o {
	case Saved:
		return "a copy is kept on this machine"
	case Held:
		return "it could not be copied and stays in the spool directory"
	case Unchanged:
		return "nothing of it was here to keep, the stored version is intact"
	case Exposed:
		return "it could be neither copied nor protected from the next purge"
	}

	return "unknown"
}

// Batch counts the files a notice is about.
type Batch struct{ Saved, Held, Exposed, Unchanged int }

// State is what the interface shows.
type State struct {
	// Files: the folder holds files.
	Files bool
	// Held is the number of files waiting for the next start.
	Held int
}

// The pace of the notices: the failures that come together make one, and
// those of a long network failure one now and then.
const (
	gatherTime = 3 * time.Second
	noticeGap  = 10 * time.Minute
)

// Store keeps the files that could not be sent. It is safe for concurrent use.
type Store struct {
	dir  string
	logf func(format string, args ...any)

	mu      sync.Mutex
	notify  func(Batch)
	changed func()
	batch   Batch
	held    int
	timer   *time.Timer
	last    time.Time
}

// New returns a Store on the folder dir, created when a file needs it. logf
// may be nil.
func New(dir string, logf func(format string, args ...any)) *Store {
	if logf == nil {
		logf = func(string, ...any) {}
	}

	return &Store{dir: dir, logf: logf}
}

// Dir returns the folder.
func (s *Store) Dir() string { return s.dir }

// Listen sets the functions called when there is something to tell the user,
// at the pace of the notices, and each time State may have changed.
func (s *Store) Listen(notify func(Batch), changed func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.notify, s.changed = notify, changed
}

// State returns what the interface shows. It reads the folder: the user may
// have emptied it.
func (s *Store) State() State {
	s.mu.Lock()
	held := s.held
	s.mu.Unlock()

	return State{Files: holdsFiles(s.dir), Held: held}
}

// holdsFiles reports whether dir holds anything but what the system or a copy
// in progress puts there.
func holdsFiles(dir string) bool {
	d, err := os.Open(dir) //nolint:gosec // G304: the agent's own folder
	if err != nil {
		return false
	}
	defer d.Close() //nolint:errcheck
	for {
		names, err := d.Readdirnames(16)
		for _, name := range names {
			switch strings.ToLower(name) {
			case "desktop.ini", "thumbs.db", ".ds_store":
				continue
			}
			if !isPart(name) {
				return true
			}
		}
		if err != nil || len(names) == 0 {
			return false
		}
	}
}

// Keeper returns the function that keeps a file whose spool is in spoolDir
// ("" is the temporary directory, as for the spools). It takes no context: a
// file is kept because its upload was given up.
func (s *Store) Keeper(spoolDir string) func(File) Outcome {
	if spoolDir == "" {
		spoolDir = os.TempDir()
	}

	return func(f File) Outcome {
		out := s.keep(spoolDir, f)
		s.note(out)

		return out
	}
}

func (s *Store) keep(spoolDir string, f File) Outcome {
	if f.Content == nil {
		return Unchanged
	}
	name := localName(f.Name, f.Incomplete)
	// The record comes first: a process killed during a long copy (the end of
	// the Windows session) leaves a spool the next start recovers.
	rec, rerr := hold(spoolDir, f)
	err := save(s.dir, name, f.ModTime, f.Size, f.Content)
	if err == nil {
		if rec != "" {
			_ = os.Remove(rec)
		}

		return Saved
	}
	s.logf("unsent: a file could not be copied: %s", cause(err))
	if rerr != nil {
		// The copy that failed gave its room back.
		_, rerr = hold(spoolDir, f)
	}
	if rerr != nil {
		s.logf("unsent: a spool could not be protected: %s", cause(rerr))

		return Exposed
	}

	return Held
}

// Recover moves to the folder the spools a former run held in spoolDirs. Call
// it before the purge of the spools and before any mount, on directories of the
// user only (settings.Paths.SpoolDirs): what is found there becomes theirs.
func (s *Store) Recover(spoolDirs ...string) {
	removeParts(s.dir)
	for _, dir := range spoolDirs {
		if dir == "" {
			continue
		}
		moved, left := Recover(s.dir, dir)
		if moved+left > 0 {
			s.logf("unsent: %d files of a former run moved to the folder, %d left in the spool directory", moved, left)
		}
		for range moved {
			s.note(Saved)
		}
		for range left {
			s.note(Held)
		}
	}
}

// note counts an outcome and plans the notice.
func (s *Store) note(out Outcome) {
	s.mu.Lock()
	switch out {
	case Saved:
		s.batch.Saved++
	case Held:
		s.batch.Held++
		s.held++
	case Exposed:
		s.batch.Exposed++
	case Unchanged:
		s.batch.Unchanged++
	}
	if s.timer == nil {
		wait := gatherTime
		if !s.last.IsZero() {
			wait = max(wait, noticeGap-time.Since(s.last))
		}
		s.timer = time.AfterFunc(wait, s.Flush)
	}
	changed := s.changed
	s.mu.Unlock()
	if changed != nil {
		changed()
	}
}

// Flush gives the notice that waits, if any, now: the agent is about to end.
func (s *Store) Flush() {
	s.mu.Lock()
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
	b, notify := s.batch, s.notify
	if b == (Batch{}) || notify == nil {
		s.mu.Unlock()

		return
	}
	s.batch, s.last = Batch{}, time.Now()
	s.mu.Unlock()
	notify(b)
}

// cause words err for the logs: an error of the system without the path it
// quotes, otherwise its type only (an API error may quote anything).
func cause(err error) string {
	if errno, ok := errors.AsType[syscall.Errno](err); ok {
		return errno.Error()
	}
	for next := errors.Unwrap(err); next != nil; next = errors.Unwrap(err) {
		err = next
	}

	return fmt.Sprintf("%T", err)
}

// baseOf returns the path of name in dir.
func baseOf(dir, name string) string { return filepath.Join(dir, filepath.Base(name)) }
