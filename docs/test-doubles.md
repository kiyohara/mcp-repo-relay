# テスト用の代役（op のモックと偽 upstream）

M1（hub）と M2（relay）の自動テストで使う代役の使い方と、設計判断の記録。仕様の出どころは README §14.1（テストの書き方の制約）、§14.3（op のモック）と、調査メモ [m0-github-mcp-server.md](investigation/m0-github-mcp-server.md) の §3。

| 代役 | 置き場所 | 形 |
|---|---|---|
| op のモック | `internal/testutil/opmock/testdata/bin/op` と、Go の helper `internal/testutil/opmock` | bash のスクリプト（macOS 標準の bash 3.2 で動く） |
| 偽 upstream | `internal/testutil/fakeupstream` | Go の package。テストのプロセスの中でも、別プロセスでも動く |

どちらも Go のないホストの Mac で動く。テストの実行中に `go` を呼ばない。`scripts/dev.sh go test ./internal/testutil/...` と `scripts/test-darwin.sh ./internal/testutil/...` の両方で通る。

`internal/testutil` を import してよいのは `_test.go` だけ（`testing` と MCP Go SDK が relay のバイナリに入らないように、`.golangci.yml` の depguard で検査している）。

`kind = "docker"` 用の偽の `docker` コマンドは、ここにはない（M1 で作る）。

## 1. op のモック

### 1.1 使い方

テストごとに `opmock.New(t)` で設定を作り、テスト対象のプロセスに環境変数を渡す。PATH の先頭にモックのフォルダが入るので、テスト対象は本番と同じ `op` provider のコードで、名前 `op` を解決する。

```go
m := opmock.New(t)                                       // fixture と呼び出しの記録を t.TempDir() に作る
m.SetSecret("op://Vault/Item/token", "github_pat_dummy") // 参照と値を登録する（値の決まりは §3）
m.SetDelay(300 * time.Millisecond)                       // 承認待ちの遅延（任意）
m.SetFail(opmock.FailDenied)                             // 失敗の再現（任意）

// 土台の環境変数は、必要なものだけにする。os.Environ() をそのまま渡さない
base := []string{"PATH=/usr/bin:/bin", "HOME=" + t.TempDir(), "TMPDIR=" + os.Getenv("TMPDIR")}
cmd := exec.Command(hubBinary, args...)
cmd.Env = m.Env(base)                                    // PATH の先頭にモック、OP_MOCK_* を設定
...
if n := len(m.ReadCalls()); n != 1 { ... }               // op read が何回呼ばれたか
```

**本物の `op` に届かせないための決まり**（README §14.1）

開発機の Mac には本物の `op` が入っている（Homebrew なら `/opt/homebrew/bin/op`）。コンテナと CI にはないので、届いてしまう誤りは Mac でしか表に出ず、出たときには本物の承認ダイアログが開く。

- **テストは、`op` を名前で実行する前に、解決先がモックであることを確かめる。**
  - `m.RequireFirstInPath(t, pathList)` は、PATH の値を渡すと、`op` の解決先がこのモックでなければテストを失敗させる。何も実行しない。
  - `opmock.Resolve(pathList)` は、解決先のパスを返すだけの関数。hub が PATH を補った後の値を、`op` を実行せずに調べられる（PATH を補う処理を、実行を伴わない関数にしておくと比べやすい）。
- 土台の環境変数に `os.Environ()` をそのまま使わない。開発者の PATH（本物の `op` があるフォルダを含む）と、関係のない環境変数がテスト対象に渡る。上の例のように、必要なものだけを並べる。
- モックを直接実行するときは `m.Path()`（絶対パス）を使う。`exec.Command("op")` は、テストのプロセスの PATH で名前を解決する。
- relay と hub が PATH に補うフォルダ（`/opt/homebrew/bin`、`/usr/local/bin`）は、**末尾**に足す（README §5.1、§10 の D20）。先頭に足すと、モックより先に本物が見つかる。
- **モックを置かないテストは、末尾に足す決まりでは守れない。** 「`op` が見つからない」場合を確かめるテストなどは、PATH にモックを入れない。そのまま hub が `/opt/homebrew/bin` を補うと、Mac では本物の `op` が見つかる（先頭でも末尾でも同じ）。そのため、補うフォルダは、テストで差し替えられる形で実装する（M3 への要件。README §5.1）。テストは、補うフォルダを空のフォルダなどに差し替えたうえで、テスト対象が使う PATH を `opmock.Resolve` に渡し、**何も見つからないこと**（`ok` が false）を確かめてから実行する。

