# One scene, in a zsh of its own. run.zsh runs them all, and makes the folder
# that they work in: this file does nothing without it.
# The scenes whose names begin with sim- try the items of ../../s2 and
# ../../leftover from the start to the end, on fake/dockersim.pl; the others
# try the functions, on fake/first/docker. Nothing here reaches the real
# docker or op: that is checked first, in every scene.
#
# A scene removes and moves only with del and move, and ends a process only
# with endkid (safe.zsh): what is not shown to be its own is not touched. A
# link points only to a folder in W, also when the scene shows that a function
# refuses links: were the function wrong, it would find a decoy.
R=${0:A:h}
source $R/safe.zsh || exit 98
baseok && [ "$HOME" = "$BASE/h" ] && [ "$TMPDIR" = "$BASE/t" ] || { echo "[BAD] not started by run.zsh: nothing is run"; exit 98; }
W=$(mktemp -d "$BASE/w.XXXXXX") && WINODE=$(stat -f '%d:%i' "$W") && wok || { echo "[BAD] no folder for the scene"; exit 98; }
export FK=$W/fk
mkdir $FK $FK/knob $W/first $W/cwd && cd $W/cwd || exit 98
# however the scene ends: the children that it noted, and the simulated containers, end too
zshexit() { local p; for p in $KIDS; do endkid KILL $p; done; simkill; }
# every simulated container of this scene ends when it sees this file
simkill() { local c n=0; for c in $FK/c/*(N/); do : > $c/kill; n=1; done; [ $n -eq 0 ] || /bin/sleep 0.5; }
case "$1" in
sim-*)
  # the state folder is in the file itself: the hub does not pass FK on
  print -r -- '#!/bin/bash
exec -a docker /usr/bin/perl "'"$R"'/fake/dockersim.pl" "'"$FK"'" "$@"' > $W/first/docker
  print -r -- '#!/bin/bash
echo "op" >> "'"$FK"'/oplog"
exit 1' > $W/first/op
  chmod 755 $W/first/docker $W/first/op
  FIRST=$W/first
  export PATH=$FIRST:/usr/bin:/bin:/usr/sbin:/sbin ;;
*)
  FIRST=$R/fake/first
  export PATH=$FIRST:$R/fake/shortsleep:/usr/bin:/bin:/usr/sbin:/sbin ;;
esac
rehash
[ "$(command -v docker)" = "$FIRST/docker" ] && [ "$(command -v op)" = "$FIRST/op" ] || { echo "[BAD] NOT THE FAKES: nothing is run"; exit 99; }
zmodload zsh/parameter
source $R/../own.zsh
source $R/../hub.zsh
source $R/../attended.zsh
is_default=$DK
DK=($FIRST/docker --context fake)
# dnew makes its folders in W, not in /tmp, and the scene sees that the environment stays in there
DBASE=$W
functions[real_dnew]=${functions[dnew]}
dnew() { real_dnew "$@" && [[ "$D" == $W/mrr-m3.?????? ]] && [ "$XDG_STATE_HOME $TMPDIR $HOME" = "$D/state $D/tmp $BASE/h" ] && echo ok >> $W/dnew.ok; }

echo daemon-A > $FK/id
ID1=$(printf 'a%.0s' {1..64})
ID2=$(printf 'b%.0s' {1..64})
K1=0123456789abcdef
F1=0123456789abcdef0123456789abcdef

# show <expected rc: 0 or n (not 0)> <command...>: run it, print rc and whether it is as expected
show() {
  local want=$1 out rc; shift
  "$@" > $W/out 2> $W/err; rc=$?
  local ok=BAD
  if [ "$want" = 0 ] && [ $rc -eq 0 ]; then ok=ok; fi
  if [ "$want" = n ] && [ $rc -ne 0 ]; then ok=ok; fi
  echo "[$ok] $* -> rc=$rc"
  sed "s|$W|W|g;s/^/    out: /" $W/out
  sed "s|$W|W|g;s/^/    err: /" $W/err
}
# is <text> <condition...>
is() { local t=$1; shift; if "$@"; then echo "[ok] $t"; else echo "[BAD] $t"; fi; }
no() { ! "$@"; }
log() { [ -e $FK/log ] || { echo "    docker/relay: no call"; return; }; sed "s|$W|W|g;s/^/    call: /" $FK/log; }
calls() { grep -qE -- "$1" $FK/log 2>/dev/null; }

s2() { S2=$W/s2; mkdir -p $S2; S2I=$(stat -f '%d:%i' $S2); S2N=mrr-s2-x; S2D=daemon-A; }
port() { WORK=$W/work; mkdir -p $WORK; WI=$(stat -f '%d:%i' $WORK); PN=x; S2D=daemon-A; }
# the folder of S1 with one relay key, one start, one noted id, and nothing left
s1() {
  D=$W/mrr-m3.scene1; mkdir -p $D/state/mcp-repo-relay/$K1 $D/obs $D/repo; DI=$(stat -f '%d:%i' $D)
  export XDG_STATE_HOME=$D/state; B=$R/fake/relay
  echo daemon-A > $D/daemon
  echo "relay $K1" > $D/keys
  echo "daemon-A $K1 1 $ID1" > $D/ids
  echo 0 > $FK/doctor.rc
  echo "ok    state directory srv: \"$D/state/mcp-repo-relay/$K1\"" > $FK/doctor.out
}
kept() { is "D is kept" [ -d $D ]; }

# a fake hub in a state folder of its own; the arguments are the knobs of hub.pl; sets HB (its pid), Z (its state folder)
hub() {
  local i
  D=$W/d; mkdir $D && DI=$(stat -f '%d:%i' "$D") || stopscene "no folder for the fake hub"
  export XDG_STATE_HOME=$D/state
  Z=$D/state/mcp-repo-relay/$K1; mkdir -p $Z
  [ -n "$ARGV0HUB" ] || ARGV0HUB=$W/mcp-repo-relay
  /bin/bash -c 'n=$1; shift; exec -a "$n" /usr/bin/perl "$@"' x $ARGV0HUB $R/fake/hub.pl $Z $K1 "$@" 2> $W/hub.err &
  HB=$!; kid $HB
  for i in {1..100}; do [ ! -s $Z/meta.json ] || break; /bin/sleep 0.05; done
}
# end the fake hub HB (a noted child of this shell), and say whether it was still there
hubend() { is "the hub still runs" endkid KILL $HB; wait $HB; }

# until `unfunction kill`: a kill is only written down. For the pids that must never get a signal (a group, everything):
# were the function that is tried wrong, nothing would be sent all the same
recordkill() { kill() { print -r -- "$*" >> $W/kills; }; }

# the scripts on the simulated docker: load <s2|leftover>, then items <number...>; the results go to $W
load() {
  local s=$1
  source $R/../report.zsh
  [ $s = s2 ] || B=$ROOT/bin
  source $R/../../$s/items.zsh
  OUT=$W/out
  # no build, and short times
  DEV=$R/fake/dev; build() { [ -x "$B/mcp-repo-relay" ] || { echo "[BAD] build bin/mcp-repo-relay first (scripts/build-darwin.sh)"; return 1; }; }
  T_LISTEN=3 T_EXIT=3 T_CLOSE=3 T_KILL=9 TRIES=1 DELAYS=(3.0) T_READY=20 T_REAP=5
}
# load again for another try in the same scene, with no knob set and no call noted
again() { local f; load $1; for f in $FK/knob/*(N) $FK/log(N) $FK/unpinned(N); do del $f; done; }
# the frame alone: items that the scene defines, no docker, nothing to clean up
frame() { load s2; ITEMS=("1 one" "2 two"); prepare() { :; }; finish() { :; }; item1() { rec 1 a pass; }; item2() { rec 2 a pass; }; }
# every docker call of the scripts named the context
pinned() { is "every docker call names the context" [ -z "$(grep -vx context $FK/unpinned)" ]; }
# the private trace of the last run is kept
tracekept() { local -a t; t=($W/out/m4-run.*/trace(N)); is "the trace is kept" [ ${#t} -eq 1 ]; }
# no work folder of leftover is left
nofolder() { local -a t; t=($W/mrr-m3.*(N)); is "no work folder is left" [ ${#t} -eq 0 ]; }
# ends with the exit status of main in MRC, and the rows in ROWS. main runs in this shell: kidnote wants its own children
items() {
  local a n
  [ ! -e $W/out ] || del $W/out
  a=(); for n in "$@"; do a+=(--only $n); done
  SERVER= WORK= X= S2= D=
  main $a > $W/main.out 2>&1; MRC=$?
  cd $W/cwd
  ROWS=$(cat $W/out/manual-results/*/result.tsv 2> /dev/null)
  sed "s|$W|W|g;s/^/    /" $W/main.out
}
# row <item> <scene> <verdict> [text in the observations]
row() {
  local l r=1; l=$(print -r -- "$ROWS" | awk -F '\t' -v i="$1" -v s="$2" '$1 == i && $2 == s')
  [[ "$l" == "$1"$'\t'"$2"$'\t'"$3"$'\t'* && "$l" == *"$4"* ]] && r=0
  is "#$1 $2 is $3 ${4:+($4)}" [ $r -eq 0 ]
}
# no container is left, no folder with evidence is left, and no path is in the results
simclean() {
  local c; c=($FK/c/*(N)); is "no container is left" [ ${#c} -eq 0 ]
  c=($W/out/m4-(s2|port|x).*(N)); is "no folder is left" [ ${#c} -eq 0 ]
  is "no path in the results" no grep -rqE '/|'"$USER" $W/out/manual-results/*/result.tsv
}
# the one work folder that the results tell as kept is in W, with the notes (it goes with W)
keptfolder() {
  local -a n
  n=(${(f)"$(print -r -- "$ROWS" | /usr/bin/perl -ne 'print "$1\n" if /\bfolder=(mrr-m3\.[A-Za-z0-9]{6})(?:\s|$)/')"})
  [ ${#n} -eq 1 ] && [ -s "$W/$n[1]/keys" ]
}
# every work folder of leftover was in W, with the state home, TMPDIR and HOME in the folder of this run
inside() { is "$1 work folder(s), in the folder of the scene" [ "$(grep -c . $W/dnew.ok)" = $1 ]; }

case "$1" in
m1-create-other) port; echo daemon-B > $FK/id; show n portrun; is "no docker run" no calls '^docker run'; log ;;
m1-create-same) port; show 0 portrun -e EXIT_AFTER=20; is "docker run" calls '^docker run'; is "cid file" [ -s $WORK/port.cid ]; log ;;
m1-remove-other) s2; print -n $ID1 > $S2/18.cid; echo daemon-B > $FK/id; show n s2rm 18; is "cid kept" [ -e $S2/18.cid ]; is "no docker rm" no calls '^docker rm'; log ;;
m1-remove-switch) s2; print -n $ID1 > $S2/18.cid; echo "$ID1 n -" > $FK/ct; print -l daemon-A daemon-B > $FK/info.seq; show n s2rm 18; is "cid kept" [ -e $S2/18.cid ]; is "no docker ps" no calls '^docker ps'; log ;;
m1-ps-fail) s2; print -n $ID1 > $S2/18.cid; : > $FK/ps.fail; show n s2rm 18; is "cid kept" [ -e $S2/18.cid ]; log ;;
m1-row-left) s2; print -n $ID1 > $S2/18.cid; echo "$ID1 n -" > $FK/ct; : > $FK/rm.keep; show n s2rm 18; is "cid kept" [ -e $S2/18.cid ]; log ;;
m1-gone) s2; print -n $ID1 > $S2/18.cid; echo "$ID1 n -" > $FK/ct; show 0 s2rm 18; is "cid removed" [ ! -e $S2/18.cid ]; log ;;
m1-rm-fails-but-gone) s2; print -n $ID1 > $S2/18.cid; : > $FK/rm.keep; show 0 s2rm 18; is "cid removed" [ ! -e $S2/18.cid ]; log ;;
m1-bad-cid) s2; print -n abc > $S2/18.cid; show n s2rm 18; is "cid kept" [ -e $S2/18.cid ]; is "no docker rm" no calls '^docker rm'; show n s2rm 19; log ;;
m1-fghub-other) s1; mkdir $D/s; show 0 fgnew h31; echo daemon-B > $FK/id; show n fghub h31 srv; is "no hub" no calls '^relay hub'; is "no start mark" [ ! -e $D/s/h31.started ]; show n fgps h31; is "no docker ps" no calls '^docker ps'; log ;;
fghub-once) s1; mkdir $D/s; show 0 fgnew h31; show n fgnew h31; show 0 fghub h31 srv; show n fghub h31 srv; show n fghub h99 srv; is "one hub" [ "$(grep -c '^relay hub' $FK/log)" = 1 ]; k=$(cat $D/s/h31.key); echo "$ID2 n $k" > $FK/ct; show 0 fgid h31; show 0 fgps h31; is "id noted" grep -q "^daemon-A $k 1 $ID2\$" $D/ids ;;
m2-left-by-id) s1; echo "$ID1 n other" > $FK/ct; mkdir -p $D/state/mcp-repo-relay/$K1; : > $D/state/mcp-repo-relay/$K1/leftovers; show n dockerleft; show n dcleanup; kept; is "leftovers kept" [ -e $D/state/mcp-repo-relay/$K1/leftovers ]; log ;;
m2-left-by-key) s1; echo "$ID2 n $K1" > $FK/ct; show n dcleanup; kept ;;
m2-second-start-no-id) s1; echo "relay $K1" >> $D/keys; show n dcleanup; kept ;;
m2-other-daemon-id) s1; echo "daemon-B $K1 1 $ID1" > $D/ids; show n dcleanup; kept ;;
m2-no-ids) s1; del $D/ids; show n dcleanup; kept ;;
m2-switch-in-query) s1; print -l daemon-A daemon-A daemon-B > $FK/info.seq; show n dcleanup; kept; log ;;
m2-noteid) s1; del $D/ids; LK=$K1; show n noteid; echo "$ID1 n $K1" > $FK/ct; show 0 noteid; is "line" grep -qx "daemon-A $K1 1 $ID1" $D/ids; echo "$ID2 n $K1" >> $FK/ct; show n noteid; : > $FK/ps.fail; show n noteid; echo daemon-B > $FK/id; show n noteid; show n noteid ffffffffffffffff; is "one line" [ "$(wc -l < $D/ids | tr -d ' ')" = 1 ] ;;
all-good) s1; show 0 dcleanup; is "D removed" [ ! -e $D ]; log ;;
all-good-front) s1; mkdir $D/s; echo $F1 > $D/s/h31.key; echo "front $F1" >> $D/keys; echo "daemon-A $F1 1 $ID2" >> $D/ids; show 0 dcleanup; is "D removed" [ ! -e $D ]; log ;;
m3-pid-write-fails)
  s1
  # the append of the pid fails: the file of the notes becomes read-only after "starting"
  del $D/ids; echo "ok    state directory p30: \"$D/state/mcp-repo-relay/$K1\"" > $FK/doctor.out
  eval "real_$(functions exkey)"
  : > $D/bg
  bg_starting() { print starting > $D/bg; chmod 400 $D/bg; }
  # bgp30 itself: "starting" goes in, then the file is locked by the fake sleep's shell before the pid is written
  exkey() { real_exkey "$@" && : > $D/bg; }
  functions[bgp30]=${functions[bgp30]/RP=\$!/RP=\$!; chmod 400 \$D/bg}
  show n bgp30
  echo "daemon-A $K1 1 $ID1" > $D/ids; print -l "relay $K1" > $D/keys
  wait
  show n dcleanup; kept; is "no stop" no calls '^relay stop' ;;
