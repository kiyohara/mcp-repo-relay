# MCP host の挙動を確かめる（mcp-host-probe）

各 MCP host（Claude Code、Codex、Cursor の IDE と cursor-agent）が、プロジェクト単位の stdio の MCP server をどう起動し、最初に何を送るかを、記録して確かめるための道具と手順。M2（relay）の設計の前に行う（README §10 の D14、§12 の M2）。

- **手順（§3、§4、§7）は、ユーザー本人が自分の手で実行する前提で書いてある。** エージェントは host を起動しない。host の起動は、ユーザーのアカウント、承認、host 自身による user 側の状態の書き換えを伴うため（§1）。
- **この文書の手順は、まだ誰も実行していない。** 道具（`mcp-host-probe`）は、自動テストと、手で作った入力で確かめてある（§8）。host についての記述は、公式ドキュメントの要約と推測で、実行した結果で直す。
- 始める前に §1 を読む。host を起動すると何が残り、何が動くかをまとめてある。

| 確かめること | 出どころ | 記録のどこを見るか（§5） |
|---|---|---|
| 最初に送るメッセージ（`initialize` か `server/discover` か）、名乗るプロトコルバージョン、`server/discover` に「未対応」の error を返したときの反応 | README §10 の D14、§11-3 | `first message`、`server/discover`、`initialize` の行 |
| 起動時の cwd が repo root（または worktree root）になるか | README §11-2、§12 の M4 | `cwd`、`repo root from cwd` の行 |
| GUI 経由で起動した host が渡す PATH で、`op`、`docker`、`git` が見つかるか。README §5.1 のフォルダを補えば見つかるか | README §5.1、§10 の D20、§12 の M4 | `PATH`、`lookup ...` の行 |

§11-2（cwd）と M4 の PATH の確認は、同じ道具と同じ手順でできる。D14 のために host を起動したときに、cwd と PATH の行も一緒に記録に残る。M4 では、GUI からの起動（§4.6）を足すだけでよい。

## 1. host を起動する前に知っておくこと

### 1.1 どの host にも共通すること

- **確認用のフォルダで host を起動すると、probe だけでなく、自分の user 側の設定も一緒に読み込まれる。** user 側に登録してある MCP server、hook、plugin、connector は、確認用のフォルダでも動く。
  - Claude Code: user scope の MCP server は、この Mac のすべてのプロジェクトで有効。`~/.claude/settings.json` の hook と権限も、どのフォルダにも付いてくる。claude.ai のアカウントで sign-in していれば、connector も読み込まれる（以上はドキュメント）。plugin が新しいフォルダで読み込まれるかは書かれていない。
  - Codex: user 側の設定（`~/.codex/config.toml`）の MCP server も読み込まれるはず（推測）。
  - Cursor（IDE と cursor-agent）: global の `~/.cursor/mcp.json` も読み込まれる。cursor-agent は、親フォルダの設定も探す（ドキュメント）。
  - **本物の `op`（1Password の承認ダイアログ）やモデルに届きうるのは、この経路。** probe 自身は `op` も `docker` も `git` も実行しない（§2.3）。user 側に `op` を呼ぶ MCP server（`github-op-integrated` など）や hook を登録している場合は、host を起動した時点でそれが動く。始める前に、自分の user 側の MCP server と hook を見ておく。
- **user 側の MCP server を読み込ませずに起動する方法**（ドキュメントで確かめられたものだけ。hook は、どの方法でも止まらない）
  - Claude Code: `claude --strict-mcp-config --mcp-config <設定ファイル>`。`--mcp-config` は JSON のファイル（または JSON の文字列）を受け取り、`--strict-mcp-config` は、`.mcp.json`、`~/.claude.json`、plugin などに設定された server を読み込まず、`--mcp-config` で渡したものだけを読み込む（CLI reference）。確認用の `.mcp.json` をそのまま渡せば、probe だけになる。ただし、プロジェクトの設定として読む経路ではなくなる（§4.1 の「そのほか」）。claude.ai の connector は、環境変数 `ENABLE_CLAUDEAI_MCP_SERVERS=false` で止められる（env-vars のページ。再レビューでの確認による）。`--safe-mode` は probe も止めてしまうので、使えない。
  - Codex: `-c`（`--config`）で設定の値を上書きでき、`mcp_servers.<名前>.enabled` で server を無効にできる（どちらもドキュメント）。2つを組み合わせて、user 側の server を起動のときだけ無効にできるはず（組み合わせは推測。試していない）。
  - Cursor（IDE）: 起動のしかたでは止められない（記載なし）。設定の一覧で、global の server を、確認の間だけ手で無効にする（切り替えがプロジェクトごとか、全体かは書かれていない）。
  - cursor-agent: 記載なし。`agent mcp disable <名前>` で無効にできるが、プロジェクトごとかどうかは書かれていない。
- **プロンプトを送らない。** 手順は、host を開き、MCP server の状態を見て、閉じるだけで済むように組んである（MCP の接続と tool の一覧までは、モデルなしで進むはず。推測）。プロンプトを送ると、モデルを呼び、契約の利用枠か、API key の従量課金を使う。送るのは、手順が「任意」「モデルを呼ぶ」と書いている箇所（`tools/call` の確認、Codex で server が起動しない場合の最初の発言）だけで、送るかどうかは自分で決める。
- **プロンプトを送らなくても、モデルを使わないとは言い切れない。** host を開いただけで裏でモデルを使うことがないとは、どの host のドキュメントにも書かれていない。Claude Code のドキュメントには、待機中でも session recap と idle compaction が token を使うことがある、とある。開いたら、長く放置せずに閉じる。
- **Claude Code の判断は、runtime を指定した回で行う。** Claude Code は、stdio の server に新しい版を尋ねるのを 7 日間省くことがあり、この状態の消し方は公開されていない（§4.1）。一度この状態になると、何も設定しない起動は、元の条件では測り直せない。D14 の判断に使うのは、`MCP_SDK_GENERATION=v2` と `MCP_PROTOCOL_NEGOTIATION=auto` を付けた回（§4.1 の B）。何も設定しない回（A）は、初めての1回だけが参考になる。
- **host は、自分の user 側の状態を書き換える。** 承認や trust の選択、最近開いたフォルダ、セッションの履歴などが、確認用のフォルダのパスと一緒に残る。保存場所が公開されていないものがあり、**片付け（§7）をしても、完全には元に戻せないことがある。**
- **自分で作るもの**は、1つのフォルダ（§3.2 の `BASE`。例では `~/mcp-host-probe-check`）の下にまとまる: 確認用のプロジェクト（`check`）、その中の設定ファイル、worktree の変種を試すなら `check-wt`、ログ（`log`）。片付けは、このフォルダを消すだけ。このリポジトリ、slapex、E2E リポジトリには何も置かない（`bin/mcp-host-probe` は gitignore 済みの成果物）。

**所要の見込み**（まだ誰も実行していないので、見込み）

| 範囲 | host を起動する回数 | 時間 |
|---|---|---|
| 最小限（D14 に必要な分）: Claude Code の A と B、Codex、Cursor の IDE、cursor-agent を1回ずつ | 5 回ほど | 準備を含めて 30〜45 分 |
| 全部: 上に加えて、Claude Code の C と D と `claude mcp list`、Codex と Cursor の変種の回（`server/discover` を送る場合だけ）、サブフォルダと worktree からの起動（host ごとに 2 回）、GUI からの起動（2 回） | 20 回前後 | 2 時間ほど |

最小限の回だけで止めてもよい。cwd の変種（§4.5）と GUI からの起動（§4.6）は、M4 で改めて行ってもよい。

### 1.2 host ごとの一覧

「ドキュメント」の列は、2026-11-27 に公式ドキュメントを取得して、本文への問い合わせで確かめたこと（全文を一字ずつ読んではいない。mcp のページは長く、取得できたのは途中まで）。「推測、記載なし」の列は、書かれていないことと、それを補った見込み。host のバイナリは、この文書を書くときにも、レビューのときにも、一度も起動していない。

**Claude Code（CLI）** — 出典: <https://code.claude.com/docs/en/mcp>、<https://code.claude.com/docs/en/debug-your-config>、<https://code.claude.com/docs/en/settings>、<https://code.claude.com/docs/en/costs>

| | ドキュメントで確かめたこと | 推測、または記載がないこと |
|---|---|---|
| プロジェクトに置くもの | 確認用のプロジェクトの `.mcp.json`（自分で作る） | |
| host の user 側に残るもの | `~/.claude.json` が「trust の決定などの、プロジェクトごとの状態」を持つ。stdio の server に新しい版を尋ねるのを 7 日間省くことがある、という状態がある（§4.1） | project server の承認の選択の保存場所。trust は `~/.claude.json` の `projects["<path>"].hasTrustDialogAccepted` で表される（PR #5 のレビューの指摘。この文書の作者は確かめていない）。「7 日間省く」状態の保存場所と消し方。セッションの履歴が user 側に残る（推測） |
| 承認、trust | 対話セッションは、project の server を使う前に承認を求める。`claude mcp list` は、承認前の project server には接続せず `⏸ Pending approval (run claude to approve)` と表示し、承認済みの server には接続して health を確かめる。`claude -p` は、承認を求めずに project の server を読み込む。`.claude/settings.local.json` の `enabledMcpjsonServers` での事前の承認は、trust 済みのフォルダでだけ効く | 承認の画面の選択肢の文言。新しいフォルダで出る trust の確認の文言 |
| モデル、課金 | 待機中でも session recap と idle compaction が token を使うことがある。`claude -p "<プロンプト>"` はプロンプトを送る | 起動して `/mcp` を見て終了するだけなら、ほとんど使わない（推測）。`claude mcp list` はモデルを呼ばない（推測） |
| 片付け | `claude mcp reset-project-choices` で承認の選択を戻せる（次の起動で、すべての project server についてもう一度聞かれる） | trust の記録と「7 日間省く」状態の消し方 |

