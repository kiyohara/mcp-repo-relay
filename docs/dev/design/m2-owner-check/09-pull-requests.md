# 9. PR の分け方

1本にすると、製品のコード（約 600〜800 行【推測】）とテスト（約 600 行【推測】）に、3つの package と README、CI が混ざる。**持ち主の確認は2本（O1、O2）に分け、続けて入れる。CI の workflow の変更（判断点 8）は、ほかの変更と分けて O0 にする。** 決定の記録（README §10 など）は、R（`m2-readme-decisions`。オーケストレーターが出す。§10.1.3）が入れる（§10.4）。どれも MCP host の確認（C1〜C8）に左右されない（ユーザーの決定で、port の持ち主の確認は、確認を待たずに先に進める側。§10.1.1 の「relay の側の決定」の A）。

- **D53 の「M2 の最初の PR」を、O1＋O2 の2本の組と読む**（PR #36 のレビューの細部 19）。O0 は CI の検査だけで、持ち主の確認そのものではない。オーケストレーターの判断で足りる見立てだが、ユーザーへの報告で一言添える。
- **O1 だけが入った main は壊れない**【読んだ: `run.go` と `server.go`】: O1 は子の `Setsid`、`StartExec` の ready の後の Find と、`Upstream.Dial` を足すが、`hub.Server` はまだ `Dial` を使わない（いまの transport の dial のまま）。そのため、O1 だけの main では、子の session と ready のときの確認だけが効き、運転中の確認と自己試験はまだない。確認が働かない環境では、自己試験の終了コード 1 ではなく、`StageOwner` の終了コード 2 で起動を断る（fail-closed のまま。ただし secret の解決の後なので、1Password の承認が出た後に断る）。子の `Setsid` だけでは、いまのテストは変わらない【改訂の実測・PR #36 のレビュー（2回目）の実測。§7.2】。テストの子の役は確認を通る（§8.3 の表の後の注）。**ただし、ready の後の Find で、`internal/hub` の `TestRunTakenAfterReady` は落ちる。O1 がこのテストを書き換える（helper の `portTaken` は変えない）**（(A)。O1 の実装で分かった（2026-12-06）。オーケストレーターの許可。§8.3 の表の後の注）。

## 9.1 PR の一覧

| PR | ブランチ（案） | 触るファイル | 依存 | 完了条件 |
|---|---|---|---|---|
| O0 | `m2-ci-darwin-vet` | `.github/workflows/ci.yml`、`scripts/dev.sh`（`check` の中身）、`README.md` の §14.2 の `check` の行（中身の説明だけ） | なし（いまの main で、足すコマンドが通る【実測。§8.5】） | CI と `check` が、§8.5 の3つのコマンドを回して通る。PR の本文の先頭に「CI の workflow の変更を含む」と書く |
| O1 | `m2-owner-check-upstream` | `internal/upstream/`（`owner.go`、`owner_linux.go`、`owner_darwin.go`、`owner_other.go`、`libproc_darwin.go`、`libproc_darwin_arm64.s`、`libproc_darwin_amd64.s`、`exec.go`（子を `Setsid` で起動、その doc comment、ready の後の Find、`Dial`、latch と `Err` の契約、hooks）、`docker.go`（素の `Dial`）、`upstream.go`（`StageOwner`、`ErrNotVerified`、`OwnerError`、`OwnerCheckBudget`、`CheckOwnerSupport`、`Upstream.Dial`、`Err` の doc comment）、`main_test.go`（子の役の合図、子の session と端末の報告、hub の役）、`owner_test.go` ほか）。`internal/hub` は、`hub.Server` が `Dial` を使うまで触らない（`leftUpstream` と `cancelOnStop` は埋め込みで通る）。例外は `internal/hub/run_test.go` の `TestRunTakenAfterReady` の書き換え（(A)。O1 の実装で分かった（2026-12-06）。オーケストレーターの許可。§8.3 の表の後の注） | 着手: なし（O0 の merge を待たない）。merge: O0 の後（W0。下） | §8.2 と、§8.3 のうち `upstream` で作れる場面（S1〜S4、R1〜R3、J の3行、子の session と端末、G、G'、隙 A）。Linux の `check`、`scripts/test-darwin.sh`（`--race` を含む）。O0 の merge の後の main に合わせて、CI と `check` の darwin の vet と lint（O0 が足したもの）が通る（O0 の merge の前の作業中は、§8.5 の3つのコマンドを `scripts/dev.sh` で手で回す）。`owner_other.go` のビルド: `scripts/dev.sh env GOOS=freebsd GOARCH=amd64 go vet ./internal/upstream/`（テストのファイルも含めてコンパイルする。いまの main で通ることを確かめた【実測。2026-12-05】）。§8.4 の Linux の別 uid のテスト（必須の組と、書けなかったときの扱いは §8.4）【(A)。2026-12-05 のレビューの後に足した。まだレビューを経ていない】 |
| O2 | `m2-owner-check-hub` | `internal/hub/`（`run.go`（prepare の自己試験、`Dial` の受け渡し、`runHooks`、運転中の失敗のログの文）、`server.go`（`Dial`、code、reason）、テスト）、`internal/cli/`（終了コードのテスト。`ExitUpstreamExited` の doc comment。`hub.go` のフラグは触らない）、`README.md`（§10.4 の O2 の分）、`docs/manual-test.md`（§8.4 の手順と、前景の hub の端末の手順。§7.4） | O1 | §8.3 の hub と cli の行。exec の完了条件のテストが、確認を通って通る。`scripts/test-darwin.sh ./internal/upstream ./internal/hub ./internal/cli`（`--race` を含む）。`docs/manual-test.md` に前景の hub の端末の手順を足す（O2 の merge の確認のときに、オーケストレーターがユーザーに実行を頼む。§7.4） |

