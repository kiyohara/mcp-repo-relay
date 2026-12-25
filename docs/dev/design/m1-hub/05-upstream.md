# 5. upstream の起動と監視

| | exec | docker |
|---|---|---|
| 起動 | `<絶対パス> <args>`。cwd は `Dir` | `docker run --rm --pull=never --name <n> --label k=v ... -p 127.0.0.1::<port> -e NAME ... <image> <args>`。attached（`-d`、`-i`、`-t` なし）。label と `-e` は名前順 |
| port | `hub.Run` が `PickLoopbackPort` で取り、`${port}` で渡す | Docker が選ぶ。`docker port <n> <port>/tcp` を 100ms おきに呼び、`127.0.0.1:<p>` の1行だけを受け付ける。コンテナができる前は終了コード 1【実測】なので、`ReadyTimeout` まで繰り返す |
| 環境変数 | `Env` がすべて。`hub.Run` は、§2.1 の `env` のうち `PATH`、`HOME`、`TMPDIR`、`USER`、`LANG` と、`[inject.env]` だけを入れる（J7。同じ名前は `[inject.env]` が勝つ）。重ねた後の `PATH` にもう一度 `CleanPath` をかける（D38。§2.1） | §5.2 |
| ready | ready の URL に `GET`。100ms おき、1回 2s、全体で `ReadyTimeout`。子が終わっていたら、その時点で失敗。時間切れのエラーの `last attempt` は、**期限の前に終わった最後の試み**のもの（期限で切れた試みは、それより前の試みのエラーを上書きしない。前の試みがなければ、切れた試みのもの。2026-12-01。下の注） | 同じ（`docker run` が終わっていたら失敗）。接続の EOF と reset は「待って繰り返す」（§2.4） |
| 停止 | group に SIGTERM → `StopGrace` → group に SIGKILL。子が先に終わっていても、group に残りがないことを確かめる | `docker stop -t <秒> <n>`（秒は `StopGrace` の切り上げで、1 以上）→ `docker run` の終了を待つ → **どの経路でも、最後に `docker rm -f <n>`**（終了コード 0 が「いない」の確認。§2.4） |
| 異常終了の検知 | `cmd.Wait` | `docker run` の終了【実測: `docker stop` で、attached の `docker run` はコンテナの終了コードで終わり、`--rm` でコンテナが消える】。125 は docker 自身の失敗【実測: image がない】 |
| ログ | stdout と stderr を `Options.Output` へ | 同じ（コンテナの出力と、docker のエラー） |

