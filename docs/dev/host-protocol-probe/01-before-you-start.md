# 1. host を起動する前に知っておくこと

## 1.1 どの host にも共通すること

- **確認用のフォルダで host を起動すると、probe だけでなく、自分の user 側の設定も一緒に読み込まれる。** user 側に登録してある MCP server、hook、plugin、connector は、確認用のフォルダでも動く。
  - Claude Code: user scope の MCP server は、この Mac のすべてのプロジェクトで有効。`~/.claude/settings.json` の hook と権限も、どのフォルダにも付いてくる。claude.ai のアカウントで sign-in していれば、connector も読み込まれる（以上はドキュメント）。plugin が新しいフォルダで読み込まれるかは書かれていない。
  - Codex: user 側の設定（`~/.codex/config.toml`）の MCP server も読み込まれるはず（推測）。
  - Cursor（IDE と cursor-agent）: global の `~/.cursor/mcp.json` も読み込まれる。cursor-agent は、親フォルダの設定も探す（ドキュメント）。
  - **本物の `op`（1Password の承認ダイアログ）やモデルに届きうるのは、この経路。** probe 自身は `op` も `docker` も `git` も実行しない（§2.3）。user 側に `op` を呼ぶ MCP server（`github-op-integrated` など）や hook を登録している場合は、host を起動した時点でそれが動く。始める前に、自分の user 側の MCP server と hook を見ておく。
- **user 側の MCP server を読み込ませずに起動する方法**（ドキュメントで確かめられたものだけ。hook は、どの方法でも止まらない）
  - Claude Code: `claude --strict-mcp-config --mcp-config <設定ファイル>`。`--mcp-config` は JSON のファイル（または JSON の文字列）を受け取り、`--strict-mcp-config` は、`.mcp.json`、`~/.claude.json`、plugin などに設定された server を読み込まず、`--mcp-config` で渡したものだけを読み込む（CLI reference）。確認用の `.mcp.json` をそのまま渡せば、probe だけになる。ただし、プロジェクトの設定として読む経路ではなくなる（§4.1 の「そのほか」）。**確認用の `.mcp.json` を渡すこの起動は、どのフォルダで実行しても probe を読み込むので、§4.1 の A、B、D、D2 の後に行う**（下の「Claude Code の順番の決まり」）。claude.ai の connector は、環境変数 `ENABLE_CLAUDEAI_MCP_SERVERS=false` で止められる（env-vars のページ。再レビューでの確認による）。`--safe-mode` は probe も止めてしまうので、使えない。
  - Codex: `-c`（`--config`）で設定の値を上書きでき、`mcp_servers.<名前>.enabled` で server を無効にできる（どちらもドキュメント）。2つを組み合わせて、user 側の server を起動のときだけ無効にできるはず（組み合わせは推測。試していない）。
  - Cursor（IDE）: 起動のしかたでは止められない（記載なし）。設定の一覧で、global の server を、確認の間だけ手で無効にする（切り替えがプロジェクトごとか、全体かは書かれていない）。
  - cursor-agent: 記載なし。`agent mcp disable <名前>` で無効にできるが、プロジェクトごとかどうかは書かれていない。
