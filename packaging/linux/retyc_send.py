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


# What runs in the scope: a byte tells that systemd-run did its part, then this
# process becomes the agent, which writes nothing there.
IN_SCOPE = 'printf . && exec "$@" >/dev/null'


def launch(argv, flags):
    # No shell reads the paths, and no wait: Gio also reaps the process. Not
    # GLib.spawn_async, whose flags the PyGObject of Fedora 45 refuses.
    return Gio.Subprocess.new(argv, flags | Gio.SubprocessFlags.STDERR_SILENCE)


def send(item, paths):
    argv = [AGENT, "--send", *paths]
    # A scope of its own: the file manager may be a service of systemd, which
    # ends the agent this starts when the file manager quits.
    systemd_run = shutil.which("systemd-run")
    if not systemd_run or not os.path.exists(os.path.join(GLib.get_user_runtime_dir(), "systemd", "private")):
        launch(argv, Gio.SubprocessFlags.STDOUT_SILENCE)
        return

    def answered(stdout, result):
        # The end of the output without the byte: systemd-run failed, and the
        # agent was not launched. Its exit status would not tell: once in the
        # scope, it is the one of the agent.
        if stdout.read_bytes_finish(result).get_size() == 0:
            launch(argv, Gio.SubprocessFlags.STDOUT_SILENCE)

    scope = [systemd_run, "--user", "--scope", "--quiet", "--collect", "--", "/bin/sh", "-c", IN_SCOPE, "sh"]
    process = launch([*scope, *argv], Gio.SubprocessFlags.STDOUT_PIPE)
    process.get_stdout_pipe().read_bytes_async(1, GLib.PRIORITY_DEFAULT, None, answered)


class RetycSendExtension(GObject.GObject, Nautilus.MenuProvider):
    def get_file_items(self, *args):
        # The API 3.0 gives the window before the files, the API 4 does not.
        paths = local_paths(args[-1])
        # The file manager keeps this extension once the package is removed.
        if not paths or not os.access(AGENT, os.X_OK):
            return []
        french = GLib.get_language_names()[0].startswith("fr")
        item = Nautilus.MenuItem(name="Retyc::Send", label=LABEL_FR if french else LABEL_EN)
        item.connect("activate", send, paths)
        return [item]
