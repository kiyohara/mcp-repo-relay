# 手動で確かめる項目

自動テストでは確かめられないことの手順書（README §12 の M4、§15）。確かめたら、結果の欄を埋め、必要なら代役や README を直す。

**本物の `op` を呼ぶ手順は、ユーザーの確認を得てから、ユーザーが在席しているときに行う（CLAUDE.md）。** 承認ダイアログが出る。

**M4 の立ち会いの回（S1、S2、S3）は、§7 から始める。** §7 が、回ごとに、前提、行うこと（順に）、ユーザーが承認するもの、記録するもの、失敗したときの戻し方を並べ、この手順書の各番号の行と、§8（E2E の `scripts/manual/e2e/run.sh`）、§9（slapex での試し）を指す。回の手順を実行するのは、ユーザー本人だけ（設計メモ [design/m4-github-e2e.md](design/m4-github-e2e.md) の §11、J2）。エージェント（オーケストレーターとワーカー）は、実行しない。

M4 の手順の行の頭には、本物に触れるものに、次の印を付ける（2026-12-16 に足した。前からある太字の注意は、そのまま）。

- **【本物の op】** 本物の 1Password CLI を呼ぶ（承認のダイアログが出うる）。
- **【E2E への write】** E2E リポジトリ（`kiyohara/mcp-repo-relay-e2e`）に書く（issue と PR を作って閉じる、ラベルを付ける）。
- **【本物のコンテナ】** `dev` 以外のコンテナを動かす（`golang:1.26.11`、github-mcp-server の image）。
- **【外向きを止めない】** 本物の github-mcp-server の image を、外向きの通信を止めずに動かす。`CLAUDE.md` の「立ち会いの回の例外」の、手順書が「そうすると明記した項目」は、この印のある行だけ。行うのはユーザー本人だけで、送る token は E2E 用の PAT（1Password の参照）だけ（ダミーの token は送らない）。**決まっているのは、S1 の E2E（§8）、#29〜#31、#57、#58 と、S3 の #59 だけ**（設計メモの J1）。#45、#46 の案 (a)（§5）と、§9 の試しにも、この印があるが、どちらも**ユーザーの決定の後に限る。決定の前は行わない。**
- **【MCP host】** MCP host（Claude Code、Codex、Cursor、cursor-agent）を、ユーザーが起動する。

まだ決まっていないことで、回の前にユーザーが選ぶものには **【ユーザーが決める】** を付け、案を並べたままにする（2026-12-16。オーケストレーターが聞く）。

MCP host（Claude Code、Codex、Cursor）が stdio の MCP server をどう起動し、最初に何を送るか（プロトコルバージョン、cwd など）を確かめる手順は、別の手順書 [host-protocol-probe.md](host-protocol-probe.md) にある（`server/discover` を扱う PR（stdio の中継）の前に行う。README §10 の D14、D54）。そのうち最小限の回と続きの回は、`scripts/manual/host-probe/run.sh` で1歩ずつ進められる（手順書の §1.3）。最小限の回と続きの回は 2026-12-06 に行い、結果は手順書の §6 と README の D14 にある（フラグの回と全部の回は、まだ）。

## 1. op のモックが想定した挙動を、本物の `op` と照合する

op のモック（[test-doubles.md](test-doubles.md) の §1）は、本物の `op` の出力形式、メッセージ、終了コードを想定で作ってある。hub の `op` provider とそのテストは、この想定に乗っている。本物と違っていたら、スクリプト（`internal/testutil/opmock/testdata/bin/op`）、定数（`opmock.Msg*`）、テスト、test-doubles.md の §1.3 を直す。

**この節は、S1 で行う（§7.2 の 3）。この節の行は、どれも【本物の op】。** 実測の欄に本物の文を写すときは、文をそのまま写して参照を伏せるのでなく、文の形（`[ERROR] YYYY/MM/DD HH:MM:SS <メッセージ>`）とメッセージの決まった部分の型を読み取り、placeholder（`op://<vault>/<item>/<field>`、`<vault>`）を入れた例の文を作って書く（設計メモ §5.2）。照合用の項目の vault と item の名前も、実測の欄、PR、コメントに書かない（下の例の名前は、例のまま）。

### 準備

- 値を見られても困らない、照合用の項目を 1Password に作る（例: vault `Private`、item `mcp-repo-relay-mock-check`）。**欄（field）は2つ:** `token`（値 `github_pat_dummy`）と、#12 で使う `token2`（値 `github_pat_dummy2`）。本物の PAT の項目は使わない。以下では、その参照を `$REF` と `$REF2` と書く。
- 端末を1つ決め、次を貼る（参照は、自分の項目のものに替える）。**`export` しない**（この節の後に起動するほかのプロセスに、参照を引き継がせないため。子に渡す所では、その1つのコマンドにだけ渡す）。

  ```sh
  setopt INTERACTIVE_COMMENTS
  REF='op://Private/mcp-repo-relay-mock-check/token'
  REF2='op://Private/mcp-repo-relay-mock-check/token2'
  OC=$(mktemp -d /tmp/mrr-op.XXXXXX) && echo "OC=$OC"
  ```

  `OC` は、この節の出力を受ける、新しい、自分だけのフォルダ（`mktemp -d` は 0700 で作る。決まった名前のファイルを `/tmp` に置かない）。`OC=...` が出なければ止める。
- 版を記録する: `op --version`。モックの想定は 2.42.0 の時点のもの（実測ではない）。
- 出力の取り方（値を画面に出さない。stderr と終了コードだけを見る）:

  ```sh
  op read "$REF" >"$OC/out" 2>"$OC/err"; echo "exit=$?"
  cat "$OC/err"                   # メッセージ
  tail -c 1 "$OC/out" | xxd -p    # 末尾の1バイト（改行なら 0a）
  wc -c <"$OC/out"                # stdout のバイト数（失敗時は 0 のはず）
  rm -f "$OC/out" "$OC/err"
  ```

- `cat "$OC/err"` の行には、参照（vault と item の名前）が入りうる。自分で読んで、下の表に、文の型だけを書く（渡してよいのは、型と終了コードだけ）。
- **この節が終わったら（途中でやめたときも）:** `rm -rf "${OC:?}"` と `unset REF REF2 OC`。

### 照合する項目

| # | 場面 | 再現の手順 | モックの想定 | 実測（版、日付） |
|---|---|---|---|---|
| 1 | 成功 | `op read "$REF"` を承認する | stdout は値と改行。stderr は空。終了コード 0 | |
| 2 | 改行なし | `op read -n "$REF"`、`op read --no-newline "$REF"` | stdout は値だけ（末尾が `0a` でない） | |
| 3 | 版の表示 | `op --version` | 版の番号だけの1行（例: `2.42.0`） | |
| 4 | 失敗時の形式 | 5〜9 のどれか | stdout は空。stderr は `[ERROR] YYYY/MM/DD HH:MM:SS <メッセージ>` の1行。終了コード 1 | |
| 5 | 承認を拒否（`denied`） | `op read "$REF"` のダイアログを閉じる（キャンセルする） | `authorization prompt dismissed, please try again`、終了コード 1 | |
| 6 | 承認が時間切れ（`timeout`） | `op read "$REF"` のダイアログを放置する。時間切れまでの秒数も記録する | `authorization timeout`、終了コード 1 | |
| 7 | 存在しない項目（`not_found`） | `op read "op://Private/no-such-item-xyz/token"` | `could not read secret 'op://Private/no-such-item-xyz/token': "no-such-item-xyz" isn't an item in the "Private" vault`、終了コード 1 | |
| 8 | 存在しない vault、存在しない field | `op read "op://NoSuchVaultXyz/item/token"`、`op read "op://Private/mcp-repo-relay-mock-check/no-such-field"` | モックは 7 と同じ形のメッセージしか出さない。本物の文言を記録し、hub が読み分ける必要があるかを決める | |
| 9 | アプリが lock されている、届かない（`locked`） | (a) 1Password アプリを lock して `op read "$REF"`（unlock を求められたら閉じる）。(b) アプリを終了して実行。(c) 設定の「1Password CLI と連携」を切って実行（確認後に戻す） | `connecting to desktop app: read: connection reset, make sure the CLI is correctly installed and Settings > Developer > Integrate with 1Password CLI is enabled in the 1Password app`、終了コード 1。**根拠が弱い想定。** (a)〜(c) で文言が違うはずなので、それぞれ記録する | |
| 10 | 参照の形式が不正 | `op read "Private/item/token"`、`op read "op://Private/item"` | `could not read secret '<参照>': invalid secret reference '<参照>': secret references should match op://<vault>/<item>[/<section>]/<field>`、終了コード 1。承認ダイアログは出ない | |
| 10a | 雛形の placeholder の参照（2026-12-16 に足した。設計メモ §15、J11 の (b)） | `op read 'op://<VAULT>/<ITEM>/<FIELD>'`（`init github` が書く雛形の文字列をそのまま。単引用符で囲む）。上の「出力の取り方」の形で実行し、**承認のダイアログが、断られる前に出たか**を書き留める | モックは何も想定していない。ダイアログが出ずに断られるなら、J11 の (b) は (i)（そのまま）。ダイアログが出てから断られるなら (iv)（hub が、雛形と完全に同じ文字列の参照だけを、`op` を呼ぶ前に断る）が候補になる。決めるのはユーザー | |
| 11 | 承認待ちの間に kill | `op read "$REF" >"$OC/out" 2>"$OC/err" &` を打ち、続けて `OPID=$!; echo "OPID=$OPID"`（自分が起動した子の PID を控える）。ダイアログが出ている間に、`ps -p "$OPID" -o pid=,comm=` が `op` の行を出すことを見てから、`kill -TERM "$OPID"`、`wait "$OPID"; echo "exit=$?"`。別の回で、`-KILL` で同じことをする。**控えた PID だけに送る**（`pkill op` などの、名前で選ぶ形を使わない。1Password のほかの `op` を止めうる） | モックはシグナルで終わる（終了コードではなく、シグナルによる終了）。本物では、ダイアログが残るか、次の `op read` に影響するかも記録する | |
| 12 | 複数の参照を続けて読む | 別々の参照（`$REF` と `$REF2`）で `op read` を2回続けて実行する。同じシェルから: `op read "$REF" >/dev/null; op read "$REF2" >/dev/null`。次に、別々のプロセスから: `REF="$REF" sh -c 'op read "$REF" >/dev/null; echo "exit=$?"'` と `REF2="$REF2" sh -c 'op read "$REF2" >/dev/null; echo "exit=$?"'` | モックは何も想定していない。承認が何回求められるかを記録する。hub は `op read` を参照ごとに呼ぶ（README §10 の D23）。これは `op inject` に切り替える条件の確認で（README §5.3）、承認が複数回求められたら、`op inject` で一括して解決する形に切り替える | |

5、6、9 は、先に bizdate の README のトラブルシュート表（README §11-4 と §15 が参照先に挙げている）と突き合わせる。

### モックでは再現できないこと（README §11-4）

| # | 確かめること | 手順 | 実測 |
|---|---|---|---|
| 13 | TTY のない常駐プロセスから `op read` を呼んだときに、承認ダイアログが出るか | hub（M1 以降）を detach して起動する。hub がまだなければ、`REF="$REF" OC="$OC" nohup sh -c 'op read "$REF" >/dev/null 2>"$OC/err"; echo "exit=$?" >>"$OC/err"' </dev/null >/dev/null 2>&1 &` で代用する | |
| 14 | 承認した後、同じ hub からの2回目の `op read` で承認が求められないか。別の hub からではどうか | 13 に続けて実行する | |
| 15 | `op` が成功したとき（終了コード 0）、自分の process group に補助のプロセスを残すか | hub（または 13 の代用の形）から `op read "$REF"` を承認し、`op` が終わった直後に、その process group の残りを、pgid の列で絞って見る（`ps -axo pid,pgid,stat,comm \| awk -v g=<pgid> '$2 == g'`。引数の列は出さない）。hub は、成功の経路では group を kill しない（README §12 の M4）。残る場合は、hub が出力の読み取りを待つ時間（`KillGrace` + 1 秒）で戻るか、その時間を縮められるかも記録する | |
| 16 | TTY のない hub から呼んだ `op` が、`/dev/tty` を開こうとして SIGTTIN で止まらないか | 13 と同じ形で起動する。hub は `op` を背景の process group で、stdin を `/dev/null` にして起動する。承認を待つ間に `op` の状態（`ps -o stat`。`T` なら止まっている）を見る。止まると、hub には secret の解決の時間切れに見える | |

M2 の後（2026-12-07）: relay が hub を `setsid` で切り離して起動する（新しい session の leader で、制御端末を持たない。README §6.2）ようになったので、13 と 16 は、relay が起動した hub で行う（下の §5 の #45 の形で relay を起動すると、hub はこの形で起動される。README §11-4）。`nohup` の代用の形は、hub がなかったときのためのもの。

**M4（2026-12-16。設計メモ §5.1、§15）: 13〜16 の行う場所を、次のとおりにする。** 上の表の手順は、元の文として残す。

- **#13 と #16 は、S1 の「最初の全体の run」で見る**（§7.2 の 5、§8.3 の 3。`scripts/manual/e2e/run.sh` の relay A が、hub を切り離して起動する。その前の「最初の本物の run」（`--shapes-only`。§7.2 の 4）でもダイアログは出るが、そこでは見なくてよい）。【本物の op】【E2E への write】【本物のコンテナ】【外向きを止めない】
  - #13: 端末に `approve the 1Password prompt now` の行が出た後に、承認のダイアログが出れば合格（承認すると run が先へ進む）。出ないまま run が止まったら、端末の最後の行を写さずに、「ダイアログが出なかった」と、止まるまでのおよその秒数を書き留める。
  - #16: ダイアログが出ている間に（承認する前に）、2つ目の端末で次を実行する。`op` の行のうち、PPID が `mcp-repo-relay` の行（hub）の PID のものを見て、その STAT に `T` がなければ合格（`T` なら止まっている）。`comm` の列は実行ファイルのパスだけで、引数（参照）は出ない。`op` の行が見つからなければ、そう書き留める（hub がもう `op` を終えた、など）。

    ```sh
    ps -axo pid,ppid,pgid,stat,comm | awk 'NR == 1 || $5 ~ /(^|\/)(op|mcp-repo-relay)$/'
    ```

- **#14 と #15 は、端末で、13 の代用の形（`nohup`）で行う**（S1 の §1 の続き）。E2E の relay B と C は、relay A の hub を使い回して `op` を呼ばないので、#14 の代わりにならない。【本物の op】
  - 照合用の `$REF` と、`$OC`（上の「準備」）を使う。子の `sh` には、行の頭の `REF="$REF" OC="$OC"` で、このコマンドにだけ渡す（`export` しない。端末のほかの子には届かない）。
  - 次のブロックを貼る。1つの切り離したプロセスが、`op read` を2回続けて行い（#14 の「同じ hub から2回目」の代わり）、その後 60 秒、group を残す（#15 を見るため）。`G` が、その group の id。

    ```sh
    REF="$REF" OC="$OC" nohup sh -c 'op read "$REF" >/dev/null 2>"$OC/err"; echo "exit1=$?" >>"$OC/err"; op read "$REF" >/dev/null 2>>"$OC/err"; echo "exit2=$?" >>"$OC/err"; sleep 60' </dev/null >/dev/null 2>&1 &
    G=$!
    ```

  - 1回目のダイアログを承認する。2回目の `op read` でダイアログが出たかを書き留める（#14。出ない見込み【推測】。出たら、何回出たか）。`cat "$OC/err"` に `exit1=0` と `exit2=0` が出たら、60 秒が過ぎる前に、`ps -axo pid,pgid,stat,comm | awk -v g="$G" 'NR == 1 || $2 == g'` を実行する（#15）。`sh` と `sleep` のほかに行があれば、`op` が補助のプロセスを残した（その行の `comm` と STAT を書き留める）。
  - #14 の後半（別の hub から）: 上のブロックをもう一度貼り、ダイアログが出るかを書き留める。
  - 終わったら、60 秒の `sleep` が終わるのを待ち（`ps -p "$G" -o pid=` が何も出さない）、「準備」の終わりの片づけ（`rm -rf "${OC:?}"` と `unset REF REF2 OC`）を打つ。

## 2. 偽の `docker` コマンドが想定した挙動を、本物の Docker と照合する

偽の `docker` コマンド（[test-doubles.md](test-doubles.md) の §6）は、設計メモ（[design/m1-hub.md](design/m1-hub.md) の §5.3）とそのレビューで測った Docker の挙動に合わせてあり、測っていない点は推測で作ってある。本物の Docker を hub 経由で動かすのは M4。違っていたら、偽物、テスト、test-doubles.md の §6.5 を直す。

- 使う image は、合意済みのもの（`golang:1.26.11`、github-mcp-server v2.3.0 の digest 指定の image）だけにし、`--pull never` を付ける。
- #17〜#28 で github-mcp-server の image に何かを送るときは、外向きの通信を止め、`github_pat_dummy` で始まるダミーの token だけを送る（test-doubles.md の §2.3、§3）。`-p` が要る形は、同じ CLI の挙動を `golang:1.26.11` で見る形に替え、替えられなければ「未実施」と理由を書く（設計メモ §4.4）。#29〜#31 は、下の「hub から本物の Docker を動かす項目」の箇条のとおり（J1 の決定で、E2E 用の PAT に替えた）。
- **#17〜#28 は、S2 で行う（§7.3）。** 【本物のコンテナ】。実行するのはユーザー（J1 の 1c の (i)、J2）。
- **消してよいのは、自分がいま作ったと、ID で分かるコンテナだけ。** 名前や、名前の前置きは、持ち主の証拠にならない（同じ名前のコンテナが、前からありうる）。表の手順の `<n>` には、下の `S2N` に項目の番号を付けた名前（`"$S2N-18"` など）を使い、`docker run` には必ず `--cidfile "$S2/18.cid"` の形を足す（作れたときだけ、完全な ID がそのファイルに入る。ファイルがもうあると、`docker run` は断る。やり直すときは、`s2rm 18` で片づけてから、名前と番号を `18b` のように変える）。**`docker run` が失敗したら（`.cid` のファイルがない、または空）、そこで止まり、その項目の続きを行わない**（#22 のように、失敗そのものを見る項目を除く）。`docker stop`、`docker kill`、`docker rm -f` の相手が「いない名前」の項目は、`"$S2N-none"` を使い、先に `docker ps -a --filter "name=$S2N-none"` が何も出さないことを見る。

  S2 の最初に、リポジトリのフォルダで1回だけ打つ（別の端末では、出た値を `S2=`、`S2N=` に入れてから、関数だけを貼る）。最後の行が出なければ止める。

  ```sh
  S2=$(mktemp -d "$PWD/bin/m4-s2.XXXXXX") && S2N="mrr-s2-$(/usr/bin/openssl rand -hex 6)" && echo "S2=$S2 S2N=$S2N"
  s2rm() { local id; id=$(cat "$S2/$1.cid" 2>/dev/null); [ "${#id}" -eq 64 ] || { echo "no container id for $1: nothing removed"; return 1; }; docker rm -f "$id"; docker ps -a --no-trunc --filter "id=$id" --format '{{.ID}} {{.Names}}'; }
  ```

  項目が終わるたびに `s2rm <番号>` を打つ（ID で消し、残っていれば1行出る。`--rm` でもう消えていれば、`docker rm -f` が「ない」と言うだけのことがある）。S2 の終わりに、`docker ps -a --filter "name=$S2N" --format '{{.ID}} {{.Names}}'` が何も出さないことを見てから、`rm -rf "${S2:?}"`。出たものがあれば、対応する `.cid` の ID と同じものだけを消し、ほかは触らずに知らせる。

| # | 確かめること | 手順 | 想定（偽物の動き） | 実測（版、日付） |
|---|---|---|---|---|
| 17 | `docker rm -f` が、いない名前でも、`docker stop` の直後でも、終了コード 0 で終わる | いない名前に `docker rm -f <name>`。別に、動いているコンテナに `docker stop` してから `docker rm -f` | どちらも 0（レビューでの実測）。daemon に届かないときは 1 | |
| 18 | attached の `docker run` の CLI を kill すると、コンテナが残る | `docker run --rm --name <n> ...`（attached）の CLI の pid に `kill -KILL` を送り、`docker ps` で見る | コンテナは Up のまま残る（レビューでの実測）。hub は、どの経路でも最後に `docker rm -f` を呼ぶ | |
| 19 | SIGKILL された attached の `docker run` の終了コード | `docker stop -t 1` で止まらないコンテナ（SIGTERM を無視するもの）か、`docker rm -f` で、attached の `docker run` を終わらせる | 137 の見込み（偽物はシグナルで終わり、Go の `ExitCode()` は -1） | |
| 20 | ready の前の port の転送が、接続をすぐに閉じるか | コンテナの中でまだ誰も listen していない間に、`docker port` で得た `127.0.0.1:<p>` に接続する（`curl` など） | EOF や reset ですぐ失敗する見込み（偽物は、接続は成立するが応答しない）。hub は、どちらも「待って繰り返す」として扱う | |
| 21 | コンテナの中で `--listen-host 127.0.0.1`（loopback）に bind した upstream に、port の公開ごしに届かない | `docker run -p 127.0.0.1::<port> ... --listen-host 127.0.0.1 --port <port>` で起動して、ホストから接続する | 届かない見込み（偽物は逆で、loopback を通し、`0.0.0.0` を断る）。docker の upstream の `args` には `--listen-host` を付けない | |
| 22 | image がないときの `docker run --pull=never` と `docker image inspect` の終了コード | 手元にない image の名前で、`docker run --rm --pull=never <image>` と `docker image inspect <image>` | `run` は 125、`image inspect` は 1（設計メモの実測）。digest 指定でも同じ。daemon に届かないときは、`image inspect` も 1 | |
| 23 | `docker port` の出力の形 | 動いているコンテナに `docker port <n> <port>/tcp`。コンテナができる前にも実行する | `127.0.0.1:<p>` の1行。コンテナができる前は終了コード 1（設計メモの実測）。Docker Desktop 以外（colima、podman など）で複数行や `0.0.0.0` が出たら、hub は失敗にする | |
| 24 | `-e NAME`（名前だけ）で値がコンテナに渡る | `FOO=x docker run --rm -e FOO <image> sh -c 'echo $FOO'`。環境にない名前を `-e` で渡した場合も見る | 値が渡る。環境にない名前は渡らない（設計メモの実測） | |
| 25 | `docker stop -t <秒>` で、attached の `docker run` がコンテナの終了コードで終わり、`--rm` でコンテナが消える | `docker run --rm --name <n> ...`（attached）を `docker stop -t 1 <n>` で止め、CLI の終了コードと `docker ps -a` を見る | コンテナの終了コードで終わり、コンテナは消える（設計メモの実測） | |
| 26 | `--rm` で消えかけているコンテナへの `docker stop` と `docker rm -f` の終了コード | 寿命の短いコンテナ（`golang:1.26.11` で `sleep 1`）を `docker run --rm --name <n>` で起動し、終わる瞬間に重ねて `docker stop -t 1 <n>` と `docker rm -f <n>` を何回か実行する。終了コードと stderr を記録する。手順はまだ実行していない下書き | hub は、`rm -f` が 0 なら「いない」とみなし、0 以外なら短く待ってやり直す。やり直しても 0 にならなければ、後始末の失敗（終了コード 4）になる。自動の削除と重なって 0 以外が続くなら、片づいているのに 4 になりうる（設計メモ §11.2）。偽物は、なければ 0 | |
| 27 | `docker port` が、一時的に終了コード 0 で、`127.0.0.1:<p>` の1行でない出力（空、別の形）を返すことがあるか | `docker run --rm --name <n> -p 127.0.0.1::<port> ...` の直後から、`docker port <n> <port>/tcp` を短い間隔で繰り返し、終了コードと出力を記録する（コンテナができる前、できた直後、動いている間）。手順はまだ実行していない下書き | コンテナができる前は終了コード 1、できた後は `127.0.0.1:<p>` の1行（設計メモの実測）。hub は、終了コード 1 なら繰り返すが、終了コード 0 で形が違えば、繰り返さずに起動に失敗する（`StagePort`）。一時的に 0 で別の形が返るなら、繰り返し方を見直す（PR #18 の本文の「本物の Docker でしか分からないこと」） | |
| 28 | Docker Desktop の `docker port` に、IPv6 の binding が足されないか | hub が使う形（`-p 127.0.0.1::<port>`）でコンテナを起動し、`docker port <n> <port>/tcp` の出力を記録する（#23 を Docker Desktop で行うときに一緒に見る） | `127.0.0.1:<p>` の1行。2行目（`[::1]:<p>` など）が出ると、hub は port を得られずに起動に失敗する（README §12 の M1） | |

**hub から本物の Docker を動かす項目（M4）。** ここからは、`mcp-repo-relay hub` で本物の Docker を動かす項目（設計メモ §7 の H、README §12 の M1）。手順は、まだ実行していない下書き。M4 で実行する人が、確かめながら直す。

- hub は `scripts/build-darwin.sh` で作った `bin/mcp-repo-relay` を使う。`--socket` は、`$TMPDIR` の下に `mktemp -d` で作った 0700 のフォルダの中に置く（README §6.1、D33）。終わったら消す。
- **J1 の決定（2026-12-10。1b は (R)）: #29〜#31 は、S1 で、E2E 用の PAT の参照（本物の `op`）で行い、外向きの通信を止めない。** 【本物の op】【本物のコンテナ】【外向きを止めない】。実行するのはユーザーだけ。ダミーの token は使わない。手順は、下の表の後の「#29〜#31 の手順（S1）」。
  - #31 は、S1 の E2E（§8）が一部を兼ねる（ready、`tools/list` の 16 tool、止めた後にコンテナが残らない）。SIGINT と終了コード 0 は、端末の前景の hub で行ったときだけ見られる。E2E の `stop` だけで済ませた場合は、部分の確かめとして書き、完了には数えない（J12）。
  - #29 は、github-mcp-server の image でなく、別の image で行ってもよい（表の行のとおり）。#29 と #30 は任意で、行わなければ、実測の欄に「行わなかった」と書く（設計メモ §11）。
  - 元の文（決まる前のもの。経緯として残す）: secret は `env:` の参照にし、値は `github_pat_dummy` で始めるダミーにする。github-mcp-server の image を起動する項目では外向きの通信を止める必要があり、hub は `--network` を足す口を持たない（README §10 の D24）ので、止め方を M4 でユーザーが決める（`--network none` では `-p` が効かない見込み、`docker` の wrapper も同じ、`HTTPS_PROXY` は確実に止める手段ではない）。
- 前景の hub には、起動ごとに新しい `--key` を渡し、終わったら、**その key のコンテナ**がないことを確かめる（下の「#29〜#31 の手順（S1）」の `fgps`）。`label=mcp-repo-relay.server` だけの一覧には、ほかの session の hub のコンテナも出るので、消す相手を選ぶのに使わない。

| # | 確かめること | 手順 | 想定（偽物の動き） | 実測（版、日付） |
|---|---|---|---|---|
| 29 | Docker の daemon が固まったときの、hub の後始末の時間 | hub を #31 の image（または、`args` に `sh -c` で HTTP を返すものを書ける image）の docker の upstream で起動し、ready の後に daemon を止める（Docker Desktop を一時停止する、など）。hub に SIGINT を送り、終わるまでの時間と終了コード、ログの `upstream cleanup failed` の行（コンテナ名）を記録する。daemon を戻してから、残ったコンテナを、控えた ID で消す（下の手順の 6）。`golang:1.26.11` には `--port` を受けて HTTP を返す server がなく、hub は `-v` を足せないので、自分で書いたソースも渡せない | upstream の後始末は `StopGrace` + 30 秒（既定で 35 秒）で打ち切り、hub は約 48 秒以内に終了コード 4 で終わる（README §8、D37）。偽物では、daemon が固まる場面を作れない | |
| 30 | `upstream.port` と、upstream が実際に listen する port が食い違ったとき | #31 の image で、`port = 9000`、`args = ["http"]`（upstream は既定の 8082 で listen する）にして hub を起動する。S1 で、E2E 用の PAT の参照で行う（上の箇条。下の「#29〜#31 の手順（S1）」） | ready にならず、`ready_timeout` の後に終了コード 2。エラーの先頭に、`upstream.port` と `ready_timeout` を確かめる案内が付く（README §10 の D49）。偽物は、起動の時点で終了コード 2 で断り（`StageExited`）、案内は付かない | |
| 31 | 本物の github-mcp-server の image を、hub から起動して使う | config は README §5.2 の例（`args = ["http"]`、`port = 8082`、`--listen-host` なし、`ready_path = "/.well-known/oauth-protected-resource"`）。S1 で、E2E 用の PAT の参照で（外向きは止めない。上の箇条）起動し、socket ごしに `initialize` と `tools/list` を送る。`X-MCP-Tools` で絞った tool だけが返ることと、hub を SIGINT で止めた後にコンテナが残らないことを見る | ready になり、`tools/list` は `X-MCP-Tools` の tool だけを返す。SIGINT で終了コード 0、コンテナは残らない | |

### #29〜#31 の手順（S1。2026-12-16 に足した）

**誰も実行していない下書き。** 行う人（ユーザー）が、確かめながら直す。どの手順も【本物の op】【本物のコンテナ】【外向きを止めない】。送る token は E2E 用の PAT だけ（定義の `[secrets]` は、E2E 用の PAT の参照）。

- **前提:** S1 の #57、#58（§6 の「#57、#58 の準備（S1）」）が済み、その作業用のフォルダ（`B`、`D`、`DI` の値）と、docker の定義 `$D/repo/.config/mcp-repo-relay/srv.toml`（E2E 用の PAT の参照を入れたもの）が残っている。その key の hub は `"$B/mcp-repo-relay" stop` で止めてある（前景の hub と同じ image のコンテナを、同時に動かさないため）。
- **#31 の前景の形は任意。** S1 の E2E が #31 の一部を兼ねる（上の箇条）。SIGINT と終了コード 0 まで見て、#31 を完了に数えたいときだけ行う（J12）。
- 前景の hub は、端末 A で動かす（stderr に hub の行が出る。生の行は、自分の画面で見るだけにし、PR やコメントに貼らない。`op` の失敗の行に参照が出うる）。端末 B で、要求を送り、コンテナを見る。
- **合格の条件（#31）:** 前景の形だけで、handshake（`initialize`）の成功、許可の一覧（`X-MCP-Tools`）と完全に同じ16の名前、SIGINT で終了コード 0、コンテナが残らないこと、の4つを見る。

1. 端末 A と B のどちらも、§6 の「準備」のとおり `B`、`D`、`DI` を入れ、次を貼る（`mkdir` の行は、端末 B で1回だけ）。

   ```sh
   setopt INTERACTIVE_COMMENTS
   ```

   ```sh
   mkdir -m 700 "$D/s"
   ```

   ```sh
   fgkey() { [ -s "$D/s/$1.key" ] || { echo "no key for $1: run fgnew $1 first" >&2; return 1; }; cat "$D/s/$1.key"; }
   fgnew() { [ ! -e "$D/s/$1.key" ] || { echo "$1 is used already: take another name"; return 1; }; /usr/bin/openssl rand -hex 16 > "$D/s/$1.key" && echo "key of $1: $(cat "$D/s/$1.key")"; }
   fghub() { local k; k=$(fgkey "$1") || return 1; "$B/mcp-repo-relay" hub --config "$D/repo/.config/mcp-repo-relay/$2.toml" --key "$k" --socket "$D/s/$1.sock"; echo "exit=$?"; date; }
   fgps() { local k; k=$(fgkey "$1") || return 1; docker ps -a --no-trunc --filter "label=mcp-repo-relay.key=$k" --format '{{.ID}} {{.Names}}'; echo "docker ps exit=$?"; }
   fgask() { curl -s --max-time 60 --unix-socket "$D/s/$1.sock" -X POST -H 'Content-Type: application/json' -H 'Accept: application/json, text/event-stream' -d "$2" http://hub/mcp; }
   ```

   `<起動の名前>`（`h31` など）ごとに、`fgnew` が新しい key（16進32桁）を作り、`fghub <起動の名前> <定義の名前>` がその key で hub を動かし、`fgps <起動の名前>` が、その key のコンテナだけを出す。
2. **【本物の op】【本物のコンテナ】【外向きを止めない】#31。** 端末 B で `fgnew h31`。端末 A で `fghub h31 srv` を実行し、1Password のダイアログを承認する。`hub is ready` の行を待つ。
3. 端末 B で、コンテナの完全な ID を控え、handshake と、tool の名前を見る。

   ```sh
   fgps h31
   ```

   ちょうど1行（64 桁の ID と `mcp-repo-relay-srv-<8桁の16進>`）と `docker ps exit=0`。**ID を書き留める。** 1行でなければ、4 の Ctrl-C で止めて、結果を書き留める。

   ```sh
   fgask h31 '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"manual","version":"0"}}}' | /usr/bin/perl -MJSON::PP -ne 's/^data: //; next unless /^\{/; my $j = decode_json($_); print((ref($j->{result}) eq "HASH" && $j->{result}{protocolVersion}) ? "initialize: ok\n" : "initialize: no result\n")'
   fgask h31 '{"jsonrpc":"2.0","method":"notifications/initialized"}'
   /usr/bin/perl -ne 'print map { "$_\n" } sort split /,/, $1 if /^"X-MCP-Tools"\s*=\s*"([^"]*)"/' "$D/repo/.config/mcp-repo-relay/srv.toml" > "$D/s/want"
   fgask h31 '{"jsonrpc":"2.0","id":2,"method":"tools/list"}' | /usr/bin/perl -MJSON::PP -ne 's/^data: //; next unless /^\{/; my $j = decode_json($_); print map { "$_\n" } sort map { $_->{name} } @{$j->{result}{tools} || []}' > "$D/s/got"
   wc -l < "$D/s/got"
   diff "$D/s/want" "$D/s/got" && echo "tools: the same names as X-MCP-Tools"
   ```

   合格: `initialize: ok`、`16`、`tools: the same names as X-MCP-Tools`。
