# The items of run.zsh: #17 to #28, #32, #33 and #38 of docs/manual-test.md.
# Every container is made after ready (own.zsh) noted the try, is named by its
# complete id only, and is removed by gone. An item goes on after another one
# failed; they are independent of each other.

NAME=s2
ABOUT="For the orchestrator (an agent): what the design assumes of the real Docker (docs/manual-test.md, #17 to #28, #32, #33, #38)."
ITEMS=(
  "17 docker rm -f ends with 0 for a name that is not there, and right after docker stop"
  "18 a container goes on when the attached docker run CLI is killed"
  "19 the exit status of an attached docker run whose container got SIGKILL"
  "20 a published port, before anything listens in the container, ends a connection at once"
  "21 a server on the loopback of the container cannot be reached through the published port"
  "22 the exit status of docker run --pull never and docker image inspect without the image"
  "23 the form of docker port, before and after the container is there"
  "24 -e NAME passes the value; a name that is not set is not passed"
  "25 docker stop ends an attached docker run with the status of the container, and --rm removes it"
  "26 docker stop and docker rm -f while --rm removes the container"
  "27 docker port never answers 0 with another form, while a container starts"
  "28 docker port shows no IPv6 binding"
  "32 Docker holds the published host port, before and after the server listens"
  "33 when the host port is free again, compared with the end of docker run (a measurement)"
  "38 the real github-mcp-server as an exec upstream, in a container without a network"
)
HERE=${${(%):-%x}:A:h}
DEV=$ROOT/scripts/dev.sh
# seconds, and the number of tries of #33, #26 and #27
T_LISTEN=20 T_EXIT=20 T_CLOSE=20 T_KILL=60 TRIES=5
DELAYS=(2.4 2.6 2.8 2.9 3.0 3.2)
SERVER=

prepare() {
  dockerstart || return 1
  image "$GOLANG" || { say "stopped: the image $GOLANG is not here (nothing is pulled)"; return 1; }
  DOCKERV=$(docker version --format '{{.Server.Version}}' 2> /dev/null)
  tr_ boxnew s2
}

