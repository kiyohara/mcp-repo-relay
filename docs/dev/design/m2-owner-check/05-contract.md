# 5. 契約

## 5.1 package と宣言

```
cli（hub サブコマンド）─▶ hub.Run ─▶ prepare: upstream.CheckOwnerSupport()（自己試験）
                                     ─▶ upstream.StartExec（子を Setsid で起動。ready の後に Find）
                                     ─▶ hub.Server（ServerOptions.Dial に up.Dial を包んで渡す）
hub.Server は upstream を import しない（M1 のメモ §2 の境界のまま）。
```

- **子の session（判断点 7 = (e)）:** `StartExec` の `SysProcAttr` を `Setpgid: true` から `Setsid: true` に置き換え、`StartExec` と `processGroup` の doc comment を直す（細部は §7.1）。docker の CLI と `op` は `Setpgid` のまま。hub が session leader かを確かめる宣言（`sessionLeader()`、`session_*.go`、`RunOptions.AllowSharedSession`、cli の `--allow-shared-session`）は足さない（§10.5.7）。

**`internal/upstream`（足すもの）**

```go
// Upstream に1つ足す。
type Upstream interface {
	// ...（いまの URL、Done、Err、Stop）

	// Dial opens a new connection to the upstream's port. For exec, it checks
	// before and after the dial that the listener on 127.0.0.1:<port> is still
	// the one that was found in the process group of the child when it became
	// ready (and, on Linux, that no listener there has SO_REUSEPORT). If a
	// check fails, it closes the connection, returns an error that wraps
	// ErrNotVerified, and from then on fails every call without dialing; it
	// also starts to stop the child (§6.2), so that Done closes and Err wraps
	// ErrNotVerified (see Err). No byte has been written to a connection that
	// Dial returns, and none to a connection that Dial closed. The dial itself
	// is limited by ctx and by a limit of its own (10s, the dial timeout of
	// the M1 transport); the checks are not (they take milliseconds). For
	// docker, Dial is a plain dial with the same limit (D53: no check).
	Dial(ctx context.Context) (net.Conn, error)
}

// Err の doc comment（いまの文に足す。PR #36 のレビューの必須 2）:
//
//	Err is nil until Done is closed. After that it is nil if Stop was
//	called before Done closed, whatever the exit status; an *OwnerError
//	(wrapping ErrNotVerified) if a failed owner check latched before Done
//	closed and before any call of Stop; and otherwise an *ExitError, even
//	for exit code 0. The stop that the latch starts is not a call of Stop:
//	a later Stop shares it (and returns its result) but does not change Err.
//	A Stop after Done does not change it.

// OwnerCheckBudget is the time that the self-test and the check at ready are
// allowed in the start budget of the relay (hub.StartBudget) for an exec
// upstream. 1s（§10.3.1 の (4)）。見積もりで、実装の上限ではない（確認を途中で止めない）。
// （(A)。O1 の実装で分かった（2026-12-06）。オーケストレーターの許可。Codex のレビューの (3)）
const OwnerCheckBudget = time.Second

// StageOwner: the listener on the port is not the upstream's (exec only).
// The child has been stopped. Err wraps ErrNotVerified.
const StageOwner Stage = ... // StageExited の次

// ErrNotVerified is wrapped by every failure of the owner check.
var ErrNotVerified = errors.New("the listener on the upstream's port could not be verified as the upstream's")

// OwnerError is a failed owner check. Reason is one of the fixed words
// (OwnerReason*). Port is the upstream's port. Its message carries the
// reason, the port and a fixed hint, nothing else.
type OwnerError struct {
	Reason OwnerReason
	Port   int
}
func (e *OwnerError) Error() string
func (e *OwnerError) Unwrap() error // ErrNotVerified

type OwnerReason string
const (
	OwnerNoListener  OwnerReason = "no_listener"   // nothing of the group listens on exactly 127.0.0.1:<port>
	OwnerOther       OwnerReason = "other_listener" // (Linux) another listener can receive connections to 127.0.0.1:<port>
	OwnerReusePort   OwnerReason = "reuse_port"     // the listener has SO_REUSEPORT
	OwnerChanged     OwnerReason = "changed"        // the listener is not the one found at ready
	OwnerUnreadable  OwnerReason = "unreadable"     // the system did not tell (a read failed, an answer did not parse)
)

// CheckOwnerSupport is the self-test (§3.5). It runs nothing; it opens and
// closes two listeners on 127.0.0.1. An error means that the owner check
// does not work on this system. On a system other than Linux and macOS it
// always fails (exec is not supported there).
func CheckOwnerSupport() error
```

