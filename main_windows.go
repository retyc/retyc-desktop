//go:build windows

package main

import (
	"context"
	"errors"
	"io"
	"log"
	"os"
	"time"

	"golang.org/x/sys/windows"

	"github.com/retyc/retyc-cli/core/api"
	"github.com/retyc/retyc-cli/core/diag"

	"github.com/retyc/retyc-desktop/internal/agent"
	"github.com/retyc/retyc-desktop/internal/applog"
	"github.com/retyc/retyc-desktop/internal/autostart"
	"github.com/retyc/retyc-desktop/internal/buildinfo"
	"github.com/retyc/retyc-desktop/internal/explorer"
	"github.com/retyc/retyc-desktop/internal/handover"
	"github.com/retyc/retyc-desktop/internal/session"
	"github.com/retyc/retyc-desktop/internal/settings"
	"github.com/retyc/retyc-desktop/internal/transfer"
	"github.com/retyc/retyc-desktop/internal/ui"
	"github.com/retyc/retyc-desktop/internal/vault"
)

// handoverLimit bounds the wait of a launch for the agent that starts, or that
// quits: a cold start may take a while on a busy machine.
const handoverLimit = 60 * time.Second

// run runs the agent until the user quits, or hands l over to the agent that
// already runs, before any other work: Explorer starts one launch per item
// selected.
func run(l launch) int {
	if !l.hidden {
		ui.AllowForeground()
	}
	gate, err := handover.NewGate(ui.UniqueID, os.Args, l.dir)
	if err != nil {
		fatalBox("Retyc n'a pas pu démarrer.")

		return 1
	}
	switch handover.Enter(gate, handoverLimit, 100*time.Millisecond) {
	case handover.Claimed:
		return runAgent(l, gate)
	case handover.Delivered:
		return 0
	case handover.Refused:
	case handover.TimedOut:
		// One message for all the launches of a selection.
		if !l.hidden && gate.FirstToTell() {
			fatalBox(notHandedOver(l.send))
		}
	}

	return 1
}

// notHandedOver explains a launch the agent did not take. It names no file:
// each launch only knows its own.
func notHandedOver(send bool) string {
	if send {
		return "Retyc n'a pas répondu à temps : un ou plusieurs éléments n'ont pas été ajoutés au transfert.\n\n" +
			"Vérifiez la liste dans la fenêtre de Retyc, puis ajoutez ceux qui manquent."
	}

	return "Retyc est déjà lancé, mais ne répond pas. Réessayez dans un instant."
}

