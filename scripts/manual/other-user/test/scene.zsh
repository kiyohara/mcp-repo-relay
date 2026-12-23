# One scene of ../items.zsh or ../run.zsh, in a zsh of its own. run.zsh here
# runs them all, and makes the folder that they work in: this file does nothing
# without it.
#
# The hub and its upstream are the real ones (bin/), and the other user is the
# real opponent.pl; but sudo is a fake (fake/sudo), so the other user is a
# process of the same user. The real sudo is never called: every scene first
# checks that the name sudo resolves to the fake, and load checks that the
# items call the fake too, before anything is run.
#
# A scene removes only with del, and signals only with endkid (safe.zsh in
# ../../lib/test): what is not shown to be its own is not touched.
R=${0:A:h}
L=${R:h:h}/lib
source $L/test/safe.zsh || exit 98
baseok && [ "$HOME" = "$BASE/h" ] && [ "$TMPDIR" = "$BASE/t" ] || { echo "[BAD] not started by run.zsh: nothing is run"; exit 98; }
W=$(mktemp -d "$BASE/w.XXXXXX") && WINODE=$(stat -f '%d:%i' "$W") && wok || { echo "[BAD] no folder for the scene"; exit 98; }
FK=$W/fk
mkdir $FK $FK/knob $W/first $W/cwd && cd $W/cwd || exit 98
zshexit() { local p; for p in $KIDS; do endkid KILL $p; done; }
print -r -- '#!/bin/bash
exec /bin/bash "'"$R"'/fake/sudo" "'"$FK"'" "$@"' > $W/first/sudo
print -r -- '#!/bin/bash
echo op >> "'"$FK"'/oplog"
exit 1' > $W/first/op
chmod 755 $W/first/sudo $W/first/op
export PATH=$W/first:/usr/bin:/bin:/usr/sbin:/sbin
rehash
[ "$(command -v sudo)" = $W/first/sudo ] && [ "$(command -v op)" = $W/first/op ] || { echo "[BAD] NOT THE FAKES: nothing is run"; exit 99; }
source $L/own.zsh
source $L/hub.zsh

is() { local t=$1; shift; if "$@"; then echo "[ok] $t"; else echo "[BAD] $t"; fi; }
no() { ! "$@"; }
knob() { print -r -- "$2" > $FK/knob/$1; }

