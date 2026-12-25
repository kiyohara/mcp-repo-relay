# CLAUDE.md

このリポジトリで作業するエージェント向けのルール。

開発は、ユーザーの Mac 上のローカルの Claude Code セッションで行う（仕様 §10 の D12）。Go と golangci-lint はホストになく、Docker の `dev` コンテナで動かす（「ビルドとテスト」節）。

## 仕様と目的

- 開発の現在の状態、未決事項、次の手順は `progress.md` にある（オーケストレーター用の引き継ぎノート）。ワーカーとして作業する場合も、依頼文で指示された節は必ず読むこと。**`progress.md` を変更するのはオーケストレーターだけ。** ワーカーは、直すべき点を見つけたら報告に書く。
- 仕様書は `docs/dev/spec/`（章ごとに 1 ファイル。目次は `docs/dev/spec/README.md`）。このファイルと文書の「仕様 §N」、コードの「spec §N」は、名前の頭の番号が N のファイルを指す。D の番号は `docs/dev/spec/10-decisions/` にある。開発の文書の全体の案内は `docs/dev/README.md`。作業前に、担当範囲に関係する章（特に §3, §4, §10, §11, §12 の該当マイルストーン, §14, §15）を読むこと。利用者に見える動作を変えたら、`README.md`、`README.ja.md`（同じ内容の日本語）、`docs/` の直下の該当のページ、`CHANGELOG.md` も直す。
- 文書は、人間向け（`README.md`、`README.ja.md`、`docs/` の直下）と、AI と開発者向け（`docs/dev/`）に分かれている（仕様 §10 の D134）。人間向けの文書は、短く保ち（1 ファイル 20KB まで）、D の番号と § の参照を書かない。`docs/dev/` へのリンクは、入口の `docs/README.md` の 1 行だけにする。`docs/dev/` の下は、1 ファイル 60KB まで。`tools/docscheck` が確かめる（`docs/dev/docscheck.md`）。
- このリポジトリは public。ユーザーや、その所属の、ほかのリポジトリの名前を、新しく書かない（文書、コード、コミットメッセージ、PR、issue）。private のリポジトリの名前は、どこにも書かない。いまある slapex の記載（実際に操作した記録と、M5 の完了条件）は、そのまま。
- 設計判断を変える必要が出たら、仕様 §10 に変更内容と理由を追記する。大きな方針変更（例: D6 の「secret は hub が保持してヘッダで注入する」を崩す）は、実装を進める前に報告してユーザーの判断を仰ぐこと。

## 役割

- **オーケストレーター**（取りまとめ役のセッション）: 計画、作業の切り出しと割り振り、成果の確認、判断事項の整理、`progress.md` の更新。
- **ワーカー**（git worktree で分けたサブエージェント、または別のローカルセッション）: 実装、調査、文書の書き換え、テストの実行、レビュー。依頼文の担当範囲と「触ってはいけないもの」を守る。1つの作業 = 1ブランチ = 1つの draft PR。

## 自分の判断で進めてよいこと

- 作業ブランチの作成、そのブランチへのコミットと push、draft PR の作成と更新。
- 自分が作った git worktree の作成と削除。
- 合意済みの Docker image の pull: `golang:1.26.11`、`golangci/golangci-lint:v2.15.0`、github-mcp-server v2.3.0 の digest 指定の image（仕様 §5.2）。
- 合意済みの方針（仕様 §10）の範囲内での細かな設計判断。決めた内容と理由を、仕様 §10 か該当の文書に書く。
- `progress.md` だけを変えるコミットを、main に直接 push すること（オーケストレーターだけ）。

## 必ずユーザーに確認すること

