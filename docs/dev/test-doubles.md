# テスト用の代役（op のモック、偽 upstream、偽の `docker` コマンド、偽の `git`）

M1（hub）と M2（relay）の自動テストで使う代役の使い方と、設計判断の記録。仕様の出どころは README §14.1（テストの書き方の制約）、§14.3（op のモック）と、調査メモ [m0-github-mcp-server.md](investigation/m0-github-mcp-server.md) の §3。

| 代役 | 置き場所 | 形 |
|---|---|---|
| op のモック | `internal/testutil/opmock/testdata/bin/op` と、Go の helper `internal/testutil/opmock` | bash のスクリプト（macOS 標準の bash 3.2 で動く） |
| 偽 upstream | `internal/testutil/fakeupstream` | Go の package。テストのプロセスの中でも、別プロセスでも動く |
| 偽の `docker` コマンド | `internal/testutil/fakedocker/testdata/bin/docker` と、Go の package `internal/testutil/fakedocker` | bash の shim が、テスト用バイナリ自身を `fake-docker` の役で起動し直す（§6） |
| race のもとでの子の扱い（代役ではなく helper） | `internal/testutil/raceexit` | Go の package。テストが起動する代役の子に `GORACE=atexit_sleep_ms=0` を渡す（`Entry`、`Env`。race つきのバイナリが終了コード 0 で終わるたびの約 1 秒の眠りを切る）。`RequireNoReport` は、harness が集めた子の出力に race の報告（`WARNING: DATA RACE`）があればテストを落とす。製品のコードを動かす役（hub の役、M2 の relay）には渡さない（README §10 の D42、§14.1） |
| 偽の `git` | `internal/testutil/fakegit/testdata/bin/git` と、Go の helper `internal/testutil/fakegit` | POSIX の sh のスクリプト（`git rev-parse --show-toplevel` だけ。§7） |
| `fake-op`（`internal/secret` 専用） | `internal/secret/testdata/bin/fake-op` | POSIX の sh の固定のスクリプト。op のモックにない動き（process group、任意の出力と終了コード、環境を返す）を試すためのもの。名前は `op` ではなく、絶対パスでだけ実行する（PATH に置かない）。op のモックの代わりではなく、ほかの package からは使わない |

op のモック、偽 upstream、偽の `docker` コマンド、偽の `git` は、どれも Go のないホストの Mac で動く。テストの実行中に `go` を呼ばない。`scripts/dev.sh go test ./internal/testutil/...` と `scripts/test-darwin.sh ./internal/testutil/...` の両方で通る。

`internal/testutil` を import してよいのは `_test.go` だけ（`testing` と MCP Go SDK が relay のバイナリに入らないように、`.golangci.yml` の depguard で検査している）。

## 1. op のモック

### 1.1 使い方

テストごとに `opmock.New(t)` で設定を作り、テスト対象のプロセスに環境変数を渡す。PATH の先頭にモックのフォルダが入るので、テスト対象は本番と同じ `op` provider のコードで、名前 `op` を解決する。

```go
m := opmock.New(t)                                       // fixture と呼び出しの記録を t.TempDir() に作る
m.SetSecret("op://Vault/Item/token", "github_pat_dummy") // 参照と値を登録する（値の決まりは §3）
m.SetDelay(300 * time.Millisecond)                       // 承認待ちの遅延（任意）
m.SetGate()                                              // テストが開けるまで承認を待たせる（任意。下の「関門」）
m.SetFail(opmock.FailDenied)                             // 失敗の再現（任意）

// 土台の環境変数は、必要なものだけにする。os.Environ() をそのまま渡さない
base := []string{"PATH=/usr/bin:/bin", "HOME=" + t.TempDir(), "TMPDIR=" + os.Getenv("TMPDIR")}
cmd := exec.Command(hubBinary, args...)
cmd.Env = m.Env(base)                                    // PATH の先頭にモック、OP_MOCK_* を設定
...
if n := len(m.ReadCalls()); n != 1 { ... }               // op read が何回呼ばれたか
```

**本物の `op` に届かせないための決まり**（README §14.1）

開発機の Mac には本物の `op` が入っている（Homebrew なら `/opt/homebrew/bin/op`）。コンテナと CI にはないので、届いてしまう誤りは Mac でしか表に出ず、出たときには本物の承認ダイアログが開く。

- **テストは、`op` を名前で実行する前に、解決先がモックであることを確かめる。**
  - `m.RequireFirstInPath(t, pathList)` は、PATH の値を渡すと、`op` の解決先がこのモックでなければテストを失敗させる。何も実行しない。
  - `opmock.Resolve(pathList)` は、解決先のパスを返すだけの関数。hub が PATH を補った後の値を、`op` を実行せずに調べられる（PATH を補う処理を、実行を伴わない関数にしておくと比べやすい）。
- 土台の環境変数に `os.Environ()` をそのまま使わない。開発者の PATH（本物の `op` があるフォルダを含む）と、関係のない環境変数がテスト対象に渡る。上の例のように、必要なものだけを並べる。
- モックを直接実行するときは `m.Path()`（絶対パス）を使う。`exec.Command("op")` は、テストのプロセスの PATH で名前を解決する。
- relay と hub が PATH に補うフォルダ（`/opt/homebrew/bin`、`/usr/local/bin`）は、**末尾**に足す（README §5.1、§10 の D20）。先頭に足すと、モックより先に本物が見つかる。
- **モックを置かないテストは、末尾に足す決まりでは守れない。** 「`op` が見つからない」場合を確かめるテストなどは、PATH にモックを入れない。そのまま hub が `/opt/homebrew/bin` を補うと、Mac では本物の `op` が見つかる（先頭でも末尾でも同じ）。そのため、補うフォルダは、テストで差し替えられる形で実装する（M3 への要件。README §5.1）。テストは、補うフォルダを空のフォルダなどに差し替えたうえで、テスト対象が使う PATH を `opmock.Resolve` に渡し、**何も見つからないこと**（`ok` が false）を確かめてから実行する。

そのほか

- `SetDelay`、`SetGate`、`SetFail` は、その後に作った `Env` に効く。`SetSecret` と `OpenGate` はすぐに効く（スクリプトが呼び出しのたびにファイルを見るため）。
- **関門（`SetGate` と `OpenGate`）:** 承認待ちの間に何かが起きることを確かめるテストは、遅延（`SetDelay`）の秒数に頼らず、関門を使う（メモ §12.4）。
  - `SetGate()` の後に作った環境では、`op read` は、呼び出しを記録してから（遅延があれば、その後に）、テストが `OpenGate()` を呼ぶまで答えない。答えた後の動き（値を出す、`SetFail` の失敗）は、関門がないときと同じ。ただし、参照の形が正しくない呼び出しは、関門に着く前に失敗する（本物の CLI が、承認を求める前に失敗すると想定しているため）。
  - 関門のテストでは、参照の値を、関門を開ける直前に `SetSecret` で入れるとよい。関門で待たずに先に値を読んだモックは、成功できない（例: `internal/cli/relay_test.go` の `gatedTokenRef`）。
  - テストは、`m.GateWaits()` で `op read` が関門で止まっていることを見て、確かめたい状態（ほかの relay が待っている、relay が終わった、など）を見てから `OpenGate()` を呼ぶ。`GateWaits()` は、閉じた関門に着いて待ち始めた `op read` の数（モックが待ちの中で記録する）。`len(m.ReadCalls())` は呼ばれたことしか示さず、関門を無視するモックでも同じ値になるので、待ちの合図には使わない。一度開けた関門は開いたまま。
  - 関門は、テストの終わりにも開く（`t.Cleanup`）。その直後にテストの一時フォルダが消えて、モックが開いた関門を見落としても、関門のフォルダが消えたことを見て、終了コード 64 で終わる。待ちには上限 `opmock.GateLimit`（2 分）もあり、それまでに開かなければ、`op read` は終了コード 64 で終わる。テストが失敗しても、待っているモックが残り続けない。
  - 使用例: `internal/cli/relay_test.go` の `TestRelayApprovalWait`、`TestRelayEndWhileWaiting`。
- `op` provider をテストのプロセスの中で動かす場合は、`m.Setenv(t)` を使う（`t.Setenv` と同じく、並列のテストでは使えない）。この場合も、実行の前に `m.RequireFirstInPath(t, os.Getenv("PATH"))` で確かめる。
- `opmock.New` は、cwd から上にたどってリポジトリの中のスクリプトを探す。cwd を変える前に呼ぶ。
- fixture と `OP_MOCK_VALUE__*` に入れるのは、テスト用の偽の値だけ（§3）。

### 1.2 対応するコマンドと環境変数

| コマンド | 内容 |
|---|---|
| `op read [-n\|--no-newline] <op://VAULT/ITEM/FIELD>` | 値を stdout に出す |
| `op --version` | 版の番号だけを出す |
| それ以外（`op inject`、`op run` を含む） | 終了コード 64 で失敗する（未対応） |

| 環境変数 | 内容 |
|---|---|
| `OP_MOCK_FIXTURES=<file>` | `op://VAULT/ITEM/FIELD=value` の行を並べたファイル。`<参照>=` で始まる最初の行を使い、行の残りが値になる。ほかの行（コメントや空行）は無視する。値に改行は入れられない |
| `OP_MOCK_VALUE__VAULT__ITEM__FIELD=<value>` | 参照1つ分の値。名前は、参照から `op://` を除き、`/` を `__` に、それ以外の `[A-Za-z0-9_]` でないバイトを `_` に置き換えたもの（ASCII でない1文字は、複数の `_` になる）。fixture より優先する |
| `OP_MOCK_DELAY=<秒>` | `op read` が答える前に待つ（小数も可）。承認ダイアログの代わり |
| `OP_MOCK_GATE=<file>` | 遅延の後（あれば）、`<file>` ができるまで `op read` が答えない（関門。`SetGate`、`OpenGate`）。参照の形が正しくないときは、関門の前に失敗する。0.05 秒ごとに見る。`<file>` のフォルダが消えたら、`op mock:` の行を出して終了コード 64 で終わる |
| `OP_MOCK_GATE_LOG=<file>` | `op read` が閉じた関門に着いて待ち始めたとき、`held` の1行を追記する（1回の呼び出しにつき1行。`m.GateWaits()` が数える） |
| `OP_MOCK_GATE_LIMIT=<秒>` | 関門で待つ上限（1 から 999999 の整数。先頭に 0 を付けない。既定は 120）。過ぎたら `op mock:` の行を出して終了コード 64 で終わる。シェルの秒の数え方（`SECONDS` は整数の秒で、最初の繰り上がりがすぐ来うる）のため、1 秒を足して数える。待ちが上限より短くなることはない。終わるのは上限の後で、どれだけ遅れるかは決めていない（`SECONDS` の分の最大 1 秒に、0.05 秒ごとの確認と、プロセスのスケジュールの分が加わる） |
| `OP_MOCK_FAIL=denied\|timeout\|not_found\|locked` | `op read` を、本物に近いメッセージで失敗させる（遅延と関門の後） |
| `OP_MOCK_CALL_LOG=<file>` | 呼び出しごとに1行を追記する。行は、`op` と引数をタブで区切ったもの。引数の中の `%`、タブ、改行、復帰は `%25`、`%09`、`%0A`、`%0D` と書く（`m.Calls()` が元に戻す）。遅延と関門の前に書く。解決した値は書かない |

