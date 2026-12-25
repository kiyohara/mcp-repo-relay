# 2. 道具

`mcp-host-probe` は、記録用の stdio MCP server。host から普通の MCP server として起動され、受け取ったメッセージと、起動されたときの状況を、指定したファイル（JSON Lines）に追記する。

| もの | 場所 |
|---|---|
| ソースとテスト | `tools/mcp-host-probe/`（Go の `main` package。標準ライブラリだけ） |
| macOS 向けのビルド | `tools/mcp-host-probe/build-darwin.sh`（`bin/mcp-host-probe` に出力。`bin/` は gitignore 済み） |
| この手順書 | `docs/host-protocol-probe.md` |

## 2.1 サブコマンドとフラグ

```
mcp-host-probe serve --log <絶対パス> [フラグ]     stdio の MCP server として動き、記録を追記する
mcp-host-probe summary <ログ>                      記録を、プロセスごとの要約にして stdout に出す
```

| `serve` のフラグ | 内容 |
|---|---|
| `--log <絶対パス>`（必須） | 記録先。相対パスは受け付けない（cwd が確かめる対象なので、どこに書かれるか事前に分からない）。フォルダは先に作っておく。ファイルは追記で、新しく作るときの権限は 0600 |
| `--label <文字列>` | すべての記録に写す目印。host や変種を見分けるために付ける |
| `--discover-error-code <整数>` | `server/discover` に返す JSON-RPC error の code（既定 `-32601`） |
| `--discover-error-message <文字列>` | その error の message（既定 `Method not found`） |
| `--discover-error-data <JSON>` | その error の `data`（省略可） |
| `--initialize-version <版>` | `initialize` に、常にこの版で答える（既定は下の表） |
| `--record-env <名前>` | この環境変数の値も記録する（繰り返し可）。制限は §2.3 |
| `--initialize-delay <時間>` | 最初の `initialize` に答えるのを、この時間だけ遅らせる（上限 10m）。その後に届いたメッセージも待たせ、届いた順に答える。`server/discover` だけは、すぐ答える（設計メモの案の relay と同じ）。待つ間も、stdin の終わりと signal で終わり（答えずに、待った時間を記録する）、1 秒ごとに heartbeat を記録する。§4.9 |
| `--exit-after <時間>` | 最初の `initialize` に答えてから、この時間で自分から終わる（上限 1h。`--initialize-delay` があれば、遅らせた応答から数える）。§4.7 |
| `--exit-on-tool-call` | `probe_ping` の `tools/call` に、relay の形の error を返してから、自分から終わる。error は固定: code `-32603`、message `mcp-host-probe: the hub is not available (a simulated relay failure); the server exits now`、data `{"source":"mcp-host-probe","reason":"hub_unavailable"}`（要求の中身は写さない）。§4.7 |
| `--exit-code <整数>` | 自分から終わるときの終了コード（既定 `3`。0〜125） |
| `--exit-max <n>` | 同じログに、同じ `--label` で自分から終わった記録が n 未満のときだけ、自分から終わる（既定 `3`。1〜20）。**n は、自分から終わる回数の上限**: n 回まで終わり、n+1 回目に起動された probe は、自分からは終わらず、ふつうの probe として動く。数は起動の時点でログから数え、ログに残る。ログが読めなければ、自分からは終わらない |
| `--linger <時間>` | host が止めた（stdin の終わりか、最初の signal）後も、この時間だけ動き続ける（上限 60s）。その間、stdout には何も書かず、後から来た signal と stdin の終わりを時刻つきで記録し、250 ms ごとに heartbeat を記録する。2回目の signal では終わらない（記録するだけ）。自分から終わるとき（`--exit-after`、`--exit-on-tool-call`）とエラーのときは効かない。§4.8 |

- 時間は `30s`、`150s`、`2m` の形で書く（Go の duration）。
- `--exit-code` と `--exit-max` は、`--exit-after` か `--exit-on-tool-call` と一緒にしか使えない。範囲の外の値と、この組み合わせの誤りは、使い方の誤り（終了コード 2）で、server が起動しない（§4 の「ログが増えないとき」）。
- `--exit-after` と `--exit-on-tool-call` の両方を付けると、先に来たほうで終わる（この文書の手順では、別々の server に付ける）。
- フラグを付けなければ、応答は前と同じ。記録と要約は、フラグなしでも少し増えた（`exit` の記録の終了コード、`summary` の `previous run:` と `env HOME:` などの行。§5）。
- 組み合わせの決まりは、`"${PROBE:?}" help` の「How they combine」にもある。

