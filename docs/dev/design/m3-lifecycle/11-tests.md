# 11. テスト

## 11.1 完了条件のテスト（P9）

`internal/cli` のプロセスのテスト（M2 と同じく、テスト用バイナリの役で relay と hub を動かす）。exec（`fakeupstream`）と docker（`fakedocker`）の両方で行う。合否は出来事（ファイルが現れる、lock が空く、観測の口の値）で決め、実時間は失敗の上限にだけ使う。

- **hub の終わりの観測:** relay は、ready の後の hub の終了コードを外に出さない【読: `internal/relay/start.go`】。そこで、`internal/cli` の `TestMain` の hub の役が、`runHub` の戻り値を、テストが渡したフォルダ（環境変数で指す。`t.TempDir()` の下）に `<pid>.exit` として書いてから終わる（テストの役だけの口）。このファイルはプロセスが終わる前に書かれるので、「終わった」は `<pid>.exit` と lock が空いたことの両方で決める。
- **時計の関門（Codex の D1）:** `TestMain` の hub の役は、`RunOptions.Clock` と `IdleTick` を、テストが置く関門のファイルで動くものに替える（`internal/cli` の unexported な変数で渡す。テストの役だけ）。関門は hub の子ごとに別（pid ごとのフォルダ）。答えを受けた時点では、hub がまだ flight を外していないことがある（応答を書き切った後に `forward` の後始末が走る【読: `internal/hub/server.go` の `forward`】）。そこでテストは、最後の要求の答えを受けた後、health の `activity.in_flight` が 0 になるのを待ってから、時計を `idle_timeout` 進め、tick を1回送る。実時間の idle に頼らないので、最初の要求の前に終わることも、起動し直しの上限に当たることもない。
- **upstream の生死の観測（hub ごと）:** `fakeupstream` の `-hold-lock DIR` は、`DIR/<自分の pid>.lock` に flock を持ち続け、`DIR/stop` が現れたら終わる（§11.4）。テストは、`meta.json` の pid から、その hub の upstream のファイルを選んで `LOCK_NB` で見る（取れれば終わった）。古い upstream と新しい upstream が同じ lock を取り合わない。偽の Docker は、コンテナの生死を自分の state で出す（§11.4）。
- **T-idle（R13）:** relay の役に `initialize` と `ping` を送り、`meta.json` から running の upstream の pid を控え、その upstream の観測が「動いている」ことを確かめる。上の手順で関門を進める。観測: その hub の `<pid>.exit` が 0（Y1）と lock が空いたこと、`hub.log` に §4.6 の行、`meta.json` の upstream が none、控えた upstream の観測が「終わった」、socket がない。それを見てから、同じ relay にもう一度 `ping` を送って答えが返ること（起動し直し）を確かめる。新しい relay の `ping` は使い回しを確かめるだけで、起動を確かめるなら、hub のいない別の場合として行う。
- **T-kill9（R14）:** relay の役で hub を起動し、`meta.json` から hub と upstream の pid を読む。lock が持たれていることを確かめてから、hub の pid に SIGKILL。upstream の観測が「動いている」ことを確かめ、relay にもう一度 `ping` を送って答えが返る。新しい hub の `leftovers` に前の upstream が入り、`hub.log` に §5.4 の固定の行（数だけ）があり、`ps` と `doctor` が中身を出す。**残ったものに何もしない:** docker は、偽の Docker の `Calls` に、残ったコンテナへの `rm`、`stop`、`kill` がないこと。exec は、観測が「動いている」のままであることだけを言う（signal を送らなかったことの証拠にはしない）。後始末は、テストが `DIR/stop` を置く（pid に signal を送らない）。docker は、偽の Docker の `rm -f` で消す。
- **関係のないもの:** 別の state home の同じ key の記録とコンテナ、前景の hub を並べて置き、どの経路でも残ることを確かめる。
- **実装での決め（オーケストレーターの決め。P9 の前）:** T-kill9 の kill -9 は、テストが hub の pid に signal を送る形ではなく、テストの hub の役が、テストの置く合図のファイルを見て、自分に SIGKILL を送る形で行う。
- **実装での決め（PR #82）:**
  - テストは `internal/cli/acceptance_test.go` の `TestAcceptIdle`（T-idle）、`TestAcceptKill9`（T-kill9）、`TestAcceptStop`（relay が起動した hub の `stop`。代わりの置き場所の socket で）。どれも exec と docker（偽の `docker`）の両方。
  - kill -9 は、上の決めのとおり、hub の役が `<dir>/<hubpid>.kill9`（`dir` は環境変数 `CLI_TEST_HUB_KILL9_DIR`。テストの役だけが読み、製品のコードは読まない）ができたのを見て、自分に SIGKILL を送る（`internal/cli/hub_self_kill_test.go`）。hub は relay の子で、テストは、ファイルや health から読んだ pid に signal を送らない。テストがファイルを置くのは、lock が持たれ、health の pid が `meta.json` の `hub_pid` と同じことを確かめた後。
  - T-kill9 は、`ps` と `doctor` の stdout の全体を、決まった文面（値を埋めたもの）と比べ、stderr が空で終了コード 0 であることを見る。
  - 受け入れのテストが運用コマンド（`ps`、`doctor`、`stop`）に渡す PATH は、テストのフォルダだけ（偽の `git`、op のモック、docker では偽の `docker`、空のフォルダ）。CI のランナーの `/usr/bin/docker` を `doctor` が名前で見つけ、`doctor` の出力の全体の比べでテストが落ちたため（`doctor` は見つけただけで実行していない。製品の誤りではない）。
  - 分かっている限り（PR #82 の本文）: 1回の tick で時計を `idle_timeout` だけ進めるので、閾値の直前に生きていることは、`internal/hub` の時計のテストに任せる。docker の「CLI の pid がある」は、偽の `docker` の CLI が hub の後も生き続ける形を写したもので、本物の CLI は M4 で手で確かめる。共有のテストの部品が、失敗の道で signal を送りうる（M3 の後の候補）。

