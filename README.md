# mcp-repo-relay

**リポジトリ単位で MCP server を常駐・共有し、secret を 1Password から一度だけ解決して注入する中継ツール。**

同じリポジトリを対象にした複数の agent セッション（Claude Code / Codex / Cursor）は、起動済みの MCP server を共有する。リポジトリが違えば別の MCP server が起動する。

> **Status: M0（調査と雛形）の途中。relay と hub は未実装**
> この README は、実装を担当するセッションへの仕様書・申し送りも兼ねている。実装中に判断が変わった場合は、この README と「設計判断の記録」節を更新すること。
> 開発はユーザーの Mac 上で行い、Go は Docker コンテナの中で動かす（§14.2）。作業ルールは [CLAUDE.md](CLAUDE.md)。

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

> MCP host からは普通の stdio MCP server に見える薄い **relay** と、`(リポジトリ, server 名)` ごとに1つだけ常駐する **hub** に分ける。hub が secret を一度だけ解決して保持し、upstream の MCP server へ中継する。

### 3.2 原則

- **実装は1か所、config は各リポジトリ。** 実装は `mcp-repo-relay` という単一の Go バイナリとして配布する。各リポジトリには `.config/mcp-repo-relay/<name>.toml` と、MCP host の起動定義だけを置く。
- **登録はプロジェクト単位のまま。** user 全体の設定ではなく、各リポジトリにコミットした `.mcp.json` などから `mcp-repo-relay <name>` を呼ぶ。
- **共有の単位は `(repo root, server 名)`。** 同じ組なら複数セッションで hub を共有する。どちらかが違えば別の hub になる。
- **server ごとに別プロセス。** 1リポジトリの全 server を1プロセスに束ねる gateway 型にはしない（理由は §10）。
- **汎用ツールとして作る。** GitHub 用の設定はプリセットやサンプルとして同梱する。
- **失敗したら止まる（fail-loud）。** config がない、`op` がない、承認されない、といった場合は明確なメッセージを出して止まる。勝手に別の手段へ切り替えない。

### 3.3 用語

| 用語 | 意味 |
|---|---|
| **MCP host** | Claude Code / Codex / Cursor など、MCP client として server を起動・接続する側 |
| **relay** | `mcp-repo-relay <name>` として MCP host から stdio で起動される薄いプロセス。セッションごとに1つ |
| **hub** | `(repo root, server 名)` ごとに1つ常駐するプロセス（同じバイナリの内部 subcommand）。secret を保持し、upstream へ中継する |
| **upstream** | 実際の MCP server（例: github-mcp-server の HTTP モード） |
| **key** | hub を識別する値。`hash(repo root + server 名 + config の内容)` |
| **state dir** | hub の socket / pid / lock / log を置く場所。例: `~/.local/state/mcp-repo-relay/<key>/` |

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

- cwd から repo root を求める（`git rev-parse --show-toplevel`。`--root` で上書き可能）。
- `<repo root>/.config/mcp-repo-relay/<name>.toml` を読み、key を計算する。
- state dir の lock を取り、生きている hub があれば再利用する。なければ hub を detach して起動し、socket が ready になるまで待つ。
- 起動後は stdio（MCP host 側、改行区切りの JSON-RPC）と hub（Streamable HTTP over unix socket）の間を中継する。
- secret は一切扱わない。

**hub（`mcp-repo-relay hub --key <key> ...`。内部用 subcommand）**

- config の secret reference を解決して、プロセスのメモリに保持する（v1 は 1Password CLI。§5.3）。
- upstream を起動して監視する（v1 は Docker コンテナか、ローカルバイナリの HTTP モード）。
- unix socket で Streamable HTTP を受け、upstream へ reverse proxy する。このとき認証ヘッダ（`Authorization: Bearer <token>`）や設定ヘッダ（例: `X-MCP-Tools`）を注入する。
- 最後にリクエストを受けた時刻と、応答中のリクエストの数を追跡し、idle timeout 後に upstream ごと終了する（§6.3）。
- 構造化ログを state dir に書く。

**upstream**

- v1 は HTTP（Streamable HTTP）で話せる MCP server に限る。
- github-mcp-server は HTTP server モードを持ち、token を request ごとの `Authorization` ヘッダだけで受け取る（v2.3.0 で確認済み。§11-1）。upstream 自身は secret を持たず、hub が注入する。

### 4.3 起動シーケンス

```
MCP host        relay                         hub                       upstream
   │ spawn(stdio)  │                             │                           │
   │──────────────▶│ repo root / config / key    │                           │
   │               │ flock(state/<key>/lock)     │                           │
   │               │ hub が生きているか確認         │                           │
   │               │  ├ 生きている → 接続          │                           │
   │               │  └ いない → spawn hub ─────▶│ secret 解決 (op)           │
   │               │                             │ upstream 起動 ───────────▶│
   │               │                             │ health check ────────────▶│
   │               │◀──────── socket ready ──────│                           │
   │               │ unlock                      │                           │
   │  initialize   │                             │                           │
   │──────────────▶│── POST /mcp ───────────────▶│── POST /mcp (+headers) ──▶│
   │◀──────────────│◀────────────────────────────│◀──────────────────────────│
```

### 4.4 MCP セッションの扱い

- MCP の Streamable HTTP では、upstream がクライアントごとに `Mcp-Session-Id` を払い出すことがある。relay 1つが MCP クライアント1つに当たる。
- hub は `Mcp-Session-Id` を素通しする。セッションを混ぜたり付け替えたりはしない。relay は、受け取った `Mcp-Session-Id` を覚えて以後のリクエストに付ける。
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
    "github": { "command": "mcp-repo-relay", "args": ["github"] }
  }
}
```

- 絶対パスを書かない。`mcp-repo-relay` は PATH（`brew install`）から解決する。
- GUI 経由で起動された host は PATH が狭いことがある。relay と hub は `/opt/homebrew/bin` と `/usr/local/bin` を PATH に補う（asahimaru の改善を取り込む）。**補うフォルダは PATH の末尾に足す。** すでに PATH にあるものを優先し、既存の要素より前には置かない（D20）。
  - 足す順番は `/opt/homebrew/bin`、`/usr/local/bin`。すでに PATH にあるフォルダは足さない（重複させない）。
  - 補うのは、relay と hub 自身のプロセスの PATH（と、そこから起動する `op`、`docker`、`git`、`exec` 方式の upstream に引き継がれる PATH）。利用者のシェルや host の環境は変えない。実装の形（自身の環境を書き換えるか、子プロセスに渡す環境だけを組み立てるか。relay と hub のどちらが補うか）は M3 で決める。
  - 補うフォルダは、テストで差し替えられる形で実装する（M3 への要件）。op のモックを置かないテスト（`op` が見つからない場合の確認など）が、Mac で本物の `op` に届かないようにするため（§14.1）。
  - 注意: GUI 経由の狭い PATH では、`/usr/bin` にもあるコマンド（`git` など）は system のものが先に見つかる。ターミナルから起動したとき（Homebrew のフォルダが PATH の前のほうにある）とは、解決先が変わりうる。hub は共有なので、どの host が先に hub を起動したかで変わる。開発に使っている Mac では、`op` と `docker` は `/usr/bin` になく、この影響を受けない（PR #4 の再レビューでの確認。ほかの環境は確かめていない）。

### 5.2 server 定義（各リポジトリ）

```
<repo root>/.config/mcp-repo-relay/
├── github.toml.example   # コミット: 雛形（op:// の placeholder と allowlist）
├── github.toml           # gitignore: 実際の op:// reference
├── slack.toml.example
└── slack.toml
```

`github.toml` の例（v1 案。フォーマットは実装時に確定する）:

```toml
# mcp-repo-relay server 定義: github
# raw token は書かない。secret は op:// reference で書く。

