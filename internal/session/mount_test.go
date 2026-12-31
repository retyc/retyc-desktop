package session

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/retyc/retyc-desktop/internal/unsent"
)

// F7: every option of the mount reaches the filesystem. OnAuthError once did
// not, and the drive ignored a revoked login.
func TestMountOptionsReachTheFilesystem(t *testing.T) {
	calls := map[string]int{}
	opts := MountOptions{
		Logf: func(string, ...any) { calls["Logf"]++ }, ReadOnly: true, LocalFiles: []string{"*.swp"}, FirstDrive: 'S',
		OnAuthError: func() { calls["OnAuthError"]++ },
		Keep: func(unsent.File) unsent.Outcome {
			calls["Keep"]++

			return unsent.Held
		},
	}
	in, fs := reflect.ValueOf(opts), opts.filesystem()
	out := reflect.ValueOf(fs)
	for i := range in.NumField() {
		name := in.Type().Field(i).Name
		if in.Field(i).IsZero() {
			t.Errorf("%s: give it a value in this test", name)
		}
		if name == "FirstDrive" {
			continue // for the mounter
		}
		if f := out.FieldByName(name); !f.IsValid() || f.IsZero() {
			t.Errorf("%s does not reach the filesystem", name)
		}
	}
	fs.Logf("")
	fs.OnAuthError()
	if fs.Keep(unsent.File{}) != unsent.Held || calls["Logf"] != 1 || calls["OnAuthError"] != 1 || calls["Keep"] != 1 {
		t.Errorf("calls = %v", calls)
	}
}

// M3: the mount keeps the files that could not be sent, and a logout leaves
// them.
func TestMountKeepsUnsentFiles(t *testing.T) {
	e := newEnv(t, newFakeIDP(t), nil)
	dir := filepath.Join(t.TempDir(), "kept")
	e.backend.cfg.Unsent = unsent.New(dir, nil)
	e.backend.cfg.DefaultSpoolDir = filepath.Join(t.TempDir(), "spool")
	s := e.login(t)
	if err := s.Unlock(ctx(t), []byte(passphrase)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Mount(ctx(t)); err != nil {
		t.Fatal(err)
	}
	e.mounter.mu.Lock()
	keep := e.mounter.opts.Keep
	e.mounter.mu.Unlock()
	if keep == nil || keep(unsent.File{Name: "a.txt", Size: 1, Content: strings.NewReader("a")}) != unsent.Saved {
		t.Fatal("the mount keeps nothing")
	}
	if err := s.Unmount(ctx(t), true); err != nil {
		t.Fatal(err)
	}
	if err := s.Revoke(ctx(t)); err != nil {
		t.Fatal(err)
	}
	if err := e.backend.ForgetAll(); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "a.txt")) //nolint:gosec // G304: a test folder
	if err != nil || string(b) != "a" {
		t.Fatalf("after the logout: %q, %v", b, err)
	}
}
