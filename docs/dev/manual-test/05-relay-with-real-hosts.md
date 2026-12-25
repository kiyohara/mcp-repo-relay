# 5. relay と、本物の MCP host、本物の `git`、本物の upstream（M4）

M2 の relay のうち、自動テストで見られないもの（設計メモ [design/m2-relay.md](design/m2-relay.md) の §16 の「M4 への申し送り」）。自動テストは、偽の `git`、op のモック、偽 upstream、偽の `docker` で確かめている（README §12 の M2）。ここに挙げるのは項目と要点で、手順の細部（config、使う host の版、本物の `op` を呼ぶ順）は M4 で決めて、この節に書き足す。

**いつ行うか:** M4。relay を起動すると hub が起動され、config に `op://` の参照があれば、本物の `op` が呼ばれる。本物の `op` を呼ぶ項目（#45、#46、#50、#52、#51 の E2E で集める分と、上の #13、#16 を relay の形で行うとき）は、ユーザーの確認を得て、ユーザーが在席しているときに行う。#47〜#49 は key と `git` の振る舞いを見るだけなので、`[secrets]` のない config（§4 と同じく、ダミーの token を直接書く）で行う。`op://` のある config で行うなら、同じくユーザーの確認が要る。

## 決まり

- **本物の `op` は、ユーザーの確認を得てから呼ぶ**（CLAUDE.md）。token の値を、画面、ログ、記録に出さない。
- E2E リポジトリへの write を伴う手順は、ここには置かない（README §12 の M4 の E2E で扱う）。
- 終わったら、起動した hub を止める。M3 の版の relay が起動した hub は、リポジトリのフォルダで `mcp-repo-relay stop <name>` を実行して止める（README §8。下の §6 の #53）。`/_relay/stop` を受けない hub（M2 の版の hub など。`stop` は `cannot stop: ...` と終了コード 2 を返す）は、signal で止めるしかない。**記録か health の `pid` だけを根拠に signal を送らない**（pid は使い回されうる。404 の答えも、直前にその pid が health に答えたことまでしか示さない）。送ってよいのは、その手順で自分が起動した hub を、起動のときから特定していて、送る直前にも、起動の直後に控えた値と照らせたときだけ。起動の直後に、key、pid、開始時刻（`ps -p <pid> -o lstart=`。ローカルの時刻で、起動の前に `date` で控えた時刻の後であること）を控える。送る直前に、次がすべて控えと同じであることを確かめる: health が HTTP 200 で、その `key` と `pid`（`curl -s --unix-socket "<state dir>/hub.sock" http://hub/_relay/health`。socket が代わりの置き場所にあるときは、state dir の `socket-path` に書かれたパス）、`meta.json` があればその `hub_pid`、`ps -p <pid> -o lstart=` の開始時刻、実行ファイル（`ps -p <pid> -o comm=` が `mcp-repo-relay`）、`/usr/sbin/lsof -a -p <pid> -d 3 -Fin` の inode とパスが、その state dir の `hub.lock` のもの（hub は fd 3 で lock を持つ。README §6.2）。照らせたら、すぐに SIGTERM を1回だけ送る（SIGKILL は送らない）。最後の照らしの後にも、pid が使い回される隙間は 0 ではない。照らせなければ送らず、記録する。§6 の `notehub`、`hubcheck` は、この照らしの形。state dir は README §6.1。`hub.lock` は消さない。

**注（2026-12-23。README §10 の D106、D108、D109）: S3 の分の割り当てを変えた。** #45 は `scripts/manual/e2e/s3.sh`（[runbooks/s3.md](runbooks/s3.md)。下の案 (a) に当たる、本物の GitHub の server と E2E 用の PAT の、読み取りだけの形）。#47、#48 は、オーケストレーターが `scripts/manual/keys/run.zsh` で行う。#46 と #49 は行わない。#51 は、slapex の移行の最初の数日に送る。下の割り当てと、この注が食い違うときは、この注が正。

**M4 の回への割り当て（2026-12-16。設計メモ §11 の表。手順の変更を含む）:**

