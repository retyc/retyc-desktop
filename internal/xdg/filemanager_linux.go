package xdg

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

// FileManager is a file manager that reads its extensions when it starts, and
// only then.
type FileManager struct {
	// Name is the one of its process, and of its command.
	Name string
	// extension is the file of the package that it loads, under /usr/share.
	extension string
}

var fileManagers = []FileManager{
	{"caja", "caja-python/extensions/retyc_send_caja.py"},
	{"nautilus", "nautilus-python/extensions/retyc_send.py"},
}

// packageFolder is a folder that only the package has, under /usr/share. An
// upgrade keeps it, so it was created by the first installation.
const packageFolder = "retyc-desktop"

// clockTicks is USER_HZ, the unit of /proc: 100 on amd64 and arm64.
const clockTicks = 100

// StaleFileManager returns the file manager of the user that has been running
// since before the package was installed, and so does not show its entry. Once it
// returns none, it always does: what starts later reads the extension.
func StaleFileManager() (FileManager, bool) { return staleFileManager("/usr/share", "/proc") }

func staleFileManager(share, proc string) (FileManager, bool) {
	installed, ok := birth(filepath.Join(share, packageFolder))
	if !ok {
		return FileManager{}, false // not from a package, or a file system that does not tell
	}
	boot, ok := bootTime(proc)
	if !ok {
		return FileManager{}, false
	}
	entries, err := os.ReadDir(proc)
	if err != nil {
		return FileManager{}, false
	}
	for _, e := range entries {
		if _, err := strconv.Atoi(e.Name()); err != nil || firstOwn(filepath.Join(proc, e.Name())) == "" {
			continue
		}
		name, ticks, ok := process(filepath.Join(proc, e.Name(), "stat"))
		if !ok || !boot.Add(time.Duration(ticks)*time.Second/clockTicks).Before(installed) {
			continue
		}
		for _, m := range fileManagers {
			if m.Name != name {
				continue
			}
			if _, err := os.Stat(filepath.Join(share, m.extension)); err == nil {
				return m, true
			}
		}
	}

	return FileManager{}, false
}

// Quit ends the file manager, which closes its windows, and returns once it is
// asked. MATE starts Caja again by itself; Nautilus starts when it is needed.
func (m FileManager) Quit(ctx context.Context) error {
	return exec.CommandContext(ctx, "/usr/bin/"+m.Name, "-q").Run() //nolint:gosec // G204: one of fileManagers
}

// birth returns when path was created.
func birth(path string) (time.Time, bool) {
	var st unix.Statx_t
	if err := unix.Statx(unix.AT_FDCWD, path, 0, unix.STATX_BTIME, &st); err != nil || st.Mask&unix.STATX_BTIME == 0 {
		return time.Time{}, false
	}

	return time.Unix(st.Btime.Sec, int64(st.Btime.Nsec)), true
}

func bootTime(proc string) (time.Time, bool) {
	data, err := os.ReadFile(filepath.Join(proc, "stat")) //nolint:gosec // G304: /proc
	if err != nil {
		return time.Time{}, false
	}
	for line := range strings.Lines(string(data)) {
		if value, ok := strings.CutPrefix(line, "btime "); ok {
			seconds, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64)

			return time.Unix(seconds, 0), err == nil
		}
	}

	return time.Time{}, false
}

// process reads the name of a process and its start, in ticks since the boot. The
// name is in parentheses and may hold anything, spaces and parentheses included.
func process(stat string) (name string, ticks int64, ok bool) {
	data, err := os.ReadFile(stat) //nolint:gosec // G304: /proc
	if err != nil {
		return "", 0, false
	}
	from, to := bytes.IndexByte(data, '('), bytes.LastIndexByte(data, ')')
	if from < 0 || to < from {
		return "", 0, false
	}
	// The start is the field 22; the first one after the name is the field 3.
	fields := strings.Fields(string(data[to+1:]))
	if len(fields) < 20 {
		return "", 0, false
	}
	ticks, err = strconv.ParseInt(fields[19], 10, 64)

	return string(data[from+1 : to]), ticks, err == nil
}
