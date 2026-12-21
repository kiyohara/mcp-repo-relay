# progress.md — オーケストレーション用の状態ノート

mcp-repo-relay の開発を取りまとめるセッション（オーケストレーター）が、現在の状態、決まったこと、未決事項、次の手順を把握するためのノート。**仕様は README.md、作業ルールは CLAUDE.md、このファイルは「いまどこにいて次に何をするか」** を受け持つ。

- このファイルを変更するのはオーケストレーターだけ。状態が変わるたびに更新し、main に直接コミットして push する。
- 細部はここに書かず、場所を指す（README §10、`docs/`、PR の本文とコメント）。
- 2026-11-27 に M0 の完了にあわせて全面的に整理した。それ以前の経緯（Cowork セッションからの引き継ぎ、cloud セッションでの開発の制約、M0 の各 PR の経過）は、`git show 82c3c2a:progress.md` で読める。
- **2026-12-07 に M2 の完了にあわせて、もう一度整理した。M1 と M2 の経過（PR ごとのレビュー、確かめ、オーケストレーターの判断、ユーザーとのやりとり）は、`git show d5ec1e3:progress.md` の §1、§2 で読める**（長い。必要な PR の番号で検索する）。

---

## 1. いまの状態（2026-12-09）

| マイルストーン | 状態 |
|---|---|
| M0（調査と雛形） | **完了。** PR #1〜#4 |
| M1（hub 単体） | **完了（2026-11-30）。** 設計メモ（PR #6。`docs/design/m1-hub.md`）、実装の PR #7〜#23、後片付けと直しの PR #24〜#26、#28〜#34。exec と docker の両方で、完了条件の自動テストが通る。実物（Docker、`op`、MCP host）での確認は M4 |
| M2（relay） | **完了（2026-12-07）。** 設計メモ2本（PR #36 = `docs/design/m2-owner-check.md`、PR #37 = `docs/design/m2-relay.md`）、実装（下の表）、README（PR #67）。完了条件の自動テストが、Linux と macOS（`--race`）で通る。本物の host と upstream での確認は M4 |
| M3（ライフサイクルと運用コマンド） | **完了（2026-12-09）。** 設計メモ（PR #70。`docs/design/m3-lifecycle.md`。Codex のレビュー5回の直しと、ユーザーの判断10件）、実装とテストの PR #73〜#80、#82、文書の PR #81（README §10 に D76〜D98）。完了条件は、自動のテスト（`internal/cli/acceptance_test.go`）で確かめた。本物の Docker、本物の `op`、MCP host、Mac の眠りでの確かめは、手順書（`docs/manual-test.md` の §6。#53〜#56 は、いま手で行える。#57〜#60 は M4）。§2 に、PR の表と、M4 の前に聞くこと |
| M4（GitHub プリセットと E2E） | **進行中（この行は 2026-12-22 に直した）。** 設計メモ（PR #85。`docs/design/m4-github-e2e.md`。ユーザーの決定 J1〜J13 は 2026-12-10）、第1波（PR #87 = M3 の後の候補、PR #88 = `init github` とプリセット、PR #89 = E2E の芯）、メモの注（PR #90）が main に入った。第2波の PR #91（E2E を走らせる部分と `run.sh`）と PR #92（立ち会いの回の手順書）が draft。経過と次の手順は §2 |
| M5（配布） | 未着手 |

- **main には、M2 の完了（PR #67。`ceba61a`）の後、PR #68（`CLAUDE.md`）、#69（メモに Q6 の印）、#71（テスト4本を関門に）、#70（M3 の設計メモ）、#72（`CLAUDE.md` に `ops`）、M3 の実装とテスト（#73、#76、#75、#74、#77、#78、#79、#80、#82）、M3 の文書（#81。`8197474`）が入った。ほかは `progress.md` だけのコミット。** 開いている PR は、ない（2026-12-09 の時点。その後、PR #83〜#90 が main に入り、開いている PR は #91 と #92。§2）。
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

**いまここ（2026-12-16 の 12:03。JST）: 利用の上限に達したので、作業を止めた。** 動いていた2つのワーカーは、`TaskStop` で止めた。Codex の broker も止めた。**再開は、ユーザーの指示の後。** 止めたときの状態:

- **PR #91（P2b）:** origin の先頭は `f9066e5`（Codex の1回目の直しまで。CI は成功していた）。**Codex の2回目の直し（`.git/orch-notes/M4-P2b-codex-2.md`。must-fix 5、should-fix 4、nit 3）は、ワーカー `ad4762fa11ab3e116` が始めた直後に止めた。** その worktree（`.claude/worktrees/agent-ad4762fa11ab3e116`）の、コミットしていない変更は 0 行（`git status --short`）。再開は、同じワーカーに `SendMessage` で「続きから」（文脈が大きいので、進んでいなければ、新しいワーカーに、同じ指摘のファイルで頼む）。その後、オーケストレーターが差分で確かめる（3回目の Codex は出さない）。
- **PR #92（P4）:** origin の先頭は `32ffdc4`、作者の worktree の先頭は `32ffdc4`（コミットしていない変更は 0 行）。PR #91 への合わせ直し（依頼は、この節の下の「PR #92 の合わせ直し」の箇条）を、ワーカー `afe534314068f0e36` が push して CI を待っている所で止めた（報告は受け取っていない）。再開したら、PR の head と CI と差分を読み、足りなければ同じ作者に続きを頼む。PR #91 の最後の直しで変わった文を合わせてから、Codex に1回。
- **その後:** 2本の merge と、ユーザーに聞くこと（#45／#46 の定義、slapex の試しの token、未測定の host の回）を、まとめて聞く → 立ち会いの回（S2、S1。回の前の用意は `.git/orch-notes/M4-P4-report-1.md` の U1〜U8）。
- **2026-12-22: ユーザーの依頼で、現状の振り返りのレポートを作った**（Claude の Docs の artifact。目標、いまの課題と次のタスク、オーケストレーターとワーカーのモデル）。main、PR #91、PR #92 の状態は、止めたときのまま（head と CI を読み直した）。§1 の表の M4 の行を、実態に合わせて直した。**作業は再開していない。再開は、ユーザーの指示の後。**
- **2026-12-22: ユーザーの指示で、進め方を2点変えた（§5.3 の頭）。** (1) advisor を使わない。(2) ワーカーのモデルを Opus 5.6 に。**PR #93（`worker-model-opus-5-6`。draft。head `971ba63`）: ワーカーの定義の `model` を `claude-opus-5-6` に固定し、「`advisor` を呼ばない」の1行を足した**（`scripts/dev.sh check` は終了コード 0。オーケストレーターが自分で作った。worktree は `.claude/worktrees/orch-worker-model`）。**確かめていないこと: 版を書いた ID での起動**（一時の定義は、動いているセッションに読み込まれなかった。根拠は Claude Code の文書）。merge の後、最初のワーカーの記録の `"model"` を読んで確かめる。起動に失敗したら、別名 `opus` に戻す。**ユーザー設定の `advisorModel` は、ユーザーの「外す」を受けて、オーケストレーターが外した**（2026-12-22。JSON が有効なことと、消えたのがその1行だけであることを確かめた。動いているセッションには、ツールが残って見えることがある。見えても呼ばない）。**PR #93 の CI は成功した**（lint、test。run 50916857191。head `971ba63`）。**ユーザーに聞いていること: PR #93 の merge**（「外す」は設定への答えで、merge の答えではない）。レポートの役の表も合わせた。


### 再開の後（2026-12-16）

