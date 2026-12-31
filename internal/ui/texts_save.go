//go:build windows || darwin || linux

package ui

import "github.com/retyc/retyc-desktop/internal/lang"

// The texts of the outcome of a save of the settings.
var (
	txtSaved        = lang.T("Réglages enregistrés.", "Settings saved.")
	txtSavedRemount = lang.T("Réglages enregistrés. Certains s'appliquent au prochain montage du lecteur.",
		"Settings saved. Some apply the next time the drive is mounted.")
	txtSaveFailed = lang.T("Les réglages n'ont pas pu être enregistrés.",
		"The settings could not be saved.")
	txtSpoolUnusable = lang.T("Ce dossier ne peut pas être créé, ou n'accepte pas l'écriture.",
		"This folder cannot be created or is not writable.")
	txtSavedOffline = lang.T("Réglages enregistrés. Ceux du montage s'appliqueront quand Retyc sera de nouveau en ligne "+
		"et le lecteur remonté.",
		"Settings saved. Drive settings will apply once Retyc is back online and the drive is remounted.")
	txtSaveFailedAfterLogout = lang.T("Vous avez été déconnecté, mais les réglages n'ont pas pu être enregistrés : "+
		"l'adresse du service n'a pas changé. Réessayez d'enregistrer.",
		"You were logged out, but the settings could not be saved: the service address has not changed. "+
			"Try saving again.")
	txtReloginLocal = lang.T("Des fichiers gardés sur ce poste seraient perdus. Déconnectez-vous d'abord depuis le menu "+
		"de l'icône, puis changez l'adresse du service.",
		"Files kept on this computer would be lost. Log out from the Retyc icon menu first, then change "+
			"the service address.")
	txtReloginBusy = lang.T(
		"Des fichiers du lecteur sont encore ouverts en écriture. Fermez-les, puis enregistrez de nouveau.",
		"Files on the drive are still open for writing. Close them, then save again.")
)
