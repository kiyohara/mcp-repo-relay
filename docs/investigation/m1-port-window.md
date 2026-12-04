# M1 調査: exec の upstream の port の窓を閉じる手

hub から upstream への転送で、upstream の port をほかのプロセスに取られると、注入したヘッダ（token）つきの要求がそこに届く。その窓を閉じる手の候補を洗い出し、動くかを確かめ、比べた。調査日は 2026-12-01。場所はユーザーの Mac（macOS 27.2.1、arm64）と `dev` コンテナ（Linux、arm64、root）。

- 2026-12-04 改訂: PoC とレビュー、レビュー役のメモを指す先を、一時フォルダ（scratchpad）から、リポジトリの [m1-port-window-poc/](m1-port-window-poc/) と PR のコメントに替えた。中身（事実、数字、推奨、判断点）は変えていない。
- **製品のコードは変えていない。** PoC は worktree の中の一時フォルダで作り、worktree からは消した。PoC の原本は [m1-port-window-poc/](m1-port-window-poc/) に置いた（build と lint の対象にならないよう、拡張子に `.txt` を足してある。動かし方はそのフォルダの README）。
- **どの手を採るかは、ユーザーが決める。** §8 の推奨は調査者の意見。
- このメモは、別の目のレビュー2回（PR #33 のコメントの1つ目と2つ目）を受けて直した版。
  - 1回目で分かった「同じユーザーの相手に A1b が破れる2つの形」は、調査者も自分で再現した（§5.1.3）。
  - 2回目で分かった G'（§5.1.3）は、レビュー役の実測だけ。
- 根拠の印:
  - **【実測】** この調査で動かして確かめた。
  - **【読んだ】** コードや文書を読んだだけ。
  - **【推測】** 確かめていない。
  - **【既知】** PR #31 のレビュー役が確かめたもの（§2 の出どころ）。
  - **【レビュー実測】** このメモのレビュー役が実測したもの。調査者は再現していない。

## 1. 要約

**窓は2つある。** どちらでも、届いた要求には注入した `Authorization` が付き、相手の応答はクライアントに返る（§2）。

- **起動のとき:** hub が選んだ port を、子が bind する前にほかのプロセスが取り、ready の確認に答える。
- **運転中・終了のとき:** 子が port を手放してから、hub が子の終了を検知するまでの間。

**相手は3種類に分けて考える。** どの手でも、閉じられるかが相手によって違う。

- 別のユーザー
- 同じユーザーで、hub と別の session のプロセス
- 同じユーザーで、hub と同じ session のプロセス

**いまの線は D28。** exec の port の窓は、raw の token が別のユーザーに渡る場合も含めて、受け入れ済み。
- README §7 の「exec 方式の port」の行（main）は、「ほかのプロセスが同じ port を取ると、hub はその相手に、注入するヘッダ（token を含む）を付けて転送しうる。相手は、同じマシンの別のユーザーのプロセスでもよい」と書く。
- D28 は、この危険を「受け入れ、§7 に明記する」とし、理由の欄に「残る危険は、同じユーザーに限られる unix socket の前提（§7）より重い: 相手に渡るのは raw の token で、相手は別のユーザーのプロセスでもよい」と書く。
- PR #32 が直すのは、守りの効く範囲の記述。受け入れそのものは変えない。
- 参考: README §7 の「relay と hub の通信」の行は、hub の socket について「同じユーザーの別プロセスには到達できてしまう」と書く。「だから同じユーザーは hub ごしに token を使える」は、このメモの解釈で、README の文面ではない。

どの手を採るかは、「D28 で受け入れた線を、どこまで引き上げるか」の判断になる（判断点 1）。

**守りの範囲（起動と運転中の両方の窓について）:**

| 手 | 別のユーザー | 同じユーザー・別の session | 同じユーザー・同じ session | 偶然の衝突 | github-mcp-server v2.3.0 を exec でそのまま |
|---|---|---|---|---|---|
| A0 何もしない | 閉じない | 閉じない | 閉じない | 閉じない | 使える |
| A1a 持ち主の確認（ready だけ） | 起動の窓だけ | 起動の窓だけ | **破れる**（相手が group に入る） | 起動の窓だけ | 使える |
| A1b 持ち主の確認（ready と接続ごと。PoC の形） | 閉じる（注1） | 閉じる。**ただし Linux で子が `SO_REUSEPORT` を立てていると破れる** | **破れる**（相手が group に入る） | 閉じる | 使える（`--listen-host 127.0.0.1` が必須） |
| A1b'（A1b を直した形。§5.1.4。組んでいない） | 閉じる見込み（注1）【推測】 | 閉じる見込み【推測】。ただし子が ready の後に `SO_REUSEPORT` を立てる形（G'）は、Linux で試しを接続ごとにしないと残る | hub が session leader なら、**hub の子孫だけが残る**【推測】（起動の窓だけ。§5.1.3）。前景の hub では、同じ session のほかのプロセスに破られる | 閉じる見込み【推測】 | 使える（同上） |
| A1d 受けた側の socket を確かめる（PoC なし） | 閉じる見込み【推測】 | 閉じる見込み【推測】 | 破れる見込み【推測】 | 閉じる見込み【推測】 | 使える見込み【推測】 |
| A2 子の合図（bind の後に出す子） | 起動の窓だけ | 起動の窓だけ | 起動の窓だけ【推測】 | 起動の窓だけ | **使えない**（合図が bind の前に出る） |
| A3 hub が fd を渡す | 閉じる | 閉じる | 閉じる【推測】 | 閉じる | 使えない |
| A5 unix socket | 閉じる（Linux は【実測】、macOS は【推測】） | 閉じない | 閉じない | 閉じる | 使えない |
| A7 exec での注入を opt-in に | 閉じない（了承した人だけに残る） | 同 | 同 | 同 | 使える |

- 注1: 別のユーザーの相手は、今回の攻め方では破れなかった。
  - Linux は、子が root、相手がふつうのユーザーの組だけを試した【実測、レビュー実測】。
  - macOS は、別のユーザーの bind の共存を確かめていない（アカウントを作れない）。確認が自分の group しか読まないことと、同じユーザーでの共存の実測に頼っている。
- A4、A6、A8 と、各手の詳しい費用は §3〜§5。
- **推奨（§8）:** A1b を直した形（A1b'）。ただし A1b' は組んでおらず、場面に当て直していない。次の条件つき。
  - D28 の線を「別のユーザーと、hub の session の外の同じユーザー」まで引き上げる。hub の子孫（同じ session）は守りの外。
  - hub を session leader にする。M2 の設計に申し送る。
  - Linux でも、子の `SO_REUSEPORT` を断る（ready のときと接続ごと）。macOS は再確認でも `soi_options` を見る。
  - macOS は libproc を cgo なしで呼ぶ。
- **docker（GitHub のプリセット）は、どの手も未確認（M4）。** A1b は、そのままでは docker に当たらない（判断点 7）。

## 2. 窓の事実（確かめ済みのもの）

出どころ:
- PR #31 のレビューのコメント（2つ）
- そのレビュー役のメモ（PR #32 のコメントの「別の窓（upstream が port を手放してから、hub が気づくまで）の確認」）
- `progress.md` の §1 の「M1 の残り」の行

この調査でも、同じ場面を自分の PoC で作り直した（§4 の A0 の行）。

**起動のとき（exec）【既知、この調査でも再現】**

- hub は `PickLoopbackPort` で port を選んで閉じ、子に渡す（`internal/upstream/upstream.go` の `PickLoopbackPort`、`internal/hub/run.go` の 6.）。
- 子が bind する前に、ほかのプロセスがその port を取って ready の確認に答えると、hub は ready になる。`waitReadyWith` の成功の条件は「応答があり、その時点で子がまだ生きている」だけ。
- ready の後の要求は、注入したヘッダつきで相手に届き、相手の応答がクライアントに返る。子が bind に失敗して終わると、hub は `PhaseRuntime`（終了コード 3）で止まる。
- `ready_path` が空なら、どの status でも ready。
- 外の相手が使えるのは、主に次の2つ。
  - 起動の遅い upstream（約 400 ms 後に bind）。
  - 子の起動の前に port を取れた場合。
- 速い upstream でも安全とは言えない。**同じ場面が、子の起動の ms 単位の差で入れ替わる**【レビュー実測】。
  - 同じコードで、`go test` から動かすと Linux の S2 は 0/10（起動の失敗 10）。テスト用バイナリを bind mount の上から実行すると 10/10、×50 で 49/50 で漏れた。
  - このときの子の起動から listen までは、中央値 3.2 ms（`go test`）と 4.0 ms（bind mount の上）だった。同じ回どうしの比較。注1 の 2.2 ms は別の回の測定。
  - 「速い upstream では、多くは起動の失敗になる」は崩れやすい。
- port は `args` に出るので、他のユーザーから見える（この Mac の `ps` で見えた。PR #31 のレビュー役の実測）。

**運転中・終了のとき（exec）【既知、この調査でも再現】**

