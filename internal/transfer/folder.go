package transfer

import "os"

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
