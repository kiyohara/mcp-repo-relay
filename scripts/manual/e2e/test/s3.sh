#!/usr/bin/env bash
# Test scripts/manual/e2e/s3.sh, s3-front.sh and s3-config.pl against fakes
# (s3-fake/): no host, op, Docker or slapex is used. Each scene sources s3.sh,
# with a HOME, a small git repository in the place of slapex, and a PATH of its
# own (<scene>/bin:/usr/bin:/bin), and types the answers when s3.sh asks.
#
#   scripts/manual/e2e/test/s3.sh          all scenes (some minutes)
#   scripts/manual/e2e/test/s3.sh <scene>  one scene
#   scripts/manual/e2e/test/s3.sh --real   only: what s3.sh writes and reads,
#       with the real bin/mcp-repo-relay and the test binary of internal/hub
#       (built before: scripts/build-darwin.sh and scripts/test-darwin.sh
#       ./internal/hub -- -test.run '^$'). It starts one hub with the fake
#       upstream. docker, op and the host are still the fakes.
#
# Everything is under one folder made here; only that folder is removed.
# Compatible with the bash 3.2 that ships with macOS.

set -uo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../../../.." && pwd -P)"
fakes="${repo_root}/scripts/manual/e2e/test/s3-fake"
only="${1:-}"
tmp="$(cd "${TMPDIR:-/tmp}" && pwd -P)"
work="$(mktemp -d "${tmp}/mrr-s3-test.XXXXXX")" || exit 1
trap 'rm -rf -- "${work:?}"' EXIT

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
has() { check "$1" "$(grep -cF -- "$3" "$2" 2>/dev/null | sed 's/^[1-9][0-9]*$/yes/')" yes; }
hasnot() { check "$1" "$(cat "$2" 2>/dev/null | grep -cF -- "$3")" 0; }

done_line="e2e-s3: DONE. Tell the orchestrator this line only"
stopped_line() { echo "e2e-s3: STOPPED (exit status $1). Change nothing, start nothing, and tell the orchestrator this line only"; }
lost_line() { echo "e2e-s3: STOPPED (exit status $1). The summary is not whole. Change nothing, start nothing, and tell the orchestrator this line only"; }

read_nine="actions_get actions_list get_job_logs issue_read list_issues list_pull_requests pull_request_read search_issues search_pull_requests"

