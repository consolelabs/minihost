#!/bin/bash
# Tests for app/scripts/{build,install}.sh.
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
APP_SCRIPTS="$ROOT/scripts"
BUILD_SH="$APP_SCRIPTS/build.sh"
INSTALL_SH="$APP_SCRIPTS/install.sh"

SANDBOX="$(mktemp -d "${TMPDIR:-/tmp}/test-mini-host-app.XXXXXX")"
trap 'rm -rf "$SANDBOX"' EXIT
SANDBOX="$(cd "$SANDBOX" && pwd -P)" # TMPDIR of macOS ends with a slash and goes through a link

N=so.console.minihost O=com.example.minihost # the new and the old app id
touch "$SANDBOX/no-facts.conf"; export MINIHOST_HOST_FILE="$SANDBOX/no-facts.conf" # no fact of this Mac: the flags give all
PASS=0
FAIL=0
ok() { PASS=$((PASS + 1)); echo "  ok   $1"; }
bad() { FAIL=$((FAIL + 1)); echo "  FAIL $1: $2"; }
eq() { [ "$2" = "$3" ] && ok "$1" || bad "$1" "got '$2', want '$3'"; }

# Build standalone Mach-O starter + dummy UI binary + dummy CLI binary + icon.
cc -arch arm64 "$ROOT/starter/main.c" -o "$SANDBOX/minihost"
codesign --force --sign - --identifier "$N.starter" "$SANDBOX/minihost" >/dev/null 2>&1
STARTER_SHA="$(shasum -a 256 "$SANDBOX/minihost" | awk '{print $1}')"

cat > "$SANDBOX/ui.c" <<'EOF'
#include <stdio.h>
__attribute__((noinline)) static void local_only_symbol(void) { puts("ui-bin"); }
int main(void) { local_only_symbol(); return 0; }
EOF
cc -arch arm64 "$SANDBOX/ui.c" -o "$SANDBOX/ui-bin"

cat > "$SANDBOX/cli.c" <<'EOF'
#include <stdio.h>
#include <stdlib.h>
int main(void) { const char *says = getenv("NEW_CLI_SAYS"); puts(says ? says : "cli-ok"); return 0; }
EOF
cc -arch arm64 "$SANDBOX/cli.c" -o "$SANDBOX/cli-bin"
printf 'fake-icns' > "$SANDBOX/AppIcon.icns"

# --- build.sh ---
OUT="$SANDBOX/out"
mkdir -p "$OUT"
if BUILT="$("$BUILD_SH" --out "$OUT" --old-bundle-id "$O" --starter "$SANDBOX/minihost" --icon "$SANDBOX/AppIcon.icns" --binary "$SANDBOX/ui-bin" --cli-binary "$SANDBOX/cli-bin" --identity - 2>&1)"; then
  APP="$OUT/Mini Host.app"
  ok "build.sh exits 0"
  eq "CFBundleIdentifier" "$(/usr/libexec/PlistBuddy -c 'Print :CFBundleIdentifier' "$APP/Contents/Info.plist" 2>/dev/null || echo missing)" "so.console.minihost"
  eq "CFBundleExecutable" "$(/usr/libexec/PlistBuddy -c 'Print :CFBundleExecutable' "$APP/Contents/Info.plist" 2>/dev/null || echo missing)" "Mini Host"
  eq "the version is the one of the file" "$(/usr/libexec/PlistBuddy -c 'Print :CFBundleShortVersionString' "$APP/Contents/Info.plist" 2>/dev/null || echo missing)" "$(cat "$ROOT/../VERSION")"
  eq "LSUIElement" "$(/usr/libexec/PlistBuddy -c 'Print :LSUIElement' "$APP/Contents/Info.plist" 2>/dev/null || echo missing)" "true"
  [[ "$(/usr/libexec/PlistBuddy -c 'Print :NSLocalNetworkUsageDescription' "$APP/Contents/Info.plist" 2>/dev/null)" == "Mini Host "* ]] && ok "says why it looks at the network" || bad "says why it looks at the network" "missing"
  if cmp -s "$SANDBOX/minihost" "$APP/Contents/MacOS/minihost"; then ok "starter untouched byte-for-byte"; else bad "starter untouched byte-for-byte" "minihost bytes changed"; fi
  if ! cmp -s "$APP/Contents/MacOS/Mini Host" "$APP/Contents/MacOS/minihost"; then ok "UI binary distinct from starter"; else bad "UI binary distinct from starter" "binaries match"; fi
  if diff -r -x README.md "$ROOT/docs/design/signs" "$APP/Contents/Resources/signs" >/dev/null 2>&1; then ok "signs are the folder in git"; else bad "signs are the folder in git" "Contents/Resources/signs differs"; fi
  if [ -x "$APP/Contents/Helpers/minihost-cli" ]; then ok "helper CLI executable present"; else bad "helper CLI executable present" "missing"; fi
  if ! cmp -s "$APP/Contents/Helpers/minihost-cli" "$APP/Contents/MacOS/minihost"; then ok "CLI binary distinct from starter"; else bad "CLI binary distinct from starter" "binaries match"; fi
  if ! cmp -s "$APP/Contents/Helpers/minihost-cli" "$APP/Contents/MacOS/Mini Host"; then ok "CLI binary distinct from UI"; else bad "CLI binary distinct from UI" "binaries match"; fi
  if grep -q local_only_symbol <<<"$(nm "$APP/Contents/MacOS/Mini Host" 2>/dev/null)"; then bad "UI binary is stripped" "local symbol still there"; else ok "UI binary is stripped"; fi
  if cmp -s "$SANDBOX/minihost" "$APP/Contents/MacOS/minihost"; then ok "starter bytes unchanged in bundle"; else bad "starter bytes unchanged in bundle" "differs"; fi
  eq "CLI binary executes" "$("$APP/Contents/Helpers/minihost-cli" 2>/dev/null || echo fail)" "cli-ok"
  eq "starter execs argv[1]" "$("$APP/Contents/MacOS/minihost" /bin/echo ok 2>/dev/null || echo fail)" "ok"
  eq "source starter sha unchanged" "$(shasum -a 256 "$SANDBOX/minihost" | awk '{print $1}')" "$STARTER_SHA"
  cs_starter="$(codesign -dv "$APP/Contents/MacOS/minihost" 2>&1 || true)"
  [[ "$cs_starter" == *"Identifier=$N.starter"* ]] && ok "starter identifier intact" || bad "starter identifier intact" "$cs_starter"
  [[ "$cs_starter" == *"Info.plist=not bound"* ]] && ok "starter Info.plist not bound" || bad "starter Info.plist not bound" "$cs_starter"
  if codesign --verify --deep --strict "$APP" >/dev/null 2>&1; then ok "bundle codesign verify"; else bad "bundle codesign verify" "failed"; fi
  if codesign --verify --strict "$APP/Contents/MacOS/minihost" >/dev/null 2>&1; then ok "starter codesign verify"; else bad "starter codesign verify" "failed"; fi
  if codesign --verify --strict "$APP/Contents/Helpers/minihost-cli" >/dev/null 2>&1; then ok "cli codesign verify"; else bad "cli codesign verify" "failed"; fi
else
  bad "build.sh exits 0" "$BUILT"
fi