- **PR #87（P5）と PR #88（P1）を merge した（2026-12-16。ユーザーの確認「merge する」を、2本とも）。** merge の前に、head（`6188b36`、`0dce7e1`）と CI の成功を読み直した。merge commit は `5511b3e`（#87）と `f08d2ca`（#88）。main は、2本の head を合わせた tree と、PR #86 の `CLAUDE.md` の1行と `progress.md` を除いて同じ（確かめた）。ブランチと、2人の作者の worktree は消した。**main の CI（run 49664595544。`f08d2ca`）は、1回目で成功した（2026-12-16 の 07:46 に終わった）。** 最初の merge のコマンドは、シェルの書き損じで何もせずに終わり、書き直して実行した（害はない）。
- **PR #89（P2a）の Codex の2回目（2026-12-16）: また revise first**（must-fix 8、should-fix 6、nit 4。1回目の A2、A8 は closed、ほかは partly）。1件ずつと扱いは `.git/orch-notes/M4-P2a-codex-2.md`。
  - **オーケストレーターの決め（守る相手）:** `internal/e2e` が守る相手は、どんな答えでも返す server、どの時点でも起きる crash、P2b のうっかりの誤り。**守らない相手:** 自分の callback から session に入り直す呼び手、`Session`／`Journal` の値を上書きや写しで使う呼び手、注入した時計と乱数で印を偽造する呼び手、よその root を渡す呼び手（呼び手は P2b = このリポジトリのコードで、それ自体がレビューを受ける）。害の上限（README §14.4）: E2E 用の PAT は E2E リポジトリだけ、Contents は No access なので、最悪でも、fixture 専用のリポジトリの issue と PR への、誤ったラベルか close。
  - **直すもの:** merge を送る直前の、門と halt の確かめ。「ない」の証拠は GET の形だけ。掃き出しの途中の同一性の失敗で、残りを止める。食い違う証拠は「確かめられない」。1つの journal に session は1つ。`Sweep` は自分で記録を読み、同じ印を2つの run が持てば止まる。**作成: `notcreated` は、はっきり断られたとき（権限の 403 の形）だけ。それ以外は未解決で、残る形の決着（番号を渡して確かめる／ユーザーが確かめた「ない」）を作る**（権限の 403 の後に、次の run の掃き出しが止まらないことを、偽物で示す）。JSON のあいまいさ、`Finish` の順、tag のない `TestMain`、`Judge` を非公開に、テストを強くする。
  - **直さないもの（契約と Known limits に書く）:** callback からの入り直し（`Finish` が作成の最中に成功を認める、など）、値の上書きと写し、root と時計と乱数を呼ぶ側が渡すこと、`Versions` の境目。
  - 同じ作者（`a951c2179117ff9b4`）に頼んだ（07:34 ごろ）。直しの後、**Codex の3回目を1回だけ**（守る相手を前提として渡す。範囲の外の指摘は Known limits に入れて、往復を足さない）。**merge を聞く前に、main と合わせた tree で `scripts/dev.sh check` と `scripts/test-darwin.sh --race`**（#89 の base は `13fb48b` で、`internal/cli` に触る）。
  - **2回目の直しが届いた（2026-12-16 の 08:20）: head `cbe639e`**（コミット1つ。署名あり。CI は成功。`91f9b5a` から 30 ファイル、+1746/−362。`go.mod`、文書、CI の workflow は変わっていない）。作者の報告と、オーケストレーターの確かめは `.git/orch-notes/M4-P2a-codex-2.md` の末尾。`doc.go` の「守る相手」と「呼ぶ側の契約」は、決めのとおり（読んだ）。**新しい入口: `SettleCreation`（番号を渡して同一性を確かめる）と `SettleCreationNone`（ユーザーが確かめた「ない」。確認は P2b が見る）。記録の行は `settled<TAB><kind><TAB><marker><TAB><number|none>`。** `NewSession` は error を返す。`Sweep(ctx, named)` は自分で記録を読む。`Judge`、`VerdictInput`、`LoadRecords`、`Records` は非公開。作者の3つの問いは、そのままでよい（はっきりした拒否は、作成の POST への権限の 403 だけ。`fakedocker` のパスの公開の helper は、後の小さな PR の候補。消えた run のフォルダを指す決着の行は、何も決着させない）。
  - **Codex の3回目（最後の1回）を出した（`afacee93dbc1dea7e`）。** 守る相手は動かさない前提で、範囲の中だけを見てもらう。範囲の外の指摘は、Known limits に入れて、往復を足さない。範囲の中の must-fix が出たら、狭く直して、オーケストレーターが差分で確かめる。その後、main と合わせた tree で `check` と macOS の `--race`、PR にレビューの記録、ユーザーに merge を聞く。
  - **Codex の3回目（最後。2026-12-16 の 08:25）: revise first だが、範囲の中の must-fix は3件、should-fix は5件で、どれも狭い**（2回目の C1、C4、C5、C6 は closed。範囲の外の指摘は2行で、`doc.go` に書いてあるとおり）。1件ずつと扱いは `.git/orch-notes/M4-P2a-codex-3.md`: 印と種類に番号は1つ（決着の後に、同じ印の別の番号が現れたら止まる）。同じ番号に食い違う種類があれば断る（issue と PR の番号は共通）。`Reply` に result の有無を持ち、merge の断りは error があって result がないときだけ。番号つきの決着が済むまで成功にしない。いまの印を `named` から外す。閉じた一覧の近道の前に印を確かめる。決着の相手は前の run だけ。数の厳密な読み。テストの穴。同じ作者に頼んだ。**4回目の Codex は出さない。オーケストレーターが差分で確かめる。**
  - **最後の直しを確かめた（2026-12-16 の 08:54）: PR #89 の head は `d47a579`**（コミット9つ。署名あり。CI は成功。base から 42 ファイル、+11372）。製品の側の差分（`records.go`、`sweep.go`、`settle.go`、`session.go`、`caller.go`、`isMergeRefusal`）を読んだ。扱いのとおり（`.git/orch-notes/M4-P2a-codex-3.md` の末尾）。4回目の Codex は出さない。**main と合わせた tree（`73d3b077f05c`。worktree `.claude/worktrees/orch-combined-89`。コミットしていない merge）で、`scripts/dev.sh check` と `scripts/test-darwin.sh --race` を流している（stub の `op` を前置）。** 通ったら、PR にレビューの記録（下書き済み）、ユーザーに merge を聞く。
  - **メモへの注の PR を作った: PR #90**（draft。ブランチ `m4-memo-notes`。先頭 `e5bbea9`。`docs/design/m4-github-e2e.md` に 34 行の追加だけ。元の文の削除は 0。オーケストレーターが、worktree `.claude/worktrees/orch-memo-notes` で書いた）。中身: `init`（§2.2 の食い違い、終了コードの不変条件、守る範囲）、E2E の芯（守る相手と害の上限、行ごとの入口、答えの読み方、作成の決まりと決着、掃き出しの条件）、§10.2、§11.1（S1 の最初の、読むだけで形を照らす段）、§16（候補と、P7 で直す文書）。**PR #89 の後に merge する（ユーザーに、一緒に聞く）。**
  - **main と合わせた tree（`73d3b077f05c`）での確かめが通った（2026-12-16 の 08:58 に読んだ）:** `scripts/dev.sh check` は exit 0（build、vet（linux と darwin の2つ）、test、race つきの test、lint 0 件（linux と darwin））。`scripts/test-darwin.sh --race` は 17 パッケージが通った。stub の `op` の記録はない。合わせた worktree は、merge を取り消してから消した。PR #89 に、レビューの記録のコメントを残した。**ユーザーの確認（2026-12-16。2本とも「merge する」）。PR #89 を merge した（`550e957`。08:59）。main は、先に確かめた合わせた tree（`73d3b077f05c`）と、`progress.md` を除いて同じ。ブランチと作者の worktree は消した。PR #90 も、PR の CI の成功を読んでから merge した（`2a1ec18`。09:03）。main のメモは、PR #90 の head と同じ。ほかは、先に確かめた tree と同じ。ブランチと worktree（`orch-memo-notes`）は消した。**merge の後の main の CI（run 49679711784。`2a1ec18`。#89 と #90 をまとめて）は、1回目で成功した（2026-12-16 の 09:14 に終わった）。第1波（P1、P2a、P5）と、メモの注は、全部 main に入った。** P2b のワーカーには、注が main に入ったこと（worktree のメモにはまだないこと）を伝えた。** 予定していた後始末: pull、差分の確かめ（PR #89 の base は `13fb48b`。main と合わせた tree `73d3b077f05c` と、`progress.md` を除いて同じ、を見る）、ブランチと worktree（`agent-a951c2179117ff9b4`、`orch-memo-notes`）の削除、main の CI、Codex の broker の片づけ。
  - Codex の中継役は、報告を受けた後に `TaskStop` で止めた。今日のレビューで、Codex の broker が1組（main の cwd）起動している。今日のレビューが済んだら止める。
