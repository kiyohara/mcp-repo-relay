# テスト用の代役（op のモックと偽 upstream）

M1（hub）と M2（relay）の自動テストで使う代役の使い方と、設計判断の記録。仕様の出どころは README §14.1（テストの書き方の制約）、§14.3（op のモック）と、調査メモ [m0-github-mcp-server.md](investigation/m0-github-mcp-server.md) の §3。

| 代役 | 置き場所 | 形 |
|---|---|---|
| op のモック | `internal/testutil/opmock/testdata/bin/op` と、Go の helper `internal/testutil/opmock` | bash のスクリプト（macOS 標準の bash 3.2 で動く） |
| 偽 upstream | `internal/testutil/fakeupstream` | Go の package。テストのプロセスの中でも、別プロセスでも動く |

どちらも Go のないホストの Mac で動く。テストの実行中に `go` を呼ばない。`scripts/dev.sh go test ./internal/testutil/...` と `scripts/test-darwin.sh ./internal/testutil/...` の両方で通る。

`kind = "docker"` 用の偽の `docker` コマンドは、ここにはない（M1 で作る）。

## 1. op のモック

### 1.1 使い方

テストごとに `opmock.New(t)` で設定を作り、テスト対象のプロセスに環境変数を渡す。PATH の先頭にモックのフォルダが入るので、テスト対象は本番と同じ `op` provider のコードで、名前 `op` を解決する。

```go
m := opmock.New(t)                               // fixture と呼び出しの記録を t.TempDir() に作る
m.SetSecret("op://Vault/Item/token", "ghp_dummy") // 参照と値を登録する
m.SetDelay(300 * time.Millisecond)               // 承認待ちの遅延（任意）
m.SetFail(opmock.FailDenied)                     // 失敗の再現（任意）

cmd := exec.Command(hubBinary, args...)
cmd.Env = m.Env(os.Environ())                    // PATH の先頭にモック、OP_MOCK_* を設定
...
if n := len(m.ReadCalls()); n != 1 { ... }       // op read が何回呼ばれたか
```

- `SetDelay` と `SetFail` は、その後に作った `Env` に効く。`SetSecret` はすぐに効く（スクリプトが呼び出しのたびに fixture を読むため）。
- `op` provider をテストのプロセスの中で動かす場合は、`m.Setenv(t)` を使う（`t.Setenv` と同じく、並列のテストでは使えない）。
- モックを直接実行するときは `m.Path()`（絶対パス）を使う。`exec.Command("op")` は、テストのプロセスの PATH で名前を解決するので、開発機では本物の `op` に届きうる。
- **PATH の順番に注意する。** モックが効くのは、テスト対象が実際に使う PATH の先頭にモックのフォルダがあるときだけ。relay と hub は `/opt/homebrew/bin` と `/usr/local/bin` を PATH に補う（README §5.1）が、これを先頭に足す実装にすると、Mac では本物の `op`（Homebrew が入れたもの）がモックより先に見つかり、`scripts/test-darwin.sh` で本物の承認ダイアログが出る。コンテナと CI には本物の `op` がないので、そこでは気づけない。補うフォルダは PATH の後ろに足すか、テストで「解決された `op` のパスがモックである」ことを確かめてから実行する。
- `opmock.New` は、cwd から上にたどってリポジトリの中のスクリプトを探す。cwd を変える前に呼ぶ。
- fixture と `OP_MOCK_VALUE__*` に入れるのは、テスト用の偽の値だけ。E2E 用 PAT などの本物の secret は入れない（README §10 の D19。E2E は本物の `op` で読む）。偽の値は、GitHub の token の形式に見える短い文字列にする（例: `ghp_dummy`）。本物の upstream は、形式が違う値を 400 で拒否する（§2.3）。

### 1.2 対応するコマンドと環境変数

| コマンド | 内容 |
|---|---|
| `op read [-n\|--no-newline] <op://VAULT/ITEM/FIELD>` | 値を stdout に出す |
| `op --version` | 版の番号だけを出す |
| それ以外（`op inject`、`op run` を含む） | 終了コード 64 で失敗する（未対応） |