# the items, with the fake sudo, the folders of the scene and short times. The fake cannot change the user: "nobody" is
# this user, and "this user" is another one
load() {
  source $L/report.zsh
  source $R/../items.zsh
  [ "$SUDO" = /usr/bin/sudo ] || stopscene "items.zsh does not set SUDO as expected"
  SUDO=$W/first/sudo
  [ "$SUDO" = "$W/first/sudo" ] && [[ "${functions[othercmd]}" == *'exec "$SUDO" -u nobody '* ]] && [[ "${functions[otherkill]}" == *'"$SUDO" -n -u nobody '* ]] || stopscene "the items do not use the fake sudo"
  OUT=$W/out DBASE=$W T_HELLO=5 T_QUIT=2 T_REAP=5
  nobodyuid() { id -u; }
  myuid() { print 0; }
}
# main with the answer $1 to the question, and the items $2...; MRC is its exit status, ROWS the rows
items() {
  local a n
  print -r -- "$1" > $W/answer; shift
  a=(); for n in "$@"; do a+=(--only $n); done
  main $a < $W/answer > $W/main.out 2>&1; MRC=$?
  cd $W/cwd; rows
}
rows() { ROWS=$(cat $W/out/manual-results/*/result.tsv 2> /dev/null); sed "s|$W|W|g;s/^/    /" $W/main.out; }
# row <item> <scene> <verdict> [text in the observations]
row() {
  local l r=1; l=$(print -r -- "$ROWS" | awk -F '\t' -v i="$1" -v s="$2" '$1 == i && $2 == s')
  [[ "$l" == "$1"$'\t'"$2"$'\t'"$3"$'\t'* && "$l" == *"$4"* ]] && r=0
  is "#$1 $2 is $3 ${4:+($4)}" [ $r -eq 0 ]
}
exits() { is "exit $1" [ "$MRC" -eq "$1" ]; }
sudos() { is "$1 call(s) of sudo" [ "$(cat $FK/sudo.log 2> /dev/null | grep -c .)" -eq $1 ]; }
# nothing is left: no folder of a hub, no process that has the folder of the scene in its arguments, no other user
clean() {
  local d; d=($W/mrr-ou.*(N)); is "no folder of a hub is left" [ ${#d} -eq 0 ]
  is "no hub or upstream is left" no pgrep -qf "$W/mrr-ou"
  is "the other user has ended" othergone
  is "no path and no user name in the results" no grep -rqE '/|'"$USER" $W/out/manual-results/*/result.tsv
}
othergone() { [ ! -e $FK/sudo.pid ] || [ -z "$(/bin/ps -p "$(cat $FK/sudo.pid)" -o pid=)" ]; }
# wait up to $1 seconds until the rest is true
until_() { local i n=$(($1 * 10)); shift; for ((i = 0; i < n; i++)); do ! "$@" || return 0; /bin/sleep 0.1; done; return 1; }
ALL=("42 plain" "42 rp" "42 any" "42 v6only" "43 port-taken-first" "44 port-taken-later" "37 sum")

# A copy of the scripts in the folder of the scene, whose items call the fake sudo: for run.zsh as a whole
copy() {
  local m=$W/r/scripts/manual f
  mkdir -p $m/lib $m/other-user $W/r/bin/darwin-test/internal
  for f in narrow own hub report; do cp $L/$f.zsh $m/lib/ || stopscene "no copy"; done
  cp $L/tools.pl $m/lib/; cp $R/../run.zsh $R/../opponent.pl $m/other-user/
  ln -s ${L:h:h:h}/bin/mcp-repo-relay $W/r/bin/mcp-repo-relay; ln -s ${L:h:h:h}/bin/darwin-test/internal/hub.test $W/r/bin/darwin-test/internal/hub.test
  { sed "s|^SUDO=/usr/bin/sudo\$|SUDO=$W/first/sudo|" $R/../items.zsh; print -r -- "DBASE=$W T_HELLO=5 T_QUIT=2; nobodyuid() { id -u; }; myuid() { print 0; }"; } > $m/other-user/items.zsh
  # the only place where the real one is still named is the text that is shown
  [ "$(grep -c '^SUDO=' $m/other-user/items.zsh)" -eq 1 ] && grep -qxF "SUDO=$W/first/sudo" $m/other-user/items.zsh &&
    [ -z "$(cat $m/other-user/*.zsh $m/lib/*.zsh | grep -F /usr/bin/sudo | grep -vE '^ *("  start:  |")/?.*\\$')" ] || stopscene "the copy could call the real sudo"
  RUNC=$m/other-user/run.zsh
}
lastis() { is "the last line: $1" [ "$(tail -n 1 $W/run.out)" = "other-user: $1" ]; }
STOP=". Change nothing, start nothing, and tell the orchestrator this line only"

case "$1" in
static)
  # sudo is called in two places, always for nobody, and the options that would widen it are not there
  f=$R/../items.zsh; c=$(grep -vE '^ *#' $f)
  is "one path of sudo" [ "$(print -r -- "$c" | grep -c '^SUDO=/usr/bin/sudo$')" -eq 1 ]
  is "two calls" [ "$(print -r -- "$c" | grep -cF '"$SUDO" -')" -eq 2 ]
  is "both for nobody" [ "$(print -r -- "$c" | grep -E '"\$SUDO" (-n )?-u nobody /' | grep -c .)" -eq 2 ]
  is "no other mention than the test and the text" [ "$(print -r -- "$c" | grep -F 'SUDO' | grep -vE '^SUDO=|\[ -x "\$SUDO" \]|"\$SUDO" (-n )?-u nobody ' | grep -c .)" -eq 0 ]
  is "run.zsh does not call it" no eval 'grep -vE "^ *#" $R/../run.zsh | grep -q sudo'
  is "the program ends after 5 minutes" eval 'grep -qx "use constant LIFE => 300;" $R/../opponent.pl && grep -qx "alarm LIFE;" $R/../opponent.pl' ;;
good)
  load; items y; exits 0; for x in $ALL; do row ${=x} pass; done
  row 42 plain pass bind=in-use; row 42 any pass "answers=3 connections=0"; row 43 port-taken-first pass "hub_exit=2 reason=no_listener connections=1 ready_requests=1 with_token=0"
  row 44 port-taken-later pass "status=502 relay_error=upstream_not_verified hub_exit=3"; row 44 port-taken-later pass "connections=0 with_token=0"
  row cleanup other-user pass ended=by-itself; row all op-not-called pass; sudos 1; clean ;;
