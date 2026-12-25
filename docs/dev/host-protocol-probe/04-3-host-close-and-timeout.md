# 4. host ごとの手順（続き: 4.8、4.9）

## 4.8 host の閉じ方を変える（C7。ふつうの閉じ方はフラグの回、変種は全部の回）

設計メモの案では、relay は、stdin が閉じたときも（メモの §6.7。待っている要求を 1 秒待ち、session があれば期限 1 秒の DELETE を送る）、SIGINT、SIGTERM、SIGHUP を受けたときも（メモの §9.1。全体で約 1 秒）、穏やかに止まる。host が実際にどれで止めるか、その後に何をするかを、閉じ方ごとに見る（メモの §0.8 の C7）。§4.1〜§4.4 の回の要約の `exit` の行は、ふつうの閉じ方（`/exit`、アプリの終了など）での、host の最初の動きになっている。ここでは、`--linger` で最初の動きの後を見て、閉じ方も変える。

**この手順で分かること、分からないこと**

- `--linger` を付けた probe は、host が止めても（stdin を閉じるか、最初の signal）、決めた時間だけ動き続け、その間に host が送る signal と stdin の終わりを時刻つきで記録する。SIGKILL は記録できないが、250 ms ごとの heartbeat から、時刻の幅が分かる（§2.2）。host の最初の動き、その後の手と時刻、host が relay の停止の時間（stdin の終わりから約 2 秒、signal から約 1 秒。メモの §6.7、§9.1）を待つかが分かる。
- linger の上限は 60 秒。60 秒たっても host が何もしなければ、「60 秒以上待つ」か「待たずに先に終わった」としか分からない。
- probe が linger を過ごしきった（`exit: ... after lingering N ms`）とき、host が待っていたのか、host が先に終わって probe だけが残っていたのかは、要約からは区別できない。手順の 5 で、閉じた直後の host の側と `pgrep` を見て、区別する。
- Ctrl+C とタブを閉じる変種では、signal が host から送られたのか、端末から前景の process group の全部に届いたのかを、記録からは区別できない（どちらも `signal: interrupt` や `signal: hangup` になる）。
- **linger 中の probe には、自分で signal を送らない。** 2回目からの signal は記録されるだけで、probe は止まらない。自分で送った signal も、host が送ったものと同じ形で `after the stop:` の行に残り、見分けられなくなる。

**設定ファイル。** host ごとに、次の2つの server だけのものに置き換える（先に §3.5 で保存しておく）。ログは host ごとに `claude-code-linger.jsonl`、`codex-linger.jsonl`、`cursor-linger.jsonl`。

| server | フラグ | 何を見るか |
|---|---|---|
| `probe-linger60` | `--linger 60s` | 上限の 60 秒。host が、最初の動きの後に、いつ何をするか（SIGTERM を送るか、SIGKILL に進むか） |
| `probe-linger2` | `--linger 2s` | relay の stdin の終わりでの停止（約 2 秒。メモの §6.7）と同じ長さ。止まるのに 2 秒かかる server を、host が SIGKILL せずに終わらせるか |

Claude Code（`.mcp.json`）:

```sh
cat > "${CHECK:?}/.mcp.json" <<EOF
{
  "mcpServers": {
    "probe-linger60": {
      "command": "${PROBE:?}",
      "args": ["serve", "--log", "${LOGDIR:?}/claude-code-linger.jsonl", "--label", "claude-code linger60",
               "--linger", "60s"]
    },
    "probe-linger2": {
      "command": "${PROBE:?}",
      "args": ["serve", "--log", "${LOGDIR:?}/claude-code-linger.jsonl", "--label", "claude-code linger2",
               "--linger", "2s"]
    }
  }
}
EOF
```

Codex（`.codex/config.toml`）:

```sh
cat > "${CHECK:?}/.codex/config.toml" <<EOF
[mcp_servers.probe-linger60]
command = "${PROBE:?}"
args = ["serve", "--log", "${LOGDIR:?}/codex-linger.jsonl", "--label", "codex linger60",
        "--linger", "60s"]

[mcp_servers.probe-linger2]
command = "${PROBE:?}"
args = ["serve", "--log", "${LOGDIR:?}/codex-linger.jsonl", "--label", "codex linger2",
        "--linger", "2s"]
EOF
```