finish() {
  local b n; local -a open
  [ -z "$X" ] || { : > "$X/end"; for n in gms side iso; do tr_ gone x "$n"; done; }
  for b in x port s2; do
    tr_ boxend "$b" && continue
    open=(${(M)${(k)TRY}:#$b/*})
    box "$b" end 2> /dev/null
    rec cleanup "$b" unresolved "folder=${BX:t}" "open=${(j:,:)${(@)open#*/}}"
  done
}

# docker, only on the daemon of the start; 199 when it is another one, or cannot be asked. What stops or removes takes one
# complete id only (198 otherwise); the one exception is the name of #17, which was just seen to be unused
guarded() {
  case "$1" in rm | stop | kill) fullid "${@[-1]}" || { [ "$1" = rm ] && [ -n "$S2N" ] && [ "${@[-1]}" = "$S2N-none" ]; } || return 198 ;; esac
  samed 2>> "$TRACE" || return 199
  docker "$@"
}
# gone, with its messages in the trace; what stays open is told by finish
closed() { tr_ gone "$1" "$2"; }
# the state of the container $1, or none
state() {
  local s
  s=$(guarded ps -a --no-trunc --filter "id=$1" --format '{{.State}}' 2>> "$TRACE") || { echo unknown; return 1; }
  print -r -- "${s:-none}"
}
# wait up to $3 seconds for the state $2 of the container $1
stateis() {
  local end=$((SECONDS + $3))
  until [ "$(state "$1")" = "$2" ]; do [ "$SECONDS" -lt "$end" ] || return 1; sleep 0.2; done
}
# start the number $1 of the box s2, detached; the arguments follow; sets ID
detached() {
  local n=$1; shift
  ID=
  tr_ ready s2 "$n" || return 1
  docker run -d "${RUN[@]}" "$@" > /dev/null 2>> "$TRACE" || return 1
  ID=$(idof s2 "$n" 2>> "$TRACE")
}
# start the number $1 of the box s2, attached, in the background; sets CP and, when the container runs, ID
attached() {
  local n=$1; shift
  ID=; CP=
  tr_ ready s2 "$n" || return 1
  timed docker run --rm "${RUN[@]}" "$@" > "$S2/$n.out" 2>> "$TRACE" &
  CP=$!
  tr_ idwait s2 "$n" 60 && ID=$(idof s2 "$n") && stateis "$ID" running 30
}
# wait for the attached docker run of the number $1, and set E to how it ended: a word like exit-137. Not for $(...): only
# the shell that started it can wait for it
ended() { local l; E=; wait "$CP"; l=$(grep -E '^(exit|signal)=[0-9]+ end=' "$S2/$1.out") && E=${${l%% *}/=/-}; }
# kidnote, until the new process shows the name of its command
noted() { local i; for i in {1..30}; do tr_ kidnote "$1" && return 0; sleep 0.1; done; return 1; }

item17() {
  local a=none b=none out
  out=$(guarded ps -a --no-trunc --filter "name=$S2N-none" --format '{{.ID}}' 2>> "$TRACE") && [ -z "$out" ] || BAD+=(name-unused)
  if [ "${#BAD}" -eq 0 ]; then guarded rm -f "$S2N-none" >> "$TRACE" 2>&1; a=$?; fi
  ck rm-ends-with-0 [ "$a" = 0 ]
  ckrow 17 no-such-name "rm_exit=$a"
  if detached 17 "$GOLANG" sleep 300; then
    guarded stop -t 1 "$ID" >> "$TRACE" 2>&1; a=$?
    guarded rm -f "$ID" >> "$TRACE" 2>&1; b=$?
    ck stop-ends-with-0 [ "$a" = 0 ]; ck rm-ends-with-0 [ "$b" = 0 ]
    ckrow 17 after-stop "stop_exit=$a" "rm_exit=$b"
  else
    rec 17 after-stop fail "stage=start"
  fi
  closed s2 17
}

item18() {
  local c a=none b=none cli
  tr_ ready s2 18 || { rec 18 cli-killed fail "stage=guard"; return; }
  docker run --rm "${RUN[@]}" "$GOLANG" sleep 300 > /dev/null 2>&1 &
  cli=$!
  if noted docker && tr_ idwait s2 18 60 && ID=$(idof s2 18) && stateis "$ID" running 30 && tr_ kidsig KILL; then
    wait "$cli"; c=$?
    a=$(state "$ID"); sleep 3; b=$(state "$ID")
    ck cli-got-sigkill [ "$c" = 137 ]; ck still-running [ "$a" = running ]; ck running-after-3-s [ "$b" = running ]
    ckrow 18 cli-killed "cli_status=$c" "state=$a" "state_after_3_s=$b"
  else
    rec 18 cli-killed fail "stage=start-or-signal"
  fi
  closed s2 18
}

item19() {
  local how e
  for how in stop rm; do
    if attached "19$how" "$GOLANG" sleep 300; then
      if [ "$how" = stop ]; then guarded stop -t 1 "$ID" >> "$TRACE" 2>&1; else guarded rm -f "$ID" >> "$TRACE" 2>&1; fi
      ended "19$how"; e=$E
      ck exit-137 [ "$e" = exit-137 ]
      ckrow 19 "$how" "cli=$e"
    else
      rec 19 "$how" fail "stage=start"
    fi
    closed s2 "19$how"
  done
}

# --- the server with a published port ---

# build the server once; $1 = the item that needs it
needserver() {
  local rc
  [ "$SERVER" != yes ] || return 0
  if [ -z "$SERVER" ]; then
    SERVER=no
    if tr_ boxnew port && cp "$HERE/server.go.txt" "$WORK/server.go" && tr_ ready port build; then
      longrun docker run --rm "${RUN[@]}" -v "$WORK":/src -e GOPROXY=off -e GOTOOLCHAIN=local -e CGO_ENABLED=0 "$GOLANG" go build -o /src/server /src/server.go; rc=$?
      closed port build && [ "$rc" -eq 0 ] && [ -s "$WORK/server" ] && SERVER=yes
    fi
  fi
  [ "$SERVER" = yes ] || { rec "$1" server not-run "stage=build"; return 1; }
}
# start the server for the scene $2 of the item $1 (the arguments are -e NAME=value); sets P (the host port) and PP
serverup() {
  local item=$1 scene=$2; shift 2
  tr_ ready port port || { rec "$item" "$scene" not-run "stage=guard"; return 1; }
  portrun "$@" > "$WORK/run.out" 2>> "$TRACE" &
  PP=$!
  portwait > "$WORK/pw" 2>> "$TRACE" || { cat "$WORK/pw" >> "$TRACE"; rec "$item" "$scene" fail "stage=port"; serverdown; return 1; }
}
# 0 when its container is gone (and then docker run has ended, too)
serverdown() { closed port port || return 1; [ -z "$PP" ] || wait "$PP"; PP=; return 0; }
probe() { tool probe "$P" "${1:-5}"; }
# wait up to $1 seconds for an answer of the server
serverok() {
  local end=$((SECONDS + $1))
  until [ "$(probe 2)" = answered ]; do [ "$SECONDS" -lt "$end" ] || return 1; sleep 0.1; done
}
# in-use, free or other: the result of bind_once with the mode $2 in the file $1
bindclass() {
  case "$(grep -F "bind ($2): " "$1")" in
  *": ok (the port was free)") echo free ;;
  *": Address already in use") echo in-use ;;
  *) echo other ;;
  esac
}
closes() { case "$1" in eof | reset | refused) ;; *) return 1 ;; esac; }

