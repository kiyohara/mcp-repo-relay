# 6. hub の HTTP

## 6.1 endpoint

unix socket で受ける。**`http.ServeMux` は使わず**、`r.URL.Path` の完全一致で分ける（ServeMux は `//mcp` などを直して redirect する）。query は捨てる。

| リクエスト | 動作 |
|---|---|
| `GET /_relay/health` | `Health` の JSON。200 と `"status":"ok"`。停止の途中（`Drain` か `Shutdown` の後）は 503 と `"stopping"`、upstream が終わった後は 503 と `"upstream_exited"`（両方なら `"stopping"`）。listen しているなら、secret は解決済みで upstream は ready。**health の 503 には `X-Relay-Error` を付けない**（本文はエラーの JSON ではなく `Health`。relay は、health を hub に聞くと分かって送る。PR #9） |
| `POST`、`GET`、`DELETE` の `/mcp` | upstream の `UpstreamPath` へ転送する。転送先のパスはリクエストから作らない |
| `/mcp` へのほかのメソッド、`/_relay/health` への `GET` 以外 | 405（hub が返す。`Allow` を付ける） |
| ほかのパス（`/mcp/`、`//mcp`、`/x/all`、`/readonly`、`/mcp/x/actions`、`/mcp/../x/all`） | 404（hub が返す）【実測】 |
| `/mcp?toolsets=all`、`/%6dcp` | `/mcp` として転送する。query は upstream に届かない【実測】 |

**パスの制限は必須（J5）。** 本物の image は、`X-MCP-Tools: issue_read` を付けていても、`/x/actions` で 5 tool（`actions_run_trigger` を含む）、`/x/repos` で 20 tool（`push_files`、`delete_file` を含む）、`/x/all` で 94 tool（`merge_pull_request` を含む）を返す【レビューの実測。`--network none`、`github_pat_` のダミー、`tools/list` だけ】。任意のパスを通すと、allowlist が無効になる。

## 6.2 ヘッダの規則（クライアント → upstream）と、実装の形

実装は `httputil.ReverseProxy`。**`Rewrite` を使い、`Director` を使わない。** `Director` で注入したヘッダは、その後の hop-by-hop の削除で消される。クライアントが `Connection: X-MCP-Tools` を付けると、`Authorization` は届いたまま `X-MCP-Tools` だけが消え、200 が返る（本物なら、絞り込みなしの既定の tool になる）【レビューの実測】。`Rewrite` は hop-by-hop の削除の後に呼ばれるので、注入したヘッダは残る【実測】。

`Rewrite` の中で、この順に行う。

1. `pr.SetURL(Upstream)`。`pr.Out.URL` の `Path` を `UpstreamPath` に、`RawPath` と `RawQuery` を空にする。`Host` は `127.0.0.1:<port>` になる【実測】。`pr.Out.Trailer` を nil にする（trailer の値は proxy ごしでは届かないが、名前の宣言は届く【レビューの実測】。allowlist の趣旨に揃える）。
2. `pr.Out.Header` から、次のもの**以外をすべて消す**: `Content-Type`、`Accept`、`Last-Event-ID`、`Mcp-` で始まるもの（大文字小文字を無視。`Mcp-Session-Id`、`MCP-Protocol-Version`、2026-07-28 の `Mcp-Method` など）。これで、`Authorization`、`X-MCP-*`、`Cookie`、`Accept-Encoding`、`User-Agent` に加えて、`ReverseProxy` が付け直す `Connection: Upgrade`、`Upgrade`、`Te` も届かない【実測】。
3. `Accept` がなければ `application/json, text/event-stream` を付ける（ないと upstream は 400）。あればそのまま。`User-Agent` を `mcp-repo-relay/<version>` にする。
4. 最後に `Inject(pr.Out.Header)` を呼ぶ。注入は `Set`（上書き、値は1つ）。2 と名前が重ならないことは、config の予約名で保証する。

そのほか:

- クライアントのリクエストに `Content-Encoding` があれば、転送せずに 415 で断る（2 で黙って落とすと、圧縮された本文が、そのままの本文として upstream に届く）。
- 応答は、ステータス、ヘッダ、本文をそのまま返す。ただし `X-Relay-Error` は upstream の応答から消す（`ModifyResponse`。1xx は `ModifyResponse` を通らないので、handler の側で消す）。**trailer の `X-Relay-Error` は消えない**（trailer の値は本文の後に入るので、確実には消せない。PR #9）。M2 の relay は、hub の印をヘッダからだけ読む（§6.3）。
- upstream の 101（Switching Protocols）は `ModifyResponse` で断る（hub は `Upgrade` を転送しないので、切り替える先がない。断ると、proxy が upstream の接続を閉じる。放っておくと、proxy は 101 を断るが接続を開いたまま残す。PR #9）。
- 届くヘッダ（POST の実測。PR #9）: `Accept`、`Authorization`（注入）、`Content-Length`、`Content-Type`、`User-Agent` と、注入したもの、クライアントの `Mcp-*` と `Last-Event-ID`。
- `FlushInterval: -1`。専用の `http.Transport`（`Proxy: nil`、`DisableCompression: true`、応答ヘッダの timeout なし、dial は 10s、idle の接続は 90s で最大 32。**keep-alive は使う**）。SSE は、最初の event が、2つ目を upstream が書く前にクライアントに届く【実測】。クライアントが切れると、upstream へのリクエストも取り消される【実測】。
- `http.Server` は `ReadHeaderTimeout`（10s）だけを設定する。本文の上限は、`http.Server` ではなく、下の「本文は最後まで受け取ってから渡す」の 64 MiB（D51）。
- **`http.Server` と `ReverseProxy` の `ErrorLog` は、文言を捨てて、固定の1行を `ServerOptions.Logger` に warn で出す writer にする**（メッセージは `net/http reported an error; details withheld`、属性は `source`（`proxy` か `server`）と、捨てた文言の長さ `bytes`）。既定の標準 `log`（stderr）には出さない。`ReverseProxy` の `ErrorLog` には、upstream の壊れた応答を引用した文言（`httputil: ReverseProxy read error during body copy: malformed MIME header: ...`）が来るため（D34。PR #9 のレビューが、注入した `Authorization` が出ることを再現した）。前の版の「`slog.NewLogLogger` で向ける」は採らない。
- リクエストごとのログ（debug）: メソッド、hub 側のパス、ステータス、時間、`X-Relay-Error` の code（応答が途中で切れたら `aborted`）。**ヘッダの値、query、本文は出さない**（README §7）。パスはクライアントが決めるもので、404 になったパスも出る（upstream のバイト列ではないので D34 に当たらない）。`status` は「書こうとした値」で、送れたとは限らない。
  - **注（2026-12-10。M4 の P5）:** メソッドとパスは、送り手のバイト列を写さない固定の語になった（`docs/design/m4-github-e2e.md` §0.7 の K3）。メソッドは `net/http` の9つのメソッドの名前か `other`（M3 で `/_relay/stop` にだけ入っていた決まりを、全部のパスに広げた）。パスは、hub が受けるパスの名前（`/mcp`、`/_relay/health`、`/_relay/stop` を受ける hub の `/_relay/stop`）か `unknown`。hub は、この語で振り分けるので、受けるパスとログの語は同じ所から決まる。hub の振り分けで 404 になったパスは `unknown` と出る（`/mcp` を転送して upstream が返した 404 は `/mcp` と出る）。

**本文は解釈しない。** JSON-RPC の解釈（D14 の `server/discover` を含む）は hub に入れない。`Mcp-` で始まるヘッダを通すので、M2 で「relay が 2026-07-28 のヘッダを作る」と決まっても、hub は変えずに済む。

**本文は最後まで受け取ってから渡す（D51。ユーザーの決定、2026-12-01。PR #27 の経緯）。** 前の版の「本文は読まない（流しながら渡す）」と「本文の上限は hub では設けない」は、この形に変えた。

- `forward` は、入口の確認（§6.3 の順番）を通った後、flight に登録してから、本文を `io.ReadAll` で最後まで読む。それから、本文を `bytes.Reader`（空なら `http.NoBody`）にし、`ContentLength` をその長さにし、`TransferEncoding` を空にして、reverse proxy に渡す。upstream には `Content-Length` つきで届く（chunked で受けたものも）。本文がそろうまで、upstream には何も送らない（dial もしない）。GET、DELETE と、本文のない POST（`Content-Length: 0`。サーバーの `Body` が `http.NoBody`）は、何も読まずにそのまま渡す。
- 中身は解釈しない（JSON として読まない）。README §15 の「バイト列またはメッセージ単位で素通しする」の、メッセージ単位。MCP の POST の本文が1つの完結したメッセージ（か batch）であることは、MCP の Go SDK（`github.com/modelcontextprotocol/go-sdk` v1.8.0、`mcp/streamable.go`）のソースで確かめた: server の `servePOST` は `io.ReadAll` で全部を読んでから解釈し、client は1つのメッセージを marshal して `bytes.NewReader` で送る（PR #27 の比較）。**MCP の仕様の原文は確かめていない**（流しながら送る本文を仕様が禁じているかは分からない）。github-mcp-server（v2.3.0）がこの SDK で本文を読むかも、確かめていない。
- **`GetBody` は設定しない。** transport は、`GetBody` があると、keep-alive の接続にリクエストを書く前に失敗したとき（1バイトも書けなかったとき）に、POST を新しい接続で送り直す（go1.26.11 の `transport.go` の `shouldRetryRequest`。書いた後の失敗では、`GetBody` があっても POST は送り直さない）。hub は、本文のあるリクエストを upstream に2回送らない、という前の形を保つ（`TestOutgoingBody` が見る）。本文のないリクエスト（長さ 0）は、1バイトも書けなかったときに、`GetBody` なしでも送り直されうる（前から。何も届いていないので害はない）。D51 で、空の chunked の POST も長さ 0 になったので、これに入るようになった。GET は前から、ほかの場合（`errServerClosedIdle` など）にも送り直されうる（PR #30 のレビュー）。
- **上限は 64 MiB**（hub の定数 `maxRequestBody`）。壊れたクライアントが hub のメモリを使い切るのを防ぐ安全弁で、upstream の上限には合わせない（github-mcp-server は 5 MiB。5 MiB を超えて 64 MiB 以下の本文は、これまでどおり upstream に渡り、upstream の 413 がそのまま返る。`TestBodySize`）。超えたら hub が 413 `request_too_large` で断る（§6.3）。
  - `Content-Length` が上限を超えているリクエストは、入口の確認（`Content-Encoding` の次）で、読む前に断る。`Activity()` に数えない（415 と同じ）。
  - chunked の本文は、`http.MaxBytesReader` で読み、上限を超えた時点で断る。`Activity()` には数える（入口の確認は通っているので。§6.3 の `Activity()`）。`MaxBytesReader` には、handler の writer（`statusRecorder`）をそのまま渡す。`MaxBytesReader` は、上限に当たったことを、HTTP server が作った writer の非公開のメソッド（`requestTooLarge`）でも伝えようとするが（go1.26.11 の `request.go`。`Unwrap` はたどらない）、hub はそれに頼らない。読み捨てを止めるのは、下の `Connection: close`（PR #30 のレビューが、どちらか一方で足りること、ラッパーを外す作りは Go の内部の型アサートに頼り、効かなくなっても気づくテストがないことを確かめた。そのため、ラッパーを外す作りはやめた）。
  - どちらの 413 にも `Connection: close` を付ける。付けないと、HTTP server は、handler が戻った後に応答を書き出す時点で、残りの本文を読み捨てて（chunked なら最大 256 KiB、`Content-Length` の残りが 256 KiB 未満ならその全部）接続を残そうとする（go1.26.11 の `server.go` の `(*chunkWriter).writeHeader`。2 KiB 未満の応答は handler の中では書き出されない）。本文を送るのをやめたクライアントでは、その読みで接続の goroutine が止まり、**413 が届かない**（`TestBodyLimit` の chunked の場面が見る。`Connection: close` を外すと、そこで落ちる）。本番の上限（64 MiB）での `Content-Length` の 413 は、残りが 256 KiB を超えるので、`net/http` が自分で `Connection: close` にする。付けると、応答の後に、server は、chunked の本文なら最大 256 KiB を読み、`Content-Length` の残りが 256 KiB を超えていれば読まずに、接続を閉じる（`(*body).Close`）。そのため、上限を超えた後も送り続けるクライアントは、413 の代わりに接続の reset を見ることがある（§6.3 の M2 への申し送り）。
