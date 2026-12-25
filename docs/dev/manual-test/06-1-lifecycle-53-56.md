# 6. M3 の idle、残りの知らせ、運用コマンド（`ps`、`doctor`、`stop`、`logs`）

自動テストは、実装の PR で足した部品ごとのテスト（偽の `git`、偽 upstream、偽の `docker`、op のモック）と、完了条件の受け入れのテスト（設計メモ [design/m3-lifecycle/](../design/m3-lifecycle/README.md) の §11.1。P9、PR #82 で入った。`internal/cli/acceptance_test.go` の `TestAcceptIdle`、`TestAcceptKill9`、`TestAcceptStop`。exec と偽の `docker` の両方）。受け入れのテストは、idle の行、kill -9 の後の WARN の行、`ps` と `doctor` の出力の全体、`stop` の行を確かめた。下の #54 と #55 の期待する行は、その文面と照らしてある。ここは、端末から本物の relay と hub を動かして、idle の後の終了、kill -9 の後の復旧と知らせ、運用コマンドを、目で確かめる手順（同 §11.6）。

**手順は、まだ実行していない下書き。** 期待する行と終了コードは、コード（`internal/ops`、`internal/cli`、`internal/hub`）の文と照らして書いた。行う人（ユーザー）が、確かめながら直す。時間（「2 分 30 秒」など）は、見る目安で、期限として保証されたものではない。

**いつ行うか（2026-12-09 のオーケストレーターの決め）:** #53〜#56 は、いま行える（偽 upstream を使い、本物の `op`、MCP host、upstream の Docker を使わない）。#57〜#60 は M4（本物の Docker と、本物の host を使う）。

**M4（2026-12-16）: S1 の #57 で使う前に、#53〜#56 を行い、下の道具の関数（`send`、`notehub`、`hubcheck`、`killhub`、`lockstate`、`cleanup` など）の出力が、期待する結果と違ったら知らせる**（設計メモ §0.7 の K10）。関数は、#53〜#56 の結果を見てから直す（いまは直していない）。#53〜#56 は、3つの回に数えない。S1 の前提（§7.1）。

## 決まり

- **#53〜#56 の実行に、本物の `op`、Docker、MCP host は要らない。** ただし、下の「準備」のビルドには Docker（`dev` コンテナ）が要る。同じ版のビルド済みのバイナリ（`bin/mcp-repo-relay` と `bin/darwin-test/internal/hub.test`）があれば、ビルドは省ける。config に `[secrets]` を書かず、token はダミーの値（`github_pat_dummyMANUAL`）をそのまま書く（§4 と同じ。直接書くのは、このダミーの値に限る）。`op://` がないので、hub も `doctor` も `op` を探さない。docker の server がないので、`doctor` は Docker に問い合わせない。
- upstream は、`internal/hub` のテスト用バイナリの偽 upstream の役（`fake-upstream`）に `-hold-lock` を付けて使う（[test-doubles/](../test-doubles/README.md) の §2.2 の「upstream の生死の観測」）。偽 upstream は、`<観測のフォルダ>/<pid>.lock` に排他の lock を持ち、終わるまで放さない。動いているかは、その lock で見て、pid に signal を送らない。lock が空いたことは、ふつうはその upstream が終わったことを示すが、pid がないことや、終わった理由の証明にはならない。止めるときは、そのフォルダに `stop` のファイルを置く（20 ms ごとに見ている。**同じフォルダを使う upstream は、すべて止まる**）。
- **signal を送るのは、#54 の、自分が起動した hub への kill -9 だけ**（下の `notehub` で起動の直後に控え、`killhub` で、送る直前に、控えと2回照らす）。記録か health の pid だけを根拠に、signal を送らない。同じ場面（hub の kill -9 の後の復旧と知らせ）は、自動のテスト（P9。PR #82 で入った `TestAcceptKill9`）が、テストの hub が自分に SIGKILL を送る形で確かめた。ここでの手の kill -9 は、本物の relay と hub で目で見るためのもの。
- state home は、作業用のフォルダの下に置く（`XDG_STATE_HOME` を、どの端末でも設定する）。ふだんの state home には触れない。
- 作業用のフォルダを消すのは、下の「後始末」の `cleanup` だけ（作ったフォルダと同じであること、`stop` の成功、`stop` のファイル、観測の lock が全部空いたこと、を確かめた後）。
- **今回作ったもの以外に作用しうる所:** 準備のビルドは、既にある `bin/mcp-repo-relay` と `bin/darwin-test`（ほかのパッケージのテスト用バイナリも）を作り直す。`touch "$D/obs/stop"` は、`$D/obs` を使う偽 upstream を、どれも止める（今回の upstream だけとは限らない）。`leftovers` を手で消すときは、パスを打たずに `$(sdir <key>)` を使い、key が今回控えたものであることを確かめる。#57 の `docker rm -f` は、今回見たコンテナの ID だけに使う。
- **zsh について:** 対話の zsh は、既定では `#` をコメントとして扱わない。どの端末でも、最初に `setopt INTERACTIVE_COMMENTS` を単独で打つ。下の貼るブロックには、コメントを書いていない（説明は、ブロックの下の箇条）。

