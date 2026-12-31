#!/bin/sh
# check-macos-dmg.sh DMG VERSION [ARCHS]: checks the disk image of a release on a
# Mac: its content, its signature, its version, and that the application starts
# and ends cleanly. The agent must not run already, and its data directory must
# not exist: this is for a machine of the CI, or a test one.
set -eu

dmg=$1 version=$2 archs=${3:-}
data="$HOME/Library/Application Support/Retyc"
login="$HOME/Library/LaunchAgents/com.retyc.desktop.login.plist" # the agent writes it
fail() { echo "check-macos-dmg.sh: $*" >&2; exit 1; }
[ ! -e "$data" ] || fail "$data exists"
[ ! -e "$login" ] || fail "$login exists"
! pgrep -x retyc-desktop >/dev/null || fail "the agent runs already"

tmp=$(mktemp -d)
mounted=
cleanup() {
	pkill -x retyc-desktop || true
	[ -z "$mounted" ] || hdiutil detach -quiet "$tmp/volume" || true
	rm -rf "$tmp" "$login"
}
trap cleanup EXIT
mkdir "$tmp/volume"
hdiutil attach -quiet -nobrowse -readonly -mountpoint "$tmp/volume" "$dmg"
mounted=1
[ "$(readlink "$tmp/volume/Applications")" = /Applications ] || fail "no link to /Applications"
# As the user does: the application is copied, then runs from there.
ditto "$tmp/volume/Retyc.app" "$tmp/Retyc.app"
app=$tmp/Retyc.app

plutil -lint -s "$app/Contents/Info.plist"
for language in en fr; do
	for table in InfoPlist ServicesMenu; do
		plutil -lint -s "$app/Contents/Resources/$language.lproj/$table.strings"
	done
done
codesign --verify --strict --verbose=2 "$app"
if [ -n "$archs" ]; then
	[ "$(lipo -archs "$app/Contents/MacOS/retyc-desktop")" = "$archs" ] || fail "not built for $archs"
fi
got=$("$app/Contents/MacOS/retyc-desktop" --version)
[ "$got" = "$version" ] || fail "version $got, want $version"
if [ -n "${MACOS_NOTARIZED:-}" ]; then
	xcrun stapler validate "$dmg"
	spctl --assess --type execute --verbose=2 "$app"
fi

# waits SECONDS COMMAND...: until COMMAND succeeds.
waits() {
	left=$(($1 * 2)); shift
	until "$@"; do
		left=$((left - 1))
		[ "$left" -gt 0 ] || return 1
		sleep 0.5
	done
}
logged() { grep -qs "$1" "$data"/logs/*; }
gone() { ! pgrep -x retyc-desktop >/dev/null; }

open "$app"
waits 60 logged "retyc-desktop $version starting" || fail "the agent did not start"
sleep 5
! gone || fail "the agent did not stay"
pkill -TERM -x retyc-desktop
waits 30 gone || fail "the agent did not end"
logged "retyc-desktop stopped" || fail "the agent did not end cleanly"
plutil -lint -s "$login" || fail "the start with the session is not set"
rm -rf "$data"
echo "check-macos-dmg.sh: $dmg is good"
