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
| M4（GitHub プリセットと E2E） | **完了（2026-12-24。ユーザーの「merge する」= PR #104 の merge。README の Status と §12、D111〜D121）。** 残して閉じたもの: #59 = 未測定、#42〜#44 = 未実施（D112）。移行の後へ送ったもの: D108。M5 の前の宿題は README §12 の M5 の「配布の前に」。（以下は経過。） 設計メモ（PR #85。`docs/design/m4-github-e2e.md`。ユーザーの決定 J1〜J13 は 2026-12-10）、第1波（PR #87 = M3 の後の候補、PR #88 = `init github` とプリセット、PR #89 = E2E の芯）、メモの注（PR #90）、**第2波の PR #91（E2E を走らせる部分と `run.sh`）と PR #92（立ち会いの回の手順書。S1 と S2 の分）** が main に入った（2026-12-22）。**S2（オーケストレーター）と S1（ユーザー）は済んだ（2026-12-23。PR #93〜#99。結果は `docs/results/m4.md`。E2E は5回目で `success`）。S3 の用意も済んだ（2026-12-23。PR #100〜#102。`scripts/manual/e2e/s3.sh` と `docs/runbooks/s3.md`、決定 D106〜D110）。S3（ユーザー。4 つの host）も済み、結果の PR #103 が main に入った（2026-12-24）。残りは、P6（回の結果の直し）、P7（README）、任意の「別ユーザーの確かめ」、M4 の完了をユーザーに聞くこと（#59 = 未測定の扱いを添えて）。**（この行は 2026-12-24 に直した。直す前: 次は、ユーザーの S3。その後に、S3 の結果の PR。直す前: 次は、ユーザーの立ち会いの回（S2、S1）。） その後に、S3 の手順の直し、S3、P6（回の結果の直し）、P7（README）。経過と次の手順は §2 |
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

### いまの状態（2026-12-24）: M4 は完了。次は M5（配布）

- **次（M5 = 配布。未着手）:** (1) README §12 の M5 の「配布の前に」: docker の port の窓を閉じる手を入れるか（D105、D113。設計の判断 = ユーザーに聞く）、揺れるテスト 2 つ、`use --root` の文言、GitHub の設定（ユーザーの確認）、macOS のランナーの再考（D16。課金 = ユーザーの確認）。(2) M5 の本体: GoReleaser と release の workflow（CI の設定の変更）、Homebrew tap（外への push）、README の英語化、CHANGELOG。release、tag、tap への push、ホストへの導入は、どれもユーザーの確認が要る。**M5 は、設計メモ（読むだけのワーカーの案 → ユーザーの判断点）から始める。** (3) ~~振り返りのレポート（artifact）の更新~~ → 済み（2026-12-24。要約、マイルストーンの表、「M4 の結果」の節、次のタスク、判断が要るもの、参照先を、M4 完了の状態に書き換えた）。
- **M5 の入口の洗い出しを、読むだけのワーカーに頼んだ（2026-12-24）。** 依頼文は `.git/orch-notes/briefs/M5-inventory.md`。成果は、ワーカーの worktree の `.orch-out/M5-plan.md`（worktree の隔離で、ワーカーは `.git/orch-notes/` に書けない。前回、断られた書き込みを写すことは、ユーザーに聞いてから行った。今回は、初めから、ワーカーは自分の worktree に書き、オーケストレーターが、そこで読む）。中身: M5 でやることの一覧、「配布の前に」の 5 項目の中身と推奨、配布の形の案（版、GoReleaser、release の workflow、Homebrew、D13 の中でだれが release を作るか）、README の英語化の案、ユーザーの手作業、判断点（6 件以内）、進め方。届いたら: 読んで、要る所を確かめ、判断点をユーザーにまとめて聞く。
- M4 の締めの経過（PR #103、仕分け、PR #104、PR #105、片づけ）は、下の節の「PR #103」からの箇条。

### 中断したときの状態（2026-12-23。ユーザーの指示「開発環境のメンテナンスのため作業を一時停止して。再開できるようになったらまた連絡する」）

**再開した（2026-12-23。ユーザーの「作業を再開してほしい」）。** 下は、中断のときの記録（経緯として残す）。
- **再開のときの確かめ:** `scripts/dev-doctor.sh` は警告 0（Docker 29.10.1、`dev` の image、Go 1.26.11、golangci-lint 2.15.0、github-mcp-server v2.3.0 の image）。main は clean で origin と同じ（`c1ce10b`）。worktree は 5 つとも残っている。PR #101 の作者の未コミットの変更は、控え（`.git/orch-notes/M4-S3-host-wip/`）と同じ。動いているプロセスなし、コンテナ 0。`bin/e2e-records/` 11、`bin/manual-results/` 7、参照のフォルダ 1 つ（0700、0600。中身は読んでいない）。**scratchpad は消えていた**（オーケストレーターの stub の `op` を、同じ場所に作り直した。ワーカーのメモと stub も消えた）。
- **PR #101 の作者（`aa460758d54c832aa`）を再開した（SendMessage）。** 依頼は、前の 2 通のまま。
- **PR #102 の merge を、ユーザーに聞き直した。**
- **PR #102 を merge した（2026-12-23。ユーザーの確認「merge する」。merge commit `6bda5b2`、先頭 `f25bf51` を指定）。** main の `internal/` は、PR の先頭と同じ（main と PR の先頭の違いは、PR #100 の 14 ファイルと `progress.md` だけ）。変わったファイルは、PR の 4 つと同じ。main の CI（run 51258254965）は成功（`gh run view` で確かめた）。ブランチ（remote、local）と、ワーカー `a7bf2c46fe40c2e0b` の worktree を消した。
- **PR #101 の直し（Codex の 1 回目の 13 件と、文書）が届いた（2026-12-23）: 先頭 `62f3e6f`**（足したコミット 3 つ、署名あり。CI 成功。19 ファイル、+2617／-44。`s3.sh` は 1065 行、新規の `s3-resolve.sh`、`s3-tools.pl`、偽の `harness`）。13 件とも直した、との報告（3 は、E2E のハーネスのテスト用バイナリの resolve で、relay と同じ規則の解決先を、承認済みのものと、同じファイルかで照らす。Docker の接続先は `docker info` の ID。4 は「作り直す」と書く側）。偽物のテストは 63 場面・732（23 場面増）。1、5、7 は、直しを外すと 8 場面が落ちることを、ワーカーが確かめた。文書: D110、README §6.2、`docs/design/m2-relay.md` §5.3、手順書 #47／#48 の結果、`docs/results/m4.md` に §9（key の確かめ）。
  - **オーケストレーターの確かめ:** 先頭、署名、CI、範囲、公開に差し支える文字列なし。`s3-front.sh`（121 行）と `s3-resolve.sh`（22 行）を全部読んだ（stdout には書かない。承認と違えば、relay を起動しない）。**`test/s3.sh` を自分で流した: 63 場面・732・失敗 0。** stub の `op` は呼ばれていない。
  - **Codex の、閉じたかの確かめ（2 回目）: また revise first**（1 回目の 13 件は、closed 3、partly 10。新しい must-fix 7、should-fix 5、nit 1）。全文は `.git/orch-notes/M4-S3-host-codex-2-raw.txt`、扱いは `.git/orch-notes/M4-S3-host-codex-2.md`。Codex の broker（pid 50758）は、止めた。
  - **オーケストレーターの線引き（PR #96 のときと同じ）: 同じユーザーの別のプロセスが、確かめと使う間をねらって、わざと差し替える競合は、守る範囲に入れない**（その相手は、同じ権限で、直接できる。スクリプトは、新しい力を与えない）。Known limits に書く。**守るのは、うっかり起きうることと、「見られなかったことを、よいと記録しない」こと。**
  - **直すもの（狭い直し。同じ作者を再開して、頼んだ）:** `stop` の直前ごとの照らし。新しいファイルに限って作る。3 つ目の state home を断る。決まった host と server の組だけ、入れ子のリポジトリを断る。PATH の改行と helper の出力の形。hub が1つの条件に「起動中・停止中の行がない」。`stopped` の行の下の警告を読む。selftest の hub の入れ替わり。`docker info` の終了コード。note の出し方と検査、断りを summary に残す。手順書の 2 か所。`slapex_state` の失敗は `unknown`。足す場面と、直しを外す確かめ（B3、B6、B7）。
  - **この直しの後は、Codex の 3 回目は行わない見込み**（オーケストレーターが、項目ごとに、差分とテストで確かめる）→ merge を聞く → ユーザーに S3 を頼む。
