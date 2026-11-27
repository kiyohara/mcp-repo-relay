# CLAUDE.md

このリポジトリで作業するエージェント向けのルール。cloud セッションでもローカルでも適用する。

> **2026-11-27 方針転換: 開発は全面的にローカル環境（ユーザーの Mac 上の Claude Code セッション）で行う。** このファイルと README のうち cloud セッションを前提にした記述（GitHub proxy、setup スクリプト、hook の制約など）は、`progress.md` の ★節に従って読み替えること。書き換えは別途行う（branch `local-dev-switch`）。
>
> **`local-dev-switch` が main に入るまでの暫定ルール（下の記述より優先する）:**
>
> - push は、ユーザーの了承を得てから行う（「区切りごとに commit して push する」より優先）。
> - `scripts/cloud-session-setup.sh` は実行しない。
> - ワーカーは起動しない。

## 仕様と目的

- 開発の現在の状態、未決事項、次の手順は `progress.md` にある（オーケストレーター用の引き継ぎノート）。ワーカーとして作業する場合も、依頼文で指示された節は必ず読むこと。
- README.md が仕様書。作業前に、担当範囲に関係する節（特に §3, §4, §10, §11, §12 の該当マイルストーン, §14, §15）を読むこと。
- 設計判断を変える必要が出たら、README §10 に変更内容と理由を追記する。大きな方針変更（例: D6 の「secret は hub が保持してヘッダで注入する」を崩す）は、実装を進める前に報告してユーザーの判断を仰ぐこと。

## リポジトリ

- `kiyohara/mcp-repo-relay`（このリポジトリ）: 実装はすべてここ。
- `kiyohara/mcp-repo-relay-e2e`: E2E の操作対象専用。**コードを push しない。`main` と `e2e-fixture` branch を変更しない。**
  - M4a より前は read のみ。M4a 以降に issue / PR を作る場合は必ず `e2e` ラベルを付け、テストの最後に close する。PR は `e2e-fixture` → `main` で作り、merge しない。
  - cloud セッションでは、このリポジトリもセッションに添付されていないと GitHub proxy が 403 を返す。

## ブランチと PR

- `main` から作業ブランチを切る（名前の例: `m0-scaffold`、`m1-hub-proxy`）。1セッションにつき PR は1つ、draft で作る。PR タイトルの先頭にマイルストーンを付ける（例: `[M0] Scaffold Go module and CI`）。
- **merge、force-push、作成済みの CI workflow の変更は、ユーザーに確認してから行う。**
- `gh pr` / `gh issue` は GraphQL を使うため、cloud の GitHub proxy では 403 になる。組み込みの GitHub tool か `gh api` の REST endpoint を使う。
- 作業途中でも、区切りごとに commit して push する（cloud の sandbox が再開できない場合に未コミットの変更が失われるため）。
- コミットメッセージ、コードのコメント、エラーメッセージは英語。ユーザーへの報告は日本語。

## セッション開始時

- `scripts/cloud-session-setup.sh` があれば最初に実行する（`dockerd` の起動など。冪等）。
- 複数リポジトリを添付した cloud セッションでは `.claude/settings.json` の hook が動かないので、hook に頼らない。

## secret の扱い

- E2E 用 PAT は環境変数 `MCP_RELAY_E2E_GITHUB_TOKEN`。**値を表示、ログ出力、テスト出力、コミットしない。** 存在確認は `[ -n "$MCP_RELAY_E2E_GITHUB_TOKEN" ]` で行う。
- 実装でも secret を log、コマンドライン引数、ファイル、エラーメッセージに出さない（README §7）。

## 実装上の原則（README §15）

- relay の stdout は MCP の JSON-RPC 専用。診断メッセージは stderr へ出す。
- 中継は JSON-RPC の中身を解釈せず素通しする（v1）。
- fail-loud。失敗時に暗黙の代替手段へ切り替えない。

## できないことに当たったとき

- 必要なもの（リポジトリ、secret、API、ツール、ネットワーク）に届かない場合は、何が足りないかを具体的に報告して止まる。勝手に代用、モック化、推測で進めない（ただし README §14.3 の op のモックは、設計上のテスト用の代役なので使ってよい）。
- 本物の 1Password、MCP host ごとの挙動、GUI 経由の PATH など、ローカルの Mac でしか確認できないこと（README の M4b）は cloud で再現しようとしない。手順書（`docs/manual-test.md`）にまとめて報告する。

## 完了時の報告

- 変更の要約、PR のリンク、テスト結果、README に反映した内容、ユーザーに判断してほしいこと、次の作業の前に気になる点。

## ビルドとテスト

- Go は `go.mod` の `go` / `toolchain` 行に従う（Go 1.26 系）。`GOTOOLCHAIN=auto`（既定値）のままにしておけば、手元の Go が古くても必要な toolchain が自動で取得される。`CGO_ENABLED=0`。
- ビルド: `go build ./...`（バイナリを作る場合は `go build -o bin/mcp-repo-relay ./cmd/mcp-repo-relay`。`bin/` は `.gitignore` 済み）
- 動作確認: `go run ./cmd/mcp-repo-relay version`
- テスト: `go test ./...`
- vet: `go vet ./...`
- lint: `golangci-lint run`（設定は `.golangci.yml`。v2 系）
  - golangci-lint は、対象の Go バージョン以上の Go でビルドされたものが必要。CI は `.github/workflows/ci.yml` で固定したバージョンを使う。cloud 環境に入っているものが古くて `the Go language version ... is lower than the targeted Go version` で失敗する場合は、CI と同じバージョンを入れる: `GOBIN=/usr/local/bin go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0`
- push の前に `go build ./... && go vet ./... && go test ./... && golangci-lint run` を通す。CI（`.github/workflows/ci.yml`）も同じ内容を実行する。
- レイアウト: `cmd/mcp-repo-relay`（エントリポイント）、`internal/cli`（サブコマンドの振り分け）、`internal/version`、`internal/{config,state,secret,upstream,hub,relay}`（M1 以降で実装）。