- 本文の読みが失敗したとき（壊れた chunked、クライアントが途中で切った、`Drain` の締め切り）は、upstream を呼ばずに hub が答える（§6.3 の表と、`reason` の表）。
- 上限のテストは、上限を非公開の口（`Server` のフィールド `maxBody`。`startHubWith` の `prepare` で差し替える）で 1024 バイトに下げて行う（64 MiB の本文を作らない）。公開の宣言（§2.2）は変えていない。
- 本文は、そのリクエストの handler が戻るまで（SSE の応答なら、ストリームが閉じるまで）メモリに残る（§11.2）。

**Go の HTTP の部品の、本文に関わる挙動**（D51 の理由。go1.26.11 のソースと、PR #27 のレビューと比較の実測）:

- hub の `http.Server` は full duplex でない。handler が応答のヘッダを書く時点で、受けた本文が EOF まで読まれていないと、未読が 256 KiB 未満なら読み捨てて本文を閉じ、256 KiB 以上なら `Connection: close` にする（`(*chunkWriter).writeHeader`）。本文を流しながら渡していたときは、upstream が本文を読み終える前に応答を始めると、hub の `Transport` の `writeLoop` が閉じた本文を読んで失敗し（`http.ErrBodyReadAfterClose`）、upstream の接続が閉じられて、**200 の応答が途中で切れた**（PR #27 の比較の S1: 10 KiB と 100 KiB で、およそ半分の回）。
- 本文を全部受け取ってから渡すと、受け取りと転送が1つの読み手を共有しないので、この経路がなくなる。あわせて、クライアントと upstream がどちらも書き終えてから読む組で固まること（S3）と、本文の途中で止まった、または切れたクライアントのリクエストが途中まで upstream に届くこと（S4、S5）もなくなる。
- 採らなかった直し（full duplex。PR #27、保留）は、§10.1 の D51 の行。

## 6.3 hub が返すエラーと、止まり方

hub が自分で返す応答には、`X-Relay-Error: <code>` と、JSON の本文（`{"error":{"code":"...","message":"..."}}`）を付ける。M2 の relay は、このヘッダで upstream の応答と区別する。ヘッダ名は、通す対象の `Mcp-` の外に置く。upstream 自身の 4xx と 5xx は、印を付けずにそのまま返す。

| 状況 | ステータス | code |
|---|---|---|
| パスが違う / メソッドが違う | 404 / 405 | `not_found` / `method_not_allowed` |
| `Content-Encoding` がある | 415 | `unsupported_content_encoding` |
| 本文が 64 MiB を超える（`Content-Length` で分かれば入口で、読む前に。chunked なら読んでいる途中で。どちらも `Connection: close`。D51。§6.2） | 413 | `request_too_large` |
| 本文を読めない（壊れた chunked。クライアントが本文の途中で接続を閉じた場合も。D51） | 400 | `bad_request` |
| upstream に接続できない、応答ヘッダの前に切れた、応答が壊れている | 502【実測: `ErrorHandler` が呼ばれる】 | `upstream_unreachable` |
| `Drain` の後（`Drain` が取り消した、応答ヘッダを待っているリクエストと、本文を読んでいる途中のリクエストも） | 503 | `shutting_down` |
| `UpstreamDone` が閉じた後（入口の確認。`DialContext` が dial を断った場合も、502 ではなくこれ。PR #9） | 503 | `upstream_exited` |

