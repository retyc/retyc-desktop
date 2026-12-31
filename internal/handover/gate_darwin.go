package handover

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

// openTimeout bounds one call to LaunchServices.
const openTimeout = 20 * time.Second

// opener is openAgent.
type opener func(args ...string) error

// openAgent runs /usr/bin/open.
func openAgent(args ...string) error {
	ctx, cancel := context.WithTimeout(context.Background(), openTimeout)
	defer cancel()

	return exec.CommandContext(ctx, "/usr/bin/open", args...).Run() //nolint:gosec // G204: absolute paths, never options
}

// deliver gives the paths through LaunchServices, as events of the application:
// it knows the agent by its bundle, however it was started. The launches of the
// Finder never come here: LaunchServices starts one process only for them.
func (g *Gate) deliver() bool { return g.open(openArgs(g.id, g.launch.Paths)...) == nil }

// claimName has no name to take: the lock is always at the same place.
func (g *Gate) claimName() bool { return true }

// foreignState is the state of the agent when the lock is free: there is none.
func (g *Gate) foreignState() State { return Closing }

// openArgs returns the arguments of open for paths. One that does not exist
// would make it refuse them all. An absolute path cannot be read as an option.
func openArgs(bundleID string, paths []string) []string {
	args := []string{"-b", bundleID}
	for _, p := range paths {
		if _, err := os.Lstat(p); err == nil && filepath.IsAbs(p) {
			args = append(args, p)
		}
	}

	return args
}
