#!/usr/bin/env bash
# The host checks of the attended session S3 in one command
# (docs/dev/runbooks/s3.md): #45, #59, #34 and section 9 of docs/dev/manual-test/.
# Only the user runs it, on the Mac, from a terminal: it opens MCP hosts, and
# the hub that they start runs the real 1Password CLI and a real container.
#
#   scripts/manual/e2e/s3.sh --op-ref-file <path> --slapex <folder>
#
# What it does, in order:
#   1. It builds the relay, the fake upstream and what finds op and docker (in
#      the dev container). This makes bin/mcp-repo-relay, the whole folder
#      bin/darwin-test (scripts/test-darwin.sh removes the one that is there)
#      and bin/e2e/s3-harness.test again.
#   2. It clones slapex (its branch main) into a new folder of its own,
#      ~/mrr-s3.<random>, without a remote. slapex is only read. In the clone,
#      the server github-op-integrated of the hosts starts the relay (through
#      s3-front.sh, which notes how the host started it), with the preset
#      github, read only, and the E2E token. Each host also gets a server
#      selftest-<host> with a fake upstream and no secret (#34).
#   3. It shows which op and docker the relay would use, and waits for "y".
#      When a host would make the relay use others, or another Docker, or a
#      state home that this script does not look at, or starts it outside of the
#      clone, s3-front.sh does not start the relay.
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
# When a check does not hold, or cannot be made, it gives no question and goes
# to 6. It stops only the five servers of the clone, and removes only the folder
# that it made; both only when the folder and the clone in it are still the ones
# that it made (place, device and inode, and a mark). It removes no container:
# what is left is told. The state folders of the hubs stay in the state home
# (their logs, which hold no secret).
#
# Known limits: another process of the same user that waits for the moment
# between a check and the use after it, and then puts another file or folder in
# the place on purpose, is not guarded against. It has the rights of the user: it
# could stop the hubs, or change and remove the files, by itself, and this script
# gives it nothing more. What is guarded against is what can happen by accident
# (another environment of a host, a file or link that a host makes, a look that
# fails), and that something that could not be seen is taken for good.
#
# The result is bin/manual-results/s3-<UTC time>/summary.txt: only words and
# numbers of fixed forms. No reference, no path, no value of PATH, and nothing
# of what a host or a server showed. The user tells the orchestrator the last
# line of this script only; the only thing that varies in it is the status.
#
# Exit status: 0 when everything was as expected; 1 when it stopped before the
# end; 2 when it went to the end and something was not as expected, or the
# summary could not be written; 3 when the cleanup is not complete (something is
# left, or it cannot be told); 130 after Ctrl-C.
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
harness_rel="bin/e2e/s3-harness.test"
harness_built="${repo_root}/${harness_rel}"

hosts="cursor claude codex cursor-agent"
servers="github selftest-cursor selftest-claude selftest-codex selftest-cursor-agent"
question='Use only the MCP server github-op-integrated. For the repository kiyohara/mcp-repo-relay-e2e, read these three things and answer with them only: (1) the numbers of the closed pull requests, (2) whether issue #1 is open or closed, (3) the conclusion of the latest workflow run. Do not write anything, and do nothing else.'
# What tools/list has with X-MCP-Readonly (docs/dev/manual-test/, section 6), sorted.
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
repo_id=""
result_dir=""
result_id=""
home_dir=""
slapex=""
slapex_before=""
hosts_opened=0
cleanup="nothing-made"
docker_path=""
docker_ctx=""
daemon=""
homes=()
# The same ones as the environment spells them: a host can pass them on so.
homes_spelled=()
key_github=""
keys_selftest=""
container_ids=""
containers_missed=0
containers_blind=0
hub_checked=""
notes=""
# A whole note of s3-front.sh.
note_form=$'^cwd (root|below|other)\ndocker (approved|other|none)\nop (approved|other|none)\ngit (found|none)\nxdg_state_home (set|unset)\nstart (relay|not-in-the-clone|other-state-home|other-op|other-docker|other-daemon|cannot-tell)$'

