# progress.md — オーケストレーション用の状態ノート

mcp-repo-relay の開発を取りまとめるセッション（オーケストレーター）が、現在の状態、決まったこと、未決事項、次の手順を把握するためのノート。**仕様は README.md、作業ルールは CLAUDE.md、このファイルは「いまどこにいて次に何をするか」** を受け持つ。

- このファイルを変更するのはオーケストレーターだけ。状態が変わるたびに更新し、main に直接コミットして push する。
- 細部はここに書かず、場所を指す（README §10、`docs/`、PR の本文とコメント）。
- 2026-11-27 に M0 の完了にあわせて全面的に整理した。それ以前の経緯（Cowork セッションからの引き継ぎ、cloud セッションでの開発の制約、M0 の各 PR の経過）は、`git show 82c3c2a:progress.md` で読める。
- **2026-12-07 に M2 の完了にあわせて、もう一度整理した。M1 と M2 の経過（PR ごとのレビュー、確かめ、オーケストレーターの判断、ユーザーとのやりとり）は、`git show d5ec1e3:progress.md` の §1、§2 で読める**（長い。必要な PR の番号で検索する）。

---

## 1. いまの状態（2026-12-08）

| マイルストーン | 状態 |
|---|---|
| M0（調査と雛形） | **完了。** PR #1〜#4 |
| M1（hub 単体） | **完了（2026-11-30）。** 設計メモ（PR #6。`docs/design/m1-hub.md`）、実装の PR #7〜#23、後片付けと直しの PR #24〜#26、#28〜#34。exec と docker の両方で、完了条件の自動テストが通る。実物（Docker、`op`、MCP host）での確認は M4 |
| M2（relay） | **完了（2026-12-07）。** 設計メモ2本（PR #36 = `docs/design/m2-owner-check.md`、PR #37 = `docs/design/m2-relay.md`）、実装（下の表）、README（PR #67）。完了条件の自動テストが、Linux と macOS（`--race`）で通る。本物の host と upstream での確認は M4 |
| M3（ライフサイクルと運用コマンド） | **実装中。** 設計メモ（PR #70。`docs/design/m3-lifecycle.md`。Codex のレビュー5回の直しと、ユーザーの判断10件）は main に入った（2026-12-08）。実装は 10 本の PR（メモ §12）。最初の波（P1〜P4）が進行中 |
| M4、M5（配布） | 未着手 |

- **main には、M2 の完了（PR #67。`ceba61a`）の後、PR #68（`CLAUDE.md`。`efa34e4`）、PR #69（メモに Q6 の印。`5f184ec`）、PR #71（テスト4本を関門に。`422f3ad`）が入った（2026-12-08）。続いて、PR #70（M3 の設計メモ。`134656a`）が入った。続いて、PR #72（`CLAUDE.md` のレイアウトの行に `ops`。`03f6a51`）と、M3 の実装の最初の波（PR #73、#76、#75、#74。先頭は `444e8b2`）が入った。ほかは `progress.md` だけのコミット。** 開いている PR は、いまはない（P5a が作る）。
- **M2 の PR（全部 merge 済み。経過は、PR の本文とコメント、古い版の `progress.md`）:**

| 役 | PR | 中身 |
|---|---|---|
| W0 | #42、#46、#48、#51 | darwin の vet と lint を CI と `check` に。exec の upstream の listener の持ち主の確認（`internal/upstream`、`internal/hub`）と、その直し |
| R | #43 | README §10 に M2 の判断（D54〜D73） |
| Q1 | #44、#54 | `internal/state`（key、state dir、lock、記録、socket のパス。fallback の名前は D75） |
| Q2 | #49 | hub の、relay 向けの口（`--lock-fd`、`--config-stdin`、`--config-sha256`、`--key`、予算） |
| Q4 | #52 | `internal/relay/start.go`（hub の起動と再利用） |
| Q3 | #60 | `internal/relay/proxy.go` など（stdio ⇔ Streamable HTTP の中継） |
| Q5a | #62 | `internal/cli/relay.go`、`internal/relay/relay.go`（CLI の入口と `Run`）。`start.go` の darwin の不具合（fd の一覧）の直しを含む |
| Q5b | #64 | 運転中の hub の起動し直し（口、上限、印 (iii)） |
| Q6 | #67 | README を M2 の後の形に。`docs/manual-test.md` に #45〜#52 |
| メモの反映 | #56、#61、#63、#66 | `docs/design/m2-relay.md` を、実装にそろえる |
| host の確認 | #55、#57、#58、#59 | `scripts/manual/host-probe/`（ユーザーが実行する手順）と、結果（`docs/host-protocol-probe.md` §6） |
| テストの道具 | #50、#65 | 手で確かめる項目のスクリプト。op のモックの関門 |
| ワーカーの定義、`CLAUDE.md` | #41、#45、#47、#53 | `relay-worker` の定義、`CLAUDE.md` の行 |

- **M2 で、ユーザーが決めたこと（主なもの。全部は、メモ §14.1 と README §10）:** B1〜B8（lock を hub に引き渡す、運転中の起動し直しと上限、予約名、など。2026-12-05）。Q3 の前の host の確認は、ユーザー本人が実行する。README §10 の、実装より強いことを書いた判断の行（D4、D6、D14、D21、D26、D56、D62、D63、D64）は、文を残して、末尾に参照の注を添える（2026-12-07）。
- **M2 で、オーケストレーターが決めたこと（合意済みの方針の範囲内。メモ §14.2 に全部ある）:** `server/discover` には `-32601`。中継と `Run` の間の口（`connect`）。signal の後の終了コードは 0。stdin と stdout を閉じない。起動し直しの前に見る順番。口が state を読めないときは終了コード 1。host の自動の起動し直しは止めない。

## 2. 次の手順

**いまここ（2026-12-09 の 23:29。JST。`date` で確かめた）: PR #81（P8）の最後の作業が push された（先頭 `e9f1e23`、tree `a6f8c9b`。main の merge `3355cb0`、README の M3 の完了 `f179277`、メモの注と手順書 `e9f1e23`。どれも署名あり）。オーケストレーターが、最後の差分（README、メモ、手順書の、P9 の後に足した分）を全部読み、スクリプトで、PR が3つの文書だけを変えること、D1〜D75 のうち変わった8行が元の文を先頭に持つこと、メモの削除が 0 行であることを確かめた。**CI（run 48322886076）は、lint と test が成功。** レビューの記録を PR のコメントに残した（issuecomment-7554295638）。PR #82 の merge の後の main の CI（`e0488d4`。run 48322110496）は成功（2026-12-09 の 23:29）。**ユーザーに、PR #81 の merge を聞く**（新しい D の一覧 D76〜D98 と、メモと違う所を見せる）。merge の後: main の CI → M3 の完了の報告 → M4 の前に聞くこと。**

（1つ前の記録。上が新しい）

**いまここ（2026-12-09 の 23:17。JST。`date` で確かめた）: PR #82（P9）は、CI 成功（run 48320491705）を読み、ユーザーの確認（「merge する」）を得て、main に入った（`e0488d4`。main の中身は、PR の head `e42cef7` と、`progress.md` を除いて同じ。リモートのブランチは消した）。**M3 の実装とテストの PR は、9本とも main に入った（#73〜#80、#82）。残りは P8（PR #81。文書）だけ。** P8 の作者（`a1c445366b8d5956a`）に、最後の作業を頼んだ: main を merge し、README §12 の M3 を「完了」にし、P9 の申し送り（メモ §11.1 の注、手順書の期待の文面）を足し、push の後に CI を読む。main の CI（`e0488d4`。run 48322110496）は成功。**

- 次: P8 の差分を読む → CI → ユーザーに merge を聞く（新しい D の一覧（D76〜D98）と、メモと違う所（`ps` の `SERVER` 欄など）を見せる）→ M3 の完了の報告と、M4 の前に聞くこと（E2E の PAT、本物の `op`、`CLAUDE.md` の署名の文）。

（1つ前の記録。上が新しい）

**いまここ（2026-12-09 の 23:15。JST。`date` で確かめた）: PR #82（P9）の CI の失敗の直しが push された（`e42cef7`、tree `7c3e80c`。署名あり。`acceptance_test.go` だけ、+43/−4。運用コマンドに渡す PATH を、テストのフォルダだけにし、実行の前に、解決先を確かめる）。オーケストレーターが差分を読んだ。**CI（run 48320491705）は、lint と test が成功。** PR のコメントに補いを残した（issuecomment-7553914799）。4 コミット、どれも署名あり。**ユーザーに merge を聞いている。** その後: P8 に、§12 の M3 の「完了」と、P9 の申し送りを足させる → 差分を読む → CI → P8 の merge を聞く。**

- **学び（§5 の運用ルールに足す候補）:** 1つ前の CI の失敗（`a007789`）も同じ原因だったが、test が実行中のまま2回目のレビューを出し、結果を読んでいなかった。**レビューを出す前か、遅くとも直しを頼む前に、その head の CI の結果を読む。** 出力の全体を比べるテストは、PATH の探し先など、環境に依る行を、決めた環境で作る。

（1つ前の記録。上が新しい）

**いまここ（2026-12-09 の 23:01。JST。`date` で確かめた）: PR #82（P9）の `409aa1e` の CI（run 48318124526）で、**test が失敗した**（lint は成功）。`TestAcceptKill9/exec` の、`doctor` の stdout の全体の比べで、`docker:` の行だけが違う（CI のランナーの `/usr/bin/docker` を見つけた。期待は「PATH にない」）。原因は、テストが `doctor` に渡す PATH がシステムのフォルダを含むこと（製品の誤りではない。`doctor` は探しただけで、実行していない）。運用コマンドに渡す PATH を、テストが決めたフォルダだけにする直しを、同じ作者（`a7878d418bc690c6c`）に頼んだ。直しの後、差分を読み、CI を読んでから、merge を聞く。PR #81（P8）は、P9 が main に入るのを待っている。**

（1つ前の記録。上が新しい）

**いまここ（2026-12-09 の 22:57。JST。`date` で確かめた）: PR #82（P9）の2回目の直しが push された（先頭 `409aa1e`、tree `b305945`。署名あり。`acceptance_test.go` と `hub_records_test.go` の `requireWarn` だけ、+156/−68）。オーケストレーターが差分を全部読み、R1〜R6 とも扱いのとおりと確かめた（Codex の3回目は出さない）。PR の全体で signal を送る所は4か所（回収の前の `Process.Kill()` が3つと、hub の役の、自分への SIGKILL）。レビューの記録を PR のコメントに残した（issuecomment-7553404453）。CI は実行中。次: CI を読む → ユーザーに merge を聞く → P8 に、§12 の M3 の「完了」と、P9 の申し送りを足させる → P8 の merge を聞く。**

（1つ前の記録。上が新しい）

**いまここ（2026-12-09 の 22:23。JST。`date` で確かめた）: PR #82（P9）の Codex の2回目が戻った（revise first。`.git/orch-notes/M3-P9-codex-1.md` の「Pass 2」の節）。S1〜S5 と NIT は閉じ、signal を送る所は、どれも決まりのとおり。残りの6件（R1〜R6。どれもテスト: 遅れて出るコンテナの後片づけ、relay の stdout が詰まる場合、`hub.log` の大きさを生のバイト数で比べる、WARN の行の全体、last request が空でないこと、pipe の後片づけ）を直すと決め、同じ作者（`a7878d418bc690c6c`）に頼んだ。直しの後は、オーケストレーターが差分を全部読んで確かめる（Codex の3回目は出さない）→ CI → ユーザーに merge を聞く。PR #81（P8）は、P9 が main に入るのを待っている。**

（1つ前の記録。上が新しい）

**いまここ（2026-12-09 の 22:20。JST。`date` で確かめた）: PR #82（P9）の1回目の直しが push された（先頭 `a007789`、tree `340bb3b`。`internal/cli/acceptance_test.go` だけ、+517/−109。署名あり。共有の helper と製品のコードは変わっていない）。直しが大きい（relay の起動の道を、このファイルの中に作った）ので、Codex の2回目を出した（`a592b0abf12107a2d`）。PR #81（P8）は、2回のレビューの直しと確かめが済み、P9 が main に入るのを待っている。**

（1つ前の記録。上が新しい）

**いまここ（2026-12-09 の 22:03。JST。`date` で確かめた）: PR #81（P8）の2回目の直しが push された（先頭 `7d53be4`、tree `15d8b78`。4 コミット、署名あり。3 ファイル、+102/−75）。オーケストレーターが、README とメモの変わった行の全部と、手順書の「決まり」「準備」「道具の関数」の全文を読み、扱いのとおりと確かめた（Codex の3回目は出さない）。D1〜D75 のうち変わった8行は、元の行を先頭にそのまま持つ（スクリプトで確かめた）。**P8 は、P9 が main に入るのを待つ**（その後、§12 の M3 を「完了」にし、P9 の申し送りを足してから、merge を聞く）。PR #82（P9）は、作者（`a7878d418bc690c6c`）が、1回目の指摘を直している。**

（1つ前の記録。上が新しい）

**いまここ（2026-12-09 の 21:53。JST。`date` で確かめた）: PR #81（P8）の Codex の2回目が戻った（revise first。`.git/orch-notes/M3-P8-codex-1.md` の「Pass 2」の節）。1回目の 29 件のうち 22 件は閉じた。D1〜D75 は完全に同じ、メモの削除は 0 行、README §12 の「見分け方の案内」は正しい。残り（手順書 P1〜P7、README とメモ Q1〜Q8）を全部直すと決め、同じ作者（`a1c445366b8d5956a`）に頼んだ。直しの後は、オーケストレーターが差分を全部読んで確かめる（Codex の3回目は出さない）。PR #82（P9）は、作者が、1回目の指摘を直している。**

- **手順書の残り（いちばん大事）:** `killhub` が、2回目の開始時刻を照らしていない（最初に控えた key、pid、開始時刻を、両方の回で照らす。最後の照らしの後にも、pid が使い回される隙間は残る、と書く）。cleanup の `rm` の条件（作ったフォルダの同一、stop と touch の成功、全部の lock が free、を、1つの関数の中で）。対話の zsh では `#` がコメントにならない。**手で行う kill は残す**（オーケストレーターの決め。自動のテストは、hub が自分に SIGKILL を送る形で、同じ場面を確かめている）。

（1つ前の記録。上が新しい）

**いまここ（2026-12-09 の 21:46。JST。`date` で確かめた）: PR #81（P8）の1回目の直しが push された（先頭 `e35da30`、tree `bb3cb35`。4 コミット、署名あり。3 ファイル、+191/−122。メモの元の文の削除は 0 行）。作者の報告では、MUST 22、SHOULD 5、NIT 2 を全部直し、Codex の読みがコードと違った所はない。Codex の2回目を出した（`a782506f0bc23d608`。手順書の shell を、zsh と macOS の目で読むことも頼んだ）。PR #82（P9）は、作者（`a7878d418bc690c6c`）が、1回目の指摘を直している。**

- 手順書の `kill` は `killhub` を通す形になった（送る直前に、`meta.json` の `hub_pid`、health の pid、コマンドの名前、fd 3 が、その state dir の `hub.lock` であること、を2回照らし、開始時刻を目で確かめて `yes` を打ったときだけ送る）。手順書の helper は、まだ誰も実行していない下書き（文書にそう書いてある）。