// runAgent runs the agent of the session.
func runAgent(l launch, gate *handover.Gate) int {
	// fail tells why the agent cannot run; the launches that wait for it then
	// give up instead of failing one after the other.
	fail := func(msg string) int {
		gate.SetFailed()
		fatalBox(msg)

		return 1
	}
	paths, err := settings.DefaultPaths()
	if err != nil {
		return fail("Retyc ne trouve pas son dossier de données.")
	}
	logger, closer, err := applog.Open(paths.Logs())
	if err != nil {
		logger = log.New(io.Discard, "", 0)
	} else {
		defer func() { _ = closer.Close() }()
	}
	logger.Printf("retyc-desktop %s starting (session start: %t)", buildinfo.Version, l.hidden)

	migrated, err := settings.Migrate(paths)
	switch {
	case errors.Is(err, settings.ErrKeepOld):
		// config.yaml is in force; the old file stays as it is.
		logger.Printf("settings: %v", err)
	case err != nil:
		logger.Printf("settings: %v", err)

		return fail("L'ancien fichier de configuration de Retyc est invalide :\n" + paths.LegacyConfig() +
			"\n\n" + err.Error())
	}
	if migrated {
		logger.Printf("settings: migrated to config.yaml")
	}
	cfg, err := settings.Load(paths.Config())
	if err != nil {
		logger.Printf("settings: %v", err)

		return fail("Le fichier de configuration de Retyc est invalide :\n" + paths.Config() + "\n\n" + err.Error())
	}
	if cfg.API.BaseURL != buildinfo.ProdAPIBaseURL {
		logger.Printf("settings: API %s", cfg.API.BaseURL)
	}
	store := settings.NewStore(paths.Config(), cfg)

	mountDrive := settings.MountEnabled(logger.Printf)
	logger.Printf("drive mount enabled: %t", mountDrive)

	// The diagnostic output of the core names files: it is dropped, never
	// copied to the log (spec § 8.3).
	diag.SetOutput(io.Discard)
	if err := api.InitTLSRoots(); err != nil {
		logger.Printf("TLS roots: %v", err)

		return fail("Retyc n'a pas pu charger les autorités de certification du système.")
	}

	sealer, err := vault.DefaultSealer()
	if err != nil {
		logger.Printf("vault: %v", err)

		return fail("Retyc n'a pas pu ouvrir son coffre sur ce poste.")
	}
	backend := session.New(session.Config{
		APIURL:          cfg.API.BaseURL,
		UserAgent:       buildinfo.UserAgent(),
		Vault:           vault.New(paths.Vault(), sealer),
		Logf:            logger.Printf,
		Settings:        store.Get,
		DefaultSpoolDir: paths.Spool(),
		Drives:          settings.NewDrives(paths.State()),
	})
	session.ApplyLive(cfg)
	var (
		transfers *transfer.Manager
		sent      *transfer.SentList
		received  *transfer.Receiver
	)
	ag := agent.New(backend, agent.Options{
		NoMount: !mountDrive, Logf: logger.Printf,
		// Only once the agent started, in ui.Run.
		OnSessionEnd: func() {
			transfers.Forget()
			sent.Forget()
			received.Forget()
		},
	})
	backend.SetOnSuspect(ag.CheckSoon)
	backend.SetOnAccount(ag.SetAccount)

	// Applied at every start: it also rewrites a Run value an older version
	// wrote (another path, no autostart.Flag).
	applyAutostart := func(enabled bool) error { return setAutostart(enabled, logger) }
	_ = applyAutostart(cfg.Desktop.Autostart)

	applyExplorerMenu := func(enabled bool) error { return setExplorerMenu(enabled, logger) }
	_ = applyExplorerMenu(cfg.Desktop.ExplorerMenu)

	current := func() transfer.Session {
		s, _ := ag.Session().(transfer.Session)

		return s
	}
	transfers = transfer.New(transfer.Options{Session: current, Logf: logger.Printf, OnSuspect: ag.CheckSoon})
	lists := transfer.ListOptions{Session: current, Logf: logger.Printf, OnSuspect: ag.CheckSoon}
	sent = transfer.NewSentList(lists)
	received = transfer.NewReceiver(transfer.ReceiverOptions{ListOptions: lists, Unlock: ag.UnlockKey})

	err = ui.Run(ui.Config{
		Agent:       ag,
		StartHidden: l.hidden,
		Send:        l.send,
		SendPaths:   l.paths,
		Transfers:   transfers,
		Sent:        sent,
		Received:    received,
		Quitting:    gate.SetClosing,
		// The spool files a crash left hold decrypted content: once this
		// is the only agent of the session, nothing of it is mounted, they
		// go. A second launch never gets here.
		BeforeStart: func() {
			purged := settings.PurgeSpool(paths.Spool())
			if dir := store.Get().Mount.SpoolDir; dir != "" {
				purged += settings.PurgeSpool(dir)
			}
			if purged > 0 {
				logger.Printf("spool: %d files left by a previous run removed", purged)
			}
		},
		Settings:          store,
		SetAPIURL:         backend.SetAPIURL,
		ApplyLive:         session.ApplyLive,
		ApplyAutostart:    applyAutostart,
		ApplyExplorerMenu: applyExplorerMenu,
		LogsDir:           paths.Logs(),
		DefaultSpoolDir:   paths.Spool(),
		WebViewDir:        paths.WebView(),
		Logger:            ui.NewWailsLogger(logger.Writer()),
		Logf:              logger.Printf,
	})
	if err != nil {
		logger.Printf("interface: %v", err)

		return fail("Retyc s'est arrêté à cause d'une erreur.")
	}
	logger.Printf("retyc-desktop stopped")

	return 0
}

