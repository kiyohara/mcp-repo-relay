# 1. 範囲と package の境界

## 1.1 M3 で入れるもの、入れないもの

| 領域 | M3 で入れる | 入れない（行き先） |
|---|---|---|
| idle | 見張り、判定の所と優先、止め方、`last` の定義、固定の行、health の `activity` | 本文の読みの期限（〔Y2 = (a)〕）、`idle_timeout` の下限 |
| 記録 | `meta.json`、`leftovers`、upstream の状態、起動の直後の `OnSpawn` | `hub.pid`、開始時刻の印、daemon の記録 |
| 残り | 記録から知らせる（次の hub の WARN、`ps`、`doctor`） | signal、削除（U1） |
| 停止 | `POST /_relay/stop`（U2）。SIGHUP は D43 のまま | watchdog（〔Y5 = (c)〕）、N 回目の signal |
| コマンド | `ps`、`stop`、`logs`、`doctor`（起動を伴わない確かめ） | `doctor` の起動試験（U4。M4）、`init`（M4） |
| ログ | `ps` と `doctor` が `hub.log` の大きさを出す | 回転（U3。M4 で量を測ってから） |
| PATH | `procenv.CompletePath` と、cli の入口での適用 | GUI 経由の host での確かめ（M4） |
| relay | `--state-dir` を渡す。state dir のファイルの読み方（`OpenPrivate`）、`RespawnsPath` | 起動し直しの数え方の変更（O-3 の I3）、M2 の見直しの候補（§9.1） |

## 1.2 package の境界

- `internal/state`: state dir の中のファイルの名前と形（`meta.json`、`leftovers`）、読み書き（待たない、link をたどらない、自分の通常のファイルだけ）、一覧、作らない lock の見方。**プロセスにも Docker にも触らない。** 環境は引数で受け取る【読: `internal/state/state.go` の `Home`】。
- `internal/hub`: idle の見張りと止め方、判定の所の優先、health の `activity`、`/_relay/stop`、upstream の記録を外に渡す口（`RunOptions.OnUpstream`）。**state dir を知らない**（M2 と同じ。記録のファイルを書くのは cli）。
- `internal/upstream`: 起動の直後に pid を知らせる口（`Options.OnSpawn`）。**標準ライブラリだけに依る、いまの形を保つ**【読: `internal/upstream` の import】。
- `internal/relay`: hub に `--state-dir` を渡す。state dir のファイルを `OpenPrivate` で読む。
- `internal/cli`: hub の入口（state dir を開いて lock と結びつけ、config を解釈して kind を知り、記録を書く。PATH の補完）、relay の入口（PATH の補完）、運用コマンドの引数と終了コード。
- `internal/ops`（新規）: 運用コマンドの本体。環境、stdout、stderr を引数で受け取り、自分のプロセスの環境を読まない。
- `internal/procenv`: `CompletePath`。
- `internal/testutil`: `fakedocker` と `fakeupstream` に足すもの（§11.4）。import するのは `_test.go` だけ。