| 環境変数 | 内容 |
|---|---|
| `OP_MOCK_FIXTURES=<file>` | `op://VAULT/ITEM/FIELD=value` の行を並べたファイル。`<参照>=` で始まる最初の行を使い、行の残りが値になる。ほかの行（コメントや空行）は無視する。値に改行は入れられない |
| `OP_MOCK_VALUE__VAULT__ITEM__FIELD=<value>` | 参照1つ分の値。名前は、参照から `op://` を除き、`/` を `__` に、それ以外の `[A-Za-z0-9_]` でない文字を `_` に置き換えたもの。fixture より優先する |
| `OP_MOCK_DELAY=<秒>` | `op read` が答える前に待つ（小数も可）。承認ダイアログの代わり |
| `OP_MOCK_FAIL=denied\|timeout\|not_found\|locked` | `op read` を、本物に近いメッセージで失敗させる（遅延の後） |
| `OP_MOCK_CALL_LOG=<file>` | 呼び出しごとに1行（`op` と引数をタブで区切ったもの）を追記する。遅延の前に書く。解決した値は書かない |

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
up := fakeupstream.Start(t, fakeupstream.Options{ExpectedAuthorization: "Bearer ghp_dummy"})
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
| `--port` | 既定は 8082（本物と同じ）。0 なら空いている port を使い、stderr の `listening on <host>:<port>` の行に出す |
| そのほかのフラグ | 終了コード 2（hub が絞り込みのフラグを付けていないことを確かめるため。README §5.2） |
| `FAKE_UPSTREAM_EXPECT_AUTHORIZATION` | `Options.ExpectedAuthorization` に当たる値。フラグではなく環境変数で渡す（README §7） |
| `FAKE_UPSTREAM_MAX_LIFETIME` | この時間が過ぎると終了コード 3 で終わる（既定は `10m`、`0` で無効）。失敗したテストが残したプロセスが残り続けないようにするため |
| SIGTERM、SIGINT | graceful に止まり、終了コード 0（本物と同じ） |
| ログ | stderr だけ。リクエストごとにメソッドとパスを1行。ヘッダの値は出さない |

`fakeupstream.WaitReady(ctx, baseURL)` は、`GET /.well-known/oauth-protected-resource` が 200 になるまで待つ（hub の ready 判定と同じ方法）。

### 2.3 まねている挙動

2026-11-27 に、digest 指定の github-mcp-server v2.3.0 の image（Docker Desktop、`-p 127.0.0.1::8082`）と偽 upstream に同じリクエストを送り、ステータス、主なヘッダ、本文が一致することを確かめた（tool は呼んでいないので、GitHub API には届いていない）。テスト（`fakeupstream_test.go`）は、この結果を固定している。

| リクエスト | 応答 |
|---|---|
| `GET /.well-known/oauth-protected-resource`（後ろにパスが付いてもよい）、認証なし | 200、JSON。ready 判定に使う |
| `OPTIONS`、認証なし | 200、本文なし |
| `Authorization` なし（メソッドとパスを問わない。`GET /health` も） | 401 `Unauthorized`、`WWW-Authenticate: Bearer resource_metadata="..."` |
| `Authorization` の値が GitHub の token の形式でない | 400 `bad request: Authorization header is badly formatted` |
| 認証ありの `GET`、`DELETE`、`PUT` | 405、`Allow: POST` |
| `POST` のリクエスト（`id` あり） | 200、`Content-Type: text/event-stream`。`event: message` と `data: {...}` が流れて閉じる |
| `POST` の通知 | 202、本文なし |
| `POST` の batch | 200。1つの SSE に応答が複数流れる |
| `Accept` に `application/json` と `text/event-stream` の両方がない（`*/*` は可） | 400 `Accept must contain both 'application/json' and 'text/event-stream'` |
| `Content-Type` が `application/json` でない | 415 |
| `/mcp` 以外のパスへの `POST` | 同じ MCP の endpoint として受ける |
| `Mcp-Session-Id` | 発行しない。受け取っても無視する。`initialize` なしの `tools/list`、`tools/call` も通る |

