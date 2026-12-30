# Mini Host runs this once on the other machine, over the connection that the person opened.
# It is one function, so a connection that breaks in the middle of the text runs nothing.
# Mini Host fills in the two scripts, and the public half of its key.
mini_host_install() {
  set -eu
  umask 077
  LC_ALL=C # each byte of the file of somebody else stays as it is
  export LC_ALL
  cd "$HOME"
  keys=.ssh/authorized_keys
  # Sorting out a link is for the person: it can lead to a file that many machines share.
  if [ -L "$keys" ] || [ -L .minihost ]; then echo "minihost stop link"; exit 3; fi
  case $(uname -s) in
  Darwin) kind=mac ;;
  Linux) kind=linux ;;
  *) echo "minihost stop kind"; exit 3 ;;
  esac
  echo "minihost kind $kind"

  mkdir -p .minihost .ssh
  chmod 700 .minihost
  chmod go-w .ssh
  if [ "$kind" = mac ]; then
    cat > .minihost/look.sh.new <<'MINI_HOST_LOOK_MAC'
@MAC@
MINI_HOST_LOOK_MAC
  else
    cat > .minihost/look.sh.new <<'MINI_HOST_LOOK_LINUX'
@LINUX@
MINI_HOST_LOOK_LINUX
  fi
  chmod 600 .minihost/look.sh.new
  mv -f .minihost/look.sh.new .minihost/look.sh

  key='@KEY@'
  line="restrict,command=\"sh .minihost/look.sh\" $key minihost"
  new=$keys.minihost-new
  rm -f "$new"
  [ -e "$keys" ] || : > "$keys"
  cp -p "$keys" "$new" # the new file keeps the owner and the rights of the old one
  before=$(grep -cF "$key" "$keys" || true)
  # Each line with this key goes, and one right line takes the place of the first. awk also ends a last line that has no end.
  awk -v key="$key" -v line="$line" '
    index($0, key) && $0 !~ /^[ \t]*#/ { if (!done) print line; done = 1; next }
    { print }
    END { if (!done) print line }
  ' "$keys" > "$new"
  chmod go-w "$new"
  if cmp -s "$keys" "$new"; then
    rm -f "$new"
    chmod go-w "$keys"
    echo "minihost line same"
  else
    mv -f "$new" "$keys"
    if [ "$before" = 0 ]; then echo "minihost line added"; else echo "minihost line repaired"; fi
  fi
  # The same form with another key: of another Mac that reads this machine, or of a key that is gone.
  others=$(grep -F 'command="sh .minihost/look.sh"' "$keys" | grep -cvF "$key" || true)
  echo "minihost others $others"
  echo "minihost done"
}
mini_host_install </dev/null
