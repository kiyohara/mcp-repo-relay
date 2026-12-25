# 9. 実装の分け方

## 9.1 PR の一覧

| PR | ブランチ | 触るファイル | 依存 | テストの置き場所 | 完了条件 |
|---|---|---|---|---|---|
| P | `m1-procenv` | `internal/procenv/`（新規: `doc.go`、`procenv.go`） | - | `internal/procenv/procenv_test.go` | §2.2 の宣言どおり。§2.3 の各行がテストにある |
| A | `m1-config` | `internal/config/`、`go.mod`、`go.sum` | - | `internal/config/*_test.go`、`internal/config/testdata/` | §3 の検証の各行と、§4.2 の A の行 |
| B | `m1-secret` | `internal/secret/` | - | `internal/secret/*_test.go` | §4 の表と、§4.2 の B の行 |
| C | `m1-upstream-exec` | `internal/upstream/`（`doc.go`、`upstream.go`（`Upstream`、`Options`、`Env`、エラーの型、ready の確認、`PickLoopbackPort`）、`exec.go`、`main_test.go`（`fakeupstream.RunIfChild` と、自前の子の役）） | - | `internal/upstream/exec_test.go`、`upstream_test.go` | §2.4 と、§8 の exec の行 |
| D | `m1-hub-server` | `internal/hub/`（`doc.go`、`server.go`、`socket.go`） | - | `internal/hub/server_test.go`、`socket_test.go`（helper の `testSocketPath` もここ） | §6 と、§8 の Server の行 |
| E | `m1-fakedocker` | `internal/testutil/fakedocker/`（新規）、`docs/dev/test-doubles/`（冒頭の表に1行と、末尾に新しい節） | - | `internal/testutil/fakedocker/fakedocker_test.go` | §5.3 の表の各行 |
| F | `m1-upstream-docker` | `internal/upstream/`（`docker.go`: `DockerSpec`、`StartDocker`、`CheckDockerImage`。`main_test.go` に `fakedocker.RunIfChild` を足す） | C、E | `internal/upstream/docker_test.go` | §2.4、§5、§5.2 と、§8 の docker の行 |
| G | `m1-hub-run` | `internal/hub/`（`run.go`、`main_test.go`（`fakeupstream.RunIfChild` と、標準の logger の見張り）） | P、A、B、C、D | `internal/hub/run_test.go` | §7 の順番。**exec で M1 の完了条件のテストが通る。** `kind = "docker"` は、H が入るまで `PhaseUpstream` と `errors.ErrUnsupported` を返す（H、PR #21 が、この分岐を docker の実装に置き換え、`TestRunDocker` を消した）。PATH のログ（§8）。`PhaseCleanup` への振り分け（§6.3）を実装する（模したテストは G の `TestRunLeft`、本物の失敗は H）。`TestMain` の標準の logger の見張り（§8） |
| K | `m1-readme` | `README.md`、`docs/dev/manual-test/`、`docs/dev/test-doubles/`（題、冒頭の「どちらも…」の文と表、§5） | E（同じファイルを触る）。メモの直し（`m1-memo-fixes`）の merge の後。コードには依存しない | - | §10.2 の全部（README の外の分も）。CLAUDE.md の変更の案は、PR の本文に書く |
| H | `m1-hub-run-docker` | `internal/hub/`（`run_docker.go`、`run.go` の分岐、`main_test.go` に `fakedocker.RunIfChild` を足す）、`README.md`（冒頭の Status と §12 の、M1 の状態だけ） | F、G、K | `internal/hub/run_docker_test.go` | docker でも完了条件のテストが通る。§7 の 3 と 4。後始末の失敗が `PhaseCleanup` になること（§8。`rm_fails`） |
| I | `m1-hub-cli` | `internal/cli/`（`main_test.go` を含む）、`cmd/mcp-repo-relay/main.go` | G | `internal/cli/cli_test.go` と、標準の `log` のテスト（置くファイルは I に任せる。`internal/cli/` の `_test.go`。hub の役と upstream の役も） | §7 の CLI と終了コード（0〜4）。標準の `log` の向け先（`internal/cli` の `hub` の入口。`main.go` ではない）と、そのテスト（D34。§8 の「I のテスト」）。`scripts/build-darwin.sh` のバイナリで、偽 upstream を相手に手で動かして確かめる |

