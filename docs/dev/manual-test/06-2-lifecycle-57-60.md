# 6. M3 の idle、残りの知らせ、運用コマンド（`ps`、`doctor`、`stop`、`logs`）（続き: #57〜#60）

## 57〜60. 本物の Docker と host（M4）

**J1 の決定（2026-12-10。1b は (R)）: #57、#58 は、S1 で、E2E の後に、E2E 用の PAT の参照（本物の `op`）で行い、外向きの通信を止めない。** 【本物の op】【本物のコンテナ】【外向きを止めない】。実行するのはユーザーだけ。ダミーの token は使わない。行う場所は、この節の「準備」で作る作業用のフォルダの `$D/repo`（リポジトリの外の、`git init` した使い捨ての git の repo。E2E の一時の root は git の repo でなく、いまの `doctor` が動かないため。設計メモ §3.7）。手順は、下の「#57、#58 の準備（S1）」の後、表の行のとおり（ふつうの `doctor` の「記録のコンテナ」の行と、控えた ID を照らしてから消す）。#59 は S3（表の行の「M4 の手順」）。#60 は S3 の終わりの数日。

元の文（決める前のもの。経緯として残す）: 本物の Docker の項目（#57、#58）は、外向きの通信の止め方が M4 で決まるまで行わない。token は `github_pat_dummy` で始まるダミーの値だけを送り、本物の `op` は使わない（`env:` の参照。#59 も `op://` のない定義）。

state home は、#53〜#56 と同じく作業用のフォルダの下に置き、hub への kill -9 は #54 の `notehub` と `killhub` の照らしを通ったときだけ送る。#57、#58 の後始末は、`cleanup` を直接打たず、下の「docker の upstream を使った後の、片づけの前提」の `dcleanup` で行う。

### #57、#58 の準備（S1。2026-12-16 に足した）

**誰も実行していない下書き。** 行う人（ユーザー）が、確かめながら直す。

