# The items of run.zsh: #47 and #48 of docs/dev/manual-test/. Each has a work
# folder and a state home of its own (dnew in lib/hub.zsh), with small
# repositories made there; no other repository is touched. The upstream is the
# fake one of internal/hub's test binary; the definition has no [secrets] and a
# dummy token, so op is never looked for.
#
# The key that is expected is not taken from the relay: it is computed here from
# the rule of the README (section 6.1): the first 16 hex digits of
# sha256(<root>\0<server name>\0<content of the definition>).

NAME=keys
ABOUT="For the orchestrator (an agent): the key of a server with the real git (root, subfolder, worktree, submodule, linked root), and with a --root in other upper and lower case (docs/dev/manual-test/, #47 and #48). No op, no sudo, no Docker, no MCP host."
ITEMS=(
  "47 the key with the real git: root, subfolder, worktree, submodule, linked root"
  "48 the key when --root differs only in upper and lower case"
)

prepare() {
  local g
  g=$(whence -p git) && [[ "$g" == /* ]] && GITV=$(git version 2>> "$TRACE") && GITV=${${GITV#git version }%% *} && [ -n "$GITV" ] || { say "stopped: git is not in PATH, or does not run"; return 1; }
  [ -x "$B/mcp-repo-relay" ] && [ -x "$B/darwin-test/internal/hub.test" ] || {
    say "stopped: the binaries are not built (this script does not build). Build them with:"
    say "  scripts/build-darwin.sh"
    say "  scripts/test-darwin.sh ./internal/hub -- -test.run '^\$'"
    return 1
  }
}

# every hub of the state home made here is asked to stop, and then cleanup (lib/own.zsh) sees that the upstreams have
# ended, and removes the folder
finish() {
  [ -n "$D" ] || return 0
  if tr_ rightd && ( cd "$D/repo" && tr_ "$B/mcp-repo-relay" stop --all ) && tr_ hubsfree && tr_ cleanup; then :; else
    cd "$ROOT"
    rec cleanup folder unresolved "folder=${D:t}"
  fi
  D=
}
# nobody holds the lock of a hub in the state home made here
hubsfree() {
  local f
  for f in "$D/state/mcp-repo-relay"/*/hub.lock(N); do [ "$(lockstate "$f")" = free ] || { echo "a hub.lock is not free"; return 1; }; done
}

# git for making the repositories: without the settings of the user (a commit there may want a signature, or run a hook).
# The relay calls git by itself, with the settings of the user, as in real use.
mkgit() { GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1 git -c user.name=manual -c user.email=manual@example.invalid -c commit.gpgsign=false -c protocol.file.allow=always "$@"; }
# the definition srv in the repository $1: the same bytes in each
mkconf() {
  mkdir -p "$1/.config/mcp-repo-relay" && print -r -- '[upstream]
kind = "exec"
command = "'"$B"'/darwin-test/internal/hub.test"
args = ["fake-upstream", "http", "--listen-host", "127.0.0.1", "--port", "${port}", "-hold-lock", "'"$D"'/obs"]
path = "/mcp"
ready_path = "/.well-known/oauth-protected-resource"

[inject.headers]
"Authorization" = "Bearer github_pat_dummyMANUAL"

[inject.env]
FAKE_UPSTREAM_MAX_LIFETIME = "15m"' > "$1/.config/mcp-repo-relay/srv.toml"
}
# the key of the root $1 by the rule of the README; the root is taken as it is written
keyof() { /usr/bin/perl -MDigest::SHA=sha256_hex -e 'my ($r, $n, $f) = @ARGV; open(my $h, "<", $f) or exit 1; local $/; print substr(sha256_hex("$r\0$n\0" . <$h>), 0, 16), "\n"' "$1" srv "$1/.config/mcp-repo-relay/srv.toml"; }

# One MCP ping through a relay in the folder $1; the other arguments go to the relay. It starts the hub when none runs.
# SO and SE: what came; RC: the exit status
pingin() {
  local out=$D/ping.out dir=$1; shift
  : > "$out"; rm -f -- "$D/ping.end"
  # its stdin stays open until there is an answer, or until it has ended without one
  { print -r -- '{"jsonrpc":"2.0","id":1,"method":"ping"}'
    local i=0; while [ ! -s "$out" ] && [ ! -e "$D/ping.end" ] && [ "$i" -lt 600 ]; do sleep 0.1; i=$((i+1)); done
  } | ( cd "$dir" && "$B/mcp-repo-relay" srv "$@"; r=$?; : > "$D/ping.end"; exit "$r" ) > "$out" 2> "$D/ping.err"
  RC=${pipestatus[2]} SO=$(cat "$out") SE=$(cat "$D/ping.err")
  print -r -- "ping -> $RC"$'\n'"$SO"$'\n'"$SE" >> "$TRACE"
}
ck_ping() { ck relay-ends-with-0 [ "$RC" = 0 ]; ck answer has "$SO" '"result"'; }
# yes or no: that relay started a hub
startedhub() { if has "$SE" 'starting the hub for "srv"'; then echo yes; else echo no; fi; }
# the keys that have a state folder, in order, and how many hubs run (by ps)
keys() { print -rl -- "$D/state/mcp-repo-relay"/*(N/:t); }
hubs() { local o; o=$("$B/mcp-repo-relay" ps 2>> "$TRACE") || { echo unknown; return; }; print -r -- "$o" >> "$TRACE"; lines "$o" '[0-9a-f]* srv *running *'; }

# stop every hub, and see that as many as $3 were stopped, and that none is left: the scene $2 of the item $1
stopall() {
  local o rc
  o=$( cd "$D/repo" && "$B/mcp-repo-relay" stop --all 2>&1 ); rc=$?
  print -r -- "$o" >> "$TRACE"
  ck exit-0 [ "$rc" = 0 ]; ck stopped [ "$(lines "$o" '*: stopped: the hub pid *')" = "$3" ]; ck locks-free hubsfree; ck none-runs [ "$(hubs)" = 0 ]
  ckrow "$1" "$2" "exit=$rc" "stopped=$(lines "$o" '*: stopped: the hub pid *')"
}

item47() {
  if repos47; then steps47; else rec 47 repositories not-run "stage=git" "git=$GITV"; fi
  finish
}
# A repository with a commit, a subfolder, a worktree beside it, a submodule in it, and a link to its root
repos47() {
  tr_ dnew && mkdir -p "$D/repo/sub/folder" "$D/lib" && tr_ mkgit init -q "$D/lib" &&
    print a > "$D/lib/a" && tr_ mkgit -C "$D/lib" add a && tr_ mkgit -C "$D/lib" commit -q -m a &&
    print a > "$D/repo/sub/folder/a" && tr_ mkgit -C "$D/repo" add sub &&
    tr_ mkgit -C "$D/repo" submodule --quiet add "$D/lib" module && tr_ mkgit -C "$D/repo" commit -q -m a &&
    tr_ mkgit -C "$D/repo" worktree add -q --detach "$D/tree" && ln -s "$D/repo" "$D/link" &&
    mkconf "$D/repo" && mkconf "$D/tree" && mkconf "$D/repo/module"
}
steps47() {
  local p=${D:A}
  place root "$D/repo" "$p/repo" yes 1
  place subfolder "$D/repo/sub/folder" "$p/repo" no 1
  place worktree "$D/tree" "$p/tree" yes 2
  place submodule "$D/repo/module" "$p/repo/module" yes 3
  place linked-root "$D/link" "$p/repo" no 3
  stopall 47 stop 3
}
# A relay in the folder $2, without --root. $3 is the root that is expected (git tells it, too), $4 whether it starts a hub,
# and $5 how many hubs run then
place() {
  local top k known n
  top=$(cd "$2" && git rev-parse --show-toplevel 2>> "$TRACE") && top=${top:A}
  k=$(keyof "$3")
  known=$(keys)
  pingin "$2"; ck_ping
  ck git-tells-the-root [ "$top" = "$3" ]
  ck starts-a-hub [ "$(startedhub)" = "$4" ]
  if [ "$4" = yes ]; then ck new-key hasnot "$known" "$k"; else ck known-key has "$known" "$k"; fi
  ck key eval '[[ "$k" =~ "^[0-9a-f]{16}$" ]] && has "$(keys)" "$k"'
  ck recorded-root [ "$(meta "$k" root 2>> "$TRACE")" = "$3" ]
  n=$(hubs); ck hubs [ "$n" = "$5" ]; ck keys [ "$(lines "$(keys)")" = "$5" ]
  ckrow 47 "$1" "root=${${3#${D:A}/}//\//.}" "starts_a_hub=$(startedhub)" "hubs=$n" "git=$GITV"
}

# The same folder by two spellings, REPO and repo (its name on the disk). Which key a spelling gives is what is looked for,
# not a condition: key_of tells it. What must hold is that every relay gets an answer (docs/dev/manual-test/: nothing breaks,
# at most there is one hub more). The first two are there at the same time; before each of the others every hub is stopped,
# so that its relay starts one.
item48() {
  local p
  tr_ dnew && mkconf "$D/repo" || { rec 48 root-as-on-disk not-run "stage=folder"; finish; return; }
  p=${D:A}
  if [ "$(stat -f '%d:%i' "$D/REPO" 2>> "$TRACE")" != "$(stat -f '%d:%i' "$D/repo")" ]; then
    rec 48 root-as-on-disk not-run "stage=case-sensitive-volume"; finish; return
  fi
  K1=$(keyof "$p/repo") K2=$(keyof "$p/REPO")
  spell root-as-on-disk "$D" --root "$D/repo"
  spell root-other-case "$D" --root "$D/REPO"
  stopall 48 stop-1 "$(hubs)"
  spell root-other-case-from-inside "$D/REPO" --root "$D/REPO"
  stopall 48 stop-2 "$(hubs)"
  spell git-from-other-case "$D/REPO"
  stopall 48 stop-3 "$(hubs)"
  finish
}
# a relay in the folder $2, with the other arguments; the scene $1
spell() {
  local scene=$1 dir=$2 before after k of=other err=none
  shift 2
  before=$(running_keys)
  pingin "$dir" "$@"; ck_ping
  after=$(running_keys)
  # the key: of the log that the relay names when the hub did not start; else of the new hub; else of the one that was there
  k=$(print -r -- "$SE" | /usr/bin/perl -ne 'if (m{/mcp-repo-relay/([0-9a-f]{16})/hub\.log"}) { print $1; exit }')
  [ -n "$k" ] || k=$(print -r -- "$after" | grep -vxF -- "${before:-none}")
  [ -n "$k" ] || k=$before
  case "$k" in "$K1") of=repo ;; "$K2") of=REPO ;; esac
  if has "$SE" "the key of the working directory, --name and the definition is not --key"; then err=hub-computes-another-key; elif [ "$RC" != 0 ]; then err=another; fi
  ck known-key [ "$of" != other ]
  ckrow 48 "$scene" "key_of=$of" "exit=$RC" "starts_a_hub=$(startedhub)" "hubs=$(hubs)" "error=$err"
}
running_keys() { "$B/mcp-repo-relay" ps 2>> "$TRACE" | /usr/bin/perl -ne 'print "$1\n" if /^([0-9a-f]{16}) .* srv +running /'; }