# new_scene <scene> [knob...]: makes the folder of a scene. Fails when another
# scene was asked for.
new_scene() {
  scene="$1"
  shift
  [ -z "${only}" ] || [ "${only}" = "${scene}" ] || return 1
  scenes=$((scenes + 1))
  dir="${work}/${scene}"
  mkdir -p "${dir}/bin" "${dir}/knob" "${dir}/ct" "${dir}/seen" "${dir}/home" "${dir}/slapex/.codex" "${dir}/slapex/.cursor"
  : >"${dir}/calls"
  : >"${dir}/op-calls"
  : >"${dir}/clips"
  : >"${dir}/typed-for"
  echo daemon-A >"${dir}/daemon"
  echo "${read_nine}" >"${dir}/tools"
  cp "${fakes}/docker" "${fakes}/op" "${dir}/bin/"
  local name
  for name in claude codex cursor-agent cursor; do cp "${fakes}/host" "${dir}/bin/${name}"; done
  chmod 700 "${dir}"/bin/*
  for name in "$@"; do : >"${dir}/knob/${name}"; done
  printf 'op://V/an "odd\\" item/SECRETMARK\n' >"${dir}/ref"
  chmod 600 "${dir}/ref"
  printf '%s\n' '{"mcpServers":{"github-op-integrated":{"type":"stdio","command":"./wrapper.sh"}}}' >"${dir}/slapex/.mcp.json"
  cp "${dir}/slapex/.mcp.json" "${dir}/slapex/.cursor/mcp.json"
  printf '%s\n' '[mcp_servers.github-op-integrated]' 'command = "./wrapper.sh"' 'startup_timeout_sec = 30' 'tool_timeout_sec = 60' >"${dir}/slapex/.codex/config.toml"
  slapex_make || { echo "FAIL ${scene}: the repository could not be made"; exit 1; }
}
scene_git() { env -i PATH=/usr/bin:/bin HOME="${dir}/home" GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1 git -C "${dir}/slapex" "$@"; }
slapex_make() {
  scene_git init -q -b main && scene_git add -A \
    && scene_git -c user.name=test -c user.email=test@example.invalid commit -q -m first \
    && scene_git switch -q -c other && echo change >"${dir}/slapex/untracked"
}
# every file of the fake slapex, .git and its index included
slapex_sum() { (cd "${dir}/slapex" && find . -type f -exec cksum {} + | sort); }

# wait_text <text> <n>: until the text is in the output n times
wait_text() {
  local end=$((SECONDS + 60))
  # Two questions can be on one line: the answers are not echoed here.
  until [ "$(grep -oF -- "$1" "${dir}/err" | wc -l)" -ge "$2" ]; do
    kill -0 "${pid}" 2>/dev/null && [ "${SECONDS}" -lt "${end}" ] || return 1
    sleep 0.1
  done
}

# run_s3 <step>... [-- <argument>...]: starts main of s3.sh and does the steps.
# A step is "<text>=><what>": when the text is shown (once more than for the
# steps before), type <what>, or:
#   !cursor  open the fake Cursor, with the environment that the Dock gives
#   !again   let it end, and open it once more
#   !quit    let it end       !term, !hup  send the signal to s3.sh
open_cursor_host() {
  (cd "$(echo "${dir}"/home/mrr-s3.*/repo)" && exec env -i PATH=/usr/bin:/bin HOME="${dir}/home" "${dir}/bin/cursor") >/dev/null 2>"${dir}/cursor-err" 9>&- &
  cursor_pid=$!
}
run_s3() {
  local steps=() step text what n before args
  while [ $# -gt 0 ] && [ "$1" != -- ]; do
    steps+=("$1")
    shift
  done
  [ $# = 0 ] || shift
  args=("$@")
  [ "${#args[@]}" -gt 0 ] || args=(--op-ref-file "${dir}/ref" --slapex "${dir}/slapex")
  before="$(slapex_sum)"
  mkfifo "${dir}/in"
  exec 9<>"${dir}/in"
  : >"${dir}/err"
  # shellcheck disable=SC2016
  env -i PATH="${dir}/bin:/usr/bin:/bin" HOME="${dir}/home" TMPDIR="${tmp}" DIR="${dir}" FAKES="${fakes}" \
    GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1 S3="${repo_root}/scripts/manual/e2e/s3.sh" \
    ${extra_env:+"${extra_env}"} \
    /bin/bash -c '
      source "${S3}"
      results_root="${DIR}/results"
      relay_built="${FAKES}/relay"
      upstream_built="${FAKES}/op"
      limit_ready=30 limit_close=8 limit_close_interrupted=8 limit_answer=5 limit_gone=2
      require_terminal() { :; }
      build() { [ ! -e "${DIR}/knob/build-fails" ]; }
      cursor_runs() { [ -e "${DIR}/knob/cursor-runs" ] && rm "${DIR}/knob/cursor-runs"; }
      cursor_version() { echo 9.8.7; }
      to_clipboard() { printf "%s\n" "$1" >>"${DIR}/clips"; }
      main "$@"
    ' s3-test "${args[@]}" <"${dir}/in" >"${dir}/out" 2>"${dir}/err" 9>&- &
  pid=$!
  for step in ${steps[@]+"${steps[@]}"}; do
    text="${step%%=>*}"
    what="${step#*=>}"
    echo "${text}" >>"${dir}/typed-for"
    n="$(grep -cxF -- "${text}" "${dir}/typed-for")"
    if ! wait_text "${text}" "${n}"; then
      check "is asked: ${text}" no yes
      break
    fi
    case "${what}" in
      !cursor) open_cursor_host ;;
      !again)
        : >"${dir}/quit"
        wait "${cursor_pid}"
        rm "${dir}/quit"
        open_cursor_host
        ;;
      !quit) : >"${dir}/quit" ;;
      !term) kill -TERM "${pid}" ;;
      !hup) kill -HUP "${pid}" ;;
      *) printf '%s\n' "${what}" >&9 ;;
    esac
  done
  local end=$((SECONDS + 60))
  while kill -0 "${pid}" 2>/dev/null && [ "${SECONDS}" -lt "${end}" ]; do sleep 0.1; done
  if kill -0 "${pid}" 2>/dev/null; then
    check "ends" no yes
    kill -KILL "${pid}"
  fi
  wait "${pid}" 2>/dev/null
  code=$?
  : >"${dir}/quit"
  exec 9>&-
  summary="$(echo "${dir}"/results/s3-*/summary.txt)"
  # In every scene:
  hasnot "the reference is not shown" "${dir}/err" SECRETMARK
  hasnot "the reference is not in the summary" "${summary}" SECRETMARK
  hasnot "no path in the summary" "${summary}" /
  hasnot "nothing on stdout of the reference" "${dir}/out" SECRETMARK
  [ -e "${dir}/knob/changes-slapex-claude" ] || check "slapex is as before" "$(slapex_sum)" "${before}"
}
# ends <status> <last line>
ends() {
  check status "${code}" "$1"
  check "last line" "$(tail -n 1 "${dir}/err")" "$2"
  check "one last line" "$(grep -cE '^e2e-s3: (DONE|STOPPED)' "${dir}/err")" 1
}
field() { awk -F '\t' -v k="$1" '$1 == k { printf "%s;", $2 }' "${summary}"; }
folders() { find "${dir}/home" -maxdepth 1 -name 'mrr-s3.*' | wc -l | tr -d ' '; }
count() { wc -l <"$1" | tr -d ' '; }
# gone: nothing of the run is left, and the hub was asked to stop
gone() {
  check cleanup "$(field cleanup)" "done;"
  check "the folder is gone" "$(folders)" 0
  check "no container is left" "$(find "${dir}/ct" -type f | wc -l | tr -d ' ')" 0
}
kept() {
  check cleanup "$(field cleanup)" "$1;"
  check "the folder is kept" "$(folders)" 1
}

