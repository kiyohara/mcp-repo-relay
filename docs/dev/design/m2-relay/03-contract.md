# 3. 契約

M1 のメモ §2.2 と同じく、下の宣言は実装の PR が本体を書く。非公開の field は例。公開の名前、型、引数、戻り値は、変えるなら実装の前に報告する。**§3.1〜§3.4 の宣言は、一時 package に写して `go vet` が通ることを確かめた**【実測。§17 の E7。2026-12-05 の直しの後にもかけ直した】（直す前の版は、`relay.Error` に `Error()` がなく通らなかった。PR #37 のレビューの実測）。本体は書いていない。M1 の型（`RunOptions`、`Health` の既存の欄）は代わりの型で置き換えた。

## 3.1 `internal/state`

```go
package state

// ResolveRoot は --root の値を、絶対パスにして symlink を解いた（filepath.EvalSymlinks）フォルダのパスにする。
// フォルダでなければエラー。git は実行しない。
func ResolveRoot(dir string) (string, error)

// RepoRoot は dir で `git rev-parse --show-toplevel` を実行し、その出力を ResolveRoot に通して返す。
// git は env の PATH だけで探す（procenv.LookPath。env は CleanPath の後のもの）。子に渡す環境は env、stdin は /dev/null、
// stdout は 4 KiB まで、stderr は捨てる。期限は ctx（呼ぶ側が 10s を付ける）。git の文言はエラーに入れない
// （終了コードだけ。"git rev-parse --show-toplevel failed (status 128); run inside a git repository or use --root"。
// 0 でない終了は、git の外のほかに、safe.directory や Command Line Tools のない Mac の /usr/bin/git でも起きるので、
// 「git の外」と決めつけない）。
func RepoRoot(ctx context.Context, dir string, env []string) (string, error)

// Key は hex(sha256(root + "\x00" + name + "\x00" + config))[:16]。root は ResolveRoot か RepoRoot の結果。
func Key(root, name string, config []byte) string

// ConfigPath は <root>/.config/mcp-repo-relay/<name>.toml。
func ConfigPath(root, name string) string

// ReadConfig は path を最大 MaxConfigBytes まで読む。超えればエラー（内容は出さない）。
func ReadConfig(path string) ([]byte, error)

const MaxConfigBytes = 1 << 20

// ValidName は server 名の形（[A-Za-z0-9][A-Za-z0-9_.-]{0,62}。hub の --name と同じ）と、予約名でないことを見る（B3）。
func ValidName(name string) bool

// Reserved は予約名（B3 = N1。一覧は §3.5 の (A): ps、stop、logs、doctor、init、hub、version、help、run、relay、status）。
var Reserved []string

// Home は state dir の根: env の XDG_STATE_HOME（絶対パスのとき）、なければ <HOME>/.local/state。
// どちらもなければエラー。自分のプロセスの環境は読まない。
func Home(env []string) (string, error)

// Dir は1つの key の state dir（<Home>/mcp-repo-relay/<key>/）。
type Dir struct {
	Path string
	Key  string
}

// Open は state dir を作り（なければ 0700。親も 0700 で作る）、自分の所有で group と other のビットが 0 であることを確かめる
// （hub の CheckSocketPath と同じ規則。D33）。違えば ErrNotPrivate を包んで返す。chmod で直さない。
func Open(home, key string) (*Dir, error)

var ErrNotPrivate = errors.New("state directory must be owned by the current user and not accessible to others")

func (d *Dir) LockPath() string // <Path>/hub.lock
func (d *Dir) LogPath() string  // <Path>/hub.log

// SocketPath は socket のパスを返す。<Path>/hub.sock が limit（バイト）に収まればそれ。収まらなければ、
// <Path>/socket-path に記録されたパスがあればそれ（ほかの relay が選んだもの。§4.4）。どちらでもなければ "" と ok=false。
// 記録を読むたびに、記録のパスの親フォルダを Lstat で確かめる（symlink でないフォルダ、自分の所有、group と other が 0）。
// 違えばエラー。呼ぶ側は、hub を待つループの各回で呼び直す（記録は待っている間に書かれうる。§5.5）。
func (d *Dir) SocketPath(limit int) (path string, ok bool, err error)

// ChooseFallbackSocket は、<TMPDIR か /tmp>/mcp-repo-relay-<uid>/<hash>.sock を選び、そのフォルダを 0700 で作って
// Lstat で確かめ（symlink でないフォルダ、自分の所有、group と other が 0。あれば作らずに同じ検査）、
// <Path>/socket-path に書く（0600、書き換えは rename で）。lock を持っている間だけ呼ぶ。limit に収まらなければエラー。
// <hash> は state dir のパス（Path）の hash の先頭 16 桁（§4.4。(A)。Q4 のレビューで分かった（2026-12-06）。オーケストレーターの許可）。
func (d *Dir) ChooseFallbackSocket(env []string, limit int) (string, error)

// RemoveStaleSocket は path が socket なら消す（Lstat。symlink や普通のファイルは消さずにエラー）。なければ何もしない。
func RemoveStaleSocket(path string) error

// Lock は hub.lock の flock（LOCK_EX）。hub.lock は誰も消さない（§5.1。消すと、次の relay が別のファイルの lock を取れてしまう）。
type Lock struct{ f *os.File }

// TryLock は LOCK_NB で取る。ほかが持っていれば ok=false（エラーではない）。
func (d *Dir) TryLock() (l *Lock, ok bool, err error)

// File は、hub に引き渡すための開いたファイル（exec.Cmd.ExtraFiles に入れる。B1 = L1。§5.1）。
func (l *Lock) File() *os.File

// Close は自分の fd を閉じる。hub に引き渡した後は、hub が持ち続けるので lock は残る。
func (l *Lock) Close() error

// MarkStartFailed は <Path>/start-failed に、起動の失敗を1行で書く（終了コードか "timeout" と時刻）。lock を持っている間だけ呼ぶ（B7 = F1。§5.8）。
// ClearStartFailed は消す。StartFailedSince は、記録の時刻（記録の1行に書いた時刻。ファイルの mtime ではない）が t 以後なら true と、その1行を返す。
// 読めない記録と、形の違う記録はエラーで、呼ぶ側は「起動し直さない」として扱う（(A)。Q1 のレビューで分かった（2026-12-06）。オーケストレーターの許可。§5.8）。
func (d *Dir) MarkStartFailed(what string) error
func (d *Dir) ClearStartFailed() error
func (d *Dir) StartFailedSince(t time.Time) (bool, string, error)

// RespawnsWithin は <Path>/respawns の記録（運転中の起動し直しの時刻。1行に1つ。B2 の K1b。§8）のうち、
// now から window の中の行の数を返す。時刻が now より後の行と、読めない行も、窓の中として数える。ファイルがなければ 0。
// RecordRespawn は now を1行足し、window より古い行を落として書き直す（書き換えは rename で）。
// 書き直すとき、読めない行は落として代わりに now の行を置き（数を減らさない）、未来の時刻の行は残す（§8。(A。レビューの後)）。
// どちらも lock を持っている間だけ呼ぶ。
func (d *Dir) RespawnsWithin(now time.Time, window time.Duration) (int, error)
func (d *Dir) RecordRespawn(now time.Time, window time.Duration) error
```

