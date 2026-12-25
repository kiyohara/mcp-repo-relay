# 7. hub の失敗と、途中で切れた応答

## 7.1 `X-Relay-Error` のある応答（R1、R5）

印は応答ヘッダの `X-Relay-Error` からだけ読む（trailer は見ない。upstream の trailer の `X-Relay-Error` は hub が消せずに届く）。本文（hub の JSON）は読まない（code ごとの文言は relay が持つ）。

- **読み（Q3 の実装で分かった（2026-12-07）。PR #60）:** 印つきの応答と、`Mcp-Session-Id` を付けて送った POST に対する印のない 404（§6.4）は、ヘッダだけで決め、本文を読まずに閉じる（読み捨てもしない）。本文を読まない応答は閉じるだけで、読み捨てるのは `DELETE` の答え（64 KiB まで、その 1 秒の中で）だけ。通知の stderr の行に code を書くときも、知らない code は「an unknown code」と書き、値を写さない（§7.4 の `data.relay_error` と同じ）。

| code | upstream に届いたか | relay の扱い |
|---|---|---|
| `request_too_large`（413） | 届いていない | error（relay は 64 MiB を超える行を送らないので、起きないはず。起きたら relay の不具合として stderr にも1行） |
| `bad_request`（400） | 届いていない | error |
| `unsupported_content_encoding`（415）、`not_found`（404）、`method_not_allowed`（405） | 届いていない | error（relay の不具合。stderr にも1行） |
| `upstream_exited`（503） | 届いていない（入口の確認か、dial を断った） | hub は終わる途中。§8 の「hub がいない」と同じに扱う（B2 = K1。hub を確かめ直して、1回だけ送り直す） |
| `shutting_down`（503） | 分からない（`Drain` が取り消した要求も、この code） | error。送り直さない |
| `upstream_unreachable`（502） | 分からない（idle の接続が閉じた瞬間の場合を含む。確認を通った接続に書いた要求を transport が送り直し、その dial が持ち主の確認で断られた場合も、この code（もう1本の §5.4 の「書いた後の送り直し」。hub のログの reason は `closed_before_response`）。【(A)。実装にそろえた（2026-12-06）。オーケストレーターの許可】relay の扱いは変わらない） | error。送り直さない（B4 = P1） |
| `upstream_not_verified`（502。もう1本のメモの O2（PR #48）で入った） | 届いていない（もう1本の §5.4 の明記: **どの method でも、誰にも届いていない**。断られた dial の要求は1バイトも書かれていない。transport が、確認を通って張った接続に書いた後に、新しい接続で送り直し、その dial が確認で断られた場合は、hub は `upstream_not_verified` ではなく 502 `upstream_unreachable` を返す（上の行）。【(A)。実装にそろえた（2026-12-06）。オーケストレーターの許可】前の版は「POST と DELETE は届いていない。GET は transport が送り直しうるが、確認を通っていない相手には届かない」で、GET を例外にしていた（もう1本の §5.4 の「書いた後の送り直し」、`internal/hub/server.go` の `proxyError` の `gotConn`）） | error。**同じ hub には送り直さない**（hub は latch で以後の dial を断り、upstream を止め、終了コード 3 で終わる。子を止めきれなければ終了コード 4。もう1本の判断点 2 = (a)、3 = (a)、§6.2。【(A)。実装にそろえた（2026-12-06）。オーケストレーターの許可】前の版は 3 だけを書いていた）。**新しい hub を起動して自動で送り直すこともしない**（下）。hub がその後に終われば、次の要求は §8 の起動し直し（上限と口 (iii) つき）に入る |
| 知らない code（もう1本のメモが足すものを含む） | 分からない | hub の失敗として error。送り直さない（README §12 の決まり） |

