# 5. 候補ごとの詳細

## 5.1 A1: listener の持ち主を OS に問い合わせる

### 5.1.1 仕組み（PoC の形）

- **Linux:**
  - `/proc/net/tcp` と `/proc/net/tcp6` から、その port の LISTEN の行（持ち主の uid と socket の inode）を読む。
  - 次の3つがそろえば、子のものとみなす。行が**ちょうど1つ**。`127.0.0.1` に bind している。その inode を、子の process group のどれかのプロセスの `/proc/<pid>/fd` が指している。
  - group のプロセスは、`/proc/*/stat` の pgrp の欄で探す。
- **macOS:**
  - `proc_info(2)` の syscall（`SYS_PROC_INFO` = 336）を、`syscall.Syscall6` で直接呼ぶ。
  - group のプロセスを `PROC_INFO_CALL_LISTPIDS`／`PROC_PGRP_ONLY` で列挙する。各プロセスのソケットの fd を `PROC_PIDLISTFDS` で、各ソケットの中身を `PROC_PIDFDSOCKETINFO`（`struct socket_fdinfo`、792 バイト）で読む。
  - TCP で LISTEN、`AF_INET`、`127.0.0.1:<port>`、`SO_REUSEPORT` なし、のソケットがあれば、子のもの。
- **接続ごと（A1b）:**
  - ready のときに見つけた listener の識別子を覚えておく。Linux は inode、macOS は `soi_so` と pid、fd。
  - dial の前と後に1回ずつ、「同じ listener がまだそこで listen しているか」を確かめる。
  - Linux は `/proc/net/tcp{,6}` を読み直し、その port の LISTEN の行が、覚えた inode の1つだけかを見る。macOS は `proc_pidfdinfo` を1回呼ぶ。

要の部分（PoC から）:

```go
// macOS: cgo なし。標準の syscall.Syscall6 で SYS_PROC_INFO を呼ぶ（生の trap）。
r, _, e := syscall.Syscall6(syscall.SYS_PROC_INFO, uintptr(call), uintptr(pid),
	uintptr(flavor), uintptr(arg), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
```

```go
// 新しい接続ごと（A1b）。hub の DialContext に入る形。
if isClosed(done) { return nil, errExited }
if err := check(); err != nil { return nil, err }      // 張る前
conn, err := d.DialContext(ctx, network, addr)
if err != nil { return nil, err }
if err := check(); err != nil { conn.Close(); return nil, err } // 張った後
```

### 5.1.2 確かめたこと

**macOS で cgo なしに動くか【実測】**
- `CGO_ENABLED=0` で、`dev` コンテナでクロスビルドしたテスト用バイナリを、macOS 27.2.1（arm64）で動かした。`proc_info` の3つの呼び出しが動いた。
- `struct socket_fdinfo` の offset は、自分の listener を hex dump して求めた。XNU の `bsd/sys/proc_info.h`（`apple-oss-distributions/xnu` の公開ヘッダ）の構造体の並びと合うことも確かめた。
- 求めた offset: `soi_so` 0xa0、`soi_family` 0xb8、`soi_options` 0xbc、`soi_kind` 0x100、`insi_lport` 0x10c、`insi_vflag` 0x120、laddr の IPv4 0x144、`tcpsi_state` 0x158。
- レビュー役は、同じヘッダから offset を計算し直し、8つとも一致した。並びは固定長の型と LP64 なので、amd64 でも同じ見込みとのこと【レビュー実測・推測】。

**場面（§4）**
- 起動の場面は、ready の直後の確認で断った。理由の記録は、macOS が「group の listener がない」、Linux が「listener（uid 0）が group のものではない」。
- 運転中の場面は、相手が bind した後の新しい接続を、すべて断った（R3 で、1 回あたり約 240〜390 件）。注2、注3 のとおり、効いたのは ready のときの確認と、張る前の確認。