[upstream]
# upstream の起動方法。v1 は "docker" または "exec"
kind   = "docker"
# digest で固定する（下は v2.3.0。D13）。tool 名が1つでも変わると全リクエストが 400 になる（§11-1）
image  = "ghcr.io/github/github-mcp-server@sha256:f8ee4dedc7d5c8cb32854ab91cc92a31c55a8a5510708cf8742e9f9427588ca6"
args   = ["http"]                              # HTTP モードの起動引数（v2.3.0 で確認済み）
port   = 8082                                  # コンテナ内の listen port（v2.3.0 の既定値）。host 側は 127.0.0.1 のランダム port に bind
path   = "/mcp"

[secrets]
# hub 起動時に一度だけ解決し、hub のメモリにのみ保持する
GITHUB_TOKEN = "op://<VAULT>/<ITEM>/<FIELD>"

[inject.headers]
# upstream へのリクエストに hub が付与するヘッダ。${secrets.X} で secret を参照
"Authorization" = "Bearer ${secrets.GITHUB_TOKEN}"
"X-MCP-Tools"   = "list_pull_requests,search_pull_requests,pull_request_read,create_pull_request,update_pull_request,issue_read,list_issues,search_issues,issue_write,add_issue_comment,add_reply_to_pull_request_comment,pull_request_review_write,add_comment_to_pending_review,actions_get,actions_list,get_job_logs"
# "X-MCP-Readonly" = "true"

[inject.env]
# upstream プロセス（コンテナ）に渡す環境変数。secret を env で渡す必要がある upstream 用
# GITHUB_HOST = "github.example.com"