- **main への merge。** CI の workflow の変更を含む PR は、PR の本文と報告でその旨を明示する。
- **force-push。**
- **設計の方針を変える判断。** 仕様 §10 の既存の判断を覆すもの、マイルストーンの順番や範囲の変更、選択肢があってユーザーの好みが関わるもの。
- **本物の `op` を呼ぶ操作**と、**E2E リポジトリへの write**。本物の `op` には例外がない。バージョンを表示するだけの `op --version` も、それを実行する `scripts/dev-doctor.sh --e2e` も、確認が要る（仕様 §10 の D18）。
- 外部に影響する操作と、取り消せない操作: release や tag、リポジトリの公開、Homebrew tap への push、GitHub の設定変更、PAT や secret に関わる操作、課金が増えるもの。
- **release:** 手順は `docs/dev/design/m5-release.md` の §2。tag は、版と commit を示してユーザーの確認を得てから、エージェントが署名つきで作って push する。1 つずつ行い、前の release の workflow が終わってから次に進む。tag を付け直さない。公開した版は直さず、次の番号にする。Actions の secret の登録は、ユーザー本人だけが行う（値を見ない、聞かない）。
- このリポジトリと E2E リポジトリ以外への変更（slapex などは参照のみ）。
- ホストの Mac へのツールのインストールや設定変更。
- ユーザーに別のローカルセッションを起動してもらうとき（依頼文と起動の手順を添える）。
- **MCP host（`claude`、`codex`、`cursor`、`agent`、`cursor-agent`）を起動しない。** host を使う確認は、ユーザー本人が、手順書に沿って行う（`docs/dev/host-protocol-probe/`、`scripts/manual/host-probe/`）。起動すると、ユーザーの側の MCP server、hook、plugin も動き、承認や trust の記録が残るため。

確認が要ることに当たったら、そこで止まって相談する。選択肢と、推奨とその理由を添え、複数あればまとめて聞く。それ以外は、区切り（PR ができたとき、マイルストーンの区切り）でまとめて短く報告する。

## リポジトリ

- `kiyohara/mcp-repo-relay`（このリポジトリ）: 実装はすべてここ。
- `kiyohara/mcp-repo-relay-e2e`: E2E の操作対象専用。**コードを push しない。`main` と `e2e-fixture` branch を変更しない。**
  - M4 より前は read のみ。M4 で issue / PR を作る場合は、ユーザーの確認を得たうえで、必ず `e2e` ラベルを付け、テストの最後に close する。PR は `e2e-fixture` → `main` で作り、merge しない。

## git worktree

- **並行する作業は git worktree で分ける。** 同じフォルダで複数のセッションが作業すると、互いの変更を上書きしうる。
- worktree には gitignore 対象のファイルが入らない。worktree で作業を始めるときは、`scripts/worktree-setup.sh` で local 設定（`.worktreeinclude` に列挙したもの。いまは `.claude/settings.local.json`）を main worktree からコピーする。終了コードが 0 でなければ、local 設定が入っていない（コピー元にない、など）ので、そのまま作業を始めずに報告する。
- Docker の image と cache は、全 worktree で共有している（compose の project 名を固定しているため）。コンテナは `scripts/dev.sh`（`docker compose run --rm`）だけで動かす。**`docker compose down` は使わない**（ほかの worktree のコンテナも消える。`down -v` は共有の cache も消す）。

## ブランチと PR

- `main` から作業ブランチを切る（名前の例: `m0-scaffold`、`m1-hub-proxy`）。1セッションにつき PR は1つ、draft で作る。PR タイトルの先頭にマイルストーンを付ける（例: `[M0] Scaffold Go module and CI`）。
- 作業途中でも、区切りごとに commit して push する（途中で止まっても成果が残るように）。
- merge は、ユーザーの確認を得てから merge commit で行い、merge 後にブランチを削除する。
- PR と CI の確認や操作には `gh` を使う。
- コミットメッセージ、コードのコメント、エラーメッセージ、スクリプトの出力は英語。ユーザーへの報告は日本語。
- **コミットは SSH 署名（Secure Enclave の鍵。`git-secure-enclave-sign`）。** 署名に承認は出ないので、ユーザーが不在のときもコミットできる。署名が失敗したときは、やり直さず、署名を外さない（`--no-gpg-sign` などを使わない）。変更を staged のままにして、その時点の状態を報告して待つ。

## セッション開始時

- `scripts/dev-doctor.sh` で前提条件を確かめる（Docker、`dev` の image の中の Go と golangci-lint の版、`op` と `gh` の有無、github-mcp-server の image）。何も入れず、pull もせず、本物の `op` も実行しないので、いつ実行してもよい。
- **`scripts/dev-doctor.sh --e2e` は、本物の `op`（`op --version`）を実行する。ユーザーの確認を得てから実行する。**
- git worktree で作業する場合は `scripts/worktree-setup.sh` を実行する。