item20() {
  local c a b
  needserver 20 || return
  serverup 20 before-listen -e LISTEN_AFTER="$T_LISTEN" || return
  a=$(now); c=$(probe 5); b=$(now)
  ck closed-at-once closes "$c"
  ck answers-later serverok $((T_LISTEN + 30))
  ckrow 20 before-listen "probe=$c" "seconds=$(secs "$a" "$b")"
  serverdown
}

item21() {
  local host in out end
  needserver 21 || return
  for host in 127.0.0.1 0.0.0.0; do
    serverup 21 "listen-$host" -e LISTEN_HOST="$host" || return
    in=no end=$((SECONDS + 15))
    until [ "$(guarded exec "$(portid port)" curl -s --max-time 5 http://127.0.0.1:8080/ 2>> "$TRACE")" = ok ]; do [ "$SECONDS" -lt "$end" ] || break; sleep 0.2; done
    [ "$SECONDS" -ge "$end" ] || in=yes
    out=$(probe 5)
    ck listens-inside [ "$in" = yes ]
    # 0.0.0.0 is the control: the same probe does get an answer there
    if [ "$host" = 127.0.0.1 ]; then ck not-reached not [ "$out" = answered ]; else ck reached [ "$out" = answered ]; fi
    ckrow 21 "listen-$host" "inside=$in" "probe=$out"
    serverdown || return
  done
}

item22() {
  local form img a b left rand
  for form in name digest; do
    rand=$(/usr/bin/openssl rand -hex 32)
    img="mrr-no-such-image-${rand[1,12]}:none"
    [ "$form" = name ] || img="mrr-no-such-image.invalid/none@sha256:$rand"
    guarded image inspect "$img" >> "$TRACE" 2>&1; a=$?
    tr_ ready s2 "22$form" || { rec 22 "$form" fail "stage=guard"; continue; }
    docker run --rm "${RUN[@]}" "$img" >> "$TRACE" 2>&1; b=$?
    left=$(guarded ps -a --no-trunc --filter "name=$S2N-22$form" --format '{{.ID}}' 2>> "$TRACE") || left=unknown
    ck inspect-ends-with-1 [ "$a" = 1 ]; ck run-ends-with-125 [ "$b" = 125 ]; ck no-container [ -z "$left" ]
    # Without the image there is nothing to make a container from: the one case in which a run without an id is closed
    # by its exit status, the inspect and the empty answer for its (new, random) name together.
    if [ "$a" = 1 ] && [ "$b" = 125 ] && [ -z "$left" ] && [ ! -e "$S2/22$form.cid" ]; then unset "TRY[s2/22$form]"; else closed s2 "22$form"; fi
    ckrow 22 "$form" "inspect_exit=$a" "run_exit=$b"
  done
}