[lifecycle]
idle_timeout = "30m"       # 応答中のリクエストがなく、最後のリクエストからこの時間が過ぎたら停止
```

- allowlist の方針（`merge_pull_request`、push 系、`create_release`、`actions_run_trigger`、repository / secrets 設定を除外）は、slapex の `github-op-integrated` README の「tool allowlist の方針」をそのまま引き継ぐ。プリセットの example に注記として残す。
- `${secrets.X}` の展開は、hub 内で文字列置換するだけにとどめる。テンプレート言語は入れない。
- `kind = "exec"` の場合、hub は upstream を `127.0.0.1` のランダムな port で listen させる。github-mcp-server なら `http --listen-host 127.0.0.1 --port <port>` になる（`--listen-host` を省くと全インターフェイスに bind する）。port を引数に渡す書式は M1 で決める。
- upstream は、絞り込みの env やフラグを付けずに起動する。tool の絞り込みは `[inject.headers]` だけで行う。起動時の設定と混ぜると、tool が黙って減ったり増えたりする。GitHub プリセットでは `X-MCP-Toolsets` を注入しない（`X-MCP-Tools` との和集合になり、allowlist にない write tool が混ざる。§11-1）。

### 5.3 secret の解決

- v1 の secret provider は **1Password CLI** のみ。hub 起動時に `op read <ref>` で reference ごとに解決するか、`op inject` で一括して解決する。どちらにするかは実装時に決める。承認ダイアログは hub の起動時に1回だけ出る。
- テストでは、本物の `op` の代わりに **op のモック**（§14.3）を PATH の先頭に置く。これで本番と同じ `op` provider のコードをそのまま通せる。
- 補助として **`env` provider**（`env:VAR_NAME` で hub の環境変数を読む）も用意する。`op` 自体を使わない単体テストや、1Password を使わない利用者向け。
- provider は interface で抽象化しておく。将来 macOS Keychain なども足せるようにする。

## 6. ライフサイクル

### 6.1 key と state dir

- `key = sha256(realpath(repo root) + "\0" + server 名 + "\0" + config ファイルの内容)` の先頭16文字程度。
  - config の内容を key に含めるので、`.toml` を編集すると次の relay は別の hub を起動する。古い hub は idle timeout で消える。
- state dir は `${XDG_STATE_HOME:-~/.local/state}/mcp-repo-relay/<key>/`。
  - `hub.sock`: unix socket（0600）
  - `hub.pid`
  - `hub.lock`: 起動の排他用（flock）
  - `hub.log`
  - `meta.json`: repo root、server 名、起動時刻、upstream の port など（`ps` 表示用）
- unix socket のパス長制限（macOS は約104バイト）に注意する。state dir が深い場合は socket だけ `$TMPDIR` 配下の短いパスに置く。

### 6.2 起動と再利用

1. relay が `hub.lock` を排他で取る。
2. `hub.sock` に接続して health check（例: `GET /_relay/health`）を試す。
   - 成功したら再利用する。
   - 失敗したら（stale な socket や pid が死んでいる場合）掃除して hub を spawn する（`setsid` で detach し、stdio は `/dev/null` と log へ向ける）。
3. hub が ready になるまで待つ。timeout は承認待ちを考えて長め（例: 120秒）。待っている間は relay の stderr に「1Password の承認待ち」と出す。
4. lock を解放する。

### 6.3 終了

- hub は、最後にリクエストを受けた時刻と、応答中のリクエスト（開いている SSE ストリーム）の数を追跡する。応答中のリクエストがなく、最後のリクエストから `idle_timeout` を超えたら、upstream を止めてから自分も終了する。`Mcp-Session-Id` は数えない（github-mcp-server は stateless で、発行しない。§4.4）。
- SIGTERM と SIGINT を受けたら upstream を確実に止める（Docker なら `docker stop`、exec なら process group ごと kill）。
- hub が異常終了しても、次の relay が stale を検知して起動し直す。

### 6.4 worktree

- 既定の key の単位は `--show-toplevel`（worktree ごとに別の hub）。`.config/mcp-repo-relay/*.toml` は gitignore されていて worktree ごとに配置されるため、worktree 単位の分離が自然。
- 将来、`--share-worktrees`（`--git-common-dir` 単位）を選べるようにする余地を残す。

## 7. セキュリティ

| 論点 | 方針 |
|---|---|
| secret の保持場所 | hub のメモリだけ。ディスク、log、`meta.json`、コマンドライン引数、upstream の env（必要な upstream を除く）には書かない |
| relay と hub の通信 | unix socket（0600、state dir も 0700）。同じユーザーの別プロセスには到達できてしまう（現状の stdio + `op run` 方式でも同じ前提） |
| upstream の port | `127.0.0.1` のランダム port にだけ bind する。token をヘッダで注入する方式なら upstream 自身は secret を持たないので、port に直接来たリクエストは認証されない |
| 長寿命の token | hub の寿命 = token をメモリに持つ期間。`idle_timeout` で上限を設ける。`mcp-repo-relay stop` で即座に破棄できる |
| log | リクエストやレスポンスの本文、ヘッダの値は既定で記録しない。debug モードでも `Authorization` はマスクする |
| config の改ざん | `.toml` は repo 内にある。upstream の `image` や `command` を書き換えられると任意コードが実行されるので、`.toml.example` の変更はレビュー対象とする（現状の wrapper と同じ前提） |
| 権限の最小化 | GitHub 用プリセットでは fine-grained PAT（対象 repo を限定、`Contents: write` と `Actions: write` は付与しない）を推奨する。bizdate と slapex の README の記述を引き継ぐ |

## 8. CLI 案

```
mcp-repo-relay <name> [--root <dir>] [--config <file>]
    MCP host から呼ばれる relay モード（既定）。stdio で MCP を話す。

mcp-repo-relay ps
    稼働中の hub を一覧表示（key / repo / server 名 / 起動時刻 / 最終リクエスト時刻 / upstream）。

mcp-repo-relay stop [<name>] [--root <dir>] [--all]
    hub を停止する。引数なしなら cwd の repo の全 hub。

mcp-repo-relay logs <name> [--root <dir>] [-f]
    hub の log を表示する。

mcp-repo-relay doctor [<name>]
    前提を診断する（git / op / docker の有無、config の構文、socket パスの長さ、upstream の起動試験）。

mcp-repo-relay init <preset>
    preset（例: github）の .toml.example を .config/mcp-repo-relay/ に書き出し、.gitignore への追記を案内する。

mcp-repo-relay hub --key <key> ...     （内部用。直接は使わない）
mcp-repo-relay version
```

- エラーメッセージは英語で統一する（公開を想定）。README の日本語版は別ファイルにしてもよい。
- 終了コード: 0 = 正常、1 = 設定や前提のエラー、2 = hub の起動失敗や承認 timeout、など。

## 9. スコープ

### v1（最初のリリース）

- upstream は **HTTP（Streamable HTTP）で話せるもの**に限る。
- upstream の起動方法は `docker` と `exec`。
- secret provider は `op` と `env`。
- ヘッダ注入と env 注入。
- `ps` / `stop` / `logs` / `doctor` / `init github`。
- macOS（arm64 / amd64）と Linux。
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
| D4 | 共有単位は `(repo root, server 名)` | 同じリポジトリのセッション間では共有したい。リポジトリが違えば PAT も違うので分ける |
| D5 | server ごとに別の hub（gateway 型にしない） | secret の分離、障害の影響範囲、tool 名の衝突回避。MCP host は複数の server をもともと扱える |
| D6 | secret は hub が保持し、ヘッダで注入する | 1Password の承認が hub の起動時1回で済む（本来の目的「承認ダイアログを減らす」の延長）。upstream に secret を持たせずに済む |
| D7 | 汎用ツールにして、GitHub はプリセットにする | 同じ課題は他の MCP server にもある。公開したときの価値も上がる |
| D8 | v1 は HTTP 対応の upstream に限る | stdio の多重化は難所。github-mcp-server は HTTP モードがあるので v1 で十分 |
| D9 | 言語は Go | 起動が速い（relay はセッションごとに起動する）、単一バイナリ、GoReleaser と Homebrew で配布しやすい、標準ライブラリで unix socket / プロセス管理 / flock / reverse proxy が揃う、公式 MCP Go SDK がある、github-mcp-server も Go。slapex に Go と GoReleaser と Homebrew の知見がある |
| D10 | 名前は `mcp-repo-relay` | 公式の `github-mcp-server` と誤認されにくく、機能が名前から伝わる。`repomux` は既存の別プロジェクトがあるため避けた。**公開前に GitHub / Homebrew / npm / Go module の名前衝突を最終確認する** |
| D11 | E2E は専用リポジトリ `kiyohara/mcp-repo-relay-e2e` を対象にする（fork ではない独立したリポジトリ） | E2E が作る issue / PR で本体の履歴を汚さないため（issue は削除できず、公開時に見える）。token が漏れた場合の影響もテスト用リポジトリに限られる |
| D12 | 開発は全面的にローカル環境で行う（2026-11-27）。取りまとめ役も実装役も、ユーザーの Mac 上の Claude Code セッションで動かす。Claude Code の cloud セッションは使わない。これに合わせて、M4a（cloud）と M4b（ローカル）を1つの M4 にまとめる（§12） | cloud では制約が多すぎた（§11-8）。GitHub proxy が `Authorization` を差し替えるので、PAT の権限を検証できない。GraphQL が常に 403 で、allowlist の 16 tool のうち 8 tool しか検証できない。log 系 API の redirect を proxy がたどる。Docker の bridge network から外へ出られない。ローカルなら、本物の GitHub API、1Password、Docker、MCP host を同じ環境で確かめられる |
| D13 | upstream の github-mcp-server は **v2.3.0** に固定し、digest 指定の Docker image（§5.2）だけを使う。バイナリ（release、`go install`）はホストに入れない（2026-11-27） | M0 の調査はすべて v2.3.0 で行った。tool 名が1つでも変わると全リクエストが 400 になるので、tag ではなく digest で固定する。`exec` 方式は偽 upstream で検証する。E2E（M4）の前に patch（v2.3.x）が出ていないかを確かめ、上げる場合は調査メモ §3 と §5 の実測をやり直す |
| D14 | MCP プロトコル 2026-07-28 への対応は、host の実際の挙動を確かめてから決める（2026-11-27）。当面は、v1 を 2025-11-25 までに限る形で実装する（relay は `server/discover` を upstream に送らず、「未対応」の JSON-RPC error を自分で返して、host を `initialize` に戻らせる）。各 MCP host が stdio で実際に使うバージョンを **M2 の前に**確かめ、relay か hub が本文から `Mcp-Method` などのヘッダを作るかどうかを決める | 2026-07-28 では、HTTP 側に本文と一致するヘッダが必須で、「中継は中身を解釈しない」原則と両立しない（§11-3。調査メモ §4.3 の案3）。小さく作り、必要が確認できてから広げる。ローカルなら host の挙動をすぐ確かめられる。host がどの error code で `initialize` に戻るかは、実装時に確かめる |
| D15 | Go と golangci-lint はホストに入れず、Docker の `dev` コンテナで動かす（§14.2）。compose の project 名は `mcp-repo-relay` に固定する。Go の版は `go.mod` の `toolchain`、golangci-lint の版は `ci.yml` と同じものに固定し、`scripts/dev-doctor.sh` でずれを検査する。Docker の socket はコンテナに渡さない | slapex と同じやり方で、ホストに入れるものを増やさない。project 名を固定すると、git worktree が違っても image と cache を共有できる。版を固定するのは、手元と CI で結果を揃えるため（`golang:1.26` の tag は手元では 1.26.4 を指していて、CI の 1.26.11 とずれていた）。socket を渡さないのは、コンテナからホストの Docker を操作させないため |
| D16 | macOS 固有の挙動（unix socket のパス長、ファイルロック、プロセスの切り離し、`$TMPDIR`）は、コンテナで `GOOS=darwin` 向けにクロスビルドしたテスト用バイナリを Mac で実行して確かめる（`scripts/test-darwin.sh`）。CI は Linux だけ。macOS のランナーを足すかは M2 で検討する | ホストに Go を入れずに、配布先の OS で同じテストを走らせられる。その代わり、テストは実行時に `go` を呼べない（§14.1 の制約） |
| D17 | gitignore 対象の local 設定（`.claude/settings.local.json` など）は、`.worktreeinclude` に列挙し、`scripts/worktree-setup.sh` で main worktree から worktree へコピーする | 作業ごとに git worktree を切るので、local 設定（追加フォルダ、ほかのリポジトリへの書き込み禁止）が worktree に引き継がれない。slapex の decision log 0051 と同じ方式で、コピーする対象を allowlist で明示する。raw secret を含むファイルは載せない |
| D18 | 通常の `scripts/dev-doctor.sh` は本物の `op` を実行しない。PATH にあるかどうかだけを見る。`op` のバージョンの確認（`op --version`）は `--e2e` を付けたときだけ行い、`--e2e` の実行にはユーザーの確認が要る。「本物の `op` を呼ぶ操作は必ずユーザーに確認する」という規則に、例外は作らない（2026-11-27） | `op --version` は sign-in も承認ダイアログも伴わないが、例外を認めると規則の線引きが曖昧になる。doctor はセッションの開始時に毎回実行するものなので、確認なしで実行できる内容に留める。PR #3 のレビューで、規則と手順の食い違いとして指摘された |
| D19 | E2E 用 PAT は 1Password だけに置き、E2E は本物の `op` で読む。raw の値を、環境変数、ファイル、コマンドライン引数に置かない。op のモックの fixture にも渡さない（2026-11-27）。ハーネスが本物の `op` をどう呼ぶかの細部は M4 で決める（§11-9） | op のモックの fixture はファイルか環境変数なので、PAT を渡すと raw の値を置くことになる。本物の `op` で読めば、E2E は本番と同じ経路（1Password → hub → upstream）を通る。値の置き場所を1つに絞ると、漏れる経路も減る |
| D20 | relay と hub が PATH に補うフォルダ（`/opt/homebrew/bin`、`/usr/local/bin`）は、PATH の**末尾**に足す。既存の要素より前には置かない（§5.1）。足す順番は `/opt/homebrew/bin`、`/usr/local/bin` で、すでに PATH にあるフォルダは足さない。補うのは relay と hub 自身のプロセスの PATH で、利用者の環境は変えない。補うフォルダは、テストで差し替えられる形で実装する（実装の形は M3 で決める）。あわせて、テストは `op` を名前で実行する前に、解決先が op のモックであること（モックを置かないテストでは、解決先が何もないこと）を確かめる（§14.1）（2026-11-27） | 利用者の PATH を尊重する。利用者が PATH の前のほうに置いた `op` や `docker` を、補ったフォルダのものが押しのけない。もう1つは、テストの事故を防ぐため。開発機の Mac には本物の `op` が `/opt/homebrew/bin` にあり、先頭に補うと、PATH の先頭に置いた op のモックより先に本物が見つかって、承認ダイアログが開く。コンテナと CI には本物の `op` がないので、この誤りは Mac でしか表に出ない。asahimaru の修正は先頭に足していたが、目的（GUI 経由の狭い PATH で `op` と `docker` を見つける）は末尾でも満たせる。PR #4 のレビューで指摘された。末尾に足すだけでは守れない場合が1つある: op のモックを PATH に置かないテスト（`op` が見つからない場合の確認など）は、補ったフォルダの本物の `op` に届く。そのため、補うフォルダをテストで差し替えられる形にする。引き換えに、GUI 経由の狭い PATH では、`/usr/bin` にもあるコマンド（`git` など）は system のものが先に見つかり、ターミナルから起動したときと解決先が変わりうる（§5.1） |

テスト用の代役（op のモックと偽 upstream）の設計判断（T1〜T16）は、[docs/test-doubles.md](docs/test-doubles.md) の §4 に置く。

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
   - ローカルでの追加確認（2026-11-27、Docker Desktop）: この image は `docker run -p 127.0.0.1::8082 <image> http` で起動でき、ホストから `GET /.well-known/oauth-protected-resource` が 200、`Authorization` なしの `POST` が 401 になった（cloud で必要だった `--network host` は付けていない）。`Authorization: Bearer` の値が GitHub の token の形式でないと、400（`Authorization header is badly formatted`）になる（`Bearer dummy-...` は 400、`Bearer ghp_dummy` は 200）。テストでダミーの token を使うときは、形式を合わせる。コンテナから GitHub API に届くかどうかは、まだ確かめていない（M4）。
   - **classic PAT の形の token では、scope の取得が走る**（2026-11-27、PR #4 のレビューでの実測）。`ghp_` で始まる値と16進40桁の値を受け取ると、upstream は認証を通ったリクエストのたびに `HEAD https://api.github.com/` を送ろうとする（proxy と名前の上書きで GitHub への接続を失敗させたコンテナでは、`initialize`、`ping`、通知、`tools/list` のどれでも毎回試みた。ネットワークそのものを切った測定ではない。成功したときに結果を使い回すかどうかは確かめていない）。`github_pat_`、`gho_`、`ghs_` で始まる値では試みない。このため、**本物の image に送るダミーの token は `github_pat_` で始める**（決まりは [docs/test-doubles.md](docs/test-doubles.md) の §3）。上の「`Bearer ghp_dummy` は 200」の実測と、偽 upstream を作ったときの最初の突き合わせは、外向きの通信を止めずに `ghp_` の値を送っているので、ダミーの token を付けた `HEAD` が GitHub に届いていた可能性がある（当時のログがなく、確かめられない）。本物の image に送って確かめ直すときは、`--network none` で起動して外向きの通信を止める（確かめ方を含めて [docs/test-doubles.md](docs/test-doubles.md) の §2.3）。
2. **MCP host ごとの起動時の cwd**（M4 で確かめる）
   - Claude Code / Codex / Cursor（IDE と cursor-agent）がプロジェクト単位の stdio server を起動するとき、cwd が repo root（または worktree root）になるか。ならない host があれば、環境変数や `--root` での回避策を README に書く。
3. **MCP の Go SDK を使う範囲** — **判断材料を整理済み。** 詳細: [docs/investigation/m0-github-mcp-server.md §4](docs/investigation/m0-github-mcp-server.md#4-relay-の中継を-mcp-go-sdk-でやるか自前でやるか11-3)
   - 推奨は自前（`net/http` と行単位の読み書き）。SDK の transport を直接使っても、エラー処理が relay の要求と合わず、下記のヘッダも作ってくれない。SDK はテスト用の偽 upstream で使う。
   - プロトコル 2026-07-28 では、HTTP 側に `Mcp-Method` / `Mcp-Name` / `Mcp-Param-owner` / `Mcp-Param-repo` ヘッダが必須で、本文と一致しないと upstream が 400 を返す。stdio の host はヘッダを送らないので、relay か hub が JSON-RPC の本文を読んで作る必要があり、「中継は中身を解釈しない」方針と両立しない。
   - **決定（2026-11-27、D14）:** 当面は、v1 を 2025-11-25 までに限る形で実装する。各 host が stdio でどのバージョンを使うかを M2 の前にローカルで確かめ、ヘッダを作るかどうかはその結果で決める。
4. **`op` を非対話の detach プロセスから起動したときの挙動**
   - TTY がない hub から `op read` を呼んだとき、1Password デスクトップアプリ連携の承認ダイアログが正しく出るか。本物の 1Password で確かめる（M4）。
   - 承認待ちの遅延、拒否、timeout、存在しない参照に対する hub のエラー処理は、op のモックで自動テストする（§14.3）。メッセージの読み分けは bizdate README のトラブルシュート表を参照。
5. **idle の判定基準** — **方針は決まった（M0 の調査）。** 実装は M3
   - Streamable HTTP はリクエストごとの接続で、github-mcp-server は stateless（`Mcp-Session-Id` を発行しない）なので、接続数やセッション数では判定できない。最後にリクエストを受けた時刻と、応答中のリクエスト（開いている SSE ストリーム）の数で判定する（§6.3）。
6. **socket パスの長さと配置**（§6.1）。
7. **ライセンス**（MIT 想定）。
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
       - このため cloud では、issue の close、review 系、`list_issues`、draft の切り替えを tool で検証できなかった。**ローカルでは GraphQL も通るので、16 tool すべてを E2E で検証する（M4）。**
     - **redirect を proxy がたどる:** log 系の API（`.../actions/jobs/{id}/logs` など）は本来 302 を返すが、proxy 経由では 200 と本文が返る。github-mcp-server は 302 を期待するので、`get_job_logs`（`job_id` 指定）と `actions_get` の `get_workflow_run_logs_url` は cloud では失敗した。
     - **token は proxy が差し替える:** E2E 用 PAT、でたらめな token、token なしのどれで `api.github.com` を叩いても、同じ認証情報（admin 相当）で通った。そのため cloud の E2E では、PAT の権限を検証できなかった。以前この項目にあった「自分で設定した token（`GH_TOKEN` など）は、そのまま通る」という記述は誤りで、公式ドキュメントの記述と実測が違っていた。詳細: [docs/investigation/m0-github-mcp-server.md §6](docs/investigation/m0-github-mcp-server.md#6-cloud-の-github-proxy-は-token-を差し替える)
   - Docker の bridge network のコンテナからは、cloud の外向き proxy（host の `127.0.0.1`）に届かなかった。`docker` 方式で GitHub API まで通すには、`--network host` と、`HTTPS_PROXY`、CA bundle の受け渡しが要った（調査メモ §2.2）。ローカルの Docker Desktop では不要の見込みで、追加の指定手段（`[upstream] docker_args` など）が要るかどうかは M1 で決める。
   - network secret（セッションから見えない形で proxy が認証情報を付与する機能）は GitHub 宛てには使えない。そのため cloud では、E2E 用 PAT を環境変数 `MCP_RELAY_E2E_GITHUB_TOKEN` で渡していた。この環境変数は、ローカルの開発では使わない（cloud 環境に登録した値は、ユーザーが削除する）。PAT は 1Password に保管する（§14.4）。
   - 複数のリポジトリを添付したセッションでは、リポジトリの `.claude/settings.json` の hook（SessionStart など）が読み込まれなかった。
9. **ローカルの E2E が PAT を受け取る経路** — **決定（2026-11-27、D19）:** 本物の `op` で読む
   - PAT は 1Password だけに置く。op のモックの fixture には渡さない（fixture はファイルか環境変数なので、raw の値を置くことになる）。
   - 残り（M4 で決める）: E2E のハーネスが本物の `op` をどう呼ぶか。secret reference（`op://...`）をどこに書くか、op のモックを PATH の先頭に置く通常のテストとどう切り替えるか、など。
10. **CI に macOS のランナーを足すか**（M2 で検討する。D16）
    - 課金の倍率は、そのときに確かめる。

## 12. 実装計画

各マイルストーンは PR 単位で進める。完了条件を満たしたら次へ進む。

### M0: 調査と雛形

- §11 の 1〜4 を調査し、結果をこの README に反映する。1 と 3 は調査済み（3 のうち、host が使うプロトコルバージョンの確認は M2 の前。D14）。2 と 4 は、本物の MCP host と 1Password が要るので M4 で確かめる。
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
- **完了条件:** テスト用の偽 upstream（Go で書いた最小の Streamable HTTP MCP server）に対し、`initialize` → `tools/list` → `tools/call` が hub 経由で通り、注入したヘッダが upstream に届く。これを自動テストにする。

### M2: relay（stdio ⇔ hub、起動と再利用）

- **着手の前に:** 各 MCP host（Claude Code / Codex / Cursor）が stdio で使う MCP プロトコルバージョンをローカルで確かめ、2026-07-28 のヘッダを relay か hub で作るかどうかを決める（D14）。
- repo root と key の計算、state dir、flock、hub の spawn と ready 待ち、stale の掃除。
- macOS 固有の挙動（socket のパス長、flock、プロセスの切り離し）は `scripts/test-darwin.sh` で確かめる。CI に macOS のランナーを足すかを検討する（D16）。
- stdio ⇔ Streamable HTTP の中継（`Mcp-Session-Id` の保持、SSE の応答と通知の stdout への書き出し）。
- **完了条件:** relay を並列に N 個起動しても hub は1つだけ立ち、すべてのセッションで tool 呼び出しが成功する。別の repo root では別の hub が立つ。config を変えると別の key になる。これらを自動テストにする。

### M3: ライフサイクルと運用コマンド

- idle timeout、シグナル処理、upstream の確実な停止。
- `ps` / `stop` / `logs` / `doctor`。
- PATH の補完（`/opt/homebrew/bin`、`/usr/local/bin` を末尾に足す。補うフォルダはテストで差し替えられる形にし、実装の形はここで決める。§5.1、D20）。
- **完了条件:** idle 後に hub と upstream が消える。hub を kill -9 しても次の relay が復旧する。

### M4: GitHub プリセットと E2E（ローカルの Mac）

以前は M4a（cloud）と M4b（ローカル）に分けていた。開発をローカルへ移したので、1つにまとめた（D12）。本物の `op` を呼ぶ操作と、E2E リポジトリへの write は、ユーザーの確認を得てから行う（CLAUDE.md）。

- `init github` と `github.toml.example`（slapex の allowlist、除外方針、PAT 権限の注記を移植）。
- 本物の github-mcp-server（digest 指定の Docker image。D13）と本物の GitHub API での E2E。対象はテスト専用リポジトリ `kiyohara/mcp-repo-relay-e2e`。token は、1Password に保管したテスト用 PAT を本物の `op` で読む（§14.4、D19）。
  - allowlist の 16 tool すべてを一通り呼ぶ。issue の作成、コメント、close。PR の作成、更新、close。review 系。CI の read と log の取得。
  - allowlist 外の tool（例: `merge_pull_request`）が一覧に出ず、呼び出しも拒否されることを確認する。
  - **PAT の権限の検証:** 推奨する権限（Checks なし、Contents: No access）で、各 tool とメソッドが通るかを確かめる。403 になるものを洗い出し、推奨する権限と README に反映する。
  - `exec` 方式は偽 upstream で検証する（github-mcp-server のバイナリは入れない。D13）。
  - Docker Desktop のコンテナから GitHub API に届くこと、追加の `docker` 引数が要らないことを確かめる（§11-8）。
- 本物の 1Password: TTY のない hub からの承認ダイアログ、承認後の動作、2セッション目で承認が出ないこと。op のモックが想定した出力形式と終了コードを、本物の `op` と照合する（§14.3）。
- MCP host ごとの起動時の cwd（Claude Code / Codex / Cursor の IDE と cursor-agent）。
- GUI 経由で起動した host での PATH の補完。
- **完了条件:** relay を並列に起動した複数セッションから、1つの hub 経由で上記の操作が成功する。E2E は、環境変数で明示的に有効にしたときだけ動き、CI と通常の `go test` では skip される。slapex で既存の `github-op-integrated` を置き換え、各 host から PR や issue の操作と CI の read ができる。同じリポジトリの2セッション目で 1Password の承認が出ない。手動で行う手順は `docs/manual-test.md` に残す。

### M5: 配布

- GoReleaser（slapex の `.goreleaser.yaml` を参考に darwin / linux、amd64 / arm64）と GitHub Actions の release workflow。
- `kiyohara/homebrew-tap` への formula（または cask）公開。
- README の英語化（または `README.ja.md` への分離）、LICENSE、CHANGELOG。
- **完了条件:** `brew install kiyohara/tap/mcp-repo-relay` で導入でき、slapex の設定から動く。

## 13. 既存リポジトリからの移行

M4 と M5 の後、slapex → bizdate → asahimaru → seeos の順で進める。

1. `mcp-repo-relay init github` で `.config/mcp-repo-relay/github.toml.example` を生成し、既存の `.config/github-op-integrated.conf`（または `github.env`）の `op://` reference を移す。
2. `.mcp.json`、`.codex/config.toml`、`.cursor/mcp.json` の command を `mcp-repo-relay` + `["github"]` に差し替える。server 名を `github-op-integrated` のまま維持するかどうかは、guideline の記述と合わせて決める。
3. `.agents/mcp/github-op-integrated/` を削除し、README の固有の記述（guideline へのリンクなど）は各リポジトリの `doc/guidelines/` 側へ移す。
4. `agent-configuration-management.md` の「MCP server 共通資材管理」と、decision log（0023 の後継）を更新する。
5. 第1世代（asahimaru、seeos）は CI read tool を持っていなかったので、allowlist の差分を確認してから移行する。

## 14. 開発・配布

- **言語とツールチェーン:** Go（`go.mod` の `go 1.26.0` / `toolchain go1.26.11`）。`CGO_ENABLED=0`。Go はホストに入れず、Docker の `dev` コンテナで動かす（§14.2、D15）。
- **依存:** 最小限にする。TOML parser（例: `github.com/BurntSushi/toml` か `github.com/pelletier/go-toml/v2`）。CLI は標準の `flag` か軽量なライブラリ。MCP の Go SDK はテスト用の偽 upstream で使う（relay 本体の中継は自前で書く。§11-3）。
- **配布:** GoReleaser + GitHub Releases + `kiyohara/homebrew-tap`（slapex の release 基盤を流用）。

### 14.1 テストの層

| 層 | 内容 | 実行場所 | 必要なもの |
|---|---|---|---|
| 単体 | config、key の計算、ヘッダ展開、lock、op provider（モック） | `dev` コンテナ（Linux）と CI | Docker |
| 結合 | 偽 upstream + hub + relay を並列に起動。secret は op のモック、`kind = "docker"` は偽の `docker` コマンド | `dev` コンテナ（Linux）と CI | Docker |
| macOS | 上の単体と結合のテストを、macOS 向けのテスト用バイナリにして Mac で実行する（unix socket のパス長、ファイルロック、プロセスの切り離し、`$TMPDIR`。D16） | ホストの Mac（`scripts/test-darwin.sh`） | Docker（ビルド用） |
| E2E | 本物の github-mcp-server（digest 指定の image）+ 本物の `op` + GitHub API + テスト用 PAT（§14.4） | ホストの Mac。明示的に有効にしたときだけ | Docker Desktop、1Password、テスト用 PAT |
| 実機 | MCP host ごとの挙動（cwd、PATH、プロトコルバージョン） | ホストの Mac（手動。`docs/manual-test.md`） | 各 MCP host |

手元で確かめられる OS は macOS と、コンテナの Linux。CI は Linux だけ（macOS のランナーは §11-10）。

**テストの書き方の制約**（macOS のテストを、Go のない Mac で動かすため。D16）

- テストの実行中に `go` コマンドを呼ばない（`go build`、`go run` など）。Mac には Go がない。
- テスト対象のバイナリ、偽 upstream、op のモックは、Go がなくても Mac 上で動く形にする（例: シェルスクリプトにする。または、テスト用バイナリ自身を別の役割で起動し直す）。
- テスト用バイナリは、そのパッケージのフォルダを cwd にして実行する（`go test` と同じ。`scripts/test-darwin.sh` がそうする）。`testdata/` は相対パスで読む。
- socket と lock は `t.TempDir()` の下に置く。リポジトリのフォルダ（コンテナでは bind mount）には置かない。macOS では `t.TempDir()` のパスが長く、unix socket のパス長の制限（§6.1）に当たりうるので、それもテストで確かめる（M2）。
- `kind = "docker"` の upstream は、コンテナでは偽の `docker` コマンドで引数と手順を検証する。実物の Docker は、ホストの E2E だけで検証する（`dev` コンテナには Docker の socket を渡していない）。
- 自動テスト（`go test`）は本物の `op` を呼ばない。op のモック（§14.3）を使う。本物の `op` は承認ダイアログが出るので、手動の確認と、明示的に有効にした E2E に限る。
- **テストは、`op` を名前で実行する前に、解決先が op のモックであることを確かめる**（D20）。開発機の Mac には本物の `op` があり、PATH の順番を誤ると、Mac でだけ本物に届く。確かめ方は、テスト対象が使う PATH の値を `opmock` の `RequireFirstInPath`（または `Resolve`）に渡す（何も実行しない）。テスト対象に渡す環境変数は、`os.Environ()` をそのまま使わず、必要なものだけにする（[docs/test-doubles.md](docs/test-doubles.md) の §1.1）。
- **op のモックを置かないテスト**（`op` が見つからない場合の確認など）は、relay と hub が補うフォルダ（§5.1）をテスト用のものに差し替え、実行の前に、テスト対象が使う PATH で `op` の解決先が**何もない**こと（`opmock.Resolve` の `ok` が false）を確かめる。差し替えないと、Mac では補った `/opt/homebrew/bin` の本物の `op` に届く。
- テストで使うダミーの token は、`github_pat_dummy` で始まる短い文字列にする（§11-1、[docs/test-doubles.md](docs/test-doubles.md) の §3）。
- `internal/testutil` を import するのは `_test.go` だけ（`.golangci.yml` の depguard で検査する）。

### 14.2 ローカル開発環境の準備

開発はユーザーの Mac で行う（D12）。Go と golangci-lint はホストに入れず、Docker の `dev` コンテナ（`compose.yaml`、`tools/dev/Dockerfile`）で動かす（D15）。以前の cloud 環境の作り方（環境の設定、setup script、`scripts/cloud-session-setup.sh`）は廃止した。

**ホストに必要なもの**

| もの | 用途 | ない場合の `scripts/dev-doctor.sh` |
|---|---|---|
| Docker Desktop（`docker`、`docker compose`） | `dev` コンテナ、E2E の github-mcp-server | 失敗 |
| `gh` | PR と CI の操作 | 警告 |
| 1Password アプリと CLI（`op`） | コミットの署名、手動の確認、E2E | 警告（`--e2e` を付けると失敗）。通常の実行では PATH にあるかどうかだけを見て、`op` を実行しない |
| github-mcp-server v2.3.0 の digest 指定の image（D13） | E2E | 警告（`--e2e` を付けると失敗） |

Go、golangci-lint、github-mcp-server のバイナリは、ホストに入れない。`scripts/dev-doctor.sh` は確認するだけで、何も入れず、pull もしない。通常の実行では本物の `op` も実行しないので、いつ実行してもよい。**`--e2e` を付けると、バージョンの確認のために本物の `op`（`op --version`）を実行する。そのため `--e2e` の実行には、ユーザーの確認が要る**（D18）。

**コマンド**

| やること | コマンド |
|---|---|
| 前提条件の確認 | `scripts/dev-doctor.sh`（E2E の前は `scripts/dev-doctor.sh --e2e`。こちらは本物の `op` を実行するので、ユーザーの確認を得てから） |
| コンテナでコマンドを実行する | `scripts/dev.sh <command...>`（例: `scripts/dev.sh go test ./...`、`scripts/dev.sh golangci-lint run`） |
| push の前の確認（CI と同じ内容: build、vet、test、race detector つきの test、lint） | `scripts/dev.sh check` |
| macOS 向けのバイナリを作る | `scripts/build-darwin.sh`（`bin/mcp-repo-relay` に出力。`bin/mcp-repo-relay version` で動作を確認できる） |
| macOS でテストを実行する | `scripts/test-darwin.sh [パッケージ...] [-- -test.v など]`（テスト用バイナリは `bin/darwin-test/` に出力） |
| `dev` の image を作り直す | `docker compose build dev`（`tools/dev/Dockerfile` を変えたとき） |
| worktree に local 設定を配る | `scripts/worktree-setup.sh` |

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
- **race detector:** `go test -race ./...` は、Linux（`dev` コンテナと CI）だけで走らせる。Linux の `-race` は cgo を要する（`CGO_ENABLED=0` のままでは `go: -race requires cgo` で止まる）ので、`check` と CI の race の step だけが `CGO_ENABLED=1` にする。image の gcc を使う。build、vet、cgo なしの test、`scripts/build-darwin.sh`、`scripts/test-darwin.sh` は `CGO_ENABLED=0` のまま（2026-11-30。race の追加の前後で、`bin/mcp-repo-relay` と macOS のテスト用バイナリの hash が同じだった）。macOS の `scripts/test-darwin.sh` では race を走らせない。
- **macOS 向けの成果物:** コンテナでクロスビルドした `bin/mcp-repo-relay` が Mac で `version` を実行でき、`go test -c` で作ったテスト用バイナリ（`internal/cli`）が Mac で通ることを確かめた。

**git worktree**

- 並行する作業は git worktree で分ける。worktree には gitignore 対象のファイルが入らないので、`.worktreeinclude` に列挙した local 設定（いまは `.claude/settings.local.json`）を、`scripts/worktree-setup.sh` で main worktree からコピーする（D17）。既定では既存のファイルを上書きしない（`--force` で上書き、`--dry-run` で確認だけ）。コピー元にファイルがない場合と、コピー先が symlink（またはその先が worktree の外）の場合は、コピーせずに終了コード 1 で終わる。
- `.worktreeinclude` には、raw secret を含むファイルを載せない。1Password の secret reference（`op://...`）だけを書いた設定は載せてよい。
- `bin/` は worktree ごと、Docker の image と cache は全 worktree で共有になる。

### 14.3 op のモック（`internal/testutil/opmock`）

本物の `op` の代わりに PATH の先頭に置く小さな実行ファイル。hub は本番と同じ `op` provider のコードを通る。`dev` コンテナ（Linux）と Mac の両方で、Go なしで動く形にする（§14.1 の制約）。テストハーネスが PATH を設定する。

実体は bash のスクリプト `internal/testutil/opmock/testdata/bin/op`（macOS 標準の bash 3.2 で動く）で、Go の helper（`internal/testutil/opmock`）が fixture、呼び出しの記録、環境変数を用意する。使い方、想定した出力形式、設計判断は [docs/test-doubles.md](docs/test-doubles.md) の §1。

- 対応するサブコマンド（hub が実際に使うものだけ）: `op read [-n|--no-newline] <ref>` と `op --version`（版の番号だけを出す）。`op inject` と `op run --env-file` は未対応で、M1 で hub がどちらを使うかを決めてから足す（§5.3）。
- モックの使い方の誤り（未対応のサブコマンド、`OP_MOCK_*` の値の誤りなど）は、終了コード 64 と、`op mock:` で始まる stderr のメッセージで知らせる。`op` の失敗の再現（終了コード 1）と取り違えないようにするため。
- 値の解決: `op://VAULT/ITEM/FIELD` を、fixture ファイル（`OP_MOCK_FIXTURES=path/to/fixtures.env`。`op://...=value` 形式）か、環境変数（例: `OP_MOCK_VALUE__VAULT__ITEM__FIELD`）から引く。fixture に入れるのは、テスト用の偽の値だけ。E2E 用 PAT などの本物の secret は入れない（D19）。
- 失敗の再現（環境変数で切り替え。`op read` にだけ効く）:
  - `OP_MOCK_DELAY=<秒>`: 承認待ちの遅延
  - `OP_MOCK_FAIL=denied|timeout|not_found|locked`: 本物の `op` に近いメッセージと終了コードで失敗する
- 呼び出しの記録:
  - `OP_MOCK_CALL_LOG=<path>`: 呼び出しごとに1行（`op` と引数をタブで区切ったもの。値は書かない）を追記する。遅延の前に書く。行数が呼び出し回数になる。「2セッション目では `op` が呼ばれない」ことの検証に使う
- 本物の `op` の出力形式や終了コードは、想定した形式をテストに明記しておき、M4 で本物と照合する（本物の `op` を呼ぶので、ユーザーの確認を得てから行う）。
- モックでは「TTY のない常駐プロセスから呼んだときに承認ダイアログが本当に出るか」は確認できない。これは M4 に残す。

### 14.4 E2E の対象リポジトリとテスト用 PAT

- E2E の対象はテスト専用リポジトリ **`kiyohara/mcp-repo-relay-e2e`**（private。2026-11-27 作成）。本体とはコードを共有しない独立したリポジトリで、fork ではない（D11）。
- PAT は fine-grained で、Repository access をこのリポジトリだけに絞る。権限は本番で推奨する組み合わせと同じにする。ローカルの E2E は PAT をそのまま GitHub に送るので、E2E が通ることが、推奨権限で足りることの確認になる（cloud では proxy が token を差し替えるため、これが成り立たなかった。§11-8）。
  - Metadata: Read（必須）、Issues: Read and write、Pull requests: Read and write、Actions: Read、Commit statuses: Read
  - **Checks は付与できない。** fine-grained PAT の権限一覧に Checks がない（API ドキュメントには記載があるが、実際には GitHub App でしか選べない）。workflow の run、job、log は Actions: Read で読めるが、check run 系の API（PR の check 一覧や annotations）は 403 になる可能性がある。どの tool やメソッドが動くかを M4 で確認し、本番の推奨権限と README に反映する。slapex や bizdate の README にある「Checks: read」の記述も同じ理由で不正確。
  - Contents は No access から始める。tool が 403 になったら Read を足し、本番の推奨権限にも反映する。
  - Contents: write、Actions: write、Administration、Secrets、Workflows などは付与しない。
  - 有効期限は 30〜90 日程度にし、期限が来たら再発行する。
- **PAT は 1Password だけに置き、`op://` の secret reference で参照する。E2E は本物の `op` で読む（D19）。** raw の値を、環境変数、ファイル、コマンドライン引数に置かない。op のモックの fixture にも渡さない。ハーネスが本物の `op` をどう呼ぶかの細部は M4 で決める（§11-9）。実リポジトリの PAT は使わない。
- E2E は、環境変数で明示的に有効にしたときだけ動く。有効にしていなければ skip する（CI と通常の `go test` が赤くならないように）。本物の `op` を呼ぶと承認ダイアログが出るので、ユーザーが在席しているときに、確認を得てから実行する。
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
  - 中継は JSON-RPC の中身を解釈せず、バイト列またはメッセージ単位で素通しする（v1。`server/discover` の扱いは D14）。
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
