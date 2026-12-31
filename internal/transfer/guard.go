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
	cancel context.CancelFunc
	// left are the listed files not yet complete, by size.
	left map[int64][]ReceivedFile
	// written counts the bytes of the file being written.
	written int64
	err     error
}

func newGuard(dir string, folder fs.FileInfo, files []ReceivedFile, cancel context.CancelFunc) *guard {
	g := &guard{dir: dir, folder: folder, cancel: cancel, left: make(map[int64][]ReceivedFile)}
	for _, f := range files {
		g.left[f.Size] = append(g.left[f.Size], f)
	}

	return g
}

func (g *guard) fail(err error) {
	if g.err == nil {
		g.err = err
		g.cancel()
	}
}

// checkFolder detects a folder replaced by a link, which the core follows.
func (g *guard) checkFolder() {
	if info, err := os.Lstat(g.dir); err != nil || !os.SameFile(g.folder, info) {
		g.fail(errFolder)
	}
}

// progress checks n more bytes of the file name, of the declared size.
func (g *guard) progress(name string, n int, size int64) {
	g.checkFolder()
	g.written += int64(n)
	if g.written > size || g.find(name, size) < 0 {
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
	i := g.find(name, info.Size())
	if i < 0 {
		g.fail(errContent)

		return
	}
	g.left[info.Size()] = slices.Delete(g.left[info.Size()], i, i+1)
}

// find returns the index in left[size] of the listed file written as name, -1
// when there is none.
func (g *guard) find(name string, size int64) int {
	files := g.left[size]
	i := slices.IndexFunc(files, func(f ReceivedFile) bool { return !f.Unreadable && writtenAs(f.Name, name) })
	if i < 0 {
		// The core names it after its identifier.
		i = slices.IndexFunc(files, func(f ReceivedFile) bool { return f.Unreadable })
	}

	return i
}

// missing reports whether a listed file was not written.
func (g *guard) missing() bool {
	for _, files := range g.left {
		if len(files) > 0 {
			return true
		}
	}

	return false
}

// writtenAs reports whether the core may write the file listed under the name
// local. It does not tell which characters the core replaces on each system,
// only that nothing else changes: see localTreeNames there.
func writtenAs(listed, local string) bool {
	a, b := nameParts(listed), nameParts(local)
	if len(a) != len(b) {
		return false
	}
	if len(a) == 0 {
		return true
	}
	last := len(a) - 1
	if !slices.Equal(a[:last], b[:last]) {
		return false
	}
	if a[last] == b[last] {
		return true
	}
	// The number is added to the name as written, before what it takes for its
	// extension: it is removed before the names are compared.
	base := path.Base(local)

	return slices.ContainsFunc(number.FindAllStringIndex(base, -1), func(at []int) bool {
		c := nameParts(base[:at[0]] + base[at[1]:])

		return a[last] == c[len(c)-1]
	})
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
