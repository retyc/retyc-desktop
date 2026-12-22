package fusefs

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/retyc/retyc-cli/core/api"
	"github.com/retyc/retyc-cli/core/auth"
	"github.com/retyc/retyc-cli/core/vfs"
)

// world is the tree most tests start from:
//
//	/Projects            (dataroom dr-1, editor)
//	  docs/
//	    report.txt       "quarterly numbers"
//	  big.bin            3 chunks and a half of testChunkSize
//	  Readme.md          "hello"
//	/Archive             (dataroom dr-2, viewer)
//	  old.txt            "old"
type world struct {
	*harness
	projects, archive *fakeDataroom
	docs              string // the ID of /Projects/docs
	big               []byte
}

func newWorld(t *testing.T) *world {
	t.Helper()
	a := newFakeAPI(t)
	w := &world{projects: a.dataroom("dr-1", "Projects", "editor"), archive: a.dataroom("dr-2", "Archive", api.RoleViewer)}
	w.docs = a.dir(w.projects, "", "docs")
	a.file(w.projects, w.docs, "report.txt", []byte("quarterly numbers"))
	w.big = make([]byte, 3*testChunkSize+testChunkSize/2)
	for i := range w.big {
		w.big[i] = byte(i*7 + i/251)
	}
	a.file(w.projects, "", "big.bin", w.big)
	a.file(w.projects, "", "Readme.md", []byte("hello"))
	a.file(w.archive, "", "old.txt", []byte("old"))
	w.harness = newHarness(t, a)

	return w
}

// list returns the names Readdir gives for p, without "." and "..".
func (h *harness) list(t *testing.T, p string) map[string]Stat {
	t.Helper()
	out := map[string]Stat{}
	e := h.fs.Readdir(p, func(name string, st *Stat, _ int64) bool {
		if name != "." && name != ".." {
			out[name] = *st
		}

		return true
	}, 0, NoHandle)
	if e != OK {
		t.Fatalf("Readdir(%s) = %v", p, e)
	}

	return out
}

func (h *harness) stat(t *testing.T, p string) (Stat, Errno) {
	t.Helper()
	var st Stat
	e := h.fs.Getattr(p, &st, NoHandle)

	return st, e
}

// readAll reads the file at p through Open and Read, in reads of size bytes.
func (h *harness) readAll(t *testing.T, p string, size int) []byte {
	t.Helper()
	e, fh := h.fs.Open(p, 0)
	if e != OK {
		t.Fatalf("Open(%s) = %v", p, e)
	}
	defer h.fs.Release(p, fh)
	var out []byte
	buf := make([]byte, size)
	for {
		n := h.fs.Read(p, buf, int64(len(out)), fh)
		if n < 0 {
			t.Fatalf("Read(%s) = %v", p, Errno(-n))
		}
		if n == 0 {
			return out
		}
		out = append(out, buf[:n]...)
	}
}

// writeFile creates p as WinFsp does (O_CREAT|O_EXCL|O_RDWR), writes data
// and closes it as Windows does (flush, then release), and returns the
// errno of the flush.
func (h *harness) writeFile(t *testing.T, p string, data []byte) Errno {
	t.Helper()
	e, fh := h.fs.Create(p, FlagWrite|FlagExcl, 0o644)
	if e != OK {
		t.Fatalf("Create(%s) = %v", p, e)
	}
	if n := h.fs.Write(p, data, 0, fh); n != len(data) {
		t.Fatalf("Write(%s) = %d, want %d", p, n, len(data))
	}
	e = h.fs.Flush(p, fh)
	if r := h.fs.Release(p, fh); r != OK {
		t.Fatalf("Release(%s) = %v", p, r)
	}

	return e
}

func TestRootListsDatarooms(t *testing.T) {
	w := newWorld(t)
	got := w.list(t, "/")
	if len(got) != 2 || !got["Projects"].Dir || !got["Archive"].Dir {
		t.Fatalf("root = %v, want the two datarooms as folders", got)
	}
	if st, e := w.stat(t, "/"); e != OK || !st.Dir {
		t.Fatalf("Getattr(/) = %+v, %v", st, e)
	}
}

