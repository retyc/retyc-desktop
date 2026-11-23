package ui

import "strings"

// iconEntryMatches reports whether value, the ExecutablePath of an entry of
// HKCU\Control Panel\NotifyIconSettings, names exe. Windows writes it either
// as a plain path or with a known folder for its start, as
// "{6D809377-6AF0-444B-8957-A3773F02200E}\Retyc\retyc-desktop.exe" (Program
// Files): folders maps such GUIDs (in braces, any case) to their path. A
// GUID not in folders matches on the rest of the path. Case is ignored, as
// Windows does.
func iconEntryMatches(value, exe string, folders map[string]string) bool {
	value, exe = strings.ReplaceAll(value, "/", `\`), strings.ReplaceAll(exe, "/", `\`)
	if value == "" || exe == "" {
		return false
	}
	if strings.HasPrefix(value, "{") {
		end := strings.Index(value, "}")
		if end < 0 {
			return false
		}
		guid, rest := strings.ToUpper(value[:end+1]), value[end+1:]
		if !strings.HasPrefix(rest, `\`) || len(rest) < 2 {
			return false
		}
		for id, dir := range folders {
			if strings.EqualFold(id, guid) {
				return strings.EqualFold(strings.TrimRight(dir, `\`)+rest, exe)
			}
		}

		return len(exe) > len(rest) && strings.EqualFold(exe[len(exe)-len(rest):], rest)
	}

	return strings.EqualFold(value, exe)
}
