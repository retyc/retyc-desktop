package settings

import (
	"path/filepath"

	"github.com/retyc/retyc-desktop/internal/xdg"
)

// dataHome returns where the directory of the agent is, and its name, which is
// the one of the program as the other ones there.
func dataHome() (base, name string, err error) {
	base, err = xdg.DataHome()

	return base, "retyc-desktop", err
}

// runtimeDir is replaced by the tests, which must not touch the lock of a real
// agent.
var runtimeDir = xdg.RuntimeDir

// SessionLock is the file the running agent holds on Linux: one for the session,
// as there is one agent on its bus, wherever a launch looks for its data. Without
// a folder of the session it is Lock.
func (p Paths) SessionLock() string {
	if dir := runtimeDir(); dir != "" {
		return filepath.Join(dir, xdg.AppID+".lock")
	}

	return p.Lock()
}

// extraPaths returns what WebKitGTK keeps of the window, under the application
// ID, and the lock of the agent with its state (package handover).
func extraPaths(p Paths) []string {
	lock := p.SessionLock()
	extra := []string{lock, lock + ".state", p.Lock(), p.Lock() + ".state"}
	for _, home := range []func() (string, error){xdg.DataHome, xdg.CacheHome} {
		if dir, err := home(); err == nil {
			extra = append(extra, filepath.Join(dir, xdg.AppID))
		}
	}

	return extra
}
