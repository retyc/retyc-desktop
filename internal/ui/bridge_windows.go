//go:build windows

package ui

import (
	"errors"

	"golang.org/x/sys/windows"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/retyc/retyc-desktop/internal/agent"
	"github.com/retyc/retyc-desktop/internal/settings"
)

// Bridge is the service the page calls. Every exported method is callable
// from the page: keep it to these.
type Bridge struct {
	a *App
}

// View returns what the window shows now.
func (b *Bridge) View() View { return b.a.view() }

// Action runs an action of the window (the Act… IDs).
func (b *Bridge) Action(id string) { b.a.action(id) }

// Unlock unlocks the key with passphrase. The outcome comes as a new View.
func (b *Bridge) Unlock(passphrase string) {
	p := []byte(passphrase)
	if err := b.a.cfg.Agent.Unlock(p); err != nil && !errors.Is(err, agent.ErrWrongPassphrase) {
		b.a.cfg.Logf("ui: unlock did not complete")
	}
}

// Settings returns the settings screen, with the settings in force.
func (b *Bridge) Settings() SettingsForm {
	form := NewSettingsForm(b.a.cfg.Settings.Get(), b.a.cfg.DefaultSpoolDir)
	if b.a.cfg.Agent.Status().NoMount {
		return form.WithoutMount()
	}

	return form
}

// SaveSettings checks and saves the settings of the form. A change of API
// is only made with confirm (it logs out first, refused while files are
// open).
func (b *Bridge) SaveSettings(values map[string]string, confirm bool) SaveResult {
	return b.a.saveSettings(values, confirm)
}

// BrowseFolder asks for a folder, starting from current; "" when the user
// cancelled.
func (b *Bridge) BrowseFolder(current string) string {
	d := b.a.app.Dialog.OpenFile().
		CanChooseDirectories(true).CanChooseFiles(false).
		SetTitle(BrowseTitle)
	if current != "" {
		d.SetDirectory(current)
	}
	dir, err := d.PromptForSingleSelection()
	if err != nil {
		return ""
	}

	return dir
}

// CloseSettings leaves the settings screen.
func (b *Bridge) CloseSettings() { b.a.closeOverlay() }

// saveSettings is SaveSettings.
func (a *App) saveSettings(values map[string]string, confirm bool) SaveResult {
	old := a.cfg.Settings.Get()
	c, errs := ParseForm(old, values)
	if len(errs) == 0 {
		errs = a.checkMachine(old, c)
	}
	if len(errs) > 0 {
		return SaveResult{Errors: errs}
	}
	ch := Changes(old, c)
	loggedOut := false
	if ch.Relogin {
		res, out, ok := a.logoutForAPI(confirm)
		if !ok {
			return res
		}
		loggedOut = out
	}
	if err := a.cfg.Settings.Save(c); err != nil {
		a.cfg.Logf("ui: saving the settings failed")
		if loggedOut {
			return SaveResult{Error: txtSaveFailedAfterLogout}
		}

		return SaveResult{Error: txtSaveFailed}
	}

	return a.applySaved(ch, c)
}

// logoutForAPI logs out before a change of API, once confirmed. Logout
// cancels a login waiting for its approval too: no login may complete
// against the old service once the new one is set. ok is false when the
// save must stop there with res; out reports a logout made.
func (a *App) logoutForAPI(confirm bool) (res SaveResult, out, ok bool) {
	st := a.cfg.Agent.Status()
	if st.State == agent.Disconnected && st.Activity == agent.Idle {
		return SaveResult{}, false, true
	}
	if !confirm {
		return SaveResult{Confirm: ConfirmReloginText(st)}, false, false
	}
	switch err := a.cfg.Agent.Logout(false); {
	case errors.Is(err, agent.ErrLocalFiles):
		return SaveResult{Error: txtReloginLocal}, false, false
	case errors.Is(err, agent.ErrBusy):
		return SaveResult{Error: txtReloginBusy}, false, false
	case err != nil:
		return SaveResult{Error: txtSaveFailed}, false, false
	}

	return SaveResult{}, true, true
}

// applySaved puts in force what the saved settings change at once, and
// says what is left for the next mount.
func (a *App) applySaved(ch Change, c settings.Config) SaveResult {
	if ch.Relogin {
		a.cfg.Agent.CancelLogin()
		a.cfg.SetAPIURL(c.API.BaseURL)
		application.InvokeAsync(a.refresh)
	}
	a.cfg.ApplyLive(c)
	if ch.Autostart {
		if err := a.cfg.ApplyAutostart(c.Desktop.Autostart); err != nil {
			a.cfg.Logf("ui: autostart: %v", err)
		}
	}
	res := SaveResult{Saved: true, Notice: txtSaved}
	switch st := a.cfg.Agent.Status(); {
	case !ch.Remount || st.Drive == "":
	case st.State == agent.Offline:
		res.Notice = txtSavedOffline
	default:
		res.Notice, res.Remount = txtSavedRemount, true
	}

	return res
}

// checkMachine checks what the form cannot: that the spool folder can be
// created and written, and that a fixed drive letter is free (or is the
// drive's own). Without the drive there is nothing to check: these settings
// are neither shown nor used.
func (a *App) checkMachine(old, c settings.Config) map[string]string {
	errs := map[string]string{}
	if a.cfg.Agent.Status().NoMount {
		return errs
	}
	spool := c.Mount.SpoolDir
	if spool == "" {
		spool = a.cfg.DefaultSpoolDir
	}
	if err := settings.CheckSpoolDir(spool); err != nil {
		a.cfg.Logf("ui: %v", err)
		errs["mount.spool_dir"] = txtSpoolUnusable
	}
	if fixed, _ := settings.ParseDrive(c.Desktop.Drive); fixed != "" && c.Desktop.Drive != old.Desktop.Drive &&
		fixed != a.cfg.Agent.Status().Drive && driveInUse(fixed) {
		errs["desktop.drive"] = DriveTaken(fixed)
	}

	return errs
}

// driveInUse reports whether a volume uses the letter of drive ("R:").
func driveInUse(drive string) bool {
	used, err := windows.GetLogicalDrives()
	if err != nil {
		return false
	}

	return used&(1<<(drive[0]-'A')) != 0
}
