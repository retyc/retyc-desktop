package unsent

import (
	"encoding/json"
	"os"
	"strings"
	"time"
)

// The core names a spool at random and does not tell the name: a record says
// that some spool of its directory must be kept, and what its file was. While
// a record is there, no spool of the directory is purged.
const (
	recordPrefix = "retyc-keep-"
	spoolPrefix  = "retyc-spool-"
	// recoveredName is the name of a spool no record matches for sure.
	recoveredName = "Fichier récupéré"
)

// record is the content of a record.
type record struct {
	Name       string    `json:"name"`
	Size       int64     `json:"size"`
	ModTime    time.Time `json:"mod_time"`
	Incomplete bool      `json:"incomplete,omitempty"`
}

// hold writes a record of f in spoolDir and returns its path.
func hold(spoolDir string, f File) (string, error) {
	b, err := json.Marshal(record{Name: f.Name, Size: f.Size, ModTime: f.ModTime, Incomplete: f.Incomplete})
	if err != nil {
		return "", err
	}
	out, err := os.CreateTemp(spoolDir, recordPrefix+"*.json")
	if err != nil {
		return "", err
	}
	_, err = out.Write(b)
	if err == nil {
		err = out.Sync()
	}
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(out.Name())

		return "", err
	}

	return out.Name(), nil
}

// HoldsSpools reports whether spoolDir holds spools that must not be purged.
func HoldsSpools(spoolDir string) bool {
	entries, _ := os.ReadDir(spoolDir)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), recordPrefix) {
			return true
		}
	}

	return false
}

// spoolLeft is a spool found in a directory.
type spoolLeft struct {
	path string
	info os.FileInfo
}

// Recover moves to dir the spools held in spoolDir, and returns how many were
// moved and how many could not be. The records go once nothing is left, for
// the purge to work again.
//
// The spools of a crash are moved too: the records do not tell which spool is
// theirs. A spool takes the name of the only record of its size.
func Recover(dir, spoolDir string) (moved, left int) {
	records, paths, spools := scan(spoolDir)
	if len(paths) == 0 {
		return 0, 0
	}
	named, sizes := map[int64][]record{}, map[int64]int{}
	for _, r := range records {
		named[r.Size] = append(named[r.Size], r)
	}
	for _, s := range spools {
		sizes[s.info.Size()]++
	}
	for _, s := range spools {
		size := s.info.Size()
		r := record{Name: recoveredName, ModTime: s.info.ModTime()}
		if m := named[size]; len(m) == 1 && sizes[size] == 1 {
			r = m[0]
		} else if size == 0 {
			continue // left to the purge
		}
		if move(dir, s, r) == nil {
			moved++
		} else {
			left++
		}
	}
	if left == 0 {
		for _, p := range paths {
			_ = os.Remove(p)
		}
	}

	return moved, left
}

// scan reads the records of spoolDir, with their paths, and its spools.
func scan(spoolDir string) (records []record, paths []string, spools []spoolLeft) {
	entries, _ := os.ReadDir(spoolDir)
	for _, e := range entries {
		if !e.Type().IsRegular() {
			continue
		}
		p := baseOf(spoolDir, e.Name())
		switch {
		case strings.HasPrefix(e.Name(), recordPrefix):
			paths = append(paths, p)
			var r record
			b, err := os.ReadFile(p) //nolint:gosec // G304: a file of the agent
			if err == nil && json.Unmarshal(b, &r) == nil {
				records = append(records, r)
			}
		case strings.HasPrefix(e.Name(), spoolPrefix):
			if info, err := e.Info(); err == nil {
				spools = append(spools, spoolLeft{path: p, info: info})
			}
		}
	}

	return records, paths, spools
}

// move moves a spool to dir: by a rename, which needs no room, or by a copy to
// another volume.
func move(dir string, s spoolLeft, r record) error {
	root, err := openFolder(dir)
	if err != nil {
		return err
	}
	defer root.Close() //nolint:errcheck
	local := localName(r.Name, r.Incomplete)
	name, err := reserve(root, local)
	if err != nil {
		return err
	}
	if os.Rename(s.path, baseOf(dir, name)) == nil {
		if !r.ModTime.IsZero() {
			_ = root.Chtimes(name, r.ModTime, r.ModTime)
		}

		return nil
	}
	_ = root.Remove(name)
	src, err := os.Open(s.path)
	if err != nil {
		return err
	}
	err = save(dir, local, r.ModTime, s.info.Size(), src)
	_ = src.Close()
	if err == nil {
		_ = os.Remove(s.path) // otherwise left to the purge
	}

	return err
}
