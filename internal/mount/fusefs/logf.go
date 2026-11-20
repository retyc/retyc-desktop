package fusefs

import "fmt"

// SafeLogf returns a Logf for vfs.Options and Options that hands dst the
// messages with every error argument replaced by its errno name.
//
// The tree names files by their IDs (vfs.Options.Logf), and so does this
// package; the error of an API request, though, may quote what the API
// answered or a path, and the agent's logs never carry a name (spec § 8.3).
// String arguments are kept: the tree prints IDs only, bar the label of a
// lock, which this mount never takes. Anything else that is not a number or
// an Errno is dropped too, to its type.
func SafeLogf(dst func(format string, args ...any)) func(format string, args ...any) {
	return func(format string, args ...any) {
		safe := make([]any, len(args))
		for i, arg := range args {
			switch v := arg.(type) {
			case error:
				safe[i] = toErrno(v).String()
			case string, Errno, int, int64, uint64, bool:
				safe[i] = v
			default:
				safe[i] = fmt.Sprintf("<%T>", v)
			}
		}
		dst(format, safe...)
	}
}
