#!/bin/bash
# Test of dmg/make.sh, on a Mac: it makes a real disk image from a small stand-in app, opens it without a window and looks inside.
# How Finder draws it needs eyes, see docs/team/release.md.
# shellcheck disable=SC2015 # ok and bad always end well
set -uo pipefail
HERE="$(cd "$(dirname "$0")" && pwd -P)"
T="$(cd "$(mktemp -d "${TMPDIR:-/tmp}/test-dmg.XXXXXX")" && pwd -P)"
DISK="$T/look"
# Never delete through a disk that is still there.
trap 'hdiutil detach "$DISK" -force -quiet 2>/dev/null; rmdir "$DISK" 2>/dev/null; [ -d "$DISK" ] || rm -rf "$T"' EXIT
mkdir "$DISK" "$T/tmp"
export TMPDIR="$T/tmp"
PASS=0 FAIL=0
ok() { PASS=$((PASS + 1)); echo "  ok   $1"; }
bad() { FAIL=$((FAIL + 1)); echo "  FAIL $1: $2"; }
eq() { if [ "$2" = "$3" ]; then ok "$1"; else bad "$1" "got '$2', want '$3'"; fi; }

APP="$T/Mini Host.app"
mkdir -p "$APP/Contents/MacOS" "$APP/Contents/Resources"
printf '#!/bin/bash\n' >"$APP/Contents/MacOS/Mini Host"; chmod +x "$APP/Contents/MacOS/Mini Host"
cp "$HERE/../docs/design/AppIcon.icns" "$APP/Contents/Resources/"
plutil -create xml1 "$APP/Contents/Info.plist"
plutil -insert CFBundleIconFile -string AppIcon "$APP/Contents/Info.plist"
plutil -insert CFBundleIdentifier -string so.console.minihost.test "$APP/Contents/Info.plist"
plutil -insert CFBundleExecutable -string "Mini Host" "$APP/Contents/Info.plist"
codesign --force --sign - "$APP" 2>/dev/null

# look <folder>: what Finder reads there. It prints one line for each thing that is wrong.
look() {
  python3 -I - "$1" "$HOME" "$(hostname -s)" <<'PY'
import os, plistlib, struct, sys
disk, home, mac = sys.argv[1:]
store = open(disk + "/.DS_Store", "rb").read()
def record(name, code):
    at = store.find(struct.pack(">I", len(name)) + name.encode("utf-16-be") + code + b"blob")
    if at < 0:
        return b""
    at += 4 + 2 * len(name) + 8
    return store[at + 4:at + 4 + struct.unpack(">I", store[at:at + 4])[0]]
def want(what, got, wanted):
    if got != wanted:
        print(f"{what}: {got}, not {wanted}")
for name, place in (("Mini Host.app", (180, 180)), ("Applications", (460, 180))):
    want(name, struct.unpack(">II", record(name, b"Iloc")[:8].ljust(8, b"\0")), place)
window = plistlib.loads(record(".", b"bwsp"))
want("window", window["WindowBounds"].split("}, ")[1], "{640, 432}}")
want("toolbar and sidebar", window["ShowToolbar"] or window["ShowSidebar"], False)
view = plistlib.loads(record(".", b"icvp"))
want("icons", (view["iconSize"], view["arrangeBy"], view["backgroundType"]), (112.0, "none", 2))
picture = disk + "/.background/background.png"
if not os.path.isfile(picture):
    print("no picture")
else:
    # The number of the file in the alias: with another one Finder shows a white window.
    want("file of the picture", struct.unpack(">I", view["backgroundImageAlias"][114:118])[0], os.stat(picture).st_ino)
    want("picture", struct.unpack(">II", open(picture, "rb").read()[16:24]), (1280, 800))
flat = store.replace(b"\0", b"").lower()
for word in (home, mac, "/private/", "minihost-dmg"):
    if word.lower().encode() in flat:
        print("the layout names a place or a name of this Mac")
PY
}

MAKE="$HERE/dmg/make.sh"
"$MAKE" "$APP" "$T/one.dmg"; eq "it makes the image" "$?" 0
hdiutil attach "$T/one.dmg" -quiet -readonly -nobrowse -noautoopen -mountpoint "$DISK"
eq "the image holds the app and the link, and nothing else that one sees" "$(ls "$DISK")" $'Applications\nMini Host.app'
eq "the link goes to Applications" "$(readlink "$DISK/Applications")" /Applications
codesign --verify --strict "$DISK/Mini Host.app" 2>/dev/null && ok "the signature of the app is still good" || bad "the signature of the app is still good" "it is not"
cmp -s "$DISK/.VolumeIcon.icns" "$HERE/../docs/design/AppIcon.icns" && ok "the disk has the icon of the app" || bad "the disk has the icon of the app" "it does not"
eq "and says so" "$(xattr -px com.apple.FinderInfo "$DISK" | tr -d ' \n' | cut -c17-20)" 0400
eq "the window is as drawn" "$(look "$DISK" 2>&1)" ""

# The look must see what is wrong, or the line above says nothing.
mkdir "$T/copy" "$T/copy/.background"; cp "$DISK/.DS_Store" "$T/copy/"
eq "without the picture it is not" "$(look "$T/copy" 2>&1)" "no picture"
cp "$DISK/.background/background.png" "$T/copy/.background/"
[[ "$(look "$T/copy" 2>&1)" == "file of the picture: "* ]] && ok "nor with another file as the picture" || bad "nor with another file as the picture" "nothing was said"
hdiutil detach "$DISK" -quiet

# --- when it cannot go on ---
"$MAKE" "$T" "$T/no.dmg" 2>/dev/null; eq "a folder is not an app" "$?" 1
cp -R "$HERE/dmg" "$T/dmg"; rm "$T/dmg/background.png"
"$T/dmg/make.sh" "$APP" "$T/no.dmg" 2>/dev/null && bad "no picture stops it" "exit 0" || ok "no picture stops it"
cp "$HERE/dmg/background.png" "$T/dmg/"; echo 'raise SystemExit(1)' >"$T/dmg/layout.py"
"$T/dmg/make.sh" "$APP" "$T/no.dmg" 2>/dev/null && bad "no layout stops it" "exit 0" || ok "no layout stops it"
[ ! -e "$T/no.dmg" ] && ok "then there is no image" || bad "then there is no image" "there is"
eq "no disk stays open, and no folder" "$(mount | grep -c "$T")$(ls "$TMPDIR")" 0

echo "$PASS passed, $FAIL failed"
[ "$FAIL" -eq 0 ]