Cursor（IDE。`.cursor/mcp.json`）:

```sh
cat > "${CHECK:?}/.cursor/mcp.json" <<EOF
{
  "mcpServers": {
    "probe-linger60": {
      "type": "stdio",
      "command": "${PROBE:?}",
      "args": ["serve", "--log", "${LOGDIR:?}/cursor-linger.jsonl", "--label", "cursor linger60",
               "--linger", "60s"]
    },
    "probe-linger2": {
      "type": "stdio",
      "command": "${PROBE:?}",
      "args": ["serve", "--log", "${LOGDIR:?}/cursor-linger.jsonl", "--label", "cursor linger2",
               "--linger", "2s"]
    }
  }
}
EOF
```

| host | (0) ふつうの閉じ方（フラグの回） | (1)、(2) 閉じ方の変種（全部の回） |
|---|---|---|
| Claude Code | `/exit` | (1) Ctrl+C（終わるまで押す。1回押すたびに、下の「Ctrl+C の回」のとおり要約を見る）、(2) host が動いているターミナルのタブを閉じる |
| Codex | ふつうの終了（§4.2 の 5 と同じ） | (1) Ctrl+C（同上）、(2) ターミナルのタブを閉じる |
| Cursor（IDE） | アプリを終了する（§4.3 の 5 と同じ） | (1) ウィンドウを閉じる（アプリは終了しない）、(2) 設定の MCP server の一覧で、`probe-linger60` と `probe-linger2` を無効にする（ウィンドウは開いたまま。ほかの server の行には触らない）。(2) は Cursor の回の最後に行う |
| cursor-agent | 対象外（`agent mcp list-tools` は自分で終わる。§4.4 の記録の `exit` の行が、そのまま結果になる） | 対象外 |

手順:

1. (0) はフラグの回で、§4.9 の後に行う。(1)、(2) は全部の回で、その host の全部の回の最後に行う。Claude Code は、どれも §4.1 の A、B、D、D2 の後、Codex と Cursor（IDE）は §4.2、§4.3 の回（変種の回を含む）の後。§3 のターミナルで、§3.5 の保存のブロックを実行してから（2回目からは何もしない）、その host の設定ファイルを上のブロックで置き換える。
2. §3 のターミナルで、見るログを決める。下は Claude Code の場合。Codex なら `codex-linger.jsonl`、Cursor（IDE）なら `cursor-linger.jsonl` に変えてから実行する。

   ```sh
   HOSTLOG="${LOGDIR:?}/claude-code-linger.jsonl"
   ```

3. 閉じ方ごとに1回、host を起動する。Claude Code と Codex は、§4.7 の「準備: 2つ目のターミナル」と同じように、変数を入れた2つ目のタブで起動する（タブを閉じる変種で、§3 のターミナルを失わないため）。起動の行は、§4.1 の A（Claude Code は環境変数を付けない）、§4.2 の 2、§4.3 の 2 と同じ。`probe-linger60` と `probe-linger2` の承認（有効化）を許可する（Cursor では、この2つだけを有効にする）。
4. MCP server の状態を見る（プロンプトは送らない）。
5. 表の閉じ方で閉じる。タブを閉じるときに確認のダイアログが出たら、閉じるほうを選ぶ。**閉じたら、すぐに** §3 のターミナルで次のブロックを実行し、時刻と、残っている probe を見る。あわせて、host が終わったか（Claude Code と Codex は、プロンプトが戻ったか、タブが閉じたか。Cursor は、アプリかウィンドウが消えたか）を控える。

   ```sh
   date -u +%Y-%m-%dT%H:%M:%SZ
   pgrep -lf "^${PROBE:?} serve "
   ```

   - host がもう終わっているのに、`linger60` の probe が出れば、host は probe が終わるのを待たずに先に終わった（probe だけが、linger の間、残っている）。`linger2` は 2 秒で終わるので、このブロックには、まず間に合わない（7 で `killed:` の有無だけを見る）。
   - host がまだ終わっていなければ、host が終わったときに、このブロックをもう一度実行して、時刻を控える。
