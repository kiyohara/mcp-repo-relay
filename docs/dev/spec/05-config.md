# 5. 設定

## 5.1 MCP host 側（各リポジトリにコミット、secret なし）

**Claude Code: `.mcp.json`**

```json
{
  "mcpServers": {
    "github": { "command": "mcp-repo-relay", "args": ["github"] }
  }
}
```

**Codex: `.codex/config.toml`**

```toml
[mcp_servers.github]
command = "mcp-repo-relay"
args = ["github"]
```

**Cursor: `.cursor/mcp.json`**

```json
{
  "mcpServers": {
    "github": { "type": "stdio", "command": "mcp-repo-relay", "args": ["github"] }
  }
}
```

- Cursor の `type: "stdio"` は、Cursor のドキュメントが stdio の server に必須としているので、書いておく（2026-12-06 の host の確認では、Cursor（IDE）3.33.23 と cursor-agent 2026.12.04-3564be9 は、`type` がなくても起動した。手順書 [docs/dev/host-protocol-probe/](../host-protocol-probe/README.md) の §6）。
- 絶対パスを書かない。`mcp-repo-relay` は PATH から解決する（Homebrew で入れると、Homebrew の bin に link される。ソースから作ったときは、`scripts/build-darwin.sh` が作る `bin/mcp-repo-relay` を、host の PATH から見つかる場所に置く必要がある）。
- GUI 経由で起動された host は PATH が狭いことがある。relay と hub は `/opt/homebrew/bin` と `/usr/local/bin` を PATH に補う（あるリポジトリで試した改善を取り込む。M3 で入った。PR #73。自動テストで確かめた。本物の GUI の host で補完が効くところは、まだ測っていない。M4 で試した Cursor は、`docker` と `op` の見つかる PATH を渡したので、補完が要らなかった。D112）。**補うフォルダは PATH の末尾に足す。** すでに PATH にあるものを優先し、既存の要素より前には置かない（D20）。
  - 足す順番は `/opt/homebrew/bin`、`/usr/local/bin`。すでに PATH にあるフォルダは足さない（重複させない。綴りが完全に同じものを同じとみなす）。PATH がない環境で、足すフォルダもないときは、PATH はないまま。
  - 補うのは、cli の入口（relay、hub、運用コマンド）で1回だけ組み立てる環境の PATH。その環境で `op`、`docker`、`git`、`exec` 方式の upstream を探し、子に渡す。自分のプロセスの環境（`os.Setenv`）は書き換えず、利用者のシェルや host の環境も変えない。relay が補った環境を hub に渡すので、relay が起動した hub の補完は何も足さない。hub は、足したときだけ、ログに `added directories at the end of PATH` の1行を出す（欄は `added`）。relay は行を出さない（D92）。
  - 補うフォルダは、`internal/cli` の unexported な変数 `completeDirs` で、テストが差し替える（§14.1）。op のモックを置かないテスト（`op` が見つからない場合の確認など）が、Mac で本物の `op` に届かないようにするため。
  - 注意: GUI 経由の狭い PATH では、`/usr/bin` にもあるコマンド（`git` など）は system のものが先に見つかる。ターミナルから起動したとき（Homebrew のフォルダが PATH の前のほうにある）とは、解決先が変わりうる。hub は共有なので、どの host が先に hub を起動したかで変わる。開発に使っている Mac では、`op` と `docker` は `/usr/bin` になく、この影響を受けない（PR #4 の再レビューでの確認。ほかの環境は確かめていない）。
  - hub は、PATH の空の要素と、絶対パスでない要素を、子プロセス（`op`、`docker`、`exec` 方式の upstream）の実行ファイルの解決に使わず、子に渡す PATH からも除く。除いたときは、hub のログに、何を除いたかを1行出す（D29）。
  - `exec` 方式で `[inject.env]` に `PATH` を書いた場合も、子に渡す前に同じ要素を除く。このときログには、除いた要素の数だけを出す（D38）。`command` の解決は hub の PATH で行うので、この場合は、解決に使う PATH と子が見る PATH が違う。相対の PATH に頼る upstream には、`[inject.env]` の `PATH` に、要るフォルダを絶対パスで書く。

