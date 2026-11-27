# MCP host の挙動を確かめる（mcp-host-probe）

各 MCP host（Claude Code、Codex、Cursor の IDE と cursor-agent）が、プロジェクト単位の stdio の MCP server をどう起動し、最初に何を送るかを、記録して確かめるための道具と手順。M2（relay）の設計の前に行う（README §10 の D14、§12 の M2）。

**この文書の手順は、まだ実行していない。** 道具（`mcp-host-probe`）は、自動テストと、手で作った入力で確かめてある（§7）。host を起動する手順（§4）は、ユーザーの確認を得てから、ユーザーが在席しているときに行う。host の起動は、ユーザーのアカウントでの sign-in、MCP server の承認、host 自身による user 全体の設定や状態の書き換えを伴うことがある。

| 確かめること | 出どころ | この道具で見る場所 |
|---|---|---|
| 最初に送るメッセージ（`initialize` か `server/discover` か）、名乗るプロトコルバージョン、`server/discover` に「未対応」の error を返したときの反応 | README §10 の D14、§11-3 | §5 の `first message`、`server/discover`、`initialize` の行 |
| 起動時の cwd が repo root（または worktree root）になるか | README §11-2、§12 の M4 | `cwd`、`repo root from cwd` の行 |
| GUI 経由で起動した host が渡す PATH で、`op`、`docker`、`git` が見つかるか。README §5.1 のフォルダを補えば見つかるか | README §5.1、§10 の D20、§12 の M4 | `PATH`、`lookup ...` の行 |

§11-2（cwd）と M4 の PATH の確認は、同じ道具と同じ手順でできる。D14 のために host を起動したときに、cwd と PATH の行も一緒に記録に残る。M4 では、GUI からの起動（§4.5）を足すだけでよい。

## 1. 道具

`mcp-host-probe` は、記録用の stdio MCP server。host から普通の MCP server として起動され、受け取ったメッセージと、起動されたときの状況を、指定したファイル（JSON Lines）に追記する。

| もの | 場所 |
|---|---|
| ソースとテスト | `tools/mcp-host-probe/`（Go の `main` package。標準ライブラリだけ） |
| macOS 向けのビルド | `tools/mcp-host-probe/build-darwin.sh`（`bin/mcp-host-probe` に出力。`bin/` は gitignore 済み） |
| この手順書 | `docs/host-protocol-probe.md` |

```sh
tools/mcp-host-probe/build-darwin.sh        # dev コンテナでクロスビルドする。ホストに Go は要らない
bin/mcp-host-probe help
```

### 1.1 サブコマンドとフラグ

```
mcp-host-probe serve --log <絶対パス> [フラグ]     stdio の MCP server として動き、記録を追記する
mcp-host-probe summary <ログ>                      記録を、プロセスごとの要約にして stdout に出す
```

| `serve` のフラグ | 内容 |
|---|---|
| `--log <絶対パス>`（必須） | 記録先。相対パスは受け付けない（cwd が確かめる対象なので、どこに書かれるか事前に分からない）。フォルダは先に作っておく。ファイルは追記で、権限は 0600 |
| `--label <文字列>` | すべての記録に写す目印。host や変種を見分けるために付ける |
| `--discover-error-code <整数>` | `server/discover` に返す JSON-RPC error の code（既定 `-32601`） |
| `--discover-error-message <文字列>` | その error の message（既定 `Method not found`） |
| `--discover-error-data <JSON>` | その error の `data`（省略可） |
| `--initialize-version <版>` | `initialize` に、常にこの版で答える（既定は下の表） |
| `--record-env <名前>` | この環境変数の値も記録する（繰り返し可）。名前が credential らしいもの（`TOKEN`、`SECRET`、`KEY`、`PASSWORD`、`AUTH` などを含む）は拒否する |

### 1.2 応答のしかた

relay が D14 の当面の形（v1 は 2025-11-25 まで）で host に見せる応答に合わせてある。

| 受け取ったもの | 応答 |
|---|---|
| `initialize` | 成功。`protocolVersion` は、要求が `2024-11-05`、`2025-03-26`、`2025-06-18`、`2025-11-25` ならそのまま、それ以外（`2026-07-28` など）なら `2025-11-25`（github-mcp-server v2.3.0 と同じ。調査メモ §3.5）。capabilities は `tools` だけ |
| `server/discover` | JSON-RPC error（既定は `-32601 Method not found`。フラグで変えられる）。**成功の応答は作れない**（§8） |
| `ping` | `{}` |
| `tools/list` | tool を1つ（`probe_ping`。引数なし） |
| `tools/call`（`probe_ping`） | 決まった文言の text を返す。ほかの名前は `-32602` |
| そのほかのリクエスト | `-32601 Method not found` |
| 通知、host からの response | 何も返さない（記録だけ） |
| JSON でない行 / JSON-RPC のメッセージでない行、batch | `-32700` / `-32600`（`id` は `null`） |

