# 付録: PoC

- 原本: [m1-port-window-poc/](../m1-port-window-poc/)（`portpoc` パッケージ）。調査者の PoC、レビュー役の PoC、下の再現の版、レビュー役の2回目の確認で使った版は、それぞれ前のものにテストと数えるもの、flag を足した形（既存の関数も少し変えたが、既定の値での動きは同じ）なので、いちばん後の版だけを置いた。版の関係は、そのフォルダの README。テスト用バイナリの役は `poc-child` と `poc-crossuid`。
- 主なテスト:
  - `TestStartScenes`、`TestRuntimeScenes`: `upstream.StartExec` を使い、hub の dial の関門を真似た小さな転送役で場面を当てる。
  - `TestCoexist`、`TestPerf`、`TestFDPassing`、`TestUnixSocket`。
  - `TestCrossUID`: Linux、root で動かす。
  - `TestDiscoverProcInfo`: macOS の offset を求めた。
- レビュー役の PoC（同じフォルダの `rv_*`、`libproc_*`）:
  - `TestRVJoin`、`TestRVGap`、`TestRVReusePortRace`、`TestRVLibproc` などを足したもの。
  - 再現のときは、これに `TestProbeReusePort`（bind だけの試し。同じフォルダの `probe_test.go.txt`）を足して、worktree の一時フォルダで動かした。
- 実行:
  - Linux: `scripts/dev.sh go test -v ./<フォルダ>/`。
  - macOS: `scripts/test-darwin.sh ./<フォルダ> -- -test.v`。stub の `op` を PATH の先頭に置いた。記録は空。
- 結果の記録: 一時フォルダの `linux-scenes.log`、`darwin-scenes.log`、`notes-round2.md` に残したが、リポジトリには置いていない（数字は、このメモの本文に写してある）。
