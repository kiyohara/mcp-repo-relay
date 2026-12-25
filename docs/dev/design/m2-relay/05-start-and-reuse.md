# 5. 起動と再利用

## 5.1 lock の持ち方（B1 = L1）

README §4.3、§6.2 の形（L2。採らなかった案。§14.4）は、relay が lock を取り、hub を起動し、ready を待ち、lock を放す。決定（B1 = L1。2026-12-05）は、**lock を hub に引き渡し、hub が終わるまで持たせる**。lock は「起動の排他」だけでなく「この key の hub が生きている（起動中か、動いているか、止まる途中）」の印になる。

L1 の手順:

1. relay は `hub.lock` を `LOCK_NB` で取る。取れたら、この key の hub は1つも生きていない（kernel は、持ち主が死ねば lock を放す【実測】）。
2. hub を起動するとき、lock のファイルを `ExtraFiles` で hub の fd 3 に渡す（`--lock-fd 3`）。flock は開いたファイルの記述（open file description）に付くので、relay の fd と hub の fd 3 は同じ lock を共有する【実測】。
3. relay は、hub が ready になるか、起動に失敗したと分かる（§5.7）まで、自分の fd を閉じない（その間に、失敗の記録（§5.8）を書くため）。ready になったら閉じる。hub の fd が残るので、lock は hub が終わるまで持たれたまま【実測】。
4. hub は、最初に fd 3 に close-on-exec を立てる。立てないと、hub が起動した upstream（とその子孫）が fd を継ぎ、hub が kill -9 されても lock が放されない【実測: 立てないと、hub を SIGKILL した後も孫が lock を持ち続けた。立てると、hub の SIGKILL で放された。Linux と macOS】。
5. 取れなかったら、この key の hub がどこかで生きている。relay は health を見ながら待つ（§5.5）。

L1 で得るもの:
- relay が起動の途中で終わっても（host の起動の待ちの打ち切り。Codex は既定 10 秒（C3））、hub は lock を持ったまま起動を続ける。次の relay は lock が取れないので、もう1つ hub を起動せず、その hub の ready を待って使う。**承認ダイアログが二重に出ない**（L2 では二重に出うる。§14.4）。
- stale の判定が、socket への接続の成否に頼らずに済む（lock が取れれば、socket は必ず stale。消してよい）。
- M3 の `stop` と `ps` は、lock を `LOCK_NB` で試すだけで「生きているか」が分かる（終了コードに頼らない方法。README §12 の M2 の申し送り。S9）。
  - **注（2026-12-10。M4 の P5）:** M3 で入った。運用コマンドは、lock のファイルを作らずに試す（`state.ProbeLock`。PR #76）。`ps` と `doctor` は PR #79、`stop` は PR #80 で入った。`stop` が、`/_relay/stop` を受けた hub（202 の答えの pid）の終わりを確かめたとするのは、2つの場合: lock が空いたとき（D93、D96）と、health に別の pid が答え、202 の答えの pid がもうないとき（`internal/ops/stop.go` の `watchStop`）。

**決まり: `hub.lock` は誰も消さない**（relay、hub、M3 の `stop`、掃除、`doctor`）。消すと、hub が fd 3 で古いファイルの lock を持っている間に、次の relay が同じパスに新しいファイルを開いて lock を取れてしまい、L1 の保証（承認が二重に出ない、取れたら stale）が崩れる（PR #37 のレビューの実測: Linux と macOS で、消した後に新しい relay が lock を取れた）。state dir ごと消すのは、lock が取れたとき（hub がいないとき）だけ。

L1 の引き換え:
- hub に `--lock-fd` の口が増え、close-on-exec を忘れると上の 4 の失敗（relay が待つ時間を使い切ってから、エラーで止まる。fail-loud だが、利用者は hub が死んでいるのに使えない）。テストで、upstream の役が fd 3 を持っていないことを確かめる（§12.3）。
- README §4.3 の図と §6.2 の手順を書き換える（§15）。

## 5.2 config を hub に渡す口

