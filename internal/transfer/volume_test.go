//go:build !windows

package transfer

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Where a volume gives a file another identity at each opening, its size and
// date stand in; elsewhere another file stays refused.
func TestUnstableIDs(t *testing.T) {
	for name, c := range map[string]struct {
		stable  bool
		content string
		later   time.Duration
		want    Problem
	}{
		"stable":     {true, "mine", 0, ProblemFileReplaced},
		"unstable":   {false, "mine", 0, ""},
		"other size": {false, "other", 0, ProblemFileReplaced},
		"other date": {false, "mine", time.Minute, ProblemFileReplaced},
	} {
		t.Run(name, func(t *testing.T) {
			keeps := stableIDs
			stableIDs = func(*os.File) bool { return c.stable }
			t.Cleanup(func() { stableIDs = keeps })
			path := filepath.Join(t.TempDir(), "a")
			sources := added(t, path, "mine")
			// Another inode under the same name, as such a volume would show.
			if err := os.Rename(path, path+".old"); err != nil {
				t.Fatal(err)
			}
			date := sources[0].info.ModTime().Add(c.later)
			if err := os.WriteFile(path, []byte(c.content), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Chtimes(path, date, date); err != nil {
				t.Fatal(err)
			}
			_, release, f := hold(sources)
			release()
			var got Problem
			if f != nil {
				got = f.Problem
			}
			if got != c.want {
				t.Errorf("problem = %q, want %q", got, c.want)
			}
		})
	}
}

func TestGuardUnstableFolder(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "d")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	// The identity of another folder, as a volume that does not keep it.
	other, err := os.Stat(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	_, cancel := context.WithCancel(context.Background())
	defer cancel()
	g := newGuard(dir, other, nil, cancel)
	g.anyFolder = true
	if g.checkFolder(); g.err != nil {
		t.Errorf("folder: %v", g.err)
	}
	if err := os.Rename(dir, dir+".old"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(dir+".old", dir); err != nil {
		t.Fatal(err)
	}
	if g.checkFolder(); !errors.Is(g.err, errFolder) {
		t.Errorf("link: %v", g.err)
	}
}
