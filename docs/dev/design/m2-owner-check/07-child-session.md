# 7. upstream の子の session（判断点 7 = (e)。§10.1）

`hub` サブコマンドを端末から動かす形（M1 の形、手動の確認、テスト）では、hub はシェルの session の中にいて、session leader でない。M1 の `StartExec` は子を `Setpgid`（hub の session の中の新しい group）で起動するので、同じ session のほかのプロセス（同じ端末の別の job）は、子の group に入れる（J）。relay が hub を session leader として起動しても、hub の子孫（`op` など）は同じ session にいるので、J ができる（D53 はこれを守りの外とした）。

`setpgid(pid, pgid)` は、呼んだプロセスと同じ session に、その group がないと `EPERM` になる。J の境界は「子の group がある session」で決まる。PR #36 のレビューが、子を `Setsid`（子だけの session）で起動する形 (e) を挙げ、**ユーザーは 2026-12-05 に (e) に決めた**（§10.1）。選ばなかった形（子は `Setpgid` のまま、hub が session leader であることを前提にする (a)〜(c)。hub が自分で `setsid` する (d)）と、その理由は §10.5.7。

## 7.1 upstream の子を `Setsid` で起動する（決定）

- `StartExec` の `SysProcAttr` を `Setpgid: true` から `Setsid: true` に置き換える。両方を立てると、Go は子の中で `setsid` の後に `setpgid(0, 0)` を呼び、`EPERM` で起動に失敗する【改訂の実測。Linux と macOS】ので、併用しない。子は新しい session の leader で、その session のただ1つの group の leader になる。pgid も sid も子の pid【改訂の実測】。
- `StartExec` の doc comment（「in its own process group」）を「in a session of its own (Setsid), whose process group id is its pid」に直す。`processGroup` の doc comment（「started in a process group of its own (Setpgid), so that the id of the group is its pid: the child of StartExec, and every docker command of StartDocker」）は、docker の側が `Setpgid` のまま（`docker.go` の2か所）なので、両方に正しい形にする: 「started in a process group of its own (Setpgid: every docker command of StartDocker) or in a session of its own (Setsid: the child of StartExec); either way the id of the group is its pid」【読んだ: `exec.go` の `processGroup` の comment、`docker.go` の `SysProcAttr`。PR #36 の決定の後のレビューの推奨 2】。`SysProcAttr` の行のコメント（端末の SIGINT が子に直接は届かない理由。D43）も、session の形に合わせて直す。
- 子の group に入れるのは、子の session の中のプロセス、つまり子の子孫（子の session を出ていないもの）だけ。hub がどう起動されたか（relay から `setsid` で、前景のシェルから、テストのプロセスから）に依らない。
- **hub は、自分が session leader かを確かめない。** hub の `getsid` の確認、`RunOptions.AllowSharedSession`、cli の `--allow-shared-session`、ready の行の `session_leader` は作らない（(a)〜(c) で要ったもの。§10.5.7）。relay は、切り離しのために hub を `setsid` で起動する（relay のメモ §5.3）が、確認の前提ではない。
- docker の CLI（`docker.go` の2か所）と `op`（`internal/secret/op.go`）は `Setpgid` のまま変えない。持ち主の確認は exec の子の group だけを見るので、ほかの子の session は関係しない。docker の窓は D53 のとおり決めない（§5.5）。

## 7.2 改訂の実測（J の形と、(e) の影響）

一時 package（worktree の一時フォルダ。コミットしていない。終わった後に消した。写しは scratchpad の `m2-design-owner-check-rev/`）。`dev` コンテナ（Linux arm64、root）と、この Mac（macOS 27.2.1 arm64。`scripts/test-darwin.sh`）。結果は2つの OS で同じだった。判断の材料として測ったので、選ばなかった `Setpgid` の列も、記録として残す。

| 試したこと（各 5 回。signal と kill -9 は各 1 回） | 子が `Setpgid`（M1 の形） | 子が `Setsid`（(e)。決定） |
|---|---|---|
| 子の pgid と sid | pgid = 子の pid、sid = テストのプロセスの sid | pgid = sid = 子の pid |
| テストのプロセスの session の別のプロセスが `setpgid(0, 子)` | 5/5 成功 | 5/5 `EPERM` |
| 「hub の役」（session leader でない）が子を起動し、hub の役の別の子（`op` に当たる）が `setpgid(0, 子)` | 5/5 成功 | 5/5 `EPERM` |
| 同じ。hub の役を `Setsid` で起動（session leader。relay から起動した形） | 5/5 成功（hub の子孫は入れる。D53 の守りの外） | 5/5 `EPERM` |
| 同じ。hub の役が leader のとき、テストのプロセスの session から | 5/5 `EPERM` | 5/5 `EPERM` |
| 子の子孫が `setpgid(0, 0)` で group を出てから、`setpgid(0, 子)` で戻る | — | 5/5 成功（子の session の中なので入れる。(e) の守りの外） |
| 子の子孫が `setsid` で session を出てから、`setpgid(0, 子)` | — | 5/5 `EPERM`（出た子孫は戻れない） |
| `Setsid` と `Setpgid` を両方立てて起動 | — | 起動が `EPERM` で失敗 |
| 子の group への SIGTERM（`kill(-pid)`）と、reap の後の `kill(-pid, 0)` | — | 届いた。reap の後は `ESRCH` |
| hub の役の group に SIGINT と SIGHUP（端末が前景の job に送るもの。hub の役は捕まえる） | 子は生きていた | 子は生きていた |
| hub の役を SIGKILL | 子は残った（親は pid 1） | 子は残った（親は pid 1） |

