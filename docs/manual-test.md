# 手動で確かめる項目

自動テストでは確かめられないことの手順書（README §12 の M4、§15）。確かめたら、結果の欄を埋め、必要なら代役や README を直す。

**本物の `op` を呼ぶ手順は、ユーザーの確認を得てから、ユーザーが在席しているときに行う（CLAUDE.md）。** 承認ダイアログが出る。

MCP host（Claude Code、Codex、Cursor）が stdio の MCP server をどう起動し、最初に何を送るか（プロトコルバージョン、cwd など）を確かめる手順は、別の手順書 [host-protocol-probe.md](host-protocol-probe.md) にある（`server/discover` を扱う PR（stdio の中継）の前に行う。README §10 の D14、D54）。そのうち最小限の回と続きの回は、`scripts/manual/host-probe/run.sh` で1歩ずつ進められる（手順書の §1.3）。最小限の回と続きの回は 2026-12-06 に行い、結果は手順書の §6 と README の D14 にある（フラグの回と全部の回は、まだ）。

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

M2 の後（2026-12-07）: relay が hub を `setsid` で切り離して起動する（新しい session の leader で、制御端末を持たない。README §6.2）ようになったので、13 と 16 は、relay が起動した hub で行う（下の §5 の #45 の形で relay を起動すると、hub はこの形で起動される。README §11-4）。`nohup` の代用の形は、hub がなかったときのためのもの。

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

想定（確かめていない。PR #32 のコメントの §3）: 2 と 3 は、どちらの形も `Address already in use`（Docker が port を持っている）。5 は `docker run` が失敗する（終了コード 125 の見込み）。持ち主は Docker Desktop の側のプロセス（`com.docker.backend` など）で、`docker run` の CLI とは別の process group の見込み。**`SO_REUSEADDR` だけの形で 2 の bind が通ったら、起動の窓がありうる。** その結果も材料にして、token を注入する upstream に exec 方式と docker 方式のどちらを勧めるかを決める（README §7 の「docker 方式の port」の行。D74）。**`rp` の形だけが通ったら、Docker の側の listener が `SO_REUSEPORT` を立てていて、同じ uid の相手が隣に並べる見込み**（4 の USER が自分なら、同じユーザーの相手への守りにならない。D53 は「hub の session の外の同じユーザー」も守る相手に入れている）。Linux で持ち主が root なら、uid が違うので並べない見込み（調査メモ §5.1.2）。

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
| 34 | hub が MCP host の sandbox の中で動くとき（host が relay を起動し、relay が hub を起動する形）に、`/proc`（Linux）と `proc_info`（macOS）を読めるか。読めなければ、exec の upstream は起動できない（fail-loud） | **M4。relay（Q の PR）が入ってから手順を埋める**（host が relay を起動し、relay が hub を起動する形でしか、host の sandbox の中の hub にならないため。host ごとの手順は、いまは作らない）。**目的:** exec の hub が、その host から使えるかを知る（README §10 の D57）。**見るもの:** exec の server 定義で、host から relay ごしに hub を起動したときの hub の終了コードと、`hub.log` の行。自己試験が失敗したときは、hub は secret の解決の前に終了コード 1 で終わり（`op` の承認は出ない）、エラーに `the owner check of the upstream's port does not work on this system (<固定の語>); an exec upstream cannot be used here` が出る（`<固定の語>` は `own listener not found`、`SO_REUSEPORT not detected`、`a free port was accepted`、`not supported on this system` のどれか。設計メモ [design/m2-owner-check.md](design/m2-owner-check.md) の §5.3、§5.4）。**通ったと言える条件:** その host から起動した hub が ready になり（`hub is ready` の行）、exec の upstream への要求が通る（`upstream_not_verified` も、上の文も出ない）。通らなければ、その host では exec を使えないことを、host の名前と版、固定の語と一緒に記録する | |
| 35 | macOS で、他人のソケットが見えないのは、OS の制限か、Claude Code のセッションの sandbox か（A1c の可否。調査メモ §5.1.7） | ふつうの Terminal.app と、Claude Code のセッションのシェルの両方で、`netstat -an -p tcp` と `lsof -nP -iTCP -sTCP:LISTEN` を実行し、出る行の数を比べる（行の中身は記録しない）。#32 の 4 で `lsof` が Docker Desktop のプロセスを出せたかも、材料になる | |
| 36 | macOS の amd64（Intel）と、ほかの版での `struct socket_fdinfo` の offset と、libproc の呼び出し | 手順は M2 の実装の後に書く（製品の確認とその自己試験を、その Mac で動かす）。PoC の libproc は arm64 だけ（[investigation/m1-port-window-poc/](investigation/m1-port-window-poc/) の README） | |
| 37 | macOS の別のユーザーのプロセスが、upstream の `127.0.0.1:<port>` の隣に bind できるか、確認がそれを断れるか | 手順は §4 の #42〜#44（別のユーザーのアカウントが要る） | |
| 38 | 本物の github-mcp-server を exec で起動したときに、D53 の確認が通るか（`--listen-host 127.0.0.1` が要る見込み） | **README §10 の D13 で、github-mcp-server のバイナリはホストに入れないと決めているので、ホストの exec では確かめられない。** 確かめるかどうか、どう確かめるかは、M4 でユーザーが決める。選択肢の1つ（PR #35 のレビュー役の案。試していない）: github-mcp-server の image の中で、linux 向けにクロスビルドした hub（静的なバイナリ）を `-v` で渡して起動し、exec で `github-mcp-server http --listen-host 127.0.0.1 --port ${port}` を起動させる。`-p` が要らないので、`--network none` で外向きを止められる（[test-doubles.md](test-doubles.md) の §2.3 の形）。ホストにバイナリを入れないので D13 とぶつからないが、確かめられるのは Linux の確認だけで、macOS の確認は残る。image の中のバイナリのパスと、image の中で hub を動かせるか（distroless かどうか）は確かめていない | |
| 39 | upstream を unix socket で待たせる手（A5）を docker で使うときの、socket の bind mount が Docker Desktop の host から繋がるか | A5 を採ると決めた場合だけ。手順は、そのときに書く | |

