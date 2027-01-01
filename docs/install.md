# Install, update and remove

The interface is in French when the system is, in English otherwise; there is no setting for it.

## Windows

Retyc needs the WebView2 runtime, which is part of Windows 11.

The installer needs no administrator rights: it puts the agent in
`%LOCALAPPDATA%\Programs\Retyc` with a shortcut in the Start menu, replaces an
older version (closing the agent and starting it again), and starts the agent
unless it runs silently (`msiexec /i <file> /qn`). Uninstalling ends the login on
the server when it can be reached, and removes the [data of the agent](configuration.md#files) but
`config.yaml`; an update keeps everything.

## macOS

macOS 13 or later, Intel or Apple Silicon. [Verify the download](verify-download.md), then open
the `.dmg` and drag Retyc to Applications. The releases are not signed by an Apple developer account
yet, so macOS blocks the first opening:

1. Open Retyc, and close the message that it cannot be opened.
2. In System Settings > Privacy & Security, click "Open Anyway" next to Retyc.

After an update, macOS asks for this again, and once for the password of the session, to let the new
version read its key in the keychain: choose "Always Allow".

Retyc lives in the menu bar. "Send with Retyc" is in the menu of the files and folders of the
Finder. The start with the session appears as "open" in System Settings > General > Login Items.
To remove Retyc: log out from its menu, untick "Open at login" in its settings, quit, then
put it in the Trash. Its files are in `~/Library/Application Support/Retyc`.

## Linux

Tested on Ubuntu 24.04 (`.deb`) and Fedora 45 (`.rpm`), with GNOME. The CI installs and starts the
packages on Ubuntu 26.04 and Fedora 45, without a desktop. Other distributions with
GTK 4.8 or later and WebKitGTK 6.0 (2.40 or later) may work but are not tested. amd64 and arm64;
the arm64 packages have never been run.

[Verify the download](verify-download.md), then:

```bash
sudo apt install ./retyc-desktop-linux-amd64.deb   # Ubuntu
sudo dnf install ./retyc-desktop-linux-amd64.rpm   # Fedora
```

Installed with `sudo` from a desktop session, Retyc starts by itself a few seconds later. An upgrade
does not start it.

The packages are not signed: `rpm -U` refuses them on Fedora 45, `dnf` installs a local file with
a warning.

- A Secret Service keeps the key that seals the login (GNOME Keyring, oo7 or KWallet). Desktops
  have one; without it Retyc stores nothing.
- "Send with Retyc" is in the menu of the files and folders of Files (Nautilus), Nemo, Caja and
  Dolphin, and in "Open with" elsewhere, for common types of files. Nautilus and Caja need their
  Python bindings, which the packages recommend (`python3-nautilus`, `python3-caja`,
  `nautilus-python`). They read them when they start: quit the file manager (`nautilus -q`,
  `caja -q`), from the button that the window of Retyc then shows or by hand, or log in again to
  see the entry. Caja runs as long as the session: closing its
  windows is not enough.
- GNOME shows no tray icon on Debian and Fedora without the
  [AppIndicator extension](https://extensions.gnome.org/extension/615/appindicator-support/)
  (Ubuntu has it). The window does everything without it: start Retyc again to reopen it.
- On Ubuntu the package adds an AppArmor profile (`/etc/apparmor.d/retyc-desktop`), which
  confines nothing: without it, the system refuses the sandbox of WebKitGTK.
- "Open at login" writes `~/.config/autostart/com.retyc.desktop.desktop`.

To remove Retyc: log out from its menu, quit, then `sudo apt remove retyc-desktop` or
`sudo dnf remove retyc-desktop`. Removing the package never touches home directories;
`retyc-desktop --uninstall`, run before by each user, ends the login and removes the files of the
agent but `config.yaml`. An agent that runs while its package is removed ends by itself, once
its transfers, and the one being prepared, are over, but the login stays on this computer. An upgrade keeps everything, and the
window then offers to restart Retyc to run the new version.
