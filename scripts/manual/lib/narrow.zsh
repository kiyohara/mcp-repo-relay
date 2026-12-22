# Start a script again in a narrow environment, so that nothing of the caller's
# environment (DOCKER_*, GIT_*, XDG_*, or a variable with a name that the
# scripts use) can change what it does. A run.zsh sources this first, and calls
#   narrow <its own path> "$@" || exit 2; shift
# The first time this does not return: env -i starts the script again, with
# --narrowed before its arguments. The second time it only checks that the
# environment is the narrow one, whoever gave --narrowed.
#
# What is passed on: PATH (the folders of the system, and the folder of docker,
# where the hub and scripts/dev.sh look it up), HOME (docker keeps its contexts
# there), TMPDIR and USER. LANG and LC_ALL are C.

SYSPATH=/usr/bin:/bin:/usr/sbin:/sbin

narrow() {
  local self=$1 d p=$SYSPATH; local -a v
  shift
  if [ "$1" = --narrowed ]; then
    v=(${(k)parameters[(R)*export*]})
    v=(${v:#(PATH|HOME|TMPDIR|USER|LANG|LC_ALL|PWD|OLDPWD|SHLVL|LOGNAME|_)})
    [ "${#v}" -eq 0 ] && [ "$LANG$LC_ALL" = CC ] && [[ "$PATH" =~ "^$SYSPATH(:/[^:]+)?\$" ]] && return 0
    print -r -- "stopped: --narrowed is not for the command line (the environment is not the narrow one)" >&2
    return 1
  fi
  [ -n "$HOME" ] || { print -r -- "stopped: HOME is not set" >&2; return 1; }
  v=(${(k)parameters[(I)DOCKER_*]})
  [ "${#v}" -eq 0 ] || print -r -- "note: ${#v} DOCKER_ variable(s) are not passed on: the current context of docker is used" >&2
  if d=$(whence -p docker); then
    [[ "$d" == /* ]] || { print -r -- "stopped: docker is found by a relative folder of PATH" >&2; return 1; }
    [[ ":$p:" == *":${d:h}:"* ]] || p=$p:${d:h}
    [ "$(PATH=$p; whence -p docker)" = "$d" ] || { print -r -- "stopped: the folders of the system have another docker" >&2; return 1; }
  fi
  exec /usr/bin/env -i PATH="$p" HOME="$HOME" TMPDIR="${TMPDIR:-/tmp}" USER="$USERNAME" LANG=C LC_ALL=C /bin/zsh -f "$self" --narrowed "$@"
}
