#!/bin/sh
# Generates the icons of the agent from the Retyc logo, with ImageMagick 6
# (convert). The results are committed; run `make icons` after changing the
# logo or the design below.
#
#   internal/ui/icons/app.ico          application icon, 16 to 256 px (installer, exe)
#   internal/ui/icons/app.png          application icon, 256 px (window, notifications)
#   internal/ui/icons/tray.ico         notification area icon, 16 to 64 px
#   internal/ui/icons/tray-offline.ico the same, greyed (state "Hors ligne")
#   internal/ui/frontend/logo.png      the logo shown in the window
#
# The icon is the "r" of the logo, white, on a rounded square of the brand blue.
set -eu

root=$(cd "$(dirname "$0")/.." && pwd)
logo="$root/.media/Retyc_Logo_Blue.png"
out="$root/internal/ui/icons"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

blue='#4F86E8'
grey='#8C929C'

# The "r": the first 488 columns of the logo, trimmed.
convert "$logo" -crop 488x879+0+0 +repage -trim +repage "$tmp/r.png"

# square <background> <glyph height %> <corner radius /1024> <output>
square() {
	convert -size 1024x1024 xc:none -fill "$1" -draw "roundrectangle 0,0 1023,1023 $3,$3" "$tmp/base.png"
	convert "$tmp/r.png" -strip -alpha extract -background white -alpha shape \
		-resize "x$((1024 * $2 / 100))" "$tmp/glyph.png"
	convert "$tmp/base.png" "$tmp/glyph.png" -gravity center -composite "$4"
}

square "$blue" 58 224 "$tmp/app.png"
square "$blue" 66 180 "$tmp/tray.png"
square "$grey" 66 180 "$tmp/tray-offline.png"

convert "$tmp/app.png" -filter Lanczos -define icon:auto-resize=256,128,64,48,40,32,24,20,16 "$out/app.ico"
convert "$tmp/app.png" -filter Lanczos -resize 256x256 -strip "$out/app.png"
for name in tray tray-offline; do
	set --
	for size in 16 20 24 32 40 48 64; do
		convert "$tmp/$name.png" -filter Lanczos -resize "${size}x${size}" "$tmp/$name-$size.png"
		set -- "$@" "$tmp/$name-$size.png"
	done
	convert "$@" "$out/$name.ico"
done
cp "$logo" "$root/internal/ui/frontend/logo.png"
