# 3. 確認の仕組み

## 3.1 全体の形

```
StartExec ──▶ waitReady（いまのまま）──▶ ready の確認: Find(pgid=子の pid, port)
                                            ├ 通る → 見つけた listener を覚える（Linux: inode、macOS: pid と fd と soi_so）
                                            └ 断る → StageOwner。子を止めて戻る（PhaseUpstream、終了コード 2）
hub.Server の transport の DialContext:
   UpstreamDone を見る（いまのまま）──▶ Upstream.Dial(ctx):
        ① 固定の失敗（latch）が立っていれば、dial せずに失敗
        ② 張る前の確認: Recheck(覚えた listener) ＋（Linux）試しの bind
        ③ dial（127.0.0.1:port）
        ④ 張った後の確認: Recheck ＋（Linux）試しの bind
        ②か④で断ったら: 接続を閉じ、latch を立て、upstream を止め始める（判断点 2）
   → DialContext が戻るまで、要求のバイト列は1つも書かれない
```

- **トークンが書かれるのは、④を通った後だけ。** `http.Transport` は `DialContext` が返した接続に要求を書く（TLS はない）。④で断った接続は、相手が `accept` していても、何も書かずに閉じる【読んだ: go1.26.11 の `net/http/transport.go`。PoC の `newForwarder` が同じ形で場面を当てた。調査メモ §5.1.1】。
- **keep-alive の接続は、確認しない。** 確認を通って張った接続の相手は、張った時点で子の listener だった（④）。使い回すのは同じ相手で、新しい相手には届かない。子が接続を閉じれば、次の要求は新しく dial し、確認を通る【調査メモ §2、PR #32 のコメント。読んだ】。**ただし、latch の後は使い回さない**【(A)。O2 の実装で分かった（2026-12-06）。オーケストレーターの許可】: idle の接続を使う要求は `Dial` を呼ばないので、latch だけでは断られない。`hub.Server` は、自分の `DialContext` で `ErrUpstreamNotVerified` を見たら、idle の接続を閉じ、それ以後の `/mcp` の要求を入口で断る（§6.3 の 2）。
- **latch を確認の中に置く理由:** `http.Transport` は、要求のために始めた dial が終わる前に idle の接続が空くと、要求をそちらに回し、終わった dial の**エラーを捨てる**（`dialConnFor` の `tryDeliver` が渡せなかったとき）【読んだ: go1.26.11 の `transport.go` の 1639 行から】。確認の失敗を `proxyError`（要求の失敗）で拾う作りでは、背景の dial の失敗が見えないことがある。確認の関数そのものが latch を立て、upstream を止め始めれば、どの dial で断っても確実に効く。

## 3.2 Linux

### 3.2.1 読むもの

- `/proc/self/net/tcp` と `/proc/self/net/tcp6`（`/proc/net` は `/proc/self/net` への symlink。hub の network namespace の表を読む。hub が dial するのも同じ namespace なので、表と dial は食い違わない）。`tcp6` がない（IPv6 なしの kernel）ときは、`tcp` だけ。
- 子の process group のプロセス: `/proc/<pid>/stat` の pgrp の欄（`internal/upstream/exec.go` の `parseProcStat` をそのまま使う）。
- それぞれの `/proc/<pid>/fd/*` の `readlink` が `socket:[<inode>]` か。
- **pid の使い回しへの直し（(A)。PR #36 のレビューの必須 3）:**
  - 隙: Find は、`/proc/*/stat` で group のプロセスを見つけてから、`/proc/<pid>/fd` を読む。その間に、group のメンバー（子でないもの。孫など）が終わり、その pid が session の外の相手に割り当てられると、相手の fd が「group のプロセスの fd」として読まれ、相手の listener の inode と合えば Find が通る（理論上。作ってはいない。pid を狙って得るのは難しい）。子が reap された後は、pgid の番号そのものを相手が自分の group の番号にできる。
  - 直し: (1) プロセスごとに、fd を読む前の stat の pgrp（5 番目の欄）と starttime（22 番目の欄）を覚え、fd を読んだ後に stat を読み直し、pgrp が子の pid のままで、starttime が同じときだけ、その fd を数える。違えば、そのプロセスは数えない（終わったか、group を出た。listener がそこにしかなければ、断る）。(2) Find の最後に、子がまだ reap されていないこと（`processGroup.reaped()` が false）を確かめる。reap されていなければ、子の pid（＝ pgid の番号）は、ほかのプロセスに割り当てられない。
  - 【改訂の実測】`dev` コンテナで、starttime の欄は、同じプロセスを2回読んで同じ値。テストのプロセスと、その直後に起動した子が同じ値（784889）になった。単位は clock tick（ふつう 10ms）で、同じ tick の中で pid が一回りして使い回されれば starttime では見分けられないが、pgrp の読み直しだけでも閉じる見込み（§11.2）。
  - Recheck（inode を見るだけ。pid を読まない）には、この隙はない。
