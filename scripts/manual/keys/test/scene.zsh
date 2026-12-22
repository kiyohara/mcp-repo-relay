# One scene of ../items.zsh, in a zsh of its own. run.zsh here runs them all,
# and makes the folder that they work in: this file does nothing without it.
#
# The relay, the hub, the upstream and git are the real ones; op, docker and
# sudo are fakes that write down the call and fail, and no scene should reach
# them. A scene does not depend on how the relay treats the case of a path
# today: where that matters, a wrapper (relay) stands before it.
#
# A scene removes only with del, and signals only with endkid (safe.zsh in
# ../../lib/test).
R=${0:A:h}
L=${R:h:h}/lib
source $L/test/safe.zsh || exit 98
baseok && [ "$HOME" = "$BASE/h" ] && [ "$TMPDIR" = "$BASE/t" ] || { echo "[BAD] not started by run.zsh: nothing is run"; exit 98; }
W=$(mktemp -d "$BASE/w.XXXXXX") && WINODE=$(stat -f '%d:%i' "$W") && wok || { echo "[BAD] no folder for the scene"; exit 98; }
mkdir $W/first $W/cwd $W/h $W/b && cd $W/cwd || exit 98
zshexit() { local p; for p in $KIDS; do endkid KILL $p; done; }
for f in op docker sudo gpg-sign; do
  print -r -- '#!/bin/bash
echo "'$f'" >> "'"$W"'/called"
exit 1' > $W/first/$f; chmod 755 $W/first/$f
done
export PATH=$W/first:/usr/bin:/bin:/usr/sbin:/sbin
rehash
for f in op docker sudo; do [ "$(command -v $f)" = $W/first/$f ] || { echo "[BAD] NOT THE FAKES: nothing is run"; exit 99; }; done
source $L/own.zsh
source $L/hub.zsh
source $L/report.zsh
source $R/../items.zsh
OUT=$W/out DBASE=$W T_REAP=5 REAL=$ROOT/bin
# settings of a user that would make the commits fail, were they used
export HOME=$W/h
print -r -- '[commit]
	gpgsign = true
[gpg]
	program = '"$W"'/first/gpg-sign
[core]
	hooksPath = '"$W"'/none' > $HOME/.gitconfig

is() { local t=$1; shift; if "$@"; then echo "[ok] $t"; else echo "[BAD] $t"; fi; }
no() { ! "$@"; }
# a wrapper before the real relay: the text $1 is run first, with dir (the --root, or the root that git tells)
relay() {
  ln -s $REAL/darwin-test $W/b/darwin-test
  print -r -- '#!/bin/zsh -f
if [ "$1" = srv ]; then
  if [ "$2" = --root ]; then dir=$3; else dir=$(git rev-parse --show-toplevel); fi
  '"$1"'
fi
exec "'"$REAL"'/mcp-repo-relay" "$@"' > $W/b/mcp-repo-relay; chmod 755 $W/b/mcp-repo-relay; B=$W/b
}
items() {
  local a n; a=(); for n in "$@"; do a+=(--only $n); done
  main $a > $W/main.out 2>&1; MRC=$?
  cd $W/cwd; rows
}
rows() { ROWS=$(cat $W/out/manual-results/*/result.tsv 2> /dev/null); sed "s|$W|W|g;s/^/    /" $W/main.out; }
row() {
  local l r=1; l=$(print -r -- "$ROWS" | awk -F '\t' -v i="$1" -v s="$2" '$1 == i && $2 == s')
  [[ "$l" == "$1"$'\t'"$2"$'\t'"$3"$'\t'* && "$l" == *"$4"* ]] && r=0
  is "#$1 $2 is $3 ${4:+($4)}" [ $r -eq 0 ]
}
exits() { is "exit $1" [ "$MRC" -eq "$1" ]; }
clean() {
  local d; d=($W/mrr-m3.*(N)); is "no work folder is left" [ ${#d} -eq 0 ]
  is "no hub or upstream is left" no pgrep -qf "$W/mrr-m3"
  is "no path and no user name in the results" no grep -rqE '/|'"$USER" $W/out/manual-results/*/result.tsv
}

case "$1" in
good-47) items 47; exits 0; for x in root subfolder worktree submodule linked-root stop; do row 47 $x pass; done; row 47 subfolder pass "root=repo starts_a_hub=no hubs=1"; row 47 worktree pass "root=tree starts_a_hub=yes hubs=2"; row 47 submodule pass root=repo.module; row 47 stop pass stopped=3; clean ;;
good-48)
  # every relay gets an answer (the hub is started where the path is written like the root)
  relay 'cd "$dir"'; items 48; exits 0; row 48 root-as-on-disk pass "key_of=repo exit=0"; row 48 root-other-case pass "starts_a_hub=yes hubs=2"; row 48 root-other-case pass key_of=REPO; row 48 stop-1 pass stopped=2
  row 48 root-other-case-from-inside pass key_of=REPO; row 48 git-from-other-case pass exit=0; clean ;;
