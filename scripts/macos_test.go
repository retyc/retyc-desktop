package scripts_test

import (
	"os"
	"regexp"
	"testing"
)

// TestMacOSTexts: the texts macOS shows for Retyc are in both languages, and
// the English ones are those of Info.plist, which it falls back to.
func TestMacOSTexts(t *testing.T) {
	read := func(name string) string {
		b, err := os.ReadFile("../packaging/macos/" + name) //nolint:gosec // G304: a file of the repository
		if err != nil {
			t.Fatal(err)
		}

		return string(b)
	}
	table := func(name string) map[string]string {
		m := map[string]string{}
		for _, e := range regexp.MustCompile(`(?m)^"([^"]+)" = "([^"]+)";$`).FindAllStringSubmatch(read(name), -1) {
			m[e[1]] = e[2]
		}

		return m
	}
	plist := read("Info.plist")
	want := map[string]map[string]string{"InfoPlist": {}, "ServicesMenu": {}}
	for _, e := range regexp.MustCompile(`<key>(\w+UsageDescription)</key>\s*<string>([^<]+)</string>`).
		FindAllStringSubmatch(plist, -1) {
		want["InfoPlist"][e[1]] = e[2]
	}
	for _, e := range regexp.MustCompile(`<key>default</key>\s*<string>([^<]+)</string>`).
		FindAllStringSubmatch(plist, -1) {
		want["ServicesMenu"][e[1]] = e[1]
	}
	for name, texts := range want {
		en, fr := table("en.lproj/"+name+".strings"), table("fr.lproj/"+name+".strings")
		if len(texts) == 0 || len(en) != len(texts) || len(fr) != len(texts) {
			t.Errorf("%s: %d texts, %d in English, %d in French", name, len(texts), len(en), len(fr))
		}
		for key, text := range texts {
			if en[key] != text || fr[key] == "" || fr[key] == text {
				t.Errorf("%s, %s: %q in English, %q in French", name, key, en[key], fr[key])
			}
		}
	}
}