## 準備

PR のブランチ（か main）を checkout したリポジトリのフォルダで、1回だけ行う（`bin/` は gitignore 済み）。ビルドは `dev` コンテナ（Docker）を使う。`scripts/build-darwin.sh` は `bin/mcp-repo-relay` を作る。`scripts/test-darwin.sh` は `bin/darwin-test/internal/hub.test` を作り（`-test.run '^$'` で、テストは走らせない）、すでにある `bin/darwin-test` を消して作り直す（ほかのパッケージのテスト用バイナリも消える）。

```sh
scripts/build-darwin.sh
scripts/test-darwin.sh ./internal/hub -- -test.run '^$'
B="$PWD/bin"
D=$(mktemp -d /tmp/mrr-m3.XXXXXX) && DI=$(stat -f '%d:%i' "$D") && mkdir -m 700 "$D/state" "$D/obs" "$D/repo" && echo "B=$B D=$D DI=$DI"
```

最後の行が `B=... D=... DI=...` を出さなければ、ここで止める。出た3つの値（`D` は作ったフォルダの絶対パス、`DI` はその device と inode）を書き留める。`cleanup` は、`D` が今も同じフォルダ（同じ `DI`）であることを求める。

ここから下は、どの端末でも、先に次を実行する（別の端末では、先に `setopt INTERACTIVE_COMMENTS` を打ち、`B=`、`D=`、`DI=` に、上で出た値を入れる）。

```sh
export XDG_STATE_HOME="$D/state"
cd "$D/repo"
```

一時の repo を作る（1回だけ）:

```sh
git init -q "$D/repo"
mkdir -p "$D/repo/.config/mcp-repo-relay"
```

道具の関数（端末ごとに貼る。説明はブロックの下）:

```sh
mkconf() { cat > "$D/repo/.config/mcp-repo-relay/srv.toml" <<EOF
[upstream]
kind = "exec"
command = "$B/darwin-test/internal/hub.test"
args = ["fake-upstream", "http", "--listen-host", "127.0.0.1", "--port", "\${port}", "-hold-lock", "$D/obs"]
path = "/mcp"
ready_path = "/.well-known/oauth-protected-resource"

[inject.headers]
"Authorization" = "Bearer github_pat_dummyMANUAL"

[inject.env]
FAKE_UPSTREAM_MAX_LIFETIME = "0"

[lifecycle]
idle_timeout = "$1"
EOF
}
send() {
  local out i
  out=$(mktemp "$D/send.XXXXXX") || return 1
  { printf '%s\n' '{"jsonrpc":"2.0","id":1,"method":"ping"}'
    i=0; while [ ! -s "$out" ] && [ "$i" -lt 1400 ]; do sleep 0.1; i=$((i+1)); done
  } | "$B/mcp-repo-relay" srv > "$out"
  echo "relay exit=$?"; echo "answer: $(cat "$out")"
}
sdir() { printf '%s\n' "$XDG_STATE_HOME/mcp-repo-relay/$1"; }
records() {
  find "$XDG_STATE_HOME/mcp-repo-relay" -mindepth 1 -maxdepth 1 -type d | while IFS= read -r d; do
    echo "== $d"
    for f in meta.json leftovers; do
      if [ -f "$d/$f" ]; then echo "-- $f:"; cat "$d/$f"; echo; else echo "-- $f: not there"; fi
    done
  done
}
lockstate() { /usr/bin/perl -MFcntl=:flock -e 'open(my $f, "<", $ARGV[0]) or do { print "error: cannot open\n"; exit }; if (flock($f, LOCK_SH|LOCK_NB)) { print "free\n" } elsif ($!{EWOULDBLOCK}) { print "held\n" } else { print "error: $!\n" }' "$1"; }
upstate() { lockstate "$D/obs/$1.lock"; }
locksfree() { /usr/bin/perl -MFcntl=:flock -e 'opendir(my $d, $ARGV[0]) or do { print "error: cannot list $ARGV[0]\n"; exit 2 }; my @n = grep { /\.lock\z/ } readdir($d); closedir($d) or do { print "error: cannot list $ARGV[0]\n"; exit 2 }; my $bad = 0; for my $p (map { "$ARGV[0]/$_" } @n) { if (!open(my $f, "<", $p)) { print "$p: error: cannot open\n"; $bad = 1 } elsif (flock($f, LOCK_SH|LOCK_NB)) { print "$p: free\n" } elsif ($!{EWOULDBLOCK}) { print "$p: held\n"; $bad = 1 } else { print "$p: error: $!\n"; $bad = 1 } } exit $bad' "$1"; }
notehub() {
  HK=$1
  HP=$(/usr/bin/perl -ne 'print $1 if /"hub_pid":\s*(\d+)/' "$(sdir "$HK")/meta.json")
  HS=$(ps -p "$HP" -o lstart=)
  echo "noted: key $HK, hub pid $HP, started $HS"
}
hubcheck() {
  local s m hv c st l w
  [ -n "$HK" ] && [ -n "$HP" ] && [ -n "$HS" ] || { echo "nothing noted: run notehub first"; return 1; }
  [ "$XDG_STATE_HOME" = "$D/state" ] && [ "$(stat -f '%d:%i' "$D")" = "$DI" ] || { echo "the state home is not the one made here"; return 1; }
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
killhub() {
  hubcheck || { echo "not killed: a check did not pass"; return 1; }
  printf 'every check matched what was noted; type yes to kill -9 %s: ' "$HP"
  read -r ans
  [ "$ans" = yes ] || { echo "not killed"; return 1; }
  hubcheck || { echo "not killed: a check did not pass the second time"; return 1; }
  kill -9 "$HP" && echo "killed $HP"
}
rightd() {
  local x
  case "$D" in /*) ;; *) echo "D is not an absolute path: nothing removed"; return 1 ;; esac
  [ -n "$DI" ] && [ ! -L "$D" ] && [ "$(stat -f '%d:%i' "$D")" = "$DI" ] || { echo "D is not the folder made here: nothing removed"; return 1; }
  [ "$XDG_STATE_HOME" = "$D/state" ] || { echo "XDG_STATE_HOME is not the one of D: nothing removed"; return 1; }
  for x in state obs repo; do
    [ -d "$D/$x" ] && [ ! -L "$D/$x" ] || { echo "$D/$x is not a folder made here: nothing removed"; return 1; }
  done
}
cleanup() {
  rightd || return 1
  cd "$D/repo" || { echo "cannot go to the repo made here: nothing removed"; return 1; }
  "$B/mcp-repo-relay" stop || { echo "stop did not end with 0: nothing removed"; return 1; }
  touch "$D/obs/stop" || { echo "the stop file was not placed: nothing removed"; return 1; }
  local i=0
  until locksfree "$D/obs"; do
    i=$((i+1))
    [ "$i" -lt 50 ] || { echo "a lock is still held, or could not be looked at: nothing removed"; return 1; }
    sleep 0.2
  done
  cd / || return 1
  rm -rf "$D" && echo "removed $D" && unset XDG_STATE_HOME
}
```

