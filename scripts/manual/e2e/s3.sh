#!/usr/bin/env bash
# The host checks of the attended session S3 in one command
# (docs/runbooks/s3.md): #45, #59, #34 and section 9 of docs/manual-test.md.
# Only the user runs it, on the Mac, from a terminal: it opens MCP hosts, and
# the hub that they start runs the real 1Password CLI and a real container.
#
#   scripts/manual/e2e/s3.sh --op-ref-file <path> --slapex <folder>
#
# What it does, in order:
#   1. It builds the relay and the fake upstream (in the dev container).
#   2. It clones slapex (its branch main) into a new folder of its own,
#      ~/mrr-s3.<random>, without a remote. slapex is only read. In the clone,
#      the server github-op-integrated of the hosts starts the relay (through
#      s3-front.sh, which notes how the host started it), with the preset
#      github, read only, and the E2E token. Each host also gets a server
#      selftest-<host> with a fake upstream and no secret (#34).
#   3. It shows which op and docker the relay would use, and waits for "y".
#   4. The user opens the clone in Cursor, from the Dock. When a hub is ready,
#      the script connects a relay of its own to it, and looks whether
#      tools/list is exactly the tools that read. Only then it gives the
#      question to paste. After it: is it the same one hub, and did it get a
#      request?
#   5. The same question in Claude Code, Codex and cursor-agent, which the
#      script starts in this terminal.
#   6. It stops the hubs, looks that no container is left, looks that slapex
#      is as before, and removes its folder.
#
# When a check does not hold, it gives no question and goes to 6. It removes
# only the folder that it made (its place, its device and inode, and a mark in
# it), and no container: what is left is told. The state folders of the hubs
# stay in the state home (their logs, which hold no secret).
#
# The result is bin/manual-results/s3-<UTC time>/summary.txt: only words and
# numbers of fixed forms. No reference, no path, no value of PATH, and nothing
# of what a host or a server showed. The user tells the orchestrator the last
# line of this script only; the only thing that varies in it is the status.
#
# Exit status: 0 when everything was as expected; 1 when it stopped before the
# end; 2 when it went to the end and something was not as expected; 3 when the
# cleanup is not complete (something is left); 130 after Ctrl-C.
# Compatible with the bash 3.2 that ships with macOS.

set -uo pipefail

self="e2e-s3"
repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../../.." && pwd -P)" || exit 1
e2e_dir="${repo_root}/scripts/manual/e2e"
tools_pl="${repo_root}/scripts/manual/lib/tools.pl"
preset="${repo_root}/internal/preset/github.toml.example"
results_root="${repo_root}/bin/manual-results"
relay_built="${repo_root}/bin/mcp-repo-relay"
upstream_built="${repo_root}/bin/darwin-test/internal/hub.test"

hosts="cursor claude codex cursor-agent"
question='Use only the MCP server github-op-integrated. For the repository kiyohara/mcp-repo-relay-e2e, read these three things and answer with them only: (1) the numbers of the closed pull requests, (2) whether issue #1 is open or closed, (3) the conclusion of the latest workflow run. Do not write anything, and do nothing else.'
# What tools/list has with X-MCP-Readonly (docs/manual-test.md, section 6), sorted.
read_tools="actions_get actions_list get_job_logs issue_read list_issues list_pull_requests pull_request_read search_issues search_pull_requests"
write_tools="add_comment_to_pending_review add_issue_comment add_reply_to_pull_request_comment create_pull_request issue_write pull_request_review_write update_pull_request"

# Seconds.
limit_ready=1200
limit_close=600
limit_close_interrupted=180
limit_answer=60
limit_gone=20

ended=0
interrupted=0
stopped=""
problems=""
lines=""
fast=0
work=""
work_id=""
work_mark=""
result_dir=""
home_dir=""
slapex=""
slapex_before=""
hosts_opened=0
cleanup="nothing-made"
docker_path=""
docker_ctx=""
daemon=""
homes=()
key_github=""
keys_selftest=""
container_ids=""
hub_checked=""

usage() {
  cat <<'EOF'
Usage: scripts/manual/e2e/s3.sh --op-ref-file <path> --slapex <folder>

Opens a disposable clone of slapex in Cursor, Claude Code, Codex and
cursor-agent, one after the other, with github-op-integrated served by
mcp-repo-relay (read only, with the E2E token), and checks what it can by
itself. You paste one question in each host. One 1Password approval is
expected.

  --op-ref-file <path>   the file with the op:// reference of the E2E token
                         (scripts/manual/e2e/make-ref-file.sh makes it)
  --slapex <folder>      your slapex folder (it is only read)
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
    no-result) say "STOPPED (exit status $2). The summary is not whole. Change nothing, start nothing, and tell the orchestrator this line only" ;;
    *) say "STOPPED (exit status $2). Change nothing, start nothing, and tell the orchestrator this line only" ;;
  esac
}