（1つ前の記録。上が新しい）

**いまここ（2026-12-09 の 21:42。JST。`date` で確かめた）: PR #82（P9）の Codex の1回目が戻った（revise first。must-fix 3、should-fix 5、nit 3。どれもテストの側。`.git/orch-notes/M3-P9-codex-1.md`）。全部を直すと決め、同じ作者（`a7878d418bc690c6c`）に頼んだ。PR #81（P8）は、作者（`a1c445366b8d5956a`）が、1回目の指摘を直している。**

- **P9 の扱いの要点:** M1 起動の直後に、upstream を終わらせる cleanup を登録する（途中で落ちても、偽物が残らない）。M2 relay の途中の失敗で、共有の `startRelayCmd` の cleanup が、Wait の後に Kill を送る → **共有の helper は変えず、受け入れのテストの中では、relay を、回収を後で始める形で起動する**（オーケストレーターの決め）。M3 `ps` と `doctor` は、stdout の全体と、空の stderr を比べる。ログは、行の完全一致と、世代ごとに。stop のテストは、fallback の socket の道を確実に通す。
- **M3 の後の候補に足す:** M2 からの、共有のテストの helper の、失敗の道の signal（`relay_test.go` の `startRelayCmd` の後片づけ、`relayFixture.stopHubs` の SIGTERM、`fakedocker.New` の後片づけ）。
- 前景の hub は、いまの `hubConfig` のままでよい、と答えた。

（1つ前の記録。上が新しい）

**いまここ（2026-12-09 の 21:37。JST。`date` で確かめた）: P9（`m3-acceptance`）の実装が終わり、draft PR #82 になった（head `285585a`、tree `db8ade4`、親は `ad94948`。1 コミット、署名あり。4 ファイル、+825/−21。**製品のコードの変更はない。製品の誤りは見つからなかった**（作者の報告）。作者 `a7878d418bc690c6c`、worktree `.claude/worktrees/agent-a7878d418bc690c6c`。文脈の圧縮が1回）。Codex の1回目を出した（`a54135c2dd335e810`。問い A〜H）。PR #81（P8）は、同じ作者（`a1c445366b8d5956a`）が、1回目の指摘を直している。**

- **P9 の中身:** `internal/cli/acceptance_test.go`（`TestAcceptIdle`、`TestAcceptKill9`、`TestAcceptStop`。exec と docker。どの経路にも「関係のないもの」を置く）、`hub_self_kill_test.go`（hub の役が、`CLI_TEST_HUB_KILL9_DIR/<pid>.kill9` ができたら、自分に SIGKILL を送る）、`main_test.go`（`hubRole` に `watchSelfKill()` の1行）、`hub_records_test.go`（`startUnreaped`／`startReadyUnreaped` の後片づけを、回収を始めた後は signal を送らない形に）。オーケストレーターが、差分の中の signal を送る所を全部見た（helper の `Process.Kill()` の2か所と、自分への SIGKILL だけ）。
- **作者の実行:** `check`、macOS の 15 パッケージと `--race`、cli の繰り返し（Linux と macOS の 10 回。新しいテストと、変えた helper を使うテストを 20 回）が通った。mutation 4点は検出。stub の `op` の記録はない。
- **限り（作者）:** 失敗の道では、共有の helper が signal を送る（`relayFixture.stopHubs` の SIGTERM、`startRelayCmd` の後片づけの Kill、`fakedocker.New` の後片づけ。どれも、この PR の外）。docker の「CLI の pid がある」の期待は、偽の Docker のふるまい（`docs/test-doubles.md` の T30）に依る（本物は M4 で手で確かめる）。
- **作者の問い:** 前景の hub を、いまの `hubConfig` のままにするか、repo の `srv.toml` を別の socket で動かす形に強めるか。→ Codex の答えを見て決める（いまの形で足りる見込み）。
- **P8 への申し送り（P9 から）:** 手順書の kill -9 の後の手順に、実際の文面を載せる（WARN の行、`ps` と `doctor` の行、idle の行、`stop` の行）。本物の docker の CLI が残るかは、M4 で手で確かめる。メモ §11.1 に、kill -9 の口の1文。P9 が main に入った後、README §12 の M3 を「完了」に。

（1つ前の記録。上が新しい）

**いまここ（2026-12-09 の 21:30。JST。`date` で確かめた）: PR #81（P8）の Codex の1回目（文書をコードと照らす）が戻った（revise first。must-fix 22、should-fix 5、nit 2。`.git/orch-notes/M3-P8-codex-1.md` に、文書の行、コードの根拠、直す形）。全部を直すと決め（文書は、コードに合わせる）、同じ作者（`a1c445366b8d5956a`）に頼んだ。直しの後、Codex の2回目を出す。P9（`a7878d418bc690c6c`）は、まだ作業中。**

- **主な食い違い:** 手順書が、記録や health の pid だけで `kill` を書いていた。偽の upstream が終わる前に、作業フォルダを消す手順だった。README の §12 などに、実装にない SIGKILL と自動の掃除が残っていた。`/_relay/stop` の 202 の条件、idle の「以上」と見張りの間隔、`doctor` の 10 秒の意味、運用コマンドの終了コードの例外、D77・D79・D81〜D84・D87・D93・D97 の理由の言い方。
- **確かめられたこと（Codex）:** D1〜D75 は、文面を保った末尾の追記だけ。メモは、追加だけで、削除は 0 行。README は、M3 の完了を言っていない。足した文に、個人の情報はない。コマンドの形、終了コード、stop の通信、予算と上限の数字、状態のファイル、`ps` の見出しと状態の語は、コードと合う。
- **オーケストレーターの決め:** 手順書 §6 の配分（#53〜#56 は偽の upstream で、いま手で確かめられる。#57〜#60 は M4 まで保留）は、この配分でよい。

（1つ前の記録。上が新しい）

**いまここ（2026-12-09 の 21:19。JST。`date` で確かめた）: P8（`m3-readme`）の文書が書き上がり、draft PR #81 になった（head `7ea0e8f`、tree `b727d03`。5 コミット、どれも署名あり。`README.md`、`docs/manual-test.md`、`docs/design/m3-lifecycle.md` の3ファイル、+403/−53。コードの変更はない。作者 `a1c445366b8d5956a`、worktree `.claude/worktrees/agent-a1c445366b8d5956a`。文脈の圧縮が2回）。Codex の1回目（文書をコードと照らす）を出した（`a4814aec3ee6e5b4c`。問い A〜F）。P9（`a7878d418bc690c6c`）は、まだ作業中。**

- **P8 が保留にしているもの:** README §12 の M3 の「完了」と、自動テストで確かめたこと（P9 が main に入った後に、オーケストレーターが伝える）。
- **新しい D は D76〜D98（23 行）:** D76 残りは知らせるだけ（U1）、D77 `/_relay/stop`（U2）、D78 `hub.log` は回転しない（U3）、D79 `doctor` は起動試験をしない（U4）、D80 O-1 と signal 0、D81 hub の起動時に問い合わせない（O-2）、D82 idle の終了コードは 0、D83 本文の読みに期限を付けない、D84 idle の時計、D85 `stop` は起動の途中の hub を待つ、D86 watchdog は作らない・SIGHUP は変えない、D87 運用コマンドの終了コード、D88 `logs` が選ぶ相手、D89 `logs` の絞り込みと `--raw`、D90 `leftovers` は利用者が消す、D91 `.rejected`、D92 PATH の補完、D93 `--state-dir` の結びつけ、D94 idle の判定と止める順、D95 記録の形と正規のバイト列、D96 `stop` は POST を1回・期限は1つ、D97 出力に `docker rm -f` を出さない、D98 `ps` の SERVER は記録だけ。**merge を聞くときに、ユーザーに見せる。**
- **作者の問い（オーケストレーターの扱い）:** 手順書 §6 の #53〜#56 は、偽の upstream を exec の upstream として使う形（本物の `op`、Docker、MCP host を使わない）。本物の upstream と Docker での確かめは、M4 まで待つ #57〜#58 だけ。→ **認める方向**（M3 の時点で、PAT なしで手で確かめられる。M4 の E2E が本物を扱う）。Codex の答えを見て確定し、merge を聞くときにユーザーに伝える。
- **作者が見つけた、ほかの文書の点（触っていない）:** `CLAUDE.md` の署名の文と、README §14.2 の表の「コミットの署名」の行が、いまの署名の仕組みと合っているか。m1／m2 のメモに、M3 を未来形で書いた所が残りうる。

（1つ前の記録。上が新しい）

**いまここ（2026-12-09 の 20:50。JST。`date` で確かめた）: P9（`a7878d418bc690c6c`）と並行して、**P8（`m3-readme`。README、`docs/manual-test.md`、設計メモの仕上げ。コードは変えない）のワーカーを起動した（`a1c445366b8d5956a`。依頼文は `.git/orch-notes/briefs/M3-P8.md`）**。文書だけで、P9（`internal/cli` のテスト）と重ならない。P8 には、README §12 の M3 を「完了」と書く行を保留にさせている（P9 が main に入った後に、オーケストレーターが伝える）。P9 の結果で足す分（§11.1 の kill -9 の口の1文、手順書に写す観測）も、後で伝える。PR #80 の merge の後の main の CI（`ad94948`。run 48295100737）は成功（2026-12-09 の 20:54 に読んだ）。**

- P8 の依頼文に、メモと実装が違う所の一覧（分かっている分）と、M3 の後の候補の一覧を入れた。P8 の PR は、README §10 の新しい D（D76 から）を含む。**P8 の merge を聞くときは、新しい D の一覧と、`ps` の `SERVER` 欄など、メモと違う所の README への書き方を、ユーザーに見せる。**

（1つ前の記録。上が新しい）

**いまここ（2026-12-09 の 20:48。JST。`date` で確かめた）: PR #80（P7b）は、CI 成功を読み、ユーザーの確認（「merge する」）を得て、main に入った（`ad94948`。main の中身は、PR の head `6b32db6` と、`progress.md` を除いて同じ。リモートのブランチは消した）。**P9（`m3-acceptance`。完了条件のテスト）のワーカーを起動した（`a7878d418bc690c6c`。依頼文は `.git/orch-notes/briefs/M3-P9.md`）。** main の CI は実行中（結果を読むまで、`progress.md` を push しない）。**

- **M3 の残り:** P9（実装中。製品のコードは変えない。製品の誤りを見つけたら、直さずに報告）→ P8（README、手順書、メモの確定。申し送りは、1つ前までの記録にたまっている）。10 本のうち8本が main に入った。
- **片づけ:** P5a の作者、P10 の直し、P7a の直しの worktree と手元のブランチを消した（変更がなく、head が main に入っていることを確かめた）。残る worktree: `agent-a2963f1f870d748c2`（P7b の作者。P9 が製品の誤りを見つけたときに再開しうる）、`agent-a7878d418bc690c6c`（P9）、`agent-a06ae2f334eb18575`（host の確認のスクリプト）、`agent-a7716843ab9ebb7a2`（PR #71 の作者）。

（1つ前の記録。上が新しい）

**いまここ（2026-12-09 の 15:38。JST。`date` で確かめた）: PR #80（P7b）の2回目の直しが push された（1 コミット。先頭 `6b32db6`、tree `b87aa31`。署名あり。3 ファイル、+237/−84）。オーケストレーターが、`stop.go` の変わった行を全部読み、扱いのとおりと確かめた（Codex の3回目は出さない）。レビューの記録を PR のコメントに残した（issuecomment-7542721216）。6 コミット、どれも署名あり。PR の本文とコミットメッセージに個人の情報はなく、CI の workflow の変更もない。CI は実行中。次: CI を読む → ユーザーに merge を聞く → P9 のワーカーを起動（依頼文は `.git/orch-notes/briefs/M3-P9.md`）。**

（1つ前の記録。上が新しい）

**いまここ（2026-12-09 の 15:19。JST。`date` で確かめた）: PR #80（P7b）の Codex の2回目が戻った（revise first。`.git/orch-notes/M3-P7b-codex-1.md` の「Pass 2」の節）。F3、F5、T2 は閉じ、製品の道に、2つ目の POST、signal、書き込み、漏れは見つからない。残りを、直すもの（製品 G1〜G5、テスト U1〜U3）と、Known limits に足すもの（K5、K6）に分け、同じ作者（`a2963f1f870d748c2`）に頼んだ。直しの後は、オーケストレーターが差分を全部読んで確かめる（Codex の3回目は出さない）→ CI → ユーザーに merge を聞く → P9。**

- **直すもの（要点）:** G1 Y4 の期限を、送る直前まで引き継ぐ（socket の解決の間に期限を越えたら、送らない）。G2 Y4 の終わりの文は、最後に見た lock と health を出す。G3 `has no socket now` の言い方。G4 終わりの読みで、lock が変わり、別の pid の hub が答えた場合にも「分からない」を出す（`view.go` の分類は変えない）。G5 同じ記録を `leftovers` から出したら、「分からない」の行を省く。
- **直さないもの:** K5 HTTP は、始める時点の残りの時間で切る（絶対の期限に結ばない）。K6 ready にならなかった hub の道の、共通の helper の cleanup（P9 が直す）。

（1つ前の記録。上が新しい）

**いまここ（2026-12-09 の 15:15。JST。`date` で確かめた）: PR #80（P7b）の1回目の直しが push された（先頭 `6eaf0a5`、tree `9468374`。2 コミット、署名あり。4 ファイル、+720/−263。製品のコードは `internal/ops/stop.go` だけ）。オーケストレーターが、`stop.go` の変わった行を全部読み、扱いのとおりと確かめた。Codex の2回目を出した（`a0ed1810268a73171`）。CI は実行中。次: 2回目の指摘を裁定 → CI → ユーザーに merge を聞く → P9 のワーカーを起動。**

- P9 の依頼文に足した: `internal/cli/hub_records_test.go` の `startUnreaped`／`startReadyUnreaped` の cleanup が、回収を始めた後でも kill を送りうる窓を、P9 が締める。

（1つ前の記録。上が新しい）

**いまここ（2026-12-09 の 14:49。JST。`date` で確かめた）: PR #80（P7b）の Codex の1回目が戻った（revise first。must-fix 5、should-fix 3、nit 1。`.git/orch-notes/M3-P7b-codex-1.md` に、項目ごとの場所と扱い。Codex の出力そのものは `M3-P7b-codex-1-raw.txt`（伏せていないパスを含む。写さない））。直すもの（製品 F1〜F5、テスト T1〜T3）と、直さずに Known limits に書くもの（K1〜K4）に分け、同じ作者（`a2963f1f870d748c2`）に頼んだ。直しの後、Codex の2回目を出す（期限の作りが変わるため）。次の P9 の依頼文は書いてある（`.git/orch-notes/briefs/M3-P9.md`）。**

