# 10. プロトコルの版（D14。(C)）

（2026-12-06）host の確認の最小限の回と続きの回の結果を、§10.1 の後半、§10.2、§10.3、§10.4 に入れた。この節の (C) のうち、C1、C2 は埋まった（場合 2）。C3 と、C7、C8 の一部は、まだ (C) のまま。

## 10.1 分かっていること（前半の箇条書きは host の確認の前から分かっていたこと。確認の結果は後半の表）

- Claude Code の新しい runtime は stdio の server に 2026-07-28 を尋ねることがあり、尋ねるのを 7 日間省くことがある【読んだ: `progress.md` §2、手順書 §4.1。公式ドキュメントの要約】。
- MCP の Go SDK v1.8.0 の client は、`server/discover` にどの error code を返しても `initialize`（2025-11-25）に戻る【読んだ: 手順書 §8。SDK での実測の記録】。host がこれと同じかは、確認の前は分からなかった（結果は下の表。Codex は `-32022` では同じプロセスで戻らない）。
- Codex の `startup_timeout_sec` の既定は 10 秒【読んだ: 手順書 §4.2】。Cursor のドキュメントは `type: "stdio"` を必須としている【読んだ: `progress.md` §2】。
- github-mcp-server（v2.3.0）は、`initialize` に 2026-07-28 を求められると 2025-11-25 で答える【読んだ: 調査メモ §3.5】。

**host の確認の結果（(A)。結果を反映（2026-12-06）。オーケストレーターの許可）。** ユーザーが本物の host で行った最小限の回と続きの回。詳細は手順書 §6.1、§6.2（このメモの作業では実行していない。【読んだ: 手順書と、オーケストレーターのまとめ】）。

| host（版） | 最初のメッセージ | `-32601` の後 | `-32022` の後 | `-32603` の後 |
|---|---|---|---|---|
| Claude Code（A は 2.1.332 で環境変数なし。B は 2.1.337 で `MCP_SDK_GENERATION=v2`、`MCP_PROTOCOL_NEGOTIATION=auto`。D、D2 も 2.1.337。A で試したのは `-32601` だけで、3つの code を比べたのは 2.1.337） | どの回も `server/discover`（`_meta` の版は 2026-07-28） | 同じプロセスで `initialize`（2025-11-25） | 同左 | 同左 |
| Codex（`codex-cli` 0.174.0） | `server/discover`（同） | 同じプロセスで `initialize`（2025-06-18） | 何も送らずに stdin を閉じ、約 260 ms 後に server を起動し直して、`initialize` から（毎回） | 同じプロセスで `initialize`（2025-06-18） |
| Cursor（IDE 3.33.23） | `initialize`（2025-11-25） | 送らないので対象外 | 同左 | 同左 |
| cursor-agent（2026.12.04-3564be9。対話） | `initialize`（2025-11-25） | 同上 | 同上 | 同上 |

- Cursor のドキュメントは `type: "stdio"` を必須としているが、`type` のない server も、Cursor（IDE）と cursor-agent で起動され、握手した（C5）。
- 上の Go SDK の client と違い、Codex は `-32022` では同じプロセスで戻らない。

## 10.2 確認の結果によらず決まっていること（実装はこのとおり）

