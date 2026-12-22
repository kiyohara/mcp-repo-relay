# The frame of the scripts that an agent runs: the arguments, the results
# file, the recording stub of op, and what happens on a signal. Source own.zsh
# first. A script sets NAME (s2, pre-s1, leftover), ABOUT (one line) and
# ITEMS ("<number> <what it checks>"), and defines prepare (0, or what is
# missing is told), item<number> and finish (the clean-up), and calls main.
#
# Results: bin/manual-results/<NAME>-<UTC time>/result.tsv, one row per scene:
#   item, scene, verdict (pass, fail, not-run, unresolved), key=value ...
# and summary.txt. A value may only be a short word or number (rec checks it),
# so that no path, user name, argument list or output of a container gets in.
#
# Exit status: 0 every scene passed; 1 a scene failed or was not run; 2 the
# checks could not start (nothing was run); 3 something is unresolved, or was
# left; 64 wrong arguments; 130 stopped by a signal (after the clean-up).

ROOT=${OWN:h:h:h}
OUT=$ROOT/bin
B=$ROOT/bin
GOLANG=golang:1.26.11
PRESET=$ROOT/internal/preset/github.toml.example

say() { print -r -- "[$NAME] $*"; }

usage() {
  print -r -- "usage: scripts/manual/$NAME/run.zsh [--only <number>]... [--list] [--help]"
  print -r -- "$ABOUT"
  print -r -- "  --only <number>  run this item only (may be given more than once)"
  print -r -- "  --list           list the items and run nothing"
  print -r -- "results: bin/manual-results/$NAME-<UTC time>/ (result.tsv, summary.txt)"
}

# rec <item> <scene> <verdict> [key=value ...]
rec() {
  local item=$1 scene=$2 verdict=$3 kv k v; local -a obs
  shift 3
  case "$verdict" in pass | fail | not-run | unresolved) ;; *) verdict=fail; obs+=("verdict=odd") ;; esac
  for kv in "$@"; do
    k=${kv%%=*} v=${kv#*=}
    [[ "$k" =~ '^[a-z0-9_]{1,40}$' ]] || k=odd
    [[ "$v" =~ '^[A-Za-z0-9_.:,+-]{0,120}$' ]] || v=odd
    obs+=("$k=${v:-none}")
  done
  print -r -- "$item"$'\t'"$scene"$'\t'"$verdict"$'\t'"${obs[*]}" >> "$RES/result.tsv" || say "the results file could not be written"
  COUNT[$verdict]=$((${COUNT[$verdict]:-0} + 1))
  say "#$item $scene: $verdict ${obs[*]}"
}