そのほか

- `SetDelay` と `SetFail` は、その後に作った `Env` に効く。`SetSecret` はすぐに効く（スクリプトが呼び出しのたびに fixture を読むため）。
- `op` provider をテストのプロセスの中で動かす場合は、`m.Setenv(t)` を使う（`t.Setenv` と同じく、並列のテストでは使えない）。この場合も、実行の前に `m.RequireFirstInPath(t, os.Getenv("PATH"))` で確かめる。
- `opmock.New` は、cwd から上にたどってリポジトリの中のスクリプトを探す。cwd を変える前に呼ぶ。
- fixture と `OP_MOCK_VALUE__*` に入れるのは、テスト用の偽の値だけ（§3）。

### 1.2 対応するコマンドと環境変数

| コマンド | 内容 |
|---|---|
| `op read [-n\|--no-newline] <op://VAULT/ITEM/FIELD>` | 値を stdout に出す |
| `op --version` | 版の番号だけを出す |
| それ以外（`op inject`、`op run` を含む） | 終了コード 64 で失敗する（未対応） |

| 環境変数 | 内容 |
|---|---|
| `OP_MOCK_FIXTURES=<file>` | `op://VAULT/ITEM/FIELD=value` の行を並べたファイル。`<参照>=` で始まる最初の行を使い、行の残りが値になる。ほかの行（コメントや空行）は無視する。値に改行は入れられない |
| `OP_MOCK_VALUE__VAULT__ITEM__FIELD=<value>` | 参照1つ分の値。名前は、参照から `op://` を除き、`/` を `__` に、それ以外の `[A-Za-z0-9_]` でないバイトを `_` に置き換えたもの（ASCII でない1文字は、複数の `_` になる）。fixture より優先する |
| `OP_MOCK_DELAY=<秒>` | `op read` が答える前に待つ（小数も可）。承認ダイアログの代わり |
| `OP_MOCK_FAIL=denied\|timeout\|not_found\|locked` | `op read` を、本物に近いメッセージで失敗させる（遅延の後） |
| `OP_MOCK_CALL_LOG=<file>` | 呼び出しごとに1行を追記する。行は、`op` と引数をタブで区切ったもの。引数の中の `%`、タブ、改行、復帰は `%25`、`%09`、`%0A`、`%0D` と書く（`m.Calls()` が元に戻す）。遅延の前に書く。解決した値は書かない |

`OP_MOCK_DELAY` と `OP_MOCK_FAIL` が効くのは `op read` だけ（`op --version` は、遅延も失敗もしない）。

### 1.3 出力形式と終了コード（想定）

**本物の `op` とは、まだ照合していない。** 下の表は想定で、スクリプトの冒頭とテスト（`opmock_test.go`）にも同じ内容を書いてある。照合する項目は [manual-test.md](manual-test.md) の §1。メッセージは `opmock.Msg*` の定数にあり、hub のテストはそれを参照する（文字列を写さない）。

| 場面 | stdout | stderr | 終了コード |
|---|---|---|---|
| 成功 | 値と改行（`-n` なら改行なし） | なし | 0 |
| 失敗（共通） | なし | `[ERROR] YYYY/MM/DD HH:MM:SS <メッセージ>` の1行 | 1 |
| `denied`（承認を拒否） | | `authorization prompt dismissed, please try again` | 1 |
| `timeout`（承認が時間切れ） | | `authorization timeout` | 1 |
| `not_found`、または登録のない参照 | | `could not read secret '<参照>': "<ITEM>" isn't an item in the "<VAULT>" vault` | 1 |
| `locked`（アプリが lock されている、届かない） | | `connecting to desktop app: read: connection reset, make sure the CLI is correctly installed and Settings > Developer > Integrate with 1Password CLI is enabled in the 1Password app` | 1 |
| 参照の形式が不正 | | `could not read secret '<参照>': invalid secret reference '<参照>': secret references should match op://<vault>/<item>[/<section>]/<field>` | 1 |
| モックの使い方の誤り（未対応のコマンド、`OP_MOCK_*` の値が不正など） | なし | `op mock: <内容>` | 64 |