- **PR #101 の狭い直しが届いた（2026-12-23）: 先頭 `67f18e8`**（足したコミット 2 つ、署名あり。CI 成功 = run 51271107112。`62f3e6f` から 11 ファイル、+488／-112。PR の全体は +2993／-44）。B1〜B13 と Part A の 11 を、全部直した、との報告。偽物のテストは 80 場面・1004（17 場面増。偽の host が、server の stdout が MCP の行だけであることを、毎回確かめる）。B3、B6、B7、B1 は、直しを外すと落ちることを、ワーカーが確かめた。Known limits の段落（わざとの競合は守らない。理由つき）が、`s3.sh` の頭と PR の本文に入った。
  - ノートと違えた点（コードに合わせた）: `ps` は、きれいに片づいた key の行を出さない → 「行がない」は合格、「`stopped` の行の下に注記がある」は失敗。端末の host 3 つは、質問の時点で note がまだない → 断りの確かめが質問の前に効くのは Cursor だけ（ほかは、host を閉じた後に記録。終了コード 2）。`..` を含む state home は断る。`replaced` と `ready-only` は「未測定」で、終了コードは変えない（DONE になりうる。#34 が未測定でも、read の確かめは有効。summary で分かる）= **オーケストレーターも、いまのままでよいと判断。**
  - **オーケストレーターの確かめ（Codex の 3 回目は、行っていない。直しは見込みの範囲で、項目ごとに差分を読めた）:** 先頭、署名、CI、範囲、公開に差し支える文字列なし。`s3-front.sh`、`s3-resolve.sh`、`s3-config.pl` の差分の全部と、`s3.sh` の変わった行の全部、手順書の差分を読んだ（決まった 8 組だけ、入れ子の `.git`、3 つ目の state home、PATH の改行とちょうど 2 行、`hub_busy`、`quiet_rows`、selftest の前後の pid と開始時刻、`docker info` の終了コード、note の `mktemp`＋`mv` と形の検査、`set -C`、結果のフォルダの device と inode、`slapex unknown`）。**`test/s3.sh` を自分で流した: 80 場面・1004・失敗 0。**
  - **本物の解決の道を、自分で1回通した**（偽物のテストは、ハーネスを偽物で置き換えているため）: ワーカーの worktree で、`s3.sh` と同じコマンドで `bin/e2e/s3-harness.test` を作り（`dev` コンテナ）、scratchpad の仮の作業フォルダで `s3-resolve.sh` を実行した（stub の `op` を PATH の先頭に。解決するだけで、`op` も `docker` も実行しない）: 終了コード 0、`op <stub のパス>` と `docker /usr/local/bin/docker` の、ちょうど 2 行。stub の `op` は呼ばれていない。
  - **本物では、まだだれも動かしていない所:** host の起動（4 つ）、本物の `op` と承認、github-mcp-server のコンテナ、前置きの `docker info`、hub の数え方、片づけ。= S3 の本番で、初めて分かる。
  - **PR #101 を merge した（2026-12-23。ユーザーの承認「merge する」）: main は `2890d2e`**（`--match-head-commit 67f18e8`）。PR の側の差分は、merge の前後で同じ。main と PR の先頭の違いは、PR #100、#102、`progress.md` の分だけ（PR の branch は、その前から切ってある）。CI の workflow と Go の変更はなし。remote の branch は消した。**main の CI は成功（run 51296586082）。** 作者の worktree（`agent-aa460758d54c832aa`）は、S3 の続きが済むまで残す。
  - **S3 の前の確かめ（main `2890d2e` から。2026-12-23）:** main は clean で origin と同じ。`scripts/dev-doctor.sh` は警告 0。動いているプロセスなし、こちらのコンテナ 0（残っているのは、ユーザーの別の仕事の、止まっているコンテナだけ）。参照のフォルダ 1 つ（0700、ファイル 0600。中身は読んでいない）。`~/mrr-s3.*` は 0。E2E リポジトリは open 0、branch の先頭は変わらない（`main` `d2ec7ef`、`e2e-fixture` `b0b8324`）、private のまま。**`scripts/manual/e2e/test/s3.sh` を、main から流した: 80 場面・1004・失敗 0**（10 分あまり。stub の `op` は呼ばれていない。後に残ったものなし）。slapex（読んだだけ）: 作業ツリーは clean、branch は `issue-310-sent-with-chip`、host の設定 3 つ（`.mcp.json`、`.cursor/mcp.json`、`.codex/config.toml`）は、あり、追跡されている。`TestRecordsFolder` は流していない（`s3.sh` は、write の記録も掃き出しも使わない）。
  - **S3 が、1 回で通った（2026-12-23。ユーザーの報告 `e2e-s3: DONE`）。** 記録は `bin/manual-results/s3-20261223T115659Z/summary.txt`（写しと、5 つの hub の log は `.git/orch-notes/M4-results/s3-20261223T115659Z/`）。`20261223T115659Z`〜`122611Z`（29 分）。main `399f0cb`。macOS 27.3.1。
    - **summary:** `failed_starts 0`、`tools read-only 9`、host 4 つ（cursor 3.35.19、claude 2.1.337、codex 0.174.0、cursor-agent 2.0.13）とも `answer=yes request_to_the_hub=yes alike=yes cwd=root docker=approved op=approved git=found start=relay`、selftest 4 つとも `works`。`starts` は cursor 3、claude 1、codex 1、cursor-agent 2。**`dialogs 1`、`containers_seen 1`**、`slapex same`、`cleanup done`、`not_as_expected none`、`exit 0`。
    - **GitHub の hub の log:** secret の解決 1 回（承認まで約 5 秒）、`docker run` 1 回、hub 1 つで 4 つの host を通して約 24 分。止めたのは片づけ（`requested=true`、`code=0`）。
    - **終わった後の確かめ（オーケストレーター）:** プロセス 0、こちらのコンテナ 0、`~/mrr-s3.*` 0、`ps` は行なし（state のフォルダ 5 つは、設計どおり残る）。slapex は clean。E2E リポジトリは変わらない（open 0、5 件、branch の先頭、private）。
    - **途中で分かったこと（ユーザーが端末の画面を見せた）:** Claude Code でログインの期限切れ（`/login` の後に答え）。Codex は、終えると「切り離した。作業は続く」の趣旨の文を出し、スクリプトは relay の終わりを待った（自然に終わった。こちらからプロセスの一覧を読んで、relay が 0 であることを確かめて、ユーザーに伝えた）。**ユーザーは、端末の英語の文の訳を 2 回頼み、「次は何をする？」と 1 回聞いた** = 手順書に、端末の文の対訳が要る（memory にも入れた）。
    - **結果の PR を、PR #101 の作者（`aa460758d54c832aa`）に頼んだ（再開。`m4-s3-results`。文書だけ。依頼文は `.git/orch-notes/briefs/M4-S3-results.md`）:** `docs/results/m4.md` の S3 の節、`docs/manual-test.md` の結果の欄、README §12、`docs/runbooks/s3.md` に端末の文の対訳の表（別ユーザーの確かめの分も）。
    - **PR #103（`m4-s3-results`。draft。先頭 `1befa48`。コミット 2、署名あり。CI 成功 = run 51334651834。6 ファイル、+129／-27。文書だけ）が届いた。** `docs/results/m4.md` の §10（S3）と §7 の直し、`docs/manual-test.md` の #34、#45 = 合格、**#59 = 補完は未測定**（Dock から開いた Cursor が、`docker` の見つかる PATH を渡したので、補う場面がなかった）、README の Status と §12 の M4（M4 の完了は書いていない）、`docs/runbooks/s3.md` に対訳の表（S3 の 14 行、別ユーザーの 7 行）と Codex の 1 行、`docs/runbooks/README.md`、`docs/host-protocol-probe.md` に日付つきの注。新しい D 番号はなし。
      - **オーケストレーターの確かめ（Codex には出していない。文書だけで、全部読める量）:** 先頭、署名、CI、範囲、公開に差し支える文字列なし。差分の全部を読んだ。数字と時刻を、summary と `hub.log` から照らした（host の番ごとの 3 件の要求の時刻、承認まで 5.0 秒、23 分 42 秒）。対訳の表の文を、スクリプトの実物と照らした（一致）。直しを 2 つ返した（根拠のない括弧 → §6.2 の表と設計メモ §3.4 を指す文に。古い「Cursor は未測定とする」の文 → 注）。**merge を、ユーザーに聞いた。**
      - ワーカーの報告のうち、後の候補: `s3.sh` は、relay の終わりを待った秒数と、起動した端末の `XDG_STATE_HOME` の有無を summary に残さない。#59 を測るには、狭い PATH を渡す GUI の host が要る。`docs/host-protocol-probe.md` の §11-2 の「サブフォルダと worktree は未測定（M4）」は、D109 と合わせて読む必要がある（P7 で）。
      - **#59 の扱い（未測定のまま M4 を閉じるか）は、M4 の完了を聞くときに、ユーザーに伝える。**
      - **PR #103 を merge した（2026-12-24。ユーザーの「merge する」。merge commit `a9369a4`。先頭 `1befa48` に固定）。** main を取り込み、PR の先頭との違いは `progress.md` だけ（main の側の変更と同じ）、merge が変えたのは PR の 6 ファイルで、差分は PR と同じ。リモートの `m4-s3-results` は消した。main の CI は成功（run 51451400637。test、lint）。作者の worktree（`agent-aa460758d54c832aa`）は、続き（別ユーザーの結果、P7）が済むまで残す。
      - **次: P6（回の結果から出た直しの候補の整理）と P7（README の仕上げ、ライセンス）。まとまったら、M4 の完了をユーザーに聞く。** 別ユーザーの確かめは、答えがないので「未実施」のまま進める（行ったら、小さな PR で足す）。
      - **P6 と P7 の仕分けの案を、読むだけのワーカー（`a732ccf50018d836a`）に頼んだ（2026-12-24）。** 依頼文は `.git/orch-notes/briefs/M4-P6P7-inventory.md`。成果は `.git/orch-notes/M4-P6P7-plan.md`（候補の一覧と仕分け = M4 の前／M5 の前／後へ／しない、PR の単位、ユーザーの判断点 4 件以内 = ライセンス、README の目標の文面、#59、設計の変更になる候補、README §12 の完了条件との照らし）。届いたら: 読んで、要る所はコードで確かめ、判断点を、ユーザーにまとめて聞く。
      - **仕分けの案が届いた（2026-12-24。173 行）。ただし、ノートは `.git/orch-notes/` になく、scratchpad の `p6p7-inventory/M4-P6P7-plan.md` にある**（ワーカーの Write が、worktree の隔離で断られた。ワーカーは「写してほしい」と書いたが、断られた操作を、頼まれて代わりに行うことはしない。**写してよいかを、ユーザーに聞く。** scratchpad は消えうるので、要点を、ここに書く）。
        - **(A) M4 の完了の前に要るもの = 文書とコメントだけ、PR 1本。製品のコードの直しはない。** A1: README §8 の「`init` は未実装」（486 行。実装済み。オーケストレーターが確かめた）。A2: README の、済んだ確かめを「まだ」「M4 で」とする文（Status、233、321、337、395、413、420、604、712〜714、758、846、868 行、869 行の「skip」）。A3: `doctor` の起動試験は M4 で作らない（J10）のに「M4」と書く所（475、508、840、865 行、D79）と、J の決定（J3、J5、J10 など）を README §10 に写すこと。A4: コメント 2 つ（`internal/e2e/doc.go` の「contents への権限なし」は D103 と合わない。`internal/ops/doc.go` の「見るだけ」は `init` と合わない）。A5: 古い「未照合」「未決」「未測定」（`docs/test-doubles.md` の 87、106、459、496、534 行、`docs/design/m3-lifecycle.md` の 1144 行、`docs/host-protocol-probe.md` の 1607 行）。A6: 後へ回す候補の行き先と、注意 2 行（`stop`／`logs` は起動のときと同じ綴りの `--root` で。失敗のときの stderr には secret の参照が出うる）。加えて、README の冒頭に「何か、使い方の入口、読む順」を約 20 行（全面の組み替えと英語化は M5）。
        - **(B) M5 の前:** docker の port の窓を閉じるか（D105。先に、入れるかを決める）、揺れるテスト 2 つ（`TestProxyRelayErrors` は、relay の終わりを待たずに stderr を読む。`TestRelayLostHub` は `internal/cli/relay_test.go` にあり、port の取り合い【推測】）、`--root` のない `init`／`doctor` にも「use --root」と案内する文言（`internal/ops/ops.go` の 222〜235 行）、GitHub の設定（description、topics、main の保護、`progress.md` だけの push の CI）、macOS のランナーの再考（D16。README 748 行）。
        - **(C) 後へ（README か docs に 1 行）:** `op` 2.42.0 の文言（製品は文言で分岐しない）、`notcreated` を広げる（D104 の変更）、rate limit の語、`pre-s1` の待ち（答えの待ちは約 140 秒で切れる。上限がないのは、その後の relay の終わり）、PR #91 の細部、relay が写す行から `detail` を落とす案（D39、§6.2 の変更）、閉じた pipe と終了コード（メモ §16.2）、M3 の後の候補の残り。**(D) しない:** コンテナを名前で止めること（D50）、`--root` の綴りのコード（D110）、`s3.sh` の要約。
        - **記録と違った点:** relay の stderr に `op://` の参照が出うることは、README §6.2、§8、D39 で認めた仕様（オーケストレーターが D39 を読んだ）。`CLAUDE.md` の「relay も、同じ決まりに従う」には、この例外が書いていない → **`CLAUDE.md` に 1 行足すかは、文面の案を付けて、M4 の完了を聞くときに、ユーザーに聞く**（`CLAUDE.md` の変更は、ユーザーの承認が要る）。README §14.4 の「private」は、E2E リポジトリのことで、直さない。LICENSE と README の英語化は、README §12 では M5 の項目（877 行。727 行に「MIT 想定」）。
        - **オーケストレーターの決め:** 設計を変える直し（port の窓、`detail`、`notcreated`）は、M4 に入れない（既存の判断のまま。port の窓は、README のとおり M5 の前に決める）。(B) は M5 の最初の小さな PR で。
        - **ユーザーに聞く（2026-12-24）:** (1) ライセンス（MIT を M4 の文書の PR で置く／Apache-2.0／M5 まで置かない。著作権者の表記の名前）、(2) README に書く目標の文面（案のまま／最初の 2 文だけ／載せない）、(3) #59 = 未測定、#42〜#44 = 未実施のまま M4 を閉じるか、(4) ノートを `.git/orch-notes/` に写してよいか。
        - **ユーザーの決定（2026-12-24。AskUserQuestion）:** (1) **「MIT・氏名で表記」**（M4 の文書の PR で `LICENSE` を置く。著作権者の表記は、コミットの作者名と同じ氏名のローマ字、2026 年）。(2) **「載せない」**（知見の還元の目標は、README に書かない。目標そのものは、そのまま = memory と、この節の 2026-12-22 の記録）。(3) **「残したまま閉じる」**（#59 = 未測定、#42〜#44 = 未実施のまま、M4 を閉じる方向）。(4) **「写してよい」** → ノートを `.git/orch-notes/M4-P6P7-plan.md` に写した（173 行）。
        - **M4 の締めの文書の PR を、新しいワーカーに頼んだ（2026-12-24）。** 依頼文は `.git/orch-notes/briefs/M4-wrapup-docs.md`。ブランチ `m4-wrapup-docs`。A1〜A6、README の冒頭の入口（20 行以内）、`LICENSE`、README §10 に D111 から（ライセンス、目標を載せない、未測定のまま閉じる、設計を変える直しを入れない、J の決定の写し）。Status に M4 の完了を書く（**この PR の merge = M4 の完了。merge と完了を、合わせてユーザーに聞く。`CLAUDE.md` に D39 の例外の 1 行を足すかも、そのとき、文面の案を付けて聞く**）。届いたら: 差分を全部読み、A の行を 1 つずつ突き合わせる（Codex は要らない見込み。コードはコメント 2 つだけ）。
        - **PR #104（`m4-wrapup-docs`。draft。先頭 `5b9ae9d`。コミット 2、署名あり。CI 成功 = run 51459257660。11 ファイル、+173／-76）が届いた（2026-12-24。ワーカー `a386abceafb830235`）。** `LICENSE`（MIT の標準の文）、README（Status = M4 完了 2026-12-24、「はじめて読む方へ」、§5〜§8 と §11、§12、§14 の古い文、§8 の `init` と注意 2 行、§12 の「配布の前に」5 項目と「後の候補」の節、§17、D111〜D121）、docs 7 ファイル（注と、結果の出た文）、Go のコメント 2 つ。**D111 = MIT、D112 = #59 未測定と #42〜#44 未実施のまま閉じる、D113 = 設計を変える 3 件を入れない、D114〜D121 = 設計メモの J1〜J13 の写し。**
          - **オーケストレーターの確かめ（Codex には出していない。文書とコメントだけ）:** 先頭、署名、CI、範囲（`CLAUDE.md`、`progress.md`、`.github`、製品のコード、テスト、`scripts/` は変えていない）、公開に差し支える文字列（名前は `LICENSE` の 1 行だけ。目標の文はない）。README は語の単位の差分を、docs は差分を、全部読んだ。突き合わせたもの: J の表（メモ §12）と D114〜D121、(r1)〜(r4) と D120、S3 の質問（PR、issue、workflow run）と Status、`init` の出力先と終了コード（`internal/ops/init.go`）、`FindRoot` の文言、`stop` は POST だけ、D89（`logs` が `detail` を落とす）、結果の文書の §2.1 の #19、#20、#25、§5、§9、D109 の #49。**合わない所は、見つからなかった。**
          - ワーカーが触らなかったもの: `m1-hub.md`、`m2-relay.md`、`m2-owner-check.md`、`docs/investigation/` の「M4 で確かめる」（歴史の記録。PR の本文に書いてある。注は足さない = オーケストレーターの決め）。
          - **ユーザーに聞く:** PR #104 の merge（= M4 の完了）と、`CLAUDE.md` の「secret の扱い」の relay の箇条に、D39 の例外の 1 行を足すこと（文面の案つき。足すなら、その 1 行だけの PR）。
          - **ユーザーの決定（2026-12-24。AskUserQuestion）: 「merge する」と「足して merge する」。**
          - **PR #104 を merge した（merge commit `e941e6f`。先頭 `5b9ae9d` に固定）。= M4 の完了。** main を取り込み、PR の先頭との違いは `progress.md` だけ、merge が変えたのは PR の 11 ファイルで、差分は PR と同じ。リモートの `m4-wrapup-docs` は消した。main の CI は成功（run 51460154824）。
          - **PR #105（`claude-md-d39-exception`。オーケストレーターが、worktree `orch-claude-md-d39` で作った。`CLAUDE.md` に 1 行だけ。ユーザーが承認した文面）を merge した（merge commit `dd05fba`。先頭 `8d7fc8f` に固定。PR の CI は成功 = run 51460249979）。** main の木は PR の先頭と同じ。main の CI は成功（run 51461134942）。worktree とブランチ（local、remote）は消した。
          - **片づけ:** M4 の作者の worktree 3 つ（`agent-a386abceafb830235`、`agent-aa460758d54c832aa`、`agent-ade3f563b948d00eb`。どれも、変更なし、main に入っている）と、その local のブランチを消した（M4 を閉じたので、続きの直しを頼む相手として残す理由がなくなった）。残っている worktree: 古い 2 つ（`agent-a06ae2f334eb18575`、`agent-a7716843ab9ebb7a2`）。local の `worktree-agent-*` のブランチ 13 本と、`m4-s3-host`、`m2-host-probe-ja` は、そのまま（後で、中身を見てから）。
    - **別ユーザーの確かめ（任意）:** 要るバイナリ 2 つは、S3 のビルドが、同じ checkout で作ったものが、そのままある（`bin/mcp-repo-relay`、`bin/darwin-test/internal/hub.test`。その後の main の変更は `progress.md` だけ）。**ユーザーに、いま行うかを聞いた。** 結果が届いたら、同じ PR に足してもらう。
  - **（経緯）ユーザーに、S3 を頼んだ（`docs/runbooks/s3.md`）。** 答えは、最後の 1 行。その間、main の checkout を変えない（`s3.sh` が `bin/` を作り直す）。S3 の後: `bin/manual-results/s3-*/` を読む（伏せて）→ 残りもの（hub、コンテナ、`~/mrr-s3.*`）と E2E リポジトリを確かめる → 写しを `.git/orch-notes/M4-results/` に → 結果の PR（macOS 27.3.1）。別ユーザーの確かめ（任意）の前には、オーケストレーターが、`scripts/build-darwin.sh` と `scripts/test-darwin.sh ./internal/hub -- -test.run '^$'` を流す（S3 のビルドが `bin/darwin-test` を作り直すため）。
- **main（`6bda5b2`）から、`scripts/build-darwin.sh` と `scripts/test-darwin.sh ./internal/hub -- -test.run '^$'` の後、`scripts/manual/keys/run.zsh` を流した（#47、#48。本物の `git` 2.54.0）: pass 14、fail 0、not-run 0、unresolved 0**（3 秒。終了コード 0）。直しの前に fail だった 2 件（`root-other-case`、`git-from-other-case`）も pass。#48 の記録: 綴りごとに別の hub（`root-other-case` の後は `hubs=2`）。stub の `op` は呼ばれていない。写しは `.git/orch-notes/M4-results/keys-20261223T053959Z`。**macOS は 27.3.1**（メンテナンスの前は 27.3。S1、S2 の結果の文書の版と違う。S3 の結果には、27.3.1 と書く）。PR #101 の作者に、結果を伝えた（手順書 #47／#48 の結果の欄に入れてもらう）。

- **main:** `ee236a6` の後、この記録のコミット。clean、origin と同じ。PR #93〜#100 は merge 済み。main の CI は成功（最後に確かめたのは、PR #100 の merge commit `589f98c`）。
- **open の PR は 2 つ:**
  - **PR #102（`m4-hub-pwd`。draft。先頭 `f25bf51`）: #48 の不具合の直し。確かめは済み。merge を、ユーザーに聞いたが、答えの前に中断になった。** 再開したら、最初に、merge を聞き直す。merge の後: main から `scripts/build-darwin.sh` と `scripts/test-darwin.sh ./internal/hub -- -test.run '^$'` → `scripts/manual/keys/run.zsh`（14 件とも pass の見込み）→ 手順書 #47／#48 の結果を足す。
  - **PR #101（`m4-s3-host`。draft。push 済みの先頭 `53c8b82`）: Codex の 1 回目の指摘 13 件（`.git/orch-notes/M4-S3-host-codex-1.md`）と、文書の追加（D110 ほか）の直しの途中で、作者（`aa460758d54c832aa`）に、止まるよう伝えた。** 途中の変更は、worktree `.claude/worktrees/agent-aa460758d54c832aa` に、コミットせずに残す（**消さない**）。**作者は止まった（報告あり）:** HEAD は `53c8b82` のまま（コミットも push もなし）。未コミットの変更: `s3-config.pl`、`s3-front.sh`、`s3.sh`（頭の注釈だけ）、新規の `s3-resolve.sh`、`s3-tools.pl`。**いまの worktree の `s3.sh` は、実行しない**（本体は古く、新しい前置きが要るファイルを用意しない）。書いた分は、構文もテストも、まだ。済んだ指摘は、まだない（1、3、4、5、12 が途中。2、6〜11、13、テスト、文書は、まだ）。**3 で使う口はある（Go の変更は要らない）: `internal/e2e/harness` のテスト用バイナリの resolve（`run.sh --resolve-only` と同じ。`procenv` の規則で PATH を補い、`op` と `docker` のパスを出す。どちらも実行しない）。** 2: `stop` に key で絞る手はないので、`repo` の device と inode を照らしてから、5 つの名前だけに `stop <名前> --root`。4: `scripts/test-darwin.sh` に出力先を変える口はないので、「作り直す」と書く側。**未コミットの変更の控えを、`.git/orch-notes/M4-S3-host-wip/` に取った**（`tracked.patch` と、新規の 2 ファイル。worktree が消えたときのため）。再開したら: 同じ作者を再開（SendMessage）→ 直しが届く → 差分とテスト → Codex の、閉じたかの確かめ 1 回 → merge を聞く。
- **残してある worktree（消さない）:** `agent-aa460758d54c832aa`（PR #101。途中の変更あり）、`agent-a7bf2c46fe40c2e0b`（PR #102。clean）、`agent-ade3f563b948d00eb`（PR #100 の作者。`other-user/run.zsh` の本番の後に、直しを頼むかもしれない。clean）。古い 2 つ（`agent-a06ae2f334eb18575`、`agent-a7716843ab9ebb7a2`）は、前からあるもの。
- **動いているもの（中断のときに確かめた）:** 自分たちのプロセスなし（relay、hub、テスト、Codex の broker）。`mcp-repo-relay-srv-` のコンテナ 0。
- **ユーザーの checkout に残してあるもの（消さない）:** `bin/e2e-records/`（11 件）、`bin/manual-results/`、`~/mrr-ref.*`（参照のファイル。中身は読まない）。
- **再開の後の順:** (1) `scripts/dev-doctor.sh`（メンテナンスの後なので。Docker、`dev` の image、Go と golangci-lint の版、github-mcp-server の image）と、main の状態。(2) PR #102 の merge を聞く。(3) PR #101 の作者を再開。(4) PR #101 の merge の後、ユーザーに S3 を頼む（`docs/runbooks/s3.md`。約 30 分【推測】。その前に、オーケストレーターが、main の最新、ビルド、参照のファイル、E2E リポジトリの open 0 を確かめる）。任意の `other-user/run.zsh` は、別の日でよい（先に、オーケストレーターがビルド）。(5) その後: 結果を文書に足す PR、P6、P7、振り返りのレポート（artifact）の更新、M4 の完了を聞く。

**いまここ（2026-12-22 の終わり）: 立ち会いの回の進め方を、ユーザーの指摘で作り直している。**

- **ユーザーの指摘（2026-12-22）:** 「立ち会いテストが非常に重厚で、まとまった時間を確保したり、手順を間違えずに進めるのが困難。自動化できるところや、あなたに任せられるところを洗い出して、なるべく私が手動でやるべきことが少なくなるよう工夫を。手順書も、やるべきことに絞った簡素なものを個別に用意してほしい（遠大なドキュメントのこのセクションだけ読んで進めて、というのは認知負荷が大きすぎる）」。
- **洗い出し（読むだけのワーカー `a3c36cf0686f3e03b`）: `.git/orch-notes/M4-inventory.md`。** 要点: S2 は、本物の `op` も PAT も GitHub も使わない（エージェントを止めていたのは、J1 の 1c と J2 の決定と、ワーカーの定義）。#53〜#55 は、`CLAUDE.md` に止める決まりがない（自動のテストが同じ場面を確かめ済み）。#57、#58 で見たいことは、token に依らない。§1 は、影響の小さい項目が多い。スクリプトがあるのは E2E だけ。
- **ユーザーの決定（2026-12-22。4 点とも、推奨の案。J2 と J1 の一部の変更）:**
  - **K1: S2 の全部と、S1 の前の確かめ（#53〜#55）は、オーケストレーターが実行する**（本物のコンテナ: `golang:1.26.11` と、github-mcp-server の image は、外向きを止めた中でだけ、ダミーの token で）。
  - **K2: 本物の 1Password の確かめ（§1）は、要点に絞る**（成功の形、承認の拒否、ない項目、不正な参照。スクリプトが判定。承認 4 回ほど）。1Password の設定を切り替える項目と、ダイアログを数える項目は「行わなかった」と記録し、完了条件の文（README 842）を、その範囲に直す。
  - **K3: 残るコンテナの確かめ（#57、#58）は、token なしの形に変えて、オーケストレーターが実行する**（hub に、github-mcp-server の image を、`[secrets]` も `Authorization` もない定義で起動させる。外向きは止まらないが、token も tool の呼び出しも送らない）。J1 の 1b の変更。
  - **K4: 任意の項目（#29、#30、#31、#58 の2つ目、#56）は、今回は行わない**（「行わなかった」と記録）。
  - **`CLAUDE.md` の文面も、ユーザーが承認した**（「立ち会いの回の例外」を「token を送って動かしてよいのは…」に直し、「エージェントが、本物の Docker で実行してよい確かめ」の箇条を足す）。オーケストレーターが、小さな PR で入れる。
  - **オーケストレーターが勧めなかった案: 本物の `op` を、エージェントのプロセスから呼ぶこと**（承認の間、ほかの secret も読める状態になる。ユーザーに伝えた）。1Password が要る所は、ユーザーが起動するスクリプトにして、オーケストレーターは、決まった欄だけの結果のファイルを読む。