6. 閉じてから 70 秒待って（linger の上限 60 秒より長く）、要約と一覧を見る（1行目で 70 秒待つ）。

   ```sh
   sleep 70
   "${PROBE:?}" summary "${HOSTLOG:?}"
   pgrep -lf "^${PROBE:?} serve "
   ```

   最後の行が何も出さなければ、残っていない。出たら、その host を閉じたかを確かめ、このブロックをもう一度実行する。
   - linger は、最初に止められてから決まった時間（最大 60 秒）で必ず終わる。そのため、閉じてから 70 秒たっても残る probe は、ふつうは linger 中ではなく、**host に一度も止められていない probe** で、それ自体が結果になる。先に要約で、その probe（`pgrep` の行の pid が、`run` の行の先頭の pid と同じかたまり）に `stop:` の行がないことを確かめ、§6.2 の 19 に「host は止めなかった」と書く。
   - そのうえで、§4.7 の手で止める回の 3 の形（probe 本体のときだけ signal を送る行）で、(ii) の2行目の `kill -TERM` を `kill -KILL` に変えて止める。SIGTERM は使わない（自分で送った signal が `stop:` の記録になり、host が送ったものと見分けられなくなる）。SIGKILL の後、そのかたまりの `exit` の行は `(no exit record ...)` になるので、§6.1 に、止めた時刻（3 の (ii) の1行目の出力）と、自分で SIGKILL したことを書く。
   - 例外: そのかたまりに `stop:` の行があれば、host が閉じてから 10 秒より後に止めた probe で、まだ linger 中。止めずに、`stop:` から 60 秒たつまで待ち、このブロックをもう一度実行する（その `stop:` も結果として 19 に書く）。
7. 要約の、その回のかたまり（label が `<host> linger60` と `<host> linger2` で、`run` の時刻が、その回の host の起動の後、5 で控えた閉じた時刻より前のもの）を読む。いちばん後ろのかたまりとは限らない: 閉じる途中で probe が終わり、host が起動し直すと（Ctrl+C の1回目の後など）、同じ label の、より新しいかたまりができる。そのかたまりは、host が起動し直したものとして控える（`previous run:` の行で間隔が分かる）。
   - `stop: <理由> after N ms; the probe lingered`: host の最初の動き。`stdin_eof` なら stdin を閉じた、`signal: terminated` などなら signal。N は起動からの時間。
   - `after the stop:`: 最初の動きの後に来たもの（`signal: terminated at +A ms`、`stdin_eof at +A ms` など。A は最初の動きからの時間）。`nothing (no further signal, no end of stdin)` なら、何も来なかった。
   - `heartbeats:` と `killed: between +A ms and +B ms after the stop (...)`: `killed` の行があれば、最初の動きの A〜B ms 後に、probe は SIGKILL で止められた（`exit` の行は `(no exit record ...)`）。行の中の「or the process is still running」には、6 の `pgrep` で答える。
   - `exit: <理由> after N ms, exit code 0, after lingering M ms`: probe は linger を過ごしきり、自分で終わった。host が待っていたのか、先に終わっていたのかは、5 で控えたことで見分ける（`probe-linger60` で。下の項）。
   - relay に当てはめる: **`probe-linger2` は `killed:` の行の有無だけで読む。** `killed:` の行がなく、`exit: ... after lingering 2000 ms` で終わったなら、relay の stdin の終わりでの停止（約 2 秒）は、SIGKILL で切られない。`killed:` の B が 2000 ms より小さければ、切られうる（signal での停止は約 1 秒。メモの §9.1）。5 の `date` と `pgrep` は、2 秒の窓には、まず間に合わないので、`probe-linger2` の読み方の条件にしない。
   - **host が子（server）の終わりを待つ作りかは、`probe-linger60` で読む。** host のプロンプトが戻った（タブが閉じた、アプリかウィンドウが消えた）時点の 5 の `pgrep` に `linger60` が出ていれば、host は待たずに先に終わった。出ていなければ、host は待ったか、その前に止めた（`killed:` の行で分かる）。`probe-linger60` の `after the stop:` と `killed:` で、host が何秒で次の手に進むかも分かる。
