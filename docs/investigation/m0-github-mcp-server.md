# M0 調査: github-mcp-server の HTTP モード

README §11-1、§11-3、§11-8（GraphQL の影響範囲）の調査結果。調査日は 2026-11-27、場所は Claude Code の cloud セッション。

> **追記（2026-11-27）:** この調査の後、開発を全面的にローカル環境へ移した（README §10 の D12）。本文は調査時点の記録として、そのまま残す。読むときは次の点に注意する。
>
> - 「M4a（cloud の E2E）」「M4b（ローカル）」は当時の区分。いまは1つの M4（README §12）。
> - 「ユーザーの判断が必要」とした点は決定済み。プロトコル 2026-07-28 の扱いは D14、バージョンの固定は D13（digest 指定の Docker image だけを使い、バイナリは入れない）。
> - cloud の GitHub proxy や setup script に関する記述は、経緯の記録。ローカルでは当てはまらない。
>
> **訂正（2026-11-27、PR #4）:** ローカルで digest 指定の image を測り直したところ、本文と違う点と、本文にない点があった。主なものは下の3つ。本文は書き換えず、該当の箇所（§3.1、§3.2）に注記を足した。まとめは README §11-1 と [docs/test-doubles.md](../test-doubles.md) の §2.3。
>
> - §3.1 の「`Accept: application/json` だけを送っても SSE で返る」は誤り。`Accept` に `application/json` と `text/event-stream` の両方がないと 400 になる。
> - loopback で受けたリクエストは、`Host` が loopback の名前でないと 403 になる（`exec` 方式に関係する）。
> - classic PAT の形の token（`ghp_`、16進40桁）では、認証を通ったリクエストのたびに、GitHub へ scope を取りに行く。

- 対象: `github/github-mcp-server` **v2.3.0**（commit `c6b62954c062b3ad779f4e208716e09cb4a723e0`、2026-11-24 リリース）
- 確かめ方: ソースを読み、v2.3.0 をビルドしたバイナリ（`exec`）と公式 Docker image を cloud 上で起動して `curl` で叩いた。GitHub への呼び出しは `kiyohara/mcp-repo-relay-e2e` に対する read だけ。write 系 tool は、GitHub の手前に置いた記録用 proxy で止めて、GitHub には届かせていない（§5）。
- 各項目の「確認」欄は、**実測**（実際に起動して確かめた）、**ソース**（コードを読んだだけ）のどちらかを示す。

## 1. 結論

| 論点 | 結果 | 設計への影響 |
|---|---|---|
| token の渡し方 | **request ごとの `Authorization: Bearer` ヘッダだけ**。HTTP モードは `GITHUB_PERSONAL_ACCESS_TOKEN` を読まない | D6（hub が secret を保持してヘッダで注入）は**そのまま成立**。upstream は secret を持たずに起動できる |
| セッション | **stateless**。`Mcp-Session-Id` を発行しない。受け取っても無視する | §4.4 の「`Mcp-Session-Id` を素通し」は害はないが、hub はこれを数えられない。idle 判定（§11-5）は最終リクエスト時刻で行う |
| tool の絞り込み | `X-MCP-Tools` / `X-MCP-Readonly` は request ごとに効く。起動時の env / フラグは「上限」になり、ヘッダはその範囲内でしか効かない | upstream は**絞り込みの env / フラグなし**で起動し、絞り込みはすべてヘッダ注入で行う（§3.3 の落とし穴を避ける） |
| health check | **専用の endpoint はない**。認証なしで 200 を返すのは `GET /.well-known/oauth-protected-resource` と `OPTIONS` | hub の ready 判定は `GET /.well-known/oauth-protected-resource` が 200 になること |
| サーバーからの通知 | `GET /mcp` は 405。standalone SSE はない。応答は常に `text/event-stream` で、1 リクエストに 1 ストリーム | relay は GET の SSE を張らなくてよい。POST の応答（SSE）を stdout に流すだけで足りる |
| プロトコル 2026-07-28 | `Mcp-Method` / `Mcp-Name` / `Mcp-Param-owner` / `Mcp-Param-repo` ヘッダが必須。本文と一致しないと 400 | **「JSON-RPC を解釈しない素通し」だけでは 2026-07-28 の host に対応できない**（§4）。ユーザーの判断が必要 |
| cloud の GitHub proxy | **`Authorization` を proxy 自身の認証情報に差し替える**。無効な token でも token なしでも同じ結果になる | cloud の E2E では PAT の権限を検証できない。README §11-8 の「自分で設定した token はそのまま通る」は事実と違う（§6）。ユーザーの判断が必要 |
| GraphQL | allowlist 16 tool のうち、REST だけで完結するのは 8 tool。残りは一部または全部が GraphQL | cloud の M4a で検証できる範囲が狭い。特に **`issue_write` での close は GraphQL**（§5） |
| バージョン | **v2.3.0** に固定（§7） | `go install` の module path は `/v2` が必要。README §14.2 の `@latest` は v1.14.0 を入れてしまう |

## 2. 起動方法とフラグ

### 2.1 exec

```bash
github-mcp-server http --listen-host 127.0.0.1 --port <port>
```