**Codex（CLI）** — 出典: <https://developers.openai.com/codex/mcp>（転送先 <https://learn.chatgpt.com/docs/extend/mcp?surface=cli>）、config reference

| | ドキュメントで確かめたこと | 推測、または記載がないこと |
|---|---|---|
| プロジェクトに置くもの | 確認用のプロジェクトの `.codex/config.toml`（自分で作る） | |
| host の user 側に残るもの | user 側の設定に `projects.<path>.trust_level`（`trusted` / `untrusted`）というキーがあり、「project または worktree」ごとに付く。tool 一覧のキャッシュがある。ログのフォルダは `log_dir`（既定は `$CODEX_HOME/log`） | trust を選ぶと、Codex が `~/.codex/config.toml` に書き込む（推測）。キャッシュの保存場所。セッションの履歴（推測） |
| 承認、trust | project の `.codex/` の設定は、trust した project でだけ読み込まれる。tool の呼び出しには承認の設定（`default_tools_approval_mode`）がある | trust の与え方（初回の起動時に聞かれる、は推測）。server 単位の承認は書かれていない |
| モデル、課金 | 使える tool 一覧のキャッシュがなければ、「thread の開始時」に server を起動する | TUI を開いただけで server が起動するのか、最初の発言（モデルを呼ぶ）が要るのかは分からない。`codex mcp list` が server を起動するかも書かれていない |
| 片付け | | user 側の設定の `projects."<path>"` の項目を自分で消す（推測） |

**Cursor（IDE）** — 出典: <https://cursor.com/docs/context/mcp>

| | ドキュメントで確かめたこと | 推測、または記載がないこと |
|---|---|---|
| プロジェクトに置くもの | 確認用のプロジェクトの `.cursor/mcp.json`（自分で作る） | |
| host の user 側に残るもの | | server の有効・無効の保存場所。最近開いたフォルダの履歴、workspace ごとの状態（推測） |
| 承認、trust | 設定で server ごとに有効・無効を切り替える。無効の server は読み込まれない。tool の呼び出しは、既定で毎回承認を求める | 追加した直後に有効になっているか。フォルダを開いたときに trust の確認が出るか |
| モデル、課金 | | server を有効にして tool の一覧が出るところまでは、モデルを呼ばない（推測） |
| 片付け | | `probe` で始まる server を無効にしてからフォルダを消す。有効・無効の状態そのものの消し方は書かれていない |

**cursor-agent（CLI）** — 出典: <https://cursor.com/docs/cli/mcp>、<https://cursor.com/docs/cli/reference/permissions>

| | ドキュメントで確かめたこと | 推測、または記載がないこと |
|---|---|---|
| プロジェクトに置くもの | IDE と同じ `.cursor/mcp.json` | |
| host の user 側に残るもの | `mcp enable <name>` は、server を「ローカルの承認済みの一覧」に足す。tool の許可は `<project>/.cursor/cli.json` か `~/.cursor/cli-config.json` に書く | 承認済みの一覧の保存場所 |
| 承認、trust | 新しい server には確認が出る。`--approve-mcps` で確認を省ける。`mcp list` は対話メニューで、状態を見るだけでなく、server を有効にもできる。`mcp disable <name>` は、その server を「読み込まず、承認も求めない」状態にする | `mcp disable` が承認を取り消すのか、無効の印を足すだけなのか（ドキュメントの書き方は後者）。承認を取り消す方法 |
| モデル、課金 | | `mcp list` と `mcp list-tools` はモデルを呼ばない（推測）。server を起動するかどうかも明記はない |
| 片付け | | 承認済みの一覧から消す方法は書かれていない。`mcp disable` は server 名ごと（`probe`、`probe-notype`、変種のそれぞれ） |

コマンド名は、ドキュメントでは `agent`。README と `progress.md` は `cursor-agent` と書いている。この Mac でどちらの名前で入っているかは、実行するときに確かめる。

## 2. 道具

`mcp-host-probe` は、記録用の stdio MCP server。host から普通の MCP server として起動され、受け取ったメッセージと、起動されたときの状況を、指定したファイル（JSON Lines）に追記する。

| もの | 場所 |
|---|---|
| ソースとテスト | `tools/mcp-host-probe/`（Go の `main` package。標準ライブラリだけ） |
| macOS 向けのビルド | `tools/mcp-host-probe/build-darwin.sh`（`bin/mcp-host-probe` に出力。`bin/` は gitignore 済み） |
| この手順書 | `docs/host-protocol-probe.md` |

### 2.1 サブコマンドとフラグ

```
mcp-host-probe serve --log <絶対パス> [フラグ]     stdio の MCP server として動き、記録を追記する
mcp-host-probe summary <ログ>                      記録を、プロセスごとの要約にして stdout に出す
```

| `serve` のフラグ | 内容 |
|---|---|
| `--log <絶対パス>`（必須） | 記録先。相対パスは受け付けない（cwd が確かめる対象なので、どこに書かれるか事前に分からない）。フォルダは先に作っておく。ファイルは追記で、新しく作るときの権限は 0600 |
| `--label <文字列>` | すべての記録に写す目印。host や変種を見分けるために付ける |
| `--discover-error-code <整数>` | `server/discover` に返す JSON-RPC error の code（既定 `-32601`） |
| `--discover-error-message <文字列>` | その error の message（既定 `Method not found`） |
| `--discover-error-data <JSON>` | その error の `data`（省略可） |
| `--initialize-version <版>` | `initialize` に、常にこの版で答える（既定は下の表） |
| `--record-env <名前>` | この環境変数の値も記録する（繰り返し可）。制限は §2.3 |

### 2.2 応答のしかた

relay が D14 の当面の形（v1 は 2025-11-25 まで）で host に見せる応答に合わせてある。

| 受け取ったもの | 応答 |
|---|---|
| `initialize` | 成功。`protocolVersion` は、要求が `2024-11-05`、`2025-03-26`、`2025-06-18`、`2025-11-25` ならそのまま、それ以外（`2026-07-28` など）なら `2025-11-25`（github-mcp-server v2.3.0 と同じ。調査メモ §3.5）。capabilities は `tools` だけ |
| `server/discover` | JSON-RPC error（既定は `-32601 Method not found`。フラグで変えられる）。**成功の応答は作れない**（§9） |
| `ping` | `{}` |
| `tools/list` | tool を1つ（`probe_ping`。引数なし） |
| `tools/call`（`probe_ping`） | 決まった文言の text を返す。ほかの名前は `-32602` |
| そのほかのリクエスト | `-32601 Method not found` |
| 通知、host からの response | 何も返さない（記録だけ） |
| JSON でない行 / JSON-RPC のメッセージでない行、batch | `-32700` / `-32600`（`id` は `null`） |

stdout は JSON-RPC 専用。診断は stderr（起動時に `mcp-host-probe: recording to <ログ>` の1行）。

| 終わり方 | 記録（`exit` の `reason`） | 終了コード |
|---|---|---|
| host が stdin を閉じた | `stdin_eof` | 0 |
| SIGTERM、SIGINT、SIGHUP を受けた | `signal: terminated` など | 0 |
| stdout に書けなかった（host が読む側を閉じた後に、リクエストだけが届いた） | `error: cannot write to stdout: ...`。stderr にも同じ理由を出す。probe は SIGPIPE を無視しているので、signal では終わらない | 1 |
| ログに書けなかった、ログを開けなかった | stderr に理由（記録は残せない） | 1 |
| SIGKILL で止められた | 記録なし | — |

### 2.3 記録するものと、しないもの

**記録に secret を入れない**ため、値を記録するものを絞ってある。

