# 5. 記録の読み方

```sh
"${PROBE:?}" summary "${LOGDIR:?}/claude-code.jsonl"
```

ログは host ごとに分かれている（`claude-code.jsonl`、`codex.jsonl`、`cursor.jsonl`、`cursor-ide.jsonl`。Cursor の変種の回を行ったなら `cursor-ide-variants.jsonl` も。§4.7 の前に分けたなら `cursor-agent.jsonl` も）。フラグの回は、確認ごとに別のログ（`<host>-exit.jsonl`、`<host>-delay.jsonl`、`codex-delay2.jsonl`、`<host>-linger.jsonl`。`<host>` は `claude-code`、`codex`、`cursor`）。

probe のプロセス1つにつき、1つのかたまりが出る。host が probe を何回起動したかは、かたまりの数で分かる。

```
run 38624@2026-11-27T10:22:38.132243Z
  label:                 claude-code
  client:                manual-client 0.0.1
  first message:         server/discover (_meta protocolVersion 2026-07-28)
  server/discover:       answered with error -32601; next: initialize (protocolVersion 2025-11-25)
  initialize:            requested 2025-11-25, answered 2025-11-25
  messages:              server/discover, initialize, notifications/initialized, tools/list
  cwd:                   /Users/<user>/mcp-host-probe-check/check
  repo root from cwd:    /Users/<user>/mcp-host-probe-check/check
  PATH:                  /usr/bin:/bin
  lookup docker:         (none) (with the README §5.1 directories appended: /usr/local/bin/docker)
  lookup git:            /usr/bin/git
  lookup mcp-repo-relay: (none)
  lookup op:             (none) (with the README §5.1 directories appended: /opt/homebrew/bin/op)
  stdio:                 stdin pipe, stdout pipe, stderr pipe
  env values:            HOME, PATH, TMPDIR
  env names:             HOME, PATH, TMPDIR, ...
  env HOME:              /Users/<user>
  env TMPDIR:            /var/folders/<...>/T/
  env XDG_STATE_HOME:    (not passed)
  env XDG_CONFIG_HOME:   (not passed)
  env XDG_RUNTIME_DIR:   (not passed)
  env CLAUDE_PROJECT_DIR: (not passed)
  exit:                  stdin_eof after 5123 ms, exit code 0
```

（上は、手で作った入力を macOS 向けのバイナリに流したときの出力をもとにした例で、host の実測ではない。パス、`lookup op`、`env`、`exit` の行は、説明のために書き換えてある。`env HOME:` から `env CLAUDE_PROJECT_DIR:` までの6行と、`exit` の行の `, exit code 0` は、PR #39 で増えたもので、2026-12-05 に `tools/mcp-host-probe/summary.go` の文面に合わせて手で書き足した。この部分は、probe を実行して出したものではない。フラグを使った回では、`label` の後に `previous run:` と `self exit:`、`initialize` の後に `during the delay:`、`env` の行の後に `stop:`、`after the stop:`、`heartbeats:`、`killed:` の行が出ることがある（下の表）。）