- relay は、hub を `hub --config <path> --config-stdin --config-sha256 <hex> --name <name> --key <key> --socket <path> --lock-fd 3` で起動し、hub の stdin（pipe）に、key の計算に使った内容をそのまま書いて閉じる（`exec.Cmd.Stdin` に `os.Pipe` の読む側を渡し、relay が書く側に上限つきで書く。§5.5 の config の書き込み。(A)。PR #52 の Codex のレビューで分かった（2026-12-06）。オーケストレーターの許可。前の版は `bytes.Reader`）。hub（cli）は EOF まで読み、sha256 を照らし合わせてから `RunOptions.ConfigData` に渡す（§3.4）。
- 理由: README §12 の「内容を渡す口」のまま。hub が読む内容は、relay が key を計算した内容と、必ず同じになる（間に編集が入っても）。relay が書いている途中で死んでも、hub は digest が合わないので、途中までの config で起動しない。
- 採らなかった案: hub がファイルを読み、digest だけを照らし合わせる。digest が違えば終了コード 1 にする。作りは小さいが、編集と起動が重なると起動が失敗する（利用者は host で server を起動し直す）。README の文言（内容を渡す）からも外れる。
- 引き換え: README §6.2 の「stdio は `/dev/null` と log へ」の stdin が pipe になる（hub は config を読んだら stdin を使わない）。§15 に案。
- 別の手（PR #37 のレビューの案。手段の選択で、どちらでも成り立つ）: config を `ExtraFiles` の別の fd（4）の pipe で渡し、stdin は `/dev/null` のまま（README §6.2 の文のまま）。引き換えは、hub の引数に fd の番号がもう1つ増えること。このメモは stdin を推す（hub の前景の使い方（`--config-stdin` を手で試す）でも同じ口になり、fd の番号を管理しなくてよい）。

## 5.3 hub の起動（spawn）

- コマンドは `HubCommand`（既定は `[os.Executable(), "hub"]`）に §5.2 の引数を足したもの。cwd は repo root（exec の upstream の cwd もここになる。M1 のメモ §2.1 の「M2 以降は repo root」）。環境は `Options.Env` そのまま（cli は `os.Environ()`。hub は M1 のとおり `CleanPath` に通す）。**注（2026-12-23）:** `PWD` だけは例外で、`Options.Root` に揃える（あれば置き換え、なければ足す。PR #102。README §10 の D110）。
- `SysProcAttr{Setsid: true}`: hub は新しい session の leader になり、制御端末を持たない【実測: 子の sid と pgid が自分の pid になる。Linux と macOS】。**理由は切り離しだけ**（README §6.2 の「`setsid` で detach」）: host の端末や process group への signal は hub に届かない（D43 の SIGHUP は、端末からは来ない）。relay が終わっても hub は動き続ける。
  - 持ち主の確認（D53）の前提ではない。もう1本の判断点 7 が (e)（hub が upstream の子を `Setsid`（子だけの session）で起動する）に決まり、守りの境界は upstream の子の session になった。hub が session leader であることは、確認の前提でなくなった（もう1本の §1.2、§7。前提にする形（(a)〜(c)）に伴うものは、採らなかった案。§14.4）。
- stdin は §5.2 の pipe、stdout と stderr は `hub.log`（`O_WRONLY|O_APPEND|O_CREATE`、0600）の `*os.File`。`*os.File` なので Go は pipe を作らずに fd を直接渡す。relay が終わっても、hub のログは失われず、読まれずに詰まることもない（M1 のメモ §8 の申し送り）。
- relay の stdin と stdout（host との pipe）は hub に継がれない（Go は close-on-exec の立った fd を継がせない。立っていない fd には、下の1文のとおり起動の前に立てる。(A)。Q4 のレビューで分かった（2026-12-06）。オーケストレーターの許可）。relay が終われば、hub が生きていても host は relay の stdout の EOF を見る【実測: 切り離した子を残して親が終わると、host の役は約 200ms（親の寿命）で EOF を読んだ。Linux と macOS】。
  - relay は、hub を起動する直前に、自分の 3 以上の fd のすべてに close-on-exec を立てる（Go は close-on-exec のない fd を子に継がせるので、host から close-on-exec なしで継いだ fd が hub に渡らないように。hub が受けるのは 0〜2 と、`ExtraFiles` で渡す lock だけ）（(A)。PR #52 の Codex のレビューで分かった（2026-12-06）。オーケストレーターの許可）。
  - **fd の一覧は、名前だけを読む（F1。Q5a の PR #62 のコミット `6b0610b` で直した Q4 の不具合。2026-12-07。オーケストレーターの許可）:** `closeOnExec` は、`/proc/self/fd`（読めなければ `/dev/fd`）を `os.Open` と `Readdirnames(-1)`（`readDirNames`）で読み、項目ごとの stat をしない。前は `os.ReadDir` で読んでいた。darwin の `/dev/fd` の項目には種類がないので、`os.ReadDir` は名前ごとに `lstat` を呼び、一覧を取ってから `lstat` までの間にほかの goroutine が閉じた fd で `EBADF`（「ない」ではない）を受けて、一覧の全体が失敗していた。relay は KindPrecondition（「cannot list the open descriptors of the relay to start the hub」）で終わり、待っていた要求は `hub_unavailable` を受けた。Linux の `/proc/self/fd` は種類を返すので、`lstat` を呼ばず、起きない。一覧を取った後に閉じられた fd は、`syscall.CloseOnExec` が誤りを無視するか、Go が新しく開いた fd（もとから close-on-exec が立っている）に立てるだけで、前と同じに扱える（PR #62 の本文の F1）。回帰のテストは `internal/relay` の `TestCloseOnExecWhileClosing`。数字は §17。
