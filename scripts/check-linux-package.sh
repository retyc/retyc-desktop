#!/bin/sh
# check-linux-package.sh PACKAGE VERSION: checks a .deb or .rpm of a release on
# Linux: its content, then, when it is for this architecture, that the package
# manager installs it with its dependencies, that the agent starts, hands a
# second launch over and ends cleanly, and that removing the package leaves
# nothing. It runs as root and installs packages and a user: this is for a
# container or a machine of the CI, or a test one.
#
# Tested with Ubuntu 24.04, Ubuntu 26.04 and Fedora 45. In a container, the sandbox of
# WebKitGTK needs:
#
#   docker run --security-opt seccomp=unconfined --security-opt apparmor=unconfined \
#       --security-opt systempaths=unconfined ...
#
# and, on an Ubuntu host, sysctl kernel.apparmor_restrict_unprivileged_userns=0.
set -eu

fail() { echo "check-linux-package.sh: $*" >&2; exit 1; }
step() { echo "check-linux-package.sh: $*"; }

[ $# -eq 2 ] || fail "usage: check-linux-package.sh PACKAGE VERSION"
package=$(realpath "$1") version=$2
[ -f "$package" ] || fail "$package: no such file"
[ "$(id -u)" -eq 0 ] || fail "must run as root"

user=retyc-check
files="
/usr/bin/retyc-desktop
/usr/share/applications/com.retyc.desktop.desktop
/usr/share/applications/com.retyc.desktop.send.desktop
/usr/share/metainfo/com.retyc.desktop.metainfo.xml
/usr/share/icons/hicolor/48x48/apps/com.retyc.desktop.png
/usr/share/icons/hicolor/256x256/apps/com.retyc.desktop.png
/usr/share/icons/hicolor/scalable/apps/com.retyc.desktop.svg
/usr/share/icons/hicolor/22x22/status/com.retyc.desktop-ok.png
/usr/share/icons/hicolor/48x48/status/com.retyc.desktop-error.png
/usr/share/nautilus-python/extensions/retyc_send.py
/usr/share/caja-python/extensions/retyc_send_caja.py
/usr/share/nemo/actions/retyc-send.nemo_action
/usr/share/kio/servicemenus/retyc-send.desktop
/usr/share/retyc-desktop/apparmor
"

export DEBIAN_FRONTEND=noninteractive
tmp=$(mktemp -d)
session=
cleanup() {
	if id "$user" >/dev/null 2>&1; then
		pkill -KILL -u "$user" || true
		sleep 1
		userdel -r "$user" >/dev/null 2>&1 || true
	fi
	[ -z "$session" ] || kill "$session" 2>/dev/null || true
	rm -rf "$tmp"
}
trap cleanup EXIT

case $package in
*.deb)
	format=deb
	arch=$(dpkg-deb -f "$package" Architecture)
	native=$(dpkg --print-architecture)
	install() { apt-get install -y -qq "$@" >"$tmp/install.log" || { cat "$tmp/install.log"; return 1; }; }
	reinstall() { install --reinstall "$package"; }
	remove() { apt-get remove -y -qq retyc-desktop >/dev/null; }
	list() { dpkg-deb -c "$package" | awk '{ sub(/^\./, "", $6); print $6 }'; }
	extract() { dpkg-deb -x "$package" "$1"; }
	installed() { dpkg-query -W -f '${db:Status-Status}' "$1" 2>/dev/null | grep -qx installed; }
	;;
*.rpm)
	format=rpm
	arch=$(rpm -qp --qf '%{ARCH}' "$package")
	native=$(rpm --eval '%{_arch}')
	install() { dnf install -y -q --nogpgcheck "$@" >"$tmp/install.log" 2>&1 || { cat "$tmp/install.log"; return 1; }; }
	# Not dnf, which finds nothing to do for a local file.
	reinstall() { rpm -U --replacepkgs --nosignature "$package"; }
	remove() { dnf remove -y -q retyc-desktop >/dev/null; }
	list() { rpm -qlp "$package"; }
	extract() {
		command -v cpio >/dev/null || install cpio
		(cd "$1" && rpm2cpio "$package" | cpio -idm --quiet)
	}
	installed() { rpm -q "$1" >/dev/null 2>&1; }
	;;
*) fail "$package is neither a .deb nor a .rpm" ;;
esac

step "content of $package ($arch)"
list >"$tmp/files"
for file in $files; do
	grep -qx "$file" "$tmp/files" || fail "$file is not in the package"
done
mkdir "$tmp/root"
extract "$tmp/root"
# The machine field of the ELF header: x86-64 or AArch64.
machine=$(od -An -tu2 -j18 -N2 "$tmp/root/usr/bin/retyc-desktop" | tr -d ' ')
case $arch in
amd64 | x86_64) [ "$machine" = 62 ] || fail "the binary is not for $arch" ;;
arm64 | aarch64) [ "$machine" = 183 ] || fail "the binary is not for $arch" ;;
*) fail "unexpected architecture $arch" ;;
esac
if [ "$arch" != "$native" ]; then
	step "$package is good (content only: this machine is $native)"
	exit 0