## 2.2 応答のしかた

relay が D14 の当面の形（v1 は 2025-11-25 まで）で host に見せる応答に合わせてある。

| 受け取ったもの | 応答 |
|---|---|
| `initialize` | 成功。`protocolVersion` は、要求が `2024-11-05`、`2025-03-26`、`2025-06-18`、`2025-11-25` ならそのまま、それ以外（`2026-07-28` など）なら `2025-11-25`（github-mcp-server v2.3.0 と同じ。調査メモ §3.5）。capabilities は `tools` だけ。`--initialize-delay` があれば、プロセスの最初の1回だけ遅らせる |
| `server/discover` | JSON-RPC error（既定は `-32601 Method not found`。フラグで変えられる）。**成功の応答は作れない**（§9） |
| `ping` | `{}` |
| `tools/list` | tool を1つ（`probe_ping`。引数なし） |
| `tools/call`（`probe_ping`） | 決まった文言の text を返す。`--exit-on-tool-call` があれば、error（§2.1）を返してから終わる。ほかの名前は `-32602` |
| そのほかのリクエスト | `-32601 Method not found` |
| 通知、host からの response | 何も返さない（記録だけ） |
| JSON でない行 / JSON-RPC のメッセージでない行、batch | `-32700` / `-32600`（`id` は `null`） |

stdout は JSON-RPC 専用。診断は stderr（起動時に `mcp-host-probe: recording to <ログ>` の1行）。

`exit` の記録には、終了コードも入る（`exit_code`。PR #39 から）。

| 終わり方 | 記録（`exit` の `reason`） | 終了コード |
|---|---|---|
| host が stdin を閉じた | `stdin_eof` | 0 |
| SIGTERM、SIGINT、SIGHUP を受けた | `signal: terminated` など | 0 |
| 上の2つで、`--linger` があるとき | 止められたときに `stop` の記録（理由は上の2行と同じ）。その後に来た signal などは `after_stop`、250 ms ごとに `heartbeat`。linger の時間が過ぎると `exit`（同じ理由。`lingered_ms` つき） | 0 |
| 自分から終わった（`--exit-after`、`--exit-on-tool-call`） | `self: exit-after`、`self: exit-on-tool-call`。終わると決めた時点で、先に `self_exit` の記録（`--exit-max` が数えるのはこれ） | `--exit-code`（既定 3） |
| stdout に書けなかった（host が読む側を閉じた後に、リクエストだけが届いた） | `error: cannot write to stdout: ...`。stderr にも同じ理由を出す。probe は SIGPIPE を無視しているので、signal では終わらない | 1 |
| ログに書けなかった、ログを開けなかった | stderr に理由（記録は残せない） | 1 |
| SIGKILL で止められた | 記録なし。`--linger` の間と、`--initialize-delay` で待たせている間なら、heartbeat の記録から、止められた時刻の幅が分かる（§5） | — |

## 2.3 記録するものと、しないもの

**記録に secret を入れない**ため、値を記録するものを絞ってある。

| 記録する | 記録しない |
|---|---|
| 起動時: 引数、実行ファイルのパス、親の pid、cwd、cwd から上にたどって最初に `.git` があるフォルダ、stdin / stdout / stderr の種類（pipe、tty など） | |
| 環境変数の**名前**（全部） | 環境変数の**値**（右の例外を除く全部） |
| 値を記録する環境変数: `PATH`、`PWD`、`HOME`、`TMPDIR`、`SHELL`、`LANG`、`TERM`、`TERM_PROGRAM`、`__CFBundleIdentifier`、`XDG_STATE_HOME`、`XDG_CONFIG_HOME`、`XDG_RUNTIME_DIR`、`CLAUDE_PROJECT_DIR`。`--record-env` で足したもののうち、下の2つの条件を通ったもの | |
| `mcp-repo-relay`、`git`、`op`、`docker` が PATH のどこで見つかるか。README §5.1 のフォルダ（`/opt/homebrew/bin`、`/usr/local/bin`）を末尾に補った場合はどうか | |
| メッセージごと: 種類、`id`、メソッド名、`params` と `params._meta` の**キーの名前**、バイト数 | `params` の本文、tool の引数の値、`_meta` のほかの値 |
| `initialize` の `protocolVersion`、`clientInfo`、`capabilities`。`_meta` の `io.modelcontextprotocol/protocolVersion`、`.../clientInfo`、`.../clientCapabilities` | |
| `tools/call` の tool 名と、引数のキーの名前 | |
| 返した応答: `id`、どのメソッドへの応答か、`initialize` で答えた版、error の code と message | |
| 終了の理由と、起動からの時間、終了コード | |
| フラグを使ったとき: その設定（`start` の `options`）、自分から終わるかの判断（`start` の `self_exit`）、待たせた時間（応答の `held_ms`）、heartbeat の番号と時刻、止められた後に来た signal と stdin の終わり（名前と時刻）、止められた後に届いた行（ほかの行と同じく、名前だけ） | 待たせた要求と、止められた後に届いた行の本文 |

