package transfer

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
)

// write creates the file path with size bytes, and its folders.
func write(t *testing.T, path string, size int) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, make([]byte, size), 0o600); err != nil {
		t.Fatal(err)
	}

	return path
}

func TestExpand(t *testing.T) {
	dir := t.TempDir()
	file := write(t, filepath.Join(dir, "a.txt"), 3)
	folder := filepath.Join(dir, "Dossier")
	write(t, filepath.Join(folder, "b.txt"), 5)
	write(t, filepath.Join(folder, "sub", "c.txt"), 0)
	for _, d := range []string{filepath.Join(folder, "vide"), filepath.Join(dir, "Vide")} {
		if err := os.Mkdir(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}

	items, skipped := expand(context.Background(), []string{
		file, folder + string(filepath.Separator), filepath.Join(dir, "Vide"), filepath.Join(dir, "absent"),
		filepath.VolumeName(dir) + string(filepath.Separator),
	})
	if len(items) != 2 {
		t.Fatalf("items = %+v", items)
	}
	if it := items[0]; it.name != "a.txt" || it.dir || it.size() != 3 || len(it.files) != 1 || it.files[0].rel != "" {
		t.Errorf("file = %+v", it)
	}
	if it := items[1]; it.name != "Dossier" || !it.dir || it.size() != 5 || len(it.files) != 2 ||
		it.files[0].rel != "b.txt" || it.files[1].rel != "sub/c.txt" {
		t.Errorf("folder = %+v", it)
	}
	var reasons []Reason
	for _, s := range skipped {
		reasons = append(reasons, s.Reason)
	}
	if !slices.Equal(reasons, []Reason{SkipEmpty, SkipEmpty, SkipUnreadable, SkipRoot}) ||
		skipped[0].Name != "Dossier/vide" || skipped[1].Name != "Vide" {
		t.Errorf("skipped = %+v", skipped)
	}
}

func TestExpandReportsWhatItLeavesOut(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs the names and the modes of Unix")
	}
	dir := t.TempDir()
	folder := filepath.Join(dir, "D")
	write(t, filepath.Join(folder, "ok.txt"), 1)
	write(t, filepath.Join(folder, `back\slash`), 1)
	write(t, filepath.Join(folder, "c:x"), 1)
	outside := write(t, filepath.Join(dir, "outside", "x"), 1)
	if err := os.Symlink(outside, filepath.Join(folder, "link")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Dir(outside), filepath.Join(folder, "linkdir")); err != nil {
		t.Fatal(err)
	}
	want := map[Skipped]bool{
		{`D/back\slash`, SkipName}: true, {"D/c:x", SkipName}: true,
		{"D/link", SkipLink}: true, {"D/linkdir", SkipLink}: true,
	}
	if os.Getuid() != 0 {
		if err := os.Chmod(write(t, filepath.Join(folder, "locked"), 1), 0); err != nil {
			t.Fatal(err)
		}
		want[Skipped{"D/locked", SkipUnreadable}] = true
	}

	items, skipped := expand(context.Background(), []string{folder, filepath.Join(folder, "link")})
	want[Skipped{"link", SkipLink}] = true
	if len(items) != 1 || len(items[0].files) != 1 || items[0].files[0].rel != "ok.txt" {
		t.Errorf("items = %+v", items)
	}
	if len(skipped) != len(want) {
		t.Errorf("skipped = %+v", skipped)
	}
	for _, s := range skipped {
		if !want[s] {
			t.Errorf("unexpected %+v", s)
		}
	}
}

func TestExpandStopsWithItsContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if items, skipped := expand(ctx, []string{t.TempDir()}); len(items)+len(skipped) != 0 {
		t.Fatalf("expand = %+v, %+v", items, skipped)
	}
}

func TestFirstFolder(t *testing.T) {
	dir := t.TempDir()
	file := write(t, filepath.Join(dir, "f"), 1)
	if got := FirstFolder("", filepath.Join(dir, "gone"), file, dir, os.TempDir()); got != dir {
		t.Errorf("FirstFolder = %q", got)
	}
	if got := FirstFolder("", file); got != "" {
		t.Errorf("FirstFolder without a folder = %q", got)
	}
}

func TestUniqueName(t *testing.T) {
	taken := map[string]bool{}
	for _, tt := range []struct {
		name string
		dir  bool
		want string
	}{
		{"a.txt", false, "a.txt"},
		{"A.TXT", false, "A (2).TXT"},
		{"a.txt", false, "a (3).txt"},
		{"v1.0", true, "v1.0"},
		{"v1.0", true, "v1.0 (2)"},
		{".env", false, ".env"},
		{".env", false, ".env (2)"},
	} {
		if got := uniqueName(taken, tt.name, tt.dir); got != tt.want {
			t.Errorf("uniqueName(%q) = %q, want %q", tt.name, got, tt.want)
		}
	}
}
