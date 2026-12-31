package explorer

import (
	"slices"
	"testing"
)

func TestValues(t *testing.T) {
	const exe = `C:\Program Files\Retyc\retyc-desktop.exe`
	const key = `Software\Classes\AllFilesystemObjects\shell\Retyc.Send`
	want := []value{
		{key, "", "Envoyer avec Retyc"},
		{key, "Icon", `"C:\Program Files\Retyc\retyc-desktop.exe",0`},
		{key, "MultiSelectModel", "Player"},
		{key + `\command`, "", `"C:\Program Files\Retyc\retyc-desktop.exe" --send "%1"`},
	}
	if got := values(exe); !slices.Equal(got, want) {
		t.Fatalf("values = %q", got)
	}
}
