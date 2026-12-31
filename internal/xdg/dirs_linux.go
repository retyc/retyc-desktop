package xdg

import (
	"bufio"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

// DataHome returns the folder of the data of the applications of the user.
func DataHome() (string, error) { return base("XDG_DATA_HOME", ".local", "share") }

// ConfigHome returns the folder of the settings of the applications of the
// user.
func ConfigHome() (string, error) { return base("XDG_CONFIG_HOME", ".config") }

// CacheHome returns the folder of what the applications of the user can make
// again.
func CacheHome() (string, error) { return base("XDG_CACHE_HOME", ".cache") }

// RuntimeDir returns the folder of the sockets and locks of the session, "" when
// there is none that is the user's own. The one of the system comes first: the
// environment names another one in a terminal inside a snap, or after a su.
func RuntimeDir() string {
	return firstOwn("/run/user/"+strconv.Itoa(os.Getuid()), os.Getenv("XDG_RUNTIME_DIR"))
}

func firstOwn(dirs ...string) string {
	for _, dir := range dirs {
		var st unix.Stat_t
		if filepath.IsAbs(dir) && unix.Stat(dir, &st) == nil && st.Mode&unix.S_IFMT == unix.S_IFDIR &&
			int(st.Uid) == os.Getuid() {
			return filepath.Clean(dir)
		}
	}

	return ""
}

// base returns the folder that the environment names, or its default in the
// home directory. A relative one is ignored, as the specification says.
func base(name string, def ...string) (string, error) {
	if dir := os.Getenv(name); filepath.IsAbs(dir) {
		return filepath.Clean(dir), nil
	}
	home, err := home()
	if err != nil {
		return "", err
	}

	return filepath.Join(append([]string{home}, def...)...), nil
}

// Home returns the home directory of the user, "" when unknown.
func Home() string {
	dir, err := home()
	if err != nil {
		return ""
	}

	return dir
}

func home() (string, error) {
	dir, err := os.UserHomeDir()
	if err == nil && !filepath.IsAbs(dir) {
		err = errors.New("the home directory is not an absolute path")
	}

	return dir, err
}

// The folders of UserDir.
const (
	Documents = "DOCUMENTS"
	Downloads = "DOWNLOAD"
)

// UserDir returns a folder of the user, whatever its name in their language, or
// "" when there is none.
func UserDir(name string) string {
	home, err := home()
	if err != nil {
		return ""
	}
	config, err := ConfigHome()
	if err != nil {
		return ""
	}
	f, err := os.Open(filepath.Join(config, "user-dirs.dirs")) //nolint:gosec // G304: a file of the user
	if err != nil {
		// No desktop wrote it: the names in English.
		return filepath.Join(home, map[string]string{Documents: "Documents", Downloads: "Downloads"}[name])
	}
	defer func() { _ = f.Close() }()
	dir := ""
	for lines := bufio.NewScanner(f); lines.Scan(); {
		if d, ok := userDir(lines.Text(), name, home); ok {
			dir = d // the last one counts, as for a shell
		}
	}

	return dir
}

// userDir reads a line of user-dirs.dirs, XDG_x_DIR="$HOME/y" or "/y": the only
// forms there are (user-dirs.dirs(5)), with the escapes of a shell.
func userDir(line, name, home string) (string, bool) {
	value, ok := strings.CutPrefix(strings.TrimSpace(line), "XDG_"+name+"_DIR=")
	if !ok || len(value) < 2 || value[0] != '"' || value[len(value)-1] != '"' {
		return "", false
	}
	value, inHome := strings.CutPrefix(value[1:len(value)-1], "$HOME")
	var dir strings.Builder
	for i := 0; i < len(value); i++ {
		if value[i] == '\\' && i+1 < len(value) {
			i++
		}
		dir.WriteByte(value[i])
	}
	switch path := dir.String(); {
	case inHome && (path == "" || path[0] == '/'):
		return filepath.Join(home, path), true
	case !inHome && filepath.IsAbs(path):
		return filepath.Clean(path), true
	}

	return "", false
}
