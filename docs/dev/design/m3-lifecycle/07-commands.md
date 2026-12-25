# 7. 運用コマンド

## 7.1 共通

- **環境:** `procenv.CompletePath(os.Environ(), completeDirs)`（§8）を1回作り、`CleanPath` を通してから使う。`git` と `docker` も、この環境で探して実行する。
- **state home:** `state.Home(env)` の1つだけ。`--all` も、その中だけ。
- **一覧:** `state.List`。誤りのある state dir は、key とパスを添えた「分からない」の行にして、ほかを続ける。
- **対象の選び方:** `stop`、`stop <name>`、`logs <name>`、`doctor` の対象は、`meta.json` の `root`（と `name`）が合う state dir と、今の config から計算した key の state dir の和。今の config が読めなくても、記録で選べる対象は続ける（その config の誤りは行で出す）。`meta.json` のない state dir（M3 より前の hub、`--lock-fd` だけで起動した hub）は、今の config の key と一致するときだけ対象にし、「記録なし」と出す。`--all` と `ps` は全部。
- **生死（見た時点のことだけを言う）:** `ProbeLock`。ない → 「lock が見えない」（起動されたことがない、とは言わない）。空き → その時点で lock を持つ者はいない。持たれている → 誰かが持っている（hub、起動の途中か失敗の記録の途中の relay、ほかのコマンドの一瞬の見回り）【読: `internal/state/lock.go`、`internal/relay/start.go` の `start`】。lock のファイルが不正か、エラー → 「分からない」（取り合いと区別する。README §12 の M3）。
- **socket（O の決め。§13.2）:** この state dir から決まる socket だけを使う: `state.(*Dir).BoundSocketPath`（`hub.sock` か、名前がこの state dir の D75 の名前である記録のパス。§3.1）【読: `internal/state/socket.go` の `SocketPath`、`fallbackSocketName`】。記録のパスの名前が違う、確かめに通らない → 「分からない」で、何も送らない。
- **health:** relay と同じ上限で読み、redirect に従わない【読: `internal/relay/start.go` の `checkHealth`】。答えを使う前に、本文の形、`key`（state dir の key と同じ）、`pid`（2 以上）、`upstream.kind` を確かめる。違えば「分からない」にし、何もしない。503 は `status` で分ける: `stopping` は止まる途中、`upstream_exited` は「upstream が終わり、hub が終わる途中」（このコマンドが止めたのではない）【読: `server.go` の `Health`、`serveHealth`】。ほかの `status` は「分からない」。`status` や `name` など health の文字列は、決まった値のときだけそのまま出し、ほかは出さない（§10.2）。
- どのコマンドも `hub.lock`、state dir、記録を作らず、消さない。表示する値は §10.2 の決まりで逃がす。
- **実装での決め（PR #79）:**
  - health の確かめは、本文を指し示しの欄で decode し、`status`、`pid`、`key`、`upstream.kind` があって型が合うこと、`activity` があるなら形が正しいこと（`last_request` が空か RFC 3339、`in_flight` が 0 以上）。M2 の hub の答えも通る。pid は 2 から `math.MaxInt32` まで（外れれば「分からない」）。
  - 答えは3つに分ける: 使える、使えない（1バイトでも受けた後に失敗した。`unknown`）、答えがない（1バイトも受けない。`busy`）。
  - pid の確かめは signal 0: nil か `EPERM` なら「ある」、`ESRCH` なら「ない」、ほかは「分からない」。
  - 選ぶ範囲に入るかもしれないが、誰のものか分からない state dir（使えない state dir と、`meta.json` を使えない state dir で、今の config の key でないもの）は、選ばずに、key とパスを添えた知らせの行だけを出す（`... it cannot be told whose it is`。何もしない。終了コードは変えない）。選んだ state dir に記録がなければ `(no record)`、`meta.json` を使えなければ `(its meta.json cannot be used: <分類>)` の注（`stop` では、今の定義の key の、既にある state dir だけに付く）。
  - `<name>.toml` がないのは「定義がない」。あって読めない（フォルダを含む）のは、問題の行。

## 7.2 `ps`