## 4. exec の upstream の、前景の hub の端末と、macOS の別のユーザー（M2）

exec の upstream の子は、子だけの session で起動する（README §10 の D55）。listener の持ち主の確認（D53）は、upstream の port を、子の process group のものか確かめてから使う。自動テストで見られないものを、手で確かめる（設計メモ [design/m2-owner-check.md](design/m2-owner-check.md) の §7.4 と §8.4）。

- #40、#41: 前景の hub を、Ctrl-C で止める、端末を閉じる。どちらでも、hub が子を止め、子と socket が残らない（§7.4）。
- #42〜#44: macOS の別のユーザーが、upstream の `127.0.0.1:<port>` に並べるか、確認がそれを断れるか（§8.4。上の #37）。

**いつ行うか:** #40 と #41 は、O2 の PR の merge の確認のときに、ユーザーに頼む（§7.4）。PR #48 の merge の前に、ユーザーが行った（下の「記録」）。#40 と #41 にかかわる変更（hub の signal の扱い、子の起動と停止）をしたときは、もう一度行う。#42〜#44 は、別のユーザーのアカウントが要る。アカウントは、ユーザーが自分で作る（ワーカーはホストにアカウントを作らない）。作れないときは、#42〜#44 を M4 に回す（README §12 の M4）。

### 決まり

- **本物の `op` は呼ばれない。** config に `[secrets]` がなく、token はダミーの値（`github_pat_dummyMANUAL`）をそのまま書く。
- Docker も MCP host も使わない。upstream は、`internal/hub` のテスト用バイナリの子の役（`hub-test-child`。偽 upstream の応答を返す）を使う。
- 相手（別のユーザー）の server は、下の perl のスクリプトだけを使う。受けた接続の要求の行と、`Authorization` ヘッダの有無（値は出さない）だけを出す。
- 終わったら、作業用のフォルダと `/Users/Shared/mrr-other.pl` を消す。別のユーザーのアカウントを消すかは、ユーザーが決める。

### 準備

PR のブランチを checkout したリポジトリのフォルダで、1回だけ行う（`bin/` は gitignore 済み）。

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

### 40. 前景の hub を Ctrl-C で止める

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

### 41. 前景の hub の端末を閉じる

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

### 別のユーザーの準備（#42〜#44）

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

### 42. 子が listen している間に、別のユーザーが並べるか

hub は、upstream への接続を keep-alive で使い回す。使い回した接続は、張り直さないので確かめ直さない。そのため、相手が並べた後の確かめを見るには、相手の bind の後に、新しい hub の最初の要求を送る。モード（`any` と `v6only`）ごとに、hub を新しく起動する。

1. 端末 A で `mkconf -close-after "$D/close"`、`run_hub`。`port=` を `<port>` とする。**ここでは `post_hub` を送らない。**
2. 端末 C で、`perl /Users/Shared/mrr-other.pl <port> plain` と `perl /Users/Shared/mrr-other.pl <port> rp` を、1回ずつ実行する。
3. 端末 C で `perl /Users/Shared/mrr-other.pl <port> any serve` を実行したまま（`bind (any): ok` か、断られたかを見る）、端末 B で `post_hub` を3回（最初の1回が、この hub の最初の要求）。端末 C を Ctrl-C で止める。端末 A で Ctrl-C。
4. 端末 A で、もう一度 `run_hub`（新しい hub。`<port>` は新しい値になる）。`post_hub` は送らずに、端末 C で `perl /Users/Shared/mrr-other.pl <port> v6only serve` を実行したまま、端末 B で `post_hub` を3回。端末 C を Ctrl-C で止める。端末 A で Ctrl-C。