| 記録する | 記録しない |
|---|---|
| 起動時: 引数、実行ファイルのパス、親の pid、cwd、cwd から上にたどって最初に `.git` があるフォルダ、stdin / stdout / stderr の種類（pipe、tty など） | |
| 環境変数の**名前**（全部） | 環境変数の**値**（右の例外を除く全部） |
| 値を記録する環境変数: `PATH`、`PWD`、`HOME`、`TMPDIR`、`SHELL`、`LANG`、`TERM`、`TERM_PROGRAM`、`__CFBundleIdentifier`、`XDG_STATE_HOME`、`XDG_CONFIG_HOME`、`XDG_RUNTIME_DIR`、`CLAUDE_PROJECT_DIR`。`--record-env` で足したもののうち、下の2つの条件を通ったもの | |
| `mcp-repo-relay`、`git`、`op`、`docker` が PATH のどこで見つかるか。README §5.1 のフォルダ（`/opt/homebrew/bin`、`/usr/local/bin`）を末尾に補った場合はどうか | |
| メッセージごと: 種類、`id`、メソッド名、`params` と `params._meta` の**キーの名前**、バイト数 | `params` の本文、tool の引数の値、`_meta` のほかの値 |
| `initialize` の `protocolVersion`、`clientInfo`、`capabilities`。`_meta` の `io.modelcontextprotocol/protocolVersion`、`.../clientInfo`、`.../clientCapabilities` | |
| `tools/call` の tool 名と、引数のキーの名前 | |
| 返した応答: `id`、どのメソッドへの応答か、`initialize` で答えた版、error の code と message | |
| 終了の理由と、起動からの時間 | |

**`--record-env` の制限。** 一度ログに入った値は取り消せないので、名前と値の両方で絞る。迷うものは、記録しない側に倒してある。

1. **名前:** credential らしい名前は、起動の時点で拒否する（終了コード 2）。名前のどこかに `TOKEN`、`SECRET`、`PASS`、`KEY`、`CRED`、`AUTH`、`COOKIE`、`SESSION`、`PRIVATE`、`CERT`、`SIGN`、`JWT`、`BEARER`、`OTP`、`NONCE`、`SALT`、`SEED`、`URL`、`URI`、`DSN`、`CONN`、`LOGIN`、`API`、`WEBHOOK` を含むもの。または、`_` などで区切った語が `PAT`、`PIN`、`PW`、`PWD`、`PSK`、`SAS`、`SIG` に一致するもの（大文字小文字は区別しない）。`GITHUB_PAT`、`GH_PAT`、`OP_SESSION_*`、`DATABASE_URL`、`PGPASS` は、これで拒否される。
2. **値:** 名前が通っても、値が次のどちらかの形でなければ、値の代わりに `<withheld: N bytes; ...>` と記録する。
   - パス、または `:` で区切ったパスの並び。どの要素も `/` で始まり、最初のフォルダ（`/Users` など）がこの Mac に実在すること（`/` で始まるだけの不透明な文字列を通さないため）。
   - 12 文字以内の、英数字と `.` と `-` だけの語（`1`、`auto`、`legacy`、`v2` など）。
   - `ghp_`、`github_pat_`、`sk-`、`eyJ` など、よく知られた token の形で始まる値は、長さによらず記録しない。
3. **この2つを通っても、残りうるものがある**（PR #5 の再レビューでの実測）。実在する最上位フォルダで始まる値は、後ろに何が続いても残る（`/tmp/<token>`、`/usr/bin/env X=<token>` など）。名前の規則に掛からない名前（`GITHUBPAT`、`PINCODE` など）の、12 文字以内の英数字の値も残る。**`--record-env` に足すのは、中身がフォルダか切り替えの語だと分かっている変数だけにする。** この手順書が足しているのは、`MCP_PROTOCOL_NEGOTIATION` と `MCP_SDK_GENERATION` の2つだけ。

そのほか

- **probe は何も実行しない。** `op`、`docker`、`git` は、PATH のフォルダにあるファイルの属性を見るだけで、起動しない。probe が原因で、本物の `op` の承認ダイアログが出ることはない。
- 引数、label、`id`、メソッド名、tool 名、`protocolVersion`、`clientInfo`、`capabilities`、キーの名前は、届いたままの値が残る。
- ログには、ユーザー名を含むパス（cwd、`HOME`、PATH）が入る。**ログはコミットしない。** PR や issue に貼るときは、要約（§5）から必要な行だけを写す。
- ログのファイルは、新しく作るときだけ 0600 になる（すでにあるファイルの権限は変えない）。symlink はたどる。ログの置き場は、自分で作った空のフォルダにする（§3.2 の `LOGDIR`）。

## 3. 準備

ターミナルで、§3.1 から §3.3 までを上から順に実行する（§3.4 は説明だけ）。**確認用のフォルダは使い捨てにする。** このリポジトリ、slapex、E2E リポジトリでは行わない。

**コードブロックの決まり**

- ブロックは、1行ずつ貼り付けても、まとめて貼り付けてもよい。
- **ブロックの中にコメント（`#`）は入れていない。** macOS の既定のシェル（対話の zsh）は、既定では `#` 以降をコメントとして扱わず、コマンドの引数にしてしまう。説明は、ブロックの外に書いてある。
- 変数は `"${CHECK:?}"` の形で使ってある。host を起動する行は、`cd "${CHECK:?}" && claude` のように、フォルダへの移動と起動を1行にしてある。変数が空のとき（代入を飛ばした、別のターミナルを開いた）、その行は `parameter not set`（bash では `parameter null or not set`）のエラーで止まり、何も実行されない。このエラーが出たら、先に進まずに §3.1 と §3.2 の代入をやり直す。
- §3.2 以降のブロックは、§3.1 と §3.2 の変数が入ったままの、同じターミナルで実行する。

### 3.1 probe を作る

前提: `~/projects/mcp-repo-relay` が、`tools/mcp-host-probe/` のある checkout であること（この道具を入れた PR が merge された後の `main`、または branch `m2-host-protocol-probe`）。別の場所にあるなら、1行目のパスを変える。

```sh
REPO="$HOME/projects/mcp-repo-relay"
ls "${REPO:?}/tools/mcp-host-probe/build-darwin.sh"
```

2行目でファイルの名前が出れば、場所は合っている。次の1行で、dev コンテナでクロスビルドして `bin/mcp-host-probe` を作る（ホストに Go は要らない）。**この行は単独で実行し、`build-darwin: wrote bin/mcp-host-probe` と出るまで待つ。** ほかの行と一緒に貼り付けると、続きの行を、ビルド中のコンテナが入力として読み取ってしまう。

```sh
"${REPO:?}/tools/mcp-host-probe/build-darwin.sh"
```

### 3.2 変数とフォルダを用意する

確認用のものは、すべて1つのフォルダ（`BASE`）の下に作る。片付けは、このフォルダを消すだけで済む。

```sh
PROBE="${REPO:?}/bin/mcp-host-probe"
BASE="$HOME/mcp-host-probe-check"
CHECK="${BASE:?}/check"
LOGDIR="${BASE:?}/log"
printf '%s\n' "PROBE=${PROBE:?}" "BASE=${BASE:?}" "CHECK=${CHECK:?}" "LOGDIR=${LOGDIR:?}"
```

**最後の行の出力を見る。** 4行とも、`=` の右に `/Users/` で始まる絶対パスが出ていること。エラーが出た、または途中から始まるパス（`/check` など）が出た場合は、先に進まない。

| 変数 | 内容 |
|---|---|
| `PROBE` | §3.1 で作った probe |
| `BASE` | 確認用のものをまとめるフォルダ（場所と名前は任意。既存のリポジトリの外にする） |
| `CHECK` | host に開かせる、確認用のプロジェクト |
| `LOGDIR` | ログの置き場（確認用のプロジェクトの外） |

```sh
ls -d "${BASE:?}"
```

`No such file or directory` と出れば、まだ無い（それでよい）。すでにあるなら、`BASE` を別の名前にして、上のブロックからやり直す。

```sh
mkdir -p "${CHECK:?}/sub/dir" "${LOGDIR:?}"
git init "${CHECK:?}"
"${PROBE:?}" help
```

最後の行で probe の使い方（`Usage:` で始まる）が出れば、動いている。

**設定ファイルには、probe とログの絶対パスが入る。** README §5.1 は「絶対パスを書かない」としているが、ここではわざと変えている。cwd と PATH が確かめる対象なので、どちらにも頼らずに probe を起動し、記録を書けるようにするため。設定の形（`command` と `args`）は §5.1 と同じ。

### 3.3 設定ファイルを作る（最初は `probe` だけ）

次の3つのブロックを貼り付けると、絶対パスの入った設定ファイルができる。ログは host ごとに分ける（`claude-code.jsonl`、`codex.jsonl`、`cursor.jsonl`）。

Claude Code（`.mcp.json`）:

```sh
cat > "${CHECK:?}/.mcp.json" <<EOF
{
  "mcpServers": {
    "probe": {
      "command": "${PROBE:?}",
      "args": ["serve", "--log", "${LOGDIR:?}/claude-code.jsonl", "--label", "claude-code",
               "--record-env", "MCP_PROTOCOL_NEGOTIATION", "--record-env", "MCP_SDK_GENERATION"]
    }
  }
}
EOF
```

Codex（`.codex/config.toml`）:

```sh
mkdir -p "${CHECK:?}/.codex"
cat > "${CHECK:?}/.codex/config.toml" <<EOF
[mcp_servers.probe]
command = "${PROBE:?}"
args = ["serve", "--log", "${LOGDIR:?}/codex.jsonl", "--label", "codex"]
EOF
```

Cursor（IDE と cursor-agent で共通。`.cursor/mcp.json`）:

```sh
mkdir -p "${CHECK:?}/.cursor"
cat > "${CHECK:?}/.cursor/mcp.json" <<EOF
{
  "mcpServers": {
    "probe": {
      "type": "stdio",
      "command": "${PROBE:?}",
      "args": ["serve", "--log", "${LOGDIR:?}/cursor.jsonl", "--label", "cursor"]
    },
    "probe-notype": {
      "command": "${PROBE:?}",
      "args": ["serve", "--log", "${LOGDIR:?}/cursor.jsonl", "--label", "cursor notype"]
    }
  }
}
EOF
```

できたものを確かめる。3つのファイルの中に、`/Users/` で始まる probe のパスとログのパスが入っていること。

```sh
cat "${CHECK:?}/.mcp.json" "${CHECK:?}/.codex/config.toml" "${CHECK:?}/.cursor/mcp.json"
```

- Claude Code の `--record-env` は、起動のたびに、プロトコルの設定（§4.1）が probe に届いたかを記録に残すためのもの（値は `auto`、`legacy`、`v2` などの短い語なので、§2.3 の条件を通る）。
- Cursor のドキュメントは、stdio の server に `type: "stdio"` を必須としている。`probe` は `type` を付け、`probe-notype` は README §5.1 と同じ形（`type` なし）にしてある。`probe-notype` の記録も増えれば、§5.1 の形のままで動く。`probe` だけが増えるなら、README §5.1 の Cursor の例に `type` を足す必要がある。2つを分けておかないと、「`type` がなくて読み込まれなかった」のか「起動されたが何も送られなかった」のかを区別できない。
- IDE と cursor-agent は同じファイルを読むので、ログも同じ `cursor.jsonl` になる。片方ずつ実行し、IDE を終えた時点でログの名前を変える（§4.3 の 6）。

### 3.4 変種の意味（コマンドは §4 の各節にある）

`server/discover` の error code の変種は、**server を複数登録して**一度の起動で試す。同じ probe を、フラグの違う別の server として並べる（ログは共有し、`--label` で見分ける）。

| server 名 | 返す error | 何を見るか |
|---|---|---|
| `probe` | `-32601 Method not found`（既定） | 第一候補。`server/discover` を知らない server が返す、ふつうの error |
| `probe-32022` | `-32022 unsupported protocol version`、`data` に対応する版の一覧 | 2026-07-28 の仕様が定める「その版は未対応」の error（MCP Go SDK v1.8.0 の `CodeUnsupportedProtocolVersion`） |
| `probe-32603` | `-32603 Internal error` | 「未対応」以外の error でも `initialize` に戻るか |

変種入りの設定に置き換えるのは、次の場合だけ。置き換えるコマンドは、host ごとの節にある。

- Codex、Cursor: 最初の起動の要約（§5）で、`first message` が `server/discover` だった場合。
- **Claude Code: 最初の回（§4.1 の A）の結果によらず、B の回の前に必ず置き換える。** Claude Code は、1回の起動の `initialize` からは「`server/discover` を使わない」と言えないため（§4.1）。

host は、設定ファイルを変えると、足した server について、承認をもう一度求めることがある。

## 4. host ごとの手順

**先に §1 を読む。** どの host も、手順の形は同じ。

1. `CHECK` のフォルダで host を起動し、求められたら、フォルダの trust と、`probe` の承認（または有効化）を許可する。
2. host の画面で、MCP server の状態を見る。**プロンプトは送らない。**
3. host を終了する。
4. ターミナルで `summary` を実行し、§5 の読み方で、§6 の表に結果を書く。

起動するたびに、§6.1 の「実行の記録」に1行足す（日付、host の版、起動のしかた）。あとで結果を読み違えないために要る。

**ログが増えないとき。** `summary` が `no such file` や `has no records` と言う、またはかたまりが増えないのは、host が probe を起動していない（承認や trust がまだ、server が無効、設定ファイルが読まれていない、`command` のパスの誤り）か、probe が起動に失敗している。失敗するのは、`--log` のフォルダがないときと、`--record-env` に足した名前が credential らしいと判定されたとき（終了コード 2 で、server ごと起動しない。§2.3）。host 側の MCP のログ（各節に書いた場所）で、probe が stderr に出す `mcp-host-probe: recording to ...` の行か、エラーの行を探す。

**`tools/call` も見たいとき（任意。モデルを呼ぶ）。** host に「`probe_ping` という tool を呼んで」と頼む。利用枠か課金を使う（§1.1）。D14、cwd、PATH の確認には要らない。

### 4.1 Claude Code（CLI）

**先に知っておくこと: プロトコルの選び方が、起動ごと、server ごとに変わりうる。** ドキュメント（mcp のページの「MCP client runtimes」）によると、次のとおり。

- Claude Code には v1 と v2 の2つの runtime があり、v2 が MCP の revision 2026-07-28 に対応する。`MCP_SDK_GENERATION`（`v1` / `v2`）を設定しなければ、**起動のたびに Claude Code がどちらかを選び**、終了まで変えない（どちらになるかは、版、provider、設定による）。
- `MCP_PROTOCOL_NEGOTIATION`（`auto` / `legacy`）を設定しなければ、stdio の server には新しい版を尋ねる。ただし、**stdio の server に尋ねるのを 7 日間省くことがある**（例: 尋ねられた server が終了したとき）。`legacy` にすると、すべての server を従来の握手のままにする。更新した server に早く尋ね直させたいときは `auto` にする。
- error を返しただけで「7 日間省く」状態になるかどうかは、書かれていない。この状態の保存場所と消し方も、書かれていない。
- 新しい握手で使うメソッドの名前は、ドキュメントに出てこない。`server/discover` でない名前なら、probe は `-32601` を返し、記録にはその名前が残る（変種のフラグは効かない）。

このため、**1回目の起動の結果で、2回目以降の最初のメッセージが変わりうる。** 「`first message` が `initialize` だったから、この host は `server/discover` を使わない」とは、1回の起動からは言えない（v1 の runtime が選ばれただけ、または省かれただけ、ということがある）。**D14 の判断は、runtime と negotiation を指定した B の回で行う。** 次の順番で測る。

| 回 | 設定ファイル | 起動のしかた | 何が分かるか |
|---|---|---|---|
| A | §3.3（`probe` だけ） | 環境変数を設定せずに起動する。**初めての1回だけ**が意味を持つ | 何も設定しない利用者が、最初に出会う挙動。どちらの runtime が選ばれたかは、記録からは分からない。`initialize` から始まっても、`server/discover` を使わない host だとは言えない |
| B | 変種入り（下のブロック） | `MCP_SDK_GENERATION=v2` と `MCP_PROTOCOL_NEGOTIATION=auto` を付けて起動する | 新しい握手を使う runtime が、error の code ごとに `initialize` へ戻るか。**D14 に必要なのはこの回** |
| C | そのまま | `MCP_PROTOCOL_NEGOTIATION=legacy` を付けて起動する | `legacy` にすれば `initialize` から始まるか（戻らない場合の回避策の候補） |
| D | そのまま | `MCP_SDK_GENERATION=v2` だけを付けて起動する（`MCP_PROTOCOL_NEGOTIATION` は設定しない） | B で error を返された後に「省く」状態になったか。runtime を B と同じ `v2` に固定して、B と比べる: B では `server/discover` から始まった server が、D では `initialize` から始まれば、省かれている。runtime を固定せずに A と比べると、選ばれた runtime が違っただけかもしれず、区別できない |

**A の回**

1. 版を控える。

   ```sh
   claude --version
   ```

2. 確認用のフォルダへ移って、起動する（移動と起動を1行にしてある。変数が空のときは、移動が止まり、host も起動しない）。

   ```sh
   cd "${CHECK:?}" && claude
   ```

3. フォルダを trust するかを聞かれたら、許可する。`.mcp.json` の server を使うかを聞かれたら、`probe` を承認する。
4. `/mcp` と入力し、`probe` の状態を見る（接続済みか、失敗か）。`probe` の行を選ぶと出る詳細に、**Protocol** の行があれば、その値を控える。再レビューによれば、公式ドキュメントに、接続済みの server の `/mcp` の表示に Protocol の行があること、その行が出ない場合として、server が 2026-07-28 に対応していないときと、stdio の server の起動に 3 秒より長くかかったときが挙げられている（この文書の作者が取得できた範囲では、その記述を確かめられなかった）。
5. `/exit` で終了する。プロンプトは送らない。
6. 要約を見る。

   ```sh
   "${PROBE:?}" summary "${LOGDIR:?}/claude-code.jsonl"
   ```

   `label` が `claude-code` のかたまりが増えている。`env values` に `MCP_PROTOCOL_NEGOTIATION` や `MCP_SDK_GENERATION` が出ていれば、その設定が probe のプロセスに届いている（A の回では、どちらも出ないはず）。

**B の回の前に、設定ファイルを変種入りに置き換える**