- **第2波を始めた（2026-12-16 の 09:01）: P2b**（E2E を走らせる側。tag のあるファイル、tag のない判断の部分とテスト、`scripts/manual/e2e/run.sh`）。ワーカー `a5e7f9dea23479df4`、ブランチ `m4-e2e-run`、依頼文 `.git/orch-notes/briefs/M4-P2b.md`。**ワーカーは E2E を走らせない**（本物の `op`、`docker`、E2E リポジトリに届くものを実行しない。tag つきのバイナリは `dev` コンテナの中でだけ）。方針: tag のあるファイルは薄く、判断のあるものは tag のないファイルでテストする。最初に、読むだけで形を照らす段（`--shapes-only`）。決着と名指しの掃き出しのフラグは、`y` の確認つき。`internal/e2e` の決まりの側（P2a の持ち分）を変える必要が出たら、報告して止まる。
  - **P2b が届いた（2026-12-16 の 10:14）: PR #91**（draft。ブランチ `m4-e2e-run`。先頭 `1ab0d9c`。コミット3つ。署名あり。CI は成功。11 ファイル、+4174。E2E は走らせていない）。作者の報告の要点と、オーケストレーターの決めは `.git/orch-notes/M4-P2b-ruling-1.md`。
    - **構造の決め（Codex の前に直す）: P2b のコードを、`internal/e2e` の下の別の package に移す。** 理由: 同じ `package e2e` に居ると、P2a の非公開のものに直接手が届く（実際に `tracker` を直接呼んでいた）。P2a のレビューは「呼ぶ側は公開の入口だけ」を前提にしたので、その前提を、コンパイラに守らせる。足りない入口は、`internal/e2e` に、決まりつきで3つだけ足す（組の一部の行を未実施にする、追加の段の結果を記録する、`ListPulls` の形の確かめ）。
    - **ほかの決め:** 呼び出しごとの期限を足す（120 秒ほど。来たら「答えがない」）。`--only` のときも、write の前に、いつも、tool の一覧、probe、形の照らしを通す。artifact の id 1 → 404 は、形の門に入れず、ふつうの行として記録する。relay を別の process group にする、`ShortTempDir`、relay が起動しなかった回の終わりの行は、そのままでよい。
    - `run.sh` のフラグ（P4 の材料）: `--op-ref-file <path>`（必須）、`--help`、`--resolve-only`、`--shapes-only`、`--only <read|actions|issue|pr|review>`、`--sweep-only`、`--sweep-run <run id>`、`--settle <run id> <issue|pr> <number>`、`--settle-none <run id> <issue|pr>`、`--keep`、`--pause-for-port`、`--wait-idle`、`--kill-upstream`。
    - 同じ作者（`a5e7f9dea23479df4`）が直した。**構造の直しが届いた（2026-12-16 の 10:56）: PR #91 の head は `367f088`**（CI は成功。main との差は 20 ファイル、+6018/−5）。**package は `internal/e2e/harness`**（`os/exec` を import するのは、tag のある `proc_e2e_test.go` だけ。確かめた）。`internal/e2e` に足した入口: `SkipRest`、`RecordExtra`、`ListPulls` の形の確かめ（`extras.go` ほか。既にあるファイルの小さな変更を含む。受け入れた）。期限は 120 秒（`initialize` と、追加の段の `tools/list` には掛けない）。`run.sh` は `bin/e2e/harness.test` を作って、その package のフォルダを cwd にして実行する。詳しくは `.git/orch-notes/M4-P2b-ruling-1.md` の末尾。**Codex の1回目を出した（`ab24aec21e6b61a04`）。** 作者の文脈は 36 万なので、次の直しは、狭ければ同じ作者、大きければ新しいワーカー。
  - **P4（手順書）を始めた（2026-12-16 の 10:16）:** ワーカー `afe534314068f0e36`、ブランチ `m4-manual-steps`、依頼文 `.git/orch-notes/briefs/M4-P4.md`。`docs/manual-test.md`（S1〜S3 の回ごとの手順、`run.sh` の使い方（`--resolve-only` → `--shapes-only` → 全体）、掃き出しが止まったときと未解決の決着の手順、メモ §15 の案、#34、slapex の試し）、`docs/test-doubles.md` §2.3 の1文、K6（host の確認のスクリプトの、特定できる直しだけ）。K10（§6 の helper）は、ユーザーの #53〜#56 の結果がまだないので、直さない。**ワーカーは、手順を1つも実行しない。** `run.sh` のフラグは PR #91 の本文から引く（PR #91 の直しで名前が変わったら、知らせる）。
  - **PR #91 の Codex の1回目（2026-12-16 の 11:07）: revise first**（must-fix 8、should-fix 8、nit 3。「このままでは、最初の立ち会いの write の run を認めない」）。1件ずつと扱いは `.git/orch-notes/M4-P2b-codex-1.md`。確かめられたこと: 契約（write は main の goroutine だけ、callback から入らない、値を写さない、時計と乱数、root、版、`--settle-none` の2つ目の問い）、JSON-RPC の枠と initialize、relay に渡す環境（4つだけ）、参照が引数や環境や記録に入らないこと、`run.sh` が bash 3.2 で通ること、門。
    - **直すもの:** 掃き出しの系のモード（`--sweep-only`、`--sweep-run`、`--settle`、`--settle-none`）でも、write の前に、読むだけの形の段を通す。id と error の code の厳密な比べ（`ParseFloat` の丸めで、門が開きうる）。最初の Ctrl-C の後に、新しい呼び出しを始めない。panic と詰まった I/O でも、1回きりの finalizer で終わる（終わりの側に期限）。`run.sh` は、stdout と stderr も端末でなければ始めない。追加の段（`--kill-upstream` など）は、門が通り、未回収がないときだけ。Docker の相手の同一性（`--no-trunc`、名前と label）。後片づけの失敗を終了コードに。`ping` に答える。`extra` の行の確かめ。承認の説明の正確さ（`--resolve-only` でも、`dev` コンテナでビルドは走る）。
    - **直さないもの（オーケストレーターの決め。Known limits）:** 同一性の欄とページ分けの形は、形の段では確かめられない（読める fixture がない）。最初の作成の後に合わなければ、issue が1つ、開いたまま残る → 番号と、手で閉じる案内を、はっきり出して止まる。形の段は、確かめられなかったものを、固定の文で出す。期限が来た write が、後から効きうる → その run は成功にせず、番号と、画面で確かめる案内を出す（照らし直しの仕組みは足さない）。
    - **直しは、新しいワーカーに頼んだ**（`ad4762fa11ab3e116`。依頼文 `.git/orch-notes/briefs/M4-P2b-rev1.md`。元の作者 `a5e7f9dea23479df4` は文脈が 36 万。その worktree は、clean で push 済みを確かめて消した）。直しの後、Codex の2回目（F-1〜F-8 が閉じたか）。その後、オーケストレーターが差分で確かめる。**PR #92（手順書）は、その後に合わせ直す**（`run.sh` の振る舞いで変わった所の一覧を、直しの報告に求めた）。
  - **PR #91 の直しが届いた（2026-12-16 の 11:52）: head `f9066e5`**（新しいコミット3つ。署名あり。CI は成功。main との差は 23 ファイル、+7899/−4）。新しいワーカー `ad4762fa11ab3e116`（worktree `.claude/worktrees/agent-ad4762fa11ab3e116`。残す）。報告の要点、`run.sh` のいまの振る舞い（P4 の材料）、芯に足したもの（`RecordNote` と3つの note）は `.git/orch-notes/M4-P2b-codex-1.md` の末尾。作者の2つの問いは、そのままでよい。**Codex の2回目を出した（`a96787c2401978b4b`）。** その後は、オーケストレーターが差分で確かめる。
  - **PR #91 の Codex の2回目（2026-12-16 の 12:01）: revise first だが、must-fix 5、should-fix 4、nit 3 で、どれも狭い**（1回目の F1、F2、F3、F7 と、G の6件は closed）。1件ずつと扱いは `.git/orch-notes/M4-P2b-codex-2.md`: 掃き出しの直前に、取り消しをもう一度見る。起動したプロセスは、initialize の前に登録する。遅れた作成の案内は、印で探す形に（ラベルのない PR も）。答えのない要求を、期限切れと同じに扱う。期限は、答えを受け取る時点で当てる。ほか、終了コード、追加の段、server の封筒、承認の文。同じワーカー（`ad4762fa11ab3e116`）に頼んだ。**3回目の Codex は出さない。オーケストレーターが差分で確かめる。** Codex が挙げた、最初の本物の run で見える文（3つの場面）は、同じファイルの末尾（P4 に渡す）。
  - **PR #92（手順書）の合わせ直しを、同じ作者（`afe534314068f0e36`）に頼んだ（11:52）:** PR #91 のいまの振る舞い（端末の条件、`--resolve-only` が実際に行うこと、全部のモードで読むだけの段が先、確かめられないものの表示、期限、Ctrl-C、追加の段の条件と記録、終了コード）、`docs/host-protocol-probe.md` §4.7 の注、最初の本物の run で起きそうなことの表、時間と承認の数え直し。ユーザーに聞くこと（#45／#46 の定義、slapex の試しの token、未測定の host の回）は、両方の案を書いたままにして、印を付けておく。
  - **P4 が届いた（2026-12-16 の 10:47）: PR #92**（draft。ブランチ `m4-manual-steps`。先頭 `0715a0a`。コミット2つ。署名あり。CI は成功。`docs/manual-test.md` に §7（回の前の用意と S1〜S3）、§8（`run.sh` の使い方）、§9（slapex）。誰も実行していない下書き）。作者の報告の要点、**ユーザーが回の前に用意するものの一覧（U1〜U8）**、見込みの時間と承認の数、メモと `run.sh` の食い違い、**ユーザーに聞くこと4つ**（#45／#46 の定義、slapex の試しの token、未測定の host の回、#59 の形）は `.git/orch-notes/M4-P4-report-1.md`。**PR #91 の直しが済んでから、合わせ直して、Codex に1回。** `docs/host-protocol-probe.md` §4.7 への、Codex の任意の一歩の追記も、P4 に入れる（オーケストレーターの決め）。K6 は、依頼文のとおり、特定できる直しだけを P4 で行った（前に「ユーザーが挙げたら」と書いた所は、メモ §0.7 の K6 の行のとおりに読み替える）。
  - **この後:** P2b が届いたら、Codex のレビュー（走らせられないコードなので、読んで確かめる比重が大きい）。P4（手順書。P2b の `run.sh` のフラグの一覧の後。K6、K10、#34、S1 の最初の読むだけの段、未解決の決着の手順を含む）。運用コマンドの SIGPIPE と `--root` の案内の候補は、P4 と並行の小さな PR にするかを、P2b の後に決める。その後、立ち会いの回 S2、S1 をユーザーにお願いする（その前に、ユーザーが #53〜#56 を行う）。
- **メモに足す注（オーケストレーター。まだ。小さな文書の PR にまとめる）:** `init`（§2.2 の開き方、§2.1 の終了コード、守る範囲、SIGPIPE と `--root` の候補）。E2E（作成の決まりと未解決の決着、守る相手と害の上限、S1 の最初の「読むだけで形を照らす段」）。PR #89 の形が固まってから書く。

### 中断したときの状態（2026-12-10。記録として残す）

