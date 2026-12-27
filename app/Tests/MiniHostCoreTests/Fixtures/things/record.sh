#!/usr/bin/env bash
# Records the answers here with the real CLI, on Linux, as root: ./record.sh
# The Mac is made up: noa-mac.txt holds what its commands print, the rest is in cmd/minihost/things_test.go.
# "unshare -n" takes the network away, so nothing of the machine that records gets in.
set -euo pipefail
export MINIHOST_TESTENV=1 # internal/testenv keeps the environment that this script chooses
here="$(cd "$(dirname "$0")" && pwd)"
cd "$here/../../../../.."
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
go test -c -o "$tmp/minihost" ./cmd/minihost
mkdir -p "$tmp/home/.lima/work"
echo "memory: 4GiB" >"$tmp/home/.lima/work/lima.yaml"
grep -v -e _smb -e studio-mini.local -e attic.local -e '192.0.2.[24][04]' "$here/noa-mac.txt" >"$tmp/alone.txt"

say() { # <file> <reader or all> [FAKE_<command>=...]
  local file="$1" only="$2"
  shift 2
  [ "$only" = all ] && only=ports,found,inside,copies,use
  (env -C "$tmp" HOME="$tmp/home" FAKE_ANSWERS="$here/noa-mac.txt" "$@" unshare -n "$tmp/minihost" things --json --only "$only" || [ $? = 4 ]) |
    jq -c . >"$here/$file.json"
}
say all all
(cd "$tmp" && HOME="$tmp/home" unshare -n ./minihost things --json --timeout 1ns || [ $? = 4 ]) | jq -c . >"$here/readers.json" # only the names
for reader in ports found inside copies use; do say "$reader" "$reader"; done
say alone found FAKE_ANSWERS="$tmp/alone.txt"
say crashed ports FAKE_lsof=panic
say mixed ports,copies FAKE_lsof=panic
say stopped inside FAKE_pmset=stop
