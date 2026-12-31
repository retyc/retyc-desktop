// Package explorer adds « Envoyer avec Retyc » to the menu Windows Explorer
// shows on files and folders: a static verb of the user, under
// HKCU\Software\Classes. Windows 11 shows it in « Afficher d'autres options ».
package explorer

import (
	"github.com/retyc/retyc-desktop/internal/lang"
	"github.com/retyc/retyc-desktop/internal/transfer"
)

// Label is the text of the menu item. Enable, run at every start, rewrites it
// when the language of Windows changed.
var Label = lang.T("Envoyer avec Retyc", "Send with Retyc")

// The keys of the verb. AllFilesystemObjects covers files and folders in one
// verb, which a selection of both needs.
const (
	verbKey    = `Software\Classes\AllFilesystemObjects\shell\Retyc.Send`
	commandKey = verbKey + `\command`
)

// value is a string value of the registry; an empty name is the default value.
type value struct{ key, name, data string }

// values returns what the registry holds for the executable exe. The verb is
// started once per item selected. MultiSelectModel Player keeps it in the menu
// up to 100 items, over the 15 of the default model.
func values(exe string) []value {
	return []value{
		{verbKey, "", Label.String()},
		{verbKey, "Icon", `"` + exe + `",0`},
		{verbKey, "MultiSelectModel", "Player"},
		{commandKey, "", Command(exe)},
	}
}

// Command returns the command line of the verb for exe. No Windows path holds
// a quote; the root of a drive, the only path that ends with a backslash, is
// read by transfer.SplitArgs.
func Command(exe string) string { return `"` + exe + `" ` + transfer.Flag + ` "%1"` }