**host ごとの注意**（2026-12-06 の host の確認の結果。手順書 [docs/dev/host-protocol-probe/](../host-protocol-probe/README.md) の §6 と、設計メモ [docs/dev/design/m2-relay/](../design/m2-relay/README.md) の §10.4。確かめた版は Claude Code 2.1.337、Codex 0.174.0、Cursor（IDE）3.33.23、cursor-agent 2026.12.04-3564be9）

- **起動の待ち:** relay は、hub が ready になるまで、既定で 140 秒（docker）か 131 秒（exec）を予算に待つ（1Password の承認待ちを含む。1回の起動の待ちごとの予算で、この relay が自分で hub を起動するときに取り直す。§6.2）。host がそれより短く打ち切ると、relay は終わるが、hub は起動を続け、次に起動された relay がそれを使う（hub は二重に起動されない。D62）。
  - Codex は、server の起動を既定で 10 秒しか待たない（`startup_timeout_sec`。Codex のドキュメント）。`.codex/config.toml` の `startup_timeout_sec` を 150 以上にする。キーを書く位置（server ごとの `[mcp_servers.<name>]` の中か）は、ドキュメントで確かめていない（[Codex MCP 設定](https://developers.openai.com/codex/mcp)）。
  - Claude Code と Cursor が、どこで打ち切るかは、まだ測っていない（手順書のフラグの回。M4 では行わないと決めた。D109）。
- **cwd:** relay は cwd から repo root を求める。repo root で開いたときは、4つの host とも、relay の cwd がそのフォルダだった（2026-12-06 と、M4 の 2026-12-23 の確認）。サブフォルダや worktree から開いたときは、まだ確かめていない（§11-2。M4 では行わないと決めた。D109）。
- **運転中に relay が終わったとき**（hub の起動し直しの上限に当たった、session を失った、など。§6.3）。host か利用者が server を起動し直すと、hub がいなければ、新しい relay が hub を起動し、そのたびに secret を解決し直す（`op://` の参照があれば、1Password の承認が出うる。新しい relay の最初の起動は、起動し直しの上限に数えない。§6.3）。
  - Claude Code 2.1.337 は、SIGTERM でも SIGKILL でも、終わった server を自動では起動し直さなかった（見ていた間: SIGTERM の後の約 10 分、SIGKILL の後の約 4 分）。`/mcp` に failed（SIGTERM）か disconnected（SIGKILL）と出るので、`/mcp` でその server を選んで reconnect する。
  - Cursor（IDE）3.33.23 は、SIGTERM でも SIGKILL でも、終わった server を、300 秒後に自動で起動し直した（利用者の操作は要らなかった。その間は「Needs Attention」と出る）。繰り返すかは、まだ確かめていない。
  - Codex 0.174.0 は、server を、tool の一覧を取るためだけに短く起動して閉じることがある（relay も短く起動され、すぐ stdin の終わりを受けうる）。終わった server の戻し方は、起動のしかたで分かれた。server を動かし続ける形では、SIGTERM の 4.8 秒後に、その server だけを起動し、握手と `tools/list` の後、約 2 秒で閉じた（動き続ける形には戻らなかった）。tool を呼んで起動した形では、SIGTERM の後 60 秒の間は起動せず、`/mcp` は failed だった。tool を呼ぶと起動し直すか、SIGKILL の後は、まだ確かめていない。
  - 上は、手で server を止めた回の結果。relay が自分で終わる形での確認は、まだ行っていない。
- **環境:** state dir の置き場所は、relay が host から受け取った環境の `XDG_STATE_HOME`（なければ `HOME`）で決まる（§6.1）。host によっては、決まった少数の環境変数しか渡さない（Codex と cursor-agent）ので、シェルで設定した `XDG_STATE_HOME` が relay に届かないことがある（§6.1 の注意）。

## 5.2 server 定義（各リポジトリ）

```
<repo root>/.config/mcp-repo-relay/
├── github.toml.example   # コミット: 雛形（op:// の placeholder と allowlist）
├── github.toml           # gitignore: 実際の op:// reference
├── slack.toml.example
└── slack.toml
```

- server 名（`<name>.toml` の `<name>`。host の設定の `args` にも書く）は、`[A-Za-z0-9][A-Za-z0-9_.-]{0,62}` の形にする。
- **予約名**（server 名にできない。大文字小文字は区別して比べる）: サブコマンドの名前（`ps`、`stop`、`logs`、`doctor`、`init`、`hub`、`version`、`help`）と、将来の候補（`run`、`relay`、`status`）（D65）。`mcp-repo-relay stop` は `stop` サブコマンドになるので、予約名の `.toml` を置いても relay からは使えない。

`github.toml` の例（GitHub のプリセット。注記つきの雛形 `github.toml.example` は、`mcp-repo-relay init github` が書き出す。§8）:

```toml
# mcp-repo-relay server 定義: github
# raw token は書かない。secret は op:// reference で書く。

[upstream]
kind       = "docker"
image      = "ghcr.io/github/github-mcp-server@sha256:f8ee4dedc7d5c8cb32854ab91cc92a31c55a8a5510708cf8742e9f9427588ca6" # v2.3.0（D13）
args       = ["http"]     # 絞り込みのフラグや env は付けない
port       = 8082
ready_path = "/.well-known/oauth-protected-resource"

[secrets]
# hub 起動時に一度だけ解決し、hub のメモリにのみ保持する
GITHUB_TOKEN = "op://<VAULT>/<ITEM>/<FIELD>"

[inject.headers]
# upstream へのリクエストに hub が付与するヘッダ。${secrets.X} で secret を参照
"Authorization" = "Bearer ${secrets.GITHUB_TOKEN}"
"X-MCP-Tools"   = "list_pull_requests,search_pull_requests,pull_request_read,create_pull_request,update_pull_request,issue_read,list_issues,search_issues,issue_write,add_issue_comment,add_reply_to_pull_request_comment,pull_request_review_write,add_comment_to_pending_review,actions_get,actions_list,get_job_logs"
# "X-MCP-Readonly" = "true"
# X-MCP-Toolsets は書かない（X-MCP-Tools との和集合になる。§11-1）

# [inject.env]
# upstream のプロセス（コンテナ）に渡す環境変数。secret を env で渡す必要がある upstream 用
# GITHUB_HOST = "github.example.com"

# exec の例（[upstream] だけ）
# kind    = "exec"
# command = "github-mcp-server"
# args    = ["http", "--listen-host", "127.0.0.1", "--port", "${port}"]
```

**キー**

| キー | 型 | 既定値 | 検証 |
|---|---|---|---|
| `upstream.kind` | string | 必須 | `"docker"` か `"exec"` |
| `upstream.image` | string | docker で必須 | exec では書けない。空でない。空白（Unicode の空白）を含まない。`-` で始まらない。NUL を含まない（D35） |
| `upstream.command` | string | exec で必須 | docker では書けない。空でない。`/` を含まない名前（PATH で探す）か、絶対パス。相対パスは書けない（D24）。NUL を含まない（D35） |
| `upstream.args` | string の配列 | `[]` | placeholder は `${port}` だけ使える。各要素に NUL を含まない（D35） |
| `upstream.port` | integer | docker で必須 | コンテナの中の listen port（1〜65535）。exec では書けない |
| `upstream.path` | string | `"/mcp"` | `/` で始まる。`?`、`#`、空白、制御文字を含まない。`%` を含まない（D36） |
| `upstream.ready_path` | string | なし | `path` と同じ。あれば、このパスへの `GET` が 200 を返したら ready。なければ、`path` への `GET` に HTTP の応答が返れば（ステータスを問わない）ready |
| `upstream.ready_timeout` | string（duration） | `"30s"` | 1s〜5m |
| `secrets.<NAME>` | string | - | NAME は `[A-Za-z_][A-Za-z0-9_]*`。値は `op://` か `env:` で始まる参照。どこからも参照されない secret はエラー |
| `inject.headers.<Name>` | string | - | Name は HTTP のヘッダ名として正しい形。大文字小文字を無視して重複しない。下の予約名は書けない。値の固定の部分に制御文字を含まない |
| `inject.env.<NAME>` | string | - | NAME は `[A-Za-z_][A-Za-z0-9_]*`。値に NUL を含まない。docker では `PATH`、`HOME`、`DOCKER_` で始まる名前は書けない（D24）。exec では `PATH` も書ける（子に渡す前に、空の要素と相対の要素を除く。§5.1、D38） |
| `lifecycle.idle_timeout` | string（duration） | `"30m"` | 正の値。idle の判定（§6.3）に使う。数分より短い値は勧めない（idle の後の起動し直しも、起動し直しの上限（§6.3）に数えるので、上限に当たりうる） |

- 未知のキーと table はエラー。型は厳密に見る（`"X-MCP-Readonly" = true` はエラーで、`"true"` と引用符で書くよう案内する）。
- `image`、`command`、`args` の NUL は、起動のとき（secret の解決と 1Password の承認の後）ではなく、config を読んだときに断る（D35）。
- `path` と `ready_path` には、v1 では `%` を書けない（D36）。percent-encoding が要る upstream が出てきたら、そのとき意味を決めて緩める。
- **予約名**（`[inject.headers]` に書けない。大文字小文字を無視）: `Host`、`Content-Length`、`Content-Type`、`Content-Encoding`、`Accept`、`Accept-Encoding`、`Expect`、`Last-Event-ID`、`Connection`、`Transfer-Encoding`、`Upgrade`、`TE`、`Trailer`、`Keep-Alive`、`Proxy-` で始まるもの、`Mcp-` で始まるもの、`X-Relay-Error`。クライアントか hub が決めるヘッダなので、注入と混ぜない。`Accept-Encoding` を注入すると、圧縮された応答が relay に届く。

**placeholder**

placeholder は `${secrets.<NAME>}` と `${port}` だけ。`$$` は `$` 1文字。それ以外の `${...}` と、閉じていない `${` はエラー。後ろが `{` でも `$` でもない単独の `$` は、そのままの文字。展開は1回だけで、展開した後の値をもう一度走査しない。`[secrets]` にない名前を指す placeholder はエラー。展開は hub の中の文字列置換だけで、テンプレート言語は入れない。

| 場所 | `${secrets.X}` | `${port}` |
|---|---|---|
| `inject.headers` の値 | 可 | 不可 |
| `inject.env` の値 | 可 | 可 |
| `upstream.args` | 不可（コマンドライン引数に secret を出さない。§7） | 可 |

- `${port}` は「upstream が listen すべき port」。exec では hub が選んだ port、docker では `upstream.port` の値。exec で `args` にも `[inject.env]` にも `${port}` がなければエラー（upstream に port を伝える手段がない）。
- docker では、hub が公開するコンテナの port も `upstream.port`。hub は `args` を読まない（フラグの名前を知らない）ので、`args` で upstream の port を指定するなら、`--port ${port}` のように `${port}` で書き、`upstream.port` と揃える。食い違うと、upstream は公開していない port で listen し、ready にならないまま `ready_timeout` で失敗する見込み（本物の Docker では確かめていない。[docs/dev/manual-test/](../manual-test/README.md) の #30 は、M4 では行わなかった。D101）。そのとき hub は、`upstream.port` と `ready_timeout` を確かめるよう案内する（D49）。

**そのほかの決まり**

- allowlist の方針（`merge_pull_request`、push 系、`create_release`、`actions_run_trigger`、repository / secrets 設定を除外）は、slapex の `github-op-integrated` README の「tool allowlist の方針」をそのまま引き継ぐ。プリセットの example に注記として残す。
- `kind = "exec"` の場合、hub は `127.0.0.1` の空いている port を選び、`${port}` で upstream に渡す。github-mcp-server なら `args = ["http", "--listen-host", "127.0.0.1", "--port", "${port}"]` になる（`--listen-host 127.0.0.1` は必須。省くと全インターフェイスに bind し、hub の確認に断られる）。`command` は、`/` を含まない名前（hub の PATH で探す）か絶対パスで書く。
- `kind = "exec"` の upstream は、次の規則を守る（D55、D59）: `127.0.0.1` ちょうどで listen する（`0.0.0.0`、`[::]`、`localhost` は不可）。port の共有（`SO_REUSEPORT`）を立てない（ready の後に立てることも含む）。hub が起動した process group の中で listen する（子自身か、group を出ない子孫。daemon になって group を出るものは不可）。hub は、ready のときと、upstream への接続を新しく張るたびに（張る前と張った後に）確かめる。守らない upstream は、起動のとき（終了コード 2）か運転中（終了コード 3）に断られる（§7 の「exec 方式の port」、§8）。hub は `args` を読まないので、config を読む時点では確かめられない。
- `kind = "exec"` の upstream に渡る環境変数は、hub の環境の `PATH`、`HOME`、`TMPDIR`、`USER`、`LANG` と、`[inject.env]` だけ（同じ名前は `[inject.env]` が勝つ。D27）。hub の環境は継がないので、upstream が必要とするほかの変数（proxy の設定など）は、`[inject.env]` に書く。`[inject.env]` に `PATH` を書いた場合も、空の要素と相対の要素は、子に渡す前に除かれる（§5.1、D38）。
- `kind = "docker"` の `[inject.env]` には、`PATH`、`HOME`、`DOCKER_` で始まる名前を書けない（D24）。`[inject.env]` は `docker run` のプロセスの環境に重ねて `-e NAME` で渡すので、これらの名前は docker コマンド自身の接続先や設定も変えてしまう。そのため、コンテナの `PATH` と `HOME` は config から設定できない。
- 未知のキーと、どこからも参照されない secret はエラーにする（fail-loud。打ち間違いを黙って無視しない）。
- エラーメッセージ（英語）は、問題をすべて並べる。形は `<file>: <key>: <message>`（構文エラーは `<file>:<line>: invalid TOML syntax`）。**値は出さない**（TOML parser の文言も出さない。D32）。キーの名前は出る（キーの名前は secret として扱わない。§7）。`[secrets]` の値が参照の形でないときも、値を出さずに、`op://` か `env:` の参照を書くよう案内する。
- **token は `[secrets]` の参照（`op://`、`env:`）で渡し、`[inject.headers]` や `[inject.env]` の値、`args` に直接書かない**（直接書くのは誤った使い方。§7）。
- upstream は、絞り込みの env やフラグを付けずに起動する。tool の絞り込みは `[inject.headers]` だけで行う。起動時の設定と混ぜると、tool が黙って減ったり増えたりする。GitHub プリセットでは `X-MCP-Toolsets` を注入しない（`X-MCP-Tools` との和集合になり、allowlist にない write tool が混ざる。§11-1）。

## 5.3 secret の解決

- v1 の secret provider は **1Password CLI** のみ。hub の起動時に、`op read --no-newline <ref>` を reference ごとに、名前順に直列で呼んで解決する（D23）。失敗した呼び出しが失敗した参照なので、`op` の文言を読まずに、どの参照かを特定できる。参照が1つの定義（GitHub のプリセット）では、承認ダイアログが hub の起動時に1回だけ出ることを、本物の `op` で確かめた（2026-12-23。[docs/dev/results/m4.md](../results/m4.md) の §6.4、§10.2）。参照が2つ以上のときに何回出るかは、確かめていない。
  - **切り替える条件:** 続けて読むと承認が複数回求められると分かったら（[docs/dev/manual-test/](../manual-test/README.md) の #12。M4 では行わなかった。D100）、`op inject` で一括して解決する形に切り替える。変わるのは `op` provider の中と op のモックだけ（provider は参照をまとめて受け取る）。
  - **承認より前に、直せる誤りをすべて出す。** 解決の前に全部の参照の形を確かめ、`env:` の変数が未設定か空なら、`op` を呼ぶ前に（承認ダイアログより前に）エラーにする。
  - `op` が失敗したとき（終了コードが 0 でない）は、`op` の stderr の最後の1行を、エラーとは別の行で hub のログに出す（表示専用。エラーの文言には入れない）。hub は `op` の文言で分岐しない。この行には、形の正しい `op://` の参照が出うる（参照は secret ではない。D39）。
  - **注意: `op` が失敗したときの relay の stderr と `hub.log` には、`op://` の参照（secret の値ではなく、vault と item の名前を含む）が出うる。人に見せる前に確かめる**（relay は、起動の失敗のとき、hub が自分で書いた行を `hub.log` から写す。§6.2。既定の `logs` は、この行の `detail` の欄を落とす。§8）。
  - 解決の全体の上限は 90 秒（D31）。
- テストでは、本物の `op` の代わりに **op のモック**（§14.3）を PATH の先頭に置く。これで本番と同じ `op` provider のコードをそのまま通せる。
- 補助として **`env` provider**（`env:VAR_NAME` で hub の環境変数を読む）も用意する。`op` 自体を使わない単体テストや、1Password を使わない利用者向け。
- provider は interface で抽象化しておく。将来 macOS Keychain なども足せるようにする。
