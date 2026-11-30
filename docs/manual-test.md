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
