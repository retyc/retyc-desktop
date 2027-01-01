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
#   internal/ui/icons/tray-<badge>.png the same for the macOS menu bar, 88 px
#   internal/ui/icons/app.icns         application icon of macOS, 32 to 1024 px
#   internal/ui/frontend/logo.png      the logo shown in the window
#   packaging/linux/icons/hicolor      application icon of Linux, PNG and SVG, and
#                                      those of the notification area (status)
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

# The menu bar of macOS: Wails stretches the image to the height of the bar, 22
# to 24 points, so the margin that other icons have there is in the image. 88 px
# is 4 or 2 (Retina) pixels for each one on screen.
for name in tray-ok tray-warn tray-off tray-offline tray-error; do
	convert "$tmp/$name.png" -filter Lanczos -resize 72x72 -background none -gravity center \
		-extent 88x88 -strip "PNG32:$out/$name.png"
done

# byte4 <n>: n as four bytes, big-endian.
byte4() {
	printf "\\$(printf %03o $(($1 >> 24 & 255)))\\$(printf %03o $(($1 >> 16 & 255)))"
	printf "\\$(printf %03o $(($1 >> 8 & 255)))\\$(printf %03o $(($1 & 255)))"
}

# An .icns is a header, then PNGs, each after its type and its length. The
# application icons of macOS leave a margin of a tenth. The 16 and 32 px entries
# for screens that are not Retina (icp4, icp5) are left out: macOS shows noise for
# a PNG there, and reduces the next size without them.
: >"$tmp/icns"
for entry in ic11:32 ic12:64 ic07:128 ic13:256 ic08:256 ic14:512 ic09:512 ic10:1024; do
	size=${entry#*:}
	convert "$tmp/app.png" -filter Lanczos -resize "$((size * 824 / 1024))x$((size * 824 / 1024))" \
		-background none -gravity center -extent "${size}x${size}" -strip "PNG32:$tmp/icon.png"
	{
		printf '%s' "${entry%:*}"
		byte4 $(($(wc -c <"$tmp/icon.png") + 8))
		cat "$tmp/icon.png"
	} >>"$tmp/icns"
done
{
	printf icns
	byte4 $(($(wc -c <"$tmp/icns") + 8))
	cat "$tmp/icns"
} >"$out/app.icns"

# The icon theme of Linux.
hicolor="$root/packaging/linux/icons/hicolor"
for size in 16 22 24 32 48 64 128 256 512; do
	mkdir -p "$hicolor/${size}x${size}/apps"
	convert "$tmp/app.png" -filter Lanczos -resize "${size}x${size}" -strip \
		"PNG32:$hicolor/${size}x${size}/apps/com.retyc.desktop.png"
done
# The indicators of Ayatana (MATE, Xfce) take their icons from the theme. A
# twelfth is left around, as in the other ones.
for name in ok warn off offline error; do
	for size in 16 22 24 32 48; do
		mkdir -p "$hicolor/${size}x${size}/status"
		convert "$tmp/tray-$name.png" -filter Lanczos -resize "$((size * 11 / 12))x$((size * 11 / 12))" \
			-background none -gravity center -extent "${size}x${size}" -strip \
			"PNG32:$hicolor/${size}x${size}/status/com.retyc.desktop-$name.png"
	done
done
mkdir -p "$hicolor/scalable/apps"
cp "$icon" "$hicolor/scalable/apps/com.retyc.desktop.svg"

cp "$logo" "$root/internal/ui/frontend/logo.png"
