# shellcheck shell=bash disable=SC1090,SC2034
# Sourced by build.sh and install.sh: reads the facts of one Mac from the file that MINIHOST_HOST_FILE names, and from no other.
# Without it the flags give them. It runs as bash, so nobody else may be able to write it.
HOST_FILE="${MINIHOST_HOST_FILE:-}"
case "$HOST_FILE" in "" | */*) ;; *) HOST_FILE="./$HOST_FILE" ;; esac # else bash would look for it in PATH
if [ -z "$HOST_FILE" ]; then
  case " $* " in *" --release "*) ;; *) echo "${0##*/}: no host file, so only the flags say what is special on this Mac. MINIHOST_HOST_FILE names one" >&2 ;; esac
elif [ -e "$HOST_FILE" ] || [ -L "$HOST_FILE" ]; then
  if [ ! -f "$HOST_FILE" ] || [ ! -r "$HOST_FILE" ]; then echo "${0##*/}: cannot read the host file: $HOST_FILE" >&2; exit 1; fi
  [ -O "$HOST_FILE" ] || { echo "${0##*/}: the host file belongs to another user: $HOST_FILE" >&2; exit 1; }
  # -L: the file behind a link counts, not the link.
  writable="$(find -L "$HOST_FILE" -prune \( -perm -020 -o -perm -002 \))" || { echo "${0##*/}: cannot tell who may write the host file: $HOST_FILE" >&2; exit 1; }
  [ -z "$writable" ] || { echo "${0##*/}: others may write the host file, run: chmod go-w '$HOST_FILE'" >&2; exit 1; }
  . "$HOST_FILE"
else
  echo "${0##*/}: MINIHOST_HOST_FILE not found: $HOST_FILE" >&2; exit 1
fi
# A team id of Apple: 10 capital letters and digits. An empty word is none.
is_team() { [[ "$1" =~ ^[A-Z0-9]{10}$ ]]; }

# What another starter costs. build.sh and install.sh say it.
STARTER_COST="each job that gets this starter needs its permissions again, and some, such as Full Disk Access, are lost without a question"
# Has this app a starter? 0 yes, 1 no, 2 nobody can tell: the app or a folder on the way cannot be read.
has_starter() {
  if [ -e "$1/Contents/MacOS/minihost" ] || [ -L "$1/Contents/MacOS/minihost" ]; then return 0; fi
  can_list "$(dirname "$1")" || return 2
  if [ ! -e "$1" ] && [ ! -L "$1" ]; then return 1; fi
  can_list "$1/Contents/MacOS" || return 2
  return 1
}
can_list() { [ -d "$1" ] && [ -x "$1" ] && ls "$1/" >/dev/null 2>&1; }