- `upstream_not_verified` で、新しい hub を起動して自動で送り直さない理由: 「何も届いていない」ので、送り直しそのものは安全（`tools/call` を無条件に再試行しない、という決まりには当たらない）。しかし、確認の失敗は、port の取り合いか、upstream が規則（`127.0.0.1` ちょうど、など）を守っていない印で、起動し直しても同じになりうる。起動し直しには 1Password の承認が要るので、自動で送り直すと、利用者の操作なしに、通りそうにない起動のために承認ダイアログを出すことになる。relay は error を返し、次の要求（利用者かモデルの次の操作）で §8 に入る（承認は、その操作に結びつく）。そこでは、前の hub が確認の失敗で止まった印（口 (iii)。`hub.log` の固定の行）を見つければ起動し直さずに終わり、印がなくても上限（K1b）に当たれば終わる（§8）。`upstream_exited`（下の §7.5 の (2)）は、upstream が自分で終わった、ふつうの「hub がいない」の経路なので、確かめ直して1回送り直す。
- **読み（Q5b の実装で分かった（2026-12-07）。PR #64。もとは Q5b の作者の観察で、main のコードとテストで確かめた）:** hub が 502 `upstream_not_verified` を返した要求は、`hub_error`（`data.relay_error` は `upstream_not_verified`）を受け、relay は動き続ける（確認を通った接続に書いた後の送り直しの dial が確認で断られた要求は、hub が `upstream_unreachable` を返すので、上の表の `upstream_unreachable` の行の扱いになる）（`internal/relay/proxy.go` の `refused` は、その要求を失敗にするだけ）。relay が終了コード 3 で終わるのは、その hub が終わって消えた後の次の要求で、§8 の口 (iii) が起動し直しを断ったとき。`TestRelayNotVerifiedHub`（exec、本物の hub）が、この順を見ている: 1つ目の要求は `-32603` の `hub_error`、hub の lock が空くのを待ってから送った2つ目の要求は `hub_unavailable` で、relay は 3 で終わる。502 を受けた後、hub が終わる前に次の要求が来た場合は、本物の hub では試していない（§12.1 の「試していない窓」）。

## 7.2 印のない、2xx でない応答（R2）

- `net/http` 自身の応答（400、431、501）でも upstream の応答でもありうる。relay は区別しない。
- 本文が `application/json` で、64 KiB 以内で、待っている要求と同じ `id` の JSON-RPC の応答（`error` を持つ）なら、それを素通しで書く（upstream が JSON-RPC の error を 4xx で返した場合。2xx の本文を素通しするのと同じ扱い）。
- それ以外は、本文を捨て、HTTP の status だけを入れた error を作る（§7.4）。upstream の本文（401 の `Unauthorized` など）は写さない。relay が作るものに upstream のバイト列を入れない（§3.2）。
- 通知の POST が 2xx 以外なら、返す相手（`id`）がないので、stderr に1行（method の名前と status）だけを出す。
- **本文を渡す条件と、batch の読み（Q3 の実装で分かった（2026-12-07）。PR #60）:** 印のない 2xx でない応答（4xx も 5xx も。ただし §6.4 の session の 404 を除く。それは本文を読む前に KindLost で終わる）の本文を渡すのは、次の全部を満たすときだけ。`Content-Type` が `application/json` で 64 KiB 以内。本文が error の応答だけでできている（1つのオブジェクトか batch で、どの要素も `id` と `error` を持ち、`result` も `method` も持たない。`result` の要素が混ざる batch は丸ごと渡さない）。待っている `id` に1つ以上答える。この POST の `id` への2つ目の error（もう待っていない `id` への error）を含まない。本文の中で、待っている `id` に合う error は hub（upstream）の答えとして扱い、error 1つが待っている `id` を1つ使う。渡すときは書き換えない（§6.1）。この POST のものでない `id` があっても渡す（2xx と同じ）。答えの来なかった `id` は `http_error` を受ける（§7.3 の「`id` ごと」）。別の POST の `id` が混ざったときの扱いは §16 の「M3 への申し送り」の「4xx の batch に、別の POST の `id` が混ざると、その `id` に答えが2回返りうる」。

## 7.3 途中で終わった応答（R6）