usage() {
  cat <<'EOF'
Usage: scripts/manual/e2e/s3.sh --op-ref-file <path> --slapex <folder>

Opens a disposable clone of slapex in Cursor, Claude Code, Codex and
cursor-agent, one after the other, with github-op-integrated served by
mcp-repo-relay (read only, with the E2E token), and checks what it can by
itself. You paste one question in each host. One 1Password approval is
expected. It builds first: bin/mcp-repo-relay, bin/darwin-test (the whole
folder) and bin/e2e/s3-harness.test are made again.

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
  local goarch=arm64
  [ "$(uname -m)" = arm64 ] || goarch=amd64
  env -u GOARCH "${repo_root}/scripts/build-darwin.sh" >&2 \
    && env -u GOARCH "${repo_root}/scripts/test-darwin.sh" ./internal/hub -- -test.run '^$' >&2 \
    && "${repo_root}/scripts/dev.sh" env GOOS=darwin GOARCH="${goarch}" go test -c -tags e2e -o "${harness_rel}" ./internal/e2e/harness >&2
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
same_daemon() {
  local id
  [ -n "${daemon}" ] && id="$(dk info --format '{{.ID}}' 2>/dev/null)" && [ "${id}" = "${daemon}" ]
}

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

# see_containers: note_containers, a few times. When it cannot be done, this is
# not as expected, and the cleanup needs to see them itself.
see_containers() {
  local i
  for i in 1 2 3; do
    note_containers && return 0
    sleep 1
  done
  missed_containers
  return 1
}
missed_containers() {
  [ "${containers_missed}" != 0 ] || problem container-look "Docker could not be asked for the containers of the clone"
  containers_missed=$((containers_missed + 1))
}

# real_path <absolute path>: the path with its links resolved, as far as it is
# there.
real_path() {
  local path="$1" rest="" name
  while [ ! -d "${path}" ]; do
    while [ "${path}" != "${path%/}" ]; do path="${path%/}"; done
    name="${path##*/}"
    case "${name}" in "" | . | ..) return 1 ;; esac
    rest="/${name}${rest}"
    path="${path%/*}"
    path="${path:-/}"
  done
  path="$(cd "${path}" && pwd -P)" || return 1
  [ "${path}" != / ] || path=""
  printf '%s\n' "${path}${rest}"
}

# one_home drops the second state home when it is the first one: two names of
# one folder can be told only once it is there.
one_home() {
  [ "${#homes[@]}" = 2 ] || return 0
  if [ "${homes[0]}" = "${homes[1]}" ] || [ "${homes[0]}" -ef "${homes[1]}" ] \
    || [ "${homes[0]}/mcp-repo-relay" -ef "${homes[1]}/mcp-repo-relay" ]; then
    homes=("${homes[0]}")
  fi
}

# ps_of <state home>: what ps shows. Fails when ps could not list the state
# home, or the list may not be whole. The status 2 is not a failure when a row
# tells why: a hub of any repository is unknown. (Without such a row, a part
# could not be written.) The rows of the clone are looked at by their keys.
ps_of() {
  local out status
  out="$(relay_in "$1" ps 2>/dev/null)"
  status=$?
  [[ "${out}" == "KEY "* ]] || return 1
  case "${status}" in
    0) ;;
    2) grep -qE '^[^ ]+ +(\?|".*") +[^ ]+ +unknown( |$)' <<<"${out}" || return 1 ;;
    *) return 1 ;;
  esac
  printf '%s\n' "${out}"
}

# look_hubs looks at the hubs of the definition github of the clone, in every
# state home. A hub counts when ps says that it runs: hub_count, and of the
# last one hub_id (its state home, start time and pid), hub_last (the time of
# its last request) and hub_home. hub_busy: one starts or stops. hub_unknown: a
# state home, a row of the key or the pid could not be read, so that nothing
# can be said of the hubs.
look_hubs() {
  local i=0 home out row pid
  local any="^${key_github} "
  local running="^${key_github} +\"[^\"]*\" +github +running +([0-9TZ:-]+) +([0-9TZ:-]+) "
  local other="^${key_github} +(\\?|\"[^\"]*\") +(\\?|github) +(busy|stopping|left|stopped) "
  hub_count=0
  hub_busy=0
  hub_unknown=0
  hub_id=""
  hub_last=""
  hub_home=""
  one_home
  for home in "${homes[@]}"; do
    i=$((i + 1))
    out="$(ps_of "${home}")" || {
      hub_unknown=1
      continue
    }
    while IFS= read -r row; do
      [[ "${row}" =~ ${any} ]] || continue
      if [[ "${row}" =~ ${running} ]]; then
        hub_count=$((hub_count + 1))
        hub_id="${i} ${BASH_REMATCH[1]}"
        hub_last="${BASH_REMATCH[2]}"
        hub_home="${home}"
        pid="$(/usr/bin/perl "${tools_pl}" json "${home}/mcp-repo-relay/${key_github}/meta.json" hub_pid 2>/dev/null)"
        [[ "${pid}" =~ ^[0-9]+$ ]] || hub_unknown=1
        hub_id="${hub_id} ${pid}"
      elif [[ "${row}" =~ ${other} ]]; then
        case "${BASH_REMATCH[3]}" in busy | stopping) hub_busy=1 ;; esac
      else
        hub_unknown=1
      fi
    done <<<"${out}"
  done
}

