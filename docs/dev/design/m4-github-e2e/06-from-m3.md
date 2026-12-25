# 6. M3 から送られたもの

## 6.1 `hub.log` の量と回転（R15。D78。#60）

- 材料は2つ。S1 の E2E の1回の `hub.log` の大きさと、3.5 の呼び出しの数（1呼び出しあたりの増え方。既定のログのレベル Info。D40）。S3 の終わりの数日に、ユーザーがふだん使った後の `doctor` の `hub.log is <size>`（#60。使った日数とセッションの数も）。
- 回転を入れるか、入れるならどの形か（D78 の「採らなかった案」を含む）は、そのデータの後にユーザーが決める（§12.2）。M4 の P の中には入れない。

## 6.2 `doctor` の起動試験（R16。D79。J10）

**M4 では作らない（決定。2026-12-10。ユーザー。J10 = T3）。** D79 の起動試験は、M4 の後（M5 の前後か v2）に、あらためて決める。P3 はない。この節の下の T1（回収つき）の形と手間の見積もりは、そのときの材料として残す（§16.4 から指す）。下の文の「P3」は、そのときに作る PR を指す読みに置き換えて読む。

決める前の文: 作るかどうかは J10 でユーザーが決める（推奨は付けていない。T1 と T3 を、下の手間の見積もりで比べる）。この節は、T1（回収つき）を採る場合の形と、その手間を書く。T1 か T2 を採れば、その実装は P3 に入る（T2 の形は、採ったときに、この節に書き足す）。T3 なら P3 はなく、この節は M5 か v2 への申し送りになる（§16.4）。

**T1 の形（案）**