# The way out of an end that nothing else took care of.
on_exit() {
  local status=$?
  [ "${ended}" = 1 ] && return
  [ "${status}" != 0 ] || status=1
  [ -z "${work}" ] || say "the folder ~/${work##*/} is kept"
  last_line stopped "${status}"
}

fail() {
  say "$*"
  exit 1
}

# note <field> <value...>: a line of the summary.
note() {
  local field="$1"
  shift
  lines="${lines}${field}"$'\t'"$*"$'\n'
}

# stop <word> <text...>: the reason of an end before the end; returns 1.
stop() {
  stopped="$1"
  shift
  say "$*"
  return 1
}

# problem <word> <text...>: something is not as expected; the script goes on.
problem() {
  problems="${problems:+${problems} }$1"
  shift
  say "$*"
}

# --- what a test replaces ---------------------------------------------------

require_terminal() {
  [ -t 0 ] && [ -t 1 ] && [ -t 2 ] || fail "run it from a terminal (do not redirect or pipe it)"
}
build() {
  env -u GOARCH "${repo_root}/scripts/build-darwin.sh" >&2 \
    && env -u GOARCH "${repo_root}/scripts/test-darwin.sh" ./internal/hub -- -test.run '^$' >&2
}
cursor_runs() { /usr/bin/pgrep -xq Cursor; }
cursor_version() { /usr/bin/defaults read /Applications/Cursor.app/Contents/Info CFBundleShortVersionString 2>/dev/null; }
to_clipboard() { printf '%s' "$1" | /usr/bin/pbcopy; }

# --- the terminal -----------------------------------------------------------

# read_line sets line. 0: a line. 1: nothing within a second. 2: Ctrl-C, or
# the input has ended.
read_line() {
  local from="${SECONDS}"
  line=""
  [ "${interrupted}" = 0 ] || return 2
  if IFS= read -r -t 1 line; then
    fast=0
    return 0
  fi
  [ "${interrupted}" = 0 ] || return 2
  # A read that ends at once, again and again, is the end of the input.
  if [ "${SECONDS}" = "${from}" ]; then
    fast=$((fast + 1))
    if [ "${fast}" -ge 200 ]; then
      stopped="no-input"
      return 2
    fi
  else
    fast=0
  fi
  return 1
}

# ask <pattern> <text>: asks until the answer matches the pattern (sets line).
# Fails after Ctrl-C.
ask() {
  local status
  printf '%s: %s ' "${self}" "$2" >&2
  while :; do
    read_line
    status=$?
    case "${status}" in
      0)
        [[ "${line}" =~ $1 ]] && return 0
        printf '%s: %s ' "${self}" "$2" >&2
        ;;
      2)
        echo >&2
        return 1
        ;;
    esac
  done
}

# --- the relay and Docker ---------------------------------------------------

# relay_in <state home> <argument...>: the relay, in the clone.
relay_in() {
  local home="$1"
  shift
  (cd "${work}/repo" && exec env XDG_STATE_HOME="${home}" "${work}/bin/mcp-repo-relay" "$@")
}

dk() { "${docker_path}" --context "${docker_ctx}" "$@"; }
same_daemon() { [ -n "${daemon}" ] && [ "$(dk info --format '{{.ID}}' 2>/dev/null)" = "${daemon}" ]; }

# containers prints the complete ids of the containers of the hub's key; fails
# when Docker cannot be asked, or is another one than at the start.
containers() {
  local out
  same_daemon || return 1
  out="$(dk ps -a --no-trunc --filter "label=mcp-repo-relay.key=${key_github}" --format '{{.ID}}' 2>/dev/null)" || return 1
  same_daemon || return 1
  printf '%s\n' "${out}"
}

# note_containers keeps the ids of the containers that there are now.
note_containers() {
  local out id
  out="$(containers)" || return 1
  for id in ${out}; do
    [[ "${id}" =~ ^[0-9a-f]{64}$ ]] || return 1
    case " ${container_ids} " in
      *" ${id} "*) ;;
      *) container_ids="${container_ids:+${container_ids} }${id}" ;;
    esac
  done
}

