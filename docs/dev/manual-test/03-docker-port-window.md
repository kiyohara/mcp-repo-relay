# 3. port の窓についての Docker の前提を、本物の Docker で確かめる（M4）

README §7 の「docker 方式の port」の行と D52 は、次の前提に立っている。どちらも本物の Docker では確かめていない（README §12 の M4）。→ Docker Desktop で確かめた（2026-12-22。下の表と [results/m4.md](results/m4.md) の §2.2。決定は README §10 の D105）。

- **起動のとき:** Docker が、公開した host の port を、`docker port` が返した時点から持ち続ける。だから exec のような起動の窓はない。
- **運転中と終了のとき:** hub は `docker run` の CLI の終了で、upstream の終わりに気づく。host の port が、それより前に空くなら、exec と同じ形の窓がある（PR #32 のコメントの「別の窓」の確認）。

あわせて、host の port を持つのがどのプロセスかを記録する。README §10 の D53 の確認（listener が、hub が起動した upstream の process group のものか）は、docker ではそのままでは当たらない見込みで、その材料にする（調査メモ [investigation/m1-port-window.md](investigation/m1-port-window.md) の §9 の判断点 7）。

手順は、まだ実行していない下書き。M4 で実行する人が、確かめながら直す。**実行するのはユーザーだけで、S2 で行う（§7.3。J1 の 1c の (i)、J2。ワーカーは実行しない）。** 【本物のコンテナ】（`golang:1.26.11` だけ。token も github-mcp-server の image も使わない）。

## 決まり（#32 と #33 の手順）

**この決まりは、#32 と #33 の port の窓の手順だけのもの。** この節に置いた、ほかの2つには当てはまらない: S1 で見る、本物の github-mcp-server のコンテナの port の持ち主（#33 の後の箇条。E2E の run の中）と、「#38 の手順（S2）」（本物の image と hub を、外向きを止めた namespace の中で動かす）。それぞれの決まりは、その場所にある。

- **使う image は `golang:1.26.11` だけ**（合意済み。CLAUDE.md、README §5.2）。`--pull never` を付ける。下の小さな HTTP server（標準ライブラリだけ）を、最初に一度だけ `go build` で作り、各回はそれをコンテナの PID 1 として起動する（`go run` だと、コンテナを作るたびにコンパイルし直し、PID 1 が `go` になって止まり方も変わる）。
- **github-mcp-server の image は使わない。token も送らない。** この節の項目は `-p`（port の公開）が要る。外向きの通信を止める方法（[test-doubles.md](test-doubles.md) の §2.3 の `--network none` と、`--internal` の network）では `-p` が効かないので、§2.3 の止め方と両立しない。代わりに、何も外へ送らない server だけを動かす。build のときは、`go` が module や toolchain を取りに行かないよう、`GOPROXY=off` と `GOTOOLCHAIN=local` を渡す（module のない1ファイルで、標準ライブラリだけなので、取りに行くものはない）。コンテナの外向きの通信そのものは止まっていない。外向きを止める決まり（§2.3）は、本物の image に何かを送るときのもので、この節は本物の image も token も使わないため、その対象に当たらない、と考えている。**この手順のまま進める（J1 の 1c の (i)。2026-12-10 のユーザーの決定）。**
- 本物の `op` と、E2E リポジトリ（`mcp-repo-relay-e2e`）には触れない。hub も使わない（Docker の挙動だけを見る）。
- コンテナの名前には、この回だけの乱数を付け、操作も片づけも、作ったときに `--cidfile` が書いた ID で行う（決まりは §2 の「止める、消す相手は、…」と同じ。`.cid` のない失敗は、片づけが未解決）。終わったら、下の `portrm` で消し、作業用のフォルダも消す（#33 の後の「片づけ」）。
- 時刻は、host の同じ時計（perl の `Time::HiRes::time`。秒、小数6桁）で取る。macOS の `date` は ms を出せない。macOS に入っている `/usr/bin/perl` を使う。

## 準備

作業用のフォルダを、リポジトリの `bin/` の下に作る（`bin/` は gitignore 済み。`-v` で渡すので、Docker Desktop の File sharing に `/Users` が入っている必要がある。既定で入っている見込みだが、確かめていない）。

どの端末でも、最初に `setopt INTERACTIVE_COMMENTS` を単独で打ち（下の貼るブロックには、コメントがある）、§2 の「S2 の道具」の2つ目の塊を貼る（`S2D=` の値も入れる）。

```sh
mkdir -p bin && WORK=$(mktemp -d "$PWD/bin/m4-port.XXXXXX") && WI=$(stat -f '%d:%i' "$WORK") && PN=$(/usr/bin/openssl rand -hex 6) && echo "WORK=$WORK WI=$WI PN=$PN"
```

最後の行が出なければ止める。別の端末では、出た値を `WORK=`、`WI=`、`PN=` に入れる。

`$WORK/server.go` に、次を書く（`:8080` で listen し、どの要求にも `ok` を返す。`LISTEN_AFTER=<秒>` なら、起動してからその秒数だけ待ってから listen する。`EXIT_AFTER=<秒>` なら、listen してからその秒数の後に自分で終わる。`CLOSE_AFTER=<秒>` なら、listen してからその秒数の後に listener だけを閉じて、プロセスは生き続ける）。

```go
// A stand-in upstream for the M4 port checks. Standard library only.
package main

import (
	"net"
	"net/http"
	"os"
	"strconv"
	"time"
)

func seconds(name string) time.Duration {
	n, _ := strconv.Atoi(os.Getenv(name))
	return time.Duration(n) * time.Second
}

func main() {
	time.Sleep(seconds("LISTEN_AFTER"))
	l, err := net.Listen("tcp", ":8080")
	if err != nil {
		os.Exit(1)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("ok\n"))
	})}
	go func() { _ = srv.Serve(l) }()
	if d := seconds("EXIT_AFTER"); d > 0 {
		time.Sleep(d)
		os.Exit(1) // the upstream ends by itself
	}
	if d := seconds("CLOSE_AFTER"); d > 0 {
		time.Sleep(d)
		_ = srv.Close() // close the listener; the process lives on
	}
	time.Sleep(24 * time.Hour)
}
```