m3-starting-write-fails) s1; echo "ok    state directory p30: \"$D/state/mcp-repo-relay/$K1\"" > $FK/doctor.out; : > $D/bg; chmod 400 $D/bg; show n bgp30; is "no relay" no calls '^relay p30' ;;
m3-ps-fails) s1; /bin/sleep 0 & p=$!; wait $p; print -l starting "pid $p" > $D/bg; path=($R/fake/psfail $path); rehash; show n dcleanup; kept; is "no stop" no calls '^relay stop' ;;
m3-bg-no-newline) s1; print -l starting > $D/bg; print -n "pid 99999999" >> $D/bg; show n dcleanup; kept; is "no stop" no calls '^relay stop' ;;
m3-bg-empty) s1; : > $D/bg; show n dcleanup; kept ;;
m3-bg-unreadable-line) s1; print -l starting "pid x" > $D/bg; show n dcleanup; kept ;;
m3-keys-no-newline) s1; print -n "relay $K1" > $D/keys; show n dcleanup; kept ;;
m3-ids-no-newline) s1; print -n "daemon-A $K1 1 $ID1" > $D/ids; show n dcleanup; kept ;;
m3-keys-none) s1; : > $D/keys; show n dcleanup; kept; echo "front $F1" > $D/keys; show n dockerleft ;;
m3-keys-unreadable) s1; chmod 000 $D/keys; show n dcleanup; kept; chmod 600 $D/keys ;;
m3-no-state-folder) s1; del $D/state/mcp-repo-relay/$K1; show n dcleanup; kept; del $D/state/mcp-repo-relay; show n dcleanup; kept ;;
m3-extra-state-folder) s1; mkdir $D/state/mcp-repo-relay/ffffffffffffffff; show n dcleanup; kept ;;
m3-front-no-file) s1; echo "front $F1" >> $D/keys; echo "daemon-A $F1 1 $ID2" >> $D/ids; show n dcleanup; kept; mkdir $D/s; show n dcleanup; kept ;;
m3-bg-wait) s1; echo "ok    state directory p30: \"$D/state/mcp-repo-relay/$K1\"" > $FK/doctor.out; : > $D/keys; del $D/ids; bgp30 > $W/bgout; cat $W/bgout; echo "$ID1 n $K1" > $FK/ct; show 0 noteid; del $FK/ct; show 0 dcleanup; is "D removed" [ ! -e $D ]; is "relay ended before stop" [ -z "$(ps -p $RP -o pid=)" ]; log ;;
m3-bg-still-runs) s1; export SHORT=8; echo "ok    state directory p30: \"$D/state/mcp-repo-relay/$K1\"" > $FK/doctor.out; : > $D/keys; bgp30; path=(${path:#*shortsleep}); show n zsh -f $R/other.zsh $D $DI; kept; is "no stop" no calls '^relay stop'; wait ;;
m4-other-state-home) s1; export XDG_STATE_HOME=$W/elsewhere; show n dcleanup; kept; is "no call at all" [ ! -e $FK/log ]; show n cleanup; is "no call at all" [ ! -e $FK/log ] ;;
m4-other-folder) s1; DI=1:1; show n dcleanup; kept; is "no call at all" [ ! -e $FK/log ]; DI=; show n dcleanup; D=d; show n dcleanup; D=; show n dcleanup; is "no call at all" [ ! -e $FK/log ] ;;
m4-link)
  s1; move $D $W/real; ln -s $W/real $D; show n dcleanup; is "no call at all" [ ! -e $FK/log ]; is "what the link points to is kept" [ -s $W/real/daemon -a -d $W/real/obs ]
  del $D; move $W/real $D; del $D/obs
  # the folder that the link points to is a decoy in W, never a shared one
  mkdir $W/decoy; echo decoy > $W/decoy/mark; ln -s $W/decoy $D/obs; show n dcleanup; show n cleanup; is "no call at all" [ ! -e $FK/log ]; kept; is "the decoy is kept" [ "$(cat $W/decoy/mark)" = decoy ]; is "nothing was put into it" [ "$(ls -A $W/decoy)" = mark ] ;;