func TestDataroomListingAndGetattr(t *testing.T) {
	w := newWorld(t)
	got := w.list(t, "/Projects")
	names := make([]string, 0, len(got))
	for name := range got {
		names = append(names, name)
	}
	slices.Sort(names)
	if want := []string{"Readme.md", "big.bin", "docs"}; !slices.Equal(names, want) {
		t.Fatalf("listing = %v, want %v", names, want)
	}
	if got["big.bin"].Size != int64(len(w.big)) || got["big.bin"].Dir || !got["docs"].Dir {
		t.Fatalf("attributes of the listing: %+v", got)
	}
	st, e := w.stat(t, "/Projects/docs/report.txt")
	if e != OK || st.Size != int64(len("quarterly numbers")) || st.Perm != filePerm || st.Mtime.IsZero() {
		t.Fatalf("Getattr = %+v, %v", st, e)
	}
	if _, e := w.stat(t, "/Projects/nope.txt"); e != ENOENT {
		t.Fatalf("Getattr of a missing file = %v, want ENOENT", e)
	}
	if _, e := w.stat(t, "/Nowhere"); e != ENOENT {
		t.Fatalf("Getattr of a missing dataroom = %v, want ENOENT", e)
	}
	if _, e := w.stat(t, "/Projects/Readme.md/x"); e != ENOTDIR && e != ENOENT {
		t.Fatalf("Getattr below a file = %v, want ENOTDIR or ENOENT", e)
	}
}

func TestCaseInsensitiveLookup(t *testing.T) {
	w := newWorld(t)
	st, e := w.stat(t, "/projects/DOCS/Report.TXT")
	if e != OK || st.Size != int64(len("quarterly numbers")) {
		t.Fatalf("Getattr under another case = %+v, %v", st, e)
	}
	e, p := w.fs.Getpath("/projects/DOCS/Report.TXT", NoHandle)
	if e != OK || p != "/Projects/docs/report.txt" {
		t.Fatalf("Getpath = %q, %v", p, e)
	}
	if got := w.readAll(t, "/PROJECTS/readme.MD", 4096); string(got) != "hello" {
		t.Fatalf("read under another case = %q", got)
	}
}

func TestReadRanges(t *testing.T) {
	w := newWorld(t)
	if got := w.readAll(t, "/Projects/big.bin", 10000); !bytes.Equal(got, w.big) {
		t.Fatalf("sequential read: %d bytes, differ from the file", len(got))
	}
	e, fh := w.fs.Open("/Projects/big.bin", 0)
	if e != OK {
		t.Fatalf("Open = %v", e)
	}
	defer w.fs.Release("/Projects/big.bin", fh)
	for _, r := range []struct{ off, n int }{
		{2*testChunkSize - 10, 20}, // across a chunk boundary
		{3 * testChunkSize, 100},
		{len(w.big) - 5, 50}, // past the end: short read
		{0, 1},
	} {
		buf := make([]byte, r.n)
		n := w.fs.Read("/Projects/big.bin", buf, int64(r.off), fh)
		want := w.big[r.off:min(r.off+r.n, len(w.big))]
		if n != len(want) || !bytes.Equal(buf[:n], want) {
			t.Fatalf("Read at %d of %d = %d bytes, want %d", r.off, r.n, n, len(want))
		}
	}
	if n := w.fs.Read("/Projects/big.bin", make([]byte, 10), int64(len(w.big)+10), fh); n != 0 {
		t.Fatalf("Read past the end = %d, want 0", n)
	}
	if n := w.fs.Read("/x", make([]byte, 1), 0, 9999); n != -int(EBADF) {
		t.Fatalf("Read of an unknown handle = %d, want -EBADF", n)
	}
	if e, _ := w.fs.Open("/Projects/docs", 0); e != EISDIR {
		t.Fatalf("Open of a folder = %v, want EISDIR", e)
	}
}

