# 6. stdio ⇔ Streamable HTTP の中継

## 6.1 本文を見る範囲（「解釈しない」の境目）

README §15 の「中継は本文を解釈せず素通しする」を、relay では次の形にする。**relay は本文を書き換えず、作り直さない。hub に送るのは、host が書いた行のバイト列そのもの。** そのうえで、次のものだけを読む（decode するが、encode し直して送ることはしない）。

| 読むもの | どこから | 何に使う |
|---|---|---|
| `id` と `method` があるか、その値 | host の各行（batch なら各要素） | 要求、通知、応答の区別（§6.6）。relay が作る error の `id`（§7.4）。`server/discover` を hub に送らない（D14。§10） |
| 応答の `id` と、`result` か `error` があるか、`method` があるか | hub からの各メッセージ | 待っている要求への応答が届いたか（§7.3） |
| `initialize` の応答の `result.protocolVersion` | `initialize` の要求への応答 | 以後の要求の `MCP-Protocol-Version` ヘッダ（§6.4） |
| `Mcp-Session-Id` ヘッダ | `initialize` の要求への HTTP の応答 | 以後の要求のヘッダ（§6.4） |

- これを超えて読むもの（tool の名前、引数、`x-mcp-header` など）はない。2026-07-28 のヘッダを作ることになれば、ここが広がる（§10.3。D14 の変更で、ユーザーの判断）。host の確認の結果（2026-12-06）は場合 2 で、ヘッダは作らないので、広がらない（§10.3）。
- `server/discover` を含む batch と、`id` のない `server/discover` の扱いは、§10.2（オーケストレーターの判断（2026-12-06）。§14.2 の「Q3 の前の決め 2、3」）。
- **member の名前（読み。Q3 の実装で分かった（2026-12-07）。PR #60）:** 表の member（`id`、`method`、`result`、`error`、`protocolVersion`）は、名前が完全に一致するものだけを読む（大文字と小文字を同じとみなさない）。同じ名前が重なったら、最後のものを読む（`encoding/json` と JavaScript と同じ）。`result.protocolVersion` は文字列のときだけ版とみなす。ない、`null`、文字列でないときは、版を更新しない（前に記録した版があれば、それが残る。なければ `MCP-Protocol-Version` は付かない）。応答は、同じ答えの `Mcp-Session-Id` が §6.4 の P7 に当たらなければ渡す（当たれば、版がなくても断る）。
- stdout に書くときは、`json.Compact` を通す（改行を除き、正しい JSON かを確かめる）。値は変わらない（空白だけが変わる）。理由は §6.5。
- 根拠: M0 の調査メモ §4.1 の「relay が HTTP 側でやること」（自前の中継。README §11-3）と同じ範囲。`MCP-Protocol-Version` は MCP の仕様が求める（「the client MUST include the `MCP-Protocol-Version` header on all subsequent requests」【読んだ: 2025-11-25、Transports の Protocol Version Header】）。

## 6.2 stdin の読み方

