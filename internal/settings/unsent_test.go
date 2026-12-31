package settings

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/retyc/retyc-desktop/internal/unsent"
)

// heldSpool leaves in dir a spool held because no copy could be made.
func heldSpool(t *testing.T, dir string) string {
	t.Helper()
	blocked := filepath.Join(t.TempDir(), "file")
	for _, d := range []string{dir, blocked} {
		if err := os.MkdirAll(filepath.Dir(d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(blocked, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	keep := unsent.New(blocked, nil).Keeper(dir)
	if out := keep(unsent.File{Name: "plan.txt", Size: 4, Content: strings.NewReader("plan")}); out != unsent.Held {
		t.Fatalf("keep = %v", out)
	}
	spool := filepath.Join(dir, "retyc-spool-1")
	if err := os.WriteFile(spool, []byte("plan"), 0o600); err != nil {
		t.Fatal(err)
	}

	return spool
}

func TestPurgeLeavesHeldSpools(t *testing.T) {
	dir := t.TempDir()
	spool := heldSpool(t, dir)
	if n := PurgeSpool(dir); n != 0 {
		t.Fatalf("PurgeSpool = %d", n)
	}
	if _, err := os.Stat(spool); err != nil {
		t.Fatal("the held spool is gone")
	}
}

func TestEraseLeavesUnsentFiles(t *testing.T) {
	p := Paths{Root: filepath.Join(t.TempDir(), "Retyc")}
	heldSpool(t, p.Spool())
	if err := p.Erase(""); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(p.Unsent(), "plan.txt")); err != nil || string(b) != "plan" {
		t.Fatalf("after Erase: %q, %v", b, err)
	}
	if _, err := os.Stat(p.Spool()); !os.IsNotExist(err) {
		t.Fatal("the spool directory is left")
	}
}

func TestEraseSavesTheFilesHeldInAChosenSpoolDir(t *testing.T) {
	p := Paths{Root: filepath.Join(t.TempDir(), "Retyc")}
	chosen := t.TempDir()
	heldSpool(t, PrivateSpoolDir(chosen))
	if err := p.Erase(chosen); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(p.Unsent(), "plan.txt")); err != nil || string(b) != "plan" {
		t.Fatalf("after Erase: %q, %v", b, err)
	}
	if _, err := os.Stat(PrivateSpoolDir(chosen)); !os.IsNotExist(err) {
		t.Fatal("the spool directory of the agent is left")
	}
}
