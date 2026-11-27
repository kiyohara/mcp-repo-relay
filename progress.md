# progress.md — オーケストレーション用の引き継ぎノート

このファイルは、mcp-repo-relay の開発を取りまとめるセッション（オーケストレーター）が、現在の状態・経緯・未決事項・次の手順を把握するためのもの。**仕様は README.md、作業ルールは CLAUDE.md、このファイルは「いまどこにいて次に何をするか」**を受け持つ。

- 作成: 2026-11-27（Cowork のセッションで作成。そのセッションでの議論と調査の内容をすべて引き継ぐために書いた）
- **2026-11-27 に開発を全面的にローカル環境へ移す方針転換を決めた（★節）。**
- 2026-11-27: Cowork セッションからの引き継ぎは完了した。以後はローカルのオーケストレーターが主導する。役割と線引きは §7.1。
- 2026-11-27: ローカルのオーケストレーター（Claude Code）が引き継いだ。引き継ぎ時の確認結果と、その後のユーザーの決定を、★節、§3、§4、§5、§6.0、§7 に反映した。
- 更新ルール: 状態が変わるたび（PR の merge、判断の確定、セッションの起動・完了）に、オーケストレーターが §3〜§6 を更新してコミットする。確定した設計判断は README §10 にも書く。

---

## ★ 方針転換（2026-11-27）: 開発を全面的にローカル環境へ移す

**この節は、このファイルの他の節と README / CLAUDE.md の cloud 前提の記述より優先する。** 他の節は経緯の記録として残してあるが、cloud を前提にした手順やルールは、ここに書いた方針で読み替えること。

### 決定

- Claude Code の cloud 環境での開発はやめ、**オーケストレーターもワーカーも、ユーザーの Mac 上のローカル Claude Code セッションで行う。**
- 理由: cloud では制約が多すぎた。M0 の調査で次が判明した（§4、§8）。
  - GitHub proxy が `Authorization` を差し替えるため、PAT の権限を検証できない
  - GraphQL が常に 403 になり、allowlist 16 tool のうち REST で完結する8 tool しか検証できない（issue の close、review 系、`list_issues` などが不可）
  - log 系 API の 302 を proxy がたどってしまい、log 取得の tool が失敗する
  - Docker は bridge network からプロキシに届かず、`--network host` などの回避策が要る
  - 複数リポジトリのセッションでは hook が動かない、常駐プロセスがキャッシュに残らない、など
  - オーケストレーター（取りまとめ役）から cloud セッションの中身も GitHub の状態も見えず、運用が煩雑だった

### ローカルに移して得るもの

- 本物の GitHub API（ユーザーの `gh` 認証と、E2E 用 PAT）で 16 tool すべてを検証できる。PAT の権限（Checks なしで足りるか、Contents: No access で足りるか）も検証できる。
- 本物の 1Password、Docker、MCP host（Claude Code / Codex / Cursor）を同じ環境で確かめられる。**README の M4a（cloud）と M4b（ローカル）は1つの M4 にまとめる。**
- オーケストレーターがユーザーの `gh` で PR / CI / ブランチを直接確認し、操作できる。

### 運用上の注意

- **ワーカーの並行作業は git worktree で分ける。** 同じフォルダで複数のセッションが作業すると、互いの変更を上書きしうる。ワーカーごとに worktree を切る（Claude Code の worktree 機能、または `git worktree add ../mcp-repo-relay-wt/<branch> <branch>`）。小さな作業は、オーケストレーターがサブエージェント（worktree 分離）に任せてもよい。
- セッションは Mac が起きている間しか動かない。
- ローカルのセッションは、ユーザーの `gh`（全リポジトリへの権限）や 1Password に触れられる。**何を自分の判断で進めてよく、何にユーザーの確認が要るかは §7.1 に従う**（2026-11-27 更新。作業ブランチへの push と draft PR の作成は確認なしでよい。main への merge、本物の `op` の呼び出し、E2E リポジトリへの write などは確認が要る）。
- **自動テスト（`go test`）では引き続き op のモックを使う。** 本物の `op` は承認ダイアログが出るため、手動確認と E2E（明示的に有効化したとき）に限る。
- 手元で確かめられるのは macOS だけ。Linux は GitHub Actions の CI で担保する。
- **コミットは 1Password 経由の SSH 署名**（`commit.gpgsign=true`、`gpg.format=ssh`）。コミットのたびに 1Password の承認が要りうる（少なくとも Claude Code のプロセスごとに、最初の署名で承認ダイアログが出る）。ワーカーのセッションでも同じなので、コミットはユーザーが在席しているときに行う。
- **worktree には `.claude/settings.local.json` が引き継がれない**（gitignore 対象のため）。ワーカーは、追加フォルダ（`additionalDirectories`）と slapex への書き込み禁止（`deny`）の設定を失う。`mcp-repo-relay-e2e` のフォルダには、もともと書き込み禁止の設定がない。対策は `local-dev-switch` で検討する。slapex の `.worktreeinclude`（コピーするファイルの allowlist）と `.agents/scripts/worktree-setup.sh` が参考になる。
- **開発に使うツール（2026-11-27 にユーザーが決定）: Go と github-mcp-server はローカルに入れず、Docker で動かす。**
  - Go: slapex と同じく Docker（`golang:1.26`、`compose.yaml` の `dev` サービス）。コンテナの中で、ビルド（`GOOS=darwin GOARCH=arm64` で macOS 向けにクロスビルドして `bin/` に出力）、vet、golangci-lint v2.15.0、単体・結合テスト（op のモックと偽 upstream）を行う。
  - github-mcp-server: バイナリは入れない。v2.3.0 の digest 指定の Docker image だけを使う（§4）。`exec` 方式は偽 upstream で検証する。cloud で必要だった `--network host` などの回避策は、Docker Desktop では不要の見込み（未確認）。
  - ホストの Mac: できたバイナリの動作確認と E2E（本物の `op`、Docker Desktop 上の github-mcp-server、各 MCP host）。
  - Docker 開発環境の構成（2026-11-27 にユーザーと合意。`local-dev-switch` で入れる）:
    - `compose.yaml`: project 名を `name: mcp-repo-relay` で固定する（worktree ごとに image と cache が分かれないように）。`dev` サービスは `tools/dev` の Dockerfile をビルドし、module / build / golangci-lint の cache を volume に持つ。環境変数は `CGO_ENABLED=0`、`GOTOOLCHAIN=auto`（保険）、`GOFLAGS=-buildvcs=false`（worktree の `.git` がコンテナから見えないため。worktree での実測はまだ）。Docker の socket は渡さない。
    - Go の版: Dockerfile の土台を `golang:1.26.11`（`go.mod` の `toolchain` と同じ）に固定する。手元にあった `golang:1.26` は Go 1.26.4（`GOTOOLCHAIN=local`）で、CI の 1.26.11 とずれていた（1.26.4 でも A のビルドとテストは通る）。
    - golangci-lint v2.15.0: 公式 image（`golangci/golangci-lint:v2.15.0`）からバイナリをコピーする。バージョンが `ci.yml` と一致することを `scripts/dev-doctor.sh` で検査する。公式 image の中のバイナリのパスと arm64 版の有無は、初回のビルドで確かめる。
    - macOS 固有の挙動（unix socket のパス長、ファイルロック、プロセスの切り離し、`$TMPDIR`）: コンテナで `GOOS=darwin` 向けにクロスビルドしたテスト用バイナリ（`go test -c`）を Mac で実行する方式を主にする。CI の macOS ランナーは M2 で検討する（課金の倍率はそのときに確かめる）。
    - テストの書き方の制約（CLAUDE.md と C の依頼文に入れる）: テスト中に `go` を呼ばない。テスト対象のバイナリ、偽 upstream、op のモックは、Go なしで Mac 上で動く。テスト用バイナリはパッケージのフォルダで実行する（実行用のスクリプトを用意する）。socket と lock は `t.TempDir()` に置く（bind mount 上に置かない）。
    - `kind = "docker"`: コンテナでは偽の `docker` コマンドで引数と手順を検証し、実物はホストの E2E だけで検証する。
  - 引き継ぎ時の確認結果（2026-11-27）: Docker 29.9.2（Docker Desktop、arm64）、1Password CLI（引き継ぎ時の記録は 2.34.1。その後の確認では 2.42.0 が入っている）、`gh` 2.106.0 がある。MCP host は `claude`、`codex`、`cursor`、`cursor-agent` がある。Go、golangci-lint、github-mcp-server のバイナリはない。github-mcp-server の Docker image は古い `:latest`（6か月前。digest は v2.3.0 の固定値と違う）だけなので、digest 指定で pull し直す。