- 入力: 引数なし。repo を決めない（`git` を実行しない）。Docker に問い合わせない。
- 出力（stdout。1行に1つの state dir）: `KEY`、`REPO`、`SERVER`、`STATE`、`STARTED`、`LAST REQUEST`、`UPSTREAM`、`LOG`。
  - `STATE`: `running`（lock が持たれ、health が 200 と `ok`）、`stopping`（health が 503 の `stopping` か `upstream_exited`）、`busy`（lock が持たれ、health が答えない。起動か停止の途中。§4.5）、`left`（lock が空くか見えず、記録に none でない upstream か `leftovers` の項目がある）、`stopped`（lock が空くか見えず、upstream の手がかりがない。下の `.rejected` などだけで出る行）、`unknown`（§7.1 の「分からない」）。
  - **出すかどうかは、記録と誤りを読んだ後に決める。** 出さないのは、lock が空くか見えず、`meta.json` の upstream が none か記録がなく、`leftovers` の項目がなく、`dropped` が 0 で、`.rejected` がなく、読めない記録も誤りもない state dir だけ（O-3 の O2）。`.rejected`、読めない記録、0 でない `dropped` は、生死の分け方と別に、どの行でも出す。
  - **記録と health の hub を混ぜない:** `meta.json` の `hub_pid` と health の `pid` が違えば（入れ違いの起動、記録を書かない `--lock-fd` だけの hub が古い `meta.json` を残した場合）、`STARTED` と `UPSTREAM` は `?` にし、記録は「別の hub（pid <pid>）の記録」として字下げして出す【読: `internal/hub/run.go` の `Health.PID`】。
  - `REPO`、`SERVER`、`STARTED` は `meta.json` から（記録がなければ `?`。`SERVER` は health の `name` があればそれ）。`LAST REQUEST` は health の `activity.last_request`（欄がない古い hub は `?`、空は `-`）。`UPSTREAM` は記録から（`exec pid=<pid>`、`docker <name>`、`-`）。`LOG` は `hub.log` の大きさ（`Lstat` だけ。U3）。
  - 残り（§5.4）を、state dir の行の下に字下げして出す。`dropped` と `.rejected` もここに出す。
- `ps` は signal を送らず（存在の確かめの signal 0 を除く）、何も消さない。
- **実装での決め（PR #79）:**
  - **`SERVER` は記録（`meta.json` の `name`）だけから出し、記録がなければ `?`。health の `name` は表示しない**（オーケストレーターの決め。上の「`SERVER` は health の `name` があればそれ」と違う。health の文字列は hub が決められるバイト列なので、§10.2 の決まりを取った）。`REPO` は記録の `root` を引用符つきで出す。
  - 記録の `hub_pid` と health の `pid` の食い違いは、upstream が none であることや lock の変化より先に知らせる。
  - lock が2回の見方の間に「ない」と「空き」の間で変わったとき、持たれていたものが空いたときは `unknown`（どちらも終了コード 2）。
  - `LAST REQUEST` は、確かめた答えが「要求がない」と言ったときだけ `-`。ほかの答えのない場合（聞いていない、答えない、古い hub）は `?`。`LOG` の大きさは `12B`、`1.5KiB` の形で、ファイルがなければ `-`。時刻は UTC の RFC 3339。
  - 503 の `stopping` と `upstream_exited` は、どちらも `stopping` と出す。stdout か stderr に書けなければ 2（前提の誤りの 1 は、出力に失敗しても 1 のまま）。

## 7.3 `stop`

