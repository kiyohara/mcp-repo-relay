# 8. テスト

## 8.1 制約（CLAUDE.md、README §14.1）

- テスト中に `go` を呼ばない。別のプロセスは、テスト用バイナリの起動し直し（`internal/upstream/main_test.go` の子の役に足す）。`internal/testutil` は `_test.go` だけ。
- **時間に頼らない:** 場面は、`execHooks` の `beforeDial`、`afterDial`（決定的な順番）、子の役の合図の行（`listening on`、`closed`）、ファイルの lock で作る。競争の形（G' の競争）は、回数と「届いた数が 0」を見るもので、時間で通るテストにしない（上限の時間は打ち切りにだけ使う）。
- socket は `t.TempDir()` の下の 0700 のフォルダ（いまの helper）。
- ダミーの token は `github_pat_dummy` で始める。相手の役は `Authorization` がそれで始まるかだけを数える。
- macOS の確認は CI（Linux）では見えない。**`scripts/test-darwin.sh ./internal/upstream ./internal/hub ./internal/cli` と、`--race` を付けた同じ実行を、この PR では必ず回す**（プロセスと socket を扱う変更。CLAUDE.md）。

## 8.2 単体（`internal/upstream`。テストのプロセスの中の listener、自分の group で確かめる）

| テスト | 確かめること | OS |
|---|---|---|
| `TestOwnerSelf` | 自己試験の (a)〜(c)。`CheckOwnerSupport` が nil | 両方 |
| `TestOwnerFindRules` | 素の `127.0.0.1` は通る。`SO_REUSEPORT` は `reuse_port`。`0.0.0.0` と `[::]` の子は `no_listener`。空いた port は `no_listener` | 両方 |
| `TestOwnerRowsNarrow` | 同じ uid の `[::]` v6only を子の隣に並べても、Find と Recheck が通る（DoS の行） | Linux |
| `TestOwnerRowsStrict` | 壊れた行（差し替えた読み手）は `unreadable`。同じ inode の行が重なっても1つに数える | Linux |
| `TestOwnerPidReuse` | 差し替えた読み手で、fd を読んだ後の stat（Linux）か `proc_bsdinfo`（macOS）の開始時刻か pgid を変えると、そのプロセスの fd を数えず、Find が断る。子が reap された後の Find は断る | 両方 |
| `TestOwnerLatchErr` | latch の後の `Err` が `*OwnerError`（`ErrNotVerified`）で、その後に `Stop` を呼んでも変わらない。`Stop` が latch より先なら nil。latch の後に子が自分で終わっても `*OwnerError`。`Done` の後の latch は `*ExitError` を変えない。latch の自己停止と後の `Stop` が同じ結果を返す（kill の差し替えで `ErrLeftBehind` を作り、両方に出る） | 両方 |
| `TestOwnerLateReusePort` | G': Find の後に子が `SO_REUSEPORT` を立てると、相手が閉じた後でも Recheck が `reuse_port` | 両方 |
| `TestOwnerGapA` | 隙 A: Find の後に子が閉じ、相手が取ると `changed` | 両方 |
| `TestOwnerBuffers` | 最初のバッファを小さくした差し替えで、300 listener の中から見つける。上限で断る | macOS |
| `TestOwnerOffsetsBroken` | offset を差し替えた（壊した）とき、自己試験が失敗する（「port を取られた」と取り違えない） | macOS |
| `TestOwnerUnsupported` | `owner_other.go` は常に断る（ビルドタグのため、そのOSでしか走らない。CI では走らない。ビルドだけ確かめる。確かめ方は O1 の完了条件の freebsd の vet。§9.1【(A)。2026-12-05 のレビューの後に足した。まだレビューを経ていない】） | — |

## 8.3 場面（調査メモの場面を自動テストに。D53 の「組んだ後に、場面 J、G、G' を含めて当て直す」を担う。§7.4）

`StartExec` で子の役（`internal/upstream/main_test.go` に足す）を起動し、`Upstream.Dial` を `http.Transport` の `DialContext` にした client で要求を送る。相手の役はテストのプロセスの中の listener。各場面は、断った時点（ready／張る前／張った後）を数え、「トークンが相手に届いた数が 0」と「確認が断った」を両方見る。子は、製品と同じく `Setsid` で起動される（判断点 7 = (e)。§7.1）。