- **#50 と #52 は、S1 の E2E の環境の、端末の relay で行う（手順の変更）。** 元の手順（表の後の「経緯」）は host と本物の `op` で行う形だったが、S1 の `run.sh` の追加の段（#52 は `--wait-idle`、#50 は `--kill-upstream`。§7.2 の 5、§8.3 の 3）に替える。host からは行わない（どの項目も、ちょうど1つの回に入れる。設計メモ §11）。【本物の op】【E2E への write】【本物のコンテナ】【外向きを止めない】
- **#45〜#49 は S3。** #47 と #48 は、`[secrets]` のない定義（#34 の `selftest` の定義の形）で、端末から行える（本物の `git` を使う。E2E は `--root` を使うので、本物の `git` を呼ばず、#47 を兼ねない）。#49 は、Command Line Tools のない Mac がなければ「確かめられない」と書く。
- **【ユーザーが決める】#45 と #46 の server の定義（未決。オーケストレーターが聞く）。** 手順は、下の「#45、#46 の手順（S3）」。どちらでも、承認の回数と、2つ目のセッションが動いている hub を使うことは見られる。
  - **(b) 偽 upstream（既定の道）。** #34 の `selftest` の定義に、§1 の照合用の項目の参照を `[secrets]` で足し、`Authorization` をその参照にしたもの（【本物の op】だけ。本物の image も PAT も使わない。偽 upstream は `github_pat_` で始まる値を通す）。いま決まっている範囲だけで、そのまま行える。
  - **(a) read だけの github の定義。ユーザーの決定の後に限る。決定の前は行わない。** E2E 用の PAT の参照（【本物の op】【本物のコンテナ】【外向きを止めない】）。外向きを止めない例外を、いま決まっている項目の外へ広げるため。
- **#51 は、S3 の終わりの数日**（日々の利用。S1 の #50 の `respawns` は材料の1つ）。

## 確かめる項目

