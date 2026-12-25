# 4. idle での終了

## 4.1 前提

- README §6.3 と N1: 応答中のリクエストがなく、最後のリクエストから `idle_timeout` を超えたら、upstream を止めてから終わる。`Mcp-Session-Id` は数えない。本文を受け取っている途中も応答中に数える（D51）。
- **応答中に数えるもの**【読: `internal/hub/server.go` の `forward`】: 入口の確認を通った `/mcp` の POST、GET、DELETE の、確認の後から handler が戻るまで（本文の受け取りと、SSE を含む応答の全部）。数えないのは、health、`/_relay/stop`、入口で断った要求。
- relay は GET の SSE を張らないが、session を持つ upstream では終わりに `DELETE` を送る【読: `m2-relay.md` §6.7】。同じ socket に来るほかのクライアントの GET も数える。
- `Drain` は、`draining` を立てて応答中の要求を待ち（`drainTimeout`、5 秒）、残った要求を取り消して接続に読み書きの締め切り（`drainGrace`、1 秒）を付け、その後、handler が戻るのを**期限なしで**待つ【読: `server.go` の `Drain` の最後の `waitFlights(nil, waiting)`】。

## 4.2 `last_request` と基準

- **`last_request` の定義（1つ）:** 入口の確認を通った要求ごとに、来た時刻と終わった時刻の遅いほう。その最大。hub が受け始めてからの全部の要求を含み、ready の前の要求も含む。要求がなければ空。来たときと、`forward` の後始末（flight を外す所、`s.mu` の中）で、`last = max(last, now)` とする。理由: 来た時刻だけだと、長い SSE が閉じた直後に idle と見なす（M1 §6.3）。
- **idle の基準:** `base = max(readyAt, last)`。`readyAt` は、`Run` が ready の行を出す直前の時刻。要求のない hub が最初の tick で終わらない。
- health の `activity`: `last_request` は上の `last`（RFC 3339、UTC。なければ空）、`in_flight` は応答中の数。`readyAt` は出さない。
- **実装での決め（PR #75）:** monotonic の読みが同じ2つの組では、後に見たほうを取る。`base` の `max` で `readyAt` と `last` が同じなら `last`。`last_request` は秒まで（`time.RFC3339`）。

## 4.3 時計 〔Y3 = (c)〕

- 決め (c): 時刻はどれも、壁時計の値と monotonic の値を同時に取った組にする（既定は `time.Now()` から取る。テストは `RunOptions.Clock` で替える）。**次のどちらかが成り立てば idle:** `now.mono - base.mono >= idle_timeout`（monotonic の差）、`now.wall.Sub(base.wall) >= idle_timeout`（壁時計の差）。`wall` は monotonic の読みを外した `time.Time`（`Round(0)`）で持つ。外さないと `Sub` が monotonic で比べ、壁時計の差にならない。`last` と `base` の `max` は、どちらも monotonic で比べて組ごと選ぶ（壁時計が戻っても、古い時刻の組が選ばれない）。
- 効き目: 眠りの間は、壁時計の差が進む（monotonic は眠りの間に進まない【推】）。壁時計が後ろに戻っても、monotonic の差が進む。前に飛ぶと早く止まる（安全な側）。**限り:** 眠りと後ろへの飛びが重なると、どちらの差も進まず、延びうる。
- 見張りの間隔は `min(idle_timeout / 4, 30 秒)`、下限 10ms（§14）。遅れは、ふつう間隔の分まで（`idle_timeout` が 40ms より短いと下限が効いて 25% を超え、スケジューラの遅れも足される）。

## 4.4 判定の所と優先

