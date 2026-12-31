package fusefs

import (
	"bytes"
	"context"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/retyc/retyc-cli/core/vfs"

	"github.com/retyc/retyc-desktop/internal/unsent"
)

// keepIn makes the mount of h keep its files in a folder, and returns a
// function that reads it.
func (h *harness) keepIn(t *testing.T) func() map[string]string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "kept")
	h.fs.opts.Keep = unsent.New(dir, nil).Keeper(t.TempDir())

	return func() map[string]string {
		out := map[string]string{}
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			b, err := os.ReadFile(filepath.Join(dir, e.Name())) //nolint:gosec // G304: a test folder
			if err != nil {
				t.Fatal(err)
			}
			out[e.Name()] = string(b)
		}

		return out
	}
}

func (h *harness) create(t *testing.T, p, data string) uint64 {
	t.Helper()
	e, fh := h.fs.Create(p, FlagWrite|FlagExcl, 0)
	if e != OK {
		t.Fatalf("Create = %v", e)
	}
	if n := h.fs.Write(p, []byte(data), 0, fh); n != len(data) {
		t.Fatalf("Write = %d", n)
	}

	return fh
}

func TestUnsentFileIsKept(t *testing.T) {
	w := newWorld(t)
	kept := w.keepIn(t)
	w.api.setNoStorage(true)
	if e := w.writeFile(t, "/Projects/plan secret.txt", []byte("draft")); e != ENOSPC {
		t.Fatalf("Flush = %v", e)
	}
	if got := kept(); len(got) != 1 || got["plan secret.txt"] != "draft" {
		t.Fatalf("kept = %v", got)
	}
	if log := w.logs.text(); strings.Contains(log, "plan") || !strings.Contains(log, "a copy is kept") {
		t.Fatalf("log = %q", log)
	}
}

// A flush that fails, then a release that succeeds: no false alarm.
func TestSentAtReleaseIsNotKept(t *testing.T) {
	w := newWorld(t)
	kept := w.keepIn(t)
	p := "/Projects/late.txt"
	fh := w.create(t, p, "late")
	w.api.setNoStorage(true)
	if e := w.fs.Flush(p, fh); e != ENOSPC {
		t.Fatalf("Flush = %v", e)
	}
	w.api.setNoStorage(false)
	w.fs.Release(p, fh)
	if data, _ := w.api.content(w.projects, "", "late.txt"); string(data) != "late" || len(kept()) != 0 {
		t.Fatalf("API %q, kept %v", data, kept())
	}
}

func TestDeletedAndLocalFilesAreNotKept(t *testing.T) {
	w := newWorld(t)
	kept := w.keepIn(t)
	w.fs.opts.LocalFiles = []string{"*.swp"}
	fh := w.create(t, "/Projects/gone.txt", "gone")
	w.api.setNoStorage(true)
	w.fs.Flush("/Projects/gone.txt", fh)
	if e := w.fs.Unlink("/Projects/gone.txt"); e != OK {
		t.Fatalf("Unlink = %v", e)
	}
	w.fs.Release("/Projects/gone.txt", fh)
	w.writeFile(t, "/Projects/x.swp", []byte("swap"))
	if err := w.fs.Shutdown(context.Background()); err != nil {
		t.Fatalf("Shutdown = %v", err)
	}
	if got := kept(); len(got) != 0 {
		t.Fatalf("kept = %v", got)
	}
}

// Shutdown with a context that already ended: what is open is kept.
func TestShutdownKeepsWithAnEndedContext(t *testing.T) {
	w := newWorld(t)
	kept := w.keepIn(t)
	w.create(t, "/Projects/open.txt", "open")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := w.fs.Shutdown(ctx); err == nil {
		t.Fatal("Shutdown reported nothing")
	}
	if got := kept(); got["open.txt"] != "open" {
		t.Fatalf("kept = %v", got)
	}
}

// A release is sending when the unmount gives up: its file is kept by the
// time Shutdown returns, for the process may end then.
func TestShutdownWaitsForTheFilesKept(t *testing.T) {
	w := newWorld(t)
	kept := w.keepIn(t)
	held, release := make(chan struct{}), make(chan struct{})
	t.Cleanup(func() { close(release) }) // before the server closes
	var once sync.Once
	w.api.mu.Lock()
	w.api.before = func(r *http.Request) {
		once.Do(func() { close(held) })
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}
	w.api.mu.Unlock()
	p := "/Projects/slow.txt"
	fh := w.create(t, p, "slow")
	go w.fs.Release(p, fh)
	<-held
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if err := w.fs.Shutdown(ctx); err == nil {
		t.Fatal("Shutdown reported nothing")
	}
	if got := kept(); got["slow.txt"] != "slow" {
		t.Fatalf("kept = %v", got)
	}
}

