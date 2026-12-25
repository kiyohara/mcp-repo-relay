# 2. package の境界

```
cmd/mcp-repo-relay ─▶ cli ─┬▶ relay（新規。stdio ⇔ hub、hub の起動と再利用）─┬▶ state（新規。root、key、state dir、lock、socket のパス）
                           │                                               ├▶ hub（定数と、待つ時間の関数だけを使う）
                           │                                               └▶ config（Kind の型だけ）
                           ├▶ state、config（relay の入口: root、key、config.Parse は cli が行う。§3.3）
                           └▶ hub（hub サブコマンド。M1 のまま、§3.4 の口を足す）
state ─▶ procenv（git の解決）
```

- `relay` は `secret` と `upstream` を使わない（hub の package を import するので、バイナリには入る。同じバイナリなので問題はない）。relay が secret を扱わない（README §4.2）ことは、この import の形で守る: `config.Parse` を呼ぶのは cli の relay の入口で、その結果のうち使うのは `Upstream.Kind` と `Upstream.ReadyTimeout`（`hub.StartBudget` を通して）だけ。`relay` には `Kind` と待つ時間だけを渡す。
- `state` は `hub` も `relay` も import しない。socket のパスの上限は、`state` の関数に引数で渡す（`hub.SocketPathLimit()` を `relay` が渡す）。
- `internal/testutil` を import するのは `_test.go` だけ（いまのまま）。