- **プロンプトを送らない。** 手順は、host を開き、MCP server の状態を見て、閉じるだけで済むように組んである（MCP の接続と tool の一覧までは、モデルなしで進むはず。推測。2026-12-06 の確認では、4つの host とも、プロンプトを送らずに握手まで進んだ。ただし Codex は、tool を呼ぶまで server を動かし続けないことがある。§6.2 の 7）。プロンプトを送ると、モデルを呼び、契約の利用枠か、API key の従量課金を使う。送るのは、手順が「任意」「モデルを呼ぶ」と書いている箇所（`tools/call` の確認、Codex で server が起動しない場合の最初の発言、§4.7 の手で止める回の 6 の「要求をきっかけに起動し直すか」、§4.7 の自分で終わる回の 7 の `--exit-on-tool-call`）だけで、送るかどうかは自分で決める。
- **プロンプトを送らなくても、モデルを使わないとは言い切れない。** host を開いただけで裏でモデルを使うことがないとは、どの host のドキュメントにも書かれていない。Claude Code のドキュメントには、待機中でも session recap と idle compaction が token を使うことがある、とある。開いたら、長く放置せずに閉じる。
- **Claude Code の判断は、runtime を指定した回で行う。** Claude Code は、stdio の server に新しい版を尋ねるのを 7 日間省くことがあり、この状態の消し方は公開されていない（§4.1）。一度この状態になると、何も設定しない起動は、元の条件では測り直せない。D14 の判断に使うのは、`MCP_SDK_GENERATION=v2` と `MCP_PROTOCOL_NEGOTIATION=auto` を付けた回（§4.1 の B）。何も設定しない回（A）は、初めての1回だけが参考になる。
- **host は、自分の user 側の状態を書き換える。** 承認や trust の選択、最近開いたフォルダ、セッションの履歴などが、確認用のフォルダのパスと一緒に残る。保存場所が公開されていないものがあり、**片付け（§7）をしても、完全には元に戻せないことがある。**
- **自分で作るもの**は、1つのフォルダ（§3.2 の `BASE`。例では `~/mcp-host-probe-check`）の下にまとまる: 確認用のプロジェクト（`check`）、その中の設定ファイル、worktree の変種を試すなら `check-wt`、ログ（`log`）。片付けは、このフォルダを消すだけ。このリポジトリ、slapex、E2E リポジトリには何も置かない（`bin/mcp-host-probe` は gitignore 済みの成果物）。
- **本物の `op`、token、E2E リポジトリ（`mcp-repo-relay-e2e`）は使わない。** 設定ファイルに `env` を書かず、`--record-env` に足す変数は §2.3 の2つだけにする（§4.7〜§4.9 で足すものはない。§4.9 の Claude Code の設定も、同じ2つ）。`op` に届きうるのは、上に書いた user 側の MCP server と hook の経路だけ。
- **signal を送るのは probe のプロセスだけ。** §4.7 の手で止める回では、ターミナルから probe に signal を送って止める。§4.7 の止める行は、その pid のコマンドラインが probe 本体（probe の絶対パスと ` serve ` で始まる）のときだけ signal を送り、そうでなければ何も送らない形にしてある。host、user 側のほかの MCP server、ほかのプロセスには送らない。フラグの回（§4.7 の自分で終わる回、§4.8、§4.9）では、probe に signal を送らない（host の動きを見る回なので）。送るのは、host を閉じても残った probe を片付けるときだけ（§7）。

**所要の見込み**（書いた時点では誰も実行していなかったので、見込み。最小限の回と続きの回は、やり直しを含めて、2026-12-06 の 10:53〜14:15 UTC に行った（§6.1）。表の時間は直していない）

回は4つに分かれる。行う順は、最小限、続き、フラグの回、全部（全部とフラグの回は、どちらか、または両方を省いてもよい）。M2 の設計に効く順は、C1 と C2（最小限）、C8（続きとフラグの回。設計メモの B2 の材料）、C3（フラグの回。B1 の材料）。C1〜C8 と手順の対応は、§1 の前の表。

