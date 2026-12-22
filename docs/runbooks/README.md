# 回の手順書（目次）

M4 の確かめを、だれが、何で行うか（2026-12-22 の決定。README §10 の D99〜D101）。**ユーザーが読むのは、[s1.md](s1.md) の1枚だけ。**

| 回 | 行う人 | 使うもの | 見ること（[manual-test.md](../manual-test.md) の番号） |
|---|---|---|---|
| S1 の前の確かめ | オーケストレーター | `scripts/manual/pre-s1/run.zsh` | #53〜#55 |
| S2（Docker の前提） | オーケストレーター | `scripts/manual/s2/run.zsh` | #17〜#28、#32、#33、#38 |
| 残るコンテナ | オーケストレーター | `scripts/manual/leftover/run.zsh`（token なし） | #57、#58 の1つ目 |
| **S1（1Password と E2E）** | **ユーザー** | **[s1.md](s1.md)**（`scripts/manual/opcheck/run.zsh`、`scripts/manual/e2e/s1.sh`） | #1〜#5、#7、#8、#10、#13、#50、#52、E2E |
| S3（host と、ほかのユーザー） | この版では行わない | - | #34〜#37、#42〜#49、#51、#59、#60、slapex |

- S1、S2 と、S1 の前の確かめ、残るコンテナの確かめは済んだ（2026-12-22、23）。結果は [results/m4.md](../results/m4.md)。`scripts/manual/` の `pre-s1`、`s2`、`leftover` は、main に入っている。
- 結果は `bin/manual-results/<名前>-<UTC の時刻>/`、E2E の記録は `bin/e2e-records/<UTC の時刻>/`。どちらも、オーケストレーターが読む。
- 今回は行わない項目: #6、#9、#10a、#11、#12、#14〜#16、#29〜#31、#56、#58 の2つ目。
