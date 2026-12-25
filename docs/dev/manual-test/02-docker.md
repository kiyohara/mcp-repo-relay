# 2. 偽の `docker` コマンドが想定した挙動を、本物の Docker と照合する

偽の `docker` コマンド（[test-doubles.md](test-doubles.md) の §6）は、設計メモ（[design/m1-hub.md](design/m1-hub.md) の §5.3）とそのレビューで測った Docker の挙動に合わせてあり、測っていない点は推測で作ってある。本物の Docker を hub 経由で動かすのは M4。違っていたら、偽物、テスト、test-doubles.md の §6.5 を直す。

- 使う image は、合意済みのもの（`golang:1.26.11`、github-mcp-server v2.3.0 の digest 指定の image）だけにし、`--pull never` を付ける。
- #17〜#28 で github-mcp-server の image に何かを送るときは、外向きの通信を止め、`github_pat_dummy` で始まるダミーの token だけを送る（test-doubles.md の §2.3、§3）。`-p` が要る形は、同じ CLI の挙動を `golang:1.26.11` で見る形に替え、替えられなければ「未実施」と理由を書く（設計メモ §4.4）。#29〜#31 は、下の「hub から本物の Docker を動かす項目」の箇条のとおり（J1 の決定で、E2E 用の PAT に替えた）。
- **#17〜#28 は、S2 で行う（§7.3）。** 【本物のコンテナ】。実行するのはユーザー（J1 の 1c の (i)、J2）。
- **止める、消す相手は、自分がいま作ったコンテナの、控えた完全な ID だけ。** 名前や、名前の前置きは、持ち主の証拠にならない（同じ名前のコンテナが、前からありうる）。
  - **S2 の `docker run`、`docker stop`、`docker kill`、`docker rm -f` には、どれも、頭に `samed &&` を付ける**（下の道具。S2 の始めに控えた daemon と同じときだけ、作る、止める、消す）。表の行にも当てはまる（#24 は `samed && FOO=x docker run ...`）。`not the docker daemon ...` が出たら、何も作らず、消さずに、止める。
  - `docker run` には、必ず `--name "$S2N-<番号>"` と `--cidfile "$S2/<番号>.cid"` を足す（#22 の、image がない場合を除く）。作れたときに、完全な ID がそのファイルに入る。やり直すときは、番号を `18b` のように変える（試しごとに、新しい名前と、新しい `.cid`）。
  - 表の `docker stop`、`docker kill`、`docker rm -f` の相手は、`<n>` でなく、`ID=$(s2id <番号>)` で控えた `"$ID"`（`s2id` は、始めに作ったフォルダであることを確かめてから読む）。`s2id` が失敗したら、続きを行わない。
  - **`docker run` が失敗して、`.cid` のファイルがないか、中身が ID でないとき:** コンテナが作られなかった証拠にはならない。片づけが未解決。名前で消さずに、フォルダ（`$S2` など）を残し、その番号をオーケストレーターに知らせる。
  - 「いない名前」の項目は、`"$S2N-none"` を使い、先に `samed && docker ps -a --filter "name=$S2N-none" --format '{{.ID}}'; echo "exit=$?"` が、`exit=0` だけを出すことを見る。

  **S2 の道具**（§2、§3 の #32 と #33、#38 で共通）。S2 の最初に、リポジトリのフォルダで、1つ目の塊を1回だけ打つ。最後の行が、4つの値の全部を出さなければ止める（`S2I` は、フォルダの device と inode。`S2D` は daemon の ID）。

  ```sh
  mkdir -p bin && S2=$(mktemp -d "$PWD/bin/m4-s2.XXXXXX") && S2I=$(stat -f '%d:%i' "$S2") && S2N="mrr-s2-$(/usr/bin/openssl rand -hex 6)" && S2D=$(docker info --format '{{.ID}}') && [ -n "$S2D" ] && echo "S2=$S2 S2I=$S2I S2N=$S2N S2D=$S2D"
  ```

  2つ目の塊は、端末ごとに貼る（別の端末では、先に、出た値を `S2=`、`S2I=`、`S2N=`、`S2D=` に入れる）。

  ```sh
  # the complete container id in the file $1; fails when the file cannot be read or holds anything else
  cidof() { local id; id=$(cat "$1") && [[ "$id" =~ '^[0-9a-f]{64}$' ]] || { echo "no complete container id in $1" >&2; return 1; }; print -r -- "$id"; }
  # the docker daemon is the one noted at the start
  samed() { local d; d=$(docker info --format '{{.ID}}') && [ -n "$S2D" ] && [ "$d" = "$S2D" ] || { echo "not the docker daemon of the start, or it cannot be asked" >&2; return 1; }; }
  # the folder $1 is the one that was made here ($2 = the device and inode noted then)
  samef() { [ -n "$2" ] && [ -d "$1" ] && [ ! -L "$1" ] && [ "$(stat -f '%d:%i' "$1")" = "$2" ] || { echo "not the folder made here: $1" >&2; return 1; }; }
  # remove the container whose id is in the file $3.cid of the folder $1 ($2 = the folder's device and inode); the file is
  # read only in the folder made here, and the id is forgotten only after the same daemon says that the container is gone
  cidrm() {
    local id left f="$1/$3.cid"
    samef "$1" "$2" || { echo "NOT REMOVED: the ids in this folder are not used; tell it"; return 1; }
    samed || { echo "NOT REMOVED: $f is kept"; return 1; }
    id=$(cidof "$f") || { echo "UNRESOLVED: remove nothing by name; tell it"; return 1; }
    docker rm -f "$id"
    samed && left=$(docker ps -a --no-trunc --filter "id=$id" --format '{{.ID}}') || { echo "NOT CONFIRMED: the daemon changed, or docker ps failed; $f is kept"; return 1; }
    [ -z "$left" ] || { echo "STILL THERE: $f is kept"; return 1; }
    rm -f "$f" && echo "gone: $f"
  }
  # the complete id of the container of the number $1; read only in the folder made here
  s2id() { samef "$S2" "$S2I" && cidof "$S2/$1.cid"; }
  s2rm() { cidrm "$S2" "$S2I" "$1"; }
  # the folder $1 is the one made here ($2 = its device and inode), it holds no .cid file, and no container has the name part $3
  nothingleft() {
    local n; local -a f
    [ -n "$3" ] && samef "$1" "$2" || { echo "NOT CONFIRMED: the folder or the name"; return 1; }
    f=("$1"/*.cid(N)); [ "${#f}" -eq 0 ] || { echo "NOT CONFIRMED: a .cid file is left"; return 1; }
    samed && n=$(docker ps -a --no-trunc --filter "name=$3" --format '{{.ID}}') || { echo "NOT CONFIRMED: the daemon changed, or docker ps failed"; return 1; }
    [ -z "$n" ] || { echo "LEFT: a container has the name part $3; remove nothing by name; tell it"; return 1; }
    echo "nothing left"
  }
  ```

  項目が終わるたびに `s2rm <番号>` を打ち、`gone: ...` を見る（`--rm` でもう消えていれば、`docker rm -f` が「ない」と言うことがある。`gone:` が出ればよい）。S2 の終わりに、未解決の番号が1つもないときだけ、`nothingleft "$S2" "$S2I" "$S2N" && rm -rf "${S2:?}"`（`nothing left` が出たときだけ、確かめたフォルダが消える）。ほかの行が出たら、フォルダを残して、出た行の頭の語（`UNRESOLVED` など）と番号を知らせる。

