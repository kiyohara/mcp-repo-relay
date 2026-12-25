# The items of run.zsh: #17 to #28, #32, #33 and #38 of docs/dev/manual-test/.
# Every container is made after ready (own.zsh) noted the try, is named by its
# complete id only, and is removed by gone. An item goes on after another one
# failed; they are independent of each other.

NAME=s2
ABOUT="For the orchestrator (an agent): what the design assumes of the real Docker (docs/dev/manual-test/, #17 to #28, #32, #33, #38)."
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
# seconds that "at once" may take in #20 (perl starts within it), and that the poller of #33 may take to start
T_ATONCE=2 T_POLLER=10

# the arguments are the numbers of the items that will run
prepare() {
  local -a img; img=("$GOLANG")
  dockerstart || return 1
  (( ! ${argv[(Ie)38]} )) || img+=("$(presetimage)" "$DEVIMAGE")
  needimages "${img[@]}" || return 1
  tr_ boxnew s2
}

finish() {
  local b n; local -a open
  # the relay in the container ends when it sees this file; only in the folder made here
  if [ -n "$X" ]; then tr_ mark "$X" "$XI" end; for n in gms side iso; do tr_ gone x "$n"; done; fi
  for b in x port s2; do
    tr_ boxend "$b" && continue
    open=(${(M)${(k)TRY}:#$b/*})
    box "$b" end 2> /dev/null
    rec cleanup "$b" unresolved "folder=${BX:t}" "open=${(j:,:)${(@)open#*/}}"
  done
}

# docker, only on the daemon of the start; 199 when it is another one, or cannot be asked. What stops or removes takes
# exactly these forms (198 otherwise), with one complete id; the one exception is the name of #17, which was just seen to
# be unused
guardform() {
  case "$1" in
  rm) [ "$#" -eq 3 ] && [ "$2" = -f ] && { fullid "$3" || { [ -n "$S2N" ] && [ "$3" = "$S2N-none" ]; }; } ;;
  stop) [ "$#" -eq 4 ] && [ "$2" = -t ] && [[ "$3" =~ '^[0-9]{1,2}$' ]] && fullid "$4" ;;
  kill) [ "$#" -eq 2 ] && fullid "$2" ;;
  ps | port | exec | inspect) true ;;
  image) [ "$2" = inspect ] ;;
  *) false ;;
  esac
}
guarded() {
  guardform "$@" || return 198
  samed 2>> "$TRACE" || return 199
  "${DK[@]}" "$@"
}
# the same for stop and kill, with the time right before docker started in the file sent (#33)
guardedstamp() {
  guardform "$@" || return 198
  samed 2>> "$TRACE" || return 199
  stamped "${DK[@]}" "$@" > "$WORK/sent" 2>> "$TRACE"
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
  "${DK[@]}" run -d "${RUN[@]}" "$@" > /dev/null 2>> "$TRACE" || return 1
  ID=$(idof s2 "$n" 2>> "$TRACE")
}
# start the number $1 of the box s2, attached, in the background; sets CP and, when the container runs, ID
attached() {
  local n=$1; shift
  ID=; CP=
  tr_ ready s2 "$n" || return 1
  timed "${DK[@]}" run --rm "${RUN[@]}" "$@" > "$S2/$n.out" 2>> "$TRACE" &
  CP=$!; child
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
  "${DK[@]}" run --rm "${RUN[@]}" "$GOLANG" sleep 300 > /dev/null 2>&1 &
  cli=$!; child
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
      longrun "${DK[@]}" run --rm "${RUN[@]}" -v "$WORK":/src -e GOPROXY=off -e GOTOOLCHAIN=local -e CGO_ENABLED=0 "$GOLANG" go build -o /src/server /src/server.go; rc=$?
      closed port build && [ "$rc" -eq 0 ] && [ -s "$WORK/server" ] && SERVER=yes
    fi
  fi
  [ "$SERVER" = yes ] || { rec "$1" server not-run "stage=build"; return 1; }
}
# start the server for the scene $2 of the item $1 (the arguments are -e NAME=value); sets P (the host port) and PP
serverup() {
  local item=$1 scene=$2; shift 2
  tr_ ready port port || { rec "$item" "$scene" not-run "stage=guard"; return 1; }
  # the server listens at PT + LISTEN_AFTER or later
  PT=$(now)
  portrun "$@" > "$WORK/run.out" 2>> "$TRACE" &
  PP=$!; child
  portwait > "$WORK/pw" 2>> "$TRACE" || { cat "$WORK/pw" >> "$TRACE"; rec "$item" "$scene" not-run "stage=port"; serverdown; return 1; }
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
# the probe did observe something: the other words (error, or none) say only that the probe itself failed
observed() { closes "$1" || [ "$1" = answered ] || [ "$1" = timeout ]; }
# the probe shows whether something listens: a timeout does not show that nothing does
settled() { closes "$1" || [ "$1" = answered ]; }
# every argument is a time as tools.pl prints it
istime() { local x; for x in "$@"; do [[ "$x" =~ '^[0-9]+[.][0-9]+$' ]] || return 1; done; }

item20() {
  local c a b
  needserver 20 || return
  serverup 20 before-listen -e LISTEN_AFTER="$T_LISTEN" || return
  a=$(now); c=$(probe 5); b=$(now)
  if ! observed "$c"; then
    rec 20 before-listen not-run "stage=probe" "probe=$c"
  elif ! istime "$PT" "$a" "$b"; then
    rec 20 before-listen not-run "stage=times" "probe=$c"
  elif (( b >= PT + T_LISTEN )); then
    rec 20 before-listen not-run "stage=too-late-to-be-before-listen" "probe=$c"
  else
    ck closed closes "$c"; ck at-once eval '(( b - a < T_ATONCE ))'
    ck answers-later serverok $((T_LISTEN + 30))
    ckrow 20 before-listen "probe=$c" "seconds=$(secs "$a" "$b")"
  fi
  serverdown
}

item21() {
  local host in out end
  needserver 21 || return
  for host in 127.0.0.1 0.0.0.0; do
    serverup 21 "listen-$host" -e LISTEN_HOST="$host" || return
    in=no end=$((SECONDS + 15))
    while [ "$SECONDS" -lt "$end" ]; do
      # the answer counts only when curl, and docker exec, ended with 0
      if out=$(guarded exec "$(portid port)" curl -s --max-time 5 http://127.0.0.1:8080/ 2>> "$TRACE") && [ "$out" = ok ]; then in=yes; break; fi
      sleep 0.2
    done
    out=$(probe 5)
    if [ "$in" = no ]; then
      rec 21 "listen-$host" not-run "stage=not-seen-listening-inside" "probe=$out"
    elif ! settled "$out"; then
      rec 21 "listen-$host" not-run "stage=probe" "probe=$out"
    else
      # 0.0.0.0 is the control: the same probe does get an answer there
      if [ "$host" = 127.0.0.1 ]; then ck not-reached [ "$out" != answered ]; else ck reached [ "$out" = answered ]; fi
      ckrow 21 "listen-$host" "inside=$in" "probe=$out"
    fi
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
    "${DK[@]}" run --rm "${RUN[@]}" "$img" >> "$TRACE" 2>&1; b=$?
    left=$(guarded ps -a --no-trunc --filter "name=$S2N-22$form" --format '{{.ID}}' 2>> "$TRACE") || left=unknown
    ck inspect-ends-with-1 [ "$a" = 1 ]; ck run-ends-with-125 [ "$b" = 125 ]; ck no-container [ -z "$left" ]
    # Without the image there is nothing to make a container from: the one case in which a run without an id is closed
    # by its exit status, the inspect and the empty answer for its (new, random) name together.
    if [ "$a" = 1 ] && [ "$b" = 125 ] && [ -z "$left" ] && [ ! -e "$S2/22$form.cid" ]; then unset "TRY[s2/22$form]"; else closed s2 "22$form"; fi
    ckrow 22 "$form" "inspect_exit=$a" "run_exit=$b"
  done
}

# docker port of the container $1, into a file, so that every byte of it counts; sets PRC (the exit status) and PF (the
# words of tools.pl portform: the form, the port, the number of lines, and of those with a "[")
portout() {
  PF=()
  samed 2>> "$TRACE" || { PRC=199; return 1; }
  portraw "$1"
}
portraw() {
  "${DK[@]}" port "$1" 8080/tcp > "$S2/port.out" 2>> "$TRACE"; PRC=$?
  PF=($(tool portform "$S2/port.out"))
}

item23() {
  local a
  guarded port "$S2N-none" 8080/tcp >> "$TRACE" 2>&1; a=$?
  ck no-container-ends-with-1 [ "$a" = 1 ]
  ckrow 23 no-container "exit=$a"
  if detached 23 -p 127.0.0.1::8080 "$GOLANG" sleep 300; then
    portout "$ID"
    ck ends-with-0 [ "$PRC" = 0 ]; ck one-loopback-line [ "${PF[1]}" = loopback ]
    ckrow 23 running "exit=$PRC" "form=${PF[1]}" "lines=${PF[3]}"
  else
    rec 23 running fail "stage=start"
  fi
  closed s2 23
}

item24() {
  local out rc
  tr_ ready s2 24set || { rec 24 set fail "stage=guard"; return; }
  out=$(MRR_FOO=x "${DK[@]}" run --rm "${RUN[@]}" -e MRR_FOO "$GOLANG" sh -c 'echo "value:$MRR_FOO"' 2>> "$TRACE"); rc=$?
  ck ends-with-0 [ "$rc" = 0 ]; ck value-passed [ "$out" = value:x ]
  ckrow 24 set "exit=$rc"
  closed s2 24set
  unset MRR_FOO
  tr_ ready s2 24unset || { rec 24 unset fail "stage=guard"; return; }
  out=$("${DK[@]}" run --rm "${RUN[@]}" -e MRR_FOO "$GOLANG" sh -c 'echo "value:${MRR_FOO+set}"' 2>> "$TRACE"); rc=$?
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
  local i n end none ok odd cli
  for i in {1..$TRIES}; do
    n=27try$i none=0 ok=0 odd=0
    tr_ ready s2 "$n" || { rec 27 "try-$i" fail "stage=guard"; continue; }
    "${DK[@]}" run --rm "${RUN[@]}" -p 127.0.0.1::8080 "$GOLANG" sleep 300 > /dev/null 2>> "$TRACE" &
    cli=$! end=$((SECONDS + 60)); child
    # by the name, as the hub asks (there is no id yet); it only reads
    while [ "$ok" -lt 20 ] && [ "$SECONDS" -lt "$end" ]; do
      portraw "$S2N-$n"
      if [ "$PRC" -eq 1 ]; then none=$((none + 1)); elif [ "$PRC" -eq 0 ] && [ "${PF[1]}" = loopback ]; then ok=$((ok + 1)); else odd=$((odd + 1)); fi
    done
    ck port-came [ "$ok" -ge 20 ]; ck no-other-answer [ "$odd" -eq 0 ]
    ckrow 27 "try-$i" "exit_1=$none" "one_loopback_line=$ok" "other=$odd"
    closed s2 "$n" && wait "$cli"
  done
}

item28() {
  if detached 28 -p 127.0.0.1::8080 "$GOLANG" sleep 300; then
    portout "$ID"
    ck ends-with-0 [ "$PRC" = 0 ]; ck one-loopback-line [ "${PF[1]}" = loopback ]; ck no-ipv6 [ "${PF[4]}" = 0 ]
    ckrow 28 bindings "exit=$PRC" "lines=${PF[3]}" "ipv6_lines=${PF[4]}"
  else
    rec 28 bindings fail "stage=start"
  fi
  closed s2 28
}

# --- the host port (#32, #33) ---

item32() {
  local early b1 b2 a1 a2 rc p2 why holder; local -a obs OWNER
  needserver 32 || return
  if serverup 32 port-held -e LISTEN_AFTER="$T_LISTEN"; then
    early=$(probe 2)
    b1=$(bindclass "$WORK/pw" '') b2=$(bindclass "$WORK/pw" rp)
    ck not-listening-yet [ "$early" != answered ]
    ck answers-later serverok $((T_LISTEN + 30))
    { bind_once "$P"; bind_once "$P" rp; } > "$WORK/pw2" 2>> "$TRACE"
    a1=$(bindclass "$WORK/pw2" '') a2=$(bindclass "$WORK/pw2" rp)
    portowner
    obs=("probe_before=$early" "bind_before=$b1" "bind_before_reuseport=$b2" "bind_after=$a1" "bind_after_reuseport=$a2" "${OWNER[@]}")
    if ! settled "$early"; then
      rec 32 port-held not-run "stage=probe" "${obs[@]}"
    elif [[ " $b1 $b2 $a1 $a2 " == *" other "* ]]; then
      # neither "in use" nor "free": the bind itself could not be tried
      rec 32 port-held not-run "stage=bind-probe" "${obs[@]}"
    else
      ck before [ "$b1" = in-use ]; ck before-reuseport [ "$b2" = in-use ]; ck after [ "$a1" = in-use ]; ck after-reuseport [ "$a2" = in-use ]
      ckrow 32 port-held "${obs[@]}"
    fi
    serverdown
  fi
  # the other way round: a port that is held already is published. The port must be seen to be held before and after
  # (perl itself, not the function tool: the signal of endhelper must reach it)
  /usr/bin/perl "$OWN/tools.pl" hold > "$WORK/hold" 2>> "$TRACE" &
  holder=$!; helper
  for rc in {1..50}; do p2=$(/usr/bin/perl -ne 'print $1 if /^holding 127\.0\.0\.1:(\d+)$/' "$WORK/hold"); [ -z "$p2" ] || break; sleep 0.1; done
  if [ -n "$p2" ] && held "$p2" && tr_ ready port port2; then
    "${DK[@]}" run --rm "${RUN[@]}" -p "127.0.0.1:$p2:8080" "$GOLANG" true > /dev/null 2> "$WORK/run2.err"; rc=$?
    why=other
    # ("ports are not available" alone does not tell why)
    ! grep -qiE 'address already in use|port is already allocated' "$WORK/run2.err" || why=port-in-use
    cat "$WORK/run2.err" >> "$TRACE"
    if ! held "$p2"; then
      rec 32 publish-a-held-port not-run "stage=port-not-held-any-more" "run_exit=$rc" "message=$why"
    elif [ "$rc" -ne 0 ] && [ "$why" = other ]; then
      # docker failed for another reason, which says nothing about the port
      rec 32 publish-a-held-port not-run "stage=another-failure" "run_exit=$rc" "message=$why"
    else
      ck refused [ "$rc" -ne 0 ]
      ckrow 32 publish-a-held-port "run_exit=$rc" "message=$why"
    fi
    closed port port2
  else
    rec 32 publish-a-held-port not-run "stage=hold-or-guard"
  fi
  endhelper "$holder"
}
# the host port $1 cannot be bound now
held() { bind_once "$1" > "$WORK/pw3" 2>> "$TRACE"; [ "$(bindclass "$WORK/pw3" '')" = in-use ]; }

# Who listens on the host port P, as observations in OWNER (never a verdict): the command, the kind of user, and whether it
# is in the process group of docker run
listeners() { /usr/sbin/lsof +c 0 -nP -iTCP:"$P" -sTCP:LISTEN -Fpcu 2> /dev/null; }
portowner() {
  local out pid cmd uid who=other g p c cg=
  out=$(listeners)
  pid=$(matching "$out" 'p*') cmd=$(matching "$out" 'c*') uid=$(matching "$out" 'u*')
  pid=${${pid%%$'\n'*}#p} cmd=${${cmd%%$'\n'*}#c} uid=${${uid%%$'\n'*}#u}
  # a sandbox may hide the sockets of other programs
  [ -n "$pid" ] || { OWNER=("owner=not-seen"); return; }
  [ "$uid" != "$UID" ] || who=self
  [ "$uid" != 0 ] || who=root
  g=$(ps -o pgid= -p "$pid" | tr -d ' ')
  for p in $(pgrep -f -- "--name mrr-port-$PN "); do
    c=$(ps -o comm= -p "$p")
    [ "${c:t}" != docker ] || cg=$(ps -o pgid= -p "$p" | tr -d ' ')
  done
  c=unknown
  [ -z "$g" ] || [ -z "$cg" ] || { c=no; [ "$g" != "$cg" ] || c=yes; }
  OWNER=("owner=seen" "owner_command=$cmd" "owner_user=$who" "owner_in_group_of_docker_run=$c")
}

item33() {
  local s i
  needserver 33 || return
  for s in a-kill b-ends-by-itself c-stop d-only-the-listener-closes; do
    for i in {1..$TRIES}; do try33 "$s" "$i" || { rec 33 the-rest not-run "stage=cleanup" "after=$s-$i"; return; }; done
  done
}
# One try of #33. The difference is from the end of docker run (a, b, c) or from the time of the kill (d) to the first
# bind that succeeded. "pass" means that docker kill or stop ended with 0 and that both times were read; the number is an
# observation: the end is seen a little late (perl sees it after docker run ended), and a window shorter than the 1 ms of
# the poll can be missed. What could not be measured is not-run, with the stage.
try33() {
  local s=$1 i=$2 poller t0 bound ref ms window curl= id why= rc=0 end; local -a env obs
  case "$s" in b-*) env=(-e EXIT_AFTER="$T_EXIT") ;; d-*) env=(-e CLOSE_AFTER="$T_CLOSE") ;; esac
  serverup 33 "$s-$i" "${env[@]}" || { [ -z "${TRY[port/port]}" ]; return; }
  t0=$SECONDS
  if ! serverok 30; then rec 33 "$s-$i" not-run "stage=answer"; serverdown; return; fi
  : > "$WORK/poll"; : > "$WORK/sent"
  /usr/bin/perl "$OWN/tools.pl" bind-poll "$P" > "$WORK/poll" 2>> "$TRACE" &
  poller=$!; helper
  end=$((SECONDS + T_POLLER))
  until grep -q '^poll-start=' "$WORK/poll"; do [ "$SECONDS" -lt "$end" ] && running "$poller" || { why=poller; break; }; sleep 0.05; done
  id=$(portid port 2>> "$TRACE") || why=${why:-id}
  if [ -z "$why" ]; then
    case "$s" in
    a-*) sleep 1; guardedstamp kill "$id"; rc=$? ;;
    c-*) sleep 1; guardedstamp stop -t 1 "$id"; rc=$? ;;
    d-*)
      while [ "$SECONDS" -lt $((t0 + T_CLOSE + 5)) ]; do sleep 0.5; done
      curl=$(probe 5)
      while [ "$SECONDS" -lt $((t0 + T_KILL)) ]; do sleep 0.5; done
      guardedstamp kill "$id"; rc=$? ;;
    esac
    [ "$rc" -eq 0 ] || why=kill-or-stop
  fi
  if [ -n "$why" ]; then
    # the poller would go on until the port is free; docker run ends when serverdown removes the container
    endhelper "$poller"
    rec 33 "$s-$i" not-run "stage=$why" "exit=$rc"
    serverdown; return
  fi
  wait "$PP"; PP=; wait "$poller"
  bound=$(/usr/bin/perl -ne 'print $1 if /^bound=([\d.]+)$/' "$WORK/poll")
  case "$s" in
  d-*) ref=$(/usr/bin/perl -ne 'print $1 if /^sent=([\d.]+)$/' "$WORK/sent"); obs=("probe_after_close=$curl") ;;
  *) ref=$(/usr/bin/perl -ne 'print $1 if /^(?:exit|signal)=\d+ end=([\d.]+)$/' "$WORK/run.out") ;;
  esac
  if ! istime "$bound" "$ref"; then
    rec 33 "$s-$i" not-run "stage=times" "bound=${${bound:+read}:-none}" "reference=${${ref:+read}:-none}" "${obs[@]}"
  elif [[ "$s" == d-* ]] && ! settled "$curl"; then
    # (a timeout does not show that the listener was closed)
    rec 33 "$s-$i" not-run "stage=probe" "${obs[@]}"
  else
    ms=$(printf '%.1f' $(((bound - ref) * 1000.0))) window=not-caught
    (( bound >= ref )) || window=caught
    [[ "$s" != d-* ]] || ck listener-closed [ "$curl" != answered ]
    ckrow 33 "$s-$i" "${obs[@]}" "free_minus_end_ms=$ms" "window=$window"
  fi
  serverdown
}

