package autostart

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/retyc/retyc-desktop/internal/xdg"
)

// entry returns the file that starts the program exe with the session (Desktop
// Entry and Autostart specifications). TryExec makes it inert once the package
// is removed: the file is the user's, which no package touches.
func entry(exe string) (string, error) {
	if strings.IndexFunc(exe, func(r rune) bool { return r < ' ' || r == 0x7f }) >= 0 || !filepath.IsAbs(exe) {
		return "", errors.New("autostart: the path of the program cannot be written in an entry")
	}

	return `[Desktop Entry]
Type=Application
Name=Retyc
Icon=` + xdg.AppID + `
TryExec=` + escape(exe) + `
Exec=` + escape(quote(exe)) + ` ` + Flag + `
Terminal=false
StartupNotify=false
X-GNOME-Autostart-enabled=true
`, nil
}

// escape writes s as a string value of an entry.
func escape(s string) string { return strings.ReplaceAll(s, `\`, `\\`) }

// quote writes arg as one argument of Exec, where "%" starts a field code.
func quote(arg string) string {
	return `"` + strings.NewReplacer(`"`, `\"`, "`", "\\`", `$`, `\$`, `\`, `\\`, `%`, `%%`).Replace(arg) + `"`
}

// turnedOff finds what the tools of the desktops write in an entry that the user
// turned off.
var turnedOff = regexp.MustCompile(`(?m)^(Hidden=true|X-GNOME-Autostart-enabled=false)\s*$`)

// Enable writes the entry, which the desktop reads at the next login. Left alone
// when it is right already, or when the user turned it off in the settings of
// the desktop.
func Enable() error {
	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("autostart: %w", pathless(err))
	}
	content, err := entry(exe)
	if err != nil {
		return err
	}
	path, err := entryPath()
	if err != nil {
		return err
	}

	if got, err := os.ReadFile(path); err == nil && turnedOff.Match(got) { //nolint:gosec // G304: our own file
		return nil
	}

	return writeFile(path, []byte(content))
}

// Disable removes the entry; none is no error.
func Disable() error {
	path, err := entryPath()
	if err != nil {
		return err
	}

	return removeFile(path)
}

func entryPath() (string, error) {
	config, err := xdg.ConfigHome()
	if err != nil {
		return "", fmt.Errorf("autostart: %w", err)
	}

	return filepath.Join(config, "autostart", xdg.AppID+".desktop"), nil
}