server を一度だけ作る（`$WORK/server` ができる。コンテナは linux 向けの静的なバイナリを作る）:

```sh
samef "$WORK" "$WI" && samed && rm -f "$WORK/server" && docker run --rm --pull never --cidfile "$WORK/build.cid" --name "mrr-build-$PN" -v "$WORK":/src -e GOPROXY=off -e GOTOOLCHAIN=local -e CGO_ENABLED=0 \
  golang:1.26.11 go build -o /src/server /src/server.go && [ -s "$WORK/server" ]; echo "exit=$?"
```

`exit=0` でなければ、#32 と #33 へ進まない。**`not the folder made here: ...` が出たら、build は試していない。`portrm build` を打たずに（そのフォルダの `.cid` を信じない）、フォルダに触らずに知らせる。** それ以外は、`exit=0` でもそうでなくても、下の道具を貼った後に `portrm build` を打つ（やり直すのは、`gone: ...` が出た後だけ）。

host の側の道具を、シェルの関数として定義する（どの端末でも使うので、端末ごとに貼る）。bind は、Go の既定と同じく `SO_REUSEADDR` を立てて、`127.0.0.1:<port>` に行う（調査メモの相手と同じ形）。2つ目の引数に `rp` を渡すと、`SO_REUSEPORT` も立てる。Docker の側の listener が `SO_REUSEPORT` を立てていれば、同じ uid の相手は、その隣に並んで bind できる（macOS では、後に bind した側が接続をすべて取った。調査メモ §5.1.2 の表）。そのときは「Docker が port を持っている」ことが、同じユーザーの相手への守りにならない。

```sh
# bind once to 127.0.0.1:$1 and report the result (EADDRINUSE: "Address already in use"); $2 = rp adds SO_REUSEPORT
bind_once() { /usr/bin/perl -MSocket -e 'my ($p, $mode) = @ARGV; $mode = "" unless defined $mode; socket(my $s, PF_INET, SOCK_STREAM, 0) or die "socket: $!\n"; setsockopt($s, SOL_SOCKET, SO_REUSEADDR, 1) or die "setsockopt: $!\n"; if ($mode eq "rp") { setsockopt($s, SOL_SOCKET, SO_REUSEPORT, 1) or die "setsockopt: $!\n" } if (bind($s, pack_sockaddr_in($p, inet_aton("127.0.0.1")))) { print "bind ($mode): ok (the port was free)\n" } else { print "bind ($mode): $!\n" }' "$@"; }
# try to bind 127.0.0.1:$1 every 1 ms for up to 180 s; print the time of the first success; $2 = rp adds SO_REUSEPORT
bind_poll() { /usr/bin/perl -MSocket -MTime::HiRes=time,sleep -e 'my ($p, $mode) = @ARGV; $mode = "" unless defined $mode; my $start = time; printf "poll-start=%.6f\n", $start; while (time - $start < 180) { socket(my $s, PF_INET, SOCK_STREAM, 0) or die "socket: $!\n"; setsockopt($s, SOL_SOCKET, SO_REUSEADDR, 1) or die "setsockopt: $!\n"; if ($mode eq "rp") { setsockopt($s, SOL_SOCKET, SO_REUSEPORT, 1) or die "setsockopt: $!\n" } if (bind($s, pack_sockaddr_in($p, inet_aton("127.0.0.1")))) { printf "bound=%.6f\n", time; exit 0 } close $s; sleep 0.001 } print "not bound within 180 s\n"; exit 1' "$@"; }
# listen on a free 127.0.0.1 port for 120 s and print it
hold_port() { /usr/bin/perl -MSocket -e 'socket(my $s, PF_INET, SOCK_STREAM, 0) or die "socket: $!\n"; setsockopt($s, SOL_SOCKET, SO_REUSEADDR, 1) or die "setsockopt: $!\n"; bind($s, pack_sockaddr_in(0, inet_aton("127.0.0.1"))) or die "bind: $!\n"; listen($s, 16) or die "listen: $!\n"; my ($port) = unpack_sockaddr_in(getsockname($s)); print "holding 127.0.0.1:$port\n"; sleep 120'; }
# run a command and print how it ended (exit=, or signal= when a signal ended it) and the time at which perl saw the end
timed() { /usr/bin/perl -MTime::HiRes=time -e 'my $r = system(@ARGV); my ($t, $s, $e) = (time, $?, $!); if ($r == -1) { print "not started: $e\n"; exit 1 } printf "%s end=%.6f\n", (($s & 127) ? "signal=" . ($s & 127) : "exit=" . ($s >> 8)), $t' "$@"; }
# print the time, then run a command
stamped() { /usr/bin/perl -MTime::HiRes=time -e 'printf "sent=%.6f\n", time; exec @ARGV or die "exec: $!\n"' "$@"; }
# the full id of the container that this session made last ($1 = port, port2 or build); read only in the folder made here
portid() { samef "$WORK" "$WI" && cidof "$WORK/$1.cid"; }
# remove that container, by its id; the .cid file goes only after the daemon says that it is gone
portrm() { cidrm "$WORK" "$WI" "$1"; }
# start the server container, attached; the arguments are -e NAME=value
portrun() { [ ! -e "$WORK/port.cid" ] || { echo "run portrm port first"; return 1; }; samef "$WORK" "$WI" && samed || return 1; timed docker run --rm --pull never --cidfile "$WORK/port.cid" --name "mrr-port-$PN" -p 127.0.0.1::8080 -v "$WORK":/src:ro "$@" golang:1.26.11 /src/server; }
# wait for the host port of that container (up to 60 s), try both binds at once, set P; takes exactly one binding, to 127.0.0.1
portwait() {
  local id out end=$((SECONDS+60))
  unset P
  samed || return 1
  until id=$(portid port 2>/dev/null) && out=$(docker port "$id" 8080/tcp 2>/dev/null) && [ -n "$out" ]; do
    [ "$SECONDS" -lt "$end" ] || { echo "no host port within 60 s: stop this try"; return 1; }
  done
  [[ "$out" =~ '^127\.0\.0\.1:[1-9][0-9]{0,4}$' ]] && [ "${out##*:}" -le 65535 ] || { echo "not exactly one binding to 127.0.0.1: stop this try"; echo "$out"; return 1; }
  P=${out##*:}; bind_once "$P"; bind_once "$P" rp; echo "$out"; echo "P=$P"
}
```

