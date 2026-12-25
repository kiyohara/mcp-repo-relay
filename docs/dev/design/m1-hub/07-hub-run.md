# 7. `hub.Run` の組み立て

順番。1〜3 は何も実行しない。4 だけが、secret の解決より前に実行するコマンドになる。

| # | やること | 失敗の Phase |
|---|---|---|
| 1 | `env, removed = procenv.CleanPath(RunOptions.Env)`（以後は、この `env` だけを使う。`removed` が空でなければ、ログに1行。§2.1）。`config.Load`。`Name` の既定値と形の検査 | Config |
| 2 | `Resolver.Check`（参照の形、`env:` の有無。**必ず通す**: `config` は `op://` だけの参照も通すので、形を見るのは `secret`）。`procenv.LookPath` で `op`（`op://` があるとき）、`docker` か `command` を解決。`hub.CheckSocketPath`（§6.4 の順番: パスの形、長さ、親フォルダ、既にあるか） | Config / Precondition。**ここまでの問題は、すべて集めて1回で返す**（`Err` は `errors.Join`。Phase は、Config の問題が1つでもあれば Config、なければ Precondition） |
| 3 | docker のとき、コンテナ名と label を作る（§5。D50） | - |
| 4 | docker のとき、`upstream.CheckDockerImage`（J4）。最中に `Run` の `ctx` が終わったら、nil で戻る（下の「H が決めたこと」） | Precondition |
| 5 | `Resolver.Resolve`（`SecretTimeout`）。失敗したら、Phase に振る前に `Run` の `ctx` を見る（§4.1）。`ctx` が終わっていなければ、`KindFailed` は `Detail` と `ExitCode` をログに1行出してから Phase に振る（止められた結果の失敗では出さない。§4.1） | Secrets（`Unavailable` は Precondition。`Run` の `ctx` が終わっていれば取り消し） |
| 6 | `Redactor` を作る。`${port}` の値を決める（exec は `PickLoopbackPort`、docker は `upstream.port`）。ヘッダ、環境変数、引数を展開する。展開後のヘッダの値を検査する（`CheckHeaderValue`）。**展開後の `[inject.env]` の値に NUL があれば、起動の前に断る**（G の実装。PR #17。H（PR #21）は、同じ関数 `expandEnv` を docker でも使う） | Secrets（`PickLoopbackPort` の失敗は Upstream） |
| 7 | `StartExec` か `StartDocker`（`ctx` は `Run` のもの。§2.4 のとおり、起動だけを区切る） | Upstream |
| 8 | `NewServer`（`UpstreamDone` に `Done()`）、`ListenUnix` | Listen（upstream を止めてから戻る） |
| 9 | `Serve` を始め、`OnReady` を呼ぶ。`ctx` と `Done()` を待つ | §6.3 |

