//go:build !windows && !darwin

package lang

import (
	"os"
	"strings"
)

// preferred returns the locale of the environment.
func preferred() []string { return fromEnv(os.Getenv) }

// fromEnv reads the language of the messages, by order of precedence: LANGUAGE,
// a list, best first, comes before the locale, but not for the one of programs
// ("C").
func fromEnv(getenv func(string) string) []string {
	for _, name := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		locale := getenv(name)
		if locale == "" {
			continue
		}
		if base, _, _ := strings.Cut(locale, "."); base != "C" && base != "POSIX" {
			if list := strings.Trim(getenv("LANGUAGE"), ":"); list != "" {
				return strings.Split(list, ":")
			}
		}

		return []string{locale}
	}

	return nil
}