- **読まないもの:** `/proc/<pid>/comm`、`cmdline`、`environ`（相手が決められるバイト列。D34 の考え方で、ログに出す誘惑を作らない）。

### 3.2.2 行の絞り方（DoS への直し）

- LISTEN（状態 `0A`）で、local port が upstream の port の行のうち、**`127.0.0.1:port` への接続を受けうる行**だけを「候補」として数える:
  - `tcp` の行で、local address が `127.0.0.1` か `0.0.0.0`。
  - `tcp6` の行で、local address が v4-mapped の `::ffff:127.0.0.1` か `::ffff:0.0.0.0`。
  - `tcp6` の `::`（`[::]`）の行は数えない。`/proc` は `IPV6_V6ONLY` を出さないが、dual-stack の `[::]` は、子の `127.0.0.1` と並べない（同じ uid でも別の uid でも `EADDRINUSE`。順番を問わない）【レビューの実測。調査メモ §5.1.2 の共存の表】。並べるのは v6only の `[::]` だけで、それは `127.0.0.1` への接続を受けない（0/40）。
  - `127.0.0.2` などほかの番地の行は、`127.0.0.1` への接続を受けないので数えない。
  - **同じ inode の行は1つに数える**（(A)。PR #36 のレビューの推奨 9）。`/proc/net/tcp` は seq_file で、読みの途中で表が変わると、行が重なったり抜けたりしうる【読んだ: PR #36 のレビュー（seq_file の一般の振る舞い）。試していない】。重なった行を2つと数えると、「候補が2つ」で断り、判断点 2 の (a) では hub が止まる。抜けは漏れにならない: 子の `127.0.0.1` の隣に並べられるのは、数えない v6only の `[::]` と、試しの bind が捕まえる `SO_REUSEPORT` だけ（§3.2.4、調査メモ §5.1.2）。読みは `os.ReadFile`（EOF まで繰り返して読む）で、1回の確認で1度だけ読む。同じ inode で中身の違う行が重なったときは、どちらが今の行か分からないので、読めない（`unreadable`）として断る。候補の inode を持つ行が、候補でない形（別の port、番地、state）で出たときも同じ（オーケストレーターの許可（2026-12-06）。PR #46 の Codex の確認の 2）（(A)。O1 の実装で分かった（2026-12-06）。オーケストレーターの許可。PR #46 の Codex のレビュー (7)）。
    - **注: 実装の後に分かったこと（2026-12-09。PR #83）。** 表を分けて読む間に、同じ port の別の listener（`SO_REUSEPORT` で隣に並んだ相手）が閉じると、子の行が抜けることがある。そのとき、候補は相手の行の1つだけに見え、張った後の確認は `changed` で断る（実際には、子の listener は残っていて、相手が閉じる途中）。断ることと、トークンが届かないことは変わらない（空でない理由は、どれも同じ道で接続を閉じて latch する）。理由の分類だけが、実際の状態と違いうる。製品のコードは変えない（オーケストレーターの決め）。
      - 【実測: Linux の `dev` コンテナ。一時的なテスト（コミットしていない）】owner の hook の `readFile` を、表を 150 バイトずつ読み、相手の行を読んだ直後に相手の listener を閉じる形に差し替えると、`recheckListener` は 200/200 で `changed` を返した。
      - 【推測。確かめていない】抜ける仕組みは、カーネルの一般の振る舞いについての理解による: 2回目以降の読みは、listener の hash の bucket の中の位置から再開し、`SO_REUSEPORT` の組では、後から listen した IPv4 の相手が bucket の先頭（子の行のすぐ前）に入る。カーネルのソースは読んでいない。上の 200/200 と合う、まで。
      - main の CI で一度だけ起きた `TestOwnerSceneGLateHook` の失敗（理由が `changed`）は、再現できていない（直す前の形で、Linux の 300 回は通った）。「確認が表を読む最中に相手が閉じた」は、もっともらしい説明で、CI での順そのものは確かめていない（確かめたのは、決めた時点で閉じれば `changed` を作れること（上の 200/200）と、`Serve` を遅らせると直す前は `other_listener` になること（50/50）まで）。相手が `afterDial` の後も開いていうる候補は、少なくとも2つある: `http.Server.Close` の時点で `Serve` の goroutine がまだ listener を登録しておらず、後で `Serve` が閉じる道と、並行するテストが fork したプロセスが listener の写しを exec まで持つ道。テストは、この2つを塞いだ（§8.3 の「G'（hook）」の行の注）。