- 1行（`\n` まで）が1つのメッセージ（「Messages are delimited by newlines, and MUST NOT contain embedded newlines」【読んだ: 2025-11-25、Transports の stdio】）。`\n` は送らない。行末の `\r` は JSON の空白なので、そのまま送る。
- 1行の上限は 64 MiB（`hub.MaxRequestBody`。D51）。超えた行は、末尾の `\n` まで読み捨て（メモリに持たない）、hub に送らずに `{"jsonrpc":"2.0","id":null,"error":{"code":-32600,...}}` を返す（`id` は、読み捨てたので分からない。§7.4）。hub に 64 MiB を超える本文を送らない（D51 の申し送り）。理由: hub は必ず断るので、送る意味がない（64 MiB を読み書きする手間だけが残る）。M1 の申し送りの理由（「`Content-Length` つきでは 413 より先に `broken pipe` を受けることが多い」）は、クライアントが keep-alive を切った場合に限る可能性が高い（調査の実測: keep-alive の Go の Transport では、64 MiB + 1 でも 40/40 で 413 が届いた。§15 の README の案）が、理由が変わってもこの決まりは残る。
- 空の行と、空白だけの行は、無視する（送らない）。
- JSON として読めない行（`json.Valid` が false）は、送らずに `-32700`（Parse error、`id` は null）を返す。host は正しいメッセージしか書かない決まり（stdio の「MUST NOT write anything ... that is not a valid MCP message」【読んだ: 同】）なので、壊れた host の診断のため。オブジェクトでも配列でもない JSON は `-32600`（Invalid Request、`id` は null）。
- EOF の前の、`\n` で終わらない最後の行は、途中で切れたものとみなして捨て、stderr に1行出す。
- 読みは1つの goroutine で、読んだ行を channel で中継の側に渡す。ふだんは、中継の側が §6.6 の順に処理を終えてから次の行を受け取る。hub につながるまでの間（§5.5）は、読みの goroutine が読み続け、`server/discover` はその場で扱い（単独で `id` のあるものには `-32601` を返す。batch と `id` のないものは §10.2 の決まりのとおりで、待っている間も同じ）、ほかの行は順に貯める（EOF と signal に気づくため。貯める量は行の数で 1024、合計 64 MiB まで。超えたら、読むのを止めて待つ）。つながったら、貯めた行を読んだ順に送る。
- **貯める量の上限の読み（Q3 の実装で分かった（2026-12-07）。PR #60）:** stdin から新しく受けた1行は、収まるときだけ待ち行列に入る（`server/discover` も、この判定の後に扱う。待ち行列がいっぱいなら、単独で `id` のある `server/discover` も待つ）。送り直す行（§7.5）は、上限の判定なしで待ち行列の先頭に戻るので、待ち行列は 64 MiB を超えうる（PR #60 の本文の「Known limits」の「Messages sent again」）。1024 行を超えうることは、コードからの読み（同じ理由）。収まるまでは中継の側が持ち、読みの goroutine も次の1行を先に読んで持つので、待ち行列（1024 行、64 MiB）のほかに、持っている行は2つまで。残りより大きい1行は、待ち行列が空のときに入る（1行の上限も 64 MiB）。中継が error で終わるときは、中継が持っている行も、貯めた行と同じに §7.4 の error を受ける（読みの goroutine が先に読んだ行は受けないことがある。§16 の「M3 への申し送り」の「起動の失敗のとき、先に読んだ1行に error が返らない」）。hub を確かめ直している間（§7.5、§8）も、最初の待ちと同じ形（`server/discover` はその場で扱い、ほかは貯める）。
- メモリ: 1行は最大 64 MiB で、送るまでメモリにある。送った後も、その要求の応答が終わるまで本文を持つ（`bytes.Reader`）。同時に送っている要求の数に上限は置かない（host が決める。hub の D51 と同じ受け入れ）。

## 6.3 POST の作り方