- **判定の所:** idle は、いまの `Run` の `select`（`ctx.Done()`、`up.Done()`、`srv.checkFailed()`、`served`）に、もう1つの場合として入れる【読: `internal/hub/run.go` の手順 9】。見張りは tick ごとに `Server` の `claimIdle(now)` を呼ぶ。`s.mu` の中で、flight が 0 で、§4.3 の条件が成り立ち、`draining` でも確認の失敗でも `stopAccepted`（§6.1）でもなければ、`draining` を立てて true を返し、見張りは idle の channel を閉じる。判定と印が1つの鍵の中なので、その間に要求は入らない（入口の判定も同じ鍵の中）。
- **優先:**
  1. `select` が目を覚ました時点の決め方は、いまのまま（取り消し、upstream の終了、確認の失敗）【読: `run.go` の `canceled`、`upstreamGone`、`checkFailed`】。idle は、そのどれでもないときだけ。
  2. idle に決めた後、`Upstream.Stop` が戻ってから、その時点で見える確認の失敗を1回だけ見る: `isDone(srv.checkFailed())`、または `up.Done()` が閉じていて `up.Err()` が `ErrNotVerified`。見えれば**確認の失敗が勝つ**: 固定の行（口 (iii)）を1回出し、終了コード 3（D56）。後始末を確かめられなければ 4 が先（下の 4）。
     - 拾えるのは、exec の upstream が `Stop` より前に latch した失敗だけ。`Stop` の中で `u.mu` の下に「`Stop` が先か latch が先か」が決まり、latch が先なら `up.Err()` がそれを返す【読: `internal/upstream/exec.go` の `Stop`、`latch`、`wait`】。`Stop` が先（`done` が開いていて、持ち主の失敗がまだ記録されていない時に `Stop` が来て、`stopFirst` が立った）なら、その後の dial の失敗は「止める途中」（`errStopping`）で latch されず、確認の失敗ではない（M2 の決まり。`m2-owner-check.md` §5.1）。Server の印は `Dial` が戻った後に立つので遅れうるが、`up.Err()` が先に見せる。「`claimIdle` の後のすべての dial の失敗が勝つ」とは言わない。
  3. idle に決めた後に upstream が自分で終わった（確認の失敗でない）場合は、idle のまま。
  4. 後始末を確かめられなければ、4（`PhaseCleanup`。D30。`finish` のまま）。
- **実装での決め（PR #75）:**
  - `claimIdle` は引数の `now` を取らない（`claimIdle(ready, timeout)`）。flight、`draining`、確認の失敗を見た後に、`s.mu` の中で自分の時計を読む。upstream の終了は見ない（オーケストレーターの決め。`select` の優先で扱う）。
  - 終わりの理由は、`select` の直後に取った状態から、純関数（`decideEnd`）で決める。見張りの goroutine を待つ間に取り消しが来ても、決めた終わりは変えない。
  - idle 以外が勝ったときは、`unclaimIdle` で、claim だけが立てた `draining` を戻す（`Drain` と `Shutdown` が立てたものは戻さない）。そのため、`Drain` のない道（upstream の終了、確認の失敗）では、後始末の間に来た要求は `shutting_down` でなく、`upstream_exited`、`upstream_not_verified`、dial の失敗のどれかを受ける。`Drain` のある道（取り消し、`Serve` の失敗）では、idle 以外でも、`Drain` の間は `shutting_down` を受ける。
  - idle の固定の行の前に、`Shutdown` に加えて listener を明示して閉じる。idle で起きた後に見た `Serve` の誤りは、WARN の行（`the server stopped with an error`）になり、結果は変えない。`Serve` の終わりで起き、起きた時点で、取り消し、確認の失敗、upstream の終了のどれも見えなかったときは `PhaseListen`（どれかが見えれば、`decideEnd` の順で、そちらの終わりになる）。
  - idle の判定は、どちらかの時計の差が期限に達したら（`>=`）。見張りの間隔は `max(10ms, min(timeout/4, 30s))`。確認の失敗が勝ったときの終了コードは、後始末が済めば 3、済まなければ 4。
  - 分かっている限り: claim と別の起きる理由が同じ瞬間だと、`draining` が一瞬立ち、その間の要求は 503 `shutting_down` を受ける。darwin の monotonic の時計（`mach_absolute_time`）が眠りの間に進まないことは、読んだだけ【推】。

## 4.5 止め方（O-3 の I1）