期待する結果（設計メモ §8.4）:

- 2: どちらも `Address already in use`。
- 3、4: bind は通るか、`Address already in use` で断られるか（どちらも正しい。結果を記録する）。通ったときも、`post_hub` は3回とも `200 OK` で `X-Relay-Error` がなく、端末 C に `connection` の行が出ない（相手が受けた接続は 0。`127.0.0.1` への接続は、`127.0.0.1` に bind した子が受ける）。hub は止まらない。

失敗の見え方（確認の前提が崩れている。記録して報告する）: 2 で bind が通った。3、4 で、端末 C に `connection` の行が出た。`post_hub` が `502` と `X-Relay-Error: upstream_not_verified` を返した（相手の bind が、子の listener の確認を乱した）。

### 43. 起動のときに、別のユーザーが先に port を持つ

1. 端末 A で `mkconf -listen-after "$D/listen"`（`$D/listen` は作らない。子は生きているが listen しない）、`run_hub`。`upstream process started` の行の `port=` を `<port>` とする。
2. **30 秒以内に**、端末 C で `perl /Users/Shared/mrr-other.pl <port> plain serve`。
3. 端末 A の hub が終わったら `echo $?`。端末 C を Ctrl-C で止める。

期待する結果:

- 端末 C: `bind (plain): ok` の後、`connection 1: GET /.well-known/oauth-protected-resource HTTP/1.1; authorization header: no` だけ（ready の確かめの要求。token は付かない）。2つ目の接続はない。
- 端末 A: `level=ERROR msg="the listener on the upstream's port could not be verified; stopping the upstream" reason=no_listener ... when=ready` の後、`mcp-repo-relay: starting the upstream failed: upstream port could not be verified: the listener on 127.0.0.1:<port> is not the upstream's (no_listener); the upstream must listen on exactly 127.0.0.1:${port}, ...` が出て、`echo $?` が `2`。子は残らない（`ps -p <子の pid>` が見出しの行だけ）。

失敗の見え方: `hub is ready` が出た（相手の listener を、子のものとして受け入れた）。端末 C の行に `authorization header: yes` がある、または `POST` の行がある。

2 が 30 秒に間に合わなかったときは、子が終わり、hub は `the upstream exited` の類の文で `2` で終わる。製品の失敗ではない。やり直す。

### 44. 運転中に子が listener を閉じ、別のユーザーが port を取る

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

### 後始末

```sh
rm -rf "$D"
rm /Users/Shared/mrr-other.pl
```

### 記録

この手順の #43 と #44 の流れ（終了コード、ログ、相手の受けた接続）は、2026-12-06 に、この Mac で、相手を同じユーザーにして確かめた（O2 の作業）。#40 と #41 は、O2 の作業で、端末の操作の代わりに hub へ `kill -INT` と `kill -HUP` を送って、ログと後始末を確かめた後、2026-12-06 に、ユーザーが Terminal.app で本物の端末の操作（Ctrl-C、ウィンドウを閉じる）を行い、全項目が通った（下の表）。別のユーザー（#42〜#44）は、まだ行っていない。

| # | 結果（日付、macOS の版、`<other>` の uid は自分と違うか） |
|---|---|
| 40 | 2026-12-06。ユーザーが Terminal.app で、`d9a896c` のバイナリを使って `scripts/manual/hub-terminal/run.sh 40` の元になったスクリプトで実行し、全項目 PASS（`signal=interrupt`、hub の終了コード 0、`op` の呼び出し 0 回）。結果は PR #48 のコメント（https://github.com/kiyohara/mcp-repo-relay/pull/48#issuecomment-7447396450）。macOS の版は記録していない。`<other>` は使わない |
| 41 | 2026-12-06。同じ形で `run.sh 41` の元になったスクリプトで実行し、全項目 PASS（`signal=hangup`、`op` の呼び出し 0 回。hub の終了コードは記録できない）。結果は同じコメント。macOS の版は記録していない。`<other>` は使わない |
| 42 | 2 の plain / rp: 3 の any（bind、接続の数）: 4 の v6only（bind、接続の数）: |
| 43 | |
| 44 | |

## 5. relay と、本物の MCP host、本物の `git`、本物の upstream（M4）