- attached にする理由: 1つのプロセスで、終了の検知、終了コード、ログが揃う（`docker wait` と `docker logs -f` が要らない）。
- `--pull=never`（J4）: image がなければ 125 で失敗する【実測】。その前に `CheckDockerImage`（`docker image inspect <image>`。あれば 0、なければ 1。digest 指定でも同じ。daemon に届かない場合も 1【レビューの実測】）で確かめるので、案内は「image が手元にないか、Docker が動いていない。`docker pull <image>` を実行する」になる。
- コンテナ名と label は `hub.Run` が作って `DockerSpec` に入れる。名前は `mcp-repo-relay-<Name>-<乱数8桁の16進>`、label は `mcp-repo-relay.server=<Name>`。`upstream` は名前を作らない（検証はする。下の F の検証の行）。H（PR #21）の実装: 乱数は `crypto/rand` の 4 バイト（D50）。名前は、image の確認（§7 の 4）の前に1回だけ作る。乱数の部分が既存のコンテナと衝突すると（2^-32）、`docker run` は 125 で失敗し、起動の失敗の後片づけの `rm -f <name>` が相手のコンテナを消す。確率から見て受け入れた（PR #21 のレビュー。key の label を足す M2 で思い出す）。
- **`${port}` と、コンテナの側の port（`-p 127.0.0.1::<port>`）は、どちらも `upstream.port`**（D49。H の実装）。hub は `args` を読まない（フラグの名前を知らない。§3.3）ので、`args` に `--port` を書くなら `${port}` で書き、`upstream.port` と揃える。食い違うと、本物の upstream は公開していない port で listen し、ready にならないまま `ready_timeout` で `StageReady` になる見込み（偽物は、起動の時点で終了コード 2 で断り、`StageExited` になる。§5.3）。`StageReady` で失敗したときだけ、hub は固定の案内を足す（D49。§7）。
- `docker port`、`docker stop`、`docker rm`、`docker image inspect` は、1回 10s（`stop` は grace + 10s）の期限で動かす。後始末の中では、さらに後始末の全体の期限（`StopGrace` + 30s。D37。§2.4）の残りで切る。
- **port の待ち（`docker port` の繰り返し）と ready の待ちは、`ReadyTimeout` の1つの予算を分け合う**（F の実装。PR #18。メモの前の版は書いていなかった）。
- **ready の時間切れのエラーは、原因を消さない**（2026-12-01。オーケストレーターの判断。fail-loud の一部）。全体の期限は、試みの途中か、100ms の待ちの途中に来る。前の版は、試みの途中に来たとき、期限で切れた試みのエラー（`timed out`）が、それまでに分かっていた原因（`answered with status 401` など）を上書きしていた。起きる確率は、1回の試みの時間 ÷（100ms + 試みの時間）ほど（CI の回は試みが約 1ms で約 1%、30ms 遅れて答える server では 13〜26%【実測】）で、`ReadyTimeout` を延ばしても下がらない【実測。CI（PR #32 の run 46663876946）で `TestDockerReadyStatus/only_200_is_ready` が1回落ちた原因】。いまは、期限の後に終わった試み（試みの上限は期限の残りなので、期限で切れた試みは期限より前には終わらない）は、ready でない結果なら、期限の前に終わった試みのエラーを上書きしない（`waitReadyWith`）。期限の前に終わった試みがなければ、切れた試みのエラー（`timed out`）になる。
  - 変わらない点: 期限の後に成功した試み（200。`ReadyAnyStatus` なら任意の HTTP 応答）は、前の版と同じく ready になる（成功の判定が期限の判定より前にある）。捨てるのは、期限の後に終わった試みの ready でない結果だけ。
  - 引き換え: 期限の前に終わった古いエラーが、その後の、より先まで進んだ試みより後まで残りうる。たとえば、はじめは listen しておらず（`connection refused`）、期限の近くで接続は受けるが答えない upstream では、エラーは `connection refused` になる（前の版は `timed out`）【PR #34 のレビューの実測: 期限 1s、300ms の後は接続を受けるが答えない listener で、PR は `connection refused`、main は `timed out`】。残りうるのは、upstream の様子が期限の前の min(`ReadyTimeout`, 2s) の内に変わった場合だけ（1回の試みの上限は 2s なので、それより前に始まった、接続できたが答えない試みは、期限の前に `timed out` で終わり、そちらが残る。コードを読んだ）。既定の 30s では最後の 2s だが、下限の `ready_timeout = "1s"` では全体になる。exec では D49 の port の案内が付かないので、「listen していない」「port が違う」と読まれうる。docker では、公開した port の手前の proxy が接続を受けるので、起きにくい見込み（本物の Docker では確かめていない。M4）。
  - 採らなかった変形: 前の試みのエラーを返すときに、「その後の試みが期限で切れた」ことを固定の語で併記する（PR #34 のレビューの推奨 2）。M1 では足さない。M4 で本物の upstream の起動の遅さを見て決める。
  - 同じ形の上書き（期限で切れた試みが前の結果を上書きする）は、`docker port` の待ちと `docker rm -f` の繰り返しにもある（直していない。文言を見るテストもない。StagePort の文言を見るテストを書くときに思い出す）。
  - あわせて、dial の期限切れを `timed out` に分類する: 期限が来たとき、poller の `os.ErrDeadlineExceeded` が `ctx` の終わりより先に返ることがあり、これは `context.DeadlineExceeded` ではないので、前の版は `got no valid HTTP response` と誤って名付けていた【実測。go1.26.11、Linux と macOS】（`readyFailure`）。
  - メッセージの `last attempt` という語は変えていない（exec と docker の両方の文言で、期限の前に終わった最後の試み、という意味になる）。