- `/mcp` の判定の順番: パス、メソッド、停止中、upstream の終了、`Content-Encoding`、`Content-Length` が上限を超えるか（D51 で足した。最後）。ここまでが入口の確認で、通ったら flight に登録して本文を読む（§6.2）。**停止中と upstream の終了が重なったら、停止中を優先する**（`/mcp` は `shutting_down`、health は `"stopping"`。`Run` の「取り消しを優先する」と合う。PR #9）。
- **本文の読みの失敗（D51）:** upstream は呼ばない（dial もしない）。分類は、`ctx` と型だけで、上から順に見る: `Drain` の締め切り（`context.Cause` が `errDraining`）→ 503 `shutting_down`、`reason` は `shutting_down`。クライアントが切れた（`ctx` が取り消された）→ 400 `bad_request`、`reason` は `client_gone`（誰も読まない応答）。上限（`*http.MaxBytesError`）→ 413 `request_too_large`（ログの行は出さない。入口の 415 と同じく、hub の決まりで断ったもので、失敗ではない。リクエストのログの `relay_error` には出る）。それ以外 → 400 `bad_request`、`reason` は `bad_request`（実際には、壊れた chunked）。D51 の前は、壊れた chunked は upstream に渡り、502 `upstream_unreachable`（`reason` は `bad_response`）になっていた（upstream のせいに見えた）。
- **足した code と `reason` を最小にした理由（D51）:** code は2つ（413 と 400。どちらもクライアントのリクエストの問題で、既存の code（`upstream_unreachable` など）では upstream のせいに見える）。`reason` は1つ（`bad_request`）で、`Drain` と取り消しは既存の `shutting_down` と `client_gone` をそのまま使う。クライアントが切れたときの code を `bad_request` にしたのは、本文が完結しなかったのは事実で、誰も読まない応答に新しい code を足す理由がないため。
- **M2 への申し送り（PR #9）:** relay は、hub の印を**ヘッダの `X-Relay-Error` からだけ**読む（trailer は見ない。§6.2）。印のない 400、431、501 は、upstream のものとは限らない: `net/http` 自身が返す応答（壊れたヘッダ行や Host が2つで 400、巨大なヘッダで 431、`Transfer-Encoding: gzip, chunked` で 501）には印がない。`OPTIONS *` には `net/http` が 200 を返す（hub の handler にも upstream にも届かない）。health の 503 にも印がない（§6.1）。
- **M2 への申し送り（F と G のレビュー）:** upstream が idle の接続を閉じる瞬間に POST が重なると、client は 502（`upstream_unreachable`）を受ける（`net/http` は POST を再送しない）。relay に再試行を持たせるか、hub の `idleConnTimeout`（90s）を upstream の idle timeout より短くするかを、M2 の設計で決める。
  - 補足（D51 の PR）: このうち、hub の transport が1バイトも書けずに失敗した場合（upstream の reset を先に受けていた、など）は、upstream に何も届いていないので、送り直しても安全。`GetBody` を設定すれば transport が送り直すが、D51 は設定しない形を選んだ（hub は本文のあるリクエストを2回送らない、という前の形を保つ。§6.2）。M2 で 502 の扱いを決めるときに、この区別を使うかを検討できる。書いた後に接続が閉じた場合（upstream が読んだかもしれない）は、どちらにしても送り直さない。
- **M2 への申し送り（D51。PR #27 のレビューと比較）:**
  - hub が本文の扱いで返す code は、413 `request_too_large` と 400 `bad_request`。どちらも upstream は呼ばれていない。**知らない `X-Relay-Error` の code は、hub の失敗として扱う**（hub が code を足しても、upstream の応答と取り違えない）。
  - **200 の応答でも、途中で終わりうる**（upstream が途中で切った、`Drain` が取り消した。ヘッダの後なので印は付かない）。終わりまで届かなかった応答は、そのリクエストの失敗として扱う。`tools/call` は、tool が実行済みでありうるので、無条件に再試行しない。
  - hub は本文を最後まで受け取ってから upstream を呼ぶので、relay は、応答を待たずに本文を送り切る形にする（Go の `http.Transport` はそうなっている。本文を書いている途中でも応答を読める）。応答を待ってから本文の残りを送る作りにはしない（`Drain` まで止まる）。
  - 接続は予告なしに閉じられうる（413 の後の `Connection: close` は予告つき。`Drain` の締め切りや、hub の停止では予告がない）。
  - **64 MiB を超える本文の 413 は、クライアントに届かないことが多い**（PR #30 のレビューの実測。unix socket で、Linux と macOS で同じ傾向）。`Content-Length` つきの本文を Go の `http.Transport` で送ると、hub は入口で、本文を1バイトも読まずに 413 を返し、約 0.5 秒後に接続を閉じる（`closeWriteAndWait`）。Transport はその間も本文を書き続け、書き込みの `broken pipe` を 413 より先に受けて、それを返すことが多い（新しい接続ごとに 64 MiB + 1 バイトで 10 回中 8 回。上限を 1024 に下げた 8 MiB で 20 回中 12 回。keep-alive の接続では 10/10 で 413 が届いた。Transport の中で何が先に返るかは、結果からの推測）。chunked の本文では 413 が届いた（10/10、20/20）。生の socket のクライアントは、書き込みが失敗した後に 413 を読めた（20/20）。そのため、**relay は、本文（メモリにある完結したメッセージ）が 64 MiB を超えるかを、送る前に自分で確かめて断る。** あわせて、hub への本文の書き込みのエラーは、「hub が受け付けなかった（upstream には何も届いていない）」失敗として扱える（hub は本文がそろうまで upstream を呼ばないため）。
    - **注（2026-12-10。M4 の P5）:** この項の「新しい接続ごと」の実測（PR #30 のレビュー）は、条件（keep-alive を切った形だったか）が確かめられていない（`docs/design/m2-relay.md` §15.2 の 413 の行、§17）。keep-alive のままの Go の `http.Transport` で測った調査（`docs/investigation/m1-hub-entry-refusals.md`）では、64 MiB + 1 バイトの 413 が 40 回中 40 回届き、keep-alive を切ると 20 回中 10〜11 回が書き込みのエラー（`EPIPE`）になった。M2 の relay は、hub への接続で keep-alive を切らず、応答を待たずに本文を送り切る（README §10 の D70。`docs/design/m2-relay.md` §6.3）。64 MiB を超える本文を送る前に relay が断る決まりは残り、理由は「hub は必ず断る（413）ので、送る意味がない」に替わった（README §4.2 の 413 の箇条、§12 の M2。relay の分は PR #60、README の文は PR #67）。前の実測の文は、条件が確かめられていないものとして残す。