- 既定の port は 8082。`--listen-host` を省略すると全インターフェイスに bind するので、**必ず `127.0.0.1` を指定する**（README §7）。（実測）
- token や絞り込みの env は不要。`GITHUB_TOKEN` などを消した環境で起動し、ヘッダだけで動くことを確かめた。（実測）
- 起動から応答可能になるまで約 0.2 秒。（実測）
- SIGTERM で graceful に停止する（`shutting down server` → `server stopped gracefully`、終了コード 0）。（実測）
- ログは stderr に出る。`--log-file` を付けるとファイルに出て、レベルが debug になる。確認した範囲では、ログに token は出ていない。（実測）

HTTP モードで意味を持つ主なフラグ（`cmd/github-mcp-server/main.go`）。すべて `GITHUB_` を付けた env でも指定できる（`--read-only` → `GITHUB_READ_ONLY`、`--gh-host` → `GITHUB_HOST`）。

| フラグ | 既定 | 内容 |
|---|---|---|
| `--port` | 8082 | listen port |
| `--listen-host` | 空（全インターフェイス） | bind するホスト |
| `--gh-host` | 空（github.com） | GHES / ghe.com のホスト |
| `--toolsets` / `--tools` / `--exclude-tools` / `--read-only` | なし | 起動時の絞り込み。ヘッダに対する上限になる（§3.3） |
| `--base-url` / `--base-path` / `--authorization-server` / `--trust-proxy-headers` / `--scope-challenge` | なし | OAuth の metadata 用。relay では使わない |
| `--lockdown-mode` / `--insiders` / `--features` | off | 機能フラグ。relay では使わない |
| `--log-file` / `--enable-command-logging` | なし | `--enable-command-logging` はリクエストと応答を記録するので使わない |

env `GITHUB_MCP_SERVER_MRTR_STATE_KEY` がないと `delete_repository` などが無効になる（起動時に WARN が出る）。allowlist にない tool なので設定しない。

### 2.2 Docker

```bash
docker run --rm -p 127.0.0.1::8082 \
  ghcr.io/github/github-mcp-server@sha256:f8ee4dedc7d5c8cb32854ab91cc92a31c55a8a5510708cf8742e9f9427588ca6 http
```

- image の ENTRYPOINT は `/server/github-mcp-server`、CMD は `stdio`。引数に `http` を渡すと HTTP モードになる。README §5.2 の `args = ["http"]` と `port = 8082` は正しい。（実測）
- コンテナ内では `:8082`（全インターフェイス）で listen させ、host 側を `-p 127.0.0.1::8082` で loopback のランダム port に公開する。割り当てられた port は `docker port <name> 8082/tcp` で得る。（実測）
- image は distroless で、shell も `curl` もない。health check は host 側から行う。
- `docker stop` で即座に graceful 停止する（0.1 秒未満、終了コード 0）。（実測）
- **cloud セッションだけの制約:** cloud の外向き通信は host の `127.0.0.1` で待つ proxy を経由する。bridge network のコンテナからはそこに届かず、tool 呼び出しが `proxyconnect ... connection refused` で失敗する。`--network host` を付け、`HTTPS_PROXY` と CA bundle（`-e SSL_CERT_FILE=/ca.crt -v /root/.ccr/ca-bundle.crt:/ca.crt:ro`）を渡すと GitHub API まで通った。（実測）
  - これは cloud の E2E 用の設定で、本番の既定にはしない。`docker` 方式の E2E では `[inject.env]` と、network / volume を追加で指定する手段（例: `[upstream] docker_args`）が必要になる。M1 で `docker` 方式を作るときに決める。
- `ghcr.io` からの pull は cloud 環境でできている（image は取得済みだった）。

## 3. HTTP の挙動

### 3.1 endpoint

handler は `/` に mount されている。`/mcp` に限らず、下の表にないパスはすべて同じ MCP handler が受ける。（実測 + ソース `pkg/http/handler.go` の `RegisterRoutes`）

| パス | 内容 |
|---|---|
| `/`、`/mcp` など任意のパス | MCP（POST のみ）。認証が必要 |
| `/readonly` | read-only を強制する |
| `/x/{toolset}`、`/x/{toolset}/readonly` | toolset を URL で指定する |
| `/insiders` など | insiders モード |
| `/.well-known/oauth-protected-resource`（と `/mcp` などを後ろに付けたもの） | OAuth の metadata。**認証なしで 200** |

メソッドごとの応答（実測）:

| リクエスト | 応答 |
|---|---|
| `POST`、`Authorization` なし | 401。`WWW-Authenticate: Bearer resource_metadata="..."` |
| `POST`、`Authorization` の形式が不正（`Basic` など） | 400 `bad request: Authorization header is badly formatted` |
| `POST` のリクエスト（`id` あり） | 200、`Content-Type: text/event-stream`。`event: message` / `data: {...}` が流れて閉じる。`Accept: application/json` だけを送っても SSE で返る |
| `POST` の通知（`notifications/initialized` など） | 202、本文なし |
| `POST` の JSON-RPC batch | 200。1 つの SSE に応答が複数流れる |
| `GET` / `DELETE`（認証あり） | 405 |
| `OPTIONS` | 200（認証不要） |
| `GET /_ping`、`/health`、`/healthz` | 401（専用の health endpoint ではない。ソースに `/_ping` を飛ばす処理があるが、OSS 版には route がない） |