- 非公開: `ownerCheck`（Find と Recheck の OS ごとの実装。`owner_linux.go`、`owner_darwin.go`、`owner_other.go`（`//go:build !linux && !darwin`。常に `OwnerUnreadable` で断る））、`owner.go`（共通: 型、試しの bind、latch）。
- **テストの差し替え口（非公開。PR #36 のレビューの細部 15）:**
  - `execHooks` に `beforeDial`、`afterDial`（隙 A、G、G' を決定的に作るため。M1 の `execHooks` と同じ非公開の口）。
  - Linux: `/proc` の読み手（ファイルを読む関数。壊れた行で `unreadable` になること、2回目の stat の starttime や pgrp を変えて pid の使い回しの直しが断ることを見る）。
  - macOS: `socket_fdinfo` と `proc_bsdinfo` の offset の組（変数。壊すと自己試験が失敗することを見る）、一覧のバッファの最初の大きさ（変数。§3.3.3 のやり直しを見る）、`PROC_PIDTBSDINFO` の読み手（2回目の開始時刻を変える）。
  - `internal/hub` の `runHooks` に `checkOwnerSupport func() error`（既定は `upstream.CheckOwnerSupport`。自己試験の失敗を作る）。
- **latch による自己停止と `Err`（PR #36 のレビューの必須 2）:**
  - 問題: いまの `Err` は「`Stop` が `Done` より先なら nil」（`exec.go` の `stopFirst`）。latch が `Stop` を呼んで子を止めると、`stopFirst` が立ち、`Err` は nil になる。`hub.Run` は `PhaseRuntime` で `cause` を `up.Err()`（nil）にし、`finish` は `cause == nil` なら nil を返すので、**運転中の確認の失敗が終了コード 0 で終わる**【読んだ: `exec.go` の `Stop`（`stopFirst = running`）と `wait`（`requested` なら `exitErr` を入れない）、`run.go` の `phase, cause = PhaseRuntime, up.Err()` と `finish`。改訂の作業で確かめた】。
  - 契約（上の `Err` の doc comment）: **latch の自己停止は `Stop` の呼び出しに数えない。**
    - latch が `Done` より先で、それより前に `Stop` が呼ばれていなければ、`Err` は `*OwnerError`。latch の後に `Stop` が呼ばれても変わらない。latch の後、止め終わる前に子が自分で終わっても（終了コードによらず）、`*OwnerError` のまま（先に決まった原因を優先する。子の終了は、たいてい latch が送った SIGTERM の結果）。
    - `Stop` が latch より先なら、`Err` は nil（いまのまま。hub 自身が止めている途中で、`Drain` の後なので Dial はもう呼ばれない見込み）。
      - 【(A)。main の CI で分かった（2026-12-06）。オーケストレーターの許可】`Drain` の後も、`http.Transport` が要求の後も続けていた dial（§3.1）は `Dial` の中で進み、子が `Stop` で listener を閉じた後に確認が失敗しうる（`TestHubFlow` で1回、`level=ERROR` の行が出た）。そのため、**`Stop` が、`Done` が閉じるのと最初の latch の両方より先に呼ばれた場合（`stopFirst`。`Err` を nil にする呼び出し）、その後の確認の失敗は、持ち主の確認の失敗に数えない**（子が自分で終わって `Done` が閉じた後の、後始末の `Stop` は当たらない）: `latch` は、`mu` の中でそれを見て、latch を立てず、error の行（§5.4）を出さず（debug の行だけ）、自分の止め方も始めず、接続を閉じて、`ErrNotVerified` を包まない非公開のエラーを返す（hub は `upstream_not_verified` にせず、`checkFailed` も立たない。`Run` の流れでは、このエラーを受ける要求はない）。`Stop` なしに子が終わった場合と、listener だけを閉じた場合（R3）は、いままでどおり確認の失敗。
    - `Done` が latch より先なら、`Err` は `*ExitError`（いまのまま。latch は何も変えない）。
    - latch の自己停止と、後の `Stop` は、1つの terminate を共有する（いまの `stopOnce`）。後の `Stop` は、その結果を返す。確かめられなければ `ErrLeftBehind` を包み、`hub.Run` は `PhaseCleanup`（終了コード 4）にする（いまの `finish` のまま）。自己停止には呼び手の `ctx` がないので、`StopGrace` の後に SIGKILL へ進む。後の `Stop` の `ctx` が終われば、そこで強制の停止に進む（いまの `force`）。
    - **どちらが先かは、`mu` の中の1か所で決める**（PR #36 のレビュー（2回目）の推奨 1。前の版の例は、latch が `mu` の中で `ownerErr` を入れた後、`mu` の外で `stopOnce` を呼ぶ形で、その間に `Stop` が先に `stopOnce` を取ると `stopFirst` が立ち、`Err` が nil になって契約と食い違った）。実装の形の例:
      - `Stop` は、`stopOnce` を呼ぶ前に、`mu` の中で「`done` が閉じておらず、`ownerErr` がまだ入っていない」なら `stopFirst` を立てる（いまは `stopOnce` の中で `stopFirst = running` を決めている。それを `stopOnce` の前の `mu` の中に移す）。
      - latch は、`mu` の中で「`done` が閉じておらず、`stopFirst` が立っていない」なら `ownerErr` を入れる。その後に、`mu` の外で `stopOnce` で terminate を始める（`stopFirst` は立てない）。
      - `wait` は、`mu` の中で、`stopFirst` が立っていれば `Err` を nil に、そうでなく `ownerErr` があれば `ownerErr` に、どちらでもなければ `*ExitError` にする。
      - こうすると、`Err` の答えは `mu` の中で先に印を立てたほうで決まり、`stopOnce` をどちらが先に取ったか（terminate を誰が始めたか）には依らない。terminate は1つで、結果はどちらの呼び手にも同じ。
    - **`hub.Run` で latch と `Stop` が重なる場面**【読んだ: `run.go` の手順 9 と `finish`】: `hub.Run` が `Stop` を呼ぶのは、`select` で終わり方を決めた後だけ。(1) 取り消しと重なった場合は、`canceled` が先に決まり、`finish` は nil を返す（終了コード 0。利用者が止めた。ただし、その後の `Stop` が後始末を確かめられなければ、`finish` は `PhaseCleanup` を返し、終了コード 4。ほかの段落と同じく、いまの `finish` のまま。PR #36 の3回目の確認の細部）。(2) `Serve` の失敗と重なった場合は、`Done` がまだ閉じていなければ `PhaseListen`（終了コード 2）、閉じていれば `PhaseRuntime` で `cause` は latch の `*OwnerError`（`Stop` はまだ呼ばれていない。終了コード 3）。(3) `Done`（子の自分の終了）と重なった場合は、`*OwnerError` か `*ExitError` で、どちらも `cause` は nil でない（終了コード 3）。どの場面でも、確認の失敗が「何もなかった 0」になるのは、利用者の取り消しと重なり、後始末も済んだときだけ。【(A)。O2 のレビューで分かった（2026-12-06）。オーケストレーターの許可】`hub.Run` は、`select` から起きた時点で、`Stop` を待つ前に終わり方を決める。(1) は、`select` が取り消しを先に選んだ場合の話として残る。`hub.Server` の印（§6.2）で起きた場合は、`Stop` を待つ間に取り消しが届いても 0 にせず、`PhaseRuntime`（子が残りうれば `PhaseCleanup`）。ほかの分岐（`Serve` の失敗など）で起きたときも、印がもう立っていれば拾い、(2) の `PhaseListen` ではなく、確認の失敗として終わる。固定の行（§6.3 の 4）は1度だけ出す。
  - `hub.Run` は、`errors.Is(cause, upstream.ErrNotVerified)` のとき、ログの文を `the upstream was stopped because its port could not be verified` にする（いまの `the upstream exited while the hub was running` の代わり）。