- 規則: `state` は自分のプロセスの環境を読まない（`os.Getenv` を使わない。hub の `RunOptions.Env` と同じ考え）。テストが環境を並列に差し替えられるため。
- `git` の解決は `procenv.LookPath`（D29 の relay の分）。`GIT_DIR` などの `GIT_*` は、渡された環境のまま（取り除かない。利用者が意図して設定したものと読む。§16）。

## 3.2 `internal/relay`

```go
package relay

// Options は Run の入力。cli が組み立てる。
type Options struct {
	Name       string     // server 名（state.ValidName を通ったもの）
	Root       string     // repo root（realpath）
	ConfigPath string     // 読んだ config のパス（hub に --config で渡す。エラーの文言の source）
	Config     []byte     // 読んだ内容（key の計算に使ったもの。hub に stdin で渡す）
	Kind       config.Kind
	Dir        *state.Dir // Open 済み
	Env        []string   // hub に渡す環境（cli は os.Environ()）。relay 自身の解決にも使う
	HubCommand []string   // hub を起動するコマンドの先頭（既定は [os.Executable(), "hub"]）。テストが差し替える
	StartBudget time.Duration // ready を待つ上限（cli が hub.StartBudget(cfg) + 5s を必ず渡す。relay は config を持たないので既定を計算できない。0 は誤り。§5.5）
	StopBudget  time.Duration // 時間切れの後に、自分が起動した hub の終了を待つ上限（cli が hub.StopBudget(kind) + 2s を渡す。§5.5）
	RespawnWindow time.Duration // §8 の K1b の窓。0 なら 10 分
	MaxRespawns   int           // §8 の K1b。窓の中の運転中の起動し直しの上限（key ごと）。0 なら 3
	Stdin  io.Reader // host からの JSON-RPC（行区切り）
	Stdout io.Writer // host への JSON-RPC だけ。relay は専用の writer を通してだけ書く（§6.5）
	Stderr io.Writer // 診断（`mcp-repo-relay: ` で始まる行）
}

// Run は stdin が閉じるか ctx が終わるまで中継する。正常な終わり（stdin の EOF、ctx の取り消し）は nil。
// それ以外は *Error。Run は hub を止めない（hub は共有）。
func Run(ctx context.Context, o Options) error

type Kind int

const (
	KindPrecondition Kind = iota + 1 // socket のパス、key の違う hub が socket にいる、hub が ready の前に 1 で終わった、など（終了コード 1）
	KindStart                        // hub を ready にできなかった（1 以外の終了、時間切れ。終了コード 2）
	KindLost                         // 運転中に hub か session を失い、続けられない（終了コード 3）
)

// Error は Run が返す失敗。文言は Err の文言（このリポジトリの package が作ったものだけ。§3.2 の規則）。
type Error struct {
	Kind Kind
	Err  error
}

func (e *Error) Error() string
func (e *Error) Unwrap() error // Err
```