リクエスト本文の上限は 5 MiB。

> **訂正（2026-11-27、PR #4。ローカルの Docker Desktop、digest 指定の image での実測）**
>
> - 上の表の「`Accept: application/json` だけを送っても SSE で返る」は誤り。`Accept` が `application/json` だけ、`text/event-stream` だけ、またはヘッダなしのときは、400（`Accept must contain both 'application/json' and 'text/event-stream'`）になる。両方を並べたもの（順番と `q` は問わない）と `*/*` は通る。`initialize`、`tools/list`、通知のどれでも同じ。当時どう測ってこの記述になったかは、分かっていない（`curl` は既定で `Accept: */*` を送る）。
> - `/.well-known/oauth-protected-resource` への `GET`、`OPTIONS` 以外のメソッドは、認証の有無によらず 405（`Method not allowed`）。
> - loopback（`127.0.0.1`、`[::1]`）で受けたリクエストは、`Host` が loopback の名前でないと 403（`Forbidden: invalid Host header`）になる。`Host: example.com` は 403、`localhost:8082` と `127.0.0.1:1` は 200（PR #4 のレビューで、コンテナの network namespace の中から送って測った）。Docker の port 公開ごしのリクエストでは、`Host` は見られない。
> - 本文の上限は、5,242,880 バイト（5 MiB）ちょうどの本文が 200、5,242,881 バイトの本文が 413（`request body too large`）だった（PR #4 の再レビューでの実測）。

### 3.2 token

- `ExtractUserToken` middleware が、リクエストごとに `Authorization` ヘッダから token を取り出す。HTTP モードの起動処理は `personal_access_token` を読まない。（ソース `pkg/http/middleware/token.go`、`cmd/github-mcp-server/main.go` の `httpCmd`）
- `GITHUB_PERSONAL_ACCESS_TOKEN` だけを設定して `Authorization` なしで呼ぶと 401 になる。env の token は使われない。（実測）
- 受け取った token は、そのまま GitHub API への `Authorization: Bearer` になる。記録用 proxy で、upstream が送る値が注入した PAT と一致することを、REST と GraphQL の両方で確かめた（比較結果だけを記録し、値は記録していない）。（実測）
- token の検証は GitHub API を呼ぶときまで行われない。`tools/list` は無効な token でも 200 を返す。classic PAT（`ghp_`）のときだけ、scope を取得して tool を絞り込む。fine-grained PAT では絞り込まない。（ソース + 実測）
- したがって、`127.0.0.1` の port に直接来たリクエストは、token を自分で持っていない限り何もできない。README §7 の「port に直接来たリクエストは認証されない」は成立する。

> **補足（2026-11-27、PR #4 のレビューでの実測）:** 上の「classic PAT のときだけ、scope を取得して tool を絞り込む」の取得は、`tools/list` のときだけではなく、認証を通ったリクエストのたびに試みられた。proxy と名前の上書きで GitHub への接続を失敗させたコンテナ（`HTTPS_PROXY` を閉じた port に向け、`--add-host` で `api.github.com` を `127.0.0.1` に向けた。ネットワークそのものは切っていない）で、`ghp_` で始まる値か16進40桁の値を付けて `initialize`、`ping`、通知、`tools/list`、405 になる `GET` を送ると、どれでも1回ずつ `HEAD https://api.github.com/` を試みた（ログの `failed to fetch PAT scopes`）。`github_pat_`、`gho_`、`ghs_` で始まる値では試みない。取得が成功したときに結果が使い回されるかどうかは確かめていない。このため、本物の image に送るダミーの token は `github_pat_` で始める（[docs/test-doubles.md](../test-doubles.md) の §3）。

### 3.3 tool の絞り込み（ヘッダと env の関係）

ヘッダ（`pkg/http/headers/headers.go`、`pkg/http/middleware/request_config.go`）:

| ヘッダ | 対応する env / フラグ | 内容 |
|---|---|---|
| `X-MCP-Tools` | `GITHUB_TOOLS` / `--tools` | 有効にする tool（カンマ区切り） |
| `X-MCP-Toolsets` | `GITHUB_TOOLSETS` / `--toolsets` | 有効にする toolset |
| `X-MCP-Exclude-Tools` | `GITHUB_EXCLUDE_TOOLS` / `--exclude-tools` | 無効にする tool |
| `X-MCP-Readonly` | `GITHUB_READ_ONLY` / `--read-only` | read-only。`""`、`false`、`0`、`no`、`off`、`n`、`f` 以外はすべて true |
| `X-MCP-Lockdown`、`X-MCP-Insiders`、`X-MCP-Features` | 対応するフラグ | 機能フラグ |

ヘッダだけを使った場合（起動時の絞り込みなし）の実測:

| 送ったヘッダ | `tools/list` の結果 |
|---|---|
| なし | 既定の toolset の 46 tool（`actions_*` と `get_job_logs` は含まれない） |
| `X-MCP-Tools: <README §5.2 の 16 tool>` | **ちょうどその 16 tool**。既定の toolset は外れ、`actions_get` / `actions_list` / `get_job_logs` も有効になる |
| 上 + `X-MCP-Readonly: true` | read の 9 tool（`actions_get`、`actions_list`、`get_job_logs`、`issue_read`、`list_issues`、`list_pull_requests`、`pull_request_read`、`search_issues`、`search_pull_requests`） |
| `X-MCP-Tools: issue_read` + `X-MCP-Toolsets: actions` | 和集合（`issue_read` と actions toolset の 4 tool。`actions_run_trigger` を含む） |
| `X-MCP-Tools: issue_read,issue_write` + `X-MCP-Exclude-Tools: issue_write` | `issue_read` だけ |
| `X-MCP-Tools: issue_read,no_such_tool` | **HTTP 400** `unknown tools specified in WithTools: no_such_tool`。すべてのリクエストが失敗する |

- allowlist 外の tool を `tools/call` すると、JSON-RPC の error `-32602 unknown tool "merge_pull_request"` が返る。一覧に出ないだけでなく、呼び出しも拒否される。（実測）
- README §5.2 の 16 tool の名前は、v2.3.0 ですべて有効である。（実測）
- tool 名が 1 つでも存在しないと全リクエストが 400 になる。fail-loud ではあるが、upstream のバージョンを上げて tool 名が変わると全滅する。バージョンを固定する理由の 1 つ。
- `X-MCP-Toolsets` を併用すると和集合になり、allowlist にない write tool が混ざる。**GitHub プリセットでは `X-MCP-Toolsets` を注入しない。**

起動時の env / フラグを併用した場合（実測）。静的な設定は「上限」になり、ヘッダはその中でしか効かない（`pkg/http/handler.go` の `NewDefaultInventoryFactory`）。

| 起動時の設定 | 送ったヘッダ | 結果 |
|---|---|---|
| `GITHUB_TOOLS=issue_read,list_issues,issue_write` | なし | その 3 tool |
| 同上 | `X-MCP-Tools: <16 tool>` | 3 tool（上限の外は黙って捨てられる。400 にはならない） |
| 同上 | `X-MCP-Tools: actions_list` | **3 tool すべて**（ヘッダが空になり、絞り込みなしと同じ扱いになる） |
| `GITHUB_READ_ONLY=1` | `X-MCP-Tools: <16 tool>` | **6 tool だけ**。`actions_get` / `actions_list` / `get_job_logs` が消える（上限が「既定の toolset の read tool」になるため） |
| `GITHUB_READ_ONLY=1` | 上 + `X-MCP-Readonly: false` | 同じ 6 tool（ヘッダで read-only は解除できない） |
| `GITHUB_TOOLSETS=actions` | `X-MCP-Tools: <16 tool>` | actions の 3 tool だけ |
| `GITHUB_TOOLS=no_such_tool` | - | 起動に失敗する |

静的な設定とヘッダを混ぜると、黙って tool が減ったり増えたりする。**upstream は絞り込みなしで起動し、絞り込みはヘッダ注入だけで行う**のがよい。

### 3.4 複数クライアントの同時接続

- handler は `mcp.NewStreamableHTTPHandler(..., &mcp.StreamableHTTPOptions{Stateless: true})` で、リクエストごとに MCP server を組み立てる。サーバー側にセッションの状態はない。（ソース）
- 応答に `Mcp-Session-Id` ヘッダは付かない。任意の `Mcp-Session-Id` を付けて送っても無視され、200 が返る。`initialize` を送らずにいきなり `tools/list` や `tools/call` を送っても通る。（実測）
- 30 クライアントを並列に走らせ、3 種類のヘッダ（`X-MCP-Tools: issue_read` / 16 tool の allowlist / `X-MCP-Readonly: true`）を混ぜて `tools/list` を送った。30 件すべてが、自分のヘッダに対応する tool 数（1 / 16 / 27）と自分の `id` を受け取った。クライアント間で設定は混ざらない。（実測）
- `tools/call`（`actions_list`）を 10 並列で送り、すべて成功した。（実測）
- プロセス内のキャッシュは、tool の schema（内容は全クライアントで同じ）と、lockdown モード用の repo access cache（lockdown を使わなければ無関係）だけ。（ソース）
- 結論: README §4.4 の前提（1 つの upstream に複数クライアントがつながる）は成立する。状態がリクエスト単位なので、hub が同じ upstream を複数の relay に見せても問題ない。

### 3.5 プロトコルバージョン

`initialize` で要求したバージョンと、応答のバージョン（実測）:

| 要求 | 応答 |
|---|---|
| `2024-11-05`、`2025-03-26`、`2025-06-18`、`2025-11-25` | 要求と同じ |
| `2026-07-28`、`2099-01-01` | `2025-11-25` |

2026-07-28 は `initialize` を使わない方式で、`server/discover` と、リクエストごとの `_meta`（`io.modelcontextprotocol/protocolVersion`）で動く。upstream はこの方式にも対応している（`server/discover` が 200 を返す）。このとき HTTP ヘッダの検証が入る（実測）:

| リクエスト（`MCP-Protocol-Version: 2026-07-28`） | 応答 |
|---|---|
| `tools/list`、`Mcp-Method` なし | 400 `-32020 missing required Mcp-Method header` |
| `tools/call`、`Mcp-Method` と `Mcp-Name` だけ | 400 `-32020 header mismatch: missing Mcp-Param-owner header for parameter "owner"` |
| 上 + `Mcp-Param-owner` と `Mcp-Param-repo` | 200 |
| `MCP-Protocol-Version: 2025-11-25`、`Mcp-*` なし | 200 |