| # | 確かめること | 手順 | 想定（偽物の動き） | 実測（版、日付） |
|---|---|---|---|---|
| 17 | `docker rm -f` が、いない名前でも、`docker stop` の直後でも、終了コード 0 で終わる | いない名前に `samed && docker rm -f "$S2N-none"`。別に、動いているコンテナに `samed && docker stop "$ID"` してから `samed && docker rm -f "$ID"` | どちらも 0（レビューでの実測）。daemon に届かないときは 1 | 合格（2026-12-22。結果 §2.1） |
| 18 | attached の `docker run` の CLI を kill すると、コンテナが残る | 下の「#18、#25、#26 の打ち方」。attached の CLI を背景で起動し、`$!` で控えた pid にだけ `kill -KILL` を送り、`docker ps` で見る | コンテナは Up のまま残る（レビューでの実測）。hub は、どの経路でも最後に `docker rm -f` を呼ぶ | 合格（3 秒後も動いている。2026-12-22。結果 §2.1） |
| 19 | SIGKILL された attached の `docker run` の終了コード | `docker stop -t 1` で止まらないコンテナ（SIGTERM を無視するもの）か、`docker rm -f` で、attached の `docker run` を終わらせる | 137 の見込み（偽物はシグナルで終わり、Go の `ExitCode()` は -1） | 合格（どちらでも 137。2026-12-22。結果 §2.1） |
| 20 | ready の前の port の転送が、接続をすぐに閉じるか | コンテナの中でまだ誰も listen していない間に、`docker port` で得た `127.0.0.1:<p>` に接続する（`curl` など） | EOF や reset ですぐ失敗する見込み（偽物は、接続は成立するが応答しない）。hub は、どちらも「待って繰り返す」として扱う | 合格（EOF ですぐ。2026-12-22。結果 §2.1） |
| 21 | コンテナの中で `--listen-host 127.0.0.1`（loopback）に bind した upstream に、port の公開ごしに届かない | `docker run -p 127.0.0.1::<port> ... --listen-host 127.0.0.1 --port <port>` で起動して、ホストから接続する | 届かない見込み（偽物は逆で、loopback を通し、`0.0.0.0` を断る）。docker の upstream の `args` には `--listen-host` を付けない | 合格（loopback は届かない。`0.0.0.0` は届く。2026-12-22。結果 §2.1） |
| 22 | image がないときの `docker run --pull=never` と `docker image inspect` の終了コード | 手元にない image の名前で、`docker run --rm --pull=never <image>` と `docker image inspect <image>` | `run` は 125、`image inspect` は 1（設計メモの実測）。digest 指定でも同じ。daemon に届かないときは、`image inspect` も 1 | 合格（名前も digest も、125 と 1。2026-12-22。結果 §2.1） |
| 23 | `docker port` の出力の形 | 動いているコンテナに `docker port <n> <port>/tcp`。コンテナができる前にも実行する | `127.0.0.1:<p>` の1行。コンテナができる前は終了コード 1（設計メモの実測）。Docker Desktop 以外（colima、podman など）で複数行や `0.0.0.0` が出たら、hub は失敗にする | 合格（Docker Desktop。2026-12-22。結果 §2.1） |
| 24 | `-e NAME`（名前だけ）で値がコンテナに渡る | `FOO=x docker run --rm -e FOO <image> sh -c 'echo $FOO'`。環境にない名前を `-e` で渡した場合も見る | 値が渡る。環境にない名前は渡らない（設計メモの実測） | 合格（2026-12-22。結果 §2.1） |
| 25 | `docker stop -t <秒>` で、attached の `docker run` がコンテナの終了コードで終わり、`--rm` でコンテナが消える | 下の「#18、#25、#26 の打ち方」。attached の `docker run --rm` を、控えた ID への `docker stop -t 1` で止め、CLI の終了コードと `docker ps -a` を見る | コンテナの終了コードで終わり、コンテナは消える（設計メモの実測） | 合格（SIGTERM を無視する形は 137、処理する形は、その終了コード。2026-12-22。結果 §2.1） |
| 26 | `--rm` で消えかけているコンテナへの `docker stop` と `docker rm -f` の終了コード | 下の「#18、#25、#26 の打ち方」。寿命の短いコンテナ（`sleep 3`）を起動し、終わる瞬間に重ねて、控えた ID に `docker stop -t 1` と `docker rm -f` を行う。何回か行い、終了コードと stderr を記録する。手順はまだ実行していない下書き | hub は、`rm -f` が 0 なら「いない」とみなし、0 以外なら短く待ってやり直す。やり直しても 0 にならなければ、後始末の失敗（終了コード 4）になる。自動の削除と重なって 0 以外が続くなら、片づいているのに 4 になりうる（設計メモ §11.2）。偽物は、なければ 0 | 合格（12 場面の全部で、`rm -f` は 1 回目で 0。`docker stop` は 1 回だけ 1。2026-12-22。結果 §2.1） |
| 27 | `docker port` が、一時的に終了コード 0 で、`127.0.0.1:<p>` の1行でない出力（空、別の形）を返すことがあるか | `docker run --rm --name <n> -p 127.0.0.1::<port> ...` の直後から、`docker port <n> <port>/tcp` を短い間隔で繰り返し、終了コードと出力を記録する（コンテナができる前、できた直後、動いている間）。手順はまだ実行していない下書き | コンテナができる前は終了コード 1、できた後は `127.0.0.1:<p>` の1行（設計メモの実測）。hub は、終了コード 1 なら繰り返すが、終了コード 0 で形が違えば、繰り返さずに起動に失敗する（`StagePort`）。一時的に 0 で別の形が返るなら、繰り返し方を見直す（PR #18 の本文の「本物の Docker でしか分からないこと」） | 合格（5 回とも、別の形は出なかった。2026-12-22。結果 §2.1） |
| 28 | Docker Desktop の `docker port` に、IPv6 の binding が足されないか | hub が使う形（`-p 127.0.0.1::<port>`）でコンテナを起動し、`docker port <n> <port>/tcp` の出力を記録する（#23 を Docker Desktop で行うときに一緒に見る） | `127.0.0.1:<p>` の1行。2行目（`[::1]:<p>` など）が出ると、hub は port を得られずに起動に失敗する（README §12 の M1） | 合格（1行だけ。2026-12-22。結果 §2.1） |

