# exec の port の窓の調査で使った PoC（原本）

調査メモ [m1-port-window.md](../m1-port-window.md) の実測に使った PoC の原本。README §10 の D53 は、exec の port の窓を閉じる確認（A1b'）を M2 の最初の PR で実装し、**組んだ後に、調査メモの場面 J、G、G' を含めて当て直す**、としている。そのときに、場面の作り方をここから取る。

- **製品のコードでもテストでもない。保守しない。** 2026-12-01 の調査のときの形のまま置いてある。main の変化に合わせて直すことはしない。
- `go build ./...`、`go vet ./...`、`go test ./...`、`golangci-lint run` の対象にならないよう、拡張子に `.txt` を足してある（`*.go.txt`、`*.s.txt`）。動かすときは、下の手順で一時フォルダに `.txt` を外して写す。
- 2026-12-04 の main（`552ec8b`）で、テスト用バイナリを作れることだけを確かめた（`go test -c`。Linux と darwin/arm64）。動かしてはいない。
- token は、どれも `github_pat_dummy` で始まるダミー（`github_pat_dummy_poc`）。本物の `op`、本物の Docker、外向きの通信は使わない。

## 1. 版の関係と、置いたもの

調査では、PoC が4つの版に分かれていた（どれも一時フォルダ。いまは消えうる）。後の版は、前の版にファイルを足し、数えるものと flag を足しただけなので、**いちばん後の版だけを置いた。**

| 版 | 作った人 | 前の版との違い |
|---|---|---|
| 1. 調査者の PoC | 調査者 | — |
| 2. レビュー役の PoC | 1回目のレビュー役 | `rv_*`、`libproc_*` を足した。`harness_test.go` に、断った回を張る前・張った後に分けて数えるものを足し、`main_test.go` に役（`rv-joiner`、`rv-bind`）を、`scenes_test.go` に flag（`-poc.every`、`-poc.rscenes`）を足した。既定の値では、1 と同じ動き |
| 3. 調査者の再現 | 調査者 | 2 に `probe_test.go` を足した |
| 4. レビュー役の2回目 | 2回目のレビュー役 | 3 に `late_*` を足した（G'） |

ここに置いたのは 4（`diff -r` で、1〜3 の各ファイルが 4 と同じか、上の差だけであることを確かめた）。

`hub-pr31/` は、別の出どころ（§4）。

## 2. ファイルと場面

場面の名前は、調査メモ §3.1 と §5.1.3 のもの。候補の名前は、PoC の中では `base`（A0。いまの main の形）、`ready`（A1a）、`conn`（A1b）、`line`（A2）。

| ファイル | 中身 |
|---|---|
| `main_test.go.txt` | `TestMain`。テスト用バイナリの役（`poc-child`: upstream の代わり、`poc-crossuid`、`rv-joiner`、`rv-bind`） |
| `harness_test.go.txt` | 小さな hub。本物の `upstream.StartExec` で子を起動し、hub の dial の関門（`Done` の後は dial しない）を真似た転送役と、候補の確認を挟む。相手の listener（`impostor`）と `pollBind` |
| `owner_linux_test.go.txt` | Linux の持ち主の確認（`/proc/net/tcp{,6}`、`/proc/*/stat`、`/proc/<pid>/fd`）。`findGroupListener` と `recheck` |
| `owner_darwin_test.go.txt` | macOS の持ち主の確認（`struct socket_fdinfo` の offset と、`soi_options` の `SO_REUSEPORT`）。同じ2つの関数 |
| `procinfo_darwin_test.go.txt` | macOS の `proc_info(2)` を、生の trap（`syscall.Syscall6(SYS_PROC_INFO, ...)`）で呼ぶ部分と、offset を求めた `TestDiscoverProcInfo` |
| `discover_darwin_test.go.txt` | `TestDiscoverPcblist`（`net.inet.tcp.pcblist_n` の形を見た。調査メモ §5.1.7） |
| `libproc_darwin_arm64.go.txt`、`libproc_darwin_arm64.s.txt` | libproc（`proc_pidfdinfo`、`proc_listpgrppids`）を cgo なしで呼ぶ trampoline。`golang.org/x/sys/unix` の形に倣って書いたもの。**darwin/arm64 だけ**（amd64 の asm はない） |
| `scenes_test.go.txt` | `TestStartScenes`（S1〜S4）、`TestRuntimeScenes`（R1〜R3） |
| `other_test.go.txt` | `TestCoexist`、`TestPerf`、`TestFDPassing`（A3）、`TestUnixSocket`（A5） |
| `crossuid_linux_test.go.txt`、`crossuid_other_test.go.txt` | `TestCrossUID`（Linux、root で動かす） |
| `rv_test.go.txt` | レビュー役の攻め方: `TestRVCoexist`、`TestRVGap`、`TestRVReusePortRace`、`TestRVJoin`、`TestRVSpawnLatency` |
| `rv_linux_test.go.txt`、`rv_darwin_test.go.txt` | `TestRVCrossUIDBind`（Linux、root）、`TestRVLibproc`（macOS） |
| `probe_test.go.txt` | `TestProbeReusePort`（bind だけの試し） |
| `late_test.go.txt`、`late_linux_test.go.txt`、`late_darwin_test.go.txt` | `TestRV2LateReusePort`（G'） |