fi

! installed retyc-desktop || fail "retyc-desktop is installed already"
! id "$user" >/dev/null 2>&1 || fail "the user $user exists"

# What the distribution has on a desktop before Retyc: a file manager, for the
# Python bindings to follow it, and on Fedora its own Secret Service (oo7).
step "install"
if [ $format = deb ]; then
	apt-get update -qq
	install apparmor nautilus
else
	install nautilus oo7-daemon
fi
install "$package"

# What Wails dlopens: the declared dependencies must be enough for it, before
# the tools of this check bring anything else.
for lib in libglib-2.0.so.0 libgobject-2.0.so.0 libgio-2.0.so.0 libgtk-4.so.1 \
	libwebkitgtk-6.0.so.4 libjavascriptcoregtk-6.0.so.1 libsoup-3.0.so.0; do
	PATH=$PATH:/usr/sbin:/sbin ldconfig -p | grep -q "$lib" || fail "$lib is not installed"
done
if [ $format = deb ]; then
	installed python3-nautilus || fail "the recommended python3-nautilus was not installed"
else
	installed nautilus-python || fail "the recommended nautilus-python was not installed"
	! installed gnome-keyring || fail "gnome-keyring was installed beside oo7"
fi

step "tools of the check"
if [ $format = deb ]; then
	install xvfb xauth dbus gnome-keyring libglib2.0-bin desktop-file-utils appstream python3 python3-gi procps
else
	install xorg-x11-server-Xvfb xauth dbus-daemon glib2 desktop-file-utils appstream python3 python3-gobject procps-ng shadow-utils util-linux
fi

step "files"
got=$(retyc-desktop --version)
[ "$got" = "$version" ] || fail "version $got, want $version"
desktop-file-validate /usr/share/applications/com.retyc.desktop.desktop /usr/share/applications/com.retyc.desktop.send.desktop
appstreamcli validate --no-net /usr/share/metainfo/com.retyc.desktop.metainfo.xml
for extension in /usr/share/nautilus-python/extensions/retyc_send.py /usr/share/caja-python/extensions/retyc_send_caja.py; do
	PYTHONPYCACHEPREFIX="$tmp/pycache" python3 -m py_compile "$extension"
done
# The extension of Nautilus, with the real Nautilus API of the distribution.
# Its entry is really activated: PyGObject refuses some calls only when they run.
cat >"$tmp/agent" <<'AGENT'
#!/bin/sh
printf '%s\n' "$@" >"$0.tmp"
mv "$0.tmp" "$0.args"
AGENT
chmod 755 "$tmp/agent"
PYTHONDONTWRITEBYTECODE=1 python3 - "$tmp/agent" <<'PYTHON'
import os
import sys
import time

sys.path.insert(0, "/usr/share/nautilus-python/extensions")
import retyc_send
from gi.repository import Gio


class File:
    def get_uri_scheme(self):
        return "file"

    def get_location(self):
        return Gio.File.new_for_path("/tmp/a file")


items = retyc_send.RetycSendExtension().get_file_items([File()])
assert len(items) == 1, items
retyc_send.AGENT = sys.argv[1]
items[0].activate()
for _ in range(100):
    if os.path.exists(sys.argv[1] + ".args"):
        break
    time.sleep(0.1)
with open(sys.argv[1] + ".args") as f:
    got = f.read()
assert got == "--send\n/tmp/a file\n", got
PYTHON
if [ -e /etc/apparmor.d/abi/4.0 ]; then
	[ -f /etc/apparmor.d/retyc-desktop ] || fail "the AppArmor profile is not installed"
	if command -v apparmor_parser >/dev/null; then
		apparmor_parser -Q -K -T /etc/apparmor.d/retyc-desktop || fail "AppArmor cannot read the profile"
	fi
fi