**別のユーザー（Linux）【実測】**
- `dev` コンテナで、root が uid 65534 の相手と、uid 1000 の確認役を起動した。
- uid 1000 の確認役は、`/proc/net/tcp` で相手の行（uid 65534）を読め、「group のものではない」と判定できた。
- 相手の `/proc/<pid>/fd` は `Permission denied` だった。確認は自分の group の fd しか読まないので、影響しない。
- レビュー役は、子（root）の `127.0.0.1` の隣に uid 65534 が bind できるかを、5つの形 ±`SO_REUSEPORT` で試した【レビュー実測】。
  - `[::]` の v6only だけが bind できた（受けた接続は 0/40）。ほかは全部 `EADDRINUSE`。子が `SO_REUSEPORT` を立てていても同じ。
  - Linux の `SO_REUSEPORT` は、uid が違えば並べない（前の版の推測を確かめた）。
  - 子がふつうのユーザー（root でない）の組は、試していない。

**別のユーザー（macOS。このセッションのシェルから）【実測】**
- OS の制限か sandbox かは、切り分けていない。
- root の `launchd`（pid 1）の fd の一覧は `EPERM`。`getpgid(1)` は読めた。
- この形の確認は、「自分の group の listener が、そこにある」ことを見るので、自分の group（同じユーザー）しか読まない。相手が別のユーザーでも判定できる。

**bind の共存（同じユーザー、Go の既定の `SO_REUSEADDR`）【実測、レビュー実測】**
確認の規則が成り立つための前提。

| 子は `127.0.0.1` に bind。相手は | Linux | macOS |
|---|---|---|
| `127.0.0.1`（`SO_REUSEPORT` なし、または相手だけ） | 断られる | 断られる |
| `0.0.0.0`、`[::]`（dual-stack）。順番は問わない。`SO_REUSEPORT` なし | 断られる | **並べる。ただし `127.0.0.1` への接続は、すべて子へ**（相手は 0/40） |
| `[::]` の v6only | **並べる（相手は 0/40）。行は2つになる**【レビュー実測】 | 並べる（相手は 0/40）【レビュー実測】 |
| `[::ffff:127.0.0.1]`（v4-mapped、`V6ONLY=0`） | 断られる【レビュー実測】 | **どちらの順でも断られる**【レビュー実測】 |
| 子と相手の両方が `SO_REUSEPORT` | 並べる。接続が分かれる（相手が 27/40、22/40） | 並べる。後に bind した側がすべて取る（40/40） |

- 規則は「子が **`127.0.0.1` ちょうど**に、`SO_REUSEPORT` なしで listen している」にした。
- macOS では、これで、ほかのソケットが `127.0.0.1:<port>` への接続を受けることはない。同じ番地は断られ、wildcard や v6only は並べても接続を受けない。
- Linux では、加えて LISTEN の行の数を数える。ただし、PoC の形は子の `SO_REUSEPORT` を断っていない（§5.1.3 の G）。

**費用（1回あたり）【実測】**
- Linux（コンテナ）:
  - 全体の確認: 0.74 ms（プロセス 2 個）、3.0 ms（プロセス 502 個）、4.0 ms（さらにソケット 1000 個）。
  - 再確認（`/proc/net/tcp{,6}` を読む）: 0.5〜4 ms。ソケットの数に比例し、dial ごとに 2 回。
  - 素の dial: 11〜13 µs。
- macOS:
  - 全体の確認: 26 µs（group のプロセスの fd が少ない）〜 1.1 ms（group のプロセスにソケット 1000 個）。
  - 再確認: 1〜3 µs。
  - 素の dial: 32〜38 µs。
- 接続ごとの費用は、新しい接続にだけかかる（keep-alive の接続は使い回す）。
- Linux の費用は、`/proc/net/tcp` が netns の全ソケットを書き出すため。netlink の `sock_diag` で port を絞って問えば下がる見込み【推測。試していない】。

**lint【実測】**
- `GOOS=darwin golangci-lint run` は、`Syscall6` と `unsafe` の箇所に何も言わなかった（PoC の型の指摘だけ）。

### 5.1.3 破れた形と、確かめた隙

**J: 同じ session のプロセスが、子の process group に入る（A1a、A1b とも破れる）**
- 作り: 同じ session の別のプロセスが、`setpgid(0, 子の pid)` で子の group に入る。遅い子（400 ms）より先に `127.0.0.1:<port>` を取る。確認は「group の listener」として通り、token が届く。
- 自分の再現（レビュー役の PoC をそのまま使った）【実測】:
  - Linux: 同じ session では、A0、A1a、A1b とも **10/10 で漏れた**（`setpgid` は 10 回とも成功）。別の session（`Setsid`）では、`setpgid` が 10 回とも `EPERM`。A1a、A1b は 10/10 断った（A0 は 10/10 で漏れた）。
  - macOS: Linux と同じ結果（§5.1.6）。