- 入力: `stop`（今いる repo の全部の hub）、`stop <name>`、`--root <dir>`、`--all`（state home の全部）。
- **手順（state dir ごと。複数は並べて行う）:**
  1. `ProbeLock`。ない、空き → 「動いていない（lock を持つ者が見えない）」。不正、エラー → 「分からない」。
  2. 持たれていれば health を聞く（§7.1 の確かめを通った答えだけを使う）。health は相手を選ばない。使うのは、送るかを決めることと、表示と、Y4 の待ちだけ。
     - `ok` で答えた → 3 へ。
     - 503 の `stopping` か `upstream_exited` → 送らない。その 503 を確かめた時から、別の1つの期限（`StopBudget(kind)` + 10 秒）で、その 503 の `pid` の存在を見る（§2.2 の確かめ方）。なくなれば「pid <pid> の hub は終わった」で、5 へ（残りの記録を読む）。503 を返した hub は lock を持つとは限らない（前景の hub も答えうる）ので、lock の空きを根拠にしない。時間切れは 4 と同じ。
     - 確かめに通らない（別の key、形が違う）→ 「分からない」。何もしない。
     - 答えない（起動か停止の途中）→ 〔Y4 = (a)〕: その state dir の key が今の config の key と同じなら、relay と同じ予算（`hub.StartBudget(cfg)` + 5 秒。既定で exec 131 秒、docker 140 秒。`ready_timeout` が上限の 5 分なら 401/410 秒【読: `internal/config/validate.go`、`internal/cli/relay.go`】）まで、200ms ごとに lock と health を見ながら待つ（待つことを stderr に1行出す）。この待ちの間に `ok` の答えがあれば、2 の初めに戻って 3 で送る（相手は、POST を受けた hub）。確かめた 503（`stopping` か `upstream_exited`）を得たら、待ちを終え、すぐ上の 503 の枝に移る（lock の空きで「終わった」と言わない）。lock が空けば「起動か停止の途中で終わった」。時間切れなら「起動の途中か、答えない」。key が今の config のものでない（古い key、`--all`）なら、待たずに「起動か停止の途中。止めていない」。
  3. **送る（1回だけ。O の決め。§13.2）:** `POST /_relay/stop`（本文はその key）を、§7.1 の socket に、redirect に従わず、答えの本文の上限つきで送る。この時点から、**もう一度 POST しない**（2 に戻らない）。**止める相手は、POST を受けた時点でこの state dir の socket を持っている hub で、その pid は 202 の答えの pid**（O の決め。§13.2）。
     - 202 で、本文の形と `pid`（2 以上）を確かめられた → 4 へ。2 の health の pid と違っても誤りにせず、1行で知らせる: 「前に見た hub（pid <pid>）は入れ替わり、いまの hub（pid <pid>）を止めた」。
     - 404 → 「止められない: この socket では、止まれの要求を受け付けない（古い hub、結びつけのない hub、socket が合わない hub。直前の health で見た pid <pid>）」。409 → 「確かめられない（答えた hub が、この state dir の key のものでない）」。404 と 409 の答えに pid はない【読: `server.go` の `refuse`】ので、pid を出すときは「直前の health で見た pid」と書く。kill の手順は出さない（O-3 の C5）。
     - 答えが届かない、切れた、形が違う → 「停止の要求の結果は分からない」で、4 の見方だけを行い、結果がどうでも 2 で終える。
  4. **見るだけ（送らない）:** 200ms ごとに `ProbeLock` と health を見る。lock が空けば「止まった（pid <202 の pid>）」（202 を返すのは lock を持つ結びつけた hub だけなので、lock が空くのは、その hub が終わった後。§6.1）。health が 202 の pid と別の pid を答えたときは、答えた hub が lock を持つとは言えない（手で起動した hub が同じ socket で答えうる）ので、202 の pid の存在を見る（§2.2 の確かめ方）: なければ「止めた hub（pid <pid>）は終わった。別の hub（pid <pid>）が答えている」、あれば見回りを続ける（使い回された pid なら、時間切れまで「確かめられなかった」になる）。別の hub は止めない。時間切れなら「pid <pid> の hub が終わったことを確かめられなかった」と、最後に見たもの（lock が持たれていた、health の pid か、答えなかった）を出す。強制しない（O-3 の S4）。
  5. **終わりの読み:** 4 で止まったと分かったとき（と、2 の 503 の枝で pid がなくなったとき、1 の「動いていない」）は、§5.4 の順で記録をもう一度読み、残りがあればその行を添える（hub が 4 で終わっても lock は空く）。終了コードは 0 のまま（§7.6）。
