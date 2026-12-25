# 12. 実装の PR の分け方

## 12.1 PR の表

| PR | ブランチ | 触るファイル | 依存 | 波 | 完了条件 |
|---|---|---|---|---|---|
| P1 | `m3-path` | `internal/procenv`（`CompletePath`）、`internal/cli/relay.go` と `hub.go`（入口で補う）、`internal/cli/main_test.go`（`completeDirs` を空に。このファイルの持ち主は P1） | なし | 1 | 表のテスト。cli のテストの全部が、補うフォルダなしで通る。§11.5 の relay と hub の分 |
| P2 | `m3-state` | `internal/state`（§3.1 の全部。`BoundSocketPath` を含む）、`internal/relay/relay.go` と `start.go`（読む所を `OpenPrivate` に、`RespawnsPath`） | なし（〔Y9 = (a)〕。項目を外す関数は作らない） | 1 | §11.2 の state。`test-darwin.sh` の state と relay |
| P3 | `m3-hub-idle` | `internal/hub`（見張り、`claimIdle`、`last` と基準、時計、判定と優先、止め方、固定の行、health の `activity`、`Clock` と `IdleTick`） | なし（〔Y2 = (a)〕、〔Y3 = (c)〕で中身が決まる） | 1 | §11.2 の hub、§11.3 の確認の失敗と idle。`--race` |
| P4 | `m3-upstream-spawn` | `internal/upstream`（`OnSpawn`、`StageRecord`）、`internal/testutil/fakedocker` と `fakeupstream`（§11.4）、`docs/dev/test-doubles/` | なし | 1 | §11.2 の upstream。偽の Docker の CLI とコンテナが別に終わること。Linux と macOS。`--race` |
| P5a | `m3-hub-records` | `internal/cli/hub.go`（`--state-dir`、root と結びつけ、kind、§5.2 の書く時、Y10）、`internal/hub/run.go`（`OnUpstream`、none に戻す条件、§5.6 の取り消しとの順）、`internal/relay/start.go`（`--state-dir` を渡す）、`internal/relay/hubrole_test.go`、`internal/cli/hub_relay_test.go`、`internal/cli/main_test.go`（終了の観測の口と時計の関門） | P1（同じ `internal/cli/hub.go` と `main_test.go`）、P2、P3、P4 | 2 | 記録のテスト（lock だけ、両方、食い違い、作業フォルダから計算し直した key の食い違い）。§11.3 のうち P5a の印のもの（`ps` を使わない）。`--race` |
| P10 | `m3-hub-stop` | `internal/hub/server.go`（`/_relay/stop`）、`internal/hub/run.go`（`RequestStop` の受け渡し）、`internal/cli/hub.go`（cancel を渡す。stop の後の signal） | P3、P5a（同じ `internal/cli/hub.go` と `run.go`） | 2（P5a の後） | §11.2 の P10。`--race` |
| P7a | `m3-ops-read` | `internal/ops`（`ps`、`logs`、`doctor`、共通の選び方）、`internal/cli/cli.go` と新しいファイル（4つのコマンドの引数と振り分け。`stop` の振り分けもここ） | P5a | 3 | 表示と選び方の単体。何も消さず、lock を作らないこと。表示の逃がし。§11.3 のうち P7a の印のもの。§11.5 の分。`--race` |
| P7b | `m3-ops-stop` | `internal/ops`（`stop`）、`internal/cli` の `stop` のファイル | P7a、P10 | 3（P7a の後） | §7.3 の各結果。§11.3 の重ねた stop と入れ替わり。§11.5 の分。`--race` |
| P9 | `m3-acceptance` | `internal/cli` の新しいテストのファイル（T-idle、T-kill9） | P5a、P10、P7a、P7b | 4 | §11.1 |
| P8 | `m3-readme` | README（§16）、`docs/dev/manual-test/`（§11.6）、このメモ（確定の印） | P1〜P4、P5a、P10、P7a、P7b、P9 | 5 | 文書だけ |

- 10 本（前の版は 13 本）。消えた PR: P5b（起動の前後の見分けと壊す動作）、P6（回転）、P7c（`doctor --start`）、P5c（watchdog。〔Y5 = (c)〕）。新しい PR: P10（stop の口。U2）。縮んだ PR: P2（fd からの写しがない）、P4（`ProcessStart`、`BootTime`、見分けがなく、`OnSpawn` と偽物だけ）。
- **実装での決め（PR の番号。2026-12-09）:** P1 は #73、P4 は #74、P3 は #75、P2 は #76、P5a は #77、P10 は #78、P7a は #79、P7b は #80、P8 は #81、P9 は #82。P9 は、表の T-idle と T-kill9 に加えて、relay が起動した hub の `stop` のテスト（`TestAcceptStop`）を足し、テストの hub の役の自死の口（`internal/cli/hub_self_kill_test.go`）を置いた（§11.1 の注）。

## 12.2 波と並び

- 波 1 の P1〜P4 は、触るファイルが重ならない。起動の直後の口は upstream の package にしか置けない（§3.3）ので P4 に置き、hub の側のつなぎを P5a に置いた。
- P1 と P5a は `internal/cli/hub.go` と `internal/cli/main_test.go` を共有するので、P5a は P1 の後。P5a と P10 は、`internal/cli/hub.go` と `internal/hub/run.go` を共有するので、P10 は P5a の merge の後に出す（書き始めは並べてよい）。
- P5a の受け入れは `ps` を使わない（`ps` は P7a）。`ps` で見る確かめは P7a と P9 に置いた。
- コマンドの振り分けは P7a が1回で持ち、P7b は `stop` の本体と、そのファイルだけを足す。そのため P7b は P7a の後。
- 共有のテストの部品（`internal/cli/main_test.go` の役）は P1 と P5a が持ち、P7a、P7b、P9 は新しいファイルに置く。
- P8 は、自分を除く全部の後。

## 12.3 PR ごとの決まりと、任せる点

- どの PR も、§3 の宣言を変えるなら実装の前に報告する。`go test` は本物の `op` も本物の `docker` も呼ばない（CLAUDE.md）。
- P3: `claimIdle` の鍵の中の手順の細部は任せる。§4.4 の優先と §4.5 の順番は変えない。
- P4: `OnSpawn` の失敗の後の止め方は、いまの起動の失敗の後始末（D37）にそろえる。
- P5a: §5.2 の書く時と順番、§5.6 の終了コードは変えない。
- P7a: 表の欄の幅と文の細部は任せる。§10.2 は変えない。
- pid の存在の確かめ方（signal 0 か `/proc`・libproc）は、P7a が簡単なほうを選ぶ（§2.2）。
