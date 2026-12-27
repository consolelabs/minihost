#!/bin/bash
# release.sh: the download of Mini Host for other people. It builds one commit of main, signs it with a Developer ID,
# lets Apple check it (notarize), and makes a zip, a dmg, their sums, the notes and the cask. Maintainers only.
#
#   app/scripts/release.sh              do all that and stop with the files in a folder. Nothing is published
#   app/scripts/release.sh --dry-run    the same, said out loud
#   app/scripts/release.sh --not-main   the same from a commit that is not on main yet, to try a change
#   app/scripts/release.sh --publish    and make the GitHub release. Wants the tag v<VERSION> on this commit, its notes in
#                                       CHANGELOG.md, and the starter in git, see "The starter" in docs/team/release.md
#   --out DIR                           the folder for the files, not there yet (default: app/.build/release/<version>-<time>)
#
# Settings, from the environment or from ~/.config/minihost-release/local.sh (MINIHOST_RELEASE_SETTINGS names another file).
# Only names stand here, a value is never printed:
#   TEAM_ID                 the team at Apple. SIGN_ID names its certificate, else the one in the keychain is found
#   NOTARY_PROFILE          a keychain profile of notarytool, or
#   NOTARY_KEY (a .p8 file), NOTARY_KEY_ID, NOTARY_ISSUER    an API key, or
#   OP_VAULT, ASC_OP_ITEM   the 1Password item with "Key ID", "Issuer ID" and "Private Key (.p8 PEM)"
#   MINIHOST_PRIVATE_WORDS  a file with words that must not stand in a release, one on each line. --publish wants it
#   REPO                    where the release goes, default consolelabs/minihost
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/../.." && pwd -P)"
die() { echo "release: $*" >&2; exit 1; }
step() { echo "== $(date -u +%H:%M:%S) $*"; }
# Take the text first, then look: "cmd | grep -q" can fail on a good answer under pipefail.
has() { grep -qF -- "$2" <<<"$1"; }

PUBLISH=0 DRY=0 NOT_MAIN=0 OUT=""
while [ $# -gt 0 ]; do
  case "$1" in
    --dry-run) DRY=1; shift ;;
    --publish) PUBLISH=1; shift ;;
    --not-main) NOT_MAIN=1; shift ;;
    --out) OUT="${2:?--out needs a folder}"; shift 2 ;;
    -h | --help) awk 'NR > 1 && /^#/ { sub(/^# ?/, ""); print; next } NR > 1 { exit }' "$0"; exit 0 ;;
    *) echo "release: unknown flag: $1" >&2; exit 64 ;;
  esac