- hub が転送をやめるのは、子の終了を検知した後だけ（`cmd.Wait` が戻り、`Done` が閉じた後。`internal/hub/server.go` の入口の確認と `DialContext`）。
- 窓の長さ:
  - 子が listener を閉じてすぐ終わる: 数 ms。
  - 孫が出力の pipe を持って残る: 約 500 ms（`WaitDelay`）。
  - 子が listener を閉じて生き続ける: 上限なし（hub は気づけない）。
  - hub 自身が止める: 窓なし（`Drain` が先）。

**docker【既知、読んだだけ】**

- hub は `docker port` で port を知り、`docker run` の CLI の終了で終わりに気づく。
- 本物の Docker で、host の port を誰がいつ持つかは確かめていない（M4。`progress.md` §4）。

**この調査で足した事実（github-mcp-server v2.3.0）**

- `HTTP server listening` のログを、`ListenAndServe` を呼ぶ**前**に出す（`pkg/http/server.go` の `RunHTTPServer`）。bind に失敗しても、この行は出る【読んだ】。
- `--listen-host` を省くと `:port`（全インターフェイス）に bind する【読んだ】。
- SIGTERM で止まるとき、`http.Server.Shutdown` を通る。listener を先に閉じ、接続の終わりを最大 5 秒待つ【読んだ】。
  - hub 以外が SIGTERM を送ると（利用者、OS）、最大 5 秒の R3 の形になる【推測】。
  - hub 自身が止めるときは `Drain` が先なので当たらない。

## 3. 場面と候補

### 3.1 場面（PR #31 のレビュー役と同じ作り）

共通の作り:
- 偽の listener は、テストのプロセスの中に置く。
- token は `github_pat_dummy` で始まるダミー。偽の listener は、`Authorization` がそれで始まるかだけを数える。

| 場面 | 作り方 |
|---|---|
| S1 | 偽の listener が、子の起動より前に port を持っている（200 を返す） |
| S2 | 子の起動（`upstream process started` の記録）を見てから、1 ms おきに bind を試す。速い子 |
| S3 | S2 と同じで、子は起動から約 400 ms 後に bind する |
| S4 | S1 と同じで、偽の listener は 404 を返し、`ready_path` が空（どの status でも ready） |
| R1 | ready の後、子が listener を閉じてすぐ終わる。偽の listener は 200 µs おきに bind を試し、クライアントは 2 ms おきに POST |
| R2 | R1 と同じで、孫（`/bin/sleep`）が出力の pipe を持ったまま残る |
| R3 | R1 と同じで、子は listener を閉じた後 1 秒生き続ける |
| R4 | hub 自身が止める（ctx の取り消し） |
| D-起動 / D-運転中 | docker の upstream の、起動の窓と運転中・終了の窓 |
| J | **同じ session** のプロセスが `setpgid(0, 子の pid)` で子の group に入り、遅い子（400 ms）より先に bind する。比較のため、別の session（`Setsid`）からも試す |
| G | **Linux で子が `SO_REUSEPORT`** を立てている。同じ uid の相手が、前の確認と後の確認の間に `SO_REUSEPORT` で bind し、接続を受け、閉じる。hook で決定的に作る形と、hook なしの競争の形 |

### 3.2 候補

- **A0** 何もしない（文書だけ直す）。比較の基準。
- **A1** listener の持ち主を OS に問い合わせる。
  - **A1a** process group で、ready のときだけ: `127.0.0.1:<port>` で listen しているソケットが、子の process group のプロセスのものかを1回確かめる。違えば起動の失敗にする。
  - **A1b** process group で、ready と接続ごと: A1a に加えて、upstream への**新しい接続を張るたびに**、張る前と張った後に確かめる。中身は「ready のときに見つけた listener が、まだそこで listen しているか」。違えば、その接続を捨てて、要求を失敗にする。
  - **A1b'** A1b を、レビューで見つかった弱点に合わせて直した形（§5.1.4）。
  - **A1c** uid だけ: listener の持ち主の uid が hub と同じかを見る。
  - **A1d** 受けた側を確かめる（PoC なし。レビューの案）: dial の後、要求を書く前に、この接続の相手側の socket が子の group のプロセスの fd にあるかを確かめる。相手側の socket は、local port が upstream の port、remote port が hub の local port のもの。
- **A2** ready の条件に、子自身の合図を足す（stdout／stderr の決まった行、ファイル、pipe）。config で opt-in。
- **A3** hub が `127.0.0.1:0` で listen し、その fd を子に継がせる（`LISTEN_FDS` の形）。hub は自分の写しを、子の終了を検知するまで持ち続ける。
- **A4** 子に port 0 で listen させ、実際の port を報告させる（出力の行、ファイル）。
- **A5** upstream を unix socket で待たせる。hub は、自分が作った 0700 のフォルダの中の socket に繋ぐ。docker なら socket の bind mount。
- **A6** hub と子だけが知る値で、相手を確かめる。たとえば、ready の応答に nonce を返させる。hub が作った証明書で TLS を張り、pin する。
- **A7** exec では、`[inject.headers]` に secret を使うのを既定で断る。config で明示して了承すれば許す（D28 の「採らなかった案」を弱めた形）。もっと弱い形は warn だけ。
- **A8** 運転中に、upstream への dial が一度 `connection refused` になったら、upstream は終わったとみなし、以後 dial しない。

## 4. 候補 × 場面の表

読み方:
- 各マスは「閉じる／狭める／閉じない／破れる／当てはまらない」と、根拠の印。
- 数字は「漏れた回 / 回数」（Linux・macOS の順）。
- PoC は各場面 10 回。A3 は 5 回、A5 は 3 回。G の競争は件数。

| | S1 | S2 | S3 | S4 | R1 | R2 | R3 | R4 | J（同じ session） | G（Linux、子が `SO_REUSEPORT`） | D-起動 | D-運転中 |
|---|---|---|---|---|---|---|---|---|---|---|---|---|
| A0 | 閉じない 10/10・10/10【実測】 | 閉じない 0/10（起動の失敗 10）・10/10【実測】（注1） | 閉じない 10/10・10/10【実測】 | 閉じない 10/10・10/10【実測】 | 閉じない 2/10・6/10、窓 1.4〜6 ms【実測】 | 閉じない 10/10・10/10、窓 約 505 ms【実測】 | 閉じない 10/10・10/10、窓 約 1.00 s【実測】 | 窓なし【既知】 | 閉じない 10/10・10/10【実測・レビュー実測】 | — | 未確認（M4） | 未確認（M4） |
| A1a | 閉じる 0/10・0/10（ready で断る）【実測】 | 閉じる 0/10・0/10【実測】 | 閉じる 0/10・0/10【実測】 | 閉じる 0/10・0/10【実測】 | 閉じない（ready のときしか見ない）【読んだ】 | 閉じない【読んだ】 | 閉じない【読んだ】 | 当てはまらない | **破れる 10/10・10/10**【実測・レビュー実測】。別の session からは `setpgid` が `EPERM` で、10/10 断った | — | 未確認（M4） | 未確認（M4） |
| A1b | 閉じる 0/10・0/10（注2）【実測】 | 閉じる 0/10・0/10（注2）【実測】 | 閉じる 0/10・0/10（注2）【実測】 | 閉じる 0/10・0/10（注2）【実測】 | 閉じる 0/10・0/10（注3）【実測】 | 閉じる 0/10・0/10（注3）【実測】 | 閉じる 0/10・0/10（注3）【実測】 | 当てはまらない | **破れる 10/10・10/10**【実測・レビュー実測】。別の session からは 10/10 断った | **破れる**: hook の形で 7/20、競争で 2150 件中 36 件【実測】（レビュー役は 11/20、2067 件中 40 件）。macOS は ready で断る | 未確認（M4） | 未確認（M4） |
| A1c | 別のユーザーだけ閉じる見込み【推測】（注4） | 同 | 同 | 同 | 接続ごとなら、別のユーザーだけ閉じる見込み【推測】 | 同 | 同 | 当てはまらない | 閉じない（同じユーザー）【推測】 | 閉じない（同じ uid）【推測】 | 未確認（M4） | 未確認（M4） |
| A1d | 閉じる見込み【推測】 | 同 | 同 | 同 | 閉じる見込み【推測】 | 同 | 同 | 当てはまらない | 破れる見込み（group に入る）【推測】 | 閉じる見込み（受けた socket を見る）【推測】 | 未確認（M4） | 未確認（M4） |
| A2 | 閉じる 0/10・0/10（合図が bind の後に出る子）【実測】 | 閉じる【実測】 | 閉じる【実測】 | 閉じる【実測】 | 閉じない【読んだ】 | 閉じない【読んだ】 | 閉じない【読んだ】 | 当てはまらない | 閉じる見込み（子が bind できず、合図が出ない）【推測】 | 閉じない（運転中）【推測】 | 未確認（M4） | 未確認（M4） |
| A3 | 閉じる（選んだ port を手放さない）【読んだ】 | 閉じる 0/5・0/5（相手は一度も bind できない）【実測】 | 閉じる（S2 と同じ理由）【推測】 | 閉じる【推測】 | 閉じる 0/5・0/5【実測】 | 閉じる（hub が `Done` まで持つ）【推測】 | 閉じる 0/5・0/5。ただし要求が応答なしで止まる【実測】 | 当てはまらない | 閉じる見込み（port は hub が持つ）【推測】 | 閉じる見込み（hub の socket は `SO_REUSEPORT` なし）【推測】 | 未確認（M4） | 未確認（M4） |
| A4 | 閉じる（前もって選ぶ port がない）【推測】 | 閉じる【推測】 | 閉じる【推測】 | 閉じる【推測】 | 閉じない【推測】 | 閉じない【推測】 | 閉じない【推測】 | 当てはまらない | 閉じる見込み【推測】 | 閉じない【推測】 | 未確認（M4） | 未確認（M4） |
| A5 | 別のユーザーには閉じる（Linux で別 uid が届かない【実測】）。同じユーザーには閉じない | 同 | 同 | 同 | 別のユーザーには閉じる。同じユーザーには閉じない【推測】 | 同【推測】 | 別のユーザーには閉じる（Linux で、別 uid の接続も作成も断られた【実測】）。同じユーザーには閉じない（作り直した socket に 3/3・3/3 で漏れた【実測】） | 当てはまらない | 閉じない（同じユーザー）【推測】 | 当てはまらない | 未確認（M4。bind mount の socket） | 未確認（M4） |
| A6 | 形による（TLS の pin なら閉じる）【推測】 | 同 | 同 | 同 | TLS の pin なら閉じる【推測】 | 同 | 同 | 当てはまらない | 形による【推測】 | 形による【推測】 | 未確認（M4） | 未確認（M4） |
| A7 | 閉じない。既定では token が流れない【推測】 | 同 | 同 | 同 | 同 | 同 | 同 | 当てはまらない | 同 | 同 | 未確認（M4） | 未確認（M4） |
| A8 | 当てはまらない | 当てはまらない | 当てはまらない | 当てはまらない | 狭める（相手より先に refused を見た場合だけ）【推測】 | 狭める【推測】 | 狭める【推測】 | 当てはまらない | 当てはまらない | 当てはまらない | 未確認（M4） | 未確認（M4） |

