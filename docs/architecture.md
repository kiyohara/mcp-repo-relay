# mcp-repo-relay の仕組み

mcp-repo-relay は、同じリポジトリで開いた複数の agent のセッションに、1 つの MCP server を共有させる道具です。token は、共有の server を起動するときに 1Password から読みます。

このページでは、その仕組みを 5 枚の図で説明します。

## 何を解決するか

Claude Code、Codex、Cursor などは、ふつう、セッションごとに MCP server を起動します。server の token を 1Password から読む形にしていると、セッションを開くたびに承認を求められます。

mcp-repo-relay を使うと、承認を求められるのは、共有の server を起動するときだけになります。

![導入の前と後の比較。前はセッションごとに承認があり、後は hub の起動のたびに 1 回になる](images/before-after.svg)

*図 1: 導入の前（上）と後（下）。青い線は token の通り道。*

「1 回」を実際に確かめたのは、設定に書いた secret が 1 つの場合です。2 つ以上のときに承認が何回出るかは、確かめていません。

## 登場するもの

| 名前 | 役割 |
|---|---|
| **MCP host** | Claude Code、Codex、Cursor など、MCP server を使う側のアプリ |
| **relay** | MCP host がセッションごとに起動する、小さな中継のプロセス |
| **hub** | 裏で動き続け、token を持ち、複数の relay の要求をまとめて受けるプロセス |
| **upstream** | 本物の MCP server。Docker のコンテナか、ローカルのコマンド |

relay と hub は、どちらも `mcp-repo-relay` という 1 つのプログラムです。

## 全体の構成

![2 つのリポジトリの構成。リポジトリごとに hub と upstream が 1 つずつあり、セッションごとに relay がある](images/overview.svg)

*図 2: 全体の構成。黒い線は MCP のメッセージ、青い線は token の通り道。hub から upstream へは、MCP の要求に token を付けて送る。*

- MCP host から見ると、relay は、ふつうの stdio の MCP server です。
- 同じリポジトリの relay は、同じ hub につながります。Claude Code と Codex のように、MCP host の種類が違っても共有できます。
- hub は、受けた要求に token を付けて upstream に送ります。MCP のメッセージの中身は書き換えません。
- リポジトリが違えば、hub も upstream も別です。リポジトリごとに、権限を絞った別の token を使えます。

upstream は、MCP を HTTP（Streamable HTTP）で話せるものに限ります。stdio でしか話せない MCP server は使えません。

### 同じ hub を使う条件

次の 3 つがすべて同じ relay は、同じ hub を使います。1 つでも違えば、別の hub になります。

| 条件 | 補足 |
|---|---|
| リポジトリのフォルダ | git worktree は、それぞれ別のフォルダとして扱う |
| server の名前 | `github` など。ふつう、設定ファイルの名前から `.toml` を除いたもの |
| 設定ファイルの中身 | 書き換えると、次に起動した relay から新しい hub になる |

hub の socket やログは、ふつう、ホームの下の `.local/state/mcp-repo-relay/` に置きます。`XDG_STATE_HOME` を設定していると、置き場所が変わります。MCP host によって置き場所が違うと、上の 3 つが同じでも、hub は共有されません。

## 最初のセッションが hub を起動する

hub を前もって起動しておく必要はありません。最初の relay が起動します。

![最初の relay が hub を起動し、hub が token を読んで upstream を起動し、relay がつながるまでの流れ](images/startup.svg)

*図 3: 起動の流れ。時間は上から下へ進む。*

1. relay は、動いている hub を探します。なければ、lock（起動する役を 1 つに決めるための印）を取り、hub を起動します。
2. hub は、1Password CLI で token を読みます。ここで承認を求められます。
3. hub は upstream を起動し、使えるようになるまで待ちます。
4. hub の準備ができると、relay がつながります。
5. 後から来た relay は、動いている hub につながるだけです。承認は要りません。

複数のセッションを同時に開いても、lock を取れる relay は 1 つだけです。ほかの relay は、hub の準備ができるのを待ちます。

起動に失敗したときは、理由を表示して止まります。hub を使わずに直接つなぐような、別の手段には切り替えません。

## token はどこにあるか

![token のある所とない所。破線の中の 1Password、hub、upstream にはあり、外の MCP host、relay、設定ファイル、ログにはない](images/token.svg)

*図 4: 1Password から読み、ヘッダで渡すときの、token のある所（破線の中）と、ない所（外）。*

- **hub** は、token をメモリにだけ持ちます。ファイル、ログ、コマンドラインには書きません。
- **upstream** には、要求のたびにヘッダで渡します。
- **relay と MCP host** には、hub は token を渡しません。
- **設定ファイル** に書くのは、1Password の中の場所を示す参照（`op://` で始まる文字列）だけです。

図と違う形になる場合もあります。

- 設定の `[inject.env]` を使うと、token は upstream の環境変数にも入ります。Docker では、`docker inspect` で見えます。
- upstream が自分で出力した token は、hub がログに書く前に伏せます。ただし、形を変えた token や、8 バイトより短い token（複数行の token では、短い行）は、伏せられずに残ることがあります。
- upstream が応答に token を入れると、MCP host まで届きます。
- token は、1Password の代わりに、環境変数から読むこともできます（`env:` で始まる参照）。このとき、1Password の承認はありません。token は、MCP host、relay、hub の環境変数にもあります。

同じユーザーで動くほかのプログラムは、token を読めなくても、hub を通して MCP server を使えます。これは防いでいません。

## hub はいつ終わるか

![hub の一生。起動、稼働、停止を経て、次のセッションか要求でまた起動する](images/lifecycle.svg)

*図 5: hub の一生。青い文字は、そのときの token の状態。*

**使われなくなったとき。** 処理中の要求がなく、最後の要求が終わってから 30 分たつと、hub は upstream を止めて終わります。この長さは設定で変えられます。hub が終わると、メモリの token もなくなります。

**自分で止めるとき。** `mcp-repo-relay stop` で止められます。

**落ちたとき。** upstream が落ちると、hub も終わります。ただし、hub が強制終了（`kill -9`）されたときや、後始末に失敗したときは、upstream が残ることがあります。残ったものは、`mcp-repo-relay doctor` で確かめられます。

ふつうは、開いたままのセッションから次の要求が来ると、relay が新しい hub を起動します。token を読み直すので、承認をもう一度求められることがあります。次の場合は、違います。

- 落ち続ける server のために承認が何度も出ないように、起動し直しは 10 分に 3 回までです。MCP host から server を起動し直したときの起動は、数えません。
- MCP のセッションを自分で管理する upstream では、relay は起動し直さずに終わります。MCP host から server を起動し直してください。GitHub の MCP server は、これに当たりません。
- ローカルのコマンドの upstream で、port の持ち主を確かめられずに止まった記録がログに残っているときも、relay は起動し直しません。
- hub が止まる途中に送った要求には、送り直さずに、エラーを返すことがあります。

## まとめ

- セッションごとの relay と、共有の hub に分けることで、server の起動と承認を 1 つにまとめます。
- token を読んで持つのは hub です。hub は、relay と MCP host に token を渡しません（upstream が応答に入れた token は届きます）。
- hub は、必要になると起動し、使われなくなると終わります。