- **ready の確認（Find）:** 候補が**ちょうど1つ**で、その番地が `127.0.0.1` で、その inode を子の group のどれかのプロセスの fd が指していて（pid の使い回しの直しを通ったものだけ。§3.2.1）、**その行の uid が hub の実効 uid と同じで**、試しの bind（§3.2.4）が `EADDRINUSE`。最後に、子がまだ reap されていない。
- **再確認（Recheck）:** 候補がちょうど1つで、inode が ready のときに覚えたもので、行の uid が hub の実効 uid と同じ。さらに試しの bind が `EADDRINUSE`（張る前と張った後の両方。§3.6 の注）。
- **行の uid の一致**（(A)。O1 の実装で分かった（2026-12-06）。オーケストレーターの許可。PR #46 の Codex のレビュー (1)）: `SO_REUSEPORT` で port を分け合えるのは、同じ実効 uid の socket だけ。試しの bind は hub の uid で行うので、group の中の listener の socket が別の uid のもの（子が setuid で uid を変えた、など）だと、相手が `SO_REUSEPORT` を立てていても試しは `EADDRINUSE` になり、その uid の別のプロセスは隣に並べられる。uid が違う行は、`unreadable` として断る。【実測: Linux の `dev` コンテナ（root）。uid 65534 の `SO_REUSEPORT` の listener に対して、root の試しの bind は `EADDRINUSE`（5/5）で、uid 65534 の2つ目の listener は bind できた（5/5）。このコンテナの root は別の uid の fd を読めず、group の照合で `no_listener` になったので、穴は組み合わせの `TestOwnerRowOtherUID`（行の uid だけを書き換える）で確かめた。直す前は Find が通った（3/3）】
- 【実測。§3.6】同じ uid で `[::]` の v6only を子の隣に並べると、LISTEN の行は 2 つになるが、絞った数え方では Find も Recheck も通った（調査メモの PoC の規則では、以後のすべての接続を断っていた）。

### 3.2.3 読みの失敗

- **解析できない行は、飛ばさず、確認の失敗にする**（fail-closed。PoC の `listenRows` は飛ばしていた。調査メモ §5.1.4 の「Linux の解析の失敗は、断る方に倒す」）。使わない列も形を確かめる: 行の番号（`sl` の列の `N:`）が10進の数で、remote address が local address と同じ形（番地と port）であること（(A)。O1 の実装で分かった（2026-12-06）。オーケストレーターの許可。PR #46 の Codex のレビュー (7)）。**それより先の、判定に使わない列（queue、timer、再送の回数、timeout など）の中身は検証しない**: 確かめるのは、列の数と、判定に使う列（番地、port、state、uid、inode）。表はカーネルが書き、攻撃者は書けないので、使わない列を厳しく見ても守りは増えない。カーネルの版で書式が違うときに、正当な upstream を誤って断る危険だけが増える（オーケストレーターの許可（2026-12-06）。PR #46 の Codex の確認の 3）。
- `/proc/<pid>/stat` が消えた（`ENOENT`、`ESRCH`）プロセスは数えない（その間に終わった）。group のプロセスの `fd` が読めない（`EACCES`: 子が setuid で、dumpable でない、など）ときは、そのプロセスの fd は見えないので、listener が見つからず、断る（偽陽性。漏れではない）。
- `hidepid` のある `/proc` でも、自分と同じ uid のプロセスは見える【推測。§11.2】。子が別の uid になる（setuid）upstream は断られる。
- network namespace: 子が自分で別の namespace に移ると（特権が要る）、子の listener は hub の表に出ず、断る。

### 3.2.4 試しの bind（`SO_REUSEPORT` の検出）

