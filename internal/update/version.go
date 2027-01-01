package update

import (
	"regexp"
	"strconv"
)

// The versions: a stable one, X.Y.Z, and a released one, which may be a
// release candidate (X.Y.Z-rcN). A build made between two releases ("dev", a
// commit, the output of git describe) is neither.
var (
	stableVersion   = regexp.MustCompile(`^(\d{1,9})\.(\d{1,9})\.(\d{1,9})$`)
	releasedVersion = regexp.MustCompile(`^(\d{1,9})\.(\d{1,9})\.(\d{1,9})(-rc\.?\d+)?$`)
)

// newer reports whether the stable version latest comes after the released
// version current. Anything else than such versions is not newer.
func newer(latest, current string) bool {
	l, c := stableVersion.FindStringSubmatch(latest), releasedVersion.FindStringSubmatch(current)
	if l == nil || c == nil {
		return false
	}
	for i := 1; i <= 3; i++ {
		// At most nine digits: they parse.
		a, _ := strconv.Atoi(l[i])
		b, _ := strconv.Atoi(c[i])
		if a != b {
			return a > b
		}
	}

	return c[4] != "" // the release comes after its candidates
}
