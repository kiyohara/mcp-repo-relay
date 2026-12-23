#!/usr/bin/env bash
# Test scripts/manual/e2e/s3.sh and its s3-*.sh and s3-*.pl against fakes
# (s3-fake/): no host, op, Docker or slapex is used. Each scene sources s3.sh,
# with a HOME, a small git repository in the place of slapex, and a PATH of its
# own (<scene>/bin:/usr/bin:/bin), and types the answers when s3.sh asks.
#
#   scripts/manual/e2e/test/s3.sh          all scenes (some minutes)
#   scripts/manual/e2e/test/s3.sh <scene>  one scene
#   scripts/manual/e2e/test/s3.sh --real   only: what s3.sh writes and reads,
#       with the real bin/mcp-repo-relay and the test binaries of internal/hub
#       and internal/e2e/harness (built before, as build in s3.sh does it). It
#       starts one hub with the fake upstream. docker, op and the host are still
#       the fakes; the binary of the harness only finds op and docker.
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
      harness_built="${FAKES}/harness"
      limit_ready=30 limit_close=8 limit_close_interrupted=8 limit_answer=5 limit_gone=2
      require_terminal() { :; }
      build() { [ ! -e "${DIR}/knob/build-fails" ]; }
      cursor_runs() { [ -e "${DIR}/knob/cursor-runs" ] && rm "${DIR}/knob/cursor-runs"; }
      cursor_version() { if [ -e "${DIR}/knob/odd-version-cursor" ]; then echo 9.8.SECRETMARK; else echo 9.8.7; fi; }
      to_clipboard() {
        [ ! -e "${DIR}/knob/interrupted-copy" ] || kill -TERM $$
        [ ! -e "${DIR}/knob/copy-fails" ] && printf "%s\n" "$1" >>"${DIR}/clips"
      }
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
  check "only MCP on the stdout of the servers" "$(ls "${dir}/stdout-bad" 2>/dev/null)" ""
  [ -e "${dir}/knob/changes-slapex-claude" ] || [ -e "${dir}/knob/breaks-slapex-claude" ] || check "slapex is as before" "$(slapex_sum)" "${before}"
}
# ends <status> <last line>
ends() {
  check status "${code}" "$1"
  check "last line" "$(tail -n 1 "${dir}/err")" "$2"
  check "one last line" "$(grep -cE '^e2e-s3: (DONE|STOPPED)' "${dir}/err")" 1
}
field() { awk -F '\t' -v k="$1" '$1 == k { printf "%s;", $2 }' "${summary}"; }
# why: of every host line, where the relay was started, and the word of it
why() { field host | tr ';' '\n' | grep -oE '^c.* answer|cwd=[a-z]+|start=.*' | tr '\n' ';'; }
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

# another op, for a host that has it first in its PATH
other_op() { mkdir "${dir}/other" && cp "${fakes}/op" "${dir}/other/op"; }