| 回 | 中身 | host を起動する回数 | 時間 |
|---|---|---|---|
| 最小限（D14 に必要な分。C1、C2。C5 と C6 も同じ記録から読める） | Claude Code の A と B、Codex、Cursor の IDE、cursor-agent を1回ずつ。C6 は、§5 の「環境の値を見る」で記録を読むだけ | 5 回ほど | 準備を含めて 30〜45 分 |
| 続き（C8、C4。最小限の後に、同じ準備のまま） | Claude Code の D（B の直後に行い、そのセッションの中で §4.7 の手で止める回）と D2。Codex と Cursor の IDE を開き直して §4.7 の手で止める回（その host の最小限の回が済んでから。最小限の回のセッションには組み込まない） | 4〜5 回（Codex は、SIGKILL を試すために開き直すことがある） | 20〜30 分。起動し直す host があれば（止めるのが最大 5 回になる）40 分ほど |
| フラグの回（C8 の自分で終わる形、C3、C7 の linger。続きの後に。Claude Code は D2 の後） | §3.5 で設定ファイルを保存してから、Claude Code、Codex、Cursor の IDE のそれぞれで、§4.7 の自分で終わる回（C8）、§4.9（C3）、§4.8 の (0) ふつうの閉じ方（C7）を1回ずつ。Codex は §4.9 を2回（`startup_timeout_sec` のありとなし）。終えたら §3.5 で戻す。任意: §4.7 の自分で終わる回の 7（`--exit-on-tool-call`。モデルを呼ぶ）、cursor-agent での §4.9 | 10 回 | 1 時間半ほど（待つ時間が長い。§4.9 は1回に約 3 分、§4.7 は最大で 30 秒の5回と、その後の 2 分、§4.8 は1回に 70 秒） |
| 全部 | 上に加えて、Claude Code の C と、`CHECK` での `claude mcp list`（どちらも D2 の後）、Codex と Cursor の変種の回（`server/discover` を送る場合だけ）、サブフォルダと worktree からの起動（host ごとに 2 回）、閉じ方の変種（§4.8 の (1)、(2)。linger の設定で。host ごとに 2 回）、GUI からの起動（2 回）、対話の cursor-agent での §4.7 の手で止める回（任意） | 25 回前後 | 3 時間ほど |

最小限の回だけで止めてもよい。cwd の変種（§4.5）と GUI からの起動（§4.6）は、M4 で改めて行ってもよい。

**注（2026-12-24）:** M4 では、この手順書の残りの回（フラグの回、全部の回。サブフォルダと worktree を含む）を行わなかった（README §10 の D109）。GUI からの起動は、S3 で、Dock から開いた Cursor だけを、この手順書とは別の形で見た（[results/m4.md](results/m4.md) の §10.3）。§6 の「未測定」の欄は、そのまま残す。

**最小限の回を、いま始める場合の条件**（続きの回を後日に回す場合も、この3つを守る）

1. **§4.7（probe を止める手順）を、最小限の回のセッションに組み込まない。** §4.7 は続きの回（手で止める回）とフラグの回（自分で終わる回）で、その host の最小限の回（変種の回を含む）が済んでから行う。
2. **B の後は、D まで、probe を読み込む形で Claude Code を起動しない。** 当たるのは、下の「probe を読み込む Claude Code の起動」の全部（ほかの host の回は、挟んでよい）。
3. **続きの回は、B から 7 日以内に、Claude Code の D から始める。**

**probe を読み込む Claude Code の起動**（この文書では、probe の設定は、確認用のフォルダの `.mcp.json`（project の設定）にだけ置き、user 側の設定には足さない。§3.3）:

- `CHECK` で起動する（`cd "${CHECK:?}" && claude` の形。環境変数の有無によらない。フラグの回（§4.7 の自分で終わる回、§4.8、§4.9）の起動も含む）。
- `CHECK` の下のフォルダ（§4.5 の `sub/dir`）と、`check-wt`（§4.5 の worktree。`.mcp.json` を写してある）で起動する。
- `CHECK`、その下、`check-wt` で実行する `claude mcp list` と `claude mcp get`。
- `--strict-mcp-config --mcp-config` に、確認用の `.mcp.json` を渡す起動（どのフォルダで実行しても、probe を読み込む）。
- GUI（デスクトップアプリ、IDE の拡張。§4.6）から、`CHECK`、その下、`check-wt` を開く起動。

