# 8. 道具そのものを確かめた結果（2026-11-27）

host は起動していない。次の方法で、probe 自体を確かめた。

| 確かめたこと | 方法 | 結果 |
|---|---|---|
| 応答と記録（`initialize` の版の選び方、`server/discover` の error、`ping`、`tools/list`、`tools/call`、不正な入力、通知に返さないこと、usage の誤りで stdout に何も出さないこと） | テストのプロセスの中で、pipe ごしに JSON-RPC を1行ずつ送る（`main_test.go`） | `scripts/dev.sh check`（Linux のコンテナ）と `scripts/test-darwin.sh`（macOS）の両方で通る |
| 値を記録しないこと | 環境変数、`initialize` の余分な項目、tool の引数、`_meta`、通知、JSON でない行に `github_pat_dummy...` を入れ、ログ、stdout、stderr のどこにも出ないことを確かめる | 同上 |
| `--record-env` の制限（§2.3） | 名前の規則（レビューが挙げた `GITHUB_PAT`、`GH_PAT`、`OP_SESSION_*`、`DATABASE_URL`、`PGPASS` を含む）と、値の規則（パスと短い語だけが通り、token の形、URL、長い文字列、`/` で始まるだけの文字列は通らない）を表で固定する | 同上 |
| 別プロセスとしての動作（cwd、PATH、環境変数の名前、`lookup`、stdio が pipe であること、SIGTERM / SIGINT / SIGHUP での終了、SIGKILL のときは exit の記録がないこと、**stdout の読み手が閉じた後は、理由を記録して終了コード 1 で終わること**） | テスト用バイナリ自身を probe として起動し直す（`process_test.go`。偽 upstream と同じやり方。テスト中に `go` を呼ばない）。環境変数は必要なものだけを渡す | 同上 |
| 独立した MCP client が probe と話せること、`server/discover` の error から `initialize` に戻ること | **MCP Go SDK v1.8.0 の client**（github-mcp-server v2.3.0 と同じ SDK）を、stdio で probe につなぐ（`TestSDKClient`）。この client は、既定で 2026-07-28 を使い、`server/discover` を先に送る | 下の表 |
| macOS 向けのバイナリ | `tools/mcp-host-probe/build-darwin.sh` で作った `bin/mcp-host-probe` に、手で作った入力を流し、`summary` を見る | 動く。本物の `op` は実行されない（PATH の先頭に置いた stub の `op` の呼び出しの記録は 0 件） |
| §3、§4、§7 のコードブロック（36 個） | 手順書からブロックを抜き出し、作業用の使い捨てのフォルダで、rc を読まない対話の zsh（`zsh -f -i`）と `bash` の両方に、文書の順番で流す。原文から変えたのは3点だけ: `REPO=` と `BASE=` の行のパスを作業用のものに差し替える。ビルドの行に `</dev/null` を足す（流し込んだ続きの行を、コンテナに読ませないため）。**host を起動する 16 個のブロックは、host のコマンド（`claude`、`codex`、`agent` と、その引数、環境変数）を、いまのフォルダを表示するだけのコマンドに置き換える**（host は起動しない）。host の代わりに、できた設定ファイルの `args` で probe を起動する | zsh と bash の両方で、変数が意図した値になり、設定ファイルが JSON と TOML として読め、その `args` で probe が起動して、host ごとのログに記録が残る。`git init`、`git worktree add --orphan`、`cp`、`mv`、`summary`、`rm -rf` も通り、最後に、まとめのフォルダが消える。host を起動する行は、`check`、`sub/dir`、`check-wt` のそれぞれに移動してから実行される |
| 同、変数を入れていないシェル | 変数を代入するブロックを除いて、同じブロックを、空のフォルダを cwd にした対話の zsh と対話の bash に流す | 変数を使う 41 行すべてがエラーで止まる。何も作られず、何も消えず、`git init` も走らず、host を起動する行は、移動で止まって host の位置まで進まない |

