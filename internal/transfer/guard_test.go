package transfer

import (
	"errors"
	"math"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestWrittenAs(t *testing.T) {
	for _, c := range []struct {
		listed, local string
		want          bool
	}{
		{"a.txt", "a.txt", true},
		{"Dir/a.txt", "dir/a.txt", true}, // the first spelling of a folder wins
		{"a.txt", "a (2).txt", true},
		{".env", " (2).env", true},
		{"a", "a (12)", true},
		{"a<b>.", "a_b__", true},
		{"a.", "a (2).", true},
		{"CON.txt", "_CON.txt", true},
		{"b. (2)", "b (2). (2)", true},
		{"x\x1b", "x_ (2)", true},
		{"../a", "_/a", true},
		{"/x//./a", "x/a", true},
		{"a\x1b", "a_", true},
		{"", "_", true},
		{"a.txt", "b.txt", false},
		{"a.txt", "a.exe", false},
		{"a.txt", "a.txt.exe", false},
		{"a.txt", "a (x).txt", false},
		{"a.txt", "sub/a.txt", false},
		{"one/a", "two/a", false},
	} {
		if got := slices.Contains(writtenKeys(c.local), key(nameParts(c.listed))); got != c.want {
			t.Errorf("writtenAs(%q, %q) = %t", c.listed, c.local, got)
		}
	}
}

func TestListable(t *testing.T) {
	for name, c := range map[string]struct {
		files []ReceivedFile
		want  bool
	}{
		"ok":       {[]ReceivedFile{{Size: 0}, {Size: math.MaxInt64}}, true},
		"negative": {[]ReceivedFile{{Size: -1}}, false},
		"overflow": {[]ReceivedFile{{Size: math.MaxInt64}, {Size: 1}}, false},
		"too many": {make([]ReceivedFile, maxReceivedFiles+1), false},
	} {
		if got := listable(c.files); got != c.want {
			t.Errorf("%s: %t", name, got)
		}
	}
}

func TestGuard(t *testing.T) {
	listed := []ReceivedFile{{Name: "a", Size: 3}, {Name: "empty", Size: 0}}
	for name, c := range map[string]struct {
		run  func(t *testing.T, g *guard, write func(name, content string))
		want error
	}{
		"as listed": {func(_ *testing.T, g *guard, write func(string, string)) {
			write("a", "123")
			write("empty", "")
		}, nil},
		"too long": {func(_ *testing.T, g *guard, _ func(string, string)) {
			g.progress("a", 2, 3)
			g.progress("a", 2, 3)
		}, errContent},
		"other size": {func(_ *testing.T, g *guard, _ func(string, string)) { g.progress("a", 1, 4) }, errContent},
		"other name": {func(_ *testing.T, g *guard, _ func(string, string)) { g.progress("b", 3, 3) }, errContent},
		"added":      {func(_ *testing.T, _ *guard, write func(string, string)) { write("new", "") }, errContent},
		"twice": {func(_ *testing.T, _ *guard, write func(string, string)) {
			write("a", "123")
			write("a (2)", "123")
		}, errContent},
		"cut short": {func(_ *testing.T, _ *guard, write func(string, string)) { write("a", "1") }, errContent},
		"folder replaced": {func(t *testing.T, g *guard, _ func(string, string)) {
			t.Helper()
			if err := os.Rename(g.dir, g.dir+".old"); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(t.TempDir(), g.dir); err != nil {
				t.Skip(err) // Windows without the right to make links
			}
			g.progress("a", 3, 3)
		}, errFolder},
	} {
		t.Run(name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "d")
			if err := os.Mkdir(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			// From a handle, as the download does: on Windows, os.Stat reads
			// the identity when it is compared, once the folder is replaced.
			pin, err := os.Open(dir) //nolint:gosec // G304: a folder of the test
			if err != nil {
				t.Fatal(err)
			}
			folder, err := pin.Stat()
			_ = pin.Close()
			if err != nil {
				t.Fatal(err)
			}
			cancelled := false
			g := newGuard(dir, folder, listed, func() { cancelled = true })
			c.run(t, g, func(name, content string) {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
					t.Fatal(err)
				}
				if content != "" {
					g.progress(name, len(content), int64(len(content)))
				}
				g.complete(name)
			})
			if !errors.Is(g.err, c.want) || cancelled != (c.want != nil) {
				t.Errorf("err = %v, cancelled = %t", g.err, cancelled)
			}
			if c.want == nil && g.missing() {
				t.Error("missing")
			}
		})
	}
}

// A download whose files differ from the ones shown ends as such.
func TestDownloadHeldToTheList(t *testing.T) {
	for name, files := range map[string][]ReceivedFile{
		"added":   {{Name: "s3cret.txt", Size: 5}},
		"missing": {{Name: "s3cret.txt", Size: 5}, {Name: "sub/s3cret.txt", Size: 5}, {Name: "c", Size: 1}},
		"renamed": {{Name: "other", Size: 5}, {Name: "sub/s3cret.txt", Size: 5}},
		"resized": {{Name: "s3cret.txt", Size: 4}, {Name: "sub/s3cret.txt", Size: 5}},
	} {
		t.Run(name, func(t *testing.T) {
			e := newReceiveEnv(t)
			e.opened()
			e.Receiver.mu.Lock()
			e.Receiver.opened.Files = files
			e.Receiver.mu.Unlock()
			e.StartDownload("t0", e.dir)
			if d := e.ended(); d.Phase != DownloadFailed || d.Problem != ProblemContent {
				t.Errorf("download = %+v", d)
			}
			e.logIsClean()
		})
	}
}
