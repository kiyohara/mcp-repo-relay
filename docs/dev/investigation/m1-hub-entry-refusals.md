# 報告: hub が入口で断る応答に `Connection: close` を付けるべきか（調査だけ）

- **出どころ:** 2026-12-04 の調査。調査のワーカー1人の報告を、そのまま置いたもの（ワーカーは報告のファイルの書き込みをツールに拒否されたので、オーケストレーターが写した）。対象は `origin/main` の `c67f296`。製品のコードは変えていない。**レビューは経ていない**（数字は調査のワーカー1人の実測）。
- **この報告を受けた扱い（2026-12-04）:** relay の設計メモ `docs/design/m2-relay.md` に反映した: §6.3（relay は hub への接続で keep-alive を切らない。応答を待たずに本文を送り切る理由）、§6.2 と §7.5（64 MiB を超える本文を relay が断る理由、書き込みのエラーの扱い）、§0.5 の H21、§12.3（テスト）、§15（README §4.2 と §12 の M2 の「`broken pipe` を受けることが多い」に条件を足す案。PR #30 の測り方を確かめてから）。**hub の側の直し（下の案 (b)）を入れるかは、ユーザーの判断待ち**（relay の設計メモ §14 の B8）。
- この報告の中の「設計メモ」は `docs/design/m1-hub.md`（M1 の hub の設計メモ）を指す。
- 中身（事実、数字、表、推奨）は、調査のときのまま変えていない。変えたのは、この冒頭と、§0 の一時テストと生データの置き場所の書き方だけ。
- **置くときに、一時テストの写しと生データを読んで足したこと（本文にはない）:** Go の Transport は、試行ごとに新しい Transport を作っていた（keep-alive は既定のまま。クライアントの close の軸だけ `DisableKeepAlives`）。試行の半分は、先に health の GET を送ってから同じ Transport で要求を送る（使い回した接続）形。64 MiB + 1 の 413 の「keep-alive で 40/40」は、新しい接続の 20 回と、使い回した接続の 20 回で、生データでは、Linux と macOS のどちらも、新しい接続で 20/20、使い回した接続で 20/20 が 413 だった。

## 短い報告

- **「応答が届かない」は本当。ただし、本文の途中で止まって応答を待つクライアントに限る。**
  - 条件は、`Content-Length` の残りが 256 KiB 未満で止まるか、chunked の終端の前で止まること。
  - 404、405、415、503 `shutting_down`、503 `upstream_exited` で、生の socket と Go の Transport、Linux と macOS の両方で再現した。残りを送ると、その時点で届く。
  - 本文を送り切るクライアントには、いまでも全部届く（1 KiB〜64 MiB、両方の OS）。
- **新しく分かったこと: クライアント自身の `Connection: close`。**
  - Go の Transport で `DisableKeepAlives` にすると、`Content-Length` の本文の 503 が、`EPIPE` に化けた。Linux では 100 KiB で 1/20、300 KiB で 14/20、4 MiB で 16/20。macOS では 16 KiB で既に 13/20。
  - 64 MiB + 1 の 413 も、両方の OS で 10〜11/20 が `EPIPE` になった。
  - chunked では 0。keep-alive（Go の Transport の既定）では 0。
  - 仕組み（go1.26.11 のソースを読んだ。実測と合う）: 要求に close があると、server は残りの本文を読まない（`(*body).Close` の `b.closing` の枝）。そのため `closeWriteAndWait`（500 ms の猶予）を通らずに、すぐ閉じる。Transport は、書き込みのエラーが応答より先に選ばれると、そのエラーを返す（`roundTrip` の select）。
  - PR #30 の「新しい接続ごとに 8/10 が `broken pipe`」は、この条件だった可能性が高い（その時の計り方は確かめていない）。
