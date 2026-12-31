package unsent

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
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
	// recoveredName is the name of a spool that two records may be about.
	recoveredName = "Fichier récupéré"
)

// record is the content of a record.
type record struct {
	Name       string    `json:"name"`
	Size       int64     `json:"size"`
	ModTime    time.Time `json:"mod_time"`
	Incomplete bool      `json:"incomplete,omitempty"`
	// Sum is the digest of the content; empty when it could not be read.
	Sum string `json:"sum,omitempty"`
}

// sampleSize is how much of each end of a file its digest covers: all of it up
// to twice that.
const sampleSize = 1 << 20

// digest tells a file from another of its size, without reading it all.
func digest(r io.ReaderAt, size int64) (string, error) {
	h := sha256.New()
	head := min(size, sampleSize)
	tail := max(head, size-sampleSize)
	for _, part := range []*io.SectionReader{
		io.NewSectionReader(r, 0, head), io.NewSectionReader(r, tail, size-tail),
	} {
		if n, err := io.Copy(h, part); err != nil {
			return "", err
		} else if n != part.Size() {
			return "", io.ErrUnexpectedEOF
		}
	}

	return hex.EncodeToString(h.Sum(nil)), nil
}

// hold writes a record of f in spoolDir and returns its path.
func hold(spoolDir string, f File) (string, error) {
	sum, _ := digest(f.Content, f.Size)
	b, err := json.Marshal(record{
		Name: f.Name, Size: f.Size, ModTime: f.ModTime, Incomplete: f.Incomplete, Sum: sum,
	})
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
		if e.Type().IsRegular() && strings.HasPrefix(e.Name(), recordPrefix) {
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
// Only a spool that has the content of a record is moved. The others are those
// of a crash: what they hold may be nothing but zeros, the place of a version
// never downloaded, and they are left to the purge.
func Recover(dir, spoolDir string) (moved, left int) {
	all, paths, spools := scan(spoolDir)
	records := all
	for _, s := range spools {
		i, err := match(records, s)
		if err != nil {
			left++

			continue
		}
		if i < 0 {
			continue
		}
		r := records[i]
		// Nothing but its size tells that this is the file.
		r.Incomplete = r.Incomplete || r.Sum == ""
		if twins(all, r) > 1 && (r.Sum == "" || r.Size > 2*sampleSize) {
			// Which is which is not known for sure.
			r.Name, r.ModTime = recoveredName, s.info.ModTime()
		}
		if move(dir, s, r) == nil {
			moved++
			records = append(records[:i:i], records[i+1:]...)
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

// match returns the index of a record of the content of s, -1 when there is
// none. The error is the one of reading s, which a record may be about.
func match(records []record, s spoolLeft) (int, error) {
	size, sum := s.info.Size(), ""
	for i, r := range records {
		if r.Size != size {
			continue
		}
		if r.Sum != "" && sum == "" {
			f, err := os.Open(s.path)
			if err != nil {
				return -1, err
			}
			sum, err = digest(f, size)
			_ = f.Close()
			if err != nil {
				return -1, err
			}
		}
		if r.Sum == "" || r.Sum == sum {
			return i, nil
		}
	}

	return -1, nil
}

// twins returns how many records nothing tells from r.
func twins(records []record, r record) int {
	n := 0
	for _, o := range records {
		if o.Size == r.Size && (o.Sum == r.Sum || o.Sum == "" || r.Sum == "") {
			n++
		}
	}

	return n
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
