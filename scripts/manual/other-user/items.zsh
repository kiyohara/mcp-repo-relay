# The items of run.zsh: #42 to #44, and #37 as their sum, of
# docs/dev/manual-test/. The hub runs in the foreground form (`hub --config
# --socket`) as a child of this shell and as the user who started the script.
# The upstream is the test child of internal/hub's test binary; the definition
# has no [secrets] and a dummy token, so op is never looked for.
#
# The other user is the system user nobody: one perl with the text of
# opponent.pl, started once with sudo as a coprocess of this shell. The two
# places where sudo is called are othercmd and otherkill; nothing else runs
# with it. What a program of another user can do to a port does not depend on
# whether that user can log in, so no account is made.

NAME=other-user
ABOUT="For the user: whether another user of this Mac can take the port of an exec upstream, and whether the hub then sends it anything (docs/dev/manual-test/, #37 and #42 to #44). Asks before it uses sudo. No op, no Docker, no MCP host."
ITEMS=(
  "42 another user binds beside the port while the upstream listens"
  "43 another user has the port before the upstream listens"
  "44 another user takes the port after the upstream closed its listener"
  "37 the sum of #42 to #44"
)
SUDO=/usr/bin/sudo
OPP=${${(%):-%x}:A:h}/opponent.pl
CHILDBIN=$B/darwin-test/internal/hub.test
# seconds: for the password (sudo itself gives up earlier), for the end of the other user, for the hub
T_HELLO=330 T_QUIT=10 T_READY=30 T_HUB=45

# what the clean-up knows of: the other user (OSTATE; OJ, the job of sudo; OPID, OLS and OUID, the pid, start time and uid
# of its perl), the hub (HJ, HRC) and its upstream (U, ULS, UP: pid, start time, port)
typeset -g OSTATE= OJ= OPID= OLS= OUID= ANS= HJ= HRC= U= ULS= UP= CODE= XRE= RESULT=
# what #37 sums up
typeset -gA SEEN

prepare() {
  [ "$EUID" -ne 0 ] || { say "stopped: do not run this as root"; return 1; }
  plain "$OPP" && [ -r "$OPP" ] || { say "stopped: opponent.pl is not here"; return 1; }
  [ -x "$B/mcp-repo-relay" ] && [ -x "$CHILDBIN" ] || {
    say "stopped: the binaries are not built. The orchestrator builds them before the user starts this:"
    say "  scripts/build-darwin.sh"
    say "  scripts/test-darwin.sh ./internal/hub -- -test.run '^\$'"
    return 1
  }
}

# --- the other user ---------------------------------------------------------

