# 8. CLI 案

```
mcp-repo-relay <name> [--root <dir>] [--config <file>]
    MCP host から呼ばれる relay モード（既定）。stdio で MCP を話す。

mcp-repo-relay ps
    （M3）state home の hub のうち、動いているかもしれないもの、前の hub の残りがありうるもの、
    読めない記録のあるものを一覧表示（key / repo / server 名 / 状態 / 起動時刻 / 最終リクエスト時刻 /
    upstream / hub.log の大きさ）。

mcp-repo-relay stop [<name>] [--root <dir>]
mcp-repo-relay stop --all
    （M3）hub に /_relay/stop で止まってもらい、終わるのを見る。引数なしなら cwd の repo の全 hub。
    --all は state home の全 hub（名前や --root とは組まない）。

mcp-repo-relay logs <name> [--root <dir>] [-f] [--raw]
    （M3）hub の log のうち、hub が自分で書いた行を表示する（--raw で全部）。

mcp-repo-relay doctor [<name>]
    （M3）cwd の repo で（--root はない）、前提を診断する（git / op / docker の有無、config、upstream の command か image、
    state dir と socket パスの長さ、前の hub の残り）。hub、upstream、コンテナ、op を起動しない。
    upstream の起動試験はない（作るかは、M4 の後にあらためて決める。D116）。

mcp-repo-relay init <preset>
    （M4）cwd の repo の .config/mcp-repo-relay/ に、preset（いまは github だけ）の雛形 <preset>.toml.example を書き、
    次の手順を案内する。上書きしない。

mcp-repo-relay hub --config <file> --socket <path> [--name <n>] [--key <key>] [--lock-fd <n>] [--config-stdin --config-sha256 <hex>] [--state-dir <dir>]
    （内部用。形は変わりうる）hub を前景で動かす。SIGINT、SIGTERM、SIGHUP で止まる（D22、D43）。

mcp-repo-relay version
```

- 上のコマンドは、どれも動く（`help` も）。`init` は M4 で入った（PR #88）。
- **注意: `stop` と `logs` には、起動したときと同じ綴りの `--root` を渡す。** root の綴り（大文字と小文字も）が違うと、別の hub として扱われ、選ばれない（D110）。`ps` と `stop --all` は、root によらない。
- **`init <preset>`:** 引数は preset の名前だけ（`--root` はない）。`git rev-parse --show-toplevel` で決めた repo root の `.config/mcp-repo-relay/<preset>.toml.example` だけを書く（フォルダがなければ作る）。`<preset>.toml`、`.gitignore`、host の設定は書かず、次の手順（`<preset>.toml` に写して参照を書き換える、`.gitignore` に足す、host の設定）を stdout に出す。参照と host の設定の詳しい説明は、英語の `README.md` の節（Set up GitHub、Set up the MCP host）を案内する（このファイルでは §5.1、§5.2）。すでにあるファイルは置き換えない。
  - 終了コード: 0 は、書いたか、同じ中身のファイルがすでにある。1 は、何も変えていない誤り（コマンドラインの誤り、知らない preset、repo root が分からない、違う中身のファイルか symlink がすでにある、など）。2 は、済まなかった（書けない、途中で断った（作ったフォルダが残りうる）、案内を出せない、など）。
