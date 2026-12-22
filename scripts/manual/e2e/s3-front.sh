#!/bin/sh
# What a host starts in the copy of s3.sh, in place of the relay: it notes how
# it was started, and then becomes the relay (exec). s3.sh puts a copy of this
# file in bin/ of its work folder, next to the relay.
#
#   <work folder>/bin/s3-front.sh <host> <server definition>
#
# The note (front/<host>.<definition>.<pid>) has these fields only, each with
# one of the words below. Neither the value of PATH, nor a path, nor the
# environment is written.
#   cwd             root (of the copy), below or other
#   docker, op      with the PATH that the host gave: approved (the path that
#                   s3.sh showed), other or none
#   git             found or none
#   xdg_state_home  set or unset
#
# stdout belongs to the relay: nothing is written there.
set -u
umask 077
work=${0%/bin/s3-front.sh}
host=${1:-}
server=${2:-}
case "$host.$server" in
  *[!a-z.-]*) host= ;;
esac
if [ $# -ne 2 ] || [ -z "$host" ] || [ -z "$server" ] || [ ! -f "$work/approved" ]; then
  echo "s3-front: not started by the configuration of s3.sh" >&2
  exit 1
fi

# where <name>: approved, other or none
where() {
  path=$(command -v "$1" 2>/dev/null) || path=
  approved=
  while read -r name value; do
    [ "$name" != "$1" ] || approved=$value
  done <"$work/approved"
  if [ -z "$path" ]; then
    echo none
  elif [ "$path" = "$approved" ]; then
    echo approved
  else
    echo other
  fi
}

here=$(pwd -P)
case "$here" in
  "$work/repo") cwd=root ;;
  "$work/repo"/*) cwd=below ;;
  *) cwd=other ;;
esac
git=none
if command -v git >/dev/null 2>&1; then git=found; fi
note="cwd $cwd
docker $(where docker)
op $(where op)
git $git
xdg_state_home ${XDG_STATE_HOME+set}"
case "$note" in *" ") note="${note}unset" ;; esac
printf '%s\n' "$note" >"$work/front/$host.$server.$$" || {
  echo "s3-front: the note could not be written" >&2
  exit 1
}
exec "$work/bin/mcp-repo-relay" "$server"
