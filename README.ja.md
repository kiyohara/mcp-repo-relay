# mcp-repo-relay

同じリポジトリで開いた複数の agent のセッションに、1 つの MCP server を共有させる道具です。server が使う secret は、1Password から一度だけ読みます。

Claude Code、Codex、Cursor などの MCP host は、ふつう、セッションごとに stdio の MCP server を起動します。server に 1Password の token が要ると、セッションのたびに承認を求められます。mcp-repo-relay を使うと、同じリポジトリのセッションは、動いている 1 つの server を共有します。1Password が承認を求めるのは、その server が起動するときで、セッションごとではありません。別のリポジトリには別の server が動き、別の token を使えます。

> **状態:** 初期の版です。最初の版は `v0.1.0` で、設定の形は `v1.0.0` までに変わることがあります。[確かめたこと](#確かめたこと)も見てください。

## しくみ

![2 つのリポジトリの構成。リポジトリごとに hub と upstream が 1 つずつあり、セッションごとに relay がある。リポジトリ A の 2 つのセッションは、1 つの hub を共有する](docs/images/overview.svg)

*黒い線は MCP のメッセージ、青い線は token の通り道。hub から upstream へは、MCP の要求に token を付けて送る。*

- **relay** は、MCP host がセッションごとに起動するものです。host からは、ふつうの stdio の MCP server に見えます。
- **hub** は、裏で動き続けるプロセスです。リポジトリと server の定義の組ごとに 1 つあり、最初の relay が起動します。hub は、secret を読み、upstream を起動し、設定したヘッダ（`Authorization` など）を要求のたびに付けます。
- **upstream** は、本物の MCP server です。Docker のコンテナか、ローカルのコマンドです。MCP を Streamable HTTP で話せる必要があります。stdio でしか話せない server は使えません。要求への応答とは別に server が送る通知は、host に届きません。

処理中の要求がなく、最後の要求が終わってから 30 分（既定）たつと、hub は upstream を止めて終わります。GitHub のプリセットでは、次の要求で新しい hub が起動し、1Password がもう一度承認を求めることがあります。

## 必要なもの

- macOS。Intel の Mac 向けのバイナリもありますが、実行したことはありません。Linux 向けもありますが、macOS ほどは確かめていません（[下](#確かめたこと)を見てください）。
- `git`。
- Docker か、ローカルのコマンドとして動かせて HTTP で話せる MCP server。GitHub のプリセットは Docker を使います。
- secret を 1Password に置くなら、1Password CLI（`op`）。secret は、環境変数から読むこともできます（`env:NAME`）。

## インストール

Homebrew で入れます。

```sh
brew install --cask kiyohara/tap/mcp-repo-relay
```

名前は、上のとおり全部書いてください。この cask は Homebrew 自身の tap にはないので、Homebrew が `Homebrew will trust and load this cask.` と表示し、確認を求めます。名前を全部書くと、信頼するのはこの cask だけで、tap の全体ではありません。バイナリには Apple の署名も公証もありません。そのままでは macOS に止められることがあるので、cask が quarantine の属性を外します。

Mac でソースからビルドすることもできます。Docker（Compose を含む）が必要で、Go は要りません。

```sh
git clone https://github.com/kiyohara/mcp-repo-relay.git
cd mcp-repo-relay
scripts/build-darwin.sh
```

できた `bin/mcp-repo-relay` を、MCP host の `PATH` にあるフォルダに置きます。

## GitHub を設定する

1. 自分のリポジトリで、GitHub のプリセットの雛形を書き出します。このプリセットは、GitHub が配っている [github-mcp-server](https://github.com/github/github-mcp-server) を Docker で動かします。使える tool は、一覧にある 16 個に絞ってあります。

   ```sh
   mcp-repo-relay init github
   ```

   中身の違う雛形がすでにあると、`init` は書き換えずに止まります。それを使うなら、先に image、コマンド、token の渡し先を確かめてください。

2. `.config/mcp-repo-relay/github.toml.example` を、同じフォルダの `github.toml` にコピーします。コピーしたほうで、仮の値を自分の token の参照に書き換えます。token そのものは、決して書かないでください。

   ```toml
   [secrets]
   GITHUB_TOKEN = "op://<VAULT>/<ITEM>/<FIELD>"
   ```

   token には、必要なリポジトリだけに絞った fine-grained personal access token を使います。要る権限と、その権限では動かない 2 つの操作は、雛形のコメントに書いてあります。

3. `.config/mcp-repo-relay/github.toml` を `.gitignore` に足します。雛形はコミットしてかまいません。
4. `github.toml` の `image` を `docker pull` します。hub は、image を自分では pull しません。
5. `mcp-repo-relay doctor` を実行します。定義、image、必要なコマンドを確かめます。server は起動せず、1Password の承認も求めません。
6. MCP host に server を足し（次の節）、リポジトリのルートで host を開きます。1Password が承認を求めたら、承認します。後から開いたセッションは同じ hub を使い、hub が動いている間は、もう承認を求められません。

## MCP host を設定する

どのファイルにも secret は書かないので、コミットできます。

Claude Code は `.mcp.json` に書きます。

```json
{
  "mcpServers": {
    "github": { "command": "mcp-repo-relay", "args": ["github"] }
  }
}
```

Cursor は `.cursor/mcp.json` に書きます。

```json
{
  "mcpServers": {
    "github": { "type": "stdio", "command": "mcp-repo-relay", "args": ["github"] }
  }
}
```

Codex は `.codex/config.toml` に書きます。

```toml
[mcp_servers.github]
command = "mcp-repo-relay"
args = ["github"]
startup_timeout_sec = 150
```

- Codex が server の起動を待つのは、既定では 10 秒だけです。relay は、既定の設定では、Docker の upstream の起動を、1 回につき最大 140 秒待ちます。承認にかかる時間も、これに含まれます。`startup_timeout_sec` をこの表に書くことは、Codex のドキュメントではまだ確かめていません。
- 承認する前に host があきらめても、hub は起動を続けます。hub が secret を読み始めてから 90 秒以内に承認し、その後で、host で server を起動し直してください（Claude Code では `/mcp`）。
- `XDG_STATE_HOME` を設定していると、host によっては、それが relay に渡らないことがあります（Codex と `cursor-agent` は、一部の変数だけを渡します）。この値が違う host どうしは、hub を共有しないことがあります。

## コマンド

| コマンド | すること |
|---|---|
| `mcp-repo-relay <name>` | relay。MCP host が実行する。`github.toml` なら、`<name>` は `github` |
| `mcp-repo-relay ps` | 動いている可能性のある hub と、前の hub が残した可能性のあるものを一覧にする |
| `mcp-repo-relay stop [<name>]` | このリポジトリの hub を止める。`--all` は、全部のリポジトリの hub を止める（`XDG_STATE_HOME` が同じもの） |
| `mcp-repo-relay logs <name>` | hub 自身のログの行を表示する。`-f` は続きを追い、`--raw` は upstream の出力も加える |
| `mcp-repo-relay doctor [<name>]` | このリポジトリの server に必要なものを確かめる。server は起動しない |
| `mcp-repo-relay init <preset>` | プリセットの雛形を書き出す。いまは `github` だけ |
| `mcp-repo-relay version` | 版を表示する |

## セキュリティ

- **1Password の token をヘッダで渡す形（GitHub のプリセットなど）では、token を持ち続けるのは hub だけで、メモリに置きます。** hub は、要求のたびに token を upstream に送ります。hub 自身が、ファイル、ログ、コマンドラインに token を書くことはありません。upstream の出力は、secret を伏せて hub のログ（`hub.log`）に書きます。ただし、形を変えた secret と、8 バイトより短い secret（複数行の secret では、短い行）は、伏せられません。`env:` や `[inject.env]` を使うときや、upstream が応答に token を入れたときは、ほかの場所にも token があります（[セキュリティのページ](docs/security.md)）。
- **Docker では、port に短いすき間ができます。** コンテナが終わると、hub が気づく少し前に、Docker が Mac の port を手放します。クラッシュのように、hub が止めたのではない形でコンテナが終わると、その間に同じ Mac の別のプログラムが port を取り、token の付いた要求を受け取ることがあります。別のユーザーのプログラムでも起こりえます。共用の Mac で Docker の upstream を使う前に、このことを考えてください。
- **エラーの出力に、`op://` の参照が出ることがあります。** `op` が失敗すると、relay のエラー出力と `hub.log` に参照が出ることがあり、vault と item の名前が分かります。secret そのものではありませんが、出力を人に見せる前に確かめてください。
- **自分のユーザーで動くプログラムは、hub に届きます。** hub を通して MCP server を使えます。
- **server の定義の変更は、よく見てください。** どの image やコマンドが自分のマシンで動くかを、この定義が決めます。
- **hub を強制終了（`kill -9`）すると、コンテナが動いたまま残ります。** 後始末に失敗したときも、残ることがあります。確かめるには、その hub が使った Docker（同じ `DOCKER_HOST` か context）で `doctor` を実行します。`doctor` がコンテナの名前を挙げて `it is the recorded container` と言ったら、同じ Docker で `docker rm -f <name>` を実行し、そのコンテナを消します。

弱点を見つけたら、公開の issue には書かず、非公開で知らせてください。方法は [SECURITY.md](SECURITY.md)（英語）にあります。

## 更新

`brew upgrade` の後に `mcp-repo-relay stop --all` を実行し、MCP host で server を起動し直してください。すでに動いている hub は、終わるまで古い版のままです。

## 確かめたこと

- 自動テストは、Linux と macOS（Apple silicon）で通っています。
- Apple silicon の Mac 1 台で、本物の Docker Desktop、1Password、GitHub API を使って確かめました。GitHub のプリセットの 16 個の tool は、雛形に書いてある 2 つの操作を除いて、どれもテスト用のリポジトリに対して動きました。Claude Code、Codex、Cursor、`cursor-agent` を順に開き、1 つの hub を通して、1 回の承認で、PR、issue、CI の結果を読めました。これは最初の release の前に、ソースからビルドしたものです。
- `v0.1.0` を、Apple silicon の Mac 1 台に Homebrew で入れ、`mcp-repo-relay version` が動きました。
- まだ確かめていないこと:
  - Homebrew で入れたバイナリを、MCP host と本物の server で使うこと
  - Homebrew での更新
  - Intel の Mac
  - Linux での Docker、1Password、GitHub API、MCP host
  - macOS で、github-mcp-server をローカルのコマンドとして動かすこと（Linux では、起動して tool の一覧を返しました）
  - サブフォルダや git worktree で host を開くこと
  - Claude Code と Cursor が、server の起動を何秒待つか
  - macOS の別のユーザーが、upstream の port を取ろうとする場合
  - Dock から起動した host の `PATH` に、Homebrew のフォルダがない場合（`op` と `docker` を探す先は、relay が補います。確かめたのは自動テストだけです）

## ほかの文書

- 図で見る仕組みなど、ほかの文書は [docs/README.md](docs/README.md) から選べます。
- このページの英語版は [README.md](README.md) です。コマンドの出力が案内する README の節は、英語版の節の名前です。
- 版ごとの変更は [CHANGELOG.md](CHANGELOG.md)（英語）にあります。
- ライセンスは [MIT](LICENSE) です。配布するバイナリに入っているソフトウェアのライセンスは、[THIRD_PARTY_LICENSES](THIRD_PARTY_LICENSES) にあります。
