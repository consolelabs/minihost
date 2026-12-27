#!/bin/bash
# Tests of app/starter/main.c, on Linux and on a Mac. With a path it tests that starter instead: test-starter.sh [STARTER]
set -uo pipefail
SRC="$(cd "$(dirname "$0")/.." && pwd)/starter/main.c"
T="$(mktemp -d "${TMPDIR:-/tmp}/test-starter.XXXXXX")"
trap 'rm -rf "$T"' EXIT
PASS=0 FAIL=0
eq() { if [ "$2" = "$3" ]; then PASS=$((PASS + 1)); echo "  ok   $1"; else FAIL=$((FAIL + 1)); echo "  FAIL $1: got '$2', want '$3'"; fi; }

S="${1:-$T/starter}"
if [ $# -eq 0 ]; then
  eq "compiles without a warning" "$(cc -std=c99 -D_POSIX_C_SOURCE=200809L -pedantic -Wall -Wextra -Werror -Os "$SRC" -o "$S" 2>&1; echo $?)" 0
fi

printf '#!/bin/bash\nprintf "<%%s>" "$0" "$@"\n' > "$T/args"
printf '#!/bin/bash\necho "$$"\nkill -TERM "$$"\n' > "$T/term"
printf 'echo a shell ran me\n' > "$T/no-program"
cp "$T/args" "$T/no-right"
mkdir "$T/folder"
chmod 755 "$T/args" "$T/term" "$T/no-program"
chmod 644 "$T/no-right"

NL=$'two\nlines\n'
eq "hands on blanks, line ends, an empty one and stars" "$("$S" "$T/args" "a  b" "$NL" "" '*' '$HOME' --flag; echo .)" "<$T/args><a  b><$NL><><*><\$HOME><--flag>."
# shellcheck disable=SC2209 # the word env, not the program
eq "hands on stdin and the environment" "$(echo in | WORD=env "$S" /bin/sh -c 'read -r x; echo "$x $WORD"')" "in env"
for code in 0 1 42 255; do "$S" /bin/sh -c "exit $code"; eq "hands on exit code $code" $? "$code"; done
"$S" "$T/term" > "$T/pid" 2>/dev/null & PID=$!
wait "$PID" 2>/dev/null; eq "a signal ends it like the program" $? 143
eq "the program has the pid of the starter" "$(cat "$T/pid")" "$PID"

# <name> <exit code> <word in the one line> <arguments>: it does not start.
refuses() {
  local name="$1" want="$2" word="$3" out code; shift 3
  out="$(cd "$T" && PATH="$T:$PATH" "$S" "$@" 2>&1 >"$T/stdout"; echo "exit $?")"; code="${out##*exit }"; out="${out%exit *}"
  eq "$name: exit code" "$code" "$want"
  case "$out" in "minihost starter: "*"$word"*) out="one line, $(printf %s "$out" | wc -l | tr -d ' ')" ;; esac
  eq "$name: one clear line" "$out" "one line, 1"
  eq "$name: nothing on stdout" "$(cat "$T/stdout")" ""
}
refuses "no argument" 64 "absolute path"
refuses "an empty path" 64 "absolute path" "" x
refuses "a relative path" 64 "absolute path" ./args x
refuses "a name in PATH" 64 "absolute path" args x
refuses "a folder" 126 "$T/folder" "$T/folder"
refuses "a file without the right to run" 126 "$T/no-right" "$T/no-right"
refuses "a file that is not there" 127 "$T/gone" "$T/gone"
refuses "a text without #! runs in no shell" 126 "$T/no-program" "$T/no-program"

echo "PASS=$PASS FAIL=$FAIL"
[ "$FAIL" -eq 0 ]
