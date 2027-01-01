package ui

import (
	"path/filepath"
	"runtime"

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

// Unlock unlocks the key with passphrase, for the received transfer on screen.
// The outcome comes as a new View.
func (b *Bridge) Unlock(passphrase string) {
	if b.a.unlocksReceived() {
		b.a.cfg.Received.Unlock([]byte(passphrase))
	}
}

// Settings returns the settings screen, with the settings in force.
func (b *Bridge) Settings() SettingsForm {
	return NewSettingsForm(b.a.cfg.Settings.Get()).ForOS(runtime.GOOS)
}

// SaveSettings checks and saves the settings of the form. A change of API
// is only made with confirm (it logs out first).
func (b *Bridge) SaveSettings(values map[string]string, confirm bool) SaveResult {
	return b.a.saveSettings(values, confirm)
}

// SendTransfer sends the transfer with what the user filled in. The outcome
// comes as new Views.
func (b *Bridge) SendTransfer(form transfer.Form) { b.a.cfg.Transfers.Send(form) }

// CheckRecipients reads what the user typed or pasted as recipients: the page has
// no rule of its own about addresses.
func (b *Bridge) CheckRecipients(text string) RecipientsView {
	return describeRecipients(b.a.cfg.Transfers.CheckRecipients(text))
}

// SearchMembers returns the members of the organization that search finds, "" for
// all. It may wait for the server.
func (b *Bridge) SearchMembers(search string) MembersView {
	return describeMembers(b.a.cfg.Transfers.SearchMembers(search))
}

// RemoveTransferItem takes an item out of the transfer.
func (b *Bridge) RemoveTransferItem(id int) { b.a.cfg.Transfers.Remove(id) }

// SentAction runs an action (the ActSent… IDs) on a transfer of the list.
func (b *Bridge) SentAction(action, id string) { b.a.sentAction(action, id) }

// OpenReceived opens a transfer of the list of the received ones.
func (b *Bridge) OpenReceived(id string) { b.a.cfg.Received.Open(id) }

// PickFiles asks for files to add to the transfer.
func (b *Bridge) PickFiles() {
	b.a.pick(anyFile(b.a.app.Dialog.OpenFile().CanChooseFiles(true).SetTitle(PickFilesTitle.String())))
}

// PickFolders asks for folders to add to the transfer: the dialog of Windows
// does not take both.
func (b *Bridge) PickFolders() {
	b.a.pick(b.a.app.Dialog.OpenFile().CanChooseDirectories(true).CanChooseFiles(false).
		SetTitle(PickFoldersTitle.String()))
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
		last, documentsDir(), homeDir()))
	paths, err := a.attach(d).PromptForMultipleSelection()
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
	d := a.app.Dialog.OpenFile().CanChooseDirectories(true).CanChooseFiles(false).SetTitle(DownloadToTitle.String())
	d.SetDirectory(transfer.FirstFolder(
		last, downloadsDir(), homeDir()))
	dir, err := a.attach(d).PromptForSingleSelection()
	if err != nil || dir == "" {
		return // cancelled
	}
	a.mu.Lock()
	a.downloadFolder = dir
	a.mu.Unlock()
	a.cfg.Received.StartDownload(o.ID, dir)
}

// CloseSettings leaves the settings screen.
func (b *Bridge) CloseSettings() { b.a.closeOverlay() }

// saveSettings is SaveSettings.
func (a *App) saveSettings(values map[string]string, confirm bool) SaveResult {
	old := a.cfg.Settings.Get()
	c, errs := ParseForm(old, values)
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
			return SaveResult{Error: txtSaveFailedAfterLogout.String()}
		}

		return SaveResult{Error: txtSaveFailed.String()}
	}

	a.applySaved(ch, c)

	return SaveResult{Saved: true}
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
		return SaveResult{Confirm: a.confirmRelogin()}, false, false
	}
	switch a.stopSending() {
	case transfer.AlreadySent:
		return SaveResult{Error: TransferSentMeanwhile.String()}, false, false
	case transfer.StillStopping:
		return SaveResult{Error: TransferStillStopping.String()}, false, false
	case transfer.Stopped:
	}
	a.stopDownload()
	if err := a.cfg.Agent.Logout(); err != nil {
		return SaveResult{Error: txtSaveFailed.String()}, false, false
	}

	return SaveResult{}, true, true
}

// confirmRelogin asks to confirm a change of API, with what it interrupts.
func (a *App) confirmRelogin() string {
	text := ConfirmReloginText(a.cfg.Transfers.Snapshot())
	if a.cfg.Received.Snapshot().Downloading() {
		text = txtDownloadLost.String() + " " + text
	}

	return text
}

// applySaved puts in force what the saved settings change.
func (a *App) applySaved(ch Change, c settings.Config) {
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
	if ch.UpdateCheck {
		a.cfg.Updates.Wake()
	}
}
