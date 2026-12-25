# 3. コンセプト

## 3.1 一言で

> MCP host からは普通の stdio MCP server に見える薄い **relay** と、`(リポジトリ, server 名)` ごとに1つだけ常駐する **hub** に分ける（正確には、同じ state home の中で、server 定義の内容も含めた key ごと。§6.1）。hub が secret を一度だけ解決して保持し、upstream の MCP server へ中継する。

## 3.2 原則

- **実装は1か所、config は各リポジトリ。** 実装は `mcp-repo-relay` という単一の Go バイナリとして配布する。各リポジトリには `.config/mcp-repo-relay/<name>.toml` と、MCP host の起動定義だけを置く。
- **登録はプロジェクト単位のまま。** user 全体の設定ではなく、各リポジトリにコミットした `.mcp.json` などから `mcp-repo-relay <name>` を呼ぶ。
- **共有の単位は `(repo root, server 名)`。** 同じ組なら複数セッションで hub を共有する。どちらかが違えば別の hub になる。正確には、server 定義のファイルの内容も key に入るので、内容が違えば別の hub になる。同じ key でも、state dir の置き場所（`XDG_STATE_HOME` か `HOME`）が違うセッションどうしは、lock も hub も共有しない（§6.1）。
- **server ごとに別プロセス。** 1リポジトリの全 server を1プロセスに束ねる gateway 型にはしない（理由は §10）。
- **汎用ツールとして作る。** GitHub 用の設定はプリセットやサンプルとして同梱する。
- **失敗したら止まる（fail-loud）。** config がない、`op` がない、承認されない、といった場合は明確なメッセージを出して止まる。勝手に別の手段へ切り替えない。

## 3.3 用語

| 用語 | 意味 |
|---|---|
| **MCP host** | Claude Code / Codex / Cursor など、MCP client として server を起動・接続する側 |
| **relay** | `mcp-repo-relay <name>` として MCP host から stdio で起動される薄いプロセス。セッションごとに1つ |
| **hub** | `(repo root, server 名)` ごとに（正確には key と state dir ごとに）1つ常駐するプロセス（同じバイナリの内部 subcommand）。secret を保持し、upstream へ中継する |
| **upstream** | 実際の MCP server（例: github-mcp-server の HTTP モード） |
| **key** | hub を識別する値。`hash(repo root + server 名 + config の内容)` |
| **state dir** | key ごとの hub の lock、log、socket と、relay の記録を置く場所。例: `~/.local/state/mcp-repo-relay/<key>/`（§6.1） |
