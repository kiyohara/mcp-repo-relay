# 4. exec の upstream の、前景の hub の端末と、macOS の別のユーザー（M2）

exec の upstream の子は、子だけの session で起動する（README §10 の D55）。listener の持ち主の確認（D53）は、upstream の port を、子の process group のものか確かめてから使う。自動テストで見られないものを、手で確かめる（設計メモ [design/m2-owner-check.md](design/m2-owner-check.md) の §7.4 と §8.4）。

- #40、#41: 前景の hub を、Ctrl-C で止める、端末を閉じる。どちらでも、hub が子を止め、子と socket が残らない（§7.4）。
- #42〜#44: macOS の別のユーザーが、upstream の `127.0.0.1:<port>` に並べるか、確認がそれを断れるか（§8.4。上の #37）。

**いつ行うか:** #40 と #41 は、O2 の PR の merge の確認のときに、ユーザーに頼む（§7.4）。PR #48 の merge の前に、ユーザーが行った（下の「記録」）。#40 と #41 にかかわる変更（hub の signal の扱い、子の起動と停止）をしたときは、もう一度行う。#42〜#44 は、別のユーザーのアカウントが要る。アカウントは、ユーザーが自分で作る（ワーカーはホストにアカウントを作らない）。作れないときは、#42〜#44 を M4 に回す（README §12 の M4）。

**注（2026-12-23。README §10 の D107）: #42〜#44 は、`scripts/manual/other-user/run.zsh` で行う**（ユーザーが起動する1コマンド。`sudo -u nobody` を相手役にするので、アカウントは作らない。[runbooks/s3.md](runbooks/s3.md) の最後）。下の、別のアカウントを使う手順は、経緯として残す。

## 決まり

- **本物の `op` は呼ばれない。** config に `[secrets]` がなく、token はダミーの値（`github_pat_dummyMANUAL`）をそのまま書く。
- Docker も MCP host も使わない。upstream は、`internal/hub` のテスト用バイナリの子の役（`hub-test-child`。偽 upstream の応答を返す）を使う。
- 相手（別のユーザー）の server は、下の perl のスクリプトだけを使う。受けた接続の要求の行と、`Authorization` ヘッダの有無（値は出さない）だけを出す。
- 終わったら、作業用のフォルダと `/Users/Shared/mrr-other.pl` を消す。別のユーザーのアカウントを消すかは、ユーザーが決める。

## 準備

PR のブランチを checkout したリポジトリのフォルダで、1回だけ行う（`bin/` は gitignore 済み）。どの端末でも、最初に `setopt INTERACTIVE_COMMENTS` を単独で打つ（下の貼るブロックには、コメントがある）。

```sh
scripts/build-darwin.sh                              # bin/mcp-repo-relay
scripts/test-darwin.sh ./internal/hub -- -test.run '^$'   # bin/darwin-test/internal/hub.test（テストは走らせない）
D=$(mktemp -d /tmp/mrr-manual.XXXXXX); mkdir -m 700 "$D/s"; echo "$D"
```

道具を、シェルの関数として定義する（どの端末でも使うので、端末ごとに貼る。端末 B では、先に `D=<端末 A で出た値>` と、リポジトリのフォルダへの `cd` をする）。

```sh
# write $D/srv.toml; $1 $2 = one more flag of the child and its file (-close-after FILE or -listen-after FILE)
mkconf() { cat > "$D/srv.toml" <<EOF
[upstream]
kind = "exec"
command = "$PWD/bin/darwin-test/internal/hub.test"
args = ["hub-test-child", "-port", "\${port}", "-lifetime", "1h", "$1", "$2"]
path = "/mcp"
ready_path = "/.well-known/oauth-protected-resource"
ready_timeout = "60s"

[inject.headers]
"Authorization" = "Bearer github_pat_dummyMANUAL"
EOF
}
# run the hub in the foreground
run_hub() { bin/mcp-repo-relay hub --config "$D/srv.toml" --socket "$D/s/h.sock"; }
# send one MCP ping through the hub and print the status line and the headers
post_hub() { curl -s -o /dev/null -D - --unix-socket "$D/s/h.sock" -X POST -H 'Content-Type: application/json' -H 'Accept: application/json, text/event-stream' -d '{"jsonrpc":"2.0","id":1,"method":"ping"}' http://hub/mcp; }
```

