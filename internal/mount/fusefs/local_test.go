package fusefs

import (
	"bytes"
	"sync/atomic"
	"testing"
)

func TestReadOnlyMount(t *testing.T) {
	w := newWorld(t)
	w.fs.opts.ReadOnly = true
	if e, _ := w.fs.Create("/Projects/new.txt", FlagWrite|FlagExcl, 0o644); e != EROFS {
		t.Fatalf("Create = %v, want EROFS", e)
	}
	if e, _ := w.fs.Open("/Projects/Readme.md", FlagWrite); e != EROFS {
		t.Fatalf("Open for writing = %v, want EROFS", e)
	}
	for name, e := range map[string]Errno{
		"Mkdir":    w.fs.Mkdir("/Projects/d", 0o755),
		"Unlink":   w.fs.Unlink("/Projects/Readme.md"),
		"Rename":   w.fs.Rename("/Projects/Readme.md", "/Projects/R.md"),
		"Truncate": w.fs.Truncate("/Projects/Readme.md", 0, NoHandle),
	} {
		if e != EROFS {
			t.Errorf("%s = %v, want EROFS", name, e)
		}
	}
	if got := w.readAll(t, "/Projects/Readme.md", 64); string(got) != "hello" {
		t.Fatalf("read = %q", got)
	}
}

func TestLocalFilesAreNeverSent(t *testing.T) {
	w := newWorld(t)
	w.fs.opts.LocalFiles = []string{".*.swp", "~$*"}
	if e := w.writeFile(t, "/Projects/~$report.docx", []byte("owner")); e != OK {
		t.Fatalf("writeFile = %v", e)
	}
	if _, ok := w.api.content(w.projects, "", "~$report.docx"); ok {
		t.Fatal("a local file reached the API")
	}
	if _, ok := w.list(t, "/Projects")["~$report.docx"]; !ok {
		t.Fatal("the local file is not listed")
	}
	if st, e := w.stat(t, "/Projects/~$report.docx"); e != OK || st.Size != 5 {
		t.Fatalf("Getattr = %+v, %v", st, e)
	}
	if got := w.readAll(t, "/Projects/~$report.docx", 64); string(got) != "owner" {
		t.Fatalf("read = %q", got)
	}
	if n := w.fs.Seal(); n != 0 {
		t.Fatalf("Seal = %d: a local file must not block the unmount", n)
	}
}

func TestLocalFileUnlink(t *testing.T) {
	w := newWorld(t)
	w.fs.opts.LocalFiles = []string{".*.swp"}
	if e := w.writeFile(t, "/Projects/docs/.a.swp", []byte("swap")); e != OK {
		t.Fatal(e)
	}
	if e := w.fs.Rmdir("/Projects/docs"); e != ENOTEMPTY {
		t.Fatalf("Rmdir over a local file = %v, want ENOTEMPTY", e)
	}
	if e := w.fs.Unlink("/Projects/docs/.a.swp"); e != OK {
		t.Fatalf("Unlink = %v", e)
	}
	if _, e := w.stat(t, "/Projects/docs/.a.swp"); e != ENOENT {
		t.Fatalf("Getattr after Unlink = %v", e)
	}
	if _, ok := w.api.content(w.projects, w.docs, ".a.swp"); ok {
		t.Fatal("an unlinked local file reached the API")
	}
}

func TestLocalFileRenamedIsSent(t *testing.T) {
	// An editor saves to a temporary name, then renames it over the file.
	w := newWorld(t)
	w.fs.opts.LocalFiles = []string{"*.tmp"}
	data := bytes.Repeat([]byte("v2 "), 100)
	if e := w.writeFile(t, "/Projects/save.tmp", data); e != OK {
		t.Fatal(e)
	}
	if e := w.fs.Rename("/Projects/save.tmp", "/Projects/other.tmp"); e != OK {
		t.Fatalf("Rename local to local = %v", e)
	}
	if _, ok := w.api.content(w.projects, "", "other.tmp"); ok {
		t.Fatal("a local file renamed to a local name was sent")
	}
	if e := w.fs.Rename("/Projects/other.tmp", "/Projects/notes.txt"); e != OK {
		t.Fatalf("Rename = %v", e)
	}
	got, ok := w.api.content(w.projects, "", "notes.txt")
	if !ok || !bytes.Equal(got, data) {
		t.Fatalf("API content = %q, %v", got, ok)
	}
}

func TestLocalFilesIgnoreCase(t *testing.T) {
	w := newWorld(t)
	w.fs.opts.LocalFiles = []string{".*.swp"}
	if e := w.writeFile(t, "/Projects/.A.SWP", []byte("swap")); e != OK {
		t.Fatal(e)
	}
	if _, ok := w.api.content(w.projects, "", ".A.SWP"); ok {
		t.Fatal("a local file in another case reached the API")
	}
	if n := w.fs.LocalFiles(); n != 1 {
		t.Fatalf("LocalFiles = %d", n)
	}
}