- `mkconf <idle_timeout>`（`30m`、`2m` など）は、server の定義 `srv` を書く。`FAKE_UPSTREAM_MAX_LIFETIME = "0"` は、偽 upstream が 10 分で自分で終わる既定を止める（残りの upstream を、確かめる間、生かしておくため）。
- `send` は、relay を1つ起動して MCP の ping を1つ送り（host がするように）、答えと、relay の終了コードを、別々に出す。答えは、呼び出しごとに `$D` の下に作るファイルに受ける。stdin は、答えが出るか、0.1 秒の sleep を最大 1,400 回行うまで開けておく（実時間の上限は保証しない。この exec の定義の、relay の起動の予算は 131 秒）。`answer:` に `"id":1` と `"result"` を含む1行が出て、`relay exit=0` なら、relay、hub、upstream を通った（どちらかが欠ければ失敗）。hub を起動したときは、stderr に `mcp-repo-relay: starting the hub for "srv"; 1Password may ask for approval (waiting up to 131s)` の行が出る（`op` は呼ばれない）。この行は、hub のプロセスを起動する前に出るので、hub が起動したことの証明にはならない（`notehub` で確かめる）。答えが来た後に stdin を閉じ、relay は、stdin の終わりの後の 1 秒の猶予の間に残りの答えを待ってから終わる。
- `sdir <key>` は、その key の state dir のパス。`records` は、どの state dir も1つずつ見て、`meta.json` と `leftovers` を出す（表示だけ。`find` の失敗は、関数の終了コードに出ない）。`meta.json` の `hub_pid` が hub の pid、`upstream` の `pid` が upstream（偽 upstream）の pid。`ps` の行の欄には hub の pid がない（残りの知らせの字下げの行には `hub pid <pid>` が出る）。
- `lockstate <file>` は、lock を待たずに共有で試し、`free`、`held`、`error: ...` のどれかを出す（何にも signal を送らない）。`error` は表示の値で、関数の終了コードは、どれでも同じ（終了コードだけでは判定できない）。`upstate <pid>` は、その偽 upstream の lock を見る。`held` は、lock を持っている（動いている）こと。`free` は lock が空いたこと（ふつうは終わったことを示すが、終わった理由や、pid がないことの証明ではない）。lock のファイルは消えない。
- `locksfree <folder>` は、そのフォルダの `*.lock` を全部見て、1行ずつ出す。列挙できて、全部が `free` のときだけ 0 で終わる（lock のファイルが1つもなくても 0）。
- `notehub <key>` は、今回起動した hub の key、pid（その key の `meta.json` の `hub_pid`）、開始時刻（`ps -o lstart`）を、端末の変数 `HK`、`HP`、`HS` に控えて出す。出た開始時刻が、`send` の前に控えた時刻の後であることを、ここで目で確かめる（違えば、#54 に進まない）。
- `hubcheck` は、控えた `HK`、`HP`、`HS` と、いまの値を照らす: state home が `$D` のもの（`DI` も同じ）、`meta.json` の `hub_pid`、health が HTTP 200 で、本文が JSON として読め、その `key` と `pid` が控えと同じ、実行ファイル（`ps -o comm`）が `.../mcp-repo-relay`、開始時刻が控えと同じ、fd 3 の inode とパスが、その state dir の `hub.lock` の inode と実パス（`lsof`。引数と環境は出さない）。どれかが違えば 1。前提: socket は state dir の中の `hub.sock`（作業用のフォルダのパスが短いので、代わりの置き場所の socket は使われない。使われていれば、health の確かめが通らない）。
- `killhub` は、`hubcheck` が通り、`yes` を打ち、もう一度 `hubcheck` が通ったときだけ、控えた pid に kill -9 を送る。hub は lock を持つ間は生きているので、fd 3 の確かめの直後に送る。それでも、最後の照らしから送るまでの間に pid が使い回される隙間は、0 ではない。
- `rightd` は、`D` が作ったフォルダで、この端末の state home がその下にあることだけを確かめる（何も変えない）。`cleanup` は、最初に `rightd` を通す。下の「後始末」で使う。
- 時刻は、どこでも `date`（ローカルの時刻）で控える。`ps -o lstart` もローカルの時刻（タイムゾーンの表示はない）、`hub.log` の `time=` はローカルの時刻に offset が付いた形。`meta.json` の `started`、`ps` の `STARTED` と `LAST REQUEST` は UTC（`Z` つき）。比べるときは、そろえてから比べる。
- 以下で、`<key>` は state dir の名前（16 桁の16進）、`<state dir>` は `$XDG_STATE_HOME/mcp-repo-relay/<key>`。macOS の `/tmp` は `/private/tmp` への symlink なので、`REPO`（`git` が返す realpath）と `lsof` のパスには `/private/tmp/...` が出る。