コンテナの起動の形（端末 A。attached で、hub と同じく `--rm` と `-p 127.0.0.1::<port>`。server がコンテナの PID 1 になる）: `portrun <環境変数>`（`<環境変数>` は、各手順の `-e EXIT_AFTER=20` など。要らなければ付けない）。終わると `exit=<終了コード>` か、signal で終わったなら `signal=<番号>` の行が出る。**すぐにその行が出て、`docker` のエラーが見えたら、作成に失敗している。** 手順を続けず、`portrm port` を打つ。`gone: ...` が出たら、原因を見る。`UNRESOLVED` なら、止めて、`$WORK` を残し、知らせる。

host の port を知る（端末 B）: `portwait`。`docker port` が空でない port を答えるまで繰り返し、答えた直後に、手で打つ間を置かずに両方の形で bind を1回ずつ試し、`docker port` の出力をそのまま出す。`P` に port が入り、終わりに `P=<port>` が出る（受けるのは、`127.0.0.1:<port>` の、ちょうど1行だけ）。**`P=` の行が出ずに終わったら、`P` は空。その回の続き（`$P` を使う手順）を行わず、`portrm port` で片づける。**

**1回終わるごとに、どれかの端末で `portrm port`** を打ち、`gone: ...` を見る（次の `portrun` は、前の ID のファイルが残っていると始まらない）。

server が答えるようになったかは `curl -s "http://127.0.0.1:$P/"`（`ok` が返る）で見る。

記録の共通の欄: 日付、macOS の版、Docker Desktop の版と `docker version --format '{{.Server.Version}}'`、Linux の Docker Engine で行った場合は、その版と `userland-proxy` の設定。

## 32. Docker が、公開した host の port を持ち続けるか（起動のときの窓がない、の前提）

手順:

1. 端末 A で、`portrun -e LISTEN_AFTER=20`（server は、起動から 20 秒の間 listen しない）。
2. 端末 B で、`portwait` を実行する。`docker port` が答えた直後に、`SO_REUSEADDR` だけの形と `rp` の形で、1回ずつ bind を試す（コンテナの中ではまだ誰も listen していない）。
3. server が `ok` を返すようになってから、もう一度 `bind_once "${P:?}"` と `bind_once "${P:?}" rp` を実行する。
4. port の持ち主を見る。`lsof -nP -iTCP:"$P" -sTCP:LISTEN` の COMMAND、PID と、USER の種類（`self` = 自分、`root`、`other` = ほか。**ユーザー名は書かない**）を記録する。その PID の process group と、`docker run` の CLI の process group を比べる。**どちらも、PID を選んでから、引数を出さない列（`comm`）だけで見る**（全部のプロセスの引数を並べない。ほかのプロセスの引数に、秘密がありうる）: 持ち主は `ps -o pid,pgid,comm -p <lsof の PID>`。CLI は `pgrep -f -- "--name mrr-port-$PN "`（PID だけが出る）で出た PID ごとに `ps -o pid,pgid,comm -p <その PID>`（`docker` で終わる行が CLI。`perl` の行は `timed`）。`lsof` が何も出さなければ、そのことを記録する（このセッションの sandbox で、他人のソケットが見えないことがある。調査メモ §5.1.7。そのときは、ふつうの Terminal.app で見直す）。
5. 逆の向き: 端末 C で `hold_port` を実行し、出た port を `P2` とする。端末 B で `samed && timed docker run --rm --pull never --cidfile "$WORK/port2.cid" --name "mrr-port2-$PN" -p 127.0.0.1:"$P2":8080 golang:1.26.11 true` を実行し、終了コードと stderr を記録する（ここでは、失敗そのものを見る）。
6. `portrm port` と `portrm port2` で消し、どちらも `gone: ...` を見る（端末 A の CLI は、それで終わる）。`port2` が `UNRESOLVED`（`.cid` がない）なら、作られなかったとは決めずに、`$WORK` を残し、知らせる（#32 の結果は、そのまま記録してよい）。

想定（確かめていない。PR #32 のコメントの §3）: 2 と 3 は、どちらの形も `Address already in use`（Docker が port を持っている）。5 は `docker run` が失敗する（終了コード 125 の見込み）。持ち主は Docker Desktop の側のプロセス（`com.docker.backend` など）で、`docker run` の CLI とは別の process group の見込み。**`SO_REUSEADDR` だけの形で 2 の bind が通ったら、起動の窓がありうる。** その結果も材料にして、token を注入する upstream に exec 方式と docker 方式のどちらを勧めるかを決める（README §7 の「docker 方式の port」の行。D74）。**`rp` の形だけが通ったら、Docker の側の listener が `SO_REUSEPORT` を立てていて、同じ uid の相手が隣に並べる見込み**（4 の USER が自分なら、同じユーザーの相手への守りにならない。D53 は「hub の session の外の同じユーザー」も守る相手に入れている）。Linux で持ち主が root なら、uid が違うので並べない見込み（調査メモ §5.1.2）。

| 見ること | Docker Desktop（macOS） | Linux の Docker Engine（`userland-proxy` の既定） | Linux の Docker Engine（`userland-proxy: false`） |
|---|---|---|---|
| `docker port` の出力（そのまま） | `127.0.0.1:<port>` の1行（#23、#28） | | |
| 2: listen の前の `bind_once`（`SO_REUSEADDR` だけ） | bind できない（port in use） | | |
| 2: listen の前の `bind_once`（`rp`） | bind できない（port in use） | | |
| 3: server が答えるようになった後の `bind_once`（`SO_REUSEADDR` だけ） | bind できない（port in use） | | |
| 3: server が答えるようになった後の `bind_once`（`rp`） | bind できない（port in use） | | |
| 4: 持ち主（COMMAND、PID、USER の種類 `self` / `root` / `other`、PGID） | `com.docker.backend`、`self`（PID と PGID の値は記録していない）。github-mcp-server の image では見ていない（`--pause-for-port` を行っていない） | | |
| 4: 持ち主の PGID は、`docker run` の CLI の PGID と同じか | 違う | | |
| 5: 先に持った port を公開したときの `docker run` の終了コードと stderr | 125。port が使われている、という誤り | | |

