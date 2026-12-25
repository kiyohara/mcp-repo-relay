# 11. 未決事項・要調査

当初は M0 で解消する予定だった項目と、その後に出た未決事項。各項目に、いまの状態と、いつ確かめるかを書く。

1. **github-mcp-server の HTTP モードの実際** — **調査済み（2026-11-27、v2.3.0）。** 詳細: [docs/dev/investigation/m0-github-mcp-server.md](../investigation/m0-github-mcp-server.md)
   - 起動: `github-mcp-server http --listen-host 127.0.0.1 --port <port>`（既定の port は 8082。`--listen-host` を省くと全インターフェイスに bind する）。Docker image は引数に `http` を渡す（§5.2 の `args = ["http"]`、`port = 8082` のとおり）。
   - token: **request ごとの `Authorization: Bearer` ヘッダだけ**を使う。HTTP モードは `GITHUB_PERSONAL_ACCESS_TOKEN` を読まない。D6 はそのまま成立し、upstream は secret なしで起動できる。
   - tool の絞り込み: `X-MCP-Tools` / `X-MCP-Readonly` は request ごとに効く。§5.2 の 16 tool を `X-MCP-Tools` で渡すと、ちょうどその 16 tool になる。起動時の env / フラグ（`GITHUB_TOOLS`、`GITHUB_READ_ONLY` など）は上限として働き、ヘッダと混ぜると tool が黙って減る（例: `GITHUB_READ_ONLY=1` だと `actions_*` が消える）。**upstream は絞り込みなしで起動し、絞り込みはヘッダ注入だけで行う。** 存在しない tool 名を `X-MCP-Tools` に入れると、全リクエストが 400 になる。
   - セッション: **stateless**。`Mcp-Session-Id` は発行されず、送っても無視される。30 並列で、ヘッダの違うクライアントが混ざらないことを確認した。`GET /mcp` は 405 で、サーバーからの通知用の SSE はない。
   - リクエストのヘッダ（2026-11-27 に、digest 指定の image で実測。詳細は [docs/dev/test-doubles/](../test-doubles/README.md) の §2.3）:
     - **`Accept` には `application/json` と `text/event-stream` の両方が要る。** 片方だけ、または `Accept` ヘッダなしだと 400（`Accept must contain both 'application/json' and 'text/event-stream'`）になる。`*/*` は通る。Go の `net/http` は既定で `Accept` を送らないので、hub と relay は upstream へのリクエストに必ず付ける。調査メモ §3.1 の「`Accept: application/json` だけを送っても SSE で返る」は誤りだった（メモに訂正を入れた）。
     - **loopback で受けたリクエストは、`Host` が loopback の名前でないと 403 になる**（`Forbidden: invalid Host header`）。`exec` 方式がこれに当たる。hub は unix socket で受けたリクエストの `Host` をそのまま流さず、`127.0.0.1:<port>` にする。Docker の port 公開ごしでは、`Host` は見られなかった。
   - health check: 専用の endpoint はない。認証なしで 200 を返す `GET /.well-known/oauth-protected-resource` を ready 判定に使う。handler は `/` に mount されていて、`/mcp` 以外のパスも MCP として受ける。
   - 固定するバージョン: **v2.3.0**（Docker は `ghcr.io/github/github-mcp-server@sha256:f8ee4dedc7d5c8cb32854ab91cc92a31c55a8a5510708cf8742e9f9427588ca6`）。ローカルではこの image だけを使い、バイナリは入れない（D13）。参考: `go install` で入れる場合は module path に `/v2` が要る（`/v2` なしで `@latest` を指定すると、v1 系の v1.14.0 が入る）。
   - ローカルでの追加確認（2026-11-27、Docker Desktop）: この image は `docker run -p 127.0.0.1::8082 <image> http` で起動でき、ホストから `GET /.well-known/oauth-protected-resource` が 200、`Authorization` なしの `POST` が 401 になった（cloud で必要だった `--network host` は付けていない）。`Authorization: Bearer` の値が GitHub の token の形式でないと、400（`Authorization header is badly formatted`）になる（`Bearer dummy-...` は 400、`Bearer ghp_dummy` は 200）。テストでダミーの token を使うときは、形式を合わせる。コンテナから GitHub API に届くことは、M4 の E2E で確かめた（2026-12-23。下の 8）。
   - **classic PAT の形の token では、scope の取得が走る**（2026-11-27、PR #4 のレビューでの実測）。`ghp_` で始まる値と16進40桁の値を受け取ると、upstream は認証を通ったリクエストのたびに `HEAD https://api.github.com/` を送ろうとする（proxy と名前の上書きで GitHub への接続を失敗させたコンテナでは、`initialize`、`ping`、通知、`tools/list` のどれでも毎回試みた。ネットワークそのものを切った測定ではない。成功したときに結果を使い回すかどうかは確かめていない）。`github_pat_`、`gho_`、`ghs_` で始まる値では試みない。このため、**本物の image に送るダミーの token は `github_pat_` で始める**（決まりは [docs/dev/test-doubles/](../test-doubles/README.md) の §3）。上の「`Bearer ghp_dummy` は 200」の実測と、偽 upstream を作ったときの最初の突き合わせは、外向きの通信を止めずに `ghp_` の値を送っているので、ダミーの token を付けた `HEAD` が GitHub に届いていた可能性がある（当時のログがなく、確かめられない）。本物の image に送って確かめ直すときは、`--network none` で起動して外向きの通信を止める（確かめ方を含めて [docs/dev/test-doubles/](../test-doubles/README.md) の §2.3）。
