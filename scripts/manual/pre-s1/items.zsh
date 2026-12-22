# The items of run.zsh: #53 to #55 of docs/manual-test.md. Each has a work
# folder, a state home and a hub of its own. The upstream is the fake one of
# internal/hub's test binary; the definition has no [secrets] and a dummy
# token, so op is never looked for.

NAME=pre-s1
ABOUT="For the orchestrator (an agent): ps, doctor, logs and stop on a running hub, kill -9, and the idle end (docs/manual-test.md, #53 to #55). No op, no container, no MCP host."
ITEMS=(
  "53 ps, doctor, logs and stop on a running hub"
  "54 kill -9 of the hub: what is left is told, and the next relay recovers"
  "55 the hub ends when it is idle (about 3 minutes)"
)
PSHEAD="KEY REPO SERVER STATE STARTED LAST REQUEST UPSTREAM LOG"

prepare() {
  # docker is used for the build only
  dockerstart && needimages "$DEVIMAGE" || return 1
  say "building bin/mcp-repo-relay and the test binary of internal/hub (in the dev container)"
  devrun "$ROOT/scripts/build-darwin.sh" && devrun "$ROOT/scripts/test-darwin.sh" ./internal/hub -- -test.run '^$' && [ -x "$B/mcp-repo-relay" ] && [ -x "$B/darwin-test/internal/hub.test" ] || { say "stopped: the build failed"; return 1; }
}

finish() {
  [ -n "$D" ] || return 0
  if tr_ cleanup; then
    D=
  else
    cd "$ROOT"
    rec cleanup folder unresolved "folder=${D:t}"
    D=
  fi
}

# the definition srv, with the idle_timeout $1
mkconf() {
  print -r -- '[upstream]
kind = "exec"
command = "'"$B"'/darwin-test/internal/hub.test"
args = ["fake-upstream", "http", "--listen-host", "127.0.0.1", "--port", "${port}", "-hold-lock", "'"$D"'/obs"]
path = "/mcp"
ready_path = "/.well-known/oauth-protected-resource"

[inject.headers]
"Authorization" = "Bearer github_pat_dummyMANUAL"

[inject.env]
FAKE_UPSTREAM_MAX_LIFETIME = "0"

[lifecycle]
idle_timeout = "'"$1"'"' > "$D/repo/.config/mcp-repo-relay/srv.toml"
}

# run a command of the relay: its exit status goes to RC, stdout to SO, stderr to SE
cmd() {
  SO=$("$B/mcp-repo-relay" "$@" 2> "$D/cmd.err"); RC=$?
  SE=$(cat "$D/cmd.err")
  print -r -- "$ $1 -> $RC"$'\n'"$SO"$'\n'"$SE" >> "$TRACE"
}
# one ping through a new relay
ping() { SO=$(send 2> "$D/cmd.err"); SE=$(cat "$D/cmd.err"); print -r -- "$SO"$'\n'"$SE" >> "$TRACE"; }
ck_ping() {
  ck relay-ends-with-0 has "$SO" "relay exit=0"
  ck answer has "$SO" '"id":1'
  ck answer-is-a-result has "$SO" '"result"'
}
ck_starts() { ck a-hub-is-started has "$SE" 'starting the hub for "srv"'; }
onlyhead() { [ "${${=1}}" = "$PSHEAD" ]; }