## secret の扱い

- E2E 用 PAT は 1Password だけに置き、`op://` の secret reference で参照する。E2E は本物の `op` で読む（仕様 §14.4、§10 の D19）。**raw の値を、環境変数、ファイル、コマンドライン引数に置かない。op のモックの fixture にも渡さない。値を表示、ログ出力、テスト出力、コミットしない。** cloud で使っていた環境変数 `MCP_RELAY_E2E_GITHUB_TOKEN` は、もう使わない。
- 自動テスト（`go test`）は本物の `op` を呼ばない。op のモック（仕様 §14.3）を使う。本物の `op` は、手動の確認と、明示的に有効にした E2E に限り、ユーザーの確認を得てから呼ぶ。
- 実装でも secret を log、コマンドライン引数、ファイル、エラーメッセージに出さない（仕様 §7）。hub が自分で書くもの（ログ、エラー、hub が自分で作る応答）には、次のものも出さない。
  - token を書きうる config の値（`[inject.headers]` と `[inject.env]` の値、`args`。展開した後も）と、`env:` の参照の名前。
  - upstream が決められるバイト列（応答の中身、upstream が送ったヘッダ、それを引用する Go のエラーの文言）。外の package のエラーは、固定の分類と型の名前だけをログに出す（仕様 §10 の D34）。secret を伏せる仕組み（`Redactor`）は、upstream の子プロセスの出力に使うもので、この決まりを守る手段にはしない。
  - hub のプロセスでは `slog.SetDefault` を使わない。標準の `log` の出力が slog に流れ、`net/http` がそこに書く upstream のバイト列がログに出るため。
  - relay も、同じ決まりに従う（仕様 §10 の D71、D73）。relay が自分で書くもの（stderr、エラー、relay が作る JSON-RPC の error）に、hub か upstream が決められるバイト列、外の package のエラーの文言、config の値を出さない。relay のプロセスでも `slog.SetDefault` を使わず、標準の `log` は、入口で、固定の1行だけを出す writer に向ける。
    - 例外は1つ（仕様 §6.2、§10 の D39）。hub の起動が失敗したとき、relay は、hub が自分で書いた WARN と ERROR の行を、`hub.log` から stderr に写す。`op` の失敗の行には、`op` の stderr の最後の行と、形の正しい `op://` の参照（secret の値ではない）が出うる。これを広げない。
- `.worktreeinclude` には、raw secret を含むファイルを載せない。

## 実装上の原則（仕様 §15）

- relay の stdout は MCP の JSON-RPC 専用。診断メッセージは stderr へ出す。
- 中継は、JSON-RPC の本文を書き換えずに素通しする（v1。relay が読む欄は 仕様 §10 の D69。`server/discover` の扱いは D14）。これは本文についての原則で、hub は受けるパスとクライアントのヘッダを制限する（D21）。
- fail-loud。失敗時に暗黙の代替手段へ切り替えない。

## テストの書き方の制約（仕様 §14.1）

macOS 固有の挙動は、コンテナでクロスビルドしたテスト用バイナリを、Go のない Mac で実行して確かめる。そのため、次を守る。