Docker Desktop の列は、2026-12-22 の実測（合格。[results/m4.md](results/m4.md) の §2.2）。上の「想定」のとおりだった。

## 33. コンテナが終わる、または止まる途中に、host の port がいつ空くか

`bind_poll` で、host の側から 1 ms おきに bind を試し、「bind が通った時刻」（`bound=`）と「`docker run` の CLI が終わった時刻」（`timed` の `end=`）を比べる。**`bound` が `end` より前なら、窓がありうる。** ただし、`end` は CLI が終わった時刻そのものでなく、`perl` が終わりを受け取った後の時刻なので、少し遅く出る（遅れの大きさは測っていない）。**小さな負の差は、測りの不確かさのある、2つの時刻の観測として書き、「窓があった」とは言い切らない。** 180 秒の間に bind が通らなければ、port は CLI の終了の後も持たれたままか、すぐに再利用されたかで、`bind_once` で確かめ直す。

場面ごとに、端末 A でコンテナを起動し、端末 B で port を知って server が答えるのを待ち、端末 B で `bind_poll "${P:?}"` を始めてから、終わらせる操作をする。各場面 5 回。起動は `portrun`、port は `portwait`、1回ごとの片づけは `portrm port`（上の「準備」）。端末 C にも、`WORK`、`WI`、`PN` と、S2 の道具、上の関数を入れ、**回ごとに、端末 B の `portwait` が出した `P=<port>` の行を打つ**（前の回の値を使わない）。相手は、名前でなく、`portid` が出す ID。

| 場面 | 起動のときの環境変数 | 終わらせる操作（端末 C） |
|---|---|---|
| a. コンテナを kill する | なし | `samed && C=$(portid port) && stamped docker kill "$C"` |
| b. upstream が自分で終わる（hub の運転中の終了に当たる形） | `-e EXIT_AFTER=20`（server が答えるようになったら、すぐ `bind_poll` を始める） | なし（listen してから 20 秒後に server が終わる） |
| c. `docker stop`（hub が自分で止める形。hub は先に `Drain` するので、窓があっても当たらない。比べるために測る） | なし | `samed && C=$(portid port) && stamped docker stop -t 1 "$C"` |
| d. コンテナの中の server だけが listener を閉じ、コンテナは生き続ける | `-e CLOSE_AFTER=20` | なし。listen してから 20 秒の後、端末 C で `curl -sv "http://127.0.0.1:${P:?}/"` の結果（接続の失敗、reset、EOF のどれか）を記録する。server が答えるようになってから 60 秒たったら、a と同じ `docker kill` の行。d では、`bound` を `end` ではなく kill の `sent` と比べる（`bound` が `sent` より前なら、コンテナが生きているうちに port が空いた） |

想定: a〜c は分からない。差が負なら、窓がありうる（上の不確かさのある観測として書く）。`--rm` の attached の CLI は、コンテナの削除まで待ってから終わる見込みで、そうなら port が空いた後に CLI が終わり、差が負になりうる（PR #35 のレビュー役の推測。確かめていない。hub も `--rm` で起動する）。d では、コンテナが生きている間、bind は通らない（Docker が port を持ち続ける）見込み（確かめていない）。偽の `docker` では、`docker run` のプロセス自身が port を持つので、この比較はできない（PR #32 のコメントの §2）。

| 場面 | Docker Desktop（macOS）: `bound` − `end`（ms。負なら、窓がありうる）、5 回分 | Linux の Docker Engine（既定） | Linux の Docker Engine（`userland-proxy: false`） |
|---|---|---|---|
| a. kill | 捉えた（−21.8、−19.9、−20.0、−20.6、−20.8。`end` の遅れを含む） | | |
| b. 自分で終わる | 捉えた（−44.5、−24.6、−25.0、−27.7、−27.5。`end` の遅れを含む） | | |
| c. `docker stop -t 1` | 捉えた（−24.4、−21.2、−19.5、−23.0、−20.4。`end` の遅れを含む） | | |
| d. server だけが閉じる（`bound` − kill の `sent`。`curl` の結果） | この間隔では捉えなかった（119.3、114.8、117.2、121.0、113.4。閉じた後の接続は EOF） | | |
| 窓があった場合: その間に `127.0.0.1:<P>` へ来た接続を、host の相手が受けられたか（`bind_poll` を listen する形に変えて測る。手順は、窓が見つかったときに足す） | 測っていない（手順もまだない） | | |

Docker Desktop の列は、2026-12-22 の実測（[results/m4.md](results/m4.md) の §2.2）。スクリプトの判定は、どれも「合格」だが、これは2つの時刻が測れたという意味だけ。結果を受けた決定は、README §10 の D105（勧めは中立のまま。docker の窓を閉じる手は、いまは入れない）。