- 起動の途中（4〜8）で `ctx` が取り消されたら、作ったものを止めて nil で戻る（後始末に失敗したら `PhaseCleanup`）。`StartExec` が取り消しで返すエラーは `*StartError` ではない（§2.4）。`errors.Is(err, upstream.ErrLeftBehind)` を先に見て、次に取り消しかを見る。main（`finish`）は、取り消しを `errors.Is(err, context.Canceled)` ではなく `Run` の `ctx`（`ctx.Err() != nil`）で判定する（4 の image の確認と同じ線。下の「H が決めたこと」）。
- ログとエラーに出してよいもの、出さないものは §4.2（`*config.Config` などを渡さない。upstream のバイト列を出さない。D34）。`ExecSpec`、`DockerSpec` も渡さない（§2.4）。**`hub.Run` は URL を自分で作らない**（G の実装。PR #17）: base の URL は `upstream.URL()` から、パスは `ServerOptions.UpstreamPath` と `Options.ReadyPath` に、escape せずにそのまま渡す（`%` は config が断る。D36）。URL を組み立てるのは C の `readyTarget`（`url.URL{...}`。D41）と D の `rewrite`（`URL.Path`）。
- **標準の `log` の出力先は `Run` の中で変えない。** CLI（I）が、`Run` より前に、中身を出さない writer に向ける（D34。§6.3）。`slog.SetDefault` は使わない。I の writer は、書き込みのたびに、固定の warn を1件出す（`source=standard_log` と `bytes` つき）。元に戻さない（§6.3）。
- 4 の時点の `DockerSpec` は、`DockerPath`、`CLIEnv`、`Image`、`Name`、`Labels` だけが入っている（`Args` と `ContainerEnv` は 6 で入る）。`CheckDockerImage` が使うのは、最初の3つだけ。
- 4 が失敗したときの案内文（「image が手元にないか、Docker が動いていない。`docker pull <image>` を実行する」の英語）を持つのは `hub.Run`（H）。`upstream` は `*StartError`（`StagePreflight`）を返すだけ。
- **H（PR #21）が決めたこと**（細部は §9.3 の H の「結果」）:
  - **4 の最中の取り消しは、`Run` の `ctx` だけを見て判定する**（`ctx.Err() != nil` なら nil）。`CheckDockerImage` が返すエラーが `context.Canceled` や `DeadlineExceeded` を包んでいるかでは判定しない。`image inspect` 自身の上限（10s）の時間切れなどを「止められた」と読むと、固まった docker が終了コード 0 の停止に化けるため。`Run` の `ctx` の期限切れも停止として扱う（secret の解決と同じ）。前の版の「`errors.Is(err, context.Canceled)` を先に見る」（§9.3 の H への申し送り）は、PR #21 のレビューで、この形に狭めた。
  - **4 の案内は、docker が実行されて「ない」と答えたときだけ**。docker を起動できない（起動のエラーが `syscall.Errno` を包む。ENOENT、EACCES、ENOEXEC）ときは、`the docker command could not be run: ...` で、`docker pull` の案内を出さない（docker のコマンドそのものの問題に `docker pull` を案内すると、利用者を誤った方向へ向けるため）。どちらも `PhasePrecondition`。errno のない起動の失敗（実際の環境では起きない、環境変数の NUL など）には案内が付く。
  - **`${port}` は `upstream.port`**（D49。§5）。docker では `PickLoopbackPort` を呼ばない。
  - **7 の docker の起動が `StageReady` で失敗したときだけ、固定の案内を足す**（D49）: ``the upstream may listen on another port inside the container than upstream.port, or may need more time to start: check that upstream.port is that port (for example, pass it with `--port ${port}` in args), and that ready_timeout is long enough``（その後ろに `: <元のエラー>`。`%w` で包むので、`errors.As` で `StageReady` を取り出せる）。定義の値は入れない。`StagePort` には足さない: `docker port` が答えるのは `-p` で公開した対応表で、中で誰が listen しているかに依らないので、port の食い違いは `StagePort` にならない。`StagePort` は、`docker port` が 127.0.0.1 の1行以外を返したか、`ReadyTimeout` までにコンテナができなかった場合で、port を確かめよという案内は原因から遠ざける（PR #21 の再レビュー）。exec と、ほかの失敗には足さない。
  - **`Upstream.Stop` を待つ時間は kind ごと**（exec 15s、docker 35s。§2.4）。hub が止まるまでの全体の上限は、既定で exec 約 28s、docker 約 48s（§6.3）。
  - `prepare`（2）が `LookPath("docker")` も行い、ほかの前提の問題と一緒に集める（`TestDockerCollect`）。起動の後の終わり方は、exec と同じく、すべて `finish` を通る。
- 子の出力を slog に流す writer と、そのレベルは G に任せた（G は Info の `upstream output`）。CLI のログの形は I に任せた（I は text。`slog.TextHandler` で stderr へ）。**CLI の既定のレベルは Info**（オーケストレーターの判断、2026-11-30。D40）。warn と error が stderr に出ないと、U1 と U2 の「ログに残す」が成り立たない（除いた PATH の1行は warn、後始末の失敗は error）。さらに、G は upstream の子の出力を Info（メッセージ `upstream output`、属性 `line`）で出す（PR #17）ので、既定が warn だと、起動の失敗（`StageExited`）の原因（`address already in use`、token の誤りなど）が利用者に見えない。
- 7 と 8 で、起動の失敗のエラーが `upstream.ErrLeftBehind` を包んでいるか、`Listen` の失敗の後の `Stop` がエラーを返したら、`PhaseCleanup` で返す（§6.3）。
- 終了コード（CLI）。3 と 4 は README §8 への追加:

| 終了コード | Phase | 意味 |
|---|---|---|
| 0 | （`Run` が nil） | 取り消しで止まり、後始末も済んだ |
| 1 | `Config`、`Precondition` | 設定や前提の誤り。何も起動していない（docker では `image inspect` だけ実行している）。コマンドラインの誤りも 1（I の実装。`--help` は 0） |
| 2 | `Secrets`、`Upstream`、`Listen` | 起動の失敗 |
| 3 | `Runtime` | 運転中に upstream が終わった。後始末は済んだ |
| 4 | `Cleanup` | **upstream の後始末に失敗した。プロセスかコンテナが残っているかもしれない**。`*hub.Error` を1つも含まないエラーと、知らない Phase も 4（D47） |