# a new work folder with a running hub of the idle_timeout $2; sets KEY, H (the hub) and U (the upstream)
start() {
  T0=$(date +%s)
  tr_ dnew && mkconf "$2" || { rec "$1" start not-run "stage=folder"; return 1; }
  cmd ps; ck no-hub-before onlyhead "$SO"
  ping; ck_ping; ck_starts
  KEY=$(print -rl -- "$D/state/mcp-repo-relay"/*(N/:t))
  ck one-state-folder eval '[[ "$KEY" =~ "^[0-9a-f]{16}$" ]]'
  H=$(meta "$KEY" hub_pid 2>> "$TRACE"); U=$(meta "$KEY" upstream pid 2>> "$TRACE")
  ck pids [ -n "$H" -a -n "$U" ]
  ck upstream-runs [ "$(upstate "$U")" = held ]
  ckrow "$1" start
}

item53() {
  start 53 30m && steps53
  finish
}
steps53() {
  local a b f
  cmd ps
  ck exit-0 [ "$RC" = 0 ]; ck header onlyhead "${SO%%$'\n'*}"; ck two-lines [ "$(lines "$SO")" = 2 ]
  tr_ psrow "$KEY"; ck running [ "${PR[4]}" = running ]; ck server [ "${PR[3]}" = srv ]; ck upstream has "${PR[*]}" " exec pid=$U "
  ck times eval '[[ "${PR[5]} ${PR[6]}" =~ "^[0-9T:-]+Z [0-9T:-]+Z$" ]]'
  ckrow 53 ps "exit=$RC" "state=${PR[4]}"

  cmd doctor
  ck exit-0 [ "$RC" = 0 ]; ck no-error [ "$(lines "$SO" 'error*')" = 0 ]
  for f in 'git: ' 'config srv: ' 'upstream srv: command ' 'state home ' 'state directory srv: ' 'socket srv: ' "hub of key $KEY (server srv): running" "hub of key $KEY (server srv): hub.log is " 'owner check: it works'; do
    ck "line-${${f%%[: ]*}}" [ "$(lines "$SO" "ok    ${(b)f}*")" = 1 ]
  done
  ckrow 53 doctor "exit=$RC" "ok_lines=$(lines "$SO" 'ok *')"

  cmd logs srv --root "$D/repo"
  ck exit-0 [ "$RC" = 0 ]; ck which-log has "$SE" "logs: the log of the hub of key $KEY: "; ck ready has "$SO" 'msg="hub is ready"'; ck upstream-output-hidden hasnot "$SO" 'msg="upstream output"'
  cmd logs srv --root "$D/repo" --raw
  ck raw-exit-0 [ "$RC" = 0 ]; ck raw-shows-upstream-output has "$SO" 'msg="upstream output"'
  ckrow 53 logs "exit=$RC"

  a=$(now); cmd stop --root "$D/repo"; b=$(now)
  ck exit-0 [ "$RC" = 0 ]; ck stopped has "$SE$SO" "stop: key $KEY (server srv): stopped: the hub pid $H has ended (nobody holds hub.lock)"
  ck upstream-ended [ "$(upstate "$U")" = free ]
  ck no-socket [ ! -e "$(sdir "$KEY")/hub.sock" ]
  for f in hub.lock hub.log meta.json; do ck "kept-$f" [ -f "$(sdir "$KEY")/$f" ]; done
  ck record-of-the-hub [ "$(meta "$KEY" hub_pid)" = "$H" ]; ck record-has-no-upstream [ "$(meta "$KEY" upstream state)" = none ]
  f=$RC; cmd ps; ck ps-shows-nothing onlyhead "$SO"
  ckrow 53 stop "exit=$f" "seconds=$(secs "$a" "$b")"

  cmd stop --root "$D/repo"
  ck exit-0 [ "$RC" = 0 ]; ck not-running has "$SE$SO" "stop: key $KEY (server srv): not running: nobody was seen holding hub.lock"
  ckrow 53 stop-again "exit=$RC"
}

item54() {
  start 54 30m && steps54
  finish
}
steps54() {
  local left h2 i
  left="hub pid $H (started "
  tr_ notehub "$KEY" "$T0" && [ "$HP" = "$H" ] && tr_ killhub || { rec 54 kill fail "stage=checks"; return; }
  for i in {1..50}; do [ "$(lockstate "$(sdir "$KEY")/hub.lock")" != free ] || break; sleep 0.1; done
  ck lock-is-free [ "$(lockstate "$(sdir "$KEY")/hub.lock")" = free ]
  ck upstream-goes-on [ "$(upstate "$U")" = held ]
  i=$(ps -p "$U" -o comm=); ck upstream-command [ "${i:t}" = hub.test ]
  ckrow 54 kill

  cmd ps; tr_ psrow "$KEY"
  ck exit-0 [ "$RC" = 0 ]; ck left [ "${PR[4]}" = left ]
  ck told has "$SO" "  may be left (from meta.json): $left"
  ck how-to-look has "$SO" "server \"srv\", exec: upstream pid $U exists (it may be another process that reused the pid); to tell whether it is the upstream, look at its start time and command name with: ps -p $U -o lstart=,comm="
  ckrow 54 ps-after-kill "exit=$RC" "state=${PR[4]}"

  cmd doctor
  ck exit-0 [ "$RC" = 0 ]; ck left has "$SO" "ok    hub of key $KEY (server srv): left"
  ck told has "$SO" "warn  hub of key $KEY (server srv): may be left (from meta.json): $left"
  ck no-leftovers-yet [ ! -e "$(sdir "$KEY")/leftovers" ]
  ck docker-not-asked hasnot "$SO" "docker ps"; ck no-removal-command hasnot "$SO" "docker rm"
  ckrow 54 doctor-after-kill "exit=$RC"

  ping; ck_ping; ck_starts
  h2=$(meta "$KEY" hub_pid); ck another-hub [ -n "$h2" -a "$h2" != "$H" ]
  cmd logs srv --root "$D/repo"; ck warned has "$SO" 'level=WARN msg="an earlier hub may have left its upstream running; see doctor" entries=1 dropped=0'
  ckrow 54 next-relay

  cmd ps; tr_ psrow "$KEY"
  ck exit-0 [ "$RC" = 0 ]; ck running [ "${PR[4]}" = running ]; ck told has "$SO" "  may be left (from leftovers): $left"
  ck how-to-forget has "$SO" "once what may be left is dealt with, and no session uses the server, remove "
  ckrow 54 ps-after-next-relay "exit=$RC" "state=${PR[4]}"

  cmd stop --root "$D/repo"
  ck exit-0 [ "$RC" = 0 ]; ck stopped has "$SE$SO" "stopped: the hub pid $h2 has ended (nobody holds hub.lock)"
  ck told has "$SE$SO" "stop: key $KEY (server srv): may be left (from leftovers): $left"; ck not-stopped-by-stop [ "$(upstate "$U")" = held ]
  ckrow 54 stop "exit=$RC" || return

  # what is left is ended by its own stop file (no signal is sent), and then the note about it is removed
  tr_ rightd && [ ! -L "$D/obs/stop" ] && : > "$D/obs/stop" || { rec 54 forget fail "stage=folder"; return; }
  for i in {1..100}; do [ "$(upstate "$U")" != free ] || break; sleep 0.1; done
  ck ended [ "$(upstate "$U")" = free ]; ! tr_ rightd || rm -f -- "$D/obs/stop"
  cmd ps; tr_ psrow "$KEY"; ck still-told [ "${PR[4]}" = left ]
  [ "$(upstate "$U")" != free ] || tr_ forget "$KEY"
  cmd ps; ck exit-0 [ "$RC" = 0 ]; ck nothing-told onlyhead "$SO"
  ckrow 54 forget "exit=$RC"
}

item55() {
  start 55 2m && steps55
  finish
}
steps55() {
  local last out t e waited s0=$SECONDS
  tr_ psrow "$KEY"; last=$(tool epoch "${PR[6]}")
  cmd logs srv --root "$D/repo"; ck no-idle-line-yet hasnot "$SO" 'stopping the hub because it was idle'
  # 2 minutes, and up to a quarter of it until the hub looks again; the clean-up; and some more
  while [ "$(lockstate "$(sdir "$KEY")/hub.lock")" = held ] && [ $((SECONDS - s0)) -lt 240 ]; do sleep 1; done
  waited=$((SECONDS - s0))
  ck lock-is-free [ "$(lockstate "$(sdir "$KEY")/hub.lock")" = free ]
  cmd logs srv --root "$D/repo"
  out=$(matching "$SO" '*level=INFO msg="stopping the hub because it was idle" idle_timeout=2m0s*')
  ck one-idle-line [ "$(lines "$SO" '*stopping the hub because it was idle*')" = 1 ]
  t=$(tool epoch "${${out#time=}%% *}")
  ck times [ -n "$last" -a -n "$t" ]
  e=none
  if [ -n "$last" ] && [ -n "$t" ]; then e=$(secs "$last" "$t"); ck not-before-the-timeout eval '(( t - last >= 120 ))'; fi
  ck record-of-the-hub [ "$(meta "$KEY" hub_pid)" = "$H" ]; ck record-has-no-upstream [ "$(meta "$KEY" upstream state)" = none ]
  ck upstream-ended [ "$(upstate "$U")" = free ]; ck no-socket [ ! -e "$(sdir "$KEY")/hub.sock" ]
  cmd ps; ck ps-shows-nothing onlyhead "$SO"
  ckrow 55 idle "idle_line_after_last_request_s=$e" "waited_s=$waited"

  ping; ck_ping; ck_starts
  t=$(meta "$KEY" hub_pid); ck another-hub [ "$t" != "$H" ]
  cmd stop --root "$D/repo"; ck stop-exit-0 [ "$RC" = 0 ]; ck stopped has "$SE$SO" "stopped: the hub pid $t has ended (nobody holds hub.lock)"
  ckrow 55 next-relay
}
