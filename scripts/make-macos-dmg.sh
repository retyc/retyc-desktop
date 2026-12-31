#!/bin/sh
# make-macos-dmg.sh APP OUT: puts the application APP in the disk image OUT, next
# to a link to /Applications. It runs on a Mac.
#
# With MACOS_SIGN_IDENTITY the image is signed; with MACOS_NOTARY_KEY too (the
# path of an App Store Connect API key), MACOS_NOTARY_KEY_ID and
# MACOS_NOTARY_ISSUER, Apple notarizes it and the ticket is stapled to it.
# Without them, Gatekeeper stops the application once downloaded: the user must
# allow it in the System Settings.
set -eu

app=$1 out=$2
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
ditto "$app" "$tmp/Retyc.app"
ln -s /Applications "$tmp/Applications"

rm -f "$out"
# hdiutil fails at times with "Resource busy" while the system indexes the volume.
for try in 1 2 3; do
	hdiutil create -quiet -volname Retyc -srcfolder "$tmp" -fs HFS+ -format UDZO -ov "$out" && break
	[ "$try" -lt 3 ] || exit 1
	sleep 5
done

if [ -z "${MACOS_SIGN_IDENTITY:-}" ]; then
	echo "make-macos-dmg.sh: no Developer ID, $out is not signed" >&2
	exit 0
fi
codesign --force --timestamp --sign "$MACOS_SIGN_IDENTITY" "$out"
if [ -z "${MACOS_NOTARY_KEY:-}" ]; then
	echo "make-macos-dmg.sh: no notary key, $out is not notarized" >&2
	exit 0
fi
# notarytool exits with 0 for a refused image too: stapler then fails.
xcrun notarytool submit "$out" --key "$MACOS_NOTARY_KEY" --key-id "$MACOS_NOTARY_KEY_ID" \
	--issuer "$MACOS_NOTARY_ISSUER" --wait --timeout 30m
xcrun stapler staple "$out"