# --- the real image, as an exec upstream, without a network (#38) ---

item38() {
  local gms info arch tools i out net rc r1 r2 egress; local -a w
  gms=$(presetimage) && tools=$(presettools) && [ -n "$gms" ] && [ -n "$tools" ] || { rec 38 image not-run "stage=preset"; return; }
  info=$(guarded image inspect --format '{{json .Config.Entrypoint}} {{json .Config.User}} {{.Os}} {{.Architecture}}' "$gms" 2>> "$TRACE") || { rec 38 image not-run "stage=inspect"; return; }
  w=(${=info}); arch=${w[4]}
  ck four-words [ "${#w}" -eq 4 ]; ck arch-form eval '[[ "$arch" =~ "^[a-z0-9]+$" ]]'
  ck entrypoint [ "${w[1]}" = '["/server/github-mcp-server"]' ]; ck linux [ "${w[3]}" = linux ]
  i=set; [ "${w[2]}" != '""' ] || i=not-set
  ckrow 38 image "os=${w[3]}" "arch=$arch" "user=$i" || return

  tr_ boxnew x && mkdir "$X/conf" || { rec 38 build not-run "stage=folder"; return; }
  devrun "$DEV" env GOOS=linux GOARCH="$arch" go build -o "${X#$ROOT/}/relay" ./cmd/mcp-repo-relay && plain "$X/relay" && [ -s "$X/relay" ] || { rec 38 build not-run "stage=relay"; return; }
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

  # The container without a network, and the proof that nothing gets out of it: only then the real image is started. Every
  # step and every read must succeed; what is not clear is not-run, and the real image is not started then either.
  if ! { tr_ ready x iso && "${DK[@]}" run -d "${RUN[@]}" --network none "$GOLANG" sleep 3600 > /dev/null 2>> "$TRACE" && i=$(xid iso 2>> "$TRACE"); }; then
    rec 38 isolation not-run "stage=container"
    end38; return
  fi
  net=$(guarded inspect --format '{{.State.Running}} {{.HostConfig.NetworkMode}}' "$i" 2>> "$TRACE") || { rec 38 isolation not-run "stage=inspect"; end38; return; }
  tr_ ready x side || { rec 38 isolation not-run "stage=guard"; end38; return; }
  "${DK[@]}" run --rm "${RUN[@]}" --network "container:$i" "$GOLANG" sh -c "$SIDECAR" > "$X/side.out" 2>> "$TRACE"; rc=$?
  sideread "$X/side.out" "$rc"
  [ -z "$WHY" ] || { rec 38 isolation not-run "stage=$WHY" "exit=$rc"; end38; return; }
  ck network-none [ "$net" = "true none" ]
  isolated
  ckrow 38 isolation "curl_exit=$CURLEXIT" || { end38; return; }

  if ! tr_ ready x gms; then rec 38 tools fail "stage=guard"; end38; return; fi
  {
    print -rl -- '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"manual","version":"0"}}}' '{"jsonrpc":"2.0","method":"notifications/initialized"}' '{"jsonrpc":"2.0","id":2,"method":"tools/list"}'
    n=0; while [ -d "$X" ] && [ ! -e "$X/end" ] && [ "$n" -lt 1800 ]; do sleep 0.1; n=$((n + 1)); done
  } | E2E_DUMMY_TOKEN=github_pat_dummyS2 "${DK[@]}" run --rm -i "${RUN[@]}" --network "container:$i" --tmpfs /tmp --entrypoint /relay -v "$X/relay":/relay:ro -v "$X/conf":/repo/.config/mcp-repo-relay:ro -e HOME=/tmp -e XDG_STATE_HOME=/tmp/state -e E2E_DUMMY_TOKEN "$gms" github --root /repo > "$X/out.jsonl" 2> "$X/err" &
  GP=$!; child
  local end=$((SECONDS + 150))
  until tool toolnames "$X/out.jsonl" > "$X/got" 2> /dev/null || [ "$SECONDS" -ge "$end" ] || ! running "$GP"; do sleep 0.3; done
  r1=none r2=none; : > "$X/logs"; : > "$X/raw"
  if out=$(xid gms 2>> "$TRACE"); then
    guarded exec -e XDG_STATE_HOME=/tmp/state "$out" /relay logs github --root /repo > "$X/logs" 2>> "$TRACE"; r1=$?
    guarded exec -e XDG_STATE_HOME=/tmp/state "$out" /relay logs github --root /repo --raw > "$X/raw" 2>> "$TRACE"; r2=$?
  fi
  tr_ mark "$X" "$XI" end
  # (a relay that does not end: 124; end38 removes its container then)
  tr_ jobwait "$GP" "$T_RELAY"; rc=$?
  print -r -- "$tools" | tr , '\n' | sort > "$X/want"
  ck relay-ends-with-0 [ "$rc" = 0 ]
  ck starts-the-hub grep -q 'starting the hub for "github"' "$X/err"
  ck initialize [ "$(tool initialized "$X/out.jsonl")" = ok ]
  ck same-tools cmp -s "$X/want" "$X/got"
  ckrow 38 tools "relay_exit=$rc" "tools=$(grep -c . "$X/got")" "wanted=$(grep -c . "$X/want")"
  # what a log that was not read does not show proves nothing
  if [ "$r1$r2" != 00 ] || [ ! -s "$X/logs" ] || [ ! -s "$X/raw" ]; then
    rec 38 hub-log not-run "stage=logs-not-read" "logs_exit=$r1" "raw_exit=$r2" "tried_the_network=unknown"
  else
    ck hub-is-ready grep -qF 'msg="hub is ready"' "$X/logs"
    ck owner-verified nowhere upstream_not_verified "$X/logs" "$X/raw"
    ck owner-check-works nowhere "the owner check of the upstream's port does not work on this system" "$X/logs" "$X/raw"
    # whether the server tried to reach the network without being asked: an observation
    grep -qE 'dial (tcp|udp)|failed to fetch|no such host|network is unreachable|connect: ' "$X/raw"
    case "$?" in 0) egress=yes ;; 1) egress=no ;; *) egress=unknown ;; esac
    ckrow 38 hub-log "tried_the_network=$egress"
  fi
  end38
}
end38() { local n; for n in gms side iso; do closed x "$n"; done; }
# the fixed string $1 is in none of the files that follow; also fails when one cannot be read (then grep ends with 2)
nowhere() { local t=$1; shift; grep -qF -- "$t" "$@"; [ "$?" -eq 1 ]; }

