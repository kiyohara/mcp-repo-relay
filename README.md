# mcp-repo-relay

**リポジトリ単位で MCP server を常駐・共有し、secret を 1Password から一度だけ解決して注入する中継ツール。**

同じリポジトリを対象にした複数の agent セッション（Claude Code / Codex / Cursor）は、起動済みの MCP server を共有する。リポジトリが違えば別の MCP server が起動する。

> **Status: 構想・設計段階（実装前）**
> この README は、実装を担当するセッションへの仕様書・申し送りも兼ねている。実装中に判断が変わった場合は、この README と「設計判断の記録」節を更新すること。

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
- 接続中のクライアント数を数え、idle timeout 後に upstream ごと終了する。
- 構造化ログを state dir に書く。

**upstream**

- v1 は HTTP（Streamable HTTP）で話せる MCP server に限る。
- github-mcp-server は HTTP server モードを持ち、token を request ごとに `Authorization` ヘッダで受け取れる（要検証。§11）。その場合 upstream 自身は secret を持たず、hub が注入する。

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

- MCP の Streamable HTTP では、クライアントごとに `Mcp-Session-Id` が払い出される。relay 1つが MCP クライアント1つに当たる。
- hub は `Mcp-Session-Id` を素通しする。セッションを混ぜたり付け替えたりはしない。
- 1つの upstream に複数のセッションが同時につながる。upstream が HTTP モードで複数クライアントに対応していることが前提（github-mcp-server はこの用途を想定している）。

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
- GUI 経由で起動された host は PATH が狭いことがある。relay と hub は `/opt/homebrew/bin` と `/usr/local/bin` を PATH に補う（asahimaru の改善を取り込む）。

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
image  = "ghcr.io/github/github-mcp-server"   # tag / digest 固定を推奨
args   = ["http"]                              # HTTP モードの起動引数（要検証）
port   = 8082                                  # コンテナ内の listen port。host 側は 127.0.0.1 のランダム port に bind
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
idle_timeout = "30m"       # 接続 0 の状態がこの時間続いたら停止
```

- allowlist の方針（`merge_pull_request`、push 系、`create_release`、`actions_run_trigger`、repository / secrets 設定を除外）は、slapex の `github-op-integrated` README の「tool allowlist の方針」をそのまま引き継ぐ。プリセットの example に注記として残す。
- `${secrets.X}` の展開は、hub 内で文字列置換するだけにとどめる。テンプレート言語は入れない。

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

- hub は接続中のクライアント数（またはアクティブな `Mcp-Session-Id` 数と最終アクセス時刻）を追跡する。`idle_timeout` を超えたら upstream を止めてから自分も終了する。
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
    稼働中の hub を一覧表示（key / repo / server 名 / 起動時刻 / 接続数 / upstream）。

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

## 11. 未決事項・要調査

実装の初期（M0）で解消すること。

1. **github-mcp-server の HTTP モードの実際** — **調査済み（2026-11-27、v2.3.0）。** 詳細: [docs/investigation/m0-github-mcp-server.md](docs/investigation/m0-github-mcp-server.md)
   - 起動: `github-mcp-server http --listen-host 127.0.0.1 --port <port>`（既定の port は 8082。`--listen-host` を省くと全インターフェイスに bind する）。Docker image は引数に `http` を渡す（§5.2 の `args = ["http"]`、`port = 8082` のとおり）。
   - token: **request ごとの `Authorization: Bearer` ヘッダだけ**を使う。HTTP モードは `GITHUB_PERSONAL_ACCESS_TOKEN` を読まない。D6 はそのまま成立し、upstream は secret なしで起動できる。
   - tool の絞り込み: `X-MCP-Tools` / `X-MCP-Readonly` は request ごとに効く。§5.2 の 16 tool を `X-MCP-Tools` で渡すと、ちょうどその 16 tool になる。起動時の env / フラグ（`GITHUB_TOOLS`、`GITHUB_READ_ONLY` など）は上限として働き、ヘッダと混ぜると tool が黙って減る（例: `GITHUB_READ_ONLY=1` だと `actions_*` が消える）。**upstream は絞り込みなしで起動し、絞り込みはヘッダ注入だけで行う。** 存在しない tool 名を `X-MCP-Tools` に入れると、全リクエストが 400 になる。
   - セッション: **stateless**。`Mcp-Session-Id` は発行されず、送っても無視される。30 並列で、ヘッダの違うクライアントが混ざらないことを確認した。`GET /mcp` は 405 で、サーバーからの通知用の SSE はない。
   - health check: 専用の endpoint はない。認証なしで 200 を返す `GET /.well-known/oauth-protected-resource` を ready 判定に使う。handler は `/` に mount されていて、`/mcp` 以外のパスも MCP として受ける。
   - 固定するバージョン: **v2.3.0**（Docker は `ghcr.io/github/github-mcp-server@sha256:f8ee4dedc7d5c8cb32854ab91cc92a31c55a8a5510708cf8742e9f9427588ca6`）。`go install` の module path には `/v2` が要る。§14.2 の `go install .../cmd/github-mcp-server@latest` は v1.14.0 を入れてしまう。
2. **MCP host ごとの起動時の cwd**
   - Claude Code / Codex / Cursor（IDE と cursor-agent）がプロジェクト単位の stdio server を起動するとき、cwd が repo root（または worktree root）になるか。ならない host があれば、環境変数や `--root` での回避策を README に書く。
3. **MCP の Go SDK を使う範囲** — **判断材料を整理済み。** 詳細: [docs/investigation/m0-github-mcp-server.md §4](docs/investigation/m0-github-mcp-server.md#4-relay-の中継を-mcp-go-sdk-でやるか自前でやるか11-3)
   - 推奨は自前（`net/http` と行単位の読み書き）。SDK の transport を直接使っても、エラー処理が relay の要求と合わず、下記のヘッダも作ってくれない。SDK はテスト用の偽 upstream で使う。
   - **未決（ユーザーの判断が必要）:** プロトコル 2026-07-28 では、HTTP 側に `Mcp-Method` / `Mcp-Name` / `Mcp-Param-owner` / `Mcp-Param-repo` ヘッダが必須で、本文と一致しないと upstream が 400 を返す。stdio の host はヘッダを送らないので、relay か hub が JSON-RPC の本文を読んで作る必要があり、「中継は中身を解釈しない」方針と両立しない。v1 を 2025-11-25 までに限るか、ヘッダを作るかを決める。各 host が stdio でどのバージョンを使うかは M4b で確認する。
4. **`op` を非対話の detach プロセスから起動したときの挙動**
   - TTY がない hub から `op read` を呼んだとき、1Password デスクトップアプリ連携の承認ダイアログが正しく出るか。これはローカルの Mac でしか確認できない（M4）。
   - 承認待ちの遅延、拒否、timeout、存在しない参照に対する hub のエラー処理は、op のモックで cloud 上で自動テストする（§14.3）。メッセージの読み分けは bizdate README のトラブルシュート表を参照。
5. **idle の判定基準**
   - Streamable HTTP はリクエストごとの接続なので、「接続数」ではなく「最終アクティビティ時刻 + 生きている SSE ストリーム数」で判定する必要がありそう。
6. **socket パスの長さと配置**（§6.1）。
7. **ライセンス**（MIT 想定）。
8. **Claude Code の cloud 環境の制約**（公式ドキュメント「Configure cloud environments」で確認、2026-11-27）
   - Docker（`docker` / `dockerd` / `docker compose`）は導入済み。既定の Trusted 許可リストに `ghcr.io` も含まれる。ただし image の実体は `pkg-containers.githubusercontent.com` から取得されるはずで、これは既定のリストにない（要確認）。
   - 環境のキャッシュはファイルシステムのスナップショットなので、`dockerd` などの常駐プロセスは残らない。セッションごとに起動し直す必要がある。
   - **GitHub への通信はすべて GitHub proxy を通る。** proxy は次の制約を課す。
     - **リポジトリの範囲:** セッションに添付したリポジトリ以外への API リクエストは 403 になる。E2E のセッションには `mcp-repo-relay-e2e` も添付する必要がある。
     - **GraphQL 不可:** GraphQL endpoint へのリクエストは、どの認証情報でも 403 になる。github-mcp-server の tool の一部は GraphQL を使うので、それらは cloud 上の E2E で検証できない。**洗い出し済み（2026-11-27）。** tool とメソッドごとの表: [docs/investigation/m0-github-mcp-server.md §5](docs/investigation/m0-github-mcp-server.md#5-allowlist-の各-tool-が使う-apireadme-11-8)
       - REST だけで完結（8）: `list_pull_requests`、`search_pull_requests`、`create_pull_request`、`add_issue_comment`、`add_reply_to_pull_request_comment`、`actions_list`、`actions_get`、`get_job_logs`
       - 一部が GraphQL（5）: `issue_read`（`get_parent`、`get_labels`）、`issue_write`（**`state` の更新 = close / reopen**、親 issue 付きの作成）、`search_issues`（結果が 1 件以上あると失敗）、`pull_request_read`（`get_review_comments`）、`update_pull_request`（`draft` の切り替え）
       - 全部が GraphQL（3）: `list_issues`、`pull_request_review_write`、`add_comment_to_pending_review`
       - M4a への影響: issue の close は `issue_write` ではできないので、テストハーネスから REST で行う。review 系、`list_issues`、draft の切り替えは M4b に回す。
     - **redirect を proxy がたどる:** log 系の API（`.../actions/jobs/{id}/logs` など）は本来 302 を返すが、proxy 経由では 200 と本文が返る。github-mcp-server は 302 を期待するので、`get_job_logs`（`job_id` 指定）と `actions_get` の `get_workflow_run_logs_url` は cloud では失敗する。M4b に回す。
     - **token は proxy が差し替える（2026-11-27 の実測。以前の「自分で設定した token はそのまま通る」という記述は誤り）:** E2E 用 PAT、でたらめな token、token なしのどれで `api.github.com` を叩いても、同じ認証情報（admin 相当）で通る。**cloud の E2E では PAT の権限を検証できない**ので、§14.4 の「E2E が通ることが、推奨権限で足りることの確認になる」は cloud では成り立たない。権限の確認（Checks、Contents）は M4b に回す必要がある。詳細: [docs/investigation/m0-github-mcp-server.md §6](docs/investigation/m0-github-mcp-server.md#6-cloud-の-github-proxy-は-token-を差し替える)
   - Docker の bridge network のコンテナからは cloud の外向き proxy（host の `127.0.0.1`）に届かない。`docker` 方式の E2E では `--network host` と、`HTTPS_PROXY`、CA bundle の受け渡しが要る（調査結果の §2.2）。
   - network secret（セッションから見えない形で proxy が認証情報を付与する機能）は GitHub 宛てには使えない。そのため E2E 用 PAT は環境変数で渡す（環境の利用者からは読める。個人用の環境で、権限をテスト用リポジトリに絞った PAT なので許容する）。
   - 複数のリポジトリを添付したセッションでは、リポジトリの `.claude/settings.json` の hook（SessionStart など）が読み込まれない。セッションごとの準備はスクリプトにして、セッションの冒頭で明示的に実行する。

## 12. 実装計画

各マイルストーンは PR 単位で進める。完了条件を満たしたら次へ進む。

### M0: 調査と雛形

- §11 の 1〜4 を調査し、結果をこの README に反映する。
- `go mod init github.com/kiyohara/mcp-repo-relay`、`cmd/mcp-repo-relay`、`internal/...` の骨組み。
- CI（`go test`、`go vet`、`golangci-lint`）。
- cloud 開発環境の整備（§14.2）: `dockerd` の起動、github-mcp-server のバイナリの用意（`go install` と Docker image の両方）、op のモックの配置。
- op のモック（`testdata/bin/op`。§14.3）と、テスト用の偽 upstream の雛形。
- **完了条件:** 調査結果が README に反映されている。`go build` が通り、CI が緑。cloud 環境で github-mcp-server を HTTP モードで起動できる（少なくとも `exec` 方式で）。

### M1: hub 単体（upstream の起動、中継、ヘッダ注入）

- config の読み込み（TOML）と検証。
- secret provider（`op` と `env`）。`op` provider は op のモックで、正常系に加えて遅延、拒否、timeout、存在しない参照をテストする。
- upstream の起動と監視（`exec`、次に `docker`）、health check、停止。
- unix socket で受ける reverse proxy とヘッダ注入。SSE をそのまま流す（バッファしない）。
- **完了条件:** テスト用の偽 upstream（Go で書いた最小の Streamable HTTP MCP server）に対し、`initialize` → `tools/list` → `tools/call` が hub 経由で通り、注入したヘッダが upstream に届く。これを自動テストにする。

### M2: relay（stdio ⇔ hub、起動と再利用）

- repo root と key の計算、state dir、flock、hub の spawn と ready 待ち、stale の掃除。
- stdio ⇔ Streamable HTTP の中継（`Mcp-Session-Id` の保持、SSE の応答と通知の stdout への書き出し）。
- **完了条件:** relay を並列に N 個起動しても hub は1つだけ立ち、すべてのセッションで tool 呼び出しが成功する。別の repo root では別の hub が立つ。config を変えると別の key になる。これらを自動テストにする。

### M3: ライフサイクルと運用コマンド

- idle timeout、シグナル処理、upstream の確実な停止。
- `ps` / `stop` / `logs` / `doctor`。
- PATH の補完（`/opt/homebrew/bin`、`/usr/local/bin`）。
- **完了条件:** idle 後に hub と upstream が消える。hub を kill -9 しても次の relay が復旧する。

### M4: GitHub プリセットと e2e

**M4a（cloud）: 本物の github-mcp-server と GitHub API での e2e**

- `init github` と `github.toml.example`（slapex の allowlist、除外方針、PAT 権限の注記を移植）。
- cloud 環境で、本物の github-mcp-server（`exec` 方式と `docker` 方式の両方）に対し、op のモックが返すテスト用 PAT（§14.4）で e2e を回す。
  - 対象はテスト専用リポジトリ `kiyohara/mcp-repo-relay-e2e`。issue の作成とコメント、PR の read、CI の read を一通り行う。
  - allowlist 外の tool（例: `merge_pull_request`）が見えないことを確認する。
- **完了条件:** relay を並列に起動した複数セッションから、1つの hub 経由で上記の操作が成功する。e2e は環境変数でオンオフでき、PAT がない CI では skip される。

**M4b（ローカルの Mac）: cloud で確認できない部分だけ**

- 本物の 1Password: TTY のない hub からの承認ダイアログ、承認後の動作、2セッション目で承認が出ないこと。
- MCP host ごとの起動時の cwd（Claude Code / Codex / Cursor の IDE と cursor-agent）。
- GUI 経由で起動した host での PATH の補完。
- **完了条件:** slapex で既存の `github-op-integrated` を置き換え、各 host から PR や issue の操作と CI の read ができる。同じリポジトリの2セッション目で 1Password の承認が出ない。手順は `docs/manual-test.md` に残す。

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

- **言語とツールチェーン:** Go（slapex に合わせて `go 1.26.x`、`GOTOOLCHAIN=auto`）。`CGO_ENABLED=0`。
- **依存:** 最小限にする。TOML parser（例: `github.com/BurntSushi/toml` か `github.com/pelletier/go-toml/v2`）。CLI は標準の `flag` か軽量なライブラリ。MCP の Go SDK はテスト用の偽 upstream で使う。
- **配布:** GoReleaser + GitHub Releases + `kiyohara/homebrew-tap`（slapex の release 基盤を流用）。

### 14.1 テストの層

| 層 | 内容 | 実行場所 | 必要なもの |
|---|---|---|---|
| 単体 | config、key の計算、ヘッダ展開、lock、op provider（モック） | cloud / CI | Go のみ |
| 結合 | 偽 upstream + hub + relay を並列に起動 | cloud / CI | Go + op のモック |
| e2e（upstream） | 本物の github-mcp-server（`exec` / `docker`）+ op のモック + テスト用 PAT | cloud（CI は任意） | github-mcp-server、Docker（任意）、テスト用 PAT |
| 実機 | 本物の 1Password、MCP host ごとの挙動 | ローカルの Mac | 1Password、Docker、各 MCP host |

### 14.2 cloud 開発環境の作り方（Claude Code の cloud 環境）

環境の設定（claude.ai/code で作成）:

| 項目 | 値 |
|---|---|
| 名前 | `mcp-repo-relay` |
| Network access | **Custom**。Allowed domains に `pkg-containers.githubusercontent.com` を追加し、「Also include default list of common package managers」にチェック（既定の Trusted のリストも残す） |
| Environment variables | `MCP_RELAY_E2E_GITHUB_TOKEN=<E2E 用 PAT>`（§14.4） |
| Setup script | 下記（github-mcp-server のバイナリと Docker image を用意してキャッシュに載せる） |

```bash
#!/bin/bash
set -uo pipefail
# exec 方式の E2E 用: github-mcp-server のバイナリ
GOBIN=/usr/local/bin go install github.com/github/github-mcp-server/cmd/github-mcp-server@latest &
# docker 方式の E2E 用: image を pull してキャッシュに載せる（失敗しても環境作成は止めない）
(
  dockerd >/tmp/dockerd-setup.log 2>&1 &
  for _ in $(seq 1 30); do docker info >/dev/null 2>&1 && break; sleep 1; done
  docker pull ghcr.io/github/github-mcp-server:latest || echo "docker pull failed" >&2
) &
wait
```

- github-mcp-server のバージョンは M0 で固定する（`@latest` と `:latest` は仮）。
- セッションには `kiyohara/mcp-repo-relay` と `kiyohara/mcp-repo-relay-e2e` の両方を添付する（GitHub proxy のリポジトリ範囲の制約。§11-8）。
- セッションごとの準備（`dockerd` の起動など）は `scripts/cloud-session-setup.sh` のようなスクリプトにして、セッションの冒頭で実行する。複数リポジトリのセッションでは SessionStart hook が使えないため。
- op のモック: `testdata/bin/op` を PATH の先頭に置く（テストハーネスが自動で設定する。手動確認では `export PATH=$PWD/testdata/bin:$PATH`）。

### 14.3 op のモック（`testdata/bin/op`）

本物の `op` の代わりに PATH の先頭に置く小さな実行ファイル（シェルスクリプトか、テスト用の Go バイナリ）。hub は本番と同じ `op` provider のコードを通る。

- 対応するサブコマンド（hub が実際に使うものだけ）: `op read <ref>`、必要なら `op inject`、`op run --env-file`。
- 値の解決: `op://VAULT/ITEM/FIELD` を、fixture ファイル（`OP_MOCK_FIXTURES=path/to/fixtures.env`。`op://...=value` 形式）か、環境変数（例: `OP_MOCK_VALUE__VAULT__ITEM__FIELD`）から引く。
- 失敗の再現（環境変数で切り替え）:
  - `OP_MOCK_DELAY=<秒>`: 承認待ちの遅延
  - `OP_MOCK_FAIL=denied|timeout|not_found|locked`: 本物の `op` に近いメッセージと終了コードで失敗する
  - `OP_MOCK_CALL_LOG=<path>`: 呼び出し回数を記録する。「2セッション目では `op` が呼ばれない」ことの検証に使う