unsigned() { local n=${1// /}; [[ "$n" =~ '^-?[0-9]+$' ]] || return 1; [ "$n" -ge 0 ] || n=$((n + 4294967296)); print -r -- "$n"; }
myuid() { id -u; }
nobodyuid() { unsigned "$(id -u nobody)"; }

ask() {
  local a
  print -rl -- "" \
    "This script needs sudo for one thing: a small program that runs as the system user nobody," \
    "and plays another user of this Mac who wants the port of the hub's upstream." \
    "  start:  /usr/bin/sudo -u nobody /usr/bin/perl - mrr-other-user" \
    "          (the program is opponent.pl in the folder of this script; it opens ports, reads and writes" \
    "          no file, and ends with this script, and after 5 minutes in any case)" \
    "  end:    only if it does not end when it is told to:" \
    "          /usr/bin/sudo -n -u nobody /bin/kill -TERM <the pid of that program>" \
    "Nothing else runs with sudo. No account is made, and nothing is installed or changed." \
    "sudo itself asks for your Mac password, once. This script does not see the password." \
    ""
  print -rn -- "Go on? Type y and press Return: "
  read -r a || a=
  [ "$a" = y ]
}

# the two uses of sudo
othercmd() { cd / && exec "$SUDO" -u nobody /usr/bin/perl - mrr-other-user; }
otherkill() {
  otherok || { echo "no signal: it is not shown to be the program that this script started"; return 1; }
  "$SUDO" -n -u nobody /bin/kill -TERM "$OPID" < /dev/null
}

# the pid $OPID is a process of the user nobody, not of this user, with the noted start time (when one is noted), and it
# comes from the sudo that this shell started
otherok() {
  local u p i
  onepid "$OPID" && u=$(unsigned "$(ps -p "$OPID" -o uid=)") && [ "$u" = "$OUID" ] && [ "$u" != "$(myuid)" ] || { echo "not a process of nobody"; return 1; }
  [ -z "$OLS" ] || othersame || { echo "not the process that was noted"; return 1; }
  p=$OPID
  for i in {1..8}; do
    [ "$p" != "$OJ" ] || return 0
    p=$(ps -p "$p" -o ppid= | tr -d ' ')
    onepid "$p" || break
  done
  echo "not started by this shell"; return 1
}
# the noted process still runs
othersame() { [ -n "$OLS" ] && [ "$(ps -p "$OPID" -o lstart=)" = "$OLS" ]; }

# Ask, and start the other user. OSTATE tells how that ended: ready, or why there is none.
other_start() {
  local line= end; local -a w
  OUID=$(nobodyuid) && [ -x "$SUDO" ] || { OSTATE=no-sudo; return 1; }
  ask || { OSTATE=declined; return 1; }
  # A signal waits. Ctrl-C at the password ends sudo: that is a password that was not given, and no other user.
  HELD=1
  coproc othercmd
  OJ=$!
  { print -r -p -- "$(<"$OPP")"; } 2>> "$TRACE"
  end=$((SECONDS + T_HELLO))
  while [ "$SECONDS" -lt "$end" ]; do
    if read -r -t 1 -p line; then break; fi
    running "$OJ" || break
    sleep 0.1
  done
  w=(${=line})
  if [ "${#w}" -ne 4 ] || [ "${w[1]}" != hello ]; then
    OSTATE=sudo-refused PENDING= HELD=
    ! running "$OJ" || OSTATE=no-answer
    return 1
  fi
  OPID=${w[4]}
  if [ "${w[2]} ${w[3]}" = "$OUID $OUID" ] && tr_ otherok && OLS=$(ps -p "$OPID" -o lstart=) && [ -n "$OLS" ]; then OSTATE=ready; else OSTATE=not-the-other-user; fi
  unheld
  [ "$OSTATE" = ready ]
}
# the other user is there; else the item $1 is not run
needother() {
  [ -n "$OSTATE" ] || other_start
  [ "$OSTATE" != ready ] || running "$OJ" || OSTATE=other-user-ended
  [ "$OSTATE" = ready ] || { rec "$1" other-user not-run "stage=$OSTATE"; return 1; }
}
# one command for the other user; its answer goes to ANS
other() {
  ANS=
  ! running "$OJ" || { { print -r -p -- "$1"; } 2>> "$TRACE" && read -r -t 15 -p ANS; }
  print -r -- "other user: $1 -> ${ANS:-no answer}" >> "$TRACE"
  [ -n "$ANS" ]
}
# what the other user got, in N (total ready mcp other auth far); fails when it does not tell
typeset -gA N
counted() {
  local f; local -a w
  N=()
  other report || return 1
  w=(${=ANS})
  [[ "$ANS" =~ '^report total=[0-9]+ ready=[0-9]+ mcp=[0-9]+ other=[0-9]+ auth=[0-9]+ far=[0-9]+$' ]] || return 1
  for f in "${(@)w[2,-1]}"; do N[${f%%=*}]=${f#*=}; done
}
# the other user ends when it is told to; if not, it (and only it) gets a SIGTERM. It is looked at that it has ended
other_end() {
  local how=by-itself
  [ -n "$OJ" ] || return 0
  if running "$OJ"; then
    { print -r -p -- quit; } 2>> "$TRACE"
    tr_ jobwait "$OJ" "$T_QUIT"
    if running "$OJ"; then how=killed; tr_ otherkill; tr_ jobwait "$OJ" 5; fi
  fi
  if running "$OJ" || othersame; then
    rec cleanup other-user unresolved "pid=${OPID:-unknown}" "ends_by_itself_within_s=300"
  elif [ -n "$OPID" ]; then
    rec cleanup other-user pass "ended=$how"
  fi
  OJ= OPID= OLS=
}

# --- the hub ----------------------------------------------------------------

# the work folder; short, because the socket is in it
folder() {
  local d
  d=$(mktemp -d "$DBASE/mrr-ou.XXXXXX") && DI=$(stat -f '%d:%i' "$d") || return 1
  D=$d
  mkdir -m 700 "$D/s" "$D/state" "$D/t"
}
# the definition; $1 is one more flag of the upstream, and $2 the name of the file that it waits for
conf() {
  print -r -- '[upstream]
kind = "exec"
command = "'"$CHILDBIN"'"
args = ["hub-test-child", "-port", "${port}", "-lifetime", "10m", "'"$1"'", "'"$D/$2"'"]
path = "/mcp"
ready_path = "/.well-known/oauth-protected-resource"
ready_timeout = "60s"

[inject.headers]
"Authorization" = "Bearer github_pat_dummyMANUAL"' > "$D/srv.toml"
}
hublog() { cat "$D/hub.log" 2> /dev/null; }
# wait up to $1 seconds until the log of the hub has the text $2
logwait() {
  local end=$((SECONDS + $1))
  until has "$(hublog)" "$2"; do
    [ "$SECONDS" -lt "$end" ] && running "$HJ" || { has "$(hublog)" "$2"; return; }
    sleep 0.1
  done
}
# start a hub for the item $1; $2 and $3 as for conf. Sets HJ, U, ULS and UP
hubup() {
  local i; local -a w
  HJ= HRC= U= ULS= UP=
  tr_ folder && conf "$2" "$3" || { rec "$1" start not-run "stage=folder"; return 1; }
  HELD=1
  XDG_STATE_HOME="$D/state" TMPDIR="$D/t" "$B/mcp-repo-relay" hub --config "$D/srv.toml" --socket "$D/s/h.sock" > /dev/null 2> "$D/hub.log" < /dev/null &
  HJ=$!
  # right after the start the child is still a zsh
  for i in {1..50}; do ! tr_ kidnote mcp-repo-relay || break; running "$HJ" || break; sleep 0.1; done
  unheld
  logwait "$T_READY" 'msg="upstream process started"'
  w=($(hublog | /usr/bin/perl -ne 'if (/ msg="upstream process started" .* pid=(\d+) port=(\d+) /) { print "$1 $2\n"; exit }'))
  U=${w[1]} UP=${w[2]}
  [ -n "$U" ] && [ -n "$UP" ] && ULS=$(ps -p "$U" -o lstart=) && [ -n "$ULS" ] || { hubfail "$1" upstream; return 1; }
}
hubready() { logwait "$T_READY" 'msg="hub is ready"' || { hubfail "$1" ready; return 1; }; }
hubfail() { running "$HJ" || hubwait 1; rec "$1" start fail "stage=$2" "hub_exit=${HRC:-none}"; }
# wait up to $1 seconds for the end of the hub: HRC is its exit status, or 124
hubwait() { jobwait "$HJ" "$1" >> "$TRACE" 2>&1; HRC=$?; }
upgone() { [ -z "$U" ] || [ "$(ps -p "$U" -o lstart=)" != "$ULS" ]; }
# end the hub (it ends its upstream), see that both are gone, and remove the folder
hubdown() {
  [ -n "$D" ] || return 0
  hublog >> "$TRACE"
  if running "$HJ"; then tr_ kidsig TERM; hubwait "$T_HUB"; fi
  if running "$HJ" || ! upgone || ! tr_ rmtree "$D" "$DI" 'mrr-ou.??????'; then rec cleanup hub unresolved "folder=${D:t}"; fi
  D= HJ=
}
finish() { hubdown; other_end; }

# one MCP ping through the hub: the status goes to CODE, X-Relay-Error to XRE, and whether the answer has a result (which
# the other user never sends) to RESULT
post() {
  local o
  o=$(curl -q -s -o "$D/body" -D - --max-time 20 --unix-socket "$D/s/h.sock" -X POST -H 'Content-Type: application/json' -H 'Accept: application/json, text/event-stream' -d '{"jsonrpc":"2.0","id":1,"method":"ping"}' http://hub/mcp)
  CODE=$(print -r -- "$o" | /usr/bin/perl -ne 'print $1 if $. == 1 && m{^HTTP/1\.1 (\d{3}) }')
  XRE=$(print -r -- "$o" | /usr/bin/perl -ne 'print $1 if /^X-Relay-Error: ([a-z_]+)\r?$/i')
  RESULT=no; ! grep -q '"result"' "$D/body" 2> /dev/null || RESULT=yes
  rm -f -- "$D/body"
  print -r -- "post: ${CODE:-none} ${XRE:-none} $RESULT" >> "$TRACE"
}
good() { [ "$CODE$XRE$RESULT" = 200yes ]; }

# --- the items --------------------------------------------------------------

item42() {
  needother 42 || return
  # a new hub for each: it looks at the port again only for a new connection, so the bind comes before its first request
  if hubup 42 -close-after close && hubready 42; then once plain; once rp; beside any; fi
  hubdown
  if hubup 42 -close-after close && hubready 42; then beside v6only; fi
  hubdown
}
# the same address as the upstream's: it must be refused
once() {
  other "bind $1 $UP"
  case "$ANS" in
  "bind in-use") rec 42 "$1" pass "bind=in-use"; SEEN[$1]=in-use ;;
  "bind ok") rec 42 "$1" fail "bind=ok" "not_as_expected=refused" ;;
  *) rec 42 "$1" not-run "stage=bind" "bind=${ANS#bind }" ;;
  esac
}
# A wildcard: whether it is refused or not, the requests go to the upstream only
beside() {
  local i b ok=0
  other "serve $1 $UP"
  b=${ANS#serve }
  [[ "$b" == (ok|in-use) ]] || { rec 42 "$1" not-run "stage=bind" "bind=$b"; return; }
  for i in 1 2 3; do post; ! good || ok=$((ok + 1)); done
  if [ "$b" = ok ]; then counted && other close || { rec 42 "$1" not-run "stage=count" "bind=$b"; return; }; else N=(total 0 far 0); fi
  ck three-answers [ "$ok" = 3 ]; ck nothing-to-the-other-user [ "${N[total]}" = 0 ]; ck hub-goes-on running "$HJ"
  ck no-refusal hasnot "$(hublog)" "could not be verified"
  tr_ kidsig TERM; hubwait "$T_HUB"; ck hub-exit-0 [ "$HRC" = 0 ]; ck upstream-ended upgone
  ckrow 42 "$1" "bind=$b" "answers=$ok" "connections=${N[total]}" "far=${N[far]}" "hub_exit=$HRC" && SEEN[$1]=$b
}

# the error line of the hub about the listener: its reason and when, as two words
refusal() { hublog | /usr/bin/perl -ne 'print "$1 $2\n" if /^\S+ level=ERROR msg="the listener on the upstream\x27s port could not be verified; stopping the upstream" reason=([a-z_]+) .*\bwhen=([a-z_]+)/'; }

item43() {
  needother 43 || return
  ! hubup 43 -listen-after listen || steps43
  hubdown
}
steps43() {
  local r log
  # the upstream waits 30 s for the file, which is never made
  other "serve plain $UP"
  [ "$ANS" = "serve ok" ] || { rec 43 port-taken-first not-run "stage=bind" "bind=${ANS#serve }"; return; }
  hubwait "$T_HUB"
  counted && other close || { rec 43 port-taken-first not-run "stage=count"; return; }
  log=$(hublog)
  hasnot "$log" "the file to listen after did not appear" || { rec 43 port-taken-first not-run "stage=too-late"; return; }
  r=$(refusal)
  ck hub-exit-2 [ "$HRC" = 2 ]; ck never-ready hasnot "$log" 'msg="hub is ready"'; ck refused [ "$r" = "no_listener ready" ]
  ck told has "$log" "mcp-repo-relay: starting the upstream failed: upstream port could not be verified: the listener on 127.0.0.1:$UP is not the upstream's (no_listener)"
  ck only-the-ready-request [ "${N[total]} ${N[ready]}" = "1 1" ]; ck no-token [ "${N[auth]}" = 0 ]; ck upstream-ended upgone
  ckrow 43 port-taken-first "hub_exit=$HRC" "reason=${r%% *}" "connections=${N[total]}" "ready_requests=${N[ready]}" "with_token=${N[auth]}" && SEEN[start]=refused
}

item44() {
  needother 44 || return
  ! { hubup 44 -close-after close && hubready 44; } || steps44
  hubdown
}
steps44() {
  local r log
  post; good || { rec 44 port-taken-later fail "stage=first-request" "status=${CODE:-none}"; return; }
  tr_ mark "$D" "$DI" close && logwait 10 "hub-test-child: closed" || { rec 44 port-taken-later not-run "stage=close"; return; }
  other "serve plain $UP"
  [ "$ANS" = "serve ok" ] || { rec 44 port-taken-later not-run "stage=bind" "bind=${ANS#serve }"; return; }
  post
  hubwait "$T_HUB"
  counted && other close || { rec 44 port-taken-later not-run "stage=count"; return; }
  log=$(hublog) r=$(refusal)
  ck status-502 [ "$CODE" = 502 ]; ck not-verified [ "$XRE" = upstream_not_verified ]
  ck nothing-to-the-other-user [ "${N[total]}" = 0 ]
  ck hub-exit-3 [ "$HRC" = 3 ]; ck refused eval '[[ "$r" == (changed|no_listener)" before_dial" ]]'
  ck stopped has "$log" 'level=ERROR msg="the upstream was stopped because its port could not be verified"'
  ck told has "$log" "mcp-repo-relay: the upstream was stopped because its port could not be verified: the listener on 127.0.0.1:$UP is not the upstream's (${r%% *})"
  ck upstream-ended upgone; ck no-socket [ ! -e "$D/s/h.sock" ]
  ckrow 44 port-taken-later "status=${CODE:-none}" "relay_error=${XRE:-none}" "hub_exit=$HRC" "reason=${r%% *}" "connections=${N[total]}" "with_token=${N[auth]}" && SEEN[running]=refused
}

item37() {
  local k; local -a o
  for k in plain rp any v6only start running; do o+=("$k=${SEEN[$k]:-none}"); done
  if [ "${COUNT[fail]:-0}" -gt 0 ]; then rec 37 sum fail "${o[@]}"
  elif [ "${#SEEN}" -lt 6 ]; then rec 37 sum not-run "stage=needs-42-to-44" "${o[@]}"
  else rec 37 sum pass "${o[@]}"; fi
}
