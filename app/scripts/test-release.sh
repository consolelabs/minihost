#!/bin/bash
# Tests of release.sh and of build.sh --release, on Linux and on a Mac. Every tool of Apple is a stand-in, and so are Swift, Go and gh:
# nothing is signed, sent or published. A stand-in signature is a line at the end of the file, so signing changes bytes as the real one does.
# shellcheck disable=SC2016,SC2015 # ok and bad always end well, and the stand-ins are texts
set -uo pipefail
HERE="$(cd "$(dirname "$0")" && pwd)"
SRC="$(cd "$HERE/../.." && pwd)"
T="$(cd "$(mktemp -d "${TMPDIR:-/tmp}/test-release.XXXXXX")" && pwd -P)"
trap 'rm -rf "$T"' EXIT
PASS=0 FAIL=0
ok() { PASS=$((PASS + 1)); echo "  ok   $1"; }
bad() { FAIL=$((FAIL + 1)); echo "  FAIL $1: $2"; }
eq() { if [ "$2" = "$3" ]; then ok "$1"; else bad "$1" "got '$2', want '$3'"; fi; }
for name in $(git rev-parse --local-env-vars); do unset "$name"; done
export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1
unset MINIHOST_PRIVATE_WORDS MINIHOST_HOST_FILE MINIHOST_TEAM MINIHOST_BUILT_IN_CONFIG MINIHOST_OLD_BUNDLE_ID TEAM_ID SIGN_ID REPO NOTARY_KEY OP_VAULT ASC_OP_ITEM

# --- the stand-ins ---
BIN="$T/bin" LOG="$T/log"
mkdir "$BIN"
tool() { cat >"$BIN/$1"; chmod +x "$BIN/$1"; }
tool taskpolicy <<<'#!/bin/bash
shift 7; exec "$@"' # -d utility -c utility nice -n 10
tool swift <<<'#!/bin/bash
[[ "$*" != *--show-bin-path* ]] || { echo "$FAKE/swift"; exit; }
mkdir -p "$FAKE/swift"; printf "window %s\0\n" "${LEAK:-}" >"$FAKE/swift/MiniHostApp"; chmod +x "$FAKE/swift/MiniHostApp"'
tool go <<<'#!/bin/bash
while [ "$1" != -o ]; do [ "$1" != -C ] || dir="$2"; shift; done
printf "#!/bin/bash\necho \"minihost 20261227.093000-0123456789 (release %s)\"\n" "${CLI_SAYS:-$(cat "$dir/VERSION")}" >"$2"; chmod +x "$2"'
tool cc <<<'#!/bin/bash
while [ "$1" != -o ]; do shift; done
printf "#!/bin/bash\n# made %s\nexec \"\$@\"\n" "$RANDOM$RANDOM" >"$2"; chmod +x "$2"' # two builds never have the same bytes
tool strip <<<'#!/bin/bash'
tool file <<<'#!/bin/bash
echo Mach-O'
tool security <<<'#!/bin/bash
echo "  1) AAAA \"Apple Development: Noa (ABCDE12345)\""; echo "  2) BBBB \"Developer ID Application: Noa Home (ABCDE12345)\""'
tool stat <<<'#!/bin/bash
shift 2; for f; do wc -c <"$f"; done'
tool ditto <<<'#!/bin/bash
if [ "$1" = -c ]; then echo "zip of $4" >"$5"; else cp -R "$1" "$2"; fi'
tool spctl <<<'#!/bin/bash
echo "source=${GATE:-Notarized Developer ID}"'
tool gh <<<'#!/bin/bash
echo "gh $*" >>"$FAKE/log"
[ "$1" != api ] || { asked="$(grep -c "^gh api" "$FAKE/log")"; read -r first then <<<"${TAG_AT:-}"; [ "$asked" = 1 ] || first="${then:-$first}"; echo "${first:-not found}"; [ -n "$first" ]; exit; }
[ "$2" != view ]'
tool xcrun <<<'#!/bin/bash
echo "xcrun $*" >>"$FAKE/log"
[ "${*: -1}" != --show-sdk-version ] || { echo 27.0; exit; }
[ "$1" != vtool ] || { printf "    minos 14.0\n      sdk %s\n" "${SDK_MARK:-27.0}"; exit; }
[ "$2" != submit ] || echo "{\"id\": \"1\", \"status\": \"${APPLE:-Accepted}\"}"'
tool codesign <<<'#!/bin/bash
for last; do :; done; at="$last"; [ ! -d "$at" ] || at="$last/Contents/Info.plist.sig"
case "$1" in
--verify) grep -qa "^# signed" "$at" ;;
-d*) grep -a "^# signed" "$at" | tail -1 | tr "|" "\n" ;;
*) id=so.console.minihost stamp=""; echo "codesign $*" >>"$FAKE/log"
  while [ $# -gt 1 ]; do
    case "$1" in --identifier) id="$2" ;; --timestamp) stamp="|Timestamp=now" ;; esac; shift
  done
  printf "# signed|Identifier=%s|Info.plist=not bound|flags=(runtime)|Authority=Developer ID Application: Noa|TeamIdentifier=ABCDE12345%s\n" "$id" "$stamp" >>"$at"
  [ ! -d "$last" ] || cat "$at" >>"$last/Contents/MacOS/Mini Host" ;; # the app and its main program have one signature