func TestCreateWriteReleaseUploads(t *testing.T) {
	w := newWorld(t)
	p := "/Projects/docs/new.txt"
	e, fh := w.fs.Create(p, FlagWrite|FlagExcl, 0o644)
	if e != OK {
		t.Fatalf("Create = %v", e)
	}
	// Pending: nothing at the API, yet the file is there, at its size.
	if n := w.fs.Write(p, []byte("hello "), 0, fh); n != 6 {
		t.Fatalf("Write = %d", n)
	}
	if n := w.fs.Write(p, []byte("world"), 6, fh); n != 5 {
		t.Fatalf("Write = %d", n)
	}
	if w.api.count("create_file") != 0 {
		t.Fatal("a write was sent before the flush")
	}
	if st, e := w.stat(t, p); e != OK || st.Size != 11 {
		t.Fatalf("Getattr of a pending file = %+v, %v", st, e)
	}
	var st Stat
	if e := w.fs.Getattr(p, &st, fh); e != OK || st.Size != 11 {
		t.Fatalf("Getattr by handle = %+v, %v", st, e)
	}
	if _, ok := w.list(t, "/Projects/docs")["new.txt"]; !ok {
		t.Fatal("a pending file is missing from the listing of its folder")
	}
	// A reader opened meanwhile reads the spool.
	if got := w.readAll(t, p, 3); string(got) != "hello world" {
		t.Fatalf("read of a file being written = %q", got)
	}
	if e := w.fs.Flush(p, fh); e != OK {
		t.Fatalf("Flush = %v", e)
	}
	if data, ok := w.api.content(w.projects, w.docs, "new.txt"); !ok || string(data) != "hello world" {
		t.Fatalf("the API holds %q, %v", data, ok)
	}
	if e := w.fs.Release(p, fh); e != OK {
		t.Fatalf("Release = %v", e)
	}
	if got := w.api.count("create_file"); got != 1 {
		t.Fatalf("%d uploads, want 1: the release of a clean spool sends nothing", got)
	}
	if got := w.readAll(t, p, 4096); string(got) != "hello world" {
		t.Fatalf("read back = %q", got)
	}
}

func TestReleaseSendsWithoutFlush(t *testing.T) {
	w := newWorld(t)
	p := "/Projects/notflushed.txt"
	e, fh := w.fs.Create(p, FlagWrite|FlagExcl, 0o644)
	if e != OK {
		t.Fatalf("Create = %v", e)
	}
	w.fs.Write(p, []byte("data"), 0, fh)
	w.fs.Release(p, fh)
	if data, ok := w.api.content(w.projects, "", "notflushed.txt"); !ok || string(data) != "data" {
		t.Fatalf("the API holds %q, %v", data, ok)
	}
}

func TestEmptyCreateMakesEmptyFile(t *testing.T) {
	w := newWorld(t)
	if e := w.writeFile(t, "/Projects/empty.txt", nil); e != OK {
		t.Fatalf("flush = %v", e)
	}
	if data, ok := w.api.content(w.projects, "", "empty.txt"); !ok || len(data) != 0 {
		t.Fatalf("the API holds %q, %v", data, ok)
	}
}

func TestOverwriteExistingFile(t *testing.T) {
	w := newWorld(t)
	p := "/Projects/Readme.md"
	before := w.api.node(w.projects, "", "Readme.md")
	// What Windows does on CREATE_ALWAYS: open, then truncate to 0 by handle.
	e, fh := w.fs.Open(p, FlagWrite)
	if e != OK {
		t.Fatalf("Open = %v", e)
	}
	if e := w.fs.Truncate(p, 0, fh); e != OK {
		t.Fatalf("Truncate = %v", e)
	}
	w.fs.Write(p, []byte("bye"), 0, fh)
	if e := w.fs.Flush(p, fh); e != OK {
		t.Fatalf("Flush = %v", e)
	}
	w.fs.Release(p, fh)
	after := w.api.node(w.projects, "", "Readme.md")
	if string(after.data) != "bye" || after.id != before.id || after.version == before.version {
		t.Fatalf("after the overwrite: %q, node %s (was %s), version %s (was %s)",
			after.data, after.id, before.id, after.version, before.version)
	}
}

func TestPartialWriteKeepsTheRest(t *testing.T) {
	w := newWorld(t)
	p := "/Projects/docs/report.txt"
	e, fh := w.fs.Open(p, FlagWrite)
	if e != OK {
		t.Fatalf("Open = %v", e)
	}
	w.fs.Write(p, []byte("Q"), 0, fh)
	w.fs.Flush(p, fh)
	w.fs.Release(p, fh)
	if data, _ := w.api.content(w.projects, w.docs, "report.txt"); string(data) != "Quarterly numbers" {
		t.Fatalf("the API holds %q", data)
	}
}