confirm="[y/N]=>y"
open_cursor="Paste nothing yet=>!cursor"
yes3="answer all three=>y"
quit="(Cmd-Q) now=>!quit"
cursor_part=("${confirm}" "${open_cursor}" "${yes3}" "${quit}")
claude="Press Enter to open Claude Code=>"
codex="Press Enter to open Codex=>"
agent="Press Enter to open cursor-agent=>"
one="How many 1Password=>1"
all=("${cursor_part[@]}" "${claude}" "${yes3}" "${codex}" "${yes3}" "${agent}" "${yes3}" "${one}")
extra_env=""

real() {
  # The real relay: is the format of what s3.sh writes right, and does it read
  # what doctor and ps show?
  local relay="${repo_root}/bin/mcp-repo-relay" binary="${repo_root}/bin/darwin-test/internal/hub.test" name
  only=""
  if [ ! -x "${relay}" ] || [ ! -x "${binary}" ]; then
    echo "FAIL: build bin/mcp-repo-relay and bin/darwin-test/internal/hub.test first (see the head of this file)"
    exit 1
  fi
  new_scene real || return 0
  # shellcheck disable=SC2016
  env -i PATH="${dir}/bin:/usr/bin:/bin" HOME="${dir}/home" TMPDIR="${tmp}" DIR="${dir}" RELAY="${relay}" BINARY="${binary}" \
    GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1 S3="${repo_root}/scripts/manual/e2e/s3.sh" \
    /bin/bash -c '
      source "${S3}"
      # Docker and op must be the fakes before the relay looks for them.
      [ "$(command -v docker)" = "${DIR}/bin/docker" ] && [ "$(command -v op)" = "${DIR}/bin/op" ] || exit 90
      home_dir="${DIR}/home" slapex="${DIR}/slapex" ref_file="${DIR}/ref" homes=("${DIR}/home/.local/state")
      relay_built="${RELAY}" upstream_built="${BINARY}"
      claude_cmd="${DIR}/bin/claude" codex_cmd="${DIR}/bin/codex" agent_cmd="${DIR}/bin/cursor-agent"
      build() { :; }
      ask() { line=y; }
      # Up to the hosts. The key of the hub is then the one of a server that
      # needs neither op nor Docker.
      cursor_host() {
        echo "approved: $(sed "s#${DIR}#DIR#" "${work}/approved" | tr "\n" ";")"
        ask() { return 1; }
        (cd "${work}/repo" && exec "${DIR}/bin/claude") </dev/null || return 1
        echo "host ended"
      }
      # The hub of github cannot start here (its image is a fake): only the
      # selftest of claude does.
      steps
      echo "stopped: ${stopped}"
      echo "selftest: $(selftest claude)"
      echo "front: $(front claude selftest-claude)"
      echo "front github: $(front claude github)"
      saved="${key_github}"
      key_github="$(sed -n "s/^claude //p" <<<"${keys_selftest}")"
      echo "ps: $(relay_in "${homes[0]}" ps | grep -cE "^${key_github} +\"[^\"]*\" +selftest-claude +running +[0-9TZ:-]+ +[0-9TZ:-]+ ")"
      key_github="${saved}"
      hosts_opened=1
      clean_up
      echo "clean_up: $? ${cleanup}"
      ended=1
    ' s3-real >"${dir}/out" 2>"${dir}/err"
  code=$?
  # Whatever happened above: no hub may stay when the folder goes.
  if [ "$(folders)" != 0 ]; then
    (cd "$(echo "${dir}"/home/mrr-s3.*/repo)" && env -i PATH="${dir}/bin:/usr/bin:/bin" HOME="${dir}/home" TMPDIR="${tmp}" "${relay}" stop --root "${PWD}")
  fi
  check "no process is left" "$(/bin/ps -axww -o command= | grep -F "${dir}/home/" | grep -vc grep)" 0
  check status "${code}" 0
  has "op and docker are the ones of doctor" "${dir}/out" "approved: op DIR/bin/op;docker DIR/bin/docker;"
  has "the host ended" "${dir}/out" "host ended"
  has "the hub of the fake upstream is ready" "${dir}/out" "selftest: works"
  has "how the host started it" "${dir}/out" "front: starts=1 alike=yes cwd=root docker=approved op=approved git=found xdg_state_home=unset"
  has "ps shows it in the form that s3.sh reads" "${dir}/out" "ps: 1"
  has "stop and the removal" "${dir}/out" "clean_up: 0 done"
  check "the folder is gone" "$(folders)" 0
  [ "${failures}" = 0 ] || cat "${dir}/out" "${dir}/err"
}

