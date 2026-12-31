package fusefs

import (
	"fmt"
	"strings"

	"github.com/retyc/retyc-desktop/internal/unsent"
)

// SafeLogf returns a Logf for vfs.Options and Options that hands dst the
// messages with every error argument replaced by its errno name.
//
// The tree names files by their IDs (vfs.Options.Logf), and so does this
// package; the error of an API request, though, may quote what the API
// answered or a path, and the agent's logs never carry a name (spec § 8.3).
// String arguments are kept when they look like an ID, which the server
// chooses (isID). Anything else that is not a number, an Errno or an outcome
// of package unsent is dropped too, to its type. A text formatted beforehand
// is the caller's to avoid: format must be a constant.
func SafeLogf(dst func(format string, args ...any)) func(format string, args ...any) {
	return func(format string, args ...any) {
		safe := make([]any, len(args))
		for i, arg := range args {
			switch v := arg.(type) {
			case error:
				safe[i] = toErrno(v).String()
			case string:
				safe[i] = v
				if !isID(v) {
					safe[i] = "<string>"
				}
			case Errno, unsent.Outcome, int, int64, uint64, bool:
				safe[i] = v
			default:
				safe[i] = fmt.Sprintf("<%T>", v)
			}
		}
		dst(format, safe...)
	}
}

// maxIDLength is well over the length of an ID of the API (a UUID).
const maxIDLength = 64

// isID reports whether s may be an ID of the API, or a word of this package:
// no space, dot nor line break, which a file name or a forged line would need.
func isID(s string) bool {
	return len(s) <= maxIDLength && strings.IndexFunc(s, func(r rune) bool {
		return (r < '0' || r > '9') && (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && r != '-' && r != '_'
	}) < 0
}