| 場面、確かめたこと（調査メモの節） | テスト | 主な flag、条件 |
|---|---|---|
| S1〜S4（§4） | `TestStartScenes` | `-poc.runs`（既定 10） |
| R1〜R3（§4、注3） | `TestRuntimeScenes` | `-poc.rscenes`（既定 `R1,R2,R3`）、`-poc.every`（相手の bind の間隔。既定 200µs。注3 の測り直しは `-poc.every=20us -poc.runs=50`） |
| R4 | なし（PR #32 のコメントの実測。hub の一時テストで、写しは残っていない。§4） | — |
| J（§5.1.3） | `TestRVJoin` | 同じ session と、別の session（`Setsid`）の両方を回す |
| G（§5.1.3）。hook の形と競争の形 | `TestRVGap` の B、`TestRVReusePortRace`（C） | Linux で意味がある（macOS は ready で断る） |
| G'（§5.1.3） | `TestRV2LateReusePort` | 各 5 回で固定 |
| 隙 A（§5.1.3） | `TestRVGap` の A | — |
| 試しの bind（§5.1.4） | `TestProbeReusePort` | 各組 10 回で固定 |
| bind の共存（§5.1.2 の表） | `TestCoexist`（`127.0.0.1`、`0.0.0.0`、`[::]`）、`TestRVCoexist`（v6only、v4-mapped を足したもの） | — |
| 別のユーザー（§5.1.2。Linux） | `TestCrossUID`、`TestRVCrossUIDBind` | dev コンテナの root で動かす。root でなければ skip |
| libproc と、バッファの長さ（§5.1.5、§5.1.6） | `TestRVLibproc` | darwin/arm64 だけ |
| `struct socket_fdinfo` の offset（§5.1.2） | `TestDiscoverProcInfo` | macOS だけ |
| 費用（§5.1.2） | `TestPerf` | `-poc.procs=500`（眠るプロセスを足す。502 個の測定） |
| A3、A5（§5.4） | `TestFDPassing`、`TestUnixSocket` | — |
| S2 の子の起動から listen まで（§4 の注1） | `TestRVSpawnLatency` | — |

## 3. 動かし方

どれも、worktree の中で、製品のコードを変えずに行う。結果は `t.Logf` に出るので、`-v`（`-test.v`）を付ける。終わったら、写したフォルダとテスト用バイナリを消す。**写したフォルダはコミットしない**（置いたままだと、`scripts/dev.sh check` の対象になる）。

### 3.1 写す

リポジトリの直下に一時フォルダ（例: `zz-portpoc/`）を作り、このフォルダの `*.txt` を、`.txt` を外した名前で写す（`hub-pr31/` は写さない）。

```sh
mkdir zz-portpoc
for f in docs/investigation/m1-port-window-poc/*.txt; do cp "$f" "zz-portpoc/$(basename "$f" .txt)"; done
```

複合コマンドを使えない場合は、`cp docs/investigation/m1-port-window-poc/harness_test.go.txt zz-portpoc/harness_test.go` を、ファイルごとに1回ずつ行う。

PoC は `internal/upstream` の `PickLoopbackPort`、`StartExec`、`ExecSpec`、`Options`、`StartError` を使う。これらの形が変わっていたら、作るところで失敗する。そのときは、写した側を直す（ここに置いた原本は直さない）。

### 3.2 Linux（dev コンテナ。root）

```sh
scripts/dev.sh go test -v -run 'TestStartScenes|TestRuntimeScenes' ./zz-portpoc/ -args -poc.runs=10
scripts/dev.sh go test -v -run 'TestRVJoin|TestRVGap|TestRVReusePortRace|TestRV2LateReusePort' ./zz-portpoc/
```

- テストの時間: `TestStartScenes` と `TestRuntimeScenes` は、既定の 10 回で数分かかる。全部を1度に流すときは `-timeout 30m` を足す。
- 調査メモ §2 の「`go test` から動かす場合と、テスト用バイナリを bind mount の上から実行する場合で、S2 が入れ替わる」を見るときは、バイナリを作ってから実行する（`bin/` は gitignore 済み）。

  ```sh
  scripts/dev.sh go test -c -o bin/portpoc.test ./zz-portpoc/
  scripts/dev.sh bin/portpoc.test -test.v -test.run TestStartScenes -poc.runs=10
  ```

- **別の uid の場面:** dev コンテナは root で動くので、`TestCrossUID` と `TestRVCrossUIDBind` は、テストの中で `SysProcAttr.Credential` を使い、相手を uid 65534、確認役を uid 1000 で起動する。何も用意は要らない。root でないコンテナでは skip する。子がふつうのユーザーで、相手が別のユーザーの組（調査メモ §10 の未確認）を作るには、テストを書き足す必要がある。