## 53. `ps`、`doctor`、`logs`、`stop` を、動いている hub で見る

1. `mkconf 30m`、続けて `send`。
2. `"$B/mcp-repo-relay" ps; echo "exit=$?"`
3. `"$B/mcp-repo-relay" doctor; echo "exit=$?"`
4. `"$B/mcp-repo-relay" logs srv; echo "exit=$?"`、続けて `"$B/mcp-repo-relay" logs srv --raw | grep 'upstream output'`
5. `records` で `hub_pid` と upstream の pid を見て、`upstate <upstream の pid>`。
6. `"$B/mcp-repo-relay" stop; echo "exit=$?"`、続けて 2 の `ps` と、5 の `upstate`、`ls "<state dir>"`、`records`。
7. もう一度 `"$B/mcp-repo-relay" stop; echo "exit=$?"`

期待する結果:

- 1: `answer:` の1行と `relay exit=0`。
- 2: 見出しの行 `KEY  REPO  SERVER  STATE  STARTED  LAST REQUEST  UPSTREAM  LOG`（欄の幅は値で変わる）と、1行: `<key>`、`"<repo>"`、`srv`、`running`、起動時刻（UTC の RFC 3339）、最後の要求の時刻、`exec pid=<upstream の pid>`、`hub.log` の大きさ（`1.2KiB` など）。字下げの行はない。`exit=0`。
- 3: 次の行がある（順は、ほぼこのとおり）。`error` の行がなく、`exit=0`。
  ```
  ok    git: "<path>"
  ok    docker: ...                       （見つかったパスか、not found in PATH (no server here needs it)）
  ok    config srv: "<repo>/.config/mcp-repo-relay/srv.toml"
  ok    upstream srv: command "<bin>/darwin-test/internal/hub.test"
  ok    state home "<state home>"
  ok    state directory srv: "<state dir>"
  ok    socket srv: "<state dir>/hub.sock" fits (<n> of 103 bytes)
  ok    hub of key <key> (server srv): running
  ok    hub of key <key> (server srv): hub.log is <size>
  ok    owner check: it works
  ```
