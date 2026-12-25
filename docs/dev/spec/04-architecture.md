# 4. アーキテクチャ

## 4.1 全体図

```
 repo A                                                       
 ┌─────────────┐  stdio  ┌───────┐                          
 │ Claude Code │────────▶│ relay │──┐                        
 └─────────────┘         └───────┘  │  unix socket (0600)    
 ┌─────────────┐  stdio  ┌───────┐  ├────────▶┌──────────────────┐   HTTP + 注入ヘッダ   ┌──────────────────────┐
 │ Codex       │────────▶│ relay │──┘         │ hub (A, github)  │─────────────────────▶│ upstream             │
 └─────────────┘         └───────┘            │  - secret 保持    │  127.0.0.1:<random>  │ github-mcp-server    │
                                              │  - upstream 管理  │                      │ (HTTP モード)          │
                                              └──────────────────┘                      └──────────────────────┘
 repo B
 ┌─────────────┐  stdio  ┌───────┐  unix     ┌──────────────────┐                      ┌──────────────────────┐
 │ Claude Code │────────▶│ relay │──────────▶│ hub (B, github)  │─────────────────────▶│ upstream (別プロセス)   │
 └─────────────┘         └───────┘  socket   └──────────────────┘                      └──────────────────────┘
```

## 4.2 各コンポーネントの責務

**relay（`mcp-repo-relay <name>`）**

- cwd から repo root を求める（`git rev-parse --show-toplevel`。`--root` で上書き可能）。`git` は、受け取った環境の PATH の末尾にフォルダを補い（§5.1。D92）、空の要素と相対の要素を除いたもので探す。
- `<repo root>/.config/mcp-repo-relay/<name>.toml`（`--config` で上書き可能）を読んで検証し、key を計算する。relay が TOML を読んで分かる誤り（構文、キー、型、secret の参照の接頭辞）は、hub を起動する前に、終了コード 1 で知らせる。secret の参照の細かい形と、`env:` の変数があるか、`op` や upstream のコマンドが見つかるか、exec の upstream なら listener の持ち主の確認の自己試験が通るか（D57）は、hub が、起動の後、secret を解決する前（1Password の承認より前）に確かめ、誤りなら何も起動せずに終了コード 1 で終わる（relay も終了コード 1。§6.2）。
- 使える hub があれば再利用する。なければ、state dir の `hub.lock` を取り、hub を detach して起動し、lock を hub に引き渡す（hub が終わるまで持つ。D62）。**lock が取り合いになったら、ほかの relay か hub が持っている**（起動中や止まる途中の hub、hub を起動しようとしている relay、起動の失敗を記録している relay）ので、起動せずに、使える hub が現れるのを待つ。lock を取ること自体のエラーは、待たずに終了コード 1。config は、key の計算に使った内容を、hub の stdin で渡す（D68）。手順は §6.2。
- 起動後は stdio（MCP host 側、改行区切りの JSON-RPC）と hub（Streamable HTTP over unix socket）の間を中継する。`server/discover` は hub に送らない（D14）: id のある単独の要求には自分で `-32601` を返し、id のない通知には答えない。`server/discover` を含む batch は hub に送らず、その中の要求ごとに `-32600` を返す。64 MiB 以下の、空白だけでない行が JSON として読めなければ `-32700` を返し、64 MiB を超える行には（JSON かを見ずに）`-32600`（`message_too_large`）を返す。hub を待つ間も stdin を読み、読んだ行は、hub を待つ行の待ち行列（1,024 行、合わせて 64 MiB まで）に収まるときに扱う。自分で答える行（`server/discover`、JSON として読めない行、64 MiB を超える行など）にはすぐ答え、hub に送る行は待ち行列に貯めて、つながってから順に送る。次の行が待ち行列に収まらなければ（64 MiB に達する前でも、残りにその行が収まらなければ）、`server/discover` でも、hub に送れて空きができるまで、答えを待つ。その間、relay はその行を持ったまま、さらに1行まで先に読み、それより先は読まない。
- 運転中に hub がいなくなったら、次の要求で hub を起動し直す（上限つき。§6.3、D64）。
- secret は一切扱わない。