- hub が `AF_INET` の socket を作り、`SO_REUSEADDR` と `SO_REUSEPORT` を立てて、`127.0.0.1:port` に **bind だけ**を試す（`listen` しない）。すぐ閉じる。
- 結果の読み方: `EADDRINUSE` → 子は `SO_REUSEPORT` を立てていない（通る）。bind できた → `SO_REUSEPORT` を立てた listener がいる（か、何も listen していない）→ 断る。そのほかのエラー → 断る（分からない）。
- **試しの socket に `SO_REUSEADDR` も立てる**（(A)。O1 の実装で分かった（2026-12-06）。オーケストレーターの許可）。前の版は `SO_REUSEPORT` だけを立てていた。それでは、子が `SO_REUSEPORT` を立てる前に accept した接続を持ったまま、後から listener に `SO_REUSEPORT` を立てると、試しの bind はその接続（同じ port を持ち、`SO_REUSEPORT` がない）とぶつかって `EADDRINUSE` になり、Recheck が通った。一方で、同じ uid の相手は `SO_REUSEADDR` と `SO_REUSEPORT` の両方を立てれば、listen していない接続とはぶつからず、`SO_REUSEPORT` の listener と並べて bind できた（G' の穴。keep-alive の接続を持つ子で起きうる）【実測: Linux の `dev` コンテナ。前の版で、穴の場面のテスト（`TestOwnerLateReusePortWithAConnection`）の Recheck が 5/5 通った。相手の bind は 5/5 通った】。試しの socket を、相手が並べるのに使える旗と同じにすれば、相手が hub と同じ実効 uid で、同じ network namespace にいて、`127.0.0.1:port` に bind するときは、試しが bind できないなら相手も bind できない（(A)。PR #46 の Codex のレビュー (a)。条件の外: 別の uid は §3.2.2 の行の uid の一致で断り、別の namespace は hub の表に出ないので数えない。`[::]` の v6only は `127.0.0.1` への接続を受けない。§3.2.2）。直した版では、穴の場面の Recheck が `reuse_port` で断り（100/100）、ふつうの運転（子が `SO_REUSEPORT` なしで listen し、accept した接続と TIME_WAIT の接続を持つ）では、試しの bind は `EADDRINUSE` のままで、Find と Recheck が通った（100/100。`TestOwnerConnectionsHeld`）【実測: Linux の `dev` コンテナ、2026-12-06】。
- **順番: 行の確認を先、試しの bind を後。** 行の確認が「候補がちょうど1つで、覚えた inode」を確かめてからでないと、空いた port での試しの成功を `SO_REUSEPORT` と取り違える（どちらにしても断るので漏れではないが、理由の分類が狂う）。
- **試しの bind ができたときは、行を読み直す**（(A)。O1 の実装で分かった（2026-12-06）。オーケストレーターの許可）。行の確認と試しの bind の間に子の listener が閉じると、port に残った TIME_WAIT の接続と、`SO_REUSEADDR` つきの試しの socket は並べられるので、試しの bind ができ、それだけでは `SO_REUSEPORT` と読める（順番だけでは足りない）。読み直した行に覚えた inode がなければ、行の理由（`no_listener` など）を返す。どちらにしても断るので、変わるのは理由の分類だけ【実測: Linux の `dev` コンテナ。listener を閉じて TIME_WAIT の接続を残すと、試しの bind だけでは `reuse_port`、読み直しを入れると `no_listener`（100/100。`TestOwnerTrialBindAfterClose`）】。
- Linux では、bind だけの socket は接続を受けず、試しの間も接続は子に着いた【調査の実測・レビューの実測。調査メモ §5.1.4】。
- 費用: 1回 約 2µs（Linux、`dev` コンテナ、2000 回の平均）【実測】。接続ごとの張る前と張った後の確認に入れても、行の読み（約 0.5ms）に比べて無視できる。
- macOS では使わない（`soi_options` で見える。macOS では、試しの bind をしている間、接続が子に着かずに期限切れになる【調査の実測】）。

## 3.3 macOS

### 3.3.1 手段（判断点 4 = (a)）

決定（2026-12-05）: libproc（`libSystem.B.dylib` の `proc_listpgrppids`、`proc_pidinfo`、`proc_pidfdinfo`）を **cgo なしで**呼ぶ形（`golang.org/x/sys/unix` と同じ trampoline の形）。比較は調査メモ §5.1.5。理由は、生の `SYS_PROC_INFO`（336）と call の番号（1、2、3）が公開のヘッダになく、番号が変わると別の syscall をポインタつきで呼びうること（fail-closed にならない）。libproc の関数名、flavor、構造体は、公開の `libproc.h`、`proc_info.h` にある。

### 3.3.2 ファイルの構成

| ファイル | 中身 |
|---|---|
| `internal/upstream/owner_darwin.go` | `Find`、`Recheck`、構造体の offset の定数、`soi_options` の読み |
| `internal/upstream/libproc_darwin.go` | `//go:linkname syscallSyscall6 syscall.syscall6`、`//go:cgo_import_dynamic` の3行、trampoline の番地の変数、3つの薄い wrapper（arch を問わない） |
| `internal/upstream/libproc_darwin_arm64.s`、`libproc_darwin_amd64.s` | trampoline（`JMP libc_proc_xxx(SB)` と `GLOBL`／`DATA`。各 15 行。中身は2つで同じ綴り） |

- 【実測】この形（3つの関数）で、`GOOS=darwin` の `GOARCH=arm64` と `amd64` の両方で `go vet` が通り、`amd64` のテスト用バイナリが `go test -c` でできた（`CGO_ENABLED=0`）。`GOOS=darwin GOARCH=amd64 golangci-lint run`（リポジトリの `.golangci.yml`）は、`//go:linkname`、`//go:cgo_import_dynamic`、asm、`unsafe` の箇所に何も言わなかった（言ったのは試作の名前と errcheck だけ）。名前は revive の var-naming に合わせて下線なし（`syscallSyscall6`、`libcProcPidinfoTrampolineAddr`）にした（Go の名前を変えても asm の `·<名前>` を揃えれば通る【実測】）。
- 【実測】arm64 の Mac（macOS 27.2.1）で、race なしと `--race` の両方で動いた。amd64 は実行できない（C。§11.2）。
- 新しい依存はない。`go.mod` は変えない。`syscall.syscall6` は `//go:linkname` での外からの参照が許されている（Go 1.26.11 の `syscall_darwin.go` のコメント）【レビューの読んだ。調査メモ §5.1.5】。

