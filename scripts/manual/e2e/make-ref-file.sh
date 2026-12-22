#!/usr/bin/env bash
# Make the reference file of the E2E: the op:// reference of the E2E token on
# one line, in a new folder of your own (0700) in your HOME, as a file with
# mode 0600 (docs/runbooks/s1.md). Only the user runs it, from a terminal.
#
#   scripts/manual/e2e/make-ref-file.sh
#
# It asks for the reference and does not show it. The reference goes into the
# file only: not into an argument, the history of the shell or the output. The
# output is the path of the file. It runs neither op nor anything else of
# 1Password.
#
# The file passes the checks of the harness (internal/e2e/reffile.go): a
# regular file of the user, mode 0600, outside the working tree, one line, of
# the form op://<vault>/<item>[/<section>]/<field>.
#
# It never writes to a file that exists. When a file of an earlier start is
# there (~/mrr-ref.*/ref), it makes nothing, so that the pattern in the
# runbook names one file.
#
# Exit status: 0 when the file was made, 1 otherwise.
# Compatible with the bash 3.2 that ships with macOS.

set -euo pipefail

self="make-ref-file"
repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../../.." && pwd -P)"

usage() {
  cat <<'EOF'
Usage: scripts/manual/e2e/make-ref-file.sh

Asks for the op:// reference of the E2E token (it is not shown), and writes it
to a new file in your HOME: mrr-ref.<random>/ref. Prints the path of the file.
EOF
}

fail() {
  echo "${self}: $*" >&2
  exit 1
}

# A test replaces it.
require_terminal() {
  [ -t 0 ] || fail "run it from a terminal"
}

main() {
  local ref dir home old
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
  home="$(cd "${HOME:?HOME is not set}" && pwd -P)"
  case "${home}/" in
    "${repo_root}"/*) fail "your HOME is inside the repository; nothing was made" ;;
  esac
  for old in "${home}"/mrr-ref.*/ref; do
    if [ -e "${old}" ] || [ -L "${old}" ]; then
      fail "there is a reference file already: ${old} (nothing was made; to make a new one, remove its folder first)"
    fi
  done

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

  umask 077
  set -C
  dir="$(mktemp -d "${home}/mrr-ref.XXXXXX")" || fail "the folder could not be made"
  printf '%s\n' "${ref}" >"${dir}/ref" || fail "the file could not be written"
  echo "${dir}/ref"
}

# A test sources this file and replaces require_terminal.
if [ "${BASH_SOURCE[0]}" = "$0" ]; then
  main "$@"
fi
