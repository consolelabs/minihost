#!/bin/sh
# Mini Host, look.sh for Linux, version 1. It only reads.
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

# How long the processors worked so far: all of them, then each program by its number.
work() {
  head -n 1 /proc/stat
  cat /proc/[0-9]*/stat | sed 's/(.*)/()/' | awk '{ print $1, $14 + $15 }'
}

look() {
  echo "== machine"
  grep '^PRETTY_NAME=' /etc/os-release
  echo "cores $(grep -c '^cpu[0-9]' /proc/stat)"
  echo "uptime $(cat /proc/uptime)"
  echo "== memory"; grep -E '^(MemTotal|MemAvailable):' /proc/meminfo
  echo "== cpu"; work; sleep 1; echo "-- later"; work
  echo "== disks"; df -kP | awk '$1 ~ "^/dev/" || $6 == "/" { $1 = ""; print }'
  echo "== services and timers"
  systemctl show '*.service' '*.timer' \
    -p Id,Type,ActiveState,SubState,Result,MainPID,ExecMainStatus \
    -p ExecMainStartTimestamp,FragmentPath,TriggeredBy
  echo "== processes"; ps -eo pid=,ppid=,rss=,comm=
  echo "== ports"; ss -Hltnp | awk '{ print $4, $6 }'
  echo "== end"
}
look 2>/dev/null </dev/null | mask | head -c 400000