# --- one id for the app, the helper and the starter ---
id_of() { codesign -dv "$1" 2>&1 | sed -n 's/^Identifier=//p'; }
ids() { echo "$(id_of "$1") $(id_of "$1/Contents/Helpers/minihost-cli") $(id_of "$1/Contents/MacOS/minihost") old=$(plutil -extract MHOldAppID raw -o - "$1/Contents/Info.plist" 2>/dev/null || echo none)"; }
eq "the new id everywhere" "$(ids "$OUT/Mini Host.app")" "$N $N.cli $N.starter old=$O"
"$BUILD_SH" --out "$SANDBOX/old-id" --public-source --bundle-id "$O" --old-bundle-id "$O" --starter "$SANDBOX/minihost" --binary "$SANDBOX/ui-bin" --cli-binary "$SANDBOX/cli-bin" --identity - >/dev/null 2>&1 || true
eq "--bundle-id gives the old id everywhere" "$(ids "$SANDBOX/old-id/Mini Host.app")" "$O $O.cli $O.starter old=none"
public() { plutil -extract MHPublicSource raw -o - "$1/Contents/Info.plist" 2>/dev/null || echo none; }
eq "About links to the source only when the build says so" "$(public "$OUT/Mini Host.app") $(public "$SANDBOX/old-id/Mini Host.app")" "none true"

if OUT_MSG="$("$APP_SCRIPTS/test-size.sh" 2>&1)"; then ok "test-size.sh"; else bad "test-size.sh" "$OUT_MSG"; fi
OUT_MSG="$("$BUILD_SH" --out "$SANDBOX/no-team" --starter "$SANDBOX/minihost" --binary "$SANDBOX/ui-bin" --cli-binary "$SANDBOX/cli-bin" 2>&1 || true)"
[[ "$OUT_MSG" == *"needs --team"* ]] && ok "no signed build without a team" || bad "no signed build without a team" "$OUT_MSG"

# --- which starter build.sh takes: a copy of the scripts that looks for the installed app in the sandbox ---
if OUT_MSG="$("$APP_SCRIPTS/test-release.sh" 2>&1)"; then ok "test-release.sh"; else bad "test-release.sh" "$OUT_MSG"; fi
if OUT_MSG="$("$APP_SCRIPTS/test-starter.sh" 2>&1)"; then ok "test-starter.sh"; else bad "test-starter.sh" "$OUT_MSG"; fi
PKG="$SANDBOX/pkg" INST="$SANDBOX/inst/Mini Host.app"
cp "$ROOT"/../{VERSION,LICENSE,NOTICE,THIRD_PARTY_NOTICES.md} "$SANDBOX/"
mkdir -p "$PKG/docs/design"; cp -R "$APP_SCRIPTS" "$ROOT/starter" "$PKG/"; cp -R "$ROOT/docs/design/AppIcon.icns" "$ROOT/docs/design/signs" "$PKG/docs/design/"
sed "s#/Applications/#$SANDBOX/inst/#" "$BUILD_SH" > "$PKG/scripts/build.sh"
# shellcheck disable=SC2069 # only what it says on stderr counts
pkg_build() { rm -rf "$SANDBOX/pkg-out"; "$PKG/scripts/build.sh" --out "$SANDBOX/pkg-out" --binary "$SANDBOX/ui-bin" --cli-binary "$SANDBOX/cli-bin" --identity - "$@" 2>&1 >/dev/null && echo BUILT || true; }
has() { [[ "$2" == *"$3"* ]] && ok "$1" || bad "$1" "$2"; }
sum_of() { shasum -a 256 "$1" | awk '{print $1}'; }
BUILT_STARTER="$SANDBOX/pkg-out/Mini Host.app/Contents/MacOS/minihost"

mkdir "$SANDBOX/inst"
OUT_MSG="$(pkg_build)"
has "no installed app: a new starter" "$OUT_MSG" "starter: new, built from $PKG/starter/main.c"
has "a new starter: its sum" "$OUT_MSG" "sha256 $(sum_of "$BUILT_STARTER"), new"
eq "a new starter gets the id" "$(id_of "$BUILT_STARTER")" "$N.starter"
eq "a new starter starts" "$("$BUILT_STARTER" /bin/echo "a  b" 2>&1)" "a  b"

mkdir -p "$INST/Contents/MacOS"
has "an installed app without a starter: a new one" "$(pkg_build)" "starter: new, built"
cp -p "$SANDBOX/minihost" "$INST/Contents/MacOS/minihost"
OUT_MSG="$(pkg_build)"
has "an installed starter is taken" "$OUT_MSG" "starter: installed, $INST/Contents/MacOS/minihost"
has "an installed starter: its sum" "$OUT_MSG" "sha256 $STARTER_SHA, the same bytes as the installed one"
[[ "$OUT_MSG" != *"NOT the bytes"* ]] && ok "an installed starter costs nothing" || bad "an installed starter costs nothing" "$OUT_MSG"
eq "an installed starter keeps its bytes" "$(sum_of "$BUILT_STARTER")" "$STARTER_SHA"
OUT_MSG="$(pkg_build --bundle-id "$O")"
has "another app id says that the bytes change" "$OUT_MSG" "SIGNED AGAIN, was $STARTER_SHA"
has "and what is lost without a question" "$OUT_MSG" "Full Disk Access, are lost without a question"
OUT_MSG="$(pkg_build --new-starter)"
has "--new-starter builds one all the same" "$OUT_MSG" "starter: new, built"
has "a new one is not the installed one" "$OUT_MSG" "NOT the bytes of the installed one"
OUT_MSG="$(pkg_build --starter "$SANDBOX/minihost")"
[[ "$OUT_MSG" == *"the same bytes as the given file"* && "$OUT_MSG" != *"NOT the bytes"* ]] && ok "--starter with the installed bytes" || bad "--starter with the installed bytes" "$OUT_MSG"
{ cat "$ROOT/starter/main.c"; echo "const char other[] = \"other\";"; } > "$SANDBOX/other.c"; cc -arch arm64 "$SANDBOX/other.c" -o "$SANDBOX/other-starter"
codesign --force --sign - --identifier "$N.starter" "$SANDBOX/other-starter" >/dev/null 2>&1
OUT_MSG="$(pkg_build --starter "$SANDBOX/other-starter")"
[[ "$OUT_MSG" == *"the same bytes as the given file"*"NOT the bytes of the installed one"*"Full Disk Access"*BUILT* ]] && ok "--starter with other bytes says so" || bad "--starter with other bytes says so" "$OUT_MSG"

# --out never touches the installed app
live() { (cd "$SANDBOX/inst" && find . -exec ls -ld {} + && find . -type f -exec shasum -a 256 {} +); }
ln -s "$SANDBOX/inst" "$SANDBOX/inst-link"; mkdir "$SANDBOX/inst/sub"
LIVE_BEFORE="$(live)"
for out in "$SANDBOX/inst" "$SANDBOX/inst/" "$SANDBOX/inst-link" "$SANDBOX/inst/sub/.." "$SANDBOX/pkg/../inst" "$SANDBOX/inst/gone/.." "$SANDBOX/inst/gone/../" "$INST" "$INST/Contents/new"; do
  OUT_MSG="$("$PKG/scripts/build.sh" --out "$out" --new-starter --binary "$SANDBOX/ui-bin" --cli-binary "$SANDBOX/cli-bin" --identity - 2>&1 && echo BUILT || true)"
  [[ "$OUT_MSG" == *"--out is the folder of the installed app"* && "$OUT_MSG" != *BUILT* && "$(live)" = "$LIVE_BEFORE" ]] && ok "refuses --out ${out#"$SANDBOX/"}" || bad "refuses --out ${out#"$SANDBOX/"}" "$OUT_MSG"