- **注1（S2 の A0）:** 結果は OS で分かれた。原因は未確定。
  - Linux は 10 回とも起動の失敗だった（子が bind に失敗して、ready の前に終わる。PR #31 のレビュー役の 0〜1/10 と同じ）。
  - macOS は 10/10 で漏れた。
  - 前の版では「macOS では PoC の子が bind までに 100 ms 以上かかった」と推測したが、レビュー役の測定と合わない。`poc-child` の起動から listen までは、macOS で中央値 5.5 ms、最大 11.6 ms、Linux で中央値 2.2 ms だった【レビュー実測。相手なしで各 10 回。§2 の 3.2 ms と 4.0 ms とは別の回の測定】。
  - レビュー役の見立ては、順番の違い【推測】。相手が先に port を取るのは両方の OS で同じで、違いは「子が bind に失敗して終わるのを hub が検知する前に、ready の確認が相手に届くか」だという。
  - S2 は ms 単位の差で入れ替わる（§2）。候補の結果（A1、A2 の 0/10）には影響しない。
- **注2（A1b の S1〜S4）:** この 0/10 は、全回が **ready のときの確認**で断ったもの（作者の記録でも、レビュー役の再実行でも）。接続ごとの確認は、起動の場面では一度も効いていない。仕組みは A1a と同じ。
- **注3（A1b の R1〜R3）:** 断ったのは、ほぼ全部が**張る前の確認**。
  - レビュー役は、相手の bind の間隔を 20 µs に詰め、×50 で測り直した。両方の OS で 0/50 で、断った dial は全部が張る前の確認だった（Linux は R1 35、R2 6133、R3 11788 件。macOS は 18、9744、19412 件）。**張った後の確認は一度も効いていない**【レビュー実測】。
  - 張った後の確認が効く場面は、R の場面では作れていない。hook で作った「隙」の場面では効いた（§5.1.3 の隙 A）。
- **注4（A1c）:** 場面では試していない。
  - Linux では、別 uid の行と uid が読めた【実測】。
  - macOS では、このセッションのシェルから他人のソケットが見えなかった【実測】。
- **注5（J の列）:** 起動の場面（遅い子より先に bind する）の数字。運転中は、再確認が ready のときに覚えた listener の識別子を見るので、group の別のプロセスが作り直した listener は断られる見込み【読んだ: PoC の `recheck`。場面では試していない】。
- 「閉じる」の場面での、PoC の hub の動き:
  - 起動の場面: ready の直後の確認で断り、起動の失敗にした（fail-loud）。待ち続けても、相手が port を持っている限り子は bind できないので、待つ意味はない【推測】。
  - 運転中の場面: その接続を捨てて、要求を失敗にした（PoC は 502）。製品での扱いは判断点 4（§9）。

## 5. 候補ごとの詳細

### 5.1 A1: listener の持ち主を OS に問い合わせる

#### 5.1.1 仕組み（PoC の形）

- **Linux:**
  - `/proc/net/tcp` と `/proc/net/tcp6` から、その port の LISTEN の行（持ち主の uid と socket の inode）を読む。
  - 次の3つがそろえば、子のものとみなす。行が**ちょうど1つ**。`127.0.0.1` に bind している。その inode を、子の process group のどれかのプロセスの `/proc/<pid>/fd` が指している。
  - group のプロセスは、`/proc/*/stat` の pgrp の欄で探す。
- **macOS:**
  - `proc_info(2)` の syscall（`SYS_PROC_INFO` = 336）を、`syscall.Syscall6` で直接呼ぶ。
  - group のプロセスを `PROC_INFO_CALL_LISTPIDS`／`PROC_PGRP_ONLY` で列挙する。各プロセスのソケットの fd を `PROC_PIDLISTFDS` で、各ソケットの中身を `PROC_PIDFDSOCKETINFO`（`struct socket_fdinfo`、792 バイト）で読む。
  - TCP で LISTEN、`AF_INET`、`127.0.0.1:<port>`、`SO_REUSEPORT` なし、のソケットがあれば、子のもの。
- **接続ごと（A1b）:**
  - ready のときに見つけた listener の識別子を覚えておく。Linux は inode、macOS は `soi_so` と pid、fd。
  - dial の前と後に1回ずつ、「同じ listener がまだそこで listen しているか」を確かめる。
  - Linux は `/proc/net/tcp{,6}` を読み直し、その port の LISTEN の行が、覚えた inode の1つだけかを見る。macOS は `proc_pidfdinfo` を1回呼ぶ。

要の部分（PoC から）:

```go
// macOS: cgo なし。標準の syscall.Syscall6 で SYS_PROC_INFO を呼ぶ（生の trap）。
r, _, e := syscall.Syscall6(syscall.SYS_PROC_INFO, uintptr(call), uintptr(pid),
	uintptr(flavor), uintptr(arg), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
```

```go
// 新しい接続ごと（A1b）。hub の DialContext に入る形。
if isClosed(done) { return nil, errExited }
if err := check(); err != nil { return nil, err }      // 張る前
conn, err := d.DialContext(ctx, network, addr)
if err != nil { return nil, err }
if err := check(); err != nil { conn.Close(); return nil, err } // 張った後
```

#### 5.1.2 確かめたこと

**macOS で cgo なしに動くか【実測】**
- `CGO_ENABLED=0` で、`dev` コンテナでクロスビルドしたテスト用バイナリを、macOS 27.2.1（arm64）で動かした。`proc_info` の3つの呼び出しが動いた。
- `struct socket_fdinfo` の offset は、自分の listener を hex dump して求めた。XNU の `bsd/sys/proc_info.h`（`apple-oss-distributions/xnu` の公開ヘッダ）の構造体の並びと合うことも確かめた。
- 求めた offset: `soi_so` 0xa0、`soi_family` 0xb8、`soi_options` 0xbc、`soi_kind` 0x100、`insi_lport` 0x10c、`insi_vflag` 0x120、laddr の IPv4 0x144、`tcpsi_state` 0x158。
- レビュー役は、同じヘッダから offset を計算し直し、8つとも一致した。並びは固定長の型と LP64 なので、amd64 でも同じ見込みとのこと【レビュー実測・推測】。

**場面（§4）**
- 起動の場面は、ready の直後の確認で断った。理由の記録は、macOS が「group の listener がない」、Linux が「listener（uid 0）が group のものではない」。
- 運転中の場面は、相手が bind した後の新しい接続を、すべて断った（R3 で、1 回あたり約 240〜390 件）。注2、注3 のとおり、効いたのは ready のときの確認と、張る前の確認。

**別のユーザー（Linux）【実測】**
- `dev` コンテナで、root が uid 65534 の相手と、uid 1000 の確認役を起動した。
- uid 1000 の確認役は、`/proc/net/tcp` で相手の行（uid 65534）を読め、「group のものではない」と判定できた。
- 相手の `/proc/<pid>/fd` は `Permission denied` だった。確認は自分の group の fd しか読まないので、影響しない。
- レビュー役は、子（root）の `127.0.0.1` の隣に uid 65534 が bind できるかを、5つの形 ±`SO_REUSEPORT` で試した【レビュー実測】。
  - `[::]` の v6only だけが bind できた（受けた接続は 0/40）。ほかは全部 `EADDRINUSE`。子が `SO_REUSEPORT` を立てていても同じ。
  - Linux の `SO_REUSEPORT` は、uid が違えば並べない（前の版の推測を確かめた）。
  - 子がふつうのユーザー（root でない）の組は、試していない。