real() {
  # The real relay: is the format of what s3.sh writes right, and does it read
  # what doctor and ps show?
  local relay="${repo_root}/bin/mcp-repo-relay" binary="${repo_root}/bin/darwin-test/internal/hub.test"
  local harness="${repo_root}/bin/e2e/s3-harness.test"
  only=""
  if [ ! -x "${relay}" ] || [ ! -x "${binary}" ] || [ ! -x "${harness}" ]; then
    echo "FAIL: build bin/mcp-repo-relay, bin/darwin-test/internal/hub.test and bin/e2e/s3-harness.test first (see the head of this file)"
    exit 1
  fi
  new_scene real || return 0
  other_op
  # shellcheck disable=SC2016
  env -i PATH="${dir}/bin:/usr/bin:/bin" HOME="${dir}/home" TMPDIR="${tmp}" DIR="${dir}" RELAY="${relay}" BINARY="${binary}" HARNESS="${harness}" \
    GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1 S3="${repo_root}/scripts/manual/e2e/s3.sh" \
    /bin/bash -c '
      source "${S3}"
      # Docker and op must be the fakes before the relay looks for them.
      [ "$(command -v docker)" = "${DIR}/bin/docker" ] && [ "$(command -v op)" = "${DIR}/bin/op" ] || exit 90
      home_dir="${DIR}/home" slapex="${DIR}/slapex" ref_file="${DIR}/ref" homes=("${DIR}/home/.local/state")
      relay_built="${RELAY}" upstream_built="${BINARY}" harness_built="${HARNESS}"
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
        # Another op comes first in the PATH: the relay is not started.
        (cd "${work}/repo" && PATH="${DIR}/other:${PATH}" exec "${work}/bin/s3-front.sh" codex github) </dev/null
      }
      # The hub of github cannot start here (its image is a fake): only the
      # selftest of claude does.
      steps
      echo "stopped: ${stopped}"
      echo "selftest: $(selftest claude)"
      echo "front: $(front claude selftest-claude)"
      echo "front github: $(front claude github)"
      echo "front other: $(front codex github)"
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
  has "how the host started it" "${dir}/out" "front: starts=1 alike=yes cwd=root docker=approved op=approved git=found xdg_state_home=unset start=relay"
  has "the op and docker of the harness are the approved ones" "${dir}/out" "front github: starts=1 alike=yes cwd=root docker=approved op=approved git=found xdg_state_home=unset start=relay"
  has "another op is refused" "${dir}/out" "front other: starts=1 alike=yes cwd=root docker=approved op=other git=found xdg_state_home=unset start=other-op refused=other-op"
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
  terminal="cwd=root docker=approved op=approved git=found xdg_state_home=unset start=relay"
  check "host lines" "$(field host)" "cursor answer=yes request_to_the_hub=yes starts=1 alike=yes cwd=root docker=none op=none git=found xdg_state_home=unset start=relay;claude answer=yes request_to_the_hub=yes starts=1 alike=yes ${terminal};codex answer=yes request_to_the_hub=yes starts=1 alike=yes ${terminal};cursor-agent answer=yes request_to_the_hub=yes starts=1 alike=yes ${terminal};"
  check "selftest lines" "$(field selftest | tr ';' '\n' | cut -d ' ' -f 1-3 | tr '\n' ';')" "cursor works starts=1;claude works starts=1;codex works starts=1;cursor-agent works starts=1;"
  check summary "$(field tools)$(field dialogs)$(field containers_seen)$(field failed_starts)$(field slapex)$(field stopped)$(field not_as_expected)$(field exit)" "read-only 9;1;1;0;same;no;none;0;"
  check versions "$(field version)" "cursor 9.8.7;claude 1.2.3;codex 1.2.3;cursor-agent 1.2.3;"
  check "how the hosts ended" "$(field host_end)$(field container_looks_missed)" "claude 0;codex 0;cursor-agent 0;0;"
  has "the question is said to be copied" "${dir}/err" "The question for Cursor (it is in the clipboard):"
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
  check tools "$(field stopped)$(field tools)" "tools;not-as-expected write=1 other=1 missing=0 twice=0;"
  hasnot "no question" "${dir}/clips" "Use only"
  hasnot "no question is shown" "${dir}/err" "Use only"
fi

# Nine tools and one of them twice; a further page; a relay that answers, and
# then fails.
tools_not_as_expected() {
  run_s3 "${confirm}" "${open_cursor}" "do not paste=>!quit"
  ends 1 "$(stopped_line 1)"
  gone
  check tools "$(field stopped)$(field tools)" "tools;$1;"
  hasnot "no question" "${dir}/clips" "Use only"
}
if new_scene tool-twice; then
  echo "${read_nine} issue_read" >"${dir}/tools"
  tools_not_as_expected "not-as-expected write=0 other=0 missing=0 twice=1"
fi
if new_scene tools-more-pages tools-more; then tools_not_as_expected more-pages; fi
if new_scene tools-relay-fails relay-ends-badly; then tools_not_as_expected no-answer; fi

if new_scene tool-missing; then
  echo "${read_nine% *}" >"${dir}/tools"
  run_s3 "${confirm}" "${open_cursor}" "do not paste=>!quit"
  ends 1 "$(stopped_line 1)"
  check tools "$(field tools)" "not-as-expected write=0 other=0 missing=1 twice=0;"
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

