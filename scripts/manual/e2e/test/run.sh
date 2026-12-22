#!/usr/bin/env bash
# Test scripts/manual/e2e/s1.sh and make-ref-file.sh. The E2E is never
# started: each scene sources s1.sh and points its repo_root to a folder with a
# fake scripts/manual/e2e/run.sh. Neither script runs op or docker; PATH holds
# /usr/bin:/bin only.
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

# The last lines that there are, but for the exit status.
done_line="e2e-s1: DONE. Tell the orchestrator this line only"
stopped_line() { echo "e2e-s1: STOPPED (exit status $1). Change nothing, start nothing, and tell the orchestrator this line only"; }
lost_line() { echo "e2e-s1: STOPPED (exit status $1). The record or the summary is not whole. Change nothing, start nothing, and tell the orchestrator this line only"; }

# s1 <scene> <what run 1 does> <what run 2 does> [argument...]: start main of
# s1.sh with a fake run.sh. It notes its arguments, shows what a failed read of
# the secret may show, makes a record folder and ends with 0. Else:
#   <number>      ends with this status
#   int, term     sends the signal to s1.sh, then ends with 0
#   refused       makes no record, and ends with 1
#   no-record     makes no record, and ends with 0
#   bad-names     makes other things in the folder of the records too
#   summary-lost  makes the summary impossible to write, and ends with 0
#   summary-lost-7  the same, and ends with 7
s1() {
  scene="$1"
  scenes=$((scenes + 1))
  dir="${work}/${scene}"
  mkdir -p "${dir}/repo/bin/e2e-records/20261201T000000Z" "${dir}/repo/scripts/manual/e2e"
  : >"${dir}/ref"
  : >"${dir}/calls"
  echo "typed by the user" >"${dir}/typed"
  local first="$2" second="$3"
  shift 3
  cat >"${dir}/repo/scripts/manual/e2e/run.sh" <<'EOF'
#!/bin/bash
echo "$*" >>"${DIR}/calls"
n="$(grep -c "" "${DIR}/calls")"
how="${FIRST}"
[ "${n}" = 1 ] || how="${SECOND}"
# Which files are stdin, stdout and stderr?
for fd in 0 1 2; do
  /usr/bin/stat -f '%d:%i' <&"${fd}" >>"${DIR}/files"
done
echo "[ERROR] could not read secret 'op://V/SECRETMARK/token'" >&2
records="${DIR}/repo/bin/e2e-records"
case "${how}" in
  refused) exit 1 ;;
  no-record) exit 0 ;;
esac
mkdir "${records}/20261222T00000${n}Z"
case "${how}" in
  int) kill -INT "${PPID}" ;;
  term) kill -TERM "${PPID}" ;;
  bad-names)
    mkdir "${records}/-e SECRETMARK" "${records}/20261222T000009Z SECRETMARK" "${records}/"$'20261222T000008Z\nSECRETMARK'
    : >"${records}/20261222T000007Z"
    ;;
  summary-lost*)
    mkdir "$(echo "${DIR}"/repo/bin/manual-results/s1-*)/summary.txt"
    [ "${how}" = summary-lost ] || exit 7
    ;;
  *) exit "${how}" ;;
esac
exit 0
EOF
  chmod 700 "${dir}/repo/scripts/manual/e2e/run.sh"
  [ "${scene}" != no-results-folder ] || : >"${dir}/repo/bin/manual-results"
  # shellcheck disable=SC2016
  env -i PATH="${clean_path}" HOME="${dir}" S1="${S1}" DIR="${dir}" FIRST="${first}" SECOND="${second}" \
    /bin/bash -c '
      source "${S1}"
      repo_root="${DIR}/repo"
      records_dir="${repo_root}/bin/e2e-records"
      results_root="${repo_root}/bin/manual-results"
      main "$@"
    ' s1-test "$@" <"${dir}/typed" >"${dir}/out" 2>"${dir}/err"
  code=$?
  # In every scene: what the user passes on has nothing of the reference.
  check "leak in the lines of s1.sh" "$(grep '^e2e-s1:' "${dir}/err" | grep -c -e SECRETMARK -e op:// -e "${work}")" 0
  check "leak in the summary" "$(cat "${dir}"/repo/bin/manual-results/s1-*/summary.txt 2>/dev/null | grep -c -e SECRETMARK -e /)" 0
}
# ends <status> <last line>
ends() {
  check status "${code}" "$1"
  check "last line" "$(tail -n 1 "${dir}/err")" "$2"
  check "one last line" "$(grep -cE '^e2e-s1: (DONE|STOPPED)' "${dir}/err")" 1
}
calls() { tr '\n' ';' <"${dir}/calls" | sed "s#${dir}#DIR#g"; }
summary() { awk -F '\t' -v k="$1" '$1 == k { printf "%s ", $2 }' "${dir}"/repo/bin/manual-results/s1-*/summary.txt; }
file_id() { /usr/bin/stat -f '%d:%i' "$1"; }
shapes_call="--shapes-only --op-ref-file DIR/ref;"
full_call="--op-ref-file DIR/ref --wait-idle --kill-upstream;"

