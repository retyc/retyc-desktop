package settings

import (
	"slices"
	"sync"

	"github.com/retyc/retyc-desktop/internal/unsent"
)

// Store holds the settings in force and writes them to their file. It is
// safe for concurrent use: the mount reads it, the « Réglages » screen
// writes it.
type Store struct {
	path string
	mu   sync.Mutex
	c    Config
}

// NewStore returns the store of the file at path, holding c.
func NewStore(path string, c Config) *Store {
	return &Store{path: path, c: c.Normalized()}
}

// Get returns the settings in force.
func (s *Store) Get() Config {
	s.mu.Lock()
	defer s.mu.Unlock()
	c := s.c
	c.Mount.LocalFiles = append([]string(nil), s.c.Mount.LocalFiles...)

	return c
}

// Save writes c to the file and puts it in force; invalid settings are
// ErrInvalid and change nothing.
func (s *Store) Save(c Config) error {
	c = c.Normalized()
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := Save(s.path, c); err != nil {
		return err
	}
	s.c = c

	return nil
}

// Drives is the memory of the drive letter and of the spool directories, in
// the state file. It implements session.DriveMemory.
type Drives struct {
	path string
	mu   sync.Mutex
}

// NewDrives returns the memory of the drive letter in the state file at
// path.
func NewDrives(path string) *Drives { return &Drives{path: path} }

// LastDrive returns the letter of the last automatic mount, "" when none.
func (d *Drives) LastDrive() string {
	d.mu.Lock()
	defer d.mu.Unlock()

	return LoadState(d.path).LastDrive
}

// SetLastDrive remembers drive; a failure only loses the memory.
func (d *Drives) SetLastDrive(drive string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	st := LoadState(d.path)
	if st.LastDrive == drive {
		return
	}
	st.LastDrive = drive
	_ = SaveState(d.path, st)
}

// UseSpoolDir remembers dir, a PrivateSpoolDir, for Paths.SpoolDirs.
func (d *Drives) UseSpoolDir(dir string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	st := LoadState(d.path)
	if slices.Contains(st.SpoolDirs, dir) {
		return
	}
	st.SpoolDirs = append(st.SpoolDirs, dir)
	_ = SaveState(d.path, st)
}

// ForgetSpoolDirs forgets the directories that hold no file any more, once
// recovered and purged. One that cannot be read now, on a disk not plugged in,
// is not forgotten.
func (d *Drives) ForgetSpoolDirs() {
	d.mu.Lock()
	defer d.mu.Unlock()
	st := LoadState(d.path)
	n := len(st.SpoolDirs)
	st.SpoolDirs = slices.DeleteFunc(st.SpoolDirs, func(dir string) bool {
		return checkOwnDir(dir) == nil && !unsent.HoldsSpools(dir)
	})
	if len(st.SpoolDirs) != n {
		_ = SaveState(d.path, st)
	}
}