m4-stop-fails) s1; echo 6 > $FK/stop.rc; show n dcleanup; kept; is "one stop" [ "$(grep -c '^relay stop' $FK/log)" = 1 ]; is "no docker" no calls '^docker' ;;
s4-doctor-fails) s1; echo 2 > $FK/doctor.rc; show n dsend; is "no relay" no calls '^relay srv'; is "no new key" [ "$(wc -l < $D/keys | tr -d ' ')" = 1 ] ;;
s4-two-keys) s1; echo "ok    state directory srv: \"$D/state/mcp-repo-relay/ffffffffffffffff\" (not created yet)" >> $FK/doctor.out; show n dsend; is "no relay" no calls '^relay srv' ;;
s4-no-key) s1; echo "ok    config srv" > $FK/doctor.out; show n dsend; is "no relay" no calls '^relay srv' ;;
s4-odd-line) s1; echo "error state directory of key x: \"p\": bad" >> $FK/doctor.out; show n dsend; is "no relay" no calls '^relay srv' ;;
s4-other-daemon) s1; echo daemon-B > $FK/id; show n dsend; is "no doctor, no relay" no calls '^relay' ;;
s4-note-fails) s1; chmod 400 $D/keys; show n dsend; is "no relay" no calls '^relay srv' ;;
s4-good) s1; echo "ok    state directory srv: \"$D/state/mcp-repo-relay/$K1\" (not created yet)" > $FK/doctor.out; show 0 dsend; is "relay" calls '^relay srv'; is "two key lines" [ "$(wc -l < $D/keys | tr -d ' ')" = 2 ] ;;
s3-grep-fails) path=($R/fake/grepfail $path); rehash; show n cnt mcp-repo-relay ;;
s3-ps-fails) path=($R/fake/psfail $path); rehash; show n cnt mcp-repo-relay ;;
s3-none) show 0 cnt no-such-program-here ;;
s3-one) show 0 cnt zsh ;;
s3-dcnt) export DOCKER_HOST=x; echo "$ID1 n $K1" > $FK/ct; show 0 dcnt $K1; show n dcnt xyz; show n dcnt ''; : > $FK/ps.fail; show n dcnt $K1; del $FK/ps.fail; typeset -r DOCKER_LOCK=1; show n dcnt $K1; is "two docker ps" [ "$(grep -c '^docker ps' $FK/log)" = 2 ]; is "with the context of the start" [ ! -e $FK/unpinned ] ;;
s5-portwait) port; print -n $ID1 > $WORK/port.cid; echo 127.0.0.1:65001 > $FK/port; portwait > $W/pw 2>&1; echo "rc=$? P=$P"; cat $W/pw; print -l 127.0.0.1:65001 '[::1]:65001' > $FK/port; show n portwait; is "P is unset" [ -z "$P" ]; echo 0.0.0.0:65001 > $FK/port; show n portwait; echo 127.0.0.1:99999 > $FK/port; show n portwait; echo daemon-B > $FK/id; show n portwait ;;
s5-timed) show 0 timed /usr/bin/false; show 0 timed /bin/sh -c 'kill -KILL $$'; show 0 timed /bin/sh -c 'exit 125'; show n timed $R/no-such-program; port; : > $FK/run.sig; show 0 portrun ;;
f4-wrong-folder)
  # each folder holds a well-formed id, but it is not the folder made here (another inode, no note, a link, gone)
  port; s2; X=$W/x; mkdir $X; XI=$(stat -f '%d:%i' $X)
  for d in $WORK $S2 $X; do for n in build port 18 iso; do print -n $ID1 > $d/$n.cid; done; done
  echo "$ID1 n -" > $FK/ct
  functions[real_cidof]=${functions[cidof]}
  cidof() { echo read >> $FK/cidof; real_cidof "$@"; }
  GW=$WI GS=$S2I GX=$XI
  for bad in 1:1 ''; do
    WI=$bad S2I=$bad XI=$bad
    show n portrm build; show n portrm port; show n portid port; show n s2rm 18; show n xrm iso
  done
  WI=$GW S2I=$GS XI=$GX
  move $WORK $W/work.real; ln -s $W/work.real $WORK; show n portrm build; show n portid build
  del $WORK; mkdir $WORK; print -n $ID1 > $WORK/build.cid; show n portrm build
  del $WORK; show n portrm build
  is "no docker call at all" [ ! -e $FK/log ]; is "no .cid file was read" [ ! -e $FK/cidof ]
  is "the ids are kept" [ -e $W/work.real/build.cid -a -e $S2/18.cid -a -e $X/iso.cid ]
  move $W/work.real $WORK; show 0 portid build; show 0 portrm build; is "the right folder: cid removed" [ ! -e $WORK/build.cid ]; is "the .cid file was read" [ -e $FK/cidof ]; log ;;
f5-ids-wrong-folder)
  # s2id and xid read no id in a folder that is not the one made here
  s2; X=$W/x; mkdir $X; XI=$(stat -f '%d:%i' $X)
  print -n $ID1 > $S2/18.cid; print -n $ID2 > $X/gms.cid
  functions[real_cidof]=${functions[cidof]}
  cidof() { echo read >> $FK/cidof; real_cidof "$@"; }
  GS=$S2I GX=$XI
  for bad in 1:1 ''; do S2I=$bad XI=$bad; show n s2id 18; show n xid gms; is "no id is printed" [ ! -s $W/out ]; done
  S2I=$GS XI=$GX
  move $S2 $W/s2.real; ln -s $W/s2.real $S2; move $X $W/x.real; ln -s $W/x.real $X; show n s2id 18; show n xid gms
  del $S2 $X; show n s2id 18; show n xid gms
  mkdir $S2 $X; print -n $ID1 > $S2/18.cid; print -n $ID2 > $X/gms.cid; show n s2id 18; show n xid gms
  is "no docker call at all" [ ! -e $FK/log ]; is "no .cid file was read" [ ! -e $FK/cidof ]
  del $S2 $X; move $W/s2.real $S2; move $W/x.real $X
  show 0 s2id 18; is "the id of 18" [ "$(cat $W/out)" = $ID1 ]; show 0 xid gms; is "the id of gms" [ "$(cat $W/out)" = $ID2 ]; show n s2id 19 ;;
f5-portrun-wrong-folder)
  port; GW=$WI
  for bad in 1:1 ''; do WI=$bad; show n portrun -e EXIT_AFTER=20; done
  WI=$GW; move $WORK $W/work.real; ln -s $W/work.real $WORK; show n portrun
  del $WORK; show n portrun; mkdir $WORK; show n portrun
  is "no docker call at all" [ ! -e $FK/log ]; is "no container" [ ! -e $FK/ct ]; is "no cid file" [ ! -e $WORK/port.cid -a ! -e $W/work.real/port.cid ]
  del $WORK; move $W/work.real $WORK; show 0 portrun; is "the right folder: docker run" calls '^docker run'; is "cid file" [ -s $WORK/port.cid ]; log ;;
f4-build-failed) port; show n portrm build; is "no docker rm" no calls '^docker rm'; is "WORK is kept" [ -d $WORK ]; log ;;
wrappers) port; X=$W/x; mkdir $X; XI=$(stat -f '%d:%i' $X); print -n $ID1 > $WORK/port.cid; print -n $ID2 > $X/iso.cid; show 0 portid port; show 0 xid iso; show n xid side; show 0 portrm port; show 0 xrm iso; show 0 stamped /usr/bin/true; is "both gone" [ ! -e $WORK/port.cid -a ! -e $X/iso.cid ]; log ;;
cleanup-exec) s1; show 0 cleanup; is "D removed" [ ! -e $D ]; log ;;
s6-folder) s2; show 0 nothingleft $S2 $S2I $S2N; show n nothingleft $W/fk $S2I $S2N; show n nothingleft $S2 '' $S2N; show n nothingleft $S2 $S2I ''; show n nothingleft '' '' $S2N; : > $S2/1.cid; show n nothingleft $S2 $S2I $S2N; del $S2/1.cid; echo "$ID1 $S2N-18 -" > $FK/ct; show n nothingleft $S2 $S2I $S2N; del $FK/ct; : > $FK/ps.fail; show n nothingleft $S2 $S2I $S2N; del $FK/ps.fail; print -l daemon-B > $FK/info.seq; show n nothingleft $S2 $S2I $S2N; ln -s $S2 $W/l; show n samef $W/l $S2I ;;
m6)
  /bin/sleep 30 & kid $!; /bin/sleep 0.2; kidnote sleep; a=$KP
  show 0 kidsig TERM; wait $a; echo "wait=$?"; show n kidsig KILL
  # empty, and what would be a group or everything: nothing is sent
  recordkill; for x in '' 0 1 -1 -5 "$a x"; do KP=$x KC=/bin/sleep KS=x; show n kidsig KILL; is "not one process" no onepid "$x"; done; is "nothing was sent" [ ! -e $W/kills ]; unfunction kill
  /bin/sleep 30 & b=$!; kid $b; kidnote op; echo "rc=$?"; show n kidsig KILL
  KP=$b; KC=/bin/sleep; KS="Mon Jan  1 00:00:00 2001"; show n kidsig KILL; is "b still runs" kill -0 $b
  KC=/bin/other; KS=$(ps -p $b -o lstart=); show n kidsig KILL; is "b still runs" kill -0 $b
  KC=/bin/sleep; show 0 kidsig KILL; wait $b; echo "wait=$?"
  KP=$$; show n kidsig KILL ;;