- **扱いの要点:** F1（いちばん大事）: 期限の後に届いた health の `ok` から、初めて POST を送れる。POST の後と 503 の枝は、成功の判定が期限の確かめより先にある → 各段階の入口で期限を1回だけ作り、pause と HTTP を残りの時間で切り、期限の後の観測から、送信にも成功にも進まない。F2: 終わりの読みの「残りか分からない」を出す。F3: 記録のない dir に「記録なし」。F4: 文の主語を `hub.lock was held` に。F5: `X-Relay-Error` を `Header.Values` で見る。T1: 本物の hub のテストを、signal の後に回収する形に。**直さない:** 202 の答えの、大文字小文字の違う／重なった `pid`（形を偽る hub への備えは足さない。D33。PR #79 と同じ扱い）。
- **Codex が確かめたこと:** 1回の `stop` が、同じ state dir に送る POST は最大1回。正規の 202 では、止まったという報告も、signal 0 の相手も、202 の pid。state への書き込み、プロセスの起動、Docker の呼び出しはない。出力に、HTTP の本文、health の name、state の error の文言は出ない。
- **Codex の転送役の注意:** 今回、転送役が時間の上限で先に戻り、Codex は裏で動き続けた（結果は、転送役の裏のコマンドの出力のファイルに出た）。転送役の2回目の hand-back は拒まれるので、終わりの知らせの後、そのファイルを自分で読む。
- **P9 の依頼文で決めたこと（オーケストレーターの決め）:** kill -9 のテストは、テストが `meta.json` から読んだ pid に signal を送る形（メモ §11.1 の書き方）を取らず、テストの hub の役に「合図のファイルができたら、自分に SIGKILL を送る」口を足す（`main_test.go` には最小の行だけ。製品は変えない）。P8 でメモ §11.1 に1文。

（1つ前の記録。上が新しい）

**いまここ（2026-12-09 の 14:40。JST。`date` で確かめた）: P7b（`m3-ops-stop`。`stop` コマンドの本体）の実装が終わり、draft PR #80 になった（head `bfe52b5`、tree `2f37c45`、親は `bd9765e`。3 コミット、どれも署名あり。6 ファイル、+1,959/−23。製品のコードは `internal/ops/stop.go` だけ。作者 `a2963f1f870d748c2`、worktree `.claude/worktrees/agent-a2963f1f870d748c2`。作者の文脈は、途中で圧縮が起き、いまは 11 万ほど）。Codex の1回目を出した（`a5977841aa24bf7fa`。問い A〜I）。CI は実行中。**

- **P7b の作者が決めた点（Codex の答えを見て確定）:** (1) 割り当てられない dir は、知らせの行だけ（終了コードを変えない）。(2) 対象が 0 のときは、1行と終了コード 0。(3) Y4 の待ちの間に hub が終わったら、終わりの読みも行う。(4) POST の結果が分からないときは、lock だけを見て、「stopped」と言わず、常に 2。(5) Y4 の待ちの間に、使えない health か不正な lock を見たら、すぐ 2。(6) 404 と 409 は、`X-Relay-Error` の code も合うときだけ。202 にそのヘッダがあれば、結果は分からない。(7) Y4 の余裕 5 秒は、cli の値の写し。(8) `--all` の表示の名前は `meta.json` から。
- **限り（作者）:** 重ねた stop と入れ替わりのテストは、偽の hub（テストの中の HTTP の server）だけ。本物の hub では確かめていない（`internal/cli/main_test.go` に口が要るため）。P7a の仮のテスト（`TestStopNotImplemented`）を消し、`TestOpsCommands` の stop の期待を替えた。
- P9 への申し送り: 行の形は `mcp-repo-relay: stop: key <key> (server <name>): ` で始まる。終了コードは、対象ごとに 0 か 2 の最大。テストの部品は `stopClock`、`pidTable`、`fakeStopHub`、`stopSetup`、`stopEnv`。

（1つ前の記録。上が新しい）

**いまここ（2026-12-09 の 13:51。JST。`date` で確かめた）: PR #79（P7a）は、ユーザーの確認（「merge する」。`ps` の `SERVER` 欄の変更と、`stop` が P7b まで仮の答えであることを伝えたうえで）を得て、main に入った（`bd9765e`。main の中身は、合わせて確かめた tree `c79bc17` と、`progress.md` を除いて同じ。リモートのブランチと、合わせ用の worktree は消した）。**P7b（`m3-ops-stop`。`stop` コマンドの本体）のワーカーを起動した（`a2963f1f870d748c2`。依頼文は `.git/orch-notes/briefs/M3-P7b.md`）。** main の CI（`bd9765e`。run 48231540031）は成功（2026-12-09 の 13:56 に読んだ）。**

- **M3 の残り:** P7b（実装中）→ P9（完了条件のテスト。T-idle と T-kill9）→ P8（README、手順書、メモの確定）。
- **片づけ:** 最初の波の作者4人の worktree と手元のブランチを消した（変更がなく、head が main に入っていることを確かめた。続きの直しの見込みがなくなったため）。残る worktree: `agent-a08b97540150d6624`（P5a の作者）、`agent-a0333448fc3635db6`（P10 の直し）、`agent-a2cc529dabc23054f`（P7a の直し）、`agent-a2963f1f870d748c2`（P7b）、`agent-a06ae2f334eb18575`（host の確認のスクリプト）、`agent-a7716843ab9ebb7a2`（PR #71 の作者）。
- **P8 への申し送り（たまっているもの。PR の本文の Notes にもある）:** メモ §3.1 に `CheckFallbackSocket`、canonical の往復の決まり、`List` の symlink、`ProbeLock` の分類。§3.2 に `hub` の公開の名前4つ（`StopPath`、`CodeKeyMismatch`、`StopStatus`、`StopAnswer`）。§3.3 に `DockerPS`。§3.4 に「足すものがなければ、ない PATH はないまま」。§4.4 の `claimIdle` の形。§5.2 に、`hub.lock` の型と持ち主、parse できない定義、`Started` は UTC。§5.3 に `dropped` の飽和。§7.1 に health の確かめの範囲と「使えない答え」と「答えがない」。§7.2 の `SERVER` は記録から。§7.4 に 1 MiB を超える行。README に `--state-dir`、`completeDirs`、残った upstream の節、運用コマンドの使い方。
- **M3 の後の候補（たまっているもの）:** state の error の鎖に、記録から読んだパスが残る性質。共有の Docker の実行が、leader の回収の後に group に signal を送りうる隙間。知らないパスと `/mcp` の debug のログが、送り手のメソッドとパスをそのまま写す。op のモックに、子の終わりを見る口。host の確認のスクリプトの改善。`docs/design/m1-hub.md` の 413 の注。`CLAUDE.md` の署名の文（ユーザーに、承認の出方を聞いている）。

（1つ前の記録。上が新しい）

**いまここ（2026-12-09 の 10:03。JST。`date` で確かめた）: PR #79（P7a）は、差し戻しの直し（`89982d2`、tree `138fc15`。テストの後片づけの kill を、stop のファイルに替えた）まで済み、オーケストレーターが差分を読んで確かめた。**合わせた確かめ（main + `89982d2`。commit なしの merge）は、`check` と macOS の `--race`（15 パッケージ）が通った。PR の CI も成功。** レビューの記録を PR のコメントに残した（issuecomment-7536595862）。**ユーザーに merge を聞いている。** merge の後: main の tree が、合わせて確かめた tree（`c79bc17`）と、`progress.md` を除いて同じことを確かめる → 合わせ用の worktree（`orch-m3-p7a-integration`）を消す → P7b のワーカーを起動（依頼文は `.git/orch-notes/briefs/M3-P7b.md`。書いてある）。**

（1つ前の記録。上が新しい）

**いまここ（2026-12-09 の 09:54。JST。`date` で確かめた）: PR #79（P7a）の2回目の直しが push された（3 コミット。先頭 `e4a46da`、tree `203321f`。16 ファイル、+483/−64。署名あり）。オーケストレーターが、製品のコードの差分を全部読み、扱いのとおりと確かめた。**差し戻しが1件（テストだけ）:** `internal/upstream/dockerps_test.go` の後片づけが、回収済みの leader の group に、ファイルから読んだ id で kill を送る。子の側の stop のファイルで終わらせる形に直すよう、同じワーカー（`a2cc529dabc23054f`）に頼んだ。次: その直しの差分を読む → 合わせた確かめをもう一度 → CI → レビューの記録を PR のコメントに → ユーザーに merge を聞く（`ps` の `SERVER` 欄の変更を伝える）。**

（1つ前の記録。上が新しい）

**いまここ（2026-12-09 の 09:24。JST。`date` で確かめた）: PR #79（P7a）の Codex の2回目が戻った（revise first。`.git/orch-notes/M3-P7a-codex-1.md` の「Pass 2」の節に、項目ごとの場所と扱い）。1回目の 21 件のうち、多くは閉じた。残りを、直すもの（製品のコード F1〜F5、テスト T1〜T7）と、直さずに Known limits に書くもの（K1〜K6）に分け、同じワーカー（`a2cc529dabc23054f`。文脈は 36 万ほどで、圧縮が起きる見込み）に直しを頼んだ。直しの後は、オーケストレーターが差分を全部読んで確かめ（Codex の3回目は出さない）、合わせた確かめをもう一度流し、ユーザーに merge を聞く。**

- **直すもの（要点）:** 明示の空の名前（`stop ""`、`doctor ""`）が対象を広げる後戻り。`docker ps` の欠けた一覧を正しい一覧として使いうる（`DockerPS` だけが、stdout が欠けたときに固定の失敗を返す）。fallback の確かめの順と、error のある対象。log が選ばれないときの「記録なし」の知らせ。`LAST REQUEST` の zero の時刻。テストの締め直し。
- **直さないもの（オーケストレーターの決め。土台: 同じ UID の、形を偽る hub への備えと、共有の Docker の実行の作り替えは、この PR でしない）:** K1 Docker の時間切れの後始末が、leader の回収の後に、その group に signal を送りうる（M1 からの共有の実行の性質。`doctor` の `docker ps` が新しく通る。**M3 の後の候補**）。K2 `logs -f` の取り消しの後、止まっている書き込みそのものは取り消されない（プロセスが終わる前提）。K3 fallback の親の確かめは実 UID の `access(2)`。K4 health の欄の名前の大文字小文字と、時刻の構文の緩さ。K5 `ps` と `doctor` は、閉じた pipe で SIGPIPE で終わる。K6 `CheckFallbackSocket` は `socket-path` を書けるかは見ない。
- **M3 の後の候補に足す:** 共有の Docker の実行（`dockerCLI.run`、`processGroup.signal`）が、leader を回収した後に group に signal を送りうる隙間。知らないパスと `/mcp` の debug のログが、送り手のメソッドとパスをそのまま写す。

（1つ前の記録。上が新しい）

**いまここ（2026-12-09 の 09:14。JST。`date` で確かめた）: PR #78（P10）は、CI 成功を読み、ユーザーの確認（「merge する」。2026-12-08 の 10 時すぎ）を得て、main に入った（`34a0120`。merge の実行は、セッションが止まっていたため、2026-12-09 の朝になった。merge の前に、head `702fe1c` と CI が変わっていないことを確かめ直した。main の中身は、PR の head と、`progress.md` を除いて同じ。リモートのブランチは消した）。main の CI（`34a0120`。run 48194248677）は成功（2026-12-09 の 09:20 に読んだ）。**

**PR #79（P7a）の1回目の直しが push された（先頭 `7589525`、tree `4e6a13a`。8 コミット、どれも署名あり。22 ファイル、+2,422/−365。CI 成功。ワーカー `a2cc529dabc23054f`、worktree `.claude/worktrees/agent-a2cc529dabc23054f`、文脈は 36 万ほど）。Codex の2回目を出した（`ae8cb2ffdbbb84784`）。あわせて、main `34a0120` に `m3-ops-read` を commit なしで merge した worktree（`orch-m3-p7a-integration`。tree `3d95fad`）で、`check` と macOS の `--race` を流し、**通った**（09:19。`check` は lint 0 件、macOS は 15 パッケージ。stub の `op` の記録はない。PR #79 に、この後で直しが入ったら、もう一度流す）。次: 2回目の指摘を裁定 → 直し → 合わせた確かめの結果 → ユーザーに merge を聞く（`ps` の `SERVER` 欄の変更を伝える）→ P7b。**

- PR #79 が足した公開の関数（オーケストレーターが差分を読んだ）: `state.(*Dir).CheckFallbackSocket(env, limit) (string, error)`、`upstream.DockerPS(ctx, dockerPath, env, keep, args...) ([]byte, error)`。P8 でメモ §3.1、§3.3 に宣言を足す。

（1つ前の記録。上が新しい）

**いまここ（2026-12-08 の 10:08。JST。`date` で確かめた）: PR #78（P10）の Codex の2回目が戻った（**merge as is**。1回目の6件は全部閉じた。新しい must-fix、should-fix はない。NIT が1つ（テストの役の関門が、放されないと1時間で開く）で、直さない）。レビューの記録を PR のコメントに残した（issuecomment-7501521317）。head は `702fe1c`。CI（run 47959337043）は、lint が成功、test が実行中。次: CI を読む → ユーザーに merge を聞く。PR #79（P7a）は、ワーカー `a2cc529dabc23054f` が直しを進めている。**

- PR #78 が先に入る見込み。**PR #79 の merge を聞く前に、#78 を含む main の上で、合わせた状態の `check` と macOS の `--race` を流す**（PR #78 が `internal/cli` のテストに足した名前: `setReadyGate`、`startReadyGated`、`TestHubStopLockOnly`、`hubReadyGateEnv`。1回目のコミットの分は `hub_stop_test.go`）。

（1つ前の記録。上が新しい）

**いまここ（2026-12-08 の 10:06。JST。`date` で確かめた）: PR #78（P10）の1回目の直しが push された（コミット `702fe1c`、tree `27609fc`。5 ファイル、+294/−51。署名あり。製品のコードは `internal/hub/server.go` だけで、オーケストレーターが差分を読んで、扱いのとおりと確かめた）。Codex の2回目を出した（`ac499ab5edba5b332`）。直しのワーカーは `a0333448fc3635db6`（worktree `.claude/worktrees/agent-a0333448fc3635db6`。文脈は 22 万ほど）。PR #79（P7a）は、ワーカー `a2cc529dabc23054f` が直しを進めている。**

（1つ前の記録。上が新しい）

**いまここ（2026-12-08 の 09:57。JST。`date` で確かめた）: PR #79（P7a）の Codex の1回目が戻った（revise first。must-fix 8、should-fix 10、nit 3。`.git/orch-notes/M3-P7a-codex-1.md` に、項目ごとの場所、直しの形、扱い。**このファイルが、指摘の一覧の正**）。全部を直すと決め、**新しいワーカー（`a2cc529dabc23054f`）に頼んだ**（作者 `a66bfdc1d89cc2513` の文脈が 32 万ほど。作者の worktree は、変更がなく head が push 済みであることを確かめて消した）。まとまりごとにコミットして push させる。直しの後、Codex の2回目。PR #78（P10）は、ワーカー `a0333448fc3635db6` が直しを進めている。**