**`Authorization` の形式の規則（実測から作った近似）:** 先頭の `Bearer `（大文字小文字を問わない）を外し、残りが `ghp_`、`github_pat_`、`gho_`、`ghu_`、`ghs_` のどれかで始まるか、16進40桁なら通す。`Bearer ` なしの token も通る。`ghr_`、大文字の `GHP_`、`token ghp_...`、`Basic ...`、`Bearer dummy-token` は 400。確かめた 21 個の値は `TestAuthorizationFormat` にある。本物のソースから取った規則ではないので、ここにない値の扱いは分からない。token が有効かどうかは、本物も偽物も見ない。

MCP の部分は、本物と同じ MCP Go SDK v1.8.0 の `StreamableHTTPHandler`（`Stateless: true`）を使っている。上の表にないプロトコルの細部は、実測ではなく SDK の挙動に従う。

### 2.4 本物と違うところ

- tool は `echo_headers` の1つだけ（§2.5）。`X-MCP-Tools` などの絞り込みのヘッダは解釈しない（届いたことは `echo_headers` で確かめられる）。
- CORS のヘッダ（`Access-Control-*`）は付けない。
- **`Host` ヘッダの検査（未実測）:** SDK は既定で、loopback に届いたリクエストの `Host` が localhost でないと 403 を返す。偽 upstream はこの既定のままにしてある。本物を Docker の port 公開ごしに叩いたときは `Host: example.com` でも 200 だったが、これはコンテナにとって loopback からのリクエストではないためで、`exec` 方式の本物がどう振る舞うかは確かめていない。hub は、upstream へのリクエストの `Host` を `127.0.0.1:<port>` にしておくのが安全。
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
- `authorization.matches_expected` は、受け取った値が `ExpectedAuthorization`（ヘッダの値の全体。例: `Bearer ghp_dummy`）と等しいときに true。期待値を設定していなければ、常に false。
- リクエストごとに MCP server を組み立てるので、並列のクライアントのヘッダは混ざらない（30 並列のテストがある）。

## 3. 設計判断と理由

README §10 は変更していない（このブランチでは触らない取り決め）。README に移すかどうかは、取りまとめ役が決める。