応答の途中で upstream が切れたら、ストリームを閉じる（ヘッダは送信済み）。

**転送の失敗のログ（D34）:** `ErrorHandler`（`proxyError`）は、`err.Error()` を出さない。メッセージ `forwarding to the upstream failed` に、`code`、固定の分類 `reason`、エラーの Go の型の名前 `error_type`（`%T`。コンパイル時に決まり、相手の文字列は入らない）だけを付けて、warn で出す（クライアントが切れたときと `Drain` が取り消したときは debug）。`reason` は `errors.Is`、`errors.As`、`OpError.Op`、`ctx` だけで決め、文言は見ない。PR #9 のレビューが、upstream の壊れた応答（status 行、`:` のないヘッダ行、`Content-Length`、`Transfer-Encoding`、101 の `Upgrade`、壊れた trailer など）が、Go のエラーの文言ごしに、注入した `Authorization` を Logger に出すことを再現し、D がこの形に直した（`TestBrokenResponses`）。

| `reason` | 意味 |
|---|---|
| `upstream_exited` | `UpstreamDone` が閉じていて、dial しなかった |
| `shutting_down` | `Drain` が取り消した |
| `client_gone` | クライアントが接続を閉じた |
| `connection_refused` | upstream の port で誰も listen していない |
| `timeout` | 接続に時間がかかりすぎた |
| `connect_failed` | そのほかの接続の失敗 |
| `closed_before_response` | 応答の前に upstream が接続を閉じた（`io.EOF`、`io.ErrUnexpectedEOF`、ECONNRESET、EPIPE、`net.ErrClosed`）。**`net.ErrClosed` は PR #15（`m1-hub-closed-early`）で足した**（それまでは `bad_response`）。仕組み（PR #15 の本文。レビューで確定）: upstream が本文を読まずに閉じると、hub の transport の読む側が EOF か reset を見て接続を閉じる。そのときリクエストの本文をまだ書いていると、書き込みが `net.ErrClosed` で失敗し、transport はそれ（`*net.OpError{readfrom}` → `*net.OpError{write}` → `net.ErrClosed`）を読む側のエラーより先に返す。どちらも 502 `upstream_unreachable` で、変わるのはログの `reason` だけ |
| `bad_response` | ほかのすべて（実際には、HTTP として正しくない応答） |
| `bad_request` | クライアントのリクエストの本文を読めなかった（実際には、壊れた chunked）。upstream には何も送っていない（D51。この1つだけ、本文の読みの失敗の行で使う） |

分類は表の上から順に見る（main の `forwardFailure`）。`ctx` の確認（`shutting_down`、`client_gone`）は、接続のエラーの分類（`connection_refused` 以下）より先なので、取り消しは PR #15 の後も `client_gone` か `shutting_down` のまま。

**本文の読みの失敗も、同じメッセージの行で出す**（D51。`bodyError`）: `forwarding to the upstream failed` に、`code`、`reason`、`error_type`。`reason` は `shutting_down`、`client_gone`、`bad_request` のどれか（分類は上の「本文の読みの失敗」）。レベルの決まりも同じ（`bad_request` は warn、ほかの2つは debug）。上限で断った 413 は、この行を出さない。

**upstream の終了を検知した後（`UpstreamDone` が閉じた後）は、dial しない。** 空いた port を別のプロセスが取ると、注入したヘッダがそこへ届くため。`Server` は `UpstreamDone` を2か所で見る: handler の入口（閉じていれば 503）と、`Transport` の `DialContext`（閉じていれば dial せずにエラー。入口の確認と dial の間を塞ぐ）【実測: 閉じた後のリクエストは 503 で、dial は 0 回】。docker でも同じ（hub が気づくのは `docker run` の終了）。**upstream が port を手放してから、`UpstreamDone` が閉じるまでの間は、この確認では守れない**（§5.1 の「運転中・終了のとき」。2026-12-01 に訂正。前の版は「upstream が終わった後は、dial しない」「docker でも同じ（コンテナが終わると、port が空く）」と書き、検知までの間を書いていなかった。docker で host の port がいつ空くかは、本物の Docker では確かめていない）。