M2 の relay のうち、自動テストで見られないもの（設計メモ [design/m2-relay.md](design/m2-relay.md) の §16 の「M4 への申し送り」）。自動テストは、偽の `git`、op のモック、偽 upstream、偽の `docker` で確かめている（README §12 の M2）。ここに挙げるのは項目と要点で、手順の細部（config、使う host の版、本物の `op` を呼ぶ順）は M4 で決めて、この節に書き足す。

**いつ行うか:** M4。relay を起動すると hub が起動され、config に `op://` の参照があれば、本物の `op` が呼ばれる。本物の `op` を呼ぶ項目（#45、#46、#50、#52、#51 の E2E で集める分と、上の #13、#16 を relay の形で行うとき）は、ユーザーの確認を得て、ユーザーが在席しているときに行う。#47〜#49 は key と `git` の振る舞いを見るだけなので、`[secrets]` のない config（§4 と同じく、ダミーの token を直接書く）で行う。`op://` のある config で行うなら、同じくユーザーの確認が要る。

### 決まり

- **本物の `op` は、ユーザーの確認を得てから呼ぶ**（CLAUDE.md）。token の値を、画面、ログ、記録に出さない。
- E2E リポジトリへの write を伴う手順は、ここには置かない（README §12 の M4 の E2E で扱う）。
- 終わったら、起動した hub を止める。M3 の版の relay が起動した hub は、リポジトリのフォルダで `mcp-repo-relay stop <name>` を実行して止める（README §8。下の §6 の #53）。`/_relay/stop` を受けない hub（M2 の版の hub など。`stop` は `cannot stop: ...` と終了コード 2 を返す）は、signal で止めるしかない。**記録か health の `pid` だけを根拠に signal を送らない**（pid は使い回されうる。404 の答えも、直前にその pid が health に答えたことまでしか示さない）。送ってよいのは、その手順で自分が起動した hub を、起動のときから特定していて、送る直前にも、起動の直後に控えた値と照らせたときだけ。起動の直後に、key、pid、開始時刻（`ps -p <pid> -o lstart=`。ローカルの時刻で、起動の前に `date` で控えた時刻の後であること）を控える。送る直前に、次がすべて控えと同じであることを確かめる: health が HTTP 200 で、その `key` と `pid`（`curl -s --unix-socket "<state dir>/hub.sock" http://hub/_relay/health`。socket が代わりの置き場所にあるときは、state dir の `socket-path` に書かれたパス）、`meta.json` があればその `hub_pid`、`ps -p <pid> -o lstart=` の開始時刻、実行ファイル（`ps -p <pid> -o comm=` が `mcp-repo-relay`）、`/usr/sbin/lsof -a -p <pid> -d 3 -Fin` の inode とパスが、その state dir の `hub.lock` のもの（hub は fd 3 で lock を持つ。README §6.2）。照らせたら、すぐに SIGTERM を1回だけ送る（SIGKILL は送らない）。最後の照らしの後にも、pid が使い回される隙間は 0 ではない。照らせなければ送らず、記録する。§6 の `notehub`、`hubcheck` は、この照らしの形。state dir は README §6.1。`hub.lock` は消さない。

### 確かめる項目