- `POST http://mcp-repo-relay/mcp`（Host の名前は固定の文字列。hub は `Host` を upstream に流さない（M1 のメモ §6.2）ので、何でもよい）。接続は unix socket（`http.Transport` の `DialContext` で socket のパスに）。
- ヘッダ: `Content-Type: application/json`、`Accept: application/json, text/event-stream`、`User-Agent: mcp-repo-relay/<version>`、`Mcp-Session-Id`（あれば）、`MCP-Protocol-Version`（あれば。`initialize` には付けない）。これ以外は付けない（hub の許可リスト（D21）の中に収まる）。
- 本文は `bytes.Reader` を `http.NewRequestWithContext` に渡す（`Content-Length` が付く）。このとき `GetBody` は自動で設定される【読んだ: go1.26.11 の `net/http/request.go` の `NewRequestWithContext`。`*bytes.Reader` の場合に `GetBody` を作る】。**自動の `GetBody` は残す**（`nil` にしない）。transport がそれで送り直すのは、使い回した接続で、要求を1バイトも書けなかったとき（`nothingWrittenError`）だけ【読んだ: 同じ版の `transport.go` の `shouldRetryRequest`。新しい接続では送り直さない。書き始めた後は、POST は `isReplayable` でないので送り直さない】。1バイトも書いていないので、hub にも upstream にも何も届いておらず、安全（§7.5 の (1) と同じ理由）。この transport の送り直しは、§7.5 の relay の1回の送り直しとは別に起きうる（どちらも「何も届いていない」ときだけなので、合わせても二重の実行にはならない）。
- `http.Transport`: `Proxy: nil`、`DisableCompression: true`、dial の期限 5 秒、`ResponseHeaderTimeout` は置かない（transport 全体に効き、長い tool の呼び出しと SSE の要求にも当たるため。通知の期限は下の要求ごとの形）、idle の接続は 90 秒。
- **keep-alive を切らない（決まり）。** `DisableKeepAlives` も、要求ごとの `req.Close`（`Connection: close`）も使わない。理由: 切ると、hub が本文を読む前に断る応答（503 `upstream_exited`、503 `shutting_down`、413）が、64 MiB 以下の本文でも、書き込みのエラー（`EPIPE`）に化けうる（調査の実測（`docs/investigation/m1-hub-entry-refusals.md`）: `Content-Length` の本文で、Linux は 300 KiB で 14/20、macOS は 16 KiB で 13/20。keep-alive の Go の Transport では 0。仕組みは、要求に close があると、hub の HTTP server が残りの本文を読まずにすぐ接続を閉じるため【調査の報告が go1.26.11 のソースを読んだもの】）。`EPIPE` に化けると、relay は `upstream_exited` を見られず、§7.5 の (1)（書き切れなかった）として扱うことになる（安全だが、hub の印を失う）。hub の側の直し（B8 = H1。§13.3 の Q2）では、これは直らない。
- **応答を待たずに本文を送り切る**（Go の transport はそうしている。R8）。応答を待ってから残りを送る作りにすると、hub の入口の断り（404、405、415、503）で止まり、`Drain` でも解けない（入口の断りは転送中に数えられない）（調査の実測と、調査の報告の読み: 本文が残っている要求に断りを返すとき、hub の HTTP server は応答を書く前に残りを読み捨てようとするので、送るのを止めたクライアントには、残りが 256 KiB 未満なら応答が届かない）。
- relay と hub の間の idle の接続: hub の `http.Server` は `IdleTimeout` も `ReadTimeout` も置いていないので、idle の接続を自分からは閉じない（閉じるのは hub が止まるときの `Shutdown`）【読んだ: `internal/hub/server.go` と go1.26.11 の `net/http/server.go` の `idleTimeout`】。そのため、idle の接続が閉じる瞬間に要求が重なるのは、hub が止まる瞬間だけ。そのうち1バイトも書けなかった要求は、上の自動の `GetBody` で新しい接続に送り直され（hub がいなければ dial が失敗して §8 に入る）、書いた後に閉じられた要求は、その要求の失敗になる（§7.3。hub が止まる瞬間で、まれ）。hub と upstream の間の idle の接続の話（B4）とは別。
- **通知の POST には、応答ヘッダの期限を置く（30 秒）。** relay は、通知と host からの応答（応答の本文がないもの）の POST の status を待ってから次の行に進む（§6.6）ので、hub が答えないと、後の行（`notifications/cancelled` を含む）が全部止まる。期限は、その要求の context に付け、応答ヘッダが届いたら外す（要求ごと。transport の `ResponseHeaderTimeout` は使わない）。期限が切れたら、その要求を取り消し、stderr に1行（method の名前と「hub が通知に答えなかった」）を出して、次の行に進む（返す相手の `id` はない）。要求（`id` があるもの）には期限を置かない（長い tool の呼び出しと SSE）。

## 6.4 `Mcp-Session-Id` とプロトコルの版

- **記録の順番（決まり）:** session id と版は、`initialize` の応答を stdout に書く**前に**記録する。逆の順だと、host が応答を読んですぐ送った次の行が、ヘッダなしで hub に出うる。
- `initialize`（method が `initialize` の要求）への HTTP の応答に `Mcp-Session-Id` があれば覚え、以後のすべての POST に付ける（「clients ... MUST include it in the `MCP-Session-Id` header on all of their subsequent HTTP requests」【読んだ: 2025-11-25、Transports の Session Management】）。github-mcp-server（v2.3.0）は発行しない（README §4.4）ので、付かない。
- `initialize` の応答の `result.protocolVersion` を覚え、以後の要求に `MCP-Protocol-Version` を付ける。応答に版がなければ付けない（upstream は 2025-03-26 とみなす決まり【読んだ: 同、Protocol Version Header】）。ここの「版がない」は、版を一度も記録していないとき。版のない（欠けた、`null`、文字列でない）答えは、版を更新しないので、前に記録した版があれば、それを付け続ける（読み。Q3 の実装で分かった（2026-12-07）。PR #60。§6.1）。
- **header に使えない値（オーケストレーターの判断（2026-12-07）。§14.2 の P7）:** `initialize` の 2xx の答えの `Mcp-Session-Id`（空の値を含む）か、文字列の `result.protocolVersion`（空を含む）が、header に使えない値（目に見える ASCII でない）なら、その答えは stdout に書かず、`initialize` の要求に §7.4 の `response_incomplete` を返す。session id の長さに上限は置かない（Q3 の実装で分かった（2026-12-07）。PR #60）。答えが batch の要素のときは、`initialize` の `id` に答える要素から版を読む（同）。
- `Mcp-Session-Id` を付けて送った POST に、印のない 404 が返ったら、session は upstream で終わっている（判定は、その POST に session id を付けたかで決まる。付けずに送った POST の 404 は、後から session ができても、これに当たらない。印つきの `not_found` は §7.1 の `hub_error`。読み。Q3 の実装で分かった（2026-12-07）。PR #60）（「MUST respond to requests containing that session ID with HTTP 404」【読んだ: 同】）。仕様では client が新しい `initialize` を送るべきだが、relay は host の代わりに `initialize` を作れない（本文を作ることになる）。そこで relay は、その要求に error を返し（「MCP の session が失われた。host で server を起動し直す」）、ほかの待っている要求にも error を返して、KindLost（終了コード 3）で終わる。host は server が終わったことに気づく（「The server MAY initiate shutdown by closing its output stream to the client and exiting」【読んだ: 2025-11-25、Lifecycle の Shutdown】）。