## 11.2 単体のテスト（時間に頼らない形）

- P2 `internal/state`: 記録の形（link（先がある、ない）、FIFO、group か other のビットが立つ mode（書きのビットを含む）、他人のもの、壊れた JSON、版 2、key の食い違い、上限を超える大きさ、書くときに断る形）。どれも使わず、ファイルを残す。`leftovers` の項目の形（`name` がない、pid のある pending、0 の `started`、負の `dropped`）と、`meta.json` なしで読めること。`CarryOver` の重なりの除外、上限と `dropped`。`SetAside` の置き換えと、行き先が link かフォルダのときに何も変えずに失敗すること。`BoundSocketPath` が名前の違う記録のパスを断ること。`ProbeLock` の5つの結果と、ファイルを作らないこと。`List` の誤りの行が key とパスを持つこと。
- P3 `internal/hub`: `Clock` と `IdleTick` を替えて、`claimIdle` の直前と直後の要求、`last` が終わった時刻で動くこと、要求のない hub が最初の tick で終わらないこと、ready の前の要求が数えられること、health の `activity` の JSON（欄があり、要求がなければ空）。〔Y3 = (c)〕 なので、壁時計と monotonic を別々に進め、戻す。
- P4 `internal/upstream`: `OnSpawn` が ready の前に呼ばれること、error で子が止まり、確かめられなければ `ErrLeftBehind` を包むこと。
- P10: `/_relay/stop` のメソッド、大きさ、壊れた本文、key の食い違い、本文のある断りの `Connection: close`、答えとログに要求のバイト列が出ないこと、結びつけのない hub の 404、`RequestStop` が1回だけ呼ばれること、前の要求の受け付け・`draining`・確認の失敗・upstream の終了が立った後の要求が `RequestStop` を呼ばずに 202 になること（`Run` が `draining` を立てる前の2つ目の要求と、確認の失敗の後も health が `ok` の間を含む）、受け付けの後に `claimIdle` が true を返さないこと、signal が先のときの要求と、要求が先のときの signal が何もしないこと、202 の後も後始末の失敗が 4 になること。
- P7b: `internal/ops` の時計と見回りの間隔を替える。