- **止める経路:** `internal/upstream` を一時フォルダに写し、`exec.go` の1行だけを `Setsid: true` に変えて、そのテストを全部回した。Linux（race なしと `-race`）と macOS（race なしと `--race`）で、すべて通った。`StartExec` の停止（SIGTERM、`StopGrace`、SIGKILL、group の残りの確認）、孫が出力の pipe を持って残る形（`-linger`、`-linger-ignore-term`）、孫が自分の session に出る形（`-linger-setsid`）、`WaitDelay` を含む【改訂の実測】。`processGroup` の `signal` と `probe`（`kill(-pid, …)`、Linux の `/proc` の pgrp）は、pgid が子の pid であることだけに頼っている【読んだ: `exec.go`】ので、変える所はない。
- **`internal/hub` と `internal/cli` のテストも通る【PR #36 のレビュー（2回目）の実測】:** レビュー役が、自分の worktree で `exec.go` の `Setpgid: true` を一時的に `Setsid: true` に変え、`internal/upstream`、`internal/hub`、`internal/cli` のテストを、Linux（race なしと `-race`）と macOS で回して、すべて通った（停止、`-linger` の孫、終了コードと signal の cli のテスト（D43〜D47）を含む）。
- この実測は、`setpgid` の成否と、子の止め方と、いまのテストが通ることを見た。確認の仕組み（Find、Recheck）と組んだ形と、端末まわりの振る舞い（§7.3 の【推測】）は、O1 と O2 のテストで当てる（§7.4）。本物の github-mcp-server と、`op` を中で使う upstream は M4。

## 7.3 (e) で変わること、変わらないこと

- **端末からの signal:** 前景の hub で Ctrl-C を押すと、端末は前景の job（hub の group）に SIGINT を送る。M1 の `Setpgid` の子も、すでにその group の外にいて、端末の SIGINT は子に直接は届かない（`exec.go` の `SysProcAttr` のコメント、D43 の理由の欄）【改訂の実測: 上の表の signal の行】。hub が SIGINT を捕まえて子の group を止める（D43〜D46）のは、どちらの形でも同じ。**(e) で変わらない。**
- **端末を閉じたときの SIGHUP:** kernel は、端末の session の制御プロセス（シェル）と前景の job に SIGHUP を送る。子はどちらの形でも前景の job でなく、(e) では制御端末そのものを持たない。hub が SIGHUP を捕まえて子を止める（D43）のは同じ【SIGHUP の行き先は読んだ（記憶）。hub の group に送った形だけを実測】。
- **制御端末:** (e) の子は制御端末を持たない。`/dev/tty` を開くと失敗する見込み【推測】。M1 の形では、前景の hub の子は端末を開けるが、背景の group なので、読むと SIGTTIN で止まる【推測】。relay から起動した hub（制御端末なし）の子は、どちらの形でも制御端末を持たないので、**本番の形は変わらない**。Linux では、session leader が `O_NOCTTY` なしで端末を開くと、それが子の制御端末になりうる【推測】（端末を開く upstream だけの話。`op` を中で呼ぶ upstream で試していない）。子が制御端末を持たないことは、O1 のテストで確かめる（§7.4）。
- **orphaned process group:** (e) では、子の group の親（hub）が別の session にいるので、子の group は最初から orphaned になる。orphaned で変わるのは、端末の job control の signal だけ（端末からの停止の signal（SIGTSTP、SIGTTIN、SIGTTOU）が捨てられる、orphaned になった瞬間に止まっているメンバーへ SIGHUP と SIGCONT が送られる、が起きない）で、制御端末のない upstream には効かない【読んだ: PR #36 のレビュー（2回目）と POSIX の記憶。試していない】。M1 の `Setpgid` の形でも、hub が kill -9 されると子の group は orphaned になる。
- **stdio の pipe、`WaitDelay`、孫が pipe を持って残る場合（R2）:** fd の継ぎ方は session に依らない。上の「止める経路」のテストで、変わらないことを確かめた【改訂の実測】。
- **hub が kill -9 されたとき:** 子は、どちらの形でも残る（親は pid 1）【改訂の実測】。M3 の掃除の手がかりは変わらない（ログの pid。残った子の pgid と sid は子の pid）。
- **守りの外に残るもの:** 「hub の session の中（`op`、docker の CLI、前景の hub なら同じ端末のほかの job）」（D53）から、「upstream の子孫（子の session の中にいるもの）」に縮む【改訂の実測。PR #36 のレビューの見立てと一致】。子孫が group を出て戻る形は守りの外のまま（上の表）。子孫が `setsid` で session を出ると、もう戻れない（出た後に listen すれば R3 で断られる）。同じユーザーのほかの手と root は範囲の外（§1.3）。
- **作らないもの（(a)〜(c) で要ったもの。§10.5.7）:** hub の session leader の確認（`getsid`。`session_linux.go`、`session_darwin.go`、`session_other.go`）、`RunOptions.AllowSharedSession`、cli の `--allow-shared-session` と warn、ready の行の `session_leader`、relay への要求の 1 の後半（`--allow-shared-session` を付けない）と 6、テストの `AllowSharedSession: true` と、cli の hub の役を `Setsid` で起動すること（relay の PR の harness は、切り離しのために `Setsid` を使ってよい）。「`getsid == getpid` は必要条件でしかない」の問題も、なくなる。
- **docker の経路:** 変えない。docker の CLI の group に誰かが入っても、持ち主の確認は docker には効かない（§5.5）ので、守りは変わらない。docker の窓の手は D53 のとおり決めない。

