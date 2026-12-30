//go:build windows

package ui

import (
	"errors"
	"path/filepath"

	"golang.org/x/sys/windows"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/retyc/retyc-desktop/internal/agent"
	"github.com/retyc/retyc-desktop/internal/settings"
	"github.com/retyc/retyc-desktop/internal/transfer"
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
	if b.a.unlocksReceived() {
		b.a.cfg.Received.Unlock(p)

		return
	}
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

// SendTransfer sends the transfer with what the user filled in. The outcome
// comes as new Views.
func (b *Bridge) SendTransfer(form transfer.Form) { b.a.cfg.Transfers.Send(form) }

// RemoveTransferItem takes an item out of the transfer.
func (b *Bridge) RemoveTransferItem(id int) { b.a.cfg.Transfers.Remove(id) }

// SentAction runs an action (the ActSent… IDs) on a transfer of the list.
func (b *Bridge) SentAction(action, id string) { b.a.sentAction(action, id) }

// OpenReceived opens a transfer of the list of the received ones.
func (b *Bridge) OpenReceived(id string) { b.a.cfg.Received.Open(id) }

// PickFiles asks for files to add to the transfer.
func (b *Bridge) PickFiles() {
	b.a.pick(b.a.app.Dialog.OpenFile().CanChooseFiles(true).SetTitle(PickFilesTitle).
		AddFilter(PickAllFiles, "*.*"))
}

// PickFolders asks for folders to add to the transfer: the dialog of Windows
// does not take both.
func (b *Bridge) PickFolders() {
	b.a.pick(b.a.app.Dialog.OpenFile().CanChooseDirectories(true).CanChooseFiles(false).SetTitle(PickFoldersTitle))
}

// pick adds what the user chooses in d to the transfer. d opens in the folder
// of the last choice, in the documents of the user before: the working
// directory of the agent, which Windows takes otherwise, is System32 when the
// agent starts with the session.
func (a *App) pick(d *application.OpenFileDialogStruct) {
	a.mu.Lock()
	last := a.pickFolder
	a.mu.Unlock()
	d.SetDirectory(transfer.FirstFolder(
		last, knownFolder(windows.FOLDERID_Documents), knownFolder(windows.FOLDERID_Profile)))
	paths, err := d.AttachToWindow(a.win).PromptForMultipleSelection()
	if err != nil || len(paths) == 0 {
		return // cancelled
	}
	a.mu.Lock()
	a.pickFolder = filepath.Dir(paths[0])
	a.mu.Unlock()
	a.cfg.Transfers.Add(paths)
}

// downloadTo asks where to create the folder of the opened transfer, then
// downloads it there.
func (a *App) downloadTo() {
	o := a.cfg.Received.Snapshot().Opened
	if o == nil {
		return
	}
	a.mu.Lock()
	last := a.downloadFolder
	a.mu.Unlock()
	d := a.app.Dialog.OpenFile().CanChooseDirectories(true).CanChooseFiles(false).SetTitle(DownloadToTitle)
	d.SetDirectory(transfer.FirstFolder(
		last, knownFolder(windows.FOLDERID_Downloads), knownFolder(windows.FOLDERID_Profile)))
	dir, err := d.AttachToWindow(a.win).PromptForSingleSelection()
	if err != nil || dir == "" {
		return // cancelled
	}
	a.mu.Lock()
	a.downloadFolder = dir
	a.mu.Unlock()
	a.cfg.Received.StartDownload(o.ID, dir)
}

// knownFolder returns a folder of the user, wherever it was moved (OneDrive),
// "" when there is none.
func knownFolder(id *windows.KNOWNFOLDERID) string {
	dir, err := windows.KnownFolderPath(id, windows.KF_FLAG_DEFAULT)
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
		return SaveResult{Confirm: a.confirmRelogin(st)}, false, false
	}
	err := a.cfg.Agent.CheckUnmount(false)
	if err == nil {
		switch a.stopSending() {
		case transfer.AlreadySent:
			return SaveResult{Error: TransferSentMeanwhile}, false, false
		case transfer.StillStopping:
			return SaveResult{Error: TransferStillStopping}, false, false
		case transfer.Stopped:
		}
		a.stopDownload()
		err = a.cfg.Agent.Logout(false)
	}
	switch {
	case errors.Is(err, agent.ErrLocalFiles):
		return SaveResult{Error: txtReloginLocal}, false, false
	case errors.Is(err, agent.ErrBusy):
		return SaveResult{Error: txtReloginBusy}, false, false
	case err != nil:
		return SaveResult{Error: txtSaveFailed}, false, false
	}

	return SaveResult{}, true, true
}

// confirmRelogin asks to confirm a change of API, with what it interrupts.
func (a *App) confirmRelogin(st agent.Status) string {
	text := ConfirmReloginText(st, a.cfg.Transfers.Snapshot())
	if a.cfg.Received.Snapshot().Downloading() {
		text = txtDownloadLost + " " + text
	}

	return text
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
	if ch.ExplorerMenu {
		if err := a.cfg.ApplyExplorerMenu(c.Desktop.ExplorerMenu); err != nil {
			a.cfg.Logf("ui: explorer menu: %v", err)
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
