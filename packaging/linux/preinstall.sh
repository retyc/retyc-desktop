#!/bin/sh
# Tells postinstall.sh that dpkg installs the package and does not upgrade it:
# after a removal without a purge, "configure" has the former version in both
# cases. rpm gives it a number.
set -e

if [ "${1-}" = install ]; then
	: >/run/retyc-desktop.install
fi
