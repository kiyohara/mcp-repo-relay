# 9. slapex での試し（S3。設計メモ §7.2、J4）

**注（2026-12-23。README §10 の D106）: `scripts/manual/e2e/s3.sh` に替えた（[runbooks/s3.md](runbooks/s3.md)）。** 決まったこと:

- 行うのは、下の (甲) に当たる形だけ。場所は、slapex の作業フォルダでも worktree でもなく、スクリプトが作って終わりに消す、**使い捨ての複製**（remote なし）。複製の中の `github-op-integrated` を、読み取りだけの relay に差し替えるので、write のできる既存の server は、並んで動かない。
- 4つの host の全部で行う（Cursor も。ユーザーの `~/.cursor/mcp.json` は変えない）。
- 外向きを止めない例外は、この形に及ぶ。送る token は、E2E 用の PAT だけ。
- **確かめたことになるのは「slapex の設定の形で、4つの host から、relay ごしに read ができる」まで。** (乙)（slapex 自身のリポジトリに届くこと）は、移行のとき（README §13）に確かめる。
- 残る弱点: ユーザーの側の設定（user scope、plugin など）に、別の GitHub の server があれば、止められない。質問で server を名指しし、hub に要求が届いたか（`request_to_the_hub`。質問と関係のない要求でも進むので、弱い証拠）と合わせて読む。

**下は経緯として残す。このままでは実行しない**（「ユーザーが決める」とある点は、上のとおり決まった）。

**誰も実行していない下書き**（§7 の頭と同じ）。【本物の op】【本物のコンテナ】【外向きを止めない】【MCP host】。

- **確かめることは、2つに分かれる。混ぜて書かない:**
  - **(甲) slapex の作業フォルダを root にして起動した relay が、E2E リポジトリを相手に動くこと。** 参照は E2E 用の PAT（§7.1 の U3 と同じ）。host から、E2E リポジトリ（`kiyohara/mcp-repo-relay-e2e`）の PR、issue、CI の **read** ができるかを見る（J4 の F3 と (h2)）。下の 1〜6 は、この形。
  - **(乙) slapex のリポジトリそのものに届くこと。** slapex でふだん使っている PAT が要る。`CLAUDE.md` の「立ち会いの回の例外」は、送る token を E2E 用の PAT だけとしているので、**いまの例外の下では行えない。** (甲) が通っても、(乙) を確かめたことにはならない。
- **【ユーザーが決める】** (い) (甲) を行う。(ろ) (甲) の後に (乙) も行う（先に、`CLAUDE.md` の例外の文を改めることが要る。改めた後の手順は、下の 1〜6 の、参照と、頼む相手のリポジトリだけを替えたもの。結果に、相手の名前を書かない）。(は) 行わない（下の表に「行わなかった」と書く）。
- **slapex のリポジトリに、ファイルを作らない、変えない。** `init` を slapex の中で打たない。`.git/info/exclude` も触らない。定義は、リポジトリの外の、自分だけが読めるフォルダに置き、`--config` で渡す。コミットもしない（slapex へのコミットは、M5 の後。README §13）。slapex に既にある GitHub の server の設定は、そのまま残す。
- **Cursor（IDE と cursor-agent）は、既定を「未測定」とする。** ユーザーの Cursor の設定ファイル（`~/.cursor/mcp.json`）を変える手順（下の 2 と 6 の Cursor の所）は、行わない。ユーザーが選んだときだけ、S3 の前の PR で、戻しの手順と一緒に書き直す。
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
| Claude Code（2.1.337） | できた | できた | できた | 新しい承認なし。途中でログインの期限が切れ、`/login` の後に答えた |
| Codex（0.174.0） | できた | できた | できた | 新しい承認なし |
| Cursor（IDE。3.35.19） | できた | できた | できた | 承認 1 回（最初の host） |
| cursor-agent（2.0.13） | できた | できた | できた | 新しい承認なし |

**この表は、2026-12-23 の `s3.sh` の回**（(甲) の形。結果 §10）。質問は、閉じた PR の番号、issue #1 の状態、最後の workflow run の結論の3つで、答えがそろったことをユーザーが見た。`get_job_logs` の秒数は、質問に入れていないので、どの host でも未測定。(乙) は、移行のときに確かめる。