**`--record-env` の制限。** 一度ログに入った値は取り消せないので、名前と値の両方で絞る。迷うものは、記録しない側に倒してある。

1. **名前:** credential らしい名前は、起動の時点で拒否する（終了コード 2）。名前のどこかに `TOKEN`、`SECRET`、`PASS`、`KEY`、`CRED`、`AUTH`、`COOKIE`、`SESSION`、`PRIVATE`、`CERT`、`SIGN`、`JWT`、`BEARER`、`OTP`、`NONCE`、`SALT`、`SEED`、`URL`、`URI`、`DSN`、`CONN`、`LOGIN`、`API`、`WEBHOOK` を含むもの。または、`_` などで区切った語が `PAT`、`PIN`、`PW`、`PWD`、`PSK`、`SAS`、`SIG` に一致するもの（大文字小文字は区別しない）。`GITHUB_PAT`、`GH_PAT`、`OP_SESSION_*`、`DATABASE_URL`、`PGPASS` は、これで拒否される。
2. **値:** 名前が通っても、値が次のどちらかの形でなければ、値の代わりに `<withheld: N bytes; ...>` と記録する。
   - パス、または `:` で区切ったパスの並び。どの要素も `/` で始まり、最初のフォルダ（`/Users` など）がこの Mac に実在すること（`/` で始まるだけの不透明な文字列を通さないため）。
   - 12 文字以内の、英数字と `.` と `-` だけの語（`1`、`auto`、`legacy`、`v2` など）。
   - `ghp_`、`github_pat_`、`sk-`、`eyJ` など、よく知られた token の形で始まる値は、長さによらず記録しない。
3. **この2つを通っても、残りうるものがある**（PR #5 の再レビューでの実測）。実在する最上位フォルダで始まる値は、後ろに何が続いても残る（`/tmp/<token>`、`/usr/bin/env X=<token>` など）。名前の規則に掛からない名前（`GITHUBPAT`、`PINCODE` など）の、12 文字以内の英数字の値も残る。**`--record-env` に足すのは、中身がフォルダか切り替えの語だと分かっている変数だけにする。** この手順書が足しているのは、`MCP_PROTOCOL_NEGOTIATION` と `MCP_SDK_GENERATION` の2つだけ。

そのほか

- **probe は何も実行しない。** `op`、`docker`、`git` は、PATH のフォルダにあるファイルの属性を見るだけで、起動しない。probe が原因で、本物の `op` の承認ダイアログが出ることはない。
- 引数、label、`id`、メソッド名、tool 名、`protocolVersion`、`clientInfo`、`capabilities`、キーの名前は、届いたままの値が残る。
- ログには、ユーザー名を含むパス（cwd、`HOME`、PATH）が入る。**ログはコミットしない。** PR や issue に貼るときは、要約（§5）から必要な行だけを写し、ユーザー名を `<user>` に置き換える。**要約にも、ユーザー名が出る**（`cwd`、`repo root from cwd`、`PATH`、`lookup`、`env HOME:`、`env TMPDIR:`、`env CLAUDE_PROJECT_DIR:` などの行）。macOS の `TMPDIR` には、ユーザーごとのランダムな部分（`/var/folders/` の後）も入るので、そこも伏せる。
- ログのファイルは、新しく作るときだけ 0600 になる（すでにあるファイルの権限は変えない）。symlink はたどる。ログの置き場は、自分で作った空のフォルダにする（§3.2 の `LOGDIR`）。