**2026-12-04 に足したブロックは、上の方法で流していない。** 上の2行（36 個のブロック、41 行）は、2026-11-27 の版の §3、§4.1〜§4.6、§7 についての結果。§4.7〜§4.9、§5 の「環境の値を見る」、§7 の `pgrep` の行は、そのあとに足したもので、zsh と bash に文書の順番で流す確かめも、host での実行も、していない。足したときに確かめたのは次のことだけ。
- この Mac で1つずつ実行して、形が通ること: §5 の `grep` の2段を、パイプでつながずに別々に（手で作った `start` の行と `recv` の行のファイルに対して）、`pgrep -lf`（一致しないパターンと、一致するパターンで。pid と全部の引数が出る）、`ps -o command= -p`（行頭に空白が付かない）、`date -u +%Y-%m-%dT%H:%M:%SZ`。
- 足したブロック（§4.7 の全部（記録を分ける `mv -n`、止める手順の2段を含む）と D2、§4.3 の 6 の `mv -n`、§5 の `grep` と `printf`、§4.8 と §7 の `pgrep`）を1つのファイルにまとめ、`bash -n` と `zsh -n` に通して、構文の誤りがないこと（実行はしていない）。
- `kill` を含む行、`sleep`、`PID=` と `HOSTLOG=` の行、`printf` の行は、実行していない。

**2026-12-05 に足したブロック（§3.5、§4.7 の自分で終わる回、§4.8、§4.9 の設定ファイルと手順）も、流していない。** host での実行も、probe のバイナリの実行もしていない。確かめたのは次のことだけ。
- 手順書の `sh` のブロックを全部（71 個）、手順書から機械的に抜き出して1つのファイルにまとめ、`bash -n` と `zsh -n` に通して、構文の誤りがないこと（実行はしていない）。
- 設定ファイルを作るブロック（`cat > ... <<EOF`）の中身を、同じく手順書から抜き出し、`${PROBE:?}`、`${LOGDIR:?}` を決まったパスに置き換えて、Python の `json` と `tomllib` で読めること、server の名前が意図どおりであること（16 個。足した 10 個と、もとからの 6 個）。host が読めるか（Codex が `startup_timeout_sec` を受け付けるかを含む）は、確かめていない。
- フラグの名前、既定、上限、要約の行の文面は、`tools/mcp-host-probe/` の `main.go`（usage）、`serve.go`、`record.go`、`summary.go`、`timing_test.go` から写した。設定ファイルの `args` が probe に受け付けられることは、`parseServeOptions` を読んで確かめた（実行はしていない）。

**MCP Go SDK v1.8.0 の client の挙動（参考。host そのものではない）**

| probe の設定 | client が送った順番 | 結果 |
|---|---|---|
| 既定（`-32601`） | `server/discover`（`_meta` の版は `2026-07-28`）→ `initialize`（`2025-11-25`）→ `notifications/initialized` → `tools/list` → `tools/call` | 戻る |
| `-32600`、`-32603`、`-32000` | 同じ | 戻る |
| `-32022`、`data` なし | 同じ | 戻る |
| `-32022`、`data.supported` が `["2025-11-25","2025-06-18"]` | 同じ | 戻る |
| `-32022`、`data.supported` が `["2026-07-28"]` | `server/discover` を2回送ってから `initialize` | 戻る（`data` が 2026-07-28 に対応と言っているので、もう一度だけ試す） |
| client の版を `2025-11-25`、`2025-06-18` に固定 | `initialize` から始まる（`server/discover` は送らない） | — |

SDK のソース（`mcp/client.go` の `Connect`）でも、`server/discover` がどの error で失敗しても、`2025-11-25` の `initialize` に戻る作りになっている。調査メモ §4.3 の案1 にあった「どの error code で戻るかは未確認」は、**この SDK については、どの code でも戻る**と分かった。Claude Code、Codex、Cursor が同じ挙動かどうかは、2026-12-06 の確認で測った（§6.2 の 2〜6）。Claude Code（3つの code を比べたのは 2.1.337）は、どの code でも同じプロセスで戻ったが、Codex は `-32022` では同じプロセスで戻らず、server を起動し直した。Cursor（IDE）と cursor-agent は `server/discover` を送らない（どの host も Go SDK は使っていないと思われる。これは推測）。