- **作るもの:** (A) オーケストレーターが実行する確かめのスクリプト（S2、#53〜#55、#57／#58。共通の、コンテナの ID を控えて消す関数と、偽物でのテスト）。(B) ユーザーが起動するスクリプト（§1 の要点。E2E を1コマンドに）と、**回ごとに1枚の短い手順書**。(C) 決まりの PR（`CLAUDE.md`、ワーカーの定義）。その後、オーケストレーターが S2 などを実行し、ユーザーの S1 は、起動 2 回と承認 7 回ほど（見込み 30〜40 分。大半は待ち時間）。

- **PR #94 と PR #95 を merge した（2026-12-22。ユーザーの確認「2本とも merge」）。** merge の前に、head（`3f825cc`、`636ecfa`）と CI の成功を読み直した。2本は、重なるファイルがない。merge commit は `d7e4666`（#94）と `fd739e3`（#95）。main は、2本の head と、それぞれのファイルで同じで、ほかは、merge の前の main と同じ（確かめた）。ブランチと worktree（`orch-agent-docker-rule`、ワーカー B のもの）は消した。**main の CI（run 50975193666。`fd739e3`）は成功した**（`d7e4666` の run は、次の push で cancelled）。
  - **これで main にあるもの:** `CLAUDE.md` の「エージェントが、本物の Docker で実行してよい確かめ」（`leftover` を、オーケストレーターが動かしてよくなった）。`scripts/manual/opcheck/run.zsh`、`scripts/manual/e2e/s1.sh`、`make-ref-file.sh`、**`docs/runbooks/s1.md`（S1 の1枚の手順書）** と目次。README の D99〜D101。
  - **ユーザーに伝えた:** 手順書の「1. 準備」は、いつでも始めてよい。「2. 当日」は、準備ができたと聞いてから、オーケストレーターが「始めてよい」と伝える（その前に、オーケストレーターは、main の最新の checkout、image、`dev-doctor.sh` を確かめる）。
