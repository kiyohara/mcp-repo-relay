# 6. 結果を書く

## 6.1 実行の記録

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

## 6.2 確かめる項目と、結果の欄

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

## 6.3 結果を D14 にどう当てはめるか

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
