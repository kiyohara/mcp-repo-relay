# What the scenes may remove, move and signal. Sourced by run.zsh and scene.zsh.
#
# Everything that a scene makes is under one folder, BASE, which run.zsh made:
# /private/tmp/mrr-t.XXXXXX (short, because sockets are in it). BASEI is its
# device and inode, and MARK the random name of a file in it that only this run
# knows. Each scene has a folder W of its own in BASE, with WINODE. A path that
# is not shown to be in W is not touched: the scene ends at once with a [BAD].

stopscene() { print -r -- "[BAD] $*"; exit 97; }

# BASE is the folder that this run made
baseok() {
  [[ "$BASE" =~ '^/private/tmp/mrr-t\.[A-Za-z0-9]{6}$' ]] && [[ "$MARK" =~ '^mark-[0-9a-f]{32}$' ]] && [ -n "$BASEI" ] &&
    [ -d "$BASE" ] && [ ! -L "$BASE" ] && [ -O "$BASE" ] && [ "$(stat -f '%d:%i' "$BASE")" = "$BASEI" ] && [ -f "$BASE/$MARK" ]
}
# W is the folder of this scene, in BASE
wok() {
  baseok && [[ "$W" == "$BASE"/w.?????? ]] && [[ "${W:t}" =~ '^w\.[A-Za-z0-9]{6}$' ]] && [ -n "$WINODE" ] &&
    [ -d "$W" ] && [ ! -L "$W" ] && [ -O "$W" ] && [ "$(stat -f '%d:%i' "$W")" = "$WINODE" ]
}
# set IN to the path $1 with its folder resolved (a link itself is not followed), when that is in W; else end the scene
inw() {
  local h t=${1:t}
  wok || stopscene "the folder of the scene is not the one made: nothing is touched"
  [[ "$1" == /* && "$1" != */ ]] && [ -n "$t" ] && [ "$t" != . ] && [ "$t" != .. ] || stopscene "not a path in the folder of the scene: nothing is touched"
  h=${1:h}; h=${h:A}
  [[ "$h/" == "$W/"* ]] || stopscene "outside of the folder of the scene: nothing is touched"
  IN=$h/$t
}
# remove files, links (the link only) and folders in W
del() {
  local p; local IN
  [ "$#" -gt 0 ] || stopscene "del without a path"
  for p in "$@"; do
    inw "$p"
    if [ -L "$IN" ] || [ -f "$IN" ]; then rm -f -- "$IN"
    elif [ -d "$IN" ] && [ "${IN:A}" = "$IN" ]; then rm -rf -- "$IN"
    else stopscene "nothing to remove at that path"; fi
  done
}
# rename $1 to $2, both in W; $2 must not be there
move() {
  local from; local IN
  inw "$1"; from=$IN
  inw "$2"
  [ -e "$from" ] && [ ! -e "$IN" ] && [ ! -L "$IN" ] || stopscene "the move is not as expected"
  mv -- "$from" "$IN"
}
# remove W, and BASE: only when every check holds; what does not fit is left, and told
delw() { cd / && wok && rm -rf -- "$W" || print -r -- "[BAD] the folder of the scene is left"; }
delbase() { cd / && baseok && rm -rf -- "$BASE" || { print -r -- "[BAD] the folder of this run is left"; return 1; }; }

# The processes that the scene started itself, noted right after the start
typeset -ga KIDS
kid() { [[ "$1" =~ '^[1-9][0-9]*$' ]] && [ "$1" -gt 1 ] || stopscene "not the pid of a child"; KIDS+=("$1"); }
# send the signal $1 to the noted child $2, if it still runs as a job of this shell; an empty or other pid gets nothing
endkid() {
  [[ "$1" =~ '^(TERM|KILL)$' ]] && [[ "$2" =~ '^[1-9][0-9]*$' ]] && [ "$2" -gt 1 ] && (( ${KIDS[(Ie)$2]} )) || return 1
  [[ " ${(j: :)jobstates} " == *":$2=running "* ]] && [ "$(/bin/ps -p "$2" -o ppid= | tr -d ' ')" = "$$" ] || return 1
  kill "-$1" "$2"
}
