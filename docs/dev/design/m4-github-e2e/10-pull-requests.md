# 10. 実装の PR の分け方

## 10.1 PR の表

(A) の PR を先にすべて出し、(B) と (C) の回は、その PR が main に入ってから行う（P6 と P7 だけが、回の後）。P3（`doctor` の起動試験）はない（J10 = T3 の決定。番号は詰めない）。

| PR | ブランチ（例） | 触るファイル | 依存 | 分類 | 完了の条件 |
|---|---|---|---|---|---|
| P1 | `m4-init-github` | `internal/preset/`（新規。`github.toml.example` を含む）、`internal/ops/init.go`、`internal/cli/cli.go` の `init` の振り分けと usage、それぞれのテスト | なし | (A) | §2.4 のテストと `check`、`test-darwin` が通る |
| P2a | `m4-e2e-core` | `internal/e2e/` の tag のないファイルだけ（書き込み先の定数、run の印、掃き出しの選び方、依存の組、記録の組み立て、参照のファイルの確かめ、TOML の書き出し、解決先の確かめ、`gate_test.go`）と、そのテスト。補うフォルダの一覧を共有にする小さな変更（§3.2。要るなら `internal/cli` か `internal/procenv`） | P1（`preset.Example` を使う）。J3、J5、J12、J13 の決定（そろった） | (A) | §9 の tag のないテスト（対象の固定と回収を、偽物の tool の答えで）と `gate_test.go` が、`check` と `test-darwin` で通る。GitHub にも本物の `op` にも届く道がない（tag のあるファイルがまだない） |
| P2b | `m4-e2e-run` | `internal/e2e/` の tag のあるファイル（呼ぶ順と、本物の起動）、`scripts/manual/e2e/run.sh`（新規。フラグの契約を持つ。`scripts/manual/e2e/` の持ち主は P2b） | P2a。J2、J7 の決定（そろった） | (A)。走らせるのは (B) S1 | `go vet -tags e2e` と lint が通る。tag つきのテスト用バイナリを、`dev` コンテナで印（`MCP_RELAY_E2E=1` とパスの環境変数）つきで実行すると、`op` がないので、何も起動せずに失敗する（§3.4 の 1 で止まる）。印がなければ skip する。PR の本文に、`run.sh` のフラグの一覧（§11.1 の名前）を書く |
| P4 | `m4-manual-steps` | `docs/dev/manual-test/`（#34 の host ごとの手順を含む）、`docs/dev/test-doubles/` §2.3（E2E の例外の1文）、`scripts/manual/` のうち `scripts/manual/e2e/` 以外の小さな補助（要るなら。K6 の host の確認のスクリプトの直し、K10 の helper の直し） | J1、J2、J4、J6、J8、J10、J11 の決定（§12 の頭の表）。P2b の `run.sh` のフラグの一覧。`CLAUDE.md` の例外の文（J1。オーケストレーターがユーザーの承認を得て入れる）が先に入っていること | (A)（文書） | §15 の変更が入る。S1〜S3 の手順が、前提、行うこと、承認すること、記録、戻し方の順で書かれている。`docs/dev/test-doubles/` と `CLAUDE.md` の決まりが食い違わない |
| P5 | `m4-m3-candidates` | K3 のログの直し（`internal/hub` の該当の箇所）、K7 の注（`docs/dev/design/m1-hub/`）、K9 の未来形（m1、m2 のメモ） | オーケストレーターの §0.7 の決め | (A) | `check`、`test-darwin` が通る |
| P6 | `m4-after-s1`（S1、S2 の結果しだいで 0〜数本） | `internal/secret`（D23 の切り替え、モックの fixture）、`internal/testutil/opmock`、`internal/testutil/fakedocker`、`docs/dev/test-doubles/` §6.5、placeholder の扱い（J11 の (b)） | S1、S2 の結果 | (A) | 直したものごとのテスト |
| P7 | `m4-docs-wrapup` | README（§14 の変更）、`docs/dev/manual-test/` の実測の欄、雛形の PAT の注記（J7 の結果で変われば） | S1〜S3 の結果、J4 の決定（F3 と (h2)）。P6 と、P6 の後の確かめ直し（P6 が雛形や `op` の扱いを変えたら、その分の S1 の行をやり直した結果）の後 | (A)（文書） | 仕様 §12 の M4 の完了の記録（J4 の形で） |

## 10.2 並びと並行

- 第1波（並行できる）: P1、P5。P2a は P1 の `preset.Example` の宣言（§2.2）に依るので、P1 と同時に書き始めてよいが、main に入れるのは P1 の後。
  - **注（2026-12-16）:** P2a は、`preset.Example` を使わない形にした（雛形のバイト列を引数で受ける。オーケストレーターの決め）。P1（PR #88）と P5（PR #87）は main に入った。P2a は PR #89。P2b は、P2a の公開の入口（PR #89 の本文の一覧）と、`preset.Example("github")` を使う。
- 第2波: P2a の後に P2b。P4 は、P2b のフラグの一覧と、`CLAUDE.md` の例外の文の後（J の答えはそろった。§12 の頭の表）。
- S2 は P4（#38 と #17〜#28 の手順）の後。S1 は P1、P2a、P2b、P4 の後。回と PR の依存の全部は §11 の表。S3 は P1 の後（slapex の試しに `init` を使う）と、S1 の後（本物の PAT で tool が通ることを先に確かめる）。
- P6 は S1、S2 の後。P7 は、P6 と、その後の確かめ直しの後で、最後。
- P2b と P4 は、`run.sh` のフラグの名前で結びつく。フラグの契約と `scripts/manual/e2e/` は P2b が持ち（オーケストレーターの決め）、P2b の PR の本文に、フラグの一覧を書き、P4 はそれを引く。
- CI の workflow は、どの PR でも変えない（J3 の決定で、CI に `go vet -tags e2e` を足さない）。