- 引数は、いまの CLI の形（名前が先、フラグはその後。README §8、`internal/cli/ops.go` の `parseOps`）に合わせて `mcp-repo-relay doctor <name> --start`。`<name>` は必須。**upstream だけを起動し、secret は解決しない**（`op` を呼ばない。承認は出ない）。`[inject.env]` が secret を参照していれば、起動せずに `error`（「この upstream は secret を env で受けるので、起動試験はできない」）。`args` は、config の検査が secret の参照をすでに断る【読んだ: `internal/config/validate.go` の `upstream.args` の検査（`${port}` だけを許す）】ので、`doctor` が見る必要はない。GitHub のプリセットは、secret を `[inject.headers]`（hub が要求に付けるもの）でだけ使うので、起動試験ができる。
- **回収の契約（hub と同じ記録の道に乗る）:**
  - `doctor` は、その key の state dir の `hub.lock` を、hub と同じ形で取る。取れなければ（hub が動いているか、起動の途中）、何も起動せずに `error` で断る（「この server の hub が動いている。`stop` の後にもう一度」）。動いている hub と、その記録には触らない。
  - lock を取った後、hub の起動と同じ手順で、前の記録を引き継ぐ（`meta.json` の upstream が `none` でなければ、`leftovers` に移す。M3 の §5.2〜§5.4 の道）。そのうえで、`meta.json` に、`doctor` のプロセスの pid と時刻を `hub_pid` と `started` として書き、upstream を `pending`（docker はコンテナの名前）→ `running`（pid）→ `none` と、hub と同じ順で書く（`upstream.StageRecord` の扱いも hub と同じ。記録できなければ、起動を失敗にする）。終わりに、upstream が `none` の `meta.json` を残す（ふつうに止まった hub と同じ形）。
  - **決まりの広げ:** いま記録を書くのは、relay が結びつけた hub だけ（D93）で、記録の調停（引き継ぎ、取り分け、書き込み）は `internal/cli` の hub の役の非公開の処理にある【読んだ: `internal/cli/hub.go` の `hubRecords`】。T1 は、D93 を「lock を持つ `doctor <name> --start` も書く」に広げる判断を要する（README §10 に新しい D。T1 を採るときに一緒に決める。M4 では T3 に決まった）。
  - **通常の終わり:** ready → 停止（`hub.StopBudget(kind)`）→ 後始末の確かめ（docker はコンテナが消えたこと）→ `none` を書く → lock を放す。各段を1行（`ok` / `error`）で出す。
  - **起動の途中の中断（SIGINT、SIGTERM、SIGHUP）:** `doctor` は、いまは signal を取り消しに変えない（変えるのは `logs -f` だけ【読んだ: `internal/cli/ops.go` の `runOps`】）。`--start` のときだけ、hub と同じく signal を取り消しにつなぎ、起動の途中でも upstream を止めて回収し、終了コード 2 で終わる。2回目以降の signal は、hub の D44 と同じく、回収が済むまで無視する（warn を1行出す。回収は `StopBudget` で区切られる）。**止まったことを確かめられなければ、記録は `pending` か `running` のまま残す**（下の「記録の状態ごとの扱い」）。
  - **記録の状態ごとの扱い（不変条件）:** `none` は、回収を確かめた後（exec は子の終わりを受け取った、docker はコンテナが消えたことを見た）にだけ書く。残った記録の扱いは、M3 の決まりと同じ向きで、**自動では signal を送らない**:
    - `pending`: 子の開始から記録（`OnSpawn`）までに `doctor` が死ぬと、記録に子の pid はない。「pid 不明」として扱い、signal を送らない。知らせと、手での回収の案内（下）だけ。docker は、記録のコンテナの名前で照らせる。
    - `running`: 記録の pid は、同じ記録から来たもので、そのプロセスを独立に見分けたものではない（pid の再利用がありうる）。手での回収を案内するのは、そのプロセスの開始の時刻と実行ファイルが記録と合うときだけで、ここでも自動では signal を送らない。
  - **SIGKILL（と、回収が上限で区切られて済まなかったとき）:** 記録が `pending` か `running` のまま残り、upstream（exec の子、docker のコンテナ）も残りうる。次にその key の hub（または `doctor <name> --start`）が lock を取ったとき、M3 の道で `leftovers` に引き継がれ、`ps`、`doctor`、`stop` の「may be left」の行と、次の hub の WARN で知らされる（知らせるだけで、回収はしない）。docker のコンテナは、`doctor` の「記録のコンテナ」の行で照らせる（記録の名前と key の label）。
  - **試験の個体の見分け方:** docker のコンテナには、ふつうの hub と同じ label（`mcp-repo-relay.server`、`mcp-repo-relay.key`）に加えて、試験の印の label（たとえば `mcp-repo-relay.role=doctor-start`）を付ける（`doctor` と `ps` の読みは key の label だけで選ぶので、増やしても読みは変わらない【推測。P3 で確かめる】）。exec の子には label がないので、記録（`hub_pid` が `doctor` のプロセスだった）だけが手がかり。記録の `hub_pid` のプロセスがもういなければ、M3 の残りの知らせのとおりに扱う。
  - **照らせないときの手での回収:** README §7 の「残った upstream」の行の手順（docker は、記録の名前と key で照らしてから ID で消す。exec は、`running` の記録の pid のプロセスの開始の時刻と実行ファイルが記録と合うことを、ユーザーが `ps` で照らしてから止める。`pending` の exec の子は、pid が分からないので、ユーザーが `ps` で探して判断する）。
  - **試験の間に、ほかのものから見える形:** `doctor` が lock を持ち、socket はない。
    - relay: lock が取れないので、「another session is starting」の行を出して、hub の socket を `StartBudget` まで待つ【読んだ: `internal/relay/start.go` の `start`】。試験が先に終われば、relay が lock を取って自分の hub を起動する。試験が `StartBudget` より長いと、relay は待ちの時間切れで失敗する。起動試験は ready（`ready_timeout`）と停止（`StopBudget`）で区切られるので、多くは間に合う見込みだが、試験の間にその server の relay を起動しない、と `doctor` の説明と出力の1行に書く【推測。P3 で、試験の長さの上限と照らす】。
    - `stop`: lock が持たれていて、socket に答えがないので、起動の途中の hub を待つ扱いになり、signal は送らない【読んだ: `internal/ops/stop.go` の `Stop` の説明】。試験は止まらない（止めるのは Ctrl-C）。`stop` が待ちの後に何と言うかは【推測。P3 で確かめる】。
    - `ps` と `doctor`: `meta.json` の `hub_pid` が生きているので、起動の途中の hub のように見える見込み【推測。P3 で確かめ、要れば `role` の印を読む行を足す（足すなら README §8 の変更）】。
  - **ふつうの hub の記録を壊さない:** lock を取れたときだけ書き、書くのは hub が起動のときに書くものと同じ形（引き継ぎを含む）。`meta.json` の形（版 1）は変えない。