`CHECK` と関係のないフォルダでの、ふだんの Claude Code の使用（このリポジトリでの作業を含む）は、この決まりの外。そこでは probe の設定を読まない（probe は project の設定にだけあるため。`claude mcp list` と `claude mcp get` も、ほかのフォルダで実行すれば、probe を読み込まない見込み）。**ただし、この線引きは、「省く」状態が server ごと（probe の server ごと）に持たれる、という見立てに立つ【推測。確かめていない】。** ドキュメントの例は「尋ねられた server が終了したとき」で、状態の持ち方と保存場所は書かれていない（§4.1）。気になるなら、続きの回の D を、B と同じ日に、間を空けずに行えば（その間、Claude Code をほかで使わない）、この推測に頼らずに済む。逆に、この状態が server ごとではなく host 全体に持たれるなら（確かめていない推測）、probe が終わること（§4.7 の手で止める回と、フラグの回で自分から終わること）が、ふだんの Claude Code で使う自分の stdio の server にも効きうる（最大 7 日、新しい版を尋ねないだけで、従来の握手で動く見込み）。

**Claude Code の順番の決まり: A、B、D、D2 の間には、probe を読み込む Claude Code の起動（上の一覧）を、ほかに挟まない。それ以外の、probe を読み込む起動（C、§4.5、§4.6、§4.8、フラグの回（§4.7 の自分で終わる回、§4.9）、`claude mcp list` など）は、D2 の後に行う。** 理由: ドキュメントは「新しい版を尋ねるのを 7 日間省く」きっかけの例に、尋ねられた server が終了したときを挙げている。`claude mcp list` のように、server に接続して確かめてから終わらせる起動は、これに当たりうる。D が比べる相手は B なので、間に別の起動が入ると、どの回で省かれたのかを区別できず、測り直しに 7 日かかる（§4.1）。

**7 日を過ぎたとき、または順番を誤ったとき:** 変種入りの設定のまま、B をもう一度行い、その直後に D を行う（その後に D2）。この戻り方は、`MCP_PROTOCOL_NEGOTIATION=auto` が「省く」状態を越えて新しい版を尋ね直す、というドキュメントの読み（§4.1 の「更新した server に早く尋ね直させたいときは `auto`」）に頼っていて、**確かめていない**。B をやり直しても、`first message` が前の B と違う（`server/discover` から始まらない）なら、この戻り方は効かなかったと書く。

## 1.2 host ごとの一覧

「ドキュメント」の列は、2026-11-27 に公式ドキュメントを取得して、本文への問い合わせで確かめたこと（全文を一字ずつ読んではいない。mcp のページは長く、取得できたのは途中まで）。「推測、記載なし」の列は、書かれていないことと、それを補った見込み。host のバイナリは、この文書を書くときにも、レビューのときにも、一度も起動していない。

（2026-12-06）最小限の回と続きの回で分かったことを、「推測、記載なし」の列に「**分かった（2026-12-06）:**」として足した。版は §6.2 の 1。ほかの見込みは、確かめていないまま。

**Claude Code（CLI）** — 出典: <https://code.claude.com/docs/en/mcp>、<https://code.claude.com/docs/en/debug-your-config>、<https://code.claude.com/docs/en/settings>、<https://code.claude.com/docs/en/costs>