### 3.3.3 バッファと、黙って切れること

- `proc_pidinfo(pid, PROC_PIDLISTFDS, …)` は、バッファが足りないと、**エラーなしで、バッファの大きさだけ返す**（64 バイトで 64）【実測】。`proc_listpgrppids` は、件数を返し、バッファに入る件数で切る（4 バイトで 1、4096 バイトで 4）【実測】。
- 規則: 返った長さ（件数 × 4、または バイト数）が、バッファの大きさから1要素分を引いたものを超えたら、バッファを倍にしてやり直す。最初は 4 KiB、上限は 1 MiB（fd 約 13 万個、pid 約 26 万個分。それを超える group は、確認の失敗として断る）。【実測】最初のバッファを 64 バイトにし、自分のプロセスに 300 個の listener を開いた場面で、6 回やり直して自分の listener を見つけた。
- `proc_pidfdinfo(…, PROC_PIDFDSOCKETINFO, …)` は、返った長さが 792（`struct socket_fdinfo`）でなければ断る（小さいバッファは `ENOMEM`【調査の実測】。長さが違えば構造体が変わったとみなす）。

### 3.3.4 失敗の向きと、errno が取れないこと

- **libproc の失敗は errno を返さない。** 失敗のとき libproc は 0 を返し、Go の `syscall.syscall6` は戻り値が -1 のときだけ errno を読むので、`err` は常に 0 になる【実測: 別のユーザー（pid 1）の fd の一覧、閉じた fd の socket の情報、ない group の一覧が、どれも 0 と errno 0】。そのため、「権限がない」「プロセスがない」「fd がない」を分けられない。**どれも 0（＝見つからない、または情報が短い）として断る**（fail-closed）。ログの理由は固定の語（§5.4）で、errno は出さない。
- 構造体の offset がずれたとき（OS の版が変わった）は、「listener が見つからない」か「情報の長さが違う」に倒れる（fail-closed）。ずれを「port を取られた」と取り違えないために、自己試験（§3.5）が毎回の起動で offset を確かめる。
- offset（arm64、macOS 27.2.1 で求め、公開のヘッダの並びと合う【調査の実測・レビューの読んだ】）: `soi_so` 0xa0、`soi_family` 0xb8、`soi_options` 0xbc、`soi_kind` 0x100、`insi_lport` 0x10c、`insi_vflag` 0x120、laddr の IPv4 0x144、`tcpsi_state` 0x158。

### 3.3.5 判定

- ready の確認（Find）: 子の group のプロセスの、socket の fd の中に、TCP、LISTEN（`tcpsi_state` が 1 で `SO_ACCEPTCONN`）、`AF_INET`（`insi_vflag` の IPv4）、`127.0.0.1:port` のものがあり、`soi_options` に `SO_REUSEPORT`（0x200）がない。見つけたら (pid, fd, `soi_so`) と、そのプロセスの開始時刻を覚える。
- 再確認（Recheck）: 覚えた (pid, fd) の socket の情報を1回読み、`soi_so` が同じで、まだ上の条件（`SO_REUSEPORT` なしを含む）を満たす。その後に、そのプロセスの pgid と開始時刻を読み、覚えたものと同じことを確かめる（下の pid の使い回し）。【実測】G'（ready の後に子が `SO_REUSEPORT` を立てる）を、5/5 で断った（調査メモの PoC の再確認は 5/5 で通していた【レビューの実測】）。
- **pid の使い回し（(A)。PR #36 のレビューの必須 3）:** Linux と同じ形の隙がある（`proc_listpgrppids` で pid を得てから、`PROC_PIDLISTFDS` と `PROC_PIDFDSOCKETINFO` を読むまでの間に、メンバーが終わり、その pid を相手が得る。Recheck の (pid, fd) も同じ）。直し: プロセスごとに、fd を読む前と後に `proc_pidinfo(pid, PROC_PIDTBSDINFO)`（`struct proc_bsdinfo`。公開の `proc_info.h`）を読み、`pbi_pgid` が子の pid で、開始時刻（`pbi_start_tvsec`、`pbi_start_tvusec`）が同じときだけ数える。Find の最後に、子がまだ reap されていないことを見る（Linux と同じ）。呼ぶのは、すでに使う `proc_pidinfo` の flavor を1つ足すだけで、trampoline は増えない。
  - 【改訂の実測】arm64 の Mac（macOS 27.2.1）で、cgo なしの libproc から `PROC_PIDTBSDINFO`（3）を呼んだ: 返った長さは 136、`pbi_pid` は 0x0c、`pbi_ppid` は 0x10、`pbi_pgid` は 0x64（100）、`pbi_start_tvsec` は 0x78（120）、`pbi_start_tvusec` は 0x80（128）で、自分の pid、`getppid`、`getpgrp` と合い、開始時刻はテストの開始の約 0.3 秒前だった。`Setsid` で起動した子は `pbi_pgid` が子の pid で、2回読んだ開始時刻は同じ（µs まで）。reap した後の子と、別のユーザーの pid 1 は、長さ 0（errno 0。§3.3.4 のとおり理由は分けられない。どちらも断る側）。
  - 長さが 136 でなければ断る（§3.3.3 の `socket_fdinfo` と同じ考え）。offset は自己試験（§3.5）が毎回確かめる（hub 自身の pid と pgid が読めること）。