`Mcp-Param-*` が必要な引数は、tool の `inputSchema` の `x-mcp-header` で宣言されている（v2.3.0 では `owner` と `repo`）。

## 4. relay の中継を MCP Go SDK でやるか、自前でやるか（§11-3）

### 4.1 前提の変化

README は「中継は JSON-RPC の中身を解釈せず素通しする」としている。2025-11-25 までのプロトコルなら、これで足りる。relay が HTTP 側でやることは次のとおり。

- stdin の 1 行を、そのまま `POST` の本文にする。
- 応答が 202 なら何もしない。SSE なら `data:` の中身を 1 行ずつ stdout に書く。
- `MCP-Protocol-Version` ヘッダを付ける（`initialize` の応答から拾う。付けなくても upstream は通す）。
- `Mcp-Session-Id` を覚える（github-mcp-server は発行しないが、ほかの upstream のために必要）。
- HTTP のエラー（401 / 400 / 5xx、本文は plain text）を、対応する `id` の JSON-RPC error にして stdout に返す。

2026-07-28 を話す host が相手だと、これでは動かない。stdio の host は JSON の本文しか送らないので、relay か hub が **本文から `Mcp-Method` / `Mcp-Name` / `Mcp-Param-*` ヘッダを作る**必要がある。`Mcp-Param-*` は tool の schema の `x-mcp-header` を知らないと作れないので、`tools/list` の応答を覗いて覚えることになる。「解釈しない」原則は 2026-07-28 では守れない。

各 MCP host（Claude Code / Codex / Cursor）が stdio で 2026-07-28 を使うかどうかは、cloud では確認できない。M4b（ローカル）の確認項目に加える必要がある。

### 4.2 SDK（`modelcontextprotocol/go-sdk` v1.8.0）でできること

github-mcp-server v2.3.0 自身が go-sdk v1.8.0 を使っている。

- `mcp.StdioTransport` と `mcp.StreamableClientTransport` は、どちらも `Connection`（`Read` / `Write` で `jsonrpc.Message` をやり取りする）を返す。2 つの `Connection` の間でメッセージを運べば、形の上では中継になる。`HTTPClient` を差し替えられるので、unix socket への接続もできる。
- ただし `Connection` を直接使う場合、次の処理は SDK がやってくれない。どちらも `mcp.Client` / `mcp.ClientSession` の層にある（ソース `mcp/streamable.go` の `setMCPHeaders`、`mcp/streamable_headers.go` の `setStandardHeaders`）。
  - `MCP-Protocol-Version` ヘッダ: `ClientSession` が `initialize` の結果を transport に知らせて初めて付く。
  - `Mcp-Param-*` ヘッダ: `ClientSession.CallTool` が tool の schema を context に入れたときだけ作られる。
- つまり SDK の transport を使っても、2026-07-28 のヘッダ問題は解決しない。解決するには、relay を「stdio 側は `mcp.Server`、HTTP 側は `mcp.Client`」の完全な proxy にして、tool / prompt / resource を 1 つずつ登録し直すことになる。これは README が非目標にしている gateway に近く、upstream の機能（`_meta`、新しいメソッド、MRTR）を SDK が知っている範囲でしか通せない。
- そのほかの注意点:
  - メッセージを Go の構造体に decode してから encode し直すので、バイト列は保存されない。
  - HTTP エラーの扱いが relay の要求と合わない。plain text の 401 / 400 を受けると connection 全体を失敗させる（`c.fail(err)`）。relay では「該当リクエストに JSON-RPC error を返して、接続は続ける」としたい。
  - 既定で standalone SSE（`GET`）を張りに行く。github-mcp-server は 405 を返すので、`DisableStandaloneSSE: true` が要る。
  - 依存: go-sdk は `go 1.25` 以上を要求し、OAuth 関連などの依存が relay のバイナリに入る。relay はセッションごとに起動するので、小さく保ちたい。

### 4.3 判断材料の整理

| 観点 | 自前（`net/http` + 行単位の読み書き） | SDK の transport を `Connection` として使う | SDK で完全な proxy（Server + Client） |
|---|---|---|---|
| 2025-11-25 までの中継 | 小さく書ける（POST、SSE の読み出し、エラーの変換） | 動くが、エラー処理と standalone SSE を回避する必要がある | 動く |
| 2026-07-28 のヘッダ | 自分で作る（`method`、`params.name`、`x-mcp-header` の引数を読む） | **SDK はやってくれない**。結局自分で作る | SDK がやる |
| 「解釈しない」原則 | 2025-11-25 までは守れる。2026-07-28 は最小限の解釈が必要 | 同左 + decode / encode が入る | 守れない（全面的に解釈する） |
| upstream の新機能への追従 | 本文は素通しなので影響が小さい | 同左 | SDK と relay の両方の対応が必要 |
| 依存とバイナリの大きさ | 標準ライブラリだけ | go-sdk が入る | go-sdk が入る |
| テスト用の偽 upstream | SDK を使う（README §14 のとおり） | 同左 | 同左 |