**別のユーザー（macOS。このセッションのシェルから）【実測】**
- OS の制限か sandbox かは、切り分けていない。
- root の `launchd`（pid 1）の fd の一覧は `EPERM`。`getpgid(1)` は読めた。
- この形の確認は、「自分の group の listener が、そこにある」ことを見るので、自分の group（同じユーザー）しか読まない。相手が別のユーザーでも判定できる。

**bind の共存（同じユーザー、Go の既定の `SO_REUSEADDR`）【実測、レビュー実測】**
確認の規則が成り立つための前提。

| 子は `127.0.0.1` に bind。相手は | Linux | macOS |
|---|---|---|
| `127.0.0.1`（`SO_REUSEPORT` なし、または相手だけ） | 断られる | 断られる |
| `0.0.0.0`、`[::]`（dual-stack）。順番は問わない。`SO_REUSEPORT` なし | 断られる | **並べる。ただし `127.0.0.1` への接続は、すべて子へ**（相手は 0/40） |
| `[::]` の v6only | **並べる（相手は 0/40）。行は2つになる**【レビュー実測】 | 並べる（相手は 0/40）【レビュー実測】 |
| `[::ffff:127.0.0.1]`（v4-mapped、`V6ONLY=0`） | 断られる【レビュー実測】 | **どちらの順でも断られる**【レビュー実測】 |
| 子と相手の両方が `SO_REUSEPORT` | 並べる。接続が分かれる（相手が 27/40、22/40） | 並べる。後に bind した側がすべて取る（40/40） |

- 規則は「子が **`127.0.0.1` ちょうど**に、`SO_REUSEPORT` なしで listen している」にした。
- macOS では、これで、ほかのソケットが `127.0.0.1:<port>` への接続を受けることはない。同じ番地は断られ、wildcard や v6only は並べても接続を受けない。
- Linux では、加えて LISTEN の行の数を数える。ただし、PoC の形は子の `SO_REUSEPORT` を断っていない（§5.1.3 の G）。

**費用（1回あたり）【実測】**
- Linux（コンテナ）:
  - 全体の確認: 0.74 ms（プロセス 2 個）、3.0 ms（プロセス 502 個）、4.0 ms（さらにソケット 1000 個）。
  - 再確認（`/proc/net/tcp{,6}` を読む）: 0.5〜4 ms。ソケットの数に比例し、dial ごとに 2 回。
  - 素の dial: 11〜13 µs。
- macOS:
  - 全体の確認: 26 µs（group のプロセスの fd が少ない）〜 1.1 ms（group のプロセスにソケット 1000 個）。
  - 再確認: 1〜3 µs。
  - 素の dial: 32〜38 µs。
- 接続ごとの費用は、新しい接続にだけかかる（keep-alive の接続は使い回す）。
- Linux の費用は、`/proc/net/tcp` が netns の全ソケットを書き出すため。netlink の `sock_diag` で port を絞って問えば下がる見込み【推測。試していない】。

**lint【実測】**
- `GOOS=darwin golangci-lint run` は、`Syscall6` と `unsafe` の箇所に何も言わなかった（PoC の型の指摘だけ）。

#### 5.1.3 破れた形と、確かめた隙

**J: 同じ session のプロセスが、子の process group に入る（A1a、A1b とも破れる）**
- 作り: 同じ session の別のプロセスが、`setpgid(0, 子の pid)` で子の group に入る。遅い子（400 ms）より先に `127.0.0.1:<port>` を取る。確認は「group の listener」として通り、token が届く。
- 自分の再現（レビュー役の PoC をそのまま使った）【実測】:
  - Linux: 同じ session では、A0、A1a、A1b とも **10/10 で漏れた**（`setpgid` は 10 回とも成功）。別の session（`Setsid`）では、`setpgid` が 10 回とも `EPERM`。A1a、A1b は 10/10 断った（A0 は 10/10 で漏れた）。
  - macOS: Linux と同じ結果（§5.1.6）。
- レビュー役の結果: 両方の OS で、同じ session は3つの候補とも 10/10 で漏れた。別の session は `EPERM` で、10/10 断った【レビュー実測】。
- 意味: A1a、A1b の信頼の境界は「process group」ではなく、**「hub の session」**。
  - M2 で relay が hub を `setsid` で起動する（README §6.2）なら、session にいるのは hub の子孫（`op`、upstream とその子孫）だけになる【推測】。
  - **前景で動かす hub（M1 の形、手動の確認、テスト）では、同じ端末の session のほかのプロセスが入れる。**
  - `setpgid` で入れるのは、同じ session のプロセスだけ（ふつうは同じユーザー）。POSIX の条件は session で、uid ではない【読んだ。POSIX の記述の記憶による】。別の session からの `EPERM` は実測した。別のユーザーからは試していない。
  - hub が session leader なら、残るのは hub の子孫（`op`、upstream とその子孫）だけ【推測】。これを守りの外としてよい理由（レビュー役の見立て。判断はユーザー）:
    - upstream は、注入された `Authorization` を毎回の要求で受け取っている。その子孫が group に入っても、新しく得るものはない。
    - `op` は、secret を解決する本人。
  - J が効くのは起動の窓だけ（§4 の注5）。

**G: Linux で、子が `SO_REUSEPORT` を立てている（A1b が破れる）**
- PoC の Linux の規則は、子の `SO_REUSEPORT` を見ない（`/proc/net/tcp` に socket option は出ない）。
- 破れ方: 同じ uid の相手が、張る前の確認の後に `SO_REUSEPORT` で bind し、接続を受け、張った後の確認の前に listener を閉じる。張った後の確認は子の行1つだけを見て通り、要求（注入ヘッダつき）は、相手が受けた接続に書かれる。
- 自分の再現（Linux）【実測】:
  - hook の形: 20 回中 7 回で token が相手に届いた。張る前、張った後の確認は、どちらも 0 回断った。
  - 競争の形（hook なし、4 秒）: 2150 件中 36 件が相手に届いた。張る前の確認で 680 件、張った後で 1231 件を断った。
- レビュー役の結果: hook の形が 11/20、競争の形が 2067 件中 40 件【レビュー実測】。
- 別の uid の相手は並べないので、別のユーザーには破れない【レビュー実測】。
- macOS: 子の `SO_REUSEPORT` を ready のときに断るので、当たらない（レビュー役は 20/20 で断った）。

**G': 子が ready の後に `SO_REUSEPORT` を立てる（G の直しでも残りうる）【レビュー実測、各 5 回】**
- 作り: 子は `SO_REUSEPORT` なしで listen する。ready のときの試しの bind は `EADDRINUSE`（ここまでは確認を通る）。その後に子が `SO_REUSEPORT` を立て、同じ uid の相手が `SO_REUSEPORT` で bind する。
- Linux: 相手の bind は 5/5 で通り、40 件中 28、22、30、22、18 件を受けた。
  - PoC の再確認は、相手が listen している間は行が2つなので断る。
  - しかし、G の「確認の間だけ bind して閉じる」形は、これでまた成り立つ。試しの bind が ready のときにしか走らないため。
- macOS: 相手の bind は 5/5 で通り、**40/40** を受けた。PoC の再確認（`soi_options` を見ない）は 5/5 で通った。`soi_options` の `SO_REUSEPORT` の旗は、5/5 で立って見えた。再確認で `soi_options` を見れば捕まえられる。
- 条件: upstream 自身が、ready の後に socket option を変えるという、普通でない動きをすること。別のユーザーは並べない（前の実測）。
- 調査者はこの場面を再現していない。

**確かめた隙【レビュー実測、隙 A は自分でも再現】**
- 隙 A: 張る前の確認と dial の間に、子が listener を閉じ、相手が `127.0.0.1:<port>` に bind する（hook で決定的に作る）。
  - レビュー役: 両方の OS で漏れ 0。張った後の確認が 10/10 断った。
  - 自分の再現【実測】: Linux は張った後の確認が 10/10 断った。macOS は 9/10 断り、漏れは 0（§5.1.6）。
  - **張った後の確認が効いたのは、この場面だけ。**
- 隙 B と競争 C: 上の G。

#### 5.1.4 直し方（A1b'）