- 2xx の応答で、待っている要求への応答（同じ `id` で `result` か `error`）が届く前に本文が終わった（EOF、接続のエラー、上限超え、正しくない JSON）ら、その要求の失敗。error を作る（`data.reason` は `response_incomplete`）。送り直さない（`tools/call` は実行済みでありうる）。
- 応答が届いた後に本文が切れても、何もしない（応答は host に渡っている）。
- batch の要求は、要素ごとの `id` を待ち、届かなかった `id` ごとに error を作る（MCP 2025-06-18 以後は batch を送らない決まり（「The body of the POST request MUST be a single JSON-RPC request, notification, or response」【読んだ: 2025-11-25、Transports】）だが、古い版の host のために扱う）。
- 予告なしの切断（hub の停止、`Drain` の締め切り）も、ここに入る。
- **`id` の比べ方（読み。Q3 の実装で分かった（2026-12-07）。PR #60）:** 待っている `id` と応答の `id` は、値で比べる（文字列は decode した文字、数は値。数は、指数が ±10^9 の範囲なら正規化して比べ、それを超える指数の数は、詰めた綴りで比べる。それ以外の値も詰めた綴り）。relay が作る error の `id` には、host の要求の `id` の値を使う（JSON に書き出し直すので、元のバイトの綴りまでは保たない）。

## 7.4 relay が作る error の形（S12）

```json
{"jsonrpc":"2.0","id":<要求の id。分からなければ null>,"error":{"code":-32603,"message":"mcp-repo-relay: <固定の文>","data":{"source":"mcp-repo-relay","reason":"<下の表>","http_status":<あれば>,"relay_error":"<X-Relay-Error の code。relay が知っている code のときだけ>"}}}
```

| `reason` | いつ |
|---|---|
| `hub_unavailable` | hub につながらない、hub を起動できなかった（§5.7、§8）。中継と `Run` の間の口（`connect`）が失敗し、session がないとき（§14.2 の「Q3 の前の決め 1」） |
| `hub_error` | `X-Relay-Error` のある応答（§7.1） |
| `http_error` | 印のない 2xx でない応答（§7.2）。印のない 2xx で、長さが 0 でなく、`application/json` でも `text/event-stream` でもなく、空の本文の 202 でもないもの（§6.5 の「表の読み」の (1)〜(3)） |
| `response_incomplete` | §7.3 |
| `message_too_large` | 64 MiB を超える行（§6.2。code は `-32600`） |
| `session_lost` | §6.4 の 404。中継と `Run` の間の口（`connect`）が失敗し、session があるとき（§8、§14.2 の「Q3 の前の決め 1」） |
| `parse_error`、`invalid_request` | §6.2（code は `-32700`、`-32600`）。`server/discover` を含む batch の要求も `invalid_request`（§10.2。§14.2 の「Q3 の前の決め 2」） |

- code: relay が作る失敗の既定は `-32603`（Internal error）。MCP が意味を決めた code（`-32002` など）と取り違えないため。例外は、host の行そのものが正しくない場合で、`parse_error` は `-32700`、`invalid_request` と `message_too_large` は `-32600`（上の表）。`server/discover` への答え（`-32601`、`data` なし）は、この形の error ではない（§10.2）。host にとって大事なのは、要求が失敗したことと、`message` の文。
- `message` と `data` に、hub か upstream のバイト列、本文、ヘッダの値、Go の外の package のエラーの文言を入れない（§3.2）。
- 要求ごとに1回だけ作る（その POST で答えの済んだ要求に、relay が追加の error を作らない。hub が同じ `id` の応答を2回送ったとき（同じ POST の SSE を含む）は、どちらも素通しで書くので、host が同じ `id` の応答を2回受けることはありうる。POST をまたいで同じ `id` が混ざった場合も保証しない。§16 の「M3 への申し送り」の「4xx の batch に、別の POST の `id` が混ざると、その `id` に答えが2回返りうる」）。
- **`data.relay_error` の読み（Q3 の実装で分かった（2026-12-07）。PR #60）:** relay が知っている code だけを入れる。知らない code はヘッダの値で、§3.2 が写すなと言うものなので入れない（`reason` は `hub_error` のまま）。`message` は `reason` ごとの固定の文で、どれも `mcp-repo-relay: ` で始まる。

## 7.5 再試行（R4、R7、B4）

