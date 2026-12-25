# 6. 停止

## 6.1 `POST /_relay/stop`（U2）

- **受ける形:** パスは `/_relay/stop` に完全一致、メソッドは POST だけ（ほかは 405。`Allow: POST`）。本文は JSON の `{"key":"<key>"}` だけで、1 KiB まで（超えれば 413）。読めない、形が違えば 400。upstream に渡さず、ヘッダを注入せず、応答中の数にも数えない。誤りの答えは、hub のほかの断りと同じ形（`X-Relay-Error` と、本文の `code`）。本文を読む前の断り（404、405、`Content-Length` で分かる 413）は `refuseUnread` と同じく、本文があれば `Connection: close`（D67）。答えとログに、要求のバイト列と JSON の decoder の誤りの文言を出さない（固定の code と型の名前だけ。D34）。
- **受ける hub:** `RequestStop` があるのは、§5.2 の結びつけが済み、自分の `--socket` がその state dir の `BoundSocketPath` と同じ hub だけ。前景の hub、`--lock-fd` だけで起動した hub、socket の違う hub は 404（古い hub と同じに見える）。202 を返す hub は、この state dir の lock を持ち（確かめ済み）、この state dir の socket で受けているので、その hub が終われば lock が空く（§7.3）。
- **key:** 本文の key が hub の key（`RunOptions.Key`）と違えば 409（`key_mismatch`）で、止めない（key のない hub は結びつけがなく、404）。
- **止まり始めは1回だけ。順番:** handler は `s.mu` の中で、前の要求を受けた印（`stopAccepted`）、`draining`（idle の判定か `Drain`）、確認の失敗（`failed`）、upstream の終了のどれかが立っているかを見る。立っていれば、`RequestStop` を呼ばずに 202 を返す（終わり方はもう決まっている）。どれも立っていなければ、同じ鍵の中で `stopAccepted` を立て、鍵の外で `RequestStop` を呼んで 202 を返す。`Run` が `draining` を立てる前に来た2つ目の要求も、`stopAccepted` で止まる。答えは `{"status":"stopping","pid":<hub の pid>}`。health は確認の失敗の間も `ok` を返しうる【読: `server.go` の `serveHealth`】ので、この判定は health に頼らない。
  - `RequestStop` は cli の止まり始めの状態（signal と共有。§3.2）を通るので、signal が先なら何もしない。
  - `RequestStop` を呼んだ後は、signal と同じ取り消し。hub はいつもの手順（`Drain` → `Stop` → `Shutdown`）で止まり、後始末が済めば 0、確かめられなければ 4（D30。202 の後も同じ）。
  - **言えるのはここまで:** handler が拾うのは、見た時点で server に届いている失敗（`failed`）か、`up.Done()` で見える終わりだけ。exec の upstream は latch を先に記録し、server の `failed` は `Dial` が戻った後に立つ【読: `internal/upstream/exec.go` の `latch`、`server.go` の `DialContext`】ので、latch 済みでまだ届いていない失敗は拾えない。そのときと、handler が見た後で失敗が起きたときに、`select` が取り消しを先に選べば、取り消しが勝ち、固定の行（口 (iii)）は出ない。signal と同じ、M2 で決めた扱い（`m2-owner-check.md` の `hub.Run` で latch と `Stop` が重なる場面の (1)）で、変えない。
- **hub は自分に SIGTERM を送らない**（O の決め。§13.2）: 重ねて来た要求が「無視した signal」の warn にならず、終わり方を決める所が `Run` の1か所のまま。
- **古い hub**（M2）は、知らないパスとして 404 を返す【読: `internal/hub/server.go` の `handle`】。listener を閉じた後の hub には、つながらない。`stop` の扱いは §7.3。
- **呼べる者:** socket に届く同じユーザーのプロセスなら誰でも（U2。kill できる範囲と同じ）。
- 本文の上限 1 KiB と code の名前 `key_mismatch` は、このメモが決めた（§14）。

## 6.2 SIGHUP（O-3 の S5）

- D43 のまま、切り離した hub も SIGHUP で止まる【読: `internal/cli/hub.go` の `stopOnSignals` は SIGHUP を含む】。relay が起動した hub は `Setsid` で制御端末を持たないので、端末からは来ない。来るのは、ほかのプロセスが送ったときだけ。

## 6.3 watchdog 〔Y5 = (c)〕

- 決め (c): 作らない。`OnStopping` も作らない。
- 理由: 上限のある段は、upstream の停止（D37）、shutdown（2 秒）、`Serve` の戻り（5 秒）。固まりやすいのは前景の hub の stderr で、relay が起動した hub はログをファイルに書くので詰まらない（README §8）。前景には人がいる（SIGKILL。D44 の引き換えのまま）。
- **引き換え（残るもの）:** `Drain` の最後の待ちには期限がない【読: §4.1】。記録の書き込み（fsync）にも期限がない【推】。切り離した hub がそこで固まることも含む。固まった hub は `/_relay/stop` に答えることも（後始末で固まっても HTTP には答えうる）答えないこともあり、`stop` は時間切れを知らせるだけ（§7.3）。
- README §12 の M3 の「検討する」の結論として、D44 に一文を足す（§16）。