func TestAppend(t *testing.T) {
	w := newWorld(t)
	p := "/Projects/Readme.md"
	e, fh := w.fs.Open(p, FlagWrite|FlagAppend)
	if e != OK {
		t.Fatalf("Open = %v", e)
	}
	w.fs.Write(p, []byte(" world"), 0, fh)
	w.fs.Release(p, fh)
	if data, _ := w.api.content(w.projects, "", "Readme.md"); string(data) != "hello world" {
		t.Fatalf("the API holds %q", data)
	}
}

func TestTruncateByPath(t *testing.T) {
	w := newWorld(t)
	if e := w.fs.Truncate("/Projects/Readme.md", 2, NoHandle); e != OK {
		t.Fatalf("Truncate = %v", e)
	}
	if data, _ := w.api.content(w.projects, "", "Readme.md"); string(data) != "he" {
		t.Fatalf("the API holds %q", data)
	}
	uploads := w.api.count("create_file")
	if e := w.fs.Truncate("/Projects/Readme.md", 2, NoHandle); e != OK || w.api.count("create_file") != uploads {
		t.Fatalf("a truncation to the size the file has = %v and sent something", e)
	}
	if e := w.fs.Truncate("/Projects/docs", 0, NoHandle); e != EISDIR {
		t.Fatalf("Truncate of a folder = %v, want EISDIR", e)
	}
}

func TestSharedSpoolBetweenHandles(t *testing.T) {
	w := newWorld(t)
	p := "/Projects/shared.txt"
	e, fh1 := w.fs.Create(p, FlagWrite, 0o644)
	if e != OK {
		t.Fatalf("Create = %v", e)
	}
	e, fh2 := w.fs.Open(p, FlagWrite)
	if e != OK {
		t.Fatalf("Open = %v", e)
	}
	w.fs.Write(p, []byte("aaaa"), 0, fh1)
	w.fs.Write(p, []byte("bb"), 2, fh2)
	w.fs.Release(p, fh1)
	if w.api.count("create_file") != 0 {
		t.Fatal("the release of one handle of two sent the file")
	}
	w.fs.Release(p, fh2)
	if data, _ := w.api.content(w.projects, "", "shared.txt"); string(data) != "aabb" {
		t.Fatalf("the API holds %q", data)
	}
}

func TestMkdirRmdir(t *testing.T) {
	w := newWorld(t)
	if e := w.fs.Mkdir("/Projects/docs/sub", 0o755); e != OK {
		t.Fatalf("Mkdir = %v", e)
	}
	if st, e := w.stat(t, "/Projects/docs/sub"); e != OK || !st.Dir {
		t.Fatalf("Getattr of the new folder = %+v, %v", st, e)
	}
	if e := w.fs.Mkdir("/Projects/docs/sub", 0o755); e != EEXIST {
		t.Fatalf("Mkdir of a name taken = %v, want EEXIST", e)
	}
	if e := w.fs.Mkdir("/Projects/missing/sub", 0o755); e != ENOENT {
		t.Fatalf("Mkdir in a missing folder = %v, want ENOENT", e)
	}
	if e := w.fs.Mkdir("/NewDataroom", 0o755); e != EACCES {
		t.Fatalf("Mkdir at the root = %v, want EACCES", e)
	}
	if e := w.fs.Rmdir("/Projects/docs"); e != ENOTEMPTY {
		t.Fatalf("Rmdir of a folder with children = %v, want ENOTEMPTY", e)
	}
	if e := w.fs.Rmdir("/Projects/docs/sub"); e != OK {
		t.Fatalf("Rmdir = %v", e)
	}
	if w.api.node(w.projects, w.docs, "sub") != nil {
		t.Fatal("the folder is still at the API")
	}
	if e := w.fs.Rmdir("/Projects"); e != EACCES {
		t.Fatalf("Rmdir of a dataroom = %v, want EACCES", e)
	}
	if e := w.fs.Rmdir("/Projects/Readme.md"); e != ENOTDIR {
		t.Fatalf("Rmdir of a file = %v, want ENOTDIR", e)
	}
}

