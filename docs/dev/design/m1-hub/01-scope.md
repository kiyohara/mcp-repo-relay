# 1. 範囲

完了条件（偽 upstream に `initialize` → `tools/list` → `tools/call` が hub 経由で通り、注入したヘッダが届く）を満たす最小の形にする。後のマイルストーンの分は、受け口だけを置く。

| 項目 | M1 でやること | 後に送るもの |
|---|---|---|
| 入口 | `hub.Run(ctx, RunOptions)` と、前景で動く最小の `hub` サブコマンド（J1） | `--key`、detach、relay からの起動（M2） |
| config | 全キーを読み、検証する（`[lifecycle]` も） | `idle_timeout` を使うのは M3。relay が key を計算した内容を hub に渡す口は M2 |
| socket | 渡されたパスに 0600 で listen する。既にあればエラー | パスの決定、state dir、lock、stale の掃除（M2） |
| idle | `Server.Activity()`（入口の確認を通った最後の `/mcp` のリクエストが来た時刻、応答中の数。§6.3）を公開するだけ | タイマーと終了。`last` を終わった時刻でも動かすかを決める（M3。§6.3） |
| 停止 | `ctx` の取り消しで、転送をやめ、upstream を止めてから戻る。CLI は SIGINT と SIGTERM を `ctx` につなぐ（J1）。SIGHUP も足した（D43。§7） | hub が kill -9 されたときの孤児の掃除、復旧（M3） |
| PATH の補完 | しない。hub の子プロセスの解決は、すべて渡された環境で行う（§2.1） | 補完の実装と、その形（M3、D20）。relay の側の解決（M2） |
| ログ | `*slog.Logger` を受け取る。CLI は stderr に出す。hub 自身が書くものに、upstream が決められるバイト列を出さない。CLI は、標準の `log` の出力先を、中身を出さない writer に向ける（D34。§6.3） | `hub.log`、`meta.json`（M2、M3） |
| コンテナの label | `mcp-repo-relay.server=<name>` | key の label（M2。孤児を探すのは M3） |
| D14 | 何もしない（本文を解釈しない。D51 で本文を最後まで受け取るようになったが、中身は見ない）。`Mcp-` で始まるヘッダは通す | `server/discover` の扱い（M2、relay） |

**注（2026-12-10。M4 の P5）:** 上の表の「M3」の分は、M3 で次のようになった（`docs/dev/design/m3-lifecycle/` §0.3）。idle での終了は PR #75 で入り、`last` は、要求ごとに来た時刻と終わった時刻の遅いほうの最大になった（D94。時計は D84）。kill -9 の後の孤児は、プログラムが消さず、手がかりを記録して知らせるだけにした（D76。記録と知らせは PR #74、#76、#77、#79）。PATH の補完は、cli の入口で、自分が使い子に渡す環境を組み立てる形で入った（PR #73。D92）。記録は `meta.json` と `leftovers` で、`hub.pid` は作らない（PR #76、#77。D95、D93）。`hub.log` は M3 では回転せず、`ps` と `doctor` が大きさを出す（D78。PR #79）。key の label の付いたコンテナは、`doctor` が記録と照らして知らせるだけで、消さない（PR #79。D76、D97）。