stdout は JSON-RPC 専用。診断は stderr（起動時に `mcp-host-probe: recording to <ログ>` の1行）。stdin が閉じるか、SIGTERM、SIGINT、SIGHUP を受けると、理由を記録して終了コード 0 で終わる。ログに書けない、stdout に書けない場合は、stderr に理由を出して終了コード 1 で終わる。

### 1.3 記録するものと、しないもの

**記録に secret を入れない**ため、値を記録するものを絞ってある。

| 記録する | 記録しない |
|---|---|
| 起動時: 引数、実行ファイルのパス、親の pid、cwd、cwd から上にたどって最初に `.git` があるフォルダ、stdin / stdout / stderr の種類（pipe、tty など） | |
| 環境変数の**名前**（全部） | 環境変数の**値**（右の例外を除く全部） |
| 値を記録する環境変数: `PATH`、`PWD`、`HOME`、`TMPDIR`、`SHELL`、`LANG`、`TERM`、`TERM_PROGRAM`、`__CFBundleIdentifier`、`XDG_STATE_HOME`、`XDG_CONFIG_HOME`、`XDG_RUNTIME_DIR`、`CLAUDE_PROJECT_DIR`、`--record-env` で足したもの | |
| `mcp-repo-relay`、`git`、`op`、`docker` が PATH のどこで見つかるか。README §5.1 のフォルダ（`/opt/homebrew/bin`、`/usr/local/bin`）を末尾に補った場合はどうか | |
| メッセージごと: 種類、`id`、メソッド名、`params` と `params._meta` の**キーの名前**、バイト数 | `params` の本文、tool の引数の値、`_meta` のほかの値 |
| `initialize` の `protocolVersion`、`clientInfo`、`capabilities`。`_meta` の `io.modelcontextprotocol/protocolVersion`、`.../clientInfo`、`.../clientCapabilities` | |
| `tools/call` の tool 名と、引数のキーの名前 | |
| 返した応答: `id`、どのメソッドへの応答か、`initialize` で答えた版、error の code と message | |
| 終了の理由（`stdin_eof`、`signal: ...`）と、起動からの時間 | |

- **probe は何も実行しない。** `op`、`docker`、`git` は、PATH のフォルダにあるファイルの属性を見るだけで、起動しない。本物の `op` の承認ダイアログは出ない。
- ログには、ユーザー名を含むパス（cwd、`HOME`、PATH）が入る。**ログはコミットしない。** PR や issue に貼るときは、要約（§5）から必要な行だけを写す。

## 2. 準備

**確認用の使い捨てのプロジェクトを作る。** このリポジトリ、slapex、E2E リポジトリでは行わない（host の設定ファイルをコミット対象のフォルダに置かないため）。

```sh
PROBE="$HOME/projects/mcp-repo-relay/bin/mcp-host-probe"   # build-darwin.sh を実行した checkout の bin/
CHECK="$HOME/tmp/mcp-host-probe-check"                     # 使い捨てのプロジェクト（場所は任意）
LOGDIR="$HOME/tmp/mcp-host-probe-log"                      # ログの置き場。プロジェクトの外にする
mkdir -p "$CHECK/sub/dir" "$LOGDIR"
git -C "$CHECK" init
"$PROBE" help                                              # 動くことを確かめる
```

**設定ファイルには、probe とログの絶対パスを書く。** README §5.1 は「絶対パスを書かない」としているが、ここではわざと変えている。cwd と PATH が確かめる対象なので、どちらにも頼らずに probe を起動し、記録を書けるようにするため。設定の形（`command` と `args`）は §5.1 と同じ。

`server/discover` の error code の変種は、**server を複数登録して**一度の起動で試す。同じ probe を、フラグの違う別の server として並べる（ログは共有してよい。`--label` で見分ける）。

| server 名 | 追加のフラグ | 何を見るか |
|---|---|---|
| `probe` | なし（`-32601 Method not found`） | 第一候補。`server/discover` を知らない server が返す、ふつうの error |
| `probe-32022` | `--discover-error-code -32022 --discover-error-message "unsupported protocol version" --discover-error-data '{"supported":["2025-11-25"],"requested":"2026-07-28"}'` | 2026-07-28 の仕様が定める「その版は未対応」の error（MCP Go SDK v1.8.0 の `CodeUnsupportedProtocolVersion`）。対応する版の一覧を付ける |
| `probe-32603` | `--discover-error-code -32603 --discover-error-message "Internal error"` | 「未対応」以外の error でも `initialize` に戻るか |

**進め方は2段階にする。** まず `probe` だけを登録して起動する。要約の `first message` が `initialize` なら、その host は `server/discover` を使わないので、変種は要らない。`server/discover` なら、変種を足してもう一度起動する。

## 3. host ごとの設定例

