# 13. 既存リポジトリからの移行

M4 と M5 の後、第2世代の2つ → 第1世代の2つの順で進める。ただし、最初の1つの、最初の host 1つは、M5 の完了条件を兼ねる（§12 の M5。D130）。配布の後、M5 を閉じる前に行う。

1. `mcp-repo-relay init github` で `.config/mcp-repo-relay/github.toml.example` を生成し、既存の `.config/github-op-integrated.conf`（または `github.env`）の `op://` reference を移す。
2. `.mcp.json`、`.codex/config.toml`、`.cursor/mcp.json` の command を `mcp-repo-relay` + `["github"]` に差し替える。server 名を `github-op-integrated` のまま維持するかどうかは、guideline の記述と合わせて決める。
3. `.agents/mcp/github-op-integrated/` を削除し、README の固有の記述（guideline へのリンクなど）は各リポジトリの `doc/guidelines/` 側へ移す。
4. `agent-configuration-management.md` の「MCP server 共通資材管理」と、decision log（0023 の後継）を更新する。
5. 第1世代の2つは CI read tool を持っていなかったので、allowlist の差分を確認してから移行する。

**最初の1つの移行のときに確かめること（M4 から送ったもの。2026-12-23）:**

- 移行するリポジトリ自身に、そのリポジトリの PAT で、relay ごしに届くこと（PR、issue、CI の read と、ふだん使う write）。M4 で確かめるのは、E2E リポジトリと E2E 用の PAT での read まで（D106）。
- 最初の数日の、ふだんの利用のデータ（D108）: `hub.log` の量（`doctor` の `hub.log is <size>`。[docs/dev/manual-test/](../manual-test/README.md) の #60）から、回転を入れるか、入れるならどの形かを決める（D78）。`idle_timeout` の既定（30 分）が使い方に合うか。起動し直しの上限（10 分に 3 回。D64。手順書の #51）が合うか。集めるときに、このために relay や `op` を動かさない。