8. §6.1 に閉じ方を書き、§6.2 の 19 に、閉じ方ごとに、7 の行と、5 で控えたこと（host が先に終わったか）を書く。

**Ctrl+C の回:** Claude Code は、Ctrl+C の1回目で入力を消し、2回目で終わる作りとされる【推測】。端末の Ctrl+C が、前景の process group の全部に SIGINT として届く作りなら、1回目で probe（将来の relay）に `signal: interrupt` が届く。そうなると、relay が「1回目で穏やかに止まる」（メモの §9.1）では、入力を消しただけで relay が終わる（C7 と C8 の両方に効く）。linger の probe は止められても残るので、`pgrep` では見分けられない。1回押すたびに、§3 のターミナルで要約を見る。その回のかたまりに `stop: signal: interrupt ...` の行が出ていれば、その回までの Ctrl+C の SIGINT が probe に届いている。何回目で出たかを控える。2回目からの SIGINT は、`after the stop:` の行に並ぶ。host がまだ動いているのに `stop:` の行が出たなら、そのことも書く。**linger の間に見た要約では、`killed:` の行と `exit: (no exit record ...)` が出るが、意味はない**（probe はまだ linger の途中で、`exit` の記録が書かれていないだけ）。SIGKILL かどうかは、host が終わってから、6 の 70 秒後の要約で読む。

```sh
"${PROBE:?}" summary "${HOSTLOG:?}"
```

Cursor（IDE）の (2) は、Cursor の回の最後に行う。(2) の後は、§7 の片付けのとおり、無効のままでよい。

全部の host で (0) を終えたら、フラグの回は終わり。§3.5 で設定ファイルを戻す（全部の回を行わないなら、戻さなくてよい）。(1)、(2) を終えたときも、§3.5 で戻す（その host の全部の回の最後なら、戻さなくてよい）。

## 4.9 起動の待ちを打ち切る時間（C3。フラグの回）

設計メモの案では、relay は、`server/discover` にはすぐ答えるが、`initialize` には hub が ready になってから答える（メモの §5.5、§10.2）。relay が hub を待つ上限は、既定の設定の docker 方式で約 140 秒（1Password の承認を待つ時間を含む。メモの §5.5）。host がそれより短く待ちを打ち切ると、relay は終わり、hub は起動を続ける案になっている（メモの §5.5。lock の持ち方はメモの §14 の B1 で、ユーザーの判断がまだ）。打ち切りの時間と、その後の host の動きは、メモの §14 の B1（lock の持ち方）の材料になる（メモの §0.8 の C3）。

**この手順で分かること、分からないこと**

- 分かる: host が `initialize` の応答をどれだけ待つか。打ち切るなら、何秒で、どう打ち切るか（stdin を閉じる、signal、SIGKILL、取り消しの通知を送るだけ）。打ち切った後に、その server を起動し直すか。待つ間に host の画面に何が出て、ほかの操作が止まるか。
- probe は、`initialize` の要求が届いた時刻から数える。host が probe を起動した時点から数えるなら、その差は要約に出ない（生のログの、`start` の行と最初の `recv` の行の `time` の差。ふつうは小さい【推測】）。
- SIGKILL の時刻は、1 秒の幅でしか分からない（待たせている間の heartbeat が 1 秒ごと）。
- host が先に取り消し（`notifications/cancelled`）を送り、後で probe を止めると、`initialize` の行は止めた時刻を、`during the delay:` の行は取り消しの時刻を示す。取り消しの `requestId` は記録しないので、どの要求の取り消しかは突き合わせない。

**設定ファイル。** host ごとに、次の3つの server だけのものに置き換える（保存は §3.5 で済んでいる）。ログは host ごとに `claude-code-delay.jsonl`、`codex-delay.jsonl`、`cursor-delay.jsonl`。Codex は、`startup_timeout_sec` を足した2回目（`codex-delay2.jsonl`）も行う。