- **第1波（6本を並行）:** P、A、B、C、D、E。触るファイルが重ならない。**2026-11-30 に6本とも merge 済み**（PR #7〜#12）。
- **第2波（3本を並行）:** F、G、K。契約のずれは G で初めて出るので、G は第1波の merge の直後に始める。K は、このメモの直し（`m1-memo-fixes`）が merge されてから始める（§10.2 を README に写すため）。第2波と並行して、`m1-memo-fixes`（このメモ）、`m1-race`（race detector。U4。PR #14）、`m1-hub-closed-early`（`TestUpstreamClosedEarly` の不安定の直し。PR #15）、`m1-config-followup`（A の後追い。触るのは `internal/config/` だけ。§9.3 の A）が進む。
- **第3波（2本を並行）:** H、I。実装は並行するが、**merge は I を先に、H を最後にする**（H が README の M1 の状態を直すため。§10.2）。
- **結果（2026-11-30）:** 第2波と第3波もすべて merge 済み。PR の番号は、G が #17、F が #18、`m1-config-followup` が #19、K が #20、H が #21、CLAUDE.md の M1 の決まり（`docs-claude-md-m1-rules`）が #22、I が #23（I を #23 で先に、H を #21 で最後に merge した）。`m1-memo-fixes` は #16、`m1-race` は #14、`m1-hub-closed-early` は #15。M1 の完了は 仕様 §12。この節の表と下の §9.3 は、依頼したときの決まりを残し、各 PR の「結果」を添えた。
- `go.mod` と `go.sum` を触るのは A だけ（MCP Go SDK は、すでに直接の依存）。`.golangci.yml` と CI の workflow は、表のどの PR も触らない（CI の workflow は `m1-race` が変える）。README を触るのは K と H だけ（例外: `m1-race`（PR #14）が 仕様 §14.2 を変える）。`TestMain`（`main_test.go`）と `doc.go` は、表に書いた PR が作り、後の PR が書き足す。
- **README への反映は、hub の組み立て（G）から外して、K にした。** 文書だけで、G のコードと触るファイルが重ならず、G のレビューが組み立てに集中できる。決定は出そろっているので、コードを待たずに書ける。
- **`procenv`（P）は、単独の PR のままにする。** B か D に同梱すればレビューが1回減るが、(1) PATH の解決は、本物の `op` に届くかどうかを左右する箇所（D20）で、規則（§2.3）だけを見るレビューにしたい。(2) B と D は第1波の中でレビューが重い2本で、同梱すると、関係のない指摘で `procenv` の merge が遅れ、G が始められない。(3) 宣言は3つで、依頼もレビューも短く済む。

## 9.2 どの PR にも共通の決まり

- **PR #6（このメモ）を main に入れてから依頼する。** 実装の PR は、このメモを触らない。§2 の契約や、ここに書いた決まりを変えたくなったら、実装の前に報告する（メモは作者が直す）。
- エラーの文言: 英語。小文字で始め、末尾に句点を付けない。値（secret、§4.2 の冒頭の「出さない」値、子の出力）を入れない（`config` 自身のエラーは、どの値も入れない。§3）。package 名の接頭辞は付けない（包む側が文脈を足す。CLI が先頭に `mcp-repo-relay: ` を付ける）。
- 公開する名前には、doc comment を書く（§2.2 の宣言のままでは、リポジトリの lint で doc comment の指摘が出る【レビューの実測】）。
- **secret と upstream のバイト列（第1波で決まったこと。例外なし）:** hub 自身が書くもの（ログ、エラー、応答）に、(a) token を書きうる config の値（`[inject.headers]` と `[inject.env]` の値、`args` の各要素。原文も展開した後も）と `env:` の参照の名前、(b) secret、(c) upstream が決められるバイト列（応答の中身、upstream が送ったヘッダ、それを引用する Go のエラーの文言 `err.Error()`）を出さない。`image`、`command`、`path`、`ready_path`、port、timeout、コンテナの名前、キーの名前、形の正しい `op://` の参照は出してよい（範囲の正本は §4.2 の冒頭。出さない実装も決まりに反しない）。`Redactor` には頼らない。**upstream のバイト列を引用しうるエラー**（`net/http`、transport、parser など、このリポジトリの外のエラー）をログに出すときは、`err.Error()` を出さず、固定の分類の文字列と型の名前だけにする（`internal/hub/server.go` の `proxyError` が手本）。このリポジトリの package が返すエラー（`upstream` の `ErrLeftBehind` を包むエラー（pid、コンテナ名）、`secret.Error`、`config.Error`）は、文言に値を入れない決まり（§9.2 の上の行）なので、その文言はログに出してよい（§6.3 の後始末の失敗のログ）。`secret.Error.Detail` は `op` の stderr で、upstream のバイト列ではないが、伏せられない表示専用の値として §4.1 の1行にだけ出す。細部は §4.2、§6.3（D34）。
- `scripts/dev.sh check` を通す。A と K 以外は `scripts/test-darwin.sh` も通す。`m1-race`（PR #14）が入れば、`check` が Linux で `-race` もかける（PR #14 は merge 済み。いまの `check` は race も含む）。入るまでは、自分の package に `-race` を1回かける（§8）。作者とは別のワーカーがレビューする。
- **第2波から: 食い違ったときの優先は、main のコード、依頼文、このメモの順**（第1波のコードはレビューを経て merge 済み）。食い違いは報告に書く。
- 下の「任せる」は、担当者が決めてよい点。決めた内容は、PR の本文に1行ずつ書く。