# look_hubs looks at the hubs of the definition github of the clone, in every
# state home. A hub counts when ps says that it runs: hub_count, and of the
# last one hub_id (its state home, start time and pid), hub_last (the time of
# its last request) and hub_home. hub_rows counts the hubs in any state.
look_hubs() {
  local i=0 home out row pid
  local any="^${key_github} "
  local running="^${key_github} +\"[^\"]*\" +github +running +([0-9TZ:-]+) +([0-9TZ:-]+) "
  hub_count=0
  hub_rows=0
  hub_id=""
  hub_last=""
  hub_home=""
  for home in "${homes[@]}"; do
    i=$((i + 1))
    # Its status also tells of the hubs of other repositories: not used.
    out="$(relay_in "${home}" ps 2>/dev/null)"
    while IFS= read -r row; do
      [[ "${row}" =~ ${any} ]] || continue
      hub_rows=$((hub_rows + 1))
      [[ "${row}" =~ ${running} ]] || continue
      hub_last="${BASH_REMATCH[2]}"
      pid="$(/usr/bin/perl "${tools_pl}" json "${home}/mcp-repo-relay/${key_github}/meta.json" hub_pid 2>/dev/null)"
      hub_count=$((hub_count + 1))
      hub_id="${i} ${BASH_REMATCH[1]} ${pid:-none}"
      hub_home="${home}"
    done <<<"${out}"
  done
}

# same_hub: exactly one hub runs, and it is the one that was checked. A look
# can fall between two states, so it looks a few times.
same_hub() {
  local i
  for i in 1 2 3 4 5; do
    look_hubs
    [ "${hub_count}" = 1 ] && [ "${hub_id}" = "${hub_checked}" ] && return 0
    [ "${hub_count}" -le 1 ] || break
    sleep 1
  done
  if [ "${hub_count}" -gt 1 ]; then
    note hubs "${hub_count}"
    stop more-than-one-hub "more than one hub runs for the clone"
  elif [ "${hub_count}" = 0 ]; then
    note hubs 0
    stop hub-gone "the hub does not run any more"
  else
    note hubs changed
    stop another-hub "another hub runs than the one that was checked"
  fi
}

# relays counts the relays of the clone that run (not the hubs).
relays() {
  local all row n=0 start="${work}/bin/mcp-repo-relay "
  all="$(/bin/ps -axww -o command= 2>/dev/null)" || return 1
  while IFS= read -r row; do
    row="${row#/bin/sh }"
    row="${row#/bin/bash }"
    case "${row}" in
      "${start}hub" | "${start}hub "*) ;;
      "${start}"*) n=$((n + 1)) ;;
    esac
  done <<<"${all}"
  echo "${n}"
}

# wait_closed <seconds> <text>: until no host holds a relay of the clone.
wait_closed() {
  local end=$((SECONDS + $1)) told=0 n
  while :; do
    n="$(relays)" || return 1
    [ "${n}" != 0 ] || return 0
    [ "${SECONDS}" -lt "${end}" ] || return 1
    if [ "${told}" = 0 ] && [ "${SECONDS}" -ge $((end - $1 + 3)) ]; then
      say "$2"
      told=1
    fi
    sleep 1
  done
}

# --- the clone --------------------------------------------------------------

slapex_git() { git --no-optional-locks -c core.fsmonitor=false -C "${slapex}" "$@"; }
# slapex_state: the commit and the changes of slapex. Nothing is written there
# (not even the index).
slapex_state() { slapex_git rev-parse HEAD && slapex_git status --porcelain; }

# set_host <host>: the clone's configuration of this host. Cursor and
# cursor-agent read the same file: it is written again before cursor-agent.
set_host() {
  local form=json file
  case "$1" in
    claude) file=.mcp.json ;;
    codex) file=.codex/config.toml form=toml ;;
    *) file=.cursor/mcp.json ;;
  esac
  /usr/bin/perl "${e2e_dir}/s3-config.pl" "${form}" "${work}/repo/${file}" "${work}/bin/s3-front.sh" "$1" \
    || stop config "the configuration of a host could not be written"
}