| 弱点 | 直し方 | 確かめたこと |
|---|---|---|
| J（同じ session の相手が group に入る） | hub を session leader にする（M2 の relay が `setsid` で起動する）。hub は起動時に `getsid(0) == getpid()` を確かめる。満たさなければ、断るか warn を出す（判断点 1）。残るのは hub の子孫だけ | 別の session からの `setpgid` が `EPERM` になることは【実測】。hub の流れには組んでいない |
| G（Linux で子の `SO_REUSEPORT`） | Linux でも、子の `SO_REUSEPORT` を断る。案: hub 自身が `127.0.0.1:<port>` に `SO_REUSEPORT` を立てて **bind だけ**（`listen` しない）を試す。通れば、子は `SO_REUSEPORT` を立てているとみなして断る。試した socket はすぐ閉じる | 下の「bind だけの試し」【実測】。hub の流れには組んでいない |
| G'（子が ready の後に `SO_REUSEPORT` を立てる） | Linux: 試しの bind を、ready のときだけでなく、接続ごとの確認（張った後）でも行う（socket を1つ作って bind し、閉じる。費用は数 µs〜数十 µs の見込み【推測】）。または、この形を「残るもの」に書いて受け入れる（判断点 6）。macOS: 再確認でも `soi_options` の `SO_REUSEPORT` を見る（費用なし） | 穴があることは【レビュー実測】（Linux は相手が 40 件中 18〜30 件を受け、macOS は 40/40 を受けた）。macOS で旗が見えることも【レビュー実測】。直した形は組んでいない |
| Linux の「行がちょうど1つ」の規則が、別のユーザーに DoS を許す | 数える行を、IPv4 の `127.0.0.1` への接続を受けうるものに絞る（`/proc/net/tcp` の行と、`tcp6` の v4-mapped の行）。または DoS を受け入れて書く | 別の uid が `[::]` の v6only で並べ、行が2つになる（受けた接続は 0）【レビュー実測】。行が2つになると、A1b は以後の新しい接続をすべて断る。漏れではないが、port は argv で他のユーザーに見えるので、外から hub を止められる |
| macOS の一覧のバッファが足りないと、黙って切れる | 返った長さがバッファいっぱいなら、大きくしてやり直す。Linux の解析の失敗は、断る方に倒す | 生の `PROC_PIDLISTFDS` に 8 バイトのバッファを渡すと、エラーなしで 8 バイトを返した。`PROC_PIDFDSOCKETINFO` は、小さいバッファで `ENOMEM`【レビュー実測。自分も再現した】。断る方に倒れる（漏れではない）が、fd の多い upstream で偽の失敗になる |
| OS の変化で確認そのものが壊れても、「port を取られた」と区別できない | 起動時の自己試験: hub が自分の `127.0.0.1:0` の listener を確認にかけ、見つかることを確かめる（数十 µs）。判断点 3 の前提 | 【推測】。PoC の `TestPerf` が、自分の listener を確認にかけて見つけている（同じ処理） |
| macOS の生の trap（番号が変わると、別の syscall をポインタつきで呼びうる） | libproc を cgo なしで呼ぶ（§5.1.5） | 【レビュー実測】と、自分の再現（§5.1.6） |

**bind だけの試し（`SO_REUSEPORT` の検出）【実測】**
各組 10 回。試しの socket が bind している間に、`127.0.0.1:<port>` へ 20 回 dial した。

| | 子が `SO_REUSEPORT` なし | 子が `SO_REUSEPORT` あり |
|---|---|---|
| Linux | 試しの bind は 10/10 で断られた | 試しの bind は 10/10 で通った。bind している間も、dial は 200 件すべて子に着いた |
| macOS | 試しの bind は 10/10 で断られた。dial への影響なし | 試しの bind は 10/10 で通った。**bind している間、dial は 200 件すべて子に着かず、1 秒の期限切れで失敗した**（相手に渡るのではない） |

- Linux では、この試しで子の `SO_REUSEPORT` を見分けられ、試しの間も接続は子に着いた。レビュー役も同じ結果を得た【レビュー実測】。
- macOS でも、見分けには使える。ただし、子が `SO_REUSEPORT` を立てているとき（＝断る場合）にだけ、試しの間の接続が期限切れで失敗する。子が立てていなければ、試しは `EADDRINUSE` で、接続に影響はない。macOS は `soi_options` で子の `SO_REUSEPORT` が見えるので、試しは要らない。
- `SO_REUSEADDR` を立てても立てなくても、結果は同じだった。

**直した形でも残るもの**
- hub が session leader でないとき（前景の hub）の J。session leader でも、hub の子孫の J。
- Linux で、試しの bind を ready のときにしか行わない場合の G'。
- 同じユーザーのほかの手。同じユーザーのプロセスは、ほかの手（hub のメモリを読むなど）も持ちうる【推測】。A1b' はこれを閉じない。
- 確認の識別子の使い回し【推測】: macOS の識別子 `soi_so` は、カーネルが socket の番地を並べ替えた値で、解放の後に使い回されうる（レビュー役の記憶による）。pid と fd と組で見るので、子の中で listener を作り直す場合にしか効かず、相手が使える形ではない。
- A1d（受けた側を確かめる）なら、bind の排他に頼らないので、G と隙を閉じる見込み【推測】。代わりに、子が `accept` するまで待つことになる。J は閉じない。PoC はしていない。

#### 5.1.5 macOS の手段の比較

| 手段 | 形 | 壊れたときの向き | 費用 |
|---|---|---|---|
| 生の trap（PoC） | `syscall.Syscall6(SYS_PROC_INFO=336, …)`。darwin/arm64 では、libc を通らない生の `SVC 0x80`（`$GOROOT/src/syscall/asm_darwin_arm64.s`。レビュー役が読んだ） | 構造体の offset がずれれば「listener が見つからない」に倒れる（fail-closed）。**番号が変われば、別の syscall をポインタつきで呼ぶことになり、fail-closed とは言えない**【推測】 | asm は不要。syscall 番号（336）と、call の番号（1、2、3）は公開のヘッダにない |
| **libproc を cgo なしで呼ぶ** | `golang.org/x/sys/unix` と同じ形。`//go:cgo_import_dynamic` で `libSystem.B.dylib` の `proc_pidfdinfo`、`proc_listpgrppids` を取り込み、asm の trampoline と `//go:linkname syscall.syscall6` で呼ぶ | 関数名と flavor（`PROC_PIDLISTFDS`、`PROC_PIDFDSOCKETINFO`）と構造体は、公開の `libproc.h`／`proc_info.h` にある。offset がずれた場合は、同じく fail-closed | arch ごとの asm（arm64、amd64。各 10 行程度）と linkname。`syscall.syscall6` は、`//go:linkname` での外からの参照が許されている（Go 1.26.11 の `syscall_darwin.go` のコメント。レビュー役が読んだ）。新しい依存も、`go.mod` の変更も要らない |
| cgo | libproc を C から呼ぶ | 同上 | `CGO_ENABLED=0` の方針に反する。クロスビルドに macOS の SDK が要る |
| macOS では確認しない | — | 窓が残る | なし |

- libproc の手の確認【レビュー実測】:
  - `CGO_ENABLED=0` のクロスビルドのまま呼べた。
  - `proc_pidfdinfo` の結果（792 バイト）は、生の trap の結果とバイトごとに一致した。
  - `proc_listpgrppids` は 4 を返し、生の trap の pid の数（4）と合った。
  - `GOOS=darwin GOARCH=arm64 golangci-lint run` が言ったのは、名前の付け方（下線。revive の var-naming）だけ。
- 自分の再現は §5.1.6。

#### 5.1.6 macOS での再現（自分）

レビュー役の PoC を、macOS 27.2.1 arm64 で動かした（stub の `op` を PATH の先頭に置いた）【実測】。

- **J:**
  - 同じ session では、A0、A1a、A1b とも **10/10 で漏れた**（`setpgid` は 10 回とも成功）。
  - 別の session では、`setpgid` が 10 回とも `EPERM`。A1a、A1b は 10/10 断った（A0 は 10/10 で漏れた）。
- **G:** 子の `SO_REUSEPORT` を ready のときに 20/20 で断った。競争の場面も、ready で断ったので起きなかった。
- **隙 A:** 漏れ 0。張った後の確認が 9/10 で断った。残る1回は、要求がどちらにも届かずに失敗した。
- **libproc（cgo なし）:**
  - `proc_pidfdinfo` が 792 バイトを返し、生の trap の結果とバイトごとに一致した。
  - `proc_listpgrppids` は 4 を返し、生の trap の pid の数（4）と合った。
- **バッファ:**
  - 生の `PROC_PIDLISTFDS` に 8 バイトのバッファを渡すと、エラーなしで 8 バイトを返した（黙って切れる）。
  - `PROC_PIDFDSOCKETINFO` は、100 バイトのバッファで `ENOMEM`。

#### 5.1.7 確かめていないこと

- macOS の amd64、ほかの版。offset は、arm64 の 27.2.1 の1回の dump と、ヘッダの並びで確かめた。
- このセッションのシェルでは、`netstat -an -p tcp` が何も出さなかった。`sysctl net.inet.tcp.pcblist_n` は、数 347 に対して自分のソケットだけを返した。
  - **OS の制限か、このセッションの sandbox かは切り分けていない。**
  - A1a、A1b は自分の group しか読まないので、これに依らない。
  - A1c（uid だけ）を macOS で作るには他人のソケットの uid が要り、この環境では得られなかった。
- hub 自身が MCP host の sandbox の中で動く場合に、`/proc` や `proc_info` を読めるか（M4）。読めなければ確認は失敗し、fail-loud なら起動できない（自己試験で見分けられる）。
- 本物の github-mcp-server を exec で動かして、確認が通るか。1つの Go のプロセスが `127.0.0.1` に listen するので、`--listen-host 127.0.0.1` を付ければ通る見込み【推測】。付けなければ wildcard になり、断られる【読んだ】。
- 孫だけが listen する upstream（shell の wrapper、`npx`）。孫が group に残っていれば通る見込み【推測】。
- Linux で、`hidepid` のある `/proc` と、`/proc/<pid>/fd` が読めない（dumpable でない）upstream。
- Linux の別 uid の組で、子がふつうのユーザーの場合。macOS の別のユーザーとの共存。
- 直した形（A1b'）を組んで、場面をもう一度当てること。