**#18、#25、#26 の打ち方**（S2 の道具を貼った端末で。どれも `golang:1.26.11` の `sleep` だけ）:

```sh
# 18: the attached CLI runs in the background; its pid is noted here, and only that pid gets the signal
samed && { docker run --rm --pull never --name "$S2N-18" --cidfile "$S2/18.cid" golang:1.26.11 sleep 300 >/dev/null 2>&1 & P18=$!; echo "P18=$P18"; }
```

数秒おいて `ID=$(s2id 18) && ps -p "$P18" -o ppid=,comm=; echo "shell=$$"`。`comm` が `docker` で終わり、`ppid` が `shell=` の値と同じときだけ、`kill -KILL "$P18"`。続けて `samed && docker ps --no-trunc --filter "id=${ID:?}" --format '{{.Status}}'; echo "exit=$?"`（`Up ...` の1行と `exit=0` なら、残っている）。`s2rm 18`。

```sh
# 25, terminal A: attached; prints the exit status of the CLI
samed && docker run --rm --pull never --name "$S2N-25" --cidfile "$S2/25.cid" golang:1.26.11 sleep 300; echo "exit=$?"
```

```sh
# 25, terminal B: stop it by its id, and look whether it is gone
samed && ID=$(s2id 25) && docker stop -t 1 "$ID" && samed && docker ps -a --no-trunc --filter "id=$ID" --format '{{.Status}}'; echo "exit=$?"
```