- **片づけ（#32 と #33 の後）:** `ls "$WORK"` に `.cid` のファイルが残っていれば、その名前で `portrm`。続けて、未解決の作成が1つもないときだけ、`nothingleft "$WORK" "$WI" "$PN" && rm -rf "${WORK:?}"`。`nothing left` のほかの行が出たら、フォルダを残し、触らずに知らせる。
- **Linux の列は、測らない（J8 の決定 (iii)。2026-12-10）。** #32 と #33 の Linux の2つの列は空のまま残し、README §7 に「Linux は未確認」と書く（P7）。決める前に並べた案（Linux の VM、手動で起動する GitHub Actions の workflow）は、経緯として設計メモの J8 に残っている。
- Linux では `lsof` の代わりに `ss -ltnp` が使える（Linux の列を、後で測る場合のため）。
- **読み方は狭く取る（設計メモ §4.2）。** #33 の `bound` − `end` が正なのは、「1 ms おきの bind の試しが、`end` より前に通らなかった」という結果で、窓がないことの証明ではない（1 ms より短い窓は見逃しうる）。実測の欄には、場面ごとに「捉えた（差 ms。`end` の遅れを含む）」か「この間隔では捉えなかった」と書き、「窓はない」とは書かない。#33 の d は、`end` でなく kill の `sent` と比べる。#32 は、2（起動の前）、3（答えるようになった後）、`rp` の形、5（逆の向き）の、どれか1つでも bind が通れば、その場面の窓がありうる。「docker は exec と同じか、それより狭い」は、この結果だけからは決まらない（exec の窓は D52 の読みで、同じ測り方で測っていない）。勧め（exec か docker か。D74）は、結果を見てユーザーが決める。
- **本物の github-mcp-server のコンテナの port の持ち主（S1 で1つだけ見る。設計メモ §4.2）。** S1 の E2E の追加の段 `--pause-for-port`（§7.2 の 5、§8.3 の 3。追加の段は、§8.3 の 3 の条件がそろったときだけ走る）で、端末に出たコンテナの名前を使い、2つ目の端末で `docker port <コンテナ> 8082/tcp` を実行し、出た port を `<p>` として `lsof -nP -iTCP:<p> -sTCP:LISTEN` を実行する。COMMAND、PID と、USER の種類（`self`、`root`、`other`。ユーザー名は書かない）を、#32 の 4 の行の Docker Desktop の列に「github-mcp-server の image（S1）」と添えて書く。`lsof` が何も出さなければ、そのことを書く（#35 の材料）。【本物のコンテナ】【外向きを止めない】（E2E の run の中）
- 結果で窓が見つかったら、README §7 の「docker 方式の port」の行と D52 を直し、docker の窓への手を決める（D53 は、docker の窓への手を決めていない）。→ 決めた（2026-12-23。README §10 の D105）: README §7 の行を直した。手は、いまは入れない。設計は、M5 の前の候補。

## 調査メモ §10 の未確認のことのうち、M4 で確かめるもの

調査メモ [investigation/m1-port-window.md](investigation/m1-port-window.md) の §10（と §5.1.7）に挙がっていて、M4 の環境（本物の MCP host、Docker、別の Mac）で確かめるもの。exec の確認（D53。M2 の最初の PR で入る）の実装に依るものは、手順をその後に書く。

| # | 確かめること | 手順 | 実測 |
|---|---|---|---|
| 34 | hub が MCP host の sandbox の中で動くとき（host が relay を起動し、relay が hub を起動する形）に、`/proc`（Linux）と `proc_info`（macOS）を読めるか。読めなければ、exec の upstream は起動できない（fail-loud） | **`scripts/manual/e2e/s3.sh` で行う**（2026-12-23。README §10 の D106。host ごとに `selftest-<host>` の server を足し、`hub.log` の行をスクリプトが読み、その hub に、自分の relay で要求を1つ送る）。結果の `selftest <host>` の語: `works` = hub が ready になり、要求に答えが返った。`ready-only` = ready になったが、要求の成功は見ていない（**未測定**）。`replaced` = 要求の後に、別の hub に替わっていた（host の hub の結果ではない。**未測定**）。`not-started` = hub が起動していない（**未測定**）。`not-ready` = hub が ready にならなかった。`owner-check-fails` = 自己試験か、持ち主の確認が失敗した。元の文: **S3 で、下の「#34 の手順（S3。host ごと）」で行う**（2026-12-16 に埋めた。host が relay を起動し、relay が hub を起動する形でしか、host の sandbox の中の hub にならない）。**目的:** exec の hub が、その host から使えるかを知る（README §10 の D57）。**見るもの:** exec の server 定義で、host から relay ごしに hub を起動したときの hub の終了コードと、`hub.log` の行。自己試験が失敗したときは、hub は secret の解決の前に終了コード 1 で終わり（`op` の承認は出ない）、エラーに `the owner check of the upstream's port does not work on this system (<固定の語>); an exec upstream cannot be used here` が出る（`<固定の語>` は `own listener not found`、`SO_REUSEPORT not detected`、`a free port was accepted`、`not supported on this system` のどれか。設計メモ [design/m2-owner-check.md](design/m2-owner-check.md) の §5.3、§5.4）。**通ったと言える条件:** その host から起動した hub が ready になり（`hub is ready` の行）、exec の upstream への要求が通る（`upstream_not_verified` も、上の文も出ない）。通らなければ、その host では exec を使えないことを、host の名前と版、固定の語と一緒に記録する | 合格（macOS 27.3.1、arm64、2026-12-23。結果 §10.1）: Cursor（IDE）3.35.19、Claude Code 2.1.337、Codex 0.174.0、cursor-agent 2.0.13 の 4 つとも `works`。host が sandbox を使っていたかは記録にない。Linux の host からは、確かめていない |
| 35 | macOS で、他人のソケットが見えないのは、OS の制限か、Claude Code のセッションの sandbox か（A1c の可否。調査メモ §5.1.7） | ふつうの Terminal.app と、Claude Code のセッションのシェルの両方で、`netstat -an -p tcp` と `lsof -nP -iTCP -sTCP:LISTEN` を実行し、出る行の数を比べる（行の中身は記録しない）。#32 の 4 で `lsof` が Docker Desktop のプロセスを出せたかも、材料になる | 行わない（2026-12-23。README §10 の D109） |
| 36 | macOS の amd64（Intel）と、ほかの版での `struct socket_fdinfo` の offset と、libproc の呼び出し | **先送り（M4 では行わない。2026-12-22 の決め）。** 手順をまだ書いていない（製品の確認とその自己試験を、その Mac で動かす形になる）。実測の欄には「先送り」と書く。PoC の libproc は arm64 だけ（[investigation/m1-port-window-poc/](investigation/m1-port-window-poc/) の README） | |
| 37 | macOS の別のユーザーのプロセスが、upstream の `127.0.0.1:<port>` の隣に bind できるか、確認がそれを断れるか | §4 の #42〜#44。`scripts/manual/other-user/run.zsh` で行う（`sudo -u nobody` を相手役にする。アカウントは作らない。2026-12-23。README §10 の D107） | |
| 38 | 本物の github-mcp-server を exec で起動したときに、D53 の確認が通るか（`--listen-host 127.0.0.1` が要る見込み） | **S2 で、下の「#38 の手順（S2）」で行う**（J6 の決定 E1。2026-12-10。image の中で、外向きを止めて。確かめられるのは Linux の確認だけで、macOS の上の本物の exec は未確認のまま残る）。元の文（決める前のもの）: **README §10 の D13 で、github-mcp-server のバイナリはホストに入れないと決めているので、ホストの exec では確かめられない。** 確かめるかどうか、どう確かめるかは、M4 でユーザーが決める。選択肢の1つ（PR #35 のレビュー役の案。試していない）: github-mcp-server の image の中で、linux 向けにクロスビルドした hub（静的なバイナリ）を `-v` で渡して起動し、exec で `github-mcp-server http --listen-host 127.0.0.1 --port ${port}` を起動させる。`-p` が要らないので、`--network none` で外向きを止められる（[test-doubles.md](test-doubles.md) の §2.3 の形）。ホストにバイナリを入れないので D13 とぶつからないが、確かめられるのは Linux の確認だけで、macOS の確認は残る。image の中のバイナリのパスと、image の中で hub を動かせるか（distroless かどうか）は確かめていない | 合格（2026-12-22。結果 §2.3）: hub が ready になり、確認が通り、tool は `X-MCP-Tools` と同じ 16 個。外へ出ようとした跡はない。Linux の側だけ（macOS の上の exec は未確認） |
| 39 | upstream を unix socket で待たせる手（A5）を docker で使うときの、socket の bind mount が Docker Desktop の host から繋がるか | A5 を採ると決めた場合だけ。手順は、そのときに書く。**A5 は採っていない（2026-12-16 の時点）。M4 では行わない**（設計メモ §0.8） | |