- **進行中（2026-12-22）:**
  - **PR #94（`m4-agent-docker-rule`。draft。head `3f825cc`）: 決まりの変更。** ユーザーが承認した文面で、`CLAUDE.md` の「立ち会いの回の例外」を直し、「エージェントが、本物の Docker で実行してよい確かめ」の箇条を足した。ワーカーの定義の「使わないもの」も合わせた。オーケストレーターが自分で作った（worktree は `.claude/worktrees/orch-agent-docker-rule`）。`scripts/dev.sh check` は終了コード 0。**merge を、ユーザーに聞いた（CI の成功を確かめた後に）。**
  - **ワーカー A（`adcea2db96177809d`。依頼文 `.git/orch-notes/briefs/M4-auto-A.md`。ブランチ `m4-auto-agent`）:** オーケストレーターが実行する確かめのスクリプト（`scripts/manual/s2/run.zsh`、`pre-s1/run.zsh`、`leftover/run.zsh`、共通の `lib/` と、偽物でのテスト）。本物のコンテナは動かさない（オーケストレーターが、merge の後に動かす）。
  - **ワーカー B（`abeccd2c230291689`。依頼文 `.git/orch-notes/briefs/M4-auto-B.md`。ブランチ `m4-auto-user`）:** ユーザーが起動するスクリプト（`scripts/manual/opcheck/run.zsh`、`e2e/s1.sh`、`e2e/make-ref-file.sh`）、**1枚の手順書 `docs/runbooks/s1.md`** と目次、`docs/manual-test.md` の小さな注、設計メモと README への K1〜K4 の記録（README 842 の文を K2 の範囲に）。
  - **PR #95（ワーカー B。`m4-auto-user`。head `d8fa23e`。draft）が届いた（2026-12-22）:** `scripts/manual/opcheck/run.zsh`、`e2e/s1.sh`、`e2e/make-ref-file.sh`、偽物でのテスト、`docs/runbooks/s1.md`（76 行）と目次、`docs/manual-test.md` の注、設計メモの注（K1〜K4 は、既存の候補と名前が重なるので `K1'`〜`K4'`）、README の D99〜D101 と、M4 の照合の文。報告の写しは `.git/orch-notes/M4-auto-B-report-1.md`。CI は成功。**オーケストレーターが、偽物でのテストを自分で流した: opcheck 26 場面・164・失敗 0、`s1.sh` と参照のファイル 22 場面・75・失敗 0。** 手順書の骨子を、ユーザーに見せた（準備 10 分、当日はコマンド2つ、ダイアログ 5 回の見込み）。**Codex の1回目: revise first**（must-fix 5、should-fix 5）。1件ずつと扱いは `.git/orch-notes/M4-auto-B-codex-1.md`。扱い: 「E2E が、secret の解決の失敗のときに、参照を端末に出しうる」は、main からの作りで、コードは変えず、**ユーザーが知らせるのは、スクリプトが最後に出す決まった1行だけ**、と手順書に書く（P6 の候補に「解決の失敗の文から、参照を外すか」）。ほか（「ない」の参照をランダムな名前に、値は完全な一致だけ、書き込みと片づけの失敗を「完了」と言わない、記録の名前の形を確かめる）は、直す。**同じ作者に、直しを1回だけ頼んだ。この後は、オーケストレーターが差分とテストで確かめる。** ワーカーの問い: J11 の (b) と D23 は、#10a と #12 を行わないので、材料が出ない（D100 に、引き換えとして書いた。ユーザーに伝える）。
  - **PR #95 の直しが届いた: 先頭 `636ecfa`**（コミット1つ、署名あり。+710／-307。CI は成功）。指摘 11 件を全部扱った。**オーケストレーターが、偽物でのテストを自分で流した（opcheck 46 場面・408・失敗 0。e2e のスクリプト 38 場面・194・失敗 0）、直しの要所をコードで読んだ。PR #95 は、確かめが済んだ状態。** 手順書は 78 行。ユーザーが知らせるのは、スクリプトが最後に出す、決まった1行だけ（`opcheck: NEXT: ...`、`e2e-s1: DONE ...`／`STOPPED ...`。`s1.sh` は、`run.sh` が 0 でも、記録がそろっていなければ `STOPPED (exit status 0)` と出す。**判定には、最後の行を使う**）。詳しくは `.git/orch-notes/M4-auto-B-report-1.md` の追記。**merge を、PR #94 と合わせて、ユーザーに聞いた。**
  - **ワーカー A が、途中で止まった（2026-12-22）:** スクリプト（計 2547 行。`lib/`、`s2/`、`pre-s1/`、`leftover/`、偽物の場面 103）は書き終えたが、**偽物を相手にした場面のテスト（`scripts/manual/lib/test/run.zsh`）の実行が、auto mode の確かめに拒否された**（`[Destructive or Unwanted Actions]`）。ワーカーは、形を変えて試し直さずに、止まって報告した。commit、push、PR は、まだ（変更は、worktree `.claude/worktrees/agent-adcea2db96177809d` に、untracked で残っている。**消さない**）。`pre-s1`（#53〜#55）は、ワーカーが実物で通した: 155 秒、pass 18、ほか 0。token なしの定義は、コードの上では ready になる見込み（`internal/config/validate.go`、`internal/hub/run.go`、`internal/upstream`）。
    - **オーケストレーターは、拒否された実行を、代わりには行わない。** `scene.zsh` を読んだ結果、拒否には理由があった: 場面のいくつかが、守りを確かめるために、本当に危ない状況を作っている（例: 片づけの相手のフォルダの中に、`/tmp` を指す symlink を置く。確かめる対象の関数に誤りがあれば、`/tmp` の中身を消しうる）。ワーカー自身も、空の値で `rm -rf /tmp/` になりうる行を見つけて直した（一度も実行されていない）。
    - **扱い: テストを、失敗しても害が出ない作りに直す**（共有のフォルダを指す symlink を作らず、場面のフォルダの中の、おとりを使う。`rm` の相手を、場面のフォルダの下に限る helper。`/tmp` の直下の短いフォルダは、device:inode と印のファイルで照らしてから消す。HOME と TMPDIR を、絞った先に向けて走る。壊す操作の、相手の出どころの表を報告に）。その後、ワーカーが、**もう1回だけ**実行を試みる。**また拒否されたら、止まる**（ユーザーに、自分の端末で1コマンドを実行してもらうかを聞く）。
  - **PR #96（ワーカー A。`m4-auto-agent`。head `7d2e78c`。draft）が届いた（2026-12-22）:** テストを安全な作りに直した後の実行は、拒否されなかった。**場面のテスト: 107 場面、確かめ 815、`[BAD]` 0。** コミット4つ、署名あり、29 ファイル・2722 行（全部 `scripts/manual/` の下）。CI は成功。報告の写しは `.git/orch-notes/M4-auto-A-report-1.md`（項目ごとの合否の決め方、消す命令と止める命令の表、テストを安全にするために変えたこと、token なしの定義は ready になる見込み）。`pre-s1`（#53〜#55）は、ワーカーが Mac で通した: 18 件すべて pass。**オーケストレーターが、テストの実行の仕組み（`run.zsh`、`safe.zsh`: 1回の実行の全部を、印と device:inode を控えた1つのフォルダに入れ、`env -i` で、HOME と TMPDIR をその中に向けて走る）を読んでから、場面のテストを自分で流した: 107 場面、815 ok、0 BAD。残ったフォルダなし。stub の `op` の記録なし。** 公開に差し支える記述はない（一致した1行は、テストの中の作り物のパス）。**Codex に1回出した**（中継役 `a8568012bd8bb1ab9`。壊す操作の引数の出どころ、本物の image を動かす条件、結果のファイルに出るもの、合否の決め方）。
    - **前提の確かめ（2026-12-22）:** `scripts/dev-doctor.sh` は通る（Docker 29.10.1、dev の image、github-mcp-server v2.3.0 の image あり）。`golang:1.26.11` の image もある。ユーザーの Docker には、いま、ほかのコンテナが 4 つ動いている（スクリプトは、自分が作って ID を控えたものだけを扱う）。
    - **Codex の1回目（PR #96。2026-12-22）: revise first**（must-fix 10、should-fix 5、nit 1。3つのスクリプトとも「無人で動かして安全か」は「いいえ」）。1件ずつと扱いは `.git/orch-notes/M4-auto-A-codex-1.md`。**オーケストレーターの決め（D-env）:** 3つの `run.zsh` は、絞った環境（`env -i`。`PATH`、`HOME`、`TMPDIR`、`USER`、`LANG` だけ）で自分を起動し直し、docker は絶対パスで、起動のときの context を `--context` で固定する。**直すもの:** 起動の前に、その key のコンテナが 0 であること。trap の前の、持ち主の変数の初期化。証拠のファイルは regular で link でないこと。`GIT_*` を消す。#38 は、隔離の証拠がはっきりしなければ、本物の image を起動する前にやめる。報告の誤りは sticky。port の確かめは、取れなかった測りを `not-run` に。`docker port` の出力は、そのままのバイトで見る。**直さないもの（理由を README に）:** 標準のビルドの道具が `bin/` の成果物を作り直すこと。製品の hub が、自分のコンテナを名前で止めること（#57 が確かめる対象そのもの。この回の key と名前は、この回だけのもの）。同じ作者に、直しを頼んだ。**その後、Codex に、閉じたかの確かめだけ → オーケストレーターが、本物の Docker で動かす。**
    - **PR #96 の直しが届いた（2026-12-22）: 先頭 `b9c920e`**（足したコミット2つ、署名あり）。D-env（`lib/narrow.zsh`。docker の呼び出しに全部 `--context`）、M-3〜M-10、should-fix、nit を直した。M-1、M-2 は、直さず、理由を README と PR の本文に。**場面のテスト: 138 場面、1161 ok、0 BAD**（オーケストレーターも、自分で流して、同じ結果。10 分あまりかかる。残ったフォルダなし。stub の `op` の記録なし）。`pre-s1` は、D-env の後も、ワーカーが実物で通した（18/18 pass、156 秒）。結果を書ききれないときの終了コード 4 を新設。`leftover` は、同じ key のコンテナが前からあると、何も始めず、`fail stage=relay`。**Codex に、閉じたかの確かめを出した**（中継役 `ae270a0e370007589`）。
    - **CI の揺れ（新しい候補）:** PR #96 の CI（run 50971826173）で、`internal/relay` の `TestProxyRelayErrors`（`proxy_test.go:1281`）が1回落ちた（通知の失敗を告げる stderr の行を、出る前に読んだ。`-race`）。**この PR は、Go も CI の設定も変えていない（差分 0 を確かめた）。** オーケストレーターが、失敗した job だけを再実行して、成功した。ワーカーは、手元で `-race -count=1000 -cpu 1,2,4` でも再現しなかった。**P6 の候補: このテストを、stderr の行を待ってから読む形に直す**（`TestRelayLostHub/exec` の `address already in use` も、`check` で1回出た = port の取り合いの推測。あわせて見る）。
    - **Codex の、閉じたかの確かめ（PR #96。`b9c920e`）: revise first**（closed 5、partly 9。残りは must 6 と should 2。2つの「直さない」は、受け入れられた）。残り: leftover の控えの1対1の対応、印の書き込みの helper、#38 の隔離の読みの厳しさ、port の確かめのあいまいさを `not-run` に、summary の書き込みの確かめ、simulator の閉じ込め、待ちの期限、`ctxsame` の時機。1件ずつは `.git/orch-notes/M4-auto-A-codex-1.md` の末尾。**オーケストレーターの判断: 残りのうち、「作業フォルダの中身を、走っている最中に差し替える相手」の話は、守る相手の範囲の外（安く閉じられるので、直す）。通常の条件で、自分が作っていないコンテナを消しうる道は、見つかっていない（Codex も、ID、フォルダ、プロセスの確かめは、意味のある形と評価）。今回の狭い直しで区切り。Codex は、これ以上出さない。オーケストレーターが、差分と、場面のテストで確かめて、本物の Docker で S2 を動かす**（実際の Docker の振る舞いは、動かして初めて分かる）。同じ作者に頼んだ。
    - **PR #96 の最後の狭い直しが届いた（先頭 `d5e691e`。コミット1つ、署名あり）。** 8 点とも直した。場面のテスト: 144 場面、1316 ok、0 BAD（オーケストレーターも流して、同じ）。CI（run 50978230002）は lint、test とも成功。差分は `scripts/manual/` の下の 12 ファイルだけ。`mark`（印を、たどらずに書く）と `leftrm`（確かめた写しからだけ消す）を、オーケストレーターが読んだ。報告は `.git/orch-notes/M4-auto-A-report-1.md` の末尾。
    - **オーケストレーターが、本物の Docker で実行した（2026-12-22。K1、K3。commit `d5e691e`。macOS 27.3 arm64、docker server 29.10.1）。実行の前後で、Docker の全コンテナの ID と状態の一覧は、同じだった（ほかのコンテナに触れていない）。stub の `op` は 0 回。**
      - **S2（`scripts/manual/s2/run.zsh`）: pass 61、fail 0、not-run 0、unresolved 0（547 秒。終了コード 0）。** #17〜#28、#32、#33、#38 の全部。目立つ値: #18 CLI を kill しても、コンテナは running のまま。#19 `cli=exit-137`。#20 `probe=eof seconds=0.0`。#21 loopback の listen は `eof`、0.0.0.0 は `answered`。#22 `inspect_exit=1 run_exit=125`。#23 コンテナなしは `exit=1`、あれば loopback の1行。#25 TERM を無視する子は 137、扱う子は、その終了コード（7）、どちらも `--rm` で消える。#26 2.4〜3.2 秒のどの時機でも、最初の `rm -f` が 0（やり直しなし）。#27 `docker port` は、起動の途中に 1 か、loopback の1行だけ（ほかの形は 0）。#28 IPv6 の行は 0。#32 port は、listen の前も後も `in-use`、持ち主は `com.docker.backend`。持たれた port の公開は `run_exit=125`。**#33（測定）: port が空くのは、`docker run` の終わりが見える 20〜45 ms 前（kill、自分で終わる、stop の、どれも。各 5 回）。listener だけが閉じたときは、113〜121 ms 後（`window=not-caught`）。** #38 本物の github-mcp-server（network なしのコンテナ）: `curl_exit=7`、tools 16（期待 16）、hub のログに network の試みなし。
      - **leftover（`scripts/manual/leftover/run.zsh`）: pass 13、fail 0、not-run 0、unresolved 0（10 秒。終了コード 0）。** #57: hub を kill -9 → コンテナは running で残る → `ps` が `state=left` と告げる、`stop` と `doctor` は 0 → 消せる → 次の hub が起動して告げる → `stop` 0.2 秒 → `forget`。#58（前半）: コンテナありの `stop` は 0.2 秒。終わった後、`mcp-repo-relay-srv-` のコンテナは 0。
      - 結果のファイル（`result.tsv`、`summary.txt`）の写し: `.git/orch-notes/M4-results/`（伏せていない。リポジトリに入れるときは、S1 の結果とあわせて、結果の PR で、伏せてから）。元は、ワーカー A の worktree の `bin/manual-results/`。
    - **PR #96 を merge した（2026-12-22。ユーザーの確認「merge する」）。** merge の前に、head `d5e691e` と CI の成功を読み直した（30 ファイル、すべて `scripts/manual/` の下）。merge commit は `5472798`。main は、PR の head と、その4つのフォルダ（`lib`、`s2`、`pre-s1`、`leftover`）で同じで、ほかは、merge の前の main と同じ（確かめた）。**main の CI（run 50985830642）は成功した。** ブランチと、ワーカー A の worktree は消した（結果の写しは `.git/orch-notes/M4-results/` に: `s2-…`、`leftover-…`、`pre-s1-20261222T050544Z`）。open の PR は 0。
    - **S1 を始める前の確かめ（2026-12-22。ユーザーの「準備ができた」の後）: 全部よい。「始めてよい」と伝えた。** main は `bc26361`（clean、origin と同じ）。`scripts/dev-doctor.sh`（本物の `op` は実行しない）: 警告 0。**`scripts/manual/pre-s1/run.zsh` を main から実行: pass 18、fail 0、not-run 0、unresolved 0**（156 秒。写しは `.git/orch-notes/M4-results/pre-s1-20261222T071317Z`）。参照のファイルは、フォルダが1つ（0700）、ファイルが 0600（中身は読んでいない）。E2E リポジトリ（読み取りだけ）: private、branch は `main` と `e2e-fixture`、`e2e` ラベルあり、open の issue と PR は 0（これまでの issue と PR も 0）、workflow の run は 2（どちらも成功）。`bin/e2e-records/` は、まだない。**S1 の間、オーケストレーターは、この checkout を変えない（`progress.md` のコミットもしない）。** ユーザーが伝えるのは、最後の決まった1行だけ。その後、オーケストレーターが、`bin/manual-results/opcheck-*` と `bin/e2e-records/` と、E2E リポジトリ（読み取りだけ）を読む。
    - **S1 の1回目（2026-12-22。ユーザー）: コマンド1（opcheck）は `next go-on`、コマンド2（E2E）は、1周目（`--shapes-only`）で止まった。** ユーザーが伝えた行: `e2e-s1: STOPPED (exit status 1). …`。**GitHub には、何も作られていない**（E2E リポジトリの issue と PR は、過去も含めて 0。オーケストレーターが、読み取りだけで確かめた）。動いているプロセスなし、`mcp-repo-relay-srv-` のコンテナ 0。**ユーザーには「何もしなくてよい。直しの後、コマンド2 だけをやり直す」と伝えた。** 記録の写し: `.git/orch-notes/M4-results/s1-try1/`（元は `bin/manual-results/opcheck-20261222T071707Z`、`bin/manual-results/s1-20261222T071834Z`、`bin/e2e-records/20261222T071852Z`。消さない）。
      - **opcheck（`op` 2.42.0）: pass 7、fail 4、not-run 7（切った項目）。** pass: #3、#1、#2.1、#2.2、#8.1、#8.2、#4（6 of 6）。**fail は #10.1、#10.2（`invalid-ref`）、#5（`denied`）、#7（`no-item`）: どれも、終了コード 1 で、種類は正しく見分けられ、stdout は空。`note=message` = エラーの文言が、手順書の期待の文と、ちょうどは合わない**（文言そのものは、記録にない。参照を含みうるため）。→ P6 の候補: 手順書の期待の文を、`op` 2.42.0 に合わせる（実際の文言を、参照を伏せて控える手だてが要る）。製品が、文言の、どの部分に依っているかも、あわせて見る。
      - **E2E の1周目: 判定 `stopped`。** 承認 1 回、hub 1 つ、呼び出し 14。`tools/list` は ok、allowlist の外の 2 つは `expected-rejection`。**`unexpected` が 3 行: `search_pull_requests`（何も見つからない検索）、`actions_list` の `list_workflow_run_artifacts` と `list_workflow_jobs`。** そのために、job に依る 3 行が `not-run`（dependency）。ほかの read は ok。書き込みは、どれも `not-selected`。回収と片づけは `done`。= **本物の github-mcp-server v2.3.0 の応答の形が、ハーネスの読み取りの想定と違う**（書き込みの前に見つけるための周が、設計どおりに止めた）。記録には、何が違ったかが残らない（`reason` が `-`）。
      - **直し: 新しいワーカー（`a14605d4894b83200`。ブランチ `m4-e2e-shapes`）に頼んだ。** 依頼文は `.git/orch-notes/briefs/M4-e2e-shapes.md`。(A) v2.3.0 のソース（public。読むだけ）を読む。(B) **読み取りの全部を照らす**（書き込みの側を念入りに。次のユーザーの実行が、1回で通るように）。(C) `unexpected` の行の `reason` に、決まった語だけを出す（次に同じことが起きても、もう1回の実行を頼まずに済むように。README §10 に新しい D）。(D) メモに注。届いたら: 差分を確かめる → Codex のレビュー1回 → merge を聞く → ユーザーに、コマンド2 のやり直しを頼む。
      - **PR #97（`m4-e2e-shapes`。draft。先頭 `2ff05e2`。CI 成功）が届いた。** 止まった 3 つの原因は、v2.3.0 のソースで確定（jobs は二重の入れ子、artifacts と PR の検索は、0 件だと一覧の欄がない）。**照らした結果、ほかにも違いがあった**（ラベルの形、`get_labels`、回収での PR のラベルの読み方、作成の答えの番号（`url` からだけ）、`get_review_comments`、tool の誤りの文、artifact の 404）。理由の語（README の D102）も入った。`search_issues` の合格の条件を「0 件」から「探した語を題に含む issue がない」に変えた（v2.3.0 は、既定で意味の検索）。報告は `.git/orch-notes/M4-e2e-shapes-report-1.md`。**ワーカーが `gh api` で読んだ upstream のファイルの結果の末尾に、システムの通知を装った文が付いていた（従っていない。ユーザーに伝えた）。**
      - **Codex のレビュー（1回）: revise first。ただし、Codex は network が使えず、ソースとの照らしは、できなかった。** オーケストレーターが、自分で v2.3.0 のソースを読み、主張 1、2、3、6、9 が合うことを確かめた（`.git/orch-notes/M4-e2e-shapes-codex-1.md`）。直す: M1（ゆるめた検索が、いまの印で始まる題を通す）、M4（読めない作成の答えでも行が ok）、M5（行 19 が、全部を読まずに、ただ1つと言う）、S1（PR のラベルの読み直しの同一性）、S2（数の食い違い。狭く）、S4（行 10 は番号と印の両方）、N1。**直さない: M2、M3（前からある = C1、C5。Known limits。P6）、S3（端末の出力は、記録と決まりが別）。** 足した確かめ: issue の作成は、作った後に、ラベルが付ききらなかった、という誤りを返しうる（誤りでも、作られている）。**同じ作者に頼んだ。** 届いたら: オーケストレーターが、差分とテストで確かめる（Codex は、もう出さない）→ merge を聞く → ユーザーに、コマンド2 のやり直しを頼む。
      - **PR #97 の直しが届いた（先頭 `1d9e4f8`。CI 成功）。** M1、M4、M5、S1、S2、S4、N1、テストの穴を直した。作った後の誤り（issue のラベル）は、「作られなかった」と読まないことを、コードとテストで確かめた。オーケストレーターが、差分の要所を読み、`internal/e2e` のテストを、コンテナと Mac で、自分で流した（通過）。報告は `.git/orch-notes/M4-e2e-shapes-report-1.md` の末尾。**merge を、ユーザーに聞いた。** 残る見立て: 新しい形は、ソースの読みが根拠（本物の答えでは、まだ）。書き込みの周で `failed` が出うる（怪しい順: 10、GraphQL の行、19 と 20）。**6 でラベルが付かず、検索への反映が遅れると、issue が開いたまま残りうる**（D1 の手順で扱う）。
      - **PR #97 を merge した（2026-12-23。ユーザーの「merge する」。merge commit `370a6fc`。先頭 `1d9e4f8` を指定）。** main の、PR のファイルは、PR の先頭と同じ。ほかのファイルは変わっていない。ブランチ（remote、local）と worktree（`agent-a14605d4894b83200`）を消した。**main の CI は成功（run 51090133812。lint、test。`gh run view` で確かめた）。** やり直しの前の確かめ: 動いているプロセスなし、`mcp-repo-relay-srv-` のコンテナ 0、参照のフォルダは1つ（0700、ファイルは 0600。中身は読んでいない）、E2E リポジトリは private で、issue と PR は、過去も含めて 0。`run.sh` は、毎回、テスト用バイナリと `bin/mcp-repo-relay` を作り直すので、古い読み取りは使われない。**ユーザーに、コマンド2 だけのやり直しを頼んだ**（`scripts/manual/e2e/s1.sh --op-ref-file ~/mrr-ref.*/ref`）。**その間、オーケストレーターは、この checkout を変えない。**
    - **S1 の2回目（2026-12-22T15:07Z。ユーザー。コマンド2 だけ）: 1周目（`--shapes-only`）は成功。2周目は、PR の作成（行 11）で止まった。** ユーザーが伝えた行: `e2e-s1: STOPPED (exit status 1). …`。記録の写し: `.git/orch-notes/M4-results/s1-try2/`（元は `bin/manual-results/s1-20261222T150740Z`、`bin/e2e-records/20261222T150756Z`、`bin/e2e-records/20261222T150823Z`。消さない）。
      - **1周目: 判定 `success`**（承認 1、hub 1、呼び出し 17。read の行は全部 ok。PR #97 の読み取りの形が、本物の答えで通った）。
      - **2周目: 判定 `stopped`**（承認 1、hub 1、呼び出し 36）。**issue の組（行 6〜10）は全部 ok**（作成、読み取り 6 つ、コメント、本文の更新、検索）。**行 11 `create_pull_request` が `unexpected`／`tool-error`、http_status は `none`**（= tool の誤りの文が、決まった形（欄の誤りの一覧が空）ではない。権限の 403 の決まった形なら `permission-403` になるので、それではない）。PR と review の組の 20 行は `not-run`（dependency）。回収: issue 1 を閉じた（`recovered issue 1`）。片づけ `done`。
      - **D1 の順の確かめ（オーケストレーター。読み取りだけ）: 残りなし。** 動いているプロセスなし、`mcp-repo-relay-srv-` のコンテナ 0。E2E リポジトリ: issue は #1 だけ（closed、`e2e` ラベル、コメント 1）、PR は、過去も含めて 0（`creating pr` に `created` がないが、作られていない）。`main...e2e-fixture` は ahead 1（`fixture.txt` 1 つ）、ruleset 0。
      - **原因の見立て（確定ではない。誤りの文は、記録にも端末にも出ない = 書き込みの行の答えは、端末に出さない作り）: PAT に Contents: Read がない。** private のリポジトリで、fine-grained の token が Pull requests: write だけだと、PR の作成が 422（`not all refs are readable`。欄の誤りつき）になり、Contents: Read を足すと通る、という報告が、複数の公開の PR にある（GitHub の公式の文書には、ない。権限の表は Pull requests: write だけ）。記録とも合う（private、決まった形でない誤り、status なし）。v2.3.0 の `create_pull_request` は、`draft` と `maintainer_can_modify` を、いつも送る（false）。ハーネスが送るのは `title`、`body`、`head`、`base` だけ。
      - **決まりとの関係: 設計メモ §3.8 と手順書 §8.5 は、「`unexpected` の行では、権限を変えない」。** ここは、決まりが想定していなかった場合（GitHub が、足りない権限を、403 でなく 422 で返す）。**ユーザーに聞いた: (A) 今回に限り、Contents: Read だけを足して、コマンド2 をやり直す（推奨）／(B) 権限は変えず、先に、422 を決まった語で記録する直しを入れて、原因を記録で確かめる。** A で通ったら: README §14.4 の推奨に Contents: Read を入れる（新しい D。P7）。どちらでも、P6 に足す: **決まった形でない tool の誤り（欄の誤りつきの 422 など）を、決まった語と status で記録する**（PR #97 の D102 では、ここが読めなかった）。
      - Codex の broker（PR #97 のレビューの残り。pid 24396）に SIGTERM を送った。
      - **ユーザーの決定（2026-12-23）: (A)「Contents: Read を足す」。** 「`unexpected` の行では、権限を変えない」の決まりの、今回に限る例外（理由: GitHub が、足りない権限を 422 で返す場合を、決まりが想定していなかった。足すのは読み取りだけ）。**足すのは Contents: Read-only だけ**（Contents: write、Actions: write、Administration、Secrets、Workflows は足さない）。PAT を変えるのはユーザー。**オーケストレーターの決め: 手順書 §8.5 の「足す権限」と「次に走らせるもの」の2つの指示を、1つにまとめて渡した**（手作業を減らすため。前提は、先に確かめた: main は `cce6d25` で origin と同じ、動いているものなし、コンテナ 0、E2E リポジトリの open は 0、PR は過去も含めて 0、参照のフォルダは1つ）。走らせるのは、コマンド2 の全部（`--only` は使わない。行 11 より後の PR と review の行を、まだ1度も通していないため）。**その間、オーケストレーターは、この checkout を変えない。** 通ったら: README §14.4 の推奨に Contents: Read を入れる（新しい D。結果の PR か P7 で）。また行 11 で止まったら: 権限は、そのままにして（外すかは、後で決める）、(B) の直しに進む。
    - **S1 の3回目（2026-12-22T15:17Z。ユーザー。PAT に Contents: Read を足した後。画面の写しで、権限 6 つ（Actions RO、Commit statuses RO、Contents RO、Issues RW、Metadata RO、Pull requests RW）、Account 0 を確かめた）: 1周目は成功。2周目は、掃き出し（行 0）で止まった。何も書いていない。** ユーザーが伝えた行: `e2e-s1: STOPPED (exit status 1). …`。記録の写し: `.git/orch-notes/M4-results/s1-try3/`（元は `bin/manual-results/s1-20261222T151746Z`、`bin/e2e-records/20261222T151755Z`、`bin/e2e-records/20261222T151822Z`）。
      - **止まった理由: 2回目の run（印 `20261222T150830Z-30f19294`）の `creating pr` が、未解決のまま**（番号も、`settled` も、`notcreated` もない）。掃き出しは、その印で PR を探し、ちょうど1件でなければ止まる（0 件だった = `BlockMarkerSearch`）。設計どおり（メモ §3.9、D1 の 3）。行 6 以降は、全部 `not-run`（`stopped`）。**Contents: Read が効いたかは、まだ分からない**（行 11 に届いていない）。
      - **オーケストレーターの見落とし: 2回目の後、`creating pr` に `created` がないことは見たが、「次の run の掃き出しを止める未解決の作成」として扱わなかった**（D1 の 3 を、当てはめそこねた）。そのために、ユーザーの実行が1回、無駄になった。**次から: 止まった run の記録に、番号のない `creating` があれば、次の run の前に、決着（`--settle` か `--settle-none`）を先に頼む。**
      - **決着の指示の確かめ（手順書 §8.6.3 の 1〜3。記録の全部で）: 満たす。** 印 `20261222T150830Z-30f19294` は、記録 `20261222T150823Z` に、ちょうど1つ。種類は pr、番号は、どの記録にもない。`settled`、`notcreated`、`swept` の行は、どの記録にもない。その run は `end normal`。動いているプロセスなし、コンテナ 0。記録は 5 つとも読めて、`end normal`。E2E リポジトリ（読み取りだけ）: PR は、過去も含めて 0。issue は #1（closed）だけ。
      - **ユーザーに頼んだ（1行にまとめた）: `run.sh --settle-none 20261222T150830Z-30f19294 pr` が 0 で終わったときだけ、続けて `s1.sh`**（`&&`）。`--settle-none` の問い（リポジトリを見て、その印の PR がないことを確かめたか）のために、ユーザーが、GitHub の画面で、PR の一覧（open と closed）が空であることを見る。**その間、オーケストレーターは、この checkout を変えない。**
    - **S1 の4回目（2026-12-22T15:22Z。ユーザー。決着の run → `s1.sh`）: 決着は成功、1周目は成功、2周目は、最後まで走って、判定 `failed`（`stopped` ではない）。** ユーザーが伝えた行: `e2e-s1: STOPPED (exit status 1). …`。記録の写し: `.git/orch-notes/M4-results/s1-try4/`（元は `bin/manual-results/s1-20261222T152239Z`、`bin/e2e-records/20261222T152222Z`（決着）、`20261222T152245Z`（1周目）、`20261222T152306Z`（2周目））。
      - **決着の run: `settled pr [… 20261222T150830Z-30f19294] none`、判定 `success`。**
      - **2周目: 承認 1、hub 1、呼び出し 64。issue #2 と PR #3 を作り、回収した（`recovered issue 2`、`recovered pr 3`）。** **行 11 `create_pull_request` は ok = Contents: Read を足したら通った**（足す前後の違いだけが根拠。誤りの文は読んでいない）。PR と review の行（11〜21）は、下の 15 の前半を除いて、全部 ok（GraphQL の行、19、20 も）。行 13 `get_check_runs` は `unfixable-403`（403。README §14.4 の見込みどおり。失敗に数えない）。追加の段: `wait-idle` は `passed`。
      - **失敗は 3 つ:**
        - **行 10 `search_issues`: `unexpected`／`no-match`**（作った issue が、検索に出なかった。2回目の run では、同じコードで ok だった）。見立て: 検索の索引の遅れ（1回しか読まない作り）。直し: 上限つきの読み直し。
        - **行 15 `update_pull_request` の draft（前半 = draft にする）: `unexpected`／`tool-error`**（後半 = 戻すは ok。PR #3 は、いま `draft: false`）。v2.3.0 は、GraphQL の `convertPullRequestToDraft` を使う【読んだ】。見立て: private のリポジトリで、アカウントのプランが draft の PR を支えていない（確かめていない。`gh api user` では、プランが見えない）。**ユーザーに、プランを聞いた。**
        - **追加の段 `kill-upstream`（#50）: `failed`。** 承認は 1 のまま、hub も 1 のまま、kill から片づけまで、6 秒以内。どの形の失敗かは、記録にない（端末の `--kill-upstream:` の行にある）。見立て（確定ではない）: kill の直後の `tools/list` が、hub が upstream の終了に気づく前に届き、502（`upstream_unreachable`）になった（D66 が「M4 で、実際に起きるかを見る」とした場合。S2 の #33 の実測では、気づくまでに数十 ms ある）。または、D64 の「session を持つ upstream では、起動し直さない」。**ユーザーに、端末の `--kill-upstream:` の行を聞いた。**
      - **D1 の終わりの確かめ（オーケストレーター。記録の全部と、E2E リポジトリの読み取り）: 3 つとも空。** 残っている番号: なし（issue #1、#2 と PR #3 は、どれも closed、`e2e` ラベルつき。PR #3 は merge されていない、`e2e-fixture` → `main`、同じリポジトリ。review は 2 つとも submitted（pending なし））。番号のない未解決の作成: なし（2回目の PR は `settled … none`。ほかは、番号と `recovered` がある）。答えのない write: なし。branch の先頭は変わらない（`main` `d2ec7ef`、`e2e-fixture` `b0b8324`）。動いているプロセスなし、コンテナ 0。
      - **ユーザーが渡したもの（2026-12-23）: 端末の `--kill-upstream:` の行と、プラン（Pro）。** 行は、`killed <ID>` → `approve the 1Password prompt now …` → `tools/list after the kill: answered with an error (0 ms)` → `the hub is the same as before the kill`。**= kill の 0 ms 後に送った要求が、hub が upstream の終了に気づく前に届いた**（D66 の窓に、ハーネスが自分で入った。製品の不具合ではない。#50 が見たいのは、hub が終わった後の要求）。**行 15: プランのせいではなさそう。** fine-grained の PAT は、Pull requests: write があっても、`convertPullRequestToDraft` を FORBIDDEN で断られる、という報告が、複数の公開の PR にある（公式の文書には、ない。確かめるのは、次の run）。後半が ok だったのは、draft でないので、何も呼ばなかったため、と読める。
      - **直しを、新しいワーカー（`a51568d8f8fc2f255`。ブランチ `m4-e2e-s1-fixes`）に頼んだ（2026-12-23）。** 依頼文は `.git/orch-notes/briefs/M4-e2e-s1-fixes.md`。(A) 行 10 の、上限つきの読み直し。(B) 決まった形でない tool の誤り（欄の誤りつきの REST、GraphQL の権限の断り）を、決まった語で記録する。行 15 の前半が、GraphQL の権限の断りなら、失敗にしない（`unfixable-403` と同じ扱い）。(C) kill-upstream は、hub が終わるのを待ってから送る。追加の段の失敗の形を、記録に残す。D66 に注（製品は変えない）。(D) **format 2 の記録（ユーザーの checkout に 8 つ）を、これからも読めること**と、記録のフォルダを読むだけで確かめる opt-in のテスト（run を頼む前に、オーケストレーターが流す）。(E) 推奨の権限に Contents: Read（README §14.4 ほか。新しい D）。届いたら: 差分とテストで確かめる → merge を聞く → opt-in のテストで、実物の記録を確かめる → ユーザーに、もう一度の run を頼む。
      - **PR #98（`m4-e2e-s1-fixes`。draft。先頭 `57152c9`。コミット 1、署名あり。CI 成功。27 ファイル、+1495／-143。CI の workflow の変更なし）が届いた（2026-12-23）。** 行 10: 10 秒おき、最大 8 回、80 秒まで。語（新しい D104）: `tool-error:validation`、`tool-error:field-errors`、`tool-error:graphql-permission`。行 15 の前半が、GraphQL の権限の断り（文の全体が一致）なら `unfixable-403`。kill-upstream: hub のプロセスが終わるのを、約 10 秒まで待ってから送る。`extra` の行の 4 つ目の欄に理由。format は 2 のまま。D103（推奨の権限に Contents: Read）。D66 に注。雛形 `internal/preset/github.toml.example` は、注釈の行だけ変えた。**ワーカーがソースで読んだこと: v2.3.0 は、422 を書き直す（3桁も URL も落ちる）= 2回目の行 11 の `none` と合う。** 取ったファイルの結果の末尾に、また、システムの通知を装った文（従っていない）。報告と確かめは `.git/orch-notes/M4-e2e-s1-fixes-report-1.md`。
      - **オーケストレーターの確かめ（Codex には出していない。理由: テストの道具だけの変更で、テストでない差分は、全部自分で読める量だった）:** 先頭、署名、CI、範囲、差分に公開に差し支える文字列がないこと。テストでないコードの差分を全部読んだ。コンテナと Mac でテストを流した（通過）。**`TestRecordsFolder` を、実物の `bin/e2e-records` に流した: 8 つとも読める、掃き出しを止めるものはない。** stub の `op` は呼ばれていない。**merge を、ユーザーに聞いた。**
      - **PR #98 を merge した（2026-12-23。ユーザーの確認「merge する」。merge commit `0c2d84a`、先頭 `57152c9` を指定）。** main の中身は、PR の先頭と一致（違いは `progress.md` だけ）。変わったファイルは、PR の 27 と同じ。main の CI（run 51185307536）は成功（`gh run view` で確かめた）。リモートのブランチは消した。**ワーカー `a51568d8f8fc2f255` の worktree とローカルのブランチは、残してある**（次の run の結果で、直しを頼むかもしれないため。済んだら消す）。
      - **merge の後の確かめ（main から）:** `TestRecordsFolder` を、実物の `bin/e2e-records` に流した（8 つとも読める、掃き出しを止めるものはない。stub の `op` は呼ばれていない）。前提: main は clean で origin と同じ、動いているプロセスなし、コンテナ 0、参照のフォルダ 1 つ（0700、ファイル 0600。中身は読んでいない）、E2E リポジトリは open 0、branch の先頭は変わらない、private のまま。**ユーザーに、コマンド2（`s1.sh`）を頼んだ。**
      - **次の run で見るもの:** 行 10、行 15 の前半の語、`extra kill-upstream` の結果と理由、2回目の承認。
      - **S1 の5回目（2026-12-22T22:42Z。ユーザーの報告は `e2e-s1: DONE.` の行だけ）: 成功。** 記録は `bin/e2e-records/20261222T224257Z`（形の段。`success`、17 回）と `20261222T224320Z`（全体。**`verdict success`、`end normal`、`cleanup done`**、64 回、`unfixable-403` 2、`not-run-dependency` 0）、`bin/manual-results/s1-20261222T224246Z`（`shapes_exit 0`、`full_exit 0`、`interrupted 0`）。控えは `.git/orch-notes/M4-results/s1-try5/`。
        - **行 10: `ok`**（1006 ms）。**行 15 の前半: `unfixable-403`、理由 `tool-error:graphql-permission`** = 見立てのとおり、fine-grained の PAT は、draft にする GraphQL を、権限で断られる（文の全体が一致した）。後半は `ok`。行 13 の `get_check_runs` は `unfixable-403`（403。前と同じ）。ほかの行は、全部 `ok` か `expected-rejection`。
        - **追加の段: `wait-idle passed`、`kill-upstream passed`**（= hub が終わった後の `tools/list` に答えが返り、新しい hub が1つ動いた。#50 と #52）。追加の段は 22:44:04 → 22:45:56（112 秒。うち 100 秒は待ち）。
        - **承認の数: ユーザーの答えは 1**（`count approvals 1`。`hubs 1` は、追加の段の前の数）。見込みは 2 だった（kill の後の hub で、もう1回）。= 起動し直した hub の `op` に、ダイアログが出なかったらしい（同じ端末からの `op` は、承認がしばらく残る、という 1Password の動きと合う。確かめてはいない）。ユーザーには、聞き直さない（run の終わりの問いに、本人が答えた数が、記録にある）。#50 の「期待する結果」の文（承認が出て）は、結果の PR で直す。
        - 作ったもの: issue #4、PR #5。どちらも `recovered`。
      - **D1 の終わりの確かめ（5回目の後。記録の全部と、E2E リポジトリの読み取り）: 3 つとも空。** open は 0。issue #1、#2、#4 と PR #3、#5 は、全部 closed、`e2e` ラベルつき。PR #5 は merge されていない、draft でない、`e2e-fixture` → `main`、同じリポジトリ、review は 2 つとも submitted。branch の先頭は変わらない（`main` `d2ec7ef`、`e2e-fixture` `b0b8324`）。private のまま。動いているプロセスなし、コンテナ 0。`TestRecordsFolder`: 10 件とも読める、掃き出しを止めるものはない。stub の `op` は呼ばれていない。
      - **= S1 は済んだ。M4 の残り: 結果の PR**（S2、leftover、pre-s1、opcheck、E2E の結果を、伏せ字にして `docs/` へ。README の M4 の完了。draft の変更を「できない」に入れるか。#50 の承認の数の書き方。J11(b)／D23 は、S1 からは材料がない）、ユーザーに聞くこと（D66。推奨は「変えない」）、P6、P7、S3 の宿題。ワーカー `a51568d8f8fc2f255` の worktree とローカルのブランチは、追加の直しが要らなくなったので、消した。
      - **結果の PR を、新しいワーカー（`a67006bcd9a5ab1a9`。ブランチ `m4-results`）に頼んだ（2026-12-23）。** 依頼文は `.git/orch-notes/briefs/M4-results.md`。文書だけ（新しい結果の文書、`docs/manual-test.md` の結果と #50 の承認の言い方、README の M4 の済んだ項目・権限の検証の結果（`get_check_runs` と、draft にする変更）・Docker の前提の注・D66 の注）。M4 の完了とは書かない（S3 が、まだ）。D74 の勧めを変える材料が出たら、README を変えずに報告して止まる。届いたら: 差分を全部読む（伏せ字、数の照らし）→ merge を聞く。
      - **承認の数の訂正（2026-12-23）: 5回目の `count approvals 1` は、ユーザーの数え違いだった**（本人の申し出）。ユーザーが、確かめ直しの run を1回行った（`run.sh --only read --kill-upstream`。読み取りだけ。オーケストレーターが、引数の決まり（`plan.go`）で通ることを読んでから、頼んだ）。記録は `bin/e2e-records/20261222T225241Z`（控えは `.git/orch-notes/M4-results/s1-recheck-kill/`）: `verdict success`、呼び出し 19、`extra kill-upstream passed`、**`count approvals 2`** = 見込みのとおり、起動し直した hub で、承認が、もう1回出る。**上の箇条の「ダイアログが出なかったらしい」「#50 の文を直す」は、取り消す**（#50 の期待は、実測と合った）。終わりの確かめ: E2E リポジトリは open 0、項目は 5 のまま、branch の先頭は変わらない。動いているプロセスなし、コンテナ 0。`TestRecordsFolder`: 11 件とも読める、掃き出しを止めるものはない。結果の PR のワーカーに、訂正を送った（SendMessage）。
      - **ユーザーに聞いた（2026-12-23）: D66（upstream が終わった直後の要求を、relay が送り直すか）。** 推奨は「変えない」（今回は、ハーネスが作った間合い。ふだんの利用での頻度は、分からない。5回目は、hub が終わるのを待ってから送って、答えが返った）。**→ ユーザーの決定（2026-12-23）: 「変えない」。** D66 は、そのまま。結果の PR のワーカーに、README の D66 の注に決定を書くよう、伝えた（SendMessage）。
      - **PR #99（`m4-results`。draft。先頭 `df11d7c`。コミット 1、署名あり。CI 成功。5 ファイル、+383／-71。文書と、雛形の注釈の行だけ）が届いた（2026-12-23）。** 新しい `docs/results/m4.md`（回ごとの環境と合否、S1 の経過、5回目の 65 行の表、終わりの確かめ、未実施、分かっていること）、`docs/manual-test.md` の実測の欄、README（Status、§7 の権限、§11、§12 の M4 = 「進行中」、§14.3、§14.4 の「この権限で通らない操作」、D66 の注に決定）。報告と確かめは `.git/orch-notes/M4-results-report-1.md`。
        - **オーケストレーターの確かめ（Codex には出していない。文書だけで、全部読める量。数は記録と照らした）:** 先頭、署名、CI、範囲。足した行に、公開に差し支える文字列はない。結果の文書の全部と、差分の全部を読んだ。数（65 行の内訳、記録 11 件、S2 61、leftover 13、pre-s1 18、opcheck 7／4／7、#33 の 20 個の値）は、記録と合う。
        - **#33 で、窓を捉えていた（前の箇条に書いていなかった。オーケストレーターの読み落とし）:** Docker Desktop で、コンテナが終わる 15 回の全部で、host の port が、`docker run` の終わりが見えるより 19.5〜44.5 ms 前に空いた（終わりを受け取る遅れを含む）。#32（起動のときは Docker が port を持ち続ける）は、想定のとおり。= §7 が「ありうる」とした、運転中と終了のときの窓が、docker にある。手順書は「窓が見つかったら、§7 と D52 を直し、docker の窓への手を決める」。**PR #99 は、§7 の行、D52、D74 を変えていない（「まだ決めていない」と書いてある）。**
        - **ユーザーに聞いた: (1) D74 と窓の扱い**（推奨: 実測と残る危険を書き、勧めは中立のまま、GitHub のプリセットは docker のまま。窓を閉じる手は、M5 の前の候補に送る）。**(2) PR #99 の merge**（推奨: 決定を PR に足し、オーケストレーターが確かめてから merge）。
        - **ユーザーの決定（2026-12-23。AskUserQuestion。2つとも、推奨どおり）: (1) 中立のまま、危険を書く**（README に実測と残る危険。exec も docker も勧めない。GitHub のプリセットは docker のまま。窓を閉じる手の設計は、M5 の前の候補）。**(2) 決定を PR #99 に足してから merge**（オーケストレーターが、差分と CI を確かめてから。もう一度の確認は、挟まない）。
        - 同じワーカーを再開して、頼んだ（SendMessage）: §7 の行、新しい D、D74 と D52 の注、§12・結果の文書・手順書の「まだ決めていない」の直し、`docs/runbooks/README.md` の 13 行目の古い文。届いたら: 差分と CI を確かめる → merge（head を指定）。
        - **PR #99 の直しが届いた（先頭 `549352c`。コミット 1 つ足した、署名あり。CI 成功）。** 新しい **D105**（docker 方式の port の窓: 実測と残る危険を §7 に書き、勧めは中立のまま。GitHub のプリセットは docker のまま。窓を閉じる手は、いまは入れず、設計を M5 の前の候補として残す）。D52 と D74 に注。§12 の M4、結果の文書、手順書、設計メモ §4.2 の頭、`docs/runbooks/README.md` の古い文を直した。オーケストレーターが、足した差分の全部を読んだ（公開に差し支える文字列なし）。
        - **PR #99 を merge した（2026-12-23。ユーザーの確認「決定を足してから merge」。merge commit `4ef9fdb`、先頭 `549352c` を指定）。** main の中身は、PR の先頭と一致（違いは `progress.md` だけ）。変わったファイルは、PR の 6 つと同じ。main の CI（run 51195186481）は成功（`gh run view` で確かめた）。ブランチ（remote、local）と、ワーカー `a67006bcd9a5ab1a9` の worktree を消した。open の PR は 0。
        - **M5 を始めるときに読むこと（README §12 の M5 の節には、まだ書いていない。ワーカーの提案）: docker の窓を閉じる手の設計は、M5 の前の候補（D105）。** 次に README を触る PR で、M5 の節に1行足す。
      - **M4 の残り（2026-12-23）:** (1) S3 の前の用意: S3 だけの節を直す PR（宿題は `.git/orch-notes/M4-P4-codex-2.md` の MF8、MF9、MF10、SF4、SF6 と、`M4-P4-codex-1.md` の S9 の残り）と、ユーザーの判断 4 件（#45／#46 の定義、#59 の行い方、host の確認の未測定の回、§9 の試しと token）。(2) P6（`op` 2.42.0 の文言、`notcreated` の条件、rate limit の語、揺れるテスト 2 つ、`pre-s1` の `send` の待ち）。(3) P7（README の締め、ライセンス）。(4) 振り返りのレポート（artifact）の更新。
      - **S3 を軽くする案を、読むだけのワーカー（`adc9df7907bcffa86`）に頼んだ（2026-12-23）。** 依頼文は `.git/orch-notes/briefs/M4-S3-inventory.md`。成果は `.git/orch-notes/M4-S3-plan.md`（項目の仕分け、M4 の完了条件を満たす最小の形、ユーザーの判断が要る点（選択肢と推奨つき）、作るもの、1枚の手順書の骨子）。届いたら: 読んで、判断点を、ユーザーにまとめて聞く（K1〜K4 と同じ進め方）。
      - **S3 の案が届いた（2026-12-23。`.git/orch-notes/M4-S3-plan.md`。143 行）。** 要点: ユーザーが起動するスクリプト1本（`scripts/manual/e2e/s3.sh`。約 20 分、承認 1 回の見込み【推測】）。slapex の使い捨ての複製（clone。remote を外す）の中で、`github-op-integrated` を relay に差し替え、本物の GitHub の server を read だけの設定、E2E 用の PAT で。host 4 つ（Dock からの Cursor、Claude Code、Codex、cursor-agent）に同じ質問を貼る。#45、§9、#59、#34 と「2セッション目で承認が出ない」を兼ねる。write の tool がないことと、hub が1つのままかは、スクリプトが見る。別のユーザー（#42〜#44）は `sudo -u nobody` の任意の1コマンド。#47、#48 はオーケストレーター。
      - **ユーザーの決定（2026-12-23。AskUserQuestion。4 つとも、推奨の案。L1〜L4）:**
        - **L1（S3 の形）: 複製で、読み取りだけ。** E2E 用の PAT。最初の host は Dock からの Cursor（#59 を兼ねる）。slapex 本体と、host の個人設定には触らない。J4 の「worktree で」を「複製で」に改める。外向きを止めない例外を、#45 と §9 に広げる（送る token は E2E 用の PAT だけ、のまま）。確かめたことになるのは「slapex の設定の形で、4 つの host から read ができる」まで（slapex 自身のリポジトリに届くことは、移行のとき）。
        - **L2（別のユーザー）: `sudo -u nobody` の1コマンド**（ユーザーが起動。約 3 分。アカウントは作らない）。
        - **L3（数日の利用のデータ）: 移行（M5 の後）の最初の数日で集める。** README §12 の M4 の該当の箇条（`hub.log` の量 = D78、`idle_timeout` の既定、#51、#60）を、M5 の後へ送る（範囲の変更）。
        - **L4（測り残し）: 「行わなかった」と記録**（#46、#35、#49、host の確認の未測定の回）。README の「まだ測っていない」は残す。
      - **ワーカー2人に、並行で頼んだ（2026-12-23）:**
        - **S3-host（`aa460758d54c832aa`。ブランチ `m4-s3-host`。依頼文 `.git/orch-notes/briefs/M4-S3-host.md`）:** `s3.sh`、前置きの sh、偽物でのテスト、`docs/runbooks/s3.md`、文書（README §10 に L1〜L4 の D、§12 の M4／M5（D105 の候補の1行も）、§13、手順書の S3 の節、`docs/test-doubles.md` §2.3、設計メモの注、結果の文書 §7）。host、本物の `op`、Docker は、動かさない。
        - **S3-agent（`ade3f563b948d00eb`。ブランチ `m4-s3-agent`。依頼文 `.git/orch-notes/briefs/M4-S3-agent.md`）:** `scripts/manual/other-user/run.zsh`（ユーザーが起動。本物の `sudo` は、ワーカーは実行しない。テストは偽の `sudo`）、`scripts/manual/keys/run.zsh`（オーケストレーターが実行。#47、#48。ワーカーが Mac で通してよい）。触るのは、その2つのフォルダだけ。
        - **届いたら:** 差分とテストを確かめる（`s3.sh` は、ユーザーの端末で host を起動し、複製を消すスクリプトなので、Codex のレビューを1回）。`keys/run.zsh` を、オーケストレーターが main から実行（merge の後）。merge を聞く → ユーザーに S3 を頼む（`docs/runbooks/s3.md`）。**先に確かめるとよい【推測】:** Dock からの Cursor に渡る PATH（初めから `docker` があれば、#59 の補完は「未測定」）、`sudo -u nobody` で相手役が動くか、承認が 1 回で済むか。S1 の参照のファイル（`~/mrr-ref.*`）が残っていること（2026-12-23 の朝は、あった）。
      - **PR #100（S3-agent。`m4-s3-agent`。draft。先頭 `0201f23`。コミット 2、署名あり。CI 成功。14 ファイル、+1084。全部 `scripts/manual/other-user/` と `scripts/manual/keys/` の下）が届いた（2026-12-23）。**
        - `other-user/run.zsh`（ユーザーが起動）: `sudo` を使う行は 2 つだけ（`/usr/bin/sudo -u nobody /usr/bin/perl - mrr-other-user` = 相手役。コードは標準入力で渡す。`/usr/bin/sudo -n -u nobody /bin/kill -TERM <pid>` = 相手役が終わらないときだけ。uid、開始時刻、自分の sudo の子孫であることを確かめてから）。相手役は、標準入力が閉じたときと、5 分で、自分から終わる。始めに、何に `sudo` を使うかを見せて `y` を聞く。最後の1行は `other-user: DONE. …`／`other-user: STOPPED (exit status N). …`。**先に、同じ checkout で `scripts/build-darwin.sh` と `scripts/test-darwin.sh ./internal/hub -- -test.run '^$'` が要る**（スクリプトは、自分ではビルドしない。オーケストレーターが行う）。
        - `keys/run.zsh`（オーケストレーターが実行）: #47（root、サブフォルダ、worktree、submodule、symlink の root）と #48。
        - **オーケストレーターの確かめ（Codex には出していない。`sudo` の行と、相手役の perl（112 行）、`items.zsh`（321 行）、偽の `sudo` を、全部読んだ。相手役は、socket だけを扱い、ファイルを書かず、何も起動しない）:** 先頭、署名、CI、範囲、公開に差し支える文字列なし（ダミーの token だけ）。**偽物でのテストを、ワーカーの worktree で、自分で流した: other-user 32 場面・351・BAD 0、keys 12 場面・101・BAD 0。** stub の `op` は呼ばれていない。本物の `sudo` は、だれも実行していない。
        - **確かめていない【推測】:** `nobody` で perl が動き、bind できるか。本物の `sudo` が、標準入力と標準出力をパイプのまま渡すか。2回目の `sudo -n` が、パスワードなしで通るか。wildcard の listen で、macOS のファイアウォールのダイアログが出るか。
      - **#48 で、製品の不具合が見つかった（2026-12-23。ワーカーが見つけ、オーケストレーターも `keys/run.zsh` で再現した: pass 12、fail 2）。** 大文字と小文字を区別しないボリュームで、(1) ディスク上の名前が `repo` のフォルダを、別のフォルダから `--root …/REPO` で指定したとき、(2) `cd …/REPO` のシェルから `--root` なしで起動したとき、hub が起動を拒み（`errKeyMismatch`）、relay は終了コード 1。黙って誤動作はしない、残るものもない。手順書 #48 の期待（「壊れはしない」）と違う。**原因（コードで読んだ）:** relay は hub を `cmd.Dir = o.Root` で起動するが、環境は relay 自身の `PWD` のまま。hub の `os.Getwd()` は、`PWD` が同じフォルダなら `PWD` の綴り、違えば OS の綴りを返すので、relay が決めた root の綴りとずれる。
        - **オーケストレーターの決め（合意済みの方針の範囲内。key の規則は変えない）: relay が hub を起動するとき、hub の環境の `PWD` を root に揃える。** 採らない: root をディスク上の綴りに正規化する（key の規則 = README §6.1 を変える。設計の変更）。綴りごとに別の hub になる点は、残る（手順書 #48 の「記録するだけ」のとおり）。
        - **直しを、新しいワーカー（`a7bf2c46fe40c2e0b`。ブランチ `m4-hub-pwd`。依頼文 `.git/orch-notes/briefs/M4-hub-pwd.md`）に頼んだ。** Go とテストだけ（README と文書は、S3-host の PR と重なるので、触らない。D の文の案を、PR の本文に書いてもらう → 後で README へ）。運用コマンドの側の綴りの食い違いは、見つけても直さずに報告。届いたら: 差分とテスト → merge を聞く → main から `keys/run.zsh` を流して、14 件とも pass を確かめる。
        - **ユーザーに聞いた: PR #100 の merge**（#48 が fail のままでよい。スクリプトは、正しく fail を出している）。
      - **PR #100 を merge した（2026-12-23。ユーザーの確認「merge する」。merge commit `589f98c`、先頭 `0201f23` を指定）。** main の中身は、PR の先頭と一致（違いは `progress.md` だけ）。変わったファイルは、PR の 14 と同じ。main の CI（run 51203845456）は成功（`gh run view` で確かめた）。リモートのブランチは消した。**ワーカー `ade3f563b948d00eb` の worktree とローカルのブランチは、残してある**（ユーザーの `other-user/run.zsh` の実行の後に、直しを頼むかもしれないため）。
      - **PR #101（S3-host。`m4-s3-host`。draft。先頭 `53c8b82`。コミット 3、署名あり。CI 成功。15 ファイル、+1927／-39）が届いた（2026-12-23）。** `scripts/manual/e2e/s3.sh`（831 行）、`s3-front.sh`（前置き）、`s3-config.pl`（定義と host の設定を書く）、偽物でのテスト（`test/s3.sh`、`test/s3-fake/`。40 場面・458・失敗 0。`--real` は 1 場面・9）、`docs/runbooks/s3.md`（71 行）、文書（README §10 に **D106（L1）、D107（L2）、D108（L3）、D109（L4）**、§12 の M4 と M5、§13、D64 と D78 に注、手順書、結果の文書 §7、`docs/test-doubles.md` §2.3、設計メモの注）。`CLAUDE.md` の変更は要らない、という読み。**本物の host、`op`、Docker では、一度も動かしていない。**
        - ノートと違えた点: 質問は英語。偽 upstream の寿命は 3 時間。残ったコンテナは消さず、完全な ID を結果に書いて終了コード 3。state の `<key>` フォルダは消さない（`hub.log` が証拠）。host の終え方は `/exit`（効かなければ `/quit`）。
        - 見込み【推測】: 30 分ほど、承認 1 回。本番で初めて分かること: host の画面の文言、`/exit` が効くか、Cursor が承認を待つ秒数、Dock からの Cursor の PATH、ユーザーの側の別の GitHub の server（止められない）。
        - **オーケストレーター: 先頭、署名、CI、範囲、公開に差し支える文字列なし（ダミーだけ）を確かめた。Codex のレビュー（1回。`a2e4497759bcd763a`）に出した。偽物でのテストを、自分で流している。** レビューが届いたら: 直しを同じワーカーへ → merge を聞く。**#48 の直しの D（README §10）と、#47、#48 の結果は、この PR か、後の小さな PR で入れる。**
      - **PR #101 の Codex のレビュー（1回目。2026-12-23）: revise first**（must-fix 7、should-fix 5、nit 1。静的な読みだけ）。1件ずつと扱いは `.git/orch-notes/M4-S3-host-codex-1.md`。要点: (1) 複製の中の親フォルダが symlink だと、複製の外（host の設定など）に書きうる。(2) `repo` が差し替わると、別のリポジトリの hub を止めうる。(3) `y` で承認した `op`／`docker` と、host が起動した relay が実際に解決するものが、違いうる（前置きは記録するだけで、起動してしまう）。(5) `tools/list` の「9 個ちょうど」が、重複と続きのページを見ていない。(6) hub を見られなかったことを「ない」と扱う。(7) host の版の文字列を、そのまま summary に残す。(4) ビルドが `bin/darwin-test` を消す（`run.sh` と同じ既存の仕組み → should-fix に下げた）。8〜13 は、片づけの確かめ、selftest の語、Ctrl-C の後の案内、summary の保存の失敗、手順書のやり直しの枝。**全部、直す。** オーケストレーターも、`test/s3.sh` を自分で流した（40 場面・458・失敗 0）。Codex の broker（pid 3454）は、止めた。
        - **直しは、同じ作者（`aa460758d54c832aa`）を再開して頼んだ**（文脈は 30 万弱。スクリプトの中身を知っている利点を取った）。あわせて、文書の追加も頼んだ: D110（下の PR #102 の決め）、README §6.2 と `docs/design/m2-relay.md` §5.3 の `PWD` の注、手順書 #47／#48（`keys/run.zsh` に替えた。結果の欄は、まだ）、#48 の分かっていること（別の綴りの `--root` で起動した hub は、同じ綴りの `--root` を付けないと `stop`／`logs` で選ばれない）。3 で、解決の口がなければ、実装の前に止まって報告する決まり。
      - **PR #102（`m4-hub-pwd`。draft。先頭 `f25bf51`。コミット 1、署名あり。CI 成功。4 ファイル、+173／-5）が届いた（2026-12-23）。** `internal/relay/start.go` に `hubEnv(o.Env, o.Root)`（`PWD=` を全部除いて、`PWD=<root>` を1つ足す。21 行）、`types.go` はコメントだけ。`bindStateDir`、`state.Key`、`ResolveRoot` は変えていない。テスト: `TestStartPWD`（4 行）、`TestRelayRootSpelling`（6 行。大文字と小文字の 4 行は、Linux では skip）。ワーカーが、標準ライブラリ（go1.26.11）で読んだ: `os.Getwd` は `PWD` が `.` と同じなら `PWD` の綴り、`exec.Cmd` が `PWD` を足すのは `Env` が nil のときだけ。直しを外すと、`TestStartPWD` の 4 行と `TestRelayRootSpelling` の 3 行が落ちる（確かめて戻した）。`check`、macOS、`--race` は通過。
        - **運用コマンドとの食い違い（読んだだけ。直していない）:** `--root` なしなら、食い違わない（どれも `git` の出力から root を決める）。relay を `--root …/REPO` で起動した hub は、同じ綴りの `--root` を付けないと `stop`／`logs` で選ばれない（`doctor` には `--root` がない。`ps` と `stop --all` は root によらない）。→ 手順書 #48 に書く（PR #101 の直しに入れた）。
        - **オーケストレーターの確かめ（Codex には出していない。製品の差分は 21 行で、全部読んだ）:** 先頭、署名、CI、範囲、公開に差し支える文字列なし。**Mac で、新しいテストを `-test.v` で流した: 10 行とも PASS（skip なし）。** `internal/relay/...` と `internal/cli/...` も通過。stub の `op` は呼ばれていない。**merge を、ユーザーに聞いた。** merge の後: main から `scripts/build-darwin.sh` → `scripts/manual/keys/run.zsh`（14 件とも pass の見込み）。
      - **次（見込み）: ハーネスの直しを 1 つの PR にまとめる**（行 10 の読み直し、行 15 の扱い、決まった形でない tool の誤りと、追加の段の失敗の形を、決まった語で記録する）→ merge を聞く → もう一度の run で、判定 `success` を取る。#50 が製品の側の話なら、別に扱う（D66）。README §14.4 の推奨に Contents: Read を入れる（新しい D）。
      - **P6 に足す: PR の作成が、決まった形でない誤りで断られると、毎回、未解決の作成が残り、次の run の前に、決着の run が要る**（422 のような「作られなかった」と言える誤りを、決まった形として読めるようにすれば、減らせる。`notcreated` の条件（メモの作成の決まり）を広げる話なので、設計の変更として扱う）。
    - **これで、オーケストレーターの側の確かめ（K1、K3）は済んだ。残りは S1（ユーザーの回）:** ユーザーの「準備ができた」を待つ。聞いたら、オーケストレーターは、main の最新の checkout、image（pull しない。`scripts/dev-doctor.sh`）、`scripts/manual/pre-s1/run.zsh`（main から。#53〜#55）を確かめて、「始めてよい」と伝える。S1 の後: 記録を全部読んで、残りが空であることを確かめる（D1）。**結果の PR**（S2、leftover、pre-s1、S1 の結果を、伏せてから、`docs/` に。README の M4 の完了の記述も）。
    - **済み:** Codex の指摘を直す → **オーケストレーターが、`scripts/manual/s2/run.zsh` を、本物の Docker で実行する**（ユーザーの決定 K1。違いが出れば、この PR で直す。worktree `.claude/worktrees/agent-adcea2db96177809d` を残す）。`leftover` は、PR #94（`CLAUDE.md`）が main に入ってから。
  - **オーケストレーターの決め:** E2E の途中の、2つ目の端末での手作業（#16 の `ps`、`--pause-for-port` の port の持ち主、`respawns` の数）は、今回は行わない（`--pause-for-port` は付けない。Docker の側は S2 の #32 で見る）。ハーネスが自分で取る形にするのは、P6 の候補。
  - **届いたら:** 差分を読み、偽物でのテストを自分で流す → Codex に1回ずつ（スクリプトの、壊す操作の引数の出どころと、結果のファイルに出るもの）→ 直し → merge を聞く → **オーケストレーターが、S2、#53〜#55、#57／#58 を実行する** → ユーザーに `docs/runbooks/s1.md` を渡す。