# the form of the output of docker port in $1
portform() {
  if [ -z "$1" ]; then echo empty
  elif [[ "$1" =~ '^127\.0\.0\.1:[1-9][0-9]{0,4}$' ]] && [ "${1##*:}" -le 65535 ]; then echo loopback
  else echo other; fi
}

item23() {
  local a b out
  guarded port "$S2N-none" 8080/tcp >> "$TRACE" 2>&1; a=$?
  ck no-container-ends-with-1 [ "$a" = 1 ]
  ckrow 23 no-container "exit=$a"
  if detached 23 -p 127.0.0.1::8080 "$GOLANG" sleep 300; then
    out=$(guarded port "$ID" 8080/tcp 2>> "$TRACE"); b=$?
    ck ends-with-0 [ "$b" = 0 ]; ck one-loopback-line [ "$(portform "$out")" = loopback ]
    ckrow 23 running "exit=$b" "form=$(portform "$out")" "lines=$(lines "$out")"
  else
    rec 23 running fail "stage=start"
  fi
  closed s2 23
}

item24() {
  local out rc
  tr_ ready s2 24set || { rec 24 set fail "stage=guard"; return; }
  out=$(MRR_FOO=x docker run --rm "${RUN[@]}" -e MRR_FOO "$GOLANG" sh -c 'echo "value:$MRR_FOO"' 2>> "$TRACE"); rc=$?
  ck ends-with-0 [ "$rc" = 0 ]; ck value-passed [ "$out" = value:x ]
  ckrow 24 set "exit=$rc"
  closed s2 24set
  unset MRR_FOO
  tr_ ready s2 24unset || { rec 24 unset fail "stage=guard"; return; }
  out=$(docker run --rm "${RUN[@]}" -e MRR_FOO "$GOLANG" sh -c 'echo "value:${MRR_FOO+set}"' 2>> "$TRACE"); rc=$?
  ck ends-with-0 [ "$rc" = 0 ]; ck not-passed [ "$out" = value: ]
  ckrow 24 unset "exit=$rc"
  closed s2 24unset
}

item25() {
  local how want e st end up
  for how in ignores-term handles-term; do
    if [ "$how" = ignores-term ]; then
      want=exit-137
      attached "25$how" "$GOLANG" sleep 300; up=$?
    else
      want=exit-7
      attached "25$how" "$GOLANG" sh -c 'trap "exit 7" TERM; echo up; sleep 300 & wait'; up=$?
      end=$((SECONDS + 10))
      until grep -qx up "$S2/25$how.out" 2> /dev/null; do [ "$SECONDS" -lt "$end" ] || { up=1; break; }; sleep 0.1; done
    fi
    if [ "$up" -eq 0 ]; then
      if [ "$how" = ignores-term ]; then guarded stop -t 1 "$ID" >> "$TRACE" 2>&1; else guarded stop -t 10 "$ID" >> "$TRACE" 2>&1; fi
      ck stop-ends-with-0 [ "$?" = 0 ]
      ended "25$how"; e=$E; st=$(state "$ID")
      ck status-of-the-container [ "$e" = "$want" ]; ck removed [ "$st" = none ]
      ckrow 25 "$how" "cli=$e" "state_after=$st"
    else
      rec 25 "$how" fail "stage=start"
    fi
    closed s2 "25$how"
  done
}

# the reason in the message of docker rm -f, as a word
rmreason() {
  case "$1" in
  '') echo none ;;
  *"already in progress"*) echo in-progress ;;
  *"No such container"*) echo no-such-container ;;
  *) echo other ;;
  esac
}

