# MCP host の挙動を確かめる（mcp-host-probe）

各 MCP host（Claude Code、Codex、Cursor の IDE と cursor-agent）が、プロジェクト単位の stdio の MCP server をどう起動し、最初に何を送るかを、記録して確かめるための道具と手順。`server/discover` を扱う PR（stdio の中継。設計メモの Q3）の前に行う（README §10 の D14。前の版は「M2（relay）の設計の前に行う」。D54 で改めた。§12 の M2）。ただし、M2 の設計メモは、ユーザーの決定（2026-12-04）で、この確認を待たずに書かれた。確認の結果で埋める箇所（C1〜C8）と、この文書の手順との対応は、§1 の前の「M2 の設計メモの C1〜C8 との対応」にある。

- **手順（§3、§4、§7）は、ユーザー本人が自分の手で実行する前提で書いてある。** エージェントは host を起動しない。host の起動は、ユーザーのアカウント、承認、host 自身による user 側の状態の書き換えを伴うため（§1）。
- **最小限の回と続きの回は、2026-12-06 に、ユーザーが本物の host で行った**（結果は §6。§1.2 と §4 の「分かった」の記述も、その結果）。**フラグの回と全部の回は、まだ誰も実行していない。** 道具（`mcp-host-probe`）は、自動テストと、手で作った入力で確かめてある（§8）。host についてのほかの記述は、公式ドキュメントの要約と推測で、実行した結果で直す。
- 始める前に §1 を読む。host を起動すると何が残り、何が動くかをまとめてある。**特に、§1.1 の「最小限の回を、いま始める場合の条件」と「Claude Code の順番の決まり」**（守らないと、Claude Code の測り直しに 7 日かかりうる）。
- **フラグの回（§4.7 の「自分で終わる回」、§4.8、§4.9。probe のフラグ `--exit-after`、`--exit-on-tool-call`、`--initialize-delay`、`--linger` を使う回）の注意。** 詳しくは各節。
  - Claude Code の順番の決まり（§1.1）は、フラグの回にも当てはまる。Claude Code のフラグの回は、どれも D2 の後に行う。
  - `--exit-max` の数（自分から終わった回数）は、ログと label ごとに残る。フラグの回は、確認ごとに専用のログと label を使う形にしてある。やり直すときは、ログの名前を変える（§4.7）。
  - `--linger` を付けた probe（§4.8）は、host が止めても最大 60 秒残る。`pgrep` での確認と片付け（§7）は、待ってから行う。linger 中の probe には、自分で SIGTERM を送らない（記録されるだけで止まらず、host の動きの記録と混ざる）。
  - `summary` に、`HOME`、`TMPDIR`、`CLAUDE_PROJECT_DIR` の値が出る（`cwd` と `PATH` の行と同じく、ユーザー名を含む）。結果の欄に写すときと、人に見せるときは伏せる（§5）。
  - `--exit-on-tool-call` の error の形と、`--exit-code` の既定（3）は、まだ merge されていない relay の設計メモ（PR #37）の案に合わせてある（PR #39）。メモが変わると、ずれうる。

| 確かめること | 出どころ | 記録のどこを見るか（§5） |
|---|---|---|
| 最初に送るメッセージ（`initialize` か `server/discover` か）、名乗るプロトコルバージョン、`server/discover` に「未対応」の error を返したときの反応 | README §10 の D14、§11-3 | `first message`、`server/discover`、`initialize` の行 |
| 起動時の cwd が repo root（または worktree root）になるか | README §11-2、§12 の M4 | `cwd`、`repo root from cwd` の行 |
| GUI 経由で起動した host が渡す PATH で、`op`、`docker`、`git` が見つかるか。README §5.1 のフォルダを補えば見つかるか | README §5.1、§10 の D20、§12 の M4 | `PATH`、`lookup ...` の行 |

§11-2（cwd）と M4 の PATH の確認は、同じ道具と同じ手順でできる。D14 のために host を起動したときに、cwd と PATH の行も一緒に記録に残る。M4 では、GUI からの起動（§4.6）を足すだけでよい。

### M2 の設計メモの C1〜C8 との対応

M2 の relay の設計メモ `docs/design/m2-relay.md`（PR #37。この節を書いた 2026-12-04 の時点では、まだ main にない）は、2026-12-04 のユーザーの決定で、この確認を待たずに書かれた。確認の結果で埋める箇所を、メモの §0.8 で C1〜C8 にまとめている（場合分けはメモの §10、C8 と B2 の関係はメモの §8 と §14）。下の表は、各 C を、この文書のどの手順で確かめ、§6.2 のどの欄に書くかの対応。「確かめること」は、メモの §0.8 の文言による。メモの B1、B2、B6 などは、ユーザーの判断がまだなので、この文書では「材料」とだけ書く。

| C | 確かめること（メモの §0.8） | 手順 | 結果の欄（§6.2） | 回（§1.1） | この手順で分かること、分からないこと |
|---|---|---|---|---|---|
| C1 | 最初のメッセージ（`initialize` か `server/discover` か）と、error の後に `initialize` に戻るか、どの code で | §4.1 の A と B、§4.2〜§4.4（`first message` が `server/discover` なら、変種の回） | 2〜6 | 最小限 | 分かる。relay が `server/discover` に返す code（メモの §10.2 の仮の値は `-32601`）を決める材料。新しい握手のメソッドが `server/discover` でなければ、probe の変種は効かない（§6.3 の最後の行） |
| C2 | どの code でも戻らない host があるか | C1 と同じ回 | 4〜7 | 最小限 | 試す code（`-32601`、`-32022`、`-32603`）の範囲で分かる。戻らない host があれば、メモの §10.3 の場合 4（ユーザーの判断） |
| C3 | host が起動の待ちをどこで打ち切るか | §4.9（`--initialize-delay`） | 20 | フラグの回 | 分かる: host が `initialize` の応答を何秒待つか、どう打ち切るか（stdin を閉じる、signal、SIGKILL、取り消しの通知だけ）、打ち切った後に起動し直すか。遅らせる時間は、150 秒（relay の最悪の起動、約 140 秒より長い）と 4 秒。Codex は `startup_timeout_sec` を足した回も行う（キーの位置は確かめていない。§4.9）。Codex の既定（10 秒）はドキュメントで分かっていて、メモは、その案内を確認を待たずに書ける部分としている。probe は `initialize` の要求が届いた時刻から数える（§9）。メモの B1 の材料 |
| C4 | Claude Code の「新しい版を尋ねるのを 7 日間省く」が relay に効くか | §4.1 の D（B の直後）と D2（§4.7 の後） | 2（D と D2） | 続き | D で、B の回（error を返し、ふつうに閉じた）の後に省かれるかが分かる（error と閉じたことのどちらが原因かは区別できない）。D2 で、運転中に server が終わった後に省かれるかが分かる（relay がメモの §8 の場面で終わると、これに当たる）。状態の保存場所と消し方は分からない |
| C5 | Cursor に `type: "stdio"` が要るか | §3.3 の `probe` と `probe-notype`、§4.3、§4.4 | 16 | 最小限 | 分かる |
| C6 | host が渡す環境（Codex の `env_vars` など）。PATH が狭いか | 最小限の回の記録を、§5 の「環境の値を見る」で読む。GUI からの起動は §4.6 | 11、13、21。GUI は 12 | 最小限（記録を読むだけ。host を起動し直さない）。GUI は全部 | 分かる。`HOME`、`TMPDIR`、`XDG_STATE_HOME` の値で、state dir と socket の置き場所（メモの §4.3、§4.4）が host ごとに変わるかを見る（メモの §10.4、§16）。値は `summary` の `env HOME:` などの行に出る（ユーザー名を含むので、写すときは伏せる） |
| C7 | host が relay を止める手順（stdin を閉じるか、signal か）と stderr の扱い | どの回でも、要約の `exit` と `stdio` の行。最初の動きの後の動きと、閉じ方を変えるのは §4.8（`--linger`） | 14、19 | 最初の動きは最小限。ふつうの閉じ方での、その後の動きはフラグの回。閉じ方の変種は全部 | host の最初の動き（stdin を閉じたか、どの signal か）と、stderr が pipe かは分かる。`--linger` で、その後に host が送るもの（signal、stdin を閉じる）とその時刻、SIGKILL に進むか（250 ms の幅で）が、60 秒まで分かる。60 秒より長く待つ host は「60 秒以上」としか分からない。host が先に終わって probe だけが残ったのか、host が待ったのかは、要約からは区別できない（§4.8 の 5 で、host の側を見る） |
| C8 | 運転中に server（relay）が自分で終わったとき、host がそれを自動で起動し直すか（何回、どの間隔で。利用者の操作が要るか） | §4.7（手で止める回と、自分で終わる回） | 17、18、22、23 | 手で止めるのは続き。自分で終わるのはフラグの回 | 手で止める回で、SIGTERM（終了コード 0）と SIGKILL への反応が分かる。自分で終わる回（`--exit-after`）で、メモの relay の終了コード 3（メモの §8、§9.2。B2 は 2026-12-05 に K1 に決まった。メモの §14）への反応と、起動し直しの回数と間隔（要約の `previous run:` の行）が分かる。任意の `--exit-on-tool-call`（モデルを呼ぶ）で、要求に error を返してから終わる場面（メモの §8 の場面に近い）も見られる。終了コード 1、2 は試さない（§4.7）。メモの B2 の決定（K1）に添えた限定（host が起動し直すたびに承認が足されうる。メモの §14.1）の材料 |

この節を足す前の手順で足りなかったのは、C8（運転中に probe を止める手順がなかった。§6.2 の 7 は、error の後に起動し直すかだけを見る）、C6 の値の読み方、C7 の閉じ方の変種、C3（その時点の probe では測れなかった）、C4 の D2。§4.7〜§4.9 と §5 に足した。

（2026-12-05）probe に、PR #39 で、`--initialize-delay`、`--exit-after`、`--exit-on-tool-call`、`--exit-code`、`--exit-max`、`--linger` が入った（§2.1）。それを使う手順を、§4.7 の「自分で終わる回」、§4.8、§4.9 に書き、新しい回（フラグの回。§1.1）にまとめた。C6 の値は `summary` に出るようになった（§5）。

（2026-12-06）最小限の回と続きの回を行った（§6.1）。C1、C2、C4、C5、C6 は、この2つの回の範囲で分かった（§6.2、§6.3）。C7 は最初の動き（§6.2 の 14）だけ、C8 は手で止める回（17、18）だけ。C3 は未測定（フラグの回）。上の表の C1 の行の「メモの §10.2 の仮の値」は、`-32601` で確定した（§6.3）。

## 1. host を起動する前に知っておくこと

### 1.1 どの host にも共通すること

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

### 1.2 host ごとの一覧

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

### 1.3 最小限の回と続きの回を、スクリプトで進める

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
| `--initialize-delay <時間>` | 最初の `initialize` に答えるのを、この時間だけ遅らせる（上限 10m）。その後に届いたメッセージも待たせ、届いた順に答える。`server/discover` だけは、すぐ答える（設計メモの案の relay と同じ）。待つ間も、stdin の終わりと signal で終わり（答えずに、待った時間を記録する）、1 秒ごとに heartbeat を記録する。§4.9 |
| `--exit-after <時間>` | 最初の `initialize` に答えてから、この時間で自分から終わる（上限 1h。`--initialize-delay` があれば、遅らせた応答から数える）。§4.7 |
| `--exit-on-tool-call` | `probe_ping` の `tools/call` に、relay の形の error を返してから、自分から終わる。error は固定: code `-32603`、message `mcp-host-probe: the hub is not available (a simulated relay failure); the server exits now`、data `{"source":"mcp-host-probe","reason":"hub_unavailable"}`（要求の中身は写さない）。§4.7 |
| `--exit-code <整数>` | 自分から終わるときの終了コード（既定 `3`。0〜125） |
| `--exit-max <n>` | 同じログに、同じ `--label` で自分から終わった記録が n 未満のときだけ、自分から終わる（既定 `3`。1〜20）。**n は、自分から終わる回数の上限**: n 回まで終わり、n+1 回目に起動された probe は、自分からは終わらず、ふつうの probe として動く。数は起動の時点でログから数え、ログに残る。ログが読めなければ、自分からは終わらない |
| `--linger <時間>` | host が止めた（stdin の終わりか、最初の signal）後も、この時間だけ動き続ける（上限 60s）。その間、stdout には何も書かず、後から来た signal と stdin の終わりを時刻つきで記録し、250 ms ごとに heartbeat を記録する。2回目の signal では終わらない（記録するだけ）。自分から終わるとき（`--exit-after`、`--exit-on-tool-call`）とエラーのときは効かない。§4.8 |

- 時間は `30s`、`150s`、`2m` の形で書く（Go の duration）。
- `--exit-code` と `--exit-max` は、`--exit-after` か `--exit-on-tool-call` と一緒にしか使えない。範囲の外の値と、この組み合わせの誤りは、使い方の誤り（終了コード 2）で、server が起動しない（§4 の「ログが増えないとき」）。
- `--exit-after` と `--exit-on-tool-call` の両方を付けると、先に来たほうで終わる（この文書の手順では、別々の server に付ける）。
- フラグを付けなければ、応答は前と同じ。記録と要約は、フラグなしでも少し増えた（`exit` の記録の終了コード、`summary` の `previous run:` と `env HOME:` などの行。§5）。
- 組み合わせの決まりは、`"${PROBE:?}" help` の「How they combine」にもある。

### 2.2 応答のしかた

relay が D14 の当面の形（v1 は 2025-11-25 まで）で host に見せる応答に合わせてある。

| 受け取ったもの | 応答 |
|---|---|
| `initialize` | 成功。`protocolVersion` は、要求が `2024-11-05`、`2025-03-26`、`2025-06-18`、`2025-11-25` ならそのまま、それ以外（`2026-07-28` など）なら `2025-11-25`（github-mcp-server v2.3.0 と同じ。調査メモ §3.5）。capabilities は `tools` だけ。`--initialize-delay` があれば、プロセスの最初の1回だけ遅らせる |
| `server/discover` | JSON-RPC error（既定は `-32601 Method not found`。フラグで変えられる）。**成功の応答は作れない**（§9） |
| `ping` | `{}` |
| `tools/list` | tool を1つ（`probe_ping`。引数なし） |
| `tools/call`（`probe_ping`） | 決まった文言の text を返す。`--exit-on-tool-call` があれば、error（§2.1）を返してから終わる。ほかの名前は `-32602` |
| そのほかのリクエスト | `-32601 Method not found` |
| 通知、host からの response | 何も返さない（記録だけ） |
| JSON でない行 / JSON-RPC のメッセージでない行、batch | `-32700` / `-32600`（`id` は `null`） |

stdout は JSON-RPC 専用。診断は stderr（起動時に `mcp-host-probe: recording to <ログ>` の1行）。

`exit` の記録には、終了コードも入る（`exit_code`。PR #39 から）。

| 終わり方 | 記録（`exit` の `reason`） | 終了コード |
|---|---|---|
| host が stdin を閉じた | `stdin_eof` | 0 |
| SIGTERM、SIGINT、SIGHUP を受けた | `signal: terminated` など | 0 |
| 上の2つで、`--linger` があるとき | 止められたときに `stop` の記録（理由は上の2行と同じ）。その後に来た signal などは `after_stop`、250 ms ごとに `heartbeat`。linger の時間が過ぎると `exit`（同じ理由。`lingered_ms` つき） | 0 |
| 自分から終わった（`--exit-after`、`--exit-on-tool-call`） | `self: exit-after`、`self: exit-on-tool-call`。終わると決めた時点で、先に `self_exit` の記録（`--exit-max` が数えるのはこれ） | `--exit-code`（既定 3） |
| stdout に書けなかった（host が読む側を閉じた後に、リクエストだけが届いた） | `error: cannot write to stdout: ...`。stderr にも同じ理由を出す。probe は SIGPIPE を無視しているので、signal では終わらない | 1 |
| ログに書けなかった、ログを開けなかった | stderr に理由（記録は残せない） | 1 |
| SIGKILL で止められた | 記録なし。`--linger` の間と、`--initialize-delay` で待たせている間なら、heartbeat の記録から、止められた時刻の幅が分かる（§5） | — |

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
| 終了の理由と、起動からの時間、終了コード | |
| フラグを使ったとき: その設定（`start` の `options`）、自分から終わるかの判断（`start` の `self_exit`）、待たせた時間（応答の `held_ms`）、heartbeat の番号と時刻、止められた後に来た signal と stdin の終わり（名前と時刻）、止められた後に届いた行（ほかの行と同じく、名前だけ） | 待たせた要求と、止められた後に届いた行の本文 |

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
- ログには、ユーザー名を含むパス（cwd、`HOME`、PATH）が入る。**ログはコミットしない。** PR や issue に貼るときは、要約（§5）から必要な行だけを写し、ユーザー名を `<user>` に置き換える。**要約にも、ユーザー名が出る**（`cwd`、`repo root from cwd`、`PATH`、`lookup`、`env HOME:`、`env TMPDIR:`、`env CLAUDE_PROJECT_DIR:` などの行）。macOS の `TMPDIR` には、ユーザーごとのランダムな部分（`/var/folders/` の後）も入るので、そこも伏せる。
- ログのファイルは、新しく作るときだけ 0600 になる（すでにあるファイルの権限は変えない）。symlink はたどる。ログの置き場は、自分で作った空のフォルダにする（§3.2 の `LOGDIR`）。

## 3. 準備

ターミナルで、§3.1 から §3.3 までを上から順に実行する（§3.4 は説明だけ。§3.5 は、フラグの回の前と後に行う）。**確認用のフォルダは使い捨てにする。** このリポジトリ、slapex、E2E リポジトリでは行わない。

**コードブロックの決まり**

- ブロックは、1行ずつ貼り付けても、まとめて貼り付けてもよい。
- **ブロックの中にコメント（`#`）は入れていない。** macOS の既定のシェル（対話の zsh）は、既定では `#` 以降をコメントとして扱わず、コマンドの引数にしてしまう。説明は、ブロックの外に書いてある。
- 変数は `"${CHECK:?}"` の形で使ってある。host を起動する行は、`cd "${CHECK:?}" && claude` のように、フォルダへの移動と起動を1行にしてある。変数が空のとき（代入を飛ばした、別のターミナルを開いた）、その行は `parameter not set`（bash では `parameter null or not set`）のエラーで止まり、何も実行されない。このエラーが出たら、先に進まずに §3.1 と §3.2 の代入をやり直す。
- §3.2 以降のブロックは、§3.1 と §3.2 の変数が入ったままの、同じターミナルで実行する。

### 3.1 probe を作る

前提: `~/projects/mcp-repo-relay` が、`tools/mcp-host-probe/` のある checkout であること（この道具を入れた PR が merge された後の `main`、または branch `m2-host-protocol-probe`）。別の場所にあるなら、1行目のパスを変える。**そのパスは、英数字と `/`、`-`、`_`、`.` だけでできた場所にする**（空白、`(`、`[`、`+`、`*` などを含めない）。§4.7 では、probe のパス（`PROBE`）を、`pgrep` と `grep` が正規表現として読むので、そうした文字があると、正規表現の誤りで何も見つからず、何も止められない。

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

### 3.5 フラグの回の設定ファイルを保存する、戻す

フラグの回（§4.7 の自分で終わる回、§4.8、§4.9）は、host ごとの設定ファイルを、その回だけの server（`probe-exit`、`probe-delay150`、`probe-linger60` など）にした専用のものに置き換える。server の名前とログを新しくするので、最小限と続きの回の記録には混ざらない。server の状態（Claude Code の「7 日間省く」状態、Cursor の有効・無効）にも左右されない見込み（状態が server ごとに持たれる、という見立てに立つ【推測】。§1.1）。

**フラグの回を始める前に、いまの設定ファイルを保存する**（最小限と続きの回で使ったもの。変種入りに置き換えていれば、それ）。§3 のターミナルで実行する。

```sh
mkdir -p "${BASE:?}/saved"
cp -n "${CHECK:?}/.mcp.json" "${BASE:?}/saved/claude-code.mcp.json"
cp -n "${CHECK:?}/.codex/config.toml" "${BASE:?}/saved/codex.config.toml"
cp -n "${CHECK:?}/.cursor/mcp.json" "${BASE:?}/saved/cursor.mcp.json"
ls "${BASE:?}/saved"
```