**hub（`mcp-repo-relay hub ...`。内部用 subcommand。引数は §8）**

- config の secret reference を解決して、プロセスのメモリに保持する（v1 は 1Password CLI。§5.3）。
- upstream を起動して監視する（v1 は Docker コンテナか、ローカルバイナリの HTTP モード）。
- unix socket で Streamable HTTP を受け、upstream へ reverse proxy する。このとき認証ヘッダ（`Authorization: Bearer <token>`）や設定ヘッダ（例: `X-MCP-Tools`）を注入する。
  - 受けるパスは `/mcp`、`/_relay/health`、`/_relay/stop` だけ。`/mcp` へのリクエストは、config の `path` に転送する（転送先のパスをリクエストから作らない）。ほかのパスは 404 で断る。
  - `/_relay/stop` は、POST だけを受ける。本文は `{"key":"<key>"}` だけ（1 KiB まで。超えれば 413、形が違えば 400）。key が hub の key と合えば、202 と `{"status":"stopping","pid":<pid>}` を返し、hub の終わりがまだ決まっていなければ、signal と同じ手順で止まり始める。すでに決まっているとき（前の受け付けの後、`Drain` の間、idle に決めた後、port の確認の失敗の後、upstream の終了の後）も 202 を返し、新しくは止まり始めない。key が合わなければ 409（`key_mismatch`）で、止まらない。upstream には渡さず、ヘッダも注入しない。受けるのは、`--state-dir` の確かめ（§8）を通って state dir と結びついた hub のうち、その state dir の socket（`hub.sock` か、`socket-path` の記録の先）で受けている hub だけ。ほかの hub（`--state-dir` なしで起動した hub。M2 の relay が起動した hub、ふつうに前景で動かした hub など）は、知らないパスと同じ 404 を返す（M3。§8 の `stop`、D77、D93）。
  - クライアントのヘッダは、許可したもの（`Content-Type`、`Accept`、`Last-Event-ID`、`Mcp-` で始まるもの）だけを upstream に通す。ほかは消してから注入する（D21）。
  - リクエストの本文は、最後まで受け取ってから、`Content-Length` を付けて upstream に渡す（chunked で受けたものも）。本文は解釈しない（§15）。本文がそろうまで upstream には何も送らない（D51）。
    - 1件の本文の上限は 64 MiB。超えると、hub は upstream に渡さずに、413 と `X-Relay-Error: request_too_large`（JSON の本文の `code` も同じ）を返し、その接続を閉じる。`Content-Length` で超えると分かるときは、本文を読む前に断る。ただし、そのとき本文を送り続けているクライアントは、413 を読む前に書き込みのエラー（`broken pipe`）を受けることが多い（Go の `http.Transport` で、新しい接続ごとに 10 回中 8 回。chunked の本文では 413 が届いた。これは PR #30 のレビューの測定の条件での結果で、その条件（keep-alive を切った形だったか）は確かめられていない。keep-alive のままの別の調査（`docs/dev/investigation/m1-hub-entry-refusals.md`）では 413 が届いた。§12 の M2）。ふつうの relay は、64 MiB を超える本文を、送る前に自分で断る（§12 の M2）。64 MiB 以下の本文は upstream に渡り、upstream 自身の上限を超えていれば、upstream の 413 が印なしで返る（github-mcp-server は 5 MiB）。
    - 本文を読めなかったとき（壊れた chunked）は、upstream を呼ばずに 400 と `X-Relay-Error: bad_request` を返す。
    - 応答は、届いた順にそのまま流す（SSE を溜めない）。
