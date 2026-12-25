# 14. 開発・配布

- **言語とツールチェーン:** Go（`go.mod` の `go 1.26.0` / `toolchain go1.26.11`）。`CGO_ENABLED=0`。Go はホストに入れず、Docker の `dev` コンテナで動かす（§14.2、D15）。
- **依存:** 最小限にする。TOML parser は `github.com/BurntSushi/toml`（D32）。CLI は標準の `flag` か軽量なライブラリ。MCP の Go SDK はテスト用の偽 upstream で使う（relay 本体の中継は自前で書く。§11-3）。
- **配布:** GoReleaser + GitHub Releases + `kiyohara/homebrew-tap`（slapex の release 基盤を流用）。

## 14.1 テストの層

| 層 | 内容 | 実行場所 | 必要なもの |
|---|---|---|---|
| 単体 | config、key の計算、ヘッダ展開、lock、op provider（モック）。op のモックにない動き（process group、任意の出力と終了コード）は、package 専用の代役（`internal/secret/testdata/bin/fake-op`）で試す | `dev` コンテナ（Linux）と CI | Docker |
| 結合 | 偽 upstream + hub + relay を並列に起動。secret は op のモック、`kind = "docker"` は偽の `docker` コマンド（`internal/testutil/fakedocker`）、repo root は偽の `git`（`internal/testutil/fakegit`）。relay の結合のテスト（`internal/cli`）は、テスト用バイナリを relay の役として起動し、relay はテスト用バイナリ自身を hub として起動する（`internal/cli` の `TestMain` は、第1引数が `hub` なら hub として動く） | `dev` コンテナ（Linux）と CI | Docker |
| macOS | 上の単体と結合のテストを、macOS 向けのテスト用バイナリにして Mac で実行する（unix socket のパス長、ファイルロック、プロセスの切り離し、`$TMPDIR`。D16） | ホストの Mac（`scripts/test-darwin.sh`） | Docker（ビルド用） |
| E2E | 本物の github-mcp-server（digest 指定の image）+ 本物の `op` + GitHub API + テスト用 PAT（§14.4） | ホストの Mac。明示的に有効にしたときだけ | Docker Desktop、1Password、テスト用 PAT |
| 実機 | MCP host ごとの挙動（cwd、PATH、プロトコルバージョン） | ホストの Mac（手動。`docs/dev/manual-test/`） | 各 MCP host |

手元で確かめられる OS は macOS と、コンテナの Linux。CI は、Linux と macOS（arm64）で走る（macOS は race なし。D122）。

**テストの書き方の制約**（macOS のテストを、Go のない Mac で動かすため。D16）