# same_hub: exactly one hub runs, it is the one that was checked, and no other
# one starts or stops. A look can fall between two states, so it looks a few
# times.
same_hub() {
  local i
  for i in 1 2 3 4 5; do
    look_hubs
    if [ "${hub_unknown}" = 0 ]; then
      [ "${hub_count}" = 1 ] && [ "${hub_id}" = "${hub_checked}" ] && [ "${hub_busy}" = 0 ] && return 0
      [ "${hub_count}" -le 1 ] || break
    fi
    sleep 1
  done
  if [ "${hub_unknown}" = 1 ]; then
    note hubs unknown
    stop cannot-tell "it cannot be told which hubs run for the clone"
  elif [ "${hub_count}" -gt 1 ]; then
    note hubs "${hub_count}"
    stop more-than-one-hub "more than one hub runs for the clone"
  elif [ "${hub_busy}" = 1 ]; then
    note hubs busy
    stop hub-busy "another hub starts or stops for the clone"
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

# real_folder <folder of the clone, or "">: it is a folder of the clone itself.
# With a symbolic link anywhere on the way, a file in it would be another
# folder's, perhaps the user's own configuration.
real_folder() {
  local path="${work}/repo${1:+/$1}"
  [ -d "${path}" ] && [ ! -L "${path}" ] && [ "$(cd "${path}" && pwd -P)" = "${path}" ]
}

# set_host <host>: the clone's configuration of this host. Cursor and
# cursor-agent read the same file: it is written again before cursor-agent.
set_host() {
  local form=json file folder
  case "$1" in
    claude) file=.mcp.json folder="" ;;
    codex) file=.codex/config.toml folder=.codex form=toml ;;
    *) file=.cursor/mcp.json folder=.cursor ;;
  esac
  real_folder "${folder}" && [ -f "${work}/repo/${file}" ] && [ ! -L "${work}/repo/${file}" ] \
    || { stop config "the configuration of a host is not a file of the clone itself" || return 1; }
  /usr/bin/perl "${e2e_dir}/s3-config.pl" "${form}" "${work}/repo/${file}" "${work}/bin/s3-front.sh" "$1" \
    || stop config "the configuration of a host could not be written"
}

make_clone() {
  local host dir="${work}/repo/.config/mcp-repo-relay" file folder
  git -c core.hooksPath=/dev/null clone --quiet --no-hardlinks --no-tags --single-branch --branch main -- "${slapex}" "${work}/repo" >&2 \
    && git -C "${work}/repo" remote remove origin \
    && [ -z "$(git -C "${work}/repo" remote)" ] \
    || { stop clone "slapex could not be cloned" || return 1; }
  for file in .mcp.json .codex/config.toml .cursor/mcp.json; do
    [ -f "${work}/repo/${file}" ] && [ ! -L "${work}/repo/${file}" ] \
      || { stop config "slapex does not have the configuration of a host" || return 1; }
  done
  # One after the other: mkdir -p would go through a link.
  for folder in .config .config/mcp-repo-relay; do
    [ -e "${work}/repo/${folder}" ] || [ -L "${work}/repo/${folder}" ] || mkdir "${work}/repo/${folder}"
    real_folder "${folder}" || { stop config "the folder of the definitions is not one of the clone itself" || return 1; }
  done
  [ ! -e "${dir}/github.toml" ] && [ ! -L "${dir}/github.toml" ] \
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
    [ ! -e "${home}/mcp-repo-relay/${key}" ] && [ ! -L "${home}/mcp-repo-relay/${key}" ] || return 1
  done
  echo "${key}"
}

# look_first: what the relay finds in the clone. doctor starts nothing and
# does not run op.
look_first() {
  local out host key op_path found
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
  (set -C && printf 'op %s\ndocker %s\n' "${op_path}" "${docker_path}" >"${work}/approved") || { stop folder "a file could not be written" || return 1; }
  key_github="$(new_key github "${out}")" || { stop doctor "the key of the clone is not new, or could not be read" || return 1; }
  note key "github ${key_github}"
  for host in ${hosts}; do
    key="$(new_key "selftest-${host}" "${out}")" || { stop doctor "the key of a definition is not new, or could not be read" || return 1; }
    keys_selftest="${keys_selftest}${host} ${key}"$'\n'
    note key "selftest-${host} ${key}"
  done
  # What s3-front.sh will ask in each host, asked here first.
  found="$(cd "${work}/repo" && "${work}/bin/s3-resolve.sh")" && [ "${found}" = "$(cat "${work}/approved")" ] \
    || { stop resolve "op and docker could not be found the way that the relay finds them, or are others than those of doctor" || return 1; }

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
    && [ -z "$(containers || echo unknown)" ] && (set -C && printf '%s\n' "${daemon}" >"${work}/daemon") \
    || { stop docker "Docker could not be asked, or a container has the key of the clone already" || return 1; }
}

