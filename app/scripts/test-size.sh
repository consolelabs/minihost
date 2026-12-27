#!/bin/bash
# The size limit of build.sh: an app as large as the limit is built, one byte less is red. Small made-up binaries, no Swift and no Go build.
set -euo pipefail

HERE="$(cd "$(dirname "$0")" && pwd)"
SANDBOX="$(mktemp -d "${TMPDIR:-/tmp}/test-size.XXXXXX")"
trap 'rm -rf "$SANDBOX"' EXIT
touch "$SANDBOX/no-facts.conf"; export MINIHOST_HOST_FILE="$SANDBOX/no-facts.conf" # no fact of this Mac

cc -arch arm64 "$HERE/../starter/main.c" -o "$SANDBOX/minihost"
echo 'int main(void) { return 0; }' > "$SANDBOX/bin.c"; cc -arch arm64 "$SANDBOX/bin.c" -o "$SANDBOX/bin"
sized() { "$HERE/build.sh" --out "$SANDBOX/out" --starter "$SANDBOX/minihost" --binary "$SANDBOX/bin" --cli-binary "$SANDBOX/bin" --identity - --max-size "$1" 2>&1 && echo BUILT || true; }
want() { if [[ "$2" == *"$3"* ]]; then echo "ok $1"; else echo "FAIL $1: $2"; exit 1; fi; }

REAL="$(sized 999999999 | sed -n 's/^build.sh: size: \([0-9]*\) bytes.*/\1/p')"
want "the size is that of all files" "=$REAL=" "=$(find "$SANDBOX/out/Mini Host.app" -type f -exec cat {} + | wc -c | tr -d ' ')="
want "as large as the limit" "$(sized "$REAL")" BUILT
OUT="$(sized $((REAL - 1)))"
want "one byte over the limit" "$OUT" "is 1 bytes over its limit"
[[ "$OUT" != *BUILT* ]] || { echo "FAIL one byte over the limit was built"; exit 1; }
want "a red gate leaves no app, not even an older one" "=$(ls -A "$SANDBOX/out")=" "=="
for limit in 14MB 08 0900 0 ""; do want "the limit '$limit' is refused" "$(sized "$limit")" "number of bytes"; done
