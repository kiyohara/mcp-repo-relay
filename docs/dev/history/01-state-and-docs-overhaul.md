# progress.md の過去の記録（1/9）

いまの状態の表（2026-12-25 の時点）と、文書の整備（2026-12-25）。2026-12-25 までの `progress.md` を、文を変えずに分けたもの。呼び名とパスは当時のまま（[このフォルダの案内](README.md)）。

---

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
| M5（配布） | **進行中（2026-12-24 から）。`v0.1.0` を release した（PR #106〜#111。tag は `39c5a2d`）。Homebrew での導入は確かめた。残りは、slapex の移行の最初の host（`kiyohara/slapex` の #312 の段 1。D130）。** （以下は経過。） 洗い出し（`.git/orch-notes/M5-plan.md`）とユーザーの決定 6 件、GitHub の設定は済み。P1（テスト、文言、CI）と P2（設計メモ、release の設定）を頼んだ。その後、P3（README の分割、CHANGELOG）、tap の secret（ユーザー本人）、`v0.1.0` の tag、`brew install` の確かめ。経過は §2 の頭 |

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

### 文書の整備（2026-12-25 に開始。M5 の完了待ちと並行）

ユーザーの依頼（2026-12-25）: 文書の徹底的な整備。方針は 5 点。(1) 開発の動機の説明に、具体的なリポジトリ名を入れない（private の 2 つは、いまのファイル全部から消す。git の履歴は許容）。(2) 文書を、文脈とサイズで分ける。(3) アーキテクチャの説明に画像を使う（シンプルに。大学生向けの教科書のテイスト）。(4) 日本語にも、使い方に特化したページ。(5) 人間向けと AI 向けの導線を分ける（経緯と設計判断の記録は AI 向け。人間向けの文書に、D 番号のようなポインタを載せない）。