- 中断の指示（ユーザーの言葉）: 「しかかりのものはやりきって、区切りのよいところで止める。クレジットリセットが入る週明け月曜日に、私にレジューム是非の確認をとって」。月曜の確認の予定（アプリの予定のタスクと、セッションの中の予定）は、役目を終えた。
- **M3 は完了。M4 は、設計メモ（PR #85）と `CLAUDE.md` の例外（PR #86）が main に入り、実装の第1波の途中。** main の先頭は、PR #86 の merge（`f83e9fb`）と、`progress.md` だけのコミット。main の CI は成功。
- **PR #87（P5。head `6188b36`）: レビューと確かめが済み、merge を聞いたが、答えの前に中断になった。** 再開したら、最初に merge を聞き直す（head と CI を読み直してから）。
- **PR #88（P1。head `0dce7e1`）: 同じく、merge を聞いたが、答えの前に中断になった。** 聞くときに言うこと: メモ §2.2 のとおりには書けなかった（別の確かめ方に替えた）。「外に書かない」は、実行の最中に誰も動かさない場合。merge の後、メモに注を足す。
- **PR #89（P2a）: 1回目の指摘の直しが届いた（2026-12-10 の 11:03）。head `91f9b5a`**（新しいコミット4つ。署名あり。CI は成功。base から 41 ファイル、+9405。worktree は clean）。作者の報告の要点、狭めた後の公開の入口の一覧（P2b の依頼文の材料）、作者が判断を求めた3点は、`.git/orch-notes/M4-P2a-codex-1.md` の末尾。**オーケストレーターは、まだ差分を読んでいない。Codex の2回目も、まだ（再開の後）。**
- 残してある worktree: `agent-a478fd45ea29e203a`（P5）、`agent-acabb25ae3a797916`（P1）、`agent-a951c2179117ff9b4`（P2a）、前からの `agent-a06ae2f334eb18575`、`agent-a7716843ab9ebb7a2`。どれも、消さない。
- **再開の後の順:** (1) PR #87 と #88 の merge を聞く → merge、main の CI。(2) PR #89 の直しを確かめ、Codex の2回目 → 最後の狭い直し → merge を聞く。(3) メモへの注（オーケストレーター。小さな文書の PR: §2.1／§2.2 の `init` の食い違い、守る範囲、終了コード、S1 の最初の「読むだけで形を照らす段」）。(4) 第2波: P2b（依頼文は、PR #89 の本文の入口の一覧を見て書く）、P4（手順書）。(5) 運用コマンドの SIGPIPE と `--root` の案内の候補を、扱うか決める。(6) 立ち会いの回 S2、S1 を、ユーザーにお願いする。
- **片づけ（2026-12-10 の 10:51。ユーザーの指示「明確に不要な物はクリーンナップして。89 のワーカーに関しては走り切らせて」）:** サイドバーの「バックグラウンドタスク」に、12 時間〜2 日前からの行が残っていた。正体は、Codex のレビューの中継役（M3 の P10、P7a の2回、P7b、P8）が起動した、待機のシェルのループ 5 つ（結果が出るまで sleep を繰り返す。条件を満たせずに回り続けていた）。**中継役の agent を `TaskStop` で止めると、子のループも止まり、中継役は起こされない**（5 つとも止めた）。あわせて、Codex のプラグインの常駐プロセス（`app-server-broker.mjs` と `codex app-server`。cwd ごとに1組）が 10 組残っていたので、全部に `SIGTERM` を送って止めた（7 組は、消した worktree のもの。残りの3組（main、P2a の worktree、PR #71 の作者の worktree）も、中断の間は要らない。次の Codex のレビューのときに、プラグインが自分で起動する）。孤児は残っていない。ChatGPT のデスクトップアプリの側の Codex のプロセスには、触っていない。**動いているのは、PR #89 のワーカー（`a951c2179117ff9b4`）だけ。**
  - **これからの決まり:** 中継役の報告を受け取って記録したら、その中継役を `TaskStop` で止める。worktree を消すときと、中断のときは、broker も見る。「何が動いているか」は、`ListAgents` だけでなく `ps` でも確かめる（memory `codex-relay-leftovers.md`）。今日の中継役（P5 の1回、P1 の2回、P2a の1回）は、待機のループを残していない（`ps` で、このセッションの子がないことを見た）。
- **月曜の確認の予定（2つ入れた）:** (1) アプリの予定のタスク `mcp-repo-relay-resume-check`（1回きり。2026-12-14 の 09:03。新しいセッションが、ユーザーに、再開してよいかを聞くだけ。作業はしない。アプリが閉じていれば、次に開いたときに走る）。(2) このセッションの中の1回きりの予定（`d3b273d0`。同じ日の 09:07。このセッションが生きていれば、ここで AskUserQuestion を出す。セッションが終わると消える）。**どちらが出ても、再開の答えが出るまで、何も始めない。**


- **最終の main での確かめ（2026-12-09 の 23:37）:** `scripts/dev.sh check` は exit 0（lint 0 件。linux と darwin）、`scripts/test-darwin.sh --race` は 15 パッケージが通った。stub の `op` の記録はない。対象は、PR #81 の merge（`8197474`）と同じコード。
- **PR #81 の merge の後の main の CI（run 48324809529）は、1回目が失敗し、再実行（2回目）は成功した。** 落ちたのは `internal/upstream` の `TestOwnerSceneGLateHook`（M2 の、持ち主の確認の場面 G' のテスト。M3 は変えていない）: 断りの理由が、求めた `reuse_port`／`other_listener` でなく `changed` だった。確認は断っていた（ログで見た。あの実行は、届いた数の確かめまで進んでいない。届かないことは、`Dial` のコードから言える）。調査（`.git/orch-notes/M2-owner-scene-g-flake.md`）: Linux の確認は `/proc/self/net/tcp` を何回かに分けて読み、相手の listener が読みの途中で閉じると、子の行が抜けて `changed` になりうる。テストの相手が、確認の最中に閉じうる形だった。**PR #83 で、テストを直した**（相手の `Close` が listener も閉じる。このテストを直列に。受け入れる理由と、安全の側の確かめは変えない）。**製品のコードは変えない**（オーケストレーターの決め。Codex も同じ見方。理由はログのための分類で、断る道は同じ。読み直す形は、正しい断りを捨てる危険がある）。メモ §3.2.2 と §8.3 に注（実測と推測を分けて。CI の失敗そのものは再現できていない）。

### ユーザーの答え（2026-12-10。AskUserQuestion。4つとも）

1. **PR #83 は merge する。**
2. **M4 は、設計メモから始める**（M1〜M3 と同じ進め方。メモの中で、E2E を、いつ、誰が、どの単位の確認で流すかと、M3 の後に残した候補のどれを M4 で扱うかを、判断点として整理して聞く。メモの作成では、本物の `op` も E2E リポジトリも使わない）。
3. **手で行う確かめ（M2 の #42〜#44、M3 の #53〜#56）は、M4 と並行で、ユーザーの都合のよいときに。** M4 は待たない。結果（手順が動かなかった所、期待と違った出力）を聞いたら、小さな PR で直す。
4. **署名（`git-secure-enclave-sign`）は、承認が出ない。** → `CLAUDE.md` の「コミットは 1Password 経由の SSH 署名。…プロセスごとに、最初の署名で承認ダイアログ…」の段と、README §14.2 の表の「コミットの署名」の行を直す文面を、ユーザーに提案する（`CLAUDE.md` の変更は、ユーザーの承認が要る。オーケストレーターが、承認された文面を入れる）。`signing-warmup` は、もう要らない（hook はユーザーの設定。こちらでは変えない）。署名が失敗したときの決まり（やり直さない、外さない、staged のまま報告して待つ）は、そのまま残す。

### M3 の PR（全部 merge 済み。経過は、PR の本文と、レビューの記録のコメント、`.git/orch-notes/M3-*-codex-1.md`、この `progress.md` の git の履歴）

| P | PR | 中身 | レビュー | オーケストレーターの決め（主なもの） |
|---|---|---|---|---|
| P1 | #73 | PATH の補完（`internal/procenv`、cli の入口） | Codex 1回 | 足すものがなければ、ない PATH は、ないまま |
| P2 | #76 | state の記録の口（`meta.json`、`leftovers`、`OpenPrivate`、`ProbeLock`） | 2回 | 記録は、encode し直したバイト列と完全に同じときだけ使う。同じ UID の敵対的な差し替えへの仕組みは足さない |
| P3 | #75 | hub の idle での終了 | 2回 | `claimIdle` は鍵の中で時計を読む。idle 以外が勝ったら、claim だけが立てた `draining` を戻す |
| P4 | #74 | upstream の起動直後の口（`OnSpawn`）と、偽の Docker／偽の upstream | 2回 | `StageRecord` の文言は固定。テストは、回収した後の pid や group に signal を送らない |
| P5a | #77 | hub が記録を書き、前の hub の残りを WARN で知らせる | 2回 | 結びつけに、`hub.lock` の型と持ち主の確かめを足す |
| P10 | #78 | hub の stop の口（`POST /_relay/stop`） | 2回（直しは新しいワーカー） | 本文は `key` がちょうど1つ。stop のパスの debug のログのメソッドは固定の語。`MaxStopBody` は公開しない |
| P7a | #79 | `ps`、`logs`、`doctor`、4つの運用コマンドの振り分け | 2回（直しは新しいワーカー） | `ps` の `SERVER` は記録から（D98。メモと違う）。`doctor` の fallback の socket の確かめのために `state.(*Dir).CheckFallbackSocket`、`docker ps` のために `upstream.DockerPS` を足す。同じ UID の、形を偽る hub への備えは足さない |
| P7b | #80 | `stop` コマンドの本体 | 2回 | 期限は、各段階で1回だけ作り、期限の後の観測から、送信にも成功にも進まない |
| P9 | #82 | 完了条件のテスト（idle、kill -9、relay の hub への stop） | 2回 | kill -9 は、テストの hub の役が、合図のファイルで自分に SIGKILL を送る形（メモ §11.1 の、テストが pid に送る形は取らない）。共有の helper は変えない |
| P8 | #81 | README、手順書、設計メモ | 2回（文書をコードと照らす） | 手順書の #53〜#56 は偽の upstream で、いま手で行える。#57〜#60 は M4。手で行う kill -9 は、2回の照らしの後でだけ |

