# mcp-repo-relay

（英語の短い入口は [README.md](README.md)。文書とコードの「README §N」は、このファイルの節を指す。コマンドの出力が案内する README の節は、英語の README.md のもの。）

**リポジトリ単位で MCP server を常駐・共有し、secret を 1Password から一度だけ解決して注入する中継ツール。**

同じリポジトリを対象にした複数の agent セッション（Claude Code / Codex / Cursor）は、起動済みの MCP server を共有する（server 定義の内容と state dir の置き場所も同じとき。§3.2）。リポジトリが違えば別の MCP server が起動する。

> **Status: M4（GitHub プリセットと E2E）まで完了（2026-12-24）。M5（配布）は進行中: 最初の版 `v0.1.0` を release し、Homebrew で導入できた（2026-12-24）。M5 の完了は、slapex の移行の最初の host 1つを待つ（D130）。**
>
> - **確かめたこと:** 自動テストは、Linux と macOS で通る。ローカルの Mac で、本物の Docker、1Password、GitHub API を通した E2E が、テスト専用のリポジトリに対して通った。4つの MCP host（Cursor、Claude Code、Codex、cursor-agent）からも、既存のリポジトリ（slapex）の使い捨ての複製の中で、テスト専用のリポジトリの PR、issue、CI を読めた。hub は1つを共有し、1Password の承認は最初の1回だけだった。結果は [docs/results/m4.md](docs/results/m4.md)。`v0.1.0` は、Apple silicon の Mac 1台に Homebrew で入り、`mcp-repo-relay version` が動いた。結果は [docs/results/m5.md](docs/results/m5.md)。
> - **確かめていないこと:** Homebrew で入れたバイナリで、hub と upstream を動かすこと。`brew upgrade`。GUI から起動した host が狭い PATH を渡したときの、PATH の補完（自動テストだけ）。macOS の別のユーザーが upstream の port を狙う場面。サブフォルダや worktree から host を開いたとき。host が起動を何秒待つか（Codex はドキュメントの値だけ）。macOS で、本物の github-mcp-server を Docker なしで起動する形（Linux でだけ確かめた）。Linux の Docker Engine での port の扱い。
> - **ふだんの利用のデータを見て決めること:** ログの量と回転、idle で終わるまでの時間の既定、起動し直しの上限。既存のリポジトリを移行した最初の数日に見る（§13）。

## はじめて読む方へ

- **これは何か:** MCP host（Claude Code、Codex、Cursor など）と MCP server の間に入る、ローカルの中継ツール。リポジトリごとに MCP server を1つ常駐させ、同じリポジトリの複数のセッションで共有する。token などの secret は、server の起動のときに 1Password から解決し、ファイルやコマンドラインには書かない。
- **使うのに要るもの:** macOS と `git`。Intel の Mac では、実行して確かめていない（D131）。MCP server を動かす Docker か、HTTP で話せる MCP server の実行ファイル。secret を 1Password に置くなら、1Password CLI（`op`）。
- **入れ方:** `brew install --cask kiyohara/tap/mcp-repo-relay`（`v0.1.0` から）。ソースから作るなら、Docker のある Mac で `scripts/build-darwin.sh` を実行し、できた `bin/mcp-repo-relay` を PATH に置く（§5.1、§14.2）。
- **読む順:** 概要は §3、設定は §5、コマンドは §8、設計の判断とその理由は §10。GitHub で使うなら、`mcp-repo-relay init github` が設定の雛形を書き出す（§8）。
- この README は、実装を担当するセッションへの仕様書と申し送りも兼ねている。M0〜M5 は §12 のマイルストーン、D で始まる番号は §10 の判断、# で始まる番号は手順書（[docs/manual-test.md](docs/manual-test.md)）の項目を指す。
- 実装中に判断が変わった場合は、この README と「設計判断の記録」節を更新すること。開発はユーザーの Mac 上で行い、Go は Docker コンテナの中で動かす（§14.2）。作業ルールは [CLAUDE.md](CLAUDE.md)。ライセンスは MIT（§17）。

---

## 目次

