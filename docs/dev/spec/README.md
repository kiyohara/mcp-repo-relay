# mcp-repo-relay

（このフォルダは仕様書。使い方は、英語の [README.md](../../../README.md) と、日本語の [README.ja.md](../../../README.ja.md)。文書の「仕様 §N」とコードの「spec §N」は、このフォルダの、番号が N の章を指す。コマンドの出力が案内する README の節は、英語の README.md のもの。）

**リポジトリ単位で MCP server を常駐・共有し、secret を 1Password から一度だけ解決して注入する中継ツール。**

同じリポジトリを対象にした複数の agent セッション（Claude Code / Codex / Cursor）は、起動済みの MCP server を共有する（server 定義の内容と state dir の置き場所も同じとき。§3.2）。リポジトリが違えば別の MCP server が起動する。

> **Status: M4（GitHub プリセットと E2E）まで完了（2026-12-24）。M5（配布）は進行中: 最初の版 `v0.1.0` を release し、Homebrew で導入できた（2026-12-24）。M5 の完了は、slapex の移行の最初の host 1つを待つ（D130）。**
>
> - **確かめたこと:** 自動テストは、Linux と macOS で通る。ローカルの Mac で、本物の Docker、1Password、GitHub API を通した E2E が、テスト専用のリポジトリに対して通った。4つの MCP host（Cursor、Claude Code、Codex、cursor-agent）からも、既存のリポジトリ（slapex）の使い捨ての複製の中で、テスト専用のリポジトリの PR、issue、CI を読めた。hub は1つを共有し、1Password の承認は最初の1回だけだった。結果は [docs/dev/results/m4.md](../results/m4.md)。`v0.1.0` は、Apple silicon の Mac 1台に Homebrew で入り、`mcp-repo-relay version` が動いた。結果は [docs/dev/results/m5.md](../results/m5.md)。
> - **確かめていないこと:** Homebrew で入れたバイナリで、hub と upstream を動かすこと。`brew upgrade`。GUI から起動した host が狭い PATH を渡したときの、PATH の補完（自動テストだけ）。macOS の別のユーザーが upstream の port を狙う場面。サブフォルダや worktree から host を開いたとき。host が起動を何秒待つか（Codex はドキュメントの値だけ）。macOS で、本物の github-mcp-server を Docker なしで起動する形（Linux でだけ確かめた）。Linux の Docker Engine での port の扱い。
> - **ふだんの利用のデータを見て決めること:** ログの量と回転、idle で終わるまでの時間の既定、起動し直しの上限。既存のリポジトリを移行した最初の数日に見る（§13）。

## はじめて読む方へ

- **これは何か:** MCP host（Claude Code、Codex、Cursor など）と MCP server の間に入る、ローカルの中継ツール。リポジトリごとに MCP server を1つ常駐させ、同じリポジトリの複数のセッションで共有する。token などの secret は、server の起動のときに 1Password から解決し、ファイルやコマンドラインには書かない。
- **使うのに要るもの:** macOS と `git`。Intel の Mac では、実行して確かめていない（D131）。MCP server を動かす Docker か、HTTP で話せる MCP server の実行ファイル。secret を 1Password に置くなら、1Password CLI（`op`）。
- **入れ方:** `brew install --cask kiyohara/tap/mcp-repo-relay`（`v0.1.0` から）。ソースから作るなら、Docker のある Mac で `scripts/build-darwin.sh` を実行し、できた `bin/mcp-repo-relay` を PATH に置く（§5.1、§14.2）。
- **読む順:** 概要は §3、設定は §5、コマンドは §8、設計の判断とその理由は §10。GitHub で使うなら、`mcp-repo-relay init github` が設定の雛形を書き出す（§8）。
- この仕様書は、実装を担当するセッションへの申し送りも兼ねている。章ごとに 1 ファイルで、§N は、名前の頭の番号が N のファイル（§10 はフォルダ）にある。M0〜M5 は §12 のマイルストーン、D で始まる番号は §10 の判断、# で始まる番号は手順書（[docs/dev/manual-test/](../manual-test/README.md)）の項目を指す。
- 実装中に判断が変わった場合は、該当の章と「設計判断の記録」（§10）を更新すること。開発はユーザーの Mac 上で行い、Go は Docker コンテナの中で動かす（§14.2）。作業ルールは [CLAUDE.md](../../../CLAUDE.md)。ライセンスは MIT（§17）。

---

## 目次

1. [背景](01-background.md)
2. [解決したい課題](02-problems.md)
3. [コンセプト](03-concept.md)
4. [アーキテクチャ](04-architecture.md)
5. [設定](05-config.md)
6. [ライフサイクル](06-lifecycle.md)
7. [セキュリティ](07-security.md)
8. [CLI 案](08-cli.md)
9. [スコープ](09-scope.md)
10. [設計判断の記録](10-decisions/README.md)
11. [未決事項・要調査](11-open-questions.md)
12. [実装計画](12-milestones.md)
13. [既存リポジトリからの移行](13-migration.md)
14. [開発・配布](14-development.md)
15. [実装担当セッションへの申し送り](15-handover.md)
16. [参考](16-references.md)
17. [ライセンス](17-license.md)

---