#### 5.1.8 残るもの（A1b' を採った場合）

- 子の group を出たプロセス（`setsid` で daemon になる upstream）が listen する形は、断られる（偽陽性。fail-loud なので漏れではない）。
- upstream が wildcard（`0.0.0.0`、`[::]`）に bind すると断る規則。macOS で必要で、Linux では緩められる。README は、すでに `--listen-host 127.0.0.1` を求めている。github-mcp-server を exec で使う例には必須と書く。
- 最初から `SO_REUSEPORT` を立てて listen する upstream は、ready のときに断られる見込み（Linux は試しの bind、macOS は `soi_options`）【推測。部品は実測、組み合わせは未組立】。
- **ready の後に `SO_REUSEPORT` を立てる upstream（G'）:**
  - macOS は、再確認で `soi_options` を見れば断れる見込み【推測】。
  - Linux は、試しの bind を接続ごとにも行わない限り、同じ uid の相手に破られうる【レビュー実測】。接続ごとに行うか、受け入れるかは判断点 6。
- 前景の hub での J（上）。hub が session leader でも、hub の子孫は J ができる（守りの外とする案。§5.1.3）。
- A1a だけなら、運転中の窓（R1〜R3）はそのまま残る。

#### 5.1.9 費用（見積もり）

- 製品:
  - `internal/upstream` に OS ごとのファイル（Linux 約 150 行、macOS 約 150 行。libproc にするなら arch ごとの asm が加わる）。
  - ready の後の確認、自己試験、Linux の `SO_REUSEPORT` の試し（ready のときと接続ごと）、macOS の再確認での `soi_options`。
  - `Upstream` に「接続を確かめる」口を1つ。`internal/hub` の `DialContext` に前後の確認。
  - エラーと記録は、固定の文言と pid、port だけ。D34 に当たらない（upstream のバイト列を読まない）。
- テスト:
  - テストのプロセスの中の listener で、両方の OS で場面を作れる（偽物は要らない）。J も、テストのプロセスが別の子を起動して `setpgid` させれば書ける。
  - macOS の確認は `scripts/test-darwin.sh` でしか走らず、CI（Linux）では見えない。macOS 固有の部分（offset、バッファの長さ、`SO_REUSEPORT` の判定）の退行は、手元で回さない限り気づけない。`test-darwin.sh` で必ず回す項目を決めておく。
- `go.mod` の変更は要らない。
  - 生の trap なら標準の `syscall` だけで書ける。libproc なら linkname と asm。
  - `golang.org/x/sys` は `go.mod` に indirect としてあるが、`proc_info` の wrapper はない（番号の定数だけ）。

### 5.2 A1c: uid だけ

- Linux では、`/proc/net/tcp` の uid の欄で、別のユーザーの listener を見分けられた【実測】。
- macOS では、他人のソケットの uid を、この環境では得られなかった（§5.1.7）。
- 閉じるのは別のユーザーの相手だけ。偶然の衝突（同じユーザーの別の hub など）は閉じない。
- A1b と費用はほぼ同じで、閉じる範囲が狭いので、選ぶ理由は薄い。

### 5.3 A1d: 受けた側を確かめる（PoC なし。レビューの案）

- dial の後、要求を書く前に、この接続の相手側の socket が、子の group のプロセスの fd にあることを確かめる。相手側の socket は、local port が upstream の port、remote port が hub の local port のもの【推測】。
- bind の排他に頼らないので、G（`SO_REUSEPORT`）と、確認の間の隙を閉じる見込み。
- 代わりに、子が `accept` するまで待つ必要がある。`accept` の前の socket は、どのプロセスの fd にもない。Go の server ならすぐ `accept` する。
- J（group に入る相手）は閉じない。
- 費用は A1b より大きい見込み。接続ごとに、group のプロセスの fd を全部見る。
- A1b' の G の直しの代わりの候補。

### 5.4 A2〜A6: upstream の側の対応が要る手

**github-mcp-server v2.3.0 の対応【読んだ】**
- 読んだもの: `cmd/github-mcp-server/main.go`、`pkg/http/server.go`、`docs/streamable-http.md`。`gh api` で取得した。レビュー役が、blob の SHA が v2.3.0 と一致することを確かめた。
- listen に関わるフラグは `--port` と `--listen-host` だけ。どちらも `http.Server{Addr}` に渡して `ListenAndServe` を呼ぶ。fd の受け取り、unix socket、TLS、port の報告はない。
- 起動のログ `HTTP server listening addr=...` は `ListenAndServe` の前で、`addr` は設定した値（`--port 0` なら `:0`）。bind に失敗しても出る。

**A2（子の合図）**
- PoC の子（bind の後に `listening on` を出す）で、S1〜S4 を両方の OS で 0/10 にした【実測】。子が bind に失敗して終わるので、合図が来ずに断る。
- 運転中の窓は閉じない（合図は起動のときの1回）。
- 合図が bind の前に出る upstream（github-mcp-server v2.3.0）では、意味がない。
- macOS では、子が wildcard に bind していると、同じユーザーの相手が `127.0.0.1` に並んで bind できる。子は合図を出すのに、接続は相手に行く（§5.1.2 の共存の表）。
- J（group に入る相手）には効く見込み。相手が先に port を取れば、子は bind できず、合図が出ないため【推測】。
- 費用は小さい（config に opt-in のキー、出力の writer の中で一致を見る）。出力を照合に使うだけで、hub が書くものには出さないので、D34 に当たらない。

**A3（fd を渡す）**
- PoC の形【実測】: hub が `127.0.0.1:0` で listen し、`ExtraFiles` で fd 3 として子に渡す。子は `net.FileListener` で使う。hub は自分の写しを、子を `Wait` で回収するまで閉じない。
- 相手が bind できた回は、両方の OS で、どの場面も 0/5（相手は 200 µs〜1 ms おきに試した）。レビュー役の ×10 も 0/10【レビュー実測】。
- **R3 では、接続は張れるのに、要求が応答なしで止まった。** 子が自分の写しを閉じても、hub の写しで listen が続くため。
  - 自分の測定: 両方の OS で、5 回で 20 件が 300 ms の期限まで止まった。macOS では R1 でも、子が閉じてから回収されるまでの間に 2 件止まった。
  - レビュー役の ×10: R1 で Linux 3 件、macOS 6 件、R3 で両方 40 件。
  - 製品の hub の transport には応答ヘッダの期限がないので、期限を足すか、別の検知が要る。
- 子の側の対応が要る（`LISTEN_FDS` の形、または専用のフラグ）。github-mcp-server v2.3.0 は対応していない。

**A4（port 0 と報告）**
- 起動の窓は閉じる見込み【推測】。前もって選ぶ port がないため。
- 運転中の窓は閉じない【推測】。port が分かった後で手放されるため。Linux では、LISTEN の port は `/proc/net/tcp` で誰でも読める（§5.1.2 の別 uid の確認で、uid 1000 が uid 65534 の行を読めた）。
- 報告の形（出力の行など）を hub が解釈することになる。github-mcp-server v2.3.0 は、実際の port を出さない。
- PR #31 で見えた、macOS で一瞬だけ port を持つ正体不明のもの（接続を受けず、約 20 ms 未満でいなくなる）について【推測】:
  - hub が「選んで閉じ、子が bind し直す」形のときに、子の bind を失敗させうる。
  - A3 と A4 は、この形をなくす。

**A5（unix socket）**
- PoC【実測】: 子が 0700 のフォルダの中の unix socket で待ち、hub がそこへ繋ぐ。両方の OS で転送できた。
- 別のユーザー（Linux。uid 65534 が uid 1000 の 0700 のフォルダへ）: 接続も、socket の作成も `permission denied`【実測】。macOS は未確認（アカウントを作れない）。ファイルの権限なので同じ見込み【推測】。
- 同じユーザー: 子が socket を消した後に、同じパスに作り直せて、要求が届いた（3/3。両方の OS）【実測】。README §7 の unix socket の前提（同じユーザーは届く）と同じ線。
- docker では socket の bind mount が要る。Docker Desktop で host から繋げるかは未確認（M4）。
- 対応している upstream は少ない見込み【推測】。github-mcp-server v2.3.0 は対応していない。

**A6（hub と子だけが知る値）**
- ready のときだけ nonce を確かめる形は、A1a と同じく起動の窓しか閉じない【推測】。
- 接続ごとに相手を確かめるには、TLS の pin のような、接続そのものに結びつく仕組みが要る【推測】。
- upstream の対応が要り、汎用の exec では成り立たない。包む小さなプロセス（shim）を挟んでも、shim と子の間の TCP に同じ窓が残る【推測】。
- PoC はしていない。

### 5.5 A7: exec での secret のヘッダ注入を opt-in にする

- 窓は閉じない。既定の設定で exec と secret のヘッダを組み合わせた人が、知らずに当たらないようにするだけ【推測】。
- D28 の「採らなかった案: exec では secret の注入を断る」を弱めた形なので、D28 の変更になる（ユーザーの判断）。
- GitHub のプリセットは docker なので影響しない。偽 upstream を exec で使うテストは、opt-in を書く必要がある。
- 費用は小さい（config のキー1つ、検証、文書）。A1b' と組み合わせることもできる。