- どの PR も、merge の後に、main の中身が PR の head（か、合わせて確かめた tree）と、`progress.md` を除いて同じことを確かめた。P1〜P4 と、#78＋#79 は、合わせた状態でも `check` と macOS の `--race` を流した。
- 製品の誤りは、完了条件のテスト（P9）では見つからなかった。CI の失敗は1回（P9。テストが `doctor` に渡す PATH がシステムのフォルダを含み、CI のランナーの `/usr/bin/docker` を見つけた。テストの側を直した）。
- 役目を終えた worktree と手元のブランチは、全部消した（§2.3）。

### M4 の進め方（決まったこと）と、まだ聞いていないこと

**M4 の設計メモが届いた（2026-12-10）: PR #85（draft。ブランチ `m4-design-memo`。先頭 `5b03a7b`。`docs/design/m4-github-e2e.md` の新規 738 行だけ。作者 `a0192a2b3b1379185`、worktree `.claude/worktrees/agent-a0192a2b3b1379185`。作者の文脈は 29 万ほどで、直しが大きければ新しいワーカーに頼む）。** オーケストレーターが §0.7、§1、§3、§10〜§13 を読んだ。Codex の1回を出した（`acaeb3006b513486f`。07:46）。PR の CI は、レビューを出した時点では走っている途中（文書だけ）。
- メモの骨組み: 実行の分類 (A) ワーカー／(B) 確認つきの Mac の実行／(C) ユーザーだけ。立ち会いの回 S1（1Password と E2E）、S2（Docker の前提。`op` なし）、S3（host と slapex。ユーザーだけ）。実装の PR は P1（`init` とプリセット）、P2（E2E のハーネスと `scripts/manual/e2e/run.sh`）、P3（`doctor --start`）、P4（手順書）、P5（M3 の後の候補の小さな直し）、P6（S1 と S2 の結果しだい）、P7（README）。
- **ユーザーに聞く判断点 J1〜J11**（メモ §12。推奨つき）: J1 本物のコンテナと外向き（1a〜1d）、J2 E2E を起動するのはだれか（推奨: ユーザーが `run.sh` を実行）、J3 門（推奨: build tag + 環境変数 + 専用のスクリプト）、J4 完了の言い方（推奨: ワーカーの側とユーザーの側を分け、slapex へのコミットは M5 の後。**マイルストーンの範囲の変更**）、J5 `op://` の参照の置き場所（推奨: リポジトリの外のファイル）、J6 本物の server の exec（推奨: image の中で、外向きなしで）、J7 PAT の権限の確かめ方（推奨: 403 を記録して続ける）、J8 Linux の列（推奨: 行わない）、J9 v2.3.x の patch、J10 `doctor --start`（推奨: upstream だけ。secret は解決しない）、J11 `init` の範囲。
- **オーケストレーターの決め（メモ §12.3）:** M3 の後の候補は、作者の提案のとおり（K1 と K4 は落とす、K2 と K5 は送る、K3 と K7 は P5 で直す、K6 はユーザーが使いにくい所を挙げたら P4 で）。`scripts/manual/e2e/` は P2 が持つ。
- **Codex の1回目（2026-12-10）: revise first**（must-fix 7、should-fix 6、nit 3）。指摘の1件ずつと、オーケストレーターの扱いは `.git/orch-notes/M4-memo-codex-1.md`（全部直す）。主なもの: 除外 tool の試しが本物の PR を merge しうる引数。掃き出しと write の対象の見分けが足りない。ラベルと close が失敗の道で守られない。後始末の `stop`／`logs` が `--root` を省いている。「本物の `op`」は `Resolve` では見分けられない。`doctor --start` が死んだ後の回収の契約がない（J10 を作り直す。T3 = M4 では作らない、も推奨の候補）。記録の伏せ方を通らない出力。PR の CI（`5b03a7b`）は成功。
- **直しは、新しいワーカーに頼んだ**（`a46b8d480d331a717`。07:58。依頼文 `.git/orch-notes/briefs/M4-memo-rev1.md`。元の作者は文脈が 29 万で、直しが大きいため。元の作者の worktree は、clean で push 済みを確かめて消した）。コミットは2つ（E2E の安全、残り）。報告に、指摘ごとの対応の表を求めた。
- **直しの1回目が届いた（2026-12-10）: head `5baceff`**（コミット `c2cfde2` と `5baceff`。メモは 916 行。CI は成功。判断点は J1〜J13 に。J10 は推奨なし（T1 = 回収つきは、M3 の PR 1本ほどか、それより大きい手間）。指摘のうち3つは事実が違い、正しい形で書かれた: `ps` は repo を要らない、`StopBudget` は公開、記録が持つのはコンテナの名前）。オーケストレーターが §12 を読んだ。
- **Codex の2回目（2026-12-10）: また revise first**（must-fix 8、should-fix 5、nit 2。1回目の M1、M4、M5 は閉じた。M2、M3、M6、M7 は一部が残る）。1件ずつと扱いは `.git/orch-notes/M4-memo-codex-2.md`（全部直す。原則: 仕組みを足さず、守りの側に倒して単純に。メモは不変条件を言い切り、細部は実装の PR に任せる）。主なもの: 掃き出しは、手元の記録の印と完全に同じものだけを閉じる。回収の完了を、ラベル、closed、pending の review の読み直しで言う。権限を足すのは、根拠のある 403 だけ。**#57 と #58 は、E2E のスクリプトから外し、使い捨ての git の repo で、手順書の手順として S1 の中で行う（オーケストレーターの決め）。** T1 の exec の「見分けられない」の終わり。記録に外の文字列を入れない。#38 の順。参照のファイルの検査。
- **直しの2回目が届き、確かめた（2026-12-10 の 08:59）: PR #85 の head は `7df1efa`**（コミット5つ。署名あり。メモは 962 行。CI は成功）。同じワーカー（`a46b8d480d331a717`。worktree `.claude/worktrees/agent-a46b8d480d331a717`。残す）が直した。オーケストレーターが、対応の表と、§3.4〜§3.10、§11、§12 の頭を読んで確かめた（`.git/orch-notes/M4-memo-codex-2.md` の末尾）。3回目の Codex は出さない。PR に、レビューの記録のコメントを残した。
- **いまの形:** 判断点は J1〜J13（メモ §12 の頭に一覧）。立ち会いの回は S1（1Password と E2E。#57 と #58 は、E2E の後に、使い捨ての git の repo で）、S2（Docker の前提）、S3（host と slapex。ユーザーだけ）。実装の PR は P1（`init` とプリセット）、P2a（対象の固定と回収。偽物で確かめる）、P2b（呼ぶ順と `scripts/manual/e2e/run.sh`）、P3（`doctor` の起動試験。J10 が T1 か T2 のときだけ）、P4（手順書）、P5（M3 の後の候補の小さな直し）、P6（回の結果しだい）、P7（README）。J1 の推奨を採ると、`CLAUDE.md` に、立ち会いの回の例外の文が要る（オーケストレーターが文面を提案し、ユーザーの承認を得て入れる。P4 と S1 は、その後）。
- **ユーザーの決定（2026-12-10。AskUserQuestion を2回。13 件とも、推奨どおり）:**
  - **J2: ユーザー本人が実行する**（立ち会いの回に、自分の端末で、専用のスクリプトと手順書のコマンドを。実行が確認になる。エージェントは、準備、記録の読み取り、文書への反映だけ）。
  - **J1: 立ち会いの回に限り、本物の github-mcp-server のコンテナを、外向きの通信を止めずに動かしてよい。** E2E は E2E 用の PAT で。ダミーの token で本物の image を動かす予定だった手順（#29〜#31、#57、#58 は S1、#59 は S3）も、E2E 用の PAT に替える。`golang` だけの手順は、手順書のまま（S2）。**`CLAUDE.md` に、例外の文が要る（文面を提案して、承認を得てから入れる。まだ）。**
  - **J4: 完了は、エージェントの側とユーザーの側を分けて記録する。slapex は、コミットしない設定で試すまで（slapex へのコミットは M5 の後）。各 host からは read だけ。**（マイルストーンの範囲の変更。README §12 の完了条件を直す）
  - **J10: `doctor` の起動試験は、M4 では作らない**（オーケストレーターの推奨。メモは推奨なしだった。マイルストーンの範囲の変更: D79 が M4 に送ったものを、M4 の後（M5 の前後か v2）に、あらためて決める）。P3 はなくなる。
  - **残りの 9 件は、全部、推奨どおり:** J3（build tag + 環境変数 + 専用のスクリプト。CI は変えない）、J5（参照は、リポジトリの外の、ユーザーが決めたファイル）、J6（本物の server の exec は、コンテナの中で、外向きを止めて。Linux だけ）、J7（403 を記録して続け、権限の 403 の組だけやり直す。4つの経路は通さない）、J8（Linux の port は測らない）、J9（security でなければ v2.3.0 のまま）、J11（`init` は host の設定を生成しない。placeholder は S1 の後）、J12（権限を足して通った組は合格。直せない 403、飛ばした行、部分の確かめは数えない）、J13（回収の記録は、印、番号、閉じたか、時刻、後始末の分類）。
