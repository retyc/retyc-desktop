#!/bin/sh
# The icon cache and the desktop database are the job of the triggers of the
# distribution. Only the AppArmor profile is not: an older AppArmor cannot read
# it, so it is not a file of the package in /etc/apparmor.d.
set -e

profile=/etc/apparmor.d/retyc-desktop
if [ -e /etc/apparmor.d/abi/4.0 ]; then
	cp /usr/share/retyc-desktop/apparmor "$profile"
	# Not in a chroot or a container: the profile is then loaded at the next start.
	if [ -d /sys/kernel/security/apparmor ] && command -v apparmor_parser >/dev/null; then
		apparmor_parser -r -T -W "$profile" || true
	fi
fi

# start_agent starts the agent in the session of the user who installs, as
# sudo or pkexec tells it, when that session has a screen. The delay lets the
# triggers end: the icons are in their cache then.
start_agent() {
	uid=${SUDO_UID:-${PKEXEC_UID:-}}
	case $uid in
	'' | 0 | *[!0-9]*) return 1 ;;
	esac
	[ -S "/run/user/$uid/bus" ] && command -v systemd-run >/dev/null || return 1
	user=$(id -nu "$uid") || return 1
	as_user() {
		timeout 10 runuser -u "$user" -- env "XDG_RUNTIME_DIR=/run/user/$uid" \
			"DBUS_SESSION_BUS_ADDRESS=unix:path=/run/user/$uid/bus" "$@" </dev/null 2>/dev/null
	}
	as_user systemctl --user show-environment | grep -qE '^(WAYLAND_)?DISPLAY=.' || return 1
	as_user systemd-run --user --quiet --collect --on-active=3 --timer-property=AccuracySec=1s \
		/usr/bin/retyc-desktop >/dev/null
}

# At an installation, not at an upgrade: see preinstall.sh for dpkg; rpm gives 1.
# Nautilus and Caja load their extensions when they start, and Caja runs as long
# as the session: nothing here may stop it.
fresh=/run/retyc-desktop.install
if [ "${1-}" = 1 ] || { [ "${1-}" = configure ] && [ -e "$fresh" ]; }; then
	rm -f "$fresh"
	echo 'Retyc: to see "Send with Retyc" in the file manager, log in again, or quit it ("caja -q", "nautilus -q").'
	if start_agent; then
		echo 'Retyc: starting in your session.'
	else
		echo 'Retyc: start it from the menu of the applications.'
	fi
fi
