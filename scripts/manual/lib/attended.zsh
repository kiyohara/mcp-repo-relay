# Functions of the hand steps in docs/dev/manual-test/ that no script here calls
# (the foreground hub, a server definition with another port, one MCP ping, and
# the counts of section 8). They are kept with their scenes in test/, so that a
# change of own.zsh, which they build on, is tried on them too. Source own.zsh
# first.

fgkey() { local k; k=$(cat "$D/s/$1.key") && [[ "$k" =~ '^[0-9a-f]{32}$' ]] && grep -qxF "front $k" "$D/keys" || { echo "no key for $1: run fgnew $1 first" >&2; return 1; }; print -r -- "$k"; }
fgnew() {
  local k
  [ ! -e "$D/s/$1.key" ] || { echo "$1 is used already: take another name"; return 1; }
  k=$(/usr/bin/openssl rand -hex 16) && [[ "$k" =~ '^[0-9a-f]{32}$' ]] && echo "front $k" >> "$D/keys" && echo "$k" > "$D/s/$1.key" || { echo "no key was made: do not run fghub $1"; return 1; }
  echo "key of $1: $k"
}
fghub() {
  local k
  k=$(fgkey "$1") && dsame || { echo "not started"; return 1; }
  ( set -C; : > "$D/s/$1.started" ) || { echo "not started: one start for one name; take another name with fgnew"; return 1; }
  "$B/mcp-repo-relay" hub --config "$D/repo/.config/mcp-repo-relay/$2.toml" --key "$k" --socket "$D/s/$1.sock"; echo "exit=$?"; date
}
fgps() { local k; k=$(fgkey "$1") && dsame || return 1; "${DK[@]}" ps -a --no-trunc --filter "label=mcp-repo-relay.key=$k" --format '{{.ID}} {{.Names}}'; echo "docker ps exit=$?"; }
fgid() { local k; k=$(fgkey "$1") && noteid "$k"; }
dsend() { exkey srv && send; }
bgp30() {
  exkey p30 && echo starting >> "$D/bg" || { echo "not started"; return 1; }
  sleep 200 | "$B/mcp-repo-relay" p30 > /dev/null &
  RP=$!
  echo "pid $RP" >> "$D/bg" || { echo "UNRESOLVED: the pid $RP could not be noted; keep $D and tell it"; return 1; }
  echo "RP=$RP"
}
cnt() {
  local n; local -a st
  n=$(ps -axww -o comm= | grep -c -E "(^|/)$1\$"; st=(${pipestatus}); print -r -- "ps=${st[1]} grep=${st[2]}")
  st=(${(f)n})
  if [ "${#st}" -eq 2 ] && [[ "${st[1]}" =~ '^[0-9]+$' ]] && [[ "${st[2]}" =~ '^ps=0 grep=[01]$' ]]; then echo "$1: ${st[1]}"; else echo "$1: failed (${st[-1]})"; return 1; fi
}
dcnt() {
  [[ "$1" =~ '^[0-9a-f]{16}$' ]] || { echo "containers: failed (not a key of 16 hex digits)"; return 1; }
  ( unset -m 'DOCKER_*' && [ -z "$(typeset +m 'DOCKER_*')" ] || { echo "containers: failed (the DOCKER_ variables are still set)"; exit 1; }
    "${DK[@]}" ps -a --no-trunc --filter "label=mcp-repo-relay.key=$1" --format '{{.State}}' && echo "containers: ok" || { echo "containers: failed (docker ps)"; exit 1; } )
}