```sh
ENVARGS='"--record-env", "MCP_PROTOCOL_NEGOTIATION", "--record-env", "MCP_SDK_GENERATION"'
cat > "${CHECK:?}/.mcp.json" <<EOF
{
  "mcpServers": {
    "probe": {
      "command": "${PROBE:?}",
      "args": ["serve", "--log", "${LOGDIR:?}/claude-code.jsonl", "--label", "claude-code", ${ENVARGS:?}]
    },
    "probe-32022": {
      "command": "${PROBE:?}",
      "args": ["serve", "--log", "${LOGDIR:?}/claude-code.jsonl", "--label", "claude-code 32022", ${ENVARGS:?},
               "--discover-error-code", "-32022",
               "--discover-error-message", "unsupported protocol version",
               "--discover-error-data", "{\"supported\":[\"2025-11-25\"],\"requested\":\"2026-07-28\"}"]
    },
    "probe-32603": {
      "command": "${PROBE:?}",
      "args": ["serve", "--log", "${LOGDIR:?}/claude-code.jsonl", "--label", "claude-code 32603", ${ENVARGS:?},
               "--discover-error-code", "-32603", "--discover-error-message", "Internal error"]
    }
  }
}
EOF
```

**B、C、D の回**（A の 2 の行だけが違う。3〜6 は同じで、承認は `probe-32022` と `probe-32603` についても聞かれる）

B:

```sh
cd "${CHECK:?}" && MCP_SDK_GENERATION=v2 MCP_PROTOCOL_NEGOTIATION=auto claude
```

C:

```sh
cd "${CHECK:?}" && MCP_PROTOCOL_NEGOTIATION=legacy claude
```

D:

```sh
cd "${CHECK:?}" && MCP_SDK_GENERATION=v2 claude
```

要約では、回ごとに、`label` が `claude-code`、`claude-code 32022`、`claude-code 32603` の3つのかたまりが増える。どの回のかたまりかは、`env values` の行と、生のログの `start.env` の値（`auto`、`legacy`、`v2`）で見分ける。

そのほか

- **承認が済んだ後は、`claude mcp list` でも probe が起動されるはず**（ドキュメント: 承認済みの server には接続して health を確かめる。承認前は `⏸ Pending approval (run claude to approve)` と表示するだけで、接続しない）。対話セッションを開かずに握手を記録できるが、セッションのときと同じ握手になるかは分からないので、A〜D は対話セッションで測り、`claude mcp list` の結果は別の行として控える。
- **user 側の MCP server を読み込ませずに起動する方法**（§1.1）: `claude --strict-mcp-config --mcp-config "${CHECK:?}/.mcp.json"`。`.mcp.json` をプロジェクトの設定として読むのではなく、渡した server だけを読み込む、別の経路になる（README の D2 の「プロジェクト単位の登録」そのものの確認にはならない）。使った回は、§6.1 にそう書く。
- ログ: `/mcp`、`claude mcp get probe`、`claude --debug=mcp`（`--debug-file <path>` で出力先を指定）。
- stdio の server には `CLAUDE_PROJECT_DIR` が渡る（ドキュメント。probe は値を記録する）。cwd はドキュメントに書かれていない。`command` と `args` の相対パスは、`.mcp.json` の場所ではなく、起動したフォルダを基準に解決される（ドキュメント）。
- `--safe-mode` は、MCP server を含む自分の設定をまとめて無効にするので、この確認には使えない（probe も読み込まれない）。

### 4.2 Codex（CLI）

1. 版を控える。

   ```sh
   codex --version
   ```

2. 確認用のフォルダへ移って、起動する。

   ```sh
   cd "${CHECK:?}" && codex
   ```

3. このフォルダを trust するかを聞かれたら、許可する（trust しないと、`.codex/config.toml` は読み込まれない。ドキュメント）。聞かれずに始まり、probe も起動されない場合は、trust の与え方が違う。そこで止めて、Codex のドキュメントで確かめる（user 側の設定を書き換えることになるので）。
4. `/mcp` と入力し、`probe` が出ているかを見る。
5. 終了して、要約を見る。`label` が `codex` のかたまりがあるか。

   ```sh
   "${PROBE:?}" summary "${LOGDIR:?}/codex.jsonl"
   ```

6. かたまりがない（`no such file` と出る）場合: ドキュメントは「thread の開始時に server を起動する」としている。TUI を開いただけでは起動されず、最初の発言が要るのかもしれない。**発言するとモデルを呼ぶ**（§1.1）。試すなら、もう一度起動して「`probe_ping` という tool を呼んで」と送り、ログを見る。

**`first message` が `server/discover` だった場合だけ**、設定ファイルを変種入りに置き換えて、2 から繰り返す。

```sh
cat > "${CHECK:?}/.codex/config.toml" <<EOF
[mcp_servers.probe]
command = "${PROBE:?}"
args = ["serve", "--log", "${LOGDIR:?}/codex.jsonl", "--label", "codex"]

[mcp_servers.probe-32022]
command = "${PROBE:?}"
args = ["serve", "--log", "${LOGDIR:?}/codex.jsonl", "--label", "codex 32022",
        "--discover-error-code", "-32022",
        "--discover-error-message", "unsupported protocol version",
        "--discover-error-data", '{"supported":["2025-11-25"],"requested":"2026-07-28"}']

[mcp_servers.probe-32603]
command = "${PROBE:?}"
args = ["serve", "--log", "${LOGDIR:?}/codex.jsonl", "--label", "codex 32603",
        "--discover-error-code", "-32603", "--discover-error-message", "Internal error"]
EOF
```

そのほか

- ログ: `/mcp`。ログのフォルダは `log_dir`（既定は `$CODEX_HOME/log`）。server の stderr がどこに出るかは書かれていない。
- server の項目に `cwd`、`env`、`env_vars`（親の環境から引き継ぐ変数の名前）がある。`env_vars` があるので、**既定では親の環境をすべては渡さない可能性がある**（推測）。`env names` と `PATH` の行で分かる。
- `cwd` の項目があるので、cwd が repo root にならない場合の回避策の候補になる（README §11-2）。
- `startup_timeout_sec` の既定は 10 秒。relay が 1Password の承認を待つ時間（README §6.2 の例は 120 秒）より短いので、M2 で扱いを決める（§10）。

### 4.3 Cursor（IDE）

1. 版を控える（メニューの Cursor > About Cursor）。
2. Cursor を起動し、File > Open Folder で、`CHECK` のフォルダ（§3.2 の `printf` の出力にあるパス）を開く（PATH の確認を兼ねるなら、起動のしかたも控える。§4.6）。フォルダの trust を聞かれたら、許可する。
3. 設定の MCP server の一覧を開く（ドキュメントでは、サイドバーの Customize から server を切り替える、とある。版によって場所の名前が違う）。`probe` と `probe-notype` が並んでいるはず。無効なら、2つとも有効にする。
4. tool の一覧（`probe_ping`）が出るか、エラーが出るかを見る。ログは、Output パネル（Cmd+Shift+U）で「MCP Logs」を選ぶ。
5. Cursor を終了して、要約を見る。`label` が `cursor` と `cursor notype` のかたまりがあるか。

   ```sh
   "${PROBE:?}" summary "${LOGDIR:?}/cursor.jsonl"
   ```

6. cursor-agent に進む前に、ログの名前を変える（Cursor の IDE の記録だけが入っている）。以後、IDE の要約は、この名前で見る。

   ```sh
   mv "${LOGDIR:?}/cursor.jsonl" "${LOGDIR:?}/cursor-ide.jsonl"
   "${PROBE:?}" summary "${LOGDIR:?}/cursor-ide.jsonl"
   ```

**`first message` が `server/discover` だった場合だけ**、設定ファイルを変種入りに置き換えて、2 から繰り返す（cursor-agent も同じファイルを読む）。

```sh
cat > "${CHECK:?}/.cursor/mcp.json" <<EOF
{
  "mcpServers": {
    "probe": {
      "type": "stdio",
      "command": "${PROBE:?}",
      "args": ["serve", "--log", "${LOGDIR:?}/cursor.jsonl", "--label", "cursor"]
    },
    "probe-notype": {
      "command": "${PROBE:?}",
      "args": ["serve", "--log", "${LOGDIR:?}/cursor.jsonl", "--label", "cursor notype"]
    },
    "probe-32022": {
      "type": "stdio",
      "command": "${PROBE:?}",
      "args": ["serve", "--log", "${LOGDIR:?}/cursor.jsonl", "--label", "cursor 32022",
               "--discover-error-code", "-32022",
               "--discover-error-message", "unsupported protocol version",
               "--discover-error-data", "{\"supported\":[\"2025-11-25\"],\"requested\":\"2026-07-28\"}"]
    },
    "probe-32603": {
      "type": "stdio",
      "command": "${PROBE:?}",
      "args": ["serve", "--log", "${LOGDIR:?}/cursor.jsonl", "--label", "cursor 32603",
               "--discover-error-code", "-32603", "--discover-error-message", "Internal error"]
    }
  }
}
EOF
```

そのほか

- `command`、`args`、`env` で `${workspaceFolder}`、`${env:NAME}`、`${userHome}` などが使える（ドキュメント）。cwd が repo root にならない場合は、`"args": ["github", "--root", "${workspaceFolder}"]` が回避策の候補になる（README §11-2）。
- server のプロセスをいつ起動するか（ウィンドウを開いたときか、有効にしたときか）、cwd、PATH、プロトコルバージョンは、ドキュメントに書かれていない。