`<PROBE>`、`<LOGDIR>` は、§2 の絶対パスに置き換える。どのファイルも `$CHECK` の下に置く。

**Claude Code: `$CHECK/.mcp.json`**

```json
{
  "mcpServers": {
    "probe": {
      "command": "<PROBE>",
      "args": ["serve", "--log", "<LOGDIR>/probe.jsonl", "--label", "claude-code"]
    },
    "probe-32022": {
      "command": "<PROBE>",
      "args": ["serve", "--log", "<LOGDIR>/probe.jsonl", "--label", "claude-code 32022",
               "--discover-error-code", "-32022",
               "--discover-error-message", "unsupported protocol version",
               "--discover-error-data", "{\"supported\":[\"2025-11-25\"],\"requested\":\"2026-07-28\"}"]
    },
    "probe-32603": {
      "command": "<PROBE>",
      "args": ["serve", "--log", "<LOGDIR>/probe.jsonl", "--label", "claude-code 32603",
               "--discover-error-code", "-32603", "--discover-error-message", "Internal error"]
    }
  }
}
```

**Codex: `$CHECK/.codex/config.toml`**

```toml
[mcp_servers.probe]
command = "<PROBE>"
args = ["serve", "--log", "<LOGDIR>/probe.jsonl", "--label", "codex"]

[mcp_servers.probe-32022]
command = "<PROBE>"
args = ["serve", "--log", "<LOGDIR>/probe.jsonl", "--label", "codex 32022",
        "--discover-error-code", "-32022",
        "--discover-error-message", "unsupported protocol version",
        "--discover-error-data", '{"supported":["2025-11-25"],"requested":"2026-07-28"}']

[mcp_servers.probe-32603]
command = "<PROBE>"
args = ["serve", "--log", "<LOGDIR>/probe.jsonl", "--label", "codex 32603",
        "--discover-error-code", "-32603", "--discover-error-message", "Internal error"]
```

**Cursor（IDE と cursor-agent で共通）: `$CHECK/.cursor/mcp.json`**

```json
{
  "mcpServers": {
    "probe": {
      "type": "stdio",
      "command": "<PROBE>",
      "args": ["serve", "--log", "<LOGDIR>/probe.jsonl", "--label", "cursor"]
    },
    "probe-notype": {
      "command": "<PROBE>",
      "args": ["serve", "--log", "<LOGDIR>/probe.jsonl", "--label", "cursor notype"]
    }
  }
}
```

- Cursor のドキュメントは、stdio の server に `type: "stdio"` を必須としている。`probe` は `type` を付け、`probe-notype` は README §5.1 と同じ形（`type` なし）にしてある。`probe-notype` の記録も増えれば、§5.1 の形のままで動く。`probe` だけが増えるなら、README §5.1 の Cursor の例に `type` を足す必要がある。2つを分けておかないと、「`type` がなくて読み込まれなかった」のか「起動されたが何も送られなかった」のかを区別できない。
- 変種は、Claude Code の例と同じフラグで足す（`type` を付け、label を `cursor 32022` などにする）。
- IDE と cursor-agent は同じファイルを読むので、label では見分けられない。片方ずつ実行し、要約の `client` の行と時刻で見分ける（確実にするなら、片方を終えた時点でログを別名に移す）。

## 4. host ごとの手順と、起動に伴うこと

**ここから先は、ユーザーの確認を得てから行う。** 下の表の「出典」は、2026-11-27 に公式ドキュメントを取得して要約させたもの（原文を一字ずつ確かめてはいない）。「推測」は、ドキュメントに書かれていないことを補ったもので、実行して確かめる。host のバイナリは、この文書を書くときには一度も起動していない（`--help` も実行していない）。

どの host でも、probe が起動されたかどうかは、ログが増えたかで分かる（`bin/mcp-host-probe summary <LOGDIR>/probe.jsonl`）。**ログが増えないときは、host が probe を起動していない**（承認や trust がまだ、server が無効、設定ファイルが読まれていない、`command` のパスの誤り）か、起動に失敗している（`--log` のフォルダがない、など）。host 側の MCP のログ（各節の「ログ」）で、probe が stderr に出す `mcp-host-probe: recording to ...` の行か、エラーの行を探す。**MCP の接続と `tools/list` まではモデルを呼ばずに進むはず**（推測）で、D14、cwd、PATH の確認はそこまでで足りる。`tools/call` を見たい場合だけ、host に「`probe_ping` という tool を呼んで」と頼む（モデルを呼ぶ。任意）。

### 4.1 Claude Code（CLI）