make_clone() {
  local host dir="${work}/repo/.config/mcp-repo-relay" file
  git -c core.hooksPath=/dev/null clone --quiet --no-hardlinks --no-tags --single-branch --branch main -- "${slapex}" "${work}/repo" >&2 \
    && git -C "${work}/repo" remote remove origin \
    && [ -z "$(git -C "${work}/repo" remote)" ] \
    || { stop clone "slapex could not be cloned" || return 1; }
  for file in .mcp.json .codex/config.toml .cursor/mcp.json; do
    [ -f "${work}/repo/${file}" ] && [ ! -L "${work}/repo/${file}" ] \
      || { stop config "slapex does not have the configuration of a host" || return 1; }
  done
  mkdir -p "${dir}" && [ ! -e "${dir}/github.toml" ] && [ ! -L "${dir}/github.toml" ] \
    || { stop config "the clone has a definition github already" || return 1; }
  /usr/bin/perl "${e2e_dir}/s3-config.pl" github "${preset}" "${ref_file}" "${dir}/github.toml" \
    || { stop config "the definition could not be written" || return 1; }
  for host in ${hosts}; do
    /usr/bin/perl "${e2e_dir}/s3-config.pl" selftest "${work}/bin/hub.test" "${dir}/selftest-${host}.toml" \
      || { stop config "a definition could not be written" || return 1; }
  done
  set_host claude && set_host codex && set_host cursor
}

# new_key <definition> <output of doctor>: the key, when no hub ever had it.
new_key() {
  local key home
  key="$(sed -n 's/^ok  *state directory '"$1"': ".*\/mcp-repo-relay\/\([0-9a-f]\{16\}\)".*$/\1/p' <<<"$2")"
  [[ "${key}" =~ ^[0-9a-f]{16}$ ]] || return 1
  for home in "${homes[@]}"; do
    [ ! -e "${home}/mcp-repo-relay/${key}" ] || return 1
  done
  echo "${key}"
}

# look_first: what the relay finds in the clone. doctor starts nothing and
# does not run op.
look_first() {
  local out host key op_path
  out="$(relay_in "${homes[0]}" doctor)" || {
    printf '%s\n' "${out}" >&2
    stop doctor "doctor found a problem in the clone (see above)"
    return 1
  }
  op_path="$(sed -n 's/^ok  *op: "\(.*\)"$/\1/p' <<<"${out}")"
  docker_path="$(sed -n 's/^ok  *docker: "\(.*\)"$/\1/p' <<<"${out}")"
  case "${op_path}#${docker_path}" in
    /*#/*) ;;
    *) stop doctor "op or docker was not found" || return 1 ;;
  esac
  printf 'op %s\ndocker %s\n' "${op_path}" "${docker_path}" >"${work}/approved" || { stop folder "a file could not be written" || return 1; }
  key_github="$(new_key github "${out}")" || { stop doctor "the key of the clone is not new, or could not be read" || return 1; }
  note key "github ${key_github}"
  for host in ${hosts}; do
    key="$(new_key "selftest-${host}" "${out}")" || { stop doctor "the key of a definition is not new, or could not be read" || return 1; }
    keys_selftest="${keys_selftest}${host} ${key}"$'\n'
    note key "selftest-${host} ${key}"
  done

  echo >&2
  echo "The hub would use (found with the PATH of this terminal; neither the hub nor op was started):" >&2
  echo "  op:     ${op_path}" >&2
  echo "  docker: ${docker_path}" >&2
  echo "This run opens the clone ~/${work##*/}/repo in Cursor, Claude Code, Codex and cursor-agent." >&2
  echo "Their server github-op-integrated runs a real container and reads your E2E token with the" >&2
  echo "1Password CLI above (one approval is expected). It can read only. slapex is not changed." >&2
  ask '^.*$' "Are these the 1Password CLI and the Docker CLI that you approve for this run? [y/N]" || return 1
  [ "${line}" = y ] || { stop not-confirmed "not confirmed; no host was opened" || return 1; }

  docker_ctx="$("${docker_path}" context show 2>/dev/null)" && [ -n "${docker_ctx}" ] \
    && daemon="$(dk info --format '{{.ID}}' 2>/dev/null)" && [ -n "${daemon}" ] \
    && [ -z "$(containers || echo unknown)" ] \
    || { stop docker "Docker could not be asked, or a container has the key of the clone already" || return 1; }
}

# --- the hosts --------------------------------------------------------------

