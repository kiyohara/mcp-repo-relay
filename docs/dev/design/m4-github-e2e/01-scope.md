# 1. 範囲と分類

## 1.1 M4 で入れるもの、入れないもの

- **入れる（コード）:** `init github` と、そのプリセットの雛形（§2）。E2E のハーネスと、それを走らせるスクリプト（§3）。M3 の後の候補の小さな直し（§0.7 の K3、K7、K9。K6、K10 は P4）。立ち会いの回の結果しだいの直し（§5.3、§4.4。P6）。
- **入れる（文書）:** 立ち会いの回の手順（`docs/manual-test.md`）。README の M4 の結果（§14）。
- **入れない:** `doctor` の起動試験（J10 = T3 の決定。§6.2 は後で決めるときの材料として残す。§16.4）。host の設定の自動生成（README §9 の v2。J11）。`docker_args`（D24）。github-mcp-server のバイナリ（D13）。`hub.log` の回転と `idle_timeout` の既定の変更（データを集めてから。§6）。CI の macOS のランナー（N10。M5）。
- **package の境界:** 新しい package は2つ。`internal/preset`（プリセットの雛形を `embed` で持つだけ。ほかの package に依らない）と、`internal/e2e`（テストだけの package。§3.2）。`init` の本体は `internal/ops`（運用コマンドと同じ `Options` と終了コード）。

## 1.2 実行の分類

| 分類 | 何に触るか | だれが | 確認 |
|---|---|---|---|
| (A) | `dev` コンテナ（Go、golangci-lint）、`scripts/test-darwin.sh`（偽 upstream、op のモック、偽の `docker`、偽の `git`） | ワーカー | 要らない |
| (B) | 本物の `op`（`op --version` と `scripts/dev-doctor.sh --e2e` を含む。D18）、E2E リポジトリへの write、`dev` 以外のコンテナ（`golang:1.26.11` の小さな server と、github-mcp-server の image） | ユーザーが端末で実行する（J2 = L2） | ユーザーが実行すること自体が確認（J2） |
| (C) | MCP host、slapex の置き換え、別の macOS ユーザー、GUI から起動した host、日々の利用で集めるデータ | ユーザーだけ | - |

- 分類は「その手順が何に触るか」で付ける。文書のどの節にあるかでは決めない。たとえば #47、#48 は、`[secrets]` のない定義で端末から行えば、本物の `op`、Docker、host のどれにも触らない（本物の `git` は使う。Mac の端末で行うので、(A) のテストの決まり（偽の `git`）には当たらない）。
- `golang:1.26.11` は合意済みの image だが、ワーカーの決まり（`dev` 以外のコンテナを動かさない）があるので、(B) に入れた。#17〜#28、#32、#33 は token を使わない。それでも、`dev` 以外のコンテナであることに変わりはない（J1 の 1c）。
