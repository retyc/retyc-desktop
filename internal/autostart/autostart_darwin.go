package autostart

import (
	"fmt"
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

	return writeFile(path, []byte(launchAgent))
}

// Disable removes the launch agent; none is no error.
func Disable() error {
	path, err := launchAgentPath()
	if err != nil {
		return err
	}

	return removeFile(path)
}

func launchAgentPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("autostart: %w", err)
	}

	return filepath.Join(home, "Library", "LaunchAgents", label+".plist"), nil
}