- **持ち主が複数のときは、開始時刻のいちばん古いプロセスを覚える**（(A)。O1 の実装で分かった（2026-12-06）。オーケストレーターの許可）。group のプロセスが fork した直後（exec か `setsid` の前）の子は、まだ同じ group にいて、親の fd を全部（close-on-exec のものも）写しで持つ。その間、同じ socket（同じ `soi_so`）が2つのプロセスに見える。Find がその一時の子の (pid, fd) を覚えると、その子が exec した後の Recheck は「変わった」で断る（漏れではないが、偽陽性で hub が止まる）。開始時刻の古い方は、fork した側（listener を作った側か、それに近い側）なので、それを覚える。【実測: macOS（`scripts/test-darwin.sh --race`、`-test.count=10`）。並行に子を起動するテストと一緒に流すと、自分の group で確かめるテストが、覚えた pid が別の（一時の）プロセスで、fd と `soi_so` は同じ、という形で落ちた。直す前は、listener を `ExtraFiles` で後から起動した子に渡す `TestOwnerOldestHolder` が 5/5 落ち（新しい方の pid を覚えた）、直した後は 20/20 通った】
  - **残る制約（PR #46 の Codex のレビュー (6)）:** 覚えた持ち主が listener を閉じるか終わっても、group のほかのプロセスが同じ socket を持ち続けて受けている場合（listener を継いだ worker の形）、Recheck は覚えた (pid, fd) で読むので「変わった」で断る。fail-closed（偽陽性で止まる）で、漏れではない。group の中で同じ `soi_so` を探し直すことはしない（`soi_so` はカーネルの番地で、閉じた後に別の socket が同じ値を得うるので、探し直すと同じものか分からない）。§3.4 の規則には足さず、§11.2 に挙げる。
- macOS では、子が `SO_REUSEPORT` なしで `127.0.0.1` に listen していれば、ほかのソケットは wildcard や v6only で並べても `127.0.0.1` への接続を受けない【レビューの実測。調査メモ §5.1.2】。行を数える必要はない。

## 3.4 upstream に課す規則（判断点 5 = (a)。R3 は D53）

- **(R1) `127.0.0.1` ちょうど**（`AF_INET` の `127.0.0.1`）に listen する。`0.0.0.0`、`[::]`、`[::1]`、`localhost` の名前解決に任せる形は断られる。両方の OS で揃える（Linux では wildcard を許しても漏れにはならないが、macOS では wildcard の子の隣に同じユーザーが `127.0.0.1` で並べるので、規則を OS で分けない）。
- **(R2) `SO_REUSEPORT` を立てない**（ready の後に立てることも含む）。
- **(R3) hub が起動した process group の中で listen する**（子自身か、group を出ない子孫）。`setsid` や `setpgid` で group を出て daemon になる upstream は断られる。子は session leader なので（判断点 7 = (e)。§7.1）、子自身は `setsid` も `setpgid` もできない（`EPERM`。`setpgid` は【改訂の実測】、`setsid` は group leader が呼ぶと `EPERM`【読んだ: POSIX の記憶】）。子孫は group を出られ、出た後に listen すれば断られる。
- 守らない upstream は、起動のとき（R1〜R3）か、運転中（R2 を後から破った場合）に断られる。どれも fail-loud で、漏れではない。
- config の検証では確かめられない（hub は `args` を読まない。D49 と同じ理由）。規則は README §5.2 と、起動の失敗のエラーの固定の案内（§5.4）で知らせる。

## 3.5 起動時の自己試験（A）

