# M1 調査: exec の upstream の port の窓を閉じる手

hub から upstream への転送で、upstream の port をほかのプロセスに取られると、注入したヘッダ（token）つきの要求がそこに届く。その窓を閉じる手の候補を洗い出し、動くかを確かめ、比べた。調査日は 2026-12-01。場所はユーザーの Mac（macOS 27.2.1、arm64）と `dev` コンテナ（Linux、arm64、root）。

- 2026-12-04 改訂: PoC とレビュー、レビュー役のメモを指す先を、一時フォルダ（scratchpad）から、リポジトリの [m1-port-window-poc/](../m1-port-window-poc/) と PR のコメントに替えた。中身（事実、数字、推奨、判断点）は変えていない。
- **製品のコードは変えていない。** PoC は worktree の中の一時フォルダで作り、worktree からは消した。PoC の原本は [m1-port-window-poc/](../m1-port-window-poc/) に置いた（build と lint の対象にならないよう、拡張子に `.txt` を足してある。動かし方はそのフォルダの README）。
- **どの手を採るかは、ユーザーが決める。** §8 の推奨は調査者の意見。
- このメモは、別の目のレビュー2回（PR #33 のコメントの1つ目と2つ目）を受けて直した版。
  - 1回目で分かった「同じユーザーの相手に A1b が破れる2つの形」は、調査者も自分で再現した（§5.1.3）。
  - 2回目で分かった G'（§5.1.3）は、レビュー役の実測だけ。
- 根拠の印:
  - **【実測】** この調査で動かして確かめた。
  - **【読んだ】** コードや文書を読んだだけ。
  - **【推測】** 確かめていない。
  - **【既知】** PR #31 のレビュー役が確かめたもの（§2 の出どころ）。
  - **【レビュー実測】** このメモのレビュー役が実測したもの。調査者は再現していない。

## 章の一覧

| ファイル | 中身 |
|---|---|
| [01-summary.md](01-summary.md) | 1. 要約 |
| [02-facts.md](02-facts.md) | 2. 窓の事実（確かめ済みのもの） |
| [03-scenes-and-candidates.md](03-scenes-and-candidates.md) | 3. 場面と候補 |
| [04-table.md](04-table.md) | 4. 候補 × 場面の表 |
| [05-candidates.md](05-candidates.md) | 5. 候補ごとの詳細 |
| [06-fit-with-v1.md](06-fit-with-v1.md) | 6. v1 の方針との相性 |
| [07-combinations.md](07-combinations.md) | 7. 組み合わせの案 |
| [08-recommendation.md](08-recommendation.md) | 8. 推奨と理由 |
| [09-decision-points.md](09-decision-points.md) | 9. ユーザーに決めてほしい点 |
| [10-unchecked.md](10-unchecked.md) | 10. 未確認のこと（M4 などに回すもの） |
| [11-appendix-poc.md](11-appendix-poc.md) | 付録: PoC |