# Two names of one state home: the second is a link that comes only with the
# hub. A row of another repository that is unknown changes nothing.
if new_scene one-state-home links-state-cursor other-repo-unknown; then
  extra_env="XDG_STATE_HOME=${dir}/home/other-state"
  run_s3 "${all[@]}"
  extra_env=""
  ends 0 "${done_line}"
  gone
fi

# What cannot be seen is not "no hub".
if new_scene state-home-unreadable breaks-ps-cursor; then
  extra_env="XDG_STATE_HOME=${dir}/home/other-state"
  mkdir "${dir}/home/other-state"
  run_s3 "${confirm}" "${open_cursor}" "cannot be told which hubs=>!quit"
  extra_env=""
  ends 3 "$(stopped_line 3)"
  kept hub-left-or-unknown
  check stopped "$(field stopped)$(field hubs)" "cannot-tell;unknown;"
  hasnot "no question" "${dir}/clips" "Use only"
fi
if new_scene no-pid no-pid; then
  run_s3 "${confirm}" "${open_cursor}" "cannot be told which hubs=>!quit"
  ends 1 "$(stopped_line 1)"
  gone
  check stopped "$(field stopped)$(field hubs)" "cannot-tell;unknown;"
fi

# One hub runs, and another one starts in the other state home.
if new_scene second-hub-starts second-hub-starts; then
  extra_env="XDG_STATE_HOME=${dir}/home/other-state"
  mkdir "${dir}/home/other-state"
  run_s3 "${cursor_part[@]}" "${claude}" "${yes3}"
  extra_env=""
  ends 1 "$(stopped_line 1)"
  gone
  check hubs "$(field stopped)$(field hubs)" "hub-busy;busy;"
fi
# ps ends with 2, and no row tells why.
if new_scene ps-not-whole ps-not-whole; then
  run_s3 "${confirm}" "${open_cursor}" "cannot be told which hubs=>!quit"
  ends 3 "$(stopped_line 3)"
  kept hub-left-or-unknown
  check stopped "$(field stopped)$(field hubs)" "cannot-tell;unknown;"
fi

# The host would make the relay use another op: no relay, no op.
if new_scene other-op other-op-cursor; then
  other_op
  run_s3 "${confirm}" "${open_cursor}" "the relay was not started=>!quit"
  ends 1 "$(stopped_line 1)"
  gone
  check "is noted" "$(field stopped)$(field host)" "refused;cursor starts=1 alike=yes cwd=root docker=none op=other git=found xdg_state_home=unset start=other-op refused=other-op;"
  check "no op ran" "$(count "${dir}/op-calls")" 0
  has "the host is told in one fixed line" "${dir}/cursor-err" "s3-front: the relay was not started (other-op)"
fi
# Another Docker, and another folder.
if new_scene host-refused docker-host-claude cwd-codex; then
  run_s3 "${cursor_part[@]}" "${claude}" "answer all three=>n" "${codex}" "answer all three=>n" "${agent}" "${yes3}" "${one}"
  ends 2 "$(stopped_line 2)"
  gone
  check "what is not as expected" "$(field not_as_expected)" "claude-answer claude-request claude-refused codex-answer codex-request codex-refused;"
  check "why" "$(why)" "cursor answer;cwd=root;start=relay;claude answer;cwd=root;start=other-daemon refused=other-daemon;codex answer;cwd=other;start=not-in-the-clone refused=not-in-the-clone;cursor-agent answer;cwd=root;start=relay;"
  check "the hub was not asked for more" "$(count "${dir}/op-calls")" 1
