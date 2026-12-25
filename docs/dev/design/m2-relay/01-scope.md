# 1. 範囲

| 項目 | M2 でやること | 後に送るもの |
|---|---|---|
| relay の入口 | `mcp-repo-relay <name> [--root <dir>] [--config <file>]`。予約名（B3 = N1） | `--share-worktrees`（仕様 §6.4。v2 の候補） |
| repo root、key、state dir | §4 の全部。socket の置き場所の決め方 | `hub.pid`、`meta.json`（M3 の `ps`） |
| hub の起動と再利用 | lock の引き渡し（B1 = L1）、spawn（`Setsid` で切り離す、`hub.log`）、ready 待ち、stale な socket の片づけ、起動の失敗の扱い（B7 = F1。§5） | 残ったコンテナとプロセスの掃除（M3。key の label は M2 で付ける） |
| 中継 | stdio ⇔ Streamable HTTP（§6）、hub の失敗の見せ方（§7） | GET の SSE、途中で切れた SSE の再開（§6.7。必要になったら） |
| 運転中に hub が終わったとき | 要求が来たときに起動し直す（B2 = K1。上限は K1b と口 (iii)。§8） | idle timeout そのもの（M3）。hub が upstream を起動し直す形（K2。採らなかった案。§14.4） |
| signal と終了コード | relay の分（§9） | hub の watchdog、切り離した hub の SIGHUP（M3） |
| プロトコルの版（D14） | `server/discover` に relay が自分で答える。code は `-32601`（2026-12-06 の確認の結果で確定。§10.2） | ヘッダは作らない（2026-12-06 の C2 の結果。§10.3 の場合 2） |
| PATH | relay は補わない。`git` は relay の環境の PATH だけで探す | 補完（M3。D20） |
| `ps`、`stop`、`logs`、`doctor`、`init` | なし（いまの「not implemented yet」のまま） | M3、M4 |
| hub の側 | relay が使う口だけを足す（§3.4）。持ち主の確認はもう1本 | - |

**M2 で最低限要るもの（stale な socket と lock）:** stale な socket は、M2 の relay が片づける（lock が空いていて、socket に接続できないとき。§5.6）。lock は、プロセスが死ねば kernel が放す（§17 の【実測】）ので、stale な lock は起きない。hub が kill -9 されたときに、次の relay が hub を起動し直すこと（README の M3 の完了条件の後半）は、M2 の形で成り立つ。残った upstream（exec のプロセス、コンテナ）を消すのは M3。

**注（2026-12-10。M4 の P5）:** 上の表と段落の「M3」の分は、M3 で次のようになった（`docs/dev/design/m3-lifecycle/` §0.4）。残った upstream は、プログラムが消さず、知らせるだけにした（D76。M3 の完了条件も「消える」から「知らせる」に狭めた）。`meta.json` は入り、`hub.pid` は作らない（D95）。idle timeout は PR #75 で入った（D82、D84、D94）。hub の watchdog は作らず、切り離した hub の SIGHUP の扱いは変えない（D86）。PATH の補完は PR #73 で入った（D92）。`ps`、`stop`、`logs`、`doctor` は M3 で入った（PR #79、#80。D87〜D89、D96〜D98）。`init` は M4（`docs/dev/design/m4-github-e2e/` §2）。
