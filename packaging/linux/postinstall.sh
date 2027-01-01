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

# At the first installation only: "configure" without a former version (deb), or
# 1 (rpm). Nautilus and Caja load their extensions when they start, and Caja runs
# as long as the session: nothing here may stop it.
if [ "${1-}" = 1 ] || { [ "${1-}" = configure ] && [ -z "${2-}" ]; }; then
	echo 'Retyc: to see "Send with Retyc" in the file manager, log in again, or quit it ("caja -q", "nautilus -q").'
fi