fi
# A state home that s3.sh does not look at, by XDG_STATE_HOME and by HOME.
if new_scene other-state-home third-state-claude other-home-codex; then
  run_s3 "${cursor_part[@]}" "${claude}" "answer all three=>n" "${codex}" "answer all three=>n" "${agent}" "${yes3}" "${one}"
  ends 2 "$(stopped_line 2)"
  gone
  check "what is not as expected" "$(field not_as_expected)" "claude-answer claude-request claude-refused codex-answer codex-request codex-refused;"
  check "why" "$(why)" "cursor answer;cwd=root;start=relay;claude answer;cwd=root;start=other-state-home refused=other-state-home;codex answer;cwd=root;start=other-state-home refused=other-state-home;cursor-agent answer;cwd=root;start=relay;"
  check "the selftests too" "$(field selftest | tr ';' '\n' | cut -d ' ' -f 1-2 | tr '\n' ';')" "cursor works;claude not-started;codex not-started;cursor-agent works;"
  check "no hub elsewhere" "$(find "${dir}/home/third-state" "${dir}/home/other-home" 2>/dev/null)" ""
fi
# In a repository in the clone; and with a line break in PATH.
if new_scene nested nested-claude path-newline-codex; then
  run_s3 "${cursor_part[@]}" "${claude}" "answer all three=>n" "${codex}" "answer all three=>n" "${agent}" "${yes3}" "${one}"
  ends 2 "$(stopped_line 2)"
  gone
  check "why" "$(why)" "cursor answer;cwd=root;start=relay;claude answer;cwd=below;start=not-in-the-clone refused=not-in-the-clone;codex answer;cwd=root;start=cannot-tell refused=cannot-tell;cursor-agent answer;cwd=root;start=relay;"
fi
# Only the selftest of Cursor is refused: no question.
if new_scene selftest-refused selftest-elsewhere-cursor; then
  run_s3 "${confirm}" "${open_cursor}" "the relay was not started=>!quit"
  ends 1 "$(stopped_line 1)"
  gone
  check stopped "$(field stopped)$(field selftest | grep -o 'refused=.*')" "refused;refused=not-in-the-clone;"
  hasnot "no question" "${dir}/clips" "Use only"
fi
# A note that is not whole; and a refusal after a good start.
if new_scene notes-odd cuts-note-codex starts-elsewhere-claude; then
  run_s3 "${all[@]}"
  ends 2 "$(stopped_line 2)"
  gone
  check "what is not as expected" "$(field not_as_expected)" "claude-refused codex-notes;"
  check "the refusal is kept" "$(field host | tr ';' '\n' | grep '^claude' | grep -oE 'starts=.* alike=[a-z]+|start=.*' | tr '\n' ';')" "starts=2 alike=no;start=relay refused=not-in-the-clone;"
  check "the note is not taken for a start" "$(field selftest | tr ';' '\n' | grep '^codex')" "codex works starts=0 alike=yes unreadable=yes"
fi
for how in fails three cut; do
  if new_scene "resolve-${how}" "resolve-${how}"; then
    run_s3
    ends 1 "$(stopped_line 1)"
    gone
    check stopped "$(field stopped)" "resolve;"
  fi
done

# s3-front.sh by itself: only the servers of the configuration.
if new_scene front-arguments; then
  front_work="${dir}/home/mrr-s3.AAAAAA"
  mkdir -p "${front_work}/bin" "${front_work}/front" "${front_work}/repo"
  cp "${repo_root}/scripts/manual/e2e/s3-front.sh" "${fakes}/relay" "${front_work}/bin/"
  mv "${front_work}/bin/relay" "${front_work}/bin/mcp-repo-relay"
  : >"${front_work}/approved"
  echo "${dir}/home/.local/state" >"${front_work}/homes"
  for how in "cursor stop" "cursor selftest-claude" "stop github" "cursor github --root" "cursor" ""; do
    # shellcheck disable=SC2086
    (cd "${front_work}/repo" && env -i PATH=/usr/bin:/bin HOME="${dir}/home" "${front_work}/bin/s3-front.sh" ${how}) </dev/null >"${dir}/out" 2>"${dir}/err"
    check "the arguments <${how}>" "$?$(cat "${dir}/out" "${dir}/err")" "1s3-front: not started by the configuration of s3.sh"
  done
  check "no note, no relay" "$(find "${front_work}/front" -type f)$(cat "${dir}/calls")" ""
