package settings

import (
	"os"
	"runtime"
	"strconv"
)

// MountEnv is the environment variable that enables the drive, which is off
// by default. It takes what strconv.ParseBool accepts.
const MountEnv = "RETYC_DESKTOP_MOUNT"

// MountEnabled reports whether the agent mounts the drive: on Windows, with
// MountEnv set to true. Read it once, at startup.
func MountEnabled(logf func(format string, args ...any)) bool {
	return mountEnabled(runtime.GOOS, os.Getenv(MountEnv), logf)
}

// mountEnabled is MountEnabled for the platform goos and the value of
// MountEnv. A value that is not a boolean is off, and logged without it.
func mountEnabled(goos, value string, logf func(format string, args ...any)) bool {
	if goos != "windows" || value == "" {
		return false
	}
	on, err := strconv.ParseBool(value)
	if err != nil {
		logf("settings: %s is not a boolean: ignored, the drive stays off", MountEnv)

		return false
	}

	return on
}
