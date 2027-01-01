package ui

import (
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/retyc/retyc-desktop/internal/xdg"
)

// programCheck is the time between two looks at the program of the agent.
const programCheck = 5 * time.Second

// programReplaced reports whether a package installed another program in the
// place of this one, which runs until it is started again.
func (a *App) programReplaced() bool { return xdg.InstalledState() == xdg.ProgramReplaced }

// watchProgram tells the user once that the agent was upgraded, and quits when it
// was uninstalled: nothing else would end it before the session does.
func (a *App) watchProgram() {
	told, waited, removed := false, false, 0
	for range time.Tick(programCheck) {
		if a.quitting.Load() {
			return
		}
		switch xdg.InstalledState() {
		case xdg.ProgramCurrent:
			removed = 0
		case xdg.ProgramReplaced:
			removed = 0
			if !told {
				told = true
				a.cfg.Logf("ui: the program was replaced: it runs until the next start")
				a.notifier.notify(ReplacedNotice.String())
				application.InvokeAsync(a.refresh)
			}
		case xdg.ProgramRemoved:
			// Twice: a package manager may remove the program a moment before it
			// installs the next one.
			removed++
			switch {
			case removed < 2:
			case a.busy():
				waited = true
			default:
				if removed == 2 || waited {
					waited = false
					a.cfg.Logf("ui: the program was removed: quitting")
					a.notifier.notify(RemovedNotice.String())
				}
				a.quitAgent(false)
			}
		}
	}
}