| # | 確かめること | 手順の要点 | 期待する結果 | 実測（版、日付） |
|---|---|---|---|---|
| 45 | 本物の MCP host から relay を起動して使う（Claude Code、Codex、Cursor（IDE）、cursor-agent のそれぞれ） | **本物の `op`。先に確認し、ユーザーが在席しているときに行う。本物の host は、ユーザーが起動する。** リポジトリの host の設定（README §5.1 の例）に relay を書き、host から tool を一覧して、read だけの tool を1つ呼ぶ。続けて、同じリポジトリで2つ目のセッション（別の host でもよい）を開き、同じことをする | どの host でも tool が使える。1Password の承認は最初のセッションだけ（2つ目は動いている hub を使う）。host が渡す環境で state dir が分かれれば（README §6.1 の注意）、承認は2回になる。そのときは、どの host とどの host が分かれたかを記録する | |
| 46 | host が起動の途中で relay を打ち切っても、hub は起動を続け、次の relay がそれを使う（設計メモの C3。README §10 の D62） | **本物の `op`。先に確認し、ユーザーが在席しているときに行う。本物の host は、ユーザーが起動する。** 承認ダイアログを出したまま、host の起動の待ちを超えるまで放置する（Codex は `startup_timeout_sec` を既定の 10 秒のままにすると当たる見込み）。host が relay を打ち切ったら承認し、host で server を起動し直す。各 host が何秒で打ち切るか、打ち切った後に自分で起動し直すかも記録する。hub の secret の解決には期限（既定 90 秒）があり、host の待ちがそれより長いと、hub の側が先に失敗しうる。下の「期待する結果」を確かめるのは、host が、その期限の中で relay を打ち切った回に限る（期限を過ぎた回は、何が起きたかを記録する） | 承認は1回。起動し直した relay は、動いている hub を使う（起動中なら `waiting for the hub for "<name>" that another session is starting` を出して待つ）。hub は1つ | |
| 47 | 本物の `git` で、key が期待どおりか（worktree、サブフォルダ、submodule、symlink の root） | それぞれのフォルダを cwd にして、`--root` なしで relay を起動する（host から、または端末から。host から起動するときは、本物の host をユーザーが起動する）。できた state dir の key と、hub の数を見る | key は `git rev-parse --show-toplevel` が返すフォルダ（symlink を解いた realpath）で決まる。サブフォルダは repo root と同じ key、worktree は別の key（README §6.4）。submodule と symlink の root は、結果を記録する | |
| 48 | macOS の大文字と小文字を区別しないファイルシステムで、`--root` の書き方で key が分かれるか | 同じフォルダを、大文字と小文字だけが違う2つの `--root` で指定して、relay を起動する | 別の key、別の hub になるかを記録する（別の key なら hub が2つになる。壊れはしない。設計メモの §16 の「key のゆれ」）。直すかは、結果を見て決める | |
| 49 | Command Line Tools のない Mac で、relay が `/usr/bin/git` を呼んだときに何が起きるか | 本物の host は、ユーザーが起動する（`[secrets]` のない config でも要る）。GUI から起動した host（狭い PATH）から、`--root` なしで relay を起動する | 結果を記録する（Command Line Tools の案内のダイアログが出うる。推測。設計メモの §16）。`--root` を書けば、relay は `git` を呼ばない | |
| 50 | 運転中に upstream が終わった後、tool を使ったときに承認が出て、成功する（D64） | **本物の `op`。先に確認し、ユーザーが在席しているときに行う。本物の host は、ユーザーが起動する。** 先に、起動し直しの上限に当たっていないこと（state dir の `respawns`）を確かめる。hub が動いている間に upstream を終わらせる（docker ならコンテナを止める。手順の細部は M4 で決める）。その後、すでに hub につないでいた同じ relay（host のセッションを閉じずに）から、read だけの tool を呼ぶ | tool を呼んだときに承認が出て、承認すると成功する（その relay が残っていて、起動し直しの条件（README §6.3）を通ったとき）。今回が1件として `respawns` に記録される（窓の外の古い行は書き直しで落ちるので、行の数がちょうど1つ増えるとは限らない） | |
| 51 | 起動し直しの上限（state dir ごと（同じ state home の中の key ごと）に 10 分に 3 回）の窓の長さと回数が、本物の upstream（github-mcp-server）の落ち方に合うか | **E2E で集める分は本物の `op` を呼ぶので、先に確認し、ユーザーが在席しているときに行う。日々の利用の分は、利用者がふだん使った後に、すでにある `hub.log` と `respawns` を読むだけで、この確認のために relay や `op` を動かさない。** M4 の E2E と日々の利用で、`hub.log`（hub が終わった理由）と `respawns` を集める | 窓の長さと回数を直すかを決める（D64 の限定。README §6.3） | |
| 52 | github-mcp-server が idle の接続を閉じる瞬間に要求が重なって、502（`upstream_unreachable`）が実際に起きるか（D66） | **本物の `op`。先に確認し、ユーザーが在席しているときに行う。本物の host は、ユーザーが起動する。** github-mcp-server の HTTP server の idle の接続の期限と、hub が upstream への idle の接続を閉じる期限（90 秒。`internal/hub/server.go` の `idleConnTimeout`）を調べ、短いほうを確かめる。同じ接続がまだ使い回される間隔で試す: github-mcp-server の期限のほうが短ければ、その期限の前後の間隔で、read だけの tool を呼ぶ。hub の 90 秒のほうが短ければ、hub が先に接続を閉じるので、この競合は起きにくい（hub が閉じた後に呼んでも、新しい接続を試すだけになる）。そのことを記録する。手順の細部は M4 で決める | 結果を記録する。起きるなら、送り直すか、hub の設定を見直すかを決める（D66 で採らなかった案） | |

## 6. M3 の idle、残りの知らせ、運用コマンド（`ps`、`doctor`、`stop`、`logs`）