done
case "$OUT" in "" | /*) ;; *) OUT="$PWD/$OUT" ;; esac
[ $((DRY + PUBLISH)) -lt 2 ] || die "--dry-run and --publish do not go together"
[ $((NOT_MAIN + PUBLISH)) -lt 2 ] || die "--publish takes a commit of main only"

SETTINGS="${MINIHOST_RELEASE_SETTINGS:-$HOME/.config/minihost-release/local.sh}"
if [ -f "$SETTINGS" ]; then # it runs as bash, so nobody else may write it
  [ -O "$SETTINGS" ] && [ -z "$(find -L "$SETTINGS" -prune \( -perm -020 -o -perm -002 \))" ] || die "others may write the settings file, or own it: $SETTINGS"
  # shellcheck source=/dev/null
  . "$SETTINGS"
fi
REPO="${REPO:-consolelabs/minihost}"
[ -z "${MINIHOST_HOST_FILE:-}" ] || die "MINIHOST_HOST_FILE is set. It holds the facts of one Mac, and a release has none"
unset MINIHOST_OLD_BUNDLE_ID MINIHOST_BUILT_IN_CONFIG MINIHOST_TEAM

step "the commit"
cd "$ROOT"
VERSION="$(cat VERSION)"
[[ "$VERSION" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || die "VERSION wants three numbers: $VERSION"
TAG="v$VERSION"
[ -z "$(git status --porcelain)" ] || die "uncommitted files, commit first"
HEAD_SHA="$(git rev-parse HEAD)"
git fetch -q origin main
if ! git merge-base --is-ancestor "$HEAD_SHA" FETCH_HEAD; then
  [ "$NOT_MAIN" -eq 1 ] || die "this commit is not on main of origin. --not-main tries it all the same, and publishes nothing"
  echo "release: NOT A RELEASE: ${HEAD_SHA:0:9} is not on main"
fi
# The commit of the tag in REPO, which need not be origin. gh prints the text of an error too, so ask how it ended.
tag_in_repo() {
  local at
  at="$(gh api "repos/$REPO/commits/tags/$TAG" --jq .sha 2>/dev/null)" || die "no tag $TAG in $REPO"
  [ "$at" = "$HEAD_SHA" ] || die "the tag $TAG in $REPO is on another commit: ${at:0:9}"
}
WORDS="${MINIHOST_PRIVATE_WORDS:-}"
[ -z "$WORDS" ] || { [ -f "$WORDS" ] && [ -r "$WORDS" ]; } || die "cannot read the file that MINIHOST_PRIVATE_WORDS names"
STARTER="$ROOT/app/starter/released/minihost" # the bytes that every release carries, once the first one made them
if [ "$PUBLISH" -eq 1 ]; then
  tagged="$(git ls-remote --tags origin "refs/tags/$TAG" "refs/tags/$TAG^{}" | awk 'END { print $1 }')" # the last line is the commit of an annotated tag
  [ -n "$tagged" ] || die "no tag $TAG on origin. A maintainer tags the merged release commit first"
  [ "$tagged" = "$HEAD_SHA" ] || die "the tag $TAG is on another commit: ${tagged:0:9}"
  tag_in_repo
  [ -n "$WORDS" ] || die "MINIHOST_PRIVATE_WORDS is not set. Nothing goes out before the private words were looked for"
  [ -f "$STARTER" ] || die "app/starter/released/minihost is not in git. Without it the next release would take the permissions of the jobs away"
  ! gh release view "$TAG" --repo "$REPO" >/dev/null 2>&1 || die "the release $TAG is there already"
fi
if ! NOTES="$(bash scripts/release-notes.sh "$VERSION" 2>/dev/null)"; then
  [ "$PUBLISH" -eq 0 ] || die "CHANGELOG.md has no notes for $VERSION"
  NOTES="$(bash scripts/release-notes.sh Unreleased)" || die "no notes: CHANGELOG.md and .changes/ have none"
  echo "release: CHANGELOG.md has no $VERSION yet, so the notes are those that wait in .changes/"
fi

WORK="$(mktemp -d /tmp/minihost-release.XXXXXX)" # not TMPDIR, whose name belongs to one user
chmod 700 "$WORK"
trap 'rm -rf "$WORK"' EXIT

step "the certificate and the key of Apple"
[[ "${TEAM_ID:-}" =~ ^[A-Z0-9]{10}$ ]] || die "TEAM_ID is not set (10 capital letters and digits), see --help"
[ -n "${SIGN_ID:-}" ] || SIGN_ID="$(security find-identity -v -p codesigning | sed -nE "s/.*\"(Developer ID Application: .*\($TEAM_ID\))\".*/\1/p" | awk 'NR == 1')"
[ -n "$SIGN_ID" ] || die "no Developer ID Application of that team in the keychain"
if [ -z "${NOTARY_KEY:-}${NOTARY_PROFILE:-}" ]; then
  [ -n "${OP_VAULT:-}" ] && [ -n "${ASC_OP_ITEM:-}" ] || die "no key for Apple: set NOTARY_PROFILE, or NOTARY_KEY, or OP_VAULT and ASC_OP_ITEM, see --help"
  id="$(op item list --vault "$OP_VAULT" --format json | jq -r --arg t "$ASC_OP_ITEM" 'map(select(.title | endswith($t))) | if length == 1 then .[0].id else empty end')"
  [ -n "$id" ] || die "OP_VAULT holds no item, or more than one, that ends with ASC_OP_ITEM"
  (umask 077 && op item get "$id" --vault "$OP_VAULT" --format json >"$WORK/item.json")
  field() { jq -r --arg l "$1" '.fields[] | select(.label == $l) | .value // empty' "$WORK/item.json"; }
  NOTARY_KEY="$WORK/notary.p8" NOTARY_KEY_ID="$(field "Key ID")" NOTARY_ISSUER="$(field "Issuer ID")"
  (umask 077 && field "Private Key (.p8 PEM)" >"$NOTARY_KEY")
  rm -f "$WORK/item.json"
fi
if [ -n "${NOTARY_KEY:-}" ]; then
  [ -s "$NOTARY_KEY" ] && [ -n "${NOTARY_KEY_ID:-}" ] && [ -n "${NOTARY_ISSUER:-}" ] || die "NOTARY_KEY needs its file, NOTARY_KEY_ID and NOTARY_ISSUER"
  AUTH=(--key "$NOTARY_KEY" --key-id "$NOTARY_KEY_ID" --issuer "$NOTARY_ISSUER")
else
  AUTH=(--keychain-profile "$NOTARY_PROFILE")
fi
xcrun notarytool history "${AUTH[@]}" >/dev/null 2>&1 || die "Apple does not take the notary key"