- **PR #85（設計メモ）を merge した（2026-12-10。`13fb48b`。ユーザーの確認「merge する」）。** メモは `docs/design/m4-github-e2e.md`（1020 行。§12 の頭に決定の表。J10 = T3 に合わせて、P3 と起動試験の分岐を外してある）。main は、PR の先頭と、PR #84 の2行と `progress.md` を除いて同じ。ブランチと、作者と直し手の worktree は消した。merge の後の main の CI（run 48438292842。`13fb48b`）は、1回目で成功した（2026-12-10 の 09:22 に終わった）。
- **`CLAUDE.md` の例外の文: ユーザーが文面を承認した（2026-12-10。「この文面で足す」）。PR #86（draft。ブランチ `docs-claude-md-e2e-exception`。先頭 `85106a1`。`CLAUDE.md` に1行だけ。オーケストレーターが、worktree `.claude/worktrees/orch-claude-md-e2e` で作った）。** PR の CI は成功。ユーザーの確認（「merge する」）を得て、merge した（`f83e9fb`。2026-12-10 の 09:26）。main は、PR の先頭と、`progress.md` を除いて同じ。ブランチと worktree は消した。**P4（手順書）と S1 の前提の1つが、これでそろった。** merge の後の main の CI（run 48439729905。`f83e9fb`）は、1回目で成功した（2026-12-10 の 09:31 に終わった）。
- **第1波を起動した（09:19）。** 共通の決まり `.git/orch-notes/briefs/M4-impl-common.md`。
  - **P1** `init github` とプリセット: ワーカー `acabb25ae3a797916`、ブランチ `m4-init-github`、依頼文 `briefs/M4-P1.md`。
  - **P5** M3 の後の候補（K3、K7、K9）: ワーカー `a478fd45ea29e203a`、ブランチ `m4-m3-candidates`、依頼文 `briefs/M4-P5.md`。
  - **P2a** E2E の芯（tag のないファイルだけ。偽物で確かめる）: ワーカー `a951c2179117ff9b4`、ブランチ `m4-e2e-core`、依頼文 `briefs/M4-P2a.md`。**オーケストレーターの決め: P2a は `internal/preset` を import しない**（雛形のバイト列を引数で受ける。P1 と独立に main に入れられる。メモ §10.2 の「P1 の後」は、要らなくなる）。モックでないことの確かめの置き場所は、作者が相談してくる（`internal/testutil` は `_test.go` からしか import できない）。
- **P5 が届いた（2026-12-10 の 09:40）: PR #87**（draft。ブランチ `m4-m3-candidates`。先頭 `f31c589`。コミット1つ。署名あり。CI は成功。`internal/hub/server.go` と、そのテスト、`docs/design/m1-hub.md`（+21）と `m2-relay.md`（+32）の注。元の文の削除は 0）。オーケストレーターが、コードの差分を読んだ: 振り分けと debug のログが、同じ分類の関数（`hubPath`）を使う。メソッドは `methodWord`（net/http の9つの名前か `other`）。作者の3つの問いは、どれもそのままでよい（9つの名前のまま。stop を受けない hub の `/_relay/stop` は `unknown`。m1 の §6.2 に注を1つ足した）。Codex の1回目を出した（`a31768367d7e5f5c3`）。**作者の申し送り: README §12 の「M3 の後の候補」と、`m3-lifecycle.md` の §3.2、§15.3 が、K3 を未決と書いたまま → P7 で直す。** `scripts/test-darwin.sh` のパッケージは `./internal/hub` の形で渡す（`internal/hub` では見つからない。次の依頼文から直す）。
- **PR #87（P5）の Codex の1回目（2026-12-10 の 09:44）: merge after should fix**（must-fix なし。振り分けは前と同じ、ログに送り手の文字列は残らない、9つの名前のままでよい、と確かめられた）。1件ずつと扱いは `.git/orch-notes/M4-P5-codex-1.md`: テストが要求ごとのログの位置から待つ形に、足した注の言い方4か所、テストに2つ足す（小文字の `get`、stop を受けない hub の `/_relay/stop`）。同じ作者（`a478fd45ea29e203a`）が直した。**直しを確かめた（2026-12-10 の 09:54）: PR #87 の head は `6188b36`**（コミット2つ。署名あり。CI は成功。7点とも扱いのとおり。`server.go` は直しで変わっていない）。PR にレビューの記録のコメントを残した。**ユーザーに merge を聞いている。** merge の後: pull、差分の確かめ（PR の base は `13fb48b` なので、PR #86 の `CLAUDE.md` の1行と `progress.md` を除いて同じ、を見る）、ブランチと worktree の削除、main の CI。
- **P1 が届いた（2026-12-10 の 09:43）: PR #88**（draft。ブランチ `m4-init-github`。先頭 `978bd0a`。コミット1つ。署名あり。CI は成功。7 ファイル、+1544。`internal/preset`（`Names`、`Example`。雛形は README §5.2 と同じ中身）、`internal/ops/init.go`、`internal/cli/cli.go`）。Codex の1回目を出した（`a17956760e698870f`）。**メモとの食い違い（作者が報告）:** メモ §2.2 の「`os.Root` の中で `O_NOFOLLOW`」は、そのままでは書けなかった（`os.Root` は `O_NOFOLLOW` を渡しても root の中の symlink をたどる。darwin の `syscall` に `Openat` がない）。代わりに、`Root.Lstat` → 通常のファイルだけを非ブロッキングで開く → 開いた fd と `Lstat` を `os.SameFile` で照らす。契約（symlink は 1。確かめは開いた fd の上で）は保っている、との報告。Codex に、ここを重点に見てもらっている。認めるなら、メモ §2.2 に注を足す（P7 か、小さな直し）。作者の申し送り: README §8 が `init` を「まだ」と書いたまま、`internal/ops/doc.go` の「どのコマンドも見るだけ」、`FindRoot` の誤りの文の「use --root」（`init` と `doctor` に `--root` はない）→ P7 と、小さな直しの候補。
- **PR #88（P1）の Codex の1回目（2026-12-10 の 09:49）: revise first**（must-fix 4、should-fix 3、nit 1。雛形、`git` の使い方、出力、CLI の形は確かめられた）。1件ずつと扱いは `.git/orch-notes/M4-P1-codex-1.md`。**オーケストレーターの決め:** `init` が守る相手は、動かない状態と、協力する同時の `init`。同じユーザーの別のプロセスの、実行の最中の差し替えには、備えを足さない（D33 の線と同じ向き。そのときも、`os.Root` の外に出ない、上書きしない、置けていないのに 0 と言わない、は保つ）。`golang.org/x/sys` は直接 import しない（M2 の決めのとおり）。直すもの: 0 の前に、出すパスが置いたファイルを指すかを見直す。`os.Root` と `O_NOFOLLOW` の主張をテストで固定し、最終の名前は、できれば `syscall.O_NOFOLLOW` でパスから開く。「終了コード 1 は、何も変えていないときだけ」の不変条件から、全部の枝を導く。知らないプリセットの文を固定に。テストの穴。同じ作者（`acabb25ae3a797916`）に頼んだ。直しの後、Codex の2回目（動かないリポジトリの状態で、外に書く、上書きする、置けていないのに 0、を探す）。
- **新しい候補（M4 の中で、小さな PR にまとめるか、後に送るかを決める）: 運用コマンド（`ps`、`doctor`、`stop`、`logs`、`init`）は、閉じた出力の pipe で、D87 の終了コードでなく SIGPIPE で終わりうる**（SIGPIPE を受けるのは hub と relay だけ）。あわせて、`ops.FindRoot` の誤りの文が、`--root` のない `init` と `doctor` に `--root` を勧める。PR #88 では直さず、Known limits に書く。
- **メモ §2.2 への注（まだ）:** `os.Root` の中の `O_NOFOLLOW` は、そのままでは書けない（作者の報告。テストで固定してもらう）。PR #88 の結果が出たら、オーケストレーターが、メモに注を足す小さな直しを出す（P7 に入れてもよい）。
- **PR #88（P1）の直しが届いた（2026-12-10 の 10:03）: head `dd61c8e`**（コミット2つ。署名あり。CI は成功。`go.mod` は変わっていない）。作者の報告: `os.Root` は `O_NOFOLLOW` を渡しても root の中の symlink をたどる、を Linux と macOS のテスト（`TestRootOpenFollowsLinks`）で固定した（本当だった）。最終の名前は、`Lstat` の後に、パスで `syscall.O_NOFOLLOW|O_NONBLOCK` で開き、`SameFile` で照らす。0 の前に、出すパスを見直す。終了コードの不変条件を1つにまとめた。テストの穴は全部入れた。分かった限り: Linux では、消して作り直したフォルダが古い inode を引き継いで `SameFile` をすり抜けうる（同じユーザーの最中の差し替え = 備えない範囲。Known limits に）。**Codex の2回目を出した（`a91e5f7a9ffb069ae`。動かない状態で、外に書く、上書きする、置けていないのに 0、作った後に 1、止まる、を探す）。**
- **P2a が届いた（2026-12-10 の 10:03）: PR #89**（draft。ブランチ `m4-e2e-core`。先頭 `4b02fb4`。コミット2つ。署名あり。CI は成功。38 ファイル、+6624。`internal/e2e` の tag のないファイルだけ。`os/exec`、`internal/testutil`（本体から）、`internal/preset` の import はない。`procenv.CompleteDirs()` を足して、relay と共有）。**Codex の1回目を出した（`a45002f4afa463284`。E2E リポジトリを守る決まりとして、12 の問い）。** 作者の2つの問い: (1) 解決先がこのリポジトリのモックでないことの確かめは未実装（`internal/testutil` を本体から import できない）。案 (a) 解決先が作業ツリーの中なら止める（`CheckOutside`）、案 (b) P2b の tag つきの `_test.go` がモックのパスを渡す。→ オーケストレーターの見込み: (a) を P2a で入れ、(b) も P2b で（Codex の見方を読んでから決める）。(2) `tools/list` の fixture は記録でなく作りもの（v2.3.0 の答えの形は全部【推測】で、読むのは `answers.go` の1か所）。→ S1 の1回目で照らし、違えば P6。P2b の入口の一覧は、PR #89 の本文にある。
- **PR #88（P1）の Codex の2回目（2026-12-10）: revise first だが、must-fix は言い方の1件**（動かない状態では、外への書き込み、上書き、偽の 0、作った後の 1、待ちは、見つからなかった）。1件ずつと扱いは `.git/orch-notes/M4-P1-codex-2.md`。**オーケストレーターの決め (i) の言い方を直した:** 実行の最中の、同じユーザーの別のプロセスの差し替えには備えない。そのとき、`init` の書き込みは、**開いたフォルダからの相対**で行われる（フォルダがリポジトリの外へ動かされれば、一緒に動く）。上書きはしない。置けていないと気づけたら、0 を言わない。「外に書かない」と言い切るのは、動かない状態についてだけ。直すもの: 契約のコメントの言い方、確かめの失敗と気づいた差し替えを分ける文、テスト4つ。同じ作者に頼んだ（3回目の Codex は出さない。オーケストレーターが差分で確かめる）。**メモへの注は、オーケストレーターが足す**（§2.1 の終了コード: 一時のファイルかフォルダを作った後の断りは 2。§2.2: `os.Root` と `O_NOFOLLOW`。守る範囲。SIGPIPE と `--root` の案内の候補）。
- **PR #89（P2a）の Codex の1回目（2026-12-10 の 10:09）: revise first**（must-fix 8、should-fix 6、nit 2）。1件ずつと扱いは `.git/orch-notes/M4-P2a-codex-1.md`（全部直す）。主なもの: 汎用の呼び出しから、`merge_pull_request` や、守りを通らない作成を送れる（halt の後でも）→ **公開の入口を、表の行ごとの、型のある入口に狭める。merge は1回きりの probe の中だけ。門の失敗は、その session で永久。** 掃き出しが、別の base や head の `e2e` ラベルの PR を見落とす。`null` や知らない値の答えを「ない」「pending は 0」と読む。記録の読みが、後の `unrecovered` を忘れる。作成への誤りの答えを「作られなかった」の証拠にしている → 印で照らすまで未解決。自由な文から 404／403 を読んでいる → 固定の形だけ。rate limit の 403 は権限の 403 にしない。参照のファイルの場所の確かめを、フォルダの同一性で。**モックでないことの確かめ（作者の問い）の決め:** symlink を解決した先が作業ツリーの中なら止める + 2つの知られたスクリプトと `SameFile` なら止める（`internal/testutil` は import しない。定数のパスを `_test.go` が確かめる）。同じ作者（`a951c2179117ff9b4`）に頼んだ。直しの後、Codex の2回目（公開の入口から、決まりを破る呼び出しを組み立てられるか）。
- **P2b と S1 に入れること（P2a のレビューから）:** S1 の最初に、**write の前に、読むだけの呼び出しで、v2.3.0 の形を照らす段**（tool の一覧の全部と列挙、ない PR の 404 の形、merge の断りの文、同一性の欄、ページ分けの形）。合わなければ、write に進まない。P2b は、書いた TOML を読み直す。P2b の tag つきの `_test.go` でも、モックのパスとの照らしを足す。メモ §3、§11.1 への注も要る（オーケストレーター）。
- **PR #88（P1）の最後の直しを確かめた（2026-12-10 の 10:21）: head `0dce7e1`**（コミット3つ。署名あり。CI は成功。`go.mod`、文書、CI の workflow は変わっていない）。差分は扱いのとおり（`.git/orch-notes/M4-P1-codex-2.md` の末尾）。PR にレビューの記録のコメントを残した。**ユーザーに merge を聞いている（PR #87 と一緒に）。** merge の後: pull、差分の確かめ（PR の base は `13fb48b`）、ブランチと worktree の削除、main の CI、**メモへの注（オーケストレーター。小さな文書の PR。P2a の分とまとめる）**。
- **進め方（M3 と同じ）:** PR が届いたら、head と CI を読む → Codex の1回目（指摘を `.git/orch-notes/M4-P*-codex-1.md` に1件ずつ）→ 扱いを決めて、同じ作者に直しを頼む → 設計の水準なら2回目 → 最後の狭い直しは、オーケストレーターが差分で確かめる → ユーザーに merge を聞く。P2a は、E2E リポジトリを守る決まりそのものなので、2回読む前提。
- **第2波（まだ）:** P2b（tag のあるファイルと `scripts/manual/e2e/run.sh`。P1 と P2a の後。依頼文は、P2a の PR の本文の「入口の一覧」を見て書く）。P4（手順書。P2b のフラグの一覧と、`CLAUDE.md` の例外の後。K6、K10、#34 を含む）。その後、立ち会いの回 S2（Docker の前提）と S1（1Password と E2E）を、ユーザーにお願いする（手順と所要時間を添える）。