- `upstream`（F）は、`Name` が空かを見るだけでなく、起動の前に、コンテナの名前の形、image、label のキー、`ContainerEnv` の名前も検証する（PR #18。config の検証と食い違わず、config を通った値がここで落ちることはない）。

## 5.1 exec の port の取り合い（J8）

空きを取ってから upstream が bind するまでに、ほかのプロセスが同じ port を取ると、hub はその相手に、注入したヘッダ（raw の token）を付けて転送しうる。相手は別のユーザーのプロセスでもよい。

**2026-12-01 に、下の「対策」と「残る危険」を訂正した**（PR #31 のレビューとその後の確認での実測。README の D52）。前の版は、「子が生きたまま bind に失敗した場合」だけが残り、終わった後の転送は「子の終了を検知したら転送をやめる」ことで防げる、と読めた。どちらも、守りが効く範囲を実際より広く書いていた。

- 対策（main のコード）: ready の条件に「子が生きていること」を入れる（ready の確認が成功した後にも、子が終わっていないかを見る。`waitReadyWith`）。`UpstreamDone` が閉じた後（子の終了を検知した後）は転送しない（§6.3）。hub 自身が止めるときは、`Drain` の後に upstream を止める（§6.3）。再試行はしない（bind の失敗とほかの失敗を、文言を読まずに区別できない）。
- 残る危険（起動のとき）:
  - 起動の直後の子は、まだ bind を試しておらず、生きている。その間に、ほかのプロセスが port を取って ready の確認に 200 を返すと、hub は ready になる。`ready_path` が空なら、どの status の HTTP 応答でも ready になる（§3.1。`run.go` が `ReadyAnyStatus` を立てる）。
  - その後、子が bind に失敗して普通に終わっても、終了を検知するまでに来た要求は、注入したヘッダつきで相手に届き、相手の応答はそのままクライアントに返る（応答を偽れる）。子が bind に失敗して生き続ければ、届き続ける。
  - 外の相手（子の起動を見てから port を取る相手）にとっては、起動の遅い upstream ほど狙いやすい（相手が bind してから、次の ready の確認（100ms おき）までに、子が bind に失敗しない場合）。ただし、起動の速い upstream なら安全、とは言えない。速い子では、結果が ms の単位の差で入れ替わる（多くが起動の失敗になる条件も、ほとんど届く条件もある）。子の起動の前に port を取る順番は、外の相手には作りにくい（hub は空きを選んだ直後に子を起動する。port を前もって予測できるかは確かめていない）が、偶然の衝突（ほかのプロセスが、たまたま同じ port を先に取る）では起こりうる。
    - 【PR #31 のレビューの実測（Linux と macOS、各 10 回）】子の起動の前に取った場面（テストの hook で作った順番）は 10/10 で届いた。子の起動を見てから 1ms おきに bind を試す場面では、速い子（数 ms で bind する）は 0〜1/10（残りは起動の失敗）、約 400ms 後に bind する子は 10/10。
    - 【調査メモ（`docs/investigation/m1-port-window.md`）のレビューの実測（2026-12-01）】同じ場面（子の起動を見てから 1ms おきに bind。いまの hub と同じ守り）で、Linux では、`go test` から動かすと 0/10（起動の失敗 10）、同じコードのテスト用バイナリを bind mount の上から実行すると 10/10、50 回で 49/50 届いた。子の起動から listen までの中央値は、それぞれ 3.2 ms と 4.0 ms（この差が入れ替わりの原因というのは推測）。macOS では 10/10 届いた（その子の起動から listen までは、相手なしの測定で中央値 5.5 ms、最大 11.6 ms。macOS で届く理由は分かっていない）。
  - `${port}` を `args` に書くと（§3.2 の exec の例の形）、port は引数に出て、他のユーザーから見える。この Mac では、`ps` で他のユーザーの引数が見えた【PR #31 のレビューの実測】。Linux の `/proc/<pid>/cmdline`（`hidepid` がなければ読める）は、読んだだけ。`[inject.env]` だけで渡す形もある（§3.1）が、それで port がほかのユーザーから隠れるとは限らない（listen している間の port については、下の docker の項）。
  - M2 の relay は、hub が ready になった直後に `initialize` を送る見込み（README §4.3）なので、場面が成り立てば、ほぼ確実に当たる（PR #31 のレビューの見立て。ready の直後に1つ送る場面で 10/10）。