- relay は、自分が起動した hub を goroutine で `Wait` し、終了コードを受け取る（relay が生きている間だけ。setsid した子の終了コードも親が受け取れる【実測】）。relay が先に終われば、hub は init（launchd）の子になり、そちらが回収する。二重 fork はしない。
- spawn の直前に、`hub.log` の大きさを控える（§5.7 で、その回の行だけを読むため）。

## 5.4 health の読み方

- `GET /_relay/health` を socket に送る（1回 1 秒の期限。`/mcp` とは別の関数）。
- **使える:** 200、JSON の `status` が `ok`、`key` が自分の key と同じ。
- **待つ:** 接続できない（ENOENT、ECONNREFUSED）、503（`stopping`、`upstream_exited`。印はない。M1 のメモ §6.1）、期限切れ。
- **止まる（終了コード 1）:** 200 か 503 で、`key` が自分の key と違う（空も含む）。ほかの key の hub、または前景で動かした hub が、このパスで listen している。socket は消さない。
- 本文は 4 KiB まで読む。JSON でなければ「待つ」と同じに扱い、期限まで待つ（壊れた応答で止まらない）。
- リダイレクトはたどらず、最初の応答で判断する（3xx は「待つ」）。本文が 4 KiB を超えれば、先頭が正しい JSON でも「待つ」と同じに扱う（(A)。Q4 のレビューで分かった（2026-12-06）。オーケストレーターの許可）。

## 5.5 待つ時間と、待ち方

- 上限 `StartBudget` は `hub.StartBudget(cfg) + 5s`（cli が計算して渡す）。`hub.StartBudget` は README §6.2 の式（docker の `image inspect` 10 秒 + secret の解決 90 秒 + `op` を止めて戻るまで 5 秒 + `ready_timeout`。exec は `image inspect` がなく、持ち主の確認の `upstream.OwnerCheckBudget` 1 秒を足す（§11））。既定の `ready_timeout`（30 秒）で、**docker は 140 秒、exec は 131 秒**（もう1本の判断点 1 = (a) で、hub の中で起動し直さないので、`ready_timeout` は1回分）。余裕の 5 秒は、hub のプロセスの起動と、config の読み込みと、socket の listen の分。
- 待ち方（ループ。100ms おき）:

```
t0 = いま、期限 = t0 + StartBudget
loop:
  socket のパスを決め直す（hub.sock が収まらないなら、毎回 socket-path の記録を読み直す。§3.1 の SocketPath）
  health が「使える」 → つなぐ（自分が起動した hub なら、失敗の記録を消し、自分の lock の fd を閉じる）
  自分が起動した hub が終わった → §5.7
  自分が起動した hub がない:
    TryLock が取れた:
      start-failed が t0 以後 → lock を放し、終わる（B7 = F1。記録の終了コードが 1 なら KindPrecondition、ほかは KindStart。§5.8）
      health をもう一度見る。使えれば lock を放してつなぐ
      起動してよいかを差し込み口に聞く（運転中の起動し直しなら、§8 の session、口 (iii)、上限の順。Q5b。最初の起動では何もしない）（前の版は「§8 の口 (iii) と上限」。Q5b の実装（PR #64）で session を足した）
        だめ → lock を放し、start-failed を書かず、socket も消さずに、口が返した *Error で終わる（断ると決めたときは KindLost、決めるために要る state（hub.log、respawns）を読めない、書けないときは KindPrecondition。§8）（前の版は「口が返した KindLost で終わる」。Kind の分け方は、オーケストレーターが 2026-12-07 に決めた。PR #64 のレビューの C1）
      socket のパスを決め（代わりの socket を選び直したら、もう一度見る。§5.6）、stale な socket（と、古い記録の先）を消し、hub を起動する（§5.3）。期限 = 起動の時刻 + StartBudget（(A)。実装にそろえた（2026-12-06）。オーケストレーターの許可。前の版は「stale な socket を消し、socket のパスを決め」の順で書いていた。`internal/relay/start.go` の `underLock`）
      config を hub の stdin に書き切る（ctx を見ない。上限つき）
    取れない → 待つ（ほかの hub が起動中か、止まる途中）
  いま >= 期限 → 時間切れ（下）。期限の後は、新しい問い合わせを始めず、lock を取らず、起動しない（(A)。Q4 のレビューで分かった（2026-12-06）。オーケストレーターの許可）
```

- **期限の決まり（(A)。Q4 のレビューで分かった（2026-12-06）。オーケストレーターの許可）:** 期限は待つのをやめる時点で、期限の前に始めた health の問い合わせが期限をまたいで「使える」と答えたら、それを使う（lock の前でも、lock の中でも同じ。lock の中の問い合わせは、期限の前に lock を取ったときだけ始まる）。lock の中の問い合わせは、残りの時間で短くせず 1 秒のまま（短く切ると、答えの遅い socket を stale と取り違えうる）、期限は差し込み口の前と、hub を起動する直前に見る。ループの先頭の問い合わせ（lock を取る前の既知のパスと、自分が起動した hub の socket）は、1 秒と残りの時間の短いほうで切る（(A)。実装にそろえた（2026-12-06）。オーケストレーターの許可。前の版はこれらの問い合わせの長さを書いていなかった。`internal/relay/start.go` の `start` の `lookTimeout`）。
- **既知のパスと、選んだ代わりの socket（(A)。Q4 のレビューで分かった（2026-12-06）。オーケストレーターの許可）:** lock の中で、記録や `hub.sock` の既知のパスに「使える」hub がいれば、それを使う（擬似コードの「health をもう一度見る」）。代わりの socket を選び直したときは、古い記録と同じパスでも、選んだ後にもう一度見て、既知のパスと同じに読む（「使える」なら使い、それ以外で何かがいれば止まる。(A)。fallback の名前の PR で決めた（2026-12-06）。オーケストレーターの許可。§5.6）。
- 擬似コードの「差し込み口に聞く」の2行は (A。レビューの後)。口の位置、だめなときの終わり方、既定（nil なら起動してよい）は §13.3 の Q4。
- **期限の起点（(A)。Q4 の実装で分かった（2026-12-06）。オーケストレーターの許可）:** 自分の hub がない間の期限は t0 + StartBudget で、自分で起動したら「起動の時刻 + StartBudget」に置き直す（止まる途中の古い hub を待った後でも、自分の hub に StartBudget の全部を与えるため。§8 の待ちの見積もりと合う）。`start-failed` と比べる t0 は変えない。
- **config の書き込み（(A)。Q4 の実装で分かった（2026-12-06）。オーケストレーターの許可）:** config は、hub を起動した直後に `ctx` を見ずに書き切ってから待つ（取り消しの直後に relay が終わると、途中で切れた config で hub が 1 で終わり、記録する者がいなくなるため）。上限（5 秒）を超えたか書き込みが失敗したら時間切れと同じ扱いにし、hub が先に終わって `EPIPE` になったら、hub の終了コードで §5.7 の扱いにする。
- 時間切れ: 自分が起動した hub が生きていれば、SIGTERM を1回送り（hub は後始末をして止まる）、`hub.StopBudget(kind) + 2s` まで終了を待って、記録は `timeout`、Kind は KindStart で終わる（hub の終了コードは stderr に書くだけ。§5.7 の細部）（SIGKILL は送らない。S10）（(A)。実装にそろえた（2026-12-06）。オーケストレーターの許可。前の版は「終了コードを §5.7 のとおりに報告する」で、§5.7 の細部の「終わった場合も KindStart」と食い違って読めた。`internal/relay/start.go` の `timedOut`）。最悪は docker で約 190 秒。ほかの relay が起動した hub なら、signal を送らずに、KindStart で終わる（「別のセッションの hub が ready にならない。`hub.log` を見る」）。
- 待ち始めに、stderr に1行: 自分が起動するときは `mcp-repo-relay: starting the hub for "<name>"; 1Password may ask for approval (waiting up to <N>s)`。ほかの hub を待つときは `... waiting for the hub for "<name>" that another session is starting`。README §6.2 の「1Password の承認待ち」に当たる（relay は、hub が secret の段にいるかを知らないので、「出うる」と書く）。
- 待っている間も、stdin は読む（§6.2）。`server/discover` は hub を待たずに扱う（単独で `id` のあるものには、すぐ答える。batch と `id` のないものは §10.2 の決まりのとおり）。ほかのメッセージは、hub につながるまで待たせる（順番を保つ。§6.6）。待っている間に stdin が閉じるか signal が来たら、**hub は止めずに**、relay だけが終わる（hub は起動を続け、次の relay がそれを使う。これは config を全部 hub に引き渡せた場合。引き渡しの途中で relay のプロセスが終わった場合は §16 の Q5a の分かっている限り）。