- 子の役の `-close-after FILE` は、FILE ができたら listener と接続を閉じ、自分は生き続ける。`-listen-after FILE` は、FILE ができるまで listen しない（**30 秒たっても FILE ができなければ、子は終わる**）。`-lifetime 1h` は、子が自分で終わるまでの時間（既定の 1 分では短い）。
- hub の stderr の `upstream process started` の行の `pid=` が子の pid、`port=` が upstream の port。
- `post_hub` が子に届いたときは、`HTTP/1.1 200 OK` で、`X-Relay-Error` のヘッダがない。

**#40 と #41 のスクリプト:** `scripts/manual/hub-terminal/` に、#40 と #41 を、準備と合否の判定つきで流すスクリプトがある。手で行うのは、Ctrl-C を押すことと、端末のウィンドウを閉じることだけ。使う前に、上の準備のうち、バイナリを作る2つのコマンドを実行する（`D=...` と関数は要らない）。

- `run.sh 40|41`: `$TMPDIR` の下に作業用のフォルダを作り、記録用の偽の `op` を PATH の先頭に置き、上の `mkconf -close-after "$D/close"` と同じ config を書いて、hub を前景で起動する。終わったら作業用のフォルダを消す。バイナリがないときは、作るコマンドを出して終わる。
- `check.py`: `run.sh` が起動する。端末の session から抜けて、hub が ready になるのを待ち、`post_hub` と同じ要求、子と hub の `ps`、操作の後のプロセスと socket、`hub.log` の行、`op` が呼ばれていないことを見て、1項目ずつ PASS か FAIL を書いた報告を作る。手で行う操作は、端末に `[check] >>>` で始まる行を出して頼む。
- `sim.py 40|41`: スクリプトそのものの確認用。疑似端末（pty）で `run.sh` を流し、Ctrl-C の入力（#40）と、端末を閉じる操作（#41）をプログラムから行う。報告が `RESULT: PASS` なら終了コード 0。本物の端末での実行の代わりにはならない。
- 報告は、リポジトリの `bin/manual/hub-terminal/report-40.txt` と `report-41.txt`（`bin/` は gitignore 済み。毎回上書きする）。報告の最後に `hub.log` を写す。
- **`python3` が要る**（`check.py` と `sim.py`）。macOS では Xcode の Command Line Tools に入っている。`run.sh` は、`python3` がなければ（Command Line Tools のない `/usr/bin/python3` も、ないものとみなす）、何も入れずに終わる。`curl` と `ps` は macOS にあるものを使う。
- 本物の `op`、Docker、MCP host は使わない（上の「決まり」と同じ。token はダミーの `github_pat_dummyMANUAL`）。

## 40. 前景の hub を Ctrl-C で止める

**スクリプトで行う:** 端末で `scripts/manual/hub-terminal/run.sh 40` を実行し、`[check] >>> Press Ctrl-C now` の行が出たら、その端末で Ctrl-C を押す。端末に報告が出て、`RESULT: PASS` なら合格（下の 2〜4 の期待する結果と、hub の終了コードが 0 であることを、すべて見ている）。FAIL の項目があれば、報告の最後の `hub.log` を、下の「失敗の見え方」と照らす。

**手で行う:**

1. 端末 A で `mkconf -close-after "$D/close"`（`$D/close` は作らない）、続けて `run_hub`。`hub is ready` の行を待つ。
2. 端末 B で `post_hub`（`200 OK` を見る）。続けて、`ps -o pid,ppid,pgid,tt,stat,command -p <子の pid>,<hub の pid>` を実行する（hub の pid は、子の行の PPID）。
3. 端末 A で Ctrl-C を押し、続けて `echo $?`。
4. 端末 B で、もう一度 2 の `ps` と、`ls "$D/s"` を実行する。

期待する結果:

- 2: 子の行は、TT が `??`（制御端末がない）、PGID が子の pid、STAT に `s`（session leader）がある。hub の行は、TT が端末 A の名前（`s003` など）、STAT に `+`（前景）がある。
- 3: hub の stderr に、次の4行が出て、`echo $?` が `0`。下は実測の例（`time=` は略）。`stopping the hub` と `stopping on a signal` は別の goroutine が書くので、この2行の前後は入れ替わってよい。`stopping upstream process` と子の終わりの行は、この順。子の `code=0 signal=""` は、子の役が hub の SIGTERM を捕まえて自分で終わった形（子の役は SIGTERM で 0 を返す）。
  ```
  level=INFO msg="stopping the hub"
  level=INFO msg="stopping on a signal" signal=interrupt
  level=INFO msg="stopping upstream process" pid=<子の pid>
  level=INFO msg="upstream process exited" pid=<子の pid> code=0 signal="" requested=true group_empty=true
  ```
- 4: `ps` は見出しの行だけ（子も hub も残っていない）。`ls` は何も出さない（socket が消えた）。

失敗の見え方: 2 で子の TT が端末の名前か、PGID が hub と同じ（子が端末の session にいる）。3 で、`signal=interrupt` の行がない、子の終わりの行が `requested=false` か `level=WARN`、または `stopping upstream process` より前に出る（Ctrl-C の SIGINT が、hub を通らずに子に届いた。子の役は SIGINT でも自分で終わる）。`echo $?` が `0` でない。4 で子が残っている（PPID が 1 になっている）、または socket が残っている。

（3 と 4 の行と結果は、2026-12-06 に、O2 の作業で、端末を使わずに hub を起動し、`kill -INT <hub の pid>` を送って確かめた値。同じ日に、ユーザーが Terminal.app で、`d9a896c` のバイナリを使って、上のスクリプトで行い、全項目が通った（hub の行は TT が `s000`、STAT が `S+`。`signal=interrupt`。hub の終了コードは 0。PR #48 のコメント）。`sim.py 40` の疑似端末でも、同じ結果になった。）

## 41. 前景の hub の端末を閉じる

**スクリプトで行う:** Terminal.app の新しいウィンドウで `scripts/manual/hub-terminal/run.sh 41` を実行し、`[check] >>> Close this terminal window now.` の行が出たら、そのウィンドウを閉じる（「プロセスを終了しますか」と聞かれたら、終了を選ぶ）。報告は端末に出ないので、別の端末で、リポジトリの `bin/manual/hub-terminal/report-41.txt` を読む（`run.sh` が最初に、報告の場所を出す。閉じてから数秒で書かれる）。`RESULT: PASS` なら合格（下の 2 と 4 の期待する結果を、すべて見ている。hub の終了コードは、記録する shell が端末と一緒に終わるので、見ない）。

**手で行う:**

1. 端末 A（Terminal.app の新しいウィンドウ）で、リポジトリのフォルダに移り、`D=...` と関数を貼って、`mkconf -close-after "$D/close"`、続けて `run_hub 2> "$D/hub.log"`（端末を閉じた後も読めるように、stderr をファイルに出す）。
2. 端末 B で `cat "$D/hub.log"` を実行し、`hub is ready` の行と、子の pid を見る。`post_hub`（`200 OK`）と、#40 の 2 の `ps` を実行する。
3. 端末 A のウィンドウを閉じる（「プロセスを終了しますか」と聞かれたら、終了を選ぶ）。
4. 数秒待ってから、端末 B で `ps -o pid,ppid,pgid,tt,stat,command -p <子の pid>,<hub の pid>`、`ls "$D/s"`、`cat "$D/hub.log"` を実行する。

期待する結果: 4 の `ps` は見出しの行だけ。`ls` は何も出さない。`hub.log` の最後に、次の4行がある（端末を閉じたときの SIGHUP で、hub が子を止めた）。下は実測の例（`time=` は略）。`stopping the hub` と `stopping on a signal` の2行の前後は入れ替わってよい（#40 と同じ）。

```
level=INFO msg="stopping the hub"
level=INFO msg="stopping on a signal" signal=hangup
level=INFO msg="stopping upstream process" pid=<子の pid>
level=INFO msg="upstream process exited" pid=<子の pid> code=0 signal="" requested=true group_empty=true
```