func TestUnlink(t *testing.T) {
	w := newWorld(t)
	if e := w.fs.Unlink("/Projects/Readme.md"); e != OK {
		t.Fatalf("Unlink = %v", e)
	}
	if w.api.node(w.projects, "", "Readme.md") != nil {
		t.Fatal("the file is still at the API")
	}
	if _, e := w.stat(t, "/Projects/Readme.md"); e != ENOENT {
		t.Fatalf("Getattr after Unlink = %v, want ENOENT", e)
	}
	if e := w.fs.Unlink("/Projects/Readme.md"); e != ENOENT {
		t.Fatalf("Unlink of a missing file = %v, want ENOENT", e)
	}
	if e := w.fs.Unlink("/Projects/docs"); e != EISDIR {
		t.Fatalf("Unlink of a folder = %v, want EISDIR", e)
	}
}

func TestUnlinkWhileOpenSendsNothing(t *testing.T) {
	w := newWorld(t)
	p := "/Projects/~tmp.docx"
	e, fh := w.fs.Create(p, FlagWrite|FlagExcl, 0o644)
	if e != OK {
		t.Fatalf("Create = %v", e)
	}
	w.fs.Write(p, []byte("scratch"), 0, fh)
	// Windows deletes on cleanup, before the flush and release of close.
	if e := w.fs.Unlink(p); e != OK {
		t.Fatalf("Unlink = %v", e)
	}
	if _, e := w.stat(t, p); e != ENOENT {
		t.Fatalf("Getattr after Unlink = %v, want ENOENT", e)
	}
	if n := w.fs.Read(p, make([]byte, 7), 0, fh); n != 7 {
		t.Fatalf("Read of the unlinked file = %d, want 7", n)
	}
	w.fs.Flush(p, fh)
	w.fs.Release(p, fh)
	if w.api.count("create_file") != 0 || w.api.node(w.projects, "", "~tmp.docx") != nil {
		t.Fatal("an unlinked file was sent")
	}
}

func TestRename(t *testing.T) {
	w := newWorld(t)
	id := w.api.node(w.projects, "", "Readme.md").id
	if e := w.fs.Rename("/Projects/Readme.md", "/Projects/docs/README.md"); e != OK {
		t.Fatalf("Rename = %v", e)
	}
	if n := w.api.node(w.projects, w.docs, "README.md"); n == nil || n.id != id {
		t.Fatal("the node was not moved at the API")
	}
	if _, e := w.stat(t, "/Projects/Readme.md"); e != ENOENT {
		t.Fatalf("the old name = %v, want ENOENT", e)
	}
	// Replacing a file, as the last step of a safe save does.
	if e := w.fs.Rename("/Projects/docs/README.md", "/Projects/docs/report.txt"); e != OK {
		t.Fatalf("Rename onto a file = %v", e)
	}
	if got := w.readAll(t, "/Projects/docs/report.txt", 64); string(got) != "hello" {
		t.Fatalf("after the replace: %q", got)
	}
	// Changing only the case of a name.
	if e := w.fs.Rename("/Projects/docs/report.txt", "/Projects/docs/REPORT.txt"); e != OK {
		t.Fatalf("Rename to another case = %v", e)
	}
	if w.api.node(w.projects, w.docs, "REPORT.txt") == nil {
		t.Fatal("the case of the name did not change at the API")
	}
	if e := w.fs.Rename("/Projects/big.bin", "/Archive/big.bin"); e != EXDEV {
		t.Fatalf("Rename to another dataroom = %v, want EXDEV", e)
	}
	if e := w.fs.Rename("/Projects", "/Projects2"); e != EACCES {
		t.Fatalf("Rename of a dataroom = %v, want EACCES", e)
	}
	if e := w.fs.Rename("/Projects/missing", "/Projects/x"); e != ENOENT {
		t.Fatalf("Rename of a missing file = %v, want ENOENT", e)
	}
}