- テストの実行中に `go` コマンドを呼ばない（`go build`、`go run` など）。
- テスト対象のバイナリ、偽 upstream、op のモックは、Go がなくても Mac 上で動く形にする。
- テスト用バイナリは、そのパッケージのフォルダを cwd にして実行される（`scripts/test-darwin.sh` がそうする）。`testdata/` は相対パスで読む。
- socket と lock は `t.TempDir()` の下に置く。リポジトリのフォルダ（コンテナでは bind mount）には置かない。socket は、`t.TempDir()` の下に作った 0700 のフォルダに置く（`t.TempDir()` が返すフォルダは 0755 で、hub の親フォルダの検査に通らない。仕様 §10 の D33）。socket のパスが OS の上限（macOS は 103 バイト）に収まらないときに限り、`os.MkdirTemp` で作った短い名前のフォルダに置き、`t.Cleanup` で消す。
- `kind = "docker"` の upstream は、コンテナでは偽の `docker` コマンド（`internal/testutil/fakedocker`）で引数と手順を検証する。実物の Docker は、ホストの E2E だけで検証する。テストは、`docker` を名前で実行する前に、解決先が偽物であることを確かめる（`op` と同じ。この Mac には本物の `docker` がある）。テスト対象が使う PATH の値を、`fakedocker` の `RequireFirstInPath` か `Resolve` に渡す。絶対パスを受け取る関数には、偽物のパス（`f.Path()`）を渡す。使い方は `docs/dev/test-doubles/` の §6。
- **テストは、`op` を名前で実行する前に、解決先が op のモックであることを確かめる**（仕様 §10 の D20）。この Mac には本物の `op` があり、PATH の順番を誤ると、Mac でだけ本物に届いて承認ダイアログが開く（コンテナと CI には `op` がないので気づけない）。テスト対象が使う PATH の値を `opmock` の `RequireFirstInPath` か `Resolve` に渡して確かめる（何も実行しない）。テスト対象に渡す環境変数は、`os.Environ()` をそのまま使わず、必要なものだけにする。使い方は `docs/dev/test-doubles/` の §1.1。
- **テストは、`git` を名前で実行する前に、解決先が偽の `git`（`internal/testutil/fakegit`）であることを確かめる**（`op`、`docker` と同じ。この Mac には本物の `git` がある）。relay は、repo root を決めるために `git` を実行する。テスト対象が使う PATH の値を、`fakegit` の `RequireFirstInPath` か `Resolve` に渡す。使い方は `docs/dev/test-doubles/` の §7。
- テストで使うダミーの token は、`github_pat_dummy` で始まる短い文字列にする。`ghp_` で始まる値と16進40桁の値は、本物の upstream に送ると GitHub への通信を引き起こす（`docs/dev/test-doubles/` の §3）。本物の image に何かを送って確かめるときは、コンテナの外向きの通信を止める（同 §2.3）。
- **立ち会いの回の例外（M4。`docs/dev/design/m4-github-e2e/` の J1、J2）。** 本物の github-mcp-server の image を、外向きの通信を止めずに、token を送って動かしてよいのは、ユーザー本人が、自分の端末で、E2E のスクリプト（`scripts/manual/e2e/` の下）か、手順書の、そうすると明記した項目を実行するときだけ。送る token は、E2E 用の PAT だけで、ダミーの token は送らない。エージェント（オーケストレーターとワーカー）は、これらを実行しない。
- **エージェントが、本物の Docker で実行してよい確かめ（M4。2026-12-22 のユーザーの決定）。** オーケストレーターは、`scripts/manual/` の下の、エージェント用と明記したスクリプトを、ユーザーの Mac の Docker で実行してよい（ワーカーは、依頼文が名指ししたときだけ）。どれも、本物の `op`、PAT、E2E リポジトリを使わない。
  - Docker の前提の確かめ（S2）: `golang:1.26.11` のコンテナ。github-mcp-server の image は、外向きの通信を止めた中でだけ、ダミーの token で。
  - hub の強制終了の後に残るコンテナの確かめ（#57、#58）: hub に、github-mcp-server の image を、token なし（`[secrets]` も `Authorization` もない定義）で起動させる。外向きの通信は止まらないが、token も、tool の呼び出しも、送らない。
  - 消すのは、そのスクリプトが作り、完全な ID を控えたコンテナだけ。確かめられないものは、残して、ユーザーに知らせる。
- `internal/testutil`（テスト用の代役）を import するのは `_test.go` だけ。

## できないことに当たったとき

- 必要なもの（リポジトリ、secret、API、ツール、ネットワーク）に届かない場合は、何が足りないかを具体的に報告して止まる。勝手に代用、モック化、推測で進めない。ただし、op のモック、偽 upstream、偽の `docker` コマンドは、設計上のテスト用の代役なので使ってよい（仕様 §14.1、§14.3）。
- ツールの呼び出しが拒否された場合も、別の手段で回避せずに報告する。
- MCP host ごとの挙動のように、手動でしか確かめられないことは、手順書（`docs/dev/manual-test/`）にまとめて報告する。

## 完了時の報告

- 変更の要約、PR のリンク、テスト結果、仕様と README に反映した内容、ユーザーに判断してほしいこと、次の作業の前に気になる点。

## ビルドとテスト