| # | 確かめること | 手順の要点 | 期待する結果 | 実測（版、日付） |
|---|---|---|---|---|
| 45 | 本物の MCP host から relay を起動して使う（Claude Code、Codex、Cursor（IDE）、cursor-agent のそれぞれ） | **M4 の手順（2026-12-23。README §10 の D106）: `scripts/manual/e2e/s3.sh`。** 下の「#45、#46 の手順（S3）」は経緯。以下は元の手順: **本物の `op`。先に確認し、ユーザーが在席しているときに行う。本物の host は、ユーザーが起動する。** リポジトリの host の設定（README §5.1 の例）に relay を書き、host から tool を一覧して、read だけの tool を1つ呼ぶ。続けて、同じリポジトリで2つ目のセッション（別の host でもよい）を開き、同じことをする | どの host でも tool が使える。1Password の承認は最初のセッションだけ（2つ目は動いている hub を使う）。host が渡す環境で state dir が分かれれば（README §6.1 の注意）、承認は2回になる。そのときは、どの host とどの host が分かれたかを記録する | 合格（`op` 2.42.0、2026-12-23。結果 §10）: 4 つの host の全部で、read の tool が使えた。承認は最初の host での 1 回だけで、後の 3 つは、動いている hub を使った（hub 1、コンテナ 1）。host は順に開いた（同時には開いていない）。state home は分かれなかった（`XDG_STATE_HOME` は、どの host からも渡っていない） |
| 46 | host が起動の途中で relay を打ち切っても、hub は起動を続け、次の relay がそれを使う（設計メモの C3。README §10 の D62） | **M4 の手順（S3）: 下の「#45、#46 の手順（S3）」。冷えた hub（動いていない状態）から始める。** 以下は元の手順: **本物の `op`。先に確認し、ユーザーが在席しているときに行う。本物の host は、ユーザーが起動する。** 承認ダイアログを出したまま、host の起動の待ちを超えるまで放置する（Codex は `startup_timeout_sec` を既定の 10 秒のままにすると当たる見込み）。host が relay を打ち切ったら承認し、host で server を起動し直す。各 host が何秒で打ち切るか、打ち切った後に自分で起動し直すかも記録する。hub の secret の解決には期限（既定 90 秒）があり、host の待ちがそれより長いと、hub の側が先に失敗しうる。下の「期待する結果」を確かめるのは、host が、その期限の中で relay を打ち切った回に限る（期限を過ぎた回は、何が起きたかを記録する） | 承認は1回。起動し直した relay は、動いている hub を使う（起動中なら `waiting for the hub for "<name>" that another session is starting` を出して待つ）。hub は1つ | 行わない（2026-12-23。README §10 の D109）。本物の host が何秒で打ち切るかは、未測定のまま。打ち切りの後も hub が起動を続けることは、自動テスト（`TestRelayEndWhileWaiting`。op のモック）が確かめている |
| 47 | 本物の `git` で、key が期待どおりか（worktree、サブフォルダ、submodule、symlink の root） | **`scripts/manual/keys/run.zsh` に替えた（オーケストレーターが実行する。2026-12-23）。** 元の手順: それぞれのフォルダを cwd にして、`--root` なしで relay を起動する（host から、または端末から。host から起動するときは、本物の host をユーザーが起動する）。できた state dir の key と、hub の数を見る | key は `git rev-parse --show-toplevel` が返すフォルダ（symlink を解いた realpath）で決まる。サブフォルダは repo root と同じ key、worktree は別の key（README §6.4）。submodule と symlink の root は、結果を記録する | 2026-12-23。合格（macOS 27.3.1、arm64、`git` 2.54.0、`6bda5b2`）。サブフォルダと、root への symlink は、root と同じ hub。worktree と submodule は、それぞれ別の hub。[results/m4.md](results/m4.md) の §9 |
| 48 | macOS の大文字と小文字を区別しないファイルシステムで、`--root` の書き方で key が分かれるか | **`scripts/manual/keys/run.zsh` に替えた（オーケストレーターが実行する。2026-12-23）。** 元の手順: 同じフォルダを、大文字と小文字だけが違う2つの `--root` で指定して、relay を起動する | 別の key、別の hub になるかを記録する（別の key なら hub が2つになる。壊れはしない。設計メモの §16 の「key のゆれ」）。直すかは、結果を見て決める。**分かっていること（2026-12-23）:** relay を `--root` の別の綴りで起動した hub は、同じ綴りの `--root` を付けないと、`stop` と `logs` で選ばれない（`doctor` には `--root` がない。`ps` と `stop --all` は root によらない）。`--root` を付けなければ、どれも `git` の出力から root を決めるので、食い違わない。綴りの食い違いで hub が起動を拒む不具合は、PR #102 で直した（README §10 の D110） | 2026-12-23。合格（macOS 27.3.1、arm64、`git` 2.54.0、`6bda5b2`）。`--root` の綴りが違えば、別の key、別の hub になる。`--root` なしなら、別の綴りで `cd` したシェルからでも、key は `git` が返すディスク上の綴りのもの。PR #102 の前（`0201f23`、macOS 27.3）は、4 つの形のうち 2 つで、hub が起動を拒んだ。[results/m4.md](results/m4.md) の §9 |
| 49 | Command Line Tools のない Mac で、relay が `/usr/bin/git` を呼んだときに何が起きるか | 本物の host は、ユーザーが起動する（`[secrets]` のない config でも要る）。GUI から起動した host（狭い PATH）から、`--root` なしで relay を起動する | 結果を記録する（Command Line Tools の案内のダイアログが出うる。推測。設計メモの §16）。`--root` を書けば、relay は `git` を呼ばない | 行わない（2026-12-23。README §10 の D109。条件に合う Mac がない） |
| 50 | 運転中に upstream が終わった後、tool を使ったときに承認が出て、成功する（D64） | **M4 の手順（2026-12-16。手順の変更）: S1 の `scripts/manual/e2e/run.sh` の `--kill-upstream`（§7.2 の 5、§8.3 の 3）で行う。** ハーネスが、ユーザーのシェルと hub の環境の `docker context show` を照らし、hub の記録のコンテナ（id、名前と key の label で、ちょうど1つ）を `docker kill` し、kill の前の hub が終わるのを約 10 秒まで待ってから、relay A から `tools/list` を送る（終わらなければ、送らずに不合格。この `tools/list` には期限がない）。承認がもう1回出る見込み【推測】。合格: `--kill-upstream: tools/list after the kill: answered (<ms> ms)` の全体の形（`answered with an error (<誤りの種類>) (<ms> ms)` は不合格）と `--kill-upstream: a new hub runs ...` の行と、`run.txt` の `extra kill-upstream passed`（§8.8）。実際に見たダイアログの数は、合否と別に書く。`respawns` は、承認の数の問いに答える前に、state のフォルダのファイルで読む（§8.3 の 3。`ps` には出ない）。追加の段は、§8.3 の 3 の条件がそろったときだけ走る。走らなければ `extra kill-upstream not-run` で、#50 は未実施。`respawns` は「1件増える」と言い切らない（右の「期待する結果」） | tool を呼んだときに承認が出て、承認すると成功する（その relay が残っていて、起動し直しの条件（README §6.3）を通ったとき）。今回が1件として `respawns` に記録される（窓の外の古い行は書き直しで落ちるので、行の数がちょうど1つ増えるとは限らない） | 合格（2.42.0、2026-12-23。結果 §6.1、§6.4）: 期待のとおり、承認がもう1回出て（確かめ直しの run で、合わせて 2 回）、答えが返り、新しい hub が1つ動いた。S1 の4回目は、kill の直後の要求が、終わる前の hub に届いて不合格だった（ハーネスの間合い。README §10 の D66 の注）。`respawns` の数は読んでいない |
| 51 | 起動し直しの上限（state dir ごと（同じ state home の中の key ごと）に 10 分に 3 回）の窓の長さと回数が、本物の upstream（github-mcp-server）の落ち方に合うか | **E2E で集める分は本物の `op` を呼ぶので、先に確認し、ユーザーが在席しているときに行う。日々の利用の分は、利用者がふだん使った後に、すでにある `hub.log` と `respawns` を読むだけで、この確認のために relay や `op` を動かさない。** M4 の E2E と日々の利用で、`hub.log`（hub が終わった理由）と `respawns` を集める | 窓の長さと回数を直すかを決める（D64 の限定。README §6.3） | M4 では行わない。slapex の移行の最初の数日に送った（2026-12-23。README §10 の D108、§13） |
| 52 | github-mcp-server が idle の接続を閉じる瞬間に要求が重なって、502（`upstream_unreachable`）が実際に起きるか（D66） | **M4 の手順（2026-12-16。手順の変更）: S1 の `scripts/manual/e2e/run.sh` の `--wait-idle`（§7.2 の 5、§8.3 の 3）で行う。** 追加の段は、§8.3 の 3 の条件がそろったときだけ走る。走らなければ `run.txt` に `extra wait-idle not-run` で、#52 は未実施（§8.8）。github-mcp-server v2.3.0 の HTTP server は `IdleTimeout` と `ReadTimeout` が 0（idle の接続を切らない）見込み（設計メモ §3.7。外の要約だけによる【推測】）で、hub の 90 秒が先に閉じる。ハーネスは、read だけの呼び出しの後に 100 秒あけ、`tools/list` を1回送る。合格: `--wait-idle: tools/list after the wait: answered (<ms> ms)` の全体の形（502 などは `answered with an error (<ms> ms)` になり、不合格）と、`run.txt` の `extra wait-idle passed`。分かるのは、hub が閉じた後の新しい接続の試しが通ることまでで、idle の切断と要求が重なる競合は確かめない（設計メモ §6.5） | 結果を記録する。起きるなら、送り直すか、hub の設定を見直すかを決める（D66 で採らなかった案） | 合格（2026-12-23。結果 §6.2）: 100 秒あけた後の要求に、答えが返った。502 は出ていない。左のとおり、競合そのものは確かめていない。送り直しは足さない（ユーザーの決定。D66 の注） |

**経緯（置き換わった、元の手順。行わない）:**

- #50: 本物の host から行う形だった。起動し直しの上限に当たっていないことを state dir の `respawns` で確かめ、hub が動いている間に upstream を終わらせ（docker ならコンテナを止める）、すでに hub につないでいた同じ relay（host のセッションを閉じずに）から、read だけの tool を呼ぶ。
- #52: github-mcp-server の HTTP server の idle の期限と、hub の側の期限（90 秒。`internal/hub/server.go` の `idleConnTimeout`）の短いほうを確かめ、同じ接続がまだ使い回される間隔で、本物の host から read だけの tool を呼ぶ形だった。hub の側が短ければ、hub が先に接続を閉じるので、競合は起きにくい。

## #45、#46 の手順（S3）

**注（2026-12-23。README §10 の D106、D109）: #45 は `scripts/manual/e2e/s3.sh` に替えた（[runbooks/s3.md](runbooks/s3.md)）。#46 は行わない。下は経緯として残す。このままでは実行しない。**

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