## 9.3 PR ごとの決まりと、任せる点

**P（`m1-procenv`）**
- 決まり: §2.3 の全部（空の `name`、PATH がない場合と空の場合の扱い、`CleanPath` の `removed`、要素がすべて除かれたときに `PATH=` が残ること）。ログは出さない（`removed` を返すだけ。出すのは `hub.Run`）。
- 任せる: 内部の構成。
- **結果（PR #7、merge 済み）:** メモの抜け2つは、作者の読みで決まり、§2.2 と §2.3 に入れた（`PATH=` は空の要素1つ。`filepath.Join` で畳む）。自分のプロセスの PATH を読まないことは `TestLookPathIgnoresProcessPath` が固定している。G の warn に残った要素の数を足すこと（§2.1）は、このレビューから。

**A（`m1-config`）**
- 決まり:
  - fixture は §3 の種類の一覧。
  - duration の書式は Go の `time.ParseDuration`（`"30s"`、`"30m"`）。
  - `Problems` の並び: 構文エラーは、その1件だけ。それ以外は、`Key` のバイト順、同じ `Key` の中は `Message` のバイト順。
  - `Error()` は、1行に1件。`<source>: <key>: <message>`（構文エラーは `<source>:<line>: invalid TOML syntax`、行が分からなければ `<source>: invalid TOML syntax`）を改行でつなぐ。
  - `Headers` の「名前順」は、`http.CanonicalHeaderKey` に通した名前のバイト順（`Name` は書かれたとおりのまま）。`Env` は名前のバイト順。
- 任せる: 個々の `Message` の文言（§9.2 の方針の中で）、`Template` の内部の形、`testdata` の構成。
- **結果（PR #8、merge 済み）:** 空の `image` と `command` を断る、空白と制御文字は Unicode の区分、kind が不明なら kind に依る検査を飛ばす、`Problem.Key` の形（§2.2）、キーの名前はエラーに出す（U5）。§3 の「16進40桁」「行番号が合う」「10 種類」は直した。
- **A の後追い: `m1-config-followup`**（`internal/config/` だけ。オーケストレーターの判断、2026-11-30。§3.1）: (1) `image`、`command`、`args` の NUL を断る（D35）。(2) `path` と `ready_path` の `%` を断る（D36）。(3) `Template.String()` の doc comment（「ログに出してよい」）を、§2.2 のとおり「ログとエラーに出さない」に直す。`Template` に `fmt.Formatter` や `slog.LogValuer` は足さない（M1）。G と並行してよい（G は `path` をそのまま渡すだけで、この PR の挙動に依らない）。**結果（PR #19、merge 済み）:** 3点とも入った（`validate.go` の `msgNUL`、`msgPathPercent`、`template.go` の doc comment）。

