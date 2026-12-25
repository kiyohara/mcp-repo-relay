# 9. スコープ

## v1（最初のリリース）

- upstream は **HTTP（Streamable HTTP）で話せるもの**に限る。
- upstream の起動方法は `docker` と `exec`。
- secret provider は `op` と `env`。
- ヘッダ注入と env 注入。
- relay は GET の SSE を張らず、途中で切れた SSE の再開もしない（v1）。POST の応答の外で server が送る通知と要求は host に届かない。
- `ps` / `stop` / `logs` / `doctor` / `init github`。
- macOS（arm64 / amd64）と Linux。amd64（Intel）の Mac では、実行して確かめていない（ビルドと静的な検査だけ。D131）。
- GitHub プリセット（slapex の allowlist と方針を移植）。

## v2 以降の候補

- **stdio のみの upstream の共有:** hub が 1本の stdio を多重化する（JSON-RPC の id を付け替え、`initialize` を1回にまとめて応答をキャッシュ、通知の振り分け）。状態を持たない server だけを対象とし、状態を持つ server は `share = false` でセッションごとに起動するフォールバックを用意する。
- worktree 間での共有オプション。
- 1Password 以外の secret provider（Keychain など）。
- upstream が remote（hosted MCP）の場合の、ヘッダ注入だけを行う proxy モード。
- `mcp-repo-relay init` での `.mcp.json`、`.codex/config.toml`、`.cursor/mcp.json` の自動生成。

## 非目標

- 1つの hub に複数の server を束ねる gateway（tool の集約や名前空間の付与）。
- Windows 対応（当面）。
- 複数のマシンやユーザーでの共有（あくまでローカルの開発マシン用）。
- MCP host の user 全体設定への登録を前提にした運用。