## 11.3 入れ違いと観測のテスト

関門（channel かファイル）で順番を決める。どの場合も、関係のないものが残ることを確かめる。

- 確認の失敗と idle（P3）: idle に決めた後、`Stop` の前に exec の upstream が latch する（口 (iii) と終了コード 3 が勝つ）。`done` が開いていて持ち主の失敗が記録されていない時に `Stop` が来た場合、その後の dial の失敗は latch されず、idle の 0 のまま。後始末を確かめられなければ 4。
- none に戻す3つの場合と、戻さない場合（kill -9、`ErrLeftBehind`）。起動の失敗の後の次の起動で、`leftovers` が増えないこと（P5a）。
- 記録の失敗と取り消し（P5a）: `StageRecord` の失敗と取り消しを同時に起こし、後始末が済めば 2、確かめられなければ 4。pending の失敗は、取り消しと重なっても 1。
- pending のままの exec: pending を書いた後、`OnSpawn` の前に hub を止める（関門）。P5a は、次の hub の `leftovers` の項目と WARN の行（数だけ）を確かめる。`ps` が「pid の分からない upstream があるかもしれない」と出すことは P7a が確かめる。
- 9 件目の持ち越し: 古いものが落ち、`dropped` が増え、WARN の行が数を出す（P5a）。`ps` と `doctor` が数を出す（P7a）。
- Y10: 壊れた `meta.json` か `leftovers` で、`.rejected` に名前が変わり、WARN が出て、起動が続く。2回目で前の `.rejected` が置き換わる。名前の変更に失敗すれば 1（P5a）。
- `ps` の表示（P7a）: `.rejected` だけの state dir、`dropped` だけの state dir、読めない記録、lock のない記録が、どれも行に出ること。記録の `hub_pid` と health の `pid` が違うとき、記録の欄を `?` にすること。Docker の残りに「確かめていない」と出すこと。
- `doctor`（P7a）: 偽の Docker で「記録のコンテナ」「いまの daemon には見えない」「分からない」（失敗、切れた出力、2つ出る）「記録にない」を分け、「記録のコンテナ」にだけ、コンテナ名と README の節への案内を添えること。`ps`、`doctor`、`stop`、hub の WARN のどの出力にも `rm -f` がなく、偽の Docker の `Calls` に `rm`、`stop`、`kill` がないこと。
- CLI が終わり、コンテナが生きている（偽の Docker の CLI とコンテナを分けた形。§11.4）。
- `stop`（P7b）: 偽の Docker の `Calls` が空であること（`stop` は Docker に問い合わせない）。
- 重ねた `stop`（P7b）: 2つの `stop` が同時に来る。関門で2つの 202 を両方届けた場合は、`RequestStop` は1回で、どちらも「止まった」を見る。別に、答えを失わせた場合（hub は受けて止まり、`stop` には 202 が届かない）に、関門で別の hub を起動させ、`stop` が2回目の POST を送らず、「停止の要求の結果は分からない」と 2 を返し、別の hub が動き続けること。
- 入れ替わり（P7b）: health で hub A を見た後、POST の前に関門で A を終わらせ、hub B を起動する。B が 202 を返し、`stop` は B の pid を報告し（入れ替わりの1行）、B の終わりを見ること。`busy` を待つ間に hub が `ok` になったら送ること（〔Y4 = (a)〕 の経路）。止めた後に、別の relay が新しい hub を起動する（止めた hub の pid がなければ「別の hub が答えている」と出し、止めない）。503 の `upstream_exited` に送らず、その pid がなくなってから「終わった」と言うこと（lock の空きを使わない）。503 の枝: その pid がなくなった後、残りの記録が出ること。
- 古い hub: health に `activity` がない（`ps` の `?`）、`/_relay/stop` が 404（`stop` の「止められない」と、終了コード 2）。