- `locked` のメッセージは、特に根拠が弱い。「アプリに届かない」ときの文言を当てているだけで、lock 中に本物が何を出すかは分かっていない。
- `denied` と `timeout` のメッセージは、bizdate の README のトラブルシュート表（README §15）と突き合わせていない（このブランチの作業では、ほかのリポジトリを読めなかった）。M1 で hub のエラー処理を書くときに確かめる。
- hub は、照合が済むまで、メッセージの文字列で分岐しないほうがよい。

### 1.4 モックで確かめられないこと

- TTY のない常駐プロセスから呼んだときに、承認ダイアログが本当に出るか（README §11-4。M4）。
- 複数の参照を続けて `op read` したときに、承認が何回求められるか。`op read` を参照ごとに呼ぶか、`op inject` でまとめるか（README §5.3）の判断材料になるので、[manual-test.md](manual-test.md) の §1 に入れた。

## 2. 偽 upstream

### 2.1 使い方（テストのプロセスの中）

```go
up := fakeupstream.Start(t, fakeupstream.Options{ExpectedAuthorization: "Bearer github_pat_dummy"})
// up.URL は "http://127.0.0.1:<port>"。どのパスも MCP の endpoint
```

`fakeupstream.NewHandler(opts)` は `http.Handler` を返すので、自分で listen させてもよい。

### 2.2 使い方（別プロセス。`kind = "exec"` の upstream）

別のバイナリは作らない。**テスト用バイナリ自身を、別の役で起動し直す。** そのため、偽 upstream を別プロセスで使うテストの package は、`TestMain` の先頭で hook を呼ぶ。

```go
func TestMain(m *testing.M) {
	fakeupstream.RunIfChild() // 第1引数が "fake-upstream" なら、偽 upstream として動いて終了する
	os.Exit(m.Run())
}
```

hub に渡すコマンドは、`fakeupstream.Executable(t)` と `fakeupstream.ChildArgs("127.0.0.1", port)` で作る。引数は、`fake-upstream` の後ろが本物と同じ形（`http --listen-host 127.0.0.1 --port <port>`）になる。hub を通さずにプロセスだけを使うテストには、`fakeupstream.StartProcess(t, opts)` がある（空いている port で起動し、ready になるまで待ち、テストの終わりに止める）。

| 項目 | 内容 |
|---|---|
| `--listen-host`（必須） | loopback の IP アドレスだけを受け付ける。省略、`0.0.0.0`、ホスト名は終了コード 2 |
| `--port` | 既定は 8082（本物と同じ）。0 なら空いている port を使い、stderr の `listening on <host>:<port>` の行に出す。この行は偽 upstream だけの仕組みなので、hub の実装をこれに合わせない（本物の起動ログは別の形） |
| そのほかのフラグ | 終了コード 2（hub が絞り込みのフラグを付けていないことを確かめるため。README §5.2） |
| `FAKE_UPSTREAM_EXPECT_AUTHORIZATION` | `Options.ExpectedAuthorization` に当たる値。フラグではなく環境変数で渡す（README §7） |
| `FAKE_UPSTREAM_MAX_LIFETIME` | この時間が過ぎると終了コード 3 で終わる（既定は `10m`、`0` で無効）。失敗したテストが残したプロセスが残り続けないようにするため |
| SIGTERM、SIGINT | graceful に止まり、終了コード 0（本物と同じ） |
| ログ | stderr だけ。リクエストごとにメソッドとパスを1行。ヘッダの値は出さない |

`fakeupstream.WaitReady(ctx, baseURL)` は、`GET /.well-known/oauth-protected-resource` が 200 になるまで待つ（hub の ready 判定と同じ方法）。

### 2.3 まねている挙動と、本物との突き合わせ

偽 upstream の応答は、digest 指定の github-mcp-server v2.3.0 の image（Docker Desktop、`-p 127.0.0.1::8082`）に同じリクエストを送った結果に合わせてある。テスト（`fakeupstream_test.go`）が、その結果を固定している。