- **既存の宣言で変わるところ:**
  - `Upstream` に `Dial` が増える。docker の `dockerUpstream`（`internal/upstream/docker.go`）は素の dial を返す。`internal/hub` のテストの偽物 `leftUpstream` と `cancelOnStop`（どちらも `run_test.go`）は `upstream.Upstream` を埋め込んでいるので、そのままコンパイルが通る（埋め込んだ本物の `Dial` が使われる）【読んだ。`cancelOnStop` は PR #36 のレビューの細部 11 で足した】。ほかに `Upstream` を満たす型は、テストにもない【読んだ: grep】。
  - `Upstream.Err` の doc comment: 上の契約。`errors.As(err, &*ExitError)` だけを見ていた呼び手は、この場合 false になる。いまの呼び手は `hub.Run` の `PhaseRuntime` だけで、`Err` をそのまま `cause` に入れている【読んだ】。
  - `StartExec` の doc comment に、ready の後の Find と `StageOwner` と、子を子だけの session で起動すること（§7.1）を足す。
  - `Stop`、`Done` の契約は変えない。確認の失敗で upstream が自分を止め始めた後も、`Stop` は残りがないことを確かめて戻る。
- `PickLoopbackPort` は変えない。

**`internal/hub`（足すもの、変えるもの）**