その後 `s2rm 25`。

```sh
# 26: one try; use a new number for each try (26a, 26b, ...) and change the length of the sleep a little
N=26a
samed && docker run -d --rm --pull never --name "$S2N-$N" --cidfile "$S2/$N.cid" golang:1.26.11 sleep 3 && ID=$(s2id "$N") && sleep 2.5 && samed && { docker stop -t 1 "$ID"; echo "stop exit=$?"; } && samed && { docker rm -f "$ID"; echo "rm exit=$?"; }
```

1回ごとに `s2rm "$N"`。`stop` と `rm` の間に `samed`（`docker info`）が入るので、`rm -f` が自動の削除と重なりにくいかもしれない（測っていない）。重ならなければ、`sleep` の長さを変えて試す。

**hub から本物の Docker を動かす項目（M4）。** ここからは、`mcp-repo-relay hub` で本物の Docker を動かす項目（設計メモ §7 の H、README §12 の M1）。手順は、まだ実行していない下書き。M4 で実行する人が、確かめながら直す。

- hub は `scripts/build-darwin.sh` で作った `bin/mcp-repo-relay` を使う。`--socket` は、`$TMPDIR` の下に `mktemp -d` で作った 0700 のフォルダの中に置く（README §6.1、D33）。終わったら消す。
- **J1 の決定（2026-12-10。1b は (R)）: #29〜#31 は、S1 で、E2E 用の PAT の参照（本物の `op`）で行い、外向きの通信を止めない。** 【本物の op】【本物のコンテナ】【外向きを止めない】。実行するのはユーザーだけ。ダミーの token は使わない。手順は、下の表の後の「#29〜#31 の手順（S1）」。
  - #31 は、S1 の E2E（§8）が一部を兼ねる（ready、`tools/list` の 16 tool、止めた後にコンテナが残らない）。SIGINT と終了コード 0 は、端末の前景の hub で行ったときだけ見られる。E2E の `stop` だけで済ませた場合は、部分の確かめとして書き、完了には数えない（J12）。
  - #29 は、github-mcp-server の image でなく、別の image で行ってもよい（表の行のとおり）。#29 と #30 は任意で、行わなければ、実測の欄に「行わなかった」と書く（設計メモ §11）。
  - 元の文（決まる前のもの。経緯として残す）: secret は `env:` の参照にし、値は `github_pat_dummy` で始めるダミーにする。github-mcp-server の image を起動する項目では外向きの通信を止める必要があり、hub は `--network` を足す口を持たない（README §10 の D24）ので、止め方を M4 でユーザーが決める（`--network none` では `-p` が効かない見込み、`docker` の wrapper も同じ、`HTTPS_PROXY` は確実に止める手段ではない）。