item26() {
  local d shape n t0 s r tries err first why
  for shape in stop-and-rm rm-only; do
    for d in "${DELAYS[@]}"; do
      n="26$shape$d"; s=none tries=0
      if ! detached "$n" --rm "$GOLANG" sleep 3; then
        rec 26 "$shape-at-$d" fail "stage=start"
        closed s2 "$n"
        continue
      fi
      t0=$(now)
      sleep $((d - 0.2))
      if [ "$shape" = stop-and-rm ]; then guarded stop -t 1 "$ID" >> "$TRACE" 2>&1; s=$?; fi
      # as the hub does: up to three docker rm -f, half a second apart; 0 means that no container is left
      while :; do
        err=$(guarded rm -f "$ID" 2>&1 > /dev/null); r=$?; tries=$((tries + 1))
        [ "$tries" -ne 1 ] || { first=$r why=$(rmreason "$err"); }
        [ "$r" -ne 0 ] && [ "$tries" -lt 3 ] || break
        sleep 0.5
      done
      ck rm-ends-with-0 [ "$r" = 0 ]
      ckrow 26 "$shape-at-$d" "stop_exit=$s" "first_rm_exit=$first" "first_rm_message=$why" "rm_tries=$tries" "seconds=$(secs "$t0" "$(now)")"
      closed s2 "$n"
    done
  done
}

item27() {
  local i n out rc f end none ok odd cli
  for i in {1..$TRIES}; do
    n=27try$i none=0 ok=0 odd=0
    tr_ ready s2 "$n" || { rec 27 "try-$i" fail "stage=guard"; continue; }
    docker run --rm "${RUN[@]}" -p 127.0.0.1::8080 "$GOLANG" sleep 300 > /dev/null 2>> "$TRACE" &
    cli=$! end=$((SECONDS + 60))
    # by the name, as the hub asks (there is no id yet); it only reads
    while [ "$ok" -lt 20 ] && [ "$SECONDS" -lt "$end" ]; do
      out=$(docker port "$S2N-$n" 8080/tcp 2> /dev/null); rc=$?
      f=$(portform "$out")
      if [ "$rc" -eq 1 ]; then none=$((none + 1)); elif [ "$rc" -eq 0 ] && [ "$f" = loopback ]; then ok=$((ok + 1)); else odd=$((odd + 1)); fi
    done
    ck port-came [ "$ok" -ge 20 ]; ck no-other-answer [ "$odd" -eq 0 ]
    ckrow 27 "try-$i" "exit_1=$none" "one_loopback_line=$ok" "other=$odd"
    closed s2 "$n" && wait "$cli"
  done
}

item28() {
  local out
  if detached 28 -p 127.0.0.1::8080 "$GOLANG" sleep 300; then
    out=$(guarded port "$ID" 8080/tcp 2>> "$TRACE")
    ck one-loopback-line [ "$(portform "$out")" = loopback ]; ck no-ipv6 hasnot "$out" '['
    ckrow 28 bindings "lines=$(lines "$out")" "ipv6_lines=$(lines "$out" '*\[*')"
  else
    rec 28 bindings fail "stage=start"
  fi
  closed s2 28
}

# --- the host port (#32, #33) ---

item32() {
  local early b1 b2 a1 a2 rc p2 why
  needserver 32 || return
  if serverup 32 port-held -e LISTEN_AFTER="$T_LISTEN"; then
    early=$(probe 2)
    b1=$(bindclass "$WORK/pw" '') b2=$(bindclass "$WORK/pw" rp)
    ck not-listening-yet not [ "$early" = answered ]
    ck answers-later serverok $((T_LISTEN + 30))
    { bind_once "$P"; bind_once "$P" rp; } > "$WORK/pw2"
    a1=$(bindclass "$WORK/pw2" '') a2=$(bindclass "$WORK/pw2" rp)
    ck before [ "$b1" = in-use ]; ck before-reuseport [ "$b2" = in-use ]; ck after [ "$a1" = in-use ]; ck after-reuseport [ "$a2" = in-use ]
    ckrow 32 port-held "docker_port=one-loopback-line" "bind_before=$b1" "bind_before_reuseport=$b2" "bind_after=$a1" "bind_after_reuseport=$a2"
    portowner
    serverdown
  fi
  # the other way round: a port that is held already is published
  /usr/bin/perl "$OWN/tools.pl" hold > "$WORK/hold" 2>> "$TRACE" &
  local holder=$!
  noted perl
  for rc in {1..50}; do p2=$(/usr/bin/perl -ne 'print $1 if /^holding 127\.0\.0\.1:(\d+)$/' "$WORK/hold"); [ -z "$p2" ] || break; sleep 0.1; done
  if [ -n "$p2" ] && tr_ ready port port2; then
    docker run --rm "${RUN[@]}" -p "127.0.0.1:$p2:8080" "$GOLANG" true > /dev/null 2> "$WORK/run2.err"; rc=$?
    why=other
    ! grep -qiE 'address already in use|port is already allocated|ports are not available' "$WORK/run2.err" || why=port-in-use
    cat "$WORK/run2.err" >> "$TRACE"
    ck refused [ "$rc" -ne 0 ]
    ckrow 32 publish-a-held-port "run_exit=$rc" "message=$why"
    closed port port2
  else
    rec 32 publish-a-held-port not-run "stage=hold-or-guard"
  fi
  tr_ kidsig TERM && wait "$holder"
}