### 片付け（ユーザーが行う）

- claude.ai/code の cloud 環境 `mcp-repo-relay`: **環境変数 `MCP_RELAY_E2E_GITHUB_TOKEN`（PAT）を削除する。** 環境自体もアーカイブしてよい。→ これで §5.1 の P2 は解決。
- E2E 用 PAT はローカルの E2E で使うので **1Password に保管する**（PAT の値を cloud から回収することはできないので、手元に控えがなければ再発行する）。ローカルの E2E では、PAT を 1Password の secret reference（`op://...`）で参照する。→ 2026-11-27: PAT の控えはユーザーの手元にある（再発行は不要）。cloud 環境の PAT はユーザーが削除する。
- Claude GitHub App への2リポジトリのアクセス許可は、残しても外してもよい（ローカルの開発には不要）。

### 書き換えが必要なもの（オーケストレーターの最初の仕事。§6.0）

| 対象 | 変更内容 |
|---|---|
| README §11-8 | cloud の制約は「経緯の記録」として残し、開発はローカルで行うことを明記 |
| README §12 | M4a / M4b を1つの M4 にまとめ、ローカルで 16 tool すべてと PAT の権限を検証する形に書き直す |
| README §14 | 開発環境をローカル前提に書き直す（§14.1 のテスト層、§14.2 は「ローカル開発環境の準備」に差し替え、§14.4 の PAT の扱いを 1Password 参照に） |
| README §15 | 「最初にやること」などの cloud 前提を外す |
| README §10 | 方針転換を設計判断（D12 など）として記録 |
| CLAUDE.md | cloud 前提のルール（GitHub proxy、`gh pr` の GraphQL 403、setup スクリプト、hook、E2E リポジトリを添付すること）を外し、worktree の運用と、ローカルで確認を求める操作を加える |
| `scripts/cloud-session-setup.sh` | 削除するか、ローカルの前提条件を確認するスクリプト（例: `scripts/dev-doctor.sh`。docker / op / gh の有無とバージョン、github-mcp-server v2.3.0 の digest 指定の image があるか。Go と golangci-lint はコンテナの中にあるので、ホストでは確認しない）に置き換える |
| `compose.yaml` と開発用の image（新規） | Docker での開発環境（`dev` サービス、golangci-lint v2.15.0、キャッシュ用の volume）。構成は「開発に使うツール」のとおり |
| `.github/workflows/ci.yml` | `cancel-in-progress` を PR のときだけ有効にする（`${{ github.event_name == 'pull_request' }}`）。main への push の CI が、続けて merge したときに取り消されないようにする。CI の設定変更なので、差分をユーザーに見せてから入れる |
| CLAUDE.md の「ビルドとテスト」（A が追加する節） | ホストに Go がある前提の手順を、Docker 経由の手順に書き直す |
| worktree の local 設定 | `.claude/settings.local.json` などの gitignore 対象の設定を worktree に配る方法（slapex の `.worktreeinclude` と worktree-setup を参考にする） |
| README §5.3 の既知の誤りの一覧（このファイル §5.3） | 引き続き直す（cloud 由来のものは「cloud では」と限定して残すか削除） |
| このファイル | **オーケストレーターが行う（ワーカーは変えない）。** `local-dev-switch` の merge 後に、§1、§3、§5、§6、§7 を新方針に合わせて整理し、終わった経緯は要約するか `docs/` に移す |

この表の CLAUDE.md の行は、§7.1 の線引きに合わせて書き換える（冒頭の暫定ルールも §7.1 の内容に置き換える）。

---

## 0. 読む順番

1. このファイル（全体。まず ★節の方針転換）
2. CLAUDE.md（作業ルール）
3. README.md（仕様。特に §3, §4, §10, §11, §12, §14, §15）
4. `docs/investigation/m0-github-mcp-server.md`（`m0-investigation` ブランチ。merge 後は main）— M0 の調査結果。README の誤りを訂正している箇所がある（§5 参照）

---

## 1. 体制と役割

| 役割 | 実体 | できること / やること |
|---|---|---|
| ユーザー | kiyohara（Tomokazu Kiyohara） | 判断、merge の承認、cloud 環境や GitHub の UI 操作、ローカル Mac での実機確認 |
| オーケストレーター | **ローカル Mac 上の Claude Code セッション**（`~/projects/mcp-repo-relay` で起動） | 状態の把握、PR / CI のレビュー（ユーザーの `gh` 認証で）、ワーカーへの依頼文の作成、判断材料の整理、このファイルの更新。merge はユーザーの OK を得てから |
| ワーカー | ~~Claude Code の cloud セッション~~ → **ローカルの Claude Code セッション（ワーカーごとに git worktree）**。★節を参照 | マイルストーンの実装・調査。1セッション = 1ブランチ = 1 draft PR |

### 1.1 ワーカーの起動方法（ユーザーが行う）

> 方針転換により、この節（cloud セッションでの起動）は使わない。ワーカーはローカルの Claude Code セッションを worktree ごとに起動する（★節）。経緯の記録として残す。

- claude.ai/code で新しいセッションを開く。
- **環境:** `mcp-repo-relay`
- **リポジトリ:** `kiyohara/mcp-repo-relay` と `kiyohara/mcp-repo-relay-e2e` の**両方**を添付する（GitHub proxy は添付していないリポジトリへの API を 403 にする）
- **最初のメッセージ:** オーケストレーターが用意した依頼文（§6 にテンプレートあり）を貼る
- Claude Code の **Projects（Code タブ）は使えない**。ユーザーは Team プランで、2026-11 時点では Pro / Max 限定の beta のため。ワーカーは個別の cloud セッションとして起動する。
- 未確認の可能性: ターミナルの `claude --cloud` で cloud セッションを起動できる（公式ドキュメント「From terminal to cloud」）。オーケストレーターから起動できるなら手間が減るので、使えるか確認する価値がある（使う場合も起動前にユーザーの了承を得る）。
- cloud セッションの会話の中身はオーケストレーターから直接は読めない。成果はブランチ・PR・コミットで受け取る。会話を見たい場合は `claude --teleport` か claude.ai/code の画面。

### 1.2 ユーザーの作業スタイル・好み

- **ステップバイステップで進めたい。** 一度に多くを進めず、各ステップで確認を取る。「次のステップ」を明示して、ユーザーの OK を待つ。
- 報告は日本語。コード、コメント、コミットメッセージ、エラーメッセージは英語（CLAUDE.md）。
- Python はあまり好まない。実装言語は Go（slapex で Go・GoReleaser・Homebrew の知見がある）。
- コミットメッセージに `Co-Authored-By: Claude ...` 行を付けてきた（ユーザーも受け入れている）。
- 将来 GitHub で公開する可能性がある（いまは private）。

---

## 2. 背景（このプロジェクトが生まれた経緯）

詳細は README §1〜§3。要点:

- ユーザーの4リポジトリに、自作の GitHub MCP wrapper `github-op-integrated` がコピーされて散在していた（`.agents/mcp/github-op-integrated/`）。1Password CLI（`op run --env-file`）で PAT を解決し、`ghcr.io/github/github-mcp-server` を Docker の stdio で起動する bash script。目的は「操作ごとに `gh` を呼んで 1Password の承認が出る」のを減らすこと。
- ローカルのパス: `~/projects/asahimaru`、`~/projects/seeos`、`~/projects/bizdate`、`~/projects/slapex`
- 調査結果（2026-11-27）:
  - 第1世代: asahimaru（2026-05-19 作成の元祖）、seeos（asahimaru のコピー）。config は `.agents/mcp/github-op-integrated/github.env`、CI read tool なし。
  - 第2世代: slapex（2026-06-02 作成、2026-06-04 に config を `.config/github-op-integrated.conf` へ移動。decision log 0023）、bizdate（2026-09-06 に slapex からコピー）。wrapper は slapex と bizdate でバイト単位で同一。
  - **最新・最充実は slapex**（最終 2026-09-24）。slapex にない改善: bizdate の README トラブルシュート表、asahimaru の未マージ branch `support-antigravity` の commit `7c1f695`（wrapper で `PATH="/opt/homebrew/bin:/usr/local/bin:$PATH"` を補う）。
- そこから「実装と config の分離（0023 の思想）を完成させる」→「セッションごとではなくリポジトリごとに MCP server を共有したい」→「汎用ツールとして独立させる」という流れで、mcp-repo-relay の構想になった。
- 名前の検討: `github-mcp-op-integrated` は公式との誤認・`op` の曖昧さ・汎用性の点で不採用。`repomux` は既存の別プロジェクトがあり不採用。**公開前に GitHub / Homebrew / npm / Go module で名前の衝突を最終確認する**（README D10）。
- 言語は Go に決定（README D9）。

---

## 3. 現在の状態（2026-11-27 時点）

### 3.1 リポジトリ

| リポジトリ | ローカル | 可視性 | 内容 |
|---|---|---|---|
| `kiyohara/mcp-repo-relay` | `~/projects/mcp-repo-relay` | private | 本体 |
| `kiyohara/mcp-repo-relay-e2e` | `~/projects/mcp-repo-relay-e2e` | private | E2E の操作対象（README D11、§14.4）。fork ではない独立リポジトリ |

`mcp-repo-relay` の main の履歴:

| commit | 内容 |
|---|---|
| `bdc5f37` | README 初版（コンセプトと計画） |
| `e4c50e3` | cloud でのテスト方法、op のモック仕様、E2E リポジトリ計画 |
| `75c293b` | Checks 権限が fine-grained PAT で選べない件、cloud 環境の制約 |
| `6afda64` | CLAUDE.md |
| `408d559` | `progress.md`（このファイル）、CLAUDE.md の方針転換の注記と暫定ルール、`.gitignore` |
| `01e4ea2` | PR #1（A: 雛形）の merge |
| `e996ebe` | PR #2（B: 調査）の merge |

`mcp-repo-relay-e2e`:

| ref | commit | 内容 |
|---|---|---|
| `main` | `d2ec7ef` | README、`.github/workflows/e2e-ci.yml`（push / pull_request / workflow_dispatch で echo） |
| `e2e-fixture` | `b0b8324` | main との差分は `fixture.txt` 1行のみ。PR 作成テスト用 |
| ラベル | — | `e2e`（作成済み。2026-11-27 に `gh label list` で確認） |
| データ | — | 調査時点で issue / PR は 0 件、workflow 1つ、run 2つ（2026-11-27 のローカルでの確認でも同じ） |

### 3.2 GitHub / Claude 側の設定（ユーザーが UI で実施済み）

- Claude GitHub App に2リポジトリへのアクセスを付与済み（https://github.com/settings/installations → Claude → Configure）。
- **E2E 用 fine-grained PAT**（名前 `mcp-repo-relay-e2e` で案内した）: Repository access は `mcp-repo-relay-e2e` のみ。権限は Actions: Read、Commit statuses: Read、Issues: Read and write、Pull requests: Read and write、Metadata: Read。**Checks は fine-grained PAT では選べない**（GitHub App 専用）。有効期限は 30〜90 日で案内（実際の値は未確認）。
- **Claude Code の cloud 環境 `mcp-repo-relay`**（案内した設定。実際の値はユーザーに確認すること）:
  - Network access: Custom、Allowed domains に `pkg-containers.githubusercontent.com`、「Also include default list of common package managers」にチェック
  - Environment variables: `MCP_RELAY_E2E_GITHUB_TOKEN=<PAT>`
  - Setup script（**誤りあり。§5 と §6.2 で差し替え予定**）:
    ```bash
    #!/bin/bash
    set -uo pipefail
    GOBIN=/usr/local/bin go install github.com/github/github-mcp-server/cmd/github-mcp-server@latest &
    (
      dockerd >/tmp/dockerd-setup.log 2>&1 &
      for _ in $(seq 1 30); do docker info >/dev/null 2>&1 && break; sleep 1; done
      docker pull ghcr.io/github/github-mcp-server:latest || echo "docker pull failed" >&2
    ) &
    wait
    ```

### 3.3 マイルストーンの進み具合

| マイルストーン | 状態 |
|---|---|
| M0 | **進行中**。A（雛形、PR #1）と B（調査、PR #2）は merge 済み。残りは、開発環境のローカル化（`local-dev-switch`）と C（op のモックと偽 upstream）。§3.4 |
| M1〜M5 | 未着手 |

### 3.4 進行中の作業（2026-11-27 以降）

**2026-11-27 時点の要約:**

- **PR #3（`local-dev-switch`）は merge 済み**（merge commit `d5ef71b`。ユーザーの確認後にオーケストレーターが merge。ブランチは削除済み。merge 後の main の CI は成功）。CLAUDE.md と README はローカル開発前提の版になった。開発用のコマンドは CLAUDE.md の「ビルドとテスト」、設計判断は README §10 の D12〜D19。
- **PR #4（`m0-test-doubles`、C）は draft**。base を `main` に付け替えた。CI は成功。レビュー中。残りは、レビュー指摘への対応と、README の追随（op のモックの置き場所、`Accept` ヘッダ、`docs/test-doubles.md` への案内、CLAUDE.md のレイアウトに `internal/testutil`）。その後にユーザーへ merge の確認を求める。
- PR #4 の merge で M0 は完了。その後に、このファイルの整理（終わった経緯を要約するか `docs/` に移す）と、M1 の依頼文の作成を行う。M1 の前に、各 MCP host が stdio で使うプロトコルバージョンの確認（D14）を別のワーカーに切り出す。

- **PR #4 のレビュー（2026-11-27）: 結論は「直してから merge」。直すのは文書だけで、コードとテストはそのままでよい。** 詳細は PR #4 のコメント。修正と README の追随をワーカー3に戻した。
  - 実測: テストとスクリプトから本物の `op` に届く経路はない。`Accept` ヘッダは `application/json` と `text/event-stream` の両方が要る（調査メモ §3.1 の誤り。README §11-1 と調査メモを直させている）。
  - **`ghp_` と16進40桁の形のダミー token を本物の image に送ると、image が GitHub API（`HEAD https://api.github.com/`）に問い合わせる。** これまでのワーカーの確認で、ダミー token が GitHub に届いていた可能性が高い（secret ではない。ユーザーに報告する）。以後、本物に送るダミーは `github_pat_` で始めるか、外向きの通信を止める。
  - **ユーザーの確認が要る設計判断（PR #4 に入れて、merge の確認のときに明示する）:** PATH の補完（README §5.1）は、`/opt/homebrew/bin` と `/usr/local/bin` を PATH の**末尾**に足す。先頭に足すと、この Mac ではテスト中に本物の `op` がモックより先に見つかる。
  - M1 の依頼文に入れる注意は、PR #4 のレビューのコメントの末尾にある（`Accept` と `Host` の付け方、ダミー token、`TestMain` の hook、`op` のメッセージの文字列で分岐しない、など）。

