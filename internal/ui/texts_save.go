//go:build windows || darwin || linux

package ui

import "github.com/retyc/retyc-desktop/internal/lang"

// The texts of a save of the settings that failed.
var (
	txtSaveFailed = lang.T("Les réglages n'ont pas pu être enregistrés.",
		"The settings could not be saved.")
	txtSaveFailedAfterLogout = lang.T("Vous avez été déconnecté, mais les réglages n'ont pas pu être enregistrés : "+
		"l'adresse du service n'a pas changé. Réessayez d'enregistrer.",
		"You were logged out, but the settings could not be saved: the service address has not changed. "+
			"Try saving again.")
)
