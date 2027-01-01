#!/bin/bash
# Build and sign Mini Host.app into a temp directory while preserving Contents/MacOS/minihost
# and bundling the minihost CLI binary at Contents/Helpers/minihost-cli.
set -euo pipefail

PKG_DIR="$(cd "$(dirname "$0")/.." && pwd)"
. "$(dirname "$0")/host-file.sh"
OUT=""
LIVE="/Applications/Mini Host.app"
INSTALLED="$LIVE/Contents/MacOS/minihost"
STARTER=""
NEW_STARTER=0
STARTER_TMP=""
MAKING="" # the app grows in a folder of its own in --out, and gets its place there when every check is green
ICON="$PKG_DIR/docs/design/AppIcon.icns"
IDENTITY=""
BINARY=""
CLI_BINARY=""
CLI_TMP=""
# The one place for the app id. The helper and the starter get it with .cli and .starter; install.sh reads it from the build.
BUNDLE_ID="so.console.minihost"
OLD_BUNDLE_ID="${MINIHOST_OLD_BUNDLE_ID:-}" # its settings are copied at the first start
TEAM="${MINIHOST_TEAM:-}"
BUILT_IN_CONFIG="${MINIHOST_BUILT_IN_CONFIG:-}" # the last place where the CLI looks for its settings, seen from the home folder
PUBLIC_SOURCE=0 # 1: About links to the repo of the product
RELEASE=0 # 1: for other people, see release.sh. No fact of this Mac goes in, and Apple's clock stamps each signature
VERSION="$(cat "$PKG_DIR/../VERSION")" # the one place for the version, the CLI reads it too
BUILD="$(date -u +%Y%m%d.%H%M%S)" # grows with each build, so macOS and Homebrew see which app is newer
MAX_SIZE=17789000 # bytes of all files of the app together. Calculated from a build without a real signature, 17,709,870: 121 KB more, because Settings has a search, a way back, this Mac and About, the sidebar folds to icons, and each page has one row of tabs. 53 KB of it are for a real signature, and 26 KB stay free for a small repair. Before it 17,668,000, calculated from two builds without a real signature, 16,870,743 and 17,588,446: 395 KB more for the window (the pages Apps and Nearby devices, a page for each machine, Settings, Add Machine and the panel) and 321 KB more for the helper (`apps` and `add`), and 26 KB stay free for a small repair when a real signature adds its 53 KB. Before it 16,950,000, calculated from the build before it, 16,886,028: 38 KB because the window has a Dock icon and menus (21 KB), each page follows light and dark (17 KB) and a click on Reports is timed (1 KB), and 26 KB stay free for a small repair. Before it 16,886,028 on 28 December, measured with a real signature, because the window can clean up: 220 KB for the sheet, its words and the setting, and 23 KB stay free for a small repair. Before it 16,665,724 on 28 December, measured with a real signature, because the helper can clean up: 101 KB for the list, its checks and the removal, and 16 KB for the look at git. Before it 16,548,748 on 28 December, measured with a real signature, because Setup shows what fills the disk. Calculated from the build before it, 16,340,452: 134 KB for the reader and 120 KB for the window, less 46 KB of a smaller icon. The goal is 14000000. Lower it when the app gets smaller, and raise it only in the change that needs it, with the reason

cleanup() {
  if [ -n "$CLI_TMP" ] && [ -e "$CLI_TMP" ]; then
    rm -f "$CLI_TMP"
  fi
  if [ -n "$STARTER_TMP" ]; then rm -f "$STARTER_TMP"; fi
  if [ -n "$MAKING" ]; then rm -rf "$MAKING"; fi
}
trap cleanup EXIT