| # | 判断 | 理由 |
|---|---|---|
| T1 | op のモックは bash のスクリプトにする（Go で書いてテスト用バイナリを起動し直す形にしない） | `op` という名前で PATH に置く必要があり、hub のような別プロセスからも呼ばれる。スクリプトなら、hook を入れる相手を選ばず、Go のない Mac でもそのまま動く。`#!/bin/bash` にして、Mac では標準の bash 3.2 で動くことをテストで確かめている |
| T2 | スクリプトは `internal/testutil/opmock/testdata/bin/op` に置き、テストは cwd から上にたどって見つける。埋め込んで一時フォルダに書き出す形にはしない | README §14.3 の `testdata/bin/op` を、helper の package の下に置いた形。実行ファイルを書き出してすぐ実行すると、並行する fork と競合して ETXTBSY で失敗することがある。リポジトリの中のファイルをそのまま使えば起きない。テスト用バイナリはパッケージのフォルダを cwd にして実行する取り決め（README §14.1）なので、たどれば必ず見つかる |
| T3 | 対応するのは `op read` と `op --version` だけ。`op inject` と `op run` は終了コード 64 で失敗させる | README §14.3 は「hub が実際に使うものだけ」としていて、`read` と `inject` のどちらを使うかは M1 で決める（README §5.3）。使わないコマンドの挙動を想定で作ると、照合する項目だけが増える。M1 で `inject` を選んだら、そこで足す |
| T4 | モックの使い方の誤りは、終了コード 64 と `op mock:` の接頭辞で、`op` の失敗（終了コード 1）と区別する | テストの設定の誤りを、hub の「secret を解決できなかった」と取り違えないため |
| T5 | 遅延は、標準入出力を切り離した `sleep` を背景で動かして待つ。SIGTERM と SIGINT では `sleep` を止めてから、同じシグナルで自分を終わらせる | hub が承認待ちをあきらめて `op` を kill する場面を試せるようにするため。`exec.CommandContext` は SIGKILL を送るので、スクリプトは後始末ができない。`sleep` が呼び出し元の pipe を持ったままだと、`Wait` が `sleep` の終わりまで戻らない。SIGKILL の場合、`sleep` は残り時間だけ生き残る（害はない） |
| T6 | 呼び出しの記録は、遅延の前に、1回の追記で書く。引数だけを書き、値は書かない | 「待っている間に呼ばれたこと」を外から確かめられる。並列に呼ばれても行が壊れない |
| T7 | 偽 upstream は MCP Go SDK v1.8.0 を使う | github-mcp-server v2.3.0 と同じ SDK、同じ版、同じ stateless の設定なので、SSE、202、プロトコルバージョンの扱いが本物と揃う。依存はテスト用バイナリにだけ入る（`go list -deps ./cmd/...` に外部の module が出ないことを確かめた） |
| T8 | 別プロセスの偽 upstream は、テスト用バイナリ自身を `TestMain` の hook で起動し直す。役の切り替えは、環境変数ではなく第1引数（`fake-upstream`）で行う | テストの実行中に `go build` できないため（README §14.1）。hub が upstream にどの環境変数を渡すかは M1 で決まるので、引数で切り替えるほうが確実。hook を呼び忘れると、子プロセスがテストをもう一度走らせて自分の子を起動してしまうので、`Executable` は hook が呼ばれていなければテストを失敗させる |
| T9 | 偽 upstream の起動時の引数は、本物より厳しくする（`--listen-host` は必須で loopback だけ、ほかのフラグは拒否） | hub の誤り（全インターフェイスに bind させる、絞り込みのフラグを付ける）を、テストで見つけるため。loopback 以外に bind すると、Mac ではファイアウォールの確認が出ることもある |
| T10 | `Authorization` の形式の検査をまねる | 本物は GitHub の token の形式でない値を 400 にする。まねておかないと、偽 upstream では通るのに本物では通らないダミーの値が、テストに入り込む |
| T11 | 期待する `Authorization` は、環境変数で渡す。`echo_headers` は値を返さない | ダミーの値でも、secret をコマンドライン引数やテストのログに出さない形に揃える（README §7） |
| T12 | 別プロセスの偽 upstream は、既定で 10 分後に自分で終わる | テストが失敗して後始末が走らなかったときに、listen したままのプロセスを開発機に残さないため |
| T13 | SDK の `Host` ヘッダの検査は、既定のままにする | 本物の `exec` 方式での挙動を確かめられなかった（§2.4）。厳しい側に倒しておけば、hub が `Host` を正しく付けていないときにテストで分かる |

## 4. 調査メモとの違い（2026-11-27 の実測）

- **`Accept: application/json` だけを送ると 400 になる。** 調査メモ §3.1 は「`Accept: application/json` だけを送っても SSE で返る」としているが、digest 指定の v2.3.0 の image では `Accept must contain both 'application/json' and 'text/event-stream'` の 400 だった（`Accept` なしも 400、`*/*` は 200）。relay と hub は、`Accept: application/json, text/event-stream` を upstream に届ける必要がある。
- `MCP-Protocol-Version: 2026-07-28` を付けて `Mcp-Method` を付けないと 400（調査メモ §3.5 のとおり。今回はステータスだけを見た）。知らない版（`1999-01-01`）も 400。本物と偽 upstream で同じ結果になる。

## 5. M1 以降で足すもの

- `op inject` を使うと決めた場合の、モックの対応（T3）。
- `kind = "docker"` 用の偽の `docker` コマンド。
- SSE を小出しに流す tool（hub が応答をバッファしないことのテスト用）。いまの `echo_headers` は、1つの event を返して閉じるだけ。