| 項目 | 内容 | 根拠 |
|---|---|---|
| 設定を置く場所 | `$CHECK/.mcp.json` | 出典: <https://code.claude.com/docs/en/mcp> |
| 承認 | 対話セッションでは、プロジェクトの `.mcp.json` の server を初めて使うときに、承認を求められる。選択は `claude mcp reset-project-choices` で戻せる。選択の保存場所はドキュメントに書かれていない（推測: user 側の状態に保存される。つまり host が user 全体の状態を書き換える） | 出典: 同上、<https://code.claude.com/docs/en/debug-your-config> |
| 承認を事前に与える方法 | `$CHECK/.claude/settings.local.json` の `enabledMcpjsonServers`（または `enableAllProjectMcpServers`）。フォルダが trust 済みのときだけ効く。新しいフォルダでは、フォルダを trust するかの確認も出る（文言は未確認） | 出典: 同上 |
| 起動のしかた | `cd "$CHECK"` して `claude` を起動し、承認する。`/mcp` で接続の状態を見て、終了する。プロンプトは送らない | server がセッションの開始時に起動されるかは、ドキュメントに明記なし（推測: 開始時に接続する） |
| モデルを呼ぶか | プロンプトを送らなければ、会話としては呼ばない（推測。起動時に裏で呼ぶものがあるかは未確認）。`claude -p "<プロンプト>"` は、承認を求めずにプロジェクトの server を読み込むが、モデルを呼ぶ | `-p` の挙動は出典: mcp のページ |
| モデルを呼ばずに起動する候補 | `claude mcp list` は、server の状態（health）を表示する。接続して確かめていると読めるが、明記はない。承認前の server を起動するかも不明（推測の域） | 出典: mcp のページ（示唆のみ） |
| プロトコルバージョン | ドキュメントに「v2 runtime では revision 2026-07-28 を名乗る」とあり、環境変数 `MCP_PROTOCOL_NEGOTIATION`（`auto` / `legacy`）と `MCP_SDK_GENERATION`（`v1` / `v2`）がある。**`server/discover` を先に送る host である可能性が高い。** `legacy` にすると `initialize` から始まるかは、実行して確かめる | 出典: mcp のページ（要約）。実測はまだ |
| cwd と環境 | cwd は書かれていない。`command` と `args` の相対パスは、`.mcp.json` の場所ではなく、起動したフォルダを基準に解決される。stdio の server には `CLAUDE_PROJECT_DIR` が渡る（probe は値を記録する） | 出典: debug-your-config、mcp のページ |
| ログ | `/mcp`、`claude mcp get <name>`、`claude --debug=mcp`（`--debug-file <path>` で出力先を指定） | 出典: 同上 |

確かめたい変種: `claude` を `$CHECK` で起動、`$CHECK/sub/dir` で起動（`.mcp.json` が見つかるか、cwd はどこか）、`git worktree add` で作った worktree で起動。`MCP_PROTOCOL_NEGOTIATION=legacy claude` での起動（`server/discover` を送る場合だけ）。

### 4.2 Codex（CLI）

| 項目 | 内容 | 根拠 |
|---|---|---|
| 設定を置く場所 | `$CHECK/.codex/config.toml` | 出典: <https://developers.openai.com/codex/mcp>（転送先 <https://learn.chatgpt.com/docs/extend/mcp?surface=cli>） |
| 承認 | プロジェクトの `.codex/` の設定は、**trust したプロジェクトでだけ**読み込まれる。user 側の設定に `projects.<path>.trust_level`（`trusted` / `untrusted`）というキーがある。どうやって trust するか（初回の確認か）は書かれていない（推測: 初回の起動時に聞かれ、選ぶと user 全体の設定に書き込まれる。つまり host が `~/.codex` の設定を書き換える）。server 単位の承認は書かれていない。tool の呼び出しには承認の設定（`default_tools_approval_mode`）がある | 出典: 同上、config reference（要約） |
| 起動のしかた | `cd "$CHECK"` して `codex` を起動し、trust を求められたら許可する。`/mcp` で server を見て、終了する | 出典: `/mcp` は mcp のページ |
| いつ server を起動するか | 使える tool 一覧のキャッシュがなければ、thread の開始時に起動する | 出典: mcp のページ（要約） |
| モデルを呼ぶか | プロンプトを送らずに TUI を開くだけなら呼ばない（推測）。`codex mcp list` が server を起動するかは書かれていない | 記載なし |
| プロトコルバージョン | 書かれていない | 記載なし。実行して確かめる |
| cwd と環境 | `cwd` を省いたときの既定は書かれていない。server の項目に `cwd`、`env`、`env_vars`（親の環境から引き継ぐ変数の名前）がある。`env_vars` があるので、**既定では親の環境をすべては渡さない可能性がある**（推測）。probe の `env names` と `PATH` の行で分かる | 出典: 項目は config reference |
| ログ | `/mcp`。ログのフォルダは `log_dir`（既定は `$CODEX_HOME/log`）。server の stderr がどこに出るかは書かれていない | 出典: config reference（要約） |

