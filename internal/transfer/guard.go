package transfer

import (
	"context"
	"errors"
	"io/fs"
	"math"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	coreui "github.com/retyc/retyc-cli/core/ui"
)

// maxReceivedFiles is far over what a transfer holds: it bounds what a server
// can make the application show and write.
const maxReceivedFiles = 100_000

var (
	// errContent: the server gives other files than those listed to the user.
	errContent = errors.New("the files differ from the list")
	// errFolder: the folder of the download was replaced.
	errFolder = errors.New("the folder of the download was replaced")
)

// listable reports whether the list of a transfer is one to show: a count and
// sizes that the server can be held to.
func listable(files []ReceivedFile) bool {
	if len(files) > maxReceivedFiles {
		return false
	}
	var total int64
	for _, f := range files {
		if f.Size < 0 || f.Size > math.MaxInt64-total {
			return false
		}
		total += f.Size
	}

	return true
}

// guard holds a download to the files listed: the core lists them again, and
// the server may answer something else. It cancels the download at the first
// difference, before or right after the file at fault. The core calls it from
// one goroutine.
type guard struct {
	dir    string
	folder fs.FileInfo
	// anyFolder: the volume does not keep the identity of its folders.
	anyFolder bool
	cancel    context.CancelFunc
	// files matches those complete with those listed.
	files *matching
	// written counts the bytes of the file being written.
	written int64
	err     error
}

func newGuard(dir string, folder fs.FileInfo, files []ReceivedFile, cancel context.CancelFunc) *guard {
	return &guard{dir: dir, folder: folder, cancel: cancel, files: newMatching(files)}
}

func (g *guard) fail(err error) {
	if g.err == nil {
		g.err = err
		g.cancel()
	}
}

// checkFolder detects a folder replaced by a link, which the core follows.
func (g *guard) checkFolder() {
	info, err := os.Lstat(g.dir)
	// Where the folder has no identity to rely on, a link in its place is still
	// refused.
	if err != nil || !os.SameFile(g.folder, info) && (!g.anyFolder || !info.IsDir()) {
		g.fail(errFolder)
	}
}

// progress checks n more bytes of the file name, of the declared size.
func (g *guard) progress(name string, n int, size int64) {
	g.checkFolder()
	g.written += int64(n)
	if g.written > size || !g.files.add(name, size, false) {
		g.fail(errContent)
	}
}

// complete checks the file name, now complete.
func (g *guard) complete(name string) {
	g.written = 0
	g.checkFolder()
	info, err := os.Lstat(filepath.Join(g.dir, filepath.FromSlash(name)))
	if err != nil {
		return // gone already (an antivirus): nothing to compare
	}
	if !g.files.add(name, info.Size(), true) {
		g.fail(errContent)
	}
}

// missing reports whether a listed file was not written.
func (g *guard) missing() bool { return g.files.left > 0 }

// slot gathers the listed files that the same files on disk may be.
type slot struct {
	size int64
	// name is the key of their name, "" when unreadable.
	name       string
	unreadable bool
}

// matching gives each file written a listed file of its own. Several may suit
// a name ("a (2)" is that one, or the second "a"), and the order of the files
// is the one of the server: an earlier choice is changed when a later file
// needs it.
type matching struct {
	// free counts the listed files of a slot not yet given.
	free map[slot]int
	// held are the files given one, each as the slots that suit it.
	held map[slot][][]slot
	// left counts the listed files not yet given.
	left int
}

func newMatching(files []ReceivedFile) *matching {
	m := &matching{free: make(map[slot]int), held: make(map[slot][][]slot), left: len(files)}
	for _, f := range files {
		s := slot{size: f.Size, unreadable: f.Unreadable}
		if !f.Unreadable {
			s.name = key(nameParts(f.Name))
		}
		m.free[s]++
	}

	return m
}

// add reports whether the file written as name, of size bytes, can be one of
// the listed ones along with those given; with keep, it is one of them then.
func (m *matching) add(name string, size int64, keep bool) bool {
	keys := writtenKeys(name)
	slots := make([]slot, 0, len(keys)+1)
	for _, k := range keys {
		slots = append(slots, slot{size: size, name: k})
	}
	// The core names an unreadable file after its identifier.
	slots = append(slots, slot{size: size, unreadable: true})
	if !m.place(slots, map[slot]bool{}, keep) {
		return false
	}
	if keep {
		m.left--
	}

	return true
}

// place looks for a free file in slots, moving the files given when it has to.
func (m *matching) place(slots []slot, seen map[slot]bool, keep bool) bool {
	for _, s := range slots {
		if m.free[s] > 0 {
			if keep {
				m.free[s]--
				m.held[s] = append(m.held[s], slots)
			}

			return true
		}
	}
	for _, s := range slots {
		if seen[s] {
			continue
		}
		seen[s] = true
		for i, other := range m.held[s] {
			if m.place(other, seen, keep) {
				if keep {
					m.held[s][i] = slots
				}

				return true
			}
		}
	}

	return false
}

func key(parts []string) string { return strings.Join(parts, "/") }

// writtenKeys returns the keys of the listed names that the core may write as
// local, the closest first. It does not tell which characters the core replaces
// on each system, only that nothing else changes: see localTreeNames there.
func writtenKeys(local string) []string {
	parts := nameParts(local)
	keys := []string{key(parts)}
	// The number is added to the name as written, before what it takes for its
	// extension: it is removed before the names are compared.
	base := path.Base(local)
	for _, at := range number.FindAllStringIndex(base, -1) {
		c := nameParts(base[:at[0]] + base[at[1]:])
		k := key(append(slices.Clone(parts[:len(parts)-1]), c[len(c)-1]))
		if !slices.Contains(keys, k) {
			keys = append(keys, k)
		}
	}

	return keys
}

// number is what the core adds to a name already taken.
var number = regexp.MustCompile(` \([0-9]+\)`)

// nameParts splits name, without what differs from a system to another.
func nameParts(name string) []string {
	var parts []string
	for s := range strings.SplitSeq(name, "/") {
		if s == "" || s == "." {
			continue
		}
		s = strings.Map(func(r rune) rune {
			if strings.ContainsRune(`<>:"|?*\`, r) {
				return '_'
			}

			return r
		}, coreui.FileName(s))
		// Windows replaces a final dot or space, puts a "_" before the name of
		// a device, and ".." is "_".
		s = strings.TrimLeft(strings.TrimRight(s, "._ "), "_")
		parts = append(parts, strings.ToLower(strings.ToUpper(s)))
	}
	// A name without any segment is "_" once written.
	if len(parts) == 0 {
		parts = []string{""}
	}

	return parts
}