最後の行で3つのファイルの名前が出れば、保存できている。`cp -n` は、すでにあるファイルを上書きしないので、2回目からは何もしない（最初に保存したものが残る。§4.8 の前にもう一度実行してよい）。

**フラグの回を終えたら、全部の回（C、§4.5、§4.6）に進む前に戻す。** §4.8 の (1)、(2)（全部の回）は、その host の全部の回の最後に、§4.8 のブロックで linger の設定に置き換えてから行い、終えたら、もう一度戻す。全部の回を行わないなら、戻さなくてよい（§7 で、まとめて消える）。

```sh
cp "${BASE:?}/saved/claude-code.mcp.json" "${CHECK:?}/.mcp.json"
cp "${BASE:?}/saved/codex.config.toml" "${CHECK:?}/.codex/config.toml"
cp "${BASE:?}/saved/cursor.mcp.json" "${CHECK:?}/.cursor/mcp.json"
cat "${CHECK:?}/.mcp.json" "${CHECK:?}/.codex/config.toml" "${CHECK:?}/.cursor/mcp.json"
```

最後の行で、保存したときの中身（`probe` などの server）が出れば、戻っている。保存していない（`saved` のファイルがない）ときは、`cp` が `No such file or directory` を出し、設定ファイルは変わらない。戻した後に host を開くと、フラグの回の server は設定から消え、host が承認をもう一度求めることがある。

## 4. host ごとの手順

**先に §1 を読む。** どの host も、手順の形は同じ。

**M4 の S3 では、Cursor（IDE と cursor-agent）は、既定を「未測定」とする（2026-12-22。[manual-test.md](manual-test.md) の §7.4、§9）。** ユーザーの Cursor の設定ファイル（`~/.cursor/mcp.json`）を変える手順は、ユーザーが選んだときだけ、S3 の前の PR で書く。

**注（2026-12-23。README §10 の D106）:** 上の既定は、使わなかった。S3 を `scripts/manual/e2e/s3.sh` に替え、slapex の使い捨ての複製の中の設定で、Cursor（IDE と cursor-agent）も測った（`~/.cursor/mcp.json` は変えていない）。結果は [results/m4.md](results/m4.md) の §10。この文書の、host の確認の未測定の回は、行っていない（D109）。

1. `CHECK` のフォルダで host を起動し、求められたら、フォルダの trust と、`probe` の承認（または有効化）を許可する。
2. host の画面で、MCP server の状態を見る。**プロンプトは送らない。**
3. host を終了する。
4. ターミナルで `summary` を実行し、§5 の読み方で、§6 の表に結果を書く。

起動するたびに、§6.1 の「実行の記録」に1行足す（日付、host の版、起動のしかた）。あとで結果を読み違えないために要る。

§4.1〜§4.4 は host ごとの基本の回（最小限）。§4.5 と §4.6 は起動するフォルダとしかたの変種（全部）。§4.7〜§4.9 は、M2 の設計メモの C8、C7、C3 を確かめる回で、§4.1〜§4.4 の回の続きか変種になる（§1 の前の表）。そのうち、§4.7 の自分で終わる回、§4.8、§4.9 は、probe のフラグ（§2.1）を使い、設定ファイルを専用のものに置き換えて行う（フラグの回。先に §3.5）。

**ログが増えないとき。** `summary` が `no such file` や `has no records` と言う、またはかたまりが増えないのは、host が probe を起動していない（承認や trust がまだ、server が無効、設定ファイルが読まれていない、`command` のパスの誤り）か、probe が起動に失敗している。失敗するのは、`--log` のフォルダがないとき、`--record-env` に足した名前が credential らしいと判定されたとき（終了コード 2 で、server ごと起動しない。§2.3）、フラグの値が範囲の外のとき（`--initialize-delay` が 10m を超える、`--linger` が 60s を超える、など）、`--exit-code` か `--exit-max` を、`--exit-after` か `--exit-on-tool-call` なしで付けたとき（どちらも終了コード 2。§2.1）。host 側の MCP のログ（各節に書いた場所）で、probe が stderr に出す `mcp-host-probe: recording to ...` の行か、エラーの行を探す。

**`tools/call` も見たいとき（任意。モデルを呼ぶ）。** host に「`probe_ping` という tool を呼んで」と頼む。利用枠か課金を使う（§1.1）。D14、cwd、PATH の確認には要らない。

### 4.1 Claude Code（CLI）

**先に知っておくこと: プロトコルの選び方が、起動ごと、server ごとに変わりうる。** ドキュメント（mcp のページの「MCP client runtimes」）によると、次のとおり。

- Claude Code には v1 と v2 の2つの runtime があり、v2 が MCP の revision 2026-07-28 に対応する。`MCP_SDK_GENERATION`（`v1` / `v2`）を設定しなければ、**起動のたびに Claude Code がどちらかを選び**、終了まで変えない（どちらになるかは、版、provider、設定による）。
- `MCP_PROTOCOL_NEGOTIATION`（`auto` / `legacy`）を設定しなければ、stdio の server には新しい版を尋ねる。ただし、**stdio の server に尋ねるのを 7 日間省くことがある**（例: 尋ねられた server が終了したとき）。`legacy` にすると、すべての server を従来の握手のままにする。更新した server に早く尋ね直させたいときは `auto` にする。
- error を返しただけで「7 日間省く」状態になるかどうかは、書かれていない。この状態の保存場所と消し方も、書かれていない。
- 新しい握手で使うメソッドの名前は、ドキュメントに出てこない。`server/discover` でない名前なら、probe は `-32601` を返し、記録にはその名前が残る（変種のフラグは効かない）。

**分かった（2026-12-06）:** A（環境変数なし。2.1.332）でも、B、D、D2（2.1.337）でも、最初のメッセージは `server/discover` だった。D と D2 でも省かれなかった（§6.2 の 2）。D は、下の段落の「B の直後」ではなく、B の起動の約 42 分後に行った。下の段落は、書いた時点の見込みのまま残す。

このため、**1回目の起動の結果で、2回目以降の最初のメッセージが変わりうる。** 「`first message` が `initialize` だったから、この host は `server/discover` を使わない」とは、1回の起動からは言えない（v1 の runtime が選ばれただけ、または省かれただけ、ということがある）。**D14 の判断は、runtime と negotiation を指定した B の回で行う。** A、B、D、D2、C の順に測る（表の行の順とは違う）。A は最初の1回。D は B の直後に行い、D のセッションの中で、運転中に probe を止める手順（§4.7。C8）を行う。D2 は、その後の起動。C は、D2 の後に行う（`legacy` は、すべての server を従来の握手にする設定なので、「省く」状態に左右されない見込み【推測】）。

**A、B、D、D2 の間には、probe を読み込む Claude Code の起動を、ほかに挟まない。`CHECK` での `claude mcp list` と `claude mcp get`、確認用の `.mcp.json` を渡す `--strict-mcp-config` での起動、GUI（§4.6）から `CHECK` を開く起動、サブフォルダや worktree（§4.5）からの起動、フラグの回（§4.7 の自分で終わる回、§4.8、§4.9）の起動も含む（一覧は §1.1 の「probe を読み込む Claude Code の起動」）。これらは D2 の後に行う。** `CHECK` と関係のないフォルダでの、ふだんの Claude Code の使用は、この決まりの外（「省く」状態が server ごとに持たれる、という見立てに立つ【推測】。§1.1）。 A、B、D の間には、probe を止める手順（§4.7 の手で止める回）も挟まない。ドキュメントは「省く」きっかけの例に、尋ねられた server が終了したときを挙げている。ほかの起動や止める手順を挟むと、D が測るもの（B の回（error を返し、ふつうに閉じた）の後に省かれるか）と混ざる。7 日を過ぎたときと、順番を誤ったときの戻り方は §1.1 にある。

| 回 | 設定ファイル | 起動のしかた | 何が分かるか |
|---|---|---|---|
| A | §3.3（`probe` だけ） | 環境変数を設定せずに起動する。**初めての1回だけ**が意味を持つ | 何も設定しない利用者が、最初に出会う挙動。どちらの runtime が選ばれたかは、記録からは分からない。`initialize` から始まっても、`server/discover` を使わない host だとは言えない |
| B | 変種入り（下のブロック） | `MCP_SDK_GENERATION=v2` と `MCP_PROTOCOL_NEGOTIATION=auto` を付けて起動する | 新しい握手を使う runtime が、error の code ごとに `initialize` へ戻るか。**D14 に必要なのはこの回** |
| C | そのまま | `MCP_PROTOCOL_NEGOTIATION=legacy` を付けて起動する | `legacy` にすれば `initialize` から始まるか（戻らない場合の回避策の候補） |
| D | そのまま | `MCP_SDK_GENERATION=v2` だけを付けて起動する（`MCP_PROTOCOL_NEGOTIATION` は設定しない） | B の回（error を返し、ふつうに閉じた）の後に「省く」状態になったか（原因が「error を返したこと」か「尋ねた後に、閉じて server が終わったこと」かは区別できない。`probe` は、A の回で v2 の runtime が選ばれていれば、A の error でもありうる）。runtime を B と同じ `v2` に固定して、B と比べる: B では `server/discover` から始まった server が、D では `initialize` から始まれば、省かれている。runtime を固定せずに A と比べると、選ばれた runtime が違っただけかもしれず、区別できない |
| D2 | そのまま | D と同じ。D のセッションの中で §4.7 を行い、閉じた後に起動する | 運転中に server が終わったことで「省く」状態になったか（C4）。D と比べる（手順は §4.7 の最後） |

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

D の回では、4（`/mcp` を見る）の後、5（`/exit`）の前に、§4.7 の手で止める回の 1〜7 を行う（続きの回。C8）。閉じた後の D2 の回も §4.7 にある。

要約では、回ごとに、`label` が `claude-code`、`claude-code 32022`、`claude-code 32603` の3つのかたまりが増える。どの回のかたまりかは、`env values` の行と、生のログの `start.env` の値（`auto`、`legacy`、`v2`）で見分ける。

そのほか

- **承認が済んだ後は、`claude mcp list` でも probe が起動されるはず**（ドキュメント: 承認済みの server には接続して health を確かめる。承認前は `⏸ Pending approval (run claude to approve)` と表示するだけで、接続しない）。対話セッションを開かずに握手を記録できるが、セッションのときと同じ握手になるかは分からないので、A〜D と D2 は対話セッションで測り、`claude mcp list` の結果は別の行として控える。**`CHECK`（とその下、`check-wt`）での `claude mcp list` と `claude mcp get` は、D2 の後に実行する**（server に接続して確かめてから終わらせるので、「7 日間省く」きっかけに当たりうる。§1.1 の「Claude Code の順番の決まり」）。probe は `CHECK` の `.mcp.json`（project の設定）にだけあるので、ほかのフォルダで実行したものは probe を読み込まない見込み。
- **user 側の MCP server を読み込ませずに起動する方法**（§1.1）: `claude --strict-mcp-config --mcp-config "${CHECK:?}/.mcp.json"`。`.mcp.json` をプロジェクトの設定として読むのではなく、渡した server だけを読み込む、別の経路になる（README の D2 の「プロジェクト単位の登録」そのものの確認にはならない）。使った回は、§6.1 にそう書く。**この起動も、D2 の後に行う**（確認用の `.mcp.json` を渡すので、どのフォルダで実行しても probe を読み込む）。
- ログ: `/mcp`、`claude mcp get probe`、`claude --debug=mcp`（`--debug-file <path>` で出力先を指定）。
- stdio の server には `CLAUDE_PROJECT_DIR` が渡る（ドキュメント。probe は値を記録する）。cwd はドキュメントに書かれていない（2026-12-06 の確認では、`CHECK` で起動したとき、cwd も `CLAUDE_PROJECT_DIR` も `CHECK` だった）。`command` と `args` の相対パスは、`.mcp.json` の場所ではなく、起動したフォルダを基準に解決される（ドキュメント）。
- `--safe-mode` は、MCP server を含む自分の設定をまとめて無効にするので、この確認には使えない（probe も読み込まれない）。
- 分かった（2026-12-06。2.1.337）: 運転中に終わった server を、自動では起動し直さない。`/mcp` で、その server を選んで reconnect すると、新しいプロセスが起動される（§6.2 の 17、18）。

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
4. `/mcp` と入力し、`probe` が出ているかを見る。この回では probe を止めない（§4.7 は、変種の回を含めて、この節の回が済んでから、続きの回で開き直して行う）。
5. 終了して、要約を見る。`label` が `codex` のかたまりがあるか。

   ```sh
   "${PROBE:?}" summary "${LOGDIR:?}/codex.jsonl"
   ```

6. かたまりがない（`no such file` と出る）場合: ドキュメントは「thread の開始時に server を起動する」としている。TUI を開いただけでは起動されず、最初の発言が要るのかもしれない。**発言するとモデルを呼ぶ**（§1.1）。試すなら、もう一度起動して「`probe_ping` という tool を呼んで」と送り、ログを見る。
   - 分かった（2026-12-06。0.174.0）: TUI を開いただけで probe が起動した。ただし、起動のしかたが2通りあり、後の形では、tool の一覧を取るためだけに短く起動して閉じ、tool を呼んだときに、その server だけを起動して動かし続けた（§6.2 の 7 の注）。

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
  - 分かった（2026-12-06）: 既定では、9 個の変数だけを渡した（§6.2 の 13）。`PATH` の先頭に Codex 自身のフォルダが足される。stdio は pipe。cwd は起動したフォルダ（`CHECK`）。
  - 分かった（同）: `server/discover` に `-32022` を返すと、stdin を閉じて server を起動し直し、`initialize` から始める（§6.2 の 5）。
- `cwd` の項目があるので、cwd が repo root にならない場合の回避策の候補になる（README §11-2）。
- `startup_timeout_sec` の既定は 10 秒。relay が 1Password の承認を待つ時間（README §6.2 の例は 120 秒）より短いので、M2 で扱いを決める（§10）。

### 4.3 Cursor（IDE）

**注意: Cursor には、エディタ（IDE）のウィンドウと、Agents のウィンドウがある。この節の手順は、エディタのウィンドウで行う。** 2026-12-06 の段 1 の1回目の試みは、Agents のウィンドウでフォルダを選び、probe は起動しなかった（起動 0 回。MCP server の状態は見ていない）。エディタのウィンドウは、VS Code と同じ形（左にファイルの一覧）の画面で、メニューの File > Open Editor Window（版によっては Open Cursor Editor Window）か、コマンドパレットの Open Editor Window で開くはず（Cursor のフォーラムの説明による。公開のドキュメントでは確かめられていない）。空で開いたら、そのウィンドウで File > Open Folder を使う。ターミナルの `cursor --classic` で開く方法も挙がっているが、その場合の Cursor はターミナルの環境を受け継ぎうるので、§4.6 の PATH の確認では、起動のしかたとして控える。MCP server の一覧に `probe` が出ないときは、Cursor を終了せずに（回を終えずに）、エディタのウィンドウでこのフォルダを開いているかを確かめる。同じ日の2回目の試みは、`CHECK` の1つ上のフォルダを開いてしまい、trust は許可したが、一覧に probe が出ず、やはり起動 0 回だった。3回目（エディタのウィンドウで `CHECK` を開き、一覧で server を自分で有効にした）で測れた（§6.1）。

1. 版を控える（メニューの Cursor > About Cursor）。
2. Cursor を起動し、File > Open Folder で、`CHECK` のフォルダ（§3.2 の `printf` の出力にあるパス）を開く（PATH の確認を兼ねるなら、起動のしかたも控える。§4.6）。フォルダの trust を聞かれたら、許可する。
3. 設定の MCP server の一覧を開く（ドキュメントでは、サイドバーの Customize から server を切り替える、とある。版によって場所の名前が違う）。`probe` と `probe-notype` が並んでいるはず。無効なら、2つとも有効にする。
4. tool の一覧（`probe_ping`）が出るか、エラーが出るかを見る。ログは、Output パネル（Cmd+Shift+U）で「MCP Logs」を選ぶ。この回では probe を止めない（§4.7 は、変種の回を含めて、この節の回が済んでから、続きの回で開き直して行う）。
5. Cursor を終了して、要約を見る。`label` が `cursor` と `cursor notype` のかたまりがあるか。

   ```sh
   "${PROBE:?}" summary "${LOGDIR:?}/cursor.jsonl"
   ```