**（前の状態）M4 の実装の PR は、全部 main に入った。開いている PR は、ない。次は、ユーザーの立ち会いの回（S2 と S1）。**

- **PR #92 を merge した（2026-12-22。ユーザーの確認「merge する」）。** merge の前に、head（`f93b435`）と CI の成功を読み直した。merge commit は `f1df18c`。main の、PR の4ファイルは PR の head と同じで、ほかのファイルは、merge の前の main と同じ（確かめた）。ブランチと、作者 `a1414699e92f012a2` の worktree は消した。**main の CI（run 50950614975。`f1df18c`）は成功した。**
- **次（ユーザーに伝えた）:**
  - **S2（Docker の前提。`op` なし、E2E リポジトリなし。見込み 1〜1.5 時間【推測】）は、いつ行ってもよい。** 前提は U5（image の pull）と U6（`scripts/dev-doctor.sh`）。`docs/manual-test.md` の §7.3 → §2 の #17〜#28、§3 の #32、#33、#38。
  - **S1（1Password と E2E。見込み 2.5〜3 時間【推測】）の前に、U1（#53〜#56 を、ユーザーが行い、結果を渡す。道具の関数が期待と違えば、オーケストレーターが直して、main に入れる）と、U2〜U7。** §7.2。**S1 は、オーケストレーターが同席する**（失敗のときは、止めて、渡す = §8.6。道を決める順は `.git/orch-notes/M4-P4-codex-2.md` の終わり。S1 の終わりに、記録の全部から、残っている番号、未解決の作成、遅れた write の見直しの3つが空であることを確かめる）。
  - **J9 の確かめ（2026-12-22）:** github-mcp-server の v2.3.x の patch は、出ていない（v2.3.0 の次は v2.4.0 の tag と、v2.4.1 の release = 2026-12-17）。v2.4.1 の release notes に、security の語はない（PR の auto-merge の tool が足されている。v2.4.0 の notes は読んでいない）。**v2.3.0 のまま。**