esac'
tool plutil <<<'#!/usr/bin/env python3
import json, plistlib, sys
a = sys.argv[1:]
if a[0] == "-insert":
    d = plistlib.load(open(a[4], "rb")); d[a[1]] = a[3] if a[2] == "-string" else a[3] == "true"; plistlib.dump(d, open(a[4], "wb"))
elif a[0] == "-extract":
    print((json.load(sys.stdin) if a[-1] == "-" else plistlib.load(open(a[-1], "rb")))[a[1]])'
tool PlistBuddy <<<'#!/usr/bin/env python3
import plistlib, sys
v = plistlib.load(open(sys.argv[3], "rb"))[sys.argv[2].split(":")[1]]
print(str(v).lower() if isinstance(v, bool) else v)'
command -v shasum >/dev/null || tool shasum <<<'#!/bin/bash
shift 2; exec sha256sum "$@"'

# --- a repo like this one, with its origin ---
R="$T/repo"
mkdir -p "$R/app/docs/design" "$R/docs/ops" "$R/.changes" "$T/home/.config/minihost-release"
cp -R "$HERE" "$SRC/app/starter" "$R/app/"; cp "$SRC/app/.gitignore" "$R/app/"; rm -rf "$R/app/starter/released" "$R"/app/scripts/test-*.sh
cp -R "$SRC/scripts" "$SRC"/{VERSION,LICENSE,NOTICE,THIRD_PARTY_NOTICES.md} "$R/"; rm -rf "$R/scripts/tests" # they hold the made-up words
mkdir "$R/.repokit"; cp "$SRC/.repokit/run" "$R/.repokit/" # release-notes.sh starts Repokit with it
export REPOKIT_CACHE="${REPOKIT_CACHE:-${XDG_CACHE_HOME:-$HOME/.cache}/repokit}" # the copy of this machine, HOME is another one below
cp -R "$SRC/app/docs/design/AppIcon.icns" "$SRC/app/docs/design/signs" "$R/app/docs/design/"
cp "$SRC/docs/ops/mini-host.rb" "$R/docs/ops/"
printf '# Changelog\n\n## [Unreleased]\n' >"$R/CHANGELOG.md"; echo '- app: a map of the home of Noa.' >"$R/.changes/map.md"
sed -i.bak -e "s#/usr/libexec/PlistBuddy#PlistBuddy#" -e "s#^LIVE=.*#LIVE=\"$T/Applications/Mini Host.app\"#" "$R/app/scripts/build.sh"; rm "$R/app/scripts/build.sh.bak"
mkdir "$T/Applications"
# The disk image needs a real Mac, test-dmg.sh makes one. Here it is a file, made from the app that Apple saw.
cat >"$R/app/scripts/dmg/make.sh" <<'SH'
#!/bin/bash
[ -z "${NO_DMG:-}" ] && [ $# -eq 2 ] && [ -f "$1/Contents/Info.plist" ] && grep -q "stapler staple -q $1$" "$FAKE/log" && echo dmg >"$2"
SH
g() { git -C "$R" -c user.name=noa -c user.email=noa@example.com -c core.hooksPath=/dev/null -c commit.gpgsign=false -c tag.gpgsign=false "$@"; }
save() { g add -A && g commit -qm "$1" && g push -q origin HEAD:main; }
git init -q --bare "$T/origin"; g init -q -b main; g remote add origin "$T/origin"; save base
printf 'TEAM_ID=ABCDE12345\nNOTARY_PROFILE=secret-profile\n' >"$T/home/.config/minihost-release/local.sh"; chmod 600 "$T/home/.config/minihost-release/local.sh"

# release <name=value>... -- <flags>: OUTPUT and CODE
release() {
  local env=()
  while [ $# -gt 0 ] && [ "$1" != -- ]; do env+=("$1"); shift; done; shift
  : >"$LOG"
  OUTPUT="$(cd / && env HOME="$T/home" FAKE="$T" PATH="$BIN:$PATH" ${env[@]+"${env[@]}"} "$R/app/scripts/release.sh" "$@" 2>&1)"; CODE=$?
}
stops() { if [ "$CODE" -ne 0 ] && [[ "$OUTPUT" == *"$2"* ]]; then ok "$1"; else bad "$1" "exit $CODE: $OUTPUT"; fi; }
V="$(cat "$SRC/VERSION")"

# --- a dry run ---
release -- --dry-run --out "$T/one"
eq "a dry run ends well" "$CODE" 0
[ "$CODE" -eq 0 ] || echo "$OUTPUT"
eq "it leaves the files" "$(cd "$T/one" && LC_ALL=C bash -c "echo *")" "Mini-Host-$V-macos.zip Mini-Host-$V.dmg RELEASE-NOTES.md SHA256SUMS mini-host.rb starter-to-commit"
eq "it publishes nothing" "$(grep -c '^gh' "$LOG")" 0
[[ "$OUTPUT" == *"nothing is published"* ]] && ok "it says so" || bad "it says so" "$OUTPUT"
[[ "$OUTPUT" != *secret-profile* ]] && ok "no value of a setting is printed" || bad "no value of a setting is printed" "$OUTPUT"
grep -q "a map of the home of Noa" "$T/one/RELEASE-NOTES.md" && ok "the notes are the ones that wait" || bad "the notes are the ones that wait" "missing"
eq "the notes stay in .changes" "$(g status --porcelain)" ""
sum="$(awk 'NR == 1 { print $1 }' "$T/one/SHA256SUMS")"
eq "the cask has the version and the sum" "$(grep -cE "^  (version \"$V\"|sha256 \"$sum\")$" "$T/one/mini-host.rb")" 2
eq "Apple looks at the app and at the dmg" "$(grep -c 'notarytool submit' "$LOG")" 2
eq "each signature has the clock of Apple" "$(grep '^codesign' "$LOG" | grep -vc -- '--timestamp ')" 0
release NO_DMG=1 -- --out "$T/no-dmg"
{ [ "$CODE" -ne 0 ] && [ ! -e "$T/no-dmg" ]; } && ok "no disk image, no release" || bad "no disk image, no release" "exit $CODE"
release -- --out "$T/one"
stops "it writes over no folder" "is there already"

# --- the starter: the permissions of the jobs hang on its bytes ---
cp "$T/one/starter-to-commit" "$T/other-starter"
mkdir -p "$R/app/starter/released"; cp -p "$T/one/starter-to-commit" "$R/app/starter/released/minihost"; save starter
release -- --out "$T/two"
eq "the next release is built" "$CODE" 0
[ ! -e "$T/two/starter-to-commit" ] && ok "with the starter in git there is no new one" || bad "with the starter in git there is no new one" "there is"
eq "the released starter is not signed again" "$(grep -c 'minihost.starter' "$LOG")" 0
printf '#!/bin/bash\nexec "$@"\n' >"$R/app/starter/released/minihost"; save "another starter"
release -- --out "$T/no"
stops "a starter that had to be signed again stops" "not the released one, byte for byte"
g revert --no-edit HEAD >/dev/null && g push -q origin HEAD:main

# --- what stops a release ---
release MINIHOST_HOST_FILE=/etc/hosts --; stops "the facts of one Mac" "MINIHOST_HOST_FILE is set"
release SDK_MARK=14.0 -- --out "$T/no"; stops "a program that macOS would draw in an old look" "in an old look"
release "LEAK=$T/home/code" -- --out "$T/no"; stops "the home folder in a program" "stands in: ./Mini Host.app/Contents/MacOS/Mini Host"
printf 'Attic  Folder # a comment\nkumo\nNoa Home\nABCDE12345\nLantern\n' >"$T/words"
WORDS="MINIHOST_PRIVATE_WORDS=$T/words"
release "MINIHOST_PRIVATE_WORDS=$T/words" LEAK=tools/attic-folder/x -- --out "$T/no"; stops "a private word in a program" "a private word stands in ./Mini Host.app/Contents/MacOS/Mini Host"
[[ "$OUTPUT" != *[Aa]ttic* ]] && ok "the word itself is not printed" || bad "the word itself is not printed" "$OUTPUT"
release "MINIHOST_PRIVATE_WORDS=$T/words" -- --out "$T/words-ok"
[[ $CODE -eq 0 && "$OUTPUT" == *"looked for 4 private words, 1 are too short"* ]] && ok "the name and the team in the certificate are no private words" || bad "the name and the team in the certificate are no private words" "$OUTPUT"
release "$WORDS" LEAK=isLanternShown_glanterns -- --out "$T/inside"
eq "a word inside a longer word of a program" "$CODE" 0
[ "$CODE" -eq 0 ] || echo "$OUTPUT"
for leak in /Users/noa/lantern/x isLantern_x lanternShown Lantern2; do release "$WORDS" "LEAK=$leak" -- --out "$T/no"; stops "one free side is enough: $leak" "a private word stands in ./Mini Host.app/Contents/MacOS/Mini Host"; done
echo '- app: the glanterns.' >"$R/.changes/lamp.md"; save lamp
release "$WORDS" -- --out "$T/no"; stops "a text has no words by chance" ".changes/lamp.md:1: words"
g rm -q .changes/lamp.md; save "no lamp"
# In a Go program two texts stand side by side, so a word that is a whole text has letters on both sides. The source shows it.
mkdir -p "$R/cmd" "$R/docs/team"; printf 'package main\n\nvar names = []string{"seed", "lantern", "juniper"}\n' >"$R/cmd/names.go"; save names
release "$WORDS" LEAK=seedlanternjuniper -- --out "$T/no"; stops "a private word that is a whole text of the source" "cmd/names.go:3: words"
[[ "$OUTPUT" != *[Ll]antern* ]] && ok "the word of the source is not printed" || bad "the word of the source is not printed" "$OUTPUT"
printf 'package main\n\nfunc openLanternFolder() {}\n' >"$R/cmd/names.go"; save function
release "$WORDS" -- --out "$T/no"; stops "a private word in the name of a function" "cmd/names.go:3: words"
printf 'package main\n\nconst short = "kumo"\n' >"$R/cmd/names.go"; save short
release "$WORDS" -- --out "$T/no"; stops "a short private word in the source" "cmd/names.go:3: words"
g rm -q cmd/names.go; echo '* @lantern' >"$R/docs/team/OWNERS.md"; save owners
release "$WORDS" -- --out "$T/owners"; eq "the list of owners may name the owner" "$CODE" 0
g rm -q docs/team/OWNERS.md; save "no owners"
printf 'raise SystemExit(1)\n' >"$R/scripts/private-facts"; save crash
release "$WORDS" -- --out "$T/no"; stops "a search that ended without an answer" "the source could not be searched"
cp "$SRC/scripts/private-facts" "$R/scripts/"; save "the search again"
release MINIHOST_PRIVATE_WORDS=/none --; stops "a list of words that is not there" "cannot read the file that MINIHOST_PRIVATE_WORDS names"
echo '# none' >"$T/no-words"; release "MINIHOST_PRIVATE_WORDS=$T/no-words" -- --out "$T/no"; stops "an empty list of words" "the list of private words is empty"
release CLI_SAYS=9.9.9 -- --out "$T/no"; stops "a command line tool of another version" "says another version"
release APPLE=Invalid -- --out "$T/no"; stops "Apple says no" "did not accept submit.zip: Invalid"
release "GATE=no usable signature" -- --out "$T/no"; stops "Gatekeeper says no" "Gatekeeper does not take the app"
release TEAM_ID= MINIHOST_RELEASE_SETTINGS=/none --; stops "no team" "TEAM_ID is not set"
chmod 666 "$T/home/.config/minihost-release/local.sh"; release --; stops "settings that others may write" "others may write"
chmod 600 "$T/home/.config/minihost-release/local.sh"
touch "$R/new"; release --; stops "files that are not committed" "uncommitted files"
g add -A; g commit -qm "not pushed"; release --; stops "a commit that is not on main" "not on main"
release -- --not-main --out "$T/three"
[[ $CODE -eq 0 && "$OUTPUT" == *"NOT A RELEASE"* ]] && ok "--not-main tries it and says so" || bad "--not-main tries it and says so" "$OUTPUT"
release -- --publish --not-main; stops "--not-main publishes nothing" "a commit of main only"
g push -q origin HEAD:main

# --- publishing ---
release -- --publish; stops "no tag, no release" "no tag v$V"
g tag "v$V" HEAD~1; g push -q origin "v$V"
release -- --publish; stops "a tag on another commit" "on another commit"
printf '# Changelog\n\n## [%s] - 2026-12-27\n\n- app: the first one.\n' "$V" >"$R/CHANGELOG.md"; save notes
g tag -f "v$V" >/dev/null 2>&1; g push -qf origin "v$V"
HERE_AT="$(g rev-parse HEAD)" ELSE_AT="$(g rev-parse HEAD~1)" WITH="MINIHOST_PRIVATE_WORDS=$T/words"
release "$WITH" REPO=noa/other -- --publish; stops "no tag in the repo of the release" "no tag v$V in noa/other"
release "$WITH" REPO=noa/other "TAG_AT=$ELSE_AT" -- --publish; stops "the tag there is on another commit" "in noa/other is on another commit"
release "TAG_AT=$HERE_AT" -- --publish; stops "nothing goes out without the private words" "MINIHOST_PRIVATE_WORDS is not set"
release "$WITH" "TAG_AT=$HERE_AT $ELSE_AT" -- --publish --out "$T/moved"; stops "a tag that moved during the build" "is on another commit"
eq "and none of them made a release" "$(grep -c '^gh release create' "$LOG")" 0
release "$WITH" "TAG_AT=$HERE_AT" -- --publish --out "$T/four"
eq "with a tag, notes and a starter it goes out" "$CODE $(grep -c "^gh release create v$V " "$LOG")" "0 1"
eq "stopped releases left no files" "$([ -e "$T/no" ] && echo files)" ""

# --- build.sh ---
build() { (cd / && env HOME="$T/home" FAKE="$T" PATH="$BIN:$PATH" "$R/app/scripts/build.sh" "$@" 2>&1) || true; }
plist() { "$BIN/PlistBuddy" -c "Print :$1" "$T/app/Mini Host.app/Contents/Info.plist"; }
: >"$LOG"; build --new-starter --team ABCDE12345 --out "$T/app" >/dev/null
eq "Info.plist has the version of the file" "$(plist CFBundleShortVersionString)" "$V"
first="$(plist CFBundleVersion)"; sleep 1
eq "an everyday build asks no clock of Apple" "$(grep '^codesign' "$LOG" | grep -vc -- '--timestamp=none')" 0
build --new-starter --team ABCDE12345 --out "$T/app" >/dev/null
[[ "$first" =~ ^[0-9]{8}\.[0-9]{6}$ && "$(plist CFBundleVersion)" > "$first" ]] && ok "the build number grows" || bad "the build number grows" "$first, then $(plist CFBundleVersion)"
for flag in "--config-path x" "--old-bundle-id com.noa.old" "--identity -" "--bundle-id com.noa.other"; do
  # shellcheck disable=SC2086 # two words
  [[ "$(build --release --new-starter --team ABCDE12345 $flag)" == *"--release "* ]] && ok "--release refuses $flag" || bad "--release refuses $flag" "it went on"
done
[[ "$(build --release --team ABCDE12345)" == *"never the one that is installed here"* ]] && ok "--release takes no installed starter" || bad "--release takes no installed starter" "it went on"

# --- the file with the facts of one Mac ---
facts() { (cd / && env "$@" bash -c '. "$0"; echo "[$HOST_FILE] ${FACT:-none}"' "$SRC/app/scripts/host-file.sh" 2>&1) || true; }
[[ "$(facts -u MINIHOST_HOST_FILE)" == *"no host file"*"[] none" ]] && ok "no file beside the repo is run" || bad "no file beside the repo is run" "$(facts -u MINIHOST_HOST_FILE)"
echo 'FACT=read' >"$T/facts.conf"; chmod 600 "$T/facts.conf"
eq "a file that is named is read" "$(facts "MINIHOST_HOST_FILE=$T/facts.conf")" "[$T/facts.conf] read"

# --- the cask: each folder in the home that the code writes ---
places="$(cd "$SRC" && { grep -rhoE '\.(local/state|config)/minihost(-app)?' app/Sources internal --include='*.swift' --include='*.go'
  grep -rhoE '"\.local", "state", "minihost[a-z-]*"' internal cmd --include='*.go' | tr -d '", ' | sed 's#localstate#local/state/#'; } | sort -u)"
for place in $places "Library/Application Support/Mini Host" "Library/Preferences/so.console.minihost.plist"; do
  grep -qF "\"~/$place\"" "$SRC/docs/ops/mini-host.rb" && ok "zap knows ~/$place" || bad "zap knows ~/$place" "missing"
done
echo "PASS=$PASS FAIL=$FAIL"
[ "$FAIL" -eq 0 ]