fi

# Nothing can be copied; the hosts end with other statuses; a version that is
# not of the form.
if new_scene odd-hosts copy-fails exits-7-claude killed-codex odd-version-cursor odd-version-claude selftest-silent; then
  run_s3 "${all[@]}"
  ends 2 "$(stopped_line 2)"
  gone
  check "how the hosts ended" "$(field host_end)$(field not_as_expected)" "claude 7;codex 137;cursor-agent 0;codex-end;"
  check versions "$(field version)" "cursor unknown;claude unknown;codex 1.2.3;cursor-agent 1.2.3;"
  has "the question can be copied by hand" "${dir}/err" "The question for Cursor (it could NOT be copied: select it here and copy it, or type it):"
  hasnot "nothing is said to be copied" "${dir}/err" "in the clipboard"
  check "ready is not works" "$(field selftest | tr ';' '\n' | cut -d ' ' -f 1-2 | tr '\n' ';')" "cursor works;claude ready-only;codex works;cursor-agent works;"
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

# The containers could never be looked at after the start; and Docker shows none
# while the hub runs.
if new_scene docker-silent docker-silent-cursor; then
  run_s3 "${all[@]}"
  ends 3 "$(stopped_line 3)"
  kept container-left-or-unknown
  check "is noted" "$(field not_as_expected)$(field container)$(field containers_seen)" "container-look;0;"
fi
# Docker says who it is, and fails; and it could not be asked while the first hub
# started and ended.
if new_scene docker-info-fails info-ends-badly-cursor-agent; then
  run_s3 "${all[@]}"
  ends 3 "$(stopped_line 3)"
  kept container-left-or-unknown
fi
if new_scene docker-silent-once docker-silent-once-cursor; then
  echo no >"${dir}/op-denies"
  run_s3 "${confirm}" "${open_cursor}" "ended before it was ready=>!again" "${yes3}" "${quit}" "${claude}" "${yes3}" "${codex}" "${yes3}" "${agent}" "${yes3}" "How many 1Password=>2"
  ends 3 "$(stopped_line 3)"
  kept container-left-or-unknown
  check "is noted" "$(field not_as_expected)$(field container_looks_missed)$(field containers_seen)" "container-look dialogs;1;1;"
fi
if new_scene container-hidden container-hidden; then
  run_s3 "${all[@]}"
  ends 3 "$(stopped_line 3)"
  kept container-never-seen
fi

# stop ends well, and something of a selftest is left.
if new_scene selftest-left selftest-left; then
  run_s3 "${all[@]}"
  ends 3 "$(stopped_line 3)"
  kept hub-left-or-unknown
fi

# A hub is stopped, and ps tells that a record could not be read.
if new_scene stopped-warned stopped-warned; then
  run_s3 "${all[@]}"
  ends 3 "$(stopped_line 3)"
  kept hub-left-or-unknown
fi

# The hub of the selftest is another one after the request of s3.sh; and a link
# is where its answers go.
if new_scene selftest-replaced selftest-replaced links-answers-codex; then
  echo mine >"${dir}/victim"
  run_s3 "${all[@]}"
  ends 0 "${done_line}"
  gone
  check "is not works" "$(field selftest | tr ';' '\n' | cut -d ' ' -f 1-2 | tr '\n' ';')" "cursor works;claude replaced;codex ready-only;cursor-agent works;"
  check "nothing is written through the link" "$(cat "${dir}/victim")" mine
fi

# The folder, or the clone in it, is another one than this run made: nothing is
# stopped (it could be another repository's), and nothing is removed.
for how in changes-mark swaps-clone; do
  if new_scene "folder-${how}" "${how}-cursor-agent"; then
    run_s3 "${all[@]}"
    ends 3 "$(stopped_line 3)"
    kept folder-changed
    check "nothing is stopped" "$(grep -c stop "${dir}/calls")" 0
  fi