- relay は `server/discover`（method の名前で見る）を hub に送らない（D14）。単独で `id` のある `server/discover` には、自分で JSON-RPC の error（下の code）を返す。**hub の起動を待たずに、すぐ返す**（§5.5。host の起動の待ち（C3）に当たらないように）。batch と `id` のないものは、下の2つの決まりのとおり（hub の起動を待っている間も同じ）。
- error の code と message は、relay の定数1か所に置く（確認の後に差し替えるだけにする）。**確定した値は `-32601`（`Method not found`。手順書 §6.3 の第一候補）**（(A)。結果を反映（2026-12-06）。オーケストレーターの許可。§10.3 の場合 2。code の選択はオーケストレーターの判断（2026-12-06）: `server/discover` を送る2つの host がどちらも同じプロセスで戻った code。`-32022` は、Codex が server を起動し直すので採らない。前の版は「仮の値は `-32601`」）。
- **`server/discover` を含む batch は、hub に送らない。** batch の中の要求（`id` のあるもの）の各 `id` に、`-32600`（Invalid Request）の error を返す（オーケストレーターの判断（2026-12-06）。§14.2 の「Q3 の前の決め 2」。§6.1）。
- **`id` のない `server/discover`（通知の形）は、hub に送らずに捨てる。** stderr にも出さない（同。§14.2 の「Q3 の前の決め 3」）。
- **読み（Q3 の実装で分かった（2026-12-07）。PR #60）:** code と message は `internal/relay/errors.go` の1か所にあり、message は `mcp-repo-relay: server/discover is not supported; use initialize`。単独の要求への答えには `data` を付けない（`code` と `message` だけ。§7.4 の `data` は付かない）。すぐ返すのは、中継がその行を取り込めたとき。通知の status を待つ間（§6.6）と、待ち行列がいっぱいの間（§6.2）は、その後ろの `server/discover` も待つ（「すぐ返す」は hub の起動を待たないという意味）。
- `initialize` は素通しする（host が 2026-07-28 を名乗っても、upstream が版を選ぶ）。relay は応答の版を読んで `MCP-Protocol-Version` を付ける（§6.4）。
- relay と hub は、2026-07-28 のヘッダ（`Mcp-Method`、`Mcp-Name`、`Mcp-Param-*`）を作らない。hub は `Mcp-` のヘッダを通す（M1）ので、作ることになっても hub は変えずに済む（M1 のメモ §6.2）。
- 新しい握手のメソッドが `server/discover` でなかった場合（手順書 §6.3 の最後の行）は、その名前を同じ定数の並びに足す。

## 10.3 確認の結果で変わること

| 場合 | 確認の結果 | relay の実装 | 変わる節 |
|---|---|---|---|
| 1 | どの host も、どの設定でも `initialize` を先に送る | 10.2 のまま（`server/discover` の扱いは予防として残す） | なし。README の D14 に結果を書く |
| 2 | `server/discover` を先に送る host があり、`-32601` で `initialize` に戻る（**2026-12-06 の結果は、これ**） | 10.2 のまま | なし。README の D14 に結果と code を書く（2026-12-06 に書いた） |
| 3 | 戻る host があるが、`-32601` では戻らず、別の code（例: `-32022` と `data.supported`）なら戻る。全部の host が戻る code がある | 定数の code（と `data`）を、全部の host が戻ったものに替える | §10.2 の仮の値 |
| 4 | どの code でも戻らない host がある（**2026-12-06 の結果は、これに当たらない**） | ユーザーの判断（README の D14 の変更）: (a) relay でヘッダを作る（§6.1 の読む範囲が広がる。`tools/list` の応答から `x-mcp-header` を覚え、`tools/call` ごとに `Mcp-Param-*` を作る。go-sdk の `mcp/streamable_headers.go` が参照の実装。調査メモ §4.3 の案2）、(b) その host を v1 の対象から外す、(c) host の設定で従来の握手に固定する（Claude Code の `MCP_PROTOCOL_NEGOTIATION=legacy`。手順書 §4.1 の C の回） | (a) を選んだときだけ: §6.1、§6.3、§12、§13（PR が1本増える。Q7）。(b)、(c) では relay の実装は変わらない（README の記述だけ） |

**結果（(A)。結果を反映（2026-12-06）。オーケストレーターの許可）:** 場合 2（§10.1 の表）。relay の実装は §10.2 のまま。code は `-32601` で確定し、2026-07-28 のヘッダは作らない（どの host も 2025-11-25 か 2025-06-18 で握手する）。Q7 は増えない。README の D14 に結果と code を書いた。

## 10.4 そのほか、確認で分かること