- **PR #4 の修正（2026-11-27）: 済（HEAD `a8d3c75`、CI は成功）。修正分の再レビューを実行中。** README §10 に D20（PATH の補完は末尾）を追加。ダミー token は `github_pat_dummy...` に統一。代役の設計判断は `docs/test-doubles.md` §4（T1〜T16）。
  - ワーカー3は CLAUDE.md を変更しなかった（エージェントからの依頼だけでは書き換えない決まりのため）。追記の案（「テストの書き方の制約」に3行、「レイアウト」に `internal/testutil`）は PR #4 の本文にある。**2026-11-27: ユーザーが、D20（PATH の補完は末尾）と、この CLAUDE.md への追記4行の両方を承認した。** 再レビューの結果とあわせてワーカー3に戻し、PR #4 に入れる。
  - D20 の補足（ユーザーとの確認）: 補完の対象は relay と hub 自身のプロセスの PATH で、利用者の環境は変えない。目的は `op`、`docker`、`git` を見つけること。`exec` 方式では upstream にも引き継がれる。実装の形（自身の環境を書き換えるか、子プロセスに渡す環境だけを組み立てるか。relay と hub のどちらが補うか）は M3 で決める。
  - 残り: `docs/test-doubles.md` §2.3 に、本物の image を外向きの通信を止めて起動する確かな方法を書く（再レビュー役に方法を確かめさせている）。

- **PR #4 の再レビュー（2026-11-27）: 「まだ直す点がある」。文書の2点だけで、コードとテストはそのままでよい。** 詳細は PR #4 の最新のコメント。CLAUDE.md の承認済みの4行とあわせて、ワーカー3に戻した。
  - 本物の image を外向きの通信を止めて起動する確かな方法が分かった（`--network none` で起動し、`--network container:<name>` の sidecar から送る。止まっていることの確かめ方も含めて `docs/test-doubles.md` §2.3 に書かせている）。
  - **最初のレビューの突き合わせは、外向きの通信を止められていなかった**（proxy と名前解決を潰しただけで、経路は残っていた）。`ghp_` 形式と16進40桁のダミーも送っていたので、このときもダミー token が GitHub に届いた可能性がある（secret ではない。ユーザーに報告する）。
  - D20 の細部（オーケストレーターの判断で README に書かせている）: 補う順番は `/opt/homebrew/bin`、`/usr/local/bin`。すでに PATH にあるフォルダは足さない。補うフォルダはテストで差し替えられる形で実装する（M3 への要件）。モックを置かないテストは、実行前に解決先がないことを確かめる。
  - 残り: ワーカー3の修正 → CLAUDE.md の差分が承認された4行だけであることをオーケストレーターが確認 → ユーザーに merge の確認を求める。

- **PR #4 の最終状態（2026-11-27）: HEAD `b0f441a`、CI は成功、mergeable。ユーザーに merge の確認を求めている。** ワーカー3が再レビューの指摘（文書）と D20 の細部を反映した（`a95a063`）。CLAUDE.md の4行は、ワーカー3が「エージェントの記録だけでは CLAUDE.md を書き換えない」として入れなかったので、ユーザーの承認を直接受けたオーケストレーターが、承認された4行だけを入れた（`b0f441a`）。`a8d3c75..a95a063` の変更（文書と、本文の上限のテスト1件）は、独立のレビューを受けていない。
- 運用上の学び: CLAUDE.md の変更は、ワーカーに頼んでも入らないことがある。ユーザーが承認した文面を、オーケストレーターが自分で入れる。

以下の表と箇条書きは、ここまでの経過の記録。

| 作業 | ブランチ | 担当 | 状態 |
|---|---|---|---|
| 開発環境のローカル化（★節の書き換え対象の表と §5.3） | `local-dev-switch` | ワーカー1（サブエージェント、worktree） | **draft PR #3 を作成済み**（HEAD `e300a8a`、CI は成功）。レビュー中。merge はユーザーの確認待ち（CI の workflow の変更を含む） |
| 上の PR のレビュー | — | ワーカー2（レビュー役） | **済（2026-11-27）。結論は「直してから merge」。** 詳細は PR #3 のコメント。開発環境は手順どおりに動き、作業範囲は網羅、CLAUDE.md は §7.1 の7項目を弱めていない。直す点は下の「PR #3 のレビューで出た判断待ち」 |
| C: op のモックと偽 upstream | `m0-test-doubles`（`origin/local-dev-switch` から切り、PR の base も `local-dev-switch`） | ワーカー3 | **draft PR #4 を作成済み**（HEAD `5a871c4`、CI は成功）。レビュー中。詳細は PR #4 の本文と `docs/test-doubles.md`、`docs/manual-test.md`（同ブランチ） |
| PR #3 の修正と再レビュー | `local-dev-switch` | ワーカー1、再レビュー役 | 修正は済（HEAD `c46bfdb`、CI は成功。README §10 に D18 = doctor と `op`、D19 = PAT の原則）。**再レビューの結論は「merge してよい」（2026-11-27。PR #3 のコメント）。ユーザーに merge の確認を求めている。** merge 後でよい点: `worktree-setup.sh` の `--dry-run` が、親フォルダのない symlink で `would copy` と表示する |
| PR #4 のレビュー | — | レビュー役 | 実行中（2026-11-27） |

PR #4 で分かったこと、決めること:

- **調査メモ §3.1 と実測が違う:** `Accept` ヘッダは `application/json` と `text/event-stream` の両方が要る（片方だけ、またはなしは 400）。relay / hub の設計に効く。レビュー役に実測させている。確定したら調査メモと README を直し、M1 の依頼文に入れる。
- op のモックの置き場所は `internal/testutil/opmock/testdata/bin/op`（README §12 / §14.3 の `testdata/bin/op` と違う）。オーケストレーターの判断: 実装に README を合わせる（package のフォルダで実行するテスト用バイナリから参照しやすいため）。PR #3 の merge 後に、PR #4 の中で README を直させる。
- `op inject` / `op run` はモック未対応。M1 で `op read` か `op inject` かを決めてから足す。
- 代役の設計判断（T1〜T13）は `docs/test-doubles.md` に置き、README §10 からは場所を指すだけにする。
- M1 のワーカーは `docs/test-doubles.md` を読む（PATH の補完と本物の `op` の注意、`TestMain` の hook、`Host` の検査、`Accept`）。
- **本物の `op --version` が、ワーカーの作業中に計2回動いた**（1回目はレビュー役の stub の入れ忘れ、2回目はワーカー3が修正前の doctor を実行。どちらもバージョンの表示だけ）。D18 の修正後は通常の doctor が `op` を呼ばない。以後の依頼文には「ホストで実行する前に stub の `op` を PATH の先頭に置く」を入れる。
- scratchpad はワーカー間で共有されている。依頼文に「自分専用のサブフォルダを使う」を入れる。

**2026-11-27: 下の4点は、すべて推奨どおりにユーザーが決定した。** 1 は案B、2 は強い原則に統一、3 は承認、4 は足す（`.claude/settings.local.json` に追記済み）。修正はワーカー1に戻した（`.gitignore` への `.claude/worktrees/` の追加と、merge 後でよいとされた改善点3件も含む）。修正後に、ユーザーへ PR #3 の merge の確認を求める。

PR #3 のレビューで出た判断事項（決定前の記録）:

1. `scripts/dev-doctor.sh` が本物の `op --version` を呼ぶ件。案A: `op --version` を「確認が要る操作」の例外として明記する。案B: 通常の doctor は `op` の有無だけを見て、バージョンは `--e2e` のときだけ見る。推奨は案B（「本物の `op` は必ず確認」に例外を作らない）。
2. PAT の原則。PR #3 は「raw の値を環境変数やファイルに置かない」と書いたが、README §11-9 は「op のモックの fixture に渡す」を選択肢に残していて食い違う。推奨は強い原則に統一（PAT は 1Password だけに置き、E2E は本物の `op` で読む。fixture の選択肢は消す）。
3. CI workflow の規則を「変更前に確認」から「PR で明示し、merge 時に確認」に変えた点（§7.1 の文面どおり）、README §12 の M0 の完了条件をローカルの内容に書き換えた点 → 承認を求める。
4. `mcp-repo-relay-e2e` のフォルダへの書き込み禁止の設定を足すか。

レビュー中の誤り: レビュー役が doctor を試した際、stub を入れ忘れて本物の `op --version` を1回実行した（バージョンの表示だけ。サインインも secret の読み出しもない）。ユーザーに報告する。

