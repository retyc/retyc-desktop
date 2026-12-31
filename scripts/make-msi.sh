#!/bin/sh
# make-msi.sh VERSION ARCH EXE OUT: builds the Windows installer of EXE. ARCH is
# the one of Go; only amd64 gives an installer (wixl has no arm64, and Windows
# on ARM runs it too), another one does nothing. Needs wixl (Debian and Ubuntu:
# apt install wixl).
set -eu

version=$1 arch=$2 exe=$3 out=$4
[ "$arch" = amd64 ] || exit 0
cd "$(dirname "$0")/.."

# An MSI holds three numbers only: 1.2.3-rc1 is 1.2.3 there, and a build
# without a version (a commit) is 0.0.0.
number=$(printf '%s' "$version" | grep -oE '^[0-9]+\.[0-9]+\.[0-9]+' || echo 0.0.0)

exec wixl --arch x64 \
	-D MsiVersion="$number" -D FullVersion="$version" -D Exe="$exe" -D Icon=internal/ui/icons/app.ico \
	-o "$out" packaging/windows/retyc-desktop.wxs