```go
type ServerOptions struct {
	// ...（いまのまま）

	// Dial opens a new connection to the upstream; the transport calls it
	// after its own look at UpstreamDone. Nil dials Upstream's host plainly
	// (the M1 behavior; for tests of the Server). An error that wraps
	// ErrUpstreamNotVerified is answered with 502 upstream_not_verified.
	Dial func(ctx context.Context) (net.Conn, error)
}

// ErrUpstreamNotVerified is wrapped by the Dial that Run gives the Server
// when the owner check of the upstream failed.
var ErrUpstreamNotVerified = errors.New("the upstream's listener could not be verified")
```

- `RunOptions` は変えない（判断点 7 = (e)。`AllowSharedSession` は足さない。§10.5.7）。
- `hub.Run`（`run.go`）: `prepare`（手順 2）で、exec のとき、`upstream.CheckOwnerSupport()` を行い、問題をほかの前提と一緒に集める（`PhasePrecondition`）。手順 8 で、`ServerOptions.Dial` に `up.Dial` を包んで渡す（`upstream.ErrNotVerified` を `ErrUpstreamNotVerified` に包み直す。`hub.Server` が `upstream` を import しないため）。
- `ServerOptions.Dial` は、いまの transport の `net.Dialer{Timeout: dialTimeout}`（10s）の dial を置き換える。上限は `Upstream.Dial` が持つ（同じ 10s と `ctx`。上の doc comment）。`Dial` が nil のときは、いまの dialer のまま（PR #36 のレビューの細部 14）。
- hub の session leader の確かめ方（`getsid`）と、「`getsid(0) == getpid()` は必要条件でしかない」の問題は、判断点 7 = (e) で要らなくなった（§10.5.7 に記録として移した）。
- `hub.Server`（`server.go`）: transport の `DialContext` は、いまの `UpstreamDone` の確認の後に、`opts.Dial` があればそれを呼ぶ。`forwardFailure` に、`ErrUpstreamNotVerified` を最初に見る行を足す（`reason` は `upstream_not_verified`）。`proxyError` は、その `reason` を 502 と code `upstream_not_verified` にする。
- **`Phase` は足さない。** 起動のときの失敗は `PhaseUpstream`（`StartError{Stage: StageOwner}`）、運転中の失敗は `PhaseRuntime`（`Err` は `ErrNotVerified` を包む。判断点 3 = (a)）、自己試験の失敗は `PhasePrecondition`。`PhaseRuntime` の doc comment（「Err holds the *upstream.ExitError」）は、「または、upstream の port の確認の失敗（`upstream.ErrNotVerified`）」に広げる。