## 5.6 stale な socket と、kill -9 の後

- lock が取れたときに socket（または `socket-path` の記録の先）が残っていれば、それは stale。`state.RemoveStaleSocket`（socket の種類のときだけ消す。普通のファイルや symlink ならエラーで止まる）。消す前に health をもう一度見るのは、lock を持たない hub（前景の hub を誤って同じパスに向けた場合）を消さないため（§5.4 の「止まる」になる）。
- lock の中で見た socket に何かがいれば、stale ではないとして、何も消さず、起動せず、lock を放して KindPrecondition で終わる（`XDG_STATE_HOME` か `TMPDIR` を変える案内。本文は出さない）。「何もいない」と読むのは、接続できなかった（`ENOENT`、`ECONNREFUSED`）ときだけ。接続はできたが答えが読めなかった（時間切れ、途中で切れた）ときと、ほかの失敗は、「何かがいる」と読む。既知のパスでは「使える」hub は使い（§5.5）、選び直した代わりの socket では、古い記録と同じパスでも選んだ後にもう一度見る（state dir の外のパスなので、手で起動した hub などがいても、この state dir の lock では分からないため）。選んだ後に見た結果は、既知のパスと同じに読む: 「使える」なら lock を放してそのパスを使い（起動しない）、別の key の hub なら止まり、それ以外で何かがいれば止まる。名前は state dir ごとに違うので（§4.4）、そこに答える同じ key の hub は、同じ key の別の state dir の hub ではなく、既知のパスと同じに使ってよい。前は「使える」でも使わずに止まっていたが、その記録が残り、次の relay はそれを使う、という食い違いがあった（(A)。fallback の名前の PR で決めた（2026-12-06）。オーケストレーターの許可）。起動の失敗の後に socket を消すときも、同じ読み方で、何かがいれば残す（(A)。Q4 のレビューで分かった（2026-12-06）。オーケストレーターの許可）。
- hub が kill -9 されたとき: lock は kernel が放し（upstream も close-on-exec で fd を持たない）、socket のファイルは残る。次の relay は lock を取り、stale な socket を消して、新しい hub を起動する。残った upstream（exec の子と、コンテナ）は残る（M3 の掃除。コンテナには `mcp-repo-relay.key=<key>` の label がある）。新しい hub は新しい port（exec）と新しいコンテナ名（D50）を使うので、ぶつからない。
  - **注（2026-12-10。M4 の P5）:** M3 は、残った upstream を消さず、知らせるだけにした（D76。`docs/design/m3-lifecycle.md` §0.4 の M2-3、M2-6、§5）。手がかりを記録し、次の hub が `hub.log` に数を、`ps` と `doctor` が中身を出す（PR #74、#76、#77、#79）。
- この規則（取れたら stale）は、B1 = L1 だから成り立つ（採らなかった L2 では、lock が取れても hub が起動中でありうる）。

## 5.7 hub が ready の前に終わったとき

relay が知るのは、自分が起動した hub の終了コードだけ（ほかの relay が起動した hub は、lock が空くことで分かる）。