Go と golangci-lint は `dev` コンテナの中にだけある。ホストで `go` を直接呼ばない。構成と、実測で確かめたことは 仕様 §14.2。

- コンテナでコマンドを実行する: `scripts/dev.sh <command...>`（image は最初の実行で作られる）
  - ビルド: `scripts/dev.sh go build ./...`
  - テスト: `scripts/dev.sh go test ./...`
  - race detector: `scripts/dev.sh env CGO_ENABLED=1 go test -race ./...`（Linux の `-race` は cgo を要するので、このコマンドの中でだけ有効にする。全体の `CGO_ENABLED=0` は変えない。子プロセスを起動するテストの時間の余裕は 仕様 §10 の D42）
  - vet: `scripts/dev.sh go vet ./...`
  - lint: `scripts/dev.sh golangci-lint run`（設定は `.golangci.yml`。v2 系）
- **push の前に `scripts/dev.sh check` を通す**（build、vet、ライセンスの照合（配るバイナリに入る module が `THIRD_PARTY_LICENSES` に全部あること）、文書の確認（リンクと決まり。`docs/dev/docscheck.md`）、test、race detector つきの test、lint。vet と lint は darwin 向けにも回す（`GOOS=darwin` の arm64 と amd64 の vet、arm64 の lint。実行はしない）。CI の Linux の job と同じ内容）。
- macOS 向けのバイナリ: `scripts/build-darwin.sh` で `bin/mcp-repo-relay` を作り、`bin/mcp-repo-relay version` などで動作を確かめる（`bin/` は `.gitignore` 済み）。
- macOS でのテスト: `scripts/test-darwin.sh [--race] [パッケージ...] [-- -test.v など]`。socket、lock、プロセスの起動、`$TMPDIR`、パスに関わる変更をしたときは、必ず実行する。プロセスを扱う変更（socket、lock、子プロセスの起動と停止、signal）の PR と、マイルストーンの区切りでは、`--race`（ハイフン2つ）を付けた実行も行う（race detector つきのテスト用バイナリ。opt-in。時間は 仕様 §14.2）。`--` より前に書けるのは `--race` とパッケージだけで、ほかの `-` で始まる引数はエラーになる。テスト用バイナリへのフラグは、`--` の後ろに `-test.` を付けて書く。
- Go の版は `go.mod` の `toolchain`、golangci-lint の版は `ci.yml` で決まり、`tools/dev/Dockerfile` はそれに合わせてある。版を上げるときは、Go なら `go.mod` と `tools/dev/Dockerfile`、golangci-lint なら `ci.yml` と `tools/dev/Dockerfile` を揃え、`docker compose build dev` で image を作り直し、`scripts/dev-doctor.sh` で確かめる。版を上げると、合意済みでない Docker image の pull（と、golangci-lint なら CI の workflow の変更）を伴うので、先にユーザーの確認を得る。
- CI は、Linux（build、vet、ライセンスの照合、文書の確認、test、race detector つきの test、lint）と、macOS（`macos-latest`。arm64。`go test ./...` だけ。仕様 §10 の D122）で走る。darwin のコードの vet と lint は、Linux の CI と `check` で通す。macOS の job は、必須の check ではなく、手元の `scripts/test-darwin.sh` の代わりにはしない。race detector は、Linux（`dev` コンテナの `check` と CI）では毎回、macOS では `scripts/test-darwin.sh --race` のときだけ走る。`progress.md` だけの main への push では、CI は走らない。
- レイアウト: `cmd/mcp-repo-relay`（エントリポイント）、`internal/cli`（サブコマンドの振り分け）、`internal/version`、`internal/{config,procenv,state,secret,upstream,hub,relay,ops}`（M1 以降で実装）、`internal/testutil/{opmock,fakeupstream,fakedocker,fakegit,raceexit}`（テスト用の代役と、race のもとでの子の扱いの helper。使い方は `docs/dev/test-doubles/`）、`tools/dev`（開発用の image）、`tools/mcp-host-probe`（host のプロトコル確認用の記録 server。手順は `docs/dev/host-protocol-probe/`）、`tools/docscheck`（文書のリンクと決まりの確認。`docs/dev/docscheck.md`）、`scripts/`（開発用のスクリプト）、`scripts/manual/`（ユーザーが手で行う確認のスクリプト）。