merge 後でよい改善点（PR #3 のコメントに詳細）: `test-darwin.sh` の `go list` の終了コード、`worktree-setup.sh` の `--force` と symlink、CLAUDE.md の版を上げるときの注記。

PR #3 で分かったこと（詳細は PR #3 の本文と、同ブランチの README §10、§14）:

- README §10 の番号は、D12 = ローカル化と M4 の統合、D13 = P3、D14 = P1、D15 = Docker 開発環境、D16 = macOS のテスト方式、D17 = worktree の local 設定。
- 開発用のコマンドは `scripts/dev.sh`（`check` が push 前の一式）、`scripts/build-darwin.sh`、`scripts/test-darwin.sh`、`scripts/dev-doctor.sh`、`scripts/worktree-setup.sh`。
- `GOFLAGS=-buildvcs=false` は worktree では必須ではなかった（実測）。統一のために設定は残している。★節の「worktree の `.git` がコンテナから見えないため」という理由は実測と合わない。
- upstream（github-mcp-server v2.3.0）はダミー token の形式を見る。GitHub の token の形式でない値は 400 になる。テストのダミー token は GitHub の形式にする（§5.1 の P2 の「ダミー値で足りる」への注記）。
- digest 指定の image は、Docker Desktop で `--network host` なしに起動して ready になった（GitHub API への到達と 16 tool の一覧は未確認）。
- サブエージェントの worktree は `.claude/worktrees/` にできる。`.gitignore` に入っていないので、PR #3 に足す。
- 残っている確認: 本物の `op` がある状態での `scripts/dev-doctor.sh` の実行（ユーザーの確認が要る）。`mcp-repo-relay-e2e` のフォルダへの書き込み禁止の設定は未対応。

github-mcp-server v2.3.0 の digest 指定の image は、オーケストレーターが pull する。

### 3.5 merge 済みの PR（M0 の A と B）

**2026-11-27: #1 と #2 はユーザーが merge commit で merge した（`01e4ea2`、`e996ebe`）。作業ブランチは削除済み。merge 後の main（`e996ebe`）の CI は `test` と `lint` が成功。** 以下は merge 前の記録。

| ブランチ / PR | HEAD | 内容 | レビュー結果 |
|---|---|---|---|
| `m0-scaffold`（A）、PR #1 | `e149654` | Go module（go 1.26.0 / toolchain go1.26.11）、`cmd/mcp-repo-relay`（`version` のみ動作）、`internal/{cli,version,config,state,secret,upstream,hub,relay}`、CI（build / vet / test / golangci-lint v2.15.0）、`.golangci.yml`、`scripts/cloud-session-setup.sh`、CLAUDE.md の「ビルドとテスト」節 | **merge してよい。** 後で直す点: setup スクリプトが確認する image が `:latest`（v2.3.0 の digest に合わせる）、token 未設定を FAIL 扱い（E2E は任意なので警告でよい）。CI は `test` と `lint` が pass（2026-11-27 に確認。action のバージョン checkout@v7、setup-go@v7、golangci-lint-action@v9 の実在も、これで確認できた） |
| `m0-investigation`（B）、PR #2 | `cd58c73` | `docs/investigation/m0-github-mcp-server.md`（368行）と README §11 の更新 | **merge してよい。** 内容の要点は §4。CI の check はない（`ci.yml` が `m0-scaffold` にしかないため） |

- レビュー結果の欄は Cowork セッションの判定。ローカルのオーケストレーターも 2026-11-27 に両方の差分を読み、merge を妨げる問題は見つけていない。
- A と B は触るファイルが重ならない（A は README を変更しない取り決め）。**A（#1）を先に merge する。** #2 には CI がない。#1 を merge すると `ci.yml` が main に入り、以後は main への push で CI が走る。
- どちらも draft なので、merge の前に ready にする。どちらも mergeable で、GitHub 上のレビューとコメントは 0 件。
- cloud ワーカーのコミットは author が `Claude` で、GitHub 上は verified。main に branch protection はない。

---

## 4. M0 調査（B）の要点

全文は `docs/investigation/m0-github-mcp-server.md`。対象は github-mcp-server **v2.3.0**。

**設計どおりで成立したこと**

- HTTP モードの token は **request ごとの `Authorization: Bearer` ヘッダだけ**（env の `GITHUB_PERSONAL_ACCESS_TOKEN` は読まない）→ D6（hub が secret を保持してヘッダ注入）はそのまま成立。upstream は secret なしで起動できる。
- **stateless**。`Mcp-Session-Id` を発行せず、受け取っても無視。30並列で設定が混ざらない → 1 upstream を複数 relay で共有できる（§4.4 の前提成立）。idle 判定は最終リクエスト時刻で行う（§11-5）。
- `X-MCP-Tools: <README §5.2 の16 tool>` でちょうど16 tool になる。allowlist 外の `tools/call` は `-32602 unknown tool` で拒否される。

**設計に反映すべきこと（M1）**

- upstream は**絞り込みの env / フラグなし**で起動し、絞り込みはヘッダ注入だけで行う（env を併用すると上限扱いになり、tool が黙って減る / 増える）。
- GitHub プリセットでは `X-MCP-Toolsets` を注入しない（和集合になり allowlist 外の write tool が混ざる）。
- 存在しない tool 名を1つでも `X-MCP-Tools` に入れると全リクエストが 400 → バージョン固定が必須。
- 起動: `github-mcp-server http --listen-host 127.0.0.1 --port <port>`（`--listen-host` 省略は全インターフェイス bind なので必須）。ready 判定は `GET /.well-known/oauth-protected-resource` が 200。専用 health endpoint はない。SIGTERM で graceful 停止。
- Docker: ENTRYPOINT `/server/github-mcp-server`、引数 `http`。`-p 127.0.0.1::8082` で loopback のランダム port。`docker port` で port を得る。distroless。
- **cloud での Docker 方式**は bridge network からプロキシに届かないため `--network host` と `HTTPS_PROXY`、CA bundle のマウントが要る → `[upstream] docker_args` のような追加指定の手段が必要（M1 で決める。本番の既定にはしない）。
- `GET /mcp` は 405（standalone SSE なし）。応答は常に SSE。通知は 202。HTTP エラー（401/400、本文 plain text）は relay で該当 `id` の JSON-RPC error に変換する。
- 中継の実装は **自前（net/http + 行単位）を推奨**。MCP Go SDK の transport を使っても 2026-07-28 のヘッダ問題は解けず、エラー処理や standalone SSE の扱いが relay の要求と合わない（調査メモ §4）。

**想定外だったこと（判断が必要。§5 と §6）**

1. **cloud の GitHub proxy は `Authorization` を自分の認証情報に差し替える。** PAT / でたらめな token / token なしで結果が同じで、ユーザー自身の権限（admin 相当）で通る。→ cloud の E2E では PAT の権限を検証できない。
2. **MCP プロトコル 2026-07-28** では、本文から `Mcp-Method` / `Mcp-Name` / `Mcp-Param-*` ヘッダを作る必要があり、「JSON-RPC を解釈しない」原則と衝突する。
3. **cloud で検証できる tool が少ない。** REST だけで完結するのは16中8（`list_pull_requests`、`search_pull_requests`、`create_pull_request`、`add_issue_comment`、`add_reply_to_pull_request_comment`、`actions_list`、`actions_get`、`get_job_logs`）。一部 GraphQL: `issue_read`、`issue_write`、`search_issues`、`pull_request_read`、`update_pull_request`。全部 GraphQL: `list_issues`、`pull_request_review_write`、`add_comment_to_pending_review`。
   - **issue の close（`issue_write` の state 更新）は GraphQL** → cloud の E2E では、後片付けの close をテストハーネスから REST（`PATCH /repos/{o}/{r}/issues/{n}`）で行う。
   - **`search_issues` は issue が1件以上あると失敗する**（後続で GraphQL を呼ぶため）。E2E が issue を作った後は cloud で失敗する。
   - **log 取得（`get_job_logs` の job_id 指定、`actions_get` の `get_workflow_run_logs_url`）は cloud で失敗**（proxy が 302 をたどってしまう）。ローカルでは動く見込み → M4b。