# wait_ready: until the first hub runs. Its container is noted as soon as
# there is one.
wait_ready() {
  local end=$((SECONDS + limit_ready)) failed=0 busy=0 status
  while :; do
    look_hubs
    note_containers
    [ "${hub_count}" = 0 ] || break
    if [ "${hub_rows}" -gt 0 ]; then
      [ "${busy}" = 1 ] || say "a hub is starting: approve the 1Password dialog"
      busy=1
    elif [ "${busy}" = 1 ]; then
      busy=0
      failed=$((failed + 1))
      say "the hub ended before it was ready (no approval in time?). Turn github-op-integrated off and on once in Cursor, or type q and Enter to stop"
    fi
    [ "${SECONDS}" -lt "${end}" ] || { stop not-ready "no hub was ready in time" || break; }
    read_line
    status=$?
    [ "${status}" != 2 ] || break
    [ "${line}" != q ] || { stop gave-up "stopped as you asked" || break; }
  done
  note failed_starts "${failed}"
  [ "${hub_count}" != 0 ] || return 1
  hub_checked="${hub_id}"
  same_hub
}

# wait_answer <file> <id>: waits for the answer <id> in the file.
wait_answer() {
  local end=$((SECONDS + limit_answer))
  until grep -q "\"id\":$2[,}]" "$1" 2>/dev/null; do
    [ "${SECONDS}" -lt "${end}" ] || return 1
    sleep 0.2
  done
}

# check_tools: a relay of this script, on the hub that runs. The tools must be
# exactly those that read.
check_tools() {
  local out="${work}/tools.out" names name other=0 write=0 missing=0
  : >"${out}" || { stop folder "a file could not be written" || return 1; }
  {
    printf '%s\n' '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"s3-check","version":"0"}}}'
    wait_answer "${out}" 1 && {
      printf '%s\n' '{"jsonrpc":"2.0","method":"notifications/initialized"}' '{"jsonrpc":"2.0","id":2,"method":"tools/list"}'
      wait_answer "${out}" 2
    }
  } | relay_in "${hub_home}" github >"${out}" 2>/dev/null
  names="$(/usr/bin/perl "${tools_pl}" toolnames "${out}" 2>/dev/null)" && [ -n "${names}" ] || {
    note tools no-answer
    stop tools "tools/list got no answer"
    return 1
  }
  while IFS= read -r name; do
    case " ${read_tools} " in *" ${name} "*) continue ;; esac
    case " ${write_tools} " in
      *" ${name} "*) write=$((write + 1)) ;;
      *) other=$((other + 1)) ;;
    esac
  done <<<"${names}"
  for name in ${read_tools}; do
    grep -qxF "${name}" <<<"${names}" || missing=$((missing + 1))
  done
  if [ "${write}${other}${missing}" != 000 ]; then
    note tools "not-as-expected write=${write} other=${other} missing=${missing}"
    stop tools "the tools are not exactly those that read: do not paste anything into a host"
    return 1
  fi
  note tools "read-only $(grep -c . <<<"${names}")"
  same_hub
}

# front <host> <definition>: what s3-front.sh noted, as one line of known
# words: how often it was started, whether every start was alike, and the
# first start.
front() {
  local file first="" starts=0 alike=yes text name value out=""
  for file in "${work}/front/$1.$2."*; do
    [ -f "${file}" ] || continue
    starts=$((starts + 1))
    text="$(cat "${file}")"
    [ -n "${first}" ] || first="${text}"
    [ "${text}" = "${first}" ] || alike=no
  done
  while read -r name value; do
    case "${name}:${value}" in
      cwd:root | cwd:below | cwd:other | docker:approved | docker:other | docker:none | op:approved | op:other | op:none | git:found | git:none | xdg_state_home:set | xdg_state_home:unset)
        out="${out} ${name}=${value}"
        ;;
    esac
  done <<<"${first}"
  echo "starts=${starts} alike=${alike}${out}"
}

# selftest <host>: what the hub of the fake upstream says of the check of the
# port's owner (#34).
selftest() {
  local key home log result=not-started
  key="$(sed -n "s/^$1 //p" <<<"${keys_selftest}")"
  for home in "${homes[@]}"; do
    log="${home}/mcp-repo-relay/${key}/hub.log"
    [ -f "${log}" ] || continue
    if grep -q -e "the owner check of the upstream's port does not work on this system" -e upstream_not_verified "${log}"; then
      result=owner-check-fails
    elif grep -q 'msg="hub is ready"' "${log}"; then
      result=works
    else
      result=not-ready
    fi
  done
  echo "${result}"
}

version_of() { sed -nE 's/^[^0-9]*([0-9]+(\.[0-9A-Za-z-]+)+).*$/\1/p' <<<"$1" | head -n 1; }

# before <host> <title>: the last looks before the question is given.
before() {
  same_hub || return 1
  last_before="${hub_last}"
  # The time of the last request is in whole seconds.
  sleep 1
  to_clipboard "${question}" || say "the question could not be copied: copy it from here"
  echo >&2
  echo "The question for $2 (it is in the clipboard):" >&2
  echo "  ${question}" >&2
  echo >&2
}

