package transfer

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	coreui "github.com/retyc/retyc-cli/core/ui"
)

// FirstFolder returns the first of dirs that is a folder, "" when none is: the
// folder a picker opens in.
func FirstFolder(dirs ...string) string {
	for _, dir := range dirs {
		if dir == "" {
			continue
		}
		if info, err := os.Stat(dir); err == nil && info.IsDir() {
			return dir
		}
	}

	return ""
}

// maxFolderName bounds the name of a new folder, in characters: a path over
// 260 is out of reach of many applications.
const maxFolderName = 80

// defaultFolderName names the folder of a transfer without a usable title.
const defaultFolderName = "Retyc"

// shellClass is the end of a name that Explorer shows as another object (the
// control panel, the recycle bin) in place of the folder.
var shellClass = regexp.MustCompile(`\.(\{[^{}]*\})$`)

// folderName makes a folder name of a title, which the sender chose: never a
// path, a device of Windows, nor a name Explorer cannot open.
func folderName(title string) string {
	name := strings.Map(func(r rune) rune {
		if strings.ContainsRune(`<>:"/\|?*`, r) {
			return '_'
		}

		return r
	}, coreui.FileName(title))
	name = strings.Join(strings.Fields(name), " ")
	if runes := []rune(name); len(runes) > maxFolderName {
		name = string(runes[:maxFolderName])
	}
	// Windows drops a final dot or space.
	name = strings.Trim(name, ". ")
	name = shellClass.ReplaceAllString(name, "_$1")
	if name == "" {
		return defaultFolderName
	}
	if isDevice(name) {
		return "_" + name
	}

	return name
}

// isDevice reports whether Windows may open a device for name, whatever its
// extension.
func isDevice(name string) bool {
	stem, _, _ := strings.Cut(name, ".")
	stem = strings.ToUpper(strings.TrimRight(stem, " "))
	switch stem {
	case "CON", "PRN", "AUX", "NUL", "CONIN$", "CONOUT$":
		return true
	}
	port, ok := strings.CutPrefix(stem, "COM")
	if !ok {
		port, ok = strings.CutPrefix(stem, "LPT")
	}

	return ok && utf8.RuneCountInString(port) == 1 && strings.ContainsAny(port, "0123456789¹²³")
}

// newFolder creates in parent a folder named after title, never one that
// exists: "Title (2)" then.
func newFolder(parent, title string) (string, error) {
	name := folderName(title)
	dir := filepath.Join(parent, name)
	for n := 2; ; n++ {
		err := os.Mkdir(dir, 0o700)
		if err == nil || !errors.Is(err, fs.ErrExist) || n > 1000 {
			return dir, err
		}
		dir = filepath.Join(parent, name+" ("+strconv.Itoa(n)+")")
	}
}

// partFile is the name the core gives to a file until it is complete.
var partFile = regexp.MustCompile(`^\.retyc-[a-z]{12}\.part$`)

// intake follows the files that a download writes in dir, a folder created for
// it: each is marked as coming from someone else, and so are the folders, all
// made by the download, where the system runs some. Not for concurrent use.
type intake struct {
	dir  string
	mark func(path string) error
	// markFolder is best effort: only the files are counted.
	markFolder func(path string) error
	// folders holds the paths of the folders marked.
	folders map[string]bool
	// complete holds the paths of the files known to be complete, true once
	// marked.
	complete map[string]bool
}

func newIntake(dir string, mark func(path string) error) *intake {
	return &intake{
		dir: dir, mark: mark, markFolder: markFolder,
		folders: make(map[string]bool), complete: make(map[string]bool),
	}
}

// addFolder marks the folder path, once.
func (in *intake) addFolder(path string) {
	if !in.folders[path] {
		in.folders[path] = in.markFolder(path) == nil
	}
}

// add marks the file name, a path in the folder with "/" separators, which is
// complete. One that is not a file of the folder is left alone.
func (in *intake) add(name string) {
	name = filepath.FromSlash(name)
	if !in.holds(name) {
		return
	}
	path := filepath.Join(in.dir, name)
	for sub := filepath.Dir(filepath.Clean(name)); sub != "."; sub = filepath.Dir(sub) {
		in.addFolder(filepath.Join(in.dir, sub))
	}
	in.addFolder(in.dir)
	in.complete[path] = in.mark(path) == nil
}

// holds reports whether name is a regular file of the folder, not reached
// through a link that leaves it.
func (in *intake) holds(name string) bool {
	if info, err := os.Lstat(in.dir); err != nil || !info.IsDir() {
		return false
	}
	root, err := os.OpenRoot(in.dir)
	if err != nil {
		return false
	}
	defer root.Close() //nolint:errcheck // only read
	info, err := root.Lstat(name)

	return err == nil && info.Mode().IsRegular()
}

// settle ends the download: it marks the files that are not yet, removes what
// is left of an incomplete one and the folders left empty, dir included, and
// counts the files that are there and those not marked. A complete file is
// never removed, and no link is followed.
func (in *intake) settle() (files, unmarked int) {
	var dirs []string
	_ = filepath.WalkDir(in.dir, func(path string, d fs.DirEntry, err error) error {
		marked, complete := in.complete[path]
		switch {
		case err != nil:
			return nil //nolint:nilerr // the rest is still to be read
		case d.IsDir():
			dirs = append(dirs, path)
		case !d.Type().IsRegular():
		case !complete && partFile.MatchString(d.Name()):
			removePart(path)
		case !complete && isCompanion(runtime.GOOS, path):
		default:
			files++
			if !marked && in.mark(path) != nil {
				unmarked++
			}
		}

		return nil
	})
	for _, d := range slices.Backward(dirs) {
		if os.Remove(d) != nil { // it holds something
			in.addFolder(d)
		}
	}

	return files, unmarked
}

// isCompanion reports whether path is the file "._name" where macOS keeps the
// attributes of name, the mark included, on a volume that has none (exFAT, FAT).
func isCompanion(goos, path string) bool {
	name, ok := strings.CutPrefix(filepath.Base(path), "._")
	if goos != "darwin" || !ok || name == "" {
		return false
	}
	_, err := os.Lstat(filepath.Join(filepath.Dir(path), name))

	return err == nil
}

// removePart removes what the core could not: an antivirus may hold the file
// for a moment.
func removePart(path string) {
	for range 5 {
		if err := os.Remove(path); err == nil || errors.Is(err, fs.ErrNotExist) {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
}