下の表の終了コードは、ふつうの終わり（signal を扱う前に結果が出た場合）の対応。入口が最初の signal を扱った後に届いた結果は、どの Kind でも終了コード 0（§9.2 の「signal の後の結果」）。

| hub の終了 | relay の扱い |
|---|---|
| 0 | 起こらないはず（ready の前の取り消し）。KindStart（終了コード 2） |
| 1（config、前提、コマンドラインの誤り。何も起動していない） | **KindPrecondition（終了コード 1）**。README §8 の relay の 1（設定や前提のエラー）に合わせる（`op` がない、`env:` の変数がない、持ち主の確認の自己試験の失敗、など）。案内は「hub は起動しなかった（設定か前提の誤り）」 |
| 2、3、4、signal による終了、そのほか | KindStart（終了コード 2）。案内に「upstream かコンテナが残っているかもしれない（コンテナは `docker ps --filter label=mcp-repo-relay.key=<key>`）」を足す |
| 待つ時間を超えた（§5.5） | KindStart（終了コード 2） |

- どの場合も、relay は、lock を持ったまま（自分の fd がある。§5.1 の 3）、`start-failed` を書き（§5.8）、stale な socket を消し（D48 の「残りを探す」のうち、M2 でやる分）、自分の fd を閉じ、`hub.log` のその回の分（§5.3 で控えた位置から、自分の fd を閉じる直前に測った `hub.log` の大きさまで。fd を閉じた後に次に lock を取った relay が起動した hub の行を写さないため。【(A)。実装にそろえた（2026-12-06）。オーケストレーターの許可】前の版は終わりの位置を書いていなかった。`internal/relay/start.go` の `hubLogEnd`、`copyHubLog`）から、hub が自分で書いた WARN と ERROR の行と、`mcp-repo-relay: ` で始まる行を、最大 50 行、16 KiB まで自分の stderr に写し、最後に `hub.log` のパスを出す。
- **行の選び方（契約）:** slog の text の行は、行頭が `time=<値> level=<値> ` の形（M1 の hub の CLI。`slog.TextHandler`）。**行頭の2つ目の欄がちょうど `level=WARN` か `level=ERROR` のときだけ**写す（行のどこかに `level=ERROR` があるか、では選ばない。`level=INFO msg="upstream output" line="... level=ERROR ..."` のような upstream の出力の行を写さないため）。`mcp-repo-relay: ` は行頭で比べる（upstream の出力の行は `time=` で始まるので当たらない）。どちらでもない行（panic の stack など）は写さない。テストは §12.3。
- 写す行を絞る理由: hub が自分で書く行（WARN、ERROR、エラーの行）は、D34 で secret と upstream のバイト列を含まない。`level=INFO` の `upstream output`（upstream の出力。解決した secret だけを伏せたもの）は含みうるので写さない（host は relay の stderr を自分のログに残す）。`op` が失敗したときの `Detail`（ERROR の行）は写す（D39。前景の hub でも stderr に出るもの）。
- **1 を除くか（D48 の申し送り）:** M2 では、どの 0 でない終了でも、socket を片づけて案内を出す（同じ扱い）。違うのは案内の文と relay の終了コード（上の表）だけ。理由: M2 の「探す」は socket だけで、何も残っていなくても無害（D48 と同じ考え）。`log.Fatalf` の稀な 1（M1 のメモ §11.2）も、socket はこれで片づく。コンテナとプロセスを探して消すのは M3（§16）。
  - **注（2026-12-10。M4 の P5）:** M3 は、探して知らせるが、消さない（D76）。起動の失敗の案内の `docker ps --filter label=...` と同じ形で、`doctor` が知らせる（`docs/design/m3-lifecycle.md` §0.4 の M2-22、§5.4。PR #79）。