# --- the hosts --------------------------------------------------------------

# wait_ready: until the first hub runs. Its container is noted as soon as
# there is one. When a hub came and went, and Docker could not be asked once in
# that time, its container was perhaps never seen: containers_blind.
wait_ready() {
  local end=$((SECONDS + limit_ready)) failed=0 busy=0 unknown=0 ready=0 status looked seen=0
  while :; do
    look_hubs
    looked=0
    ! note_containers || looked=1
    cursor_notes || break
    if [ "${hub_unknown}" = 1 ]; then
      unknown=$((unknown + 1))
      if [ "${unknown}" -ge 10 ]; then
        note hubs unknown
        stop cannot-tell "it cannot be told which hubs run for the clone"
        break
      fi
    else
      unknown=0
      if [ "${hub_count}" != 0 ]; then
        ready=1
        break
      fi
    fi
    if [ "${hub_unknown}" = 1 ]; then
      : # neither starting nor ended
    elif [ "${hub_busy}" = 1 ]; then
      if [ "${busy}" = 0 ]; then
        say "a hub is starting: approve the 1Password dialog"
        busy=1
        seen=0
      fi
      [ "${looked}" = 0 ] || seen=1
    elif [ "${busy}" = 1 ]; then
      busy=0
      if [ "${seen}" = 0 ]; then
        missed_containers
        containers_blind=1
      fi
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
  [ "${ready}" = 1 ] || return 1
  hub_checked="${hub_id}"
  see_containers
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

# ask_relay <state home> <definition> <file>: a relay of this script asks for
# initialize and tools/list; the answers go to the file, which must be a new one
# (a host could have put something there). Fails when an answer did not come, or
# the relay did not end well.
ask_relay() {
  [ ! -e "$3" ] && [ ! -L "$3" ] || return 1
  {
    printf '%s\n' '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"s3-check","version":"0"}}}' \
      && wait_answer "$3" 1 \
      && printf '%s\n' '{"jsonrpc":"2.0","method":"notifications/initialized"}' '{"jsonrpc":"2.0","id":2,"method":"tools/list"}' \
      && wait_answer "$3" 2
  } | (set -C && relay_in "$1" "$2" 2>/dev/null >"$3")
}

# check_tools: a relay of this script, on the hub that runs. The tools must be
# exactly those that read.
check_tools() {
  local found
  ask_relay "${hub_home}" github "${work}/tools.out" || {
    note tools no-answer
    stop tools "tools/list got no answer, or the relay did not end well: do not paste anything into a host"
    return 1
  }
  found="$(/usr/bin/perl "${e2e_dir}/s3-tools.pl" "${work}/tools.out" "${read_tools}" "${write_tools}" 2>/dev/null)" || {
    note tools "${found:-not-of-the-form}"
    stop tools "the tools are not exactly those that read: do not paste anything into a host"
    return 1
  }
  note tools "${found}"
  same_hub
}

# note_text <file>: a note of s3-front.sh, when it is whole and has only the
# known words.
note_text() {
  local text
  [ -f "$1" ] && [ ! -L "$1" ] && text="$(cat "$1" 2>/dev/null)" && [[ "${text}" =~ ${note_form} ]] || return 1
  printf '%s\n' "${text}"
}

# starts_of <host> [definition]: the word of every start that s3-front.sh noted
# (relay, or why not), or unreadable; one on a line.
starts_of() {
  local file text i
  [ -d "${work}/front" ] && [ -r "${work}/front" ] || { echo unreadable && return; }
  # One that is being written gets its name in a moment.
  for i in 1 2 3; do
    [ -n "$(find "${work}/front" -name ".new.$1.${2:-*}.*" 2>/dev/null)" ] || break
    sleep 1
  done
  for file in "${work}/front/.new.$1."${2:-*}.* "${work}/front/$1."${2:-*}.*; do
    [ -e "${file}" ] || [ -L "${file}" ] || continue
    case "${file##*/}" in .new.*) echo unreadable && continue ;; esac
    if text="$(note_text "${file}")"; then echo "${text##*start }"; else echo unreadable; fi
  done
}

# look_notes <host>: notes is refused (s3-front.sh did not start a relay for it,
# at least once), unreadable (a note could not be read), or good.
look_notes() {
  local words
  words="$(starts_of "$1")"
  notes=good
  ! grep -qx unreadable <<<"${words}" || notes=unreadable
  [ -z "$(grep -vx -e relay -e unreadable <<<"${words}")" ] || notes=refused
}

# cursor_notes: nothing that Cursor started was refused, and all can be read.
cursor_notes() {
  look_notes cursor
  [ "${notes}" != good ] || return 0
  note host "cursor $(front cursor github)"
  note selftest "cursor not-asked $(front cursor selftest-cursor)"
  if [ "${notes}" = refused ]; then
    stop refused "the relay was not started: from Cursor, it would not use what you approved, or not in the clone"
  else
    stop cannot-tell "it cannot be told how Cursor started the relay"
  fi
}

