package unsent

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

func file(name, content string) File {
	return File{
		Name: name, Size: int64(len(content)), Content: strings.NewReader(content),
		ModTime: time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC),
	}
}

func contents(t *testing.T, dir string) map[string]string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, e := range entries {
		b, err := os.ReadFile(filepath.Join(dir, e.Name())) //nolint:gosec // G304: a test folder
		if err != nil {
			t.Fatal(err)
		}
		out[e.Name()] = string(b)
	}

	return out
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestKeepNeverOverwrites(t *testing.T) {
	dir, spool := filepath.Join(t.TempDir(), "Non envoyés"), t.TempDir()
	s := New(dir, nil)
	if s.State().Files {
		t.Fatal("files in a missing folder")
	}
	keep := s.Keeper(spool)
	for _, content := range []string{"one", "two", "three"} {
		if out := keep(file("plan.docx", content)); out != Saved {
			t.Fatalf("keep = %v", out)
		}
	}
	got := contents(t, dir)
	if len(got) != 3 || got["plan.docx"] != "one" || got["plan (2).docx"] != "two" || got["plan (3).docx"] != "three" {
		t.Fatalf("folder = %v", got)
	}
	info, err := os.Stat(filepath.Join(dir, "plan.docx"))
	if err != nil || !info.ModTime().Equal(file("", "").ModTime) {
		t.Fatalf("modification time: %v, %v", info, err)
	}
	if runtime.GOOS != "windows" {
		d, err := os.Stat(dir)
		if err != nil || info.Mode().Perm() != 0o600 || d.Mode().Perm() != 0o700 {
			t.Fatalf("modes: %v, %v", info.Mode(), d.Mode())
		}
	}
	if HoldsSpools(spool) || !s.State().Files {
		t.Fatal("a record is left, or the files are not seen")
	}
}

func TestLocalName(t *testing.T) {
	for in, want := range map[string]string{
		"rapport.pdf": "rapport.pdf", "../../etc/hosts": ".._.._etc_hosts", `C:\x`: "C__x", "a\x00b\n.txt": "a_b_.txt",
		"..": "Fichier", "": "Fichier", "nul.txt": "_nul.txt", "end. .": "end", ".profile": ".profile",
		"\u202egpj.exe": "_gpj.exe", "\xff.txt": "_.txt", ".retyc-x.part": "_.retyc-x.part",
	} {
		if got := localName(in, false); got != want {
			t.Errorf("localName(%q) = %q, want %q", in, got, want)
		}
	}
	if got := localName("plan.docx", true); got != "plan (incomplet).docx" {
		t.Errorf("incomplete = %q", got)
	}
	long := localName(strings.Repeat("é", 300)+".docx", true)
	if len(long) > 200 || !strings.HasSuffix(long, "é (incomplet).docx") {
		t.Errorf("long name = %q (%d bytes)", long, len(long))
	}
}

// brokenContent fails after some bytes, as a disk does.
type brokenContent struct{ *bytes.Reader }

func (b brokenContent) ReadAt(p []byte, off int64) (int, error) {
	if off > 0 {
		return 0, errors.New("reading secret-name.docx failed")
	}

	return b.Reader.ReadAt(p[:min(len(p), 4)], off)
}

func TestFailedCopyHoldsTheSpool(t *testing.T) {
	dir, spool := filepath.Join(t.TempDir(), "kept"), t.TempDir()
	var log strings.Builder
	s := New(dir, func(format string, args ...any) { fmt.Fprintf(&log, format+"\n", args...) })
	f := file("secret-name.docx", "0123456789")
	f.Content = brokenContent{bytes.NewReader([]byte("0123456789"))}
	if out := s.Keeper(spool)(f); out != Held {
		t.Fatalf("keep = %v, want Held", out)
	}
	if strings.Contains(log.String(), "secret") {
		t.Fatalf("a name reached the log: %s", log.String())
	}
	if got := contents(t, dir); len(got) != 0 {
		t.Fatalf("a partial copy is left: %v", got)
	}
	if st := s.State(); st.Files || st.Held != 1 || !HoldsSpools(spool) {
		t.Fatalf("state = %+v", st)
	}

	// The next start: the spool the core left, whose content could not be
	// read for its record, and one of a crash, which may hold nothing true.
	write(t, filepath.Join(spool, "retyc-spool-1"), "0123456789")
	write(t, filepath.Join(spool, "retyc-spool-2"), "crash")
	write(t, filepath.Join(spool, "mine.txt"), "mine")
	next := New(dir, nil)
	var told Batch
	next.Listen(func(b Batch) { told = b }, nil)
	next.Recover(spool, "")
	next.Flush()
	got := contents(t, dir)
	if len(got) != 1 || got["secret-name (incomplet).docx"] != "0123456789" {
		t.Fatalf("recovered = %v", got)
	}
	if left := contents(t, spool); len(left) != 2 || left["mine.txt"] != "mine" || HoldsSpools(spool) {
		t.Fatalf("left in the spool directory: %v", left)
	}
	if told != (Batch{Saved: 1}) {
		t.Fatalf("notice = %+v", told)
	}
}