done
OUT_MSG="$(cd "$SANDBOX/inst" && "$PKG/scripts/build.sh" --out . --identity - 2>&1 || true)"
[[ "$OUT_MSG" == *"--out is the folder"* && "$(live)" = "$LIVE_BEFORE" ]] && ok "refuses --out . in that folder" || bad "refuses --out . in that folder" "$OUT_MSG"
rmdir "$SANDBOX/inst/sub"
eq "the installed app stays as it is" "$(sum_of "$INST/Contents/MacOS/minihost")" "$STARTER_SHA"
has "--starter and --new-starter do not go together" "$(pkg_build --new-starter --starter "$SANDBOX/minihost")" "do not go together"
echo broken > "$INST/Contents/MacOS/minihost"
OUT_MSG="$(pkg_build)"
[[ "$OUT_MSG" == *"not Mach-O"* && "$OUT_MSG" != *BUILT* ]] && ok "a broken installed starter stops, no new one" || bad "a broken installed starter stops, no new one" "$OUT_MSG"
stops() { local m; m="$(pkg_build)"; [[ "$m" == *"cannot see if"* && "$m" != *BUILT* ]] && ok "$1" || bad "$1" "$m"; }
rm -rf "$INST/Contents/MacOS"; ln -s nowhere "$INST/Contents/MacOS"
stops "MacOS as a dead link stops"
rm "$INST/Contents/MacOS"
stops "an installed app without MacOS stops"
if [ "$(id -u)" -ne 0 ]; then # root reads all
  mkdir "$INST/Contents/MacOS"
  for mode in 000 444 111; do chmod "$mode" "$INST/Contents/MacOS"; stops "MacOS with mode $mode stops"; done
  chmod 755 "$INST/Contents/MacOS"
  for mode in 000 444; do chmod "$mode" "$SANDBOX/inst"; stops "a folder above with mode $mode stops"; done
  chmod 755 "$SANDBOX/inst"
else
  echo "  skip folders without the right to read: run as root"
fi
rm -rf "$INST"; ln -s nowhere "$INST"
stops "the app as a dead link stops"

for p in .. ../x a/.. a/../b /abs 'a b'; do
  OUT_MSG="$("$BUILD_SH" --config-path "$p" 2>&1 || true)"
  [[ "$OUT_MSG" == "build.sh: --config-path is a plain path"* ]] && ok "build.sh refuses --config-path $p" || bad "build.sh refuses --config-path $p" "$OUT_MSG"
done

# --- build.sh without --icon takes the icon from git ---
if "$BUILD_SH" --out "$SANDBOX/default-icon" --starter "$SANDBOX/minihost" --binary "$SANDBOX/ui-bin" --cli-binary "$SANDBOX/cli-bin" --identity - >/dev/null 2>&1 \
  && cmp -s "$ROOT/docs/design/AppIcon.icns" "$SANDBOX/default-icon/Mini Host.app/Contents/Resources/AppIcon.icns"; then
  ok "default icon is the file in git"
else
  bad "default icon is the file in git" "bundle icon differs from docs/design/AppIcon.icns"
fi

# --- install.sh stubs ---
STUB_BIN="$SANDBOX/stubs"
mkdir -p "$STUB_BIN"
install_app() { "$INSTALL_SH" --any-signer --watch-job com.noa.models --watch-job 'com.noa.connect|com.noa.connect-old' "$@"; }
cat > "$STUB_BIN/launchctl" <<'EOF'
#!/bin/bash
printf '%b' "${STUB_LAUNCHCTL_OUT:-100\t0\tcom.noa.models\n200\t0\tcom.noa.connect\n}"
EOF
cat > "$STUB_BIN/lsregister" <<'EOF'
#!/bin/bash
echo "lsregister $*" >> "${STUB_LOG:?}"
EOF
cat > "$STUB_BIN/lsregister-fail-once" <<'EOF'
#!/bin/bash
echo "lsregister $*" >> "${STUB_LOG:?}"
c="${STUB_COUNT:?}"
n=$(cat "$c" 2>/dev/null || echo 0); n=$((n + 1)); echo "$n" > "$c"
if [ "$n" -eq 1 ]; then
  exit 1
fi
exit 0
EOF
chmod +x "$STUB_BIN/launchctl" "$STUB_BIN/lsregister" "$STUB_BIN/lsregister-fail-once"

make_target() {
  local t="$1"
  rm -rf "$t"
  mkdir -p "$t/Contents/MacOS" "$t/Contents/Resources"
  printf 'old-target' > "$t/Contents/marker"
  plutil -create xml1 "$t/Contents/Info.plist"
  plutil -insert CFBundleIdentifier -string "${2:-so.console.minihost}" "$t/Contents/Info.plist"
}

TARGET="$SANDBOX/Mini Host.app"
BACKUP="$SANDBOX/backups"
SRC="$OUT/Mini Host.app"
LOG="$SANDBOX/lsreg.log"
: > "$LOG"

# Dry run (default)
make_target "$TARGET"
if INSTALL_LAUNCHCTL="$STUB_BIN/launchctl" INSTALL_LSREGISTER="$STUB_BIN/lsregister" STUB_LOG="$LOG" \
  install_app --source "$SRC" --target "$TARGET" --backup-dir "$BACKUP" >/dev/null 2>&1; then
  ok "install dry-run exits 0"
else
  bad "install dry-run exits 0" "non-zero"
fi
[ -f "$TARGET/Contents/marker" ] && ok "dry-run leaves target untouched" || bad "dry-run leaves target untouched" "target changed"
[ ! -d "$BACKUP" ] && ok "dry-run creates no backup" || bad "dry-run creates no backup" "backup created"

# Apply success
: > "$LOG"
if INSTALL_LAUNCHCTL="$STUB_BIN/launchctl" INSTALL_LSREGISTER="$STUB_BIN/lsregister" STUB_LOG="$LOG" \
  install_app --source "$SRC" --target "$TARGET" --backup-dir "$BACKUP" --apply >/dev/null 2>&1; then
  ok "install --apply exits 0"
else
  bad "install --apply exits 0" "non-zero"
fi
[ -x "$TARGET/Contents/MacOS/Mini Host" ] && ok "apply swapped new bundle in" || bad "apply swapped new bundle in" "missing UI bin"
[ -x "$TARGET/Contents/Helpers/minihost-cli" ] && ok "apply installed helper cli" || bad "apply installed helper cli" "missing cli bin"
[ -d "$BACKUP" ] && ls "$BACKUP"/Mini\ Host.app.prev-* >/dev/null 2>&1 && ok "apply created backup" || bad "apply created backup" "missing backup"
grep -q 'lsregister -f' "$LOG" && ok "apply called lsregister -f" || bad "apply called lsregister -f" "not called"

# Apply rollback when lsregister fails
make_target "$TARGET"
rm -rf "$BACKUP"
: > "$LOG"
echo 0 > "$SANDBOX/cnt_lsreg"
if OUT_MSG="$(INSTALL_LAUNCHCTL="$STUB_BIN/launchctl" INSTALL_LSREGISTER="$STUB_BIN/lsregister-fail-once" STUB_LOG="$LOG" STUB_COUNT="$SANDBOX/cnt_lsreg" \
  install_app --source "$SRC" --target "$TARGET" --backup-dir "$BACKUP" --apply 2>&1)"; then
  bad "rollback on lsregister failure exits 1" "exited 0"
else
  [[ "$OUT_MSG" == *"RESTORED"* ]] && ok "rollback on lsregister failure exits 1 and restores" || bad "rollback on lsregister failure exits 1 and restores" "missing RESTORED: $OUT_MSG"
fi
eq "restored original after lsregister failure" "$(cat "$TARGET/Contents/marker" 2>/dev/null || echo missing)" "old-target"

# Apply rollback when com.noa.models is missing after swap
make_target "$TARGET"
rm -rf "$BACKUP"
cat > "$STUB_BIN/launchctl-miss-models" <<'EOF'
#!/bin/bash
c="${STUB_COUNT:?}"
n=$(cat "$c" 2>/dev/null || echo 0); n=$((n + 1)); echo "$n" > "$c"
if [ "$n" -eq 1 ]; then
  printf '100\t0\tcom.noa.models\n200\t0\tcom.noa.connect\n'
else
  printf '200\t0\tcom.noa.connect\n'