- 残る危険（運転中・終了のとき）:
  - upstream が port を手放してから（終わる、または listener を閉じる）、hub がその終了を検知する（`UpstreamDone` が閉じる）までの間、新しい接続は、その port を取った相手に張られる。届く要求には注入したヘッダが付き、相手の応答はクライアントに返る。keep-alive の接続は守りにならない（子が接続を閉じれば、次の要求は新しく dial する）。
  - `UpstreamDone` が閉じるのは、`cmd.Wait` が戻った後（子が終わり、出力の pipe が EOF になった後。ほかのプロセスが pipe を持っていれば、子の終了から `WaitDelay` の後）。
  - 窓の長さ【PR #31 のレビュー役の追加の確認の実測（2026-12-01。PR のコメントの外）。Linux と macOS、各 10 回。相手は 200µs おきに bind を試し、クライアントは 2ms おきに POST】: 子が listener を閉じてすぐ終わる場合は数 ms（届いたのは 4/10。listener を閉じてから終わるまでの時間も足される）。孫が出力の pipe を持ったまま残る場合は約 500 ms（`WaitDelay`。10/10。孫が port も持っていれば、port は空かない）。子が listener を閉じて生き続ける場合は、子が終わるまで（1 秒生き続けた場面で 10/10）。hub に、listener が閉じたことを知る手段はないので、上限はない（コードを読んだ）。listener を閉じてから終わるまで待つ upstream（graceful shutdown の待ち時間）は、この形になる（追加の確認の見立て）。
  - 相手には、port を知っていて、bind を試し続けることが要る。費用は小さい（追加の確認の見立て）。
  - hub 自身が止めるとき（signal、`ctx` の取り消し）は、`Drain` が先なので、窓はない（コードを読んだ。同じ追加の確認の実測で 0/10。Linux だけ）。
- docker:
  - 起動のとき: hub は自分で port を選ばず、`docker port` が `127.0.0.1:<p>` を返すまで port を知らない（コードを読んだ）。Docker が、公開した host の port を、`docker port` が返す前から持ち続けるなら、当たらない。この前提は、本物の Docker では確かめていない（M4 で確かめる。README §12 の M4）。
  - 運転中・終了のとき: hub は `docker run` の CLI の終了で気づく（コードを読んだ）。host の port が空いてから CLI が終わるまでの間があれば、同じ形の窓がある。本物の Docker では確かめていない（同じく M4）。偽の `docker` での結果は、偽物では `docker run` のプロセス自身が port を持つので、本物の窓の長さを表さない。コンテナの中の server が listener を閉じて生き続ける場合は、Docker が host の port を持ち続けるなら、当たらない見込み（確かめていない）。
  - host の port は、`docker run` の引数に出ない（`-p 127.0.0.1::<port>`。コードを読んだ）。相手がほかの手段で port を知りうるかは、確かめていない。listen している間の port は、引数を見なくても、listen 中の一覧からほかのユーザーにも見えうる（Linux の `/proc/net/tcp` は誰でも読める mode【PR #32 のレビューの確認。mode だけで、ほかのユーザーから見えることは試していない】。macOS は確かめていない）。そのため、README §7 は、引数に出ないことを docker を勧める理由にしていない。
