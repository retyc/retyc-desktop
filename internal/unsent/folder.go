package unsent

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"strings"
	"time"
	"unicode/utf8"

	coreui "github.com/retyc/retyc-cli/core/ui"

	"github.com/retyc/retyc-desktop/internal/winname"
)

const (
	// maxName bounds a local name in bytes, the suffix of a name taken left
	// out: file systems take 255, and the path should stay under the 260
	// characters many Windows programs take.
	maxName = 160
	maxExt  = 20
	// maxCopies bounds the search of a free name.
	maxCopies = 10000

	// These names are on the disk: they are the same in every language.
	incompleteSuffix = " (incomplete)"
	defaultName      = "File"

	partPrefix, partSuffix = ".retyc-", ".part"
)

// localName makes the name of a file here from the one it has on the drive.
// The rules of Windows, the strictest, apply everywhere.
func localName(name string, incomplete bool) string {
	name = strings.Map(func(r rune) rune {
		if strings.ContainsRune(`<>:"/\|?*`, r) {
			return '_'
		}

		return r
	}, coreui.FileName(strings.ToValidUTF8(name, "_")))
	// Windows drops a final dot or space.
	name = strings.TrimRight(name, ". ")
	if strings.TrimLeft(name, ". ") == "" {
		name = defaultName
	}
	if winname.IsDevice(name) || isPart(name) {
		name = "_" + name
	}
	stem, ext := splitExt(name)
	stem = cut(stem, maxName-len(ext))
	if incomplete {
		stem += incompleteSuffix
	}

	return stem + ext
}

// splitExt cuts the extension of name, "" for a name that has none worth
// keeping (".profile", an extension as long as a sentence).
func splitExt(name string) (stem, ext string) {
	ext = path.Ext(name)
	if len(ext) > maxExt || len(ext) == len(name) {
		ext = ""
	}

	return strings.TrimSuffix(name, ext), ext
}

// cut returns at most n bytes of s, whole characters.
func cut(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}

	return strings.TrimRight(s[:n], ". ")
}

func isPart(name string) bool {
	return strings.HasPrefix(name, partPrefix) && strings.HasSuffix(name, partSuffix)
}

// openFolder opens dir, created when missing, for its owner only.
func openFolder(dir string) (*os.Root, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	_ = os.Chmod(dir, 0o700) //nolint:gosec // G302: a directory

	return os.OpenRoot(dir)
}

// save writes size bytes of content in dir as name, or as "name (2)" when it
// is taken. The file appears under its name once it is whole.
func save(dir, name string, modTime time.Time, size int64, content io.ReaderAt) error {
	root, err := openFolder(dir)
	if err != nil {
		return err
	}
	defer root.Close() //nolint:errcheck
	part := partPrefix + rand.Text() + partSuffix
	if err := writePart(root, part, modTime, size, content); err != nil {
		_ = root.Remove(part)

		return err
	}
	final, err := reserve(root, name)
	if err == nil {
		if err = root.Rename(part, final); err != nil {
			_ = root.Remove(final)
		}
	}
	if err != nil {
		_ = root.Remove(part)
	}

	return err
}

func writePart(root *os.Root, part string, modTime time.Time, size int64, content io.ReaderAt) error {
	out, err := root.OpenFile(part, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	n, err := io.CopyBuffer(struct{ io.Writer }{out}, io.NewSectionReader(content, 0, size), make([]byte, 1<<20))
	if err == nil && n != size {
		err = io.ErrUnexpectedEOF
	}
	if err == nil {
		err = out.Sync()
	}
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err == nil && !modTime.IsZero() {
		_ = root.Chtimes(part, modTime, modTime)
	}

	return err
}

// reserve creates an empty file under name, or under the first "name (2)" that
// is free, and returns the name: what the caller renames over it replaces
// nothing of the user's.
func reserve(root *os.Root, name string) (string, error) {
	stem, ext := splitExt(name)
	try := name
	for n := 2; ; n++ {
		f, err := root.OpenFile(try, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err == nil {
			return try, f.Close()
		}
		if !errors.Is(err, fs.ErrExist) || n > maxCopies {
			return "", err
		}
		try = fmt.Sprintf("%s (%d)%s", stem, n, ext)
	}
}

// removeParts removes the copies a crash cut short; their spools were held.
func removeParts(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if e.Type().IsRegular() && isPart(e.Name()) {
			_ = os.Remove(baseOf(dir, e.Name()))
		}
	}
}