- C3（host の起動の待ち）: hub の起動は最大で約 140 秒かかる（承認待ち）。host がそれより短く打ち切ると、relay は終わるが、hub は起動を続け（§5.5）、次の relay（host が起動し直したとき）がそれを使う。**確認を待たずに書ける部分（(A)）:** Codex の `startup_timeout_sec` の既定は 10 秒とドキュメントで分かっているので、README §5.1 に「Codex なら `.codex/config.toml` の `startup_timeout_sec` を 150 以上にする」を書ける。**確認で決まる部分（(C)）:** host が実際に打ち切るか、何秒か、ほかの host（Claude Code、Cursor）に同じ案内が要るか。relay の実装は変わらない見込み（打ち切られても hub が二重に起動されないのは、B1 = L1 による）。手順書では §4.9（結果の欄は §6.2 の 20）。probe に、`initialize` への答えを遅らせる `--initialize-delay` が入った（PR #39）。それを使う手順は、手順書の §4.9（フラグの回）に入った（PR #40）。手順を案内するスクリプトも入った（PR #55）（(A)。実装にそろえた（2026-12-06）。オーケストレーターの許可。前の版は「手順を書き足す PR は、別のワーカーが作っている途中」）。
- C8（host が、運転中に終わった server を自動で起動し直すか）: relay が上限に当たって終わったとき（§8）と session を失って終わったとき（§6.4）に、利用者が何をすれば戻るかが変わる（自動で起動し直すなら、そのたびに最初の起動として承認が出うる。B2 の決定に添えた限定）。relay の実装は変わらない見込み。手順書には、C1〜C8 の対応表（手順書の冒頭）と、probe を手で止めて確かめる手順（§4.7。結果の欄は §6.2 の 17、18）がある（PR #38）。relay の終わり方（要求に error を返してから、終了コード 3 などで終わる）にそろえて probe が自分で終わるフラグ（`--exit-after`、`--exit-on-tool-call`、`--exit-code`、`--exit-max`）は PR #39 で入った。それを使う手順は、手順書の §4.7 の「自分で終わる回」に入った（PR #40。(A)。実装にそろえた（2026-12-06）。オーケストレーターの許可。前の版は「別のワーカーが作っている途中」。§16）。
- C7（host が relay を止める手順）: 手順書では §4.8（結果の欄は §6.2 の 14、19）。最初の動きの後に host が待つ時間を見る `--linger` が PR #39 で入った。それを使う手順は、C3、C8 と同じ PR #40 で手順書の §4.8 に入った（(A)。実装にそろえた（2026-12-06）。オーケストレーターの許可）。
- C4（7 日間省く）: 確認の前は、relay が `server/discover` に毎回同じ error を返すので、host の側の状態が変わり、利用者への影響（新しい版を使わなくなる）がありうると見ていた。結果は下（Claude Code 2.1.337 では省かれなかった。host の内部の状態は測っていない）。~~README に注記するかは決まっていない。~~ README には書かない（オーケストレーターが 2026-12-07 に決めた。§15.3）。
- C1 と C3 の組: Claude Code が「起動に 3 秒を超えた server は新しい版で接続しない」なら、承認待ちの relay は、いつも従来の握手になる。v1 は 2025-11-25 までなので、困らない見込み【推測】。
- C6（host が渡す環境）: hub の環境は、最初に hub を起動した relay の環境（README §5.1 の注意）。確認の前は、Codex が親の環境の一部しか渡さないなら、`HOME`、`TMPDIR`、`XDG_STATE_HOME` も欠けうると見ていた（§4.3、§4.4 の state dir と socket の置き場所が host ごとに変わり、同じ key でも hub が分かれる。§16）。結果は下: Codex は 9 個を渡し、`HOME` と `TMPDIR` はターミナルと同じだった。渡らない見込みなのは、利用者が自分で設定した `XDG_STATE_HOME`。

**確認の結果（(A)。結果を反映（2026-12-06）。オーケストレーターの許可）。** 手順書 §6.2 の欄の要約。下の「relay への意味」は、オーケストレーターの読みで、決定ではない（README §5.1 の案内と、§16 の材料）。

- C3: 未測定（フラグの回）。上の (C) の部分は、まだ決まらない。
- C4: Claude Code 2.1.337 では、D（B の後）でも D2（運転中に2つを止めた後）でも、3つの server とも `server/discover` から始まった（止めなかった対照も同じ）。この版では、error を返してふつうに閉じても、運転中に止めても、省かれなかった。~~README に注記するかは決まっていない。~~ README には書かない（オーケストレーターが 2026-12-07 に決めた。§15.3）。
- C6: cwd は、4つの host とも起動したフォルダ。`HOME` と `TMPDIR` は、4つともターミナルと同じ。`XDG_STATE_HOME`、`XDG_CONFIG_HOME`、`XDG_RUNTIME_DIR` は、どの host も渡さなかった。ただし、確認に使ったターミナルにも設定がなかった。Claude Code は親の環境をほぼ全部渡す。Codex は 9 個（`HOME`、`LANG`、`LOGNAME`、`PATH`、`SHELL`、`TERM`、`TMPDIR`、`USER`、`__CF_USER_TEXT_ENCODING`）、cursor-agent は 8 個（`HOME`、`LOGNAME`、`NODE_DISABLE_COMPILE_CACHE`、`PATH`、`SHELL`、`TERM`、`TMPDIR`、`USER`）だけを渡す。Cursor（IDE）は多め（ターミナルの環境の多くに、Cursor 固有の名前を足したもの）。
  - 読み: 利用者がシェルで `XDG_STATE_HOME` を設定していると、Codex と cursor-agent には渡らない見込み（渡した変数の一覧からの読み。`XDG_STATE_HOME` を設定した環境では測っていない）。そうなら、host ごとに state dir が分かれ、hub も分かれうる（§16 の危険のとおり）。`SSH_AUTH_SOCK` や `OP_*` も、Codex と cursor-agent には渡らない。Claude Code は、ほかの `XDG_*`（`XDG_DATA_DIRS`）を渡していた。
  - 決めたこと（オーケストレーターの判断（2026-12-06）。§14.2）: state dir の決め方は変えない。README の注意に書く（Q6）。理由: `HOME` と `TMPDIR` は4つの host で同じで、ずれるのは利用者が `XDG_STATE_HOME` を自分で設定した場合だけ。→ **書いた（2026-12-07。Q6 = PR #67。README §6.1 の「注意（host が渡す環境）」と、§5.1 の「host ごとの注意」の「環境」）。**
