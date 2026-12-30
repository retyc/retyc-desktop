package transfer

import (
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

// Flag is the argument of a launch that sends files: every argument after it
// is a path. Without any path it opens an empty transfer.
const Flag = "--send"

// SplitArgs separates the arguments of a launch: the options before Flag, and
// the paths after it, made absolute from dir (the working directory of that
// launch). send reports whether Flag is there. A path is never read as an
// option.
func SplitArgs(args []string, dir string) (options, paths []string, send bool) {
	i := slices.Index(args, Flag)
	if i < 0 {
		return args, nil, false
	}
	for _, arg := range args[i+1:] {
		if arg == "" {
			continue
		}
		p := fixRoot(runtime.GOOS, arg)
		if !filepath.IsAbs(p) {
			p = filepath.Join(dir, p)
		}
		paths = append(paths, filepath.Clean(p))
	}

	return args[:i], paths, true
}

// fixRoot restores the root of a drive given between quotes: in "C:\" the
// backslash escapes the closing quote, which leaves C:" (no Windows name holds
// a quote).
func fixRoot(goos, path string) string {
	if goos != "windows" {
		return path
	}
	if p, ok := strings.CutSuffix(path, `"`); ok {
		return p + `\`
	}

	return path
}