s1 both-pass 0 0 --op-ref-file "${work}/both-pass/ref"
ends 0 "${done_line}"
check calls "$(calls)" "${shapes_call}${full_call}"
check records "$(grep '^e2e-s1: record:' "${dir}/err" | tr '\n' ';')" "e2e-s1: record: bin/e2e-records/20261222T000001Z;e2e-s1: record: bin/e2e-records/20261222T000002Z;"
check summary "$(summary shapes_exit)$(summary full_exit)$(summary record)$(summary other_names)" "0 0 20261222T000001Z 20261222T000002Z 0 "
ids="$(file_id "${dir}/typed") $(file_id "${dir}/out") $(file_id "${dir}/err") "
check "stdin, stdout and stderr are passed on" "$(tr '\n' ' ' <"${dir}/files")" "${ids}${ids}"

s1 first-fails 3 0 --op-ref-file "${work}/first-fails/ref"
ends 3 "$(stopped_line 3)"
check calls "$(calls)" "${shapes_call}"
check summary "$(summary shapes_exit)$(summary full_exit)$(summary record)" "3 not-run 20261222T000001Z "

s1 first-refused refused 0 --op-ref-file "${work}/first-refused/ref"
ends 1 "$(stopped_line 1)"
check calls "$(calls)" "${shapes_call}"
check records "$(grep -c '^e2e-s1: record:' "${dir}/err")" 0

s1 second-fails 0 1 --op-ref-file "${work}/second-fails/ref"
ends 1 "$(stopped_line 1)"
check calls "$(calls)" "${shapes_call}${full_call}"
check summary "$(summary shapes_exit)$(summary full_exit)" "0 1 "

for how in int term; do
  s1 "interrupted-${how}" "${how}" 0 --op-ref-file "${work}/interrupted-${how}/ref"
  ends 130 "$(stopped_line 130)"
  check calls "$(calls)" "${shapes_call}"
  check summary "$(summary shapes_exit)$(summary full_exit)$(summary interrupted)" "0 not-run 1 "
done

s1 shapes-only 0 0 --shapes-only --op-ref-file "${work}/shapes-only/ref"
ends 0 "${done_line}"
check calls "$(calls)" "${shapes_call}"
check summary "$(summary full_exit)" "not-run "

s1 bad-record-names 0 bad-names --op-ref-file "${work}/bad-record-names/ref"
ends 0 "$(lost_line 0)"
check summary "$(summary record)$(summary other_names)" "20261222T000001Z 20261222T000002Z 4 "
check "the number only" "$(grep -c '^e2e-s1: new things in bin/e2e-records with a name of another form: 4$' "${dir}/err")" 1

s1 no-record 0 no-record --op-ref-file "${work}/no-record/ref"
ends 0 "$(lost_line 0)"

s1 summary-lost 0 summary-lost --op-ref-file "${work}/summary-lost/ref"
ends 0 "$(lost_line 0)"

# The status of run.sh is passed on, also then.
s1 summary-lost-and-failed 0 summary-lost-7 --op-ref-file "${work}/summary-lost-and-failed/ref"
ends 7 "$(lost_line 7)"

s1 no-results-folder 0 0 --op-ref-file "${work}/no-results-folder/ref"
ends 1 "$(stopped_line 1)"
check calls "$(calls)" ""

s1 no-file 0 0 --op-ref-file "${work}/no-file/none"
ends 1 "$(stopped_line 1)"
check calls "$(calls)" ""

s1 two-files 0 0 --op-ref-file "${work}/two-files/ref" "${work}/two-files/ref2"
ends 1 "$(stopped_line 1)"
check calls "$(calls)" ""

s1 no-argument 0 0
ends 1 "$(stopped_line 1)"
check calls "$(calls)" ""

s1 help 0 0 --help
check status "${code}" 0
check calls "$(calls)" ""

