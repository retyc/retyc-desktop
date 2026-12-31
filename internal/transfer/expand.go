package transfer

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Reason is why an item is left out of a transfer.
type Reason string

// The reasons of a Skipped item.
const (
	// SkipUnreadable: the file or the folder cannot be read (missing, access
	// refused, locked by another application).
	SkipUnreadable Reason = "unreadable"
	// SkipLink: a symbolic link or a junction, which is not followed.
	SkipLink Reason = "link"
	// SkipSpecial: neither a file nor a folder (a device, a pipe).
	SkipSpecial Reason = "special"
	// SkipName: a name a transfer cannot hold.
	SkipName Reason = "name"
	// SkipEmpty: a folder without any file, which a transfer cannot hold.
	SkipEmpty Reason = "empty"
	// SkipRoot: a whole drive.
	SkipRoot Reason = "root"
)

// Skipped is an item left out of the transfer. Its name is for the screen
// only, never for the logs.
type Skipped struct {
	Name   string
	Reason Reason
}

// file is a file to send.
type file struct {
	path string
	// rel is the path under the folder given by the user, with "/"; empty for
	// a file given itself.
	rel  string
	size int64
	mod  time.Time
	// info is the file as added: only that one is sent.
	info fs.FileInfo
}

// found is a file or folder given by the user, with the files it holds.
type found struct {
	path  string
	name  string
	dir   bool
	files []file
}

func (f found) size() int64 {
	var n int64
	for _, file := range f.files {
		n += file.size
	}

	return n
}

// expand reads the files and folders of paths. What cannot be sent is in
// skipped, never dropped in silence. It stops early when ctx ends.
func expand(ctx context.Context, paths []string) (items []found, skipped []Skipped) {
	for _, path := range paths {
		if ctx.Err() != nil {
			return items, skipped
		}
		path = filepath.Clean(path)
		if filepath.Dir(path) == path {
			skipped = append(skipped, Skipped{Name: path, Reason: SkipRoot})

			continue
		}
		w := walker{ctx: ctx}
		top := filepath.Base(path)
		info, err := os.Lstat(path)
		if err != nil {
			skipped = append(skipped, Skipped{Name: top, Reason: SkipUnreadable})

			continue
		}
		w.visit(path, top, "", info)
		if info.IsDir() && len(w.files) == 0 && len(w.skipped) == 0 {
			w.skip(top, SkipEmpty)
		}
		skipped = append(skipped, w.skipped...)
		if len(w.files) > 0 {
			items = append(items, found{path: path, name: top, dir: info.IsDir(), files: w.files})
		}
	}

	return items, skipped
}

// walker collects the files of one item.
type walker struct {
	ctx     context.Context
	files   []file
	skipped []Skipped
}

func (w *walker) skip(name string, r Reason) {
	w.skipped = append(w.skipped, Skipped{Name: name, Reason: r})
}

// visit reads path, shown as shown, whose path under the item is rel.
func (w *walker) visit(path, shown, rel string, info fs.FileInfo) {
	if w.ctx.Err() != nil {
		return
	}
	if !validName(filepath.Base(path)) {
		w.skip(strings.ToValidUTF8(shown, "\uFFFD"), SkipName)

		return
	}
	mode := info.Mode()
	switch {
	case mode&fs.ModeSymlink != 0, isJunction(path, mode):
		w.skip(shown, SkipLink)
	case mode.IsDir():
		w.visitDir(path, shown, rel)
	case mode&(fs.ModeType&^fs.ModeIrregular) != 0:
		w.skip(shown, SkipSpecial)
	default:
		added, ok := identify(path)
		if !ok {
			w.skip(shown, SkipUnreadable)

			return
		}
		w.files = append(w.files, file{path: path, rel: rel, size: info.Size(), mod: info.ModTime(), info: added})
	}
}

func (w *walker) visitDir(path, shown, rel string) {
	// What was read before an error is kept, the error reported.
	entries, err := os.ReadDir(path)
	if err != nil {
		w.skip(shown, SkipUnreadable)
	}
	if rel != "" && err == nil && len(entries) == 0 {
		w.skip(shown, SkipEmpty)
	}
	for _, e := range entries {
		child := e.Name()
		if rel != "" {
			child = rel + "/" + child
		}
		info, err := e.Info()
		if err != nil {
			w.skip(shown+"/"+e.Name(), SkipUnreadable)

			continue
		}
		w.visit(filepath.Join(path, e.Name()), shown+"/"+e.Name(), child, info)
	}
}

// isJunction reports whether path is a Windows junction or mount point, which
// Go reports as irregular and not as a folder. A file kept online (OneDrive)
// may be irregular too, but is one to read.
func isJunction(path string, mode fs.FileMode) bool {
	if mode&fs.ModeIrregular == 0 || mode.IsDir() {
		return false
	}
	target, err := os.Stat(path)

	return err != nil || target.IsDir()
}

// identify opens the file, so that a refusal is told before the send rather
// than in the middle of it, and returns what identifies it. Read from the
// handle: Windows would otherwise look it up by name only at the comparison.
func identify(path string) (fs.FileInfo, bool) {
	f, info, err := openFile(path)
	if err != nil {
		return nil, false
	}
	_ = f.Close()

	return info, true
}

// validName reports whether name can be a segment of a name in a transfer
// (see service.TransferSource): on Unix a name may hold a backslash or start
// like a drive.
func validName(name string) bool {
	if name == "" || !utf8.ValidString(name) || strings.Contains(name, `\`) {
		return false
	}
	letter := name[0] | 0x20

	return len(name) < 2 || name[1] != ':' || letter < 'a' || letter > 'z'
}

// uniqueName returns name, or name with a number when taken holds it, and adds
// it to taken. Case is ignored: the recipient may be on Windows.
func uniqueName(taken map[string]bool, name string, dir bool) string {
	base, ext := name, ""
	if e := filepath.Ext(name); !dir && e != name {
		base, ext = strings.TrimSuffix(name, e), e
	}
	unique := name
	for i := 2; taken[strings.ToLower(unique)]; i++ {
		unique = base + " (" + strconv.Itoa(i) + ")" + ext
	}
	taken[strings.ToLower(unique)] = true

	return unique
}