- **「書き切った」の判定（決まり）:** `WroteRequest` は、transport が要求を書く試みごとに呼ばれる（`Err` つきでも）【読んだ: go1.26.11 の `request.go` の `(*Request).write` の defer】。transport は、`Err` つきの試みの後に、自動の `GetBody` で送り直しうる（§6.3）。そのため、relay は「書き切った」を **`Err` のない `WroteRequest` を一度でも受けた**ことで判定し、`Err` つきの `WroteRequest` を最終の結果としない。「書き切れなかった」は、`Do` がエラーで戻り、`Err` のない `WroteRequest` を一度も受けていないこと。relay の送り直しは `Do` が戻った後なので、transport の送り直しと重ならない。
- **送り直すのは、upstream に何も届いていないと分かるときだけ、1回だけ:** (1) hub に要求を書き切れなかった（上の判定）。hub は本文を最後まで受け取ってから upstream を呼ぶ（D51）ので、upstream には何も届いていない。(2) `X-Relay-Error: upstream_exited`（§7.1）。どちらも、送り直す前に §8 の形で hub を確かめ直す（hub がいなければ起動し直す。B2 = K1。上限と口 (iii) は §8）。
- それ以外（書き切った後の失敗、502、503 `shutting_down`、`upstream_not_verified`、知らない code、途中で切れた応答）は送り直さない。`upstream_not_verified` は、どの method でも何も届いていないと分かる code だが、§7.1 の理由で送り直さない。hub と upstream の間で transport が送り直した要求が確認で断られた場合は、`upstream_unreachable`（502）で返るので、ここでも送り直さない（§7.1。【(A)。実装にそろえた（2026-12-06）。オーケストレーターの許可】）。`tools/call` に限らず、すべての要求で同じ（relay は method で分けない）。
- **読み（Q3 の実装で分かった（2026-12-07）。PR #60）:** 通知と host からの応答も、要求と同じに送り直す（method で分けない）。送り直しでも (1) か (2) で失敗したら、要求（batch で要求を含むものも）は error を受け（書けなければ `hub_unavailable`、2回目の `upstream_exited` は `hub_error` で、`relay_error` は `upstream_exited`）、要求を含まない行（通知と host からの応答）は stderr に1行（「could not be sent to the hub」）を出し、relay は動き続ける。送り直しの先から session の 404（§6.4）が返れば、ほかと同じに KindLost で終わる。relay が自分で取り消した POST（終わるとき）と、通知の期限（§6.3）が切れた POST は、(1) に当たらず、送り直さない。relay が error で終わる前には、答えのない要求の全部（貯めた、持っている、送っている途中、送り直しのために戻された）が §7.4 の error を受ける（§5.7、§6.4。例外は §16 の「M3 への申し送り」の「起動の失敗のとき、先に読んだ1行に error が返らない」）。hub を確かめ直す `connect` は、同じ hub で失敗したメッセージの間で共有する（それぞれの判定の時点で、session の有無が同じ間だけ。待ち行列を出てからヘッダを読むまでの間の変化は見ない。§14.2 の D8）。
- relay の1回とは別に、transport が自分で送り直すことがある（使い回した接続に1バイトも書けなかったとき。自動の `GetBody`。§6.3）。どちらも「何も届いていない」ときだけなので、合わせても二重の実行にはならない。
- (1) の「書き切れなかった」には、hub が本文を読む前に断って接続を閉じた場合（`EPIPE`）も入る。relay は keep-alive を切らない（§6.3）ので、64 MiB 以下の本文で hub の 503 が `EPIPE` に化けることはない見込み（調査の実測）。64 MiB を超える本文は送らない（§6.2）。
- **idle の接続が閉じる瞬間（B4）は、2つの区間で分けて考える:**
  - **hub と upstream の間（B4 の本体）:** upstream が idle の接続を閉じる瞬間に hub の転送が重なると、hub は 502 `upstream_unreachable` を返す（hub は `GetBody` を立てない。D51）。relay からは「書き切った後の 502」に見え、上の決まりでは送り直さない。決定（B4 = P1）: M2 ではこのまま（error を host に返す）にし、M4 で本物の upstream で起きるかを見る（採らなかった案は §14.4）。Go の `http.Server` の既定（`IdleTimeout` も `ReadTimeout` も 0）なら upstream は idle の接続を閉じない【推測。記憶による。このメモの作業では `net/http` を読み直していない。github-mcp-server が何を設定しているかも確かめていない】ので、github-mcp-server では起きない見込み【推測】。M4 で、github-mcp-server の HTTP server の idle timeout を、ソースか実測で確かめる（§16）。
  - **relay と hub の間:** hub は idle の接続を自分からは閉じない（§6.3）ので、起きるのは hub が止まる瞬間だけ。1バイトも書けなかった要求は transport が自動の `GetBody` で送り直す。B4 の判断には入らない。