## 7.4 (e) のもとで確かめること（D53 の「組んだ後に、場面 J、G、G' を含めて当て直す」）

ユーザーに見せた文面は「まだ確かめていないのは、端末まわりの振る舞いと、確認の仕組みと組み合わせた形です。確認の仕組みそのものも、まだ組み立てていません。実装の PR のテストで確かめます」（§10.1.1）。それぞれを、どの PR のどのテストが担うかを、ここで決める（(A)）。

| 確かめること | PR | テスト（§8.3 の行） | 見ること |
|---|---|---|---|
| 確認の仕組みと (e) を組んだ形で、J が閉じること | O1 | J（同じ session）、J（別の session） | テストのプロセス（session leader でない。前景の hub の同じ端末の job と、hub の子の `op` に当たる）からも、`Setsid` で起動した別の session の役からも、`setpgid(0, 子)` が `EPERM`。相手の役が port を取っても、確認が断る。トークンが届いた数が 0 |
| 守りの外（upstream の子孫）の記録 | O1 | J（子孫） | 子の子孫は group に戻れ、確認は破れる（守りの外であることを、テストで固定する） |
| G、G'、隙 A | O1 | G、G'（hook）、G'（競争）、隙 A | (e) の子で、確認が断ること。届いた 0 |
| 端末まわりの振る舞い | O1 | 子の session と端末 | 子の sid と pgid が子の pid。子が制御端末を持たない（`/dev/tty` を開けない）。`StartExec` を動かす hub の役の group に送った SIGINT と SIGHUP が子に直接届かず、hub の役の `Stop` で子が止まる |
| hub の流れでの当て直し | O2 | hub の流れ（運転中の失敗）、hub の流れ（G' か隙 A を transport ごと）、cli の2行 | `hub.Run` と `hub` サブコマンドで、子が `Setsid` で起動された形のまま、確認が働き、終了コードが 3 になること |
| 前景の hub の Ctrl-C と、端末を閉じる操作 | O2（手順）、ユーザー（手動） | — | `docs/dev/manual-test/` に手順を足す（O2）。exec の upstream で、前景の hub を Ctrl-C で止める、端末を閉じる、のどちらでも、hub が子を止め、子が残らない。手動でしか確かめられない（CLAUDE.md）。**既定は O2:** O2 の merge の確認のときに、オーケストレーターがユーザーに実行を頼む（「端末まわりは、自動のテストで見られない部分があり、実装の PR のときに手動の確認をお願いする」は、2026-12-05 にユーザーに伝えてあり、このメモの PR の merge の確認のときにも添える。オーケストレーター）。M4 に回すのは、ユーザーがそう選んだときだけ |

- 実行: 両方の OS（Linux の `check`、`scripts/test-darwin.sh` の race なしと `--race`）。CI（Linux）では macOS の分は見えない（§8.1）。
- **D53 の「組んだ後に、場面 J、G、G' を含めて当て直す」は、O1 の上の行（両方の OS、`--race` を含む）と、O2 の hub の流れの行が担う。** O1 だけでは、`hub.Run` と `hub.Server` の transport を通した形は当たらない（O2 で当てる）。
- **制御端末を持つ hub の役を、テストの中で作れるか（pty を開くか）は確かめていない【推測】。** 作れれば、「hub の役は端末を持ち、子は持たない」を自動で見る。作れなければ、子が端末を持たないこと（テストのプロセスが端末を持たなくても成り立つ）と、hub の役の group に送った signal の行を自動で見て、端末そのものからの signal は手動の確認（上の最後の行）に回す。どちらにするかは O1 に任せる（§9.3）。