- 手順: 定義を読む → secret を起動に使う upstream なら断る → docker は image の確かめ（既存の `CheckDockerImage`）、exec は持ち主の確認の自己試験（既存の `CheckOwnerSupport`）→ lock と記録の引き継ぎ → `upstream.StartDocker` / `upstream.StartExec` → ready（`ready_timeout`）→ 停止 → 後始末の確かめ → 記録を `none` → lock を放す。
- 外向き: github-mcp-server は、要求のない起動では GitHub に何も送らない見込み【推測】。起動試験は要求を送らない（ready の `GET` だけ）。
- **repo root:** `doctor` は `--root` を持たず、cwd で `git rev-parse` を実行する【読んだ: `internal/ops/doctor.go` の `Doctor`】ので、git の repo でない E2E の一時の root では動かない。本物の image で試す場所は2つある: (a) `doctor` に `--root` を足し（P3 の手間に入る。README §8 の「`--root` はない」を変える）、S1 の E2E の一時の root で、hub の後片づけの中で試す（§3.9）。(b) `--root` を足さず、S1 の中の #57、#58 のために作る使い捨ての git の repo（§3.7、§11.1）で、#57、#58 の後に、ユーザーが手で `doctor github --start` を1回実行する（起動試験は secret を解決しないので、その repo の定義のままでよい）。#57 はふつうの `doctor` を使う使い捨ての repo で行うので、`--root` は #57 のためには要らない。(a) が要るのは、T1 の試しを E2E の一時の root で行いたいときだけ。T1 を採る場合の推奨は (b)（CLI を変えずに済み、同じ S1 の中で試せる）。J10 の付け足し。
- テスト（(A)）: 偽の `docker` と偽 upstream で、各段の成功と失敗、secret を起動に使う定義で断ること、lock を取れないときに何も起動しないこと、記録の `pending` → `running` → `none`、前の記録の引き継ぎ、signal の中断で回収を確かめてから `none`、止まったことを確かめられないとき（偽物の停止の失敗）は `pending` / `running` を残して signal を送らないこと、テストの子を SIGKILL した後に、次の hub か `doctor` が `leftovers` に引き継ぐこと、後始末の失敗が `error` になること。`scripts/test-darwin.sh` と `--race`（プロセスを扱う変更。CLAUDE.md）。

**T1 の手間（見積もり【推測】）**

| 部分 | いまあるもの | 足す手間 |
|---|---|---|
| 起動の形の組み立て（実行のパス、port の選び方、`args` と env の展開、ready の既定、コンテナの名前と label） | `internal/hub` の非公開の処理（`prepare`、`execSpec`、`dockerSpec`、`expandArgs`、`expandEnv`、`containerName`、`containerLabels`）【読んだ: `internal/hub/run.go`、`internal/hub/run_docker.go`】。`StartBudget` と `StopBudget` は公開【読んだ: `internal/hub/budget.go`】 | 共有にする（`internal/hub` から secret なしの形を公開する関数を出す）か、`internal/ops` に同じ処理を持つ。共有なら、hub の起動の道のテストを壊さない形にする手間。同じ処理を持つなら、ずれる危険（D49 の案内、port の選び方）。推奨は共有 |
| lock と記録（引き継ぎ、`pending` → `running` → `none`、`StageRecord`） | hub の役の `OnUpstream` と、`internal/state` の記録の関数。記録の調停は `internal/cli/hub.go` の非公開の `hubRecords`。lock を取る道は relay と hub の役にある | `hubRecords` の調停を、`doctor` からも呼べる場所に移すか共有にする。D93 を広げる判断（上）。M3 の記録の決まり（M3 のメモの §3.1 の検査）に乗るので、新しい記録の形は作らない |
| signal と回収 | `internal/cli` は `logs -f` だけ signal を取り消しにつなぐ | `doctor <name> --start` に足す。2回目以降の signal は回収が済むまで無視する（hub の D44 と同じ形） |
| CLI | `parseOps` は `doctor` に名前だけを受ける | `--start`（と、(a) なら `--root`）、usage、README §8 |
| テスト | 偽の `docker`、偽 upstream、op のモック | 上のテストの全部。darwin での実行と `--race` |

- 合わせて、M3 の1つの PR（たとえば `stop` の PR）と同じくらいか、それより大きい【推測】。レビューの回数も、プロセスと記録を扱う PR と同じく数回を見込む。

## 6.3 `idle_timeout` の既定（R18）

- 材料は、S3 の終わりの日々の利用だけ。ユーザーが、idle の後の起動し直しで承認が出た回数（`hub.log` の idle の行と起動の行の数で数えられる）と、それが煩わしかったかを記録する。既定を変えるかは、その後にユーザーが決める（§12.2）。

## 6.4 起動し直しの上限（#51。D64）

- 材料は、S1 の #50（`respawns` の行。窓の外の古い行は書き直しで落ちるので、ちょうど1件増えるとは限らない）と、日々の利用の `hub.log`（hub が終わった理由）と `respawns`。github-mcp-server がふだんの利用で自分から落ちるかを見る。落ちなければ、上限は変えない（データの後にユーザーが決める。§12.2）。

## 6.5 idle の接続の 502（#52。D66）

- §3.7 のとおり、github-mcp-server v2.3.0 には idle の接続の期限がない見込み【推測。外の要約だけによる】。hub の 90 秒が先に閉じるので、D66 の競合は起きにくい見込み。S1 で、100 秒の間の後の呼び出しが通ることだけを見る。**これで分かるのは、hub が閉じた後の新しい接続の試しが通ることまで**で、idle の切断と要求が重なる競合そのもの（D66）は確かめない（重なる瞬間を作る手順ではない）。手順書の #52 の行は、この読みに合わせて直す（§15）。
