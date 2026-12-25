# M2（relay）の設計メモ

M2（仕様 §12）の relay の側の設計。M1 の `docs/dev/design/m1-hub/` と同じく、レビューとユーザーの判断を経て、M2 の実装の仕様になる。実装のワーカーとレビュー役は、§3 の宣言と規則を package 間の契約として扱う。契約を変える必要が出たら、実装の前に報告する。

## 章の一覧

| ファイル | 中身 |
|---|---|
| [00-0-preface.md](00-0-preface.md) | 前書き |
| [00-mapping.md](00-mapping.md) | 0. 対応表 |
| [01-scope.md](01-scope.md) | 1. 範囲 |
| [02-packages.md](02-packages.md) | 2. package の境界 |
| [03-contract.md](03-contract.md) | 3. 契約 |
| [04-paths-and-key.md](04-paths-and-key.md) | 4. repo root、key、state dir、socket のパス |
| [05-start-and-reuse.md](05-start-and-reuse.md) | 5. 起動と再利用 |
| [06-forwarding.md](06-forwarding.md) | 6. stdio ⇔ Streamable HTTP の中継 |
| [07-hub-failures.md](07-hub-failures.md) | 7. hub の失敗と、途中で切れた応答 |
| [08-exit-while-running.md](08-exit-while-running.md) | 8. 運転中に hub や upstream が終わったとき（D26 の見直し。B2 = K1、上限は K1b） |
| [09-signals-and-exit-codes.md](09-signals-and-exit-codes.md) | 9. signal、終了コード、stderr |
| [10-protocol-versions.md](10-protocol-versions.md) | 10. プロトコルの版（D14。(C)） |
| [11-owner-check-agreement.md](11-owner-check-agreement.md) | 11. もう1本のメモ（`m2-owner-check/`）との取り決めと、要求 |
| [12-tests.md](12-tests.md) | 12. テスト |
| [13-pull-requests.md](13-pull-requests.md) | 13. PR の分け方 |
| [14-decisions.md](14-decisions.md) | 14. ユーザーの決定（2026-12-05） |
| [15-spec-changes.md](15-spec-changes.md) | 15. README に入れる変更（決定済み。README を直す PR で入れる） |
| [16-open-items.md](16-open-items.md) | 16. 未決のこと、危険、M3 と M4 への申し送り |
| [17-experiments.md](17-experiments.md) | 17. 実験と、確かめたこと |