1. [背景](#1-背景)
2. [解決したい課題](#2-解決したい課題)
3. [コンセプト](#3-コンセプト)
4. [アーキテクチャ](#4-アーキテクチャ)
5. [設定](#5-設定)
6. [ライフサイクル](#6-ライフサイクル)
7. [セキュリティ](#7-セキュリティ)
8. [CLI 案](#8-cli-案)
9. [スコープ](#9-スコープ)
10. [設計判断の記録](#10-設計判断の記録)
11. [未決事項・要調査](#11-未決事項要調査)
12. [実装計画](#12-実装計画)
13. [既存リポジトリからの移行](#13-既存リポジトリからの移行)
14. [開発・配布](#14-開発配布)
15. [実装担当セッションへの申し送り](#15-実装担当セッションへの申し送り)
16. [参考](#16-参考)
17. [ライセンス](#17-ライセンス)

---

## 1. 背景

### 1.1 github-op-integrated の散在

GitHub の collaboration 操作（PR / issue / review comment / CI の read）を agent から行うため、自作の MCP wrapper `github-op-integrated` を各リポジトリの `.agents/mcp/github-op-integrated/` に置いて使ってきた。目的は「操作ごとに `gh` を呼んで 1Password の承認ダイアログが出る」状況を減らすこと。

中身は、1Password CLI（`op run --env-file`）で PAT を解決し、公式の `ghcr.io/github/github-mcp-server` を Docker の stdio で起動する bash script である。

コピーして使い回すうちに、リポジトリごとに個別の改善が入り、次の状態になった（2026-11-27 時点の調査）。

| repo | 世代 | 作成 | 最終更新 | CI read tool | config の置き場 |
|---|---|---|---|---|---|
| asahimaru | 1 | 2026-05-19（元祖） | 2026-06-03 | なし | `.agents/mcp/github-op-integrated/github.env` |
| seeos | 1 | 2026-05-19（asahimaru からコピー） | 2026-06-03 | なし | 同上 |
| slapex | 2 | 2026-06-02 | 2026-09-24 | あり | `.config/github-op-integrated.conf` |
| bizdate | 2 | 2026-09-06（slapex からコピー） | 2026-09-13 | あり | 同上 |

- wrapper script は、asahimaru と seeos、slapex と bizdate がそれぞれバイト単位で同一。
- 最も新しく充実しているのは slapex。README に tool allowlist の方針、Docker image tag の固定、remote MCP との関係、cloud session の注記がある。
- slapex にない個別の改善が2つある。
  - **bizdate:** README のトラブルシュート表。1Password の承認 timeout の読み分けが詳しく、`Contents: write` を付与しない理由も書かれている。
  - **asahimaru（未マージの `support-antigravity` branch）:** GUI host や非対話環境で `op` / `docker` が PATH から見つからない問題への対策として、wrapper で `PATH="/opt/homebrew/bin:/usr/local/bin:$PATH"` を補う修正。

### 1.2 第2世代で入った「実装と config の分離」

slapex の decision log `0023-project-mcp-config.md`（2026-06-04）で次を決めている。

- `.cursor/mcp.json`、repo root の `.mcp.json`、`.codex/config.toml` は、secret を含まない project MCP 設定として git 管理する。
- secret reference（`op://...`）と allowlist は、project root の `.config/<server-name>.conf` に置く（gitignore）。template は `.conf.example` としてコミットする。
- wrapper は起動方式の差異を吸収する役割に留め、tool 別の設定の責務を持たない。

つまり「実装は共通、config は各リポジトリ」という思想はすでにあった。ただし wrapper はまだ各リポジトリにコピーされ、`$SCRIPT_DIR/../../..` で repo root を求めるため、リポジトリ内に置かれることが前提になっている。分離は半分しか終わっていない。

## 2. 解決したい課題

1. **実装の散在:** 改善が個別のリポジトリにしか入らず、どれが最新かを調べないとわからない。
2. **セッションごとの起動:** stdio MCP server はセッションごとに起動するため、セッションを開くたびに `op run` が走り、1Password の承認が求められる。
3. **リポジトリごとの分離:** リポジトリごとに権限を絞った fine-grained PAT を使う方針なので、リポジトリが違えば別の token、別の server であるべき。
4. **再利用性:** 同じ仕組み（リポジトリ単位で常駐・共有し、secret を注入する）は GitHub 以外の MCP server にも使えるはず。

## 3. コンセプト

### 3.1 一言で

> MCP host からは普通の stdio MCP server に見える薄い **relay** と、`(リポジトリ, server 名)` ごとに1つだけ常駐する **hub** に分ける（正確には、同じ state home の中で、server 定義の内容も含めた key ごと。§6.1）。hub が secret を一度だけ解決して保持し、upstream の MCP server へ中継する。

### 3.2 原則

- **実装は1か所、config は各リポジトリ。** 実装は `mcp-repo-relay` という単一の Go バイナリとして配布する。各リポジトリには `.config/mcp-repo-relay/<name>.toml` と、MCP host の起動定義だけを置く。
- **登録はプロジェクト単位のまま。** user 全体の設定ではなく、各リポジトリにコミットした `.mcp.json` などから `mcp-repo-relay <name>` を呼ぶ。
- **共有の単位は `(repo root, server 名)`。** 同じ組なら複数セッションで hub を共有する。どちらかが違えば別の hub になる。正確には、server 定義のファイルの内容も key に入るので、内容が違えば別の hub になる。同じ key でも、state dir の置き場所（`XDG_STATE_HOME` か `HOME`）が違うセッションどうしは、lock も hub も共有しない（§6.1）。
- **server ごとに別プロセス。** 1リポジトリの全 server を1プロセスに束ねる gateway 型にはしない（理由は §10）。
- **汎用ツールとして作る。** GitHub 用の設定はプリセットやサンプルとして同梱する。
- **失敗したら止まる（fail-loud）。** config がない、`op` がない、承認されない、といった場合は明確なメッセージを出して止まる。勝手に別の手段へ切り替えない。

### 3.3 用語

| 用語 | 意味 |
|---|---|
| **MCP host** | Claude Code / Codex / Cursor など、MCP client として server を起動・接続する側 |
| **relay** | `mcp-repo-relay <name>` として MCP host から stdio で起動される薄いプロセス。セッションごとに1つ |
| **hub** | `(repo root, server 名)` ごとに（正確には key と state dir ごとに）1つ常駐するプロセス（同じバイナリの内部 subcommand）。secret を保持し、upstream へ中継する |
| **upstream** | 実際の MCP server（例: github-mcp-server の HTTP モード） |
| **key** | hub を識別する値。`hash(repo root + server 名 + config の内容)` |
| **state dir** | key ごとの hub の lock、log、socket と、relay の記録を置く場所。例: `~/.local/state/mcp-repo-relay/<key>/`（§6.1） |

## 4. アーキテクチャ

### 4.1 全体図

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

### 4.2 各コンポーネントの責務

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
    - 1件の本文の上限は 64 MiB。超えると、hub は upstream に渡さずに、413 と `X-Relay-Error: request_too_large`（JSON の本文の `code` も同じ）を返し、その接続を閉じる。`Content-Length` で超えると分かるときは、本文を読む前に断る。ただし、そのとき本文を送り続けているクライアントは、413 を読む前に書き込みのエラー（`broken pipe`）を受けることが多い（Go の `http.Transport` で、新しい接続ごとに 10 回中 8 回。chunked の本文では 413 が届いた。これは PR #30 のレビューの測定の条件での結果で、その条件（keep-alive を切った形だったか）は確かめられていない。keep-alive のままの別の調査（`docs/investigation/m1-hub-entry-refusals.md`）では 413 が届いた。§12 の M2）。ふつうの relay は、64 MiB を超える本文を、送る前に自分で断る（§12 の M2）。64 MiB 以下の本文は upstream に渡り、upstream 自身の上限を超えていれば、upstream の 413 が印なしで返る（github-mcp-server は 5 MiB）。
    - 本文を読めなかったとき（壊れた chunked）は、upstream を呼ばずに 400 と `X-Relay-Error: bad_request` を返す。
    - 応答は、届いた順にそのまま流す（SSE を溜めない）。
- 最後にリクエストを受けた時刻と、応答中のリクエストの数を追跡し、`idle_timeout` の後に upstream ごと終了する（§6.3。M3 で入った。PR #75）。
- 構造化ログ（slog の text の形）を stderr に書く。relay が起動した hub では、relay が hub の stdout と stderr を state dir の `hub.log` に向ける（§6.2）。

**upstream**

- v1 は HTTP（Streamable HTTP）で話せる MCP server に限る。
- github-mcp-server は HTTP server モードを持ち、token を request ごとの `Authorization` ヘッダだけで受け取る（v2.3.0 で確認済み。§11-1）。upstream 自身は secret を持たず、hub が注入する。

### 4.3 起動シーケンス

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

### 4.4 MCP セッションの扱い

- MCP の Streamable HTTP では、upstream がクライアントごとに `Mcp-Session-Id` を払い出すことがある。relay 1つが MCP クライアント1つに当たる。
- hub は `Mcp-Session-Id` を素通しする。セッションを混ぜたり付け替えたりはしない。relay は、`initialize` の応答の `Mcp-Session-Id` を覚えて以後のリクエストに付ける。`Mcp-Session-Id` を付けて送ったリクエストに印のない 404 が返ったら（upstream が session を終えた）、relay はその要求に error を返して、終了コード 3 で終わる。session を持つ relay は、運転中に hub を失っても、hub を起動し直さない（新しい upstream はその session を知らない。§6.3）。
- **github-mcp-server（v2.3.0）は stateless** で、`Mcp-Session-Id` を発行せず、受け取っても無視する（§11-1）。そのため hub は、`Mcp-Session-Id` をクライアント数や idle の判定に使わない。idle は最終リクエスト時刻で判定する（§6.3）。
- 1つの upstream に複数のクライアントが同時につながる。upstream が HTTP モードで複数クライアントに対応していることが前提。github-mcp-server では、ヘッダの違う 30 クライアントを並列に走らせても設定が混ざらないことを確認した（§11-1）。

## 5. 設定

### 5.1 MCP host 側（各リポジトリにコミット、secret なし）

**Claude Code: `.mcp.json`**

```json
{
  "mcpServers": {
    "github": { "command": "mcp-repo-relay", "args": ["github"] }
  }
}
```

**Codex: `.codex/config.toml`**

```toml
[mcp_servers.github]
command = "mcp-repo-relay"
args = ["github"]
```

**Cursor: `.cursor/mcp.json`**

```json
{
  "mcpServers": {
    "github": { "type": "stdio", "command": "mcp-repo-relay", "args": ["github"] }
  }
}
```

- Cursor の `type: "stdio"` は、Cursor のドキュメントが stdio の server に必須としているので、書いておく（2026-12-06 の host の確認では、Cursor（IDE）3.33.23 と cursor-agent 2026.12.04-3564be9 は、`type` がなくても起動した。手順書 [docs/host-protocol-probe.md](docs/host-protocol-probe.md) の §6）。
- 絶対パスを書かない。`mcp-repo-relay` は PATH から解決する（Homebrew で入れると、Homebrew の bin に link される。ソースから作ったときは、`scripts/build-darwin.sh` が作る `bin/mcp-repo-relay` を、host の PATH から見つかる場所に置く必要がある）。
- GUI 経由で起動された host は PATH が狭いことがある。relay と hub は `/opt/homebrew/bin` と `/usr/local/bin` を PATH に補う（asahimaru の改善を取り込む。M3 で入った。PR #73。自動テストで確かめた。本物の GUI の host で補完が効くところは、まだ測っていない。M4 で試した Cursor は、`docker` と `op` の見つかる PATH を渡したので、補完が要らなかった。D112）。**補うフォルダは PATH の末尾に足す。** すでに PATH にあるものを優先し、既存の要素より前には置かない（D20）。
  - 足す順番は `/opt/homebrew/bin`、`/usr/local/bin`。すでに PATH にあるフォルダは足さない（重複させない。綴りが完全に同じものを同じとみなす）。PATH がない環境で、足すフォルダもないときは、PATH はないまま。
  - 補うのは、cli の入口（relay、hub、運用コマンド）で1回だけ組み立てる環境の PATH。その環境で `op`、`docker`、`git`、`exec` 方式の upstream を探し、子に渡す。自分のプロセスの環境（`os.Setenv`）は書き換えず、利用者のシェルや host の環境も変えない。relay が補った環境を hub に渡すので、relay が起動した hub の補完は何も足さない。hub は、足したときだけ、ログに `added directories at the end of PATH` の1行を出す（欄は `added`）。relay は行を出さない（D92）。
  - 補うフォルダは、`internal/cli` の unexported な変数 `completeDirs` で、テストが差し替える（§14.1）。op のモックを置かないテスト（`op` が見つからない場合の確認など）が、Mac で本物の `op` に届かないようにするため。
  - 注意: GUI 経由の狭い PATH では、`/usr/bin` にもあるコマンド（`git` など）は system のものが先に見つかる。ターミナルから起動したとき（Homebrew のフォルダが PATH の前のほうにある）とは、解決先が変わりうる。hub は共有なので、どの host が先に hub を起動したかで変わる。開発に使っている Mac では、`op` と `docker` は `/usr/bin` になく、この影響を受けない（PR #4 の再レビューでの確認。ほかの環境は確かめていない）。
  - hub は、PATH の空の要素と、絶対パスでない要素を、子プロセス（`op`、`docker`、`exec` 方式の upstream）の実行ファイルの解決に使わず、子に渡す PATH からも除く。除いたときは、hub のログに、何を除いたかを1行出す（D29）。
  - `exec` 方式で `[inject.env]` に `PATH` を書いた場合も、子に渡す前に同じ要素を除く。このときログには、除いた要素の数だけを出す（D38）。`command` の解決は hub の PATH で行うので、この場合は、解決に使う PATH と子が見る PATH が違う。相対の PATH に頼る upstream には、`[inject.env]` の `PATH` に、要るフォルダを絶対パスで書く。

**host ごとの注意**（2026-12-06 の host の確認の結果。手順書 [docs/host-protocol-probe.md](docs/host-protocol-probe.md) の §6 と、設計メモ [docs/design/m2-relay.md](docs/design/m2-relay.md) の §10.4。確かめた版は Claude Code 2.1.337、Codex 0.174.0、Cursor（IDE）3.33.23、cursor-agent 2026.12.04-3564be9）

- **起動の待ち:** relay は、hub が ready になるまで、既定で 140 秒（docker）か 131 秒（exec）を予算に待つ（1Password の承認待ちを含む。1回の起動の待ちごとの予算で、この relay が自分で hub を起動するときに取り直す。§6.2）。host がそれより短く打ち切ると、relay は終わるが、hub は起動を続け、次に起動された relay がそれを使う（hub は二重に起動されない。D62）。
  - Codex は、server の起動を既定で 10 秒しか待たない（`startup_timeout_sec`。Codex のドキュメント）。`.codex/config.toml` の `startup_timeout_sec` を 150 以上にする。キーを書く位置（server ごとの `[mcp_servers.<name>]` の中か）は、ドキュメントで確かめていない（[Codex MCP 設定](https://developers.openai.com/codex/mcp)）。
  - Claude Code と Cursor が、どこで打ち切るかは、まだ測っていない（手順書のフラグの回。M4 では行わないと決めた。D109）。
- **cwd:** relay は cwd から repo root を求める。repo root で開いたときは、4つの host とも、relay の cwd がそのフォルダだった（2026-12-06 と、M4 の 2026-12-23 の確認）。サブフォルダや worktree から開いたときは、まだ確かめていない（§11-2。M4 では行わないと決めた。D109）。
- **運転中に relay が終わったとき**（hub の起動し直しの上限に当たった、session を失った、など。§6.3）。host か利用者が server を起動し直すと、hub がいなければ、新しい relay が hub を起動し、そのたびに secret を解決し直す（`op://` の参照があれば、1Password の承認が出うる。新しい relay の最初の起動は、起動し直しの上限に数えない。§6.3）。
  - Claude Code 2.1.337 は、SIGTERM でも SIGKILL でも、終わった server を自動では起動し直さなかった（見ていた間: SIGTERM の後の約 10 分、SIGKILL の後の約 4 分）。`/mcp` に failed（SIGTERM）か disconnected（SIGKILL）と出るので、`/mcp` でその server を選んで reconnect する。
  - Cursor（IDE）3.33.23 は、SIGTERM でも SIGKILL でも、終わった server を、300 秒後に自動で起動し直した（利用者の操作は要らなかった。その間は「Needs Attention」と出る）。繰り返すかは、まだ確かめていない。
  - Codex 0.174.0 は、server を、tool の一覧を取るためだけに短く起動して閉じることがある（relay も短く起動され、すぐ stdin の終わりを受けうる）。終わった server の戻し方は、起動のしかたで分かれた。server を動かし続ける形では、SIGTERM の 4.8 秒後に、その server だけを起動し、握手と `tools/list` の後、約 2 秒で閉じた（動き続ける形には戻らなかった）。tool を呼んで起動した形では、SIGTERM の後 60 秒の間は起動せず、`/mcp` は failed だった。tool を呼ぶと起動し直すか、SIGKILL の後は、まだ確かめていない。
  - 上は、手で server を止めた回の結果。relay が自分で終わる形での確認は、まだ行っていない。
- **環境:** state dir の置き場所は、relay が host から受け取った環境の `XDG_STATE_HOME`（なければ `HOME`）で決まる（§6.1）。host によっては、決まった少数の環境変数しか渡さない（Codex と cursor-agent）ので、シェルで設定した `XDG_STATE_HOME` が relay に届かないことがある（§6.1 の注意）。

### 5.2 server 定義（各リポジトリ）

```
<repo root>/.config/mcp-repo-relay/
├── github.toml.example   # コミット: 雛形（op:// の placeholder と allowlist）
├── github.toml           # gitignore: 実際の op:// reference
├── slack.toml.example
└── slack.toml
```

- server 名（`<name>.toml` の `<name>`。host の設定の `args` にも書く）は、`[A-Za-z0-9][A-Za-z0-9_.-]{0,62}` の形にする。
- **予約名**（server 名にできない。大文字小文字は区別して比べる）: サブコマンドの名前（`ps`、`stop`、`logs`、`doctor`、`init`、`hub`、`version`、`help`）と、将来の候補（`run`、`relay`、`status`）（D65）。`mcp-repo-relay stop` は `stop` サブコマンドになるので、予約名の `.toml` を置いても relay からは使えない。

`github.toml` の例（GitHub のプリセット。注記つきの雛形 `github.toml.example` は、`mcp-repo-relay init github` が書き出す。§8）:

```toml
# mcp-repo-relay server 定義: github
# raw token は書かない。secret は op:// reference で書く。

[upstream]
kind       = "docker"
image      = "ghcr.io/github/github-mcp-server@sha256:f8ee4dedc7d5c8cb32854ab91cc92a31c55a8a5510708cf8742e9f9427588ca6" # v2.3.0（D13）
args       = ["http"]     # 絞り込みのフラグや env は付けない
port       = 8082
ready_path = "/.well-known/oauth-protected-resource"

[secrets]
# hub 起動時に一度だけ解決し、hub のメモリにのみ保持する
GITHUB_TOKEN = "op://<VAULT>/<ITEM>/<FIELD>"

[inject.headers]
# upstream へのリクエストに hub が付与するヘッダ。${secrets.X} で secret を参照
"Authorization" = "Bearer ${secrets.GITHUB_TOKEN}"
"X-MCP-Tools"   = "list_pull_requests,search_pull_requests,pull_request_read,create_pull_request,update_pull_request,issue_read,list_issues,search_issues,issue_write,add_issue_comment,add_reply_to_pull_request_comment,pull_request_review_write,add_comment_to_pending_review,actions_get,actions_list,get_job_logs"
# "X-MCP-Readonly" = "true"
# X-MCP-Toolsets は書かない（X-MCP-Tools との和集合になる。§11-1）

# [inject.env]
# upstream のプロセス（コンテナ）に渡す環境変数。secret を env で渡す必要がある upstream 用
# GITHUB_HOST = "github.example.com"

# exec の例（[upstream] だけ）
# kind    = "exec"
# command = "github-mcp-server"
# args    = ["http", "--listen-host", "127.0.0.1", "--port", "${port}"]
```

**キー**

| キー | 型 | 既定値 | 検証 |
|---|---|---|---|
| `upstream.kind` | string | 必須 | `"docker"` か `"exec"` |
| `upstream.image` | string | docker で必須 | exec では書けない。空でない。空白（Unicode の空白）を含まない。`-` で始まらない。NUL を含まない（D35） |
| `upstream.command` | string | exec で必須 | docker では書けない。空でない。`/` を含まない名前（PATH で探す）か、絶対パス。相対パスは書けない（D24）。NUL を含まない（D35） |
| `upstream.args` | string の配列 | `[]` | placeholder は `${port}` だけ使える。各要素に NUL を含まない（D35） |
| `upstream.port` | integer | docker で必須 | コンテナの中の listen port（1〜65535）。exec では書けない |
| `upstream.path` | string | `"/mcp"` | `/` で始まる。`?`、`#`、空白、制御文字を含まない。`%` を含まない（D36） |
| `upstream.ready_path` | string | なし | `path` と同じ。あれば、このパスへの `GET` が 200 を返したら ready。なければ、`path` への `GET` に HTTP の応答が返れば（ステータスを問わない）ready |
| `upstream.ready_timeout` | string（duration） | `"30s"` | 1s〜5m |
| `secrets.<NAME>` | string | - | NAME は `[A-Za-z_][A-Za-z0-9_]*`。値は `op://` か `env:` で始まる参照。どこからも参照されない secret はエラー |
| `inject.headers.<Name>` | string | - | Name は HTTP のヘッダ名として正しい形。大文字小文字を無視して重複しない。下の予約名は書けない。値の固定の部分に制御文字を含まない |
| `inject.env.<NAME>` | string | - | NAME は `[A-Za-z_][A-Za-z0-9_]*`。値に NUL を含まない。docker では `PATH`、`HOME`、`DOCKER_` で始まる名前は書けない（D24）。exec では `PATH` も書ける（子に渡す前に、空の要素と相対の要素を除く。§5.1、D38） |
| `lifecycle.idle_timeout` | string（duration） | `"30m"` | 正の値。idle の判定（§6.3）に使う。数分より短い値は勧めない（idle の後の起動し直しも、起動し直しの上限（§6.3）に数えるので、上限に当たりうる） |

- 未知のキーと table はエラー。型は厳密に見る（`"X-MCP-Readonly" = true` はエラーで、`"true"` と引用符で書くよう案内する）。
- `image`、`command`、`args` の NUL は、起動のとき（secret の解決と 1Password の承認の後）ではなく、config を読んだときに断る（D35）。
- `path` と `ready_path` には、v1 では `%` を書けない（D36）。percent-encoding が要る upstream が出てきたら、そのとき意味を決めて緩める。
- **予約名**（`[inject.headers]` に書けない。大文字小文字を無視）: `Host`、`Content-Length`、`Content-Type`、`Content-Encoding`、`Accept`、`Accept-Encoding`、`Expect`、`Last-Event-ID`、`Connection`、`Transfer-Encoding`、`Upgrade`、`TE`、`Trailer`、`Keep-Alive`、`Proxy-` で始まるもの、`Mcp-` で始まるもの、`X-Relay-Error`。クライアントか hub が決めるヘッダなので、注入と混ぜない。`Accept-Encoding` を注入すると、圧縮された応答が relay に届く。

**placeholder**

placeholder は `${secrets.<NAME>}` と `${port}` だけ。`$$` は `$` 1文字。それ以外の `${...}` と、閉じていない `${` はエラー。後ろが `{` でも `$` でもない単独の `$` は、そのままの文字。展開は1回だけで、展開した後の値をもう一度走査しない。`[secrets]` にない名前を指す placeholder はエラー。展開は hub の中の文字列置換だけで、テンプレート言語は入れない。

| 場所 | `${secrets.X}` | `${port}` |
|---|---|---|
| `inject.headers` の値 | 可 | 不可 |
| `inject.env` の値 | 可 | 可 |
| `upstream.args` | 不可（コマンドライン引数に secret を出さない。§7） | 可 |

- `${port}` は「upstream が listen すべき port」。exec では hub が選んだ port、docker では `upstream.port` の値。exec で `args` にも `[inject.env]` にも `${port}` がなければエラー（upstream に port を伝える手段がない）。
- docker では、hub が公開するコンテナの port も `upstream.port`。hub は `args` を読まない（フラグの名前を知らない）ので、`args` で upstream の port を指定するなら、`--port ${port}` のように `${port}` で書き、`upstream.port` と揃える。食い違うと、upstream は公開していない port で listen し、ready にならないまま `ready_timeout` で失敗する見込み（本物の Docker では確かめていない。[docs/manual-test.md](docs/manual-test.md) の #30 は、M4 では行わなかった。D101）。そのとき hub は、`upstream.port` と `ready_timeout` を確かめるよう案内する（D49）。

**そのほかの決まり**

- allowlist の方針（`merge_pull_request`、push 系、`create_release`、`actions_run_trigger`、repository / secrets 設定を除外）は、slapex の `github-op-integrated` README の「tool allowlist の方針」をそのまま引き継ぐ。プリセットの example に注記として残す。
- `kind = "exec"` の場合、hub は `127.0.0.1` の空いている port を選び、`${port}` で upstream に渡す。github-mcp-server なら `args = ["http", "--listen-host", "127.0.0.1", "--port", "${port}"]` になる（`--listen-host 127.0.0.1` は必須。省くと全インターフェイスに bind し、hub の確認に断られる）。`command` は、`/` を含まない名前（hub の PATH で探す）か絶対パスで書く。
- `kind = "exec"` の upstream は、次の規則を守る（D55、D59）: `127.0.0.1` ちょうどで listen する（`0.0.0.0`、`[::]`、`localhost` は不可）。port の共有（`SO_REUSEPORT`）を立てない（ready の後に立てることも含む）。hub が起動した process group の中で listen する（子自身か、group を出ない子孫。daemon になって group を出るものは不可）。hub は、ready のときと、upstream への接続を新しく張るたびに（張る前と張った後に）確かめる。守らない upstream は、起動のとき（終了コード 2）か運転中（終了コード 3）に断られる（§7 の「exec 方式の port」、§8）。hub は `args` を読まないので、config を読む時点では確かめられない。
- `kind = "exec"` の upstream に渡る環境変数は、hub の環境の `PATH`、`HOME`、`TMPDIR`、`USER`、`LANG` と、`[inject.env]` だけ（同じ名前は `[inject.env]` が勝つ。D27）。hub の環境は継がないので、upstream が必要とするほかの変数（proxy の設定など）は、`[inject.env]` に書く。`[inject.env]` に `PATH` を書いた場合も、空の要素と相対の要素は、子に渡す前に除かれる（§5.1、D38）。
- `kind = "docker"` の `[inject.env]` には、`PATH`、`HOME`、`DOCKER_` で始まる名前を書けない（D24）。`[inject.env]` は `docker run` のプロセスの環境に重ねて `-e NAME` で渡すので、これらの名前は docker コマンド自身の接続先や設定も変えてしまう。そのため、コンテナの `PATH` と `HOME` は config から設定できない。
- 未知のキーと、どこからも参照されない secret はエラーにする（fail-loud。打ち間違いを黙って無視しない）。
- エラーメッセージ（英語）は、問題をすべて並べる。形は `<file>: <key>: <message>`（構文エラーは `<file>:<line>: invalid TOML syntax`）。**値は出さない**（TOML parser の文言も出さない。D32）。キーの名前は出る（キーの名前は secret として扱わない。§7）。`[secrets]` の値が参照の形でないときも、値を出さずに、`op://` か `env:` の参照を書くよう案内する。
- **token は `[secrets]` の参照（`op://`、`env:`）で渡し、`[inject.headers]` や `[inject.env]` の値、`args` に直接書かない**（直接書くのは誤った使い方。§7）。
- upstream は、絞り込みの env やフラグを付けずに起動する。tool の絞り込みは `[inject.headers]` だけで行う。起動時の設定と混ぜると、tool が黙って減ったり増えたりする。GitHub プリセットでは `X-MCP-Toolsets` を注入しない（`X-MCP-Tools` との和集合になり、allowlist にない write tool が混ざる。§11-1）。

### 5.3 secret の解決

- v1 の secret provider は **1Password CLI** のみ。hub の起動時に、`op read --no-newline <ref>` を reference ごとに、名前順に直列で呼んで解決する（D23）。失敗した呼び出しが失敗した参照なので、`op` の文言を読まずに、どの参照かを特定できる。参照が1つの定義（GitHub のプリセット）では、承認ダイアログが hub の起動時に1回だけ出ることを、本物の `op` で確かめた（2026-12-23。[docs/results/m4.md](docs/results/m4.md) の §6.4、§10.2）。参照が2つ以上のときに何回出るかは、確かめていない。
  - **切り替える条件:** 続けて読むと承認が複数回求められると分かったら（[docs/manual-test.md](docs/manual-test.md) の #12。M4 では行わなかった。D100）、`op inject` で一括して解決する形に切り替える。変わるのは `op` provider の中と op のモックだけ（provider は参照をまとめて受け取る）。
  - **承認より前に、直せる誤りをすべて出す。** 解決の前に全部の参照の形を確かめ、`env:` の変数が未設定か空なら、`op` を呼ぶ前に（承認ダイアログより前に）エラーにする。
  - `op` が失敗したとき（終了コードが 0 でない）は、`op` の stderr の最後の1行を、エラーとは別の行で hub のログに出す（表示専用。エラーの文言には入れない）。hub は `op` の文言で分岐しない。この行には、形の正しい `op://` の参照が出うる（参照は secret ではない。D39）。
  - **注意: `op` が失敗したときの relay の stderr と `hub.log` には、`op://` の参照（secret の値ではなく、vault と item の名前を含む）が出うる。人に見せる前に確かめる**（relay は、起動の失敗のとき、hub が自分で書いた行を `hub.log` から写す。§6.2。既定の `logs` は、この行の `detail` の欄を落とす。§8）。
  - 解決の全体の上限は 90 秒（D31）。
- テストでは、本物の `op` の代わりに **op のモック**（§14.3）を PATH の先頭に置く。これで本番と同じ `op` provider のコードをそのまま通せる。
- 補助として **`env` provider**（`env:VAR_NAME` で hub の環境変数を読む）も用意する。`op` 自体を使わない単体テストや、1Password を使わない利用者向け。
- provider は interface で抽象化しておく。将来 macOS Keychain なども足せるようにする。

## 6. ライフサイクル

### 6.1 key と state dir

- `key = sha256(realpath(repo root) + "\0" + server 名 + "\0" + config ファイルの内容)` の先頭 16 桁の16進。
  - config の内容（読んだバイト列そのもの）を key に含めるので、`.toml` を編集すると（空白やコメントだけでも）、次の relay は別の hub を起動する。古い hub は idle timeout で消える。
  - 同じ key でも、state dir の置き場所（下の `XDG_STATE_HOME` か `HOME`）が違えば、lock も socket も別になり、hub を共有しない（下の「注意（host が渡す環境）」）。
- state dir は `${XDG_STATE_HOME:-~/.local/state}/mcp-repo-relay/<key>/`（`XDG_STATE_HOME` は絶対パスのときだけ使う）。relay が 0700 で作る。すでにあれば、自分の所有で、group と other のビットが 0 であることを確かめ、違えばエラーで止まる（chmod で直さない）。M2 で置くもの:
  - `hub.lock`: flock。relay が作って取り、hub に引き渡す（hub が終わるまで持つ）。lock が取れれば、この lock を引き継いだ hub は生きていない（D62。lock を持っている間も、relay は socket を確かめる）。取り合いになれば、ほかの relay か hub が持っている（§6.2 の 2）。lock のファイルを開けない、flock のエラー、などは取り合いではなく、エラー。**誰も消さない**（消すと、動いている hub がいるのに、次の relay が lock を取れてしまう）
  - `hub.log`: hub の stdout と stderr（relay が追記、0600 で開いて渡す）。回転はない。大きさは `ps` と `doctor` が出す。回転は、slapex の移行の最初の数日でログの量を測ってから決める（D78、D108）
  - `hub.sock`: unix socket（0600）。hub が作る。stale なら relay が消す
  - `socket-path`: socket を下の代わりの置き場所に置くときだけ、そのパスの記録
  - `start-failed`: hub の起動の失敗の記録（D63。§6.2）
  - `respawns`: 運転中の hub の起動し直しの時刻の記録（D64。§6.3）
  - M3 で足したもの（PR #76、#77。D95）。書くのは、`--state-dir` の確かめ（state dir、`hub.lock`、key。§8）を通って state dir と結びついた hub だけ（lock を持つ hub。relay は hub を起動するとき、いつも `--state-dir` を渡す。D93）。`--state-dir` なしで起動した hub（M2 の relay が起動した hub、ふつうに前景で動かした hub）と、config を読めなかった hub は書かない。`meta.json` と `leftovers` は、決まった項目だけを書き、secret を書かない（`[inject.*]` の値、`args`、`env:` の名前、config のパスも入れない）。`.rejected` は、読めなかったファイルを、そのまま脇に置いたもの（中身は、このプログラムが書いたものとは限らない）:
    - `meta.json`: いまの hub（か、最後の hub）の記録。hub の pid、起動時刻（`started`。UTC）、repo root、server 名、upstream の kind と状態（none、pending、running）、exec の子か docker の CLI の pid、docker のコンテナ名。hub が起動のたびに置き換え、終わっても消さない（`stop <name>` と `logs <name>` が、config を直した後の古い hub を、root と名前で選ぶのに使う）。
    - `leftovers`: 前の hub の upstream が none で終わらなかった（kill -9 など）ときの持ち越しの記録。次の hub が、`meta.json` を置き換える前に足す。最大 8 件で、あふれた古いものは落として数（`dropped`）だけを残す。
    - `meta.json.rejected` と `leftovers.rejected`: 起動のときに読めなかった、形の違った記録を、名前を変えて脇に置いたもの（中身は読まない。直近の1つだけ。D91）。
    - プログラムはどれも消さない。**手で消してよいのは `leftovers` だけ**（残りを片づけた後、その server を使う session がないときに。消すと `dropped` を含めて全部を片づけたことになる。D90）。`meta.json` は消さない（消す間に relay が hub を起動すると、新しい hub の記録を消しうる）。
    - `hub.pid` は作らない（hub の pid は `meta.json` と health の `pid` で読める）。M2 の relay は、health の応答（200 か 503、上限の長さの中の JSON）を hub の health の形として読めた後に、使える hub かを、HTTP の status と `status` と `key` で決める。形として読めない応答（`pid` が文字列、など）は使わない。
- unix socket のパス長制限（macOS は 103 バイト、Linux は 107 バイト）に注意する。`<state dir>/hub.sock` が収まらないとき（`HOME` か `XDG_STATE_HOME` が深い）は、socket だけを `<TMPDIR か /tmp>/mcp-repo-relay-<uid>/<hash>.sock` に置く（`<hash>` は state dir のパスの hash の先頭 16 桁の16進。D72、D75）。フォルダは relay が 0700 で作り、symlink でなく、自分の所有で、ほかのユーザーから見えないことを確かめる（ほかのユーザーが先に作っていれば、エラーで止まる）。選んだパスは state dir の `socket-path` に記録し、ほかの relay は自分の `TMPDIR` から計算せずに、この記録を読む（host ごとに `TMPDIR` が違っても、同じ socket を使う）。それでも収まらなければ、`XDG_STATE_HOME` か `TMPDIR` を短くするよう案内して、終了コード 1。hub は socket の親フォルダが自分の所有で、ほかのユーザーから見えないことを求める（§7 の「socket の親フォルダ」、D33）。macOS の `$TMPDIR` は利用者ごとの 0700 のフォルダだが、Linux で `TMPDIR` が未設定なら一時フォルダは `/tmp`（1777）になり、その直下には置かない（`/tmp/mcp-repo-relay-<uid>/` の中に置く）。
- **注意（host が渡す環境）:** state dir の置き場所は、relay が host から受け取った環境の `XDG_STATE_HOME`（なければ `HOME`）で決まる。Codex と cursor-agent は、決まった少数の環境変数（`HOME`、`PATH`、`TMPDIR` など）しか server に渡さない（2026-12-06 の host の確認。§5.1）。そのため、利用者がシェルで `XDG_STATE_HOME` を設定していると、その host から起動した relay には届かず、state dir が host ごとに分かれうる（渡した変数の一覧からの読みで、`XDG_STATE_HOME` を設定した環境では測っていない）。分かれると、同じリポジトリと server 名でも hub が2つ起動され、secret もそれぞれが解決する（`op://` の参照があれば、1Password の承認が二重に出うる。壊れはしない）。`HOME` と `TMPDIR` は、確かめた4つの host で、ターミナルと同じだった。state dir の決め方は変えない（2026-12-06 のオーケストレーターの判断。設計メモ §10.4、§16）。

### 6.2 起動と再利用

relay は、hub を使えるようになるまで、次を 100ms おきに繰り返す（設計メモ [docs/design/m2-relay.md](docs/design/m2-relay.md) の §5）。

1. 既知の socket（`hub.sock` か、`socket-path` の記録の先）に health check（`GET /_relay/health`）を試す。hub は、200 と `"status":"ok"` を含む JSON を返す。停止の途中なら 503 と `"stopping"`、upstream が終わった後なら 503 と `"upstream_exited"` を返す（止まる途中では `stopping` が先）。hub は、secret を解決し、upstream の ready を一度確かめてから、socket で listen を始める。listen している間も、止まる途中や upstream が終わった後は 503 を返す。
   - 下の2つは、応答を hub の health の形として読めた（200 か 503 で、上限の長さの中の、形の正しい JSON）ときだけ当てはめる。読めない応答は、使える hub ではない（何かがいるので、stale とも見なさない）。
   - 200、`ok`、自分の key（health の `key`）なら、その hub を使う（再利用）。
   - 別の key の hub（か、key のない hub）が答えたら、何も消さずに終了コード 1 で止まる。
2. `hub.lock` を `LOCK_NB` で取る。**取り合いになったら、ほかの relay か hub が持っている**（起動中か、動いているか、止まる途中の hub、hub を起動しようとしている relay、起動の失敗を記録している relay）。起動せずに 1 に戻って待つ（stderr に `waiting for the hub for "<name>" that another session is starting` を1回出す）。lock を取ること自体のエラー（ファイルを開けない、など）は、待たずに終了コード 1。
3. 取れたら、この lock を引き継いだ hub は生きていない。lock を持ったまま:
   - `start-failed` の記録が、自分が待ち始めた時刻か、それより後のものなら、別のセッションが起動した hub が失敗したので、起動せずに失敗で終わる（記録の hub の終了コードが 1 なら終了コード 1、ほかは 2。D63）。記録を読めない、または relay が書く形でなければ、起動せずに終了コード 1。
   - health をもう一度見て、使える hub がいれば、lock を放してそれを使う。
   - 運転中の起動し直しなら、起動してよいかを確かめる（§6.3）。
   - stale な socket を消す（socket の種類のファイルだけを消す。何かが答えれば、消さずに止まる）。
4. stderr に `starting the hub for "<name>"; 1Password may ask for approval (waiting up to <N>s)` を出し（relay は hub がどの段にいるかを知らず、secret に `op://` があるかも見ないので、「出うる」と書く）、hub を spawn する（`<relay 自身の実行ファイル> hub --config <path> --config-stdin --config-sha256 <hex> --name <name> --key <key> --socket <path> --lock-fd 3 --state-dir <state dir>`。§8。`--state-dir` は M3 で足した。D93）。spawn できなければ（実行ファイルが分からない、`hub.log` を開けない、起動の失敗など）、終了コード 1。
   - `setsid` で detach する（新しい session の leader で、制御端末を持たない。relay が終わっても動き続ける）。cwd は repo root、環境は relay が受け取った環境のまま（例外は2つ: PATH の補完（§5.1）と、repo root に揃える `PWD`（D110））。
   - `hub.lock` の lock を fd 3 で hub に引き渡す。hub は、子を起動する前に fd 3 に close-on-exec を立て、終わるまで持つ（D62）。relay の stdin と stdout（host との pipe）は、hub に継がれない。
   - hub の stdin は pipe で、relay は、key の計算に使った config の内容を書いて閉じる。hub は、`--config-sha256` と照らし合わせ、違えば何も起動せずに終了コード 1 で終わる（D68）。
   - hub の stdout と stderr は `hub.log`（追記）。relay が先に終わっても、hub のログは失われず、読まれずに詰まることもない。
5. hub が ready になるまで待つ。ready になったら、`start-failed` を消し（消せなければ stderr に警告を出すだけ）、自分の lock の fd を閉じる（lock は hub が持ち続ける）。
   - **待つ時間は、docker の `image inspect`（最大 10 秒）+ secret の解決の上限（90 秒。D31）+ 2×`KillGrace` + 1 秒（期限切れの後、`op` を止めて戻るまでの最悪。`KillGrace` は `op` に SIGTERM を送ってから SIGKILL までの猶予で 2 秒なので、約 5 秒）+ `ready_timeout` より長くする。** hub の側の見積もり（`hub.StartBudget`）は、既定値の docker で 10 + 90 + 5 + 30 = 135 秒、exec で `image inspect` の代わりに持ち主の確認の 1 秒を足して 126 秒。relay は、これに hub のプロセスの起動、config の読み込み、socket の listen の分の 5 秒を足して、既定で docker は 140 秒、exec は 131 秒を予算にする（以前の例の 120 秒では足りない）。予算は1回の起動の待ちごとのもので、待ち始めた時刻から数え、この relay が自分で hub を spawn したときに、その時刻から取り直す。
   - docker の upstream では、hub は image が手元にあるかを、secret の解決より前に確かめる（D25）。image がなければ、1Password の承認を求めずに失敗し、`docker pull <image>` を案内する（Docker が動いていないときも、同じ失敗になる。案内は「image が手元にないか、Docker が動いていない」）。
   - 待っている間も stdin を読む。読んだ行は、hub を待つ行の待ち行列（1,024 行、合わせて 64 MiB まで）に収まるときに扱い、自分で答える行（`server/discover` など）にはすぐ答え、hub に送る行は貯めて、hub につながってから順に送る。次の行が待ち行列に収まらなければ（64 MiB に達する前でも、残りにその行が収まらなければ）、自分で答える行でも、空きができるまで、答えを待つ（§4.2）。待っている間に stdin が閉じるか signal が来たら、**hub は止めずに**、relay だけが終わる（hub は起動を続け、次の relay がそれを使う）。
6. 起動に失敗したとき:
   - **hub が ready の前に終わった:** relay は、lock を持ったまま `start-failed` に hub の終わり方（終了コードか signal）を書き（書けなければ stderr に警告を出すだけ）、stale な socket を消し（何かが答えれば残す）、自分の fd を閉じる。`hub.log` のその回の分から、hub が自分で書いた WARN と ERROR の行と `mcp-repo-relay: ` で始まる行を、最大 50 行、16 KiB まで stderr に写し、`hub.log` のパスを出す（upstream の出力の行は写さない）。host が送った要求（ふつうは `initialize`）には JSON-RPC の error を返してから終わる。hub の終了コードが 1（config や前提の誤り。ふつうは何も起動していない。§8）なら relay も終了コード 1、ほかは 2（signal で終わった場合を含む。upstream かコンテナが残っているかもしれないことを案内するだけで、消さない。コンテナは `docker ps --filter label=mcp-repo-relay.key=<key>`）。
   - **待つ時間を超えた:** 自分が起動した hub に SIGTERM を1回送り、hub が止まるまでの待ちの予算の和（`hub.StopBudget`。期限のない待ちを除く。§8、D37）+ 2 秒まで終わりを待ち、`start-failed` に `timeout` を書いて、終了コード 2。SIGKILL は送らない。別のセッションが起動した hub を待っていたなら、signal を送らずに終了コード 2。
   - **同じ hub を待っていたほかの relay** は、lock を取ったときに `start-failed` を見て、その失敗の記録（待ち始めた時刻か、それより後のもの）をエラーなく読めれば、起動し直さずに、同じ対応（1 か 2）で終わる（D63）。そのため、hub の起動の試みは、1回の失敗につき、ふつうは1回で済む。ただし、次の場合は、待っていた relay がもう一度 hub を起動しうる: hub を起動した relay が、記録を書く前に死んだ。記録を書けなかった。記録の時刻を取ってから書き終えるまでの間に、ほかの relay が待ち始めた（設計メモ §5.8）。起動のたびに secret を解決するので、`op://` の参照があれば、そのたびに 1Password の承認が出うる。利用者は、直してから host で server を起動し直す。

hub が kill -9 されたときは、lock は kernel が放し（upstream も close-on-exec で fd を持たない）、socket のファイルは残る。新しい relay の最初の起動か、§6.3 の起動し直しの条件を通った relay が、lock を取り、stale な socket を消して、新しい hub を起動する（すでにつないでいた relay は、§6.3 の条件に当たれば、起動し直さずに終了コード 3 で終わる）。残った upstream（exec のプロセスとコンテナ）は残る。プログラムは自動では消さない（D76）。手がかりは記録され（§6.1 の `meta.json`）、次の hub が `leftovers` に持ち越して、`hub.log` に数だけの WARN（`an earlier hub may have left its upstream running; see doctor`、欄は `entries` と `dropped`）を出し、`ps` と `doctor` が中身（hub の pid と起動時刻、exec の pid、docker のコンテナ名）と見分け方の案内つきで知らせる。見分けられないものは「分からない」と出す。確かめ方と消し方は §7 の「残った upstream」。記録されない場合がある: `--state-dir` のない、ふつうの前景の hub（正しく結びつけた hub は、前景でも記録を書く）、`--state-dir` なしで起動した hub（M2 の relay が起動したもの）、M3 より前の hub、記録が読めないとき、別の state home の hub、上限で落ちた項目（数だけ残る）、exec の頭の子が終わった後の子孫（設計メモ [docs/design/m3-lifecycle.md](docs/design/m3-lifecycle.md) §5.5）。

### 6.3 終了

- hub は、最後にリクエストを受けた時刻と、応答中のリクエスト（入口の確認を通って受け付けた `/mcp` の要求のうち、まだ終わっていないもの。開いている SSE ストリームを含む）の数を追跡する。応答中のリクエストがなく、最後のリクエストから `idle_timeout` に達したら（以上）、upstream を止めてから自分も終了する（M3 で入った。PR #75。D94）。`Mcp-Session-Id` は数えない（github-mcp-server は stateless で、発行しない。§4.4）。本文を受け取っている途中のリクエストも、応答中として数える（D51）。
  - **最後のリクエストの時刻（`last_request`）:** 入口の確認を通った要求ごとに、来た時刻と終わった時刻の遅いほうの、最大。長い SSE が閉じた直後に idle と見なさないため。ready の前の要求も含む。health の `activity.last_request`（UTC の RFC 3339、秒まで。要求がなければ空）と `activity.in_flight`（応答中の数）で読める。応答中に数えるのは、入口の確認を通った `/mcp` の要求で、health と `/_relay/stop` は数えない。
  - **基準:** 最後のリクエストの時刻と、hub が ready になった時刻の遅いほう（要求のない hub が、ready の直後に終わらない）。
  - **時計（D84）:** 壁時計と monotonic の時計の両方で数え、どちらかの差が `idle_timeout` に達したら idle。Mac が眠っている間（monotonic が進まない見込み）は壁時計が、壁時計が後ろに戻ったときは monotonic が進める。眠りと後ろへの飛びが重なると、どちらも進まず、延びうる。見張りの間隔は `idle_timeout` の 1/4 を 10 ms 以上 30 秒以下に収めた値（`max(10ms, min(idle_timeout/4, 30s))`）で、判定はその見張りの時にだけ行う。そのため、止まり始めるのは期限の後で、遅れはふつう見張りの間隔まで（目安。眠りの後の見張りの時刻は保証しない）。
  - **優先:** 取り消し（signal、`/_relay/stop`）、upstream の終了、upstream の port の確認の失敗が、idle より先。idle に決めた後で、upstream を止めた時点で確認の失敗が見えれば、確認の失敗が勝つ（後始末が済めば終了コード 3、済まなければ 4）。
  - **止め方:** idle に決めたら、先に listener を閉じ（socket のファイルも消える）、`level=INFO msg="stopping the hub because it was idle" idle_timeout=<値>` の1行を出し、upstream を止めて、記録（`meta.json` の upstream を none に）を書く。この行は止まり始めの印で、後始末が済んだことは言わない。決めてから listener を閉じるまでに、使い回した接続で来た要求は 503（`shutting_down`）を受け、relay は送り直さない（host に error が返る。signal などで止まるときの `Drain` の間も、同じ 503）。閉じた後の要求は hub につながらない。relay は、何も書けなかった要求を、下の起動し直しの箇条の条件を通れば、hub を見直してから1回だけ送り直す（古い hub が止まり終わるのを待ち、新しい hub を起動する。条件に当たれば、送り直さずに終わる。上限も当たる。`op://` の参照があれば、承認がもう一度出うる）。止まる間の `ps` の表示は、見た時点で変わる（listener が閉じ、lock がまだ持たれている間の `busy` が典型。lock が空けば、その行は出ないか、知らせることがあれば `stopped` か `left`）。idle に決めた後に、socket で受けるのをやめた処理がエラーを返すと、WARN の行が出ることがある。
  - **終了コードは 0**（後始末も済んだとき。確かめられなければ 4。D82）。
  - **本文の読みに期限はない**（D83）。受け付けた `/mcp` の要求の本文の途中で止まったクライアントがいると、hub は idle で終わらない。relay は、host の1行を読み終えてから、その行をメモリから POST するので、host が行の途中で入力を止めても、hub に未完成の本文を送り始めることはない。
- 運転中の起動し直しの上限（下の箇条）は、idle で終わった hub の起動し直しも数える（D94）。そのため、`idle_timeout` を約 3 分 20 秒（10 分 / 3）より短くすると、ふつうに使っていても上限に当たりうる（§5.2）。
- SIGTERM、SIGINT、SIGHUP を受けたら upstream を確実に止める（Docker なら `docker stop`、exec なら process group ごと kill。D43）。2回目以降の signal は、後始末が済むまで無視する（D44。§8）。
- **運転中に upstream が終わったら、hub は upstream を起動し直さずに、自分も終わる**（D26。終了コード 3。§8）。exec の upstream の port の確認が運転中に失敗したときも、hub は upstream を止めて、同じく終わる（D56。§7 の「exec 方式の port」）。引き換えに、upstream が落ちるたびに、次の hub の起動で secret を解決し直す（`op://` の参照があれば、1Password の承認がもう一度出うる）。M2 で、D26 を変えずに、relay が hub を起動し直す形にした（D64。下の箇条）。
- **運転中に hub がいなくなったら、relay は、次の要求で hub を起動し直す**（D64）。きっかけは、要求を hub に書き切れなかったとき（hub につながらない場合を含む）か、hub の応答に `X-Relay-Error: upstream_exited` の印があったときだけ（relay は HTTP の status を比べず、hub を見張らない）。そのとき relay は hub を確かめ直し、使える hub がいなければ起動する。起動の手順は §6.2 と同じで、同じ key の relay のうち1つだけが起動し、ほかはそれを待つ。その要求は、確かめ直しで見つけた使える hub（ほかの relay が起動したものを含む）か、自分が起動した hub に、1回だけ送り直す（upstream に何も届いていないと分かる、この2つの場合だけ。D66）。書き切った後に応答が切れた要求は、upstream に届いたかもしれないので、送り直さずに error を返す。
  - hub が secret を捨てたので、**起動し直すと secret を解決し直す**（`op://` の参照があれば、1Password の承認がもう一度出うる。本物の `op` で、起動し直した hub で承認がもう1回出ることを確かめた。2026-12-23。[docs/results/m4.md](docs/results/m4.md) の §6.4）。
  - 起動し直す前に、lock を持ったまま、次の順に確かめ、どれかに当たれば起動し直さずに、その要求に error を返して終了コード 3 で終わる（stderr に理由の1行）。
    1. **session を持つ relay**（`Mcp-Session-Id` を受け取った relay）は、起動し直さない（新しい upstream はその session を知らない。stderr は「host で server を起動し直す」）。github-mcp-server は session を持たないので、当たらない。
    2. **前の hub が、upstream の port の確認の失敗で止まった**ことが `hub.log` で分かれば（hub が `level=ERROR` で出す固定の行 `the upstream was stopped because its port could not be verified`。`hub.log` の末尾 64 KiB の、途中で切れていない行だけを見て、その中の直近の `hub is ready` の行より後を探す。範囲に ready の行がなければ範囲の全部を探す。`hub.log` がなければ印はない）、起動し直さない。起動し直しても同じになりうるため。
    3. **起動し直しの上限:** state dir ごと（同じ state home の中の key ごと）に、直近 10 分に 3 回起動し直していれば、起動し直さない。数えるのは、つないだことのある relay が、hub を失った後に行う起動し直しだけで、host が server を起動した直後の、relay の最初の起動は数えない。記録は state dir の `respawns`（1行に1つの時刻。lock を持った relay だけが書く。書くときに窓の外の行は落とす。ファイルがなければ 0 件）。上限に当たったときの stderr の1行は、`hub.log` と `respawns` のパスと、数え直す方法を示す（既定の値での全文: `mcp-repo-relay: the hub for "<name>" reached the limit of 3 starts within 10m0s after it ended while running; the relay does not start it again; see "<hub.log>"; to count again, remove "<state dir>/respawns"`）。数え直すには `respawns` を消す（hub が動いていても消してよい。数え直しになるだけ）。`hub.lock` と state dir は消さない。
  - 上の判断に要る記録（`hub.log`、`respawns`）を読めない、または書けないときは、起動せずに終了コード 1（前提の誤り）で終わる。
  - 起動し直した hub が ready の前に失敗したら、最初の起動の失敗（§6.2 の 6）と同じ扱いで、relay は終わる（終了コード 1 か 2）。
  - **上限が効かない場合（D64 の限定）:** 上限が止めるのは、約 3.3 分より短い間隔で落ち続ける速い連鎖まで。それより長い間隔で落ち続ける upstream では、上限は、hub を失った後の次の、条件に当たる要求（上の箇条のきっかけ）での起動し直しを許す（起動し直すたびに承認が出うる）。上限に当たって relay が終わった後に、host か利用者が server を起動し直すと（Cursor（IDE）は 300 秒後に自動で起動し直した。§5.1）、それは最初の起動なので数えず、そのたびに承認が出うる。窓の長さと回数は目安で、ふだんの利用での落ち方を見て直すかを決める（slapex の移行の最初の数日。D108、§13）。
  - 既知の限界: 起動し直しの許可の後に、起動が行われない場合がある（代わりの置き場所の socket に何かが答えた、など）ので、`respawns` が実際の起動より1行多くなることがある（上限は厳しくなる向き）。
  - 起動し直しの間、その要求は、古い hub が止まり終わるのと（lock が空くまで。古い hub の停止の予算は、docker で約 48 秒。D37）、新しい hub の起動（§6.2）を待つ。relay は lock の待ちに別のタイマーを持たない。§6.2 の起動の待ちの予算（140 / 131 秒）は、待ち始めた時刻から数え、この relay が新しい hub を spawn したら、その時刻から丸ごと取り直す（§6.2 の 5 と同じ）。そのため、その要求は、予算の1回分より長く待ちうる。host の要求の期限がそれより短ければ、host の側で失敗に見える。
- **upstream の後始末（`docker rm -f`、プロセスの終了待ちなど）に失敗したら、hub は終了コード 4 で終わり、残っているかもしれないもの（docker はコンテナ名、exec は pid）をログに出す**（D30）。
- hub が異常終了しても、新しい relay の最初の起動か、上の起動し直しの条件を通った relay が、stale を検知して起動し直す。

### 6.4 worktree

- 既定の key の単位は `--show-toplevel`（worktree ごとに別の hub）。`.config/mcp-repo-relay/*.toml` は gitignore されていて worktree ごとに配置されるため、worktree 単位の分離が自然。
- 将来、`--share-worktrees`（`--git-common-dir` 単位）を選べるようにする余地を残す。

## 7. セキュリティ

| 論点 | 方針 |
|---|---|
| secret の保持場所 | hub のメモリだけ。ディスク、log、`meta.json`、コマンドライン引数、upstream の env（必要な upstream を除く）には書かない |
| relay と hub の通信 | unix socket（0600、state dir も 0700）。同じユーザーの別プロセスには到達できてしまう（現状の stdio + `op run` 方式でも同じ前提） |
| upstream の port | `127.0.0.1` のランダム port にだけ bind する。token をヘッダで注入する方式なら upstream 自身は secret を持たないので、port に直接来たリクエストは認証されない。upstream の終了を検知した後は、hub は転送しない（新しい接続を作らない）。空いた port を別のプロセスが取ると、注入したヘッダがそこへ届くため（検知するまでの間に届きうることは、次の行） |
| exec 方式の port | hub が `127.0.0.1` の空き port を選び、`${port}` で upstream に渡す。upstream がその port で listen していない間に、ほかのプロセス（同じマシンの別のユーザーのものでもよい）がその port を取ると、下の確認がなければ、hub はそこへ、注入するヘッダ（token を含む）を付けて転送しうる。相手の応答は、そのままクライアントに返る。窓は2つある。**起動のとき:** hub は、upstream のプロセスが生きていて、ready の確認に 200 が返れば（`ready_path` が空なら、どの status でも）ready とする。bind の前の upstream も生きているので、先に port を取ったほかのプロセスが答えても ready になる。upstream が bind に失敗した後も、hub が終了を検知するまで（終わらなければ、ずっと）、要求は相手に届く。外の相手（`args` に `${port}` を書くと、port は引数に出て、ほかのユーザーからも見えうる）は、起動の遅い upstream ほど狙いやすい。起動の速い upstream（数 ms で listen するもの）でも、ms の単位の差で、ほとんど毎回届く条件がある。偶然の衝突（ほかのプロセスが、たまたま同じ port を先に取る）でも起きうる。**運転中と終了のとき:** upstream が port を手放してから（終わる、または listener を閉じる）、hub が終了を検知するまで。upstream が listener を閉じてすぐ終われば数 ms、upstream の出力の pipe をほかのプロセスが持っていれば最大約 500 ms。listener を閉じてから終わるまで待つ upstream（graceful shutdown など）では、その間ずっと続き、上限はない。hub 自身が止めるとき（signal など）は、転送を止めてから upstream を止めるので、この窓はない。**この2つの窓を、listener の持ち主の確認で閉じる（D53、D55）。** hub は、ready のときに、upstream の子の process group から `127.0.0.1:<port>` で listen している listener を探し、upstream への接続を新しく張るたびに、張る前と張った後に、同じ listener のままかを確かめる（Linux は `/proc`、macOS は公開の libproc）。要求を書くのは、張った後の確認を通った接続だけ。keep-alive で使い回す接続は、張ったときに確かめた相手なので、確かめ直さない。ready のときに断ったら、hub は起動の失敗で終わる（終了コード 2）。運転中に断ったら、以後の転送を断り（その要求と、それ以後の要求に 502 `upstream_not_verified`）、upstream を止め、hub も終わる（終了コード 3。D56）。upstream の子は、子だけの session で起動する（D58）。**守る相手:** 別のユーザーと、upstream の子孫でない同じユーザーのプロセス（hub の session の外のものも、hub の session の中の `op` や、前景の hub と同じ端末のほかのプロセスも。D58）。**守りの外:** upstream の子孫（子の group に戻れる）。同じユーザーのほかの手と root は、この確認の範囲の外（D58）。upstream に課す規則は §5.2（D59）。**確認が働かない環境**（MCP host の sandbox など）では、exec の hub は起動しない: hub は secret の解決の前に、自分の listener で確認の仕組みを試し、働かなければ終了コード 1 で終わる（D57）。**macOS の制約:** ready のときに見つけた持ち主のプロセスが listener を閉じるか終わり、group のほかのプロセス（listener を継いだ worker）だけが同じ listener を持ち続ける形の upstream は、運転中に断られる（理由は `changed`。止まる側で、漏れではない）。D28、D52 の受け入れは、この確認が入るまでのもの |
| docker 方式の port | port は Docker が選び、hub は `docker port` で知る。上の2つの窓を、Docker Desktop（macOS）で測った（2026-12-22。値と読み方は [docs/results/m4.md](docs/results/m4.md) の §2.2。Linux の Docker Engine は未確認）。**起動のとき: 窓はない。** Docker は、公開した host の port を、コンテナの中の server が listen する前から持ち続け、ほかのプロセスは bind できない。**運転中と終了のとき: 窓が残る。** コンテナが終わるとき、host の port は、`docker run` の終わりが見えるより前に空いた（15 回の全部。差は 19.5〜44.5 ms。終わりを受け取る遅れを含むので、窓の長さそのものではない）。hub は `docker run` の終了で upstream の終わりに気づき、転送をやめて終わる（D26）。それまでの間に、同じマシンのほかのプロセスがその port を取り、要求が届くと、hub は、注入したヘッダ（token を含む）つきの要求を、そこへ送りうる。**docker 方式には、この窓を閉じる手はない**（持ち主の確認（D53）は exec だけ。閉じずに配布し、閉じる手は配布の後の候補に残す。D105、D123）。コンテナの中の server だけが listener を閉じ、コンテナが生きている場面では、port が空くのを、1 ms おきの試しでは捉えなかった。**どちらの方式も、特に勧めない:** exec 方式は、持ち主の確認で、別のユーザーと、upstream の子孫でない同じユーザーのプロセスに対して、port の窓を閉じる（同じユーザーのほかの手と root は、この確認の範囲の外。D58）が、upstream のバイナリがホストに要る。GitHub のプリセットは docker のまま（D13）（2026-12-23。ユーザーの決定。D105） |
| hub が受けるリクエスト | hub は、socket で受けるパスを `/mcp`、`/_relay/health`、`/_relay/stop`（M3。D77）に限り、転送先のパスを config の `path` に固定する。`/_relay/stop` は upstream に渡さず、ヘッダを注入しない。key の合う `/_relay/stop` の POST に、hub は 202 を返し、終わりがまだ決まっていなければ止まり始める（すでに終わりが決まっていれば、つまり、前の停止の受け付け、止まる途中、確認の失敗、upstream の終了の後なら、202 を返すだけ。§4.2）。そのため、socket に届く同じユーザーのプロセスなら誰でも hub を止められる（kill できる範囲と同じ。呼び手を狭める口や、別の credential は作らない）。クライアントのヘッダは、`Content-Type`、`Accept`、`Last-Event-ID`、`Mcp-` で始まるものだけを通す（D21）。github-mcp-server は URL のパスでも toolset を選べ、`X-MCP-Tools: issue_read` を付けていても、`/x/all` へのリクエストは 94 tool（`merge_pull_request` を含む）を返した（PR #6 のレビューでの実測）。任意のパスを通すと、`[inject.headers]` での絞り込みが外れる |
| docker への環境変数 | docker では、`[inject.env]` の変数を `-e NAME`（名前だけ）で渡し、値は `docker run` のプロセスの環境に入れる。値はコマンドライン引数に出ない。ただし、`[inject.env]` に入れた secret はコンテナの環境変数になり、`docker inspect` で見える（同じマシンで Docker を操作できるユーザーから）。これは、上の「secret の保持場所」の「upstream の env（必要な upstream を除く）」の「必要な upstream」に当たる場合である |
| socket の親フォルダ | hub は、socket の親フォルダが、自分の所有で、ほかのユーザーから見えない（mode の group と other が 0）ことを求め、そうでなければエラーで止まる（D33）。bind の直後の socket は umask どおりの mode で、0600 にするまでの間、ほかのユーザーから接続できうるため。親より上のフォルダは見ないので、socket のパスは自分のフォルダの下に置く |
| 長寿命の token | hub の寿命 = token をメモリに持つ期間。`idle_timeout` で終わる（§6.3）。ただし、`idle_timeout` は絶対の上限ではない: 受け付けた `/mcp` の、処理中の要求（開いている応答（SSE）と、本文の途中で止まったクライアントの要求を含む）は、応答中として数え、その間 hub は終わらない（本文の読みに期限はない。D83）。`mcp-repo-relay stop` で、hub に `/_relay/stop` で止まってもらい、破棄を始めさせられる（§8。D77。hub が終わるまでには、upstream の停止などの時間がかかる）。どちらも M3 で入った。`stop` の後も、host の relay は次の要求で hub を起動し直しうる（§6.3 の起動し直しの条件と上限が当たる。D64）。`stop` は、いまの token を捨てるためのもので、次の利用を止めない |
| 残った upstream（upstreams left behind） | hub が kill -9 などで後始末をせずに終わると、upstream（exec の子のプロセス、docker のコンテナ）は残り、port を持ったまま、来た要求に答えうる（`[inject.env]` で secret を渡した upstream は、secret も持つ）。**プログラムは、残った upstream を自動では消さず、知らせるだけ**（D76）。知らせ方は §6.2 の kill -9 の段落（次の hub の WARN、`ps`、`doctor`）。**確かめられない相手には signal を送らない**（M3 が足した動作だけの決まり。pid があるかを見る signal 0 は、何も届けないので送ってよい。D80）。pid は使い回されうるので、プログラムは「pid があっても別のプロセスかもしれない」と出す。**確かめ方と消し方は、利用者が行う:** exec は、`ps` か `doctor` の行の案内（`ps -p <pid> -o lstart=,comm=`。開始時刻が記録の起動時刻の後で近いか、実行ファイルがその server のものか）で見分けてから、自分で止める。引数と環境を出す見方（`ps -o command`、`docker inspect` の生の出力）は、token が出うるので使わない。docker は、**その hub が使った Docker（`DOCKER_HOST`、context）の上で**、`docker ps --filter label=mcp-repo-relay.key=<key> --format '{{.Names}}'` で残りを見て（名前だけを出す。既定の `COMMAND` の欄は config の引数を出しうる）、`doctor` の「記録のコンテナ」（`it is the recorded container, on the current Docker`）の行に出た名前のコンテナを `docker rm -f <name>` で消す。記録も label もどの Docker かを持たないので、別の Docker の上で同じ名前のコンテナを見ても、それが残りとは言えない。M3 の残りの知らせ（`ps`、`doctor`、`stop` の行と、次の hub の WARN）は、消すコマンドを出さない。消し方の説明を案内するのは `doctor` の「記録のコンテナ」の行で（英語の `README.md` の Security。この行の短い版）、`ps` と `stop` は `doctor` を案内する（D97）。なお、hub が自分で見ているコンテナの後始末に失敗したときは、hub のログに `docker rm -f did not confirm that the container is gone` の WARN が出る（hub が実行したコマンドの結果で、利用者への案内ではない）。**記録の流れ:** kill -9 の直後の手がかりは `meta.json` にあり、次の、state dir と結びついた hub が起動したときに `leftovers` に移る（`meta.json` からの知らせは、それまで消えない。`meta.json` は消さない）。残りを片づけ、その server を使う session がないことを確かめてから、`leftovers` があれば（`ps` か `doctor` で中身を確かめてから）消すと、知らせが止まる（D90）。手順は [docs/manual-test.md](docs/manual-test.md) の §6 |
| log | リクエストやレスポンスの本文、ヘッダの値、query は記録しない。debug のログでも、hub はヘッダの値を出さない（`Authorization` を含む。D34）。`hub.log` には upstream の出力と、伏せきれない値（短い値、形を変えた値、config に直接書いた token）が入りうるので、`mcp-repo-relay logs` は、既定では hub が自分で書いた行だけを出す（`--raw` で全部。§8。D89）。この絞り込みは、既定で外に出る量を減らすもので、守りの壁ではない（ファイルは利用者のもので、`cat` でも読める） |
| リクエストの本文とメモリ | hub は、`/mcp` のリクエストの本文を最後まで受け取ってメモリに置いてから、upstream に渡す（D51）。メモリに載るのは、同時に転送中のリクエストの本文の合計で、本文はそのリクエストの応答が終わるまで放さない（本文の約 1 倍。読み込みの途中は、確保の合計が一時的に本文の 2 倍強になる）。1件の上限は 64 MiB で、壊れたクライアントが hub のメモリを使い切るのを防ぐ（socket に届くのは同じユーザーのプロセスだけ。上の「relay と hub の通信」）。件数の上限は置いていない |
| upstream のバイト列 | hub が自分で書くもの（ログ、エラー、hub が返す応答）には、upstream が決められるバイト列（応答の中身、upstream が送ったヘッダ、それを引用する Go のエラーの文言）を入れない。upstream は、受け取った `Authorization` を写して返しうるため。転送の失敗は、固定の分類と型の名前だけをログに出す。Go の `http.Transport` が標準の `log` に出す文言（`Unsolicited response ...`）は、hub のプロセスが中身を出さない writer に向ける（標準の `log` への書き込みのたびに、文言を捨てて、固定の warn を1件、`source=standard_log` と捨てた長さ `bytes` をつけて hub のログに出す。プロセスが終わるまで元に戻さない）。upstream の応答そのものは、クライアントにそのまま返す（素通し）。upstream の子プロセスの出力（stdout、stderr）は、解決した secret を伏せてからログに書く（D34） |
| config のキーの名前 | キーの名前（`=` の左。`[secrets]`、`[inject.headers]`、`[inject.env]` の名前、未知のキー）は secret として扱わない。エラーやログに出る。docker では、`[inject.env]` の名前が `docker run -e NAME` のコマンドライン引数に出る。キーの名前に token を書かない |
| config に直接書いた token | token は `[secrets]` の参照（`op://` か `env:`）で渡す。`[inject.headers]` や `[inject.env]` の値、`args` に token を直接書くのは誤った使い方。config の検証は、ほかの文字列と区別できないので通す。hub 自身は、token を書きうる値（`[inject.headers]` と `[inject.env]` の値、`args`。展開した後も）をログやエラーに出さない（`image`、`command`、`path` などは出る）が、upstream の子プロセスの出力を伏せる仕組みが知っているのは、解決した secret の値だけなので、upstream が直接書かれた token を出力すると、そのままログに残る |
| config の改ざん | `.toml` は repo 内にある。upstream の `image` や `command` を書き換えられると任意コードが実行されるので、`.toml.example` の変更はレビュー対象とする（現状の wrapper と同じ前提） |
| 権限の最小化 | GitHub 用プリセットでは fine-grained PAT（対象 repo を限定、Contents は Read まで（D103）、`Contents: write` と `Actions: write` は付与しない）を推奨する。この権限で通らない操作は §14.4。bizdate と slapex の README の記述を引き継ぐ |

## 8. CLI 案

```
mcp-repo-relay <name> [--root <dir>] [--config <file>]
    MCP host から呼ばれる relay モード（既定）。stdio で MCP を話す。

mcp-repo-relay ps
    （M3）state home の hub のうち、動いているかもしれないもの、前の hub の残りがありうるもの、
    読めない記録のあるものを一覧表示（key / repo / server 名 / 状態 / 起動時刻 / 最終リクエスト時刻 /
    upstream / hub.log の大きさ）。

mcp-repo-relay stop [<name>] [--root <dir>]
mcp-repo-relay stop --all
    （M3）hub に /_relay/stop で止まってもらい、終わるのを見る。引数なしなら cwd の repo の全 hub。
    --all は state home の全 hub（名前や --root とは組まない）。

mcp-repo-relay logs <name> [--root <dir>] [-f] [--raw]
    （M3）hub の log のうち、hub が自分で書いた行を表示する（--raw で全部）。

mcp-repo-relay doctor [<name>]
    （M3）cwd の repo で（--root はない）、前提を診断する（git / op / docker の有無、config、upstream の command か image、
    state dir と socket パスの長さ、前の hub の残り）。hub、upstream、コンテナ、op を起動しない。
    upstream の起動試験はない（作るかは、M4 の後にあらためて決める。D116）。

mcp-repo-relay init <preset>
    （M4）cwd の repo の .config/mcp-repo-relay/ に、preset（いまは github だけ）の雛形 <preset>.toml.example を書き、
    次の手順を案内する。上書きしない。

mcp-repo-relay hub --config <file> --socket <path> [--name <n>] [--key <key>] [--lock-fd <n>] [--config-stdin --config-sha256 <hex>] [--state-dir <dir>]
    （内部用。形は変わりうる）hub を前景で動かす。SIGINT、SIGTERM、SIGHUP で止まる（D22、D43）。

mcp-repo-relay version
```

- 上のコマンドは、どれも動く（`help` も）。`init` は M4 で入った（PR #88）。
- **注意: `stop` と `logs` には、起動したときと同じ綴りの `--root` を渡す。** root の綴り（大文字と小文字も）が違うと、別の hub として扱われ、選ばれない（D110）。`ps` と `stop --all` は、root によらない。
- **`init <preset>`:** 引数は preset の名前だけ（`--root` はない）。`git rev-parse --show-toplevel` で決めた repo root の `.config/mcp-repo-relay/<preset>.toml.example` だけを書く（フォルダがなければ作る）。`<preset>.toml`、`.gitignore`、host の設定は書かず、次の手順（`<preset>.toml` に写して参照を書き換える、`.gitignore` に足す、host の設定）を stdout に出す。参照と host の設定の詳しい説明は、英語の `README.md` の節（Set up GitHub、Set up the MCP host）を案内する（このファイルでは §5.1、§5.2）。すでにあるファイルは置き換えない。
  - 終了コード: 0 は、書いたか、同じ中身のファイルがすでにある。1 は、何も変えていない誤り（コマンドラインの誤り、知らない preset、repo root が分からない、違う中身のファイルか symlink がすでにある、など）。2 は、済まなかった（書けない、途中で断った（作ったフォルダが残りうる）、案内を出せない、など）。
- **運用コマンド（`ps`、`stop`、`logs`、`doctor`。M3 で入った。PR #79、#80）** の共通の決まり:
  - 環境は、受け取った環境の PATH を補い（§5.1）、空の要素と相対の要素を除いたもの。`git` と `docker` も、この PATH で探す。
  - 見るのは、`XDG_STATE_HOME`（なければ `HOME`）で決まる state home の1つだけ（§6.1。`--all` も、その中だけ）。
  - **どれも `hub.lock`、state dir、記録を作らず、消さず、書き換えない。** hub、upstream、コンテナ、`op` を起動しない。hub にも記録にある相手にも signal を送らない（pid があるかを見る signal 0 だけを使う。D80）。`stop` が hub に頼むのは `/_relay/stop` の POST だけ。
  - `ps`、`stop`、`doctor` は、hub が生きているかを、`hub.lock` を `LOCK_NB` で試して見る（取れたら、すぐ放す）。lock が持たれていれば health を聞き、答えの形、key、pid を確かめてから使う。確かめられないものは「分からない」と出し、何もしない。`logs` は、生きているかを確かめない（log を選んで出すだけ）。
  - 対象の選び方（`stop`、`stop <name>`、`logs <name>`、`doctor`、`doctor <name>`）: 今いる repo（`stop` と `logs` は `--root`、なければ `git rev-parse --show-toplevel`。`doctor` に `--root` はない）の、記録（`meta.json`）の repo root と server 名が合う state dir と、今の config から計算した key の state dir。config を直した後の古い hub も、記録で選ぶ。今の config が読めなくても、記録で選べるものは続ける。`stop --all` は、state home の全部の state dir（repo を決めず、`--root` と名前とは組まない）。
  - 引数: `<name>` は先頭に置き、フラグはその後。フラグと引数の誤り（知らないフラグ、余った引数、`logs` の名前がない、空の `--root`、`--all` と名前か `--root`）は、stderr に `mcp-repo-relay: <command>: <問題>` と usage を出して、終了コード 1。`<name>` は relay と同じ形で、明示した空の名前（`""`）、形の違う名前、予約名は、usage を付けずに `mcp-repo-relay: <command>: "<name>" ...` の1行を出して、終了コード 1。
  - 出す値に、health の文字列（決まった値を除く）、hub や upstream が決められるバイト列、token を書きうる config の値（`[inject.*]` の値、`args`）、`internal/state` の誤りの文言を入れない。ただし、`doctor` は、解決した upstream の `command` のパス、`image` の名前、config のパスを出し、`logs --raw` は upstream の出力を含む `hub.log` をそのまま出す（既定の `logs` も、守りの壁ではない。§7 の「log」の行）。どの出力にも secret がないとは保証しない。
- **`ps`:** 引数なし。repo を決めず（`git` を実行しない）、Docker に問い合わせない。stdout に、state dir ごとに1行（欄は `KEY`、`REPO`、`SERVER`、`STATE`、`STARTED`、`LAST REQUEST`、`UPSTREAM`、`LOG`）。lock が空くか見えず、知らせることがない state dir は出さない。
  - `STATE`: `running`（lock が持たれ、health が 200 の `ok`）、`stopping`（health が 503 の `stopping` か `upstream_exited`）、`busy`（lock が持たれ、health が答えない。起動か停止の途中。idle で止まる途中の、listener が閉じて lock がまだ持たれている間が典型。止まる途中の表示は、見た時点で変わる）、`left`（lock が空くか見えず、残りがありうる）、`stopped`（lock が空くか見えず、残りの手がかりはないが、`.rejected` などの知らせがある）、`unknown`（確かめられない。下の行に理由）。
  - `REPO`（引用符つき）、`SERVER`、`STARTED` は記録（`meta.json`）から。記録がなければ `?`（health の `name` は出さない。D98）。記録の hub の pid と health の `pid` が違えば、`STARTED` と `UPSTREAM` は `?` で、記録は「別の hub の記録」として下の行に出す。`LAST REQUEST` は health の `activity.last_request`（要求がまだなければ `-`、聞けない、古い hub なら `?`）。`UPSTREAM` は `exec pid=<pid>`、`exec (pending)`、`docker "<name>"`、`-`。`LOG` は `hub.log` の大きさ（`12B`、`1.5KiB` の形。なければ `-`）。時刻は UTC の RFC 3339。
  - 行の下に、2文字下げて、残りがありうるもの（`may be left (from leftovers): ...`、`may be left (from meta.json): ...`。exec は pid があるかと見分け方の案内、docker はコンテナ名と `the container is not checked (doctor checks it)`）、落とした項目の数、`leftovers` の消し方の案内、`.rejected` があること、読めない記録を出す。
- **`stop [<name>] [--root <dir>]`、`stop --all`:** 対象の state dir ごとに、並べて行う（D96）。結果は stderr に出す。対象ごとの行は `mcp-repo-relay: stop: key <key> (server <name>): `（名前が今の config からも記録からも分からなければ `key <key>: `）で始まり、今の config の key の、既にある state dir で、記録がない、使えないときだけ、名前の後に `(no record)` などの注が付く。全体の行（今の config が読めない、誰のものか分からない state dir、対象がない）は、対象ごとの接頭辞を付けずに `mcp-repo-relay: stop: ` で始まる（誰のものか分からない state dir の行は、本文に key とパスを含む）。対象が1つもなければ `no state directory of the selection was found; nothing was sent`（今の config が読めなければ 2、ほかは 0）。
  - state dir がない、`hub.lock` のファイルがない、lock が空いているときは、どれも `not running: nobody was seen holding hub.lock` で始まる行（前の2つは、括弧で理由を添える）で 0。
  - health が `ok` なら、その state dir の socket に `POST /_relay/stop` を**1回だけ**送る。止める相手は、POST を受けた hub（202 の答えの `pid`）。その後は lock と health を見るだけで、lock が空けば `stopped: the hub pid <pid> has ended (nobody holds hub.lock)`（0）。送った時から `StopBudget` + 10 秒（既定で exec 38 秒、docker 58 秒）で見るのをやめ、`it could not be confirmed that the hub pid <pid> ended; last seen: ...; nothing more was done`（2）。強制しない。
  - 404（`/_relay/stop` を受けない hub: M2 の hub、結びつけのない hub、socket の合わない hub）は `cannot stop: on this socket the hub takes no stop request (...)`（2）。409（key が合わない）と、答えが届かない、切れた、形が違うときも 2。
  - health が 503（`stopping`、`upstream_exited`）なら送らず、その pid がなくなるのを見る。
  - **起動か停止の途中の hub**（lock が持たれ、health が答えない）: 今の config の key なら、relay と同じ予算（`StartBudget` + 5 秒。既定で exec 131 秒、docker 140 秒。`ready_timeout` が上限の 5 分なら 401 / 410 秒）まで待ち、`ok` になれば送る。待つことを1行（`hub.lock was held, and no hub answers: a hub may be starting or stopping; waiting up to 2m11s for it to answer` の形）で先に出す。そのため、`stop` が2分以上戻らないことがある。今の config の key でない（古い key、`--all`）なら待たずに 2（D85）。
  - 止まった後（と、既にある state dir で動いていなかったとき。`hub.lock` のファイルがないときも、lock が空いているときも。state dir そのものがなければ読み直さない）は、記録を読み直し、残りがありうるものを `may be left (from ...): ...` の行で知らせる（exec の pid は、あるかを signal 0 で見る。docker のコンテナは確かめず、`doctor` を案内する。終了コードは 0 のまま）。残りは消さない（D76）。
  - `stop` の後も、host の relay は次の要求で hub を起動し直しうる（§6.3 の起動し直しの条件と上限が当たる。D64）。
- **`logs <name> [--root <dir>] [-f] [--raw]`:** 相手は、今の config の key の state dir に `hub.log` があればそれ、なければ記録の repo root と server 名が合うもののうち起動時刻が新しいもの（D88）。hub が動いているかは確かめない。選んだ key と、ほかの候補の key を、stderr に1行ずつ出す（`mcp-repo-relay: logs: the log of the hub of key <key>: "<state dir>/hub.log"`、`mcp-repo-relay: logs: another hub of the server has key <key>: "<state dir>"`。どちらも、記録がない、使えないときは、後に `(no record)` などの注が付く）。今の config が読めない、今の config の key の state dir が使えないときは、その行も出し、log を出せても終了コードは 2。stdout に、既定では hub が自分で書いた行だけ（slog の行のうち `msg="upstream output"` の行を除き、`reading a secret failed` の行の `detail` の欄を落とす。`mcp-repo-relay: ` で始まる行は残し、形のない行と 1 MiB を超える行は除く）を出す。`--raw` で全部（D89）。`-f` は、増えた分を 200ms ごとに出し続け、SIGINT か SIGTERM で終わる。log が見つからなければ、選んだ state dir を並べてから `mcp-repo-relay: logs: no log of the server "<name>" was found`（2）。
- **`doctor [<name>]`:** cwd の repo（`git rev-parse --show-toplevel`。`--root` はない）について、stdout に、確かめたことを1行ずつ、`ok`、`warn`、`error` を頭に付けて出す（D79）: `git`、`docker`、`op`（`op://` の参照を使う server があるとき）が補った PATH で見つかるか。config が読めて正しいか、予約名の `.toml`。exec の `command` が見つかるか、持ち主の確認の自己試験が通るか。docker の image が手元にあるか（`docker image inspect`。pull しない）。state home と state dir の持ち主と mode（作らない）、socket のパスが収まるか（収まらなければ代わりの置き場所を作らずに確かめる）。前の hub の残り（`ps` と同じものに加えて、docker の key ごとに1回、いまの Docker に `docker ps -a --filter label=mcp-repo-relay.key=<key>` を聞き、記録のコンテナが見えるか）、`.rejected` と読めない記録、`hub.log` の大きさ。診断のための `git` と `docker` の子（1回ごとに 10 秒の予算。期限を過ぎた子は止めて回収するので、実時間はそれより少し延びうる。`docker` は、その process group に SIGKILL を送る）のほかは何も起動しない。upstream の起動試験はない（D79。M4 では作らず、作るかは後であらためて決める。D116）。
- **運用コマンドの終了コード**（D87。`init` は上の `init` の箇条）:

| 終了コード | 意味 |
|---|---|
| 0 | 頼まれたことが済んだ。残りは行で知らせる（`stop`: 止まった、動いていなかった、待つ間に終わった、止めた hub が終わり別の hub が答えている、対象がない（今の config が読めたとき）。`doctor`: `error` の行がない。`ps`: 出せた。`logs`: 出せて、今の config と、その key の state dir にも問題がない）。`--help` も 0 |
| 1 | 何かをする前の誤り（引数、repo root が分からない、state home が使えない）。何もしていない。このときは、出力を書けなくても 1 のまま |
| 2 | 済まなかった（`stop`: 終わったことを確かめられなかった、停止の要求の結果が分からない、起動の途中で止めていない、確かめられない、止まれの口のない hub、今の config が読めなかった（対象が1つもなくても）。`doctor`: `error` の行が1つ以上（config の誤りも、1 でなくここ）。`logs`: log が見つからない、開けない、読めないか書き出せない、今の config が読めない、今の config の key の state dir が使えない（古い log を出せたときも）。`ps`: `unknown` の行がある。`ps`、`doctor`、`stop` は、stdout か stderr に書けなかったときも。`logs` の stderr の行が書けなかっただけでは 2 にしない）。対象が複数なら 2 が勝つ |
- エラーメッセージは英語で統一する（公開を想定）。README の日本語版は別ファイルにしてもよい。
- **server 名（relay の `<name>`）:** 形は `[A-Za-z0-9][A-Za-z0-9_.-]{0,62}`。サブコマンドと紛れないように、`ps`、`stop`、`logs`、`doctor`、`init`、`hub`、`version`、`help`、`run`、`relay`、`status` は使えない（予約名。完全一致で比べる。D65、§5.2）。誤りは終了コード 1。
- **relay の終了コード:**

| 終了コード | 意味 |
|---|---|
| 0 | stdin が閉じた、host が stdout を閉じた、signal で止まった（signal を扱った後に届いた失敗も 0）。`--help` も 0 |
| 1 | コマンドラインの誤り、予約名、repo root が分からない、config がない・読めない・誤り、state dir が自分だけのものでない、socket のパスが収まらない、socket に別の key の hub がいる、lock を取れない（取り合いでなく、エラー）、`start-failed` を読めないか、relay が書く形でない（書けないときは、警告だけで、もとの結果を保つ）、起動し直しの判断に要る記録（`hub.log`、`respawns`）を読み書きできない、relay が hub を spawn できなかった（実行ファイル、`hub.log`、プロセスの起動の失敗など。「ready にできなかった」の 2 とは別）。**hub が ready の前に終了コード 1 で終わった**場合も 1（自分が起動した hub か、`start-failed` の記録で知った別のセッションの hub。運転中の起動し直しのときも） |
| 2 | hub を ready にできなかった（hub が ready の前に 1 以外で終わった、待つ時間を超えた、別のセッションの起動が 1 以外で失敗した。運転中の起動し直しのときも） |
| 3 | 運転中に hub か session を失い、続けられない（session を持つ upstream の hub を失った、hub が upstream の port の確認の失敗で止まった、起動し直しの上限に当たった。§6.3） |

- **relay の signal:** SIGINT、SIGTERM、SIGHUP の1回目で、穏やかに止まる（stdin を読むのをやめ、待っている要求を取り消し、session があれば `DELETE` を試みる。それを最大 1.5 秒待つ）。**2回目は、すぐに終わる**（relay には、最後まで済ませる後始末がない）。どちらも終了コード 0。relay は hub を止めない（hub の起動を待っている間も同じ）。
- **relay の stderr:** relay が書く行は、どれも `mcp-repo-relay: ` で始まる（usage を除く）。例外は、hub の起動の失敗のときに `hub.log` から写す hub の行（§6.2）。標準の `log` の出力は、中身を出さず、固定の1行に替える（D34 と同じ理由）。
- `hub` の内部用のフラグ（relay が hub を起動するときに渡す。M2 で入った。PR #49）: `--key` は key（小文字の16進、64 桁まで）、`--lock-fd` は relay から引き継ぐ `hub.lock` の fd（3〜2,147,483,647。D62）、`--config-stdin` は config を stdin から読む（D68）。`--config-stdin` と `--config-sha256`（64 桁の16進）は組で使い、片方だけは誤り（終了コード 1）。読んだ内容の SHA-256 が合わなければ、`the server definition from the relay is incomplete` を出して終了コード 1。`--config-stdin` のときも `--config` は要り、その server 定義のファイルを名指す（`--name` の既定もそこから決まる）。
- `--state-dir <dir>`（任意。M3 で入った。PR #77。D93）: `--key` の state dir（`--lock-fd` の `hub.lock` のあるフォルダ）。`--lock-fd`、空でない `--key`、`--config-stdin` と組むときだけ使える（欠ければ終了コード 1）。hub は、その state dir と結びつける前に、パスが絶対で clean で名前が `--key` であること、`--lock-fd` がその state dir の `hub.lock`（このユーザーの通常のファイル）と同じものであること、作業フォルダ（relay が repo root にする）から計算し直した key が `--key` であることを確かめ、どれかが違えば、`mcp-repo-relay: hub: --state-dir: ` で始まる固定の1行を出して、終了コード 1。記録を書かず、子（`op`、`docker`、upstream）を起動しない（それより前に、PATH を補ったことの INFO の行を書くことはある）。結びつけた hub だけが記録（§6.1）を書き（config を読めなかったときは書かない）、socket もその state dir のもの（`hub.sock` か、`socket-path` の記録の先）なら、`/_relay/stop` を受ける。記録を書くか、`/_relay/stop` を受けるかは、この state dir、lock、key、socket の結びつきだけで決まり、前景で動かしたか、relay が起動したかでは区別しない。
- `hub` サブコマンドの終了コードは次のとおり（D30）。

| 終了コード | 意味 |
|---|---|
| 0 | 取り消し（SIGINT、SIGTERM、SIGHUP、`/_relay/stop`）か idle（§6.3。D82）で止まり、後始末も済んだ。`--help` も 0 |
| 1 | 設定や前提の誤り、コマンドラインの誤り。exec で、upstream の port の持ち主の確認が働かない環境（自己試験の失敗。MCP host の sandbox など。D57）。`--state-dir` の確かめの失敗と、起動のときに記録（§6.1）を読み書きできないとき（secret を解決した後、upstream を起動する前に `meta.json` を書けなかったときを含む。M3）も 1。upstream は起動していない。ただし、子のコマンドを実行した後のこともある: docker では、1 のときに `docker image inspect` がもう実行されている場合がある（image の確かめの失敗も 1）。upstream を起動する前に `meta.json` を書けなかったときは、secret を解決する `op` も、もう実行されている場合がある。例外がごくまれに1つある: `net/http` の内部の矛盾で `log.Fatalf` が呼ばれると、後始末なしに 1 で終わる（下の注） |
| 2 | 起動の失敗（secret の解決、upstream の起動（ready のときの upstream の port の確認の失敗を含む。D56）、socket の listen）。Go の runtime による終了（panic、fatal error、SIGQUIT）も 2 になり、このときは後始末がされない（下の注、D48） |
| 3 | 運転中に upstream を失った（終わった、または upstream の port の確認が失敗して hub が止めた。D56）。後始末は済んだ |
| 4 | upstream の後始末に失敗した。プロセスかコンテナが残っているかもしれない（元の原因が何であっても 4 を優先し、元の原因はログに残す）。hub が分類できないエラーで終わった場合も 4（D47） |

- **1 以外の 0 でない終了では、upstream や socket が残っていることがある**（D48）。終了コード 2 は、起動の失敗（後始末は済んでいる）のほかに、Go の runtime による終了（後始末がされない）でも出る。番号は変えない（D30）。hub の終了を待つ側は、1 以外の 0 でない終了では、残りがありうるとして扱う（relay の扱いは、この箇条の最後。`stop` は hub の親でなく、終了コードを受け取れないので、hub が止まった後に記録を読み直し、残りがありうるものを知らせる。D76）。1 にも、ごくまれな穴がある: Go の `net/http` は、内部の矛盾（同じ接続を2回 idle の一覧に入れる）のときだけ `log.Fatalf` を呼び、`log.Fatalf` は出力先によらず終了コード 1 でプロセスを終わらせる。hub では、標準の `log` の固定の warn が1件出た直後に、後始末なしに 1 で終わる（Go のソースで確かめた。実行はしていない。1 も残りを探すかは M2 で決める。§12）。M2 で決まった（PR #52）: relay は 1 も除かず、自分が起動した hub が ready の前に終われば、終了の値（signal を含む）によらず、stale な socket の片づけを試みる（何かが答えれば残す。違うのは案内の文と relay の終了コードだけ。上の relay の表）。プロセスとコンテナには案内を出すだけで、消さない。M3 でも、プロセスとコンテナは自動では消さず、記録で知らせる（§6.2 の kill -9 の段落、§7 の「残った upstream」。D76）。
- 引数: `--config` と `--socket` は必須（空も不足として扱う）。`--name` を省くと、`--config` のファイル名から `.toml` を除いたものになる（`[A-Za-z0-9][A-Za-z0-9_.-]{0,62}`）。位置引数は断る。誤りは、`mcp-repo-relay: hub: <問題>` と usage を stderr に出して、終了コード 1。
- `hub` は stdout に何も書かない（§15）。hub が動いている間に自分で stderr に書く行は2種類: ログの行（slog の text の形。`time=… level=… msg=…`）と、`mcp-repo-relay: ` で始まるエラーの行。例外は、usage（`--help` とコマンドラインの誤りのとき）と、Go の runtime による終了のときの panic や stack の dump。エラーが複数行になる（config の誤りは1件に1行）ときは、行ごとに `mcp-repo-relay: ` を付ける。`hub.Run` が返したエラーそのものが、hub の組み立てが返すはずの型（Phase つきのエラー）でないときは、文言を出さず、固定の文言と型の名前だけを出す（D47）。
- `hub` のログは stderr に出し、既定のレベルは Info（D40）。
- **signal:** `hub` は、SIGINT、SIGTERM、SIGHUP で後始末をして止まる（D43。SIGHUP は、前景の hub の端末を閉じたときに、upstream と socket を残さないため）。2回目以降の signal は、後始末が済むまで無視する（warn をログに出す。D44）。後始末を必ず最後まで済ませるため。`/_relay/stop` の受け付けは、最初の signal と同じに扱う（同じ止まり始めの状態を共有する。先に来たほうだけが効き、その後の signal は2回目以降として warn、その後の要求は何も書かない。hub は自分に signal を送らない。D77）。後始末が固まったときの強制終了の口（watchdog）は作らない（D86。固まった hub は SIGKILL で止める。upstream が残りうる）。SIGPIPE では止まらず、死にもしない（D46。stderr の読み手がいなくなっても、書き込みが失敗するだけで、後始末は進む）。signal は `hub` サブコマンドが自分で捕まえる（D45）。
- **stderr を詰まらせない:** stderr が、読み手はいるが読まれない pipe で詰まると、hub はログを書けるまで止まり、停止も進まない（M1 では直さない。§12 の M2、M3）。M2 で入った: relay が起動した hub は、stdout と stderr を `hub.log`（ファイル）に向けるので、詰まらない（§6.2。PR #52）。前景で `hub` を直接動かすときは、いまも同じ注意が要る。
- `hub` が止まるときの、upstream の後始末の上限は、exec が `StopGrace` + 10 秒、docker が `StopGrace` + 30 秒（`StopGrace` の既定は 5 秒）。`hub` が止まるまでの待ちの予算の和（期限のない待ちを除く）は、既定で exec が約 28 秒、docker が約 48 秒（転送中のリクエストを終わらせる約 6 秒 + 後始末 + socket の接続を閉じる 2 秒 + 受け付けのループが戻るのを待つ 5 秒。D37）。全体の上限ではない: 転送中のリクエストを取り消した後に handler が戻るのを待つ所（`Drain` の最後）と、記録の書き込み（fsync）には期限がない（設計メモ [docs/design/m3-lifecycle.md](docs/design/m3-lifecycle.md) §4.5、§6.3）。hub を待つ側（relay、`stop`）は、これより長く待つ（`stop` は POST から 38 / 58 秒で見るのをやめる）。

## 9. スコープ

### v1（最初のリリース）

- upstream は **HTTP（Streamable HTTP）で話せるもの**に限る。
- upstream の起動方法は `docker` と `exec`。
- secret provider は `op` と `env`。
- ヘッダ注入と env 注入。
- relay は GET の SSE を張らず、途中で切れた SSE の再開もしない（v1）。POST の応答の外で server が送る通知と要求は host に届かない。
- `ps` / `stop` / `logs` / `doctor` / `init github`。
- macOS（arm64 / amd64）と Linux。amd64（Intel）の Mac では、実行して確かめていない（ビルドと静的な検査だけ。D131）。
- GitHub プリセット（slapex の allowlist と方針を移植）。

### v2 以降の候補

- **stdio のみの upstream の共有:** hub が 1本の stdio を多重化する（JSON-RPC の id を付け替え、`initialize` を1回にまとめて応答をキャッシュ、通知の振り分け）。状態を持たない server だけを対象とし、状態を持つ server は `share = false` でセッションごとに起動するフォールバックを用意する。
- worktree 間での共有オプション。
- 1Password 以外の secret provider（Keychain など）。
- upstream が remote（hosted MCP）の場合の、ヘッダ注入だけを行う proxy モード。
- `mcp-repo-relay init` での `.mcp.json`、`.codex/config.toml`、`.cursor/mcp.json` の自動生成。

### 非目標

- 1つの hub に複数の server を束ねる gateway（tool の集約や名前空間の付与）。
- Windows 対応（当面）。
- 複数のマシンやユーザーでの共有（あくまでローカルの開発マシン用）。
- MCP host の user 全体設定への登録を前提にした運用。

## 10. 設計判断の記録

| # | 判断 | 理由 |
|---|---|---|
| D1 | 実装を独立したリポジトリとバイナリに切り出す | 改善がコピーごとに散らばるのを止めるため。0023 の「実装と config の分離」を完成させる |
| D2 | 登録はプロジェクト単位（`.mcp.json` など）のまま | user 全体に登録すると、起動時の cwd がホストによって不定になり、どのリポジトリか判定できない恐れがある（特に Cursor）。0023 の方針とも一致する |
| D3 | relay + 常駐 hub の2層 | stdio は host がセッションごとに起動するので、共有するには常駐プロセスが要る。host からは stdio のままに見せ、各ホストの HTTP 対応の差や port の可変性を隠す |
| D4 | 共有単位は `(repo root, server 名)` | 同じリポジトリのセッション間では共有したい。リポジトリが違えば PAT も違うので分ける（実装の後の正確な範囲は §3.2 と §6.1） |
| D5 | server ごとに別の hub（gateway 型にしない） | secret の分離、障害の影響範囲、tool 名の衝突回避。MCP host は複数の server をもともと扱える |
| D6 | secret は hub が保持し、ヘッダで注入する | 1Password の承認が hub の起動時1回で済む（本来の目的「承認ダイアログを減らす」の延長）。upstream に secret を持たせずに済む（実装の後の正確な範囲は §6.2 と §6.3） |
| D7 | 汎用ツールにして、GitHub はプリセットにする | 同じ課題は他の MCP server にもある。公開したときの価値も上がる |
| D8 | v1 は HTTP 対応の upstream に限る | stdio の多重化は難所。github-mcp-server は HTTP モードがあるので v1 で十分 |
| D9 | 言語は Go | 起動が速い（relay はセッションごとに起動する）、単一バイナリ、GoReleaser と Homebrew で配布しやすい、標準ライブラリで unix socket / プロセス管理 / flock / reverse proxy が揃う、公式 MCP Go SDK がある、github-mcp-server も Go。slapex に Go と GoReleaser と Homebrew の知見がある |
| D10 | 名前は `mcp-repo-relay` | 公式の `github-mcp-server` と誤認されにくく、機能が名前から伝わる。`repomux` は既存の別プロジェクトがあるため避けた。**公開前に GitHub / Homebrew / npm / Go module の名前衝突を最終確認する** |
| D11 | E2E は専用リポジトリ `kiyohara/mcp-repo-relay-e2e` を対象にする（fork ではない独立したリポジトリ） | E2E が作る issue / PR で本体の履歴を汚さないため（issue は削除できず、公開時に見える）。token が漏れた場合の影響もテスト用リポジトリに限られる |
| D12 | 開発は全面的にローカル環境で行う（2026-11-27）。取りまとめ役も実装役も、ユーザーの Mac 上の Claude Code セッションで動かす。Claude Code の cloud セッションは使わない。これに合わせて、M4a（cloud）と M4b（ローカル）を1つの M4 にまとめる（§12） | cloud では制約が多すぎた（§11-8）。GitHub proxy が `Authorization` を差し替えるので、PAT の権限を検証できない。GraphQL が常に 403 で、allowlist の 16 tool のうち 8 tool しか検証できない。log 系 API の redirect を proxy がたどる。Docker の bridge network から外へ出られない。ローカルなら、本物の GitHub API、1Password、Docker、MCP host を同じ環境で確かめられる |
| D13 | upstream の github-mcp-server は **v2.3.0** に固定し、digest 指定の Docker image（§5.2）だけを使う。バイナリ（release、`go install`）はホストに入れない（2026-11-27） | M0 の調査はすべて v2.3.0 で行った。tool 名が1つでも変わると全リクエストが 400 になるので、tag ではなく digest で固定する。`exec` 方式は偽 upstream で検証する。E2E（M4）の前に patch（v2.3.x）が出ていないかを確かめ、上げる場合は調査メモ §3 と §5 の実測をやり直す（上げる条件は D121） |
| D14 | MCP プロトコル 2026-07-28 への対応は、host の実際の挙動を確かめてから決める（2026-11-27）。当面は、v1 を 2025-11-25 までに限る形で実装する（relay は `server/discover` を upstream に送らず、「未対応」の JSON-RPC error を自分で返して、host を `initialize` に戻らせる）。各 MCP host が stdio で実際に使うバージョンを **M2 の前に**確かめ、relay か hub が本文から `Mcp-Method` などのヘッダを作るかどうかを決める。「M2 の前に確かめる」は、D54 で「`server/discover` を扱う PR（stdio の中継）の前に確かめる」に改めた。**確かめた結果（2026-12-06。ユーザーが本物の host で、手順書 [docs/host-protocol-probe.md](docs/host-protocol-probe.md) の最小限の回と続きの回を行った。結果は手順書の §6）:** 最初に `server/discover`（`_meta` の版は 2026-07-28）を送るのは、Claude Code（2.1.332 と 2.1.337。環境変数を設定しなくても）と Codex（0.174.0）。どちらも、`-32601` と `-32603` の error の後、同じプロセスで `initialize` に戻る（Claude Code は 2025-11-25、Codex は 2025-06-18。Claude Code の 2.1.332 で試したのは `-32601` だけで、3つの code を比べたのは 2.1.337）。`-32022` の後は、Claude Code は同じプロセスで戻るが、Codex は stdin を閉じて server を起動し直し、`initialize` から始める。Cursor（IDE 3.33.23）と cursor-agent（2026.12.04-3564be9）は、`initialize`（2025-11-25）から始め、`server/discover` を送らない。手順書 §6.3 の2行目（設計メモ `docs/design/m2-relay.md` §10.3 の場合 2）に当たる。relay が `server/discover` に返す code は `-32601`（`Method not found`）にした（オーケストレーターの判断。`-32022` は、Codex が起動し直すので採らない）。どの host も 2025-11-25 か 2025-06-18 で握手するので、relay と hub は 2026-07-28 のヘッダを作らない（同）。この確認で、「`server/discover` を扱う PR の前に確かめる」は済んだ。Claude Code の「新しい版を尋ねるのを 7 日間省く」は、2.1.337 では、error を返した後にも、運転中に server が終わった後にも起きなかった（この結果は D14 に記録し、§5.1 には注記しない。オーケストレーターの判断: 起きなかったことの注記は要らない） | 2026-07-28 では、HTTP 側に本文と一致するヘッダが必須で、「中継は中身を解釈しない」原則と両立しない（§11-3。調査メモ §4.3 の案3）。小さく作り、必要が確認できてから広げる。ローカルなら host の挙動をすぐ確かめられる。host がどの error code で `initialize` に戻るかは、実装時に確かめる（2026-12-06 に確かめた。判断の欄の結果）（実装の後の正確な範囲は D69 と §15） |
| D15 | Go と golangci-lint はホストに入れず、Docker の `dev` コンテナで動かす（§14.2）。compose の project 名は `mcp-repo-relay` に固定する。Go の版は `go.mod` の `toolchain`、golangci-lint の版は `ci.yml` と同じものに固定し、`scripts/dev-doctor.sh` でずれを検査する。Docker の socket はコンテナに渡さない | slapex と同じやり方で、ホストに入れるものを増やさない。project 名を固定すると、git worktree が違っても image と cache を共有できる。版を固定するのは、手元と CI で結果を揃えるため（`golang:1.26` の tag は手元では 1.26.4 を指していて、CI の 1.26.11 とずれていた）。socket を渡さないのは、コンテナからホストの Docker を操作させないため |
| D16 | macOS 固有の挙動（unix socket のパス長、ファイルロック、プロセスの切り離し、`$TMPDIR`）は、コンテナで `GOOS=darwin` 向けにクロスビルドしたテスト用バイナリを Mac で実行して確かめる（`scripts/test-darwin.sh`）。CI は Linux だけ。macOS のランナーを足すかは M2 で検討する。M2 では足さないことにした（§11-10）。注: M5 で、CI に macOS のランナーを足した（D122）。手元の `scripts/test-darwin.sh` は、そのまま使う | ホストに Go を入れずに、配布先の OS で同じテストを走らせられる。その代わり、テストは実行時に `go` を呼べない（§14.1 の制約） |
| D17 | gitignore 対象の local 設定（`.claude/settings.local.json` など）は、`.worktreeinclude` に列挙し、`scripts/worktree-setup.sh` で main worktree から worktree へコピーする | 作業ごとに git worktree を切るので、local 設定（追加フォルダ、ほかのリポジトリへの書き込み禁止）が worktree に引き継がれない。slapex の decision log 0051 と同じ方式で、コピーする対象を allowlist で明示する。raw secret を含むファイルは載せない |
| D18 | 通常の `scripts/dev-doctor.sh` は本物の `op` を実行しない。PATH にあるかどうかだけを見る。`op` のバージョンの確認（`op --version`）は `--e2e` を付けたときだけ行い、`--e2e` の実行にはユーザーの確認が要る。「本物の `op` を呼ぶ操作は必ずユーザーに確認する」という規則に、例外は作らない（2026-11-27） | `op --version` は sign-in も承認ダイアログも伴わないが、例外を認めると規則の線引きが曖昧になる。doctor はセッションの開始時に毎回実行するものなので、確認なしで実行できる内容に留める。PR #3 のレビューで、規則と手順の食い違いとして指摘された |
| D19 | E2E 用 PAT は 1Password だけに置き、E2E は本物の `op` で読む。raw の値を、環境変数、ファイル、コマンドライン引数に置かない。op のモックの fixture にも渡さない（2026-11-27）。ハーネスが本物の `op` をどう呼ぶかの細部は M4 で決める（§11-9）。注（2026-12-24）: 決まった（門は D114、参照の置き場所は D115） | op のモックの fixture はファイルか環境変数なので、PAT を渡すと raw の値を置くことになる。本物の `op` で読めば、E2E は本番と同じ経路（1Password → hub → upstream）を通る。値の置き場所を1つに絞ると、漏れる経路も減る |
| D20 | relay と hub が PATH に補うフォルダ（`/opt/homebrew/bin`、`/usr/local/bin`）は、PATH の**末尾**に足す。既存の要素より前には置かない（§5.1）。足す順番は `/opt/homebrew/bin`、`/usr/local/bin` で、すでに PATH にあるフォルダは足さない。補うのは relay と hub 自身のプロセスの PATH で、利用者の環境は変えない。補うフォルダは、テストで差し替えられる形で実装する（実装の形は M3 で決める）。あわせて、テストは `op` を名前で実行する前に、解決先が op のモックであること（モックを置かないテストでは、解決先が何もないこと）を確かめる（§14.1）（2026-11-27） | 利用者の PATH を尊重する。利用者が PATH の前のほうに置いた `op` や `docker` を、補ったフォルダのものが押しのけない。もう1つは、テストの事故を防ぐため。開発機の Mac には本物の `op` が `/opt/homebrew/bin` にあり、先頭に補うと、PATH の先頭に置いた op のモックより先に本物が見つかって、承認ダイアログが開く。コンテナと CI には本物の `op` がないので、この誤りは Mac でしか表に出ない。asahimaru の修正は先頭に足していたが、目的（GUI 経由の狭い PATH で `op` と `docker` を見つける）は末尾でも満たせる。PR #4 のレビューで指摘された。末尾に足すだけでは守れない場合が1つある: op のモックを PATH に置かないテスト（`op` が見つからない場合の確認など）は、補ったフォルダの本物の `op` に届く。そのため、補うフォルダをテストで差し替えられる形にする。引き換えに、GUI 経由の狭い PATH では、`/usr/bin` にもあるコマンド（`git` など）は system のものが先に見つかり、ターミナルから起動したときと解決先が変わりうる（§5.1）（M3 で決まった実装の形は D92。§5.1、§14.1） |
| D21 | hub は、socket で受けるパスを `/mcp` と `/_relay/health` に限り、転送先のパスを config の `path` に固定する。クライアントのヘッダは、`Content-Type`、`Accept`、`Last-Event-ID`、`Mcp-` で始まるものだけを通す。「中継は中身を解釈しない」（§15）は、JSON-RPC の本文についての原則として残す（2026-11-27） | github-mcp-server は、URL のパスでも toolset を選べる。`X-MCP-Tools: issue_read` を付けていても、`/x/all` は 94 tool（`merge_pull_request` を含む）を返した（PR #6 のレビューでの実測）。任意のパスやヘッダを通すと、§5.2 の「絞り込みは `[inject.headers]` だけで行う」が成り立たない。ヘッダを許可したものだけにすると、upstream ごとの危ないヘッダを hub が知らずに済む。§5.2 の方針から導かれるので、既存の判断の変更ではない。採らなかった案: すべて通し、危ないものだけ落とす（実装の後の正確な範囲は D69 と §15）（M3 で `/_relay/stop` を足した。POST だけで、state dir と socket の結びついた hub だけが受け、本文の key が合えば signal と同じ手順で止まり始める。upstream に渡さず、ヘッダを注入しない。socket に届く同じユーザーのプロセスなら誰でも止められる。D77、§4.2。ヘッダの決まりは変えていない。補い: key が合えば 202 を返すが、止まり始めるのは、hub の終わりがまだ決まっていないときだけ。すでに止まる途中などのときは、202 だけを返す） |
| D22 | M1 に、前景で動く最小の `hub` サブコマンド（`mcp-repo-relay hub --config <file> --socket <path> [--name <n>]`。§8）と、SIGINT と SIGTERM での停止を入れる。引数は内部用で、M2 で変わりうる（2026-11-27）。M2 で、relay が渡すフラグ（`--key`、`--lock-fd`、`--config-stdin`、`--config-sha256`）が入った（PR #49。§8） | 手で動かして確かめられ、M4 の準備にもなる。M3 の「シグナル処理」のうち、停止のきっかけをつなぐ部分だけを前に出す。採らなかった案: hub の組み立て（`hub.Run`）だけを作る |
| D23 | secret は、`op read` を参照ごとに呼んで解決する。M4 の確認で、続けて読むと承認が複数回求められると分かったら、`op inject` で一括して解決する形に切り替える（§5.3）（2026-11-27）。注（2026-12-24）: M4 では、続けて読む確認を行わなかった（D100）。材料がないので、切り替えるかは未決のまま | 失敗した呼び出しが失敗した参照なので、`op` の文言を読まずに特定できる。stdout が値そのもので、出力から値を切り出す工夫が要らない。op のモックが対応済み。切り替えで変わるのは `op` provider の中とモックだけ（provider は参照をまとめて受ける）。GitHub のプリセットは secret が1つなので、どちらでも差が出ない。採らなかった案: 最初から `op inject` |
| D24 | config のスキーマは §5.2 のとおり。`command`、`${port}`、`ready_path`、`ready_timeout` を足し、`path` に既定値 `"/mcp"` を置く。未知のキー、kind に合わないキー、使われない secret はエラー。`docker_args` は入れない。docker で `[inject.env]` に `PATH`、`HOME`、`DOCKER_` で始まる名前を書くことと、`command` の相対パスは、エラー（2026-11-27） | `${port}` で渡せば、port のフラグの名前を hub が知らなくて済む。ready 判定の URL は upstream ごとに違う（GitHub は well-known）。未知のキーなどをエラーにするのは fail-loud で、打ち間違いを黙って無視しないため。`docker_args` は、ローカルの Docker Desktop では不要の見込みで（M4 で確かめる。注（2026-12-24）: 要らないことを確かめた。§11-8）、`-v` や `--network host` を config から足せる口は、後から足せるが消しにくい。docker の `[inject.env]` は docker コマンドの環境にも重なるので、その接続先や設定を config から変えさせない。引き換え: コンテナの `PATH` と `HOME` を config から設定できない（守りとしては補助で、config を書ける人は `image` で任意のコードを動かせる）。`./bin/server` の形は書けない（基準のフォルダを決めずに済む。後から足せる） |
| D25 | docker の upstream は `--pull=never` で起動し、image が手元になければ失敗させて `docker pull` を案内する（自動で pull しない）。image の有無は、secret の解決より前に `docker image inspect` で確かめる（2026-11-27） | pull は時間が読めず、host の起動 timeout に当たる。事前に確かめないと、初めての利用者は 1Password を承認した後に「image がない」で失敗する。事前の確認は、「secret の解決の前は何も実行しない」の唯一の例外。採らなかった案: 自動で pull する（いまの wrapper と同じ） |
| D26 | M1 では、運転中に upstream が終わったら、hub も終わる（§6.3）。M2 で relay の動きを決めるときに見直す（2026-11-27）。見直した（D64）。D26 は変えない | fail-loud で、落ち続ける upstream で起動し直しを繰り返さない。引き換え: upstream が落ちるたびに、次の hub の起動で 1Password の承認がもう一度出る。開いているセッションは、relay が hub を起動し直さない限り切れる。回数を限った起動し直しは、後から足せる。採らなかった案: hub が secret を持ったまま upstream を起動し直す（実装の後の正確な範囲は §6.3） |
| D27 | exec の upstream に渡す環境変数は、最小限（`PATH`、`HOME`、`TMPDIR`、`USER`、`LANG`）と `[inject.env]` だけ（同じ名前は `[inject.env]` が勝つ）。通す名前を config に並べる方法は、必要になったら足す（2026-11-27） | hub の環境は、最初に hub を起動した host しだいで変わる。`GITHUB_*` が紛れると tool が黙って減る（§11-1）。引き換え: proxy の要る環境では、値を `[inject.env]` に固定で書くことになる。採らなかった案: hub の環境を継ぐ |
| D28 | exec 方式の port の取り合いで残る危険（§7 の「exec 方式の port」）を受け入れ、§7 に明記する（2026-11-27）。残る危険の記述は、2026-12-01 に訂正した（D52）。窓を閉じる手は、2026-12-01 に決めた（D53） | GitHub のプリセットは docker で、当たらない。exec は、偽 upstream での検証と、docker を使わない upstream のために要る。残る危険は、同じユーザーに限られる unix socket の前提（§7）より重い: 相手に渡るのは raw の token で、相手は別のユーザーのプロセスでもよい。hub が選んだ port を別のプロセスが先に取ることを防ぐ汎用の手は見つかっていない（listener の持ち主を調べるのは OS ごとの実装になり、fd を渡す方式は upstream の対応が要る）。採らなかった案: exec を v1 から外す。exec では secret の注入を断る |
| D29 | hub は、子プロセス（`op`、`docker`、exec の upstream）の実行ファイルを、渡された環境の PATH だけで探し、絶対パスで起動する。PATH の空の要素と、絶対パスでない要素は、解決に使わない。hub が起動する子プロセスに渡す PATH からも、同じ要素を除き、除いたときは、hub のログ（stderr）に、何を除いたかを1行出す（secret は含まれない）。決めるのは hub の分だけ。relay が `git` などをどう解決するかは M2 で、PATH の補完の実装の形（自身の環境を書き換えるか、子に渡す環境だけを組み立てるか。relay と hub のどちらが補うか）は M3 で決める（D20 のまま）（2026-11-27。子に渡す PATH の部分は 2026-11-28）。relay の分は M2 で入った: relay は、受け取った PATH から空と相対の要素を除いたものだけで `git` を探し、PATH は補わない（設計メモ `docs/design/m2-relay.md` §4.1。PR #44、#62） | 解決先が、hub の cwd（M2 以降は repo root）に置かれたファイルに左右されない。今いるフォルダの同じ名前のコマンドが、子の側の解決で意図せず実行されるのを防ぐ。相対の PATH に頼る upstream が自分の中で失敗したときは、ログの1行で原因を追える。テストが、解決先を実行の前に確かめられる（D20 のテストの決まり）。hub は渡された環境を読むだけで、要素を足さず、順番も変えないので、M3 のどの案とも両立する（M3 で決まった補完の形は D92: cli の入口で、自分が使い子に渡す環境を1回組み立てる。自分の環境は書き換えない。relay も補った PATH で `git` を探す。§5.1） |
| D30 | hub の終了コードに、3（運転中に upstream が終わった）と 4（upstream の後始末に失敗した。プロセスかコンテナが残っているかもしれない）を足す（§8）。後始末に失敗したら、どの経路でも 0 以外（4）で終わり、残っているかもしれないものをログに出す（2026-11-28） | 3 は、起動の失敗（2）と区別するため。4 は fail-loud: 何かが残ったかもしれないのに、0 で静かに終わらない。1〜3 は「なぜ止まったか」、4 は「止まった後に何かが残っているかもしれない」で、利用者が次にすること（残りを確かめて消す）が違うので、別の番号にする。元の原因が何であっても 4 を優先し、元の原因はログに残す |
| D31 | secret の解決の上限は 90 秒。M4 で、本物の `op` の承認の時間切れを測って見直す（2026-11-27）。注（2026-12-24）: M4 では測らなかった（D100）。90 秒のまま | `op` の承認待ちを含む。期限切れの後、`op` を止めて戻るまでに、最悪で 2×`KillGrace` + 1 秒（既定で約 5 秒）かかる。relay の待ち時間（§6.2）は、これらと、docker の `image inspect`（最大 10 秒）と `ready_timeout` の合計より長くする |
| D32 | TOML の parser は `github.com/BurntSushi/toml`。parser の文言は利用者に見せず、行番号と自前の文言だけを出す（2026-11-27） | parser の文言には、引用符を付け忘れた値の先頭（場合によっては全体）が出る（PR #6 のレビューでの実測）。誤って貼られた raw token を、エラーやログに写さない |
| D33 | hub は、socket の親フォルダが、自分の所有で、ほかのユーザーから見えない（mode の group と other が 0）ことを求める。そうでなければ、エラーで止まる。**`hub --socket` を `/tmp` の直下などに向けると失敗する**（2026-11-27） | bind の直後の socket は umask どおりの mode で、0600 にするまでの間、ほかのユーザーから接続できうる。親フォルダが自分だけのものなら届かない。§7 の「state dir も 0700」と同じ前提で、M2 が作る state dir では当たらない |
| D34 | **hub は、upstream が決められるバイト列（応答の中身、upstream が送ったヘッダ、それを引用する Go のエラーの文言）を、自分が書くもの（ログ、エラー、hub が返す応答）に出さない。secret を伏せる仕組みには頼らない。** 転送の失敗は、固定の分類と型の名前だけをログに出し、`net/http` の `ErrorLog` は文言を捨てて固定の1行を出す。Go の `http.Transport` が標準の `log` に出す `Unsolicited response ...` は、hub のプロセスの入口（CLI の `hub` サブコマンドの入口）が、hub を動かす前に、標準の `log` を中身を出さず固定の1行だけを出す writer に向けて塞ぐ。keep-alive はやめない。hub のプロセスでは `slog.SetDefault` を使わない。upstream の応答そのものは、クライアントにそのまま返す（§7、D21 の範囲）。ここで言う「upstream のバイト列」は、HTTP の応答と、それを引用するエラーの文言。upstream の子プロセスの stdout と stderr は別で、解決した secret を伏せてからログに出す（§7 の「config に直接書いた token」の範囲）（2026-11-30） | upstream は、受け取った `Authorization` を写して返しうる。Go の transport や parser は、壊れた応答をエラーの文言に引用し、`http.Transport` は idle の接続に来たバイト列を標準の `log` に引用する（PR #9 のレビューが、どちらもダミーの token が出ることを再現した）。secret を伏せる仕組みは解決した secret しか知らず、config に直接書かれた token は伏せられないので、伏せるのではなく出さない。keep-alive をやめても経路は狭まるだけで消えず、upstream に届くヘッダ（D21）が変わる。slog の既定と標準の `log` はつながっているので、`slog.SetDefault` は標準の `log` の向け先まで変える |
| D35 | config の検証で、`upstream.image`、`upstream.command`、`upstream.args` の NUL を断る（`[inject.env]` の値と同じ）（2026-11-30） | NUL を含む引数は exec で必ず失敗する。起動のとき（secret の解決と 1Password の承認の後）ではなく、config を読んだときに、キーつきで知らせる（fail-loud。承認より前に直せる誤りを出す） |
| D36 | config の検証で、`upstream.path` と `upstream.ready_path` の `%` を断る（v1）。percent-encoding が要る upstream が出てきたら、そのとき意味を決めて緩める（2026-11-30） | `%` を書いた人が percent-encoding を意図したかどうか（`%2F` を `/` の escape として送るか、`%` という文字として `%252F` で送るか）を決めていない。hub の転送は、書かれたとおりのパスとして扱い、`%` を `%25` で送る。決める前に通すと、意図と違うパスを黙って叩きうる。決まった当初は、ready の確認が `%` を escape として読み、`%` を含む `path` では転送先と ready の確認先が別のパスになる食い違いもあった（D41 で ready の確認の URL の組み立て方を転送と揃えたので、この食い違いは消える）。D41 の後も、`%` の意味を決めるまでは断る |
| D37 | upstream の後始末（停止と、起動の失敗の後の片づけ）の時間の上限は、exec が `StopGrace` + 10 秒、docker が `StopGrace` + 30 秒。docker は全体の期限を1つ置き、各コマンドの上限を残り時間で切り、最後の確認の `docker rm -f` に 10 秒を取り置く。期限に当たったら、残っているかもしれないとして終了コード 4（D30）。hub が止まるまでの全体の上限（既定で exec 約 28 秒、docker 約 48 秒。§8）を、relay と `stop` が hub を待つ時間の根拠にする（2026-11-30） | 上限を置かないと、Docker の daemon が固まったときに最悪で約 `StopGrace` + 60 秒かかり、それより短く待つ側（M3 の `stop`、launchd）が hub を kill すると、コンテナが残って終了コード 4 も出ない。上限が1つの数字なら、待つ側が時間を決められる。各コマンドの上限を縮めて 10 秒に収める案は、遅い Docker Desktop で、残っていないのに「残っているかもしれない」になる誤りが増えるので採らない（M3 の注: 28 / 48 秒は、段ごとの待ちの予算の和で、hub 全体の上限ではない。期限のない待ち（`Drain` の最後、記録の fsync）がある。§8、設計メモ `docs/design/m3-lifecycle.md` §4.5、§6.3。`stop` は、POST を送った時から `StopBudget` + 10 秒で見るのをやめる。D96） |
| D38 | exec の upstream に渡す最終の環境（基本の変数に `[inject.env]` を重ねた後）の `PATH` にも、出どころを問わず、空の要素と相対の要素を除く掃除をかける（D29 の続き）。`[inject.env]` の `PATH` で除いたときのログは、除いた数だけを出す。実行ファイルの解決は hub の PATH のまま（§5.1）（2026-11-30） | D29 の「hub が起動する子に渡す PATH」を文字どおりに守る。重ねる前だけに掛けると、`[inject.env]` に書いた相対の要素が子に届く。除いた要素は config の値なので、token を書きうる値の扱い（§7 の「config に直接書いた token」）に揃えて、ログには出さない |
| D39 | `op` が失敗したときにログに出す stderr の最後の行（表示専用。§5.3）に、形の正しい `op://` の参照が含まれうることを受け入れる（2026-11-30） | 参照は secret ではなく、エラーの文言にも同じ参照が出る。この行を作るのは `op` の失敗だけで、`op` は形を確かめた参照でしか起動しないので、`env:` の名前や値、貼り間違えた token が入る経路はない |
| D40 | `hub` サブコマンドのログの既定のレベルは Info（§8）（2026-11-30） | warn（PATH の掃除）と error（後始末の失敗、secret の失敗）が既定で出ないと、D29 と D30 の「ログに残す」が成り立たない。upstream の子プロセスの出力は Info で出るので、既定が warn だと、起動の失敗の原因（upstream 自身のエラー）が利用者に見えない |
| D41 | upstream の ready の確認の URL は、文字列をつないで parse せず、scheme、host、path を分けて組み立てる（2026-11-30） | 文字列をつないで parse すると、`!`、`'`、`(`、`)`、`*`、`[`、`]` を含むパスで、転送と ready の確認が upstream に送るバイト列が違った（PR #19 のレビュー）。転送の側と同じ組み立て方に揃える。`%` は D36 のまま断る |
| D42 | race detector のもとで、テストが起動する子のうち、テスト用の代役（偽 upstream、偽の `docker`、package 専用の upstream の役、`tools/mcp-host-probe` の子）には `GORACE=atexit_sleep_ms=0` を渡し、終了のたびの約 1 秒の眠りを切る（helper は `internal/testutil/raceexit` の `Entry` と `Env`。偽の `docker` の shim は自分で設定する。op のモックはシェルスクリプトなので要らない）。製品のコードを子として動かす役（`internal/cli` の hub の役。M2 では relay）と、子の環境を厳密に比べるテストには渡さない。子を起動して出力を集める harness は、集めた出力を `raceexit.RequireNoReport` に渡し、race の報告（`WARNING: DATA RACE`）があればテストを落とす。渡していない子を使う、時間に余裕のないテスト（「`ready_timeout` より十分早く戻る」、`docker stop -t 1` など）は、`StopGrace` を 2 秒以上、時間の上限を 10 秒程度にする（2026-11-30） | race つきのバイナリは、終了コード 0 で終わるたびに約 1 秒眠る（`GORACE` の `atexit_sleep_ms` の既定）。テストはテスト用バイナリ自身を子として起動し直すので、子ごとに積み上がり、時間に頼るテストが不安定になる（切ると、2 CPU で race つきの全体が約 119 秒から約 53 秒になった）。製品のコードの役に渡さないのは、その眠りが、処理の後に遅れて起きる race を見つける最後の機会だから（渡すと、`hub.Run` が戻ってから 300ms 後の race を、`internal/cli` のテストが見逃した。PR #25 のレビューの実測）。子の中の race は、子の stderr に報告が出て、終了コード 0 の代わりに 66 で終わるだけで、親が終了コードや出力を見ていなければ見逃されるので、harness が出力を確かめる |
| D43 | `hub` サブコマンドは、SIGINT、SIGTERM に加えて、SIGHUP でも後始末をして止まる（D22 に足す。D22 の「SIGINT と SIGTERM」を広げる）（2026-11-30） | 前景の hub の端末（ssh、ターミナルのタブ）を閉じると SIGHUP が届く。Go の既定では SIGHUP で即死し、後始末がされず、upstream（自分の process group にいて SIGHUP を受けない）と socket が残る。relay が hub を切り離して起動する（M2。§6.2）と、端末からは来なくなるが、足しておいて害はない（M3 で見直し、変えなかった: 切り離した hub も SIGHUP で止まる。D86） |
| D44 | `hub` サブコマンドは、最初の停止の signal で停止を始め、2回目以降の signal は、upstream の後始末が済むまで無視する（warn をログに出す）。signal は、プロセスが終わるまで捕まえたままにする。後始末が固まったときの強制終了の口は M3 で検討する（2026-11-30） | 後始末（hub が上限で区切る。§8）を必ず最後まで済ませるため。Ctrl-C を続けて押して後始末の途中で止まると、upstream が残る。捕まえたままにするのは、hub の処理が終わった後に来た signal で、終了コードが signal による死に変わらないようにするため。引き換え: 後始末の途中の hub を止める手段は、上限まで待つか、SIGKILL（upstream が残りうる）になる（M3 の結論: 強制終了の口は作らない。D86。`/_relay/stop` の受け付けは最初の signal と同じに扱う。D77） |
| D45 | `hub` サブコマンドの signal は、`internal/cli` の、そのサブコマンドの入口で捕まえる（`main.go` では捕まえない）（2026-11-30） | テストは、サブコマンドの入口を直接呼んで、テスト用バイナリを hub のプロセスとして動かす。`main.go` に置くと、本番の配線をテストで確かめられない（D34 の標準の `log` と同じ理由）。relay は止まり方が hub と違いうる（M2 で決める。§12。M2 で決まった: D73。PR #62）。採らなかった案: `main.go` で signal を context につなぐ |
| D46 | `hub` サブコマンドは、SIGPIPE を、誰も読まない別の channel で受ける（Go の `signal.Notify`）。停止の signal にはしない。`signal.Ignore` は使わない（2026-11-30） | Go は、stdout と stderr への書き込みが EPIPE になると、SIGPIPE でプロセスを終わらせる。stderr の読み手がいなくなると（hub の出力を `tee` に流して Ctrl-C を押し、`tee` が先に終わるなど）、hub が後始末の前に即死し、upstream と socket が残る。受けていれば、書き込みが EPIPE を返すだけになり、後始末は進む。停止の signal にしないのは、クライアントが切れた socket への書き込みでも SIGPIPE が届くため。`signal.Ignore` の SIG_IGN は、exec をまたいで子（upstream）に継がれる |
| D47 | `hub` サブコマンドが、分類できないエラー（Phase つきのエラー（`hub.Run` が返すはずの型）を1つも含まないもの、知らない Phase のもの）で終わった場合も、終了コードは 4（2026-11-30） | 起きないはずの場合だが、1（何も起動していない）や 2（起動に失敗し、後始末は済んだ）を名乗ると、待つ側が残りを探さなくなる。4 なら、何も残っていなくても、待つ側の反応（残りを探す）は無害。専用の番号を足すと、起きないはずのことのために契約が増える。表示（従の決まり）: `hub.Run` が返したエラーそのものがその型でないときは、文言を出さず、固定の文言と型の名前だけを出す。どこから来たか分からないエラーの文言は、upstream のバイト列を引用しうる（D34。§8） |
| D48 | 終了コード 2 は、Go の runtime による終了（panic、fatal error、SIGQUIT）でも出る。このときは後始末がされず、upstream や socket が残りうる。番号は変えない（D30 のまま）。hub の終了を待つ側（relay、`stop`）は、1 以外の 0 でない終了では、upstream や socket が残っていることがあるとして、残りを探す（2026-11-30） | runtime の終了コードは hub から変えられず、起動の失敗の 2 とぶつかる。番号を変えると D30 の変更になる。待つ側が残りを探すのは、何も残っていなくても無害（M3 の注: `stop` は hub の親でなく終了コードを受け取れないので、終了コードでなく記録で知らせる。残りは自動では消さない。D76） |
| D49 | docker の upstream では、`${port}` と、コンテナの側の port（公開する port）は、どちらも `upstream.port`。hub は `args` を読まない（フラグの名前を知らない）。`args` に `--port` を書くなら `${port}` で書く。起動が ready の時間切れで失敗したときだけ、hub は固定の案内（`upstream.port` がコンテナの中で listen する port か、`ready_timeout` が足りているか）をエラーの先頭に足す（2026-11-30） | `upstream.port` を「コンテナの中の listen port」とした config のスキーマ（D24）に合う。hub が `args` からフラグを読むと、upstream ごとのフラグの名前を hub が知ることになる（`${port}` を入れた理由と逆）。config の検証で `args` の `${port}` を必須にできないのは、GitHub のプリセットが `--port` を書かずに既定の 8082 に頼るため。引き換え: 食い違うと、upstream は公開していない port で listen し、ready にならないまま `ready_timeout` で失敗する見込み（本物の Docker では確かめていない。M4。[docs/manual-test.md](docs/manual-test.md) の #30。注（2026-12-24）: M4 では行わなかった。D101）。案内を ready の時間切れだけに付けるのは、`docker port` が答えるのは `-p` で公開した対応表で、中で誰が listen しているかに依らず、その段の失敗（127.0.0.1 の1行以外の答え、時間内にコンテナができない）は port の食い違いでは起きないため。案内には定義の値を入れない |
| D50 | docker の upstream のコンテナ名は `mcp-repo-relay-<server 名>-<乱数8桁の16進>`、label は `mcp-repo-relay.server=<server 名>`（2026-11-30） | 乱数の部分で、同じ server の hub が2つあってもコンテナ名が重ならない。名前と label は、後始末の失敗のログ（`docker rm -f <name>` で消せる形）と、hub が kill -9 されたときの掃除（M3）の手がかりになる（key の label は M2 で足す。M2 で入った: `mcp-repo-relay.key=<key>`。PR #49）。引き換え: 乱数の部分が既存のコンテナと重なると（2^-32）、起動が失敗し、その後片づけが相手のコンテナを消しうる。確率から見て受け入れる（M3 の注: M3 では、掃除でなく知らせるだけの手がかり。記録の名前（乱数を含む）と label が合えば、その hub が使った Docker の上でだけ、その記録のコンテナと言える。`doctor` が「記録のコンテナ」と出す。D76、D97、§7 の「残った upstream」） |
| D51 | hub は、`/mcp` のリクエストの本文を最後まで受け取ってから upstream に渡す。`Content-Length` を付けて渡し（chunked で受けたものも）、本文は解釈しない。本文がそろうまで、upstream には何も送らない。1件の本文の上限は 64 MiB（hub の定数。upstream の上限には合わせない）。超えたら、upstream に渡さずに 413（`X-Relay-Error: request_too_large`）で断り、接続を閉じる（`Content-Length` で分かるときは、読む前に断る）。本文を読めなかったとき（壊れた chunked）は、upstream を呼ばずに 400（`bad_request`）を返す。本文のあるリクエストを upstream に2回送らない（受け取った本文から送り直せる形にしない）（2026-12-01） | 受け取りと転送が1つの読み手を共有していると、upstream が本文を読み終える前に応答を始めたとき、Go の HTTP server がまだ読み終えていない本文を閉じ、upstream への転送が失敗して、200 の応答が途中で切れた（upstream も本文の途中までしか受け取れないことがある）。クライアントも upstream も書き終えてから読む組では、互いを待って固まった（`Drain` まで解けない）。本文の途中で止まった、または接続を切ったクライアントのリクエストも、途中まで upstream に届いた（注入したヘッダごと）。最後まで受け取ってから渡せば、どれも起きない（PR #27 のレビューと比較で再現し、確かめた）。MCP の POST の本文は1つの完結したメッセージ（か batch）で、流しながら送る使い方はない（MCP の Go SDK のソースで確かめた。仕様の原文は確かめていない）。採らなかった案: full duplex（受け取りながら渡す）。応答は切れなくなるが、upstream が応答を返し終えた時点でクライアントが本文を送り終えていないと、その接続のその後のリクエストが 502 を返し続ける失敗を持ち込み、本文を読まずに即答する upstream で遅くなり（400 件で 0.08 秒が約 2.8 秒）、固まる場面は解けない。上限は、壊れたクライアントが hub のメモリを使い切るのを防ぐ安全弁。upstream の上限（github-mcp-server は 5 MiB）に合わせると、hub が upstream ごとの決まりを知ることになるので、どの upstream の上限よりも大きくした。引き換え: 本文がメモリに載る（同時に転送中のリクエストの本文の合計。本文はそのリクエストの応答が終わるまで放さない。§7）。応答が来るまで本文の残りを送らないクライアントは、`Drain` まで止まる（MCP では起きない使い方） |
| D52 | §7 の「exec 方式の port」の、残る危険の記述を訂正し、docker 方式についての記述を「docker 方式の port」の行に分ける（D28 の文面は、当時の記録として変えない）。D28 の受け入れは、窓を閉じる手が決まるまで、そのままにする。閉じる手は、M2 の設計の前に調べる（起動のときと、運転中・終了のときの両方の窓。調査メモは `docs/investigation/m1-port-window.md`）。どの手を入れるかは、その結果を見てからユーザーが決める（2026-12-01 に決めた。D53）。docker 方式についての前提（Docker が、公開した host の port を持ち続ける）と、docker での運転中・終了のときの窓は、§12 の M4 で、本物の Docker で確かめる。前提が崩れたら、docker 方式を勧める文を見直す（2026-12-01）。勧める文は D74 で置き換えた。注（2026-12-23）: M4 で確かめた。結果と決定は D105 | 2026-11-27 の記述は、守りが効く範囲を実際より広く書いていた（PR #31 のレビューとその後の確認での実測。Linux と macOS）。(1) 「upstream が生きたまま bind に失敗した場合は防げない」は狭い。bind の前の upstream も生きているので、先に port を取ったほかのプロセスが ready の確認に答えれば ready になり、upstream が bind に失敗して普通に終わる場合も、hub が終了を検知するまでの要求は相手に届く。相手の応答はクライアントに返る（応答を偽れる）。(2) 「終わった後は転送しない」は不正確で、正しくは「終了を検知した後は」。upstream が port を手放してから検知するまでの窓が、運転中・終了のときにもある。(3) 「docker 方式は当たらない」と言えるのは、起動のときの窓だけで、それも Docker が host の port を持ち続けるという前提（本物では確かめていない）のもと。運転中・終了のときの窓は、docker にもありうる。閉じる手を決める前に記述を直すのは、利用者が読む記述が、守りを実際より広く見せていたため。M2 の設計の前に調べるのは、M2 の relay が、hub が ready になった直後に `initialize` を送る見込みで（§4.3）、そうなれば起動のときの窓は、場面が成り立てばほぼ確実に当たり、M2 で重くなるため。調べる範囲を両方の窓にするのは、前に挙がった「ready のときに port の持ち主を確かめる」形では、運転中・終了のときの窓が閉じないため。採らなかった案: 記述だけを直して、閉じる手を調べない |
| D53 | exec 方式の port の窓を、listener の持ち主の確認で閉じる（調査メモ `docs/investigation/m1-port-window.md` の案 X、A1b'）。hub は、upstream の port で listen しているものが、hub が起動した upstream の process group のものかを OS に問い合わせる（ready のときと、接続を張るたび）。D28 で受け入れた線を、「別のユーザー」と「hub の session の外の同じユーザー」まで引き上げる。hub の session の中（hub が session leader なら、hub の子孫）は守りの外。実装は M2 の最初の PR（M2 で入った。PR #46、#48）。M2 の設計で、前提（relay が hub を session leader として起動する）と細部（前景で動かす hub（`hub` サブコマンドを端末から起動する形。同じ session のほかのプロセスが守りの外に残る）の扱い、起動のときと運転中に確認が失敗したときの振る舞い、macOS の手段、upstream に課す規則、exec での注入を opt-in にする手を併せるか。調査メモ §9 の判断点 1、3〜6、9 を参照）を決める。macOS の手段について、調査メモの推奨は libproc を cgo なしで呼ぶ形。実装が入るまでは、D28 の受け入れのまま。docker 方式には、この確認はそのままでは効かない見込みで、本物の Docker での確認（M4）まで未確認のまま（docker の窓への手は、決めていない）（2026-12-01。ユーザーの決定）。前提と守りの外は D58 で置き換えた。注（2026-12-24）: docker の窓は M4 で測った（Docker Desktop だけ）。結果と決定は D105 | 実測で言えること: 調査の PoC（A1b。ready のときと、接続を張る前の確認）は、起動のときと運転中・終了のときの場面を、Linux と macOS の両方で 0/10 にした。PoC が upstream に求めたのは、`127.0.0.1` への bind だけ。見込みのこと: 採る形（A1b'。A1b に、同じユーザーに破られた形への直しを足したもの）は組んでおらず、「閉じる」は見込み。A1b' が upstream に求めるのは、`127.0.0.1` ちょうどへの bind と、`SO_REUSEPORT` を立てないこと、hub が起動した process group の中で listen すること（規則の中身は M2 で決める）。新しい依存も cgo も要らない見込み。組んだ後に、調査メモの場面 J、G、G' を含めて当て直す。別のユーザーに破られなかったのは、Linux の1つの組（子が root、相手がふつうのユーザー）の実測で、macOS の別のユーザーは確かめていない。hub の session の中を守りの外にするのは、残る hub の子孫（upstream 自身とその子孫、`op`）が新しく得るものを持たない、という見立てのため。同じ session の同じユーザーまで閉じるのは、port を手放さない手（upstream の対応が要る）だけ。M2 の最初の PR にするのは、relay が hub を session leader として起動することと組で、先に M1 で入れると前景の hub の場合が残り、M2 の決め方しだいで作り直しになるため（調査メモ §9 の判断点 8）。docker 方式では、host の port を持つのが upstream の process group ではなく Docker の側のプロセスの見込みで、この確認はそのままでは当たらない（確かめていない）。採らなかった案: M4 の Docker の確認の後で、exec と docker をまとめて決める。引き上げない（D28 のまま、文書だけ直す）。upstream の対応が要るほかの手（hub が fd を渡す、unix socket で待たせる、など）は、調査メモ §5.4 にある |
| D54 | M2 の実装の PR のうち、MCP host の確認に左右されないもの（持ち主の確認、state dir と lock、hub に足す口、hub の起動）は、確認の前に進める。`server/discover` を扱う PR（stdio の中継）と、それに依る PR、README の host ごとの行は、確認の後。D14 の「M2 の前に確かめる」を「`server/discover` を扱う PR の前に確かめる」に改める（D14 の文面は変えず、D14 の末尾からこの判断を参照する。設計メモ `docs/design/m2-relay.md` §15.1）（2026-12-05。ユーザーの決定は「確認に左右されない PR を先に進める」（持ち主の確認、state dir と lock、hub に足す口、hub の起動を先に進め、stdio の中継の PR は確認を待つ）と、それによって D14 の「M2 の前に確かめる」の文面が変わること。残り（中継の PR に依る PR と README の host ごとの行を確認の後にすること、D14 の文面を変えずに参照を足す形）は設計メモ `docs/design/m2-relay.md` が決めた） | プロセスと OS の扱いは確認に左右されず、先に進められる。D14 が守りたいこと（プロトコルの扱いを host の挙動を見てから決める）は、中継の PR を待つことで守る。引き換え: state dir の置き場所の決め方は、host が relay に渡す環境しだいで直すことがありうる（小さな手戻り）。採らなかった案: 確認の後に始める（D14 のまま）。全部を先に進め、確認の結果で直す |
| D55 | exec の upstream の listener の持ち主の確認（D53）は、ready のときに、upstream の子の process group から `127.0.0.1:<port>` で listen している listener を探し（Find）、新しい接続を張るたびに、張る前と張った後に、同じ listener のままかを確かめる（Recheck）。確認が一度断ったら、以後の転送を断る（latch）。Linux は `/proc/self/net/tcp{,6}` と `/proc/<pid>/fd` を読み（`127.0.0.1:<port>` への接続を受けうる行だけを数え、同じ inode の行は1つに数える）、`SO_REUSEPORT` を試しの bind で見つける。macOS は、公開されている libproc を cgo なしで呼び、`soi_options` を見る。pid の使い回しには、fd を読んだ後に pgid と開始時刻を読み直し、子がまだ reap されていないことを見る。詳細は `docs/design/m2-owner-check.md` §3（2026-12-05。ユーザーの決定は「macOS は、公開されている OS のライブラリを、cgo なしで呼ぶ」の1つ。ready のときと接続を張るたびに確かめることと A1b' は D53。残り（Find と Recheck の形、latch、Linux の読み方と試しの bind、pid の使い回しの直し）は設計メモが決めた） | 調査メモの A1b' の部品と、設計メモの試作の実測（Linux と macOS で、G'（相手が閉じた後も）と隙 A は Recheck が断り、transport を通した G' と当て逃げでは相手に届いたトークンが 0。DoS の行（同じ uid の `[::]` v6only を子の隣に並べた形）では、絞った数え方で Find と Recheck が通った。設計メモ `docs/design/m2-owner-check.md` §3.6）。macOS の手段は、関数名と構造体が公開のヘッダにあり、番号の変わる非公開の trap を呼ばないため。採らなかった案: A1d（受けた側の socket を確かめる）。macOS で生の `SYS_PROC_INFO` を呼ぶ、cgo、macOS では確認しない |
| D56 | 起動のとき（ready）に確認が失敗したら、hub は止まるだけ（終了コード 2。hub の中で起動し直さない）。運転中に失敗したら、以後の転送を断り、upstream を止め、hub も止まる。そのときの終了コードは 3 で、3 の意味を「運転中に upstream を失った（終わった、または upstream の port の確認が失敗して hub が止めた）」に広げる（D30 の 3 の意味の変更）。確認の失敗で upstream が自分を止めることは、hub が `Stop` を呼んだことに数えず、終了コード 0 にしない（2026-12-05。ユーザーの決定は「止まるだけ」「hub も止まる」「3 の意味を広げる」の3つ。終了コード 2 と最後の文は設計メモ `docs/design/m2-owner-check.md` が決めた） | fail-loud で、D26 と揃う。latch がないと、当て逃げを何度でも試せる。relay は自分が起動していない hub の終了コードを知らないので、番号を分ける益が小さい。引き換え: 止まるたびに、次の hub の起動で 1Password の承認がもう一度出る（運転中の分は、relay の起動し直しの上限と、`hub.log` の固定の行で止める。relay のメモ `docs/design/m2-relay.md` §8）。採らなかった案: hub の中で新しい port で起動し直す。その要求だけを失敗にする。hub を止めずに断り続ける。新しい番号 5 を足す（実装の後の正確な範囲は §6.3） |
| D57 | exec のとき、hub は secret の解決の前に、確認の仕組みが働くかを、自分の listener で確かめる。失敗は終了コード 1（何も起動していない）。確認が働かない環境（MCP host の sandbox など）では、exec の hub は起動しない（2026-12-05。設計メモ `docs/design/m2-owner-check.md` が決めた） | 承認より前に直せる誤りを出す。その後の確認の失敗を、『確認が壊れた』でなく『子の listener でない』と読める |
| D58 | **D53 の前提（relay が hub を session leader として起動する）を、hub が exec の upstream の子を子だけの session で起動する（`Setsid`）形に置き換える。** 子の group に入れるのは子の session の中のプロセス（upstream の子孫）だけになり、hub の起動のされ方（relay から、前景のシェルから、テストから）に依らずに、hub の session のほかのプロセス（`op`、前景の hub の同じ端末のほかのプロセス）も守る相手に入る。守りの外は、upstream の子孫に縮む（D53 が『新しく得るものがない』とした相手。同じユーザーのほかの手と root は、この確認の範囲の外のまま）。前景で動かす hub でも守りが効き、専用のフラグは要らない。relay は、切り離しのために hub を `setsid` で起動する（M2）が、持ち主の確認の前提ではない（2026-12-05。ユーザーの決定） | 別の session からの `setpgid` は `EPERM` で、子を `Setsid` で起動すると、J（同じ session のプロセスが子の group に入る）は、hub が session leader かどうかによらず閉じた（Linux と macOS で 5/5。PR #36 のレビューと設計メモの改訂の実測）。hub が session leader かを確かめる仕組みと、前景の hub のフラグが要らなくなる。子の止め方（group への signal）は変わらず、いまのテストがこの形で通った。D53 の理由の欄の「同じ session の同じユーザーまで閉じるのは、port を手放さない手（upstream の対応が要る）だけ」という見立ても、(e) で変わった（upstream の対応なしに、同じ session のプロセスも閉じる）。引き換え: 子は制御端末を持たない（relay から起動した hub の子は、もともと持たない）。端末まわりの振る舞いと、確認の仕組みと組んだ形は、実装の PR のテストで確かめる（設計メモ `docs/design/m2-owner-check.md` §7.4）。採らなかった案: 子は `Setpgid` のまま、hub が session leader でなければ exec を既定で断り、専用のフラグを付けたときだけ警告を出して続ける |
| D59 | exec の upstream は、`127.0.0.1` ちょうどで listen し、port の共有（`SO_REUSEPORT`）を許さない（ready の後に立てることも含む）。確かめは、接続のたびに行う（2026-12-05。ユーザーの決定）。hub が起動した process group の中で listen すること（D53）。守らない upstream は、起動のときか運転中に断られる。github-mcp-server は `--listen-host 127.0.0.1` が必須 | OS で規則を揃える（macOS では wildcard の子の隣に、同じユーザーが `127.0.0.1` で並べる）。接続ごとの確かめの費用は小さい（Linux の試しの bind は約 2µs）。採らなかった案: Linux では wildcard を許す。Linux の試しの bind を ready のときだけにする |
| D60 | exec で secret のヘッダ注入を、利用者の了承つきにする手（調査メモの A7）は、入れない（2026-12-05。ユーザーの決定） | 持ち主の確認が入れば、A7 が足す守りは、守りの外に残る upstream の子孫だけで、了承を書く手間に見合わない。採らなかった案: 入れる（D28 の変更） |
| D61 | macOS 向けのコードの静的な検査（darwin の arm64 と amd64 の `go vet`、darwin の `golangci-lint`）を、Linux の CI と `scripts/dev.sh check` に足す（実行はしない）。macOS のランナーは、M2 では足さない（§11-10。閉じずに、M5 の前にもう一度考える）（2026-12-05。ユーザーの決定は「macOS 向けのコードの静的な検査を、Linux の CI に足す」と、relay の側の「CI に macOS のランナーを足すか: 足さない」の2つ。具体のコマンド（arm64 と amd64 の vet、lint）と `check` に足すことは設計メモ `docs/design/m2-owner-check.md` が決めた。ランナーの時期の範囲は、オーケストレーターの扱い） | 持ち主の確認の半分は macOS の libproc のコードで、`scripts/test-darwin.sh` を回さない PR でも、壊れたことに気づける。費用は Linux のランナーの数十秒。引き換え: macOS での実行は見ない（`scripts/test-darwin.sh` で担保する。D16）。採らなかった案: 足さずに `scripts/test-darwin.sh` に頼る |
| D62 | relay は `hub.lock` の flock を hub に引き渡し（fd 3。`--lock-fd`）、hub は close-on-exec を立てて、終わるまで持つ。lock が取れれば、この key の hub は生きていない（socket が残っていれば stale）。`hub.lock` は誰も消さない（2026-12-05。ユーザーの決定は「hub に引き渡して、hub が終わるまで持たせる」。引き渡しの形（fd 3、`--lock-fd`、close-on-exec）、lock が取れれば hub は生きていないと読むこと、`hub.lock` を誰も消さないことは、設計メモ `docs/design/m2-relay.md` が決めた） | host が relay を起動の途中で打ち切っても、hub が二重に起動されない（承認が二重に出ない）。stale の判定と、M3 の `stop` と `ps` の「生きているか」が lock で済む。引き換え: hub の引数が1つ増え、close-on-exec を忘れると hub が死んでも lock が残る（テストで防ぐ）。採らなかった案: 変える前の README §4.3、§6.2 のとおり、ready で relay が放す（実装の後の正確な範囲は §6.1 と §6.2） |
| D63 | hub の起動が失敗したら、それを起動した relay は state dir の `start-failed` に記録し、同じ hub を待っていたほかの relay は、起動し直さずに失敗で終わる（2026-12-05。ユーザーの決定は「全部が失敗で終わる（承認は最大1回。まれに2回）」。`start-failed` の記録は、設計メモ `docs/design/m2-relay.md` が決めた） | 承認は1回の失敗につき最大 1 回（hub を起動した relay が先に死んだ場合は 2 回）。起動の失敗の多くは利用者の操作が要り、繰り返しても同じになる。引き換え: 一時的な失敗でも、待っていた全部のセッションが失敗する。採らなかった案: 1つだけが1回起動し直す。それぞれが起動を試す（実装の後の正確な範囲は §6.2） |
| D64 | D26 は変えない（hub は upstream を起動し直さずに終わる）。relay は、運転中に hub がいなくなったら、次の要求で hub を起動し直す（承認がもう一度出る）。session を持つ upstream では起動し直さずに終わる。運転中の起動し直しは、key ごとに state dir の記録（`respawns`）で数え、10 分に 3 回まで。前の hub が持ち主の確認の失敗で止まったことが `hub.log` の固定の行（`level=ERROR` の `the upstream was stopped because its port could not be verified`）で分かれば、起動し直さない（2026-12-05。ユーザーの決定は「D26 は変えない。relay が、次のリクエストで hub を起動し直す。回数の上限は server ごとに数える（10分に3回まで）」と、それに添えた限定。「server ごと」を key ごとと言い直したことと、固定の行を印にすること（口 (iii)）は、オーケストレーターの決め（設計メモ `docs/design/m2-relay.md` §14.2）。ほかの細部（記録（`respawns`）の形、session を持つ upstream の扱いなど）は設計メモが決めた）。M2 で入った（PR #64）。確かめる順と、記録を読み書きできないときの終了コード 1 は §6.3 | idle の終了（M3）の後は、どの形でも hub を起動し直すしかない。上限が効く場合、承認の回数が開いているセッションの数に比例しない。引き換え（限定）: 上限は、数分より長い間隔で落ち続ける upstream と、host の自動の起動し直し（そのたびに承認が1回足される）には効かない。窓の長さと回数は目安で、M4 で本物の upstream の落ち方を見て直す（注（2026-12-23）: 見るのは、slapex の移行の最初の数日にした。D108）。採らなかった案: relay ごとに数える。hub が secret を持ったまま upstream を起動し直す（D26 の変更）。relay も終わる（実装の後の正確な範囲は §6.3） |
| D65 | サブコマンドの名前（`ps`、`stop`、`logs`、`doctor`、`init`、`hub`、`version`、`help`）と、将来の候補（`run`、`relay`、`status`）は予約名で、server 名にできない。CLI の形（`mcp-repo-relay <name>`）は変えない（2026-12-05。ユーザーの決定（設計メモ `docs/design/m2-relay.md` の B3 = N1）。一覧は設計メモが決めた） | host の設定が短いまま。予約名は少なく、利用者が付ける名前とぶつかりにくい。採らなかった案: relay を明示のサブコマンドにする（host の設定と移行の手順が変わる）。`--` の逃げ道 |
| D66 | relay が送り直すのは、upstream に何も届いていないと分かるとき（hub に書き切れなかった、`upstream_exited`）だけ、1回。`upstream_not_verified` は、何も届いていなくても、自動では送り直さない（起動し直しに承認が要り、同じ失敗になりうるため）。upstream が idle の接続を閉じた瞬間に重なった 502（`upstream_unreachable`）は、M2 では送り直さない。M4 で、実際に起きるかを見る（見た。下の注）（2026-12-05。設計メモ `docs/design/m2-relay.md` が決めた。502 は、ユーザーの決定（同 B4 = P1））。注（M4 の S1。2026-12-22）: upstream のコンテナの `docker kill` の 0 ms 後に送った要求は、誤りで答えられた（hub は、まだ同じ。誤りの種類は、記録になく、分からない）。E2E のハーネスが自分で作った間合いで、ふだんの利用での頻度は分からない。製品は変えない。ハーネスは、hub が終わるのを待ってから要求を送る。注（2026-12-23。[docs/results/m4.md](docs/results/m4.md) の §6）: (1) S1 の5回目と、確かめ直しの run では、hub が終わるのを待ってから送った要求に、答えが返った。100 秒あけた後の要求にも答えが返った（idle の切断と要求が、ちょうど重なる競合そのものは、確かめていない）。(2) **ユーザーの決定（2026-12-23）: upstream が終わった直後の要求の送り直しは、足さない。** 理由: S1 の4回目がこの間合いに入ったのは、テストの道具が、止めた 0 ms 後に要求を送ったため。ふだんの利用での頻度は分かっていない。送り直しを足すと、書き込みの要求を二重に送らない保証が要り、設計が重くなる。次の要求からは、hub が起動し直されて通る（D64） | `tools/call` を二重に実行しない。502 の頻度が分からないまま D51 の細部（`GetBody` を設定しない）を変えない。採らなかった案（502 について）: hub が `GetBody` を設定する。hub の `idleConnTimeout` を短くする |
| D67 | hub は、本文を読む前に断る応答（404、405、415、503）のうち、本文のある要求への応答にだけ `Connection: close` を付ける。本文のない断りは keep-alive のまま（2026-12-05。ユーザーの決定（設計メモ `docs/design/m2-relay.md` の B8 = H1）。入れる PR は Q2（オーケストレーターの決め）） | 413 の close と一貫し、本文の途中で止まったクライアントにも印つきの応答が届く。relay には、付けても付けなくても実害がない（relay は本文を送り切る）。急がない。採らなかった案: 入れない |
| D68 | relay は key の計算に使った config の内容を hub の stdin で渡し、sha256 を引数で渡す。hub は照らし合わせ、違えば何も起動せずに終わる（2026-12-05。設計メモ `docs/design/m2-relay.md` §5.2 が決めた） | hub が読む内容が、relay が key を計算した内容と必ず同じになる |
| D69 | relay は本文を書き換えず、作り直さない。読むのは設計メモ `docs/design/m2-relay.md` §6.1 の表のものだけ（`id`、`method`、`result` / `error` の有無、`initialize` の応答の版、`Mcp-Session-Id`）。stdout には `json.Compact` を通して1行で書く（2026-12-05。設計メモが決めた） | D14、D21 の範囲の言い直し |
| D70 | relay は hub への接続で keep-alive を切らず、応答を待たずに本文を送り切る（2026-12-05。設計メモ `docs/design/m2-relay.md` §6.3 が決めた） | 切ると、hub の 503 と 413 が書き込みのエラーに化けうる（調査 `docs/investigation/m1-hub-entry-refusals.md`） |
| D71 | relay が作る error は code `-32603` と `data.reason`。hub と upstream のバイト列を入れない（2026-12-05。設計メモ `docs/design/m2-relay.md` §7.4 が決めた）。code の例外（`-32700`、`-32600`）は設計メモ §7.4、`server/discover` への答え（D14 の `-32601`。`data` なし）は同 §10.2 のとおり（2026-12-07。Q3（PR #60）の実装にそろえて、例外があることを書き足した） | D34 を relay に当てる |
| D72 | socket が state dir に収まらなければ `TMPDIR` の下の 0700 のフォルダに置き、選んだパスを state dir に記録する（2026-12-05。設計メモ `docs/design/m2-relay.md` §4.4 が決めた） | host ごとに `TMPDIR` が違っても、同じ state dir の relay が同じ socket を使う |
| D73 | relay の signal は入口で捕まえ、1回目で穏やかに、2回目ですぐ止まる。hub は止めない（2026-12-05。設計メモ `docs/design/m2-relay.md` §9.1 が決めた） | relay には最後まで済ませる後始末がない |
| D74 | §7 の「docker 方式の port」の行の、docker 方式を勧める文を、中立の文に置き換える。token を注入する upstream に、exec 方式と docker 方式のどちらを勧めるかは、M4 で本物の Docker を確かめるまで決めない（2026-12-06。ユーザーの決定）。注（2026-12-23）: M4 で確かめた。結果と決定は D105 | 勧めの根拠（docker 方式には起動のときの窓がない）は、本物の Docker で確かめていない前提に立っている。exec 方式には listener の持ち主の確認（D53）が入り、テストで確かめた。採らなかった案: 勧めたままにして、見直しの条件から「exec に確認が入ったとき」だけを外す |
| D75 | D72 の代わりの socket の名前は、state dir のパスの hash の先頭 16 桁の16進（`sha256("fallback-socket" + "\0" + state dir のパス)`）+ `.sock` にする（2026-12-06。オーケストレーターの判断で、D72 の細部。設計メモ `docs/design/m2-relay.md` §4.4） | key だけで決めると、同じ key を別の state dir で使う2つの環境（`XDG_STATE_HOME` が違う、など）で、lock と記録は別なのに socket のパスが重なり、片方の relay がもう片方の hub の socket を消したり、その hub につながったりしうる。長さは `<key>.sock` と同じで、上限の計算は変わらない。名前が state dir ごとなので、選んだばかりの代わりの socket に答える同じ key の hub は、既知のパスと同じに使う |
| D76 | hub が kill -9 などで終わった後に残った upstream（exec の子、docker のコンテナ）は、プログラムが自動では消さず、知らせるだけにする。手がかり（hub の pid と起動時刻、exec の pid、docker のコンテナ名）を記録し、次の hub が `hub.log` に数で、`ps` と `doctor` が中身と見分け方の案内つきで知らせる。見分けられないものは「分からない」。M3 の完了条件も「消える」から「知らせる」に狭める（2026-12-07。ユーザーの決定。設計メモ `docs/design/m3-lifecycle.md` §5、§13.1 の U1） | 確かめて消す仕組み（Linux の pidfd、docker の `--cidfile` と daemon の確かめ、開始時刻での見分け）を入れても、主に使う macOS の exec では、どのみち知らせるだけになり、記録の前の kill -9 と前景の hub でも成り立たない。pid は使い回されうるので、確かめられない相手を消すと、他人のプロセスを止めうる。引き換え: 片づけは利用者の手になる。採らなかった案: 確かめる仕組みを入れて消す、docker だけ消す |
| D77 | hub に `POST /_relay/stop` を足し、`stop` はこれで hub に止まってもらう。本文は `{"key":"<key>"}` だけ（1 KiB まで。超えれば 413、形が違えば 400）で、key が合えば 202（`{"status":"stopping","pid":<pid>}`）を返し、hub の終わりがまだ決まっていなければ、signal と同じ手順で止まり始める。すでに決まっているとき（前の受け付けの後、`Drain` の間、idle に決めた後、確認の失敗の後、upstream の終了の後）も 202 を返し、新しくは止まり始めない。合わなければ 409（`key_mismatch`）。受け付けは最初の signal と同じ止まり始めの状態を共有し、hub は自分に signal を送らない。呼び手は狭めない（socket に届く同じユーザーのプロセスなら誰でも止められる）（2026-12-07。ユーザーの決定。U2。形は PR #78） | macOS でも止められ、kill の相手を pid で確かめずに済む（止まるのは、その socket で受けている hub 自身）。届く範囲は kill できる範囲と同じなので、守りは弱くならない。引き換え: D21 の受けるパスが1つ増える。採らなかった案: Linux だけ pidfd で signal、何もせずに pid を出すだけ（`stop` が止めるコマンドでなくなる）、呼び手を狭める別の経路や credential |
| D78 | `hub.log` の回転は M3 では入れない。`ps` と `doctor` が大きさを出す。回転は、M4 で本物の upstream のログの量を測ってから決める（2026-12-07。ユーザーの決定。U3）。注（2026-12-23）: 測るのは、M4 ではなく、slapex の移行の最初の数日にした（D108） | 回転を入れると、起動の失敗の写し（§6.2）と、口 (iii) の読み手（§6.3）を壊さない決まり（fd からの写し、印の窓、開き直し）が要る。量が分からないうちに入れない。引き換え: 長く使うと増える。採らなかった案: relay が起動の前に 10 MiB で名前を変える、hub が自分で交代する |
| D79 | `doctor` は、起動を伴わない確かめだけを行う。hub、upstream、コンテナ、`op` を起動せず、記録にある相手に signal を送らない（pid があるかを見る signal 0 だけは送る。D80）。診断のための `git` と `docker` の子（`git rev-parse`、`docker image inspect`、`docker ps`。1回ごとに 10 秒の予算で、期限を過ぎた子は止めて回収する。実時間の上限ではない）は、これに反しない。upstream の起動試験は M4 に回す（2026-12-07。ユーザーの決定。U4。言い方はオーケストレーターの決め）。注（2026-12-24）: 起動試験は、M4 では作らない（D116） | 起動試験は、起動と後始末の契約と、承認の扱いが要る。M3 では、起動しなくても分かること（PATH、config、image、state dir、socket、残り）を出す。引き換え: 起動して初めて分かる問題は見つからない。採らなかった案: secret なしで起動してみる、毎回承認つきで起動する、`doctor --start` |
| D80 | 安全の土台（確かめられない相手に signal を送らない、他人のものを消さない）は、M3 が足す動作（記録、知らせ、運用コマンド、`/_relay/stop`）だけに及ぼす。M1 の監督下の停止（D37、group への signal、D50）は変えない。pid があるかを見る signal 0 は、何も届けないので、この決まりに反しない。「ある」には「使い回された別のプロセスかもしれない」と添える（2026-12-07。オーケストレーターの決め。O-1） | M1 の停止は、hub が自分で起動して見張っている相手への動作で、確かめの前提が違う。signal 0 は `/proc` や libproc を読む形と同じ情報しか得ず、簡単。採らなかった案: M1 の手順にも及ぼす、signal 0 を使わずに `/proc` と libproc だけで見る |
| D81 | hub は、起動のときに残りを問い合わせない（Docker にも pid にも聞かない。前の記録を読んで持ち越すだけ）（2026-12-07。オーケストレーターの決め。O-2） | docker への問い合わせは 10 秒以上かかりうる。そのため、起動の予算（§6.2）と案内が変わる。残りの確かめは運用コマンドが行う: pid があるかの signal 0 は `ps`、`doctor` と、`stop` の終わりの記録の読み直し、Docker への問い合わせは `doctor` だけ。採らなかった案: 次の hub が起動のときに調べる |
| D82 | idle で止まり、後始末も済んだ hub の終了コードは 0（後始末を確かめられなければ 4、確認の失敗が見えれば 3 か 4。§6.3）。§8 の hub の 0 の意味に「idle で止まり、後始末も済んだ」を足す（D30 は変えない）（2026-12-07。オーケストレーターの決め。Y1） | hub の終了コードを受け取るのは、前景で動かした人、テスト、hub を起動した relay（生きている間）で、区別する番号を足す益が小さい。採らなかった案: 新しい番号 5 |
| D83 | hub の本文の読みに期限を付けない。受け付けた `/mcp` の要求の本文の途中で止まったクライアントがいると、hub は idle で終わらない。`idle_timeout` は token の寿命の絶対の上限ではない（開いた SSE も hub を生かす）と §7 に書く（2026-12-08。ユーザーの決定。Y2） | 足しても守りは絶対にならない（開いた SSE が残る）。relay は、host の1行を読み終えてから POST するので、host が行の途中で入力を止めても、hub に未完成の本文を送り始めない。採らなかった案: 本文だけに 60 秒、それを config で変える、idle の判定でだけ一定の時間の後に数えない |
| D84 | idle の時間は、壁時計と monotonic の時計の両方で数え、どちらかの差が `idle_timeout` に達したら（以上）idle にする。基準は同時に取った2つの時刻の組（2026-12-08。ユーザーの決定。Y3） | 眠りの間（monotonic が進まない見込み）と、壁時計の後ろへの飛びの、どちらでも token の寿命が延びない。誤りは早く止まる側に寄る。引き換え: 眠りと後ろへの飛びが重なると延びうる。採らなかった案: 壁時計だけ、monotonic だけ |
| D85 | `stop` は、lock が持たれて health が答えない hub（起動か停止の途中）を、今の config から relay と同じ予算（`StartBudget` + 5 秒。既定で exec 131 秒、docker 140 秒）まで待ち、その間に `ok` になれば止まれの要求を送る。待つことを1行出す。今の config の key でない（古い key、`--all`）なら、待たずに知らせる（2026-12-08。ユーザーの決定。Y4） | `stop` の目的は、いまの token を捨てること。承認待ちの hub は、承認の後に token を持つ。引き換え: `stop` が2分以上戻らないことがある。採らなかった案: すぐ「途中」と知らせる、10 秒ほど短く待つ |
| D86 | 後始末が固まった hub を期限で強制的に終わらせる口（watchdog）は作らない。SIGHUP の扱いも変えない（切り離した hub も SIGHUP で止まる。D43）（2026-12-08。ユーザーの決定。Y5。SIGHUP はオーケストレーターの決め。O-3 の S5） | relay が起動した hub はログをファイルに書くので stderr で詰まらず、upstream の停止（D37）、shutdown、`Serve` の戻りには上限がある。固まりやすいのは前景の hub の stderr で、そこには人がいる（SIGKILL）。切り離した hub に SIGHUP が来るのは、ほかのプロセスが送ったときだけ。引き換え: `Drain` の最後の待ちと、記録の書き込み（fsync）には期限がなく、そこで固まった hub は残る（`stop` は時間切れを知らせるだけ）。採らなかった案: `StopBudget` + 5 秒で終了コード 4、3回目の signal で 4（D44 の変更）、制御端末がなければ SIGHUP を無視する |
| D87 | 運用コマンドの終了コードは 0 / 1 / 2。0 は頼まれたことが済んだ（残りは行で知らせる）、1 は何かをする前の誤り、2 は済まなかった。対象が複数なら 2 が勝つ（2026-12-07。オーケストレーターの決め。Y6） | 残りは、記録と pid の有無（signal 0。docker のコンテナは `doctor` が Docker に聞く）から知らせるだけで消さない（D76）ので、hub の 4（自分の後始末の失敗）と意味が違う。config が読めなくても、記録で選べる対象は続ける。採らなかった案: 「止まったが残りがある」の 4 を足す、0 と 1 だけ |
| D88 | `logs <name>` の相手は、今の config の key の `hub.log`。なければ、記録の repo root と server 名が合うもののうち、起動時刻が新しいもの（同じなら key の順）。ほかの候補の key を1行ずつ出す。log を選ぶためのフラグは足さない（2026-12-07。オーケストレーターの決め。Y7） | config を直した後も、いまの hub のログを先に出す。古い hub のログは、候補の key の state dir の `hub.log` を開けば読める。採らなかった案: 2つ以上なら一覧を出して `--key` を求める、時刻の順に混ぜる、任意の `--key` |
| D89 | `logs` は、既定では hub が自分で書いた行だけを出す（`upstream output` の行を除き、`reading a secret failed` の行の `detail` の欄を落とす。形のない行は除く）。`--raw` で全部（2026-12-08。ユーザーの決定。Y8） | `hub.log` には upstream の出力と、伏せきれない値が入りうる。`logs` は案内される経路で、エージェントも使うので、既定で外に出る量を減らす。ファイルは利用者のもので `cat` でも読めるので、守りの壁ではない。採らなかった案: 全部を出す、絞り込むが `--raw` を作らない |
| D90 | 持ち越しの記録の項目を外すのは利用者で、手で消すのは `leftovers` だけ（その server を使う session がないときに）。`meta.json` は消させない。プログラムは自動では外さない（2026-12-08。ユーザーの決定。Y9） | `ps` と `doctor` を読むだけに保てる。daemon を見分けられない問題も起きない。引き換え: 消すまで、起動のたびに WARN が1行出る。消す間に hub が起動すると、足されたばかりの項目を失うことがまれにある。採らなかった案: lock を持って項目を消す小さなコマンド、pid がないと確かめた exec の項目を自動で外す |
| D91 | 起動のときに前の `meta.json` か `leftovers` が読めない、形が違うときは、`<name>.rejected` に名前を変えて脇に置き（前の `.rejected` は置き換える）、WARN の固定の行を出して起動を続ける。`ps` と `doctor` が、あることを出す（中身は読まない）。行き先が自分の通常のファイルでない、名前を変えられないときは 1（2026-12-07。オーケストレーターの決め。Y10） | この記録は知らせのためのもので、安全の上限の判定（`respawns`）とは違う。手がかりを消さず、server を使えなくもしない。引き換え: 残るのは直近の1つだけ。採らなかった案: 起動を断る（利用者が直すまで server が使えない）、記録しないで続ける |
| D92 | PATH の補完（D20）は、cli の入口（relay、hub、運用コマンド）で、自分が使い子に渡す環境を1回組み立てる形にする。自分の環境（`os.Setenv`）は書き換えない。補うフォルダは `internal/cli` の unexported な変数 `completeDirs` で、テストの `TestMain` が空にする。足すものがなければ、ない PATH はないまま（2026-12-07。オーケストレーターの決め。O-3 の H1。ない PATH の扱いは PR #73 のレビューでのオーケストレーターの決め。PR #73 の merge は 2026-12-08） | いまのコードは、解決も子への受け渡しも明示の環境で行う（D29）ので、組み立てた環境が、自分の PATH を補ったのと同じ働きをする。relay が補った環境を hub に渡すので、hub は何も足さない。採らなかった案: `os.Setenv` で自分の環境を書き換える、hub だけが補う |
| D93 | relay は hub に `--state-dir` を渡し、hub はその state dir と結びつけてから記録を書く。結びつけの確かめ: パスが絶対で clean で名前が `--key`、`--lock-fd` がその state dir の `hub.lock`（このユーザーの通常のファイル）と同じもの、作業フォルダの root（`ResolveRoot`）から計算し直した key が `--key`。違えば `mcp-repo-relay: hub: --state-dir: ` で始まる固定の1行を出して 1。記録を書かず、子（`op`、`docker`、upstream）を起動しない（その前に、PATH を補ったことの INFO の行を書くことはある）。結びつきは state dir、lock、key、socket で決まり、前景か、relay が起動したかでは区別しない。`/_relay/stop` を受けるのは、結びつけた hub のうち、socket がその state dir のものと同じ hub だけ（2026-12-07。オーケストレーターの決め。O-3 の C1。`hub.lock` の確かめは PR #77、socket の条件は PR #78 で決めた） | 記録を書く hub と lock を持つ hub を同じにし、別の state dir に記録を書かない。202 を返す hub が終われば、その state dir の lock が空く（`stop` が lock で終わりを見られる）。引き換え: M2 の relay が起動した hub と、`--state-dir` のない、ふつうの前景の hub は、記録を書かず、`/_relay/stop` も受けない（正しく結びつけた hub は、前景でも記録を書き、socket も合えば `/_relay/stop` を受ける）。採らなかった案: 環境から state dir を求める、`hub.log` から読む、記録を作らない |
| D94 | idle の判定: `last_request` は、要求ごとに来た時刻と終わった時刻の遅いほうの最大。基準は ready の時刻との遅いほう。取り消し、upstream の終了、確認の失敗が idle より先。idle に決めたら先に listener を閉じる。idle の後の起動し直しも、起動し直しの上限（D64）に数える（2026-12-07。オーケストレーターの決め。O-3 の I1、I3。設計メモ §4） | 来た時刻だけだと、長い SSE が閉じた直後に idle と見なす。listener を先に閉じると、新しい要求は hub につながらず、relay が送り直せる（何も書いていない要求）。上限から外すと、短い `idle_timeout` で承認が続きうる。引き換え: `idle_timeout` が約 3 分 20 秒より短いと上限に当たりうる（§5.2）。採らなかった案: signal と同じ順（`Drain` が先）、idle の起動し直しを条件つきで外す、`idle_timeout` に下限を置く |
| D95 | 記録は、`meta.json`（いまの hub）と `leftovers`（持ち越し。8 件まで、落とした数は `dropped`）の別のファイルにする。`hub.pid` は作らない。記録は、decode した値をこの版の書き方で encode し直したバイト列と完全に同じときだけ使う。次の hub の WARN は、数と「`doctor` を見よ」だけの固定の行（2026-12-07。オーケストレーターの決め。encode し直しの決まりは PR #76 のレビューでのオーケストレーターの決め。PR #76 の merge は 2026-12-08） | 別のファイルにすると、`meta.json` の置き換えで手がかりを失わず、外す者を利用者にでき（D90）、`ps` と `doctor` を読むだけに保てる。encode し直しで比べると、手で直したり壊れたりした記録を、読み違えずに脇に置ける（D91）。WARN に pid やコンテナ名を出さないのは、詳しいことを `ps` と `doctor` にまとめるため。引き換え: 後の版が書き方を変えると、古い版はその記録を脇に置く。採らなかった案: `meta.json` に項目を足していく、きれいに終わったら `meta.json` を消す |
| D96 | `stop` は、state dir ごとに、その state dir から決まる socket にだけ `/_relay/stop` を送り、送るのは1回だけ。止める相手は、POST を受けた hub（202 の `pid`）で、前に見た health の pid と違っても誤りにせず1行で知らせる。期限は、送った時から `StopBudget` + 10 秒の1つで、やり直しで延びない。時間切れは知らせるだけで、強制しない。残りは消さず、kill の手順を出さない（2026-12-07。オーケストレーターの決め。O-3 の S4、C5 と、設計メモのレビューの後の決め。細部は PR #80） | 利用者が頼んだのは「この repo の、この server の hub を止める」で、入れ替わった後の hub を止めても合う。2回目の POST をしないのは、答えを失った後に別の hub を止めないため。確かめられない相手に SIGKILL を送らない（D80）。引き換え: 固まった hub は、時間切れの知らせで終わる。採らなかった案: 時間切れで SIGKILL、同じ接続で health と POST |
| D97 | M3 の残りの知らせ（`ps`、`doctor`、`stop` の行と、次の hub の WARN）には、消すコマンド（`docker rm -f` など）を出さない。`doctor` の「記録のコンテナ」の行にだけ、コンテナ名と README の §7 の「残った upstream」の行への案内を添え、`ps` と `stop` は `doctor` を案内する。hub が自分の後始末で実行した `docker rm -f` の結果の WARN（`docker rm -f did not confirm that the container is gone`。M3 より前から）は、この決まりの外。消し方は README と手順書に「その hub が使った Docker の上で」の条件つきで書く。見分け方の案内に、引数と環境を出すもの（`docker inspect` の生の出力、`ps -o command`）を使わない（2026-12-07。オーケストレーターの決め。設計メモのレビューの後の決め） | プログラムは、その hub が使った Docker の daemon を確かめられない（記録も label も daemon を示さない）ので、出したコマンドが別の daemon の同じ名前のコンテナを消しうる。引数と環境には token が出うる（§7）。採らなかった案: `doctor` が消すコマンドを出す |
| D98 | `ps` の `REPO`、`SERVER`、`STARTED` は記録（`meta.json`）だけから出し、記録がなければ `?`。health の `name` は表示しない。health の文字列は、決まった値のときだけそのまま出す（PR #79 のレビューでのオーケストレーターの決め。PR #79 の merge は 2026-12-09） | health の文字列は hub が決められるバイト列で、hub が自分で書くものに入れない決まり（D34、D71）に合わせる。引き換え: 記録のない hub（M2 の hub、`--lock-fd` だけの hub）は `SERVER` が `?`。採らなかった案: 設計メモの案（health の `name` があればそれ） |
| D99 | M4 の立ち会いの回のうち、secret も GitHub も使わない確かめは、エージェント（オーケストレーター）が、決まったスクリプトで実行する: S2 の全部（[docs/manual-test.md](docs/manual-test.md) の #17〜#28、#32、#33、#38）と、S1 の前の確かめ（#53〜#55）。hub の kill -9 の後に残るコンテナと `stop` の時間（#57、#58 の1つ目）は、token なしの形に変えて、同じくエージェントが実行する。M4 の設計メモの J1 の 1b（#57、#58 の分）と 1c、J2 を、この範囲で変える（2026-12-22。ユーザーの決定） | 立ち会いの回が重く、まとまった時間が要り、手順を間違えやすい、というユーザーの指摘による。項目を洗い出すと、S2 は `op` も PAT も GitHub も使わず、結果は終了コードか決まった出力で判定できる。#57、#58 で見たいことは token に依らない。本物の `op` は、エージェントのプロセスからは呼ばない（承認の間、ほかの secret も読める状態になるため）。採らなかった案: 全部をユーザーが手で行う（元の決定） |
| D100 | 本物の `op` との照合（§14.3）は、要点に絞る: 成功の形、承認の拒否、ない項目（vault、field も）、不正な参照、`op --version`。ユーザーが起動するスクリプト（`scripts/manual/opcheck/run.zsh`）が判定する。行わないもの: 承認の時間切れ、lock と連携を切った状態、雛形の placeholder の参照、承認の途中の kill、続けて読んだときの承認の数、同じ hub の2回目の承認、`op` が残すプロセス（手順書の #6、#9、#10a、#11、#12、#14、#15）（2026-12-22。ユーザーの決定） | hub は `op` の文で分岐しないので、文の違いの影響は小さい。外したものは、1Password の設定の切り替えか、人がダイアログを数えることが要り、手間が大きい。引き換え: 外した項目は、モックの想定のまま残り、`op inject` に切り替える条件（D23）と、設計メモの J11 の (b) の材料は、今回は得られない。採らなかった案: 16 項目の全部を手で行う |
| D101 | ユーザーが行う回は S1 だけにし、1コマンドずつの短い手順書（[docs/runbooks/s1.md](docs/runbooks/s1.md)）で進める。E2E は `scripts/manual/e2e/s1.sh` が、形の照らしと全体の run を続けて行う。任意の項目（#29、#30、#31、#56、#58 の2つ目）と、E2E の途中の2つ目の端末での手作業（#16 の `ps`、`--pause-for-port`、`respawns` の数）は、今回は行わない（2026-12-22。任意の項目と、手順書を分けることはユーザーの決定、ほかはオーケストレーターの決め） | ユーザーの作業を、起動、承認か拒否、`y`、終わりの知らせに絞るため（E2E のハーネスは、見たダイアログの数も聞く）。長い手順書の一部だけを読んで進める形は、負担が大きい。引き換え: 外した項目は確かめないまま残る。`docs/manual-test.md` は、項目ごとの詳しい資料として残す |
| D102 | E2E のハーネスは、「想定外の失敗」の行の理由を、`summary.tsv` に固定の語で書く（`not-json`、`key-missing:<欄>`、`key-type:<欄>:<型>` など。一覧は [docs/design/m4-github-e2e.md](docs/design/m4-github-e2e.md) §3.10 の後の注）。語、欄の名前、型の名前は、どれも package の定数だけで、一覧にない名前は `unknown` と書く。答えの値、答えにあった知らない欄の名前、誤りの文は書かない（2026-12-22） | E2E の1回目は、答えの形の違いで3行が「想定外の失敗」になって止まったが、記録からは、どの欄がどう違ったかが分からず、ソースを読み直して探した。やり直しには、ユーザーの立ち会いと承認が要る。引き換え: 語から分かるのは、最初に合わなかった欄までで、GitHub が返した中身は分からない。掃き出しの読み（一覧、検索、`get`）と、回収の `get_labels` と `get_reviews` の行には出ない（答えが返った行は `ok` のままで、読めなかったことは、掃き出しが止まった理由か、未回収の理由に出る）。採らなかった案: 答えの形（欄の名前の一覧）や、伏せる処理を通した本文を記録する（upstream が決めるバイト列が、記録に入る） |
| D103 | GitHub 用プリセットの推奨の権限に、`Contents: Read` を入れる（§14.4、§7、雛形の注記）。`Contents: write` は、いまどおり付与しない（2026-12-23。ユーザーの決定） | 事実: 2026-12-22 の E2E で、Contents なしの PAT では `create_pull_request` が、決まった形でない誤りで断られ、`Contents: Read` を足した後の run では通った。根拠は、この足す前後の違いだけで、誤りの文は読んでいない。GitHub の文書の権限の表（`POST /pulls`）には、Pull requests: write だけがあり、Contents はない。見立て【推測】: private のリポジトリで起きるという報告が、複数の公開の PR にある。public では要らないかもしれない。注: GitHub は、足りない権限を、403 でなく 422 で返すことがある。それでも、E2E の「想定外の失敗」の行から権限を広げない決まり（設計メモ [docs/design/m4-github-e2e.md](docs/design/m4-github-e2e.md) §3.8）は変えない（今回は、ユーザーの決定で、今回に限って足した）。引き換え: token が、対象のリポジトリのファイルを読める |
| D104 | D102 の続き。E2E のハーネスは、決まった形でない失敗も、固定の語で書き分ける（一覧は設計メモ [docs/design/m4-github-e2e.md](docs/design/m4-github-e2e.md) §3.10 の後の 2026-12-23 の注）。(1) tool の誤り: `tool-error:validation`（GitHub の 422）、`tool-error:field-errors`（欄の誤りつきの、ほかの状態）、`tool-error:graphql-permission`（GraphQL の、権限の断り。文の全体が、その tool の決まった前置きと `Resource not accessible by personal access token` のときだけ）。ほかは `tool-error` のまま。(2) 追加の段の失敗: `extra` の行の4つ目の欄に、`hub-not-ended`、`answered-error:<種類>` など。(3) PR を draft にする行の `tool-error:graphql-permission` は、run を失敗にせず、`unfixable-403` として数える。ほかの行の同じ断りは、失敗のまま。GitHub、hub、upstream が決めるバイト列は、これまでどおり、どこにも書かない（2026-12-23） | E2E で、`tool-error` の1語からは原因が読めないことが2回あり、読むためだけにもう1回の run（立ち会いと承認）が要った。(3) は、足せる権限がない見込みだから【推測。fine-grained PAT では断られるという報告が、複数の公開の PR にある。GitHub の文書にはない】。「作られなかった」と読む条件（権限の 403 の固定の形だけ）は広げない。記録の形式の版は 2 のままで、足した欄のない古い記録も読む（読めない記録が1つでもあると、次の掃き出しが止まるため）。採らなかった案: 422 の文から欄の名前だけを書く（名前も GitHub が決める） |
| D105 | docker 方式の port の窓（§7 の「docker 方式の port」、D52、D74）は、実測と残る危険を §7 に書き、token を注入する upstream にどちらの方式を勧めるかは、中立のままにする。GitHub のプリセットは docker のまま。docker の窓（運転中と終了のとき）を閉じる手は、いまは入れない。設計は、配布（M5）の前の候補として残す（2026-12-23。ユーザーの決定） | 実測（2026-12-22。Docker Desktop。[docs/results/m4.md](docs/results/m4.md) の §2.2）: 起動のときは、Docker が port を持ち続け、ほかのプロセスは bind できない。コンテナが終わるときは、15 回の全部で、`docker run` の終わりが見えるより前に port が空いた。だから、docker 方式を「窓がない」と勧める根拠はない。exec 方式は窓を閉じている（D53）が、upstream のバイナリがホストに要る。引き換え: docker の upstream が終わる瞬間に、同じマシンのほかのプロセスがその port を取り、要求が重なると、token がそこへ届きうる。採らなかった案: (ア) exec を勧める（GitHub のプリセットに当てはめられない。バイナリをホストに入れない。D13）。(ウ) 窓を閉じる手を、先に設計する（M4 の残りが後ろにずれる。候補としては残す） |
| D106 | MCP host からの確かめ（S3）は、slapex の使い捨ての複製の中で行う。ユーザーが起動するスクリプト1本（`scripts/manual/e2e/s3.sh`。手順書は [docs/runbooks/s3.md](docs/runbooks/s3.md)）が、複製の中の `github-op-integrated` を relay に差し替え、本物の GitHub の server を、読み取りだけの設定（`X-MCP-Readonly`）と E2E 用の PAT で使う。4つの host（Dock から開いた Cursor、Claude Code、Codex、cursor-agent）に、同じ質問を貼る。最初の host は、GUI から起動した host の PATH の確かめを兼ねる。slapex 本体と、ユーザーの host の設定（`~/.cursor/mcp.json` など）は変えない。M4 の設計メモの J4 の「slapex の worktree で」を「使い捨ての複製で」に改め、外向きの通信を止めない例外を、host からの relay の利用と slapex での試しに広げる（送る token は、E2E 用の PAT だけのまま）（2026-12-23。ユーザーの決定） | 手順が短くなる: 元に戻す作業がなく、write のできる既存の server が、複製の中で並んで動くこともない。write の tool がないこと、hub が1つのままなこと、relay を通ったことは、スクリプトが見る。引き換え: 確かめたことになるのは「slapex の設定の形で、4つの host から、relay ごしに read ができる」までで、slapex 自身のリポジトリに届くことは、移行（§13）のときに確かめる。ユーザーの側の設定にある、別の GitHub の server は止められない（質問で server を名指しする）。採らなかった案: 偽の server とダミーの項目で行う（read の確かめに、別にもう1回要る）、いつもの slapex のフォルダで行う（Cursor の設定を一時的に変えることになる）、slapex の PAT でも試す（例外の範囲を、E2E 用の PAT の外へ広げることになる） |
| D107 | macOS の別のユーザーが upstream の port を狙う確かめ（[docs/manual-test.md](docs/manual-test.md) の #42〜#44）は、`sudo -u nobody` を相手役にする、ユーザーが起動する1コマンド（`scripts/manual/other-user/run.zsh`）で行う。アカウントは作らない（2026-12-23。ユーザーの決定） | 守りたい相手（別のユーザー）そのものを、短い手間で確かめられる。引き換え: `sudo` のパスワードが1回要る。採らなかった案: 別のアカウントを作って、手で行う。行わない（同じユーザーを相手にした確かめは、2026-12-06 に済んでいる） |
| D108 | 数日の利用が要るデータ（`hub.log` の量と回転（D78）、`idle_timeout` の既定の 30 分、起動し直しの上限（D64。手順書の #51）、手順書の #60）は、M4 では集めない。slapex の移行（M5 の後。§13）の最初の数日で集め、それまでは、いまの既定のままにする（2026-12-23。ユーザーの決定） | ふだんの利用は、移行するまで起きない。E2E のリポジトリを数日使っても、材料にならない。引き換え: ログの回転がないことと、いまの既定の値を、データなしで配布する。採らなかった案: M5 の前に、いつもの slapex で数日使う（slapex の PAT と、relay を PATH に置くことが、先に要る） |
| D109 | 次は M4 では行わず、「行わなかった」と記録する: host が起動を打ち切った後の hub（手順書の #46）、他人のソケットが見えない理由（#35）、Command Line Tools のない Mac での `git`（#49）、host の確認の未測定の回（起動を何秒待つか、閉じ方、サブフォルダと worktree から開いたとき）。§5.1 の「まだ測っていない」は残す（2026-12-23。ユーザーの決定） | M4 の完了条件に要らない。#46 の場面は、自動テスト（`TestRelayEndWhileWaiting`。op のモック）が確かめている。#35 は、採らなかった案の材料。#49 は、条件に合う Mac がない。引き換え: Claude Code と Cursor が承認を何秒待つかと、サブフォルダや worktree から開いたときの cwd は、分からないまま残る。採らなかった案: 待ち時間などだけ測る、全部測る |
| D110 | relay は、hub を起動するとき、hub の環境の `PWD` を、relay が key の計算に使った root に揃える（あれば置き換え、なければ足す。ちょうど1つ）。ほかの環境変数は、relay が受け取ったまま渡す（PATH の補完（D20、D92）は別）。hub が root から key を計算し直して `--key` と照らす検査と、key の規則（§6.1）は、変えない。root の綴り（大文字と小文字）ごとに別の key、別の hub になる点は、残る（2026-12-23。PR #102 で直した） | Go の `os.Getwd` は、`PWD` が今のフォルダを指していれば `PWD` の綴りを、そうでなければ OS の答えを返す。大文字と小文字を区別しないボリューム（macOS の既定の APFS）では、relay の `PWD` を引き継いだ hub が、relay と違う綴りの root から別の key を計算し、起動を拒んでいた（[docs/manual-test.md](docs/manual-test.md) の #48。2026-12-23 に `scripts/manual/keys/run.zsh` で見つけた）。引き換え: `--root` を別の綴りで付けて起動した hub は、同じ綴りの `--root` を付けないと、`stop` と `logs` で選ばれない（`doctor` には `--root` がない。`ps` と `stop --all` は root によらない）。採らなかった案: (ア) root を、ディスク上の綴りに正規化する（hub は1つになるが、key の規則が変わる）。(イ) hub の検査をゆるめる（state dir と hub の結びつきの確かめが弱くなる） |
| D111 | ライセンスは MIT。リポジトリの直下の [LICENSE](LICENSE) に置く（2026-12-24。ユーザーの決定） | リポジトリは公開しているが、ライセンスがなく、読めても使う許可が出ていなかった。前からの想定（§11-7）のとおり。短く、広く使われている。採らなかった案: Apache-2.0（特許の許諾が明文で入るが、長い）、M5（配布）まで置かない |
| D112 | GUI から起動した host での PATH の補完（手順書の #59）は「未測定」、macOS の別のユーザーの確かめ（#42〜#44。D107）は「未実施」のまま、M4 を閉じる（2026-12-24。ユーザーの決定） | どちらも、§12 の M4 の完了条件に入っていない。#59 は、S3 で Dock から開いた Cursor が、`docker` と `op` の見つかる PATH を渡したので、補完が要らず、測れなかった（補完の自動テストはある）。#42〜#44 は、`sudo` を使う手作業が1回要る。引き換え: 本物の GUI の host で補完が効くことと、別のユーザーを断ることは、この Mac で確かめていないまま残る。採らなかった案: #42〜#44 だけ行ってから閉じる、両方を行ってから閉じる |
| D113 | 設計を変える次の3つは、M4 に入れない（2026-12-24。オーケストレーターの決め。既存の判断のまま）。(1) docker 方式の port の窓を閉じる手（D105。入れるかは、M5 の前に決める）。(2) relay が `hub.log` から stderr に写す行から、`op` の最後の行（`detail`）を落とす案（D39、§6.2 のまま）。(3) E2E のハーネスが「作られなかった」と読む条件を広げる案（D104 のまま） | M4 の残りを、文書を事実に合わせることだけにする。引き換え: (1) は §7 の危険が残る。(2) は、起動の失敗のとき、`op://` の参照が host の画面に出うる（§5.3 の注意）。(3) は、決まった形でない断りで作れなかったものを、ユーザーが手で片づける手間が残る |
| D114 | E2E の門は、build tag `e2e`、環境変数 `MCP_RELAY_E2E=1`、専用のスクリプト `scripts/manual/e2e/run.sh` の3つ。CI と `scripts/dev.sh check` には足さない（2026-12-10。ユーザーの決定。M4 の設計メモ [docs/design/m4-github-e2e.md](docs/design/m4-github-e2e.md) の J3） | 通常の走り（tag のない `go test`、`check`、CI、`scripts/test-darwin.sh`）では、E2E はコンパイルもされず、シェルに環境変数が残っていても、本物の `op` に届かない（D20 の守りの外に置く）。tag のファイルが `internal/e2e` の外にないことは、通常のテスト（`gate_test.go`）が見る。tag のファイルの vet と lint は、`run.sh` が掛ける。限り: 専用のスクリプトだけを使うのは決まりで、tag と環境変数を手でそろえる人を止める仕組みはない。採らなかった案: 環境変数だけ（残っていると、`test-darwin.sh` から本物に届く）、テストでない別のプログラム、回ごとの印 |
| D115 | E2E が使う `op://` の参照は、リポジトリの外の、利用者が決めたファイルに1行で置く。`run.sh` は、そのパスを `--op-ref-file` で受け、ハーネスにもパスだけを渡す（2026-12-10。ユーザーの決定。設計メモの J5） | 参照は secret ではないが、vault と item の名前を含む。リポジトリにも環境変数にも残さない。採らなかった案: リポジトリの中の gitignore した設定（書き漏れでコミットされうる）、環境変数に参照を置く（すべての子プロセスに見える）、毎回、端末で入力する |
| D116 | `doctor` の upstream の起動試験（D79）は、M4 では作らない。作るか、どの形にするかは、M4 の後（M5 の前後か v2）に、あらためて決める（2026-12-10。ユーザーの決定。マイルストーンの範囲の変更。設計メモの J10） | 起動試験は upstream を作るので、試験の途中で `doctor` が終わったときに、だれが残りを見つけて片づけるかの契約が先に要る。M4 の起動の確かめは、E2E で足りる。引き換え: 利用者が、自分の定義を、承認なしで試せる口はない。材料（形と手間の見積もり）は、設計メモの §6.2 と §16.4。採らなかった案: `doctor <name> --start` で upstream だけを起動する、hub まで起動する |
| D117 | 本物の github-mcp-server の image を、外向きの通信を止めずに動かすのは、ユーザー本人が、自分の端末で、決まったスクリプトか手順を実行するときだけ。送る token は、E2E 用の PAT だけで、ダミーの token は送らない。E2E も、ユーザーが自分の端末で実行し、実行が確認になる（2026-12-10。ユーザーの決定。設計メモの J1、J2）。注: 後に、secret も GitHub も使わない確かめをエージェントに広げ（D99）、MCP host からの確かめを例外に足した（D106） | GitHub API に届くことを確かめるには、外向きの通信が要る。ユーザーが実行すれば、エージェントが本物の `op` や PAT に届く道ができない。`CLAUDE.md` の例外の文と対にする。採らなかった案: エージェントが、確認を得てから E2E を実行する |
| D118 | M4 の完了は、エージェントの側（実装と E2E）と、ユーザーの側（MCP host からの確かめ）に分けて記録する。slapex は、コミットしない設定で試すまでで、slapex へのコミットは M5 の後（§13）。MCP host からは read だけを確かめる（2026-12-10。ユーザーの決定。マイルストーンの範囲の変更。設計メモの J4）。注: 試す場所は、後に、slapex の使い捨ての複製にした（D106） | §12 の M4（置き換え）と §13（移行は M4 と M5 の後）の食い違いを、§12 の側で解く。M5 の前に、ホストへの導入や slapex へのコミットを求めない。host の違いは、relay の起動と中継に出るもので、tool の種類には依らない見込み【推測】なので、write は端末の relay の E2E で確かめる。採らなかった案: 置き換えて slapex にコミットするまで、M4 を終えない |
| D119 | 本物の github-mcp-server の exec は、image の中で、外向きの通信を止めて確かめる（Linux の確認だけ。macOS は未確認のまま）。docker 方式の port の確かめ（手順書の #32、#33）の、Linux の Docker Engine の列は、測らずに「未確認」と書く（2026-12-10。ユーザーの決定。設計メモの J6、J8） | バイナリをホストに入れない決定（D13）を変えずに済む。主に使うのは macOS の Docker Desktop で、Linux の利用者が出てきたときに確かめる。採らなかった案: ホストにバイナリを入れる、確かめない、Linux の VM か手動の GitHub Actions で測る |
| D120 | PAT の権限は、403 を失敗にせずに記録して続け、足りない権限を足して、その組だけを走らせ直す形で確かめる。足した権限で通った組は合格とし、権限を推奨に入れる。権限では直せない 403、依存で飛ばした行、部分の確かめ（手順書の #31）は、完了に数えず、そのまま書く。親つきの issue の作成、コメントの reaction、reviewers つきの PR の作成、artifact の取り出しと失敗した job の log は、通さない（「確かめていない経路」。§14.4）（2026-12-10。ユーザーの決定。設計メモの J7、J12） | 1回の立ち会いで、tool とメソッドの表が埋まる。通さない経路は、どれも、メソッドの中の任意の引数か経路で、メソッドそのものは呼ぶ。採らなかった案: 403 を失敗にして全体を走らせ直す、権限の違う PAT を2つ用意する |
| D121 | そのほか、M4 の設計で決めたこと（2026-12-10。ユーザーの決定。設計メモの J9、J11、J13）。(1) github-mcp-server の v2.3.x の patch が出ても、security の修正でなければ、v2.3.0 のままにする。(2) `init` は、host の設定を生成しない（§9 の v2 のまま）。(3) E2E の回収の記録は、run の印、作った番号、閉じたかどうかに加えて、各段の時刻と、hub とコンテナの後始末の結果（固定の分類）まで残す。雛形の placeholder を書き換えずに使ったときの扱い（設計メモの J11 の (b)）は、本物の `op` の振る舞いを見る確かめ（手順書の #10a）を行わなかったので（D100）、未決のまま | (1) E2E の結果は v2.3.0 のもので、上げるのは別の作業にする。(2) host ごとの設定の形と、既存の設定への書き足し方が、host の版で変わりうる。(3) E2E が作ったものが残っていないかを、後から確かめる手がかりにする |
| D122 | CI（`.github/workflows/ci.yml`）に、macOS の標準のランナー（`macos-latest`。arm64）で `go test ./...` を走らせる job を1つ足す。race は付けない。必須の check にはしない。あわせて、`progress.md` だけの main への push では、CI を走らせない（`push` の `paths-ignore`。`pull_request` には付けない）（2026-12-24。ユーザーの決定） | 2026-12-05 に足さないと決めた理由は、課金だった（§11-10、D16）。その後、リポジトリを公開し、GitHub の文書では、公開のリポジトリの標準のランナーは無料なので、前提が変わった。macOS だけのコード（libproc など）が、PR のたびに、手元の Mac と違う環境でも走る。macOS の race は、手元の `scripts/test-darwin.sh --race` のまま。`progress.md` は引き継ぎのノートで、main への直接の push が多く、コードに関わらない。引き換え: main の先頭が `progress.md` だけの commit のときは、その commit に CI の結果がない。採らなかった案: 足さずに手元の `scripts/test-darwin.sh` だけに頼る、macOS でも race を付ける（時間がかかる）、有料の larger runner、`pull_request` にも `paths-ignore` を付ける |
| D123 | docker 方式の port の窓（§7 の「docker 方式の port」）は、閉じずに配布する。危険は README に書く（英語の README にも書く。D126）。閉じる手は、配布の後の候補に残す（2026-12-24。ユーザーの決定。D105、D113 の (1) の続き） | 当たるのは、コンテナが hub の指示でなく終わった瞬間に、同じ Mac のほかのプロセスが port を取り、そこに新しい接続の要求が重なったときだけ。1人で使う Mac では重なりにくい。引き換え: 共用の Mac では、別のユーザーに token が渡りうる危険が残る。採らなかった案: 配布の前に閉じる（コードと Docker での確かめ直しが増え、できるかも先に調べる必要がある） |
| D124 | Homebrew では cask で配る（`kiyohara/homebrew-tap`）。バイナリに Apple の署名と公証がないので、cask が、入れた後に quarantine の属性を外す（slapex と同じ）。Apple の署名と公証は、いまは入れない（2026-12-24。ユーザーの決定） | GoReleaser は formula を作る機能を非推奨にし、cask を案内している。quarantine が付いたままの未署名のバイナリは、macOS に止められる。引き換え: GoReleaser の文書は、属性を外す手を「macOS の守りの迂回で、将来の macOS で使えなくなりうる」と注意している。Apple の署名には年会費がかかる。採らなかった案: formula（自前の仕組みが要る） |
| D125 | 最初の版は `v0.1.0`。既存のリポジトリを移行して（§13）数日使い、設定の形が固まってから `v1.0.0` にする（2026-12-24。ユーザーの決定） | 移行で設定の形を変えたくなっても、`v2` を要しない。採らなかった案: `v1.0.0` から始める |
| D126 | README は、英語の短い `README.md` を新しく書き、いまの日本語の全文は、中身を変えずに `README.ja.md` に移す（2026-12-24。ユーザーの決定。移すのは、後の PR） | はじめて見る人が、すぐ使い方に届く。いまの README は、仕様書と判断の記録を兼ねていて長い。引き換え: 文書とコードの `README §N` の参照は、`README.ja.md` の節を指すことになる。採らなかった案: 日本語のまま冒頭に英語の案内を足す、変えない |
| D127 | GitHub の設定: description と topics を付ける。`main` に、削除の禁止と force-push の禁止だけの ruleset を入れる。PR の必須と check の必須は入れない（2026-12-24。ユーザーの決定。同じ日に設定した） | 取り返しのつかない操作だけを止める。必須を入れると、`progress.md` を `main` に直接 push する進め方（`CLAUDE.md`）が通らなくなる |
| D128 | release は、`v*` の tag の push だけで動く GitHub Actions の workflow が、GoReleaser で行う。先に `go test ./...` と、tap に書く credential の確かめを走らせ、落ちたら公開しない。action は commit の SHA で、GoReleaser は1つの版で固定する。設定を変える PR では、別の workflow が、secret を使わず、公開しない snapshot で確かめる。公開した版は、失敗しても同じ番号で作り直さず、次の番号にする。形の一覧は、設計メモ [docs/design/m5-release.md](docs/design/m5-release.md) の §1（2026-12-24） | GoReleaser を、ホストにも `dev` の image にも入れずに済む（D13、D15 のまま）。tap の credential が使われるのは GitHub Release の公開の後なので、期限切れに先に気づく必要がある。同じ番号の中身が変わると、checksum と、先に入れた人の手元のものが食い違う。引き換え: 固定した版は、手で上げる |
| D129 | tap に書く credential は、slapex の release のために作ってある token を流用する。新しい token は作らない。ユーザー本人が、手元の値を、このリポジトリの Actions の secret `HOMEBREW_TAP_TOKEN` に登録する。値は、エージェントに見せない（2026-12-24。ユーザーの決定） | 新しく作る手間がない。引き換え: GitHub は登録した値を見せないので、値が手元にあることが前提（なければ作り直し、slapex の secret も入れ替える）。2つのリポジトリの release が1つの token を使うので、入れ替えるときは両方で行う。期限と権限は、その token のもので、エージェントは知らない。採らなかった案: tap だけに書ける期限 1 年の token を新しく作る、同じものを期限なしで作る、deploy key |
| D130 | M5 の完了条件の「slapex の設定から動く」は、slapex を実際に移行するとき（§13）の、最初の host 1つで tool が答えれば、満たしたとする（2026-12-24。ユーザーの決定） | 立ち会いが1回で済む。引き換え: M5 の完了は、移行の最初の1つを待つ。採らなかった案: M4 の S3 と同じ、slapex の使い捨ての複製で確かめる（スクリプトの変更と、立ち会いが1回増える） |
| D131 | Intel の Mac（darwin/amd64）向けのバイナリは、実行して確かめずに配る。README に、そう書く。GitHub の Intel の Mac で走らせる job は足さない（2026-12-24。ユーザーの決定） | ビルドと静的な検査（D61）は通っている。引き換え: Intel の Mac でだけ出る不具合は、使った人が見つけるまで分からない。採らなかった案: 検査の workflow に Intel の Mac の job を足す、Intel の Mac 向けを配らない |
| D132 | GitHub の immutable releases を有効にする（2026-12-24。ユーザーの決定。同じ日に設定し、読み直して確かめた） | 公開した release のファイルと tag を、GitHub が固定する。release を消しても、同じ tag の名前は使えない。D128 の「同じ番号で作り直さない」が、手順だけの決まりでなくなる。release の証明（release attestation）も自動で付く。引き換え: 公開した版のファイルは直せない（本文は直せる）。採らなかった案: `v*` の tag の移動と削除を禁止する ruleset（release のファイルは差し替えられる）、入れない |
| D133 | release の workflow の守りを足す（D128 の続き）。公開の前に、次のどれかに当たれば止まる: tag を付け直した push、GitHub の上の tag が、起動の後に動いたか消えた（GoReleaser の直前にも見る）、tag の commit が `main` にない、その tag の release が公開済み（公開済みかどうかが分からないときも）、`THIRD_PARTY_LICENSES` にない module がバイナリに入る。GoReleaser には、起動した tag を渡す。GoReleaser は、action を使わずに取り、スクリプトに書いた SHA-256 と合わなければ実行しない。確かめは `scripts/release/` に置く（2026-12-24。レビューの指摘から） | 同じ commit に tag が複数あると、GoReleaser は、起動したのと別の tag を選びうる。`v*` の tag は、どの commit にも付けられる。GoReleaser の action は、checksum の一覧を取れないとき、警告だけで、確かめていないバイナリを実行する。引き換え: GoReleaser の版を上げるとき、SHA-256 も直す。守れないもの: workflow を書き換えられる人（tag の commit の workflow が動くため）。tag の作成を縛る ruleset と、承認つきの environment は、手作業が増えるので入れない（§12 の後の候補） |

D54〜D73 は、M2 の設計（2026-12-05）で決めた判断で、実装は M2 の PR で入れる。M2 の PR で入った（2026-12-07）: D55〜D61 は PR #42、#46、#48、D62 は #49、#52、D63 は #44、#52、D64 は #64、D65 は #44、#62、D66 は #60、D67 は #49、D68 は #49、#52、D69〜D71 は #60、D72 は #44、#52、D73 は #62、D75 は #54。D54 は進め方の判断で、D14 の確認（2026-12-06）の後に、`server/discover` を扱う PR（#60）を進めた。

テスト用の代役の設計判断は、[docs/test-doubles.md](docs/test-doubles.md) に置く: op のモックと偽 upstream（T1〜T16）は §4、偽の `docker` コマンド（T17〜T29）は §6.6。M1（hub）の設計の細部と、各判断の経緯は、設計メモ [docs/design/m1-hub.md](docs/design/m1-hub.md) にある。

## 11. 未決事項・要調査

当初は M0 で解消する予定だった項目と、その後に出た未決事項。各項目に、いまの状態と、いつ確かめるかを書く。

1. **github-mcp-server の HTTP モードの実際** — **調査済み（2026-11-27、v2.3.0）。** 詳細: [docs/investigation/m0-github-mcp-server.md](docs/investigation/m0-github-mcp-server.md)
   - 起動: `github-mcp-server http --listen-host 127.0.0.1 --port <port>`（既定の port は 8082。`--listen-host` を省くと全インターフェイスに bind する）。Docker image は引数に `http` を渡す（§5.2 の `args = ["http"]`、`port = 8082` のとおり）。
   - token: **request ごとの `Authorization: Bearer` ヘッダだけ**を使う。HTTP モードは `GITHUB_PERSONAL_ACCESS_TOKEN` を読まない。D6 はそのまま成立し、upstream は secret なしで起動できる。
   - tool の絞り込み: `X-MCP-Tools` / `X-MCP-Readonly` は request ごとに効く。§5.2 の 16 tool を `X-MCP-Tools` で渡すと、ちょうどその 16 tool になる。起動時の env / フラグ（`GITHUB_TOOLS`、`GITHUB_READ_ONLY` など）は上限として働き、ヘッダと混ぜると tool が黙って減る（例: `GITHUB_READ_ONLY=1` だと `actions_*` が消える）。**upstream は絞り込みなしで起動し、絞り込みはヘッダ注入だけで行う。** 存在しない tool 名を `X-MCP-Tools` に入れると、全リクエストが 400 になる。
   - セッション: **stateless**。`Mcp-Session-Id` は発行されず、送っても無視される。30 並列で、ヘッダの違うクライアントが混ざらないことを確認した。`GET /mcp` は 405 で、サーバーからの通知用の SSE はない。
   - リクエストのヘッダ（2026-11-27 に、digest 指定の image で実測。詳細は [docs/test-doubles.md](docs/test-doubles.md) の §2.3）:
     - **`Accept` には `application/json` と `text/event-stream` の両方が要る。** 片方だけ、または `Accept` ヘッダなしだと 400（`Accept must contain both 'application/json' and 'text/event-stream'`）になる。`*/*` は通る。Go の `net/http` は既定で `Accept` を送らないので、hub と relay は upstream へのリクエストに必ず付ける。調査メモ §3.1 の「`Accept: application/json` だけを送っても SSE で返る」は誤りだった（メモに訂正を入れた）。
     - **loopback で受けたリクエストは、`Host` が loopback の名前でないと 403 になる**（`Forbidden: invalid Host header`）。`exec` 方式がこれに当たる。hub は unix socket で受けたリクエストの `Host` をそのまま流さず、`127.0.0.1:<port>` にする。Docker の port 公開ごしでは、`Host` は見られなかった。
   - health check: 専用の endpoint はない。認証なしで 200 を返す `GET /.well-known/oauth-protected-resource` を ready 判定に使う。handler は `/` に mount されていて、`/mcp` 以外のパスも MCP として受ける。
   - 固定するバージョン: **v2.3.0**（Docker は `ghcr.io/github/github-mcp-server@sha256:f8ee4dedc7d5c8cb32854ab91cc92a31c55a8a5510708cf8742e9f9427588ca6`）。ローカルではこの image だけを使い、バイナリは入れない（D13）。参考: `go install` で入れる場合は module path に `/v2` が要る（`/v2` なしで `@latest` を指定すると、v1 系の v1.14.0 が入る）。
   - ローカルでの追加確認（2026-11-27、Docker Desktop）: この image は `docker run -p 127.0.0.1::8082 <image> http` で起動でき、ホストから `GET /.well-known/oauth-protected-resource` が 200、`Authorization` なしの `POST` が 401 になった（cloud で必要だった `--network host` は付けていない）。`Authorization: Bearer` の値が GitHub の token の形式でないと、400（`Authorization header is badly formatted`）になる（`Bearer dummy-...` は 400、`Bearer ghp_dummy` は 200）。テストでダミーの token を使うときは、形式を合わせる。コンテナから GitHub API に届くことは、M4 の E2E で確かめた（2026-12-23。下の 8）。
   - **classic PAT の形の token では、scope の取得が走る**（2026-11-27、PR #4 のレビューでの実測）。`ghp_` で始まる値と16進40桁の値を受け取ると、upstream は認証を通ったリクエストのたびに `HEAD https://api.github.com/` を送ろうとする（proxy と名前の上書きで GitHub への接続を失敗させたコンテナでは、`initialize`、`ping`、通知、`tools/list` のどれでも毎回試みた。ネットワークそのものを切った測定ではない。成功したときに結果を使い回すかどうかは確かめていない）。`github_pat_`、`gho_`、`ghs_` で始まる値では試みない。このため、**本物の image に送るダミーの token は `github_pat_` で始める**（決まりは [docs/test-doubles.md](docs/test-doubles.md) の §3）。上の「`Bearer ghp_dummy` は 200」の実測と、偽 upstream を作ったときの最初の突き合わせは、外向きの通信を止めずに `ghp_` の値を送っているので、ダミーの token を付けた `HEAD` が GitHub に届いていた可能性がある（当時のログがなく、確かめられない）。本物の image に送って確かめ直すときは、`--network none` で起動して外向きの通信を止める（確かめ方を含めて [docs/test-doubles.md](docs/test-doubles.md) の §2.3）。
2. **MCP host ごとの起動時の cwd** — **repo root から開いたときは確かめた（2026-12-06、2026-12-23）。サブフォルダと worktree は未測定**
   - Claude Code / Codex / Cursor（IDE と cursor-agent）がプロジェクト単位の stdio server を起動するとき、cwd が repo root（または worktree root）になるか。ならない host があれば、環境変数や `--root` での回避策を README に書く。
   - 2026-12-06 の host の確認（D14）では、repo root で起動したとき、4つの host とも cwd がそのフォルダだった。M4 の host からの確かめ（2026-12-23）でも同じだった（[docs/results/m4.md](docs/results/m4.md) の §10）。サブフォルダと worktree からの起動は、まだ確かめていない（M4 では行わないと決めた。D109。手順書 [docs/host-protocol-probe.md](docs/host-protocol-probe.md) の §4.5）。
3. **MCP の Go SDK を使う範囲** — **判断材料を整理済み。** 詳細: [docs/investigation/m0-github-mcp-server.md §4](docs/investigation/m0-github-mcp-server.md#4-relay-の中継を-mcp-go-sdk-でやるか自前でやるか11-3)
   - 推奨は自前（`net/http` と行単位の読み書き）。SDK の transport を直接使っても、エラー処理が relay の要求と合わず、下記のヘッダも作ってくれない。SDK はテスト用の偽 upstream で使う。
   - プロトコル 2026-07-28 では、HTTP 側に `Mcp-Method` / `Mcp-Name` / `Mcp-Param-owner` / `Mcp-Param-repo` ヘッダが必須で、本文と一致しないと upstream が 400 を返す。stdio の host はヘッダを送らないので、relay か hub が JSON-RPC の本文を読んで作る必要があり、「中継は中身を解釈しない」方針と両立しない。
   - **決定（2026-11-27、D14）:** 当面は、v1 を 2025-11-25 までに限る形で実装する。各 host が stdio でどのバージョンを使うかを M2 の前にローカルで確かめ、ヘッダを作るかどうかはその結果で決める。「M2 の前に確かめる」は、D54 で「`server/discover` を扱う PR（stdio の中継）の前に確かめる」に改めた。
   - **確かめた結果（2026-12-06、D14）:** `server/discover` を先に送る host（Claude Code、Codex）は、`-32601` の error の後に `initialize` に戻る。どの host も 2025-11-25 か 2025-06-18 で握手する。relay は `server/discover` に `-32601` を返し、ヘッダは作らない。host ごとの結果は D14 と手順書 [docs/host-protocol-probe.md](docs/host-protocol-probe.md) の §6。
4. **`op` を非対話の detach プロセスから起動したときの挙動**
   - hub が `op` を呼ぶ形は、`op read` を参照ごとに呼ぶ形に決まった（D23。§5.3）。
   - TTY がない hub から `op read` を呼んだとき、1Password デスクトップアプリ連携の承認ダイアログが正しく出るか。本物の 1Password で確かめる（M4）。M2 で、relay が hub を切り離して（`setsid`。制御端末なし）起動するようになった（PR #52）ので、[docs/manual-test.md](docs/manual-test.md) の #13、#16 は、relay が起動した hub で確かめる。**確かめた（2026-12-23。#13）:** relay が切り離して起動した hub からの `op read` で、承認のダイアログが出て、承認すると先へ進んだ（[docs/results/m4.md](docs/results/m4.md) の §6.4）。#16（承認を待つ間の `op` の状態を `ps` で見る）は行っていない。
   - 承認待ちの遅延、拒否、timeout、存在しない参照に対する hub のエラー処理は、op のモックで自動テストする（§14.3）。メッセージの読み分けは bizdate README のトラブルシュート表を参照。
5. **idle の判定基準** — **方針は決まった（M0 の調査）。** M3 で入った（PR #75。D84、D94）
   - Streamable HTTP はリクエストごとの接続で、github-mcp-server は stateless（`Mcp-Session-Id` を発行しない）なので、接続数やセッション数では判定できない。最後にリクエストを受けた時刻と、応答中のリクエスト（開いている SSE ストリーム）の数で判定する（§6.3）。
6. **socket パスの長さと配置**（§6.1）。M2 で決めた（D72。設計メモ [docs/design/m2-relay.md](docs/design/m2-relay.md) §4.4）。代わりの置き場所の名前は D75。M2 で入った（PR #44、#52、#54）。
7. **ライセンス** — **決定（2026-12-24、D111）:** MIT。[LICENSE](LICENSE) を置いた。
8. **Claude Code の cloud 環境の制約（経緯の記録）**
   - **2026-11-27 に、開発を全面的にローカル環境へ移した（D12）。この項目は、cloud セッションで開発していたときに分かった制約で、移した理由の記録として残す。現行の開発手順ではない（現行は §14.2）。** 出典は、公式ドキュメント「Configure cloud environments」と、M0 の調査での実測（2026-11-27）。
   - Docker（`docker` / `dockerd` / `docker compose`）は導入済みで、`ghcr.io` からの image の pull もできた。image の実体を配る `pkg-containers.githubusercontent.com` を許可リストに足す必要がある、という当初の推測は、本当に必要だったかを確かめていない（足す前から pull できていた可能性がある）。
   - 環境のキャッシュはファイルシステムのスナップショットなので、`dockerd` などの常駐プロセスは残らない。セッションごとに起動し直す必要があった。
   - GitHub への通信はすべて GitHub proxy を通る。proxy は次の制約を課す。
     - **リポジトリの範囲:** セッションに添付したリポジトリ以外への API リクエストは 403 になる。
     - **GraphQL 不可:** GraphQL endpoint へのリクエストは、どの認証情報でも 403 になる。github-mcp-server の tool の一部は GraphQL を使うので、cloud では検証できなかった。tool とメソッドごとの表: [docs/investigation/m0-github-mcp-server.md §5](docs/investigation/m0-github-mcp-server.md#5-allowlist-の各-tool-が使う-apireadme-11-8)
       - REST だけで完結（8）: `list_pull_requests`、`search_pull_requests`、`create_pull_request`、`add_issue_comment`、`add_reply_to_pull_request_comment`、`actions_list`、`actions_get`、`get_job_logs`
       - 一部が GraphQL（5）: `issue_read`（`get_parent`、`get_labels`）、`issue_write`（**`state` の更新 = close / reopen**、親 issue 付きの作成）、`search_issues`（結果が 1 件以上あると失敗）、`pull_request_read`（`get_review_comments`）、`update_pull_request`（`draft` の切り替え）
       - 全部が GraphQL（3）: `list_issues`、`pull_request_review_write`、`add_comment_to_pending_review`
       - このため cloud では、issue の close、review 系、`list_issues`、draft の切り替えを tool で検証できなかった。**ローカルでは GraphQL も通るので、16 tool すべてを E2E で検証する（M4）。** → 検証した（2026-12-23）。draft にする変更だけは、fine-grained PAT では権限の断りになった（§14.4）。
     - **redirect を proxy がたどる:** log 系の API（`.../actions/jobs/{id}/logs` など）は本来 302 を返すが、proxy 経由では 200 と本文が返る。github-mcp-server は 302 を期待するので、`get_job_logs`（`job_id` 指定）と `actions_get` の `get_workflow_run_logs_url` は cloud では失敗した。
     - **token は proxy が差し替える:** E2E 用 PAT、でたらめな token、token なしのどれで `api.github.com` を叩いても、同じ認証情報（admin 相当）で通った。そのため cloud の E2E では、PAT の権限を検証できなかった。以前この項目にあった「自分で設定した token（`GH_TOKEN` など）は、そのまま通る」という記述は誤りで、公式ドキュメントの記述と実測が違っていた。詳細: [docs/investigation/m0-github-mcp-server.md §6](docs/investigation/m0-github-mcp-server.md#6-cloud-の-github-proxy-は-token-を差し替える)
   - Docker の bridge network のコンテナからは、cloud の外向き proxy（host の `127.0.0.1`）に届かなかった。`docker` 方式で GitHub API まで通すには、`--network host` と、`HTTPS_PROXY`、CA bundle の受け渡しが要った（調査メモ §2.2）。ローカルの Docker Desktop では不要の見込み。**追加の指定手段（`[upstream] docker_args` など）は入れない、と M1 で決めた（D24）。** 要らないことは M4 で確かめる（§12）。→ 確かめた（2026-12-23）: Docker Desktop のコンテナから、追加の引数なしで GitHub API に届き、E2E が通った（[docs/results/m4.md](docs/results/m4.md) の §6）。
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

## 12. 実装計画

各マイルストーンは PR 単位で進める。完了条件を満たしたら次へ進む。

### M0: 調査と雛形

- §11 の 1〜4 を調査し、結果をこの README に反映する。1 と 3 は調査済み（3 のうち、host が使うプロトコルバージョンの確認は M2 の前。D14。「M2 の前」は、D54 で「`server/discover` を扱う PR（stdio の中継）の前」に改めた。2026-12-06 に確かめた。結果は D14）。2 のうちサブフォルダと worktree から起動したときの cwd（repo root から起動したときの cwd は、2026-12-06 に確かめた。§11-2）と、4 は、本物の MCP host と 1Password が要るので M4 で確かめる。→ 4 は確かめた（2026-12-23。§11-4）。サブフォルダと worktree の cwd は、M4 では行わないと決めた（D109）。
- `go mod init github.com/kiyohara/mcp-repo-relay`、`cmd/mcp-repo-relay`、`internal/...` の骨組み。
- CI（`go test`、`go vet`、`golangci-lint`）。
- ローカル開発環境の整備（§14.2）: Docker の `dev` コンテナ、前提条件を確認するスクリプト、macOS 向けのクロスビルドとテスト用バイナリの実行、worktree への local 設定の配布。
- op のモック（`internal/testutil/opmock`。§14.3）と、テスト用の偽 upstream の雛形（`internal/testutil/fakeupstream`）。使い方は [docs/test-doubles.md](docs/test-doubles.md)。
- **完了条件:** 調査結果が README に反映されている。`dev` コンテナでビルド、vet、テスト、lint が通り、CI が緑。macOS 向けにクロスビルドしたバイナリとテスト用バイナリが、ホストの Mac で動く。github-mcp-server を HTTP モードで起動できる（`exec` 方式は cloud での調査で確認済み。ローカルでは、digest 指定の image が起動して ready になることを確認済み。§11-1）。

### M1: hub 単体（upstream の起動、中継、ヘッダ注入）

- config の読み込み（TOML）と検証。
- secret provider（`op` と `env`）。`op` provider は op のモックで、正常系に加えて遅延、拒否、timeout、存在しない参照をテストする。
- upstream の起動と監視（`exec`、次に `docker`）、health check、停止。
- unix socket で受ける reverse proxy とヘッダ注入。SSE をそのまま流す（バッファしない）。
- 前景で動く最小の `hub` サブコマンドと、SIGINT、SIGTERM、SIGHUP での停止（D22、D43。§8）。
- docker の image の有無を、secret の解決より前に確かめる（D25）。
- **完了条件:** テスト用の偽 upstream（Go で書いた最小の Streamable HTTP MCP server）に対し、`initialize` → `tools/list` → `tools/call` が hub 経由で通り、注入したヘッダが upstream に届く。これを自動テストにする。
- **状態: 完了（2026-11-30）。** 設計は [docs/design/m1-hub.md](docs/design/m1-hub.md)。PR #7〜#23。
  - **自動テストで確かめたこと:** 完了条件は、`exec`（偽 upstream）と `docker`（偽の `docker` コマンドの向こうの偽 upstream）の両方で、MCP Go SDK の client を hub の socket につないで通る（`internal/hub` の `TestRunFlow`、`TestDockerFlow`）。あわせて、secret の解決（op のモックで、正常、遅延、拒否、timeout、存在しない参照）、image の有無の確認を secret の解決より前に行うこと（D25）、停止と後始末（失敗したら終了コード 4。D30）、hub が書くログとエラーに secret と config の値が出ないこと、子に渡す PATH の掃除（D29）、`hub` サブコマンドの signal と終了コード（D43、D44、D46 と Phase ごとの終了コードは、hub のプロセスを起動して確かめる。D47 は単体のテストで確かめる。D48 の runtime による終了は自動テストがなく、PR #23 のレビューが手で確かめた）。CI（Linux）と、この Mac の `scripts/test-darwin.sh` で通る。
  - **実物でしか確かめられず、M4 に回したこと**（結果は [docs/results/m4.md](docs/results/m4.md)。確かめずに残ったものは、その §7。偽物との差は `docs/test-doubles.md` §6.5、照合項目は `docs/manual-test.md`）:
    - Docker: `docker run` の CLI だけが kill されてもコンテナが残り、最後の `docker rm -f` で消えること。attached の `docker run` の、`docker stop` と `rm -f` の後の終了コード（137 の見込み）。ready の前の port の転送の挙動（EOF や reset）。`docker port` の出力の形（IPv6 の binding が足されないか）。`--rm` で消えかけているコンテナへの `docker stop` と `rm -f` の終了コード。daemon が固まったときの後始末の時間。`upstream.port` と `--port` が食い違ったときの挙動（ready にならない見込み）。
    - 本物の github-mcp-server の image を、hub 経由で起動して使うこと。
    - 本物の `op`: 承認の回数、TTY のない hub からの承認、出力形式と終了コード、成功の後に補助のプロセスが残るか。
    - MCP host から relay と hub を通して使うこと（M2 以降）。

### M2: relay（stdio ⇔ hub、起動と再利用）

- **着手の前に:**
  - 設計メモは host の確認の前に書いた（2026-12-04 のユーザーの決定）。確認の結果に依る箇所（`server/discover` に返す code、ヘッダを作るか、host の起動の待ち）は、設計メモで (C) として空け、確認の後に埋める。確認はユーザー本人が `docs/host-protocol-probe.md` で行う。**確認に左右されない PR（持ち主の確認、state dir と lock、hub に足す口、hub の起動。設計メモ `docs/design/m2-relay.md` §13.1）は、確認の前に進める。`server/discover` を扱う PR（stdio の中継）と、それに依る PR、README §5.1 の host ごとの行は、確認の後**（2026-12-05 のユーザーの決定。D14、D54）。state dir の置き場所の決め方は、host が relay に渡す環境しだいで直すことがありうる。
  - **host の確認の最小限の回と続きの回は、2026-12-06 にユーザーが行った**（結果は手順書 `docs/host-protocol-probe.md` の §6 と D14）。設計メモの (C) のうち、`server/discover` に返す code（`-32601`）と、ヘッダを作らないことは決まった（設計メモ §10.3 の場合 2）。`server/discover` を扱う PR（stdio の中継）を始める条件（C1 と C2 の結果）はそろった。host の起動の待ち（C3）と、フラグの回、全部の回は、まだ行っていない（M4 でも行わないと決めた。D109）。README §5.1 の host ごとの行は、まだ書いていない（材料は設計メモ §15.3）。→ 書いた（§5.1 の「host ごとの注意」。2026-12-07）。host が relay に渡す環境は、host ごとに違った（Codex と cursor-agent は、決まった少数の変数だけを渡す。`XDG_STATE_HOME`、`XDG_CONFIG_HOME`、`XDG_RUNTIME_DIR` は、どの host も渡さなかったが、確認に使ったターミナルにも設定がなかった）。state dir の置き場所の決め方は変えず、利用者が `XDG_STATE_HOME` を自分で設定した場合の注意を README に書く（Q6）（オーケストレーターの判断。2026-12-06。合意済みの方針の範囲内。理由: `HOME` と `TMPDIR` は4つの host で同じで、ずれるのは利用者が `XDG_STATE_HOME` を自分で設定した場合だけ。設計メモ §10.4、§14.2、§16）。→ 書いた（§6.1 の「注意（host が渡す環境）」。2026-12-07）。
  - 運転中に upstream が終わったときの relay と hub の動きを見直す（D26）。→ 決まった（D64）。
  - exec の port の窓を閉じる、listener の持ち主の確認（§7 の「exec 方式の port」、D53）の前提と細部を、M2 の設計メモで決める。→ 決まった（設計メモ [docs/design/m2-owner-check.md](docs/design/m2-owner-check.md)、D55〜D61。D53 の前提と守りの外は D58 で置き換えた）。細部は、前景で動かす hub（`hub` サブコマンドを端末から起動する形。D58）の扱い、起動のときと運転中に確認が失敗したときの振る舞い、macOS の手段、upstream に課す規則、exec での注入を opt-in にする手を併せるか（調査メモ `docs/investigation/m1-port-window.md` §9 の判断点 1、3〜6、9）。M2 の relay は ready の直後に `initialize` を送る見込みなので（§4.3）、起動のときの窓は M2 で重くなる。
  - relay が hub の ready を待つ時間を、§6.2 の式で決める。→ 設計メモ `docs/design/m2-relay.md` の §5.5
  - relay が key を計算した config の内容を hub に渡す口を足す（hub が config のファイルを自分で読むと、間に編集が入ったときに、relay が key を計算した内容とずれる）。→ 設計メモ `docs/design/m2-relay.md` の §5.2
  - コンテナに key の label を足す（別のリポジトリの同じ名前の server のコンテナと区別するため。M3 の掃除の手がかり）。→ 設計メモ `docs/design/m2-relay.md` の §3.4
  - hub の stderr は、pipe ではなくファイル（`hub.log`）に向ける。pipe だと、relay が先に終わった後のログは失われ、読まれないまま詰まると hub の停止が進まない（§8）。→ 設計メモ `docs/design/m2-relay.md` の §5.3、§5.7
  - hub の終了を待つときは、1 以外の 0 でない終了で、upstream や socket の残りを探す（D48。終了コード 2 は、後始末のされない runtime の終了でも出る）。1 を除くかも、ここで決める: ごくまれに、`net/http` の内部の矛盾による `log.Fatalf` で、後始末なしに 1 で終わりうる（§8。設計メモ [docs/design/m1-hub.md](docs/design/m1-hub.md) の §11.2）。→ 設計メモ `docs/design/m2-relay.md` の §5.7。→ 決まった: relay は 1 も除かず、自分の hub が ready の前に終われば socket の片づけを試み、プロセスとコンテナには案内を出すだけ（§8。PR #52）
  - 切り離した hub の終了コードを受け取れるのは、hub を起動した relay が生きている間だけ。`stop` は hub の親ではないので終了コードを知らず、「1 以外の 0 でない終了で残りを探す」（D48）は使えない。`stop` と掃除（M3）は、終了コードに頼らない方法で残りを探す（または、終了の状態を知る口を設計する）。→ 設計メモ `docs/design/m2-relay.md` の §5.1、§16
  - hub を止める側は、hub が止まるまでの待ちの予算の和（期限のない待ちを除く。既定で exec 約 28 秒、docker 約 48 秒。§8、D37）を待ってから SIGKILL を送る。hub は2回目以降の signal を無視する（D44）。SIGKILL では後始末がされず、upstream が残りうる。→ 設計メモ `docs/design/m2-relay.md` の §5.5。→ 決まった: SIGKILL は送らない。起動の待ちが切れた relay は、自分の子の hub に SIGTERM を1回送り、`StopBudget` + 2 秒まで終わりを待つだけ（§6.2）。`stop`（M3）も強制終了しない（D96）。異常終了の後の upstream は、記録して知らせる（D76）
  - relay（製品のコード）を子として起動するテストの harness は、子の出力を `raceexit.RequireNoReport` に渡す。relay の役には `GORACE` を渡さない（D42。§14.1）。→ 設計メモ `docs/design/m2-relay.md` の §12.2
  - hub が自分で返した失敗（下の「relay が hub の応答を読むときの決まり」。D51 で足した 413 `request_too_large` と 400 `bad_request` を含む）と、途中で切れた応答を、host にどう返すか（JSON-RPC の error の形）を決める。→ 設計メモ `docs/design/m2-relay.md` の §7
  - relay の signal の扱いを決める。M1 のレビューの申し送り: hub と同じく、サブコマンドの入口（`internal/cli`）で捕まえる形が合う（D45 は `hub` だけの決まり）。止まり方が hub（2回目以降を無視して後始末を待つ）と違うなら、hub の処理は流用しない。→ 設計メモ `docs/design/m2-relay.md` の §9
- **relay が hub の応答を読むときの決まり:**
  - hub が自分で返した応答の印は、ヘッダの `X-Relay-Error` からだけ読む。trailer は見ない（upstream の trailer の `X-Relay-Error` は、hub が消せずに届く）。
  - 印のない 400、431、501 は、upstream のものとは限らない。`net/http` 自身の応答（壊れたヘッダ行で 400、巨大なヘッダで 431 など）でもありうる。
  - health の 503 には印がない（本文はエラーではなく health の JSON。§6.2）。
  - upstream が idle の接続を閉じる瞬間に POST が重なると、client は 502 を受ける（`net/http` は POST を再送しない）。M2 では送り直さない。M4 で、実際に起きるかを見る（D66。設計メモ `docs/design/m2-relay.md` の B4 = P1）。→ 見た（D66 の注）。送り直しは足さない（2026-12-23。ユーザーの決定）。
  - hub が本文の扱いで返す code（D51）: 413 `request_too_large`（本文が 64 MiB を超えた）、400 `bad_request`（本文を読めなかった）。どちらも upstream は呼ばれていない。code の一覧は設計メモ [docs/design/m1-hub.md](docs/design/m1-hub.md) の §6.3。**知らない `X-Relay-Error` の code は、hub の失敗として扱う**（hub が後から code を足しても、upstream の応答と取り違えない）。
  - **200 の応答でも、途中で終わりうる**（upstream が応答の途中で切れた、`Drain` が取り消した、など。ヘッダは送った後なので、hub は印を付けられない）。本文が終わりまで届かなかった応答は、そのリクエストの失敗として扱う。`tools/call` は、tool が実行済みでありうるので、無条件に再試行しない。
  - relay は、本文（メモリにある完結したメッセージ）が 64 MiB を超えるかを、hub に送る前に自分で確かめて断る。hub は必ず断る（413）ので、送る意味がない（理由の言い直し。設計メモ `docs/design/m2-relay.md` §15.2。M2 で入った: relay は 64 MiB を超える stdin の行を hub に送らない。PR #60）。以下は、前の理由の実測（条件（keep-alive を切った形だったか）は確かめられていない。同 §17）: `Content-Length` つきで超える本文を送ると、hub は読む前に 413 を返して接続を閉じるが、Go の `http.Transport` は、413 より先に本文の書き込みのエラー（`broken pipe`）を受けることが多い（D51。PR #30 のレビューの実測）。hub への本文の書き込みのエラーは、「hub が受け付けなかった（upstream には何も届いていない）」失敗として扱える（hub は本文がそろうまで upstream を呼ばない）。
  - hub は本文を最後まで受け取ってから upstream を呼ぶ（D51）。relay は、応答を待たずに本文を送り切る形にする（Go の `http.Transport` はそうなっている）。応答を待ってから本文の残りを送る作りにはしない（`Drain` まで止まる）。
  - relay は、hub への接続で keep-alive を切らない（`DisableKeepAlives` や `req.Close` を使わない）。切ると、64 MiB 以下の本文でも、hub の 503 と 413 が書き込みのエラーに化けうる（D70）。
- exec の upstream の listener の持ち主の確認（D53。ready のときと、接続を張るたび）。細部は設計メモ [docs/design/m2-owner-check.md](docs/design/m2-owner-check.md) と D55〜D61（D53 の前提と守りの外は D58 で置き換えた）。持ち主の確認は W0（O0 → O1 → O2）で、relay の Q1 と R は W0 と並行してよく、relay の Q2 は O2 の後（設計メモ `docs/design/m2-relay.md` の §13）。
- repo root と key の計算、state dir、flock、hub の spawn と ready 待ち、stale の掃除。
- macOS 固有の挙動（socket のパス長、flock、プロセスの切り離し）は `scripts/test-darwin.sh` で確かめる。CI に macOS のランナーは、M2 では足さない（§11-10）。
- stdio ⇔ Streamable HTTP の中継（`Mcp-Session-Id` の保持、SSE の応答と通知の stdout への書き出し）。
- **完了条件:** relay を並列に N 個起動しても hub は1つだけ立ち、すべてのセッションで tool 呼び出しが成功する。別の repo root では別の hub が立つ。config を変えると別の key になる。これらを自動テストにする。
- **状態: 完了（2026-12-07）。** 設計は [docs/design/m2-owner-check.md](docs/design/m2-owner-check.md)（exec の upstream の listener の持ち主の確認）と [docs/design/m2-relay.md](docs/design/m2-relay.md)（relay）。PR は、持ち主の確認（W0）が #42、#46、#48、R（README の先行の直し）が #43、state dir と lock（Q1）が #44、hub に足す口（Q2）が #49、hub の起動（Q4）が #52、stdio の中継（Q3）が #60、relay の入口（Q5a）が #62、運転中の起動し直し（Q5b）が #64。ほかに #51（持ち主の確認の直し）、#54（代わりの socket の名前。D75）、#65（op のモックの承認の門）。
  - **自動テストで確かめたこと:** 完了条件は、`internal/cli` のテストが、テスト用バイナリを relay と hub のプロセスとして起動して確かめる（`exec`（偽 upstream）と `docker`（偽の `docker` コマンド）の両方）。relay を 8 個同時に起動して、hub が1つ（health の pid が1つ、`op read` が1回）で、すべてのセッションで MCP Go SDK の client の `tools/list` と `tools/call` が通る（`TestRelayParallel`）。別の repo root（`git` と `--root`）で別の key と hub（`TestRelayRoots`）。config に改行を1つ足すと別の key（`TestRelayConfigChange`）。ほかに、承認待ちの間の2つ目の relay（`TestRelayApprovalWait`、`TestRelayEndWhileWaiting`）、起動の失敗（`TestRelayStartFailure`）、kill -9 の後の起動し直し（`TestRelayKilledHub`）、運転中の起動し直しとその上限（`TestRelayLostHub`、`TestRelayRespawnLimit`、`TestRelayRespawnWindow`、`TestRelayRespawnShared`、`TestRelayStoppedNotVerified`、`TestRelayNotVerifiedHub`）、host の握手の順（`TestRelayHostSequence`）、signal（`TestRelaySignal`、`TestRelaySecondSignal`、`TestRelaySignalCleanup`）。CI（Linux）と `scripts/dev.sh check`（race detector つき）と、この Mac の `scripts/test-darwin.sh`（`--race` つきを含む）で通る（PR #64 の確認と、merge の後の main の CI。2026-12-07）。
  - **M4 に回したこと**（[docs/manual-test.md](docs/manual-test.md) の §5。結果は [docs/results/m4.md](docs/results/m4.md)。行わなかったものは D109、移行の後へ送ったものは D108）: 本物の MCP host から relay を起動して使うこと（起動の途中で打ち切られたときを含む）。本物の `git` での key（worktree、サブフォルダ、submodule、symlink、`--root` の大文字小文字、Command Line Tools のない Mac の `/usr/bin/git`）。運転中の起動し直しの承認。起動し直しの上限の窓と回数の見直し。github-mcp-server の idle の接続の 502（D66）。relay が起動した hub（制御端末なし）から呼んだ本物の `op`（#13、#16。§11-4）。

### M3: ライフサイクルと運用コマンド

- idle での終了と、異常な終了の後の掃除。signal で止まること、止まるときに upstream を止めること、idle の判定に使う活動の記録（最後のリクエストが来た時刻と、処理中の数）は、M1 で入っている。M3 は、その記録を使って idle で終わることと、hub が kill -9 などで終わった後に残った upstream を掃除すること。→ 変わった: 掃除はせず、記録して知らせる（D76。下の箇条）
  - idle の判定を設計する前に、最後のリクエストの時刻を「来た時刻」のままにするか、終わった時刻でも動かすかを決める（来た時刻のままだと、長い SSE が閉じた直後に idle と見なしうる）。→ 決まった: 来た時刻と終わった時刻の遅いほう（§6.3、D94）
  - hub の本文の読みに期限を付けるかを決める。いまは期限がなく、本文の途中で止まったクライアント（少しずつ送り続けるクライアントも）は、`Drain` まで応答中として残り、そのあいだ hub は idle で終わらない（D51 の前も同じ）。D51 で本文を handler の中で読むようになったので、本文の読みにだけ期限を付けるのは簡単になった（設計メモ [docs/design/m1-hub.md](docs/design/m1-hub.md) の §11.2）。→ 決まった: 付けない（D83）
  - hub が kill -9 されたときに残る upstream（exec のプロセスとコンテナ）を掃除する（コンテナ名と label が手がかり。D50）。kill -9 の後に次の relay が hub を起動し直すこと（stale な socket を消して起動する）は M2 で入った（PR #52）。M3 は、残った upstream（コンテナは key の label `mcp-repo-relay.key=<key>`）を消す。→ 変わった: 消さずに知らせる（2026-12-07 のユーザーの決定。D76）。手がかりを記録し、次の hub が `hub.log` に数で、`ps` と `doctor` が中身と見分け方の案内つきで知らせる（§6.2 の kill -9 の段落）。確かめ方と消し方は、利用者が §7 の「残った upstream」の行で行う
  - **`stop`、掃除、`doctor` は `hub.lock` を消さない**（D62）。state dir ごと消すのは、lock が `LOCK_NB` で取れたとき（この lock を引き継いだ hub がいないとき。開けない、flock のエラー、などは取れたことにならない）だけ。起動し直しの記録（`respawns`）だけは、利用者が数え直すために、hub が動いていても消してよい（§6.3）。→ M3 のどのコマンドも、`hub.lock`、state dir、記録を消さない。手で消してよいのは `respawns` と `leftovers`（D90）。state dir ごと消すときの条件は、消すコマンドを作るときの条件として残す（M5 で要るかを考える）
  - 後始末が固まったときの強制終了の口（watchdog）を検討する。最初の signal から、hub が止まるまでの上限に余裕を足した時間が過ぎても止まらなければ、ログより先に終了コード 4 で終わる、など（stderr が詰まると、ログの書き込みで止まるため。§8、D44）。M2 で切り離した hub が SIGHUP を受けたらどうするか（いまは止まる。D43）も、ここで決める。→ 決まった: watchdog は作らず、SIGHUP の扱いも変えない（D86）
- `ps` / `stop` / `logs` / `doctor`。→ 入った（§8。PR #79、#80）
  - `stop` が hub を待つ時間は、hub が止まるまでの待ちの予算の和（期限のない待ちを除く。既定で exec 約 28 秒、docker 約 48 秒。§8、D37）より長くする。→ POST を送った時から `StopBudget` + 10 秒（exec 38 秒、docker 58 秒。D96）
  - `stop` と `ps` は、hub がいないことを lock で見られる（`hub.lock` を `LOCK_NB` で試し、取れれば、この lock を引き継いだ hub は生きていない。取り合いになれば、hub か、起動の途中や失敗の記録の途中の relay が持っている。lock のエラーは、取り合いと区別する。D62、§6.1）。案（設計メモ `docs/design/m2-relay.md` §16 の M3 への申し送り）: `stop` は health の `pid` に SIGTERM を送り、lock が空くまで待つ。`hub.pid` と `meta.json` は、`ps` の表示に要るなら足す（M2 では作らない。§6.1）。→ 変わった: `stop` は signal を送らず、hub に `POST /_relay/stop` で止まってもらい（1回だけ）、lock が空くまで見る（2026-12-07 のユーザーの決定。D77、D96）。`meta.json` と `leftovers` を足し、`hub.pid` は作らない（§6.1。D95）
- PATH の補完（`/opt/homebrew/bin`、`/usr/local/bin` を末尾に足す。補うフォルダはテストで差し替えられる形にし、実装の形はここで決める。§5.1、D20）。→ 入った（§5.1。D92。PR #73）
- **完了条件:** idle の後に hub と upstream が消える。hub を kill -9 しても次の relay が復旧し、記録に手がかりのある残りは、次の hub が `hub.log` に数で、`ps` と `doctor` が中身と見分け方の案内つきで知らせる（見分けられないものは「分からない」。Docker の消し方を示す §7 への案内は `doctor` が出し、`ps` は `doctor` を案内する）。自動では消さない（D76。設計メモ [docs/design/m3-lifecycle.md](docs/design/m3-lifecycle.md) §5.5。前の文面は「idle 後に hub と upstream が消える。hub を kill -9 しても次の relay が復旧する（hub の起動し直しは M2 で入った。M3 では、残った upstream も消える）」）。
- **状態: 完了（2026-12-09）。** 設計は [docs/design/m3-lifecycle.md](docs/design/m3-lifecycle.md)。PR は、PATH の補完（P1）が #73、upstream の口と代役（P4）が #74、idle（P3）が #75、state の記録（P2）が #76、hub の記録（P5a）が #77、`/_relay/stop`（P10）が #78、`ps`、`logs`、`doctor`（P7a）が #79、`stop`（P7b）が #80、この README と手順書（P8）が #81、完了条件のテスト（P9）が #82。
  - **自動テストで確かめたこと:** 完了条件は、`internal/cli` の受け入れのテスト（`internal/cli/acceptance_test.go`）が、テスト用バイナリを relay と hub のプロセスとして起動して確かめる。どれも `exec`（偽 upstream）と `docker`（偽の `docker` コマンド）の両方。
    - `TestAcceptIdle`: relay を通した `initialize` と `ping` の後、テストの口で hub の時計を `idle_timeout` だけ進めると、hub が終了コード 0 で終わり、lock が空き、`hub.log` に idle の行が1回、`meta.json` の upstream が none、upstream が終わり、socket が消える。同じ relay の次の `ping` で、新しい hub（別の pid）が答える。
    - `TestAcceptKill9`: relay が起動した hub を kill -9 で終わらせる（テストの hub の役が、テストの置く合図のファイルを見て、自分に SIGKILL を送る。テストは、ファイルや health から読んだ pid に signal を送らない）。upstream は残る。同じ relay の次の `ping` で新しい hub が答え（復旧）、`leftovers` に kill された hub の1項目が入り、`hub.log` に数だけの WARN（`entries=1 dropped=0`）が1回出る。`ps` と `doctor` の stdout の全体が、決まった文面（「may be left」の行と `leftovers` の消し方の行。docker は、`doctor` の「記録のコンテナ」の行と README への案内）と同じで、stderr は空、終了コード 0。`stop --all` の終わりの読みも、同じ「may be left」の行を出す。残りには何もしない（docker の `rm`、`stop`、`kill` がなく、exec の upstream は、新しい hub を止めた後も動いている）。
    - `TestAcceptStop`: relay が起動した hub を、repo で `stop`（引数なし）が止める（代わりの置き場所の socket で。Linux と macOS）。`stopped: the hub pid <pid> has ended (nobody holds hub.lock)` の1行と 0。hub は 0 で終わり、`meta.json` は none、upstream が終わり、`hub.log` に `stopping the hub` の行が1回。次の `ping` で新しい hub が起動する（D64）。
    - どの経路でも、関係のないもの（別の state home の、同じ key の state dir と、その動いている upstream。手で起動した前景の hub）が、そのまま残る。
    - kill -9 の後の新しい relay での起動し直しは、M2 の `TestRelayKilledHub`。idle の閾値の直前で hub が生きていることは、`internal/hub` の時計のテスト。
    - CI（Linux）と `scripts/dev.sh check`（race detector つき）と、この Mac の `scripts/test-darwin.sh`（`--race` つきを含む）で通る（PR #82 の確認。2026-12-09）。
  - **自動テストで確かめていないこと:** 本物の Docker（docker の「CLI の pid がある」は、偽の `docker` の CLI が hub の後も生き続ける形を写したもの。本物の `docker run` の CLI も、hub の後に生き続けることを、M4 で確かめた。2026-12-22。[docs/results/m4.md](docs/results/m4.md) の §3）、本物の `op`、MCP host、Mac の眠りと idle の時計（手順書の #56）。偽 upstream で端末から行う確かめ（#53〜#56）と、M4 の #57〜#60 は、次の箇条。
  - **手で確かめること**（[docs/manual-test.md](docs/manual-test.md) の §6。ユーザーが行う。2026-12-09 のオーケストレーターの決めで、#53〜#56 はいま、#57〜#60 は M4）: #53〜#56 は、偽 upstream（exec）で、本物の `op`、Docker、MCP host を使わずに行える（ビルドには `dev` コンテナの Docker が要る）: kill -9 の後の残りと知らせ、`ps`、`doctor`、`stop`、`logs`、idle の終了、Mac の眠りと idle。**M4 に回したこと**（#57〜#60。下の M4）: 本物の Docker での kill -9 の後の残りと、`stop` の時間（外向きの通信の止め方が決まってから）。GUI から起動した host での PATH の補完。`hub.log` の量と回転。`doctor` の起動試験。→ 結果と送り先は、下の M4 の箇条（`doctor` の起動試験は、M4 では作らない。D116）。

### M4: GitHub プリセットと E2E（ローカルの Mac）

以前は M4a（cloud）と M4b（ローカル）に分けていた。開発をローカルへ移したので、1つにまとめた（D12）。本物の `op` を呼ぶ操作と、E2E リポジトリへの write は、ユーザーの確認を得てから行う（CLAUDE.md）。

**状態: 完了（2026-12-24）。** Docker の前提の確かめ（S2）、本物の 1Password と GitHub API での E2E（S1）、4つの MCP host からの、slapex の複製での置き換え（S3。D106）で、下の完了条件を満たした。結果は [docs/results/m4.md](docs/results/m4.md)。設計は [docs/design/m4-github-e2e.md](docs/design/m4-github-e2e.md)。次は、確かめないまま残して閉じた: GUI から起動した host での PATH の補完は未測定、macOS の別のユーザーの確かめ（任意）は未実施（D112）。数日の利用が要るものは §13 の移行に送り（D108）、行わないと決めたものは D101 と D109、範囲を絞った `op` の照合は D100 にある。

- `init github` と `github.toml.example`（slapex の allowlist、除外方針、PAT 権限の注記を移植）。→ 入った（PR #88）。
- 本物の github-mcp-server（digest 指定の Docker image。D13）と本物の GitHub API での E2E。対象はテスト専用リポジトリ `kiyohara/mcp-repo-relay-e2e`。token は、1Password に保管したテスト用 PAT を本物の `op` で読む（§14.4、D19）。→ **通った（2026-12-23。5回目の全体の run。結果の文書の §6.2 に、行ごとの表）。** 作った issue と PR は、全部閉じてある。
  - allowlist の 16 tool すべてを一通り呼ぶ。issue の作成、コメント、close。PR の作成、更新、close。review 系。CI の read と log の取得。→ 済み（通らなかった2つは、下の PAT の権限の箇条）。
  - allowlist 外の tool（例: `merge_pull_request`）が一覧に出ず、呼び出しも拒否されることを確認する。→ 済み。
  - **PAT の権限の検証:** 推奨する権限（Checks なし、Contents: Read。始めは No access で、2026-12-22 に足した。D103）で、各 tool とメソッドが通るかを確かめる。403 になるものを洗い出し、推奨する権限と README に反映する。→ 確かめた（2026-12-23）: 16 tool は、どれも通る。通らなかったのは、`pull_request_read` の `get_check_runs` と、`update_pull_request` で PR を draft にする変更の2つ（§14.4）。推奨する権限は、いまのまま。
  - `exec` 方式は偽 upstream で検証する（github-mcp-server のバイナリは入れない。D13）。→ 済み（自動テスト）。
  - Docker Desktop のコンテナから GitHub API に届くこと、追加の `docker` 引数が要らないことを確かめる（§11-8）。→ 確かめた（2026-12-23）。
  - port の窓についての docker の前提を確かめる（§7 の「docker 方式の port」、D52）。その結果を見て、token を注入する upstream に、exec 方式と docker 方式のどちらを勧めるかを決める（§7 の「docker 方式の port」の行。D74）。(1) `-p 127.0.0.1::<port>` で公開した host の port を、`docker port` が返した時点で Docker が持っていて、ほかのプロセスが bind できないこと（`EADDRINUSE`。持ち主を `lsof` で見る）。先に bind しておいた port を `-p 127.0.0.1:<p>:<port>` で公開すると、`docker run` が失敗すること。(2) コンテナが終わるとき、host の port が空く時刻と、`docker run` が終わる時刻のどちらが先か（host でその port の bind を 1ms おきに試しながら、コンテナを `docker kill` する）。コンテナの中の server だけが listener を閉じたとき、host の port が持たれたままか。Docker Desktop と、Linux の Docker Engine（`userland-proxy` の既定と `false`）の両方で確かめるのが望ましい（手順は [docs/manual-test.md](docs/manual-test.md) の #32、#33）。→ Docker Desktop で測った（2026-12-22。結果の文書の §2.2）。Linux の Docker Engine は測らない（設計メモ [docs/design/m4-github-e2e.md](docs/design/m4-github-e2e.md) の J8）。**決定（2026-12-23。D105）: 勧めは中立のまま。残る危険を §7 に書いた。docker の窓を閉じる手は、いまは入れず、設計を M5 の前の候補として残す。**
- 本物の 1Password: TTY のない hub からの承認ダイアログ、承認後の動作、2セッション目で承認が出ないこと。op のモックが想定した形式と終了コードのうち、要点（成功の形、承認の拒否、ない項目、不正な参照、`op --version`）を、本物の `op` と照合する（§14.3、D100。結果は [docs/results/m4.md](docs/results/m4.md) の §5。注: 2026-12-22 に範囲を絞った。直す前の文は「op のモックが想定した出力形式と終了コードを、本物の `op` と照合する（§14.3）。」。次の2つ（補助のプロセスと、読み取りを待つ時間）も、今回は測らない）。成功したとき、`op` が自分の process group に補助のプロセスを残すか（hub は、成功の経路では group を kill しない）。`op` の終了の後に出力の読み取りを待つ時間（`KillGrace` + 1 秒）を縮めるか。→ 前の2つは行った（2026-12-22、23）: TTY のない hub からダイアログが出て、承認すると進み、同じ hub を使う2つ目と3つ目の relay では承認が出ない（どれも端末の relay）。MCP host からも、4つの host を順に開いて、承認は最初の host での 1 回だけだった（2026-12-23。S3。結果の文書の §10.2）。照合は、終了コード、stdout、失敗の種類が、想定のとおり。エラーの文言は、想定の文と、ちょうどは同じでない（結果の文書の §5。hub は文言で分岐しない）。補助のプロセスと、読み取りを待つ時間は、測っていない（D100）。
- exec の upstream の listener の持ち主の確認（D53、D55〜D59）:
  - MCP host から起動された hub で、確認の自己試験が通ること（host の sandbox の中。D57。通らなければ、その host では exec の hub が終了コード 1 で起動しない。[docs/manual-test.md](docs/manual-test.md) の #34。S3 の `s3.sh` が、host ごとに見る。D106）。→ 通った（2026-12-23。macOS。4つの host とも。結果の文書の §10.1）。
  - 本物の github-mcp-server を exec で起動して、確認が通ること（`--listen-host 127.0.0.1`。D59）。D13 で binary はホストに入れないので、どう起動して確かめるかは M4 で決める。→ image の中で、外向きの通信を止めて確かめた（2026-12-22。#38。結果の文書の §2.3）。確かめたのは Linux の確認だけで、macOS の上の本物の exec は未確認。
  - macOS の別のユーザーとの共存（[docs/manual-test.md](docs/manual-test.md) の #42〜#44。`scripts/manual/other-user/run.zsh`。D107）。→ **未実施**のまま M4 を閉じた（任意の項目。2026-12-24。D112）。
- MCP host ごとの起動時の cwd（Claude Code / Codex / Cursor の IDE と cursor-agent）。S3 で見るのは、リポジトリの root を開いたときだけ（D106）。サブフォルダと worktree は行わない（D109）。→ root を開いたとき、4つの host とも、cwd はその root だった（2026-12-23。S3）。
- GUI 経由で起動した host での PATH の補完（host が起動した relay と hub で、補ったフォルダの `docker` が使われるか。端末から実行した `doctor` は host の環境を見ない。[docs/manual-test.md](docs/manual-test.md) の #59。S3 の最初の host で見る。D106）。→ **補完は未測定**（2026-12-23。S3）: Dock から開いた Cursor が渡した PATH で、`docker` はもう見つかり、補完は要らなかった。server は起動し、tool も使えた（結果の文書の §10.3）。未測定のまま M4 を閉じた（2026-12-24。D112）。
- M3 から送ったもの（設計メモ [docs/design/m3-lifecycle.md](docs/design/m3-lifecycle.md) §15.3）:
  - `hub.log` の量を、本物の host で使った後に測り、回転を入れるか、入れるならどの形かを決める（D78）。→ M4 では行わない。§13 の移行の最初の数日に送った（2026-12-23。D108）。
  - `doctor` の upstream の起動試験（D79。起動と後始末の契約と、承認の扱いを決めてから）。→ M4 では作らない。M4 の後に、あらためて決める（2026-12-10。D116）。
  - 本物の Docker での、kill -9 の後に残るコンテナの確かめ方と消し方、`stop` の時間（[docs/manual-test.md](docs/manual-test.md) の §6 の #57、#58。github-mcp-server の image を動かすので、外向きの通信の止め方が決まってから）。GUI から起動した host での PATH の補完（#59）と、`hub.log` の量（#60）も、手順書の §6 にある。手順書 §6 の #53〜#56（偽 upstream。Mac の眠りは #56）は M3 のうちに行え、#57〜#60 は M4 で行う（2026-12-09。オーケストレーターの決め）。→ #53〜#55、#57 と、#58 の1つ目（動いている hub の `stop`。0.2 秒）は行った（2026-12-22。結果の文書の §3、§4）。#56 と、#58 の2つ目（起動の途中の hub の `stop`）は、行わない（2026-12-22。D101）。#59 は S3 で行ったが、補完は未測定（上の箇条）。#60 は §13 の移行に送った（D108）。
  - `idle_timeout` の既定（30 分）が、実際の使い方に合うか。→ M4 では行わない。§13 の移行の最初の数日に送った（2026-12-23。D108）。
  - **M3 の後の候補（未決。実装の PR の「分かっている限り」から）:** `internal/state` の誤りの鎖に、記録から読んだパスが残る（呼ぶ側は型と分類だけを出しているが、性質として残る。PR #76）。共有の Docker のコマンドの実行が、leader を回収した後に、その process group に signal を送りうる隙間（PR #79）。知らないパスと `/mcp` の debug のログが、送り手のメソッドとパスをそのまま写す（PR #78）。health と 202 の答えの欄の名前が大文字小文字を区別せずに一致し、重なった欄も受ける（形を偽る同じ UID の hub への備えは足さないと決めた。D33）。op のモックに子の終わりを見る口を足すか。host の確認のスクリプトの改善。`docs/design/m1-hub.md` の 413 の注。→ 仕分けた（2026-12-24）: 知らないパスと `/mcp` の debug のログは、固定の語に直した（PR #87）。413 の注も直した（PR #87）。host の確認のスクリプトは、分かっていた直しを入れた（PR #92）。health と 202 の欄の名前は、このままにする（D33 の線）。残りは、下の「後の候補」に移した。
- **完了条件:** relay を並列に起動した複数セッションから、1つの hub 経由で上記の操作が成功する。E2E は、build tag と環境変数で明示的に有効にしたときだけ動き、CI と通常の `go test` では、コンパイルもされない（D114。前の文面は「環境変数で明示的に有効にしたときだけ動き、CI と通常の `go test` では skip される」）。slapex で既存の `github-op-integrated` を置き換え、各 host から PR や issue の操作と CI の read ができる。同じリポジトリの2セッション目で 1Password の承認が出ない。手動で行う手順は `docs/manual-test.md` に残す。
  - 完了条件の読み方（2026-12-23。D106）: 「slapex で置き換え、各 host から」は、slapex の使い捨ての複製の中で、4つの host から、E2E リポジトリの PR、issue、CI の read ができることで満たす。slapex 自身のリポジトリに届くことは含まない（§13 で確かめる）。write は、S1 の E2E（端末の relay）で通っている。→ この読み方の「各 host から」は、S3 で満たした（2026-12-23。結果の文書の §10）。
  - ほかの条件も満たした: 同時に動く3つの relay が、1つの hub 経由で操作できた（S1。結果の文書の §6）。2つ目からのセッションで、承認は出なかった（S1、S3）。手順は `docs/manual-test.md` にある。完了に数えていないもの（通らなかった2つの操作、部分の確かめ、確かめていない経路）は、§14.4 と、結果の文書の §7（D120）。

### M5: 配布

- **配布の前に**（M4 から送ったもの。2026-12-24）:
  - docker 方式の port の窓（運転中と終了のとき）を閉じる手を、配布の前に入れるかを決める（D105、D113）。→ 閉じずに配布する（2026-12-24。D123）。閉じる手は、下の「後の候補」。
  - まれに失敗する自動テスト2つを直す: `TestProxyRelayErrors`（`internal/relay`。relay の終わりを待たずに stderr を読む）と、`TestRelayLostHub`（`internal/cli`。`address already in use` が1回出た。原因は、まだ確かめていない）。→ 直した（2026-12-24。テストの側だけ）。`TestProxyRelayErrors` は、通知の失敗を告げる stderr の行を、relay が次の要求へ進んだ後に書くことが原因だった（relay にわざと遅れを入れて再現した）。`TestRelayLostHub` の原因は、確定していない（失敗したときの `hub.log` が残っていない）。見込みは、hub が exec の upstream のために選んだ空き port を、upstream が bind する前に、並列のほかのテストが取ること【推測】。`hub.log` に upstream の bind の失敗があったときだけ、テストを最初からやり直す（3 回まで。`internal/cli/relay_test.go` の `retryTakenPort`）。hub の起動し直しの形は、変えていない。
  - `--root` のない `init` と `doctor` が、repo root を決められないときに `use --root` と案内する文言を直す（`internal/ops/ops.go` の `FindRoot`）。→ 直した（2026-12-24）。git のリポジトリの中で実行することを案内し、`git` が PATH にないときは、git を入れるか PATH を直すことを案内する。
  - GitHub の設定を整える（ユーザーの確認が要る）: リポジトリの description と topics、`main` の保護、`progress.md` だけの push でも CI が走る点。→ `progress.md` だけの push では、CI を走らせないことにした（2026-12-24。D122）。description と topics、`main` の保護も済んだ（2026-12-24。D127）。
  - CI に macOS のランナーを足すかを、もう一度考える（§11-10、D16）。→ 足した（2026-12-24。D122）。
- 設計メモ: [docs/design/m5-release.md](docs/design/m5-release.md)（配布の形、release の手順、失敗したときの扱い、完了条件の確かめ方）。最初の版は `v0.1.0`（D125）。
- GoReleaser（`.goreleaser.yaml`。darwin / linux、amd64 / arm64）と、GitHub Actions の release の workflow（D128、D133）。配るバイナリに入る第三者のもののライセンスは、`THIRD_PARTY_LICENSES`。公開した版は、GitHub の immutable releases で固定する（D132）。Intel の Mac 向けは、実行して確かめずに配る（D131）。→ 済んだ（2026-12-24）: `v0.1.0-rc1`（prerelease）と `v0.1.0` を公開した。どちらも immutable（[docs/results/m5.md](docs/results/m5.md) の §2、§3）。
- `kiyohara/homebrew-tap` への cask の公開（D124。安定版の tag だけ）。書くための token は、slapex のものを流用する（D129）。→ 済んだ（2026-12-24）: 流用した token で、`v0.1.0` の cask が書かれた。`v0.1.0-rc1` では、tap は変わらなかった（結果の文書の §3）。
- 英語の短い README と、日本語の全文の `README.ja.md` への移動（D126）、CHANGELOG。LICENSE は、M4 の終わりに置いた（D111）。→ 済んだ（2026-12-24）: 英語の `README.md`、この `README.ja.md`、`CHANGELOG.md`（`v0.1.0` の節）。`THIRD_PARTY_LICENSES` の照合を、CI の `test` の job と `scripts/dev.sh check` にも足した。`init` と `doctor` の案内は、英語の README の節の名前にした。
- **完了条件:** `brew install kiyohara/tap/mcp-repo-relay` で導入でき、slapex の設定から動く。
  - 完了条件の読み方（2026-12-24。D130）: 「slapex の設定から動く」は、slapex を実際に移行するとき（§13）の、最初の host 1つで tool が答えれば、満たしたとする。M5 の完了は、移行のこの最初の1つを待つ。
  - いまの状態（2026-12-24）: 前半の導入は、`brew install --cask kiyohara/tap/mcp-repo-relay` で確かめた（Apple silicon の Mac 1台。結果の文書の §4）。上の文面どおりの、`--cask` を付けない形は、試していない。後半は、まだ。

### 後の候補（時期は決めていない）

M4 までに出た候補のうち、M5 の条件にしないもの（2026-12-24）。機能の候補は §9 の「v2 以降の候補」。

- **docker 方式の port の窓を閉じる手**（§7、D105、D123）。
- **配布:** Apple の署名と公証（D124）。Homebrew を使わない人のための install script。どの workflow がビルドしたかの証明（build provenance。release の証明は、immutable releases が自動で付ける。D132）。`v*` の tag を作れる人を縛る ruleset と、release の job に承認を求める environment（D133）。
- **`doctor` の upstream の起動試験**（D79、D116）。M5 の前後か v2 に、あらためて決める。
- **secret の解決と表示:** 参照が2つ以上のときの承認の回数を確かめ、要れば `op inject` に切り替える（D23）。雛形の placeholder を書き換えずに使ったときの扱い（D121）。relay が写す行から、`op` の最後の行（`detail`）を落とす案（D39、D113）。
- **op のモックの文言:** 本物の `op` 2.42.0 の誤りの文言と、ちょうどは同じでない（§14.3）。hub は文言で分岐しない。直すには、参照を伏せて本物の文言を控える手だてと、ユーザーの承認の操作が要る。モックに、子の終わりを見る口を足すかも、要るテストが出たときに考える。
- **E2E と手動の確かめの道具:** 「作られなかった」と読む条件を広げる案（D104、D113）。rate limit で失敗したときの固定の語。`scripts/manual/lib/hub.zsh` の `send` が、relay の終わりを期限なしで待つこと。PR #91 の本文の「Known limits」。次に、その道具を触るときに直す。
- **運用コマンドと SIGPIPE:** 運用コマンドは、閉じた pipe に書くと、決めた終了コード（D87）でなく、SIGPIPE で終わりうる。
- **signal の小さな隙間:** 共有の Docker のコマンドの実行が、leader を回収した後に、その process group に signal を送りうる（PR #79）。共有のテストの helper も、失敗の道で signal を送りうる。
- **`internal/state` の誤りの鎖に、記録から読んだパスが残る**（PR #76）。呼ぶ側は、型と分類だけを出す。

## 13. 既存リポジトリからの移行

M4 と M5 の後、slapex → bizdate → asahimaru → seeos の順で進める。ただし、slapex の最初の host 1つは、M5 の完了条件を兼ねる（§12 の M5。D130）。配布の後、M5 を閉じる前に行う。

1. `mcp-repo-relay init github` で `.config/mcp-repo-relay/github.toml.example` を生成し、既存の `.config/github-op-integrated.conf`（または `github.env`）の `op://` reference を移す。
2. `.mcp.json`、`.codex/config.toml`、`.cursor/mcp.json` の command を `mcp-repo-relay` + `["github"]` に差し替える。server 名を `github-op-integrated` のまま維持するかどうかは、guideline の記述と合わせて決める。
3. `.agents/mcp/github-op-integrated/` を削除し、README の固有の記述（guideline へのリンクなど）は各リポジトリの `doc/guidelines/` 側へ移す。
4. `agent-configuration-management.md` の「MCP server 共通資材管理」と、decision log（0023 の後継）を更新する。
5. 第1世代（asahimaru、seeos）は CI read tool を持っていなかったので、allowlist の差分を確認してから移行する。

**slapex の移行のときに確かめること（M4 から送ったもの。2026-12-23）:**

- slapex 自身のリポジトリに、slapex の PAT で、relay ごしに届くこと（PR、issue、CI の read と、ふだん使う write）。M4 で確かめるのは、E2E リポジトリと E2E 用の PAT での read まで（D106）。
- 最初の数日の、ふだんの利用のデータ（D108）: `hub.log` の量（`doctor` の `hub.log is <size>`。[docs/manual-test.md](docs/manual-test.md) の #60）から、回転を入れるか、入れるならどの形かを決める（D78）。`idle_timeout` の既定（30 分）が使い方に合うか。起動し直しの上限（10 分に 3 回。D64。手順書の #51）が合うか。集めるときに、このために relay や `op` を動かさない。

## 14. 開発・配布

- **言語とツールチェーン:** Go（`go.mod` の `go 1.26.0` / `toolchain go1.26.11`）。`CGO_ENABLED=0`。Go はホストに入れず、Docker の `dev` コンテナで動かす（§14.2、D15）。
- **依存:** 最小限にする。TOML parser は `github.com/BurntSushi/toml`（D32）。CLI は標準の `flag` か軽量なライブラリ。MCP の Go SDK はテスト用の偽 upstream で使う（relay 本体の中継は自前で書く。§11-3）。
- **配布:** GoReleaser + GitHub Releases + `kiyohara/homebrew-tap`（slapex の release 基盤を流用）。

### 14.1 テストの層

| 層 | 内容 | 実行場所 | 必要なもの |
|---|---|---|---|
| 単体 | config、key の計算、ヘッダ展開、lock、op provider（モック）。op のモックにない動き（process group、任意の出力と終了コード）は、package 専用の代役（`internal/secret/testdata/bin/fake-op`）で試す | `dev` コンテナ（Linux）と CI | Docker |
| 結合 | 偽 upstream + hub + relay を並列に起動。secret は op のモック、`kind = "docker"` は偽の `docker` コマンド（`internal/testutil/fakedocker`）、repo root は偽の `git`（`internal/testutil/fakegit`）。relay の結合のテスト（`internal/cli`）は、テスト用バイナリを relay の役として起動し、relay はテスト用バイナリ自身を hub として起動する（`internal/cli` の `TestMain` は、第1引数が `hub` なら hub として動く） | `dev` コンテナ（Linux）と CI | Docker |
| macOS | 上の単体と結合のテストを、macOS 向けのテスト用バイナリにして Mac で実行する（unix socket のパス長、ファイルロック、プロセスの切り離し、`$TMPDIR`。D16） | ホストの Mac（`scripts/test-darwin.sh`） | Docker（ビルド用） |
| E2E | 本物の github-mcp-server（digest 指定の image）+ 本物の `op` + GitHub API + テスト用 PAT（§14.4） | ホストの Mac。明示的に有効にしたときだけ | Docker Desktop、1Password、テスト用 PAT |
| 実機 | MCP host ごとの挙動（cwd、PATH、プロトコルバージョン） | ホストの Mac（手動。`docs/manual-test.md`） | 各 MCP host |

手元で確かめられる OS は macOS と、コンテナの Linux。CI は、Linux と macOS（arm64）で走る（macOS は race なし。D122）。

**テストの書き方の制約**（macOS のテストを、Go のない Mac で動かすため。D16）

- テストの実行中に `go` コマンドを呼ばない（`go build`、`go run` など）。Mac には Go がない。
- テスト対象のバイナリ、偽 upstream、op のモックは、Go がなくても Mac 上で動く形にする（例: シェルスクリプトにする。または、テスト用バイナリ自身を別の役割で起動し直す）。
- テスト用バイナリは、そのパッケージのフォルダを cwd にして実行する（`go test` と同じ。`scripts/test-darwin.sh` がそうする）。`testdata/` は相対パスで読む。
- socket と lock は `t.TempDir()` の下に置く。リポジトリのフォルダ（コンテナでは bind mount）には置かない。socket は、`t.TempDir()` の下に作った 0700 のフォルダに置く（`t.TempDir()` が返すフォルダは 0755 で、hub の親フォルダの検査に通らない。D33）。macOS では `t.TempDir()` のパスが長く、unix socket のパス長の制限（§6.1）に当たりうるので、それもテストで確かめる（M2）。**パスが OS の上限に収まらないときに限り、`os.MkdirTemp` で作った短い名前のフォルダ（0700）に置き、`t.Cleanup` で消す。**
- `kind = "docker"` の upstream は、コンテナでは偽の `docker` コマンド（`internal/testutil/fakedocker`）で引数と手順を検証する。実物の Docker は、ホストの E2E だけで検証する（`dev` コンテナには Docker の socket を渡していない）。`docker` を名前で実行する前に、解決先が偽の `docker` であることを確かめる（`op` と同じ。[docs/test-doubles.md](docs/test-doubles.md) の §6.1）。
- relay の repo root の解決（`git rev-parse --show-toplevel`）は、偽の `git`（`internal/testutil/fakegit`。sh のスクリプト）で確かめる。本物の `git` は使わない（本物での確認は、M4 で、手動のスクリプトで行った。2026-12-23。[docs/results/m4.md](docs/results/m4.md) の §9）。`git` を名前で実行する前に、テスト対象が使う PATH の値を `fakegit` の `RequireFirstInPath` か `Resolve` に渡し、解決先が偽物であることを確かめる（`op` と同じ考え。[docs/test-doubles.md](docs/test-doubles.md) の §7）。
- package 専用の代役（op のモックや偽 upstream にない動きのためのもの）は、その package の `testdata/` か `main_test.go` に置いてよい。`internal/secret/testdata/bin/fake-op` は、名前が `op` ではなく、絶対パスでだけ実行する（名前で実行される `op` と取り違えないため）。
- 自動テスト（`go test`）は本物の `op` を呼ばない。op のモック（§14.3）を使う。本物の `op` は承認ダイアログが出るので、手動の確認と、明示的に有効にした E2E に限る。
- **テストは、`op` を名前で実行する前に、解決先が op のモックであることを確かめる**（D20）。開発機の Mac には本物の `op` があり、PATH の順番を誤ると、Mac でだけ本物に届く。確かめ方は、テスト対象が使う PATH の値を `opmock` の `RequireFirstInPath`（または `Resolve`）に渡す（何も実行しない）。テスト対象に渡す環境変数は、`os.Environ()` をそのまま使わず、必要なものだけにする（[docs/test-doubles.md](docs/test-doubles.md) の §1.1）。
- **op のモックを置かないテスト**（`op` が見つからない場合の確認など）は、実行の前に、テスト対象が使う PATH で `op` の解決先が**何もない**こと（`opmock.Resolve` の `ok` が false）を確かめる。relay、hub、運用コマンドは PATH の末尾にフォルダを補う（§5.1。M3）。補うフォルダは `internal/cli` の unexported な変数 `completeDirs` で、`internal/cli` の `TestMain` が、どの役でも最初に空にする（D92）。そのため、テストが渡す PATH だけを見ればよい。補完を確かめるテストは、`completeDirs` に `t.TempDir()` の下のフォルダを入れた子の役で行い、補った後の PATH を `RequireFirstInPath` に渡す。空にしないと、Mac では補った `/opt/homebrew/bin` の本物の `op` に届く。
- テストで使うダミーの token は、`github_pat_dummy` で始まる短い文字列にする（§11-1、[docs/test-doubles.md](docs/test-doubles.md) の §3）。
- `internal/testutil` を import するのは `_test.go` だけ（`.golangci.yml` の depguard で検査する）。
- `_darwin.go` のテスト（macOS の libproc を読む持ち主の確認など）は、`scripts/test-darwin.sh` でしか走らない（CI と `dev` コンテナでは、darwin 向けの vet と lint だけ。D61）。
- 別の uid の相手を使うテスト（`internal/upstream` の持ち主の確認）は、root のときだけ走り、そうでなければ skip する（`dev` コンテナの `scripts/dev.sh check` では走り、root でない CI では走らない）。
- 持ち主の確認の自己試験（`upstream.CheckOwnerSupport`）は、そのプロセスがほかのプロセスを起動していない間に呼ぶ（fork した直後の子は、自己試験の listener の写しを持つ）。自己試験を通すテストは並列にしない。並列のテストで `hub.Run` を動かすときは、自己試験だけを差し替える（ready のときと接続ごとの確認は本物のまま）。
- **race のもとでの子:** テストが起動するテスト用の代役（偽 upstream、偽の `docker`、package 専用の upstream の役など）の環境には `raceexit.Entry`（`internal/testutil/raceexit`。`GORACE=atexit_sleep_ms=0`）を足す。製品のコードを子として動かす役（hub の役、M2 の relay）と、子の環境を厳密に比べるテストには足さない。子を起動して出力を集める harness は、その出力を `raceexit.RequireNoReport` に渡し、子の中の race でテストを落とす（D42）。

### 14.2 ローカル開発環境の準備

開発はユーザーの Mac で行う（D12）。Go と golangci-lint はホストに入れず、Docker の `dev` コンテナ（`compose.yaml`、`tools/dev/Dockerfile`）で動かす（D15）。以前の cloud 環境の作り方（環境の設定、setup script、`scripts/cloud-session-setup.sh`）は廃止した。

**ホストに必要なもの**

| もの | 用途 | ない場合の `scripts/dev-doctor.sh` |
|---|---|---|
| Docker Desktop（`docker`、`docker compose`） | `dev` コンテナ、E2E の github-mcp-server | 失敗 |
| `gh` | PR と CI の操作 | 警告 |
| 1Password アプリと CLI（`op`） | 手動の確認、E2E | 警告（`--e2e` を付けると失敗）。通常の実行では PATH にあるかどうかだけを見て、`op` を実行しない |
| github-mcp-server v2.3.0 の digest 指定の image（D13） | E2E | 警告（`--e2e` を付けると失敗） |

Go、golangci-lint、github-mcp-server のバイナリは、ホストに入れない。`scripts/dev-doctor.sh` は確認するだけで、何も入れず、pull もしない。通常の実行では本物の `op` も実行しないので、いつ実行してもよい。**`--e2e` を付けると、バージョンの確認のために本物の `op`（`op --version`）を実行する。そのため `--e2e` の実行には、ユーザーの確認が要る**（D18）。

**コマンド**

| やること | コマンド |
|---|---|
| 前提条件の確認 | `scripts/dev-doctor.sh`（E2E の前は `scripts/dev-doctor.sh --e2e`。こちらは本物の `op` を実行するので、ユーザーの確認を得てから） |
| コンテナでコマンドを実行する | `scripts/dev.sh <command...>`（例: `scripts/dev.sh go test ./...`、`scripts/dev.sh golangci-lint run`） |
| push の前の確認（CI の Linux の job と同じ内容: build、vet、配るバイナリに入る module と `THIRD_PARTY_LICENSES` の照合、文書のリンクと決まりの確認（[docs/docscheck.md](docs/docscheck.md)）、test、race detector つきの test、lint。vet と lint は darwin 向けにも回す（`GOOS=darwin` の arm64 と amd64 の vet、arm64 の lint。実行はしない）） | `scripts/dev.sh check` |
| macOS 向けのバイナリを作る | `scripts/build-darwin.sh`（`bin/mcp-repo-relay` に出力。`bin/mcp-repo-relay version` で動作を確認できる） |
| macOS でテストを実行する | `scripts/test-darwin.sh [パッケージ...] [-- -test.v など]`（テスト用バイナリは `bin/darwin-test/` に出力） |
| macOS でテストを race detector つきで実行する（opt-in。プロセスを扱う変更の PR と、マイルストーンの区切りで） | `scripts/test-darwin.sh --race [パッケージ...] [-- -test.v など]`（テスト用バイナリは `bin/darwin-test-race/` に出力） |
| `dev` の image を作り直す | `docker compose build dev`（`tools/dev/Dockerfile` を変えたとき） |
| worktree に local 設定を配る | `scripts/worktree-setup.sh` |
| 手動の確認 #40、#41（前景の hub を Ctrl-C で止める、端末を閉じる）を、準備と判定つきで流す | `scripts/manual/hub-terminal/run.sh 40` か `run.sh 41`（`python3` が要る。手順は `docs/manual-test.md` の §4） |
| host のプロトコルの確認の、最小限の回と続きの回を、1歩ずつ進める | `scripts/manual/host-probe/run.sh stage1`、のちに `run.sh stage2`（`python3` が要る。main の checkout から実行する。手順は `docs/host-protocol-probe.md` の §1.3） |

**構成と、実測で確かめたこと**（2026-11-27。Docker Desktop 29.9.2、arm64）

- **project 名は `mcp-repo-relay` に固定している。** 別のフォルダ（別の worktree に相当）から実行しても、同じ image（作り直しなし）と同じ cache の volume が使われ、マウントされるのは実行したフォルダになることを確かめた。2つのフォルダから同時に実行しても動く。
  - 使うのは `docker compose run --rm` だけにする（`scripts/dev.sh` はこれを使う）。`docker compose down` は全 worktree のコンテナを消し、`down -v` は共有の cache も消す。
  - `docker compose run` が作る network（`mcp-repo-relay_default`）は、`down` を使わないのでホストに残る。害はない。
  - image は共有なので、`tools/dev/Dockerfile` が違うブランチが混ざると、古い image が使われうる。`scripts/dev-doctor.sh` は、image の中の Go と golangci-lint の版を `go.mod` と `ci.yml` に照らして検査する。ずれていたら `docker compose build dev` で作り直す。
- **Go:** 土台は `golang:1.26.11`（`go.mod` の `toolchain` と同じ）。この image の既定は `GOTOOLCHAIN=local` で、compose で `auto` に上書きしている。image の Go が `go.mod` の要求と同じなので、何もダウンロードされない（`go version` は 1.26.11 で、module cache に toolchain は入らなかった）。`go.mod` の `toolchain` を上げて image を作り直していない間は、`auto` が新しい toolchain の取得を試みる（存在しない版を指定すると、ダウンロードを試みて失敗することを確かめた）。
- **golangci-lint:** 公式 image `golangci/golangci-lint:v2.15.0` の `/usr/bin/golangci-lint` をコピーしている。linux/arm64 版と linux/amd64 版がある。Go 1.27.0 でビルドされていて、「対象の Go（1.26）以上でビルドされたもの」という条件を満たす。
- **`GOFLAGS=-buildvcs=false`:** git worktree では `.git` がファイルで、指す先がコンテナから見えない。Go 1.26.11 はこれを repository とみなさず、`GOFLAGS` を外してもビルドは成功し、VCS の情報は埋め込まれなかった（`-buildvcs=true` でも同じ）。worktree でのビルドに必須ではないが、main の checkout（`.git` がフォルダ）では VCS の情報が埋め込まれうるので（未実測）、どの checkout でも同じ結果になるように付けたままにする。release の version は ldflags で入れる（M5）。
- **cache:** module、build、golangci-lint の cache を、名前付き volume（`go-mod-cache`、`go-build-cache`、`golangci-lint-cache`）に持つ。
- **Docker の socket は渡さない**（コンテナからホストの Docker を操作させない）。`CGO_ENABLED=0`。
- **race detector:** `go test -race ./...` は、Linux（`dev` コンテナの `scripts/dev.sh check` と CI）で毎回走らせる。Linux の `-race` は cgo を要する（`CGO_ENABLED=0` のままでは `go: -race requires cgo` で止まる）ので、`check` と CI の race の step だけが `CGO_ENABLED=1` にする。image の gcc を使う。build、vet、cgo なしの test、`scripts/build-darwin.sh`、`scripts/test-darwin.sh` は `CGO_ENABLED=0` のまま（2026-11-30。race の追加の前後で、`bin/mcp-repo-relay` と macOS のテスト用バイナリの hash が同じだった）。**macOS では、`scripts/test-darwin.sh --race` で、race つきのテスト用バイナリを `dev` コンテナでクロスビルドし、Mac で実行する**（出力は `bin/darwin-test-race/`。race なしの `bin/darwin-test/` とは分ける）。darwin の race は cgo を要さないので `CGO_ENABLED=0` のままで、できたバイナリが依存するのはシステムのライブラリだけ（Go のない Mac で動く）。**opt-in で、ふだんは付けない。プロセスを扱う変更（socket、lock、子プロセスの起動と停止、signal）の PR と、マイルストーンの区切りで使う**（2026-11-30 のユーザーの決定）。CI の macOS の job は race を付けないので（D122）、macOS の race は手元だけで走る。`--race` は `--` より前のどこに書いてもよく、パッケージの指定と `--` の後の引数と組み合わせられる（例: `scripts/test-darwin.sh --race ./internal/hub -- -test.count=3`）。**`--` より前の、ほかの `-` で始まる引数（ハイフン1つの `-race`、`-v`、`-count=3` など）は、何もビルドせずにエラー（終了コード 1）にする。** 以前は `go list` にだけ渡って黙って捨てられ、`-race` と書くと race なしのまま通っていた。テスト用バイナリへのフラグは `--` の後ろに `-test.` を付けて書く（`--` の後ろは、いままでどおり何でも渡す）。付けたときは、最後の要約の行に `race` が付き（`... passed (darwin/arm64, race)`）、落ちた package を終了コードつきで並べる。テストの最中の race はそのテストを落とし（終了コード 1）、テストの後の終了の前の眠り（D42）の間に始まる race は、`PASS` の後に報告が出て終了コード 66 になる。`--race` を付けないときの、パッケージの指定と引数なしの動きは変わらない（`--race` を足す前後で、テスト用バイナリの sha256 と出力の形が同じだった）。**時間の目安**（2026-12-01。arm64、全 package、ビルドを含む）: race なしは約 42 秒、`--race` は約 61 秒。コンテナの中のビルドだけなら、build の cache が温まっていれば race つきで約 3 秒、build の cache が空なら約 12 秒（module の cache は温まった状態。race なしは約 2 秒と約 7 秒）。テストが起動する子の扱いは §14.1（D42）。
- **macOS 向けの成果物:** コンテナでクロスビルドした `bin/mcp-repo-relay` が Mac で `version` を実行でき、`go test -c` で作ったテスト用バイナリ（`internal/cli`）が Mac で通ることを確かめた。

**git worktree**

- 並行する作業は git worktree で分ける。worktree には gitignore 対象のファイルが入らないので、`.worktreeinclude` に列挙した local 設定（いまは `.claude/settings.local.json`）を、`scripts/worktree-setup.sh` で main worktree からコピーする（D17）。既定では既存のファイルを上書きしない（`--force` で上書き、`--dry-run` で確認だけ）。コピー元にファイルがない場合と、コピー先が symlink（またはその先が worktree の外）の場合は、コピーせずに終了コード 1 で終わる。
- `.worktreeinclude` には、raw secret を含むファイルを載せない。1Password の secret reference（`op://...`）だけを書いた設定は載せてよい。
- `bin/` は worktree ごと、Docker の image と cache は全 worktree で共有になる。

### 14.3 op のモック（`internal/testutil/opmock`）

本物の `op` の代わりに PATH の先頭に置く小さな実行ファイル。hub は本番と同じ `op` provider のコードを通る。`dev` コンテナ（Linux）と Mac の両方で、Go なしで動く形にする（§14.1 の制約）。テストハーネスが PATH を設定する。

実体は bash のスクリプト `internal/testutil/opmock/testdata/bin/op`（macOS 標準の bash 3.2 で動く）で、Go の helper（`internal/testutil/opmock`）が fixture、呼び出しの記録、環境変数を用意する。使い方、想定した出力形式、設計判断は [docs/test-doubles.md](docs/test-doubles.md) の §1。

- 対応するサブコマンド（hub が実際に使うものだけ）: `op read [-n|--no-newline] <ref>` と `op --version`（版の番号だけを出す）。`op inject` と `op run --env-file` は未対応。hub は `op read` を使うと決まった（D23。§5.3）ので、モックに足すものはない（`op inject` に切り替える場合は、そのときに足す。切り替えるかは未決。D23）。
- モックの使い方の誤り（未対応のサブコマンド、`OP_MOCK_*` の値の誤りなど）は、終了コード 64 と、`op mock:` で始まる stderr のメッセージで知らせる。`op` の失敗の再現（終了コード 1）と取り違えないようにするため。
- 値の解決: `op://VAULT/ITEM/FIELD` を、fixture ファイル（`OP_MOCK_FIXTURES=path/to/fixtures.env`。`op://...=value` 形式）か、環境変数（例: `OP_MOCK_VALUE__VAULT__ITEM__FIELD`）から引く。fixture に入れるのは、テスト用の偽の値だけ。E2E 用 PAT などの本物の secret は入れない（D19）。
- 失敗の再現（環境変数で切り替え。`op read` にだけ効く）:
  - `OP_MOCK_DELAY=<秒>`: 承認待ちの遅延
  - `OP_MOCK_GATE=<path>`: 承認待ちの関門。遅延の後、テストがこのファイルを作るまで答えない。上限は `OP_MOCK_GATE_LIMIT=<秒>`（既定は 120）で、過ぎたら終了コード 64 で終わる。待ちの間に何かが起きることを確かめるテストは、遅延の秒数に頼らず、関門を使う
  - `OP_MOCK_GATE_LOG=<path>`: 閉じた関門で待ち始めた呼び出しごとに1行を追記する。テストは、これで `op read` が関門で止まっていることを知る
  - `OP_MOCK_FAIL=denied|timeout|not_found|locked`: 本物の `op` に近いメッセージと終了コードで失敗する（遅延と関門の後）
- 呼び出しの記録:
  - `OP_MOCK_CALL_LOG=<path>`: 呼び出しごとに1行（`op` と引数をタブで区切ったもの。値は書かない）を追記する。遅延と関門の前に書く。行数が呼び出し回数になる。「2セッション目では `op` が呼ばれない」ことの検証に使う
- 本物の `op` の出力形式や終了コードは、想定した形式をテストに明記しておき、M4 で本物と照合する（本物の `op` を呼ぶので、ユーザーの確認を得てから行う。照合は要点に絞り、ユーザーが起動するスクリプトで行う。D100）。→ 照合した（2026-12-22。`op` 2.42.0）: 終了コード、stdout、失敗の種類は想定のとおり。エラーの文言は、想定の文と、ちょうどは同じでない（[docs/results/m4.md](docs/results/m4.md) の §5。モックの文は、まだ直していない）。
- モックでは「TTY のない常駐プロセスから呼んだときに承認ダイアログが本当に出るか」は確認できない。これは M4 に残す。→ 出ることを確かめた（2026-12-23。§11-4）。

### 14.4 E2E の対象リポジトリとテスト用 PAT

- E2E の対象はテスト専用リポジトリ **`kiyohara/mcp-repo-relay-e2e`**（private。2026-11-27 作成）。本体とはコードを共有しない独立したリポジトリで、fork ではない（D11）。
- PAT は fine-grained で、Repository access をこのリポジトリだけに絞る。権限は本番で推奨する組み合わせと同じにする。ローカルの E2E は PAT をそのまま GitHub に送るので、E2E が通ることが、推奨権限で足りることの確認になる（cloud では proxy が token を差し替えるため、これが成り立たなかった。§11-8）。
  - Metadata: Read（必須）、Issues: Read and write、Pull requests: Read and write、Actions: Read、Commit statuses: Read、Contents: Read
  - **Checks は付与できない。** fine-grained PAT の権限一覧に Checks がない（API ドキュメントには記載があるが、実際には GitHub App でしか選べない）。workflow の run、job、log は Actions: Read で読めるが、check run 系の API（PR の check 一覧や annotations）は 403 になる可能性がある。どの tool やメソッドが動くかを M4 で確認し、本番の推奨権限と README に反映する。slapex や bizdate の README にある「Checks: read」の記述も同じ理由で不正確。→ 確かめた（2026-12-23。下の箇条）。
  - **この権限で通らない操作（2026-12-23 の E2E。[docs/results/m4.md](docs/results/m4.md) の §6.3）。** allowlist の 16 tool は、どれも通る。通らなかったのは、次の2つだけ:
    - `pull_request_read` の `get_check_runs`: 403（Checks を付与できないため）。CI の結果は、`get_status`（Commit statuses: Read）と、`actions_list`、`actions_get`、`get_job_logs`（Actions: Read）で読める。
    - `update_pull_request` で PR を **draft にする** 変更: GraphQL の権限の断り（Pull requests: Read and write があっても）。逆の向き（draft でなくする）は、確かめていない。
  - **確かめていない経路:** 親つきの issue の作成、コメントの reaction、reviewers つきの PR の作成（調査メモの実測だけ）、artifact の取り出し（302）、失敗した job の log（設計メモ [docs/design/m4-github-e2e.md](docs/design/m4-github-e2e.md) の J7。D120）。
  - Contents: Read は、`create_pull_request` のため（D103。始めは No access だった）。Contents なしでは、E2E リポジトリ（private）で PR を作れなかった。GitHub の文書の権限の表にはない。
  - Contents: write、Actions: write、Administration、Secrets、Workflows などは付与しない。
  - 有効期限は 30〜90 日程度にし、期限が来たら再発行する。
- **PAT は 1Password だけに置き、`op://` の secret reference で参照する。E2E は本物の `op` で読む（D19）。** raw の値を、環境変数、ファイル、コマンドライン引数に置かない。op のモックの fixture にも渡さない。参照は、リポジトリの外の、利用者が決めたファイルに置く（D115、§11-9）。実リポジトリの PAT は使わない。
- E2E は、build tag `e2e` と環境変数 `MCP_RELAY_E2E=1` で明示的に有効にしたときだけ動く。CI と通常の `go test` では、コンパイルもされない（tag を付けても、環境変数がなければ skip する。D114）。本物の `op` を呼ぶと承認ダイアログが出るので、ユーザーが、自分の端末で、専用のスクリプト（`scripts/manual/e2e/run.sh` か、それを呼ぶもの）で実行する（D117）。
- PAT の値を log、テスト出力、コミットに出さない。テストの失敗メッセージでもマスクする。

テスト専用リポジトリに事前に用意してあるもの（PAT に Contents: write がないため、E2E の中では作れない）:

- `main`: README と `.github/workflows/e2e-ci.yml`（push / pull_request / workflow_dispatch で echo するだけ。Actions / Checks の read 系 tool が読む run を作る）
- `e2e-fixture` branch: `main` との差分として `fixture.txt` を1行だけ持つ。PR 作成テストに使う
- `e2e` ラベル

E2E の運用ルール:

- E2E が作る issue / PR には必ず `e2e` ラベルを付け、テストの最後に close する（issue は admin 権限がないと削除できないため、削除はしない）。close は E2E の tool（`issue_write`、`update_pull_request`）で行う。
- PR は `e2e-fixture` → `main` で作り、**merge せずに close する**。fixture branch を使い回すため。
- `main` と `e2e-fixture` の内容を E2E から変更しない。

## 15. 実装担当セッションへの申し送り

- **最初にやること:**
  1. [CLAUDE.md](CLAUDE.md)（作業ルール）と、担当するマイルストーンに関係する節を読む。
  2. `scripts/dev-doctor.sh` で前提条件を確かめる。git worktree で作業する場合は、`scripts/worktree-setup.sh` で local 設定を配る（§14.2）。
  3. `scripts/dev.sh check` が通ることを確かめてから、変更を始める。
- **ユーザーの確認が要ること:** 本物の `op` を呼ぶ操作（`scripts/dev-doctor.sh --e2e` を含む）、E2E リポジトリへの write、ホストの Mac へのインストールや設定変更など（CLAUDE.md）。MCP host ごとの挙動のように手動でしか確かめられないことは、手順を `docs/manual-test.md` にまとめる。
- **守ること:**
  - secret を log、引数、ファイルに出さない（§7）。
  - relay の stdout は MCP の JSON-RPC 専用。診断メッセージはすべて stderr へ出す。
  - 中継は JSON-RPC の本文を書き換えずに、バイト列またはメッセージ単位で素通しする（v1。relay が読む欄は D69。`server/discover` の扱いは D14）。これは本文についての原則で、hub は受けるパスとクライアントのヘッダを制限する（D21）。
  - fail-loud。暗黙の別手段への切り替えはしない。
  - テストの書き方の制約（§14.1）。
- **参考にするもの:**
  - slapex `.agents/mcp/github-op-integrated/`（README、wrapper、config-examples）と `.config/github-op-integrated.conf.example`。allowlist の方針、PAT の権限、`--no-masking` の理由。
  - slapex `doc/design/decision-log/0023-project-mcp-config.md`、`0051-worktree-local-config-provisioning.md`、`0053-cursor-mcp-config-path.md`。
  - bizdate `.agents/mcp/github-op-integrated/README.md` のトラブルシュート表。
  - asahimaru `support-antigravity` branch の commit `7c1f695`（PATH の補完）。
  - slapex `.goreleaser.yaml` と `.github/workflows/release.yml`（配布基盤）。
- **進め方:** マイルストーンごとに PR を作る。設計判断を変えた場合は §10 に追記する（変更理由も書く）。

## 16. 参考

- github-mcp-server: <https://github.com/github/github-mcp-server>
  - Server configuration（ヘッダや環境変数による tool の絞り込み）: `docs/server-configuration.md`
  - HTTP server モードの告知: <https://github.blog/changelog/2026-01-28-github-mcp-server-new-projects-tools-oauth-scope-filtering-and-new-features/>
- MCP 仕様（Transports / Streamable HTTP）: <https://modelcontextprotocol.io/specification>
- MCP Go SDK: <https://github.com/modelcontextprotocol/go-sdk>
- Codex MCP 設定: <https://developers.openai.com/codex/mcp>
- GoReleaser: <https://goreleaser.com/>

## 17. ライセンス

MIT License。全文は [LICENSE](LICENSE)（D111）。