推奨は **自前**。README の方針どおりで、2026-07-28 のヘッダも SDK の transport では解決しないので、SDK を使う利点がほとんどない。ヘッダを作る処理を書く場合は、go-sdk の `mcp/streamable_headers.go`（`extractName`、`generateParamHeaders`、base64 の encode 規則）が参照実装になる。

2026-07-28 の扱いは次の 3 案がある。v1 の範囲に関わるので、ユーザーの判断を仰ぐ。

1. **v1 は 2025-11-25 までに限る。** relay は `server/discover` を upstream に送らず、「未対応」の JSON-RPC error を自分で返して、host を `initialize` に戻らせる。解釈するのはメソッド名 1 つだけ。host がこの fallback を実装していることが前提になる（go-sdk の client には `server/discover` が失敗したら `initialize` に戻る処理がある。どの error code で戻るかと、各 host の挙動は未確認で、実装時と M4b で確かめる）。
2. **relay（または hub）でヘッダを作る。** `tools/list` の応答から `x-mcp-header` を覚え、`tools/call` のたびにヘッダを作る。2026-07-28 にそのまま対応できるが、「解釈しない」原則を README §10 で明示的に改める必要がある。
3. **M4b で host の挙動を確かめてから決める。** それまでは 1 の形で実装しておく。

## 5. allowlist の各 tool が使う API（README §11-8）

確かめ方: `--gh-host http://127.0.0.1:<port>` で upstream を記録用 proxy に向け、upstream が出すリクエストのメソッドとパスを記録した。proxy は `GET` と GraphQL の query だけを GitHub に転送し、write（`GET` 以外の REST、GraphQL の mutation）は転送せずに 403 を返した。存在しない番号（999999）を使ったので、最初の呼び出しが 404 で終わるメソッドがある。その後に続く呼び出しはソースで補った（表の「ソース」）。

cloud の GitHub proxy は GraphQL に 403 を返す（`GitHub GraphQL is not available from Claude Code sessions`）。表の「cloud」欄は、cloud の E2E で検証できるかどうかを示す。

| tool | メソッド / 条件 | API | 確認 | cloud |
|---|---|---|---|---|
| `list_pull_requests` | - | REST `GET /repos/{o}/{r}/pulls` | 実測 | ○ |
| `search_pull_requests` | - | REST `GET /search/issues` | 実測 | ○ |
| `search_issues` | 結果が 0 件 | REST `GET /search/issues` | 実測 | ○ |
| | 結果が 1 件以上 | REST の後に **GraphQL**（issue field の取得。失敗すると tool 全体が失敗する） | ソース | × |
| `list_issues` | - | **GraphQL** | 実測（403） | × |
| `issue_read` | `get` | REST `GET .../issues/{n}`。その後に GraphQL で補足情報を取るが、失敗しても無視される | 実測 + ソース | ○（補足情報は欠ける） |
| | `get_comments` | REST `GET .../issues/{n}/comments` | 実測 | ○ |
| | `get_sub_issues` | REST `GET .../issues/{n}/sub_issues` | 実測 | ○ |
| | `get_parent` | **GraphQL** | 実測（403） | × |
| | `get_labels` | **GraphQL** | 実測（403） | × |
| `issue_write` | `create`（親 issue の指定なし） | REST `POST .../issues` | 実測 | ○ |
| | `create`（`parent_issue_number` あり） | **GraphQL** | ソース | × |
| | `update`（title / body / labels / assignees など） | REST `PATCH .../issues/{n}` | 実測 | ○ |
| | `update` で `state` を指定（**close / reopen**） | REST `PATCH` の後に **GraphQL** の mutation | 実測（PATCH まで）+ ソース | × |
| `add_issue_comment` | コメントの追加 | REST `POST .../issues/{n}/comments` | 実測 | ○ |
| | `reaction` の指定 | REST（Reactions API） | ソース | ○ |
| `pull_request_read` | `get` | REST `GET .../pulls/{n}` | 実測 | ○ |
| | `get_diff` | REST `GET .../pulls/{n}`（diff 形式） | 実測 | ○ |
| | `get_status` | REST `GET .../pulls/{n}` → `GET .../commits/{sha}/status` | 実測 + ソース | ○ |
| | `get_files` / `get_commits` / `get_reviews` | REST | 実測 | ○ |
| | `get_comments` | REST `GET .../issues/{n}/comments` | 実測 | ○ |
| | `get_check_runs` | REST `GET .../pulls/{n}` → `GET .../commits/{sha}/check-runs` | 実測 + ソース | ○（Checks の権限は §6 を参照） |
| | `get_review_comments` | **GraphQL** | 実測（403） | × |
| `create_pull_request` | - | REST `POST .../pulls`（`reviewers` があれば `POST .../requested_reviewers`） | 実測 + ソース | ○ |
| `update_pull_request` | title / body / state / base | REST `PATCH .../pulls/{n}` | 実測 | ○ |
| | `reviewers` | REST `POST .../requested_reviewers` | 実測 | ○ |
| | `draft` の切り替え | **GraphQL** | 実測（403） | × |
| `add_reply_to_pull_request_comment` | - | REST `POST .../pulls/{n}/comments` | 実測 | ○ |
| `pull_request_review_write` | 全メソッド | **GraphQL** | 実測（403） | × |
| `add_comment_to_pending_review` | - | **GraphQL** | 実測（403） | × |
| `actions_list` | `list_workflows` / `list_workflow_runs` / `list_workflow_jobs` / `list_workflow_run_artifacts` | REST | 実測（実データで 200） | ○ |
| `actions_get` | `get_workflow` / `get_workflow_run` / `get_workflow_job` / `get_workflow_run_usage` | REST | 実測（実データで 200） | ○ |
| | `get_workflow_run_logs_url` | REST `GET .../actions/runs/{id}/logs`（302 を期待する） | 実測 | ×（下記） |
| | `download_workflow_run_artifact` | REST `GET .../actions/artifacts/{id}/zip`（302 を期待する） | 実測（404。artifact がない） | ×（下記の見込み） |
| `get_job_logs` | `job_id` 指定 | REST `GET .../actions/jobs/{id}/logs`（302 を期待する） | 実測 | ×（下記） |
| | `run_id` + `failed_only` | REST `GET .../actions/runs/{id}/jobs`。失敗した job があれば、その log を取る | 実測（失敗 job なしで 200） | △（失敗 job があると ×） |

