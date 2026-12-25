# 4. host ごとの手順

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

## 4.1 Claude Code（CLI）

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

## 4.2 Codex（CLI）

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

## 4.3 Cursor（IDE）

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

## 4.4 cursor-agent（CLI）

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

## 4.5 サブフォルダと git worktree からの起動（cwd の確認。README §11-2）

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

## 4.6 GUI からの起動（M4 の PATH の確認）

同じ設定のまま、host を GUI から起動して、`PATH` と `lookup` の行を、ターミナルからの起動と比べる。

- Cursor: Dock、Finder、Spotlight から起動して、`CHECK` のフォルダを開く（ターミナルの `cursor .` ではなく）。
- Claude Code: デスクトップアプリや IDE の拡張から、`CHECK` のフォルダのセッションを開く（`.mcp.json` をターミナルの CLI と同じように読むかは、ドキュメントに明記がない）。**`CHECK` を開くこの起動は、probe を読み込みうるので、§4.1 の A、B、D、D2 の後に行う**（§1.1 の「Claude Code の順番の決まり」。`CHECK` と関係のないフォルダを GUI で開くのは、この決まりの外）。

見るのは次の点。

- `lookup op` と `lookup docker` が `(none)` で、括弧の中（README §5.1 のフォルダを補った場合）にパスが出ていれば、「GUI 経由の PATH は狭いが、補えば見つかる」ことになる（D20 の前提の確認）。
- `lookup git` が `/usr/bin/git` になるか（§5.1 の注意）。
- 生のログの `start.env` の `__CFBundleIdentifier` で、どのアプリから起動されたかが分かる。