4. **バージョン指定の誤り。** `go install github.com/github/github-mcp-server/cmd/github-mcp-server@latest` は **`/v2` がないため v1.14.0 が入る**（cloud 環境の `/usr/local/bin/github-mcp-server` は実際に v1.14.0 だった）。v2.3.0 の `go.mod` は Go 1.27.4 を要求する。

**提案されたバージョン固定**

| 方式 | 指定 |
|---|---|
| Docker | `ghcr.io/github/github-mcp-server@sha256:f8ee4dedc7d5c8cb32854ab91cc92a31c55a8a5510708cf8742e9f9427588ca6`（tag v2.3.0 の multi-arch index） |
| go install | `github.com/github/github-mcp-server/v2/cmd/github-mcp-server@v2.3.0` |
| release バイナリ（cloud では exec 方式の E2E に推奨していた。ローカルでは使わない） | `https://github.com/github/github-mcp-server/releases/download/v2.3.0/github-mcp-server_Linux_x86_64.tar.gz` など |
| release バイナリ（macOS。参考） | `github-mcp-server_Darwin_arm64.tar.gz`（Apple Silicon）、`github-mcp-server_Darwin_x86_64.tar.gz`。ローカルではバイナリを入れない方針なので、いまは使わない（★節） |

2026-11-27 のローカルでの確認: v2.3.0 は Latest のままで、v2.3.x は出ていない。

---

## 5. 未決事項と、README の既知の誤り

### 5.1 ユーザーの判断待ち（Cowork セッションでの推奨つき）

| # | 論点 | 選択肢 | 推奨 |
|---|---|---|---|
| P1 | **決定（2026-11-27）: 案3。** 当面は案1で実装し、各 MCP host が実際に使うバージョンを M2 の前に確かめてから、ヘッダを作るかどうかを決める。以下は決定前の記録: MCP プロトコル 2026-07-28 の扱い（ローカルなら host が実際に使うバージョンをすぐ確かめられるので、案3の「確かめてから決める」が早く済む） | 案1: v1 は 2025-11-25 までに限り、`server/discover` には「未対応」の JSON-RPC error を返して host を `initialize` に戻らせる。案2: relay / hub で本文からヘッダを作る（「解釈しない」原則を §10 で改める）。案3: M4b で host が実際に使うバージョンを確かめてから決め、それまでは案1で実装 | **案3**。小さく作り、必要が確認できてから広げる。どの error code で host が fallback するかは実装時と M4b で確認 |
| P2 | ~~cloud 環境に置いた E2E 用 PAT~~ **解決（方針転換により cloud 環境から削除する。PAT は 1Password に保管してローカルの E2E で使う）** | 残す / 削除する | **cloud 環境の環境変数から削除。** proxy が差し替えるので cloud では意味がなく、漏洩リスクだけ残る。upstream に送る token はダミー値で足りる。PAT の権限検証は M4b（ローカル）で行う。PAT 自体は M4b 用に 1Password に保管するか、そのとき再発行 |
| P3 | ~~github-mcp-server のバージョン~~ **決定（2026-11-27）: v2.3.0 の digest 指定の Docker image だけを使う。バイナリは入れない** | v2.3.0（digest 固定）に固定する | **提案どおり固定。** E2E（M4）の前に patch（v2.3.x）が出ていないか確認し、上げる場合は調査メモ §3 と §5 の実測をやり直す |

P2 を採用すると、CLAUDE.md・README §14.2 / §14.4・`scripts/cloud-session-setup.sh` の「`MCP_RELAY_E2E_GITHUB_TOKEN` の有無を確認」も合わせて直す（E2E は「ダミー token でも通る」前提にし、token を注入しないと upstream が 401 を返すことで注入を検証する）。

### 5.2 そのほかの未決事項（README §11 などに記載。急がない）

- **cloud での Docker 方式の指定手段**（`[upstream] docker_args` など）→ M1 で決める。
- **MCP host ごとの起動時の cwd**（README §11-2）→ M4b。
- **TTY のない hub から `op read` したときの 1Password 承認ダイアログ**（§11-4）→ M4b。
- **socket パスの長さと配置**（§6.1、§11-6）→ M2。
- **ライセンス**（MIT 想定、§11-7）→ M5 まで。
- **key の単位**（既定は `--show-toplevel` = worktree ごと。将来 `--git-common-dir` の共有オプション）→ README §6.4。
- **移行時に server 名を `github-op-integrated` のまま残すか**（README §13）→ 移行時。
- **名前の最終確認**（D10）→ 公開前。
- **`progress.md` の扱い**（削除する / 公開しない場所へ移す / 公開用に書き直す）→ 公開前に決める。secret の値は含まないが、プランの種別、ローカルのパス、cloud 環境の設定が書かれている。
- ~~macOS 固有の挙動の担保方法、`compose.yaml` の構成、golangci-lint v2.15.0 をコンテナに入れる方法~~ → 2026-11-27 に合意した（★節の「開発に使うツール」）。残りは、CI に macOS のランナーを足すかどうか → M2 で検討する。
- **server 名とサブコマンド名の衝突**（`ps`、`stop`、`logs`、`doctor`、`init`、`hub`、`version`、`help` と同じ名前の server は、relay モードで起動できない。予約名として config の検証で弾くか、CLI の形を変えるか）→ M2 で決める。
- **`.golangci.yml` の `fmt.Fprint*` の errcheck 免除**（relay が stdout に JSON-RPC を書くようになると、書き込みエラーを見逃す）→ M2 で見直す。
- **ローカルの E2E が PAT を受け取る経路**（本物の `op` で読む / op のモックの fixture に渡す）→ `local-dev-switch` または M4 で決める。

### 5.3 README の既知の誤り（M0 の後続作業で直す）

| 箇所 | 誤り | 正 |
|---|---|---|
| §11-8 | 「自分で設定した token（`GH_TOKEN` など）は、そのまま通る」 | cloud の GitHub proxy は `Authorization` を差し替える（調査メモ §6）。公式ドキュメントの記述と実測が違った |
| §14.2 | setup script の `go install ...github-mcp-server/cmd/...@latest` と `docker pull ...:latest` | `/v2` 付きで v2.3.0、または release バイナリ。image は digest 固定（§6.2 の新しい setup script） |
| §14.2 | `pkg-containers.githubusercontent.com` が必要という推測 | 調査では ghcr からの pull は既定の許可リストで成功していた。追加が本当に必要だったかは未確認（害はない） |
| §14.4 | 「E2E が通ることが、推奨権限で足りることの確認になる」 | cloud では成り立たない。PAT の権限の検証は M4b |
| §14.4 / §12 M4a | 「テストの最後に close する」を E2E の tool で行う想定 | issue の close は GraphQL なので、cloud ではハーネスから REST で行う |
| §12 M4a | cloud で issue の作成・コメント、PR、CI の read を一通り検証 | 検証できるのは REST の8 tool と一部メソッドだけ（§4 の 3）。M4a / M4b の分担を見直す |
| §5.2 / §4.4 | `Mcp-Session-Id` を数えて idle 判定 | github-mcp-server は stateless。idle は最終リクエスト時刻で判定 |
| §5.2 の例 | `args = ["http"]`、`port = 8082` | 正しい（確認済み）。ただし exec 方式では `--listen-host 127.0.0.1 --port <random>` を付ける |
| §14 | 依存「MCP の Go SDK はテスト用の偽 upstream で使う」 | 方針どおり。relay 本体は自前実装（推奨） |

---

## 6. 次の手順（キュー）

各ステップでユーザーの OK を取ってから進む。

### 6.0 方針転換に伴う作業（最優先）

**2026-11-27 更新:** 以後の進め方と線引きは §7.1 に従う。CLAUDE.md 冒頭の暫定ルールのうち「push は了承後」「ワーカーは起動しない」は §7.1 で置き換えた（`scripts/cloud-session-setup.sh` を実行しない点は変わらない）。手順 4〜6 の割り振りと状態は §3.4。`.gitignore` に `.op/`（1Password の shell plugin が作るフォルダ）を足す作業も `local-dev-switch` に含める。

