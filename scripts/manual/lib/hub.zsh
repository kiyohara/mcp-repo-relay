# A hub of one's own: a temporary folder with a git repository and a state
# home, a relay that starts the hub, and the checks before a hub is killed
# with SIGKILL. Source own.zsh first. B is the folder of mcp-repo-relay.

# where the work folders go (set here, so that the environment cannot; the scenes of test/ set it to a folder of theirs)
DBASE=/tmp
# make D (short, because the socket is in it; DI is its device and inode), and use its state home, TMPDIR and repository
dnew() {
  local d
  d=$(mktemp -d "$DBASE/mrr-m3.XXXXXX") && DI=$(stat -f '%d:%i' "$d") && mkdir -m 700 "$d/state" "$d/obs" "$d/repo" "$d/tmp" || { echo "the work folder was not made"; return 1; }
  D=$d
  export XDG_STATE_HOME="$D/state" TMPDIR="$D/tmp"
  # with one of these, git (here, and in the relay) could work on another repository
  unset -m 'GIT_*'
  git init -q "$D/repo" && mkdir -p "$D/repo/.config/mcp-repo-relay" && cd "$D/repo" || { echo "the repository was not made"; return 1; }
}

# one MCP ping through a relay, which starts the hub when none runs (for the fake upstream of pre-s1; it needs no token)
send() {
  local out i
  out=$(mktemp "$D/send.XXXXXX") || return 1
  { printf '%s\n' '{"jsonrpc":"2.0","id":1,"method":"ping"}'
    i=0; while [ ! -s "$out" ] && [ "$i" -lt 1400 ]; do sleep 0.1; i=$((i+1)); done
  } | "$B/mcp-repo-relay" srv --root "$D/repo" > "$out"
  echo "relay exit=$?"; echo "answer: $(cat "$out")"
}

# Start a relay of srv in the background and send it nothing: it starts the hub before it reads a message. Its stdin stays
# open until relayend, or for about 200 s. The key and the pid are noted, as dockerleft and bgdone want it. Output: $D/err.$1
# Only when no container has the key yet, and while the context, by which the hub finds its Docker, is the one of the start:
# looked at once more right before the relay is started.
relayhold() {
  ctxsame && exkey srv fresh && ctxsame && echo starting >> "$D/bg" || { echo "not started"; return 1; }
  { i=0; while [ -d "$D" ] && [ ! -e "$D/end.$1" ] && [ "$i" -lt 1800 ]; do sleep 0.1; i=$((i+1)); done } | "$B/mcp-repo-relay" srv --root "$D/repo" > "$D/out.$1" 2> "$D/err.$1" &
  RP=$!
  echo "pid $RP" >> "$D/bg" || { echo "UNRESOLVED: the pid $RP could not be noted; keep $D and tell it"; return 1; }
  echo "RP=$RP"
}
# close the stdin of the relay $1 (pid RP), wait for it (up to T_RELAY seconds), and return its exit status; 124 when it
# still runs: then bgdone does not confirm the end either, and the folder is kept
relayend() { rightd && mark "$D" "$DI" "end.$1" || return 99; jobwait "$RP" "$T_RELAY"; }

