# 1. 背景

## 1.1 github-op-integrated の散在

GitHub の collaboration 操作（PR / issue / review comment / CI の read）を agent から行うため、自作の MCP wrapper `github-op-integrated` を各リポジトリの `.agents/mcp/github-op-integrated/` に置いて使ってきた。目的は「操作ごとに `gh` を呼んで 1Password の承認ダイアログが出る」状況を減らすこと。

中身は、1Password CLI（`op run --env-file`）で PAT を解決し、公式の `ghcr.io/github/github-mcp-server` を Docker の stdio で起動する bash script である。

コピーして使い回すうちに、リポジトリごとに個別の改善が入り、次の状態になった（2026-11-27 時点の調査）。

| repo | 世代 | 作成 | 最終更新 | CI read tool | config の置き場 |
|---|---|---|---|---|---|
| A | 1 | 2026-05-19（元祖） | 2026-06-03 | なし | `.agents/mcp/github-op-integrated/github.env` |
| B | 1 | 2026-05-19（A からコピー） | 2026-06-03 | なし | 同上 |
| C | 2 | 2026-06-02 | 2026-09-24 | あり | `.config/github-op-integrated.conf` |
| D | 2 | 2026-09-06（C からコピー） | 2026-09-13 | あり | 同上 |

- wrapper script は、A と B、C と D がそれぞれバイト単位で同一。
- 最も新しく充実しているのは C。README に tool allowlist の方針、Docker image tag の固定、remote MCP との関係、cloud session の注記がある。
- C にない個別の改善が2つある。
  - **D:** README のトラブルシュート表。1Password の承認 timeout の読み分けが詳しく、`Contents: write` を付与しない理由も書かれている。
  - **A（未マージの branch）:** GUI host や非対話環境で `op` / `docker` が PATH から見つからない問題への対策として、wrapper で `PATH="/opt/homebrew/bin:/usr/local/bin:$PATH"` を補う修正。

## 1.2 第2世代で入った「実装と config の分離」

C の decision log `0023-project-mcp-config.md`（2026-06-04）で次を決めている。

- `.cursor/mcp.json`、repo root の `.mcp.json`、`.codex/config.toml` は、secret を含まない project MCP 設定として git 管理する。
- secret reference（`op://...`）と allowlist は、project root の `.config/<server-name>.conf` に置く（gitignore）。template は `.conf.example` としてコミットする。
- wrapper は起動方式の差異を吸収する役割に留め、tool 別の設定の責務を持たない。

つまり「実装は共通、config は各リポジトリ」という思想はすでにあった。ただし wrapper はまだ各リポジトリにコピーされ、`$SCRIPT_DIR/../../..` で repo root を求めるため、リポジトリ内に置かれることが前提になっている。分離は半分しか終わっていない。
