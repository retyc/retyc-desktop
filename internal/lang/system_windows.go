package lang

import "golang.org/x/sys/windows"

// preferred returns the display languages of Windows, which are not its regional
// format.
func preferred() []string {
	languages, err := windows.GetUserPreferredUILanguages(windows.MUI_LANGUAGE_NAME)
	if err != nil {
		return nil
	}

	return languages
}
