#!/bin/bash
# Swap a built Mini Host.app into /Applications with backup, lsregister, and rollback. Dry-run by default.
set -euo pipefail
set -f # a job name is a name, never a pattern for files

. "$(dirname "$0")/host-file.sh"

SRC=""
TARGET="/Applications/Mini Host.app"
BACKUP_DIR="${MINIHOST_BACKUP_DIR:-$HOME/.local/state/minihost/rollback}"
WATCH_JOBS="${MINIHOST_WATCH_JOBS:-}"
WATCH_FLAGS=""
APPLY=0

LAUNCHCTL="${INSTALL_LAUNCHCTL:-/bin/launchctl}"
LSREGISTER="${INSTALL_LSREGISTER:-/System/Library/Frameworks/CoreServices.framework/Frameworks/LaunchServices.framework/Support/lsregister}"
CODESIGN="${INSTALL_CODESIGN:-/usr/bin/codesign}"
REQUIRED_TEAM="${MINIHOST_TEAM:-}"
ANY_SIGNER=0
NEW_STARTER=0

while [ $# -gt 0 ]; do
  case "$1" in
    --source) SRC="${2:?--source needs an app path}"; shift 2 ;;
    --target) TARGET="${2:?--target needs an app path}"; shift 2 ;;
    --backup-dir) BACKUP_DIR="${2:?--backup-dir needs a dir}"; shift 2 ;;
    --team) REQUIRED_TEAM="${2:?--team needs a team id}"; shift 2 ;;
    --any-signer) ANY_SIGNER=1; shift ;;
    --new-starter) NEW_STARTER=1; shift ;;
    --watch-job) [[ "${2:-}" == *[![:space:]]* ]] || { echo "install.sh: --watch-job needs a job name" >&2; exit 2; }; WATCH_FLAGS="$WATCH_FLAGS $2"; shift 2 ;;
    --apply) APPLY=1; shift ;;
    -h|--help) echo "usage: install.sh --source APP [--apply] [--target PATH] [--backup-dir DIR] [--team ID | --any-signer] [--new-starter] [--watch-job 'NAME|OTHER NAME']..."; exit 0 ;;
    *) echo "install.sh: unknown flag: $1" >&2; exit 2 ;;
  esac
done

if [ "$ANY_SIGNER" -eq 0 ]; then
  is_team "$REQUIRED_TEAM" || { echo "install.sh: needs --team with a team id (10 letters and digits), or --any-signer to install an app that anyone signed" >&2; exit 1; }
fi
WATCH_JOBS="${WATCH_FLAGS:-$WATCH_JOBS}"
[[ "$WATCH_JOBS" == *[![:space:]]* ]] || echo "install.sh: no --watch-job, so no job is checked before or after the swap" >&2

[ -n "$SRC" ] || { echo "install.sh: --source is required" >&2; exit 2; }
[ -d "$SRC" ] || { echo "install.sh: source not found: $SRC" >&2; exit 1; }
for rel in "Contents/Info.plist" "Contents/MacOS/Mini Host" "Contents/MacOS/minihost" "Contents/Helpers/minihost-cli" "Contents/Resources/AppIcon.icns" "Contents/Resources/signs/signs.json"; do
  [ -e "$SRC/$rel" ] || { echo "install.sh: source missing $rel" >&2; exit 1; }
done
plutil -lint -s "$SRC/Contents/Info.plist"
APP_ID="$(/usr/libexec/PlistBuddy -c 'Print :CFBundleIdentifier' "$SRC/Contents/Info.plist" 2>/dev/null)" || { echo "install.sh: source has no bundle id" >&2; exit 1; }
[ "$(/usr/libexec/PlistBuddy -c 'Print :CFBundleExecutable' "$SRC/Contents/Info.plist")" = "Mini Host" ] || { echo "install.sh: bad executable" >&2; exit 1; }
[ "$(/usr/libexec/PlistBuddy -c 'Print :LSUIElement' "$SRC/Contents/Info.plist")" = "true" ] || { echo "install.sh: LSUIElement must be true" >&2; exit 1; }

"$CODESIGN" --verify --deep --strict "$SRC" >/dev/null 2>&1 || { echo "install.sh: source signature invalid" >&2; exit 1; }
"$CODESIGN" --verify --strict "$SRC/Contents/MacOS/minihost" >/dev/null 2>&1 || { echo "install.sh: starter signature invalid" >&2; exit 1; }
"$CODESIGN" --verify --strict "$SRC/Contents/Helpers/minihost-cli" >/dev/null 2>&1 || { echo "install.sh: cli signature invalid" >&2; exit 1; }
starter_info="$("$CODESIGN" -dv "$SRC/Contents/MacOS/minihost" 2>&1 || true)"
[[ "$starter_info" == *"Identifier=$APP_ID.starter"* ]] || { echo "install.sh: starter identifier mismatch" >&2; exit 1; }

has_team() {
  local info
  info="$("$CODESIGN" -dv "$1" 2>&1)" || return 1
  printf '%s\n' "$info" | grep -qxF "TeamIdentifier=$REQUIRED_TEAM"
}
if [ "$ANY_SIGNER" -eq 0 ]; then
  has_team "$SRC" || { echo "install.sh: app team mismatch" >&2; exit 1; }
  has_team "$SRC/Contents/MacOS/minihost" || { echo "install.sh: starter team mismatch" >&2; exit 1; }
  has_team "$SRC/Contents/Helpers/minihost-cli" || { echo "install.sh: cli team mismatch" >&2; exit 1; }