# who listens on the host port P: the command, the kind of user, and whether it is in the process group of docker run
portowner() {
  local out pid cmd uid who=other g p c cg=
  out=$(/usr/sbin/lsof +c 0 -nP -iTCP:"$P" -sTCP:LISTEN -Fpcu 2> /dev/null)
  pid=$(matching "$out" 'p*') cmd=$(matching "$out" 'c*') uid=$(matching "$out" 'u*')
  pid=${${pid%%$'\n'*}#p} cmd=${${cmd%%$'\n'*}#c} uid=${${uid%%$'\n'*}#u}
  # a sandbox may hide the sockets of other programs: told, and not a failure
  [ -n "$pid" ] || { rec 32 port-owner pass "seen=no"; return; }
  [ "$uid" != "$UID" ] || who=self
  [ "$uid" != 0 ] || who=root
  g=$(ps -o pgid= -p "$pid" | tr -d ' ')
  for p in $(pgrep -f -- "--name mrr-port-$PN "); do
    c=$(ps -o comm= -p "$p")
    [ "${c:t}" != docker ] || cg=$(ps -o pgid= -p "$p" | tr -d ' ')
  done
  c=unknown
  [ -z "$g" ] || [ -z "$cg" ] || { c=no; [ "$g" != "$cg" ] || c=yes; }
  rec 32 port-owner pass "seen=yes" "command=$cmd" "user=$who" "same_group_as_docker_run=$c"
}

item33() {
  local s i
  needserver 33 || return
  for s in a-kill b-ends-by-itself c-stop d-only-the-listener-closes; do
    for i in {1..$TRIES}; do try33 "$s" "$i" || { rec 33 the-rest not-run "stage=cleanup" "after=$s-$i"; return; }; done
  done
}
# One try of #33. The difference is from the end of docker run (a, b, c) or from the time of the kill (d) to the first
# bind that succeeded. "pass" means that both times were read; the number is an observation: the end is seen a little
# late (perl sees it after docker run ended), and a window shorter than the 1 ms of the poll can be missed.
try33() {
  local s=$1 i=$2 poller t0 bound ref ms window curl= id; local -a env obs
  case "$s" in b-*) env=(-e EXIT_AFTER="$T_EXIT") ;; d-*) env=(-e CLOSE_AFTER="$T_CLOSE") ;; esac
  serverup 33 "$s-$i" "${env[@]}" || { [ -z "${TRY[port/port]}" ]; return; }
  t0=$SECONDS
  if ! serverok 30; then rec 33 "$s-$i" fail "stage=answer"; serverdown; return; fi
  tool bind-poll "$P" > "$WORK/poll" 2>> "$TRACE" &
  poller=$!
  until grep -q '^poll-start=' "$WORK/poll"; do sleep 0.05; done
  : > "$WORK/sent"
  id=$(portid port 2>> "$TRACE")
  case "$s" in
  a-*) sleep 1; fullid "$id" && samed 2>> "$TRACE" && stamped docker kill "$id" > "$WORK/sent" 2>> "$TRACE" ;;
  c-*) sleep 1; fullid "$id" && samed 2>> "$TRACE" && stamped docker stop -t 1 "$id" > "$WORK/sent" 2>> "$TRACE" ;;
  d-*)
    while [ "$SECONDS" -lt $((t0 + T_CLOSE + 5)) ]; do sleep 0.5; done
    curl=$(probe 5)
    while [ "$SECONDS" -lt $((t0 + T_KILL)) ]; do sleep 0.5; done
    fullid "$id" && samed 2>> "$TRACE" && stamped docker kill "$id" > "$WORK/sent" 2>> "$TRACE" ;;
  esac
  wait "$PP"; PP=; wait "$poller"
  bound=$(/usr/bin/perl -ne 'print $1 if /^bound=([\d.]+)$/' "$WORK/poll")
  case "$s" in
  d-*) ref=$(/usr/bin/perl -ne 'print $1 if /^sent=([\d.]+)$/' "$WORK/sent"); obs=("probe_after_close=$curl"); ck listener-closed not [ "$curl" = answered ] ;;
  *) ref=$(/usr/bin/perl -ne 'print $1 if /^(?:exit|signal)=\d+ end=([\d.]+)$/' "$WORK/run.out") ;;
  esac
  ck port-became-free [ -n "$bound" ]; ck reference-time [ -n "$ref" ]
  if [ -n "$bound" ] && [ -n "$ref" ]; then
    ms=$(printf '%.1f' $(((bound - ref) * 1000.0))) window=not-caught
    (( bound >= ref )) || window=caught
    obs+=("free_minus_end_ms=$ms" "window=$window")
  fi
  ckrow 33 "$s-$i" "${obs[@]}"
  serverdown
}