まとめ:

- REST だけで完結する tool（8）: `list_pull_requests`、`search_pull_requests`、`create_pull_request`、`add_issue_comment`、`add_reply_to_pull_request_comment`、`actions_list`、`actions_get`、`get_job_logs`
- 一部が GraphQL の tool（5）: `issue_read`、`issue_write`、`search_issues`、`pull_request_read`、`update_pull_request`
- 全部が GraphQL の tool（3）: `list_issues`、`pull_request_review_write`、`add_comment_to_pending_review`

M4a（cloud の E2E）に効く点:

- **issue の close は `issue_write` ではできない**（`state` の更新が GraphQL）。README §14.4 の「テストの最後に close する」は、cloud では github-mcp-server を通さず、テストハーネスから REST（`PATCH /repos/{o}/{r}/issues/{n}`）で行う必要がある。PR の close は `update_pull_request`（REST）でできる。
- **`search_issues` は、issue が 1 件でもあると失敗する**。現在は対象リポジトリに issue がないので成功しているが、E2E が issue を作った後は失敗する。
- **log の取得は cloud では失敗する**。GitHub の log 系 API は 302 を返し、github-mcp-server は 302 であることを確かめて `Location` を読む。cloud の GitHub proxy は redirect を自分でたどって 200 と log の本文を返すので、tool は `unexpected status code: 200 OK` で失敗する（`curl` で同じ API を直接叩いても 200 だった）。`get_job_logs`（`job_id` 指定）と `actions_get` の `get_workflow_run_logs_url` が該当する。ローカルでは動く見込みで、M4b に回す。
- review 系（`pull_request_review_write`、`add_comment_to_pending_review`、`get_review_comments`）、`list_issues`、draft の切り替えは、M4b（ローカル）でしか検証できない。
- 対象リポジトリには issue も PR もまだない（`list_pull_requests` と `search_issues` は 0 件）。workflow は 1 つ、run は 2 つある。

注意: 記録用 proxy を使うために `--gh-host` を指定したので、upstream は相手を GHES とみなしている。tool の一部は host の種類で挙動を変える（ソース `WithHost`）。read 系 tool は github.com 向けの通常の起動でも呼び、REST / GraphQL の結果が一致することを確かめた。

## 6. cloud の GitHub proxy は token を差し替える

`https://api.github.com` を、E2E 用 PAT / でたらめな token / token なしの 3 通りで直接叩いた。

| token | `/user` | `/repos/kiyohara/mcp-repo-relay-e2e` | `.../actions/workflows` |
|---|---|---|---|
| E2E 用 PAT | 200 | 200 | 200 |
| `github_pat_invalid` | 200 | 200 | 200 |
| なし | 200 | 200 | 200 |

- 3 通りとも応答が同じで、`github-authentication-token-expiration` ヘッダも秒まで同じ（調査時点から約 8 時間後）だった。有効期限が 30〜90 日の PAT の値ではないので、**proxy が `Authorization` を自分の認証情報に差し替えている**と判断した。
- でたらめな token で github-mcp-server の `tools/call`（`actions_list`）を呼んでも成功した。
- リポジトリに対する権限は admin 相当で返る。E2E 用 PAT に付けた権限（Issues、Pull requests、Actions: Read など）は効いていない。

影響:

- README §11-8 の「自分で設定した token（`GH_TOKEN` など）は、そのまま通る」は、この環境では成り立たない。
- README §14.4 の「E2E が通ることが、推奨権限で足りることの確認になる」は、cloud では成り立たない。PAT の権限の確認（Checks が付与できない件、Contents: No access で足りるか）は、cloud の M4a ではできない。
- 一方、relay と hub の動作確認としての E2E は cloud でできる。upstream が、注入された token をそのまま GitHub に送ることは確かめてある（§3.2）。「注入した token が GitHub で認証される」ことだけが、cloud では確かめられない。
- E2E のテストで「token を注入しないと失敗する」ことを確かめたい場合、GitHub の応答では判定できない。upstream が `Authorization` なしに 401 を返すこと（§3.1）で判定する。

## 7. 固定するバージョンの提案

