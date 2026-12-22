#!/usr/bin/env bash
# Test scripts/manual/e2e/s1.sh and make-ref-file.sh. The E2E is never
# started: each scene sources s1.sh and replaces run_e2e, the one function that
# starts scripts/manual/e2e/run.sh. Neither script runs op or docker; PATH
# holds /usr/bin:/bin only.
#
#   scripts/manual/e2e/test/run.sh
#
# Compatible with the bash 3.2 that ships with macOS.

set -uo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../../../.." && pwd)"
tmp="${TMPDIR:-/tmp}"
work="$(mktemp -d "${tmp%/}/mrr-s1-test.XXXXXX")" || exit 1
trap 'rm -rf -- "${work:?}"' EXIT
export S1="${repo_root}/scripts/manual/e2e/s1.sh"
export MAKE_REF="${repo_root}/scripts/manual/e2e/make-ref-file.sh"
clean_path="/usr/bin:/bin"
for name in op docker; do
  if PATH="${clean_path}" command -v "${name}" >/dev/null 2>&1; then
    echo "FAIL: ${name} is in ${clean_path}; nothing was run"
    exit 1
  fi
done

checks=0
failures=0
scenes=0
scene=""
check() {
  checks=$((checks + 1))
  if [ "$2" != "$3" ]; then
    failures=$((failures + 1))
    echo "FAIL ${scene}: $1: got <$2>, want <$3>"
  fi
}

# s1 <scene> <status of run 1> <status of run 2> [argument...]: start main of
# s1.sh with a run_e2e that notes its arguments, makes a record folder, and
# ends with the given status ("int": sends Ctrl-C to s1.sh, then ends with 0;
# "refused": ends with 1 and makes no record).
s1() {
  scene="$1"
  scenes=$((scenes + 1))
  dir="${work}/${scene}"
  mkdir -p "${dir}/records/20261201T000000Z" "${dir}/results"
  : >"${dir}/ref"
  : >"${dir}/calls"
  local first="$2" second="$3"
  shift 3
  # shellcheck disable=SC2016
  env -i PATH="${clean_path}" HOME="${dir}" S1="${S1}" DIR="${dir}" FIRST="${first}" SECOND="${second}" \
    /bin/bash -c '
      source "${S1}"
      records_dir="${DIR}/records"
      results_root="${DIR}/results"
      run_e2e() {
        local n how
        echo "$*" >>"${DIR}/calls"
        n="$(grep -c "" "${DIR}/calls")"
        how="${FIRST}"
        [ "${n}" = 1 ] || how="${SECOND}"
        [ "${how}" != refused ] || return 1
        mkdir "${DIR}/records/20261222T00000${n}Z"
        if [ "${how}" = int ]; then
          kill -INT "$$"
          return 0
        fi
        return "${how}"
      }
      main "$@"
    ' s1-test "$@" >"${dir}/out" 2>&1
  code=$?
}
calls() { tr '\n' ';' <"${dir}/calls" | sed "s#${dir}#DIR#g"; }
summary() { awk -F '\t' -v k="$1" '$1 == k { printf "%s ", $2 }' "${dir}"/results/s1-*/summary.txt; }
stopped() { grep -c '^e2e-s1: STOPPED' "${dir}/out"; }
shapes_call="--shapes-only --op-ref-file DIR/ref;"
full_call="--op-ref-file DIR/ref --wait-idle --kill-upstream;"

s1 both-pass 0 0 --op-ref-file "${work}/both-pass/ref"
check status "${code}" 0
check calls "$(calls)" "${shapes_call}${full_call}"
check records "$(grep '^e2e-s1: record:' "${dir}/out" | tr '\n' ';')" "e2e-s1: record: bin/e2e-records/20261222T000001Z;e2e-s1: record: bin/e2e-records/20261222T000002Z;"
check summary "$(summary shapes_exit)$(summary full_exit)$(summary record)" "0 0 20261222T000001Z 20261222T000002Z "
check stopped "$(stopped)" 0
check done "$(grep -c '^e2e-s1: DONE' "${dir}/out")" 1
check "no path in the summary" "$(grep -c / "${dir}"/results/s1-*/summary.txt)" 0

s1 first-fails 3 0 --op-ref-file "${work}/first-fails/ref"
check status "${code}" 3
check calls "$(calls)" "${shapes_call}"
check summary "$(summary shapes_exit)$(summary full_exit)$(summary record)" "3 not-run 20261222T000001Z "
check stopped "$(stopped)" 1
check "last line" "$(tail -n 1 "${dir}/out" | cut -c 1-15)" "e2e-s1: STOPPED"