## #34 の手順（S3。host ごと。2026-12-16 に足した）

**注（2026-12-23。README §10 の D106）: `scripts/manual/e2e/s3.sh` に替えた（[runbooks/s3.md](runbooks/s3.md)）。下は経緯として残す。このままでは実行しない。**

**誰も実行していない下書き。** 行う人（ユーザー）が、確かめながら直す。【MCP host】。本物の `op`、github-mcp-server の image、E2E リポジトリは使わない（exec の定義は偽 upstream で、token はダミーの値を直接書く。§4、§6 と同じ。設計メモ §7.1）。`<固定の語>` のほかの診断の行は、渡さない。

- **前提:** §6 の「準備」の最初の2行（`scripts/build-darwin.sh` と `scripts/test-darwin.sh ./internal/hub -- -test.run '^$'`）で、`bin/mcp-repo-relay` と `bin/darwin-test/internal/hub.test` がある。host の起動のしかたと、trust と承認の聞かれ方は、[host-protocol-probe.md](host-protocol-probe.md) の §4.1〜§4.4（host ごと）。どの端末でも、最初に `setopt INTERACTIVE_COMMENTS` を打つ（§6 の「zsh について」）。
- **見るもの:** host から relay ごしに起動した hub が、持ち主の確認の自己試験を通って ready になり、upstream への要求が通るか（表の #34 の行の「通ったと言える条件」）。
- **host は、ターミナルの環境（`XDG_STATE_HOME` など）を渡さないことがある**（README §5.1 の「環境」。Codex と cursor-agent）。そのとき hub の記録は、ふだんの state home（`$HOME/.local/state/mcp-repo-relay`）に出る。だから、`logs` と `stop` は、下の `both` で、**この端末の state home と、ふだんの state home の両方**を見る（端末で `XDG_STATE_HOME` を設定していなければ、同じ所を2回見る）。片方だけを見て「止まった」「ない」と言わない。§6 の `hubcheck` と `cleanup` は、この節では使わない（state home が、作業用のフォルダの下とは限らない）。
- **host ごとに、新しい root（使い捨ての repo）を作る。** hub の key は root で決まるので、前の host の hub、log、state を、次の host の結果と取り違えない。

1. リポジトリのフォルダで、道具の関数を貼る（S3 の #45、#46、#59 でも使う。別の端末では、`B=` と `P=` に、出た値を入れてから貼る）。

   ```sh
   B="$PWD/bin"
   newroot() { P=$(mktemp -d /tmp/mrr-host.XXXXXX) && git init -q "$P/repo" && mkdir -p "$P/repo/.config/mcp-repo-relay" "$P/repo/.codex" "$P/repo/.cursor" && echo "B=$B P=$P"; }
   hostconf() {
     printf '{"mcpServers":{"%s":{"command":"%s","args":["%s"]}}}\n' "$1" "$B/mcp-repo-relay" "$1" > "$P/repo/.mcp.json"
     printf '[mcp_servers.%s]\ncommand = "%s"\nargs = ["%s"]\nstartup_timeout_sec = %s\n' "$1" "$B/mcp-repo-relay" "$1" "$2" > "$P/repo/.codex/config.toml"
     printf '{"mcpServers":{"%s":{"type":"stdio","command":"%s","args":["%s"]}}}\n' "$1" "$B/mcp-repo-relay" "$1" > "$P/repo/.cursor/mcp.json"
   }
   both() { "$B/mcp-repo-relay" "$@"; echo "exit=$? (state home of this terminal)"; env -u XDG_STATE_HOME "$B/mcp-repo-relay" "$@"; echo "exit=$? (default state home)"; }
   ```

   `newroot` は、使い捨ての repo を作る（最後に `B=... P=...` が出なければ止める）。`hostconf <server の名前> <Codex の startup_timeout_sec>` は、その repo だけの host の設定（どれもコミットしない使い捨て。relay は PATH になくてよいように、絶対パス）を書く。
