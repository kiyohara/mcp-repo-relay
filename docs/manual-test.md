# 手動で確かめる項目

自動テストでは確かめられないことの手順書（README §12 の M4、§15）。確かめたら、結果の欄を埋め、必要なら代役や README を直す。

**本物の `op` を呼ぶ手順は、ユーザーの確認を得てから、ユーザーが在席しているときに行う（CLAUDE.md）。** 承認ダイアログが出る。

MCP host（Claude Code、Codex、Cursor）が stdio の MCP server をどう起動し、最初に何を送るか（プロトコルバージョン、cwd など）を確かめる手順は、別の手順書 [host-protocol-probe.md](host-protocol-probe.md) にある（M2 の前に行う。README §10 の D14）。

## 1. op のモックが想定した挙動を、本物の `op` と照合する

op のモック（[test-doubles.md](test-doubles.md) の §1）は、本物の `op` の出力形式、メッセージ、終了コードを想定で作ってある。hub の `op` provider とそのテストは、この想定に乗っている。本物と違っていたら、スクリプト（`internal/testutil/opmock/testdata/bin/op`）、定数（`opmock.Msg*`）、テスト、test-doubles.md の §1.3 を直す。

### 準備

- 値を見られても困らない、照合用の項目を 1Password に作る（例: vault `Private`、item `mcp-repo-relay-mock-check`、field `token`、値 `github_pat_dummy`）。本物の PAT の項目は使わない。以下では、その参照を `$REF` と書く（`REF='op://Private/mcp-repo-relay-mock-check/token'`）。
- 版を記録する: `op --version`。モックの想定は 2.42.0 の時点のもの（実測ではない）。
- 出力の取り方（値を画面に出さない。stderr と終了コードだけを見る）:

  ```bash
  op read "$REF" >/tmp/op-check.out 2>/tmp/op-check.err; echo "exit=$?"
  cat /tmp/op-check.err                   # メッセージ
  tail -c 1 /tmp/op-check.out | xxd -p    # 末尾の1バイト（改行なら 0a）
  wc -c </tmp/op-check.out                # stdout のバイト数（失敗時は 0 のはず）
  rm -f /tmp/op-check.out /tmp/op-check.err
  ```

### 照合する項目

| # | 場面 | 再現の手順 | モックの想定 | 実測（版、日付） |
|---|---|---|---|---|
| 1 | 成功 | `op read "$REF"` を承認する | stdout は値と改行。stderr は空。終了コード 0 | |
| 2 | 改行なし | `op read -n "$REF"`、`op read --no-newline "$REF"` | stdout は値だけ（末尾が `0a` でない） | |
| 3 | 版の表示 | `op --version` | 版の番号だけの1行（例: `2.42.0`） | |
| 4 | 失敗時の形式 | 5〜9 のどれか | stdout は空。stderr は `[ERROR] YYYY/MM/DD HH:MM:SS <メッセージ>` の1行。終了コード 1 | |
| 5 | 承認を拒否（`denied`） | `op read "$REF"` のダイアログを閉じる（キャンセルする） | `authorization prompt dismissed, please try again`、終了コード 1 | |
| 6 | 承認が時間切れ（`timeout`） | `op read "$REF"` のダイアログを放置する。時間切れまでの秒数も記録する | `authorization timeout`、終了コード 1 | |
| 7 | 存在しない項目（`not_found`） | `op read "op://Private/no-such-item-xyz/token"` | `could not read secret 'op://Private/no-such-item-xyz/token': "no-such-item-xyz" isn't an item in the "Private" vault`、終了コード 1 | |
| 8 | 存在しない vault、存在しない field | `op read "op://NoSuchVaultXyz/item/token"`、`op read "op://Private/mcp-repo-relay-mock-check/no-such-field"` | モックは 7 と同じ形のメッセージしか出さない。本物の文言を記録し、hub が読み分ける必要があるかを決める | |
| 9 | アプリが lock されている、届かない（`locked`） | (a) 1Password アプリを lock して `op read "$REF"`（unlock を求められたら閉じる）。(b) アプリを終了して実行。(c) 設定の「1Password CLI と連携」を切って実行（確認後に戻す） | `connecting to desktop app: read: connection reset, make sure the CLI is correctly installed and Settings > Developer > Integrate with 1Password CLI is enabled in the 1Password app`、終了コード 1。**根拠が弱い想定。** (a)〜(c) で文言が違うはずなので、それぞれ記録する | |
| 10 | 参照の形式が不正 | `op read "Private/item/token"`、`op read "op://Private/item"` | `could not read secret '<参照>': invalid secret reference '<参照>': secret references should match op://<vault>/<item>[/<section>]/<field>`、終了コード 1。承認ダイアログは出ない | |
| 11 | 承認待ちの間に kill | `op read "$REF"` を背景で実行し、ダイアログが出ている間に `kill -TERM`、別の回で `kill -KILL` | モックはシグナルで終わる（終了コードではなく、シグナルによる終了）。本物では、ダイアログが残るか、次の `op read` に影響するかも記録する | |
| 12 | 複数の参照を続けて読む | 別々の参照で `op read` を2回続けて実行する（同じシェルから。次に、別々のプロセスから） | モックは何も想定していない。承認が何回求められるかを記録する。hub は `op read` を参照ごとに呼ぶ（README §10 の D23）。これは `op inject` に切り替える条件の確認で（README §5.3）、承認が複数回求められたら、`op inject` で一括して解決する形に切り替える | |