- 起動の失敗の後は、そのまま終わる（終了コードは上の表のとおり 1 か 2。signal を扱った後なら 0。§9.2）。host に送った要求（ふつうは `initialize`）には、§7.4 の error を返してから終わる。運転中に起動し直した hub の失敗（§8）も同じ表で扱う。
- 待っていたほかの relay は、hub の終了コードを受け取れないので、`start-failed` の1行に書かれた終了コードで同じ対応をする（1 なら 1、ほかは 2。B7 = F1。§5.8）。
- **細部（(A)。Q4 の実装で分かった（2026-12-06）。オーケストレーターの許可）:**
  - `StartFailedSince` がエラー（読めない記録）を返したら、lock を放し、KindPrecondition で終わる。文には記録のパスを書き、中身は引用しない。形の違う記録には「消す」の案内を添え、読み出しの失敗（開けない、読めない、大きさの上限を超える）には失敗の分類か上限だけを添え、「消す」は書かない（(A)。PR #52 の Codex のレビューで分かった（2026-12-06）。オーケストレーターの許可。前の版は、どちらにも「消す」を書く形だった）。
  - hub を起動できなかった（`cmd.Start` の失敗。hub は一度も動いていない）ときは、`start-failed` を書かずに lock を放し、KindPrecondition で終わる。
  - 時間切れの SIGTERM の後、`StopBudget` の間に hub が終わらなければ、`timeout` を書き、自分の fd を閉じ、socket は消さずに（hub が lock を持っているので stale ではない）、KindStart で終わる。終わった場合も、記録は `timeout`、Kind は KindStart で、終了コードは stderr に書くだけ。
  - SIGTERM を送った後の終わりの待ちの間に `ctx` が終わったら、待ちをすぐにやめ、`timeout` を書いて KindStart で終わる（時間切れが先に決まったので、取り消しの扱い（SIGTERM を送る前なら、SIGTERM も記録もなしに `ctx.Err()` を返す）にはしない）（(A)。PR #52 の Codex のレビューで分かった（2026-12-06）。オーケストレーターの判断）。~~Q5a も付け替えない~~（この部分は、オーケストレーターが 2026-12-07 に取り下げた。PR #62 のレビューの I1）。starter の動き（`timeout` を書き、KindStart を返し、stderr に行を書く）は、そのまま。変わったのは relay のプロセスの終了コードだけで、§9.2 の「signal の後の結果」の決まりで 0 になる: 中継（`proxy.go`）は、`ctx` が終わった後の `connect` の失敗を捨てて nil を返し（§13.3 の Q5a）、入口は、最初の signal を扱うときにまだ届いていなかった結果を、どれも終了コード 0 にする（§9.1、§9.2）。`connect` の `ctx` は、stdin の終わりでも中継が取り消す。そのときも中継は `connect` の戻りを待って受け取り、その値を捨てて（`stopConnect`）、nil を返す（`stop`）ので、終了コードは前から 0。取り下げの理由: §9.2 は「signal で止まった = 0」。付け替えないことを守るには `proxy.go` に例外の経路が要り、それで得るものは終了コードだけ。起動の失敗は、`start-failed` の記録と stderr の行で伝わる。
  - 起動の前の state の失敗（`TryLock`、`RemoveStaleSocket`、`hub.log` を開くこと、など）は KindPrecondition。運転中の起動し直しの口（§8）が、決めるために要る state（口 (iii) の `hub.log` の読み取り、`respawns` の読み取りと書き込み）に失敗したときも、同じ扱いで KindPrecondition（起動しない。`start-failed` も `respawns` も書かない）（オーケストレーターが 2026-12-07 に決めた。PR #64 のレビューの C1。§8 の「口の中の順番と戻り値」）。`MarkStartFailed` の失敗は stderr に1行を書き、もとの失敗の Kind で終わる。ready の後の `ClearStartFailed` の失敗は stderr に1行を書き、つなぐのは続ける。
  - `hub.log` から写す行が 50 行か 16 KiB を超えるときは、末尾を残す（hub の最後のエラーの行が後ろに来るため）。1行で 16 KiB を超える行は、切らずに飛ばす。

## 5.8 起動に失敗したとき、待っていたほかの relay（B7 = F1）

N 個の relay が同じ hub を待っていて、その起動が失敗すると、lock が空き、待っていた relay が順に lock を取る。決定（B7 = F1。2026-12-05）は、**全部が失敗で終わる**: lock を取ったとき、失敗の記録（`start-failed`）が自分の待ち始め（t0）以後なら、hub を起動せずに終わる。承認ダイアログは1回の失敗につき最大 1 回（hub を起動した relay が先に死んだ場合は 2 回。下の「抜け」）。承認を誤って閉じたような一時的な失敗でも、待っていた全部の relay が失敗で終わり、利用者は host で server を起動し直す。採らなかった案（F2、F3）は §14.4。