# after <host> <title>: what the host did, and what the user saw.
after() {
  local asked=no answer=no how
  ask '^[yn]$' "Did $2 answer all three (closed pull requests #3 and #5, issue #1 closed, the conclusion of a run)? [y/n]" || return 1
  [ "${line}" != y ] || answer=yes
  # Only now: the answer came from the hub that is there after it.
  same_hub || {
    note host "$1 answer=${answer}"
    return 1
  }
  note_containers
  if [[ "${hub_last}" != - && ("${last_before}" = - || "${hub_last}" > "${last_before}") ]]; then asked=yes; fi
  how="$(front "$1" github)"
  note host "$1 answer=${answer} request_to_the_hub=${asked} ${how}"
  note selftest "$1 $(selftest "$1") $(front "$1" "selftest-$1")"
  [ "${answer}" = yes ] || problem "$1-answer" "noted: $2 did not answer all three"
  [ "${asked}" = yes ] || problem "$1-request" "the hub got no request while $2 was asked"
  case "${how}" in "starts=0 "*) problem "$1-start" "$2 did not start the relay" ;; esac
}

cursor_host() {
  if cursor_runs; then
    say "quit Cursor completely (Cmd-Q) first"
    while cursor_runs; do
      read_line
      [ $? != 2 ] || return 1
    done
  fi
  note version "cursor $(version_of "$(cursor_version)")"
  to_clipboard "${work}/repo" || say "the folder could not be copied"
  echo >&2
  echo "1. Open Cursor from the Dock. In an editor window: File > Open Folder, press Cmd-Shift-G and" >&2
  echo "   paste (the folder is in the clipboard):" >&2
  echo "     ${work}/repo" >&2
  echo "2. Trust the folder. In the list of the MCP servers, turn on github-op-integrated and" >&2
  echo "   selftest-cursor (no other)." >&2
  echo "3. Approve the 1Password dialog within a minute. Paste nothing yet." >&2
  hosts_opened=1
  wait_ready || return 1
  say "the hub is ready; looking at its tools"
  check_tools || return 1
  before cursor Cursor || return 1
  say "you may paste it into the chat of Cursor now. Allow only the tools of github-op-integrated"
  after cursor Cursor || return 1
  say "quit Cursor completely (Cmd-Q) now"
  wait_closed "${limit_close}" "waiting until Cursor has ended its relays: quit Cursor (Cmd-Q)" \
    || stop host-open "Cursor still runs its relays"
}

# terminal_host <host> <title> <command>: a host in this terminal.
terminal_host() {
  local host="$1" title="$2" command="$3" saved
  note version "${host} $(version_of "$("${command}" --version 2>/dev/null </dev/null)")"
  # The others were set in make_clone.
  [ "${host}" != cursor-agent ] || set_host "${host}" || return 1
  before "${host}" "${title}" || return 1
  while :; do
    ask '^$' "Press Enter to open ${title} here. Trust the folder, allow github-op-integrated and selftest-${host}, paste the question, read the answer, and leave the host." || return 1
    saved="$(stty -g 2>/dev/null)"
    (cd "${work}/repo" && exec "${command}")
    [ -z "${saved}" ] || stty "${saved}" 2>/dev/null
    echo >&2
    [ "${interrupted}" = 0 ] || return 1
    wait_closed "${limit_close}" "waiting until ${title} has ended its relays" \
      || { stop host-open "${title} still runs its relays" || return 1; }
    case "$(front "${host}" github)" in "starts=0 "*) ;; *) break ;; esac
    ask '^[yn]$' "${title} did not start the server. Open it once more? [y/n]" || return 1
    [ "${line}" = y ] || break
  done
  after "${host}" "${title}"
}

# --- the end ----------------------------------------------------------------

# remove_work removes the folder that this run made, and nothing else.
remove_work() {
  [[ "${work##*/}" =~ ^mrr-s3\.[A-Za-z0-9]{6}$ ]] && [ "${work}" = "${home_dir}/${work##*/}" ] \
    && [ -d "${work}" ] && [ ! -L "${work}" ] && [ -O "${work}" ] \
    && [ -n "${work_id}" ] && [ "$(/usr/bin/stat -f '%d:%i' "${work}")" = "${work_id}" ] \
    && [ -n "${work_mark}" ] && [ -f "${work}/mark" ] && [ ! -L "${work}/mark" ] \
    && [ "$(cat "${work}/mark")" = "${work_mark}" ] || return 1
  rm -rf -- "${work}" && [ ! -e "${work}" ]
}

