# M4（GitHub プリセットと E2E）の設計メモ

M4（仕様 §12）の設計。M1〜M3 のメモ（`docs/dev/design/m1-hub/`、`docs/dev/design/m2-relay/`、`docs/dev/design/m2-owner-check/`、`docs/dev/design/m3-lifecycle/`）と同じく、レビューとユーザーの判断を経て、M4 の実装と、立ち会いの回の手順の仕様になる。

## 章の一覧

| ファイル | 中身 |
|---|---|
| [00-0-preface.md](00-0-preface.md) | 前書き |
| [00-mapping.md](00-mapping.md) | 0. 対応表 |
| [01-scope.md](01-scope.md) | 1. 範囲と分類 |
| [02-init-github.md](02-init-github.md) | 2. `init github` と `github.toml.example` |
| [03-1-e2e-run.md](03-1-e2e-run.md) | 3. E2E |
| [03-2-e2e-cleanup-and-record.md](03-2-e2e-cleanup-and-record.md) | 3. E2E（続き: 3.8〜3.10） |
| [04-docker.md](04-docker.md) | 4. Docker |
| [05-1password.md](05-1password.md) | 5. 本物の 1Password（R9、N4） |
| [06-from-m3.md](06-from-m3.md) | 6. M3 から送られたもの |
| [07-hosts-and-users.md](07-hosts-and-users.md) | 7. host、slapex、ほかのユーザー（(C)） |
| [08-secret-and-safety.md](08-secret-and-safety.md) | 8. secret と安全 |
| [09-tests.md](09-tests.md) | 9. テスト（(A)） |
| [10-pull-requests.md](10-pull-requests.md) | 10. 実装の PR の分け方 |
| [11-attended-sessions.md](11-attended-sessions.md) | 11. 立ち会いの回 |
| [12-decision-points.md](12-decision-points.md) | 12. 判断点 |
| [13-details.md](13-details.md) | 13. 作者が決めた細部 |
| [14-spec-changes.md](14-spec-changes.md) | 14. README に入れる変更（P7 で入れる。案） |
| [15-manual-changes.md](15-manual-changes.md) | 15. 手順書に入れる変更（P4 で入れる。案） |
| [16-open-items.md](16-open-items.md) | 16. 未決のこと、危険、測る一覧、M5 への申し送り |
| [17-checked.md](17-checked.md) | 17. 確かめたこと |