- 閉じる手: M2 の設計の前に調べた（ユーザーの決定、2026-12-01。D52。調査メモは `docs/investigation/m1-port-window.md`）。前の版の見立ては「listener の持ち主の pid を調べるのは OS ごとの実装になり、fd を渡す方式は upstream の対応が要る」。
  - **ユーザーが決めた（2026-12-01。README の D53）:** listener の持ち主の確認で閉じる（調査メモの案 X、A1b'）。hub は、upstream の port で listen しているものが、hub が起動した upstream の process group のものかを OS に問い合わせる（ready のときと、接続を張るたび）。守る相手は「別のユーザー」と「hub の session の外の同じユーザー」まで（D28 の線の引き上げ）。hub の session の中（hub が session leader なら、hub の子孫）は守りの外。
  - 実装は M2 の最初の PR。前提（relay が hub を session leader として起動する）と細部（前景で動かす hub（`hub` サブコマンドを端末から起動する形。同じ session のほかのプロセスが守りの外に残る。調査メモ §5.1.4 の J）の扱い、確認が失敗したときの振る舞い、macOS の手段、upstream に課す規則、exec での注入を opt-in にする手を併せるか。調査メモ §9 の判断点 1、3〜6、9）は、M2 の設計で決める。PoC（A1b）が upstream に求めたのは `127.0.0.1` への bind だけだが、A1b' は、`127.0.0.1` ちょうどへの bind、`SO_REUSEPORT` を立てないこと、hub が起動した process group の中で listen することを求める（規則の中身は M2 で決める）。A1b' は組んでおらず、「閉じる」は見込み（組んだ後に、調査メモの場面 J、G、G' を含めて当て直す）。
  - 実装が入るまでは、受け入れ（J8、D28）のまま。docker 方式には、この確認はそのままでは効かない見込みで、本物の Docker での確認（M4）まで未確認のまま（docker の窓への手は、決めていない）。
- GitHub のプリセットは docker なので、起動のときの窓には、上の前提のもとで当たらない。運転中・終了のときの窓に当たるかは、本物の Docker で確かめるまで分からない。この危険は受け入れて、README §7 に明記する（J8。当時の文面は §10.2。2026-12-01 の訂正の後の文面は README §7 の「exec 方式の port」と「docker 方式の port」の2行にある）。

## 5.2 docker の環境変数

- `hub.Run` は、`CLIEnv`（§2.1 の `env` のまま）と `ContainerEnv`（`[inject.env]` を展開したもの）を分けて渡す。
- `upstream` が、`docker run` のプロセスの環境を、`CLIEnv` に `ContainerEnv` を重ねて作り、`ContainerEnv` の名前ごとに `-e NAME` を付ける【実測: 値が渡る。環境にない名前は渡らない】。値は引数に出ない。
- 重ねた名前は docker コマンド自身にも見える。そこで `config` が、`kind = "docker"` の `[inject.env]` で `PATH`、`HOME`、`DOCKER_` で始まる名前を断る（docker コマンドの接続先や設定を、config から変えさせない）。コンテナの `PATH` と `HOME` を設定できない、という利用者に見える制限になる（J3）。
- `docker port`、`docker stop`、`docker rm`、`docker image inspect` は `CLIEnv` だけで動かす。

## 5.3 偽の `docker` コマンド（`internal/testutil/fakedocker`）

**2026-11-30:** E（PR #11）は merge 済み。使い方と細部の正本は `docs/test-doubles.md` §6（helper の一覧、検査の順番、本物との違い）。この節は、E の後で決まった点を入れて、要点だけを残す。