# --- the one rm -rf of the scripts, and the guards of the scenes themselves ---
rmtree)
  mkdir -p $W/m4-s2.abcdef/x $W/decoy; echo decoy > $W/decoy/mark; t=$W/m4-s2.abcdef; i=$(stat -f '%d:%i' $t); p='m4-s2.??????'
  ln -s $W/decoy $t/link; ln -s $t $W/m4-s2.linked
  for x in '' m4-s2.abcdef $t/ $W//m4-s2.abcdef $W/./m4-s2.abcdef $W/decoy/../m4-s2.abcdef $W/m4-s2.linked $W/decoy $W/m4-s2.nobody; do show n rmtree "$x" $i $p; done
  show n rmtree $t '' $p; show n rmtree $t 1:1 $p; show n rmtree $t $i ''; show n rmtree $t $i 'mrr-m3.??????'; show n rmtree
  is "the folder is kept" [ -d $t/x ]; show 0 rmtree $t $i $p; is "the folder is gone" [ ! -e $t ]; is "the decoy behind its link is kept" [ "$(cat $W/decoy/mark)" = decoy ] ;;
guards)
  # del and move end the scene (here: a subshell) when the path is not in W, and touch nothing
  mkdir $W/a $BASE/t/decoy; echo decoy > $BASE/t/decoy/mark; ln -s $BASE/t/decoy $W/a/out
  tryd() { ( del "$@" ) > $W/out 2>&1; [ $? -eq 97 ] && grep -q '^.BAD. ' $W/out; }
  trym() { ( move "$@" ) > $W/out 2>&1; [ $? -eq 97 ]; }
  # (every path here is in the folder of this run, so that a del that is wrong does no harm either)
  is "no path" tryd; for x in '' a $W $W/ $W/..$BASE/t/decoy $BASE/t/decoy/mark $W/a/out/mark $W/a/../../t/decoy $W/nothing; do is "del refuses: ${x/$BASE/BASE}" tryd "$x"; done
  is "move refuses to go out" trym $W/a $BASE/t/x; is "move refuses to bring in" trym $BASE/t/decoy $W/x; is "move does not replace" trym $W/a $W/fk
  is "another inode" eval '( WINODE=1:1; del $W/a ) > $W/out; [ $? -eq 97 ]'; is "no mark" eval '( MARK=mark-0; del $W/a ) > $W/out; [ $? -eq 97 ]'
  is "all is kept" [ "$(cat $BASE/t/decoy/mark)" = decoy -a -d $W/a ]
  del $W/a/out; is "the link is gone, the decoy is kept" [ ! -e $W/a/out -a -s $BASE/t/decoy/mark ]
  /bin/sleep 30 & v=$!; recordkill; for x in '' 0 1 -1 -$v $v $$; do is "no signal" no endkid KILL "$x"; done; is "nothing was sent" [ ! -e $W/kills ]; unfunction kill; kid $v; is "a noted child" endkid KILL $v; wait $v; is "nothing to an ended one" no endkid KILL $v ;;
forget) s1; : > $D/state/mcp-repo-relay/$K1/leftovers; show n forget ''; show n forget ../$K1; DI0=$DI DI=1:1; show n forget $K1; DI=$DI0; is "kept" [ -e $D/state/mcp-repo-relay/$K1/leftovers ]; show 0 forget $K1; is "gone" [ ! -e $D/state/mcp-repo-relay/$K1/leftovers ]; show n forget $K1 ;;
guarded)
  # what stops or removes takes one complete id only
  load s2; S2N=mrr-s2-x S2D=daemon-A TRACE=$W/trace
  for c in rm stop kill; do for x in '' abc mrr-s2-x-17 "$ID1 "; do show n guarded $c "$x"; done; show n guarded $c; done; show n guarded stop $S2N-none; S2N=; show n guarded rm -f -none
  S2N=mrr-s2-x
  # exactly the forms that the items use: a complete id at the end is not enough
  for x in "rm $ID1" "rm -f $ID2 $ID1" "rm -v $ID1" "rm -f -v $ID1" "stop $ID1" "stop -t 1 $ID2 $ID1" "stop -t x $ID1" "stop -s 9 $ID1" "kill -s KILL $ID1" "kill $ID2 $ID1" "kill $S2N-none" "image rm $ID1" "system prune" "context use $ID1" "run $ID1" ""; do show n guarded ${=x}; show n guardedstamp ${=x}; done
  is "nothing reached docker" [ ! -e $FK/log ]; WORK=$W; show 0 guarded rm -f $S2N-none; show 0 guarded rm -f $ID1; show 0 guarded stop -t 1 $ID1; show 0 guardedstamp kill $ID1; is "with its time" grep -q '^sent=' $W/sent ;;

# --- evidence, folders and notes that are not what they should be ---
cid-link)
  # a .cid file that was replaced by a link (or a folder): its id is not used
  s2; print -n $ID1 > $W/real.cid; ln -s $W/real.cid $S2/18.cid; mkdir $S2/19.cid; echo "$ID1 n -" > $FK/ct
  show n s2id 18; show n s2rm 18; show n s2rm 19; is "no docker rm" no calls '^docker rm'; is "all is kept" [ -L $S2/18.cid -a -s $W/real.cid -a -d $S2/19.cid ] ;;
samef-forms) s2; for x in '' s2 $S2/ $W//s2 $W/./s2 $W/fk/../s2; do show n samef "$x" $S2I; done; show 0 samef $S2 $S2I ;;
switch-after-ps) s2; print -n $ID1 > $S2/18.cid; print -l daemon-A daemon-A daemon-B > $FK/info.seq; show n s2rm 18; is "docker ps was asked" calls '^docker ps'; is "the cid is kept" [ -s $S2/18.cid ] ;;
forget-link)
  s1; k=$D/state/mcp-repo-relay/$K1; echo decoy > $W/l; ln -s $W/l $k/leftovers; show n forget $K1; is "the link is kept" [ -L $k/leftovers ]; del $k/leftovers
  move $k $W/k; ln -s $W/k $k; echo decoy > $W/k/leftovers; show n forget $K1; is "kept behind a link" [ -s $W/k/leftovers ]; del $k; move $W/k $k
  move $D/state/mcp-repo-relay $W/m; ln -s $W/m $D/state/mcp-repo-relay; show n forget $K1; show n dcleanup; is "kept behind a link above" [ -s $W/m/$K1/leftovers ]; is "no relay call" no calls '^relay' ;;
exkey-fresh)
  # a container that has the key before the start: not started, and the start is not noted (so nothing is removed for it)
  s1; echo "$ID2 n $K1" > $FK/ct; show n exkey srv fresh; show n relayhold 1; is "no relay" no calls '^relay srv'; is "no new start is noted" [ "$(grep -c . $D/keys)" = 1 -a ! -e $D/bg ]
  del $FK/ct; : > $FK/ps.fail; show n exkey srv fresh; del $FK/ps.fail; print -l daemon-A daemon-A daemon-B > $FK/info.seq; show n exkey srv fresh; is "still no new start" [ "$(grep -c . $D/keys)" = 1 ]; show 0 exkey srv fresh; is "noted" [ "$(grep -c . $D/keys)" = 2 ] ;;
context-switched) s1; show 0 ctxsame; echo other > $FK/context; show n ctxsame; show n relayhold 1; is "no relay" no calls '^relay srv'; is "before dockerstart docker only fails" [ "$is_default" = /usr/bin/false ]
  # it changes later: while the key is looked at (then no start is noted), and right before the relay is started
  del $FK/context; print -l fake other > $FK/context.seq; show n relayhold 1; is "no new start is noted" [ "$(grep -c . $D/keys)" = 1 ]
  print -l fake fake other > $FK/context.seq; show n relayhold 1; is "no relay" no calls '^relay srv'; is "no relay is noted" [ ! -e $D/bg ] ;;