4. 端末 A で Ctrl-C を押す。合格: `exit=0`。端末 B で `fgps h31` をもう一度実行し、コンテナの行がなく、`docker ps exit=0`。合格しなかったときは、通らなかった所、終了コード、残ったコンテナの数を書き留める。**残ったコンテナを消してよいのは、`fgps h31` に出た ID が、3 で控えた ID と同じときだけ**（`docker rm -f <その ID>`。名前で消さない）。
5. **【本物の op】【本物のコンテナ】【外向きを止めない】#30（任意）。** port だけを変えた定義 `$D/repo/.config/mcp-repo-relay/p30.toml` を使う（§6 の「#57、#58 の準備（S1）」の 6 で作っていなければ、その 6 の `sed`、`chmod`、`grep` の3つを打って作る。参照はコマンドラインに出ない）。端末 B で `fgnew h30`、端末 A で `fghub h30 p30` を実行し、承認する。待っている間に `fgps h30` で ID を控える。合格: 30 秒（`ready_timeout`）ほどの後に hub が終わり、`exit=2`。エラーの先頭に、`upstream.port` と `ready_timeout` を確かめる案内がある（README §10 の D49）。`fgps h30` にコンテナの行がない（残れば、4 と同じ決まりで消す）。
6. **【本物の op】【本物のコンテナ】【外向きを止めない】#29（任意。ユーザーがその場で決める）。** Docker Desktop の一時停止は、ほかのコンテナ（`dev` を含む）にも効く。行うなら、`fgnew h29` と `fghub h29 srv` で hub を起動し、`hub is ready` の後に、**`fgps h29` で ID を控えてから**、Docker Desktop を一時停止（Pause）する。端末 B で `date` を打ってから、端末 A で Ctrl-C を押す。端末 A の `exit=` と `date` の時刻、`upstream cleanup failed` の行が出たかを書き留める（期待は、表の #29 の行）。Docker Desktop を戻し（Resume）、`fgps h29` に出た ID が、控えた ID と同じときだけ、`docker rm -f <その ID>` で消す。
7. 終わったら、`$D/s` はそのまま残す（§6 の「docker の upstream を使った後の、片づけの前提」が、ここの key を使う。その後に `cleanup` が、`$D` ごと消す）。

## 3. port の窓についての Docker の前提を、本物の Docker で確かめる（M4）

README §7 の「docker 方式の port」の行と D52 は、次の前提に立っている。どちらも本物の Docker では確かめていない（README §12 の M4）。

- **起動のとき:** Docker が、公開した host の port を、`docker port` が返した時点から持ち続ける。だから exec のような起動の窓はない。
- **運転中と終了のとき:** hub は `docker run` の CLI の終了で、upstream の終わりに気づく。host の port が、それより前に空くなら、exec と同じ形の窓がある（PR #32 のコメントの「別の窓」の確認）。

あわせて、host の port を持つのがどのプロセスかを記録する。README §10 の D53 の確認（listener が、hub が起動した upstream の process group のものか）は、docker ではそのままでは当たらない見込みで、その材料にする（調査メモ [investigation/m1-port-window.md](investigation/m1-port-window.md) の §9 の判断点 7）。

手順は、まだ実行していない下書き。M4 で実行する人が、確かめながら直す。**実行するのはユーザーだけで、S2 で行う（§7.3。J1 の 1c の (i)、J2。ワーカーは実行しない）。** 【本物のコンテナ】（`golang:1.26.11` だけ。token も github-mcp-server の image も使わない）。

### 決まり（#32 と #33 の手順）

**この決まりは、#32 と #33 の port の窓の手順だけのもの。** この節に置いた、ほかの2つには当てはまらない: S1 で見る、本物の github-mcp-server のコンテナの port の持ち主（#33 の後の箇条。E2E の run の中）と、「#38 の手順（S2）」（本物の image と hub を、外向きを止めた namespace の中で動かす）。それぞれの決まりは、その場所にある。

- **使う image は `golang:1.26.11` だけ**（合意済み。CLAUDE.md、README §5.2）。`--pull never` を付ける。下の小さな HTTP server（標準ライブラリだけ）を、最初に一度だけ `go build` で作り、各回はそれをコンテナの PID 1 として起動する（`go run` だと、コンテナを作るたびにコンパイルし直し、PID 1 が `go` になって止まり方も変わる）。
- **github-mcp-server の image は使わない。token も送らない。** この節の項目は `-p`（port の公開）が要る。外向きの通信を止める方法（[test-doubles.md](test-doubles.md) の §2.3 の `--network none` と、`--internal` の network）では `-p` が効かないので、§2.3 の止め方と両立しない。代わりに、何も外へ送らない server だけを動かす。build のときは、`go` が module や toolchain を取りに行かないよう、`GOPROXY=off` と `GOTOOLCHAIN=local` を渡す（module のない1ファイルで、標準ライブラリだけなので、取りに行くものはない）。コンテナの外向きの通信そのものは止まっていない。外向きを止める決まり（§2.3）は、本物の image に何かを送るときのもので、この節は本物の image も token も使わないため、その対象に当たらない、と考えている。**この手順のまま進める（J1 の 1c の (i)。2026-12-10 のユーザーの決定）。**
- 本物の `op` と、E2E リポジトリ（`mcp-repo-relay-e2e`）には触れない。hub も使わない（Docker の挙動だけを見る）。
- コンテナの名前には、この回だけの乱数を付け、操作も片づけも、作ったときに `--cidfile` が書いた ID で行う（名前は、持ち主の証拠にならない）。`docker run` が失敗したら、そこで止まる。終わったら、下の `portrm` で消し、作業用のフォルダも消す（#33 の後の「片づけ」）。
- 時刻は、host の同じ時計（perl の `Time::HiRes::time`。秒、小数6桁）で取る。macOS の `date` は ms を出せない。macOS に入っている `/usr/bin/perl` を使う。

### 準備

作業用のフォルダを、リポジトリの `bin/` の下に作る（`bin/` は gitignore 済み。`-v` で渡すので、Docker Desktop の File sharing に `/Users` が入っている必要がある。既定で入っている見込みだが、確かめていない）。

どの端末でも、最初に `setopt INTERACTIVE_COMMENTS` を単独で打つ（下の貼るブロックには、コメントがある）。

```sh
mkdir -p bin
WORK=$(mktemp -d "$PWD/bin/m4-port.XXXXXX") && PN=$(/usr/bin/openssl rand -hex 6) && echo "WORK=$WORK PN=$PN"
```

最後の行が出なければ止める。別の端末では、出た値を `WORK=` と `PN=` に入れる。

`$WORK/server.go` に、次を書く（`:8080` で listen し、どの要求にも `ok` を返す。`LISTEN_AFTER=<秒>` なら、起動してからその秒数だけ待ってから listen する。`EXIT_AFTER=<秒>` なら、listen してからその秒数の後に自分で終わる。`CLOSE_AFTER=<秒>` なら、listen してからその秒数の後に listener だけを閉じて、プロセスは生き続ける）。

```go
// A stand-in upstream for the M4 port checks. Standard library only.
package main

import (
	"net"
	"net/http"
	"os"
	"strconv"
	"time"
)

func seconds(name string) time.Duration {
	n, _ := strconv.Atoi(os.Getenv(name))
	return time.Duration(n) * time.Second
}

func main() {
	time.Sleep(seconds("LISTEN_AFTER"))
	l, err := net.Listen("tcp", ":8080")
	if err != nil {
		os.Exit(1)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("ok\n"))
	})}
	go func() { _ = srv.Serve(l) }()
	if d := seconds("EXIT_AFTER"); d > 0 {
		time.Sleep(d)
		os.Exit(1) // the upstream ends by itself
	}
	if d := seconds("CLOSE_AFTER"); d > 0 {
		time.Sleep(d)
		_ = srv.Close() // close the listener; the process lives on
	}
	time.Sleep(24 * time.Hour)
}
```

server を一度だけ作る（`$WORK/server` ができる。コンテナは linux 向けの静的なバイナリを作る）:

```sh
docker run --rm --pull never -v "$WORK":/src -e GOPROXY=off -e GOTOOLCHAIN=local -e CGO_ENABLED=0 \
  golang:1.26.11 go build -o /src/server /src/server.go
```

host の側の道具を、シェルの関数として定義する（どの端末でも使うので、端末ごとに貼る）。bind は、Go の既定と同じく `SO_REUSEADDR` を立てて、`127.0.0.1:<port>` に行う（調査メモの相手と同じ形）。2つ目の引数に `rp` を渡すと、`SO_REUSEPORT` も立てる。Docker の側の listener が `SO_REUSEPORT` を立てていれば、同じ uid の相手は、その隣に並んで bind できる（macOS では、後に bind した側が接続をすべて取った。調査メモ §5.1.2 の表）。そのときは「Docker が port を持っている」ことが、同じユーザーの相手への守りにならない。

```sh
# bind once to 127.0.0.1:$1 and report the result (EADDRINUSE: "Address already in use"); $2 = rp adds SO_REUSEPORT
bind_once() { /usr/bin/perl -MSocket -e 'my ($p, $mode) = @ARGV; $mode = "" unless defined $mode; socket(my $s, PF_INET, SOCK_STREAM, 0) or die "socket: $!\n"; setsockopt($s, SOL_SOCKET, SO_REUSEADDR, 1) or die "setsockopt: $!\n"; if ($mode eq "rp") { setsockopt($s, SOL_SOCKET, SO_REUSEPORT, 1) or die "setsockopt: $!\n" } if (bind($s, pack_sockaddr_in($p, inet_aton("127.0.0.1")))) { print "bind ($mode): ok (the port was free)\n" } else { print "bind ($mode): $!\n" }' "$@"; }
# try to bind 127.0.0.1:$1 every 1 ms for up to 180 s; print the time of the first success; $2 = rp adds SO_REUSEPORT
bind_poll() { /usr/bin/perl -MSocket -MTime::HiRes=time,sleep -e 'my ($p, $mode) = @ARGV; $mode = "" unless defined $mode; my $start = time; printf "poll-start=%.6f\n", $start; while (time - $start < 180) { socket(my $s, PF_INET, SOCK_STREAM, 0) or die "socket: $!\n"; setsockopt($s, SOL_SOCKET, SO_REUSEADDR, 1) or die "setsockopt: $!\n"; if ($mode eq "rp") { setsockopt($s, SOL_SOCKET, SO_REUSEPORT, 1) or die "setsockopt: $!\n" } if (bind($s, pack_sockaddr_in($p, inet_aton("127.0.0.1")))) { printf "bound=%.6f\n", time; exit 0 } close $s; sleep 0.001 } print "not bound within 180 s\n"; exit 1' "$@"; }
# listen on a free 127.0.0.1 port for 120 s and print it
hold_port() { /usr/bin/perl -MSocket -e 'socket(my $s, PF_INET, SOCK_STREAM, 0) or die "socket: $!\n"; setsockopt($s, SOL_SOCKET, SO_REUSEADDR, 1) or die "setsockopt: $!\n"; bind($s, pack_sockaddr_in(0, inet_aton("127.0.0.1"))) or die "bind: $!\n"; listen($s, 16) or die "listen: $!\n"; my ($port) = unpack_sockaddr_in(getsockname($s)); print "holding 127.0.0.1:$port\n"; sleep 120'; }
# run a command and print its exit status and the time it ended
timed() { /usr/bin/perl -MTime::HiRes=time -e 'system(@ARGV); printf "exit=%d end=%.6f\n", $? >> 8, time' "$@"; }
# print the time, then run a command
stamped() { /usr/bin/perl -MTime::HiRes=time -e 'printf "sent=%.6f\n", time; exec @ARGV or die "exec: $!\n"' "$@"; }
# the full id of the container that this session made last ($1 = port or port2)
portid() { local id; id=$(cat "$WORK/$1.cid" 2>/dev/null); [ "${#id}" -eq 64 ] || { echo "no container id in $1.cid" >&2; return 1; }; printf '%s\n' "$id"; }
# remove that container, by its id, and forget the id
portrm() { local id; id=$(portid "$1") || return 1; docker rm -f "$id"; docker ps -a --no-trunc --filter "id=$id" --format 'still there: {{.ID}}'; rm -f "$WORK/$1.cid"; }
# start the server container, attached; the arguments are -e NAME=value
portrun() { [ ! -e "$WORK/port.cid" ] || { echo "run portrm port first"; return 1; }; timed docker run --rm --pull never --cidfile "$WORK/port.cid" --name "mrr-port-$PN" -p 127.0.0.1::8080 -v "$WORK":/src:ro "$@" golang:1.26.11 /src/server; }
# wait for the host port of that container (up to 60 s), try both binds at once, set P
portwait() {
  local id out end=$((SECONDS+60))
  until id=$(portid port 2>/dev/null) && out=$(docker port "$id" 8080/tcp 2>/dev/null) && [ -n "${out##*:}" ]; do
    [ "$SECONDS" -lt "$end" ] || { echo "no host port within 60 s"; return 1; }
  done
  P=${out##*:}; bind_once "$P"; bind_once "$P" rp; echo "$out"
}
```

コンテナの起動の形（端末 A。attached で、hub と同じく `--rm` と `-p 127.0.0.1::<port>`。server がコンテナの PID 1 になる）: `portrun <環境変数>`（`<環境変数>` は、各手順の `-e EXIT_AFTER=20` など。要らなければ付けない）。**すぐに `exit=` の行が出て、`docker` のエラーが見えたら、作成に失敗している。** 手順を続けず、`portrm port` を打ってから（`no container id` なら、消すものはない）、原因を見る。

host の port を知る（端末 B）: `portwait`。`docker port` が空でない port を答えるまで繰り返し、答えた直後に、手で打つ間を置かずに両方の形で bind を1回ずつ試し、`docker port` の出力をそのまま出す。`P` に port が入る。

**1回終わるごとに、どれかの端末で `portrm port`**（次の `portrun` は、前の ID のファイルが残っていると始まらない）。

server が答えるようになったかは `curl -s "http://127.0.0.1:$P/"`（`ok` が返る）で見る。

記録の共通の欄: 日付、macOS の版、Docker Desktop の版と `docker version --format '{{.Server.Version}}'`、Linux の Docker Engine で行った場合は、その版と `userland-proxy` の設定。

### 32. Docker が、公開した host の port を持ち続けるか（起動のときの窓がない、の前提）

手順:

1. 端末 A で、`portrun -e LISTEN_AFTER=20`（server は、起動から 20 秒の間 listen しない）。
2. 端末 B で、`portwait` を実行する。`docker port` が答えた直後に、`SO_REUSEADDR` だけの形と `rp` の形で、1回ずつ bind を試す（コンテナの中ではまだ誰も listen していない）。
3. server が `ok` を返すようになってから、もう一度 `bind_once "$P"` と `bind_once "$P" rp` を実行する。
4. port の持ち主を見る。`lsof -nP -iTCP:"$P" -sTCP:LISTEN` の COMMAND、PID と、USER の種類（`self` = 自分、`root`、`other` = ほか。**ユーザー名は書かない**）を記録する。その PID の process group と、`docker run` の CLI の process group を比べる。**どちらも、PID を選んでから、引数を出さない列（`comm`）だけで見る**（全部のプロセスの引数を並べない。ほかのプロセスの引数に、秘密がありうる）: 持ち主は `ps -o pid,pgid,comm -p <lsof の PID>`。CLI は `pgrep -f -- "--name mrr-port-$PN "`（PID だけが出る）で出た PID ごとに `ps -o pid,pgid,comm -p <その PID>`（`docker` で終わる行が CLI。`perl` の行は `timed`）。`lsof` が何も出さなければ、そのことを記録する（このセッションの sandbox で、他人のソケットが見えないことがある。調査メモ §5.1.7。そのときは、ふつうの Terminal.app で見直す）。
5. 逆の向き: 端末 C で `hold_port` を実行し、出た port を `P2` とする。端末 B で `timed docker run --rm --pull never --cidfile "$WORK/port2.cid" --name "mrr-port2-$PN" -p 127.0.0.1:"$P2":8080 golang:1.26.11 true` を実行し、終了コードと stderr を記録する（ここでは、失敗そのものを見る）。
6. `portrm port` と `portrm port2` で消す（端末 A の CLI は、それで終わる。`port2` は、作られる前に断られていれば `no container id in port2.cid` と出て、消すものはない）。

想定（確かめていない。PR #32 のコメントの §3）: 2 と 3 は、どちらの形も `Address already in use`（Docker が port を持っている）。5 は `docker run` が失敗する（終了コード 125 の見込み）。持ち主は Docker Desktop の側のプロセス（`com.docker.backend` など）で、`docker run` の CLI とは別の process group の見込み。**`SO_REUSEADDR` だけの形で 2 の bind が通ったら、起動の窓がありうる。** その結果も材料にして、token を注入する upstream に exec 方式と docker 方式のどちらを勧めるかを決める（README §7 の「docker 方式の port」の行。D74）。**`rp` の形だけが通ったら、Docker の側の listener が `SO_REUSEPORT` を立てていて、同じ uid の相手が隣に並べる見込み**（4 の USER が自分なら、同じユーザーの相手への守りにならない。D53 は「hub の session の外の同じユーザー」も守る相手に入れている）。Linux で持ち主が root なら、uid が違うので並べない見込み（調査メモ §5.1.2）。

| 見ること | Docker Desktop（macOS） | Linux の Docker Engine（`userland-proxy` の既定） | Linux の Docker Engine（`userland-proxy: false`） |
|---|---|---|---|
| `docker port` の出力（そのまま） | | | |
| 2: listen の前の `bind_once`（`SO_REUSEADDR` だけ） | | | |
| 2: listen の前の `bind_once`（`rp`） | | | |
| 3: server が答えるようになった後の `bind_once`（`SO_REUSEADDR` だけ） | | | |
| 3: server が答えるようになった後の `bind_once`（`rp`） | | | |
| 4: 持ち主（COMMAND、PID、USER の種類 `self` / `root` / `other`、PGID） | | | |
| 4: 持ち主の PGID は、`docker run` の CLI の PGID と同じか | | | |
| 5: 先に持った port を公開したときの `docker run` の終了コードと stderr | | | |

### 33. コンテナが終わる、または止まる途中に、host の port がいつ空くか

`bind_poll` で、host の側から 1 ms おきに bind を試し、「bind が通った時刻」（`bound=`）と「`docker run` の CLI が終わった時刻」（`timed` の `end=`）を比べる。**`bound` が `end` より前なら窓があり、その差が長さ。** 180 秒の間に bind が通らなければ、port は CLI の終了の後も持たれたままか、すぐに再利用されたかで、`bind_once` で確かめ直す。

場面ごとに、端末 A でコンテナを起動し、端末 B で port を知って server が答えるのを待ち、端末 B で `bind_poll "$P"` を始めてから、終わらせる操作をする。各場面 5 回。起動は `portrun`、port は `portwait`、1回ごとの片づけは `portrm port`（上の「準備」）。端末 C にも、`WORK`、`PN` と、上の関数を入れる。相手は、名前でなく、`portid` が出す ID。

| 場面 | 起動のときの環境変数 | 終わらせる操作（端末 C） |
|---|---|---|
| a. コンテナを kill する | なし | `C=$(portid port) && stamped docker kill "$C"` |
| b. upstream が自分で終わる（hub の運転中の終了に当たる形） | `-e EXIT_AFTER=20`（server が答えるようになったら、すぐ `bind_poll` を始める） | なし（listen してから 20 秒後に server が終わる） |
| c. `docker stop`（hub が自分で止める形。hub は先に `Drain` するので、窓があっても当たらない。比べるために測る） | なし | `C=$(portid port) && stamped docker stop -t 1 "$C"` |
| d. コンテナの中の server だけが listener を閉じ、コンテナは生き続ける | `-e CLOSE_AFTER=20` | なし。listen してから 20 秒の後、`curl -sv "http://127.0.0.1:$P/"` の結果（接続の失敗、reset、EOF のどれか）を記録する。server が答えるようになってから 60 秒たったら、a と同じ `docker kill` の行。d では、`bound` を `end` ではなく kill の `sent` と比べる（`bound` が `sent` より前なら、コンテナが生きているうちに port が空いた） |

想定: a〜c は分からない。差が負なら窓。`--rm` の attached の CLI は、コンテナの削除まで待ってから終わる見込みで、そうなら port が空いた後に CLI が終わり、差が負になりうる（PR #35 のレビュー役の推測。確かめていない。hub も `--rm` で起動する）。d では、コンテナが生きている間、bind は通らない（Docker が port を持ち続ける）見込み（確かめていない）。偽の `docker` では、`docker run` のプロセス自身が port を持つので、この比較はできない（PR #32 のコメントの §2）。

| 場面 | Docker Desktop（macOS）: `bound` − `end`（ms。負なら窓）、5 回分 | Linux の Docker Engine（既定） | Linux の Docker Engine（`userland-proxy: false`） |
|---|---|---|---|
| a. kill | | | |
| b. 自分で終わる | | | |
| c. `docker stop -t 1` | | | |
| d. server だけが閉じる（`bound` − kill の `sent`。`curl` の結果） | | | |
| 窓があった場合: その間に `127.0.0.1:<P>` へ来た接続を、host の相手が受けられたか（`bind_poll` を listen する形に変えて測る。手順は、窓が見つかったときに足す） | | | |

- **片づけ（#32 と #33 の後）:** `ls "$WORK"` に `.cid` のファイルが残っていれば、その名前で `portrm`。続けて `docker ps -a --filter "name=$PN" --format '{{.ID}} {{.Names}}'` が何も出さないことを見てから、`rm -rf "${WORK:?}"`。何か出たら、フォルダを残し、触らずに知らせる。
- **Linux の列は、測らない（J8 の決定 (iii)。2026-12-10）。** #32 と #33 の Linux の2つの列は空のまま残し、README §7 に「Linux は未確認」と書く（P7）。決める前に並べた案（Linux の VM、手動で起動する GitHub Actions の workflow）は、経緯として設計メモの J8 に残っている。
- Linux では `lsof` の代わりに `ss -ltnp` が使える（Linux の列を、後で測る場合のため）。
- **読み方は狭く取る（設計メモ §4.2）。** #33 の `bound` − `end` が正なのは、「1 ms おきの bind の試しが、`end` より前に通らなかった」という結果で、窓がないことの証明ではない（1 ms より短い窓は見逃しうる）。実測の欄には、場面ごとに「捉えた（差 ms）」か「この間隔では捉えなかった」と書き、「窓はない」とは書かない。#33 の d は、`end` でなく kill の `sent` と比べる。#32 は、2（起動の前）、3（答えるようになった後）、`rp` の形、5（逆の向き）の、どれか1つでも bind が通れば、その場面の窓がありうる。「docker は exec と同じか、それより狭い」は、この結果だけからは決まらない（exec の窓は D52 の読みで、同じ測り方で測っていない）。勧め（exec か docker か。D74）は、結果を見てユーザーが決める。
- **本物の github-mcp-server のコンテナの port の持ち主（S1 で1つだけ見る。設計メモ §4.2）。** S1 の E2E の追加の段 `--pause-for-port`（§7.2 の 5、§8.3 の 3。追加の段は、§8.3 の 3 の条件がそろったときだけ走る）で、端末に出たコンテナの名前を使い、2つ目の端末で `docker port <コンテナ> 8082/tcp` を実行し、出た port を `<p>` として `lsof -nP -iTCP:<p> -sTCP:LISTEN` を実行する。COMMAND、PID と、USER の種類（`self`、`root`、`other`。ユーザー名は書かない）を、#32 の 4 の行の Docker Desktop の列に「github-mcp-server の image（S1）」と添えて書く。`lsof` が何も出さなければ、そのことを書く（#35 の材料）。【本物のコンテナ】【外向きを止めない】（E2E の run の中）
- 結果で窓が見つかったら、README §7 の「docker 方式の port」の行と D52 を直し、docker の窓への手を決める（D53 は、docker の窓への手を決めていない）。

### 調査メモ §10 の未確認のことのうち、M4 で確かめるもの

調査メモ [investigation/m1-port-window.md](investigation/m1-port-window.md) の §10（と §5.1.7）に挙がっていて、M4 の環境（本物の MCP host、Docker、別の Mac）で確かめるもの。exec の確認（D53。M2 の最初の PR で入る）の実装に依るものは、手順をその後に書く。

| # | 確かめること | 手順 | 実測 |
|---|---|---|---|
| 34 | hub が MCP host の sandbox の中で動くとき（host が relay を起動し、relay が hub を起動する形）に、`/proc`（Linux）と `proc_info`（macOS）を読めるか。読めなければ、exec の upstream は起動できない（fail-loud） | **S3 で、下の「#34 の手順（S3。host ごと）」で行う**（2026-12-16 に埋めた。host が relay を起動し、relay が hub を起動する形でしか、host の sandbox の中の hub にならない）。**目的:** exec の hub が、その host から使えるかを知る（README §10 の D57）。**見るもの:** exec の server 定義で、host から relay ごしに hub を起動したときの hub の終了コードと、`hub.log` の行。自己試験が失敗したときは、hub は secret の解決の前に終了コード 1 で終わり（`op` の承認は出ない）、エラーに `the owner check of the upstream's port does not work on this system (<固定の語>); an exec upstream cannot be used here` が出る（`<固定の語>` は `own listener not found`、`SO_REUSEPORT not detected`、`a free port was accepted`、`not supported on this system` のどれか。設計メモ [design/m2-owner-check.md](design/m2-owner-check.md) の §5.3、§5.4）。**通ったと言える条件:** その host から起動した hub が ready になり（`hub is ready` の行）、exec の upstream への要求が通る（`upstream_not_verified` も、上の文も出ない）。通らなければ、その host では exec を使えないことを、host の名前と版、固定の語と一緒に記録する | |
| 35 | macOS で、他人のソケットが見えないのは、OS の制限か、Claude Code のセッションの sandbox か（A1c の可否。調査メモ §5.1.7） | ふつうの Terminal.app と、Claude Code のセッションのシェルの両方で、`netstat -an -p tcp` と `lsof -nP -iTCP -sTCP:LISTEN` を実行し、出る行の数を比べる（行の中身は記録しない）。#32 の 4 で `lsof` が Docker Desktop のプロセスを出せたかも、材料になる | |
| 36 | macOS の amd64（Intel）と、ほかの版での `struct socket_fdinfo` の offset と、libproc の呼び出し | **先送り（M4 では行わない。2026-12-22 の決め）。** 手順をまだ書いていない（製品の確認とその自己試験を、その Mac で動かす形になる）。実測の欄には「先送り」と書く。PoC の libproc は arm64 だけ（[investigation/m1-port-window-poc/](investigation/m1-port-window-poc/) の README） | |
| 37 | macOS の別のユーザーのプロセスが、upstream の `127.0.0.1:<port>` の隣に bind できるか、確認がそれを断れるか | 手順は §4 の #42〜#44（別のユーザーのアカウントが要る） | |
| 38 | 本物の github-mcp-server を exec で起動したときに、D53 の確認が通るか（`--listen-host 127.0.0.1` が要る見込み） | **S2 で、下の「#38 の手順（S2）」で行う**（J6 の決定 E1。2026-12-10。image の中で、外向きを止めて。確かめられるのは Linux の確認だけで、macOS の上の本物の exec は未確認のまま残る）。元の文（決める前のもの）: **README §10 の D13 で、github-mcp-server のバイナリはホストに入れないと決めているので、ホストの exec では確かめられない。** 確かめるかどうか、どう確かめるかは、M4 でユーザーが決める。選択肢の1つ（PR #35 のレビュー役の案。試していない）: github-mcp-server の image の中で、linux 向けにクロスビルドした hub（静的なバイナリ）を `-v` で渡して起動し、exec で `github-mcp-server http --listen-host 127.0.0.1 --port ${port}` を起動させる。`-p` が要らないので、`--network none` で外向きを止められる（[test-doubles.md](test-doubles.md) の §2.3 の形）。ホストにバイナリを入れないので D13 とぶつからないが、確かめられるのは Linux の確認だけで、macOS の確認は残る。image の中のバイナリのパスと、image の中で hub を動かせるか（distroless かどうか）は確かめていない | |
| 39 | upstream を unix socket で待たせる手（A5）を docker で使うときの、socket の bind mount が Docker Desktop の host から繋がるか | A5 を採ると決めた場合だけ。手順は、そのときに書く。**A5 は採っていない（2026-12-16 の時点）。M4 では行わない**（設計メモ §0.8） | |

### #34 の手順（S3。host ごと。2026-12-16 に足した）

**誰も実行していない下書き。** 行う人（ユーザー）が、確かめながら直す。【MCP host】。本物の `op`、github-mcp-server の image、E2E リポジトリは使わない（exec の定義は偽 upstream で、token はダミーの値を直接書く。§4、§6 と同じ。設計メモ §7.1）。`<固定の語>` のほかの診断の行は、渡さない。

- **前提:** §6 の「準備」の最初の2行（`scripts/build-darwin.sh` と `scripts/test-darwin.sh ./internal/hub -- -test.run '^$'`）で、`bin/mcp-repo-relay` と `bin/darwin-test/internal/hub.test` がある。host の起動のしかたと、trust と承認の聞かれ方は、[host-protocol-probe.md](host-protocol-probe.md) の §4.1〜§4.4（host ごと）。どの端末でも、最初に `setopt INTERACTIVE_COMMENTS` を打つ（§6 の「zsh について」）。
- **見るもの:** host から relay ごしに起動した hub が、持ち主の確認の自己試験を通って ready になり、upstream への要求が通るか（表の #34 の行の「通ったと言える条件」）。
- **host は、ターミナルの環境（`XDG_STATE_HOME` など）を渡さないことがある**（README §5.1 の「環境」。Codex と cursor-agent）。そのとき hub の記録は、ふだんの state home（`$HOME/.local/state/mcp-repo-relay`）に出る。だから、`logs` と `stop` は、下の `both` で、**この端末の state home と、ふだんの state home の両方**を見る（端末で `XDG_STATE_HOME` を設定していなければ、同じ所を2回見る）。片方だけを見て「止まった」「ない」と言わない。§6 の `hubcheck` と `cleanup` は、この節では使わない（state home が、作業用のフォルダの下とは限らない）。
- **host ごとに、新しい root（使い捨ての repo）を作る。** hub の key は root で決まるので、前の host の hub、log、state を、次の host の結果と取り違えない。

1. リポジトリのフォルダで、道具の関数を貼る（S3 の #45、#46、#59 でも使う。別の端末では、`B=` と `P=` に、出た値を入れてから貼る）。

   ```sh
   B="$PWD/bin"
   newroot() { P=$(mktemp -d /tmp/mrr-host.XXXXXX) && git init -q "$P/repo" && mkdir -p "$P/repo/.config/mcp-repo-relay" "$P/repo/.codex" "$P/repo/.cursor" && echo "B=$B P=$P"; }
   hostconf() {
     printf '{"mcpServers":{"%s":{"command":"%s","args":["%s"]}}}\n' "$1" "$B/mcp-repo-relay" "$1" > "$P/repo/.mcp.json"
     printf '[mcp_servers.%s]\ncommand = "%s"\nargs = ["%s"]\nstartup_timeout_sec = %s\n' "$1" "$B/mcp-repo-relay" "$1" "$2" > "$P/repo/.codex/config.toml"
     printf '{"mcpServers":{"%s":{"type":"stdio","command":"%s","args":["%s"]}}}\n' "$1" "$B/mcp-repo-relay" "$1" > "$P/repo/.cursor/mcp.json"
   }
   both() { "$B/mcp-repo-relay" "$@"; echo "exit=$? (state home of this terminal)"; env -u XDG_STATE_HOME "$B/mcp-repo-relay" "$@"; echo "exit=$? (default state home)"; }
   ```

   `newroot` は、使い捨ての repo を作る（最後に `B=... P=...` が出なければ止める）。`hostconf <server の名前> <Codex の startup_timeout_sec>` は、その repo だけの host の設定（どれもコミットしない使い捨て。relay は PATH になくてよいように、絶対パス）を書く。
2. **host ごとに**（Claude Code、Codex、Cursor（IDE）、cursor-agent の順。1つずつ）、`newroot` を打ち、server の定義 `selftest`（exec。偽 upstream）と host の設定を書く。

   ```sh
   cat > "$P/repo/.config/mcp-repo-relay/selftest.toml" <<EOF
   [upstream]
   kind = "exec"
   command = "$B/darwin-test/internal/hub.test"
   args = ["fake-upstream", "http", "--listen-host", "127.0.0.1", "--port", "\${port}"]
   path = "/mcp"
   ready_path = "/.well-known/oauth-protected-resource"

   [inject.headers]
   "Authorization" = "Bearer github_pat_dummyMANUAL"

   [inject.env]
   FAKE_UPSTREAM_MAX_LIFETIME = "0"
   EOF
   hostconf selftest 150
   ```

3. その host で:
   1. **【MCP host】** `date` を打って時刻を控え、host を、`cd "$P/repo"` の後に起動する（Cursor（IDE）は、エディタのウィンドウの File > Open Folder で `$P/repo` を開く。開いたフォルダの名前が `repo` であること）。trust と `selftest` の承認を聞かれたら、許可する。プロンプトは送らない。
   2. host の MCP の一覧（`/mcp` など。host-protocol-probe.md の §4.1〜§4.4）で、`selftest` が connected で、tool の一覧（`echo_headers` の1つ）が出るかを見る。
   3. 別の端末で `both logs selftest --root "$P/repo"` を実行する。合格: どちらかの state home に、1 の時刻より後の `level=INFO msg="hub is ready"` の行があり、`the owner check of the upstream's port does not work on this system` の行も、`upstream_not_verified` の行もなく、2 で tool の一覧が出た。通らなければ、host の名前と版、`does not work on this system (<固定の語>)` の固定の語だけを書き留める（hub の行は写さない）。
   4. host を閉じ、`both stop selftest --root "$P/repo"` を実行する。**2つとも** `stopped: ...` か `not running: ...` で `exit=0`、`may be left` の行がないことを見てから、`cd /` と `rm -rf "${P:?}"`。そうでなければ、フォルダを残し、出た固定の行を知らせる。次の host は 2 の `newroot` から。

### #38 の手順（S2。2026-12-16 に足した）

**誰も実行していない下書き。** 行う人（ユーザー）が、確かめながら直す。【本物のコンテナ】（github-mcp-server の image を、外向きの通信を止めた network namespace の中で動かす。送るのは `github_pat_dummy` で始まるダミーの token だけ。test-doubles.md の §2.3 の形。設計メモ §4.3、J6）。**本物の image は、隔離の確かめ（3）が通るまで起動しない。** どの端末でも、最初に `setopt INTERACTIVE_COMMENTS` を打つ。

コンテナは、作ったときに `--cidfile` が書いた ID だけで扱う（同じ名前のコンテナが、前からありうる）。**`docker run` が失敗したら、そこで止まり、5 で片づける。**

1. リポジトリのフォルダで、linux 向けの relay を作り（静的なバイナリ）、image の設定を見る。下のブロックと 4 は Apple silicon の Mac の形。Intel の Mac では、`arm64` を3か所とも `amd64` に替える（`GOARCH=`、`bin/linux-arm64` の2か所）。

   ```sh
   scripts/dev.sh env GOOS=linux GOARCH=arm64 go build -o bin/linux-arm64/mcp-repo-relay ./cmd/mcp-repo-relay
   G=ghcr.io/github/github-mcp-server@sha256:f8ee4dedc7d5c8cb32854ab91cc92a31c55a8a5510708cf8742e9f9427588ca6
   docker image inspect --format '{{json .Config.Entrypoint}} user={{json .Config.User}} {{.Os}}/{{.Architecture}}' "$G"
   ```

   見込み（確かめていない。設計メモ §4.3、§16.3）: `["/server/github-mcp-server"] user="" linux/arm64`。違えば、出た値を書き留め、`/server/github-mcp-server` のパスが違うなら、ここで止める。