1. この節の「準備」を行い、**新しい `$D` を作る**（#53〜#56 のフォルダは使い回さない。片づけの、key の照らしが合わなくなる）。どの端末でも、「準備」のとおり `XDG_STATE_HOME` と `cd "$D/repo"` を済ませる。**`mkconf` は打たない**（定義 `srv.toml` を exec の形で上書きする）。
2. docker の定義を、GitHub のプリセットから `srv` の名前で置く（`send` などの関数が `srv` を使うため）。

   ```sh
   "$B/mcp-repo-relay" init github
   cp "$D/repo/.config/mcp-repo-relay/github.toml.example" "$D/repo/.config/mcp-repo-relay/srv.toml"
   chmod 600 "$D/repo/.config/mcp-repo-relay/srv.toml"
   docker info --format '{{.ID}}' > "$D/daemon" && [ -s "$D/daemon" ] && echo "daemon: noted"
   ```

   `daemon: noted` が出なければ止める（残ったコンテナを見るときに、同じ Docker を見ていることを、この控えで確かめる）。続けて、次の関数を貼る（端末ごとに）。

   ```sh
   # the docker daemon is the one noted in $D/daemon
   dsame() { local n d; n=$(cat "$D/daemon") && [ -n "$n" ] && d=$(docker info --format '{{.ID}}') && [ "$d" = "$n" ] || { echo "not the docker daemon noted, or it cannot be asked" >&2; return 1; }; }
   # print the file $1; fails when it cannot be read whole, is empty, or does not end with a newline
   whole() { local x; x=$(cat "$1" && print -n .) && [[ "$x" == *$'\n.' ]] || { echo "$1 cannot be read whole" >&2; return 1; }; print -rn -- "${x%.}"; }
   # note the one key of server $1, before every start (a start that fails counts too)
   exkey() {
     local out; local -a ks
     dsame || { echo "do not start $1"; return 1; }
     out=$("$B/mcp-repo-relay" doctor "$1") || { echo "doctor did not end with 0: do not start $1"; return 1; }
     ks=(${(f)"$(print -r -- "$out" | /usr/bin/perl -ne 'print m{^ok\s+state directory \S+: ".*/mcp-repo-relay/([0-9a-f]{16})"} ? "$1\n" : "unreadable\n" if /^\S+\s+state directory /')"})
     [ "${#ks}" -eq 1 ] && [[ "${ks[1]}" =~ '^[0-9a-f]{16}$' ]] || { echo "not exactly one key for $1: do not start it"; return 1; }
     echo "relay ${ks[1]}" >> "$D/keys" || { echo "the key could not be noted: do not start $1"; return 1; }
     LK=${ks[1]}; echo "noted for $1: $LK"
   }
   # after a start: note the complete id of the one container of the key $1 (default: the key of the last start in this terminal), with the daemon, the key and the number of the start
   noteid() {
     local k=${1:-$LK} out n id
     [ -n "$k" ] && out=$(whole "$D/keys") && n=$(print -r -- "$out" | grep -cxE "(relay|front) $k") || { echo "no start is noted for this key: id not noted"; return 1; }
     dsame && id=$(docker ps -a --no-trunc --filter "label=mcp-repo-relay.key=$k" --format '{{.ID}}') || { echo "docker cannot be asked: id not noted"; return 1; }
     [[ "$id" =~ '^[0-9a-f]{64}$' ]] || { echo "not exactly one container of the key $k: id not noted"; return 1; }
     echo "$(cat "$D/daemon") $k $n $id" >> "$D/ids" || { echo "the file could not be written: id not noted"; return 1; }
     echo "id noted: $id (key $k, start $n)"
   }
   # send, with the key noted first
   dsend() { exkey srv && send; }
   # the relay of p30 in the background, with its key noted; "starting" stays without a pid when the pid could not be noted
   bgp30() {
     exkey p30 && echo starting >> "$D/bg" || { echo "not started"; return 1; }
     sleep 200 | "$B/mcp-repo-relay" p30 > /dev/null &
     RP=$!
     echo "pid $RP" >> "$D/bg" || { echo "UNRESOLVED: the pid $RP could not be noted; keep $D and tell it"; return 1; }
     echo "RP=$RP"
   }
   ```

   **この節（#57、#58）で relay を起動するのは、`dsend` と `bgp30` だけ**（`send` を直接打たない。起動を試すたびに、片づけで照らす key を `$D/keys` に控えるため）。`exkey` は、`doctor` が 0 で終わり、いまの key がちょうど1つのときだけ通る（通らなければ、起動しない）。
   **起動のたびに、`noteid` を打ち、`id noted: ...` を見る**（コンテナの完全な ID を、daemon、key と一緒に `$D/ids` に控える。`bgp30` の後は、コンテナができるまで打ち直す。別の端末では、`noteid <key>`）。`id noted: ...` が出ないまま hub が終わった起動は、コンテナができたかが分からないので、**未解決**: 片づけの確かめは通らず、`$D` が残る。オーケストレーターに知らせる。