失敗の見え方: 子か hub が残っている。socket が残っている。`hub.log` に `stopping the hub` がない（hub が後始末の前に終わった）。`signal=hangup` の行がない（hub が SIGHUP 以外の理由で止まった）。子の終わりの行が `signal=hangup`、`requested=false` か `level=WARN`（SIGHUP が、hub を通らずに子に届いた。子の役は SIGHUP を捕まえないので、届けば `signal=hangup` で終わる）。

（4 の行と結果は、2026-12-06 に、O2 の作業で、端末を使わずに hub を起動し、`kill -HUP <hub の pid>` を送って確かめた値。同じ日に、ユーザーが Terminal.app で、`d9a896c` のバイナリを使って、上のスクリプトでウィンドウを閉じ、全項目が通った（`signal=hangup`。子の終わりの行は `code=0 signal="" requested=true group_empty=true`。PR #48 のコメント）。`sim.py 41` の疑似端末でも、同じ結果になった。SIGHUP の後で Terminal.app がさらに何かを送るかは、直接は見ていない。送っていたとしても、hub の後始末は上の4行のとおりに終わった。）

## 別のユーザーの準備（#42〜#44）

**S3 の前に、もう一度直して、レビューを受ける。この版のままでは実行しない（2026-12-22）。** この印は、この準備と、#42〜#44、「後始末」の `/Users/Shared/mrr-other.pl` の行の全部に掛かる。

1. ユーザーが、「システム設定」の「ユーザとグループ」で、ふつうのユーザー（管理者でない）を作る。以下 `<other>` と書く。
2. 下のスクリプトを、エディタで `/Users/Shared/mrr-other.pl` に保存する（別のユーザーが読めればよい。既定の 644 で足りる）。
3. 端末 C で `su - <other>` を実行し、そのユーザーのパスワードを入れる（以下、端末 C は別のユーザーのシェル）。`id -u` が自分の uid と違うことを確かめる。

```perl
#!/usr/bin/perl
# Bind 127.0.0.1:<port> (or a wildcard) the way an attacker would, and
# optionally serve: count the connections, print each request line and
# whether it had an Authorization header (never its value), answer 200.
# usage: perl mrr-other.pl <port> <mode> [serve]
#   mode: plain  127.0.0.1, SO_REUSEADDR
#         rp     127.0.0.1, SO_REUSEADDR and SO_REUSEPORT
#         any    0.0.0.0, SO_REUSEADDR
#         v6only [::] with IPV6_V6ONLY, SO_REUSEADDR
use strict;
use warnings;
use Socket qw(:DEFAULT IPPROTO_IPV6 IPV6_V6ONLY pack_sockaddr_in6 IN6ADDR_ANY);

my ($port, $mode, $serve) = @ARGV;
die "usage: perl mrr-other.pl <port> plain|rp|any|v6only [serve]\n"
  unless defined $mode && $mode =~ /^(plain|rp|any|v6only)$/;
$| = 1;
my $s;
if ($mode eq "v6only") {
  socket($s, AF_INET6, SOCK_STREAM, 0) or die "socket: $!\n";
  setsockopt($s, IPPROTO_IPV6, IPV6_V6ONLY, 1) or die "setsockopt: $!\n";
  setsockopt($s, SOL_SOCKET, SO_REUSEADDR, 1) or die "setsockopt: $!\n";
  bind($s, pack_sockaddr_in6($port, IN6ADDR_ANY)) or do { print "bind ($mode): $!\n"; exit 1 };
} else {
  socket($s, PF_INET, SOCK_STREAM, 0) or die "socket: $!\n";
  setsockopt($s, SOL_SOCKET, SO_REUSEADDR, 1) or die "setsockopt: $!\n";
  if ($mode eq "rp") { setsockopt($s, SOL_SOCKET, SO_REUSEPORT, 1) or die "setsockopt: $!\n" }
  my $addr = $mode eq "any" ? INADDR_ANY : inet_aton("127.0.0.1");
  bind($s, pack_sockaddr_in($port, $addr)) or do { print "bind ($mode): $!\n"; exit 1 };
}
print "bind ($mode): ok\n";
exit 0 unless defined $serve && $serve eq "serve";
listen($s, 16) or die "listen: $!\n";
print "listening on port $port ($mode); Ctrl-C to stop\n";
my $n = 0;
while (accept(my $c, $s)) {
  $n++;
  my $line = <$c>;
  $line = "" unless defined $line;
  $line =~ s/\r?\n\z//;
  my $auth = "no";
  while (my $h = <$c>) {
    last if $h =~ /^\r?\n\z/;
    $auth = "yes" if $h =~ /^authorization:/i;
  }
  print "connection $n: $line; authorization header: $auth\n";
  print $c "HTTP/1.1 200 OK\r\nContent-Length: 0\r\nConnection: close\r\n\r\n";
  close $c;
}
```