## 11.4 テスト用の代役に足すもの（P4 が持つ）

- `fakedocker`: **CLI とコンテナの寿命を分ける。** いまの偽物は `docker run` のプロセスがコンテナで、そのプロセスが state のファイルの lock を持つ【読: `internal/testutil/fakedocker/state.go`】。足す形: `run` は、port と state の lock を持つ別のプロセス（自分の process group）をコンテナとして作り、CLI はそれを見張るだけにする。コンテナは `rm -f`、`stop`、テストの後始末でだけ消える。`ps -a --filter label=... --format ...`、`run` の label の記録、`ps` の失敗と切れた出力の口。実行したコマンドの記録は、いまの `Calls` を使う【読: `internal/testutil/fakedocker/fakedocker.go`】。
- `fakeupstream`: `-hold-lock DIR`（§11.1）。stdout と stderr が閉じても終わらないこと。
- `docs/dev/test-doubles/` に使い方を書く。op のモックは変えない。
- **実装での決め（PR #74）:** 足した形（CLI とコンテナの分け方、`ps -a` の口、`-hold-lock` ほか）は `docs/dev/test-doubles/` にある（§6 と、偽 upstream の節）。分かっている限り: 本物の Docker で、作る途中に CLI が kill されたときにコンテナが残るかは確かめていない【推】。`{{.Labels}}` の並びは決まっていないものとして扱う。

## 11.5 名前で実行する前の解決先の確かめ

- 運用コマンドと hub と relay は、補った後の PATH で `op`、`docker`、`git` を探す。テストは、テスト対象に渡す**補完の後の PATH** を、`opmock.RequireFirstInPath`、`fakedocker.RequireFirstInPath`、`fakegit.RequireFirstInPath` に渡してから実行する（CLAUDE.md、`docs/dev/test-doubles/` §1.1、§6、§7）。
- 補完のテスト: `completeDirs` に `t.TempDir()` の下のフォルダを入れた子の役で、(1) 補うフォルダの偽物が PATH の前の偽物より後になること、(2) PATH がない、空、重複した `PATH=`、(3) `doctor` が Docker を渡された環境で探し、`os.Environ()` を読まないこと（否定のケース: テストのプロセスの PATH にだけ別の偽物がある）。`stop` は Docker を呼ばない（§11.3）。`ps` と `stop --all` は `git` を実行しない（偽の `git` の記録で確かめる）。
- 持ち分（Codex の D4）: P1 は relay と hub の分、P7a は `ps`、`logs`、`doctor` の分、P7b は `stop` の分。

## 11.6 本物を使う確かめ（手順だけ。P8 が `docs/dev/manual-test/` に足す）

どれもユーザーの確認の後に、ユーザーの Mac で行う。github-mcp-server のバイナリはホストに入れない（D13）。exec は、テスト用バイナリの子とダミーの token（`github_pat_dummy` で始まる値）で行い、本物の `op` を使わない。