one-item) load; items y 43; exits 0; row 43 port-taken-first pass; sudos 1; clean ;;
sum-alone) load; items y 37; exits 1; row 37 sum not-run stage=needs-42-to-44; sudos 0 ;;
declined) for a in n '' Y yes; do load; [ ! -e $W/out ] || del $W/out; OSTATE= items "$a"; exits 1; for i in 42 43 44; do row $i other-user not-run stage=declined; done; row 37 sum not-run; done; sudos 0; clean ;;
refused) load; knob refuse; items y; exits 1; for i in 42 43 44; do row $i other-user not-run stage=sudo-refused; done; is "no failure" no grep -q $'\tfail\t' $W/out/manual-results/*/result.tsv; sudos 1; clean ;;
no-sudo) load; SUDO=$W/none; items y; exits 1; row 42 other-user not-run stage=no-sudo; is "nothing was asked" no grep -q 'Go on' $W/main.out; clean ;;
signal-at-the-password)
  # a signal while sudo waits for the password, and then sudo ends: no other user, and that is no failure
  load; knob ask; print y > $W/answer
  ( main < $W/answer ) > $W/main.out 2>&1 & p=$!; kid $p
  until_ 10 [ -s $FK/sudo.log ]; endkid TERM $p; /bin/sleep 0.5; knob give-up; wait $p; MRC=$?; rows
  exits 1; row 42 other-user not-run stage=sudo-refused; row 44 other-user not-run stage=sudo-refused; clean ;;
no-answer) load; knob hang; T_HELLO=1; items y 43; exits 3; row 43 other-user not-run stage=no-answer; row cleanup other-user unresolved pid=unknown; sudos 1; wait ;;
same-user)
  # the program is not of another user than this one: it is told to end, and nothing is tried
  load; myuid() { id -u; }; items y; exits 1; row 42 other-user not-run stage=not-the-other-user; row cleanup other-user pass ended=by-itself; clean
  load; del $W/out; OSTATE=; nobodyuid() { print 4294967294; }; items y 42; row 42 other-user not-run stage=not-the-other-user; clean ;;
stays)
  # it does not end when it is told to: it, and only it, gets a SIGTERM by sudo
  load; knob patch 's/^    if \(\$line eq .quit.\).*$//m or die; s/alarm LIFE/alarm 30/ or die'; items y 43; exits 0; row 43 port-taken-first pass; row cleanup other-user pass ended=killed; sudos 2
  is "the kill names one pid" grep -qE '^sudo -n -u nobody /bin/kill -TERM [0-9]+$' $FK/sudo.log; clean ;;
stays-for-good)
  load; knob patch 's/^    if \(\$line eq .quit.\).*$//m or die; s/alarm LIFE/alarm 14/ or die'; knob no-kill; items y 43; exits 3; row cleanup other-user unresolved pid=; sudos 2
  is "it still runs" no othergone; is "it ends by its own time" until_ 20 othergone ;;
kill-only-the-noted)
  # nothing is sent when the pid is not shown to be the program that this shell started
  load; print y > $W/answer; TRACE=$W/trace; typeset -gA COUNT; other_start < $W/answer > $W/out0; is "it is there" [ "$OSTATE" = ready ]; is "it is shown" otherok
  /bin/sleep 30 & v=$!; kid $v; g=$OPID gs=$OLS gj=$OJ
  for x in '' 0 1 -1 "$v" "$$" "$v $g"; do OPID=$x; is "refused: ${x:-empty}" no otherkill; done
  OPID=$v OLS=$(ps -p $v -o lstart=); is "refused: another child of this shell" no otherkill; OPID=$g OLS="Mon Jan  1 00:00:00 2001"; is "refused: another start time" no otherkill
  OLS=$gs OJ=$v; is "refused: not from our sudo" no otherkill; OJ=$gj OUID=1; is "refused: another user" no otherkill
  OUID=$(id -u); sudos 1; is "the other child lives" endkid KILL $v; wait $v; RES=$W; other_end > $W/out0; is "it ended by itself" othergone ;;
taken)
  # the binds that must be refused are not: this is a failure
  load; knob patch 's/== EADDRINUSE \? .in-use./== EADDRINUSE ? "ok"/ or die'; items y 42 37; exits 1; row 42 plain fail bind=ok; row 42 rp fail not_as_expected=refused; row 37 sum fail; clean ;;
no-bind) load; knob patch 's/if \(!bind\(\$s, \$to\)\)/if (1)/ or die; s/== EADDRINUSE/== -1/ or die; s/== EACCES/== -1/ or die'; items y; exits 1; for x in "42 plain" "42 rp" "42 any" "42 v6only" "43 port-taken-first" "44 port-taken-later"; do row ${=x} not-run "stage=bind bind=error"; done; row 37 sum not-run; clean ;;
counts)
  # the other user got something
  load; knob patch 's/map \{ \$_ => 0 \}/map { \$_ => 1 }/ or die'; items y; exits 1; row 42 any fail nothing-to-the-other-user; row 42 v6only fail nothing-to-the-other-user; row 43 port-taken-first fail only-the-ready-request,no-token; row 44 port-taken-later fail nothing-to-the-other-user; row 37 sum fail; clean ;;
dies) load; knob patch 's/if \(\$line eq .report.\) \{/if (\$line eq "report") { exit 0;/ or die'; items y; exits 1; row 42 any not-run stage=count; row 42 v6only not-run stage=bind; row 43 other-user not-run stage=other-user-ended; row 37 sum not-run; clean ;;
other-exit)
  load; functions[real_hubwait]=${functions[hubwait]}; hubwait() { real_hubwait "$@"; HRC=9; }; items y; exits 1; row 42 any fail hub-exit-0; row 43 port-taken-first fail hub-exit-2; row 44 port-taken-later fail hub-exit-3; clean ;;
no-refusal) load; refusal() { :; }; items y 43 44; exits 1; row 43 port-taken-first fail refused; row 44 port-taken-later fail refused; clean ;;
too-late) load; functions[steps43]="/bin/sleep 31; ${functions[steps43]}"; items y 43; exits 1; row 43 port-taken-first not-run stage=too-late; clean ;;
hub-does-not-start)
  load; B=$W/b; mkdir $B; print -r -- '#!/bin/bash
echo "mcp-repo-relay: no" >&2; exit 1' > $B/mcp-repo-relay; chmod 755 $B/mcp-repo-relay
  items y; exits 1; for i in 42 43 44; do row $i start fail "stage=upstream hub_exit=1"; done; row 37 sum fail; clean ;;
hub-not-noted)
  # a hub that is not shown to be ours gets no signal: it is told as left
  load; B=$W/b; mkdir $B; print -r -- '#!/bin/bash
exec /bin/sleep 25' > $B/mcp-repo-relay; chmod 755 $B/mcp-repo-relay; T_READY=1 T_HUB=1 HK=
  functions[real_hubdown]=${functions[hubdown]}; hubdown() { HK=${HJ:-$HK}; real_hubdown; }
  items y 43; exits 3; row 43 start fail stage=upstream; row cleanup hub unresolved folder=mrr-ou.; is "the folder is kept" eval '[ -d $W/mrr-ou.*(N[1]) ]'; is "it got no signal" running "$HK"; wait ;;
folder-stays) load; functions[real_rmtree]=${functions[rmtree]}; rmtree() { [[ "$3" != mrr-ou* ]] && real_rmtree "$@"; }; items y 44; exits 3; row 44 port-taken-later pass; row cleanup hub unresolved folder=mrr-ou.; is "no process is left" no pgrep -qf "$W/mrr-ou" ;;
no-folder) load; folder() { false; }; items y 43; exits 1; row 43 start not-run stage=folder ;;
not-built) load; CHILDBIN=$W/none; items y; exits 2; is "it is told" grep -q 'are not built' $W/main.out; sudos 0; is "no results" [ -z "$ROWS" ] ;;
signal)
  # SIGTERM while a hub and the other user run: both end, and the results are written
  load; print y > $W/answer; functions[steps43]="/bin/sleep 20"
  ( main --only 43 < $W/answer ) > $W/main.out 2>&1 & p=$!; kid $p
  until_ 20 pgrep -qf "hub-test-child.*$W/mrr-ou"; /bin/sleep 0.5; endkid TERM $p; wait $p; MRC=$?; rows; exits 130; row cleanup other-user pass; is "it is told" grep -q 'stopped by a signal' $W/out/manual-results/*/summary.txt; clean ;;