| | ドキュメントで確かめたこと | 推測、または記載がないこと |
|---|---|---|
| プロジェクトに置くもの | 確認用のプロジェクトの `.mcp.json`（自分で作る） | |
| host の user 側に残るもの | `~/.claude.json` が「trust の決定などの、プロジェクトごとの状態」を持つ。stdio の server に新しい版を尋ねるのを 7 日間省くことがある、という状態がある（§4.1） | project server の承認の選択の保存場所。trust は `~/.claude.json` の `projects["<path>"].hasTrustDialogAccepted` で表される（PR #5 のレビューの指摘。この文書の作者は確かめていない）。「7 日間省く」状態の保存場所と消し方。セッションの履歴が user 側に残る（推測）。**分かった（2026-12-06）:** 2.1.337 では、B の後にも、運転中に server を止めた後にも、次の起動で「省く」状態にならなかった（§6.2 の 2。保存場所と消し方は分からないまま） |
| 承認、trust | 対話セッションは、project の server を使う前に承認を求める。`claude mcp list` は、承認前の project server には接続せず `⏸ Pending approval (run claude to approve)` と表示し、承認済みの server には接続して health を確かめる。`claude -p` は、承認を求めずに project の server を読み込む。`.claude/settings.local.json` の `enabledMcpjsonServers` での事前の承認は、trust 済みのフォルダでだけ効く | 承認の画面の選択肢の文言。新しいフォルダで出る trust の確認の文言。**分かった（2026-12-06）:** 新しいフォルダで、trust と project server の承認の両方を聞かれた（文言は控えていない） |
| モデル、課金 | 待機中でも session recap と idle compaction が token を使うことがある。`claude -p "<プロンプト>"` はプロンプトを送る | 起動して `/mcp` を見て終了するだけなら、ほとんど使わない（推測）。`claude mcp list` はモデルを呼ばない（推測）。**分かった（2026-12-06）:** プロンプトを送らずに、握手と `tools/list` まで進んだ（裏でモデルを使ったかは分からない） |
| 片付け | `claude mcp reset-project-choices` で承認の選択を戻せる（次の起動で、すべての project server についてもう一度聞かれる） | trust の記録と「7 日間省く」状態の消し方 |

**Codex（CLI）** — 出典: <https://developers.openai.com/codex/mcp>（転送先 <https://learn.chatgpt.com/docs/extend/mcp?surface=cli>）、config reference

| | ドキュメントで確かめたこと | 推測、または記載がないこと |
|---|---|---|
| プロジェクトに置くもの | 確認用のプロジェクトの `.codex/config.toml`（自分で作る） | |
| host の user 側に残るもの | user 側の設定に `projects.<path>.trust_level`（`trusted` / `untrusted`）というキーがあり、「project または worktree」ごとに付く。tool 一覧のキャッシュがある。ログのフォルダは `log_dir`（既定は `$CODEX_HOME/log`） | trust を選ぶと、Codex が `~/.codex/config.toml` に書き込む（推測）。キャッシュの保存場所。セッションの履歴（推測） |
| 承認、trust | project の `.codex/` の設定は、trust した project でだけ読み込まれる。tool の呼び出しには承認の設定（`default_tools_approval_mode`）がある | trust の与え方（初回の起動時に聞かれる、は推測）。server 単位の承認は書かれていない。**分かった（2026-12-06）:** 初めての起動で、trust と server の承認を聞かれた |
| モデル、課金 | 使える tool 一覧のキャッシュがなければ、「thread の開始時」に server を起動する | TUI を開いただけで server が起動するのか、最初の発言（モデルを呼ぶ）が要るのかは分からない。`codex mcp list` が server を起動するかも書かれていない。**分かった（2026-12-06）:** TUI を開いただけで server が起動した。ただし、起動のしかたが2通り見えた（きっかけは分からない）: 開いてから閉じるまで動かし続ける形と、tool の一覧を取るためだけに短く起動して閉じ（`/mcp` は「not started (1 tool)」）、tool を呼んだときに、その server だけを起動して動かし続ける形（§6.2 の 7 の注）。`codex mcp list` は試していない |
| 片付け | | user 側の設定の `projects."<path>"` の項目を自分で消す（推測） |

**Cursor（IDE）** — 出典: <https://cursor.com/docs/context/mcp>