`OP_MOCK_DELAY`、`OP_MOCK_GATE`、`OP_MOCK_FAIL` が効くのは `op read` だけ（`op --version` は、遅延も関門も失敗もしない）。関門で待つ間も、遅延と同じく、SIGTERM と SIGINT ではすぐに終わり、出力の pipe を持ったままの子プロセスを残さない（`sleep` を起動してから pid を控えるまでに届いた signal は、控えた後で扱い、その `sleep` も止める）。待ちに使う `sleep` が失敗したら、`op mock:` の行を出して終了コード 64 で終わる。記録（`OP_MOCK_CALL_LOG`、`OP_MOCK_GATE_LOG`）を書けないときも、終了コード 64 で、stderr は `op mock:` の1行だけ。

### 1.3 出力形式と終了コード（想定）

**本物の `op` とは、要点だけを照合した**（2026-12-22。`op` 2.42.0。README §10 の D100。結果は [results/m4.md](results/m4.md) の §5）。

- **想定のとおりだったもの:** 成功の stdout と終了コード 0。失敗（承認の拒否、ない項目、不正な参照。ほかに、ない vault とない欄）の終了コード 1、空の stdout、時刻つきの `[ERROR]` の1行という形。
- **違ったもの:** エラーの文言。承認の拒否、ない項目、不正な参照のどれも、下の表の文と、ちょうどは同じでない。本物の文言は、参照を含みうるので記録しておらず、表とモックの文は、まだ直していない。
- **照合していないもの:** `timeout` と `locked` の行の全部、`op` が残す補助のプロセス、読み取りを待つ時間。

下の表は、照合の前の想定のままで、スクリプトの冒頭とテスト（`opmock_test.go`）にも同じ内容を書いてある。照合の項目は [manual-test.md](manual-test.md) の §1。メッセージは `opmock.Msg*` の定数にあり、hub のテストはそれを参照する（文字列を写さない）。

| 場面 | stdout | stderr | 終了コード |
|---|---|---|---|
| 成功 | 値と改行（`-n` なら改行なし） | なし | 0 |
| 失敗（共通） | なし | `[ERROR] YYYY/MM/DD HH:MM:SS <メッセージ>` の1行 | 1 |
| `denied`（承認を拒否） | | `authorization prompt dismissed, please try again` | 1 |
| `timeout`（承認が時間切れ） | | `authorization timeout` | 1 |
| `not_found`、または登録のない参照 | | `could not read secret '<参照>': "<ITEM>" isn't an item in the "<VAULT>" vault` | 1 |
| `locked`（アプリが lock されている、届かない） | | `connecting to desktop app: read: connection reset, make sure the CLI is correctly installed and Settings > Developer > Integrate with 1Password CLI is enabled in the 1Password app` | 1 |
| 参照の形式が不正 | | `could not read secret '<参照>': invalid secret reference '<参照>': secret references should match op://<vault>/<item>[/<section>]/<field>` | 1 |
| モックの使い方の誤り（未対応のコマンド、`OP_MOCK_*` の値が不正など） | なし | `op mock: <内容>` | 64 |

- `locked` のメッセージは、特に根拠が弱い。「アプリに届かない」ときの文言を当てているだけで、lock 中に本物が何を出すかは分かっていない。
- `denied` と `timeout` のメッセージは、同じ wrapper を使う別のリポジトリの README のトラブルシュート表（README §15）と突き合わせていない（このブランチの作業では、ほかのリポジトリを読めなかった）。M1 で hub のエラー処理を書くときに確かめる。
- hub は、メッセージの文字列で分岐しない（照合で、文言が想定と違うことも分かった）。

### 1.4 モックで確かめられないこと

- TTY のない常駐プロセスから呼んだときに、承認ダイアログが本当に出るか（README §11-4。M4）。→ 出ることを、本物で確かめた（2026-12-23。[results/m4.md](results/m4.md) の §6.4）。
- 複数の参照を続けて `op read` したときに、承認が何回求められるか。`op read` を参照ごとに呼ぶか、`op inject` でまとめるか（README §5.3）の判断材料になるので、[manual-test.md](manual-test.md) の §1 に入れた。M1 で `op read` に決まった（README §10 の D23）ので、いまは `op inject` に切り替える条件の確認になる（承認が複数回なら切り替える）。→ M4 では行わなかった（#12。README §10 の D100）。切り替えるかは未決のまま。

## 2. 偽 upstream

### 2.1 使い方（テストのプロセスの中）

```go
up := fakeupstream.Start(t, fakeupstream.Options{ExpectedAuthorization: "Bearer github_pat_dummy"})
// up.URL は "http://127.0.0.1:<port>"。どのパスも MCP の endpoint
```

`fakeupstream.NewHandler(opts)` は `http.Handler` を返すので、自分で listen させてもよい。

### 2.2 使い方（別プロセス。`kind = "exec"` の upstream）

別のバイナリは作らない。**テスト用バイナリ自身を、別の役で起動し直す。** そのため、偽 upstream を別プロセスで使うテストの package は、`TestMain` の先頭で hook を呼ぶ。

```go
func TestMain(m *testing.M) {
	fakeupstream.RunIfChild() // 第1引数が "fake-upstream" なら、偽 upstream として動いて終了する
	os.Exit(m.Run())
}
```

hub に渡すコマンドは、`fakeupstream.Executable(t)` と `fakeupstream.ChildArgs("127.0.0.1", port)` で作る。引数は、`fake-upstream` の後ろが本物と同じ形（`http --listen-host 127.0.0.1 --port <port>`）になる。hub を通さずにプロセスだけを使うテストには、`fakeupstream.StartProcess(t, opts)` がある（空いている port で起動し、ready になるまで待ち、テストの終わりに止める）。

| 項目 | 内容 |
|---|---|
| `--listen-host`（必須） | loopback の IP アドレスだけを受け付ける。省略、`0.0.0.0`、ホスト名は終了コード 2 |
| `--port` | 既定は 8082（本物と同じ）。0 なら空いている port を使い、stderr の `listening on <host>:<port>` の行に出す。この行は偽 upstream だけの仕組みなので、hub の実装をこれに合わせない（本物の起動ログは別の形） |
| `-hold-lock DIR` | テストだけが付けるフラグ（本物にはない）。下の「upstream の生死の観測」。`DIR` は、ある絶対パスのフォルダ。相対パス、ないフォルダ、値のない形、空の値（`-hold-lock=`、`HoldLockArgs(host, port, "")`）は終了コード 2 |
| そのほかのフラグ | 終了コード 2（hub が絞り込みのフラグを付けていないことを確かめるため。README §5.2） |
| `FAKE_UPSTREAM_EXPECT_AUTHORIZATION` | `Options.ExpectedAuthorization` に当たる値。フラグではなく環境変数で渡す（README §7） |
| `FAKE_UPSTREAM_MAX_LIFETIME` | この時間が過ぎると終了コード 3 で終わる（既定は `10m`、`0` で無効）。失敗したテストが残したプロセスが残り続けないようにするため |
| SIGTERM、SIGINT | graceful に止まり、終了コード 0（本物と同じ） |
| ログ | stderr だけ。リクエストごとにメソッドとパスを1行。ヘッダの値は出さない |

`fakeupstream.WaitReady(ctx, baseURL)` は、`GET /.well-known/oauth-protected-resource` が 200 になるまで待つ（hub の ready 判定と同じ方法）。

**upstream の生死の観測（`-hold-lock DIR`）**

hub が起動した upstream の1つ1つが、まだ動いているかを、pid に signal を送らずに見るための口（設計メモ [m3-lifecycle.md](design/m3-lifecycle.md) の §11.1、§11.4。T35）。hub に渡すコマンドを `fakeupstream.HoldLockArgs("127.0.0.1", port, dir)` で作る（`ChildArgs` の後ろに `-hold-lock <dir>` が付く）。`dir` は `t.TempDir()` の下に作る。

- **lock:** プロセスは、listen する前に `DIR/<自分の pid>.lock` に排他の `flock` を取り、終わるまで持つ。port が答えた後なら、lock は持たれている。lock が取れれば、プロセスは終わった（または、終わる直前の最後の段にいる）。ファイルは消さない。
- **止め方:** `DIR/stop`（`fakeupstream.StopFileName`）が現れると、SIGTERM と同じに止まり、終了コード 0。同じ `DIR` を使う upstream は、すべて止まる。起動の前からあれば、listen した直後に止まる。SIGTERM と SIGINT は、フラグなしと同じに効く。
- **stdout と stderr が閉じても終わらない。** このフラグがあるときだけ、SIGPIPE を無視する。hub が kill -9 されて、upstream の出力を読む相手がいなくなっても、書き込みが失敗するだけで、動き続ける（本物の upstream がどうなるかは確かめていない）。

| helper | 内容 |
|---|---|
| `HoldLockArgs(host, port, dir)` | `ChildArgs(host, port)` の後ろに `-hold-lock <dir>` |
| `HoldsLock(dir, pid)` | その pid のプロセスが lock を持っていれば true（動いている）。共有の lock（`LOCK_SH|LOCK_NB`）を一瞬だけ取って試し、取れたらすぐに放す（共有なので、同時に2つ見ても、互いを「動いている」と取り違えない）。lock のファイルがなければ、`fs.ErrNotExist` に当たる error（その pid は、この `dir` で起動されていない。テストの誤り）。プロセスには何も送らない |
| `RequestStop(dir)` | `DIR/stop` を作る |
| `LockPath(dir, pid)` | lock のファイルのパス |

テストは、`meta.json` の upstream の pid で `HoldsLock` を呼ぶ。`OnSpawn` が `meta.json` に pid を書くのは ready の前で、lock を取るのは listen の前なので、`meta.json` の pid を、upstream が ready になる前に見ると、lock のファイルがまだないことがある。ready の後（relay で最初の要求が答えられた後）に見る。exec の upstream を、テスト用バイナリの `fake-upstream http ...` の役で直接起動すれば、`Main` を動かすプロセスの pid は、hub の `SpawnInfo.PID` と同じになる。シェルなどを間に挟むと、pid が食い違う。

### 2.3 まねている挙動と、本物との突き合わせ

偽 upstream の応答は、digest 指定の github-mcp-server v2.3.0 の image（Docker Desktop、`-p 127.0.0.1::8082`）に同じリクエストを送った結果に合わせてある。テスト（`fakeupstream_test.go`）が、その結果を固定している。

