# 13. PR の分け方

## 13.1 一覧

B6 = I2（2026-12-05 の決定）の形。最初の PR は、もう1本のメモの持ち主の確認（W0）。このメモの実装の PR は Q1〜Q5（Q5 は Q5a と Q5b の2本）と、実装の後の README の Q6。設計の判断を README に入れる R は、オーケストレーターが出す（§14.2）。「host の確認」の列は、MCP host の確認（C1〜C8。§0.8、§10）を待たずに進めるか、待つか。

| PR | ブランチ | 触るファイル | 依存 | host の確認 | 完了条件 |
|---|---|---|---|---|---|
| W0 | もう1本のメモの O0 `m2-ci-darwin-vet`、O1 `m2-owner-check-upstream`、O2 `m2-owner-check-hub`（O0 → O1 → O2 の3本。§14.2） | もう1本の §9.1（O0: `.github/workflows/ci.yml`、`scripts/dev.sh`、仕様 §14.2 の `check` の行。O1: `internal/upstream`。O2: `internal/hub`、`internal/cli` のテストと doc comment（フラグは触らない）、README の実装の後に正しくなる文、`docs/dev/manual-test/`） | - | **先に進める**（左右されない） | もう1本のメモ。**merge 済み（O0 は PR #42。2026-12-05。O1 は PR #46、O2 は PR #48。どちらも 2026-12-06）** |
| R | `m2-readme-decisions`（オーケストレーターが出す。§14.2） | `README.md` だけ（このメモの §15.1 と §15.4、もう1本の §10.4 の決定の記録の分） | 2本のメモの merge の後。実装の第1波（O0、O1、Q1）と並行 | **先に進める**（左右されない） | このメモの §15.1 と §15.4 の全部と、もう1本の §10.4 の R の分。ユーザーの merge の確認が要る。**merge 済み（PR #43。2026-12-05）** |
| Q1 | `m2-state` | `internal/state/`（`doc.go` を置き換え、`state.go`、`lock.go`、`socket.go`、`respawns.go`）、`internal/testutil/fakegit/`（新規）、`docs/dev/test-doubles/`（偽の `git` の節） | なし。**W0 と並行してよい** | **先に進める**（作りは左右されない。ただし state dir の置き場所の決め方は、C6 しだいで小さく直すことがありうる。§4.3。B6 に添えた但し書き。C6 の結果（2026-12-06）では直さない。オーケストレーターの判断。§14.2） | §3.1 の宣言、§4、§12.3 の `state` の行。**merge 済み（PR #44。2026-12-06）** |
| Q2 | `m2-hub-relay-hooks` | `internal/hub/`（`run.go`、`run_docker.go`、`server.go`、`socket.go`、`budget.go`（新規））、`internal/cli/hub.go`、式の部品の定数を公開する `internal/secret/op.go`、`internal/upstream/upstream.go`、`docker.go`（§13.3 の Q2）。B8 = H1 の `Connection: close` もこの PR | **Q1 と O2 の merge の後**（O2 とは同じファイル。Q1 の `state.MaxConfigBytes` と `TryLock` を使う） | **先に進める**（左右されない） | §3.4、§12.3 の `hub` と `cli`（hub のフラグ）の行、B8 のテスト。**merge 済み（PR #49。2026-12-06）** |
| Q3 | `m2-relay-proxy` | `internal/relay/`（`doc.go`、`proxy.go`、`message.go`、`sse.go`、`errors.go`、`main_test.go`、`proxy_test.go`。Q4 より先なら `types.go` も。実績（PR #60）では、`main_test.go` と `types.go` は変更なし） | Q2（定数）と、**host の確認の結果**（C1 と C2 の結果が出れば始めてよい。場合 4 ならユーザーの判断の後。オーケストレーターの読み。§13.3 の Q3） | **待つ**（`server/discover` に返す code（§10.2）と、§6.1 の読む範囲が、host が最初に送るものに左右される。Q7 が増えるのは、場合 4（§10.3）でヘッダを作ると決めたときだけ）。**2026-12-06 に C1 と C2 の結果が出て、待ちは終わった**（場合 2。code は `-32601`。Q7 は増えない。§10.3） | §6、§7、§10.2、§12.3 の `relay`（中継）の行。**merge 済み（PR #60。2026-12-07。§13.3 の Q3）** |
| Q4 | `m2-relay-start` | `internal/relay/`（`start.go`、`start_test.go`、package 専用の hub の役、`types.go`（§3.2 の `Options`、`Kind`、`Error`。Q3 と共有）） | Q1、Q2。Q3 と並行してよい（共有のファイルの扱いは §13.3 の Q4） | **先に進める**（C3 で作りは変わらない） | §5、§12.3 の `relay`（起動）の行。**merge 済み（PR #52。2026-12-06）** |
| Q5a | `m2-relay-cli` | `internal/cli/`（`cli.go`、`relay.go`（新規）、`main_test.go`、`relay_test.go`）、`cmd/mcp-repo-relay/main.go`、`internal/relay/relay.go`。実績（PR #62）は §13.3 の Q5a | Q3、Q4 | **待つ**（中身は左右されないが、Q3 に依る。待つのは、host の確認ではなく Q3 の実装の PR）。Q3 は 2026-12-07 に merge され（PR #60）、待ちは終わった | §3.3、§3.5、§9、§12.1（「運転中に hub が終わる」は、起動し直さずに終了コード 3 で終わることを見る。実績の `TestRelayLostHub` は、次の要求への error（`-32603`、`hub_unavailable`）、stderr の「does not start it again」、`op read` が1回のままであることも見る。「起動し直しの上限と口 (iii)」は Q5b）、§12.2。**M2 の完了条件のテストが Linux と macOS（`--race`）で通る**。**merge 済み（PR #62。2026-12-07。§13.3 の Q5a）** |
| Q5b | `m2-relay-respawn` | `internal/relay/relay.go`（と、そのテスト）、`internal/cli/relay_test.go`。実績（PR #64）は §13.3 の Q5b | Q5a | **待つ**（中身は C8 に左右されないが、Q3 に依る。待つのは、host の確認ではなく Q3 の実装の PR）。Q3 は 2026-12-07 に merge され（PR #60）、Q3 の待ちは終わった（Q5b は Q5a を待つ）。Q5a も 2026-12-07 に merge され（PR #62）、待ちは終わった | §8、§12.1 の「運転中に hub が終わる」と「起動し直しの上限と口 (iii)」の行。**merge 済み（PR #64。2026-12-07。§13.3 の Q5b）** |
| Q6 | `m2-readme` | `README.md`、`docs/dev/manual-test/` | Q5b の後。host ごとの行は、host の確認の結果の後。Q5b は 2026-12-07 に merge され（PR #64）、Q5b の待ちは終わった | **一部が待つ**（§15.3 の行） | §15.2 と §15.3 の全部。**merge 済み（PR #67。2026-12-07。§13.3 の Q6）**。「host の確認」の欄の「一部が待つ」は、はじめの計画。実績は、host ごとの行を分けずに入れ、結果のない分の一部は「まだ測っていない」「まだ確かめていない」と書いて merge した（§13.2） |