| 場面 | 作り方（時間に頼らない形） | 期待 |
|---|---|---|
| S1 | port を選んだ後、子の起動の前に相手が取る（`StartExec` の前に bind）。**子の役は、bind に失敗しても終わらず、`StartExec` が止めるまで生きる形にする**（`waitReadyWith` は ready の応答の後にも子の終了を見て、終わっていれば `StageExited` にする【読んだ: `upstream.go` の `waitReadyWith`】。子が bind の失敗で先に終わると、Find の前に `StageExited` になり、`StageOwner` に決まらない）【(A)。2026-12-05 のレビューの後に足した。まだレビューを経ていない】 | `StageOwner`（`no_listener` か `other_listener`）。届いた 0 |
| S2、S3 | 子の役に「合図のファイルができるまで listen しない」を足し、相手が取ってから合図を作る | `StageExited` か `StageOwner`。届いた 0 |
| S4 | S1 で相手が 404、`ReadyAnyStatus`（子の役は S1 と同じく、Find まで生きる形） | `StageOwner` |
| R1 | 子の役に「`/close` を受けたら listener を閉じて `closed` を出して終わる」を足す。`closed` を見てから相手が取り、要求を送る | `Dial` が `changed` か `no_listener` で断り、latch。`Done` が閉じる。`Err` は、latch が `Done` より先なら `*OwnerError`、子が先に終わって `Done` が先に閉じれば `*ExitError`（§5.1 の契約。どちらになったかをテストが記録し、どちらでも終了コード 3 の経路）。届いた 0 |
| R2 | R1 に、孫が出力の pipe を持つ形（いまの子の役の `-linger` の形） | 同じ |
| R3 | 子が listener を閉じて生き続ける（`closed` の後も終わらない） | `Dial` が断り、upstream が子を止める。`Err` が `ErrNotVerified`。届いた 0 |
| J（同じ session） | テストのプロセスから、`setpgid(0, 子の pid)` する役を起動（同じ session。テストのプロセスは leader でない。前景の hub の同じ端末の job と、hub の子の `op` に当たる） | `EPERM`。相手の役が port を取っても、確認が断る。届いた 0 |
| J（別の session） | 同じ役を `Setsid` で起動 | `setpgid` が `EPERM`、起動の確認が断る |
| J（子孫） | 子の役が起動した孫が、`setpgid(0, 0)` で group を出てから戻り、先に port を取る | **破れる**ことを確かめる（守りの外の記録。upstream の子孫） |
| 子の session と端末 | 子の役が、自分の sid と pgid と、`/dev/tty` を開いた結果を報告する。`StartExec` を動かす hub の役（テスト用バイナリの起動し直し。SIGINT と SIGHUP を捕まえる）の group に、SIGINT と SIGHUP を送る | sid = pgid = 子の pid。`/dev/tty` は開けない。子は signal の後も生きていて、hub の役の `Stop` で止まり、残らない。hub の役に制御端末を持たせるか（pty）は O1 に任せる（§7.4） |
| G | 子の役が最初から `SO_REUSEPORT` | `StageOwner`（`reuse_port`） |
| G'（hook） | `beforeDial` で子の役に `SO_REUSEPORT` を立てさせ（合図）、相手が bind、`afterDial` の前に閉じる | 張った後の確認が断る。届いた 0 |
| G'（競争） | 子が後から立て、相手が bind・accept・閉じるを繰り返す。要求の回数で打ち切る | 届いた 0 |
| 隙 A | `beforeDial` で子の役が listener を閉じ、相手が取る | 張った後の確認が断る。届いた 0 |
| 自己試験の失敗 | 差し替えで自己試験を失敗させた `hub.Run` | `PhasePrecondition`。`op` の呼び出し 0 回（op のモックの記録） |
| hub の流れ（運転中の失敗） | 確認が運転中に断った `hub.Run`（子の役が ready の後に `SO_REUSEPORT` を立てる、か listener を閉じて生き続ける） | 502 `upstream_not_verified` → `PhaseRuntime` で、`errors.Is(err, upstream.ErrNotVerified)`（`Run` が nil を返さない。§5.1 の必須 2 の契約）、socket が消え、子が残らない。ログとエラーにダミーの token がない |
| hub の流れ（G' か隙 A を transport ごと） | `runHooks.startExec` で本物の `Upstream` を包み、包んだ `Dial` の中で、本物の `Dial` を呼ぶ前に子の役と相手の役を動かす（隙 A: 子が listener を閉じ、相手が取る。G': 子が `SO_REUSEPORT` を立て、相手が bind する）。`hub.Server` の transport、注入ヘッダ、`requireNoLeak` を通して当てる（両方の OS。PR #36 のレビューの推奨 8） | 張る前の確認が断る。相手に届いた 0。502 `upstream_not_verified`。張った後の確認（④）を hub の流れで決定的に当てる口は、`upstream` の非公開の `execHooks` に `internal/hub` のテストから届かないので、O1 の単体（G'（hook）、隙 A）に任せる。hub の流れでも要ると分かれば、口の形は O2 で決める |
| cli（終了コード） | hub の役で、運転中に確認が断る形（上の子の役） | **終了コード 3**（判断点 3 = (a)）。`Phase` だけでなく、プロセスの終了コードで見る |
| cli（完了条件） | hub の役で、exec の完了条件の流れが通る（`initialize` → `tools/list` → `tools/call`）。役の起動はいまのまま（子の `Setsid` は `StartExec` の中） | |

