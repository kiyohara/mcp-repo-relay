# 設定とコマンド

このページは、[README](../README.ja.md) の手順で動かした後に、設定を変えたい人と、コマンドを調べたい人のためのものです。relay、hub、upstream という言葉の意味は、[仕組みのページ](architecture.md) にあります。

設定ファイルのことは前半に、[コマンド](#コマンド) のことは後半にあります。

## 設定ファイル

設定は、リポジトリごと、server ごとに 1 つの TOML ファイルです。

```text
<リポジトリ>/.config/mcp-repo-relay/
├── github.toml.example   雛形。コミットしてよい
└── github.toml           実際の設定。.gitignore に入れる
```

- **ファイル名から `.toml` を除いたものが、server の名前です。** `github.toml` なら `github` です。MCP host の設定の `args` にも、この名前を書きます。
- 名前に使えるのは、英数字と `_`、`.`、`-` です。先頭は英数字で、長さは 63 文字までです。
- `ps`、`stop`、`logs`、`doctor`、`init`、`hub`、`version`、`help`、`run`、`relay`、`status` は、名前に使えません。

### 例: GitHub

`mcp-repo-relay init github` が書く雛形から、コメントを除いたものです。

```toml
[upstream]
kind       = "docker"
image      = "ghcr.io/github/github-mcp-server@sha256:f8ee4dedc7d5c8cb32854ab91cc92a31c55a8a5510708cf8742e9f9427588ca6" # v2.3.0
args       = ["http"]
port       = 8082
ready_path = "/.well-known/oauth-protected-resource"

[secrets]
GITHUB_TOKEN = "op://<VAULT>/<ITEM>/<FIELD>"

[inject.headers]
"Authorization" = "Bearer ${secrets.GITHUB_TOKEN}"
"X-MCP-Tools"   = "list_pull_requests,search_pull_requests,pull_request_read,create_pull_request,update_pull_request,issue_read,list_issues,search_issues,issue_write,add_issue_comment,add_reply_to_pull_request_comment,pull_request_review_write,add_comment_to_pending_review,actions_get,actions_list,get_job_logs"
```

- `[upstream]` は、本物の MCP server の起動のしかたです。
- `[secrets]` は、token のある場所です。token そのものは書きません。
- `[inject.headers]` は、hub が要求のたびに付けるヘッダです。ここで token を渡し、使う tool を選びます。

tool を減らすときは、`X-MCP-Tools` から名前を消します。読み取りだけにするときは、`"X-MCP-Readonly" = "true"` を足します。`X-MCP-Toolsets` は足さないでください。一覧にない、書き込みの tool が増えます。

token に要る権限は、雛形のコメントにあります。

## 設定の項目

`[upstream]` や `port` のような決められた名前を打ち間違えると、エラーになります。`mcp-repo-relay doctor` で見つかります。ヘッダや環境変数の名前の打ち間違いは、見つかりません。

### `[upstream]`

| 項目 | 意味 | 既定値 |
|---|---|---|
| `kind` | `"docker"`（コンテナ）か `"exec"`（ローカルのコマンド） | 必須 |
| `image` | コンテナの image。docker だけ | docker で必須 |
| `port` | コンテナの中で server が待ち受ける port。docker だけ | docker で必須 |
| `command` | 実行するコマンド。名前か絶対パス。exec だけ | exec で必須 |
| `args` | 渡す引数の配列 | なし |
| `path` | MCP の要求を送るパス。`%`、`?`、`#` は使えない（`ready_path` も同じ） | `"/mcp"` |
| `ready_path` | 起動の確認に使うパス。200 が返れば、使えると見なす | なし（`path` に何か応答があればよい） |
| `ready_timeout` | 起動を待つ時間。`"1s"` から `"5m"` まで | `"30s"` |

`kind = "docker"` の image は、自動では取ってきません。先に `docker pull` をしてください。

`kind = "exec"` には、次の決まりがあります。

- port は hub が選びます。`args` か `[inject.env]` に `${port}` を書いて、server に伝えます。
- server は、`127.0.0.1` だけで待ち受けるようにします。ほかの待ち受け方だと、hub が断ります。自分で裏に回る（daemon になる）server は使えません。
- server に渡る環境変数は、`PATH`、`HOME`、`TMPDIR`、`USER`、`LANG` と、`[inject.env]` に書いたものだけです。

github-mcp-server をローカルのコマンドで動かすなら、`[upstream]` を次のように変えます。この形は、macOS ではまだ確かめていません。

```toml
[upstream]
kind    = "exec"
command = "github-mcp-server"
args    = ["http", "--listen-host", "127.0.0.1", "--port", "${port}"]
```

### `[secrets]`

`名前 = "参照"` の形で書きます。名前に使えるのは、英数字と `_` で、数字では始められません（`[inject.env]` の名前も同じ）。参照は、次の 2 つのどちらかです。

| 参照 | 読む場所 |
|---|---|
| `op://<VAULT>/<ITEM>/<FIELD>` | 1Password。`op` コマンドで読む。`<ITEM>` と `<FIELD>` の間に section を書いてもよい |
| `env:<NAME>` | 環境変数。1Password の承認はない |

- 参照の写し方は、[1Password の文書](https://developer.1password.com/docs/cli/secret-reference-syntax/) にあります。
- 書いた secret は、`[inject.headers]` か `[inject.env]` で使います。使っていない secret があると、エラーになります。
- `env:` で読むのは、hub を起動した MCP host が渡した環境変数です。Codex と `cursor-agent` は、決まった少数の変数しか渡しません。
- `op://` の参照が 2 つ以上のときに、承認が何回出るかは、確かめていません。

### `[inject.headers]`

hub が、upstream への要求のたびに付けるヘッダです。値は文字列で書きます（`true` ではなく `"true"`）。

`Host`、`Content-Type`、`Accept` のような通信の基本のヘッダと、`Mcp-` や `Proxy-` で始まるヘッダは書けません。

### `[inject.env]`

upstream のプロセスかコンテナに渡す環境変数です。token を環境変数でしか受け取れない server のときに使います。Docker では、ここに入れた値が `docker inspect` で見えます。

Docker では、`PATH`、`HOME`、`DOCKER_` で始まる名前は書けません。

### `[lifecycle]`

| 項目 | 意味 | 既定値 |
|---|---|---|
| `idle_timeout` | 最後の要求が終わってから、hub が動き続ける時間。処理中の要求がある間は終わらない | `"30m"` |

## 値の中で使える変数

| 書き方 | 入るもの | 使える場所 |
|---|---|---|
| `${secrets.NAME}` | `[secrets]` の `NAME` の値 | `[inject.headers]`、`[inject.env]` |
| `${port}` | server が待ち受ける port | `args`、`[inject.env]` |
| `$$` | `$` の 1 文字 | 上の 3 つの場所 |

`args` では `${secrets.NAME}` を使えません。コマンドの引数は、ほかのプログラムから見えるからです。

## 時間の設定

時間は、`"90s"`、`"30m"`、`"2h"` のように、単位をつけて引用符で囲みます。日の単位（`"1d"`）は使えません。

- **`idle_timeout` を長くすると、** 承認の回数は減りますが、token がメモリに残る時間は延びます。
- **`idle_timeout` を数分より短くするのは勧めません。** hub の起動し直しは 10 分に 3 回までで、ふつうに使っていても上限に当たることがあります。
- **`ready_timeout` を延ばすと、** relay が hub を待つ時間も同じだけ延びます。Codex では `startup_timeout_sec` も延ばしてください。

変えられない時間もあります。

| 時間 | 長さ |
|---|---|
| hub が secret を読み始めてから、全部を読み終えるまで（1Password の承認を含む） | 90 秒 |
| relay が hub の起動を待つ時間（`ready_timeout` が既定のとき） | docker で 140 秒、exec で 131 秒 |

## 設定を変えたとき

設定ファイルを 1 文字でも変えると、次に起動する relay は新しい hub を使います。コメントだけの変更でも同じです。古い hub は、自動では切り替わりません。使われなくなってから `idle_timeout` が過ぎると、終わります。

すぐに切り替えるには、次の順に行います。

1. 設定を書き換え、`mcp-repo-relay doctor` で確かめます。
2. `mcp-repo-relay stop <名前>` で、古い hub を止めます。
3. 開いている MCP host で、server を起動し直します。Claude Code では `/mcp` から行えます。

3 を忘れないでください。開いたままのセッションの relay は、起動したときの設定を覚えています。次の要求が来ると、ふつう、古い設定の hub をまた起動します。

新しい hub は token を読み直すので、`op://` の参照を使っていれば、1Password の承認をもう一度求められます。

token の値だけを替えたときは、設定ファイルが同じなので、動いている hub は古い token を使い続けます。`mcp-repo-relay stop <名前>` で止めてください。`env:` の参照なら、先に、古い値で開いた MCP host を全部閉じます。hub を止めてから、新しい値で開き直します。

### `brew upgrade` をした後

動いている hub と relay は、古い版のままです。`mcp-repo-relay stop --all` で全部の hub を止めてから、MCP host で server を起動し直してください。起動の途中で止められなかった hub があれば、起動が終わってから、もう一度止めます。Homebrew での更新は、まだ試していません。

## MCP host の設定の補足

Claude Code、Codex、Cursor に書く設定は、README の [MCP host を設定する](../README.ja.md#mcp-host-を設定する) にあります。ここでは補足だけを書きます。

- server を 2 つ以上使うときは、設定ファイルも host の設定も、server の数だけ書きます。
- relay は、開いたフォルダから `git` でリポジトリを探します。別のフォルダを使わせたいときは、`args` に `"--root", "<フォルダ>"` を足します。
- 設定ファイルを別の場所に置くときは、`args` に `"--config", "<ファイル>"` を足します。server の名前は、ファイル名と違ってもかまいません。相対パスは、host が relay を起動したフォルダから数えます。`doctor` は、既定の場所の設定だけを確かめます。

## コマンド

`<名前>` は server の名前です。フラグは名前の後に書きます。`ps` と `stop --all` のほかは、リポジトリの中で実行します。

### `ps`

動いている hub と、前の hub が残したかもしれないものを、全部のリポジトリについて並べます。何もなければ、見出しの行だけが出ます。見るのは、いまのターミナルの `XDG_STATE_HOME`（絶対パスのときだけ使います）で決まる置き場所だけです。`stop --all` も同じです。

| 列 | 意味 |
|---|---|
| `KEY` | hub を見分ける文字列。リポジトリ、server の名前、設定の中身で決まる |
| `REPO`、`SERVER` | リポジトリのフォルダと、server の名前 |
| `STATE` | hub の状態（下の表） |
| `STARTED`、`LAST REQUEST` | 起動した時刻と、最後の要求の時刻。時刻は UTC |
| `UPSTREAM` | コンテナの名前か、プロセスの番号 |
| `LOG` | ログの大きさ |

| `STATE` | 意味 |
|---|---|
| `running` | 動いている |
| `busy` | 起動か停止の途中 |
| `stopping` | 止まる途中 |
| `left` | hub はいないが、upstream が残っているかもしれない |
| `stopped` | hub はいないが、知らせることがある |
| `unknown` | 確かめられない。理由が下の行に出る |

分からない欄は `?` になります。

### `stop [<名前>]`

このリポジトリの hub を止めます。名前を書くと、その server の hub だけを止めます。設定を変える前の古い hub も止まります。

| フラグ | 意味 |
|---|---|
| `--all` | 全部のリポジトリの hub を止める（置き場所が同じもの）。名前や `--root` とは一緒に使えない |
| `--root <フォルダ>` | リポジトリのフォルダを指定する |

止まると、次のように出ます。

```text
mcp-repo-relay: stop: key <key> (server github): stopped: the hub pid 12345 has ended (nobody holds hub.lock)
```

動いていなければ、`not running` で始まる文が出ます。起動の途中の hub は、いまの設定のものなら、答えるのを待ち、時間内に答えれば止めます。2 分以上かかることがあります。`--all` のときと、設定を変える前の hub は、待ちません。起動の途中で止められなかったときは、終了コードが 2 になります。起動が終わってから、もう一度実行します。

止めた後でも、開いているセッションから次の要求が来ると、ふつう、hub はまた起動します。

### `logs <名前>`

hub が自分で書いたログを表示します。hub が終わった後でも読めます。いまの設定の hub のログがあれば、それを選びます。どの hub のログかは、始めに出る `key` で分かります。

| フラグ | 意味 |
|---|---|
| `-f` | 増えた分を表示し続ける。`Ctrl-C` で終わる |
| `--raw` | upstream の出力も含めて、全部を表示する |
| `--root <フォルダ>` | リポジトリのフォルダを指定する |

ログには [`op://` の参照が出ることがあります](security.md#op-が失敗したときの表示)。token の値ではありませんが、vault と item の名前が分かります。人に見せる前に確かめてください。`--raw` には、upstream の出力も入ります。token は伏せますが、[残る場合もあります](security.md#ログ)。

### `doctor [<名前>]`

このリポジトリの server に要るものが、そろっているかを確かめます。hub も upstream も起動せず、1Password の承認も求めません。

```text
ok    git: "/usr/bin/git"
ok    docker: "/usr/local/bin/docker"
error op: not found in PATH, and an op:// secret needs it
```

行の頭の `ok` は問題なし、`warn` は注意、`error` は直すものです。その次の言葉が、何を確かめたかを表します。

| 見出し | 確かめること |
|---|---|
| `git`、`docker`、`op` | コマンドが見つかるか |
| `config` | 設定ファイルの書き方が正しいか |
| `upstream` | image が手元にあるか。exec なら、コマンドが見つかるか |
| `state home`、`state directory`、`socket` | hub のファイルの置き場所が使えるか |
| `hub of key` | hub の状態。残ったものがあれば、それも出る |
| `owner check` | exec の server を安全に使える環境か |

全部が `ok` でも、token が正しいことや、参照の先があることまでは分かりません。`doctor` は token を読まないからです。

### そのほか

- **`mcp-repo-relay <名前>`** は relay です。MCP host が起動するもので、ふだん自分では実行しません。
- **`init <preset>`** は、設定の雛形を `.config/mcp-repo-relay/` に書きます。いまある preset は `github` だけです。すでにあるファイルは書き換えません。
- **`version`** は、版を表示します。

`ps`、`stop`、`logs`、`doctor`、`init` の終了コードは、済めば 0、始める前の誤り（引数の間違いなど）なら 1、済まなければ 2 です。`doctor` は、`error` の行があると 2 になります。

うまく動かないときは、[困ったときのページ](troubleshooting.md) を見てください。