- **案ごとの結果**
  - **(a) 全部に close:** 止まったクライアントにも届く。予告のない close は 0。費用は、本文のない断りでも接続を張り直すこと。クライアントが close を付けたときの `EPIPE` は直らない。
  - **(b) 本文のある要求にだけ close:** 止まったクライアントの扱いは (a) と同じ。本文のない断りは keep-alive のまま。`EPIPE` は直らない。
  - **(c) いまのまま:** 送り切るクライアントには実害がない。止まったクライアントは、`Shutdown`（2 秒）まで応答なしで残る。
  - **(d) 本文を読み捨ててから断る:** client close の `EPIPE` は 0/20 に消えた。止まったクライアントは救えない。`Expect` に 100 を返して本文を招き入れる。最大 64 MiB を読む。
  - **(f) full duplex で答える:** 止まったクライアントにも届く。ただし ≥ 256 KiB で、予告のない close が両方の OS で 22 行出た（PR #27 と同じ系統）。採らない。
- **後の要求への影響**
  - (a)、(b)、(c) に、予告のない close はなかった。
  - (a)、(b) では、pipeline で続けて書いた2つ目の要求が、応答なしで切れる。upstream には届かない。Go は pipeline しない。
  - 次の要求で upstream の accept は増えない。D53 の確認は hub から upstream への dial ごとに走るもので、client の側の close では走らない。
- **M1 か M2 か**
  - 断る応答の形（a、b、c）は、M1 の hub で決まる。
  - relay への影響は、M2 の relay の作りで決まる。relay が keep-alive のまま本文を送り切れば、(c) でも全部届く。
- **推奨: (b)。急がない**（小さな M1 の追加の PR か、M2 で hub に触る最初の PR）。理由: 413 の close と一貫する。止まったクライアントにも印つきの応答が届く（fail-loud）。予告のない close を持ち込まない。(c) も relay には実害なく成り立つ。テストは、`TestBodyLimit` の chunked の場面と同じ形（止まる場面で、直しがなければ接続の締め切りで落ちる）で、時間に頼らずに書ける。
- **M2 への申し送りの候補（新規）:** relay は、hub への接続で keep-alive を切らない（`DisableKeepAlives` や `req.Close` を使わない）。切ると、64 MiB 以下の本文でも、hub の 503 と 413 が `EPIPE` に化けうる。macOS では 16 KiB から化けた。
- **ユーザーの判断が要りそうな点**
  1. (b) を入れるか、(c) のまま文書だけ直すか。
  2. 入れるなら、M1 の追加の PR か M2 か。
  3. README §4.2、§12 の M2、設計メモ §6.3 の「`broken pipe` を受けることが多い」に、「クライアントが keep-alive を切った（`Connection: close` の）場合」という条件を足すか。

## 0. 前提と方法

- 一時テストは `internal/hub/zz_refusal_test.go` に置いた。worktree からは消した。**その写しは、リポジトリには置いていない。**
- 案の模し方: `startHubWith` の `prepare` で `s.http.Handler` を包んだ。入口の断り（`X-Relay-Error` が `not_found`、`method_not_allowed`、`unsupported_content_encoding`、`shutting_down`、`upstream_exited`）の `WriteHeader` の時点で、案ごとに手を加える。
- upstream は偽 upstream（`fakeupstream.NewHandler`）。client は unix socket ごしで、生の `net.Conn` と Go の `http.Transport` の両方。
- 生データ（テストの出力）は、**リポジトリには置いていない**。調査のときの出力は次の組に分かれていた: 全体（生の socket と Go。Linux と macOS）、5〜64 MiB と 64 MiB + 1 の 413（keep-alive）、クライアントの `Connection: close`、前の版。Linux の最初の回は、chunked の「全部送る」がテストの不具合で終端を送っていなかったので、使っていない。

## 1. 断る応答の一覧（`internal/hub/server.go`）