- **期限は1つ（O の決め）:** POST を送る時から、期限は1つ: `StopBudget(kind)` + 10 秒（kind は health の `upstream.kind`。exec 38 秒、docker 58 秒）。答えの読みと 4 の見回りを、この中で行い、やり直しで延びない（3 からは戻らない）。POST の前の 2 の待ち（Y4）と、2 の 503 の枝は、それぞれ別の1つの期限で、2 に戻っても延びない（作者の読み。§14 の A18）。
- pid が使い回されて、別の hub が同じ pid を持つと、「終わったことを確かめられなかった」と言いうる。誤るのはその向きだけで、何もしない。
- +10 秒: hub の待ちの予算（D37）は、止め始めてから終わるまでで、要求の往復、見回りの遅れ、プロセスが終わってから lock が空くまでを含まない。その余裕（このメモの決め。測っていない。§14）。期限のない待ち（§6.3）があるので、上限ではなく、見るのをやめる時。
- `stop` は記録を書き換えず、残りを消さない（O-3 の C5）。出力は stderr に state dir ごとに1行（固定の形。値は §10.2 で逃がす）。
- `stop` の後も、host の relay は次の要求で hub を起動し直す（D64）。`stop` は、いまの token を捨てるためのもので、次の利用を止めない。
- **実装での決め（PR #80）:**
  - 期限は、待つ段ごと（Y4 の待ち、503 の見回り、送ってから後）に、段の入口で1回だけ作る。pause と health の要求は、その段の残りの時間で切る。期限の時かその後に見たものからは、送信にも「止まった」「終わった」にも進まず、その段は期限で終わる。Y4 の期限は、送る直前まで引き継ぎ、socket を見つけた後にもう一度確かめる。
  - 期限の値: 送った時から `StopBudget(kind)` + 10 秒（既定で exec 38 秒、docker 58 秒）。Y4 の待ちは `StartBudget(cfg)` + 5 秒で、待つ行に `waiting up to 2m11s for it to answer`（既定の exec。docker は `2m20s`）の形で出す。
  - 答えの `X-Relay-Error` は `Header.Values` で読む。202 はその欄がない（空の値もあるに数える）ときだけ。404 と 409 は、値がちょうど1つで、その code と合うときだけ。
  - 行は stderr に `mcp-repo-relay: stop: key <key> (server <name>): ` で始まる（名前が分からなければ `key <key>: `）。今の定義の key の、既にある state dir に記録がなければ、ラベルの後に `(no record)`（`meta.json` を使えなければ `(its meta.json cannot be used: <分類>)`）。Y4 の待つ行はすぐに出し、ほかは state dir ごとにまとめて出す。全体の行（定義の問題、誰のものか分からない dir、対象がない）は、key の接頭辞なしで `mcp-repo-relay: stop: ` の後に続く。
  - 「動いていない」は、state dir がない（`(the state directory "<path>" does not exist)`、終わりの読みをしない）、`hub.lock` のファイルがない（`(the file hub.lock was not seen)`）、lock が空いている、で文が分かれる。
  - 対象が1つもなければ、`no state directory of the selection was found; nothing was sent` の1行。終了コードは、定義の問題があれば 2、なければ 0。
  - 送るのは、keep-alive なし、redirect に従わない、`Expect` なしの、新しい transport で。
  - 分かっている限り（PR #80 の本文）: 202 の奇妙な形は Go の decoder の読みに従う。SIGINT は ctx の取り消しにならない（受けた要求の効き目は残る）。重なりと入れ替わりのテストは偽の hub で行った。結果が分からないときは、lock と、lock が空いていなければ health を見る（もう一度 POST はしない）。lock が空いても「止まった」とは言わず、結果がどうでも 2。HTTP は、段の入口で残っていた時間で切る。

## 7.4 `logs`

