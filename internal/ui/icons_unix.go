//go:build darwin || linux

package ui

import _ "embed"

var (
	//go:embed icons/tray-ok.png
	trayOKIcon []byte
	//go:embed icons/tray-warn.png
	trayWarnIcon []byte
	//go:embed icons/tray-off.png
	trayOffIcon []byte
	//go:embed icons/tray-offline.png
	trayOfflineIcon []byte
	//go:embed icons/tray-error.png
	trayErrorIcon []byte
)

// trayIcons are the icons of the menu bar, or of the notification area, by status dot.
var trayIcons = map[TrayBadge][]byte{
	BadgeOK:      trayOKIcon,
	BadgeWarn:    trayWarnIcon,
	BadgeOff:     trayOffIcon,
	BadgeOffline: trayOfflineIcon,
	BadgeError:   trayErrorIcon,
}