- **注: 「G'（hook）」の行（`TestOwnerSceneGLateHook`）。実装の後に分かったこと（2026-12-09。PR #83）。** main の CI で一度、張った後の確認が `reuse_port` でなく `changed` で断った。確認は断った（ログの行と、upstream の停止が見えた）。トークンが届かないことは、`Dial` のコード（`exec.go` の張った後の確認。空でない理由は、どれも、何も書く前に接続を閉じて latch する）から言える。ただし、あの実行は、理由の確かめで先に止まり、ログ、`Err`、届いた数の確かめまで進んでいない。もっともらしい説明は、相手が `afterDial` の後も開いていて、確認が表を読む最中に閉じたこと（§3.2.2 の注。CI での順そのものは確かめていない）。テストは、相手の `Close` が listener そのものも閉じてから戻る形にし（`http.Server.Close` は、`Serve` が登録した後の listener しか閉じない）、テストを直列にした（並行するテストが fork したプロセスは、exec まで listener の写しを持つ。`owner_unit_test.go` の `ownGroup` のコメントと同じ理由）。受け入れる理由（`reuse_port` か `other_listener`）と、安全の側の確かめは変えていない。【実測: Linux の `dev` コンテナ。`Serve` を一時的に 20ms 遅らせると、直す前は `other_listener` が 50/50、直した後は `reuse_port` が 50/50】
- いまの exec の `hub.Run` のテスト（`TestRunFlow` など）は、何も足さずに確認を通る見込み。テストの子の役（偽 upstream、`internal/upstream` と `internal/hub` と `internal/cli` の `main_test.go` の upstream の役）は、どれも `127.0.0.1:<port>` に Go の既定の形で listen している【読んだ】ので、R1〜R3 を守る。
- **例外: `internal/hub` の `TestRunTakenAfterReady`**（(A)。O1 の実装で分かった（2026-12-06）。オーケストレーターの許可）。このテストは S2 の形（別の listener が ready の確かめに答え、子はまだ listen していない）を作り、`Run` が ready になってから子の bind の失敗で終わることを期待していた。O1 の ready の後の Find で、`Run` は ready の前に `PhaseUpstream`、`StageOwner` で終わるので、O1 だけの main ではこのテストが落ちる【実測: Linux と macOS、race の有無とも】。**O1 がこのテストを書き換える**（期待: `PhaseUpstream`、`StageOwner`、`ErrNotVerified` で終わり、別の listener には ready の確かめだけが届き、注入ヘッダは届かない）。hub の製品のコードは触らない。テストの helper の `portTaken`（`startReady` と `runOnce` が、port を取られた起動をやり直す判定）は変えない（PR #46 の Codex のレビュー (b)。`StageOwner` で理由が `no_listener` の終わり方は、port の競合と正当な子の見落としを分けられないので、やり直しの対象に足すと、後者の断続的な回帰がやり直しで隠れる。ほかのテストの listener に port を取られた起動の扱いは O2 に任せる）。
- `internal/cli` の hub の役（`hub_test.go` の `hubSetup.start`）は、いまのまま `SysProcAttr` なしで起動する【読んだ】。子の `Setsid` は `StartExec` の中にあるので、cli のテストの起動を変える必要はない（いまの cli のテストが `Setsid` の子で通ることは【PR #36 のレビュー（2回目）の実測】）。

## 8.4 別の uid（自動にできるか）