while [ $# -gt 0 ]; do
  case "$1" in
    --out) OUT="${2:?--out needs a directory}"; shift 2 ;;
    --starter) STARTER="${2:?--starter needs a path}"; shift 2 ;;
    --new-starter) NEW_STARTER=1; shift ;;
    --icon) ICON="${2:?--icon needs a path}"; shift 2 ;;
    --identity) IDENTITY="${2:?--identity needs a value}"; shift 2 ;;
    --binary) BINARY="${2:?--binary needs a path}"; shift 2 ;;
    --cli-binary) CLI_BINARY="${2:?--cli-binary needs a path}"; shift 2 ;;
    --bundle-id) BUNDLE_ID="${2:?--bundle-id needs an id}"; shift 2 ;;
    --old-bundle-id) OLD_BUNDLE_ID="${2:?--old-bundle-id needs an id}"; shift 2 ;;
    --team) TEAM="${2:?--team needs a team id}"; shift 2 ;;
    --config-path) BUILT_IN_CONFIG="${2:?--config-path needs a path}"; shift 2 ;;
    --public-source) PUBLIC_SOURCE=1; shift ;;
    --release) RELEASE=1; shift ;;
    --max-size) MAX_SIZE="${2:?--max-size needs a number of bytes}"; shift 2 ;;
    -h|--help) echo "usage: build.sh [--out DIR] [--bundle-id ID] [--old-bundle-id ID] [--team ID] [--starter PATH | --new-starter] [--icon PATH] [--identity ID] [--binary PATH] [--cli-binary PATH] [--config-path PATH] [--public-source] [--release] [--max-size BYTES]"; exit 0 ;;
    *) echo "build.sh: unknown flag: $1" >&2; exit 2 ;;
  esac
done

