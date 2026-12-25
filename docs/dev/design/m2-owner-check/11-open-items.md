# 11. 未確認のこと、危険、M3 と M4 への申し送り

## 11.1 このメモの作業で確かめたこと（条件）

- **【実測】の条件:** `dev` コンテナ（Linux arm64、Go 1.26.11、root）と、この Mac（macOS 27.2.1、arm64。`scripts/test-darwin.sh` でクロスビルドしたテスト用バイナリ。race なしと `--race`）。worktree の一時フォルダの試作の package（コミットしていない。終わった後に消した）。stub の `op` を PATH の先頭に置いた（記録は空）。本物の `op`、Docker のコンテナ（`dev` 以外）、MCP host は使っていない。
- 確かめたこと: §3.6 の表。あわせて、Linux の標準の `syscall` に `Getsid` がないこと（`SYS_GETSID` の定数だけ。darwin にはある）。darwin の arm64 と amd64 の `go vet`、amd64 の `go test -c`、darwin amd64 の `golangci-lint`。`net/http` の `dialConnFor` が、渡せなかった dial のエラーを捨てること（読んだ）。
- 試作で確かめていないこと: J、S1〜S4、R1〜R3（調査の実測を引いた）、`StartExec`、`hub.Server`、`hub.Run` に組んだ形。
- PoC の原本は、いまは main の `docs/dev/investigation/m1-port-window-poc/` にある（このメモの最初の作業の時点では scratchpad にしかなかった）。このメモが引く PoC の数字は、調査メモの節から引いた。
- **【改訂の実測】の条件:** 同じ `dev` コンテナと Mac（race なしと `--race`。`--race` は `internal/upstream` の写しだけ）。worktree の一時フォルダの package 2つ（コミットしていない。終わった後に消した。写しは scratchpad の `m2-design-owner-check-rev/`）: (1) J の形と `Setsid` の影響を見る package（§7.2 の表）と、macOS の `PROC_PIDTBSDINFO`、Linux の stat の starttime の読み（§3.2.1、§3.3.5）。(2) `internal/upstream` の写しで、`exec.go` の `Setpgid: true` を `Setsid: true` に変えただけのもの（そのテストを全部回した）。stub の `op` を PATH の先頭に置いた（記録は空）。本物の `op`、Docker のコンテナ（`dev` 以外）、MCP host は使っていない。
- 改訂で確かめていないこと: 確認の仕組みと `Setsid` を組んだ形（O1 のテストで当てる）、制御端末の振る舞い（§7.3 の【推測】。O1 のテストと、O2 が足す手動の手順で見る。§7.4）、pid の使い回しの直しを入れた Find（読み方の部品だけ。O1 の `TestOwnerPidReuse`）。`hub.Run` と cli を `Setsid` の子で回すことは、PR #36 のレビュー（2回目）が `internal/hub` と `internal/cli` のテストで確かめた（§7.2）。
- 改訂で読んで確かめたこと: latch が `Stop` を通ると終了コード 0 になる経路（§5.1）。`net/http` の `shouldRetryRequest` と `isReplayable`（§5.4）。

## 11.2 未確認と危険