- host の確認の結果が出たら: 場合 1〜3（§10.3）は、Q3 の定数（§10.2）を決める。場合 4 なら、Q3 の前に、ヘッダを作るかをユーザーが決める。Q7 `m2-relay-mcp-headers` が増えるのは、場合 4 で「作る」を選んだときだけ（§6.1 の範囲の変更）。C6 で state dir の置き場所の決め方を直すことになれば、Q1 の後の小さな PR（Q1 の前なら Q1 の中で）。**結果（2026-12-06）:** 場合 2。定数の code は `-32601` で、Q3 の実装の前に、オーケストレーターが決めた（§10.2、§14.2。前の版は「Q3 の中で決める」）。Q7 は増えない。C6 では state dir の決め方を直さない（オーケストレーターの判断。§14.2）。

## 13.2 波

B6 = I2 の形。host の確認を待たずに進めるのは、第1波から第3波の Q4 まで。

- **第1波（並行）:** O0、O1、Q1（取り決めの「実装の第1波」。§14.2）と、R（2本のメモの merge の後）。W0 の merge の順は O0 → O1 → O2。**O1 の着手は O0 の merge を待たない。O1 の merge は O0 の後**（O1 の完了条件が、O0 の足した darwin の検査に依るため。もう1本の §9.1、§9.3。O0 が入る前の作業中は、O1 が同じ検査のコマンドを手で回す）。
- **第2波:** O2（O1 の後）。続けて Q2（Q1 と O2 の merge の後。必須の条件。§13.3 の Q2）。
- **第3波:** Q4（Q1、Q2 の後）。Q3 は、Q2 の後で、host の確認の C1 と C2 の結果が出てから（場合 4 なら、さらにユーザーの判断の後。オーケストレーターの読み。§13.3 の Q3。確認が早く済めば、Q4 と並行）。C1 と C2 の結果は 2026-12-06 に出て、場合 4 ではなかったので、Q3 の確認の待ちは終わった。
- **第4波:** Q5a（Q3、Q4 の後）。M2 の区切りとして、`scripts/test-darwin.sh --race` の全 package を通す。
- **第5波:** Q5b（Q5a の後）。もう一度 `--race` の全 package。
- **最後:** Q6（Q5b の後）。host ごとの行（§15.3）は、その行の確認の項目の結果の後（結果が出そろう前に Q6 を出すときは、host ごとの行だけを後の小さな PR に分けてよい）。→ Q6 は、M2 の実装の PR（Q1〜Q5b）のすべての後に merge された（PR #67。2026-12-07）。host ごとの行は分けず、Q6 に入った。結果がまだない項目の一部（C3 の Claude Code と Cursor の打ち切り、サブフォルダと worktree の cwd など）は、README に「まだ測っていない」「まだ確かめていない」と書いた（§15.3 の各行の印）。
- `go.mod` は変えない（新しい依存はない。flock、setsid は `syscall`）。このメモの PR は、`.golangci.yml` と CI の workflow を変えない（B5 = 足さない。darwin の vet と lint は、もう1本の O0 が CI と `check` に足す）。
- 1つの PR が大きすぎないように、中継（Q3）と起動（Q4）を分け、cli の入口と完了条件のテスト（Q5a）と、運転中の起動し直し（Q5b）を分けた。Q3 は、テストの量が一番多い見込み。Q3 を待つ間に Q1、Q2、Q4 が進むので、確認がその間に済めば、待ちは生じない（確認の前の見込み。C1 と C2 の結果は 2026-12-06 に出た）。

## 13.3 PR ごとの決まりと、任せる点

実装のワーカーは、下の「共通の決まり」と、自分の PR の節を読めば足りるように書いた（節が指すこのメモの節は読む）。

**共通の決まり**
- このメモの PR（PR #37）を main に入れてから依頼する。実装の PR は、このメモを触らない。§3 の契約や、ここに書いた決まりを変えたくなったら、実装の前に報告する。
- 決まったこと（§14.1。B1 = L1、B2 = K1 と K1b、B3 = N1、B4 = P1、B5 = 足さない、B6 = I2、B7 = F1、B8 = H1、もう1本の判断点 1 = (a)、2 = (a)、3 = (a)、7 = (e)、8 = (a)）と、口 (iii)＋(iv)（§14.2）は、実装の PR では変えない。採らなかった案（§14.4）を実装しない。
- エラーの文言、コメント、スクリプトの出力は英語。relay が書くもの（stderr、`relay.Error` の文言、relay が作る JSON-RPC の error）に、本文、ヘッダの値、hub か upstream が決められるバイト列、外の package のエラーの文言、config の値（`[inject.*]` の値、`args`）を入れない（§3.2）。公開する名前には doc comment を書く。
- テスト: 本物の `op`、`docker`、`git` に届かないこと（名前で実行する前に、解決先が代役であることを確かめる。CLAUDE.md、§12.2）。ダミーの token は `github_pat_dummy` で始める。socket と lock は `t.TempDir()` の下（§12.2 の短いフォルダの例外を含む）。時間に頼らない（§12.4）。
- `scripts/dev.sh check` を通す。実装の PR（Q1〜Q5b）は、`scripts/test-darwin.sh` を、§12.5 のとおり `--race` も付けて通す（どれも socket、lock、プロセスのどれかを扱う）。R と Q6 は README と文書だけなので当たらない。作者とは別のワーカーがレビューする。
- 下の「任せる」は、担当者が決めてよい点。決めた内容は、PR の本文に1行ずつ書く。