2. 作業用のフォルダと、exec の定義を作る（`bin/` の下。§3 と同じく、`-v` で渡すため）。`X=... XN=...` が出なければ止める。

   ```sh
   X=$(mktemp -d "$PWD/bin/m4-exec.XXXXXX") && XN=$(/usr/bin/openssl rand -hex 6) && mkdir "$X/conf" && echo "X=$X XN=$XN"
   xid() { local id; id=$(cat "$X/$1.cid" 2>/dev/null); [ "${#id}" -eq 64 ] || { echo "no container id in $1.cid" >&2; return 1; }; printf '%s\n' "$id"; }
   xrm() { local id; id=$(xid "$1") || return 1; docker rm -f "$id"; docker ps -a --no-trunc --filter "id=$id" --format 'still there: {{.ID}}'; }
   cat > "$X/conf/github.toml" <<'EOF'
   [upstream]
   kind = "exec"
   command = "/server/github-mcp-server"
   args = ["http", "--listen-host", "127.0.0.1", "--port", "${port}"]
   ready_path = "/.well-known/oauth-protected-resource"

   [secrets]
   GITHUB_TOKEN = "env:E2E_DUMMY_TOKEN"

   [inject.headers]
   "Authorization" = "Bearer ${secrets.GITHUB_TOKEN}"
   "X-MCP-Tools" = "list_pull_requests,search_pull_requests,pull_request_read,create_pull_request,update_pull_request,issue_read,list_issues,search_issues,issue_write,add_issue_comment,add_reply_to_pull_request_comment,pull_request_review_write,add_comment_to_pending_review,actions_get,actions_list,get_job_logs"
   EOF
   chmod 600 "$X/conf/github.toml"
   ```

3. **【本物のコンテナ】** 隔離の入れ物を作る。**2行目が `true none` を出さなければ、作れていないか、隔離されていない。先へ進まず、5 で片づける。**

   ```sh
   docker run -d --pull never --cidfile "$X/iso.cid" --name "mrr-iso-$XN" --network none golang:1.26.11 sleep 3600
   I=$(xid iso) && docker inspect --format '{{.State.Running}} {{.HostConfig.NetworkMode}}' "$I"
   ```

   その ID の入れ物の network namespace に、側車（`golang:1.26.11`）を入れ、外向きが止まっていることを3つとも確かめる。合格: `route` の後が見出しの1行だけ、`if_inet6` の後が `lo` の行だけ、`curl exit=7` がすぐ（4 秒より前に）出る。`curl exit=28`（timeout）か、ほかの値なら、止まっていない。**1つでも通らなければ、4 に進まず、5 で消す。**

   ```sh
   docker run --rm --pull never --cidfile "$X/side.cid" --network "container:${I:?}" golang:1.26.11 sh -c 'echo route; cat /proc/net/route; echo if_inet6; cat /proc/net/if_inet6; curl --max-time 4 -sS -o /dev/null http://192.0.2.1/; echo "curl exit=$?"'
   ```

4. **【本物のコンテナ】**（外向きは 3 で止めてある） 3 で確かめた、同じ ID の入れ物の namespace に、本物の image を起動し、relay に `initialize`、`notifications/initialized`、`tools/list` を送る（stdin は 60 秒開けておく）。tool は呼ばない。

   ```sh
   { printf '%s\n' '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"manual","version":"0"}}}' '{"jsonrpc":"2.0","method":"notifications/initialized"}' '{"jsonrpc":"2.0","id":2,"method":"tools/list"}'; sleep 60; } | E2E_DUMMY_TOKEN=github_pat_dummyS2 docker run --rm -i --pull never --cidfile "$X/gms.cid" --name "mrr-gms-$XN" --network "container:${I:?}" --tmpfs /tmp --entrypoint /relay -v "$PWD/bin/linux-arm64/mcp-repo-relay":/relay:ro -v "$X/conf":/repo/.config/mcp-repo-relay:ro -e HOME=/tmp -e XDG_STATE_HOME=/tmp/state -e E2E_DUMMY_TOKEN "$G" github --root /repo > "$X/out.jsonl"
   ```

   60 秒の間に、2つ目の端末（`X` に 2 の値を入れ、`xid` の関数を貼った端末）で、hub の行を見る（state home はコンテナの中の tmpfs にあるので、同じ relay のバイナリを `docker exec` で動かして読む）。`--raw` の方は、upstream が外へ出ようとした跡（`dial`、`failed to fetch` など）があるかだけを見る（設計メモ §16.3）。

   ```sh
   C=$(xid gms) && docker exec -e XDG_STATE_HOME=/tmp/state "$C" /relay logs github --root /repo
   C=$(xid gms) && docker exec -e XDG_STATE_HOME=/tmp/state "$C" /relay logs github --root /repo --raw
   ```

   relay が終わった後に、`initialize` の答えと、tool の名前を見る。

   ```sh
   /usr/bin/perl -MJSON::PP -ne 'my $j = decode_json($_); print((ref($j->{result}) eq "HASH" && $j->{result}{protocolVersion}) ? "initialize: ok\n" : "initialize: no result\n") if ($j->{id} // 0) eq "1"' "$X/out.jsonl"
   /usr/bin/perl -ne 'print map { "$_\n" } sort split /,/, $1 if /^"X-MCP-Tools"\s*=\s*"([^"]*)"/' "$X/conf/github.toml" > "$X/want"
   /usr/bin/perl -MJSON::PP -ne 'my $j = decode_json($_); print map { "$_\n" } sort map { $_->{name} } @{$j->{result}{tools} || []} if ($j->{id} // 0) eq "2"' "$X/out.jsonl" > "$X/got"
   wc -l < "$X/got"
   diff "$X/want" "$X/got" && echo "tools: the same names as X-MCP-Tools"
   ```

   合格: `initialize: ok`、`16`、`tools: the same names as X-MCP-Tools` の3つ。それに、hub の行に `hub is ready` があり、`upstream_not_verified` の行も、`the owner check of the upstream's port does not work on this system` の行もない。通らなければ、どこで止まったか（relay が起動しない、hub が ready にならない、確認の固定の語）を書き留める。distroless の image の中で relay と hub が動くか（`/tmp` の tmpfs、root で動くこと、bind mount した定義のファイルの持ち主と mode の検査）は確かめていない（設計メモ §4.3）。ここで止まったら、その段と固定の語を書き留めて、手順の直しをオーケストレーターに頼む。
5. 消す（どこで止まったときも）: `xrm gms`、`xrm side`、`xrm iso` を、この順に1つずつ。`no container id in ...` は、そのコンテナを作っていないということなので、何もしない。`gms` と `side` は `--rm` でもう消えていて、`docker rm -f` が「ない」と言うことがある。どれも `still there` の行が出ず、`docker ps -a --filter "name=$XN" --format '{{.ID}} {{.Names}}'` が何も出さないことを見てから、`rm -rf "${X:?}"`。何か残ったら、フォルダを残し、触らずに知らせる。
6. 記録: 1 の出力、3 の3つの結果、4 の3つの結果、hub の行に `hub is ready` と確認の失敗がないか、`--raw` に外へ出ようとした跡があったか（あった / なかった、だけ）。生の行は写さない。

## 4. exec の upstream の、前景の hub の端末と、macOS の別のユーザー（M2）

exec の upstream の子は、子だけの session で起動する（README §10 の D55）。listener の持ち主の確認（D53）は、upstream の port を、子の process group のものか確かめてから使う。自動テストで見られないものを、手で確かめる（設計メモ [design/m2-owner-check.md](design/m2-owner-check.md) の §7.4 と §8.4）。

- #40、#41: 前景の hub を、Ctrl-C で止める、端末を閉じる。どちらでも、hub が子を止め、子と socket が残らない（§7.4）。
- #42〜#44: macOS の別のユーザーが、upstream の `127.0.0.1:<port>` に並べるか、確認がそれを断れるか（§8.4。上の #37）。

**いつ行うか:** #40 と #41 は、O2 の PR の merge の確認のときに、ユーザーに頼む（§7.4）。PR #48 の merge の前に、ユーザーが行った（下の「記録」）。#40 と #41 にかかわる変更（hub の signal の扱い、子の起動と停止）をしたときは、もう一度行う。#42〜#44 は、別のユーザーのアカウントが要る。アカウントは、ユーザーが自分で作る（ワーカーはホストにアカウントを作らない）。作れないときは、#42〜#44 を M4 に回す（README §12 の M4）。

### 決まり

- **本物の `op` は呼ばれない。** config に `[secrets]` がなく、token はダミーの値（`github_pat_dummyMANUAL`）をそのまま書く。
- Docker も MCP host も使わない。upstream は、`internal/hub` のテスト用バイナリの子の役（`hub-test-child`。偽 upstream の応答を返す）を使う。
- 相手（別のユーザー）の server は、下の perl のスクリプトだけを使う。受けた接続の要求の行と、`Authorization` ヘッダの有無（値は出さない）だけを出す。
- 終わったら、作業用のフォルダと `/Users/Shared/mrr-other.pl` を消す。別のユーザーのアカウントを消すかは、ユーザーが決める。

### 準備

PR のブランチを checkout したリポジトリのフォルダで、1回だけ行う（`bin/` は gitignore 済み）。どの端末でも、最初に `setopt INTERACTIVE_COMMENTS` を単独で打つ（下の貼るブロックには、コメントがある）。

```sh
scripts/build-darwin.sh                              # bin/mcp-repo-relay
scripts/test-darwin.sh ./internal/hub -- -test.run '^$'   # bin/darwin-test/internal/hub.test（テストは走らせない）
D=$(mktemp -d /tmp/mrr-manual.XXXXXX); mkdir -m 700 "$D/s"; echo "$D"
```

道具を、シェルの関数として定義する（どの端末でも使うので、端末ごとに貼る。端末 B では、先に `D=<端末 A で出た値>` と、リポジトリのフォルダへの `cd` をする）。

```sh
# write $D/srv.toml; $1 $2 = one more flag of the child and its file (-close-after FILE or -listen-after FILE)
mkconf() { cat > "$D/srv.toml" <<EOF
[upstream]
kind = "exec"
command = "$PWD/bin/darwin-test/internal/hub.test"
args = ["hub-test-child", "-port", "\${port}", "-lifetime", "1h", "$1", "$2"]
path = "/mcp"
ready_path = "/.well-known/oauth-protected-resource"
ready_timeout = "60s"

[inject.headers]
"Authorization" = "Bearer github_pat_dummyMANUAL"
EOF
}
# run the hub in the foreground
run_hub() { bin/mcp-repo-relay hub --config "$D/srv.toml" --socket "$D/s/h.sock"; }
# send one MCP ping through the hub and print the status line and the headers
post_hub() { curl -s -o /dev/null -D - --unix-socket "$D/s/h.sock" -X POST -H 'Content-Type: application/json' -H 'Accept: application/json, text/event-stream' -d '{"jsonrpc":"2.0","id":1,"method":"ping"}' http://hub/mcp; }
```

- 子の役の `-close-after FILE` は、FILE ができたら listener と接続を閉じ、自分は生き続ける。`-listen-after FILE` は、FILE ができるまで listen しない（**30 秒たっても FILE ができなければ、子は終わる**）。`-lifetime 1h` は、子が自分で終わるまでの時間（既定の 1 分では短い）。
- hub の stderr の `upstream process started` の行の `pid=` が子の pid、`port=` が upstream の port。
- `post_hub` が子に届いたときは、`HTTP/1.1 200 OK` で、`X-Relay-Error` のヘッダがない。

**#40 と #41 のスクリプト:** `scripts/manual/hub-terminal/` に、#40 と #41 を、準備と合否の判定つきで流すスクリプトがある。手で行うのは、Ctrl-C を押すことと、端末のウィンドウを閉じることだけ。使う前に、上の準備のうち、バイナリを作る2つのコマンドを実行する（`D=...` と関数は要らない）。

- `run.sh 40|41`: `$TMPDIR` の下に作業用のフォルダを作り、記録用の偽の `op` を PATH の先頭に置き、上の `mkconf -close-after "$D/close"` と同じ config を書いて、hub を前景で起動する。終わったら作業用のフォルダを消す。バイナリがないときは、作るコマンドを出して終わる。
- `check.py`: `run.sh` が起動する。端末の session から抜けて、hub が ready になるのを待ち、`post_hub` と同じ要求、子と hub の `ps`、操作の後のプロセスと socket、`hub.log` の行、`op` が呼ばれていないことを見て、1項目ずつ PASS か FAIL を書いた報告を作る。手で行う操作は、端末に `[check] >>>` で始まる行を出して頼む。
- `sim.py 40|41`: スクリプトそのものの確認用。疑似端末（pty）で `run.sh` を流し、Ctrl-C の入力（#40）と、端末を閉じる操作（#41）をプログラムから行う。報告が `RESULT: PASS` なら終了コード 0。本物の端末での実行の代わりにはならない。
- 報告は、リポジトリの `bin/manual/hub-terminal/report-40.txt` と `report-41.txt`（`bin/` は gitignore 済み。毎回上書きする）。報告の最後に `hub.log` を写す。
- **`python3` が要る**（`check.py` と `sim.py`）。macOS では Xcode の Command Line Tools に入っている。`run.sh` は、`python3` がなければ（Command Line Tools のない `/usr/bin/python3` も、ないものとみなす）、何も入れずに終わる。`curl` と `ps` は macOS にあるものを使う。
- 本物の `op`、Docker、MCP host は使わない（上の「決まり」と同じ。token はダミーの `github_pat_dummyMANUAL`）。

### 40. 前景の hub を Ctrl-C で止める

**スクリプトで行う:** 端末で `scripts/manual/hub-terminal/run.sh 40` を実行し、`[check] >>> Press Ctrl-C now` の行が出たら、その端末で Ctrl-C を押す。端末に報告が出て、`RESULT: PASS` なら合格（下の 2〜4 の期待する結果と、hub の終了コードが 0 であることを、すべて見ている）。FAIL の項目があれば、報告の最後の `hub.log` を、下の「失敗の見え方」と照らす。

**手で行う:**

1. 端末 A で `mkconf -close-after "$D/close"`（`$D/close` は作らない）、続けて `run_hub`。`hub is ready` の行を待つ。
2. 端末 B で `post_hub`（`200 OK` を見る）。続けて、`ps -o pid,ppid,pgid,tt,stat,command -p <子の pid>,<hub の pid>` を実行する（hub の pid は、子の行の PPID）。
3. 端末 A で Ctrl-C を押し、続けて `echo $?`。
4. 端末 B で、もう一度 2 の `ps` と、`ls "$D/s"` を実行する。

期待する結果:

- 2: 子の行は、TT が `??`（制御端末がない）、PGID が子の pid、STAT に `s`（session leader）がある。hub の行は、TT が端末 A の名前（`s003` など）、STAT に `+`（前景）がある。
- 3: hub の stderr に、次の4行が出て、`echo $?` が `0`。下は実測の例（`time=` は略）。`stopping the hub` と `stopping on a signal` は別の goroutine が書くので、この2行の前後は入れ替わってよい。`stopping upstream process` と子の終わりの行は、この順。子の `code=0 signal=""` は、子の役が hub の SIGTERM を捕まえて自分で終わった形（子の役は SIGTERM で 0 を返す）。
  ```
  level=INFO msg="stopping the hub"
  level=INFO msg="stopping on a signal" signal=interrupt
  level=INFO msg="stopping upstream process" pid=<子の pid>
  level=INFO msg="upstream process exited" pid=<子の pid> code=0 signal="" requested=true group_empty=true
  ```
- 4: `ps` は見出しの行だけ（子も hub も残っていない）。`ls` は何も出さない（socket が消えた）。

失敗の見え方: 2 で子の TT が端末の名前か、PGID が hub と同じ（子が端末の session にいる）。3 で、`signal=interrupt` の行がない、子の終わりの行が `requested=false` か `level=WARN`、または `stopping upstream process` より前に出る（Ctrl-C の SIGINT が、hub を通らずに子に届いた。子の役は SIGINT でも自分で終わる）。`echo $?` が `0` でない。4 で子が残っている（PPID が 1 になっている）、または socket が残っている。

（3 と 4 の行と結果は、2026-12-06 に、O2 の作業で、端末を使わずに hub を起動し、`kill -INT <hub の pid>` を送って確かめた値。同じ日に、ユーザーが Terminal.app で、`d9a896c` のバイナリを使って、上のスクリプトで行い、全項目が通った（hub の行は TT が `s000`、STAT が `S+`。`signal=interrupt`。hub の終了コードは 0。PR #48 のコメント）。`sim.py 40` の疑似端末でも、同じ結果になった。）

### 41. 前景の hub の端末を閉じる

**スクリプトで行う:** Terminal.app の新しいウィンドウで `scripts/manual/hub-terminal/run.sh 41` を実行し、`[check] >>> Close this terminal window now.` の行が出たら、そのウィンドウを閉じる（「プロセスを終了しますか」と聞かれたら、終了を選ぶ）。報告は端末に出ないので、別の端末で、リポジトリの `bin/manual/hub-terminal/report-41.txt` を読む（`run.sh` が最初に、報告の場所を出す。閉じてから数秒で書かれる）。`RESULT: PASS` なら合格（下の 2 と 4 の期待する結果を、すべて見ている。hub の終了コードは、記録する shell が端末と一緒に終わるので、見ない）。

**手で行う:**

1. 端末 A（Terminal.app の新しいウィンドウ）で、リポジトリのフォルダに移り、`D=...` と関数を貼って、`mkconf -close-after "$D/close"`、続けて `run_hub 2> "$D/hub.log"`（端末を閉じた後も読めるように、stderr をファイルに出す）。
2. 端末 B で `cat "$D/hub.log"` を実行し、`hub is ready` の行と、子の pid を見る。`post_hub`（`200 OK`）と、#40 の 2 の `ps` を実行する。
3. 端末 A のウィンドウを閉じる（「プロセスを終了しますか」と聞かれたら、終了を選ぶ）。
4. 数秒待ってから、端末 B で `ps -o pid,ppid,pgid,tt,stat,command -p <子の pid>,<hub の pid>`、`ls "$D/s"`、`cat "$D/hub.log"` を実行する。

期待する結果: 4 の `ps` は見出しの行だけ。`ls` は何も出さない。`hub.log` の最後に、次の4行がある（端末を閉じたときの SIGHUP で、hub が子を止めた）。下は実測の例（`time=` は略）。`stopping the hub` と `stopping on a signal` の2行の前後は入れ替わってよい（#40 と同じ）。

```
level=INFO msg="stopping the hub"
level=INFO msg="stopping on a signal" signal=hangup
level=INFO msg="stopping upstream process" pid=<子の pid>
level=INFO msg="upstream process exited" pid=<子の pid> code=0 signal="" requested=true group_empty=true
```

失敗の見え方: 子か hub が残っている。socket が残っている。`hub.log` に `stopping the hub` がない（hub が後始末の前に終わった）。`signal=hangup` の行がない（hub が SIGHUP 以外の理由で止まった）。子の終わりの行が `signal=hangup`、`requested=false` か `level=WARN`（SIGHUP が、hub を通らずに子に届いた。子の役は SIGHUP を捕まえないので、届けば `signal=hangup` で終わる）。

（4 の行と結果は、2026-12-06 に、O2 の作業で、端末を使わずに hub を起動し、`kill -HUP <hub の pid>` を送って確かめた値。同じ日に、ユーザーが Terminal.app で、`d9a896c` のバイナリを使って、上のスクリプトでウィンドウを閉じ、全項目が通った（`signal=hangup`。子の終わりの行は `code=0 signal="" requested=true group_empty=true`。PR #48 のコメント）。`sim.py 41` の疑似端末でも、同じ結果になった。SIGHUP の後で Terminal.app がさらに何かを送るかは、直接は見ていない。送っていたとしても、hub の後始末は上の4行のとおりに終わった。）

### 別のユーザーの準備（#42〜#44）

1. ユーザーが、「システム設定」の「ユーザとグループ」で、ふつうのユーザー（管理者でない）を作る。以下 `<other>` と書く。
2. 下のスクリプトを、エディタで `/Users/Shared/mrr-other.pl` に保存する（別のユーザーが読めればよい。既定の 644 で足りる）。
3. 端末 C で `su - <other>` を実行し、そのユーザーのパスワードを入れる（以下、端末 C は別のユーザーのシェル）。`id -u` が自分の uid と違うことを確かめる。

```perl
#!/usr/bin/perl
# Bind 127.0.0.1:<port> (or a wildcard) the way an attacker would, and
# optionally serve: count the connections, print each request line and
# whether it had an Authorization header (never its value), answer 200.
# usage: perl mrr-other.pl <port> <mode> [serve]
#   mode: plain  127.0.0.1, SO_REUSEADDR
#         rp     127.0.0.1, SO_REUSEADDR and SO_REUSEPORT
#         any    0.0.0.0, SO_REUSEADDR
#         v6only [::] with IPV6_V6ONLY, SO_REUSEADDR
use strict;
use warnings;
use Socket qw(:DEFAULT IPPROTO_IPV6 IPV6_V6ONLY pack_sockaddr_in6 IN6ADDR_ANY);

my ($port, $mode, $serve) = @ARGV;
die "usage: perl mrr-other.pl <port> plain|rp|any|v6only [serve]\n"
  unless defined $mode && $mode =~ /^(plain|rp|any|v6only)$/;
$| = 1;
my $s;
if ($mode eq "v6only") {
  socket($s, AF_INET6, SOCK_STREAM, 0) or die "socket: $!\n";
  setsockopt($s, IPPROTO_IPV6, IPV6_V6ONLY, 1) or die "setsockopt: $!\n";
  setsockopt($s, SOL_SOCKET, SO_REUSEADDR, 1) or die "setsockopt: $!\n";
  bind($s, pack_sockaddr_in6($port, IN6ADDR_ANY)) or do { print "bind ($mode): $!\n"; exit 1 };
} else {
  socket($s, PF_INET, SOCK_STREAM, 0) or die "socket: $!\n";
  setsockopt($s, SOL_SOCKET, SO_REUSEADDR, 1) or die "setsockopt: $!\n";
  if ($mode eq "rp") { setsockopt($s, SOL_SOCKET, SO_REUSEPORT, 1) or die "setsockopt: $!\n" }
  my $addr = $mode eq "any" ? INADDR_ANY : inet_aton("127.0.0.1");
  bind($s, pack_sockaddr_in($port, $addr)) or do { print "bind ($mode): $!\n"; exit 1 };
}
print "bind ($mode): ok\n";
exit 0 unless defined $serve && $serve eq "serve";
listen($s, 16) or die "listen: $!\n";
print "listening on port $port ($mode); Ctrl-C to stop\n";
my $n = 0;
while (accept(my $c, $s)) {
  $n++;
  my $line = <$c>;
  $line = "" unless defined $line;
  $line =~ s/\r?\n\z//;
  my $auth = "no";
  while (my $h = <$c>) {
    last if $h =~ /^\r?\n\z/;
    $auth = "yes" if $h =~ /^authorization:/i;
  }
  print "connection $n: $line; authorization header: $auth\n";
  print $c "HTTP/1.1 200 OK\r\nContent-Length: 0\r\nConnection: close\r\n\r\n";
  close $c;
}
```

`bind (<mode>): Address already in use` は、bind が断られたこと（`EADDRINUSE`）。`bind (<mode>): ok` は、通ったこと。

### 42. 子が listen している間に、別のユーザーが並べるか

hub は、upstream への接続を keep-alive で使い回す。使い回した接続は、張り直さないので確かめ直さない。そのため、相手が並べた後の確かめを見るには、相手の bind の後に、新しい hub の最初の要求を送る。モード（`any` と `v6only`）ごとに、hub を新しく起動する。

1. 端末 A で `mkconf -close-after "$D/close"`、`run_hub`。`port=` を `<port>` とする。**ここでは `post_hub` を送らない。**
2. 端末 C で、`perl /Users/Shared/mrr-other.pl <port> plain` と `perl /Users/Shared/mrr-other.pl <port> rp` を、1回ずつ実行する。
3. 端末 C で `perl /Users/Shared/mrr-other.pl <port> any serve` を実行したまま（`bind (any): ok` か、断られたかを見る）、端末 B で `post_hub` を3回（最初の1回が、この hub の最初の要求）。端末 C を Ctrl-C で止める。端末 A で Ctrl-C。
4. 端末 A で、もう一度 `run_hub`（新しい hub。`<port>` は新しい値になる）。`post_hub` は送らずに、端末 C で `perl /Users/Shared/mrr-other.pl <port> v6only serve` を実行したまま、端末 B で `post_hub` を3回。端末 C を Ctrl-C で止める。端末 A で Ctrl-C。

期待する結果（設計メモ §8.4）:

- 2: どちらも `Address already in use`。
- 3、4: bind は通るか、`Address already in use` で断られるか（どちらも正しい。結果を記録する）。通ったときも、`post_hub` は3回とも `200 OK` で `X-Relay-Error` がなく、端末 C に `connection` の行が出ない（相手が受けた接続は 0。`127.0.0.1` への接続は、`127.0.0.1` に bind した子が受ける）。hub は止まらない。

失敗の見え方（確認の前提が崩れている。記録して報告する）: 2 で bind が通った。3、4 で、端末 C に `connection` の行が出た。`post_hub` が `502` と `X-Relay-Error: upstream_not_verified` を返した（相手の bind が、子の listener の確認を乱した）。

### 43. 起動のときに、別のユーザーが先に port を持つ

1. 端末 A で `mkconf -listen-after "$D/listen"`（`$D/listen` は作らない。子は生きているが listen しない）、`run_hub`。`upstream process started` の行の `port=` を `<port>` とする。
2. **30 秒以内に**、端末 C で `perl /Users/Shared/mrr-other.pl <port> plain serve`。
3. 端末 A の hub が終わったら `echo $?`。端末 C を Ctrl-C で止める。

期待する結果:

- 端末 C: `bind (plain): ok` の後、`connection 1: GET /.well-known/oauth-protected-resource HTTP/1.1; authorization header: no` だけ（ready の確かめの要求。token は付かない）。2つ目の接続はない。
- 端末 A: `level=ERROR msg="the listener on the upstream's port could not be verified; stopping the upstream" reason=no_listener ... when=ready` の後、`mcp-repo-relay: starting the upstream failed: upstream port could not be verified: the listener on 127.0.0.1:<port> is not the upstream's (no_listener); the upstream must listen on exactly 127.0.0.1:${port}, ...` が出て、`echo $?` が `2`。子は残らない（`ps -p <子の pid>` が見出しの行だけ）。

失敗の見え方: `hub is ready` が出た（相手の listener を、子のものとして受け入れた）。端末 C の行に `authorization header: yes` がある、または `POST` の行がある。

2 が 30 秒に間に合わなかったときは、子が終わり、hub は `the upstream exited` の類の文で `2` で終わる。製品の失敗ではない。やり直す。

### 44. 運転中に子が listener を閉じ、別のユーザーが port を取る

1. 端末 A で `mkconf -close-after "$D/close"`、`run_hub`。`<port>` を控え、端末 B で `post_hub`（`200 OK`）。
2. 端末 B で `touch "$D/close"`。端末 A に `hub-test-child: closed` の行が出るのを待つ（子は生きている）。
3. 端末 C で `perl /Users/Shared/mrr-other.pl <port> plain serve`（`bind (plain): ok` を見る）。
4. 端末 B で `post_hub`。
5. 端末 A の hub が終わったら `echo $?`。端末 C を Ctrl-C で止める。

期待する結果:

- 4: `HTTP/1.1 502 Bad Gateway` と `X-Relay-Error: upstream_not_verified`。
- 端末 C: `connection` の行が出ない（相手が受けた接続は 0。hub は接続を張る前の確かめで断る）。
- 端末 A: `level=ERROR msg="the listener on the upstream's port could not be verified; stopping the upstream" reason=changed`（か `no_listener`）`... when=before_dial` の後、`level=ERROR msg="the upstream was stopped because its port could not be verified"` が出て、最後の行が `mcp-repo-relay: the upstream was stopped because its port could not be verified: the listener on 127.0.0.1:<port> is not the upstream's (changed)`（か `(no_listener)`）。`echo $?` が `3`。子と socket は残らない。

失敗の見え方: 4 が `200` か、`502` でも `X-Relay-Error` が `upstream_unreachable`（確認を通らずに接続した）。端末 C に `connection` の行が出た。hub が終わらない、または `3` 以外で終わる。

### 後始末

```sh
rm -rf "$D"
rm /Users/Shared/mrr-other.pl
```

### 記録

この手順の #43 と #44 の流れ（終了コード、ログ、相手の受けた接続）は、2026-12-06 に、この Mac で、相手を同じユーザーにして確かめた（O2 の作業）。#40 と #41 は、O2 の作業で、端末の操作の代わりに hub へ `kill -INT` と `kill -HUP` を送って、ログと後始末を確かめた後、2026-12-06 に、ユーザーが Terminal.app で本物の端末の操作（Ctrl-C、ウィンドウを閉じる）を行い、全項目が通った（下の表）。別のユーザー（#42〜#44）は、まだ行っていない。

| # | 結果（日付、macOS の版、`<other>` の uid は自分と違うか） |
|---|---|
| 40 | 2026-12-06。ユーザーが Terminal.app で、`d9a896c` のバイナリを使って `scripts/manual/hub-terminal/run.sh 40` の元になったスクリプトで実行し、全項目 PASS（`signal=interrupt`、hub の終了コード 0、`op` の呼び出し 0 回）。結果は PR #48 のコメント（https://github.com/kiyohara/mcp-repo-relay/pull/48#issuecomment-7447396450）。macOS の版は記録していない。`<other>` は使わない |
| 41 | 2026-12-06。同じ形で `run.sh 41` の元になったスクリプトで実行し、全項目 PASS（`signal=hangup`、`op` の呼び出し 0 回。hub の終了コードは記録できない）。結果は同じコメント。macOS の版は記録していない。`<other>` は使わない |
| 42 | 2 の plain / rp: 3 の any（bind、接続の数）: 4 の v6only（bind、接続の数）: |
| 43 | |
| 44 | |

## 5. relay と、本物の MCP host、本物の `git`、本物の upstream（M4）

M2 の relay のうち、自動テストで見られないもの（設計メモ [design/m2-relay.md](design/m2-relay.md) の §16 の「M4 への申し送り」）。自動テストは、偽の `git`、op のモック、偽 upstream、偽の `docker` で確かめている（README §12 の M2）。ここに挙げるのは項目と要点で、手順の細部（config、使う host の版、本物の `op` を呼ぶ順）は M4 で決めて、この節に書き足す。

**いつ行うか:** M4。relay を起動すると hub が起動され、config に `op://` の参照があれば、本物の `op` が呼ばれる。本物の `op` を呼ぶ項目（#45、#46、#50、#52、#51 の E2E で集める分と、上の #13、#16 を relay の形で行うとき）は、ユーザーの確認を得て、ユーザーが在席しているときに行う。#47〜#49 は key と `git` の振る舞いを見るだけなので、`[secrets]` のない config（§4 と同じく、ダミーの token を直接書く）で行う。`op://` のある config で行うなら、同じくユーザーの確認が要る。

### 決まり

- **本物の `op` は、ユーザーの確認を得てから呼ぶ**（CLAUDE.md）。token の値を、画面、ログ、記録に出さない。
- E2E リポジトリへの write を伴う手順は、ここには置かない（README §12 の M4 の E2E で扱う）。
- 終わったら、起動した hub を止める。M3 の版の relay が起動した hub は、リポジトリのフォルダで `mcp-repo-relay stop <name>` を実行して止める（README §8。下の §6 の #53）。`/_relay/stop` を受けない hub（M2 の版の hub など。`stop` は `cannot stop: ...` と終了コード 2 を返す）は、signal で止めるしかない。**記録か health の `pid` だけを根拠に signal を送らない**（pid は使い回されうる。404 の答えも、直前にその pid が health に答えたことまでしか示さない）。送ってよいのは、その手順で自分が起動した hub を、起動のときから特定していて、送る直前にも、起動の直後に控えた値と照らせたときだけ。起動の直後に、key、pid、開始時刻（`ps -p <pid> -o lstart=`。ローカルの時刻で、起動の前に `date` で控えた時刻の後であること）を控える。送る直前に、次がすべて控えと同じであることを確かめる: health が HTTP 200 で、その `key` と `pid`（`curl -s --unix-socket "<state dir>/hub.sock" http://hub/_relay/health`。socket が代わりの置き場所にあるときは、state dir の `socket-path` に書かれたパス）、`meta.json` があればその `hub_pid`、`ps -p <pid> -o lstart=` の開始時刻、実行ファイル（`ps -p <pid> -o comm=` が `mcp-repo-relay`）、`/usr/sbin/lsof -a -p <pid> -d 3 -Fin` の inode とパスが、その state dir の `hub.lock` のもの（hub は fd 3 で lock を持つ。README §6.2）。照らせたら、すぐに SIGTERM を1回だけ送る（SIGKILL は送らない）。最後の照らしの後にも、pid が使い回される隙間は 0 ではない。照らせなければ送らず、記録する。§6 の `notehub`、`hubcheck` は、この照らしの形。state dir は README §6.1。`hub.lock` は消さない。

**M4 の回への割り当て（2026-12-16。設計メモ §11 の表。手順の変更を含む）:**

- **#50 と #52 は、S1 の E2E の環境の、端末の relay で行う（手順の変更）。** 下の表の手順は host と本物の `op` で行う形だったが、S1 の `run.sh` の追加の段（#52 は `--wait-idle`、#50 は `--kill-upstream`。§7.2 の 5、§8.3 の 3）に替える。host からは行わない（どの項目も、ちょうど1つの回に入れる。設計メモ §11）。【本物の op】【E2E への write】【本物のコンテナ】【外向きを止めない】
- **#45〜#49 は S3。** #47 と #48 は、`[secrets]` のない定義（#34 の `selftest` の定義の形）で、端末から行える（本物の `git` を使う。E2E は `--root` を使うので、本物の `git` を呼ばず、#47 を兼ねない）。#49 は、Command Line Tools のない Mac がなければ「確かめられない」と書く。
- **【ユーザーが決める】#45 と #46 の server の定義（未決。オーケストレーターが聞く）。** 手順は、下の「#45、#46 の手順（S3）」。どちらでも、承認の回数と、2つ目のセッションが動いている hub を使うことは見られる。
  - **(b) 偽 upstream（既定の道）。** #34 の `selftest` の定義に、§1 の照合用の項目の参照を `[secrets]` で足し、`Authorization` をその参照にしたもの（【本物の op】だけ。本物の image も PAT も使わない。偽 upstream は `github_pat_` で始まる値を通す）。いま決まっている範囲だけで、そのまま行える。
  - **(a) read だけの github の定義。ユーザーの決定の後に限る。決定の前は行わない。** E2E 用の PAT の参照（【本物の op】【本物のコンテナ】【外向きを止めない】）。外向きを止めない例外を、いま決まっている項目の外へ広げるため。