# front <host> <definition>: what s3-front.sh noted, as one line of known
# words: how often it was started, whether every start was alike, and the
# first start; then how many notes could not be read, and every reason why a
# relay was not started, when there are any.
front() {
  local file first="" starts=0 alike=yes text name value out="" words
  for file in "${work}/front/$1.$2."*; do
    text="$(note_text "${file}")" || continue
    starts=$((starts + 1))
    [ -n "${first}" ] || first="${text}"
    [ "${text}" = "${first}" ] || alike=no
  done
  while read -r name value; do
    [ -z "${name}" ] || out="${out} ${name}=${value}"
  done <<<"${first}"
  words="$(starts_of "$1" "$2" | sort -u)"
  ! grep -qx unreadable <<<"${words}" || out="${out} unreadable=yes"
  words="$(grep -vx -e relay -e unreadable <<<"${words}" | grep . | tr '\n' ,)"
  echo "starts=${starts} alike=${alike}${out}${words:+ refused=${words%,}}"
}

# selftest_hub <state home> <host> <key>: the start time and the pid of the hub
# of the host's selftest. Fails when none runs, or it cannot be told.
selftest_hub() {
  local rows row started pid running="^$3 +\"[^\"]*\" +selftest-$2 +running +([0-9TZ:-]+) "
  rows="$(ps_of "$1")" && row="$(grep "^$3 " <<<"${rows}")" && [[ "${row}" =~ ${running} ]] || return 1
  started="${BASH_REMATCH[1]}"
  pid="$(/usr/bin/perl "${tools_pl}" json "$1/mcp-repo-relay/$3/meta.json" hub_pid 2>/dev/null)"
  [[ "${pid}" =~ ^[0-9]+$ ]] || return 1
  echo "${started} ${pid}"
}

# answers <state home> <host> <key> <file>: the word of selftest for a hub that
# was ready: does a request through it reach the fake upstream? The relay of this
# script would start a hub when the one of the host has ended: that one says
# nothing of the host.
answers() {
  local before now
  before="$(selftest_hub "$1" "$2" "$3")" \
    && ask_relay "$1" "selftest-$2" "$4" \
    && [ "$(/usr/bin/perl "${tools_pl}" initialized "$4" 2>/dev/null)" = ok ] \
    && now="$(selftest_hub "$1" "$2" "$3")" || {
    echo ready-only
    return
  }
  if [ "${now}" = "${before}" ]; then echo works; else echo replaced; fi
}

# selftest <host>: did the check of the port's owner work in the hub of the
# fake upstream (#34)? The worst word of all state homes:
#   owner-check-fails  the hub says so
#   not-ready          a hub was started, and never was ready
#   replaced           ready, but another hub was there after the request of this
#                      script: not measured
#   ready-only         ready, but no request was seen to succeed: not measured
#   works              ready, and a request of this script got its answer
#   not-started        there is no hub: not measured
selftest() {
  local key home log word found=" " i=0
  key="$(sed -n "s/^$1 //p" <<<"${keys_selftest}")"
  for home in "${homes[@]}"; do
    i=$((i + 1))
    log="${home}/mcp-repo-relay/${key}/hub.log"
    [ -f "${log}" ] || continue
    word=not-ready
    if grep -q 'msg="hub is ready"' "${log}"; then
      word="$(answers "${home}" "$1" "${key}" "${work}/selftest-$1.${i}.out")"
    fi
    # After the request: it can be what fails.
    if grep -q -e "the owner check of the upstream's port does not work on this system" -e upstream_not_verified "${log}"; then
      word=owner-check-fails
    fi
    found="${found}${word} "
  done
  for word in owner-check-fails not-ready replaced ready-only works; do
    case "${found}" in *" ${word} "*) echo "${word}" && return ;; esac
  done
  echo not-started
}

# version_of <text of a host>: its first version, digits and dots only (two to
# five numbers of up to six digits), or unknown. A letter right after it, or
# after a dot, means that the form is not known.
version_of() {
  local found
  found="$(LC_ALL=C sed -nE 's/^[^0-9]*([0-9]{1,6}(\.[0-9]{1,6}){1,4})([^0-9A-Za-z._].*)?$/\1/p' <<<"$1" 2>/dev/null | head -n 1)"
  echo "${found:-unknown}"
}