if [ "${only}" = --real ]; then
  real
  echo "e2e s3 test: ${scenes} scenes, ${checks} checks, ${failures} failures"
  [ "${failures}" = 0 ]
  exit
fi

if new_scene all-good; then
  run_s3 "${all[@]}"
  ends 0 "${done_line}"
  gone
  check "hosts, in this order" "$(tr '\n' ' ' <"${dir}/calls")" "cursor claude codex cursor-agent stop "
  check "the servers of each host" "$(tr '\n' ';' <"${dir}/servers")" "cursor github-op-integrated selftest-cursor;claude github-op-integrated selftest-claude;codex github-op-integrated selftest-codex;cursor-agent github-op-integrated selftest-cursor-agent;"
  check "one approval" "$(count "${dir}/op-calls")" 1
  check "the folder and four questions were copied" "$(count "${dir}/clips")" 5
  terminal="cwd=root docker=approved op=approved git=found xdg_state_home=unset"
  check "host lines" "$(field host)" "cursor answer=yes request_to_the_hub=yes starts=1 alike=yes cwd=root docker=none op=none git=found xdg_state_home=unset;claude answer=yes request_to_the_hub=yes starts=1 alike=yes ${terminal};codex answer=yes request_to_the_hub=yes starts=1 alike=yes ${terminal};cursor-agent answer=yes request_to_the_hub=yes starts=1 alike=yes ${terminal};"
  check "selftest lines" "$(field selftest | tr ';' '\n' | cut -d ' ' -f 1-3 | tr '\n' ';')" "cursor works starts=1;claude works starts=1;codex works starts=1;cursor-agent works starts=1;"
  check summary "$(field tools)$(field dialogs)$(field containers_seen)$(field failed_starts)$(field slapex)$(field stopped)$(field not_as_expected)$(field exit)" "read-only 9;1;1;0;same;no;none;0;"
  check versions "$(field version)" "cursor 9.8.7;claude 1.2.3;codex 1.2.3;cursor-agent 1.2.3;"
  check "the container's id" "$(field container | grep -cE '^[0-9a-f]{64};$')" 1
  check "no remote in the clone" "$(cat "${dir}/seen/remotes")" ""
  check "read only" "$(grep -cx '"X-MCP-Readonly" = "true"' "${dir}/seen/github.toml")" 1
  check "idle_timeout" "$(grep -cx 'idle_timeout = "2h"' "${dir}/seen/github.toml")" 1
  # shellcheck disable=SC1003
  check "the reference is quoted" "$(grep -cxF 'GITHUB_TOKEN = "op://V/an \"odd\\\" item/SECRETMARK"' "${dir}/seen/github.toml")" 1
  check "mode of the definition" "$(/usr/bin/stat -f %Lp "${dir}/seen/github.toml")" 600
  check "Codex keeps its other setting" "$(grep -cx 'tool_timeout_sec = 60' "${dir}/seen/codex.toml")" 1
  check "Docker is only asked" "$(cut -d ' ' -f 2 "${dir}/docker-calls" | sort -u | tr '\n' ' ')" "context info ps "