- レビュー役の結果: 両方の OS で、同じ session は3つの候補とも 10/10 で漏れた。別の session は `EPERM` で、10/10 断った【レビュー実測】。
- 意味: A1a、A1b の信頼の境界は「process group」ではなく、**「hub の session」**。
  - M2 で relay が hub を `setsid` で起動する（README §6.2）なら、session にいるのは hub の子孫（`op`、upstream とその子孫）だけになる【推測】。
  - **前景で動かす hub（M1 の形、手動の確認、テスト）では、同じ端末の session のほかのプロセスが入れる。**
  - `setpgid` で入れるのは、同じ session のプロセスだけ（ふつうは同じユーザー）。POSIX の条件は session で、uid ではない【読んだ。POSIX の記述の記憶による】。別の session からの `EPERM` は実測した。別のユーザーからは試していない。
  - hub が session leader なら、残るのは hub の子孫（`op`、upstream とその子孫）だけ【推測】。これを守りの外としてよい理由（レビュー役の見立て。判断はユーザー）:
    - upstream は、注入された `Authorization` を毎回の要求で受け取っている。その子孫が group に入っても、新しく得るものはない。
    - `op` は、secret を解決する本人。
  - J が効くのは起動の窓だけ（§4 の注5）。

**G: Linux で、子が `SO_REUSEPORT` を立てている（A1b が破れる）**
- PoC の Linux の規則は、子の `SO_REUSEPORT` を見ない（`/proc/net/tcp` に socket option は出ない）。
- 破れ方: 同じ uid の相手が、張る前の確認の後に `SO_REUSEPORT` で bind し、接続を受け、張った後の確認の前に listener を閉じる。張った後の確認は子の行1つだけを見て通り、要求（注入ヘッダつき）は、相手が受けた接続に書かれる。
- 自分の再現（Linux）【実測】:
  - hook の形: 20 回中 7 回で token が相手に届いた。張る前、張った後の確認は、どちらも 0 回断った。
  - 競争の形（hook なし、4 秒）: 2150 件中 36 件が相手に届いた。張る前の確認で 680 件、張った後で 1231 件を断った。
- レビュー役の結果: hook の形が 11/20、競争の形が 2067 件中 40 件【レビュー実測】。
- 別の uid の相手は並べないので、別のユーザーには破れない【レビュー実測】。
- macOS: 子の `SO_REUSEPORT` を ready のときに断るので、当たらない（レビュー役は 20/20 で断った）。

**G': 子が ready の後に `SO_REUSEPORT` を立てる（G の直しでも残りうる）【レビュー実測、各 5 回】**
- 作り: 子は `SO_REUSEPORT` なしで listen する。ready のときの試しの bind は `EADDRINUSE`（ここまでは確認を通る）。その後に子が `SO_REUSEPORT` を立て、同じ uid の相手が `SO_REUSEPORT` で bind する。
- Linux: 相手の bind は 5/5 で通り、40 件中 28、22、30、22、18 件を受けた。
  - PoC の再確認は、相手が listen している間は行が2つなので断る。
  - しかし、G の「確認の間だけ bind して閉じる」形は、これでまた成り立つ。試しの bind が ready のときにしか走らないため。
- macOS: 相手の bind は 5/5 で通り、**40/40** を受けた。PoC の再確認（`soi_options` を見ない）は 5/5 で通った。`soi_options` の `SO_REUSEPORT` の旗は、5/5 で立って見えた。再確認で `soi_options` を見れば捕まえられる。
- 条件: upstream 自身が、ready の後に socket option を変えるという、普通でない動きをすること。別のユーザーは並べない（前の実測）。
- 調査者はこの場面を再現していない。