`cwd` の項目があるので、cwd が repo root にならない場合の回避策の候補になる（README §11-2）。`startup_timeout_sec` の既定は 10 秒。relay が 1Password の承認を待つ時間（README §6.2 の例は 120 秒）より短いので、M2 で扱いを決める必要がある（§9）。

### 4.3 Cursor（IDE）

| 項目 | 内容 | 根拠 |
|---|---|---|
| 設定を置く場所 | `$CHECK/.cursor/mcp.json` | 出典: <https://cursor.com/docs/context/mcp> |
| 項目 | stdio の server は `command`、`args`、`env`、`envFile`。**ドキュメントは `type: "stdio"` を必須としている**（README §5.1 の例には `type` がない。なくても動くかを、この確認で一緒に見る）。`command`、`args`、`env` で `${workspaceFolder}`、`${env:NAME}`、`${userHome}` などが使える | 出典: 同上 |
| 承認 | 設定画面で server ごとに有効、無効を切り替える。無効の server は読み込まれない。追加した直後に有効になっているか、確認が出るかは書かれていない。tool の呼び出しは、既定で毎回承認を求める | 出典: 同上 |
| 起動のしかた | `$CHECK` を Cursor で開き、設定の MCP の一覧で `probe` を有効にする。ログは Output パネルの「MCP Logs」 | 出典: 同上。server のプロセスをいつ起動するかは記載なし（推測: ウィンドウを開いたとき、または有効にしたとき） |
| モデルを呼ぶか | server を有効にして tool 一覧が出るところまでは、呼ばない（推測） | 記載なし |
| プロトコルバージョン、cwd、PATH | 書かれていない。`command` は「PATH にあるか、フルパス」とだけある | 記載なし。実行して確かめる |

`${workspaceFolder}` が使えるので、cwd が repo root にならない場合は `"args": ["github", "--root", "${workspaceFolder}"]` が回避策の候補になる（README §11-2）。

### 4.4 cursor-agent（CLI）

| 項目 | 内容 | 根拠 |
|---|---|---|
| 設定を置く場所 | IDE と同じ `$CHECK/.cursor/mcp.json` | 出典: <https://cursor.com/docs/cli/mcp> |
| 承認 | 新しい server には確認が出る。`mcp enable <name>` は「ローカルの承認済みの一覧」に足す。`--approve-mcps` で確認を省ける。一覧の保存場所は書かれていない（推測: user 側の状態。つまり host が書き換える）。tool の許可は `<project>/.cursor/cli.json` か `~/.cursor/cli-config.json` の `Mcp(server:tool)` | 出典: 同上、<https://cursor.com/docs/cli/reference/permissions> |
| 起動のしかた | `cd "$CHECK"` して `cursor-agent mcp list`（状態の一覧）、`cursor-agent mcp list-tools probe`（tool の一覧）。README と `progress.md` は `cursor-agent` と書いているが、ドキュメントのコマンド名は `agent`。この Mac でどちらの名前で入っているかは、実行する人が確かめる | 出典: cli/mcp のページ |
| モデルを呼ぶか | `mcp list` と `mcp list-tools` は、server に接続するだけでモデルを呼ばないはず（推測。server を起動するかどうかも明記はない） | 記載なし |
| プロトコルバージョン、cwd、PATH | 書かれていない | 記載なし。実行して確かめる |

### 4.5 GUI からの起動（M4 の PATH の確認）

同じ設定のまま、host を GUI から起動して、`PATH` と `lookup` の行をターミナルからの起動と比べる。

- Cursor: Dock、Finder、Spotlight から起動して `$CHECK` を開く（ターミナルの `cursor .` ではなく）。
- Claude Code: デスクトップアプリや IDE の拡張から、`$CHECK` のセッションを開く（`.mcp.json` をターミナルの CLI と同じように読むかは、ドキュメントに明記がない）。

見るのは次の点。`lookup op` と `lookup docker` が `(none)` で、括弧の中（README §5.1 のフォルダを補った場合）にパスが出ていれば、「GUI 経由の PATH は狭いが、補えば見つかる」ことになる（D20 の前提の確認）。`lookup git` が `/usr/bin/git` になるか（§5.1 の注意）。`__CFBundleIdentifier` の値で、どのアプリから起動されたかが分かる（生のログの `start.env`）。

## 5. 記録の読み方

```sh
bin/mcp-host-probe summary "$LOGDIR/probe.jsonl"
```

probe のプロセス1つにつき、1つのかたまりが出る。host が probe を何回起動したかは、かたまりの数で分かる。