- テストの実行中に `go` コマンドを呼ばない（`go build`、`go run` など）。Mac には Go がない。
- テスト対象のバイナリ、偽 upstream、op のモックは、Go がなくても Mac 上で動く形にする（例: シェルスクリプトにする。または、テスト用バイナリ自身を別の役割で起動し直す）。
- テスト用バイナリは、そのパッケージのフォルダを cwd にして実行する（`go test` と同じ。`scripts/test-darwin.sh` がそうする）。`testdata/` は相対パスで読む。
- socket と lock は `t.TempDir()` の下に置く。リポジトリのフォルダ（コンテナでは bind mount）には置かない。socket は、`t.TempDir()` の下に作った 0700 のフォルダに置く（`t.TempDir()` が返すフォルダは 0755 で、hub の親フォルダの検査に通らない。D33）。macOS では `t.TempDir()` のパスが長く、unix socket のパス長の制限（§6.1）に当たりうるので、それもテストで確かめる（M2）。**パスが OS の上限に収まらないときに限り、`os.MkdirTemp` で作った短い名前のフォルダ（0700）に置き、`t.Cleanup` で消す。**
- `kind = "docker"` の upstream は、コンテナでは偽の `docker` コマンド（`internal/testutil/fakedocker`）で引数と手順を検証する。実物の Docker は、ホストの E2E だけで検証する（`dev` コンテナには Docker の socket を渡していない）。`docker` を名前で実行する前に、解決先が偽の `docker` であることを確かめる（`op` と同じ。[docs/dev/test-doubles/](../test-doubles/README.md) の §6.1）。
- relay の repo root の解決（`git rev-parse --show-toplevel`）は、偽の `git`（`internal/testutil/fakegit`。sh のスクリプト）で確かめる。本物の `git` は使わない（本物での確認は、M4 で、手動のスクリプトで行った。2026-12-23。[docs/dev/results/m4.md](../results/m4.md) の §9）。`git` を名前で実行する前に、テスト対象が使う PATH の値を `fakegit` の `RequireFirstInPath` か `Resolve` に渡し、解決先が偽物であることを確かめる（`op` と同じ考え。[docs/dev/test-doubles/](../test-doubles/README.md) の §7）。
- package 専用の代役（op のモックや偽 upstream にない動きのためのもの）は、その package の `testdata/` か `main_test.go` に置いてよい。`internal/secret/testdata/bin/fake-op` は、名前が `op` ではなく、絶対パスでだけ実行する（名前で実行される `op` と取り違えないため）。
- 自動テスト（`go test`）は本物の `op` を呼ばない。op のモック（§14.3）を使う。本物の `op` は承認ダイアログが出るので、手動の確認と、明示的に有効にした E2E に限る。
- **テストは、`op` を名前で実行する前に、解決先が op のモックであることを確かめる**（D20）。開発機の Mac には本物の `op` があり、PATH の順番を誤ると、Mac でだけ本物に届く。確かめ方は、テスト対象が使う PATH の値を `opmock` の `RequireFirstInPath`（または `Resolve`）に渡す（何も実行しない）。テスト対象に渡す環境変数は、`os.Environ()` をそのまま使わず、必要なものだけにする（[docs/dev/test-doubles/](../test-doubles/README.md) の §1.1）。
- **op のモックを置かないテスト**（`op` が見つからない場合の確認など）は、実行の前に、テスト対象が使う PATH で `op` の解決先が**何もない**こと（`opmock.Resolve` の `ok` が false）を確かめる。relay、hub、運用コマンドは PATH の末尾にフォルダを補う（§5.1。M3）。補うフォルダは `internal/cli` の unexported な変数 `completeDirs` で、`internal/cli` の `TestMain` が、どの役でも最初に空にする（D92）。そのため、テストが渡す PATH だけを見ればよい。補完を確かめるテストは、`completeDirs` に `t.TempDir()` の下のフォルダを入れた子の役で行い、補った後の PATH を `RequireFirstInPath` に渡す。空にしないと、Mac では補った `/opt/homebrew/bin` の本物の `op` に届く。
- テストで使うダミーの token は、`github_pat_dummy` で始まる短い文字列にする（§11-1、[docs/dev/test-doubles/](../test-doubles/README.md) の §3）。
- `internal/testutil` を import するのは `_test.go` だけ（`.golangci.yml` の depguard で検査する）。
- `_darwin.go` のテスト（macOS の libproc を読む持ち主の確認など）は、`scripts/test-darwin.sh` でしか走らない（CI と `dev` コンテナでは、darwin 向けの vet と lint だけ。D61）。
- 別の uid の相手を使うテスト（`internal/upstream` の持ち主の確認）は、root のときだけ走り、そうでなければ skip する（`dev` コンテナの `scripts/dev.sh check` では走り、root でない CI では走らない）。
- 持ち主の確認の自己試験（`upstream.CheckOwnerSupport`）は、そのプロセスがほかのプロセスを起動していない間に呼ぶ（fork した直後の子は、自己試験の listener の写しを持つ）。自己試験を通すテストは並列にしない。並列のテストで `hub.Run` を動かすときは、自己試験だけを差し替える（ready のときと接続ごとの確認は本物のまま）。
- **race のもとでの子:** テストが起動するテスト用の代役（偽 upstream、偽の `docker`、package 専用の upstream の役など）の環境には `raceexit.Entry`（`internal/testutil/raceexit`。`GORACE=atexit_sleep_ms=0`）を足す。製品のコードを子として動かす役（hub の役、M2 の relay）と、子の環境を厳密に比べるテストには足さない。子を起動して出力を集める harness は、その出力を `raceexit.RequireNoReport` に渡し、子の中の race でテストを落とす（D42）。

## 14.2 ローカル開発環境の準備

開発はユーザーの Mac で行う（D12）。Go と golangci-lint はホストに入れず、Docker の `dev` コンテナ（`compose.yaml`、`tools/dev/Dockerfile`）で動かす（D15）。以前の cloud 環境の作り方（環境の設定、setup script、`scripts/cloud-session-setup.sh`）は廃止した。

**ホストに必要なもの**

