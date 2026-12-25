# 9. M2 から来た見直しの候補

## 9.1 扱わないもの

| # | 候補 | 理由 |
|---|---|---|
| M2-9 | 起動の失敗のとき、読みの goroutine が持つ1行に error が返らない | 待ち行列がいっぱいになるほどの要求を、本物の host は `initialize` の答えの前に送らない（M2 の理由のまま）。M3 で起きやすくならない |
| M2-10 | 4xx の batch に別の POST の `id` が混ざる | 直すには POST をまたいで `id` を確かめる必要があり、D69 の外に出る |
| M2-11、M2-12 | 大きな config の引き渡しの途中、入口が戻った後の signal | M2 でも未割り当て。M3 で起きやすくならない |
| M2-13 | host が stdout を読まない間の signal で `DELETE` が送られない | 要るのは session を持つ upstream だけで、github-mcp-server は stateless。その側も、hub の idle の終了で upstream ごと止まる |
| M2-15 | 記録が1行多い、D8、host の起動し直しを数えない | M2 の分かっている限りのまま |
| M2-18 | ready の直後に終わった hub が起動の失敗に扱われる | 安全な側。idle での終了は ready の後 `idle_timeout` まで起きない（§4.2 の基準） |
| M2-19 | dial の確認と upstream の自分の終了が重なる | オーケストレーターの判断（2026-12-06）のまま。idle との重なりは §4.4 で決めた |

## 9.2 state dir の中のファイルの読み方（M2-16）

- `state.OpenPrivate`（§3.1）を、state dir の中のファイルを読む全部の所で使う: `internal/state` の `readSmallFile`（`start-failed`、`respawns`、`socket-path`）、`internal/relay/start.go` の `hubLogLines`、`internal/relay/relay.go` の `stoppedNotVerified`、M3 の `ReadMeta`、`ReadLeftovers`、`logs`【読: `internal/state/state.go`、`internal/relay`】。足す確かめは、link をたどらない、自分のもの、group と other のビットが 0、を開いた fd で。
- `hub.log` を追記で開く側（relay の `spawn`）は変えない（M2-16 は読み取りの項目。骨子にない。§15.1）。

## 9.3 `respawns` のパスの関数（M2-17）

- `(*state.Dir).RespawnsPath()` を足し、`internal/relay/relay.go` の `respawnsName` と `internal/state/respawns.go` の定数の2重を1つにする。