done
# It changes after the first stop: the other four are not stopped.
if new_scene folder-changes-between-stops stop-changes-mark; then
  run_s3 "${all[@]}"
  ends 3 "$(stopped_line 3)"
  kept folder-changed
  check "the rest still runs" "$(find "${dir}/home/.local/state/mcp-repo-relay" -name running | wc -l | tr -d ' ')" 4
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

# slapex without a change, and git status cannot be told at the end.
if new_scene slapex-unreadable breaks-slapex-claude; then
  rm "${dir}/slapex/untracked"
  run_s3 "${all[@]}"
  ends 2 "$(stopped_line 2)"
  gone
  check slapex "$(field slapex)$(field not_as_expected)" "unknown;slapex;"
fi

if new_scene summary-elsewhere swaps-results-claude; then
  run_s3 "${all[@]}"
  ends 2 "$(lost_line 2)"
  check "nothing is written" "$(find "${dir}/results" -type f)" ""
fi
if new_scene summary-lost loses-summary-claude; then
  run_s3 "${all[@]}"
  ends 2 "$(lost_line 2)"
fi
if new_scene summary-linked links-summary-claude; then
  run_s3 "${all[@]}"
  ends 2 "$(lost_line 2)"
  check "nothing is written through the link" "$(ls "${dir}/linked-to" 2>/dev/null)" ""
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

if new_scene interrupted-copy interrupted-copy; then
  run_s3 "${confirm}"
  ends 130 "$(stopped_line 130)"
  gone
  hasnot "Cursor is not to be opened" "${dir}/err" "Open Cursor from the Dock"
fi
if new_scene interrupted-before-the-question; then
  run_s3 "${confirm}" "${open_cursor}" "looking at its tools=>!term" "cleaning up=>!quit"
  ends 130 "$(stopped_line 130)"
  gone
  hasnot "no question" "${dir}/clips" "Use only"
  hasnot "no question is shown" "${dir}/err" "Use only"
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

# A folder of slapex is a link to a folder outside of it (here in the scene; it
# could be the one of a host in the user's home): nothing is written there.
outside_sum() { (cd "${dir}/outside" && find . | sort && find . -type f -exec cksum {} + | sort); }
linked() {
  new_scene "linked$1" || return 0
  if [ -e "${dir}/slapex/$1" ]; then
    mv "${dir}/slapex/$1" "${dir}/outside"
  else
    mkdir -p "${dir}/outside" "$(dirname "${dir}/slapex/$1")"
  fi
  ln -s "${dir}/outside" "${dir}/slapex/$1"
  scene_git switch -q main && scene_git add -A && scene_git -c user.name=t -c user.email=t@example.invalid commit -q -m linked
  local outside
  outside="$(outside_sum)"
  run_s3
  ends 1 "$(stopped_line 1)"
  gone
  check stopped "$(field stopped)" "config;"
  check "nothing is written outside" "$(outside_sum)" "${outside}"
}
linked .cursor
linked .codex
linked .config
linked .config/mcp-repo-relay
# The link comes while a host is open: the file is written again for cursor-agent.
if new_scene linked-later links-folder-codex; then
  mkdir "${dir}/outside"
  cp "${dir}/slapex/.cursor/mcp.json" "${dir}/outside/"
  outside="$(outside_sum)"
  run_s3 "${cursor_part[@]}" "${claude}" "${yes3}" "${codex}" "${yes3}"
  ends 1 "$(stopped_line 1)"
  gone
  check stopped "$(field stopped)" "config;"
  check "nothing is written outside" "$(outside_sum)" "${outside}"
fi