- 規則（stdout）: relay が stdout に書くのは、1行に1つの JSON-RPC のメッセージだけ。書き込みは1つの writer（mutex つき）を通し、エラーを見る。書けなくなったら、中継をやめて nil で戻る（host がいなくなった）。
- 規則（stderr とエラー）: relay が書くもの（stderr、`Error` の文言、relay が作る JSON-RPC の error）に、メッセージの本文、ヘッダの値、hub か upstream が決められるバイト列、`net/http` のエラーの文言を入れない（D34 を relay にも当てる。外の package のエラーは固定の分類と型の名前だけ）。例外は、起動の失敗のときに `hub.log` から写す行（§5.7。hub が自分で書いた行だけ）。
- relay は secret を扱わない。config の値（`[inject.*]` の値、`args`）を出さない。出してよいのは、server 名、root、config のパス、key、state dir と socket のパス、終了コード、method の名前。
- `Options` の誤り（`Dir` か `Config` が nil、`StartBudget` か `StopBudget` が 0 以下）は、何もせずに、固定の文の KindPrecondition で終わる（(A)。Q4 の実装で分かった（2026-12-06）。オーケストレーターの許可）。
- **負の `RespawnWindow`、`MaxRespawns`（Q5b の実装で分かった（2026-12-07）。PR #64）:** これも `Options` の誤りで、`Run` の入口で、stdin を読む前に、何も起動せずに、固定の文（`the relay was called wrongly: a negative ...`）の KindPrecondition で終わる（`internal/relay/relay.go` の `checkRespawnOptions`。テストは `TestRunRespawnOptions`）。既定になるのは 0 だけ（10 分、3 回。§8）。本番の cli は 0 を渡す（`internal/cli/relay.go` の非公開の変数 `respawnWindow`、`maxRespawns` は、本番では 0 のまま。変えるのはテストの relay の役だけで、役は負の値も入れられる。§12.1）。PR #64 の Codex のレビューの C5 を受けて足した形。

## 3.3 `internal/cli`

```go
// Run は stdin を受け取るように変える（relay が使う）。main は os.Stdin を渡す。
func Run(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int
```