1. **kill -9 の後に何が残るか:** exec: 一時の repo で hub を起動し、`ps` で `running` を見て、`meta.json` の hub と子の pid を控える。hub に `kill -9`。子が残ることを、子の役の観測のファイル（§11.1 と同じ形）で見る（開始時刻の比べは使わない）。もう一度要求を送り、新しい hub の `hub.log` の WARN、`ps`、`doctor` を見る。最後に、子の役の `stop` のファイルで子を止める（pid に signal を送らない）。docker: 本物の image を動かすので、外向きの通信の止め方が M4 で決まるまで行わない（`docs/dev/manual-test/` の M4 の前提のまま）。決まった後: kill の後、`docker ps --filter label=mcp-repo-relay.key=<key> --format '{{.Names}}'` でコンテナが残るかを見る（名前だけ。既定の `COMMAND` の欄は config の引数を出しうる）。`docker ps` は host の CLI のプロセスを見ないので、CLI は `ps` の行の pid の「ある / ない」で見る。`doctor` の「記録のコンテナ」の行の名前を、README の節の手順（その hub が使った Docker の上で `docker rm -f <name>`）で消す。
2. **`stop` の時間（本物の Docker）:** 動いている hub に対する `stop` の、始めから結果の行までの時間を、利用者の側で測って記録する（合否の基準にしない）。58 秒（`StopBudget` + 10 秒）は POST を送る時からの期限で、コマンドの始めからの時間ではない。結果の行と終了コードを見る。起動の途中の hub を待つ時間（〔Y4 = (a)〕 で、既定で 140 秒まで。`ready_timeout` が上限なら 410 秒）は別に記録する。前提は 1 の docker と同じ（M4）。
3. **眠りと idle（macOS。〔Y3 = (c)〕）:** `idle_timeout = "2m"` で hub を起動し、Mac を 10 分ほど眠らせる。起きた後、idle の行の時刻が、起きた時刻の直後（見張りの間隔、30 秒以内）であること。時刻を手で戻す確かめは、システムの設定の変更なので行わない。
4. **GUI の host での PATH の補完:** M4（仕様 §12 の M4）。host が起動した relay と hub で、補ったフォルダの `docker` が使われることを見る。`op://` を使う確かめは本物の `op` を呼ぶので、ユーザーの確認が要る（D18）。端末から実行した `doctor` は、host の環境を見ない。
5. **`hub.log` の量:** M4（U3）。本物の host で使った後の大きさを記録し、回転を決める材料にする。

- **P8 で手順書に入れた形（2026-12-09。`docs/dev/manual-test/` の §6）:** exec の 1 と 3 は #53〜#56（偽 upstream。いま行える）、docker の 1、2、4、5 は #57〜#60（M4）。オーケストレーターの決め（§15.3）。
  - 1 の kill -9 は、記録か health の pid だけを根拠にしない。専用の state home に、自分で起動した hub に限り、起動の直後に key、pid、開始時刻を控え、送る直前の2回の照らしの両方で、その控えと、`meta.json` の `hub_pid`、health（HTTP 200 で、その key）の `pid`、実行ファイル、開始時刻、fd 3 がその state dir の `hub.lock` であることを比べてから送る。最後の照らしの後にも、pid が使い回される隙間は 0 ではない。自動のテスト（P9。#82）は、テストの hub が自分に SIGKILL を送る形で、同じ場面を確かめた（§11.1 の注）。kill の直後の手がかりは `meta.json` にあり、`leftovers` は次の結びつけた hub が起動してからできる。M3 の知らせには `docker rm -f` が出ないが、hub のログには、hub 自身の後始末の `docker rm -f did not confirm ...` の WARN が出うる（D97）。
  - 3 の時間（2 分 30 秒、起きた後の 30 秒）は目安で、見張りの時刻と後始末の時間は保証されない（§4.4 の注）。idle の行は、listener を閉じた後、upstream を止めて記録を書く**前**に出る。今回の idle の行、lock の解放、`upstream.state=none` を、この順に見て、実時刻を書き留める。ログからは、どちらの時計で idle になったかは分からない。
  - 4 は、`op://` のない定義で行い、補ったフォルダにだけある `docker` が relay を通して使えることを見る。relay が起動した hub は補った環境を受けるので、`hub.log` に `added directories at the end of PATH` の行は出ない（§8.2 の注）。5 の大きさは `doctor` で読む（きれいに止まった key は `ps` に出ない）。

## 11.7 macOS

- `OpenPrivate`、`ProbeLock`、pid の存在の確かめ、idle の見張り、`/_relay/stop`、`stop` は、`scripts/test-darwin.sh` で確かめる。プロセスと signal を扱う PR は `--race` も付ける（CLAUDE.md）。socket は `t.TempDir()` の下の 0700 のフォルダ。