- 4: stderr に `mcp-repo-relay: logs: the log of the hub of key <key>: "<state dir>/hub.log"`。stdout に hub の行（`level=INFO msg="hub is ready"` など）が出て、`msg="upstream output"` の行は出ない。`exit=0`。`--raw` では、`msg="upstream output"` の行（偽 upstream が起動したときに書く `listening on 127.0.0.1:<port>` など）も出る。
- 5: `held`。
- 6: stderr に `mcp-repo-relay: stop: key <key> (server srv): stopped: the hub pid <hub の pid> has ended (nobody holds hub.lock)` の1行、`exit=0`。続く `ps` は見出しの行だけ（`exit=0`）。`upstate` は `free`（hub が後始末で止めた）。`ls` に `hub.sock` がない（`hub.lock`、`hub.log`、`meta.json` は残る）。`records` の `meta.json` は残り、`hub_pid` は 5 のまま、`upstream` の `state` が `"none"`（`pid` がない）。
- 7: `mcp-repo-relay: stop: key <key> (server srv): not running: nobody was seen holding hub.lock`、`exit=0`（前の手順の state dir が残っていれば、その key の `not running` の行も出てよい）。

失敗の見え方: 2 で `STATE` が `unknown`（下の字下げの行に理由。`exit=2`）か `busy` のまま。3 で `error` の行があり `exit=2`。6 で `it could not be confirmed that the hub pid ... ended`（`exit=2`。38 秒で見るのをやめる）か、`cannot stop: ...`（`exit=2`。`--state-dir` を渡さない版の relay で起動した hub）。

## 54. kill -9 の後の復旧と、残りの知らせ

1. `mkconf 30m`（#53 のままなら不要）。`"$B/mcp-repo-relay" ps` で、この専用の state home に `running` の行がないことを確かめ、`date` で時刻を控えてから `send`（`relay exit=0` と `answer:` の1行、stderr に `starting the hub for "srv"` の行）。`ps` で `<key>` を控え、`notehub <key>`。出た開始時刻が、控えた時刻の後であることを確かめる（違えば、ここで止めて記録する）。`records` で upstream の `pid`（`<U>`）を控える。以下、`<H>` は `notehub` が出した hub の pid（`$HP`）。
2. `killhub`（照らしが全部、控えと合い、`yes` を打ち、もう一度の照らしも合ったときだけ、kill -9 が送られる。`not killed` なら、ここで止めて記録する）。
3. `upstate <U>`、`ps -p <U> -o lstart=,comm=`
4. `"$B/mcp-repo-relay" ps; echo "exit=$?"`
5. `"$B/mcp-repo-relay" doctor; echo "exit=$?"`
6. `send`（新しい hub が起動する）。続けて `"$B/mcp-repo-relay" logs srv | grep 'earlier hub'`
7. `"$B/mcp-repo-relay" ps; echo "exit=$?"`
8. `"$B/mcp-repo-relay" stop; echo "exit=$?"`（8 の `stopped: ...` の行を確かめてから、9 に進む）
9. 残った upstream を止める: `touch "$D/obs/stop"`。`upstate <U>` が `free` になるのを待つ（20 ms ごとに見ているので、ふつうはすぐ。`error` なら止めて記録する）。続けて `rm "$D/obs/stop"`（残すと、次に起動する upstream がすぐ止まる）。
10. `"$B/mcp-repo-relay" ps; echo "exit=$?"`。消す前に、案内の行の state dir が 1 で控えた key のもの（`$(sdir "$HK")` と同じ）であること、9 で残りが片づいたこと、この server を使う session（relay）がないこと（`send` は終わっている）を確かめてから、`rm "$(sdir "$HK")/leftovers"`（パスは打たない）。もう一度 `ps`。

期待する結果:

- 2: `hubcheck` の2行（`noted: ...` と、`now:   meta.json hub_pid=<H>, health (200, key pid)=<key> <H>, executable=<...>/mcp-repo-relay, started <控えと同じ>, fd 3=<inode> <...>/hub.lock`）が2回出て、その間に `yes` を打ち、`killed <H>`。
- 3: `held`（hub が kill -9 されても、upstream は残る）。`ps -p` は、起動時刻と `hub.test`。
- 4: `STATE` が `left`、`UPSTREAM` が `exec pid=<U>` の行と、その下に字下げの1行、`exit=0`:
  ```
    may be left (from meta.json): hub pid <H> (started <UTC の RFC 3339 の時刻>), server "srv", exec: upstream pid <U> exists (it may be another process that reused the pid); to tell whether it is the upstream, look at its start time and command name with: ps -p <U> -o lstart=,comm=
  ```
