package xdg

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

func TestStaleFileManager(t *testing.T) {
	share, proc := t.TempDir(), t.TempDir()
	write := func(path, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	boot := time.Now().Add(-time.Hour)
	write(filepath.Join(proc, "stat"), fmt.Sprintf("cpu 1 2 3\nbtime %d\nprocesses 4\n", boot.Unix()))
	run := func(pid int, name string, after time.Duration) {
		write(filepath.Join(proc, strconv.Itoa(pid), "stat"), fmt.Sprintf("%d (%s) S 1 %s%d 0 0\n", pid, name,
			"1 1 0 -1 4194304 0 0 0 0 0 0 0 0 20 0 1 0 ", int64(after.Seconds())*clockTicks))
	}
	want := func(what, name string) {
		t.Helper()
		if m, stale := staleFileManager(share, proc); m.Name != name || stale != (name != "") {
			t.Errorf("%s: %q, %t; want %q", what, m.Name, stale, name)
		}
	}
	run(10, "caja", time.Minute)
	want("without the package", "")
	if err := os.Mkdir(filepath.Join(share, packageFolder), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, ok := birth(filepath.Join(share, packageFolder)); !ok {
		t.Skip("this file system does not tell when a folder was created")
	}
	want("without the extension", "")
	write(filepath.Join(share, "caja-python/extensions/retyc_send_caja.py"), "")
	write(filepath.Join(share, "nautilus-python/extensions/retyc_send.py"), "")
	want("started before", "caja")
	run(10, "caja", 2*time.Hour)
	want("started again", "")
	run(11, "a ) S (caja", time.Minute)
	want("another program", "")
	run(12, "nautilus", time.Minute)
	want("nautilus", "nautilus")
}

// This process, in the real /proc: its start is known to a few seconds.
func TestProcessStart(t *testing.T) {
	boot, ok := bootTime("/proc")
	_, ticks, read := process("/proc/self/stat")
	if !ok || !read {
		t.Fatal("no start")
	}
	since := time.Since(boot.Add(time.Duration(ticks) * time.Second / clockTicks))
	if since < -2*time.Second || since > time.Hour {
		t.Errorf("started %s ago", since)
	}
}