| もの | 用途 | ない場合の `scripts/dev-doctor.sh` |
|---|---|---|
| Docker Desktop（`docker`、`docker compose`） | `dev` コンテナ、E2E の github-mcp-server | 失敗 |
| `gh` | PR と CI の操作 | 警告 |
| 1Password アプリと CLI（`op`） | 手動の確認、E2E | 警告（`--e2e` を付けると失敗）。通常の実行では PATH にあるかどうかだけを見て、`op` を実行しない |
| github-mcp-server v2.3.0 の digest 指定の image（D13） | E2E | 警告（`--e2e` を付けると失敗） |

Go、golangci-lint、github-mcp-server のバイナリは、ホストに入れない。`scripts/dev-doctor.sh` は確認するだけで、何も入れず、pull もしない。通常の実行では本物の `op` も実行しないので、いつ実行してもよい。**`--e2e` を付けると、バージョンの確認のために本物の `op`（`op --version`）を実行する。そのため `--e2e` の実行には、ユーザーの確認が要る**（D18）。

**コマンド**

| やること | コマンド |
|---|---|
| 前提条件の確認 | `scripts/dev-doctor.sh`（E2E の前は `scripts/dev-doctor.sh --e2e`。こちらは本物の `op` を実行するので、ユーザーの確認を得てから） |
| コンテナでコマンドを実行する | `scripts/dev.sh <command...>`（例: `scripts/dev.sh go test ./...`、`scripts/dev.sh golangci-lint run`） |
| push の前の確認（CI の Linux の job と同じ内容: build、vet、配るバイナリに入る module と `THIRD_PARTY_LICENSES` の照合、文書のリンクと決まりの確認（[docs/dev/docscheck.md](../docscheck.md)）、test、race detector つきの test、lint。vet と lint は darwin 向けにも回す（`GOOS=darwin` の arm64 と amd64 の vet、arm64 の lint。実行はしない）） | `scripts/dev.sh check` |
| macOS 向けのバイナリを作る | `scripts/build-darwin.sh`（`bin/mcp-repo-relay` に出力。`bin/mcp-repo-relay version` で動作を確認できる） |
| macOS でテストを実行する | `scripts/test-darwin.sh [パッケージ...] [-- -test.v など]`（テスト用バイナリは `bin/darwin-test/` に出力） |
| macOS でテストを race detector つきで実行する（opt-in。プロセスを扱う変更の PR と、マイルストーンの区切りで） | `scripts/test-darwin.sh --race [パッケージ...] [-- -test.v など]`（テスト用バイナリは `bin/darwin-test-race/` に出力） |
| `dev` の image を作り直す | `docker compose build dev`（`tools/dev/Dockerfile` を変えたとき） |
| worktree に local 設定を配る | `scripts/worktree-setup.sh` |
| 手動の確認 #40、#41（前景の hub を Ctrl-C で止める、端末を閉じる）を、準備と判定つきで流す | `scripts/manual/hub-terminal/run.sh 40` か `run.sh 41`（`python3` が要る。手順は `docs/dev/manual-test/` の §4） |
| host のプロトコルの確認の、最小限の回と続きの回を、1歩ずつ進める | `scripts/manual/host-probe/run.sh stage1`、のちに `run.sh stage2`（`python3` が要る。main の checkout から実行する。手順は `docs/dev/host-protocol-probe/` の §1.3） |

**構成と、実測で確かめたこと**（2026-11-27。Docker Desktop 29.9.2、arm64）

- **project 名は `mcp-repo-relay` に固定している。** 別のフォルダ（別の worktree に相当）から実行しても、同じ image（作り直しなし）と同じ cache の volume が使われ、マウントされるのは実行したフォルダになることを確かめた。2つのフォルダから同時に実行しても動く。
  - 使うのは `docker compose run --rm` だけにする（`scripts/dev.sh` はこれを使う）。`docker compose down` は全 worktree のコンテナを消し、`down -v` は共有の cache も消す。
  - `docker compose run` が作る network（`mcp-repo-relay_default`）は、`down` を使わないのでホストに残る。害はない。
  - image は共有なので、`tools/dev/Dockerfile` が違うブランチが混ざると、古い image が使われうる。`scripts/dev-doctor.sh` は、image の中の Go と golangci-lint の版を `go.mod` と `ci.yml` に照らして検査する。ずれていたら `docker compose build dev` で作り直す。