fi
EOF
chmod +x "$STUB_BIN/launchctl-miss-models"
echo 0 > "$SANDBOX/cnt1"
if OUT_MSG="$(INSTALL_LAUNCHCTL="$STUB_BIN/launchctl-miss-models" INSTALL_LSREGISTER="$STUB_BIN/lsregister" STUB_LOG="$LOG" STUB_COUNT="$SANDBOX/cnt1" \
  install_app --source "$SRC" --target "$TARGET" --backup-dir "$BACKUP" --apply 2>&1)"; then
  bad "rollback on missing com.noa.models exits 1" "exited 0"
else
  [[ "$OUT_MSG" == *"RESTORED"* ]] && ok "rollback on missing com.noa.models exits 1 and restores" || bad "rollback on missing com.noa.models exits 1 and restores" "missing RESTORED: $OUT_MSG"
fi
eq "restored original after missing com.noa.models" "$(cat "$TARGET/Contents/marker" 2>/dev/null || echo missing)" "old-target"

# Apply rollback when connect-tailnet has PID '-'
make_target "$TARGET"
rm -rf "$BACKUP"
cat > "$STUB_BIN/launchctl-miss-connect" <<'EOF'
#!/bin/bash
c="${STUB_COUNT:?}"
n=$(cat "$c" 2>/dev/null || echo 0); n=$((n + 1)); echo "$n" > "$c"
if [ "$n" -eq 1 ]; then
  printf '100\t0\tcom.noa.models\n200\t0\tcom.noa.connect\n'
else
  printf '100\t0\tcom.noa.models\n-\t0\tcom.noa.connect\n'
fi
EOF
chmod +x "$STUB_BIN/launchctl-miss-connect"
echo 0 > "$SANDBOX/cnt2"
if OUT_MSG="$(INSTALL_LAUNCHCTL="$STUB_BIN/launchctl-miss-connect" INSTALL_LSREGISTER="$STUB_BIN/lsregister" STUB_LOG="$LOG" STUB_COUNT="$SANDBOX/cnt2" \
  install_app --source "$SRC" --target "$TARGET" --backup-dir "$BACKUP" --apply 2>&1)"; then
  bad "rollback on stopped connect-tailnet exits 1" "exited 0"
else
  [[ "$OUT_MSG" == *"RESTORED"* ]] && ok "rollback on stopped connect-tailnet exits 1 and restores" || bad "rollback on stopped connect-tailnet exits 1 and restores" "missing RESTORED: $OUT_MSG"
fi
eq "restored original after stopped connect-tailnet" "$(cat "$TARGET/Contents/marker" 2>/dev/null || echo missing)" "old-target"

# The other name of a job counts too, and without a flag the host file names the jobs.
make_target "$TARGET"
echo 'MINIHOST_WATCH_JOBS="com.noa.one com.noa.two|com.noa.three"' > "$SANDBOX/host.conf"
dry() { INSTALL_LAUNCHCTL="$STUB_BIN/launchctl" MINIHOST_HOST_FILE="$SANDBOX/host.conf" "$INSTALL_SH" --any-signer --source "$SRC" --target "$TARGET" "$@" 2>&1; }
OUT_MSG="$(STUB_LAUNCHCTL_OUT='1\t0\tcom.noa.one\n2\t0\tcom.noa.three\n' dry || true)"
[[ "$OUT_MSG" == *"DRY RUN"*"com.noa.one com.noa.two|com.noa.three"* ]] && ok "the host file names the jobs, by either name" || bad "the host file names the jobs, by either name" "$OUT_MSG"
OUT_MSG="$(STUB_LAUNCHCTL_OUT='1\t0\tcom.noa.one\n' dry || true)"
[[ "$OUT_MSG" == *"not running before swap"* ]] && ok "a job of the host file is missing" || bad "a job of the host file is missing" "$OUT_MSG"
OUT_MSG="$(STUB_LAUNCHCTL_OUT='1\t0\tcom.noa.four\n' dry --watch-job com.noa.four || true)"
[[ "$OUT_MSG" == *"watch these jobs:"*"com.noa.four"* ]] && ok "a flag wins over the host file" || bad "a flag wins over the host file" "$OUT_MSG"
OUT_MSG="$(STUB_LAUNCHCTL_OUT='1\t0\tcom.noa.four\n' dry --watch-job ' ' || true)"
[[ "$OUT_MSG" == *"--watch-job needs a job name"* ]] && ok "a blank is no job name" || bad "a blank is no job name" "$OUT_MSG"
OUT_MSG="$(cd "$SANDBOX" && : > com.noa.four && STUB_LAUNCHCTL_OUT='1\t0\tcom.noa.four\n' dry --watch-job 'com.noa.f*' || true)"
[[ "$OUT_MSG" == *"not running before swap"* ]] && ok "a job name is no pattern for files" || bad "a job name is no pattern for files" "$OUT_MSG"
mkdir -p "$SANDBOX/inpath" "$SANDBOX/here"; echo 'echo RAN-FROM-PATH' > "$SANDBOX/inpath/mh.conf"; cp "$SANDBOX/host.conf" "$SANDBOX/here/mh.conf"
OUT_MSG="$(cd "$SANDBOX/here" && PATH="$SANDBOX/inpath:$PATH" MINIHOST_HOST_FILE=mh.conf "$INSTALL_SH" --source "$SRC" --target "$TARGET" 2>&1 || true)"
[[ "$OUT_MSG" != *RAN-FROM-PATH* ]] && ok "a host file without a folder is not taken from PATH" || bad "a host file without a folder is not taken from PATH" "$OUT_MSG"

# Another starter than the installed one stops the install, unless --new-starter asks for it.
swap() { INSTALL_LAUNCHCTL="$STUB_BIN/launchctl" INSTALL_LSREGISTER="$STUB_BIN/lsregister" STUB_LOG="$LOG" install_app --source "$SRC" --target "$TARGET" --backup-dir "$BACKUP" "$@" 2>&1 && echo WENT-ON || true; }
make_target "$TARGET"
[[ "$(swap)" == *"DRY RUN"*WENT-ON* ]] && ok "no starter installed: no stop" || bad "no starter installed: no stop" "$(swap)"
cp -p "$SANDBOX/minihost" "$TARGET/Contents/MacOS/minihost"
OUT_MSG="$(swap)"
[[ "$OUT_MSG" == *WENT-ON* && "$OUT_MSG" != *"NOT the starter"* ]] && ok "the installed starter: no stop" || bad "the installed starter: no stop" "$OUT_MSG"
cp -p "$SANDBOX/other-starter" "$TARGET/Contents/MacOS/minihost"
for flag in "" --apply; do
  OUT_MSG="$(swap $flag | grep -v -e '--any-signer: ')"
  [[ "$OUT_MSG" == *"NOT the starter"*"Full Disk Access"*"Only --new-starter"* && "$OUT_MSG" != *WENT-ON* && "$OUT_MSG" != *"DRY RUN"* && "$(printf '%s\n' "$OUT_MSG" | wc -l | tr -d ' ')" = 1 ]] \
    && ok "another starter stops, one line (${flag:-dry run})" || bad "another starter stops, one line (${flag:-dry run})" "$OUT_MSG"
done
eq "target untouched on another starter" "$(cat "$TARGET/Contents/marker" 2>/dev/null || echo missing)" "old-target"
rm "$TARGET/Contents/MacOS/minihost"; ln -s nowhere "$TARGET/Contents/MacOS/minihost"
[[ "$(swap)" != *WENT-ON* ]] && ok "an installed starter that cannot be read stops" || bad "an installed starter that cannot be read stops" "went on"
rm "$TARGET/Contents/MacOS/minihost"; cp -p "$SANDBOX/other-starter" "$TARGET/Contents/MacOS/minihost"
OUT_MSG="$(swap --new-starter --apply)"
[[ "$OUT_MSG" == *"Full Disk Access"*INSTALLED*WENT-ON* ]] && ok "--new-starter goes on and says what it costs" || bad "--new-starter goes on and says what it costs" "$OUT_MSG"
eq "the new starter is in" "$(sum_of "$TARGET/Contents/MacOS/minihost")" "$STARTER_SHA"