mark)
  # the marks that tell something to end: never through a link, never in another folder, and nothing is cut off
  s1; echo decoy > $W/l; mkdir $W/decoy; echo decoy > $W/decoy/stop
  show 0 mark $D $DI end.1; is "an empty file" [ -f $D/end.1 -a ! -s $D/end.1 ]; show 0 mark $D $DI end.1; show 0 mark $D $DI obs/stop; echo x > $D/end.2; show 0 mark $D $DI end.2; is "not cut off" [ "$(cat $D/end.2)" = x ]
  ln -s $W/l $D/end.3; show n mark $D $DI end.3; show n relayend 3; ln -s $W/none $D/end.4; show n mark $D $DI end.4; is "nothing was made behind the link" [ ! -e $W/none ]; mkdir $D/end.5; show n mark $D $DI end.5
  for x in '' obs obs/ ../l /end end.1/x obs/../end 'end 1' "$W/l"; do show n mark $D $DI "$x"; done; show n mark $D 1:1 end; show n mark $D '' end; show n mark '' $DI end; is "no mark" [ ! -e $D/end ]
  del $D/obs/stop; ln -s $W/l $D/obs/stop; show n cleanup; kept; del $D/obs; ln -s $W/decoy $D/obs; show n mark $D $DI obs/stop
  # the clean-up of s2 with a replaced mark
  load s2; owninit; RES=$W TRACE=$W/trace; X=$W/x XN=x; mkdir $X; XI=$(stat -f '%d:%i' $X); ln -s $W/l $X/end; finish > /dev/null; is "the link is kept" [ -L $X/end ]
  is "the decoys are kept" [ "$(cat $W/l $W/decoy/stop | tr '\n' ,)" = decoy,decoy, ] ;;
relay-hangs)
  # a relay that does not end when its stdin does: the wait has an end, and the evidence is kept
  s1; B=$W/b; mkdir $B; print -r -- '#!/bin/bash
case "$1" in srv) exec /bin/sleep 30 ;; *) exec "'"$R"'/fake/relay/mcp-repo-relay" "$@" ;; esac' > $B/mcp-repo-relay; chmod 755 $B/mcp-repo-relay
  relayhold 1 > $W/out0; is "started" [ $? -eq 0 ]; kid $RP; T_RELAY=1 T_BG=1 t=$SECONDS; relayend 1 > $W/out0; is "124" [ $? -eq 124 ]
  show n dcleanup; is "both waits ended" [ $((SECONDS - t)) -lt 10 ]; is "it is told" grep -q 'still runs: wait' $W/out; kept; is "the notes are kept" [ -s $D/bg -a -s $D/keys ]; is "no stop" no calls '^relay stop'; is "the relay got no signal" endkid KILL $RP; wait $RP ;;
noteid-name)
  s1; del $D/ids; n=mcp-repo-relay-srv-0123abcd; echo "$ID1 $n $K1" > $FK/ct
  show n noteid $K1 ''; show n noteid $K1 mcp-repo-relay-srv-ffffffff; is "nothing is noted" [ ! -e $D/ids ]; show 0 noteid $K1 $n
  echo "relay $K1" >> $D/keys; show n noteid $K1 $n; is "one id for one start" [ "$(grep -c . $D/ids)" = 1 ]; echo "$ID2 $n $K1" > $FK/ct; show 0 noteid $K1 $n ;;
leftrm-notes)
  # one note that is not right: nothing at all is removed
  load leftover; s1; n=mcp-repo-relay-srv-0123abcd; print -l "$ID1 $n $K1" "$ID2 $n $K1" > $FK/ct; print -l "relay $K1" "relay $K1" > $D/keys; good="daemon-A $K1 1 $ID1"
  for x in "daemon-B $K1 2 $ID2" "daemon-A $K1 3 $ID2" "daemon-A $K1 0 $ID2" "daemon-A $K1 1 $ID2" "daemon-A $K1 2 $ID1" "daemon-A ffffffffffffffff 1 $ID2" "daemon-A $K1 2 abc" "daemon-A $K1 2 $ID2 x"; do print -l "$good" "$x" > $D/ids; show n leftrm; done
  print -l "$good" > $D/ids; print -n "daemon-A $K1 2 $ID2" >> $D/ids; show n leftrm; echo "relay x" >> $D/keys; print -l "$good" > $D/ids; show n leftrm; print -l "relay $K1" "relay $K1" > $D/keys; show n leftrm; is "a start without an id is told" grep -q 'a noted start has no id' $W/out; is "nothing was removed" no calls '^docker rm'
  # the file changes after it was checked: only what was checked is removed
  functions[real_notesok]=${functions[notesok]}; notesok() { real_notesok && echo "daemon-A $K1 1 $ID2" > $D/ids; }
  echo "relay $K1" > $D/keys; show 0 leftrm; is "the one that was checked" calls "^docker rm -f $ID1\$"; is "not the later one" no calls "^docker rm -f $ID2"; functions[notesok]=${functions[real_notesok]}; del $FK/log
  print -l "relay $K1" "relay $K1" > $D/keys; print -l "$good" "daemon-A $K1 2 $ID2" > $D/ids; print -l "$ID1 $n $K1" "$ID2 other $K1" > $FK/ct; show 0 leftrm; is "the one with the name of the hub" calls "^docker rm -f $ID1\$"; is "not the other one" no calls "^docker rm -f $ID2" ;;
confined)
  # the fakes write only in the folder of the scene (here: tried on a path in the folder of this run)
  show n docker run --cidfile $BASE/t/x.cid; show n docker run --cidfile $W/../t/x.cid; show n $R/fake/dev go build -o $BASE/t/relay; show n $R/fake/dev go build -o relay; show n /usr/bin/perl $R/fake/hub.pl $W/d $K1 lock=$BASE/t/x.lock
  is "nothing was written" [ ! -e $BASE/t/x.cid -a ! -e $BASE/t/relay -a ! -e $BASE/t/x.lock ]
  # nor through a link, also when it stays in there: the folder, the file, and the files that they rename
  mkdir $W/d $W/decoy; echo decoy > $W/l; ln -s $W/decoy $W/ld; show n docker run --cidfile $W/ld/x.cid; show n $R/fake/dev go build -o $W/ld/relay; show n /usr/bin/perl $R/fake/hub.pl $W/ld $K1; show n /usr/bin/perl $R/fake/hub.pl $W/d $K1 lock=$W/ld/x.lock
  ln -s $W/l $W/d/meta.tmp; show n /usr/bin/perl $R/fake/hub.pl $W/d $K1; ln -s $W/l $W/d/x; show n docker run --cidfile $W/d/x; show n $R/fake/dev go build -o $W/d/x; ln -s $W/l $FK/ct.tmp; show n docker ps
  is "nothing was written there" [ -z "$(ls -A $W/decoy)" -a "$(cat $W/l)" = decoy ] ;;

# --- the boxes: every start is noted before it is tried ---
box-good) OUT=$W/bin; S2D=daemon-A; show 0 boxnew s2; show 0 ready s2 17; is "never pull" [ "$RUN[1] $RUN[2]" = "--pull never" ]; docker run -d $RUN golang x; show 0 idwait s2 17 1; show n ready s2 17; is "a refusal leaves no options" [ ${#RUN} -eq 0 ]; show 0 gone s2 17; is "the try is closed" [ -z "$TRY[s2/17]" ]; f=$S2; show 0 boxend s2; is "the folder is gone" [ ! -e $f ]; log ;;
box-no-id) OUT=$W/bin; S2D=daemon-A; boxnew s2; : > $FK/run.fail; ready s2 17; docker run -d $RUN golang x; show n idwait s2 17 1; show n gone s2 17; show n boxend s2; is "the folder is kept" [ -d $S2 ]; is "nothing is removed" no calls '^docker rm'; is "the try is open" [ "$TRY[s2/17]" = open ]; log ;;
box-other-daemon) OUT=$W/bin; S2D=daemon-A; boxnew x; ready x iso; docker run -d $RUN golang x; echo daemon-B > $FK/id; show n ready x gms; is "no options" [ ${#RUN} -eq 0 ]; show n gone x iso; show n boxend x; is "the folder is kept" [ -s $X/iso.cid ]; is "nothing is removed" no calls '^docker rm' ;;
box-left-by-name) OUT=$W/bin; S2D=daemon-A; boxnew port; echo "$ID1 mrr-port-$PN -" > $FK/ct; show n boxend port; is "the folder is kept" [ -d $WORK ]; is "nothing is removed" no calls '^docker rm' ;;
box-other-folder) OUT=$W/bin; S2D=daemon-A; boxnew s2; S2I=1:1; show n ready s2 17; is "no options" [ ${#RUN} -eq 0 ]; S2I=; show n ready s2 17; show n ready nobox 17; is "no docker call" [ ! -e $FK/log ] ;;

# --- the hub that is killed ---
k-good) hub; show 0 notehub $K1 $(($(date +%s) - 5)); is "the pid" [ "$HP" = $HB ]; show 0 hubcheck; show 0 killhub; wait $HB; is "SIGKILL ended it" [ $? -eq 137 ] ;;
k-nothing-noted) hub; show n killhub; show n notehub; show n notehub $K1; show n notehub ffffffffffffffff 0; show n killhub; hubend ;;
k-started-before) hub; show n notehub $K1 $(($(date +%s) + 60)); show n killhub; hubend ;;
k-pid-of-another)
  # meta.json names a process that is not the hub: it must live on
  /bin/sleep 60 & v=$!; kid $v; hub metapid=$v; show 0 notehub $K1 0; is "the pid of the other" [ "$HP" = $v ]; show n killhub; is "the other lives" endkid TERM $v; wait $v; hubend ;;
