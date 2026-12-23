#!/bin/sh
# What a host starts in the copy of s3.sh, in place of the relay: it notes how
# it was started, looks whether the relay would use what the user approved, and
# then becomes the relay (exec). s3.sh puts a copy of this file in bin/ of its
# work folder, next to the relay.
#
#   <work folder>/bin/s3-front.sh <host> <server definition>
#
# The note (front/<host>.<definition>.<pid>) has these fields only, each with
# one of the words below. Neither the value of PATH, nor a path, nor the
# environment is written.
#   cwd             root (of the copy), below or other
#   docker, op      with the PATH that the host gave, before the relay completes
#                   it: approved (the path that s3.sh showed), other or none
#   git             found or none
#   xdg_state_home  set or unset
#   start           relay, or why the relay was not started: not-in-the-clone;
#                   and for the definition github, whose hub runs op and docker:
#                   other-op or other-docker (with the PATH that the relay
#                   completes, it is another file than the approved one),
#                   other-daemon (docker would talk to another Docker than
#                   s3.sh does), or cannot-tell
#
# stdin and stdout belong to the relay: nothing here reads or writes them.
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
approved=$(/bin/cat "$work/approved")

# path_of <name> <lines>: the path in the line "<name> <path>"
path_of() {
  printf '%s\n' "$2" | while read -r name value; do
    [ "$name" != "$1" ] || printf '%s\n' "$value"
  done
}

# where <name>: approved, other or none
where() {
  path=$(command -v "$1" 2>/dev/null) || path=
  if [ -z "$path" ]; then
    echo none
  elif [ "$path" = "$(path_of "$1" "$approved")" ]; then
    echo approved
  else
    echo other
  fi
}

# same_file <name> <lines>: is it the file that was approved? (as CheckApproved
# of internal/e2e compares them: through symbolic links)
same_file() { [ "$(path_of "$1" "$2")" -ef "$(path_of "$1" "$approved")" ]; }

# start_word: may the relay be started?
start_word() {
  # With these, git would name another folder than the one that this is in.
  if [ "$cwd" = other ] || [ -n "${GIT_DIR+set}${GIT_WORK_TREE+set}" ]; then
    echo not-in-the-clone
    return
  fi
  if [ "$server" != github ]; then
    echo relay
    return
  fi
  used=$("$work/bin/s3-resolve.sh" 2>/dev/null </dev/null) || {
    echo cannot-tell
    return
  }
  same_file op "$used" || {
    echo other-op
    return
  }
  same_file docker "$used" || {
    echo other-docker
    return
  }
  # The approved docker, in the environment of the host.
  daemon=$(/usr/bin/perl -e 'alarm shift; exec { $ARGV[0] } @ARGV' 30 "$(path_of docker "$used")" info --format '{{.ID}}' 2>/dev/null </dev/null) || daemon=
  if [ -z "$daemon" ] || [ ! -s "$work/daemon" ]; then
    echo cannot-tell
  elif [ "$daemon" = "$(/bin/cat "$work/daemon")" ]; then
    echo relay
  else
    echo other-daemon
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
xdg=unset
if [ -n "${XDG_STATE_HOME+set}" ]; then xdg=set; fi
start=$(start_word)
note="cwd $cwd
docker $(where docker)
op $(where op)
git $git
xdg_state_home $xdg
start $start"
printf '%s\n' "$note" >"$work/front/$host.$server.$$" || {
  echo "s3-front: the note could not be written" >&2
  exit 1
}
if [ "$start" != relay ]; then
  echo "s3-front: the relay was not started ($start)" >&2
  exit 1
fi
exec "$work/bin/mcp-repo-relay" "$server"
