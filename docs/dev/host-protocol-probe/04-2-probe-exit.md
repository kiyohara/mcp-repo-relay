# 4. host ごとの手順（続き: 4.7）

## 4.7 運転中に probe が終わる（C8。手で止める回は続きの回、自分で終わる回はフラグの回）

設計メモ `docs/dev/design/m2-relay/`（PR #37）の案では、relay は、運転中に hub を失って続けられないとき、その要求に error を返して終わる（メモの §8、§9.2。終了コードは 3。起動し直した hub が ready の前に失敗したときは 1 か 2。運転中の動きはメモの §14 の B2 で、ユーザーの判断がまだ）。そのとき host が server を自動で起動し直すか、何回、どの間隔で、何をきっかけに起動し直すか、利用者に何が見えるか、利用者が何をすれば戻るかを確かめる（メモの §0.8 の C8。メモの §14 の B2 の材料）。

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
