# The items of run.zsh: #57 and the first part of #58 of docs/manual-test.md,
# with a definition that has no token. The hub runs the real
# github-mcp-server image, which has access to the network; no message is
# sent to it, so no tool is called. The hub asks only for the ready path,
# which needs no token.

NAME=leftover
ABOUT="For the orchestrator (an agent): the container that is left after kill -9 of the hub, and the time of stop, on the real Docker (docs/manual-test.md, #57 and the first part of #58). No token, no op, no tool call."
ITEMS=(
  "57 after kill -9 of the hub, the container is left, is told by ps, doctor and stop, and can be removed; the next hub recovers"
  "58 the time that stop takes with a container"
)
PSHEAD="KEY REPO SERVER STATE STARTED LAST REQUEST UPSTREAM LOG"
T_READY=160
# finish closes the stdin of every relay before bgdone waits for them
T_BG=60

prepare() {
  dockerstart || return 1
  IMG=$(presetimage) TOOLS=$(presettools)
  [ -n "$IMG" ] && [ -n "$TOOLS" ] || { say "stopped: the preset does not have the pinned image or the tools"; return 1; }
  needimages "$IMG" "$DEVIMAGE" || return 1
  build
}
build() {
  say "building bin/mcp-repo-relay (in the dev container)"
  devrun "$ROOT/scripts/build-darwin.sh" && [ -x "$B/mcp-repo-relay" ] || { say "stopped: the build failed"; return 1; }
}

# The definition srv: the preset without its [secrets] and its Authorization. Checked again before it is used: a token
# must not be able to get in by a change of this file.
mkconf() {
  local f=$D/repo/.config/mcp-repo-relay/srv.toml
  print -r -- '[upstream]
kind = "docker"
image = "'"$IMG"'"
args = ["http"]
port = 8082
ready_path = "/.well-known/oauth-protected-resource"

[inject.headers]
"X-MCP-Tools" = "'"$TOOLS"'"' > "$f" && chmod 600 "$f" && ! grep -qiE 'secrets|op://|env:|authorization|token|inject\.env' "$f"
}

cmd() {
  SO=$("$B/mcp-repo-relay" "$@" 2> "$D/cmd.err"); RC=$?
  SE=$(cat "$D/cmd.err")
  print -r -- "$ $1 -> $RC"$'\n'"$SO"$'\n'"$SE" >> "$TRACE"
}
onlyhead() { [ "${${=1}}" = "$PSHEAD" ]; }