**W0（もう1本のメモの O0 → O1 → O2）**
- 中身はもう1本のメモの §9 が正本。O0 は CI の workflow の変更（darwin の vet と lint を Linux の CI と `check` に足す。判断点 8 = (a)）。O1 は `internal/upstream`（判断点 7 = (e) で、`exec.go` が子を `Setsid` で起動する）。O2 は `internal/hub`、`internal/cli` のテストと doc comment、README の実装の後に正しくなる文、`docs/dev/manual-test/`。O2 は cli のフラグを触らない（判断点 7 = (e) で、足すフラグがない）。
- このメモに関わる点: O1 が `upstream.OwnerCheckBudget`（1 秒）を公開する（Q2 の `StartBudget` が使う）。O2 が `X-Relay-Error: upstream_not_verified`（502）を足し、運転中の確認の失敗で hub が止まるときに、`level=ERROR` の固定の行（`the upstream was stopped because its port could not be verified`。属性なし）を出す（口 (iii) の契約。§8。もう1本の §6.3 の 4）。O2 と Q2 は `internal/hub/run.go`、`server.go` を両方が触る（`internal/cli/hub.go` も、O2 の doc comment の分だけ小さく重なる。Q2 は README を触らない）ので、Q2 は O2 の後。B8 は Q2 に入れ、O2 には入れない。O0 は、このメモの PR とファイルが重ならない。

**R（`m2-readme-decisions`。オーケストレーターが出す。§14.2 の取り決め）**
- 触るファイル: `README.md` だけ。依存: 2本のメモの merge の後。実装の第1波（O0、O1、Q1）と並行。
- 中身（2本のメモの決定の記録の全部を、1本の PR で）: このメモの §15.1 の全部（D14、D16、D26 の文面と参照、§12 の M2 の「着手の前に」と応答を読むときの決まりとランナーの行、§11-6、§11-10）と、§15.4 の判断（§10 に足す）。もう1本のメモの §10.4 のうち R の分（D-OC1〜D-OC7、D53 の末尾の参照、§12 の M2 の持ち主の確認の前提の文、§11-10 の darwin の vet と lint の文）。実装の後の記述（このメモの §15.2、もう1本の O0、O2 の分）と、host の確認の後の記述（§15.3）は入れない。
- 決まり: §10 の判断の番号は、R が全部振る（2本のメモの仮の名前は使わない）。決まったことを、実装が済んだ事実のように書かない（「M2 で入れる」の形）。§11-10 は2本のメモが別々の文を出しているので、1つの項にまとめる（閉じない。ランナーに触れる文案（D-OC7 を含む）は、ランナーの話が閉じたように読めない形にする。§15.1）。README の lock を扱う手順の節（§4.3、§6.2）は、本文を書き換えず、「M2 で変わる」の1行を添えるだけ（§15.1。本文は Q6。→ Q6（PR #67。2026-12-07）が本文を書き換え、この1行を外した。§15.2 の §4.3 と §6.2 の行）。PR の本文で、ユーザーの merge の確認が要ること（D53 の前提と守りの外、D14 の文面、終了コード 3 の意味、lock を hub に引き渡す判断（README の lock を扱う手順が M2 で変わる））を明示する。

**Q1（`m2-state`）**
- 触るファイル: `internal/state/`（`doc.go` を置き換え、`state.go`、`lock.go`、`socket.go`、`respawns.go`。分け方は任せる）、`internal/testutil/fakegit/`（新規。偽の `git` の sh のスクリプトと、解決先を確かめる `RequireFirstInPath`。Q5a の cli のテストも使うので、package 専用にしない）、`docs/dev/test-doubles/`（偽の `git` の節を末尾に足す。既存の節の番号を変えない）。
- 依存: なし（`procenv` は main にある）。W0 と並行してよい。host の確認を待たない。
- 完了条件: §3.1 の宣言のとおり（`RespawnsWithin` と `RecordRespawn` を含む。使うのは Q5b）、§4、§12.3 の `state` の行。Linux と macOS（`--race` を含む）。
- 決まり: §3.1 の宣言と規則。自分のプロセスの環境を読まない。`git` の文言をエラーに入れない。偽の `git` は名前で実行する前に解決先を確かめる。テストの lock の持ち主は、子のプロセス（テスト用バイナリの役）で作る（同じプロセスの中の flock は、別の fd でも、OS によって振る舞いが違いうる【推測。macOS は flock を記述ごとに持つので同じ結果の見込み】）。`respawns` の数え方と書き直し方（未来の時刻と読めない行は窓の中、書くときに窓より古い行を落とし、読めない行を now の行に置き換える）は §8 の K1b の細部。
- 但し書き（B6 = I2）: state dir と socket の置き場所の決め方（`Home`、§4.4）は、host が relay に渡す環境（C6）しだいで、後から小さく直すことがありうる（§4.3）。作りは変えない。
- 任せる: ファイルの分け方、エラーの文言、`start-failed` と `respawns` の1行の書式。