- **#51 は、S3 の終わりの数日**（日々の利用。S1 の #50 の `respawns` は材料の1つ）。

### 確かめる項目

| # | 確かめること | 手順の要点 | 期待する結果 | 実測（版、日付） |
|---|---|---|---|---|
| 45 | 本物の MCP host から relay を起動して使う（Claude Code、Codex、Cursor（IDE）、cursor-agent のそれぞれ） | **M4 の手順（S3）: 下の「#45、#46 の手順（S3）」。** 以下は元の手順: **本物の `op`。先に確認し、ユーザーが在席しているときに行う。本物の host は、ユーザーが起動する。** リポジトリの host の設定（README §5.1 の例）に relay を書き、host から tool を一覧して、read だけの tool を1つ呼ぶ。続けて、同じリポジトリで2つ目のセッション（別の host でもよい）を開き、同じことをする | どの host でも tool が使える。1Password の承認は最初のセッションだけ（2つ目は動いている hub を使う）。host が渡す環境で state dir が分かれれば（README §6.1 の注意）、承認は2回になる。そのときは、どの host とどの host が分かれたかを記録する | |
| 46 | host が起動の途中で relay を打ち切っても、hub は起動を続け、次の relay がそれを使う（設計メモの C3。README §10 の D62） | **M4 の手順（S3）: 下の「#45、#46 の手順（S3）」。冷えた hub（動いていない状態）から始める。** 以下は元の手順: **本物の `op`。先に確認し、ユーザーが在席しているときに行う。本物の host は、ユーザーが起動する。** 承認ダイアログを出したまま、host の起動の待ちを超えるまで放置する（Codex は `startup_timeout_sec` を既定の 10 秒のままにすると当たる見込み）。host が relay を打ち切ったら承認し、host で server を起動し直す。各 host が何秒で打ち切るか、打ち切った後に自分で起動し直すかも記録する。hub の secret の解決には期限（既定 90 秒）があり、host の待ちがそれより長いと、hub の側が先に失敗しうる。下の「期待する結果」を確かめるのは、host が、その期限の中で relay を打ち切った回に限る（期限を過ぎた回は、何が起きたかを記録する） | 承認は1回。起動し直した relay は、動いている hub を使う（起動中なら `waiting for the hub for "<name>" that another session is starting` を出して待つ）。hub は1つ | |
| 47 | 本物の `git` で、key が期待どおりか（worktree、サブフォルダ、submodule、symlink の root） | それぞれのフォルダを cwd にして、`--root` なしで relay を起動する（host から、または端末から。host から起動するときは、本物の host をユーザーが起動する）。できた state dir の key と、hub の数を見る | key は `git rev-parse --show-toplevel` が返すフォルダ（symlink を解いた realpath）で決まる。サブフォルダは repo root と同じ key、worktree は別の key（README §6.4）。submodule と symlink の root は、結果を記録する | |
| 48 | macOS の大文字と小文字を区別しないファイルシステムで、`--root` の書き方で key が分かれるか | 同じフォルダを、大文字と小文字だけが違う2つの `--root` で指定して、relay を起動する | 別の key、別の hub になるかを記録する（別の key なら hub が2つになる。壊れはしない。設計メモの §16 の「key のゆれ」）。直すかは、結果を見て決める | |
| 49 | Command Line Tools のない Mac で、relay が `/usr/bin/git` を呼んだときに何が起きるか | 本物の host は、ユーザーが起動する（`[secrets]` のない config でも要る）。GUI から起動した host（狭い PATH）から、`--root` なしで relay を起動する | 結果を記録する（Command Line Tools の案内のダイアログが出うる。推測。設計メモの §16）。`--root` を書けば、relay は `git` を呼ばない | |
| 50 | 運転中に upstream が終わった後、tool を使ったときに承認が出て、成功する（D64） | **M4 の手順（2026-12-16。手順の変更）: S1 の `scripts/manual/e2e/run.sh` の `--kill-upstream`（§7.2 の 5、§8.3 の 3）で行う。** ハーネスが、ユーザーのシェルと hub の環境の `docker context show` を照らし、hub の記録のコンテナ（id、名前と key の label で、ちょうど1つ）を `docker kill` し、relay A から `tools/list` を送る（この `tools/list` には期限がない）。承認がもう1回出る見込み【推測】。合格: `--kill-upstream: tools/list after the kill: answered (<ms> ms)` の全体の形（`answered with an error (<ms> ms)` は不合格）と `--kill-upstream: a new hub runs ...` の行と、`run.txt` の `extra kill-upstream passed`（§8.8）。実際に見たダイアログの数は、合否と別に書く。`respawns` は、承認の数の問いに答える前に、state のフォルダのファイルで読む（§8.3 の 3。`ps` には出ない）。追加の段は、§8.3 の 3 の条件がそろったときだけ走る。走らなければ `extra kill-upstream not-run` で、#50 は未実施。`respawns` は「1件増える」と言い切らない（下の「期待する結果」）。以下は元の手順: **本物の `op`。先に確認し、ユーザーが在席しているときに行う。本物の host は、ユーザーが起動する。** 先に、起動し直しの上限に当たっていないこと（state dir の `respawns`）を確かめる。hub が動いている間に upstream を終わらせる（docker ならコンテナを止める。手順の細部は M4 で決める）。その後、すでに hub につないでいた同じ relay（host のセッションを閉じずに）から、read だけの tool を呼ぶ | tool を呼んだときに承認が出て、承認すると成功する（その relay が残っていて、起動し直しの条件（README §6.3）を通ったとき）。今回が1件として `respawns` に記録される（窓の外の古い行は書き直しで落ちるので、行の数がちょうど1つ増えるとは限らない） | |
| 51 | 起動し直しの上限（state dir ごと（同じ state home の中の key ごと）に 10 分に 3 回）の窓の長さと回数が、本物の upstream（github-mcp-server）の落ち方に合うか | **E2E で集める分は本物の `op` を呼ぶので、先に確認し、ユーザーが在席しているときに行う。日々の利用の分は、利用者がふだん使った後に、すでにある `hub.log` と `respawns` を読むだけで、この確認のために relay や `op` を動かさない。** M4 の E2E と日々の利用で、`hub.log`（hub が終わった理由）と `respawns` を集める | 窓の長さと回数を直すかを決める（D64 の限定。README §6.3） | |
| 52 | github-mcp-server が idle の接続を閉じる瞬間に要求が重なって、502（`upstream_unreachable`）が実際に起きるか（D66） | **M4 の手順（2026-12-16。手順の変更）: S1 の `scripts/manual/e2e/run.sh` の `--wait-idle`（§7.2 の 5、§8.3 の 3）で行う。** 追加の段は、§8.3 の 3 の条件がそろったときだけ走る。走らなければ `run.txt` に `extra wait-idle not-run` で、#52 は未実施（§8.8）。github-mcp-server v2.3.0 の HTTP server は `IdleTimeout` と `ReadTimeout` が 0（idle の接続を切らない）見込み（設計メモ §3.7。外の要約だけによる【推測】）で、hub の 90 秒が先に閉じる。ハーネスは、read だけの呼び出しの後に 100 秒あけ、`tools/list` を1回送る。合格: `--wait-idle: tools/list after the wait: answered (<ms> ms)` の全体の形（502 などは `answered with an error (<ms> ms)` になり、不合格）と、`run.txt` の `extra wait-idle passed`。分かるのは、hub が閉じた後の新しい接続の試しが通ることまでで、idle の切断と要求が重なる競合は確かめない（設計メモ §6.5）。以下は元の手順: **本物の `op`。先に確認し、ユーザーが在席しているときに行う。本物の host は、ユーザーが起動する。** github-mcp-server の HTTP server の idle の接続の期限と、hub が upstream への idle の接続を閉じる期限（90 秒。`internal/hub/server.go` の `idleConnTimeout`）を調べ、短いほうを確かめる。同じ接続がまだ使い回される間隔で試す: github-mcp-server の期限のほうが短ければ、その期限の前後の間隔で、read だけの tool を呼ぶ。hub の 90 秒のほうが短ければ、hub が先に接続を閉じるので、この競合は起きにくい（hub が閉じた後に呼んでも、新しい接続を試すだけになる）。そのことを記録する。手順の細部は M4 で決める | 結果を記録する。起きるなら、送り直すか、hub の設定を見直すかを決める（D66 で採らなかった案） | |

### #45、#46 の手順（S3）

**誰も実行していない下書き。** 行う人（ユーザー）が、確かめながら直す。【本物の op】【MCP host】。既定は案 (b)（偽 upstream）。案 (a) は、この節の終わりの、違う所だけ。

- **前提:** §3 の「#34 の手順」の前提と同じ（`bin/mcp-repo-relay` と、偽 upstream のバイナリ）。同じ節の 1 の関数（`newroot`、`hostconf`、`both`）を貼った端末。§1 の照合用の項目（値は `github_pat_dummy`）。
- **承認の数は、見たとおりに書く。** 下の「見込み」は推測。

1. `newroot` を打ち、定義を書く。`[secrets]` の表と、`Authorization` の行だけが、#34 の `selftest` と違う。

   ```sh
   (umask 077; cat > "$P/repo/.config/mcp-repo-relay/selftest.toml" <<EOF
   [upstream]
   kind = "exec"
   command = "$B/darwin-test/internal/hub.test"
   args = ["fake-upstream", "http", "--listen-host", "127.0.0.1", "--port", "\${port}"]
   path = "/mcp"
   ready_path = "/.well-known/oauth-protected-resource"

   [secrets]
   DUMMY_TOKEN = "op://<VAULT>/<ITEM>/<FIELD>"

   [inject.headers]
   "Authorization" = "Bearer \${secrets.DUMMY_TOKEN}"

   [inject.env]
   FAKE_UPSTREAM_MAX_LIFETIME = "0"
   EOF
   )
   hostconf selftest 150
   ls -l "$P/repo/.config/mcp-repo-relay/selftest.toml"
   ```

   mode が `-rw-------` であることを見る。
2. 端末のエディタで `selftest.toml` を開き、`op://<VAULT>/<ITEM>/<FIELD>` を、**§1 の照合用の項目**の参照（E2E 用の PAT の参照ではない）に置き換える（やり方と引用符の決まりは、§6 の「#57、#58 の準備（S1）」の 3）。`cd "$P/repo"` の後の `"$B/mcp-repo-relay" doctor selftest` で、`config selftest` の行が `ok` であることを見る。
3. **#45:** host を1つずつ、`$P/repo` で起動する（#34 の 3 の 1 の形）。**先に起動した host は、閉じない**（同じ repo の2つ目のセッションが、動いている hub を使うかを見るため）。host ごとに:
   1. 承認のダイアログが出たか、出たなら1つ目の host か何番目の host かを書き留め、承認する。見込みは、1つ目の host で1回だけ【推測】。
   2. MCP の一覧で `selftest` が connected で、tool が `echo_headers` の1つだけであることを見る。
   3. 「server `selftest` の tool `echo_headers` を1回だけ呼んでください。ほかの tool は使わないでください」と頼む（モデルを呼ぶ）。答えが返れば合格。答えには、注入したヘッダ（ダミーの値）が入るので、写さない。
   4. `both ps` で、`REPO` が `$P/repo`（`/tmp` は symlink なので、`/private/tmp/...` と出る）の行の数を見る。1行なら hub は1つ。2行（state home が分かれた）なら、どの host とどの host が分かれたかを書き留める（そのときは、承認が2回になる見込み【推測】）。
4. 全部の host を閉じ、`both stop selftest --root "$P/repo"`。2つとも `stopped: ...` か `not running: ...` で `exit=0`。
5. **#46（Codex）:** **hub が動いていないところから始める**（4 の `both stop ...` をもう一度打ち、2つとも `not running: ...`）。
   1. Codex の待ちを、一時的に短くする: `hostconf selftest 20`（20 秒。hub の secret の解決の期限 90 秒より、十分に短くする。1 の 150 秒のままでは、先に hub の期限が来る）。
   2. Codex を `$P/repo` で起動し、**ダイアログが出たら、承認せずに待つ。** 出た時刻を控える。Codex が `selftest` の起動の失敗を出したら（20 秒ほど【推測】）、その秒数を書き留め、**ダイアログが出てから 90 秒以内に**承認する。90 秒を過ぎたら、hub の側の時間切れになる。その回は #46 の結果に数えず、何が起きたかを書いて、5 の始めからやり直す。
   3. 待ちを戻す: `hostconf selftest 150`。`grep startup_timeout_sec "$P/repo/.codex/config.toml"` が `150` であることを見る。
   4. Codex を閉じて、起動し直す。合格: 新しいダイアログが出ずに connected になり、`both ps` の、この repo の行が1つ（hub は1つ）。
6. **#46（ほかの host。測るだけ）:** hub を止めてから（5 の始めと同じ）、host を起動し、ダイアログを 80 秒まで承認せずに待つ。host が先に打ち切ったら、秒数と、自分で起動し直したかを書き、5 の 2 と 4 と同じく見る。打ち切らなければ、80 秒で承認し、「80 秒までは打ち切らなかった」と書く。
7. **片づけ（途中でやめたときも）:** 全部の host を閉じる → `both stop selftest --root "$P/repo"`（2つとも `stopped: ...` か `not running: ...`、`exit=0`、`may be left` の行なし）→ `cd /` → `rm -rf "${P:?}"`（参照の入った定義と、一時の host の設定が消える）。そうでなければ、フォルダを残し、出た固定の行を知らせる。

**案 (a) のとき（ユーザーの決定の後に限る。決定の前は行わない）。** 【本物の op】【本物のコンテナ】【外向きを止めない】【MCP host】。上と違う所だけ: 1 と 2 の代わりに、§6 の「read だけの github の定義（S3）」で `ghro` を作り、`hostconf ghro 150`。server の名前は、どこでも `selftest` でなく `ghro`。3 の 2 では、その節の「write が出ていないことの確かめ」を、**prompt の前に、host ごとに**行う。3 の 3 では「server `ghro` の tool `list_pull_requests` を、`kiyohara/mcp-repo-relay-e2e` を相手に1回だけ呼んでください」と頼む。片づけは、その節の「片づけ」。

## 6. M3 の idle、残りの知らせ、運用コマンド（`ps`、`doctor`、`stop`、`logs`）

自動テストは、実装の PR で足した部品ごとのテスト（偽の `git`、偽 upstream、偽の `docker`、op のモック）と、完了条件の受け入れのテスト（設計メモ [design/m3-lifecycle.md](design/m3-lifecycle.md) の §11.1。P9、PR #82 で入った。`internal/cli/acceptance_test.go` の `TestAcceptIdle`、`TestAcceptKill9`、`TestAcceptStop`。exec と偽の `docker` の両方）。受け入れのテストは、idle の行、kill -9 の後の WARN の行、`ps` と `doctor` の出力の全体、`stop` の行を確かめた。下の #54 と #55 の期待する行は、その文面と照らしてある。ここは、端末から本物の relay と hub を動かして、idle の後の終了、kill -9 の後の復旧と知らせ、運用コマンドを、目で確かめる手順（同 §11.6）。

**手順は、まだ実行していない下書き。** 期待する行と終了コードは、コード（`internal/ops`、`internal/cli`、`internal/hub`）の文と照らして書いた。行う人（ユーザー）が、確かめながら直す。時間（「2 分 30 秒」など）は、見る目安で、期限として保証されたものではない。

**いつ行うか（2026-12-09 のオーケストレーターの決め）:** #53〜#56 は、いま行える（偽 upstream を使い、本物の `op`、MCP host、upstream の Docker を使わない）。#57〜#60 は M4（本物の Docker と、本物の host を使う）。

**M4（2026-12-16）: S1 の #57 で使う前に、#53〜#56 を行い、下の道具の関数（`send`、`notehub`、`hubcheck`、`killhub`、`lockstate`、`cleanup` など）の出力が、期待する結果と違ったら知らせる**（設計メモ §0.7 の K10）。関数は、#53〜#56 の結果を見てから直す（いまは直していない）。#53〜#56 は、3つの回に数えない。S1 の前提（§7.1）。

### 決まり

- **#53〜#56 の実行に、本物の `op`、Docker、MCP host は要らない。** ただし、下の「準備」のビルドには Docker（`dev` コンテナ）が要る。同じ版のビルド済みのバイナリ（`bin/mcp-repo-relay` と `bin/darwin-test/internal/hub.test`）があれば、ビルドは省ける。config に `[secrets]` を書かず、token はダミーの値（`github_pat_dummyMANUAL`）をそのまま書く（§4 と同じ。直接書くのは、このダミーの値に限る）。`op://` がないので、hub も `doctor` も `op` を探さない。docker の server がないので、`doctor` は Docker に問い合わせない。
- upstream は、`internal/hub` のテスト用バイナリの偽 upstream の役（`fake-upstream`）に `-hold-lock` を付けて使う（[test-doubles.md](test-doubles.md) の §2.2 の「upstream の生死の観測」）。偽 upstream は、`<観測のフォルダ>/<pid>.lock` に排他の lock を持ち、終わるまで放さない。動いているかは、その lock で見て、pid に signal を送らない。lock が空いたことは、ふつうはその upstream が終わったことを示すが、pid がないことや、終わった理由の証明にはならない。止めるときは、そのフォルダに `stop` のファイルを置く（20 ms ごとに見ている。**同じフォルダを使う upstream は、すべて止まる**）。
- **signal を送るのは、#54 の、自分が起動した hub への kill -9 だけ**（下の `notehub` で起動の直後に控え、`killhub` で、送る直前に、控えと2回照らす）。記録か health の pid だけを根拠に、signal を送らない。同じ場面（hub の kill -9 の後の復旧と知らせ）は、自動のテスト（P9。PR #82 で入った `TestAcceptKill9`）が、テストの hub が自分に SIGKILL を送る形で確かめた。ここでの手の kill -9 は、本物の relay と hub で目で見るためのもの。
- state home は、作業用のフォルダの下に置く（`XDG_STATE_HOME` を、どの端末でも設定する）。ふだんの state home には触れない。
- 作業用のフォルダを消すのは、下の「後始末」の `cleanup` だけ（作ったフォルダと同じであること、`stop` の成功、`stop` のファイル、観測の lock が全部空いたこと、を確かめた後）。
- **今回作ったもの以外に作用しうる所:** 準備のビルドは、既にある `bin/mcp-repo-relay` と `bin/darwin-test`（ほかのパッケージのテスト用バイナリも）を作り直す。`touch "$D/obs/stop"` は、`$D/obs` を使う偽 upstream を、どれも止める（今回の upstream だけとは限らない）。`leftovers` を手で消すときは、パスを打たずに `$(sdir <key>)` を使い、key が今回控えたものであることを確かめる。#57 の `docker rm -f` は、今回見たコンテナの ID だけに使う。
- **zsh について:** 対話の zsh は、既定では `#` をコメントとして扱わない。どの端末でも、最初に `setopt INTERACTIVE_COMMENTS` を単独で打つ。下の貼るブロックには、コメントを書いていない（説明は、ブロックの下の箇条）。

### 準備

PR のブランチ（か main）を checkout したリポジトリのフォルダで、1回だけ行う（`bin/` は gitignore 済み）。ビルドは `dev` コンテナ（Docker）を使う。`scripts/build-darwin.sh` は `bin/mcp-repo-relay` を作る。`scripts/test-darwin.sh` は `bin/darwin-test/internal/hub.test` を作り（`-test.run '^$'` で、テストは走らせない）、すでにある `bin/darwin-test` を消して作り直す（ほかのパッケージのテスト用バイナリも消える）。

```sh
scripts/build-darwin.sh
scripts/test-darwin.sh ./internal/hub -- -test.run '^$'
B="$PWD/bin"
D=$(mktemp -d /tmp/mrr-m3.XXXXXX) && DI=$(stat -f '%d:%i' "$D") && mkdir -m 700 "$D/state" "$D/obs" "$D/repo" && echo "B=$B D=$D DI=$DI"
```

最後の行が `B=... D=... DI=...` を出さなければ、ここで止める。出た3つの値（`D` は作ったフォルダの絶対パス、`DI` はその device と inode）を書き留める。`cleanup` は、`D` が今も同じフォルダ（同じ `DI`）であることを求める。

ここから下は、どの端末でも、先に次を実行する（別の端末では、先に `setopt INTERACTIVE_COMMENTS` を打ち、`B=`、`D=`、`DI=` に、上で出た値を入れる）。

```sh
export XDG_STATE_HOME="$D/state"
cd "$D/repo"
```

一時の repo を作る（1回だけ）:

```sh
git init -q "$D/repo"
mkdir -p "$D/repo/.config/mcp-repo-relay"
```

道具の関数（端末ごとに貼る。説明はブロックの下）:

```sh
mkconf() { cat > "$D/repo/.config/mcp-repo-relay/srv.toml" <<EOF
[upstream]
kind = "exec"
command = "$B/darwin-test/internal/hub.test"
args = ["fake-upstream", "http", "--listen-host", "127.0.0.1", "--port", "\${port}", "-hold-lock", "$D/obs"]
path = "/mcp"
ready_path = "/.well-known/oauth-protected-resource"

[inject.headers]
"Authorization" = "Bearer github_pat_dummyMANUAL"

[inject.env]
FAKE_UPSTREAM_MAX_LIFETIME = "0"

[lifecycle]
idle_timeout = "$1"
EOF
}
send() {
  local out i
  out=$(mktemp "$D/send.XXXXXX") || return 1
  { printf '%s\n' '{"jsonrpc":"2.0","id":1,"method":"ping"}'
    i=0; while [ ! -s "$out" ] && [ "$i" -lt 1400 ]; do sleep 0.1; i=$((i+1)); done
  } | "$B/mcp-repo-relay" srv > "$out"
  echo "relay exit=$?"; echo "answer: $(cat "$out")"
}
sdir() { printf '%s\n' "$XDG_STATE_HOME/mcp-repo-relay/$1"; }
records() {
  find "$XDG_STATE_HOME/mcp-repo-relay" -mindepth 1 -maxdepth 1 -type d | while IFS= read -r d; do
    echo "== $d"
    for f in meta.json leftovers; do
      if [ -f "$d/$f" ]; then echo "-- $f:"; cat "$d/$f"; echo; else echo "-- $f: not there"; fi
    done
  done
}
lockstate() { /usr/bin/perl -MFcntl=:flock -e 'open(my $f, "<", $ARGV[0]) or do { print "error: cannot open\n"; exit }; if (flock($f, LOCK_SH|LOCK_NB)) { print "free\n" } elsif ($!{EWOULDBLOCK}) { print "held\n" } else { print "error: $!\n" }' "$1"; }
upstate() { lockstate "$D/obs/$1.lock"; }
locksfree() { /usr/bin/perl -MFcntl=:flock -e 'opendir(my $d, $ARGV[0]) or do { print "error: cannot list $ARGV[0]\n"; exit 2 }; my @n = grep { /\.lock\z/ } readdir($d); closedir($d) or do { print "error: cannot list $ARGV[0]\n"; exit 2 }; my $bad = 0; for my $p (map { "$ARGV[0]/$_" } @n) { if (!open(my $f, "<", $p)) { print "$p: error: cannot open\n"; $bad = 1 } elsif (flock($f, LOCK_SH|LOCK_NB)) { print "$p: free\n" } elsif ($!{EWOULDBLOCK}) { print "$p: held\n"; $bad = 1 } else { print "$p: error: $!\n"; $bad = 1 } } exit $bad' "$1"; }
notehub() {
  HK=$1
  HP=$(/usr/bin/perl -ne 'print $1 if /"hub_pid":\s*(\d+)/' "$(sdir "$HK")/meta.json")
  HS=$(ps -p "$HP" -o lstart=)
  echo "noted: key $HK, hub pid $HP, started $HS"
}
hubcheck() {
  local s m hv c st l w
  [ -n "$HK" ] && [ -n "$HP" ] && [ -n "$HS" ] || { echo "nothing noted: run notehub first"; return 1; }
  [ "$XDG_STATE_HOME" = "$D/state" ] && [ "$(stat -f '%d:%i' "$D")" = "$DI" ] || { echo "the state home is not the one made here"; return 1; }
  s=$(sdir "$HK")
  m=$(/usr/bin/perl -ne 'print $1 if /"hub_pid":\s*(\d+)/' "$s/meta.json")
  hv=$(curl -s --max-time 2 -w '\n%{http_code}' --unix-socket "$s/hub.sock" http://hub/_relay/health | /usr/bin/perl -MJSON::PP -0777 -ne 'my ($b, $c) = /\A(.*)\n(\d{3})\z/s or exit 1; $c eq "200" or exit 1; my $j = eval { decode_json($b) }; ref $j eq "HASH" or exit 1; print "$j->{key} $j->{pid}"')
  c=$(ps -p "$HP" -o comm=)
  st=$(ps -p "$HP" -o lstart=)
  l=$(/usr/sbin/lsof -a -p "$HP" -d 3 -Fin 2>/dev/null | /usr/bin/perl -ne 'print "$1 " if /^i(\d+)$/; print $1 if /^n(.*)$/')
  w="$(stat -f '%i' "$s/hub.lock") $(cd "$s" && pwd -P)/hub.lock"
  echo "noted: key $HK, pid $HP, started $HS"
  echo "now:   meta.json hub_pid=$m, health (200, key pid)=$hv, executable=$c, started $st, fd 3=$l"
  [ "$m" = "$HP" ] && [ "$hv" = "$HK $HP" ] && [ "$st" = "$HS" ] && [ "$l" = "$w" ] && case "$c" in */mcp-repo-relay) true ;; *) false ;; esac
}
killhub() {
  hubcheck || { echo "not killed: a check did not pass"; return 1; }
  printf 'every check matched what was noted; type yes to kill -9 %s: ' "$HP"
  read -r ans
  [ "$ans" = yes ] || { echo "not killed"; return 1; }
  hubcheck || { echo "not killed: a check did not pass the second time"; return 1; }
  kill -9 "$HP" && echo "killed $HP"
}
cleanup() {
  case "$D" in /*) ;; *) echo "D is not an absolute path: nothing removed"; return 1 ;; esac
  [ "$(stat -f '%d:%i' "$D")" = "$DI" ] || { echo "D is not the folder made here: nothing removed"; return 1; }
  [ "$XDG_STATE_HOME" = "$D/state" ] || { echo "XDG_STATE_HOME is not the one of D: nothing removed"; return 1; }
  for x in state obs repo; do
    [ -d "$D/$x" ] && [ ! -L "$D/$x" ] || { echo "$D/$x is not a folder made here: nothing removed"; return 1; }
  done
  cd "$D/repo" || { echo "cannot go to the repo made here: nothing removed"; return 1; }
  "$B/mcp-repo-relay" stop || { echo "stop did not end with 0: nothing removed"; return 1; }
  touch "$D/obs/stop" || { echo "the stop file was not placed: nothing removed"; return 1; }
  local i=0
  until locksfree "$D/obs"; do
    i=$((i+1))
    [ "$i" -lt 50 ] || { echo "a lock is still held, or could not be looked at: nothing removed"; return 1; }
    sleep 0.2
  done
  cd / || return 1
  rm -rf "$D" && echo "removed $D" && unset XDG_STATE_HOME
}
```

- `mkconf <idle_timeout>`（`30m`、`2m` など）は、server の定義 `srv` を書く。`FAKE_UPSTREAM_MAX_LIFETIME = "0"` は、偽 upstream が 10 分で自分で終わる既定を止める（残りの upstream を、確かめる間、生かしておくため）。
- `send` は、relay を1つ起動して MCP の ping を1つ送り（host がするように）、答えと、relay の終了コードを、別々に出す。答えは、呼び出しごとに `$D` の下に作るファイルに受ける。stdin は、答えが出るか、0.1 秒の sleep を最大 1,400 回行うまで開けておく（実時間の上限は保証しない。この exec の定義の、relay の起動の予算は 131 秒）。`answer:` に `"id":1` と `"result"` を含む1行が出て、`relay exit=0` なら、relay、hub、upstream を通った（どちらかが欠ければ失敗）。hub を起動したときは、stderr に `mcp-repo-relay: starting the hub for "srv"; 1Password may ask for approval (waiting up to 131s)` の行が出る（`op` は呼ばれない）。この行は、hub のプロセスを起動する前に出るので、hub が起動したことの証明にはならない（`notehub` で確かめる）。答えが来た後に stdin を閉じ、relay は、stdin の終わりの後の 1 秒の猶予の間に残りの答えを待ってから終わる。
- `sdir <key>` は、その key の state dir のパス。`records` は、どの state dir も1つずつ見て、`meta.json` と `leftovers` を出す（表示だけ。`find` の失敗は、関数の終了コードに出ない）。`meta.json` の `hub_pid` が hub の pid、`upstream` の `pid` が upstream（偽 upstream）の pid。`ps` の行の欄には hub の pid がない（残りの知らせの字下げの行には `hub pid <pid>` が出る）。
- `lockstate <file>` は、lock を待たずに共有で試し、`free`、`held`、`error: ...` のどれかを出す（何にも signal を送らない）。`error` は表示の値で、関数の終了コードは、どれでも同じ（終了コードだけでは判定できない）。`upstate <pid>` は、その偽 upstream の lock を見る。`held` は、lock を持っている（動いている）こと。`free` は lock が空いたこと（ふつうは終わったことを示すが、終わった理由や、pid がないことの証明ではない）。lock のファイルは消えない。
- `locksfree <folder>` は、そのフォルダの `*.lock` を全部見て、1行ずつ出す。列挙できて、全部が `free` のときだけ 0 で終わる（lock のファイルが1つもなくても 0）。
- `notehub <key>` は、今回起動した hub の key、pid（その key の `meta.json` の `hub_pid`）、開始時刻（`ps -o lstart`）を、端末の変数 `HK`、`HP`、`HS` に控えて出す。出た開始時刻が、`send` の前に控えた時刻の後であることを、ここで目で確かめる（違えば、#54 に進まない）。
- `hubcheck` は、控えた `HK`、`HP`、`HS` と、いまの値を照らす: state home が `$D` のもの（`DI` も同じ）、`meta.json` の `hub_pid`、health が HTTP 200 で、本文が JSON として読め、その `key` と `pid` が控えと同じ、実行ファイル（`ps -o comm`）が `.../mcp-repo-relay`、開始時刻が控えと同じ、fd 3 の inode とパスが、その state dir の `hub.lock` の inode と実パス（`lsof`。引数と環境は出さない）。どれかが違えば 1。前提: socket は state dir の中の `hub.sock`（作業用のフォルダのパスが短いので、代わりの置き場所の socket は使われない。使われていれば、health の確かめが通らない）。
- `killhub` は、`hubcheck` が通り、`yes` を打ち、もう一度 `hubcheck` が通ったときだけ、控えた pid に kill -9 を送る。hub は lock を持つ間は生きているので、fd 3 の確かめの直後に送る。それでも、最後の照らしから送るまでの間に pid が使い回される隙間は、0 ではない。
- `cleanup` は、下の「後始末」で使う。
- 時刻は、どこでも `date`（ローカルの時刻）で控える。`ps -o lstart` もローカルの時刻（タイムゾーンの表示はない）、`hub.log` の `time=` はローカルの時刻に offset が付いた形。`meta.json` の `started`、`ps` の `STARTED` と `LAST REQUEST` は UTC（`Z` つき）。比べるときは、そろえてから比べる。
- 以下で、`<key>` は state dir の名前（16 桁の16進）、`<state dir>` は `$XDG_STATE_HOME/mcp-repo-relay/<key>`。macOS の `/tmp` は `/private/tmp` への symlink なので、`REPO`（`git` が返す realpath）と `lsof` のパスには `/private/tmp/...` が出る。

### 53. `ps`、`doctor`、`logs`、`stop` を、動いている hub で見る

1. `mkconf 30m`、続けて `send`。
2. `"$B/mcp-repo-relay" ps; echo "exit=$?"`
3. `"$B/mcp-repo-relay" doctor; echo "exit=$?"`
4. `"$B/mcp-repo-relay" logs srv; echo "exit=$?"`、続けて `"$B/mcp-repo-relay" logs srv --raw | grep 'upstream output'`
5. `records` で `hub_pid` と upstream の pid を見て、`upstate <upstream の pid>`。
6. `"$B/mcp-repo-relay" stop; echo "exit=$?"`、続けて 2 の `ps` と、5 の `upstate`、`ls "<state dir>"`、`records`。
7. もう一度 `"$B/mcp-repo-relay" stop; echo "exit=$?"`

期待する結果:

- 1: `answer:` の1行と `relay exit=0`。
- 2: 見出しの行 `KEY  REPO  SERVER  STATE  STARTED  LAST REQUEST  UPSTREAM  LOG`（欄の幅は値で変わる）と、1行: `<key>`、`"<repo>"`、`srv`、`running`、起動時刻（UTC の RFC 3339）、最後の要求の時刻、`exec pid=<upstream の pid>`、`hub.log` の大きさ（`1.2KiB` など）。字下げの行はない。`exit=0`。
- 3: 次の行がある（順は、ほぼこのとおり）。`error` の行がなく、`exit=0`。
  ```
  ok    git: "<path>"
  ok    docker: ...                       （見つかったパスか、not found in PATH (no server here needs it)）
  ok    config srv: "<repo>/.config/mcp-repo-relay/srv.toml"
  ok    upstream srv: command "<bin>/darwin-test/internal/hub.test"
  ok    state home "<state home>"
  ok    state directory srv: "<state dir>"
  ok    socket srv: "<state dir>/hub.sock" fits (<n> of 103 bytes)
  ok    hub of key <key> (server srv): running
  ok    hub of key <key> (server srv): hub.log is <size>
  ok    owner check: it works
  ```
- 4: stderr に `mcp-repo-relay: logs: the log of the hub of key <key>: "<state dir>/hub.log"`。stdout に hub の行（`level=INFO msg="hub is ready"` など）が出て、`msg="upstream output"` の行は出ない。`exit=0`。`--raw` では、`msg="upstream output"` の行（偽 upstream が起動したときに書く `listening on 127.0.0.1:<port>` など）も出る。
- 5: `held`。
- 6: stderr に `mcp-repo-relay: stop: key <key> (server srv): stopped: the hub pid <hub の pid> has ended (nobody holds hub.lock)` の1行、`exit=0`。続く `ps` は見出しの行だけ（`exit=0`）。`upstate` は `free`（hub が後始末で止めた）。`ls` に `hub.sock` がない（`hub.lock`、`hub.log`、`meta.json` は残る）。`records` の `meta.json` は残り、`hub_pid` は 5 のまま、`upstream` の `state` が `"none"`（`pid` がない）。
- 7: `mcp-repo-relay: stop: key <key> (server srv): not running: nobody was seen holding hub.lock`、`exit=0`（前の手順の state dir が残っていれば、その key の `not running` の行も出てよい）。