2. **host ごとに**（Claude Code、Codex、Cursor（IDE）、cursor-agent の順。1つずつ）、`newroot` を打ち、server の定義 `selftest`（exec。偽 upstream）と host の設定を書く。

   ```sh
   cat > "$P/repo/.config/mcp-repo-relay/selftest.toml" <<EOF
   [upstream]
   kind = "exec"
   command = "$B/darwin-test/internal/hub.test"
   args = ["fake-upstream", "http", "--listen-host", "127.0.0.1", "--port", "\${port}"]
   path = "/mcp"
   ready_path = "/.well-known/oauth-protected-resource"

   [inject.headers]
   "Authorization" = "Bearer github_pat_dummyMANUAL"

   [inject.env]
   FAKE_UPSTREAM_MAX_LIFETIME = "0"
   EOF
   hostconf selftest 150
   ```

3. その host で:
   1. **【MCP host】** `date` を打って時刻を控え、host を、`cd "$P/repo"` の後に起動する（Cursor（IDE）は、エディタのウィンドウの File > Open Folder で `$P/repo` を開く。開いたフォルダの名前が `repo` であること）。trust と `selftest` の承認を聞かれたら、許可する。プロンプトは送らない。
   2. host の MCP の一覧（`/mcp` など。host-protocol-probe.md の §4.1〜§4.4）で、`selftest` が connected で、tool の一覧（`echo_headers` の1つ）が出るかを見る。
   3. 別の端末で `both logs selftest --root "$P/repo"` を実行する。合格: どちらかの state home に、1 の時刻より後の `level=INFO msg="hub is ready"` の行があり、`the owner check of the upstream's port does not work on this system` の行も、`upstream_not_verified` の行もなく、2 で tool の一覧が出た。通らなければ、host の名前と版、`does not work on this system (<固定の語>)` の固定の語だけを書き留める（hub の行は写さない）。
   4. host を閉じ、`both stop selftest --root "$P/repo"` を実行する。**2つとも** `stopped: ...` か `not running: ...` で `exit=0`、`may be left` の行がないことを見てから、`cd /` と `rm -rf "${P:?}"`。そうでなければ、フォルダを残し、出た固定の行を知らせる。次の host は 2 の `newroot` から。

## #38 の手順（S2。2026-12-16 に足した）

**誰も実行していない下書き。** 行う人（ユーザー）が、確かめながら直す。【本物のコンテナ】（github-mcp-server の image を、外向きの通信を止めた network namespace の中で動かす。送るのは `github_pat_dummy` で始まるダミーの token だけ。test-doubles.md の §2.3 の形。設計メモ §4.3、J6）。**本物の image は、隔離の確かめ（3）が通るまで起動しない。** どの端末でも、最初に `setopt INTERACTIVE_COMMENTS` を打つ。

コンテナは、作ったときに `--cidfile` が書いた ID だけで扱う（決まりは §2 の「止める、消す相手は、…」と同じ。§2 の「S2 の道具」の2つ目の塊を、どの端末にも貼る）。**`docker run` が失敗したら、そこで止まり、5 で片づける。**

1. リポジトリのフォルダで、image の設定を見る。

   ```sh
   G=ghcr.io/github/github-mcp-server@sha256:f8ee4dedc7d5c8cb32854ab91cc92a31c55a8a5510708cf8742e9f9427588ca6
   samed && docker image inspect --format '{{json .Config.Entrypoint}} user={{json .Config.User}} {{.Os}}/{{.Architecture}}' "$G"; echo "exit=$?"
   ```

   **`exit=0` でなければ、ここで止める。** 見込み（確かめていない。設計メモ §4.3、§16.3）: `["/server/github-mcp-server"] user="" linux/arm64`。違えば、出た値を書き留め、`/server/github-mcp-server` のパスが違うなら、ここで止める。
2. 作業用のフォルダを作り（`bin/` の下。§3 と同じく、`-v` で渡すため）、その中に、linux 向けの relay と、exec の定義を置く。

   ```sh
   mkdir -p bin && X=$(mktemp -d "$PWD/bin/m4-exec.XXXXXX") && XI=$(stat -f '%d:%i' "$X") && XN=$(/usr/bin/openssl rand -hex 6) && mkdir "$X/conf" && echo "X=$X XI=$XI XN=$XN"
   xid() { samef "$X" "$XI" && cidof "$X/$1.cid"; }
   xrm() { cidrm "$X" "$XI" "$1"; }
   ```

   **`X=... XI=... XN=...` が出たときだけ、** 次の塊で、linux 向けの relay（静的なバイナリ）を、そのフォルダの中に作る（前からあるファイルには触らない）。Apple silicon の Mac の形。Intel の Mac では、`GOARCH=arm64` を `GOARCH=amd64` に替える。**`relay: built` が出なければ、先へ進まず、5 で片づける**（やり直すときは、新しいフォルダから）。

   ```sh
   samef "$X" "$XI" && [ ! -e "$X/relay" ] && scripts/dev.sh env GOOS=linux GOARCH=arm64 go build -o "bin/${X:t}/relay" ./cmd/mcp-repo-relay && [ -s "$X/relay" ] && echo "relay: built"
   ```

   続けて、exec の定義を書く。**`definition: written` が出なければ、先へ進まず、5 で片づける。**

   ```sh
   samef "$X" "$XI" && [ -n "$XN" ] && cat > "$X/conf/github.toml" <<'EOF' && [ -s "$X/conf/github.toml" ] && chmod 600 "$X/conf/github.toml" && echo "definition: written"
   [upstream]
   kind = "exec"
   command = "/server/github-mcp-server"
   args = ["http", "--listen-host", "127.0.0.1", "--port", "${port}"]
   ready_path = "/.well-known/oauth-protected-resource"

   [secrets]
   GITHUB_TOKEN = "env:E2E_DUMMY_TOKEN"

   [inject.headers]
   "Authorization" = "Bearer ${secrets.GITHUB_TOKEN}"
   "X-MCP-Tools" = "list_pull_requests,search_pull_requests,pull_request_read,create_pull_request,update_pull_request,issue_read,list_issues,search_issues,issue_write,add_issue_comment,add_reply_to_pull_request_comment,pull_request_review_write,add_comment_to_pending_review,actions_get,actions_list,get_job_logs"
   EOF
   ```