- **O0 を別の PR にする理由（このメモの判断。(A)）と、順番（オーケストレーターの取り決め。§10.1.3）:** CI の workflow の変更は、ほかの変更と分けて O0 にする。理由: (1) CI の workflow の変更を含む PR は、merge のときに PR の本文と報告で明示し、ユーザーの確認を得る（CLAUDE.md）。分ければ、O1、O2 の merge は CI の変更を含まず、O0 の差分は数行で、ユーザーが見分けやすい。(2) 先例: M1 の race detector（M1 のメモの U4）は、CI の workflow を変える PR（`m1-race`、PR #14）を別に作り、差分を見せて merge の確認を取った。(3) O1 に依らない（いまの main で通る【実測】）ので、先に入れられる。**merge の順は O0 → O1 → O2**（W0。オーケストレーターの取り決め。§10.1.3）。**着手は、O1 も O0 の merge を待たない**（実装の第1波は O0、O1、Q1。relay のメモ §13.2 と同じ）。O1 の merge が O0 の後なのは、O1 の完了条件が O0 の足した darwin の検査に依るため（O1 の darwin のコード（libproc、asm）を、O1 の PR の CI が見る）。D53 の「M2 の最初の PR」は、持ち主の確認そのものの O1、O2 を指す。
- **relay の PR（relay のメモ §13）との順番:** W0 は O0 → O1 → O2 の3本（オーケストレーターの取り決め。§10.1.3。relay のメモ §13.1 の W0 も同じ書き方）。relay の Q1 と R は W0 と並行してよい。**Q2 は O2 の merge の後**（`internal/hub/run.go`、`server.go` を両方が触る）。名前は重ならない（§10.3.1 の (5)）。O2 は `internal/cli/hub.go` のフラグを触らない（判断点 7 = (e)）ので、Q2 との重なりは `run.go`、`server.go`、README と、`hub.go` の小さな部分（O2 は `ExitUpstreamExited` の doc comment を直す）。**hub の入口の断りの `Connection: close`（relay のメモの B8。ユーザーの決定で入れる）は、Q2 に入れ、O2 には入れない**（オーケストレーターの決め。§10.1.3）。
- **relay がない間:** 確認は hub の起動のされ方に依らないので、`hub.Run` のテスト、cli のテスト、手動の確認は、いまの形のまま確認を通る。relay の PR が持ち主の確認のために確かめることはない（relay のメモの `session_leader` のテストは要らない。§10.3 の 6）。
- **README:** 決定の記録（§10 の判断、D53 の末尾の参照、§11、§12 の M2 の前提の文）は、R が入れる（2本のメモの分を1本で。D の番号は R が全部振る。§10.1.3）。実装が入って初めて正しくなる文（§5.2、§7 の exec の行、§8 の終了コード 3、§12 の M4、§14.1）は O2 が入れる。§14.2 の `check` の行は O0 が入れる（§10.4 の表の「入れる PR」の列）。O0、O1、O2 は、README §10 に新しい判断を足さない。

## 9.2 どの PR にも共通の決まり

