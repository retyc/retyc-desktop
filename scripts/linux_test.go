package scripts_test

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/retyc/retyc-desktop/internal/explorer"
	"github.com/retyc/retyc-desktop/internal/lang"
)

func readLinux(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("../packaging/linux/" + name) //nolint:gosec // G304: a file of the repository
	if err != nil {
		t.Fatal(err)
	}

	return string(b)
}

// values returns what the first group of pattern holds, for each match.
func values(text, pattern string) []string {
	var found []string
	for _, m := range regexp.MustCompile(pattern).FindAllStringSubmatch(text, -1) {
		found = append(found, m[1])
	}

	return found
}

// TestLinuxMenus: every menu of Linux has the label of the one of Explorer, in
// both languages, and sends the whole selection in one launch.
func TestLinuxMenus(t *testing.T) {
	previous := lang.Current()
	t.Cleanup(func() { lang.Set(previous) })
	lang.Set(lang.English)
	en := explorer.Label.String()
	lang.Set(lang.French)
	fr := explorer.Label.String()

	for name, patterns := range map[string][2]string{
		"retyc_send.py":                  {`(?m)^LABEL_EN = "(.*)"$`, `(?m)^LABEL_FR = "(.*)"$`},
		"retyc_send_caja.py":             {`(?m)^LABEL_EN = "(.*)"$`, `(?m)^LABEL_FR = "(.*)"$`},
		"retyc-send.nemo_action":         {`(?m)^Name=(.*)$`, `(?m)^Name\[fr\]=(.*)$`},
		"retyc-send.servicemenu.desktop": {`(?m)^Name=(.*)$`, `(?m)^Name\[fr\]=(.*)$`},
		"com.retyc.desktop.send.desktop": {`(?m)^Name=(.*)$`, `(?m)^Name\[fr\]=(.*)$`},
	} {
		text := readLinux(t, name)
		if got := values(text, patterns[0]); len(got) != 1 || got[0] != en {
			t.Errorf("%s: English %q, want %q", name, got, en)
		}
		if got := values(text, patterns[1]); len(got) != 1 || got[0] != fr {
			t.Errorf("%s: French %q, want %q", name, got, fr)
		}
		if strings.HasSuffix(name, ".py") {
			if !strings.Contains(text, `argv = [AGENT, "--send", *paths]`) {
				t.Errorf("%s does not send the selection", name)
			}
		} else if got := values(text, `(?m)^Exec=(.*)$`); len(got) != 1 || got[0] != "retyc-desktop --send %F" {
			t.Errorf("%s runs %q", name, got)
		}
	}
}

// TestLinuxDesktopEntries: the plain launch sends nothing, "Open with" never
// claims the folders nor the types without an application, and the texts that a
// language has, the other has too.
func TestLinuxDesktopEntries(t *testing.T) {
	entry := readLinux(t, "com.retyc.desktop.desktop")
	if got := values(entry, `(?m)^Exec=(.*)$`); len(got) != 1 || got[0] != "retyc-desktop" {
		t.Errorf("the plain launch runs %q", got)
	}
	if strings.Contains(entry, "MimeType=") {
		t.Error("the plain launch is offered to open files")
	}
	for _, key := range []string{"GenericName", "Comment", "Keywords"} {
		for _, line := range []string{key + "=", key + "[fr]="} {
			if !strings.Contains(entry, "\n"+line) {
				t.Errorf("no %s", line)
			}
		}
	}
	mime := readLinux(t, "com.retyc.desktop.send.desktop")
	for _, claimed := range []string{"inode/", "application/octet-stream", "x-scheme-handler/"} {
		if got := values(mime, `(?m)^MimeType=(.*)$`); len(got) != 1 || strings.Contains(got[0], claimed) {
			t.Errorf("MimeType: %q", got)
		}
	}
	info := readLinux(t, "com.retyc.desktop.metainfo.xml")
	if !strings.Contains(info, `<summary xml:lang="fr">`) || !strings.Contains(info, `<p xml:lang="fr">`) {
		t.Error("the metainfo has no French")
	}
}
