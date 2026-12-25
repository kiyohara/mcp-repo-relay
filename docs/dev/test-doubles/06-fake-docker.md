# 6. 偽の `docker` コマンド

`kind = "docker"` の upstream を、実物の Docker なしで検証するための代役。仕様の出どころは設計メモ [m1-hub/](../design/m1-hub/README.md) の §5.3 と、[m3-lifecycle/](../design/m3-lifecycle/README.md) の §11.4。hub と、M3 の `doctor` が使う6つのコマンド（`run`、`port`、`stop`、`rm -f`、`image inspect`、`ps`）だけに対応する。実物の Docker は、ホストの E2E だけで検証する（仕様 §14.1）。

- **`docker run` の CLI と、コンテナは、別のプロセス**（M3 から。T30）。CLI は、テスト用バイナリを `fake-docker-container` の役で、自分のものとは別の process group に起動し、それをコンテナとする。コンテナが、`127.0.0.1` の空いている port で偽 upstream（`fakeupstream.NewHandler`）を動かし、自分のことを状態のフォルダに書く。ほかのコマンドは、そこからコンテナを見つける。CLI は、コンテナを見張り、その終わり方で終わるだけ。**CLI の返事（§6.4、T31）の後は、CLI（やその process group）を SIGKILL しても、コンテナは動き続ける。** 本物で同じことを確かめてあるのは、CLI そのものを SIGKILL した場合だけ（T30）。返事の前に CLI が終わったコンテナは、自分で消える（T31）。返事の後のコンテナを終わらせるのは、`docker stop`、`docker rm -f`、`New` の後始末、寿命の上限、コンテナ自身の失敗の再現（`crash_after` など）だけ。
- **終了コード 64 と、`docker mock:` で始まる stderr は、偽物の使い方の誤り**（hub が組み立ててはいけない引数、未対応のコマンド、`FAKE_DOCKER_*` の不正な値）。それ以外の終了コードは、本物の `docker` に合わせてある。

## 6.1 使い方

偽物は、固定の bash の shim（`testdata/bin/docker`）と、Go の実装からなる。別のバイナリは作らない。shim が、**テスト用バイナリ自身を `fake-docker` の役で起動し直す**（偽 upstream の §2.2 と同じ流儀）。そのため、偽の `docker` を使うテストの package は、`TestMain` で hook を呼ぶ。shim は、起動し直す前に `GORACE=atexit_sleep_ms=0` を設定する（すでに設定されていれば、空でも残す。race つきのテスト用バイナリが、docker のコマンドのたびに約 1 秒眠らないように。仕様 §10 の D42）。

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

## 6.2 対応するコマンド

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

## 6.3 環境変数と、失敗の再現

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

## 6.4 呼び出しの記録と、状態

**呼び出しの記録**（`FAKE_DOCKER_CALL_LOG`）: 呼び出しごとに1行を、ほかの何よりも先に、1回の追記で書く。行は、`docker` と引数をタブで区切ったもの。引数の中の `%`、タブ、改行、復帰は `%25`、`%09`、`%0A`、`%0D` と書く（op のモックと同じ書式。`Calls()` が元に戻す）。

- 受け付けた `docker run` の行には、引数の後ろに `%env` という欄と、`-e` の名前ごとの `NAME=set` か `NAME=unset`（docker コマンドの環境にあったかどうか）が続く。引数の `%` は必ず `%25` になるので、`%env` が引数と重なることはない。`Calls()` は引数だけを返し、`RunCalls()` がこの欄を `Env` に入れる。
- **値は書かない。** `-e NAME=value`（64 で断る形）が渡された場合も、記録には `NAME=[REDACTED]` と書き、stderr にも値を出さない（§3 の 4）。

**状態**（`FAKE_DOCKER_STATE`）: コンテナごとに `<名前>.json`（名前、id、コンテナのプロセスの pid、CLI の pid、host の port、コンテナの port、image、label）。コンテナのプロセスは、生きている間、このファイルの排他の lock（`flock`）を持ち続ける。ほかのコマンドと `Containers()` は、lock が取れるかどうかで、コンテナが動いているかを見る。id は、コンテナごとに乱数で作る 64 桁の16進数。