# What runs in the namespace of the isolated container: both tables, and one connection to an address of TEST-NET-1. A
# table that cannot be read ends it with a status of its own.
SIDECAR='echo route; cat /proc/net/route || exit 3; echo if_inet6; cat /proc/net/if_inet6 || exit 4; curl --max-time 4 -sS -o /dev/null http://192.0.2.1/ 2> /dev/null; echo "curl exit=$?"'
# Read the evidence in the file $1 (the side container ended with $2), once and whole: ROUTE and INET6 are the lines of the
# two tables, and CURLEXIT the status of curl. WHY is what is missing or cannot be understood; empty: it is all there
sideread() {
  local text x r i; local -a l m n
  ROUTE=() INET6=() CURLEXIT=none WHY=
  [ "$2" = 0 ] || { WHY=side-container; return; }
  text=$(whole "$1" 2>> "$TRACE" && print -n .) || { WHY=output-not-read; return; }
  text=${text%$'\n.'}
  l=("${(@f)text}") m=(${(M)l:#route}) n=(${(M)l:#if_inet6})
  r=${l[(Ie)route]} i=${l[(Ie)if_inet6]}
  # each heading once, the first one at the start, and the line of curl at the end
  [ "$r" -eq 1 ] && [ "$i" -gt 1 ] && [ "${#m}${#n}" = 11 ] && [[ "${l[-1]}" =~ '^curl exit=[0-9]{1,3}$' ]] || { WHY=parts-of-the-output; return; }
  CURLEXIT=${l[-1]#curl exit=}
  ROUTE=("${(@)l[2,$((i - 1))]}") INET6=("${(@)l[$((i + 1)),-2]}")
  [[ "${ROUTE[1]}" =~ '^Iface[[:space:]]+Destination[[:space:]]+Gateway([[:space:]]|$)' ]] || { WHY=route-table-not-read; return; }
  # as the kernel prints a row: the address, the index, the prefix length, the scope and the flags (hex), and the name
  [ "${#INET6}" -gt 0 ] || WHY=inet6-table-not-read
  for x in "${INET6[@]}"; do [[ "$x" =~ '^[0-9a-f]{32}( [0-9a-f]{2,8}){4} +[^[:space:]]+$' ]] || WHY=inet6-table-not-read; done
}
# conditions on that evidence: no route, no IPv6 address but ::1/128 of lo (the whole row), and a connection that fails at once
isolated() {
  ck no-route [ "${#ROUTE}" -eq 1 ]
  ck only-lo-inet6 eval '[ "${#INET6}" -eq 1 ] && [[ "${INET6[1]}" =~ "^0{31}1 [0-9a-f]{2} 80 10 80 +lo\$" ]]'
  ck curl-exit-7 [ "$CURLEXIT" = 7 ]
}