### 3.3 macOS（`scripts/test-darwin.sh`）

**先に、呼ばれたことを記録するだけの stub の `op` を PATH の先頭に置き、最後に記録が空であることを確かめる**（PoC は `op` を呼ばないが、このリポジトリの決まり）。

```sh
scripts/test-darwin.sh ./zz-portpoc -- -test.v -test.run 'TestRVJoin|TestRVGap|TestRV2LateReusePort|TestRVLibproc|TestProbeReusePort'
scripts/test-darwin.sh ./zz-portpoc -- -test.v -test.run 'TestStartScenes|TestRuntimeScenes' -poc.runs=10
```

- PoC の flag（`-poc.runs` など）は、`--` の後ろに `-test.` を付けずに書く（`--` の後ろはそのままテスト用バイナリに渡る）。
- `libproc_darwin_arm64` は arm64 だけなので、Intel の Mac（`test-darwin.sh` が amd64 で作る）では作れない。amd64 で動かすには、asm を書き足す。
- 作ったバイナリは `bin/darwin-test/zz-portpoc.test` に残る。終わったら消す。
- macOS の別のユーザーの場面は、調査では作れなかった（アカウントを作れなかった）。作るには、別のユーザーのアカウントで `poc-crossuid listen <port>` の役を動かす手順が要る（未整備）。

### 3.4 当て直すとき（D53）

A1b' を組んだ後は、PoC の `findGroupListener` と `recheck` ではなく、製品の確認を通して場面を作り直す。少なくとも次の場面を当て、token が相手に届くか、どの確認で断ったかを見る。製品がどう振る舞うべきか（何を断るか、断ったときにどうするか）は、M2 の設計で決まる（D53、調査メモ §9 の判断点 1、3〜6）。結果は、調査メモ §5.1.4 の「直した形でも残るもの」と照らす。

- J: 同じ session と別の session から、子の group に入る（`TestRVJoin` の作り）。
- G: 子が最初から `SO_REUSEPORT` を立てる。hook の形と競争の形（`TestRVGap` の B、`TestRVReusePortRace`）。
- G': 子が ready の後に `SO_REUSEPORT` を立てる（`TestRV2LateReusePort`）。
- S1〜S4、R1〜R3、隙 A（`TestStartScenes`、`TestRuntimeScenes`、`TestRVGap` の A）。

## 4. `hub-pr31/`: PR #31 の作業中に使った一時テスト

PR #31（ready の後に upstream の port を取られたときの `startReady` の再試行）の作業中に、起動の窓を `internal/hub` の中で作ったテストの写し。`package hub` で、`internal/hub` のテストの helper（`newRunEnv`、`leakConfig`、`rawArg`、`envToken`、`unixClient`、`h.hooks.startExec` など）に頼る。PR #31 の作業中（2026-12-01）のブランチに対して書いたもので、**いまの main で作れるかは確かめていない。** 動かすときも、`internal/hub` に置くのは、その場の一時フォルダの worktree だけにする。

| ファイル | 中身 |
|---|---|
| `zz_impostor_test.go.txt` | 子の起動の前に、相手が port を取る（S1 と同じ形）。本物の `run` と MCP のクライアントで、hub が ready になるか、`address already in use` がログに出るかを見る。`Late` は、クライアントが 300 ms 遅れて来る形 |
| `zz_injected_test.go.txt` | 同じ形で、`OnReady` の直後に送った要求の、注入したヘッダ（`Authorization` と `X-Raw`）が相手に届くかを数える |
| `zz_diag_test.go.txt` | 窓の場面ではない。`PickLoopbackPort` で選んで閉じた port を、すぐ bind し直せるかを、ほかの通信がある場合とない場合で 3000 回試す診断（macOS で一瞬だけ port を持つ正体不明のもの。調査メモ §5.4 の A4）。この観察を作る手順はほかにないので残した |

運転中・終了のときの窓（R1〜R4）を `internal/hub` の中で作った一時テスト（`zz_window_test.go`）は、その作業の後に消されていて、写しは残っていない（PR #32 のコメントの冒頭）。同じ場面は、`TestRuntimeScenes` が作る。

## 5. 置かなかったもの

- Apple の XNU のヘッダの写し（`bsd/sys/proc_info.h` と、その base64）。他者の著作物のため。PoC は、offset と定数の値を自分で書いている（`owner_darwin_test.go.txt`、`procinfo_darwin_test.go.txt`）。ヘッダからの長い写しはない。
- github-mcp-server v2.3.0 のソースの写し（調査メモ §5.4 で読んだもの）。他者の著作物のため。読むときは、v2.3.0 の tag の `cmd/github-mcp-server/main.go`、`pkg/http/server.go`、`docs/streamable-http.md`。
- テスト用バイナリ、実行のログ（`linux-scenes.log`、`darwin-scenes.log`、`go test` の出力）、作業のメモ（`notes-round2.md` など）。数字は調査メモの本文に写してある。
- レビューの全文（PR #33 のコメント）と、レビュー役のメモ `second-window.md`（PR #32 のコメント）。PR に残っている。
