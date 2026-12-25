# Guards for containers, processes and folders: only what a script made, and
# can still show that it made, is stopped, killed or removed. Sourced by the
# scripts under scripts/manual/ (zsh, macOS). The functions come from the hand
# steps of docs/dev/manual-test/; test/ runs them against fakes.
#
# The rules that these functions keep:
#   - Docker is asked, and changed, only while it is the daemon noted at the
#     start (samed, dsame): before a container is made, before it is stopped or
#     removed, and before an answer "there is none" is believed.
#   - Docker is called with its complete path and the context of the start (DK),
#     so that a change of the current context does not change the daemon.
#   - A container is named only by its complete id (64 hex digits), as docker
#     wrote it to the --cidfile, or as noteid noted it. Never by a name.
#   - Evidence (a .cid file, a state folder) goes only after the same daemon
#     answered, for that complete id, that there is no such container; the
#     daemon is looked at before and after that answer.
#   - A folder is the one made here only while its device and inode are the
#     ones noted when it was made. A file of evidence is a regular file, no link.
#   - A note counts only when it can be read up to its last newline.
#   - A start whose container is not known stays "unresolved": nothing is
#     removed by name, and the folder with the evidence is kept.

zmodload zsh/parameter zsh/system
OWN=${${(%):-%x}:A:h}
tool() { /usr/bin/perl "$OWN/tools.pl" "$@"; }

# docker, as "${DK[@]}": the complete path, --context and the name (dockerstart in report.zsh sets it). Until then it is a
# command that only fails; it is never empty, because then the words after it would be the command.
typeset -ga DK
DK=(/usr/bin/false)
# the current context of docker is still the one of the start. For what calls docker by its name: the hub, scripts/dev.sh
ctxsame() { local c; c=$("${DK[1]}" context show) && [ -n "$c" ] && [ "$c" = "${DK[3]}" ] || { echo "the current context of docker is not the one of the start" >&2; return 1; }; }