- **運用コマンド（`ps`、`stop`、`logs`、`doctor`。M3 で入った。PR #79、#80）** の共通の決まり:
  - 環境は、受け取った環境の PATH を補い（§5.1）、空の要素と相対の要素を除いたもの。`git` と `docker` も、この PATH で探す。
  - 見るのは、`XDG_STATE_HOME`（なければ `HOME`）で決まる state home の1つだけ（§6.1。`--all` も、その中だけ）。
  - **どれも `hub.lock`、state dir、記録を作らず、消さず、書き換えない。** hub、upstream、コンテナ、`op` を起動しない。hub にも記録にある相手にも signal を送らない（pid があるかを見る signal 0 だけを使う。D80）。`stop` が hub に頼むのは `/_relay/stop` の POST だけ。
  - `ps`、`stop`、`doctor` は、hub が生きているかを、`hub.lock` を `LOCK_NB` で試して見る（取れたら、すぐ放す）。lock が持たれていれば health を聞き、答えの形、key、pid を確かめてから使う。確かめられないものは「分からない」と出し、何もしない。`logs` は、生きているかを確かめない（log を選んで出すだけ）。
  - 対象の選び方（`stop`、`stop <name>`、`logs <name>`、`doctor`、`doctor <name>`）: 今いる repo（`stop` と `logs` は `--root`、なければ `git rev-parse --show-toplevel`。`doctor` に `--root` はない）の、記録（`meta.json`）の repo root と server 名が合う state dir と、今の config から計算した key の state dir。config を直した後の古い hub も、記録で選ぶ。今の config が読めなくても、記録で選べるものは続ける。`stop --all` は、state home の全部の state dir（repo を決めず、`--root` と名前とは組まない）。
  - 引数: `<name>` は先頭に置き、フラグはその後。フラグと引数の誤り（知らないフラグ、余った引数、`logs` の名前がない、空の `--root`、`--all` と名前か `--root`）は、stderr に `mcp-repo-relay: <command>: <問題>` と usage を出して、終了コード 1。`<name>` は relay と同じ形で、明示した空の名前（`""`）、形の違う名前、予約名は、usage を付けずに `mcp-repo-relay: <command>: "<name>" ...` の1行を出して、終了コード 1。
  - 出す値に、health の文字列（決まった値を除く）、hub や upstream が決められるバイト列、token を書きうる config の値（`[inject.*]` の値、`args`）、`internal/state` の誤りの文言を入れない。ただし、`doctor` は、解決した upstream の `command` のパス、`image` の名前、config のパスを出し、`logs --raw` は upstream の出力を含む `hub.log` をそのまま出す（既定の `logs` も、守りの壁ではない。§7 の「log」の行）。どの出力にも secret がないとは保証しない。
- **`ps`:** 引数なし。repo を決めず（`git` を実行しない）、Docker に問い合わせない。stdout に、state dir ごとに1行（欄は `KEY`、`REPO`、`SERVER`、`STATE`、`STARTED`、`LAST REQUEST`、`UPSTREAM`、`LOG`）。lock が空くか見えず、知らせることがない state dir は出さない。
  - `STATE`: `running`（lock が持たれ、health が 200 の `ok`）、`stopping`（health が 503 の `stopping` か `upstream_exited`）、`busy`（lock が持たれ、health が答えない。起動か停止の途中。idle で止まる途中の、listener が閉じて lock がまだ持たれている間が典型。止まる途中の表示は、見た時点で変わる）、`left`（lock が空くか見えず、残りがありうる）、`stopped`（lock が空くか見えず、残りの手がかりはないが、`.rejected` などの知らせがある）、`unknown`（確かめられない。下の行に理由）。
  - `REPO`（引用符つき）、`SERVER`、`STARTED` は記録（`meta.json`）から。記録がなければ `?`（health の `name` は出さない。D98）。記録の hub の pid と health の `pid` が違えば、`STARTED` と `UPSTREAM` は `?` で、記録は「別の hub の記録」として下の行に出す。`LAST REQUEST` は health の `activity.last_request`（要求がまだなければ `-`、聞けない、古い hub なら `?`）。`UPSTREAM` は `exec pid=<pid>`、`exec (pending)`、`docker "<name>"`、`-`。`LOG` は `hub.log` の大きさ（`12B`、`1.5KiB` の形。なければ `-`）。時刻は UTC の RFC 3339。
  - 行の下に、2文字下げて、残りがありうるもの（`may be left (from leftovers): ...`、`may be left (from meta.json): ...`。exec は pid があるかと見分け方の案内、docker はコンテナ名と `the container is not checked (doctor checks it)`）、落とした項目の数、`leftovers` の消し方の案内、`.rejected` があること、読めない記録を出す。