func TestRenameOverALocalFileReplacesIt(t *testing.T) {
	w := newWorld(t)
	w.fs.opts.LocalFiles = []string{"*.tmp"}
	if e := w.writeFile(t, "/Projects/a.tmp", []byte("a")); e != OK {
		t.Fatal(e)
	}
	if e := w.writeFile(t, "/Projects/b.tmp", []byte("b")); e != OK {
		t.Fatal(e)
	}
	if e := w.fs.Rename("/Projects/a.tmp", "/Projects/b.tmp"); e != OK {
		t.Fatalf("Rename over a local file = %v", e)
	}
	if got := w.readAll(t, "/Projects/b.tmp", 16); string(got) != "a" {
		t.Fatalf("b.tmp = %q", got)
	}
	if _, e := w.stat(t, "/Projects/a.tmp"); e != ENOENT {
		t.Fatalf("a.tmp: %v", e)
	}
	if n := w.fs.LocalFiles(); n != 1 {
		t.Fatalf("LocalFiles = %d", n)
	}
}

func TestLocalFileRenamedUploadFailureKeepsIt(t *testing.T) {
	w := newWorld(t)
	w.fs.opts.LocalFiles = []string{"*.tmp"}
	if e := w.writeFile(t, "/Projects/save.tmp", []byte("precious")); e != OK {
		t.Fatal(e)
	}
	w.api.setNoStorage(true)
	if e := w.fs.Rename("/Projects/save.tmp", "/Projects/notes.txt"); e == OK {
		t.Fatal("a rename whose upload failed succeeded")
	}
	if _, e := w.stat(t, "/Projects/notes.txt"); e != ENOENT {
		t.Fatalf("notes.txt after the failure: %v", e)
	}
	if got := w.readAll(t, "/Projects/save.tmp", 64); string(got) != "precious" {
		t.Fatalf("the local file is lost: %q", got)
	}
	w.api.setNoStorage(false)
	if e := w.fs.Rename("/Projects/save.tmp", "/Projects/notes.txt"); e != OK {
		t.Fatalf("Rename = %v", e)
	}
	if got, ok := w.api.content(w.projects, "", "notes.txt"); !ok || string(got) != "precious" {
		t.Fatalf("API content = %q, %v", got, ok)
	}
}

func TestLocalFileRenamedOverAnAPIFileIsSent(t *testing.T) {
	// A local name the dataroom holds: the local file must not hide it.
	w := newWorld(t)
	w.fs.opts.LocalFiles = []string{"*.tmp"}
	w.api.file(w.projects, "", "held.tmp", []byte("old"))
	if e := w.writeFile(t, "/Projects/new.tmp", []byte("new content")); e != OK {
		t.Fatal(e)
	}
	if e := w.fs.Rename("/Projects/new.tmp", "/Projects/held.tmp"); e != OK {
		t.Fatalf("Rename = %v", e)
	}
	if got, ok := w.api.content(w.projects, "", "held.tmp"); !ok || string(got) != "new content" {
		t.Fatalf("API content = %q, %v", got, ok)
	}
	if n := w.fs.LocalFiles(); n != 0 {
		t.Fatalf("LocalFiles = %d", n)
	}
}

func TestAuthErrorsAreReported(t *testing.T) {
	w := newWorld(t)
	var calls atomic.Int32
	w.fs.opts.OnAuthError = func() { calls.Add(1) }
	if got := w.readAll(t, "/Projects/Readme.md", 64); string(got) != "hello" {
		t.Fatalf("read = %q", got)
	}
	if calls.Load() != 0 {
		t.Fatal("reported without a refusal")
	}
	w.api.mu.Lock()
	w.api.unauthorized = true
	w.api.mu.Unlock()
	// A listing and a write the API refuses.
	_ = w.fs.Readdir("/Projects/docs", func(string, *Stat, int64) bool { return true }, 0, NoHandle)
	e, fh := w.fs.Create("/Projects/x.txt", FlagWrite|FlagExcl, 0o644)
	if e == OK {
		w.fs.Write("/Projects/x.txt", []byte("x"), 0, fh)
		_ = w.fs.Flush("/Projects/x.txt", fh)
		_ = w.fs.Release("/Projects/x.txt", fh)
	}
	if calls.Load() == 0 {
		t.Fatal("a 401 of the API was not reported")
	}
	w.api.mu.Lock()
	w.api.unauthorized = false
	w.api.mu.Unlock()
}