# the row of the key $1 in ps, as words: PR (4 = STATE, 6 = LAST REQUEST, 7... = UPSTREAM); fails when there is none, or more
psrow() {
  local out; local -a rows
  PR=()
  out=$("$B/mcp-repo-relay" ps) || return 1
  rows=(${(M)${(f)out}:#$1 *})
  [ "${#rows}" -eq 1 ] || return 1
  PR=(${=rows[1]})
}
# a field of the record of the key $1
meta() { local k=$1; shift; tool json "$(sdir "$k")/meta.json" "$@"; }

# remove the note `leftovers` of the key $1, in the state home made here only (rightd looks at the folders above; none of
# them, nor the file, may be a link)
forget() {
  local s
  [[ "$1" =~ '^[0-9a-f]{16}$' ]] && rightd && s=$(sdir "$1") && [ -d "$s" ] && [ ! -L "$s" ] && plain "$s/leftovers" && rm -- "$s/leftovers"
}

# free, held or error: whether the file $1 can be locked (tried with a shared lock, without waiting)
lockstate() { /usr/bin/perl -MFcntl=:flock -e 'open(my $f, "<", $ARGV[0]) or do { print "error: cannot open\n"; exit }; if (flock($f, LOCK_SH|LOCK_NB)) { print "free\n" } elsif ($!{EWOULDBLOCK}) { print "held\n" } else { print "error: $!\n" }' "$1"; }
upstate() { lockstate "$D/obs/$1.lock"; }

# note the hub of the key $1: its pid and its start time, which must not be before $2 (the time, in seconds since the epoch,
# noted right before the relay that started it)
notehub() {
  local e
  HK=; HP=; HS=
  [[ "$1" =~ '^[0-9a-f]{16}$' ]] && [[ "$2" =~ '^[0-9]+$' ]] || { echo "not noted: no key, or no time"; return 1; }
  HP=$(/usr/bin/perl -ne 'print $1 if /"hub_pid":\s*(\d+)/' "$(sdir "$1")/meta.json")
  [[ "$HP" =~ '^[1-9][0-9]*$' ]] && HS=$(ps -p "$HP" -o lstart=) && [ -n "$HS" ] && e=$(tool epoch "$HS") || { HP=; HS=; echo "not noted: no hub pid, or no such process"; return 1; }
  [ "${e%.*}" -ge "$2" ] || { HP=; HS=; echo "not noted: that process started before the relay did"; return 1; }
  HK=$1
  echo "noted: key $HK, hub pid $HP, started $HS"
}
# the noted hub is still the one that runs: the state home, the pid in meta.json, the answer of health, the executable, the
# start time, and the lock file that it holds as fd 3
hubcheck() {
  local s m hv c st l w
  [ -n "$HK" ] && [ -n "$HP" ] && [ -n "$HS" ] || { echo "nothing noted: run notehub first"; return 1; }
  [ "$XDG_STATE_HOME" = "$D/state" ] && samef "$D" "$DI" || { echo "the state home is not the one made here"; return 1; }
  s=$(sdir "$HK")
  m=$(/usr/bin/perl -ne 'print $1 if /"hub_pid":\s*(\d+)/' "$s/meta.json")
  hv=$(curl -s --max-time 2 -w '\n%{http_code}' --unix-socket "$s/hub.sock" http://hub/_relay/health | /usr/bin/perl -MJSON::PP -0777 -ne 'my ($b, $c) = /\A(.*)\n(\d{3})\z/s or exit 1; $c eq "200" or exit 1; my $j = eval { decode_json($b) }; ref $j eq "HASH" or exit 1; print "$j->{key} $j->{pid}"')
  c=$(ps -p "$HP" -o comm=)
  st=$(ps -p "$HP" -o lstart=)
  l=$(/usr/sbin/lsof -a -p "$HP" -d 3 -Fin 2>/dev/null | /usr/bin/perl -ne 'print "$1 " if /^i(\d+)$/; print $1 if /^n(.*)$/')
  w="$(stat -f '%i' "$s/hub.lock") $(cd "$s" && pwd -P)/hub.lock"
  echo "noted: key $HK, pid $HP, started $HS"
  echo "now:   meta.json hub_pid=$m, health (200, key pid)=$hv, executable=$c, started $st, fd 3=$l"
  [ "$m" = "$HP" ] && [ "$hv" = "$HK $HP" ] && [ "$st" = "$HS" ] && [ "$l" = "$w" ] && case "$c" in */mcp-repo-relay) true ;; *) false ;; esac
}
# SIGKILL to the noted hub, only when two checks in a row match what was noted
killhub() {
  hubcheck || { echo "not killed: a check did not pass"; return 1; }
  hubcheck || { echo "not killed: a check did not pass the second time"; return 1; }
  onepid "$HP" && kill -9 "$HP" && echo "killed $HP"
}