- 本物の `op` の出力形式や終了コードは、実装時にローカルで確認して合わせる（差があれば M4b で調整する）。
- モックでは「TTY のない常駐プロセスから呼んだときに承認ダイアログが本当に出るか」は確認できない。これは M4b に残す。

### 14.4 E2E の対象リポジトリとテスト用 PAT

- E2E の対象はテスト専用リポジトリ **`kiyohara/mcp-repo-relay-e2e`**（private。2026-11-27 作成）。本体とはコードを共有しない独立したリポジトリで、fork ではない（D11）。
- PAT は fine-grained で、Repository access をこのリポジトリだけに絞る。権限は本番で推奨する組み合わせと同じにする（E2E が通ることが、推奨権限で足りることの確認になる）。
  - Metadata: Read（必須）、Issues: Read and write、Pull requests: Read and write、Actions: Read、Commit statuses: Read
  - **Checks は付与できない。** fine-grained PAT の権限一覧に Checks がない（API ドキュメントには記載があるが、実際には GitHub App でしか選べない）。workflow の run、job、log は Actions: Read で読めるが、check run 系の API（PR の check 一覧や annotations）は 403 になる可能性がある。どの tool やメソッドが動くかを M4a で確認し、本番の推奨権限と README に反映する。slapex や bizdate の README にある「Checks: read」の記述も同じ理由で不正確。
  - Contents は No access から始める。tool が 403 になったら Read を足し、本番の推奨権限にも反映する。
  - Contents: write、Actions: write、Administration、Secrets、Workflows などは付与しない。
  - 有効期限は 30〜90 日程度にし、期限が来たら再発行する。