**確かめた隙【レビュー実測、隙 A は自分でも再現】**
- 隙 A: 張る前の確認と dial の間に、子が listener を閉じ、相手が `127.0.0.1:<port>` に bind する（hook で決定的に作る）。
  - レビュー役: 両方の OS で漏れ 0。張った後の確認が 10/10 断った。
  - 自分の再現【実測】: Linux は張った後の確認が 10/10 断った。macOS は 9/10 断り、漏れは 0（§5.1.6）。
  - **張った後の確認が効いたのは、この場面だけ。**
- 隙 B と競争 C: 上の G。

### 5.1.4 直し方（A1b'）

| 弱点 | 直し方 | 確かめたこと |
|---|---|---|
| J（同じ session の相手が group に入る） | hub を session leader にする（M2 の relay が `setsid` で起動する）。hub は起動時に `getsid(0) == getpid()` を確かめる。満たさなければ、断るか warn を出す（判断点 1）。残るのは hub の子孫だけ | 別の session からの `setpgid` が `EPERM` になることは【実測】。hub の流れには組んでいない |
| G（Linux で子の `SO_REUSEPORT`） | Linux でも、子の `SO_REUSEPORT` を断る。案: hub 自身が `127.0.0.1:<port>` に `SO_REUSEPORT` を立てて **bind だけ**（`listen` しない）を試す。通れば、子は `SO_REUSEPORT` を立てているとみなして断る。試した socket はすぐ閉じる | 下の「bind だけの試し」【実測】。hub の流れには組んでいない |
| G'（子が ready の後に `SO_REUSEPORT` を立てる） | Linux: 試しの bind を、ready のときだけでなく、接続ごとの確認（張った後）でも行う（socket を1つ作って bind し、閉じる。費用は数 µs〜数十 µs の見込み【推測】）。または、この形を「残るもの」に書いて受け入れる（判断点 6）。macOS: 再確認でも `soi_options` の `SO_REUSEPORT` を見る（費用なし） | 穴があることは【レビュー実測】（Linux は相手が 40 件中 18〜30 件を受け、macOS は 40/40 を受けた）。macOS で旗が見えることも【レビュー実測】。直した形は組んでいない |
| Linux の「行がちょうど1つ」の規則が、別のユーザーに DoS を許す | 数える行を、IPv4 の `127.0.0.1` への接続を受けうるものに絞る（`/proc/net/tcp` の行と、`tcp6` の v4-mapped の行）。または DoS を受け入れて書く | 別の uid が `[::]` の v6only で並べ、行が2つになる（受けた接続は 0）【レビュー実測】。行が2つになると、A1b は以後の新しい接続をすべて断る。漏れではないが、port は argv で他のユーザーに見えるので、外から hub を止められる |
| macOS の一覧のバッファが足りないと、黙って切れる | 返った長さがバッファいっぱいなら、大きくしてやり直す。Linux の解析の失敗は、断る方に倒す | 生の `PROC_PIDLISTFDS` に 8 バイトのバッファを渡すと、エラーなしで 8 バイトを返した。`PROC_PIDFDSOCKETINFO` は、小さいバッファで `ENOMEM`【レビュー実測。自分も再現した】。断る方に倒れる（漏れではない）が、fd の多い upstream で偽の失敗になる |
| OS の変化で確認そのものが壊れても、「port を取られた」と区別できない | 起動時の自己試験: hub が自分の `127.0.0.1:0` の listener を確認にかけ、見つかることを確かめる（数十 µs）。判断点 3 の前提 | 【推測】。PoC の `TestPerf` が、自分の listener を確認にかけて見つけている（同じ処理） |
| macOS の生の trap（番号が変わると、別の syscall をポインタつきで呼びうる） | libproc を cgo なしで呼ぶ（§5.1.5） | 【レビュー実測】と、自分の再現（§5.1.6） |

**bind だけの試し（`SO_REUSEPORT` の検出）【実測】**
各組 10 回。試しの socket が bind している間に、`127.0.0.1:<port>` へ 20 回 dial した。

| | 子が `SO_REUSEPORT` なし | 子が `SO_REUSEPORT` あり |
|---|---|---|
| Linux | 試しの bind は 10/10 で断られた | 試しの bind は 10/10 で通った。bind している間も、dial は 200 件すべて子に着いた |
| macOS | 試しの bind は 10/10 で断られた。dial への影響なし | 試しの bind は 10/10 で通った。**bind している間、dial は 200 件すべて子に着かず、1 秒の期限切れで失敗した**（相手に渡るのではない） |