```
run 38624@2026-11-27T10:22:38.132243Z
  label:                 claude-code
  client:                manual-client 0.0.1
  first message:         server/discover (_meta protocolVersion 2026-07-28)
  server/discover:       answered with error -32601; next: initialize (protocolVersion 2025-11-25)
  initialize:            requested 2025-11-25, answered 2025-11-25
  messages:              server/discover, initialize, notifications/initialized, tools/list
  cwd:                   /Users/<user>/tmp/mcp-host-probe-check
  repo root from cwd:    /Users/<user>/tmp/mcp-host-probe-check
  PATH:                  /usr/bin:/bin
  lookup docker:         (none) (with the README §5.1 directories appended: /usr/local/bin/docker)
  lookup git:            /usr/bin/git
  lookup mcp-repo-relay: (none)
  lookup op:             (none) (with the README §5.1 directories appended: /opt/homebrew/bin/op)
  stdio:                 stdin pipe, stdout pipe, stderr pipe
  env values:            HOME, PATH, TMPDIR
  env names:             HOME, PATH, TMPDIR, ...
  exit:                  stdin_eof after 5123 ms
```

（上は、手で作った入力を macOS 向けのバイナリに流したときの出力をもとにした例で、host の実測ではない。パス、`lookup op`、`env`、`exit` の行は、説明のために書き換えてある。）

| 行 | 読み方 |
|---|---|
| `client` | host が名乗った名前と版（`initialize` の `clientInfo`、または `_meta` の `clientInfo`） |
| `first message` | 最初に届いたメッセージ。`initialize (protocolVersion X)` なら従来の方式、`server/discover (_meta protocolVersion X)` なら 2026-07-28 の方式。`(none ...)` は、起動しただけで何も送らなかった |
| `server/discover` | probe が返した error の code と、**その次に届いたメッセージ**。`next: initialize (...)` なら、host は `initialize` に戻った。`the reply was not recorded` は、応答を stdout に書いた直後に probe が止められて、応答の記録が残らなかった場合（応答そのものは送っている）。`next: nothing` なら、戻らなかった（`exit` の行で、stdin を閉じたのか、signal で止めたのかを見る。別のかたまりが続いていれば、host は probe を起動し直している） |
| `initialize` | host が要求した版と、probe が答えた版 |
| `messages` | 届いたメッセージの順番 |
| `cwd`、`repo root from cwd` | 起動時の cwd と、そこから上にたどって最初に `.git` があるフォルダ（`git rev-parse --show-toplevel` の近似。git は実行しない）。`$CHECK` と一致すれば、relay は cwd から repo root を求められる |
| `PATH`、`lookup ...` | host が渡した PATH と、その PATH で各コマンドが見つかる場所。括弧の中は、README §5.1 のフォルダを末尾に補った場合の解決先（PATH のままの解決先と違うときだけ出る） |
| `stdio` | stdin、stdout、stderr の種類。stderr が `pipe` なら host が読んでいる、`file` ならログに落としている、など |
| `env values`、`env names` | 値を記録した環境変数と、host が渡した環境変数の名前の全部。host 固有の変数（プロジェクトのフォルダを指すものなど）が見つかったら、`--record-env <名前>` を足して起動し直すと、値も記録される |
| `exit` | 終了の理由。`stdin_eof`（host が stdin を閉じた）、`signal: terminated` など。`(no exit record ...)` は、SIGKILL で止められたか、まだ動いている |

生のログは1行1イベントの JSON（`event` が `start`、`recv`、`send`、`exit`）。項目の意味は `tools/mcp-host-probe/record.go` の型のコメントにある。`jq` があれば `jq -c 'select(.event=="recv") | .message' "$LOGDIR/probe.jsonl"` のように絞れる。

## 6. 確かめる項目と、結果の欄

host を実行したら、ここに結果を書く（版と日付も）。README §11-2、§11-3 と D14 への反映は、この表をもとに行う。

| # | 項目 | Claude Code | Codex | Cursor（IDE） | cursor-agent |
|---|---|---|---|---|---|
| 1 | host の版、`client` の行 | | | | |
| 2 | 最初のメッセージ | | | | |
| 3 | 名乗るプロトコルバージョン（`initialize` の値、または `_meta` の値） | | | | |
| 4 | `server/discover` に `-32601` を返した後（`initialize` に戻るか。戻るときの版） | | | | |
| 5 | 同、`-32022`（対応する版の一覧つき） | | | | |
| 6 | 同、`-32603` | | | | |
| 7 | probe を何回起動するか。error の後に起動し直すか | | | | |
| 8 | cwd（repo root で起動したとき） | | | | |
| 9 | cwd（サブフォルダで起動したとき。設定が見つかるかも） | | | | |
| 10 | cwd（git worktree で起動したとき） | | | | |
| 11 | PATH と `lookup`（ターミナルから起動） | | | | |
| 12 | PATH と `lookup`（GUI から起動。M4） | | 対象外 | | 対象外 |
| 13 | 渡される環境変数（親の環境の全部か、一部か。host 固有の名前） | | | | |
| 14 | 終わり方（`exit` の行）、stderr の扱い（`stdio` の行） | | | | |
| 15 | 承認、trust、モデルの呼び出しについて、§4 の「推測」が合っていたか | | | | |