- 入力: `logs <name> [--root <dir>] [-f]`（`--raw` が増える。〔Y8 = (b)〕）。
- **相手（O の Y7。§13.2）:** 今の config の key の state dir に `hub.log` があれば、それ。なければ、記録の `root` と `name` が合うもののうち、`started` が新しいもの（同じなら key の順）。選んだ key と、ほかの候補の key を、stderr に1行ずつ出す。フラグは足さない。
- 読み: `state.OpenPrivate`。`-f` は、開いた fd から、200ms ごとに増えた分を書く（M3 は回転しないので、開き直さない）。SIGINT、SIGTERM で終わる。
- **既定で出すもの 〔Y8 = (b)〕:** hub が自分で書いた行だけ。slog の text の行（`time=` で始まる）のうち、msg が `upstream output` の行を除き、msg が `reading a secret failed` の行からは `detail` の欄を落とす【読: `internal/hub/run.go` の `msgUpstreamOutput`、`msgSecretFailed` の行の `detail`】。`mcp-repo-relay: ` で始まる行は残す。ほかの形のない行（runtime の出力など）と、欄を読めない行は除く。欄は、引用された値も含めて1行を全部読んでから分ける。`-f` は、終わりの改行のない行を、分けられるまで持つ。`--raw` で全部。この絞り込みは、出る量を減らすもので、出したものに secret がないことは保証しない（§10.2）。
- **実装での決め（PR #79）:**
  - 既定で通すのは、`msg` の欄がちょうど1つの slog の行（引用のない値の読み方は token の決まりに従い、どちらとも読める行は全体を落とす）と、`mcp-repo-relay: ` で始まる行。1 MiB（`maxLogLine`）を超える行は、終わりまで落とす。
  - 選んだ log は stderr に `mcp-repo-relay: logs: the log of the hub of key <key>: "<state dir>/hub.log"`、ほかの候補は `mcp-repo-relay: logs: another hub of the server has key <key>: "<state dir>"` の1行ずつ（パスは、選んだものは `hub.log`、ほかは state dir。どちらにも §7.1 の記録の注が付きうる）。log が1つも選ばれないときは、選んだ範囲の state dir を1つずつ（key、パス、`(no record)` か `(not created yet)`）出してから、`mcp-repo-relay: logs: no log of the server "<name>" was found` で 2。
  - `-f` は、開いた fd から 200ms ごとに読む。stdout が読まれなくても、SIGINT と SIGTERM で終わる。

## 7.5 `doctor`

- 入力: `doctor`（今いる repo の `.config/mcp-repo-relay/` の全部の server）、`doctor <name>`。起動試験はしない（U4。M4）。
- **副作用:** `git rev-parse`（`gitTimeout`、10 秒）、docker の server の `docker image inspect <image>`（pull しない）と、key ごとに1回の `docker ps -a --filter label=...`（§5.4）、exec の server があれば持ち主の確認の自己試験（`upstream.CheckOwnerSupport`。`127.0.0.1` に listener を3つ開いて閉じる）。Docker のコマンドには、それぞれ 10 秒の上限（`upstream.DockerCommandTimeout`）。hub、upstream、コンテナ、`op` を起動せず、secret を解決せず、記録にある相手に signal を送らない。時間切れの `git` と `docker` の子を、それぞれの helper が止める（`RepoRoot` は自分の子を、docker の helper は自分のコマンドの group を）のは、U4 に反しない（O の言い方。§2.1）【読: `internal/state/state.go` の `RepoRoot`、`internal/upstream/docker.go` の時間切れの扱い】。
- **自己試験の間は、子を並べて起動しない**【読: `internal/upstream/upstream.go` の `CheckOwnerSupport` のコメント。fork した直後の子は、exec するまで fd の写しを持ち、閉じた listener が開いたままに見える】。先に終わった `git rev-parse` はよい（exec の後に終わり、何も持たない）。自己試験は、Docker のコマンドと並べず、前か後に1回行う。
- 確かめること（1つにつき1行。結果は `ok`、`warn`、`error`）:
  1. `git`、`docker` が補った PATH で見つかるか。`op` は、`op://` の参照を使う server があるときだけ（見つからなければ `error`）。
  2. config: 読めるか、構文と値（`config.Error` の行）、server 名が使えるか、`.config/mcp-repo-relay/` の予約名の `.toml`（`warn`。M2-21）。
  3. exec: `command` が見つかるか、持ち主の確認が働くか。docker: image があるか。
  4. state home と state dir の持ち主と mode（作らずに）。`hub.sock` が上限に収まるか、収まらなければ代わりの置き場所（D72、D75）を作らずに確かめ、使えなければ `error`。記録の `socket-path` の確かめ。
  5. 記録: §5.4 の残り（`warn`）、`.rejected` と読めない記録（`warn`）、`hub.log` の大きさ（U3）。