# before <title>: the last looks before the question is given.
before() {
  local where="it is in the clipboard"
  same_hub || return 1
  last_before="${hub_last}"
  # The time of the last request is in whole seconds.
  sleep 1
  [ "${interrupted}" = 0 ] || return 1
  to_clipboard "${question}" || where="it could NOT be copied: select it here and copy it, or type it"
  [ "${interrupted}" = 0 ] || return 1
  echo >&2
  echo "The question for $1 (${where}):" >&2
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
  see_containers
  if [[ "${hub_last}" != - && ("${last_before}" = - || "${hub_last}" > "${last_before}") ]]; then asked=yes; fi
  how="$(front "$1" github)"
  note host "$1 answer=${answer} request_to_the_hub=${asked} ${how}"
  note selftest "$1 $(selftest "$1") $(front "$1" "selftest-$1")"
  [ "${answer}" = yes ] || problem "$1-answer" "noted: $2 did not answer all three"
  [ "${asked}" = yes ] || problem "$1-request" "the hub got no request while $2 was asked"
  [ "${how}" != "${no_start}" ] || problem "$1-start" "$2 did not start the relay"
  look_notes "$1"
  case "${notes}" in
    refused) problem "$1-refused" "a relay was not started: from $2, it would not use what you approved, or not in the clone" ;;
    unreadable) problem "$1-notes" "it cannot be told how $2 started the relay" ;;
  esac
}
# What front says when there is no note.
no_start="starts=0 alike=yes"

cursor_host() {
  local where="paste (the folder is in the clipboard)"
  if cursor_runs; then
    say "quit Cursor completely (Cmd-Q) first"
    while cursor_runs; do
      read_line
      [ $? != 2 ] || return 1
    done
  fi
  note version "cursor $(version_of "$(cursor_version)")"
  [ "${interrupted}" = 0 ] || return 1
  to_clipboard "${work}/repo" || where="type this folder (it could NOT be copied)"
  [ "${interrupted}" = 0 ] || return 1
  echo >&2
  echo "1. Open Cursor from the Dock. In an editor window: File > Open Folder, press Cmd-Shift-G and" >&2
  echo "   ${where}:" >&2
  echo "     ${work}/repo" >&2
  echo "2. Trust the folder. In the list of the MCP servers, turn on github-op-integrated and" >&2
  echo "   selftest-cursor (no other)." >&2
  echo "3. Approve the 1Password dialog within a minute. Paste nothing yet." >&2
  hosts_opened=1
  wait_ready || return 1
  say "the hub is ready; looking at its tools"
  check_tools || return 1
  cursor_notes || return 1
  before Cursor || return 1
  [ "${interrupted}" = 0 ] || return 1
  say "you may give it to the chat of Cursor now. Allow only the tools of github-op-integrated"
  after cursor Cursor || return 1
  say "quit Cursor completely (Cmd-Q) now"
  wait_closed "${limit_close}" "waiting until Cursor has ended its relays: quit Cursor (Cmd-Q)" \
    || stop host-open "Cursor still runs its relays"
}

# terminal_host <host> <title> <command>: a host in this terminal.
terminal_host() {
  local host="$1" title="$2" command="$3" saved status
  note version "${host} $(version_of "$("${command}" --version 2>/dev/null </dev/null)")"
  # The others were set in make_clone.
  [ "${host}" != cursor-agent ] || set_host "${host}" || return 1
  before "${title}" || return 1
  while :; do
    ask '^$' "Press Enter to open ${title} here. Trust the folder, allow github-op-integrated and selftest-${host}, give it the question, read the answer, and leave the host." || return 1
    saved="$(stty -g 2>/dev/null)"
    [ "${interrupted}" = 0 ] || return 1
    (cd "${work}/repo" && exec "${command}")
    status=$?
    [ -z "${saved}" ] || stty "${saved}" 2>/dev/null
    echo >&2
    note host_end "${host} ${status}"
    # A host may end with a small status in an ordinary way, and with 130 after
    # Ctrl-C. The rest: it could not be run, or a signal ended it.
    if [ "${status}" -ge 126 ] && [ "${status}" != 130 ]; then
      problem "${host}-end" "${title} did not end in an ordinary way (exit status ${status})"
    fi
    [ "${interrupted}" = 0 ] || return 1
    wait_closed "${limit_close}" "waiting until ${title} has ended its relays" \
      || { stop host-open "${title} still runs its relays" || return 1; }
    [ "${interrupted}" = 0 ] || return 1
    [ "$(front "${host}" github)" = "${no_start}" ] || break
    ask '^[yn]$' "${title} did not start the server. Open it once more? [y/n]" || return 1
    [ "${line}" = y ] || break
  done
  after "${host}" "${title}"
}

# --- the end ----------------------------------------------------------------

