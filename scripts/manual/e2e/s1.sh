#!/usr/bin/env bash
# The E2E of the attended session S1 in one command (docs/dev/runbooks/s1.md).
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
#      names to bin/manual-results/s1-<UTC time>/summary.txt. A new folder
#      with a name of another form is counted, and its name is not shown.
#
# It judges nothing itself and saves nothing of what run.sh shows: run.sh has
# the terminal (stdin, stdout and stderr are passed on as they are), asks its
# own questions, and writes its own record.
#
# What run.sh shows can hold the reference and the text of 1Password, when
# the secret could not be read. So the user tells the orchestrator the last
# line of this script only. However it ends (but for --help), that line is one
# of the fixed ones of last_line; the only thing that varies in it is the exit
# status. DONE is there only when every run ended with 0, its record is there
# and the summary was written.
#
# Exit status: the one of the last run of run.sh, as it is (also when the
# summary could not be written: see the last line); 130 after Ctrl-C when that
# run ended with 0; 1 when no run was started.
# Compatible with the bash 3.2 that ships with macOS.

set -uo pipefail

self="e2e-s1"
repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../../.." && pwd)" || exit 1
records_dir="${repo_root}/bin/e2e-records"
results_root="${repo_root}/bin/manual-results"
ended=0
interrupted=0
time_re='^[0-9]{8}T[0-9]{6}Z$'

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

# last_line <done|stopped|no-result> <exit status>: the line that the user
# tells the orchestrator.
last_line() {
  ended=1
  case "$1" in
    done) say "DONE. Tell the orchestrator this line only" ;;
    no-result) say "STOPPED (exit status $2). The record or the summary is not whole. Change nothing, start nothing, and tell the orchestrator this line only" ;;
    *) say "STOPPED (exit status $2). Change nothing, start nothing, and tell the orchestrator this line only" ;;
  esac
}

# The way out of an end that nothing else took care of.
on_exit() {
  local status=$?
  [ "${ended}" = 1 ] || last_line stopped "${status}"
}

fail() {
  say "$*"
  exit 1
}

# run_e2e starts run.sh with the terminal of this script. A test replaces it.
run_e2e() { "${repo_root}/scripts/manual/e2e/run.sh" "$@"; }

# list_records sets names (the names of the record folders, one per line) and
# others (how many other things there are).
list_records() {
  local entry name
  names=""
  others=0
  for entry in "${records_dir}"/*; do
    [ -e "${entry}" ] || [ -L "${entry}" ] || continue
    name="${entry##*/}"
    if [ -d "${entry}" ] && [ ! -L "${entry}" ] && [[ "${name}" =~ ${time_re} ]]; then
      names="${names}${name}"$'\n'
    else
      others=$((others + 1))
    fi
  done
}

# write_summary <file> <text>: writes the text and reads it back.
write_summary() {
  { printf '%s\n' "$2" >"$1"; } 2>/dev/null || return 1
  [ -f "$1" ] && [ ! -L "$1" ] && [ "$(cat "$1" 2>/dev/null)" = "$2" ]
}

main() {
  local ref_file="" only_shapes=0 arg
  trap on_exit EXIT
  # Ctrl-C reaches run.sh too, which recovers and cleans up. This script waits
  # for it, and then starts nothing more. (Handlers, not "ignore", which
  # run.sh would inherit.)
  trap 'interrupted=1' INT TERM HUP
  for arg in "$@"; do
    if [ "${arg}" = "--help" ] || [ "${arg}" = "-h" ]; then
      usage
      ended=1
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

  local started result_dir names others before others_before
  local shapes=not-run full=not-run status=0 made="" count=0 want=0 text name whole=1
  started="$(date -u +%Y%m%dT%H%M%SZ)"
  [[ "${started}" =~ ${time_re} ]] || fail "the time could not be read"
  # Made before the runs, so that nothing is written to GitHub when there is
  # no place for the result.
  result_dir="${results_root}/s1-${started}"
  (umask 077 && mkdir -p "${results_root}" && mkdir "${result_dir}") 2>/dev/null \
    || fail "the folder of the result could not be made"
  list_records
  before="${names}"
  others_before="${others}"
  [ "${interrupted}" = 0 ] || fail "interrupted; nothing was run"

  say "run 1: the forms of the answers (it reads only)"
  run_e2e --shapes-only --op-ref-file "${ref_file}"
  status=$?
  shapes="${status}"
  [ "${status}" != 0 ] || want=1
  if [ "${status}" = 0 ] && [ "${interrupted}" = 0 ] && [ "${only_shapes}" = 0 ]; then
    say "run 1 ended well. Run 2: the whole run (it writes to the E2E repository)"
    run_e2e --op-ref-file "${ref_file}" --wait-idle --kill-upstream
    status=$?
    full="${status}"
    [ "${status}" != 0 ] || want=2
  fi

  list_records
  others=$((others - others_before))
  [ "${others}" -ge 0 ] || others=0
  echo >&2
  while IFS= read -r name; do
    [ -n "${name}" ] || continue
    case $'\n'"${before}" in
      *$'\n'"${name}"$'\n'*) continue ;;
    esac
    made="${made}record"$'\t'"${name}"$'\n'
    count=$((count + 1))
    say "record: bin/e2e-records/${name}"
  done <<<"${names}"
  [ "${others}" = 0 ] || say "new things in bin/e2e-records with a name of another form: ${others}"
  # A run that ended with 0 has made a record.
  if [ "${count}" -lt "${want}" ] || [ "${others}" != 0 ]; then
    whole=0
  fi
  text="format"$'\t'"2"$'\n'"started"$'\t'"${started}"$'\n'"ended"$'\t'"$(date -u +%Y%m%dT%H%M%SZ)"$'\n'
  text="${text}shapes_exit"$'\t'"${shapes}"$'\n'"full_exit"$'\t'"${full}"$'\n'"interrupted"$'\t'"${interrupted}"$'\n'
  text="${text}${made}other_names"$'\t'"${others}"
  (umask 077 && write_summary "${result_dir}/summary.txt" "${text}") || whole=0

  if [ "${status}" = 0 ] && [ "${interrupted}" = 1 ]; then
    status=130
  fi
  if [ "${whole}" = 0 ]; then
    last_line no-result "${status}"
  elif [ "${status}" = 0 ]; then
    last_line "done" 0
  else
    last_line stopped "${status}"
  fi
  exit "${status}"
}

# A test sources this file and replaces run_e2e.
if [ "${BASH_SOURCE[0]}" = "$0" ]; then
  main "$@"
fi