- この 503 は入口の確認によるもの。`DialContext` の確認が止めるのは新しい接続だけで、keep-alive で残っている接続は通る【レビューの実測】（残っている接続は、`UpstreamDone` が閉じる前に dial したもので、この経路が新しい相手に dial することはない。ただし、その相手が upstream だとは限らない: §5.1 の窓の中で dial した接続なら、相手は port を取ったほかのプロセス。2026-12-01 に訂正。前の版は「upstream が生きていた間に dial した相手なので、token が別のプロセスへ渡る経路にはならない」と書いていた）。そのため、**テストは2つの確認を別々に試す**（入口の確認を通った後で `UpstreamDone` を閉じる経路を作り、`DialContext` が断ることを見る）。
- `UpstreamDone` が閉じたら、`Transport.CloseIdleConnections()` を呼んで、残っている接続も片づける（転送が終わるたびにも、upstream が終わっていれば呼ぶ）。

**標準の `log` に出る経路（D34。I が塞いだ。PR #23）:** `http.Transport` は、idle の接続（keep-alive で残っていて、応答を待っていない接続）に upstream がバイト列を書くと、標準の `log` package に `Unsolicited response received on idle HTTP channel starting with "..."` と、その先頭を引用して出す。そのバイト列は、その接続で hub が送ったヘッダ（注入した `Authorization`）を写しうる（PR #9 のレビューが再現。ダミーの token が出た）。標準の `log` は global で、`ServerOptions.Logger` でも `ErrorLog` でも向きを変えられない。Go の `net/http` の server（github-mcp-server）は通常これをしないが、exec の upstream は何でもよい。

- **keep-alive はやめない**（オーケストレーターの判断、2026-11-30。レビューの案 A の `DisableKeepAlives` は採らない: 経路が狭まるだけで消えず、upstream に届くヘッダに `Connection: close` が増えて §6.2 が変わる）。
- **hub のプロセスの入口（I の CLI）で、`Run` の前に、標準の `log` の出力先を「中身を出さず、固定の1行だけを出す writer」に向ける**（`log.SetOutput`）。**置く場所は `internal/cli` の `hub` サブコマンドの入口で、`cli.Run` から届く所（`hub.Run` を呼ぶ前）。`cmd/mcp-repo-relay/main.go` には置かない**（オーケストレーターの判断、2026-11-30。PR #16 のレビュー。I のテストは `internal/cli` のテスト用バイナリを hub の役で起動し直すので、`main.go` を通らない。`main.go` に置くと、テストが落ちるか、役のコードに同じ行を書き足して本番の配線を確かめない空振りになる）。固定の1行の行き先（stderr か、CLI の Logger か）と文言は I に任せた。`Run` の中ではグローバルの logger を差し替えない（`Run` はテストの中で並べて動かす）。
  - **I の実装（PR #23。`internal/cli/hub.go` の `withheldLogWriter`）:** 標準の `log` への書き込みのたびに、CLI の Logger に固定の warn を1件出す（メッセージ `a library wrote to the standard logger; its text is withheld because it may quote bytes sent by the upstream`、属性 `source=standard_log` と、捨てた文言の長さ `bytes`。hub の `ErrorLog` の固定の1行と同じ形）。文言は捨てる。**元に戻さない**（`Run` が戻った後にも `Transport` が書きうる。hub のサブコマンドはプロセスの最後の仕事）。件数は、転送1回につき高々1件（`Transport` は、idle の接続に来たバイト列を引用した後、その接続を必ず閉じる。新しい接続は転送のときにしか張られず、ready の確認は `Transport` を使わない。PR #23 のレビューがソースを読んで確かめた）。テストは `TestHubLog`（§8）。
- **hub のプロセスでは `slog.SetDefault` を使わない**（slog の既定と標準の `log` はつながっていて、標準の `log` の出力先まで変わる。D の `TestNilLogger` も、テストのプロセスで誰も `slog.SetDefault` を呼ばないことを前提にしている）。
- G の `main_test.go` の `TestMain` は、標準の logger に何か書かれたらテストを失敗させる（C の `TestMain` と同じ形。ほかの部品が標準の `log` に書く場合の網）。そのため、「upstream の役が余分なバイト列を書き、hub の stderr に出ない」テストは、**G ではなく I が持つ**（プロセスの入口の対処を確かめるもので、G の見張りにも掛かるため）。
- `Redactor` には頼らない（config に token を直接書いた場合、`Redactor` はその値を知らない。U6）。

`Server` の3つの操作:

| 操作 | 意味 |
|---|---|
| `Drain(ctx)` | 「停止中」の印を立てる。以後の `/mcp` は 503 `shutting_down`、health は 503 `"stopping"`。応答中の `/mcp` が終わるのを `ctx` まで待ち、残っていれば、その upstream へのリクエストを取り消す。**戻ったときには、転送中のリクエストはない**。取り消したリクエストのクライアントの接続に、読み書きの締め切り（今 + 約 1s）を付けて、読まなくなったクライアントでも、本文を送らなくなったクライアントでも、handler が戻るようにする（本文を読んでいる途中のリクエストは、upstream に何も送らずに終わる。D51）。そのため、**`Drain` は `ctx` から最大で約 1s 遅れて戻る**（PR #9。【第1波の実測: ctx 20ms で 1.02s】）。締め切りは、その接続に残る（停止の途中なので害はない） |
| `Shutdown(ctx)` | listener を閉じ、接続が終わるのを `ctx` まで待ち、残りを閉じる。`Serve` は nil で戻る。「停止中」の印も立てるが、upstream へのリクエストは取り消さない（先に `Drain` を呼ぶ）。`ctx` の後に接続を閉じたことはエラーにしない |
| `Activity()` | **入口の確認（パス、メソッド、停止中、upstream の終了、`Content-Encoding`、`Content-Length` の上限）を通った `/mcp` のリクエスト**ごとに、来た時刻を記録し、本文を読んでいる間から handler が戻るまで（SSE が閉じるまで）を応答中として数える（D51: アップロードの途中で idle と見なさない）。確認を通った後の hub 自身の 400、413（chunked の本文が読んでいる途中で上限を超えた）、502 と、dial を断った 503 `upstream_exited` も数える（クライアントが upstream を使おうとした事実なので。PR #9 のレビュー）。health と、入口で断ったリクエスト（404、405、415、`Content-Length` が上限を超える 413、停止中と upstream の終了の 503）は数えない |

