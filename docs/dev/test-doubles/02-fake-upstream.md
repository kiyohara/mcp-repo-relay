# 2. 偽 upstream

## 2.1 使い方（テストのプロセスの中）

```go
up := fakeupstream.Start(t, fakeupstream.Options{ExpectedAuthorization: "Bearer github_pat_dummy"})
// up.URL は "http://127.0.0.1:<port>"。どのパスも MCP の endpoint
```

`fakeupstream.NewHandler(opts)` は `http.Handler` を返すので、自分で listen させてもよい。

## 2.2 使い方（別プロセス。`kind = "exec"` の upstream）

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
| `-hold-lock DIR` | テストだけが付けるフラグ（本物にはない）。下の「upstream の生死の観測」。`DIR` は、ある絶対パスのフォルダ。相対パス、ないフォルダ、値のない形、空の値（`-hold-lock=`、`HoldLockArgs(host, port, "")`）は終了コード 2 |
| そのほかのフラグ | 終了コード 2（hub が絞り込みのフラグを付けていないことを確かめるため。README §5.2） |
| `FAKE_UPSTREAM_EXPECT_AUTHORIZATION` | `Options.ExpectedAuthorization` に当たる値。フラグではなく環境変数で渡す（README §7） |
| `FAKE_UPSTREAM_MAX_LIFETIME` | この時間が過ぎると終了コード 3 で終わる（既定は `10m`、`0` で無効）。失敗したテストが残したプロセスが残り続けないようにするため |
| SIGTERM、SIGINT | graceful に止まり、終了コード 0（本物と同じ） |
| ログ | stderr だけ。リクエストごとにメソッドとパスを1行。ヘッダの値は出さない |

`fakeupstream.WaitReady(ctx, baseURL)` は、`GET /.well-known/oauth-protected-resource` が 200 になるまで待つ（hub の ready 判定と同じ方法）。

**upstream の生死の観測（`-hold-lock DIR`）**

hub が起動した upstream の1つ1つが、まだ動いているかを、pid に signal を送らずに見るための口（設計メモ [m3-lifecycle.md](design/m3-lifecycle.md) の §11.1、§11.4。T35）。hub に渡すコマンドを `fakeupstream.HoldLockArgs("127.0.0.1", port, dir)` で作る（`ChildArgs` の後ろに `-hold-lock <dir>` が付く）。`dir` は `t.TempDir()` の下に作る。

- **lock:** プロセスは、listen する前に `DIR/<自分の pid>.lock` に排他の `flock` を取り、終わるまで持つ。port が答えた後なら、lock は持たれている。lock が取れれば、プロセスは終わった（または、終わる直前の最後の段にいる）。ファイルは消さない。
- **止め方:** `DIR/stop`（`fakeupstream.StopFileName`）が現れると、SIGTERM と同じに止まり、終了コード 0。同じ `DIR` を使う upstream は、すべて止まる。起動の前からあれば、listen した直後に止まる。SIGTERM と SIGINT は、フラグなしと同じに効く。
- **stdout と stderr が閉じても終わらない。** このフラグがあるときだけ、SIGPIPE を無視する。hub が kill -9 されて、upstream の出力を読む相手がいなくなっても、書き込みが失敗するだけで、動き続ける（本物の upstream がどうなるかは確かめていない）。

| helper | 内容 |
|---|---|
| `HoldLockArgs(host, port, dir)` | `ChildArgs(host, port)` の後ろに `-hold-lock <dir>` |
| `HoldsLock(dir, pid)` | その pid のプロセスが lock を持っていれば true（動いている）。共有の lock（`LOCK_SH|LOCK_NB`）を一瞬だけ取って試し、取れたらすぐに放す（共有なので、同時に2つ見ても、互いを「動いている」と取り違えない）。lock のファイルがなければ、`fs.ErrNotExist` に当たる error（その pid は、この `dir` で起動されていない。テストの誤り）。プロセスには何も送らない |
| `RequestStop(dir)` | `DIR/stop` を作る |
| `LockPath(dir, pid)` | lock のファイルのパス |

テストは、`meta.json` の upstream の pid で `HoldsLock` を呼ぶ。`OnSpawn` が `meta.json` に pid を書くのは ready の前で、lock を取るのは listen の前なので、`meta.json` の pid を、upstream が ready になる前に見ると、lock のファイルがまだないことがある。ready の後（relay で最初の要求が答えられた後）に見る。exec の upstream を、テスト用バイナリの `fake-upstream http ...` の役で直接起動すれば、`Main` を動かすプロセスの pid は、hub の `SpawnInfo.PID` と同じになる。シェルなどを間に挟むと、pid が食い違う。

## 2.3 まねている挙動と、本物との突き合わせ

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

例外（M4 の立ち会いの回。`docs/design/m4-github-e2e.md` の J1、J2。`CLAUDE.md` の「立ち会いの回の例外」）: 本物の github-mcp-server の image を、外向きの通信を止めずに動かしてよいのは、ユーザー本人が、自分の端末で、E2E のスクリプト（`scripts/manual/e2e/` の `run.sh`、`s1.sh`、`s3.sh`）か、手順書（`docs/manual-test.md`）の、そうすると明記した項目を実行するときだけで、送る token は E2E 用の PAT だけ（ダミーの token は送らない）。いま決まっている項目は、S1 の E2E、#29〜#31、#57、#58 と、S3 の #45、#59、§9（slapex の使い捨ての複製での試し）だけ（#45 と §9 へは、2026-12-23 に広げた。README §10 の D106）。S3 の分は、`s3.sh` の形でだけ行う。host に見せる定義は read だけにする（`"X-MCP-Readonly" = "true"`）。エージェント（オーケストレーターとワーカー）は、これらを実行しない。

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

## 2.4 本物と違うところ

- tool は `echo_headers` の1つだけ（§2.5）。`X-MCP-Tools` などの絞り込みのヘッダは解釈しない（届いたことは `echo_headers` で確かめられる）。
- CORS のヘッダ（`Access-Control-*`）は付けない。
- GitHub には一切つながない。本物は、classic PAT の形の token で scope を取りに行く（§2.3 の注意）。
- 413 の文言が違う。本物は `request body too large`、偽 upstream は SDK の `request body exceeds 5242880 bytes`。上限そのものは同じで、本物も偽 upstream も、5,242,880 バイト（5 MiB）ちょうどの本文は 200、5,242,881 バイトは 413（PR #4 の再レビューでの実測。SDK の既定は 4 MiB）。また、本物は本文を受け取る前に断る（`100 Continue` を返さない）が、偽 upstream は `100 Continue` の後に 413 を返す。
- **判定の順番が、2か所で違う**（PR #4 の再レビューでの実測）。どちらも、条件が2つ重なったときにどちらの応答が先に出るかの違いで、hub が正しいリクエストを送る限り踏まない。本物のほかの組み合わせの順番は測っていないので、偽 upstream は直していない。
  - loopback で受けた、`Host: example.com` 付きの、認証ありの `GET`: 本物は 403（`Host` の検査が先）、偽 upstream は 405（メソッドの検査が先）。
  - 上限を超える本文で、`Authorization` なし: 本物は 413（本文の大きさの検査が先）、偽 upstream は 401（認証の検査が先）。
- 成功時の本文の中身（server の情報、tool の一覧、well-known の JSON の項目）は、当然違う。
- 起動時の引数は本物より厳しい（§2.2）。

## 2.5 `echo_headers` の結果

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