自動テストは、実装の PR で足した部品ごとのテスト（偽の `git`、偽 upstream、偽の `docker`、op のモック）と、完了条件の受け入れのテスト（設計メモ [design/m3-lifecycle.md](design/m3-lifecycle.md) の §11.1。P9、PR #82 で入った。`internal/cli/acceptance_test.go` の `TestAcceptIdle`、`TestAcceptKill9`、`TestAcceptStop`。exec と偽の `docker` の両方）。受け入れのテストは、idle の行、kill -9 の後の WARN の行、`ps` と `doctor` の出力の全体、`stop` の行を確かめた。下の #54 と #55 の期待する行は、その文面と照らしてある。ここは、端末から本物の relay と hub を動かして、idle の後の終了、kill -9 の後の復旧と知らせ、運用コマンドを、目で確かめる手順（同 §11.6）。

**手順は、まだ実行していない下書き。** 期待する行と終了コードは、コード（`internal/ops`、`internal/cli`、`internal/hub`）の文と照らして書いた。行う人（ユーザー）が、確かめながら直す。時間（「2 分 30 秒」など）は、見る目安で、期限として保証されたものではない。

**いつ行うか（2026-12-09 のオーケストレーターの決め）:** #53〜#56 は、いま行える（偽 upstream を使い、本物の `op`、MCP host、upstream の Docker を使わない）。#57〜#60 は M4（本物の Docker と、本物の host を使う）。

### 決まり

- **#53〜#56 の実行に、本物の `op`、Docker、MCP host は要らない。** ただし、下の「準備」のビルドには Docker（`dev` コンテナ）が要る。同じ版のビルド済みのバイナリ（`bin/mcp-repo-relay` と `bin/darwin-test/internal/hub.test`）があれば、ビルドは省ける。config に `[secrets]` を書かず、token はダミーの値（`github_pat_dummyMANUAL`）をそのまま書く（§4 と同じ。直接書くのは、このダミーの値に限る）。`op://` がないので、hub も `doctor` も `op` を探さない。docker の server がないので、`doctor` は Docker に問い合わせない。
- upstream は、`internal/hub` のテスト用バイナリの偽 upstream の役（`fake-upstream`）に `-hold-lock` を付けて使う（[test-doubles.md](test-doubles.md) の §2.2 の「upstream の生死の観測」）。偽 upstream は、`<観測のフォルダ>/<pid>.lock` に排他の lock を持ち、終わるまで放さない。動いているかは、その lock で見て、pid に signal を送らない。lock が空いたことは、ふつうはその upstream が終わったことを示すが、pid がないことや、終わった理由の証明にはならない。止めるときは、そのフォルダに `stop` のファイルを置く（20 ms ごとに見ている。**同じフォルダを使う upstream は、すべて止まる**）。
- **signal を送るのは、#54 の、自分が起動した hub への kill -9 だけ**（下の `notehub` で起動の直後に控え、`killhub` で、送る直前に、控えと2回照らす）。記録か health の pid だけを根拠に、signal を送らない。同じ場面（hub の kill -9 の後の復旧と知らせ）は、自動のテスト（P9。PR #82 で入った `TestAcceptKill9`）が、テストの hub が自分に SIGKILL を送る形で確かめた。ここでの手の kill -9 は、本物の relay と hub で目で見るためのもの。
- state home は、作業用のフォルダの下に置く（`XDG_STATE_HOME` を、どの端末でも設定する）。ふだんの state home には触れない。
- 作業用のフォルダを消すのは、下の「後始末」の `cleanup` だけ（作ったフォルダと同じであること、`stop` の成功、`stop` のファイル、観測の lock が全部空いたこと、を確かめた後）。
- **今回作ったもの以外に作用しうる所:** 準備のビルドは、既にある `bin/mcp-repo-relay` と `bin/darwin-test`（ほかのパッケージのテスト用バイナリも）を作り直す。`touch "$D/obs/stop"` は、`$D/obs` を使う偽 upstream を、どれも止める（今回の upstream だけとは限らない）。`leftovers` を手で消すときは、パスを打たずに `$(sdir <key>)` を使い、key が今回控えたものであることを確かめる。#57 の `docker rm -f` は、今回見たコンテナの ID だけに使う。
- **zsh について:** 対話の zsh は、既定では `#` をコメントとして扱わない。どの端末でも、最初に `setopt INTERACTIVE_COMMENTS` を単独で打つ。下の貼るブロックには、コメントを書いていない（説明は、ブロックの下の箇条）。