- 出力: stdout。§10.2 の決まり。何も消さない。
- **実装での決め（PR #79）:**
  - 行の形は `ok   `、`warn `、`error` の5文字の後に空白と文。
  - 4 の代わりの置き場所は、`hub.sock` が収まらない state dir なら、まだない dir と使えない dir も含めて、どれもパスで `CheckFallbackSocket`（§3.1）で確かめる（オーケストレーターの決め）。使えなければ `error`。収まる dir は `fits` の1行だけ（state dir そのものが使えなければ、その誤りの行だけで、`fits` の行は出さない）。
  - Docker に問い合わせる key は、今の定義の kind か、記録（`meta.json`、`leftovers` の項目）のどれかの kind が docker のもの（state dir がない、upstream が none、記録にコンテナがない場合も）。`docker` が見つからなければ、その key に `the containers of the key cannot be asked for: docker is not in PATH`（`warn`）。
  - 「記録のコンテナ」の行は `... it is the recorded container, on the current Docker; to check it and remove it, see the README (section "Security"), on the Docker that the hub used`（2026-12-24 に、英語の README の節の名前に変えた。前は `(section 7, the row on upstreams left behind)`）。ほかは `the current Docker daemon does not show the container (another daemon may have it)`、`it cannot be told whether the container exists (...)`、`the container "<name>" is not in the records (...)`。
  - state home は、確かめの前に置いて並べる。置けない、使えないときは stderr だけに出して 1（§7.6 の「state home が使えない」）。repo root が分からないときも 1。
  - exec の `command` が見つからない行は、値を出さない（`upstream.command was not found in PATH, or is not an executable file`）。
  - stdout か stderr に書けなければ 2（ただし、前提の誤りの 1 は、出力に失敗しても 1 のまま）。
  - 分かっている限り: `access(2)` は実 UID で見る。`CheckFallbackSocket` は記録 `socket-path` を書けるかを言わない。health の欄の名前は大文字小文字を区別せずに一致し、重なった欄も受ける（Go の `encoding/json`。形を偽る同じ UID の hub への備えは足さない。D33）。

## 7.6 終了コード（O の Y6。§13.2）

| コード | 意味 |
|---|---|
| 0 | 頼まれたことが済んだ。残りは行で知らせる（`stop`: 止まった、動いていなかった、待つ間に終わった、止めた hub が終わり（pid がない）別の hub が答えている。`doctor`: `error` がない。`ps`、`logs`: 出せた） |
| 1 | 何かをする前の誤り（引数、repo root が分からない、state home が使えない）。何もしていない |
| 2 | 済まなかった（`stop`: 終わったことを確かめられなかった、停止の要求の結果が分からない、起動の途中、確かめられない、止まれの口のない hub。`doctor`: `error` が1つ以上。`logs`: 対象がない、開けない。今の config が読めなかった。`ps`: `unknown` の行がある） |

- 対象が複数なら、2 > 0 で強いほうを返す。`doctor` の config の誤りは、1 でなく `error` の行（2）。
- `ps` の `unknown` と、読めない config を 2 にしたのは、このメモの決め（§14）。
- **実装での決め（PR #79、#80）:** 明示の空の名前（`stop ""` など）と `ps gh --help` は 1（§3.5 の注）。`ps`、`doctor`、`stop` は、stdout か stderr に書けなければ 2（`ps` と `doctor` の前提の誤りの 1 は、1 のまま）。`logs` は、診断の stderr に書けないことだけでは 2 にしない（log を写せなかったときは 2）。`logs` は、古い log を出せても、今の定義の問題か、候補の問題があれば 2。`stop` の対象が1つもないときは、定義の問題がなければ 0、あれば 2（§7.3 の注）。`stop` の「待つ間に lock が放された」も 0。

## 7.7 消すもの

- M3 のどのコマンドも、`hub.lock`、state dir、記録を消さない。README §12 の M3 の「state dir ごと消すのは lock が取れたときだけ」は、消すコマンドを作るときの条件として残す（§15.3）。
- `respawns`: いまの案内（relay の stderr の「数え直すには消す」）のまま。
