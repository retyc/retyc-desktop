package fusefs

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Regression tests for the races on one path found in review: an open that
// lost the spool it resolved, a listing racing the release of a pending
// file, and the same-path operations run together.

// An open that resolved a spool, which was then released, must not open a
// pending spool in its place: that would upload an empty version.
func TestOpenAfterSpoolGoneIsStale(t *testing.T) {
	w := newWorld(t)
	p := "/Projects/Readme.md"
	e, wfh := w.fs.Open(p, FlagWrite)
	if e != OK {
		t.Fatal(e)
	}
	w.fs.Write(p, []byte("HELLO WORLD"), 0, wfh)
	tg, err := w.fs.resolve(w.fs.ctx, p) // the reader's resolution sees the spool
	if err != nil || tg.sp == nil {
		t.Fatalf("no spool: %v", err)
	}
	w.fs.Flush(p, wfh)
	w.fs.Release(p, wfh)
	if _, err := w.fs.joinSpool(w.fs.ctx, tg, false, false, false); !errors.Is(err, errStale) {
		t.Fatalf("joinSpool on a released spool = %v, want errStale", err)
	}
	if got := w.readAll(t, p, 64); string(got) != "HELLO WORLD" {
		t.Fatalf("read = %q", got)
	}
	if data, _ := w.api.content(w.projects, "", "Readme.md"); string(data) != "HELLO WORLD" {
		t.Fatalf("content replaced: %q", data)
	}
}

func TestSpoolStatNilSafeInReaddir(t *testing.T) {
	w := newWorld(t)
	var stop atomic.Bool
	var wg sync.WaitGroup
	var errs atomic.Int64
	for range 4 {
		wg.Go(func() {
			for !stop.Load() {
				if w.fs.Readdir("/Projects", func(string, *Stat, int64) bool { return true }, 0, NoHandle) != OK {
					errs.Add(1)
				}
			}
		})
	}
	for range 2000 {
		e, fh := w.fs.Create("/Projects/tmp.bin", FlagWrite|FlagExcl, 0)
		if e == OK {
			w.fs.Unlink("/Projects/tmp.bin")
			w.fs.Release("/Projects/tmp.bin", fh)
		}
	}
	stop.Store(true)
	wg.Wait()
	if errs.Load() > 0 {
		t.Fatalf("%d listings failed", errs.Load())
	}
	if w.api.node(w.projects, "", "tmp.bin") != nil {
		t.Fatal("an unlinked file reached the API")
	}
}

// Readers open, read and close a file while a writer rewrites it again and
// again, in place: no reader ever sees it empty (an open that lost the spool
// it found used to open an empty pending one), and the last content wins.
func TestOpenRacingRelease(t *testing.T) {
	w := newWorld(t)
	p := "/Projects/Readme.md"
	var stop atomic.Bool
	var wg sync.WaitGroup
	var empties, failures atomic.Int64
	for range 4 {
		wg.Go(func() {
			buf := make([]byte, 32)
			for !stop.Load() {
				e, fh := w.fs.Open(p, 0)
				if e != OK {
					failures.Add(1)

					continue
				}
				if n := w.fs.Read(p, buf, 0, fh); n <= 0 {
					empties.Add(1)
				}
				w.fs.Flush(p, fh)
				w.fs.Release(p, fh)
			}
		})
	}
	for i := range 300 {
		e, fh := w.fs.Open(p, FlagWrite)
		if e != OK {
			t.Fatal(e)
		}
		w.fs.Write(p, fmt.Appendf(nil, "content %04d", i), 0, fh)
		w.fs.Flush(p, fh)
		w.fs.Release(p, fh)
	}
	stop.Store(true)
	wg.Wait()
	if empties.Load() > 0 || failures.Load() > 0 {
		t.Fatalf("%d empty reads, %d failed opens", empties.Load(), failures.Load())
	}
	if data, _ := w.api.content(w.projects, "", "Readme.md"); string(data) != "content 0299" {
		t.Fatalf("final content %q", data)
	}
}