5、6、9 は、先に bizdate の README のトラブルシュート表（README §11-4 と §15 が参照先に挙げている）と突き合わせる。

### モックでは再現できないこと（README §11-4）

| # | 確かめること | 手順 | 実測 |
|---|---|---|---|
| 13 | TTY のない常駐プロセスから `op read` を呼んだときに、承認ダイアログが出るか | hub（M1 以降）を detach して起動する。hub がまだなければ、`nohup sh -c 'op read "$REF" >/dev/null 2>/tmp/op-check.err; echo "exit=$?" >>/tmp/op-check.err' </dev/null >/dev/null 2>&1 &` で代用する | |
| 14 | 承認した後、同じ hub からの2回目の `op read` で承認が求められないか。別の hub からではどうか | 13 に続けて実行する | |
| 15 | `op` が成功したとき（終了コード 0）、自分の process group に補助のプロセスを残すか | hub（または 13 の代用の形）から `op read "$REF"` を承認し、`op` が終わった直後に、その process group の残りを、pgid の列で絞って見る（`ps -axo pid,pgid,stat,command \| awk -v g=<pgid> '$2 == g'`）。hub は、成功の経路では group を kill しない（README §12 の M4）。残る場合は、hub が出力の読み取りを待つ時間（`KillGrace` + 1 秒）で戻るか、その時間を縮められるかも記録する | |
| 16 | TTY のない hub から呼んだ `op` が、`/dev/tty` を開こうとして SIGTTIN で止まらないか | 13 と同じ形で起動する。hub は `op` を背景の process group で、stdin を `/dev/null` にして起動する。承認を待つ間に `op` の状態（`ps -o stat`。`T` なら止まっている）を見る。止まると、hub には secret の解決の時間切れに見える | |

## 2. 偽の `docker` コマンドが想定した挙動を、本物の Docker と照合する

偽の `docker` コマンド（[test-doubles.md](test-doubles.md) の §6）は、設計メモ（[design/m1-hub.md](design/m1-hub.md) の §5.3）とそのレビューで測った Docker の挙動に合わせてあり、測っていない点は推測で作ってある。本物の Docker を hub 経由で動かすのは M4。違っていたら、偽物、テスト、test-doubles.md の §6.5 を直す。

- 使う image は、合意済みのもの（`golang:1.26.11`、github-mcp-server v2.3.0 の digest 指定の image）だけにし、`--pull never` を付ける。
- github-mcp-server の image に何かを送るときは、外向きの通信を止め、`github_pat_dummy` で始まるダミーの token だけを送る（test-doubles.md の §2.3、§3）。
- 作ったコンテナは、終わったら消す。