**Q2（`m2-hub-relay-hooks`）**
- 触るファイル: `internal/hub/`（`run.go` の `RunOptions`、`run_docker.go` の label、`server.go` の定数の公開と `Health.Key` と入口の断りの `Connection: close`、`socket.go` の `SocketPathLimit`、`budget.go`（新規））と、そのテスト、`internal/cli/hub.go`（フラグ）と、そのテスト。式の部品の定数を公開する `internal/secret/op.go`、`internal/upstream/upstream.go`、`docker.go`（下の「式の部品の定数」。名前の公開だけ）。
- 依存: Q1 と O2 の merge の後。O2 とは同じファイル（`run.go`、`server.go`）を触る。Q1 の `state.MaxConfigBytes`（`--config-stdin` の上限。§3.4）と、`--lock-fd` のテストの `TryLock`（§12.3）を使う（(A。レビューの後)。Codex のレビューの B-1）。host の確認を待たない。
- 完了条件: §3.4、§12.3 の `hub` と `cli`（hub のフラグ）の行。前景の hub（フラグなし）は M1 と同じに動く（既存のテストがそのまま通る）。B8 のテスト（下）。
- 決まり: §3.4。`--lock-fd` の fd に close-on-exec を立てるのは、`hub.Run` を呼ぶ前（op や docker を起動する前）。`--config-stdin` で読むのは cli（`hub.Run` は `ConfigData` を受けるだけ）。`StartBudget` は exec のときに `upstream.OwnerCheckBudget` を足し、`ready_timeout` は1回分（もう1本の判断点 1 = (a)）。
- **B8 = H1（入れる。急がない。§14.1）:** hub が本文を読む前に断る応答（404、405、415、503 `shutting_down`、503 `upstream_exited`）のうち、本文のある要求（`Content-Length` が 0 でないか、chunked）への応答にだけ `Connection: close` を付ける（調査 `docs/dev/investigation/m1-hub-entry-refusals.md` の案 (b)）。本文のない断りは keep-alive のまま。413 の close は M1 のまま。テストは `TestBodyLimit` の chunked の場面と同じ形で、本文の途中で止まったクライアントに印つきの応答が届くことと、本文のない断りでは接続が続くことを、時間に頼らずに見る。引き換え: close を無視して続けて書くクライアントの次の要求は、応答なしで切れる（upstream には届かない。Go は pipeline しない）。クライアントが自分で keep-alive を切ったときの `EPIPE` は、この直しでは直らない（relay は keep-alive を切らない。§6.3）。O2（持ち主の確認）の範囲を広げないために、Q2 に入れる（§14.2）。
- **式の部品の定数（(A。レビューの後)。Codex のレビューの B-3。前の版の「公開するか写すかは任せる」を決めた）:** `StartBudget` と `StopBudget` の部品のうち、ほかの package の非公開の定数は、Q2 がその package で公開する（値は変えない。写さない）。main で非公開のものは、`secret` の `defaultKillGrace`（2 秒。`op` を止めるときの SIGTERM から SIGKILL まで）と `pipeGrace`（1 秒。起動の式の「2×KillGrace + 1s」の 1 秒。`op.go` の `WaitDelay: grace + pipeGrace`）、`upstream` の `dockerCommandTimeout`（10 秒。`docker image inspect` の上限）、`defaultStopGrace`（5 秒。停止の式の既定の猶予）、`cleanupMargin`（10 秒。exec の後始末）、`dockerCleanupMargin`（30 秒。docker の後始末）【読んだ: main と同じ worktree のコード。`pipeGrace` と `defaultStopGrace` は Codex の最後の確認の 1 で足した】。`hub` の中の部品（`defaultSecretTimeout` など）は `hub` の定数のまま使う。`upstream.OwnerCheckBudget` は O1 が公開する。写さない理由: `hub` のテストから、ほかの package の非公開の定数の値を確かめられない（§12.3 の「部品の定数から計算した値と一致」が書けない）。触るファイルに `internal/secret/op.go`、`internal/upstream/upstream.go`、`internal/upstream/docker.go` が加わる（O1 も `upstream.go`、`docker.go` を触るが、Q2 は O2 の後なので、順番の上の衝突はない）。
- 任せる: `StartBudget` の実装の置き場所（`budget.go` の中の形）、公開する名前（`Default` を付けるなど。値と意味は変えない）。