**B（`m1-secret`）**
- 決まり:
  - 期限切れと取り消しの signal は、`op` の process group に送る（SIGTERM、`KillGrace` の後の SIGKILL とも）。
  - `EnvProvider` は、同じ名前が複数あれば最後のものを使う（`procenv.Get` と同じ。B は `procenv` を import しないので、自分で書く）。
  - `Redactor` と `Value` のゼロ値は、§2.2 のコメントのとおり（行の中の一致、改行を含む値は行に分ける、8 バイト未満は対象外、同時の `Write`、ゼロ値の `Reveal()` は `""`）。
- 任せる: `Detail` の整形の細部、`Kind.String()` の文言、stdout の上限超えの見つけ方、64 KiB を超える行を置き換える文言。
- **結果（PR #10、merge 済み）:** signal は自前で group に送る（§4）。取り消しと期限切れでは、`op` の後に group に残りがあれば SIGKILL、成功の経路では kill しない（オーケストレーターの判断。M4 で見る）。`env:` の参照はエラーに写さない（オーケストレーターの判断。§4.2）。`WaitDelay` は `KillGrace` + 1s のまま（M4）。`Detail` は `Error()` に入れない（G がログに出す。§4.1）。代役 `fake-op`（§8）。

**C（`m1-upstream-exec`）**
- 決まり:
  - `Options` や spec が不正なとき（`ReadyPath` が空、`ReadyTimeout` が 0 以下、`Port` が 0、`Path` が絶対パスでない）は、何も起動せずに `*StartError`（`StageSpawn`）を返す。
  - `ExitError.Signal` は、`syscall.Signal` の `String()` の値（`syscall.SIGKILL.String()` など。テストも、この式と比べる）。
  - `Output` の書き方、`cmd.WaitDelay` と、そのときの `Err()`、`Done` の後の `Stop`、`ErrLeftBehind` は、§2.4。`ErrLeftBehind` の宣言は `upstream.go` に置く（F も使う）。`ErrLeftBehind` を包むエラーの文言に、pid を入れる。
  - 偽 upstream にない動きのテスト（環境を返す、redirect を返す、出力を持ったままの孫を残す）は、`main_test.go` に自前の子の役を足して行う（§8）。偽 upstream は変えない。
- 任せる: ready の確認の実装、group に残りがないことの確かめ方、`WaitDelay` の値（F が同じ値を使えるように、package の中の定数にする）、ログの項目（§2.4 の「出してよいもの」の中で）。
- **結果（PR #12、merge 済み）:** `WaitDelay` は 500ms（`waitDelay`）。ready の確認は `http.Client` を使わない。group の確かめ方と、reap の後の signal の規則（§2.4。残る窓は U3）。分からないときは「残っている」に倒す。取り消しのエラーは `*StartError` ではない。`Output` は包む。`Env` を型で守る変更（§2.2 の宣言の変更）は M1 では入れない（オーケストレーターの判断）。CI で 10 回に 1 回落ちた port の衝突は、テストの側で直した（§8）。F が使う非公開の部品は PR #12 の本文の「For the next PRs」（`waitReady`、`readyTarget`、`outputWriter`、`waitDelay`、`cleanupMargin` など。harness と `signalRecorder` は `exec_test.go`）。

**D（`m1-hub-server`）**
- 決まり:
  - §6 の全部（`pr.Out.Trailer = nil`、health への `GET` 以外は 405、`ErrorLog` の行き先、`Activity()` が数えるもの、親フォルダがないときのエラー、`CloseIdleConnections`）。
  - テストは `package hub`（内部のテスト）に置く。G と H が同じ helper を使えるようにするため。
  - socket のテスト用の helper は `testSocketPath(t testing.TB) string`（`socket_test.go`）。`t.TempDir()` の下に 0700 のフォルダ `s` を作り、`<フォルダ>/h.sock` を返す。OS の上限を超えていたら、理由つきでテストを失敗させる。
  - `UpstreamDone` の2つの確認は、別々に試す（§6.3）。SSE のテストのやり方は §8。
- 任せる: `Drain` の実装（応答中の数え方と、取り消し方）、エラーの本文の `message` の文言、ログのレベル。
- **結果（PR #9、merge 済み）:** §6 に入れた（`Drain` の約 1s、`Activity` の定義、dial を断ったら 503、停止中を優先、trailer、101、4つ目の検査と順番、macOS の 103 バイト、転送の失敗のログと `ErrorLog` の固定の1行）。標準の `log` の経路は I に回した（D34）。G と H は、D のテストの helper（`startHub`、`testHub`、`startUpstream`、`requireNoSecret`、`logBuffer`、`startBrokenUpstream` など。一覧は PR #9 の本文の「For the next PRs」）を使い回し、同じ名前を宣言し直さない。