| どこ | 条件 | status / code | 本文を読む前か後か | いまの close |
|---|---|---|---|---|
| `handle` | health に GET 以外 | 405 `method_not_allowed` | 前 | なし |
| `handle` | `/mcp` と health 以外のパス | 404 `not_found` | 前 | なし |
| `handle` | `/mcp` に POST、GET、DELETE 以外 | 405 | 前 | なし |
| `forward` の入口 | 停止中 | 503 `shutting_down` | 前 | なし |
| `forward` の入口 | `UpstreamDone` が閉じた | 503 `upstream_exited` | 前 | なし |
| `forward` の入口 | `Content-Encoding` がある | 415 | 前 | なし |
| `forward` の入口 | `Content-Length` が上限を超える | 413 | 前 | **あり** |
| `bodyError` | chunked が読む途中で上限を超えた | 413 | 途中 | **あり** |
| `bodyError` | 壊れた chunked | 400 `bad_request` | 途中 | hub はなし。実測では `net/http` が close を付けた（読んだだけの推測: 読みの残りが失敗して早めの close になる） |
| `bodyError` | クライアントが切れた | 400 | 途中 | 接続はもうない |
| `bodyError` | `Drain` の締め切り | 503 | 途中 | なし。締め切りが接続に残るので、後の要求は失敗する（`Drain` の決まりどおり。読んだだけ） |
| `proxyError` | upstream の失敗 | 502 | 後 | なし。同じ接続の次の要求は 200（実測） |
| `proxyError` | dial の時点で `UpstreamDone` | 503 | 後 | なし（推論） |
| `proxyError` | `Drain` が取り消した | 503 | 後 | なし |

### `net/http` が自分で close にする場合

go1.26.11 の `server.go` の `(*chunkWriter).writeHeader` と `transfer.go` の `(*body).Close` を読み、実測で合うことを確かめた。

- `Content-Length` の未読が 256 KiB 以上。
- `Expect: 100-continue` で、本文が残っている。
- chunked で、読み捨てが 256 KiB を超えた。
- クライアントの要求が `Connection: close`。

### 断るときの流れ

- 本文があって、上のどれにも当たらないときは、handler が戻った後の `finishRequest` の flush の中で、**応答を書く前に**、残りの本文を読み捨てる（`w.req.ContentLength != 0` の分岐）。これが「届かない」の仕組み。
- 本文のない要求（`ContentLength == 0`）は、この分岐に入らない。

`net/http` 自身の 400、431、501、417 は、hub の範囲の外（close つき）。

## 2. いまの挙動（c）

- 結果は、404、415、503d、503u、405（`/mcp` と health）で同じだった。ただし、405 と、Go の client の 415 と 503u は抜き取り。
- 生の socket は各 3 回、Go の client は各 10 回（止まる場面は 1〜2 回）。

| 場面 | 生の socket | 次の要求（同じ接続） | Go の Transport（keep-alive） |
|---|---|---|---|
| 本文なし、1 KiB、200 KiB、chunked 1 KiB（全部送る） | 届く（close なし） | 200（404、415）か 503（503 の場合） | 届く。次は同じ接続 |
| 300 KiB、4 MiB、chunked 4 MiB（送り続ける） | 届く（`net/http` が close）。書き込みは `EPIPE` | `EPIPE`（予告どおり） | 届く（close）。次は新しい接続。5〜64 MiB も 20/20、両方の OS |
| **止まる（`Content-Length` 100 KiB のうち 10 KiB）** | **届かない**。残りを送ると届く | 残りの後は通る | **届かない**（2 秒の期限切れ） |
| 止まる（1 MiB のうち 10 KiB） | 届く（close） | `EPIPE` | 届く |
| **chunked の終端の前で止まる** | **届かない** | 残りの後は通る | **届かない** |
| `Expect: 100-continue` | 届く（close。100 は来ない） | `unexpectedEOF` | 届く（close）。本文は送られない |
| pipeline（1 KiB + 次） | 届く | 2つ目も届く | — |

### 止まったクライアントがいるときの停止（404）

- in flight は 0。`Drain` は 0 秒。`Shutdown` は 2 秒をまるごと待つ（両方の OS）。`Run` の停止の上限（exec 約 28 秒、docker 約 48 秒）の内。

### 対照（本文を読んだ後の断り）

- 400、413: close つきで届く。
- 502: close なしで届き、次は同じ接続で 200。

### クライアントの `Connection: close`（新しい軸）