func TestRenameOpenFiles(t *testing.T) {
	w := newWorld(t)
	// A pending file renamed while open is created under its new name.
	p := "/Projects/draft.tmp"
	e, fh := w.fs.Create(p, FlagWrite|FlagExcl, 0o644)
	if e != OK {
		t.Fatalf("Create = %v", e)
	}
	w.fs.Write(p, []byte("draft"), 0, fh)
	if e := w.fs.Rename(p, "/Projects/docs/final.txt"); e != OK {
		t.Fatalf("Rename of a pending file = %v", e)
	}
	if st, e := w.stat(t, "/Projects/docs/final.txt"); e != OK || st.Size != 5 {
		t.Fatalf("Getattr at the new name = %+v, %v", st, e)
	}
	w.fs.Release(p, fh)
	if data, ok := w.api.content(w.projects, w.docs, "final.txt"); !ok || string(data) != "draft" {
		t.Fatalf("the API holds %q, %v", data, ok)
	}
	if w.api.node(w.projects, "", "draft.tmp") != nil {
		t.Fatal("the file was created under its old name")
	}

	// A file open for writing inside a folder that moves follows it.
	e, fh = w.fs.Open("/Projects/docs/report.txt", FlagWrite)
	if e != OK {
		t.Fatalf("Open = %v", e)
	}
	w.fs.Write("", []byte("Q"), 0, fh)
	if e := w.fs.Rename("/Projects/docs", "/Projects/papers"); e != OK {
		t.Fatalf("Rename of the folder = %v", e)
	}
	w.fs.Release("", fh)
	if data, _ := w.api.content(w.projects, w.docs, "report.txt"); string(data) != "Quarterly numbers" {
		t.Fatalf("the API holds %q", data)
	}
	if got := w.readAll(t, "/Projects/papers/report.txt", 64); string(got) != "Quarterly numbers" {
		t.Fatalf("read at the new path = %q", got)
	}
}

func TestViewerIsRefusedAtOpen(t *testing.T) {
	w := newWorld(t)
	if e, _ := w.fs.Create("/Archive/new.txt", FlagWrite, 0o644); e != EACCES {
		t.Fatalf("Create in a viewer dataroom = %v, want EACCES", e)
	}
	if e, _ := w.fs.Open("/Archive/old.txt", FlagWrite); e != EACCES {
		t.Fatalf("Open for writing = %v, want EACCES", e)
	}
	if e := w.fs.Mkdir("/Archive/dir", 0o755); e != EACCES {
		t.Fatalf("Mkdir = %v, want EACCES", e)
	}
	if e := w.fs.Unlink("/Archive/old.txt"); e != EACCES {
		t.Fatalf("Unlink = %v, want EACCES", e)
	}
	if e := w.fs.Rename("/Archive/old.txt", "/Archive/new.txt"); e != EACCES {
		t.Fatalf("Rename = %v, want EACCES", e)
	}
	// Reading stays allowed.
	if got := w.readAll(t, "/Archive/old.txt", 64); string(got) != "old" {
		t.Fatalf("read = %q", got)
	}
	if w.api.count("create_file")+w.api.count("create_node")+w.api.count("delete")+w.api.count("update") != 0 {
		t.Fatal("a refused write reached the API")
	}
}

func TestReadOnlyPlanIsEROFS(t *testing.T) {
	w := newWorld(t)
	w.api.setReadOnly(true)
	if e, _ := w.fs.Create("/Projects/new.txt", FlagWrite, 0o644); e != EROFS {
		t.Fatalf("Create in a dataroom over its plan = %v, want EROFS", e)
	}
}

func TestReadOnlyRefusedByTheAPI(t *testing.T) {
	// The access was read writable (cached), then the API refuses: the
	// refusal of the API is mapped the same way.
	w := newWorld(t)
	if e := w.fs.Mkdir("/Projects/a", 0o755); e != OK {
		t.Fatalf("Mkdir = %v", e)
	}
	w.api.setReadOnly(true)
	if e := w.fs.Mkdir("/Projects/b", 0o755); e != EROFS {
		t.Fatalf("Mkdir refused by the API = %v, want EROFS", e)
	}
}

func TestFlushErrorIsReported(t *testing.T) {
	w := newWorld(t)
	w.api.setNoStorage(true)
	if e := w.writeFile(t, "/Projects/full.txt", []byte("x")); e != ENOSPC {
		t.Fatalf("Flush with no storage left = %v, want ENOSPC", e)
	}
	logs := w.logs.text()
	if !strings.Contains(logs, "could not be sent at release") {
		t.Fatalf("the lost upload was not logged:\n%s", logs)
	}
	if strings.Contains(logs, "full.txt") || strings.Contains(logs, "Projects") {
		t.Fatalf("a name reached the logs:\n%s", logs)
	}
}