- 形: リポジトリに置いた固定の shim（`testdata/bin/docker`。`FAKE_DOCKER_BIN` が実行できるファイルの絶対パスかを検査し（違えば 64）、`exec "$FAKE_DOCKER_BIN" fake-docker "$@"` する bash。検査と `exec` だけ）と、テスト用バイナリ自身を `fake-docker` の役で起動し直す Go の実装。`TestMain` で `fakedocker.RunIfChild()` を呼ぶ（`fakeupstream.RunIfChild()` と順番は問わない。第1引数の役の名前が違う）。理由: 引数の検査を bash 3.2 で書くより確かで、偽 upstream を同じプロセスの中で動かせる。shim を固定のファイルにするのは、op のモックと同じ（T2）。
- helper（`_test.go` から使う）: `New(t) *Fake`、`(*Fake).Env(base []string) []string`（PATH の先頭に shim のフォルダ、`FAKE_DOCKER_*` を設定）、`Path()`、`BinDir()`、`SetFail(kinds...)`、`SetCrashAfter(d)`、`SetReadyDelay(d)`、`Calls() [][]string`、`RequireFirstInPath(t, pathList)`、`Resolve(pathList)`。op のモックの helper と同じ形にする。**`BinDir()` と `Path()` は絶対パスを返す**（`opmock` と同じ。相対だと、`RequireFirstInPath` は通るのに `LookPath` と `CleanPath` は無視し、Mac では本物の `docker` に届く）。
  - E が足した helper（PR #11。どれも `docs/test-doubles.md` §6.1）: `Containers()`（いま動いているコンテナ。F と H の「残っていない」の確かめ方）、`RunCalls()`（`docker run` ごとに、`-e` の名前が docker コマンドの環境にあったか。§8 の「`CLIEnv` と `ContainerEnv` の重ね方」に使う）、`StatePath()`、`CallLogPath()`（調べもの用）。`New` は、`TestMain` が `RunIfChild` を呼んでいなければテストを失敗させ、テストの終わりに残ったコンテナを kill する。
- 終了コード: 64 と `docker mock:` で始まる stderr は、モックの使い方の誤り（op のモックと同じ区別）。それ以外は、本物に合わせる（下）。
- 検査の順番は、どのコマンドでも、記録 → `FAKE_DOCKER_*` の値（不正は 64）→ 引数の形（不正は 64）→ 失敗の再現 → 本来の動き。`daemon_down` でも、引数の誤りは 64 で出る。

| コマンド | 動き |
|---|---|
| `docker run ...` | §5 の形の引数だけを受け付ける（綴りも §5 のとおり。`--name=<n>`、`--pull never`、`--env`、`--publish` も 64）。`-e NAME=value`、`-d`、`-i`、`-t`、`-p` の loopback 以外、`--rm` なし、`--pull=never` なし、`--name` なし、知らないフラグは 64。受け付けたら、`127.0.0.1:0` で偽 upstream を自分の中で動かし、状態（名前、pid、host の port、コンテナの port）を `FAKE_DOCKER_STATE` のフォルダに書く。SIGTERM で終了コード 0。同じ名前のコンテナが動いていれば 125（本物と同じ） |
| コンテナの環境 | **`-e` で名前が渡された変数だけ**を、コンテナの環境として読む。偽 upstream の `ExpectedAuthorization` は、`-e FAKE_UPSTREAM_EXPECT_AUTHORIZATION` があるときだけ、その値になる（テストは `[inject.env]` で渡す）。`-e` のない変数は、自分の環境にあっても使わない。`-e FAKE_UPSTREAM_MAX_LIFETIME` は読まない（寿命は `FAKE_DOCKER_MAX_LIFETIME`） |
| image の後ろの引数 | 偽 upstream の `Main` と同じ規則で読む（最初が `http`、フラグは `--listen-host` と `--port`）。upstream が listen する port（`--port` の値。**省略したら、本物と同じ 8082**）が、`-p` のコンテナの port と同じでなければ、本物の upstream と同じく、起動に失敗して終了コード 2（モックの誤りではない。コンテナはできない）。**`--listen-host` は省略でき、付けたときの扱いは本物のコンテナと逆**（偽物は loopback を通し、`0.0.0.0` を 2 で断る。本物では loopback は届かず、`0.0.0.0` が正しい）。docker の upstream の `args` には `--listen-host` を付けない（プリセットも付けない） |
| `docker port <n> <port>/tcp` | `127.0.0.1:<p>` を出す。コンテナがなければ終了コード 1 |
| `docker stop [-t N] <n>` | SIGTERM を送り、N 秒（1 以上。`-t` がなければ 10）まで終了を待ち、残っていれば SIGKILL。プロセスが消えてから、名前を出して終了コード 0。なければ 1。**`-t 0` は 64**（hub は秒を切り上げて 1 以上にする。§5）。`-t` は名前の前だけ |
| `docker rm -f <n>` | SIGKILL して状態を消す。**なくても終了コード 0 で、何も出さない**【レビューの実測: 本物は、いない名前でも、`stop` の直後でも 0】。`daemon_down` と `rm_fails` では、何もせずに 1 |
| `docker image inspect <image>` | 終了コード 0。`image_missing` と `daemon_down` では 1 |