# none_left: Docker, the one of the start, has no container of the clone.
none_left() {
  local out id end=$((SECONDS + limit_gone))
  while :; do
    if out="$(containers)" && [ -z "${out}" ]; then
      for id in ${container_ids}; do
        out="${out}$(dk ps -a --no-trunc --filter "id=${id}" --format '{{.ID}}' 2>/dev/null || echo unknown)"
      done
      [ -n "${out}" ] || { same_daemon && return 0; }
    fi
    [ "${SECONDS}" -lt "${end}" ] || return 1
    sleep 1
  done
}

clean_up() {
  local home limit="${limit_close}"
  if [ "${hosts_opened}" = 1 ]; then
    say "cleaning up"
    [ "${interrupted}" = 0 ] || limit="${limit_close_interrupted}"
    # A relay of an open host would start the hub again.
    if ! wait_closed "${limit}" "close every host that has the clone open (Cursor: Cmd-Q)"; then
      cleanup=host-open
      return 1
    fi
    note_containers
    for home in "${homes[@]}"; do
      if ! relay_in "${home}" stop --root "${work}/repo" >/dev/null 2>&1; then
        cleanup=hub-not-stopped
        return 1
      fi
    done
    if ! none_left; then
      cleanup=container-left-or-unknown
      return 1
    fi
  fi
  cleanup=folder-left
  remove_work || return 1
  cleanup="done"
}

# write_summary <file> <text>: writes the text and reads it back.
write_summary() {
  { printf '%s\n' "$2" >"$1"; } 2>/dev/null || return 1
  [ -f "$1" ] && [ ! -L "$1" ] && [ "$(cat "$1" 2>/dev/null)" = "$2" ]
}

# finish <0 when it went to the end>: cleans up, writes the summary, and ends.
finish() {
  local status="$1" id text whole=1 name="${work##*/}"
  # From here on, a signal changes nothing (also for what is started here).
  trap '' INT TERM HUP
  [ "${status}" = 0 ] || status=1
  [ "${interrupted}" = 0 ] || stopped=interrupted
  if [ -n "${work}" ]; then
    clean_up || say "the cleanup is not complete (${cleanup}): ~/${name} is kept"
  fi
  if [ -n "${slapex_before}" ]; then
    if [ "$(slapex_state 2>/dev/null)" = "${slapex_before}" ]; then
      note slapex same
    else
      note slapex changed
      problem slapex "slapex is not as it was at the start (did something else work in it?)"
    fi
  fi
  for id in ${container_ids}; do note container "${id}"; done
  note cleanup "${cleanup}"
  note stopped "${stopped:-no}"
  note not_as_expected "${problems:-none}"
  if [ "${interrupted}" = 1 ]; then
    status=130
  elif [ "${status}" = 0 ] && [ -n "${problems}" ]; then
    status=2
  fi
  case "${cleanup}" in "done" | nothing-made) ;; *) status=3 ;; esac
  text="format"$'\t'"1"$'\n'"${lines}exit"$'\t'"${status}"$'\n'"ended"$'\t'"$(date -u +%Y%m%dT%H%M%SZ)"
  (umask 077 && write_summary "${result_dir}/summary.txt" "${text}") || whole=0
  echo >&2
  if [ "${whole}" = 0 ]; then
    last_line no-result "${status}"
  elif [ "${status}" = 0 ]; then
    last_line "done" 0
  else
    last_line stopped "${status}"
  fi
  exit "${status}"
}