**Q3（`m2-relay-proxy`）**
- 触るファイル: `internal/relay/`（`doc.go`、`proxy.go`、`message.go`、`sse.go`、`errors.go`（§7.4 の JSON-RPC の error だけ。§3.2 の `Options`、`Kind`、`Error` は Q4 の `types.go`。Q3 が先なら同じ中身で持つ。§13.3 の Q4）、`main_test.go`、`proxy_test.go`）。`doc.go`（main にある。更新する）、`main_test.go`、`types.go` の扱いは、§13.3 の Q4 の「共有のファイル」。実績（PR #60）では、`main_test.go`（新しい役が要らなかった）と `types.go`（そのまま使った）は変更なし。
- 依存: Q2（定数）と、**host の確認の結果**（B6 = I2。Q3 の中身を左右するのは C1、C2）。
- **始める条件（オーケストレーターの読み、2026-12-05。レビュー役の意見と同じ。決定（B6 = I2）の一部ではない。§14.2）:** 手順書の最小限の回で C1 と C2 の結果が出れば、始めてよい。場合 4（§10.3）なら、Q3 の前にユーザーの判断を待つ。ほかの C は Q3 の中身を変えない（C3、C4、C5、C8 は README の案内、C6 は Q1）。C7 が変えうるのは §6.7 の stdin の終わりの待ち（1 秒）の定数で、後から直せる。
- 完了条件: §6、§7、§10.2、§12.3 の `relay`（中継）の行。hub は起動しない（テストの中の `hub.Server`）。hub につながる前に行を貯め、`server/discover` はその場で扱い（§6.2、§10.2）、つながったら貯めた行を順に送る形（§6.2、§5.5 のうち中継の分。(A。レビューの後)。Codex のレビューの B-4。つながる時を差し替えられる形で確かめる）。
- 決まり: §6、§7（本文を書き換えない、読む範囲は §6.1 の表だけ）、§10.2（`server/discover` の code と message は relay の定数1か所。値は `-32601` で確定（2026-12-06 の確認の結果は §10.3 の場合 2。前の版は「値は確認の結果（§10.3 の場合 1〜3）で決める。場合 4 なら、Q3 の前にユーザーの判断を待つ」））。stdout は1つの writer。stderr とエラーに出さないもの（§3.2）。keep-alive を切らず、応答を待たずに本文を送り切る（§6.3）。送り直しは §7.5 だけ（`upstream_unreachable` と `upstream_not_verified` は送り直さない。B4 = P1）。
- 任せる: 要求ごとの goroutine と、待っている `id` の持ち方。SSE の読みの内部（`bufio` の使い方）。error の `message` の文言。
- **host の確認の結果（2026-12-06）と、Q3 の前の決め（§14.2）:** 場合 2 で、`server/discover` に返す code は `-32601`（§10.2、§10.3）。中継と `Run` の間は非公開の口 `connect func(ctx context.Context, respawn, session bool) (string, error)` で、中継は session の有無を渡すだけで、自分では打ち切らない（Q5b の範囲）。`connect` が失敗したときの `data.reason` は、session があれば `session_lost`、なければ `hub_unavailable`（ほかの失敗は §7.4 の表のまま）。`server/discover` を含む batch と、`id` のない `server/discover` は §10.2。~~口の名前や形は Q3 の PR で変わりうるので、Q3 の PR の本文が正。~~
- **merge 済み（PR #60。2026-12-07）。確定した形:** 中継は `internal/relay/proxy.go` の非公開の `proxy`。`newProxy(o Options, connect connectFunc)` で作り、`(*proxy).run(ctx) error` を1回呼ぶ。口は `type connectFunc func(ctx context.Context, respawn, session bool) (string, error)`（hub の socket のパスを返す）。`connect` が返した `*Error` は、そのまま `run` が返す（`*Error` を含まないエラーは KindStart に置き換える。親の `ctx` が終わっていれば nil。§13.3 の Q5a）。Q3 の実装の中で決めたこと（D8、P7）と、PR #60 の本文の外で決めたこと（Q5a の前の決め、M3 で見直す2件）は §14.2。§6、§7、§10.2 には、実装で分かった読みを「Q3 の実装で分かった（2026-12-07）」の印で足した。

**Q4（`m2-relay-start`）**
- 触るファイル: `internal/relay/`（`start.go`、`start_test.go`、package 専用の hub の役、`types.go`）。`doc.go` と `main_test.go` の扱いは、下の「共有のファイル」。
- **共有の宣言（(A。レビューの後)。Codex の試しのレビューの 3 と、Codex のレビューの B-2）:** §3.2 の `Options`（全部の欄）、`Kind`（`KindPrecondition`、`KindStart`、`KindLost`）と `Error` は、Q4 が `internal/relay/types.go` に、§3.2 の宣言のまま入れる（差し込み口が `*relay.Error` を返し、起動が `Options.HubCommand` などを使うので、Q4 だけでコンパイルできるように）。`Run` は入れない（Q5a）。Q3 も `Options`（`Stdin`、`Stdout`、`Stderr` など）を使う。Q3 の `errors.go` は、relay が作る JSON-RPC の error（§7.4）だけを置き、これらを宣言しない。Q3 が Q4 より先に要るときは、`types.go` を同じ中身で持ち、後に merge するほうが合わせる。欄の型（`config.Kind`、`*state.Dir`）は main と Q1 にあるので、Q3 と Q4 のどちらが先でもコンパイルできる（Q3 も Q2 を通して Q1 の後）。
- **共有のファイル（(A。レビューの後)。Codex のレビューの A-4 と、最後の確認の 3）:** Q3 と Q4 が共有するのは3つ。`doc.go` は main にすでにある（M0 の骨組み）ので、先に入るほうが更新し、後のほうは必要なら書き足す。`main_test.go`（`TestMain`）と `types.go`（上の共有の宣言）は、先に入るほうが足し、後のほうは既存の `TestMain` に自分の役（Q4 の package 専用の hub の役）を足し、`types.go` の宣言をそのまま使う（2つ目の `TestMain` も、同じ型の宣言も作らない）。
- 依存: Q1、Q2。Q3 と並行してよい（共有のファイルは上の3つ）。host の確認を待たない。
- 完了条件: §5、§12.3 の `relay`（起動）の行。**Q4 単独で確かめる範囲（(A。レビューの後)。Codex のレビューの B-4）:** lock の取り方と引き渡し、health の読み方、stale の片づけ、hub の spawn、ready を待つ、時間切れ、起動の失敗（`start-failed`、`hub.log` から写す行、終了コードの対応）、差し込み口、待っている間の取り消し（`ctx` の取り消しで、hub を止めずに戻る）。起動の結果は、呼ぶ側（Q5a の `Run`）に返すところまで。
- **Q4 の外に置くもの（(A。レビューの後)。同じく B-4）:** §5.5 の「待っている間も stdin を読み、`server/discover` には hub を待たずに答える。ほかの行は貯めて、つながったら順に送る」は、Q3 の中継（§6.2、§10.2）と Q5a の結合で確かめる（Q3 は貯める形と `server/discover` の即答、Q5a は起動の待ちと組み合わせた形。§12.1 の「`server/discover`」と「待つ間に relay が終わる」の行）。§5.7 の「host に送った要求には §7.4 の error を返してから終わる」は、error の形は Q3（§7.4）、起動の失敗と組み合わせた形は Q5a（§12.1 の「起動の失敗」の行）。
- 決まり: §5 の全部（上の「Q4 の外に置くもの」を除く）。lock は hub に引き渡す（B1 = L1。§5.1。`--lock-fd 3`、`hub.lock` を誰も消さない）。lock が取れたら stale（§5.6）。起動の失敗は `start-failed` に書き、待っていた relay も失敗で終わる（B7 = F1。§5.7、§5.8）。hub は必ず `Setsid` で起動する（切り離しのため。§5.3）。hub に signal を送るのは §5.5 の時間切れだけ。
- **Q5b の差し込み口（(A。レビューの後)。2026-12-05 の決定の差分のレビューの推奨 R3）:** 運転中の起動し直しの前の検査（§8 の口 (iii) と上限。Q5b）を差し込める非公開の口を置く。口は、lock を持った状態で呼ばれ、起動してよいか、だめなら返す `*relay.Error`（断ると決めたときは KindLost、決めるために要る state を読めない、書けないときは KindPrecondition。§8 の「口の中の順番と戻り値」）を返す形（関数の欄など）（前の版は「`*relay.Error`（KindLost）」だけ。Kind の分け方は、オーケストレーターが 2026-12-07 に決めた。PR #64 のレビューの C1）。Q5b は `start.go` を触らずに、この口に検査を入れる（実績: PR #64 は `start.go` の `allowStart` のコメントだけを、上の Kind の分け方に合わせて直した。オーケストレーターの許可。§13.3 の Q5b）。最初の起動（その relay がまだどの hub にもつながっていない）か、運転中の起動し直しかを、口に渡す。
- **口の位置（(A。レビューの後)。再レビューの推奨 N2）:** §5.5 のループの、`TryLock` が取れた後の `start-failed` の確認と health の確かめ直しの後、stale な socket を消す前（§5.5 の擬似コード）。前に置かない理由: ほかのセッションの起動が失敗した直後（F1 で終わるべき場面）に、起動し直しの記録を書かないため。口が「だめ」を返したら、lock を放し、`start-failed` を書かず（起動は失敗していない）、socket も消さずに（次に lock を取った relay が片づける）、その `*relay.Error` で終わる（Kind は口が決める。上の項。前の版は「その `*relay.Error`（KindLost）で終わる」）。
- **既定の口の書き方（(A。レビューの後)。再レビューの推奨 N3）:** 口は欄（関数の値）にし、**nil なら「起動してよい」と読む**。Q4 の時点では欄を設定しない（nil）。引数に名前のある、何もしない既定の関数は置かない（revive の `unused-parameter` に当たる。再レビューの実測）。
- 任せる: ループの間隔（100ms を目安）、stderr の文言、差し込み口の欄の名前と引数の形（上の決まりの範囲で）。

