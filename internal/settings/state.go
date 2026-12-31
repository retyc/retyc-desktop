package settings

import (
	"encoding/json"
	"fmt"
	"os"
)

// State is what the agent remembers by itself, apart from the settings.
type State struct {
	// LastDrive is the letter the drive was last mounted on ("R:"), tried
	// first when the drive letter is automatic.
	LastDrive string `json:"last_drive,omitempty"`
	// SpoolDirs are the directories (PrivateSpoolDir) the drive was mounted
	// with: a file that could not be sent may wait in one the settings no
	// longer name.
	SpoolDirs []string `json:"spool_dirs,omitempty"`
}

// LoadState reads the state at path; a missing or unreadable file is an
// empty state (nothing in it is worth stopping for).
func LoadState(path string) State {
	var st State
	b, err := os.ReadFile(path) //nolint:gosec // G304: the agent's own state file
	if err != nil || json.Unmarshal(b, &st) != nil {
		return State{}
	}
	if d, err := ParseDrive(st.LastDrive); err != nil || d == "" {
		st.LastDrive = ""
	}

	return st
}

// SaveState writes the state to path.
func SaveState(path string, st State) error {
	b, err := json.Marshal(st)
	if err != nil {
		return fmt.Errorf("encoding the state: %w", err)
	}

	return writeAtomic(path, b)
}