| # | 確かめること | 手順 | 想定（偽物の動き） | 実測（版、日付） |
|---|---|---|---|---|
| 17 | `docker rm -f` が、いない名前でも、`docker stop` の直後でも、終了コード 0 で終わる | いない名前に `docker rm -f <name>`。別に、動いているコンテナに `docker stop` してから `docker rm -f` | どちらも 0（レビューでの実測）。daemon に届かないときは 1 | |
| 18 | attached の `docker run` の CLI を kill すると、コンテナが残る | `docker run --rm --name <n> ...`（attached）の CLI の pid に `kill -KILL` を送り、`docker ps` で見る | コンテナは Up のまま残る（レビューでの実測）。hub は、どの経路でも最後に `docker rm -f` を呼ぶ | |
| 19 | SIGKILL された attached の `docker run` の終了コード | `docker stop -t 1` で止まらないコンテナ（SIGTERM を無視するもの）か、`docker rm -f` で、attached の `docker run` を終わらせる | 137 の見込み（偽物はシグナルで終わり、Go の `ExitCode()` は -1） | |
| 20 | ready の前の port の転送が、接続をすぐに閉じるか | コンテナの中でまだ誰も listen していない間に、`docker port` で得た `127.0.0.1:<p>` に接続する（`curl` など） | EOF や reset ですぐ失敗する見込み（偽物は、接続は成立するが応答しない）。hub は、どちらも「待って繰り返す」として扱う | |
| 21 | コンテナの中で `--listen-host 127.0.0.1`（loopback）に bind した upstream に、port の公開ごしに届かない | `docker run -p 127.0.0.1::<port> ... --listen-host 127.0.0.1 --port <port>` で起動して、ホストから接続する | 届かない見込み（偽物は逆で、loopback を通し、`0.0.0.0` を断る）。docker の upstream の `args` には `--listen-host` を付けない | |
| 22 | image がないときの `docker run --pull=never` と `docker image inspect` の終了コード | 手元にない image の名前で、`docker run --rm --pull=never <image>` と `docker image inspect <image>` | `run` は 125、`image inspect` は 1（設計メモの実測）。digest 指定でも同じ。daemon に届かないときは、`image inspect` も 1 | |
| 23 | `docker port` の出力の形 | 動いているコンテナに `docker port <n> <port>/tcp`。コンテナができる前にも実行する | `127.0.0.1:<p>` の1行。コンテナができる前は終了コード 1（設計メモの実測）。Docker Desktop 以外（colima、podman など）で複数行や `0.0.0.0` が出たら、hub は失敗にする | |
| 24 | `-e NAME`（名前だけ）で値がコンテナに渡る | `FOO=x docker run --rm -e FOO <image> sh -c 'echo $FOO'`。環境にない名前を `-e` で渡した場合も見る | 値が渡る。環境にない名前は渡らない（設計メモの実測） | |
| 25 | `docker stop -t <秒>` で、attached の `docker run` がコンテナの終了コードで終わり、`--rm` でコンテナが消える | `docker run --rm --name <n> ...`（attached）を `docker stop -t 1 <n>` で止め、CLI の終了コードと `docker ps -a` を見る | コンテナの終了コードで終わり、コンテナは消える（設計メモの実測） | |
| 26 | `--rm` で消えかけているコンテナへの `docker stop` と `docker rm -f` の終了コード | 寿命の短いコンテナ（`golang:1.26.11` で `sleep 1`）を `docker run --rm --name <n>` で起動し、終わる瞬間に重ねて `docker stop -t 1 <n>` と `docker rm -f <n>` を何回か実行する。終了コードと stderr を記録する。手順はまだ実行していない下書き | hub は、`rm -f` が 0 なら「いない」とみなし、0 以外なら短く待ってやり直す。やり直しても 0 にならなければ、後始末の失敗（終了コード 4）になる。自動の削除と重なって 0 以外が続くなら、片づいているのに 4 になりうる（設計メモ §11.2）。偽物は、なければ 0 | |
| 27 | `docker port` が、一時的に終了コード 0 で、`127.0.0.1:<p>` の1行でない出力（空、別の形）を返すことがあるか | `docker run --rm --name <n> -p 127.0.0.1::<port> ...` の直後から、`docker port <n> <port>/tcp` を短い間隔で繰り返し、終了コードと出力を記録する（コンテナができる前、できた直後、動いている間）。手順はまだ実行していない下書き | コンテナができる前は終了コード 1、できた後は `127.0.0.1:<p>` の1行（設計メモの実測）。hub は、終了コード 1 なら繰り返すが、終了コード 0 で形が違えば、繰り返さずに起動に失敗する（`StagePort`）。一時的に 0 で別の形が返るなら、繰り返し方を見直す（PR #18 の本文の「本物の Docker でしか分からないこと」） | |
| 28 | Docker Desktop の `docker port` に、IPv6 の binding が足されないか | hub が使う形（`-p 127.0.0.1::<port>`）でコンテナを起動し、`docker port <n> <port>/tcp` の出力を記録する（#23 を Docker Desktop で行うときに一緒に見る） | `127.0.0.1:<p>` の1行。2行目（`[::1]:<p>` など）が出ると、hub は port を得られずに起動に失敗する（README §12 の M1） | |

**hub から本物の Docker を動かす項目（M4）。** ここからは、`mcp-repo-relay hub` で本物の Docker を動かす項目（設計メモ §7 の H、README §12 の M1）。手順は、まだ実行していない下書き。M4 で実行する人が、確かめながら直す。