- 前景の hub には、起動ごとに新しい `--key` を渡し、終わったら、**その key のコンテナ**がないことを確かめる（下の「#29〜#31 の手順（S1）」の `fgps`）。`label=mcp-repo-relay.server` だけの一覧には、ほかの session の hub のコンテナも出るので、消す相手を選ぶのに使わない。

| # | 確かめること | 手順 | 想定（偽物の動き） | 実測（版、日付） |
|---|---|---|---|---|
| 29 | Docker の daemon が固まったときの、hub の後始末の時間 | hub を #31 の image（または、`args` に `sh -c` で HTTP を返すものを書ける image）の docker の upstream で起動し、ready の後に daemon を止める（Docker Desktop を一時停止する、など）。hub に SIGINT を送り、終わるまでの時間と終了コード、ログの `upstream cleanup failed` の行（コンテナ名）を記録する。daemon を戻してから、残ったコンテナを、控えた ID で消す（下の手順の 6）。`golang:1.26.11` には `--port` を受けて HTTP を返す server がなく、hub は `-v` を足せないので、自分で書いたソースも渡せない | upstream の後始末は `StopGrace` + 30 秒（既定で 35 秒）で打ち切り、hub は約 48 秒以内に終了コード 4 で終わる（README §8、D37）。偽物では、daemon が固まる場面を作れない | 行わない（2026-12-22） |
| 30 | `upstream.port` と、upstream が実際に listen する port が食い違ったとき | #31 の image で、`port = 9000`、`args = ["http"]`（upstream は既定の 8082 で listen する）にして hub を起動する。S1 で、E2E 用の PAT の参照で行う（上の箇条。下の「#29〜#31 の手順（S1）」） | ready にならず、`ready_timeout` の後に終了コード 2。エラーの先頭に、`upstream.port` と `ready_timeout` を確かめる案内が付く（README §10 の D49）。偽物は、起動の時点で終了コード 2 で断り（`StageExited`）、案内は付かない | 行わない（2026-12-22） |
| 31 | 本物の github-mcp-server の image を、hub から起動して使う | config は README §5.2 の例（`args = ["http"]`、`port = 8082`、`--listen-host` なし、`ready_path = "/.well-known/oauth-protected-resource"`）。S1 で、E2E 用の PAT の参照で（外向きは止めない。上の箇条）起動し、socket ごしに `initialize` と `tools/list` を送る。`X-MCP-Tools` で絞った tool だけが返ることと、hub を SIGINT で止めた後にコンテナが残らないことを見る | ready になり、`tools/list` は `X-MCP-Tools` の tool だけを返す。SIGINT で終了コード 0、コンテナは残らない | この手順（前景の hub と SIGINT）は行わない（2026-12-22）。一部は S1 の E2E で見えている: ready になり、`tools/list` は 16 個ちょうどで、`stop` の後にコンテナは残らない（2026-12-23。結果 §6。部分の確かめなので、完了に数えない。設計メモの J12） |

## #29〜#31 の手順（S1。2026-12-16 に足した）

**誰も実行していない下書き。** 行う人（ユーザー）が、確かめながら直す。どの手順も【本物の op】【本物のコンテナ】【外向きを止めない】。送る token は E2E 用の PAT だけ（定義の `[secrets]` は、E2E 用の PAT の参照）。

