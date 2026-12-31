#!/bin/sh
# make-macos-app.sh VERSION ARCH OUT: builds the macOS application OUT (a .app)
# for ARCH, the one of Go (amd64 or arm64), or universal for both, which needs
# lipo (a Mac). It runs on Linux too: there is no cgo. On a Mac, codesign signs
# it with MACOS_SIGN_IDENTITY, a Developer ID, or ad hoc without it; elsewhere it
# stays unsigned, and the Mac that runs it must do so:
#
#   codesign --force --sign - Retyc.app
set -eu

version=$1 arch=$2 out=$3
case $arch in amd64 | arm64) archs=$arch ;; universal) archs="amd64 arm64" ;; *) echo "make-macos-app.sh: unknown architecture $arch" >&2; exit 1 ;; esac
case $out in *.app) ;; *) echo "make-macos-app.sh: $out is not a .app" >&2; exit 1 ;; esac
root=$(cd "$(dirname "$0")/.." && pwd)

# A bundle holds three numbers only: 1.2.3-rc1 is 1.2.3 there, and a build
# without a version (a commit) is 0.0.0.
number=$(printf '%s' "$version" | grep -oE '^[0-9]+\.[0-9]+\.[0-9]+' || echo 0.0.0)

rm -rf "$out"
mkdir -p "$out/Contents/MacOS" "$out/Contents/Resources"
contents=$(cd "$out/Contents" && pwd)

binary=$contents/MacOS/retyc-desktop
for a in $archs; do
	(cd "$root" && CGO_ENABLED=0 GOOS=darwin GOARCH="$a" go build -tags production,purego -trimpath \
		-ldflags "-s -w -X github.com/retyc/retyc-desktop/internal/buildinfo.Version=$version" \
		-o "$binary-$a" .)
done
if [ "$arch" = universal ]; then
	lipo -create -output "$binary" "$binary-amd64" "$binary-arm64"
	rm "$binary-amd64" "$binary-arm64"
else
	mv "$binary-$arch" "$binary"
fi
sed "s/@VERSION@/$number/" "$root/packaging/macos/Info.plist" >"$contents/Info.plist"
printf 'APPL????' >"$contents/PkgInfo"
cp "$root/internal/ui/icons/app.icns" "$contents/Resources/Retyc.icns"
# The texts of Info.plist, in each language.
cp -R "$root/packaging/macos/en.lproj" "$root/packaging/macos/fr.lproj" "$contents/Resources/"

if command -v codesign >/dev/null; then
	# Notarization wants the hardened runtime and, with a Developer ID, a
	# timestamp from Apple.
	if [ -n "${MACOS_SIGN_IDENTITY:-}" ]; then
		codesign --force --options runtime --timestamp --sign "$MACOS_SIGN_IDENTITY" "$out"
	else
		codesign --force --options runtime --sign - "$out"
	fi
fi