| server | フラグ | 何を見るか |
|---|---|---|
| `probe-delay150` | `--initialize-delay 150s` | 長い回。relay の最悪の起動（既定の docker 方式で約 140 秒。メモの §5.5）より少し長い。host が打ち切るなら、その時間と打ち切り方。打ち切らずに答えを受け取れば「150 秒以上待つ」 |
| `probe-delay4` | `--initialize-delay 4s` | 短い回。Claude Code の「stdio の server の起動に 3 秒より長くかかると、新しい版で接続しないことがある」（§10）に当たる長さ。Codex の既定（10 秒）より短いので、数秒の待ちでは何も起きないことも確かめられる |
| `probe-nodelay` | なし | 対照。同じセッションで、遅らせていない server がどう見えるか（Claude Code の `/mcp` の Protocol の行など）。host が server を1つずつ起動して待つ作りなら、この server の `run` の時刻が、ほかの server の応答や打ち切りの後になる |

Claude Code（`.mcp.json`）:

```sh
cat > "${CHECK:?}/.mcp.json" <<EOF
{
  "mcpServers": {
    "probe-nodelay": {
      "command": "${PROBE:?}",
      "args": ["serve", "--log", "${LOGDIR:?}/claude-code-delay.jsonl", "--label", "claude-code nodelay",
               "--record-env", "MCP_PROTOCOL_NEGOTIATION", "--record-env", "MCP_SDK_GENERATION"]
    },
    "probe-delay4": {
      "command": "${PROBE:?}",
      "args": ["serve", "--log", "${LOGDIR:?}/claude-code-delay.jsonl", "--label", "claude-code delay4",
               "--record-env", "MCP_PROTOCOL_NEGOTIATION", "--record-env", "MCP_SDK_GENERATION",
               "--initialize-delay", "4s"]
    },
    "probe-delay150": {
      "command": "${PROBE:?}",
      "args": ["serve", "--log", "${LOGDIR:?}/claude-code-delay.jsonl", "--label", "claude-code delay150",
               "--record-env", "MCP_PROTOCOL_NEGOTIATION", "--record-env", "MCP_SDK_GENERATION",
               "--initialize-delay", "150s"]
    }
  }
}
EOF
```

Codex（`.codex/config.toml`。1回目）:

```sh
cat > "${CHECK:?}/.codex/config.toml" <<EOF
[mcp_servers.probe-nodelay]
command = "${PROBE:?}"
args = ["serve", "--log", "${LOGDIR:?}/codex-delay.jsonl", "--label", "codex nodelay"]

[mcp_servers.probe-delay4]
command = "${PROBE:?}"
args = ["serve", "--log", "${LOGDIR:?}/codex-delay.jsonl", "--label", "codex delay4",
        "--initialize-delay", "4s"]

[mcp_servers.probe-delay150]
command = "${PROBE:?}"
args = ["serve", "--log", "${LOGDIR:?}/codex-delay.jsonl", "--label", "codex delay150",
        "--initialize-delay", "150s"]
EOF
```

Codex（2回目。`probe-delay150` に `startup_timeout_sec = 180` を足したものだけ）:

```sh
cat > "${CHECK:?}/.codex/config.toml" <<EOF
[mcp_servers.probe-delay150]
command = "${PROBE:?}"
args = ["serve", "--log", "${LOGDIR:?}/codex-delay2.jsonl", "--label", "codex delay150 timeout180",
        "--initialize-delay", "150s"]
startup_timeout_sec = 180
EOF
```

- `startup_timeout_sec` は、server ごとの項目（`[mcp_servers.probe-delay150]` の中）に書いた。**この位置と名前は、ドキュメントで確かめていない【推測】。** 行う前に、Codex のドキュメント（config reference）で確かめるとよい。結果からも見分けられる（1回目が約 10 秒で打ち切られていたときだけ。5 の最後の項）: 150 秒待って答えを受け取れば（5 の見方で、`notifications/initialized` が続けば）効いた。約 10 秒で打ち切られれば、効いていない（位置か名前が違う）。Codex が設定の読み込みでエラーを出したら、そのエラーを控え、ドキュメントで確かめてから、ログの名前（`codex-delay2.jsonl`）を変えてやり直す。
- 180 にしたのは、遅らせる 150 秒より長く、メモの §10.4 の案内（「`startup_timeout_sec` を 150 以上にする」）にも合うため。

Cursor（IDE。`.cursor/mcp.json`）:

```sh
cat > "${CHECK:?}/.cursor/mcp.json" <<EOF
{
  "mcpServers": {
    "probe-nodelay": {
      "type": "stdio",
      "command": "${PROBE:?}",
      "args": ["serve", "--log", "${LOGDIR:?}/cursor-delay.jsonl", "--label", "cursor nodelay"]
    },
    "probe-delay4": {
      "type": "stdio",
      "command": "${PROBE:?}",
      "args": ["serve", "--log", "${LOGDIR:?}/cursor-delay.jsonl", "--label", "cursor delay4",
               "--initialize-delay", "4s"]
    },
    "probe-delay150": {
      "type": "stdio",
      "command": "${PROBE:?}",
      "args": ["serve", "--log", "${LOGDIR:?}/cursor-delay.jsonl", "--label", "cursor delay150",
               "--initialize-delay", "150s"]
    }
  }
}
EOF
```

手順（フラグの回で、§4.7 の自分で終わる回の後に。Claude Code は D2 の後。host ごとに。Codex は1回目の後に2回目。2回目は、1回目が約 10 秒で打ち切られたときだけ。5 の最後の項）:

1. その host の設定ファイルを、上のブロックで置き換える（§3 のターミナルで）。
2. 2つ目のターミナル（§4.7 の「準備: 2つ目のターミナル」。Cursor（IDE）なら §3 のターミナルでよい）で、見るログを決める。下は Claude Code の場合。Codex の1回目は `codex-delay.jsonl`、2回目は `codex-delay2.jsonl`、Cursor（IDE）は `cursor-delay.jsonl` に変えてから実行する。

   ```sh
   HOSTLOG="${LOGDIR:?}/claude-code-delay.jsonl"
   ```

3. host を起動する。Claude Code は、§3 のターミナルで、B と同じ環境変数を付けて起動する（runtime を `v2` に固定し、新しい版を尋ねる形にして、「3 秒」の決まりに当たりうる形で測る。D2 の後）。Codex は `cd "${CHECK:?}" && codex`、Cursor（IDE）は §4.3 の 2 のとおり `CHECK` を開く。trust と、3つの server（Codex の2回目は1つ）の承認（有効化）を許可する。Cursor では、この3つだけを有効にする。

   ```sh
   cd "${CHECK:?}" && MCP_SDK_GENERATION=v2 MCP_PROTOCOL_NEGOTIATION=auto claude
   ```

4. 起動したら、すぐに、2 で `HOSTLOG` を決めたターミナルで次のブロックを実行する（1行目で 170 秒待つ。`probe-delay150` が答える 150 秒の後まで）。待つ間に、host の画面を、起動から約 30 秒と約 2 分の2回見る（`/mcp` など。**プロンプトは送らない**）。`probe-delay150` がどう表示されるか（接続中、失敗など）、host のほかの操作（入力、`/mcp` を開くなど）ができるかを控える。

   ```sh
   sleep 170
   "${PROBE:?}" summary "${HOSTLOG:?}"
   ```

   遅らせる時間は、probe の起動からではなく、`initialize` の要求が届いた時から数える。host が server を遅れて起動した（Codex で最初の発言まで起動しない、など）ときは、170 秒では足りないことがある。`probe-delay150` の `initialize:` の行が `not answered, and no exit record: ... or still running` のままか、`initialize:` の行がまだないときは、このブロックをもう一度実行する。

