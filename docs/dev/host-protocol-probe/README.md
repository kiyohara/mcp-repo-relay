# MCP host の挙動を確かめる（mcp-host-probe）

各 MCP host（Claude Code、Codex、Cursor の IDE と cursor-agent）が、プロジェクト単位の stdio の MCP server をどう起動し、最初に何を送るかを、記録して確かめるための道具と手順。`server/discover` を扱う PR（stdio の中継。設計メモの Q3）の前に行う（仕様 §10 の D14。前の版は「M2（relay）の設計の前に行う」。D54 で改めた。§12 の M2）。ただし、M2 の設計メモは、ユーザーの決定（2026-12-04）で、この確認を待たずに書かれた。確認の結果で埋める箇所（C1〜C8）と、この文書の手順との対応は、§1 の前の「M2 の設計メモの C1〜C8 との対応」にある。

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
| 最初に送るメッセージ（`initialize` か `server/discover` か）、名乗るプロトコルバージョン、`server/discover` に「未対応」の error を返したときの反応 | 仕様 §10 の D14、§11-3 | `first message`、`server/discover`、`initialize` の行 |
| 起動時の cwd が repo root（または worktree root）になるか | 仕様 §11-2、§12 の M4 | `cwd`、`repo root from cwd` の行 |
| GUI 経由で起動した host が渡す PATH で、`op`、`docker`、`git` が見つかるか。仕様 §5.1 のフォルダを補えば見つかるか | 仕様 §5.1、§10 の D20、§12 の M4 | `PATH`、`lookup ...` の行 |

§11-2（cwd）と M4 の PATH の確認は、同じ道具と同じ手順でできる。D14 のために host を起動したときに、cwd と PATH の行も一緒に記録に残る。M4 では、GUI からの起動（§4.6）を足すだけでよい。

## 章の一覧

| ファイル | 中身 |
|---|---|
| [00-m2-questions.md](00-m2-questions.md) | M2 の設計メモの C1〜C8 との対応 |
| [01-before-you-start.md](01-before-you-start.md) | 1. host を起動する前に知っておくこと |
| [02-tool.md](02-tool.md) | 2. 道具 |
| [03-setup.md](03-setup.md) | 3. 準備 |
| [04-1-hosts.md](04-1-hosts.md) | 4. host ごとの手順 |
| [04-2-probe-exit.md](04-2-probe-exit.md) | 4. host ごとの手順（続き: 4.7） |
| [04-3-host-close-and-timeout.md](04-3-host-close-and-timeout.md) | 4. host ごとの手順（続き: 4.8、4.9） |
| [05-reading-records.md](05-reading-records.md) | 5. 記録の読み方 |
| [06-results.md](06-results.md) | 6. 結果を書く |
| [07-cleanup.md](07-cleanup.md) | 7. 片付け |
| [08-tool-checks.md](08-tool-checks.md) | 8. 道具そのものを確かめた結果（2026-11-27） |
| [09-limits.md](09-limits.md) | 9. 確かめられないこと、残したこと |
| [10-where-results-go.md](10-where-results-go.md) | 10. 結果が出たら反映する場所 |
| [11-decisions.md](11-decisions.md) | 11. 決めたことと理由 |