- C7: 最初の動きだけ分かった。Claude Code は閉じるときに SIGINT。Codex は、短い起動では stdin の EOF、session の間ずっと動いていた probe には SIGTERM。Cursor（IDE）と cursor-agent は stdin の EOF。stdio は、Codex だけが pipe で、ほかは socket。relay の止まり方で足りるかは、その後の動き（`--linger` の回。未測定）を見てから判断する。
- C8（手で止める回だけ。自分で終わる回は未測定）:
  - Claude Code 2.1.337: SIGTERM でも SIGKILL でも、自動では起動し直さない（見ていた間: SIGTERM は約 10 分、SIGKILL は約 4 分）。`/mcp` に failed（SIGTERM）か disconnected（SIGKILL）と出る。`/mcp` でその server を選んで reconnect すると戻る。
  - Codex 0.174.0: 起動のしかたが2通り見えた（原因は分からない）。(i) 起動から閉じるまで server を動かし続ける形では、SIGTERM の 4.8 秒後に、その server だけを起動し直し、握手と `tools/list` の後、約 2 秒で閉じた。(ii) 設定の全部の server を、tool の一覧を取るためだけに短く起動して閉じ（1.5〜2.2 秒）、tool を呼んだときにその server だけを起動して動かし続ける形では、SIGTERM の後 60 秒の間は新しい run がなく、`/mcp` は failed。tool を呼ぶと起動し直すかは未確認。SIGKILL は未測定。
    - 報告の判定: (ii) の SIGTERM の回で、スクリプトは「119 秒後に起動し直した」（`restarted: true`）と書いている。
    - 読みと根拠（オーケストレーターの読み）: それは起動し直しではなく、ユーザーが `/mcp` を開いたときの短い起動と読んだ。根拠は、その時に設定の全部の server が同時に、約 1.7 秒だけ起動したこと（(ii) の短い起動と同じ形）。
  - Cursor（IDE）3.33.23: SIGTERM でも SIGKILL でも、300 秒後に自動で起動し直した。止めた server は「Needs Attention」（「Error - Show Output」）になり、起動し直すと Connected に戻る。利用者の操作は要らなかった。繰り返すか（また終わったら、また 300 秒後か）は未測定。
    - 報告の判定: スクリプトの待ち（60 秒を2回と、画面を見た後）の間は新しい run がなかったので、報告は SIGTERM でも SIGKILL でも「起動し直さない」（`restarted: false`）と書いている。
    - 読みと根拠（オーケストレーターの読み）: 300 秒後の起動し直しは、スクリプトの判定ではなく、オーケストレーターの読み。根拠は、記録の時刻（SIGTERM は 14:03:56 UTC に止め、14:08:56 に新しい run。SIGKILL は 14:09:45 に止め、14:14:45 に新しい run）と、何もしなくても戻ったというユーザーの観察。
- **relay への意味（オーケストレーターの読み。決定ではない。README §5.1 の案内と §16 の材料）:**
  - Codex は、server を「tool の一覧を取るためだけに短く起動して閉じる」ことがある。relay は、短い間に何度も起動され、すぐ stdin の EOF を受けうる。最初の tool の呼び出しのときに、relay（と hub）が起動する形もある。
  - Cursor（IDE）は、終わった server を 300 秒後に自動で起動し直す。relay が上限に当たって終わった後（§8）も、Cursor が起動し直すので、そのたびに最初の起動として承認が出うる（B2 の決定に添えた限定のとおり。§14.1）。
  - Claude Code は起動し直さない。利用者が `/mcp` の reconnect で戻す。
