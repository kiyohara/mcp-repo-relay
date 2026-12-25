# M1（hub 単体）の設計メモ

M1（仕様 §12）を複数のワーカーで並行して実装するための基準。実装のワーカーとレビュー役は、§2 の宣言と規則を package 間の契約として扱う。契約を変える必要が出たら、実装の前に報告する。

## 章の一覧

| ファイル | 中身 |
|---|---|
| [00-preface.md](00-preface.md) | 前書き |
| [01-scope.md](01-scope.md) | 1. 範囲 |
| [02-packages.md](02-packages.md) | 2. package の境界と契約 |
| [03-config.md](03-config.md) | 3. config（TOML） |
| [04-secret.md](04-secret.md) | 4. secret の解決 |
| [05-upstream.md](05-upstream.md) | 5. upstream の起動と監視 |
| [06-hub-http.md](06-hub-http.md) | 6. hub の HTTP |
| [07-hub-run.md](07-hub-run.md) | 7. `hub.Run` の組み立て |
| [08-tests.md](08-tests.md) | 8. テストの計画 |
| [09-pull-requests.md](09-pull-requests.md) | 9. 実装の分け方 |
| [10-1-decisions.md](10-1-decisions.md) | 10. ユーザーが決めた点と、README への反映 |
| [10-2-spec-changes.md](10-2-spec-changes.md) | 10. ユーザーが決めた点と、README への反映（続き: 10.2） |
| [11-risks.md](11-risks.md) | 11. リスクと、確かめていない前提 |