- **Go:** 土台は `golang:1.26.11`（`go.mod` の `toolchain` と同じ）。この image の既定は `GOTOOLCHAIN=local` で、compose で `auto` に上書きしている。image の Go が `go.mod` の要求と同じなので、何もダウンロードされない（`go version` は 1.26.11 で、module cache に toolchain は入らなかった）。`go.mod` の `toolchain` を上げて image を作り直していない間は、`auto` が新しい toolchain の取得を試みる（存在しない版を指定すると、ダウンロードを試みて失敗することを確かめた）。
- **golangci-lint:** 公式 image `golangci/golangci-lint:v2.15.0` の `/usr/bin/golangci-lint` をコピーしている。linux/arm64 版と linux/amd64 版がある。Go 1.27.0 でビルドされていて、「対象の Go（1.26）以上でビルドされたもの」という条件を満たす。
- **`GOFLAGS=-buildvcs=false`:** git worktree では `.git` がファイルで、指す先がコンテナから見えない。Go 1.26.11 はこれを repository とみなさず、`GOFLAGS` を外してもビルドは成功し、VCS の情報は埋め込まれなかった（`-buildvcs=true` でも同じ）。worktree でのビルドに必須ではないが、main の checkout（`.git` がフォルダ）では VCS の情報が埋め込まれうるので（未実測）、どの checkout でも同じ結果になるように付けたままにする。release の version は ldflags で入れる（M5）。
- **cache:** module、build、golangci-lint の cache を、名前付き volume（`go-mod-cache`、`go-build-cache`、`golangci-lint-cache`）に持つ。
- **Docker の socket は渡さない**（コンテナからホストの Docker を操作させない）。`CGO_ENABLED=0`。
- **race detector:** `go test -race ./...` は、Linux（`dev` コンテナの `scripts/dev.sh check` と CI）で毎回走らせる。Linux の `-race` は cgo を要する（`CGO_ENABLED=0` のままでは `go: -race requires cgo` で止まる）ので、`check` と CI の race の step だけが `CGO_ENABLED=1` にする。image の gcc を使う。build、vet、cgo なしの test、`scripts/build-darwin.sh`、`scripts/test-darwin.sh` は `CGO_ENABLED=0` のまま（2026-11-30。race の追加の前後で、`bin/mcp-repo-relay` と macOS のテスト用バイナリの hash が同じだった）。**macOS では、`scripts/test-darwin.sh --race` で、race つきのテスト用バイナリを `dev` コンテナでクロスビルドし、Mac で実行する**（出力は `bin/darwin-test-race/`。race なしの `bin/darwin-test/` とは分ける）。darwin の race は cgo を要さないので `CGO_ENABLED=0` のままで、できたバイナリが依存するのはシステムのライブラリだけ（Go のない Mac で動く）。**opt-in で、ふだんは付けない。プロセスを扱う変更（socket、lock、子プロセスの起動と停止、signal）の PR と、マイルストーンの区切りで使う**（2026-11-30 のユーザーの決定）。CI の macOS の job は race を付けないので（D122）、macOS の race は手元だけで走る。`--race` は `--` より前のどこに書いてもよく、パッケージの指定と `--` の後の引数と組み合わせられる（例: `scripts/test-darwin.sh --race ./internal/hub -- -test.count=3`）。**`--` より前の、ほかの `-` で始まる引数（ハイフン1つの `-race`、`-v`、`-count=3` など）は、何もビルドせずにエラー（終了コード 1）にする。** 以前は `go list` にだけ渡って黙って捨てられ、`-race` と書くと race なしのまま通っていた。テスト用バイナリへのフラグは `--` の後ろに `-test.` を付けて書く（`--` の後ろは、いままでどおり何でも渡す）。付けたときは、最後の要約の行に `race` が付き（`... passed (darwin/arm64, race)`）、落ちた package を終了コードつきで並べる。テストの最中の race はそのテストを落とし（終了コード 1）、テストの後の終了の前の眠り（D42）の間に始まる race は、`PASS` の後に報告が出て終了コード 66 になる。`--race` を付けないときの、パッケージの指定と引数なしの動きは変わらない（`--race` を足す前後で、テスト用バイナリの sha256 と出力の形が同じだった）。**時間の目安**（2026-12-01。arm64、全 package、ビルドを含む）: race なしは約 42 秒、`--race` は約 61 秒。コンテナの中のビルドだけなら、build の cache が温まっていれば race つきで約 3 秒、build の cache が空なら約 12 秒（module の cache は温まった状態。race なしは約 2 秒と約 7 秒）。テストが起動する子の扱いは §14.1（D42）。
- **macOS 向けの成果物:** コンテナでクロスビルドした `bin/mcp-repo-relay` が Mac で `version` を実行でき、`go test -c` で作ったテスト用バイナリ（`internal/cli`）が Mac で通ることを確かめた。

**git worktree**