k-meta-changed) hub; notehub $K1 0; sed "s/\"hub_pid\": .*/\"hub_pid\": 1/" $Z/meta.json > $W/m; cp $W/m $Z/meta.json; show n killhub; hubend ;;
k-health-key) hub key=ffffffffffffffff; notehub $K1 0; show n killhub; hubend ;;
k-health-pid) hub pid=1; notehub $K1 0; show n killhub; hubend ;;
k-health-status) hub code=503; notehub $K1 0; show n killhub; hubend ;;
k-second-check) hub bad_after=1; notehub $K1 0; show n killhub; is "it was the second" grep -q 'the second time' $W/out; hubend ;;
k-other-lock) hub lock=$W/other.lock; : > $Z/hub.lock; notehub $K1 0; show n killhub; hubend ;;
k-other-program) ARGV0HUB=$W/not-the-relay; hub; notehub $K1 0; show n killhub; hubend ;;
k-other-start) hub; notehub $K1 0; HS="Mon Jan  1 00:00:00 2001"; show n killhub; hubend ;;
k-other-state-home) hub; notehub $K1 0; export XDG_STATE_HOME=$W/elsewhere; show n killhub; export XDG_STATE_HOME=$D/state; DI=1:1; show n killhub; DI=; show n killhub; hubend ;;

# --- the frame: what gets into the results, the arguments, the DOCKER_ variables ---
r-values)
  source $R/../report.zsh; NAME=t; RES=$W; WK=$W; TRACE=$W/trace; typeset -A COUNT; : > $W/result.tsv
  rec 1 a pass "x=1.5" "y=/Users/me/x" "z=a b" "bad key=1" "e=" > /dev/null; is "only short words" [ "$(tail -n 1 $W/result.tsv)" = $'1\ta\tpass\tx=1.5 y=odd z=odd odd=1 e=none' ]
  rec 1 b maybe > /dev/null; is "an odd verdict is a failure" grep -q $'^1\tb\tfail\tverdict=odd$' $W/result.tsv
  ck one true; ck two false; ck three not true; ckrow 1 c > /dev/null; is "ckrow fails" [ $? -ne 0 ]; is "the names of the failed" grep -q $'^1\tc\tfail\tnot_as_expected=two,three$' $W/result.tsv
  ck one true; show 0 ckrow 1 d; is "nothing is carried over" grep -q $'^1\td\tpass\t$' $W/result.tsv
  is "lines" [ "$(lines $'a\nab\nb') $(lines $'a\nab\nb' 'a*') $(lines '')" = "3 2 0" ]
  is "preset image" [ -n "$(presetimage)" ]; is "preset tools" [ "$(presettools | tr , '\n' | grep -c .)" -eq 16 ] ;;
r-arguments)
  for n in s2 pre-s1 leftover; do
    c=$R/../../$n/run.zsh
    show 0 /bin/zsh -f $c --help; show 0 /bin/zsh -f $c --list; show n /bin/zsh -f $c --only 99; show n /bin/zsh -f $c --only; show n /bin/zsh -f $c --yes
  done
  is "no docker call" [ ! -e $FK/log ] ;;
r-environment)
  # what a caller has set does not come in: a script that starts as the run.zsh do prints its environment
  print -r -- 'source "'"$R"'/../narrow.zsh" && narrow "${0:A}" "$@" || exit 2
shift
print -r -- "args=$1|$2|$#"
/usr/bin/env' > $W/probe.zsh
  X=$W/decoy D=$W S2=$W WORK=$W DK=x DOCKER_HOST=x DOCKER_CONTEXT=y GIT_DIR=$W GIT_WORK_TREE=$W XDG_STATE_HOME=$W LC_ALL=ja_JP.UTF-8 /bin/zsh -f $W/probe.zsh a 'b c' > $W/env 2> $W/enverr; is "exit 0" [ $? -eq 0 ]
  is "the arguments" grep -qxF 'args=a|b c|2' $W/env
  is "no other name" [ -z "$(sed -n 's/^\([A-Za-z_][A-Za-z0-9_]*\)=.*/\1/p' $W/env | grep -vxE 'args|PATH|HOME|TMPDIR|USER|LANG|LC_ALL|PWD|OLDPWD|SHLVL|LOGNAME|_')" ]
  is "PATH" grep -qxF "PATH=/usr/bin:/bin:/usr/sbin:/sbin:$FIRST" $W/env; is "HOME" grep -qxF "HOME=$HOME" $W/env; is "LC_ALL" grep -qx LC_ALL=C $W/env
  is "the DOCKER_ variables are told" grep -q '^note: 2 DOCKER_ variable' $W/enverr
  show n /bin/zsh -f $W/probe.zsh --narrowed a; is "nothing was run" no grep -q args= $W/out
  ( cd $FIRST && PATH=.:/usr/bin:/bin /bin/zsh -f $W/probe.zsh a > $W/env 2>&1 ); is "a relative docker: exit 2" [ $? -eq 2 ] ;;
r-write-fails)
  # results that could not be written are told, whatever comes after, and the trace is kept
  frame; item1() { rec 1 a pass; chmod 400 $RES/result.tsv; rec 1 b pass; chmod 600 $RES/result.tsv; }; items 1 2; is "exit 4" [ $MRC -eq 4 ]; row 2 a pass; is "the summary tells it" grep -q '^NOT WHOLE' $W/out/manual-results/*/summary.txt; tracekept
  frame; item1() { rec 1 a pass; mkdir $RES/summary.txt; }; items 1; is "no summary: exit 4" [ $MRC -eq 4 ]; tracekept
  frame; item1() { rec 1 a pass; print -n > $RES/result.tsv; }; items 1; is "rows are gone: exit 4" [ $MRC -eq 4 ]; tracekept
  # every part of the summary: its rows cannot be read, or are not all there; the time; and what is read back is not whole
  notwhole() { is "$1: exit 4" [ $MRC -eq 4 ]; is "the summary tells it" grep -q '^NOT WHOLE' $W/out/manual-results/*/summary.txt; tracekept; }
  frame; awk() { [[ "$*" != *'"pass"'* ]] || return 2; command awk "$@"; }; items 1; unfunction awk; notwhole "awk fails"
  frame; item1() { rec 1 a fail; }; awk() { [[ "$*" != *'"pass"'* ]] || return 0; command awk "$@"; }; items 1; unfunction awk; notwhole "a row is not there"
  frame; date() { [[ "$*" != *%Y-%m-%dT* ]] || return 1; command date "$@"; }; items 1; unfunction date; notwhole "no time"
  frame; cat() { [[ "$1" != */summary.txt ]] || { command cat "$@" | sed 1d; return; }; command cat "$@"; }; items 1; unfunction cat; is "the first line is not there: exit 4" [ $MRC -eq 4 ]; tracekept
  frame; items 1 2; is "and else exit 0" [ $MRC -eq 0 ] ;;
r-carry-over) frame; item1() { ck x false; }; items 1 2; is "exit 0" [ $MRC -eq 0 ]; row 2 a pass; frame; item1() { ck x false; rec 1 a not-run stage=x; ckrow 1 b; }; items 1; row 1 b pass ;;
r-held)
  # a signal while something is started waits until its notes are written
  frame; HELD=1 PENDING=; on_signal > $W/out0; is "it waits" [ "$PENDING" = 1 -a ! -s $W/out0 ]; reap() { :; }; report_end() { echo reported; }; ( unheld > $W/out0 ); is "exit 130 after it" [ $? -eq 130 ]; is "with the report" grep -qx reported $W/out0; PENDING=; show 0 unheld ;;
r-reap)
  frame; owninit; RES=$W TRACE=$W/trace T_REAP=1; /usr/bin/perl $R/../tools.pl hold > $W/hold & h=$!; kid $h; helper; /bin/sleep 30 & v=$!; kid $v; child; /bin/sleep 0.3
  reap > $W/out0; is "the helper has ended" no running $h; is "the other child gets no signal" running $v; is "it is told" grep -q $'^cleanup\tchildren\tunresolved\tstill_running=1$' $W/result.tsv; endkid KILL $v; wait $v ;;
r-inherited)
  # owner variables that somebody else set: main starts with empty ones, and nothing is written into the folders that they name
  frame; functions[item1]='rec 1 a pass'; source $R/../../s2/items.zsh; ITEMS=("1 one"); prepare() { :; }; mkdir $W/decoy; i=$(stat -f '%d:%i' $W/decoy)
  export X=$W/decoy XI=$i XN=x S2=$W/decoy S2I=$i S2N=x WORK=$W/decoy WI=$i PN=x D=$W/decoy DI=$i S2D=daemon-A; typeset -gA TRY; TRY[x/iso]=open
  main --only 1 > $W/main.out 2>&1; is "exit 0" [ $? -eq 0 ]; is "the decoy is empty" [ -z "$(ls -A $W/decoy)" ]; is "no docker call" [ ! -e $FK/log ]
  # and a folder that is not the one noted gets no mark file
  owninit; RES=$W TRACE=$W/trace X=$W/decoy XI=1:1 XN=x; finish > /dev/null; is "no mark file" [ -z "$(ls -A $W/decoy)" ] ;;
tools-port)
  # byte for byte as parseDockerPort in internal/upstream/docker.go
  pf() { print -rn -- "$1" > $W/p; tool portform $W/p; }
  is "one line" [ "$(pf $'127.0.0.1:65001\n')" = "loopback 65001 1 0" ]; is "empty" [ "$(pf '')" = "empty - 0 0" ]
  for x in '127.0.0.1:65001' $'127.0.0.1:65001\n\n' $'127.0.0.1:65001\r\n' $'\n127.0.0.1:65001\n' $'127.0.0.1:065001\n' $'127.0.0.1:0\n' $'127.0.0.1:65536\n' $'0.0.0.0:65001\n' $' 127.0.0.1:65001\n' $'\n'; do is "other: ${(qqqq)x}" [ "${$(pf "$x")%% *}" = other ]; done
  is "IPv6" [ "$(pf $'127.0.0.1:65001\n[::1]:65001\n')" = "other - 2 1" ]; show n tool portform $W/none ;;
