"""Send with Retyc, in the menu of the files and folders of Nautilus.

For nautilus-python, with the API 3.0 or 4.x of Nautilus. The whole selection
goes to one launch of the agent. Local files only.
"""

import os
import shutil

from gi.repository import GLib, GObject, Gio, Nautilus

AGENT = "/usr/bin/retyc-desktop"
LABEL_EN = "Send with Retyc"
LABEL_FR = "Envoyer avec Retyc"


def local_paths(files):
    """The paths of files, or None when one of them is not on this machine."""
    paths = []
    for file in files:
        path = file.get_location().get_path() if file.get_uri_scheme() == "file" else None
        if not path:
            return None
        paths.append(path)
    return paths


def send(item, paths):
    argv = [AGENT, "--send", *paths]
    # A scope of its own: the file manager may be a service of systemd, which
    # ends the agent this starts when the file manager quits.
    systemd_run = shutil.which("systemd-run")
    if systemd_run and os.path.exists(os.path.join(GLib.get_user_runtime_dir(), "systemd", "private")):
        argv = [systemd_run, "--user", "--scope", "--quiet", "--collect", "--", *argv]
    # No shell, and no wait: Gio also reaps the process. Not GLib.spawn_async, whose
    # flags the PyGObject of Fedora 45 refuses.
    Gio.Subprocess.new(argv, Gio.SubprocessFlags.STDOUT_SILENCE | Gio.SubprocessFlags.STDERR_SILENCE)


class RetycSendExtension(GObject.GObject, Nautilus.MenuProvider):
    def get_file_items(self, *args):
        # The API 3.0 gives the window before the files, the API 4 does not.
        paths = local_paths(args[-1])
        if not paths:
            return []
        french = GLib.get_language_names()[0].startswith("fr")
        item = Nautilus.MenuItem(name="Retyc::Send", label=LABEL_FR if french else LABEL_EN)
        item.connect("activate", send, paths)
        return [item]