- **P7a の扱いの要点（オーケストレーターの決め）:**
  - `ps` の `SERVER` は記録から（health の `name` は hub が決められる文字列なので、表示しない。記録がなければ `?`）。メモ §7.2 の文より、`CLAUDE.md` の出力の決まりを取る。**見える変更なので、merge を聞くときにユーザーに伝える。** P8 でメモ §7.2 を直す。
  - `doctor` の fallback の socket の確かめ（メモ §7.5 の 4）は、落とさずに入れる。**`internal/state` に、読むだけの公開の関数を1つ足す**（既存の確かめの部品を使い回す。relay の chooser は変えない。差分のテストで固定）。P8 でメモ §3.1 に宣言を足す。
  - `docker ps` の時間切れの後始末は、ops に2つ目の group の kill を書かず、**`internal/upstream` に、一覧のための狭い公開の関数を1つ足す**（メモ §7.5 の「docker の helper が、自分のコマンドの group を止める」のとおり）。P8 でメモ §3.3 に宣言を足す。
  - health の確かめは、§7.1 の一覧と「`activity` は、あるなら形が正しい」まで。`activity` のない M2 の hub の答えは通す。重なった欄を断る仕組みは足さない。「使えない答え」と「答えがない」を分ける（P7b の Y4 の待ちが頼る）。
  - `logs` の既定は、`msg` がちょうど1つの slog の行だけを通す。`logs -f` は、写している間も取り消しを見る。引数の検査（help の後で、必須の名前）は、4つの parser の全部で。
  - 作者の決めのうち、本当にない `<name>.toml` を「定義なし」とすること、Y7 を文面どおりにすること、は認めた。
- **2本目の merge の前に（忘れない）:** PR #78 と #79 は、どちらも `internal/cli` にテストのファイルを足し、CI は互いを含まない main で走っている。2本目の merge を聞く前に、合わせた状態で `check` と macOS の `--race` を流す（最初の波と同じ）。

（1つ前の記録。上が新しい）

**いまここ（2026-12-08 の 09:46。JST。`date` で確かめた）: P7a（`m3-ops-read`）の実装が終わり、draft PR #79 になった（head `7380f51`、tree `412580a`、親は `35f384c`。5 コミット、どれも署名あり。21 ファイル、+4,163/−4。作者 `a66bfdc1d89cc2513`、worktree `.claude/worktrees/agent-a66bfdc1d89cc2513`。作者の文脈は 32 万ほどで、途中で1回、圧縮が起きた）。Codex の1回目を出した（`a0a86d96ad7587c20`。問い A〜I）。PR #78（P10）は、新しいワーカー（`a0333448fc3635db6`）が直しを進めている。**

- **P7a の作者が決めた点（Codex の答えを見て確定）:** (1) `<name>.toml` がないことは「今の config がない」と扱い、記録で対象を選び続け、終了コードを 2 にしない（あるが読めない／解析できないときは 2）。(2) Y7 は文面どおり（いちばん新しい記録の dir に `hub.log` がなければ 2。古い dir へ移らない）。(3) health は、2回の lock の確かめのどちらかで、持たれていたときだけ聞く。(4) 1回目に持たれ、2回目に空いていたら `unknown` で、`ps` は 2。(5) **`doctor` は、fallback の socket の置き場所を確かめず、「確かめていない」の warn を出す**（メモ §7.5 の 4 は確かめを求める。`internal/state` に、何も作らずに確かめる公開の関数がないため。→ 関数を足すか、warn のままにするかを、Codex の答えを見て決める）。(6) 公開されていない値（health の上限、コンテナの label と名前の形、ログの msg の2つ）を ops に書き写した。(7) `docker ps` の実行は ops の中に自前（10 秒、64 KiB、時間切れは docker のプロセスだけを kill）。(8) `cli_test.go` の既存の2ケースを `ps` から `init` に替えた。`main_test.go` は変えていない。
- P7b への申し送り: `ops.Stop(ctx, Options, *Targets) int` の口に中身を入れる。使い回せるもの（`readView`、`lookHealth`、`getHealth`、`lookPIDFunc`、`leftItems` ほか）は PR #79 の本文。

（1つ前の記録。上が新しい）

**いまここ（2026-12-08 の 09:41。JST。`date` で確かめた）: PR #78（P10）の Codex の1回目が戻った（revise first。must-fix 2、should-fix 3、nit 1。`.git/orch-notes/M3-P10-codex-1.md` に、指摘と扱い）。全部を直すと決めた。**直しは、新しいワーカー（`a0333448fc3635db6`）に頼んだ**（作者 `aa58993b5b94a0da1` の文脈が 35 万ほどで、圧縮の境に近いため。作者の worktree は、変更がなく head が push 済みであることを確かめて消した。新しいワーカーは、手元のブランチ `m3-hub-stop`（`deb5e2f`）から始め、新しいコミットを足す）。直しの後、Codex の2回目を出す。P7a（`a66bfdc1d89cc2513`）は実装中。**

- **扱いの要点:** M1（`key` が2つある本文が受け付けられる。不正な UTF-8 が 409 になる）は、本文を順に読む形で直す。M2（stop の口の debug のログが、送り手のメソッド名をそのまま写す）は、stop のパスに限り、固定の語にする（知らないパスと `/mcp` の既存のログは変えない → M3 の後の候補）。cli の順番のテスト2本の 3 秒の窓は、テストの役の関門に替える（`main_test.go` には最小の行だけ。本体は新しいファイル。P7a との衝突を小さくするため）。`MaxStopBody` は unexported に（ほかの4つの公開の名前は認めた → P8 への申し送り）。**Codex の B と E: 202 を返した hub が動き続ける道はない。relay が渡す `--socket` との文字列の比べは、コードの上で成り立つ。**

（1つ前の記録。上が新しい）

**いまここ（2026-12-08 の 09:32。JST。`date` で確かめた）: P10（`m3-hub-stop`）の実装が終わり、draft PR #78 になった（head `deb5e2f`、tree `0198024`、親は `35f384c`。署名あり。5 ファイル、+1,037/−35。作者 `aa58993b5b94a0da1`、worktree `.claude/worktrees/agent-aa58993b5b94a0da1`。作者の文脈は 35 万ほど）。Codex の1回目を出した（`a155403bbacd71adf`。問い A〜J）。P7a（`a66bfdc1d89cc2513`）は実装中。**

- **P10 の作者が決めた点（Codex の答えを見て確定）:** `hub` に公開の名前を5つ足した（`StopPath`、`MaxStopBody`、`CodeKeyMismatch`、`StopStatus`、`StopAnswer`。P7b が使う。メモ §3.2 にはない追加 → P8 への申し送り）。key のない hub は 404。本文は `key` の1欄だけ（厳密）。`BoundSocketPath` が error か `!ok` なら、黙って 404。受け付けのログの行は足していない。upstream の終了は、既存の `s.upstreamExited()` で見る（新しい口はない）。cli のテスト2本（`TestHubStopThenSignal`、`TestHubSignalThenStop`）は、3 秒の窓に頼る（Codex に聞いている）。relay が起動した hub に stop を送って 202 を見るテストはない（P9 が最初）。
- 作者は `signing-warmup` を1回流した（依頼文にない。害はない）。

（1つ前の記録。上が新しい）

**いまここ（2026-12-08 の 09:00。JST。`date` で確かめた）: PR #77（P5a）は、CI 成功（run 47948262830）を読み、ユーザーの確認（「merge する」）を得て、main に入った（`35f384c`。main の中身は、PR の head `9f6846d` と、`progress.md` を除いて同じ。リモートのブランチは消した。作者 `a08b97540150d6624` の worktree は、続きに備えて残す）。次の2本を、並行で起動した（触るファイルが重ならない）: **P10（`m3-hub-stop`。ワーカー `aa58993b5b94a0da1`。依頼文 `.git/orch-notes/briefs/M3-P10.md`）** と **P7a（`m3-ops-read`。ワーカー `a66bfdc1d89cc2513`。依頼文 `M3-P7a.md`）**。merge の後の main の CI（`35f384c`。run 47949369162）は成功（09:03 に読んだ）。**

- **署名:** ユーザーが、鍵の切り替え（1Password の ED25519 → `git-secure-enclave-sign` の ECDSA）は意図したもの、と答えた（2026-12-08。AskUserQuestion）。`CLAUDE.md` の「コミットは 1Password 経由の SSH 署名」の文と、承認の出方（プロセスごとか、コミットごとか）は、ユーザーに聞いてから、直す文面を提案する（`CLAUDE.md` の変更は、ユーザーの承認が要る）。ワーカーへの決まり（署名が失敗したら、やり直さず、外さず、staged のまま報告）は、そのまま。
- **P7a の `stop` の扱い（オーケストレーターの決め）:** P7a は、`stop` の引数の読みと対象の選び方までを作り、本体は `internal/ops` の `Stop` の口だけを置く（固定の1行と終了コード 2）。P7b が中身を入れる。
- **次の順:** P10 と P7a のそれぞれに、Codex のレビュー → 直し → 確かめ → CI → merge を聞く。その後、P7b（P7a と P10 の後）、P9、P8。

（1つ前の記録。上が新しい）

**いまここ（2026-12-08 の 08:51。JST。`date` で確かめた）: PR #77（P5a）の2回目の残り4件の直しが push された（コミット `9f6846d`、tree `dc26130`。テストの3ファイル、+116/−21。製品のコードは変わっていない）。オーケストレーターが差分を全部読み、4件とも扱いのとおりと確かめた（Codex の3回目は出さない）。レビューの記録を PR のコメントに残した（issuecomment-7499963540）。PR の本文とコミットメッセージに、個人の情報はない。CI の workflow の変更はない。CI（run 47948262830）は実行中。次: CI を読む → ユーザーに merge を聞く → merge の後、P10 のワーカーを起動（依頼文は `.git/orch-notes/briefs/M3-P10.md`。P5a の最終の申し送りに合わせて見直す）。**

- **署名の鍵が変わった（ユーザーに報告する）:** `9f6846d` は ECDSA の鍵で署名されている（それまでは ED25519）。git の設定で、署名のプログラムが `git-secure-enclave-sign` になっている（ユーザーが、作業の間にホストの設定を変えた、と読める。ワーカーもオーケストレーターも設定を変えていない）。手元の検証は Good、GitHub の検証も valid。`CLAUDE.md` の「コミットは 1Password 経由の SSH 署名」と、`signing-warmup` の扱いは、ユーザーに聞く。

（1つ前の記録。上が新しい）

**いまここ（2026-12-08 の 08:37。JST。`date` で確かめた）: PR #77（P5a）の Codex の2回目が戻った（`.git/orch-notes/M3-P5a-codex-1.md` の「Pass 2」）。M1、S1、S2、S3、NIT、F は閉じた。製品の2つの変更は扱いのとおり。残りは4件で、どれもテストだけ（時計の関門は ready の行を待ってから tick を送る、`TestHubHeldPending` の失敗の道の後片づけ、`startUnreaped` の race の報告の検査、結びつけの持ち主の半分のテスト）。4件とも直すと決め、同じ作者（`a08b97540150d6624`）に頼んだ（新しいコミット）。直しの後は、オーケストレーターが差分を読んで確かめる（Codex の3回目は出さない）→ CI → ユーザーに merge を聞く。**

（1つ前の記録。上が新しい）

**いまここ（2026-12-08 の 08:34。JST。`date` で確かめた）: PR #77（P5a）の1回目の直しが push された（新しいコミット `dd0efc4`、tree `8dc4169`。署名あり。6 ファイル、+515/−80。製品のコードは `internal/hub/run.go` の取り消しを取る時点と、`internal/cli/hub.go` の `hub.lock` の型と持ち主の確かめだけで、オーケストレーターが差分を読んで、扱いのとおりと確かめた）。Codex の2回目（閉じたかの確かめ）を出した（`a4ab1800191113e19`）。次: 残りの指摘を裁定 → 直し（狭ければ、オーケストレーターが差分を読んで確かめる）→ CI → ユーザーに merge を聞く。P10 の依頼文は下書き済み（`.git/orch-notes/briefs/M3-P10.md`。P5a が main に入ってから出す）。**

- 作者が残した点（2回目の答えを見て決める）: 終わる tick を lock で見ていない（役のテスト。P9 は両方で見る）。S2 の持ち主の半分にテストがない（持ち主を変えるのに root が要る）。Y10 の WARN の文は本番の定数と比べる（メモに文がない）。`startUnreaped` に、子の stderr の race の報告を調べる後片づけがない（数行で足せる）。テストの役の口が3つになった（`CLI_TEST_HUB_HOLD_DIR`）。

（1つ前の記録。上が新しい）

**いまここ（2026-12-08 の 08:07。JST。`date` で確かめた）: PR #77（P5a）の Codex の1回目が戻った（revise first。must-fix 3、should-fix 3、nit 1。`.git/orch-notes/M3-P5a-codex-1.md` に、指摘と扱い）。全部を直すと決め、同じ作者（`a08b97540150d6624`）に直しを頼んだ（新しいコミットを足す）。直しの後、Codex の2回目を出す。**

- **扱いの要点:** M1（起動の失敗の 2 が、none を書く間の取り消しで 0 になる）は、`output.Close()` の直後に取り消しを取っておく形で直す。M2（時計の関門の `.taken` が、時計の読みを保証しない）と M3（pending のままの exec を、本物の道で確かめる。テストの役の stderr の writer で、ログの行 `upstream process started` の所で止める。製品は変えない）は、テストの側で直す。S2 は、オーケストレーターの決めで、結びつけに「`hub.lock` が通常のファイルで、自分の持ち物」を足す（`ProbeLock` の分類と同じ範囲。fail closed。P8 でメモ §5.2 に1文）。作者の判断点 2〜6 は認めた。**Codex の D: state の error の文言や記録のパスが、ログや error の文言に出る道は見つからない。**

（08:01 の記録。上が新しい）

**いまここ（2026-12-08 の 08:01。JST。`date` で確かめた）: P5a（`m3-hub-records`）の実装が終わり、draft PR #77 になった（head `4b99093`、tree `2119aca`、親は `444e8b2`。署名あり。11 ファイル、+1,724/−17。作者 `a08b97540150d6624`、worktree `.claude/worktrees/agent-a08b97540150d6624`）。Codex の1回目を出した（`a9dc2cc0262929b48`。問い A〜J。state の error の鎖がログに出ないかを、名指しで聞いている）。次: 指摘を裁定 → 同じ作者に直し → 2回目か、差分の確かめ → CI → ユーザーに merge を聞く。P10 の依頼文は、P5a の tree が固まってから。**

- **P5a の作者が決めて、オーケストレーターが受け入れる方向のもの（Codex の答えを見て確定）:** (1) §11.3 の「pending のままの exec」は、製品のコードに関門の口を足さず、hub のテスト（`OnUpstream` が起動の前に pending を見る）と、cli のテスト（pending の `meta.json` を置き、次の hub の `leftovers` と WARN を確かめる）に分けた。(2) config を parse できないときは、結びつけだけ確かめ、記録を読み書きしない（`hub.Run` が従来どおり 1）。(3) `hub.lock` がない／`Lstat` できないときは 1。(4) `WriteMeta` の後の `leftovers` の読み直しの失敗は 1。(5) Y10 の WARN は、脇に置いた記録ごとに1行（欄 `record` は固定のファイル名）。(6) `internal/relay/start_test.go` の期待の引数に1組を足した（§12.1 の一覧の外。`spawn` の変更から直接出る）。
- **P5a の申し送り:** P10 は、`runHub` の `if stateDirSet` の中、`bindStateDir` が通った後に `RequestStop` をつなぐ。socket と `BoundSocketPath` の比べは、まだない。`stopOnSignals` は、まだ自分の `stopping` を持つ。テストの役の口は `CLI_TEST_HUB_EXIT_DIR`（`<pid>.exit`）と `CLI_TEST_HUB_CLOCK_DIR`（`tick-N` と `tick-N.taken`）。

