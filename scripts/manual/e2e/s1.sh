#!/usr/bin/env bash
# The E2E of the attended session S1 in one command (docs/runbooks/s1.md).
# Only the user runs it, on the Mac, from a terminal: it starts
# scripts/manual/e2e/run.sh, which writes to the E2E repository, runs the real
# 1Password CLI and runs real containers.
#
#   scripts/manual/e2e/s1.sh --op-ref-file <path> [--shapes-only]
#
# What it does, in order:
#   1. run.sh --shapes-only: checks the forms of the answers, writes nothing.
#   2. Only when 1 ended with 0: run.sh --wait-idle --kill-upstream, the whole
#      run with two of its extra stages.
#   3. It prints the names of the record folders that were made
#      (bin/e2e-records/<UTC time>), and writes the exit statuses and these
#      names to bin/manual-results/s1-<UTC time>/summary.txt.
#
# It judges nothing itself and saves nothing of what run.sh shows: run.sh has
# the terminal, asks its own questions, and writes its own record.
#
# Exit status: 0 when every run ended with 0; the status of the run that did
# not (nothing is started after it); 130 after Ctrl-C when that run ended with
# 0; 1 for a wrong argument.
# Compatible with the bash 3.2 that ships with macOS.

set -euo pipefail

self="e2e-s1"
repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../../.." && pwd)"
records_dir="${repo_root}/bin/e2e-records"
results_root="${repo_root}/bin/manual-results"

usage() {
  cat <<'EOF'
Usage: scripts/manual/e2e/s1.sh --op-ref-file <path> [--shapes-only]

Runs scripts/manual/e2e/run.sh twice: first --shapes-only (reads only), then,
when that ended well, the whole run with --wait-idle and --kill-upstream (it
writes to the E2E repository). Each run asks for a "y" and for your 1Password
approval (one in the first run, two in the second are expected).

  --op-ref-file <path>   the file with the op:// reference of the E2E token
                         (scripts/manual/e2e/make-ref-file.sh makes it)
  --shapes-only          end after the first run
  --help                 show this text and end (nothing is run)
EOF
}

say() { echo "${self}: $*" >&2; }

fail() {
  say "$*"
  exit 1
}

# run_e2e starts run.sh with the terminal of this script. A test replaces it.
run_e2e() { "${repo_root}/scripts/manual/e2e/run.sh" "$@"; }

# record_names prints the names of the record folders, one per line.
record_names() {
  local dir
  for dir in "${records_dir}"/*/; do
    [ -d "${dir}" ] || continue
    basename "${dir}"
  done
}

# new_records prints the names that are not in $1, the names before the start.
new_records() {
  local name
  record_names | while IFS= read -r name; do
    printf '%s\n' "$1" | grep -Fqx -e "${name}" || printf '%s\n' "${name}"
  done
}

# write_summary <started> <shapes> <full> <names>: fixed words, numbers and
# the names of the record folders only.
write_summary() {
  local dir="${results_root}/s1-$1" name
  (
    umask 077
    mkdir -p "${results_root}" && mkdir "${dir}" || exit 1
    {
      printf 'format\t1\nstarted\t%s\nended\t%s\n' "$1" "$(date -u +%Y%m%dT%H%M%SZ)"
      printf 'shapes_exit\t%s\nfull_exit\t%s\n' "$2" "$3"
      while IFS= read -r name; do
        [ -z "${name}" ] || printf 'record\t%s\n' "${name}"
      done <<<"$4"
    } >"${dir}/summary.txt"
  ) || return 1
  say "result: bin/manual-results/s1-$1"
}

main() {
  local ref_file="" only_shapes=0 arg
  for arg in "$@"; do
    if [ "${arg}" = "--help" ] || [ "${arg}" = "-h" ]; then
      usage
      exit 0
    fi
  done
  while [ $# -gt 0 ]; do
    case "$1" in
      --op-ref-file)
        [ $# -ge 2 ] || fail "--op-ref-file needs a path"
        ref_file="$2"
        shift 2
        ;;
      --shapes-only)
        only_shapes=1
        shift
        ;;
      *)
        fail "unknown argument, or more than one reference file (see --help)"
        ;;
    esac
  done
  [ -n "${ref_file}" ] || fail "--op-ref-file <path> is required (see --help)"
  [ -f "${ref_file}" ] || fail "there is no such reference file; scripts/manual/e2e/make-ref-file.sh makes one"

  local started before shapes=not-run full=not-run status=0 names name
  started="$(date -u +%Y%m%dT%H%M%SZ)"
  before="$(record_names)"
  # Ctrl-C reaches run.sh too, which recovers and cleans up. This script waits
  # for it, and then starts nothing more. (A handler, not "ignore", which
  # run.sh would inherit.)
  interrupted=0
  trap 'interrupted=1' INT

  say "run 1: the forms of the answers (it reads only)"
  run_e2e --shapes-only --op-ref-file "${ref_file}" || status=$?
  shapes="${status}"
  if [ "${status}" = 0 ] && [ "${interrupted}" = 0 ] && [ "${only_shapes}" = 0 ]; then
    say "run 1 ended well. Run 2: the whole run (it writes to the E2E repository)"
    run_e2e --op-ref-file "${ref_file}" --wait-idle --kill-upstream || status=$?
    full="${status}"
  fi
  if [ "${status}" = 0 ] && [ "${interrupted}" = 1 ]; then
    status=130
  fi

  names="$(new_records "${before}")"
  echo >&2
  while IFS= read -r name; do
    [ -z "${name}" ] || say "record: bin/e2e-records/${name}"
  done <<<"${names}"
  write_summary "${started}" "${shapes}" "${full}" "${names}" || say "the summary could not be written"
  if [ "${status}" != 0 ]; then
    say "STOPPED. Change nothing (not on GitHub, not in bin/, no other run), and tell the orchestrator: docs/runbooks/s1.md, section 4"
    exit "${status}"
  fi
  say "DONE. Tell the orchestrator that it ended"
}

# A test sources this file and replaces run_e2e.
if [ "${BASH_SOURCE[0]}" = "$0" ]; then
  main "$@"
fi