**E（`m1-fakedocker`）**
- 決まり:
  - **`docs/dev/test-doubles/` の新しい節は、末尾に §6 として足す。既存の節の番号を変えない**（CLAUDE.md と README が「§1.1」「§2.3」「§3」を指している）。冒頭の表に1行足し、「偽の `docker` コマンドは、ここにはない」の1文を直す。§5 は触らない（K が直す）。
  - 偽 upstream は変えない。`fakeupstream.Main` は、自分で listen し、期待する `Authorization` を自分のプロセスの環境から読むので、そのままは使えない。`fakeupstream.NewHandler` を使い、引数の規則は写す。
  - 環境変数の名前: `FAKE_DOCKER_BIN`（shim が起動するテスト用バイナリ）、`FAKE_DOCKER_STATE`、`FAKE_DOCKER_CALL_LOG`、`FAKE_DOCKER_FAIL`、`FAKE_DOCKER_READY_DELAY`、`FAKE_DOCKER_MAX_LIFETIME`。
  - `crash_after` は `FAKE_DOCKER_FAIL=crash_after=<duration>` と書く。helper は、`SetFail(kinds ...FailKind)`（複数を渡すと、カンマでつなぐ。引数なしで解除）と別に `SetCrashAfter(d time.Duration)` を持ち、両方を設定したら1つの `FAKE_DOCKER_FAIL` にまとめる。
  - `rm_fails` と、`BinDir()` / `Path()` が絶対パスを返すことは、§5.3。
  - `FAKE_DOCKER_READY_DELAY` の間: 状態はすぐに書き、`docker port` は成功する。port は bind してあるが、遅延が過ぎるまで接続を受け付けない（ready の `GET` は、1回ごとの期限で失敗する）。F の「ready の時間切れ」のテストが、これに乗る。
- 任せる: 状態のファイルの形式、helper の内部、`docker stop` が待つ間隔。
- **結果（PR #11、merge 済み）:** レビューの後に4点を直した（オーケストレーターの判断。§5.3）: `exit_early` と `READY_DELAY` の両方で「`docker port` は成功したが ready の前に終わる」場面を作る。`crash_after` の起点は最初のリクエストに応答した後。`--port` を省いたら 8082 とみなして `-p` と比べる。`docker stop -t 0` は 64 で、`-t` が上限として効くことをテストで見る。メモにない helper と細部も §5.3 に入れた。`docs/dev/test-doubles/` の題、冒頭の文、§5 は K が直す。