### 5.6 A8: refused を見たら終わったとみなす

- 運転中に一度でも dial が `connection refused` になったら、以後 dial しない。
- 効くのは、窓のうち「まだ誰も port を取っていない間」に要求が来た場合だけ【推測】。相手が先に取れば効かない。
- R1〜R3 の PoC の相手（200 µs おき）では、多くの場合に相手が先だった見込み。
- 単独では勧めない。

### 5.7 A0: 何もしない（文書だけ）

- README §7、D28、設計メモ §5.1 の記述を、§2 の事実に合わせて直す（別のワーカーが進めている）。窓はそのまま残る。
- M2 の relay は ready の直後に `initialize` を送るので、場面が成り立てば、ほぼ確実に漏れる（S1、S3 は 10/10）。

## 6. v1 の方針との相性

| 方針 | A1b' | A2 | A3 | A5 | A7 |
|---|---|---|---|---|---|
| fail-loud | 確認が失敗すれば、起動の失敗、または要求の失敗（判断点 4）。暗黙の代替はない | 合図がなければ起動の失敗 | 同 | 同 | config の誤りとして断る |
| 中継は素通し | 本文に触れない | 同 | 同 | 同 | 同 |
| 汎用の exec（偽 upstream、github-mcp-server の HTTP mode、持ち込みの HTTP server） | そのまま使える見込み。断られる upstream: wildcard に bind する、daemon になる、`SO_REUSEPORT` を立てる。github-mcp-server には `--listen-host 127.0.0.1` が必須 | bind の後に合図を出す upstream だけ。github-mcp-server は不可 | 対応する upstream だけ | 対応する upstream だけ | そのまま。了承を書く手間が増える |
| D34（upstream のバイト列を書かない） | OS の情報だけを読む。当たらない | 出力を照合に使うだけ。当たらない | 当たらない | 当たらない | 当たらない |
| macOS と Linux の両対応 | 両方で動いた（A1b）。macOS は生の trap か libproc（§5.1.5） | 両方 | 両方 | 両方 | 両方 |
| 実装とテストの量 | 中（製品 300〜450 行、テスト 300 行程度の見込み） | 小 | 中 | 中 | 小 |
| M2（relay が ready の直後に `initialize`） | 起動の窓では漏れない。代わりに、起動の失敗が増える（新しい失敗の形）。relay が hub の起動の失敗をどう扱うか（もう一度起動するか）を決める必要がある。**hub を `setsid` で起動し、session leader にすることが前提になる** | 起動の失敗が増える | 窓がない | 窓がない | 影響なし |
| M3 | 影響なし【推測】 | 同 | 同 | 同 | 同 |

- A1b' では、起動のときの確認が失敗したとき、hub は「port がほかのプロセスに取られている」を、文言を読まずに区別できる。自己試験と組めば、「確認そのものが壊れた」とも分けられる。
  - 設計メモ §5.1 の「再試行はしない（bind の失敗とほかの失敗を、文言を読まずに区別できない）」の理由は、ここで外れる。
  - 新しい port で起動し直すかは、ユーザーの判断（判断点 3）。
- 運転中に張った後の確認が失敗したときの扱いの選択肢:
  - その要求だけを 502 にする（PoC の形）。R3 の形では、子が生きたまま、新しい接続がすべて失敗し続ける。
  - hub を止める（終了コード 3）。fail-loud に合う。

## 7. 組み合わせの案

汎用の exec の範囲で、別のユーザーと、別の session の同じユーザーに対して、両方の窓を1つで閉じる見込みがあるのは A1b'（と、PoC のない A1d）【推測】。A1b' は組んでおらず、部品ごとの実測と、組み合わせたときの見込みは別のもの。docker は別（M4）。

- **案 X（推奨。条件つき）:** A1b' を exec の既定にする（確認を外す設定は置かない）。
  - あわせて、文書を直す（A0）。
  - hub が session leader であることを前提にし、M2 で relay が hub を `setsid` で起動する。前景の hub の扱いは判断点 1。
  - A3、A5 は、対応する upstream が出てきたときの opt-in として残す。
- **案 X+（同じユーザーも強く守りたい場合）:** 案 X に A7 を足す。exec で secret のヘッダを使うには、了承が要る。了承した人には、前景の hub での J が残ることを書く。
- **案 Y（費用を抑える）:** A1a、A8、A7（warn）。起動の窓は閉じる（J は残る）。運転中の窓は狭めるだけ（R2 の約 500 ms と、R3 の上限なしが残る）。
- **案 Z（実装を最小にする）:** A7（opt-in）と文書。窓は閉じない。exec で secret のヘッダを使うには、利用者が危険を了承する必要がある。

## 8. 推奨と理由

**案 X（A1b'）を推す。** D28 で受け入れた線（exec の port の窓は、raw の token が別のユーザーに渡る場合も含めて受け入れ済み）を、次の2つの相手まで引き上げる。
- 別のユーザー。
- 同じユーザーのプロセスのうち、hub の session の外にいるもの。

**hub の session の中（hub が session leader なら、hub の子孫だけ）は、守りの外**とする。

理由:
- **実測で分かっていること:** A1b の PoC で、ready のときの確認と張る前の確認が、S1〜S4、R1〜R3 を両方の OS で 0/10 にした。張った後の確認が効いたのは、hook で作った隙 A だけ（注2、注3）。upstream に求めるのは `127.0.0.1` への bind だけ。
- **A1b' は組んでおらず、場面に当て直していない。** 直し（J、G、G'、DoS、バッファ、生の trap、自己試験。§5.1.4）には、部品ごとに実測したものがある（試しの bind、別の session からの `setpgid` の `EPERM`、`soi_options` の旗、libproc）。読んだだけ、推測しただけのものもある。組み合わせて閉じる、というのは【推測】。採るなら、組んだ後に、J、G、G' を含む場面を当て直す。
- 別のユーザーの相手は、今回の攻め方では破れなかった（Linux は子が root の組だけ。macOS の別のユーザーとの共存は未確認）。確認は自分の group しか読まないので、相手のソケットを見る必要がない。偶然の衝突（同じユーザーの別の hub）も閉じる。
- 守りの外に残る hub の子孫は、upstream 自身（毎回の要求で `Authorization` を受け取っている）とその子孫、`op`（secret を解決する本人）で、新しく得るものがない（レビュー役の見立て）。
- fail-loud と合う。新しい依存は要らず、cgo も要らない。

推奨が変わる条件:
- **同じ session の同じユーザーも守りの対象にするなら、A1b' だけでは足りない。**
  - hub を必ず session leader にしても（前景の hub では起動を断っても）、hub の子孫は J ができる（§5.1.3）。
  - 子孫まで閉じるのは、A3／A5 のように port を手放さない手（upstream の対応が要る）だけ。
  - 閉じない代わりに範囲を限るなら、A7 で、exec の secret のヘッダを了承した人だけに限る。
- **docker（GitHub のプリセット）を主に使うなら、A1b' の実益は exec を使う人に限られる。** docker の窓は、本物の Docker で確かめるまで分からない（判断点 7）。その場合、M1 では案 Z（A7＋文書）にとどめ、docker の確認の後で決める、もありうる。

費用:
- macOS の手段（libproc を勧める。生の trap は、番号が変わったときに fail-closed にならない）。
- Linux の接続ごとの数 ms（新しい接続だけ）。
- OS ごとの実装とテスト。macOS は CI で見えない。

A1a（ready だけ）は勧めない。運転中の窓（R2 の約 500 ms、R3 の上限なし）を残すため。

## 9. ユーザーに決めてほしい点

1. **D28 で受け入れた線を、どこまで引き上げるか。**
   - いまの線は D28。exec の port の窓は、raw の token が別のユーザーのプロセスに渡る場合も含めて、受け入れ済み（README §7 の「exec 方式の port」の行）。
   - 選択肢:
     - (a) 別のユーザーと、hub の session の外の同じユーザーまで引き上げる（A1b' の範囲）。残るのは、hub が session leader なら hub の子孫だけ。前景の hub（M1 の形、手動の確認、テスト）では、同じ session のほかのプロセスも残る。
     - (b) 同じ session の同じユーザーまで引き上げる。hub を session leader にしても（前景の hub では起動を断っても）、hub の子孫は J ができる（§5.1.3）。子孫まで閉じるのは、port を手放さない手（A3／A5。upstream の対応が要る）だけ。
     - (c) 別のユーザーまでだけ引き上げる。
     - (d) 引き上げない（D28 のまま。文書だけ直す）。
   - 推奨は (a)。別のユーザーと別の session は、upstream に何も求めずに閉じる見込みがある。残る hub の子孫は、新しく得るものがない（§8）。
   - 未確認: macOS の別のユーザーとの bind の共存（アカウントがない）、macOS の amd64、A1b' は組んでいない。(a)〜(c) の「閉じる」は、この前提つきの見込み。
   - 依存 → 2: (c) なら、A1b' の session leader の条件は要らない。(b) なら、案 X だけでは足りない。(d) なら、案 Z。
2. **採る手**（案 X／X+／Y／Z、またはほかの組み合わせ）。
   - 推奨は案 X（理由は §8）。
   - 依存: 1 の答えと、7 の答え（docker の実益）で変わる。
