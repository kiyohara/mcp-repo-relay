# セキュリティ

mcp-repo-relay は、あなたの token を読み、MCP server に渡します。このページは、token を預けてよいかを判断するためのものです。守るものと、守らないものの両方を書きます。

relay、hub、upstream という言葉の意味と、token の通り道の図は、[仕組みのページ](architecture.md#token-はどこにあるか)にあります。

## 要点

**守るもの**

- token の値を、設定ファイル、コマンドライン、ログ、relay、MCP host に出しません。そうならない場合もあります（次の節）。
- 同じ Mac の別のユーザーは、hub につなげません。

**守らないもの**

- 同じユーザーで動くほかのプログラムは、hub を通して MCP server を使えます。
- Docker の upstream では、コンテナが落ちた直後に、token が別のプログラムに渡ることがあります。**共用の Mac では、相手が別のユーザーのこともあります。**
- 配布しているバイナリに、Apple の署名はありません。

## token の値を出さない場所と、その限界

### 設定ファイル

`[secrets]` に書けるのは、`op://` か `env:` で始まる参照だけです。ほかの形は、エラーになります。

限界: `[inject.headers]` と `[inject.env]` の値や、`args` に token を直接書いても、エラーになりません。ほかの文字列と見分けられないためです。直接書いた token は、ログでも伏せられません。token は、必ず `[secrets]` の参照で渡してください。

### コマンドライン

`args` では、`[secrets]` の値を使えません。使おうとすると、エラーになります。Docker に環境変数を渡すときも、コマンドラインに書くのは名前だけです。

限界: キーの名前は、secret として扱いません。エラーやコマンドラインに出ることがあるので、名前に token を書かないでください。

### ログ

hub は、要求と応答の本文も、ヘッダの値も、ログに書きません。

upstream が自分で出力した文字は、ログに入ります。hub は、その中の token を伏せてから書きます。

限界: 伏せられるのは、`[secrets]` から読んだ値と、まったく同じ文字の並びだけです。次のものは残ります。

- upstream が形を変えて出力した token（base64 にしたものなど）
- 8 バイトより短い値（複数行の値では、短い行）

ログのファイル（`hub.log`）を人に渡す前に、中身を確かめてください。`mcp-repo-relay logs <名前>` は、ふつう、hub が自分で書いた行だけを出します。`--raw` を付けると、upstream の出力も出ます。

### relay と MCP host

hub は、relay に token を渡しません。

限界は 2 つあります。

- hub は、upstream の応答を、そのまま返します。upstream が応答に token を入れると、MCP host まで届きます。
- `env:` の参照を使うと、token は、もともと環境変数にあります。その変数は、MCP host から relay を通って、hub に渡ります。

## 誰から守るか

| 相手 | 守るか |
|---|---|
| 同じ Mac の別のユーザー | hub への接続と、ログの読み書きからは守る。Docker の port の隙間と、`[inject.env]` で渡した token は別（次の節） |
| 同じユーザーで動くほかのプログラム | 守らない |
| Mac の管理者（root） | 守らない |
| 設定ファイルを書き換えられる人 | 守らない |

**別のユーザー。** hub の socket とログは、自分だけが読み書きできる権限で作ります。置き場所のフォルダも、自分だけが入れます。relay と hub は、フォルダの持ち主と権限を確かめます。違っていれば、自動で直さずに、エラーで止まります。

**同じユーザーのプログラム。** hub の socket につなげるので、設定で許した tool を使えます。hub を止めることもできます。あなたの token で何ができるかを決めるのは、token の権限と、tool の一覧です。

**設定ファイルを書き換えられる人。** 設定ファイルは、どの image やコマンドを動かすかを決めます。書き換えられると、あなたの Mac で、別のプログラムが動きます。リポジトリに置いた雛形の変更は、コードと同じようにレビューしてください。

## 知っておく危険

### Docker のコンテナが落ちたときの port

hub は、Mac の中だけで開いた port（`127.0.0.1`）を通して、コンテナに要求を送ります。要求のヘッダには、token が入っています。別のマシンの Docker（`DOCKER_HOST` や context で選んだもの）を使っても、hub がつなぐのは、この Mac の `127.0.0.1` です。そのときの動きは、確かめていません。

コンテナが終わると、Docker は、その port を手放します。hub がコンテナの終わりに気づくのは、その少し後です。Docker Desktop で 15 回測ると、15 回とも、port が先に空きました。port が空いてから、`docker run` の終わりが見えるまでの差は、およそ 20〜45 ミリ秒でした。これは、危険な時間の長さや上限ではありません。

この間に次の 2 つが重なると、**token が、そのプログラムに届くことがあります。**

1. 同じ Mac の別のプログラムが、空いた port を取る。
2. そこに、MCP host からの新しい要求が来る。

別のユーザーのプログラムが相手でも、起こりえます。

- 起きるのは、コンテナが落ちたときなど、hub の指示でなく終わったときです。hub は、自分でコンテナを止めるときは、先に要求を送るのをやめます。
- 起動のときは、この隙間はありませんでした（Docker Desktop で確かめました）。Docker が、先に port を押さえているためです。
- 1 人で使う Mac では、重なりにくいと考えています。それでも、**この隙間は閉じていません。**

できること:

- 共用の Mac で Docker の upstream を使うかどうかは、この危険を踏まえて決めてください。
- token の権限を絞る（下の節）。届いてしまったときの被害が小さくなります。
- upstream を、Docker でなく、ローカルのコマンドとして動かす（`kind = "exec"`）。この方式では、hub が、つなぐたびに port の持ち主を確かめ、隙間を閉じます。ただし、MCP server のプログラムを Mac に入れる必要があります。GitHub の MCP server を、macOS でこの方式で動かすことは、確かめていません。

### `op` が失敗したときの表示

1Password CLI（`op`）が失敗すると、relay のエラー出力と `hub.log` に、`op://` の参照と、`op` が書いた失敗の理由が出ることがあります。参照は token の値ではありませんが、vault と item の名前が分かります。画面やログを人に見せる前に、確かめてください。

### `[inject.env]` で渡した token

ふつう、token は、要求のヘッダで渡します。このとき、upstream の環境変数に token はありません。

環境変数でしか token を受け取れない server のために、[`[inject.env]`](configuration.md#injectenv) があります。使うと、次のことが変わります。

- Docker を操作できる人は、`docker inspect` で token を見られます。
- upstream が、自分で token を持ちます。upstream の port に直接届いた要求にも、その token で答えることがあります。

ヘッダで渡せる server なら、`[inject.headers]` を使ってください。

### 強制終了の後に残るコンテナ

hub が強制終了（`kill -9`）されたときや、後始末に失敗したときは、upstream が残ることがあります。`[inject.env]` を使っていれば、残った upstream は token も持っています。

mcp-repo-relay は、残ったものを自動では消しません。`mcp-repo-relay doctor` で確かめ、自分で片づけてください。手順は、[困ったときのページ](troubleshooting.md#upstream-のコンテナが残った)にあります。

### token がメモリに残る時間

hub は、動いている間、token をメモリに持ち続けます。最後の要求が終わってから [30 分（既定）](configuration.md#時間の設定)たつと終わりますが、処理中の要求がある間は終わりません。30 分は、token を持つ時間の上限ではありません。

すぐに捨てたいときは、`mcp-repo-relay stop` を使います。開いたままのセッションから次の要求が来ると、ふつう、新しい hub が起動し、token を読み直します。

## token の権限を絞る

隙間を全部は閉じられないので、token にできることを、先に減らしておくのが大切です。

### GitHub の token

fine-grained personal access token を使い、使うリポジトリだけを選んでください。GitHub の雛形が前提にしている権限は、次のとおりです。

| 権限 | 強さ |
|---|---|
| Metadata | Read（必須） |
| Issues | Read and write |
| Pull requests | Read and write |
| Actions | Read |
| Commit statuses | Read |
| Contents | Read |

次の権限は、付けないでください。

- Contents の write と、Actions の write
- Administration、Secrets、Workflows

Contents の Read は、PR を作るために入れています。これがないと、private のリポジトリで PR の作成が断られました。その代わり、token は、リポジトリのファイルを読めます。

この権限では、次の 2 つの操作が通りません。

- PR の check の一覧を読む（`pull_request_read` の `get_check_runs`）。CI の結果は、ほかの tool で読めます。
- PR を draft に変える（`update_pull_request`）。

### 使える tool を絞る

GitHub の雛形は、使える tool を 16 個に絞っています。PR の merge、ファイルの push、release の作成、workflow の起動、リポジトリの設定の変更は、わざと外しています。読むだけなら、雛形にある `X-MCP-Readonly` の行も有効にできます。

hub は、MCP host の側から、この絞り込みのヘッダを上書きさせません。

ただし、これは hub を通した使い方の制限です。token そのものが別の人に渡ると、効きません。最後に効くのは、token の権限です。

## 配布しているバイナリ

- **Apple の署名と公証はありません。** Homebrew で入れると、cask が、quarantine の属性（macOS が、ダウンロードしたものに付ける印）を外します。外さないと、macOS が実行を止めることがあるためです。これは、macOS の守りを 1 つ避けることになります。避けたくなければ、[README](../README.ja.md#インストール) の手順で、ソースからビルドしてください。
- **公開した版は、後から差し替えられません。** GitHub の immutable releases を有効にしています。直すときは、新しい番号の版を出します。
- **SHA-256 の一覧があります。** [release のページ](https://github.com/kiyohara/mcp-repo-relay/releases)の `checksums.txt` で終わるファイルです。
- **GitHub の release の証明が付いています。** GitHub CLI で確かめられます。

  ```sh
  gh release verify v0.1.0 --repo kiyohara/mcp-repo-relay
  ```

  このコマンドは、手元のファイルを見ません。手元のファイルは、`shasum -a 256 <ファイル>` の結果を、SHA-256 の一覧と比べてください。

SHA-256 と release の証明で分かるのは、公開したときのファイルと同じことだけです。どのソースから、どうビルドしたかの証明は、まだ付けていません。

## 確かめていないこと

次のことは、まだ確かめていません。

- 別の macOS ユーザーが、upstream の port を狙ったときの動き。
- Linux の Docker での、port の隙間。測ったのは、macOS の Docker Desktop だけです。
- 本物の GitHub の MCP server のコンテナでの、port の隙間。測ったのは、別の image のコンテナです。
- Homebrew で入れたバイナリで、本物の MCP server を動かすこと。
- Intel の Mac での実行。

ほかに確かめたことと、確かめていないことは、[README](../README.ja.md#確かめたこと) にあります。

## 弱点を見つけたとき

公開の issue には書かず、GitHub の「Report a vulnerability」（リポジトリの Security のタブ）から、非公開で知らせてください。

書いてほしいことは、[SECURITY.md](../SECURITY.md)（英語）にあります。本物の token と `op://` の参照は、貼らないでください。