- 順番: `claimIdle` → `Shutdown`（listener を閉じる。socket のファイルも消える【読: `run.go` の「Serve has closed the listener, which removed the socket file」】）→ idle の固定の行 → `Serve` の戻り → `Upstream.Stop` → §4.4 の 2 → `finish`。signal のとき（`Drain` → `Stop` → `Shutdown`）の並べ替えで、段ごとの待ちの予算（`StopBudget` の数字）は D37 のまま。期限のない待ち（signal のときの `Drain` の最後、記録の fsync）は残り、合計の上限は約束しない（§6.3）。
- `claimIdle` から listener を閉じるまでに、使い回した接続で来た要求は 503 `shutting_down` を受け、relay は送り直さない（D66）ので、host に error が返る。書き切った後に切れた要求は、その要求の失敗（`response_incomplete`）。
- listener を閉じた後の要求は、dial に失敗する。relay は、何も書けなかった要求を、hub を見直してから1回だけ送り直す【読: `internal/relay/proxy.go` の、書いていない失敗を `retry` に渡す所と `onEvent`】。hub が upstream を止めている間（exec 15 秒、docker 35 秒）は、lock が持たれて socket がないので、relay は起動の途中の hub と同じに見て待つ【読: `internal/relay/start.go` の `start`】。lock が空けば、起動し直しの口を通って新しい hub を起動し、送り直す。
- **それでも host に error が返る場合:** session を持つ relay（起動し直さずに終了コード 3）、起動し直しの上限、新しい hub の起動の失敗、host の要求の期限が「止まるのを待つ時間 + 起動の待ち」より短いとき。新しい hub が `op://` を解決すれば、承認が出うる。
- この間、`ps` には `busy` と出る（§7.2）。

## 4.6 終了コードと固定の行

- **終了コードは 0**（O の Y1。§13.2）: idle で止まり、後始末も済んだ。確かめられなければ 4、確認の失敗が勝てば 3。
- idle で止めるとき、`level=INFO` の固定の行 `msg="stopping the hub because it was idle"` を1行出す。値は別の欄（`idle_timeout=30m0s`）。この行は「止めるつもり」の印で、「きれいに終わった」の証拠ではない。relay はこの行を使わない。

## 4.7 本文の読みの期限 〔Y2 = (a)〕

- 決め (a): 付けない。本文の途中で止まったクライアントがいると、hub は idle で終わらない。relay は本文をメモリから一度に書き切るので、当たらない【読: `m2-relay.md` §6.3】。開いた SSE も hub を生かすので、`idle_timeout` は、どのみち token の寿命の絶対の上限ではない。README §7 にそう書く（§16）。

## 4.8 relay から見た idle の後

- idle で hub が終わった後の relay の動き【読: `internal/relay/start.go` の `start`、`underLock`、`relay.go` の `respawnGate`、`proxy.go`】:
  - **使い回す:** ほかの relay が起動した新しい hub が答えれば、それを使う（起動し直しの口を通らない）。
  - **起動を断る:** 自分が起動する番になったときだけ口が聞かれ、session を持つ relay は終了コード 3。
  - **session を失う:** session を持つ relay が新しい hub を使い回すと、upstream の印のない 404 で終わる。github-mcp-server は stateless なので当たらない。
- **起動し直しは数える（O-3 の I3。D64 のまま）:** relay は、最初の起動のほかは、理由を分けずに数える【読: `respawnGate`】。10 分の窓に3回あれば、4回目を断る。起動し直しが全部 idle により、時計がふつうに進み、`respawns` の行がどれも読めて過去の時刻なら、`idle_timeout` が 10 分 / 3（約 3 分 20 秒）より短いときだけ当たる。窓の中にほかの理由の起動し直しがあるとき、`respawns` に未来の時刻か読めない行があるとき（どちらも窓の中に数える【読: `internal/state/respawns.go` の `RespawnsWithin`】）、壁時計が前に飛んで idle が早まったとき（§4.3）は、それより長い `idle_timeout` でも当たりうる。
- `idle_timeout` に下限は置かない（README §5.2 の「正の値」のまま）。README §5.2 に「数分より短い値は勧めない」と書く（§16）。テストは短い値を書く。