**`internal/cli`（`hub.go`）**

- `hub` サブコマンドにフラグは足さない（判断点 7 = (e)。`--allow-shared-session` は §10.5.7）。
- 終了コードの表（`exitCode`）は変えない（§5.3）。`ExitUpstreamExited` の doc comment を広げる（判断点 3 = (a)）。

## 5.2 OS の分け方（ビルドタグ）

- ファイル名の接尾辞（`_linux.go`、`_darwin.go`、`_darwin_arm64.s`、`_darwin_amd64.s`）で分ける。`owner_other.go` だけ `//go:build !linux && !darwin`。
- いまの `exec.go` は `runtime.GOOS` で分けている（`probe`）。新しいコードは、OS に固有の syscall の定数（`SO_REUSEPORT` は Linux 15、macOS 0x200）と asm を使うので、ファイルで分ける。

## 5.3 終了コード（D30 の 1〜4 に収める）

| 失敗 | Phase | 終了コード | 区分 |
|---|---|---|---|
| 自己試験の失敗（確認が働かない環境） | `PhasePrecondition` | 1 | (A)。「何も起動していない」のまま正しい。secret の解決の前 |
| ready のときの確認の失敗 | `PhaseUpstream`（`StageOwner`） | 2 | 決定（1）で止まるだけ。番号は (A)。「起動の失敗。後始末は済んだ」のまま正しい |
| 運転中の確認の失敗 | `PhaseRuntime` | 3 | 決定（3）。「運転中に upstream が終わった」の意味を「運転中に upstream を失った（終わった、または port の確認が失敗して hub が止めた）」に広げる |
| どれでも、後始末に失敗 | `PhaseCleanup` | 4 | (A)。いまのまま |

- 新しい番号は足さない（判断点 3 = (a)。番号 5 を足す案は §10.5.3）。前の版の「session leader でない（前景の hub）」の行（終了コード 1）は、判断点 7 = (e) でなくなった（§10.5.7）。

## 5.4 `X-Relay-Error` の code、ログ、エラーの文言（D34）

- **code:** `upstream_not_verified`（502）。確認が断った要求に返す。本文の `message` は `the hub could not verify that the upstream's port is held by the upstream`。latch の後の要求も、`UpstreamDone` が閉じるまでは同じ code（閉じた後は、いまの `upstream_exited`）。relay は知らない code を hub の失敗として扱う（README §12 の M2）ので、relay の側に知識は要らない。
- **`upstream_not_verified` の要求は、誰にも届いていない（設計の上の保証。relay のメモ §11.2 の 2 への答え）:**
  - その要求の dial が断られたので、`http.Transport` は要求を1バイトも書いていない（`DialContext` が返した接続にだけ書く。TLS はない。§3.1）。断り方は3つで、どれも書かない: ② で断れば dial しない。④ で断れば、張った接続に何も書かずに閉じる（相手には、接続が張られて閉じたことだけが見える）。latch の後は dial しない（§3.1 の ①）。
  - 本文のある POST は、transport が送り直さない（hub は `GetBody` を立てない。D51。`net/http` の `shouldRetryRequest` は、書き始めた後の本文つきの要求も、`GetBody` のない本文つきの要求も送り直さない【改訂の読んだ: go1.26.11 の `transport.go` の `shouldRetryRequest` と `request.go` の `isReplayable`】）。そのため、POST と DELETE の `upstream_not_verified` は、upstream にも port の相手にも、その要求のバイト列が届いていない。
  - 書いた後の送り直し【(A)。O2 のレビューで分かった（2026-12-06）。オーケストレーターの許可。PR #48 の Codex のレビュー (2)】: transport は、本文のない要求のうち、GET（SSE を開く要求）と、`Idempotency-Key` か `X-Idempotency-Key` のヘッダを持つ要求（`[inject.headers]` で注入できる。DELETE と、本文が空の POST も当たる）を、使い回した keep-alive の接続で書いた後に失敗すると、新しい接続で送り直しうる（`isReplayable`）。その新しい dial が確認で断られても、最初の試みは、確認を通って張った接続（相手は子）に書かれている。hub は、要求ごとに、transport がその要求のために接続を得たか（httptrace の `GotConn`。書き始める前の時点なので、ヘッダの途中まで書いて切れた試みも見落とさない）を記録し、接続を得た後の送り直しが確認で断られたときは、`upstream_not_verified` ではなく、502 `upstream_unreachable`（reason `closed_before_response`）を返す。そのため、**`upstream_not_verified` の要求は、どの method でも、誰にも届いていない。** 前の版は、GET だけを例外として `upstream_not_verified` を返す、としていて、注入した冪等性キーのある要求を見ていなかった。**確認を通っていない相手に届いたものはない**、はどの method でも成り立つ。
  - relay への意味: 同じ hub に送り直しても latch で断られる（hub はまもなく終わる）。新しい hub に送り直しても、`tools/call` が二重に実行されることはない（POST は届いていない）。送り直すかは relay のメモが決める。
  - relay の側の扱い（relay のメモ §7.1）: `upstream_not_verified` を受けたら、同じ hub にも、新しく起動した hub にも、自動では送り直さない（起動し直しには承認が要り、同じ失敗になりうるため）。error を返し、次の要求で relay のメモ §8 の起動し直し（上限つき）に入る。