**F（`m1-upstream-docker`）**
- 決まり:
  - `CheckDockerImage` が使う field（§2.2）。`docker stop -t` の秒（§5）。失敗の後始末で `rm -f` を繰り返すこと（§2.4）。`Stop` は、どの経路でも最後に `rm -f`（§2.4）。
  - `docker run` が ready の前に終わったとき: 終了コード 125 は `StageSpawn`、それ以外は `StageExited`。どちらも `Err` は `*ExitError`。
  - image がないときの案内文は持たない（H が持つ。§7）。
  - `rm -f` の終了コードを必ず見る。やり直しても 0 にならなければ、`Stop` と、起動の失敗のエラーは `ErrLeftBehind` を包み、文言にコンテナ名を入れる（§2.4）。`rm_fails` のテストを置く（§8）。`docker run` の CLI にも、C と同じ `cmd.WaitDelay`（`waitDelay`、500ms）を設定する。
  - **`docker run` の CLI の process group に signal を送るなら、C と同じ規則**（reap の後は、group に member がいると確かめてから送る。C の `signalGroup` を通す。§2.4）。
  - ready のループ: 接続の EOF と reset も「待って繰り返す」として扱う（§2.4。偽の `docker` ではこの形は出ないので、偽物で通っても安心しない）。
  - `main_test.go` の `TestMain` に `fakedocker.RunIfChild()` を足す（標準の logger の見張りより前）。`f.Env(...)` を `CLIEnv` に渡し、名前で実行する前に `f.RequireFirstInPath`。（「`docker` が PATH にない」テストは F ではなく H が持つ。§8）
  - `Stop` の直後に `f.Containers()` が空であることを見る。
  - **「port は得られたが ready の前に終わる」**は、`SetFail(FailExitEarly)` + `SetReadyDelay(d)`（`d` は 300ms〜1s）で作る。期待値は `StageExited`。あわせて、**`StartDocker` が戻るまでの時間が `ReadyTimeout` より十分短いこと**も見る（`ReadyTimeout` は `d` より数秒長くする。stage だけでは、`ReadyTimeout` の後でまとめて `Done` を見る実装を見逃す）。`exit_early` だけなら、port の段階の終了（`StageExited`）。
  - `crash_after` は最初の応答（ready の `GET`）から数える。`SetReadyDelay` と重ねない。値は 100ms 以上。
  - `docker stop -t` は 1 以上（`-t 0` は偽物で 64）。`-p` のコンテナの port と upstream の port を揃える（`--port` がなければ 8082）。docker の upstream の `args` に `--listen-host` を付けない。
  - 偽物に合わせた期待値を置かない: ready の遅延の間の失敗の形、SIGKILL された `docker run` の終了コード（偽物では -1）（§5.3）。
  - テストの port の衝突には、C の harness のやり直し（`exec_test.go` の `run`）を使える。
  - 後始末の全体の期限（`StopGrace` + 30s、最後の `rm -f` に 10s を取り置き、期限で `ErrLeftBehind`。D37。§2.4）。ready の確認の URL は `url.URL{Scheme, Host, Path}`（D41）。
  - race のもとでの時間（D42。§8）: 時間に余裕のないテストは、`StopGrace` を 2 秒以上、時間の上限を 10 秒程度にする。
- 任せる: `rm -f` が 0 以外のときの待ち方と回数、`docker port` を繰り返す実装。
- **結果（PR #18、merge 済み）:** 決まりのとおり。D37 の後始末の期限は、内訳と、SIGKILL の後の CLI の待ちに取り置きから最低 500ms を借りる例外を含めて §2.4 に入れた。port の待ちと ready の待ちは `ReadyTimeout` の1つの予算（§5）。起動の前に、コンテナの名前の形、image、label のキー、`ContainerEnv` の名前も検証する（§5）。ready の確認の URL は `url.URL{Scheme, Host, Path}`（D41。C の `readyTarget` を直した）。image をログに出さない。

