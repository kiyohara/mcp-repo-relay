# M2: exec の upstream の listener の持ち主の確認（D53）の設計メモ

仕様 §10 の D53（2026-12-01。ユーザーの決定）を実装するための基準。exec 方式の upstream の port の窓（仕様 §7 の「exec 方式の port」）を、listener の持ち主の確認で閉じる。M2 の最初の PR（§9 の分け方では、続けて入れる2本の O1、O2。CI の検査を足す O0 は別に置く）になる。`docs/dev/design/m1-hub/`（以下「M1 のメモ」）と同じく、実装のワーカーとレビュー役は、§5 の宣言と規則を package 間の契約として扱う。

## 章の一覧

| ファイル | 中身 |
|---|---|
| [00-preface.md](00-preface.md) | 前書き |
| [01-scope.md](01-scope.md) | 1. 範囲と前提 |
| [02-mapping.md](02-mapping.md) | 2. 対応表 |
| [03-mechanism.md](03-mechanism.md) | 3. 確認の仕組み |
| [04-upstream-rules.md](04-upstream-rules.md) | 4. upstream の側の規則と、config |
| [05-contract.md](05-contract.md) | 5. 契約 |
| [06-failures.md](06-failures.md) | 6. 確認が失敗したときの振る舞い |
| [07-child-session.md](07-child-session.md) | 7. upstream の子の session（判断点 7 = (e)。§10.1） |
| [08-tests.md](08-tests.md) | 8. テスト |
| [09-pull-requests.md](09-pull-requests.md) | 9. PR の分け方 |
| [10-decisions.md](10-decisions.md) | 10. ユーザーの決定、このメモが決めたこと、relay のメモへの要求、README に入れる変更、採らなかった案 |
| [11-open-items.md](11-open-items.md) | 11. 未確認のこと、危険、M3 と M4 への申し送り |