- 生の socket: 止まった場合も含めて、(c) のままで届いた。応答の後、すぐ閉じられる。macOS では、10 KiB を書く途中で `EPIPE` が1回あった。
- Go の Transport（`DisableKeepAlives`）で `EPIPE` になった回数（20 回中）:

| 本文（`Content-Length`） | Linux (c) | macOS (c) |
|---|---|---|
| 1 KiB | 0 | 0 |
| 16 KiB | 0 | 13 |
| 100 KiB | 1 | 13 |
| 200 KiB | 3 | 15 |
| 300 KiB | 14 | 14 |
| 4 MiB | 16 | 17 |
| 413、64 MiB + 1 | 10〜11 | 11 |

- chunked は、どの大きさも 0。
- (a) でも同じ傾向（Linux の 300 KiB で 17、macOS の 4 MiB で 9）。
- (d) では、両方の OS で全部 0。

## 3. 案ごとの表

| 場面 | (c) | (a) | (b) | (d) 読み捨て | (f) full duplex |
|---|---|---|---|---|---|
| 本文なし | 届く。keep-alive | 届く。close | 届く。keep-alive | 届く。keep-alive | 届く。keep-alive |
| < 256 KiB を送り切る | 届く。keep-alive | 届く。close | 届く。close | 届く。keep-alive | 届く。keep-alive |
| ≥ 256 KiB を送り切る | 届く。close | 同左 | 同左 | 届く。keep-alive | 届く。**予告なしの close** |
| 途中で止まる（< 256 KiB、chunked） | **届かない** | 届く。close | 届く。close | **届かない** | 届く |
| 途中で止まる（≥ 256 KiB） | 届く。close | 同左 | 同左 | **届かない** | 届く。予告なしの close |
| `Expect` | 届く。close | 同左 | 同左 | 100 を返して本文を受けてから断る | 届く。close |
| pipeline の 2つ目 | 200 | 応答なしで切れる（upstream には届かない） | 本文があれば同左 | 200 | 200 |
| Go（keep-alive。送り切る） | 全部届く | 全部届く。次は新しい接続 | 全部届く | 全部届く | 全部届く |
| Go（client が close） | `EPIPE` が多い | 同左 | 同左 | **0** | 測っていない |
| 止まったクライアントがいるときの `Shutdown` | 2 秒 | 2 秒 | 2 秒 | 2 秒 | 2 秒 |
| upstream の accept | 増えない | 増えない | 増えない | 増えない | 増えない |

- 予告のない close（生の socket で、応答に close がなく、次の要求が失敗した行）は、(f) だけで、Linux 22 行、macOS 22 行。ほかの案は 0。
- (a)、(b) の注意: 応答の後、hub の接続の goroutine は、残りの本文を（256 KiB + 1 まで）待って読む。close を無視して次の要求を書くクライアントでは、その要求が本文として食われる（読んだだけ。pipeline の結果と合う）。

## 4. 費用と、誰に効くか

### 入口の断りに当たるのは誰か

- **404、405、415:** relay の不具合か、relay 以外の client（同じユーザーのプロセス）だけ。
- **503（`shutting_down`、`upstream_exited`）:** 正しい relay も当たる。relay が keep-alive で本文を送り切る限り、いまでも全部届く。

### close の費用

- client の側の接続の張り直しだけ（unix socket の connect）。
- upstream の側の pool は別で、全セルで accept は増えなかった（502 の対照の +1 は、upstream が自分の接続を切ったため）。
- D53 の持ち主の確認は、hub の `DialContext`（upstream への新しい接続）でだけ走る。
- SSE: close はその応答の接続だけを閉じる。Go の Transport は、同時の要求を別の接続に載せる（推論。SSE を開いたままの実験はしていない）。

### relay にどう見えるか

- **申し送りの形（応答を待たずに送り切る、keep-alive）:** 問題ない。
- **応答を待ってから残りを送る作り:** 入口の断りで止まる。`Drain` でも解けない（入口の断りは flight でない）。印のない EOF に終わる。
- **keep-alive を切る作り:** 503 と 413 が `EPIPE` に化けうる。これは hub の (a)、(b) では直らない。直るのは (d) だけ。relay の側で keep-alive を保てば消える。