step "start"
useradd -m "$user"
home=$(getent passwd "$user" | cut -d: -f6)
run=$tmp/run
mkdir "$run"
chown "$user" "$run"
chmod 711 "$tmp"
chmod 700 "$run"
# The session of the user: a D-Bus of its own, an X server, and the Secret
# Service of the distribution with an unlocked keyring.
cat >"$tmp/session.sh" <<'SESSION'
set -eu
format=$1 version=$2 run=$3
data=$HOME/.local/share/retyc-desktop
fail() { echo "check-linux-package.sh: $*" >&2; cat "$run/agent.out" "$data"/logs/* >&2 2>/dev/null || true; exit 1; }
waits() {
	left=$(($1 * 2)); shift
	until "$@"; do
		left=$((left - 1))
		[ "$left" -gt 0 ] || return 1
		sleep 0.5
	done
}
logged() { grep -qs "$1" "$data"/logs/*; }
secrets() {
	object=$1; shift
	gdbus call --session --dest org.freedesktop.secrets --object-path "$object" --method "$@" 2>/dev/null
}
unlocked() {
	collection=$(secrets /org/freedesktop/secrets org.freedesktop.Secret.Service.ReadAlias default |
		grep -o '/org/freedesktop/secrets/collection/[A-Za-z0-9_]*') || return 1
	secrets "$collection" org.freedesktop.DBus.Properties.Get org.freedesktop.Secret.Collection Locked |
		grep -q false
}
gone() { ! kill -0 "$agent" 2>/dev/null; }

if [ "$format" = deb ]; then
	printf retyc | gnome-keyring-daemon --unlock >/dev/null
	gnome-keyring-daemon --start --components=secrets >/dev/null
else
	printf retyc | /usr/libexec/oo7-daemon --login >"$run/keyring.log" 2>&1 &
fi
waits 20 unlocked || fail "no unlocked keyring"

retyc-desktop >"$run/agent.out" 2>&1 &
agent=$!
waits 60 logged "retyc-desktop $version starting" || fail "the agent did not start"
sleep 10
! gone || fail "the agent did not stay"
# What MATE and Xfce need to show the icon, from private fields of Wails.
gdbus call --session --dest "org.kde.StatusNotifierItem-$agent-1" --object-path /StatusNotifierItem \
	--method org.freedesktop.DBus.Properties.Get org.kde.StatusNotifierItem IconName |
	grep -q "'com.retyc.desktop-" || fail "the icon of the notification area has no name"
pgrep -u "$(id -u)" WebKitWeb >/dev/null || fail "no web view"
timeout 60 retyc-desktop || fail "a second launch failed"
: >"$HOME/a file"
timeout 60 retyc-desktop --send "$HOME/a file" || fail "a launch with a file failed"
! gone || fail "the agent ended at a second launch"
# From a terminal inside a snap: another runtime directory, so another lock.
mkdir -m 700 "$run/snap"
XDG_RUNTIME_DIR=$run/snap timeout 60 retyc-desktop || fail "a launch with another runtime directory was not handed over"
! XDG_RUNTIME_DIR=$run/snap timeout 60 retyc-desktop --uninstall || fail "--uninstall did not refuse under a running agent"
[ "$(pgrep -c -x -u "$(id -u)" retyc-desktop)" = 1 ] || fail "not one agent"
! gone || fail "the agent ended at these launches"

# Root installs the package again, under the agent that runs.
: >"$run/running"
waits 120 test -e "$run/reinstalled" || fail "the package was not reinstalled"
! gone || fail "the agent ended at the upgrade"
waits 20 logged "the program was replaced" || fail "the agent did not see the upgrade"
timeout 60 retyc-desktop || fail "a launch after the upgrade failed"

kill -TERM "$agent"
waits 30 gone || fail "the agent did not end"
wait "$agent" || fail "the agent ended with an error"
logged "retyc-desktop stopped" || fail "the agent did not end cleanly"

# Root removes the package, under another agent: it ends by itself.
retyc-desktop >"$run/agent.out" 2>&1 &
agent=$!
sleep 10
! gone || fail "the second agent did not stay"
: >"$run/removable"
waits 120 test -e "$run/removed" || fail "the package was not removed"
waits 40 gone || fail "the agent did not end after the removal of its package"
wait "$agent" || fail "the agent ended with an error after the removal"
logged "the program was removed" || fail "the agent did not tell why it ended"
SESSION
chmod 644 "$tmp/session.sh"
runuser -u "$user" -- env -i HOME="$home" PATH=/usr/local/bin:/usr/bin:/bin LANG=C.UTF-8 \
	XDG_RUNTIME_DIR="$run" GDK_BACKEND=x11 WEBKIT_DISABLE_DMABUF_RENDERER=1 LIBGL_ALWAYS_SOFTWARE=1 \
	dbus-run-session -- xvfb-run -a sh "$tmp/session.sh" "$format" "$version" "$run" &
session=$!
while [ ! -e "$run/running" ] && kill -0 "$session" 2>/dev/null; do sleep 1; done
if [ -e "$run/running" ]; then
	reinstall
	: >"$run/reinstalled"
fi
while [ ! -e "$run/removable" ] && kill -0 "$session" 2>/dev/null; do sleep 1; done
if [ -e "$run/removable" ]; then
	step "removal, under a running agent"
	remove
	: >"$run/removed"
fi
wait "$session" || fail "the start check failed"
session=

step "what the removal leaves"
left=$(find /usr /etc -iname '*retyc*' 2>/dev/null || true)
[ -z "$left" ] || fail "left behind: $left"
[ -d "$home/.local/share/retyc-desktop" ] || fail "the data of the user is gone"
step "$package is good"