**v2.3.0** を提案する。

| 方式 | 指定 |
|---|---|
| Docker | `ghcr.io/github/github-mcp-server@sha256:f8ee4dedc7d5c8cb32854ab91cc92a31c55a8a5510708cf8742e9f9427588ca6`（tag `v2.3.0` の multi-arch index。linux/amd64 と linux/arm64） |
| `go install` | `github.com/github/github-mcp-server/v2/cmd/github-mcp-server@v2.3.0` |
| release のバイナリ | `https://github.com/github/github-mcp-server/releases/download/v2.3.0/github-mcp-server_Linux_x86_64.tar.gz` など（cloud から取得できることを確認した） |

理由:

- この調査はすべて v2.3.0 で行った。挙動を確かめたバージョンに固定するのが安全。
- 調査時点の `latest`（2026-11-24 リリース）で、`ghcr.io` の `:latest` も同じ digest を指している。
- README §5.2 の 16 tool がすべてこのバージョンにある。tool 名が変わると全リクエストが 400 になるので（§3.3）、tag ではなく digest で固定する。

注意点:

- **module path に `/v2` が必要。** README §14.2 の `go install github.com/github/github-mcp-server/cmd/github-mcp-server@latest` は、v1 系の最後の **v1.14.0**（2026-10-02）を入れる。この cloud 環境の `/usr/local/bin/github-mcp-server` は実際に v1.14.0 だった。v1.14.0 にも `http` サブコマンドはあるが、この調査の対象ではない。
- v2.3.0 の `go.mod` は `go 1.27.4` を要求する。cloud 環境の Go は 1.24.7 で、`GOTOOLCHAIN=auto` で toolchain を取得してビルドできた。README §14 の「`go 1.26.x`」は mcp-repo-relay 自身の話で、github-mcp-server を `go install` するときは 1.27 系が要る。
- `go install` で入れたバイナリは、version を `version` という文字列で報告する（ldflags がないため）。`serverInfo.version` で upstream のバージョンを確かめたい場合は、release のバイナリか Docker image を使う。`exec` 方式の E2E には **release のバイナリ**を勧める（Go の toolchain も不要になる）。
- リリースから 3 日しか経っていない。v2 系は 2026-10-07 に始まり、1〜2 週間ごとに minor が出ている。M4a の前に patch（v2.3.x）が出ていないかを確かめ、上げる場合は §3 と §5 の実測をやり直す。
- cloud 環境の setup script（README §14.2）は、雛形側（`scripts/` と環境の設定）で直す必要がある。この調査では変更していない。

## 8. 再現手順

token の値は表示しない。ヘッダはファイル経由で渡す。

```bash
# 1. ビルドして起動（token や絞り込みの env は渡さない）
git clone https://github.com/github/github-mcp-server && cd github-mcp-server && git checkout v2.3.0
GOTOOLCHAIN=auto CGO_ENABLED=0 go build -ldflags "-X main.version=v2.3.0" -o /tmp/gms ./cmd/github-mcp-server
env -u GITHUB_TOKEN -u GH_TOKEN /tmp/gms http --listen-host 127.0.0.1 --port 18082 &

# 2. token をヘッダファイルにする（0600）
( umask 077; printf 'Authorization: Bearer %s\n' "$MCP_RELAY_E2E_GITHUB_TOKEN" > /tmp/auth.hdr )

# 3. ready の確認（認証不要）
curl -s --noproxy '*' -o /dev/null -w '%{http_code}\n' http://127.0.0.1:18082/.well-known/oauth-protected-resource

# 4. allowlist を付けて tools/list
curl -s --noproxy '*' -X POST http://127.0.0.1:18082/mcp -H @/tmp/auth.hdr \
  -H 'Content-Type: application/json' -H 'Accept: application/json, text/event-stream' \
  -H 'X-MCP-Tools: issue_read,actions_list' \
  --data '{"jsonrpc":"2.0","id":1,"method":"tools/list"}'

# 5. read の tools/call
curl -s --noproxy '*' -X POST http://127.0.0.1:18082/mcp -H @/tmp/auth.hdr \
  -H 'Content-Type: application/json' -H 'Accept: application/json, text/event-stream' \
  -H 'X-MCP-Tools: actions_list' \
  --data '{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"actions_list","arguments":{"owner":"kiyohara","repo":"mcp-repo-relay-e2e","method":"list_workflows"}}}'
```

記録用 proxy（§5）は調査用の使い捨てスクリプトで、リポジトリには入れていない。M4a の E2E で「どの API が呼ばれたか」を検証したくなった場合は、偽 upstream と同じ場所にテスト用の道具として作り直す。

## 9. 確かめていないこと

- 実在する issue / PR に対する read（対象リポジトリにまだ 1 件もないため）。後続の呼び出しはソースで補った。
- write 系 tool が GitHub 上で成功すること（M4a より前は read のみ、という取り決めのため）。
- E2E 用 PAT の権限で各 tool が通るかどうか（§6 の理由で、cloud では確かめられない）。
- 各 MCP host が stdio で使うプロトコルバージョン（M4b）。
- 長時間かかる tool 呼び出しでの SSE の挙動（progress 通知など）。allowlist の tool で progress を出すものは見つけていない。
- v2.3.0 以外のバージョン。