# make_ref <scene> <HOME> <what is pasted> [argument...]. WRITE, when set, is
# the body of another write_ref.
WRITE=""
make_ref() {
  scene="$1"
  scenes=$((scenes + 1))
  dir="${work}/${scene}"
  mkdir -p "${dir}" "$2"
  home="$2"
  printf '%s' "$3" >"${dir}/typed"
  shift 3
  # shellcheck disable=SC2016
  env -i PATH="${clean_path}" HOME="${home}" MAKE_REF="${MAKE_REF}" WRITE="${WRITE}" \
    /bin/bash -c '
      source "${MAKE_REF}"
      require_terminal() { :; }
      [ -z "${WRITE}" ] || eval "write_ref() { ${WRITE}; }"
      main "$@"
    ' make-ref-test "$@" \
    <"${dir}/typed" >"${dir}/out" 2>"${dir}/err"
  code=$?
  check "the reference is not shown" "$(cat "${dir}/out" "${dir}/err" | grep -c 'op://V/')" 0
  check "no absolute path is shown" "$(cat "${dir}/out" "${dir}/err" | grep -ciF -e "${work}" -e "${repo_root}")" 0
}
made() { find "$1" -maxdepth 1 -name 'mrr-ref.*' | wc -l | tr -d ' '; }
# printed: the file that the script named, with "~" replaced by its HOME.
printed() { sed "s#^~/#${home}/#" "${dir}/out"; }
want="op://V/an item/token"

h="${work}/home1"
make_ref ref-made "${h}" "${want}"$'\n'
file="$(printed)"
check status "${code}" 0
# shellcheck disable=SC2088
check "the path" "$(sed 's#mrr-ref\.[A-Za-z0-9]*#mrr-ref.X#' "${dir}/out")" "~/mrr-ref.X/ref"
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
check "the file" "$(cat "$(printed)")" "${want}"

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

# The limit of the harness: 4096 bytes with the newline.
long="$(printf '%04081d' 0)"
make_ref ref-longest "${work}/home30" "op://V/i/f${long}"$'\n'
check status "${code}" 0
check "bytes" "$(wc -c <"$(printed)" | tr -d ' ')" 4092
make_ref ref-at-the-limit "${work}/home31" "op://V/i/f${long}0000"$'\n'
check status "${code}" 0
check "bytes" "$(wc -c <"$(printed)" | tr -d ' ')" 4096
make_ref ref-too-long "${work}/home32" "op://V/i/f${long}00000"$'\n'
check status "${code}" 1
check "nothing made" "$(made "${work}/home32")" 0

# A write that fails, one that is cut short, and an interrupted one.
# shellcheck disable=SC2016
WRITE='printf op: >"$1"; return 1'
make_ref ref-write-fails "${work}/home40" "${want}"$'\n'
check status "${code}" 1
check "nothing left" "$(made "${work}/home40")" 0
# shellcheck disable=SC2016
WRITE='printf op: >"$1"'
make_ref ref-cut-short "${work}/home41" "${want}"$'\n'
check status "${code}" 1
check "nothing left" "$(made "${work}/home41")" 0
for sig in INT TERM HUP; do
  # shellcheck disable=SC2016
  WRITE='printf op: >"$1"; kill -'"${sig}"' "$$"'
  make_ref "ref-interrupted-${sig}" "${work}/home-${sig}" "${want}"$'\n'
  check status "${code}" 1
  check "nothing left" "$(made "${work}/home-${sig}")" 0
done
# shellcheck disable=SC2016
WRITE=': >"$1.other"; return 1'
make_ref ref-not-removed "${work}/home42" "${want}"$'\n'
check status "${code}" 1
check "says what is left" "$(grep -cE '^make-ref-file: an unfinished folder is left: ~/mrr-ref\.[A-Za-z0-9]+$' "${dir}/err")" 1
WRITE=""

# HOME inside the repository: refused, nothing is written there. Also under a
# name in other letters, where the file system takes it for the same folder.
make_ref ref-inside "${repo_root}/scripts" "${want}"$'\n'
check status "${code}" 1
check "nothing made" "$(made "${repo_root}/scripts")" 0
other="$(printf '%s' "${repo_root}/scripts" | tr '[:lower:]' '[:upper:]')"
if [ "${other}" -ef "${repo_root}/scripts" ]; then
  make_ref ref-inside-other-case "${other}" "${want}"$'\n'
  check status "${code}" 1
  check "nothing made" "$(made "${repo_root}/scripts")" 0
fi

make_ref ref-help "${work}/home21" "" --help
check status "${code}" 0

echo "e2e scripts test: ${scenes} scenes, ${checks} checks, ${failures} failures"
[ "${failures}" = 0 ]
