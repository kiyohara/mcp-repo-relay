# 15. 実装担当セッションへの申し送り

- **最初にやること:**
  1. [CLAUDE.md](../../../CLAUDE.md)（作業ルール）と、担当するマイルストーンに関係する節を読む。
  2. `scripts/dev-doctor.sh` で前提条件を確かめる。git worktree で作業する場合は、`scripts/worktree-setup.sh` で local 設定を配る（§14.2）。
  3. `scripts/dev.sh check` が通ることを確かめてから、変更を始める。
- **ユーザーの確認が要ること:** 本物の `op` を呼ぶ操作（`scripts/dev-doctor.sh --e2e` を含む）、E2E リポジトリへの write、ホストの Mac へのインストールや設定変更など（CLAUDE.md）。MCP host ごとの挙動のように手動でしか確かめられないことは、手順を `docs/dev/manual-test/` にまとめる。
- **守ること:**
  - secret を log、引数、ファイルに出さない（§7）。
  - relay の stdout は MCP の JSON-RPC 専用。診断メッセージはすべて stderr へ出す。
  - 中継は JSON-RPC の本文を書き換えずに、バイト列またはメッセージ単位で素通しする（v1。relay が読む欄は D69。`server/discover` の扱いは D14）。これは本文についての原則で、hub は受けるパスとクライアントのヘッダを制限する（D21）。
  - fail-loud。暗黙の別手段への切り替えはしない。
  - テストの書き方の制約（§14.1）。
- **参考にするもの:**
  - slapex `.agents/mcp/github-op-integrated/`（README、wrapper、config-examples）と `.config/github-op-integrated.conf.example`。allowlist の方針、PAT の権限、`--no-masking` の理由。
  - slapex `doc/design/decision-log/0023-project-mcp-config.md`、`0051-worktree-local-config-provisioning.md`、`0053-cursor-mcp-config-path.md`。
  - 同じ wrapper を使う別のリポジトリの `.agents/mcp/github-op-integrated/README.md` のトラブルシュート表。
  - あるリポジトリで試した改善（PATH の補完）。
  - slapex `.goreleaser.yaml` と `.github/workflows/release.yml`（配布基盤）。
- **進め方:** マイルストーンごとに PR を作る。設計判断を変えた場合は §10 に追記する（変更理由も書く）。