| | ドキュメントで確かめたこと | 推測、または記載がないこと |
|---|---|---|
| プロジェクトに置くもの | 確認用のプロジェクトの `.cursor/mcp.json`（自分で作る） | |
| host の user 側に残るもの | | server の有効・無効の保存場所。最近開いたフォルダの履歴、workspace ごとの状態（推測） |
| 承認、trust | 設定で server ごとに有効・無効を切り替える。無効の server は読み込まれない。tool の呼び出しは、既定で毎回承認を求める | 追加した直後に有効になっているか。フォルダを開いたときに trust の確認が出るか。**分かった（2026-12-06）:** 段 1 の試みは3回（§6.1 の 5、9、10）。1回目（Agents のウィンドウで開いた）は起動 0 回で、MCP の状態は見ていない。2回目（`check` の1つ上のフォルダを開いた）は、trust を許可したが、一覧に probe が出ず、起動 0 回。3回目（エディタのウィンドウで `check` を開いた）は、trust を許可し、一覧で server を自分で有効にして、起動された（エディタのウィンドウで開く。§4.3） |
| モデル、課金 | | server を有効にして tool の一覧が出るところまでは、モデルを呼ばない（推測）。**分かった（2026-12-06）:** プロンプトを送らずに、握手まで進んだ（裏でモデルを使ったかは分からない）。フォルダを開いたときに server を起動する（段 2 の回では、各 server を2回）。運転中に終わった server は、300 秒後に自動で起動し直した（§6.2 の 17、18） |
| 片付け | | `probe` で始まる server を無効にしてからフォルダを消す。有効・無効の状態そのものの消し方は書かれていない |

**cursor-agent（CLI）** — 出典: <https://cursor.com/docs/cli/mcp>、<https://cursor.com/docs/cli/reference/permissions>

| | ドキュメントで確かめたこと | 推測、または記載がないこと |
|---|---|---|
| プロジェクトに置くもの | IDE と同じ `.cursor/mcp.json` | |
| host の user 側に残るもの | `mcp enable <name>` は、server を「ローカルの承認済みの一覧」に足す。tool の許可は `<project>/.cursor/cli.json` か `~/.cursor/cli-config.json` に書く | 承認済みの一覧の保存場所 |
| 承認、trust | 新しい server には確認が出る。`--approve-mcps` で確認を省ける。`mcp list` は対話メニューで、状態を見るだけでなく、server を有効にもできる。`mcp disable <name>` は、その server を「読み込まず、承認も求めない」状態にする | `mcp disable` が承認を取り消すのか、無効の印を足すだけなのか（ドキュメントの書き方は後者）。承認を取り消す方法 |
| モデル、課金 | | `mcp list` と `mcp list-tools` はモデルを呼ばない（推測）。server を起動するかどうかも明記はない。**分かった（2026-12-06）:** `mcp list` は server を起動しなかった。`mcp list-tools <名前>` は、承認の前は「has not been approved」で失敗し（終了コード 1）、server を起動しなかった。対話の `cursor-agent` で trust を許可した後は、プロンプトを送らずに、両方の server が起動された |
| 片付け | | 承認済みの一覧から消す方法は書かれていない。`mcp disable` は server 名ごと（`probe`、`probe-notype`、変種のそれぞれ） |

コマンド名は、ドキュメントでは `agent`。README と `progress.md` は `cursor-agent` と書いている。この Mac でどちらの名前で入っているかは、実行するときに確かめる（2026-12-06 の確認は `cursor-agent` で行った）。

## 1.3 最小限の回と続きの回を、スクリプトで進める

`scripts/manual/host-probe/run.sh` が、最小限の回（段 1）と続きの回（段 2）を、この文書の手順のとおりに1歩ずつ進める。手順と理由は、この文書が正。フラグの回と全部の回は、スクリプトにない（この文書のとおり、手で行う）。スクリプトがターミナルに出す案内は日本語、報告（下の `report-1.txt` と `report-2.txt`）は英語（ユーザーの依頼による、リポジトリの「スクリプトの出力は英語」の例外）。