**`Activity()` の `last` は、リクエストが来た時刻**（main のコード。終わった時刻では動かない）。そのため、長い SSE（たとえば2時間）が閉じた直後に `Activity()` を見ると、`inFlight` は 0 で、`last` は2時間前になる。M3 が `inFlight == 0 && now - last > idle_timeout` で判定すると、長い応答が終わった直後に idle と見なしうる。**M1 では実装を変えない**（使うのは M3）。直し方（`forward` の後始末で `last` も更新し「来た時刻か終わった時刻の遅いほう」にする、または M3 の側で終わった時刻を数える）は、**M3 の idle 判定を設計するときに決める**（§11.2）。

**注（2026-12-10。M4 の P5）:** M3 で、前者の形に決まり、入った（PR #75。D94。`docs/design/m3-lifecycle.md` §4.2）。`Activity()` の `last` は、数える要求の、来たことと終わったことのうち、monotonic の時計の読みでいちばん新しい出来事の、壁時計の時刻になり、長い応答の終わりでも動く（壁時計の時刻そのものは、時計が戻されれば前より早くなりうる。`internal/hub/server.go` の `later`）。idle の判定の基準は ready の時刻との遅いほうで、壁時計と monotonic の時計の両方で数える（D84）。

`hub.Run` の止め方（どちらも、この順番を守る。逆だと、止めた直後の port に転送しうる）:

| きっかけ | 順番 | 戻り値 |
|---|---|---|
| `ctx` の取り消し | `Drain`（5s。最大で約 6s かかる）→ `Upstream.Stop`（exec は `StopGrace` + 10s、docker は `StopGrace` + 30s。D37）→ `Redactor.Writer` を `Close` → `Shutdown`（2s）→ `Serve` が戻るのを待つ（5s）→ socket を消す | nil（後始末に失敗したら、下の `PhaseCleanup`） |
| upstream が自分で終わった（`Done`） | （`Server` は、もう転送していない）→ **`Upstream.Stop`（同じ上限。残りがないことを確かめる。§2.4）** → `Close` → `Shutdown`（2s）→ `Serve` を待つ → socket を消す | `*Error`（`PhaseRuntime`、`Err` は `*upstream.ExitError`。後始末に失敗したら、下の `PhaseCleanup`） |

- **`Run` が止まるまでの全体の上限**（D37。M2 の relay と M3 の `stop` が hub を待つ時間の根拠）: `Drain` 約 6s + `Stop`（exec は `StopGrace` + 10s、docker は `StopGrace` + 30s）+ `Shutdown` 2s + `Serve` の戻りを待つ 5s。既定の `StopGrace`（5s）で、exec は約 28s、docker は約 48s。M3 の `stop` は、これより長く待ってから kill する。
  - **注（2026-12-10。M4 の P5）:** M3 の `stop` は kill しない形で入った（PR #78、#80。D77、D96）。hub に `POST /_relay/stop` を1回送って止まってもらい、送った時から `StopBudget` + 10 秒を待つ。時間切れは知らせるだけで、強制しない（確かめられない相手に signal を送らない。D80）。
- `Serve` が予期せず戻ったときは `PhaseListen`。**ただし upstream も終わっていれば（同時に見えたときも、`select` がどちらを選んだかによらず）`PhaseRuntime`**（PR #17。理由: upstream が先に終わったのが原因のことが多く、利用者に要るのはその終了コード）。そのときは、`Serve` のエラーがあったことを warn で1行、固定の文言と型の名前だけで残す（`err.Error()` は出さない。PR #17 で実装済み。メッセージは `serving on the socket stopped as well`、属性は `error_type`）。`PhaseListen` のときも、ログ（error）は固定の文言と型の名前だけ。
- `Close`（`Redactor.Writer`）は、main では `Stop` の直後に、`Stop` と同じ関数（`stopUpstream`）の中で呼ぶ（`Stop` が戻れば upstream はもう書かない。§2.4）。前の版の表は `Shutdown` の後に置いていた。

- **どちらの経路でも `Upstream.Stop` を呼ぶ。** docker では、`docker run` の CLI だけが死ぬと、コンテナが port を公開したまま残る。hub は `PhaseRuntime` で終わり、次の hub は別の名前のコンテナを作るので、ここで消さないと M3 まで誰も消さない。
  - **注（2026-12-10。M4 の P5）:** M3 でも、残ったコンテナとプロセスをプログラムが自動では消さない形に決まった（D76）。hub は手がかり（コンテナ名、exec の pid）を記録し、次の hub が `hub.log` に数を、`ps` と `doctor` が中身を知らせる（PR #74、#76、#77、#79）。消すのは利用者で、消すコマンドは出さない（D97）。ここで `Upstream.Stop` を呼ぶことは変わらない。