- relay の入口（`runRelay`。§9）は、`args[0]` が予約名でもフラグでもなければ、それを server 名として扱う。いまの `default` の分岐を置き換える。
- relay の入口でやること（順番）: SIGPIPE を受ける（D46 と同じ形）、標準の `log` を中身を出さない writer に向ける（D34 と同じ形。relay の `http.Transport` が hub ごしに届いた upstream のバイト列を引用しうるため）、signal を捕まえる（§9.1）、フラグ、root、config の読み込みと `config.Parse`（誤りは relay が出して終了コード 1。hub を起動しない）、`state.Open`、`relay.Run`。
- 終了コードの対応は §9.2。
- **確定した形（Q5a の実装。PR #62。2026-12-07）:**
  - 入口（`runRelay`）の順番: SIGPIPE を受ける、stderr を1回だけ lock つきの writer で包む、標準の `log` をその writer に固定の1行を書く writer に向ける、SIGINT、SIGTERM、SIGHUP を捕まえる。その後、別の goroutine（`relayMain`）で、フラグ、repo root（`--root` か、`CleanPath` を通した PATH での `git rev-parse`）、config の読み込みと `config.Parse`（hub を求める前）、key、state dir、`relay.Run`。signal の扱いは §9.1、stderr は §9.3。
  - 相対の `--config` は、作業フォルダを前に付けるだけで、`..` を消さずに開く（`filepath.Abs` や `Join` で `link/..` を消すと、開くファイルが変わりうるため。`--root` の `state.ResolveRoot` と同じ。§4.2。PR #62 のレビューの I5）。
  - `cli.Run` の `stdin` は、hub のサブコマンドにも渡る（`runHub`）。`--config-stdin` は `os.Stdin` ではなく、この `stdin` を読む（§3.4。PR #62 のレビューの I6）。
  - `relay.Options.Env` には、cli が `os.Environ()` を渡す（nil だと hub の環境が空になるため。§5.3）。

## 3.4 hub の側に足す口（このメモが決める分）

`internal/hub`:

```go
type RunOptions struct {
	// ...（M1 のまま）
	// ConfigData が nil でなければ、ConfigPath を読まずに、これを config.Parse(ConfigData, ConfigPath) する。
	// ConfigPath はエラーの source と Name の既定値にだけ使う。
	ConfigData []byte
	// Key は relay が計算した key。空でなければ、コンテナの label（mcp-repo-relay.key=<Key>）、Health.Key、ログの "hub is ready" に入れる。
	Key string
}

type Health struct {
	// ...（M1 のまま）
	Key string `json:"key,omitempty"` // RunOptions.Key
}

// relay が使う定数を公開する（いまは非公開）。値は変えない。
const (
	RelayErrorHeader = "X-Relay-Error"
	MCPPath          = "/mcp"
	HealthPath       = "/_relay/health"
	MaxRequestBody   = 64 << 20
	HealthOK, HealthStopping, HealthUpstreamExited = "ok", "stopping", "upstream_exited"
	CodeNotFound, CodeMethodNotAllowed, CodeUnsupportedEncoding = "not_found", "method_not_allowed", "unsupported_content_encoding"
	CodeRequestTooLarge, CodeBadRequest = "request_too_large", "bad_request"
	CodeUpstreamUnreachable, CodeShuttingDown, CodeUpstreamExited = "upstream_unreachable", "shutting_down", "upstream_exited"
	// もう1本のメモの O2 が（非公開で）足す code。Q2 は O2 の後なので、公開の一覧に入れる（relay の §7.1 の名指しの行と、テストが使う）。
	CodeUpstreamNotVerified = "upstream_not_verified"
)

// StartBudget は、hub を起動してから ready になる（か、失敗して戻り始める）までの最悪の時間（README §6.2 の式）:
// docker なら image の確認の上限（10s）+ secret の解決の上限（90s）+ op を止めて戻るまで（2×KillGrace + 1s）+ cfg の ready_timeout。
// exec なら image の確認がなく、持ち主の確認が足す時間 upstream.OwnerCheckBudget（1s。もう1本のメモの O1 が公開する）を足す。
// 起動のときの確認の失敗で hub の中で起動し直すことはない（もう1本の判断点 1 = (a)）ので、ready_timeout は1回分。
// 式の部品の値は、それぞれの package の定数から取る。関数なので、部品が増えても relay の側は変わらない。
func StartBudget(cfg *config.Config) time.Duration

// StopBudget は、hub が止まり始めてから終わるまでの全体の上限（D37。exec 約 28s、docker 約 48s）。
func StopBudget(kind config.Kind) time.Duration

// SocketPathLimit は、この OS の unix socket のパスの上限（バイト。いまの socketPathLimit を公開する）。
func SocketPathLimit() int
```

