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
# left; 4 the results could not be written whole; 64 wrong arguments; 130
# stopped by a signal (after the clean-up).

ROOT=${OWN:h:h:h}
OUT=$ROOT/bin
B=$ROOT/bin
GOLANG=golang:1.26.11
DEVIMAGE=mcp-repo-relay-dev
PRESET=$ROOT/internal/preset/github.toml.example
# seconds that reap waits for the children
T_REAP=30

say() { print -r -- "[$NAME] $*"; }

usage() {
  print -r -- "usage: scripts/manual/$NAME/run.zsh [--only <number>]... [--list] [--help]"
  print -r -- "$ABOUT"
  print -r -- "  --only <number>  run this item only (may be given more than once)"
  print -r -- "  --list           list the items and run nothing"
  print -r -- "results: bin/manual-results/$NAME-<UTC time>/ (result.tsv, summary.txt)"
}

# Every variable by which the clean-up knows what it owns, empty: main calls it before the trap is set, so that finish never
# acts on a value that something else left
owninit() {
  typeset -g S2= S2I= S2N= WORK= WI= PN= X= XI= XN= S2D= D= DI= LK= KEY= H= T0= ID= CN= RP= PP= CP= GP= P= SERVER=
  typeset -g KP= KC= KS= HK= HP= HS= DOCKERV= RES= RESI= WK= WKI= TRACE=/dev/null LONG= SIGNALED= HELD= PENDING= RERR= NROW=0
  typeset -gA TRY COUNT; TRY=() COUNT=()
  typeset -ga RUN BAD CHILDREN HELPERS DK; RUN=() BAD=() CHILDREN=() HELPERS=() DK=(/usr/bin/false)
}

# the results are not whole: this is never taken back (exit status 4, and the trace is kept)
oops() { RERR=1; say "the results are not whole: $1"; }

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
  # what ck remembered belongs to this scene, not to the next one
  BAD=()
  if print -r -- "$item"$'\t'"$scene"$'\t'"$verdict"$'\t'"${obs[*]}" 2> /dev/null >> "$RES/result.tsv"; then NROW=$((NROW + 1)); else oops "a row could not be written"; fi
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