- **後始末に失敗したら、hub は 0 以外で終わり、ログに残す（ユーザーの決定、2026-11-28。D30）。** `Upstream.Stop` がエラーを返したとき（残りがないことを確かめられなかった）と、起動の失敗のエラーが `upstream.ErrLeftBehind` を包んでいるときが当たる。
  - `Run` は、残りの手順（`Shutdown`、`Close`、socket を消す）を最後まで進めてから、`*Error`（**`PhaseCleanup`**）を返す。`Err` は、元の原因（あれば。`*upstream.ExitError` や起動の失敗）と後始末のエラーを `errors.Join` したもの。
  - **`PhaseCleanup` は、ほかの結果より優先する。** 取り消しの経路でも nil にせず、`Done` の経路でも `PhaseRuntime` にせず、起動の失敗でも `PhaseUpstream` や `PhaseListen` にしない。終了コードは 4（§7）。
  - ログ（error）には、何が残っているかもしれないかを出す: docker はコンテナ名（`docker rm -f <name>` で消せる、と分かる形）、exec は pid。どちらも、`upstream` が返すエラーの文言に入っている（§2.4）ので、`Run` はそのエラーをログに出せば足りる。secret は含まれない。
  - 理由: fail-loud。コンテナが port を公開したまま残ったかもしれないのに、終了コード 0 で静かに終わると、利用者も M2 の relay も気づけない。
- **`ctx` の取り消しを優先する。** `ctx.Done()` と `Done()` の両方が見えたら、取り消しとして扱う（停止の途中で upstream が先に終わっても、`PhaseRuntime` にしない）。
- **upstream が終わっても、hub は起動し直さない**（J6）。次の relay が新しい hub を起動する（README §6.3）。

## 6.4 `ListenUnix`

- **検査は4つで、この順番**（D の実装。PR #9）: (1) 空のパス、`@` で始まるパス、NUL を含むパスは、非公開のエラー（`errSocketPathInvalid`）で断る（Linux では、`@` や NUL で始まる名前は abstract socket になり、ファイルも権限もない）。(2) 長さ。(3) 親フォルダ。(4) 既にあるか。親フォルダを「既にあるか」より先に見るのは、安全上の問題（親フォルダ）が、ほかの問題に隠れないようにするため。
- パスが長すぎれば `ErrSocketPathTooLong`（上限は、Linux が 107 バイト【実測】、macOS が 103 バイト【第1波の実測。PR #9: 103 で bind でき、104 は断られる】。`runtime.GOOS` で分ける）。既にあれば（`Lstat` が成功すれば）`ErrSocketExists`。消さない（stale の掃除は M2）。
- **親フォルダが、自分の所有で、mode の group と other のビットがすべて 0 でなければ `ErrSocketDirNotPrivate`。** `net.Listen("unix")` の直後の socket は umask どおりの mode（022 で 0755【実測】、002 で 0775【レビューの実測】）で、`Chmod(0600)` までの間、ほかのユーザーから接続できうる。親フォルダが自分だけのものなら、その間も届かない。README §7 は state dir を 0700 としているので、M2 の形と合う。umask を一時的に変える方法は取らない（並列のテストが作るファイルの mode を巻き込む）。
- 親フォルダがないときは、3つの sentinel ではなく、`os` のエラーを包んで返す（`errors.Is(err, fs.ErrNotExist)` が真）。
- 親フォルダは `os.Stat` で見る（symlink はたどる）。**親より上のフォルダは見ない。** ほかの人が書けるフォルダに置いた symlink を親にすると、検査と bind の間に向き先を差し替えられうる【推測。PR #9 のレビューが読んだだけ】。パスを選ぶ側が、自分のフォルダの下を選ぶ（M2 の state dir はそう）。`CheckSocketPath` の doc comment に書いてある。
- bind の直後の mode は、macOS でも umask どおり（022 で 0755）【第1波の実測。PR #9】。
- bind の後に `Chmod(0600)`。返した listener の `Close` は、socket のファイルを消す。
- `CheckSocketPath` は、上の4つの検査だけを行う（`hub.Run` が、secret の解決より前に呼ぶ）。`ListenUnix` も同じ検査をもう一度行う。`hub.Run` は、`CheckSocketPath` のエラーを**すべて** `PhasePrecondition` にする（3つの sentinel、非公開の4つ目、親フォルダがないときの OS のエラー。空の `SocketPath` も4つ目に当たる。G の実装。PR #17。§7）。
- テストは、`t.TempDir()` の下に 0700 のフォルダを1つ作って、その中に置く（`t.TempDir()` が返すフォルダは 0755【レビューの実測】）。helper は D の `testSocketPath(t)`（`<t.TempDir()>/s/h.sock`）。**この Mac では、テスト名（サブテストを含む）が約 31 文字を超えると、macOS の上限に収まらない**（PR #9）。**パスが OS の上限に収まらないときに限り、`os.MkdirTemp` で作った短い名前のフォルダ（0700）に置き、`t.Cleanup` で消してよい**（U7。ユーザーの決定、2026-11-30。CLAUDE.md への追記は PR #13。リポジトリのフォルダには置かない）。