fi

if new_scene not-confirmed; then
  run_s3 "[y/N]=>n"
  ends 1 "$(stopped_line 1)"
  gone
  check stopped "$(field stopped)" "not-confirmed;"
  check "no host, no op" "$(cat "${dir}/calls" "${dir}/op-calls")" ""
fi

if new_scene denied-once; then
  echo no >"${dir}/op-denies"
  run_s3 "${confirm}" "${open_cursor}" "ended before it was ready=>!again" "${yes3}" "${quit}" "${claude}" "${yes3}" "${codex}" "${yes3}" "${agent}" "${yes3}" "How many 1Password=>2"
  ends 2 "$(stopped_line 2)"
  gone
  check "is noted" "$(field failed_starts)$(field dialogs)$(field not_as_expected)" "1;2;dialogs;"
  check "both starts of Cursor" "$(field host | tr ';' '\n' | grep '^cursor ' | cut -d ' ' -f 1-4)" "cursor answer=yes request_to_the_hub=yes starts=2"
fi

if new_scene denied-and-given-up; then
  echo no >"${dir}/op-denies"
  run_s3 "${confirm}" "${open_cursor}" "ended before it was ready=>q" "cleaning up=>!quit"
  ends 1 "$(stopped_line 1)"
  gone
  check stopped "$(field stopped)$(field failed_starts)" "gave-up;1;"
  hasnot "no question" "${dir}/clips" "Use only"
fi

if new_scene never-ready; then
  run_s3 "${confirm}"
  ends 1 "$(stopped_line 1)"
  gone
  check stopped "$(field stopped)" "not-ready;"
fi

if new_scene write-tool; then
  echo "${read_nine} issue_write merge_pull_request" >"${dir}/tools"
  run_s3 "${confirm}" "${open_cursor}" "do not paste=>!quit"
  ends 1 "$(stopped_line 1)"
  gone
  check tools "$(field stopped)$(field tools)" "tools;not-as-expected write=1 other=1 missing=0;"
  hasnot "no question" "${dir}/clips" "Use only"
  hasnot "no question is shown" "${dir}/err" "Use only"
fi

if new_scene tool-missing; then
  echo "${read_nine% *}" >"${dir}/tools"
  run_s3 "${confirm}" "${open_cursor}" "do not paste=>!quit"
  ends 1 "$(stopped_line 1)"
  check tools "$(field tools)" "not-as-expected write=0 other=0 missing=1;"
  hasnot "no question" "${dir}/clips" "Use only"
fi

if new_scene tools-silent tools-silent; then
  run_s3 "${confirm}" "${open_cursor}" "got no answer=>!quit"
  ends 1 "$(stopped_line 1)"
  gone
  check tools "$(field tools)" "no-answer;"