tools-times)
  is "RFC 3339" [ "$(tool epoch 2026-01-02T03:04:05.5Z)" = 1767323045.500000 ]; is "with an offset" [ "$(tool epoch 2026-01-02T12:04:05+09:00)" = 1767323045.000000 ]
  is "lstart" [ "$(TZ=UTC tool epoch 'Fri Jan  2 03:04:05 2026')" = 1767323045.000000 ]; show n tool epoch 'x'; show n tool epoch '' ;;
tools-answers)
  print -r -- '{"jsonrpc":"2.0","id":1,"result":{"protocolVersion":"x"}}
{"jsonrpc":"2.0","id":2,"result":{"tools":[{"name":"b"},{"name":"a"}]}}' > $W/a; print -r -- '{"jsonrpc":"2.0","id":1,"error":{}}' > $W/b
  is "initialize" [ "$(tool initialized $W/a) $(tool initialized $W/b)" = "ok no" ]; is "tools" [ "$(tool toolnames $W/a | tr '\n' ,)" = a,b, ]; show n tool toolnames $W/b
  print -r -- '{"a":{"b":7}}' > $W/c; is "a field" [ "$(tool json $W/c a b)" = 7 ]; show n tool json $W/c a; show n tool json $W/c z ;;

# --- s2 on the simulated docker ---
sim-s2-exits) load s2; items 17 18 19 22 23 24 25 26 27 28; is "exit 0" [ $MRC -eq 0 ]; for x in "17 no-such-name" "17 after-stop" "18 cli-killed" "19 stop" "19 rm" "22 name" "22 digest" "23 no-container" "23 running" "24 set" "24 unset" "25 ignores-term" "25 handles-term" "26 stop-and-rm-at-3.0" "26 rm-only-at-3.0" "27 try-1" "28 bindings" "all op-not-called"; do row ${=x} pass; done; pinned; simclean ;;
sim-s2-port) load s2; items 20 21 32; is "exit 0" [ $MRC -eq 0 ]; for x in "20 before-listen" "21 listen-127.0.0.1" "21 listen-0.0.0.0" "32 port-held" "32 publish-a-held-port"; do row ${=x} pass; done; row 32 port-held pass owner=seen; pinned; simclean ;;
sim-s2-33) load s2; items 33; is "exit 0" [ $MRC -eq 0 ]; for x in a-kill b-ends-by-itself c-stop d-only-the-listener-closes; do row 33 $x-1 pass free_minus_end_ms=; done; pinned; simclean ;;
sim-s2-38) load s2; items 38; is "exit 0" [ $MRC -eq 0 ]; row 38 image pass; row 38 isolation pass curl_exit=7; row 38 tools pass "tools=16 wanted=16"; row 38 hub-log pass tried_the_network=no; is "without a network" calls 'run .*--network none'; is "the real image only in that container" no eval 'grep "^docker run.*github-mcp-server@" $FK/log | grep -qv -- "--network container:"'; pinned; simclean ;;
sim-s2-bad-exits) load s2; : > $FK/knob/rm-absent-1; : > $FK/knob/cli-exit-1; : > $FK/knob/image-found; : > $FK/knob/port-ipv6; : > $FK/knob/port-odd; items 17 19 22 23 25 27 28; is "exit 3" [ $MRC -eq 3 ]; row 17 no-such-name fail rm-ends-with-0; row 19 stop fail exit-137; row 22 name fail inspect-ends-with-1; row cleanup s2 unresolved 22name; row 23 no-container fail; row 23 running fail one-loopback-line; row 25 handles-term fail status-of-the-container; row 27 try-1 fail no-other-answer; row 28 bindings fail no-ipv6 ;;
sim-s2-bad-env) load s2; : > $FK/knob/env-lost; : > $FK/knob/version-odd; items 24; is "exit 1" [ $MRC -eq 1 ]; row 24 set fail value-passed; is "an odd version is not written" grep -q 'docker server unknown;' $W/out/manual-results/*/summary.txt; simclean ;;
sim-s2-bad-env2) load s2; : > $FK/knob/env-invented; items 24; row 24 unset fail not-passed; simclean ;;
sim-s2-bad-port) load s2; : > $FK/knob/answers-early; : > $FK/knob/loopback-reached; : > $FK/knob/held-port-ok; items 20 21 32; is "exit 1" [ $MRC -eq 1 ]; row 20 before-listen fail closed; row 21 listen-127.0.0.1 fail not-reached; row 21 listen-0.0.0.0 pass; row 32 publish-a-held-port fail refused; simclean ;;
sim-s2-bad-hold) load s2; : > $FK/knob/port-not-held; items 32; row 32 port-held fail before,before-reuseport; simclean ;;
sim-s2-bad-33) load s2; : > $FK/knob/listener-stays; items 33; row 33 a-kill-1 pass; row 33 d-only-the-listener-closes-1 fail listener-closed; simclean ;;
sim-s2-bad-probe)
  # a probe or a bind that itself fails says nothing about the port: not-run, never pass
  load s2; probe() { echo error; }; serverok() { false; }; items 20 21 32 33; is "exit 1" [ $MRC -eq 1 ]; for x in "20 before-listen" "21 listen-127.0.0.1" "21 listen-0.0.0.0" "32 port-held"; do row ${=x} not-run stage=probe; done; row 33 a-kill-1 not-run stage=answer; simclean
  again s2; bind_once() { echo "bind ($2): Operation not permitted"; }; items 32; row 32 port-held not-run stage=bind-probe; row 32 publish-a-held-port not-run stage=hold-or-guard; simclean ;;
sim-s2-timeouts)
  # a timeout does not show that nothing listens
  load s2; probe() { if [ "$1" = 5 ]; then echo timeout; else tool probe "$P" 2; fi; }; items 21 33; for x in 127.0.0.1 0.0.0.0; do row 21 listen-$x not-run "stage=probe probe=timeout"; done; row 33 a-kill-1 pass; row 33 d-only-the-listener-closes-1 not-run "stage=probe probe_after_close=timeout"; simclean
  again s2; probe() { echo timeout; }; serverok() { false; }; items 20 32; row 20 before-listen fail closed; row 32 port-held not-run "stage=probe probe_before=timeout"; simclean ;;
sim-s2-no-times)
  # a time that could not be read
  load s2; now() { echo; return 1; }; items 20; row 20 before-listen not-run stage=times; simclean
  again s2; functions[now]='tool now'; functions[real_tool]=${functions[tool]}; tool() { if [ "$1" = stamped ]; then shift; echo sent=; "$@"; else real_tool "$@"; fi; }; items 33; row 33 a-kill-1 pass; row 33 d-only-the-listener-closes-1 not-run "stage=times bound=read reference=none"; simclean ;;
sim-s2-not-inside)
  # the server is not seen inside: curl fails, or it prints the answer and still ends with another status than 0
  for k in exec-fails exec-exit-1; do again s2; : > $FK/knob/$k; items 21; row 21 listen-127.0.0.1 not-run stage=not-seen-listening-inside; row 21 listen-0.0.0.0 not-run stage=not-seen-listening-inside; simclean; done ;;
sim-s2-slow)
  load s2; T_LISTEN=0; items 20; row 20 before-listen not-run stage=too-late-to-be-before-listen; simclean
  again s2; probe() { [ "$1" = 2 ] || /bin/sleep 2.2; tool probe "$P" "${1:-5}"; }; T_LISTEN=6; items 20; row 20 before-listen fail at-once; simclean ;;
sim-s2-owner-not-seen) load s2; listeners() { :; }; items 32; row 32 port-held pass owner=not-seen; is "no row of its own" no grep -q port-owner $W/out/manual-results/*/result.tsv; simclean ;;
sim-s2-held-odd) load s2; : > $FK/knob/held-port-odd; items 32; row 32 publish-a-held-port not-run stage=another-failure; simclean ;;
sim-s2-33-not-sent) load s2; : > $FK/knob/kill-fails; : > $FK/knob/stop-fails; items 33; is "exit 1" [ $MRC -eq 1 ]; for x in a-kill c-stop d-only-the-listener-closes; do row 33 $x-1 not-run stage=kill-or-stop; done; row 33 b-ends-by-itself-1 pass; simclean ;;
sim-s2-33-no-poller) load s2; T_POLLER=1; functions[real_grep]='command grep "$@"'; grep() { [ "$2" != '^poll-start=' ] && real_grep "$@"; }; items 33; row 33 a-kill-1 not-run stage=poller; unfunction grep; simclean ;;
sim-s2-port-bytes)
  # what the parser of the hub refuses is not taken, also when only the end of the line differs
  for k in port-no-newline port-blank-line; do again s2; : > $FK/knob/$k; items 20 23 27 28; row 20 before-listen not-run stage=port; row 23 running fail one-loopback-line; row 27 try-1 fail no-other-answer; row 28 bindings fail one-loopback-line; simclean; done ;;