- 設計メモから始める（上の答えの 2）。依頼文は `.git/orch-notes/briefs/M4-memo.md`。メモの判断点として、ユーザーに聞くことになるもの（見込み）: E2E 用の PAT と、本物の `op` を呼ぶ確かめの流し方（README §14.4、D18、D19。本物の `op` を呼ぶ操作と、E2E リポジトリへの write は、毎回、確認が要る）。`doctor` の起動試験の形。`hub.log` の回転。`init` と GitHub プリセットの形。M3 の後の候補の扱い。
- **`CLAUDE.md` の署名の段の文面（2026-12-10）。** 案: 「- **コミットは SSH 署名（Secure Enclave の鍵。`git-secure-enclave-sign`）。** 署名に承認は出ないので、ユーザーが不在のときもコミットできる。署名が失敗したときは、やり直さず、署名を外さない（`--no-gpg-sign` などを使わない）。変更を staged のままにして、その時点の状態を報告して待つ。」 変わること: 「コミットは、ユーザーが在席しているときに行う」がなくなる（ワーカーは、ユーザーが不在でもコミットしてよくなる）。残すこと: 署名を外さない、失敗したら報告して待つ。合わせて直す所: README §14.2 の表の `op` の行の用途から「コミットの署名」を外す（`README.md` の 921 行目あたり）。`.claude/agents/relay-worker.md` の 43 行目は、いまの文のままで合っている。`signing-warmup` の hook は、ユーザーの設定（こちらでは変えない）。**ユーザーが承認した（2026-12-10。「この文面で作る」）。PR #84（ブランチ `docs-signing-wording`。先頭 `266974d`。draft。`CLAUDE.md` の1行と README §14.2 の1行。オーケストレーターが、自分の worktree `.claude/worktrees/orch-signing-wording` で作った）。PR の CI は成功。ユーザーの確認（「merge する」）を得て、merge した（`cf9ebb1`。2026-12-10 の 07:31）。main は PR の先頭と、`progress.md` を除いて同じ。ブランチと worktree は消した。merge の後の main の CI（run 48421050391。`cf9ebb1`）は、1回目で成功した（2026-12-10 の 07:39 に終わった）。**

### M3 の後の候補（README §12 の M4 にも、未決として書いてある）

- `internal/state` の error の鎖に、記録から読んだパスが残る性質（M2 から。運用コマンドと hub は、固定の分類だけを出している）。
- 共有の Docker の実行（`dockerCLI.run`、`processGroup.signal`）が、leader を回収した後に、その process group に signal を送りうる隙間（M1 から。`doctor` の `docker ps` も通る）。
- 知らないパスと `/mcp` の debug のログが、送り手のメソッドとパスをそのまま写す（stop のパスだけ、固定の語にした）。
- health と、stop の 202 の答えの、欄の名前の大文字小文字と、重なった欄（同じ UID の、形を偽る hub への備えは、足さないと決めた。D33）。
- **M2 からの、共有のテストの helper の、失敗の道の signal**（`relay_test.go` の `startRelayCmd` の後片づけが、Wait の後に Kill を送る。`relayFixture.stopHubs` の SIGTERM。`fakedocker.New` の後片づけ。偽の Docker の `rm -f` の T20 の隙間）。
- op のモックに、子の終わりを見る口（PR #71 の限界）。host の確認のスクリプトの改善。`docs/design/m1-hub.md` の 413 の注。m1／m2 のメモに残る、M3 を未来形で書いた所。
- 手順書 §6 の helper（`killhub`、`hubcheck`、`send`、`lockstate`、`cleanup`）は、構文だけ確かめた下書き（`lsof -Fin`、`/usr/bin/perl` の `JSON::PP`、`curl -w` の出力の形は、確かめていない。違えば、照らしが通らず、何もしない側に倒れる）。

### 2.1 ユーザーの答え（2026-12-07。AskUserQuestion）