func TestStatfs(t *testing.T) {
	w := newWorld(t)
	var st Statfs
	if e := w.fs.Statfs("/", &st); e != OK || st.BlocksFree == 0 || st.BlockSize != statfsBlockSize {
		t.Fatalf("Statfs(/) = %+v, %v", st, e)
	}
	if e := w.fs.Statfs("/Projects", &st); e != OK || st.BlocksFree != (7<<30)/statfsBlockSize {
		t.Fatalf("Statfs(/Projects) = %+v, %v", st, e)
	}
}

func TestUtimens(t *testing.T) {
	w := newWorld(t)
	mtime := time.Date(2025, 1, 2, 3, 4, 5, 0, time.UTC)
	if e := w.fs.Utimens("/Projects/Readme.md", []time.Time{mtime, mtime}); e != OK {
		t.Fatalf("Utimens = %v", e)
	}
	if n := w.api.node(w.projects, "", "Readme.md"); !n.mtime.Equal(mtime) {
		t.Fatalf("mtime at the API = %v, want %v", n.mtime, mtime)
	}
	if e := w.fs.Utimens("/Projects/docs", []time.Time{mtime, mtime}); e != OK {
		t.Fatalf("Utimens of a folder = %v, want OK (ignored)", e)
	}
}

func TestOpendir(t *testing.T) {
	w := newWorld(t)
	if e, _ := w.fs.Opendir("/Projects/docs"); e != OK {
		t.Fatalf("Opendir = %v", e)
	}
	if e, _ := w.fs.Opendir("/Projects/Readme.md"); e != ENOTDIR {
		t.Fatalf("Opendir of a file = %v, want ENOTDIR", e)
	}
}

func TestShutdownSendsOpenFiles(t *testing.T) {
	w := newWorld(t)
	p := "/Projects/open-at-unmount.txt"
	e, fh := w.fs.Create(p, FlagWrite|FlagExcl, 0o644)
	if e != OK {
		t.Fatalf("Create = %v", e)
	}
	w.fs.Write(p, []byte("kept"), 0, fh)
	e, rfh := w.fs.Open("/Projects/big.bin", 0)
	if e != OK {
		t.Fatalf("Open = %v", e)
	}
	if err := w.fs.Shutdown(context.Background()); err != nil {
		t.Fatalf("Shutdown = %v", err)
	}
	if data, ok := w.api.content(w.projects, "", "open-at-unmount.txt"); !ok || string(data) != "kept" {
		t.Fatalf("the API holds %q, %v", data, ok)
	}
	if n := w.fs.Read("/Projects/big.bin", make([]byte, 1), 0, rfh); n != -int(EBADF) {
		t.Fatalf("Read after Shutdown = %d, want -EBADF", n)
	}
	if e, _ := w.fs.Create("/Projects/late.txt", FlagWrite, 0o644); e != ENOTCONN {
		t.Fatalf("Create after Shutdown = %v, want ENOTCONN", e)
	}
}

func TestConcurrentWriters(t *testing.T) {
	w := newWorld(t)
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Go(func() {
			p := fmt.Sprintf("/Projects/docs/f%d.txt", i)
			if e := w.writeFile(t, p, []byte(p)); e != OK {
				t.Errorf("writeFile(%s) = %v", p, e)
			}
		})
	}
	wg.Wait()
	for i := range 8 {
		name := fmt.Sprintf("f%d.txt", i)
		if data, ok := w.api.content(w.projects, w.docs, name); !ok || string(data) != "/Projects/docs/"+name {
			t.Fatalf("%s at the API = %q, %v", name, data, ok)
		}
	}
}