## 6.5 応答を stdout に書く

| hub の応答 | relay がすること |
|---|---|
| 202、本文なし。長さが 0 の 2xx（`Content-Length: 0`、204 など）も、`Content-Type` と status によらず、ここ（判定の順は下の「表の読み」） | 何も書かない（通知と、host からの応答。要求なら `response_incomplete`） |
| 2xx、`Content-Type: application/json` | 本文を 64 MiB まで読み、`json.Compact` を通して1行で書く。読めない、上限を超える、正しい JSON でない → その要求の失敗（§7.3） |
| 2xx、`Content-Type: text/event-stream` | SSE を event ごとに読む（下）。各 event の `data` を1つのメッセージとして書く |
| 2xx、そのほかの `Content-Type` | その要求の失敗（§7.2 と同じ形）。ただし、長さの分からない 202 で本文が空なら、上の「本文なし」（下の「表の読み」の (3)） |
| 2xx 以外 | §7 |

表の読み（Q3 の実装で分かった（2026-12-07）。PR #60）:
- **印のない 2xx の判定の順（本文のない 2xx を含む）:** (1) 長さが 0（Go の `resp.ContentLength == 0`。`Content-Length: 0` のほか、204 のような本文のない status も）なら、`Content-Type` と status によらず、本文を読まない。メッセージはない（要求なら、その結果は `response_incomplete`）。(2) 残りは `Content-Type` で分ける。`application/json` と `text/event-stream` は、status によらず（202 も）読む。(3) そのほかの `Content-Type` は、`Content-Length` の分からない 202 のときだけ、本文が空かを見るために最大 1 バイトを読み、空なら (1) と同じ（メッセージはない）。それ以外（202 でない、長さが分かっていて 0 より大きい、本文がある）は `http_error`（§7.4。通知と host からの応答なら、stderr に1行）。
- **hub のメッセージ:** `method` のあるオブジェクト、`id` と `result` か `error` のあるオブジェクト、またはそれらだけの空でない配列。それ以外の JSON（`null`、数、それらの member のないオブジェクト、空の配列）は正しくない本文（§7.3）で、何も書かず、読むのをやめ、待っている要求は `response_incomplete` を受ける。メッセージの形の判定では、`params` と `result` の中身は見ない（`initialize` の応答の版は §6.1 と §6.4）。
- **stdout に書けなくなったとき:** 送っている途中のものを取り消し、中継は nil で終わる。`DELETE` は送らない（下の「stdout への書き込み」に挙げたのは2つの手順だけで、`DELETE` は §6.7 と §9.1）。