case "$BUILT_IN_CONFIG" in
  /* | .. | ../* | */.. | */../* | *[!A-Za-z0-9._/-]*) echo "build.sh: --config-path is a plain path seen from the home folder: $BUILT_IN_CONFIG" >&2; exit 2 ;;
esac

[[ "$VERSION" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || { echo "build.sh: VERSION wants three numbers, such as 1.0.0: $VERSION" >&2; exit 1; }
if [ "$RELEASE" -eq 1 ]; then
  if [ -e "$HOST_FILE" ] || [ -n "$BUILT_IN_CONFIG$OLD_BUNDLE_ID" ]; then echo "build.sh: --release takes no fact of this Mac: no host file, no --config-path, no --old-bundle-id" >&2; exit 2; fi
  if [ "$IDENTITY" = "-" ] || [ "$BUNDLE_ID" != "so.console.minihost" ]; then echo "build.sh: --release needs a Developer ID and the app id so.console.minihost: an update with another id loses the login item and the permissions" >&2; exit 2; fi
  if [ -z "$STARTER" ] && [ "$NEW_STARTER" -eq 0 ]; then echo "build.sh: --release needs --starter or --new-starter, never the one that is installed here" >&2; exit 2; fi
fi

case "$MAX_SIZE" in '' | 0* | *[!0-9]*) echo "build.sh: --max-size is a number of bytes, without a zero in front: $MAX_SIZE" >&2; exit 2 ;; esac

# The build deletes "Mini Host.app" in --out first, so that is never the folder of the installed app, nor one in the app.
# -ef compares the folders themselves: a link, "..", or other capitals do not hide one.
safe_out() {
  local dir="$1"
  if [ "$dir" -ef "${LIVE%/*}" ] || [ "$dir/Mini Host.app" -ef "$LIVE" ]; then return 1; fi
  while [ ! -d "$dir" ]; do # not there yet: look at the folder it will be made in
    [ "$(basename -- "$dir")" != ".." ] || return 1
    dir="$(dirname -- "$dir")"
  done
  dir="$(CDPATH='' cd -P -- "$dir" && pwd)" || return 1
  while [ "$dir" != / ]; do
    [ ! "$dir" -ef "$LIVE" ] || return 1
    dir="$(dirname -- "$dir")"
  done
}
[ -z "$OUT" ] || safe_out "$OUT" || { echo "build.sh: --out is the folder of the installed app, or in it, or has .. after a folder that is not there: $OUT" >&2; exit 2; }

HAS_INSTALLED=0
has_starter "$LIVE" || HAS_INSTALLED=$? # 0 yes, 1 no, 2 nobody can tell
# The permissions of the jobs hang on the bytes of the starter, so an installed one is taken as it is.
# A new one is built only when there is none, or when --new-starter asks for it.
if [ -n "$STARTER" ]; then
  [ "$NEW_STARTER" -eq 0 ] || { echo "build.sh: --starter and --new-starter do not go together" >&2; exit 2; }
  FROM="given, $STARTER"
elif [ "$NEW_STARTER" -eq 0 ] && [ "$HAS_INSTALLED" -eq 0 ]; then
  STARTER="$INSTALLED"
  FROM="installed, $STARTER"
else
  [ "$NEW_STARTER" -eq 1 ] || [ "$HAS_INSTALLED" -eq 1 ] || { echo "build.sh: cannot see if the installed app has a starter: $LIVE. Give --starter or --new-starter" >&2; exit 1; }
  STARTER_TMP="$(mktemp "${TMPDIR:-/tmp}/minihost-starter.XXXXXX")"
  cc -arch arm64 -mmacosx-version-min=14.0 -Os -Wall -Wextra -Werror "$PKG_DIR/starter/main.c" -o "$STARTER_TMP"
  STARTER="$STARTER_TMP"
  FROM="new, built from $PKG_DIR/starter/main.c"
fi
[ -f "$STARTER" ] || { echo "build.sh: starter missing: $STARTER" >&2; exit 1; }
grep -q Mach-O <<<"$(file "$STARTER")" || { echo "build.sh: starter is not Mach-O: $STARTER" >&2; exit 1; }
[ -f "$ICON" ] || { echo "build.sh: icon missing: $ICON" >&2; exit 1; }
STARTER_SRC_SHA="$(shasum -a 256 "$STARTER" | awk '{print $1}')"
echo "build.sh: starter: $FROM" >&2

# The team picks the certificate and tells whether the starter keeps its bytes. Only an ad-hoc build goes without.
[ "$IDENTITY" = "-" ] || is_team "$TEAM" || { echo "build.sh: needs --team with a team id (10 letters and digits), or --identity - for an ad-hoc build" >&2; exit 1; }
if [ -z "$IDENTITY" ]; then
  IDENTITY="$(security find-identity -v -p codesigning | awk -v team="($TEAM)" '/Developer ID Application: / && index($0, team) {print $2; exit}')"
  [ -n "$IDENTITY" ] || { echo "build.sh: no Developer ID of team $TEAM in the login keychain" >&2; exit 1; }
fi

if [ -z "$OUT" ]; then
  OUT="$(mktemp -d "${TMPDIR:-/tmp}/minihost-build.XXXXXX")" # mktemp-trap-ok: output dir returned to caller
fi
mkdir -p "$OUT"

if [ -z "$BINARY" ]; then
  # Same flags on both calls, so --show-bin-path names the directory just built.
  # SHIPPED leaves out the made-up homes and the tool that draws them. Tests and that tool use a build without it.
  SWIFT_SIZE_FLAGS=(-Xswiftc -Osize -Xswiftc -DSHIPPED -Xlinker -dead_strip)
  # macOS draws the controls and the title bar by the SDK that is named in the program, and SwiftPM names the oldest macOS there. Then every
  # button and switch looks like the ones of macOS 14. The oldest macOS that can open the app stays 14.
  SDK_VERSION="$(xcrun --sdk macosx --show-sdk-version)"
  [ -n "$SDK_VERSION" ] || { echo "build.sh: xcrun names no macOS SDK" >&2; exit 1; }
  for word in -platform_version macos 14.0 "$SDK_VERSION"; do SWIFT_SIZE_FLAGS+=(-Xlinker "$word"); done
  taskpolicy -d utility -c utility nice -n 10 swift build -c release --package-path "$PKG_DIR" --product MiniHostApp "${SWIFT_SIZE_FLAGS[@]}" >&2
  BIN_DIR="$(swift build -c release --package-path "$PKG_DIR" "${SWIFT_SIZE_FLAGS[@]}" --show-bin-path)"
  BINARY="$BIN_DIR/MiniHostApp"
  MARKS="$(xcrun vtool -show-build "$BINARY" | awk '$1 == "minos" || $1 == "sdk" {printf "%s %s ", $1, $2}')"
  [ "$MARKS" = "minos 14.0 sdk $SDK_VERSION " ] || { echo "build.sh: the program names \"$MARKS\" and not macOS 14.0 with SDK $SDK_VERSION, so macOS would draw it in an old look" >&2; exit 1; }
fi
[ -x "$BINARY" ] || { echo "build.sh: UI binary not executable: $BINARY" >&2; exit 1; }

if [ -z "$CLI_BINARY" ]; then
  [ -n "$BUILT_IN_CONFIG" ] || echo "build.sh: WARNING: no --config-path, so this CLI looks for its settings in ~/.config/minihost/minihost.toml last" >&2
  CLI_TMP="$(mktemp "${TMPDIR:-/tmp}/minihost-cli.XXXXXX")"
  # Without inlining our own code and the network code are 1 MB smaller, and no command got slower. The rest of Go keeps it: JSON and
  # patterns are most of the work, and they took a third more time. No server at home or on the way needs HTTP/2.
  GO_SIZE_FLAGS=(-tags nethttpomithttp2)
  for part in "github.com/consolelabs/minihost/..." "crypto/..." "net/..." "vendor/..." math/big; do GO_SIZE_FLAGS+=(-gcflags "$part=-l"); done
  taskpolicy -d utility -c utility nice -n 10 go build -C "$PKG_DIR/.." -trimpath "${GO_SIZE_FLAGS[@]}" -ldflags "-s -w -X github.com/consolelabs/minihost/internal/config.builtInPath=$BUILT_IN_CONFIG" -o "$CLI_TMP" ./cmd/minihost >&2
  CLI_BINARY="$CLI_TMP"
fi
[ -x "$CLI_BINARY" ] || { echo "build.sh: CLI binary not executable: $CLI_BINARY" >&2; exit 1; }
grep -q Mach-O <<<"$(file "$CLI_BINARY")" || { echo "build.sh: CLI binary is not Mach-O: $CLI_BINARY" >&2; exit 1; }

APP="$OUT/Mini Host.app"
safe_out "$OUT" || { echo "build.sh: --out became the folder of the installed app during the build: $OUT" >&2; exit 2; }
rm -rf "$APP"
DONE="$APP"
MAKING="$(mktemp -d "$OUT/.making.XXXXXX")"
APP="$MAKING/Mini Host.app"
mkdir -p "$APP/Contents/MacOS" "$APP/Contents/Helpers" "$APP/Contents/Resources"
install -m 0755 "$BINARY" "$APP/Contents/MacOS/Mini Host"
# Drop all symbols from the UI binary only, before signing: 0.45 MB. A crash report then has addresses, and $BINARY still has the names.
# The starter is never stripped: macOS permissions hang on its hash.
strip "$APP/Contents/MacOS/Mini Host"
install -m 0755 "$CLI_BINARY" "$APP/Contents/Helpers/minihost-cli"
cp -p "$STARTER" "$APP/Contents/MacOS/minihost"
chmod 0755 "$APP/Contents/MacOS/minihost"
cp -p "$ICON" "$APP/Contents/Resources/AppIcon.icns"
mkdir "$APP/Contents/Resources/signs"
cp -p "$PKG_DIR"/docs/design/signs/{signs.json,*.png,*.svg,*.txt} "$APP/Contents/Resources/signs/"
cp -p "$PKG_DIR"/../{LICENSE,NOTICE,THIRD_PARTY_NOTICES.md} "$APP/Contents/Resources/"

cat > "$APP/Contents/Info.plist" <<'PLIST'
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>CFBundleName</key><string>Mini Host</string>
  <key>CFBundleDisplayName</key><string>Mini Host</string>
  <key>CFBundleExecutable</key><string>Mini Host</string>
  <key>CFBundleIconFile</key><string>AppIcon</string>
  <key>CFBundlePackageType</key><string>APPL</string>
  <key>LSUIElement</key><true/>
  <key>LSMinimumSystemVersion</key><string>14.0</string>
  <key>NSHighResolutionCapable</key><true/>
  <key>CFBundleDocumentTypes</key>
  <array><dict>
    <key>CFBundleTypeName</key><string>File from another Mac</string>
    <key>CFBundleTypeRole</key><string>Viewer</string>
    <key>LSHandlerRank</key><string>Owner</string>
    <key>CFBundleTypeExtensions</key><array><string>minihost</string></array>
  </dict></array>
  <key>NSLocalNetworkUsageDescription</key><string>Mini Host looks for the devices on your home network. It changes nothing.</string>
</dict>
</plist>
PLIST
plutil -insert CFBundleShortVersionString -string "$VERSION" "$APP/Contents/Info.plist"
plutil -insert CFBundleVersion -string "$BUILD" "$APP/Contents/Info.plist"
plutil -insert CFBundleIdentifier -string "$BUNDLE_ID" "$APP/Contents/Info.plist"
[ -z "$OLD_BUNDLE_ID" ] || [ "$BUNDLE_ID" = "$OLD_BUNDLE_ID" ] || plutil -insert MHOldAppID -string "$OLD_BUNDLE_ID" "$APP/Contents/Info.plist"
[ "$PUBLIC_SOURCE" = 0 ] || plutil -insert MHPublicSource -bool true "$APP/Contents/Info.plist"

sign_args=(--force --sign "$IDENTITY")
if [ "$IDENTITY" != "-" ]; then
  sign_args+=(--options runtime "$([ "$RELEASE" -eq 1 ] && echo --timestamp || echo --timestamp=none)")
fi

# Inside-out signing: helper CLI first, starter preserved byte-for-byte when already standalone-valid, outer app last.
codesign "${sign_args[@]}" --identifier "$BUNDLE_ID.cli" "$APP/Contents/Helpers/minihost-cli" >&2

starter_was_standalone=0
if codesign --verify --strict "$APP/Contents/MacOS/minihost" >/dev/null 2>&1; then
  cs_info="$(codesign -dv "$APP/Contents/MacOS/minihost" 2>&1 || true)"
  if [[ "$cs_info" == *"Identifier=$BUNDLE_ID.starter"* ]] \
    && [[ "$cs_info" == *"Info.plist=not bound"* ]] \
    && { [ "$IDENTITY" = "-" ] || grep -qxF "TeamIdentifier=$TEAM" <<<"$cs_info"; }; then
    starter_was_standalone=1
  fi
fi
if [ "$starter_was_standalone" -eq 0 ]; then
  codesign "${sign_args[@]}" --identifier "$BUNDLE_ID.starter" "$APP/Contents/MacOS/minihost" >&2
fi

codesign "${sign_args[@]}" "$APP" >&2

plutil -lint -s "$APP/Contents/Info.plist"
[ "$(/usr/libexec/PlistBuddy -c 'Print :CFBundleIdentifier' "$APP/Contents/Info.plist")" = "$BUNDLE_ID" ]
[ "$(/usr/libexec/PlistBuddy -c 'Print :CFBundleExecutable' "$APP/Contents/Info.plist")" = "Mini Host" ]
[ "$(/usr/libexec/PlistBuddy -c 'Print :LSUIElement' "$APP/Contents/Info.plist")" = "true" ]
codesign --verify --deep --strict "$APP"
codesign --verify --strict "$APP/Contents/MacOS/Mini Host"
codesign --verify --strict "$APP/Contents/MacOS/minihost"
codesign --verify --strict "$APP/Contents/Helpers/minihost-cli"

starter_check="$(codesign -dv "$APP/Contents/MacOS/minihost" 2>&1 || true)"
[[ "$starter_check" == *"Identifier=$BUNDLE_ID.starter"* ]] || { echo "build.sh: starter identifier mismatch" >&2; exit 1; }
STARTER_DST_SHA="$(shasum -a 256 "$APP/Contents/MacOS/minihost" | awk '{print $1}')"
if [ "$starter_was_standalone" -eq 1 ]; then
  cmp -s "$STARTER" "$APP/Contents/MacOS/minihost" || { echo "build.sh: standalone starter bytes changed" >&2; exit 1; }
  [ "$STARTER_SRC_SHA" = "$STARTER_DST_SHA" ] || { echo "build.sh: starter sha mismatch" >&2; exit 1; }
fi
[ "$("$APP/Contents/MacOS/minihost" /bin/echo starter-ok)" = "starter-ok" ] || { echo "build.sh: starter exec check failed" >&2; exit 1; }
if [ "$starter_was_standalone" -eq 0 ] && [ -z "$STARTER_TMP" ]; then
  SAYS="SIGNED AGAIN, was $STARTER_SRC_SHA"
else
  case "$FROM" in
    given*) SAYS="the same bytes as the given file" ;;
    installed*) SAYS="the same bytes as the installed one" ;;
    *) SAYS="new" ;;
  esac
fi
echo "build.sh: starter: sha256 $STARTER_DST_SHA, $SAYS" >&2
if [ "$HAS_INSTALLED" -eq 1 ]; then
  [ "$SAYS" = "the same bytes as the given file" ] || echo "build.sh: starter: $STARTER_COST" >&2
elif ! cmp -s "$INSTALLED" "$APP/Contents/MacOS/minihost" 2>/dev/null; then
  echo "build.sh: starter: NOT the bytes of the installed one, or that one cannot be read: $STARTER_COST" >&2
fi

size_of() { find "$1" -type f -exec stat -f %z {} + | awk '{ sum += $1 } END { print sum + 0 }'; }
SIZE="$(size_of "$APP")"
echo "build.sh: size: $SIZE bytes of $MAX_SIZE, window program $(size_of "$APP/Contents/MacOS/Mini Host"), helper $(size_of "$APP/Contents/Helpers/minihost-cli")" >&2
[ "$SIZE" -le "$MAX_SIZE" ] || { echo "build.sh: the app is $((SIZE - MAX_SIZE)) bytes over its limit. Find what grew, or raise MAX_SIZE with a reason" >&2; exit 1; }

mv "$APP" "$DONE"
echo "$DONE"