1. **済（2026-11-27、`408d559`）。** `progress.md`（このファイル）、`CLAUDE.md`、`.gitignore` の3ファイルを、**main に直接コミット**して push する（ユーザーの確認後。コミットメッセージ案と差分を先に見せる）。
2. **済（2026-11-27、ユーザーが merge）。** PR を **A（#1）→ B（#2）の順**に merge する（ユーザーの OK を得て）。#2 には CI がないので A が先（§3.4）。方法は merge commit で、merge 後にブランチを削除する（§7）。どちらも draft なので、先に ready にする。merge の前に、オーケストレーターが `internal/cli` と setup スクリプトを読んで所見を出す。方針転換の書き換えは A / B の内容に重なるので、**先に merge してから**書き換える。
3. 片付け（★節の「片付け」）: cloud 環境の PAT はユーザーが削除する。PAT は控えがあるので、1Password に保管する。
4. ローカルの開発環境を整える（★節の「開発に使うツール」）。Go と github-mcp-server はローカルに入れない。v2.3.0 の digest 指定の image を pull する（ユーザーの OK を得て）。`compose.yaml` は 5 で入れる。
5. ★節の「書き換えが必要なもの」を、1つの PR（branch `local-dev-switch`）で行う。オーケストレーター自身が行ってよい（ドキュメント中心のため）。§5.3 の README の誤りの修正と、P1 / P3 の判断の記録もここで一緒に行ってよい。`compose.yaml` と開発用の image、worktree の local 設定の配り方もここに含める。
6. その後、C（テスト用の代役）をワーカーに依頼する（§6.3 のテンプレートから cloud 前提の記述を外して使う）。

### 6.1 いますぐ（方針転換前に書いたもの。§6.0 が優先）

1. `progress.md`（このファイル）と CLAUDE.md の追記をコミットして push する。
2. A（`m0-scaffold`）と B（`m0-investigation`）の PR を ready にし、CI が通ることを確認して、**ユーザーの OK を得て** merge する。
3. ユーザーに P1〜P3 の判断をもらう（§5.1）。決まったら README §10 に記録する（例: D12 = P1、D13 = P3）。

### 6.2 ~~判断後: cloud 環境の setup script の差し替え~~（方針転換により不要。v2.3.0 の取得方法の参考として残す）

P3 を採用した場合の新しい setup script（オーケストレーターはこれを提示し、ユーザーが claude.ai/code の環境設定で差し替える）:

```bash
#!/bin/bash
set -uo pipefail
GMS_VERSION=v2.3.0
GMS_DIGEST=sha256:f8ee4dedc7d5c8cb32854ab91cc92a31c55a8a5510708cf8742e9f9427588ca6

# exec 方式の E2E 用: release のバイナリ（Go の toolchain 不要、version が埋め込まれている）
(
  case "$(uname -m)" in
    x86_64) arch=x86_64 ;;
    aarch64|arm64) arch=arm64 ;;
    *) echo "unsupported arch: $(uname -m)" >&2; exit 0 ;;
  esac
  tmp="$(mktemp -d)"
  if curl -fsSL "https://github.com/github/github-mcp-server/releases/download/${GMS_VERSION}/github-mcp-server_Linux_${arch}.tar.gz" | tar -xz -C "$tmp"; then
    install -m 0755 "$(find "$tmp" -type f -name github-mcp-server | head -n1)" /usr/local/bin/github-mcp-server
  else
    echo "github-mcp-server download failed" >&2
  fi
) &

# docker 方式の E2E 用: digest 固定の image をキャッシュに載せる
(
  dockerd >/tmp/dockerd-setup.log 2>&1 &
  for _ in $(seq 1 30); do docker info >/dev/null 2>&1 && break; sleep 1; done
  docker pull "ghcr.io/github/github-mcp-server@${GMS_DIGEST}" || echo "docker pull failed" >&2
) &
wait
```

- release の tar.gz の中身の構成（バイナリがトップレベルか）は未確認なので `find` で拾っている。最初の実行で動作を確認する。
- setup script を変えると環境のキャッシュが作り直される。既存の古いバイナリ（v1.14.0）は上書きされる。
- P2 を採用したら、同じ画面で環境変数 `MCP_RELAY_E2E_GITHUB_TOKEN` を削除する。

### 6.3 判断後: ワーカーに後始末と C を依頼

> 方針転換により、「M0 の後始末」は §6.0 の 5（`local-dev-switch`）に吸収する。C の依頼文は、ワーカーがローカルの worktree で作業する前提に直して使う（cloud・GitHub proxy・setup スクリプトへの言及を外す）。

二つに分けるか、一つにまとめるかはオーケストレーターが判断してよい（ファイルが重ならないので並行も可）。依頼文のテンプレート:

**ワーカー「M0 の後始末」**（branch `m0-followup`）

```markdown
M0 の後始末をお願いします。branch は `m0-followup` です。最初に progress.md の §4 と §5 を読んでください。

- README の既知の誤り（progress.md §5.3 の表）をすべて直す。調査メモ `docs/investigation/m0-github-mcp-server.md` を根拠として参照する。
- 確定した判断（P1: <ユーザーの決定>、P2: <決定>、P3: <決定>）を README §10 に D12 以降として追記する。
- `scripts/cloud-session-setup.sh`: 確認する image を v2.3.0 の digest に合わせる。github-mcp-server のバイナリの version が v2.3.0 であることを確認する。<P2 を採用した場合: MCP_RELAY_E2E_GITHUB_TOKEN の確認を削除する / 採用しない場合: 未設定は FAIL ではなく警告にする>。
- README §14.2 の setup script を、progress.md §6.2 の内容に合わせる。
- §12 の M4a / M4b の分担を、調査結果（cloud で検証できる tool の範囲、PAT 権限の検証は M4b）に合わせて書き直す。

Go のコードは触らないでください。終わったら draft PR を作って報告してください。
```

**ワーカー「C: テスト用の代役」**（branch `m0-test-doubles`、A の merge 後）

```markdown
README の M0 のうち「テスト用の代役」を担当してください。branch は `m0-test-doubles` です。最初に progress.md の §4 を読んでください。

- README §14.3 の op のモック（`testdata/bin/op`）と、その Go のテスト（正常系、`OP_MOCK_DELAY`、`OP_MOCK_FAIL=denied|timeout|not_found|locked`、`OP_MOCK_CALL_LOG`）。本物の `op` の出力形式と終了コードは cloud では確認できないので、想定した形式をテストに明記し、M4b で本物と照合する項目として `docs/manual-test.md` に書く。
- 偽 upstream の雛形（MCP Go SDK を使ってよい）。github-mcp-server v2.3.0 の HTTP モードの挙動（調査メモ §3）に合わせる: stateless、`Authorization` がなければ 401、応答は SSE、通知は 202、`GET` は 405、`/.well-known/oauth-protected-resource` が認証なしで 200。tool は「受け取ったリクエストヘッダ（`Authorization` はマスクした上で有無と一致判定だけ）を返す」ものを1つ。
- どちらも M1 の結合テストで使う前提で、`internal/testutil/...` など再利用しやすい場所に置く。

README は変更しないでください（別ブランチで後始末を進めています）。終わったら draft PR を作って報告してください。
```

### 6.4 その後

- M0 の完了条件（README §12）を満たしたら、M1 の依頼文を作る（P1 の決定と、§4 の「設計に反映すべきこと」を含める）。
- M1 の主な論点: config（TOML）のスキーマ確定（`[upstream]` の exec / docker、`docker_args`、`[inject.headers]`、`[secrets]`）、op provider、upstream の起動と ready 判定、unix socket の reverse proxy とヘッダ注入、SSE を素通しで流すこと。

---

## 7. オーケストレーターの運用ルール

### 7.1 役割と線引き（2026-11-27 にユーザーが指示）

