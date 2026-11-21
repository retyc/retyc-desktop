//go:build windows

package main

import (
	"io"
	"log"
	"log/slog"
	"os"

	"golang.org/x/sys/windows"

	"github.com/retyc/retyc-cli/pkg/api"
	"github.com/retyc/retyc-cli/pkg/diag"

	"github.com/retyc/retyc-desktop/internal/agent"
	"github.com/retyc/retyc-desktop/internal/applog"
	"github.com/retyc/retyc-desktop/internal/autostart"
	"github.com/retyc/retyc-desktop/internal/buildinfo"
	"github.com/retyc/retyc-desktop/internal/session"
	"github.com/retyc/retyc-desktop/internal/settings"
	"github.com/retyc/retyc-desktop/internal/ui"
	"github.com/retyc/retyc-desktop/internal/vault"
)

// run runs the agent until the user quits.
func run() int {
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
	logger.Printf("retyc-desktop %s starting", buildinfo.Version)

	cfg, err := settings.Load(paths.Config())
	if err != nil {
		logger.Printf("settings: %v", err)
		fatalBox("Le fichier de configuration de Retyc est invalide :\n" + paths.Config() + "\n\n" + err.Error())

		return 1
	}
	if cfg.APIURL != buildinfo.ProdAPIBaseURL {
		logger.Printf("settings: API %s", cfg.APIURL)
	}

	// The diagnostic output of the core names files: it is dropped, never
	// copied to the log (spec § 8.3).
	diag.SetOutput(io.Discard)
	if _, err := api.InitTLSRoots(); err != nil {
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
		APIURL:    cfg.APIURL,
		UserAgent: buildinfo.UserAgent(),
		Vault:     vault.New(paths.Vault(), sealer),
		Logf:      logger.Printf,
	})
	ag := agent.New(backend, agent.Options{Logf: logger.Printf})

	setAutostart(cfg.Autostart, logger)

	err = ui.Run(ui.Config{
		Agent:      ag,
		WebViewDir: paths.WebView(),
		Logger:     slog.New(slog.NewTextHandler(logger.Writer(), &slog.HandlerOptions{Level: slog.LevelWarn})),
		Logf:       logger.Printf,
	})
	if err != nil {
		logger.Printf("interface: %v", err)

		return 1
	}
	logger.Printf("retyc-desktop stopped")

	return 0
}

// setAutostart registers the agent to start with the session, or removes
// it. A development build ("dev") is never registered.
func setAutostart(enabled bool, logger *log.Logger) {
	var err error
	switch {
	case !enabled:
		err = autostart.Disable()
	case buildinfo.Version != "dev":
		err = autostart.Enable()
	}
	if err != nil {
		logger.Printf("%v", err)
	}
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