- **ユーザーの決定（2026-12-25）:** 名前は、private の 2 つを全部から消し、slapex と、もう 1 つの public のリポジトリは、動機（背景）と移行の節からだけ消す（slapex は、S3 の記録、スクリプト、M5 の完了条件に残す）。日英の両方は、使い方（README）だけ。記録は、AI 向けの置き場に移して分割し、文は変えない。「README §N」は、呼び名を変えて一括で置き換える（節の番号はそのまま）。追加の提案 4 つを採用（リンクと決まりの自動確認を check と CI に、`progress.md` の縮小、「設計の要点と理由」の読み物、PR #4 の本文の直し）。
- **計画と目標の構成:** `.git/orch-notes/DOCS-plan.md`。人間向け = `README.md`、`README.ja.md`（日本語の使い方に作り直す）、`docs/` の直下の数本（architecture、configuration、security、troubleshooting、design-notes）。AI と開発者向け = `docs/dev/`（仕様 = いまの `README.ja.md` の §1〜§17 を節ごとに、設計メモ、調査、結果、手順）。
- **済んだこと:** PR #4 の本文から、private のリポジトリの名前を消した（GitHub 上の文章。2026-12-25）。この `progress.md` の §7 からも消した。
- **PR #112（`docs-remove-repo-names`）を merge した（2026-12-25。merge commit `d5bab46`。先頭 `bebbd8b`。ユーザーの確認済み。main の CI = success、run 51726260854）。** 文書 5 ファイル、27 行。private の 2 つの名前と、branch の名前、commit の番号は、main の全ファイルで 0（grep）。仕様の §1.1 の表は A〜D、§13 の順は「第2世代の2つ → 第1世代の2つ」。slapex は、§1 と §13 のほかに残した（S3、M5 の完了条件、release、D の判断、§15 の参照先）。図の見本は、ユーザーが確かめた（テイストはこの方向。ラベルは英語で 1 組。色は青 1 つ。図は 5 枚）。
- **PR #113（`docs-architecture`）を merge した（2026-12-25。merge commit `24ff5bf`。先頭 `cd1de52`。ユーザーの確認済み）。** `docs/architecture.md`（日本語。113 行、約 8KB）と、`docs/images/` の SVG 5 枚（overview、before-after、startup、token、lifecycle）。図ごとの出どころのメモは `.git/orch-notes/DOCS-F-figures-notes.md`。
- **PR #114（`docs-check`）を merge した（2026-12-25。merge commit `792d609`。先頭 `44e12fe`。ユーザーの確認済み。CI の workflow の変更を含む = Linux の `test` の job に `go run ./tools/docscheck` の 1 段）。** `tools/docscheck`（Go。標準ライブラリだけ）: 相対リンクとアンカー、文書ごとの決まり（`rules.go` の表: 大きさの上限、D 番号と `§` を書かない）。いまの対象は `README.md` だけ（20KB、D 番号）。`scripts/dev.sh check` にも入った。説明は `docs/docscheck.md`（S で `docs/dev/` へ移す）。**`CLAUDE.md` に足す文面（check と CI の中身に「文書の確認」、レイアウトに `tools/docscheck`）は、S の分とまとめてユーザーに伺う。** `progress.md` だけの push では CI が走らないので、`progress.md` のリンクを変えたときは、`scripts/dev.sh go run ./tools/docscheck` を手で流す。
- **PR #115（`docs-security-design-notes`）と PR #116（`docs-configuration`）を merge した（2026-12-25。merge commit `4cf035b`、`f5c081b`。先頭 `ba85baa`、`8a223fb`。ユーザーの確認済み）。** 新しいファイルだけ: `docs/security.md`（183 行）、`docs/design-notes.md`（156 行。判断 8 つ。もとの D は、作者の報告 = D3/D76、D4/D5、D6/D21、D8/D14/D69、D62/D63、D26/D64/D66、D34、D53/D55/D105/D123）、`docs/configuration.md`（256 行）、`docs/troubleshooting.md`（225 行）。#115 は、Docker の port の助言を中立の文に直させた（以前の決定「中立のまま、危険を書く」）。
- **ユーザーの決定（2026-12-25）: 弱点の報告は、非公開で受ける。** GitHub の private vulnerability reporting を有効にした（`gh api -X PUT …/private-vulnerability-reporting`。読み直して `enabled: true`）。`SECURITY.md` は、仕上げの PR（W）で置く。
- **進行中（2026-12-25）:** S = 仕様と記録の移動と分割（`docs-restructure`。段 2 = 実行中。worktree `agent-add40a86d97f092fb`。分け方の表は、その `.orch-out/split-map.md`: 大きい 10 本 → 158 ファイル、1 章 = 1 ファイル、60KB 超は 0。オーケストレーターの決め 8 点 = 文の中のパスも置き換える、変種の呼び名も置き換える、開発用の道具とテストの文字列は直す、`README.md` の結果へのリンク 2 つは先だけ直す、`release.yml` と `ci.yml` はコメントの行だけ、仕様の冒頭の 3 行を直す、D134 を足す）。作者の worktree は、F（`agent-ab0e9f72bcda797ef`）、C（`agent-a4a0e4f0190431602`）、H1（`agent-a3d92a422abaf0dc3`）、H2（`agent-ac331c14d5c62d007`）を、仕上げが済むまで残している。
- **この後:** S の PR を確かめる（つないで元と一致する確かめ、`docscheck`、D134 の文、`CLAUDE.md` の文面の案）→ ユーザーに merge と `CLAUDE.md` の文面を伺う → W = 仕上げの PR（`docs/README.md` に 4 ページの案内、README の 2 つに図、`configuration.md` と `troubleshooting.md` から `README.ja.md` と `security.md` へのリンク、`SECURITY.md`、`security.md` に報告の節、検査の対象に `SECURITY.md`、人間向けの文書から `docs/dev/` へのリンクを禁じる決まり、`README.md` の結果へのリンクの扱い）→ `progress.md` の縮小（過去の経緯は `docs/dev/history/` へ。古いパスが 93 ある）→ 振り返りのレポートの更新。どの merge も、ユーザーの確認。