（07:21 から 07:30 の記録。上が新しい）

**いまここ（2026-12-08 の 07:21。JST。`date` で確かめた）: M3 の最初の波の4本（P1〜P4）は、ユーザーの確認（「4本とも merge する」）を得て、main に入った（#73 `e0c0fac`、#76 `cc45b69`、#75 `f24224b`、#74 `444e8b2`。main の先頭は `444e8b2`）。main の中身は、4本を合わせて確かめた tree（`94093db`。`check` と macOS の `--race` が通ったもの）と、`progress.md` と `CLAUDE.md` を除いて同じ（`git diff` が空）。リモートのブランチ4本と、合わせ用の worktree は消した。作者4人の worktree は、続きの直しに備えて残す。次の波の P5a（`m3-hub-records`）のワーカーを起動した（`a08b97540150d6624`。依頼文は `.git/orch-notes/briefs/M3-P5a.md`）。P10 は、P5a の tree が固まってから（Codex の1回目の後）依頼文を書いて出す。merge の後の main の CI: `444e8b2` の run 47933047965 は、直後の `progress.md` の push で取り消された（新しい push が前の実行を取り消す）。同じコードを含む `e1c6745` の run 47933194087 は成功（07:30 に読んだ）。**

（07:11 から 07:19 の記録。上が新しい）

**いまここ（2026-12-08 の 07:11。JST。`date` で確かめた）: 署名が戻った（`signing-warmup` が ok。07:11）。PR #72（`CLAUDE.md` に `ops`）は、ユーザーの確認（「merge する」）を得て merge した（`03f6a51`。ブランチと worktree は消した）。実装の最初の波（P1〜P4）は、4本とも、実装、Codex のレビュー、直し、オーケストレーターの確かめが済んでいる。4本とも、署名つきでコミットし、draft PR にした（07:16。下の表）。次: 4本の CI を読む → ユーザーに merge を聞く → merge の後、main の tree が、合わせて確かめた tree と同じことを確かめる → 次の波（P5a の依頼文。P10 は、P5a の tree が固まってから）。**

| PR | 番号 | ブランチ | コミット（署名あり） | tree（確かめた tree と同じ） | レビューの記録（PR のコメント） |
|---|---|---|---|---|---|
| P1 | #73 | `m3-path` | `93dd746` | `fa8a14c` | issuecomment-7497785486 |
| P2 | #76 | `m3-state` | `13714dc` | `6655414` | issuecomment-7497786035 |
| P3 | #75 | `m3-hub-idle` | `939bf77` | `a244494` | issuecomment-7497786515 |
| P4 | #74 | `m3-upstream-spawn` | `41da477` | `8a01821` | issuecomment-7497786937 |

- 4本とも、親は `134656a`。main は、その後 `CLAUDE.md`（PR #72）と `progress.md` だけ進んでいる（rebase しない）。PR の本文、コミットメッセージ、ファイルの一覧を、オーケストレーターが確かめた（個人の情報なし。CI の workflow、`CLAUDE.md`、README、メモの変更なし）。合わせた確かめ（02:23）の stub の `op` の記録（`calls.log`）は、ファイルがない（呼ばれていない）。
- PR #72 の merge の後の main の CI（`03f6a51`。run 47931295327）は成功。
- **4本の PR の CI は、どれも成功（07:19 に読んだ。test と lint。#73 は run 47931554384、#74 は 47931567155、#75 は 47931569298、#76 は 47931665343）。4本とも draft、MERGEABLE、CLEAN。ユーザーに merge を聞いている。** merge の手順: head を確かめ直す → `gh pr ready` → `gh pr merge --merge --match-head-commit <head>` → pull → 合わせて確かめた tree との比べ（`progress.md` と `CLAUDE.md` を除いて、差がないこと）→ ブランチを消す → main の CI。
- 次の波の P5a の依頼文は書いた（`.git/orch-notes/briefs/M3-P5a.md`）。ワーカーの起動は、4本が main に入り、手元の main を pull した後。state の error の鎖を hub のログと error の文言に出さないことを、依頼文に入れた（P10 の依頼文と、Codex への問いにも入れる）。`internal/relay/types.go` の古いコメントと、`relay_respawn_test.go` の `respawnsName` の片づけは、P5a に許した。

（02:19 の記録。上が新しい）いまここ（2026-12-08 の 02:19。JST。`date` で確かめた）: M3 の設計メモは main に入った（PR #70。`134656a`）。実装の最初の波（P1〜P4）は、4本とも、実装、Codex のレビュー、直し、オーケストレーターの確かめが済み、staged のまま、署名を待っている（01 時ごろから、署名が出ない）。`CLAUDE.md` に `ops` を足す PR #72 は、CI 成功で、merge の確認を待っている。動いているワーカーはいない。

- **署名:** 2026-12-08 の 00:16 に、ユーザーが承認した。ワーカーのコミットは、ユーザーが席を外すと失敗しうる（その場合は、staged のまま報告して止まる、と依頼文に書いた）。
- **判断点の第2群（2026-12-08。AskUserQuestion。6件とも推奨のとおり）:** Y2 = (a) 本文の読みの期限を付けない。Y3 = (c) idle を壁時計と monotonic の両方で数える。Y4 = (a) 起動の途中の hub への `stop` は、ready まで待って止める（既定で 131/140 秒まで）。Y5 = (c) watchdog を作らない。Y8 = (b) `logs` は既定で hub の行だけ、`--raw` で全部。Y9 = (a) 利用者が `leftovers` を手で消す。選択肢と理由は、メモの §13.1。
- **PR #70（M3 の設計メモ）: merge 済み**（`134656a`。2026-12-08。ユーザーの確認あり。`--match-head-commit 9e6ce40`）。3 コミット: `56d3ccc`（書き直しと、レビュー3〜5回目の直し）、`8709b32`（6件の答え）、`9e6ce40`（言い回し2行）。後の2つは Codex に出さず、オーケストレーターが差分を1文字単位で読んで確かめた（PR のコメント issuecomment-7486801275 に、レビューの記録）。main の CI は、`134656a`（run 47857482392）で成功（2026-12-08 の 00:48）。
- **PR #69 と PR #71: merge 済み**（`5f184ec`、`422f3ad`。2026-12-08。ユーザーの確認あり）。main の CI（`422f3ad`。run 47852955282）は成功。
- **PR #72（`m3-claude-md-ops`。head `7149848`。`CLAUDE.md` のレイアウトの行に `ops` を足す1語）:** 文面は、ユーザーが承認した（2026-12-08。AskUserQuestion）。オーケストレーターが作った。**merge 済み（`03f6a51`。07:11。ユーザーの確認あり。CI の workflow の変更はない）。** ブランチと worktree は消した。
- **実装の最初の波（00:45 ごろに起動。どれも Opus／高、`relay-worker`、worktree）:**

| PR | ブランチ | 担当 | 依頼文（`.git/orch-notes/briefs/`） |
|---|---|---|---|
| P1 PATH の補完 | `m3-path` | `a9931a4ee3f8aea4b` | `M3-impl-common.md` と `M3-P1.md` |
| P2 state の記録の口 | `m3-state` | `a0677ea99eb328aed` | `M3-impl-common.md` と `M3-P2.md` |
| P3 hub の idle | `m3-hub-idle` | `ab4b2d283732d3160` | `M3-impl-common.md` と `M3-P3.md` |
| P4 upstream の口と代役 | `m3-upstream-spawn` | `a6515a5103a3abcbd` | `M3-impl-common.md` と `M3-P4.md` |

  - **署名が出ない（01 時ごろから。P1 と P2 の作者のコミットが `1Password: failed to fill whole buffer` で失敗。やり直していない）。** どの PR も staged のまま、レビューと直しを進めている。下書きは、scratchpad の `M3-P1/`、`M3-P2/`（`commit-msg.txt`、`pr-body.md`）。**署名が戻ったら:** `signing-warmup` → この `progress.md` を commit、push → それぞれの作者に合図（`git commit -F` → 署名の確認 → push → `gh pr create --draft`）→ CI → merge を聞く。
  - **P1（01:14）:** 実装、Codex の1回目（`.git/orch-notes/M3-P1-codex-1.md`。指摘6件）、直しが済み、オーケストレーターが直しの差分を読んで確かめた。staged の tree は `fa8a14c57ece0dc883e7b34d658b1cfb307c0611`。オーケストレーターの決め: PATH がなく、足すものもないとき、`PATH=` を作らない（doc comment に明示。P8 でメモ §3.4 に1文）。残りは、署名だけ。
  - **P2（01:27）:** 実装、Codex の1回目（must-fix 3、should-fix 7、nit 3）と直し、2回目（10 件が閉じ、残り3件）と直しが済み、オーケストレーターが最後の差分を読んで確かめた（`.git/orch-notes/M3-P2-codex-1.md`）。staged の tree は `6655414c7d2d0196ed5e8e41cd4cf0e48a875e56`。オーケストレーターの決め: 記録は「decode した値を encode し直したバイト列と完全に同じときだけ使う」（P8 でメモ §3.1、§5.2 に1文）。同じ UID の敵対的な差し替えを防ぐ仕組みは足さない。state の error の鎖にパスが残る性質（M2 から）は、この PR では直さない（Known limits、P7a への申し送り、M3 の後の候補）。残りは、署名だけ。
  - **P3（01:53）:** 実装、Codex の1回目（must-fix 4、should-fix 4、nit 1）と直し、2回目（must-fix なし。テストだけの3件）と直しが済み、オーケストレーターが最後の差分を読んで確かめた（`.git/orch-notes/M3-P3-codex-1.md`）。staged の tree は `a2444943c5cd9c9b207f1385e0b49d5fb40f72de`。オーケストレーターの決め: `claimIdle` は鍵の中で時計を読む（P8 でメモ §4.4 に1文）。理由は、select の直後に取った状態から、純関数 `decideEnd` で決める。idle 以外が勝ったときは、claim だけが立てた `draining` を戻す（`unclaimIdle`。Known limits にする案は、Codex の反対で取り下げた）。`claimIdle` に「upstream が終わった」の条件は足さない。P10 への注意: stop の口が `draining` を立てるなら、`claimed` を下ろす。残りは、署名だけ。
  - **P4（02:19）:** 実装、Codex の1回目（must-fix 2、should-fix 7、nit 2）と直し、2回目（must-fix 2（テストの signal）、ほか6件）と直しが済み、オーケストレーターが最後の差分を読んで確かめた（`.git/orch-notes/M3-P4-codex-1.md`）。staged の tree は `8a018214d59791604b18ae42364f69665177a981`。コミットは1つ（下書きは `commit-msg.txt`。`commit-a.txt`、`commit-b.txt` は使わない）。オーケストレーターの決め: `StageRecord` の文言は固定（フックの error の本文を出さない）。テストは、回収した後の pid や group に signal を送らない。偽物の、状態のファイルの pid への signal の隙間（T20。main から）は直さず、Known limits。残りは、署名だけ。
  - 下書きの写し（消えない場所）: `.git/orch-notes/drafts/M3-P1/` 〜 `M3-P4/`。
  - **Codex の道具の注意:** 依頼文に `-` で始まる語（`-C` など）とバッククォートを書かない（補助スクリプトが、語をオプションとして読む。`M3-P1-codex-1.md` の末尾）。
  - **4本を合わせた確かめ（02:23。オーケストレーター）:** コミットなしの確認用 worktree（`.claude/worktrees/orch-m3-wave1-integration`。main の `134656a` を detach で開き、4つの worktree の `git diff --cached` を `git apply --index` で重ねた。49 ファイル、+7,144/−204。触るファイルは重ならない）で、`scripts/dev.sh check` と `scripts/test-darwin.sh --race`（全部）が通った。stub の `op` の記録は空。**4本を main に入れた後の食い違いは、いまの所、見つかっていない。** この worktree は、4本の merge の後に消す（コミットはない）。
  - **報告が届いたら（PR ごと）:** 報告を読む → Codex のレビュー（`codex:codex-rescue`。読むだけ）→ 直しは同じ作者 → オーケストレーターが確かめる → ユーザーに merge を聞く。P1〜P4 は、触るファイルが重ならない（メモ §12.2）。
  - **次の波:** P5a（P1〜P4 の全部の後）、P10（P5a の後。書き始めは並べてよい）→ P7a、P7b → P9 → P8。
- **片づけ（00:46）:** 役目を終えた worktree 4つ（PR #69、M3 のメモの作者3人）と、その手元のブランチを消した（どれも、変更がなく、head が main に入っていることを確かめた）。残る worktree: `agent-a06ae2f334eb18575`（host の確認のスクリプト）、`agent-a7716843ab9ebb7a2`（PR #71 の作者。op のモックの口の続きを頼むなら再開する）、`orch-claude-md-ops`（PR #72）、最初の波の4つ。

**ここから下は、2026-12-07 の経過の記録（上の状態が新しい）。**

**（前の状態）（2026-12-07 の 19:37。JST。`date` で確かめた）: M2 は完了。M3 は、設計メモの3回目の直しの第1段（骨子）を、新しいワーカーが作っている。merge の確認を待つ PR が2つ（#69、#71）。**

