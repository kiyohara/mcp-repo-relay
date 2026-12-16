#!/usr/bin/env bash
# Run the E2E of the GitHub preset against the E2E repository
# (docs/design/m4-github-e2e.md §3). Only the user runs it, on the Mac, from
# a terminal: it writes to the E2E repository, runs the real 1Password CLI
# (one approval dialog per hub), and runs real containers.
#
#   scripts/manual/e2e/run.sh --help
#   scripts/manual/e2e/run.sh --resolve-only --op-ref-file <path>
#   scripts/manual/e2e/run.sh --op-ref-file <path> [flags]
#
# What it does, in order:
#   1. In the dev container: go vet -tags e2e and golangci-lint run
#      --build-tags e2e on ./internal/e2e/... (for linux and for darwin), the
#      darwin test binary of ./internal/e2e/harness (go test -c -tags e2e)
#      and bin/mcp-repo-relay (scripts/build-darwin.sh).
#   2. The test binary resolves op and docker with the PATH that the relay
#      completes (it runs neither), checks the reference file and prints the
#      two absolute paths. With --resolve-only, the script shows them and
#      ends.
#   3. It shows what the run does and the two paths, and waits for "y". The
#      paths go to the run only from this answer (not from an earlier start).
#   4. It runs the test binary, in internal/e2e/harness, with the variables of the
#      run set on that process only (nothing is exported), and the terminal
#      as its stdin, stdout and stderr. Nothing of it is saved by this script:
#      the record of the run is bin/e2e-records/<time>/ (only the fields that
#      the harness allows).
#
# The reference file holds the op:// reference on one line. The script and
# the harness pass its path only; the reference itself never goes into an
# argument or a variable.
#
# Exit status: the one of the test binary (0 only when the verdict of the run
# is success and its cleanup was confirmed), or 1 for a wrong argument, a
# failed build, or an answer other than "y".
# Compatible with the bash 3.2 that ships with macOS.

set -euo pipefail

self="e2e-run"

usage() {
  cat <<'EOF'
Usage: scripts/manual/e2e/run.sh --op-ref-file <path> [flags]

Required:
  --op-ref-file <path>     the file with the op:// reference of the E2E token
                           (outside the working tree, mode 0600, one line)

Flags of this script:
  --help                   show this text and end (nothing is built or run)
  --resolve-only           build, show the op and docker that the run would
                           use, and end (nothing is called)

Flags of the run:
  --shapes-only            rows 1, 1a and the reads of rows 2 to 5 only: check
                           the forms of the answers and write nothing
  --only <group>           run only this group (read, actions, issue, pr,
                           review; review adds pr). Repeatable. Rows 1, 1a
                           and the read-only stage (the reads of rows 2 to
                           5) always run first, and nothing is written
                           unless they pass
  --sweep-only             rows 1, 1a and the sweep only: closes what earlier
                           runs left open (it writes; it creates nothing)
  --sweep-run <run id>     let the sweep take on the run <run id>, which has
                           no end line, after you confirm that it is not
                           running. Repeatable. Implies --sweep-only
  --settle <run id> <issue|pr> <number>
                           settle the creation of run <run id> that has no
                           number: it is <number>. Implies --sweep-only
  --settle-none <run id> <issue|pr>
                           settle the creation of run <run id> that has no
                           number: none was made. Implies --sweep-only
  --keep                   keep the temporary folders after the run
  --pause-for-port         extra stage: stop so that you can look at the port
                           of the upstream (lsof)
  --wait-idle              extra stage: wait 100 s, then call tools/list (#52)
  --kill-upstream          extra stage: kill the upstream container, then call
                           tools/list (#50; one more approval)

A run id is the part of a marker after "run " and before "]", for example
20261216T120000Z-0a1b2c3d.

Temporary folders: a run makes its folder in your TMPDIR (mrr-e2e-*). When
the socket path of the hub would be too long below it, the run makes one
more with a short name below /tmp (/tmp/mrr-e2e-*) for the TMPDIR of the
relays. Both are removed at the end, unless --keep is given or a check of the
cleanup fails (then the run says how to remove them).

A request that gets no answer within 120 s is given up: the run says what it
waited for, and stops (the recovery goes on).
EOF
}

fail() {
  echo "${self}: $*" >&2
  exit 1
}

# Every argument is read before anything else runs: --help ends here.
for arg in "$@"; do
  if [ "${arg}" = "--help" ] || [ "${arg}" = "-h" ]; then
    usage
    exit 0
  fi
done

run_id_re='^[0-9]{8}T[0-9]{6}Z-[0-9a-f]{8}$'
ref_file=""
resolve_only=0
run_flags=""
sweep_runs=""
settle_kind=""
settle_desc=""
kill_upstream=0
shapes_only=0
while [ $# -gt 0 ]; do
  case "$1" in
    --op-ref-file)
      [ $# -ge 2 ] || fail "--op-ref-file needs a path"
      ref_file="$2"
      shift 2
      ;;
    --resolve-only)
      resolve_only=1
      shift
      ;;
    --shapes-only | --sweep-only | --keep | --pause-for-port | --wait-idle | --kill-upstream)
      [ "$1" = "--kill-upstream" ] && kill_upstream=1
      [ "$1" = "--shapes-only" ] && shapes_only=1
      run_flags="${run_flags} $1"
      shift
      ;;
    --only)
      [ $# -ge 2 ] || fail "--only needs a group"
      case "$2" in
        read | actions | issue | pr | review) ;;
        *) fail "--only: unknown group (read, actions, issue, pr, review)" ;;
      esac
      run_flags="${run_flags} --only $2"
      shift 2
      ;;
    --sweep-run)
      [ $# -ge 2 ] || fail "--sweep-run needs a run id"
      [[ "$2" =~ ${run_id_re} ]] || fail "--sweep-run: not a run id (20261216T120000Z-0a1b2c3d)"
      run_flags="${run_flags} --sweep-run $2"
      sweep_runs="${sweep_runs} $2"
      shift 2
      ;;
    --settle)
      [ $# -ge 4 ] || fail "--settle needs a run id, issue or pr, and a number"
      [[ "$2" =~ ${run_id_re} ]] || fail "--settle: not a run id (20261216T120000Z-0a1b2c3d)"
      case "$3" in issue | pr) ;; *) fail "--settle: the kind is issue or pr" ;; esac
      [[ "$4" =~ ^[1-9][0-9]*$ ]] || fail "--settle: the number is a positive number"
      [ -z "${settle_kind}" ] || fail "only one --settle or --settle-none"
      settle_kind="$3"
      settle_desc="the ${3} #${4} is the one that run ${2} made; the sweep closes it (label e2e, then close)"
      run_flags="${run_flags} --settle $2 $3 $4"
      shift 4
      ;;
    --settle-none)
      [ $# -ge 3 ] || fail "--settle-none needs a run id and issue or pr"
      [[ "$2" =~ ${run_id_re} ]] || fail "--settle-none: not a run id (20261216T120000Z-0a1b2c3d)"
      case "$3" in issue | pr) ;; *) fail "--settle-none: the kind is issue or pr" ;; esac
      [ -z "${settle_kind}" ] || fail "only one --settle or --settle-none"
      settle_kind="$3"
      settle_desc="run ${2} made no ${3}"
      run_flags="${run_flags} --settle-none $2 $3"
      shift 3
      ;;
    *)
      fail "unknown argument (see --help)"
      ;;
  esac