- 5: `ok    hub of key <key> (server srv): left` と、`warn  hub of key <key> (server srv): may be left (from meta.json): ...`（4 と同じ文）。`warn` は `exit` を変えない（`exit=0`）。Docker には問い合わせない（`docker ps` の行がない）。残りの知らせに、消すコマンドは出ない。この時点では `leftovers` はまだない（手がかりは `meta.json` にある）。
- 6: `relay exit=0` と `answer:` の1行（stale な socket を消して、新しい hub を起動した）。`logs` に `level=WARN msg="an earlier hub may have left its upstream running; see doctor" entries=1 dropped=0`。
- 7: 新しい hub の行（`running`）の下に、`may be left (from leftovers): hub pid <H> ...`（4 と同じ形）と、`once what may be left is dealt with, and no session uses the server, remove "<state dir>/leftovers"`。`exit=0`。
- 8: `stopped: the hub pid <新しい hub の pid> has ended (nobody holds hub.lock)` の行と、`mcp-repo-relay: stop: key <key> (server srv): may be left (from leftovers): hub pid <H> ...` の行。`exit=0`。`stop` は残りを止めない（`upstate <U>` は、まだ `held`）。
- 9: `free`。
- 10: 1回目の `ps` は `left` の行（`leftovers` の項目が残る。pid が残っていなければ `does not exist`）。`leftovers` を消した後は、見出しの行だけ。

失敗の見え方: 2 で `not killed`（照らしが通らない。kill -9 を送らずに止めて記録する）。4 で行がない、または `unknown`。6 で WARN の行がない。9 より前に `upstate <U>` が `free` になる（何かが残りを止めた。プログラムが止めたとは限らないので、そのまま記録する）。

## 55. idle の後の終了

1. `"$B/mcp-repo-relay" stop`（前の hub を止める。前の config の key の `not running` の行も出てよい）。`mkconf 2m`（config が変わるので、別の key になる）、`send`。`send` が終わった後の `ps` で、この key（`<key>`）と、その行の `LAST REQUEST`（UTC。秒まで。これが idle の期限の基準）を控える。見た時刻（`date`）も書き留める（hub が記録した最後の活動より後なので、基準には使わない）。`records` の、この key の upstream の `pid`（`<U>`）と `hub_pid` を控える（hub が終わると、`meta.json` から upstream の pid が消える）。idle の行の数を控える: `"$B/mcp-repo-relay" logs srv | grep -c 'stopping the hub because it was idle'`。
2. 2 分 30 秒ほど待つ（目安: `idle_timeout` 2 分 + 見張りの間隔、`idle_timeout` の 1/4 で 30 秒。見張りの時刻と後始末の時間は保証されない）。その間に `ps` を見てもよい（`running`。`LAST REQUEST` は 1 で控えたまま）。
3. 次を、この順で見て、それぞれの実時刻（`date`）を書き留める。
   1. `"$B/mcp-repo-relay" logs srv | grep 'stopping the hub because it was idle'`（1 で控えた数より1つ多い。増えた行が、今回の idle の行）。
   2. `lockstate "$(sdir <key>)/hub.lock"`（`free`）。
   3. `records`（この key の `meta.json` の `upstream` の `state` が `"none"`）。
   4. `"$B/mcp-repo-relay" ps; echo "exit=$?"`、`upstate <U>`、`ls "$(sdir <key>)"`。
4. `send`、続けて `"$B/mcp-repo-relay" stop`。

期待する結果:

