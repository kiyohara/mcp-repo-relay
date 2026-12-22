# Runs every scene of the scene.zsh in the folder T, each in a zsh of its own.
# Sourced by the run.zsh of ../test and of ../../keys/test, with T set. It is
# the run.zsh of ../../lib/test for scenes of another folder: the same folder
# of the run (../../lib/test/safe.zsh), the same narrow environment, and the
# same output and exit status (0 only when every scene ended well and has no
# [BAD]).
#   run.zsh [-v] [scene...]     -v prints the whole output of every scene
# It needs bin/mcp-repo-relay and bin/darwin-test/internal/hub.test
# (scripts/build-darwin.sh, and scripts/test-darwin.sh ./internal/hub).
M=${T:h:h}
source $M/lib/test/safe.zsh || exit 2
for f in $M/../../bin/mcp-repo-relay $M/../../bin/darwin-test/internal/hub.test; do [ -x $f ] || { print "build the binaries first (see runner.zsh)"; exit 2; }; done
verbose=
[ "$1" != -v ] || { verbose=1; shift; }
known=(${(f)"$(/usr/bin/perl -ne 'print "$1\n" if /^([a-z0-9][a-z0-9-]*)\)( |$)/' $T/scene.zsh)"})
scenes=("$@")
[ "${#scenes}" -gt 0 ] || scenes=("${known[@]}")
[ "${#scenes}" -gt 0 ] || { print "no scenes found"; exit 2; }

BASE=$(mktemp -d /private/tmp/mrr-t.XXXXXX) && BASEI=$(stat -f '%d:%i' "$BASE") && r=$(/usr/bin/openssl rand -hex 16) || { print "no folder was made"; exit 2; }
MARK=mark-$r
: > "$BASE/$MARK" && baseok && mkdir -m 700 "$BASE/h" "$BASE/t" || { print "the folder of this run is not as expected; it is left"; exit 2; }

good=0 bad=0 failed=()
for s in "${scenes[@]}"; do
  out=$(/usr/bin/env -i PATH=/usr/bin:/bin:/usr/sbin:/sbin HOME="$BASE/h" TMPDIR="$BASE/t" USER="$USERNAME" LANG=C LC_ALL=C BASE="$BASE" BASEI="$BASEI" MARK="$MARK" /bin/zsh -f $T/scene.zsh $s 2>&1 < /dev/null); rc=$?
  g=$(print -r -- "$out" | grep -c '^\[ok\]'); b=$(print -r -- "$out" | grep -c '^\[BAD\]')
  # a scene that ended early, or checked nothing, is not a good one
  [ "$rc" -eq 0 ] && [ "$g" -gt 0 ] || b=$((b + 1))
  good=$((good + g)) bad=$((bad + b))
  if [ "$b" -gt 0 ]; then failed+=($s); print -r -- "[BAD] $s ($b bad, $g ok, exit $rc)"; else print -r -- "[ok] $s ($g)"; fi
  [ -z "$verbose" ] && [ "$b" -eq 0 ] || print -r -- "$out"
done
delbase || bad=$((bad + 1))
print -r -- "${#scenes} scenes: $good ok, $bad BAD${failed:+: $failed}"
[ "$bad" -eq 0 ]