- Linux では、この試しで子の `SO_REUSEPORT` を見分けられ、試しの間も接続は子に着いた。レビュー役も同じ結果を得た【レビュー実測】。
- macOS でも、見分けには使える。ただし、子が `SO_REUSEPORT` を立てているとき（＝断る場合）にだけ、試しの間の接続が期限切れで失敗する。子が立てていなければ、試しは `EADDRINUSE` で、接続に影響はない。macOS は `soi_options` で子の `SO_REUSEPORT` が見えるので、試しは要らない。
- `SO_REUSEADDR` を立てても立てなくても、結果は同じだった。

**直した形でも残るもの**
- hub が session leader でないとき（前景の hub）の J。session leader でも、hub の子孫の J。
- Linux で、試しの bind を ready のときにしか行わない場合の G'。
- 同じユーザーのほかの手。同じユーザーのプロセスは、ほかの手（hub のメモリを読むなど）も持ちうる【推測】。A1b' はこれを閉じない。
- 確認の識別子の使い回し【推測】: macOS の識別子 `soi_so` は、カーネルが socket の番地を並べ替えた値で、解放の後に使い回されうる（レビュー役の記憶による）。pid と fd と組で見るので、子の中で listener を作り直す場合にしか効かず、相手が使える形ではない。
- A1d（受けた側を確かめる）なら、bind の排他に頼らないので、G と隙を閉じる見込み【推測】。代わりに、子が `accept` するまで待つことになる。J は閉じない。PoC はしていない。

### 5.1.5 macOS の手段の比較

| 手段 | 形 | 壊れたときの向き | 費用 |
|---|---|---|---|
| 生の trap（PoC） | `syscall.Syscall6(SYS_PROC_INFO=336, …)`。darwin/arm64 では、libc を通らない生の `SVC 0x80`（`$GOROOT/src/syscall/asm_darwin_arm64.s`。レビュー役が読んだ） | 構造体の offset がずれれば「listener が見つからない」に倒れる（fail-closed）。**番号が変われば、別の syscall をポインタつきで呼ぶことになり、fail-closed とは言えない**【推測】 | asm は不要。syscall 番号（336）と、call の番号（1、2、3）は公開のヘッダにない |
| **libproc を cgo なしで呼ぶ** | `golang.org/x/sys/unix` と同じ形。`//go:cgo_import_dynamic` で `libSystem.B.dylib` の `proc_pidfdinfo`、`proc_listpgrppids` を取り込み、asm の trampoline と `//go:linkname syscall.syscall6` で呼ぶ | 関数名と flavor（`PROC_PIDLISTFDS`、`PROC_PIDFDSOCKETINFO`）と構造体は、公開の `libproc.h`／`proc_info.h` にある。offset がずれた場合は、同じく fail-closed | arch ごとの asm（arm64、amd64。各 10 行程度）と linkname。`syscall.syscall6` は、`//go:linkname` での外からの参照が許されている（Go 1.26.11 の `syscall_darwin.go` のコメント。レビュー役が読んだ）。新しい依存も、`go.mod` の変更も要らない |
| cgo | libproc を C から呼ぶ | 同上 | `CGO_ENABLED=0` の方針に反する。クロスビルドに macOS の SDK が要る |
| macOS では確認しない | — | 窓が残る | なし |

- libproc の手の確認【レビュー実測】:
  - `CGO_ENABLED=0` のクロスビルドのまま呼べた。
  - `proc_pidfdinfo` の結果（792 バイト）は、生の trap の結果とバイトごとに一致した。
  - `proc_listpgrppids` は 4 を返し、生の trap の pid の数（4）と合った。
  - `GOOS=darwin GOARCH=arm64 golangci-lint run` が言ったのは、名前の付け方（下線。revive の var-naming）だけ。
- 自分の再現は §5.1.6。

### 5.1.6 macOS での再現（自分）

レビュー役の PoC を、macOS 27.2.1 arm64 で動かした（stub の `op` を PATH の先頭に置いた）【実測】。