`bind (<mode>): Address already in use` は、bind が断られたこと（`EADDRINUSE`）。`bind (<mode>): ok` は、通ったこと。

## 42. 子が listen している間に、別のユーザーが並べるか

**S3 の前に、もう一度直して、レビューを受ける。この版のままでは実行しない（2026-12-22）。**

hub は、upstream への接続を keep-alive で使い回す。使い回した接続は、張り直さないので確かめ直さない。そのため、相手が並べた後の確かめを見るには、相手の bind の後に、新しい hub の最初の要求を送る。モード（`any` と `v6only`）ごとに、hub を新しく起動する。

1. 端末 A で `mkconf -close-after "$D/close"`、`run_hub`。`port=` を `<port>` とする。**ここでは `post_hub` を送らない。**
2. 端末 C で、`perl /Users/Shared/mrr-other.pl <port> plain` と `perl /Users/Shared/mrr-other.pl <port> rp` を、1回ずつ実行する。
3. 端末 C で `perl /Users/Shared/mrr-other.pl <port> any serve` を実行したまま（`bind (any): ok` か、断られたかを見る）、端末 B で `post_hub` を3回（最初の1回が、この hub の最初の要求）。端末 C を Ctrl-C で止める。端末 A で Ctrl-C。
4. 端末 A で、もう一度 `run_hub`（新しい hub。`<port>` は新しい値になる）。`post_hub` は送らずに、端末 C で `perl /Users/Shared/mrr-other.pl <port> v6only serve` を実行したまま、端末 B で `post_hub` を3回。端末 C を Ctrl-C で止める。端末 A で Ctrl-C。

期待する結果（設計メモ §8.4）:

- 2: どちらも `Address already in use`。
- 3、4: bind は通るか、`Address already in use` で断られるか（どちらも正しい。結果を記録する）。通ったときも、`post_hub` は3回とも `200 OK` で `X-Relay-Error` がなく、端末 C に `connection` の行が出ない（相手が受けた接続は 0。`127.0.0.1` への接続は、`127.0.0.1` に bind した子が受ける）。hub は止まらない。

失敗の見え方（確認の前提が崩れている。記録して報告する）: 2 で bind が通った。3、4 で、端末 C に `connection` の行が出た。`post_hub` が `502` と `X-Relay-Error: upstream_not_verified` を返した（相手の bind が、子の listener の確認を乱した）。

## 43. 起動のときに、別のユーザーが先に port を持つ

**S3 の前に、もう一度直して、レビューを受ける。この版のままでは実行しない（2026-12-22）。**

1. 端末 A で `mkconf -listen-after "$D/listen"`（`$D/listen` は作らない。子は生きているが listen しない）、`run_hub`。`upstream process started` の行の `port=` を `<port>` とする。
2. **30 秒以内に**、端末 C で `perl /Users/Shared/mrr-other.pl <port> plain serve`。
3. 端末 A の hub が終わったら `echo $?`。端末 C を Ctrl-C で止める。

期待する結果:

- 端末 C: `bind (plain): ok` の後、`connection 1: GET /.well-known/oauth-protected-resource HTTP/1.1; authorization header: no` だけ（ready の確かめの要求。token は付かない）。2つ目の接続はない。
- 端末 A: `level=ERROR msg="the listener on the upstream's port could not be verified; stopping the upstream" reason=no_listener ... when=ready` の後、`mcp-repo-relay: starting the upstream failed: upstream port could not be verified: the listener on 127.0.0.1:<port> is not the upstream's (no_listener); the upstream must listen on exactly 127.0.0.1:${port}, ...` が出て、`echo $?` が `2`。子は残らない（`ps -p <子の pid>` が見出しの行だけ）。