- 失敗の再現（`FAKE_DOCKER_FAIL`）: `daemon_down`（全コマンドが終了コード 1。`run` も 1【レビューの実測】）、`image_missing`（`run` が 125、`image inspect` が 1）、`exit_early`（ready の前に終了コード 1。これだけならコンテナはできず、`docker port` は一度も成功しない。**`FAKE_DOCKER_READY_DELAY` と重ねると、コンテナができて `docker port` が成功し、遅延が過ぎた時点で、接続を一度も受け付けないまま終了コード 1**。「port は得られたが ready の前に終わる」場面。オーケストレーターの判断、2026-11-30）、`crash_after=<duration>`（運転中に終了コード 1。**時間は、最初のリクエストに応答した後から数える**（どのリクエストでもよい。hub にとっては ready の `GET`）。リクエストが来なければ終わらない。ready の確認と競わない。オーケストレーターの判断、2026-11-30。`FAKE_DOCKER_READY_DELAY` と重ねると、遅延の間にあきらめた `GET` も最初の応答に数えられ、ready の前に終わりうるので、重ねない）、`stop_fails`（`stop` が何もせずに終了コード 1。`rm -f` に進む経路）、`rm_fails`（`rm -f` が何もせずに終了コード 1。起動には成功した後で、後始末だけを失敗させる。`rm -f` の終了コードを見ない実装を、テストで見つけるため）、`port_wildcard`（`port` が `0.0.0.0:<p>` を出す）、`port_multiline`（`port` が `0.0.0.0:<p>` と `[::]:<p>` の2行を出す）。`FAKE_DOCKER_READY_DELAY` で ready を遅らせる（その間も `docker port` は成功し、接続は受け付けない。§9.3 の E）。`FAKE_DOCKER_FAIL` には、カンマで区切って複数を書ける（`rm_fails,crash_after=200ms`、`rm_fails,exit_early` など。後始末の失敗は、ほかの失敗と重ねて試す）。`FAKE_DOCKER_FAIL` は `CLIEnv` で渡るので、起動の後で切り替えることはできない。
- 寿命の上限: `docker run` は、`FAKE_DOCKER_MAX_LIFETIME`（既定 `10m`、`0` で無効）が過ぎると終了コード 3 で終わる（偽 upstream と同じ。失敗したテストがプロセスを残さないため）。
- 呼び出しの記録: 1回1行、引数をタブ区切り（op のモックと同じ書式）。`run` では、引数の後ろに `%env` の欄を置き、`-e` の名前ごとに、環境にあったかどうか（`NAME=set|unset`）を書く（`Calls()` は引数だけ、`RunCalls()` がこの欄を読む）。値は書かない（誤った `-e NAME=value` も `[REDACTED]`）。
- 偽物に合わせた期待値を置かない点（`docs/test-doubles.md` §6.5）: `--listen-host` の扱い、ready の遅延の間の失敗の形（偽物は期限切れ、本物は EOF や reset の見込み）、SIGKILL された `docker run` の終了コード（偽物は -1、本物は 137 の見込み）。
- この Mac には本物の `docker` があるので、テストは実行の前に `RequireFirstInPath` で解決先を確かめる。
