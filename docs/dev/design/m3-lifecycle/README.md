# M3（ライフサイクルと運用コマンド）の設計メモ

M3（仕様 §12）の設計。M1 の `docs/dev/design/m1-hub/`、M2 の `docs/dev/design/m2-relay/` と同じく、レビューとユーザーの判断を経て、M3 の実装の仕様になる。実装のワーカーとレビュー役は、§3 の宣言と規則を package 間の契約として扱う。契約を変える必要が出たら、実装の前に報告する。

## 章の一覧

| ファイル | 中身 |
|---|---|
| [00-0-preface.md](00-0-preface.md) | 前書き |
| [00-mapping.md](00-mapping.md) | 0. 対応表 |
| [01-scope.md](01-scope.md) | 1. 範囲と package の境界 |
| [02-settled.md](02-settled.md) | 2. 決まったこと |
| [03-contract.md](03-contract.md) | 3. 契約（宣言） |
| [04-idle-exit.md](04-idle-exit.md) | 4. idle での終了 |
| [05-records-and-leftovers.md](05-records-and-leftovers.md) | 5. 記録と、残りの知らせ |
| [06-stop.md](06-stop.md) | 6. 停止 |
| [07-commands.md](07-commands.md) | 7. 運用コマンド |
| [08-path-supplement.md](08-path-supplement.md) | 8. PATH の補完（O-3 の H1。D20） |
| [09-m2-candidates.md](09-m2-candidates.md) | 9. M2 から来た見直しの候補 |
| [10-secret-and-safety.md](10-secret-and-safety.md) | 10. secret と安全 |
| [11-tests.md](11-tests.md) | 11. テスト |
| [12-pull-requests.md](12-pull-requests.md) | 12. 実装の PR の分け方 |
| [13-decision-points.md](13-decision-points.md) | 13. 判断点 |
| [14-details.md](14-details.md) | 14. 作者が決めた細部 |
| [15-open-items.md](15-open-items.md) | 15. 未決のこと、危険、M4 と M5 への申し送り |
| [16-spec-changes.md](16-spec-changes.md) | 16. README に入れる変更（P8 で入れる） |
| [17-checked.md](17-checked.md) | 17. 確かめたこと |