# steps: everything between the start and the cleanup.
steps() {
  say "building the relay and the fake upstream (in the dev container)"
  build && [ -x "${relay_built}" ] && [ -x "${upstream_built}" ] || { stop build "the build failed" || return 1; }
  [ "${interrupted}" = 0 ] || return 1
  slapex_before="$(slapex_state 2>/dev/null)" || { slapex_before="" && stop slapex "slapex could not be read" || return 1; }

  work_mark="$(/usr/bin/openssl rand -hex 16)" && [ -n "${work_mark}" ] || { stop folder "no random name could be made" || return 1; }
  work="$(mktemp -d "${home_dir}/mrr-s3.XXXXXX")" || { work="" && stop folder "the work folder could not be made" || return 1; }
  work_id="$(/usr/bin/stat -f '%d:%i' "${work}")"
  (umask 077 && printf '%s\n' "${work_mark}" >"${work}/mark" && mkdir "${work}/bin" "${work}/front" \
    && cp "${relay_built}" "${work}/bin/mcp-repo-relay" && cp "${upstream_built}" "${work}/bin/hub.test" \
    && cp "${e2e_dir}/s3-front.sh" "${work}/bin/s3-front.sh" && chmod 700 "${work}"/bin/*) \
    || { stop folder "the work folder could not be filled" || return 1; }
  (umask 077 && make_clone_and_tell) || {
    stopped="$(cat "${work}/stopped" 2>/dev/null)"
    return 1
  }
  [ "${interrupted}" = 0 ] || return 1
  look_first || return 1

  cursor_host || return 1
  terminal_host claude "Claude Code" "${claude_cmd}" || return 1
  terminal_host codex Codex "${codex_cmd}" || return 1
  terminal_host cursor-agent cursor-agent "${agent_cmd}" || return 1

  note containers_seen "$(wc -w <<<"${container_ids}" | tr -d ' ')"
  ask '^[0-9][0-9]?$' "How many 1Password dialogs did you see in this run? (a number)" || return 1
  note dialogs "$((10#${line}))"
  [ "$((10#${line}))" = 1 ] || problem dialogs "noted: another number of dialogs than the one expected"
}

# make_clone runs with a umask of its own, in a subshell: its reason goes
# through a file.
make_clone_and_tell() {
  make_clone && return 0
  printf '%s\n' "${stopped}" >"${work}/stopped"
  return 1
}

main() {
  local arg name home started
  ref_file=""
  trap on_exit EXIT
  # Handlers, not "ignore", which the hosts would inherit.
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
      --op-ref-file | --slapex)
        [ $# -ge 2 ] || fail "$1 needs a path"
        if [ "$1" = --slapex ]; then slapex="$2"; else ref_file="$2"; fi
        shift 2
        ;;
      *) fail "unknown argument, or more than one reference file (see --help)" ;;
    esac
  done
  [ -n "${ref_file}" ] || fail "--op-ref-file <path> is required (see --help)"
  [ -n "${slapex}" ] || fail "--slapex <folder> is required (see --help)"
  [ -f "${ref_file}" ] || fail "there is no such reference file; scripts/manual/e2e/make-ref-file.sh makes one"
  case "${ref_file}" in /*) ;; *) ref_file="${PWD}/${ref_file}" ;; esac
  require_terminal
  for name in DOCKER_HOST DOCKER_CONTEXT DOCKER_CONFIG GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE; do
    [ -z "${!name+set}" ] || fail "${name} is set in this terminal; use a new terminal without it"
  done
  slapex="$(cd "${slapex}" 2>/dev/null && pwd -P)" || fail "there is no such slapex folder"
  home="$(slapex_git rev-parse --show-toplevel 2>/dev/null)" && [ "${home}" -ef "${slapex}" ] \
    || fail "--slapex is not the top folder of a git repository"
  ! [ "${slapex}" -ef "${repo_root}" ] || fail "--slapex is this repository"
  home_dir="$(cd "${HOME:?HOME is not set}" && pwd -P)" || fail "your HOME could not be read"
  # These paths go into configuration files and patterns.
  for name in "${home_dir}" "${repo_root}"; do
    case "${name}" in *[!A-Za-z0-9/._+@\ -]*) fail "the path of your HOME or of this repository has a character that this script does not take" ;; esac
  done
  # A host may not pass XDG_STATE_HOME on: then its hub is in the usual place.
  homes=("${home_dir}/.local/state")
  case "${XDG_STATE_HOME:-}" in
    /*) [ "${XDG_STATE_HOME}" -ef "${homes[0]}" ] || homes=("${XDG_STATE_HOME}" "${homes[0]}") ;;
  esac
  claude_cmd="$(command -v claude)" || fail "claude was not found"
  codex_cmd="$(command -v codex)" || fail "codex was not found"
  agent_cmd="$(command -v cursor-agent || command -v agent)" || fail "cursor-agent was not found"

  started="$(date -u +%Y%m%dT%H%M%SZ)"
  result_dir="${results_root}/s3-${started}"
  (umask 077 && mkdir -p "${results_root}" && mkdir "${result_dir}") 2>/dev/null \
    || fail "the folder of the result could not be made"
  note started "${started}"
  steps
  finish $?
}

# A test sources this file and replaces some functions.
if [ "${BASH_SOURCE[0]}" = "$0" ]; then
  main "$@"
fi
