# 開発の記録と仕様

AI のエージェントと開発者のための文書。使い方は [README.ja.md](../../README.ja.md)、仕組みの説明は [docs/README.md](../README.md) から。

全部は読まない。[spec/](spec/README.md) の目次から、担当の章と、そこが指す判断だけを開く。

## 何がどこにあるか

| 場所 | 中身 |
|---|---|
| [spec/](spec/README.md) | 仕様。背景、構成、設定、動作、CLI、未決事項、実装計画、開発環境 |
| [spec/10-decisions/](spec/10-decisions/README.md) | 設計判断とその理由（D1〜） |
| [test-doubles/](test-doubles/README.md) | テスト用の代役（op のモック、偽 upstream、偽の `docker`、偽の `git`）の使い方 |
| [docscheck.md](docscheck.md) | 文書のリンクと決まりの確認 |
| [runbooks/](runbooks/README.md) | 確かめを、だれが、何で行うか |
| [manual-test/](manual-test/README.md) | 手で確かめる項目の詳しい手順（#1〜） |
| [host-protocol-probe/](host-protocol-probe/README.md) | MCP host の挙動を記録する手順と、その結果 |
| [results/](results/) | 確かめた結果（M4、M5） |
| [design/](design/) | マイルストーンごとの設計メモと、決めた経緯 |
| [investigation/](investigation/) | 設計の前の調査 |
| [history/](history/README.md) | `progress.md`（取りまとめ役の状態ノート）の、過去の版。開発の経過 |

設計メモ: [m1-hub](design/m1-hub/README.md)、[m2-owner-check](design/m2-owner-check/README.md)、[m2-relay](design/m2-relay/README.md)、[m3-lifecycle](design/m3-lifecycle/README.md)、[m4-github-e2e](design/m4-github-e2e/README.md)、[m5-release](design/m5-release.md)（release の手順は、この §2）。

調査: [m0-github-mcp-server](investigation/m0-github-mcp-server.md)、[m1-hub-entry-refusals](investigation/m1-hub-entry-refusals.md)、[m1-port-window](investigation/m1-port-window/README.md)（[PoC の原本](investigation/m1-port-window-poc/README.md)）。

## 参照の読み方

- **仕様 §N**（コードでは `spec §N`）: [spec/](spec/README.md) の、名前の頭が N のファイル。仕様 §7 は `spec/07-security.md`。
- **D34 のような番号:** [spec/10-decisions/](spec/10-decisions/README.md) の、その番号を範囲に含むファイル。
- **`docs/dev/design/m2-relay/ §8.1` のような形:** そのフォルダの、頭の番号が 08 のファイルの中の 8.1。大きい章は `03-1-…`、`03-2-…` に分かれている。
- **ファイル名のない §N:** その文書（フォルダの全体）の中の章。
- **M0〜M5** はマイルストーン（仕様 §12）、**#17 のような番号**は、手で確かめる項目か、GitHub の PR と issue。
- 古い記録の中の、番号のない「README」は、いまの仕様（`docs/dev/spec/`）のこと。

## 決まり

- いまの決まりは、仕様を見る。設計メモ、調査、結果は、書いた時点の記録で、後で違ってきたことは、文を書き換えずに注で足す。
- 判断を変えるときは、仕様 §10 に新しい番号で足す。
- 人間向けの文書（`README.md`、`README.ja.md`、`SECURITY.md`、`CHANGELOG.md`、`docs/` の直下）に、D の番号と § の参照を書かない。
- 人間向けの文書から `docs/dev/` へのリンクは、`docs/README.md` の 1 行だけ。
- 1 ファイルは 60KB まで。超えるときは、章か小見出しで分ける。