// A copy that fails leaves the spool file on the disk.
func TestHeldSpoolStays(t *testing.T) {
	w := newWorld(t)
	w.fs.opts.Keep = func(unsent.File) unsent.Outcome { return unsent.Held }
	p := "/Projects/held.txt"
	fh := w.create(t, p, "held")
	w.fs.mu.Lock()
	sp := w.fs.handles[fh].sp
	w.fs.mu.Unlock()
	t.Cleanup(func() { _ = sp.spool.Close() })
	w.api.setNoStorage(true)
	w.fs.Release(p, fh)
	b := make([]byte, 4)
	if _, err := sp.spool.ReadAt(b, 0); err != nil || string(b) != "held" {
		t.Fatalf("the spool is gone: %q, %v", b, err)
	}
}

// fullSpool is a spool on a disk that stores no byte past room.
type fullSpool struct {
	vfs.Spool

	room int64
}

func (s *fullSpool) WriteAt(p []byte, off int64) (int, error) {
	fits := max(min(s.room-off, int64(len(p))), 0)
	n := 0
	if fits > 0 {
		var err error
		if n, err = s.Spool.WriteAt(p[:fits], off); err != nil {
			return n, err
		}
	}
	if n < len(p) {
		return n, vfs.ErrSpoolFull
	}

	return n, nil
}

// fill opens Readme.md for writing on a disk with room bytes left.
func (w *world) fill(t *testing.T, room int64) (uint64, *fullSpool) {
	t.Helper()
	e, fh := w.fs.Open("/Projects/Readme.md", FlagWrite)
	if e != OK {
		t.Fatalf("Open = %v", e)
	}
	w.fs.mu.Lock()
	defer w.fs.mu.Unlock()
	sp := w.fs.handles[fh].sp
	full := &fullSpool{Spool: sp.spool, room: room}
	sp.spool = full

	return fh, full
}

// F12: a write that failed must not make a truncated version.
func TestFailedWriteIsNotSent(t *testing.T) {
	w := newWorld(t)
	kept := w.keepIn(t)
	p := "/Projects/Readme.md"
	fh, _ := w.fill(t, 8)
	if n := w.fs.Write(p, []byte("0123456789"), 0, fh); n != -int(ENOSPC) {
		t.Fatalf("a write cut short = %d, want -ENOSPC", n)
	}
	// The program sets the size it believes in: the file is still not whole.
	w.fs.Truncate(p, 8, fh)
	if e := w.fs.Flush(p, fh); e != ENOSPC {
		t.Fatalf("Flush = %v, want ENOSPC", e)
	}
	w.fs.Release(p, fh)
	if data, _ := w.api.content(w.projects, "", "Readme.md"); string(data) != "hello" {
		t.Fatalf("a partial version was sent: %q", data)
	}
	if got := kept(); len(got) != 1 || got["Readme (incomplete).md"] != "01234567" {
		t.Fatalf("kept = %v", got)
	}
}

func TestFailedWriteMadeAgainIsSent(t *testing.T) {
	p := "/Projects/Readme.md"
	for name, again := range map[string]func(w *world, fh uint64){
		"same write": func(w *world, fh uint64) { w.fs.Write(p, []byte("0123456789"), 0, fh) },
		"the rest in pieces": func(w *world, fh uint64) {
			w.fs.Write(p, []byte("9"), 9, fh)
			w.fs.Write(p, []byte("8"), 8, fh)
		},
		"from scratch": func(w *world, fh uint64) {
			w.fs.Truncate(p, 0, fh)
			w.fs.Write(p, []byte("0123456789"), 0, fh)
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			kept := w.keepIn(t)
			fh, disk := w.fill(t, 8)
			w.fs.Write(p, []byte("0123456789"), 0, fh)
			disk.room = 100
			again(w, fh)
			if e := w.fs.Flush(p, fh); e != OK {
				t.Fatalf("Flush = %v", e)
			}
			w.fs.Release(p, fh)
			if data, _ := w.api.content(w.projects, "", "Readme.md"); string(data) != "0123456789" || len(kept()) != 0 {
				t.Fatalf("API %q, kept %v", data, kept())
			}
		})
	}
}

// Nothing was stored: the file is as it was, there is nothing to keep.
func TestWriteThatStoredNothing(t *testing.T) {
	w := newWorld(t)
	kept := w.keepIn(t)
	fh, _ := w.fill(t, 0)
	if n := w.fs.Write("/Projects/Readme.md", []byte("x"), 0, fh); n != -int(ENOSPC) {
		t.Fatalf("Write = %d", n)
	}
	w.fs.Release("/Projects/Readme.md", fh)
	if got := kept(); len(got) != 0 {
		t.Fatalf("kept = %v", got)
	}
}

// The API is unreachable from here on.
func (h *harness) offline() {
	h.api.mu.Lock()
	defer h.api.mu.Unlock()
	h.api.unauthorized = true
}