### 準備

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
cleanup() {
  case "$D" in /*) ;; *) echo "D is not an absolute path: nothing removed"; return 1 ;; esac
  [ "$(stat -f '%d:%i' "$D")" = "$DI" ] || { echo "D is not the folder made here: nothing removed"; return 1; }
  [ "$XDG_STATE_HOME" = "$D/state" ] || { echo "XDG_STATE_HOME is not the one of D: nothing removed"; return 1; }
  for x in state obs repo; do
    [ -d "$D/$x" ] && [ ! -L "$D/$x" ] || { echo "$D/$x is not a folder made here: nothing removed"; return 1; }
  done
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
- `cleanup` は、下の「後始末」で使う。
- 時刻は、どこでも `date`（ローカルの時刻）で控える。`ps -o lstart` もローカルの時刻（タイムゾーンの表示はない）、`hub.log` の `time=` はローカルの時刻に offset が付いた形。`meta.json` の `started`、`ps` の `STARTED` と `LAST REQUEST` は UTC（`Z` つき）。比べるときは、そろえてから比べる。
- 以下で、`<key>` は state dir の名前（16 桁の16進）、`<state dir>` は `$XDG_STATE_HOME/mcp-repo-relay/<key>`。macOS の `/tmp` は `/private/tmp` への symlink なので、`REPO`（`git` が返す realpath）と `lsof` のパスには `/private/tmp/...` が出る。

### 53. `ps`、`doctor`、`logs`、`stop` を、動いている hub で見る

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

### 54. kill -9 の後の復旧と、残りの知らせ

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

### 55. idle の後の終了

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

### 56. Mac の眠りと idle（README §6.3 の時計。D84）

#55 の 1 の後（`idle_timeout` 2 分）、すぐに Mac を 10 分ほど眠らせる（アップルメニューの「スリープ」）。起きたら、起きた時刻（`date`）を控えて、#55 の 3 を行う。

- 見ること: 今回の idle の行が1つ増え、その `time=`（UTC にそろえる）が、期限（#55 の 1 で控えた `LAST REQUEST` + 2 分）より前でないこと。起きてから、その行の時刻と、lock が空いた時刻、`none` になった時刻を、それぞれ書き留める（起きてから 30 秒ほど、が目安。見張りの時刻は保証されない）。
- ログからは、どちらの時計（壁時計か monotonic）で idle になったかは分からない（README §6.3 は、眠りの間は monotonic が進まない見込みで、壁時計の差で idle になると書く。その見込みを、この時刻の記録で確かめる材料にする）。
- 時刻を手で戻す確かめは、システムの設定の変更なので行わない。

### 実測（#53〜#56）

| # | 実測（版、日付）。期待と違った行は、そのまま写す（secret とパスの中のユーザー名は伏せる） |
|---|---|
| 53 | |
| 54 | |
| 55 | |
| 56 | |

### 後始末（#53〜#56）

作業用のフォルダを作った端末（`D` と `DI` を持つ端末）で、`cleanup` を1回打つ。ほかの端末の relay（`send`）が終わっていることを、先に確かめる。

`cleanup` は、次を順に確かめ、どれかが通らなければ、何も消さずに、その理由の1行を出して戻る: `D` が絶対パスで、今の `stat -f '%d:%i'` が `DI` と同じ。`XDG_STATE_HOME` が `$D/state`。`$D` の `state`、`obs`、`repo` が symlink でないフォルダ。`$D/repo` で `stop` が 0 で終わる（どの key も `stopped: ...` か `not running: ...`）。`$D/obs/stop` を置けた。`$D/obs` を列挙でき、その `*.lock` が全部 `free` になる（0.2 秒おきに 50 回まで見る。`locksfree` の行が出る）。全部が通ったときだけ、`cd /` の後に `rm -rf "$D"` で消し、`removed ...` を出す。

途中で戻ったときは、出た行と、そこまでの出力を記録し、原因を確かめてから、もう一度 `cleanup` を打つ（`stop` のファイルは残ってよい。フォルダごと消える）。

### 57〜60. 本物の Docker と host（M4）

**本物の Docker の項目（#57、#58）は、github-mcp-server の image を動かす。外向きの通信の止め方が M4 で決まるまで行わない**（上の §2 の「hub から本物の Docker を動かす項目」の前提と同じ）。token は `github_pat_dummy` で始まるダミーの値だけを送る。本物の `op` は使わない（`env:` の参照にする。#59 も `op://` のない定義で行う）。state home は、#53〜#56 と同じく作業用のフォルダの下に置き、hub への kill -9 は #54 の `notehub` と `killhub` の照らしを通ったときだけ送る。後始末は `cleanup` で行う。

| # | 確かめること | 手順の要点 | 期待する結果 | 実測（版、日付） |
|---|---|---|---|---|
| 57 | docker の upstream で、hub の kill -9 の後に残るコンテナと、その確かめ方と消し方（README §7 の「残った upstream」の行） | docker の server で、#54 の 1 と同じ形で relay から hub を起動し（動いていないことを確かめ、時刻を控えてから `send`）、`ps` の `UPSTREAM` の `docker "<name>"` と `<key>` を控え、`notehub <key>` の後に `killhub`（照らしが控えと合ったときだけ kill -9）。**その hub が使った Docker の上で**（同じ `DOCKER_HOST` と context の端末で）、`docker ps --filter label=mcp-repo-relay.key=<key> --format '{{.ID}} {{.Names}}'` で残るコンテナを見て、その ID を控える（ID と名前だけを出す。既定の `COMMAND` の欄は config の引数を出しうるので使わない）。`docker ps` は CLI のプロセスを見ないので、CLI は `ps` の行の `docker CLI pid <pid> exists` / `does not exist` で見る（自動のテスト `TestAcceptKill9` が見た `exists` は、偽の `docker` の CLI が hub の後も生き続ける形を写したもの。本物の `docker run` の CLI がどちらになるかを、ここで確かめて書き留める）。`doctor` を実行し、`it is the recorded container, on the current Docker; to check it and remove it, see the README (section 7, the row on upstreams left behind), on the Docker that the hub used` の行に出た名前が、控えた ID の名前と同じときだけ、同じ Docker の上で `docker rm -f <控えた ID>` で消す（名前で消さない。確かめてから消すまでに名前が使い回されれば、名前は別のコンテナを指しうる）。別の Docker（別の `DOCKER_HOST` か context）の上で同じ名前を見ても、それが残りとは言えないので消さない。この時点の手がかりは `meta.json` にあり、`leftovers` はまだない。次に `send` で新しい hub を起動し（`leftovers` に持ち越される）、`stop` で止めた後、対象の key、残りが片づいたこと、session がないことを確かめてから、案内のとおり `leftovers` を消す | kill の後、コンテナは残る（`docker ps` に名前が1つ）。`ps` は `left` と `may be left (from meta.json): ... docker container "<name>"; ...; the container is not checked (doctor checks it)`（`meta.json` からの知らせは、次の hub が起動するまで消えない）。`doctor` は「記録のコンテナ」の行（`warn`、`exit=0`）。`docker rm -f` の後の `docker ps` は何も出さない。M3 の残りの知らせ（`ps`、`doctor`、`stop` の行と、次の hub の WARN）には `docker rm -f` が出ない（hub のログには、hub 自身の後始末の結果の `docker rm -f did not confirm ...` の WARN が出うる） | |
| 58 | `stop` の時間（本物の Docker） | 動いている docker の hub に `stop` を実行し、始めから結果の行までの時間を、利用者の側で測る（合否の基準にしない）。別に、upstream の ready を待っている（`ready_timeout` の中の）起動の途中の hub に `stop` を実行し、`waiting up to 2m20s for it to answer` の行からの時間を記録する | 結果は `stopped: ...`（`exit=0`）。58 秒（`StopBudget` + 10 秒）は POST を送った時からの期限で、コマンドの始めからの時間ではない。起動の途中の hub は、既定で 140 秒まで待つ（`ready_timeout` が上限の 5 分なら 410 秒）。待つ間に lock が空けば、POST を送らずに終わり、0 になりうる（その行を書き留める）。待つ間に起動が失敗すれば、`stopped: ...` 以外の結果も正しい（何が出たかを書き留める） | |
| 59 | GUI から起動した host での PATH の補完（README §5.1、§12 の M4） | **本物の host は、ユーザーが起動する。** `op://` のない定義（token はダミーか `env:`）の docker の server で行う（`op://` を使うと本物の `op` を呼ぶ道になり、PATH の確かめには要らない）。前提として、`docker` が、補う先（`/opt/homebrew/bin` か `/usr/local/bin`）にだけあり、GUI の host が relay に渡す元の PATH にはないことを、記録する（元の PATH をどう見たかも）。Dock などから起動した host で server を使い、docker の upstream が起動して tool が使えることで、relay が補った PATH の `docker` が使えたことを見る。relay は補った環境を hub に渡すので、ふつうの、relay が起動した hub の `hub.log` に `added directories at the end of PATH` の行は出ない（その行は、補う前の環境で起動された hub が足したときだけ）。端末から実行した `doctor` は、host の環境を見ない | 元の PATH に `docker` がなくても、docker の upstream が起動し、tool が使える | |
| 60 | `hub.log` の量（README の D78） | 本物の host で、ふだんどおり使った後の `hub.log` の大きさを、`doctor` の `hub.log is <size>` で記録する（きれいに止まった key は `ps` に出ないので、`doctor` で読む。使った日数と、セッションの数も）。この確かめのために relay や `op` を動かさない | 回転を入れるか、入れるならどの形かを決める材料にする（README §12 の M4） | |