3. `srv.toml` を、端末のエディタ（`vi` など。TextEdit は引用符を書き換えうるので使わない）で開き、`op://<VAULT>/<ITEM>/<FIELD>` を、参照のファイル（§7.1）の1行（E2E 用の PAT の参照）に置き換える。参照はコピーと貼り付けで入れ、コマンドラインに打たない（`sed` の引数にも入れない）。**置き換えるのは、二重引用符の中だけ**（前後の `"` は残す）。参照が `"` か `\` を含むと、TOML の文字列が壊れるか、別の参照になる。そのときは、その部分（vault、item、field）を 1Password の ID（英数字だけ）に替えた参照を使う。空白と日本語は、そのままでよい。保存の後、`grep -c 'op://<VAULT>' "$D/repo/.config/mcp-repo-relay/srv.toml"` が `0` を出すことと、`"$B/mcp-repo-relay" doctor` の `config srv` の行が `ok` であることを見る（`doctor` は `op` を呼ばない）。`srv.toml` は `dcleanup` が `$D` ごと消す。
4. 関数の、exec を前提にした所（K10 の材料。直していない）: `send` の stderr の起動の行は、docker では `waiting up to 140s` になる見込み（exec の 131s ではない）。`send` は 140 秒（0.1 秒 × 1,400 回）で stdin を閉じるので、承認が遅れると答えが来ずに終わりうる（そのときは、先に `noteid`。`id noted: ...` が出てから、もう一度 `dsend` と `noteid`。hub が同じなら、同じ ID が出る）。`upstate` と `$D/obs` は使わない（docker の upstream は lock を持たない。`cleanup` の `locksfree` は、lock のファイルがなければ通る。**だから `cleanup` は、docker のコンテナが残っていても通ってしまう。** だから、下の `dcleanup` で片づける）。違う振る舞いが出たら、関数の名前、止まった段、終了コード、この手順書にある固定の行のどれが出たか（出なかったか）だけを知らせる（出た行そのものは渡さない。`op` の文や参照が入りうる）。
5. **【本物の op】【本物のコンテナ】【外向きを止めない】** #57 の承認は2回の見込み【推測】（最初の `dsend` の hub と、kill -9 の後の `dsend` の hub）。#57 の最後の `stop` を `date; "$B/mcp-repo-relay" stop; echo "exit=$?"; date` の形で打てば、#58 の1つ目（動いている docker の hub の `stop` の時間）を兼ねる。
6. **【本物の op】【本物のコンテナ】【外向きを止めない】#58 の2つ目（任意）:** 起動の途中の hub は、port の食い違い（#30 の形）で作る。`sed 's/^port       = 8082$/port       = 9000/' "$D/repo/.config/mcp-repo-relay/srv.toml" > "$D/repo/.config/mcp-repo-relay/p30.toml"`、`chmod 600 "$D/repo/.config/mcp-repo-relay/p30.toml"`、`grep -c '^port       = 9000$' "$D/repo/.config/mcp-repo-relay/p30.toml"`（`1` でなければ止める）。`bgp30` で relay を背景に起動し（key と pid を控える。`RP=...` が出なければ止める）、承認する。すぐに `noteid`（`id noted: ...` が出るまで打ち直す）。承認の後 30 秒（`ready_timeout`）より前に、`date; "$B/mcp-repo-relay" stop; echo "exit=$?"; date`。出た固定の行と時刻を書き留める（期待は表の #58 の行）。承認は1回の見込み【推測】。`p30.toml` は、§2 の「#29〜#31 の手順（S1）」の 5 でも使う。

### docker の upstream を使った後の、片づけの前提（#57、#58、#29〜#31。S1）

`cleanup`（§6 の「後始末」）は、`stop` の終了コードと、偽 upstream の lock だけを見る。`stop` は、hub がいなければ、コンテナが残っているかもしれないと知らせながら 0 で終わる。docker の upstream には lock がない。だから、**`cleanup` を直接打たない。** 下の `dcleanup` が、次の順に確かめ、全部を通したときだけ、`$D` を消す: フォルダと state home（`rightd`。通らなければ `stop` も打たない）、背景の relay が終わったこと、`stop`、観測の lock、コンテナがないこと（key のラベルと、控えた完全な ID の全部。`dockerleft`）。**1つでも通らないか、分からなければ、`$D` も、その中の `leftovers` も残す**（どの行が出たかと key を、オーケストレーターに知らせる）。

1. 前景の hub（§2 の #29〜#31）は、端末 A で `exit=` の行が出ていることを見る。
2. 次を、「#57、#58 の準備（S1）」の 2 の関数を貼った端末に貼る。`bgp30` を打ったなら、その端末で行う（背景の relay の終わりを、起動したシェルで待つため）。

   ```sh
   # every background relay that was started has ended: each "starting" has its pid, this shell waits for its own jobs, and then ps shows this shell but not the relay
   bgdone() {
     local out l p want=starting; local -a pids seen
     [ -e "$D/bg" ] || { echo "background: none was started"; return 0; }
     out=$(whole "$D/bg") || { echo "background: the notes are not complete: not confirmed"; return 1; }
     for l in "${(@f)out}"; do
       if [ "$want" = starting ] && [ "$l" = starting ]; then want=pid
       elif [ "$want" = pid ] && [[ "$l" =~ '^pid [1-9][0-9]*$' ]]; then pids+=("${l#pid }"); want=starting
       else echo "background: a start is unresolved, or a line cannot be read: not confirmed"; return 1; fi
     done
     [ "$want" = starting ] || { echo "background: a start is unresolved: not confirmed"; return 1; }
     for p in "${pids[@]}"; do
       if [[ " ${(j: :)jobstates} " == *":$p="* ]]; then echo "background: waiting for the relay $p (up to 200 s)"; wait "$p"; fi
       out=$(ps -o pid= -p "$$,$p") || { echo "background: ps failed: not confirmed"; return 1; }
       seen=(${=out})
       (( ${seen[(Ie)$$]} )) || { echo "background: ps does not show this shell: not confirmed"; return 1; }
       (( ! ${seen[(Ie)$p]} )) || { echo "background: $p still runs: wait, then try again"; return 1; }
     done
     echo "background: every relay has ended"
   }
   # no container is left, on the docker daemon noted at the start, for any key that a start was tried with, nor with any id that was noted; every start has its id
   dockerleft() {
     local l k n f d out bad=0; local -a rel front dirs files ids w; local -A tries got
     d=$(cat "$D/daemon") && dsame || { echo "docker: not confirmed"; return 1; }
     out=$(whole "$D/keys") || { echo "the noted keys: not confirmed"; return 1; }
     for l in "${(@f)out}"; do
       if [[ "$l" =~ '^relay [0-9a-f]{16}$' ]]; then rel+=("${l#* }")
       elif [[ "$l" =~ '^front [0-9a-f]{32}$' ]]; then front+=("${l#* }")
       else echo "a line of the noted keys cannot be read: not confirmed"; return 1; fi
       k=${l#* }; tries[$k]=$(( ${tries[$k]:-0} + 1 ))
     done
     rel=(${(ou)rel}); front=(${(ou)front})
     [ "${#rel}" -gt 0 ] || { echo "no key of a relay was noted: not confirmed"; return 1; }
     out=$(find "$D/state/mcp-repo-relay" -mindepth 1 -maxdepth 1 -type d) && [ -n "$out" ] || { echo "the state folders cannot be listed: not confirmed"; return 1; }
     dirs=(${(f)out}); dirs=(${(ou)dirs:t})
     [ "${rel[*]}" = "${dirs[*]}" ] || { echo "the keys noted and the state folders differ: not confirmed"; return 1; }
     if [ "${#front}" -gt 0 ] || [ -e "$D/s" ]; then
       out=$(find "$D/s" -mindepth 1 -maxdepth 1 -name '*.key') || { echo "the key files cannot be listed: not confirmed"; return 1; }
       for f in ${(f)out}; do k=$(whole "$f") || { echo "a key file: not confirmed"; return 1; }; files+=("$k"); done
     fi
     files=(${(ou)files})
     [ "${front[*]}" = "${files[*]}" ] || { echo "the keys noted and the key files differ: not confirmed"; return 1; }
     out=$(whole "$D/ids") || { echo "the noted ids: not confirmed"; return 1; }
     for l in "${(@f)out}"; do
       w=(${=l})
       [ "${#w}" -eq 4 ] && [ "${w[1]}" = "$d" ] && [ -n "${tries[${w[2]}]}" ] && [[ "${w[3]}" =~ '^[1-9][0-9]*$' ]] && [[ "${w[4]}" =~ '^[0-9a-f]{64}$' ]] || { echo "a line of the noted ids cannot be read, or is of another daemon or key: not confirmed"; return 1; }
       got[${w[2]}-${w[3]}]=1; ids+=("${w[4]}")
     done
     for k in "${rel[@]}" "${front[@]}"; do
       for (( n = 1; n <= ${tries[$k]}; n++ )); do
         [ -n "${got[$k-$n]}" ] || { echo "key $k: no id was noted for its start $n: UNRESOLVED: not confirmed"; return 1; }
       done
     done
     for k in "${rel[@]}" "${front[@]}"; do
       dsame && out=$(docker ps -a --no-trunc --filter "label=mcp-repo-relay.key=$k" --format '{{.ID}} {{.Names}}') || { echo "key $k: docker cannot be asked: not confirmed"; return 1; }
       if [ -n "$out" ]; then echo "key $k: left:"; echo "$out"; bad=1; else echo "key $k: no container"; fi
     done
     for k in "${(@ou)ids}"; do
       dsame && out=$(docker ps -a --no-trunc --filter "id=$k" --format '{{.ID}} {{.Names}}') || { echo "id $k: docker cannot be asked: not confirmed"; return 1; }
       if [ -n "$out" ]; then echo "id $k: left:"; echo "$out"; bad=1; else echo "id $k: no container"; fi
     done
     return "$bad"
   }
   # the folder and the state home first; then the background, stop, the locks and docker; and only then the folder goes
   dcleanup() {
     rightd && bgdone && ( cd "$D/repo" && "$B/mcp-repo-relay" stop ) && locksfree "$D/obs" && dockerleft || { echo "not cleaned: $D is kept"; return 1; }
     cd / && rm -rf "$D" && echo "removed $D" && unset XDG_STATE_HOME
   }
   ```

3. `dcleanup` を打つ。合格: `background:` の行、どの key の行も `stopped: ...` か `not running: ...`、全部の key と、控えた全部の ID が `no container`、終わりに `removed ...`（`$D` が消える。参照の入った定義も消える）。`cleanup` は打たない。
   - `background: waiting ...` が出たら、待つ（`sleep` の 200 秒が過ぎるまで）。
   - `still runs` なら、`sleep` の 200 秒が過ぎるのを待ち、`dcleanup` を初めから打ち直す（待っただけで、通ったことにしない）。
   - `left:` の行があれば、その ID が、`$D/ids` に**控えた ID** と同じときだけ、`dsame && docker rm -f <その ID>` で消し、`dcleanup` を初めから打ち直す。控えと合わないものは、消さずに知らせる。
   - `not confirmed` か、フォルダか state home が違うという行なら、何も消さずに知らせる。控え（`$D/keys`、`$D/ids`、`$D/bg`）を、手で書き足さない。

### read だけの github の定義（S3。#59 と、案 (a)、§9 で使う）

**注（2026-12-23。README §10 の D106）: `scripts/manual/e2e/s3.sh` が、同じ定義を作り、tool が下の 9 個ちょうどであることを、質問を出す前に自分で確かめる。手で打つ手順は、経緯として残す。このままでは実行しない。**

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

### #59 の手順（S3）

**注（2026-12-23。README §10 の D106）: `scripts/manual/e2e/s3.sh` の最初の host（Dock から開いた Cursor）が兼ねる。** 形は (R)。結果の `host cursor ...` の行の `docker=` が、host が relay に渡した PATH で `docker` が見つかったかを示す: `none` で hub が動けば、補完の証拠。`approved` か `other` なら、元の PATH で見つかっているので、補完は「未測定」と書く。同じ行の `start=` は、relay を起動したか: 補った後の PATH で見つかる `op` か `docker` が、承認したものと違うとき、Docker の接続先が違うとき、複製の外（複製の中の、別のリポジトリを含む）で起動されたとき、state home がスクリプトの見る所と違うときは、relay を起動しない（`other-op`、`other-docker`、`other-daemon`、`not-in-the-clone`、`other-state-home`、`cannot-tell`）。`start=` は最初の起動の語。どれかの起動を断っていれば、行の終わりに `refused=<語>` が付く。読めない記録があれば `unreadable=yes` が付く。下は経緯として残す。このままでは実行しない。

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
| 57 | docker の upstream で、hub の kill -9 の後に残るコンテナと、その確かめ方と消し方（README §7 の「残った upstream」の行） | **【本物の op】【本物のコンテナ】【外向きを止めない】**（S1。上の「#57、#58 の準備（S1）」の後） `mkconf` は打たない。`"$B/mcp-repo-relay" ps` で、この専用の state home に `running` の行がないことを確かめ、`date` で時刻を控えてから `dsend`（`relay exit=0` と `answer:` の1行、stderr に `starting the hub for "srv"` の行）。続けて `noteid`（`id noted: ...` が出なければ、先へ進まない）。`ps` で `<key>` と `UPSTREAM` の `docker "<name>"` を控え、`notehub <key>`。出た開始時刻が、控えた時刻の後であることを確かめる（違えば、ここで止めて記録する）。続けて `killhub`（照らしが控えと合ったときだけ kill -9。`not killed` なら、止めて記録する）。**その hub が使った Docker の上で**（同じ `DOCKER_HOST` と context の端末で）、`dsame && docker ps -a --no-trunc --filter label=mcp-repo-relay.key=<key> --format '{{.ID}} {{.Names}}'` で残るコンテナを見て、その ID が、`noteid` が控えた ID と同じであることを確かめる（違えば、消さずに止めて知らせる。ID と名前だけを出す。既定の `COMMAND` の欄は config の引数を出しうるので使わない）。`docker ps` は CLI のプロセスを見ないので、CLI は `ps` の行の `docker CLI pid <pid> exists` / `does not exist` で見る（自動のテスト `TestAcceptKill9` が見た `exists` は、偽の `docker` の CLI が hub の後も生き続ける形を写したもの。本物の `docker run` の CLI がどちらになるかを、ここで確かめて書き留める）。`doctor` を実行し、`it is the recorded container, on the current Docker; to check it and remove it, see the README (section "Security"), on the Docker that the hub used` の行に出た名前が、控えた ID の名前と同じときだけ、同じ Docker の上で `dsame && docker rm -f <控えた ID>` で消す（名前で消さない。確かめてから消すまでに名前が使い回されれば、名前は別のコンテナを指しうる）。別の Docker（別の `DOCKER_HOST` か context）の上で同じ名前を見ても、それが残りとは言えないので消さない。この時点の手がかりは `meta.json` にあり、`leftovers` はまだない。次に `dsend` で新しい hub を起動し（`leftovers` に持ち越される）、続けて `noteid`（新しいコンテナの ID を控える）。`stop` で止めた後、上の「片づけの前提」の `rightd && dockerleft; echo "exit=$?"` が、全部の key と、控えた全部の ID に `no container` を出し、`exit=0` であることと、session がないことを確かめてから、案内のとおり、対象の key の `leftovers` を消す（通らなければ、消さずに残す） | kill の後、コンテナは残る（`docker ps` に名前が1つ）。`ps` は `left` と `may be left (from meta.json): ... docker container "<name>"; ...; the container is not checked (doctor checks it)`（`meta.json` からの知らせは、次の hub が起動するまで消えない）。`doctor` は「記録のコンテナ」の行（`warn`、`exit=0`）。`docker rm -f` の後の `docker ps` は何も出さない。M3 の残りの知らせ（`ps`、`doctor`、`stop` の行と、次の hub の WARN）には `docker rm -f` が出ない（hub のログには、hub 自身の後始末の結果の `docker rm -f did not confirm ...` の WARN が出うる） | 合格（token なしの形。2026-12-22。`leftover/run.zsh`。結果 §3）: コンテナが1つ残り、本物の `docker run` の CLI も、hub の後に生きている（`exists`）。`docker rm -f` は 0 |
| 58 | `stop` の時間（本物の Docker） | **【本物の op】【本物のコンテナ】【外向きを止めない】**（S1。上の「#57、#58 の準備（S1）」の 5、6） 動いている docker の hub に `stop` を実行し、始めから結果の行までの時間を、利用者の側で測る（合否の基準にしない）。別に、upstream の ready を待っている（`ready_timeout` の中の）起動の途中の hub に `stop` を実行し、`waiting up to 2m20s for it to answer` の行からの時間を記録する | 結果は `stopped: ...`（`exit=0`）。58 秒（`StopBudget` + 10 秒）は POST を送った時からの期限で、コマンドの始めからの時間ではない。起動の途中の hub は、既定で 140 秒まで待つ（`ready_timeout` が上限の 5 分なら 410 秒）。待つ間に lock が空けば、POST を送らずに終わり、0 になりうる（その行を書き留める）。待つ間に起動が失敗すれば、`stopped: ...` 以外の結果も正しい（何が出たかを書き留める） | 1つ目（動いている hub）: 合格。0.2 秒（token なしの形。2026-12-22。結果 §3）。2つ目（起動の途中の hub）: 行わない（2026-12-22） |
| 59 | GUI から起動した host での PATH の補完（README §5.1、§12 の M4） | **`scripts/manual/e2e/s3.sh` の最初の host で行う（2026-12-23。README §10 の D106）。** 前の形: **【本物の op】【本物のコンテナ】【外向きを止めない】【MCP host】M4 の手順（2026-12-16。J1 の 1b の決定 (R)。S3）: 上の「#59 の手順（S3）」**（使い捨ての git の repo に置く、read だけの docker の定義。E2E 用の PAT の参照。先に GUI の PATH を見る）。(W)（token を持たない定義。【本物の op】なし）を選んでもよいが、部分の確かめになる（設計メモ J1、§15）。どちらで行ったかを実測の欄に書く。以下は元の手順: **本物の host は、ユーザーが起動する。** `op://` のない定義（token はダミーか `env:`）の docker の server で行う（`op://` を使うと本物の `op` を呼ぶ道になり、PATH の確かめには要らない）。前提として、`docker` が、補う先（`/opt/homebrew/bin` か `/usr/local/bin`）にだけあり、GUI の host が relay に渡す元の PATH にはないことを、記録する（元の PATH をどう見たかも）。Dock などから起動した host で server を使い、docker の upstream が起動して tool が使えることで、relay が補った PATH の `docker` が使えたことを見る。relay は補った環境を hub に渡すので、ふつうの、relay が起動した hub の `hub.log` に `added directories at the end of PATH` の行は出ない（その行は、補う前の環境で起動された hub が足したときだけ）。端末から実行した `doctor` は、host の環境を見ない | 元の PATH に `docker` がなくても、docker の upstream が起動し、tool が使える | **補完は未測定**（2026-12-23。(R)。Dock から開いた Cursor 3.35.19。結果 §10.3）: server は起動し、tool も使えたが、host が渡した元の PATH で `docker` がもう見つかった（`docker=approved`）ので、補完の証拠にはならない |
| 60 | `hub.log` の量（README の D78） | 本物の host で、ふだんどおり使った後の `hub.log` の大きさを、`doctor` の `hub.log is <size>` で記録する（きれいに止まった key は `ps` に出ないので、`doctor` で読む。使った日数と、セッションの数も）。この確かめのために relay や `op` を動かさない | 回転を入れるか、入れるならどの形かを決める材料にする（README §13） | M4 では行わない。slapex の移行の最初の数日に送った（2026-12-23。README §10 の D108、§13） |