| リクエスト | 応答 |
|---|---|
| `GET /.well-known/oauth-protected-resource`（後ろに `/` とパスが付いてもよい）、認証なし | 200、JSON。ready 判定に使う |
| 同じパスへの `GET`、`OPTIONS` 以外（`POST`、`PUT`、`DELETE`、`HEAD`）。認証の有無によらない | 405 `Method not allowed`（`Allow` ヘッダは付かない） |
| `OPTIONS`、認証なし | 200、本文なし |
| `Authorization` なし（メソッドとパスを問わない。`GET /health` も） | 401 `Unauthorized`、`WWW-Authenticate: Bearer resource_metadata="..."` |
| `Authorization` の値が GitHub の token の形式でない | 400 `bad request: Authorization header is badly formatted` |
| 認証ありの `GET`、`DELETE`、`PUT` | 405 `Method Not Allowed`、`Allow: POST` |
| `POST` のリクエスト（`id` あり） | 200、`Content-Type: text/event-stream`。`event: message` と `data: {...}` が流れて閉じる |
| `POST` の通知 | 202、本文なし |
| `POST` の batch | 200。1つの SSE に応答が複数流れる |
| `Accept` に `application/json` と `text/event-stream` の両方がない。**`Accept` ヘッダがない場合も含む**（`*/*` は可。順番と `q` は問わない） | 400 `Accept must contain both 'application/json' and 'text/event-stream'` |
| `Content-Type` が `application/json` でない | 415 |
| loopback に届いたリクエストの `Host` が loopback の名前でない（例: `example.com`）。`localhost:<port>`、`127.0.0.1:<別の port>` は可 | 403 `Forbidden: invalid Host header ...` |
| 本文が 5 MiB を超える | 413（文言は本物と違う。§2.4） |
| `/mcp` 以外のパスへの `POST` | 同じ MCP の endpoint として受ける |
| `Mcp-Session-Id` | 発行しない。受け取っても無視する。`initialize` なしの `tools/list`、`tools/call` も通る |
| `MCP-Protocol-Version: 2026-07-28` を付けて、`Mcp-Method` ヘッダを付けない（調査メモ §3.5）。知らない版（`1999-01-01`）を付けた場合も同じ | 400（最初の突き合わせで、ステータスだけを見た）。`2025-11-25` は 200 |

hub と relay が踏みやすいのは次の2つ。

- **`Accept`:** Go の `net/http` は、既定では `Accept` を送らない。upstream へのリクエストに `Accept: application/json, text/event-stream` を必ず付ける。
- **`Host`:** hub は unix socket でリクエストを受ける。その `Host` をそのまま upstream に流すと、`exec` 方式（upstream が loopback で受ける）では 403 になる。`Host` を `127.0.0.1:<port>` にする。Docker の port 公開ごしでは、本物は `Host` を見なかった（コンテナにとって loopback からのリクエストではないため）。

**`Authorization` の形式の規則（実測から作った近似）:** 先頭の `Bearer `（大文字小文字を問わない）を外し、残りが `ghp_`、`github_pat_`、`gho_`、`ghu_`、`ghs_` のどれかで始まるか、16進40桁（小文字）なら通す。`Bearer ` なしの token も通る。`ghr_`、大文字の `GHP_`、`token ghp_...`、`Basic ...`、`Bearer dummy-token` は 400。確かめた 21 個の値は `TestAuthorizationFormat` にある（レビューでは、ほかの 8 個の値でも本物と同じ結果になった）。本物のソースから取った規則ではないので、ここにない値の扱いは分からない。token が有効かどうかは、偽 upstream は見ない。

MCP の部分は、本物と同じ MCP Go SDK v1.8.0 の `StreamableHTTPHandler`（`Stateless: true`）を使っている。上の表にないプロトコルの細部は、実測ではなく SDK の挙動に従う。

**突き合わせの記録（すべて 2026-11-27）**

| いつ | 送ったもの | 外向きの通信 | 結果 |
|---|---|---|---|
| 最初の実装のとき | 23 種類のリクエストと、26 種類のヘッダの組み合わせ。token は `ghp_dummy` など | **止めていない** | ステータス、エラーの本文、主なヘッダが一致。**ただし下の注意を参照** |
| PR #4 の最初のレビュー | 91 個のリクエスト。token は主に `github_pat_dummyA1`。形式を見る 20 個には、`ghp_dummy` と16進40桁の値が入っている | **ネットワークは切っていない。** proxy と名前の上書きで、GitHub への接続を失敗させた（`-e HTTPS_PROXY=http://127.0.0.1:9 -e HTTP_PROXY=http://127.0.0.1:9 --add-host api.github.com:127.0.0.1 --add-host github.com:127.0.0.1`。`-p` は付けたまま）。再レビューが同じフラグを別のコンテナで確かめると、default route は残り、外向きのパケットは出る状態だった。レビューのコメントによれば、scope の取得は毎回失敗している（そのログは残っていない） | 86 個が一致。違ったのは、well-known への `GET` 以外（3 個）、413 の文言（1 個）、Docker の port 公開ごしの `Host: example.com`（1 個。loopback で測り直すと一致） |
| レビューへの対応 | 26 個のリクエスト（well-known への各メソッド、`Accept` なし、`Host`、5 MiB の前後の本文）。token は `github_pat_dummyA1` だけ | **止まっていたとは言えない。** 名前解決を切って起動したが、それで外へ出られなくなることは確かめていない（下の 2）。GitHub に届かせなかった根拠は、token の形（scope を取りに行かない形）と、tool を呼んでいないこと | well-known への `GET` 以外と、本文の上限を本物に合わせた。合わせた後は、ステータスが一致する |
| PR #4 の再レビュー | 70 個のリクエスト。token は `github_pat_dummyA1` だけ。tool は呼ばない | **止めた。** `--network none` で起動し、止まっていることを確かめてから送った（下の 2 の方法） | テストが固定している行（well-known への各メソッド、`Accept`、`Host`、本文の上限）は、すべて一致。違いは、判定の順番の2つ（§2.4）と、既知のもの（413 の文言、`100 Continue`、CORS のヘッダ）。本物のログに、外へ出ようとした跡はない |

**注意: 最初の突き合わせでは、ダミーの token が GitHub に届いていた可能性がある。** 当時は「tool を呼んでいないので、GitHub API には届いていない」と書いたが、これは誤りだった。本物は、classic PAT の形の token（`ghp_` で始まる値と、16進40桁の値）を受け取ると、認証を通ったリクエストのたびに、scope を調べるために `HEAD https://api.github.com/` を送ろうとする（最初のレビューでの実測。proxy と名前の上書きで GitHub への接続を失敗させたコンテナのログに、`initialize`、`ping`、通知、`tools/list`、405 になる `GET` のどれでも `failed to fetch PAT scopes` が出た）。最初の突き合わせは、その形のダミーの値を、外向きを止めずに送っている。当時のコンテナのログは残っていないので、実際に届いたかどうかは確かめられない。届いていたとしても、送られたのは無効なダミーの値だけ。

**本物の image に送って確かめ直すときの決まり**

例外（M4 の立ち会いの回。`docs/design/m4-github-e2e.md` の J1、J2。`CLAUDE.md` の「立ち会いの回の例外」）: 本物の github-mcp-server の image を、外向きの通信を止めずに動かしてよいのは、ユーザー本人が、自分の端末で、E2E のスクリプト（`scripts/manual/e2e/` の `run.sh`、`s1.sh`、`s3.sh`）か、手順書（`docs/manual-test.md`）の、そうすると明記した項目を実行するときだけで、送る token は E2E 用の PAT だけ（ダミーの token は送らない）。いま決まっている項目は、S1 の E2E、#29〜#31、#57、#58 と、S3 の #45、#59、§9（slapex の使い捨ての複製での試し）だけ（#45 と §9 へは、2026-12-23 に広げた。README §10 の D106）。S3 の分は、`s3.sh` の形でだけ行う。host に見せる定義は read だけにする（`"X-MCP-Readonly" = "true"`）。エージェント（オーケストレーターとワーカー）は、これらを実行しない。

1. token は `github_pat_` で始まるダミーの値にする（§3）。この形なら、本物は scope を取りに行かない。
2. そのうえで、コンテナの外向きの通信を止める。**本物を `--network none` で起動し、同じ network namespace に入れた別のコンテナ（sidecar）から送る。** PR #4 の再レビューが、この方法で止まることを確かめ、70 個のリクエストを送っている。この文書を書いたセッションでは、`--network none` の `golang:1.26.11` のコンテナで、下の3つの確かめが書いたとおりの結果になることだけを確かめた（本物の image は起動していない）。

   ```sh
   docker run -d --pull never --name <name> --network none <digest 指定の image> http
   docker run --rm --pull never --network container:<name> golang:1.26.11 \
     sh -c 'curl ... http://127.0.0.1:8082/mcp'
   ```

   - **先に確かめる。確かめが済むまで、本物には何も送らない。** 同じ形の sidecar の中で、次の3つを見る。
     - `/proc/net/route` に経路が1つもない（見出しの行だけ）。
     - `/proc/net/if_inet6` にあるのは `lo` だけ。
     - `curl --max-time 4 http://192.0.2.1/`（TEST-NET-1。実在の相手には届かないアドレス）が、すぐに exit 7 で失敗する。timeout（exit 28）なら、パケットが外へ出ているので、止まっていない。
     - Docker Desktop では `tunl0` や `gre0` などの interface の名前も見えるが、アドレスも経路も付いていない。
   - 制約: `-p`（port の公開）は使えず、リクエストはすべて loopback で届く。そのため `Host` の検査が常に効く。大きい本文は、sidecar の中で作る。sidecar の image は、合意済みの `golang:1.26.11`（`curl` が入っている）。`--pull never` を付けて、ほかの image を取りに行かせない。
   - loopback 以外から届く場合（Docker の port 公開ごしに当たる場合）を測るときは、`docker network create --internal <net>` で作った network に、本物と `curl` 用のコンテナをつなぐ。再レビューでは、default route がなく、TEST-NET-1 宛ては exit 7、`example.com` の名前解決も失敗することを確かめている（このとき `Host: example.com` は 200）。この network でも `-p` は効かない。作った network とコンテナは、終わったら消す。
   - **次の2つは、止め方として使わない。** どちらも GitHub への接続を失敗させるだけで、ネットワークは切れていない（default route が残り、IP アドレスを直接指す通信は外へ出る）。
     - proxy と名前の上書き（最初のレビューの方法。`HTTPS_PROXY` を閉じた port に向け、`--add-host` で `api.github.com` を `127.0.0.1` に向ける）。
     - 名前解決を切る（レビューへの対応のときの方法。`--dns 127.0.0.1` と `--add-host`）。このときは、scope を取りに行かない形の token しか送っていないので、コンテナのログに外へ出ようとした跡がなかったことは、止まっていたことの証拠にならない。
3. `ghp_` で始まる値や16進40桁の値を本物に送るのは、形式の規則を測り直すときだけにする。必ず 2 の方法で止め、止まっていることを確かめてから送る。`--network none` の本物にこの形の値を送ったことは、まだない（再レビューも送っていない）。
4. tool は呼ばない（`tools/call` は GitHub API を呼ぶ）。
5. 一時ファイルは、作業用のフォルダの下に置く（`mktemp` でシステムの一時フォルダに作らない）。

### 2.4 本物と違うところ