| リクエスト | 応答 |
|---|---|
| `GET /.well-known/oauth-protected-resource`（後ろに `/` とパスが付いてもよい）、認証なし | 200、JSON。ready 判定に使う |
| 同じパスへの `GET`、`OPTIONS` 以外（`POST`、`PUT`、`DELETE`、`HEAD`）。認証の有無によらない | 405 `Method not allowed`（`Allow` ヘッダは付かない） |
| `OPTIONS`、認証なし | 200、本文なし |
| `Authorization` なし（メソッドとパスを問わない。`GET /health` も） | 401 `Unauthorized`、`WWW-Authenticate: Bearer resource_metadata="..."` |
| `Authorization` の値が GitHub の token の形式でない | 400 `bad request: Authorization header is badly formatted` |
| 認証ありの `GET`、`DELETE`、`PUT` | 405 `Method Not Allowed`、`Allow: POST` |
| `POST` のリクエスト（`id` あり） | 200、`Content-Type: text/event-stream`。`event: message` と `data: {...}` が流れて閉じる |
| `POST` の通知 | 202、本文なし |
| `POST` の batch | 200。1つの SSE に応答が複数流れる |
| `Accept` に `application/json` と `text/event-stream` の両方がない。**`Accept` ヘッダがない場合も含む**（`*/*` は可。順番と `q` は問わない） | 400 `Accept must contain both 'application/json' and 'text/event-stream'` |
| `Content-Type` が `application/json` でない | 415 |
| loopback に届いたリクエストの `Host` が loopback の名前でない（例: `example.com`）。`localhost:<port>`、`127.0.0.1:<別の port>` は可 | 403 `Forbidden: invalid Host header ...` |
| 本文が 5 MiB を超える | 413（文言は本物と違う。§2.4） |
| `/mcp` 以外のパスへの `POST` | 同じ MCP の endpoint として受ける |
| `Mcp-Session-Id` | 発行しない。受け取っても無視する。`initialize` なしの `tools/list`、`tools/call` も通る |
| `MCP-Protocol-Version: 2026-07-28` を付けて、`Mcp-Method` ヘッダを付けない（調査メモ §3.5）。知らない版（`1999-01-01`）を付けた場合も同じ | 400（最初の突き合わせで、ステータスだけを見た）。`2025-11-25` は 200 |

hub と relay が踏みやすいのは次の2つ。

- **`Accept`:** Go の `net/http` は、既定では `Accept` を送らない。upstream へのリクエストに `Accept: application/json, text/event-stream` を必ず付ける。
- **`Host`:** hub は unix socket でリクエストを受ける。その `Host` をそのまま upstream に流すと、`exec` 方式（upstream が loopback で受ける）では 403 になる。`Host` を `127.0.0.1:<port>` にする。Docker の port 公開ごしでは、本物は `Host` を見なかった（コンテナにとって loopback からのリクエストではないため）。

**`Authorization` の形式の規則（実測から作った近似）:** 先頭の `Bearer `（大文字小文字を問わない）を外し、残りが `ghp_`、`github_pat_`、`gho_`、`ghu_`、`ghs_` のどれかで始まるか、16進40桁（小文字）なら通す。`Bearer ` なしの token も通る。`ghr_`、大文字の `GHP_`、`token ghp_...`、`Basic ...`、`Bearer dummy-token` は 400。確かめた 21 個の値は `TestAuthorizationFormat` にある（レビューでは、ほかの 8 個の値でも本物と同じ結果になった）。本物のソースから取った規則ではないので、ここにない値の扱いは分からない。token が有効かどうかは、偽 upstream は見ない。

MCP の部分は、本物と同じ MCP Go SDK v1.8.0 の `StreamableHTTPHandler`（`Stateless: true`）を使っている。上の表にないプロトコルの細部は、実測ではなく SDK の挙動に従う。

**突き合わせの記録（すべて 2026-11-27）**