- **`stop [<name>] [--root <dir>]`、`stop --all`:** 対象の state dir ごとに、並べて行う（D96）。結果は stderr に出す。対象ごとの行は `mcp-repo-relay: stop: key <key> (server <name>): `（名前が今の config からも記録からも分からなければ `key <key>: `）で始まり、今の config の key の、既にある state dir で、記録がない、使えないときだけ、名前の後に `(no record)` などの注が付く。全体の行（今の config が読めない、誰のものか分からない state dir、対象がない）は、対象ごとの接頭辞を付けずに `mcp-repo-relay: stop: ` で始まる（誰のものか分からない state dir の行は、本文に key とパスを含む）。対象が1つもなければ `no state directory of the selection was found; nothing was sent`（今の config が読めなければ 2、ほかは 0）。
  - state dir がない、`hub.lock` のファイルがない、lock が空いているときは、どれも `not running: nobody was seen holding hub.lock` で始まる行（前の2つは、括弧で理由を添える）で 0。
  - health が `ok` なら、その state dir の socket に `POST /_relay/stop` を**1回だけ**送る。止める相手は、POST を受けた hub（202 の答えの `pid`）。その後は lock と health を見るだけで、lock が空けば `stopped: the hub pid <pid> has ended (nobody holds hub.lock)`（0）。送った時から `StopBudget` + 10 秒（既定で exec 38 秒、docker 58 秒）で見るのをやめ、`it could not be confirmed that the hub pid <pid> ended; last seen: ...; nothing more was done`（2）。強制しない。
  - 404（`/_relay/stop` を受けない hub: M2 の hub、結びつけのない hub、socket の合わない hub）は `cannot stop: on this socket the hub takes no stop request (...)`（2）。409（key が合わない）と、答えが届かない、切れた、形が違うときも 2。
  - health が 503（`stopping`、`upstream_exited`）なら送らず、その pid がなくなるのを見る。
  - **起動か停止の途中の hub**（lock が持たれ、health が答えない）: 今の config の key なら、relay と同じ予算（`StartBudget` + 5 秒。既定で exec 131 秒、docker 140 秒。`ready_timeout` が上限の 5 分なら 401 / 410 秒）まで待ち、`ok` になれば送る。待つことを1行（`hub.lock was held, and no hub answers: a hub may be starting or stopping; waiting up to 2m11s for it to answer` の形）で先に出す。そのため、`stop` が2分以上戻らないことがある。今の config の key でない（古い key、`--all`）なら待たずに 2（D85）。
  - 止まった後（と、既にある state dir で動いていなかったとき。`hub.lock` のファイルがないときも、lock が空いているときも。state dir そのものがなければ読み直さない）は、記録を読み直し、残りがありうるものを `may be left (from ...): ...` の行で知らせる（exec の pid は、あるかを signal 0 で見る。docker のコンテナは確かめず、`doctor` を案内する。終了コードは 0 のまま）。残りは消さない（D76）。
  - `stop` の後も、host の relay は次の要求で hub を起動し直しうる（§6.3 の起動し直しの条件と上限が当たる。D64）。
- **`logs <name> [--root <dir>] [-f] [--raw]`:** 相手は、今の config の key の state dir に `hub.log` があればそれ、なければ記録の repo root と server 名が合うもののうち起動時刻が新しいもの（D88）。hub が動いているかは確かめない。選んだ key と、ほかの候補の key を、stderr に1行ずつ出す（`mcp-repo-relay: logs: the log of the hub of key <key>: "<state dir>/hub.log"`、`mcp-repo-relay: logs: another hub of the server has key <key>: "<state dir>"`。どちらも、記録がない、使えないときは、後に `(no record)` などの注が付く）。今の config が読めない、今の config の key の state dir が使えないときは、その行も出し、log を出せても終了コードは 2。stdout に、既定では hub が自分で書いた行だけ（slog の行のうち `msg="upstream output"` の行を除き、`reading a secret failed` の行の `detail` の欄を落とす。`mcp-repo-relay: ` で始まる行は残し、形のない行と 1 MiB を超える行は除く）を出す。`--raw` で全部（D89）。`-f` は、増えた分を 200ms ごとに出し続け、SIGINT か SIGTERM で終わる。log が見つからなければ、選んだ state dir を並べてから `mcp-repo-relay: logs: no log of the server "<name>" was found`（2）。
- **`doctor [<name>]`:** cwd の repo（`git rev-parse --show-toplevel`。`--root` はない）について、stdout に、確かめたことを1行ずつ、`ok`、`warn`、`error` を頭に付けて出す（D79）: `git`、`docker`、`op`（`op://` の参照を使う server があるとき）が補った PATH で見つかるか。config が読めて正しいか、予約名の `.toml`。exec の `command` が見つかるか、持ち主の確認の自己試験が通るか。docker の image が手元にあるか（`docker image inspect`。pull しない）。state home と state dir の持ち主と mode（作らない）、socket のパスが収まるか（収まらなければ代わりの置き場所を作らずに確かめる）。前の hub の残り（`ps` と同じものに加えて、docker の key ごとに1回、いまの Docker に `docker ps -a --filter label=mcp-repo-relay.key=<key>` を聞き、記録のコンテナが見えるか）、`.rejected` と読めない記録、`hub.log` の大きさ。診断のための `git` と `docker` の子（1回ごとに 10 秒の予算。期限を過ぎた子は止めて回収するので、実時間はそれより少し延びうる。`docker` は、その process group に SIGKILL を送る）のほかは何も起動しない。upstream の起動試験はない（D79。M4 では作らず、作るかは後であらためて決める。D116）。
- **運用コマンドの終了コード**（D87。`init` は上の `init` の箇条）:

| 終了コード | 意味 |
|---|---|
| 0 | 頼まれたことが済んだ。残りは行で知らせる（`stop`: 止まった、動いていなかった、待つ間に終わった、止めた hub が終わり別の hub が答えている、対象がない（今の config が読めたとき）。`doctor`: `error` の行がない。`ps`: 出せた。`logs`: 出せて、今の config と、その key の state dir にも問題がない）。`--help` も 0 |
| 1 | 何かをする前の誤り（引数、repo root が分からない、state home が使えない）。何もしていない。このときは、出力を書けなくても 1 のまま |
| 2 | 済まなかった（`stop`: 終わったことを確かめられなかった、停止の要求の結果が分からない、起動の途中で止めていない、確かめられない、止まれの口のない hub、今の config が読めなかった（対象が1つもなくても）。`doctor`: `error` の行が1つ以上（config の誤りも、1 でなくここ）。`logs`: log が見つからない、開けない、読めないか書き出せない、今の config が読めない、今の config の key の state dir が使えない（古い log を出せたときも）。`ps`: `unknown` の行がある。`ps`、`doctor`、`stop` は、stdout か stderr に書けなかったときも。`logs` の stderr の行が書けなかっただけでは 2 にしない）。対象が複数なら 2 が勝つ |
- エラーメッセージは英語で統一する（公開を想定）。README の日本語版は別ファイルにしてもよい。
- **server 名（relay の `<name>`）:** 形は `[A-Za-z0-9][A-Za-z0-9_.-]{0,62}`。サブコマンドと紛れないように、`ps`、`stop`、`logs`、`doctor`、`init`、`hub`、`version`、`help`、`run`、`relay`、`status` は使えない（予約名。完全一致で比べる。D65、§5.2）。誤りは終了コード 1。
- **relay の終了コード:**

| 終了コード | 意味 |
|---|---|
| 0 | stdin が閉じた、host が stdout を閉じた、signal で止まった（signal を扱った後に届いた失敗も 0）。`--help` も 0 |
| 1 | コマンドラインの誤り、予約名、repo root が分からない、config がない・読めない・誤り、state dir が自分だけのものでない、socket のパスが収まらない、socket に別の key の hub がいる、lock を取れない（取り合いでなく、エラー）、`start-failed` を読めないか、relay が書く形でない（書けないときは、警告だけで、もとの結果を保つ）、起動し直しの判断に要る記録（`hub.log`、`respawns`）を読み書きできない、relay が hub を spawn できなかった（実行ファイル、`hub.log`、プロセスの起動の失敗など。「ready にできなかった」の 2 とは別）。**hub が ready の前に終了コード 1 で終わった**場合も 1（自分が起動した hub か、`start-failed` の記録で知った別のセッションの hub。運転中の起動し直しのときも） |
| 2 | hub を ready にできなかった（hub が ready の前に 1 以外で終わった、待つ時間を超えた、別のセッションの起動が 1 以外で失敗した。運転中の起動し直しのときも） |
| 3 | 運転中に hub か session を失い、続けられない（session を持つ upstream の hub を失った、hub が upstream の port の確認の失敗で止まった、起動し直しの上限に当たった。§6.3） |