- **何を:** hub 自身のプロセスで、`127.0.0.1:0` に3つの listener を作る（2つは素、1つは `SO_REUSEPORT` つき。2つ目の素の listener は、下の「同じものと分かる値」のため。(A)。O1 の実装で分かった（2026-12-06）。オーケストレーターの許可）。hub 自身の process group を相手に Find をかけ、(a) 素の listener が見つかり、Recheck（張った後の形。Linux は試しの bind も）が通ること、(b) `SO_REUSEPORT` つきの listener が `SO_REUSEPORT` の理由で断られること、(c) どちらでもない port（素の listener を閉じた後の port）が「listener がない」で断られること、を確かめる。作った listener は閉じる。Find の中の pid の使い回しの直し（§3.2.1、§3.3.5）も同じ経路を通るので、Linux の stat の欄と macOS の `proc_bsdinfo` の offset も、ここで確かめられる。自己試験の Find には「子がまだ reap されていない」の確かめはない（相手は hub 自身の group で、子ではない）。
- **同じものと分かる値かも確かめる**（(A)。O1 の実装で分かった（2026-12-06）。オーケストレーターの許可。PR #46 の Codex のレビュー (4)）: offset がずれても、読んだ値がたまたま0でなく、範囲に入ることがある（macOS で `soi_so` の位置に別の欄、開始時刻の位置に pgid を読む、など）。素の listener をもう1つ作って Find をかけ、2つの listener の覚えた値が、どちらも0でなく、互いに違うこと（macOS は `soi_so`、Linux は inode）と、macOS の開始時刻が今より前の妥当な範囲にあることを確かめる。【実測: macOS。offset のずれを模した2つの場合（`soi_so` に family の値、開始時刻に pgid の値）は、直す前は自己試験が通り、直した後は断った（3/3）】
- **自己試験の間は、hub は子を起動しない**（(A)。同上）: hub が自己試験の間に fork すると、fork した直後の子が hub の group にいて listener の写しを持つので（§3.3.5）、(c) の「閉じた後の port」に listener が見え、自己試験が偽って失敗する。`prepare` は何も実行しないので、いまの hub では起きない【読んだ: `internal/hub/run.go` の `prepare`】。`CheckOwnerSupport` の doc comment に書いた。
- **何が分かるか:** 確認の仕組みそのもの（Linux の `/proc` の形、macOS の libproc と offset、`soi_options` の旗の位置、試しの bind）が、この OS とこの環境（sandbox を含む）で働くこと。これが通った後の Find の失敗は、「確認が壊れた」ではなく「子の listener でない」と読める（調査メモ §5.1.4）。
- **いつ:** `hub.Run` の手順 2（`prepare`。何も実行しない検査の集まり）で、exec のときだけ。**secret の解決（1Password の承認）より前**。失敗は `PhasePrecondition`（終了コード 1。「何も起動していない」のまま正しい）で、ほかの前提の問題と一緒に集めて返す。
- 費用: Linux 約 0.5ms、macOS 約 15µs（1回の Find の実測【実測】。自己試験は Find 3回ほど）。
- 【実測】試作で (a)〜(c) を Linux と macOS の両方で確かめた（§3.6）。
- hub 自身の group を読むので、前景の hub では、hub の group（シェルの job）を、session leader の hub では hub 自身の group を読む。どちらも同じユーザーのプロセスだけ。

## 3.6 試作での実測（このメモの作業。部品を組んだ形。hub の流れには組んでいない）

worktree の一時フォルダに `ownerproto` の package を作り（コミットしていない。終わった後に消した）、§3.2〜§3.5 の形（Linux の行の絞り方と厳しい解析と試しの bind、macOS の libproc 3関数と `soi_options` の再確認とバッファのやり直し、session leader の確かめ方）を書いて、テストのプロセスの中の listener（自分の process group で確かめる。調査メモの `TestPerf`、レビュー役の `TestRVGap` と同じ作り）で当てた。Linux は `dev` コンテナ（arm64、root）、macOS は `scripts/test-darwin.sh`（macOS 27.2.1、arm64）。