| いつ | 送ったもの | 外向きの通信 | 結果 |
|---|---|---|---|
| 最初の実装のとき | 23 種類のリクエストと、26 種類のヘッダの組み合わせ。token は `ghp_dummy` など | **止めていない** | ステータス、エラーの本文、主なヘッダが一致。**ただし下の注意を参照** |
| PR #4 の最初のレビュー | 91 個のリクエスト。token は主に `github_pat_dummyA1`。形式を見る 20 個には、`ghp_dummy` と16進40桁の値が入っている | **ネットワークは切っていない。** proxy と名前の上書きで、GitHub への接続を失敗させた（`-e HTTPS_PROXY=http://127.0.0.1:9 -e HTTP_PROXY=http://127.0.0.1:9 --add-host api.github.com:127.0.0.1 --add-host github.com:127.0.0.1`。`-p` は付けたまま）。再レビューが同じフラグを別のコンテナで確かめると、default route は残り、外向きのパケットは出る状態だった。レビューのコメントによれば、scope の取得は毎回失敗している（そのログは残っていない） | 86 個が一致。違ったのは、well-known への `GET` 以外（3 個）、413 の文言（1 個）、Docker の port 公開ごしの `Host: example.com`（1 個。loopback で測り直すと一致） |
| レビューへの対応 | 26 個のリクエスト（well-known への各メソッド、`Accept` なし、`Host`、5 MiB の前後の本文）。token は `github_pat_dummyA1` だけ | **止まっていたとは言えない。** 名前解決を切って起動したが、それで外へ出られなくなることは確かめていない（下の 2）。GitHub に届かせなかった根拠は、token の形（scope を取りに行かない形）と、tool を呼んでいないこと | well-known への `GET` 以外と、本文の上限を本物に合わせた。合わせた後は、ステータスが一致する |
| PR #4 の再レビュー | 70 個のリクエスト。token は `github_pat_dummyA1` だけ。tool は呼ばない | **止めた。** `--network none` で起動し、止まっていることを確かめてから送った（下の 2 の方法） | テストが固定している行（well-known への各メソッド、`Accept`、`Host`、本文の上限）は、すべて一致。違いは、判定の順番の2つ（§2.4）と、既知のもの（413 の文言、`100 Continue`、CORS のヘッダ）。本物のログに、外へ出ようとした跡はない |

**注意: 最初の突き合わせでは、ダミーの token が GitHub に届いていた可能性がある。** 当時は「tool を呼んでいないので、GitHub API には届いていない」と書いたが、これは誤りだった。本物は、classic PAT の形の token（`ghp_` で始まる値と、16進40桁の値）を受け取ると、認証を通ったリクエストのたびに、scope を調べるために `HEAD https://api.github.com/` を送ろうとする（最初のレビューでの実測。proxy と名前の上書きで GitHub への接続を失敗させたコンテナのログに、`initialize`、`ping`、通知、`tools/list`、405 になる `GET` のどれでも `failed to fetch PAT scopes` が出た）。最初の突き合わせは、その形のダミーの値を、外向きを止めずに送っている。当時のコンテナのログは残っていないので、実際に届いたかどうかは確かめられない。届いていたとしても、送られたのは無効なダミーの値だけ。

**本物の image に送って確かめ直すときの決まり**

1. token は `github_pat_` で始まるダミーの値にする（§3）。この形なら、本物は scope を取りに行かない。
2. そのうえで、コンテナの外向きの通信を止める。**本物を `--network none` で起動し、同じ network namespace に入れた別のコンテナ（sidecar）から送る。** PR #4 の再レビューが、この方法で止まることを確かめ、70 個のリクエストを送っている。この文書を書いたセッションでは、`--network none` の `golang:1.26.11` のコンテナで、下の3つの確かめが書いたとおりの結果になることだけを確かめた（本物の image は起動していない）。

   ```sh
   docker run -d --pull never --name <name> --network none <digest 指定の image> http
   docker run --rm --pull never --network container:<name> golang:1.26.11 \
     sh -c 'curl ... http://127.0.0.1:8082/mcp'
   ```

   - **先に確かめる。確かめが済むまで、本物には何も送らない。** 同じ形の sidecar の中で、次の3つを見る。
     - `/proc/net/route` に経路が1つもない（見出しの行だけ）。
     - `/proc/net/if_inet6` にあるのは `lo` だけ。
     - `curl --max-time 4 http://192.0.2.1/`（TEST-NET-1。実在の相手には届かないアドレス）が、すぐに exit 7 で失敗する。timeout（exit 28）なら、パケットが外へ出ているので、止まっていない。
     - Docker Desktop では `tunl0` や `gre0` などの interface の名前も見えるが、アドレスも経路も付いていない。
   - 制約: `-p`（port の公開）は使えず、リクエストはすべて loopback で届く。そのため `Host` の検査が常に効く。大きい本文は、sidecar の中で作る。sidecar の image は、合意済みの `golang:1.26.11`（`curl` が入っている）。`--pull never` を付けて、ほかの image を取りに行かせない。
   - loopback 以外から届く場合（Docker の port 公開ごしに当たる場合）を測るときは、`docker network create --internal <net>` で作った network に、本物と `curl` 用のコンテナをつなぐ。再レビューでは、default route がなく、TEST-NET-1 宛ては exit 7、`example.com` の名前解決も失敗することを確かめている（このとき `Host: example.com` は 200）。この network でも `-p` は効かない。作った network とコンテナは、終わったら消す。
   - **次の2つは、止め方として使わない。** どちらも GitHub への接続を失敗させるだけで、ネットワークは切れていない（default route が残り、IP アドレスを直接指す通信は外へ出る）。
     - proxy と名前の上書き（最初のレビューの方法。`HTTPS_PROXY` を閉じた port に向け、`--add-host` で `api.github.com` を `127.0.0.1` に向ける）。
     - 名前解決を切る（レビューへの対応のときの方法。`--dns 127.0.0.1` と `--add-host`）。このときは、scope を取りに行かない形の token しか送っていないので、コンテナのログに外へ出ようとした跡がなかったことは、止まっていたことの証拠にならない。