- **PR #69（メモに Q6 の印）:** CI 成功、merge できる。**merge を聞いた（19:35。答えを待つ）。**
- **PR #71（テスト4本を関門に）:** 2回目のレビューの直しを push した（head `ee6d97e`、tree `76d51e2` = オーケストレーターが確かめた tree。署名あり）。レビューの記録を PR のコメントに残した。**CI 成功（19:36）。merge を聞く。** 担当 `a7716843ab9ebb7a2` の worktree は、merge まで残す。
- **PR #70（M3 の設計メモ）:** 1回目と2回目の直しを、1つのコミットで push した（head `b0624a0`、tree `e71e33b`。CI 成功）。本文の先頭に「直しの途中。merge しない」と、ユーザーの4件の決定を書いた。**前の作者 `a9be88d8894457ec3` の worktree は、detached にして残した**（ブランチを空けるため。「どこで確かめたか」を聞けるように、消さない）。
- **M3 メモの3回目（担当 `a74668f5f4326ae31`。Opus／高。依頼文は `.git/orch-notes/briefs/M3-memo-r3.md`）: 2段に分けた。** 第1段は、メモを変えずに、1ページの骨子（決まったこと、残す仕組みと対になる要求、まだ開いている判断点（選択肢を欠けなく、推奨つき）、Codex の指摘の仕分け、目次の案）を、scratchpad の `M3-memo-r3/outline.md` に書いて返す。**骨子から、第2群の問いを作って、ユーザーに聞く。答えを添えて、第2段（全面の書き直し。いまより短くなるはず）を同じ担当に頼み、その後、Codex の3回目。** ユーザーが不在なら、推奨を「未決」と印して進める。
- **オーケストレーターが決めたこと（依頼文に書いた。アドバイザーと相談）:** (O-1) 土台の決まりの範囲は、M3 が新しく足す動作（前のプロセスが残したもの、別のプロセスである hub への動作）。動いている hub が、自分の upstream を止める M1 の手順（D37、D50 の受け入れた重なり）は、範囲の外で、変えない。(O-2) 「知らせるだけ」のもとでは、起動のときに、残りを調べる問い合わせを足さない、を第一の案にする（成り立てば、起動の予算 126/135、131/140 秒は変わらない。担当が確かめる）。(O-3) Codex が「作者が決めてよい」とした8件（I1、I3、C1、C5、S4、S5、O2、H1）は、Codex の表の推奨のとおり。担当が、D とコードに照らして確かめ、合わなければ報告する。
- **確かめたこと:** 残った upstream は、次の起動を妨げない（docker の port は Docker が選ぶ（`-p 127.0.0.1::<port>`）。コンテナの名前に乱数（D50）。exec の port は `PickLoopbackPort`）。「知らせるだけ」に、ユーザーに見せていない帰結（次の session が起動しない、など）はない。
- **（19:58 の追記）骨子が届いた**（`.git/orch-notes/M3-memo-r3-outline.md`。141 行。担当 `a74668f5f4326ae31` は、文脈が 36 万まで来たので、ここで交代。worktree は detached で残した）。O-2 は成り立つ（起動の予算は変わらない）。O-3 の8件は、D とコードに合う。世代、`start_budget`、開始時刻の印、pidfd は消える。持ち越しの記録は、別のファイル `leftovers` に。判断点は Y1〜Y10。実装の PR は 13 本から 10 本に。
  - **オーケストレーターが決めた:** Y1 = idle で止まった hub の終了コードは 0。Y6 = 運用コマンドの終了コードは 0/1/2（4 を使わない）。Y7 = `logs <name>` は、今の config の key を先に（フラグを足さない）。Y10 = 前の記録が読めないときは、脇に置いて WARN、起動を続ける。signal 0（存在の確かめ）は、土台の決まりに反しない。`/_relay/stop` は、hub が自分に SIGTERM を送らず、同じ cancel を呼ぶ形。
  - **ユーザーに聞く（第2群。6件）:** Y2（本文の読みの期限）、Y3（idle の時計）、Y4（起動の途中の hub への `stop`）、Y5（watchdog）、Y8（`logs` の既定）、Y9（持ち越しの記録の項目を、いつ外すか）。
  - **第2段（メモの全面の書き直し）は、新しい担当 `a21a277007884835b`（Opus／高。依頼文は `briefs/M3-memo-r3-stage2.md`）が進めている。** 未決の6件は、骨子の推奨で書かせ、「未決」と印させる。答えが届いたら、担当に伝える。終わったら、Codex の3回目。
- **（20:28 の追記。19:58 から、署名が出ない。ユーザーは不在。19:58 の追記から下は、まだコミットできていない）**
  - **第2段の書き直しが終わり、担当 `a21a277007884835b` の worktree（`.claude/worktrees/agent-a21a277007884835b`）に staged（tree `1ba9bf111b0bedf16b4947a6d8a0fea007838891`。head は `b0624a0` のまま。997 行）。** コミットメッセージの下書きは scratchpad の `M3-memo-r3b/commit-msg.txt`。PR の本文の下書きは、まだない。未決の6件は、推奨で書き、〔Y? 未決〕と印してある。骨子から変えた所: PR の並び（P10 を P5a の後、P7b を P7a の後）、テスト用の時計の口（`Clock`、`IdleTick`）、fakeupstream の `-hold-lock`。
  - **Codex の3回目を、staged のメモに対して頼んだ**（2回目の指摘が閉じたか、新しい must-fix、消した仕組みの残り、未決の6件の選択肢、テストと PR の並び）。結果は `.git/orch-notes/M3-memo-codex-3.md` に残す。
  - **（20:42）Codex の3回目（全文と扱いは `.git/orch-notes/M3-memo-codex-3.md`）: 「先に直す」。must-fix が 8 件。ただし、範囲の問いは閉じ、消した仕組みの残りはなく、どれも、仕組みを戻さずに閉じられる**（主張を、観察したことに限る。順番と優先を決める。残った手がかりを必ず見せる）。主なもの: 答えが届かなかった「止まれ」を送り直すと、入れ替わった別の hub を止めうる。`ps` が、残りの唯一の手がかり（`.rejected` など）を出さないことがある。`leftovers` の docker の項目が、自分の検査を通らない。案内の `docker inspect` と `ps -o command` は、token を出しうる。**同じ作者に、直しを頼んだ（staged まで。仕組みを足すのは最後の手段）。** その後、Codex の4回目は「8 件が閉じたかと、新しい must-fix だけ」。
  - **Y9 の聞き方が変わる:** 「利用者がファイルを消す」には、消す間に relay が起動すると新しい記録を消しうる、という入れ違いがある。選択肢を、(a) 手で消すのは `leftovers` だけ（注意つき。まれに、足されたばかりの項目を失いうる）、(b) lock を持って読み直してから消す小さなコマンド、(c) exec だけ自動、にする。
  - **（20:57）3回目のレビューの直しが、staged（tree `1f07f4f784106d989152b92a4a60d593bb6a8035`。1,059 行。head は `b0624a0` のまま）。** 8 件とも、コードで成り立つことを確かめて直した。足したもの: `BoundSocketPath`（`stop` は、state dir から決まる socket にだけ送る）、hub の内部用の `--root`、state dir と結びつけた hub だけが `/_relay/stop` を受けること、`stopAccepted`、`Leftover.Name`、`ps` の状態 `stopped`。docker の残りの案内は、「記録のコンテナ」（起動ごとの乱数を含む名前。D50）にだけ `docker rm -f` を添える形（オーケストレーター: その hub が使った Docker daemon の上でだけ意味がある、と書くなら受ける）。作者の文脈は 31 万（次の直しが大きければ、交代を考える）。下書き: scratchpad の `M3-memo-r3b/commit-msg.txt`、`pr-body.md`（先頭の文言は「pass 4」に直させる）。**Codex の4回目（8 件が閉じたかと、この直しで入った新しい must-fix だけ）を頼んだ。結果は `.git/orch-notes/M3-memo-codex-4.md` に残す。**
  - **（21:03）Codex の4回目（全文と扱いは `.git/orch-notes/M3-memo-codex-4.md`）: まだ「先に直す」だが、狭い。** 3回目の 8 件のうち、閉じたのは 2 と 8。1、3、4、5、6、7 は、言い方を限る直しが残る。新しい must-fix が 1 件（health で見た hub と、POST を受けた hub が、入れ替わりうる）。`--root` は要らない、との指摘。**オーケストレーターの決め: `stop <name>` の相手は、「POST を受けた時点で、この state dir の socket を持っている hub」。pid は 202 の答えで決まる。POST の前の health は、相手を選ばない**（入れ替わった後の hub を止めても、「この server の hub を止める」という頼みに合う。仕組みを足さずに、主張を替えて閉じる）。`--root` は消す。同じ作者に、直しを頼んだ（staged まで）。Codex は、この後、もう1回だけ（閉じたか、だけ）。
  - **（21:12）4回目の直しが、staged（tree `eab12e5346a0b901174b1ac2f97732d280b71df0`。1,090 行。head は `b0624a0` のまま）。** 仕組みは足していない。`--root` は消した（hub は `ResolveRoot(".")` と key の計算し直し。合わなければ 1）。503 の枝は、別の期限で、その pid がなくなるのを見る。§16 の §10 の D の行は、全部「文面を変えず、末尾に注」（D21 の変更は、注と新しい D の行で記録する。オーケストレーターは受けた）。`rm -f` の案内は、条件つきの文（同じ Docker だと分かるときだけ。確かめるのは利用者）。Y4 (a) の文面が動いた（相手は POST を受けた hub）。下書き（`M3-memo-r3b/commit-msg.txt`、`pr-body.md`）は、4回目の直しを含む形に直してある。**Codex の最後の確認（4回目の項目が閉じたかと、妨げになるものだけ）を頼んだ。結果は `.git/orch-notes/M3-memo-codex-5.md` に残す。**
  - **（21:14）Codex の5回目（最後の確認。全文と扱いは `.git/orch-notes/M3-memo-codex-5.md`）: 4回目の項目は、2件を除いて閉じた。残りは4件で、どれも狭い**（Y4 の待ちの間の 503、503 の枝の終わりの読み直し、404/409 のときの pid の言い方、Docker の案内）。**オーケストレーターの決め: プログラムの出力には `docker rm -f` を出さない**（プログラムは、その hub が使った Docker daemon を確かめられない。出すのは、記録のコンテナ名と README への案内まで。消し方は README に、条件つきで書く）。同じ作者に、4件の直しを頼んだ。**Codex のレビューは、5回で終える。** この直しの差分は、オーケストレーターが読んで確かめる。
  - **（21:16）5回目の4件の直しが、staged（tree `b4392078efb66c3bad7a11688269267b49de5735`。1,097 行。head は `b0624a0` のまま）。オーケストレーターが、前の tree（`eab12e5`）からの差分を読んで、4件とも、決めたとおりに入っていることを確かめた。** 仕組みは足していない。下書き（scratchpad の `M3-memo-r3b/commit-msg.txt`（題は「Rewrite the M3 design memo after reviews 2 to 5」）、`pr-body.md`（先頭は「third revision, after five review passes; six user decisions open — do not merge」））も直してある。**メモは、未決の6件（Y2、Y3、Y4、Y5、Y8、Y9）の答えを待つだけの状態。** 答えが推奨と違えば、その所を直す（〔Y? 未決〕の印が、依る所の全部にある）。答えが入ったら、印を替え、merge を聞き、実装の PR（10 本。§12）に分ける。
  - **署名が戻ったら:** `signing-warmup` → この `progress.md` を commit、push → 判断点の第2群（Y2、Y3、Y4、Y5、Y8、Y9）と、PR #69、#71 の merge を聞く → 担当 `a21a277007884835b` に合図（commit、push、PR の本文。下書きは scratchpad の `M3-memo-r3b/`）。
- **19:30 ごろ、利用の上限で、PR #71 の担当が途中で止まった**（コミットの前。やり直して済んだ）。

**（17:48 ごろの記録。上が新しい）: M2 は完了。署名は戻った（ユーザーが「承認できる」。17 時 50 分ごろ）。開いている PR は #69（メモに Q6 の印。Codex の2回が済み、push 済み。CI を待って merge を聞く）と #70（M3 の設計メモ。Codex の1回目が、大きな直しを求めている。まだユーザーに判断点を聞かない）。テスト4本の関門への置き換えは、担当が Codex の1回目の直しを進めている（PR は、まだない）。**

- **PR #69（`m2-relay-memo-q6`。head `619e31a`、tree `50a2996`。3 コミット、署名あり。`docs/design/m2-relay.md` だけ）:** Codex の1回目（`.git/orch-notes/Q6-marks-codex-1.md`。K1〜K9）と2回目（`Q6-marks-codex-2.md`）の直しが入っている。§14.1 に、ユーザーの 2026-12-07 の決定（判断の行に参照の注）を記録した。Codex の2回分は、PR のコメントに残す（裏のコマンド `b7ugt7jbo` が、コメントと CI の待ちを行っている）。**次: CI を読んで、ユーザーに merge を聞く。**
- **PR #70（`m3-design-memo`。head `a1f0476`、tree `95ffa44`。`docs/design/m3-lifecycle.md` を新しく。794 行。担当 `a9be88d8894457ec3`。worktree `.claude/worktrees/agent-a9be88d8894457ec3`）:** 担当の判断点は 12 件、作者が決めた細部は A1〜A26、PR の分け方は P1〜P8。**Codex の1回目（全文は `.git/orch-notes/M3-memo-codex-1.md`。41 KB）は、「このメモのままでは、実装に進めない」との判定:** 掃除が、別のプロセスやコンテナに届きうる。idle の行が、起動し直しの上限を、止まる前に外しうる。`hub.log` の回転が、起動の失敗の診断の決まりを壊す。判断点 12 件のうち、選択肢が足りないものが 5 件、推奨が疑わしいものが 6 件。作者が決めた細部のうち、ユーザーの判断に当たるものが、いくつもある。
- **オーケストレーターの扱い（アドバイザーと相談した。2026-12-07）:** (1) 1件ずつ裁かない。指摘は、作者が、コードで確かめてから直す。(2) **既存の判断（D の番号）に触れるものは、オーケストレーターが決めず、判断点にして、ユーザーに聞く**（idle の後の起動し直しを上限から外すか（D64）、掃除の失敗の終了コードと起動の断り（D30、D37、D63）、起動の待ちの予算が増えること（README §5.1 の「150 以上」は今日入れた。数字は `budget.go` から出させる）、`ps` が履歴を見せること、`doctor` が起動の試験を外すこと（README §8）、運用コマンドの終了コード、M3 の完了条件を狭めること）。(3) **オーケストレーターが決めた決まりは1つだけ: 「その動作の時点で、相手が自分のものだと確かめられないなら、signal を送らず、消さず、『分からない』と報告する」。** 壊す動作のそれぞれに、凝った仕組みの案と並べて、「何もせずに知らせる」案を置かせる。(4) **直しは2回に分ける:** 1回目は、事実、契約、安全の土台（Codex の群 1、2、5、7）。2回目は、判断点（§13）と作者の細部（§14）の作り直しと、テスト。(5) Codex の2回目は、「閉じたか」だけでなく、判断点の選択肢と推奨を、もう一度見てもらう。(6) **2回目がきれいになるまで、ユーザーに判断点を聞かない。merge も聞かない。** 聞くときは、主題ごとにまとめる。
- **テスト4本を関門に（`m2-gate-tests`。担当 `a7716843ab9ebb7a2`。worktree `.claude/worktrees/agent-a7716843ab9ebb7a2`）:** 最初の版（staged の tree `456e552`）は、オーケストレーターの確かめが全部通った。Codex の1回目（`.git/orch-notes/gate-tests-codex-1.md`。T1〜T5）: T1、T2、T4 を直す。**T3（「`op` に signal を送らず、待たずに戻る」製品を見つけられない。前からあった見落とし）は直さない。後の候補: op のモックに、テストが子の終わりを見られる口（pid の記録など）を足す。** T5 は、引き換えとして PR の本文に書く。署名が戻ったので、担当は、直しの後に、コミットして draft PR を作る。
- **（18:20 ごろの追記。この追記は、まだコミットできていない）署名が、また出なくなった（18 時すぎから。ユーザーが席を外した）。staged で止まっているもの:**
  - **PR #70（M3 の設計メモ）:** 1回目の直し（Codex の群 1、2、5、7）が、担当の worktree に staged（tree `2e068cd4b20d165515cf48de7bdfe754a6301951`。head は `a1f0476` のまま）。成り立たなかった指摘はない。§4.0 に、土台の決まり（確かめられないなら、何もせずに知らせる）。下書きは scratchpad の `M3-memo/commit-pass1.txt`、`M3-memo/pr-body-pass1.md`。**担当は、文脈が1回圧縮された。2回目（§13、§14、§11、§15.3、§16 の作り直し）も、同じ担当に続けさせた**（staged の変更が担当の worktree にあるため。memory の「文脈が大きくなった作者には、新しいワーカー」からは外れる。Codex の2回目で質を確かめ、足りなければ、新しいワーカーに引き継ぐ）。前の版の本文は、scratchpad の `M3-memo/m3-lifecycle.a1f0476.md` に取り出してある。
  - **PR #71（テスト4本を関門に。`m2-gate-tests`。head `23b0021`）:** Codex の2回目（`.git/orch-notes/gate-tests-codex-2.md`）の3件の直しが、担当の worktree に staged（tree `76d51e21a91d6861c25d8ff3ec94cf0339ad228f`）。下書きは scratchpad の `gate-tests/commit-msg-2.txt`、`gate-tests/pr-body.md`。オーケストレーターが、staged の差分を読んだ（`waitHeld` は、関門の数を読んだ後に、結果が出ていないことを見る。`TestRunOpTimeout` は、既存の hook `newResolver` で、`SecretTimeout` の文脈が生きている間に関門で止まっているのを見たことを求める）。**確かめ（`check`、macOS の全 package、繰り返し）を、staged の tree で流している（`gate-tests-verify-3.log`）。** Codex のレビューは2回で終えた。
  - **署名が戻ったら:** `signing-warmup` → この `progress.md` を commit、push → PR #70 と PR #71 の担当に合図（`git commit -F <下書き>`、署名の確認、`git push`、`gh pr edit`）→ tree が上の値と同じことを確かめる → PR #71 は、Codex の2回分を PR のコメントに残し、CI を読んで、merge を聞く。PR #69 は、CI が成功していて、ユーザーの merge の確認を待っている。