失敗の見え方: 2 で `STATE` が `unknown`（下の字下げの行に理由。`exit=2`）か `busy` のまま。3 で `error` の行があり `exit=2`。6 で `it could not be confirmed that the hub pid ... ended`（`exit=2`。38 秒で見るのをやめる）か、`cannot stop: ...`（`exit=2`。`--state-dir` を渡さない版の relay で起動した hub）。

### 54. kill -9 の後の復旧と、残りの知らせ

1. `mkconf 30m`（#53 のままなら不要）。`"$B/mcp-repo-relay" ps` で、この専用の state home に `running` の行がないことを確かめ、`date` で時刻を控えてから `send`（`relay exit=0` と `answer:` の1行、stderr に `starting the hub for "srv"` の行）。`ps` で `<key>` を控え、`notehub <key>`。出た開始時刻が、控えた時刻の後であることを確かめる（違えば、ここで止めて記録する）。`records` で upstream の `pid`（`<U>`）を控える。以下、`<H>` は `notehub` が出した hub の pid（`$HP`）。
2. `killhub`（照らしが全部、控えと合い、`yes` を打ち、もう一度の照らしも合ったときだけ、kill -9 が送られる。`not killed` なら、ここで止めて記録する）。
3. `upstate <U>`、`ps -p <U> -o lstart=,comm=`
4. `"$B/mcp-repo-relay" ps; echo "exit=$?"`
5. `"$B/mcp-repo-relay" doctor; echo "exit=$?"`
6. `send`（新しい hub が起動する）。続けて `"$B/mcp-repo-relay" logs srv | grep 'earlier hub'`
7. `"$B/mcp-repo-relay" ps; echo "exit=$?"`
8. `"$B/mcp-repo-relay" stop; echo "exit=$?"`（8 の `stopped: ...` の行を確かめてから、9 に進む）
9. 残った upstream を止める: `touch "$D/obs/stop"`。`upstate <U>` が `free` になるのを待つ（20 ms ごとに見ているので、ふつうはすぐ。`error` なら止めて記録する）。続けて `rm "$D/obs/stop"`（残すと、次に起動する upstream がすぐ止まる）。
10. `"$B/mcp-repo-relay" ps; echo "exit=$?"`。消す前に、案内の行の state dir が 1 で控えた key のもの（`$(sdir "$HK")` と同じ）であること、9 で残りが片づいたこと、この server を使う session（relay）がないこと（`send` は終わっている）を確かめてから、`rm "$(sdir "$HK")/leftovers"`（パスは打たない）。もう一度 `ps`。

期待する結果:

- 2: `hubcheck` の2行（`noted: ...` と、`now:   meta.json hub_pid=<H>, health (200, key pid)=<key> <H>, executable=<...>/mcp-repo-relay, started <控えと同じ>, fd 3=<inode> <...>/hub.lock`）が2回出て、その間に `yes` を打ち、`killed <H>`。
- 3: `held`（hub が kill -9 されても、upstream は残る）。`ps -p` は、起動時刻と `hub.test`。
- 4: `STATE` が `left`、`UPSTREAM` が `exec pid=<U>` の行と、その下に字下げの1行、`exit=0`:
  ```
    may be left (from meta.json): hub pid <H> (started <UTC の RFC 3339 の時刻>), server "srv", exec: upstream pid <U> exists (it may be another process that reused the pid); to tell whether it is the upstream, look at its start time and command name with: ps -p <U> -o lstart=,comm=
  ```
- 5: `ok    hub of key <key> (server srv): left` と、`warn  hub of key <key> (server srv): may be left (from meta.json): ...`（4 と同じ文）。`warn` は `exit` を変えない（`exit=0`）。Docker には問い合わせない（`docker ps` の行がない）。残りの知らせに、消すコマンドは出ない。この時点では `leftovers` はまだない（手がかりは `meta.json` にある）。
- 6: `relay exit=0` と `answer:` の1行（stale な socket を消して、新しい hub を起動した）。`logs` に `level=WARN msg="an earlier hub may have left its upstream running; see doctor" entries=1 dropped=0`。
- 7: 新しい hub の行（`running`）の下に、`may be left (from leftovers): hub pid <H> ...`（4 と同じ形）と、`once what may be left is dealt with, and no session uses the server, remove "<state dir>/leftovers"`。`exit=0`。
- 8: `stopped: the hub pid <新しい hub の pid> has ended (nobody holds hub.lock)` の行と、`mcp-repo-relay: stop: key <key> (server srv): may be left (from leftovers): hub pid <H> ...` の行。`exit=0`。`stop` は残りを止めない（`upstate <U>` は、まだ `held`）。
- 9: `free`。
- 10: 1回目の `ps` は `left` の行（`leftovers` の項目が残る。pid が残っていなければ `does not exist`）。`leftovers` を消した後は、見出しの行だけ。

失敗の見え方: 2 で `not killed`（照らしが通らない。kill -9 を送らずに止めて記録する）。4 で行がない、または `unknown`。6 で WARN の行がない。9 より前に `upstate <U>` が `free` になる（何かが残りを止めた。プログラムが止めたとは限らないので、そのまま記録する）。

### 55. idle の後の終了

1. `"$B/mcp-repo-relay" stop`（前の hub を止める。前の config の key の `not running` の行も出てよい）。`mkconf 2m`（config が変わるので、別の key になる）、`send`。`send` が終わった後の `ps` で、この key（`<key>`）と、その行の `LAST REQUEST`（UTC。秒まで。これが idle の期限の基準）を控える。見た時刻（`date`）も書き留める（hub が記録した最後の活動より後なので、基準には使わない）。`records` の、この key の upstream の `pid`（`<U>`）と `hub_pid` を控える（hub が終わると、`meta.json` から upstream の pid が消える）。idle の行の数を控える: `"$B/mcp-repo-relay" logs srv | grep -c 'stopping the hub because it was idle'`。
2. 2 分 30 秒ほど待つ（目安: `idle_timeout` 2 分 + 見張りの間隔、`idle_timeout` の 1/4 で 30 秒。見張りの時刻と後始末の時間は保証されない）。その間に `ps` を見てもよい（`running`。`LAST REQUEST` は 1 で控えたまま）。
3. 次を、この順で見て、それぞれの実時刻（`date`）を書き留める。
   1. `"$B/mcp-repo-relay" logs srv | grep 'stopping the hub because it was idle'`（1 で控えた数より1つ多い。増えた行が、今回の idle の行）。
   2. `lockstate "$(sdir <key>)/hub.lock"`（`free`）。
   3. `records`（この key の `meta.json` の `upstream` の `state` が `"none"`）。
   4. `"$B/mcp-repo-relay" ps; echo "exit=$?"`、`upstate <U>`、`ls "$(sdir <key>)"`。
4. `send`、続けて `"$B/mcp-repo-relay" stop`。

期待する結果:

- 3.1: 今回の idle の行 `level=INFO msg="stopping the hub because it was idle" idle_timeout=2m0s` が1つ増えている。その `time=` を UTC にそろえると、1 で控えた `LAST REQUEST` + 2 分より前でない（`LAST REQUEST` は秒で切り捨てなので、基準を遅く見積もることはない）。この行は、listener を閉じた後、upstream を止めて記録を書く**前**に出る（止まり始めの印で、後始末が済んだことは言わない）。`logs` は、いまの config（2 分）の key の `hub.log` を選び（stderr に `mcp-repo-relay: logs: the log of the hub of key <key>: ...`。前の config の key は `mcp-repo-relay: logs: another hub of the server has key <古い key>: ...` の行で出る）。
- 3.2〜3.4: lock が空き（`free`）、`meta.json` は残って `hub_pid` は 1 のまま、`upstream` の `state` が `"none"`（`pid` がない）。この 3 つがそろって、後始末が済んだと言える。`ps` は見出しの行だけ（`exit=0`）。`upstate` は `free`。`hub.sock` がない。
- 4: `relay exit=0` と `answer:` の1行（新しい hub が起動する）。`stop` が `stopped: ...`。

失敗の見え方: 3 分を過ぎても `ps` が `running`（ほかの要求が来ていないかも見る）。今回の idle の行がない。lock が空かない、`upstream` が `none` にならない、`upstate` が `held`。

### 56. Mac の眠りと idle（README §6.3 の時計。D84）

#55 の 1 の後（`idle_timeout` 2 分）、すぐに Mac を 10 分ほど眠らせる（アップルメニューの「スリープ」）。起きたら、起きた時刻（`date`）を控えて、#55 の 3 を行う。

- 見ること: 今回の idle の行が1つ増え、その `time=`（UTC にそろえる）が、期限（#55 の 1 で控えた `LAST REQUEST` + 2 分）より前でないこと。起きてから、その行の時刻と、lock が空いた時刻、`none` になった時刻を、それぞれ書き留める（起きてから 30 秒ほど、が目安。見張りの時刻は保証されない）。
- ログからは、どちらの時計（壁時計か monotonic）で idle になったかは分からない（README §6.3 は、眠りの間は monotonic が進まない見込みで、壁時計の差で idle になると書く。その見込みを、この時刻の記録で確かめる材料にする）。
- 時刻を手で戻す確かめは、システムの設定の変更なので行わない。

### 実測（#53〜#56）

| # | 実測（版、日付）。期待と違った行は、そのまま写す（secret とパスの中のユーザー名は伏せる） |
|---|---|
| 53 | |
| 54 | |
| 55 | |
| 56 | |

### 後始末（#53〜#56）

作業用のフォルダを作った端末（`D` と `DI` を持つ端末）で、`cleanup` を1回打つ。ほかの端末の relay（`send`）が終わっていることを、先に確かめる。

`cleanup` は、次を順に確かめ、どれかが通らなければ、何も消さずに、その理由の1行を出して戻る: `D` が絶対パスで、今の `stat -f '%d:%i'` が `DI` と同じ。`XDG_STATE_HOME` が `$D/state`。`$D` の `state`、`obs`、`repo` が symlink でないフォルダ。`$D/repo` で `stop` が 0 で終わる（どの key も `stopped: ...` か `not running: ...`）。`$D/obs/stop` を置けた。`$D/obs` を列挙でき、その `*.lock` が全部 `free` になる（0.2 秒おきに 50 回まで見る。`locksfree` の行が出る）。全部が通ったときだけ、`cd /` の後に `rm -rf "$D"` で消し、`removed ...` を出す。

途中で戻ったときは、出た行と、そこまでの出力を記録し、原因を確かめてから、もう一度 `cleanup` を打つ（`stop` のファイルは残ってよい。フォルダごと消える）。

### 57〜60. 本物の Docker と host（M4）

**J1 の決定（2026-12-10。1b は (R)）: #57、#58 は、S1 で、E2E の後に、E2E 用の PAT の参照（本物の `op`）で行い、外向きの通信を止めない。** 【本物の op】【本物のコンテナ】【外向きを止めない】。実行するのはユーザーだけ。ダミーの token は使わない。行う場所は、この節の「準備」で作る作業用のフォルダの `$D/repo`（リポジトリの外の、`git init` した使い捨ての git の repo。E2E の一時の root は git の repo でなく、いまの `doctor` が動かないため。設計メモ §3.7）。手順は、下の「#57、#58 の準備（S1）」の後、表の行のとおり（ふつうの `doctor` の「記録のコンテナ」の行と、控えた ID を照らしてから消す）。#59 は S3（表の行の「M4 の手順」）。#60 は S3 の終わりの数日。

元の文（決める前のもの。経緯として残す）: 本物の Docker の項目（#57、#58）は、外向きの通信の止め方が M4 で決まるまで行わない。token は `github_pat_dummy` で始まるダミーの値だけを送り、本物の `op` は使わない（`env:` の参照。#59 も `op://` のない定義）。

state home は、#53〜#56 と同じく作業用のフォルダの下に置き、hub への kill -9 は #54 の `notehub` と `killhub` の照らしを通ったときだけ送る。後始末は `cleanup` で行う。

#### #57、#58 の準備（S1。2026-12-16 に足した）

**誰も実行していない下書き。** 行う人（ユーザー）が、確かめながら直す。

1. この節の「準備」を行う（#53〜#56 の作業用のフォルダを `cleanup` で消した後なら、新しく作る）。どの端末でも、「準備」のとおり `XDG_STATE_HOME` と `cd "$D/repo"` を済ませる。**`mkconf` は打たない**（定義 `srv.toml` を exec の形で上書きする）。
2. docker の定義を、GitHub のプリセットから `srv` の名前で置く（`send` などの関数が `srv` を使うため）。

   ```sh
   "$B/mcp-repo-relay" init github
   cp "$D/repo/.config/mcp-repo-relay/github.toml.example" "$D/repo/.config/mcp-repo-relay/srv.toml"
   chmod 600 "$D/repo/.config/mcp-repo-relay/srv.toml"
   docker context show
   echo "DOCKER_HOST=${DOCKER_HOST:-(not set)}"
   ```

   出た context と `DOCKER_HOST` を控える（残ったコンテナを見るときに、同じ Docker を見ていることを確かめるため）。