3. `ghp_` で始まる値や16進40桁の値を本物に送るのは、形式の規則を測り直すときだけにする。必ず 2 の方法で止め、止まっていることを確かめてから送る。`--network none` の本物にこの形の値を送ったことは、まだない（再レビューも送っていない）。
4. tool は呼ばない（`tools/call` は GitHub API を呼ぶ）。
5. 一時ファイルは、作業用のフォルダの下に置く（`mktemp` でシステムの一時フォルダに作らない）。

### 2.4 本物と違うところ

- tool は `echo_headers` の1つだけ（§2.5）。`X-MCP-Tools` などの絞り込みのヘッダは解釈しない（届いたことは `echo_headers` で確かめられる）。
- CORS のヘッダ（`Access-Control-*`）は付けない。
- GitHub には一切つながない。本物は、classic PAT の形の token で scope を取りに行く（§2.3 の注意）。
- 413 の文言が違う。本物は `request body too large`、偽 upstream は SDK の `request body exceeds 5242880 bytes`。上限そのものは同じで、本物も偽 upstream も、5,242,880 バイト（5 MiB）ちょうどの本文は 200、5,242,881 バイトは 413（PR #4 の再レビューでの実測。SDK の既定は 4 MiB）。また、本物は本文を受け取る前に断る（`100 Continue` を返さない）が、偽 upstream は `100 Continue` の後に 413 を返す。
- **判定の順番が、2か所で違う**（PR #4 の再レビューでの実測）。どちらも、条件が2つ重なったときにどちらの応答が先に出るかの違いで、hub が正しいリクエストを送る限り踏まない。本物のほかの組み合わせの順番は測っていないので、偽 upstream は直していない。
  - loopback で受けた、`Host: example.com` 付きの、認証ありの `GET`: 本物は 403（`Host` の検査が先）、偽 upstream は 405（メソッドの検査が先）。
  - 上限を超える本文で、`Authorization` なし: 本物は 413（本文の大きさの検査が先）、偽 upstream は 401（認証の検査が先）。
- 成功時の本文の中身（server の情報、tool の一覧、well-known の JSON の項目）は、当然違う。
- 起動時の引数は本物より厳しい（§2.2）。

### 2.5 `echo_headers` の結果

引数はない。結果は `structuredContent` と、同じ JSON を入れた text の content の両方で返る。Go では `fakeupstream.EchoResult` に decode できる。

```json
{
  "method": "POST",
  "host": "127.0.0.1:49152",
  "path": "/mcp",
  "headers": { "X-Mcp-Tools": ["issue_read,list_issues"], "Content-Type": ["application/json"] },
  "authorization": { "present": true, "matches_expected": true }
}
```

- `headers` の名前は、Go の `net/http` の正規形（`X-MCP-Tools` は `X-Mcp-Tools`）。`Authorization` と `Proxy-Authorization` は入れない。
- `authorization.matches_expected` は、受け取った値が `ExpectedAuthorization`（ヘッダの値の全体。例: `Bearer github_pat_dummy`）と等しいときに true。期待値を設定していなければ、常に false。
- リクエストごとに MCP server を組み立てるので、並列のクライアントのヘッダは混ざらない（30 並列のテストがある）。