スクリプトは、main の checkout から実行する。消すことのある worktree からは実行しない（設定ファイルが、その checkout の `bin/mcp-host-probe` の絶対パスを持ち、段 2 と片付けもそれを使うため）。

- **段 1:** 自分のターミナルで `scripts/manual/host-probe/run.sh stage1`。§1.1 の注意を出して続けるかを聞き、準備（§3）をして、§4.1 の A と B、§4.2、§4.3、§4.4 を、この順に行う。変種の回（§4.2、§4.3）は、記録の `first message` が `server/discover` のときだけ、スクリプトが案内する。host を起動する前に、画面ですることを出す。Cursor（IDE）は、開くフォルダとすることを出して、Enter を待つ。B の後に、D の期限（B から 7 日）を出す。
- **段 2:** `run.sh stage2`。Claude Code の D（その中で §4.7 の手で止める回）、D2、Codex と Cursor（IDE）の手で止める回。止める操作は、host を開いたまま、2つ目のターミナルで `run.sh stop` を実行して行う（Cursor（IDE）は、同じターミナルで続く）。B から 7 日を過ぎた、または B の後に probe を読み込む Claude Code の起動が記録にあるときは、§1.1 の戻り方（B をもう一度、その直後に D）を案内する。
- 済んだ回は `BASE` の下に記録し、途中で止めても、同じコマンドで続きから進める。A は、起動した時点で済んだものとし、やり直さない。同じ `BASE` の段 1、段 2、片付けは、同時に1つだけ動く（2つ目のターミナルでは、何も起動せずに止まる）。`run.sh stop` は、段 2 が対象の host を起動した後でだけ使える。
- Cursor（IDE）の回で probe が一度も起動しなかった（起動 0 回）ときは、その場でやり直すかを聞き、やり直さなかった回は、段 1 の後に `run.sh stage1` をもう一度実行すると、やり直すかを聞いて、Cursor（IDE）の回（と、結果に応じて変種の回）だけを行う（1回目の記録は報告に「前の試み」として残り、cursor-agent の記録は先に `cursor-agent.jsonl` に分ける）。段 2 が先に済んでいたら、その後に `run.sh stage2` で、Cursor（IDE）の止める回だけを行う。Codex と Cursor（IDE）の止める回で、一度も止めないまま host が閉じられたとき（2つ目のターミナルで「済みました」と出る前に閉じた、など）も、その場でやり直すかを聞き、後から `run.sh stage2`（段 2 の後でも）でやり直せる。Claude Code の回（D、D2、B のやり直し）は、この口ではやり直さない。
- signal を送るのは、この `BASE` の probe（probe の絶対パスと、`--log` がこの `BASE` のログのフォルダにあるもの）で、止める対象の label のものだけ。host を起動する前から動いていた probe（前の回の残り）は、止める相手にせず、画面と報告に出す。止める回数の上限（5 回）は、host を開き直しても、その回の全体で数える。
- host は、ターミナルの環境をそのまま受け取る（足すのは、その回の変数だけ）。host の起動の形は §4 と同じ `cd "${CHECK:?}" && [変数] host`。stdin と stdout が端末でなければ、何も起動しない。
- 報告は `bin/manual/host-probe/report-1.txt` と `report-2.txt`（gitignore 済み）。`summary` の行と、画面で見たこと（選んで答える）を、§6.2 の項目ごとに並べる。ユーザー名、`HOME`、`TMPDIR` のランダムな部分は伏せる。結論（設計メモ §10.3 のどの場合か）は書かない。
- 片付けは `run.sh cleanup`（§7）。残った probe の確認と、`BASE` を消す前の確認。host の user 側の状態は、§7 の案内を出すだけで、スクリプトは触らない。
- `sim.py` は、模擬の host（`simhost.sh`）で、スクリプトそのものを確かめる（本物の host は起動しない）。host が何を見せ、何を送るかは、本物で行うまで分からない（最小限の回と続きの回は、2026-12-06 に本物の host で行った。§6）。