step "build ${HEAD_SHA:0:9}, version $VERSION"
# A clone of its own: no left-over file gets in, no host file stands beside it, and its folder says nothing about this Mac.
git clone -q --no-hardlinks "$ROOT" "$WORK/src"
git -C "$WORK/src" checkout -q --detach "$HEAD_SHA"
# No private word in the source. There a word is never there by chance, so each hit counts, also one inside a name of the code.
# The login of the owner is public: only the list of owners and kit.toml name it. The signature of the starter names the certificate,
# and the search of the app below looks at the same bytes.
if [ -n "$WORDS" ]; then
  code=0; found="$(python3 "$WORK/src/scripts/private-facts" --words "$WORDS")" || code=$?
  { [ "$code" -le 1 ] && grep -qE '^private-facts: [0-9]+ files,' <<<"$found"; } || die "the source could not be searched for private words, or the list of private words is empty"
  found="$(grep -E '(: words$|hits of the rule words,)' <<<"$found" | grep -vE '^(docs/team/OWNERS\.md|kit\.toml|app/starter/released/minihost):' || true)"
  [ -z "$found" ] || { printf '%s\n' "$found" >&2; die "a private word stands in the source, see above"; }
fi
if [ -f "$STARTER" ]; then FROM=(--starter "$WORK/src/app/starter/released/minihost"); else FROM=(--new-starter); fi
"$WORK/src/app/scripts/build.sh" --release --public-source --identity "$SIGN_ID" --team "$TEAM_ID" --out "$WORK/app" "${FROM[@]}" >/dev/null
APP="$WORK/app/Mini Host.app"
[ -d "$APP" ] || die "the build gave no app"

step "look at the app"
[ "$(plutil -extract CFBundleShortVersionString raw -o - "$APP/Contents/Info.plist")" = "$VERSION" ] || die "Info.plist has another version"
says="$(cd / && "$APP/Contents/Helpers/minihost-cli" version)"
has "$says" "(release $VERSION)" || die "the command line tool says another version: $says"
if has "$says" "-modified" || has "$says" "unknown"; then die "the command line tool does not name a clean commit: $says"; fi
codesign --verify --deep --strict "$APP" || die "the signature of the app is not valid"
for part in "" "/Contents/Helpers/minihost-cli" "/Contents/MacOS/minihost"; do
  info="$(codesign -dvv "$APP$part" 2>&1)"
  for want in "Authority=Developer ID Application" "TeamIdentifier=$TEAM_ID" "(runtime)" "Timestamp="; do
    has "$info" "$want" || die "the signature of ${part:-the app} has no $want"
  done
done
if [ -f "$STARTER" ]; then
  cmp -s "$STARTER" "$APP/Contents/MacOS/minihost" || die "the starter is not the released one, byte for byte: an update would take the permissions of the jobs away"
fi
# Nothing of this Mac: not the home folder, not the folder of the repo, not the name of the Mac in the network.
for word in "$HOME" "$ROOT" "/Users/$(id -un)/" "$(hostname -s).local"; do
  found="$(cd "$WORK/app" && LC_ALL=C grep -rlaF -- "$word" . || true)"
  [ -z "$found" ] || die "a path or the name of this Mac stands in: $found"
done
# And no private word, in the app and in the notes. It names the file and never the word. The format is that of scripts/private-facts.
# A word of less than 5 signs is not looked for: in a program it is there by chance. The name and the team in the certificate are public.
# For the same reason a word of one part does not count in a program when a letter stands directly on both sides. One free side is enough.
# Go puts its texts side by side, so such a word can be a whole text of ours: the search of the source above finds that one.
if [ -n "$WORDS" ]; then
  printf '%s\n' "$NOTES" >"$WORK/app/RELEASE-NOTES.md"
  name="${SIGN_ID#Developer ID Application: }"
  (cd "$WORK/app" && python3 -I - "$WORDS" "${name% (*}" "$TEAM_ID") <<'PY' || die "a private word stands in a file above, or the words cannot be read"
import os, re, sys
lines = open(sys.argv[1], encoding="utf-8-sig").read().splitlines()
words = {line.split("#")[0].strip().lower() for line in lines} - {""}
if not words:
    sys.exit("release: the list of private words is empty")
long = sorted(word for word in words if len(word) >= 5)
rule = {word: rb"[ -/:-@\[-`{-~]{0,3}".join(re.escape(part.encode()) for part in word.split()) for word in long}
in_text = [re.compile(r) for r in rule.values()]
in_program = [re.compile(r if len(word.split()) > 1 else rb"(?<![a-z])%b|%b(?![a-z])" % (r, r)) for word, r in rule.items()]
hit = False
for folder, _, names in os.walk("."):
    for path in (os.path.join(folder, name) for name in names):
        data = os.fsencode(path) + b"\n" + open(path, "rb").read()
        rules = in_program if b"\0" in data else in_text
        for public in sys.argv[2:]:
            data = data.replace(public.encode() or b"\0", b"\0")
        wide = b"\n".join(run.replace(b"\0", b"") for run in re.findall(rb"(?:[\x20-\x7e]\0){4,}", data))
        text = (data + b"\n" + wide).decode("utf-8", "replace").lower().encode()
        if any(rule.search(text) for rule in rules):
            hit = True
            print("release: a private word stands in", path, file=sys.stderr)