## 3. ダミーの値の決まり

代役に入れる値と、テストで upstream に送る値の決まり。

1. **本物の secret を入れない。** fixture、`OP_MOCK_VALUE__*`、`ExpectedAuthorization` に入れるのは偽の値だけ。E2E 用 PAT は 1Password だけに置き、E2E は本物の `op` で読む（README §10 の D19）。
2. **ダミーの token は、`github_pat_dummy` で始まる短い文字列にする**（例: `github_pat_dummy`、`github_pat_dummyA1`）。
   - GitHub の token の形式でない値（`dummy-token` など）は、本物の upstream が 400 で拒否する。偽 upstream も同じ検査をする。
   - `ghp_` で始まる値と16進40桁の値は使わない。本物は、この形の token で GitHub に scope を取りに行く（§2.3 の注意）。`github_pat_`、`gho_`、`ghs_` で始まる値では取りに行かない（レビューでの実測。`ghu_` は確かめていない）。偽 upstream だけを相手にする限りどの形でも害はないが、同じ値を本物に送っても安全なように、最初から `github_pat_` に揃える。
   - 本物の token の長さにしない（secret の検出に掛からないように、短くしておく）。
3. **例外は `TestAuthorizationFormat` だけ。** 形式の規則そのものを固定するテストなので、`ghp_...`、`gho_...`、16進40桁（連番の `0123456789abcdef...`。古い形式は 40 桁でないと通らないので、短くできない）などの値を含む。この表の値は、偽 upstream にだけ送る。本物に送るときは §2.3 の決まりに従う。
4. 値は、ログ、エラーメッセージ、呼び出しの記録に出さない（ダミーでも、本物と同じ扱いにしておく）。

## 4. 設計判断と理由

README §10 には、ここへの参照だけを置いている。