- **Linux:** `dev` コンテナは root で動くので、`SysProcAttr.Credential` で uid 65534 の相手を起動できる。ただし、`go test` のテスト用バイナリはコンテナの `/tmp` の 0700 のフォルダにあり、uid 65534 は実行できない【レビューの実測。PR #33 のコメント §11】。テストの中で、テスト用バイナリを `os.MkdirTemp` のフォルダに写し、そのフォルダを `chmod 0755` にして起動する形なら書ける【推測】（`os.MkdirTemp` が作るフォルダは 0700 なので、chmod が要る。PR #36 のレビューの細部 16）。**root のときだけ走らせ、そうでなければ skip** する（CI の ubuntu のランナーは root でない【推測: GitHub の hosted runner は `runner` ユーザー】ので、CI では走らない。`scripts/dev.sh check` では走る）。子がふつうのユーザーの組（調査メモ §10）も、同じ形で書ける【推測】。ただし、**確認の側（Find を行うプロセス）と子は同じふつうの uid にし、相手だけを別の uid にする**（本番と同じ形。子だけを別の uid にすると、§4.2 の「子が別の uid になる」の条件になり、別のことを試すことになる）。テストのプロセス（root）から、写しのテスト用バイナリを uid X で起動し、その中で `StartExec` と Find を行い、相手を uid Y（X と別）で起動する形【推測】。書くのは O1（§9.1）。**必須の組:** (1) 確認の側と子が root、相手が uid 65534。(2) 確認の側と子が同じふつうの uid、相手が別のふつうの uid。(1) が書けないときは、O1 を merge に出す前にオーケストレーターに報告する。(2) が書けないときは、O1 の PR の本文に理由を書き、§11.2 の未確認に残す【(A)。2026-12-05 のレビューの後に足した。まだレビューを経ていない】。O1 への手がかり: uid 65534 で起動する相手の `Dir` は、写しを置いた 0755 のフォルダにする（既定のままだと、cwd がテスト用バイナリの cwd（`dev` コンテナでは bind mount のパッケージのフォルダ）になり、uid 65534 がそこに `chdir` できない恐れがある）【(A)。2026-12-05 のレビューの後に足した。まだレビューを経ていない】。
- **macOS:** 別のアカウントが要る（ホストにアカウントを作らない決まり）。**手動の手順として `docs/manual-test.md` に足す**（O2。§10.4）: 2つ目のユーザーで、各形（`127.0.0.1` の素、`127.0.0.1` の `SO_REUSEPORT`、wildcard、v6only の `[::]`）の bind を試し、場合ごとに期待値を分けて見る【(A)。2026-12-05 のレビューの後に足した。まだレビューを経ていない】:
  - **相手の bind が失敗した**（子が listen している port に、`127.0.0.1` の素か `SO_REUSEPORT` で並べようとした。`EADDRINUSE` の見込み）: hub の確認は通り、hub 経由の要求は子に届く。
  - **相手が子と並べた**（wildcard、v6only。§3.3.5 のとおり、`127.0.0.1` への接続は受けない見込み）: hub の確認は通り、hub 経由の要求は子に届き、相手が受けた接続は 0。
  - **相手だけが port を持つ**（子の起動の前に取った、子が listener を閉じた後に取った）: 確認が断る形を見るには、手順で条件をそろえる。起動のとき: 相手が有効な ready の応答を返し（`ready_path` の 200。空なら何でも）、子は bind に失敗しても Find まで生きている（§8.3 の S1 と同じ子の役）→ `StageOwner`。運転中: 子は listener を閉じても生きていて、hub への新しい要求が新しい接続で Recheck に進む（§8.3 の R3 と同じ形）→ 502 `upstream_not_verified`。子が先に終わったときに見える結果（起動のときの `StageExited`、運転中の `Done` の後の 503 `upstream_exited`。§6.3 の 3）も正しい結果（hub は相手に転送していない）。どの場合も、相手に届いたトークンは 0（④で断った接続は、張られた後に何も書かれずに閉じる。§3.1）【(A)。2026-12-05 のレビューの後に足した。まだレビューを経ていない】。
  - 上のどれにも当たらない結果（たとえば、子が listen している間に相手の `127.0.0.1` の bind が通った）は、記録して報告する（確認の前提が崩れている）。

## 8.5 macOS のコードを CI で見えるようにする（判断点 8 = (a)。PR は O0）

- いまの CI と `scripts/dev.sh check` は、darwin のファイル（`_darwin.go`、`.s`）をコンパイルしない【読んだ: `.github/workflows/ci.yml`、`scripts/dev.sh`】。`scripts/test-darwin.sh` を回さない PR では、macOS のコードが壊れても気づけない。
- 決定: CI の Linux のランナーと `check` に、darwin の静的検査を足す（実行はしない。ビルドと静的検査だけ）。足すコマンドは、`GOOS=darwin GOARCH=arm64 go vet ./...`、`GOOS=darwin GOARCH=amd64 go vet ./...`、`GOOS=darwin golangci-lint run`（コマンドの形はこのメモの (A)。見せた文面は「macOS 向けのコードの静的な検査を、Linux の CI に足す」）。【実測】いまの main（`5324d30`）に対して、この3つ（lint は `GOARCH=arm64`）は `dev` コンテナで通った（vet は何も言わず、lint は `0 issues`。ネットワークも macOS の SDK も要らない）。試作の package では、darwin amd64 の vet と `go test -c` が通り、lint は試作の書き方（errcheck、gofmt、revive）だけを言い、libproc の部分（linkname、`cgo_import_dynamic`、asm）には何も言わなかった。
- **CI の workflow の変更になる。** ほかの変更と分けて O0 に置く（§9）。PR の本文と報告で明示し、merge にはユーザーの確認が要る（CLAUDE.md）。macOS のランナーは足さない（relay のメモの B5。ユーザーの決定）。