- **前提:** S1 の #57、#58（§6 の「#57、#58 の準備（S1）」）が済み、その作業用のフォルダ（`B`、`D`、`DI` の値）と、docker の定義 `$D/repo/.config/mcp-repo-relay/srv.toml`（E2E 用の PAT の参照を入れたもの）が残っている。その key の hub は `"$B/mcp-repo-relay" stop` で止めてある（前景の hub と同じ image のコンテナを、同時に動かさないため）。
- **#31 の前景の形は任意。** S1 の E2E が #31 の一部を兼ねる（上の箇条）。SIGINT と終了コード 0 まで見て、#31 を完了に数えたいときだけ行う（J12）。
- 前景の hub は、端末 A で動かす（stderr に hub の行が出る。生の行は、自分の画面で見るだけにし、PR やコメントに貼らない。`op` の失敗の行に参照が出うる）。端末 B で、要求を送り、コンテナを見る。
- **合格の条件（#31）:** 前景の形だけで、handshake（`initialize`）の成功、許可の一覧（`X-MCP-Tools`）と完全に同じ16の名前、SIGINT で終了コード 0、コンテナが残らないこと、の4つを見る。

1. 端末 A と B のどちらも、§6 の「準備」のとおり `B`、`D`、`DI` を入れ、§6 の「#57、#58 の準備（S1）」の 2 の関数の塊（`dsame`、`noteid` など）と、次を貼る（`mkdir` の行は、端末 B で1回だけ）。

   ```sh
   setopt INTERACTIVE_COMMENTS
   ```

   ```sh
   mkdir -m 700 "$D/s"
   ```

   ```sh
   fgkey() { local k; k=$(cat "$D/s/$1.key") && [[ "$k" =~ '^[0-9a-f]{32}$' ]] && grep -qxF "front $k" "$D/keys" || { echo "no key for $1: run fgnew $1 first" >&2; return 1; }; print -r -- "$k"; }
   fgnew() {
     local k
     [ ! -e "$D/s/$1.key" ] || { echo "$1 is used already: take another name"; return 1; }
     k=$(/usr/bin/openssl rand -hex 16) && [[ "$k" =~ '^[0-9a-f]{32}$' ]] && echo "front $k" >> "$D/keys" && echo "$k" > "$D/s/$1.key" || { echo "no key was made: do not run fghub $1"; return 1; }
     echo "key of $1: $k"
   }
   fghub() {
     local k
     k=$(fgkey "$1") && dsame || { echo "not started"; return 1; }
     ( set -C; : > "$D/s/$1.started" ) || { echo "not started: one start for one name; take another name with fgnew"; return 1; }
     "$B/mcp-repo-relay" hub --config "$D/repo/.config/mcp-repo-relay/$2.toml" --key "$k" --socket "$D/s/$1.sock"; echo "exit=$?"; date
   }
   fgps() { local k; k=$(fgkey "$1") && dsame || return 1; docker ps -a --no-trunc --filter "label=mcp-repo-relay.key=$k" --format '{{.ID}} {{.Names}}'; echo "docker ps exit=$?"; }
   fgid() { local k; k=$(fgkey "$1") && noteid "$k"; }
   fgask() { curl -s --max-time 60 --unix-socket "$D/s/$1.sock" -X POST -H 'Content-Type: application/json' -H 'Accept: application/json, text/event-stream' -d "$2" http://hub/mcp; }
   ```

   `<起動の名前>`（`h31` など）ごとに、`fgnew` が新しい key（16進32桁）を作り、片づけの照らしのために `$D/keys` に控える。**`key of ...` の行が出たときだけ、`fghub` へ進む。** `fghub <起動の名前> <定義の名前>` がその key で hub を動かし（key がないか、Docker の daemon が控えと違えば、何も起動しない。1つの名前で起動できるのは1回だけ）、`fgps <起動の名前>` が、その key のコンテナだけを出す。`fgid <起動の名前>` は、その key のコンテナがちょうど1つのときに、完全な ID を、daemon と key と一緒に `$D/ids` に控える。**`id noted: ...` が出ないままその hub が終わったら、その起動は未解決**（`dcleanup` は `$D` を残す。オーケストレーターに知らせる）。