- 並行する作業は git worktree で分ける。worktree には gitignore 対象のファイルが入らないので、`.worktreeinclude` に列挙した local 設定（いまは `.claude/settings.local.json`）を、`scripts/worktree-setup.sh` で main worktree からコピーする（D17）。既定では既存のファイルを上書きしない（`--force` で上書き、`--dry-run` で確認だけ）。コピー元にファイルがない場合と、コピー先が symlink（またはその先が worktree の外）の場合は、コピーせずに終了コード 1 で終わる。
- `.worktreeinclude` には、raw secret を含むファイルを載せない。1Password の secret reference（`op://...`）だけを書いた設定は載せてよい。
- `bin/` は worktree ごと、Docker の image と cache は全 worktree で共有になる。

## 14.3 op のモック（`internal/testutil/opmock`）

本物の `op` の代わりに PATH の先頭に置く小さな実行ファイル。hub は本番と同じ `op` provider のコードを通る。`dev` コンテナ（Linux）と Mac の両方で、Go なしで動く形にする（§14.1 の制約）。テストハーネスが PATH を設定する。

実体は bash のスクリプト `internal/testutil/opmock/testdata/bin/op`（macOS 標準の bash 3.2 で動く）で、Go の helper（`internal/testutil/opmock`）が fixture、呼び出しの記録、環境変数を用意する。使い方、想定した出力形式、設計判断は [docs/dev/test-doubles/](../test-doubles/README.md) の §1。

- 対応するサブコマンド（hub が実際に使うものだけ）: `op read [-n|--no-newline] <ref>` と `op --version`（版の番号だけを出す）。`op inject` と `op run --env-file` は未対応。hub は `op read` を使うと決まった（D23。§5.3）ので、モックに足すものはない（`op inject` に切り替える場合は、そのときに足す。切り替えるかは未決。D23）。
- モックの使い方の誤り（未対応のサブコマンド、`OP_MOCK_*` の値の誤りなど）は、終了コード 64 と、`op mock:` で始まる stderr のメッセージで知らせる。`op` の失敗の再現（終了コード 1）と取り違えないようにするため。
- 値の解決: `op://VAULT/ITEM/FIELD` を、fixture ファイル（`OP_MOCK_FIXTURES=path/to/fixtures.env`。`op://...=value` 形式）か、環境変数（例: `OP_MOCK_VALUE__VAULT__ITEM__FIELD`）から引く。fixture に入れるのは、テスト用の偽の値だけ。E2E 用 PAT などの本物の secret は入れない（D19）。
- 失敗の再現（環境変数で切り替え。`op read` にだけ効く）:
  - `OP_MOCK_DELAY=<秒>`: 承認待ちの遅延
  - `OP_MOCK_GATE=<path>`: 承認待ちの関門。遅延の後、テストがこのファイルを作るまで答えない。上限は `OP_MOCK_GATE_LIMIT=<秒>`（既定は 120）で、過ぎたら終了コード 64 で終わる。待ちの間に何かが起きることを確かめるテストは、遅延の秒数に頼らず、関門を使う
  - `OP_MOCK_GATE_LOG=<path>`: 閉じた関門で待ち始めた呼び出しごとに1行を追記する。テストは、これで `op read` が関門で止まっていることを知る
  - `OP_MOCK_FAIL=denied|timeout|not_found|locked`: 本物の `op` に近いメッセージと終了コードで失敗する（遅延と関門の後）
- 呼び出しの記録:
  - `OP_MOCK_CALL_LOG=<path>`: 呼び出しごとに1行（`op` と引数をタブで区切ったもの。値は書かない）を追記する。遅延と関門の前に書く。行数が呼び出し回数になる。「2セッション目では `op` が呼ばれない」ことの検証に使う
- 本物の `op` の出力形式や終了コードは、想定した形式をテストに明記しておき、M4 で本物と照合する（本物の `op` を呼ぶので、ユーザーの確認を得てから行う。照合は要点に絞り、ユーザーが起動するスクリプトで行う。D100）。→ 照合した（2026-12-22。`op` 2.42.0）: 終了コード、stdout、失敗の種類は想定のとおり。エラーの文言は、想定の文と、ちょうどは同じでない（[docs/dev/results/m4.md](../results/m4.md) の §5。モックの文は、まだ直していない）。
- モックでは「TTY のない常駐プロセスから呼んだときに承認ダイアログが本当に出るか」は確認できない。これは M4 に残す。→ 出ることを確かめた（2026-12-23。§11-4）。