**Q5a（`m2-relay-cli`）**
- 触るファイル: `internal/cli/`（`cli.go`、`relay.go`（新規）、`main_test.go`、`relay_test.go`）、`cmd/mcp-repo-relay/main.go`、`internal/relay/relay.go`（`Run` が起動と中継をつなぐ。運転中に hub を失ったら KindLost で終わる形まで）。
- 依存: Q3、Q4（Q3 に依るので、host の確認の後）。
- 完了条件: 表（§13.1）の行のとおり。**M2 の完了条件のテストが Linux と macOS（`--race`）で通る。** Q4 の外に置いた、起動の待ちと中継を組み合わせた形（hub を待つ間の `server/discover` の即答、起動の失敗で §7.4 の error を返してから終わること）も、ここで確かめる（(A。レビューの後)。§13.3 の Q4）。
- 決まり: §3.3、§3.5（予約名。B3 = N1）、§9。`cli.Run` の引数に stdin を足す（`internal/cli` の既存のテストも直す）。`TestMain` の `hub` の振り分け（§12.2）。運転中に hub を失ったら、起動し直さずに KindLost で終わる（Q5b で起動し直しを足す。Q5a の merge から Q5b の merge までの main は、K3 と同じ動き）。Q5b は 2026-12-07 に merge され（PR #64）、起動し直しが入った（§13.3 の Q5b）。
- 任せる: relay のフラグの解析の細部（`flag` の使い方）。
- **merge 済み（PR #62。2026-12-07）。確定した形:**
  - `internal/relay/relay.go` の `Run(ctx, Options) error`: options を確かめ（stdin を読む前に KindPrecondition）、`Stderr` を1回だけ lock つきの writer で包んで起動と中継に渡し、`connect` を `starter.start(ctx, respawn)` にして中継を走らせる。Q5b までは、`allowStart` に `refuseRespawn` を置き、`respawn=true` を KindLost（「does not start it again」）で断る。`connect` は `session` の引数を使わない。Q5b（PR #64）で、`refuseRespawn` は `respawnGate` に替わり（`refuseRespawn` は main にもうない）、`connect` は `newConnect` が作って、session の有無を口に渡す（§8 の「口の中の順番と戻り値」、§13.3 の Q5b）。
  - 入口（`internal/cli/relay.go` の `runRelay`、`awaitRelay`、`relayMain`）は §3.3、§9.1、§9.3。`TestMain` は、第1引数の `hub` を、ほかの何より先に `Run` に振り分け（§12.2）、どの役にも当たらず `-` で始まらない第1引数では、テストを走らせずに、テスト用バイナリをすぐに終了コード 64 で終わらせる（suite を子で走らせ直さないため）。
  - 実績の触ったファイル（PR #62）: 割り当ての `internal/cli/`（`cli.go`、`relay.go`、`main_test.go`、`relay_test.go`）、`cmd/mcp-repo-relay/main.go`、`internal/relay/relay.go`。`relay.go` のテストの `internal/relay/relay_test.go`（新規）も足した（割り当てには書かれていなかった）。割り当ての外で触ったもの: `internal/relay/start.go`（`closeOnExec` の一覧の取り方だけ。F1。§5.3）と `start_test.go`、`internal/relay/doc.go`（`Run` の説明）、`internal/cli/hub.go`（`runHub` が `stdin` を受ける。§3.3）と `hub_test.go`、`internal/cli/cli_test.go`。このうち、PR #62 の本文がオーケストレーターの許可として明記しているのは、`start.go` の一覧の取り方だけ。
  - 決まりにない点で、オーケストレーターが 2026-12-07 に決めたこと: signal の後の終了コード（§9.1、§9.2。§5.7 の細部の「Q5a も付け替えない」の取り下げ）、stderr の包み方（§9.3）、§12.1 の health の `pid` のために製品に口を足さないこと（§12.1）、Q5a の分かっている限りの扱い（§16）。
