//go:build !windows && !darwin

package lang

import "os"

// preferred returns the locale of the environment.
func preferred() []string { return fromEnv(os.Getenv) }

// fromEnv reads the locale of the messages, by order of precedence.
func fromEnv(getenv func(string) string) []string {
	for _, name := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		if locale := getenv(name); locale != "" {
			return []string{locale}
		}
	}

	return nil
}
