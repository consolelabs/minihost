#!/bin/bash
# Mini Host reads the Mac when it starts in the background, without a window and without an icon in the Dock.
# Usage: test-mini-host-start.sh <MiniHostApp binary>
# It runs a copy with its own bundle id, its own home and a fake helper that writes down each call. The installed app is not touched.
set -euo pipefail
BINARY="${1:?needs the path of a MiniHostApp binary}"
TMP="$(cd "$(mktemp -d "${TMPDIR:-/tmp}/minihost-start.XXXXXX")" && pwd -P)"
APP="$TMP/StartCheck.app"
CALLS="$TMP/calls"
LSREGISTER=/System/Library/Frameworks/CoreServices.framework/Frameworks/LaunchServices.framework/Support/lsregister
app_pid() { pgrep -f "^$APP/Contents/MacOS/StartCheck" || true; }
cleanup() {
  local pid; pid="$(app_pid)"
  [ -z "$pid" ] || kill "$pid" 2>/dev/null || true
  "$LSREGISTER" -u "$APP" 2>/dev/null || true
  rm -rf "$TMP"
}
trap cleanup EXIT

mkdir -p "$APP/Contents/MacOS" "$APP/Contents/Helpers" "$TMP/home"
cp "$BINARY" "$TMP/StartCheck"
# Signed outside of the bundle, because a script as the helper cannot be a signed part of it.
codesign --force --sign - "$TMP/StartCheck" 2>/dev/null
mv "$TMP/StartCheck" "$APP/Contents/MacOS/StartCheck"
printf '#!/bin/bash\necho "minihost $*" >> "%s"\nexit 1\n' "$CALLS" > "$APP/Contents/Helpers/minihost-cli"
chmod 0755 "$APP/Contents/Helpers/minihost-cli"
cat > "$APP/Contents/Info.plist" <<'PLIST'
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
  <key>CFBundleIdentifier</key><string>com.example.minihost.startcheck</string>
  <key>CFBundleExecutable</key><string>StartCheck</string>
  <key>CFBundlePackageType</key><string>APPL</string>
  <key>LSUIElement</key><true/>
</dict></plist>
PLIST

# HOME alone does not move the home of a Mac app, CFFIXED_USER_HOME does.
open -g -n --env "HOME=$TMP/home" --env "CFFIXED_USER_HOME=$TMP/home" "$APP" --args --background
for _ in $(seq 15); do sleep 1; [ ! -s "$CALLS" ] || break; done
PID="$(app_pid)"
[ -n "$PID" ] || { echo "FAIL the app does not run"; exit 1; }
WINDOWS="$(osascript -l JavaScript -e "ObjC.import('CoreGraphics'); ObjC.deepUnwrap(ObjC.castRefToObject(\$.CGWindowListCopyWindowInfo(0, 0))).filter(w => w.kCGWindowOwnerPID == $PID && w.kCGWindowLayer == 0).length")"
echo "windows: $WINDOWS"
# "Foreground" is in the Dock, "UIElement" is not.
KIND="$(lsappinfo info "$PID" | sed -n 's/.* type="\([^"]*\)".*/\1/p')"
echo "kind: $KIND"
REAL="$(lsof -p "$PID" 2>/dev/null | grep -c "$HOME/.local/state" || true)"
echo "real state files open: $REAL"
echo "state in its own home: $(cd "$TMP/home" && find . -type f -path '*state*' | tr '\n' ' ')"
[ "$WINDOWS" = 0 ] || { echo "FAIL it opened $WINDOWS windows, so this proves nothing"; exit 1; }
[ "$KIND" = UIElement ] || { echo "FAIL a start in the background is in the Dock: $KIND"; exit 1; }
[ "$REAL" = 0 ] || { echo "FAIL it has $REAL real state files open"; exit 1; }
if [ -s "$CALLS" ]; then sed 's/^/call: /' "$CALLS"; echo "PASS it reads without a window"; else echo "FAIL no read in 15 s"; exit 1; fi