# ck <word> <command...>: remember the word when the command fails; ckrow <item> <scene> [key=value ...]: pass when nothing
# was remembered, or fail with the words
typeset -ga BAD
ck() { local n=$1; shift; "$@" >> "$TRACE" 2>&1 || BAD+=("$n"); }
ckrow() {
  local item=$1 scene=$2; shift 2
  local -a bad; bad=("${BAD[@]}"); BAD=()
  if [ "${#bad}" -eq 0 ]; then rec "$item" "$scene" pass "$@"; else rec "$item" "$scene" fail "$@" "not_as_expected=${(j:,:)bad}"; return 1; fi
}
# conditions for ck: the text $1 has the fixed string $2; or not
has() { [[ "$1" == *"$2"* ]]; }
hasnot() { [[ "$1" != *"$2"* ]]; }
not() { ! "$@"; }
# the lines of the text $1 that match the zsh pattern $2, and how many there are (without $2: the lines that are not empty)
matching() { local -a l; l=(${(f)1}); l=(${(M)l:#${~2}}); print -rl -- "${l[@]}"; }
lines() { local -a l; l=(${(f)1}); l=(${(M)l:#${~2:-*}}); print -r -- "${#l}"; }
# run a command and keep its output for the case that something goes wrong
tr_() { "$@" >> "$TRACE" 2>&1; }

now() { tool now; }
# the seconds from $1 to $2, one digit after the point
secs() { printf '%.1f\n' $(($2 - $1)); }

# a recording stub of op, first in PATH: no check here may call op
stubop() {
  mkdir "$WK/stubop" && print -r -- '#!/bin/sh
echo call >> "'"$WK"'/op.calls"
exit 97' > "$WK/stubop/op" && chmod 700 "$WK/stubop/op" || return 1
  path=("$WK/stubop" $path)
  export PATH
  rehash
  [ "$(command -v op)" = "$WK/stubop/op" ]
}

# The Docker that the checks use: the one of the current context. The DOCKER_ variables could point elsewhere, or change
# what docker does, for a part of the commands only: with one of them set, nothing is run.
dockerstart() {
  local -a v; v=(${(k)parameters[(I)DOCKER_*]})
  [ "${#v}" -eq 0 ] || { say "stopped: ${#v} DOCKER_ variable(s) set; run this without them (env -u NAME ...)"; return 1; }
  command -v docker > /dev/null || { say "stopped: docker is not in PATH"; return 1; }
  S2D=$(docker info --format '{{.ID}}' 2> /dev/null) && [ -n "$S2D" ] || { say "stopped: the docker daemon cannot be asked"; return 1; }
}
# the image $1 is here; it is never pulled
image() { docker image inspect --format '{{.Id}}' "$1" > /dev/null 2>&1; }
# a value of the GitHub preset (the pinned image; the list of tools)
presetimage() { /usr/bin/perl -ne 'print "$1\n" if /^image\s*=\s*"(ghcr\.io\/github\/github-mcp-server\@sha256:[0-9a-f]{64})"/' "$PRESET"; }
presettools() { /usr/bin/perl -ne 'print "$1\n" if /^"X-MCP-Tools"\s*=\s*"([a-z_,]+)"/' "$PRESET"; }

# run a long command in the background and wait for it, so that a signal is handled at once
longrun() {
  local rc
  "$@" >> "$TRACE" 2>&1 < /dev/null &
  LONG=$!
  wait "$LONG"; rc=$?
  LONG=
  return "$rc"
}

# write summary.txt, remove the private folder when everything passed, and return the exit status
report_end() {
  local code=0 n
  n=0; [ ! -e "$WK/op.calls" ] || n=$(grep -c . "$WK/op.calls")
  if [ "$n" -eq 0 ]; then rec all op-not-called pass "calls=0"; else rec all op-not-called fail "calls=$n"; fi
  [ $((${COUNT[fail]:-0} + ${COUNT[not-run]:-0})) -eq 0 ] || code=1
  [ "${COUNT[unresolved]:-0}" -eq 0 ] || code=3
  {
    print -r -- "$NAME ${RES:t}"
    print -r -- "ended $(date -u +%Y-%m-%dT%H:%M:%SZ) after $SECONDS s; macOS $(sw_vers -productVersion) $(uname -m); docker server ${DOCKERV:-not used}; commit $(git -C "$ROOT" rev-parse --short HEAD 2> /dev/null || print unknown)"
    print -r -- "pass ${COUNT[pass]:-0}, fail ${COUNT[fail]:-0}, not-run ${COUNT[not-run]:-0}, unresolved ${COUNT[unresolved]:-0}"
    [ -z "$SIGNALED" ] || print -r -- "stopped by a signal: the items after the last row were not run"
    awk -F '\t' 'NR > 1 && $3 != "pass"' "$RES/result.tsv"
    [ "$code" -ne 3 ] || print -r -- "UNRESOLVED: see the README of this script; remove nothing by name"
  } > "$RES/summary.txt"
  if [ "$code" -eq 0 ] && [ -z "$SIGNALED" ] && rmtree "$WK" "$WKI" 'm4-run.??????'; then :; else print -r -- "private trace (has paths; do not publish): bin/${WK:t}/trace" >> "$RES/summary.txt"; fi
  cat "$RES/summary.txt"
  say "results: bin/manual-results/${RES:t}/"
  return "$code"
}

on_signal() {
  trap '' INT TERM HUP
  SIGNALED=1
  say "stopped by a signal: cleaning up"
  # only the job of longrun that this shell still waits for
  if onepid "$LONG" && [[ " ${(j: :)jobstates} " == *":$LONG=running "* ]]; then kill -TERM "$LONG" 2> /dev/null; fi
  finish
  report_end
  exit 130
}

main() {
  local i n; local -a only all
  all=("${(@)ITEMS%% *}")
  while [ "$#" -gt 0 ]; do
    case "$1" in
    --help) usage; return 0 ;;
    --list) print -rl -- "${ITEMS[@]}"; return 0 ;;
    --only)
      n=${2#\#}
      (( ${all[(Ie)$n]} )) || { usage >&2; print -r -- "no such item (see --list)" >&2; return 64; }
      only+=("$n"); shift 2 ;;
    *) usage >&2; return 64 ;;
    esac
  done
  [ "$(uname -s)" = Darwin ] || { print -r -- "this script is for macOS" >&2; return 2; }
  [ "${#only}" -gt 0 ] || only=("${all[@]}")
  typeset -gA COUNT; COUNT=()
  typeset -g SIGNALED= LONG=
  cd "$ROOT" && mkdir -p "$OUT/manual-results" && RES=$OUT/manual-results/$NAME-$(date -u +%Y%m%dT%H%M%SZ) && mkdir "$RES" && RESI=$(stat -f '%d:%i' "$RES") && WK=$(mktemp -d "$OUT/m4-run.XXXXXX") && WKI=$(stat -f '%d:%i' "$WK") || { print -r -- "the results folder was not made" >&2; return 2; }
  TRACE=$WK/trace
  : > "$TRACE" && print -r -- $'item\tscene\tverdict\tobserved' > "$RES/result.tsv" || return 2
  stubop || { say "stopped: the stub of op is not the first op in PATH"; return 2; }
  trap on_signal INT TERM HUP
  prepare "${only[@]}" || {
    rmtree "$RES" "$RESI" "$NAME-????????T??????Z"
    if [ -s "$TRACE" ]; then say "private trace (has paths; do not publish): bin/${WK:t}/trace"; else rmtree "$WK" "$WKI" 'm4-run.??????'; fi
    return 2
  }
  for i in "${all[@]}"; do
    (( ! ${only[(Ie)$i]} )) || item$i
  done
  trap '' INT TERM HUP
  finish
  report_end
}