# same_work: the folder of this run, and the clone in it (once it was made), are
# still the ones that this run made.
same_work() {
  [[ "${work##*/}" =~ ^mrr-s3\.[A-Za-z0-9]{6}$ ]] && [ "${work}" = "${home_dir}/${work##*/}" ] \
    && [ -d "${work}" ] && [ ! -L "${work}" ] && [ -O "${work}" ] \
    && [ -n "${work_id}" ] && [ "$(/usr/bin/stat -f '%d:%i' "${work}")" = "${work_id}" ] \
    && [ -n "${work_mark}" ] && [ -f "${work}/mark" ] && [ ! -L "${work}/mark" ] \
    && [ "$(cat "${work}/mark")" = "${work_mark}" ] || return 1
  [ -n "${repo_id}" ] || return 0
  real_folder "" && [ "$(/usr/bin/stat -f '%d:%i' "${work}/repo")" = "${repo_id}" ]
}

# remove_work removes the folder that this run made, and nothing else.
remove_work() {
  same_work || return 1
  rm -rf -- "${work}" && [ ! -e "${work}" ]
}

# stop_hubs: the hubs of the five servers of the clone. stop takes no key: it
# is told the root (the clone) and the name of each server. In another folder, it
# could reach the hubs of another repository: the clone is looked at before each
# one. Returns 2 when it is another one: nothing more is stopped.
stop_hubs() {
  local home server failed=0
  for home in "${homes[@]}"; do
    for server in ${servers}; do
      same_work || return 2
      relay_in "${home}" stop "${server}" --root "${work}/repo" >/dev/null 2>&1 || failed=1
    done
  done
  return "${failed}"
}

# quiet_rows <the five keys>: is there nothing to tell of them in what ps shows
# (stdin)? ps shows no row of a key whose hub ended well. A row "stopped" with
# lines below it (indented) tells of a record that could not be read, or the
# like: what is left is then not known.
quiet_rows() {
  awk -v keys="$1" '
    BEGIN { bad = 0; n = split(keys, k, " "); for (i = 1; i <= n; i++) ours[k[i]] = 1 }
    /^ / { if (mine) bad = 1; next }
    { mine = ($1 in ours); if (mine && $0 !~ /^[0-9a-f]+ +([?]|"[^"]*") +[^ ]+ +stopped( |$)/) bad = 1 }
    END { exit bad }
  '
}

# all_stopped: no key of the clone has a hub, or something that a hub left.
# stop can end with 0 and still tell of an upstream that may be left.
all_stopped() {
  local home rows keys quiet end=$((SECONDS + limit_gone))
  keys="${key_github} $(cut -d ' ' -f 2 <<<"${keys_selftest}" | tr '\n' ' ')"
  [[ "${keys}" =~ ^([0-9a-f]{16}\ ){5}\ *$ ]] || return 1
  while :; do
    quiet=1
    for home in "${homes[@]}"; do
      rows="$(ps_of "${home}")" && quiet_rows "${keys}" <<<"${rows}" || quiet=0
    done
    [ "${quiet}" = 0 ] || return 0
    [ "${SECONDS}" -lt "${end}" ] || return 1
    sleep 1
  done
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
  local limit="${limit_close}" seen=1
  if [ "${hosts_opened}" = 1 ]; then
    say "cleaning up"
    [ "${interrupted}" = 0 ] || limit="${limit_close_interrupted}"
    # A relay of an open host would start the hub again.
    if ! wait_closed "${limit}" "close every host that has the clone open (Cursor: Cmd-Q)"; then
      cleanup=host-open
      return 1
    fi
    one_home
    see_containers || seen=0
    stop_hubs
    case $? in
      0) ;;
      2)
        cleanup=folder-changed
        return 1
        ;;
      *)
        cleanup=hub-not-stopped
        return 1
        ;;
    esac
    if ! all_stopped; then
      cleanup=hub-left-or-unknown
      return 1
    fi
    if ! none_left || [ "${seen}" = 0 ] || [ "${containers_blind}" = 1 ]; then
      cleanup=container-left-or-unknown
      return 1
    fi
    # A hub was ready, so there was a container: when none was ever seen, this
    # script did not look at the right place.
    if [ -n "${hub_checked}" ] && [ -z "${container_ids}" ]; then
      cleanup=container-never-seen
      return 1
    fi
  fi
  cleanup=folder-left
  remove_work || return 1
  cleanup="done"
}

# write_summary <text>: writes the text to a new file in the folder of the
# result (the one that this run made), never through a link, and reads it back.
write_summary() {
  local file="${result_dir}/summary.txt"
  [ -d "${result_dir}" ] && [ ! -L "${result_dir}" ] \
    && [ -n "${result_id}" ] && [ "$(/usr/bin/stat -f '%d:%i' "${result_dir}")" = "${result_id}" ] || return 1
  printf '%s\n' "$1" | /usr/bin/perl "${e2e_dir}/s3-config.pl" new "${file}" 2>/dev/null || return 1
  [ -f "${file}" ] && [ ! -L "${file}" ] && [ "$(cat "${file}" 2>/dev/null)" = "$1" ]
}

