//go:build !windows && !darwin

package lang

import "testing"

func TestFromEnv(t *testing.T) {
	for _, tt := range []struct {
		env  map[string]string
		want Language
	}{
		{nil, English},
		{map[string]string{"LANG": "fr_FR.UTF-8"}, French},
		{map[string]string{"LANG": "fr_FR.UTF-8", "LC_MESSAGES": "en_US.UTF-8"}, English},
		{map[string]string{"LANG": "en_US.UTF-8", "LC_MESSAGES": "de_DE", "LC_ALL": "fr_CA"}, French},
		{map[string]string{"LANG": "en_US.UTF-8", "LANGUAGE": "fr_FR:en"}, French},
		{map[string]string{"LANG": "fr_FR.UTF-8", "LANGUAGE": "de:fr"}, English},
		{map[string]string{"LANG": "fr_FR.UTF-8", "LANGUAGE": ":"}, French},
		{map[string]string{"LC_ALL": "C.UTF-8", "LANGUAGE": "fr"}, English},
		{map[string]string{"LANGUAGE": "fr"}, English},
	} {
		if got := first(fromEnv(func(name string) string { return tt.env[name] })); got != tt.want {
			t.Errorf("fromEnv(%v) = %s", tt.env, got.Tag())
		}
	}
}