done

[ -n "${ref_file}" ] || fail "--op-ref-file <path> is required (see --help)"
case "${ref_file}" in
  /*) ;;
  *) ref_file="${PWD}/${ref_file}" ;;
esac

if [ "$(uname -s)" != "Darwin" ]; then
  fail "the E2E runs on macOS; this host is $(uname -s)"
fi
case "$(uname -m)" in
  arm64) goarch=arm64 ;;
  x86_64) goarch=amd64 ;;
  *) fail "unsupported architecture: $(uname -m)" ;;
esac
[ -t 0 ] || fail "run it from a terminal: it asks questions on stdin"

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../../.." && pwd)"
test_rel="bin/e2e/harness.test"
test_bin="${repo_root}/${test_rel}"
relay_bin="${repo_root}/bin/mcp-repo-relay"
pkg_dir="${repo_root}/internal/e2e/harness"
user_home="${HOME:?HOME is not set}"
user_tmp="${TMPDIR:-/tmp}"

# 1. Checks and builds, in the dev container.
echo "${self}: vet and lint of ./internal/e2e/... with the e2e tag (linux and darwin)" >&2
"${repo_root}/scripts/dev.sh" go vet -tags e2e ./internal/e2e/...
"${repo_root}/scripts/dev.sh" env GOOS=darwin GOARCH="${goarch}" go vet -tags e2e ./internal/e2e/...
"${repo_root}/scripts/dev.sh" golangci-lint run --build-tags e2e ./internal/e2e/...
"${repo_root}/scripts/dev.sh" env GOOS=darwin GOARCH="${goarch}" golangci-lint run --build-tags e2e ./internal/e2e/...
echo "${self}: building the darwin test binary and bin/mcp-repo-relay" >&2
"${repo_root}/scripts/dev.sh" env GOOS=darwin GOARCH="${goarch}" go test -c -tags e2e -o "${test_rel}" ./internal/e2e/harness
"${repo_root}/scripts/build-darwin.sh"

# 2. Resolve op and docker as the relay would (nothing is run but the test
# binary itself). Its stdout has the two lines "e2e-resolved: <name> <path>".
resolved="$(cd "${pkg_dir}" && env -i HOME="${user_home}" PATH="${PATH}" TMPDIR="${user_tmp}" \
  MCP_RELAY_E2E=1 MCP_RELAY_E2E_MODE=resolve \
  MCP_RELAY_E2E_OP_REF_FILE="${ref_file}" MCP_RELAY_E2E_BIN="${relay_bin}" \
  "${test_bin}" -test.run '^TestE2E$' -test.timeout=2m)" || {
  # The test binary writes its failure to stdout; its texts are fixed.
  printf '%s\n' "${resolved}" >&2
  fail "op, docker, the reference file or the relay binary did not pass the checks (see above)"
}
op_path="$(printf '%s\n' "${resolved}" | sed -n 's/^e2e-resolved: op //p')"
docker_path="$(printf '%s\n' "${resolved}" | sed -n 's/^e2e-resolved: docker //p')"
case "${op_path}" in /*) ;; *) fail "the test binary did not print the path of op" ;; esac
case "${docker_path}" in /*) ;; *) fail "the test binary did not print the path of docker" ;; esac

echo >&2
echo "The run would use (resolved with the PATH that the relay completes; nothing was run):" >&2
echo "  op:     ${op_path}" >&2
echo "  docker: ${docker_path}" >&2
if [ "${resolve_only}" = 1 ]; then
  echo "${self}: --resolve-only: nothing else is done. A run shows these again and asks." >&2
  exit 0
fi

# 3. What the run does, and the answer.
echo >&2
echo "This run:" >&2
if [ "${shapes_only}" = 1 ]; then
  echo "  - reads the E2E repository (kiyohara/mcp-repo-relay-e2e) and writes nothing to it" >&2
elif [ -n "${sweep_runs}${settle_kind}" ] || [[ "${run_flags}" == *--sweep-only* ]]; then
  echo "  - writes to the E2E repository (kiyohara/mcp-repo-relay-e2e): it closes what earlier runs" >&2
  echo "    left open (label e2e, then close; never merges), and creates nothing" >&2
else
  echo "  - writes to the E2E repository (kiyohara/mcp-repo-relay-e2e): it creates an issue and a" >&2
  echo "    pull request with the label e2e and closes them (never merges), and closes what earlier" >&2
  echo "    runs left (the sweep)" >&2
fi
echo "  - runs the 1Password CLI above: approve its dialog when the run asks (one per hub)" >&2
echo "  - runs real containers of the github-mcp-server image with the Docker CLI above, and" >&2
echo "    stops them at the end" >&2
echo "  - makes its temporary folder in ${user_tmp} (mrr-e2e-*) and, when the socket path of the" >&2
echo "    hub would be too long there, one more below /tmp (/tmp/mrr-e2e-*); both are removed at" >&2
echo "    the end unless --keep is given or a check of the cleanup fails" >&2
printf 'Are these the 1Password CLI and the Docker CLI that you approve for this run? [y/N] ' >&2
read -r answer
[ "${answer}" = "y" ] || fail "not confirmed; nothing was run"

for id in ${sweep_runs}; do
  printf 'Run %s has no end line. Have you confirmed that it is not running (no terminal runs it)? [y/N] ' "${id}" >&2
  read -r answer
  [ "${answer}" = "y" ] || fail "not confirmed; nothing was run"
done
if [ -n "${settle_kind}" ]; then
  echo "This settles: ${settle_desc}." >&2
  case "${run_flags}" in
    *--settle-none*)
      printf 'Have you looked at the E2E repository and confirmed that no %s with this marker was made? [y/N] ' "${settle_kind}" >&2
      ;;
    *)
      printf 'Is that right? [y/N] ' >&2
      ;;
  esac
  read -r answer
  [ "${answer}" = "y" ] || fail "not confirmed; nothing was run"
fi

# --kill-upstream: the docker context of this shell, as you use it (its whole
# environment, DOCKER_CONTEXT and DOCKER_HOST included). The harness compares
# it with the context that docker shows in the environment of the hub, and
# kills nothing when they differ (§3.7 #50).
docker_context=""
if [ "${kill_upstream}" = 1 ]; then
  docker_context="$("${docker_path}" context show)" \
    || fail "--kill-upstream: docker context show failed"
fi

# 4. The run. The variables are set on the test binary only.
cd "${pkg_dir}"
set +e
env -i HOME="${user_home}" PATH="/usr/bin:/bin:/usr/sbin:/sbin" TMPDIR="${user_tmp}" \
  MCP_RELAY_E2E=1 MCP_RELAY_E2E_MODE=run \
  MCP_RELAY_E2E_OP_REF_FILE="${ref_file}" MCP_RELAY_E2E_BIN="${relay_bin}" \
  MCP_RELAY_E2E_OP_PATH="${op_path}" MCP_RELAY_E2E_DOCKER_PATH="${docker_path}" \
  MCP_RELAY_E2E_FLAGS="${run_flags# }" MCP_RELAY_E2E_DOCKER_CONTEXT="${docker_context}" \
  "${test_bin}" -test.run '^TestE2E$' -test.v -test.timeout=0
status=$?
set -e
echo "${self}: the test binary ended with ${status}" >&2
exit "${status}"