- **S3 の前に要るもの（新しい作業。まだ始めていない）:** S3 だけの節を直す PR（宿題は `.git/orch-notes/M4-P4-codex-2.md` の MF8、MF9、MF10、SF4、SF6 と、`M4-P4-codex-1.md` の S9 の残り。Cursor は既定で「未測定」）。ユーザーの判断4件（#45／#46 の定義、#59 の行い方、host の確認の未測定の回、§9 の試しと token）。設計メモの注（§3 の「記録のフォルダを退ける」、§7.2 と §11 の slapex の試し）。
- **P6 の候補（S1 の結果と合わせて）:** PR #91 の Known limits と、レビューの観測（下の「PR #91 を merge した」の箇条）。**P7:** README を M4 の後の形に。知見の還元の目標を README に（文面はユーザーに見せてから）。ライセンス（ユーザーの判断）。

**（経緯）2026-12-22: ユーザーの「再開する」で、作業を再開した。PR #91 の Codex の2回目の直しを、新しいワーカー `ae392c4beda027ecf`（`relay-worker`。記録の `"model"` は `claude-opus-5-6`。Agent の `model` なしで起動）に頼んだ。** 依頼文は `.git/orch-notes/briefs/M4-P2b-rev2.md`（指摘の正は `M4-P2b-codex-2.md`。mutation は M1、M2、M4、M5、S1、S2、S3 を名指し。報告に、`run.sh` と端末の出力で変わった文の一覧を求めた = PR #92 を合わせるため）。前の作者 `ad4762fa11ab3e116` の worktree（変更なし、origin と同じ）は消した。**報告が来たら:** オーケストレーターが差分で確かめる（3回目の Codex は出さない）→ main と合わせた tree で `scripts/dev.sh check` と `scripts/test-darwin.sh --race` → PR #92 を、変わった文に合わせる（新しいワーカー。前の作者 `afe534314068f0e36` は 5.5 なので再開しない）→ PR #92 に Codex を1回 → 2本の merge と、ユーザーに聞くこと4件を、まとめて聞く。
- **PR #91 の Codex の2回目の直しが届いた（2026-12-22。ワーカー `ae392c4beda027ecf`）。先頭 `a627c79`（tree `2ca7d215fdbb`）。コミット3つ（署名あり）。CI は成功（run 50925335183）。** 報告の写しは `.git/orch-notes/M4-P2b-report-2.md`（1件ずつの対応、変わった文の一覧、mutation、ワーカーが自分で決めたこと）。変更は 14 ファイル、+1312／-332（テストが約 700 行。新しいファイルは `harness/relays.go`、`harness/extras.go` と、そのテスト）。
  - **オーケストレーターが確かめたこと:** head、CI、署名を読んだ。**テスト以外の差分を、全部読んだ**（`rpc.go`、`drive.go`、`end.go`、`relays.go`、`extras.go`、tag つきの2ファイル、`run.sh`、芯の2ファイル）。M1（`stage(StageSweep)` の後の `goOn`）、M2（`launchRelay` が、initialize の前に一覧へ載せる。`endAll` が、終わりを見られなかったものを残す）、M3（番号のない作成の案内。**write の step で番号の引数がないのは、2つの作成だけ**なので、案内の分かれ方は合っている）、M4（`waiter.unanswered`、`notSentError`、`Client.Usable`）、M5（答えを取った時点で ctx を見る。`writeDeadline`）、S1（`End(ctx, …)`）、S2（`RunExtras`。追加の段は別の waiter）、S3（`requestID`）、S4（`This run:` の一覧が、フラグごとに変わる）は、コードの上で、指摘の扱いのとおり。**`scripts/test-darwin.sh --race`（全部。18 パッケージ）を、`a627c79` で、オーケストレーターが流して通した**（stub の `op` の記録はない）。PR の本文とコミットに、ホームのパスや `.git/orch-notes` の写しはない。main と合わせた tree での `check` は、PR の CI（merge の結果で走る）が受け持つ（main の側の、その後の変更は、`progress.md` とワーカーの定義だけ）。
  - **見つけた小さな点:** (1) `This run:` の、期限のない待ちの項目に句点がなく、次の文に続いて読める → **同じ作者に直しを頼んだ**（1コミット。手順書に写す前に）。(2) kill の後、`tools/list` の最中に Ctrl-C が来ると、記録は `kill-upstream not-run` になる（コンテナは kill 済み。端末には出る。ワーカーの決め「Ctrl-C でやめた検査は not-run」。そのまま受け入れる）。(3) 期限が切れた瞬間に取った行が server の要求（ping）だと、答えずに捨てる（その要求は「答えなし」で、run は止まる。そのまま受け入れる）。
  - **ワーカーの「判断してほしいこと」への答え:** 復旧用の relay の承認の待ち（1回目の Ctrl-C で抜けない）は、そのまま（復旧を途中でやめないため。説明の文に書いてある）。
  - **(1) の直しが届いた: PR #91 の先頭は `e94c6cf`**（tree `ab3850f63668`。`run.sh` の該当の文だけ、+7／-4。署名あり。CI は成功 = run 50926875305。差分はオーケストレーターが読んだ）。**PR #91 は、オーケストレーターの確かめが済んだ状態**（merge は、PR #92 と合わせて、ユーザーに聞く）。作者 `ae392c4beda027ecf` の worktree（`.claude/worktrees/agent-ae392c4beda027ecf`）は、merge まで残す。
  - **PR #92 を合わせる新しいワーカー `ab9fd15d9d7a9567f` を起動した**（依頼文は `.git/orch-notes/briefs/M4-P4-sync2.md`。相手は `e94c6cf`。引用している端末の行と `run.sh` の文を、全部、コードと照らすことを求めた。前の作者 `afe534314068f0e36` の worktree は消した）。**報告が来たら:** 差分と CI を読む → PR #92 に Codex を1回（`codex:codex-rescue`。読むだけ）→ 指摘を仕分けて、同じワーカーに戻す → 2本の merge と、ユーザーに聞くこと4件を、まとめて聞く。