6. cursor-agent に進む前に、ログの名前を変える（Cursor の IDE の記録だけが入っている）。以後、IDE の要約は、この名前で見る。下の変種の回で 6 を繰り返すときは、2行の `cursor-ide.jsonl` を `cursor-ide-variants.jsonl` に変えてから実行する（`mv -n` は、すでにあるファイルを上書きしない）。

   ```sh
   mv -n "${LOGDIR:?}/cursor.jsonl" "${LOGDIR:?}/cursor-ide.jsonl"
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
  - 分かった（2026-12-06。3.33.23）: フォルダを開いたときに起動した（段 2 の回では、各 server を2回。1回目は約 1 秒で stdin の EOF）。cwd は `CHECK`。PATH はターミナルとほぼ同じで、末尾に Cursor 自身のフォルダが足される。最初のメッセージは `initialize`（2025-11-25）で、`server/discover` は送らない（変種の回は要らなかった）。`type` のない `probe-notype` も起動された。運転中に終わった server は、300 秒後に自動で起動し直した（§6.2 の 17、18）。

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
   - 分かった（2026-12-06。2026.12.04-3564be9）: この Mac のコマンド名は `cursor-agent`。`mcp list` は server を起動しなかった。`mcp list-tools <名前>` は、承認の前は「has not been approved」で失敗し（終了コード 1）、server を起動しなかった。対話の `cursor-agent` で trust を許可した後は、`probe` と `probe-notype` が、それぞれ2回起動された（1回目は約 3.5 秒で stdin の EOF）。最初のメッセージは `initialize`（2025-11-25）。

### 4.5 サブフォルダと git worktree からの起動（cwd の確認。README §11-2）

`CHECK` で起動した結果が出た host について、起動するフォルダを変えて、`cwd` と `repo root from cwd` の行を比べる。

**サブフォルダ:** §4.1〜§4.4 と同じ手順で、起動する行だけを次のものに変える。握手の形ではなく cwd を見る回なので、Claude Code は環境変数を付けずに起動する（A〜D と D2 を済ませた後に行う）。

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
- Claude Code: デスクトップアプリや IDE の拡張から、`CHECK` のフォルダのセッションを開く（`.mcp.json` をターミナルの CLI と同じように読むかは、ドキュメントに明記がない）。**`CHECK` を開くこの起動は、probe を読み込みうるので、§4.1 の A、B、D、D2 の後に行う**（§1.1 の「Claude Code の順番の決まり」。`CHECK` と関係のないフォルダを GUI で開くのは、この決まりの外）。

見るのは次の点。

- `lookup op` と `lookup docker` が `(none)` で、括弧の中（README §5.1 のフォルダを補った場合）にパスが出ていれば、「GUI 経由の PATH は狭いが、補えば見つかる」ことになる（D20 の前提の確認）。
- `lookup git` が `/usr/bin/git` になるか（§5.1 の注意）。
- 生のログの `start.env` の `__CFBundleIdentifier` で、どのアプリから起動されたかが分かる。

### 4.7 運転中に probe が終わる（C8。手で止める回は続きの回、自分で終わる回はフラグの回）

設計メモ `docs/design/m2-relay.md`（PR #37）の案では、relay は、運転中に hub を失って続けられないとき、その要求に error を返して終わる（メモの §8、§9.2。終了コードは 3。起動し直した hub が ready の前に失敗したときは 1 か 2。運転中の動きはメモの §14 の B2 で、ユーザーの判断がまだ）。そのとき host が server を自動で起動し直すか、何回、どの間隔で、何をきっかけに起動し直すか、利用者に何が見えるか、利用者が何をすれば戻るかを確かめる（メモの §0.8 の C8。メモの §14 の B2 の材料）。

**手で止める回の結果（2026-12-06）** は §6.2 の 17、18。Claude Code は起動し直さず、`/mcp` の reconnect で戻った。Cursor（IDE）は 300 秒後に自動で起動し直した（この節の待ち（60 秒を2回）では捉えられない。§9）。Codex は、起動のしかたで分かれた。自分で終わる回（フラグの回）は、まだ行っていない。

**この節の2つの回と、分かること、分からないこと**

- **手で止める回**（続きの回。下の「手で止める回の手順」の 1〜8 と、D2 の回）: probe のフラグを使わず、ターミナルから signal を送って止める。SIGTERM なら、probe は理由（`signal: terminated`）を記録して、終了コード 0 で終わる。SIGKILL なら、記録を残さずに signal で終わる（§2.2）。host から見ると、前者は「正常に終わった」、後者は「異常に終わった」に当たる。
- **自分で終わる回**（フラグの回。この節の最後の「自分で終わる回」）: probe が、握手の 30 秒後に、終了コード 3 で自分から終わる（`--exit-after`。モデルを呼ばない）。3 は、メモの案の relay が、運転中に hub を失って続けられないときの終了コード（メモの §9.2 の KindLost）。任意で、tool の呼び出しに relay の形の error を返してから終わる形（`--exit-on-tool-call`。モデルを呼ぶ）も見る。
- 2つを比べる。host が、終了コード 0 と signal による終了では起動し直さず、0 以外の終了コードでだけ起動し直す作り、ということもありうる【推測】。手で止める回（0 と SIGKILL）と自分で終わる回（3）で反応が違えば、それが分かる。**手で止める回だけで「起動し直さない」と出ても、relay でも同じとは言い切れない。** メモの案の relay は、終了コード 1、2 でも終わる（起動し直した hub が ready の前に失敗したとき）。この文書では試さない（host は 3 と同じに扱う見込み【推測】。試すなら、自分で終わる回を、ログの名前を変え、`"--exit-code", "3"` を `"--exit-code", "1"` にして行う）。
- メモの案の relay は、要求を受けたときに hub がいないと気づいて終わる。手で止める回と `--exit-after` では、host が何も送っていないときに probe が終わる。host が「次の要求のとき」に起動し直す作りなら、要求を送らないと分からない（手で止める回の 6、自分で終わる回の 7。どちらも任意、モデルを呼ぶ）。
- `--exit-on-tool-call` の error の形（code `-32603`、`data` の `source` と `reason`）と、`--exit-code` の既定（3）は、まだ merge されていない設計メモ（PR #37）の §7.4、§9.2 の案に合わせてある（PR #39）。メモが変わると、ずれうる。error の message は `mcp-host-probe:` で始まり、relay（`mcp-repo-relay:`）とは違う。

**手で止める回の順番の決まり（Claude Code）:** Claude Code のドキュメントは、「新しい版を尋ねるのを 7 日間省く」きっかけの例に、尋ねられた server が終了したときを挙げている（§4.1）。probe を止めると、この状態になりうる。そのため、Claude Code では、§4.1 の A、B、D の順に済ませ、**D の回のセッションの中で**行う（D の握手は起動のときに記録されるので、その後に止めても、D の結果は変わらない）。A と B の回では止めない。止めたことで省かれたかは、閉じた後の D2 の回（この節の最後）で見る（C4）。

**手で止める回の順番の決まり（Codex と Cursor（IDE））: 手で止める回は、その host の C1、C2 の回（§4.2、§4.3。`first message` が `server/discover` だったときの変種の回を含む）が済んでから行う。** 最小限の回のセッションには組み込まない。止めることで、次の起動の握手が変わる状態が、Codex と Cursor にないとは言えない（記載なし）ので、C1、C2 の測定の前に止めない。続きの回で、§4.2、§4.3 の 2 から起動し直し、3 と 4（trust、承認、状態を見る）まで進めてから、この節の手順を行う。cursor-agent の `agent mcp list-tools` は、1回ごとに server を起動して終わるので、この手順に当たらない。対話の `agent`（§4.4 の 5）で同じ手順を行う回は、全部の回で、任意（同じく、cursor-agent の C1、C2 の回の後）。

**自分で終わる回の順番:** フラグの回で、手で止める回（続きの回）の後に行う。Claude Code は D2 の後（§1.1 の「Claude Code の順番の決まり」。この回の起動も probe を読み込む）。server の名前（`probe-exit`、`probe-toolexit`）とログ（`<host>-exit.jsonl`）を新しくするので、手で止める回の記録とは混ざらない。cursor-agent は対象外（`agent mcp list-tools` は、すぐ終わる）。

**待つ間も host は開いたまま。** この節では、止めるたびに、host を開いたまま 1〜2 分待つ（host を閉じると、起動し直すかが見られない）。§1.1 の「開いたら、長く放置せずに閉じる」（待機中にも token を使うことがある）との兼ね合いで、待つのは手順の時間だけにし、終えたらすぐ閉じる。

**準備: 2つ目のターミナル**

Claude Code と Codex は、起動したターミナルのタブを使ったままになるので、止める操作は、別のタブ（またはウィンドウ）で行う。新しいタブでは変数が空なので、§3.2 の代入をもう一度実行する（`REPO` や `BASE` を変えていたら、同じ値にする）。

```sh
REPO="$HOME/projects/mcp-repo-relay"
PROBE="${REPO:?}/bin/mcp-host-probe"
BASE="$HOME/mcp-host-probe-check"
CHECK="${BASE:?}/check"
LOGDIR="${BASE:?}/log"
printf '%s\n' "PROBE=${PROBE:?}" "BASE=${BASE:?}" "CHECK=${CHECK:?}" "LOGDIR=${LOGDIR:?}"
```

Cursor（IDE）は、ターミナルを使わないので、§3 のターミナルのままでよい。

**Cursor（IDE）の記録を分ける（Cursor を開き直す前に、§3 のターミナルで1回だけ）。** 最小限の回の後の `cursor.jsonl` には、cursor-agent の記録（label `cursor`、`cursor notype`）が入っている。続きの回で Cursor（IDE）を開き直すと、同じ label の記録が同じファイルに足されて混ざる。先に cursor-agent の分の名前を変えておく（`mv -n` は、すでにあるファイルを上書きしない）。2行目で `cursor-agent.jsonl` が出て、`cursor.jsonl` が出なければ、分けられている。`cursor.jsonl` が残っていたら、`cursor-agent.jsonl` がすでにあるので、混ざったまま進め、時刻（4 の見方）で見分ける。

```sh
mv -n "${LOGDIR:?}/cursor.jsonl" "${LOGDIR:?}/cursor-agent.jsonl"
ls "${LOGDIR:?}"
```

以後、cursor-agent の最小限の回の要約は `cursor-agent.jsonl` で見る。続きの回より後の cursor-agent の回（全部の回）は、また `cursor.jsonl` に入り、Cursor（IDE）の記録と混ざる（時刻で見分ける）。

次に、見るログを決める（host を開き、probe が起動されてから）。下の1行目は Claude Code の場合。Codex なら `codex.jsonl`、Cursor（IDE）なら `cursor.jsonl`（上で分けた後の、続きの回の記録）に変えてから実行する。2行目でファイルの名前が出れば、合っている。

```sh
HOSTLOG="${LOGDIR:?}/claude-code.jsonl"
ls "${HOSTLOG:?}"
```

**手で止める回の手順**（続きの回。host は閉じずに、2つ目のターミナルで行う）

1. 動いている probe を一覧にする。

   ```sh
   pgrep -lf "^${PROBE:?} serve "
   ```

   1行に1つ、pid と、probe のコマンドライン（`--label` の値を含む）が出る。label で、どの server かを見分ける。パターンの先頭の `^` で、コマンドラインが probe の絶対パスで始まるもの（probe 本体）だけに絞っている（host が `sh -c` などで包んで起動していても、包んだ側の行は出ない）。何も出なければ、host は probe を起動していないか、もう止めている（先に §4.1〜§4.3 の回で、probe が起動されていることを確かめる）。host の画面では probe が接続済みなのに何も出ないなら、host は probe を絶対パスで直接起動していない（包んだ起動など）。この節の止め方は使えないので、そこでやめて、そのことを §6.1 に書く。
   - `pgrep` のパターンは正規表現で、`PROBE` のパスをそのまま埋め込んでいる。パスに `(`、`[` などがあると、`pgrep` が正規表現の誤り（`pgrep: ...` で始まるエラーの行）を出して、何も出さない。この場合は、包んだ起動と取り違えない: エラーの行が出ていれば正規表現の誤り、エラーの行がなく何も出なければ、起動されていないか包んだ起動。正規表現の誤りなら、§3.1 の前提（パスに記号を含めない）に合う場所に checkout を置き直すまで、この節は行わない。`.` は任意の1文字にも一致するが、先頭の `^` と長い絶対パスがあるので、ほかのプロセスに当たることは、まずない。
   - **注（Codex の手で止める回。2026-12-16 に足した。上の文と下の 6 は変えていない。`scripts/manual/host-probe/walk.py` の Codex の止める回の「2.」の文と同じ内容）。** Codex は、tool を呼ぶまで probe を動かし続けないことがある（2026-12-06。§6.2 の 7、§9）。止める前に、Codex で `/mcp` を開いて probe を見る（プロンプトは送らない。まだ終了しない）。probe が not started と出たら、止める probe がまだ動いていないのかもしれない。そのときは、（任意。**モデルを呼ぶ**。§1.1）「call the tool named probe_ping」を1つだけ送り、答えの後に、もう一度 `/mcp` で connected を見て、この 1 からやり直してもかまわない。送ったかどうかは、§6.1 の記録（`walk.py` では、回の終わりの「ほかに見たこと」の問い）に書く。この一歩は、下の 6（止めた後に、要求をきっかけに起動し直すかを見る）とは別で、止める前に probe を動かすためのもの。

2. 止める probe を決める。1回目は、label が host の名前だけのもの（`claude-code`、`codex`、`cursor`）。Claude Code の D の回の決め方は、下の「D2 の回」の前置きを先に読む。

3. 2段で止める。
   - (i) **止める pid を、自分で打って Enter を押す。** 番号は、直前の 1 の `pgrep` の行の出力（行頭の数字）から写す。下は形の例で、`12345` を写した番号に変える（このまま貼らない）。

     ```sh
     PID=12345
     ```

   - (ii) 次のブロックを貼る。1行目は、時刻（UTC。要約の `run` の行の時刻と同じ形）を出す。§6.1 の記録に写しておく。2行目は、その pid のコマンドラインが probe 本体（probe の絶対パスと ` serve ` で始まる）のときだけ SIGTERM を送り、そうでなければ何も送らずに `not sent: ...` と出す（コマンドラインは画面に出さない）。3行目で `PID` を空に戻す（次に止めるときに、(i) を飛ばして古い pid のまま実行しないため）。

     ```sh
     date -u +%Y-%m-%dT%H:%M:%SZ
     ps -o command= -p "${PID:?}" | grep -q "^${PROBE:?} serve " && kill -TERM "${PID:?}" || printf '%s\n' "not sent: ${PID:-?} is not a running mcp-host-probe serve"
     PID=
     ```

   - (i) を飛ばした（`PID` が空か、まだ設定していない）ときは、2行目の `ps` の側の `${PID:?}` が `PID: parameter not set`（bash では `PID: parameter null or not set`）のエラーを出し、続けて `not sent: ? is not a running mcp-host-probe serve` も出うる。どちらが出ても、何も送っていない。(i) からやり直す。
   - `not sent: <番号> ...` と出たら、何も止まっていない。pid の写し間違いか、その probe がもう終わっている。1 の一覧を見直して、(i) からやり直す。`PROBE` のパスに `(` などがあって `grep` が正規表現の誤りを出したときも、何も送らずに `not sent` になる（1 の注のとおり、エラーの行で見分ける）。
   - SIGKILL で止める回は、(ii) の2行目の `kill -TERM` を `kill -KILL` に変える。

4. **host に触らずに**待ってから、要約と一覧を見る（1行目で 60 秒待つ）。

   ```sh
   sleep 60
   "${PROBE:?}" summary "${HOSTLOG:?}"
   pgrep -lf "^${PROBE:?} serve "
   ```

   - 止めた run（`run` の行の先頭の pid が、止めた pid と同じもの）の `exit` の行が、`signal: terminated after ... ms` になっている。
   - 同じ label で、`run` の行の時刻（`@` の後）が 3 で控えた時刻より後のかたまりがあれば、host が自動で起動し直した（ログには、それより前の回の同じ label のかたまりも並んでいる。時刻で見分ける）。起動し直すまでの間隔は、そのかたまりの `run` の時刻から、3 で控えた時刻を引いたもの。そのかたまりの `messages` の行で、host が握手をやり直したかも分かる。
   - 新しいかたまりには `previous run:` の行（同じ label の前の run との間隔）も出る。SIGTERM で止めた run の後なら、`same label, ended N ms before this start (signal: terminated, exit code 0)` の N が、起動し直すまでの間隔になる。**SIGKILL で止めた run の後は、`no exit record; its last record is N ms before this start` と出て、N は止めた時刻からではなく、その run の最後の記録からの間隔**なので、3 で控えた時刻を使う。この行は、同じ label なら、別のセッション（A、B、D の回など）の run にも付く。起動し直しかどうかは、時刻で判断する。
   - なければ、このブロックをもう一度実行する（合わせて約 2 分待つ）。それでもなければ、「自分では起動し直さない（2 分の範囲で）」と書く。

5. host の画面を見る（**見るだけ。操作はしない。止めた probe の server の行だけを見て、ほかの server（自分の user 側の server を含む）の行は開かない**）。Claude Code と Codex は `/mcp`、Cursor（IDE）は設定の MCP server の一覧と、Output パネルの「MCP Logs」。止めた server がどう表示されるか（失敗、切断、再接続中など）と、ほかにメッセージが出たかを控える。見た後で、4 のブロックをもう一度実行する（画面を開いたことをきっかけに起動し直したかを見る）。

6. （任意。**モデルを呼ぶ**）host に「`probe_ping` という tool を呼んで」と送ってから、4 のブロックを実行する。host が、要求をきっかけに起動し直すか、error を見せるだけかが分かる。メモの案の relay は要求を受けたときに終わるので、その場面に近い。利用枠か課金を使う（§1.1）。

7. 4〜6 の結果で分かれる。
   - **起動し直した場合:** 新しい probe を、1〜4 と同じ形で止める（3 の (i) では、1 の一覧で見た新しい pid を打つ）。2回目からは SIGKILL にする（3 の (ii) の2行目の `kill -TERM` を `kill -KILL` に変える）。SIGKILL で止めた run には `exit` の記録が残らない（要約は `(no exit record ...)`）ので、止めた時刻は 3 で控えたものを使う。起動し直しが続く限り繰り返し、止めるのは合わせて 5 回までにする。5 回止めても起動し直すなら、そこでやめて「5 回以上」と書く。
   - **起動し直さなかった場合:** (a) SIGKILL での反応も見る。同じ host で、まだ動いている別の probe があれば、それを 1〜4 の形で、`kill -KILL` で止める（Claude Code の D の回は、下の「D2 の回」の前置きで決めた「止める2つ目」。Cursor（IDE）なら `cursor notype`（起動されていれば））。Codex のように別の probe がなければ、host を閉じ、§4.2 の 2 から開き直して、そのセッションの probe を、最初から `kill -KILL` で止め、4〜5 を行う。(b) 利用者の操作で戻せるかを見る。host の画面で、**止めた probe の server（label に対応する server 名。label が `claude-code` なら `probe`、`claude-code 32603` なら `probe-32603`）について**、起動し直す操作（再接続、有効と無効の切り替えなど）があれば、**それだけを行う。ほかの server（自分の user 側の server を含む）の行は選ばない、切り替えない**（`op` を呼ぶ server やコンテナを使う server に触ると、本物の `op` の承認ダイアログやコンテナが動きうる）。行った後、4 のブロックで、新しいかたまりができたかを見る。操作の名前と場所を控える。見つからなければ、そう書く（host を閉じて開き直せば戻る見込み。§4.1〜§4.3 の回で起動できたことからの推測）。

8. host を閉じる（Claude Code は `/exit`）。§6.1 に、止めた時刻と止め方（SIGTERM か SIGKILL か）を書き、§6.2 の 17、18 に結果を書く。

**D2 の回（Claude Code だけ。C4）**

前置き（D の回で 2 に進む前に決める）: D の要約で、`first message` が `server/discover` だった server を探す。止めるのは、そのうちの1つ（あれば `claude-code`）と、SIGKILL を試すなら2つ目。**対照として、少なくとも1つは止めずに残す。** label で決め打ちしない（`claude-code 32022` は、「2025-11-25 だけに対応」の `data` を返すので、D の時点で、いちばん省かれていそうな server でもある）。ちょうど2つなら、止めるのは1つだけにし、SIGKILL は試さない（7 の (a) を省く）。1つだけなら、それを止め、D2 からは原因を言えないと書く。どれも `server/discover` から始まっていなければ（B の後に、もう省かれていた）、D2 は行わない。

D の回で 1〜8 を済ませた後に、D と同じ起動のしかたで、もう一度起動する（§3 のターミナルで）。

```sh
cd "${CHECK:?}" && MCP_SDK_GENERATION=v2 claude
```

`/mcp` で状態を見て、`/exit` で閉じる（プロンプトは送らない。probe も止めない）。要約で、D2 の回のかたまりの `first message` を、D の回のものと server ごとに比べる。

- 止めた server だけが、D の `server/discover` から D2 の `initialize` に変わり、止めなかった対照の server が D と同じなら、運転中に終わったことが原因で「省く」状態になったと言える。
- 対照の server も `initialize` に変わったなら、止めたことではなく、D の回（error を返し、ふつうに閉じた）で省かれた可能性があり、区別できない。
- D と D2 で同じなら、この止め方では省かれない。

結果は §6.2 の 2 に、D2 の回として書く。

**自分で終わる回（フラグの回。Claude Code、Codex、Cursor（IDE）で1回ずつ）**

先に §3.5 で設定ファイルを保存しておく。host ごとに、設定ファイルを、次の2つの server だけのものに置き換える。ログは host ごとに `claude-code-exit.jsonl`、`codex-exit.jsonl`、`cursor-exit.jsonl`。

| server | フラグ | 何を見るか |
|---|---|---|
| `probe-exit` | `--exit-after 30s --exit-code 3 --exit-max 5` | 本体（モデルを呼ばない）。握手の 30 秒後に、終了コード 3 で自分から終わる。host が起動し直すか、何回、どの間隔で |
| `probe-toolexit` | `--exit-on-tool-call --exit-code 3 --exit-max 5` | 任意（7。モデルを呼ぶ）。`probe_ping` を呼ばれると、relay の形の error を返してから、終了コード 3 で終わる。呼ばれなければ、ふつうの probe として動く |

- `--exit-code 3` は既定と同じだが、読み違えないように書いておく。
- `--exit-max 5`: 自分から終わるのは、label ごとに 5 回まで。host が起動し直し続けても、6 回目に起動された probe は自分からは終わらず、ふつうの probe として動き続ける（要約の `self exit: disarmed` の行）。手で止める回の「止めるのは合わせて 5 回まで。5 回止めても起動し直すなら『5 回以上』」と同じ数になる: 6 回目の probe が出れば「5 回以上」。
- **数は、ログと label ごとに残る**（§2.1）。この回は、host ごとに専用のログを使う。**同じ host で、この回をやり直すときは、ブロックの中のログの名前（2か所の `-exit.jsonl`）を `-exit2.jsonl` のように変えてから貼り、2 の `HOSTLOG` も同じ名前にする。** 同じログのままだと、前の回の数が残り、最初から自分で終わらないことがある（要約の `self exit: disarmed` で分かる）。
- `--exit-after 30s`: host の画面で接続を確かめる時間を取りつつ、5 回の連鎖が数分で終わる長さ。時刻は `initialize` に答えた時点から数える（起動の時点からではない）。

Claude Code（`.mcp.json`）:

```sh
cat > "${CHECK:?}/.mcp.json" <<EOF
{
  "mcpServers": {
    "probe-exit": {
      "command": "${PROBE:?}",
      "args": ["serve", "--log", "${LOGDIR:?}/claude-code-exit.jsonl", "--label", "claude-code exit",
               "--exit-after", "30s", "--exit-code", "3", "--exit-max", "5"]
    },
    "probe-toolexit": {
      "command": "${PROBE:?}",
      "args": ["serve", "--log", "${LOGDIR:?}/claude-code-exit.jsonl", "--label", "claude-code toolexit",
               "--exit-on-tool-call", "--exit-code", "3", "--exit-max", "5"]
    }
  }
}
EOF
```

Codex（`.codex/config.toml`）:

```sh
cat > "${CHECK:?}/.codex/config.toml" <<EOF
[mcp_servers.probe-exit]
command = "${PROBE:?}"
args = ["serve", "--log", "${LOGDIR:?}/codex-exit.jsonl", "--label", "codex exit",
        "--exit-after", "30s", "--exit-code", "3", "--exit-max", "5"]

[mcp_servers.probe-toolexit]
command = "${PROBE:?}"
args = ["serve", "--log", "${LOGDIR:?}/codex-exit.jsonl", "--label", "codex toolexit",
        "--exit-on-tool-call", "--exit-code", "3", "--exit-max", "5"]
EOF
```

Cursor（IDE。`.cursor/mcp.json`）:

```sh
cat > "${CHECK:?}/.cursor/mcp.json" <<EOF
{
  "mcpServers": {
    "probe-exit": {
      "type": "stdio",
      "command": "${PROBE:?}",
      "args": ["serve", "--log", "${LOGDIR:?}/cursor-exit.jsonl", "--label", "cursor exit",
               "--exit-after", "30s", "--exit-code", "3", "--exit-max", "5"]
    },
    "probe-toolexit": {
      "type": "stdio",
      "command": "${PROBE:?}",
      "args": ["serve", "--log", "${LOGDIR:?}/cursor-exit.jsonl", "--label", "cursor toolexit",
               "--exit-on-tool-call", "--exit-code", "3", "--exit-max", "5"]
    }
  }
}
EOF
```

手順（host ごとに。終えたら、次の host の設定ファイルを置き換えて、1 から）:

1. **最初の host の前に1回、§3.5 の保存のブロックを実行する**（フラグの回の最初の置き換えより前でないと、保存の意味がない。2回目からは何もしない）。そのうえで、その host の設定ファイルを、上のブロックで置き換える（§3 のターミナルで）。
2. 2つ目のターミナル（この節の「準備: 2つ目のターミナル」。Cursor（IDE）なら §3 のターミナルでよい）で、見るログを決める。下は Claude Code の場合。Codex なら `codex-exit.jsonl`、Cursor（IDE）なら `cursor-exit.jsonl` に変えてから実行する（ファイルは、host が probe を起動するまでできない）。

   ```sh
   HOSTLOG="${LOGDIR:?}/claude-code-exit.jsonl"
   ```

3. host を起動する。Claude Code は §3 のターミナルで、環境変数を付けずに `cd "${CHECK:?}" && claude`（D2 の後）。Codex は `cd "${CHECK:?}" && codex`。Cursor（IDE）は §4.3 の 2 のとおり `CHECK` を開く。trust と、`probe-exit`、`probe-toolexit` の承認（有効化）を許可する。Cursor では、この2つだけを有効にする（ほかの server の行には触らない）。§4.2 の 6 で、Codex は最初の発言がないと server を起動しないと分かっていれば、ここでも発言が要る（モデルを呼ぶ）。
4. MCP server の状態を見る（`/mcp` など。プロンプトは送らない）。`probe-exit` が接続済みになったら、**host に触らずに**、2 で `HOSTLOG` を決めたターミナルで、待ってから要約を見る（1行目で 60 秒待つ）。

   ```sh
   sleep 60
   "${PROBE:?}" summary "${HOSTLOG:?}"
   ```

5. 要約の、label が `<host> exit`（`claude-code exit` など）のかたまりを読む。このログは、この回のためだけのものなので、ほかのセッションの run は入っていない（やり直しで同じログを使った場合を除く）。
   - 最初のかたまりに `self exit: armed: 30000 ms after the initialize reply with exit code 3; earlier self exits with this label: 0 of 5` と、`exit: self: exit-after after N ms, exit code 3` が出ていれば、probe は自分から終わった（N は起動からの時間）。`exit` の行がまだ `(no exit record ...)` なら、握手がまだか、30 秒がたっていない。4 のブロックをもう一度実行する。
   - 同じ label の2つ目以降のかたまりがあれば、host が自動で起動し直した。`previous run: same label, ended N ms before this start (self: exit-after, exit code 3)` の N が、起動し直すまでの間隔。`messages` の行で、host が握手をやり直したかも分かる。
   - `self exit: disarmed: the log held 5 self exits with this label (--exit-max 5)` のかたまりがあれば、host は 5 回起動し直した。「5 回以上」と書く（この probe は自分からは終わらず、host を閉じると終わる）。
   - 最後のかたまりが `exit: self: exit-after ...` で終わり、その後に4のブロックを2回続けて実行しても（約 2 分）新しいかたまりが出なければ、そこで止んだ。1回も起動し直していなければ「自分では起動し直さない（2 分の範囲で）」、k 回なら「k 回起動し直して止んだ」と書く。
   - `self exit: disarmed: cannot count the earlier self exits in the log: ...` なら、ログが読めず、自分からは終わらない。ログの名前を変えて（上のやり直しのとおり）、1 からやり直す。
   - label が `<host> toolexit` のかたまりは、7 を行うまでは、ふつうの probe（`self exit: armed: on a call of probe_ping with exit code 3; ...`）。
6. host の画面を見る（**見るだけ。`probe-exit` の行だけを見て、ほかの server の行は開かない**）。終わった server がどう表示されるか（失敗、切断、再接続中など）と、ほかにメッセージが出たかを控える。見た後で、4 のブロックをもう一度実行する（画面を開いたことで起動し直したか）。自動で起動し直さなかったなら、手で止める回の 7 の (b) と同じように、**`probe-exit` についてだけ**、起動し直す操作（再接続、有効と無効の切り替えなど）があれば行い、4 のブロックで新しいかたまりを見る（起動し直した probe は、まだ 5 回に達していなければ、また 30 秒で自分から終わる）。操作の名前と場所を控える。
7. （任意。**モデルを呼ぶ**）host に「`probe-toolexit` の `probe_ping` という tool を1回だけ呼んで」と送ってから、4 のブロックを実行する。label が `<host> toolexit` のかたまりに、`messages` の `tools/call` と、`exit: self: exit-on-tool-call after N ms, exit code 3` が出る。`probe-exit` も同じ名前の tool（`probe_ping`）を出しているので、モデルが `probe-exit` の側を呼ぶことがある（害はない。ふつうの応答が返るだけ）。`tools/call` が、label `<host> toolexit` のかたまりの `messages` の行に届いたかを確かめる。`<host> exit` の側に届いていたら、呼び直させるかは任意。host の画面で、error の文（`mcp-host-probe: the hub is not available (a simulated relay failure); the server exits now`）が、利用者とモデルにどう見えたかを控える。同じ label の新しいかたまり（`previous run:` つき）ができれば、host は起動し直した（自分で、か、次の要求をきっかけに、かは時刻で見る）。もう一度呼ばせるかは任意（モデルが何度も呼んでも、`--exit-max 5` で止まる）。利用枠か課金を使う（§1.1）。
8. host を閉じる（Claude Code は `/exit`）。2 のターミナルで、残っていないかを見る。何も出なければ、残っていない。

   ```sh
   pgrep -lf "^${PROBE:?} serve "
   ```

   出たら、その host を閉じたかを確かめ、もう一度見る。host を閉じても残る probe は、手で止める回の 3 の形で止める（この回の probe は `--linger` を付けていないので、SIGTERM で終わる）。
9. §6.1 に、host の版、起動のしかた、置き換えた設定（`probe-exit`、`probe-toolexit`）を書く。§6.2 の 22（7 を行ったなら 23 も）に結果を書き、17、18（手で止める回）と比べる。

全部の host を終えたら、§4.9 に進む（設定ファイルは §4.9 のものに置き換えるので、ここでは戻さない）。

### 4.8 host の閉じ方を変える（C7。ふつうの閉じ方はフラグの回、変種は全部の回）

設計メモの案では、relay は、stdin が閉じたときも（メモの §6.7。待っている要求を 1 秒待ち、session があれば期限 1 秒の DELETE を送る）、SIGINT、SIGTERM、SIGHUP を受けたときも（メモの §9.1。全体で約 1 秒）、穏やかに止まる。host が実際にどれで止めるか、その後に何をするかを、閉じ方ごとに見る（メモの §0.8 の C7）。§4.1〜§4.4 の回の要約の `exit` の行は、ふつうの閉じ方（`/exit`、アプリの終了など）での、host の最初の動きになっている。ここでは、`--linger` で最初の動きの後を見て、閉じ方も変える。

**この手順で分かること、分からないこと**

- `--linger` を付けた probe は、host が止めても（stdin を閉じるか、最初の signal）、決めた時間だけ動き続け、その間に host が送る signal と stdin の終わりを時刻つきで記録する。SIGKILL は記録できないが、250 ms ごとの heartbeat から、時刻の幅が分かる（§2.2）。host の最初の動き、その後の手と時刻、host が relay の停止の時間（stdin の終わりから約 2 秒、signal から約 1 秒。メモの §6.7、§9.1）を待つかが分かる。
- linger の上限は 60 秒。60 秒たっても host が何もしなければ、「60 秒以上待つ」か「待たずに先に終わった」としか分からない。
- probe が linger を過ごしきった（`exit: ... after lingering N ms`）とき、host が待っていたのか、host が先に終わって probe だけが残っていたのかは、要約からは区別できない。手順の 5 で、閉じた直後の host の側と `pgrep` を見て、区別する。
- Ctrl+C とタブを閉じる変種では、signal が host から送られたのか、端末から前景の process group の全部に届いたのかを、記録からは区別できない（どちらも `signal: interrupt` や `signal: hangup` になる）。
- **linger 中の probe には、自分で signal を送らない。** 2回目からの signal は記録されるだけで、probe は止まらない。自分で送った signal も、host が送ったものと同じ形で `after the stop:` の行に残り、見分けられなくなる。

**設定ファイル。** host ごとに、次の2つの server だけのものに置き換える（先に §3.5 で保存しておく）。ログは host ごとに `claude-code-linger.jsonl`、`codex-linger.jsonl`、`cursor-linger.jsonl`。

| server | フラグ | 何を見るか |
|---|---|---|
| `probe-linger60` | `--linger 60s` | 上限の 60 秒。host が、最初の動きの後に、いつ何をするか（SIGTERM を送るか、SIGKILL に進むか） |
| `probe-linger2` | `--linger 2s` | relay の stdin の終わりでの停止（約 2 秒。メモの §6.7）と同じ長さ。止まるのに 2 秒かかる server を、host が SIGKILL せずに終わらせるか |

Claude Code（`.mcp.json`）:

```sh
cat > "${CHECK:?}/.mcp.json" <<EOF
{
  "mcpServers": {
    "probe-linger60": {
      "command": "${PROBE:?}",
      "args": ["serve", "--log", "${LOGDIR:?}/claude-code-linger.jsonl", "--label", "claude-code linger60",
               "--linger", "60s"]
    },
    "probe-linger2": {
      "command": "${PROBE:?}",
      "args": ["serve", "--log", "${LOGDIR:?}/claude-code-linger.jsonl", "--label", "claude-code linger2",
               "--linger", "2s"]
    }
  }
}
EOF
```

Codex（`.codex/config.toml`）:

```sh
cat > "${CHECK:?}/.codex/config.toml" <<EOF
[mcp_servers.probe-linger60]
command = "${PROBE:?}"
args = ["serve", "--log", "${LOGDIR:?}/codex-linger.jsonl", "--label", "codex linger60",
        "--linger", "60s"]

[mcp_servers.probe-linger2]
command = "${PROBE:?}"
args = ["serve", "--log", "${LOGDIR:?}/codex-linger.jsonl", "--label", "codex linger2",
        "--linger", "2s"]
EOF
```

Cursor（IDE。`.cursor/mcp.json`）:

```sh
cat > "${CHECK:?}/.cursor/mcp.json" <<EOF
{
  "mcpServers": {
    "probe-linger60": {
      "type": "stdio",
      "command": "${PROBE:?}",
      "args": ["serve", "--log", "${LOGDIR:?}/cursor-linger.jsonl", "--label", "cursor linger60",
               "--linger", "60s"]
    },
    "probe-linger2": {
      "type": "stdio",
      "command": "${PROBE:?}",
      "args": ["serve", "--log", "${LOGDIR:?}/cursor-linger.jsonl", "--label", "cursor linger2",
               "--linger", "2s"]
    }
  }
}
EOF
```

| host | (0) ふつうの閉じ方（フラグの回） | (1)、(2) 閉じ方の変種（全部の回） |
|---|---|---|
| Claude Code | `/exit` | (1) Ctrl+C（終わるまで押す。1回押すたびに、下の「Ctrl+C の回」のとおり要約を見る）、(2) host が動いているターミナルのタブを閉じる |
| Codex | ふつうの終了（§4.2 の 5 と同じ） | (1) Ctrl+C（同上）、(2) ターミナルのタブを閉じる |
| Cursor（IDE） | アプリを終了する（§4.3 の 5 と同じ） | (1) ウィンドウを閉じる（アプリは終了しない）、(2) 設定の MCP server の一覧で、`probe-linger60` と `probe-linger2` を無効にする（ウィンドウは開いたまま。ほかの server の行には触らない）。(2) は Cursor の回の最後に行う |
| cursor-agent | 対象外（`agent mcp list-tools` は自分で終わる。§4.4 の記録の `exit` の行が、そのまま結果になる） | 対象外 |

手順:

1. (0) はフラグの回で、§4.9 の後に行う。(1)、(2) は全部の回で、その host の全部の回の最後に行う。Claude Code は、どれも §4.1 の A、B、D、D2 の後、Codex と Cursor（IDE）は §4.2、§4.3 の回（変種の回を含む）の後。§3 のターミナルで、§3.5 の保存のブロックを実行してから（2回目からは何もしない）、その host の設定ファイルを上のブロックで置き換える。
2. §3 のターミナルで、見るログを決める。下は Claude Code の場合。Codex なら `codex-linger.jsonl`、Cursor（IDE）なら `cursor-linger.jsonl` に変えてから実行する。

   ```sh
   HOSTLOG="${LOGDIR:?}/claude-code-linger.jsonl"
   ```

3. 閉じ方ごとに1回、host を起動する。Claude Code と Codex は、§4.7 の「準備: 2つ目のターミナル」と同じように、変数を入れた2つ目のタブで起動する（タブを閉じる変種で、§3 のターミナルを失わないため）。起動の行は、§4.1 の A（Claude Code は環境変数を付けない）、§4.2 の 2、§4.3 の 2 と同じ。`probe-linger60` と `probe-linger2` の承認（有効化）を許可する（Cursor では、この2つだけを有効にする）。
4. MCP server の状態を見る（プロンプトは送らない）。
5. 表の閉じ方で閉じる。タブを閉じるときに確認のダイアログが出たら、閉じるほうを選ぶ。**閉じたら、すぐに** §3 のターミナルで次のブロックを実行し、時刻と、残っている probe を見る。あわせて、host が終わったか（Claude Code と Codex は、プロンプトが戻ったか、タブが閉じたか。Cursor は、アプリかウィンドウが消えたか）を控える。

   ```sh
   date -u +%Y-%m-%dT%H:%M:%SZ
   pgrep -lf "^${PROBE:?} serve "
   ```

   - host がもう終わっているのに、`linger60` の probe が出れば、host は probe が終わるのを待たずに先に終わった（probe だけが、linger の間、残っている）。`linger2` は 2 秒で終わるので、このブロックには、まず間に合わない（7 で `killed:` の有無だけを見る）。
   - host がまだ終わっていなければ、host が終わったときに、このブロックをもう一度実行して、時刻を控える。
6. 閉じてから 70 秒待って（linger の上限 60 秒より長く）、要約と一覧を見る（1行目で 70 秒待つ）。

   ```sh
   sleep 70
   "${PROBE:?}" summary "${HOSTLOG:?}"
   pgrep -lf "^${PROBE:?} serve "
   ```

   最後の行が何も出さなければ、残っていない。出たら、その host を閉じたかを確かめ、このブロックをもう一度実行する。
   - linger は、最初に止められてから決まった時間（最大 60 秒）で必ず終わる。そのため、閉じてから 70 秒たっても残る probe は、ふつうは linger 中ではなく、**host に一度も止められていない probe** で、それ自体が結果になる。先に要約で、その probe（`pgrep` の行の pid が、`run` の行の先頭の pid と同じかたまり）に `stop:` の行がないことを確かめ、§6.2 の 19 に「host は止めなかった」と書く。
   - そのうえで、§4.7 の手で止める回の 3 の形（probe 本体のときだけ signal を送る行）で、(ii) の2行目の `kill -TERM` を `kill -KILL` に変えて止める。SIGTERM は使わない（自分で送った signal が `stop:` の記録になり、host が送ったものと見分けられなくなる）。SIGKILL の後、そのかたまりの `exit` の行は `(no exit record ...)` になるので、§6.1 に、止めた時刻（3 の (ii) の1行目の出力）と、自分で SIGKILL したことを書く。
   - 例外: そのかたまりに `stop:` の行があれば、host が閉じてから 10 秒より後に止めた probe で、まだ linger 中。止めずに、`stop:` から 60 秒たつまで待ち、このブロックをもう一度実行する（その `stop:` も結果として 19 に書く）。
7. 要約の、その回のかたまり（label が `<host> linger60` と `<host> linger2` で、`run` の時刻が、その回の host の起動の後、5 で控えた閉じた時刻より前のもの）を読む。いちばん後ろのかたまりとは限らない: 閉じる途中で probe が終わり、host が起動し直すと（Ctrl+C の1回目の後など）、同じ label の、より新しいかたまりができる。そのかたまりは、host が起動し直したものとして控える（`previous run:` の行で間隔が分かる）。
   - `stop: <理由> after N ms; the probe lingered`: host の最初の動き。`stdin_eof` なら stdin を閉じた、`signal: terminated` などなら signal。N は起動からの時間。
   - `after the stop:`: 最初の動きの後に来たもの（`signal: terminated at +A ms`、`stdin_eof at +A ms` など。A は最初の動きからの時間）。`nothing (no further signal, no end of stdin)` なら、何も来なかった。
   - `heartbeats:` と `killed: between +A ms and +B ms after the stop (...)`: `killed` の行があれば、最初の動きの A〜B ms 後に、probe は SIGKILL で止められた（`exit` の行は `(no exit record ...)`）。行の中の「or the process is still running」には、6 の `pgrep` で答える。
   - `exit: <理由> after N ms, exit code 0, after lingering M ms`: probe は linger を過ごしきり、自分で終わった。host が待っていたのか、先に終わっていたのかは、5 で控えたことで見分ける（`probe-linger60` で。下の項）。
   - relay に当てはめる: **`probe-linger2` は `killed:` の行の有無だけで読む。** `killed:` の行がなく、`exit: ... after lingering 2000 ms` で終わったなら、relay の stdin の終わりでの停止（約 2 秒）は、SIGKILL で切られない。`killed:` の B が 2000 ms より小さければ、切られうる（signal での停止は約 1 秒。メモの §9.1）。5 の `date` と `pgrep` は、2 秒の窓には、まず間に合わないので、`probe-linger2` の読み方の条件にしない。
   - **host が子（server）の終わりを待つ作りかは、`probe-linger60` で読む。** host のプロンプトが戻った（タブが閉じた、アプリかウィンドウが消えた）時点の 5 の `pgrep` に `linger60` が出ていれば、host は待たずに先に終わった。出ていなければ、host は待ったか、その前に止めた（`killed:` の行で分かる）。`probe-linger60` の `after the stop:` と `killed:` で、host が何秒で次の手に進むかも分かる。
8. §6.1 に閉じ方を書き、§6.2 の 19 に、閉じ方ごとに、7 の行と、5 で控えたこと（host が先に終わったか）を書く。

**Ctrl+C の回:** Claude Code は、Ctrl+C の1回目で入力を消し、2回目で終わる作りとされる【推測】。端末の Ctrl+C が、前景の process group の全部に SIGINT として届く作りなら、1回目で probe（将来の relay）に `signal: interrupt` が届く。そうなると、relay が「1回目で穏やかに止まる」（メモの §9.1）では、入力を消しただけで relay が終わる（C7 と C8 の両方に効く）。linger の probe は止められても残るので、`pgrep` では見分けられない。1回押すたびに、§3 のターミナルで要約を見る。その回のかたまりに `stop: signal: interrupt ...` の行が出ていれば、その回までの Ctrl+C の SIGINT が probe に届いている。何回目で出たかを控える。2回目からの SIGINT は、`after the stop:` の行に並ぶ。host がまだ動いているのに `stop:` の行が出たなら、そのことも書く。**linger の間に見た要約では、`killed:` の行と `exit: (no exit record ...)` が出るが、意味はない**（probe はまだ linger の途中で、`exit` の記録が書かれていないだけ）。SIGKILL かどうかは、host が終わってから、6 の 70 秒後の要約で読む。

```sh
"${PROBE:?}" summary "${HOSTLOG:?}"
```

Cursor（IDE）の (2) は、Cursor の回の最後に行う。(2) の後は、§7 の片付けのとおり、無効のままでよい。

全部の host で (0) を終えたら、フラグの回は終わり。§3.5 で設定ファイルを戻す（全部の回を行わないなら、戻さなくてよい）。(1)、(2) を終えたときも、§3.5 で戻す（その host の全部の回の最後なら、戻さなくてよい）。

### 4.9 起動の待ちを打ち切る時間（C3。フラグの回）

設計メモの案では、relay は、`server/discover` にはすぐ答えるが、`initialize` には hub が ready になってから答える（メモの §5.5、§10.2）。relay が hub を待つ上限は、既定の設定の docker 方式で約 140 秒（1Password の承認を待つ時間を含む。メモの §5.5）。host がそれより短く待ちを打ち切ると、relay は終わり、hub は起動を続ける案になっている（メモの §5.5。lock の持ち方はメモの §14 の B1 で、ユーザーの判断がまだ）。打ち切りの時間と、その後の host の動きは、メモの §14 の B1（lock の持ち方）の材料になる（メモの §0.8 の C3）。

**この手順で分かること、分からないこと**

- 分かる: host が `initialize` の応答をどれだけ待つか。打ち切るなら、何秒で、どう打ち切るか（stdin を閉じる、signal、SIGKILL、取り消しの通知を送るだけ）。打ち切った後に、その server を起動し直すか。待つ間に host の画面に何が出て、ほかの操作が止まるか。
- probe は、`initialize` の要求が届いた時刻から数える。host が probe を起動した時点から数えるなら、その差は要約に出ない（生のログの、`start` の行と最初の `recv` の行の `time` の差。ふつうは小さい【推測】）。
- SIGKILL の時刻は、1 秒の幅でしか分からない（待たせている間の heartbeat が 1 秒ごと）。
- host が先に取り消し（`notifications/cancelled`）を送り、後で probe を止めると、`initialize` の行は止めた時刻を、`during the delay:` の行は取り消しの時刻を示す。取り消しの `requestId` は記録しないので、どの要求の取り消しかは突き合わせない。

**設定ファイル。** host ごとに、次の3つの server だけのものに置き換える（保存は §3.5 で済んでいる）。ログは host ごとに `claude-code-delay.jsonl`、`codex-delay.jsonl`、`cursor-delay.jsonl`。Codex は、`startup_timeout_sec` を足した2回目（`codex-delay2.jsonl`）も行う。

| server | フラグ | 何を見るか |
|---|---|---|
| `probe-delay150` | `--initialize-delay 150s` | 長い回。relay の最悪の起動（既定の docker 方式で約 140 秒。メモの §5.5）より少し長い。host が打ち切るなら、その時間と打ち切り方。打ち切らずに答えを受け取れば「150 秒以上待つ」 |
| `probe-delay4` | `--initialize-delay 4s` | 短い回。Claude Code の「stdio の server の起動に 3 秒より長くかかると、新しい版で接続しないことがある」（§10）に当たる長さ。Codex の既定（10 秒）より短いので、数秒の待ちでは何も起きないことも確かめられる |
| `probe-nodelay` | なし | 対照。同じセッションで、遅らせていない server がどう見えるか（Claude Code の `/mcp` の Protocol の行など）。host が server を1つずつ起動して待つ作りなら、この server の `run` の時刻が、ほかの server の応答や打ち切りの後になる |

Claude Code（`.mcp.json`）:

```sh
cat > "${CHECK:?}/.mcp.json" <<EOF
{
  "mcpServers": {
    "probe-nodelay": {
      "command": "${PROBE:?}",
      "args": ["serve", "--log", "${LOGDIR:?}/claude-code-delay.jsonl", "--label", "claude-code nodelay",
               "--record-env", "MCP_PROTOCOL_NEGOTIATION", "--record-env", "MCP_SDK_GENERATION"]
    },
    "probe-delay4": {
      "command": "${PROBE:?}",
      "args": ["serve", "--log", "${LOGDIR:?}/claude-code-delay.jsonl", "--label", "claude-code delay4",
               "--record-env", "MCP_PROTOCOL_NEGOTIATION", "--record-env", "MCP_SDK_GENERATION",
               "--initialize-delay", "4s"]
    },
    "probe-delay150": {
      "command": "${PROBE:?}",
      "args": ["serve", "--log", "${LOGDIR:?}/claude-code-delay.jsonl", "--label", "claude-code delay150",
               "--record-env", "MCP_PROTOCOL_NEGOTIATION", "--record-env", "MCP_SDK_GENERATION",
               "--initialize-delay", "150s"]
    }
  }
}
EOF
```

Codex（`.codex/config.toml`。1回目）:

```sh
cat > "${CHECK:?}/.codex/config.toml" <<EOF
[mcp_servers.probe-nodelay]
command = "${PROBE:?}"
args = ["serve", "--log", "${LOGDIR:?}/codex-delay.jsonl", "--label", "codex nodelay"]

[mcp_servers.probe-delay4]
command = "${PROBE:?}"
args = ["serve", "--log", "${LOGDIR:?}/codex-delay.jsonl", "--label", "codex delay4",
        "--initialize-delay", "4s"]

[mcp_servers.probe-delay150]
command = "${PROBE:?}"
args = ["serve", "--log", "${LOGDIR:?}/codex-delay.jsonl", "--label", "codex delay150",
        "--initialize-delay", "150s"]
EOF
```

Codex（2回目。`probe-delay150` に `startup_timeout_sec = 180` を足したものだけ）:

```sh
cat > "${CHECK:?}/.codex/config.toml" <<EOF
[mcp_servers.probe-delay150]
command = "${PROBE:?}"
args = ["serve", "--log", "${LOGDIR:?}/codex-delay2.jsonl", "--label", "codex delay150 timeout180",
        "--initialize-delay", "150s"]
startup_timeout_sec = 180
EOF
```

- `startup_timeout_sec` は、server ごとの項目（`[mcp_servers.probe-delay150]` の中）に書いた。**この位置と名前は、ドキュメントで確かめていない【推測】。** 行う前に、Codex のドキュメント（config reference）で確かめるとよい。結果からも見分けられる（1回目が約 10 秒で打ち切られていたときだけ。5 の最後の項）: 150 秒待って答えを受け取れば（5 の見方で、`notifications/initialized` が続けば）効いた。約 10 秒で打ち切られれば、効いていない（位置か名前が違う）。Codex が設定の読み込みでエラーを出したら、そのエラーを控え、ドキュメントで確かめてから、ログの名前（`codex-delay2.jsonl`）を変えてやり直す。
- 180 にしたのは、遅らせる 150 秒より長く、メモの §10.4 の案内（「`startup_timeout_sec` を 150 以上にする」）にも合うため。

Cursor（IDE。`.cursor/mcp.json`）:

```sh
cat > "${CHECK:?}/.cursor/mcp.json" <<EOF
{
  "mcpServers": {
    "probe-nodelay": {
      "type": "stdio",
      "command": "${PROBE:?}",
      "args": ["serve", "--log", "${LOGDIR:?}/cursor-delay.jsonl", "--label", "cursor nodelay"]
    },
    "probe-delay4": {
      "type": "stdio",
      "command": "${PROBE:?}",
      "args": ["serve", "--log", "${LOGDIR:?}/cursor-delay.jsonl", "--label", "cursor delay4",
               "--initialize-delay", "4s"]
    },
    "probe-delay150": {
      "type": "stdio",
      "command": "${PROBE:?}",
      "args": ["serve", "--log", "${LOGDIR:?}/cursor-delay.jsonl", "--label", "cursor delay150",
               "--initialize-delay", "150s"]
    }
  }
}
EOF
```

手順（フラグの回で、§4.7 の自分で終わる回の後に。Claude Code は D2 の後。host ごとに。Codex は1回目の後に2回目。2回目は、1回目が約 10 秒で打ち切られたときだけ。5 の最後の項）:

1. その host の設定ファイルを、上のブロックで置き換える（§3 のターミナルで）。
2. 2つ目のターミナル（§4.7 の「準備: 2つ目のターミナル」。Cursor（IDE）なら §3 のターミナルでよい）で、見るログを決める。下は Claude Code の場合。Codex の1回目は `codex-delay.jsonl`、2回目は `codex-delay2.jsonl`、Cursor（IDE）は `cursor-delay.jsonl` に変えてから実行する。

   ```sh
   HOSTLOG="${LOGDIR:?}/claude-code-delay.jsonl"
   ```

3. host を起動する。Claude Code は、§3 のターミナルで、B と同じ環境変数を付けて起動する（runtime を `v2` に固定し、新しい版を尋ねる形にして、「3 秒」の決まりに当たりうる形で測る。D2 の後）。Codex は `cd "${CHECK:?}" && codex`、Cursor（IDE）は §4.3 の 2 のとおり `CHECK` を開く。trust と、3つの server（Codex の2回目は1つ）の承認（有効化）を許可する。Cursor では、この3つだけを有効にする。

   ```sh
   cd "${CHECK:?}" && MCP_SDK_GENERATION=v2 MCP_PROTOCOL_NEGOTIATION=auto claude
   ```

4. 起動したら、すぐに、2 で `HOSTLOG` を決めたターミナルで次のブロックを実行する（1行目で 170 秒待つ。`probe-delay150` が答える 150 秒の後まで）。待つ間に、host の画面を、起動から約 30 秒と約 2 分の2回見る（`/mcp` など。**プロンプトは送らない**）。`probe-delay150` がどう表示されるか（接続中、失敗など）、host のほかの操作（入力、`/mcp` を開くなど）ができるかを控える。

   ```sh
   sleep 170
   "${PROBE:?}" summary "${HOSTLOG:?}"
   ```

   遅らせる時間は、probe の起動からではなく、`initialize` の要求が届いた時から数える。host が server を遅れて起動した（Codex で最初の発言まで起動しない、など）ときは、170 秒では足りないことがある。`probe-delay150` の `initialize:` の行が `not answered, and no exit record: ... or still running` のままか、`initialize:` の行がまだないときは、このブロックをもう一度実行する。

5. 要約を読む（このログは、この回だけのもの）。
   - `probe-delay150`（label `<host> delay150`）の `initialize:` の行:
     - `requested X, answered Y after N ms (--initialize-delay)`: host は打ち切らずに N ms（約 150000）待ち、答えを受け取った。「150 秒以上待つ」と書く。ただし、`during the delay:` の行に `notifications/cancelled at +A ms` があれば、host は A ms で要求を取り消していた（probe を止めずに諦めた）。そのときは「A ms で取り消し、probe は止めない」と書く。
     - **`answered ... after N ms` でも、host が答えを受け取ったとは限らない。** host が、待つのを内部でやめ、probe を止めず、取り消しも送らなければ、probe は 150 秒後に答えを書き、要約は同じ `answered ...` になる。`messages` の行で、`initialize` の後に `notifications/initialized`（と `tools/list`）が続いているかを見る。続いていれば、host は答えを受け取った（「150 秒以上待つ」）。続いていなければ、host は答えを受け取る前に、probe を止めずに諦めていた可能性がある。4 で控えた画面の表示（失敗と出た時刻など）と合わせて、「N 秒より前に失敗と表示、probe は止めない」のように書く。`probe-delay4` も同じ。
     - `requested X, not answered: the host stopped the probe (<理由>) after waiting N ms`: host は N ms で打ち切った。`<理由>` が `stdin_eof` なら stdin を閉じた、`signal: terminated` などなら signal。
     - `requested X, not answered, and no exit record: killed between +A ms and +B ms after the request (...), or still running`: 要求の A〜B ms 後に SIGKILL で止められた（1 秒の幅）。または、まだ動いている（7 の `pgrep` で見分ける）。
     - `initialize:` の行がなければ、host は `initialize` を送っていない（`first message` と `messages` の行を見る）。
   - `during the delay:` の行: 待たせている間に届いたメッセージと、要求からの時刻（`no message arrived` なら、何も届いていない）。`server/discover` には、待たずに答えている（relay の案と同じ。メモの §10.2）。
   - `probe-delay4` の `initialize:` の行は、ふつうは `answered ... after 4000 ms (--initialize-delay)` 前後になる（受け取ったかは、上と同じく `messages` の行で見る）。打ち切られていれば、そう書く。
   - Codex の2回目（`startup_timeout_sec = 180`）で、キーが効いたかが分かるのは、1回目の `probe-delay150` が約 10 秒で打ち切られた（または、上の見方で、約 10 秒で諦めていた）ときだけ。1回目がすでに 150 秒待って答えを受け取っていたなら、2回目からは何も言えない（そう書く。2回目は省いてよい）。
   - 同じ label の、後のかたまり（`previous run:` の行つき）があれば、host は打ち切った後に起動し直した。新しい probe も、最初の `initialize` をまた遅らせる。起動し直しが続くなら、2つ目のかたまりを見たところで host を閉じ、そう書く。
   - `probe-nodelay` の `run` の時刻が、ほかの2つと同じころなら、host は server を並べて起動している。
6. Claude Code だけ: 3 の環境変数が probe に届いたかは、要約の `env values` の行に `MCP_PROTOCOL_NEGOTIATION` と `MCP_SDK_GENERATION` が出ているかで分かる。`/mcp` で、`probe-nodelay` と `probe-delay4` の詳細を開き、**Protocol** の行を比べる（§4.1 の A の 4）。`probe-nodelay` にあり、`probe-delay4` にないなら、「3 秒」の決まりに当たった。`probe-nodelay` にもないなら、この回からは言えない（probe は 2026-07-28 の server として答えないので、どの probe にも Protocol の行が出ないことがありうる【推測】）。
7. host を閉じる（Claude Code は `/exit`）。2 のターミナルで、残っていないかを見る。何も出なければ、残っていない。

   ```sh
   pgrep -lf "^${PROBE:?} serve "
   ```

   出たら、その host を閉じたかを確かめ、もう一度見る。host を閉じても残る probe は、§4.7 の手で止める回の 3 の形で止める（この回の probe は `--linger` を付けていないので、SIGTERM で終わる）。
8. cursor-agent（任意。Cursor（IDE）の回の後に、同じ設定のまま）: `probe-delay150` の tool の一覧を取り、返ってくるまでの時間と、出たものを控える。その後、`cursor-delay.jsonl` の要約で、時刻が新しい `cursor delay150` のかたまりを 5 のとおりに読む（IDE の回のかたまりとは、`run` の時刻で見分ける。そのかたまりの `previous run:` の行は、IDE の回の run を指していて、起動し直しではない）。

   ```sh
   cd "${CHECK:?}" && agent mcp list-tools probe-delay150
   ```

9. §6.1 に、host の版、起動のしかた（Claude Code は環境変数も）、置き換えた設定を書き、§6.2 の 20 に結果を書く。

全部の host を終えたら、§4.8 の (0) に進む（設定ファイルは §4.8 のものに置き換えるので、ここでは戻さない）。

## 5. 記録の読み方

```sh
"${PROBE:?}" summary "${LOGDIR:?}/claude-code.jsonl"
```

ログは host ごとに分かれている（`claude-code.jsonl`、`codex.jsonl`、`cursor.jsonl`、`cursor-ide.jsonl`。Cursor の変種の回を行ったなら `cursor-ide-variants.jsonl` も。§4.7 の前に分けたなら `cursor-agent.jsonl` も）。フラグの回は、確認ごとに別のログ（`<host>-exit.jsonl`、`<host>-delay.jsonl`、`codex-delay2.jsonl`、`<host>-linger.jsonl`。`<host>` は `claude-code`、`codex`、`cursor`）。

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
  env HOME:              /Users/<user>
  env TMPDIR:            /var/folders/<...>/T/
  env XDG_STATE_HOME:    (not passed)
  env XDG_CONFIG_HOME:   (not passed)
  env XDG_RUNTIME_DIR:   (not passed)
  env CLAUDE_PROJECT_DIR: (not passed)
  exit:                  stdin_eof after 5123 ms, exit code 0
```

（上は、手で作った入力を macOS 向けのバイナリに流したときの出力をもとにした例で、host の実測ではない。パス、`lookup op`、`env`、`exit` の行は、説明のために書き換えてある。`env HOME:` から `env CLAUDE_PROJECT_DIR:` までの6行と、`exit` の行の `, exit code 0` は、PR #39 で増えたもので、2026-12-05 に `tools/mcp-host-probe/summary.go` の文面に合わせて手で書き足した。この部分は、probe を実行して出したものではない。フラグを使った回では、`label` の後に `previous run:` と `self exit:`、`initialize` の後に `during the delay:`、`env` の行の後に `stop:`、`after the stop:`、`heartbeats:`、`killed:` の行が出ることがある（下の表）。）

| 行 | 読み方 | §6.2 のどの項目か |
|---|---|---|
| `previous run` | 同じログの、同じ label の、前の run との関係（PR #39 から。フラグなしでも出る）。`same label, ended N ms before this start (<理由>, exit code C)` は、前の run が終わってから N ms 後に、この run が起動したこと。`same label, no exit record; its last record is N ms before this start` は、前の run に終わりの記録がない（SIGKILL か、まだ動いている）ので、N は前の run の最後の記録からの間隔（止められた時刻からではない。§4.7 の手で止める回では、控えた時刻を使う）。`same label, still running when this run started (...)` は、前の run がまだ動いていた。**host が起動し直したとは限らない**: 同じ label なら、別のセッションの run にも付く（Claude Code の A、B、D の回は、同じログと label を使う）。起動し直しかは、時刻と、自分が行った手順で判断する。フラグの回のログは、確認ごとに専用なので、別のセッションとは混ざらない | 17、18、20、22、23 |
| `self exit` | 自分から終わるか（`--exit-after`、`--exit-on-tool-call` のときだけ出る）。`armed: <きっかけ> with exit code C; earlier self exits with this label: k of n` は、自分から終わる設定で、前に k 回終わっている。`disarmed: the log held n self exits with this label (--exit-max n)` は、上限に達したので、自分からは終わらない（ふつうの probe として動く）。`disarmed: cannot count ...` は、ログが読めないので、自分からは終わらない | 22、23 |
| `client` | host が名乗った名前と版（`initialize` の `clientInfo`、または `_meta` の `clientInfo`） | 1 |
| `first message` | 最初に届いたメッセージ。`initialize (protocolVersion X)` なら従来の方式、`server/discover (_meta protocolVersion X)` なら 2026-07-28 の方式。`(none ...)` は、起動しただけで何も送らなかった。ほかのメソッド名なら、その名前を控える | 2、3 |
| `server/discover` | probe が返した error の code と、**その次に届いたメッセージ**。`next: initialize (...)` なら、host は `initialize` に戻った。`next: nothing` なら、戻らなかった（`exit` の行で、stdin を閉じたのか、signal で止めたのかを見る。別のかたまりが続いていれば、host は probe を起動し直している）。`the reply was not recorded` は、応答の記録がない場合: 応答を書いた直後に止められたか、stdout に書けなかった（後者は `exit` の行に `error: cannot write to stdout` と出る） | 4〜7 |
| `initialize` | host が要求した版と、probe が答えた版。`--initialize-delay` の回では、次のどれか: `answered Y after N ms (--initialize-delay)`（N ms 待たせてから答えた）、`not answered: the host stopped the probe (<理由>) after waiting N ms`（答える前に、host が stdin を閉じたか signal を送った）、`not answered, and no exit record: killed between +A ms and +B ms after the request (...), or still running`（答える前に SIGKILL で止められたか、まだ動いている）。読み方は §4.9 の 5 | 3、4、20 |
| `during the delay` | `--initialize-delay` で待たせている間に届いたメッセージと、要求からの時刻（名前だけ。10 個まで）。`no message arrived` なら、何も届いていない | 20 |
| `messages` | 届いたメッセージの順番 | 2 |
| `cwd`、`repo root from cwd` | 起動時の cwd と、そこから上にたどって最初に `.git` があるフォルダ（`git rev-parse --show-toplevel` の近似。git は実行しない）。起動したプロジェクト（`check` または `check-wt` のフォルダ）と一致すれば、relay は cwd から repo root を求められる | 8〜10 |
| `PATH`、`lookup ...` | host が渡した PATH と、その PATH で各コマンドが見つかる場所。括弧の中は、README §5.1 のフォルダを末尾に補った場合の解決先（PATH のままの解決先と違うときだけ出る） | 11、12 |
| `stdio` | stdin、stdout、stderr の種類。stderr が `pipe` なら host が読んでいる、`file` ならログに落としている、など | 14 |
| `env values`、`env names` | 値を記録した環境変数と、host が渡した環境変数の名前の全部。host 固有の変数（プロジェクトのフォルダを指すものなど）が見つかったら、設定ファイルの `args` に `"--record-env", "<名前>"` を足して起動し直すと、値も記録される（§2.3 の条件を通るものだけ） | 13 |
| `env HOME`、`env TMPDIR`、`env XDG_STATE_HOME`、`env XDG_CONFIG_HOME`、`env XDG_RUNTIME_DIR`、`env CLAUDE_PROJECT_DIR` | その変数の値（PR #39 から）。`(not passed)` は、host が渡していない。出るのはこの6つだけ（`--record-env` で記録した値は出ない）。**ユーザー名を含むので、写すときは伏せる**（下の「環境の値を見る」） | 13、21 |
| `stop`、`after the stop`、`heartbeats`、`killed` | `--linger` の回で、host が probe を止めたときだけ出る。`stop` は host の最初の動き、`after the stop` はその後に来た signal と stdin の終わり（最初の動きからの時刻）、`heartbeats` は linger の間の生きている印、`killed` は SIGKILL で止められた時刻の幅（最初の動きからの時刻）。読み方は §4.8 の 7 | 19 |
| `exit` | 終了の理由（§2.2 の表）と、起動からの時間、終了コード（`, exit code N`）。linger を過ごしきったときは `, after lingering N ms` も付く。自分から終わったときの理由は `self: exit-after`、`self: exit-on-tool-call`。`(no exit record ...)` は、SIGKILL で止められたか、まだ動いている | 14、19、22、23 |

生のログは1行1イベントの JSON（`event` が `start`、`recv`、`send`、`exit`。フラグを使った回では、ほかに `self_exit`、`stop`、`heartbeat`、`after_stop`、`delay_heartbeat`。§2.2）。項目の意味は `tools/mcp-host-probe/record.go` の型のコメントにある。`jq` があれば、`jq -c 'select(.event=="recv") | .message'` にログのファイルを渡すと、届いたメッセージだけに絞れる。

**環境の値を見る（C6）。** `summary` の `env HOME:`、`env TMPDIR:`、`env XDG_STATE_HOME:`、`env XDG_CONFIG_HOME:`、`env XDG_RUNTIME_DIR:`、`env CLAUDE_PROJECT_DIR:` の行に、値が出る（`(not passed)` は、host が渡していない）。最小限の回の要約（§4.1〜§4.4 の `summary` の行）を、そのまま読めばよい。比べるために、§3 のターミナル（host を起動したシェル）の値も出す。

```sh
printf '%s\n' "HOME=${HOME-}" "TMPDIR=${TMPDIR-}" "XDG_STATE_HOME=${XDG_STATE_HOME-}"
```

読み方:

- 設計メモ（`docs/design/m2-relay.md`。PR #37）の案では、relay の state dir は、`XDG_STATE_HOME`（絶対パスのとき）か、`HOME` の下の `.local/state` の下に置き、socket は、state dir の下に収まらないときだけ `TMPDIR` の下に置く（メモの §4.3、§4.4）。これらの値が host ごとに、またはターミナルと違えば、同じリポジトリでも state dir が分かれ、hub が2つ起動されうる（メモの §16 の「危険」。動きは壊れないが、承認が二重になる）。
- `(not passed)` のときは、host がその変数を渡していない（`env names` の行にも名前がない）。そのまま「渡されない」と書く。
- PATH の広さ（`lookup` の行）は、§6.2 の 11 と 12。
- **比べてから伏せる。** `HOME` と `CLAUDE_PROJECT_DIR` にはユーザー名が、macOS の `TMPDIR` には、ユーザーごとのランダムな部分（`/var/folders/` の後）が入る。ターミナルの値と同じかどうかを先に見て、§6.2 の 21 には、伏せた値（`/Users/<user>`、`/var/folders/<...>/T/` など）と、ターミナルとの違いを書く。

**要約に出ない値を見る。** 要約に値が出るのは、`PATH` と上の6つだけ。値を記録したほかの変数（`--record-env` で足した `MCP_PROTOCOL_NEGOTIATION` と `MCP_SDK_GENERATION`（§4.1）、§4.6 の `__CFBundleIdentifier`、`PWD`、`SHELL`、`LANG`、`TERM`、`TERM_PROGRAM`）は、生のログの `start` の行から読む。次の1行は、`start` の行だけを選び、`run`、`label`、`env`（値を記録した変数と、その値）を抜き出す（`jq` は要らない）。ログの名前は host ごとに変える。出力にも `HOME` などの値が入るので、写すときは伏せる。

```sh
grep '"event":"start"' "${LOGDIR:?}/claude-code.jsonl" | grep -o -e '"run":"[^"]*"' -e '"label":"[^"]*"' -e '"env":{[^}]*}'
```

**起動し直しの時刻を見る（C8）。** `run` の行の `@` の後は、その probe が起動した時刻（UTC）。`exit` の行の `after N ms` は、起動から終わるまでの時間。同じ label の後のかたまりの `previous run:` の行に、前の run が終わってから、このかたまりが起動するまでの間隔が出る（前の run に `exit` の記録があるとき）。§4.7 の手で止める回で SIGKILL を使ったときは、`exit` の記録が残らず、`previous run:` の間隔は、止めた時刻ではなく、前の run の最後の記録から数えたものになる。そのため、止めた時刻を自分で控え、起動し直すまでの間隔は、新しいかたまりの `run` の時刻から、控えた時刻を引いて求める。

## 6. 結果を書く

### 6.1 実行の記録

host を起動するたびに、1行足す。Claude Code は、回（§4.1 の A〜D と D2）と環境変数も書く。§4.7 の手で止める回で probe を止めたときは、止めた時刻（その回の 3 で控えた UTC の時刻）、止めた probe の label と pid、止め方（SIGTERM か SIGKILL か）を、その回の行の「気づいたこと」に書く。§4.8 の回は、閉じ方を書く。フラグの回（§4.7 の自分で終わる回、§4.8、§4.9）は、回の名前と、置き換えた設定（server の名前。`probe-exit` など）を書く。

| # | 日付 | host と版 | 起動したフォルダ、コマンド、環境変数 | 登録していた server | 要約の `run`（先頭の pid で足りる） | 聞かれたこと（trust、承認）、気づいたこと |
|---|---|---|---|---|---|---|
| 1 | 2026-12-06 10:53 | Claude Code 2.1.332（A） | `CHECK` で `claude`。環境変数なし | `probe` | 26731（10:54:03） | trust と `probe` の承認を聞かれ、許可した。`/mcp` で connected。閉じるときに SIGINT |
| 2 | 2026-12-06 10:59 | Claude Code 2.1.337（B。`client` の行。`claude --version` は A の前に取った 2.1.332 だけで、途中で自動で上がった） | `CHECK` で `MCP_SDK_GENERATION=v2 MCP_PROTOCOL_NEGOTIATION=auto claude` | `probe`、`probe-32022`、`probe-32603` | 29385、29388、29389（どれも 11:14:52。起動から約 15 分後） | 承認を聞かれ、許可した。`/mcp` で connected。2つの環境変数は probe に届いた |
| 3 | 2026-12-06 11:17 | Codex `codex-cli` 0.174.0（`client` は `codex-mcp-client` 0.174.0） | `CHECK` で `codex` | `probe` | 29833（11:17:22）、30332（11:18:28） | trust と承認を聞かれ、許可した。`/mcp` で connected。プロンプトを送らずに probe が起動した。1つ目の run は `exit` の記録がない（次の回の起動の時点でも動いていた） |
| 4 | 2026-12-06 11:19 | Codex 0.174.0（変種の回） | `CHECK` で `codex` | `probe`、`probe-32022`、`probe-32603` | 計 4 run（例: 30511。11:19:56〜11:20:04） | `-32022` の probe は、error の後に何も届かずに stdin を閉じられ、約 260 ms 後に起動し直された |
| 5 | 2026-12-06 11:23 | Cursor（IDE）、1回目の試み（版は控えていない） | Cursor で File > Open Folder > `check` | `probe`、`probe-notype` | なし（起動 0 回） | Agents のウィンドウで開いた（手順の取り違え）。MCP の状態は見ていない。やり直した（#9、#10） |
| 6 | 2026-12-06 11:24 | cursor-agent 2026.12.04-3564be9 | `CHECK` で `cursor-agent mcp list`（この Mac のコマンド名は `cursor-agent`） | `probe`、`probe-notype` | なし | 終了コード 0。probe は起動されなかった |
| 7 | 2026-12-06 11:25 | cursor-agent（同） | `CHECK` で `cursor-agent mcp list-tools probe`、続けて `probe-notype` | 同 | なし | どちらも終了コード 1。承認の前なので「has not been approved」で失敗し、probe は起動されなかった |
| 8 | 2026-12-06 11:26 | cursor-agent（同。対話。`client` は `Cursor` 1.0.0） | `CHECK` で `cursor-agent` | 同 | 32052、32053（11:26:50）、32232、32233（11:26:55） | trust を許可した。両方の server が、それぞれ2回起動された（1回目は約 3.5 秒で stdin の EOF） |
| 9 | 2026-12-06 13:26 | Cursor（IDE）3.33.23、2回目の試み | Cursor で File > Open Folder（開いたのは `check` の1つ上のフォルダ） | `probe`、`probe-notype` | なし（起動 0 回） | trust を許可した。一覧に probe が出なかった。開いたフォルダの取り違え。やり直した |
| 10 | 2026-12-06 13:31 | Cursor（IDE）3.33.23、3回目の試み（`client` は `cursor-vscode` 1.0.0） | Cursor のエディタのウィンドウで File > Open Folder > `check` | `probe`、`probe-notype` | 22161（13:32:52）、22165（13:33:00） | trust を許可し、一覧で server を自分で有効にした。両方とも起動され、握手した。`server/discover` を送らないので、変種の回は行っていない |
| 11 | 2026-12-06 11:41 | Claude Code 2.1.337（D） | `CHECK` で `MCP_SDK_GENERATION=v2 claude` | `probe`、`probe-32022`、`probe-32603` | 35926、35927、35928（11:41:33）。reconnect の後に 44302（11:57:26）、44401（11:57:31） | §4.7 の手で止める回: 11:47:40 に `claude-code`（pid 35926）を SIGTERM、11:53:41 に `claude-code 32022`（pid 35927）を SIGKILL。対照は `claude-code 32603`。SIGTERM の後にモデルを呼んだ（任意の 6）。どちらも起動し直されず、`/mcp` の reconnect で戻した |
| 12 | 2026-12-06 12:00 | Claude Code 2.1.337（D2） | `CHECK` で `MCP_SDK_GENERATION=v2 claude` | 同 | 46240、46242、46243（12:00:26） | 3つとも `server/discover` から始まった（C4）。`/mcp` で connected |
| 13 | 2026-12-06 12:03 | Codex 0.174.0（止める回、1回目の試み） | `CHECK` で `codex` | `probe`、`probe-32022`、`probe-32603` | 計 4 run（例: 49145。12:03:59〜12:04:00） | 止めないまま閉じた。やり直した |
| 14 | 2026-12-06 13:34 | Codex 0.174.0（止める回、2回目の試み） | 同 | 同 | 計 6 run（例: 22675。13:34:42〜13:36:13） | 13:35:10 に `codex`（pid 22675）を SIGTERM。4.8 秒後（13:35:15）に `codex` だけが起動し直され、握手と `tools/list` の後、約 2 秒で閉じられた。58 秒後（13:36:13）にも同じ。`/mcp` は failed。止める手順の途中で閉じた。オーケストレーターが、ユーザーの確認を得て、スクリプトの記録を手で戻し、やり直した |
| 15 | 2026-12-06 13:42 | Codex 0.174.0（止める回、3回目の試み） | 同 | 同 | 計 20 run（例: 24847。13:43:01〜13:44:17。4 run ずつ 5 回） | 止めるときに、動いている probe がなかった（起動しては短く閉じる形。§6.2 の 7）。やり直した |
| 16 | 2026-12-06 13:46 | Codex 0.174.0（止める回、4回目の試み） | 同 | 同 | 計 4 run（例: 27984。13:47:04） | 止めないまま閉じた。やり直した |
| 17 | 2026-12-06 13:53 | Codex 0.174.0（止める回、5回目の試み） | 同 | 同 | 計 20 run（例: 29474。13:53:42〜14:01:31） | tool を呼んだ（モデルを呼ぶ）。`codex` の probe（pid 29931、13:53:59）が起動して動き続けた。13:56:39 にそれを SIGTERM。60 秒の間は新しい run がなく、`/mcp` は failed。13:58:38 の run は、`/mcp` を開いたときの短い起動（オーケストレーターの読み。§6.2 の 17）。SIGKILL は試していない |
| 18 | — | Cursor（IDE）（止める回、1回目） | — | — | — | 起動していない（その時点で、段 1 の Cursor（IDE）の回に run がなかった）。段 1 をやり直した後に #19 を行った |
| 19 | 2026-12-06 14:03 | Cursor（IDE）3.33.23（止める回、2回目） | Cursor のエディタのウィンドウで File > Open Folder > `check` | `probe`、`probe-notype` | 31391、31392（14:03:17）、31762、31763（14:03:19）、33595（14:08:56）、34673（14:14:45） | 14:03:56 に `cursor`（pid 31762）を SIGTERM、14:09:45 に `cursor notype`（pid 31763）を SIGKILL。どちらも、ちょうど 300 秒後に、自動で起動し直された（スクリプトの待ちの後。§6.2 の 17、18）。止めた server は「Needs Attention」と「Error - Show Output」になり、起動し直すと Connected に戻った（ユーザーの画面の写し） |

（2026-12-06）上の表は、最小限の回（段 1）と続きの回（段 2）を、`scripts/manual/host-probe/run.sh`（§1.3）で、ユーザーが本物の host で行った記録。時刻は UTC で、時刻の順ではなく、host の回の順に並べた（段 1 の Cursor（IDE）の3回目は、段 2 の Claude Code の回より後）。ターミナルは Ghostty。probe の cwd は、測れた run の全部で確認用のフォルダ（`check`）（起動 0 回の試みは除く。Cursor（IDE）の2回目の試みは、`check` の1つ上を開いた）。報告（スクリプトが書いたもの）と生のログは、リポジトリに入れていない。PATH は写していない（§6.2 の 11、13 に要点だけ）。環境変数の名前を全部書いたのは、Codex と cursor-agent だけ（どちらも渡す変数が少ない。§6.2 の 13）。ほかの host は要点だけ。

### 6.2 確かめる項目と、結果の欄

| # | 項目 | Claude Code | Codex | Cursor（IDE） | cursor-agent |
|---|---|---|---|---|---|
| 1 | host の版、`client` の行 | A は 2.1.332（`claude --version` と `client` の `claude-code 2.1.332`）。B、D、D2 は `client` の `claude-code 2.1.337`（途中で自動で上がった。2.1.337 の `--version` は取っていない） | `codex-cli 0.174.0`。`client` は `codex-mcp-client 0.174.0` | 3.33.23（About）。`client` は `cursor-vscode 1.0.0` | 2026.12.04-3564be9（`--version`）。`client` は `Cursor 1.0.0`（対話の回） |
| 2 | 最初のメッセージ（Claude Code は A〜D と D2 の回ごと） | A: `server/discover`。B: 3つの server とも `server/discover`。D（B の起動の約 42 分後。手順の「B の直後」ではない）: 3つとも `server/discover`（reconnect の後の2つも）。D2: 3つとも `server/discover`（止めなかった対照の `claude-code 32603` も）。この版（2.1.337）では、B（error を返し、ふつうに閉じた）の後にも、運転中に止めた後にも、省かれなかった（C4）。C: 未測定（全部の回） | `server/discover`（どの run も。`-32022` の後に起動し直した run だけは `initialize`。5） | `initialize`（`probe` も `probe-notype` も） | `initialize`（対話の回。`mcp list` と `mcp list-tools` では起動されなかった） |
| 3 | 名乗るプロトコルバージョン（`initialize` の値、または `_meta` の値） | `server/discover` の `_meta` は 2026-07-28。`initialize` は 2025-11-25（probe も 2025-11-25 で答えた） | `_meta` は 2026-07-28。`initialize` は 2025-06-18 | `initialize` は 2025-11-25 | `initialize` は 2025-11-25 |
| 4 | `server/discover` に `-32601` を返した後（`initialize` に戻るか。戻るときの版） | 同じプロセスで `initialize`（2025-11-25）に戻る。A、B、D、D2 のどれも | 同じプロセスで `initialize`（2025-06-18）に戻る | 対象外（`server/discover` を送らない） | 対象外（同） |
| 5 | 同、`-32022`（対応する版の一覧つき） | 同じプロセスで `initialize`（2025-11-25）に戻る（2.1.337 の B、D、D2。A（2.1.332）では試していない） | **同じプロセスでは戻らない。** その run には何も送らずに stdin を閉じ（終了コード 0）、約 260 ms 後に server を起動し直して、`server/discover` なしで `initialize`（2025-06-18）から始める。毎回同じ（段 1 の変種の回と、段 2 の止める回の各起動） | 対象外 | 対象外 |
| 6 | 同、`-32603` | 同じプロセスで `initialize`（2025-11-25）に戻る（同。A では試していない） | 同じプロセスで `initialize`（2025-06-18）に戻る | 対象外 | 対象外 |
| 7 | probe を何回起動するか。error の後に起動し直すか | server ごとに1回（A、B、D2。D は、止めた2つを reconnect で起動し直したので、その2つが2回）。error の後に起動し直さない | 起動のしかたが2通り見えた（下の注）。`-32022` の後は、必ず1回起動し直す。`-32601`、`-32603` の後は起動し直さない。段 1 の `probe` だけの回では、`codex` の run が2つ（2つ目は 66 秒後） | 段 2 の回: 開いたとき、各 server を2回起動した（1回目は約 1 秒で stdin の EOF、直後に2回目）。段 1 の3回目の試み（一覧で server を自分で有効にした回）: 各 1 回 | 対話の回: 各 server を2回起動した（1回目は約 3.5 秒で stdin の EOF、直後に2回目） |
| 8 | cwd（確認用のプロジェクトの直下で起動したとき） | 確認用のフォルダ（`check`）。`repo root from cwd` も同じ | 同 | 同 | 同 |
| 9 | cwd（サブフォルダで起動したとき。設定が見つかるかも） | 未測定（全部の回） | 未測定（同） | 未測定（同） | 未測定（同） |
| 10 | cwd（git worktree で起動したとき） | 未測定（同） | 未測定（同） | 未測定（同） | 未測定（同） |
| 11 | PATH と `lookup`（ターミナルから起動） | ターミナルの PATH のまま。`lookup` は `op`、`docker`、`git` が見つかり、`mcp-repo-relay` は見つからない（まだ入れていない） | 先頭に Codex 自身のフォルダがいくつか足され、その後はターミナルの PATH。`lookup` は同 | ターミナルの PATH とほぼ同じで、末尾に Cursor 自身のフォルダが足される（ターミナルのアプリのフォルダはない）。`lookup` は同。Cursor をどう起動したか（ターミナルからか、GUI からか）は控えていない | ターミナルの PATH のまま。`lookup` は同 |
| 12 | PATH と `lookup`（GUI から起動。M4） | 未測定（全部の回） | 対象外 | 未測定（全部の回） | 対象外 |
| 13 | 渡される環境変数（親の環境の全部か、一部か。host 固有の名前） | 親の環境をほぼ全部渡し、`CLAUDE_PROJECT_DIR`（確認用のフォルダ）と、`CLAUDE_CODE_*`、`CLAUDECODE`、`AI_AGENT` を足す。付けた `MCP_*` も届く（B、D、D2） | 9 個だけ（`HOME`、`LANG`、`LOGNAME`、`PATH`、`SHELL`、`TERM`、`TMPDIR`、`USER`、`__CF_USER_TEXT_ENCODING`） | 多め（ターミナルの環境の多くに、`VSCODE_*` などの Cursor 固有の名前を足したもの） | 8 個だけ（`HOME`、`LOGNAME`、`NODE_DISABLE_COMPILE_CACHE`、`PATH`、`SHELL`、`TERM`、`TMPDIR`、`USER`） |
| 14 | 終わり方（`exit` の行）、stderr の扱い（`stdio` の行） | 閉じるときに SIGINT（`signal: interrupt`、終了コード 0）。stdio は3つとも socket | 短い起動は stdin の EOF。session の間ずっと動いていた probe は、SIGTERM（`signal: terminated`）で終わっていた（前の session の probe が、次の session が終わるまで動いていた例が1つある）。段 1 の最初の run は `exit` の記録がない。stdio は3つとも pipe | stdin の EOF。stdio は3つとも socket | stdin の EOF。stdio は3つとも socket |
| 15 | §1.2 の「推測、記載なし」のうち、分かったこと（承認、trust、モデルの呼び出し、残ったもの） | 新しいフォルダで、trust と project server の承認を聞かれた（文言は控えていない）。プロンプトを送らずに、握手と `tools/list` まで進んだ。残ったもの: 未記入（片付けの結果は、まだ書いていない） | 初めての起動で trust と承認を聞かれた。TUI を開いただけで probe が起動した（最初の発言は要らなかった）。ただし、短く起動して閉じる形では、tool を呼ぶまで動き続ける probe がない（7 の注）。残ったもの: 未記入 | 段 1 の1回目の試み（Agents のウィンドウで開いた）: 起動 0 回。MCP の状態は見ていない。2回目（`check` の1つ上を開いた）: trust を許可したが、一覧に probe が出なかった。3回目（エディタのウィンドウで `check` を開いた）: trust を許可し、一覧で server を自分で有効にした（エディタのウィンドウで開く。§4.3）。段 2 の回では、どちらも聞かれなかった。残ったもの: 未記入 | `mcp list` は probe を起動しない。`mcp list-tools <名前>` は、承認の前は「has not been approved」で失敗し（終了コード 1）、probe を起動しない。対話の `cursor-agent` で trust を許可した後は、両方の server が起動された。この Mac のコマンド名は `cursor-agent`。残ったもの: 未記入 |
| 16 | Cursor だけ: `probe-notype`（`type` なし）も起動されたか | 対象外 | 対象外 | 起動され、握手した（`type` がなくても起動する） | 同（対話の回） |
| 17 | C8: 運転中に probe を SIGTERM で止めたとき（§4.7）。自動で起動し直したか。起動し直したなら、何回、どの間隔で、何をきっかけに（自分で、画面を開いたとき、要求のとき）。画面に何が出たか。起動し直さないなら、利用者の操作で戻せたか（操作の名前と場所） | 2.1.337（D）: 起動し直さない（60 秒を2回待った後、`/mcp` を見た後、モデルを呼んだ後も。止めてから reconnect までの約 10 分の間）。`/mcp` に failed。戻し方: `/mcp` で、その server を選んで reconnect（新しい probe が起動し、握手した） | 0.174.0: 起動のしかたで分かれた（下の注）。(i) の形（2回目の試み）: 4.8 秒後に、その server だけを起動し直し、握手と `tools/list` の後、約 2 秒で閉じた（58 秒後にも同じ）。動き続ける形には戻らなかった。(ii) の形（5回目の試み。tool を呼んで起動した probe）: 60 秒の間は新しい run がなく、`/mcp` は failed。報告は「119 秒後に起動し直した」と書くが、オーケストレーターの読みでは、利用者が `/mcp` を開いたときの短い起動（下の注）で、起動し直しではない。tool を呼ぶと起動し直すかは未確認。戻し方: 未測定 | 3.33.23: **300 秒後に、自動で起動し直した**（14:03:56 に止め、14:08:56 に新しい run。`initialize`、`notifications/initialized` の後に `ping` を受けた）。報告は「起動し直さない」と書く（スクリプトの待ち（60 秒を2回と、画面を見た後）の間には新しい run がなかった）。300 秒後の起動し直しは、ログの時刻とユーザーの観察から、オーケストレーターが読んだ。画面: 止めた server は Connected から「Needs Attention」に移り、「Error - Show Output」と出た。起動し直すと Connected に戻った（ユーザーの画面の写し3枚。報告の画面の欄は `gone`）。戻し方: 何もしなくても戻った。繰り返すか（また終わったら、また 300 秒後か）は未測定 | 未測定（任意。対話の `cursor-agent` で手で止める回は行っていない） |
| 18 | C8: 同、SIGKILL で止めたとき | 起動し直さない（60 秒を2回待った後、`/mcp` を見た後。モデルは呼んでいない。止めてから reconnect までの約 4 分の間）。`/mcp` に disconnected。戻し方: 17 と同じ reconnect | 未測定 | **同じく 300 秒後に、自動で起動し直した**（14:09:45 に止め、14:14:45 に新しい run）。報告は「起動し直さない」と書く（17 と同じ理由）。画面と戻し方は 17 と同じ | 同上 |
| 19 | C7: 閉じ方ごとの `stop`、`after the stop`、`heartbeats`、`killed`、`exit` の行（§4.8 の 7。`probe-linger60` と `probe-linger2`）と、host が probe より先に終わったか（§4.8 の 5 の、`probe-linger60` の `pgrep`）。`stop:` の行がなく、70 秒後も残った probe は「host は止めなかった」（§4.8 の 6）。(0) ふつうの閉じ方はフラグの回、(1)、(2) は全部の回。押した回数など、閉じ方も書く | 未測定（フラグの回、全部の回）。最初の動きは 14 | 未測定（同）。最初の動きは 14 | 未測定（同）。最初の動きは 14 | 対話の回の `exit` は stdin の EOF（14）。閉じ方の変種は未測定 |
| 20 | C3: `probe-delay150` の `initialize` と `during the delay` の行（打ち切った時間と打ち切り方。答えを受け取ったなら（`messages` で `initialize` の後に `notifications/initialized` が続いたなら）「150 秒以上」。続かなければ、画面に失敗と出た時刻と「probe は止めない」。§4.9 の 5）、打ち切った後に起動し直したか、待つ間の画面と操作。`probe-delay4` の結果（Claude Code は、`/mcp` の Protocol の行を `probe-nodelay` と比べて）。Codex は `startup_timeout_sec = 180` の回も（1回目が約 10 秒で打ち切られたときだけ意味がある。§4.9） | 未測定（フラグの回） | 未測定（フラグの回） | 未測定（フラグの回） | 任意（§4.9 の 8）。未測定 |
| 21 | C6: `HOME`、`TMPDIR`、`XDG_STATE_HOME` の値と、ターミナルの値との違い（§5 の「環境の値を見る」。ユーザー名とランダムな部分は伏せる） | `HOME` と `TMPDIR` はターミナルと同じ。`XDG_STATE_HOME`、`XDG_CONFIG_HOME`、`XDG_RUNTIME_DIR` は渡されていない（ターミナルにも設定がない）。`CLAUDE_PROJECT_DIR` は確認用のフォルダ | `HOME` と `TMPDIR` はターミナルと同じ。`XDG_STATE_HOME`、`XDG_CONFIG_HOME`、`XDG_RUNTIME_DIR` は渡されていない（同） | 同 | 同 |
| 22 | C8: probe が自分で終わったとき（§4.7 の自分で終わる回。`--exit-after 30s`、終了コード 3）。自動で起動し直したか。起動し直したなら、何回（5 回で止まる。6 回目の probe が出れば「5 回以上」）、どの間隔で（`previous run:` の行）、何をきっかけに。画面に何が出たか。起動し直さないなら、利用者の操作で戻せたか。17、18 と違ったか | 未測定（フラグの回） | 未測定（フラグの回） | 未測定（フラグの回） | 対象外 |
| 23 | C8: tool の呼び出しに error を返して終わったとき（§4.7 の自分で終わる回の 7。任意、モデルを呼ぶ）。error が利用者とモデルにどう見えたか。起動し直したか、何をきっかけに | 未測定（フラグの回） | 未測定（フラグの回） | 未測定（フラグの回） | 対象外 |

**（2026-12-06）結果の注**

- 埋まったのは、最小限の回と続きの回の欄（1〜8、11、13〜18、21。2 の Claude Code は A、B、D、D2）。未測定の欄は、フラグの回（19 の (0)、20、22、23）と全部の回（9、10、12、19 の (1)、(2)、2 の Claude Code の C）のもの。埋まった 17、18 にも、未測定の部分が残る（Codex の SIGKILL と、止まった server を tool の呼び出しで起動し直すか、Cursor（IDE）の起動し直しの繰り返し、cursor-agent の手で止める回（任意）。§9）。
- 17、18 の Codex と Cursor（IDE）は、スクリプトの報告と、オーケストレーターのまとめの読みが違う。表には読みを書き、報告の書き方と読みの根拠を添えた。
- **Codex の起動のしかた（7、17。原因は分かっていない）:**
  - (i) 13:34 UTC までの4つの session（段 1 の2回と、段 2 の止める回の1回目と2回目）: 起動のときに server を起動し、Codex を閉じるまで動かし続けた。この形で `codex` の probe に SIGTERM を送ると、17 の (i) のとおり。
  - (ii) 13:35 UTC より後の session（止める回の3回目〜5回目）: 起動のとき（か、`/mcp` を開いたとき）に、設定の全部の server を起動し、握手と `tools/list` の後、1.5〜2.2 秒で stdin を閉じる。`/mcp` の表示は「not started (1 tool)」。tool を呼ぶ（`probe_ping`）と、その server だけが起動し、動き続けた（connected）。
  - (i) から (ii) に変わったきっかけは分からない（設定と Codex の版は同じ。2回目の試みで SIGTERM を送った直後から変わった）。
- **Cursor（IDE）の注:** 起動し直した run は、止めてからちょうど 300 秒後で、SIGTERM と SIGKILL で同じだった。SIGTERM の後の起動し直しでは、握手の後に `ping` も記録された。SIGKILL の後の run の記録は、`initialize`、`notifications/initialized` まで。

2〜4 が D14 に必要な最小限。5〜7 は、2 が `server/discover` だった host だけ。**Claude Code は、2 の結果によらず、§4.1 の B の回（`v2` と `auto`）で 4〜7 を測る。**

回ごとの欄（§1.1）: 最小限の回で埋まるのは 1〜8、11、13〜16、21（21 と 13 は、記録を読むだけ）。続きの回は 17、18 と、2 の Claude Code の D と D2。フラグの回は 20、22（任意で 23）と、19 の (0)。全部の回は 9、10、12、19 の (1)、(2) と、2 の Claude Code の C。設計メモの C1〜C8 との対応は、§1 の前の表。

### 6.3 結果を D14 にどう当てはめるか

| 結果 | 意味 |
|---|---|
| どの host も、どの設定でも、`initialize` を先に送る | D14 の当面の形（v1 は 2025-11-25 まで）のままでよい。host は `server/discover` を送らないので、relay が返す error は予防にとどまる。Claude Code は、§4.1 の B の回（`v2` と `auto`）でも `initialize` だったときに限り、こう言える |
| `server/discover` を先に送る host があり、error の後に `initialize` に戻る | 当面の形で成立する。relay が返す error code は、**すべての host が戻った code** から選ぶ（第一候補は `-32601`）。README の D14 に、host ごとの結果と選んだ code を書く |
| `server/discover` を先に送り、どの code でも戻らない host がある | 当面の形では、その host で動かない。ユーザーの判断が要る: relay か hub でヘッダを作る（調査メモ §4.3 の案2。「中継は中身を解釈しない」原則を改める）、その host を v1 の対象から外す、host 側の設定で従来の方式に固定する（Claude Code の `MCP_PROTOCOL_NEGOTIATION=legacy`。§4.1 の C の回で、効くかが分かる） |
| 新しい握手のメソッドが `server/discover` ではなかった | probe の変種は効かない。記録に残ったメソッド名を控え、probe にそのメソッドへの応答を足してから、測り直す |

**（2026-12-06）当てはまるのは2行目。** `server/discover` を先に送るのは Claude Code（A でも B でも）と Codex で、どちらも `-32601` と `-32603` の後、同じプロセスで `initialize` に戻った（§6.2 の 2〜6）。Cursor（IDE）と cursor-agent は `initialize` から始める。

- **relay が返す code は `-32601`（`Method not found`）にした（オーケストレーターの判断。2026-12-06）。** 理由: `-32601` は、`server/discover` を送る2つの host がどちらも同じプロセスで戻った code で、この表の第一候補。`-32022` では、Claude Code は戻ったが、Codex は stdin を閉じて server を起動し直してから `initialize` で始めるので、戻った code として扱わない。`-32603` でも2つとも戻ったが、第一候補の `-32601` を採った。
- **2026-07-28 のヘッダは作らない（同）。** どの host も、`initialize` を 2025-11-25 か 2025-06-18 で送り、その版で握手した。
- README の D14 に、host ごとの結果と選んだ code を書いた（2026-12-06）。

## 7. 片付け

終わったら、次を自分で行う。**host の user 側の設定や状態に触れる操作は、エージェントに任せない。**

**1. host が user 側に残したもの（先に行う）**

フォルダを消す前でないとできない操作がある。host を起動したフォルダは、確認用のプロジェクト（`check`）、その下の `sub/dir`、worktree（`check-wt`）の3つまで。それぞれについて行う。

| host | すること | 戻せないもの、分からないもの |
|---|---|---|
| Claude Code | フォルダを消す前に、起動したフォルダごとに `cd <フォルダ>` して `claude mcp reset-project-choices`（承認の選択を戻す。ドキュメント） | フォルダの trust の記録（`~/.claude.json` の、そのパスの項目。レビューの指摘では `projects["<path>"].hasTrustDialogAccepted`）。消すなら自分で編集する。「新しい版を尋ねるのを 7 日間省く」状態（保存場所と消し方の記載なし。`probe` という server 名や、probe のパスに結び付いている可能性がある。M2 以降で relay を同じ host につなぐときに影響するかは分からないので、D と D2 の回の結果を控えておく。§4.7 で probe を止めたことでも、この状態になりうる）。セッションの履歴 |
| Codex | user 側の設定（`~/.codex/config.toml`）に、起動したフォルダの `projects."<path>"` の項目ができていれば、自分で消す（推測。`trust_level` は project または worktree ごとなので、3つのフォルダの分がありうる） | tool 一覧のキャッシュ、セッションの履歴、ログ（保存場所の記載なし） |
| Cursor（IDE） | フォルダを消す前に、設定の MCP server の一覧で、`probe` で始まる server をすべて無効にする。最近開いたフォルダの一覧から、確認用のフォルダを外す | 有効・無効の状態の保存場所と消し方（記載なし）。workspace ごとの状態 |
| cursor-agent | 承認済みの一覧から消す方法は、ドキュメントにない。`agent mcp disable <名前>` は、承認の取り消しではなく、「読み込まず、承認も求めない」状態にする操作（server 名ごと。`probe`、`probe-notype`、変種のそれぞれと、§4.9 の 8 を行ったなら `probe-delay150`）。フォルダごと消すなら、実行しなくてもよい | 承認済みの一覧の保存場所。IDE と状態を共有しているか |

**2. 自分で作ったもの（最後に消す）**

§6 に必要な行を写し終えてから、まとめのフォルダごと消す。worktree、ログ、設定ファイルは、すべてこの中にある。

消す前に、host をすべて閉じ、probe が1つも動いていないことを確かめる（§4.7 で host が起動し直した probe や、§4.8 で残った probe があると、フォルダを消した後も、そのプロセスが残る）。`--linger` を付けた probe（§4.8。label が `linger60`、`linger2` で終わるもの）は、host を閉じても最大 60 秒残るので、§4.8 を行ったなら、最後の host を閉じてから 70 秒以上たってから実行する。次の行が何も出さなければ、残っていない。

```sh
pgrep -lf "^${PROBE:?} serve "
```

何か出たら、その host を閉じてから、もう一度確かめる。host を閉じても残る probe は、§4.7 の手で止める回の 3 の形（probe 本体のときだけ signal を送る行）で止める。**`--linger` の probe（label が `linger60`、`linger2` で終わるもの）は、SIGTERM で止めない。** linger は最初に止められてから最大 60 秒で必ず終わるので、70 秒待っても残るのは、host に一度も止められていない probe。§4.8 の 6 のとおり、先に要約で `stop:` の行がないことを確かめて結果に書き、3 の (ii) の2行目の `kill -TERM` を `kill -KILL` に変えて止め、止めた時刻と自分で SIGKILL したことを §6.1 に書く（SIGTERM だと、自分の signal が `stop:` の記録になる）。`stop:` の行があれば、まだ linger 中なので、待てば終わる。§3.5、§4.7〜§4.9 は、`BASE` の外に何も作らない（2つ目のターミナルのタブは、閉じるだけでよい）。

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

**2026-12-04 に足したブロックは、上の方法で流していない。** 上の2行（36 個のブロック、41 行）は、2026-11-27 の版の §3、§4.1〜§4.6、§7 についての結果。§4.7〜§4.9、§5 の「環境の値を見る」、§7 の `pgrep` の行は、そのあとに足したもので、zsh と bash に文書の順番で流す確かめも、host での実行も、していない。足したときに確かめたのは次のことだけ。
- この Mac で1つずつ実行して、形が通ること: §5 の `grep` の2段を、パイプでつながずに別々に（手で作った `start` の行と `recv` の行のファイルに対して）、`pgrep -lf`（一致しないパターンと、一致するパターンで。pid と全部の引数が出る）、`ps -o command= -p`（行頭に空白が付かない）、`date -u +%Y-%m-%dT%H:%M:%SZ`。
- 足したブロック（§4.7 の全部（記録を分ける `mv -n`、止める手順の2段を含む）と D2、§4.3 の 6 の `mv -n`、§5 の `grep` と `printf`、§4.8 と §7 の `pgrep`）を1つのファイルにまとめ、`bash -n` と `zsh -n` に通して、構文の誤りがないこと（実行はしていない）。
- `kill` を含む行、`sleep`、`PID=` と `HOSTLOG=` の行、`printf` の行は、実行していない。

**2026-12-05 に足したブロック（§3.5、§4.7 の自分で終わる回、§4.8、§4.9 の設定ファイルと手順）も、流していない。** host での実行も、probe のバイナリの実行もしていない。確かめたのは次のことだけ。
- 手順書の `sh` のブロックを全部（71 個）、手順書から機械的に抜き出して1つのファイルにまとめ、`bash -n` と `zsh -n` に通して、構文の誤りがないこと（実行はしていない）。
- 設定ファイルを作るブロック（`cat > ... <<EOF`）の中身を、同じく手順書から抜き出し、`${PROBE:?}`、`${LOGDIR:?}` を決まったパスに置き換えて、Python の `json` と `tomllib` で読めること、server の名前が意図どおりであること（16 個。足した 10 個と、もとからの 6 個）。host が読めるか（Codex が `startup_timeout_sec` を受け付けるかを含む）は、確かめていない。
- フラグの名前、既定、上限、要約の行の文面は、`tools/mcp-host-probe/` の `main.go`（usage）、`serve.go`、`record.go`、`summary.go`、`timing_test.go` から写した。設定ファイルの `args` が probe に受け付けられることは、`parseServeOptions` を読んで確かめた（実行はしていない）。

**MCP Go SDK v1.8.0 の client の挙動（参考。host そのものではない）**

| probe の設定 | client が送った順番 | 結果 |
|---|---|---|
| 既定（`-32601`） | `server/discover`（`_meta` の版は `2026-07-28`）→ `initialize`（`2025-11-25`）→ `notifications/initialized` → `tools/list` → `tools/call` | 戻る |
| `-32600`、`-32603`、`-32000` | 同じ | 戻る |
| `-32022`、`data` なし | 同じ | 戻る |
| `-32022`、`data.supported` が `["2025-11-25","2025-06-18"]` | 同じ | 戻る |
| `-32022`、`data.supported` が `["2026-07-28"]` | `server/discover` を2回送ってから `initialize` | 戻る（`data` が 2026-07-28 に対応と言っているので、もう一度だけ試す） |
| client の版を `2025-11-25`、`2025-06-18` に固定 | `initialize` から始まる（`server/discover` は送らない） | — |

SDK のソース（`mcp/client.go` の `Connect`）でも、`server/discover` がどの error で失敗しても、`2025-11-25` の `initialize` に戻る作りになっている。調査メモ §4.3 の案1 にあった「どの error code で戻るかは未確認」は、**この SDK については、どの code でも戻る**と分かった。Claude Code、Codex、Cursor が同じ挙動かどうかは、2026-12-06 の確認で測った（§6.2 の 2〜6）。Claude Code（3つの code を比べたのは 2.1.337）は、どの code でも同じプロセスで戻ったが、Codex は `-32022` では同じプロセスで戻らず、server を起動し直した。Cursor（IDE）と cursor-agent は `server/discover` を送らない（どの host も Go SDK は使っていないと思われる。これは推測）。

## 9. 確かめられないこと、残したこと

- **`server/discover` の成功の応答は作っていない。** probe は 2026-07-28 の server としては振る舞えないので、2026-07-28 のまま動く host が、その後にどんなリクエスト（リクエストごとの `_meta` の中身など）を送るかは見られない。D14 の判断（error を返したら戻るか）には要らない。host が戻らない場合に、ヘッダを作る案を検討する段階で足す。
- **stdout を読まれないまま応答がたまると、probe は書き込みで止まり、SIGTERM でも終わらない**（PR #5 のレビューでの実測。応答が約 64KB たまったとき）。この場合、`exit` の記録は出ず、止めるには SIGKILL が要る。stdout を読まない host は MCP の host として成り立たないので、直していない。
- **2026-12-04 に「probe の変更が要る」と書いた機能は、PR #39 で入った**（C3 の `--initialize-delay`、C8 の `--exit-after`、`--exit-on-tool-call`、`--exit-code`、`--exit-max`、C7 の `--linger`、記録の終了コード、`summary` の `previous run:` と env の値の行。§2.1）。手順は、§4.7 の自分で終わる回、§4.8、§4.9。§4.7 の手で止める回は、比べる相手（終了コード 0 と SIGKILL）として残した。それでも残る限りは次のとおり。
  - C3（§4.9）: probe は、`initialize` の要求が届いた時刻から数える。host が probe の起動の時点から数えるなら、その差は要約に出ない（生のログの `start` と最初の `recv` の時刻の差。ふつうは小さい【推測】）。遅らせるのは、1つのプロセスの最初の `initialize` だけ。SIGKILL の時刻は 1 秒の幅でしか分からない。`notifications/cancelled` の `requestId` は記録しないので、取り消しをどの要求のものかは突き合わせない。host が先に取り消して後で止めると、`initialize` の行は止めた時刻を、`during the delay:` の行は取り消しの時刻を示す。
  - C8（§4.7）: 自分から終わるきっかけは、時間（`--exit-after`）と、`probe_ping` の `tools/call`（`--exit-on-tool-call`）だけ。設計メモの案の relay は、どの要求でも hub がいないと気づけば終わる（メモの §8）が、probe は、ほかの要求（`tools/list`、`ping` など）では終わらない。error の形と終了コードの既定は、設計メモ `docs/design/m2-relay.md`（いまは main にある）の §7.4、§9.2 の、PR #37 の時点の案に合わせてあり、message の先頭は `mcp-host-probe:` で relay と違う。終了コード 1、2 は、この文書の手順では試さない。`--exit-max` の数は、起動の時点でログから数えるので、同じ label の probe が同時に起動されると、その数だけ上限を超えうる（有界）。数は、ログと label ごとに残る。
  - C7（§4.8）: `--linger` の上限は 60 秒。host が 60 秒より長く待ってから次の手に進む場合は、「60 秒以上」としか分からない。SIGKILL の時刻は 250 ms の幅。host が先に終わり、probe だけが linger を過ごした場合と、host が待った場合は、要約からは区別できない（§4.8 の 5 で、host の側を見る）。SIGQUIT は捕まえない（Go の既定で、記録を残さずに終わる）。Ctrl+C とタブを閉じる変種では、signal が host から送られたのか、端末から前景の process group の全部に届いたのかを、記録からは区別できない。
  - `previous run:` の行は、同じログの同じ label の、前の run との関係を示すだけで、host が起動し直したとは言わない。最小限と続きの回のログ（label を回の間で共有する）では、別のセッションの run にも付く。フラグの回は、確認ごとに専用のログを使うので、混ざらない（やり直しで同じログを使った場合を除く）。
- 記録するのは stdio の側だけ。HTTP 側（hub と upstream）の挙動は対象外。
- `repo root from cwd` は、`.git` を探すだけの近似。`GIT_DIR` や `safe.directory` などの影響は見ない。
- host についての §1.2、§4、§7 の記述は、ドキュメントの要約と推測。実行した結果で直す（2026-12-06: 最小限の回と続きの回で分かったことは、§1.2 と §4 に「分かった」として足した。§7 は直していない）。§4.5 の worktree の作り方は、使い捨てのフォルダで確かめた（§8）が、その worktree で host を起動してはいない。§4.9 の Codex の `startup_timeout_sec` の位置（server ごとの項目）と名前は、ドキュメントで確かめていない（2026-12-05 の直しでは、外向きの通信を使わなかった）。
- slapex の decision log 0053（Cursor の MCP 設定のパス）は、この作業では読んでいない。Cursor の手順を実行する前に見るとよい。
- **2026-12-06 の確認（最小限の回と続きの回）で、測っていないもの:**
  - C3（起動の待ちの打ち切り。§4.9）、C7 の `--linger` の回（§4.8）、C8 の自分で終わる回（§4.7）。どれもフラグの回。
  - 全部の回: サブフォルダと worktree からの起動（§4.5）、GUI からの起動（§4.6）、Claude Code の C と `claude mcp list`、閉じ方の変種、対話の cursor-agent での手で止める回。
  - Codex: SIGKILL で止めたとき。止まった server を、tool の呼び出しで起動し直すか。起動のしかたが2通りに変わったきっかけ（§6.2 の 7 の注）。
  - Cursor（IDE）: 300 秒後の起動し直しが繰り返されるか（また終わったら、また 300 秒後か）。
  - Claude Code: 「起動し直さない」と言えるのは、見ていた間（SIGTERM は止めてから reconnect まで約 10 分、SIGKILL は約 4 分）だけ。SIGKILL の回は、Cursor（IDE）の 300 秒より短い。
  - 片付け（§7）で host の user 側に残ったもの（§6.2 の 15 は未記入）。
- **スクリプト（`scripts/manual/host-probe/run.sh`）について、2026-12-06 の確認で分かったこと**（直すのは別の PR。この文書の手順は変えていない）:
  - 中断された止める回（一度でも止めた回）は、スクリプトの口ではやり直せない（今回は、ユーザーの確認を得て、オーケストレーターが記録を手で戻した）。
  - Cursor（IDE）で開くフォルダが `CHECK` であることと、その確かめ方が、案内にない。
  - 待ちの間に host で `/mcp` を開くと、Codex の短い起動が「起動し直し」と数えられる。
  - Cursor（IDE）の 300 秒後の起動し直しは、待ち（60 秒を2回）では捉えられない。
  - Codex は、tool を呼ぶまで probe を動かし続けないことがあり、止める手順の前に tool を呼ぶ一歩が要る（モデルを呼ぶ）。

## 10. 結果が出たら反映する場所

この文書を作ったブランチでは、どれも変更していない。

（2026-12-06）最小限の回と続きの回の結果を反映した（PR `m2-host-probe-results`）。各行の頭に、【済】（反映した）、【一部】（分かった分だけ反映した、または材料だけ置いた）、【未】（結果がまだない、または書く PR がまだ）を付けた。

- 【済】README §10 の D14（host ごとの結果、relay が返す error code、ヘッダを作るかどうか）、§11-3。【一部】§11-2（cwd）: `CHECK` の直下で起動したときだけ分かった（4つの host とも `CHECK`）。サブフォルダと worktree は未測定（M4）。→ M4 でも行わず、未測定のまま残した（2026-12-23。README §10 の D109）。
- 【未】README §5.1 の Cursor の例に `type: "stdio"` が要るか（§6.2 の 16）。結果は「なくても起動する」。README の例を変えるかは決まっていない（README の host ごとの行を書く PR（設計メモの Q6）が扱う。材料はメモの §15.3）。
- 【済】`docs/manual-test.md` から、この文書へのリンク（CLAUDE.md は、手動の手順を `docs/manual-test.md` にまとめるとしている）。CLAUDE.md のレイアウトの説明に `tools/mcp-host-probe` を足す（どちらも、この直しの前に入っていた）。
- 【未】Codex の `startup_timeout_sec`（既定 10 秒）と、relay が 1Password の承認を待つ時間の関係（M2 の設計で扱う）。C3 は未測定（フラグの回）。
- 【未】Claude Code は、stdio の server の起動に 3 秒より長くかかると、新しい版での接続にならないことがある（PR #5 の再レビューが、公式ドキュメントの `/mcp` の Protocol の行の説明として挙げた。この文書の作者は原文を確かめていない）。relay は、hub の起動で 1Password の承認を待つので、最初の応答が 3 秒を超えうる。M2 の設計で、握手に答えるまでの時間を扱う。C3 の `probe-delay4` は未測定。
- 【一部】Claude Code の「新しい版を尋ねるのを 7 日間省く」挙動が relay にどう効くか（relay が error を返す設計だと、利用者の環境でこの状態になりうる。§4.1 の D の回の結果で判断する。運転中に終わった後については D2 の回）。結果: 2.1.337 では、D でも D2 でも省かれなかった。README に注記するかは決まっていない（メモの §10.4）。
- M2 の設計メモ `docs/design/m2-relay.md`（PR #37。この行を書いた時点では未 merge）の (C) の箇所。どの C がメモのどこを埋めるかは、メモの §0.8 の表の「変わる節」の列にある。§6.2 の欄との対応は、§1 の前の表。主なもの:
  - 【済】C1、C2（§6.2 の 2〜7）: メモの §10.2 の仮の code と、§10.3 の場合分け。場合 2、code は `-32601` で確定。
  - 【一部】C8（17、18、22、23）: メモの §8 と §14 の B2（上限に当たって relay が終わった後に、host が起動し直すか）。README §5.1 の、server が終わったときの戻し方の案内（メモの §15）。手で止める回（17、18）の結果を、メモの §10.4、§15.3、§16 に材料として置いた。自分で終わる回（22、23）は未測定。
  - 【未】C3（20）: メモの §10.4 と §14 の B1。README §5.1 の host ごとの案内（メモの §15）。
  - 【一部】C6（21）: メモの §16 の「危険」（state dir が host ごとに分かれるか）。値はメモに書いた。state dir の決め方は変えず、README の注意に書く（Q6）と、オーケストレーターが決めた（2026-12-06。メモの §14.2）。README の注意は、まだ書いていない。
  - 【一部】C7（14、19）: メモの §9.1（relay の止まり方で足りるか）。最初の動き（14）だけ。
  - 【一部】C4（2 の D と D2）: メモの §10.4 の C4（README に注記するか）。結果は書いた。注記するかは決まっていない。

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
| （2026-12-04）M2 の設計メモの C1〜C8 との対応表を、§1 の前に置く。節の番号は変えず、手順は §4.7〜§4.9、結果の欄は 17〜21 として後ろに足す | 設計メモ（PR #37）が、この文書の節と欄の番号（§4.1、§4.2、§6.2 の 7、§6.3、§8、§10 など）を指している |
| （同）回を、最小限、続き、全部、probe の変更の後の4つに分ける。最小限は、もとの範囲（C1、C2）と見込み（30〜45 分）のまま | M2 の設計に効く順（C1 と C2、次に C8、次に C3）に並べる。最小限の回だけで、設計メモの B6 の I2 が待つもの（`server/discover` の扱い）の材料がそろう（戻らない host があれば、その先はユーザーの判断。メモの §10.3 の場合 4）。（2026-12-05: 「probe の変更の後」は、フラグの回に替えた。下の行） |
| （同）C8 は、いまの probe のまま、ターミナルから probe に signal を送る形で行う。終了コードを relay にそろえた形は、probe の変更の後 | コードを変えずに、host が起動し直すかの大筋が、早く分かる（B2 の材料）。ただし、host が終了コードで扱いを変える作りなら、結果が relay と違いうるので、そのことを §4.7 に書いた。（2026-12-05: 終了コードをそろえた形は、§4.7 の自分で終わる回として足した。下の行） |
| （同）Claude Code の C8 は、D の回のセッションの中で、D の握手の後に行う。D を、全部の回から続きの回に移す。D2 の回を足す | ドキュメントは、「7 日間省く」きっかけの例に、server が終了したときを挙げている。A と B の前や、B と D の間に probe を止めると、D が測るもの（B の回（error を返し、ふつうに閉じた）の後に省かれるか）と混ざる。D2 で、止めたことで省かれるか（relay が運転中に終わる場面。C4）も分かる。対照の server は、label で決め打ちせず、D で `server/discover` から始まったものから選ぶ |
| （同）Codex と Cursor（IDE）の §4.7 は、その host の C1、C2 の回（変種を含む）が済んでから、続きの回で開き直して行う。最小限の回のセッションには組み込まない | 止めることで次の握手が変わる状態が、Codex と Cursor にないとは言えない（記載なし）。入れ替えても費用はほとんど変わらない |
| （同）probe を読み込む Claude Code の起動（`CHECK` とその下と `check-wt` での起動と `claude mcp list`／`get`、確認用の `.mcp.json` を渡す `--strict-mcp-config`、GUI から `CHECK` を開く起動）は、A、B、D、D2 の後。`CHECK` と関係のないふだんの使用は決まりの外 | どれも probe に接続してから終わらせうる起動で、「7 日間省く」きっかけに当たりうる。B と D の間に入ると、測り直しに 7 日かかる。ふだんの使用まで止めると、最大 7 日 Claude Code が使えない。外にしてよいのは「省く」状態が server ごとに持たれる、という推測に立つので、そのことを §1.1 に書き、推測に頼らない形（D を B と同じ日に行う）も示した |
| （同）まだない probe の機能を使う手順（§4.9）は、コマンドを書かず、見ることだけを書く | フラグの名前と形は、機能を足す PR で決まる。存在しないフラグのコマンドを書くと、そのまま実行されて、probe が起動に失敗する。（2026-12-05: PR #39 で機能が入ったので、コマンドを書いた。下の行） |
| （同）止める pid は、先に `PID=<番号>` を自分で打たせ（1段目）、その後で残りのブロックを貼らせて（2段目）、`"${PID:?}"` で使う。signal は、`ps -o command=` のコマンドラインが `^<probe の絶対パス> serve ` に一致するときだけ送り（`grep -q` で判定し、コマンドラインは画面に出さない）、ブロックの最後で `PID` を空に戻す。一覧は `pgrep -lf "^<probe> serve "` | `<pid>` のような書き方は、zsh がリダイレクトとして読む。空のまま実行しても、何も止めない。1つのブロックの1行目を書き換える形は、そのまま貼ると時刻だけが出て何も送らずに終わり、利用者が迷うので、2段に分けた。目で見るだけの確認では、繰り返しの回で古い pid（OS が使い回しうる）に送りうる。`^` のない部分一致は、host が `sh -c` などで包んだときに包んだ側の行も通す。`ps` で argv 全体を画面に出すと、pid を打ち間違えたときに、ほかのプロセスの argv（token を含みうる）が出る。前提: host は、設定の `command`（絶対パス）で probe を直接起動する（推測。違えば `not sent` と出て、何も送らない） |
| （2026-12-05）PR #39 のフラグを使う回を、新しい回（フラグの回）にまとめ、続きの回と全部の回の間に置く。Claude Code では D2 の後。最小限の回と続きの回の中身は変えない | C8（B2 の材料）と C3（B1 の材料）は、全部の回（cwd、GUI、閉じ方の変種）より設計に効く。フラグの回の起動も probe を読み込むので、Claude Code の順番の決まり（§1.1）に従う。続きの回（Claude Code の D は B から 7 日以内）を変えないので、時間の決まりは増えない |
| （同）フラグの回は、確認ごと（C8、C3、C7）と host ごとに、専用の設定ファイル、server の名前、ログ、label を使う。先に §3.5 で保存し、終えたら戻す | `--exit-max` の数は、ログと label ごとに残る（PR #39）。専用のログなら、前の回の数に左右されず、`previous run:` の行も、その回の run どうしだけを結ぶ。新しい server の名前なら、最小限と続きの回の server の状態（Claude Code の「7 日間省く」、Cursor の有効・無効）に左右されない見込み（状態が server ごとに持たれる、という見立てに立つ【推測】）。保存と戻しは1か所（§3.5）にまとめ、`cp -n` で、最初に保存したものを上書きしない |
| （同）`--exit-max` は 5 | `--exit-max n` で自分から終わるのは n 回まで（ログの `self_exit` の数が n 以上なら、自分からは終わらない。`serve.go` の `decideSelfExit`、`TestExitMax`）。手で止める回の「止めるのは合わせて 5 回まで。5 回止めても起動し直すなら『5 回以上』」と同じ数になる（6 回目の probe が出れば「5 回以上」）。PR #39 の本文とレビューは 6 を挙げているが、6 では自分から 6 回終わり、手で止める回より1回多い |
| （同）C8 の自分で終わる回は、`--exit-after 30s`（モデルを呼ばない）を本体にし、`--exit-on-tool-call` は同じセッションの別の server で、任意にする。手で止める回は、比べる相手として残す | モデルを呼ばずに、終了コード 3 への反応と、起動し直しの回数と間隔が分かる。30 秒は、host の画面で接続を確かめる時間を取りつつ、5 回の連鎖が数分で終わる長さ。手で止める回（終了コード 0、SIGKILL）と比べると、host が終了コードで扱いを変えるかが分かる。2つのきっかけを別の server にしたのは、どちらで終わったかを label で分けるため |
| （同）C3 は、150 秒、4 秒、遅らせないものの3つの server を、同じセッションで。Claude Code は B と同じ環境変数で。Codex は `startup_timeout_sec = 180` の回を足す | 150 秒は、relay の最悪の起動（約 140 秒）より長い。4 秒は、Claude Code の「3 秒」の決まりに当たる長さ。遅らせない server は、同じセッションでの対照。Claude Code の環境変数は、runtime を固定し、新しい版を尋ねる形にするため。180 は、遅らせる 150 秒より長く、メモの案内（150 以上）にも合う。キーの位置は確かめていないので、結果から見分ける形にした |
| （同）C7 は `--linger 60s` と `--linger 2s` を同じセッションで。§4.8 の閉じ方は、どれも linger の設定で行い、ふつうの閉じ方（0）を足して、フラグの回に入れる。Ctrl+C の見方を、`pgrep` から要約の `stop:` の行に替える | 60 秒は上限で、host の手順の全体を見る。2 秒は、relay の stdin の終わりでの停止の時間（メモの §6.7）。ふつうの閉じ方は、relay がいちばん出会う閉じ方。linger の probe は止められても残るので、`pgrep` では「消えたか」を見られない |
| （同）linger 中の probe には、手順の中で signal を送らない。閉じてから 70 秒たっても残る probe（host に一度も止められていない probe）は、`stop:` の行がないことを結果に書いてから、KILL で止める | linger 中の2回目からの signal は記録されるだけで、probe は止まらない。自分で送ると、host が送ったものと見分けられなくなる。linger は最初に止められてから最大 60 秒で終わるので、70 秒後に残るのは止められていない probe で、SIGTERM を送ると、それが `stop:` の記録になる。SIGKILL なら記録は残らない（`exit` の行は `(no exit record ...)` になるので、自分で止めたことを §6.1 に書く）。KILL の行は、PR #38 の止める行と同じく、probe 本体のときだけ送る |
| （同）§5 の C6 は、`summary` の env の行で読む。`grep` の手順は、要約に出ない値（`--record-env` の値、`__CFBundleIdentifier` など）を見るときのために残す | `summary` が値を出すのは `PATH` と6つの変数だけ（`record.go` の `summaryEnvNames`）。§4.1 と §4.6 は、それ以外の値を生のログから読む |
| （2026-12-06）relay が `server/discover` に返す code は `-32601`（`Method not found`）。2026-07-28 のヘッダは作らない（オーケストレーターの判断） | `server/discover` を送る Claude Code と Codex が、どちらも同じプロセスで `initialize` に戻った code で、§6.3 の第一候補。`-32022` は、Codex が server を起動し直すので採らない。どの host も 2025-11-25 か 2025-06-18 で握手する（§6.3） |
