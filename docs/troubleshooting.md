# 困ったとき

症状か、表示されたメッセージから探してください。relay、hub、upstream という言葉の意味は、[仕組みのページ](architecture.md) にあります。

## まず試すこと

リポジトリの中で、次の 2 つを実行します。

```sh
mcp-repo-relay doctor
mcp-repo-relay logs github
```

- `doctor` の `error` の行が、直すところです。
- `logs` の終わりのほうに、たいてい、hub が止まった理由があります。始めに出る `key` が、調べたい hub のものかも見てください。`github` は、使っている server の名前に置き換えてください。

直した後は、MCP host で server を起動し直します。Claude Code では `/mcp` から行えます。

relay のメッセージは、MCP host の側の、MCP server のログに出ます。見方は host によって違います。relay の行は `mcp-repo-relay: ` で始まります。hub の起動に失敗したときは、hub のログの一部（`time=` で始まる行など）も出ることがあります。

**ログを人に見せる前に:** hub のログにも MCP host のログにも、[`op://` の参照や、`op` が書いた失敗の理由が出ることがあります](security.md#op-が失敗したときの表示)。参照は token の値ではありませんが、vault と item の名前が分かります。

### 症状の一覧

- つながらない
  - [1Password の承認が出ない](#1password-の承認が出ない)
  - [承認が時間切れになった、断った、参照を間違えた](#承認が時間切れになった断った参照を間違えた)
  - [`op` か `docker` が見つからない](#op-か-docker-が見つからない)
  - [MCP host が `mcp-repo-relay` を見つけられない](#mcp-host-が-mcp-repo-relay-を見つけられない)
  - [image がない、Docker が動いていない](#image-がないdocker-が動いていない)
  - [Codex で server の起動が時間切れになる](#codex-で-server-の起動が時間切れになる)
  - [設定ファイルが見つからない](#設定ファイルが見つからない)
  - [環境変数が設定されていないと言われる](#環境変数が設定されていないと言われる)
  - [upstream が時間内に使えるようにならない](#upstream-が時間内に使えるようにならない)
- つながるが、おかしい
  - [設定を変えたのに反映されない](#設定を変えたのに反映されない)
  - [`brew upgrade` の後も古い版が動く](#brew-upgrade-の後も古い版が動く)
  - [セッションごとに承認が出る、hub が別になる](#セッションごとに承認が出るhub-が別になる)
  - [起動し直しの上限に達した](#起動し直しの上限に達した)
  - [upstream のコンテナが残った](#upstream-のコンテナが残った)
  - [GitHub の操作の一部だけが断られる](#github-の操作の一部だけが断られる)
- [それでも分からないとき](#それでも分からないとき)

## つながらない

### 1Password の承認が出ない

承認が出ないのは、おかしいとは限りません。すでに動いている hub があれば、承認なしでつながります。

つながらないときは、メッセージで見分けます。

| メッセージ | 意味 |
|---|---|
| `starting the hub for "github"; 1Password may ask for approval (waiting up to 140s)` | これから hub を起動する。承認の画面が、ほかのウィンドウの後ろに隠れていないかを見る |
| `waiting for the hub for "github" that another session is starting` | ほかのセッションが起動している。承認は、そちらの分の 1 回だけ |
| どちらも出ない | 動いている hub につながったか、起動の前に止まったか。つながらないなら、`doctor` で確かめる |

`op` がまだ使えない状態なら、1Password アプリの Settings > Developer で「Integrate with 1Password CLI」を有効にします（[1Password の文書](https://developer.1password.com/docs/cli/app-integration/)）。

### 承認が時間切れになった、断った、参照を間違えた

```text
mcp-repo-relay: resolving secrets failed: secret "GITHUB_TOKEN": timed out reading "op://<VAULT>/<ITEM>/<FIELD>": context deadline exceeded
mcp-repo-relay: resolving secrets failed: secret "GITHUB_TOKEN": reading "op://<VAULT>/<ITEM>/<FIELD>" failed: exit status 1
```

1 行目は時間切れです。承認は、hub が secret を読み始めてから 90 秒以内に要ります。secret が 2 つ以上でも、全部合わせて 90 秒です。2 行目は `op` の失敗です。承認を断ったときも、参照が間違っているときも、この形になります。

**すること:** MCP host で server を起動し直し、承認します。2 行目がまた出るなら、設定ファイルの `op://` の参照を確かめます。`op` が書いた理由は、MCP host のログか、`mcp-repo-relay logs github --raw` で読めます。`reading a secret failed` の行の `detail` を見てください。

### `op` か `docker` が見つからない

```text
the 1Password CLI (op) is needed for an op:// secret and was not found in PATH
the docker command is needed for an upstream of kind docker and was not found in PATH
```

MCP host が relay に渡す `PATH` に、そのコマンドのフォルダがありません。Dock などから開いたアプリでは、ターミナルより `PATH` が短いことがあります。relay は `/opt/homebrew/bin` と `/usr/local/bin` を補いますが、ほかのフォルダは補いません。

**すること:** まず、そのコマンドが入っているかを確かめます。入っているなら、ターミナルから MCP host を起動してみます。ターミナルで実行した `doctor` は、ターミナルの `PATH` で調べます。`doctor` が `ok` でも、host からは見つからないことがあります。

### MCP host が `mcp-repo-relay` を見つけられない

上と同じ `PATH` の問題ですが、relay が起動していないので、relay のメッセージは出ません。relay が `PATH` を補うこともできません。

**すること:** ターミナルで `mcp-repo-relay version` が動くかを確かめます。動くなら、そのターミナルから MCP host を起動してみます。MCP host の設定の `command` に、絶対パスを書く方法も試せます。

### image がない、Docker が動いていない

```text
the image <image> is not present locally, or Docker is not running; to get the image, run `docker pull <image>`
```

hub は、image を自動では取ってきません。承認を求める前に、ここで止まります。

**すること:** Docker を起動します。それでも出るなら、設定ファイルの `image` を `docker pull` で取ってきます。

### Codex で server の起動が時間切れになる

Codex が server を待つのは、既定で 10 秒です。承認している間に過ぎてしまいます。

**すること:** `.codex/config.toml` の `startup_timeout_sec` を 150 にします。書き方は README の [MCP host を設定する](../README.ja.md#mcp-host-を設定する) にあります。

Codex があきらめても、hub は起動を続けます。hub が secret を読み始めてから 90 秒以内に承認し、その後で server を起動し直せば、その hub につながります。ほかの host が先にあきらめたときも同じです。

### 設定ファイルが見つからない

```text
mcp-repo-relay: read the config file "<リポジトリ>/.config/mcp-repo-relay/github.toml": does not exist
```

`github.toml` は、ふつう `.gitignore` に入れるので、新しく clone したフォルダや、新しい git worktree にはありません。

**すること:** 元のフォルダから写すか、`github.toml.example` から作ります。

次のメッセージなら、リポジトリの外で開いています。リポジトリの中で開き直してください。

```text
mcp-repo-relay: git rev-parse --show-toplevel failed (status 128); run inside a git repository or use --root
```

### 環境変数が設定されていないと言われる

```text
mcp-repo-relay: preconditions are not met: secret "GITHUB_TOKEN": the environment variable is not set or is empty
```

`env:` の参照が指す変数が、hub に届いていません。シェルで設定していても、MCP host が渡さないことがあります。Codex と `cursor-agent` は、決まった少数の変数しか渡しません。

**すること:** MCP host の設定で、その変数を server に渡します。token の値を、コミットするファイルに書かないでください。または、`op://` の参照に変えます。

### upstream が時間内に使えるようにならない

```text
starting the upstream failed: the upstream may listen on another port inside the container than upstream.port, or may need more time to start
```

このメッセージは、Docker の server のときに出ます。コンテナは起動しましたが、使えることを、時間内に確かめられませんでした。

**すること:** 設定の `port` が、コンテナの中の port と同じかを確かめます。`ready_path` を書いているなら、token なしで 200 を返すパスかを確かめます。メッセージの `last attempt` の後に、手がかりがあります。起動の遅い server なら、`ready_timeout` を延ばします。server が書いた理由は、`mcp-repo-relay logs <名前> --raw` で読めます。

## つながるが、おかしい

### 設定を変えたのに反映されない

開いたままのセッションは、起動したときの設定を使い続けます。

**すること:** `mcp-repo-relay stop github` の後に、MCP host で server を起動し直します。詳しくは [設定を変えたとき](configuration.md#設定を変えたとき) にあります。

### `brew upgrade` の後も古い版が動く

動いている hub は、終わるまで古い版のままです。

**すること:** `mcp-repo-relay stop --all` の後に、MCP host で server を起動し直します。起動の途中で止められなかった hub があれば、起動が終わってから、もう一度止めます。

### セッションごとに承認が出る、hub が別になる

`mcp-repo-relay ps` を見ます。

**同じ server で、`STATE` が `running` の行が 2 つ以上あるとき。** hub が分かれています。

- `REPO` が違うなら、フォルダが違います。git worktree も、それぞれ別のフォルダとして扱います。そのままで問題ありません。承認は、フォルダごとに要ります。
- `REPO` が同じで `KEY` が違うなら、設定ファイルの中身が違います。途中で変えたか、host ごとに別の `--config` を使っています。途中で変えたなら、`stop github` の後に、開いている host の全部で server を起動し直します。

**`running` の行が 1 つのとき。** hub が終わって、起動し直したのかもしれません。最後の要求が終わってから 30 分たつと、hub は終わります。この長さは、設定の [`idle_timeout`](configuration.md#時間の設定) で変えられます。

**シェルで `XDG_STATE_HOME` を設定しているとき。** Codex と `cursor-agent` には、この変数が届かないことがあります。すると、hub の置き場所が host ごとに分かれます。`ps` が見るのは、いまのターミナルの置き場所だけです。もう一方は、次のコマンドで見られます。

```sh
env -u XDG_STATE_HOME mcp-repo-relay ps
```

揃えるには、`XDG_STATE_HOME` の設定をやめるか、どの host にも同じ値を渡します。

### 起動し直しの上限に達した

```text
the hub for "github" reached the limit of 3 starts within 10m0s after it ended while running; the relay does not start it again
```

hub が短い間に何度も終わっています。承認が出続けないように、relay による起動し直しを、10 分に 3 回で止めています。

**すること:** `mcp-repo-relay logs github` で、終わった理由を見ます。始めに出るログのパスが、上のメッセージの続き（`see` の後）にあるパスと同じかを確かめてください。

- `the upstream exited while the hub was running` なら、server が落ちています。`--raw` を付けて、server の書いたものを読みます。
- `stopping the hub because it was idle` なら、`idle_timeout` が短すぎます。延ばしてください。

直したら、MCP host で server を起動し直します。

### upstream のコンテナが残った

hub が `kill -9` などで強制終了されたときや、後始末に失敗したときは、[コンテナが残ることがあります](security.md#強制終了の後に残るコンテナ)。`ps`、`stop`、`doctor` に `may be left` と出ます。自動では消しません。

**すること:**

1. hub が使っていた Docker につながる状態で、`mcp-repo-relay doctor` を実行します。
2. `it is the recorded container, on the current Docker` と出たら、その行にあるコンテナを `docker rm -f <コンテナの名前>` で消します。この文が出ないコンテナは、消さないでください。
3. `may be left` の行の全部を確かめて片づけ、その server を使うセッションも閉じます。その後で、`once what may be left is dealt with` を含む行の終わりにあるファイル（`leftovers`）を消すと、そのファイルの分の知らせが出なくなります。確かめられないものが 1 つでもあれば、消さないでください。

`exec` の server では、`ps` の行に、残ったプロセスの見分け方が出ます。

### GitHub の操作の一部だけが断られる

token の権限が足りないか、fine-grained の token ではできない操作です。

- Pull Request の作成が断られるときは、token に Contents: Read があるかを見ます。
- `pull_request_read` の `get_check_runs` は、403 になります。この権限は fine-grained の token では選べません。
- `update_pull_request` で Pull Request を draft に戻す操作は、断られます。

要る権限の一覧は、`github.toml.example` のコメントにあります。

## それでも分からないとき

弱点（脆弱性）を見つけたときは、公開の issue に書かず、[SECURITY.md](../SECURITY.md)（英語）の方法で、非公開で知らせてください。

それ以外は、[issue](https://github.com/kiyohara/mcp-repo-relay/issues) を立ててください。次のことがあると、調べやすくなります。

- 何をしたら、どうなったか。表示されたメッセージ
- `mcp-repo-relay version` と `mcp-repo-relay doctor` の出力
- macOS の版、Mac の種類（Apple silicon か Intel か）、MCP host の名前と版
- `docker` か `exec` か

**貼る前に、次のものを消してください。** issue は、だれでも読めます。

- token。`logs <名前> --raw` の出力は、そのまま貼らないでください
- `op://` の参照。relay のメッセージと `logs` の出力に出ることがあります
- ユーザーの名前や、リポジトリの名前が入ったフォルダのパス。`doctor` の出力にもあります