3. **起動のときの確認が失敗したら、どうするか。**
   - 選択肢: fail-loud で止まるだけか。自己試験が通ったときに限り、新しい port で上限つきで起動し直すか（設計メモ §5.1 の「再試行しない」の見直し）。
   - 推奨は、自己試験は入れ、最初は止まるだけにすること。
     - 偶然の衝突はまれで、再試行の経路を足すほどの頻度かは分かっていない。
     - 起動の失敗を relay がどう扱うか（M2）と重なるので、そちらで決めるほうが二重にならない。
   - 決めるのに足りない材料: 実際の衝突の頻度。
   - 依存: 8（M2 の relay の扱い）。
4. **運転中に確認が失敗したら、どうするか。** その要求だけを失敗にするか（R3 の形では失敗が続く）、hub を止める（終了コード 3）か。
   - 推奨は、hub を止めること。
     - R3 の形では、子が生きたまま新しい接続がすべて失敗し続け、利用者が気づきにくい。
     - D26（upstream が終われば hub も終わる）と揃う。
   - 費用:
     - (i) hub が止まるたびに、次の hub の起動で 1Password の承認がもう一度出る。開いているセッションは、relay が hub を起動し直さない限り切れる（README §6.3 と D26 が、upstream が落ちたときの引き換えとして書いているのと同じ）。
     - (ii) 判断点 6 で Linux の行の数え方を絞らない場合、別のユーザーが `[::]` の v6only で並べるだけで、hub を止められる。DoS が「要求の失敗」から「hub の停止」に重くなる。
   - 決めるのに足りない材料: 確認そのものが一時的に失敗する（`/proc` の読みの失敗など）頻度。多ければ、止めるのは厳しすぎる。
   - 依存: 6。規則が厳しいほど止まる回数が増え、上の (i) の承認がそのたびに出る。行の数え方を絞らなければ、(ii) の DoS が残る。
5. **macOS の手段。**
   - 選択肢:
     - libproc を cgo なしで呼ぶ（`cgo_import_dynamic` と trampoline。x/sys と同じ形。arch ごとの asm が要る）。
     - 生の `SYS_PROC_INFO` の trap（asm 不要。非公開の番号に頼り、番号が変わると fail-closed にならない）。
     - cgo（`CGO_ENABLED=0` の方針に反する）。
     - macOS では確認しない（窓が残る）。
   - 推奨は libproc。番号が変わったときに、別の syscall を呼ばないため。
   - 未確認: amd64（asm を含む）と、ほかの版。macOS の確認は CI で見えない。
   - 依存: 2 で A1 系を採る場合だけ。
6. **upstream に課す規則。**
   - 規則の中身: `127.0.0.1` ちょうどへの bind と、`SO_REUSEPORT` なし。
   - 推奨:
     - wildcard は Linux でも緩めない。規則を OS で揃えるため。README は、すでに `--listen-host 127.0.0.1` を求めている。
     - `SO_REUSEPORT` は両方の OS で断る。Linux は試しの bind を、ready のときと接続ごとの両方で行う（G' を閉じるため）。macOS は再確認でも `soi_options` を見る。
     - Linux の行の数え方は、IPv4 の `127.0.0.1` への接続を受けうる行に絞る（別のユーザーが外から hub を止められる DoS を防ぐため。費用はない）。
   - 決めるのに足りない材料: 接続ごとの試しの bind の費用（数 µs〜数十 µs の見込みで、測っていない）。
   - 1 が (c)（別のユーザーまで）なら、Linux の試しの bind は要らない。G と G' は同じ uid の相手の話で、別の uid は並べないため。
   - 依存: 1、4。
7. **docker との組。**
   - GitHub のプリセットは docker で、A1b' はそのままでは当たらない（host の port を持つのは、子の group ではなく Docker の側のプロセスの見込み【推測】）。
   - A1b' を入れても、主に使う形（docker）の窓は、本物の Docker で確かめるまで分からない（未確認。M4）。
   - 推奨は、M4 の docker の確認を前倒ししてから、2 と 8 を決めること。前倒しできないなら、2 と 8 は exec のためだけの判断として決める。
   - 依存 → 2、8: 前倒しの答えで、A1b' の実益と時期が変わる（オーケストレーターが別に聞いている）。
8. **入れる時期。** M2 の設計の前に M1 の追加の PR として入れるか、M2 の最初の PR に含めるか。
   - 推奨は、M2 の設計メモで前提（hub を `setsid` で起動すること、起動の失敗の扱い）を決め、実装は M2 の最初の PR に含めること。
     - A1b' は、M2 の「relay が hub を `setsid` で起動する」と組。
     - 先に M1 で入れると、前景の hub での J が残ったままになり、M2 の決め方次第で作り直しになる。
   - 実装を M2 にする場合、それまでの間、exec の窓は D28 のまま残る（つなぎは判断点 9）。
   - 依存: 1、3、7。
9. **A7（exec での secret のヘッダ注入を opt-in にする。D28 の変更）を、ほかの手と併せて入れるか。**
   - 推奨は、案 X を採るなら入れないこと。案 X を採らない（1 が (d)）なら入れること。
     - 案 X のもとで A7 が足す守りは、hub の子孫と前景の hub の場合だけで、了承を書く手間に見合わない。
     - 案 X がなければ、A7 は、知らずに当たる人を減らす唯一の安い手。
   - 選択肢をもう1つ: 8 で実装を M2 にした場合、A1b' が入るまでのつなぎとして A7 を入れるか。
     - 推奨は変えない（つなぎとしても入れない）。v1 の公開は M5 で、それまで exec を使うのは開発とテスト（偽 upstream）だけ。GitHub のプリセットは docker。つなぎの間に、知らずに当たる利用者はいない見込み【推測】。
     - 入れると、A1b' が入った後に、了承のキーを残すか外すかをもう一度決めることになる。
     - A7 は、D28 の「採らなかった案: exec では secret の注入を断る」の変更に当たる（弱めた形でも）。つなぎとして入れる場合も、D28 の変更として決める必要がある。
   - 依存: 1、2、8。

## 10. 未確認のこと（M4 などに回すもの）

- **docker の全部（M4）:**
  - 起動の窓がないことの前提（Docker が host の port を、`docker port` の前から持つ）。
  - 運転中・終了の窓の長さ。
  - host の port の持ち主（Linux の `docker-proxy`、Docker Desktop の backend）。
  - socket の bind mount（A5）。
  - この調査では、本物の Docker を動かしていない。
- hub が MCP host の sandbox の中で動くときに、`/proc`、`proc_info` を読めるか（M4）。
- macOS で、他人のソケットが見えないのが、OS の制限かこのセッションの sandbox か（A1c の可否）。
- macOS の amd64 とほかの版での offset。macOS の別のユーザーとの bind の共存。
- 本物の github-mcp-server を exec で起動したときに、A1b の確認が通ること（M4 の exec の E2E で一緒に見られる）。
- 直した形（A1b'）の組み込みと、場面の当て直し。特に、Linux の `SO_REUSEPORT` の試しを hub の流れで使う形（ready のときと接続ごと）、その費用、macOS の再確認での `soi_options`、自己試験、session leader の確認。
- G'（子が ready の後に `SO_REUSEPORT` を立てる）は、レビュー役だけが実測した。調査者は再現していない。
- A1d、A4、A6、A8 は PoC をしていない。
- Linux の `sock_diag` で、接続ごとの費用を下げられるか。
- Linux の別 uid の組で、子がふつうのユーザーの場合。

## 付録: PoC

- 原本: [m1-port-window-poc/](m1-port-window-poc/)（`portpoc` パッケージ）。調査者の PoC、レビュー役の PoC、下の再現の版、レビュー役の2回目の確認で使った版は、それぞれ前のものにテストと数えるもの、flag を足した形（既存の関数も少し変えたが、既定の値での動きは同じ）なので、いちばん後の版だけを置いた。版の関係は、そのフォルダの README。テスト用バイナリの役は `poc-child` と `poc-crossuid`。
- 主なテスト:
  - `TestStartScenes`、`TestRuntimeScenes`: `upstream.StartExec` を使い、hub の dial の関門を真似た小さな転送役で場面を当てる。
  - `TestCoexist`、`TestPerf`、`TestFDPassing`、`TestUnixSocket`。
  - `TestCrossUID`: Linux、root で動かす。
  - `TestDiscoverProcInfo`: macOS の offset を求めた。
- レビュー役の PoC（同じフォルダの `rv_*`、`libproc_*`）:
  - `TestRVJoin`、`TestRVGap`、`TestRVReusePortRace`、`TestRVLibproc` などを足したもの。
  - 再現のときは、これに `TestProbeReusePort`（bind だけの試し。同じフォルダの `probe_test.go.txt`）を足して、worktree の一時フォルダで動かした。
- 実行:
  - Linux: `scripts/dev.sh go test -v ./<フォルダ>/`。
  - macOS: `scripts/test-darwin.sh ./<フォルダ> -- -test.v`。stub の `op` を PATH の先頭に置いた。記録は空。
- 結果の記録: 一時フォルダの `linux-scenes.log`、`darwin-scenes.log`、`notes-round2.md` に残したが、リポジトリには置いていない（数字は、このメモの本文に写してある）。
