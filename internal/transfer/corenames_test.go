package transfer

// The naming of the files of a download by the core (service/transfer_tree.go of
// core v1.7.5), copied to check the guard against it: copy it again when the
// core changes it.

import (
	"fmt"
	"path"
	"strings"

	"github.com/retyc/retyc-cli/core/ui"
)

// treeRules are the constraints of the platform on the names of a tree.
type treeRules struct {
	foldCase bool // names that differ only by case designate the same file
	windows  bool // reserved characters and device names
}

// key is what two names that designate the same file have in common.
func (r treeRules) key(name string) string {
	if !r.foldCase {
		return name
	}
	// Both ways: some letters have a common upper case only ("ſ" and "s").
	return strings.ToLower(strings.ToUpper(name))
}

// segment is the on-disk name of one component of a path chosen by the
// sender, never one that designates another directory, a device or an
// alternate data stream.
func (r treeRules) segment(name string) string {
	name = ui.FileName(name)
	if name == ".." {
		return "_"
	}
	if !r.windows {
		return name
	}
	name = strings.Map(func(c rune) rune {
		if strings.ContainsRune(`<>:"|?*\`, c) {
			return '_'
		}

		return c
	}, name)
	// Windows drops a final dot or space: "a." is "a", ".. " is "..".
	if last := len(name) - 1; name[last] == '.' || name[last] == ' ' {
		name = name[:last] + "_"
	}
	if isWindowsDevice(name) {
		name = "_" + name
	}

	return name
}

// isWindowsDevice reports whether Windows opens a device for name, whatever
// its extension ("NUL.txt").
func isWindowsDevice(name string) bool {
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
	if !ok {
		return false
	}
	switch port {
	case "0", "1", "2", "3", "4", "5", "6", "7", "8", "9", "¹", "²", "³":
		return true
	}

	return false
}

// localTreeNames maps the decrypted names of the files of a transfer to
// distinct relative paths with "/" separators, each component sanitized. Two
// spellings of a folder that the platform does not tell apart become the first
// one. A file whose name is taken, by another file or by a folder, is suffixed
// ("a (2)") as localFileNames does.
func localTreeNames(names []string, rules treeRules) []string {
	taken := make(map[string]bool, len(names))
	folders := make(map[string]string) // key → path as first spelled
	dirs, bases := make([]string, len(names)), make([]string, len(names))

	// Folders first: a file gives way to a folder wherever it is in the list.
	for i, name := range names {
		var segments []string
		for s := range strings.SplitSeq(name, "/") {
			if s != "" && s != "." {
				segments = append(segments, rules.segment(s))
			}
		}
		if len(segments) == 0 {
			segments = []string{"_"}
		}
		last := len(segments) - 1
		bases[i] = segments[last]
		for _, s := range segments[:last] {
			dir := path.Join(dirs[i], s)
			key := rules.key(dir)
			if first, ok := folders[key]; ok {
				dir = first
			} else {
				folders[key] = dir
				taken[key] = true
			}
			dirs[i] = dir
		}
	}

	local := make([]string, len(names))
	for i, base := range bases {
		ext := path.Ext(base)
		stem := strings.TrimSuffix(base, ext)
		local[i] = path.Join(dirs[i], base)
		for n := 2; taken[rules.key(local[i])]; n++ {
			local[i] = path.Join(dirs[i], fmt.Sprintf("%s (%d)%s", stem, n, ext))
		}
		taken[rules.key(local[i])] = true
	}

	return local
}