### 4.4 cursor-agent（CLI）

コマンド名は、ドキュメントでは `agent`（§1.2 の注）。この Mac で `cursor-agent` という名前なら、読み替える。

1. 版を控える。

   ```sh
   agent --version
   ```

2. 確認用のフォルダへ移って、server の一覧を開く。

   ```sh
   cd "${CHECK:?}" && agent mcp list
   ```

   **対話メニューが開く。** 状態の一覧を見るだけでなく、server を有効にもできる画面なので、`probe` と `probe-notype` だけを見て（必要なら、この2つだけを有効にして）、ほかの server には触らずに閉じる。

3. tool の一覧を取る。新しい server の確認が出たら、許可する。`probe_ping` が出れば、接続できている。

   ```sh
   cd "${CHECK:?}" && agent mcp list-tools probe
   cd "${CHECK:?}" && agent mcp list-tools probe-notype
   ```

4. 要約を見る。`label` が `cursor` と `cursor notype` のかたまりがあるか（IDE の分は、§4.3 の 6 で別の名前にしてある）。

   ```sh
   "${PROBE:?}" summary "${LOGDIR:?}/cursor.jsonl"
   ```

5. かたまりがない（`no such file` と出る）場合は、`mcp list` と `mcp list-tools` が server を起動しないということ（ドキュメントに明記がない）。対話の `agent` を同じフォルダで起動して、プロンプトを送らずに MCP の状態を見て終了し、もう一度要約を見る。

### 4.5 サブフォルダと git worktree からの起動（cwd の確認。README §11-2）

`CHECK` で起動した結果が出た host について、起動するフォルダを変えて、`cwd` と `repo root from cwd` の行を比べる。

**サブフォルダ:** §4.1〜§4.4 と同じ手順で、起動する行だけを次のものに変える。握手の形ではなく cwd を見る回なので、Claude Code は環境変数を付けずに起動する（A〜D を済ませた後に行う）。

Claude Code:

```sh
cd "${CHECK:?}/sub/dir" && claude
```

Codex:

```sh
cd "${CHECK:?}/sub/dir" && codex
```

cursor-agent:

```sh
cd "${CHECK:?}/sub/dir" && agent mcp list-tools probe
```

Cursor（IDE）は、File > Open Folder で、確認用のプロジェクトの下の `sub/dir` を開く。

設定ファイルが見つかるか（probe が起動されるか）と、cwd がどこになるか（`check` か、その下の `sub/dir` か）を見る。要約は、host ごとのログ（§4.1〜§4.4 と同じ `summary` の行）で見る。host が、このフォルダを別のプロジェクトとして扱い、trust や承認をもう一度求めることがある（その記録も user 側に残る。§7）。

**git worktree:** `CHECK` には commit がなく、設定ファイルは追跡されていないので、ふつうの `git worktree add` はできず、できても設定ファイルは worktree に入らない。commit を作ると、コミットの署名の設定によっては 1Password の承認が出る。そのため、commit を作らずに worktree を作り（`--orphan`。git 2.42 以降）、設定ファイルは手で写す。worktree は `BASE` の下の `check-wt` に作る。

```sh
git -C "${CHECK:?}" worktree add --orphan -b probe-wt "${BASE:?}/check-wt"
cp "${CHECK:?}/.mcp.json" "${BASE:?}/check-wt/"
cp -R "${CHECK:?}/.codex" "${CHECK:?}/.cursor" "${BASE:?}/check-wt/"
ls -la "${BASE:?}/check-wt"
```

最後の行で、`.git` がフォルダではなくファイルとして出ていれば、worktree になっている。サブフォルダのときと同じように、起動する行だけを変える。

Claude Code:

```sh
cd "${BASE:?}/check-wt" && claude
```

Codex:

```sh
cd "${BASE:?}/check-wt" && codex
```

cursor-agent:

```sh
cd "${BASE:?}/check-wt" && agent mcp list-tools probe
```

Cursor（IDE）は、File > Open Folder で、`check-wt` のフォルダを開く。

- `--orphan` が使えない git なら、この変種は見送り、M4 で、すでに worktree のある実際のリポジトリで確かめる。
- 設定ファイルの中の probe とログのパスは絶対パスなので、写すだけで動く。label とログは `CHECK` のときと同じになるので、要約の `cwd` の行で見分ける。
- 見るのは、`cwd` と `repo root from cwd` が worktree のフォルダ（`check-wt`）になるか。実際の運用では、`.mcp.json` などはコミットされていて worktree にも入る。ここで手で写しているのは、確認用のフォルダに commit がないため。
- host は、worktree を別のプロジェクトとして扱い、trust や承認をもう一度求めるはず（Codex の `trust_level` は「project または worktree」ごと。ドキュメント）。

### 4.6 GUI からの起動（M4 の PATH の確認）

同じ設定のまま、host を GUI から起動して、`PATH` と `lookup` の行を、ターミナルからの起動と比べる。

- Cursor: Dock、Finder、Spotlight から起動して、`CHECK` のフォルダを開く（ターミナルの `cursor .` ではなく）。
- Claude Code: デスクトップアプリや IDE の拡張から、`CHECK` のフォルダのセッションを開く（`.mcp.json` をターミナルの CLI と同じように読むかは、ドキュメントに明記がない）。

見るのは次の点。

- `lookup op` と `lookup docker` が `(none)` で、括弧の中（README §5.1 のフォルダを補った場合）にパスが出ていれば、「GUI 経由の PATH は狭いが、補えば見つかる」ことになる（D20 の前提の確認）。
- `lookup git` が `/usr/bin/git` になるか（§5.1 の注意）。
- 生のログの `start.env` の `__CFBundleIdentifier` で、どのアプリから起動されたかが分かる。

## 5. 記録の読み方

```sh
"${PROBE:?}" summary "${LOGDIR:?}/claude-code.jsonl"
```

ログは host ごとに分かれている（`claude-code.jsonl`、`codex.jsonl`、`cursor.jsonl`、`cursor-ide.jsonl`）。

probe のプロセス1つにつき、1つのかたまりが出る。host が probe を何回起動したかは、かたまりの数で分かる。

