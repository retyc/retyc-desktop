//go:build !windows

package transfer

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// added is the source of a new file of content, as the draft holds it.
func added(t *testing.T, path, content string) []source {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	items, _ := expand(context.Background(), []string{path})
	if len(items) != 1 {
		t.Fatalf("items = %d", len(items))
	}

	return []source{{file: items[0].files[0], name: items[0].name}}
}

func TestHoldRefusesAnotherFile(t *testing.T) {
	// Whatever the volume of the tests: a container has an overlay.
	keeps := stableIDs
	stableIDs = func(*os.File) bool { return true }
	t.Cleanup(func() { stableIDs = keeps })
	other := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(other, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, replace := range map[string]func(path string) error{
		"link":    func(path string) error { return os.Symlink(other, path) },
		"file":    func(path string) error { return os.WriteFile(path, []byte("mine"), 0o600) },
		"pipe":    func(path string) error { return syscall.Mkfifo(path, 0o600) },
		"folder":  func(path string) error { return os.Mkdir(path, 0o700) },
		"nothing": func(string) error { return nil },
		"parent": func(path string) error {
			dir, elsewhere := filepath.Dir(path), t.TempDir()
			if err := os.WriteFile(filepath.Join(elsewhere, "a"), []byte("mine"), 0o600); err != nil {
				return err
			}
			if err := os.Rename(dir, dir+".old"); err != nil {
				return err
			}

			return os.Symlink(elsewhere, dir)
		},
	} {
		t.Run(name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "d")
			if err := os.Mkdir(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(dir, "a")
			sources := added(t, path, "mine")
			// Kept under another name, so that its inode is not used again.
			if err := os.Rename(path, path+".old"); err != nil {
				t.Fatal(err)
			}
			if err := replace(path); err != nil {
				t.Fatal(err)
			}
			want := ProblemFileReplaced
			if name == "nothing" {
				want = ProblemFile
			}
			_, release, f := hold(sources)
			release()
			if f == nil || f.Problem != want || f.Name != "a" {
				t.Errorf("failure = %+v, want %s", f, want)
			}
		})
	}
}

// The core opens the path it is given after the check: it must reach the file
// checked even when the name is swapped in between.
func TestHeldFileIsTheOneRead(t *testing.T) {
	dir := t.TempDir()
	path, other := filepath.Join(dir, "a"), filepath.Join(dir, "secret")
	sources := added(t, path, "mine")
	size, release, f := hold(sources)
	defer release()
	if f != nil || size != 4 {
		t.Fatalf("hold = %d, %+v", size, f)
	}
	if err := os.WriteFile(other, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(other, path); err != nil {
		t.Fatal(err)
	}
	r, err := os.Open(sources[0].open)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close() //nolint:errcheck // only read
	if b, err := io.ReadAll(r); err != nil || string(b) != "mine" {
		t.Errorf("read %q, %v", b, err)
	}
}