- 書き方は例（`const ( a, b = ... )` の並びは整えてよい）。名前と値は契約。
- `run_docker.go` の `containerLabels` に、`Key` が空でなければ `mcp-repo-relay.key=<Key>` を足す。

`internal/cli` の `hub` サブコマンドに足すフラグ（内部用。README §8 の「M2 で変わりうる」の範囲）:

| フラグ | 意味 |
|---|---|
| `--config-stdin` | config を `--config` のファイルからではなく、stdin から EOF まで読む（最大 `state.MaxConfigBytes`）。`--config` は source の名前として必須のまま |
| `--config-sha256 <hex>` | `--config-stdin` と組で必須。読んだ内容の sha256 と違えば、`mcp-repo-relay: hub: the server definition from the relay is incomplete` を出して終了コード 1（Phase は Config に当たる。何も起動しない） |
| `--key <key>` | `RunOptions.Key` |
| `--lock-fd <n>` | relay が `hub.lock` の lock を引き渡す fd（B1 = L1。§5.1）。hub は、最初に（子を起動する前に）その fd に `syscall.CloseOnExec(n)` で close-on-exec を立て、`flock(n, LOCK_EX\|LOCK_NB)` が通ることを確かめる（relay と同じ開いたファイルの記述なら通る【PR #37 のレビュー（2回目）の実測: Linux と macOS】）。**この検査で見分けられるのは、fd が開いていないこと（`EBADF`）と、同じ lock のファイルの別の記述であること（`EWOULDBLOCK`）だけ**で、どちらも終了コード 1。関係のない、lock されていないファイルの fd では `flock` が通ってしまう（同じ実測）ので、**「渡された fd が `hub.lock` の、relay が lock した記述である」ことは検査せず、relay の決まり（relay は `TryLock` で取った `hub.lock` の記述を fd 3 に渡す。§5.1）として守る**（見分けるには、hub に lock のパスを渡して `fstat` の dev と ino を比べる口が要る。M2 では足さない）。`*os.File` は作らない（GC の finalizer が閉じることを避けるため。プロセスが終わるまで fd は閉じない） |

- `--config-stdin` の読み込みと digest の照らし合わせは cli が行い、`RunOptions.ConfigData` に渡す（`hub.Run` は検証済みの内容を受け取る）。
- 前景で動かす hub（M1 の形）は、これらのフラグなしで、いままでどおり動く。

## 3.5 server 名と CLI の形（B3 = N1）

- 決定（B3 = N1）: サブコマンドの名前を予約名にする。CLI の形は README §8 のまま（`mcp-repo-relay <name>`）。`state.Reserved` の名前は server 名にできない（`mcp-repo-relay stop` は `stop` サブコマンドになる）。
- (A)（このメモが決めた細部）: 予約名には、いまのサブコマンド（`ps`、`stop`、`logs`、`doctor`、`init`、`hub`、`version`、`help`）に加えて、将来の候補（`run`、`relay`、`status`）を先に入れておく（後からサブコマンドを足しても、既存の名前を壊しにくい）。`-` で始まる名前は形の検査で断る。
- 予約名の `.toml` を置いても、relay からは使えない。M4 の `init` が予約名を作らないこと、M3 の `doctor` が `.config/mcp-repo-relay/` の予約名を警告すること、README §5.2 と §8 に予約名を書くことを申し送る。
  - **注（2026-12-10。M4 の P5）:** `doctor` の分は M3 で入った（PR #79。`docs/design/m3-lifecycle.md` §0.4 の M2-21、§7.5）。README の分は Q6（PR #67。D65）で入った。
- 採らなかった案（N2、N3）は §14.4。