s1 first-refused refused 0 --op-ref-file "${work}/first-refused/ref"
check status "${code}" 1
check calls "$(calls)" "${shapes_call}"
check records "$(grep -c '^e2e-s1: record:' "${dir}/out")" 0
check stopped "$(stopped)" 1

s1 second-fails 0 1 --op-ref-file "${work}/second-fails/ref"
check status "${code}" 1
check calls "$(calls)" "${shapes_call}${full_call}"
check summary "$(summary shapes_exit)$(summary full_exit)" "0 1 "
check stopped "$(stopped)" 1

s1 interrupted int 0 --op-ref-file "${work}/interrupted/ref"
check status "${code}" 130
check calls "$(calls)" "${shapes_call}"
check stopped "$(stopped)" 1

s1 shapes-only 0 0 --shapes-only --op-ref-file "${work}/shapes-only/ref"
check status "${code}" 0
check calls "$(calls)" "${shapes_call}"
check summary "$(summary full_exit)" "not-run "

s1 no-file 0 0 --op-ref-file "${work}/no-file/none"
check status "${code}" 1
check calls "$(calls)" ""

s1 two-files 0 0 --op-ref-file "${work}/two-files/ref" "${work}/two-files/ref2"
check status "${code}" 1
check calls "$(calls)" ""

s1 no-argument 0 0
check status "${code}" 1
check calls "$(calls)" ""

s1 help 0 0 --help
check status "${code}" 0
check calls "$(calls)" ""

# make_ref <scene> <HOME> <what is pasted> [argument...]
make_ref() {
  scene="$1"
  scenes=$((scenes + 1))
  dir="${work}/${scene}"
  mkdir -p "${dir}" "$2"
  local home="$2"
  printf '%s' "$3" >"${dir}/typed"
  shift 3
  # shellcheck disable=SC2016
  env -i PATH="${clean_path}" HOME="${home}" MAKE_REF="${MAKE_REF}" \
    /bin/bash -c 'source "${MAKE_REF}"; require_terminal() { :; }; main "$@"' make-ref-test "$@" \
    <"${dir}/typed" >"${dir}/out" 2>"${dir}/err"
  code=$?
  check "the reference is not shown" "$(cat "${dir}/out" "${dir}/err" | grep -c 'op://V/')" 0
}
made() { find "$1" -name 'mrr-ref.*' | wc -l | tr -d ' '; }
want="op://V/an item/token"

h="${work}/home1"
make_ref ref-made "${h}" "${want}"$'\n'
file="$(cat "${dir}/out")"
check status "${code}" 0
check "the path" "$(cd "${h}" && pwd -P)/mrr-ref.XXXXXX/ref" "$(printf '%s\n' "${file}" | sed 's#mrr-ref\.[^/]*#mrr-ref.XXXXXX#')"
check "the file" "$(cat "${file}")" "${want}"
check "one line" "$(wc -l <"${file}" | tr -d ' ')" 1
check "mode of the file" "$(/usr/bin/stat -f %Lp "${file}")" 600
check "mode of the folder" "$(/usr/bin/stat -f %Lp "$(dirname "${file}")")" 700
check "links" "$(/usr/bin/stat -f %l "${file}")" 1

make_ref ref-again "${h}" "op://V/other/token"$'\n'
check status "${code}" 1
check "still one folder" "$(made "${h}")" 1
check "not changed" "$(cat "${file}")" "${want}"

h="${work}/home2"
make_ref ref-quoted "${h}" "  \"${want}\" "$'\n'
check status "${code}" 0
check "the file" "$(cat "$(cat "${dir}/out")")" "${want}"

n=2
for bad in "V/an item/token" "op://V/item" "op://V//token" "op://V/a/b/c/d" $'op://V/a\tb/c' ""; do
  n=$((n + 1))
  h="${work}/home${n}"
  make_ref "ref-bad-${n}" "${h}" "${bad}"$'\n'
  check status "${code}" 1
  check "nothing made" "$(made "${h}")" 0
done

make_ref ref-argument "${work}/home20" "" "op://V/item/token"
check status "${code}" 1
check "nothing made" "$(made "${work}/home20")" 0

# HOME inside the repository: refused, nothing is written there.
make_ref ref-inside "${repo_root}/scripts" "${want}"$'\n'
check status "${code}" 1
check "nothing made" "$(made "${repo_root}/scripts")" 0

make_ref ref-help "${work}/home21" "" --help
check status "${code}" 0

echo "e2e scripts test: ${scenes} scenes, ${checks} checks, ${failures} failures"
[ "${failures}" = 0 ]