**G（`m1-hub-run`）、H（`m1-hub-run-docker`）、I（`m1-hub-cli`）、K（`m1-readme`）**
- 決まり: §7 と §8（G、H）。§7 の CLI（I）。§10.2（K）。G と H は README の本文を触らない（H は、M1 の状態の行だけ）。
  - G: `CleanPath` の `removed` のログ（§2.1。メッセージと `removed` の名前は、書いてあるとおり。除いた数と残った数の属性も出す）。`PhaseCleanup` への振り分けと、そのログ（§6.3）。G は差し替え口で模した後始末の失敗のテスト（`TestRunLeft`）を持ち、本物の失敗（docker の `rm_fails`）は H が持つ（§8）。
  - H: 後始末の失敗のテスト（§8。`rm_fails`）。
  - G: `main_test.go` に、自前の子の役（環境を返す exec の upstream）を足してよい（§8 の PATH のテスト。偽 upstream は変えない）。
  - **G と H のログとエラー（§4.2。PR #8、#9、#10、#12）:**
    - `*config.Config`、`config.Pair`、`config.Template`、`[]config.Template`、`Template.String()`、secret の `Error.Ref`、`ExecSpec`、`DockerSpec` を、ログ、エラー、`%v`、`%#v` に渡さない。
    - upstream が決められるバイト列を出さない（D34）。`Server` の Logger は `Redactor` を通らないが、`Server` は upstream のバイト列を出さないので、それでよい。
    - **`Redactor` に渡すのは、解決した secret だけ**（U6。PR #9 のレビューと D の PR の本文の「展開した値も入れる」は採らない。§4.2）。
    - 漏れのテストに、検証を通る config のヘッダの値と `args` にダミーの token を直接書いた場合を足す（§8）。
  - **G の `hub.Run`（§4.1、§7。PR #8、#10、#12）:** `Resolver.Check` を必ず通す。`KindUnavailable` は `PhasePrecondition`。`op` を探さないときは `OpProvider{}`（`Path` は空）のまま登録してよい。`PhaseSecrets` に振る前に `Run` の `ctx` を先に見る。`KindFailed` は `Detail` と `ExitCode` を error のレベルで1行出す（**`ctx` を見た後に出す。止められた結果の失敗では出さない**。PR #17）。`StartExec` のエラーは `ErrLeftBehind` を先に見る（取り消しは `*StartError` ではない）。`CheckSocketPath` のエラーは、すべて `PhasePrecondition`。`Drain(5s)` は最大で約 6s。`Template` には constructor がないので、テストは TOML を `Parse` して `Config` を作る。`Expand` の `lookup` は、`Headers` では secret だけ、`Env` と `Args` では `RefPort` にも答える。URL は自分で作らず、`path` と `ready_path` はそのまま渡す（`%` は config が断る。D36）。展開後の `[inject.env]` の値の NUL は `PhaseSecrets`。`Serve` の失敗と upstream の終了が同時なら `PhaseRuntime`（§6.3）。テストの Logger は JSON と text の両方（`slog.NewMultiHandler`）で、漏れの検査は両方の全文を見る。差し替え口 `runHooks` は `startExec` と `newResolver` を持つ（PR #17）。`stopTimeout` と `runWait` は exec の数字だった（D37。H、PR #21 が kind ごとにした。§2.4）。exec の子の最終の環境の `PATH` の掃除（D38。PR #17 で実装済み）。
  - **G のテスト（§8）:** `TestMain` の標準の logger の見張り。`slog.SetDefault` を呼ばない。D の helper を使い回す（§9.3 の D）。socket を使うテストの名前は短くし、収まらなければ `os.MkdirTemp`（U7）。exec の port の衝突の扱い（§8）。「upstream が余分なバイト列を書く」テストは G ではなく I が持つ。
  - **H:** F の決まりのうち、偽の `docker` の使い方（`RunIfChild`、`RequireFirstInPath`、`crash_after` と `SetReadyDelay` を重ねない、`-t`、port、`--listen-host`、偽物に合わせた期待値を置かない）は、H にも当てはまる。`PhaseRuntime` のテストの `crash_after` には、ready の後の `Run` の組み立て（listen など）の分の余裕（500ms〜1s）を持たせる。`[inject.env]` の名前は `-e NAME` でコマンドライン引数に出る（U5）。
  - **H への申し送り（PR #17、#18 のレビュー。オーケストレーターの判断、2026-11-30）:**
    - `CheckDockerImage` は、`ctx` の取り消しでも `*StartError`（`StagePreflight`。`ctx.Err()` を包む）を返す。`PhasePrecondition` に振る前に、`errors.Is(err, context.Canceled)`（と `Run` の `ctx`）を先に見る（`image inspect` の最中の Ctrl-C で、終了コードが 0 ではなく 1 にならないように）。→ **PR #21 のレビューで、`Run` の `ctx` だけを見る形に狭めた**（§7。オーケストレーターの判断）。
    - 「image がない。`docker pull <image>` を実行する」の案内は、docker を起動できないエラー（`fs.ErrNotExist`、`fs.ErrPermission` を包むもの）には出さない。→ H は `syscall.Errno` を包むかで見分けた（§7）。
    - port の待ちと ready の待ちは、`ReadyTimeout` の1つの予算（§5）。
    - 「`docker` が PATH にない」テストは H が持つ（§8）。
    - `stopTimeout` と `runWait` を kind ごとにする（docker の後始末は `StopGrace` + 30s。D37）。`runHooks` に docker の口を足し、`prepare` に `LookPath("docker")` を足す。起動の後の終わり方は、すべて G の `finish` を通す。
    - 展開後の `[inject.env]` の値の NUL は、`-e` で渡す前に断る（G と同じ検査。§7 の 6）。
    - docker では、子の環境の `PATH` に2回目の `CleanPath` をかけない（`CLIEnv` は手順 1 で掃除した hub の環境そのまま。`ContainerEnv` の `PATH` は config が断っている。D38。§2.1）。
    - G のテストの Logger は JSON と text の両方（`slog.NewMultiHandler`）で、漏れの検査は両方の全文を見る（PR #17）。H も、docker の経路に同じ検査をかける。
    - `internal/hub/doc.go` に `Run` を説明する段落を足す（PR #17 のレビュー）。
    - race のもとでの時間（D42。§8）: 時間に余裕のないテストは、`StopGrace` を 2 秒以上、時間の上限を 10 秒程度にする。
  - I: Phase から終了コードへの対応は §7 の表（0〜4）。**既定のログのレベルは Info**（§7。G の子の出力が Info のため。D40）。text の形を選ぶなら、G の漏れのテストが TextHandler でも動いていることが前提（PR #17 のレビューの必須 1）。`OnReady` は `Run` の goroutine で同期的に呼ばれるので、ブロックしない。`Run` の `Err` は `errors.Join` でありうる。I のテストは hub の役と upstream の役を起動し直すので、race のもとでは子ごとに約 1 秒延びる（D42。§8）。時間の上限に余裕を持たせる。
  - **I: 標準の `log`（D34）。** `internal/cli` の `hub` サブコマンドの入口（`cli.Run` から届く所。`main.go` ではない）で、`hub.Run` の前に、`log.SetOutput` を「中身を出さず、固定の1行だけを出す writer」に向ける。`slog.SetDefault` は使わない。テストは §8 の「I のテスト」（I が持つ。G ではない。hub の役は `cli.Run` を呼び、upstream の役も同じテスト用バイナリ）。
  - **K:** §10.2 の全部（README の外の分も）。