# The new CLI must find the settings that the installed one uses.
make_target "$TARGET"; mkdir "$TARGET/Contents/Helpers"
says() { printf '{\n  "config_found": %s,\n  "config_path": "%s",\n  "version": "x"\n}' "$1" "$2"; }
{ echo '#!/bin/bash'; echo "echo '$(says true "/noa/a b/minihost.toml")'"; } > "$TARGET/Contents/Helpers/minihost-cli"; chmod +x "$TARGET/Contents/Helpers/minihost-cli"
[[ "$(NEW_CLI_SAYS="$(says true "/noa/a b/minihost.toml")" swap)" == *"DRY RUN"*WENT-ON* ]] && ok "the same settings: no stop" || bad "the same settings: no stop" "stopped"
for new in "true /noa/other/minihost.toml" "false /noa/a b/minihost.toml"; do
  OUT_MSG="$(NEW_CLI_SAYS="$(says "${new%% *}" "${new#* }")" swap --apply)"
  [[ "$OUT_MSG" == *"uses the settings /noa/a b/minihost.toml, the new one finds"* && "$OUT_MSG" != *WENT-ON* ]] && ok "other settings stop the install ($new)" || bad "other settings stop the install ($new)" "$OUT_MSG"
done
# A file that the installed CLI cannot use is still the file of this Mac: the new CLI may read it, and may not find another one or none.
broken() { printf '{\n  "config_error": "%s",\n  "config_found": false,\n  "config_path": "/noa/minihost.toml"\n}' "$1"; }
cli_says() { { echo '#!/bin/bash'; echo "echo '$1'; exit ${2:-0}"; } > "$TARGET/Contents/Helpers/minihost-cli"; }
for exit in 0 1; do
  cli_says "$(broken not_valid)" "$exit"
  for new in "$(says false "")" "$(says true /noa/other/minihost.toml)" "$(broken missing)"; do
    OUT_MSG="$(NEW_CLI_SAYS="$new" swap --apply)"
    [[ "$OUT_MSG" == *"uses the settings broken /noa/minihost.toml, the new one finds"* && "$OUT_MSG" != *WENT-ON* ]] && ok "a broken settings file is not forgotten (exit $exit)" || bad "a broken settings file is not forgotten (exit $exit)" "$OUT_MSG"
  done
  [[ "$(NEW_CLI_SAYS="$(says true /noa/minihost.toml)" swap)" == *"DRY RUN"*WENT-ON* ]] && ok "the new CLI can read the file (exit $exit)" || bad "the new CLI can read the file (exit $exit)" "stopped"
done
cli_says "$(says true /noa/minihost.toml)"
OUT_MSG="$(NEW_CLI_SAYS="$(broken not_valid)" swap --apply)"
[[ "$OUT_MSG" != *WENT-ON* ]] && ok "a new CLI that cannot read the file stops" || bad "a new CLI that cannot read the file stops" "$OUT_MSG"
eq "target untouched on other settings" "$(cat "$TARGET/Contents/marker" 2>/dev/null || echo missing)" "old-target"

# Preflight refusal: another app id
make_target "$TARGET" "$O"
if OUT_MSG="$(INSTALL_LAUNCHCTL="$STUB_BIN/launchctl" INSTALL_LSREGISTER="$STUB_BIN/lsregister" STUB_LOG="$LOG" \
  install_app --source "$SRC" --target "$TARGET" --backup-dir "$BACKUP" --apply 2>&1)"; then
  bad "refuses another app id" "exited 0"
else
  [[ "$OUT_MSG" == *"switch-app-id"* ]] && ok "refuses another app id" || bad "refuses another app id" "wrong error: $OUT_MSG"
fi
eq "target untouched on another app id" "$(cat "$TARGET/Contents/marker" 2>/dev/null || echo missing)" "old-target"

# Preflight refusal: missing starter
make_target "$TARGET"
BAD_SRC="$SANDBOX/bad.app"
cp -R "$SRC" "$BAD_SRC" 2>/dev/null || mkdir -p "$BAD_SRC/Contents/MacOS"
rm -f "$BAD_SRC/Contents/MacOS/minihost"
if OUT_MSG="$(INSTALL_LAUNCHCTL="$STUB_BIN/launchctl" INSTALL_LSREGISTER="$STUB_BIN/lsregister" STUB_LOG="$LOG" \
  install_app --source "$BAD_SRC" --target "$TARGET" --backup-dir "$BACKUP" --apply 2>&1)"; then
  bad "refuses source without starter" "exited 0"
else
  [[ "$OUT_MSG" == *"minihost"* ]] && ok "refuses source without starter" || bad "refuses source without starter" "wrong error: $OUT_MSG"
fi
eq "target untouched on missing starter" "$(cat "$TARGET/Contents/marker" 2>/dev/null || echo missing)" "old-target"

# Preflight refusal: missing helper CLI
make_target "$TARGET"
BAD_CLI_SRC="$SANDBOX/bad-cli.app"
cp -R "$SRC" "$BAD_CLI_SRC"
rm -f "$BAD_CLI_SRC/Contents/Helpers/minihost-cli"
if OUT_MSG="$(INSTALL_LAUNCHCTL="$STUB_BIN/launchctl" INSTALL_LSREGISTER="$STUB_BIN/lsregister" STUB_LOG="$LOG" \
  install_app --source "$BAD_CLI_SRC" --target "$TARGET" --backup-dir "$BACKUP" --apply 2>&1)"; then
  bad "refuses source without helper cli" "exited 0"
else
  [[ "$OUT_MSG" == *"minihost-cli"* ]] && ok "refuses source without helper cli" || bad "refuses source without helper cli" "wrong error: $OUT_MSG"
fi
eq "target untouched on missing helper cli" "$(cat "$TARGET/Contents/marker" 2>/dev/null || echo missing)" "old-target"

# Preflight refusal: team mismatch on ad-hoc bundle when a team is required
make_target "$TARGET"
if OUT_MSG="$(INSTALL_LAUNCHCTL="$STUB_BIN/launchctl" INSTALL_LSREGISTER="$STUB_BIN/lsregister" STUB_LOG="$LOG" \
  "$INSTALL_SH" --team ABCDE12345 --source "$SRC" --target "$TARGET" --backup-dir "$BACKUP" 2>&1)"; then
  bad "refuses team mismatch" "exited 0"
else
  [[ "$OUT_MSG" == *"team mismatch"* ]] && ok "refuses team mismatch" || bad "refuses team mismatch" "wrong error: $OUT_MSG"
fi
eq "target untouched on team mismatch" "$(cat "$TARGET/Contents/marker" 2>/dev/null || echo missing)" "old-target"