- **I の実装（PR #23）:** `exitCode` は、エラーの木（`Unwrap() error` と `Unwrap() []error`）を全部たどる。どこかに `PhaseCleanup` があれば 4。なければ、最初の `*hub.Error`（`errors.As` がたどる順）で決める。`*hub.Error` が1つもないエラー（`hub.Run` の契約の外）と、知らない Phase は 4（D47）: 1 や 2 は「何も起動していない」「後始末は済んだ」を意味し、分からない状態でそれを名乗ると、待つ側が残りを探さなくなる。4 なら、何も残っていなくても、待つ側の反応（残りを探す）は無害。専用の番号は足さない（起きないはずのことのために契約が増える）。表示（`printError`）は、終了コードとは別に、いちばん外のエラーの型で決める: `*hub.Error` でなければ、文言を出さず、固定の文言と型の名前だけ（`mcp-repo-relay: internal error: the hub ended with an error of type %T`。外の package の文言は upstream のバイト列を引用しうるため。D34）。`*hub.Error` なら、知らない Phase でも、その `Error()` を行ごとに出す（このリポジトリの package の文言）。そのため、`*hub.Error` を包んだだけのエラー（`hub.Run` は返さない）は、固定の1行を出し、終了コードは包まれた Phase で決まる。
- **終了コード 2 は、Go の runtime による終了（panic、fatal error、SIGQUIT）でも出る**（D48。ユーザーの決定、2026-11-30。§10.1）。このときは後始末がされず、upstream や socket が残りうる（PR #23 のレビューが、POST の後の `kill -QUIT` で、upstream と socket が残ることを確かめた。stack の dump に token の断片はなかった）。番号は変えない（D30 のまま）。hub の終了を待つ側（M2 の relay、M3 の `stop`）は、「1 以外の 0 でない終了では、upstream や socket が残っていることがある」として、残りを探す。
  - **注（2026-12-10。M4 の P5）:** M3 の `stop` は、hub の終了コードを受け取れない（hub は relay が切り離して起動する）ので、終了コードでなく記録で残りを知らせる形になった（`docs/design/m3-lifecycle.md` §0.3 の M1-9、§5.4、§7.3。PR #80。D76、D96）。消さない（D76）。

- **4 にした理由:** (1) 既存の割り当て（1、2、3）は「なぜ止まったか」を表す。後始末の失敗は「止まった後に、何かが残っているかもしれない」という別の種類の事実で、利用者が次にすること（残りを確かめて消す）も違うので、同じ番号に混ぜない。(2) 0〜3 の意味は変えずに、番号を1つ足すだけで済む（3 の次の空き番号）。(3) 元の原因が何であっても 4 を優先するのは、手で片づける必要があるのが、この場合だけだから。元の原因は、ログと `Err`（`errors.Join`）に残る。M2 の relay と M3 の `stop` は、4 を「残りを探して消す」きっかけに使える。
  - **注（2026-12-10。M4 の P5）:** M3 の `stop` は 4 を受け取らず（上の終了コード 2 の項の注）、残りを消さない（D76。知らせるだけ）。4 は、前景で動かした人、テスト、hub を起動した relay（生きている間）が受け取る（D82 の理由）。