- 最後にリクエストを受けた時刻と、応答中のリクエストの数を追跡し、`idle_timeout` の後に upstream ごと終了する（§6.3。M3 で入った。PR #75）。
- 構造化ログ（slog の text の形）を stderr に書く。relay が起動した hub では、relay が hub の stdout と stderr を state dir の `hub.log` に向ける（§6.2）。

**upstream**

- v1 は HTTP（Streamable HTTP）で話せる MCP server に限る。
- github-mcp-server は HTTP server モードを持ち、token を request ごとの `Authorization` ヘッダだけで受け取る（v2.3.0 で確認済み。§11-1）。upstream 自身は secret を持たず、hub が注入する。

## 4.3 起動シーケンス

```
MCP host        relay                         hub                       upstream
   │ spawn(stdio)  │                             │                           │
   │──────────────▶│ repo root / config / key    │                           │
   │               │ hub が生きているか確認 (health) │                          │
   │               │  ├ 使える → 接続             │                           │
   │               │  └ いない → flock(hub.lock) │                           │
   │               │     ├ 取れない → 待つ        │                           │
   │               │     └ 取れた → spawn hub ──▶│ lock を受け取る (fd 3)      │
   │               │        config を stdin へ ─▶│ secret 解決 (op)           │
   │ server/       │                             │ upstream 起動 ───────────▶│
   │ discover      │                             │                           │
   │──────────────▶│                             │                           │
   │◀── -32601 ────│ (hub を待たずに答える)         │                           │
   │  initialize   │                             │ health check ────────────▶│
   │──────────────▶│ (つながるまで貯める)           │                           │
   │               │◀──────── socket ready ──────│                           │
   │               │ 自分の lock の fd を閉じる     │ lock は hub が終わるまで持つ  │
   │               │── POST /mcp ───────────────▶│── POST /mcp (+headers) ──▶│
   │◀──────────────│◀────────────────────────────│◀──────────────────────────│
```

- relay は、lock を hub に引き渡し（`--lock-fd 3`）、hub が ready になるか、起動に失敗したと分かる（失敗を記録し終える）まで、自分の fd も持つ。ready の後に自分の fd を閉じても、lock は hub が終わるまで持たれたまま（D62）。
- `server/discover` を最初に送るのは Claude Code と Codex で、Cursor（IDE と cursor-agent）は `initialize` から始める（D14）。relay は、hub を待つ間も、id のある単独の `server/discover` に、hub を待たずに答える。ただし、次の `server/discover` が hub を待つ行の待ち行列に収まらなければ、空きができるまで、答えを待つ（図はふつうの場合。扱いの全部は §4.2）。

## 4.4 MCP セッションの扱い

- MCP の Streamable HTTP では、upstream がクライアントごとに `Mcp-Session-Id` を払い出すことがある。relay 1つが MCP クライアント1つに当たる。
- hub は `Mcp-Session-Id` を素通しする。セッションを混ぜたり付け替えたりはしない。relay は、`initialize` の応答の `Mcp-Session-Id` を覚えて以後のリクエストに付ける。`Mcp-Session-Id` を付けて送ったリクエストに印のない 404 が返ったら（upstream が session を終えた）、relay はその要求に error を返して、終了コード 3 で終わる。session を持つ relay は、運転中に hub を失っても、hub を起動し直さない（新しい upstream はその session を知らない。§6.3）。
- **github-mcp-server（v2.3.0）は stateless** で、`Mcp-Session-Id` を発行せず、受け取っても無視する（§11-1）。そのため hub は、`Mcp-Session-Id` をクライアント数や idle の判定に使わない。idle は最終リクエスト時刻で判定する（§6.3）。
- 1つの upstream に複数のクライアントが同時につながる。upstream が HTTP モードで複数クライアントに対応していることが前提。github-mcp-server では、ヘッダの違う 30 クライアントを並列に走らせても設定が混ざらないことを確認した（§11-1）。