fi

# The host of the terminal passes XDG_STATE_HOME on, and Cursor has none.
if new_scene two-hubs; then
  extra_env="XDG_STATE_HOME=${dir}/home/other-state"
  mkdir "${dir}/home/other-state"
  run_s3 "${cursor_part[@]}" "${claude}" "${yes3}"
  extra_env=""
  ends 1 "$(stopped_line 1)"
  gone
  check hubs "$(field stopped)$(field hubs)" "more-than-one-hub;2;"
  check "no further host" "$(tr '\n' ' ' <"${dir}/calls")" "cursor claude stop stop "
fi

if new_scene hub-gone hub-ends-claude; then
  run_s3 "${cursor_part[@]}" "${claude}" "${yes3}"
  ends 1 "$(stopped_line 1)"
  gone
  check hubs "$(field stopped)$(field hubs)" "hub-gone;0;"
fi

if new_scene another-hub hub-changes-claude; then
  run_s3 "${cursor_part[@]}" "${claude}" "${yes3}"
  ends 1 "$(stopped_line 1)"
  gone
  check hubs "$(field stopped)$(field hubs)" "another-hub;changed;"
fi

if new_scene host-does-not-start no-start-claude; then
  run_s3 "${cursor_part[@]}" "${claude}" "Open it once more?=>y" "${claude}" "Open it once more?=>n" "answer all three=>n" \
    "${codex}" "${yes3}" "${agent}" "${yes3}" "${one}"
  ends 2 "$(stopped_line 2)"
  gone
  check "what is not as expected" "$(field not_as_expected)" "claude-answer claude-request claude-start;"
  check "the host line" "$(field host | tr ';' '\n' | grep '^claude')" "claude answer=no request_to_the_hub=no starts=0 alike=yes"
fi

if new_scene host-starts-later no-start-once-codex owner-check-fails cursor-runs; then
  run_s3 "${confirm}" "quit Cursor completely (Cmd-Q) first=>" "${open_cursor}" "${yes3}" "${quit}" "${claude}" "${yes3}" "${codex}" "Open it once more?=>y" "${codex}" "${yes3}" "${agent}" "${yes3}" "How many 1Password=>two" "How many 1Password=>2"
  ends 2 "$(stopped_line 2)"
  gone
  check "what is not as expected" "$(field not_as_expected)$(field dialogs)" "dialogs;2;"
  check "#34 is noted, and no failure" "$(field selftest | tr ';' '\n' | grep '^codex' | cut -d ' ' -f 1-2)" "codex owner-check-fails"
fi

if new_scene stop-fails stop-fails; then
  run_s3 "${all[@]}"
  ends 3 "$(stopped_line 3)"
  kept hub-not-stopped
fi

if new_scene container-stays container-stays; then
  run_s3 "${all[@]}"
  ends 3 "$(stopped_line 3)"
  kept container-left-or-unknown
  check "its id is noted" "$(field container)" "$(find "${dir}/ct" -type f -exec basename {} \;);"
fi

if new_scene other-daemon changes-daemon-cursor-agent; then
  run_s3 "${all[@]}"
  ends 3 "$(stopped_line 3)"
  kept container-left-or-unknown
fi

if new_scene other-mark changes-mark-cursor-agent; then
  run_s3 "${all[@]}"
  ends 3 "$(stopped_line 3)"
  kept folder-left
fi

if new_scene cursor-stays-open; then
  run_s3 "${confirm}" "${open_cursor}" "${yes3}"
  ends 3 "$(stopped_line 3)"
  kept host-open
  check stopped "$(field stopped)" "host-open;"
fi

if new_scene slapex-changes changes-slapex-claude; then
  run_s3 "${all[@]}"
  ends 2 "$(stopped_line 2)"
  gone
  check slapex "$(field slapex)$(field not_as_expected)" "changed;slapex;"
fi

if new_scene summary-lost loses-summary-claude; then
  run_s3 "${all[@]}"
  ends 0 "$(lost_line 0)"
fi