| # | 判断 | 理由 |
|---|---|---|
| T1 | op のモックは bash のスクリプトにする（Go で書いてテスト用バイナリを起動し直す形にしない） | `op` という名前で PATH に置く必要があり、hub のような別プロセスからも呼ばれる。スクリプトなら、hook を入れる相手を選ばず、Go のない Mac でもそのまま動く。`#!/bin/bash` にして、Mac では標準の bash 3.2 で動くことをテストで確かめている |
| T2 | スクリプトは `internal/testutil/opmock/testdata/bin/op` に置き、テストは cwd から上にたどって見つける。埋め込んで一時フォルダに書き出す形にはしない | helper の package の下に置けば、ほかの package のテストからも同じ方法で使える。実行ファイルを書き出してすぐ実行すると、並行する fork と競合して ETXTBSY で失敗することがある。リポジトリの中のファイルをそのまま使えば起きない。テスト用バイナリはパッケージのフォルダを cwd にして実行する取り決め（README §14.1）なので、たどれば必ず見つかる |
| T3 | 対応するのは `op read` と `op --version` だけ。`op inject` と `op run` は終了コード 64 で失敗させる | README §14.3 は「hub が実際に使うものだけ」としていて、`read` と `inject` のどちらを使うかは M1 で決める（README §5.3）。使わないコマンドの挙動を想定で作ると、照合する項目だけが増える。M1 で `inject` を選んだら、そこで足す |
| T4 | モックの使い方の誤りは、終了コード 64 と `op mock:` の接頭辞で、`op` の失敗（終了コード 1）と区別する | テストの設定の誤りを、hub の「secret を解決できなかった」と取り違えないため |
| T5 | 遅延は、標準入出力を切り離した `sleep` を背景で動かして待つ。SIGTERM と SIGINT では `sleep` を止めてから、同じシグナルで自分を終わらせる | hub が承認待ちをあきらめて `op` を kill する場面を試せるようにするため。`exec.CommandContext` は SIGKILL を送るので、スクリプトは後始末ができない。`sleep` が呼び出し元の pipe を持ったままだと、`Wait` が `sleep` の終わりまで戻らない。SIGKILL の場合、`sleep` は残り時間だけ生き残る（害はない） |
| T6 | 呼び出しの記録は、遅延の前に、1回の追記で書く。引数だけを書き、値は書かない。引数の中のタブ、改行、`%` は `%` 記法で書く | 「待っている間に呼ばれたこと」を外から確かめられる。並列に呼ばれても行が壊れない。引数にタブや改行があっても、1行が1回の呼び出し、タブが引数の区切り、という形が崩れない。`\` で逃がす形にしなかったのは、`${var//pattern/replacement}` の中の `\` と `&` の扱いが bash 3.2 と 5.2 で違うため |
| T7 | 偽 upstream は MCP Go SDK v1.8.0 を使う | github-mcp-server v2.3.0 と同じ SDK、同じ版、同じ stateless の設定なので、SSE、202、プロトコルバージョンの扱いが本物と揃う。依存はテスト用バイナリにだけ入る（`go list -deps ./cmd/...` に外部の module が出ないことを確かめた。`.golangci.yml` の depguard でも守っている） |
| T8 | 別プロセスの偽 upstream は、テスト用バイナリ自身を `TestMain` の hook で起動し直す。役の切り替えは、環境変数ではなく第1引数（`fake-upstream`）で行う | テストの実行中に `go build` できないため（README §14.1）。hub が upstream にどの環境変数を渡すかは M1 で決まるので、引数で切り替えるほうが確実。hook を呼び忘れると、子プロセスがテストをもう一度走らせて自分の子を起動してしまうので、`Executable` は hook が呼ばれていなければテストを失敗させる |
| T9 | 偽 upstream の起動時の引数は、本物より厳しくする（`--listen-host` は必須で loopback だけ、ほかのフラグは拒否） | hub の誤り（全インターフェイスに bind させる、絞り込みのフラグを付ける）を、テストで見つけるため。loopback 以外に bind すると、Mac ではファイアウォールの確認が出ることもある |
| T10 | `Authorization` の形式の検査をまねる | 本物は GitHub の token の形式でない値を 400 にする。まねておかないと、偽 upstream では通るのに本物では通らないダミーの値が、テストに入り込む |
| T11 | 期待する `Authorization` は、環境変数で渡す。`echo_headers` は値を返さない | ダミーの値でも、secret をコマンドライン引数やテストのログに出さない形に揃える（README §7） |
| T12 | 別プロセスの偽 upstream は、既定で 10 分後に自分で終わる | テストが失敗して後始末が走らなかったときに、listen したままのプロセスを開発機に残さないため |
| T13 | SDK の `Host` ヘッダの検査は、既定のまま有効にする | 本物も同じ検査をする（PR #4 のレビューで、コンテナの network namespace の中から loopback に送って実測した。`Host: example.com` は 403、`localhost:8082` と `127.0.0.1:1` は 200）。`exec` 方式では、hub が `Host` を loopback の名前にする必要がある。偽 upstream で同じ検査をしておけば、hub が付け忘れたときにテストで分かる |
| T14 | ダミーの token は `github_pat_dummy` で始める（§3） | classic PAT の形（`ghp_`、16進40桁）の値は、本物に送ると GitHub への通信を引き起こす。最初から安全な形に揃えておけば、同じ値を本物との突き合わせにも使える |
| T15 | helper に、`op` の解決先を実行せずに調べる関数（`Resolve`、`RequireFirstInPath`）を置く | 本物の `op` に届く誤りは Mac でしか起きず、起きると承認ダイアログが開く。「実行の前に解決先を確かめる」という決まり（README §14.1）を、テストで1行で書けるようにする |
| T16 | 偽 upstream の本文の上限は 5 MiB にする（SDK の既定の 4 MiB にしない） | 本物の上限に合わせる。4〜5 MiB の本文が、偽 upstream でだけ 413 になるのを避ける |

## 5. M1 以降で足すもの

- `op inject` を使うと決めた場合の、モックの対応（T3）。
- `kind = "docker"` 用の偽の `docker` コマンド。
- SSE を小出しに流す tool（hub が応答をバッファしないことのテスト用）。いまの `echo_headers` は、1つの event を返して閉じるだけ。
- hub 自身もテスト用バイナリの起動し直しで動かす場合は、`TestMain` の中で `fakeupstream.RunIfChild()` と hub 用の hook を呼ぶ順番を決める。
- `exec` 方式で hub が port を選んで upstream に渡す場合、選んでから upstream が bind するまでの間に、ほかのプロセスに port を取られることがある。偽 upstream の `--port 0` は使えない（本物にない仕組み）。
