#!/bin/sh
# Mini Host, look.sh for a Mac, version 1. It only reads.
# The key of Mini Host can run this file and nothing else.
# It takes no words from outside, and it never reads what a program was started with.
PATH=/usr/bin:/bin:/usr/sbin:/sbin
LC_ALL=C
export PATH LC_ALL
echo "look.sh 1 $(cksum < "$0")"

# What looks like a password becomes ***, before it leaves this machine.
mask() {
  w='[[:alnum:]_-]*(pass|pwd|secret|token|key|auth|credential)[[:alnum:]_-]*'
  v="(\"[^\"]*\"|'[^']*'|[^[:space:]]+)"
  sed -E -e "s#://[^[:space:]]*@#://***@#g" \
    -e "s/(bearer|basic)[[:space:]]+$v/\1 ***/Ig" \
    -e "s/(${w}[\"']?[[:space:]]*[=:][[:space:]]*)$v/\1***/Ig" \
    -e "s/(--?${w}[[:space:]]+)$v/\1***/Ig" \
    -e "s/([[:space:]](-u|--user)[[:space:]=]*[^[:space:]:]+:)$v/\1***/g" \
    -e "s/([[:space:]]-p)$v/\1***/g" -e "s/[[:alnum:]]{24,}/***/g"
}

# The jobs of this user: when each one starts, and how it ended. The rest of what launchctl says stays here.
jobs_of_this_user() {
  for file in "$HOME"/Library/LaunchAgents/*.plist; do
    label=$(plutil -extract Label raw -o - "$file") || continue
    echo "-- $label"
    plutil -convert xml1 -o - "$file" | grep -oE '<key>Start(Calendar)?Interval</key>'
    { launchctl print "gui/$(id -u)/$label" || launchctl print "user/$(id -u)/$label"; } |
      grep -E '^[[:blank:]](state|runs|pid|last exit code) = '
  done
}

look() {
  echo "== machine"
  echo "os macOS $(sw_vers -productVersion)"
  echo "cores $(sysctl -n hw.ncpu)"
  echo "memory $(sysctl -n hw.memsize)"
  echo "boot $(sysctl -n kern.boottime)"
  echo "now $(date +%s)"
  echo "== memory"; vm_stat
  echo "== cpu"; top -l 2 -n 0 -s 1 | grep '^CPU usage'
  echo "== disks"; df -kP | awk '$1 ~ "^/dev/" && ($6 == "/" || $6 ~ "^/Volumes/") { $1 = ""; print }'
  echo "== jobs"; jobs_of_this_user
  echo "== processes"; ps -axo pid=,ppid=,pcpu=,rss=,comm=
  echo "== ports"; lsof -nP -iTCP -sTCP:LISTEN -Fpn
  echo "== end"
}
look 2>/dev/null </dev/null | mask | head -c 400000
