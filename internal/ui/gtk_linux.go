package ui

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/ebitengine/purego"

	"github.com/retyc/retyc-desktop/internal/lang"
	"github.com/retyc/retyc-desktop/internal/xdg"
)

// The libraries of the interface: Wails opens the same ones.
const (
	libGTK  = "libgtk-4.so.1"
	libGLib = "libglib-2.0.so.0"
)

var webLibs = []string{"libwebkitgtk-6.0.so.4", "libjavascriptcoregtk-6.0.so.1", "libsoup-3.0.so.0"}

// gtkMinor is the oldest GTK 4 that Wails runs with.
const gtkMinor = 8

// gtkSetStartupID is the function of GTK that Wails does not offer. It is bound
// by CheckDesktop, before any other use.
var gtkSetStartupID func(window uintptr, id string)

// CheckDesktop returns why the interface cannot run here, for the user, or "".
// Wails would end the process without a word that they can see. It is called
// once, on the main thread, before Run.
func CheckDesktop() string {
	handles, missing := map[string]uintptr{}, []string{}
	for _, name := range append([]string{libGLib, libGTK}, webLibs...) {
		h, err := purego.Dlopen(name, purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			missing = append(missing, name)
		}
		handles[name] = h
	}
	if len(missing) > 0 {
		return missingLibs(missing)
	}
	var minor func() uint32
	purego.RegisterLibFunc(&minor, handles[libGTK], "gtk_get_minor_version")
	if minor() < gtkMinor {
		return lang.Say("Retyc a besoin de GTK 4.8 ou plus récent : celui de ce système est trop ancien.",
			"Retyc needs GTK 4.8 or later: the one of this system is too old.")
	}
	purego.RegisterLibFunc(&gtkSetStartupID, handles[libGTK], "gtk_window_set_startup_id")

	var setName func(string)
	var initCheck func() int32
	purego.RegisterLibFunc(&setName, handles[libGLib], "g_set_prgname")
	purego.RegisterLibFunc(&initCheck, handles[libGTK], "gtk_init_check")
	setName(UniqueID) // before the display: the desktop knows the windows by it
	if initCheck() == 0 {
		return lang.Say("Retyc a besoin d'une session graphique : aucun affichage n'est accessible.",
			"Retyc needs a graphical session: no display can be reached.")
	}
	conn, err := xdg.Bus()
	if err != nil {
		return lang.Say("Retyc a besoin du bus de votre session (D-Bus), qui ne répond pas. Lancez Retyc depuis "+
			"votre session graphique.",
			"Retyc needs the bus of your session (D-Bus), which does not respond. Start Retyc from your "+
				"graphical session.")
	}
	_ = conn.Close()
	if sandboxBlocked() {
		return lang.Say("Ce système empêche Retyc d'isoler sa fenêtre (espaces de noms utilisateur refusés par "+
			"AppArmor). Réinstallez Retyc avec son paquet, qui l'autorise, ou demandez à votre administrateur.",
			"This system prevents Retyc from isolating its window (user namespaces denied by AppArmor). "+
				"Reinstall Retyc from its package, which allows it, or ask your administrator.")
	}

	return ""
}

// missingLibs tells what to install for the libraries missing.
func missingLibs(missing []string) string {
	names := strings.Join(missing, ", ")

	return lang.Say("Retyc a besoin de GTK 4 et de WebKitGTK 6.0, absents ou incomplets sur ce système ("+names+").\n\n"+
		"Installez libwebkitgtk-6.0-4 (Ubuntu, Debian) ou webkitgtk6.0 (Fedora), puis relancez Retyc.",
		"Retyc needs GTK 4 and WebKitGTK 6.0, missing or incomplete on this system ("+names+").\n\n"+
			"Install libwebkitgtk-6.0-4 (Ubuntu, Debian) or webkitgtk6.0 (Fedora), then start Retyc again.")
}

// sandboxTimeout bounds the trial of the sandbox.
const sandboxTimeout = 5 * time.Second

// sandboxBlocked reports whether AppArmor forbids the user namespaces that the
// sandbox of WebKitGTK is made of (Ubuntu): the web view would end the process.
// The package has a profile that allows them. Tried only where they are
// restricted.
func sandboxBlocked() bool {
	b, err := os.ReadFile("/proc/sys/kernel/apparmor_restrict_unprivileged_userns")
	if err != nil || strings.TrimSpace(string(b)) != "1" ||
		os.Getenv("WEBKIT_DISABLE_SANDBOX_THIS_IS_DANGEROUS") != "" { // the switch of WebKitGTK
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), sandboxTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, "/usr/bin/bwrap", "--unshare-user", "--ro-bind", "/", "/", "/usr/bin/true").
		CombinedOutput()

	return err != nil && namespaceDenied(string(out))
}

// namespaceDenied reports whether output, of bwrap, is the refusal of a user
// namespace rather than another failure.
func namespaceDenied(output string) bool {
	output = strings.ToLower(output)

	return (strings.Contains(output, "uid map") || strings.Contains(output, "namespace")) &&
		(strings.Contains(output, "permission denied") || strings.Contains(output, "not permitted") ||
			strings.Contains(output, "no permissions"))
}

// setStartupID gives window the token of a launch. Main thread.
func setStartupID(window uintptr, token string) { gtkSetStartupID(window, token) }

// setSecretText copies nothing, and copyText does without it (marksSecrets): the
// clipboard managers of Linux keep what comes
// without the type x-kde-passwordManagerHint, of value "secret". GTK 4 lets an
// application announce it, but never gives its value, on X11 as on Wayland:
// gdk_intern_mime_type refuses a type without a slash (seen in 4.14 and 4.24).
func setSecretText(string) bool { return false }