# The Docker that the checks use: the one of the context that is the current one now. Sets DK, S2D (the id of the daemon)
# and DOCKERV. narrow.zsh passes no DOCKER_ variable on; with one of them set here, nothing is run.
dockerstart() {
  local d c; local -a v; v=(${(k)parameters[(I)DOCKER_*]})
  [ "${#v}" -eq 0 ] || { say "stopped: ${#v} DOCKER_ variable(s) set"; return 1; }
  d=$(whence -p docker) && [[ "$d" == /* ]] || { say "stopped: docker is not in PATH"; return 1; }
  c=$("$d" context show 2> /dev/null) && [[ "$c" =~ '^[A-Za-z0-9][A-Za-z0-9_.+-]*$' ]] || { say "stopped: docker does not tell its context"; return 1; }
  DK=("$d" --context "$c")
  S2D=$("${DK[@]}" info --format '{{.ID}}' 2> /dev/null) && [ -n "$S2D" ] || { say "stopped: the docker daemon cannot be asked"; return 1; }
  DOCKERV=$("${DK[@]}" version --format '{{.Server.Version}}' 2> /dev/null)
  [[ "$DOCKERV" =~ '^[0-9A-Za-z][0-9A-Za-z_.+-]{0,39}$' ]] || DOCKERV=unknown
}
# the image $1 is here; it is never pulled
image() { "${DK[@]}" image inspect --format '{{.Id}}' "$1" > /dev/null 2>&1; }
# every image that is named is here: otherwise nothing is started, because something could pull or build it
needimages() {
  local i
  for i in "$@"; do
    [ -n "$i" ] && image "$i" || { say "stopped: the image ${i:-of the preset} is not here (nothing is pulled or built)"; return 1; }
  done
}
# a value of the GitHub preset (the pinned image; the list of tools)
presetimage() { /usr/bin/perl -ne 'print "$1\n" if /^image\s*=\s*"(ghcr\.io\/github\/github-mcp-server\@sha256:[0-9a-f]{64})"/' "$PRESET"; }
presettools() { /usr/bin/perl -ne 'print "$1\n" if /^"X-MCP-Tools"\s*=\s*"([a-z_,]+)"/' "$PRESET"; }

# --- the children of this shell ---

# note the job that was just started in the background, so that reap waits for it; helper: it only looks at a port or holds
# one, and may be ended with SIGTERM
child() { CHILDREN+=("$!"); }
helper() { CHILDREN+=("$!"); HELPERS+=("$!"); }
# $1 is a job of this shell that still runs
running() { onepid "$1" && [[ " ${(j: :)jobstates} " == *":$1=running "* ]]; }
# end the helper $1 and wait for it
endhelper() { ! running "$1" || kill -TERM "$1" 2> /dev/null; wait "$1" 2> /dev/null; }
# every noted child has ended; the others than the helpers end by themselves when their containers or their stdin are gone
reap() {
  local p left=0 end=$((SECONDS + T_REAP))
  for p in "${HELPERS[@]}"; do ! running "$p" || kill -TERM "$p" 2> /dev/null; done
  for p in "${CHILDREN[@]}"; do
    while running "$p"; do [ "$SECONDS" -lt "$end" ] || { left=$((left + 1)); break; }; sleep 0.1; done
  done
  CHILDREN=() HELPERS=()
  [ "$left" -eq 0 ] || rec cleanup children unresolved "still_running=$left"
}

# run a long command in the background and wait for it, so that a signal is handled at once
longrun() {
  local rc
  "$@" >> "$TRACE" 2>&1 < /dev/null &
  LONG=$!
  child
  wait "$LONG"; rc=$?
  LONG=
  return "$rc"
}
# the same for a script of the repository that uses docker by its name (scripts/dev.sh): only in the context of the start
devrun() { ctxsame 2>> "$TRACE" && longrun "$@"; }

# Write summary.txt, remove the private folder when everything passed, and return the exit status. Every part of the summary
# is made first, and looked at by itself; then it is written at once, and read back whole.
report_end() {
  local code=0 n=0 keep= rows when mac commit text back; local -a t
  if [ -e "$WK/op.calls" ]; then n=$(grep -c . "$WK/op.calls"); fi
  if [ "$n" = 0 ]; then rec all op-not-called pass "calls=0"; else rec all op-not-called fail "calls=$n"; fi
  # the file has the header and every row that was told
  [ "$(awk 'END { print NR }' "$RES/result.tsv" 2> /dev/null)" = $((NROW + 1)) ] || oops "result.tsv does not have every row"
  rows=$(awk -F '\t' 'NR > 1 && $3 != "pass"' "$RES/result.tsv" 2> /dev/null) && [ -n "$RERR" -o "$(lines "$rows")" = $((NROW - ${COUNT[pass]:-0})) ] || oops "the rows that did not pass could not be read"
  when=$(date -u +%Y-%m-%dT%H:%M:%SZ) && mac="$(sw_vers -productVersion)" && mac+=" $(uname -m)" || oops "the time or the system could not be read"
  commit=$(git -C "$ROOT" rev-parse --short HEAD 2> /dev/null) || commit=unknown
  [ $((${COUNT[fail]:-0} + ${COUNT[not-run]:-0})) -eq 0 ] || code=1
  [ "${COUNT[unresolved]:-0}" -eq 0 ] || code=3
  [ -z "$RERR" ] || code=4
  [ "$code" -eq 0 ] && [ -z "$SIGNALED" ] || keep=1
  t=("$NAME ${RES:t}"
    "ended ${when:-unknown} after $SECONDS s; macOS ${mac:-unknown}; docker server ${DOCKERV:-not used}; commit $commit"
    "pass ${COUNT[pass]:-0}, fail ${COUNT[fail]:-0}, not-run ${COUNT[not-run]:-0}, unresolved ${COUNT[unresolved]:-0}")
  [ -z "$SIGNALED" ] || t+=("stopped by a signal: the items after the last row were not run")
  [ -z "$RERR" ] || t+=("NOT WHOLE: the results could not be written; what is here proves nothing")
  [ -z "$rows" ] || t+=("$rows")
  [ "${COUNT[unresolved]:-0}" -eq 0 ] || t+=("UNRESOLVED: see the README of this script; remove nothing by name")
  [ -z "$keep" ] || t+=("private trace (has paths; do not publish): bin/${WK:t}/trace")
  t+=("end of the summary")
  text=${(F)t}
  print -r -- "$text" 2> /dev/null > "$RES/summary.txt" && back=$(cat "$RES/summary.txt" 2> /dev/null && print -n .) && [ "$back" = "$text"$'\n.' ] || { oops "summary.txt could not be written"; code=4 keep=1; }
  [ -n "$keep" ] || rmtree "$WK" "$WKI" 'm4-run.??????' || say "the private folder is left: bin/${WK:t}"
  cat "$RES/summary.txt" 2> /dev/null
  say "results: bin/manual-results/${RES:t}/"
  return "$code"
}

# HELD is set while something is started and its notes are written: the signal waits for the end of that (unheld)
on_signal() {
  if [ -n "$HELD" ]; then PENDING=1; return; fi
  trap '' INT TERM HUP
  SIGNALED=1
  say "stopped by a signal: cleaning up"
  # only the job of longrun that this shell still waits for
  if running "$LONG"; then kill -TERM "$LONG" 2> /dev/null; fi
  finish
  reap
  report_end
  exit 130
}
unheld() { HELD=; [ -z "$PENDING" ] || { PENDING=; on_signal; }; }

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
  owninit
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
    BAD=()
    (( ! ${only[(Ie)$i]} )) || item$i
  done
  trap '' INT TERM HUP
  finish
  reap
  report_end
}