- コンテナが自分で終わるとき（SIGTERM、`crash_after`、遅延の後の `exit_early`、寿命の上限）は、`--rm` に合わせて、自分の状態を消す。
- SIGKILL されたコンテナのプロセスの状態のファイルは残るが、lock が外れているので、コンテナとしては扱わない（`port` と `stop` は 1、`rm -f` は 0、`Containers()` と `ps` には出ない。同じ名前の `run` は通る）。
- CLI だけが SIGKILL されたときは、コンテナは動き続け、状態も lock もそのまま（`Containers()` に出て、`port`、`stop`、`rm -f`、`ps` が効く）。
- **CLI が見なかったコンテナは残らない**（T31）。コンテナは、状態を書いた後、CLI に知らせて、CLI の返事を待つ。返事の前に CLI が終わっていれば、状態を消して終わる（終了コード 1）。そのため、CLI が返事をしないまま終わったコンテナは、一瞬見えることはあっても、残らない。テストの後始末が見落とすコンテナも、残らない。
- テストは、このファイルを直接読まずに、`Containers()` を使う。

## 6.5 本物の Docker と違うところ、確かめられないこと

**F と H のテストは、下の違いに当たる偽物の挙動を、期待値にしない**（とくに、`--listen-host` の扱い、ready の遅延の間の失敗の形、SIGKILL された `docker run` の終了コード）。本物では結果が違うので、偽物に合わせた期待値は、実装を本物からずらす。

- **「`docker run` の CLI だけが終わって、コンテナが残る」場面は、M3 から作れる**（T30）。CLI か、その process group を SIGKILL する。M1 の偽物では作れなかったので、`Done` の後の `Stop` が `rm -f` を呼ぶことは、`crash_after` の後で `Calls()` の最後を見て確かめていた（設計メモ m1-hub/ §8）。
- **CLI とコンテナのつなぎ方は、本物の仕組みとは違う。** 本物の CLI は daemon を通してコンテナにつながる。偽物の CLI は、コンテナの親のプロセスで、pipe でつながる。コンテナが状態を書いた後、CLI の返事を待つ手順（§6.4、T31）は、偽物だけのもの。本物で、CLI が起動の途中で kill されたときにコンテナが残るかどうかは、確かめていない。
- **SIGKILL されたときの `docker run` の終わり方が違う。** `docker stop` の時間切れや `docker rm -f` でコンテナが SIGKILL されると、偽物の `docker run`（CLI）も同じシグナルで自分を終わらせる（Go の `ExitCode()` は -1。T32）。本物の attached の `docker run` は、コンテナの終了コードで、ふつうに終わる（`docker stop` の時間切れの SIGKILL でも、`docker rm -f` でも 137。Docker Desktop で確かめた。2026-12-22。[results/m4.md](../results/m4.md) の §2.1 の #19、#25）。テストは、この場合の終了コードやシグナルの名前を期待値にしない。
- **`docker ps` は、本物よりずっと狭い**（§6.2）。filter は label だけ、`--format` は必須で、欄は7つだけ。`State` と `Status` はいつも `running` と `Up`。本物の `-a` は、終わったコンテナ（`Exited`、`Removal In Progress` など）も出すが、偽物のコンテナは終わると消えるので、出すものがない。本物の `{{.Labels}}` の並び順は、決まっていないと思われる【推測。確かめていない】（偽物は key の順）。読む側は、`{{.Labels}}` の並びに頼らず、`{{.Label "<key>"}}` を使う。
- `docker run` の引数の綴りは、本物より厳しい（§6.2）。
- **`--listen-host` の扱いは、本物のコンテナと逆。** 偽物は、偽 upstream の規則を写しているので、`--listen-host 127.0.0.1` を通し、`0.0.0.0` を終了コード 2 で断る。本物のコンテナでは、loopback に bind すると port の公開ごしに届かず、全インターフェイスに bind するのが正しい。GitHub のプリセットは `args = ["http"]` で、`--listen-host` を付けないので、当たらない。hub のテストでも、docker の upstream に `--listen-host` を付けない。
- **ready の遅延の間の失敗の形が違う（本物の形は、2026-12-22 に Docker Desktop で確かめた。接続はすぐに閉じられ、EOF になる。[results/m4.md](../results/m4.md) の §2.1 の #20）。** 偽物は、listen したまま accept しないので、ready の `GET` は応答を待ち続け、1回ごとの期限（2 秒）で失敗する。本物（Docker Desktop の port の転送）は、コンテナの中でまだ誰も listen していないとき、接続を受けてすぐに閉じる。hub の ready の確認は、期限切れだけでなく、EOF や reset も「待って繰り返す」として扱う必要があるが、その誤りは、偽物では見つからない。
- `port` と `-p` が食い違ったとき、本物は「起動するが、届かない」（ready にならない）。偽物は、起動の失敗（終了コード 2）にする（§6.2）。
- メッセージ（`Cannot connect to the Docker daemon ...`、`Error response from daemon: No such container: ...` など）は、本物に似せた近似。hub は、docker の文言で分岐しない。
- `docker image inspect` の出力は、本物の項目を持たない（JSON の配列ではある）。
- `exit_early` だけでは、コンテナができる前に `docker run` が終わる。本物では、コンテナができて `docker port` が成功した後に終わることもある。その場面は、`FAKE_DOCKER_READY_DELAY` を重ねて作る（§6.3）。
- 同じ名前の `docker run` を同時に起動したときの勝ち負けは、厳密ではない（hub は、名前に乱数を入れる）。同じ名前の `run` と、残った状態のファイルを最初に見るコマンドが同時に走ると、新しいほうの状態を消すこともありうる。
- image の pull、network、volume、`docker logs`、`docker wait`、`docker kill`、`docker inspect` などは、ない。