2〜4 が D14 に必要な最小限。5〜7 は、2 が `server/discover` だった host だけ。

### 結果を D14 にどう当てはめるか

| 結果 | 意味 |
|---|---|
| どの host も `initialize` を先に送る | D14 の当面の形（v1 は 2025-11-25 まで）のままでよい。host は `server/discover` を送らないので、relay が返す error は予防にとどまる |
| `server/discover` を先に送る host があり、error の後に `initialize` に戻る | 当面の形で成立する。relay が返す error code は、**すべての host が戻った code** から選ぶ（第一候補は `-32601`）。README の D14 に、host ごとの結果と選んだ code を書く |
| `server/discover` を先に送り、どの code でも戻らない host がある | 当面の形では、その host で動かない。ユーザーの判断が要る: relay か hub でヘッダを作る（調査メモ §4.3 の案2。「中継は中身を解釈しない」原則を改める）、その host を v1 の対象から外す、host 側の設定で従来の方式に固定する（Claude Code の `MCP_PROTOCOL_NEGOTIATION=legacy` など。効くかは実測する） |

## 7. 道具そのものを確かめた結果（2026-11-27）

host は起動していない。次の方法で、probe 自体を確かめた。

| 確かめたこと | 方法 | 結果 |
|---|---|---|
| 応答と記録（`initialize` の版の選び方、`server/discover` の error、`ping`、`tools/list`、`tools/call`、不正な入力、通知に返さないこと、usage の誤りで stdout に何も出さないこと） | テストのプロセスの中で、pipe ごしに JSON-RPC を1行ずつ送る（`main_test.go`） | `scripts/dev.sh check`（Linux のコンテナ）と `scripts/test-darwin.sh`（macOS）の両方で通る |
| 値を記録しないこと | 環境変数、`initialize` の余分な項目、tool の引数、`_meta`、通知、JSON でない行に `github_pat_dummy...` を入れ、ログ、stdout、stderr のどこにも出ないことを確かめる | 同上 |
| 別プロセスとしての動作（cwd、PATH、環境変数の名前、`lookup`、stdio が pipe であること、SIGTERM / SIGINT / SIGHUP での終了、SIGKILL のときは exit の記録がないこと） | テスト用バイナリ自身を probe として起動し直す（`process_test.go`。偽 upstream と同じやり方。テスト中に `go` を呼ばない）。環境変数は必要なものだけを渡す | 同上 |
| 独立した MCP client が probe と話せること、`server/discover` の error から `initialize` に戻ること | **MCP Go SDK v1.8.0 の client**（github-mcp-server v2.3.0 と同じ SDK）を、stdio で probe につなぐ（`TestSDKClient`）。この client は、既定で 2026-07-28 を使い、`server/discover` を先に送る | 下の表 |
| macOS 向けのバイナリ | `tools/mcp-host-probe/build-darwin.sh` で作った `bin/mcp-host-probe` に、手で作った入力を流し、`summary` を見る | 動く。本物の `op` は実行されない（PATH の先頭に置いた stub の `op` の呼び出しの記録は 0 件） |

**MCP Go SDK v1.8.0 の client の挙動（参考。host そのものではない）**

| probe の設定 | client が送った順番 | 結果 |
|---|---|---|
| 既定（`-32601`） | `server/discover`（`_meta` の版は `2026-07-28`）→ `initialize`（`2025-11-25`）→ `notifications/initialized` → `tools/list` → `tools/call` | 戻る |
| `-32600`、`-32603`、`-32000` | 同じ | 戻る |
| `-32022`、`data` なし | 同じ | 戻る |
| `-32022`、`data.supported` が `["2025-11-25","2025-06-18"]` | 同じ | 戻る |
| `-32022`、`data.supported` が `["2026-07-28"]` | `server/discover` を2回送ってから `initialize` | 戻る（`data` が 2026-07-28 に対応と言っているので、もう一度だけ試す） |
| client の版を `2025-11-25`、`2025-06-18` に固定 | `initialize` から始まる（`server/discover` は送らない） | — |

SDK のソース（`mcp/client.go` の `Connect`）でも、`server/discover` がどの error で失敗しても、`2025-11-25` の `initialize` に戻る作りになっている。調査メモ §4.3 の案1 にあった「どの error code で戻るかは未確認」は、**この SDK については、どの code でも戻る**と分かった。Claude Code、Codex、Cursor が同じ挙動かどうかは、§4 を実行して確かめる（どの host も Go SDK は使っていないと思われるので、参考にとどまる。これは推測）。

## 8. 確かめられないこと、残したこと

