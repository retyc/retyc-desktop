#!/bin/sh
# Generates the icons of the agent from the official Retyc icon, with
# Inkscape (SVG rendering) and ImageMagick 6 (convert). The results are
# committed; run `make icons` after changing the sources.
#
#   internal/ui/icons/app.ico          application icon, 16 to 256 px (installer, exe)
#   internal/ui/icons/app.png          application icon, 256 px (window, notifications)
#   internal/ui/icons/tray-<badge>.ico notification area icons, 16 to 64 px,
#                                      with a status dot (see TrayIcon in
#                                      internal/ui/view.go):
#       ok         blue icon, green dot  (drive mounted, all is well)
#       warn       blue icon, orange dot (passphrase, login or work in progress)
#       off        blue icon, red dot    (disconnected)
#       offline    grey icon, orange dot (network unreachable)
#       error      grey icon, red dot    (error)
#   internal/ui/frontend/logo.png      the logo shown in the window
#
# Sources: .media/Retyc_Icon_Blue.svg (brand-assets/Icon/SVG) and
# .media/Retyc_Logo_Blue.png (brand-assets/Logo/PNG).
set -eu

root=$(cd "$(dirname "$0")/.." && pwd)
icon="$root/.media/Retyc_Icon_Blue.svg"
logo="$root/.media/Retyc_Logo_Blue.png"
out="$root/internal/ui/icons"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

grey='#8C929C'
green='#2EB872'
orange='#F5A623'
red='#E5484D'

# render <svg> <size> <output>: the icon on a transparent background, its
# margins trimmed so the glyph fills the square.
render() {
	inkscape "$1" --export-type=png --export-filename="$tmp/raw.png" \
		--export-width=1024 --export-height=1024 >/dev/null 2>&1
	convert "$tmp/raw.png" -trim +repage -background none -gravity center \
		-resize "${2}x${2}" -extent "${2}x${2}" "PNG32:$3"
}

sed "s/#619af1/$grey/I" "$icon" >"$tmp/offline.svg"
render "$icon" 1024 "$tmp/app.png"
render "$tmp/offline.svg" 1024 "$tmp/grey.png"

# badge <icon> <colour> <output>: a dot at the bottom right of the icon, in a
# transparent ring that keeps it apart from the glyph.
badge() {
	convert "$1" \
		\( -size 1024x1024 xc:none -fill black -draw "circle 790,790 790,1010" \) \
		-compose DstOut -composite \
		\( -size 1024x1024 xc:none -fill "$2" -draw "circle 790,790 790,965" \) \
		-compose Over -composite "PNG32:$3"
}
badge "$tmp/app.png" "$green" "$tmp/tray-ok.png"
badge "$tmp/app.png" "$orange" "$tmp/tray-warn.png"
badge "$tmp/app.png" "$red" "$tmp/tray-off.png"
badge "$tmp/grey.png" "$orange" "$tmp/tray-offline.png"
badge "$tmp/grey.png" "$red" "$tmp/tray-error.png"

convert "$tmp/app.png" -filter Lanczos -define icon:auto-resize=256,128,64,48,40,32,24,20,16 "$out/app.ico"
convert "$tmp/app.png" -filter Lanczos -resize 256x256 -strip "PNG32:$out/app.png"
for name in tray-ok tray-warn tray-off tray-offline tray-error; do
	set --
	for size in 16 20 24 32 40 48 64; do
		convert "$tmp/$name.png" -filter Lanczos -resize "${size}x${size}" "PNG32:$tmp/$name-$size.png"
		set -- "$@" "$tmp/$name-$size.png"
	done
	convert "$@" "$out/$name.ico"
done
cp "$logo" "$root/internal/ui/frontend/logo.png"