5. 要約を読む（このログは、この回だけのもの）。
   - `probe-delay150`（label `<host> delay150`）の `initialize:` の行:
     - `requested X, answered Y after N ms (--initialize-delay)`: host は打ち切らずに N ms（約 150000）待ち、答えを受け取った。「150 秒以上待つ」と書く。ただし、`during the delay:` の行に `notifications/cancelled at +A ms` があれば、host は A ms で要求を取り消していた（probe を止めずに諦めた）。そのときは「A ms で取り消し、probe は止めない」と書く。
     - **`answered ... after N ms` でも、host が答えを受け取ったとは限らない。** host が、待つのを内部でやめ、probe を止めず、取り消しも送らなければ、probe は 150 秒後に答えを書き、要約は同じ `answered ...` になる。`messages` の行で、`initialize` の後に `notifications/initialized`（と `tools/list`）が続いているかを見る。続いていれば、host は答えを受け取った（「150 秒以上待つ」）。続いていなければ、host は答えを受け取る前に、probe を止めずに諦めていた可能性がある。4 で控えた画面の表示（失敗と出た時刻など）と合わせて、「N 秒より前に失敗と表示、probe は止めない」のように書く。`probe-delay4` も同じ。
     - `requested X, not answered: the host stopped the probe (<理由>) after waiting N ms`: host は N ms で打ち切った。`<理由>` が `stdin_eof` なら stdin を閉じた、`signal: terminated` などなら signal。
     - `requested X, not answered, and no exit record: killed between +A ms and +B ms after the request (...), or still running`: 要求の A〜B ms 後に SIGKILL で止められた（1 秒の幅）。または、まだ動いている（7 の `pgrep` で見分ける）。
     - `initialize:` の行がなければ、host は `initialize` を送っていない（`first message` と `messages` の行を見る）。
   - `during the delay:` の行: 待たせている間に届いたメッセージと、要求からの時刻（`no message arrived` なら、何も届いていない）。`server/discover` には、待たずに答えている（relay の案と同じ。メモの §10.2）。
   - `probe-delay4` の `initialize:` の行は、ふつうは `answered ... after 4000 ms (--initialize-delay)` 前後になる（受け取ったかは、上と同じく `messages` の行で見る）。打ち切られていれば、そう書く。
   - Codex の2回目（`startup_timeout_sec = 180`）で、キーが効いたかが分かるのは、1回目の `probe-delay150` が約 10 秒で打ち切られた（または、上の見方で、約 10 秒で諦めていた）ときだけ。1回目がすでに 150 秒待って答えを受け取っていたなら、2回目からは何も言えない（そう書く。2回目は省いてよい）。
   - 同じ label の、後のかたまり（`previous run:` の行つき）があれば、host は打ち切った後に起動し直した。新しい probe も、最初の `initialize` をまた遅らせる。起動し直しが続くなら、2つ目のかたまりを見たところで host を閉じ、そう書く。
   - `probe-nodelay` の `run` の時刻が、ほかの2つと同じころなら、host は server を並べて起動している。
6. Claude Code だけ: 3 の環境変数が probe に届いたかは、要約の `env values` の行に `MCP_PROTOCOL_NEGOTIATION` と `MCP_SDK_GENERATION` が出ているかで分かる。`/mcp` で、`probe-nodelay` と `probe-delay4` の詳細を開き、**Protocol** の行を比べる（§4.1 の A の 4）。`probe-nodelay` にあり、`probe-delay4` にないなら、「3 秒」の決まりに当たった。`probe-nodelay` にもないなら、この回からは言えない（probe は 2026-07-28 の server として答えないので、どの probe にも Protocol の行が出ないことがありうる【推測】）。
7. host を閉じる（Claude Code は `/exit`）。2 のターミナルで、残っていないかを見る。何も出なければ、残っていない。

   ```sh
   pgrep -lf "^${PROBE:?} serve "
   ```

   出たら、その host を閉じたかを確かめ、もう一度見る。host を閉じても残る probe は、§4.7 の手で止める回の 3 の形で止める（この回の probe は `--linger` を付けていないので、SIGTERM で終わる）。
8. cursor-agent（任意。Cursor（IDE）の回の後に、同じ設定のまま）: `probe-delay150` の tool の一覧を取り、返ってくるまでの時間と、出たものを控える。その後、`cursor-delay.jsonl` の要約で、時刻が新しい `cursor delay150` のかたまりを 5 のとおりに読む（IDE の回のかたまりとは、`run` の時刻で見分ける。そのかたまりの `previous run:` の行は、IDE の回の run を指していて、起動し直しではない）。

   ```sh
   cd "${CHECK:?}" && agent mcp list-tools probe-delay150
   ```

9. §6.1 に、host の版、起動のしかた（Claude Code は環境変数も）、置き換えた設定を書き、§6.2 の 20 に結果を書く。

全部の host を終えたら、§4.8 の (0) に進む（設定ファイルは §4.8 のものに置き換えるので、ここでは戻さない）。