script-killed)
  # the script is gone at once: the other user sees the end of its input, although the hub still runs
  load; print y > $W/answer; functions[conf]=${functions[conf]//10m/8s}; functions[steps43]="/bin/sleep 20"
  ( main --only 43 < $W/answer ) > $W/main.out 2>&1 & p=$!; kid $p
  until_ 20 pgrep -qf "hub-test-child.*$W/mrr-ou"; /bin/sleep 0.5; is "it runs" no othergone; endkid KILL $p; wait $p
  is "the other user ends" until_ 3 othergone; is "the hub still runs" pgrep -qf "$W/mrr-ou"; is "and ends with its upstream" until_ 25 eval '! pgrep -qf "$W/mrr-ou"' ;;
program)
  # opponent.pl alone: its forms, and its two ends
  talk() { { cat $R/../opponent.pl; /bin/sleep 0.5; print -rl -- "$@"; /bin/sleep 0.3; } | /usr/bin/perl - mrr-other-user > $W/said; }
  talk 'bind plain 80' 'bind plain x' 'serve odd 5000' 'bind plain 70000' report close 'x' quit; is "exit 0" [ $? -eq 0 ]
  is "hello" eval 'head -n 1 $W/said | grep -qE "^hello $(id -u) $(id -u) [0-9]+\$"'
  is "the answers" [ "$(sed 1d $W/said | tr '\n' ,)" = "bind error,unknown,unknown,bind error,report total=0 ready=0 mcp=0 other=0 auth=0 far=0,closed,unknown,bye," ]
  talk; is "it ends with its input" [ $? -eq 0 ]
  { sed 's/=> 300;/=> 1;/' $R/../opponent.pl; /bin/sleep 5; } | /usr/bin/perl - mrr-other-user > $W/said; is "it ends by its own time" [ $pipestatus[2] -eq 142 ] ;;