// setAutostart registers the agent to start with the session, or removes
// it. A development build ("dev") never touches the registration: it would
// replace, or delete, the one of the installed release.
func setAutostart(enabled bool, logger *log.Logger) error {
	if buildinfo.Version == "dev" {
		return nil
	}
	var err error
	if enabled {
		err = autostart.Enable()
	} else {
		err = autostart.Disable()
	}
	if err != nil {
		logger.Printf("%v", err)
	}

	return err
}

// setExplorerMenu adds « Envoyer avec Retyc » to the menu of Explorer, or
// removes it, under the rule of setAutostart for a development build.
func setExplorerMenu(enabled bool, logger *log.Logger) error {
	if buildinfo.Version == "dev" {
		return nil
	}
	var err error
	if enabled {
		err = explorer.Enable()
	} else {
		err = explorer.Disable()
	}
	if err != nil {
		logger.Printf("%v", err)
	}

	return err
}

// uninstall removes what the agent leaves for the user, for the uninstaller:
// its start with the session, « Envoyer avec Retyc », its login, on the server
// too, and its files but the settings.
func uninstall() int {
	err := errors.Join(autostart.Disable(), explorer.Disable())
	paths, perr := settings.DefaultPaths()
	if perr != nil {
		return 1
	}
	cfg, cerr := settings.Load(paths.Config())
	if cerr == nil {
		// Unreadable settings do not tell which server the login is for.
		revokeLogin(paths, cfg)
	}
	// The WebView2 of an agent that was just closed holds its files a moment.
	for try := 0; ; try++ {
		eerr := paths.Erase(cfg.Mount.SpoolDir)
		if eerr == nil {
			break
		}
		if try == eraseTries {
			err = errors.Join(err, eerr)

			break
		}
		time.Sleep(eraseWait)
	}
	if err != nil {
		return 1
	}

	return 0
}

// What uninstall waits for at most: the server, then the files.
const (
	uninstallRevokeTimeout = 10 * time.Second
	eraseTries             = 10
	eraseWait              = 500 * time.Millisecond
)

// revokeLogin ends the stored login on the server, if it can be reached: the
// uninstallation goes on without it.
func revokeLogin(paths settings.Paths, cfg settings.Config) {
	diag.SetOutput(io.Discard)
	if api.InitTLSRoots() != nil {
		return
	}
	sealer, err := vault.DefaultSealer()
	if err != nil {
		return
	}
	backend := session.New(session.Config{
		APIURL: cfg.API.BaseURL, UserAgent: buildinfo.UserAgent(), Vault: vault.New(paths.Vault(), sealer),
	})
	ctx, cancel := context.WithTimeout(context.Background(), uninstallRevokeTimeout)
	defer cancel()
	_ = backend.RevokeStored(ctx)
}

// fatalBox shows an error the agent cannot start with: a release build has
// no console.
func fatalBox(msg string) {
	text, err1 := windows.UTF16PtrFromString(msg)
	title, err2 := windows.UTF16PtrFromString("Retyc")
	if err1 != nil || err2 != nil {
		return
	}
	_, _ = windows.MessageBox(0, text, title, windows.MB_OK|windows.MB_ICONERROR)
}

// printVersion prints the version. A release build has no console of its
// own (GUI subsystem): when its standard output goes nowhere, it writes to
// the console of the parent (cmd, PowerShell), if any.
func printVersion(version string) {
	if h, err := windows.GetStdHandle(windows.STD_OUTPUT_HANDLE); err == nil && h != 0 && h != windows.InvalidHandle {
		printTo(os.Stdout, version)

		return
	}
	attach := windows.NewLazySystemDLL("kernel32.dll").NewProc("AttachConsole")
	const attachParentProcess = ^uintptr(0) // ATTACH_PARENT_PROCESS, (DWORD)-1
	if r, _, _ := attach.Call(attachParentProcess); r == 0 {
		return
	}
	out, err := os.OpenFile("CONOUT$", os.O_WRONLY, 0)
	if err != nil {
		return
	}
	defer func() { _ = out.Close() }()
	printTo(out, version)
}
