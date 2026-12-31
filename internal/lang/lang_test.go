package lang

import "testing"

// speak selects a language for the test.
func speak(t *testing.T, l Language) {
	t.Helper()
	before := Current()
	Set(l)
	t.Cleanup(func() { Set(before) })
}

func TestFirst(t *testing.T) {
	for _, tt := range []struct {
		preferred []string
		want      Language
	}{
		{nil, English},
		{[]string{""}, English},
		{[]string{"fr"}, French},
		{[]string{"fr-FR", "en-US"}, French},
		{[]string{"FR-ca"}, French},
		{[]string{"fr_FR.UTF-8"}, French},
		{[]string{"fr.UTF-8"}, French},
		{[]string{"fr@euro"}, French},
		{[]string{"fr-Latn-FR"}, French},
		{[]string{"en-US", "fr-FR"}, English},
		{[]string{"de-DE", "fr-FR"}, English},
		{[]string{"en-FR"}, English},
		{[]string{"fry-NL"}, English}, // Frisian
		{[]string{"frr"}, English},
		{[]string{"C.UTF-8"}, English},
	} {
		if got := first(tt.preferred); got != tt.want {
			t.Errorf("first(%q) = %s, want %s", tt.preferred, got.Tag(), tt.want.Tag())
		}
	}
}

func TestTexts(t *testing.T) {
	text, noun := T("Prêt", "Ready"), N("fichier", "fichiers", "file", "files")
	for _, tt := range []struct {
		l                         Language
		tag, text, none, one, two string
	}{
		{French, "fr", "Prêt", "0 fichier", "1 fichier", "2 fichiers"},
		{English, "en", "Ready", "0 files", "1 file", "2 files"},
	} {
		speak(t, tt.l)
		if Current().Tag() != tt.tag || text.String() != tt.text || Say("Prêt", "Ready") != tt.text {
			t.Errorf("%s: %q", tt.tag, text)
		}
		if a, b, c := noun.Count(0), noun.Count(1), noun.Count(2); a != tt.none || b != tt.one || c != tt.two {
			t.Errorf("%s: %q, %q, %q", tt.tag, a, b, c)
		}
	}
}