- **relay の signal:** SIGINT、SIGTERM、SIGHUP の1回目で、穏やかに止まる（stdin を読むのをやめ、待っている要求を取り消し、session があれば `DELETE` を試みる。それを最大 1.5 秒待つ）。**2回目は、すぐに終わる**（relay には、最後まで済ませる後始末がない）。どちらも終了コード 0。relay は hub を止めない（hub の起動を待っている間も同じ）。
- **relay の stderr:** relay が書く行は、どれも `mcp-repo-relay: ` で始まる（usage を除く）。例外は、hub の起動の失敗のときに `hub.log` から写す hub の行（§6.2）。標準の `log` の出力は、中身を出さず、固定の1行に替える（D34 と同じ理由）。
- `hub` の内部用のフラグ（relay が hub を起動するときに渡す。M2 で入った。PR #49）: `--key` は key（小文字の16進、64 桁まで）、`--lock-fd` は relay から引き継ぐ `hub.lock` の fd（3〜2,147,483,647。D62）、`--config-stdin` は config を stdin から読む（D68）。`--config-stdin` と `--config-sha256`（64 桁の16進）は組で使い、片方だけは誤り（終了コード 1）。読んだ内容の SHA-256 が合わなければ、`the server definition from the relay is incomplete` を出して終了コード 1。`--config-stdin` のときも `--config` は要り、その server 定義のファイルを名指す（`--name` の既定もそこから決まる）。
- `--state-dir <dir>`（任意。M3 で入った。PR #77。D93）: `--key` の state dir（`--lock-fd` の `hub.lock` のあるフォルダ）。`--lock-fd`、空でない `--key`、`--config-stdin` と組むときだけ使える（欠ければ終了コード 1）。hub は、その state dir と結びつける前に、パスが絶対で clean で名前が `--key` であること、`--lock-fd` がその state dir の `hub.lock`（このユーザーの通常のファイル）と同じものであること、作業フォルダ（relay が repo root にする）から計算し直した key が `--key` であることを確かめ、どれかが違えば、`mcp-repo-relay: hub: --state-dir: ` で始まる固定の1行を出して、終了コード 1。記録を書かず、子（`op`、`docker`、upstream）を起動しない（それより前に、PATH を補ったことの INFO の行を書くことはある）。結びつけた hub だけが記録（§6.1）を書き（config を読めなかったときは書かない）、socket もその state dir のもの（`hub.sock` か、`socket-path` の記録の先）なら、`/_relay/stop` を受ける。記録を書くか、`/_relay/stop` を受けるかは、この state dir、lock、key、socket の結びつきだけで決まり、前景で動かしたか、relay が起動したかでは区別しない。
- `hub` サブコマンドの終了コードは次のとおり（D30）。

| 終了コード | 意味 |
|---|---|
| 0 | 取り消し（SIGINT、SIGTERM、SIGHUP、`/_relay/stop`）か idle（§6.3。D82）で止まり、後始末も済んだ。`--help` も 0 |
| 1 | 設定や前提の誤り、コマンドラインの誤り。exec で、upstream の port の持ち主の確認が働かない環境（自己試験の失敗。MCP host の sandbox など。D57）。`--state-dir` の確かめの失敗と、起動のときに記録（§6.1）を読み書きできないとき（secret を解決した後、upstream を起動する前に `meta.json` を書けなかったときを含む。M3）も 1。upstream は起動していない。ただし、子のコマンドを実行した後のこともある: docker では、1 のときに `docker image inspect` がもう実行されている場合がある（image の確かめの失敗も 1）。upstream を起動する前に `meta.json` を書けなかったときは、secret を解決する `op` も、もう実行されている場合がある。例外がごくまれに1つある: `net/http` の内部の矛盾で `log.Fatalf` が呼ばれると、後始末なしに 1 で終わる（下の注） |
| 2 | 起動の失敗（secret の解決、upstream の起動（ready のときの upstream の port の確認の失敗を含む。D56）、socket の listen）。Go の runtime による終了（panic、fatal error、SIGQUIT）も 2 になり、このときは後始末がされない（下の注、D48） |
| 3 | 運転中に upstream を失った（終わった、または upstream の port の確認が失敗して hub が止めた。D56）。後始末は済んだ |
| 4 | upstream の後始末に失敗した。プロセスかコンテナが残っているかもしれない（元の原因が何であっても 4 を優先し、元の原因はログに残す）。hub が分類できないエラーで終わった場合も 4（D47） |