- PAT は cloud 環境の秘密情報 `MCP_RELAY_E2E_GITHUB_TOKEN` として登録し、op のモックの fixture（`op://e2e/github/token` など）から参照させる。実リポジトリの PAT は使わない。
- PAT が未設定なら、e2e テストは skip する（CI が赤くならないように）。
- PAT の値を log、テスト出力、コミットに出さない。テストの失敗メッセージでもマスクする。

テスト専用リポジトリに事前に用意してあるもの（PAT に Contents: write がないため、E2E の中では作れない）:

- `main`: README と `.github/workflows/e2e-ci.yml`（push / pull_request / workflow_dispatch で echo するだけ。Actions / Checks の read 系 tool が読む run を作る）
- `e2e-fixture` branch: `main` との差分として `fixture.txt` を1行だけ持つ。PR 作成テストに使う
- `e2e` ラベル

E2E の運用ルール:

- E2E が作る issue / PR には必ず `e2e` ラベルを付け、テストの最後に close する（issue は admin 権限がないと削除できないため、削除はしない）。
- PR は `e2e-fixture` → `main` で作り、**merge せずに close する**。fixture branch を使い回すため。
- `main` と `e2e-fixture` の内容を E2E から変更しない。

## 15. 実装担当セッションへの申し送り

- **最初にやること:**
  1. §14.2 の手順で cloud 開発環境を整える（`dockerd`、github-mcp-server のバイナリ、op のモック）。
  2. §11 の調査。特に github-mcp-server の HTTP モードで token をどう受け渡すかが D6 に影響する。実物を cloud 上で起動して確かめ、結果を README に追記してから実装に入る。
- **ローカルでしか確認できないこと**（M4b）は、手順書にしてユーザーに依頼する。cloud 上で無理に再現しようとしない。
- **守ること:**
  - secret を log、引数、ファイルに出さない（§7）。
  - relay の stdout は MCP の JSON-RPC 専用。診断メッセージはすべて stderr へ出す。
  - 中継は JSON-RPC の中身を解釈せず、バイト列またはメッセージ単位で素通しする（v1）。
  - fail-loud。暗黙の別手段への切り替えはしない。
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