SSE の読み方（[SSE の仕様](https://html.spec.whatwg.org/multipage/server-sent-events.html) の event の組み立てに従う）:
- 行は `\n`、`\r\n`、`\r` で区切る。`:` で始まる行は無視（go-sdk の `: ok` など）。空の行で1つの event が終わる。`data:` の行が複数あれば `\n` でつなぐ（仕様どおり）。
- `event` が `message` か空の event だけを扱う。ほかの event の名前は無視する。
- `data` が空の event（仕様の「prime」の event。「an SSE event consisting of an event ID and an empty `data` field」【読んだ: 2025-11-25、Transports の Sending Messages の 6】）は書かない。
- `data` を `json.Compact` に通す。`data:` の行が複数に分かれた JSON は、つないだ `\n` が JSON の空白なので、Compact で1行になる（stdio の「埋め込みの改行を含まない」を守る）。正しい JSON でなければ、その要求の失敗（§7.3）とし、その応答の残りは読まない。
- 1つの event の上限は 64 MiB。超えれば、その要求の失敗。上限は、1行にも、event の全部の行（`:` の行を含む）にも当たる。event の全部の行は、改行を1バイトと数えて足す（`\r\n` も1バイト。実際のバイト数ではない）。先頭の BOM は1つだけ読み飛ばす。最後の event が終わらずに本文が終わったら、その event は捨てる（仕様どおり）（読み。Q3 の実装で分かった（2026-12-07）。PR #60）。
- `id:` は覚える（§6.7 の再開の判断にだけ使う）。`retry:` は無視する。

stdout への書き込み:
- 1つの writer（mutex つき）が、メッセージ1つと `\n` を1回の `Write` で書き、エラーを見る（P2）。`fmt.Fprint*` は使わない（`.golangci.yml` の errcheck の免除はそのまま残す。免除は stderr の診断のため）。
- 書けなくなったら（host が stdout を閉じた）、中継をやめ、待っている要求を取り消して、終了コード 0 で終わる。SIGPIPE は D46 と同じ形で受けるので、書き込みは EPIPE を返すだけで、relay は死なない。

## 6.6 順番と並行

- host の行は、読んだ順に送る。**次の行に進むのは:** 要求（`id` と `method` がある。batch で要求を含むものも）は、hub に本文を書き切った時点（`httptrace` の `WroteRequest` で `Err` がないもの。§7.5 の判定）か、送れなかった時点（`Do` がエラーで戻った時点）。通知と host からの応答（応答の本文がないもの）は、hub の HTTP の status が返った時点（ふつうは 202）か、送れなかった時点か、応答ヘッダの期限（30 秒。§6.3）が切れた時点。
- 応答の本文（SSE）は、要求ごとの goroutine が読む。長い `tools/call` の間も、次の行（別の要求、`notifications/cancelled`）を送れる。
- 理由: (1) 通知の 202 を待つので、`notifications/initialized` の後の `tools/list` が、upstream で `initialized` より先に処理されることはない（session を持つ upstream は、初期化の前の要求を断りうる）。(2) 要求の応答（の status）までは待たない。go-sdk（v1.8.0）の server は、POST の SSE の応答で、ヘッダを書き出す処理（`WriteHeader`、`Flush`）を自分では呼ばず、ヘッダは最初の本文の書き込み（最初の event）とともに出る【読んだ（要約ごし、未再確認）: 公開のソース（go-sdk v1.8.0 の `mcp/streamable.go` の `servePOST`）を、Web の取得の道具の要約で読んだ。`writeEvent` の中（flush するか）は見ていない。例外: event store があり、版が 2025-11-25 以上 2026-07-28 未満なら、最初に「prime」の event を書くので、ヘッダはすぐ出る】ので、status を待つと、通知を出さない長い tool の呼び出しの間、次の行が送れない（取り消しも届かない）。**この前提が崩れても（ヘッダがすぐ出る server でも）、設計は変わらない**: relay は `WroteRequest` で次に進むので、status がいつ来るかに依らない。崩れて変わるのは、この理由の文だけ（status を待つ作りでも困らない server がある、というだけ）。go-sdk と TypeScript の SDK の client は、status を待ってから次に進む【推測。go-sdk の client の `Write` は `Do` の戻りを待つ、と読んだ記憶だけで、このメモの作業では確かめていない】。relay はそれより先に進む。
- **待つ間の読み（Q3 の実装で分かった（2026-12-07）。PR #60）:** 要求が次の行に進ませるのは、`Err` のない `WroteRequest` の時点。応答のほうが先に来て、`Err` のない `WroteRequest` がまだなければ、応答の処理と、本文を書く試みの両方が終わった時点（書く試みは `GotConn` から `WroteRequest` まで追う。試みの終わりで、送信の成功ではない。その後に `Err` のない `WroteRequest` が来れば、その時点）。通知の status を待つ間（応答ヘッダの期限は §6.3 の 30 秒）は、stdin の次の行を扱わない（後ろの `server/discover` も待つ）。ただし、stdin の終わり（§6.7 の 1 秒の待ちに入る）、signal（`ctx`）、stdout の失敗（§6.5）、ほかの exchange の致命的な出来事（session の 404 は中継を終える。§6.4）、`connect` の結果（§7.5）は、待つ間もすぐ受ける。本文の書き込みが終わらない間も同じだが、そのうえ2行が待っているときは、stdin の終わりに気づかない（PR #60 の本文の「Known limits」）。
- 引き換え: 要求どうしの、upstream での処理の順番は保たない（別々の HTTP の要求で、hub がそれぞれ本文を読み終えてから転送する）。MCP の Streamable HTTP では、要求ごとに別の POST が前提（「Every JSON-RPC message sent from the client MUST be a new HTTP POST request」【読んだ: 同】）。

## 6.7 GET、DELETE、stdin の終わり

- **GET の SSE は張らない**（v1）。仕様では client が「MAY」で張る【読んだ: 同、Listening for Messages from the Server】。github-mcp-server は 405（README §11-1）。張らないので、POST の応答の外で server が送る通知と要求は、host に届かない。必要な upstream が出てきたら足す（§16）。
- **途中で切れた SSE の再開はしない**（v1）。仕様は、server が event の id を送った後に接続を閉じ、client が GET と `Last-Event-ID` で再開する形を認めている（「the server MAY close the *connection* (without terminating the *SSE stream*) ... The client SHOULD then "poll" the SSE stream」【読んだ: 同、Sending Messages の 6】）。relay は、応答が届く前に SSE が終わったら、id の event を受けていたかによらず、その要求の失敗にする（§7.3）。id を受けていた場合は、stderr の診断に「再開の形は未対応」と出す（fail-loud。黙って待たない）。github-mcp-server は stateless で event の id を付けない【推測。event store を設定していないため】。
- **stdin の EOF:** 読むのをやめる。待っている要求は 1 秒だけ待ち（手で動かすときに、最後の応答を見られるように）、残りは取り消す（接続を閉じる。hub は upstream への要求を取り消す）。session があれば `DELETE /mcp`（`Mcp-Session-Id` つき、期限 1 秒、結果は見ない。「Clients that no longer need a particular session ... SHOULD send an HTTP DELETE」【読んだ: 同】）。終了コード 0。stdin の読みのエラー（EOF 以外）も同じ扱い（stderr に1行）。
- **stdin の終わりと `DELETE` の読み（Q3 の実装で分かった（2026-12-07）。PR #60）:** 読みの goroutine は、最後の行を渡した後に終わりを知らせ、中継はそれをすぐ受けて（行の「次に進む」を待つ間も。§6.6）、そこで 1 秒の待ちを始める（1 秒は、中継が終わりの知らせを受けた時点から数える。最後の応答が終わった時点からではない）。終わりの前に読んだ行は、その待ちの間に hub に送る。hub がまだいなければ、何も送らない（§5.5）。待ちは、送っているものが全部終わるか、1 秒が過ぎるまで。期限と待ち行列の処理が重なると、期限の後にもう1つ POST を始め、すぐに取り消すことがある（中継は、待ち行列から送ってから期限を見るため）。`DELETE` を試みるのは、stdin の終わりと signal（`ctx`）の後始末だけ。stdout が壊れて終わるとき（§6.5）と、error で終わるとき（§7.4 の error を返して終わる場合）は送らない。送る先は、最後に使った hub（確かめ直している間も）。`initialize` の 2xx の status が来た時点で、header に使える session id を、来た接続の hub とともに控える（控えるのは最後の1件だけ）。後始末のときに中継が session を持っていなければ（答えが §6.4 の P7 で断られた場合を含む）、最後に控えた id を、それを出した hub に `DELETE` で送る。`MCP-Protocol-Version` は、前に記録した版があればそれを付け、なければ付けない（控えた答えの版は記録していない）。控えが最後の1件だけなので、`initialize` が続けて断られると、`DELETE` で終えるのは最後の session だけ（PR #60 の本文の「Known limits」の「Two sessions refused in a row」）。どちらの `DELETE` も、結果は見ない。
- 取り消した要求に error は返さない（host は stdin を閉じた後、応答を読まない。stdio の終わり方は「closing the input stream ... waiting for the server to exit」【読んだ: Lifecycle の Shutdown】）。
