package explorer

import (
	"slices"
	"testing"

	"github.com/retyc/retyc-desktop/internal/lang"
)

func TestValues(t *testing.T) {
	const exe = `C:\Program Files\Retyc\retyc-desktop.exe`
	const key = `Software\Classes\AllFilesystemObjects\shell\Retyc.Send`
	defer lang.Set(lang.Current())
	for l, label := range map[lang.Language]string{
		lang.French: "Envoyer avec Retyc", lang.English: "Send with Retyc",
	} {
		lang.Set(l)
		want := []value{
			{key, "", label},
			{key, "Icon", `"C:\Program Files\Retyc\retyc-desktop.exe",0`},
			{key, "MultiSelectModel", "Player"},
			{key + `\command`, "", `"C:\Program Files\Retyc\retyc-desktop.exe" --send "%1"`},
		}
		if got := values(exe); !slices.Equal(got, want) {
			t.Errorf("values = %q", got)
		}
	}
}