| 場面 | Linux | macOS |
|---|---|---|
| 自己試験 (a)〜(c) | 3つとも期待どおり（Find 約 0.5ms） | 3つとも期待どおり（Find 約 13µs） |
| session leader の確かめ方（判断点 7 = (e) で、製品では使わない。記録として残す。§10.5.7） | テストのプロセスは leader でない。`Setsid` で起動した子は leader（`SYS_GETSID` の `RawSyscall`） | 同じ（`syscall.Getsid`） |
| DoS の行（同じ uid の `[::]` v6only を子の隣に） | 並べた。LISTEN の行は 2。絞った数え方で Find と Recheck は通った | 並べた。Find と Recheck は通った |
| G'（Find の後に子が `SO_REUSEPORT` を立て、相手が `SO_REUSEPORT` で bind） | 5/5: 相手が listen している間の Recheck は「別の listener」で断った。相手が閉じた後（G の当て逃げの形）は、試しの bind なしの Recheck は**通り**、試しの bind つきは断った | 5/5: Recheck は `SO_REUSEPORT` で断った（相手が閉じた後も） |
| G'＋当て逃げを transport ごと（hook で決定的に。張る前の確認の後に子が立て、相手が bind、accept、張った後の確認の前に閉じる。20 回） | トークンが相手に届いたのは 0。張った後の確認が 20/20 断った | 0。張った後の確認が 20/20 断った |
| G' の競争（hook なし。子は Find の後に立てる。相手は bind・300µs 受ける・閉じる、を 3 秒繰り返す。keep-alive なし） | 4573 件。相手が受けた接続 0、届いた 0。全件を張る前の確認（試しの bind）が断った（dial に進まなかったので、張った後の確認はこの場面では一度も働いていない） | 485989 件。相手が受けた接続 0、届いた 0。全件を張る前の確認が断った（同じく、張った後の確認は働いていない） |
| 隙 A（Find の後に子が閉じ、相手が `127.0.0.1:port` を取る） | Recheck は「別の listener」で断った | 同じ |
| バッファ（§3.3.3） | — | 64 バイトで黙って切れた。やり直しで 300 listener の中から見つけた（6 回） |
| libproc の errno（§3.3.4） | — | 失敗が 0 と errno 0 で返る |
| 費用（1回。2000 回の平均） | 試しの bind 2.1〜2.3µs、Recheck 約 0.49ms（試しの bind の有無で差なし）、素の dial 30µs | 試しの bind 6µs（macOS では使わない）、Recheck 約 1µs、素の dial 53µs |

- **張る前の試しの bind:** 試作は、張る前の確認でも試しの bind を行った（G' の競争で、それが全件を断った）。製品では、張る前の確認にも入れる（費用が小さく、相手に接続を受けさせる前に断れる）。調査メモの推奨（張った後で）より1つ多い。**区分は (A)**（§10.2）: 判断点 5 が問うたのは「接続ごとに試すか（G' を閉じるか）」で、ユーザーは「確かめは、接続のたびに行う」に決めた（判断点 5 = (a)）。張る前と張った後の両方に入れるのは、このメモが決めた細部（前の版は、判断点 5 の選択肢の中身にも書いて二重になっていた。PR #36 のレビューの推奨 10）。
- この試作は、J、起動の場面（S1〜S4）、運転中の場面（R1〜R3）、`StartExec` と `hub.Server` を通した形を当てていない（§8.3 で実装の PR が当てる）。
- **注: 上の表の G' は、子が接続を持たない形だった**（(A)。O1 の実装で分かった（2026-12-06）。オーケストレーターの許可）。子が `SO_REUSEPORT` を立てる前に accept した接続を持っていると、Linux の `SO_REUSEPORT` だけの試しの bind は `EADDRINUSE` になり、Recheck が通った（5/5）。相手が `SO_REUSEADDR` と `SO_REUSEPORT` で bind して閉じた後は、Recheck は `reuse_port` で断った（5/5）が、カーネルの bind の近道によるものらしく、当てにしない。試しの socket に `SO_REUSEADDR` も立てて直した（§3.2.4。直した版で 100/100 断った）【実測: Linux の `dev` コンテナ】。macOS は、接続を持つ形でも、Recheck が `soi_options` で `reuse_port` と断った（相手の bind の前も後も。直す前から。100/100）【実測: `scripts/test-darwin.sh`、macOS 27.2.1、arm64】。

## 3.7 確認の時点と費用

| 時点 | 何を | 費用（実測） |
|---|---|---|
| hub の起動（secret の前） | 自己試験 | Linux 約 1.5ms、macOS 約 50µs |
| `StartExec` の ready の直後 | Find（子の group）＋（Linux）試しの bind | Linux 約 0.5ms（group のプロセス 2 個。502 個で 3ms【調査の実測】）、macOS 13µs〜1.1ms【調査の実測】 |
| 新しい接続を張るたび | ① latch、② 張る前の Recheck（＋Linux 試しの bind）、③ dial、④ 張った後の Recheck（＋Linux 試しの bind） | Linux 約 1ms（Recheck 2回。`/proc/self/net/tcp{,6}` の全行に比例。ソケット 1000 個で 4ms【調査の実測】）、macOS 約 2µs |
| keep-alive の接続の使い回し | 確かめない | 0 |

- Linux の接続ごとの約 1ms は、新しい接続にだけかかる。hub の transport は keep-alive で、upstream が閉じない限り使い回す（`MaxIdleConnsPerHost` 32、`IdleConnTimeout` 90s。`internal/hub/server.go`）。MCP の tool 呼び出し（数百 ms〜秒）に比べて小さい。費用が問題になれば、netlink の `sock_diag` で port を絞って問う形に変えられる（C）。
- A1d（受けた側の socket を確かめる）は採らない。D53 は A1b'。A1d は子が `accept` するまで待つ必要があり、J も閉じない（調査メモ §5.3）。