- hub は `scripts/build-darwin.sh` で作った `bin/mcp-repo-relay` を使う。`--socket` は、`$TMPDIR` の下に `mktemp -d` で作った 0700 のフォルダの中に置く（README §6.1、D33）。終わったら消す。
- secret は `env:` の参照にし、値は `github_pat_dummy` で始めるダミーにする（`op://` を書かなければ、hub は `op` を探さない）。本物の `op` は使わない。
- github-mcp-server の image を起動する項目（#30 と #31。#29 も、この image で行う場合は同じ）では、外向きの通信を止める必要がある（test-doubles.md の §2.3）。hub は `docker run` の引数を config から作り、`--network` を足す口を持たない（README §10 の D24）。止め方は、**M4 でユーザーが決める**。決まるまで、これらの項目は行わない。考えた案と、その難点（どれも推測で、試していない）: `--network none` では `-p` の port の公開も効かなくなる見込み。PATH の先頭に置いた `docker` の wrapper で `--network none` を足す方法も、同じ理由で使えない。`[inject.env]` で `HTTPS_PROXY` を届かない proxy に向ける方法は、server が環境変数の proxy に従う場合しか効かず、確実に止める手段ではない。
- 終わったら、`docker ps -a --filter label=mcp-repo-relay.server` で、残ったコンテナがないことを確かめる。

| # | 確かめること | 手順 | 想定（偽物の動き） | 実測（版、日付） |
|---|---|---|---|---|
| 29 | Docker の daemon が固まったときの、hub の後始末の時間 | hub を #31 の image（または、`args` に `sh -c` で HTTP を返すものを書ける image）の docker の upstream で起動し、ready の後に daemon を止める（Docker Desktop を一時停止する、など）。hub に SIGINT を送り、終わるまでの時間と終了コード、ログの `upstream cleanup failed` の行（コンテナ名）を記録する。daemon を戻してから、残ったコンテナを `docker rm -f` で消す。`golang:1.26.11` には `--port` を受けて HTTP を返す server がなく、hub は `-v` を足せないので、自分で書いたソースも渡せない | upstream の後始末は `StopGrace` + 30 秒（既定で 35 秒）で打ち切り、hub は約 48 秒以内に終了コード 4 で終わる（README §8、D37）。偽物では、daemon が固まる場面を作れない | |
| 30 | `upstream.port` と、upstream が実際に listen する port が食い違ったとき | #31 の image で、`port = 9000`、`args = ["http"]`（upstream は既定の 8082 で listen する）にして hub を起動する。#31 と同じく、外向きの通信を止める前提（上の箇条）が当たる | ready にならず、`ready_timeout` の後に終了コード 2。エラーの先頭に、`upstream.port` と `ready_timeout` を確かめる案内が付く（README §10 の D49）。偽物は、起動の時点で終了コード 2 で断り（`StageExited`）、案内は付かない | |
| 31 | 本物の github-mcp-server の image を、hub から起動して使う | config は README §5.2 の例（`args = ["http"]`、`port = 8082`、`--listen-host` なし、`ready_path = "/.well-known/oauth-protected-resource"`）。外向きの通信を止めたうえで（止め方は M4 でユーザーが決める。上の箇条）起動し、socket ごしに `initialize` と `tools/list` を送る。`X-MCP-Tools` で絞った tool だけが返ることと、hub を SIGINT で止めた後にコンテナが残らないことを見る | ready になり、`tools/list` は `X-MCP-Tools` の tool だけを返す。SIGINT で終了コード 0、コンテナは残らない | |

## 3. port の窓についての Docker の前提を、本物の Docker で確かめる（M4）

README §7 の「docker 方式の port」の行と D52 は、次の前提に立っている。どちらも本物の Docker では確かめていない（README §12 の M4）。

- **起動のとき:** Docker が、公開した host の port を、`docker port` が返した時点から持ち続ける。だから exec のような起動の窓はない。
- **運転中と終了のとき:** hub は `docker run` の CLI の終了で、upstream の終わりに気づく。host の port が、それより前に空くなら、exec と同じ形の窓がある（PR #32 のコメントの「別の窓」の確認）。

あわせて、host の port を持つのがどのプロセスかを記録する。README §10 の D53 の確認（listener が、hub が起動した upstream の process group のものか）は、docker ではそのままでは当たらない見込みで、その材料にする（調査メモ [investigation/m1-port-window.md](investigation/m1-port-window.md) の §9 の判断点 7）。

