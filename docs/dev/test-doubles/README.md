# テスト用の代役（op のモック、偽 upstream、偽の `docker` コマンド、偽の `git`）

M1（hub）と M2（relay）の自動テストで使う代役の使い方と、設計判断の記録。仕様の出どころは 仕様 §14.1（テストの書き方の制約）、§14.3（op のモック）と、調査メモ [m0-github-mcp-server.md](../investigation/m0-github-mcp-server.md) の §3。

| 代役 | 置き場所 | 形 |
|---|---|---|
| op のモック | `internal/testutil/opmock/testdata/bin/op` と、Go の helper `internal/testutil/opmock` | bash のスクリプト（macOS 標準の bash 3.2 で動く） |
| 偽 upstream | `internal/testutil/fakeupstream` | Go の package。テストのプロセスの中でも、別プロセスでも動く |
| 偽の `docker` コマンド | `internal/testutil/fakedocker/testdata/bin/docker` と、Go の package `internal/testutil/fakedocker` | bash の shim が、テスト用バイナリ自身を `fake-docker` の役で起動し直す（§6） |
| race のもとでの子の扱い（代役ではなく helper） | `internal/testutil/raceexit` | Go の package。テストが起動する代役の子に `GORACE=atexit_sleep_ms=0` を渡す（`Entry`、`Env`。race つきのバイナリが終了コード 0 で終わるたびの約 1 秒の眠りを切る）。`RequireNoReport` は、harness が集めた子の出力に race の報告（`WARNING: DATA RACE`）があればテストを落とす。製品のコードを動かす役（hub の役、M2 の relay）には渡さない（仕様 §10 の D42、§14.1） |
| 偽の `git` | `internal/testutil/fakegit/testdata/bin/git` と、Go の helper `internal/testutil/fakegit` | POSIX の sh のスクリプト（`git rev-parse --show-toplevel` だけ。§7） |
| `fake-op`（`internal/secret` 専用） | `internal/secret/testdata/bin/fake-op` | POSIX の sh の固定のスクリプト。op のモックにない動き（process group、任意の出力と終了コード、環境を返す）を試すためのもの。名前は `op` ではなく、絶対パスでだけ実行する（PATH に置かない）。op のモックの代わりではなく、ほかの package からは使わない |

op のモック、偽 upstream、偽の `docker` コマンド、偽の `git` は、どれも Go のないホストの Mac で動く。テストの実行中に `go` を呼ばない。`scripts/dev.sh go test ./internal/testutil/...` と `scripts/test-darwin.sh ./internal/testutil/...` の両方で通る。

`internal/testutil` を import してよいのは `_test.go` だけ（`testing` と MCP Go SDK が relay のバイナリに入らないように、`.golangci.yml` の depguard で検査している）。

## 章の一覧

| ファイル | 中身 |
|---|---|
| [01-op-mock.md](01-op-mock.md) | 1. op のモック |
| [02-fake-upstream.md](02-fake-upstream.md) | 2. 偽 upstream |
| [03-dummy-values.md](03-dummy-values.md) | 3. ダミーの値の決まり |
| [04-decisions.md](04-decisions.md) | 4. 設計判断と理由 |
| [05-later.md](05-later.md) | 5. M1 以降で足すもの |
| [06-fake-docker.md](06-fake-docker.md) | 6. 偽の `docker` コマンド |
| [07-fake-git.md](07-fake-git.md) | 7. 偽の `git` |