# --- the real image, as an exec upstream, without a network (#38) ---

item38() {
  local gms info arch tools i out side logs raw rc egress=no; local -a w r6
  gms=$(presetimage) && tools=$(presettools) && [ -n "$gms" ] && [ -n "$tools" ] || { rec 38 image not-run "stage=preset"; return; }
  image "$gms" || { rec 38 image not-run "stage=image-not-here"; return; }
  image mcp-repo-relay-dev || { rec 38 image not-run "stage=dev-image-not-here"; return; }
  info=$(docker image inspect --format '{{json .Config.Entrypoint}} {{json .Config.User}} {{.Os}} {{.Architecture}}' "$gms" 2>> "$TRACE")
  w=(${=info}); arch=${w[4]}
  ck entrypoint [ "${w[1]}" = '["/server/github-mcp-server"]' ]; ck linux [ "${w[3]}" = linux ]
  i=set; [ "${w[2]}" != '""' ] || i=not-set
  ckrow 38 image "os=${w[3]}" "arch=$arch" "user=$i" || return

  tr_ boxnew x && mkdir "$X/conf" || { rec 38 build not-run "stage=folder"; return; }
  longrun "$DEV" env GOOS=linux GOARCH="$arch" go build -o "${X#$ROOT/}/relay" ./cmd/mcp-repo-relay
  [ -s "$X/relay" ] || { rec 38 build fail "stage=relay"; return; }
  print -r -- '[upstream]
kind = "exec"
command = "/server/github-mcp-server"
args = ["http", "--listen-host", "127.0.0.1", "--port", "${port}"]
ready_path = "/.well-known/oauth-protected-resource"

[secrets]
GITHUB_TOKEN = "env:E2E_DUMMY_TOKEN"

[inject.headers]
"Authorization" = "Bearer ${secrets.GITHUB_TOKEN}"
"X-MCP-Tools" = "'"$tools"'"' > "$X/conf/github.toml" && chmod 600 "$X/conf/github.toml" || { rec 38 build fail "stage=definition"; return; }

  # the container without a network, and the proof that nothing gets out of it: only then the real image is started
  if ! { tr_ ready x iso && docker run -d "${RUN[@]}" --network none "$GOLANG" sleep 3600 > /dev/null 2>> "$TRACE" && i=$(xid iso 2>> "$TRACE") && [ "$(docker inspect --format '{{.State.Running}} {{.HostConfig.NetworkMode}}' "$i" 2>> "$TRACE")" = "true none" ]; }; then
    rec 38 isolation fail "stage=container"
    end38; return
  fi
  tr_ ready x side && side=$(docker run --rm "${RUN[@]}" --network "container:$i" "$GOLANG" sh -c 'echo route; cat /proc/net/route; echo if_inet6; cat /proc/net/if_inet6; curl --max-time 4 -sS -o /dev/null http://192.0.2.1/ 2> /dev/null; echo "curl exit=$?"' 2>> "$TRACE")
  isolated "$side"
  ckrow 38 isolation "curl_exit=${${side##*curl exit=}:-none}" || { end38; return; }

  if ! tr_ ready x gms; then rec 38 tools fail "stage=guard"; end38; return; fi
  {
    print -rl -- '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"manual","version":"0"}}}' '{"jsonrpc":"2.0","method":"notifications/initialized"}' '{"jsonrpc":"2.0","id":2,"method":"tools/list"}'
    n=0; while [ ! -e "$X/end" ] && [ "$n" -lt 1800 ]; do sleep 0.1; n=$((n + 1)); done
  } | E2E_DUMMY_TOKEN=github_pat_dummyS2 docker run --rm -i "${RUN[@]}" --network "container:$i" --tmpfs /tmp --entrypoint /relay -v "$X/relay":/relay:ro -v "$X/conf":/repo/.config/mcp-repo-relay:ro -e HOME=/tmp -e XDG_STATE_HOME=/tmp/state -e E2E_DUMMY_TOKEN "$gms" github --root /repo > "$X/out.jsonl" 2> "$X/err" &
  GP=$!
  local end=$((SECONDS + 150))
  until tool toolnames "$X/out.jsonl" > "$X/got" 2> /dev/null || [ "$SECONDS" -ge "$end" ] || ! kill -0 "$GP" 2> /dev/null; do sleep 0.3; done
  if out=$(xid gms 2>> "$TRACE"); then
    logs=$(guarded exec -e XDG_STATE_HOME=/tmp/state "$out" /relay logs github --root /repo 2>> "$TRACE")
    raw=$(guarded exec -e XDG_STATE_HOME=/tmp/state "$out" /relay logs github --root /repo --raw 2>> "$TRACE")
  fi
  : > "$X/end"
  wait "$GP"; rc=$?
  print -r -- "$tools" | tr , '\n' | sort > "$X/want"
  ck relay-ends-with-0 [ "$rc" = 0 ]
  ck starts-the-hub grep -q 'starting the hub for "github"' "$X/err"
  ck initialize [ "$(tool initialized "$X/out.jsonl")" = ok ]
  ck same-tools cmp -s "$X/want" "$X/got"
  ckrow 38 tools "relay_exit=$rc" "tools=$(grep -c . "$X/got")" "wanted=$(grep -c . "$X/want")"
  ck hub-is-ready has "$logs" 'msg="hub is ready"'
  ck owner-verified hasnot "$logs$raw" upstream_not_verified
  ck owner-check-works hasnot "$logs$raw" "the owner check of the upstream's port does not work on this system"
  # whether the server tried to reach the network without being asked: an observation
  ! print -r -- "$raw" | grep -qE 'dial (tcp|udp)|failed to fetch|no such host|network is unreachable|connect: ' || egress=yes
  ckrow 38 hub-log "tried_the_network=$egress"
  end38
}
end38() { local n; for n in gms side iso; do closed x "$n"; done; }
# conditions on the output of the side container: no route, no IPv6 address but that of lo, and a connection that fails at once
isolated() {
  local -a l route inet6 other
  l=(${(f)1})
  route=(${l[$((${l[(Ie)route]} + 1)),$((${l[(Ie)if_inet6]} - 1))]})
  inet6=(${l[$((${l[(Ie)if_inet6]} + 1)),$((${#l} - 1))]})
  ck sections [ "${l[(Ie)route]}" -gt 0 -a "${l[(Ie)if_inet6]}" -gt 0 ]
  ck no-route [ "${#route}" -eq 1 -a "${route[1]%%[[:space:]]*}" = Iface ]
  other=(${inet6:#*[[:space:]]lo})
  ck only-lo-inet6 [ "${#other}" -eq 0 ]
  ck curl-exit-7 [ "${l[-1]}" = "curl exit=7" ]
}