- **（18:36 ごろの追記。まだコミットできていない）PR #70（M3 の設計メモ）の2回目の直しと、Codex の2回目。進め方を変えた。**
  - 担当が、2回目の直し（§13 を、主題ごとの 23 件の判断点に作り直した。I1〜I4、T1、C1〜C5、S1〜S5、O1〜O4、L1〜L2、H1、K1）を終え、**staged（tree `e71e33bfeaad61c8a19ae95ac59a8fb596dfca4e`。1回目の `2e068cd` を含む。head は `a1f0476` のまま）**。下書きは scratchpad の `M3-memo/commit-pass1.txt`、`M3-memo/pr-body-pass1.md`。
  - **Codex の2回目（全文は `.git/orch-notes/M3-memo-codex-2.md`）: まだ「実装の前に直す」。** 1回目の 10 の主題のうち、closed は 2（ログの開示、事実の誤り）。新しい must-fix が 12。**ほとんどが、直しで足した仕組み（世代、socket の「止まれ」の口、`leftovers` の一覧、`start_budget`、ログの回転、`doctor --start`）についてのもの。** 23 件のうち、Codex が「作者が、既存の判断と土台の決まりから決められる」としたもの: I1、I3 の「数える」、C1 の任意のフラグ、C5 の「知らせるだけ」、S4 の「知らせるだけ」、S5、O2、H1。
  - **オーケストレーターの判断（アドバイザーと相談。2026-12-07）: 3回目の直しを、23 件の枝の全部について行わない。先に、仕組みを減らす判断を、ユーザーに聞く（第1群の4件）:** (1) 残った upstream の扱い（K1 と C2。M3 の完了条件）。(2) `stop` が hub を止める仕組み（S1。土台の決まりのもとでは、pid への signal は使えない。socket の口は D21 を変える）。(3) `hub.log` の回転を M3 に入れるか（L1）。(4) `doctor` の起動の試験を M3 に入れるか（O4。README §8）。**前に書いた「2回目がきれいになるまで、ユーザーに聞かない」は、取り下げる**（収束しなかった。開いている範囲の判断が、指摘を生んでいる）。
  - **答えの後:** 作者が決められるもの（上の8件）は、オーケストレーターが、既存の D と土台の決まりから成り立つかを確かめて、決めて記録する。残りの、ユーザーの判断に当たるもの（I2、I4、T1、C3/C4、S2、S3、O1、O3、L2）は、第2群として聞く（第1群の答えに依るものがある）。**3回目の直しは、新しいワーカーに頼む**（いまの担当は、文脈が約 32 万 token で、2回分が未コミット）: 署名が戻ったら、staged のメモを、そのままコミットして push（PR の本文に「直しの途中」と、開いている指摘を書く）→ 古い worktree を消す → 新しいワーカーが、push 済みのブランチから始め、ユーザーの答えと、Codex の2つのファイルを読み、**消えた枝を先に削ってから**、残りを直す → Codex をもう1回。
- **（18:42。ユーザーの答え。M3 の範囲の第1群の4件。AskUserQuestion。どれも推奨のとおり）**
  - **(1) 残った upstream（K1、C2）: 知らせるだけ。** 起動した upstream の手がかりを記録し、次の hub、`ps`、`doctor` が「残っているかもしれない」と、消し方の案内つきで知らせる。自動では、signal も削除もしない。**M3 の完了条件は「見分けて知らせる」に狭まる**（README §12 の M3 と、「残った upstream も消える」と書いている所を直す）。
  - **(2) `stop`（S1）: hub の socket に「止まれ」の口を足す。** hub が、自分で、いつもの手順で止まる。pid に signal を送らない。**D21 が変わる**（受けるパスが1つ増える）。socket に届く同じユーザーのプロセスなら、誰でも止められることを、受け入れた（いまも kill できる範囲と同じ）。
  - **(3) `hub.log` の回転（L1）: M3 では入れない。** `ps` と `doctor` が大きさを表示する。回転は、M4 で本物の upstream のログの量を測ってから決める。
  - **(4) `doctor` の起動の試験（O4）: M4 に回す。** M3 の `doctor` は、起動を伴わない確かめだけ。README §8 を「起動の試験は M4」に直す。
  - 署名は戻った（`signing-warmup` が ok。18:43）。
- **後で、ユーザーに聞くこと（小さい）:** `CLAUDE.md` のレイアウトの行に、M3 の新しい package（`internal/ops`。メモの案）を足す（実装の PR のとき）。

### 2.1 ユーザーの答え（2026-12-07。AskUserQuestion）

1. **`CLAUDE.md` の直しは、4つとも入れる:** 偽の `git` の決まり、relay にも hub の決まりを当てる、「素通し」の言い方、MCP host を起動しない決まり（と、レイアウトに `scripts/manual/`）。文面は、聞いたときに見せたもの。
2. **M3 は、設計メモから始める**（M1、M2 と同じ進め方）。
3. **後回しにした小さな作業は、① と ② を並行で進める**（① 秒数で合否が決まるテスト4本を関門に替える。② 設計メモに「Q6 で README に入れた」の印を添える）。③（host の確認のスクリプトの案内の改善）は、M4 の前に回す。

### 2.2 動いているもの

| 作業 | ブランチ／PR | 担当 | 依頼文（`.git/orch-notes/briefs/`） | 次 |
|---|---|---|---|---|
| `CLAUDE.md` の直し | **PR #68。merge 済み**（`efa34e4`。ユーザーが承認した4点の文面どおり。`CLAUDE.md` だけ） | オーケストレーター | — | 済み。worktree と手元のブランチ、remote のブランチは消した |
| M3 の設計メモ | **PR #70。merge 済み**（`134656a`。2026-12-08） | 1回目と2回目は `a9be88d8894457ec3`、骨子は `a74668f5f4326ae31`、書き直しからは `a21a277007884835b`（worktree は消した） | `M3-memo.md`、`M3-memo-r3.md`、`M3-memo-r3-stage2.md` | 済み。実装は、上の「いまここ」の表 |
| テスト4本を関門に | **PR #71。merge 済み**（`422f3ad`。2026-12-08） | `a7716843ab9ebb7a2`（Opus／高） | `gate-tests.md` | 済み。残る限界（`op` を待たずに戻る製品を、テストが見つけられない。モックに口が要る）は、§4 の候補 |
| メモに Q6 の印 | **PR #69。merge 済み**（`5f184ec`。2026-12-08。`docs/design/m2-relay.md` だけ） | ワーカー（worktree `agent-afbcbb93068f93e9f`） | — | 済み |

- M3 の設計メモの依頼文に入れたもの: README §12 の M3 の全部、§4 の「M3 で決める」「M3 のレビューの候補」、M1 と M2 のメモの M3 への申し送り。**判断点は、選択肢、引き換え、推奨と理由の形で、1つの節にまとめさせる。** 本物の Docker、`op`、host を使う実測は、手順を書かせるだけ（実行させない）。

### 2.3 M2 のワーカーと worktree（2026-12-07 の 16 時 50 分ごろ）

M2 のワーカーは、全部、仕事を終えた。**役目を終えた worktree 6つ（Q3、Q5a と関門、Q5b、文書の作者、メモ（Q5b）、Q6）と、その手元のブランチは、消した**（どれも、commit していない変更がなく、head が main に入っていることを確かめてから）。remote に残っているブランチは `main` だけ。M3 は、新しいワーカーで始める。

| 残っている worktree | ブランチ | ワーカー | 扱い |
|---|---|---|---|
| `.claude/worktrees/agent-a06ae2f334eb18575` | `m2-host-probe-cursor-redo`（手元に `m2-host-probe-ja`、`worktree-agent-a06ae2f334eb18575` も。どれも merge 済み） | host の確認のスクリプトの作者 | 続きの PR（§4 の候補）を頼むなら、再開する。頼まないと決まったら消す |

### 2.4 オーケストレーターの手元のノート（リポジトリには入れない）

`.git/orch-notes/` に、依頼文（`briefs/`）、Codex のレビューの結果とオーケストレーターの扱い（`*-codex-N.md`）、PR に残したコメントのもと（`*-pr-comment.md`）、host の確認の生の記録（`host-probe-*`。**伏せていないパスを含む。リポジトリや PR に写さない**）がある。scratchpad（`/private/tmp/claude-501/s/…/scratchpad/`）は、再起動で消えうる。

## 3. 決まっていることと、その場所

| 内容 | 場所 |
|---|---|
| 設計判断 D1〜D75 | README §10（M2 の判断は D54〜D75） |
| M1 の設計（hub） | `docs/design/m1-hub.md` |
| M2 の設計（relay、持ち主の確認）。ユーザーの決定は §14.1、オーケストレーターの決めは §14.2、README に入れた対応は §15、未決と M3、M4 への申し送りは §16 | `docs/design/m2-relay.md`、`docs/design/m2-owner-check.md` |
| MCP host の確認（手順と、2026-12-06 の結果） | `docs/host-protocol-probe.md`（結果は §6）、`scripts/manual/host-probe/` |
| 開発環境とコマンド（`scripts/dev.sh check` など）、テストの書き方の制約、確認が要る操作 | CLAUDE.md |
| github-mcp-server v2.3.0 の HTTP モードの挙動 | `docs/investigation/m0-github-mcp-server.md`、README §11-1 |
| hub が入口で断るときの挙動の調査（413 など） | `docs/investigation/m1-hub-entry-refusals.md` |
| テスト用の代役（op のモックと関門、偽 upstream、偽の `docker`、偽の `git`）の使い方 | `docs/test-doubles.md` |
| 手で確かめる項目（M4 で本物の `op`、host、upstream と照らす。#1〜#52） | `docs/manual-test.md` |
| PR ごとのレビューと確かめ | それぞれの PR の本文とコメント |

## 4. 未決事項

**M1 で決めたこと（済み。`docs/design/m1-hub.md` と README §10）**

- hub が secret を解決する方法（`op read` を reference ごとに呼ぶか、`op inject` で一括か）。op のモックは `op read` と `op --version` だけに対応している。決まったら必要な分を足す。
- config（TOML）のスキーマの確定（`[upstream]` の `exec` / `docker`、`[inject.headers]`、`[secrets]`）。
- `kind = "docker"` は、コンテナの中では偽の `docker` コマンドで引数と手順を検証し、実物はホストの E2E だけで検証する（合意済み）。偽の `docker` コマンドは M1 で作る。

**M2 で決めたこと（済み）**

- 予約名（D65）、`.golangci.yml`（足さない。B5）、macOS のランナー（足さない。darwin の vet と lint を Linux の CI に足した。D61）、socket のパス（D72、D75）、2026-07-28 のヘッダ（作らない。`server/discover` には `-32601`。D14）。

**M3 で決めたこと（済み。設計メモ `docs/design/m3-lifecycle.md`。PR #70。下の3項目は、メモの §8、§4〜§7、§9.3）**

- PATH の補完の実装の形（自身の環境を書き換えるか、子プロセスに渡す環境だけを組み立てるか。relay と hub のどちらが補うか）。補うフォルダはテストで差し替えられる形にする（D20）。いまの relay と hub は、PATH の空の要素と相対の要素を除くだけ。
- idle での hub の終了、`ps`、`stop`、`logs`、`doctor`、異常な終了の後に残った upstream（key の label）の掃除（README §12 の M3）。`stop`、掃除、`doctor` は `hub.lock` を消さない。`hub.pid`、`meta.json` を作るか。
- `state` に、`respawns` のパスを返す関数を足すか（いまは、relay の側にも名前を持っている）。

**M3 のレビューの候補（M2 で、直さずに残した限界。メモ §16 と、PR #60、#62、#64 の Known limits）**

- 中継: 起動の失敗のとき、reader が先に読んだ1行に error が返らない。4xx の batch に、別の POST の id が混ざると、その id に答えが2回返りうる。host が stdout を読まないまま signal が来ると、`DELETE` が送られない（直すなら `(*loop).stop` の順番）。
- state dir の中のファイル（`hub.log`、`respawns`、`start-failed`、`socket-path`）が FIFO などのとき、読み取りが止まる（待たずに開き、通常のファイルであることを確かめる形に、そろえる）。
- ready の直後に終わった hub は、起動の失敗として扱われる（Q4 の動き）。

**M3 の前後で扱う候補（小さな作業。ユーザーに、いつ入れるかを聞いた）**

- （2026-12-08）下の1つ目（テスト4本を関門に）は PR #71 で、3つ目の前半（メモ §15.2、§15.3 の印）は PR #69 で済んだ。残り: 子の終わりを見届ける口を op のモックに足す（PR #71 の Known limits）、`docs/design/m1-hub.md` の 413 の注、host の確認のスクリプト、手で確かめる #42〜#44。

- 遅延を「op が答えない」の意味で使い、上限の時間で判定するテスト4本を、関門に替える（`internal/secret/op_test.go` の `TestOpResolveDeadline`、`TestOpResolveCancel`、`internal/hub/run_test.go` の `TestRunOpTimeout`、`TestRunOpStop`）。
- host の確認のスクリプト（`scripts/manual/host-probe/`）の続き（1回でも止めた回のやり直し、案内の文の直し。`.git/orch-notes/host-probe-findings.md` の末尾と、PR #58 の受け入れた限界）。未測定の回（フラグの回、全部の回、Codex の SIGKILL、Cursor の起動し直しの繰り返し）を測るかは、M4 で決める。
- メモ §15.2、§15.3 のそれぞれの行に、「Q6（PR #67）で入れた」を添える。`docs/design/m1-hub.md` の 413 の実測の文（条件が未確認）に、注を添える。
- ユーザーが手で確かめる項目（`docs/manual-test.md` の #42〜#44。ターミナルでの確認。スクリプトは PR #50）。