// Two exclusive creations of one name: exactly one wins.
func TestExclusiveCreateRace(t *testing.T) {
	w := newWorld(t)
	for i := range 50 {
		p := fmt.Sprintf("/Projects/excl-%d.txt", i)
		var wins atomic.Int64
		var wg sync.WaitGroup
		fhs := make(chan uint64, 2)
		for range 2 {
			wg.Go(func() {
				e, fh := w.fs.Create(p, FlagWrite|FlagExcl, 0)
				switch e {
				case OK:
					wins.Add(1)
					fhs <- fh
				case EEXIST:
				default:
					t.Errorf("Create = %v", e)
				}
			})
		}
		wg.Wait()
		close(fhs)
		for fh := range fhs {
			w.fs.Release(p, fh)
		}
		if wins.Load() != 1 {
			t.Fatalf("%d exclusive creations of one name succeeded", wins.Load())
		}
	}
}

// Writers, unlinks, renames and listings of the same names run together:
// nothing panics, no operation answers EIO, and the filesystem ends with no
// spool registered.
func TestSamePathChurn(t *testing.T) {
	w := newWorld(t)
	names := []string{"/Projects/a.txt", "/Projects/b.txt"}
	var wg sync.WaitGroup
	var eio atomic.Int64
	check := func(e Errno) {
		if e == EIO {
			eio.Add(1)
		}
	}
	for g := range 4 {
		wg.Go(func() {
			for i := range 150 {
				p := names[(g+i)%2]
				switch i % 4 {
				case 0:
					e, fh := w.fs.Create(p, FlagWrite, 0)
					check(e)
					if e == OK {
						w.fs.Write(p, []byte("x"), 0, fh)
						check(w.fs.Flush(p, fh))
						w.fs.Release(p, fh)
					}
				case 1:
					check(w.fs.Unlink(p))
				case 2:
					check(w.fs.Rename(p, names[(g+i+1)%2]))
				case 3:
					check(w.fs.Readdir("/Projects", func(string, *Stat, int64) bool { return true }, 0, NoHandle))
				}
			}
		})
	}
	wg.Wait()
	if eio.Load() > 0 {
		t.Fatalf("%d operations answered EIO", eio.Load())
	}
	w.fs.mu.Lock()
	left := len(w.fs.spools)
	w.fs.mu.Unlock()
	if left != 0 {
		t.Fatalf("%d spools left registered", left)
	}
}

// Shutdown while an upload is held at the API: it returns within its
// context and reports the loss; the flush in flight ends.
func TestShutdownWithUploadInFlight(t *testing.T) {
	a := newFakeAPI(t)
	a.dataroom("dr-1", "Projects", "editor")
	held, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	a.mu.Lock()
	a.before = func(r *http.Request) {
		if r.Method == http.MethodPost {
			once.Do(func() { close(held) })
			select {
			case <-r.Context().Done():
			case <-release:
			}
		}
	}
	a.mu.Unlock()
	h := newHarness(t, a)
	// Registered after the harness, so run before it closes the server.
	t.Cleanup(func() { close(release) })
	p := "/Projects/slow.txt"
	e, fh := h.fs.Create(p, FlagWrite, 0)
	if e != OK {
		t.Fatal(e)
	}
	h.fs.Write(p, []byte("slow"), 0, fh)
	flushed := make(chan Errno, 1)
	go func() { flushed <- h.fs.Flush(p, fh) }()
	<-held
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	start := time.Now()
	if err := h.fs.Shutdown(ctx); err == nil {
		t.Fatal("Shutdown reported no loss")
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Fatalf("Shutdown took %s", d)
	}
	select {
	case e := <-flushed:
		if e == OK {
			t.Fatal("the held flush succeeded")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the flush in flight did not end")
	}
}

// Seal refuses while a file is open for writing, and seals otherwise.
func TestSeal(t *testing.T) {
	w := newWorld(t)
	e, fh := w.fs.Open("/Projects/Readme.md", FlagWrite)
	if e != OK {
		t.Fatal(e)
	}
	if busy := w.fs.Busy(); busy != 1 {
		t.Fatalf("Busy with a file open for writing = %d, want 1", busy)
	}
	if busy := w.fs.Seal(); busy != 1 {
		t.Fatalf("Seal with a file open for writing = %d, want 1", busy)
	}
	w.fs.Release("/Projects/Readme.md", fh)
	if busy := w.fs.Seal(); busy != 0 {
		t.Fatalf("Seal = %d, want 0", busy)
	}
	if e, _ := w.fs.Open("/Projects/Readme.md", FlagWrite); e != ENOTCONN {
		t.Fatalf("Open for writing after Seal = %v, want ENOTCONN", e)
	}
	if got := w.readAll(t, "/Projects/Readme.md", 64); string(got) != "hello" {
		t.Fatalf("read after Seal = %q", got)
	}
}
