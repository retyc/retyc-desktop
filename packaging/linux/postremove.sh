#!/bin/sh
# Removes what postinstall.sh added, at a removal only: "remove" or "purge" for
# dpkg, 0 for rpm, which gives 1 at an upgrade. Home directories are never
# touched.
set -e

profile=/etc/apparmor.d/retyc-desktop
case ${1:-} in
remove | purge | 0)
	if [ -e "$profile" ]; then
		if [ -d /sys/kernel/security/apparmor ] && command -v apparmor_parser >/dev/null; then
			apparmor_parser -R "$profile" || true
		fi
		rm -f "$profile"
	fi
	;;
esac