func TestToErrno(t *testing.T) {
	httpErr := func(status int) error { return &api.HTTPError{Status: status} }
	for _, c := range []struct {
		err  error
		want Errno
	}{
		{nil, OK},
		{vfs.ErrNotExist, ENOENT},
		{os.ErrNotExist, ENOENT},
		{api.ErrNotFound, ENOENT},
		{vfs.ErrExist, EEXIST},
		{vfs.ErrNotEmpty, ENOTEMPTY},
		{vfs.ErrIsDir, EISDIR},
		{vfs.ErrNotDir, ENOTDIR},
		{fmt.Errorf("x: %w", vfs.ErrForbidden), EACCES},
		{fmt.Errorf("x: %w: %w", vfs.ErrReadOnly, vfs.ErrForbidden), EROFS},
		{vfs.ErrUnauthenticated, EACCES},
		{auth.ErrNoToken, EACCES},
		{httpErr(403), EACCES},
		{httpErr(401), EACCES},
		{httpErr(500), EIO},
		{vfs.ErrStorageExceeded, ENOSPC},
		{vfs.ErrSpoolFull, ENOSPC},
		{vfs.ErrNameBeingDeleted, EBUSY},
		{api.ErrLocked, EBUSY},
		{api.ErrRateLimited, EIO},
		{api.ErrChunkMissing, EIO},
		{vfs.ErrChunkLayout, EIO},
		{context.Canceled, EIO},
		{vfs.ErrReplaceUnsupported, ENOTSUP},
		{errGoingAway, ENOTCONN},
		{io.ErrUnexpectedEOF, EIO},
		{errors.New("anything"), EIO},
	} {
		if got := toErrno(c.err); got != c.want {
			t.Errorf("toErrno(%v) = %v, want %v", c.err, got, c.want)
		}
	}
	if EACCES.String() != "EACCES" || Errno(999).String() != "EUNKNOWN" {
		t.Error("Errno.String")
	}
}

func TestCaseFoldingOfCreatedNames(t *testing.T) {
	w := newWorld(t)
	if e := w.fs.Mkdir("/Projects/DOCS", 0o700); e != EEXIST {
		t.Fatalf("Mkdir of a name taken in another case = %v, want EEXIST", e)
	}
	if e, _ := w.fs.Create("/Projects/README.MD", FlagWrite|FlagExcl, 0); e != EEXIST {
		t.Fatalf("exclusive Create of a name taken in another case = %v, want EEXIST", e)
	}
	// A rename onto a name held in another case replaces that file, under
	// its stored name.
	if e := w.fs.Rename("/Projects/docs/report.txt", "/Projects/readme.md"); e != OK {
		t.Fatalf("Rename onto a case variant = %v", e)
	}
	if w.api.node(w.projects, "", "readme.md") != nil {
		t.Fatal("a case sibling was created next to the file to replace")
	}
	if data, _ := w.api.content(w.projects, "", "Readme.md"); string(data) != "quarterly numbers" {
		t.Fatalf("the file replaced holds %q", data)
	}
}

func TestGetattrOfReaderSeesSpool(t *testing.T) {
	w := newWorld(t)
	p := "/Projects/Readme.md"
	e, rfh := w.fs.Open(p, 0)
	if e != OK {
		t.Fatal(e)
	}
	defer w.fs.Release(p, rfh)
	e, wfh := w.fs.Open(p, FlagWrite)
	if e != OK {
		t.Fatal(e)
	}
	w.fs.Write(p, []byte("hello, longer"), 0, wfh)
	var st Stat
	if e := w.fs.Getattr(p, &st, rfh); e != OK || st.Size != 13 {
		t.Fatalf("Getattr of the reader = %+v, %v; want the size being written", st, e)
	}
	w.fs.Release(p, wfh)
}

func TestFailuresWinFspDiscardsAreLogged(t *testing.T) {
	w := newWorld(t)
	w.api.setReadOnly(true)
	// The access was not read yet: refused by the API itself.
	w.fs.access.entries["dr-1"] = accessEntry{access: vfs.Access{Writable: true}, at: time.Now()}
	if e := w.fs.Unlink("/Projects/Readme.md"); e != EROFS {
		t.Fatalf("Unlink = %v, want EROFS", e)
	}
	if e := w.fs.Rmdir("/Projects/docs/"); e == OK {
		t.Fatal("Rmdir succeeded")
	}
	logs := w.logs.text()
	if !strings.Contains(logs, "unlink failed: dataroom dr-1: EROFS") || !strings.Contains(logs, "rmdir failed") {
		t.Fatalf("the failures were not logged:\n%s", logs)
	}
	if strings.Contains(logs, "Readme") || strings.Contains(logs, "docs") {
		t.Fatalf("a name reached the logs:\n%s", logs)
	}
}

func TestPermissionsOwnerOnly(t *testing.T) {
	w := newWorld(t)
	for _, p := range []string{"/", "/Projects", "/Projects/docs", "/Projects/Readme.md"} {
		if st, e := w.stat(t, p); e != OK || st.Perm != 0o700 {
			t.Fatalf("Getattr(%s).Perm = %o, %v; want 0700", p, st.Perm, e)
		}
	}
}