- **ログ（error。確認が初めて断ったとき1回）:** メッセージ `the listener on the upstream's port could not be verified; stopping the upstream`、属性は `reason`（§5.1 の固定の語）、`port`、`pid`（子の pid）、`when`（`ready`、`before_dial`、`after_dial`）。Linux で候補の行が増えたときは、増えた行の `uid`（数字）も出してよい（別のユーザーか同じユーザーかの手がかり）。
- **ready のログ:** 変えない（`hub is ready` の行に `session_leader` は足さない。判断点 7 = (e)。§10.5.7、§10.3 の 6）。
- **出さないもの:** errno の文言（macOS では取れない。Linux も固定の語に畳む）、相手のプロセスの名前やコマンドライン（読まない。§3.2.1）、upstream の応答（読まない）。
- **出してよい OS の数字:** port、子の pid、`/proc` の行の uid。どれも secret でも、upstream が決められるバイト列でもない（port と pid は、いまも `upstream process started` の行に出ている【読んだ】）。相手の pid は分からない（Linux は inode から pid を探すのは自分の group の中だけ）ので出ない。
- **エラーの文言:** `*OwnerError` は、`the listener on 127.0.0.1:<port> is not the upstream's (<reason>)` の形に、ready のときだけ固定の案内を足す: `the upstream must listen on exactly 127.0.0.1:${port}, without SO_REUSEPORT, from the process group the hub started (for github-mcp-server: --listen-host 127.0.0.1)`。config の値は入れない。
- 自己試験の失敗の文言: `the owner check of the upstream's port does not work on this system (<what failed>); an exec upstream cannot be used here`。`<what failed>` は固定の語（`own listener not found`、`SO_REUSEPORT not detected`、`a free port was accepted`、`not supported on this system`）。

## 5.5 docker 方式（この確認をしない。(A)）

- この確認は exec だけに入れる。`dockerUpstream.Dial` は素の dial（M1 の transport の dial と同じ）で、`StartDocker` は Find をしない。自己試験も、exec のときだけ（docker の hub は、前景でも relay からでも、いまと同じ）。子を `Setsid` で起動するのも exec の子だけ（docker の CLI は `Setpgid` のまま。§7.1）。
- 理由: host の port を持つのは、子の group ではなく Docker の側のプロセスの見込みで、確認はそのままでは当たらない（D53）。D53 は docker の窓への手を決めていないので、このメモも決めない。M4 で本物の Docker を確かめた後に、別に決める。M4 で確かめることは README §12 の M4 のまま。
- コードの上の分かれ目は、`upstream` の `Upstream.Dial` の実装（exec と docker）と、`hub.Run` の `prepare` の kind の分岐の2か所。`hub.Server` は kind を知らない（`Dial` を呼ぶだけ）。