- **J:**
  - 同じ session では、A0、A1a、A1b とも **10/10 で漏れた**（`setpgid` は 10 回とも成功）。
  - 別の session では、`setpgid` が 10 回とも `EPERM`。A1a、A1b は 10/10 断った（A0 は 10/10 で漏れた）。
- **G:** 子の `SO_REUSEPORT` を ready のときに 20/20 で断った。競争の場面も、ready で断ったので起きなかった。
- **隙 A:** 漏れ 0。張った後の確認が 9/10 で断った。残る1回は、要求がどちらにも届かずに失敗した。
- **libproc（cgo なし）:**
  - `proc_pidfdinfo` が 792 バイトを返し、生の trap の結果とバイトごとに一致した。
  - `proc_listpgrppids` は 4 を返し、生の trap の pid の数（4）と合った。
- **バッファ:**
  - 生の `PROC_PIDLISTFDS` に 8 バイトのバッファを渡すと、エラーなしで 8 バイトを返した（黙って切れる）。
  - `PROC_PIDFDSOCKETINFO` は、100 バイトのバッファで `ENOMEM`。

### 5.1.7 確かめていないこと

- macOS の amd64、ほかの版。offset は、arm64 の 27.2.1 の1回の dump と、ヘッダの並びで確かめた。
- このセッションのシェルでは、`netstat -an -p tcp` が何も出さなかった。`sysctl net.inet.tcp.pcblist_n` は、数 347 に対して自分のソケットだけを返した。
  - **OS の制限か、このセッションの sandbox かは切り分けていない。**
  - A1a、A1b は自分の group しか読まないので、これに依らない。
  - A1c（uid だけ）を macOS で作るには他人のソケットの uid が要り、この環境では得られなかった。
- hub 自身が MCP host の sandbox の中で動く場合に、`/proc` や `proc_info` を読めるか（M4）。読めなければ確認は失敗し、fail-loud なら起動できない（自己試験で見分けられる）。
- 本物の github-mcp-server を exec で動かして、確認が通るか。1つの Go のプロセスが `127.0.0.1` に listen するので、`--listen-host 127.0.0.1` を付ければ通る見込み【推測】。付けなければ wildcard になり、断られる【読んだ】。
- 孫だけが listen する upstream（shell の wrapper、`npx`）。孫が group に残っていれば通る見込み【推測】。
- Linux で、`hidepid` のある `/proc` と、`/proc/<pid>/fd` が読めない（dumpable でない）upstream。
- Linux の別 uid の組で、子がふつうのユーザーの場合。macOS の別のユーザーとの共存。
- 直した形（A1b'）を組んで、場面をもう一度当てること。

### 5.1.8 残るもの（A1b' を採った場合）

- 子の group を出たプロセス（`setsid` で daemon になる upstream）が listen する形は、断られる（偽陽性。fail-loud なので漏れではない）。
- upstream が wildcard（`0.0.0.0`、`[::]`）に bind すると断る規則。macOS で必要で、Linux では緩められる。README は、すでに `--listen-host 127.0.0.1` を求めている。github-mcp-server を exec で使う例には必須と書く。
- 最初から `SO_REUSEPORT` を立てて listen する upstream は、ready のときに断られる見込み（Linux は試しの bind、macOS は `soi_options`）【推測。部品は実測、組み合わせは未組立】。
- **ready の後に `SO_REUSEPORT` を立てる upstream（G'）:**
  - macOS は、再確認で `soi_options` を見れば断れる見込み【推測】。
  - Linux は、試しの bind を接続ごとにも行わない限り、同じ uid の相手に破られうる【レビュー実測】。接続ごとに行うか、受け入れるかは判断点 6。
- 前景の hub での J（上）。hub が session leader でも、hub の子孫は J ができる（守りの外とする案。§5.1.3）。
- A1a だけなら、運転中の窓（R1〜R3）はそのまま残る。

### 5.1.9 費用（見積もり）

- 製品:
  - `internal/upstream` に OS ごとのファイル（Linux 約 150 行、macOS 約 150 行。libproc にするなら arch ごとの asm が加わる）。
  - ready の後の確認、自己試験、Linux の `SO_REUSEPORT` の試し（ready のときと接続ごと）、macOS の再確認での `soi_options`。
  - `Upstream` に「接続を確かめる」口を1つ。`internal/hub` の `DialContext` に前後の確認。
  - エラーと記録は、固定の文言と pid、port だけ。D34 に当たらない（upstream のバイト列を読まない）。