手順は、まだ実行していない下書き。M4 で実行する人（ユーザーか、ユーザーの確認を得たワーカー）が、確かめながら直す。

### 決まり

- **使う image は `golang:1.26.11` だけ**（合意済み。CLAUDE.md、README §5.2）。`--pull never` を付ける。下の小さな HTTP server（標準ライブラリだけ）を、最初に一度だけ `go build` で作り、各回はそれをコンテナの PID 1 として起動する（`go run` だと、コンテナを作るたびにコンパイルし直し、PID 1 が `go` になって止まり方も変わる）。
- **github-mcp-server の image は使わない。token も送らない。** この節の項目は `-p`（port の公開）が要る。外向きの通信を止める方法（[test-doubles.md](test-doubles.md) の §2.3 の `--network none` と、`--internal` の network）では `-p` が効かないので、§2.3 の止め方と両立しない。代わりに、何も外へ送らない server だけを動かす。build のときは、`go` が module や toolchain を取りに行かないよう、`GOPROXY=off` と `GOTOOLCHAIN=local` を渡す（module のない1ファイルで、標準ライブラリだけなので、取りに行くものはない）。コンテナの外向きの通信そのものは止まっていない。外向きを止める決まり（§2.3）は、本物の image に何かを送るときのもので、この節は本物の image も token も使わないため、その対象に当たらない、と考えている。**この手順で進めてよいかは、M4 でユーザーが決める。**
- 本物の `op` と、E2E リポジトリ（`mcp-repo-relay-e2e`）には触れない。hub も使わない（Docker の挙動だけを見る）。
- 作ったコンテナは、終わったら消す（`docker rm -f mrr-port-check mrr-port-check2`）。作業用のフォルダも消す。
- 時刻は、host の同じ時計（perl の `Time::HiRes::time`。秒、小数6桁）で取る。macOS の `date` は ms を出せない。macOS に入っている `/usr/bin/perl` を使う。

### 準備

作業用のフォルダを、リポジトリの `bin/` の下に作る（`bin/` は gitignore 済み。`-v` で渡すので、Docker Desktop の File sharing に `/Users` が入っている必要がある。既定で入っている見込みだが、確かめていない）。

```sh
mkdir -p bin
WORK=$(mktemp -d "$PWD/bin/m4-port.XXXXXX")
```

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
docker run --rm --pull never -v "$WORK":/src -e GOPROXY=off -e GOTOOLCHAIN=local -e CGO_ENABLED=0 \
  golang:1.26.11 go build -o /src/server /src/server.go