# Nobody may skip the check of the signer by leaving something out: only --any-signer does.
team() { INSTALL_LAUNCHCTL="$STUB_BIN/launchctl" MINIHOST_HOST_FILE="$1" "$INSTALL_SH" --source "$SRC" --target "$TARGET" "${@:2}" 2>&1 && echo WENT-ON || true; }
refused() { [[ "$3" == *"$2"* && "$3" != *WENT-ON* ]] && ok "$1" || bad "$1" "$3"; }
NONE="$SANDBOX/no-facts.conf" EMPTY="$SANDBOX/empty.conf"
echo 'MINIHOST_TEAM=""' > "$EMPTY"
refused "no team stops" "needs --team" "$(team "$NONE")"
refused "an empty team in the host file stops" "needs --team" "$(team "$EMPTY")"
refused "the old variable opens nothing" "needs --team" "$(INSTALL_REQUIRED_TEAM="" team "$NONE")"
[[ "$(team "$NONE" --any-signer)" == *"no job is checked"*"nobody checked who signed"*WENT-ON* ]] && ok "--any-signer goes on, without a job too" || bad "--any-signer goes on, without a job too" "stopped"
# The host file runs as bash.
echo "touch '$SANDBOX/ran'" > "$SANDBOX/open.conf"
for mode in 620 602; do
  chmod "$mode" "$SANDBOX/open.conf"
  refused "install.sh refuses a host file with mode $mode" "others may write" "$(team "$SANDBOX/open.conf" --any-signer)"
done
ln -s open.conf "$SANDBOX/link.conf"
refused "a link does not hide it" "others may write" "$(team "$SANDBOX/link.conf" --any-signer)"
refused "build.sh refuses it too" "others may write" "$(MINIHOST_HOST_FILE="$SANDBOX/open.conf" "$BUILD_SH" --identity - 2>&1 || true)"
OTHER=/etc/hosts; [ ! -O "$OTHER" ] || OTHER="${TEST_FILE_OF_ANOTHER_USER:-}"
if [ -n "$OTHER" ]; then refused "a host file of another user" "another user" "$(team "$OTHER" --any-signer)"; else echo "  skip a host file of another user: run as root"; fi
[ ! -e "$SANDBOX/ran" ] && ok "a refused host file did not run" || bad "a refused host file did not run" "it ran"

# --- design values: boards and Theme.swift match tokens.json and logo.svg ---
if SYNC_OUT="$(python3 "$ROOT/docs/design/sync" --check 2>&1)"; then
  ok "design sync --check"
else
  bad "design sync --check" "$SYNC_OUT"
fi

# --- Tech boards match the model, and the test matrix matches the machines and the test files ---
MINIHOST="$ROOT/.."
if OUT_MSG="$(python3 "$ROOT/docs/design/model-boards" --check 2>&1)"; then ok "model-boards --check"; else bad "model-boards --check" "$OUT_MSG"; fi
if OUT_MSG="$(python3 "$ROOT/docs/design/screen-boards" --check 2>&1)"; then ok "screen-boards --check"; else bad "screen-boards --check" "$OUT_MSG"; fi
if OUT_MSG="$(python3 "$ROOT/docs/design/flow-boards" --check 2>&1)"; then ok "flow-boards --check"; else bad "flow-boards --check" "$OUT_MSG"; fi
if OUT_MSG="$(node "$ROOT/docs/design/devices/draw.mjs" --check 2>&1)"; then ok "the drawn devices are in step"; else bad "the drawn devices are in step" "$OUT_MSG"; fi
if OUT_MSG="$(python3 "$ROOT/docs/design/other-boards" --check 2>&1)"; then ok "other-boards --check"; else bad "other-boards --check" "$OUT_MSG"; fi
if OUT_MSG="$(python3 "$ROOT/docs/design/wide-boards" --check 2>&1)"; then ok "wide-boards --check"; else bad "wide-boards --check" "$OUT_MSG"; fi
if OUT_MSG="$(python3 "$ROOT/docs/design/storage-boards" --check 2>&1)"; then ok "storage-boards --check"; else bad "storage-boards --check" "$OUT_MSG"; fi
if OUT_MSG="$(python3 "$ROOT/docs/design/wide-boards" --self-test 2>&1)"; then ok "wide-boards --self-test"; else bad "wide-boards --self-test" "$OUT_MSG"; fi
if OUT_MSG="$(python3 "$ROOT/docs/design/wide-compare" --self-test 2>&1)"; then ok "wide-compare --self-test"; else bad "wide-compare --self-test" "$OUT_MSG"; fi
if OUT_MSG="$(python3 "$ROOT/docs/design/walk-check" 2>&1)"; then ok "every walk for someone else goes through"; else bad "every walk for someone else goes through" "$OUT_MSG"; fi
if OUT_MSG="$(python3 "$ROOT/docs/design/walk-check" --self-test 2>&1)"; then ok "a walk that stops is seen"; else bad "a walk that stops is seen" "$OUT_MSG"; fi
if OUT_MSG="$(python3 "$ROOT/docs/design/map-board" --check 2>&1)"; then ok "map-board --check"; else bad "map-board --check" "$OUT_MSG"; fi
if OUT_MSG="$(python3 "$ROOT/docs/design/map-board" --self-test 2>&1)"; then ok "map-board follows the titles, the flows and the video"; else bad "map-board follows the titles, the flows and the video" "$OUT_MSG"; fi
if OUT_MSG="$(python3 "$MINIHOST/sim/trace.py" --check 2>&1)"; then ok "trace --check"; else bad "trace --check" "$OUT_MSG"; fi
if OUT_MSG="$(python3 "$MINIHOST/sim/trace.py" --self-test 2>&1)"; then ok "trace: a test name alone proves nothing"; else bad "trace: a test name alone proves nothing" "$OUT_MSG"; fi
if OUT_MSG="$(python3 "$MINIHOST/sim/flow_map.py" --check 2>&1)"; then ok "flow map --check"; else bad "flow map --check" "$OUT_MSG"; fi
if OUT_MSG="$(python3 "$MINIHOST/sim/flow_map.py" --self-test 2>&1)"; then ok "flow map: a missing board or test fails"; else bad "flow map: a missing board or test fails" "$OUT_MSG"; fi
if OUT_MSG="$(python3 "$MINIHOST/sim/trace.py" --drop TC-HOST-02 2>&1)"; then
  bad "trace: a removed case shows as a gap" "exited 0"
else
  [[ "$OUT_MSG" == *"H11"*"| gap |"* ]] && ok "trace: a removed case shows as a gap" || bad "trace: a removed case shows as a gap" "no H11 gap in: $OUT_MSG"
fi

# --- one theme per page, dark on the Dark pages only; the index follows plan.json ---
design_case() { # script, label, wanted text, then a command run inside the canvas copy
  local script="$1" label="$2" want="$3" out copy="$SANDBOX/theme/docs/design"
  shift 3
  rm -rf "$SANDBOX/theme"
  mkdir -p "$copy" "$SANDBOX/theme/Sources/"{MiniHostApp,MiniHostCore} "$SANDBOX/theme/Tests/MiniHostCoreTests/Fixtures"
  cp -R "$ROOT/docs/design/"{sync,layout,load_script.py,device_signs.py,flow-boards,screen-boards,other-boards,wide-boards,storage-boards,storage,wide,OTHER-MACHINES.md,devices,window.css,signs,tokens.json,logo.svg,canvas} "$copy/"
  cp "$ROOT/Sources/MiniHostApp/Theme.swift" "$SANDBOX/theme/Sources/MiniHostApp/"
  cp "$ROOT/Sources/MiniHostCore/ViewModels.swift" "$SANDBOX/theme/Sources/MiniHostCore/"
  cp "$ROOT/Tests/MiniHostCoreTests/Fixtures/"home-devices*.json "$SANDBOX/theme/Tests/MiniHostCoreTests/Fixtures/"
  (cd "$copy/canvas" && "$@")
  if out="$(python3 "$copy/$script" --check 2>&1)"; then
    [ -z "$want" ] && ok "$label" || bad "$label" "passed, want: $want"
  else
    [ -n "$want" ] && [[ "$out" == *"$want"* ]] && ok "$label" || bad "$label" "$out"
  fi
}
design_case sync "theme check passes on a clean copy" "" true
THEME_PY='import sys; p="../../../Sources/MiniHostApp/Theme.swift"; s=open(p).read(); assert sys.argv[1] in s; open(p,"w").write(s.replace(sys.argv[1], sys.argv[2]))'
design_case sync "theme check reads the colours of a case with two sections" "differs from the source: Theme.swift" \
  python3 -c "$THEME_PY" "case .overview, .reports: return [Self.hex(0x0EA770)" "case .overview, .reports: return [Self.hex(0x0EA771)"
