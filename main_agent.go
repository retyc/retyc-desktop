//go:build windows || darwin || linux

package main

import (
	"context"
	"errors"
	"io"
	"log"
	"sync/atomic"
	"time"

	"github.com/retyc/retyc-cli/core/api"
	"github.com/retyc/retyc-cli/core/diag"

	"github.com/retyc/retyc-desktop/internal/agent"
	"github.com/retyc/retyc-desktop/internal/applog"
	"github.com/retyc/retyc-desktop/internal/autostart"
	"github.com/retyc/retyc-desktop/internal/buildinfo"
	"github.com/retyc/retyc-desktop/internal/handover"
	"github.com/retyc/retyc-desktop/internal/lang"
	"github.com/retyc/retyc-desktop/internal/session"
	"github.com/retyc/retyc-desktop/internal/settings"
	"github.com/retyc/retyc-desktop/internal/transfer"
	"github.com/retyc/retyc-desktop/internal/ui"
	"github.com/retyc/retyc-desktop/internal/unsent"
	"github.com/retyc/retyc-desktop/internal/vault"
)

// handoverLimit bounds the wait of a launch for the agent that starts, or that
// quits: a cold start may take a while on a busy machine.
const handoverLimit = 60 * time.Second

// restarting is set when the agent quits for the program that replaced it.
var restarting atomic.Bool

// run runs the agent until the user quits, or hands l over to the agent that
// already runs, before any other work: Explorer starts one launch per item
// selected.
func run(l launch) int {
	if !l.hidden {
		ui.AllowForeground()
	}
	gate, err := newGate(l)
	if err != nil {
		fatalBox(lang.Say("Retyc n'a pas pu démarrer.", "Retyc could not start."))

		return 1
	}
	switch handover.Enter(gate, handoverLimit, 100*time.Millisecond) {
	case handover.Claimed:
		code := runAgent(l, gate)
		if code == 0 && restarting.Load() {
			restart(gate)
		}

		return code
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
		return lang.Say("Retyc n'a pas répondu à temps : un ou plusieurs éléments n'ont pas été ajoutés au transfert.\n\n"+
			"Vérifiez la liste dans la fenêtre de Retyc, puis ajoutez ceux qui manquent.",
			"Retyc did not respond in time: one or more items were not added to the transfer.\n\nCheck the "+
				"list in the Retyc window, then add the missing ones.")
	}

	return lang.Say("Retyc est déjà lancé, mais ne répond pas. Réessayez dans un instant.",
		"Retyc is already running, but is not responding. Try again in a moment.")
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
		return fail(lang.Say("Retyc ne trouve pas son dossier de données.",
			"Retyc cannot find its data folder."))
	}
	logger, closer, err := applog.Open(paths.Logs())
	if err != nil {
		logger = log.New(io.Discard, "", 0)
	} else {
		defer func() { _ = closer.Close() }()
	}
	logger.Printf("retyc-desktop %s starting (session start: %t)", buildinfo.Version, l.hidden)
	if problem := desktopProblem(); problem != "" {
		logger.Printf("interface: this desktop cannot show it")

		return fail(problem)
	}

	migrated, err := settings.Migrate(paths)
	switch {
	case errors.Is(err, settings.ErrKeepOld):
		// config.yaml is in force; the old file stays as it is.
		logger.Printf("settings: %v", err)
	case err != nil:
		logger.Printf("settings: %v", err)

		return fail(lang.Say("L'ancien fichier de configuration de Retyc est invalide :\n",
			"Retyc's old configuration file is invalid:\n") + paths.LegacyConfig() +
			"\n\n" + err.Error())
	}
	if migrated {
		logger.Printf("settings: migrated to config.yaml")
	}
	cfg, err := settings.Load(paths.Config())
	if err != nil {
		logger.Printf("settings: %v", err)

		return fail(lang.Say("Le fichier de configuration de Retyc est invalide :\n",
			"Retyc's configuration file is invalid:\n") + paths.Config() + "\n\n" + err.Error())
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

		return fail(lang.Say("Retyc n'a pas pu charger les autorités de certification du système.",
			"Retyc could not load the system's certificate authorities."))
	}

	sealer, err := vault.DefaultSealer()
	if err != nil {
		logger.Printf("vault: %v", err)

		return fail(lang.Say("Retyc n'a pas pu ouvrir son coffre sur ce poste.",
			"Retyc could not open its vault on this computer."))
	}
	secrets := vault.New(paths.Vault(), sealer)
	if l.hidden {
		secrets.AtSessionStart()
	}
	drives := settings.NewDrives(paths.State())
	kept := unsent.New(paths.Unsent(), logger.Printf)
	backend := session.New(session.Config{
		Unsent:          kept,
		APIURL:          cfg.API.BaseURL,
		UserAgent:       buildinfo.UserAgent(),
		Vault:           secrets,
		Logf:            logger.Printf,
		Settings:        store.Get,
		DefaultSpoolDir: paths.Spool(),
		Drives:          drives,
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
		Unsent:      kept,
		Quitting:    gate.SetClosing,
		Restarting:  restarting.Store,
		Listening:   gate.SetListening,
		Stopped:     func() { logger.Printf("retyc-desktop stopped") },
		// The spool files a crash left hold decrypted content: once this
		// is the only agent of the session, nothing of it is mounted, they
		// go. A second launch never gets here.
		BeforeStart: func() {
			spools := paths.SpoolDirs(store.Get().Mount.SpoolDir)
			kept.Recover(spools...)
			purged := 0
			for _, dir := range spools {
				purged += settings.PurgeSpool(dir)
			}
			drives.ForgetSpoolDirs()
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

		return fail(lang.Say("Retyc s'est arrêté à cause d'une erreur.", "Retyc stopped because of an error."))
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

// uninstall removes what the agent leaves for the user, for the uninstaller:
// its start with the session, « Envoyer avec Retyc », its login, on the server
// too, and its files but the settings.
func uninstall() int {
	if agentRuns() {
		fatalBox(lang.Say("Retyc est ouvert : quittez-le, puis recommencez.", "Retyc is open: quit it, then try again."))

		return 1
	}
	paths, perr := settings.DefaultPaths()
	err := errors.Join(autostart.Disable(), removeExplorerMenu())
	if perr != nil {
		return 1
	}
	cfg, cerr := settings.Load(paths.Config())
	if cerr == nil {
		// Unreadable settings do not tell which server the login is for.
		revokeLogin(paths, cfg)
	}
	// Erase knows the files, not the key that seals them.
	if sealer, serr := vault.DefaultSealer(); serr == nil {
		_ = vault.New(paths.Vault(), sealer).Wipe()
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
	v := vault.New(paths.Vault(), sealer)
	v.Retire()
	backend := session.New(session.Config{
		APIURL: cfg.API.BaseURL, UserAgent: buildinfo.UserAgent(), Vault: v,
	})
	ctx, cancel := context.WithTimeout(context.Background(), uninstallRevokeTimeout)
	defer cancel()
	_ = backend.RevokeStored(ctx)
}