- **`server/discover` の成功の応答は作っていない。** probe は 2026-07-28 の server としては振る舞えないので、2026-07-28 のまま動く host が、その後にどんなリクエスト（リクエストごとの `_meta` の中身など）を送るかは見られない。D14 の判断（error を返したら戻るか）には要らない。host が戻らない場合に、ヘッダを作る案を検討する段階で足す。
- 記録するのは stdio の側だけ。HTTP 側（hub と upstream）の挙動は対象外。
- `repo root from cwd` は、`.git` を探すだけの近似。`GIT_DIR` や `safe.directory` などの影響は見ない。
- host の承認、trust、モデルの呼び出しについての §4 の記述は、ドキュメントの要約と推測。実行した結果で直す。
- slapex の decision log 0053（Cursor の MCP 設定のパス）は、この作業では読んでいない。Cursor の手順を実行する前に見るとよい。

## 9. 片付けと、後で反映すること

**片付け**

- `$CHECK` と `$LOGDIR` を消す（ログが要る場合は、必要な行を写してから）。
- host 側に残るもの（host 自身が書いたもの）を戻す。Claude Code は `$CHECK` で `claude mcp reset-project-choices`。Codex は user 側の設定の `projects."<$CHECK のパス>"` の項目（推測。あれば消す）。cursor-agent は `mcp disable probe`。どれも user 全体の設定や状態に触れるので、ユーザーが行う。
- `bin/mcp-host-probe` は gitignore 済みで、残しても害はない。

**結果が出たら反映する場所**（この文書を作ったブランチでは、どれも変更していない）

- README §10 の D14（host ごとの結果、relay が返す error code、ヘッダを作るかどうか）、§11-2（cwd）、§11-3。
- README §5.1 の Cursor の例に `type: "stdio"` が要るか（§4.3）。
- `docs/manual-test.md` から、この文書へのリンク（CLAUDE.md は、手動の手順を `docs/manual-test.md` にまとめるとしている）。
- Codex の `startup_timeout_sec`（既定 10 秒）と、relay が 1Password の承認を待つ時間の関係（M2 の設計で扱う）。

## 10. 決めたことと理由

| 判断 | 理由 |
|---|---|
| 置き場所は `tools/mcp-host-probe/`。`cmd/` にも `internal/` にも置かない | `tools/` は開発用の道具の置き場（`tools/dev` が先にある）。`cmd/` に置くと、配布するコマンドに見える。全部を1つの `main` package にしたので、ほかの package から import できず、`mcp-repo-relay` のバイナリに入りようがない（`internal/` に置くと、depguard の規則を足さないと守れない） |
| 名前は `mcp-host-probe` | MCP host を調べる道具だと名前で分かり、`mcp-repo-relay` と取り違えない |
| ビルド用のスクリプトは `tools/mcp-host-probe/build-darwin.sh` | `scripts/build-darwin.sh` と同じ流儀（dev コンテナでクロスビルドし、`bin/` に出す）。`scripts/` に置かなかったのは、この作業では `scripts/` を変更しない取り決めだったため。`scripts/` に移すほうがよければ、後で移す |
| 標準ライブラリだけで、JSON-RPC を自前で読む。MCP Go SDK は使わない | 届いたものを SDK の解釈を通さずに記録するため。error code を自由に変えるため。README §11-3 の「relay の中継は自前」と同じ読み方になるので、relay が受け取るものをそのまま見られる。SDK は、テストで相手役の client として使う（依存は増えていない） |
| 環境変数は名前だけを記録し、値は決まった一覧と `--record-env` に限る。`--record-env` は credential らしい名前を拒否する | host がどんな変数を渡すかは分からず、token が入っていることがある。名前が分かれば、必要な値だけを後から足して取り直せる |
| メッセージは、メソッド名、キーの名前、プロトコルの情報だけを記録する。`params` の本文は記録しない | 確かめたいのは握手の形で、本文ではない。tool の引数には、モデルが書いた任意の内容が入る |
| `--log` は絶対パスだけ。設定例でも probe を絶対パスで書く | cwd と PATH が確かめる対象なので、どちらにも頼らない（README §5.1 の「絶対パスを書かない」からの、意図した逸脱） |
| ログのフォルダは作らない（なければ失敗する） | パスの打ち間違いで、知らない場所にフォルダを作らないため（fail-loud） |
| `op`、`docker`、`git` は実行せず、PATH のフォルダのファイルの属性だけを見る | 本物の `op` を呼ばない（CLAUDE.md）。`git` を実行すると、cwd によっては host のプロジェクトに触れる |
| `server/discover` には error だけを返す | D14 で確かめたいのは、error を返したときの反応。成功の応答は、仕様の原文に当たらずに SDK のソースだけから作ることになるので、必要になってから足す |
| `initialize` の版の選び方は github-mcp-server v2.3.0 に合わせる | relay は `initialize` を upstream に素通しするので、host が実際に受け取る応答と同じにしておく |
| 手順書は `docs/manual-test.md` に足さず、新しいファイルにする | この作業では `docs/manual-test.md` を変更しない取り決めだったため。内容も、道具の説明を含めて長い。`docs/manual-test.md` からリンクする（§9） |