F1 の手順:
- 失敗した hub を起動した relay は、lock を放す前に `start-failed` を書く（§5.7）。1行に、hub の終了コード（か `timeout`）と時刻。
- 待っていた relay は、lock を取ったとき、`start-failed` の時刻が t0 以後なら、hub を起動せずに終わる（「別のセッションで起動した hub が失敗した。`hub.log` を見る」）。終了コードは、記録の終了コードが 1 なら 1、ほかは 2（§5.7 と同じ対応。§9.2）。t0 より前の記録なら、記録は古いので、起動し直す（利用者が直した後の、新しい relay）。
- hub が ready になったら、起動した relay が `start-failed` を消す。
- 時刻は同じマシンの時計（`start-failed` の1行に書いた `time.Now` と、待ち始めの `time.Now`）で比べる。ファイルの mtime では比べない。ファイルシステムが mtime を秒の精度でしか持たないと、待ち始めが `.400` 秒、記録が同じ秒の `.600` 秒のとき、mtime が `.000` 秒になり、失敗を見落とす。読めない記録と、形の違う記録はエラーで、待っていた relay は hub を起動し直さない（(A)。Q1 のレビューで分かった（2026-12-06）。オーケストレーターの許可）。
- 理由: このツールの目的は承認ダイアログを減らすこと。起動の失敗の多くは、利用者の操作が要るもの（承認を断った、config の誤り、image がない、`op` がない）で、繰り返しても同じになる。fail-loud（README §15）の線にも合う。
- B1 = L1 との組: hub を起動した relay は、結果が出るまで自分の fd を持つ（§5.1 の 3）ので、記録を書く者が決まる。
- 抜け: hub を起動した relay が、hub より先に死ぬと（host が打ち切った）、その hub が失敗しても `start-failed` を書く者がいない。待っていた relay の1つが lock を取って、もう一度起動する（F1 でも承認は最大で2回）。hub 自身に書かせれば塞げるが、hub が relay の取り決めを知ることになるので、M2 では受け入れる（§16）。
- **分かっている場合: 失敗の後に、新しい relay が起動に成功したとき（(A。レビューの後)。Codex の最後の確認の 2）。** 起動が失敗して lock が空いたとき、待っていた relay（t0 が失敗より前）より先に、新しい relay（host が server を起動し直したなど。t0 が失敗より後なので、`start-failed` は古い記録と読む）が lock を取ると、新しい relay は hub を起動する（承認が出る）。B1 = L1 で、新しい hub は終わるまで lock を持つので、待っていた relay は `TryLock` が取れず、`start-failed` を見ないまま、ループの先頭の health が「使える」になった時点で、その新しい hub につながる（§5.5。新しい relay が ready で `start-failed` を消すので、後から見ることもない）。
  - F1 との関係: F1 の「全部が失敗で終わる」は、失敗した起動の回を待っていて、lock を取って `start-failed` を見た relay についての決まり。この場合の待っていた relay は、その失敗を見る前に、別の起動の回が成功した hub につながる。このメモは、この場合を F1 の外の、分かっている場合として書く（F1 の文面は変えない）。
  - 承認の回数: 失敗した起動の回の承認は 1 回のまま。新しい hub の承認は、新しい relay の最初の起動の分（利用者か host が server を起動し直した操作に結びつく1回）で、待っていた relay がつながることでは増えない（待っていた relay が自分で起動し直すことはない）。F1 の目的（承認の回数を抑える）に反しない。
  - 害: 待っていた relay は、動いている hub につながるだけで、失敗した起動の回の誤り（承認を断った、など）を、利用者が見ないまま続けることになる。誤りが利用者の操作の要るものなら、新しい起動の回も同じように失敗するはずなので、この場合は起きにくい【推測】。
  - 直す案（採らない）: 待っていた起動の回の失敗を、次の成功の後も見分けられるようにする（たとえば `start-failed` を消さずに世代の番号を持たせる）。`start-failed` の形と §3.1 の宣言が変わるので、このメモでは入れない。
  - テスト: §12.3 の `relay`（起動）の行。
- **分かっている場合: 記録の時刻と、時計の巻き戻し（(A)。オーケストレーターの許可（2026-12-06）。PR #44 の Codex の確認）。** `start-failed` の1行の時刻は、rename で記録を置く前に採る。その間に待ち始めた relay と、時計が巻き戻ったときの relay は、新しい記録を古いと読み、hub をもう一度起動する。帰結は、多くて1回の余分な起動（承認が1回増える）で、受け入れる。
