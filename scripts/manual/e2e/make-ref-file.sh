#!/usr/bin/env bash
# Make the reference file of the E2E: the op:// reference of the E2E token on
# one line, in a new folder of your own (0700) in your HOME, as a file with
# mode 0600 (docs/dev/runbooks/s1.md). Only the user runs it, from a terminal.
#
#   scripts/manual/e2e/make-ref-file.sh
#
# It asks for the reference and does not show it. The reference goes into the
# file only: not into an argument, the history of the shell or the output. The
# output is the path of the file, from "~". It runs neither op nor anything
# else of 1Password.
#
# The file passes the checks of the harness (internal/e2e/reffile.go): a
# regular file of the user, mode 0600, outside the working tree (by the
# identity of the folders, not by their names), at most 4096 bytes, one line,
# of the form op://<vault>/<item>[/<section>]/<field>.
#
# It never writes to a file that exists. When a file of an earlier start is
# there (~/mrr-ref.*/ref), it makes nothing, so that the pattern in the
# runbook names one file. When it fails or is interrupted, it removes what it
# has made.
#
# Exit status: 0 when the file was made, 1 otherwise.
# Compatible with the bash 3.2 that ships with macOS.

set -uo pipefail
LC_ALL=C

self="make-ref-file"
repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../../.." && pwd -P)" || exit 1
max_bytes=4096
# made is the folder that was made, until the file in it is whole.
made=""
tty_state=""

usage() {
  cat <<'EOF'
Usage: scripts/manual/e2e/make-ref-file.sh

Asks for the op:// reference of the E2E token (it is not shown), and writes it
to a new file in your HOME: ~/mrr-ref.<random>/ref. Prints the path of the
file.
EOF
}

fail() {
  echo "${self}: $*" >&2
  exit 1
}

# Removes an unfinished file, and gives the terminal its echo back.
on_exit() {
  [ -z "${tty_state}" ] || stty "${tty_state}" 2>/dev/null
  [ -n "${made}" ] || return 0
  if ! { rm -f "${made}/ref" && rmdir "${made}"; } 2>/dev/null; then
    echo "${self}: an unfinished folder is left: ~/${made##*/}" >&2
  fi
}

# A test replaces these two.
require_terminal() {
  [ -t 0 ] || fail "run it from a terminal"
}
write_ref() { printf '%s\n' "$2" >"$1"; }

# inside_repo reports whether the folder $1 (its physical path) or one above
# it is the repository: the same folder, whatever its name looks like.
inside_repo() {
  local dir="$1"
  while :; do
    [ ! "${dir}" -ef "${repo_root}" ] || return 0
    [ "${dir}" != / ] || return 1
    dir="$(dirname "${dir}")"
  done
}

main() {
  local ref home old size
  if [ $# -gt 0 ]; then
    case "$1" in
      --help | -h)
        usage
        exit 0
        ;;
      *) fail "it takes no argument (do not put the reference on the command line)" ;;
    esac
  fi
  require_terminal
  trap on_exit EXIT
  trap 'fail "interrupted; nothing was made"' INT TERM HUP
  home="$(cd "${HOME:?HOME is not set}" && pwd -P)" || fail "your HOME could not be read"
  ! inside_repo "${home}" || fail "your HOME is inside the repository; nothing was made"
  for old in "${home}"/mrr-ref.*/ref; do
    if [ -e "${old}" ] || [ -L "${old}" ]; then
      fail "there is a reference file already (~/mrr-ref.*/ref); nothing was made"
    fi
  done

  [ ! -t 0 ] || tty_state="$(stty -g)"
  printf 'Paste the op:// reference of the E2E token (not shown), then press Enter: ' >&2
  IFS=$' \t' read -rs ref || fail "no reference was given; nothing was made"
  echo >&2
  # 1Password may copy it with double quotes around it.
  ref="${ref#\"}"
  ref="${ref%\"}"
  case "${ref}" in
    *[[:cntrl:]]*) fail "that is not one line of plain text; nothing was made" ;;
    op://*) ;;
    *) fail "that does not start with op://; nothing was made" ;;
  esac
  [[ "${ref#op://}" =~ ^[^/]+/[^/]+/[^/]+(/[^/]+)?$ ]] \
    || fail "that is not of the form op://<vault>/<item>/<field>; nothing was made"
  size=$((${#ref} + 1))
  [ "${size}" -le "${max_bytes}" ] || fail "that is too long; nothing was made"

  umask 077
  set -C
  made="$(mktemp -d "${home}/mrr-ref.XXXXXX")" || fail "the folder could not be made"
  write_ref "${made}/ref" "${ref}" || fail "the file could not be written; nothing was made"
  if [ "$(wc -c <"${made}/ref")" -ne "${size}" ] || [ "$(cat "${made}/ref")" != "${ref}" ]; then
    fail "the file was not written whole; nothing was made"
  fi
  old="${made##*/}"
  made=""
  # The tilde is for the user to read and to paste.
  # shellcheck disable=SC2088
  echo "~/${old}/ref"
}

# A test sources this file and replaces require_terminal or write_ref.
if [ "${BASH_SOURCE[0]}" = "$0" ]; then
  main "$@"
fi