**この節は、§7.2、§6 の古い記述、CLAUDE.md 冒頭の暫定ルール（「push は了承後」「ワーカーは起動しない」）より優先する。** Cowork セッションからの引き継ぎは完了し、以後はローカルのオーケストレーターが主導する。CLAUDE.md は `local-dev-switch` でこの線引きに合わせて書き換える。

**役割**

- オーケストレーターは、計画、作業の切り出しと割り振り、成果の確認、判断事項の整理、状態の記録に徹する。自分で手を動かすのは、`progress.md` の更新、依頼文の作成、PR の merge などの取りまとめの操作だけ。
- 実装、調査、ドキュメントの書き換え、テストの実行、レビューはワーカーに任せる。ワーカーは、worktree で分けたサブエージェントか、ユーザーに起動を頼む別のローカルセッション。並行させるワーカー同士は、触るファイルを重ねない。
- 依頼文には、目的、担当範囲、ブランチ名、読むべき資料、触ってはいけないもの、完了の条件、報告の形式を入れる。資料は場所を指すだけにして、中身を書き写さない。
- オーケストレーターは要約だけを受け取る（何をしたか、PR、テストの合否、判断が要る点、気になる点）。差分の詳細な確認はレビュー役のワーカーに任せる。細部は README §10、`docs/`、PR の本文に残させる。
- `progress.md` は状態と判断の要点を保つ簡潔な文書にする。長くなったら、終わった経緯は要約するか `docs/` に移す。

**ワーカーとオーケストレーターが自分の判断で進めてよいこと**

- 作業の割り振りと成果の受け取り。
- 作業ブランチの作成、そのブランチへのコミットと push、draft PR の作成と更新。
- 自分たちが作った git worktree の作成と削除。
- `progress.md` だけを変えるコミットの、main への直接コミットと push（オーケストレーターが行う。ワーカーは `progress.md` を変えない）。
- 合意済みのものを Docker で pull すること（v2.3.0 の digest 指定の github-mcp-server image、`golang:1.26.11`、`golangci/golangci-lint:v2.15.0`）。
- 合意済みの方針（★節、README §10）の範囲内での細かな設計判断。内容と理由をリポジトリに記録する。

**必ずユーザーに確認すること**

- main への merge（CI の設定変更を含む PR は、その旨を明示する）。
- 設計の方針を変える判断（README §10 の既存の判断を覆すもの、マイルストーンの順番や範囲の変更、P1 のように選択肢があってユーザーの好みが関わるもの）。
- 本物の `op` を呼ぶ操作と、E2E リポジトリへの write。
- 外部に影響する操作、取り消せない操作（release や tag、リポジトリの公開、Homebrew tap への push、GitHub の設定変更、PAT や secret に関わる操作、課金が増えるもの）。
- このリポジトリと E2E リポジトリ以外への変更（slapex などは参照のみ）。
- ホストの Mac へのツールのインストールや設定変更。
- ユーザーに別のローカルセッションを起動してもらうとき（依頼文と起動の手順を添える）。

**報告と相談**

- 確認が必要なことが出たら、そこで止まって相談する。選択肢と、推奨とその理由を添え、複数あればまとめて聞く。それ以外は、区切り（PR ができたとき、マイルストーンの区切り）でまとめて短く報告する。
- コミットの署名の承認が得られないとき（ユーザーが不在）は、署名を外さず、その時点の状態を記録して待つ。

### 7.2 以前からのルール（§7.1 と食い違う場合は §7.1 が優先）

- **状態の把握:** セッション開始時に `git fetch --all --prune`、`gh pr list`、`gh run list`、必要なら `gh pr view <n> --comments`、`gh pr checks <n>` で現状を確かめ、このファイルとの差分をユーザーに報告する。
- **レビュー:** ワーカーの PR は、README の仕様と CLAUDE.md のルール（secret、stdout、fail-loud、README を触らない取り決めなど）に照らしてレビューし、「merge してよいか」「後で直す点」「ユーザーの判断が要る点」に分けて報告する。
- **merge:** ユーザーの OK を得てから行う。方法は **merge commit**（slapex と同じ。2026-11-27 にユーザーが決定）。merge 後のブランチは削除する。
- **ワーカーへの依頼:** 依頼文を作ってユーザーに渡す（§6 のテンプレートを流用）。依頼文には、担当範囲、ブランチ名、触ってはいけないファイル、終わったら draft PR と報告、を必ず入れる。並行させるワーカー同士は触るファイルが重ならないようにする。
- **記録:** 確定した設計判断は README §10、調査結果は `docs/investigation/`、状態と次の手順はこのファイル。
- **自分で実装しない:** オーケストレーターは原則としてコードを書かない（小さな修正やドキュメントの更新は可。その場合もブランチと PR を使うか、ユーザーに確認する）。
- **ローカルでしかできないこと（M4b）:** 本物の 1Password、MCP host ごとの挙動、GUI 経由の PATH。オーケストレーター自身がローカルにいるので、M4b の実機確認は**オーケストレーターがユーザーと一緒に行う**のが自然。

---

## 8. 学んだこと・落とし穴（これまでの作業から）

- **fine-grained PAT には Checks 権限がない**（API ドキュメントには書いてあるが、選べるのは GitHub App のみ）。slapex / bizdate の README の「Checks: read」も誤り。移行時に直す。
- **cloud の GitHub proxy**: GraphQL は常に 403、添付していないリポジトリは 403、`Authorization` を差し替える、log 系 API の 302 をたどってしまう。`gh pr` / `gh issue` は GraphQL なので cloud では使えない（`gh api` の REST か組み込みの GitHub tool）。
- **network secret は GitHub 宛てには使えない**（GitHub proxy が優先）。
- **複数リポジトリを添付した cloud セッションでは `.claude/settings.json` の hook が動かない** → セッション準備はスクリプト（`scripts/cloud-session-setup.sh`）を明示的に実行。
- **環境のキャッシュはファイルだけ**（常駐プロセスは残らない）→ `dockerd` はセッションごとに起動。setup script は約5分以内に終わらないとキャッシュされない。setup script はキャッシュがあると再実行されない（変更すると作り直し）。
- **github-mcp-server の v2 は module path に `/v2` が要る。** `@latest` だけでは v1 系が入る。
- **cloud の Docker（bridge network）からはプロキシに届かない** → `--network host` と `HTTPS_PROXY`、CA bundle（`/root/.ccr/ca-bundle.crt`）が必要。
- **golangci-lint は対象の Go バージョン以上でビルドされたものが必要**（CLAUDE.md に対処を記載済み）。
- Cowork セッション側の反省: cloud 側で編集したファイルを Mac に書き戻した際、編集途中の古い版が書き込まれ、初回コミット `bdc5f37` で README の一部更新が欠けた（`e4c50e3` で修正済み）。ファイルを書き戻したら、両側のハッシュを照合すること。
- 公式ドキュメントの記述と実測が食い違うことがある（Checks 権限、GitHub proxy の token の扱い）。重要な前提は実測で確かめる。

---

## 9. 参照

- README.md / CLAUDE.md / `docs/investigation/m0-github-mcp-server.md`
- slapex の関連資料（ローカル `~/projects/slapex`）:
  - `.agents/mcp/github-op-integrated/`（README、wrapper、config-examples）、`.config/github-op-integrated.conf.example`
  - `doc/design/decision-log/0023-project-mcp-config.md`、`0051-worktree-local-config-provisioning.md`、`0053-cursor-mcp-config-path.md`
  - `doc/guidelines/agent-configuration-management.md`（「MCP server 共通資材管理」）、`doc/guidelines/github-mcp-guidelines.md`
  - `.goreleaser.yaml`、`.github/workflows/release.yml`（配布基盤。homebrew_casks を使っている）
- bizdate `.agents/mcp/github-op-integrated/README.md`（トラブルシュート表）
- asahimaru `support-antigravity` branch の `7c1f695`（PATH の補完）
- Homebrew tap: `~/projects/homebrew-tap`（`kiyohara/homebrew-tap`）
- Claude Code cloud 環境のドキュメント: https://code.claude.com/docs/en/cloud-environments
- Claude Code Projects（Team では未提供）: https://code.claude.com/docs/en/claude-projects
