#!/bin/bash
# make.sh APP OUT.dmg: packs the app into a disk image with a window of its own. release.sh calls it, and signs the image after it.
# Finder is never asked to do anything, so no permission question comes up. From leech, see THIRD_PARTY_NOTICES.md.
set -euo pipefail

[ $# -eq 2 ] || { echo "usage: $0 APP OUT.dmg" >&2; exit 2; }
APP="${1%/}" OUT="$2" NAME="$(basename "$1")"
[ -f "$APP/Contents/Info.plist" ] || { echo "dmg: $APP is not an app" >&2; exit 1; }
HERE="$(cd "$(dirname "$0")" && pwd -P)"
T="$(mktemp -d "${TMPDIR:-/tmp}/minihost-dmg.XXXXXX")"
DISK="$T/disk" ATTACHED=""

# Spotlight can hold a new disk for a moment.
eject() {
  local pause
  for pause in 1 1 2 3; do
    ! hdiutil detach "$DISK" -quiet 2>/dev/null || { ATTACHED=""; return 0; }
    sleep "$pause"
  done
  hdiutil detach "$DISK" -force -quiet && ATTACHED=""
}
clean() {
  local code=$?
  trap - EXIT
  [ -z "$ATTACHED" ] || eject || echo "dmg: could not eject $DISK" >&2
  [ -n "$ATTACHED" ] || rm -rf "$T" # never delete through a disk that is still there
  exit "$code"
}
trap clean EXIT
trap 'exit 1' HUP INT TERM

mkdir "$DISK"
hdiutil create -quiet -size "$(($(du -sk "$APP" | cut -f1) + 12288))k" -fs HFS+ -volname "Mini Host" "$T/raw.dmg"
hdiutil attach "$T/raw.dmg" -quiet -readwrite -nobrowse -noautoopen -mountpoint "$DISK"
ATTACHED=yes

ditto "$APP" "$DISK/$NAME"
ln -s /Applications "$DISK/Applications"
mkdir "$DISK/.background"
cp "$HERE/background.png" "$DISK/.background/"
ICON="$(plutil -extract CFBundleIconFile raw -o - "$APP/Contents/Info.plist")"
cp "$APP/Contents/Resources/${ICON%.icns}.icns" "$DISK/.VolumeIcon.icns"
python3 -I "$HERE/layout.py" "$DISK" "$NAME"
chflags hidden "$DISK/.background" "$DISK/.VolumeIcon.icns" "$DISK/.DS_Store"
# The bit that says this disk has an icon of its own.
xattr -wx com.apple.FinderInfo 0000000000000000040000000000000000000000000000000000000000000000 "$DISK"
rm -rf "$DISK/.fseventsd" "$DISK/.Trashes" "$DISK/.Spotlight-V100"

eject
hdiutil convert "$T/raw.dmg" -quiet -format ULMO -o "$T/done.dmg"
hdiutil verify -quiet "$T/done.dmg"
mv -f "$T/done.dmg" "$OUT"