// The spool of a crash has the size of a held file, and nothing but zeros: its
// version was never downloaded.
func TestRecoverTellsAHeldFileFromACrash(t *testing.T) {
	dir, spool := t.TempDir(), t.TempDir()
	for _, f := range []File{file("a.txt", "aaaa"), file("b.txt", "bbbb")} {
		if _, err := hold(spool, f); err != nil {
			t.Fatal(err)
		}
	}
	for i, content := range []string{"\x00\x00\x00\x00", "bbbb", "aaaa"} {
		write(t, filepath.Join(spool, fmt.Sprintf("retyc-spool-%d", i)), content)
	}
	if moved, left := Recover(dir, spool); moved != 2 || left != 0 {
		t.Fatalf("Recover = %d, %d", moved, left)
	}
	if got := contents(t, dir); len(got) != 2 || got["a.txt"] != "aaaa" || got["b.txt"] != "bbbb" {
		t.Fatalf("recovered = %q", got)
	}
}

func TestNothingToKeep(t *testing.T) {
	dir, spool := filepath.Join(t.TempDir(), "kept"), t.TempDir()
	s := New(dir, nil)
	var told Batch
	s.Listen(func(b Batch) { told = b }, nil)
	if out := s.Keeper(spool)(File{Name: "a.txt"}); out != Unchanged {
		t.Fatalf("keep = %v", out)
	}
	s.Flush()
	if st := s.State(); st != (State{}) || HoldsSpools(spool) || told != (Batch{Unchanged: 1}) {
		t.Fatalf("state %+v, told %+v", st, told)
	}
}

// Two large held spools alike at both ends: which is which is not known, so
// neither takes a name that may be the other's.
func TestRecoverDoesNotGuessNames(t *testing.T) {
	dir, spool := t.TempDir(), t.TempDir()
	same := strings.Repeat("s", 2*sampleSize+1)
	for i, name := range []string{"a.txt", "b.txt"} {
		if _, err := hold(spool, file(name, same)); err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(spool, fmt.Sprintf("retyc-spool-%d", i)), same)
	}
	if moved, left := Recover(dir, spool); moved != 2 || left != 0 {
		t.Fatalf("Recover = %d, %d", moved, left)
	}
	if got := contents(t, dir); len(got) != 2 || got["Fichier récupéré"] == "" || got["Fichier récupéré (2)"] == "" {
		t.Fatalf("recovered %d files", len(got))
	}
}

func TestRecoverThatFailsKeepsTheRecords(t *testing.T) {
	spool := t.TempDir()
	blocked := filepath.Join(t.TempDir(), "file")
	write(t, blocked, "x")
	if _, err := hold(spool, file("a.txt", "same")); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(spool, "retyc-spool-1"), "same")
	if moved, left := Recover(blocked, spool); moved != 0 || left != 1 || !HoldsSpools(spool) {
		t.Fatalf("Recover = %d, %d, held %t", moved, left, HoldsSpools(spool))
	}
}

func TestNoticesAreGathered(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var mu sync.Mutex // the notices come from timers
		var got []Batch
		s := New(t.TempDir(), nil)
		s.Listen(func(b Batch) {
			mu.Lock()
			defer mu.Unlock()
			got = append(got, b)
		}, nil)
		for range 100 {
			s.note(Saved)
		}
		s.note(Held)
		time.Sleep(gatherTime)
		synctest.Wait()
		if len(got) != 1 || got[0] != (Batch{Saved: 100, Held: 1}) {
			t.Fatalf("notices = %+v", got)
		}
		// Failures one after the other, for an hour.
		for range 60 {
			s.note(Saved)
			time.Sleep(time.Minute)
		}
		synctest.Wait()
		if len(got) < 2 || len(got) > 7 {
			t.Fatalf("%d notices in an hour", len(got))
		}
		s.note(Saved)
		s.Flush() // the agent quits
		s.Flush()
		total := 0
		for _, b := range got {
			total += b.Saved
		}
		if total != 161 {
			t.Fatalf("%d files told, want 161", total)
		}
	})
}