## 6.6 設計判断と理由

§4 の表の続き。

| # | 判断 | 理由 |
|---|---|---|
| T17 | 偽の `docker` は、固定の bash の shim（`exec "$FAKE_DOCKER_BIN" fake-docker "$@"`）と、テスト用バイナリの起動し直しにする。役の切り替えは第1引数（`fake-docker`） | `docker` という名前で PATH に置く必要があり、テストの実行中に `go build` はできない（仕様 §14.1）。引数の検査を bash 3.2 で書くより Go のほうが確かで、偽 upstream を同じプロセスの中で動かせる。shim を固定のファイルにするのは、op のモックと同じ理由（T2）。shim は `exec` するので、`docker run` の pid は Go のプロセスの pid になり、シグナルがそのまま届く |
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
| T30 | `docker run` の CLI と、コンテナを別のプロセスにする（M3。設計メモ m3-lifecycle/ §11.4）。コンテナは、テスト用バイナリの `fake-docker-container` の役で、自分の process group で動く。コンテナの stdout と stderr は、1つの pipe で CLI に渡り、CLI が自分の stderr に中継する。CLI は、書けなくても読み続ける。偽 upstream の `-hold-lock DIR` も、同じ M3 の観測のための口（§2.2） | 本物では、`docker run` の CLI そのものを SIGKILL しても、コンテナは動き続ける（設計メモ m1-hub/ §2.4 の「`Stop` は、`Done` が閉じた後…」の項の、レビューの実測。実測したのはこの場合だけ）。その「CLI は終わり、コンテナは残る」場面を作る。hub は、止まらない upstream の process group に SIGKILL を送るので、コンテナは別の group に置く。hub だけが kill -9 されたときに本物の CLI がどうなるかは、確かめていない（注（2026-12-24）: M4 で確かめた。CLI も、コンテナも、hub の後に生き続ける。[results/m4.md](../results/m4.md) の §3 の #57）。コンテナが CLI の呼び出し元の pipe（hub の stderr の読み取り）を直接持つと、`os/exec` の `Wait` がコンテナの終わりまで戻らないので、出力は CLI を通す。役の名前は記録しない（呼び出しの記録は `docker` のコマンドだけ） |
| T31 | コンテナは、状態を書いた後、fd 3 で CLI に知らせ、stdin で CLI の返事を待つ。返事の前に CLI が終わっていれば（EOF）、状態を消して終了コード 1 で終わる。待っている間の SIGTERM と SIGINT では 0 で終わる | CLI が起動の途中で kill されたとき、誰にも見られていないコンテナが残らないようにする。テストの後始末（`New`）が一覧を作った後でコンテナが現れても、残らない |
| T32 | CLI は、SIGTERM と SIGINT をコンテナに伝え、コンテナと同じ終了コードで終わる。シグナルで終わったコンテナなら、そのシグナルを既定の動きに戻して、自分に送り直す | M1 からの、ほかのパッケージのテストの期待（`docker stop` の後の 0、`docker rm -f` の後の SIGKILL での終わり）を、書き換えずに保つ。本物の `--sig-proxy` にも当たる |
| T33 | `docker ps` は、label の filter と `--format`（Go の template）だけを受け付け、欄を7つに限る。失敗の再現は、失敗、途中で切れた出力、同じ行の2回の3つ | M3 の `doctor` が、key ごとに `docker ps -a --filter label=...` で残りのコンテナを探す（設計メモ m3-lifecycle/ §7）。それに要る形だけを作り、ほかは 64 で見せる（T19 と同じ考え方）。切れた出力と2回の出力は、`doctor` が「分からない」に分ける場合（同 §11.3）を作るため。切れた行は、最後の行の半分（切り上げ）にして、改行を付けない |
| T34 | id は、コンテナごとの乱数の 64 桁の16進数にし、`docker ps` は `--no-trunc` がなければ先頭の 12 桁を出す。label は状態のファイルに書くが、`Containers()` の `Container` には入れない | 本物の id の形に合わせる。`Container` を `==` で比べるテスト（M1 から）を、そのまま保つ。label は `docker ps` で見る |
| T35 | 偽 upstream の `-hold-lock DIR` は、listen の前に `DIR/<pid>.lock` の lock を取り（取れるまで待つ）、`DIR/stop` を 20ms ごとに見て、現れたら終了コード 0 で止まる。SIGPIPE を無視するのは、このフラグがあるときだけ。lock のファイルは消さない | テストが、hub ごとの upstream の生死を、pid に signal を送らずに見て、終わらせるため（設計メモ m3-lifecycle/ §11.1）。listen の前に取れば、ready の後は必ず持たれている。待つのは、テストの `HoldsLock` が一瞬だけ共有の lock を取るため。`HoldsLock` を共有の lock にするのは、同時の2つの確かめが、互いの lock を upstream のものと取り違えないため（`fakedocker` の状態の確かめと同じ）。SIGPIPE をいつも無視すると、M1、M2 のテストの upstream の終わり方まで変わるので、このフラグに限る。ファイルを残すのは、「ファイルがない」（pid の誤り）と「lock が取れる」（終わった）を分けるため。空の値も 2 にするのは、指定の誤りが、lock のない普通の起動に化けないため |
| T36 | 寿命の上限（`FAKE_DOCKER_MAX_LIFETIME`）は無効にできず、コンテナの状態を書く前から数える。SIGTERM に答えないコンテナは `ignore_term` で作り、SIGSTOP は使わない。コンテナのプロセスの環境は、`FAKE_DOCKER_*`、`GORACE`、`-e` の変数だけ。CLI がコンテナに伝える signal は、コンテナを回収（`Wait`）する前に止める。偽物自身のテストのために、CLI を返事の前で止め、返事を送らせない口（`FAKE_DOCKER_PAUSE_BEFORE_GO_AHEAD`）を置く（PR のレビューを受けた決定、2026-12-08） | 親のテストが死んでも、port と lock を持つプロセスが開発機に残り続けないため。止めた（SIGSTOP）プロセスは時計が進まず、寿命でも終わらない。環境を絞るのは、コンテナに要らない値（テストの環境の secret になりうるもの）を渡さないため。回収した後の pid は別のプロセスに使い回されうるので、そこへ signal を送らない。返事の前で止める口は、CLI が見なかったコンテナが自分で消えることを、時間に頼らずに試すため。そこで返事を送らないのは、寿命と返事のどちらが先にコンテナに届くかを、時計の競争にしないため |