| 行 | 読み方 | §6.2 のどの項目か |
|---|---|---|
| `previous run` | 同じログの、同じ label の、前の run との関係（PR #39 から。フラグなしでも出る）。`same label, ended N ms before this start (<理由>, exit code C)` は、前の run が終わってから N ms 後に、この run が起動したこと。`same label, no exit record; its last record is N ms before this start` は、前の run に終わりの記録がない（SIGKILL か、まだ動いている）ので、N は前の run の最後の記録からの間隔（止められた時刻からではない。§4.7 の手で止める回では、控えた時刻を使う）。`same label, still running when this run started (...)` は、前の run がまだ動いていた。**host が起動し直したとは限らない**: 同じ label なら、別のセッションの run にも付く（Claude Code の A、B、D の回は、同じログと label を使う）。起動し直しかは、時刻と、自分が行った手順で判断する。フラグの回のログは、確認ごとに専用なので、別のセッションとは混ざらない | 17、18、20、22、23 |
| `self exit` | 自分から終わるか（`--exit-after`、`--exit-on-tool-call` のときだけ出る）。`armed: <きっかけ> with exit code C; earlier self exits with this label: k of n` は、自分から終わる設定で、前に k 回終わっている。`disarmed: the log held n self exits with this label (--exit-max n)` は、上限に達したので、自分からは終わらない（ふつうの probe として動く）。`disarmed: cannot count ...` は、ログが読めないので、自分からは終わらない | 22、23 |
| `client` | host が名乗った名前と版（`initialize` の `clientInfo`、または `_meta` の `clientInfo`） | 1 |
| `first message` | 最初に届いたメッセージ。`initialize (protocolVersion X)` なら従来の方式、`server/discover (_meta protocolVersion X)` なら 2026-07-28 の方式。`(none ...)` は、起動しただけで何も送らなかった。ほかのメソッド名なら、その名前を控える | 2、3 |
| `server/discover` | probe が返した error の code と、**その次に届いたメッセージ**。`next: initialize (...)` なら、host は `initialize` に戻った。`next: nothing` なら、戻らなかった（`exit` の行で、stdin を閉じたのか、signal で止めたのかを見る。別のかたまりが続いていれば、host は probe を起動し直している）。`the reply was not recorded` は、応答の記録がない場合: 応答を書いた直後に止められたか、stdout に書けなかった（後者は `exit` の行に `error: cannot write to stdout` と出る） | 4〜7 |
| `initialize` | host が要求した版と、probe が答えた版。`--initialize-delay` の回では、次のどれか: `answered Y after N ms (--initialize-delay)`（N ms 待たせてから答えた）、`not answered: the host stopped the probe (<理由>) after waiting N ms`（答える前に、host が stdin を閉じたか signal を送った）、`not answered, and no exit record: killed between +A ms and +B ms after the request (...), or still running`（答える前に SIGKILL で止められたか、まだ動いている）。読み方は §4.9 の 5 | 3、4、20 |
| `during the delay` | `--initialize-delay` で待たせている間に届いたメッセージと、要求からの時刻（名前だけ。10 個まで）。`no message arrived` なら、何も届いていない | 20 |
| `messages` | 届いたメッセージの順番 | 2 |
| `cwd`、`repo root from cwd` | 起動時の cwd と、そこから上にたどって最初に `.git` があるフォルダ（`git rev-parse --show-toplevel` の近似。git は実行しない）。起動したプロジェクト（`check` または `check-wt` のフォルダ）と一致すれば、relay は cwd から repo root を求められる | 8〜10 |
| `PATH`、`lookup ...` | host が渡した PATH と、その PATH で各コマンドが見つかる場所。括弧の中は、README §5.1 のフォルダを末尾に補った場合の解決先（PATH のままの解決先と違うときだけ出る） | 11、12 |
| `stdio` | stdin、stdout、stderr の種類。stderr が `pipe` なら host が読んでいる、`file` ならログに落としている、など | 14 |
| `env values`、`env names` | 値を記録した環境変数と、host が渡した環境変数の名前の全部。host 固有の変数（プロジェクトのフォルダを指すものなど）が見つかったら、設定ファイルの `args` に `"--record-env", "<名前>"` を足して起動し直すと、値も記録される（§2.3 の条件を通るものだけ） | 13 |
| `env HOME`、`env TMPDIR`、`env XDG_STATE_HOME`、`env XDG_CONFIG_HOME`、`env XDG_RUNTIME_DIR`、`env CLAUDE_PROJECT_DIR` | その変数の値（PR #39 から）。`(not passed)` は、host が渡していない。出るのはこの6つだけ（`--record-env` で記録した値は出ない）。**ユーザー名を含むので、写すときは伏せる**（下の「環境の値を見る」） | 13、21 |
| `stop`、`after the stop`、`heartbeats`、`killed` | `--linger` の回で、host が probe を止めたときだけ出る。`stop` は host の最初の動き、`after the stop` はその後に来た signal と stdin の終わり（最初の動きからの時刻）、`heartbeats` は linger の間の生きている印、`killed` は SIGKILL で止められた時刻の幅（最初の動きからの時刻）。読み方は §4.8 の 7 | 19 |
| `exit` | 終了の理由（§2.2 の表）と、起動からの時間、終了コード（`, exit code N`）。linger を過ごしきったときは `, after lingering N ms` も付く。自分から終わったときの理由は `self: exit-after`、`self: exit-on-tool-call`。`(no exit record ...)` は、SIGKILL で止められたか、まだ動いている | 14、19、22、23 |