3. **【本物のコンテナ】** 隔離の入れ物を作る。**最後の行が `true none` でなければ、作れていないか、隔離されていない。先へ進まず、5 で片づける。**

   ```sh
   unset I
   samef "$X" "$XI" && samed && docker run -d --pull never --cidfile "$X/iso.cid" --name "mrr-iso-$XN" --network none golang:1.26.11 sleep 3600 && I=$(xid iso) && docker inspect --format '{{.State.Running}} {{.HostConfig.NetworkMode}}' "$I"
   ```

   その ID の入れ物の network namespace に、側車（`golang:1.26.11`）を入れ、外向きが止まっていることを3つとも確かめる。合格: `route` の後が見出しの1行だけ、`if_inet6` の後が `lo` の行だけ、`curl exit=7` がすぐ（4 秒より前に）出る。`curl exit=28`（timeout）か、ほかの値なら、止まっていない。**1つでも通らなければ、4 に進まず、5 で消す。**

   ```sh
   samed && docker run --rm --pull never --cidfile "$X/side.cid" --name "mrr-side-$XN" --network "container:${I:?}" golang:1.26.11 sh -c 'echo route; cat /proc/net/route; echo if_inet6; cat /proc/net/if_inet6; curl --max-time 4 -sS -o /dev/null http://192.0.2.1/; echo "curl exit=$?"'
   ```

4. **【本物のコンテナ】**（外向きは 3 で止めてある） 3 で確かめた、同じ ID の入れ物の namespace に、本物の image を起動し、relay に `initialize`、`notifications/initialized`、`tools/list` を送る（stdin は 60 秒開けておく）。tool は呼ばない。

   ```sh
   samef "$X" "$XI" && [ -s "$X/relay" ] && samed && { printf '%s\n' '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"manual","version":"0"}}}' '{"jsonrpc":"2.0","method":"notifications/initialized"}' '{"jsonrpc":"2.0","id":2,"method":"tools/list"}'; sleep 60; } | E2E_DUMMY_TOKEN=github_pat_dummyS2 docker run --rm -i --pull never --cidfile "$X/gms.cid" --name "mrr-gms-$XN" --network "container:${I:?}" --tmpfs /tmp --entrypoint /relay -v "$X/relay":/relay:ro -v "$X/conf":/repo/.config/mcp-repo-relay:ro -e HOME=/tmp -e XDG_STATE_HOME=/tmp/state -e E2E_DUMMY_TOKEN "$G" github --root /repo > "$X/out.jsonl"
   ```

   60 秒の間に、2つ目の端末（`X` と `XI` に 2 の値を入れ、「S2 の道具」と `xid` の関数を貼った端末）で、hub の行を見る（state home はコンテナの中の tmpfs にあるので、同じ relay のバイナリを `docker exec` で動かして読む）。`--raw` の方は、upstream が外へ出ようとした跡（`dial`、`failed to fetch` など）があるかだけを見る（設計メモ §16.3）。

   ```sh
   samed && C=$(xid gms) && docker exec -e XDG_STATE_HOME=/tmp/state "$C" /relay logs github --root /repo
   samed && C=$(xid gms) && docker exec -e XDG_STATE_HOME=/tmp/state "$C" /relay logs github --root /repo --raw
   ```

   relay が終わった後に、`initialize` の答えと、tool の名前を見る。

   ```sh
   /usr/bin/perl -MJSON::PP -ne 'my $j = decode_json($_); print((ref($j->{result}) eq "HASH" && $j->{result}{protocolVersion}) ? "initialize: ok\n" : "initialize: no result\n") if ($j->{id} // 0) eq "1"' "$X/out.jsonl"
   /usr/bin/perl -ne 'print map { "$_\n" } sort split /,/, $1 if /^"X-MCP-Tools"\s*=\s*"([^"]*)"/' "$X/conf/github.toml" > "$X/want"
   /usr/bin/perl -MJSON::PP -ne 'my $j = decode_json($_); print map { "$_\n" } sort map { $_->{name} } @{$j->{result}{tools} || []} if ($j->{id} // 0) eq "2"' "$X/out.jsonl" > "$X/got"
   wc -l < "$X/got"
   diff "$X/want" "$X/got" && echo "tools: the same names as X-MCP-Tools"
   ```

   合格: `initialize: ok`、`16`、`tools: the same names as X-MCP-Tools` の3つ。それに、hub の行に `hub is ready` があり、`upstream_not_verified` の行も、`the owner check of the upstream's port does not work on this system` の行もない。通らなければ、どこで止まったか（relay が起動しない、hub が ready にならない、確認の固定の語）を書き留める。distroless の image の中で relay と hub が動くか（`/tmp` の tmpfs、root で動くこと、bind mount した定義のファイルの持ち主と mode の検査）は確かめていない（設計メモ §4.3）。ここで止まったら、その段と固定の語を書き留めて、手順の直しをオーケストレーターに頼む。
5. 消す（どこで止まったときも）: `docker run` を打ったものだけを、`xrm gms`、`xrm side`、`xrm iso` の順に1つずつ。どれも `gone: ...` を見る（`gms` と `side` は `--rm` でもう消えていて、`docker rm -f` が「ない」と言うことがある）。続けて、未解決の作成が1つもないときだけ、`nothingleft "$X" "$XI" "$XN" && rm -rf "${X:?}"`（`nothing left` が出たときだけ消える）。`UNRESOLVED`（`docker run` を打ったのに `.cid` がない）や、ほかの行が出たら、フォルダを残し、触らずに知らせる。
6. 記録: 1 の出力、3 の3つの結果、4 の3つの結果、hub の行に `hub is ready` と確認の失敗がないか、`--raw` に外へ出ようとした跡があったか（あった / なかった、だけ）。生の行は写さない。