else
  echo "install.sh: --any-signer: nobody checked who signed the app" >&2
fi
[ -d "$TARGET" ] || { echo "install.sh: target not found: $TARGET" >&2; exit 1; }
# With another id macOS sees another app: its login item, settings and permissions stay behind.
OLD_ID="$(/usr/libexec/PlistBuddy -c 'Print :CFBundleIdentifier' "$TARGET/Contents/Info.plist" 2>/dev/null || true)"
[ "$OLD_ID" = "$APP_ID" ] || { echo "install.sh: the installed app is '$OLD_ID', the new one is '$APP_ID': build with --bundle-id '$OLD_ID', or change the id with switch-app-id" >&2; exit 1; }

HAS_INSTALLED=0
has_starter "$TARGET" || HAS_INSTALLED=$?
if [ "$HAS_INSTALLED" -ne 1 ] && ! cmp -s "$SRC/Contents/MacOS/minihost" "$TARGET/Contents/MacOS/minihost" 2>/dev/null; then
  echo "install.sh: the new app has NOT the starter of the installed one, or that one cannot be read: $STARTER_COST$([ "$NEW_STARTER" -eq 1 ] || echo '. Only --new-starter lets it go on')" >&2
  [ "$NEW_STARTER" -eq 1 ] || exit 1
fi

# The settings that the CLI of an app finds the way the app starts it: from / and without a variable. Empty when it finds none,
# and "broken" in front of the path when it finds a file that it cannot use.
settings_of() {
  local dir says
  dir="$(CDPATH='' cd -- "$1/Contents/Helpers" 2>/dev/null && pwd)" || return 0
  says="$(cd / && env -u MINIHOST_CONFIG_PATH "$dir/minihost-cli" version --json 2>/dev/null)" || true
  if [[ "$says" != *'"config_found": true'* ]]; then
    [[ "$says" == *'"config_error": "'* && "$says" != *'"config_error": "missing"'* ]] || return 0
    printf 'broken '
  fi
  printf '%s\n' "$says" | sed -n 's/^ *"config_path": "\(.*\)",*$/\1/p'
}
OLD_SETTINGS="$(settings_of "$TARGET")"
if [ -n "$OLD_SETTINGS" ]; then
  NEW_SETTINGS="$(settings_of "$SRC")"
  [ "$NEW_SETTINGS" = "$OLD_SETTINGS" ] || [ "broken $NEW_SETTINGS" = "$OLD_SETTINGS" ] || { echo "install.sh: the installed CLI uses the settings $OLD_SETTINGS, the new one finds ${NEW_SETTINGS:-none}. Build it with --config-path" >&2; exit 1; }
fi

# Each job must have a pid, under one of its names.
jobs_running() {
  local out job
  out="$("$LAUNCHCTL" list 2>/dev/null)" || return 1
  for job in $WATCH_JOBS; do
    printf '%s\n' "$out" | awk -v names="|$job|" 'index(names, "|" $3 "|") && $1 ~ /^[0-9]+$/ {ok=1} END {exit !ok}' || return 1
  done
}

jobs_running || { echo "install.sh: required jobs not running before swap" >&2; exit 1; }

if [ "$APPLY" -eq 0 ]; then
  echo "DRY RUN: would back up $TARGET to $BACKUP_DIR, swap in $SRC, run $LSREGISTER -f, and watch these jobs: ${WATCH_JOBS:-none}"
  exit 0
fi

STAMP="$(date +%Y%m%d%H%M%S)-$$"
KEEP="$BACKUP_DIR/Mini Host.app.prev-$STAMP"
STAGE="$TARGET.new-$$"
mkdir -p "$BACKUP_DIR"
ditto "$SRC" "$STAGE"
if ! { mv "$TARGET" "$KEEP" && mv "$STAGE" "$TARGET"; }; then
  [ -d "$KEEP" ] && [ ! -d "$TARGET" ] && mv "$KEEP" "$TARGET"
  rm -rf "$STAGE"
  echo "install.sh: swap failed; RESTORED" >&2
  exit 1
fi

if "$LSREGISTER" -f "$TARGET" >/dev/null 2>&1 \
  && "$CODESIGN" --verify --deep --strict "$TARGET" >/dev/null 2>&1 \
  && "$CODESIGN" --verify --strict "$TARGET/Contents/MacOS/minihost" >/dev/null 2>&1 \
  && "$CODESIGN" --verify --strict "$TARGET/Contents/Helpers/minihost-cli" >/dev/null 2>&1 \
  && jobs_running; then
  echo "INSTALLED $TARGET (backup: $KEEP)"
  exit 0
fi

FAILED="$BACKUP_DIR/Mini Host.app.failed-$STAMP"
mv "$TARGET" "$FAILED"
mv "$KEEP" "$TARGET"
"$LSREGISTER" -f "$TARGET" >/dev/null 2>&1 || true
echo "install.sh: post-swap verification failed; RESTORED (failed copy: $FAILED)" >&2
exit 1
