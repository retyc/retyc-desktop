//go:build windows

package main

import (
	"errors"
	"io"
	"log"
	"os"

	"golang.org/x/sys/windows"

	"github.com/retyc/retyc-cli/core/api"
	"github.com/retyc/retyc-cli/core/diag"

	"github.com/retyc/retyc-desktop/internal/agent"
	"github.com/retyc/retyc-desktop/internal/applog"
	"github.com/retyc/retyc-desktop/internal/autostart"
	"github.com/retyc/retyc-desktop/internal/buildinfo"
	"github.com/retyc/retyc-desktop/internal/session"
	"github.com/retyc/retyc-desktop/internal/settings"
	"github.com/retyc/retyc-desktop/internal/ui"
	"github.com/retyc/retyc-desktop/internal/vault"
)

// run runs the agent until the user quits. hidden is the launch at session
// start: the window stays hidden unless the agent needs the user.
func run(hidden bool) int {
	paths, err := settings.DefaultPaths()
	if err != nil {
		fatalBox("Retyc ne trouve pas son dossier de données.")

		return 1
	}
	logger, closer, err := applog.Open(paths.Logs())
	if err != nil {
		logger = log.New(io.Discard, "", 0)
	} else {
		defer func() { _ = closer.Close() }()
	}
	logger.Printf("retyc-desktop %s starting (session start: %t)", buildinfo.Version, hidden)

	migrated, err := settings.Migrate(paths)
	switch {
	case errors.Is(err, settings.ErrKeepOld):
		// config.yaml is in force; the old file stays as it is.
		logger.Printf("settings: %v", err)
	case err != nil:
		logger.Printf("settings: %v", err)
		fatalBox("L'ancien fichier de configuration de Retyc est invalide :\n" + paths.LegacyConfig() +
			"\n\n" + err.Error())

		return 1
	}
	if migrated {
		logger.Printf("settings: migrated to config.yaml")
	}
	cfg, err := settings.Load(paths.Config())
	if err != nil {
		logger.Printf("settings: %v", err)
		fatalBox("Le fichier de configuration de Retyc est invalide :\n" + paths.Config() + "\n\n" + err.Error())

		return 1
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
		fatalBox("Retyc n'a pas pu charger les autorités de certification du système.")

		return 1
	}

	sealer, err := vault.DefaultSealer()
	if err != nil {
		logger.Printf("vault: %v", err)

		return 1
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
	ag := agent.New(backend, agent.Options{NoMount: !mountDrive, Logf: logger.Printf})
	backend.SetOnSuspect(ag.CheckSoon)
	backend.SetOnAccount(ag.SetAccount)

	// Applied at every start: it also rewrites a Run value an older version
	// wrote (another path, no autostart.Flag).
	applyAutostart := func(enabled bool) error { return setAutostart(enabled, logger) }
	_ = applyAutostart(cfg.Desktop.Autostart)

	err = ui.Run(ui.Config{
		Agent:       ag,
		StartHidden: hidden,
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
		Settings:        store,
		SetAPIURL:       backend.SetAPIURL,
		ApplyLive:       session.ApplyLive,
		ApplyAutostart:  applyAutostart,
		LogsDir:         paths.Logs(),
		DefaultSpoolDir: paths.Spool(),
		WebViewDir:      paths.WebView(),
		Logger:          ui.NewWailsLogger(logger.Writer()),
		Logf:            logger.Printf,
	})
	if err != nil {
		logger.Printf("interface: %v", err)

		return 1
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