# the work folder, with the daemon noted, and no start yet
folder() {
  tr_ dnew && mkconf && print -r -- "$S2D" > "$D/daemon" && tr_ dsame || { rec "$1" start not-run "stage=folder"; return 1; }
  cmd ps; ck no-hub-before onlyhead "$SO"
}
# Start a hub through a relay (the start number $2), and note the id of its container as soon as there is one. Sets KEY, H
# (the hub), ID and CN (the name) of the container, and ends the relay again.
up() {
  local a b t0 rc noted= end
  ID= CN= H=
  t0=$(date +%s) a=$(now)
  # a signal waits until the start and the pid of the relay are noted: the clean-up needs both
  HELD=1
  tr_ relayhold "$2"; rc=$?
  [ "$rc" -ne 0 ] || child
  unheld
  [ "$rc" -eq 0 ] || { rec "$1" "start-$2" fail "stage=relay"; return 1; }
  KEY=$LK T0=$t0 end=$((SECONDS + T_READY))
  until [ -n "$noted" ] && tr_ psrow "$KEY" && [ "${PR[4]}" = running ]; do
    [ -n "$noted" ] || ! tr_ noteown || noted=yes
    [ "$SECONDS" -lt "$end" ] && running "$RP" || { rec "$1" "start-$2" fail "stage=ready" "id_noted=${noted:-no}"; tr_ relayend "$2"; return 1; }
    sleep 0.2
  done
  b=$(now)
  ID=$(tail -n 1 "$D/ids"); ID=${ID##* }
  H=$(meta "$KEY" hub_pid 2>> "$TRACE")
  CN=$(tr_ dsame && "${DK[@]}" ps --no-trunc --filter "id=$ID" --format '{{.Names}}' 2>> "$TRACE")
  tr_ relayend "$2"; ck relay-ends-with-0 [ "$?" = 0 ]
  ck starts-the-hub grep -q 'starting the hub for "srv"' "$D/err.$2"
  ck name-form eval '[[ "$CN" =~ "^mcp-repo-relay-srv-[0-9a-f]{8}$" ]]'
  ck recorded-name [ "$(meta "$KEY" upstream container)" = "$CN" ]
  ck ps-name has "${PR[*]}" "docker \"$CN\""
  cmd logs srv --root "$D/repo"; ck hub-is-ready has "$SO" 'msg="hub is ready"'
  READY_S=$(secs "$a" "$b")
}
# note the id of the container of the last start: the one of the key (there was none before the start: exkey fresh), and
# only when it has the name that the hub recorded
noteown() { local n; n=$(meta "$LK" upstream container) && noteid "$LK" "$n"; }
# the state of the containers of the key: "<id> <state>" per line; fails when docker cannot be asked
ofkey() { dsame 2>> "$TRACE" && "${DK[@]}" ps -a --no-trunc --filter "label=mcp-repo-relay.key=$KEY" --format '{{.ID}} {{.State}}' 2>> "$TRACE"; }
# the container of the complete id $1 is gone, on the noted daemon
isgone() { local o; dsame && o=$("${DK[@]}" ps -a --no-trunc --filter "id=$1" --format '{{.ID}}') && [ -z "$o" ]; }

item57() {
  folder 57 && up 57 1 && ckrow 57 start-1 "ready_s=$READY_S" && steps57
  finish
}
steps57() {
  local i o left id1=$ID name1=$CN h1=$H cli=unknown a b
  tr_ notehub "$KEY" "$T0" && [ "$HP" = "$H" ] && tr_ killhub || { rec 57 kill fail "stage=checks"; return; }
  for i in {1..50}; do [ "$(lockstate "$(sdir "$KEY")/hub.lock")" != free ] || break; sleep 0.1; done
  sleep 2
  o=$(ofkey)
  ck lock-is-free [ "$(lockstate "$(sdir "$KEY")/hub.lock")" = free ]
  ck container-goes-on [ "$o" = "$id1 running" ]
  ckrow 57 kill "containers=$(lines "$o")" "state=${${o##* }:-none}"

  left="may be left (from meta.json): hub pid $h1 (started "
  cmd ps; tr_ psrow "$KEY"
  case "$SO" in *"docker CLI pid "*" does not exist"*) cli=gone ;; *"docker CLI pid "*" exists"*) cli=exists ;; esac
  ck exit-0 [ "$RC" = 0 ]; ck left [ "${PR[4]}" = left ]; ck told has "$SO" "  $left"; ck name has "$SO" "docker container \"$name1\""
  ck see-doctor has "$SO" "; the container is not checked (doctor checks it)"; ck no-removal-command hasnot "$SO" "docker rm"
  ckrow 57 ps-after-kill "exit=$RC" "state=${PR[4]}" "docker_run_cli=$cli"

  cmd stop --root "$D/repo"
  ck exit-0 [ "$RC" = 0 ]; ck not-running has "$SE$SO" "stop: key $KEY (server srv): not running: nobody was seen holding hub.lock"
  ck told has "$SE$SO" "$left"; ck name has "$SE$SO" "docker container \"$name1\""; ck no-removal-command hasnot "$SE$SO" "docker rm"
  ck not-removed-by-stop [ "$(ofkey)" = "$id1 running" ]
  ckrow 57 stop-after-kill "exit=$RC"

  cmd doctor srv
  o=$(matching "$SO" "warn *hub of key $KEY *${(b)left}*")
  ck exit-0 [ "$RC" = 0 ]; ck told [ -n "$o" ]; ck name has "$o" "docker container \"$name1\""
  ck recorded has "$o" "it is the recorded container, on the current Docker; to check it and remove it, see the README (section 7, the row on upstreams left behind), on the Docker that the hub used"
  ck no-removal-command hasnot "$SO" "docker rm"; ck no-leftovers-yet [ ! -e "$(sdir "$KEY")/leftovers" ]
  ckrow 57 doctor-after-kill "exit=$RC" || return

  # doctor names the recorded container; the noted id has that name, and is the only one of the key; and the notes are
  # whole, with this id as the only one
  o=$(dsame 2>> "$TRACE" && "${DK[@]}" ps -a --no-trunc --filter "id=$id1" --format '{{.Names}}' 2>> "$TRACE")
  tr_ rightd && tr_ notesok && [ "${NOTED[*]}" = "$KEY $id1" ] && fullid "$id1" && [ -n "$name1" ] && [ "$o" = "$name1" ] && [ "$(ofkey)" = "$id1 running" ] || { rec 57 remove fail "stage=checks"; return; }
  dsame 2>> "$TRACE" && "${DK[@]}" rm -f "$id1" >> "$TRACE" 2>&1; i=$?
  ck exit-0 [ "$i" = 0 ]; ck gone isgone "$id1"; ck none-of-the-key [ -z "$(ofkey || echo unknown)" ]
  ckrow 57 remove "rm_exit=$i" || return

  up 57 2 || return
  ck another-hub [ "$H" != "$h1" ]; ck another-container [ "$ID" != "$id1" ]
  ck warned has "$SO" 'level=WARN msg="an earlier hub may have left its upstream running; see doctor" entries=1 dropped=0'
  ckrow 57 start-2 "ready_s=$READY_S"
  left="may be left (from leftovers): hub pid $h1 (started "
  cmd ps; tr_ psrow "$KEY"; ck running [ "${PR[4]}" = running ]; ck ps-told has "$SO" "  $left"; ck name has "$SO" "docker container \"$name1\""
  i=$RC; cmd doctor srv; ck exits-0 [ "$i$RC" = 00 ]; ck doctor-told has "$SO" "$left"; ck not-shown-by-docker has "$SO" "the current Docker daemon does not show the container"
  ckrow 57 told-by-the-next-hub "exit=$RC"

  a=$(now); cmd stop --root "$D/repo"; b=$(now)
  ck exit-0 [ "$RC" = 0 ]; ck stopped has "$SE$SO" "stopped: the hub pid $H has ended (nobody holds hub.lock)"; ck told has "$SE$SO" "$left"; ck container-gone isgone "$ID"
  ckrow 57 stop "exit=$RC" "seconds=$(secs "$a" "$b")"

  # the note about the first hub goes only when no container of any noted start is left
  if tr_ rightd && tr_ dockerleft; then
    tr_ forget "$KEY"; cmd ps; ck exit-0 [ "$RC" = 0 ]; ck nothing-told onlyhead "$SO"
    ckrow 57 forget "exit=$RC"
  else
    rec 57 forget fail "stage=containers"
  fi
}

