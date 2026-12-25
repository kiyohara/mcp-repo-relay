# 回の手順書（目次）

M4 の確かめを、だれが、何で行うか（2026-12-22 と 23 の決定。README §10 の D99〜D101、D106〜D109）。**ユーザーが読むのは、S1 は [s1.md](s1.md)、S3 は [s3.md](s3.md) の、それぞれ1枚だけ。**

| 回 | 行う人 | 使うもの | 見ること（[manual-test.md](../manual-test.md) の番号） |
|---|---|---|---|
| S1 の前の確かめ | オーケストレーター | `scripts/manual/pre-s1/run.zsh` | #53〜#55 |
| S2（Docker の前提） | オーケストレーター | `scripts/manual/s2/run.zsh` | #17〜#28、#32、#33、#38 |
| 残るコンテナ | オーケストレーター | `scripts/manual/leftover/run.zsh`（token なし） | #57、#58 の1つ目 |
| **S1（1Password と E2E）** | **ユーザー** | **[s1.md](s1.md)**（`scripts/manual/opcheck/run.zsh`、`scripts/manual/e2e/s1.sh`） | #1〜#5、#7、#8、#10、#13、#50、#52、E2E |
| **S3（host と slapex の複製）** | **ユーザー** | **[s3.md](s3.md)**（`scripts/manual/e2e/s3.sh`） | #34、#45、#59、§9 |
| S3 の任意の1項目（別のユーザー） | ユーザー | [s3.md](s3.md) の最後（`scripts/manual/other-user/run.zsh`） | #42〜#44（#37 を含む） |
| `git` と key | オーケストレーター | `scripts/manual/keys/run.zsh` | #47、#48 |

- S1、S2、S3 と、S1 の前の確かめ、残るコンテナ、`git` と key の確かめは済んだ（2026-12-22、23）。S3 の任意の1項目（別のユーザー。#42〜#44）は、行っていない。#59 の PATH の補完は、S3 では測れなかった（未測定）。この2つを残したまま、M4 を閉じた（2026-12-24。README §10 の D112）。結果は [results/m4.md](../results/m4.md)。`scripts/manual/` の `pre-s1`、`s2`、`leftover` は、main に入っている。
- 結果は `bin/manual-results/<名前>-<UTC の時刻>/`、E2E の記録は `bin/e2e-records/<UTC の時刻>/`。どちらも、オーケストレーターが読む。
- 今回は行わない項目: #6、#9、#10a、#11、#12、#14〜#16、#29〜#31、#56、#58 の2つ目（2026-12-22。D100、D101）。#35、#46、#49 と、host の確認の未測定の回（起動の待ち、閉じ方、サブフォルダ、worktree）（2026-12-23。D109）。#36 は先送り。
- release の手順は、ここでなく、[design/m5-release.md](../design/m5-release.md) の §2。最初の release の結果は [results/m5.md](../results/m5.md)。
- slapex の移行（M5 の後）の最初の数日に送った項目: #51、#60、`idle_timeout` の既定、`hub.log` の量（2026-12-23。D108）。