- **Q3 からの申し送り（PR #60 の本文の「Notes for Q5a」の要点。2026-12-07）:**
  - `run` が返すのは、nil（stdin が終わった、`ctx` が終わった、stdout が壊れた。`connect` が失敗しても、親の `ctx` がすでに終わっていれば nil）、`connect` の失敗（下の「`connect` が失敗したら」）、または upstream が session を終えたとき（`Mcp-Session-Id` を付けて送った POST への印のない 404。§6.4）の KindLost の `*Error`。`run` は自分の goroutine を待って戻るが、stdin の読みの goroutine だけは、stdin が閉じるまで `Read` に留まりうる。
  - `connect` は、`run` の始めに `respawn=false, session=false`（最初の起動）ですぐ呼ばれ、メッセージを2回目に送る前（§7.5 の (1)、(2)）に `respawn=true` で呼ばれる。`session` は、中継が `Mcp-Session-Id` を持っているか。呼び出しは重ならない。中継が終わると `ctx` は取り消され、そのときの `ctx.Err()` は失敗ではない。中身は `starter.start(ctx, respawn)` が自然で、`allowStart` で `respawn=true` を KindLost で断れる（ここまでが PR #60 の申し送り）。Q5a の決まり（運転中は起動し直さない）は、この形にする（オーケストレーターが 2026-12-07 に決めた。§14.2 の「Q5a の前に決めたこと」の 1）。`start` は、既知の socket の hub がまだ使えるかを `allowStart` より先に見るので、再利用できれば口を呼ばずにそのまま使う。口が断るのは、新しい起動の許可が要るときだけ（新しく選ぶ fallback の socket の確認は、口の後。`internal/relay/start.go`）。
  - `connect` が戻る前: 中継は stdin を読み、`server/discover` は、中継がその行を取り込めたらその場で扱い（待ち行列がいっぱいなら待つ。§6.2）、ほかは貯める（§5.5）。stdin の EOF か `ctx` で nil を返し、`connect` の `ctx` を取り消す（hub は起動を続ける）。`connect` が失敗したら、答えのない要求の全部に §7.4 の error（`hub_unavailable`、session があれば `session_lost`）を書いてから、error を返す。返すのは、契約どおりの失敗なら `connect` が返した元の `*Error`。`*Error` を含まないエラーは、防御のため KindStart の `*Error`（「the hub could not be reached」）に置き換える。starter が出した診断は、中継はもう一度は出さない（starter には、`checkOptions` や `allowStart` の失敗のように、stderr に書かずに戻る経路もある）。例外は §16 の「M3 への申し送り」の「起動の失敗のとき、先に読んだ1行に error が返らない」。
  - signal（§9.1）: `ctx` を取り消すと、中継は送っている途中のものを取り消し、§6.7 の形で `DELETE`（1 秒）を試みて nil を返す。2回目の signal の扱いは中継にはなく、Q5a の入口が持つ。
  - 標準の `log`、stdin と stdout の持ち主、stderr を包む writer: PR #60 の申し送りは、stderr を `Run` が1回だけ包むことと、stdin と stdout の扱いを Q5a で決めること。決めた形は、PR #60 の後にオーケストレーターが 2026-12-07 に決めた §14.2 の「Q5a の前に決めたこと」と、§3.3、§9.3。PR #60 の本文は、標準の `log` について、hub の役が keep-alive の接続に余分なバイトを書き、stderr に固定の行だけが出て、そのバイトが出ないことを見るテストを Q5a に足すことを提案している（提案で、決まりではない）。

