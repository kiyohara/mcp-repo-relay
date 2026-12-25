# 手動で確かめる項目

**回の進め方は [runbooks/](../runbooks/README.md) を見る。この文書は、項目ごとの詳しい資料**（2026-12-22）。

自動テストでは確かめられないことの手順書（仕様 §12 の M4、§15）。確かめたら、結果の欄を埋め、必要なら代役や README を直す。

**S1、S2、S3 と、エージェントが行った確かめの結果（2026-12-22、23）は、[results/m4.md](../results/m4.md) にまとめた。** 環境の版（macOS、Docker、`op`、image）も、そこにある。下の実測の欄の「結果 §…」は、その文書の節。

**注（2026-12-24）: M4 は閉じた。** 別のユーザー（#42〜#44）は未実施、#59 の PATH の補完は未測定のまま残した（仕様 §10 の D112）。下の各節の「まだ実行していない下書き」「M4 で実行する人が」「M4 で決める」は、書いた時点の文。済んだものと行わなかったものは、各番号の実測の欄と §7 の頭の表を見る。スクリプトに替えた項目の、手で打つ形の手順は、実行していないまま、資料として残している。

**本物の `op` を呼ぶ手順は、ユーザーの確認を得てから、ユーザーが在席しているときに行う（CLAUDE.md）。** 承認ダイアログが出る。

**M4 の立ち会いの回（S1、S2、S3）は、§7 から始める。** §7 が、回ごとに、前提、行うこと（順に）、ユーザーが承認するもの、記録するもの、失敗したときの戻し方を並べ、この手順書の各番号の行と、§8（E2E の `scripts/manual/e2e/run.sh`）、§9（slapex での試し）を指す。回の手順を実行するのは、ユーザー本人だけ（設計メモ [design/m4-github-e2e/](../design/m4-github-e2e/README.md) の §11、J2）。エージェント（オーケストレーターとワーカー）は、実行しない。

M4 の手順の行の頭には、本物に触れるものに、次の印を付ける（2026-12-16 に足した。前からある太字の注意は、そのまま）。

- **【本物の op】** 本物の 1Password CLI を呼ぶ（承認のダイアログが出うる）。
- **【E2E への write】** E2E リポジトリ（`kiyohara/mcp-repo-relay-e2e`）に書く（issue と PR を作って閉じる、ラベルを付ける）。
- **【本物のコンテナ】** `dev` 以外のコンテナを動かす（`golang:1.26.11`、github-mcp-server の image）。
- **【外向きを止めない】** 本物の github-mcp-server の image を、外向きの通信を止めずに動かす。`CLAUDE.md` の「立ち会いの回の例外」の、手順書が「そうすると明記した項目」は、この印のある行だけ。行うのはユーザー本人だけで、送る token は E2E 用の PAT（1Password の参照）だけ（ダミーの token は送らない）。**決まっているのは、S1 の E2E（§8）、#29〜#31、#57、#58（設計メモの J1）と、S3 の #45、#59、§9 だけ**（2026-12-23 に、#45 と §9 へ広げた。仕様 §10 の D106）。S3 の分は、`scripts/manual/e2e/s3.sh` の形（slapex の使い捨ての複製、読み取りだけの定義）でだけ行う。
- **【MCP host】** MCP host（Claude Code、Codex、Cursor、cursor-agent）を、ユーザーが起動する。

まだ決まっていないことで、回の前にユーザーが選ぶものには **【ユーザーが決める】** を付け、案を並べたままにする（2026-12-16。オーケストレーターが聞く）。

MCP host（Claude Code、Codex、Cursor）が stdio の MCP server をどう起動し、最初に何を送るか（プロトコルバージョン、cwd など）を確かめる手順は、別の手順書 [host-protocol-probe/](../host-protocol-probe/README.md) にある（`server/discover` を扱う PR（stdio の中継）の前に行う。仕様 §10 の D14、D54）。そのうち最小限の回と続きの回は、`scripts/manual/host-probe/run.sh` で1歩ずつ進められる（手順書の §1.3）。最小限の回と続きの回は 2026-12-06 に行い、結果は手順書の §6 と 仕様の D14 にある（フラグの回と全部の回は行っておらず、M4 でも行わないと決めた。仕様 §10 の D109）。

## 章の一覧

| ファイル | 中身 |
|---|---|
| [01-op.md](01-op.md) | 1. op のモックが想定した挙動を、本物の `op` と照合する |
| [02-docker.md](02-docker.md) | 2. 偽の `docker` コマンドが想定した挙動を、本物の Docker と照合する |
| [03-docker-port-window.md](03-docker-port-window.md) | 3. port の窓についての Docker の前提を、本物の Docker で確かめる（M4） |
| [04-exec-terminal-and-other-user.md](04-exec-terminal-and-other-user.md) | 4. exec の upstream の、前景の hub の端末と、macOS の別のユーザー（M2） |
| [05-relay-with-real-hosts.md](05-relay-with-real-hosts.md) | 5. relay と、本物の MCP host、本物の `git`、本物の upstream（M4） |
| [06-1-lifecycle-53-56.md](06-1-lifecycle-53-56.md) | 6. M3 の idle、残りの知らせ、運用コマンド（`ps`、`doctor`、`stop`、`logs`） |
| [06-2-lifecycle-57-60.md](06-2-lifecycle-57-60.md) | 6. M3 の idle、残りの知らせ、運用コマンド（`ps`、`doctor`、`stop`、`logs`）（続き: #57〜#60） |
| [07-attended-sessions.md](07-attended-sessions.md) | 7. M4 の立ち会いの回（S1、S2、S3） |
| [08-1-e2e-run.md](08-1-e2e-run.md) | 8. E2E（`scripts/manual/e2e/run.sh`。S1） |
| [08-2-e2e-results-and-recovery.md](08-2-e2e-results-and-recovery.md) | 8. E2E（`scripts/manual/e2e/run.sh`。S1）（続き: 8.4〜8.8） |
| [09-slapex-trial.md](09-slapex-trial.md) | 9. slapex での試し（S3。設計メモ §7.2、J4） |