- テスト:
  - テストのプロセスの中の listener で、両方の OS で場面を作れる（偽物は要らない）。J も、テストのプロセスが別の子を起動して `setpgid` させれば書ける。
  - macOS の確認は `scripts/test-darwin.sh` でしか走らず、CI（Linux）では見えない。macOS 固有の部分（offset、バッファの長さ、`SO_REUSEPORT` の判定）の退行は、手元で回さない限り気づけない。`test-darwin.sh` で必ず回す項目を決めておく。
- `go.mod` の変更は要らない。
  - 生の trap なら標準の `syscall` だけで書ける。libproc なら linkname と asm。
  - `golang.org/x/sys` は `go.mod` に indirect としてあるが、`proc_info` の wrapper はない（番号の定数だけ）。

## 5.2 A1c: uid だけ

- Linux では、`/proc/net/tcp` の uid の欄で、別のユーザーの listener を見分けられた【実測】。
- macOS では、他人のソケットの uid を、この環境では得られなかった（§5.1.7）。
- 閉じるのは別のユーザーの相手だけ。偶然の衝突（同じユーザーの別の hub など）は閉じない。
- A1b と費用はほぼ同じで、閉じる範囲が狭いので、選ぶ理由は薄い。

## 5.3 A1d: 受けた側を確かめる（PoC なし。レビューの案）

- dial の後、要求を書く前に、この接続の相手側の socket が、子の group のプロセスの fd にあることを確かめる。相手側の socket は、local port が upstream の port、remote port が hub の local port のもの【推測】。
- bind の排他に頼らないので、G（`SO_REUSEPORT`）と、確認の間の隙を閉じる見込み。
- 代わりに、子が `accept` するまで待つ必要がある。`accept` の前の socket は、どのプロセスの fd にもない。Go の server ならすぐ `accept` する。
- J（group に入る相手）は閉じない。
- 費用は A1b より大きい見込み。接続ごとに、group のプロセスの fd を全部見る。
- A1b' の G の直しの代わりの候補。

## 5.4 A2〜A6: upstream の側の対応が要る手

**github-mcp-server v2.3.0 の対応【読んだ】**
- 読んだもの: `cmd/github-mcp-server/main.go`、`pkg/http/server.go`、`docs/streamable-http.md`。`gh api` で取得した。レビュー役が、blob の SHA が v2.3.0 と一致することを確かめた。
- listen に関わるフラグは `--port` と `--listen-host` だけ。どちらも `http.Server{Addr}` に渡して `ListenAndServe` を呼ぶ。fd の受け取り、unix socket、TLS、port の報告はない。
- 起動のログ `HTTP server listening addr=...` は `ListenAndServe` の前で、`addr` は設定した値（`--port 0` なら `:0`）。bind に失敗しても出る。

**A2（子の合図）**
- PoC の子（bind の後に `listening on` を出す）で、S1〜S4 を両方の OS で 0/10 にした【実測】。子が bind に失敗して終わるので、合図が来ずに断る。
- 運転中の窓は閉じない（合図は起動のときの1回）。
- 合図が bind の前に出る upstream（github-mcp-server v2.3.0）では、意味がない。
- macOS では、子が wildcard に bind していると、同じユーザーの相手が `127.0.0.1` に並んで bind できる。子は合図を出すのに、接続は相手に行く（§5.1.2 の共存の表）。
- J（group に入る相手）には効く見込み。相手が先に port を取れば、子は bind できず、合図が出ないため【推測】。
- 費用は小さい（config に opt-in のキー、出力の writer の中で一致を見る）。出力を照合に使うだけで、hub が書くものには出さないので、D34 に当たらない。