for how in term hup; do
  if new_scene "interrupted-${how}-waiting"; then
    run_s3 "${confirm}" "Paste nothing yet=>!${how}"
    ends 130 "$(stopped_line 130)"
    gone
    check stopped "$(field stopped)" "interrupted;"
  fi
done
if new_scene interrupted-at-a-question; then
  run_s3 "${confirm}" "${open_cursor}" "answer all three=>!term" "cleaning up=>!quit"
  ends 130 "$(stopped_line 130)"
  gone
fi

if new_scene doctor-fails doctor-fails; then
  run_s3
  ends 1 "$(stopped_line 1)"
  gone
  check stopped "$(field stopped)" "doctor;"
fi

if new_scene build-fails build-fails; then
  run_s3
  ends 1 "$(stopped_line 1)"
  check "nothing was made" "$(folders)$(field cleanup)" "0nothing-made;"
fi

# What the clone may not have.
odd() {
  new_scene "$1" || return 0
  shift
  "$@"
  scene_git switch -q main && scene_git add -A && scene_git -c user.name=t -c user.email=t@example.invalid commit -q -m odd
  run_s3
  ends 1 "$(stopped_line 1)"
  gone
  check stopped "$(field stopped)" "config;"
}
two_servers() { printf '%s\n' '{"mcpServers":{"github-op-integrated":{"command":"x"},"other":{"command":"y"}}}' >"${dir}/slapex/.mcp.json"; }
two_tables() { printf '%s\n' '[mcp_servers.other]' 'command = "y"' >>"${dir}/slapex/.codex/config.toml"; }
has_definition() { mkdir -p "${dir}/slapex/.config/mcp-repo-relay" && echo x >"${dir}/slapex/.config/mcp-repo-relay/github.toml"; }
no_file() { rm "${dir}/slapex/.cursor/mcp.json"; }
odd another-server two_servers
odd another-table two_tables
odd definition-there has_definition
odd no-configuration no_file

# What the reference file may not be.
bad_ref() {
  new_scene "$1" || return 0
  shift
  "$@"
  run_s3
  ends 1 "$(stopped_line 1)"
  gone
  check stopped "$(field stopped)" "config;"
}
ref_mode() { chmod 644 "${dir}/ref"; }
ref_lines() { printf 'op://V/i/f\nSECRETMARK\n' >"${dir}/ref"; }
ref_form() { echo "V/i/SECRETMARK" >"${dir}/ref"; }
bad_ref ref-mode ref_mode
bad_ref ref-two-lines ref_lines
bad_ref ref-form ref_form

# Arguments and the environment: nothing is made.
refused() {
  ends 1 "$(stopped_line 1)"
  check "no result, no folder" "$(find "${dir}" -maxdepth 2 \( -name results -o -name 'mrr-s3.*' \) | wc -l | tr -d ' ')" 0
}
if new_scene no-slapex; then run_s3 -- --op-ref-file "${dir}/ref"; refused; fi
if new_scene no-ref; then run_s3 -- --slapex "${dir}/slapex"; refused; fi
if new_scene ref-not-there; then run_s3 -- --op-ref-file "${dir}/none" --slapex "${dir}/slapex"; refused; fi
if new_scene two-refs; then run_s3 -- --op-ref-file "${dir}/ref" "${dir}/ref2" --slapex "${dir}/slapex"; refused; fi
if new_scene slapex-below; then run_s3 -- --op-ref-file "${dir}/ref" --slapex "${dir}/slapex/.codex"; refused; fi
if new_scene docker-host; then
  extra_env="DOCKER_HOST=x"
  run_s3
  extra_env=""
  refused
fi
if new_scene no-codex; then
  rm "${dir}/bin/codex"
  run_s3
  refused
fi
if new_scene help; then
  run_s3 -- --help
  check status "${code}" 0
  has "the usage" "${dir}/out" "Usage: scripts/manual/e2e/s3.sh"
fi

if [ -n "${only}" ] && [ "${failures}" != 0 ]; then
  echo "--- the output of s3.sh"
  cat "${dir}/err"
  echo "--- the summary"
  cat "${summary}"
fi
echo "e2e s3 test: ${scenes} scenes, ${checks} checks, ${failures} failures"
[ "${failures}" = 0 ]