2. **【本物の op】【本物のコンテナ】【外向きを止めない】#31。** 端末 B で `fgnew h31`。端末 A で `fghub h31 srv` を実行し、1Password のダイアログを承認する。`hub is ready` の行を待つ。
3. 端末 B で、コンテナの完全な ID を控え、handshake と、tool の名前を見る。

   ```sh
   fgps h31
   fgid h31
   ```

   ちょうど1行（64 桁の ID と `mcp-repo-relay-srv-<8桁の16進>`）と `docker ps exit=0`、続けて `id noted: ...`（同じ ID）。出なければ、4 の Ctrl-C で止めて、結果を書き留める。

   ```sh
   fgask h31 '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"manual","version":"0"}}}' | /usr/bin/perl -MJSON::PP -ne 's/^data: //; next unless /^\{/; my $j = decode_json($_); print((ref($j->{result}) eq "HASH" && $j->{result}{protocolVersion}) ? "initialize: ok\n" : "initialize: no result\n")'
   fgask h31 '{"jsonrpc":"2.0","method":"notifications/initialized"}'
   /usr/bin/perl -ne 'print map { "$_\n" } sort split /,/, $1 if /^"X-MCP-Tools"\s*=\s*"([^"]*)"/' "$D/repo/.config/mcp-repo-relay/srv.toml" > "$D/s/want"
   fgask h31 '{"jsonrpc":"2.0","id":2,"method":"tools/list"}' | /usr/bin/perl -MJSON::PP -ne 's/^data: //; next unless /^\{/; my $j = decode_json($_); print map { "$_\n" } sort map { $_->{name} } @{$j->{result}{tools} || []}' > "$D/s/got"
   wc -l < "$D/s/got"
   diff "$D/s/want" "$D/s/got" && echo "tools: the same names as X-MCP-Tools"
   ```

   合格: `initialize: ok`、`16`、`tools: the same names as X-MCP-Tools`。
4. 端末 A で Ctrl-C を押す。合格: `exit=0`。端末 B で `fgps h31` をもう一度実行し、コンテナの行がなく、`docker ps exit=0`。合格しなかったときは、通らなかった所、終了コード、残ったコンテナの数を書き留める。**残ったコンテナを消してよいのは、`fgps h31` に出た ID が、3 で控えた ID と同じときだけ**（`dsame && docker rm -f <その ID>`。名前で消さない）。
5. **【本物の op】【本物のコンテナ】【外向きを止めない】#30（任意）。** port だけを変えた定義 `$D/repo/.config/mcp-repo-relay/p30.toml` を使う（§6 の「#57、#58 の準備（S1）」の 6 で作っていなければ、その 6 の `sed`、`chmod`、`grep` の3つを打って作る。参照はコマンドラインに出ない）。端末 B で `fgnew h30`、端末 A で `fghub h30 p30` を実行し、承認する。待っている間に `fgid h30` で ID を控える（`id noted: ...` が出るまで、打ち直す）。合格: 30 秒（`ready_timeout`）ほどの後に hub が終わり、`exit=2`。エラーの先頭に、`upstream.port` と `ready_timeout` を確かめる案内がある（README §10 の D49）。`fgps h30` にコンテナの行がない（残れば、4 と同じ決まりで消す）。
6. **【本物の op】【本物のコンテナ】【外向きを止めない】#29（任意。ユーザーがその場で決める）。** Docker Desktop の一時停止は、ほかのコンテナ（`dev` を含む）にも効く。行うなら、`fgnew h29` と `fghub h29 srv` で hub を起動し、`hub is ready` の後に、**`fgid h29` で ID を控えてから**（`id noted: ...` が出なければ、一時停止しない）、Docker Desktop を一時停止（Pause）する。端末 B で `date` を打ってから、端末 A で Ctrl-C を押す。端末 A の `exit=` と `date` の時刻、`upstream cleanup failed` の行が出たかを書き留める（期待は、表の #29 の行）。Docker Desktop を戻し（Resume）、`fgps h29` に出た ID が、控えた ID と同じときだけ、`dsame && docker rm -f <その ID>` で消す。
7. 終わったら、`$D/s` はそのまま残す（§6 の「docker の upstream を使った後の、片づけの前提」の `dcleanup` が、ここの key と、控えた ID を照らしてから、`$D` ごと消す）。