print(f"release: looked for {len(long)} private words, {len(words) - len(long)} are too short for a program")
sys.exit(hit)
PY
fi

# notarize <file>: Apple looks at it. The log of a refusal has paths of the app only.
notarize() {
  local answer status id
  answer="$(xcrun notarytool submit "$1" "${AUTH[@]}" --wait --timeout 45m --output-format json)" || true
  status="$(plutil -extract status raw -o - - <<<"$answer" 2>/dev/null || true)"
  [ "$status" != "Accepted" ] || return 0
  id="$(plutil -extract id raw -o - - <<<"$answer" 2>/dev/null || true)"
  [ -z "$id" ] || xcrun notarytool log "$id" "${AUTH[@]}" >&2 || true
  die "Apple did not accept $(basename "$1"): ${status:-no answer}"
}
step "Apple looks at the app"
ditto -c -k --keepParent "$APP" "$WORK/submit.zip"
notarize "$WORK/submit.zip"
xcrun stapler staple -q "$APP"
has "$(spctl -a -vv -t exec "$APP" 2>&1 || true)" "source=Notarized Developer ID" || die "Gatekeeper does not take the app"

step "zip and dmg"
FILES="$WORK/files" ZIP="Mini-Host-$VERSION-macos.zip" DMG="Mini-Host-$VERSION.dmg"
mkdir "$FILES" "$WORK/dmg"
ditto -c -k --keepParent "$APP" "$FILES/$ZIP"
ditto "$APP" "$WORK/dmg/Mini Host.app"
ln -s /Applications "$WORK/dmg/Applications"
hdiutil create -volname "Mini Host" -srcfolder "$WORK/dmg" -fs HFS+ -format ULMO "$FILES/$DMG" >/dev/null
codesign --force --sign "$SIGN_ID" --timestamp "$FILES/$DMG"
notarize "$FILES/$DMG"
xcrun stapler staple -q "$FILES/$DMG"
has "$(spctl -a -vv -t open --context context:primary-signature "$FILES/$DMG" 2>&1 || true)" "source=Notarized Developer ID" || die "Gatekeeper does not take the dmg"

step "sums, notes and cask"
(cd "$FILES" && shasum -a 256 "$ZIP" "$DMG" >SHA256SUMS)
SHA="$(awk 'NR == 1 { print $1 }' "$FILES/SHA256SUMS")"
# shellcheck disable=SC2016 # the marks of Markdown, no command
printf '%s\n\n```\n%s\n```\n' "$NOTES" "$(cat "$FILES/SHA256SUMS")" >"$FILES/RELEASE-NOTES.md"
sed -E -e "s/^(  version )\"[^\"]*\"/\\1\"$VERSION\"/" -e "s/^(  sha256 ).*/\\1\"$SHA\"/" docs/ops/mini-host.rb >"$FILES/mini-host.rb"
[ -f "$STARTER" ] || cp -p "$APP/Contents/MacOS/minihost" "$FILES/starter-to-commit"
OUT="${OUT:-$ROOT/app/.build/release/$VERSION-$(date -u +%Y%m%d.%H%M%S)}"
[ ! -e "$OUT" ] || die "$OUT is there already, name another folder with --out"
mkdir -p "$(dirname "$OUT")"
mv "$FILES" "$OUT"
(cd "$OUT" && shasum -a 256 -c SHA256SUMS)
echo "release: the files are in $OUT"
if [ ! -f "$STARTER" ]; then
  echo "release: this build has a NEW starter. Before the first release commit it, and never change it again:"
  echo "         mkdir -p app/starter/released && cp -p '$OUT/starter-to-commit' app/starter/released/minihost"
fi
if [ "$PUBLISH" -eq 0 ]; then
  echo "release: nothing is published, no tag, no GitHub release, no cask"
  exit 0
fi

step "publish $TAG"
tag_in_repo # Apple can take an hour, and a tag can move
gh release create "$TAG" "$OUT/$ZIP" "$OUT/$DMG" "$OUT/SHA256SUMS" --repo "$REPO" --verify-tag --title "Mini Host $VERSION" --notes-file "$OUT/RELEASE-NOTES.md"
echo "release: $TAG is out. The cask for the tap: $OUT/mini-host.rb"