```
run 38624@2026-11-27T10:22:38.132243Z
  label:                 claude-code
  client:                manual-client 0.0.1
  first message:         server/discover (_meta protocolVersion 2026-07-28)
  server/discover:       answered with error -32601; next: initialize (protocolVersion 2025-11-25)
  initialize:            requested 2025-11-25, answered 2025-11-25
  messages:              server/discover, initialize, notifications/initialized, tools/list
  cwd:                   /Users/<user>/mcp-host-probe-check/check
  repo root from cwd:    /Users/<user>/mcp-host-probe-check/check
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

| 行 | 読み方 | §6.2 のどの項目か |
|---|---|---|
| `client` | host が名乗った名前と版（`initialize` の `clientInfo`、または `_meta` の `clientInfo`） | 1 |
| `first message` | 最初に届いたメッセージ。`initialize (protocolVersion X)` なら従来の方式、`server/discover (_meta protocolVersion X)` なら 2026-07-28 の方式。`(none ...)` は、起動しただけで何も送らなかった。ほかのメソッド名なら、その名前を控える | 2、3 |
| `server/discover` | probe が返した error の code と、**その次に届いたメッセージ**。`next: initialize (...)` なら、host は `initialize` に戻った。`next: nothing` なら、戻らなかった（`exit` の行で、stdin を閉じたのか、signal で止めたのかを見る。別のかたまりが続いていれば、host は probe を起動し直している）。`the reply was not recorded` は、応答の記録がない場合: 応答を書いた直後に止められたか、stdout に書けなかった（後者は `exit` の行に `error: cannot write to stdout` と出る） | 4〜7 |
| `initialize` | host が要求した版と、probe が答えた版 | 3、4 |
| `messages` | 届いたメッセージの順番 | 2 |
| `cwd`、`repo root from cwd` | 起動時の cwd と、そこから上にたどって最初に `.git` があるフォルダ（`git rev-parse --show-toplevel` の近似。git は実行しない）。起動したプロジェクト（`check` または `check-wt` のフォルダ）と一致すれば、relay は cwd から repo root を求められる | 8〜10 |
| `PATH`、`lookup ...` | host が渡した PATH と、その PATH で各コマンドが見つかる場所。括弧の中は、README §5.1 のフォルダを末尾に補った場合の解決先（PATH のままの解決先と違うときだけ出る） | 11、12 |
| `stdio` | stdin、stdout、stderr の種類。stderr が `pipe` なら host が読んでいる、`file` ならログに落としている、など | 14 |
| `env values`、`env names` | 値を記録した環境変数と、host が渡した環境変数の名前の全部。host 固有の変数（プロジェクトのフォルダを指すものなど）が見つかったら、設定ファイルの `args` に `"--record-env", "<名前>"` を足して起動し直すと、値も記録される（§2.3 の条件を通るものだけ） | 13 |
| `exit` | 終了の理由（§2.2 の表）。`(no exit record ...)` は、SIGKILL で止められたか、まだ動いている | 14 |

生のログは1行1イベントの JSON（`event` が `start`、`recv`、`send`、`exit`）。項目の意味は `tools/mcp-host-probe/record.go` の型のコメントにある。`jq` があれば、`jq -c 'select(.event=="recv") | .message'` にログのファイルを渡すと、届いたメッセージだけに絞れる。

## 6. 結果を書く

### 6.1 実行の記録

host を起動するたびに、1行足す。Claude Code は、回（§4.1 の A〜D）と環境変数も書く。

| # | 日付 | host と版 | 起動したフォルダ、コマンド、環境変数 | 登録していた server | 要約の `run`（先頭の pid で足りる） | 聞かれたこと（trust、承認）、気づいたこと |
|---|---|---|---|---|---|---|
| 1 | | | | | | |
| 2 | | | | | | |
| 3 | | | | | | |

### 6.2 確かめる項目と、結果の欄

| # | 項目 | Claude Code | Codex | Cursor（IDE） | cursor-agent |
|---|---|---|---|---|---|
| 1 | host の版、`client` の行 | | | | |
| 2 | 最初のメッセージ（Claude Code は A〜D の回ごと） | | | | |
| 3 | 名乗るプロトコルバージョン（`initialize` の値、または `_meta` の値） | | | | |
| 4 | `server/discover` に `-32601` を返した後（`initialize` に戻るか。戻るときの版） | | | | |
| 5 | 同、`-32022`（対応する版の一覧つき） | | | | |
| 6 | 同、`-32603` | | | | |
| 7 | probe を何回起動するか。error の後に起動し直すか | | | | |
| 8 | cwd（確認用のプロジェクトの直下で起動したとき） | | | | |
| 9 | cwd（サブフォルダで起動したとき。設定が見つかるかも） | | | | |
| 10 | cwd（git worktree で起動したとき） | | | | |
| 11 | PATH と `lookup`（ターミナルから起動） | | | | |
| 12 | PATH と `lookup`（GUI から起動。M4） | | 対象外 | | 対象外 |
| 13 | 渡される環境変数（親の環境の全部か、一部か。host 固有の名前） | | | | |
| 14 | 終わり方（`exit` の行）、stderr の扱い（`stdio` の行） | | | | |
| 15 | §1.2 の「推測、記載なし」のうち、分かったこと（承認、trust、モデルの呼び出し、残ったもの） | | | | |
| 16 | Cursor だけ: `probe-notype`（`type` なし）も起動されたか | 対象外 | 対象外 | | |

2〜4 が D14 に必要な最小限。5〜7 は、2 が `server/discover` だった host だけ。**Claude Code は、2 の結果によらず、§4.1 の B の回（`v2` と `auto`）で 4〜7 を測る。**

### 6.3 結果を D14 にどう当てはめるか

| 結果 | 意味 |
|---|---|
| どの host も、どの設定でも、`initialize` を先に送る | D14 の当面の形（v1 は 2025-11-25 まで）のままでよい。host は `server/discover` を送らないので、relay が返す error は予防にとどまる。Claude Code は、§4.1 の B の回（`v2` と `auto`）でも `initialize` だったときに限り、こう言える |
| `server/discover` を先に送る host があり、error の後に `initialize` に戻る | 当面の形で成立する。relay が返す error code は、**すべての host が戻った code** から選ぶ（第一候補は `-32601`）。README の D14 に、host ごとの結果と選んだ code を書く |
| `server/discover` を先に送り、どの code でも戻らない host がある | 当面の形では、その host で動かない。ユーザーの判断が要る: relay か hub でヘッダを作る（調査メモ §4.3 の案2。「中継は中身を解釈しない」原則を改める）、その host を v1 の対象から外す、host 側の設定で従来の方式に固定する（Claude Code の `MCP_PROTOCOL_NEGOTIATION=legacy`。§4.1 の C の回で、効くかが分かる） |
| 新しい握手のメソッドが `server/discover` ではなかった | probe の変種は効かない。記録に残ったメソッド名を控え、probe にそのメソッドへの応答を足してから、測り直す |

## 7. 片付け

終わったら、次を自分で行う。**host の user 側の設定や状態に触れる操作は、エージェントに任せない。**

**1. host が user 側に残したもの（先に行う）**

フォルダを消す前でないとできない操作がある。host を起動したフォルダは、確認用のプロジェクト（`check`）、その下の `sub/dir`、worktree（`check-wt`）の3つまで。それぞれについて行う。

| host | すること | 戻せないもの、分からないもの |
|---|---|---|
| Claude Code | フォルダを消す前に、起動したフォルダごとに `cd <フォルダ>` して `claude mcp reset-project-choices`（承認の選択を戻す。ドキュメント） | フォルダの trust の記録（`~/.claude.json` の、そのパスの項目。レビューの指摘では `projects["<path>"].hasTrustDialogAccepted`）。消すなら自分で編集する。「新しい版を尋ねるのを 7 日間省く」状態（保存場所と消し方の記載なし。`probe` という server 名や、probe のパスに結び付いている可能性がある。M2 以降で relay を同じ host につなぐときに影響するかは分からないので、D の回の結果を控えておく）。セッションの履歴 |
| Codex | user 側の設定（`~/.codex/config.toml`）に、起動したフォルダの `projects."<path>"` の項目ができていれば、自分で消す（推測。`trust_level` は project または worktree ごとなので、3つのフォルダの分がありうる） | tool 一覧のキャッシュ、セッションの履歴、ログ（保存場所の記載なし） |
| Cursor（IDE） | フォルダを消す前に、設定の MCP server の一覧で、`probe` で始まる server をすべて無効にする。最近開いたフォルダの一覧から、確認用のフォルダを外す | 有効・無効の状態の保存場所と消し方（記載なし）。workspace ごとの状態 |
| cursor-agent | 承認済みの一覧から消す方法は、ドキュメントにない。`agent mcp disable <名前>` は、承認の取り消しではなく、「読み込まず、承認も求めない」状態にする操作（server 名ごと。`probe`、`probe-notype`、変種のそれぞれ）。フォルダごと消すなら、実行しなくてもよい | 承認済みの一覧の保存場所。IDE と状態を共有しているか |

**2. 自分で作ったもの（最後に消す）**

§6 に必要な行を写し終えてから、まとめのフォルダごと消す。worktree、ログ、設定ファイルは、すべてこの中にある。

```sh
cd "${HOME:?}"
printf '%s\n' "BASE=${BASE:?}"
rm -rf "${BASE:?}"
```

2行目で、消すフォルダのパスを確かめてから、3行目を実行する。`BASE` が空のときは、どちらの行もエラーで止まり、何も消えない。別のターミナルを開いていて変数が空になっている場合は、§3.2 の `BASE=` の行を実行し直す。

`bin/mcp-host-probe` は gitignore 済みで、残しても害はない。

§6.2 の 15 に、実際に残っていたもの（見つけた場所）を書いておくと、次に同じ確認をするときに、この節を直せる。

## 8. 道具そのものを確かめた結果（2026-11-27）

host は起動していない。次の方法で、probe 自体を確かめた。

| 確かめたこと | 方法 | 結果 |
|---|---|---|
| 応答と記録（`initialize` の版の選び方、`server/discover` の error、`ping`、`tools/list`、`tools/call`、不正な入力、通知に返さないこと、usage の誤りで stdout に何も出さないこと） | テストのプロセスの中で、pipe ごしに JSON-RPC を1行ずつ送る（`main_test.go`） | `scripts/dev.sh check`（Linux のコンテナ）と `scripts/test-darwin.sh`（macOS）の両方で通る |
| 値を記録しないこと | 環境変数、`initialize` の余分な項目、tool の引数、`_meta`、通知、JSON でない行に `github_pat_dummy...` を入れ、ログ、stdout、stderr のどこにも出ないことを確かめる | 同上 |
| `--record-env` の制限（§2.3） | 名前の規則（レビューが挙げた `GITHUB_PAT`、`GH_PAT`、`OP_SESSION_*`、`DATABASE_URL`、`PGPASS` を含む）と、値の規則（パスと短い語だけが通り、token の形、URL、長い文字列、`/` で始まるだけの文字列は通らない）を表で固定する | 同上 |
| 別プロセスとしての動作（cwd、PATH、環境変数の名前、`lookup`、stdio が pipe であること、SIGTERM / SIGINT / SIGHUP での終了、SIGKILL のときは exit の記録がないこと、**stdout の読み手が閉じた後は、理由を記録して終了コード 1 で終わること**） | テスト用バイナリ自身を probe として起動し直す（`process_test.go`。偽 upstream と同じやり方。テスト中に `go` を呼ばない）。環境変数は必要なものだけを渡す | 同上 |
| 独立した MCP client が probe と話せること、`server/discover` の error から `initialize` に戻ること | **MCP Go SDK v1.8.0 の client**（github-mcp-server v2.3.0 と同じ SDK）を、stdio で probe につなぐ（`TestSDKClient`）。この client は、既定で 2026-07-28 を使い、`server/discover` を先に送る | 下の表 |
| macOS 向けのバイナリ | `tools/mcp-host-probe/build-darwin.sh` で作った `bin/mcp-host-probe` に、手で作った入力を流し、`summary` を見る | 動く。本物の `op` は実行されない（PATH の先頭に置いた stub の `op` の呼び出しの記録は 0 件） |
| §3、§4、§7 のコードブロック（36 個） | 手順書からブロックを抜き出し、作業用の使い捨てのフォルダで、rc を読まない対話の zsh（`zsh -f -i`）と `bash` の両方に、文書の順番で流す。原文から変えたのは3点だけ: `REPO=` と `BASE=` の行のパスを作業用のものに差し替える。ビルドの行に `</dev/null` を足す（流し込んだ続きの行を、コンテナに読ませないため）。**host を起動する 16 個のブロックは、host のコマンド（`claude`、`codex`、`agent` と、その引数、環境変数）を、いまのフォルダを表示するだけのコマンドに置き換える**（host は起動しない）。host の代わりに、できた設定ファイルの `args` で probe を起動する | zsh と bash の両方で、変数が意図した値になり、設定ファイルが JSON と TOML として読め、その `args` で probe が起動して、host ごとのログに記録が残る。`git init`、`git worktree add --orphan`、`cp`、`mv`、`summary`、`rm -rf` も通り、最後に、まとめのフォルダが消える。host を起動する行は、`check`、`sub/dir`、`check-wt` のそれぞれに移動してから実行される |
| 同、変数を入れていないシェル | 変数を代入するブロックを除いて、同じブロックを、空のフォルダを cwd にした対話の zsh と対話の bash に流す | 変数を使う 41 行すべてがエラーで止まる。何も作られず、何も消えず、`git init` も走らず、host を起動する行は、移動で止まって host の位置まで進まない |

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

## 9. 確かめられないこと、残したこと

- **`server/discover` の成功の応答は作っていない。** probe は 2026-07-28 の server としては振る舞えないので、2026-07-28 のまま動く host が、その後にどんなリクエスト（リクエストごとの `_meta` の中身など）を送るかは見られない。D14 の判断（error を返したら戻るか）には要らない。host が戻らない場合に、ヘッダを作る案を検討する段階で足す。
- **stdout を読まれないまま応答がたまると、probe は書き込みで止まり、SIGTERM でも終わらない**（PR #5 のレビューでの実測。応答が約 64KB たまったとき）。この場合、`exit` の記録は出ず、止めるには SIGKILL が要る。stdout を読まない host は MCP の host として成り立たないので、直していない。
- 記録するのは stdio の側だけ。HTTP 側（hub と upstream）の挙動は対象外。
- `repo root from cwd` は、`.git` を探すだけの近似。`GIT_DIR` や `safe.directory` などの影響は見ない。
- host についての §1.2、§4、§7 の記述は、ドキュメントの要約と推測。実行した結果で直す。§4.5 の worktree の作り方は、使い捨てのフォルダで確かめた（§8）が、その worktree で host を起動してはいない。
- slapex の decision log 0053（Cursor の MCP 設定のパス）は、この作業では読んでいない。Cursor の手順を実行する前に見るとよい。

## 10. 結果が出たら反映する場所

この文書を作ったブランチでは、どれも変更していない。

- README §10 の D14（host ごとの結果、relay が返す error code、ヘッダを作るかどうか）、§11-2（cwd）、§11-3。
- README §5.1 の Cursor の例に `type: "stdio"` が要るか（§6.2 の 16）。
- `docs/manual-test.md` から、この文書へのリンク（CLAUDE.md は、手動の手順を `docs/manual-test.md` にまとめるとしている）。CLAUDE.md のレイアウトの説明に `tools/mcp-host-probe` を足す。
- Codex の `startup_timeout_sec`（既定 10 秒）と、relay が 1Password の承認を待つ時間の関係（M2 の設計で扱う）。
- Claude Code は、stdio の server の起動に 3 秒より長くかかると、新しい版での接続にならないことがある（PR #5 の再レビューが、公式ドキュメントの `/mcp` の Protocol の行の説明として挙げた。この文書の作者は原文を確かめていない）。relay は、hub の起動で 1Password の承認を待つので、最初の応答が 3 秒を超えうる。M2 の設計で、握手に答えるまでの時間を扱う。
- Claude Code の「新しい版を尋ねるのを 7 日間省く」挙動が relay にどう効くか（relay が error を返す設計だと、利用者の環境でこの状態になりうる。§4.1 の D の回の結果で判断する）。

## 11. 決めたことと理由

| 判断 | 理由 |
|---|---|
| 置き場所は `tools/mcp-host-probe/`。`cmd/` にも `internal/` にも置かない | `tools/` は開発用の道具の置き場（`tools/dev` が先にある）。`cmd/` に置くと、配布するコマンドに見える。全部を1つの `main` package にしたので、ほかの package から import できず、`mcp-repo-relay` のバイナリに入りようがない（`internal/` に置くと、depguard の規則を足さないと守れない） |
| 名前は `mcp-host-probe` | MCP host を調べる道具だと名前で分かり、`mcp-repo-relay` と取り違えない |
| ビルド用のスクリプトは `tools/mcp-host-probe/build-darwin.sh` | `scripts/build-darwin.sh` と同じ流儀（dev コンテナでクロスビルドし、`bin/` に出す）。`scripts/` に置かなかったのは、この作業では `scripts/` を変更しない取り決めだったため。`scripts/` に移すほうがよければ、後で移す |
| 標準ライブラリだけで、JSON-RPC を自前で読む。MCP Go SDK は使わない | 届いたものを SDK の解釈を通さずに記録するため。error code を自由に変えるため。README §11-3 の「relay の中継は自前」と同じ読み方になるので、relay が受け取るものをそのまま見られる。SDK は、テストで相手役の client として使う（依存は増えていない） |
| 環境変数は名前だけを記録し、値は決まった一覧と `--record-env` に限る | host がどんな変数を渡すかは分からず、token が入っていることがある。名前が分かれば、必要な値だけを後から足して取り直せる |
| `--record-env` は、名前（credential らしいものを拒否）と、値（パスか短い語だけを残す）の両方で絞る | 名前の規則だけでは、取りこぼしをなくせない（PR #5 のレビューで、`GITHUB_PAT`、`OP_SESSION_*`、`DATABASE_URL` などが通ると指摘された）。確かめたいのは、フォルダを指す変数と、切り替えの変数（`auto`、`v2` など）なので、その形の値だけを残せば足りる。迷う名前と値は記録しない |
| メッセージは、メソッド名、キーの名前、プロトコルの情報だけを記録する。`params` の本文は記録しない | 確かめたいのは握手の形で、本文ではない。tool の引数には、モデルが書いた任意の内容が入る |
| `--log` は絶対パスだけ。設定例でも probe を絶対パスで書く | cwd と PATH が確かめる対象なので、どちらにも頼らない（README §5.1 の「絶対パスを書かない」からの、意図した逸脱） |
| ログのフォルダは作らない（なければ失敗する） | パスの打ち間違いで、知らない場所にフォルダを作らないため（fail-loud） |
| `op`、`docker`、`git` は実行せず、PATH のフォルダのファイルの属性だけを見る | 本物の `op` を呼ばない（CLAUDE.md）。`git` を実行すると、cwd によっては host のプロジェクトに触れる |
| SIGPIPE を無視し、stdout に書けないときは、理由を記録して終了コード 1 で終わる | 無視しないと、Go のプログラムは、読み手のいない stdout への書き込みで SIGPIPE で終わり、記録にも stderr にも何も残らない（PR #5 のレビューでの実測）。host が先に stdout を閉じたことは、host の終わり方として知りたい情報 |
| `server/discover` には error だけを返す | D14 で確かめたいのは、error を返したときの反応。成功の応答は、仕様の原文に当たらずに SDK のソースだけから作ることになるので、必要になってから足す |
| `initialize` の版の選び方は github-mcp-server v2.3.0 に合わせる | relay は `initialize` を upstream に素通しするので、host が実際に受け取る応答と同じにしておく |
| 手順書は `docs/manual-test.md` に足さず、新しいファイルにする | この作業では `docs/manual-test.md` を変更しない取り決めだったため。内容も、道具の説明を含めて長い。`docs/manual-test.md` からリンクする（§10） |
| コードブロックにコメントを入れない。変数は `"${CHECK:?}"` の形で使う | 対話の zsh は、既定では `#` 以降をコメントとして扱わず、引数にする。行末にコメントのある代入は、変数が空のままになり、次の `git init` がこのリポジトリ自身に向かう（PR #5 の再レビューでの実測）。`:?` を付けておけば、変数が空のときは、その行が何も実行せずに止まる |
| 確認用のものは1つのフォルダの下に作り、ログは host ごとに分ける | 片付けが、そのフォルダを消すだけで済み、空のフォルダが残らない。Cursor の IDE と cursor-agent の記録を分けるためにログを移しても、ほかの host の記録が巻き込まれない |
| 手順は、ユーザー本人が実行する形で書く。host を起動する前に知っておくこと（§1）を先頭に置く | host の起動は、ユーザーのアカウントと user 側の状態に関わり、エージェントが代わりに行う操作ではない。何が残り、何が動くかを知らずに始めると、戻せないものが残る |