**M4 で確かめる、決める**

- **M4 の前に、ユーザーに聞く:** README §12 の M4 の「exec で本物の github-mcp-server」と、D13（Docker image だけを使う。バイナリは入れない）の関係。E2E 用 PAT を 1Password に置く（ユーザーの作業）。
- 手で確かめる項目 #45〜#52（本物の host から relay を使う、起動の途中の打ち切り、本物の `git` での key、運転中の承認、起動し直しの上限の見直し、idle の接続の 502）。
- 承認ダイアログの出かた（`op://` の参照があるときに、起動、起動し直しで、何回出るか）。Cursor が、止まった server を 300 秒後に起動し直すときの承認。

- E2E のハーネスが本物の `op` をどう呼ぶか。fine-grained PAT の権限で 16 tool が通るか（Checks は付与できない、Contents は No access から始める）。
- TTY のない hub から `op` を呼んだときの承認ダイアログ、MCP host ごとの起動時の cwd、GUI 経由で起動した host の PATH。
- op のモックの出力形式と終了コードが本物の `op` と合うか（`docs/manual-test.md`）。`scripts/dev-doctor.sh --e2e` の実行。
- E2E の前に github-mcp-server の新しい版が出ていないか（上げる場合は実測をやり直す）。
- 本物の Docker で: `docker run -p 127.0.0.1::<port>`（host の port は Docker が選ぶ。hub は `docker port` で知る）が host の port を持ち続けること（README §7 と D28 の「docker 方式は当たらない」の前提。2026-12-01 の時点で未確認）。確かめ方: `docker port` が返した直後に host で `127.0.0.1:<p>` に bind して `EADDRINUSE` になること、`lsof` で持ち主が Docker であること。先に bind しておいた port を `-p` で公開すると `docker run` が 125 で失敗すること。Docker Desktop と、Linux の Docker Engine（`userland-proxy` の既定と `false`）の両方で。コンテナが終わる、または止まる途中に、host の port を誰が持つか（PR #31 のレビューで出た「別の窓」）: host でその port の bind を 1ms おきに試しながらコンテナを `docker kill` し、「bind に成功した時刻」と「`docker run` が終わった時刻」を比べる。コンテナの中の server だけを止めて、bind が失敗し続けるかも見る。

**M5、公開前**

- ライセンス（MIT 想定）、名前の衝突の最終確認（D10）、README の英語化。
- このファイルの扱い（削除する、公開しない場所へ移す、公開用に書き直す）。secret の値は含まないが、ローカルのパスや運用の内情が書かれている。
- 移行時に server 名を `github-op-integrated` のまま残すか（README §13）。

**そのほか**

- ユーザーの片付け: cloud 環境 `mcp-repo-relay` の環境変数（E2E 用 PAT）の削除（ユーザーが行うと回答済み。完了は未確認）、PAT の 1Password への保管（控えはある）。
- `scripts/worktree-setup.sh` でコピーした local 設定が、サブエージェントに実際に効くかは未確認。サブエージェントの worktree には `.claude/settings.local.json` がなかった。
- このファイルだけの push でも main の CI が走る。止めるには CI の workflow の変更が要る（ユーザーの確認が要る）。
- `ci.yml` は main への push の実行を取り消さない設定にしたが、待ちの実行は1件しか保持されないので、merge が3回続くと中間の実行が取り消されることがある（ドキュメント上の挙動。未実測）。
- PR #3 と PR #4 のレビューで「merge 後でよい」とされ、未対応のもの: `scripts/worktree-setup.sh` の `--dry-run` が、親フォルダのない symlink で `would copy` と表示する。偽 upstream と本物で、判定の順番が違う組み合わせが2つある（`docs/test-doubles.md` に記載済み）。

## 5. 運用ルール

### 5.1 役割と線引き（2026-11-27 にユーザーが指示）

**役割**

- オーケストレーターは、計画、作業の切り出しと割り振り、成果の確認、判断事項の整理、状態の記録に徹する。自分で手を動かすのは、このファイルの更新、依頼文の作成、PR の merge などの取りまとめの操作だけ。
- 実装、調査、ドキュメントの書き換え、テストの実行、レビューはワーカーに任せる。ワーカーは、worktree で分けたサブエージェントか、ユーザーに起動を頼む別のローカルセッション。並行させるワーカー同士は、触るファイルを重ねない。
- 依頼文には、目的、担当範囲、ブランチ名、読むべき資料、触ってはいけないもの、完了の条件、報告の形式を入れる。資料は場所を指すだけにして、中身を書き写さない。
- オーケストレーターは要約だけを受け取る。差分の詳細な確認はレビュー役のワーカーに任せる。細部は README §10、`docs/`、PR の本文に残させる。

**自分の判断で進めてよいこと**

- 作業の割り振りと成果の受け取り。作業ブランチの作成、コミット、push、draft PR の作成と更新。自分たちが作った worktree の作成と削除。
- このファイルだけを変えるコミットの、main への直接コミットと push。
- 合意済みの image の Docker での pull（`golang:1.26.11`、`golangci/golangci-lint:v2.15.0`、github-mcp-server v2.3.0 の digest 指定の image）。
- 合意済みの方針（README §10）の範囲内での細かな設計判断。内容と理由をリポジトリに記録する。

**必ずユーザーに確認すること**

- main への merge（CI の設定変更を含む PR は、その旨を明示し、差分を見せる）。
- 設計の方針を変える判断（README §10 の既存の判断を覆すもの、マイルストーンの順番や範囲の変更、選択肢があってユーザーの好みが関わるもの）。
- 本物の `op` を呼ぶ操作と、E2E リポジトリへの write。
- 外部に影響する操作、取り消せない操作（release や tag、リポジトリの公開、Homebrew tap への push、GitHub の設定変更、PAT や secret に関わる操作、課金が増えるもの）。
- このリポジトリと E2E リポジトリ以外への変更（slapex などは参照のみ）。
- ホストの Mac へのツールのインストールや設定変更。
- ユーザーに別のローカルセッションを起動してもらうとき（依頼文と起動の手順を添える）。
- CLAUDE.md の変更（下の 5.2）。

**報告と相談**

- 確認が必要なことが出たら、そこで止まって相談する。選択肢と、推奨とその理由を添え、複数あればまとめて聞く。それ以外は、区切り（PR ができたとき、マイルストーンの区切り）でまとめて短く報告する。
- コミットは 1Password 経由の SSH 署名。承認が得られないとき（ユーザーが不在）は、署名を外さず、その時点の状態を記録して待つ。

### 5.2 M0 で分かった進め方のこつ

- **merge:** 方法は merge commit。merge 後にブランチと worktree を削除する。前の PR のブランチを土台にした PR は、base を前の PR のブランチにして作り、前の PR の merge 後に base を `main` に付け替えてからブランチを消す。
- **レビュー:** ワーカーの完了報告は自己申告として扱い、別のワーカーに独立にレビューさせる（結論、直す点、実測の合否だけを受け取る）。修正が入ったら、修正分だけを再レビューさせる。レビュー役は、詳細を PR にコメント1つで残す。
- **CLAUDE.md の変更:** ワーカーは、オーケストレーターの依頼や記録だけを根拠に CLAUDE.md を書き換えない。案を PR の本文に書かせ、ユーザーが承認した文面を、オーケストレーターが自分で入れる。
- **依頼文に必ず入れる注意:**
  - ホストでテストやスクリプトを実行する前に、呼び出しを記録するだけの stub の `op` を PATH の先頭に置く（M0 で、本物の `op --version` が2回、意図せず動いた）。
  - 本物の github-mcp-server の image を起動するときは、外向きの通信を止め、`github_pat_` で始まるダミーだけを送る（方法は `docs/test-doubles.md`。M0 で、`ghp_` 形式のダミー token が GitHub に届いた可能性がある）。
  - 一時ファイルは scratchpad の下の自分専用のサブフォルダに置く（scratchpad はワーカー間で共有されている）。
  - 複合コマンドが hook に拒否されたら、単純なコマンドに分ける。拒否された操作を別の手段で回避しない。
  - 署名に失敗したら、署名を外さずに報告して止まる。
  - CLAUDE.md はディスク上の版を自分で読む（サブエージェントのコンテキストに入る CLAUDE.md は、セッション開始時の古い内容のことがある）。
- **利用上限で止まったワーカー:** 作業は worktree に残る。上限の解除後に、同じワーカーへ連絡して続きから再開させる（新しく起動し直さない）。

### 5.3 サブエージェントのモデルと、消費の抑え方（2026-11-30 にユーザーが決定）

- **新しく起動するサブエージェントは、Opus／エフォート高**（Agent ツールの `model: "opus"`、`effort: "high"`）。最初の1本の通知で、実際のモデル名を確かめる。取りまとめのセッションは Fable／エフォート高、アドバイザーは Fable のままで、回数も絞らない。同時に動かす数は絞らない。
- **すでに動いている（止まっている）サブエージェントは、置き換えずにそのまま再開する**（再開にはモデルの指定がなく、元のモデルで続く見込み）。レビューの指摘の差し戻しも、元の作者を再開して戻す。例外: 文脈が大きくなった作者（設計メモの作者）への追加の作業は、新しい Opus のワーカーに任せる。
- **確認の重複を省く。** コードを壊してテストが落ちるかを見る確認は、作者には依頼文が名指しした点だけをさせ、広い確認はレビュー役に任せる。
- **コミットは、意味のある区切りだけ。** 保全のためだけの途中コミットはさせない（ユーザーの指示）。途中で止まる危険には、worktree を残すことで備える（merge が済むまで消さない）。
- 重い PR（`m1-hub-run` など）は Opus で進め、レビューで深さが足りないと分かった1本だけ、Fable に上げるかをユーザーに相談する。
- 背景: 2026-11-28 に、Fable のワーカー6本とレビュー役を並行させて Fable の上限に達し、取りまとめも含めて 2026-11-30 の朝まで止まった。Fable が尽きると、ワーカー、アドバイザー、取りまとめが同時に止まる。

### 5.4 M2 で分かった進め方のこつ

- **レビューは Codex（`Agent` の `subagent_type: codex:codex-rescue`。読むだけ）。** 1回目は全体、2回目は「must-fix が閉じたかと、直しで入った新しい must-fix だけ」。仕様書（README）は3回。依頼文に入れる: 前景で実行して Codex の文を返す（裏に回ったら、終わるまで待って、1回だけ返す）、何も変えない、`git --no-optional-locks`、テストも host も動かさない、見てほしい点、決めたので報告しなくてよい点。結果は、オーケストレーターが `.git/orch-notes/<名前>-codex-N.md` に、扱いと一緒に書き、作者には、そのファイルを読ませる。最後に、PR のコメントに残す。
- **指摘は、作者が、1件ずつ、コードで成り立つかを確かめてから直す。** 文書の PR では、「実装より強い言い方」「例外の抜け」「同じことを書いた別の場所が残る」が多い。直した後に、同じ言い回しを `git grep` で探させる。
- **オーケストレーターの確かめ（コードの PR）:** 記録するだけの stub の `op` を PATH の先頭に置いて、`scripts/dev.sh check`、`scripts/test-darwin.sh`（全 package）、`--race`、10 回の繰り返し（macOS と Linux）を、1本の裏のコマンドで順に流す（15〜20 分）。前後で tree が同じこと、stub が呼ばれていないこと、テストの子のプロセスが残っていないこと（役の引数や hub のフラグを書いたファイルを `grep -F -f` に渡して `ps` を引く）を見る。**自分の確かめが走っている worktree の作者を、終わる前に再開しない。** 繰り返しで1回でも落ちたら、待ちを足して隠さず、原因を突き止めさせる（Q5a では、ここから `start.go` の darwin の不具合が見つかった）。
- **merge:** head と CI を読み直す → `gh pr ready` → `gh pr merge --merge --match-head-commit <sha>` → `git pull --ff-only` → main と PR の head の差分が `progress.md` だけであることを見る → remote のブランチを消す → main の CI を、裏の `gh run watch` 1本で待って読む。**main の CI が走っている間に、`progress.md` を push しない**（走っている実行が取り消される）。
- **同じファイルを触る PR が2本あるとき:** 小さいほうを先に merge し、もう片方に main を取り込ませ（merge commit。force-push しない）、合わせた head で確かめをやり直す。
- **署名:** プロセスごとに、最初の1回で承認が要る。サブエージェントも同じプロセス。ユーザーが戻ったら、`signing-warmup` を流す。署名が失敗したら、staged のまま、下書きを残して待つ（作者にも、そうさせる）。
- **ユーザーの「merge する」は、どの確認への答えかを確かめる。** 前に出した確認の箱への答えが、後から届くことがある。準備のできていない PR は、merge しない。
- **日付と時刻を書く前に、`date` を見る**（何度か、違う時刻を書いた）。
- **依頼文を書く前に、`progress.md` を「<PR の役>の依頼文に入れること」で検索する**（Q5a で、入れ忘れた）。
- **`cd` で worktree に入ると、セッションの作業フォルダが変わる。** Bash では、毎回、絶対パスで `cd` する。同じ worktree で、git のコマンドを並行させない（index の lock がぶつかる）。

## 6. ユーザーについて

- kiyohara（Tomokazu Kiyohara）。判断、merge の承認、GitHub の UI 操作、実機確認を担う。
- 報告は日本語。コード、コメント、コミットメッセージ、エラーメッセージは英語。
- 実装言語は Go（slapex で Go、GoReleaser、Homebrew の知見がある）。Python はあまり好まない。
- コミットメッセージに `Co-Authored-By: Claude ...` 行を付けてよい。
- 将来 GitHub で公開する可能性がある（いまは private）。

## 7. リポジトリと参照

| リポジトリ | ローカル | 内容 |
|---|---|---|
| `kiyohara/mcp-repo-relay` | `~/projects/mcp-repo-relay` | 本体（private） |
| `kiyohara/mcp-repo-relay-e2e` | `~/projects/mcp-repo-relay-e2e` | E2E の操作対象（private）。`main` と `e2e-fixture` branch、`e2e` ラベルがある。issue と PR は 0 件 |

- E2E 用の fine-grained PAT は、Repository access が `mcp-repo-relay-e2e` だけ。権限は Actions: Read、Commit statuses: Read、Issues: Read and write、Pull requests: Read and write、Metadata: Read。
- 移行元の資料（参照のみ）: `~/projects/slapex` の `.agents/mcp/github-op-integrated/`、`doc/design/decision-log/0023`、`0051`、`0053`、`.goreleaser.yaml`、`.github/workflows/release.yml`。bizdate の `.agents/mcp/github-op-integrated/README.md`（トラブルシュート表）。asahimaru の `support-antigravity` branch の `7c1f695`。背景は README §1。
- Homebrew tap: `~/projects/homebrew-tap`（`kiyohara/homebrew-tap`）。
- この Mac にあるもの: Docker Desktop、1Password CLI、`gh`、Codex の plugin（レビュー用）、MCP host（`claude`、`codex`、`cursor`、`cursor-agent`。**ワーカーもオーケストレーターも起動しない。host を使う手順は、ユーザー本人が行う**）。Go、golangci-lint、github-mcp-server のバイナリはない。