- **PR #92 の Codex の1回目（2026-12-22）: revise first**（must-fix 10、should-fix 10、nit 3。範囲の外として、PR #91 のコードに 6 点）。「主な妨げは §8.6 と §8.7（失敗と回収の手順）。いまの文に従うと、関係のない item を閉じる、後の掃き出しが要る記録を消す、手がかりを消した後にコンテナが残る、がありうる。ふつうの E2E の順は、おおむね正確。§8 に、まるごと作り話の引用は、見つからなかった」。**1件ずつと扱いは `.git/orch-notes/M4-P4-codex-1.md`（全部直す）。** 中継役は終わっている（broker が1つ残る。次の Codex の後に止める）。
  - **扱いの原則:** 手順書は、失敗したときの最後の守り。手で閉じる手順は、ハーネスが確かめていることより弱くしない（あいまい、印なし、知らない印は、出どころが分かるまで触らない）。記録（`bin/e2e-records`）は、動かさない、消さない。コンテナ、プロセス、フォルダは、その手順が作ったと確かめられたものだけを止める、消す。
  - **オーケストレーターの決め（合意済みの方針の範囲内）:** (M9) #45〜#46 は、案 (b)（偽 upstream）を、実行できる既定の道として書き切る。案 (a) と §9 の本物の image の試しは、「ユーザーの決定の後に限る」と書く（範囲は、もともとユーザーに聞く2件）。**host に見せる read だけの定義には `"X-MCP-Readonly" = "true"` を入れ、prompt の前に、write の tool が出ていないことを確かめる**（J4 を、設定で守る）。(M10) slapex のリポジトリには、ファイルを作らない、変えない（定義は、リポジトリの外のファイルを `--config` で）。(S10) #36（Intel の Mac）は、先送りと書く。
  - **PR #91 のコードへの 6 点: 5 点を、作者 `ae392c4beda027ecf` に、小さな3回目の直しとして頼んだ**（掃き出しの後に未回収があれば、新しい作成に進まない。同一性の失敗の案内の言い切りと、`--op-ref-file` の抜け。期限が来た補助のコマンドが走り続けることを、文で。defer の中の abort でも `FAIL:` の語を出す。#50 の成功の行が、`ps` にない respawns を指している）。回収用の relay の行に、Ctrl-C の説明も足す。Actions のやり直しがないことは、Known limits に足すだけ。**届いたら、オーケストレーターが差分で確かめ、変わった行を、PR #92 のワーカーに知らせる。**
  - **PR #91 の3回目の直しが届いた: 先頭 `d7caab2`**（tree `235580ef851e`。コミット1つ、署名あり。8 ファイル、+134／-30。CI は成功 = run 50931800746。芯と `run.sh` は変えていない）。**オーケストレーターが、テスト以外の差分を読んで確かめた:** 掃き出しの後に `d.s.Unrecovered()` があれば、決まった行を出して `Stop` し、作成に進まない。案内の文（言い切りをやめた。`--op-ref-file <file>`）。`CommandLeft`（期限が来たコマンドは、止めずに残したと、決まった行で言う。プログラムの名前と最初の引数だけ）。`Deferred` が `RunExit` を返し、`r.fails` に通る。#50 の成功の行は、state のフォルダの `respawns` と `hub.log` を指す。回収用の relay の行に、Ctrl-C の説明。Actions のやり直しがないことは、PR の本文の Known limits に。変わった文の一覧は `.git/orch-notes/M4-P2b-report-2.md` の「追記2」。**変わった行を、PR #92 のワーカーに知らせた。** **最終の先頭 `d7caab2` で、`scripts/test-darwin.sh --race`（全部。18 パッケージ）を、オーケストレーターが流して通した**（stub の `op` の記録はない）。**PR #91 は、オーケストレーターの確かめが済んだ状態**（merge は、PR #92 と合わせて、ユーザーに聞く）。
  - **PR #92 の直し: 新しいワーカー `a015e63fc7acaa018` に頼んだ**（依頼文は `.git/orch-notes/briefs/M4-P4-rev1.md`。前のワーカー `ab9fd15d9d7a9567f` は文脈が 33 万を超えたので替えた。その worktree は消した）。**直しの後、Codex の2回目を1回**（回収の手順が作り直しになるため）。
- **PR #92 の Codex の2回目（2026-12-22）: また revise first**（1回目の 23 件は、closed 6、partly 17。新しい must-fix 10、should-fix 7、nit 3。範囲の外として、コードに C1〜C5）。「残る妨げは、最後の守りそのもの: §8.6 と §8.7 は、まだ、食い違う指示を許し、不完全な証拠を十分として扱う所があり、手元の片づけが確かめられる前に、証拠を捨てうる」。**1件ずつと扱いは `.git/orch-notes/M4-P4-codex-2.md`。**
  - **オーケストレーターの決め（作り方を変えた。合意済みの方針「止まって、ユーザーに見せる」と J2 の範囲内。ユーザーに伝えた）:**
    - **D1（止めて、渡す）:** 2回のレビューで must-fix が 10 件ずつ出た。失敗のときの手順書が、ハーネスの出しうる終わり方の全部に、その場で従える手順を書き切ろうとして、書くほど誤りうる文が増えている。**判定が `success` で終了コード 0、でない run の後の既定の動きを、「止める。GitHub の上で何も変えない。記録を動かさない。書き込みのある次の run を始めない。決まった事実をオーケストレーターに渡して、次の一手の指示を待つ」にする。** オーケストレーターが、記録（checkout の `bin/e2e-records`。許した欄だけ）、コード、E2E リポジトリ（読むだけ）を見て、次の一手を1つだけ返す。§8.6 の、場合を選ぶ表と場合ごとの手順、§8.7 の、signal を送る／探して止める／フォルダを消す手順は、手順書から外す。手で何かを変えるのは、オーケストレーターの指示があるときだけで、そのときの確かめ（例外なし）は残す。**S1 の終わりに、オーケストレーターが、記録の全部から、残っている番号、未解決の作成、遅れた write の見直しの3つが空であることを確かめる。** 道を決める順は、`M4-P4-codex-2.md` の終わり。
    - **D2（S3 は後で）:** S3 だけで使う節（§4 の #42〜#44、§5 の #45／#46 の手順、§6 の #59 と read だけの定義、§7.4、§9）は、この PR では直し切らず、節の頭に「S3 の前に、もう一度直して、レビューを受ける。この版のままでは実行しない」と書く。そこへの指摘（MF8、MF9、MF10、SF4、SF6 など）は、**S3 の前の PR の宿題**（`M4-P4-codex-2.md` に残した）。Cursor は、既定を「未測定」とする（ユーザーの Cursor の設定ファイルを変える手順は、ユーザーが選んだときだけ）。**次に行う S2 と S1 の手順を、先に固める。**
    - **D3（コード）:** 端末の案内は、手で閉じることを直接は勧めず、手順書の §8.6 を指す。
  - **PR #91 の4回目の小さな直しを、作者 `ae392c4beda027ecf` に頼んだ:** C3（defer の中の abort が、記録の判定を `success` にしうる → abort を終える前に session を止める）と C4（= D3）。C1（掃き出しが、その種類を作った証拠なしに、印を引き取りうる）、C2（止まった掃き出しが、失敗の理由を上書きしうる）、C5（自動の pending の review の削除の帰属）は、Known limits に足すだけ（P6 の候補。C1 は芯の選び方の変更になる）。**届いて、確かめた後、PR #91 の merge を、先に、ユーザーに聞く**（コードの文を止めて、手順書を main と照らせるように）。
  - **PR #91 の4回目の直しが届いた: 先頭 `fe7ebba`**（コミット1つ、署名あり。4 ファイル、+87／-26。CI は成功 = run 50938852593。芯と `run.sh` は変えていない）。**オーケストレーターが、テスト以外の差分を読んで確かめた:** `Ending.Abort` が、最初に `e.d.s.Stop()`（途中で抜けた run の記録の判定は `stopped`。作者は、守りのない形で、記録が `verdict success` と `end interrupted` になることを、実際に見た）。端末の案内は、定数 `nextStep` の1行（`change nothing on GitHub by hand yet, and start no other run: follow docs/manual-test.md §8.6 (never merge)`）にまとまり、未回収、遅れた write、止まった掃き出しで使う（手で閉じる、`--sweep-only` を走らせる、の文は消えた）。Known limits に C1、C2、C5。変わった文の一覧は `.git/orch-notes/M4-P2b-report-2.md` の「追記3」。**`fe7ebba` で、`scripts/test-darwin.sh --race`（全部。18 パッケージ）を、オーケストレーターが流して通した**（stub の `op` の記録はない）。変わった行を、PR #92 のワーカーに知らせた（**§8.6 の番号は変えない**。端末の文が指す）。
  - **PR #91 を merge した（2026-12-22。ユーザーの確認「merge する」）。** merge の前に、head（`fe7ebba`）と CI の成功を読み直した。merge commit は `7791423`。main は、PR の head と、`progress.md` とワーカーの定義（PR #93）を除いて同じ（確かめた）。ブランチと、作者 `ae392c4beda027ecf` の worktree は消した。**main の CI（run 50946364815。`7791423`）は成功した。** PR #92 のワーカーに、相手のコードを `origin/main` から読むことと、手順書の「まだ main に入っていない」を直すことを知らせた。**残っている P6 の候補（PR #91 の Known limits と、レビューの観測）:** 掃き出しが、その種類を作った証拠なしに印を引き取りうる（C1）。止まった掃き出しが、失敗の理由を上書きしうる（C2）。自動の pending の review の削除の帰属（C5）。ハーネスが、残ったフォルダを消すコマンドを端末に出す（→ §8.7 を指す文に）。合わないフラグの組を `run.sh` が先に断らない。同一性の失敗の見分けが、文の一致。Actions のやり直しがない。
  - **（経緯）PR #91 は、オーケストレーターの確かめが済んだ状態（`fe7ebba`）。merge を、ユーザーに聞いた。** 端末の文が指す手順書の §8.6 は、PR #92 で入る。**立ち会いの run（S1）は、PR #92 も main に入った後。**
  - **PR #92 の作り直しが届いた（2026-12-22。ワーカー `a1414699e92f012a2`）: 先頭 `b2e03d2`**（コミット3つ、署名あり。`docs/manual-test.md` と `docs/host-protocol-probe.md`、+373／-374。CI は成功 = run 50941565026）。報告の写しは `.git/orch-notes/M4-P4-report-4.md`（MF1〜MF10、SF1〜SF7、N1〜N3 の1件ずつ。**§8.5〜§8.8 は、276 行から 120 行に**。§2 に、共通の関数 `cidof`、`samed`、`cidrm`、`nothingleft`。§6 に、起動の前に key を控える `dsend`、`bgp30` と、`dcleanup`。S3 の節に「この版のままでは実行しない」の印。#34 の手順にも付けた。Cursor は既定で「未測定」。PR #91 の `fe7ebba` の文を取り込んだ。引用 131 件を照らして、食い違いは 0。**新しい関数は、構文だけ（`zsh -n`）で、動作は確かめていない**。Codex の「理由の語は 13」は誤りで、コードでは 14（`gate-closed`））。**オーケストレーターは、head、CI、署名、公開に差し支える記述がないことを確かめ、§8.6 と §8.7 を自分で読んだ**（D1 のとおり: 決まり、渡すものと渡さないもの、手で変えるときの確かめ 1〜8（例外なし）、S1 の終わりにオーケストレーターが記録の全部で確かめること、見るだけのコマンド）。**Codex の3回目を出した**（中継役 `ad2de51c072524f03`。相手は `b2e03d2` と `fe7ebba`。**範囲は S1 と S2**。D1、D2、D3 を前提として渡し、「オーケストレーターが同席している前提で、範囲の中の手順は、書いたとおりに実行して安全か」を、はっきり聞いた）。
  - **PR #92 の Codex の3回目（2026-12-22。範囲は S1 と S2）: revise first だが、中身が変わった**（must-fix 6、should-fix 6、nit 1）。**§8.4〜§8.8（止めて、渡す）は通った**（「item を閉じる、記録を動かす、signal を送る、フォルダを消す、次の書き込みの run を自分で選ぶ、を、直接許す文は、見つからなかった。外した回収の道を戻す理由は、見つからなかった」）。**D2 の印も通った。**「書いたとおりに実行して安全か」は「いいえ」で、理由は、**Docker の片づけ用のシェルの関数**（別の daemon に向いた端末で片づけると証拠を消しうる、完全な ID での「ない」の確かめが抜けている、読みの失敗を見落とす、相手を確かめる前に `stop` を打つ）と、#11 の PID の見分け、§8.6.3 の、記録の食い違いの断り。1件ずつと扱いは `.git/orch-notes/M4-P4-codex-3.md`（全部直す）。中継役の2度目の報告が受け付けられなかったので、結果は、Codex のタスクの出力のファイルから読んだ。
    - **同じ作者（`a1414699e92f012a2`）に戻した。今回は、直した関数を、偽の `docker` と偽の `op`（scratchpad の小さなスクリプト）を相手に、実際に動かして確かめる**（これまでは `zsh -n` だけ。実行の前に、毎回、解決先が偽物であることを確かめる。本物の docker、op、コンテナ、`run.sh`、手順そのものは、実行しない）。場面は `M4-P4-codex-3.md`。**その後、Codex に、閉じたかの確かめだけ**（広い見直しは頼まない）。オーケストレーターが差分を読む。
    - **コードへの観測（P6 の候補）:** ハーネスが、残ったフォルダを消すコマンド（`rm -rf`）を、まだ端末に出す（→ §8.7 を指す文に）。手順書は、もう「端末が示しても、触らない」と書いている。PR #91 は、これ以上、動かさない。
  - **PR #92 の、Codex の3回目への直しが届いた（2026-12-22。同じ作者）: 先頭 `f2f5340`**（コミット2つ、署名あり。`docs/manual-test.md` だけ、+257／-144。CI は成功 = run 50946530636）。M1〜M6、S1〜S6、N1 を全部直し、PR #91 が main に入ったことも取り込んだ。報告の写しと、確かめは `.git/orch-notes/M4-P4-report-5.md`。**ワーカーは、手順書から取り出した 38 個の関数を、偽の `docker`、偽の `op`、偽の relay を相手に、場面ごとに動かした（全場面が期待どおり）。オーケストレーターは、push された手順書から関数を取り出し直して、試されたファイルと同一であることを確かめ、全場面を自分で流した: 57 場面、`[ok]` 247、`[BAD]` 0。** 試していないもの: 関数 `fgask`、`killhub`、`bind_poll`、`hold_port` と、関数でない手順の中のコマンド（#32、#38 の `docker run`、#18、#25、#26 など）。本物の docker／op／relay の答え方。**Codex に、閉じたかの確かめだけを出した**（中継役 `af66a23429503363e`。相手は `f2f5340` と `origin/main`。試していない関数とコマンドを、よく読むよう頼んだ）。**通れば、PR #92 の merge を、ユーザーに聞く。**
  - **Codex の、閉じたかの確かめ（2026-12-22。`f2f5340`）: 「挙げた狭い直しの後に merge」。** 13 件のうち closed 10（M2、M3、M4、M6、S1、S3〜S6、N1）、partly 3（M1 = #26 で `samed` を `docker stop` と `docker rm -f` のすぐ前にも。M5 = 元の run の結果が `notcreated` なら断る。S2 = `--resolve-only` の失敗のときも、変える前に §8.6 へ）。今回の直しで入った新しい誤り 3（cidfile を読む前に `samef` を要る。`rm -f bin/linux-arm64/mcp-repo-relay` をやめて、その回のフォルダに build する。`definition: written` は、heredoc の成功の後にだけ）。1件ずつは `.git/orch-notes/M4-P4-codex-3.md` の末尾。**同じ作者に、この 6 点だけを頼んだ。この後は、Codex を出さず、オーケストレーターが差分と、偽物での場面で確かめる。通れば、PR #92 の merge を、ユーザーに聞く。**
  - **6 点の直しが届いた: 先頭 `0aca537`**（コミット1つ、署名あり。+31／-24。CI は成功 = run 50948503177）。**オーケストレーターが、差分を全部読んで、6 点とも、頼んだとおりであることを確かめた**（#26 は `sleep` の後に `samed` → `stop` → `samed` → `rm`。`cidrm` と `portid` は、`samef` を先に。#38 の build は、その回のフォルダの `$X/relay` に（前からあるファイルを消さない）。定義の書き込みは、heredoc の `&&` のつながり。`--resolve-only` の失敗は、変えずに §8.6 へ。`notcreated` なら断る）。**push された版から関数を取り出し直し、試されたファイルと同一であることを確かめ、全場面を自分で流した: 59 場面、`[ok]` 273、`[BAD]` 0。** 作者が「範囲の外」として挙げた、同じ種類の残り（`portrun` が `samef` を見ずに `$WORK` を mount する。`xid` と、#18、#25、#26 の `cidof "$S2/..."` が、フォルダを照らさずに ID を読む）も、1行ずつ直すよう、同じ作者に頼んだ（最後の直し）。**届いたら、差分と場面で確かめて、PR #92 の merge を、ユーザーに聞く。**
  - **最後の直しが届いた: PR #92 の先頭は `f93b435`**（コミット1つ、署名あり。+10／-8。CI は成功 = run 50949463856）。`portrun` と `xid` に `samef`、S2 用の `s2id`（#18、#25、#26 と、表の共通の決まりで使う）、#26 の注。**オーケストレーターが、差分を読み、push された版から関数（39 個）を取り出し直して、試されたファイルと同一であることを確かめ、全場面を自分で流した: 61 場面、`[ok]` 305、`[BAD]` 0。** `walk.py`（PR の中の、ただ1つのスクリプトの変更。案内の文だけ）は、compile を確かめた。PR の本文に、公開に差し支える記述はない。Codex の broker に SIGTERM を送った。**PR #92 は、オーケストレーターの確かめが済んだ状態。merge を、ユーザーに聞いた。**
    - **残っていること（分かったうえで、そのまま）:** #18、#25、#26 の `docker run` は、`--cidfile` に書く前に、`$S2` のフォルダを照らさない（誤った `S2` を入れると、コンテナはでき、`.cid` は別のフォルダに入る。後の `s2id` と `s2rm` が止まるので、誤ったものは消さず、未解決として渡る）。試していない関数（`fgask`、`killhub`、`bind_poll`、`hold_port`）と、関数でない手順の中のコマンドは、Codex の読みと `zsh -n` だけ。本物の docker／op／relay の答え方は、S2 と S1 で初めて分かる。
    - **PR #92 の全体（main との差）:** `docs/manual-test.md`（+1278 行ほど）、`docs/test-doubles.md`、`docs/host-protocol-probe.md`、`scripts/manual/host-probe/walk.py`（案内の文）。CI の workflow の変更はない。Codex のレビューは4回（1回目 must-fix 10、2回目 10、3回目 6、閉じたかの確かめ 3+3）。S3 の節は「この版のままでは実行しない」（宿題は `.git/orch-notes/M4-P4-codex-2.md`）。
  - **ワーカーが挙げた、弱い所（S2／S1 の前に、ユーザーに伝える）:** `op` の承認を断ったなどで、コンテナができる前に起動が失敗すると、ID がないので `$D`（参照の入った `srv.toml` を含む）が消えずに残り、オーケストレーターが片づけを指示する（安全側。M2）。`docker info` の ID が、Docker Desktop の再起動や Pause／Resume の後も同じかは、未確認（変われば、片づけは止まる）。以下は、前の回のもの: `docker info` の `.ID` が、Docker Desktop で空でなく、変わらないことは、確かめていない（空なら、始めに止まる）。#32 の 5 は、`docker run` の失敗を見る項目で、Docker が `.cid` を書かずに断ると「未解決」になり、オーケストレーターへの連絡が要る。U3 の参照のファイルを消す時が、手順書にない（S3 の前の PR で、§7.4 に書く）。
  - **PR #92 の作り直しを、新しいワーカー `a1414699e92f012a2` に頼んだ**（依頼文は `.git/orch-notes/briefs/M4-P4-rev2.md`。前のワーカー `a015e63fc7acaa018` の worktree は消した）。**直しの後、Codex の3回目を、S1 と S2 の範囲に絞って1回。**