- 3.1: 今回の idle の行 `level=INFO msg="stopping the hub because it was idle" idle_timeout=2m0s` が1つ増えている。その `time=` を UTC にそろえると、1 で控えた `LAST REQUEST` + 2 分より前でない（`LAST REQUEST` は秒で切り捨てなので、基準を遅く見積もることはない）。この行は、listener を閉じた後、upstream を止めて記録を書く**前**に出る（止まり始めの印で、後始末が済んだことは言わない）。`logs` は、いまの config（2 分）の key の `hub.log` を選び（stderr に `mcp-repo-relay: logs: the log of the hub of key <key>: ...`。前の config の key は `mcp-repo-relay: logs: another hub of the server has key <古い key>: ...` の行で出る）。
- 3.2〜3.4: lock が空き（`free`）、`meta.json` は残って `hub_pid` は 1 のまま、`upstream` の `state` が `"none"`（`pid` がない）。この 3 つがそろって、後始末が済んだと言える。`ps` は見出しの行だけ（`exit=0`）。`upstate` は `free`。`hub.sock` がない。
- 4: `relay exit=0` と `answer:` の1行（新しい hub が起動する）。`stop` が `stopped: ...`。

失敗の見え方: 3 分を過ぎても `ps` が `running`（ほかの要求が来ていないかも見る）。今回の idle の行がない。lock が空かない、`upstream` が `none` にならない、`upstate` が `held`。

## 56. Mac の眠りと idle（仕様 §6.3 の時計。D84）

#55 の 1 の後（`idle_timeout` 2 分）、すぐに Mac を 10 分ほど眠らせる（アップルメニューの「スリープ」）。起きたら、起きた時刻（`date`）を控えて、#55 の 3 を行う。

- 見ること: 今回の idle の行が1つ増え、その `time=`（UTC にそろえる）が、期限（#55 の 1 で控えた `LAST REQUEST` + 2 分）より前でないこと。起きてから、その行の時刻と、lock が空いた時刻、`none` になった時刻を、それぞれ書き留める（起きてから 30 秒ほど、が目安。見張りの時刻は保証されない）。
- ログからは、どちらの時計（壁時計か monotonic）で idle になったかは分からない（仕様 §6.3 は、眠りの間は monotonic が進まない見込みで、壁時計の差で idle になると書く。その見込みを、この時刻の記録で確かめる材料にする）。
- 時刻を手で戻す確かめは、システムの設定の変更なので行わない。

## 実測（#53〜#56）

| # | 実測（版、日付）。期待と違ったときは、止まった段、終了コード、この手順書にある固定の行と語のどれが出たか、だけを書く（§7 の頭の決まり。出た行は写さない） |
|---|---|
| 53 | 合格（2026-12-22。`pre-s1/run.zsh`。結果 §4） |
| 54 | 合格（同上） |
| 55 | 合格（同上）。`idle_timeout` 2 分で、最後の要求から 150.7 秒で idle の行が出た |
| 56 | 行わない（2026-12-22） |

## 後始末（#53〜#56）

作業用のフォルダを作った端末（`D` と `DI` を持つ端末）で、`cleanup` を1回打つ。ほかの端末の relay（`send`）が終わっていることを、先に確かめる。

`cleanup` は、次を順に確かめ、どれかが通らなければ、何も消さずに、その理由の1行を出して戻る: `D` が絶対パスで、今の `stat -f '%d:%i'` が `DI` と同じ。`XDG_STATE_HOME` が `$D/state`。`$D` の `state`、`obs`、`repo` が symlink でないフォルダ。`$D/repo` で `stop` が 0 で終わる（どの key も `stopped: ...` か `not running: ...`）。`$D/obs/stop` を置けた。`$D/obs` を列挙でき、その `*.lock` が全部 `free` になる（0.2 秒おきに 50 回まで見る。`locksfree` の行が出る）。全部が通ったときだけ、`cd /` の後に `rm -rf "$D"` で消し、`removed ...` を出す。

途中で戻ったときは、出た行と、そこまでの出力を記録し、原因を確かめてから、もう一度 `cleanup` を打つ（`stop` のファイルは残ってよい。フォルダごと消える）。