**Q5b（`m2-relay-respawn`）**
- 触るファイル: `internal/relay/relay.go`（§8 の起動し直し、口 (iii)、上限）と、そのテスト、`internal/cli/relay_test.go`。`internal/state` は触らない（`RespawnsWithin`、`RecordRespawn` は Q1 が作る）。`start.go` も触らない（検査は、Q4 が置く差し込み口に入れる。§13.3 の Q4）。実績は、この節の下の「merge 済み」（`start.go` はコメントだけを直した）。
- 依存: Q5a。
- 完了条件: §8、§12.1 の「運転中に hub が終わる」と「起動し直しの上限と口 (iii)」の行。
- 決まり: §8（B2 = K1、上限は K1b: key ごとに 10 分に 3 回。口 (iii)＋(iv)）。起動し直しの前に、lock を持ったまま、口 (iii)（`hub.log` の前の hub の分に、`level=ERROR` の固定の行があるか。行は hub の終了コード 3 でも 4 でも出て、hub が自分で止め始めた後には出ない。§8 の「行が出る場合と、出ない場合」。(A)。実装にそろえた（2026-12-06）。オーケストレーターの許可）を見て、次に上限（`RespawnsWithin`）を見る。最初の起動は数えない。session を持つ relay は起動し直さない（§6.4）。上限の数は `relay.Options` の欄（`RespawnWindow`、`MaxRespawns`）で、テストが変えられる。
- 口 (iii) の範囲、境目、行の見分け方、印の決め方は §8 の「範囲と見分け方」のとおり（(A)。オーケストレーターの判断（2026-12-06））。
- 任せる: `hub.log` の末尾を読む大きさの上限の値（64 KiB 以上。§8）、stderr の文言。→ Q5b の作者が決めた: 64 KiB（`markReadLimit`）と、§8 の「口の中の順番と戻り値」の3つの文。
- **Q3 からの申し送り（PR #60 の本文の「Notes for Q5b」の要点。2026-12-07）:** 「session を持つ relay は起動し直さない」（§8）は `relay.go` に置く。`connect` の `session` を読み、true なら `allowStart` から KindLost で断る。中継は、session を持つときの error の `reason` に、すでに `session_lost` を使っている。`proxy.go` は変えなくてよい。中継は、失った hub ごと（世代ごと）に `connect(ctx, true, …)` を1回呼ぶ。すでに替わった hub で失敗したメッセージは、もう呼ばずに新しい hub に送る。そのため、起動し直しの記録（K1b）が見るのは、失った hub と relay ごとに1回の起動で、失敗した要求ごとではない。例外は D8（§14.2）: 確かめの間か、送り直すメッセージが待ち行列を出る前に session の有無が変わると、いまの有無で `connect(ctx, true, session)` をもう一度呼ぶので、1つの hub について2回になりうる（session が来た場合、2回目は `session=true`。既知の socket の hub を再利用できれば `start` は口を呼ばないので、Q5b が KindLost で断るのは、新しい起動の許可が要るときだけ。§13.3 の Q5a）。比べるのは有無だけで、待ち行列を出てからヘッダを読むまでの間の変化は見ない（§14.2 の D8 の例外）。
- **Q5a からの申し送り（PR #62 の本文の「Notes for Q5b」の要点。2026-12-07）:**
  - 差し替える場所は `internal/relay/relay.go` の `refuseRespawn`。`allowStart(respawn)` に、起動し直しの上限（K1b。`RespawnsWithin`、`RecordRespawn`）と口 (iii) を入れる。→ 済んだ（PR #64。`respawnGate`）。
  - 上限の値（`relay.Options` の `RespawnWindow`、`MaxRespawns`）の渡し方は、`signalGrace` にならえる: `internal/cli` の非公開の変数にし、`relay_test.go` の `relayRole` だけが、`Run` の前に環境変数から設定する（§12.1 の「起動し直しの上限と口 (iii)」の行と同じ形）。→ 済んだ（PR #64。`internal/cli/relay.go` の `respawnWindow`、`maxRespawns`。環境変数の名前は `relay_respawn_test.go` にある）。
  - `TestRelayLostHub` は、いまは終了コード 3 と「does not start it again」を見ている。Q5b で、起動し直しが成功する形に変え、§12.1 の上限と口 (iii) の行を足す。→ 済んだ（PR #64。§12.1 の表の下の「実績」）。
  - `connect` は、いま `session` の引数を使っていない。session を失った場合（`session_lost`）に要るかもしれない。→ Q5b で使った（`newConnect` が、呼び出しごとの session の有無を口に渡す）。
- **merge 済み（PR #64。2026-12-07）。確定した形:**
  - 口は `internal/relay/relay.go` の `respawnGate`。順番、戻り値の Kind、stderr の文、口 (iii) の読み取りの形は §8（「口の中の順番と戻り値」と「範囲と見分け方」の「確定した形」）。`Run` は、負の `RespawnWindow`、`MaxRespawns` を入口で断る（§3.2）。分かっている限りは §8 と §16。
  - 実績の触ったファイル（PR #64）: 割り当ての `internal/relay/relay.go` とそのテスト（`relay_test.go`、`respawn_test.go`（新規））、`internal/cli/relay_test.go`。割り当ての外で触ったもの: `internal/cli/relay.go`（上限の非公開の変数。この節の「Q5a からの申し送り」の形）、`internal/cli/relay_respawn_test.go`（新規。cli のテスト）、`internal/cli/main_test.go`（コメント1つと、偽 upstream の役の `-stop-file`、`-stopped-file`。§12.2）、`internal/relay/doc.go`（運転中に失った hub は §8 の範囲で起動し直す、の説明）、`internal/relay/start.go`（`allowStart` のコメントだけ。§13.3 の Q4）。このうち、PR #64 のコメントがオーケストレーターの許可として明記しているのは、`start.go` のコメントと `doc.go`。`internal/state`、`proxy.go`、`types.go`、`internal/hub` は変えていない。
  - 決まりにない点で、オーケストレーターが決めたこと（2026-12-07）: 口の中の順番（Q5b の前）、口の Kind の分け方（PR #64 のレビューの C1）、記録が1行多くなることを受け入れること（Q5b の前）、host の自動の起動し直しを止める仕組みを足さないこと（Q5b の前）、state dir の中の FIFO を直さずに M3 のレビューの候補にすること（C2）。§14.2 にもまとめた。

**Q6（`m2-readme`）**
- 触るファイル: `README.md`、`docs/dev/manual-test/`（§16 の M4 の項目）。
- 依存: Q5b の後（実装の後の記述）。§15.3 の行は、host の確認の結果の後。
- 完了条件: §15.2 と §15.3 の全部。冒頭の Status と §12 の M2 の状態は、M2 の実装がすべて merge された後に直す（Q6 を最後に merge する）。
- 決まり: R（§15.1、§15.4）が入れた判断と食い違わない。実装と食い違えば、main のコードに合わせ、食い違いを報告に書く。
- 任せる: 文の細部、`docs/dev/manual-test/` の項目の番号。
- **merge 済み（PR #67。2026-12-07）。** 触ったファイルは割り当てどおり `README.md` と `docs/dev/manual-test/`（§16 の「M4 への申し送り」を受けて、§5 に #45〜#52 を足し、§1 の #13、#16 の表の後に、relay が起動した hub で行う注を足した）。冒頭の Status と §12 の M2 の状態も直した（M2 は完了）。§15.2 と §15.3 の行ごとの扱いと、このメモの「変える文」と README が違う行は、§15.2、§15.3 の各行の印に書いた。§15.2 の 413 の行は、条件が確かめられないままなので、一部だけを入れた。仕様 §10 の D4、D6、D14、D21、D26、D56、D62、D63、D64 の末尾に、ユーザーの決定（2026-12-07）で「（実装の後の正確な範囲は §…）」の参照を足した（§14.1 の末尾）。仕様 §10 に新しい番号は足していない（D1〜D75 のまま）。PR #67 の本文が挙げた、このメモとコードの違い（口が state を読み書きできないときの Kind、Q5b の欠け）は、PR #66 の直しで、このメモに入っている。