# $1 is an absolute path without a "/" at the end, "//", "." or ".."
cleanpath() { [[ "$1" == /*/* && "$1" != */ && "$1" != *//* && "/$1/" != */./* && "/$1/" != */../* ]]; }
# $1 is a regular file, and no link
plain() { [ -f "$1" ] && [ ! -L "$1" ]; }

# Remove the folder $1 with all that is in it: the only `rm -rf` of these scripts. It must be a cleanpath, its last part
# must match the pattern $3 (which its maker gave it), and it must be a real folder (no link) of this user with the device
# and inode $2, noted when it was made. Anything else (an empty variable, too) removes nothing and fails.
rmtree() {
  cleanpath "$1" && [ -n "$2" ] && [ -n "$3" ] && [[ "${1:t}" == ${~3} ]] || { echo "not removed: not the path of a folder made here"; return 1; }
  [ -d "$1" ] && [ ! -L "$1" ] && [ -O "$1" ] && [ "$(stat -f '%d:%i' "$1")" = "$2" ] || { echo "not removed: not the folder made here"; return 1; }
  rm -rf -- "$1"
}
# $1 is a complete container id
fullid() { [[ "$1" =~ '^[0-9a-f]{64}$' ]]; }
# $1 is one process: a number above 1 (so never a group, never "all")
onepid() { [[ "$1" =~ '^[1-9][0-9]*$' ]] && [ "$1" -gt 1 ]; }

# --- a child of this shell -------------------------------------------------

# note the job that was just started in the background ($1 = the name of its command)
kidnote() {
  KP=$!; KC=; KS=
  [ "$(ps -p "$KP" -o ppid= | tr -d ' ')" = "$$" ] && KC=$(ps -p "$KP" -o comm=) && [ "${KC:t}" = "$1" ] && KS=$(ps -p "$KP" -o lstart=) && [ -n "$KS" ] || { KS=; echo "not noted: send no signal"; return 1; }
  echo "noted: pid $KP, $1, started $KS"
}
# send the signal $1 to the noted child, if it is still the same process
kidsig() {
  onepid "$KP" && [ -n "$KC" ] && [ -n "$KS" ] || { echo "not sent: nothing is noted"; return 1; }
  [[ " ${(j: :)jobstates} " == *":$KP=running "* ]] || { echo "not sent: the job $KP does not run any more"; return 1; }
  [ "$(ps -p "$KP" -o ppid= | tr -d ' ')" = "$$" ] || { echo "not sent: $KP is not a child of this shell"; return 1; }
  [ "$(ps -p "$KP" -o comm=)" = "$KC" ] && [ "$(ps -p "$KP" -o lstart=)" = "$KS" ] || { echo "not sent: $KP is not the child that was noted"; return 1; }
  kill "-$1" "$KP" && echo "sent $1 to $KP"
}

# --- containers that are known by their --cidfile (S2) ---------------------

# the complete container id in the file $1; fails when it is no regular file, cannot be read or holds anything else
cidof() { local id; plain "$1" && id=$(cat "$1") && [[ "$id" =~ '^[0-9a-f]{64}$' ]] || { echo "no complete container id in $1" >&2; return 1; }; print -r -- "$id"; }
# the docker daemon is the one noted at the start
samed() { local d; d=$("${DK[@]}" info --format '{{.ID}}') && [ -n "$S2D" ] && [ "$d" = "$S2D" ] || { echo "not the docker daemon of the start, or it cannot be asked" >&2; return 1; }; }
# the folder $1 (a cleanpath) is the one that was made here ($2 = the device and inode noted then)
samef() { [ -n "$2" ] && cleanpath "$1" && [ -d "$1" ] && [ ! -L "$1" ] && [ "$(stat -f '%d:%i' "$1")" = "$2" ] || { echo "not the folder made here: $1" >&2; return 1; }; }
# Write the mark $3 (an empty file that tells something to end: <name> or obs/<name>) in the folder $1 made here ($2 = its
# device and inode). The only way that a mark is written: the folder is looked at right before, what has the name already
# must be a regular file, and the file is opened without following a link and without cutting it off.
mark() {
  local fd p="$1/$3"
  [[ "$3" =~ '^(obs/)?[a-z]+([.][0-9]+)?$' ]] && samef "$1" "$2" || { echo "no mark: not a name or a folder of this run"; return 1; }
  [[ "$3" != obs/* ]] || { [ -d "$1/obs" ] && [ ! -L "$1/obs" ]; } || { echo "no mark: obs is not a folder made here"; return 1; }
  { [ ! -e "$p" ] && [ ! -L "$p" ]; } || plain "$p" || { echo "no mark: something else has the name $3"; return 1; }
  sysopen -w -o creat,nofollow -m 600 -u fd "$p" || { echo "no mark: $3 could not be written"; return 1; }
  exec {fd}>&-
}
# wait up to $2 seconds for the job of this shell whose last process is $1, and return its exit status; 124 when it still runs
jobwait() {
  local end=$((SECONDS + $2))
  while [[ " ${(j: :)jobstates} " == *":$1=running "* ]]; do
    [ "$SECONDS" -lt "$end" ] || { echo "$1 still runs after $2 s"; return 124; }
    sleep 0.1
  done
  wait "$1"
}
# seconds for a relay whose stdin was closed, and (bgdone) for one whose stdin ends by itself
T_RELAY=60 T_BG=210
# remove the container whose id is in the file $3.cid of the folder $1 ($2 = the folder's device and inode); the file is
# read only in the folder made here, and the id is forgotten only after the same daemon says that the container is gone
cidrm() {
  local id left f="$1/$3.cid"
  samef "$1" "$2" || { echo "NOT REMOVED: the ids in this folder are not used; tell it"; return 1; }
  samed || { echo "NOT REMOVED: $f is kept"; return 1; }
  id=$(cidof "$f") || { echo "UNRESOLVED: remove nothing by name; tell it"; return 1; }
  "${DK[@]}" rm -f "$id"
  samed && left=$("${DK[@]}" ps -a --no-trunc --filter "id=$id" --format '{{.ID}}') && samed || { echo "NOT CONFIRMED: the daemon changed, or docker ps failed; $f is kept"; return 1; }
  [ -z "$left" ] || { echo "STILL THERE: $f is kept"; return 1; }
  samef "$1" "$2" && plain "$f" && rm -f "$f" && echo "gone: $f"
}
# the folder $1 is the one made here ($2 = its device and inode), it holds no .cid file, and no container has the name part $3
nothingleft() {
  local n; local -a f
  [ -n "$3" ] && samef "$1" "$2" || { echo "NOT CONFIRMED: the folder or the name"; return 1; }
  f=("$1"/*.cid(N)); [ "${#f}" -eq 0 ] || { echo "NOT CONFIRMED: a .cid file is left"; return 1; }
  samed && n=$("${DK[@]}" ps -a --no-trunc --filter "name=$3" --format '{{.ID}}') && samed || { echo "NOT CONFIRMED: the daemon changed, or docker ps failed"; return 1; }
  [ -z "$n" ] || { echo "LEFT: a container has the name part $3; remove nothing by name; tell it"; return 1; }
  echo "nothing left"
}

# Three folders of .cid files: S2 (#17 to #28), WORK (the server with a port)
# and X (#38); each with its device and inode, and a part of the names.
s2id() { samef "$S2" "$S2I" && cidof "$S2/$1.cid"; }
s2rm() { cidrm "$S2" "$S2I" "$1"; }
portid() { samef "$WORK" "$WI" && cidof "$WORK/$1.cid"; }
portrm() { cidrm "$WORK" "$WI" "$1"; }
xid() { samef "$X" "$XI" && cidof "$X/$1.cid"; }
xrm() { cidrm "$X" "$XI" "$1"; }

# The same three as "boxes", so that every start is noted before it is tried.
# TRY holds "<box>/<number>" of every start whose container is not yet known to be gone.
typeset -gA TRY
typeset -ga RUN
# set BX, BXI and BXP (the name part) to the box $1, and BXN to the container name of its number $2
box() {
  case "$1" in
  s2) BX=$S2 BXI=$S2I BXP=$S2N BXN="$S2N-$2" ;;
  port) BX=$WORK BXI=$WI BXP=$PN BXN="mrr-$2-$PN" ;;
  x) BX=$X BXI=$XI BXP=$XN BXN="mrr-$2-$XN" ;;
  *) return 1 ;;
  esac
  [ -n "$BX" ] && [ -n "$BXI" ] && [ -n "$BXP" ] || { echo "the folder of $1 was not made" >&2; return 1; }
}
# make the folder of the box $1 under $OUT
boxnew() {
  local d i r
  mkdir -p "$OUT" && d=$(mktemp -d "$OUT/m4-$1.XXXXXX") && i=$(stat -f '%d:%i' "$d") && r=$(/usr/bin/openssl rand -hex 6) && [[ "$r" =~ '^[0-9a-f]{12}$' ]] || { echo "no folder was made for $1" >&2; return 1; }
  case "$1" in
  s2) S2=$d S2I=$i S2N="mrr-s2-$r" ;;
  port) WORK=$d WI=$i PN=$r ;;
  x) X=$d XI=$i XN=$r ;;
  *) return 1 ;;
  esac
}
# right before a `docker run` of the number $2 in the box $1: check the folder and the daemon, note the try, and set RUN to
# the options that every run gets (never pull; the name; the file for the id)
ready() {
  RUN=()
  box "$1" "$2" && samef "$BX" "$BXI" || return 1
  [ -z "${TRY[$1/$2]}" ] && [ ! -e "$BX/$2.cid" ] || { echo "$1/$2 is not cleaned up yet" >&2; return 1; }
  samed || return 1
  TRY[$1/$2]=open
  RUN=(--pull never --name "$BXN" --cidfile "$BX/$2.cid")
}
# the id of the number $2 in the box $1
idof() { box "$1" "$2" && samef "$BX" "$BXI" && cidof "$BX/$2.cid"; }
# wait up to $3 seconds for that id
idwait() {
  local end=$((SECONDS + $3))
  until idof "$1" "$2" 2> /dev/null; do
    [ "$SECONDS" -lt "$end" ] || { echo "no container id for $1/$2" >&2; return 1; }
    sleep 0.1
  done
}
# remove the container of the number $2 in the box $1; the try is closed only when it is known to be gone. More than one
# attempt: an automatic removal (--rm) may still run
gone() {
  local i
  [ -n "${TRY[$1/$2]}" ] || return 0
  box "$1" "$2" || return 1
  for i in 1 2 3 4 5; do
    if cidrm "$BX" "$BXI" "$2"; then unset "TRY[$1/$2]"; return 0; fi
    sleep 1
  done
  return 1
}
# end the box $1: every try is closed, and then nothing is left; only then the folder goes
boxend() {
  local k bad=0
  box "$1" end 2> /dev/null || return 0
  for k in "${(@k)TRY}"; do
    [[ "$k" != "$1/"* ]] || gone "$1" "${k#*/}" || bad=1
  done
  box "$1" end
  [ "$bad" -eq 0 ] && nothingleft "$BX" "$BXI" "$BXP" && rmtree "$BX" "$BXI" "m4-$1.??????" || return 1
  case "$1" in s2) S2= ;; port) WORK= ;; x) X= ;; esac
}

# --- the server with a published port (#20, #21, #32, #33) ------------------

bind_once() { tool bind-once "$@"; }
timed() { tool timed "$@"; }
stamped() { tool stamped "$@"; }
# start the server container, attached; the arguments are -e NAME=value
portrun() { [ ! -e "$WORK/port.cid" ] || { echo "run portrm port first"; return 1; }; samef "$WORK" "$WI" && samed || return 1; timed "${DK[@]}" run --rm --pull never --cidfile "$WORK/port.cid" --name "mrr-port-$PN" -p 127.0.0.1::8080 -v "$WORK":/src:ro "$@" golang:1.26.11 /src/server; }
# wait for the host port of that container (up to 60 s), try both binds at once, set P; takes exactly one binding, to
# 127.0.0.1. The first output with the exit status 0 counts, byte for byte, as in the hub (tools.pl portform)
portwait() {
  local id f="$WORK/port.out" end=$((SECONDS+60)); local -a w
  unset P
  samef "$WORK" "$WI" && samed || return 1
  until id=$(portid port 2>/dev/null) && "${DK[@]}" port "$id" 8080/tcp > "$f" 2>/dev/null; do
    [ "$SECONDS" -lt "$end" ] || { echo "no host port within 60 s: stop this try"; return 1; }
  done
  w=($(tool portform "$f"))
  [ "${w[1]}" = loopback ] || { echo "not exactly one binding to 127.0.0.1: stop this try"; cat "$f"; return 1; }
  P=${w[2]}; bind_once "$P"; bind_once "$P" rp; cat "$f"; echo "P=$P"
}

# --- a state home of its own, with a hub (pre-s1, leftover) -----------------

sdir() { printf '%s\n' "$XDG_STATE_HOME/mcp-repo-relay/$1"; }
# every *.lock of the folder $1 can be locked; one line per file; fails when one is held or cannot be looked at
locksfree() { /usr/bin/perl -MFcntl=:flock -e 'opendir(my $d, $ARGV[0]) or do { print "error: cannot list $ARGV[0]\n"; exit 2 }; my @n = grep { /\.lock\z/ } readdir($d); closedir($d) or do { print "error: cannot list $ARGV[0]\n"; exit 2 }; my $bad = 0; for my $p (map { "$ARGV[0]/$_" } @n) { if (!open(my $f, "<", $p)) { print "$p: error: cannot open\n"; $bad = 1 } elsif (flock($f, LOCK_SH|LOCK_NB)) { print "$p: free\n" } elsif ($!{EWOULDBLOCK}) { print "$p: held\n"; $bad = 1 } else { print "$p: error: $!\n"; $bad = 1 } } exit $bad' "$1"; }
# D is the folder made here, and the state home of this shell is the one in it
rightd() {
  local x
  case "$D" in /*) ;; *) echo "D is not an absolute path: nothing removed"; return 1 ;; esac
  samef "$D" "$DI" 2> /dev/null || { echo "D is not the folder made here: nothing removed"; return 1; }
  [ "$XDG_STATE_HOME" = "$D/state" ] || { echo "XDG_STATE_HOME is not the one of D: nothing removed"; return 1; }
  for x in state obs repo; do
    [ -d "$D/$x" ] && [ ! -L "$D/$x" ] || { echo "$D/$x is not a folder made here: nothing removed"; return 1; }
  done
  [ ! -L "$D/state/mcp-repo-relay" ] || { echo "the state folder is a link: nothing removed"; return 1; }
}
# exec upstreams: stop the hub, stop the fake upstreams, and remove D when every lock is free
cleanup() {
  rightd || return 1
  cd "$D/repo" || { echo "cannot go to the repo made here: nothing removed"; return 1; }
  "$B/mcp-repo-relay" stop --root "$D/repo" || { echo "stop did not end with 0: nothing removed"; return 1; }
  mark "$D" "$DI" obs/stop || { echo "the stop file was not placed: nothing removed"; return 1; }
  local i=0
  until locksfree "$D/obs"; do
    i=$((i+1))
    [ "$i" -lt 50 ] || { echo "a lock is still held, or could not be looked at: nothing removed"; return 1; }
    sleep 0.2
  done
  cd / || return 1
  rmtree "$D" "$DI" 'mrr-m3.??????' && echo "removed $D" && unset XDG_STATE_HOME
}

# --- containers that a hub made, known by the key and by noted ids (leftover)

# the docker daemon is the one noted in $D/daemon
dsame() { local n d; n=$(whole "$D/daemon") && [ -n "$n" ] && d=$("${DK[@]}" info --format '{{.ID}}') && [ "$d" = "$n" ] || { echo "not the docker daemon noted, or it cannot be asked" >&2; return 1; }; }
# print the regular file $1; fails when it cannot be read whole, is empty, or does not end with a newline
whole() { local x; plain "$1" && x=$(cat "$1" && print -n .) && [[ "$x" == *$'\n.' ]] || { echo "$1 cannot be read whole" >&2; return 1; }; print -rn -- "${x%.}"; }
# the noted daemon answers that no container has the key $1
nokey() { local o; dsame && o=$("${DK[@]}" ps -a --no-trunc --filter "label=mcp-repo-relay.key=$1" --format '{{.ID}}') && dsame && [ -z "$o" ]; }
# note the one key of server $1, before every start (a start that fails counts too). With $2 = fresh, only when no
# container has that key yet: what has it later was made after this
exkey() {
  local out; local -a ks
  dsame || { echo "do not start $1"; return 1; }
  out=$("$B/mcp-repo-relay" doctor "$1") || { echo "doctor did not end with 0: do not start $1"; return 1; }
  ks=(${(f)"$(print -r -- "$out" | /usr/bin/perl -ne 'print m{^ok\s+state directory \S+: ".*/mcp-repo-relay/([0-9a-f]{16})"} ? "$1\n" : "unreadable\n" if /^\S+\s+state directory /')"})
  [ "${#ks}" -eq 1 ] && [[ "${ks[1]}" =~ '^[0-9a-f]{16}$' ]] || { echo "not exactly one key for $1: do not start it"; return 1; }
  [ "$2" != fresh ] || { nokey "${ks[1]}" && ctxsame; } || { echo "a container has the key of $1 already, or docker cannot be asked or has another context: do not start it"; return 1; }
  echo "relay ${ks[1]}" >> "$D/keys" || { echo "the key could not be noted: do not start $1"; return 1; }
  LK=${ks[1]}; echo "noted for $1: $LK"
}
# after a start: note the complete id of the one container of the key $1 (default: the key of the last start in this shell), with the daemon, the key and the number of the start. With two arguments, the container must also have the name $2 (which the hub recorded), and an id that no earlier start has
noteid() {
  local k=${1:-$LK} out n id name
  [ -n "$k" ] && out=$(whole "$D/keys") && n=$(print -r -- "$out" | grep -cxE "(relay|front) $k") || { echo "no start is noted for this key: id not noted"; return 1; }
  dsame && id=$("${DK[@]}" ps -a --no-trunc --filter "label=mcp-repo-relay.key=$k" --format '{{.ID}}') || { echo "docker cannot be asked: id not noted"; return 1; }
  [[ "$id" =~ '^[0-9a-f]{64}$' ]] || { echo "not exactly one container of the key $k: id not noted"; return 1; }
  if [ "$#" -ge 2 ]; then
    [ -n "$2" ] && name=$("${DK[@]}" ps -a --no-trunc --filter "id=$id" --format '{{.Names}}') && [ "$name" = "$2" ] || { echo "the container of the key $k does not have the recorded name: id not noted"; return 1; }
    [ ! -e "$D/ids" ] || { out=$(whole "$D/ids") && ! print -r -- "$out" | grep -q " $id\$"; } || { echo "an earlier start has that id: id not noted"; return 1; }
  fi
  echo "$(whole "$D/daemon") $k $n $id" >> "$D/ids" || { echo "the file could not be written: id not noted"; return 1; }
  echo "id noted: $id (key $k, start $n)"
}
# every background relay that was started has ended: each "starting" has its pid, this shell waits for its own jobs, and then ps shows this shell but not the relay
bgdone() {
  local out l p want=starting; local -a pids seen
  [ -e "$D/bg" ] || { echo "background: none was started"; return 0; }
  out=$(whole "$D/bg") || { echo "background: the notes are not complete: not confirmed"; return 1; }
  for l in "${(@f)out}"; do
    if [ "$want" = starting ] && [ "$l" = starting ]; then want=pid
    elif [ "$want" = pid ] && [[ "$l" =~ '^pid [1-9][0-9]*$' ]]; then pids+=("${l#pid }"); want=starting
    else echo "background: a start is unresolved, or a line cannot be read: not confirmed"; return 1; fi
  done
  [ "$want" = starting ] || { echo "background: a start is unresolved: not confirmed"; return 1; }
  for p in "${pids[@]}"; do
    if [[ " ${(j: :)jobstates} " == *":$p="* ]]; then echo "background: waiting for the relay $p (up to $T_BG s)"; jobwait "$p" "$T_BG"; fi
    out=$(ps -o pid= -p "$$,$p") || { echo "background: ps failed: not confirmed"; return 1; }
    seen=(${=out})
    (( ${seen[(Ie)$$]} )) || { echo "background: ps does not show this shell: not confirmed"; return 1; }
    (( ! ${seen[(Ie)$p]} )) || { echo "background: $p still runs: wait, then try again"; return 1; }
  done
  echo "background: every relay has ended"
}
# no container is left, on the docker daemon noted at the start, for any key that a start was tried with, nor with any id that was noted; every start has its id
dockerleft() {
  local l k n f d out bad=0; local -a rel front dirs files ids w; local -A tries got
  d=$(whole "$D/daemon") && dsame || { echo "docker: not confirmed"; return 1; }
  out=$(whole "$D/keys") || { echo "the noted keys: not confirmed"; return 1; }
  for l in "${(@f)out}"; do
    if [[ "$l" =~ '^relay [0-9a-f]{16}$' ]]; then rel+=("${l#* }")
    elif [[ "$l" =~ '^front [0-9a-f]{32}$' ]]; then front+=("${l#* }")
    else echo "a line of the noted keys cannot be read: not confirmed"; return 1; fi
    k=${l#* }; tries[$k]=$(( ${tries[$k]:-0} + 1 ))
  done
  rel=(${(ou)rel}); front=(${(ou)front})
  [ "${#rel}" -gt 0 ] || { echo "no key of a relay was noted: not confirmed"; return 1; }
  out=$(find "$D/state/mcp-repo-relay" -mindepth 1 -maxdepth 1 -type d) && [ -n "$out" ] || { echo "the state folders cannot be listed: not confirmed"; return 1; }
  dirs=(${(f)out}); dirs=(${(ou)dirs:t})
  [ "${rel[*]}" = "${dirs[*]}" ] || { echo "the keys noted and the state folders differ: not confirmed"; return 1; }
  if [ "${#front}" -gt 0 ] || [ -e "$D/s" ]; then
    out=$(find "$D/s" -mindepth 1 -maxdepth 1 -name '*.key') || { echo "the key files cannot be listed: not confirmed"; return 1; }
    for f in ${(f)out}; do k=$(whole "$f") || { echo "a key file: not confirmed"; return 1; }; files+=("$k"); done
  fi
  files=(${(ou)files})
  [ "${front[*]}" = "${files[*]}" ] || { echo "the keys noted and the key files differ: not confirmed"; return 1; }
  out=$(whole "$D/ids") || { echo "the noted ids: not confirmed"; return 1; }
  for l in "${(@f)out}"; do
    w=(${=l})
    [ "${#w}" -eq 4 ] && [ "${w[1]}" = "$d" ] && [ -n "${tries[${w[2]}]}" ] && [[ "${w[3]}" =~ '^[1-9][0-9]*$' ]] && [[ "${w[4]}" =~ '^[0-9a-f]{64}$' ]] || { echo "a line of the noted ids cannot be read, or is of another daemon or key: not confirmed"; return 1; }
    got[${w[2]}-${w[3]}]=1; ids+=("${w[4]}")
  done
  for k in "${rel[@]}" "${front[@]}"; do
    for (( n = 1; n <= ${tries[$k]}; n++ )); do
      [ -n "${got[$k-$n]}" ] || { echo "key $k: no id was noted for its start $n: UNRESOLVED: not confirmed"; return 1; }
    done
  done
  for k in "${rel[@]}" "${front[@]}"; do
    dsame && out=$("${DK[@]}" ps -a --no-trunc --filter "label=mcp-repo-relay.key=$k" --format '{{.ID}} {{.Names}}') || { echo "key $k: docker cannot be asked: not confirmed"; return 1; }
    if [ -n "$out" ]; then echo "key $k: left:"; echo "$out"; bad=1; else echo "key $k: no container"; fi
  done
  for k in "${(@ou)ids}"; do
    dsame && out=$("${DK[@]}" ps -a --no-trunc --filter "id=$k" --format '{{.ID}} {{.Names}}') || { echo "id $k: docker cannot be asked: not confirmed"; return 1; }
    if [ -n "$out" ]; then echo "id $k: left:"; echo "$out"; bad=1; else echo "id $k: no container"; fi
  done
  dsame || { echo "docker: not confirmed"; return 1; }
  return "$bad"
}
# docker upstreams: the folder and the state home first; then the background, stop, the locks and docker; and only then the folder goes
dcleanup() {
  rightd && bgdone && ( cd "$D/repo" && "$B/mcp-repo-relay" stop --root "$D/repo" ) && locksfree "$D/obs" && dockerleft || { echo "not cleaned: $D is kept"; return 1; }
  cd / && rmtree "$D" "$DI" 'mrr-m3.??????' && echo "removed $D" && unset XDG_STATE_HOME
}