// A spool holds zeros in place of a version it did not download: they must
// never pass for the user's file, at the close or at the next start.
func TestVersionNotDownloadedIsNotKept(t *testing.T) {
	p := "/Projects/big.bin"
	open := func(t *testing.T, w *world) uint64 {
		t.Helper()
		t.Helper()
		e, fh := w.fs.Open(p, FlagWrite)
		if e != OK {
			t.Fatalf("Open = %v", e)
		}

		return fh
	}
	size := func(n int) func(*testing.T, *world) uint64 {
		return func(t *testing.T, w *world) uint64 {
			t.Helper()
			fh := open(t, w)
			if e := w.fs.Truncate(p, int64(n), fh); e != OK {
				t.Fatalf("Truncate = %v", e)
			}
			w.offline()

			return fh
		}
	}
	// A write meant to replace the whole version, cut after 1000 bytes.
	cut := func(t *testing.T, w *world) uint64 {
		t.Helper()
		fh := open(t, w)
		w.fs.mu.Lock()
		sp := w.fs.handles[fh].sp
		w.fs.mu.Unlock()
		if e := w.fs.Truncate(p, 5000, fh); e != OK {
			t.Fatalf("Truncate = %v", e)
		}
		w.offline()
		// The core stores the start of a covering write; the harness has no
		// full disk below it, so a covering write of the first bytes stands
		// for it.
		if e := w.fs.Truncate(p, 1000, fh); e != OK {
			t.Fatalf("Truncate = %v", e)
		}
		if _, err := sp.spool.WriteAt([]byte(strings.Repeat("n", 1000)), 0); err != nil {
			t.Fatal(err)
		}
		w.fs.noteWrite(sp, 0, 1000, 5000, vfs.ErrSpoolFull)
		w.fs.Truncate(p, 5000, fh) // the program sets the size it believes in

		return fh
	}
	for name, tc := range map[string]struct {
		change func(*testing.T, *world) uint64
		out    unsent.Outcome
		want   func(w *world) map[string]string
	}{
		"truncated": {size(5000), unsent.Unchanged, nil},
		"extended":  {size(1 << 20), unsent.Unchanged, nil},
		"truncated, empty write": {func(t *testing.T, w *world) uint64 {
			t.Helper()
			fh := size(5000)(t, w)
			w.fs.Write(p, nil, 0, fh)

			return fh
		}, unsent.Unchanged, nil},
		"extended after a write": {func(t *testing.T, w *world) uint64 {
			t.Helper()
			fh := open(t, w)
			w.fs.Write(p, []byte("new"), 10, fh)
			w.offline()
			w.fs.Truncate(p, int64(len(w.big))+100, fh)

			return fh
		}, unsent.Saved, func(w *world) map[string]string {
			return map[string]string{"big.bin": string(w.big[:10]) + "new" + string(w.big[13:]) + strings.Repeat("\x00", 100)}
		}},
		"truncated after a read": {func(t *testing.T, w *world) uint64 {
			t.Helper()
			fh := open(t, w)
			w.fs.mu.Lock()
			sp := w.fs.handles[fh].sp
			w.fs.mu.Unlock()
			if _, err := sp.spool.ReadAt(make([]byte, 1), 0); err != nil {
				t.Fatal(err)
			}
			w.offline()
			w.fs.Truncate(p, 5000, fh)

			return fh
		}, unsent.Saved, func(w *world) map[string]string {
			return map[string]string{"big.bin": string(w.big[:5000])}
		}},
		"replaced, cut short": {cut, unsent.Saved, func(*world) map[string]string {
			return map[string]string{"big (incomplete).bin": strings.Repeat("n", 1000)}
		}},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			kept := w.keepIn(t)
			var outs []unsent.Outcome
			keep := w.fs.opts.Keep
			w.fs.opts.Keep = func(f unsent.File) unsent.Outcome {
				outs = append(outs, keep(f))

				return outs[len(outs)-1]
			}
			fh := tc.change(t, w)
			w.fs.Flush(p, fh)
			w.fs.Release(p, fh)
			if !slices.Equal(outs, []unsent.Outcome{tc.out}) {
				t.Fatalf("outcomes = %v, want %v", outs, tc.out)
			}
			want := map[string]string{}
			if tc.want != nil {
				want = tc.want(w)
			}
			if got := kept(); !maps.Equal(got, want) {
				t.Fatalf("kept %d files, not the ones expected", len(got))
			}
			if data, _ := w.api.content(w.projects, "", "big.bin"); !bytes.Equal(data, w.big) {
				t.Fatal("the version of the server changed")
			}
		})
	}
}

func TestWithout(t *testing.T) {
	spans := []span{{0, 10}, {20, 30}}
	for _, tc := range []struct {
		cut  span
		want []span
	}{
		{span{10, 20}, spans},
		{span{0, 30}, nil},
		{span{5, 25}, []span{{0, 5}, {25, 30}}},
		{span{2, 4}, []span{{0, 2}, {4, 10}, {20, 30}}},
	} {
		if got := without(spans, tc.cut); !slices.Equal(got, tc.want) {
			t.Errorf("without %v = %v, want %v", tc.cut, got, tc.want)
		}
	}
}

func TestSafeLogfDropsStringsThatAreNoID(t *testing.T) {
	var got []any
	logf := SafeLogf(func(_ string, args ...any) { got = args })
	id := "0193c0de-0000-7000-8000-000000000000"
	logf("%s %s %s %s %s", id, "plan.docx", "x\nforged line", unsent.Saved, syscall.ENOSPC)
	if want := []any{id, "<string>", "<string>", unsent.Saved, "EIO"}; !slices.Equal(got, want) {
		t.Errorf("args = %v, want %v", got, want)
	}
}