- **PR #92 の、Codex の1回目への直しが届いた（2026-12-22。ワーカー `a015e63fc7acaa018`）。先頭 `baab1a0`**（コミット3つ、署名あり。`docs/manual-test.md` と `docs/test-doubles.md`、+727／-224。CI は成功 = run 50935151460）。報告の写しは `.git/orch-notes/M4-P4-report-3.md`（M1〜M10、S1〜S10、N1〜N3 を全部直した。合っていなかった指摘はない。**§8.6 と §8.7 を作り直した**: 8.6.1 手で片づける前の確かめ、8.6.2 場合の選び方、8.6.3 場合 (a)〜(k)。8.7 は片づけ C1〜C6 など。相手のコードは `d7caab2`）。オーケストレーターは、head、CI、署名、差分の大きさ、公開に差し支える記述がないことを確かめた（差分の中身は、まだ読んでいない）。**Codex の2回目を出した**（中継役 `ace7de21b50e33fef`。相手は `baab1a0` と `d7caab2`。前提 P1〜P6 = オーケストレーターの決めを渡し、1回目の 23 件が閉じたかと、§8.6／§8.7 が、ハーネスの出しうる終わりの状態の全部に、ちょうど1つの安全な道を与えるか、を聞いた）。
  - **ワーカーが見つけた食い違い（まだ直していない）:** (1) PR #91 の `drive.go` の「手で閉じる」の案内は、手順書の §8.6.1 より弱い → コードの案内に「先に手順書の §8.6 を見る」の1行を足す（Codex の2回目で、コードへの指摘が出れば、合わせて作者に頼む）。(2) 設計メモ §3 の注「記録のフォルダを退ける」と、§7.2／§11 の slapex の試し（「コミットしない設定」「`init` を使う」）が、手順書の新しい決め（記録は動かさない。slapex にはファイルを作らない）と食い違う → メモに注を足す（P7 か、小さな PR）。
  - **ユーザーに伝えること（S3 の前）:** §9 の Cursor は、起動のときだけ server を足す手がなく、ユーザーの `~/.cursor/mcp.json` に1項目を足して後で消す形（嫌なら、Cursor の2つは「未測定」）。Codex に `-c` で server を足せるかは【推測】。照合用の 1Password の項目は、欄が2つ要る（U4）。S3 が終わるまで消さない。
- **PR #92 の、`e94c6cf` への合わせ直しが届いた（2026-12-22。ワーカー `ab9fd15d9d7a9567f`）。先頭 `8f6e622`**（コミット1つ。署名あり。`docs/manual-test.md` だけ、+63／-34。CI は成功 = run 50928475364）。報告の写しは `.git/orch-notes/M4-P4-report-2.md`（節ごとの直し。**引用の照らし: 直す前 132 個のうち、コードに見つからない端末の引用 9 個を直した。残りは、コードが組み立てる行か、ユーザーが打つコマンド**。PR #91 の側で気づいた細部4点）。オーケストレーターは、head、CI、署名、差分の大きさ、公開に差し支える記述がないことを確かめた。**Codex の1回目を出した**（中継役 `a7ce626dace5eaf0d`。読むだけ。相手は `8f6e622` と、PR #91 の `e94c6cf`）。**報告が来たら:** 中継役を `TaskStop` → 指摘を `.git/orch-notes/M4-P4-codex-1.md` に1件ずつ → 同じワーカー（`ab9fd15d9d7a9567f`）に戻す。
  - **ワーカーの「判断してほしいこと」への答え:** `--shapes-only` で権限の 403 だけが出たときは、いまの文（`success` 以外なら全体の run に進まず、オーケストレーターに渡す）のまま。
  - **PR #91 の側の細部4点（P6 の候補。いまは直さない）:** 合わないフラグの組を `run.sh` が先に断らない（ビルドと `y` の後に、ハーネスが断る）。回収用の relay を起動するときの端末の行に「1回目の Ctrl-C では抜けない」が出ない。run が自分で回収した作成にも、遅れた作成の案内が出る。1a の merge に答えがないと、存在しない番号の PR を見る案内が出る。
- **PR #92 の合わせ直し（`d229022`、`32ffdc4`）を、オーケストレーターが差分で読んだ（2026-12-22）。** `f9066e5` の振る舞いに沿っている（形の段が、どのモードでも先に走る。`FAIL:` の語の表。追加の段の条件。§8.0 の「最初の本物の run で起きそうなこと」。承認の数の数え直し。S1 の見込みは 2.5〜3 時間に）。文を1つずつ `run.sh` と照らすことは、していない（Codex の回で見る）。§8.6 の、番号のない作成の案内は、PR #91 の M3 の直しで変わる。

**止めたときの状態（2026-12-16 の 12:03。JST。経緯として残す）: 利用の上限に達したので、作業を止めた。** 動いていた2つのワーカーは、`TaskStop` で止めた。Codex の broker も止めた。止めたときの状態:

- **PR #91（P2b）:** origin の先頭は `f9066e5`（Codex の1回目の直しまで。CI は成功していた）。**Codex の2回目の直し（`.git/orch-notes/M4-P2b-codex-2.md`。must-fix 5、should-fix 4、nit 3）は、ワーカー `ad4762fa11ab3e116` が始めた直後に止めた。** その worktree（`.claude/worktrees/agent-ad4762fa11ab3e116`）の、コミットしていない変更は 0 行（`git status --short`）。再開は、同じワーカーに `SendMessage` で「続きから」（文脈が大きいので、進んでいなければ、新しいワーカーに、同じ指摘のファイルで頼む）。その後、オーケストレーターが差分で確かめる（3回目の Codex は出さない）。
- **PR #92（P4）:** origin の先頭は `32ffdc4`、作者の worktree の先頭は `32ffdc4`（コミットしていない変更は 0 行）。PR #91 への合わせ直し（依頼は、この節の下の「PR #92 の合わせ直し」の箇条）を、ワーカー `afe534314068f0e36` が push して CI を待っている所で止めた（報告は受け取っていない）。再開したら、PR の head と CI と差分を読み、足りなければ同じ作者に続きを頼む。PR #91 の最後の直しで変わった文を合わせてから、Codex に1回。
- **その後:** 2本の merge と、ユーザーに聞くこと（#45／#46 の定義、slapex の試しの token、未測定の host の回）を、まとめて聞く → 立ち会いの回（S2、S1。回の前の用意は `.git/orch-notes/M4-P4-report-1.md` の U1〜U8）。
- **2026-12-22: ユーザーの依頼で、現状の振り返りのレポートを作った**（Claude の Docs の artifact。目標、いまの課題と次のタスク、オーケストレーターとワーカーのモデル）。main、PR #91、PR #92 の状態は、止めたときのまま（head と CI を読み直した）。§1 の表の M4 の行を、実態に合わせて直した。**作業は再開していない。再開は、ユーザーの指示の後。**
- **2026-12-22: ユーザーの指示で、進め方を2点変えた（§5.3 の頭）。** (1) advisor を使わない。(2) ワーカーのモデルを Opus 5.6 に。**PR #93（`worker-model-opus-5-6`。draft。head `971ba63`）: ワーカーの定義の `model` を `claude-opus-5-6` に固定し、「`advisor` を呼ばない」の1行を足した**（`scripts/dev.sh check` は終了コード 0。オーケストレーターが自分で作った。worktree は `.claude/worktrees/orch-worker-model`）。**確かめていないこと: 版を書いた ID での起動**（一時の定義は、動いているセッションに読み込まれなかった。根拠は Claude Code の文書）。merge の後、最初のワーカーの記録の `"model"` を読んで確かめる。起動に失敗したら、別名 `opus` に戻す。**ユーザー設定の `advisorModel` は、ユーザーの「外す」を受けて、オーケストレーターが外した**（2026-12-22。JSON が有効なことと、消えたのがその1行だけであることを確かめた。動いているセッションには、ツールが残って見えることがある。見えても呼ばない）。**PR #93 の CI は成功した**（lint、test。run 50916857191。head `971ba63`）。**PR #93 を merge した（2026-12-22。ユーザーの確認「merge する」）。** merge の前に、head（`971ba63`）と CI の成功を読み直した。merge commit は `aa4d5ed`。main は、PR の head と、`progress.md` を除いて同じ（確かめた）。ブランチと worktree は消した。**main の CI（run 50918315338。`aa4d5ed`）は成功した。** **merge の後の試し: `relay-worker` を、Agent ツールの `model` なしで1本起動し（何もしない依頼）、記録の `"model"` が `claude-opus-5-6` であること、ツールを使っていないことを確かめた。** ただし、動いているこのセッションが、新しい定義（版を書いた ID）を読んだのか、古い定義（別名 `opus`。いまは 5.6 を指す）のままなのかは、この試しでは見分けられない。新しいセッションの最初のワーカーで、もう一度 `"model"` を読む。
- **2026-12-22: リポジトリを public にした（ユーザーの指示。GitHub Actions の利用枠が上限に近く、public なら標準の runner が無料になるため。「現段階で public にすることにデメリットはないと考えている。切り替えてほしい」）。** `gh repo edit --visibility public`。認証なしで読めることを確かめた。
  - **切り替えの前に調べたこと（どれも、止める理由は見つからなかった）:** 全履歴（PR の head 93 本を含む 752 コミット）と、PR 93 本の本文とコメント 135 件に、token の形の文字列は `github_pat_dummy` などの試験用の値だけ。`op://` の参照は、例示とテスト用の値だけ（照合用の項目の参照は、手順書に載せる前提のもの）。ユーザーのホームのパスと、メールアドレスは、本文にない。コミットの作者のアドレスは、public の slapex と同じもの。Actions の secret と変数はない。workflow は `pull_request` と `push` だけで、runner は GitHub のもの。tag、release、issue はない。
  - **public になったもの:** 全履歴、全 PR とコメント、過去の Actions の実行ログ、`progress.md`。E2E リポジトリ（`kiyohara/mcp-repo-relay-e2e`）は private のまま（変えていない）。
  - **残っていること（ユーザーに伝えた。GitHub の設定変更と方針は、ユーザーの確認が要る）:** (1) ライセンスのファイルがない（このままだと、読めるが、使う権利は与えていない状態）。(2) ~~secret scanning と push protection が無効~~ → **有効にした**（2026-12-22。ユーザーの確認「有効にする」。`gh api -X PATCH` で、`secret_scanning` と `secret_scanning_push_protection` を enabled に。読み直して確かめた）。(3) main に branch protection がない。fork からの PR の workflow は、初めての人の分は承認が要る設定（既定）。(4) `progress.md` だけの push でも CI が走る（`paths-ignore` を入れるかは、CI の workflow の変更なので確認が要る）。(5) README の公開に関わる文の見直しは、P7 で。レポートの役の表も合わせた。
- **2026-12-22: ユーザーが、目標を1つ述べた。採用したアーキテクチャに関する知見を、技術コミュニティに還元する**（meetup などでの発表。「こういう仕組みを使って実装をしたのだ」と説明したい）。**そのため、関連するリポジトリは、第三者が参照できる状態にしておきたい。** README への反映は、P7 で（README は仕様書なので、文面はユーザーに見せてから）。
- **2026-12-22: E2E リポジトリも public にするか（ユーザーの問い）。→ ユーザーの決定: private のまま**（2026-12-22。下の調べと推奨を見たうえでの答え。何も変えていない）。README §14.4 の「private」は、そのままで正しい。あらためて public にする話が出たら、下の調べ（書き込みの前提と、interaction limits）から始める。オーケストレーターが調べたこと:
  - 中身に漏れはない（コミット2つ、README、echo だけの workflow、`e2e-fixture` の1行。issue と PR は、まだ1つもない。Actions の secret はない）。
  - **README §14.4 は「private」と書いているが、private であることを理由にした判断は、README §10 にも設計メモにもない**（D11 の理由は、本体の履歴を汚さないことと、token が漏れたときの影響を限ること）。
  - **ただし、`internal/e2e` は、「このリポジトリに書き込むのは自分たちだけ」を暗黙の前提にしている。** だれが作ったかを確かめる処理はない（`doc.go` の「守る相手」は、server の答え、crash、呼び手の誤り。ほかの人の書き込みは入っていない）。public にすると、だれでも issue、コメント、fork からの PR を作れる。一覧と検索に他人のものが混ざる（ページ分けは Known limits）、見えている印をまねた題の issue を作られる、E2E の PR に他人の review が付く、が起こりうる。害は、E2E の判定が乱れることと、fixture のリポジトリの中の誤った close まで（PAT の範囲は変わらない）。
  - **手当て: GitHub の interaction limits**（リポジトリごと。`collaborators_only`。最長 6 か月で、切れる前に掛け直す。private のリポジトリには設定できないので、public にした直後に掛ける）。これで、読めるのはだれでも、書けるのは自分だけ、になる。
  - **オーケストレーターの推奨: public にして、すぐ interaction limits を掛ける。** README §14.4 の「private」と、`doc.go` の前提の1文は、P7 か小さな PR で直す。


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
  - **ワーカーのモデルは Opus 5.6。** ワーカーの定義（`.claude/agents/relay-worker.md`）の `model` を、PR #93 で `claude-opus-5-6` に固定した（merge 済み。§2 の 2026-12-22 の箇条）。`relay-worker` を起動するとき、Agent ツールの `model` は付けない（付けると、定義より優先される。別名 `opus` の指す先は Claude Code の版で変わる）。2026-12-22 の試しでは、別名 `opus` で起動したエージェントは `claude-opus-5-6` で動いた（記録の `"model"` で確かめた）。2026-12-16 までのワーカーは `claude-opus-5-5`。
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