- tool は `echo_headers` の1つだけ（§2.5）。`X-MCP-Tools` などの絞り込みのヘッダは解釈しない（届いたことは `echo_headers` で確かめられる）。
- CORS のヘッダ（`Access-Control-*`）は付けない。
- GitHub には一切つながない。本物は、classic PAT の形の token で scope を取りに行く（§2.3 の注意）。
- 413 の文言が違う。本物は `request body too large`、偽 upstream は SDK の `request body exceeds 5242880 bytes`。上限そのものは同じで、本物も偽 upstream も、5,242,880 バイト（5 MiB）ちょうどの本文は 200、5,242,881 バイトは 413（PR #4 の再レビューでの実測。SDK の既定は 4 MiB）。また、本物は本文を受け取る前に断る（`100 Continue` を返さない）が、偽 upstream は `100 Continue` の後に 413 を返す。
- **判定の順番が、2か所で違う**（PR #4 の再レビューでの実測）。どちらも、条件が2つ重なったときにどちらの応答が先に出るかの違いで、hub が正しいリクエストを送る限り踏まない。本物のほかの組み合わせの順番は測っていないので、偽 upstream は直していない。
  - loopback で受けた、`Host: example.com` 付きの、認証ありの `GET`: 本物は 403（`Host` の検査が先）、偽 upstream は 405（メソッドの検査が先）。
  - 上限を超える本文で、`Authorization` なし: 本物は 413（本文の大きさの検査が先）、偽 upstream は 401（認証の検査が先）。
- 成功時の本文の中身（server の情報、tool の一覧、well-known の JSON の項目）は、当然違う。
- 起動時の引数は本物より厳しい（§2.2）。

### 2.5 `echo_headers` の結果

引数はない。結果は `structuredContent` と、同じ JSON を入れた text の content の両方で返る。Go では `fakeupstream.EchoResult` に decode できる。

```json
{
  "method": "POST",
  "host": "127.0.0.1:49152",
  "path": "/mcp",
  "headers": { "X-Mcp-Tools": ["issue_read,list_issues"], "Content-Type": ["application/json"] },
  "authorization": { "present": true, "matches_expected": true }
}
```

- `headers` の名前は、Go の `net/http` の正規形（`X-MCP-Tools` は `X-Mcp-Tools`）。`Authorization` と `Proxy-Authorization` は入れない。
- `authorization.matches_expected` は、受け取った値が `ExpectedAuthorization`（ヘッダの値の全体。例: `Bearer github_pat_dummy`）と等しいときに true。期待値を設定していなければ、常に false。
- リクエストごとに MCP server を組み立てるので、並列のクライアントのヘッダは混ざらない（30 並列のテストがある）。

## 3. ダミーの値の決まり

代役に入れる値と、テストで upstream に送る値の決まり。

1. **本物の secret を入れない。** fixture、`OP_MOCK_VALUE__*`、`ExpectedAuthorization` に入れるのは偽の値だけ。E2E 用 PAT は 1Password だけに置き、E2E は本物の `op` で読む（README §10 の D19）。
2. **ダミーの token は、`github_pat_dummy` で始まる短い文字列にする**（例: `github_pat_dummy`、`github_pat_dummyA1`）。
   - GitHub の token の形式でない値（`dummy-token` など）は、本物の upstream が 400 で拒否する。偽 upstream も同じ検査をする。
   - `ghp_` で始まる値と16進40桁の値は使わない。本物は、この形の token で GitHub に scope を取りに行く（§2.3 の注意）。`github_pat_`、`gho_`、`ghs_` で始まる値では取りに行かない（レビューでの実測。`ghu_` は確かめていない）。偽 upstream だけを相手にする限りどの形でも害はないが、同じ値を本物に送っても安全なように、最初から `github_pat_` に揃える。
   - 本物の token の長さにしない（secret の検出に掛からないように、短くしておく）。
3. **例外は `TestAuthorizationFormat` だけ。** 形式の規則そのものを固定するテストなので、`ghp_...`、`gho_...`、16進40桁（連番の `0123456789abcdef...`。古い形式は 40 桁でないと通らないので、短くできない）などの値を含む。この表の値は、偽 upstream にだけ送る。本物に送るときは §2.3 の決まりに従う。
4. 値は、ログ、エラーメッセージ、呼び出しの記録に出さない（ダミーでも、本物と同じ扱いにしておく）。

## 4. 設計判断と理由

README §10 には、ここへの参照だけを置いている。