## 14.4 E2E の対象リポジトリとテスト用 PAT

- E2E の対象はテスト専用リポジトリ **`kiyohara/mcp-repo-relay-e2e`**（private。2026-11-27 作成）。本体とはコードを共有しない独立したリポジトリで、fork ではない（D11）。
- PAT は fine-grained で、Repository access をこのリポジトリだけに絞る。権限は本番で推奨する組み合わせと同じにする。ローカルの E2E は PAT をそのまま GitHub に送るので、E2E が通ることが、推奨権限で足りることの確認になる（cloud では proxy が token を差し替えるため、これが成り立たなかった。§11-8）。
  - Metadata: Read（必須）、Issues: Read and write、Pull requests: Read and write、Actions: Read、Commit statuses: Read、Contents: Read
  - **Checks は付与できない。** fine-grained PAT の権限一覧に Checks がない（API ドキュメントには記載があるが、実際には GitHub App でしか選べない）。workflow の run、job、log は Actions: Read で読めるが、check run 系の API（PR の check 一覧や annotations）は 403 になる可能性がある。どの tool やメソッドが動くかを M4 で確認し、本番の推奨権限と README に反映する。slapex や、同じ wrapper を使う別のリポジトリの README にある「Checks: read」の記述も同じ理由で不正確。→ 確かめた（2026-12-23。下の箇条）。
  - **この権限で通らない操作（2026-12-23 の E2E。[docs/dev/results/m4.md](../results/m4.md) の §6.3）。** allowlist の 16 tool は、どれも通る。通らなかったのは、次の2つだけ:
    - `pull_request_read` の `get_check_runs`: 403（Checks を付与できないため）。CI の結果は、`get_status`（Commit statuses: Read）と、`actions_list`、`actions_get`、`get_job_logs`（Actions: Read）で読める。
    - `update_pull_request` で PR を **draft にする** 変更: GraphQL の権限の断り（Pull requests: Read and write があっても）。逆の向き（draft でなくする）は、確かめていない。
  - **確かめていない経路:** 親つきの issue の作成、コメントの reaction、reviewers つきの PR の作成（調査メモの実測だけ）、artifact の取り出し（302）、失敗した job の log（設計メモ [docs/dev/design/m4-github-e2e/](../design/m4-github-e2e/README.md) の J7。D120）。
  - Contents: Read は、`create_pull_request` のため（D103。始めは No access だった）。Contents なしでは、E2E リポジトリ（private）で PR を作れなかった。GitHub の文書の権限の表にはない。
  - Contents: write、Actions: write、Administration、Secrets、Workflows などは付与しない。
  - 有効期限は 30〜90 日程度にし、期限が来たら再発行する。
- **PAT は 1Password だけに置き、`op://` の secret reference で参照する。E2E は本物の `op` で読む（D19）。** raw の値を、環境変数、ファイル、コマンドライン引数に置かない。op のモックの fixture にも渡さない。参照は、リポジトリの外の、利用者が決めたファイルに置く（D115、§11-9）。実リポジトリの PAT は使わない。
- E2E は、build tag `e2e` と環境変数 `MCP_RELAY_E2E=1` で明示的に有効にしたときだけ動く。CI と通常の `go test` では、コンパイルもされない（tag を付けても、環境変数がなければ skip する。D114）。本物の `op` を呼ぶと承認ダイアログが出るので、ユーザーが、自分の端末で、専用のスクリプト（`scripts/manual/e2e/run.sh` か、それを呼ぶもの）で実行する（D117）。
- PAT の値を log、テスト出力、コミットに出さない。テストの失敗メッセージでもマスクする。

テスト専用リポジトリに事前に用意してあるもの（PAT に Contents: write がないため、E2E の中では作れない）:

- `main`: README と `.github/workflows/e2e-ci.yml`（push / pull_request / workflow_dispatch で echo するだけ。Actions / Checks の read 系 tool が読む run を作る）
- `e2e-fixture` branch: `main` との差分として `fixture.txt` を1行だけ持つ。PR 作成テストに使う
- `e2e` ラベル

E2E の運用ルール:

- E2E が作る issue / PR には必ず `e2e` ラベルを付け、テストの最後に close する（issue は admin 権限がないと削除できないため、削除はしない）。close は E2E の tool（`issue_write`、`update_pull_request`）で行う。
- PR は `e2e-fixture` → `main` で作り、**merge せずに close する**。fixture branch を使い回すため。
- `main` と `e2e-fixture` の内容を E2E から変更しない。
