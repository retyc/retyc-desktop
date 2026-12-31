package settings

import (
	"os"
	"path/filepath"
	"slices"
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

// The user with a full disk chooses another spool_dir, then starts again.
func TestFormerSpoolDirs(t *testing.T) {
	p := Paths{Root: filepath.Join(t.TempDir(), "Retyc")}
	former, unplugged := PrivateSpoolDir(t.TempDir()), PrivateSpoolDir(filepath.Join(t.TempDir(), "missing"))
	if err := os.MkdirAll(p.Root, 0o700); err != nil {
		t.Fatal(err)
	}
	d := NewDrives(p.State())
	d.SetLastDrive("S:")
	for _, dir := range []string{former, unplugged, former} {
		d.UseSpoolDir(dir)
	}
	heldSpool(t, former)
	if got := p.SpoolDirs(t.TempDir()); !slices.Equal(got, []string{former}) {
		t.Fatalf("SpoolDirs = %v", got)
	}
	d.ForgetSpoolDirs() // still held
	if got := LoadState(p.State()).SpoolDirs; !slices.Equal(got, []string{former, unplugged}) {
		t.Fatalf("remembered = %v", got)
	}
	unsent.New(p.Unsent(), nil).Recover(p.SpoolDirs("")...)
	if b, err := os.ReadFile(filepath.Join(p.Unsent(), "plan.txt")); err != nil || string(b) != "plan" {
		t.Fatalf("recovered %q, %v", b, err)
	}
	d.ForgetSpoolDirs()
	if st := LoadState(p.State()); !slices.Equal(st.SpoolDirs, []string{unplugged}) || st.LastDrive != "S:" {
		t.Fatalf("state = %+v", st)
	}
}

func TestEraseSavesTheFilesOfAFormerSpoolDir(t *testing.T) {
	p := Paths{Root: filepath.Join(t.TempDir(), "Retyc")}
	former := PrivateSpoolDir(t.TempDir())
	if err := os.MkdirAll(p.Root, 0o700); err != nil {
		t.Fatal(err)
	}
	NewDrives(p.State()).UseSpoolDir(former)
	heldSpool(t, former)

	// No copy can be made: the file stays, and what tells where it is.
	if err := os.WriteFile(p.Unsent(), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := p.Erase(""); err != nil {
		t.Fatal(err)
	}
	if got := p.SpoolDirs(""); !slices.Equal(got, []string{former}) || !unsent.HoldsSpools(former) {
		t.Fatalf("SpoolDirs = %v", got)
	}

	if err := os.Remove(p.Unsent()); err != nil {
		t.Fatal(err)
	}
	if err := p.Erase(""); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(p.Unsent(), "plan.txt")); err != nil || string(b) != "plan" {
		t.Fatalf("after Erase: %q, %v", b, err)
	}
	for _, path := range []string{former, p.State()} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("%s is left", filepath.Base(path))
		}
	}
}

// A directory the agent does not own (here behind a link) is planted with a
// record and a spool: nothing of it reaches the folder of the user.
func TestPlantedSpoolDirIsNotRecovered(t *testing.T) {
	p := Paths{Root: filepath.Join(t.TempDir(), "Retyc")}
	planted, chosen := t.TempDir(), t.TempDir()
	spool := heldSpool(t, planted)
	links := []string{PrivateSpoolDir(chosen), PrivateSpoolDir(t.TempDir()), p.Spool()}
	if err := os.MkdirAll(p.Root, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, link := range links {
		if err := os.Symlink(planted, link); err != nil {
			t.Skip("no symbolic link: ", err)
		}
	}
	NewDrives(p.State()).UseSpoolDir(links[1])
	if got := p.SpoolDirs(chosen); len(got) != 0 {
		t.Fatalf("SpoolDirs = %v", got)
	}
	if err := p.Erase(chosen); err != nil {
		t.Fatal(err)
	}
	// Neither recovered, nor taken for a file to protect.
	if _, err := os.Lstat(p.Root); !os.IsNotExist(err) {
		t.Fatal("something is left of the agent")
	}
	if _, err := os.Stat(spool); err != nil {
		t.Fatal("the planted directory was touched")
	}
}