# finish <0 when it went to the end>: cleans up, writes the summary, and ends.
finish() {
  local status="$1" id text whole=1 name="${work##*/}" now
  # From here on, a signal changes nothing (also for what is started here).
  trap '' INT TERM HUP
  [ "${status}" = 0 ] || status=1
  [ "${interrupted}" = 0 ] || stopped=interrupted
  if [ -n "${work}" ]; then
    clean_up || say "the cleanup is not complete (${cleanup}): ~/${name} is kept"
  fi
  if [ -n "${slapex_before}" ]; then
    if ! now="$(slapex_state 2>/dev/null)"; then
      note slapex unknown
      problem slapex "slapex could not be read again: it cannot be told whether it is as it was at the start"
    elif [ "${now}" = "${slapex_before}" ]; then
      note slapex same
    else
      note slapex changed
      problem slapex "slapex is not as it was at the start (did something else work in it?)"
    fi
  fi
  for id in ${container_ids}; do note container "${id}"; done
  note container_looks_missed "${containers_missed}"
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
  (umask 077 && write_summary "${text}") || whole=0
  [ "${whole}${status}" != 00 ] || status=2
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
  build && [ -x "${relay_built}" ] && [ -x "${upstream_built}" ] && [ -x "${harness_built}" ] || { stop build "the build failed" || return 1; }
  [ "${interrupted}" = 0 ] || return 1
  slapex_before="$(slapex_state 2>/dev/null)" || { slapex_before="" && stop slapex "slapex could not be read" || return 1; }

  work_mark="$(/usr/bin/openssl rand -hex 16)" && [ -n "${work_mark}" ] || { stop folder "no random name could be made" || return 1; }
  work="$(mktemp -d "${home_dir}/mrr-s3.XXXXXX")" || { work="" && stop folder "the work folder could not be made" || return 1; }
  work_id="$(/usr/bin/stat -f '%d:%i' "${work}")"
  (umask 077 && set -C && printf '%s\n' "${work_mark}" >"${work}/mark" && mkdir "${work}/bin" "${work}/front" \
    && printf '%s\n' "${homes[@]}" ${homes_spelled[@]+"${homes_spelled[@]}"} >"${work}/homes" \
    && cp "${relay_built}" "${work}/bin/mcp-repo-relay" && cp "${upstream_built}" "${work}/bin/hub.test" \
    && cp "${harness_built}" "${work}/bin/harness.test" \
    && printf '%s\n' "${repo_root}/internal/e2e/harness" >"${work}/harness-folder" \
    && printf '%s\n' "op://none/none/none" >"${work}/no-ref" \
    && cp "${e2e_dir}/s3-front.sh" "${e2e_dir}/s3-resolve.sh" "${work}/bin/" && chmod 700 "${work}"/bin/*) \
    || { stop folder "the work folder could not be filled" || return 1; }
  (umask 077 && make_clone_and_tell) || {
    stopped="$(cat "${work}/stopped" 2>/dev/null)"
    return 1
  }
  repo_id="$(/usr/bin/stat -f '%d:%i' "${work}/repo")" && [ -n "${repo_id}" ] || { stop folder "the clone could not be looked at" || return 1; }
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
  home="$(real_path "${home_dir}/.local/state")" || fail "the folder of the hubs could not be told"
  homes=("${home}")
  homes_spelled=("${HOME}/.local/state")
  case "${XDG_STATE_HOME:-}" in
    *$'\n'* | */../* | */..) fail "XDG_STATE_HOME has a form that this script does not take; use a new terminal without it" ;;
    /*)
      home="$(real_path "${XDG_STATE_HOME}")" || fail "XDG_STATE_HOME could not be read; use a new terminal without it"
      homes=("${home}" "${homes[0]}")
      homes_spelled=("${homes_spelled[0]}" "${XDG_STATE_HOME}")
      one_home
      ;;
  esac
  claude_cmd="$(command -v claude)" || fail "claude was not found"
  codex_cmd="$(command -v codex)" || fail "codex was not found"
  agent_cmd="$(command -v cursor-agent || command -v agent)" || fail "cursor-agent was not found"

  started="$(date -u +%Y%m%dT%H%M%SZ)"
  result_dir="${results_root}/s3-${started}"
  (umask 077 && mkdir -p "${results_root}" && mkdir "${result_dir}") 2>/dev/null \
    || fail "the folder of the result could not be made"
  result_id="$(/usr/bin/stat -f '%d:%i' "${result_dir}")" || fail "the folder of the result could not be looked at"
  note started "${started}"
  steps
  finish $?
}

# A test sources this file and replaces some functions.
if [ "${BASH_SOURCE[0]}" = "$0" ]; then
  main "$@"
fi