## 5. M1 か M2 か

- 断る応答の形は、M1 の hub で決まる。
- relay が困らないための条件（送り切る、keep-alive を保つ、書き込みのエラーを「hub が受け付けなかった」と扱う、64 MiB を超える本文は送る前に断る）は、M2 の relay の設計で決まる。
- (b) を入れても入れなくても、M2 は困らない。

## 6. 推奨

**(b)。** `handle` の 404 と 405、`forward` の入口の 503、503、415 で、`r.ContentLength != 0`（chunked の -1 を含む）なら `Connection: close` を付ける。

- 本文を読んだ後の 502 と 503 も `refuse` を通るので、`refuse` の中に一律には入れない。
- (d) は採らない。理由: 止まったクライアントを救えない。`Expect` に 100 を返して、断る要求の本文を招き入れる。断るために最大 64 MiB を読む。client close の `EPIPE` は、relay が keep-alive を保てば起きない。

### テスト（時間に頼らない形）

- 本文の途中で止まるクライアント（`Content-Length` 100 KiB のうち 10 KiB、と chunked の終端の前）に、印つきの応答と close が届くこと。`TestBodyLimit` の chunked の場面と同じ形で、直しがなければ接続の締め切りで落ちる。
- 本文のない断りには close が付かず、同じ接続で次の要求が通ること。
- 一時的に壊して確かめる候補: 条件を外す（(a) になる）と、後者が落ちる。付けるのをやめる（(c) になる）と、前者が落ちる。

### (c) を選ぶ場合

設計メモ §11.2 の「入口で断る既存の応答 … 応答そのものが届かない」を、条件つきに直す。条件は「`Content-Length` の残りが 256 KiB 未満か chunked の終端の前で、止まったクライアントに限る。送り切るクライアントには届く」。

### どちらでも足したいこと

1. M2 の申し送りに「hub への接続で keep-alive を切らない」を足す。
2. README §4.2 と設計メモ §6.3 の「`broken pipe` を受けることが多い」に、条件（クライアントが keep-alive を切ったとき。keep-alive の Transport では、64 MiB + 1 でも 40/40 届いた）を足す。

## 7. 確かめたこと／読んだだけ／推測

### 実測（Linux の `dev` コンテナと、macOS の `test-darwin.sh`）

§2 と §3 の表の全部。予告のない close の数、upstream の accept、`Drain` と `Shutdown` の時間、64 MiB までの大きさ、クライアントの close の軸。

### go1.26.11 のソースを読んだだけ（実測と合う）

- `writeHeader` の読み捨ての分岐と、256 KiB の境。
- `Expect` と `wantsClose` で `closeAfterReply` が立つこと。
- `finishRequest` が flush してから `reqBody.Close()` する順番。
- `(*body).Close` の `closing` の枝と `doEarlyClose` の枝。
- `closeWriteAndWait` の 500 ms。
- Transport の `roundTrip` の select（書き込みのエラーが先なら、それを返す）。
- `mapRoundTripError` が `writeLoopDone` を待つこと。本文の reader が止まったままだと、`Do` は ctx の期限の後も戻らない。一時テストでこれに当たった。relay を作るときの注意になりうる。

### 推測（実験していない）

- 400 に close が付く理由。
- dial の時点の 503 の keep-alive。
- SSE への影響。
- PR #30 の計り方が keep-alive なしだったこと。

## 8. 未確認のこと

- (b) の実装そのもの（`refuse` の呼び出し元に条件を足す形）は組んでいない。模したのは、`WriteHeader` の時点で handler を包む形。
- 「届かない」の判定は、2 秒待って来ないことと、残りを送るとすぐ来ることの組で見た（時間で判定している）。
- 一時テストの `hubclosed` の数は、前の接続が閉じた分が混ざって揺れるので、判断に使っていない。
- 次の要求の `GetBody` の有無による違いは、見ていない。(a)、(b)、(c) には予告のない close がないので要らないと判断した。
- HTTP/2（hub は使わない）。