失敗の見え方: `hub is ready` が出た（相手の listener を、子のものとして受け入れた）。端末 C の行に `authorization header: yes` がある、または `POST` の行がある。

2 が 30 秒に間に合わなかったときは、子が終わり、hub は `the upstream exited` の類の文で `2` で終わる。製品の失敗ではない。やり直す。

## 44. 運転中に子が listener を閉じ、別のユーザーが port を取る

**S3 の前に、もう一度直して、レビューを受ける。この版のままでは実行しない（2026-12-22）。**

1. 端末 A で `mkconf -close-after "$D/close"`、`run_hub`。`<port>` を控え、端末 B で `post_hub`（`200 OK`）。
2. 端末 B で `touch "$D/close"`。端末 A に `hub-test-child: closed` の行が出るのを待つ（子は生きている）。
3. 端末 C で `perl /Users/Shared/mrr-other.pl <port> plain serve`（`bind (plain): ok` を見る）。
4. 端末 B で `post_hub`。
5. 端末 A の hub が終わったら `echo $?`。端末 C を Ctrl-C で止める。

期待する結果:

- 4: `HTTP/1.1 502 Bad Gateway` と `X-Relay-Error: upstream_not_verified`。
- 端末 C: `connection` の行が出ない（相手が受けた接続は 0。hub は接続を張る前の確かめで断る）。
- 端末 A: `level=ERROR msg="the listener on the upstream's port could not be verified; stopping the upstream" reason=changed`（か `no_listener`）`... when=before_dial` の後、`level=ERROR msg="the upstream was stopped because its port could not be verified"` が出て、最後の行が `mcp-repo-relay: the upstream was stopped because its port could not be verified: the listener on 127.0.0.1:<port> is not the upstream's (changed)`（か `(no_listener)`）。`echo $?` が `3`。子と socket は残らない。

失敗の見え方: 4 が `200` か、`502` でも `X-Relay-Error` が `upstream_unreachable`（確認を通らずに接続した）。端末 C に `connection` の行が出た。hub が終わらない、または `3` 以外で終わる。

## 後始末

**2行目（#42〜#44 の分）は、S3 の前に、もう一度直して、レビューを受ける。この版のままでは実行しない（2026-12-22）。**

```sh
rm -rf "$D"
rm /Users/Shared/mrr-other.pl
```

## 記録

この手順の #43 と #44 の流れ（終了コード、ログ、相手の受けた接続）は、2026-12-06 に、この Mac で、相手を同じユーザーにして確かめた（O2 の作業）。#40 と #41 は、O2 の作業で、端末の操作の代わりに hub へ `kill -INT` と `kill -HUP` を送って、ログと後始末を確かめた後、2026-12-06 に、ユーザーが Terminal.app で本物の端末の操作（Ctrl-C、ウィンドウを閉じる）を行い、全項目が通った（下の表）。別のユーザー（#42〜#44）は、まだ行っていない（未実施のまま M4 を閉じた。2026-12-24。README §10 の D112）。

| # | 結果（日付、macOS の版、`<other>` の uid は自分と違うか） |
|---|---|
| 40 | 2026-12-06。ユーザーが Terminal.app で、`d9a896c` のバイナリを使って `scripts/manual/hub-terminal/run.sh 40` の元になったスクリプトで実行し、全項目 PASS（`signal=interrupt`、hub の終了コード 0、`op` の呼び出し 0 回）。結果は PR #48 のコメント（https://github.com/kiyohara/mcp-repo-relay/pull/48#issuecomment-7447396450）。macOS の版は記録していない。`<other>` は使わない |
| 41 | 2026-12-06。同じ形で `run.sh 41` の元になったスクリプトで実行し、全項目 PASS（`signal=hangup`、`op` の呼び出し 0 回。hub の終了コードは記録できない）。結果は同じコメント。macOS の版は記録していない。`<other>` は使わない |
| 42 | 2 の plain / rp: 3 の any（bind、接続の数）: 4 の v6only（bind、接続の数）: |
| 43 | |
| 44 | |