1. **`CLAUDE.md` の直しは、4つとも入れる:** 偽の `git` の決まり、relay にも hub の決まりを当てる、「素通し」の言い方、MCP host を起動しない決まり（と、レイアウトに `scripts/manual/`）。文面は、聞いたときに見せたもの。
2. **M3 は、設計メモから始める**（M1、M2 と同じ進め方）。
3. **後回しにした小さな作業は、① と ② を並行で進める**（① 秒数で合否が決まるテスト4本を関門に替える。② 設計メモに「Q6 で README に入れた」の印を添える）。③（host の確認のスクリプトの案内の改善）は、M4 の前に回す。

### 2.2 M3 の前の作業（どれも済み。動いているものは、ない）

| 作業 | ブランチ／PR | 担当 | 依頼文（`.git/orch-notes/briefs/`） | 次 |
|---|---|---|---|---|
| `CLAUDE.md` の直し | **PR #68。merge 済み**（`efa34e4`。ユーザーが承認した4点の文面どおり。`CLAUDE.md` だけ） | オーケストレーター | — | 済み。worktree と手元のブランチ、remote のブランチは消した |
| M3 の設計メモ | **PR #70。merge 済み**（`134656a`。2026-12-08） | 1回目と2回目は `a9be88d8894457ec3`、骨子は `a74668f5f4326ae31`、書き直しからは `a21a277007884835b`（worktree は消した） | `M3-memo.md`、`M3-memo-r3.md`、`M3-memo-r3-stage2.md` | 済み。実装は、上の「いまここ」の表 |
| テスト4本を関門に | **PR #71。merge 済み**（`422f3ad`。2026-12-08） | `a7716843ab9ebb7a2`（Opus／高） | `gate-tests.md` | 済み。残る限界（`op` を待たずに戻る製品を、テストが見つけられない。モックに口が要る）は、§4 の候補 |
| メモに Q6 の印 | **PR #69。merge 済み**（`5f184ec`。2026-12-08。`docs/design/m2-relay.md` だけ） | ワーカー（worktree `agent-afbcbb93068f93e9f`） | — | 済み |

- M3 の設計メモの依頼文に入れたもの: README §12 の M3 の全部、§4 の「M3 で決める」「M3 のレビューの候補」、M1 と M2 のメモの M3 への申し送り。**判断点は、選択肢、引き換え、推奨と理由の形で、1つの節にまとめさせる。** 本物の Docker、`op`、host を使う実測は、手順を書かせるだけ（実行させない）。

### 2.3 残っている worktree（2026-12-09）

M3 のワーカーの worktree と手元のブランチは、全部消した（どれも、変更がなく、head が main に入っていることを確かめてから）。残っているのは、M2 のころの2つだけ。

| 残っている worktree | ブランチ | ワーカー | 扱い |
|---|---|---|---|
| `.claude/worktrees/agent-a06ae2f334eb18575` | `m2-host-probe-cursor-redo`（merge 済み） | host の確認のスクリプトの作者 | 続きの PR（スクリプトの改善）を頼むなら再開する。頼まないと決めたら消す |
| `.claude/worktrees/agent-a7716843ab9ebb7a2` | `m2-gate-tests`（merge 済み） | PR #71 の作者 | op のモックの口の続きを頼むなら再開する。頼まないと決めたら消す |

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

**M3 で決め、実装したこと（済み。設計メモ `docs/design/m3-lifecycle.md` の §8、§4〜§7、§9.3 と、README §10 の D76〜D98。下の3項目は、M3 の前の問いの形のまま残してある。答え: PATH は cli の入口で、子に渡す環境だけを組み立てる（D92）。残った upstream は、消さずに知らせる（D76）。`hub.pid` は作らず、`meta.json` と `leftovers` を作る（D95）。`RespawnsPath` を足した）**

- PATH の補完の実装の形（自身の環境を書き換えるか、子プロセスに渡す環境だけを組み立てるか。relay と hub のどちらが補うか）。補うフォルダはテストで差し替えられる形にする（D20）。いまの relay と hub は、PATH の空の要素と相対の要素を除くだけ。
- idle での hub の終了、`ps`、`stop`、`logs`、`doctor`、異常な終了の後に残った upstream（key の label）の掃除（README §12 の M3）。`stop`、掃除、`doctor` は `hub.lock` を消さない。`hub.pid`、`meta.json` を作るか。
- `state` に、`respawns` のパスを返す関数を足すか（いまは、relay の側にも名前を持っている）。

**M3 のレビューの候補だったもの（M2 で、直さずに残した限界）。結果: state dir の中のファイルの読み方は、M3 で直した（`state.OpenPrivate`。メモ §9.2。PR #76）。中継の3点と、ready の直後に終わった hub は、M3 では扱わないと決めた（メモ §9.1 に、1つずつ理由）。下は、M3 の前の形のまま**

- 中継: 起動の失敗のとき、reader が先に読んだ1行に error が返らない。4xx の batch に、別の POST の id が混ざると、その id に答えが2回返りうる。host が stdout を読まないまま signal が来ると、`DELETE` が送られない（直すなら `(*loop).stop` の順番）。
- state dir の中のファイル（`hub.log`、`respawns`、`start-failed`、`socket-path`）が FIFO などのとき、読み取りが止まる（待たずに開き、通常のファイルであることを確かめる形に、そろえる）。
- ready の直後に終わった hub は、起動の失敗として扱われる（Q4 の動き）。

**M3 の前後で扱う候補だったもの（小さな作業）。残りは、§2 の「M3 の後の候補」と「M4 の前に、ユーザーに聞くこと」に移した**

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

- **2026-12-22 にユーザーが変えたこと（下の箇条より、こちらが優先）:**
  - **advisor は使わない**（廃止になる見通しのため。Claude Code の文書では、2027-01-05（UTC）に止まる）。取りまとめも、ワーカーも、`advisor` のツールが見えていても呼ばない。ワーカーへの依頼文に、その1行を書く（ワーカーの定義の行が main に入るまで）。ユーザー設定の `advisorModel`（全プロジェクトに効く）は、ユーザーの確認を得て外した（2026-12-22）。
  - **ワーカーのモデルは Opus 5.6。** ワーカーの定義（`.claude/agents/relay-worker.md`）の `model` を `claude-opus-5-6` に固定する PR を出した（下の §2 の箇条）。`relay-worker` を起動するとき、Agent ツールの `model` は付けない（付けると、定義より優先される。別名 `opus` の指す先は Claude Code の版で変わる）。2026-12-22 の試しでは、別名 `opus` で起動したエージェントは `claude-opus-5-6` で動いた（記録の `"model"` で確かめた）。2026-12-16 までのワーカーは `claude-opus-5-5`。
  - **止まっているワーカー（5.5）を再開すると、5.5 のまま続く見込み。** PR #91 と #92 の続きは、新しいワーカー（5.6）に、同じ依頼文と指摘のファイルで頼む（オーケストレーターの解釈。ユーザーに伝えた）。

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

### 5.5 M3 で分かった進め方のこつ

- **実装の PR を、依存の順の波に分ける**（触るファイルが重ならないものを並べる。同じ package にテストを足す2本は、2本目の merge の前に、合わせた状態で `check` と macOS の `--race` を流す）。
- **Codex への依頼文には、`-` で始まる語とバッククォートを書かない**（補助のスクリプトが、オプションとして読む）。転送役が、時間の上限で先に戻ることがある。依頼文に「裏に回ったら、終わりを待ってから、1回だけ戻す」と書く。戻りが空なら、転送役の裏のコマンドの出力のファイルを読む。
- **Codex の指摘の全文は、オーケストレーターの文脈にしかない。** 受け取ったら、項目ごとに、場所、何が起きるか、直す形を、`.git/orch-notes/<PR>-codex-N.md` に書き出し、作者には、そのファイルを指す（1行の要約だけを渡さない）。
- **指摘は、「直すもの」と「直さず、Known limits に書くもの」に分ける。** 線は、(a) 利用者に見える誤りと、その PR が入れた後戻りは直す、(b) 同じ UID の、形を偽る相手への備えは足さない（D33）、(c) 共有の部品の作り替えは、その PR でしない（後の候補に書く）。
- **レビューを出す前か、遅くとも直しを頼む前に、その head の CI の結果を読む**（P9 で、test が失敗していたのに、実行中のまま次に進んだ）。**出力の全体を比べるテストは、PATH の探し先など、環境に依る行を、決めた環境で作る。**
- **テストは、回収した後の pid や process group、ファイルから読んだ pid に、signal を送らない。** 子は、signal の後に回収する。残った子は、子の側の口（stop のファイルなど）で終わらせる。kill -9 の場面は、テストの役が、合図で自分に送る。何度も差し戻しになったので、依頼文に最初から書く。
- **作者の文脈が 30 万を超えたら、直しは新しいワーカーに頼む**（作者の worktree を、変更がないことを確かめて消し、新しいワーカーが、push 済みのブランチから始める）。直しが小さく、圧縮の直後なら、同じ作者でよい。大きな直しは、checklist のファイルを作らせ、まとまりごとに push させる。
- **main への `progress.md` の push は、実行中の main の CI を取り消す。** merge の後は、main の CI の結果を読んでから push する。
- **時刻は、`date` を `now.txt` に書いてから、そこから入れる。** 「ごろ」の時刻を手で書かない。
- **署名の鍵が変わった（2026-12-08）。** ECDSA の鍵でも、`git log -1 --show-signature` が Good なら進める。承認の出方は、まだ聞けていない。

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