生のログは1行1イベントの JSON（`event` が `start`、`recv`、`send`、`exit`。フラグを使った回では、ほかに `self_exit`、`stop`、`heartbeat`、`after_stop`、`delay_heartbeat`。§2.2）。項目の意味は `tools/mcp-host-probe/record.go` の型のコメントにある。`jq` があれば、`jq -c 'select(.event=="recv") | .message'` にログのファイルを渡すと、届いたメッセージだけに絞れる。

**環境の値を見る（C6）。** `summary` の `env HOME:`、`env TMPDIR:`、`env XDG_STATE_HOME:`、`env XDG_CONFIG_HOME:`、`env XDG_RUNTIME_DIR:`、`env CLAUDE_PROJECT_DIR:` の行に、値が出る（`(not passed)` は、host が渡していない）。最小限の回の要約（§4.1〜§4.4 の `summary` の行）を、そのまま読めばよい。比べるために、§3 のターミナル（host を起動したシェル）の値も出す。

```sh
printf '%s\n' "HOME=${HOME-}" "TMPDIR=${TMPDIR-}" "XDG_STATE_HOME=${XDG_STATE_HOME-}"
```

読み方:

- 設計メモ（`docs/design/m2-relay.md`。PR #37）の案では、relay の state dir は、`XDG_STATE_HOME`（絶対パスのとき）か、`HOME` の下の `.local/state` の下に置き、socket は、state dir の下に収まらないときだけ `TMPDIR` の下に置く（メモの §4.3、§4.4）。これらの値が host ごとに、またはターミナルと違えば、同じリポジトリでも state dir が分かれ、hub が2つ起動されうる（メモの §16 の「危険」。動きは壊れないが、承認が二重になる）。
- `(not passed)` のときは、host がその変数を渡していない（`env names` の行にも名前がない）。そのまま「渡されない」と書く。
- PATH の広さ（`lookup` の行）は、§6.2 の 11 と 12。
- **比べてから伏せる。** `HOME` と `CLAUDE_PROJECT_DIR` にはユーザー名が、macOS の `TMPDIR` には、ユーザーごとのランダムな部分（`/var/folders/` の後）が入る。ターミナルの値と同じかどうかを先に見て、§6.2 の 21 には、伏せた値（`/Users/<user>`、`/var/folders/<...>/T/` など）と、ターミナルとの違いを書く。

**要約に出ない値を見る。** 要約に値が出るのは、`PATH` と上の6つだけ。値を記録したほかの変数（`--record-env` で足した `MCP_PROTOCOL_NEGOTIATION` と `MCP_SDK_GENERATION`（§4.1）、§4.6 の `__CFBundleIdentifier`、`PWD`、`SHELL`、`LANG`、`TERM`、`TERM_PROGRAM`）は、生のログの `start` の行から読む。次の1行は、`start` の行だけを選び、`run`、`label`、`env`（値を記録した変数と、その値）を抜き出す（`jq` は要らない）。ログの名前は host ごとに変える。出力にも `HOME` などの値が入るので、写すときは伏せる。

```sh
grep '"event":"start"' "${LOGDIR:?}/claude-code.jsonl" | grep -o -e '"run":"[^"]*"' -e '"label":"[^"]*"' -e '"env":{[^}]*}'
```

**起動し直しの時刻を見る（C8）。** `run` の行の `@` の後は、その probe が起動した時刻（UTC）。`exit` の行の `after N ms` は、起動から終わるまでの時間。同じ label の後のかたまりの `previous run:` の行に、前の run が終わってから、このかたまりが起動するまでの間隔が出る（前の run に `exit` の記録があるとき）。§4.7 の手で止める回で SIGKILL を使ったときは、`exit` の記録が残らず、`previous run:` の間隔は、止めた時刻ではなく、前の run の最後の記録から数えたものになる。そのため、止めた時刻を自分で控え、起動し直すまでの間隔は、新しいかたまりの `run` の時刻から、控えた時刻を引いて求める。