- 任せる: 子の出力を slog に流す writer とレベル（G。G は Info の `upstream output`）。exec の `Run` のテストの port の衝突の扱い（G。§8）。PATH の warn の数の属性の名前（G。§2.1。G は `removed_count`、`remaining_count`）。CLI のログの形（I。text か JSON か）。複数行の `*config.Error` の接頭辞の付け方（I。§7）。標準の `log` の固定の1行の行き先と文言（I。§6.3。置く場所は決まっている）。README の文面の細部（K。§10.2 の内容の中で）。
- **G の結果（PR #17、merge 済み）:** exec で完了条件のテスト（`TestRunFlow`）が通った。細部は §10.1 の「G の実装の細部」の行と、§2.1、§4.2、§6.3、§6.4、§7、§8 に入れた。名前: 差し替え口 `runHooks`、secret の値を出す関数 `lookup.all`、起動の後の終わり方を決める `finish`、模した後始末の失敗のテスト `TestRunLeft`。
- **K の結果（PR #20、merge 済み）:** §10.2 の全部を README と `docs/dev/test-doubles/`、`docs/dev/manual-test/` に入れた（D21〜D42）。レビューで、D36 の理由を「`%` の意味を決めていない」に寄せた（§3.1）。PR #19 の後に古くなったメモの3点（§3.1 の NUL の注、§11.2 の `Template.String()` と `path` の `%`）は、この改訂で直した。
- **H の結果（PR #21、merge 済み）:** docker で完了条件のテスト（`TestDockerFlow`）が通った。決めたことは §7（「H が決めたこと」）と D49、D50（仕様 §10 に入れなかった細部は §10.1 の第3波の表）: `${port}` は `upstream.port`、`StageReady` だけに port の案内、image の確認の最中の取り消しは `Run` の `ctx` だけで判定、docker を起動できないときは案内なし、`Upstream.Stop` を待つ時間は kind ごと（exec 15s、docker 35s）、コンテナ名の乱数は `crypto/rand`。`run_test.go` を最小限だけ触った（`TestRunDocker` を消し、`runWait` を kind ごとに）。README の冒頭の Status と §12 の M1 を「完了」にした。漏れのテスト `TestDockerLeak` は、成功の経路の `args` も見る。
- **I の結果（PR #23、merge 済み）:** §7 の CLI の項（signal は `internal/cli` で捕まえる、SIGHUP、2回目以降の signal、SIGPIPE、stdout に書かない、stderr の行の2種類、接頭辞は行ごと）と、終了コードの補足（D47、D48）、§6.3 の標準の `log` の writer、§8 の「I の結果」とテストの注意。ログの形は text（Info。D40）。`scripts/build-darwin.sh` のバイナリで、偽 upstream を相手に手で動かして確かめた（`initialize`、`tools/list`、`tools/call`、SIGINT で終了 0）。