design_case sync "theme check wants the section of tokens.json first in its case" "only in tokens.json: ['jobs']" \
  python3 -c "$THEME_PY" "case .jobs:" "case .machines, .jobs:"
design_case sync "theme check refuses a section in two cases" "section in more than one case, Swift takes the first: ['jobs']" python3 -c "$THEME_PY" "case .overview, .reports:" "case .overview, .jobs, .reports:"
design_case sync "theme check refuses a dark board on a light page" "CoverBrandDark.dc.html: a dark board stands on a Dark page only" \
  python3 -c 'import json; p="plan.json"; c=json.load(open(p)); c[0]["rows"][0]["boards"].append("CoverBrandDark"); json.dump(c,open(p,"w")); open("CoverBrandDark.dc.html","w").write(open("CoverBrand.dc.html").read())'
design_case sync "theme check refuses a light board on a Dark page" "Decide.dc.html: a Dark page holds dark boards only" \
  python3 -c 'import json; p="plan.json"; c=json.load(open(p)); b=c[0]["rows"][0]["boards"]; b.remove("Decide"); c[-3]["rows"][0]["boards"].append("Decide"); json.dump(c,open(p,"w"))'
design_case sync "theme check refuses a file missing from the plan" "StrayDark.dc.html: not in plan.json" cp BrandLogo.dc.html StrayDark.dc.html
design_case sync "theme check refuses a board without its dark copy" "JobsDark.dc.html: in plan.json, but there is no file" rm JobsDark.dc.html
design_case sync "theme check sees a dark screen that differs" "differs from the source: JobsDark.dc.html" cp OverviewDark.dc.html JobsDark.dc.html
design_case flow-boards "a changed screen shows on its journey" "JourneyHand" sed -i "" "s/Photo check/Photos check/" JobsLight.dc.html
design_case flow-boards "a state board says if the app has it" "StaleJobs: the title must end with" sed -i "" "s/: in the app in part<.title>/<\/title>/" StaleJobs.dc.html
design_case flow-boards "a journey has a tag" "Run a job again: no tag" \
  python3 -c 'p="../flow-boards"; s=open(p).read(); i=s.index("(\"JourneyRunAgain\""); open(p,"w").write(s[:i]+s[i:].replace("In code, in part","Soon",1))'
design_case flow-boards "a step the app got shows on its journey" "JourneyStale" sed -i "" "s/: in the app in part</: in the app</" StaleJobs.dc.html

# --- one frame: every board outside "9 Old options" shows the same window, and each screen has one current board for a theme ---
design_case screen-boards "frame check passes on a clean copy" "" true
design_case screen-boards "frame check refuses the old frame" 'StaleJobs: old frame, it has class="head"' \
  sed -i "" 's/<div class="page">/<div class="page"><div class="head"><h1>Jobs<\/h1><\/div>/' StaleJobs.dc.html
design_case screen-boards "frame check refuses a gap plus a padding" "SetupLight: the list and the pane want one gap of 20, found gap 20px, padding-left 20px on the pane" \
  sed -i "" 's/^\.pn{width/.pn{padding-left:20px;width/' SetupLight.dc.html
design_case screen-boards "frame check refuses a list of nodes in the sidebar" "JobsLight: a list of nodes in the sidebar: Air" \
  sed -i "" 's/<div class="foot">/<div class="nav">Air<\/div><div class="foot">/' JobsLight.dc.html
design_case screen-boards "frame check refuses another order of pages than the app" "SECTIONS is not AppSection.pages of the app" \
  sed -i "" "s/.home, .machines, .network/.home, .network, .machines/" ../../../Sources/MiniHostCore/ViewModels.swift
design_case screen-boards "frame check refuses a board that does not say how far the app has it" "FewJobs: put the name in one of NOT_YET, IN_APP and IN_PART" \
  sed -i "" "s/\"FewJobs\", \"ManyJobs\"/\"ManyJobs\"/" ../screen-boards
design_case screen-boards "frame check refuses the old card at the top of the sidebar" "JobsLight: the card at the top of the sidebar wants the sign of a machine" \
  sed -i "" "s/<b>All machines<.b><em>4 machines</<b>All nodes<\/b><em>4 nodes, all up</" JobsLight.dc.html
design_case screen-boards "frame check refuses a sidebar that does not float" "OverviewLight: the sidebar is not a floating panel" \
  sed -i "" 's/margin:8px 0 8px 8px;width:213px/margin:0;width:221px/' OverviewLight.dc.html
design_case screen-boards "frame check refuses a sidebar without Settings and About" "NetworkLight: the sidebar wants the pages of the app, and Settings and About at its foot" \
  sed -i "" 's/<div class="foot">.*/<div class="foot">/' NetworkLight.dc.html
design_case screen-boards "frame check refuses a blue row in the sidebar" "NeedsYouLight: the picked row of the sidebar is not gray" \
  sed -i "" 's/^\.nav\.on{background:var(--sub)/.nav.on{color:var(--aci);background:var(--sel)/' NeedsYouLight.dc.html
design_case screen-boards "frame check refuses a blue chosen row" "JobsLight: the chosen row is not gray" \
  sed -i "" 's/\.rw\.on{background:var(--sub)}/.rw.on{background:linear-gradient(var(--acs),var(--acs)),var(--sur)}/' JobsLight.dc.html
design_case screen-boards "frame check refuses a chosen row from edge to edge" "AllAddressesDark: the chosen row wants a gap of 4 around it and round corners" \
  sed -i "" 's/^\.rw\.on,\.rw\.hov{margin:4px;/.rw.on,.rw.hov{margin:0;/' AllAddressesDark.dc.html
design_case screen-boards "frame check refuses a blue ground laid under a row" "MotionPane: a blue ground on a row" \
  sed -i "" 's/inset:4px;border-radius:7px;background:var(--sub)/inset:0;background:var(--acs)/' MotionPane.dc.html
design_case screen-boards "frame check refuses an amber frame around a card" "OverviewDark: an alert has a frame: outline:1px dashed var(--wad)" \
  sed -i "" 's/^\.cd{/.cd{outline:1px dashed var(--wad);/' OverviewDark.dc.html
design_case screen-boards "frame check refuses an undo after a good apply" "ApplyDone: Rollback Latest is on, but no change is open" \
  sed -i "" 's/<span class="b off">/<span class="b">/g' ApplyDone.dc.html
design_case screen-boards "frame check refuses a thin line icon in a tile" "JobsLight: a thin line icon in a tile, want a filled shape" \
  sed -i "" 's/\(<span class="sq"[^>]*>\)<svg /\1<svg class="ic" /' JobsLight.dc.html
design_case screen-boards "frame check refuses a job without a sign" "JobsLight: a job without a sign: Photo check" \
  sed -i "" 's/\(<div class="rw on">\)<span class="sign kind"[^>]*>.*<\/svg><\/span>\(<span class="n t">Photo check\)/\1\2/' JobsLight.dc.html
design_case screen-boards "frame check refuses a failed job on Overview without a sign" "OverviewDark: a job without a sign: Photo check failed" \
  python3 -c 'import re; p="OverviewDark.dc.html"; t=open(p).read(); t=re.sub(r"<span class=.sign kind.[^>]*><svg.*?</svg></span>(?=(?:<[^>]+>)*Photo check failed)","",t); open(p,"w").write(t)'
design_case screen-boards "frame check refuses a sign without its picture" "JobsLight: a sign without its picture: runnerpool" \
  sed -i "" 's/^\.sign-runnerpool{.*$//' JobsLight.dc.html