- このメモの PR（#36）を main に入れてから依頼する。実装の PR は、このメモを触らない。§5 の契約や、ここに書いた決まりを変えたくなったら、実装の前に報告する。
- hub が書くもの（ログ、エラー、応答）に出さないものは、§5.4 と CLAUDE.md の「secret の扱い」のとおり。テストのダミーの token は `github_pat_dummy` で始める（§8.1）。
- `scripts/dev.sh check` を通す。O1 と O2 は、`scripts/test-darwin.sh ./internal/upstream ./internal/hub ./internal/cli` と、`--race` を付けた同じ実行も通す（§8.1）。
- 本物の `op`、Docker のコンテナ（`dev` 以外）、MCP host は使わない。`op` と `docker` を名前で実行するテストは、解決先が代役であることを確かめる（CLAUDE.md）。
- 下の「任せる」は、担当者が決めてよい点。決めた内容は、PR の本文に1行ずつ書く。

## 9.3 PR ごとの決まりと、任せる点

**O0（`m2-ci-darwin-vet`）**
- 決まり: §8.5 の3つのコマンドを、CI の Linux のジョブと `scripts/dev.sh check` の両方に足す（CI と `check` は同じ内容にする。CLAUDE.md）。macOS のランナーは足さない。実行はしない。`go.mod`、`.golangci.yml`、Go と golangci-lint の版は変えない（新しい image の pull はない）。PR の本文の先頭に「CI の workflow の変更を含む」と書く。CLAUDE.md の `check` の説明（build、vet、test、race、lint）を直す案は、PR の本文に書く（CLAUDE.md は触らない）。
- 任せる: CI の step の置き場所（vet のジョブに足すか、lint のジョブに足すか）、`check` の中の順番。lint の `GOARCH` の扱い（`GOARCH` なしの `GOOS=darwin golangci-lint run` は、`dev` コンテナ（arm64）では darwin/arm64、CI の ubuntu（amd64）では darwin/amd64 を見る。「CI と `check` は同じ内容」を文字どおりにするなら、`GOARCH` を固定するか、両方を回す）。

**O1（`m2-owner-check-upstream`）**
- 決まり: §3（確認の仕組み）、§5.1 の `internal/upstream` の宣言と契約（`Dial`、`Err`、`OwnerError`、`StageOwner`、`OwnerCheckBudget`、`CheckOwnerSupport`、非公開の差し替え口）、§5.2、§7.1（子を `Setsid` で起動する。`Setpgid` と併用しない。docker の CLI と `op` は変えない）、§8.1〜§8.3 の O1 の行と §7.4 の O1 の行。§8.4 の Linux の別 uid のテスト【(A)。2026-12-05 のレビューの後に足した。まだレビューを経ていない】。`internal/hub` を触らない。着手は O0 の merge を待たない。merge は O0 の後（完了条件が O0 の足した検査に依る）。`owner_other.go` は、第三の `GOOS`（freebsd）の vet でビルドを確かめる（CI には足さない。足すなら CI の workflow の変更で O0 の範囲になり、判断点 8 の見せた文面（macOS 向けのコードの静的な検査）を超える。`owner_other.go` は常に断るだけの小さなファイルで、O1 の手での確認で足りる）【(A)。2026-12-05 のレビューの後に足した。まだレビューを経ていない】。
- 任せる: ファイルの内部の構成。テストの差し替え口の細かな形（§5.1 の非公開の口の範囲で）。「子の session と端末」のテストで、hub の役に制御端末を持たせるか（pty を開けるか。§7.4）。

**O2（`m2-owner-check-hub`）**
- 決まり: §5.1 の `internal/hub` の宣言（`ServerOptions.Dial`、`ErrUpstreamNotVerified`、`runHooks.checkOwnerSupport`）と `internal/cli` の分、§5.3、§5.4（code、ログの固定の文）、§6.3 の 4（level ERROR と固定の文は relay との契約。変えない）。`RunOptions` と cli のフラグは足さない（判断点 7 = (e)）。README と `docs/manual-test.md` は §10.4 の O2 の分だけ（README §10 に新しい判断を足さない。判断は R）。前景の hub の端末の手順は、O2 の PR の本文に「merge の確認のときに、ユーザーに実行を頼む」と書く（§7.4）。その確認でユーザーが M4 に回すことを選んだら、O2 の README の文（§12 の M4 の行）を、その場で O2 の中で直す。hub の入口の断りの `Connection: close` は入れない（Q2）。**O2 を出す前に、オーケストレーターが「docker 方式を勧める」文の見直しをユーザーに聞く**（§10.1.4）。README §7 の docker の行は、その答えに合わせる。
- 任せる: `hub.Run` の中の包み方（`upstream.ErrNotVerified` を `ErrUpstreamNotVerified` に包み直す形）。張った後の確認（④）を hub の流れで当てる口が要るか（§8.3。要るなら、口の形は O2 で決める）。