3. `srv.toml` を、端末のエディタ（`vi` など。TextEdit は引用符を書き換えうるので使わない）で開き、`op://<VAULT>/<ITEM>/<FIELD>` を、参照のファイル（§7.1）の1行（E2E 用の PAT の参照）に置き換える。参照はコピーと貼り付けで入れ、コマンドラインに打たない（`sed` の引数にも入れない）。**置き換えるのは、二重引用符の中だけ**（前後の `"` は残す）。参照が `"` か `\` を含むと、TOML の文字列が壊れるか、別の参照になる。そのときは、その部分（vault、item、field）を 1Password の ID（英数字だけ）に替えた参照を使う。空白と日本語は、そのままでよい。保存の後、`grep -c 'op://<VAULT>' "$D/repo/.config/mcp-repo-relay/srv.toml"` が `0` を出すことと、`"$B/mcp-repo-relay" doctor` の `config srv` の行が `ok` であることを見る（`doctor` は `op` を呼ばない）。`srv.toml` は `cleanup` が `$D` ごと消す。
4. 関数の、exec を前提にした所（K10 の材料。直していない）: `send` の stderr の起動の行は、docker では `waiting up to 140s` になる見込み（exec の 131s ではない）。`send` は 140 秒（0.1 秒 × 1,400 回）で stdin を閉じるので、承認が遅れると答えが来ずに終わりうる（そのときは、もう一度 `send`）。`upstate` と `$D/obs` は使わない（docker の upstream は lock を持たない。`cleanup` の `locksfree` は、lock のファイルがなければ通る。**だから `cleanup` は、docker のコンテナが残っていても通ってしまう。** 先に、下の「docker の upstream を使った後の、片づけの前提」を通す）。違う振る舞いが出たら、関数の名前、止まった段、終了コード、この手順書にある固定の行のどれが出たか（出なかったか）だけを知らせる（出た行そのものは渡さない。`op` の文や参照が入りうる）。
5. **【本物の op】【本物のコンテナ】【外向きを止めない】** #57 の承認は2回の見込み【推測】（最初の `send` の hub と、kill -9 の後の `send` の hub）。#57 の最後の `stop` を `date; "$B/mcp-repo-relay" stop; echo "exit=$?"; date` の形で打てば、#58 の1つ目（動いている docker の hub の `stop` の時間）を兼ねる。
6. **【本物の op】【本物のコンテナ】【外向きを止めない】#58 の2つ目（任意）:** 起動の途中の hub は、port の食い違い（#30 の形）で作る。`sed 's/^port       = 8082$/port       = 9000/' "$D/repo/.config/mcp-repo-relay/srv.toml" > "$D/repo/.config/mcp-repo-relay/p30.toml"`、`chmod 600 "$D/repo/.config/mcp-repo-relay/p30.toml"`、`grep -c '^port       = 9000$' "$D/repo/.config/mcp-repo-relay/p30.toml"`（`1` でなければ止める）。`sleep 200 | "$B/mcp-repo-relay" p30 > /dev/null &` で relay を背景に起動し、続けて `RP=$!; echo "RP=$RP"` で、その relay の pid を控え、承認する。承認の後 30 秒（`ready_timeout`）より前に、`date; "$B/mcp-repo-relay" stop; echo "exit=$?"; date`。出た固定の行と時刻を書き留める（期待は表の #58 の行）。承認は1回の見込み【推測】。`p30.toml` は、§2 の「#29〜#31 の手順（S1）」の 5 でも使う。

#### docker の upstream を使った後の、片づけの前提（#57、#58、#29〜#31。S1）

`cleanup`（§6 の「後始末」）は、`stop` の終了コードと、偽 upstream の lock だけを見る。`stop` は、hub がいなければ、コンテナが残っているかもしれないと知らせながら 0 で終わる。docker の upstream には lock がない。だから、**そのまま `cleanup` を打つと、残ったコンテナを探す手がかり（`$D/state` の `meta.json` と `leftovers`）を消しうる。** 次の 1〜4 が全部通ったときだけ、`cleanup` を打つ。**途中で失敗したときも、うまくいったときも同じ。1つでも通らないか、分からなければ、`$D` を残す**（消さない。どれが通らなかったかと key を、オーケストレーターに知らせる）。

1. **背景の relay が終わっている**（#58 の2つ目を行ったとき）。`ps -p "$RP" -o pid=,comm=` が何も出さない。出たら、`sleep` の 200 秒が過ぎるのを待つ。
2. **hub が全部止まっている。** `$D/repo` で `"$B/mcp-repo-relay" stop; echo "exit=$?"`。どの key の行も `stopped: ...` か `not running: ...` で、`exit=0`。前景の hub（§2 の #29〜#31）は、端末 A で `exit=` の行が出ている。`may be left (from ...)` の行は、3 で確かめる。
3. **同じ Docker の上で、関わる key の全部に、コンテナがない。** `docker context show` と `DOCKER_HOST` が、準備の 2 で控えたものと同じであることを見てから、次を貼る。

   ```sh
   dockerleft() {
     local k f out bad=0; local -a ks
     ks=("$D"/state/mcp-repo-relay/*(N/:t))
     for f in "$D"/s/*.key(N.); do ks+=("$(cat "$f")"); done
     [ "${#ks}" -gt 0 ] || { echo "no key was found: not confirmed"; return 1; }
     for k in "${ks[@]}"; do
       out=$(docker ps -a --no-trunc --filter "label=mcp-repo-relay.key=$k" --format '{{.ID}} {{.Names}}') || { echo "key $k: docker ps failed: not confirmed"; return 1; }
       if [ -n "$out" ]; then echo "key $k: left: $out"; bad=1; else echo "key $k: no container"; fi
     done
     return "$bad"
   }
   dockerleft; echo "exit=$?"
   ```

   見る key は、state のフォルダの全部（`srv`、`p30`、途中で定義を直したならその前のもの）と、前景の hub に渡したもの（`$D/s/*.key`）。合格: 全部の行が `no container` で、`exit=0`。
4. `left:` の行があれば、その ID が、#57、#58、#29〜#31 で**控えた ID**（または、`doctor` の「記録のコンテナ」の行の名前と同じ名前の行の ID。#57 の行）と同じときだけ、`docker rm -f <その ID>` で消し、3 をやり直す。控えと合わないものは、消さずに知らせる。

続けて `cleanup` を打つ（`$D` を消す。参照の入った定義も消える）。

#### read だけの github の定義（S3。#59 と、案 (a)、§9 で使う）

host からは read だけを行う（設計メモ J4 の (h2)）。モデルに「read だけ」と頼むだけでは守れない（雛形は、write の tool も出す）ので、**定義に `"X-MCP-Readonly" = "true"` を入れ、prompt の前に、write の tool が出ていないことを、host の画面で確かめる。**

1. §3 の「#34 の手順」の 1 の関数（`newroot`、`hostconf`、`both`）を貼った端末で、使い捨ての repo に、定義 `ghro` を作る。

   ```sh
   newroot
   cd "$P/repo"
   "$B/mcp-repo-relay" init github
   (umask 077; /usr/bin/sed 's/^# \("X-MCP-Readonly" = "true"\)$/\1/' .config/mcp-repo-relay/github.toml.example > .config/mcp-repo-relay/ghro.toml)
   grep -c '^"X-MCP-Readonly" = "true"$' .config/mcp-repo-relay/ghro.toml
   ls -l .config/mcp-repo-relay/ghro.toml
   docker context show
   echo "DOCKER_HOST=${DOCKER_HOST:-(not set)}"
   ```

   `1` と、mode `-rw-------` が出なければ止める。
2. 参照を入れる: 「#57、#58 の準備（S1）」の 3 と同じ（ファイルは `ghro.toml`。E2E 用の PAT の参照）。`grep -c 'op://<VAULT>' .config/mcp-repo-relay/ghro.toml` が `0`、`"$B/mcp-repo-relay" doctor ghro` の `config ghro` の行が `ok`。もう一度、`X-MCP-Readonly` の `grep` が `1` であることを見る。
3. **write が出ていないことの確かめ（host ごと。prompt の前）。** host の MCP の一覧（host-protocol-probe.md の §4.1〜§4.4）で、`ghro` の tool の名前を全部見る。
   - 出てよいのは、次の 9 個だけ: `list_pull_requests`、`search_pull_requests`、`pull_request_read`、`issue_read`、`list_issues`、`search_issues`、`actions_get`、`actions_list`、`get_job_logs`。
   - **次の 7 個（write）の1つでも出ていたら、prompt を送らない:** `create_pull_request`、`update_pull_request`、`issue_write`、`add_issue_comment`、`add_reply_to_pull_request_comment`、`pull_request_review_write`、`add_comment_to_pending_review`。ほかの名前が出たときと、名前の一覧を見られない host でも、送らない。
   - 送らないと決めたら、host を閉じ、4 で片づけ、出た tool の名前だけを知らせる。
4. **片づけ（途中でやめたときも）。**
   1. hub が動いている間に、`both ps` で、`REPO` がこの試しのフォルダで、`SERVER` が `ghro` の行の KEY を控え、`docker ps -a --no-trunc --filter "label=mcp-repo-relay.key=<KEY>" --format '{{.ID}} {{.Names}}'` の ID を控える（KEY が2つなら、2つとも）。
   2. host を全部閉じる。`both stop ghro --root "$P/repo"`。2つとも `stopped: ...` か `not running: ...` で、`exit=0`。行の `key ...` が、控えた KEY と合うことを見る。
   3. 1 の `docker ps` をもう一度打ち、何も出ないことを見る（Docker の context と `DOCKER_HOST` が、1 で控えたものと同じ端末で）。残っていて、ID が控えと同じときだけ、`docker rm -f <その ID>`。
   4. 全部通ったら、`cd /` と `rm -rf "${P:?}"`（参照の入った定義と、一時の host の設定が消える）。通らなければ、フォルダを残して知らせる。

#### #59 の手順（S3）

**誰も実行していない下書き。** 行う人（ユーザー）が、確かめながら直す。相手は、GUI から起動する host（Cursor（IDE）など）。(R) か (W) かは、ユーザーが S3 の場で選ぶ。

1. **先に、GUI から起動した host が渡す PATH を見る。** host-protocol-probe.md の §4.6 の回（probe。本物の `op` も `docker` も実行しない）を、同じ host、同じ起動のしかた（Dock など）で行い、`lookup docker` の行を見る。
   - `(none)` で、括弧の中に `/opt/homebrew/bin/docker` か `/usr/local/bin/docker` が出れば、**元の PATH に `docker` がなく、補完した所で見つかる**。続く 2〜4 が、補完の確かめになる。
   - パスが出れば（元の PATH で見つかる）、その host では補完は要らない。2〜4 で tool が使えても、**補完は「未測定」と書く**。
   - どちらにも出なければ、2〜4 は行わない（docker の upstream は起動できない）。そのことを書く。
2. 定義と、host の設定を用意する。
   - **(R)** 【本物の op】【本物のコンテナ】【外向きを止めない】【MCP host】: 上の「read だけの github の定義（S3）」の 1 と 2。続けて `hostconf ghro 150`。
   - **(W)** 【本物のコンテナ】【外向きを止めない】【MCP host】: token を持たない定義。**参照は、一度も書かない。** 上の 1 の代わりに、`[upstream]` の表だけを写す（`[secrets]` と `[inject.headers]` の2つの表が、初めから入らない）。

     ```sh
     newroot
     cd "$P/repo"
     "$B/mcp-repo-relay" init github
     (umask 077; /usr/bin/sed -n '/^\[upstream\]$/,/^$/p' .config/mcp-repo-relay/github.toml.example > .config/mcp-repo-relay/ghro.toml)
     grep -c -E '^\[|op://' .config/mcp-repo-relay/ghro.toml
     hostconf ghro 150
     docker context show
     echo "DOCKER_HOST=${DOCKER_HOST:-(not set)}"
     ```

     `1`（`[upstream]` の1行だけ）が出なければ止める。
3. host を、1 と同じ起動のしかた（ターミナルからではなく）で起動し、`$P/repo` を開く。`ghro` の承認を聞かれたら許可する。
   - **(R)** 1Password のダイアログを承認する。上の「write が出ていないことの確かめ」を通してから、「server `ghro` の tool `list_pull_requests` を、`kiyohara/mcp-repo-relay-e2e` を相手に1回だけ呼んでください。ほかの tool は使わないでください」と頼む（モデルを呼ぶ）。合格: 答えが返る。
   - **(W)** ダイアログは出ない。host の画面では、server が失敗と出ることがある（認証の失敗が、`tools/list` だけでなく `initialize` で出ることもある）。それは不合格ではない。prompt は送らない。
4. `both logs ghro --root "$P/repo"` のどちらかに、起動の後の時刻の `hub is ready` の行があることを見る。**(W) で数えてよいのは、この ready だけで、「補った PATH の `docker` でコンテナが起動し、認証の要らない ready の確かめが通った」という部分の証拠**（tool が使えることは示さない）。実測の欄に、(R) か (W) か、1 の結果、ready が出たか、(R) なら tool の答えが返ったかを書く。
5. 片づけ: 上の「read だけの github の定義（S3）」の 4（(R) も (W) も同じ）。1 の probe の片づけは、host-protocol-probe.md の §7。

| # | 確かめること | 手順の要点 | 期待する結果 | 実測（版、日付） |
|---|---|---|---|---|
| 57 | docker の upstream で、hub の kill -9 の後に残るコンテナと、その確かめ方と消し方（README §7 の「残った upstream」の行） | **【本物の op】【本物のコンテナ】【外向きを止めない】**（S1。上の「#57、#58 の準備（S1）」の後） docker の server で、#54 の 1 と同じ形で relay から hub を起動し（動いていないことを確かめ、時刻を控えてから `send`）、`ps` の `UPSTREAM` の `docker "<name>"` と `<key>` を控え、`notehub <key>` の後に `killhub`（照らしが控えと合ったときだけ kill -9）。**その hub が使った Docker の上で**（同じ `DOCKER_HOST` と context の端末で）、`docker ps -a --no-trunc --filter label=mcp-repo-relay.key=<key> --format '{{.ID}} {{.Names}}'` で残るコンテナを見て、その ID を控える（ID と名前だけを出す。既定の `COMMAND` の欄は config の引数を出しうるので使わない）。`docker ps` は CLI のプロセスを見ないので、CLI は `ps` の行の `docker CLI pid <pid> exists` / `does not exist` で見る（自動のテスト `TestAcceptKill9` が見た `exists` は、偽の `docker` の CLI が hub の後も生き続ける形を写したもの。本物の `docker run` の CLI がどちらになるかを、ここで確かめて書き留める）。`doctor` を実行し、`it is the recorded container, on the current Docker; to check it and remove it, see the README (section 7, the row on upstreams left behind), on the Docker that the hub used` の行に出た名前が、控えた ID の名前と同じときだけ、同じ Docker の上で `docker rm -f <控えた ID>` で消す（名前で消さない。確かめてから消すまでに名前が使い回されれば、名前は別のコンテナを指しうる）。別の Docker（別の `DOCKER_HOST` か context）の上で同じ名前を見ても、それが残りとは言えないので消さない。この時点の手がかりは `meta.json` にあり、`leftovers` はまだない。次に `send` で新しい hub を起動し（`leftovers` に持ち越される）、`stop` で止めた後、対象の key、残りが片づいたこと、session がないことを確かめてから、案内のとおり `leftovers` を消す | kill の後、コンテナは残る（`docker ps` に名前が1つ）。`ps` は `left` と `may be left (from meta.json): ... docker container "<name>"; ...; the container is not checked (doctor checks it)`（`meta.json` からの知らせは、次の hub が起動するまで消えない）。`doctor` は「記録のコンテナ」の行（`warn`、`exit=0`）。`docker rm -f` の後の `docker ps` は何も出さない。M3 の残りの知らせ（`ps`、`doctor`、`stop` の行と、次の hub の WARN）には `docker rm -f` が出ない（hub のログには、hub 自身の後始末の結果の `docker rm -f did not confirm ...` の WARN が出うる） | |
| 58 | `stop` の時間（本物の Docker） | **【本物の op】【本物のコンテナ】【外向きを止めない】**（S1。上の「#57、#58 の準備（S1）」の 5、6） 動いている docker の hub に `stop` を実行し、始めから結果の行までの時間を、利用者の側で測る（合否の基準にしない）。別に、upstream の ready を待っている（`ready_timeout` の中の）起動の途中の hub に `stop` を実行し、`waiting up to 2m20s for it to answer` の行からの時間を記録する | 結果は `stopped: ...`（`exit=0`）。58 秒（`StopBudget` + 10 秒）は POST を送った時からの期限で、コマンドの始めからの時間ではない。起動の途中の hub は、既定で 140 秒まで待つ（`ready_timeout` が上限の 5 分なら 410 秒）。待つ間に lock が空けば、POST を送らずに終わり、0 になりうる（その行を書き留める）。待つ間に起動が失敗すれば、`stopped: ...` 以外の結果も正しい（何が出たかを書き留める） | |
| 59 | GUI から起動した host での PATH の補完（README §5.1、§12 の M4） | **【本物の op】【本物のコンテナ】【外向きを止めない】【MCP host】M4 の手順（2026-12-16。J1 の 1b の決定 (R)。S3）: 上の「#59 の手順（S3）」**（使い捨ての git の repo に置く、read だけの docker の定義。E2E 用の PAT の参照。先に GUI の PATH を見る）。(W)（token を持たない定義。【本物の op】なし）を選んでもよいが、部分の確かめになる（設計メモ J1、§15）。どちらで行ったかを実測の欄に書く。以下は元の手順: **本物の host は、ユーザーが起動する。** `op://` のない定義（token はダミーか `env:`）の docker の server で行う（`op://` を使うと本物の `op` を呼ぶ道になり、PATH の確かめには要らない）。前提として、`docker` が、補う先（`/opt/homebrew/bin` か `/usr/local/bin`）にだけあり、GUI の host が relay に渡す元の PATH にはないことを、記録する（元の PATH をどう見たかも）。Dock などから起動した host で server を使い、docker の upstream が起動して tool が使えることで、relay が補った PATH の `docker` が使えたことを見る。relay は補った環境を hub に渡すので、ふつうの、relay が起動した hub の `hub.log` に `added directories at the end of PATH` の行は出ない（その行は、補う前の環境で起動された hub が足したときだけ）。端末から実行した `doctor` は、host の環境を見ない | 元の PATH に `docker` がなくても、docker の upstream が起動し、tool が使える | |
| 60 | `hub.log` の量（README の D78） | 本物の host で、ふだんどおり使った後の `hub.log` の大きさを、`doctor` の `hub.log is <size>` で記録する（きれいに止まった key は `ps` に出ないので、`doctor` で読む。使った日数と、セッションの数も）。この確かめのために relay や `op` を動かさない | 回転を入れるか、入れるならどの形かを決める材料にする（README §12 の M4） | |

## 7. M4 の立ち会いの回（S1、S2、S3）

**この節と §8、§9 の手順は、誰も実行していない下書き（2026-12-16 に書いた。M3 の §6 と同じ扱い）。** 期待する行と終了コードは、設計メモ [design/m4-github-e2e.md](design/m4-github-e2e.md)（§3、§4、§5、§7、§11、§15）と、`scripts/manual/e2e/run.sh` とそのハーネス（`internal/e2e`）の文と照らして書いた（端末の行と `run.sh` の文は、2026-12-22 に、§8 の頭の時点のものと照らし直した）。行う人（ユーザー）が、確かめながら直す。直したところは、オーケストレーターに知らせる。

- 回は3つ。S1（1Password と E2E）と S2（Docker の前提）は、ユーザーが Mac の前にいるときに行う。S3（host とユーザーの確かめ）は、ユーザーだけが行い、何回かに分けてよい。**どの項目も、ちょうど1つの回に入れる**（任意の項目も。行わなければ、その行に「行わなかった」と書き、ほかの回に回さない。設計メモ §11）。
- 順: S2 は、いつ行ってもよい（この手順書が main に入った後）。S1 は、P1、P2a、P2b とこの手順書が main に入った後。S3 は S1 の後。
- どの回も、手順を実行するのはユーザー本人。エージェントは、準備と、記録の読み取り、文書への写しを受け持つ（J2）。
- 結果は、各番号の行の実測の欄に、ユーザーが直接書くか、記録をオーケストレーターに渡す。どちらでも、次は書かない: 参照（`op://` の実際の文字列）、vault と item の名前、ホームのパス、ユーザー名（プロセスの持ち主は `self`、`root`、`other` のどれかで書く）、tool の答えの本文、生の `hub.log` と端末の出力（参照や `op` の文が出うる）。**手順が思ったとおりにいかなかったときも同じ:** 渡すのは、止まった段、終了コード、この手順書に書いてある固定の行と語のどれが出たか、だけ。E2E リポジトリの名前と、issue と PR の番号は書いてよい（設計メモ §3.10）。

### 7.1 回の前に用意するもの（ユーザー）

| # | 用意するもの | どの回 | 手順と、確かめ方 |
|---|---|---|---|
| U1 | #53〜#56（§6）を行い、結果をオーケストレーターに渡す | S1 の前 | §6 の手順のまま（本物の `op`、Docker の upstream、host は使わない）。道具の関数の出力が期待と違えば、関数の名前と、違った所を知らせる（K10。#57 で使う前に、オーケストレーターが関数を直す）。**S1 の前提。これが済み、直しが main に入るまで、S1 の #57、#58、#29〜#31 を始めない**（`killhub` の照らしと `cleanup` を、本物の docker の hub で初めて試すことになるため） |
| U2 | E2E 用の PAT（fine-grained） | S1 | Repository access は `kiyohara/mcp-repo-relay-e2e` だけ。権限は README §14.4 の推奨（Metadata: Read、Issues: Read and write、Pull requests: Read and write、Actions: Read、Commit statuses: Read。Contents: No access）。有効期限は 30〜90 日。値は 1Password の item だけに置く（ほかの場所に貼らない） |
| U3 | 参照のファイル | S1（#57〜#59 の定義にも使う） | E2E 用の PAT の item の `op://` の参照を、1行だけ書いたファイル。**このリポジトリの作業ツリーの外**（ほかの worktree と、別の clone の中にも置かない。ハーネスが見るのは、`run.sh` を実行する作業ツリーの中でないことだけ）。**書く前に、自分だけの権限にする:** `(umask 077; : >> <参照のファイル>)`、`chmod 600 <参照のファイル>` の後に、端末のエディタで開いて、参照を貼る（参照をコマンドラインに打たない）。symlink にしない（ハーネスが断る）。確かめ: `ls -l <参照のファイル>` の mode が `-rw-------`（`-r--------` も通る）で、持ち主が自分。`wc -l < <参照のファイル>` が `0` か `1`（終わりの改行は1つまで。`internal/e2e/reffile.go`）。中身を画面に出さない |
| U4 | 照合用の 1Password の項目 | S1（§1）、S3（#45、#46 の (b)） | §1 の「準備」のとおり。**欄を2つ**（`token` = `github_pat_dummy` と、#12 で使う `token2` = `github_pat_dummy2`）。本物の PAT の項目は使わない。S3 が終わるまで消さない |
| U5 | image | S1、S2 | 【本物のコンテナ】ではない（pull だけ）。`docker pull ghcr.io/github/github-mcp-server@sha256:f8ee4dedc7d5c8cb32854ab91cc92a31c55a8a5510708cf8742e9f9427588ca6` と `docker pull golang:1.26.11`（どちらも合意済み。README §5.2）。`scripts/dev-doctor.sh` で、github-mcp-server の image が手元にあると出る。E2E は何も pull しない。ハーネスは `DOCKER_*` の変数なしの、HOME の Docker の設定（context）で image を探すので、`DOCKER_*` を使っている端末で pull したときは、変数を外した端末で `docker context show` と `docker image inspect <image>` を見る（§8.0 の 3） |
| U6 | `dev` コンテナの image と、Docker Desktop | S1、S2 | `scripts/dev-doctor.sh`（何も入れず、`op` も実行しない）が通る。`run.sh` は、起動のたびに `dev` コンテナで vet、lint、ビルドを行う |
| U7 | 作業する checkout と端末 | S1 | main の最新を checkout したフォルダ（P2b の入った版）。S1 の `run.sh` は、全部同じ checkout から実行する（掃き出しは、その checkout の `bin/e2e-records/` の記録に依る）。`bin/e2e-records/` を消さない。端末のウィンドウを3つ（`run.sh`、2つ目、3つ目）。`run.sh` は端末のウィンドウで直接実行し、出力をファイルや pipe（`tee`、`script` など）に向けない（§8.1） |
| U8 | S3 の前に決めること | S3 | 【ユーザーが決める】が4つ。(1) #45、#46 の server の定義（§5。決めなければ (b) で行う）。(2) #59 を (R) で行うか (W) で行うか（§6 の「#59 の手順」。S3 の場で選んでよい）。(3) host の確認の未測定の回を測るか（K6。飛ばす / フラグの回 / 全部の回。§7.4 の「host の確認の、3つの選び方」）。(4) §9 の試しを行うか、その token（§9 の頭の箇条。決めるまで行わない）。ほかに、#42〜#44 の別のユーザーのアカウントを作るか（ユーザーが作る）。host から relay を呼ぶ形は、この手順書では、絶対パスを、コミットしない設定に書く形にそろえてある（PATH に置くのはホストへのインストールなので、行わない） |

オーケストレーターが、S1 の前に行うこと: github-mcp-server v2.3.x の patch が出ていないかを確かめる（J9。security の修正でなければ v2.3.0 のまま）。

### 7.2 S1: 1Password と E2E（見込み 2.5〜3 時間【推測】。任意の項目を除く）

見込みの内訳（2026-12-16 に数え直した。どれも推測）: `run.sh` は起動ごとに、`dev` コンテナでの vet、lint、ビルド（数分）を行う。`--resolve-only`（下の 1）はそこで終わり、ほかの起動は、`y` の後に、1、1a、形の段（2〜5 の読み）を行う。S1 の起動は、少なくとも3回（下の 1、4、5）で、403 や掃き出しがあれば増える。5 は、追加の段（`--wait-idle` の 100 秒、`--pause-for-port` の別の端末での確かめ、`--kill-upstream` の承認）を含む。3 の §1 は 30〜45 分、7 の #57、#58 は 20〜30 分。

- **前提:** P1、P2a、P2b とこの手順書が main に入っている。`CLAUDE.md` に「立ち会いの回の例外」の文がある。§7.1 の U1〜U7（**U1 は、K10 の関数の確かめが済んでいること**）。
- **行うこと（順に。コマンドは、どれも、作業する checkout の root で打つ）:**
  1. **パスの下見:** `scripts/manual/e2e/run.sh --resolve-only --op-ref-file <参照のファイル>`（§8.3 の 1）。出た `op` と `docker` の絶対パスが、自分の 1Password CLI と Docker の CLI でなければ、ここで止める。
  2. **【本物の op】** `op --version` の確かめ（D18）: 1 で出た `op` のフォルダを PATH の先頭にして `PATH="<1 で出た op のフォルダ>:$PATH" scripts/dev-doctor.sh --e2e`。`op` の行の版を書き留める（§1 の #3。承認のダイアログは出ない見込み）。
  3. **【本物の op】** §1 の #1〜#12、#10a、#14、#15（端末。#14 と #15 は §1 の「M4（2026-12-16）」の箇条の形）。
  4. **【本物の op】【本物のコンテナ】【外向きを止めない】最初の本物の run = 形の照らし（E2E リポジトリを読むだけ。何も書かない）:** `scripts/manual/e2e/run.sh --shapes-only --op-ref-file <参照のファイル>`（§8.3 の 2）。relay A、本物の `op`、本物のコンテナは、ここで初めて動く。**合格しなければ、5 と 6 は行わない。** 合わなかった行の分類（`summary.tsv`）をオーケストレーターに渡す（P6 で読み方を直す）。直した後（形、PAT の権限）は、4 をやり直し、合格を見てから 5 へ進む。7、8 は、5 と 6 に依らないので行ってよい。
  5. **【本物の op】【E2E への write】【本物のコンテナ】【外向きを止めない】最初の全体の run（記録の型の1回目）:** `scripts/manual/e2e/run.sh --op-ref-file <参照のファイル> --pause-for-port --wait-idle --kill-upstream`（§8.3 の 3）。形の段が、4 と同じく、もう一度先に走る（通らなければ、何も書かずに止まる）。`--kill-upstream` のため、`y` の後に `run.sh` が自分のシェルで `docker context show` を1回実行する（本物の Docker の CLI。コンテナは動かさない）。#13 と #16 は、この「最初の全体の run」で見る（4 でも同じダイアログが出るが、そこでは見なくてよい。§1 の「M4（2026-12-16）」の箇条）。追加の段で、#32 の github-mcp-server の port の持ち主（§3）、#52、#50 を見る（追加の段は、§8.3 の 3 の条件がそろったときだけ走る）。
  6. **【本物の op】【E2E への write】【本物のコンテナ】【外向きを止めない】権限の 403 があれば:** PAT の権限を変えて、§8.5 の表のとおりにやり直す（どの起動をやり直すかは、行の番号と目的の欄で決まる。回収の 403 は `--sweep-only` が先、形の段の 403 は `--shapes-only`、ほかは `--only <組>`）。想定外の失敗（`unexpected`）では、権限を変えない。
  7. **【本物の op】【本物のコンテナ】【外向きを止めない】#57、#58:** §6 の「#57、#58 の準備（S1）」の後、表の行のとおり。
  8. **【本物の op】【本物のコンテナ】【外向きを止めない】任意:** #31 の前景の形（SIGINT と終了コード 0。J12）、#30、#29（§2 の「#29〜#31 の手順（S1）」）。行わなければ、その行に「行わなかった」と書く。
  9. **終わり:** 5、6 の後の `bin/e2e-records/` の記録をオーケストレーターに渡す（§8.8）。PAT の権限を変えたなら、元に戻すか、推奨に入れるかを決める（§8.5）。#57、#58、#29〜#31 の作業用のフォルダは、**§6 の「docker の upstream を使った後の、片づけの前提」を全部通してから**、`cleanup` で消す（通らなければ残す）。
- **ユーザーが承認するもの:**
  - `run.sh` の起動ごと（`--resolve-only` を除く）の、パスとこの run が行うことの確かめ（`y`）。`--sweep-run`、`--settle`、`--settle-none` は、さらに1つずつ問いがある（§8.6）。
  - E2E リポジトリへの write（5、6 と、要れば §8.6 の `--sweep-only` などの実行そのもの）。
  - 1Password のダイアログ。**下の数は、どれも見込み【推測】**（hub が1つ立つごとに1回、と置いて数えた。実際に何回出るかは、S1 で測るものの1つで、1Password の設定と版でも変わる。違っても、手順の失敗ではない。見たとおりの数を書く）: 1 は 0。2 は 0。3 は 10 回前後。4 は 1。5 は 2（最初の hub と、`--kill-upstream` の後の hub。回収のために新しい relay を起動したら、もう1回出うる）。6 は、やり直しの起動ごとに 1。§8.6 の `--sweep-only`、`--sweep-run`、`--settle`、`--settle-none` も、起動ごとに 1。7 は 2（`send` の最初の hub と、kill -9 の後の hub）と、#58 の2つ目で 1。8 は #31 で 1、#30 で 1、#29 で 1。合わせて、任意と、403 と掃き出しの起動を除いて 15 回前後。
  - PAT の権限の変更（6。GitHub の画面で、ユーザーが行う）。
- **記録:** §1 の実測の欄（文の型と終了コード）。§1 の #13〜#16、§3 の #32 の4（持ち主）、§5 の #50、#52 の実測の欄（`run.txt` の `extra` の行と、端末に出た固定の行。§8.3 の 3、§8.8）。`bin/e2e-records/<時刻>/` の `run.txt` と `summary.tsv`。#57、#58（と任意の #29〜#31）の実測の欄。承認のダイアログの回数（5 の終わりにハーネスが聞く）。
- **失敗したときの戻し方:** 最初の本物の run で起きそうなことは §8.0。§8.6（残ったものを片づける。§8.6.2 の表で場合を選ぶ。手で閉じるのは §8.6.1 を通したものだけ）と §8.7（異常な終わりで残るもの）。#57、#58、#29〜#31 は、§6 の「docker の upstream を使った後の、片づけの前提」（通るまで `$D` を消さない）。PAT の権限を変えたまま終わらない。

### 7.3 S2: Docker の前提（見込み 1〜1.5 時間【推測。測っていない】。`op` なし、E2E リポジトリなし）

- **前提:** この手順書が main に入っている。§7.1 の U5、U6。
- **行うこと:** §2 の #17〜#28。§3 の #32、#33（Docker Desktop の列だけ。Linux の列は測らない。J8）。§3 の「#38 の手順（S2）」。どれも【本物のコンテナ】。
- **ユーザーが承認するもの:** 回のはじめに1回、この回で動かす image（`golang:1.26.11`、github-mcp-server の image を `--network none` の namespace の中でだけ）と、この一覧の手順。1Password のダイアログは出ない。
- **記録:** §2、§3 の実測の欄。#38 の結果（§3 の「#38 の手順」の 6）。
- **失敗したときの戻し方:** どの項目も、**作ったときに `--cidfile` が書いた ID のコンテナだけ**を消す: #17〜#28 は `s2rm <番号>`（§2）、#32 と #33 は `portrm port` と `portrm port2`（§3 の「片づけ」）、#38 は `xrm gms`、`xrm side`、`xrm iso`（§3 の「#38 の手順」の 5）。作業用のフォルダは、その後に消す（`.cid` のファイルが、ID の手がかり）。**名前が `mrr-` で始まることは、自分が作った証拠にならない。** ID の分からないコンテナは、消さずに、数だけを知らせる。

### 7.4 S3: host とユーザーの確かめ（何回かに分けてよい。見込み: 合わせて 4〜6 時間【推測。測っていない】と、終わりの数日の日々の利用）

- **前提:** S1 が済んでいる（E2E 用の PAT で tool が通る）。P1 とこの手順書が main に入っている。§7.1 の U8 を決めてある。
- **行うこと（どの順でもよい。1回に1つの host で）:**
  - #34（§3 の「#34 の手順」）。#35（§3 の表。行の数だけ）。#36 は先送り（行わない。§3 の表）。
  - #37、#42〜#44（§4。別のユーザーのアカウント）。
  - #45〜#49（§5。#45、#46 は「#45、#46 の手順（S3）」。既定は (b)）。
  - #59（§6 の「#59 の手順（S3）」。(R) か (W)。その 1 で、host の確認の §4.6 を、相手の host だけ行う）。
  - host の確認: 下の「host の確認の、3つの選び方」で、U8 で選んだもの。
  - slapex の作業フォルダからの試し（§9）。**ユーザーの決定の後に限る。決定の前は行わない。**
  - **終わりの数日:** ふだんどおり使い、#51、#60 と `idle_timeout`（README §6.3）の材料を集める（この確かめのために relay や `op` を動かさない）。
- **ユーザーが承認するもの:** 1Password のダイアログ（host から起動した最初の hub ごとに1回の見込み【推測】。#34、#47、#48 と、#59 の (W) の定義は `op` を呼ばない）。host の trust と承認（host の画面）。【MCP host】の行は、どれもユーザーが host を起動する。
- **記録:** 各番号の行の実測の欄。probe の結果は [host-protocol-probe.md](host-protocol-probe.md) の §6（観測の結果だけ。probe の生の記録は、環境変数の名前の全部や `HOME` のパスを含むので写さない。設計メモ §7.1）。slapex の試しは §9 の表。
- **失敗したときの戻し方:** どの手順も、順は同じ: host を閉じる → hub を止め、2つの state home の両方で止まったことを確かめる（§3 の「#34 の手順」の `both stop ...`）→ docker の定義なら、その key のコンテナがないことを確かめる → 使い捨てのフォルダを消す。#34 は 3 の 4、#45 と #46 は 7、#59 と案 (a) は、§6 の「read だけの github の定義（S3）」の 4、§9 は、その 6。別のユーザーの回は §4 の「後始末」。

**host の確認の、3つの選び方**（【ユーザーが決める】U8 の (3)。手順は [host-protocol-probe.md](host-protocol-probe.md)。probe は、本物の `op`、`docker`、relay、hub を使わない。どれを選んでも【MCP host】）:

| 選び方 | 行うこと（順に） | 用意と片づけ |
|---|---|---|
| **飛ばす** | host の確認としては、何も行わない。§6.2 の未測定の欄は「未測定」のまま残す。#59 の 1（GUI の PATH）だけは、#59 を行うなら要る | #59 の 1 のための用意と片づけだけ（用意 §3.1〜§3.3、片づけ §7） |
| **フラグの回**（1時間半ほど【推測】） | Claude Code、Codex、Cursor（IDE）のそれぞれで: §4.7 の「自分で終わる回」→ §4.9（起動の待ち。Codex は `startup_timeout_sec` のありとなしの2回）→ §4.8 の (0)（ふつうの閉じ方）。任意: §4.7 の自分で終わる回の 7（モデルを呼ぶ）、cursor-agent の §4.9 | 用意: §3.1〜§3.3、続けて **§3.5 で設定ファイルを保存する**。片づけ: **§3.5 で戻してから**、§6 に結果、§7 |
| **全部の回**（フラグの回に加えて、3時間ほど【推測】） | 上のフラグの回と、§3.5 の戻しの後に: **Claude Code の C（§4.1）、`CHECK` での `claude mcp list`（§4.1）**、Codex と Cursor の変種の回（`server/discover` を送る版のときだけ。§4.2、§4.3）、§4.5（サブフォルダと worktree。host ごとに 2 回）、§4.8 の (1)、(2)（閉じ方の変種。linger の設定で）、§4.6（GUI。2 回）、任意で、対話の cursor-agent での §4.7 の手で止める回（§4.4 の 5） | 用意: 同じ。§4.5 の worktree（`check-wt`）と、§4.8 の linger の設定。片づけ: §4.8 の後に設定を戻す（§3.5）、§6 に結果、§7 |

- **Claude Code の順の決まり**（同 §1.1）: probe を読み込む起動は、A、B、D、D2 の間に挟まない。フラグの回、C、`claude mcp list`、§4.5、§4.6、§4.8 は、どれも D2 の後。A、B、D、D2 は 2026-12-06 に済んでいる（同 §6）ので、いまは、この決まりに当たらない。A、B、D、D2 を測り直すなら、先に、まとめて行う。
- #59 の 1 の §4.6 も、Claude Code で行うなら、同じ決まりに当たる。

## 8. E2E（`scripts/manual/e2e/run.sh`。S1）

**誰も実行していない下書き**（§7 の頭と同じ）。フラグと端末の行は、PR #91（P2b）の `scripts/manual/e2e/run.sh` と `internal/e2e`、`internal/e2e/harness` の、`d7caab2` の時点のもの（2026-12-22 に合わせ直した時点で、PR #91 はまだ main に入っていない。入る前に名前や振る舞いが変わったら、この節を直す）。E2E の設計は、設計メモ §3。

### 8.0 最初の本物の run で起きそうなこと（起きやすい順）

PR #91 の本文の「Where the first real run may break」による。どれも推測で、まだ誰も見ていない。

| # | 起きること | 何が見えるか | 何をするか |
|---|---|---|---|
| 1 | 本物の server の答えの形が、偽物と違う（tool の一覧、404 の文、検索、Actions の答え） | ふつうは書く前に止まる。行は、止まった所で違う。**行 1（tool の一覧）:** `row 1 (tools/list): did not pass (...)` と `missing tool:` などの行、または `row 1 (tools/list): the answer could not be read (or it has a next page)`。**行 1a（merge の試し）:** `row 1a (allowlist probe): <passed でない語>`。1 か 1a が通らなければ、続けて `rows 1 and 1a did not pass: nothing is written`。**形の段（行 2〜5）:** `the read-only stage did not pass: nothing is written (no settling, no sweep, no group)` | 何も書いていない。端末に出た、合わなかった所（行の番号、tool、メソッド、固定の語）と `summary.tsv` の該当の行を控えて、オーケストレーターに伝える。端末の内容そのものは、PR やコメントに貼らない。前の run が残したものがあれば §8.6 の (i) |
| 2 | hub の socket のパスが、Mac の上限（103 バイト）を超える | `y` の前の説明と、始めの `e2e: temporary folder for the socket: /tmp/mrr-e2e-...` | 何もしない（ハーネスが `/tmp/mrr-e2e-*`（0700）に切り替える。後片づけで消える）。残ったときは §8.7 |
| 3 | Docker の context の違いで、image が見つからない（ハーネスは `DOCKER_*` の変数なしの、HOME の Docker の設定で動く） | 書く前に止まる。`docker image inspect of the image of the preset did not end with 0, with the Docker settings of your HOME (no DOCKER_* variable): ...` | 同じ端末で、`DOCKER_*` の変数を外して `docker context show` と `docker image inspect <image>` を見る。image がなければ pull（§7.1 の U5。合意済みの image）。context が違えば、ユーザーが直す |
| 4 | 1Password の承認が遅れる、断られる、出ない | `e2e: approve the 1Password prompt now` の後、進まないか、relay A が起動しない（`relay A did not start: ...`） | 書き込みはない（承認は、読みより前）。secret の解決は 90 秒の枠。`initialize` には期限がないので、固まったら Ctrl-C（§8.7）。何秒で何が出たかを書き留める（§1 の #6 の材料） |
| 5 | 形の段は通ったが、最初の作成の後の、同一性の読みが合わない（形の段は、同一性とページ分けを確かめない） | `row 6 (create the issue): the item is not one of this run ...`（PR なら `rows 11 and 12 (create and label the pull request): ...`）。run は止まり、終わりの回収が、その番号をもう一度読んで閉じようとする。それでも確かめられなかったときだけ、`NOT RECOVERED:` の一覧が出る | まず、終わりの回収の結果を見る（`NOT RECOVERED:` に出なければ、回収は確かめられている）。出たら §8.6 の (g) |
| 6 | 要求に答えがない（期限の 120 秒を過ぎた。または、その前に答えが失われた: relay が終わった、relay の出力を読めなかった、など） | 10 秒を過ぎると `e2e: waiting for the answer to <何> (it is given up after 2m0s)`（`<何>` は tool の名前。method があれば、空白と method が続く。tool の一覧なら `tools/list`）。期限が来ると `no answer to <何> within 2m0s: taken as no answer`、ほかの理由なら `no answer to <何>: <固定の誤り>`。run は、決まった境目（次の行や、次の組に進む前）で止まり、回収へ進む。もう始まっていた操作、掃き出し、回収は、その中の呼び出しを、まだ続けることがある（止まるときの行は `a request got no answer within 2m0s: the run stops (the recovery goes on)` か `a request got no answer: the run stops (the recovery goes on)`。作成の答えがなかったときなど、run がもう止まっていれば、この行は出ない）。答えがなかったものに write があれば、終わりに `a write got no answer: ...` と一覧 | write の一覧が出たら §8.6 の (h)。出なければ、出た固定の行を控えて、オーケストレーターに伝える。どちらでも、その run は成功にならない（`FAIL: request-without-answer`） |
| 7 | `initialize`、server からの要求、relay の終わり方が、偽物と違う（PR #91 の本文の 6） | 別のプロトコルの版なら、relay の起動で止まる（`relay A did not start: ...`）。呼び出しの途中で、ハーネスが読めない行が1つでも来れば、6 と同じく「答えがない」として止まる | 起動で止まったなら、書き込みはない。出た固定の行を控えて、オーケストレーターに伝える。途中なら 6 と同じ |
| 8 | 作成の答えが読めず、印の検索も、ちょうど1件を見つけられない（**`verdict: stopped` でも、番号の分からない issue か PR が、GitHub に残っていることがある**） | `row 6 (create the issue): the result of the creation is not known: the marker did not find exactly one item`（PR なら `rows 11 and 12 (create and label the pull request): ...`）。**`NOT RECOVERED:` も `a write got no answer: ...` も、出ないことがある** | §8.6 の (e)。片づいたと考える前に、必ず見る |

**Known limit（計画したが、入っていないもの。PR #91 の本文の Known limits にもある）:** E2E リポジトリに、終わった workflow の run が1つもないと、`actions` の組のうち、終わった run を要る呼び出し（run、job、log、artifact）は、`not-run`（理由 `precondition`）と記録されて終わる。設計メモ §3.5 は、PR を作った後に `actions` の組をやり直すと書くが、ハーネスは、やり直さない。それだけでは run は失敗にならず、行わなかった行は完了に数えない（J12）。終わった run は、もうあるので、ふつうは当たらない見込み。当たったら、E2E リポジトリの workflow が1回終わった後に `--only actions` を行うかを、オーケストレーターと決める（`--only actions` も掃き出しを行う。§8.2）。

### 8.1 決まり

- **実行するのはユーザー本人だけ**（J2）。エージェントは実行しない。
- **コマンドは、どれも、作業する checkout の root（`scripts/` のあるフォルダ）で、`scripts/manual/e2e/run.sh` と打つ。** `run.sh` だけでは、zsh の PATH にないので動かない（下の文で `run.sh` と書くのは、このスクリプトの名前）。
- **端末から実行し、出力をファイルや pipe に向けない。** `run.sh` は、`--help`（`-h`）を除き、stdin、stdout、stderr の3つが全部端末でなければ、何もビルドせずに 1 で終わる（`run it from a terminal: stdout is not one (do not redirect or pipe it)` など）。server の答えと、relay と 1Password の診断が、端末にだけ出るようにするため。
- `run.sh` を実行すると、何をするかの一覧（`This run:`。渡したフラグで行が変わる。§8.2 の終わりの表）を出して `y` を待つ。`y` の後は、【本物の op】【E2E への write】【本物のコンテナ】【外向きを止めない】（`--resolve-only` と `--help` を除く。`--shapes-only` は E2E リポジトリを読むだけで、書かない）。送る token は、参照のファイルの E2E 用の PAT だけ。PR を merge しない（表の 1a が、いま無いと確かめた番号の PR の merge を1回だけ試し、断られることを見る）。`main` と `e2e-fixture` は変えない（PAT に Contents の権限がない）。
- **run が始まるたびに、新しい一時の state home と、新しい hub が立つ。** 始まらない起動（`--resolve-only`、`--help`、`y` のほかの答え、始める前の検査で断られたもの）のほかは、起動ごとに承認のダイアログが1回出る見込み（`--kill-upstream` では、もう1回。relay A が終わったか、relay A との接続が使えなくなって、回収のために新しい relay を起動したときも、出うる）【推測。何回出るかは、S1 で測るものの1つ】。
- **書き込みを出しうる全部のモード**（全体、`--only`、`--sweep-only`、`--sweep-run`、`--settle`、`--settle-none`）で、先に、表の 1、1a と、2〜5 の読みだけの段（形の段）を通す。通らなければ、決着も掃き出しも組も行わずに止まる（何も書かない）。「通る」は、1 と 1a が合格し、全部の要求に答えがあり、2〜5 の読みに想定外の失敗（`unexpected`。形が合わないものを含む）がないこと。権限で断られた読み（403）、読むものがなくて行わなかった読み、artifact の download への答え（どんな答えでも）は、write を止めない（記録には残る）。
- 起動のたびに（`--help` と、フラグや端末の検査で断られたときを除く）、`dev` コンテナで、tag つきの vet と lint、darwin のテスト用バイナリ（`bin/e2e/harness.test`）と `bin/mcp-repo-relay` のビルドを行う（数分かかりうる【推測】）。
- **呼び出しごとの期限は 120 秒**（10 秒を過ぎると、何を待っているかの1行が出る）。答えのない要求が1つでもあれば（期限切れに限らない）、run は、次の境目で止まり、回収へ進む（§8.0 の 6）。
- **期限のない待ちは2つ**（どちらも 1Password の承認を待つ）: 各 relay の起動（`initialize`）と、`--kill-upstream` の後の `tools/list`。固まったら Ctrl-C で抜ける（§8.7）。**例外は、回収のための新しい relay の起動:** 1回目の Ctrl-C では、この待ちは終わらない。2回目は run の全体をすぐに終わらせ、作ったものが開いたまま残る（§8.7 の「回収のための新しい relay」）。
- **同時に2つ走らせない。** ハーネスは lock を1つ取るが、その lock が防ぐのは、同じ Mac の、同じ `TMPDIR` の run どうしだけ。別の Mac や、`TMPDIR` の違う端末の run は、ユーザーが、走らせないことで守る。
- **`bin/e2e-records/` のフォルダを、消さない、動かさない、書き換えない。** 掃き出しと決着は、起動のたびに、ここの記録の全部を読む（設計メモ §3.9）。1つのフォルダは、その run が作ったものだけでなく、前の run のものの回収と決着の行も持つので、1つでも抜けると、ほかの記録が指す相手がなくなる。S1 の `run.sh` は、全部同じ checkout から実行する。
- 端末の行の頭は、`run.sh` の行が `e2e-run: `、ハーネスの行が `e2e: `（下では、この頭を省いて書く）。relay の stderr、hub の行、`e2e: [terminal only, not recorded] ...` のかたまりは、端末にだけ出る。端末の内容を、PR やコメントに貼らない（参照や `op` の文が出うる）。

### 8.2 フラグ（PR #91 の本文の一覧）

| フラグ | 意味 |
|---|---|
| `--op-ref-file <path>` | 必須。参照のファイル（§7.1 の U3）。ハーネスに渡るのはパスだけ |
| `--help`、`-h` | フラグを出して終わる。端末の検査の前に答える。何もビルドせず、何も実行しない |
| `--resolve-only` | `This run:` の一覧と `y` の問いの**前**に終わる。門（1、1a）も形の段も走らない。一緒に渡したほかのフラグの組が正しいかも見ない（組の誤りは、`y` の後にしか分からない。下の「フラグの組」）。`dev` コンテナで、vet、lint、テスト用バイナリと relay のビルドを行い、テスト用バイナリを resolve の形で実行する（`op` と `docker` の解決、参照のファイル、relay のバイナリを確かめる）。2つの絶対パスを出して 0 で終わる。Docker が動かすのは `dev` コンテナだけ（端末の PATH の `docker` で）。本物の `op`、upstream のコンテナ、GitHub は使わない |
| `--shapes-only` | 表の 1、1a と、2〜5 の読みだけ（形の段）。何も書かない |
| `--only <組>` | `read`、`actions`、`issue`、`pr`、`review`（`review` は `pr` も行う）。くり返してよいが、同じ組を2回渡さない。先に形の段、その後に掃き出し、その後に組。`--only read` と `--only actions` は何も作らないが、**掃き出しは行う**（前の run が残したものに書く） |
| `--sweep-only` | 1、1a、形の段、掃き出し（表の 0）。前の run が残したものを閉じる（書く。作らない）。1〜5 が通ったときだけ |
| `--sweep-run <run id>` | 終わりの行のないその run を、**今回の掃き出しに限って**「終わった」とみなす（動いていないことを問われる）。記録に終わりの行は足さないので、次の起動でも要れば、もう一度渡す。掃き出しは、その run だけでなく、残り全部を見る。くり返してよいが、同じ run id を2回渡さない。`--sweep-only` を含む |
| `--settle <run id> <issue\|pr> <number>` | その run の、番号の分からない作成は `<number>` だった、と決着する。その後に掃き出し。`--sweep-only` を含む。終わりの行のない run なら、`--sweep-run <run id>` も一緒に渡す（§8.6 の (e)） |
| `--settle-none <run id> <issue\|pr>` | その run の、番号の分からない作成は、作られなかった、と決着する。その後に掃き出し。`--sweep-only` を含む。**以後、その作成を印で探さなくなる**（§8.6 の (e)） |
| `--keep` | ふつうに終わっても、一時のフォルダを消さない |
| `--pause-for-port` | 追加の段: upstream のコンテナを出して、Enter を待つ（`docker port`、`lsof`） |
| `--wait-idle` | 追加の段: 100 秒、要求を送らず、その後に `tools/list`（#52。期限は 120 秒。答えがなければ、続く `--kill-upstream` は行わない） |
| `--kill-upstream` | 追加の段: upstream のコンテナを `docker kill` し、その後に `tools/list`（#50。承認がもう1回。この `tools/list` には期限がない） |

- run id は、印 `[mcp-repo-relay-e2e run <UTC の時刻>-<乱数>]` の `run ` と `]` の間（例: `20261216T120000Z-0a1b2c3d`）。
- **フラグの組**（`internal/e2e/harness/plan.go` の `ParsePlan`）:
  - `--shapes-only` は、`--sweep-only`（`--sweep-run`、`--settle`、`--settle-none` に含まれる形も）、`--only`、追加の段の3つと、一緒に渡さない。
  - `--sweep-only`（含まれる形も）は、`--only`、追加の段の3つと、一緒に渡さない。
  - `--settle` と `--settle-none` は、合わせて1つまで。`--sweep-run` とは一緒に渡してよい。
  - `--only` の同じ組、`--sweep-run` の同じ run id を、2回渡さない。
  - 正しくない組は、`y` などの問いの後に、ハーネスが `e2e: the flags of the run are not ones the harness takes, or do not go together` で断る（relay も `op` も起動しない）。`--kill-upstream` を渡していると、断られる前に、`run.sh` が `docker context show` を1回実行する。
- **問いの順:** (1) `op` と `docker` のパス（下の表の後の問い）→ (2) `--sweep-run` ごとの、その run が動いていないことの確かめ → (3) 決着の確かめ。どれも `y` のほかの答えなら、始めずに終わる。
- **run の中の順:** 門（1、1a）→ 形の段（`read` と `actions` の2つの組。行 2〜5）→ 決着 → 掃き出し → 書く組（`issue`、`pr`、`review`）→ 回収 → 追加の段 → 承認の数の問い → 後片づけ。読むだけの2つの組は、どのフラグでも、いつも両方が、掃き出しの前に走る。掃き出しの後に、もう一度は走らない（`--only read` でも `--only actions` でも、違いは出ない）。

**`y` の前に出る `This run:` の一覧。** 渡したフラグで行が変わる。`y` を打つ前に、下の表の「出るとき」と照らし、思っていた run と違えば `y` を打たない。`y` のほかの答えなら、`e2e-run: not confirmed; the run did not start (the real op, the upstream container and GitHub were not used)` を出して 1 で終わる（`dev` コンテナでのビルドは済んでいる）。

| 出るとき | 行の始まり（端末では、途中で折り返す） | 意味 |
|---|---|---|
| いつも | `reads the E2E repository (kiyohara/mcp-repo-relay-e2e), and tries one merge of a pull` | E2E リポジトリを読む。いま無いと確かめた番号の PR の merge を1回試し、断られることを見る（表の 1a） |
| `--shapes-only` | `--shapes-only: ends after these reads; it creates, changes and closes nothing` | 読むだけで終わる |
| `--shapes-only` のほか | `then writes to it: closes what earlier runs of this working tree left open (the sweep:` | 掃き出し（ラベルを付けて閉じる。merge しない） |
| 組 `issue` | `creates one issue with the label e2e, comments on it and edits it, and closes it` | issue を1つ作って閉じる |
| 組 `pr`、`review` | `creates one pull request (e2e-fixture to main), puts the label e2e on it, edits it, and` | PR を1つ作って閉じる（merge しない） |
| 組 `review` | `reviews that pull request: a submitted review with a comment and a reply, and a pending` | その PR に review を付ける（pending の review は消す） |
| 掃き出しだけの run、`--only read`、`--only actions` | `creates nothing` | 何も作らない（掃き出しは閉じる） |
| `--shapes-only` のほか | `writes nothing when tools/list or that merge is not as expected, when a read before the` | write に進まない条件と、write を止めない読み（§8.1） |
| いつも | `runs the 1Password CLI above: approve its dialog when the run asks (one per hub)` | 本物の `op` |
| いつも | `runs a real container of the github-mcp-server image with the Docker CLI above (one per` | 本物のコンテナ。終わりに止める |
| `--pause-for-port` | `--pause-for-port: after the calls, when nothing is left to recover, shows the upstream` | 追加の段 |
| `--wait-idle` | `--wait-idle: after the calls, when nothing is left to recover, waits 100 s and sends` | 追加の段 |
| `--kill-upstream` | `--kill-upstream: after the calls, when nothing is left to recover, kills the upstream` | 追加の段。承認がもう1回 |
| いつも | `gives up a request that gets no answer within 120 s. The waits for your 1Password approval` | 期限と、期限のない待ち（`--kill-upstream` なら2つ、なければ relay の起動だけ）。続けて `One start is different: the new relay that the recovery starts when relay A has ended or` で、Ctrl-C の例外（§8.7） |
| いつも | `makes its temporary folder in <TMPDIR> (mrr-e2e-*) and, when the socket path of the` | 一時のフォルダ。続きは、`--keep` なら `--keep: they are kept at the end`、なければ `they are removed at the end, unless a check of the cleanup fails` |

- フラグなしの全体の run では、組は全部（`issue`、`pr`、`review` の3行が出る）。`--sweep-run`、`--settle`、`--settle-none` は、掃き出しだけの run。
- この一覧の後の最初の問いは `Are these the 1Password CLI and the Docker CLI that you approve for this run? [y/N]`。`--sweep-run` と決着の問いは、その後に続く（上の「問いの順」）。

### 8.3 順: `--resolve-only` → `--shapes-only` → 全体

1. **パスの下見。** `scripts/manual/e2e/run.sh --resolve-only --op-ref-file <参照のファイル>`
   - 合格: `The run would use (resolved with the PATH that the relay completes; the resolution ran neither):` の後に `op:` と `docker:` の絶対パスが出て、`e2e-run: --resolve-only: the checks, the builds and the resolution ran. The dev container ran`、`with the docker of your PATH; the real op, the upstream container and GitHub were not used.`、`A run shows these paths again and asks.` の3行で終わる（終了コード 0）。2つのパスが、自分の 1Password CLI と Docker の CLI であることを見る（違えば止める）。この結果は後の起動に引き継がれない（どの起動も、もう一度見せて `y` を待つ）。
   - `op, docker, the reference file or the relay binary did not pass the checks (see above)` で終わったら、その上の固定の行を見て直す。参照のファイルの段なら `the reference file is not usable: <語>` で、語は `open`（ないか、symlink）、`not-regular`、`owner`、`mode`（0600 か 0400 でない）、`resolve`、`inside-worktree`、`read`、`not-one-line`、`form`（`op://` の参照の形でない）のどれか（`internal/e2e/reffile.go`）。
2. **【本物の op】【本物のコンテナ】【外向きを止めない】形の照らし（最初の本物の run。何も書かない）。** relay A と hub、本物の `op` と承認、本物のコンテナが、ここで初めて動く。E2E リポジトリは読むだけ。`scripts/manual/e2e/run.sh --shapes-only --op-ref-file <参照のファイル>`
   - `y` の後、`approve the 1Password prompt now` が出たら承認する。終わりに、見たダイアログの数を聞かれたら、数を打つ。
   - 合格（見込み）: `row 1 (tools/list): passed`、`row 1a (allowlist probe): passed`、`the read-only stage checked: the tool list, the probe, and the forms of rows 2 to 5 (the first page of each list and search)`、`not checked before the first creation: the identity of an item (...), and the next page of a list or a search`、`--shapes-only: the read-only stage passed; the run ends before any write`、`cleanup: the hub is stopped and the temporary folders are removed`、`verdict: success (record: <記録のフォルダ>)`、`e2e-run: the test binary ended with 0`。記録の `run.txt` に `note identity-not-checked` と `note paging-not-checked` の行が入る（形の段が確かめないもの。失敗ではない）。
   - **それ以外なら、全体の run（3）に進まない。** その記録の `summary.tsv` の、結果の欄が `ok` と `expected-rejection` でない行（行の番号、tool、メソッド、結果の分類、HTTP の3桁）を、オーケストレーターに渡す（§8.0 の 1。HTTP の欄は、読めなければ `none`）。端末に出た答えの文は渡さない。**何かを直した後（形を直した版、PAT の権限）は、全体の run の前に、この `--shapes-only` をやり直し、合格を見てから 3 へ進む。**`--shapes-only: the read-only stage passed; ...` が出ていても、`verdict:` が `success` でないことがある（write を止めない 403 や、artifact の download の行。§8.1）。そのときも、先に渡す。
   - 形の段が見ないもの（端末の `not checked ...` の行と、PR #91 の本文）: issue と PR の同一性の欄（リポジトリ、PR の head と base）と、2ページ目より後の一覧。同一性の欄は、全体の run の最初の作成で（残りものがあれば掃き出しで）、一覧の2ページ目は掃き出しで、初めて読まれる（合わなかったときは §8.6 の表）。検索は、2ページ目を読まない: 結果が1ページで完結していなければ、読めない答えとして扱う（`internal/e2e/answers.go`）。
3. **【本物の op】【E2E への write】【本物のコンテナ】【外向きを止めない】最初の全体の run（記録の型の1回目）。** `scripts/manual/e2e/run.sh --op-ref-file <参照のファイル> --pause-for-port --wait-idle --kill-upstream`
   - `--kill-upstream` を付けると、`y` の後に、`run.sh` が自分のシェルの環境で `docker context show` を1回実行する（本物の Docker の CLI。コンテナは動かさない）。ハーネスは、hub の環境の context と照らし、違えば kill しない。
   - 始めに `temporary folder: <パス>`（と、短い socket の置き場所を使うときは `temporary folder for the socket: <パス>`）が出る。**この1つか2つのパスを、run ごとに組にして控える**（異常な終わりの後に、どのフォルダがどの run のものかを示すのは、この控えだけ。§8.7）。前の run の一時のフォルダが残っていれば、その一覧も出る（§8.7）。
   - `approve the 1Password prompt now` の後: #13 と #16 を見てから承認する（§1 の「M4（2026-12-16）」の箇条）。
   - 形の段（2 と同じ行が、もう一度出る）の後に、掃き出し、issue、PR、review の組、回収が続く。作成の行は `row 6: created <issue と番号>`、`row 11: created <PR と番号>`。**掃き出しが、前の run のものの回収を確かめられなかったときは、何も作らずに止まる**（`the sweep could not confirm the recovery of an item: the run stops before it creates anything (the recovery goes on)`）。終わりの回収のやり直しがうまくいっても、その run は成功にならず、追加の段も走らない（§8.6 の (a)）。
   - **追加の段が走る条件**（`internal/e2e/harness/extras.go` の `ExtrasAllowed`）: 門（1、1a）が通り、run が止まらず（形の段、決着、掃き出し、同一性の確かめで止まらない）、中断も、答えのない要求もなく、未回収がない。そうでなければ `the extra stage does not run: the run did not pass, stopped, was interrupted, got no answer to a request, or left an item unrecovered` が出て、頼んだ段は全部 `not-run` と記録される。組の行の `permission-403` や `unexpected` は、それだけでは追加の段を止めない（コードを読んだだけで、実際の run では見ていない）。追加の段が `not-run` になったときに、#32、#50、#52 をどの run で測り直すか（`--only` の run に追加の段のフラグを付けるか、全体の run をもう1回行うか）は、まだ決まっていない。そのときは、オーケストレーターに伝える。
   - 追加の段（作ったものの回収の後、hub の後片づけの前。この順）:
     - `--pause-for-port: the upstream container is <名前>. In another terminal, run` の後、2つ目の端末で、出た2つのコマンド（`docker port <名前> 8082/tcp`、`lsof -nP -iTCP:<that port> -sTCP:LISTEN`。`<that port>` は、1つ目で出た port に置き換える）を実行し、COMMAND、PID と、USER の種類（`self` = 自分、`root`、`other` = ほか。**ユーザー名は書かない**）を §3 の #32 の 4 の行に書く。`Press Enter when done:` で Enter。`--pause-for-port: the container of the hub could not be read; not run` が出たら、することはない（待たずに次の段へ進む）。#32 の 4 に「測れなかった」と、この固定の行を書き、オーケストレーターに伝える。
     - `--wait-idle: no request for 100 s (#52)` の後、100 秒待つ。**#52 の合格は、`--wait-idle: tools/list after the wait: answered (<ms> ms)` の全体の形（`answered` のすぐ後に、時間の括弧）と、記録の `extra wait-idle passed` の両方。** `answered with an error (<ms> ms)` と `no answer (...)` は不合格で、その固定の語を #52 の実測の欄に書く。この `tools/list` の期限は 120 秒で、1回目の Ctrl-C でもやめる。答えがなければ、続く `--kill-upstream` は何も kill せずに `--kill-upstream: not run: a request of the extra stage before it got no answer` で `not-run` になる（#50 は未実施）。
     - `--kill-upstream: killed <ID>` と、続く `--kill-upstream: approve the 1Password prompt now (the relay starts the hub again; no deadline, Ctrl-C gives it up)` の2行の後、承認する（この後の `tools/list` には期限がない。承認が出ずに固まったら Ctrl-C）。**#50 の合格は、`--kill-upstream: tools/list after the kill: answered (<ms> ms)` の全体の形、`--kill-upstream: a new hub runs (see the files respawns and hub.log in the state folder <パス>, on your screen only, before you answer the next question: the cleanup may remove the folder)`（パスを読めなければ `state folder of the hub`）、記録の `extra kill-upstream passed` の3つがそろうこと。** 実際に承認のダイアログがもう1回出たかは、ハーネスには分からないので、別に、自分で見たとおりに書く（出た / 出なかった。出なくても、#50 の結果の語は変えない）。`not run: ...` の行（docker の context が違う、hub とコンテナが読めない、id と名前と key の label が全部合うコンテナがちょうど1つでない）なら、#50 は未実施で、その固定の語を書く。`docker kill did not end with 0 (or within its deadline)`、`the hub is the same as before the kill`、`the hub after the kill is not one hub of the key: ...` なら、その行を書く。`docker kill did not end within 1m0s. It was not stopped: it may still be running, and may still take effect later` も出ていれば、その kill は後から効くことがある（#50 は数えない。片づけは §8.7 の 4）。
     - **`respawns`（起動し直しの記録）を読む時:** 承認の数の問い（次の箇条の `How many ...`）が待っている間に、答える**前**に、2つ目の端末で読む（答えると、後片づけがフォルダを消す）。`mcp-repo-relay ps` に、この欄はない。`wc -l <state のフォルダ>/respawns`（`<state のフォルダ>` は、上の `a new hub runs ...` の行のパス。行が出なければ、この run の始めに控えた一時のフォルダの `s/mcp-repo-relay/` の下の、ただ1つのフォルダ。1行が、起動し直し1回の時刻）。ファイルがなければ「なし」と書く。行の数を #51 の材料として控える（「1件増える」とは言い切らない）。#50 の合格の条件には入れない。
     - 追加の段の途中の Ctrl-C（1回目）: いまの段の結果は、取り消しが届いた所で決まる（答えがもう来ていれば `passed` か `failed` のまま、答えの前なら `not-run`。kill の直後なら `--kill-upstream: interrupted after the kill: tools/list was not sent` で `not-run`）。後の段は `--<段>: not run: the run was interrupted` で `not-run` になり、何も kill しない。run は `FAIL: interrupted` で終わる。
     - 3つの段の結果は、記録の `run.txt` に `extra <pause-for-port|wait-idle|kill-upstream> <passed|failed|not-run>` の行で残る（判定は変えない）。#32 の持ち主（`lsof` の COMMAND、PID、USER の種類）は、ユーザーが自分で書く。
   - 終わりに `How many 1Password approval dialogs did you see in this run? Type the number and Enter:` が出たら、先に上の `respawns` を読み、その後に、この run で見たダイアログの数を、見たとおりに打つ（見込みは 2【推測】。回収のために新しい relay を起動したら（`relay A has ended, or gives no answer any more; a new relay is started for the recovery (approve the 1Password prompt if one opens)`。§8.7）、もう1回ありうる）。Ctrl-C の後は、この問いは出ない（数は「分からない」になる）。
   - 結果: ふつうの終わりでは、`verdict: <語> (record: <記録のフォルダ>)`、0 でないときは `FAIL: <語>` の行、`e2e-run: the test binary ended with <n>`。読み方は §8.4。

### 8.4 結果の読み方

**4つを、分けて読む。** (1) 判定（`verdict:` の語。GitHub に対して行ったことの結果）。(2) 終了の条件（`FAIL:` の語と終了コード。判定に、記録、後片づけ、hub の数、中断を足したもの）。(3) 追加の段の結果（`extra` の行。(1) にも (2) にも入らない）。(4) 行ごとの結果（`summary.tsv`。何が起きたかの細部）。

**先に、記録がそろっているかを見る:** その run の `run.txt` の最後の行が `end` で始まるときだけ、記録は終わりまで書けている。`verdict` の行があっても、`end` の行がなければ、終わっていない run として扱う（§8.7 の 3）。

**判定がどうでも、最後に、未解決の作成がないことを見る**（§8.6.2 の 1。`stopped` でも、番号の分からないものが GitHub に残っていることがある）。

判定の語は、当てはまるもののうち、いちばん重いものが1つだけ出る。重い順に: `unrecovered`、`stopped`、`failed`、`permission-403`、`success`（`internal/e2e/verdict.go`）。だから、たとえば `unrecovered` の run にも、`permission-403` や `unexpected` の行がありうる。ほかの結果は `summary.tsv` で見る。

| `verdict:` の語 | 意味（設計メモ §3.8） | 次にすること |
|---|---|---|
| `success` | 1 と 1a が合格し、作ったものの回収が全部確かめられ、表に `unexpected` と `permission-403` がない | 終了コードが 0 なら済み。0 でなければ、下の `FAIL:` の行を見る |
| `permission-403` | 権限の 403 の行がある | §8.5 |
| `failed` | 想定外の失敗（`unexpected`）の行がある。または、ほかは成功のはずの run で、記録の書き込みに失敗した | 権限は変えない。`summary.tsv` の `unexpected` の行（番号、tool、メソッド、HTTP の3桁か `none`）をオーケストレーターに渡す。`unexpected` の行がなければ、下の `record-not-whole` を見る |
| `stopped` | 1 か 1a が通らなかった、形の段（2〜5 の読み）が通らなかった、決着か掃き出しか同一性の確かめで止まった（掃き出しが回収を一度確かめられず、終わりの回収でうまくいった run も）、作成の結果が分からずに止まった、答えのない要求か Ctrl-C で止まった。**番号の分かっているものの回収は済んでいるが、番号の分からない作成が残っていることがある** | §8.6.2 の表で、端末の行から場合を選ぶ（門と形の段なら §8.0 の 1 も。Ctrl-C なら §8.7 も） |
| `unrecovered` | 作ったもの、または掃き出しか決着で引き受けたものに、回収を確かめられなかったものがある | §8.6 の (a) |

- `unfixable-403`（Checks の `get_check_runs` など。足せる権限がない）と `not-run`（行わなかった）は、それだけでは run を失敗にしない。完了には数えない（J12）。`run.txt` の数の `not-run-dependency` は、依存で飛ばした行（理由 `dependency`）だけの数で、ほかの理由（`stopped`、`precondition`、`not-selected`）で行わなかった行は入らない。全部は `summary.tsv` の理由の欄で見る。
- `the record of the run was not written whole: ...` が出たら、記録が欠けている。その記録のフォルダと、出た固定の行を、オーケストレーターに知らせる。
- **終了コード 0** は、次の全部が揃ったときだけ（`internal/e2e/harness/end.go` の `RunExit.Failed`）。欠けたものは、ふつうの終わりでも、途中で抜けた終わり（下の `aborted`）でも、`FAIL: <語>` の行で1つずつ出る。判定が `success` でも、ほかが欠ければ 0 にならない（例: 後片づけの間の Ctrl-C では、`verdict: success` と `FAIL: interrupted` が並びうる）。
- **`verdict:` も `FAIL:` も出ない 0 でない終了がある。** 始める前の失敗（`e2e: ` で始まる固定の文が1つ出て終わる。参照のファイル、image、lock など。GitHub には何もしていない）と、強制終了（2回目の Ctrl-C、kill。§8.7 の 3）。強制終了なら、出た行を控え、記録と §8.6.2 で、残ったものを見る。

| `FAIL:` の語 | 欠けたもの | 次にすること |
|---|---|---|
| `verdict-<語>` | 判定が `success` でない | 上の表 |
| `record-not-whole` | 記録が全部書けなかった | 上の箇条 |
| `cleanup-not-confirmed` | 後片づけを確かめられなかった（一時のフォルダは残る） | §8.7 の 4 |
| `temporary-folder-not-removed` | 後片づけは確かめたが、一時のフォルダを消せなかった（`cleanup: the hub is stopped, but the temporary folders could not be removed: ...`） | 案内の `rm -rf` で消す |
| `hubs-not-one` | 追加の段より前に見た hub が、ちょうど1つでなかった。2つ以上（呼び出しの後の hub が、relay A の後の hub と違う: `the hub after the calls is not the hub of relay A: it started again`）か、読めなかった（`the hub after the calls is not one hub of the key: ...`。数は「分からない」） | 出た行を控えて、オーケストレーターに伝える |
| `interrupted` | Ctrl-C で中断した（後片づけの間の Ctrl-C も。`aborted` のときも付く） | §8.7 |
| `request-without-answer` | 答えのない要求があった（期限の 120 秒を過ぎたものと、その前に答えが失われたもの。追加の段の要求は数えない） | §8.0 の 6。write の案内（`a write got no answer: ...`）が出ていれば §8.6 の (h) |
| `aborted` | relay が起動しなかった（`relay A did not start: ...`、`relay B or C did not start: ...`、承認の待ちの間の1回目の Ctrl-C）か、relay A、B、C が1つの hub を使っていなかった（`the hub after relay A is not one hub of the key: ...`、`relays B and C do not share the hub of relay A: ...`）か、ハーネスが run の終わりの前に抜けた（`the harness leaves before the end of the run: ...`）。この終わり方そのものは、GitHub をもう呼ばずに、未回収の案内と後片づけだけを行う。**ただし、途中で抜けたときは、その前に write を済ませていることがある**（`the run ended before its recovery` が出たら、作ったものが開いたまま残っている）。**このときは `hubs-not-one` と `interrupted` も一緒に出る**（hub の数は「分からない」、終わり方は中断として記録される。`internal/e2e/harness/end.go` の `Abort`。判定も `success` にならないので、`verdict-<語>` も出る） | 3つが一緒に出たら、この行を読む。出た固定の行を見る（§8.0）。§8.6.2 で、未回収と未解決の作成を見る |

### 8.5 権限の 403 のとき（設計メモ §3.8、J7、J12）

1. その run の `summary.tsv` で、結果が `permission-403` の行を全部見て、**行の番号と、目的の欄（`test` か `recovery`）の2つ**で、道を決める（2つ以上に当たれば、上から順に）:

   | 行と目的 | 何が 403 だったか | 権限を直した後の道（下の 3） |
   |---|---|---|
   | 目的が `recovery` の行（どの番号でも。`R`、`0`、`22`、`23` など） | 掃き出しか回収。閉じたものに、ラベルの欠けや pending の review が残っていることがある | (あ) まず `--sweep-only`。未回収がなくなるまで、新しいもの（全体、`issue`、`pr`、`review`）を作らない |
   | 1a（目的 `test`） | 門の試し。**対応する `--only` の組はない** | 権限を変えない。形が違うので §8.0 の 1 としてオーケストレーターに渡す |
   | 2〜5（目的 `test`） | 形の段の読み（`read`、`actions`） | (い) `--shapes-only` をやり直す。合格を見てから、全体の run へ進む（まだなら）。全体の run が済んでいれば、これで足りる |
   | 6〜10（目的 `test`） | `issue` の組 | (う) `--only issue` |
   | 11〜15（目的 `test`） | `pr` の組。11（作成）か 12（ラベル）の失敗では、`review` の組も飛ばされている | (う) 13〜15 だけなら `--only pr`。`review` の行が `not-run` なら `--only review`（`pr` も行う。`--only pr` では `review` はやり直されない） |
   | 16〜21（目的 `test`） | `review` の組 | (う) `--only review` |

2. GitHub の画面で、E2E 用の PAT の権限を足す（fine-grained の token の編集の画面の Repository permissions。足すのは、その 403 に要る権限だけ。たとえば Contents: Read）。Contents: write、Actions: write、Administration、Secrets、Workflows は足さない（README §14.4）。権限を変えても token の値は変わらない見込み【推測】。変わったら、1Password の item を直してから進む。
3. やり直す（どれも別の run。新しい hub と承認。先に門と形の段が走り、通らなければ、その先は走らない）:
   - (あ) **【本物の op】【E2E への write】【本物のコンテナ】【外向きを止めない】** `scripts/manual/e2e/run.sh --op-ref-file <参照のファイル> --sweep-only`。`sweep: recovered <issue か PR と番号>` が、残っていたもの全部に出て、未回収がないことを見る（残れば §8.6 の (a)）。
   - (い) **【本物の op】【本物のコンテナ】【外向きを止めない】** `scripts/manual/e2e/run.sh --op-ref-file <参照のファイル> --shapes-only`（何も書かない）。
   - (う) **【本物の op】【E2E への write】【本物のコンテナ】【外向きを止めない】** `scripts/manual/e2e/run.sh --op-ref-file <参照のファイル> --only <組>`。組の前に掃き出しが走る。組は自分の前提（作成、ラベル、pending の review）を作り直す。
   - 掃き出しは `--only read` と `--only actions` でも走る。読みだけを確かめ直すときは、これらでなく (い) を使う。
4. 前に 403 だった行が、やり直した run で `ok` になり、その run の判定が `success` であることを見る。
5. **終わりに、足した権限を外すか、推奨に入れるかを決める。** 403 だった行を完了に数えてよいのは、J12 の (q1) のとおり、**広げた権限での run が成功し（4）、かつ、その権限を推奨に入れると決めたとき**だけ（入れるのは、P7 で README §14.4 と雛形の注記に）。外すなら、その行は「権限の 403 のまま」と書き、完了に数えない。権限を変えたまま S1 を終えない。
- `unfixable-403` の行は、やり直さない。`unexpected` の行では、権限を変えない（PAT を広げる根拠にならない）。

### 8.6 残ったものを片づける（掃き出しの停止、未回収、未解決の作成、遅れた write）

**この節は、失敗したときの、最後の守り。** ハーネスは、自分が作ったと確かめられないものには触らずに止まる。止まった後に手で行うことも、ハーネスが確かめていることより弱くしない。

どの場合にも掛かる決まり:

- **PR は merge しない。** `main` と `e2e-fixture` を変えない、消さない。issue と PR の題を書き換えない。`e2e` ラベルを外さない。
- **出どころの分からないもの（あいまいなもの、印のないもの、知らない印のもの）は、出どころが分かるまで触らない。** 開いたまま残してよい。
- **手で閉じてよいのは、§8.6.1 の確かめを全部通ったものだけ。** 端末の案内が、もっと短く「手で閉じる」と言っていても（例: `close them by hand on GitHub (label e2e, then close; never merge), or run scripts/manual/e2e/run.sh --op-ref-file <file> --sweep-only`）、この決まりが先。
- **先にハーネス（`--sweep-only` など）、手は最後。** ハーネスは、同じ確かめをしてから直し、結果を記録に書く。
- **記録（`bin/e2e-records/`）は、その場に残す**（動かさない、消さない、書き換えない。§8.1）。掃き出しが何度止まっても同じ。
- 残りが片づくまで、新しいものを作る run（全体、`--only issue`、`--only pr`、`--only review`）を始めない。

進め方: run が終わるのを待つ（強制終了なら、先に §8.7 の 3 と 4）→ §8.6.2 の 1 と 2 で、場合を選ぶ → その場合の手順 → 終わったら、もう一度 §8.6.2 の 1。

#### 8.6.1 手での片づけの手順（必ず通る）

issue か PR を1つ、GitHub の画面で片づける（ラベルを付ける、閉じる、pending の review を消す）前に、**下の確かめ 1〜6 を、1つの番号ごとに、全部通す。** 1つでも通らないか、分からなければ、**触らずに**、「通らなかったとき」へ。

| # | 確かめること | どう確かめるか |
|---|---|---|
| 1 | **元の印**（その番号を作った run の印）が、この checkout の記録にある | §8.6.2 の 1 の出力で、その番号の行を探す: `created <種類> <番号>`（印は、同じ `run.txt` の `marker` の行）、`swept <種類> <番号> <印>`、`settled <種類> <印> <番号>`。**いま終わった run の印を、そのまま使わない**（掃き出した前の run のものなら、元の印は前の run の印）。番号がまだ記録にない（作成の答えがなかった）ときは、`creating <種類>` のある `run.txt` の `marker` の印 |
| 2 | 記録に、食い違いがない | 同じ出力で、その番号に印が1つ、種類が1つ。その印と種類に、番号が1つ。2つ以上あれば (f) |
| 3 | 元の印の run が、終わっているか、動いていない | その `run.txt` の最後の行が `end` で始まる。なければ、(d) の 1 と 2 で、動いていないことを確かめる |
| 4 | リポジトリ、種類、番号、題が合う | `https://github.com/kiyohara/mcp-repo-relay-e2e/` の下の、その番号の画面を開く。種類（issue か PR）が記録と同じ。題の**先頭**が、元の印の**全体**（`[` から `]` まで。大文字と小文字、数字も同じ）で、`]` のすぐ後が空白か、題の終わり。目だけで比べず、画面の検索（Command-F）に、記録から写した印を貼って、題の先頭で当たることを見る。画面から写した題を、端末には貼らない |
| 5 | PR なら、枝とリポジトリが合う | base が `main`、head が `e2e-fixture` で、両方とも `kiyohara/mcp-repo-relay-e2e` のもの（head の前に、ほかの持ち主の名前が付いていれば、fork なので通らない） |
| 6 | GitHub に、食い違う候補がない | (e) の 3 の検索で、同じ印の、同じ種類のものを、開いたものと閉じたものの両方で探す。ほかの番号が1つでもあれば (f)。（同じ印の issue 1つと PR 1つは、食い違いではない。1つの run は、種類ごとに1つずつ作る）。検索が0件でも、4 の画面で見えていれば、索引の遅れなので、通ったとしてよい |

**全部通ったら、3つの条件を1つずつ見て、足りないものだけを、この順で直す。** 閉じているものでも、3つとも見る。

1. **PR なら、pending の review がない**（閉じた PR にも残りうる）。pending の review は、作った人にだけ見える（E2E の PAT は、ユーザー自身のもの）【推測】ので、自分の GitHub の画面で、その PR の会話と Files changed を見る。消すのは、テストのものと確かめたものだけ: 自分で、その PR に手で review を書いた覚えがなく、コメントがないか、コメントの本文が、その PR の元の印で始まる。言い切れなければ、消さずに報告する。
2. **`e2e` ラベルが付いている。** なければ付ける。
3. **閉じている。** 開いていれば閉じる（PR は merge しない）。

その後、画面を開き直して、3つとも満たしたことを見る。番号、種類、run id、直したことを書き留める。**続けて (a) の `--sweep-only` を行う**と、記録で未回収の番号なら、ハーネスが同じ3つを読み直し、記録に `recovered` を書く（形の段が通らない間は、行わなくてよい。書き留めたものをオーケストレーターに渡す）。

**通らなかったとき:** 何も変えない。オーケストレーターに、番号、種類、run id（分かれば）、通らなかった確かめの番号（1〜6）と、見えたこと（「題の先頭が違う」「同じ印の issue が2つ」など。題や本文の中身は写さない）を渡す。

#### 8.6.2 どの場合かを選ぶ

**1. 記録を見る。** 作業する checkout の root で（読むだけ。出るのは、固定の語、番号、印、時刻だけなので、オーケストレーターに渡してよい）:

```sh
grep -n -E '^(marker|creating|created|notcreated|swept|settled|recovered|unrecovered|note|verdict|end)' bin/e2e-records/*/run.txt
```

欄の区切りは tab。フォルダの名前（UTC の時刻）が、run の順。

| 行 | 意味 |
|---|---|
| `marker <印>` | この run の印。`run ` と `]` の間が run id |
| `creating <種類>` | 作成を送る前の予告（種類は `issue` か `pr`） |
| `created <種類> <番号>`、`notcreated <種類>` | この run が作った番号。または、断られて、作られなかった |
| `swept <種類> <番号> <印>` | 掃き出しが、前の run のもの（元の印つき）を引き受けた。この後に書き込みをする |
| `settled <種類> <印> <番号か none>` | 前の run の未解決の作成の決着。**決着を行った run の記録に入る**（元の run の記録ではない） |
| `recovered <種類> <番号>`、`unrecovered <種類> <番号> <語>` | 回収の結果。同じ番号に行が2つ以上あれば、いちばん新しい記録の、最後の行が、いまの状態 |
| `end <normal か interrupted> <時刻>` | 終わりの行。最後の行のときだけ、その run は終わっている |

**未解決の作成**は、`creating <種類>` のうち、対になる行のないもの: 同じファイルの後ろに、同じ種類の `created` も `notcreated` もなく、後の run の記録に、その印と種類の `settled` もない。1つでもあれば、`verdict:` が何でも（`stopped` でも、`verdict` の行がなくても）、GitHub に、番号の分からない issue か PR が残っていることがある → (e)。

**2. 端末の行から、場合を選ぶ。** 表を上から見て、当たったものを、**この順に**行う（2つ以上に当たることがある）。1 で未解決の作成が見つかれば、端末の行がなくても (e) を行う。

| 端末の行（`e2e: ` を省いた形） | 場合 |
|---|---|
| `rows 1 and 1a did not pass: nothing is written`、`the read-only stage did not pass: nothing is written (no settling, no sweep, no group)` | (i) |
| `the settling of the <issue か pr> of run <run id> was refused: <固定の文>` | (e) の 6 |
| `sweep: may not close <issue か pr と番号。番号がなければ -> (<理由の語>); nothing was closed after it`（見つけたものの数だけ出て、`the sweep stopped: look at the items above on GitHub; see the steps of docs/manual-test.md (--sweep-run, --settle, --settle-none)` で終わる） | 下の、理由の語の表 |
| `row 6 (create the issue): the result of the creation is not known: the marker did not find exactly one item`、`rows 11 and 12 (create and label the pull request): ...`（同じ文） | (e) |
| `row 6 (create the issue): the item is not one of this run that the session holds, confirmed in the E2E repository`、`rows 11 and 12 (create and label the pull request): ...`（同じ文） | (g) |
| `sweep: the recovery of <issue か pr と番号> was not confirmed`、`the sweep could not confirm the recovery of an item: the run stops before it creates anything (the recovery goes on)`、`NOT RECOVERED: the recovery of these items was not confirmed:`、`verdict: unrecovered` | (a) |
| `verdict:` の行がない（強制終了）、`the run ended before its recovery` | (d)。`end` の行があれば (a) |
| `a write got no answer: GitHub may still apply it later, after the recovery. Look at these on the GitHub page:`。または、強制終了の後（この行がなくても） | (h)。いちばん後に行う |
| どれもなく、未解決の作成もない | 残りはない |

理由の語（`internal/e2e/sweep.go`）。語が2種類以上出たら、表の上の行の場合を先に行う:

| 理由の語 | 意味 | 場合 |
|---|---|---|
| `records-unreadable`、`marker-reused`、`record-write` | 記録が読めない、2つの run が同じ印、記録に書けない | (j) |
| `number-mismatch`、`marker-mismatch`、`kind-mismatch` | 同じ印と種類に番号が2つ、記録と題の印が違う、同じ番号が issue でも PR でもある | (f) |
| `no-marker` | 題が run の印で始まらない | (b) |
| `unknown-marker` | 印が、この checkout の記録にない | (c) |
| `run-not-ended` | その印の run に、終わりの行がない | (d) |
| `marker-search` | 番号の分からない作成を印で探して、ちょうど1件にならなかった（0件、2件以上、**検索の失敗、読めない答え**のどれか） | (e) |
| `unverified`、`list-unreadable`、`recovery-unverified` | その番号か一覧を、読めなかったか、E2E リポジトリのものと確かめられなかった | (k)。最初の作成の直後の番号なら (g) |
| `gate-closed` | 1 と 1a が通る前の掃き出し（ふつうは出ない） | (i) |

掃き出しは、候補を全部確かめてから書き始めるので、止まったときは、何も書いていない。**例外は `record-write` と `recovery-unverified`:** その前の候補には、もう回収を試みていて、**変わったかもしれない**（閉じたとは限らない）。どうなったかは、`sweep: recovered ...` と `sweep: the recovery of ... was not confirmed` の行、記録の `recovered` と `unrecovered` の行で見る。`run-not-ended`、`unknown-marker`、`marker-search` などでは、`[terminal only, not recorded] title marker:` の次の行に、その印が出る（run id を読む）。

#### 8.6.3 場合ごとの手順

下の `--sweep-only`、`--sweep-run`、`--settle`、`--settle-none` の起動は、どれも **【本物の op】【E2E への write】【本物のコンテナ】【外向きを止めない】**（承認は1回の見込み）。どれも、門と形の段が先に走る。

- **(a) 未回収。** 回収の3つの条件（`e2e` ラベル、閉じている、pending の review なし）の、どれかを確かめられなかったものがある。記録の `unrecovered` の語: `no-label`、`not-closed`、`pending-review`（その条件が満たされないか、読めなかった）、`unverified`（番号を読み直して、E2E のものと確かめられなかった）、`not-attempted`（回収まで進まなかった）。
  **全体の run と `--only` で、前の run のものの回収を掃き出しが確かめられなかったとき**は、run は何も作らずに止まり（`the sweep could not confirm the recovery of an item: ...`）、終わりの回収がもう一度試す。それがうまくいっても（`NOT RECOVERED:` に出ない）、その run は成功にならず（`verdict: stopped`）、追加の段も走らない。そのときは、記録の最後の行が `recovered` であることを見て、未解決の作成もなければ、同じ run を初めからやり直す。
  1. `summary.tsv` に、目的が `recovery` で `permission-403` の行があれば、先に §8.5。
  2. `scripts/manual/e2e/run.sh --op-ref-file <参照のファイル> --sweep-only`。記録に残る番号を読み直して、直す。ふつうは足りないものだけを直すが、ラベルか review の一覧を**読めなかったとき**も、ラベルの付け直しと pending の review の削除を試みる（`internal/e2e/recover.go`）。
  3. `sweep: recovered <issue か pr と番号>` が、残っていた番号の全部に出れば、済み。掃き出しが止まったら、理由の語の表へ。
  4. それでも残る番号は、§8.6.1 を通して、手で片づける。行わないこと: `--sweep-only` を、同じ結果のまま、3回以上くり返す。
  - 渡すもの: 番号、種類、run id、`unrecovered` の語、手で直したこと。
- **(b) 印のないもの**（`e2e` ラベルの開いた issue か PR、または、head が `e2e-fixture` の開いた PR）。**印がないことは、E2E が作っていない証拠にならない**（題は、後から書き換えられうる）。
  1. その番号が、§8.6.2 の 1 の出力（`created`、`swept`、`settled`）にあれば、(f) として扱う。
  2. なければ、画面で、作った人、作った時刻、題を変えた履歴を見て、ユーザーが心当たりをたどる。
  3. 自分が手で作ったものなど、出どころが**はっきり分かった**ものは、その持ち主が、残すか閉じるかを決める。開いている間は、掃き出しは毎回止まり、新しい全体の run には進めない。PR は、`e2e` ラベルを外しても、head が `e2e-fixture` か、題が印の形で始まる限り、また選ばれるので、ラベルを外しても直らない。
  4. 分からなければ、触らない。
  - 渡すもの: 番号、種類、head が `e2e-fixture` か、出どころが分かったか。
- **(c) 知らない印。** この checkout の記録にない印。別の checkout か別の Mac の run かもしれないが、**決めつけない**（この checkout の記録が欠けた場合にも出る）。
  1. 端末の印から run id を読み、ほかに E2E を走らせた checkout や Mac があれば、そこの root で、`grep -l -F '<run id>' bin/e2e-records/*/run.txt` を実行する。
  2. 見つかれば、**その checkout で**、この節の手順を始めから行う（そこの記録で、(d) や (a) を選ぶ）。この checkout からは触らない。
  3. 見つからなければ、触らない。
  - 渡すもの: 番号、種類、run id、記録を探した所の数（パスは書かない）。
- **(d) 終わりの行のない run**（2回目の Ctrl-C、kill、Mac の再起動。または、まだ動いている run）。
  1. この Mac で動いていないことを確かめる: `ps -axo pid,comm | grep -E 'harness\.test$'` が何も出さない（テスト用バイナリは `bin/e2e/harness.test`）。何か出たら、その run が終わるのを待つ。
  2. `ps` で分かるのは、この Mac だけ。別の Mac で E2E を走らせていないことを、自分で確かめる。分からなければ、ここで止まる。
  3. その run に未解決の作成があれば（§8.6.2 の 1）、(e) へ（両方を一度に渡す）。
  4. なければ `scripts/manual/e2e/run.sh --op-ref-file <参照のファイル> --sweep-run <run id>`。終わりの行のない run がほかにもあり、それも動いていないと確かめたなら、`--sweep-run <run id>` を、その数だけ並べる（1つでも抜けると、その run のものが残っていれば、また `run-not-ended` で止まる）。`Run <run id> has no end line. Have you confirmed that it is not running (no terminal runs it)? [y/N]` に、確かめたものだけ `y`。
  5. `--sweep-run` は、**今回の掃き出しに限って**「終わった」とみなすだけで、記録に終わりの行は足さない。だから、この起動で回収が済まなければ、次も同じフラグを付ける（`--sweep-only` だけでは、また止まる）。
  6. 終わったら (h)（強制終了の後は、遅れた write の案内が出ていない）。
  - 渡すもの: run id、出た行、残った番号。
- **(e) 未解決の作成。** 作成を送ったが、答えが読めず、番号が分からない。GitHub には、できているかもしれない。
  1. run id と種類を、`creating` の行と、同じ `run.txt` の `marker` の行から読む。その run に `end` の行がなければ、先に (d) の 1 と 2。
  2. `verdict: stopped` の直後で、まだ掃き出しを行っていなければ、数分おいて、まず `scripts/manual/e2e/run.sh --op-ref-file <参照のファイル> --sweep-only`（終わりの行のない run なら、代わりに `--sweep-run <run id>`）。印でちょうど1件見つかれば、ハーネスが番号を記録して回収し、ここで済む。`marker-search` で止まったら 3 へ。**`marker-search` は「0件だった」という意味ではない**（検索の失敗、読めない答え、1ページで完結しない結果も含む）。
  3. GitHub の画面で、**リポジトリを指定して**、開いたものと閉じたものの両方を探す。`https://github.com/issues` の検索の欄に、issue なら `repo:kiyohara/mcp-repo-relay-e2e is:issue in:title "mcp-repo-relay-e2e run <run id>"`、PR なら `is:issue` を `is:pr` に（`is:open` を付けない。ラベルで絞らない）。検索の索引は遅れうるので、E2E リポジトリの issue の一覧と PR の一覧も、開いたものと閉じたものの両方で、新しい順に、その run の時刻のあたりまで見る。
  4. **件数は、種類ごとに数える**（同じ印の issue 1つと PR 1つは、正しい）。

     | 探している種類の件数 | 行うこと |
     |---|---|
     | ちょうど1件で、§8.6.1 の確かめ 4〜6 を通る | `scripts/manual/e2e/run.sh --op-ref-file <参照のファイル> --settle <run id> <issue か pr> <番号>`。`This settles: the <issue か pr> #<番号> is the one that run <run id> made; ...` の後の `Is that right? [y/N]` に `y` |
     | 0件（検索でも、一覧でも） | すぐに「ない」と決めない。時間をおいて（目安は 30 分以上【推測】）、もう一度 3 を行い、2 の掃き出しも、もう一度試す。**検索が不完全なこと、索引が遅れること、端末の `marker-search` は、「ない」の証拠にならない。** 一覧を新しい順に自分で見て、ないと言い切れるときだけ: `scripts/manual/e2e/run.sh --op-ref-file <参照のファイル> --settle-none <run id> <issue か pr>`。`Have you looked at the E2E repository and confirmed that no <issue か pr> with this marker was made? [y/N]` に `y` |
     | 2件以上、または1件だが §8.6.1 の確かめを通らない | 決着しない。(f) |

     **`--settle-none` は、ユーザーの「ない」を信じて、その作成の自動の検索を終わらせる。** 後から現れても、ハーネスは、もう印で探さない（開いていて、`e2e` ラベルなどの一覧に出たときに限り、掃き出しが見つける）。言い切れなければ、決着せずに報告する。
  5. **終わりの行のない run を決着するときは、`--sweep-run` を一緒に渡す:** `scripts/manual/e2e/run.sh --op-ref-file <参照のファイル> --sweep-run <run id> --settle <run id> <issue か pr> <番号>`（`--settle-none` でも同じ。ほかに、終わりの行がなく、動いていないと確かめた run があれば、その `--sweep-run <run id>` も）。`--settle` だけを渡すと、決着は記録されるが、続く掃き出しが `run-not-ended` で止まる。
  6. **決着は、1回だけ。** `the <issue か pr> of run <run id> is settled; the sweep takes it on` が出たら、決着は済んでいる（この起動の記録に `settled` の行がある）。その後に掃き出しが止まっても、**同じ `--settle` をくり返さない**（もう決着済みなので断られる）。止まった理由を直し、`--sweep-only`（終わりの行のない run なら、代わりに `--sweep-run <run id>`）だけでやり直す。`the settling of the ... was refused: ...` が出たときは、文で分ける:
     - `the creation cannot be settled: no earlier run of the marker has a creation of the kind without its result, or the records name the item with another marker`: まず §8.6.2 の 1 で、その印と種類の `settled` の行を探す。あれば、決着は済んでいるので、上のとおり掃き出しだけをやり直す。なければ、run id と種類の打ち間違いを見る。どちらでもなければ (f)。
     - `the item named does not show the marker of the creation: nothing was settled`: 番号が違うか、読めなかった。3 からやり直す。同じ番号でまた出たら (f)。
     - `the settling could not be written to the record`: (j)。
  7. 未解決の作成が2つ以上あれば、1回の起動で1つずつ決着する（1つ目の起動の掃き出しは、残りの `marker-search` で止まりうる。決着は記録されているので、次の1つへ進む）。
  - 渡すもの: run id、種類、件数、番号、行った決着、出た行。
- **(f) 食い違い**（同じ印と種類に番号が2つ、記録と題の印が違う、など）。**いちばん危ない場面。どれを E2E が作ったかを、画面から推し量らない。印を持つものが2つあっても、どちらも閉じない。**
  1. どの番号にも触らない。記録を動かさない。
  2. 新しい run を始めない（掃き出しも、決着も、くり返さない）。
  3. §8.6.2 の 1 の出力（関わる `marker`、`creating`、`created`、`swept`、`settled`、`recovered`、`unrecovered` の行）と、画面で見えた番号、種類、開いているかを、オーケストレーターに渡す。オーケストレーターが、記録の行と照らして、どれが誤りかを決める。記録を直すことが要れば、誤った記録と、それに依るほかの記録を確かめた後の、別に見直す直しとして行う（この手順の中では行わない）。
- **(g) 作成の直後の、同一性の読みが合わない**（§8.0 の 5）。形の段は、この読みを見ないので、全体の run の最初の作成で、初めて当たりうる。番号は記録にあり、ハーネスは、終わりの回収で、もう一度読んで閉じようとしている。
  1. **まず、終わりの回収の結果を見る。** 記録に `recovered <種類> <番号>` があり、`NOT RECOVERED:` に出ていなければ、片づいている（3 の報告だけを行う）。
  2. `NOT RECOVERED:` に出ていれば（続く行は `the run made an item and could not confirm it by reading it again: it may still be open, and a later --sweep-only may not be able to close it` と `look at each item above on the GitHub page, and close it there if it is open (never merge). It may not have the label e2e`）、数分おいて (a) の 2 を1回行う。読みの失敗が一時のものなら、次の掃き出しで通りうる。`unverified` で止まったら、くり返さず、§8.6.1 を通して手で片づける。元の記録と GitHub の画面を見ても、同一性を確かめられなければ、触らずに残す。
  3. 読みの形の直しが要るかもしれない。`summary.tsv` と、出た固定の行を、オーケストレーターに渡す。全体の run は、直った版が入るまで行わない（手で片づけた後も、掃き出しは、その番号を読み直して `unverified` で止まりうる。記録はそのまま残す）。
- **(h) 答えのなかった write**（§8.0 の 6）と、**強制終了の後の見直し**。GitHub が、回収の後に、遅れて効かせることがある。ハーネスは、後から効いた write を読み直さず、後の掃き出しも、記録で `recovered` の番号は、開いた一覧に出ない限り、飛ばす。だから、手で見る。案内が出た run は成功にならず（`FAIL: request-without-answer`）、記録に `note write-may-apply-late` が残る。
  1. ほかの場合の手順を終え、run の終わりから数分おく。
  2. 見る相手を決める。
     - 案内が出たとき: 端末の行ごとに、下の 3〜5。
     - 強制終了のとき（案内は出ない）: その run の `run.txt` に、`created`、`swept`、`settled` で出る番号の全部と、`creating` の種類の全部。
  3. **番号のある行**（`  <tool と method> on #<番号> of kiyohara/mcp-repo-relay-e2e`）: その番号は、いまの run のものとは限らない（掃き出していた前の run のものでもありうる）。元の印を、記録の `created`、`swept`、`settled` から引き、§8.6.1 を通す。**閉じていて、ラベルが付いていても、3つの条件を1つずつ見る**（遅れた review の作成が、閉じた PR に、pending の review を残すことがある）。
  4. **作成の行**（まだ番号がない）: PR なら `  create_pull_request: look in kiyohara/mcp-repo-relay-e2e for a pull request from e2e-fixture to main, also one without the label e2e, whose title starts with <その run の印>`、issue なら `  issue_write create: look in kiyohara/mcp-repo-relay-e2e for an issue, also one without the label e2e, whose title starts with <その run の印>`。(e) の 3 のとおり探す（ラベルで絞らない）。見つかれば §8.6.1 を通す（run が自分で見つけて、もう回収していることもある）。見つからなければ、時間をおいて、もう一度探す。記録で未解決なら (e)。
  5. **`  merge_pull_request on #<番号> of kiyohara/mcp-repo-relay-e2e`:** これだけは別。門の試し（表の 1a）の、**ないはずの番号**で、E2E が作ったものではない。その番号の画面を開いて、「ない」（404 の画面）ことを見る。あれば、触らない（この案内に出たというだけで、閉じない、ラベルを付けない、merge しない）。
  - 渡すもの: 見た番号、種類、3つの条件のそれぞれ、直したこと。5 の番号があったなら、そのこと。
- **(i) 門か形の段が通らない。** この run は、何も書いていない（決着も掃き出しもしていない）。同じ失敗が続く間は、`--sweep-only` も `--settle` も先へ進めない。
  1. `summary.tsv` の合わなかった行を、オーケストレーターに渡す（§8.0 の 1。403 なら §8.5）。
  2. 前の run が残したもの（記録の、いまの状態が `recovered` でない番号）があり、直った版を待てないときだけ、§8.6.1 を通して、手で片づける。**題が印の形で始まるというだけで、閉じない。**
  3. 直った版が入ったら、`--shapes-only`、続けて `--sweep-only`（手で片づけたものは、読み直して `recovered` と記録される見込み【推測】）。
- **(j) 記録の問題**（`records-unreadable`、`marker-reused`、`record-write`、`the settling could not be written to the record`）。
  1. 記録に触らない（読めない行があっても、直さない）。新しい run を始めない。`record-write` なら、ディスクの空きを `df -h .` で見る。
  2. `record-write` では、その前の候補に、もう回収を試みている（上の「例外」）。端末の `sweep: recovered ...` と `sweep: the recovery of ... was not confirmed` の行を控える。
  - 渡すもの: 出た語、記録のフォルダの名前（時刻）、§8.6.2 の 1 の出力。
- **(k) 読めない、確かめられない**（`unverified`、`list-unreadable`、`recovery-unverified`）。API の失敗、権限の不足、答えの形の違いでも出る。**何度続いても、作成の番号が誤りだという証拠にはならない。**
  1. `summary.tsv` の行 `0` と `R` に `permission-403` があれば §8.5。
  2. なければ、時間をおいて `--sweep-only`（終わりの行のない run があれば、代わりに `--sweep-run <run id>`）を**1回だけ**やり直す。
  3. 同じ語で止まったら、やめる。新しいものを作る run も始めない。その番号が開いていれば、§8.6.1 を通して手で片づけてよい（通らなければ、触らない）。`recovery-unverified` は、その番号を閉じた**後**の読み直しでも出るので、もう閉じていることがある。
  - 渡すもの: 語、番号、`summary.tsv` の行 `0` と `R`（分類と HTTP の欄だけ）、その番号の `created`、`swept`、`settled`、`recovered`、`unrecovered` の行。

### 8.7 異常な終わりで残るもの

1. **1回目の Ctrl-C:** `interrupted: the run stops its calls, recovers what it made and stops the hub (Ctrl-C again ends at once, leaving them)` が出る。ハーネスは、新しい呼び出しを始めず、送った分の答えを待ってから、回収と後片づけへ進む（relay は自分の process group で動くので、Ctrl-C はハーネスにだけ届く）。答えを待つ問い（承認の数など）は、この後は出ない。掃き出しの途中の Ctrl-C は、その掃き出しの残りの close を止めない。期限のない待ち（relay の起動の `initialize` と、`--kill-upstream` の後の `tools/list`。どちらも承認の待ち）で固まったときも、1回目の Ctrl-C で抜ける（例外は、次の「回収のための新しい relay」）。追加の段の途中なら、残りの段は `not-run` になる（§8.3 の 3）。後片づけの間に押しても、後片づけは最後まで進み、run は `FAIL: interrupted` で終わる。
2. **回収のための新しい relay:** 回収の前に、relay A が終わっているか、relay A との接続がもう使えないと、`relay A has ended, or gives no answer any more; a new relay is started for the recovery (approve the 1Password prompt if one opens)` と `the first Ctrl-C does not end this wait. A second one does, and it ends the whole run at once: what the run made stays open` の2行が出て、新しい relay を起動する（要求の期限が切れた、答えの形が悪かった、というだけなら、relay A をそのまま使い、この行は出ないことがある）。ダイアログが出たら承認する（hub がまだ動いていれば、出ない見込み【推測】）。**この待ちには期限がなく、1回目の Ctrl-C では抜けない**（回収は、1回目の Ctrl-C の後も続くため）。2回目の Ctrl-C（1回目をもう押した後なら、次の1回）は、run の全体をすぐに終わらせ、作ったものが開いたまま残る。だから、ダイアログが出ていないか（ほかのウィンドウの後ろも）を先に見て、承認できるなら承認する。どうしても進まないときだけ Ctrl-C で終え、3 のとおり片づける。新しい relay が起動しなければ `the relay for the recovery did not start: ...` が出る。残ったものは §8.6 の (a)。
3. **強制終了**（2回目の Ctrl-C、ハーネスの kill、Mac の再起動）。すぐに終わり、`verdict:` も `FAIL:` も出ず、記録に終わりの行が残らない。issue と PR、hub、コンテナ、一時のフォルダが残りうる（hub とコンテナは、idle で終わるまで動き続けうる。次の run は、残った一時のフォルダを一覧に出すが、古い hub を自分では止めない）。**順:** 4 で、hub、コンテナ、フォルダを片づける → §8.6.2 の 1 と 2 で場合を選ぶ（終わりの行がないので (d)、未解決の作成があれば (e)）→ 最後に (h)（遅れた write の案内が出ていなくても、同じ見直しをする）。
4. **hub、コンテナ、一時のフォルダの片づけ**（強制終了の後と、`cleanup: not confirmed (<語>). Left the temporary folders: <パス>` が出たとき）。端末の案内は、続けて `  stop the hub and its container as README §7 says (left upstreams), then remove them with: rm -rf <パス>` と言うが、**先に下の C1〜C6 を通す。1つでも確かめられなければ、`rm -rf` を行わない**（フォルダの中の `meta.json` と `leftovers` が、残ったコンテナを探す、ただ1つの手がかり）。

   `<語>` は、確かめられなかったもの: `relays-ended`（C2）、`stop-exit-0`、`hub-lock-free`（C3）、`hub-gone`（C4）、`no-container`（C5）。`<program> <最初の引数> did not end within <期限>. It was not stopped: it may still be running, and may still take effect later`（例: `mcp-repo-relay stop did not end within 3m0s. ...`、`docker kill did not end within 1m0s. ...`）が出ていたら、**その stop や kill は、まだ走っていて、後から効くことがある。** 数分おいてから C1 を始め、C6 の後にも、C5 の一覧をもう一度見る。

   作業する checkout の root で、1つずつ:

   ```sh
   setopt INTERACTIVE_COMMENTS
   # C1. どのフォルダかを決め、止める前に、手がかりを控える（まだ何も止めない、消さない）
   T='<その run の始めに控えた temporary folder のパス>'
   ST="$T/t"      # temporary folder for the socket: が出た run では、そのパスに置き換える
   DOCKER='<その run の y の前に docker: の行に出た絶対パス>'
   ls -ld "$T" "$ST"
   ls "$T/s/mcp-repo-relay"
   ```

   - **`T` と `ST` は、その run の始めに控えたパス（§8.3 の 3）で決める。** 控えがなければ、端末をさかのぼって `temporary folder:` の行を探す。次の run が出す一覧は、持ち主、モード、名前の前置きを見ただけで、**どの run のものかを示さない**。どの run のものか決められないフォルダは、消さずに残し、数をオーケストレーターに知らせる。
   - 最後の `ls` に出る名前（1つのはず）が、その run の **key**。何も出なければ、hub は state のフォルダを作る前に終わっている（C2 と C6 へ。`K` は使わない）。2つ以上なら、止めて報告する。

   ```sh
   K='<出た key>'
   grep -E '"(name|kind|hub_pid|started|state|container)"' "$T/s/mcp-repo-relay/$K/meta.json"
   ls "$T/s/mcp-repo-relay/$K"
   ```

   - hub の pid、起動時刻、コンテナの名前（`mcp-repo-relay-github-<8桁の16進>`）を控える。`leftovers` のファイルがあれば、同じ `grep` を `leftovers` にも行い、そのコンテナの名前も控える。`ps`（`mcp-repo-relay ps`）は使わない: きれいに止まった key は出ない。

   ```sh
   # C2. relay が全部終わっている
   pgrep -lf -- "$T/r"
   ```

   - `github --root <T>/r` で終わる行が relay。出なければよい（hub の行が、別に出ることはある）。残っていれば、数十秒おいてもう一度見る。まだ残れば、その行の pid だけに `kill -TERM <pid>`。

   ```sh
   # C3. hub を止める
   TMPDIR="$ST" XDG_STATE_HOME="$T/s" bin/mcp-repo-relay stop github --root "$T/r"; echo "exit=$?"
   ```

   - `stopped: the hub pid <pid> has ended (nobody holds hub.lock)` か `not running: nobody was seen holding hub.lock` で、`exit=0`。**`may be left (from ...)` の行が出ていれば、`exit=0` でも、コンテナが残っていることがある**（C5 で見る）。ほかの行なら、止めて報告する。

   ```sh
   # C4. 控えた hub の pid が、もうない
   ps -p <hub の pid> -o pid=,lstart=,comm=
   ```

   - 何も出なければよい。出たら、開始の時刻を、控えた起動時刻（UTC）と比べる。合えば、まだ動いている（止めて報告する）。明らかに違えば、pid が使い回された別のプロセス（触らない）。

   ```sh
   # C5. コンテナ。ハーネスと同じ docker の実行ファイル、同じ設定（HOME の設定。DOCKER_* なし）で見る
   D5() { env -i HOME="$HOME" PATH="${DOCKER:h}:/usr/bin:/bin:/usr/sbin:/sbin" "$DOCKER" "$@"; }
   D5 context show
   D5 ps -a --no-trunc --filter "label=mcp-repo-relay.key=$K" --format '{{.ID}}  {{.Names}}  {{.Label "mcp-repo-relay.key"}}'; echo "exit=$?"
   ```

   - `exit=0` で何も出なければ、残っていない（C6 へ）。`exit` が 0 でない、または、run の後に Docker の context を変えたなら、確かめられていない。フォルダを残して報告する。
   - 出た行ごとに、**3つとも合うときだけ**消す: ID が 64 桁の16進、名前が C1 で控えた名前と同じ、key が `K` と同じ。同じ名前の行は、ちょうど1つ。`D5 rm -f <その ID の全部>`。その後、もう一度 `D5 ps ...` を打ち、何も出ないことを見る。合わないものは、触らずに報告する。

   ```sh
   # C6. C2〜C5 が全部通ったときだけ、フォルダを消す
   printf '%s\n' "${T:?}" "${ST:?}"
   rm -rf "${T:?}" "${ST:?}"
   ```

   - **通らなかった確かめがあれば、消さない。** 渡すもの: 通らなかった確かめ（C1〜C5 のどれか）、出た固定の行、key（`meta.json` の中身、パス、`hub.log` は渡さない）。
   - 消した後に、E2E リポジトリに残ったものを、§8.6 で片づける（3 の順）。
5. **後片づけは確かめたが、一時のフォルダを消せなかったとき:** `cleanup: the hub is stopped, but the temporary folders could not be removed: <パス> (remove them with: <rm -rf のコマンド>)`。hub とコンテナは、ハーネスが確かめているので、案内の `rm -rf` で消してよい。
6. **前の run の一時のフォルダの一覧:** 次の run は、残っていれば `a temporary folder of an earlier run is still there: <パス> (once its hub and container are stopped, README §7, remove it with: rm -rf <パス>)` を出す（自分の持ち物で、0700 で、名前の前置きが合うフォルダの全部。socket だけの短いフォルダ `/tmp/mrr-e2e-*` も、対になる主のフォルダと別々に出る）。控えたパスと照らして、どの run の、どの対かが分かったものだけを、4 で片づける。
7. **`--keep` を付けた run** は、ふつうに終わっても一時のフォルダを残す（`cleanup: the hub is stopped; the temporary folders are kept: ...`）。中に参照の入った `github.toml` と生の `hub.log` があるので、見終わったら、案内の `rm -rf` で消す。中身を貼らない。

### 8.8 記録と、オーケストレーターに渡してよいもの

- 記録は `bin/e2e-records/<UTC の時刻>/` の `run.txt` と `summary.tsv`（`bin/` は gitignore 済み）。どちらも、ハーネスが許した欄（固定の語、数、時間、番号、run の印、版の文字列）だけでできている（設計メモ §3.10）。**この2つのファイルは、そのままオーケストレーターに渡してよい**（`summary.tsv` の表と、`run.txt` の版、数、合否、時間は、PR やコメントに書いてよい。設計メモ §3.10）。**記録が完結しているのは、`run.txt` の最後の行が `end` のときだけ**（なければ、そのことも書いて渡す。§8.7 の 3）。
- 端末の行から渡すのは、この手順書に書いてある固定の行と語（`verdict:`、`FAIL:`、`sweep: ...`、`cleanup: ...`、`--kill-upstream: ...` など。パスの所は書かない）だけ。
- 渡さないもの: それ以外の端末の出力（relay の stderr、hub の行、答えの文、`[terminal only, not recorded]` のかたまり）、一時のフォルダの中身（参照の入った `github.toml`、生の `hub.log`）、参照のファイル、vault と item の名前、ホームのパス。
- `run.txt` には、ほかに次の行が入る: 追加の段の結果 `extra <pause-for-port|wait-idle|kill-upstream> <passed|failed|not-run>`（頼んだ段ごとに1行。走らなかった段は `not-run`）と、`note <identity-not-checked|paging-not-checked|write-may-apply-late>`（§8.3 の 2、§8.6 の (h)）。#50 と #52 の実測の欄には、この `extra` の行の結果と、端末の固定の行（`answered (<ms> ms)` など）を書く。
- 記録のファイルに入らないもの（端末にだけ出る）: #32 の port の持ち主（`lsof` の COMMAND、PID と、USER の種類 `self`、`root`、`other`。ユーザー名は書かない。ユーザーが §3 の #32 の 4 の行に書く）、`not run: ...` の理由の語、`respawns` の行の数（読んだ時 = 承認の数の問いの間、と一緒に書く。§8.3 の 3）。

## 9. slapex での試し（S3。設計メモ §7.2、J4）

**ユーザーの決定の後に限る。決定の前は行わない**（§7.1 の U8 の (4)。外向きを止めない例外が、いま、この節に及ぶと決まっていないため）。

**誰も実行していない下書き**（§7 の頭と同じ）。【本物の op】【本物のコンテナ】【外向きを止めない】【MCP host】。

- **確かめることは、2つに分かれる。混ぜて書かない:**
  - **(甲) slapex の作業フォルダを root にして起動した relay が、E2E リポジトリを相手に動くこと。** 参照は E2E 用の PAT（§7.1 の U3 と同じ）。host から、E2E リポジトリ（`kiyohara/mcp-repo-relay-e2e`）の PR、issue、CI の **read** ができるかを見る（J4 の F3 と (h2)）。下の 1〜6 は、この形。
  - **(乙) slapex のリポジトリそのものに届くこと。** slapex でふだん使っている PAT が要る。`CLAUDE.md` の「立ち会いの回の例外」は、送る token を E2E 用の PAT だけとしているので、**いまの例外の下では行えない。** (甲) が通っても、(乙) を確かめたことにはならない。
- **【ユーザーが決める】** (い) (甲) を行う。(ろ) (甲) の後に (乙) も行う（先に、`CLAUDE.md` の例外の文を改めることが要る。改めた後の手順は、下の 1〜6 の、参照と、頼む相手のリポジトリだけを替えたもの。結果に、相手の名前を書かない）。(は) 行わない（下の表に「行わなかった」と書く）。
- **slapex のリポジトリに、ファイルを作らない、変えない。** `init` を slapex の中で打たない。`.git/info/exclude` も触らない。定義は、リポジトリの外の、自分だけが読めるフォルダに置き、`--config` で渡す。コミットもしない（slapex へのコミットは、M5 の後。README §13）。slapex に既にある GitHub の server の設定は、そのまま残す。
- **write はしない。** 定義は read だけの形で、prompt の前に、write の tool が出ていないことを確かめる。
- **書かないもの:** slapex の中の名前（組織、リポジトリ、パス、ファイル、server 名）を、この手順書、PR、コメントに書かない。結果は、下の表の、host ごとの「できた / できなかった」と、host の版だけ。

1. **定義を、リポジトリの外に作る:** §6 の「read だけの github の定義（S3）」の 1 と 2（`$P` は `mktemp -d` の自分だけのフォルダ。`doctor ghro` もそこで済ませる）。続けて、同じ端末で、一時の server 名と、slapex の root を決める。`SL=` には、試す worktree の絶対パスを、自分で書く。

   ```sh
   SL=<slapex の worktree の絶対パス>
   N="mrr-trial-$(/usr/bin/openssl rand -hex 4)"
   CF="$P/repo/.config/mcp-repo-relay/ghro.toml"
   git -C "$SL" rev-parse --show-toplevel
   git --no-optional-locks -C "$SL" status --short > "$P/status.before"
   echo "N=$N"
   for f in "$SL/.mcp.json" "$SL/.codex/config.toml" "$SL/.cursor/mcp.json" "$HOME/.codex/config.toml" "$HOME/.cursor/mcp.json" "$HOME/.claude.json"; do if [ -f "$f" ]; then grep -c -F -- "$N" "$f"; fi; done
   both ps
   ```

   `rev-parse` の行が `$SL` と同じでなければ（worktree の root でない）、止める。`grep` の数が全部 `0` で、`both ps` に `SERVER` が `$N` の行がなければ、ぶつかっていない。そうでなければ、`N=` の行からやり直す。
2. **host の設定を、リポジトリの外に用意する。** どの host でも、relay は絶対パス `$B/mcp-repo-relay`、引数は `$N`、`--root`、`$SL`、`--config`、`$CF` の順の5つ。

   ```sh
   printf '{"mcpServers":{"%s":{"type":"stdio","command":"%s","args":["%s","--root","%s","--config","%s"]}}}\n' "$N" "$B/mcp-repo-relay" "$N" "$SL" "$CF" > "$P/host.json"
   cat "$P/host.json"
   ```

   - **Claude Code:** `cd "$SL"` の後に、`claude --strict-mcp-config --mcp-config "$P/host.json"`（ほかの MCP server を読み込まない。host-protocol-probe.md の §1.1）。user の設定にも slapex にも、何も足さない。
   - **Codex:** `cd "$SL"` の後に、次の形で、その起動だけの server を足す【推測。`-c` で新しい server を足せるかは、試していない】。`/mcp` に `$N` が出なければ、その host は「未測定」と書く（slapex の設定には足さない）。

     ```sh
     codex -c "mcp_servers.$N.command=\"$B/mcp-repo-relay\"" -c "mcp_servers.$N.args=[\"$N\",\"--root\",\"$SL\",\"--config\",\"$CF\"]" -c "mcp_servers.$N.startup_timeout_sec=150"
     ```

     150 秒は、relay の待ち（docker で最大 140 秒。設計メモ §7.2）より長くするため。
   - **Cursor（IDE）と cursor-agent:** 起動のときだけ足す手がないので、user の設定 `~/.cursor/mcp.json` に、**`$N` の1項目だけ**を足す。先に、`if [ -e "$HOME/.cursor/mcp.json" ]; then cp -p "$HOME/.cursor/mcp.json" "$P/cursor.before"; else echo "no user file"; fi` で写しを取り、元があったかを控える（写しと元の中身は、画面に出さない。ほかの server の secret が入りうる）。エディタで、`"mcpServers"` の中に、`$P/host.json` の `"$N": {...}` の1項目を足す。ファイルがなかったときは、`cp "$P/host.json" "$HOME/.cursor/mcp.json"`。
3. **【本物の op】【本物のコンテナ】【外向きを止めない】【MCP host】** host を1つずつ、`$SL` で起動する（Cursor（IDE）は、エディタのウィンドウで `$SL` を開く）。`$N` の承認を聞かれたら許可し、1Password のダイアログを承認する。既にある GitHub の server も起動して、別の承認を求めることがある（Claude Code の上の形を除く）。数えるときは、分けて書く。2つ目の host は、動いている hub を使い、承認が出ない見込み【推測】（state home が分かれれば、もう1回）。
4. **write が出ていないことの確かめ**（§6 の「read だけの github の定義（S3）」の 3。server の名前は `$N`）。通らない host には、prompt を送らない。通ったら、次を、1つずつ頼む（モデルを呼ぶ）。**一時の server の名前（`$N` の値）を、毎回名指しする**（既にある GitHub の server が答えて、できたように見えるのを防ぐ）。host の画面で、呼ばれた tool が `$N` のものであることを見る。違えば「できなかった」とし、数えない。
   1. 「server `<N>` の tool `list_pull_requests` で、`kiyohara/mcp-repo-relay-e2e` の PR を一覧してください」
   2. 「server `<N>` の tool `issue_read` で、同じリポジトリの issue を1つ読んでください」（番号は `list_issues` で選ばせてよい）
   3. 「server `<N>` の tool `actions_list` で、同じリポジトリの workflow の run を一覧してください」
   4. tool の待ちを測る（Codex では `tool_timeout_sec`）: 「server `<N>` の tool `get_job_logs` で、上の run の job の log を1つ取ってください」。かかった秒数か、時間切れになったかを書く（`actions_list` では、この待ちは測れない）。
5. **CI の read は、4 の 3 と 4 で見る。** 答えの本文は写さない。
6. **片づけ（失敗したときも、途中でやめたときも、同じ順）:**
   1. hub が動いている間に、`both ps` の、`SERVER` が `$N` の行の KEY を控える（state home が2つなら、2つとも）。`docker ps -a --no-trunc --filter "label=mcp-repo-relay.key=<KEY>" --format '{{.ID}} {{.Names}}'` の ID を控える。
   2. 起動した host を全部閉じる。
   3. `both stop "$N" --root "$SL"`。2つとも `stopped: ...` か `not running: ...` で、`exit=0`。
   4. 1 の `docker ps` をもう一度打ち、何も出ないことを見る（同じ context と `DOCKER_HOST` で）。残っていて、ID が控えと同じときだけ、`docker rm -f <その ID>`。
   5. **3 と 4 が通ってから、** この試しが入れた設定だけを戻す: `~/.cursor/mcp.json` から、エディタで `$N` の1項目だけを消す（元の写しで上書きしない。その間に、ほかの変更が入っているかもしれない）。`cmp "$P/cursor.before" "$HOME/.cursor/mcp.json"` が何も出さなければ、元と同じ。元がなかったときは、`cmp "$P/host.json" "$HOME/.cursor/mcp.json"` が何も出さない（自分が置いたままの）ときだけ、消す。Claude Code と Codex の形は、戻すものがない（host が自分で書く trust の記録は残りうる。host-protocol-probe.md の §7）。
   6. `git --no-optional-locks -C "$SL" status --short > "$P/status.after"` と `cmp "$P/status.before" "$P/status.after"`。何も出なければ、slapex は元のまま。違いが出たら、消さずに、何が変わったかを自分で見る（中身と名前は渡さない）。
   7. 全部通ったら、`cd /` と `rm -rf "${P:?}"`（参照の入った定義も消える）。通らなければ、`$P` を残し、どこで止まったかだけを知らせる。

| host（版） | PR の read | issue の read | CI（Actions）の read | 承認の数、`get_job_logs` の秒数、気づいたこと（slapex の中の名前は書かない） |
|---|---|---|---|---|
| Claude Code | | | | |
| Codex | | | | |
| Cursor（IDE） | | | | |
| cursor-agent | | | | |