# Parts of s3.sh by themselves.
if new_scene parts; then
  mkdir -p "${dir}/a/mcp-repo-relay/0123456789abcdef" "${dir}/b/mcp-repo-relay/0123456789abcdef"
  echo "level=ERROR msg=\"the owner check of the upstream's port does not work on this system (x)\"" >"${dir}/a/mcp-repo-relay/0123456789abcdef/hub.log"
  echo 'level=INFO msg="hub is ready"' >"${dir}/b/mcp-repo-relay/0123456789abcdef/hub.log"
  ln -s "${dir}/a" "${dir}/link"
  # shellcheck disable=SC2016
  env -i PATH=/usr/bin:/bin HOME="${dir}/home" DIR="${dir}" S3="${repo_root}/scripts/manual/e2e/s3.sh" /bin/bash -c '
    source "${S3}"
    ended=1
    for text in "2.1.5 (Claude Code)" "codex-cli 0.30.0" "2026.11.05-abc123f" v1.2 1.2.SECRETMARK 1.2SECRETMARK SECRETMARK "" 1 1234567.1 1.2.3.4.5.6; do
      printf "%s;" "$(version_of "${text}")"
    done
    echo
    version_of "$(printf "a line\ncodex 3.4.5\n6.7.8\n")"
    for path in "${DIR}/link/x/y/" "${DIR}/link" "${DIR}/link/x/../y" /none/x; do
      real_path "${path}" | sed "s#^${DIR}#DIR#"
    done
    keys_selftest="codex 0123456789abcdef"
    answers() { echo works; }
    homes=("${DIR}/a" "${DIR}/b"); selftest codex
    homes=("${DIR}/b" "${DIR}/a"); selftest codex
    homes=("${DIR}/b"); selftest codex
    answers() { echo ready-only; }; selftest codex
    homes=("${DIR}/none"); selftest codex
  ' >"${dir}/out" 2>&1
  check "versions, paths, and the worst word of selftest" "$(tr '\n' '|' <"${dir}/out")" "2.1.5;0.30.0;2026.11.05;1.2;unknown;unknown;unknown;unknown;unknown;unknown;unknown;|3.4.5|DIR/a/x/y|DIR/a|/none/x|owner-check-fails|owner-check-fails|works|ready-only|not-started|"
fi
if new_scene tools-answers; then
  # tools_say <what it says> <the answer to tools/list> [the one to initialize]
  tools_say() {
    printf '%s\n' "${3:-${first}}" "$2" >"${dir}/answers"
    check "$2" "$(/usr/bin/perl "${repo_root}/scripts/manual/e2e/s3-tools.pl" "${dir}/answers" "a b" "w" 2>&1)" "$1"
  }
  first='{"jsonrpc":"2.0","id":1,"result":{}}'
  ok='"jsonrpc":"2.0","id":2'
  a='{"name":"a"}' b='{"name":"b"}'
  tools_say "read-only 2" "{${ok},\"result\":{\"tools\":[${a},${b}]}}"
  tools_say "not-as-expected write=1 other=1 missing=1 twice=1" "{${ok},\"result\":{\"tools\":[${a},${a},{\"name\":\"w\"},{\"name\":\"SECRETMARK\"}]}}"
  tools_say more-pages "{${ok},\"result\":{\"tools\":[${a},${b}],\"nextCursor\":\"\"}}"
  tools_say not-of-the-form "{${ok},\"result\":{\"tools\":[${a},${b},{\"name\":1}]}}"
  tools_say not-of-the-form "{${ok},\"result\":{\"tools\":[${a},${b},{\"name\":null}]}}"
  tools_say not-of-the-form "{${ok},\"result\":{\"tools\":[${a},${b},\"a\"]}}"
  tools_say not-of-the-form "{${ok},\"result\":{\"tools\":{}}}"
  tools_say no-answer "{${ok},\"error\":{\"code\":1},\"result\":{\"tools\":[${a},${b}]}}"
  tools_say no-answer "{\"jsonrpc\":\"2.0\",\"id\":3,\"result\":{\"tools\":[${a},${b}]}}"
  tools_say not-of-the-form "SECRETMARK"
  tools_say no-answer "{${ok},\"result\":{\"tools\":[${a},${b}]}}" '{"jsonrpc":"2.0","id":1,"error":{}}'
fi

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

if [ -n "${only}" ] && [ "${failures}" != 0 ] && [ -e "${dir}/err" ]; then
  echo "--- the output of s3.sh"
  cat "${dir}/err"
  echo "--- the summary"
  cat "${summary}"
fi
echo "e2e s3 test: ${scenes} scenes, ${checks} checks, ${failures} failures"
[ "${failures}" = 0 ]
