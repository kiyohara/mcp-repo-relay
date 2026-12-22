#!/bin/zsh -f
# Runs every scene of scene.zsh, each in a zsh of its own, against the fakes.
# Prints one line per scene, and the whole output of a scene with a [BAD].
#   run.zsh [-v] [scene...]     -v prints the whole output of every scene
# Exit status: 0 only when every scene ended well and has no [BAD].
# The sim-leftover scenes need bin/mcp-repo-relay (scripts/build-darwin.sh).
#
# The scenes get an environment of their own: HOME, TMPDIR and every folder that
# they make are in one new folder of this run (see safe.zsh), and PATH has the
# fakes and the folders of the system only.
T=${0:A:h}
source $T/safe.zsh || exit 2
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
  out=$(/usr/bin/env -i PATH=/usr/bin:/bin:/usr/sbin:/sbin HOME="$BASE/h" TMPDIR="$BASE/t" USER="$USERNAME" BASE="$BASE" BASEI="$BASEI" MARK="$MARK" /bin/zsh -f $T/scene.zsh $s 2>&1); rc=$?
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