| # | 判断 | 理由 |
|---|---|---|
| T1 | op のモックは bash のスクリプトにする（Go で書いてテスト用バイナリを起動し直す形にしない） | `op` という名前で PATH に置く必要があり、hub のような別プロセスからも呼ばれる。スクリプトなら、hook を入れる相手を選ばず、Go のない Mac でもそのまま動く。`#!/bin/bash` にして、Mac では標準の bash 3.2 で動くことをテストで確かめている |
| T2 | スクリプトは `internal/testutil/opmock/testdata/bin/op` に置き、テストは cwd から上にたどって見つける。埋め込んで一時フォルダに書き出す形にはしない | helper の package の下に置けば、ほかの package のテストからも同じ方法で使える。実行ファイルを書き出してすぐ実行すると、並行する fork と競合して ETXTBSY で失敗することがある。リポジトリの中のファイルをそのまま使えば起きない。テスト用バイナリはパッケージのフォルダを cwd にして実行する取り決め（README §14.1）なので、たどれば必ず見つかる |
| T3 | 対応するのは `op read` と `op --version` だけ。`op inject` と `op run` は終了コード 64 で失敗させる | README §14.3 は「hub が実際に使うものだけ」としていて、`read` と `inject` のどちらを使うかは M1 で決める（README §5.3）。使わないコマンドの挙動を想定で作ると、照合する項目だけが増える。M1 で `inject` を選んだら、そこで足す。M1 で `op read` に決まった（README §10 の D23）ので、足すものはない（M4 の確認で `op inject` に切り替えるときに足す。注（2026-12-24）: M4 では、その確認を行わなかった。D100） |
| T4 | モックの使い方の誤りは、終了コード 64 と `op mock:` の接頭辞で、`op` の失敗（終了コード 1）と区別する | テストの設定の誤りを、hub の「secret を解決できなかった」と取り違えないため |
| T5 | 遅延は、標準入出力を切り離した `sleep` を背景で動かして待つ。SIGTERM と SIGINT では `sleep` を止めてから、同じシグナルで自分を終わらせる | hub が承認待ちをあきらめて `op` を kill する場面を試せるようにするため。`exec.CommandContext` は SIGKILL を送るので、スクリプトは後始末ができない。`sleep` が呼び出し元の pipe を持ったままだと、`Wait` が `sleep` の終わりまで戻らない。SIGKILL の場合、`sleep` は残り時間だけ生き残る（害はない） |
| T6 | 呼び出しの記録は、遅延の前に、1回の追記で書く。引数だけを書き、値は書かない。引数の中のタブ、改行、`%` は `%` 記法で書く | 「待っている間に呼ばれたこと」を外から確かめられる。並列に呼ばれても行が壊れない。引数にタブや改行があっても、1行が1回の呼び出し、タブが引数の区切り、という形が崩れない。`\` で逃がす形にしなかったのは、`${var//pattern/replacement}` の中の `\` と `&` の扱いが bash 3.2 と 5.2 で違うため |
| T7 | 偽 upstream は MCP Go SDK v1.8.0 を使う | github-mcp-server v2.3.0 と同じ SDK、同じ版、同じ stateless の設定なので、SSE、202、プロトコルバージョンの扱いが本物と揃う。依存はテスト用バイナリにだけ入る（`go list -deps ./cmd/...` に外部の module が出ないことを確かめた。`.golangci.yml` の depguard でも守っている） |
| T8 | 別プロセスの偽 upstream は、テスト用バイナリ自身を `TestMain` の hook で起動し直す。役の切り替えは、環境変数ではなく第1引数（`fake-upstream`）で行う | テストの実行中に `go build` できないため（README §14.1）。hub が upstream にどの環境変数を渡すかは M1 で決まるので、引数で切り替えるほうが確実。hook を呼び忘れると、子プロセスがテストをもう一度走らせて自分の子を起動してしまうので、`Executable` は hook が呼ばれていなければテストを失敗させる |
| T9 | 偽 upstream の起動時の引数は、本物より厳しくする（`--listen-host` は必須で loopback だけ、ほかのフラグは拒否） | hub の誤り（全インターフェイスに bind させる、絞り込みのフラグを付ける）を、テストで見つけるため。loopback 以外に bind すると、Mac ではファイアウォールの確認が出ることもある |
| T10 | `Authorization` の形式の検査をまねる | 本物は GitHub の token の形式でない値を 400 にする。まねておかないと、偽 upstream では通るのに本物では通らないダミーの値が、テストに入り込む |
| T11 | 期待する `Authorization` は、環境変数で渡す。`echo_headers` は値を返さない | ダミーの値でも、secret をコマンドライン引数やテストのログに出さない形に揃える（README §7） |
| T12 | 別プロセスの偽 upstream は、既定で 10 分後に自分で終わる | テストが失敗して後始末が走らなかったときに、listen したままのプロセスを開発機に残さないため |
| T13 | SDK の `Host` ヘッダの検査は、既定のまま有効にする | 本物も同じ検査をする（PR #4 のレビューで、コンテナの network namespace の中から loopback に送って実測した。`Host: example.com` は 403、`localhost:8082` と `127.0.0.1:1` は 200）。`exec` 方式では、hub が `Host` を loopback の名前にする必要がある。偽 upstream で同じ検査をしておけば、hub が付け忘れたときにテストで分かる |
| T14 | ダミーの token は `github_pat_dummy` で始める（§3） | classic PAT の形（`ghp_`、16進40桁）の値は、本物に送ると GitHub への通信を引き起こす。最初から安全な形に揃えておけば、同じ値を本物との突き合わせにも使える |
| T15 | helper に、`op` の解決先を実行せずに調べる関数（`Resolve`、`RequireFirstInPath`）を置く | 本物の `op` に届く誤りは Mac でしか起きず、起きると承認ダイアログが開く。「実行の前に解決先を確かめる」という決まり（README §14.1）を、テストで1行で書けるようにする |
| T16 | 偽 upstream の本文の上限は 5 MiB にする（SDK の既定の 4 MiB にしない） | 本物の上限に合わせる。4〜5 MiB の本文が、偽 upstream でだけ 413 になるのを避ける |

## 5. M1 以降で足すもの

- `op inject` を使うと決めた場合の、モックの対応（T3）。
- （`kind = "docker"` 用の偽の `docker` コマンドは、M1 で足した。§6）
- SSE を小出しに流す tool（hub が応答をバッファしないことのテスト用）。いまの `echo_headers` は、1つの event を返して閉じるだけ。
- hub 自身もテスト用バイナリの起動し直しで動かす場合は、`TestMain` の中で `fakeupstream.RunIfChild()` と hub 用の hook を呼ぶ順番を決める。
- `exec` 方式で hub が port を選んで upstream に渡す場合、選んでから upstream が bind するまでの間に、ほかのプロセスに port を取られることがある。偽 upstream の `--port 0` は使えない（本物にない仕組み）。

## 6. 偽の `docker` コマンド

`kind = "docker"` の upstream を、実物の Docker なしで検証するための代役。仕様の出どころは設計メモ [m1-hub.md](design/m1-hub.md) の §5.3 と、[m3-lifecycle.md](design/m3-lifecycle.md) の §11.4。hub と、M3 の `doctor` が使う6つのコマンド（`run`、`port`、`stop`、`rm -f`、`image inspect`、`ps`）だけに対応する。実物の Docker は、ホストの E2E だけで検証する（README §14.1）。

- **`docker run` の CLI と、コンテナは、別のプロセス**（M3 から。T30）。CLI は、テスト用バイナリを `fake-docker-container` の役で、自分のものとは別の process group に起動し、それをコンテナとする。コンテナが、`127.0.0.1` の空いている port で偽 upstream（`fakeupstream.NewHandler`）を動かし、自分のことを状態のフォルダに書く。ほかのコマンドは、そこからコンテナを見つける。CLI は、コンテナを見張り、その終わり方で終わるだけ。**CLI の返事（§6.4、T31）の後は、CLI（やその process group）を SIGKILL しても、コンテナは動き続ける。** 本物で同じことを確かめてあるのは、CLI そのものを SIGKILL した場合だけ（T30）。返事の前に CLI が終わったコンテナは、自分で消える（T31）。返事の後のコンテナを終わらせるのは、`docker stop`、`docker rm -f`、`New` の後始末、寿命の上限、コンテナ自身の失敗の再現（`crash_after` など）だけ。
- **終了コード 64 と、`docker mock:` で始まる stderr は、偽物の使い方の誤り**（hub が組み立ててはいけない引数、未対応のコマンド、`FAKE_DOCKER_*` の不正な値）。それ以外の終了コードは、本物の `docker` に合わせてある。

### 6.1 使い方

偽物は、固定の bash の shim（`testdata/bin/docker`）と、Go の実装からなる。別のバイナリは作らない。shim が、**テスト用バイナリ自身を `fake-docker` の役で起動し直す**（偽 upstream の §2.2 と同じ流儀）。そのため、偽の `docker` を使うテストの package は、`TestMain` で hook を呼ぶ。shim は、起動し直す前に `GORACE=atexit_sleep_ms=0` を設定する（すでに設定されていれば、空でも残す。race つきのテスト用バイナリが、docker のコマンドのたびに約 1 秒眠らないように。README §10 の D42）。

```go
func TestMain(m *testing.M) {
	fakeupstream.RunIfChild() // 順番は問わない（第1引数の役の名前が違う）
	fakedocker.RunIfChild()   // 第1引数が "fake-docker" なら偽の docker、"fake-docker-container" ならそのコンテナとして動いて終了する
	os.Exit(m.Run())
}
```

```go
f := fakedocker.New(t)                       // 状態のフォルダと呼び出しの記録を t.TempDir() に作る
f.SetFail(fakedocker.FailRmFails)            // 失敗の再現（任意。§6.3）
f.SetCrashAfter(200 * time.Millisecond)      // crash_after（任意）
f.SetReadyDelay(time.Second)                 // ready を遅らせる（任意）

// 土台の環境変数は、必要なものだけにする。os.Environ() をそのまま渡さない
env := f.Env([]string{"PATH=/usr/bin:/bin"}) // PATH の先頭に shim のフォルダ、FAKE_DOCKER_* を設定
f.RequireFirstInPath(t, pathOf(env))         // `docker` の解決先が偽物であることを、実行の前に確かめる
...                                          // env を、hub の RunOptions.Env（upstream の DockerSpec.CLIEnv）に渡す
calls := f.Calls()                           // テスト対象が実行したコマンド（順番どおり）
if len(f.Containers()) != 0 { ... }          // コンテナ（プロセス）が残っていないこと
```

`pathOf` は、`env` から PATH の値を取り出す関数で、helper にはない。使うテストが自分で書く（`fakedocker_test.go` に例がある）。

**本物の `docker` に届かせないための決まり**

開発機の Mac には本物の `docker` が入っている（Docker Desktop や Homebrew が、`/usr/local/bin` や `/opt/homebrew/bin` に置く）。開発用のコンテナにはないので、届いてしまう誤りは、コンテナのテストでは表に出ない。op のモック（§1.1）と同じ考え方で防ぐ。

- **`/usr/bin:/bin` だけの PATH でも、`docker` がないとは限らない。** Linux では `/usr/bin/docker` に入っていることがある（CI の runner は `ubuntu-latest`。この文書を書いたときには、runner の中を確かめていない）。偽物を先頭に置くテストは、後ろに何があっても偽物に届く。「`docker` が PATH にない」場合を試すテストは、PATH を空のフォルダだけにし、`fakedocker.Resolve` の `ok` が false であることを確かめてから実行する（`op` の場合と同じ。設計メモ §8）。

- **テストは、`docker` を名前で実行する前に、解決先が偽物であることを確かめる。** `f.RequireFirstInPath(t, pathList)` は、PATH の値を渡すと、`docker` の解決先がこの偽物でなければテストを失敗させる。`fakedocker.Resolve(pathList)` は、解決先のパスを返すだけ。どちらも、何も実行しない。
- 土台の環境変数に `os.Environ()` をそのまま使わない。
- 偽物を直接実行するときは `f.Path()`（絶対パス）を使う。`exec.Command("docker")` は、テストのプロセスの PATH で名前を解決する。
- `f.BinDir()` と `f.Path()` は絶対パスを返す。相対パスだと、`RequireFirstInPath` は通るのに、hub の `procenv.LookPath` と `CleanPath` はその要素を無視するので、Mac では本物に届く。
- op のモックと一緒に使うときは、`f.Env(m.Env(base))` のように重ねる（順番は問わない）。どちらも PATH の先頭に自分のフォルダを足すだけなので、`op` と `docker` の両方が代役に届く。両方の `RequireFirstInPath` で確かめる。

helper の一覧（`_test.go` から使う）

| 名前 | 内容 |
|---|---|
| `New(t)` | `TestMain` が `RunIfChild` を呼んでいなければ、テストを失敗させる（呼び忘れると、shim が起動したテスト用バイナリが、テストをもう一度走らせる）。cwd から上にたどって shim を探すので、cwd を変える前に呼ぶ。**テストの終わりに、残っているコンテナを kill する**（コンテナのプロセスに SIGKILL。それを見張っている CLI が残っていれば、CLI も同じ終わり方で終わる） |
| `Env(base)` | `base` の写しに、PATH（先頭に shim のフォルダ）と `FAKE_DOCKER_*` を入れて返す。`base` にあった `FAKE_DOCKER_*` は捨てる |
| `Path()`、`BinDir()`、`StatePath()`、`CallLogPath()` | shim、そのフォルダ、状態のフォルダ、呼び出しの記録の絶対パス |
| `SetFail(kinds...)` | 失敗の再現。複数を渡すと重なる。引数なしで解除 |
| `SetCrashAfter(d)` | `crash_after=<d>`（最初のリクエストに応答した後から数える）。`SetFail` とは別に持ち、`Env` が1つの `FAKE_DOCKER_FAIL` にまとめる。0 で解除 |
| `SetReadyDelay(d)` | `FAKE_DOCKER_READY_DELAY`。0 で解除。`FailExitEarly` と重ねると、遅延の後に、ready にならずに終わる |
| `Calls()` | 呼び出しごとの引数（`docker` の後ろ）。順番どおり |
| `RunCalls()` | `docker run` の呼び出しだけ。`Env` に、`-e` の名前ごとの「docker コマンドの環境にあったかどうか」が入る |
| `Containers()` | いま動いているコンテナ（名前、id、コンテナのプロセスの pid、それを起動した `docker run` の CLI の pid、host の port、コンテナの port、image）。名前順。label は入らない（`docker ps` で見る）。`fakedocker.Container` は `==` で比べられる |
| `RequireFirstInPath(t, pathList)`、`Resolve(pathList)` | 上の決まりのとおり |

- `SetFail`、`SetCrashAfter`、`SetReadyDelay` は、その後に作った `Env` に効く。設定は docker コマンドの環境で渡るので、**起動した後のコンテナには効かない**（hub では `CLIEnv` で渡るので、起動の後で切り替えることはできない）。
- `FAKE_DOCKER_MAX_LIFETIME` を変えるときは、`Env` の結果に足す（`append(f.Env(base), fakedocker.EnvMaxLifetime+"=300ms")`）。

### 6.2 対応するコマンド

| コマンド | 動き | 終了コード |
|---|---|---|
| `docker run --rm --pull=never --name <n> [--label k=v]... -p 127.0.0.1::<port> [-e NAME]... <image> [<arg>...]` | コンテナのプロセスを起動し、それが偽 upstream を `127.0.0.1` の空いている port で動かし、状態（label を含む）を書く。CLI は、stdout には何も出さず、stderr に、コンテナの出力に当たる行（リクエストごとのメソッドとパスなど）を中継する。CLI への SIGTERM と SIGINT はコンテナに伝え（本物の `--sig-proxy` に当たる）、コンテナは graceful に止まる。CLI は、コンテナが終わるまで待ち、同じ終了コードで終わる。シグナルで終わったコンテナ（`rm -f` の SIGKILL など）なら、CLI も同じシグナルで終わる | SIGTERM で 0。ほかは下と §6.3 |
| `docker port <n> <port>/tcp` | `127.0.0.1:<p>` の1行を出す | コンテナがない、またはその port を公開していなければ 1 |
| `docker stop [-t <秒>] <n>` | コンテナのプロセスに SIGTERM を送り、`-t` の秒数（1 以上の整数。`-t` がなければ 10）まで終了を待つ。残っていれば SIGKILL する。プロセスが消えたことを確かめてから、名前を出して戻る | コンテナがなければ 1。**`-t 0` は 64**（hub は、秒を切り上げて 1 以上にする。設計メモ §5） |
| `docker rm -f <n>` | コンテナのプロセスを SIGKILL して、プロセスが消えたことを確かめ、状態を消して、名前を出す。**コンテナがなければ、何も出さずに 0**（本物も、いない名前と `stop` の直後で 0。設計メモ §5.3） | 0 |
| `docker image inspect <image>` | 短い JSON を出す（中身に意味はない） | 0 |
| `docker ps [-a] [--no-trunc] [--filter label=<key>[=<value>]]... --format <template>` | 動いているコンテナを名前順に、1つ1行で、`--format` の形で出す（下の「`docker ps` の決まり」） | 0。失敗の再現は §6.3 |
| それ以外 | 未対応 | 64 |

`docker run` の決まり

- **受け付けるのは、上の形と綴りだけ。** フラグの順番は問わない。`-e NAME=value`、`-d`、`-i`、`-t`、loopback 以外の `-p`、host の port を決めた `-p`、`--rm` なし、`--pull=never` なし、`--name` なし、知らないフラグは 64。本物が受け付ける別の綴り（`--name=<n>`、`--pull never`、`--env`、`--publish` など）も 64。hub が設計メモ §5 の形から外れたら、テストで分かるようにするため。
- **コンテナの環境は、`-e` で名前が渡された変数だけ。** 偽 upstream の `ExpectedAuthorization` は、`-e FAKE_UPSTREAM_EXPECT_AUTHORIZATION` があるときだけ、docker コマンドの環境のその値になる（テストは `[inject.env]` で渡す）。`-e` のない変数は、docker コマンドの環境にあっても使わない。`-e` で渡しても、`FAKE_UPSTREAM_MAX_LIFETIME` は読まない（寿命は `FAKE_DOCKER_MAX_LIFETIME`）。コンテナのプロセスに渡る環境も、CLI の環境のうち、`FAKE_DOCKER_*`、`GORACE`、`-e` で名前が渡された変数だけ（T36）。
- **image の後ろの引数は、偽 upstream の `Main` と同じ規則で読む**（§2.2。最初が `http`、フラグは `--listen-host` と `--port` だけ）。違うのは2点: `--listen-host` は省略でき、upstream が listen する port（`--port` の値。**省略したときは、本物と同じ 8082**）が、`-p` のコンテナの port と同じでなければならない。`-p 127.0.0.1::9000` に `http` だけ、という組み合わせは、本物では届かないので、偽物も断る。規則に合わなければ、本物の upstream の起動の失敗と同じ扱いで、終了コード 2（偽物の使い方の誤りではないので、64 ではない）。このとき、コンテナはできない。
- 同じ名前のコンテナが動いていれば、終了コード 125（本物の「名前が使われている」に当たる）。
- `--label` は、`<key>=<value>` の形だけを受け付ける（`=` のないものは 64）。同じ key が2回あれば、後のほうが勝つ。label は状態に書かれ、`docker ps` の `--filter` と `--format` で見える。

`docker ps` の決まり（M3 の `doctor` 用。T33）

- **受け付けるのは、上の形だけ。** `--filter` と `--format` は、`--filter label=k` と `--filter=label=k` のどちらの綴りでもよい。`--filter` は何回でも書け、すべてに合うコンテナだけを出す（AND）。`label=<key>` は key があるもの、`label=<key>=<value>` は値も同じもの。label 以外の filter（`name=`、`status=` など）、`-q`、`--format` なし、`--format` が2回、`table` で始まる `--format`、知らないフラグ、余分な引数は 64。
- **`--format` は Go の `text/template`**（本物と同じ書き方）。使える欄は `{{.ID}}`（`--no-trunc` がなければ先頭の 12 桁）、`{{.Names}}`、`{{.Image}}`、`{{.Labels}}`（`key=value` を key の順にカンマでつないだもの）、`{{.Label "<key>"}}`（なければ空）、`{{.State}}`（いつも `running`）、`{{.Status}}`（いつも `Up`）。それ以外の欄は、出す行があるときに 64（行がなければ気づかない）。行の終わりには、必ず改行が付く。
- **出すのは、動いているコンテナだけ。** `-a` を付けても同じ（偽物のコンテナは `--rm` なので、終わったものは残らない）。SIGKILL されて状態のファイルだけが残ったものも出さない。合うものがなければ、何も出さずに 0。
- `daemon_down` では、ほかのコマンドと同じに 1。

### 6.3 環境変数と、失敗の再現

| 環境変数 | 内容 |
|---|---|
| `FAKE_DOCKER_BIN` | shim が起動するテスト用バイナリの絶対パス。`Env` が、いま動いているテスト用バイナリを入れる |
| `FAKE_DOCKER_STATE` | 状態のフォルダ（絶対パス。必須） |
| `FAKE_DOCKER_CALL_LOG` | 呼び出しの記録のファイル（§6.4）。なければ記録しない |
| `FAKE_DOCKER_FAIL` | 失敗の再現。下の名前を、カンマで区切って複数書ける（`rm_fails,crash_after=200ms`、`rm_fails,exit_early` など） |
| `FAKE_DOCKER_READY_DELAY` | `docker run` が接続を受け付け始めるまでの時間（Go の duration） |
| `FAKE_DOCKER_MAX_LIFETIME` | コンテナは、この時間が過ぎると終了コード 3 で終わる（既定は `10m`）。時間は、コンテナのプロセスが CLI から spec を読んだ後、状態を書く前と、CLI との手順（§6.4）の前から数える。**無効にはできない**（`0` と負の値は 64）。CLI が残っていれば、CLI も 3 で終わる。テスト用バイナリごと kill されたとき、CLI だけが kill されたときなどに、プロセスを開発機に残さないため |
| `FAKE_DOCKER_PAUSE_BEFORE_GO_AHEAD` | 偽物自身のテスト用（`EnvPauseBeforeGoAhead`）。絶対パスのフォルダ。`docker run` の CLI が、コンテナの「状態を書いた」の知らせを受けた後で止まり、返事を送らない。`<フォルダ>/<CLI の pid>` という空のファイルを作って、kill されるか、コンテナが（寿命などで）返事を受けないまま終わるまで待つ。待つのに時計を使わない |

| `FAKE_DOCKER_FAIL` | helper | 動き |
|---|---|---|
| `daemon_down` | `FailDaemonDown` | 全コマンドが、何もせずに終了コード 1（`run` も 1） |
| `image_missing` | `FailImageMissing` | `run` が 125、`image inspect` が 1 |
| `exit_early` | `FailExitEarly` | `run` が、ready の前に終了コード 1 で終わる。**これだけなら、コンテナはできない**（`docker port` は一度も成功しない）。**`FAKE_DOCKER_READY_DELAY` と重ねると、コンテナができて `docker port` が成功し、遅延が過ぎた時点で、接続を一度も受け付けないまま終了コード 1 で終わる**（状態は消える） |
| `crash_after=<duration>` | `SetCrashAfter(d)` | `run` が、**最初のリクエストに応答した後から** `<duration>` が過ぎると、終了コード 1 で終わる。状態は消える（`--rm`）。リクエストが一度も来なければ、終わらない |
| `stop_fails` | `FailStopFails` | `stop` が、何もせずに終了コード 1。`rm -f` に進む経路を試す |
| `rm_fails` | `FailRmFails` | `rm -f` が、何もせずに終了コード 1（コンテナがなくても 1）。起動には成功した後で、後始末だけを失敗させる。`rm -f` の終了コードを見ない実装を、テストで見つけるため |
| `port_wildcard` | `FailPortWildcard` | `port` が `0.0.0.0:<p>` を出す |
| `port_multiline` | `FailPortMultiline` | `port` が `0.0.0.0:<p>` と `[::]:<p>` の2行を出す |
| `ps_fails` | `FailPsFails` | `ps` が、何も出さずに終了コード 1（daemon がエラーを返した場合に当たる） |
| `ps_truncated` | `FailPsTruncated` | `ps` の出力が、最後の行の途中（その行の半分。端数は切り上げ）で切れる。最後の改行もない。終了コードは 0。出す行がなければ、何も出さない |
| `ps_duplicate` | `FailPsDuplicate` | `ps` が、どの行も2回ずつ続けて出す（同じコンテナが2つ見える） |
| `ignore_term` | `FailIgnoreTerm` | コンテナが SIGTERM を無視する（SIGINT では止まる）。`docker stop` が、`-t` の時間の後に SIGKILL に進む経路を試す。プロセスを止めない（SIGSTOP しない）ので、寿命の上限は効く |

- **`FAKE_DOCKER_READY_DELAY` の間:** 状態はすぐに書かれ、`docker port` は成功する。port は bind してあるが、接続を受け付けない。クライアントの接続は成立する（OS が受ける）が、応答が返らないので、ready の `GET` は1回ごとの期限で失敗する。遅延が過ぎると、待っていた接続にも応答する。この間の SIGTERM（`docker stop`）でも、終了コードは 0。
- **`crash_after` の時間は、最初のリクエストに応答した後から数える**（どのリクエストでもよい。ステータスも問わない）。hub にとっての最初のリクエストは ready の `GET` なので、終了は、必ず hub が ready を見た後になる。ready の確認や `docker port` の繰り返しにかかる時間とは競わないので、短い値でよい。
  - 「ready の前に終わる」場面は、`crash_after` ではなく `exit_early` で作る。`exit_early` だけなら「port が得られないまま終わる」、`exit_early` と `FAKE_DOCKER_READY_DELAY` なら「port は得られたが、ready の前に終わる」になる。
  - hub の `Run` では、ready の後にも組み立て（listen など）が残る。「運転中の終了」（`PhaseRuntime`）を試すテストは、その分の余裕を `crash_after` に持たせる。
  - `FAKE_DOCKER_READY_DELAY` と重ねた場合、遅延の間に送られて、相手が期限であきらめたリクエストも、遅延の後で処理され、「最初の応答」に数えられる。この組み合わせでは、終了が、hub が ready を見るより前になりうる。
- **`rm_fails` や `stop_fails` を使うテストでは、正しい実装でもコンテナが残る。** `New` が登録した後始末が、テストの終わりに kill する（`docker rm` を通さない）。

**検査の順番**は、どのコマンドでも同じ: (1) 呼び出しを記録する、(2) `FAKE_DOCKER_*` の値を見る（不正は 64）、(3) 引数の形を見る（不正は 64）、(4) 失敗の再現、(5) 本来の動き。`daemon_down` を設定していても、引数の誤りは 64 で出る。

### 6.4 呼び出しの記録と、状態

**呼び出しの記録**（`FAKE_DOCKER_CALL_LOG`）: 呼び出しごとに1行を、ほかの何よりも先に、1回の追記で書く。行は、`docker` と引数をタブで区切ったもの。引数の中の `%`、タブ、改行、復帰は `%25`、`%09`、`%0A`、`%0D` と書く（op のモックと同じ書式。`Calls()` が元に戻す）。

- 受け付けた `docker run` の行には、引数の後ろに `%env` という欄と、`-e` の名前ごとの `NAME=set` か `NAME=unset`（docker コマンドの環境にあったかどうか）が続く。引数の `%` は必ず `%25` になるので、`%env` が引数と重なることはない。`Calls()` は引数だけを返し、`RunCalls()` がこの欄を `Env` に入れる。
- **値は書かない。** `-e NAME=value`（64 で断る形）が渡された場合も、記録には `NAME=[REDACTED]` と書き、stderr にも値を出さない（§3 の 4）。

**状態**（`FAKE_DOCKER_STATE`）: コンテナごとに `<名前>.json`（名前、id、コンテナのプロセスの pid、CLI の pid、host の port、コンテナの port、image、label）。コンテナのプロセスは、生きている間、このファイルの排他の lock（`flock`）を持ち続ける。ほかのコマンドと `Containers()` は、lock が取れるかどうかで、コンテナが動いているかを見る。id は、コンテナごとに乱数で作る 64 桁の16進数。

- コンテナが自分で終わるとき（SIGTERM、`crash_after`、遅延の後の `exit_early`、寿命の上限）は、`--rm` に合わせて、自分の状態を消す。
- SIGKILL されたコンテナのプロセスの状態のファイルは残るが、lock が外れているので、コンテナとしては扱わない（`port` と `stop` は 1、`rm -f` は 0、`Containers()` と `ps` には出ない。同じ名前の `run` は通る）。
- CLI だけが SIGKILL されたときは、コンテナは動き続け、状態も lock もそのまま（`Containers()` に出て、`port`、`stop`、`rm -f`、`ps` が効く）。
- **CLI が見なかったコンテナは残らない**（T31）。コンテナは、状態を書いた後、CLI に知らせて、CLI の返事を待つ。返事の前に CLI が終わっていれば、状態を消して終わる（終了コード 1）。そのため、CLI が返事をしないまま終わったコンテナは、一瞬見えることはあっても、残らない。テストの後始末が見落とすコンテナも、残らない。
- テストは、このファイルを直接読まずに、`Containers()` を使う。

### 6.5 本物の Docker と違うところ、確かめられないこと

**F と H のテストは、下の違いに当たる偽物の挙動を、期待値にしない**（とくに、`--listen-host` の扱い、ready の遅延の間の失敗の形、SIGKILL された `docker run` の終了コード）。本物では結果が違うので、偽物に合わせた期待値は、実装を本物からずらす。

- **「`docker run` の CLI だけが終わって、コンテナが残る」場面は、M3 から作れる**（T30）。CLI か、その process group を SIGKILL する。M1 の偽物では作れなかったので、`Done` の後の `Stop` が `rm -f` を呼ぶことは、`crash_after` の後で `Calls()` の最後を見て確かめていた（設計メモ m1-hub.md §8）。
- **CLI とコンテナのつなぎ方は、本物の仕組みとは違う。** 本物の CLI は daemon を通してコンテナにつながる。偽物の CLI は、コンテナの親のプロセスで、pipe でつながる。コンテナが状態を書いた後、CLI の返事を待つ手順（§6.4、T31）は、偽物だけのもの。本物で、CLI が起動の途中で kill されたときにコンテナが残るかどうかは、確かめていない。
- **SIGKILL されたときの `docker run` の終わり方が違う。** `docker stop` の時間切れや `docker rm -f` でコンテナが SIGKILL されると、偽物の `docker run`（CLI）も同じシグナルで自分を終わらせる（Go の `ExitCode()` は -1。T32）。本物の attached の `docker run` は、コンテナの終了コードで、ふつうに終わる（`docker stop` の時間切れの SIGKILL でも、`docker rm -f` でも 137。Docker Desktop で確かめた。2026-12-22。[results/m4.md](results/m4.md) の §2.1 の #19、#25）。テストは、この場合の終了コードやシグナルの名前を期待値にしない。
- **`docker ps` は、本物よりずっと狭い**（§6.2）。filter は label だけ、`--format` は必須で、欄は7つだけ。`State` と `Status` はいつも `running` と `Up`。本物の `-a` は、終わったコンテナ（`Exited`、`Removal In Progress` など）も出すが、偽物のコンテナは終わると消えるので、出すものがない。本物の `{{.Labels}}` の並び順は、決まっていないと思われる【推測。確かめていない】（偽物は key の順）。読む側は、`{{.Labels}}` の並びに頼らず、`{{.Label "<key>"}}` を使う。
- `docker run` の引数の綴りは、本物より厳しい（§6.2）。
- **`--listen-host` の扱いは、本物のコンテナと逆。** 偽物は、偽 upstream の規則を写しているので、`--listen-host 127.0.0.1` を通し、`0.0.0.0` を終了コード 2 で断る。本物のコンテナでは、loopback に bind すると port の公開ごしに届かず、全インターフェイスに bind するのが正しい。GitHub のプリセットは `args = ["http"]` で、`--listen-host` を付けないので、当たらない。hub のテストでも、docker の upstream に `--listen-host` を付けない。
- **ready の遅延の間の失敗の形が違う（本物の形は、2026-12-22 に Docker Desktop で確かめた。接続はすぐに閉じられ、EOF になる。[results/m4.md](results/m4.md) の §2.1 の #20）。** 偽物は、listen したまま accept しないので、ready の `GET` は応答を待ち続け、1回ごとの期限（2 秒）で失敗する。本物（Docker Desktop の port の転送）は、コンテナの中でまだ誰も listen していないとき、接続を受けてすぐに閉じる。hub の ready の確認は、期限切れだけでなく、EOF や reset も「待って繰り返す」として扱う必要があるが、その誤りは、偽物では見つからない。
- `port` と `-p` が食い違ったとき、本物は「起動するが、届かない」（ready にならない）。偽物は、起動の失敗（終了コード 2）にする（§6.2）。
- メッセージ（`Cannot connect to the Docker daemon ...`、`Error response from daemon: No such container: ...` など）は、本物に似せた近似。hub は、docker の文言で分岐しない。
- `docker image inspect` の出力は、本物の項目を持たない（JSON の配列ではある）。
- `exit_early` だけでは、コンテナができる前に `docker run` が終わる。本物では、コンテナができて `docker port` が成功した後に終わることもある。その場面は、`FAKE_DOCKER_READY_DELAY` を重ねて作る（§6.3）。
- 同じ名前の `docker run` を同時に起動したときの勝ち負けは、厳密ではない（hub は、名前に乱数を入れる）。同じ名前の `run` と、残った状態のファイルを最初に見るコマンドが同時に走ると、新しいほうの状態を消すこともありうる。
- image の pull、network、volume、`docker logs`、`docker wait`、`docker kill`、`docker inspect` などは、ない。

### 6.6 設計判断と理由

§4 の表の続き。

| # | 判断 | 理由 |
|---|---|---|
| T17 | 偽の `docker` は、固定の bash の shim（`exec "$FAKE_DOCKER_BIN" fake-docker "$@"`）と、テスト用バイナリの起動し直しにする。役の切り替えは第1引数（`fake-docker`） | `docker` という名前で PATH に置く必要があり、テストの実行中に `go build` はできない（README §14.1）。引数の検査を bash 3.2 で書くより Go のほうが確かで、偽 upstream を同じプロセスの中で動かせる。shim を固定のファイルにするのは、op のモックと同じ理由（T2）。shim は `exec` するので、`docker run` の pid は Go のプロセスの pid になり、シグナルがそのまま届く |
| T18 | shim は、`FAKE_DOCKER_BIN` が絶対パスの実行ファイルでなければ、64 で断る。`New` は、`RunIfChild` が呼ばれていなければテストを失敗させる | 設定の抜けを、bash の「command not found」（127）や、テストの再帰（hook のないテスト用バイナリが、テストをもう一度走らせる）ではなく、偽物の使い方の誤りとして見せる（T4、T8 と同じ） |
| T19 | `docker run` は、hub が組み立てる形と綴りだけを受け付け、ほかは 64 にする | hub の誤り（値を引数に出す `-e NAME=value`、`-d`、全インターフェイスへの公開、`--pull=never` の付け忘れ）を、Docker のない場所で見つけるため（T9 と同じ考え方）。本物が受け付ける別の綴りまで断るのは、設計メモ §5 の形からのずれを、テストで見せるため |
| T20 | コンテナが動いているかどうかは、pid ではなく、状態のファイルの `flock` で見る。シグナルを送るのは、lock を持っている pid だけ。1 以下の pid には送らない | pid は、プロセスが終わった後で、関係のないプロセスに使い回される。開発機で、その相手を SIGKILL しないため。終わったが親に回収されていないプロセス（zombie）も pid を持つので、pid では「まだ動いている」に見える。lock は、プロセスがどう終わっても kernel が外す |
| T21 | `docker stop` と `docker rm -f` は、プロセスが消えたことを確かめてから戻る | 戻った直後に「残っていない」を確かめるテスト（`Containers()`）が、競合しないようにする。本物の `rm -f` の「終了コード 0 は、いないことの確認」（設計メモ §2.4）にも合う |
| T22 | 検査の順番を、記録、設定、引数の形、失敗の再現に固定する | 失敗を再現するテストでも、hub の引数の誤りが 64 で出る。記録が最初なので、断った呼び出しも `Calls()` に残る |
| T23 | 記録は1回1行のままにし、`-e` の有無は、同じ行の `%env` の欄に書く。`Calls()` は引数だけを返す | 設計メモ §5.3 の「1回1行」と、「`Calls()` の最後が `rm -f <name>`」のような見方（設計メモ §8）を崩さない。`-e NAME=value` の値を伏せるのは、ダミーでも値を記録に出さない決まり（§3 の 4）のため |
| T24 | `FAKE_DOCKER_READY_DELAY` の間は、listen したまま、accept しない | 設計メモ §9.3 の「port は bind してあるが、接続を受け付けない。ready の `GET` は、1回ごとの期限で失敗する」を、そのまま作る。bind しただけで listen しない形（接続が拒否される）では、`GET` はすぐに失敗し、1回ごとの期限に当たらない |
| T25 | `crash_after` は、最初のリクエストに応答した後から数える（PR #11 のレビューを受けた決定、2026-11-30） | 「運転中に終了」（設計メモ §5.3）を、時間の揺れに頼らずに作る。接続を受け付け始めた時点から数えると、hub の `docker port` の繰り返し（毎回プロセスを起動する）と ready の `GET` より長い値にしなければならず、CI の負荷で揺れる時間と競う。ready の `GET` が最初の応答になるので、起点をここにすれば、終了は必ず ready の後になる |
| T26 | 残ったコンテナは、`New` が登録した後始末で kill する。それとは別に、`docker run` は既定で 10 分後に自分で終わる | `rm_fails,stop_fails` では、正しい実装でもコンテナが残る。後始末が走らない場合（テスト用バイナリごと kill された）の備えが、寿命の上限（T12 と同じ） |
| T27 | `exit_early` と `FAKE_DOCKER_READY_DELAY` を重ねると、状態を書いてから、遅延の後に、接続を受け付けないまま終了コード 1 で終わる。`exit_early` だけなら、状態を書く前に終わる（同じ決定） | 「`docker port` は成功したが、ready の前に `docker run` が終わる」場面を、決まった形で作る。hub の ready の `GET` のループが、子の終了を見て `StageExited` にすること（設計メモ §2.4）を試せる。T25 で、`crash_after` ではこの場面を作れなくなったので、ここで作る |
| T28 | image の後ろに `--port` がなければ、upstream は 8082 で listen するとみなし、`-p` のコンテナの port と比べる。違えば終了コード 2（同じ決定） | 本物は `--port` なしで 8082 で listen するので、`-p 127.0.0.1::9000` と `http` だけでは届かない。config の `port` と `args` の食い違いを、`--port` を書かないプリセットの形でも見つける |
| T29 | `docker stop -t 0` は 64 にする。`-t` なしは受け付ける（同じ決定） | hub は、`StopGrace` を秒に切り上げて 1 以上にする（設計メモ §5）。0 は切り上げの誤り（`500ms` → `0` など）なので、`Calls()` を見なくても表に出す（T19 と同じ考え方）。`-t` なしは、設計メモ §5.3 の表（`docker stop [-t N] <n>`）のとおり |
| T30 | `docker run` の CLI と、コンテナを別のプロセスにする（M3。設計メモ m3-lifecycle.md §11.4）。コンテナは、テスト用バイナリの `fake-docker-container` の役で、自分の process group で動く。コンテナの stdout と stderr は、1つの pipe で CLI に渡り、CLI が自分の stderr に中継する。CLI は、書けなくても読み続ける。偽 upstream の `-hold-lock DIR` も、同じ M3 の観測のための口（§2.2） | 本物では、`docker run` の CLI そのものを SIGKILL しても、コンテナは動き続ける（設計メモ m1-hub.md §2.4 の「`Stop` は、`Done` が閉じた後…」の項の、レビューの実測。実測したのはこの場合だけ）。その「CLI は終わり、コンテナは残る」場面を作る。hub は、止まらない upstream の process group に SIGKILL を送るので、コンテナは別の group に置く。hub だけが kill -9 されたときに本物の CLI がどうなるかは、確かめていない（注（2026-12-24）: M4 で確かめた。CLI も、コンテナも、hub の後に生き続ける。[results/m4.md](results/m4.md) の §3 の #57）。コンテナが CLI の呼び出し元の pipe（hub の stderr の読み取り）を直接持つと、`os/exec` の `Wait` がコンテナの終わりまで戻らないので、出力は CLI を通す。役の名前は記録しない（呼び出しの記録は `docker` のコマンドだけ） |
| T31 | コンテナは、状態を書いた後、fd 3 で CLI に知らせ、stdin で CLI の返事を待つ。返事の前に CLI が終わっていれば（EOF）、状態を消して終了コード 1 で終わる。待っている間の SIGTERM と SIGINT では 0 で終わる | CLI が起動の途中で kill されたとき、誰にも見られていないコンテナが残らないようにする。テストの後始末（`New`）が一覧を作った後でコンテナが現れても、残らない |
| T32 | CLI は、SIGTERM と SIGINT をコンテナに伝え、コンテナと同じ終了コードで終わる。シグナルで終わったコンテナなら、そのシグナルを既定の動きに戻して、自分に送り直す | M1 からの、ほかのパッケージのテストの期待（`docker stop` の後の 0、`docker rm -f` の後の SIGKILL での終わり）を、書き換えずに保つ。本物の `--sig-proxy` にも当たる |
| T33 | `docker ps` は、label の filter と `--format`（Go の template）だけを受け付け、欄を7つに限る。失敗の再現は、失敗、途中で切れた出力、同じ行の2回の3つ | M3 の `doctor` が、key ごとに `docker ps -a --filter label=...` で残りのコンテナを探す（設計メモ m3-lifecycle.md §7）。それに要る形だけを作り、ほかは 64 で見せる（T19 と同じ考え方）。切れた出力と2回の出力は、`doctor` が「分からない」に分ける場合（同 §11.3）を作るため。切れた行は、最後の行の半分（切り上げ）にして、改行を付けない |
| T34 | id は、コンテナごとの乱数の 64 桁の16進数にし、`docker ps` は `--no-trunc` がなければ先頭の 12 桁を出す。label は状態のファイルに書くが、`Containers()` の `Container` には入れない | 本物の id の形に合わせる。`Container` を `==` で比べるテスト（M1 から）を、そのまま保つ。label は `docker ps` で見る |
| T35 | 偽 upstream の `-hold-lock DIR` は、listen の前に `DIR/<pid>.lock` の lock を取り（取れるまで待つ）、`DIR/stop` を 20ms ごとに見て、現れたら終了コード 0 で止まる。SIGPIPE を無視するのは、このフラグがあるときだけ。lock のファイルは消さない | テストが、hub ごとの upstream の生死を、pid に signal を送らずに見て、終わらせるため（設計メモ m3-lifecycle.md §11.1）。listen の前に取れば、ready の後は必ず持たれている。待つのは、テストの `HoldsLock` が一瞬だけ共有の lock を取るため。`HoldsLock` を共有の lock にするのは、同時の2つの確かめが、互いの lock を upstream のものと取り違えないため（`fakedocker` の状態の確かめと同じ）。SIGPIPE をいつも無視すると、M1、M2 のテストの upstream の終わり方まで変わるので、このフラグに限る。ファイルを残すのは、「ファイルがない」（pid の誤り）と「lock が取れる」（終わった）を分けるため。空の値も 2 にするのは、指定の誤りが、lock のない普通の起動に化けないため |
| T36 | 寿命の上限（`FAKE_DOCKER_MAX_LIFETIME`）は無効にできず、コンテナの状態を書く前から数える。SIGTERM に答えないコンテナは `ignore_term` で作り、SIGSTOP は使わない。コンテナのプロセスの環境は、`FAKE_DOCKER_*`、`GORACE`、`-e` の変数だけ。CLI がコンテナに伝える signal は、コンテナを回収（`Wait`）する前に止める。偽物自身のテストのために、CLI を返事の前で止め、返事を送らせない口（`FAKE_DOCKER_PAUSE_BEFORE_GO_AHEAD`）を置く（PR のレビューを受けた決定、2026-12-08） | 親のテストが死んでも、port と lock を持つプロセスが開発機に残り続けないため。止めた（SIGSTOP）プロセスは時計が進まず、寿命でも終わらない。環境を絞るのは、コンテナに要らない値（テストの環境の secret になりうるもの）を渡さないため。回収した後の pid は別のプロセスに使い回されうるので、そこへ signal を送らない。返事の前で止める口は、CLI が見なかったコンテナが自分で消えることを、時間に頼らずに試すため。そこで返事を送らないのは、寿命と返事のどちらが先にコンテナに届くかを、時計の競争にしないため |

## 7. 偽の `git`

relay が repo root を求める `git rev-parse --show-toplevel`（`state.RepoRoot`）を、本物の `git` なしで試すための代役。仕様の出どころは設計メモ [m2-relay.md](design/m2-relay.md) の §4.1。`internal/state` のテストと、M2 の cli のテスト（relay の入口）が使うので、package 専用にせず `internal/testutil` に置く。本物の `git` での確認（worktree、submodule、Command Line Tools のない Mac の `/usr/bin/git`）は、M4 の手動の確認に回す（設計メモ §16）。→ worktree と submodule は、本物の `git` で確かめた（2026-12-23。[results/m4.md](results/m4.md) の §9）。Command Line Tools のない Mac は、行わない（README §10 の D109）。

- **POSIX の sh のスクリプト**（`testdata/bin/git`）。開発用のコンテナでは dash、macOS では bash 3.2（sh として）で動く。op のモックと同じく、リポジトリの中のファイルをそのまま使う（`New` が cwd から上にたどって探す。cwd を変える前に呼ぶ）。mode 100755 でコミットしてある。
- **受け付けるのは `rev-parse --show-toplevel` の2つの引数だけ。** ほかの引数（`-C`、`--git-dir`、引数の追加など）は、終了コード 64 と、`git mock:` で始まる stderr（偽物の使い方の誤り）。
- テスト用バイナリを起動し直す形（偽の `docker`）にしないのは、出力が1行だけで、Go で書くほどの検査がないため。`TestMain` に hook は要らない。

### 7.1 使い方

```go
g := fakegit.New(t)                          // スクリプトを探し、呼び出しの記録を t.TempDir() に作る
g.SetToplevel(repo)                          // rev-parse --show-toplevel が出すパス
g.SetExit(128, "fatal: ...")                 // 代わりに、この1行を stderr に出して 128 で終わる（任意。0 で解除）

// 土台の環境変数は、必要なものだけにする。os.Environ() をそのまま渡さない
env := g.Env([]string{"PATH=/usr/bin:/bin"}) // PATH の先頭にスクリプトのフォルダ、FAKE_GIT_* を設定
g.RequireFirstInPath(t, pathOf(env))         // `git` の解決先が偽物であることを、実行の前に確かめる
root, err := state.RepoRoot(ctx, dir, env)
calls := g.Calls()                           // 実行ごとの cwd（pwd の出力）と引数。順番どおり
```

**本物の `git` に届かせないための決まり**（op のモックの §1.1、偽の `docker` の §6.1 と同じ考え）

- 開発機の Mac にも、開発用のコンテナにも、CI にも、本物の `git` がある（`/usr/bin/git`）。偽物を PATH の先頭に置き、**`git` を名前で実行する前に、`g.RequireFirstInPath(t, pathList)` で解決先が偽物であることを確かめる**。`fakegit.Resolve(pathList)` は解決先を返すだけ。どちらも何も実行しない。
- 「`git` が PATH にない」場合を試すテストは、PATH を空のフォルダ（と、`procenv.LookPath` が使わない相対の要素）だけにし、`fakegit.Resolve` の `ok` が false であることを確かめてから実行する。
- 偽物を直接実行するときは `g.Path()`（絶対パス）を使う。`BinDir()` と `Path()` は絶対パスを返す（相対だと `procenv.LookPath` がその要素を使わず、本物に届く）。
- `Env` が返す環境は、その時点の設定で作る。後の `SetToplevel` と `SetExit` は、作り直した `Env` にだけ効く。`base` にあった `FAKE_GIT_*` は捨てる。

### 7.2 環境変数

| 環境変数 | 内容 |
|---|---|
| `FAKE_GIT_TOPLEVEL` | `rev-parse --show-toplevel` が、この値と改行を出す。`FAKE_GIT_EXIT` がない（か 0 の）ときに必須。なければ 64 |
| `FAKE_GIT_EXIT` | 0 でなければ、`FAKE_GIT_STDERR`（なければ本物に似せた `fatal: not a git repository ...`）を stderr に出し、この終了コードで終わる。数でなければ 64 |
| `FAKE_GIT_STDERR` | `FAKE_GIT_EXIT` のときの stderr の1行。テストは、目印の文字列を入れて、エラーにその文字列が入らないこと（git の文言を出さない決まり。設計メモ §3.1）を確かめる |
| `FAKE_GIT_CALL_LOG` | 呼び出しごとに1行を、引数を見る前に追記する（断った呼び出しも残る）。行は、`pwd` の出力と、引数をタブで区切ったもの。テストは、タブと改行を含む引数を渡さない（エスケープしない） |

### 7.3 本物と違うところ

- `rev-parse --show-toplevel` 以外は何もできない。`GIT_DIR`、`safe.directory`、worktree、submodule の扱いは、本物でしか確かめられない（M4 の手動の確認）。→ worktree と submodule は確かめた（2026-12-23。[results/m4.md](results/m4.md) の §9）。`GIT_DIR` と `safe.directory` は、確かめていない。
- 本物は、git の外で終了コード 128 と `fatal: not a git repository ...` を出す。Command Line Tools のない Mac の `/usr/bin/git` は、インストールの案内を出して 0 でない終了コードで終わる【推測。この文書では試していない】。偽物は、どちらも `SetExit` で作る。relay は終了コードだけを見て、文言で分岐しない。
- 記録の cwd は `pwd` の出力なので、symlink を解いていないことがある。テストは `filepath.EvalSymlinks` を通して比べる。