item58() {
  local a b
  if folder 58 && up 58 1 && ckrow 58 start-1 "ready_s=$READY_S"; then
    a=$(now); cmd stop --root "$D/repo"; b=$(now)
    ck exit-0 [ "$RC" = 0 ]; ck stopped has "$SE$SO" "stopped: the hub pid $H has ended (nobody holds hub.lock)"; ck container-gone isgone "$ID"
    ckrow 58 stop "exit=$RC" "seconds=$(secs "$a" "$b")"
  fi
  finish
}

# Every note is as this script writes it: the starts, and for each noted id the noted daemon, a key and a number of a noted
# start, and a complete id; no start and no id twice, and no start without an id. Checked as a whole, before anything is
# removed by a note. Sets NOTED to what was checked ("<key> <id>" of every start): what is removed is taken from there, and
# the files are not read again.
notesok() {
  local l d keys ids n; local -a w ok; local -A seen
  typeset -ga NOTED; NOTED=()
  d=$(whole "$D/daemon") && keys=$(whole "$D/keys") && ids=$(whole "$D/ids") || return 1
  for l in "${(@f)keys}"; do [[ "$l" =~ '^relay [0-9a-f]{16}$' ]] || { echo "a noted start cannot be read"; return 1; }; done
  for l in "${(@f)ids}"; do
    w=(${=l})
    [ "${#w}" -eq 4 ] && [ "${w[1]}" = "$d" ] && [[ "${w[2]}" =~ '^[0-9a-f]{16}$' ]] && [[ "${w[3]}" =~ '^[1-9][0-9]{0,3}$' ]] && fullid "${w[4]}" || { echo "a noted id cannot be read"; return 1; }
    n=$(print -r -- "$keys" | grep -cxF "relay ${w[2]}")
    [ "${w[3]}" -le "$n" ] && [ -z "${seen[${w[4]}]}${seen[${w[2]}-${w[3]}]}" ] || { echo "a noted id does not belong to one noted start"; return 1; }
    seen[${w[4]}]=1 seen[${w[2]}-${w[3]}]=1
    ok+=("${w[2]} ${w[4]}")
  done
  # every id belongs to a start of its own: with as many ids as starts, every start has its id
  [ "${#ok}" -eq "$(print -r -- "$keys" | grep -c .)" ] || { echo "a noted start has no id"; return 1; }
  NOTED=("${ok[@]}")
}
# Remove the containers that are left of the starts of this run: only by an id that noteid noted, and only while the
# container still has the key of its note and a name as the hub gives it.
leftrm() {
  local l k; local -a w
  notesok && dsame || return 1
  for l in "${NOTED[@]}"; do
    w=(${=l})
    dsame && k=$("${DK[@]}" ps -a --no-trunc --filter "id=${w[2]}" --format '{{.Label "mcp-repo-relay.key"}} {{.Names}}') || return 1
    [[ "$k" =~ "^${w[1]} mcp-repo-relay-srv-[0-9a-f]{8}\$" ]] || continue
    fullid "${w[2]}" && dsame && "${DK[@]}" rm -f "${w[2]}"
  done
}
# as many ids as starts are noted
allnoted() { local a b; a=$(grep -c . "$D/keys") && b=$(grep -c . "$D/ids") && [ "$a" -eq "$b" ]; }

finish() {
  local i
  [ -n "$D" ] || return 0
  if tr_ rightd && [ ! -e "$D/keys" ] && [ ! -e "$D/bg" ] && [ ! -e "$D/state/mcp-repo-relay" ]; then
    # nothing was started
    cd "$ROOT" && tr_ rmtree "$D" "$DI" 'mrr-m3.??????' || rec cleanup folder unresolved "folder=${D:t}"
    D=
    return 0
  fi
  if tr_ rightd; then
    # a start whose container was not noted (the run was cut short): note it before the hub is stopped
    for i in {1..20}; do ! tr_ allnoted || break; tr_ noteown; sleep 0.5; done
    for i in 1 2; do tr_ mark "$D" "$DI" "end.$i"; done
  fi
  if ! tr_ dcleanup; then
    # What dcleanup could not do. The containers are removed only when every relay has ended (a relay that still runs
    # could start a hub again) and stop said that no hub runs.
    tr_ rightd && tr_ bgdone && ( cd "$D/repo" && tr_ "$B/mcp-repo-relay" stop --root "$D/repo" ) && tr_ leftrm
    tr_ dcleanup || rec cleanup folder unresolved "folder=${D:t}"
  fi
  cd "$ROOT"
  D=
}