program-counts)
  # what it counts, for a request like the hub's: with a token (a dummy), without, and a connection without a request
  coproc { /usr/bin/perl - mrr-other-user; }; q=$!; kid $q; print -r -p -- "$(<$R/../opponent.pl)"; read -r -t 5 -p l
  for i in 1 2 3 4 5; do P=$((20000 + RANDOM % 20000)); print -p "serve plain $P"; read -r -t 5 -p l; [ "$l" != "serve ok" ] || break; done; is "it listens" [ "$l" = "serve ok" ]
  curl -q -s http://127.0.0.1:$P/.well-known/oauth-protected-resource; curl -q -s -X POST -H 'Authorization: Bearer github_pat_dummy' http://127.0.0.1:$P/mcp; curl -q -s http://127.0.0.1:$P/x; /usr/bin/perl -MSocket -e 'socket(my $s, PF_INET, SOCK_STREAM, 0); connect($s, pack_sockaddr_in($ARGV[0], INADDR_LOOPBACK))' $P
  print -p report; read -r -t 5 -p l; is "the counts" [ "$l" = "report total=4 ready=1 mcp=1 other=2 auth=1 far=0" ]; print -p quit; wait $q; is "it ended" [ $? -eq 0 ] ;;
run)
  # run.zsh as a whole (a copy that calls the fake sudo): its last line
  copy; print y | /bin/zsh -f $RUNC > $W/run.out 2>&1; is "exit 0" [ $? -eq 0 ]; lastis "DONE. Tell the orchestrator this line only"; is "the rows are there" [ "$(grep -c $'\tpass\t' $W/r/bin/manual-results/other-user-*/result.tsv)" -eq 9 ]; is "one call of sudo" [ "$(grep -c . $FK/sudo.log)" -eq 1 ] ;;
run-stopped)
  copy; print n | /bin/zsh -f $RUNC > $W/run.out 2>&1; is "exit 1" [ $? -eq 1 ]; lastis "STOPPED (exit status 1)$STOP"
  /bin/zsh -f $RUNC --only 99 > $W/run.out 2>&1; is "exit 64" [ $? -eq 64 ]; lastis "STOPPED (exit status 64)$STOP"
  /bin/zsh -f $RUNC --narrowed > $W/run.out 2>&1; is "exit 2" [ $? -eq 2 ]; lastis "STOPPED (exit status 2)$STOP"
  for x in --help --list; do /bin/zsh -f $RUNC $x > $W/run.out 2>&1; is "$x: exit 0" [ $? -eq 0 ]; is "$x: no such line" no grep -qE 'DONE|STOPPED' $W/run.out; done
  del $W/r/bin/mcp-repo-relay; print y | /bin/zsh -f $RUNC > $W/run.out 2>&1; is "not built: exit 2" [ $? -eq 2 ]; lastis "STOPPED (exit status 2)$STOP"; is "no call of sudo" [ ! -e $FK/sudo.log ] ;;
run-signal)
  copy; print y > $W/answer; /bin/zsh -f $RUNC < $W/answer > $W/run.out 2>&1 & p=$!; kid $p
  until_ 20 pgrep -qf "hub-test-child.*$W/mrr-ou"; endkid TERM $p; wait $p; is "exit 130" [ $? -eq 130 ]; lastis "STOPPED (exit status 130)$STOP"; is "nothing is left" no pgrep -qf "$W/mrr-ou"; is "the other user has ended" othergone ;;
*) echo "[BAD] no such scene $1"; exit 98 ;;
esac
is "op was not called" [ ! -e $FK/oplog ]
is "sudo got no other command line" [ ! -e $FK/sudo.bad ]
is "no child is left" [ -z "$(for p in $KIDS; do /bin/ps -p $p -o pid=; done)" ]
delw