sim-s2-unclear)
  # evidence of the closed box that cannot be read: not-run, and the real image is not started
  for k w in route-read-fails side-container inet6-read-fails side-container route-empty route-table-not-read inet6-empty inet6-table-not-read inspect-fails inspect inet6-odd inet6-table-not-read heading-twice parts-of-the-output cut-off output-not-read; do again s2; : > $FK/knob/$k; items 38; is "$k: exit 1" [ $MRC -eq 1 ]; row 38 isolation not-run stage=$w; is "the image is not run" no calls '^docker run .*github-mcp-server@'; simclean; done ;;
sim-s2-38-not-read)
  # the image cannot be looked at, or the build ends with another status than 0 (the file is there): nothing goes on
  load s2; : > $FK/knob/image-inspect-fails; items 38; row 38 image not-run stage=inspect; is "nothing was run" no calls '^docker run'; simclean
  again s2; print -r -- '#!/bin/bash
"'"$R"'/fake/dev" "$@" && exit 1' > $W/dev; chmod 755 $W/dev; DEV=$W/dev; items 38; row 38 build not-run stage=relay; is "nothing was run" no calls '^docker run'; simclean ;;
sim-s2-38-hangs) load s2; T_RELAY=2; : > $FK/knob/relay-hangs; items 38; row 38 tools fail relay-ends-with-0; row 38 tools fail relay_exit=124; is "no child is told as left" no eval 'print -r -- "$ROWS" | grep -q children'; simclean ;;
sim-s2-38-no-log) load s2; : > $FK/knob/raw-log-fails; items 38; row 38 tools pass; row 38 hub-log not-run tried_the_network=unknown; simclean ;;
sim-s2-no-dev-image) load s2; : > $FK/knob/dev-image-missing; items 38; is "exit 2" [ $MRC -eq 2 ]; is "nothing was run" no calls '^docker run'; items 23; is "not needed for #23" [ $MRC -eq 0 ]; simclean ;;
sim-confined)
  # the simulator writes only in the folder of the scene, and runs only the commands that it knows
  r=(docker run --pull never); show n $r --cidfile $BASE/t/x.cid golang true; show n $r --cidfile $W/../t/x.cid golang true; show n $r -v $BASE/t:/src golang go build; ln -s $BASE/t $W/l; show n $r --cidfile $W/l/x.cid golang true
  show n $r golang sh -c "echo x > $BASE/t/x"; show n $r golang touch $BASE/t/x; show n $r golang sleep 5 6; show n $r golang; is "nothing was written" [ -z "$(ls -A $BASE/t | grep -x 'x.*\|server')" ]; show 0 $r --rm golang true; show n docker --context other ps
  # a text that only begins like the one of the side container, and links that stay in the folder of the scene
  for x in 'echo route; cat /proc/net/route ; ' 'echo route; cat /proc/net/route || exit 3; echo if_inet6; '; do show n $r golang sh -c "$x echo x > $W/x"; done; is "it was not run" [ ! -e $W/x ]
  mkdir $W/decoy; echo decoy > $W/d; ln -s $W/decoy $W/ld; ln -s $W/d $W/lf; show n $r --cidfile $W/ld/x.cid golang true; show n $r --cidfile $W/lf golang true; show n $r -v $W/ld:/src golang go build
  move $FK/log $W/log1; ln -s $W/d $FK/log; show n docker ps; del $FK/log; is "nothing was written there" [ -z "$(ls -A $W/decoy)" -a "$(cat $W/d)" = decoy ]; simkill ;;
sim-s2-no-build) load s2; : > $FK/knob/build-fails; items 20 33 28; is "exit 1" [ $MRC -eq 1 ]; row 20 server not-run; row 33 server not-run; row 28 bindings pass; simclean ;;
sim-s2-leak)
  # the real image is not started when the box is not shown to be closed
  for k in curl-28 has-route has-inet6 inet6-other-scope; do again s2; : > $FK/knob/$k; items 38; is "exit 1" [ $MRC -eq 1 ]; row 38 isolation fail; is "the image is not run" no calls '^docker run .*github-mcp-server@'; simclean; done ;;
sim-s2-bad-38) load s2; : > $FK/knob/tool-missing; : > $FK/knob/owner-not-verified; : > $FK/knob/egress-tried; items 38; row 38 tools fail same-tools; row 38 hub-log fail owner-verified; row 38 hub-log fail tried_the_network=yes; simclean ;;
sim-s2-run-fails) load s2; : > $FK/knob/run-fails; items 17 18 28; is "exit 3" [ $MRC -eq 3 ]; row 28 bindings fail stage=start; row cleanup s2 unresolved; is "no removal of a container" no calls '^docker rm -f [0-9a-f]{64}' ;;
sim-s2-rm-fails) load s2; : > $FK/knob/rm-busy; items 28; is "exit 3" [ $MRC -eq 3 ]; row cleanup s2 unresolved open=28; simkill ;;
sim-s2-not-started)
  load s2; export DOCKER_HOST=x; items 17; is "a DOCKER_ variable: exit 2" [ $MRC -eq 2 ]; is "no docker call" [ ! -e $FK/log ]; unset DOCKER_HOST
  : > $FK/knob/images-missing; items 17; is "no image: exit 2" [ $MRC -eq 2 ]; del $FK/knob/images-missing; : > $FK/knob/info-fails; items 17; is "no daemon: exit 2" [ $MRC -eq 2 ]; is "nothing was run" no calls '^docker (run|rm|pull)' ;;
sim-s2-signal)
  # SIGTERM in the middle of an item: the container is removed, and the results are written
  load s2; T_LISTEN=30
  ( main --only 20 ) > $W/main.out 2>&1 & p=$!; kid $p
  for i in {1..200}; do c=($FK/c/*/port(N)); [ ${#c} -eq 0 ] || break; /bin/sleep 0.1; done
  endkid TERM $p; wait $p; is "exit 130" [ $? -eq 130 ]; ROWS=$(cat $W/out/manual-results/*/result.tsv); row all op-not-called pass; is "the summary tells it" grep -q 'stopped by a signal' $W/out/manual-results/*/summary.txt; simclean ;;
sim-s2-signal-33)
  # SIGTERM while the poller of #33 runs: it is ended, too
  load s2; T_KILL=60 T_CLOSE=40 T_EXIT=40
  ( item33() { needserver 33 && try33 d-only-the-listener-closes 1; }; main --only 33 ) > $W/main.out 2>&1 & p=$!; kid $p
  for i in {1..200}; do c=($W/out/m4-port.*/poll(N)); [ ${#c} -eq 0 ] || [ ! -s "$c[1]" ] || break; /bin/sleep 0.1; done
  c=($FK/c/*/port(N)); q=$(cat $c[1]); is "the poller runs" pgrep -qf "tools.pl bind-poll $q\$"
  endkid TERM $p; wait $p; is "exit 130" [ $? -eq 130 ]; is "the poller has ended" no pgrep -qf "tools.pl bind-poll $q\$"; ROWS=$(cat $W/out/manual-results/*/result.tsv); is "no child is told as left" no eval 'print -r -- "$ROWS" | grep -q children'; simclean ;;

# --- leftover on the simulated docker, with the real relay and hub ---
sim-leftover) load leftover; items 57 58; is "exit 0" [ $MRC -eq 0 ]; for x in start-1 kill ps-after-kill stop-after-kill doctor-after-kill remove start-2 told-by-the-next-hub stop forget; do row 57 $x pass; done; row 58 stop pass seconds=; is "no variable is passed" no calls '^docker run .* (-e|--env)[ =]'; is "only complete ids are removed by the script" [ "$(grep -cE '^docker rm -f [0-9a-f]{64}$' $FK/log)" -eq 1 ]; inside 2; simclean ;;
sim-leftover-ends) load leftover; T_READY=6; : > $FK/knob/upstream-ends; items 58; is "not 0" [ $MRC -ne 0 ]; row 58 start-1 fail stage=ready; inside 1; simkill ;;
sim-leftover-foreign)
  # a container of somebody else has the key already: no start, and it is not touched
  load leftover; : > $FK/knob/foreign; items 58; is "exit 1" [ $MRC -eq 1 ]; row 58 start-1 fail stage=relay; is "nothing was started, stopped or removed" no calls '^docker (run|stop|kill|rm)'; inside 1; nofolder ;;
sim-leftover-signal)
  # SIGTERM in the middle of a start, right after its container appeared: the start is noted, and nothing is left
  load leftover
  ( main --only 57 ) > $W/main.out 2>&1 & p=$!; kid $p
  for i in {1..300}; do c=($FK/c/*/pid(N)); [ ${#c} -eq 0 ] || break; /bin/sleep 0.05; done
  is "a container was started" [ ${#c} -eq 1 ]; endkid TERM $p; wait $p; is "exit 130" [ $? -eq 130 ]
  ROWS=$(cat $W/out/manual-results/*/result.tsv); sed "s|$W|W|g;s/^/    /" $W/main.out; is "nothing is unresolved" no eval 'print -r -- "$ROWS" | grep -q unresolved'; nofolder; simclean ;;
sim-leftover-rm-fails)
  load leftover; : > $FK/knob/rm-busy; items 57; is "exit 3" [ $MRC -eq 3 ]; row 57 doctor-after-kill pass; row 57 remove fail exit-0; row cleanup folder unresolved folder=mrr-m3.
  is "the folder with the evidence is kept" keptfolder; inside 1; simkill ;;
*) echo "[BAD] no such scene $1"; exit 98 ;;
esac
is "op was not called" [ ! -e $FK/oplog ]
is "no child is left" [ -z "$(for p in $KIDS; do /bin/ps -p $p -o pid=; done)" ]
simkill
delw