```

host の側の道具を、シェルの関数として定義する（どの端末でも使うので、端末ごとに貼る）。bind は、Go の既定と同じく `SO_REUSEADDR` を立てて、`127.0.0.1:<port>` に行う（調査メモの相手と同じ形）。2つ目の引数に `rp` を渡すと、`SO_REUSEPORT` も立てる。Docker の側の listener が `SO_REUSEPORT` を立てていれば、同じ uid の相手は、その隣に並んで bind できる（macOS では、後に bind した側が接続をすべて取った。調査メモ §5.1.2 の表）。そのときは「Docker が port を持っている」ことが、同じユーザーの相手への守りにならない。

```sh
# bind once to 127.0.0.1:$1 and report the result (EADDRINUSE: "Address already in use"); $2 = rp adds SO_REUSEPORT
bind_once() { /usr/bin/perl -MSocket -e 'my ($p, $mode) = @ARGV; $mode = "" unless defined $mode; socket(my $s, PF_INET, SOCK_STREAM, 0) or die "socket: $!\n"; setsockopt($s, SOL_SOCKET, SO_REUSEADDR, 1) or die "setsockopt: $!\n"; if ($mode eq "rp") { setsockopt($s, SOL_SOCKET, SO_REUSEPORT, 1) or die "setsockopt: $!\n" } if (bind($s, pack_sockaddr_in($p, inet_aton("127.0.0.1")))) { print "bind ($mode): ok (the port was free)\n" } else { print "bind ($mode): $!\n" }' "$@"; }
# try to bind 127.0.0.1:$1 every 1 ms for up to 180 s; print the time of the first success; $2 = rp adds SO_REUSEPORT
bind_poll() { /usr/bin/perl -MSocket -MTime::HiRes=time,sleep -e 'my ($p, $mode) = @ARGV; $mode = "" unless defined $mode; my $start = time; printf "poll-start=%.6f\n", $start; while (time - $start < 180) { socket(my $s, PF_INET, SOCK_STREAM, 0) or die "socket: $!\n"; setsockopt($s, SOL_SOCKET, SO_REUSEADDR, 1) or die "setsockopt: $!\n"; if ($mode eq "rp") { setsockopt($s, SOL_SOCKET, SO_REUSEPORT, 1) or die "setsockopt: $!\n" } if (bind($s, pack_sockaddr_in($p, inet_aton("127.0.0.1")))) { printf "bound=%.6f\n", time; exit 0 } close $s; sleep 0.001 } print "not bound within 180 s\n"; exit 1' "$@"; }
# listen on a free 127.0.0.1 port for 120 s and print it
hold_port() { /usr/bin/perl -MSocket -e 'socket(my $s, PF_INET, SOCK_STREAM, 0) or die "socket: $!\n"; setsockopt($s, SOL_SOCKET, SO_REUSEADDR, 1) or die "setsockopt: $!\n"; bind($s, pack_sockaddr_in(0, inet_aton("127.0.0.1"))) or die "bind: $!\n"; listen($s, 16) or die "listen: $!\n"; my ($port) = unpack_sockaddr_in(getsockname($s)); print "holding 127.0.0.1:$port\n"; sleep 120'; }
# run a command and print its exit status and the time it ended
timed() { /usr/bin/perl -MTime::HiRes=time -e 'system(@ARGV); printf "exit=%d end=%.6f\n", $? >> 8, time' "$@"; }
# print the time, then run a command
stamped() { /usr/bin/perl -MTime::HiRes=time -e 'printf "sent=%.6f\n", time; exec @ARGV or die "exec: $!\n"' "$@"; }
```

コンテナの起動の形（端末 A。attached で、hub と同じく `--rm` と `-p 127.0.0.1::<port>`。server がコンテナの PID 1 になる。`<環境変数>` は、各手順で `-e EXIT_AFTER=20` などに置き換える。要らなければ消す）:

```sh
timed docker run --rm --pull never --name mrr-port-check -p 127.0.0.1::8080 \
  -v "$WORK":/src:ro <環境変数> golang:1.26.11 /src/server