- **1 以外の 0 でない終了では、upstream や socket が残っていることがある**（D48）。終了コード 2 は、起動の失敗（後始末は済んでいる）のほかに、Go の runtime による終了（後始末がされない）でも出る。番号は変えない（D30）。hub の終了を待つ側は、1 以外の 0 でない終了では、残りがありうるとして扱う（relay の扱いは、この箇条の最後。`stop` は hub の親でなく、終了コードを受け取れないので、hub が止まった後に記録を読み直し、残りがありうるものを知らせる。D76）。1 にも、ごくまれな穴がある: Go の `net/http` は、内部の矛盾（同じ接続を2回 idle の一覧に入れる）のときだけ `log.Fatalf` を呼び、`log.Fatalf` は出力先によらず終了コード 1 でプロセスを終わらせる。hub では、標準の `log` の固定の warn が1件出た直後に、後始末なしに 1 で終わる（Go のソースで確かめた。実行はしていない。1 も残りを探すかは M2 で決める。§12）。M2 で決まった（PR #52）: relay は 1 も除かず、自分が起動した hub が ready の前に終われば、終了の値（signal を含む）によらず、stale な socket の片づけを試みる（何かが答えれば残す。違うのは案内の文と relay の終了コードだけ。上の relay の表）。プロセスとコンテナには案内を出すだけで、消さない。M3 でも、プロセスとコンテナは自動では消さず、記録で知らせる（§6.2 の kill -9 の段落、§7 の「残った upstream」。D76）。
- 引数: `--config` と `--socket` は必須（空も不足として扱う）。`--name` を省くと、`--config` のファイル名から `.toml` を除いたものになる（`[A-Za-z0-9][A-Za-z0-9_.-]{0,62}`）。位置引数は断る。誤りは、`mcp-repo-relay: hub: <問題>` と usage を stderr に出して、終了コード 1。
- `hub` は stdout に何も書かない（§15）。hub が動いている間に自分で stderr に書く行は2種類: ログの行（slog の text の形。`time=… level=… msg=…`）と、`mcp-repo-relay: ` で始まるエラーの行。例外は、usage（`--help` とコマンドラインの誤りのとき）と、Go の runtime による終了のときの panic や stack の dump。エラーが複数行になる（config の誤りは1件に1行）ときは、行ごとに `mcp-repo-relay: ` を付ける。`hub.Run` が返したエラーそのものが、hub の組み立てが返すはずの型（Phase つきのエラー）でないときは、文言を出さず、固定の文言と型の名前だけを出す（D47）。
- `hub` のログは stderr に出し、既定のレベルは Info（D40）。
- **signal:** `hub` は、SIGINT、SIGTERM、SIGHUP で後始末をして止まる（D43。SIGHUP は、前景の hub の端末を閉じたときに、upstream と socket を残さないため）。2回目以降の signal は、後始末が済むまで無視する（warn をログに出す。D44）。後始末を必ず最後まで済ませるため。`/_relay/stop` の受け付けは、最初の signal と同じに扱う（同じ止まり始めの状態を共有する。先に来たほうだけが効き、その後の signal は2回目以降として warn、その後の要求は何も書かない。hub は自分に signal を送らない。D77）。後始末が固まったときの強制終了の口（watchdog）は作らない（D86。固まった hub は SIGKILL で止める。upstream が残りうる）。SIGPIPE では止まらず、死にもしない（D46。stderr の読み手がいなくなっても、書き込みが失敗するだけで、後始末は進む）。signal は `hub` サブコマンドが自分で捕まえる（D45）。
- **stderr を詰まらせない:** stderr が、読み手はいるが読まれない pipe で詰まると、hub はログを書けるまで止まり、停止も進まない（M1 では直さない。§12 の M2、M3）。M2 で入った: relay が起動した hub は、stdout と stderr を `hub.log`（ファイル）に向けるので、詰まらない（§6.2。PR #52）。前景で `hub` を直接動かすときは、いまも同じ注意が要る。
- `hub` が止まるときの、upstream の後始末の上限は、exec が `StopGrace` + 10 秒、docker が `StopGrace` + 30 秒（`StopGrace` の既定は 5 秒）。`hub` が止まるまでの待ちの予算の和（期限のない待ちを除く）は、既定で exec が約 28 秒、docker が約 48 秒（転送中のリクエストを終わらせる約 6 秒 + 後始末 + socket の接続を閉じる 2 秒 + 受け付けのループが戻るのを待つ 5 秒。D37）。全体の上限ではない: 転送中のリクエストを取り消した後に handler が戻るのを待つ所（`Drain` の最後）と、記録の書き込み（fsync）には期限がない（設計メモ [docs/dev/design/m3-lifecycle/](../design/m3-lifecycle/README.md) §4.5、§6.3）。hub を待つ側（relay、`stop`）は、これより長く待つ（`stop` は POST から 38 / 58 秒で見るのをやめる）。
