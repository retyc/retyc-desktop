package settings

import "sync"

// Store holds the settings in force and writes them to their file. It is
// safe for concurrent use: the session reads it, the « Réglages »
// screen writes it.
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

	return s.c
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