```

host の port を知る（端末 B。`docker port` が空でない port を答えるまで繰り返し、答えた直後に、手で打つ間を置かずに両方の形で bind を1回ずつ試し、`docker port` の出力をそのまま記録する）:

```sh
until out=$(docker port mrr-port-check 8080/tcp 2>/dev/null) && [ -n "${out##*:}" ]; do :; done; bind_once "${out##*:}"; bind_once "${out##*:}" rp; echo "$out"; P=${out##*:}
```

server が答えるようになったかは `curl -s "http://127.0.0.1:$P/"`（`ok` が返る）で見る。

記録の共通の欄: 日付、macOS の版、Docker Desktop の版と `docker version --format '{{.Server.Version}}'`、Linux の Docker Engine で行った場合は、その版と `userland-proxy` の設定。

### 32. Docker が、公開した host の port を持ち続けるか（起動のときの窓がない、の前提）

手順:

1. 端末 A で、コンテナを `-e LISTEN_AFTER=20` で起動する（server は、起動から 20 秒の間 listen しない）。
2. 端末 B で、上の `until` の行を実行する。`docker port` が答えた直後に、`SO_REUSEADDR` だけの形と `rp` の形で、1回ずつ bind を試す（コンテナの中ではまだ誰も listen していない）。
3. server が `ok` を返すようになってから、もう一度 `bind_once "$P"` と `bind_once "$P" rp` を実行する。
4. port の持ち主を見る。`lsof -nP -iTCP:"$P" -sTCP:LISTEN` の COMMAND、PID、USER を記録する。その PID の process group と、`docker run` の CLI の process group を比べる（`ps -o pid,pgid,user,command -p <lsof の PID>`。CLI の行は `ps -axo pid,pgid,user,command` の中の、`docker run --rm --pull never --name mrr-port-check` で始まる行。`timed` の perl の行にも同じ文字列が出るが、そちらは `/usr/bin/perl` で始まる）。`lsof` が何も出さなければ、そのことを記録する（このセッションの sandbox で、他人のソケットが見えないことがある。調査メモ §5.1.7。そのときは、ふつうの Terminal.app で見直す）。
5. 逆の向き: 端末 C で `hold_port` を実行し、出た port を `P2` とする。端末 B で `timed docker run --rm --pull never --name mrr-port-check2 -p 127.0.0.1:"$P2":8080 golang:1.26.11 true` を実行し、終了コードと stderr を記録する。
6. `docker rm -f mrr-port-check mrr-port-check2` で消す（端末 A の CLI は、それで終わる）。

想定（確かめていない。PR #32 のコメントの §3）: 2 と 3 は、どちらの形も `Address already in use`（Docker が port を持っている）。5 は `docker run` が失敗する（終了コード 125 の見込み）。持ち主は Docker Desktop の側のプロセス（`com.docker.backend` など）で、`docker run` の CLI とは別の process group の見込み。**`SO_REUSEADDR` だけの形で 2 の bind が通ったら、起動の窓がありうる。** README §7 の docker 方式を勧める文を見直す（D52）。**`rp` の形だけが通ったら、Docker の側の listener が `SO_REUSEPORT` を立てていて、同じ uid の相手が隣に並べる見込み**（4 の USER が自分なら、同じユーザーの相手への守りにならない。D53 は「hub の session の外の同じユーザー」も守る相手に入れている）。Linux で持ち主が root なら、uid が違うので並べない見込み（調査メモ §5.1.2）。

| 見ること | Docker Desktop（macOS） | Linux の Docker Engine（`userland-proxy` の既定） | Linux の Docker Engine（`userland-proxy: false`） |
|---|---|---|---|
| `docker port` の出力（そのまま） | | | |
| 2: listen の前の `bind_once`（`SO_REUSEADDR` だけ） | | | |
| 2: listen の前の `bind_once`（`rp`） | | | |
| 3: server が答えるようになった後の `bind_once`（`SO_REUSEADDR` だけ） | | | |
| 3: server が答えるようになった後の `bind_once`（`rp`） | | | |
| 4: 持ち主（COMMAND、PID、USER、PGID） | | | |
| 4: 持ち主の PGID は、`docker run` の CLI の PGID と同じか | | | |
| 5: 先に持った port を公開したときの `docker run` の終了コードと stderr | | | |

### 33. コンテナが終わる、または止まる途中に、host の port がいつ空くか

`bind_poll` で、host の側から 1 ms おきに bind を試し、「bind が通った時刻」（`bound=`）と「`docker run` の CLI が終わった時刻」（`timed` の `end=`）を比べる。**`bound` が `end` より前なら窓があり、その差が長さ。** 180 秒の間に bind が通らなければ、port は CLI の終了の後も持たれたままか、すぐに再利用されたかで、`bind_once` で確かめ直す。

場面ごとに、端末 A でコンテナを起動し、端末 B で port を知って server が答えるのを待ち、端末 B で `bind_poll "$P"` を始めてから、終わらせる操作をする。各場面 5 回。

| 場面 | 起動のときの環境変数 | 終わらせる操作（端末 C） |
|---|---|---|
| a. コンテナを kill する | なし | `stamped docker kill mrr-port-check` |
| b. upstream が自分で終わる（hub の運転中の終了に当たる形） | `-e EXIT_AFTER=20`（server が答えるようになったら、すぐ `bind_poll` を始める） | なし（listen してから 20 秒後に server が終わる） |
| c. `docker stop`（hub が自分で止める形。hub は先に `Drain` するので、窓があっても当たらない。比べるために測る） | なし | `stamped docker stop -t 1 mrr-port-check` |
| d. コンテナの中の server だけが listener を閉じ、コンテナは生き続ける | `-e CLOSE_AFTER=20` | なし。listen してから 20 秒の後、`curl -sv "http://127.0.0.1:$P/"` の結果（接続の失敗、reset、EOF のどれか）を記録する。server が答えるようになってから 60 秒たったら、`stamped docker kill mrr-port-check`。d では、`bound` を `end` ではなく kill の `sent` と比べる（`bound` が `sent` より前なら、コンテナが生きているうちに port が空いた） |

想定: a〜c は分からない。差が負なら窓。`--rm` の attached の CLI は、コンテナの削除まで待ってから終わる見込みで、そうなら port が空いた後に CLI が終わり、差が負になりうる（PR #35 のレビュー役の推測。確かめていない。hub も `--rm` で起動する）。d では、コンテナが生きている間、bind は通らない（Docker が port を持ち続ける）見込み（確かめていない）。偽の `docker` では、`docker run` のプロセス自身が port を持つので、この比較はできない（PR #32 のコメントの §2）。

| 場面 | Docker Desktop（macOS）: `bound` − `end`（ms。負なら窓）、5 回分 | Linux の Docker Engine（既定） | Linux の Docker Engine（`userland-proxy: false`） |
|---|---|---|---|
| a. kill | | | |
| b. 自分で終わる | | | |
| c. `docker stop -t 1` | | | |
| d. server だけが閉じる（`bound` − kill の `sent`。`curl` の結果） | | | |
| 窓があった場合: その間に `127.0.0.1:<P>` へ来た接続を、host の相手が受けられたか（`bind_poll` を listen する形に変えて測る。手順は、窓が見つかったときに足す） | | | |

- **Linux の Docker Engine は、この Mac にはない。** #32 と #33 の Linux の列をどう埋めるかは、M4 でユーザーが次から選ぶ（どれも試していない）。
  - Linux の VM で行う。ホストへの導入になるので、ユーザーの確認が要る。`userland-proxy: false` は、daemon の設定（`/etc/docker/daemon.json`）を変えて再起動する。
  - 手動で起動する GitHub Actions の workflow（ubuntu の runner には Docker Engine がある。使い捨てなので、`userland-proxy: false` に変えても残らない）で行う。CI の workflow の変更になるので、ユーザーの確認が要る。
  - 行わずに、README §7 に「Linux は未確認」と書く。
- Linux では `lsof` の代わりに `ss -ltnp` が使える。
- 結果で窓が見つかったら、README §7 の「docker 方式の port」の行と D52 を直し、docker の窓への手を決める（D53 は、docker の窓への手を決めていない）。

### 調査メモ §10 の未確認のことのうち、M4 で確かめるもの

調査メモ [investigation/m1-port-window.md](investigation/m1-port-window.md) の §10（と §5.1.7）に挙がっていて、M4 の環境（本物の MCP host、Docker、別の Mac）で確かめるもの。exec の確認（D53。M2 の最初の PR で入る）の実装に依るものは、手順をその後に書く。

| # | 確かめること | 手順 | 実測 |
|---|---|---|---|
| 34 | hub が MCP host の sandbox の中で動くとき（host が relay を起動し、relay が hub を起動する形）に、`/proc`（Linux）と `proc_info`（macOS）を読めるか。読めなければ、exec の upstream は起動できない（fail-loud） | 手順は M2 の実装の後に書く（D53 の確認の自己試験が、読めないことを見分ける見込み。調査メモ §5.1.4） | |
| 35 | macOS で、他人のソケットが見えないのは、OS の制限か、Claude Code のセッションの sandbox か（A1c の可否。調査メモ §5.1.7） | ふつうの Terminal.app と、Claude Code のセッションのシェルの両方で、`netstat -an -p tcp` と `lsof -nP -iTCP -sTCP:LISTEN` を実行し、出る行の数を比べる（行の中身は記録しない）。#32 の 4 で `lsof` が Docker Desktop のプロセスを出せたかも、材料になる | |
| 36 | macOS の amd64（Intel）と、ほかの版での `struct socket_fdinfo` の offset と、libproc の呼び出し | 手順は M2 の実装の後に書く（製品の確認とその自己試験を、その Mac で動かす）。PoC の libproc は arm64 だけ（[investigation/m1-port-window-poc/](investigation/m1-port-window-poc/) の README） | |
| 37 | macOS の別のユーザーのプロセスが、upstream の `127.0.0.1:<port>` の隣に bind できるか、確認がそれを断れるか | 別のユーザーのアカウントが要る（ホストの設定の変更なので、ユーザーの確認が要る）。手順は M2 の実装の後に書く | |
| 38 | 本物の github-mcp-server を exec で起動したときに、D53 の確認が通るか（`--listen-host 127.0.0.1` が要る見込み） | **README §10 の D13 で、github-mcp-server のバイナリはホストに入れないと決めているので、ホストの exec では確かめられない。** 確かめるかどうか、どう確かめるかは、M4 でユーザーが決める。選択肢の1つ（PR #35 のレビュー役の案。試していない）: github-mcp-server の image の中で、linux 向けにクロスビルドした hub（静的なバイナリ）を `-v` で渡して起動し、exec で `github-mcp-server http --listen-host 127.0.0.1 --port ${port}` を起動させる。`-p` が要らないので、`--network none` で外向きを止められる（[test-doubles.md](test-doubles.md) の §2.3 の形）。ホストにバイナリを入れないので D13 とぶつからないが、確かめられるのは Linux の確認だけで、macOS の確認は残る。image の中のバイナリのパスと、image の中で hub を動かせるか（distroless かどうか）は確かめていない | |
| 39 | upstream を unix socket で待たせる手（A5）を docker で使うときの、socket の bind mount が Docker Desktop の host から繋がるか | A5 を採ると決めた場合だけ。手順は、そのときに書く | |