**A3（fd を渡す）**
- PoC の形【実測】: hub が `127.0.0.1:0` で listen し、`ExtraFiles` で fd 3 として子に渡す。子は `net.FileListener` で使う。hub は自分の写しを、子を `Wait` で回収するまで閉じない。
- 相手が bind できた回は、両方の OS で、どの場面も 0/5（相手は 200 µs〜1 ms おきに試した）。レビュー役の ×10 も 0/10【レビュー実測】。
- **R3 では、接続は張れるのに、要求が応答なしで止まった。** 子が自分の写しを閉じても、hub の写しで listen が続くため。
  - 自分の測定: 両方の OS で、5 回で 20 件が 300 ms の期限まで止まった。macOS では R1 でも、子が閉じてから回収されるまでの間に 2 件止まった。
  - レビュー役の ×10: R1 で Linux 3 件、macOS 6 件、R3 で両方 40 件。
  - 製品の hub の transport には応答ヘッダの期限がないので、期限を足すか、別の検知が要る。
- 子の側の対応が要る（`LISTEN_FDS` の形、または専用のフラグ）。github-mcp-server v2.3.0 は対応していない。

**A4（port 0 と報告）**
- 起動の窓は閉じる見込み【推測】。前もって選ぶ port がないため。
- 運転中の窓は閉じない【推測】。port が分かった後で手放されるため。Linux では、LISTEN の port は `/proc/net/tcp` で誰でも読める（§5.1.2 の別 uid の確認で、uid 1000 が uid 65534 の行を読めた）。
- 報告の形（出力の行など）を hub が解釈することになる。github-mcp-server v2.3.0 は、実際の port を出さない。
- PR #31 で見えた、macOS で一瞬だけ port を持つ正体不明のもの（接続を受けず、約 20 ms 未満でいなくなる）について【推測】:
  - hub が「選んで閉じ、子が bind し直す」形のときに、子の bind を失敗させうる。
  - A3 と A4 は、この形をなくす。

**A5（unix socket）**
- PoC【実測】: 子が 0700 のフォルダの中の unix socket で待ち、hub がそこへ繋ぐ。両方の OS で転送できた。
- 別のユーザー（Linux。uid 65534 が uid 1000 の 0700 のフォルダへ）: 接続も、socket の作成も `permission denied`【実測】。macOS は未確認（アカウントを作れない）。ファイルの権限なので同じ見込み【推測】。
- 同じユーザー: 子が socket を消した後に、同じパスに作り直せて、要求が届いた（3/3。両方の OS）【実測】。README §7 の unix socket の前提（同じユーザーは届く）と同じ線。
- docker では socket の bind mount が要る。Docker Desktop で host から繋げるかは未確認（M4）。
- 対応している upstream は少ない見込み【推測】。github-mcp-server v2.3.0 は対応していない。

**A6（hub と子だけが知る値）**
- ready のときだけ nonce を確かめる形は、A1a と同じく起動の窓しか閉じない【推測】。
- 接続ごとに相手を確かめるには、TLS の pin のような、接続そのものに結びつく仕組みが要る【推測】。
- upstream の対応が要り、汎用の exec では成り立たない。包む小さなプロセス（shim）を挟んでも、shim と子の間の TCP に同じ窓が残る【推測】。
- PoC はしていない。

## 5.5 A7: exec での secret のヘッダ注入を opt-in にする

- 窓は閉じない。既定の設定で exec と secret のヘッダを組み合わせた人が、知らずに当たらないようにするだけ【推測】。
- D28 の「採らなかった案: exec では secret の注入を断る」を弱めた形なので、D28 の変更になる（ユーザーの判断）。
- GitHub のプリセットは docker なので影響しない。偽 upstream を exec で使うテストは、opt-in を書く必要がある。
- 費用は小さい（config のキー1つ、検証、文書）。A1b' と組み合わせることもできる。

## 5.6 A8: refused を見たら終わったとみなす

- 運転中に一度でも dial が `connection refused` になったら、以後 dial しない。
- 効くのは、窓のうち「まだ誰も port を取っていない間」に要求が来た場合だけ【推測】。相手が先に取れば効かない。
- R1〜R3 の PoC の相手（200 µs おき）では、多くの場合に相手が先だった見込み。
- 単独では勧めない。

## 5.7 A0: 何もしない（文書だけ）

- README §7、D28、設計メモ §5.1 の記述を、§2 の事実に合わせて直す（別のワーカーが進めている）。窓はそのまま残る。
- M2 の relay は ready の直後に `initialize` を送るので、場面が成り立てば、ほぼ確実に漏れる（S1、S3 は 10/10）。
