package autostart

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// label is the name launchd gives to the launch agent.
const label = "com.retyc.desktop.login"

// launchAgent is the file that starts the agent with the session. It asks
// LaunchServices for it, as a click on the application does: launchd never runs
// our own executable. SMAppService (macOS 13) does, and ties the permission to
// the signature: without a Developer ID, macOS then refuses to start the
// application once it was updated. The price is that the System Settings name
// the item "open".
//
// Without KeepAlive: « Quitter » is final.
const launchAgent = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>` + label + `</string>
	<key>ProgramArguments</key>
	<array>
		<string>/usr/bin/open</string>
		<string>-g</string>
		<string>-b</string>
		<string>com.retyc.desktop</string>
		<string>--args</string>
		<string>` + Flag + `</string>
	</array>
	<key>RunAtLoad</key>
	<true/>
	<key>LimitLoadToSessionType</key>
	<string>Aqua</string>
	<key>AssociatedBundleIdentifiers</key>
	<string>com.retyc.desktop</string>
</dict>
</plist>
`

// Enable writes the launch agent, which launchd reads at the next login. Left
// alone when it is right already: macOS tells the user of each change. The user
// may turn it off in the System Settings, which this does not undo.
func Enable() error {
	path, err := launchAgentPath()
	if err != nil {
		return err
	}
	got, err := os.ReadFile(path) //nolint:gosec // G304: our own file
	if err == nil && bytes.Equal(got, []byte(launchAgent)) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("autostart: %w", pathless(err))
	}
	// Whole or not at all: launchd would refuse half a file.
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(launchAgent), 0o600); err != nil {
		return fmt.Errorf("autostart: %w", pathless(err))
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)

		return fmt.Errorf("autostart: %w", pathless(err))
	}

	return nil
}

// Disable removes the launch agent; none is no error.
func Disable() error {
	path, err := launchAgentPath()
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("autostart: %w", pathless(err))
	}

	return nil
}

func launchAgentPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("autostart: %w", err)
	}

	return filepath.Join(home, "Library", "LaunchAgents", label+".plist"), nil
}

// pathless returns err without the path, which names the user: it is logged.
func pathless(err error) error {
	if p, ok := errors.AsType[*fs.PathError](err); ok {
		return p.Err
	}
	if l, ok := errors.AsType[*os.LinkError](err); ok {
		return l.Err
	}

	return err
}
