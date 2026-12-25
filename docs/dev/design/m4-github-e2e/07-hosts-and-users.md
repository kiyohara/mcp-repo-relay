# 7. host、slapex、ほかのユーザー（(C)）

## 7.1 ユーザーが行う確かめ（S3）

**注（2026-12-23）: S3 の進め方を変えた**（§12 の頭の、2つ目の注の L1'〜L4'）。下の表は、経緯として変えない。

| 何を | 手順 | 結果の戻し方 |
|---|---|---|
| host ごとの cwd（サブフォルダ、worktree、GUI） | `docs/host-protocol-probe.md` の §4.5、§4.6（probe の行 9、10、12） | 手順書の結果の欄に、ユーザーが書くか、ワーカーに渡す |
| host の確認のフラグの回（C3、C7、C8） | 同 §4.7〜§4.9 | 同上 |
| 本物の host から relay（4つの host、2つ目のセッション）（#45）、打ち切り（#46） | 手順書 §5 | 手順書の実測の欄 |
| `git` と key（#47、#48、#49） | 手順書 §5 | 同上 |
| sandbox の自己試験（#34）。exec の定義は偽 upstream のバイナリ（手順書 §6 の #53〜#56 で使ったもの） | 手順書 §3 の #34（いまは「M4。relay が入ってから手順を埋める」のまま。P4 で、host ごとの手順を埋める。§15） | 同上 |
| ソケットの見え方（#35） | 手順書 §3 | 行の数だけ |
| 別のユーザー（#37、#42〜#44） | 手順書 §4 | 手順書の実測の欄 |
| amd64（#36） | Intel の Mac があれば | なければ「確かめられない」 |
| GUI の host の PATH（#59） | 手順書 §6（J1 の 1b で直した形） | 手順書の実測の欄 |
| slapex での試し（R22） | §7.2 | 手順書の新しい節（§15） |
| 日々の利用のデータ（#51、#60、`idle_timeout`） | S3 の終わりの数日 | `doctor` の行と、承認の回数 |

- 結果は、ユーザーが手順書の欄に直接書くか、記録をワーカーに渡してワーカーが写す。どちらの場合も、§3.10 の「書かないもの」を守る。
- **probe の生の記録は写さない。** host の確認の probe の生の記録には、環境変数の名前の全部や `HOME` のパスが入る。手順書と README に写すのは、観測の結果（どの host が、どの cwd で、何を送ったか、などの分類と数）だけにする。

## 7.2 slapex での置き換え（R22。J4）

**注（2026-12-23）:** 「slapex の worktree で」を「slapex の使い捨ての複製で」に改める（L1'。§12 の頭の、2つ目の注）。

- README §13 は、移行を「M4 と M5 の後」とする。README §12 の M4 の完了条件は「slapex で既存の `github-op-integrated` を置き換え」を含む。この2つの食い違いが J4（F3 と (h2) に決まった。README は §12 の側を直す。§14）。
- M5 の前は、Homebrew の配布がない。slapex の host の設定は、個人の環境に依る絶対パスを書かない決まり（slapex の README）で、relay を PATH に置く必要がある。PATH に置くのはホストへのインストールで、ユーザーの確認が要る（CLAUDE.md）。
- J4 の決定（F3 と (h2)）の形: M4 では、slapex の worktree で、コミットしない host の設定（または host の user scope の設定）で試し、各 host から PR、issue、CI の read ができることを確かめる（host からは read だけ。(h2)。write の通り方は S1 の E2E で確かめる）。slapex へのコミットは、README §13 のとおり M5 の後。
- slapex の host の設定から引き継ぐときの注意（§7.3 の写したもの）: Codex の `startup_timeout_sec` は 30 になっている。relay の待ちは docker で最大 140 秒（`StartBudget` + 5 秒）なので、README §5.1 のとおり 150 以上にする。`tool_timeout_sec = 60` は、`get_job_logs` の大きな log で足りるかを S3 で見る【推測】。server 名を `github-op-integrated` のままにするかは、README §13 の 2 のとおり、移行のときに決める。

## 7.3 slapex から写したもの

| 写したもの | 行き先 | 公開してよい理由 |
|---|---|---|
| 16 tool の名前と並び | すでに README §5.2 にある。雛形も同じ | github-mcp-server の公開の tool の名前 |
| 除外の方針（`merge_pull_request`、ファイルの中身を branch に push する tool、`create_release`、`actions_run_trigger`、repository、branch protection、secrets、org の設定） | 雛形の注釈（§2.3） | 方針だけで、固有の名前を含まない |
| PAT の注記（Actions: Read、Commit statuses: Read、Contents: Read（D103）、Actions: write を付けない。slapex の「Checks: Read」は README §14.4 のとおり不正確なので、写さずに直す） | 雛形の注釈、README §14.4 | 権限の種類の名前だけ |
| read-only を `GITHUB_READ_ONLY=1` で行う運用 | 写さない。ヘッダ（`X-MCP-Readonly`）で行う、と雛形に書く | 起動のときの上限とヘッダを混ぜない（README §11-1） |
| host の設定の形（Cursor と Claude Code は `type = stdio` と相対の `command`、Codex は server ごとの表に `startup_timeout_sec` と `tool_timeout_sec`） | §7.2 の注意、S3 の手順 | 設定のキーの名前だけ |

- 写していないもの: 組織、リポジトリ、vault、item の名前、`op://` の参照の文字列、slapex の中のパスとガイドラインの文書の名前（README §13 に、すでに書かれているものを除く）。