- **採らなかった案:** 4 にするのを、後始末の失敗がなければ 0 になる場合（取り消しによる停止）だけに限り、起動の失敗（2）と運転中の終了（3）は、後始末に失敗しても番号を変えずに、ログにだけ残す。ユーザーの決定の文言（停止の途中の後始末）には、こちらのほうが近い。採らなかったのは、2 や 3 で終わったときに「残っているかもしれない」ことが終了コードから分からなくなるため。2 と 3 の意味そのもの（後始末が済んでいる場合の番号）は、どちらの案でも変わらない。こちらに変える場合に直すのは、§6.3 の「優先する」の1行と、この表の注記、§8 の H のテストの期待値（`rm_fails,crash_after` が `PhaseRuntime` になる）だけで、宣言は変わらない。
- CLI（J1）: `mcp-repo-relay hub --config <file> --socket <path> [--name <n>]`。`cli.Run(ctx, args, stdout, stderr)` は `ctx` を受け取る。`internal/cli` の `hub` サブコマンドの入口（`cli.Run` から届く所。`main.go` ではない。§6.3）で、`hub.Run` を呼ぶ前に、標準の `log` を中身を出さない writer に向ける（D34）。
  - **signal は、`internal/cli` の `hub` サブコマンドの入口で捕まえる**（D45。I の実装、PR #23）。`main.go` は `context.Background()` を渡す。前の版の「`main.go` が `signal.NotifyContext` で `ctx` を作る」は採らなかった。理由は D34 の置き場所と同じ: テストは `cli.Run` を直接呼んでテスト用バイナリを hub の役で動かすので、`main.go` に置くと、役のコードに同じ行を書き足すことになり、本番の配線を確かめない。D45 は `hub` の subcommand だけの決まりで、relay の止まり方は M2 で決める（README §12。PR #23 のレビューは、relay は hub と止まり方が違いうるので subcommand ごとに持つのがよい、と申し送った）。`cli.Run` の `ctx` は、テストのプロセスの中から取り消す口として残る。
  - **止まる signal は SIGINT、SIGTERM、SIGHUP**（D43。D22 の「SIGINT と SIGTERM」に足す。ユーザーの決定、2026-11-30）。SIGHUP は、前景の hub の端末（ssh、terminal のタブ）を閉じたときに届く。Go の既定では SIGHUP で即死し（終了コード 129 に当たる）、upstream（自分の process group にいて SIGHUP を受けない）と socket が残る（PR #23 のレビューがコンテナで再現した）。relay が hub を切り離して起動する（M2。README §6.2。§1）と、端末からは来なくなるが、足しておいて害はない。
  - **1回目の signal は、ログより先に `ctx` を取り消す**（stderr への書き込みが詰まっても、停止を待たせない）。**2回目以降の signal は、後始末が済むまで無視する**（D44。warn を1件ずつ出す: `already stopping; waiting for the cleanup of the upstream (SIGKILL would leave the upstream running)`）。後始末（`hub.Run` が上限で区切る。exec 約 28s、docker 約 48s）を必ず最後まで済ませるため。`signal.Stop` は呼ばない: `Run` が戻った後、プロセスが終わるまでに来た signal で、終了コードが signal による死に変わらないように。後始末が固まったときの強制終了の口（watchdog）は M3 で検討する（§11.2）。
    - **注（2026-12-10。M4 の P5）:** M3 で検討し、watchdog は作らないと決まった（D86。`docs/design/m3-lifecycle.md` §6.3）。SIGHUP の扱いも変えない（切り離した hub も SIGHUP で止まる。D43、D86）。
  - **SIGPIPE は、誰も読まない別の channel で受ける**（`signal.Notify(make(chan os.Signal, 1), syscall.SIGPIPE)`。D46）。Go は、fd 1 と 2 への書き込みが EPIPE になると SIGPIPE でプロセスを終わらせるが、SIGPIPE を Notify していれば、書き込みが EPIPE を返すだけになる。stderr の読み手がいなくなっても（`hub … 2>&1 | tee` で Ctrl-C を押し、`tee` が先に終わる）、hub が即死して upstream と socket を残さないため（PR #23 のレビューが再現: 終了 141 で、upstream と socket が残った）。停止の channel には入れない（Notify すると、どの fd の SIGPIPE も届く。クライアントが切れた socket への書き込みでも届き、クライアントの切断で hub が止まってしまう）。`signal.Ignore` は使わない（SIG_IGN は exec をまたいで子に継がれる。実測で、`Ignore` の後に起動した `sh` の `SigIgn` は `0x1000`、`Notify` の後は `0`）。
  - **stdout には何も書かない**（README §15 の「stdout は MCP 専用」を hub に当てはめた。`OnReady` は使わない。`hub.Run` が `hub is ready` を socket のパスつきでログに出す）。**hub が動いている間に自分で stderr に書く行は2種類**: slog の text の行（`time=… level=… msg=…`）と、`mcp-repo-relay: ` で始まるエラーの行（例外は、usage（`--help` とコマンドラインの誤り）と、Go の runtime による終了のときの panic や stack の dump）。`hub.Run` のエラーは、`*config.Error`（1行に1件）や `errors.Join`（1件に1行以上）で複数行になりうるので、**行ごとに** `mcp-repo-relay: ` を付ける（PR #8 で I に任せた点）。コマンドラインの誤りは `mcp-repo-relay: hub: <problem>` と usage で、終了コード 1。`--config` と `--socket` は必須（空も不足）。位置引数は、値を写さずに断る。
  - `RunOptions` は、`Env` に `os.Environ()`、`WorkDir` は空（hub の cwd）、`SecretTimeout` は 0（90s）、Logger は `slog.TextHandler`（stderr、Info）。