- **組んだ形の「閉じる」は見込み。** 部品と試作の実測からの見込みで、O1 と O2 のテスト（§8.3）で当て直す。
- **macOS の別のユーザーとの共存:** 確かめていない（アカウントを作れない）。確認は自分の group しか読まないので判定はできるが、別のユーザーが `127.0.0.1` に並べられるかは、同じユーザーでの共存の実測と XNU の記憶に頼っている。手動の確認（§8.4）。
- **macOS の amd64:** ビルド、vet、lint まで。実行していない（offset は固定長の型と LP64 で同じ見込み【レビューの読んだ】。自己試験が毎回の起動で確かめる）。
- **macOS のほかの版:** offset は 27.2.1 の arm64 で求めた。版が変わってずれれば、自己試験が失敗して exec の hub は起動を断る（漏れにはならない）。
- **libproc の errno:** 取れないので、失敗の理由（権限、プロセスがない、fd がない）をログで分けられない。
- **sandbox の中の hub:** MCP host の sandbox の中で `/proc` や `proc_info` が読めないと、自己試験が失敗し、exec は使えない（M4）。docker は影響を受けない。
- **本物の github-mcp-server を exec で:** M4。
- **確認の一時的な失敗の頻度:** 分かっていない。多ければ、運転中の失敗で hub を止める決定（判断点 2 = (a)）は厳しすぎる（見直す材料。§10.5.2）。
- **Linux の `hidepid`、dumpable でない upstream、別の network namespace:** 断る方に倒れる見込み【推測】。試していない。`hidepid` のある `/proc` は、自動テストにも PoC にも入っていない。
- **自動テストにも PoC にも入っていない場面（ほかのレビューから）:** Linux の別 uid の組で、子がふつうのユーザーの場合（調査で実測したのは、子が root の組だけ。O1 の、root のときだけ走るテストで当てる。必須の組は §8.4）。孫だけが listen する upstream（shell の wrapper、`npx`。孫が group に残っていれば通る見込み【推測】。§4.2）。`hidepid` のある `/proc`（上）。
- **Linux の費用:** 接続ごとに約 1ms（`/proc` の全行に比例）。ソケットの多い機械では増える。必要なら `sock_diag`（C）。
- **pid の使い回し（直した後に残る隙）:** Find の中の隙は、pgid と開始時刻の読み直しと「子が reap されていない」の確かめで閉じる（§3.2.1、§3.3.5。(A)）。読み直しの pgid だけでも閉じる見込み【推測。コードと POSIX の記憶から】: 子が reap されていない間、子の pid（＝ group の番号）はほかに割り当てられず、その group に入れるのは同じ session のプロセス、つまり子の子孫だけ（守りの外。判断点 7 = (e)）なので、pid を得た session の外の相手の pgrp は子の pid にならない。開始時刻は二重の守り（Linux の starttime は clock tick（ふつう 10ms）の単位、macOS は µs の単位【改訂の実測】）。残るのは、(2) Linux の Recheck は inode だけを見る。子の listener が閉じた後に、別の socket が同じ inode の番号を得て、同じ port で listen する場合（inode の番号は増えていく数で、使い回しは現実的でない見込み【推測】）。作ってはいない。(3) macOS で「子がまだ reap されていない」を `processGroup.reaped()`（`os.Process.Signal(0)`）で見るとき、`wait4` が戻ってから Go の `os` が done の印を立てるまでの、ごく短い間は、`kill(pid, 0)` が使い回された pid に当たりうる【推測: PR #36 のレビュー（2回目）。Go の `os` の darwin の作りの記憶。Linux は pidfd なので当たらない見込み】。数 µs の間に同じ pid が使い回される必要があり、実害はない見込み。
- **子が張る前と張った後の間だけ `SO_REUSEPORT` を立てて戻す形（PR #36 のレビューの細部 13）:** ② と ④ は、その時点の検査。子が ② の後に `SO_REUSEPORT` を立て、相手が bind・accept・close し、④ の前に子が旗を外すと、④ の試しの bind は `EADDRINUSE` で通りうる（Linux は立てた後に外せる【PR #36 のレビュー。試していない】）。upstream 自身の普通でない動き（規則 R2 を、確認の間だけ破る）で、守りの外の upstream が協力する形なので、受け入れて書くだけにする。macOS も、④ の時点の `soi_options` を見るだけなので同じ形【推測】。
- **Linux の試しの bind と、子が持つ接続（§3.2.4）:** (A)。O1 の実装で分かった（2026-12-06）。オーケストレーターの許可。`SO_REUSEADDR` を立てた試しの socket が、子の接続で隠れない形は、子の listener に `SO_REUSEADDR` がある（Go の既定）場合で確かめた。子の listener に `SO_REUSEADDR` がない場合は、accept した接続にもなく、試しの bind はその接続とぶつかるが、同じ uid の相手もぶつかって並べられない見込み【推測: Linux の bind の衝突の規則の記憶。試していない】。別の uid の相手は、`SO_REUSEPORT` で並べられない（uid が違う）ので、この穴に当たらない見込み【推測】。接続を持つ子で、別の uid の組は当てていない。
- **listener を継いだ worker の形（macOS）:** (A)。O1 の実装で分かった（2026-12-06）。オーケストレーターの許可。PR #46 の Codex のレビュー (6)。Find が覚えた (pid, fd) の持ち主が listener を閉じるか終わると、group のほかのプロセスが同じ socket で受け続けていても、Recheck は「変わった」で hub を止める（§3.3.5 の残る制約）。偽陽性で、漏れではない。Find は開始時刻のいちばん古い持ち主を覚えるので、親が listener を持ったまま worker を作る形（よくある prefork）は当たらない見込み【推測】。親が listener を worker に渡して閉じる形は当たる。Linux は inode で見るので当たらない。
- **fork の直後の子と、自己試験:** (A)。同上。hub が自己試験の間に子を fork すると、自己試験が偽って失敗しうる（§3.5）。いまの `prepare` は何も実行しないので起きない【読んだ】。O2 が自己試験の呼び出しを組むときに、何も起動していない間に呼ぶこと（§3.5、`CheckOwnerSupport` の doc comment）。
- **Linux の別の uid の listener と、`dev` コンテナの root:** (A)。同上。PR #46 の Codex のレビュー (1)。行の uid の一致（§3.2.2）を足した。このコンテナの root は別の uid のプロセスの fd を読めず（`CAP_SYS_PTRACE` がない見込み【推測】）、group の照合で先に断るので、uid の違う listener が group の照合を通る場面は、実際のプロセスでは作れていない。行の uid を書き換えたテスト（`TestOwnerRowOtherUID`）で、判定の分岐だけを確かめた。
- **制御端末:** relay は hub を session leader として起動する（切り離し。relay のメモ §5.3）ので、hub の session には制御端末がなく、hub と、hub の session にいる子（`op`）が端末を開くと、Linux ではそれが hub の session の制御端末になりうる【推測】（`op` が `/dev/tty` を開く場合など。M1 のメモ §11.2 の「`op` と端末」）。upstream の子も自分の session の leader なので、同じことが子の session についても言える（§7.3）。子が制御端末を持たないことは O1 のテストで見る（§7.4）。端末を開く upstream、`op` を中で呼ぶ upstream、relay の側は、relay のメモと M4 で見る。
- **端末まわりのテストの形:** 制御端末を持つ hub の役をテストの中で作れるか（pty）は確かめていない【推測】。作れなければ、端末そのものからの signal（Ctrl-C、端末を閉じる）は手動の確認だけになる（§7.4。既定では、O2 の merge の確認のときにユーザーに頼む）。
- **docker:** この確認は docker に当たらない（D53。§5.5 の扱い）。docker の窓は M4 まで未確認のまま。

## 11.3 M3、M4 への申し送り

- M3: hub が kill -9 されたときに残る exec の子の掃除（いまのまま。子を `Setsid` で起動しても、子が残ることと手がかり（ログの pid）は変わらない【改訂の実測。§7.3】）。確認が upstream を止めた後の終わり方は、運転中の終了と同じなので、M3 の idle と signal の設計に新しい形は増えない見込み。
- M4: §10.4 の M4 の行（sandbox の自己試験、本物の github-mcp-server を exec で、macOS の別のユーザー。前景の hub の端末の手動の確認は、既定では O2 で頼み、ユーザーが M4 に回すことを選んだときだけ M4。§7.4）。docker の窓の確認（仕様 §12 の M4 のまま）。docker を勧める文の見直しの材料。