2. **MCP host ごとの起動時の cwd** — **repo root から開いたときは確かめた（2026-12-06、2026-12-23）。サブフォルダと worktree は未測定**
   - Claude Code / Codex / Cursor（IDE と cursor-agent）がプロジェクト単位の stdio server を起動するとき、cwd が repo root（または worktree root）になるか。ならない host があれば、環境変数や `--root` での回避策を README に書く。
   - 2026-12-06 の host の確認（D14）では、repo root で起動したとき、4つの host とも cwd がそのフォルダだった。M4 の host からの確かめ（2026-12-23）でも同じだった（[docs/dev/results/m4.md](../results/m4.md) の §10）。サブフォルダと worktree からの起動は、まだ確かめていない（M4 では行わないと決めた。D109。手順書 [docs/dev/host-protocol-probe/](../host-protocol-probe/README.md) の §4.5）。
3. **MCP の Go SDK を使う範囲** — **判断材料を整理済み。** 詳細: [docs/dev/investigation/m0-github-mcp-server.md §4](../investigation/m0-github-mcp-server.md#4-relay-の中継を-mcp-go-sdk-でやるか自前でやるか11-3)
   - 推奨は自前（`net/http` と行単位の読み書き）。SDK の transport を直接使っても、エラー処理が relay の要求と合わず、下記のヘッダも作ってくれない。SDK はテスト用の偽 upstream で使う。
   - プロトコル 2026-07-28 では、HTTP 側に `Mcp-Method` / `Mcp-Name` / `Mcp-Param-owner` / `Mcp-Param-repo` ヘッダが必須で、本文と一致しないと upstream が 400 を返す。stdio の host はヘッダを送らないので、relay か hub が JSON-RPC の本文を読んで作る必要があり、「中継は中身を解釈しない」方針と両立しない。
   - **決定（2026-11-27、D14）:** 当面は、v1 を 2025-11-25 までに限る形で実装する。各 host が stdio でどのバージョンを使うかを M2 の前にローカルで確かめ、ヘッダを作るかどうかはその結果で決める。「M2 の前に確かめる」は、D54 で「`server/discover` を扱う PR（stdio の中継）の前に確かめる」に改めた。
   - **確かめた結果（2026-12-06、D14）:** `server/discover` を先に送る host（Claude Code、Codex）は、`-32601` の error の後に `initialize` に戻る。どの host も 2025-11-25 か 2025-06-18 で握手する。relay は `server/discover` に `-32601` を返し、ヘッダは作らない。host ごとの結果は D14 と手順書 [docs/dev/host-protocol-probe/](../host-protocol-probe/README.md) の §6。
4. **`op` を非対話の detach プロセスから起動したときの挙動**
   - hub が `op` を呼ぶ形は、`op read` を参照ごとに呼ぶ形に決まった（D23。§5.3）。
   - TTY がない hub から `op read` を呼んだとき、1Password デスクトップアプリ連携の承認ダイアログが正しく出るか。本物の 1Password で確かめる（M4）。M2 で、relay が hub を切り離して（`setsid`。制御端末なし）起動するようになった（PR #52）ので、[docs/dev/manual-test/](../manual-test/README.md) の #13、#16 は、relay が起動した hub で確かめる。**確かめた（2026-12-23。#13）:** relay が切り離して起動した hub からの `op read` で、承認のダイアログが出て、承認すると先へ進んだ（[docs/dev/results/m4.md](../results/m4.md) の §6.4）。#16（承認を待つ間の `op` の状態を `ps` で見る）は行っていない。
   - 承認待ちの遅延、拒否、timeout、存在しない参照に対する hub のエラー処理は、op のモックで自動テストする（§14.3）。メッセージの読み分けは、同じ wrapper を使う別のリポジトリの README のトラブルシュート表を参照。
5. **idle の判定基準** — **方針は決まった（M0 の調査）。** M3 で入った（PR #75。D84、D94）
   - Streamable HTTP はリクエストごとの接続で、github-mcp-server は stateless（`Mcp-Session-Id` を発行しない）なので、接続数やセッション数では判定できない。最後にリクエストを受けた時刻と、応答中のリクエスト（開いている SSE ストリーム）の数で判定する（§6.3）。
6. **socket パスの長さと配置**（§6.1）。M2 で決めた（D72。設計メモ [docs/dev/design/m2-relay/](../design/m2-relay/README.md) §4.4）。代わりの置き場所の名前は D75。M2 で入った（PR #44、#52、#54）。
7. **ライセンス** — **決定（2026-12-24、D111）:** MIT。[LICENSE](../../../LICENSE) を置いた。
8. **Claude Code の cloud 環境の制約（経緯の記録）**
   - **2026-11-27 に、開発を全面的にローカル環境へ移した（D12）。この項目は、cloud セッションで開発していたときに分かった制約で、移した理由の記録として残す。現行の開発手順ではない（現行は §14.2）。** 出典は、公式ドキュメント「Configure cloud environments」と、M0 の調査での実測（2026-11-27）。
   - Docker（`docker` / `dockerd` / `docker compose`）は導入済みで、`ghcr.io` からの image の pull もできた。image の実体を配る `pkg-containers.githubusercontent.com` を許可リストに足す必要がある、という当初の推測は、本当に必要だったかを確かめていない（足す前から pull できていた可能性がある）。
   - 環境のキャッシュはファイルシステムのスナップショットなので、`dockerd` などの常駐プロセスは残らない。セッションごとに起動し直す必要があった。
   - GitHub への通信はすべて GitHub proxy を通る。proxy は次の制約を課す。
     - **リポジトリの範囲:** セッションに添付したリポジトリ以外への API リクエストは 403 になる。
     - **GraphQL 不可:** GraphQL endpoint へのリクエストは、どの認証情報でも 403 になる。github-mcp-server の tool の一部は GraphQL を使うので、cloud では検証できなかった。tool とメソッドごとの表: [docs/dev/investigation/m0-github-mcp-server.md §5](../investigation/m0-github-mcp-server.md#5-allowlist-の各-tool-が使う-api仕様-11-8)
       - REST だけで完結（8）: `list_pull_requests`、`search_pull_requests`、`create_pull_request`、`add_issue_comment`、`add_reply_to_pull_request_comment`、`actions_list`、`actions_get`、`get_job_logs`
       - 一部が GraphQL（5）: `issue_read`（`get_parent`、`get_labels`）、`issue_write`（**`state` の更新 = close / reopen**、親 issue 付きの作成）、`search_issues`（結果が 1 件以上あると失敗）、`pull_request_read`（`get_review_comments`）、`update_pull_request`（`draft` の切り替え）
       - 全部が GraphQL（3）: `list_issues`、`pull_request_review_write`、`add_comment_to_pending_review`
       - このため cloud では、issue の close、review 系、`list_issues`、draft の切り替えを tool で検証できなかった。**ローカルでは GraphQL も通るので、16 tool すべてを E2E で検証する（M4）。** → 検証した（2026-12-23）。draft にする変更だけは、fine-grained PAT では権限の断りになった（§14.4）。
     - **redirect を proxy がたどる:** log 系の API（`.../actions/jobs/{id}/logs` など）は本来 302 を返すが、proxy 経由では 200 と本文が返る。github-mcp-server は 302 を期待するので、`get_job_logs`（`job_id` 指定）と `actions_get` の `get_workflow_run_logs_url` は cloud では失敗した。
     - **token は proxy が差し替える:** E2E 用 PAT、でたらめな token、token なしのどれで `api.github.com` を叩いても、同じ認証情報（admin 相当）で通った。そのため cloud の E2E では、PAT の権限を検証できなかった。以前この項目にあった「自分で設定した token（`GH_TOKEN` など）は、そのまま通る」という記述は誤りで、公式ドキュメントの記述と実測が違っていた。詳細: [docs/dev/investigation/m0-github-mcp-server.md §6](../investigation/m0-github-mcp-server.md#6-cloud-の-github-proxy-は-token-を差し替える)
   - Docker の bridge network のコンテナからは、cloud の外向き proxy（host の `127.0.0.1`）に届かなかった。`docker` 方式で GitHub API まで通すには、`--network host` と、`HTTPS_PROXY`、CA bundle の受け渡しが要った（調査メモ §2.2）。ローカルの Docker Desktop では不要の見込み。**追加の指定手段（`[upstream] docker_args` など）は入れない、と M1 で決めた（D24）。** 要らないことは M4 で確かめる（§12）。→ 確かめた（2026-12-23）: Docker Desktop のコンテナから、追加の引数なしで GitHub API に届き、E2E が通った（[docs/dev/results/m4.md](../results/m4.md) の §6）。
   - network secret（セッションから見えない形で proxy が認証情報を付与する機能）は GitHub 宛てには使えない。そのため cloud では、E2E 用 PAT を環境変数 `MCP_RELAY_E2E_GITHUB_TOKEN` で渡していた。この環境変数は、ローカルの開発では使わない（cloud 環境に登録した値は、ユーザーが削除する）。PAT は 1Password に保管する（§14.4）。
   - 複数のリポジトリを添付したセッションでは、リポジトリの `.claude/settings.json` の hook（SessionStart など）が読み込まれなかった。
9. **ローカルの E2E が PAT を受け取る経路** — **決定（2026-11-27、D19）:** 本物の `op` で読む
   - PAT は 1Password だけに置く。op のモックの fixture には渡さない（fixture はファイルか環境変数なので、raw の値を置くことになる）。
   - 残り（M4 で決める）: E2E のハーネスが本物の `op` をどう呼ぶか。secret reference（`op://...`）をどこに書くか、op のモックを PATH の先頭に置く通常のテストとどう切り替えるか、など。→ 決まった: `op` を呼ぶのは hub だけで、本番と同じ経路を通る。参照は、リポジトリの外の、利用者が決めたファイルに置く（D115）。通常のテストとは、build tag、環境変数、専用のスクリプトで分ける（D114）。
10. **CI に macOS のランナーを足すか**（D16） — **足した（2026-12-24、D122）**
    - M2 では足さない（2026-12-05。ユーザーの決定は「足さない。課金が増えるため」。「M2 では」の時期の範囲と、M5 の前にもう一度考えることは、オーケストレーターの扱い）。macOS での実行は、手元の `scripts/test-darwin.sh` で担保する。M5（配布）の前に、もう一度考える（この項は閉じない）。
    - macOS 向けのコードの静的な検査（darwin の vet と lint）は、Linux の CI と `scripts/dev.sh check` で回すことにした（D61。M2 で入れる。M2 で入った: PR #42）。
    - 課金の倍率は、そのときに確かめる。
    - **決定（2026-12-24、D122）:** 足す。リポジトリを公開したので、標準のランナーは無料になった。