design_case screen-boards "frame check refuses a Dark page before the foundations" "the Dark pages stand right before the old options" \
  python3 -c 'import json; p="plan.json"; c=json.load(open(p)); c.insert(3,c.pop(-3)); json.dump(c,open(p,"w"))'
design_case screen-boards "frame check refuses a second current board" "OtherJobs: a second current board for jobs, light: also JobsLight" \
  python3 -c 'import json; p="plan.json"; c=json.load(open(p)); c[2]["rows"][0]["boards"].append("OtherJobs"); json.dump(c,open(p,"w")); open("OtherJobs.dc.html","w").write(open("JobsLight.dc.html").read())'
design_case screen-boards "frame check refuses an old option on a current page" "AppleAudit: an old option on a page with current boards" \
  python3 -c 'import json; p="plan.json"; c=json.load(open(p)); r=c[-1]["rows"][0]["boards"]; r.remove("AppleAudit"); c[3]["rows"][0]["boards"].append("AppleAudit"); json.dump(c,open(p,"w"))'
design_case screen-boards "frame check refuses a title that does not say if the app has it" "JobsLight: the title must say if the app has it" \
  sed -i "" 's/<title>.*</<title>Jobs</' JobsLight.dc.html
design_case screen-boards "frame check refuses a word of the big home on a page of the small one" "OtherJobs: " sed -i "" "s/Stock count/Photo check/" OtherJobs.dc.html
design_case screen-boards "frame check wants every page that a smaller sidebar names" "OtherSetup: the sidebar wants Overview, Jobs" \
  sed -i "" 's/class="mh light window"/class="mh light window" data-pages="overview jobs"/' OtherSetup.dc.html
design_case other-boards "a board for someone else differs from its script" "out of step: OtherJobs" sed -i "" "s/Stock count/Count/" OtherJobs.dc.html
design_case wide-boards "a board of the wider app differs from its script" "out of step: WideMap" sed -i "" "s/Studio mini/Mini/" WideMap.dc.html
design_case layout "plan check passes on a clean copy" "" true
design_case layout "plan check refuses a board with no place" "Stray" cp BrandLogo.dc.html Stray.dc.html
design_case layout "plan check sees an index that differs" "canvas.json differs from the plan" \
  python3 -c 'import json; p="plan.json"; c=json.load(open(p)); c[3]["rows"].reverse(); json.dump(c,open(p,"w"))'
design_case layout "plan check refuses a page with too many boards" "more than 20 boards on a page, cut it in two: 2 First look" \
  python3 -c 'import json; p="plan.json"; c=json.load(open(p)); c[2]["rows"]+=c[3]["rows"]; del c[3]; json.dump(c,open(p,"w"))'
design_case layout "plan check refuses a board that is too tall" "BrandLogo (2000)" \
  python3 -c 'import re; p="BrandLogo.dc.html"; s=open(p).read(); open(p,"w").write(re.sub(r"\"height\":\d+", "\"height\":2000", s))'

# --- canvas first: a changed view file needs a changed canvas, or a commit line that names its boards ---
APP_REL="tools/minihost/app"
canvas_rule() { # repo dir: prints why it fails, nothing when it holds
  local repo="$1" base changed views line name
  base="$(git -C "$repo" merge-base HEAD origin/main 2>/dev/null)" || { echo "no merge base with origin/main, run git fetch"; return 0; }
  changed="$(git -C "$repo" diff --name-only "$base" -- "$APP_REL")"
  views="$(grep "^$APP_REL/Sources/MiniHostApp/.*\.swift$" <<<"$changed" | grep -vE '/(HostStore|OffscreenSnapshotRenderer)\.swift$' || true)"
  [ -n "$views" ] || return 0
  if grep -q "^$APP_REL/docs/design/canvas/" <<<"$changed"; then return 0; fi
  line="$(git -C "$repo" log --format=%B "$base..HEAD" | sed -n 's/^Canvas: *//p')"
  if [ -z "$line" ]; then
    echo "changed $(basename -a $views | tr '\n' ' ')but no board: draw it on the canvas, or add a commit line 'Canvas: <board names>' or 'Canvas: no visual change'"
    return 0
  fi
  while IFS= read -r name; do
    name="$(sed 's/^ *//;s/ *$//' <<<"$name")"
    if [ -z "$name" ] || [ "$name" = "no visual change" ]; then continue; fi
    [ -f "$repo/$APP_REL/docs/design/canvas/$name.dc.html" ] || [ -f "$repo/$APP_REL/docs/design/canvas/${name}Light.dc.html" ] \
      || echo "Canvas line names '$name', which is not a board"
  done < <(tr ',' '\n' <<<"$line")
}
eq "canvas first: this branch" "$(canvas_rule "$ROOT/../../..")" ""

rule_case() { # label, wanted text ("" = holds), changed file, commit message
  local repo="$SANDBOX/rule" out
  rm -rf "$repo"
  mkdir -p "$repo/$APP_REL/docs/design/canvas" "$repo/$APP_REL/Sources/MiniHostApp"
  (
    unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE
    cd "$repo"
    g() { git -c core.hooksPath=/dev/null -c user.name=t -c user.email=t@example.com -c commit.gpgsign=false "$@"; }
    touch "$APP_REL/docs/design/canvas/JobsLight.dc.html" "$APP_REL/Sources/MiniHostApp/"{JobsView,HostStore}.swift
    g init -q --template= . && g add -A && g commit -qm base && g update-ref refs/remotes/origin/main HEAD
    echo x >> "$APP_REL/$3"
    g add -A && g commit -qm "$4"
  ) >/dev/null
  out="$(unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE; canvas_rule "$repo")"
  if [ -z "$2" ]; then eq "$1" "$out" ""; else [[ "$out" == *"$2"* ]] && ok "$1" || bad "$1" "got '$out', want '$2'"; fi
}
V="Sources/MiniHostApp/JobsView.swift"
rule_case "canvas first: refuses a view change with no board" "changed JobsView.swift but no board" "$V" "feat: x"
rule_case "canvas first: refuses a board that does not exist" "'Ghost', which is not a board" "$V" $'feat: x\n\nCanvas: Jobs, Ghost'
rule_case "canvas first: takes a line that names a board" "" "$V" $'feat: x\n\nCanvas: Jobs'
rule_case "canvas first: takes no visual change" "" "$V" $'feat: x\n\nCanvas: no visual change'
rule_case "canvas first: a file that is not a view needs nothing" "" "Sources/MiniHostApp/HostStore.swift" "fix: x"
(cd "$SANDBOX/rule" && echo x >> "$APP_REL/$V" && echo x >> "$APP_REL/docs/design/canvas/JobsLight.dc.html")
eq "canvas first: takes a view change with a board change" "$(unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE; canvas_rule "$SANDBOX/rule")" ""

# --- private facts: no new one, and private-facts.todo only gets shorter ---
FACTS="$ROOT/../scripts"
# MINIHOST_PRIVATE_WORDS names the list of own words, which is never in a repo. Without it only the shapes are checked.
if [ -n "${MINIHOST_PRIVATE_WORDS:-}" ]; then WORDS=(--words "$MINIHOST_PRIVATE_WORDS"); else WORDS=(--shapes-only); fi
if facts="$("$FACTS/private-facts" "${WORDS[@]}" 2>&1)"; then ok "private facts: no new one"; grep '^Picture' <<<"$facts" || true; else bad "private facts: no new one" "$facts"; fi
if facts="$(python3 "$FACTS/tests/test_private_facts.py" 2>&1)"; then ok "private facts: self-test"; else bad "private facts: self-test" "$facts"; fi
echo "PASS=$PASS FAIL=$FAIL"
[ "$FAIL" -eq 0 ]