other-case-fails)
  relay '[[ "$dir" != */REPO ]] || { echo "mcp-repo-relay: hub: --state-dir: the key of the working directory, --name and the definition is not --key" >&2; exit 1; }'
  items 48; exits 1; row 48 root-as-on-disk pass; row 48 root-other-case fail error=hub-computes-another-key; row 48 root-other-case fail not_as_expected=relay-ends-with-0,answer; row 48 stop-1 pass stopped=1; clean ;;
same-key)
  # were both spellings one key, that is told, and is no failure
  relay '[ "$2" != --root ] || set -- srv --root "${dir/REPO/repo}"; cd "${dir/REPO/repo}"'; items 48; exits 0; row 48 root-other-case pass "key_of=repo exit=0 starts_a_hub=no hubs=1"; row 48 stop-1 pass stopped=1; clean ;;
other-key) keyof() { print 0123456789abcdef; }; items 47 48; exits 1; row 47 root fail key; row 48 root-as-on-disk fail known-key; clean ;;
no-answer) relay 'exit 2'; items 47; exits 1; row 47 root fail relay-ends-with-0,answer; row 47 stop fail stopped=0; clean ;;
case-sensitive) stat() { [[ "$3" != */REPO ]] || return 1; command stat "$@"; }; items 48; exits 1; row 48 root-as-on-disk not-run stage=case-sensitive-volume; clean ;;
git-fails) mkgit() { false; }; items 47; exits 1; row 47 repositories not-run stage=git; clean ;;
folder-stays) functions[real_rmtree]=${functions[rmtree]}; rmtree() { [[ "$3" != mrr-m3* ]] && real_rmtree "$@"; }; items 48; exits 3; row cleanup folder unresolved folder=mrr-m3.; is "no process is left" no pgrep -qf "$W/mrr-m3" ;;
not-built) B=$W/none; items; exits 2; is "it is told" grep -q 'are not built' $W/main.out; is "no results" [ -z "$ROWS" ] ;;
signal)
  # SIGTERM after a hub was started: it is stopped, and the folder goes
  functions[steps47]='place root "$D/repo" "${D:A}/repo" yes 1; /bin/sleep 20'
  ( main --only 47 ) > $W/main.out 2>&1 & p=$!; kid $p
  for i in {1..200}; do ! grep -q '#47 root' $W/main.out || break; /bin/sleep 0.1; done; is "a hub runs" pgrep -qf "$W/mrr-m3"
  endkid TERM $p; wait $p; MRC=$?; rows; exits 130; row 47 root pass; is "nothing is unresolved" no eval 'print -r -- "$ROWS" | grep -q unresolved'; clean ;;
arguments) c=$R/../run.zsh; for x in --help --list; do /bin/zsh -f $c $x > $W/o 2>&1; is "$x: exit 0" [ $? -eq 0 ]; done; /bin/zsh -f $c --only 99 > $W/o 2>&1; is "exit 64" [ $? -eq 64 ]; is "for the orchestrator" eval 'grep -q "For the orchestrator (an agent)" $c && /bin/zsh -f $c --help | grep -q "For the orchestrator (an agent)"' ;;
*) echo "[BAD] no such scene $1"; exit 98 ;;
esac
is "op, docker, sudo and the signing program were not called" [ ! -e $W/called ]
is "no child is left" [ -z "$(for p in $KIDS; do /bin/ps -p $p -o pid=; done)" ]
delw
