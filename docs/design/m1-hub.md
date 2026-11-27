# M1（hub 単体）の設計メモ

M1（README §12）を複数のワーカーで並行して実装するための基準。実装のワーカーとレビュー役は、§2 の宣言と規則を package 間の契約として扱う。契約を変える必要が出たら、実装の前に報告する。

- 作成: 2026-11-27。PR #6 のレビュー（2回と、差分の確認）と、ユーザーの決定（J1〜J8、2026-11-28 の U1、U2）を受けて改訂した。前提は README §3〜§8、§10（D1〜D20）、§14、調査メモ、`docs/test-doubles.md`。
- 印: **【実測】** はこのメモの作業で試したこと。**【レビューの実測】** は PR #6 のレビューと再レビューが試したこと（条件はどちらも §11.1）。**【推測】** は試していないこと。**（J1）** などは、ユーザーが 2026-11-27 に決めた点（§10。すべて、このメモの推奨どおり）。**（U1）**、**（U2）** は、2026-11-28 に決めた点（§10.1 の末尾）。印のない細部は、合意済みの方針の範囲内でここで決めたもの。

## 1. 範囲

完了条件（偽 upstream に `initialize` → `tools/list` → `tools/call` が hub 経由で通り、注入したヘッダが届く）を満たす最小の形にする。後のマイルストーンの分は、受け口だけを置く。

| 項目 | M1 でやること | 後に送るもの |
|---|---|---|
| 入口 | `hub.Run(ctx, RunOptions)` と、前景で動く最小の `hub` サブコマンド（J1） | `--key`、detach、relay からの起動（M2） |
| config | 全キーを読み、検証する（`[lifecycle]` も） | `idle_timeout` を使うのは M3。relay が key を計算した内容を hub に渡す口は M2 |
| socket | 渡されたパスに 0600 で listen する。既にあればエラー | パスの決定、state dir、lock、stale の掃除（M2） |
| idle | `Server.Activity()`（最後のリクエストの時刻、応答中の数）を公開するだけ | タイマーと終了（M3） |
| 停止 | `ctx` の取り消しで、転送をやめ、upstream を止めてから戻る。CLI は SIGINT と SIGTERM を `ctx` につなぐ（J1） | hub が kill -9 されたときの孤児の掃除、復旧（M3） |
| PATH の補完 | しない。hub の子プロセスの解決は、すべて渡された環境で行う（§2.1） | 補完の実装と、その形（M3、D20）。relay の側の解決（M2） |
| ログ | `*slog.Logger` を受け取る。CLI は stderr に出す | `hub.log`、`meta.json`（M2、M3） |
| コンテナの label | `mcp-repo-relay.server=<name>` | key の label（M2。孤児を探すのは M3） |
| D14 | 何もしない（本文を読まない）。`Mcp-` で始まるヘッダは通す | `server/discover` の扱い（M2、relay） |

## 2. package の境界と契約

```
cli ─▶ hub.Run（組み立て）─▶ config    （外部の依存は TOML parser だけ）
            │              ─▶ secret    （標準ライブラリだけ）
            │              ─▶ upstream  （標準ライブラリだけ）
            │              ─▶ procenv   （新規。標準ライブラリだけ）
            └▶ hub.Server（proxy）: config、secret、upstream、procenv を import しない
```

- `config`、`secret`、`upstream`、`procenv` は互いを import しない。型の変換（`config` の値から `upstream` の spec を作る、など）は `hub.Run` だけが行う。
- `hub.Server` には、注入するヘッダを関数で渡す。`upstream` には、環境変数を `upstream.Env` で渡す。どちらも secret の型を知らない。

### 2.1 子プロセスの規則（`op`、`docker`、`exec` の `command` に共通）

- `secret` と `upstream` は、実行ファイルを**絶対パス**で受け取り、名前の解決をしない。`os.Getenv`、`os.Environ`、`exec.LookPath`、`exec.Command(名前)` を使わない。
- 名前の解決は `hub.Run` が `procenv.LookPath(name, env)` で行う。`env` は、`RunOptions.Env`（CLI は `os.Environ()` を渡す）を下の `CleanPath` に通したもの。このメモで「`env`」と書くのは、これを指す。必要なものだけを解決する（`op://` の参照がなければ `op` を探さない）。
- **子に渡す PATH からも、空の要素と相対の要素を除く（ユーザーの決定、2026-11-28。D29）。** `hub.Run` は、最初に `env, removed = procenv.CleanPath(RunOptions.Env)` とし、以後の解決と、子（`op`、`docker`、exec の upstream）に渡す環境のすべてに、この `env` を使う。
  - 理由: 今いるフォルダ（M2 以降は repo root）にある同じ名前のコマンドが、意図せず実行されるのを防ぐ。`LookPath` はこれらの要素を使わないが、子が自分で名前を解決すると、cwd のファイルを拾いうる（docker の CLI が実際に拾うかどうかは【推測。試していない】）。除いておけば、解決に使った PATH と、子が見る PATH が同じ値になる。
  - **除いた要素があれば、hub のログに1行出す**（レベルは warn。CLI では stderr）。メッセージは `removed PATH entries that are empty or not absolute`、属性は、除いた要素の並び（`removed`。空の要素は `""`）と数。PATH の要素はフォルダの名前で、secret を含まない。何も除かなければ、何も出さない。相対の PATH に頼る upstream が、起動した後に自分の中で失敗したとき、この1行で原因を追える。
  - 要素を足したり、順番を変えたりはしない（PATH の補完は M3。D20）。
- **環境が nil でも、親の環境を継がせない。** Go は `cmd.Env == nil` のとき親の環境を渡すので、`secret` と `upstream` は、必ず nil でない slice（空なら `[]string{}`）を `cmd.Env` に入れる。
- 子プロセス（`op`、exec の upstream、`docker` の全コマンド）は、どれも自分の process group（`Setpgid`）で起動する。前景の hub で Ctrl-C を押したときに、端末の SIGINT が子に直接届かないようにするため（docker の CLI に直接届くと、ふつうの停止が「upstream の異常終了」に見えうる【推測】）。
- 理由: `exec.Command(name)` は `cmd.Env` ではなく、自分のプロセスの PATH で解決する【実測】。明示の環境で解決すれば、テストは PATH を並列に差し替えられ、`opmock.Resolve` で解決先を実行前に確かめられる。PATH の補完（D20）の実装の形は、M3 で決める。`hub.Run` の外で補う形なら、補った PATH は `RunOptions.Env` を通って来るので、`hub.Run` も変えずに済む見込み。`hub.Run` の中で補う形でも、`secret` と `upstream` は環境を受け取るだけなので、変えずに済む。

### 2.2 宣言

下の5つの code block は、package ごとのファイルにそのまま写してコンパイルできる【実測。§11.1】。関数に本体がないのは宣言だからで、実装の PR が本体を書く。非公開の field は例で、変えてよい。公開の名前、型、引数、戻り値は変えない。エラーの型は、どれもポインタで返す（`errors.As(err, &target)` の `target` は `*config.Error` などのポインタ）。

```go
package procenv

import "errors"

var (
	// ErrNotFound: PATH のどの要素にも実行できるファイルがない。PATH がない場合と、絶対パスの name が実行できない場合を含む。
	ErrNotFound = errors.New("executable not found")
	// ErrRelativeName: name が "/" を含むのに、絶対パスでない。
	ErrRelativeName = errors.New("executable name must be a bare name or an absolute path")
)

// LookPath は、env の PATH だけで name を探して絶対パスを返す。何も実行しない。規則は §2.3。
func LookPath(name string, env []string) (string, error)

// Get は env（"NAME=value" の並び）から key の値を返す。同じ key が複数あれば最後のもの（os/exec と同じ）。
func Get(env []string, key string) (string, bool)

// CleanPath は env の写し（clean）を返す。PATH は、空の要素と、絶対パスでない要素を除いた値の1つだけになる（§2.3）。
// PATH がなければ、何も足さない。ほかの変数と、PATH の要素の順番は変えない。env が nil でも、clean は nil でない。
// removed は、除いた要素を元の順番で並べたもの（空の要素は ""）。何も除かなければ nil。
func CleanPath(env []string) (clean, removed []string)
```

```go
package config

import (
	"errors"
	"time"
)

type Kind string

const (
	KindDocker Kind = "docker"
	KindExec   Kind = "exec"
)

// Load はファイルを読んで Parse する。読めないときは os のエラーを包んで返す（*Error ではない）。
func Load(path string) (*Config, error)

// Parse は検証まで行う。誤りは *Error で、見つけた問題をすべて入れる。source は文言に使うファイル名。
func Parse(data []byte, source string) (*Config, error)

type Config struct {
	Upstream  Upstream
	Secrets   map[string]string // 名前 → 参照。ここでは "op://" か "env:" で始まることだけを見る
	Headers   []Pair            // [inject.headers]。Name は書かれたとおり。名前順
	Env       []Pair            // [inject.env]。名前順
	Lifecycle Lifecycle
}

type Upstream struct {
	Kind         Kind
	Image        string // docker
	Command      string // exec
	Args         []Template
	Port         int    // docker: コンテナの中の port
	Path         string // 既定 "/mcp"
	ReadyPath    string // 空なら Path を使い、どのステータスでも ready とみなす
	ReadyTimeout time.Duration
}

type Lifecycle struct{ IdleTimeout time.Duration }

type Pair struct {
	Name  string
	Value Template
}

// Template は、placeholder を解析済みの文字列。secret の値は持たない。
type Template struct{ raw string }

func (t Template) Refs() []Ref

// Expand は placeholder を lookup の値に置き換える。ok が false なら、ErrUnresolved を包んだエラーを返す。
func (t Template) Expand(lookup func(Ref) (value string, ok bool)) (string, error)

// String は、書かれたとおりの文字列（展開前）を返す。ログに出してよい。
func (t Template) String() string

// Ref は placeholder 1つ。${secrets.X} は Ref{NamespaceSecrets, "X"}、${port} は RefPort。
type Ref struct{ Namespace, Name string }

const NamespaceSecrets = "secrets"

var (
	RefPort       = Ref{Name: "port"}
	ErrUnresolved = errors.New("unresolved placeholder")
)

// CheckHeaderValue は、ヘッダの値に使えない文字（0x00〜0x1F、0x7F）があればエラーを返す。エラーに v を入れない。
// config は値の固定の部分に使い、hub.Run は展開後の値に使う。
func CheckHeaderValue(v string) error

type Error struct {
	Source   string
	Problems []Problem
}

func (e *Error) Error() string

type Problem struct {
	Key     string // "upstream.image" の形。構文エラーでは空
	Line    int    // 構文エラーだけ。0 なら不明
	Message string // 値と、parser の文言を含まない
}
```

```go
package secret

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"time"
)

type Kind int

const (
	KindInvalidRef        Kind = iota + 1 // 参照の形が違う
	KindUnsupportedScheme                 // その scheme の Provider がない
	KindUnavailable                       // 実行ファイルを起動できない
	KindTimeout                           // ctx の期限切れ
	KindCanceled                          // ctx の取り消し
	KindFailed                            // 終了コードが 0 でない
	KindNotSet                            // env: の変数が未設定か空
	KindInvalidValue                      // 終了コード 0 で、stdout が空か上限超え
)

func (k Kind) String() string

type Error struct {
	Kind     Kind
	Name     string // secret の名前。Resolver が入れる（Provider は空のまま返す）
	Ref      string
	ExitCode int    // KindFailed だけ
	Detail   string // KindFailed だけ。表示専用
	Err      error
}

func (e *Error) Error() string
func (e *Error) Unwrap() error

// Value は解決した値。fmt、slog、JSON、text のどれで出しても "[REDACTED]" になる。
type Value struct{ reveal func() string }

func NewValue(s string) Value

// Reveal は値を返す。ゼロ値の Value では ""（panic しない）。
func (v Value) Reveal() string
func (v Value) Format(f fmt.State, verb rune)
func (v Value) LogValue() slog.Value
func (v Value) MarshalText() ([]byte, error)
func (v Value) MarshalJSON() ([]byte, error)

// SchemeOf は参照の scheme を返す: "op://..." は "op"、"env:..." は "env"、どちらでもなければ ""。
func SchemeOf(ref string) string

// Provider を満たすのは、ポインタ（*OpProvider、*EnvProvider）。
type Provider interface {
	Scheme() string
	// Check は何も実行しない。op は参照の形を、env は形と、変数があること（KindNotSet）を見る。
	Check(ref string) error
	// Resolve は、重複のない参照を、渡された順に解決する。最初の失敗で止め、*Error を返す。
	Resolve(ctx context.Context, refs []string) ([]Value, error)
}

type OpProvider struct {
	Path      string        // op の絶対パス
	Env       []string      // op に渡す環境の全体。nil は空として扱う
	KillGrace time.Duration // SIGTERM から SIGKILL まで。0 なら 2s
}

func (p *OpProvider) Scheme() string
func (p *OpProvider) Check(ref string) error
func (p *OpProvider) Resolve(ctx context.Context, refs []string) ([]Value, error)

type EnvProvider struct{ Env []string }

func (p *EnvProvider) Scheme() string
func (p *EnvProvider) Check(ref string) error
func (p *EnvProvider) Resolve(ctx context.Context, refs []string) ([]Value, error)

type Resolver struct{ providers []Provider }

func NewResolver(providers ...Provider) *Resolver

// Check は全部の参照を見て、問題をすべて返す（errors.Join。要素は *Error で、Name が入る）。何も実行しない。
func (r *Resolver) Check(named map[string]string) error

// Resolve は、NewResolver に渡した Provider の順に、それぞれ名前順で解決する。最初の失敗で止める。
func (r *Resolver) Resolve(ctx context.Context, named map[string]string) (map[string]Value, error)

// Redactor は、行の中の、値と同じバイト列を "[REDACTED]" に置き換える。
// 値に改行があれば行に分け、行ごとに対象にする。8 バイト未満の値（行）は対象にしない（短い値は、関係のない箇所まで消す）。
type Redactor struct{ values []string }

func NewRedactor(values ...Value) *Redactor
func (r *Redactor) Redact(line []byte) []byte

// Writer は、任意の切れ目で書かれたバイト列を行に組み立て、行ごとに Redact して w に書く。
// 64 KiB を超える行は、中身を捨てて、捨てたことを示す1行に置き換える。Close は、残りを流す。
// 返す writer の Write と Close は、どの goroutine から同時に呼んでもよい（w への書き込みは、1行ずつ直列になる）。
func (r *Redactor) Writer(w io.Writer) io.WriteCloser
```

```go
package upstream

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"time"
)

// Env は "NAME=value" の並び。secret を含みうるので、fmt、slog、JSON で出すと名前だけになる。
type Env []string

func (e Env) Format(f fmt.State, verb rune)
func (e Env) LogValue() slog.Value
func (e Env) MarshalJSON() ([]byte, error)

type Upstream interface {
	URL() *url.URL                  // http://127.0.0.1:<port>（パスなし）
	Done() <-chan struct{}          // 起動したプロセス（exec の子、docker run の CLI）が終わり、出力の読み取りも終わると閉じる（§2.4）
	Err() error                     // 規則は §2.4
	Stop(ctx context.Context) error // 規則は §2.4
}

type Options struct {
	ReadyPath      string        // 必須。"/" で始まる
	ReadyAnyStatus bool          // true なら HTTP の応答があれば ready。false なら 200 だけ
	ReadyTimeout   time.Duration // 必須（正の値）
	StopGrace      time.Duration // graceful から強制まで。0 なら 5s
	Output         io.Writer     // upstream の stdout と stderr。書き方の決まりは §2.4。nil なら捨てる
	Logger         *slog.Logger  // nil なら捨てる
}

type ExecSpec struct {
	Path string   // 絶対パス
	Args []string // 展開済み
	Env  Env      // 子に渡す環境の全体。nil は空として扱う
	Dir  string   // 空なら hub の cwd
	Port int      // PickLoopbackPort で取った port。URL() に使う
}

type DockerSpec struct {
	DockerPath    string // docker の絶対パス
	CLIEnv        Env    // docker コマンド自身の環境。nil は空として扱う
	Image         string
	Args          []string // image の後ろに付ける引数
	ContainerPort int
	ContainerEnv  Env    // コンテナに渡す変数。-e NAME（名前だけ）で渡す
	Name          string // コンテナ名。必須
	Labels        map[string]string
}

// PickLoopbackPort は、127.0.0.1:0 に listen して閉じ、その port を返す。
func PickLoopbackPort() (int, error)

// StartExec と StartDocker は、ready になってから戻る。ctx の意味と、失敗時の後始末は §2.4。
func StartExec(ctx context.Context, s ExecSpec, o Options) (Upstream, error)
func StartDocker(ctx context.Context, s DockerSpec, o Options) (Upstream, error)

// CheckDockerImage は、docker image inspect で image が手元にあることを確かめる（J4）。なければ *StartError（StagePreflight）。
// 使うのは s の DockerPath、CLIEnv、Image だけ（ほかの field は、空でよい）。
func CheckDockerImage(ctx context.Context, s DockerSpec) error

type Stage int

const (
	StagePreflight Stage = iota + 1 // CheckDockerImage が失敗した
	StageSpawn                      // プロセスを起動できない
	StagePort                       // docker port で port を得られない
	StageReady                      // ReadyTimeout までに ready にならない
	StageExited                     // ready の前にプロセスが終わった（Err は *ExitError）
)

func (s Stage) String() string

type StartError struct {
	Stage Stage
	Err   error
}

func (e *StartError) Error() string
func (e *StartError) Unwrap() error

// ErrLeftBehind は、後始末（Stop と、起動の失敗の後の片づけ）が、プロセスやコンテナが残っていないことを
// 確かめられなかったときに、返すエラーに包む（errors.Is で見る）。
var ErrLeftBehind = errors.New("upstream may be left running")

// ExitError は、頼んでいない終了。Code は終了コード。シグナルで終わったときは Code が -1 で、Signal に名前が入る。
type ExitError struct {
	Code   int
	Signal string
}

func (e *ExitError) Error() string
```

```go
package hub

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"time"
)

// ---- server.go、socket.go（PR D） ----

type ServerOptions struct {
	Upstream     *url.URL            // upstream.URL() の値
	UpstreamPath string              // config の path
	UpstreamDone <-chan struct{}     // upstream.Done()。閉じた後は転送しない（§6.3）。nil なら見ない
	Inject       func(h http.Header) // 転送の直前に呼ぶ。注入するヘッダを Set する。nil なら何もしない
	Health       Health              // Status 以外を呼ぶ側が埋める
	Logger       *slog.Logger        // nil なら捨てる
}

// Health は GET /_relay/health の本文。secret と、その参照は入れない。
type Health struct {
	Status   string         `json:"status"` // Server が入れる: "ok"、"stopping"、"upstream_exited"
	Name     string         `json:"name"`
	Version  string         `json:"version"`
	PID      int            `json:"pid"`
	Upstream HealthUpstream `json:"upstream"`
}

type HealthUpstream struct {
	Kind string `json:"kind"` // "docker"、"exec"
}

type Server struct{ opts ServerOptions }

func NewServer(o ServerOptions) *Server

// Serve は l で受け付ける。Shutdown で止まったときは nil を返す。
func (s *Server) Serve(l net.Listener) error

// Drain、Shutdown の意味は §6.3。Activity は、/mcp の最後のリクエストの時刻と、応答中の数。
func (s *Server) Drain(ctx context.Context)
func (s *Server) Shutdown(ctx context.Context) error
func (s *Server) Activity() (last time.Time, inFlight int)

var (
	ErrSocketExists        = errors.New("socket path already exists")
	ErrSocketPathTooLong   = errors.New("socket path is too long")
	ErrSocketDirNotPrivate = errors.New("socket directory must be owned by the current user and not accessible to others")
)

// ListenUnix の規則は §6.4。CheckSocketPath は、同じ3つの検査だけを行い、何も作らない。
func ListenUnix(path string) (net.Listener, error)
func CheckSocketPath(path string) error

// ---- run.go（PR G） ----

type RunOptions struct {
	ConfigPath    string        // 必須
	SocketPath    string        // 必須
	Name          string        // 空なら ConfigPath のファイル名から ".toml" を除いたもの。[A-Za-z0-9][A-Za-z0-9_.-]{0,62}
	WorkDir       string        // exec の upstream の cwd。空なら hub の cwd
	Env           []string      // 子プロセスの解決と起動に使う環境。nil は空として扱う
	Logger        *slog.Logger  // nil なら捨てる
	SecretTimeout time.Duration // secret の解決の全体。0 なら 90s
	OnReady       func()        // listen を始めた直後に1回呼ぶ。nil 可
}

// Run は、ctx が取り消されるまで動く。取り消しで止まり、後始末も済んだときは nil、それ以外は *Error を返す。
// どの経路でも（upstream が自分で終わった場合も）、戻る前に Upstream.Stop を呼んで、プロセスとコンテナが
// 残っていないことを確かめ、socket を消す。確かめられなかったときは、どの経路でも PhaseCleanup で返す（§6.3）。
func Run(ctx context.Context, o RunOptions) error

type Phase int

const (
	PhaseConfig       Phase = iota + 1 // config が読めない、検証の誤り、参照の形、Name の形
	PhasePrecondition                  // 実行ファイルがない、env: が未設定、socket のパス、image がない
	PhaseSecrets                       // secret の解決の失敗、展開後の値が使えない
	PhaseUpstream                      // upstream の起動の失敗
	PhaseListen                        // listen の失敗
	PhaseRuntime                       // 運転中に upstream が終わった
	PhaseCleanup                       // upstream の後始末に失敗した（残っているかもしれない）。ほかの Phase より優先する
)

func (p Phase) String() string

type Error struct {
	Phase Phase
	Err   error // 問題が複数のときは errors.Join
}

func (e *Error) Error() string
func (e *Error) Unwrap() error
```

### 2.3 `procenv.LookPath` の規則

- `name` が `/` を含む: 絶対パスなら、そのファイルを下の条件で確かめて返す。絶対パスでなければ `ErrRelativeName`。
- `name` が `/` を含まない: `env` の PATH（`Get` と同じく、最後の `PATH=`）を `:` で分け、順に `<要素>/<name>` を確かめる。**空の要素と、絶対パスでない要素は無視する**（`.` として扱わない）。hub の cwd は repo root になるので、PATH に `.` や空の要素があると、リポジトリに置かれた `op` や `docker` を実行しうるため（Go の `exec.LookPath` が `ErrDot` を返すのと同じ理由）。
- 実行できる条件: `os.Stat`（symlink はたどる）が成功し、フォルダではなく、mode の実行ビットがどれか立っている。返すのは `<要素>/<name>` のままで、symlink は解かない。
- `name` が空のときは、`ErrNotFound`。`/` を含まない `name` で、PATH がないとき、PATH が空のときも、`ErrNotFound`（絶対パスの `name` は、PATH を見ないので、PATH がなくても上の条件で確かめて返す）。
- `CleanPath` は、同じ規則で PATH の値を作り直す（空と相対の要素を除き、残りの順番は保つ）。`PATH=` が複数あれば、最後のものを元にして、1つにまとめる。除いた要素は、元の順番で `removed` に入れる（空の要素は `""`。同じ要素が2回あれば2回）。
- 要素がすべて除かれたときは、`PATH=`（空の値）が残る。空の PATH を、子の側（shell や `execvp`）は cwd として扱う【レビューの実測】。PATH が空と相対の要素だけ、という隅の場合で、`CleanPath` に通す前より悪くはならず、`removed` のログで分かる（§11.2）。
- テスト: 絶対パスの要素だけからなる PATH では、`opmock.Resolve` と同じ結果になること。`opmock.Resolve` は空の要素を `.` として扱うので、空の要素と相対の要素は、別のテストで「無視されること」を確かめる。

### 2.4 `upstream` の規則

- **`StartExec` と `StartDocker` の `ctx` は、起動と ready 待ちだけを区切る。** 戻った後、子は `Stop` が呼ばれるか、自分で終わるまで生きる。`ctx` を後から取り消しても子には何も起きない（`exec.CommandContext` にこの `ctx` を渡さない）。
- 起動の途中で `ctx` が取り消されたら、子を止めてから、`ctx.Err()` を包んだエラー（`errors.Is(err, context.Canceled)` が真）を返す。
- **エラーで戻るときは、子を残さない。** exec は group に SIGTERM、`StopGrace` 後に SIGKILL して、終了を待つ。docker は `docker stop`、だめなら `docker rm -f` でコンテナを消してから、`docker run` のプロセスの終了を待つ（CLI を kill するだけでは、コンテナが残る）。後始末は、渡された `ctx` とは別の、`StopGrace` + 10s の期限で行う。docker の後始末は、コンテナができる前にも走る（`docker stop` も `rm -f` も「ない」で成功し、その後で `docker run` がコンテナを作る、という順番がありうる）。そのため、**`docker run` のプロセスが終わるまで `rm -f` を繰り返し、終わった後にもう一度呼ぶ。** 片づけても残りがないことを確かめられなかったときは、返すエラー（`*StartError` など）に `ErrLeftBehind` も包む（`errors.Join`。`errors.Is(err, ErrLeftBehind)` が真になる）。
- `Stop(ctx)`: graceful に止め、`StopGrace` で強制に進み、**残りがないこと**を確かめてから nil を返す。`ctx` は呼ぶ側が待てる上限で、切れたら、すぐ強制に進む（それでも、残りがないことを確かめてから戻る）。確かめられなかったときだけエラーを返し、そのエラーは `ErrLeftBehind` を包む（docker の `rm -f` が、やり直しても 0 以外で終わる。プロセスの終了を待ちきれない、など）。**`ErrLeftBehind` を包むエラーの文言には、残っているかもしれないものの手がかりを入れる**（exec は pid、docker はコンテナ名。起動の失敗の後の片づけでも同じ。secret は含まない）。`hub.Run` は pid を知らないので、手がかりを運ぶのは `upstream` のエラーで、`Run` はそれをログに出す。`Run` の `ctx` は停止の時点で取り消し済みなので、`Run` は別の `ctx` を作って渡す。
- **`Stop` は、`Done` が閉じた後（子が自分で終わった後）に呼ばれても、残りがないことを確かめる。** `Done` が示すのは「起動したプロセスが終わった」ことで、「何も残っていない」ことではない。
  - docker: `docker run` の CLI だけが死ぬと、コンテナは port を公開したまま動き続ける【レビューの実測: CLI を SIGKILL すると、コンテナは Up のまま】。`Stop` は、どの経路でも最後に `docker rm -f <name>` を呼び、終了コード 0 を「いない」の確認に使う（いない名前でも、`docker stop` の直後でも 0。daemon に届かないときは 1【レビューの実測】。文言を読まずに済む）。0 以外のときに短く待ってもう一度呼ぶかどうかは、F に任せる。
  - exec: 子の process group に残りがあれば、SIGKILL する。やり方は C に任せる（決まりは「残りがないこと」）。
- `Stop`、`Done`、`Err` は、どの goroutine から、何度呼んでもよい。2回目以降の `Stop` は、1回目と同じ結果を返す。
- `Err()`: `Done` が閉じる前は nil。閉じた後は、`Stop` が**`Done` より先に**呼ばれていれば nil（終了コードによらない）、そうでなければ `*ExitError`（**終了コードが 0 でも**。頼んでいない終了は、すべて異常として扱う）。`Done` の後で `Stop` を呼んでも、`Err()` は `*ExitError` のまま変わらない。
- **`cmd.WaitDelay` を設定する**（exec の子と、`docker run` の CLI の両方。値は C に任せ、F は同じ値を使う）。設定しないと、子が終わっても、孫が出力の pipe を持っている間は `cmd.Wait` が戻らず、`Done` が閉じない【レビューの実測: `sh -c 'sleep 4 & exit 0'` で、`WaitDelay` なしは 4 秒後、500ms なら 500ms で戻り、group に孫が残る】。その間、hub は upstream の終了に気づけず、`Done` の後の `Stop` が group の残りを片づける決まりにも届かない。
  - `Done` は、子が終わって出力の読み取りが終わったとき、または、子が終わってから `WaitDelay` が過ぎたときに閉じる。後者では、`os/exec` が pipe を閉じるので、その後は `Output` に書かれない。
  - `WaitDelay` で打ち切られたとき（`cmd.Wait` が `exec.ErrWaitDelay` を返す）の `Err()` も、上と同じ規則: `Stop` が先なら nil、そうでなければ `*ExitError` で、`Code` と `Signal` は子のもの（子が終了コード 0 で終わっていれば `Code` は 0）。`exec.ErrWaitDelay` は、`ExitError` には入れない（ログに1行出す）。
- **`Options.Output` への書き込み:** `upstream` は、子の stdout と stderr に**同じ writer**（`Output`）を渡し、自分ではそこに書かない。`os/exec` は、`Stdout` と `Stderr` が同じ writer なら `Write` を同時に呼ばない。切れ目は任意でよい。**`Done` が閉じた後は、`Output` に書かない**（`Done` は、出力の読み取りが終わるか、`WaitDelay` で打ち切ってから閉じる）。docker の補助のコマンド（`docker port`、`stop`、`rm`、`image inspect`）の出力は、`Output` に流さない（`Stop` の中の `rm -f` は、`Done` の後に動く）。`hub.Run` は、これを根拠に、`Stop` が戻った後で `Redactor.Writer` を `Close` する。受け側の `Redactor.Writer` も、同時の `Write` に耐える（§2.2）。両側で守るのは、片方の実装が変わっても、値をまたいだ書き込みが伏せられずに出ることがないようにするため。
- ready の `GET` は、redirect をたどらず、proxy の環境変数を使わない。`ReadyAnyStatus` が false のときは、200 だけを ready とする。子が終わっていたら、その時点で `StageExited` で失敗する。
- **spec を、ログ、エラー、`%v` に入れない。** `Env` は表示で名前だけになる【実測】が、これは保険で、規則は「渡さない」。ログに出してよいのは、実行ファイルのパス、`Args`、image、コンテナ名、port、`Env` の名前。`Options.Output` に来る子の出力を、`upstream` は自分のログやエラーに写さない（伏せるのは `hub.Run` が渡す writer の役目。§4.2）。

## 3. config（TOML）

parser は **`github.com/BurntSushi/toml` v1.6.0**。`go-toml/v2` v2.4.3 と同じ入力で比べた【実測】。どちらも外部の依存がなく、引用符つきのキー（`"X-MCP-Tools"`）の大文字小文字を保ち、キーと table の重複を構文エラーにする。BurntSushi を選ぶ理由は、型の誤りの扱いを自前にする下の形で、必要なもの（構文エラーの行番号）が `ParseError.Position` で足りること。

**parser の文言は、利用者に見せない。** BurntSushi のエラー文言は、引用符を付け忘れた値の先頭を含む（`T = QwErTyUiOpAsDfGh123456` で 16 文字が出る。数字だけの長い値と日付の形の値は全体が出る）【レビューの実測】。誤って貼られた raw token に引用符がない、という場面がこれに当たる。そこで、次の形にする。

1. `map[string]any` に decode する（型を指定しないので、型の誤りは parser からは出ない）。
2. エラーなら、`ParseError.Position.Line` だけを使い、問題を1件、`<file>:<line>: invalid TOML syntax` として返す。`ParseError.Message`、`ErrorWithPosition()`、`LastKey`、`Error()` は出さない。上の入力はどれも `ParseError` になり、行番号が取れる【実測】。`ParseError` でないエラーが返った場合も、同じ文言を行番号なし（`Line` は 0）で返し、parser の文言は出さない。
3. 成功したら、map を自前でたどり、未知のキー、型（string、integer、配列、table）、§3.1 の検証を行って、問題をすべて集める。文言に値を入れない。

A は、次の種類の壊れた入力（値は作り物。本物の token の形と長さにしない）を fixture にし、どれも問題が1件で行番号が合うことと、エラーの全文に、値の 4 文字以上の部分列がどれも現れないことを確かめる。

- 引用符のない値: 英字と数字の並び、`github_pat_` で始まる値、16進40桁、数字で始まる値、数字だけの長い値、日付の形、base64 の形（`+`、`/`、`=` を含む）
- `true` や `false` に続く裸の文字（`trueXXXX`）、配列の中の裸の値、inline table の中の裸の値
- 閉じていない文字列（basic、literal、複数行）、引用符の後ろのごみ
- キーの重複、table の重複、`=` のない行、キーだけの行
- NUL、不正な UTF-8、UTF-16 の BOM

このうち少なくとも 10 種類で、parser の文言には値の一部か全体が出る【レビューの実測: 24 通りがどれも `ParseError` で、行番号が取れた】。

### 3.1 キー

| キー | 型 | 既定値 | 検証 |
|---|---|---|---|
| `upstream.kind` | string | 必須 | `"docker"` か `"exec"` |
| `upstream.image` | string | docker で必須 | exec では書けない。空白なし、`-` で始まらない |
| `upstream.command` | string | exec で必須 | docker では書けない。`/` のない名前（PATH で探す）か絶対パス。相対パスは書けない（J3） |
| `upstream.args` | string の配列 | `[]` | `${port}` だけ使える |
| `upstream.port` | integer | docker で必須 | コンテナの中の listen port（1〜65535）。exec では書けない |
| `upstream.path` | string | `"/mcp"` | `/` で始まる。`?`、`#`、空白、制御文字なし |
| `upstream.ready_path` | string | なし | 同上。あれば `GET` が 200 で ready。なければ `path` への `GET` に HTTP の応答が返れば ready |
| `upstream.ready_timeout` | string（duration） | `"30s"` | 1s〜5m |
| `secrets.<NAME>` | string | - | NAME は `[A-Za-z_][A-Za-z0-9_]*`。値は `op://` か `env:` で始まる。どこからも参照されない secret はエラー |
| `inject.headers.<Name>` | string | - | Name は HTTP の token。大文字小文字を無視して重複なし。下の予約名は書けない。値の固定の部分は `CheckHeaderValue` を通す |
| `inject.env.<NAME>` | string | - | NAME は `[A-Za-z_][A-Za-z0-9_]*`。値に NUL なし。docker では `PATH`、`HOME`、`DOCKER_` で始まる名前は書けない（J3、§5.2） |
| `lifecycle.idle_timeout` | string（duration） | `"30m"` | 正の値。M1 は読むだけ |

- 未知のキーと table はエラー。型は厳密に見る（`"X-MCP-Readonly" = true` はエラーで、`"true"` と書くよう案内する）。
- 予約名（`[inject.headers]` に書けない。大文字小文字を無視）: `Host`、`Content-Length`、`Content-Type`、`Content-Encoding`、`Accept`、`Accept-Encoding`、`Expect`、`Last-Event-ID`、`Connection`、`Transfer-Encoding`、`Upgrade`、`TE`、`Trailer`、`Keep-Alive`、`Proxy-` で始まるもの、`Mcp-` で始まるもの、`X-Relay-Error`。クライアントか hub が決めるヘッダなので、注入と混ぜない（§6）。`Accept-Encoding` を注入すると、圧縮された応答が relay に届く。
- placeholder は `${secrets.<NAME>}` と `${port}` だけ。`$$` は `$` 1文字。それ以外の `${...}` と、閉じていない `${` はエラー。後ろが `{` でも `$` でもない単独の `$` は、そのままの文字。展開は1回だけで、展開後の値をもう一度走査しない。未定義の secret を指す placeholder はエラー。

| 場所 | `${secrets.X}` | `${port}` |
|---|---|---|
| `inject.headers` の値 | 可 | 不可 |
| `inject.env` の値 | 可 | 可 |
| `upstream.args` | 不可（コマンドライン引数に secret を出さない。README §7） | 可 |

- `${port}` は「upstream が listen すべき port」。exec では hub が選んだ port、docker では `upstream.port` の値。exec で `args` にも `inject.env` にも `${port}` がなければエラー（upstream に port を伝える手段がない）。
- エラーメッセージ（英語）: 問題をすべて並べる。形は `<file>: <key>: <message>`（構文エラーは `<file>:<line>: invalid TOML syntax`）。**値は出さない。** `[secrets]` の値が参照の形でないときも、値を出さずに「`op://` か `env:` の参照を書く」と案内する。

### 3.2 例

```toml
# GitHub のプリセット（M4 の github.toml.example の元）
[upstream]
kind       = "docker"
image      = "ghcr.io/github/github-mcp-server@sha256:f8ee4dedc7d5c8cb32854ab91cc92a31c55a8a5510708cf8742e9f9427588ca6" # v2.3.0（D13）
args       = ["http"]     # 絞り込みのフラグや env は付けない
port       = 8082
ready_path = "/.well-known/oauth-protected-resource"

[secrets]
GITHUB_TOKEN = "op://<VAULT>/<ITEM>/<FIELD>"

[inject.headers]
"Authorization" = "Bearer ${secrets.GITHUB_TOKEN}"
"X-MCP-Tools"   = "list_pull_requests,search_pull_requests,pull_request_read,create_pull_request,update_pull_request,issue_read,list_issues,search_issues,issue_write,add_issue_comment,add_reply_to_pull_request_comment,pull_request_review_write,add_comment_to_pending_review,actions_get,actions_list,get_job_logs"
# "X-MCP-Readonly" = "true"
# X-MCP-Toolsets は書かない（X-MCP-Tools との和集合になる。調査メモ §3.3）

# exec の例（[upstream] だけ）
# kind    = "exec"
# command = "github-mcp-server"
# args    = ["http", "--listen-host", "127.0.0.1", "--port", "${port}"]
```

### 3.3 README §5.2 から変える点（J3）

| 変更 | 理由 |
|---|---|
| `upstream.command` を足す | exec の実行ファイル。§5.2 の例にはなかった |
| `${port}` を足す（`args` と `inject.env`） | §5.2 が「M1 で決める」とした、port を渡す書式。フラグの名前を hub が知らなくて済む |
| `upstream.ready_path`、`ready_timeout` を足す | ready 判定の URL は upstream ごとに違う（GitHub は well-known。調査メモ §1） |
| `path` に既定値 `"/mcp"` | 省略できるようにする |
| 未知のキー、kind に合わないキー、使われない secret をエラーにする | fail-loud。打ち間違いを黙って無視しない |
| `inject.env` で `${secrets.X}` と `${port}` を使える、と明記する | §5.2 の注記（secret を env で渡す upstream 用）を仕様にする |
| `docker_args`（§11-8 の案）は入れない | ローカルの Docker Desktop では不要の見込み（M4 で確かめる）。`-v` や `--network host` を config から足せる口は、後から足せるが、消しにくい |

## 4. secret の解決

| 観点 | `op read` を参照ごとに直列で（**採用**、J2） | `op inject` で一括 |
|---|---|---|
| 承認ダイアログ | 1回の見込み【推測】。本物では未実測（`docs/manual-test.md` の #12） | 1プロセスなので1回【推測】 |
| 失敗の切り分け | 失敗した呼び出し = 失敗した参照。文言を読まずに特定できる | 全体が失敗する。どの参照かは stderr の文言を読まないと分からない |
| 値の受け渡し | stdout が値そのもの（`--no-newline`） | 出力から値を切り出す。値に改行や区切りがあると壊れるので、工夫が要る |
| モック | 対応済み（正常、遅延、4種の失敗、呼び出しの記録） | 未対応。足すと M4 の照合項目も増える |

- GitHub のプリセットは secret が1つなので、どちらでも差が出ない。**切り替える条件:** M4 の #12 で、続けて読むと承認が複数回になると分かったら `op inject` にする。`Provider.Resolve` が参照をまとめて受けるので、変わるのは `OpProvider` の中とモックだけ。
- 呼び方: `<op の絶対パス> read --no-newline <ref>`。stdin は `/dev/null`。環境は `OpProvider.Env`（`hub.Run` は、§2.1 の `env` をそのまま渡す）。stdout は 64 KiB、stderr は 4 KiB まで。
- 参照の形: `op://` で始まり、`/` で区切った空でない要素が3つか4つ、制御文字なし。`env:<NAME>` の NAME は `[A-Za-z_][A-Za-z0-9_]*` で、`EnvProvider.Env` から読む。
- timeout: 解決の全体で `SecretTimeout`（既定 90s。`hub.Run` が `ctx` に期限を付けて `Resolve` に渡す）。切れたら SIGTERM、`KillGrace`（2s）後に SIGKILL【実測: `cmd.Cancel` と `WaitDelay` で、trap つきの子が SIGTERM を受けて終わる】。M2 の relay の待ち時間は、`SecretTimeout` + `ready_timeout` より長くする（README §6.2 の例の 120 秒では余裕がない）。

### 4.1 順番と、失敗の分類

**承認ダイアログより前に、直せる誤りをすべて出す。** そのために:

- `Resolver.Check` が、解決の前に全部の参照を見る。`EnvProvider.Check` は、変数が未設定か空なら `KindNotSet` を返す（環境を読むだけで、何も実行しない）。これで、`env:` の未設定は `op` を呼ぶ前に分かる。
- `hub.Run` は、`NewResolver(envProvider, opProvider)` の順で渡す。`Resolve` は `env` を先に、次に `op` を、それぞれ名前順に解決する。同じ参照は1回だけ。最初の失敗で止める（承認を続けて求めない）。
- `hub.Run` が `op` を探すのは、`SchemeOf` が `"op"` を返す参照が1つでもあるときだけ。見つからなければ `PhasePrecondition`（`OpProvider` は `Check` のために、`Path` が空のまま登録してよい。`Resolve` には進まない）。

失敗の分類は、起動の成否、`ctx` の状態、終了コード、出力の形だけで決める。**`op` の文言で分岐しない。**

| 状況 | Kind | 分かる時点 | hub の Phase |
|---|---|---|---|
| 参照の形が違う / scheme の Provider がない | `InvalidRef` / `UnsupportedScheme` | `Check` | Config |
| `env:` の変数が未設定か空 | `NotSet` | `Check` | Precondition |
| 実行ファイルを起動できない | `Unavailable` | `Resolve` | Precondition |
| 期限切れ / hub の停止 | `Timeout` / `Canceled` | `Resolve` | Secrets / （取り消しなので nil で戻る） |
| 終了コードが 0 でない（拒否、時間切れ、参照なし、lock のどれも） | `Failed`（`ExitCode` と `Detail`） | `Resolve` | Secrets |
| 終了コード 0 で、stdout が空か上限超え | `InvalidValue` | `Resolve` | Secrets |

- `Detail` は stderr の最後の1行を、制御文字を除いて 300 文字に切ったもの。表示専用。テストは `Kind` と `ExitCode == 1` を見て、`Detail` は `opmock.Msg*` を含むことだけを確かめる（モックの使い方の誤りは終了コード 64 なので、ここで見つかる）。bizdate のトラブルシュート表との突き合わせは、このリポジトリからは読めないので M4 に残す。

### 4.2 secret を出さないための作りと、受け持ち

| 決まり | 受け持つ package |
|---|---|
| `Value` は値を関数の中に持つ。string の field だと、非公開の field として入れ子になったときに `%v` で値が出る。関数ならアドレスしか出ない【実測】 | `secret` |
| `Reveal()` を呼ぶのは2か所だけ: `Inject` の closure の中と、`upstream.Env` を組み立てる箇所 | `hub.Run` |
| `Reveal()` した後の値を持つもの（`ExecSpec`、`DockerSpec`、`Env`、注入するヘッダ）を、ログ、エラー、`%v` に入れない（§2.4）。`[]string` のままだと `%+v` で値が出る【レビューの実測】ので、`upstream.Env` は表示で名前だけにする【実測】 | `upstream`、`hub` |
| upstream の出力は、`Redactor.Writer` を通してからログに書く。`hub.Run` が `red.Writer(ログへ書く writer)` を作って `Options.Output` に渡し、`Upstream.Stop` が戻った後に `Close` する。同時の書き込みは、両側で防ぐ（§2.4）: `upstream` は stdout と stderr に同じ writer を渡して `Done` の後は書かず、`Redactor.Writer` は同時の `Write` に耐える | `hub.Run`（つなぐ）、`upstream`（書き方）、`secret`（行に組み立てて伏せる） |
| エラーには、secret の名前、参照、ヘッダ名だけを入れる | 全部 |
| 展開後のヘッダの値を `config.CheckHeaderValue` に通す。だめなら `PhaseSecrets`（切り詰めない） | `hub.Run` |
| 引数に secret を出さない（`args` での `${secrets.X}` を断る、docker は `-e NAME`） | `config`、`upstream` |

**漏れのテスト**（ログの全文と、エラーの文字列の全文に、ダミーの token のどの部分列（8 文字以上）も現れないこと）は、成功の経路だけでなく、失敗の経路にも置く。

| PR | 置くテスト |
|---|---|
| A | §3 の壊れた入力と、raw token を `[secrets]` や `[inject.headers]` に直接書いた入力（構文は正しい）で、エラーに値が出ない |
| B | `Value` を fmt の各 verb、slog（text と JSON）、`encoding/json` で出す。`op` の失敗、時間切れのエラー。`Redactor.Writer` に、値の途中で切れた書き込みを渡す |
| C、F | `Env` に token を入れて、spawn の失敗、ready の時間切れ、ready の前の終了、運転中の終了を起こす |
| D | `Inject` が token を入れた状態で、正常、502、503、404 を起こす |
| G、H | 完了条件のテスト（成功）と、secret の解決の失敗、upstream の起動の失敗 |

## 5. upstream の起動と監視

| | exec | docker |
|---|---|---|
| 起動 | `<絶対パス> <args>`。cwd は `Dir` | `docker run --rm --pull=never --name <n> --label k=v ... -p 127.0.0.1::<port> -e NAME ... <image> <args>`。attached（`-d`、`-i`、`-t` なし）。label と `-e` は名前順 |
| port | `hub.Run` が `PickLoopbackPort` で取り、`${port}` で渡す | Docker が選ぶ。`docker port <n> <port>/tcp` を 100ms おきに呼び、`127.0.0.1:<p>` の1行だけを受け付ける。コンテナができる前は終了コード 1【実測】なので、`ReadyTimeout` まで繰り返す |
| 環境変数 | `Env` がすべて。`hub.Run` は、§2.1 の `env` のうち `PATH`、`HOME`、`TMPDIR`、`USER`、`LANG` と、`[inject.env]` だけを入れる（J7） | §5.2 |
| ready | ready の URL に `GET`。100ms おき、1回 2s、全体で `ReadyTimeout`。子が終わっていたら、その時点で失敗 | 同じ（`docker run` が終わっていたら失敗） |
| 停止 | group に SIGTERM → `StopGrace` → group に SIGKILL。子が先に終わっていても、group に残りがないことを確かめる | `docker stop -t <秒> <n>`（秒は `StopGrace` の切り上げで、1 以上）→ `docker run` の終了を待つ → **どの経路でも、最後に `docker rm -f <n>`**（終了コード 0 が「いない」の確認。§2.4） |
| 異常終了の検知 | `cmd.Wait` | `docker run` の終了【実測: `docker stop` で、attached の `docker run` はコンテナの終了コードで終わり、`--rm` でコンテナが消える】。125 は docker 自身の失敗【実測: image がない】 |
| ログ | stdout と stderr を `Options.Output` へ | 同じ（コンテナの出力と、docker のエラー） |

- attached にする理由: 1つのプロセスで、終了の検知、終了コード、ログが揃う（`docker wait` と `docker logs -f` が要らない）。
- `--pull=never`（J4）: image がなければ 125 で失敗する【実測】。その前に `CheckDockerImage`（`docker image inspect <image>`。あれば 0、なければ 1。digest 指定でも同じ。daemon に届かない場合も 1【レビューの実測】）で確かめるので、案内は「image が手元にないか、Docker が動いていない。`docker pull <image>` を実行する」になる。
- コンテナ名と label は `hub.Run` が作って `DockerSpec` に入れる。名前は `mcp-repo-relay-<Name>-<乱数8桁の16進>`、label は `mcp-repo-relay.server=<Name>`。`upstream` は、`Name` が空ならエラーにするだけ。
- `docker port`、`docker stop`、`docker rm`、`docker image inspect` は、1回 10s（`stop` は grace + 10s）の期限で動かす。

### 5.1 exec の port の取り合い（J8）

空きを取ってから upstream が bind するまでに、ほかのプロセスが同じ port を取ると、hub はその相手に、注入したヘッダ（raw の token）を付けて転送しうる。相手は別のユーザーのプロセスでもよい。

- 対策: ready の条件に「子が生きていること」を入れる。子の終了を検知したら転送をやめる（§6.3）。再試行はしない（bind の失敗とほかの失敗を、文言を読まずに区別できない）。
- 残る危険: 子が生きたまま bind に失敗し、別のプロセスが ready の URL に応答する、という重なりは防げない。より良い汎用の手は見つかっていない（listener の持ち主の pid を調べるのは OS ごとの実装になり、fd を渡す方式は upstream の対応が要る）。
- GitHub のプリセットは docker（port は Docker が取る）なので当たらない。この危険は受け入れて、README §7 に明記する（J8。文面は §10.2）。

### 5.2 docker の環境変数

- `hub.Run` は、`CLIEnv`（§2.1 の `env` のまま）と `ContainerEnv`（`[inject.env]` を展開したもの）を分けて渡す。
- `upstream` が、`docker run` のプロセスの環境を、`CLIEnv` に `ContainerEnv` を重ねて作り、`ContainerEnv` の名前ごとに `-e NAME` を付ける【実測: 値が渡る。環境にない名前は渡らない】。値は引数に出ない。
- 重ねた名前は docker コマンド自身にも見える。そこで `config` が、`kind = "docker"` の `[inject.env]` で `PATH`、`HOME`、`DOCKER_` で始まる名前を断る（docker コマンドの接続先や設定を、config から変えさせない）。コンテナの `PATH` と `HOME` を設定できない、という利用者に見える制限になる（J3）。
- `docker port`、`docker stop`、`docker rm`、`docker image inspect` は `CLIEnv` だけで動かす。

### 5.3 偽の `docker` コマンド（`internal/testutil/fakedocker`）

- 形: リポジトリに置いた固定の shim（`testdata/bin/docker`。`exec "$FAKE_DOCKER_BIN" fake-docker "$@"` だけの bash）と、テスト用バイナリ自身を `fake-docker` の役で起動し直す Go の実装。`TestMain` で `fakedocker.RunIfChild()` を呼ぶ（`fakeupstream.RunIfChild()` と順番は問わない。第1引数の役の名前が違う）。理由: 引数の検査を bash 3.2 で書くより確かで、偽 upstream を同じプロセスの中で動かせる。shim を固定のファイルにするのは、op のモックと同じ（T2）。
- helper（`_test.go` から使う）: `New(t) *Fake`、`(*Fake).Env(base []string) []string`（PATH の先頭に shim のフォルダ、`FAKE_DOCKER_*` を設定）、`Path()`、`BinDir()`、`SetFail(kinds...)`、`SetCrashAfter(d)`、`SetReadyDelay(d)`、`Calls() [][]string`、`RequireFirstInPath(t, pathList)`、`Resolve(pathList)`。op のモックの helper と同じ形にする。**`BinDir()` と `Path()` は絶対パスを返す**（`opmock` と同じ。相対だと、`RequireFirstInPath` は通るのに `LookPath` と `CleanPath` は無視し、Mac では本物の `docker` に届く）。
- 終了コード: 64 と `docker mock:` で始まる stderr は、モックの使い方の誤り（op のモックと同じ区別）。それ以外は、本物に合わせる（下）。

| コマンド | 動き |
|---|---|
| `docker run ...` | §5 の形の引数だけを受け付ける。`-e NAME=value`、`-d`、`-i`、`-t`、`-p` の loopback 以外、`--rm` なし、`--pull=never` なし、`--name` なし、知らないフラグは 64。受け付けたら、`127.0.0.1:0` で偽 upstream を自分の中で動かし、状態（名前、pid、host の port、コンテナの port）を `FAKE_DOCKER_STATE` のフォルダに書く。SIGTERM で終了コード 0 |
| コンテナの環境 | **`-e` で名前が渡された変数だけ**を、コンテナの環境として読む。偽 upstream の `ExpectedAuthorization` は、`-e FAKE_UPSTREAM_EXPECT_AUTHORIZATION` があるときだけ、その値になる（テストは `[inject.env]` で渡す）。`-e` のない変数は、自分の環境にあっても使わない |
| image の後ろの引数 | 偽 upstream の `Main` と同じ規則で読む。ただし `--listen-host` は要らず、`--port` を付けるなら `-p` のコンテナの port と同じ値。合わなければ、本物の upstream と同じく、起動に失敗して終了コード 2（モックの誤りではない） |
| `docker port <n> <port>/tcp` | `127.0.0.1:<p>` を出す。コンテナがなければ終了コード 1 |
| `docker stop [-t N] <n>` | SIGTERM を送り、N 秒まで終了を待ち、残っていれば SIGKILL。名前を出して終了コード 0。なければ 1 |
| `docker rm -f <n>` | SIGKILL して状態を消す。**なくても終了コード 0 で、何も出さない**【レビューの実測: 本物は、いない名前でも、`stop` の直後でも 0】。`daemon_down` と `rm_fails` では、何もせずに 1 |
| `docker image inspect <image>` | 終了コード 0。`image_missing` と `daemon_down` では 1 |

- 失敗の再現（`FAKE_DOCKER_FAIL`）: `daemon_down`（全コマンドが終了コード 1。`run` も 1【レビューの実測】）、`image_missing`（`run` が 125、`image inspect` が 1）、`exit_early`（ready の前に終了コード 1）、`crash_after=<duration>`（運転中に終了コード 1）、`stop_fails`（`stop` が何もせずに終了コード 1。`rm -f` に進む経路）、`rm_fails`（`rm -f` が何もせずに終了コード 1。起動には成功した後で、後始末だけを失敗させる。`rm -f` の終了コードを見ない実装を、テストで見つけるため）、`port_wildcard`（`port` が `0.0.0.0:<p>` を出す）、`port_multiline`（`port` が `0.0.0.0:<p>` と `[::]:<p>` の2行を出す）。`FAKE_DOCKER_READY_DELAY` で ready を遅らせる（その間も `docker port` は成功し、接続は受け付けない。§9.3 の E）。`FAKE_DOCKER_FAIL` には、カンマで区切って複数を書ける（`rm_fails,crash_after=200ms`、`rm_fails,exit_early` など。後始末の失敗は、ほかの失敗と重ねて試す）。`FAKE_DOCKER_FAIL` は `CLIEnv` で渡るので、起動の後で切り替えることはできない。
- 寿命の上限: `docker run` は、`FAKE_DOCKER_MAX_LIFETIME`（既定 `10m`、`0` で無効）が過ぎると終了コード 3 で終わる（偽 upstream と同じ。失敗したテストがプロセスを残さないため）。
- 呼び出しの記録: 1回1行、引数をタブ区切り（op のモックと同じ書式）。`run` では、`-e` の名前ごとに、環境にあったかどうかも書く。値は書かない。
- この Mac には本物の `docker` があるので、テストは実行の前に `RequireFirstInPath` で解決先を確かめる。

## 6. hub の HTTP

### 6.1 endpoint

unix socket で受ける。**`http.ServeMux` は使わず**、`r.URL.Path` の完全一致で分ける（ServeMux は `//mcp` などを直して redirect する）。query は捨てる。

| リクエスト | 動作 |
|---|---|
| `GET /_relay/health` | `Health` の JSON。200 と `"status":"ok"`。停止の途中は 503 と `"stopping"`、upstream が終わった後は 503 と `"upstream_exited"`。listen しているなら、secret は解決済みで upstream は ready |
| `POST`、`GET`、`DELETE` の `/mcp` | upstream の `UpstreamPath` へ転送する。転送先のパスはリクエストから作らない |
| `/mcp` へのほかのメソッド、`/_relay/health` への `GET` 以外 | 405（hub が返す） |
| ほかのパス（`/mcp/`、`//mcp`、`/x/all`、`/readonly`、`/mcp/x/actions`、`/mcp/../x/all`） | 404（hub が返す）【実測】 |
| `/mcp?toolsets=all`、`/%6dcp` | `/mcp` として転送する。query は upstream に届かない【実測】 |

**パスの制限は必須（J5）。** 本物の image は、`X-MCP-Tools: issue_read` を付けていても、`/x/actions` で 5 tool（`actions_run_trigger` を含む）、`/x/repos` で 20 tool（`push_files`、`delete_file` を含む）、`/x/all` で 94 tool（`merge_pull_request` を含む）を返す【レビューの実測。`--network none`、`github_pat_` のダミー、`tools/list` だけ】。任意のパスを通すと、allowlist が無効になる。

### 6.2 ヘッダの規則（クライアント → upstream）と、実装の形

実装は `httputil.ReverseProxy`。**`Rewrite` を使い、`Director` を使わない。** `Director` で注入したヘッダは、その後の hop-by-hop の削除で消される。クライアントが `Connection: X-MCP-Tools` を付けると、`Authorization` は届いたまま `X-MCP-Tools` だけが消え、200 が返る（本物なら、絞り込みなしの既定の tool になる）【レビューの実測】。`Rewrite` は hop-by-hop の削除の後に呼ばれるので、注入したヘッダは残る【実測】。

`Rewrite` の中で、この順に行う。

1. `pr.SetURL(Upstream)`。`pr.Out.URL` の `Path` を `UpstreamPath` に、`RawPath` と `RawQuery` を空にする。`Host` は `127.0.0.1:<port>` になる【実測】。`pr.Out.Trailer` を nil にする（trailer の値は proxy ごしでは届かないが、名前の宣言は届く【レビューの実測】。allowlist の趣旨に揃える）。
2. `pr.Out.Header` から、次のもの**以外をすべて消す**: `Content-Type`、`Accept`、`Last-Event-ID`、`Mcp-` で始まるもの（大文字小文字を無視。`Mcp-Session-Id`、`MCP-Protocol-Version`、2026-07-28 の `Mcp-Method` など）。これで、`Authorization`、`X-MCP-*`、`Cookie`、`Accept-Encoding`、`User-Agent` に加えて、`ReverseProxy` が付け直す `Connection: Upgrade`、`Upgrade`、`Te` も届かない【実測】。
3. `Accept` がなければ `application/json, text/event-stream` を付ける（ないと upstream は 400）。あればそのまま。`User-Agent` を `mcp-repo-relay/<version>` にする。
4. 最後に `Inject(pr.Out.Header)` を呼ぶ。注入は `Set`（上書き、値は1つ）。2 と名前が重ならないことは、config の予約名で保証する。

そのほか:

- クライアントのリクエストに `Content-Encoding` があれば、転送せずに 415 で断る（2 で黙って落とすと、圧縮された本文が、そのままの本文として upstream に届く）。
- 応答は、ステータス、ヘッダ、本文をそのまま返す。ただし `X-Relay-Error` は upstream の応答から消す（`ModifyResponse`）。
- `FlushInterval: -1`。専用の `http.Transport`（`Proxy: nil`、`DisableCompression: true`、応答ヘッダの timeout なし）。SSE は、最初の event が、2つ目を upstream が書く前にクライアントに届く【実測】。クライアントが切れると、upstream へのリクエストも取り消される【実測】。
- `http.Server` は `ReadHeaderTimeout`（10s）だけを設定する。本文の上限は hub では設けない（upstream が 5 MiB で断る）。
- `http.Server` と `ReverseProxy` の `ErrorLog` は、`ServerOptions.Logger` へ向ける（`slog.NewLogLogger`）。既定の標準 `log`（stderr）には出さない。
- リクエストごとのログ（debug）: メソッド、hub 側のパス、ステータス、時間、`X-Relay-Error` の code。**ヘッダの値、query、本文は出さない**（README §7）。

**本文は読まない。** JSON-RPC の解釈（D14 の `server/discover` を含む）は hub に入れない。`Mcp-` で始まるヘッダを通すので、M2 で「relay が 2026-07-28 のヘッダを作る」と決まっても、hub は変えずに済む。

### 6.3 hub が返すエラーと、止まり方

hub が自分で返す応答には、`X-Relay-Error: <code>` と、JSON の本文（`{"error":{"code":"...","message":"..."}}`）を付ける。M2 の relay は、このヘッダで upstream の応答と区別する。ヘッダ名は、通す対象の `Mcp-` の外に置く。upstream 自身の 4xx と 5xx は、印を付けずにそのまま返す。

| 状況 | ステータス | code |
|---|---|---|
| パスが違う / メソッドが違う | 404 / 405 | `not_found` / `method_not_allowed` |
| `Content-Encoding` がある | 415 | `unsupported_content_encoding` |
| upstream に接続できない、応答ヘッダの前に切れた | 502【実測: `ErrorHandler` が呼ばれる】 | `upstream_unreachable` |
| `Drain` の後 | 503 | `shutting_down` |
| `UpstreamDone` が閉じた後 | 503 | `upstream_exited` |

応答の途中で upstream が切れたら、ストリームを閉じる（ヘッダは送信済み）。

**upstream が終わった後は、dial しない。** 空いた port を別のプロセスが取ると、注入したヘッダがそこへ届くため。`Server` は `UpstreamDone` を2か所で見る: handler の入口（閉じていれば 503）と、`Transport` の `DialContext`（閉じていれば dial せずにエラー。入口の確認と dial の間を塞ぐ）【実測: 閉じた後のリクエストは 503 で、dial は 0 回】。docker でも同じ（コンテナが終わると、port が空く）。

- この 503 は入口の確認によるもの。`DialContext` の確認が止めるのは新しい接続だけで、keep-alive で残っている接続は通る【レビューの実測】（残っている接続の相手は、upstream が生きていた間に dial した相手なので、token が別のプロセスへ渡る経路にはならない）。そのため、**テストは2つの確認を別々に試す**（入口の確認を通った後で `UpstreamDone` を閉じる経路を作り、`DialContext` が断ることを見る）。
- `UpstreamDone` が閉じたら、`Transport.CloseIdleConnections()` を呼んで、残っている接続も片づける。

`Server` の3つの操作:

| 操作 | 意味 |
|---|---|
| `Drain(ctx)` | 「停止中」の印を立てる。以後の `/mcp` は 503 `shutting_down`、health は 503 `"stopping"`。応答中の `/mcp` が終わるのを `ctx` まで待ち、残っていれば、その upstream へのリクエストを取り消す。**戻ったときには、転送中のリクエストはない** |
| `Shutdown(ctx)` | listener を閉じ、接続が終わるのを `ctx` まで待ち、残りを閉じる。`Serve` は nil で戻る |
| `Activity()` | upstream へ転送した `/mcp` のリクエストごとに時刻を記録し、handler が戻るまで（SSE が閉じるまで）を応答中として数える。health と、hub が自分で断ったリクエスト（404、405、415、503）は数えない |

`hub.Run` の止め方（どちらも、この順番を守る。逆だと、止めた直後の port に転送しうる）:

| きっかけ | 順番 | 戻り値 |
|---|---|---|
| `ctx` の取り消し | `Drain`（5s）→ `Upstream.Stop`（`StopGrace` + 10s）→ `Shutdown`（2s）→ `Redactor.Writer` を `Close` → socket を消す | nil（後始末に失敗したら、下の `PhaseCleanup`） |
| upstream が自分で終わった（`Done`） | （`Server` は、もう転送していない）→ **`Upstream.Stop`（`StopGrace` + 10s。残りがないことを確かめる。§2.4）** → `Shutdown`（2s）→ `Close` → socket を消す | `*Error`（`PhaseRuntime`、`Err` は `*upstream.ExitError`。後始末に失敗したら、下の `PhaseCleanup`） |

- **どちらの経路でも `Upstream.Stop` を呼ぶ。** docker では、`docker run` の CLI だけが死ぬと、コンテナが port を公開したまま残る。hub は `PhaseRuntime` で終わり、次の hub は別の名前のコンテナを作るので、ここで消さないと M3 まで誰も消さない。
- **後始末に失敗したら、hub は 0 以外で終わり、ログに残す（ユーザーの決定、2026-11-28。D30）。** `Upstream.Stop` がエラーを返したとき（残りがないことを確かめられなかった）と、起動の失敗のエラーが `upstream.ErrLeftBehind` を包んでいるときが当たる。
  - `Run` は、残りの手順（`Shutdown`、`Close`、socket を消す）を最後まで進めてから、`*Error`（**`PhaseCleanup`**）を返す。`Err` は、元の原因（あれば。`*upstream.ExitError` や起動の失敗）と後始末のエラーを `errors.Join` したもの。
  - **`PhaseCleanup` は、ほかの結果より優先する。** 取り消しの経路でも nil にせず、`Done` の経路でも `PhaseRuntime` にせず、起動の失敗でも `PhaseUpstream` や `PhaseListen` にしない。終了コードは 4（§7）。
  - ログ（error）には、何が残っているかもしれないかを出す: docker はコンテナ名（`docker rm -f <name>` で消せる、と分かる形）、exec は pid。どちらも、`upstream` が返すエラーの文言に入っている（§2.4）ので、`Run` はそのエラーをログに出せば足りる。secret は含まれない。
  - 理由: fail-loud。コンテナが port を公開したまま残ったかもしれないのに、終了コード 0 で静かに終わると、利用者も M2 の relay も気づけない。
- **`ctx` の取り消しを優先する。** `ctx.Done()` と `Done()` の両方が見えたら、取り消しとして扱う（停止の途中で upstream が先に終わっても、`PhaseRuntime` にしない）。
- **upstream が終わっても、hub は起動し直さない**（J6）。次の relay が新しい hub を起動する（README §6.3）。

### 6.4 `ListenUnix`

- パスが長すぎれば `ErrSocketPathTooLong`（上限は、Linux が 107 バイト【実測】、macOS が 103 バイト【推測: 未実測】。OS ごとの定数で持つ）。既にあれば（`Lstat` が成功すれば）`ErrSocketExists`。消さない（stale の掃除は M2）。
- **親フォルダが、自分の所有で、mode の group と other のビットがすべて 0 でなければ `ErrSocketDirNotPrivate`。** `net.Listen("unix")` の直後の socket は umask どおりの mode（022 で 0755【実測】、002 で 0775【レビューの実測】）で、`Chmod(0600)` までの間、ほかのユーザーから接続できうる。親フォルダが自分だけのものなら、その間も届かない。README §7 は state dir を 0700 としているので、M2 の形と合う。umask を一時的に変える方法は取らない（並列のテストが作るファイルの mode を巻き込む）。
- 親フォルダがないときは、3つの sentinel ではなく、`os` のエラーを包んで返す（`errors.Is(err, fs.ErrNotExist)` が真）。
- bind の後に `Chmod(0600)`。返した listener の `Close` は、socket のファイルを消す。
- `CheckSocketPath` は、上の3つの検査だけを行う（`hub.Run` が、secret の解決より前に呼ぶ）。`ListenUnix` も同じ検査をもう一度行う。
- テストは、`t.TempDir()` の下に 0700 のフォルダを1つ作って、その中に置く（`t.TempDir()` が返すフォルダは 0755【レビューの実測】）。

## 7. `hub.Run` の組み立て

順番。1〜3 は何も実行しない。4 だけが、secret の解決より前に実行するコマンドになる。

| # | やること | 失敗の Phase |
|---|---|---|
| 1 | `env, removed = procenv.CleanPath(RunOptions.Env)`（以後は、この `env` だけを使う。`removed` が空でなければ、ログに1行。§2.1）。`config.Load`。`Name` の既定値と形の検査 | Config |
| 2 | `Resolver.Check`（参照の形、`env:` の有無）。`procenv.LookPath` で `op`（`op://` があるとき）、`docker` か `command` を解決。`hub.CheckSocketPath`（長さ、既にあるか、親フォルダ） | Config / Precondition。**ここまでの問題は、すべて集めて1回で返す**（`Err` は `errors.Join`。Phase は、Config の問題が1つでもあれば Config、なければ Precondition） |
| 3 | docker のとき、コンテナ名と label を作る | - |
| 4 | docker のとき、`upstream.CheckDockerImage`（J4） | Precondition |
| 5 | `Resolver.Resolve`（`SecretTimeout`） | Secrets（`Unavailable` は Precondition） |
| 6 | `Redactor` を作る。`${port}` の値を決める（exec は `PickLoopbackPort`、docker は `upstream.port`）。ヘッダ、環境変数、引数を展開する。展開後のヘッダの値を検査する | Secrets（`PickLoopbackPort` の失敗は Upstream） |
| 7 | `StartExec` か `StartDocker`（`ctx` は `Run` のもの。§2.4 のとおり、起動だけを区切る） | Upstream |
| 8 | `NewServer`（`UpstreamDone` に `Done()`）、`ListenUnix` | Listen（upstream を止めてから戻る） |
| 9 | `Serve` を始め、`OnReady` を呼ぶ。`ctx` と `Done()` を待つ | §6.3 |

- 起動の途中（4〜8）で `ctx` が取り消されたら、作ったものを止めて nil で戻る（後始末に失敗したら `PhaseCleanup`）。
- 4 の時点の `DockerSpec` は、`DockerPath`、`CLIEnv`、`Image`、`Name`、`Labels` だけが入っている（`Args` と `ContainerEnv` は 6 で入る）。`CheckDockerImage` が使うのは、最初の3つだけ。
- 4 が失敗したときの案内文（「image が手元にないか、Docker が動いていない。`docker pull <image>` を実行する」の英語）を持つのは `hub.Run`（H）。`upstream` は `*StartError`（`StagePreflight`）を返すだけ。
- 子の出力を slog に流す writer と、そのレベルは G に任せる（`Redactor.Writer` の先に置く）。CLI のログの形（text か JSON か）は I に任せる。**CLI の既定のレベルは、warn と error が stderr に出るもの（info か warn）にする**（除いた PATH の1行は warn、後始末の失敗は error。既定で出ないと、U1 と U2 の「ログに残す」が成り立たない）。
- 7 と 8 で、起動の失敗のエラーが `upstream.ErrLeftBehind` を包んでいるか、`Listen` の失敗の後の `Stop` がエラーを返したら、`PhaseCleanup` で返す（§6.3）。
- 終了コード（CLI）。3 と 4 は README §8 への追加:

| 終了コード | Phase | 意味 |
|---|---|---|
| 0 | （`Run` が nil） | 取り消しで止まり、後始末も済んだ |
| 1 | `Config`、`Precondition` | 設定や前提の誤り。何も起動していない（docker では `image inspect` だけ実行している） |
| 2 | `Secrets`、`Upstream`、`Listen` | 起動の失敗 |
| 3 | `Runtime` | 運転中に upstream が終わった。後始末は済んだ |
| 4 | `Cleanup` | **upstream の後始末に失敗した。プロセスかコンテナが残っているかもしれない** |

- **4 にした理由:** (1) 既存の割り当て（1、2、3）は「なぜ止まったか」を表す。後始末の失敗は「止まった後に、何かが残っているかもしれない」という別の種類の事実で、利用者が次にすること（残りを確かめて消す）も違うので、同じ番号に混ぜない。(2) 0〜3 の意味は変えずに、番号を1つ足すだけで済む（3 の次の空き番号）。(3) 元の原因が何であっても 4 を優先するのは、手で片づける必要があるのが、この場合だけだから。元の原因は、ログと `Err`（`errors.Join`）に残る。M2 の relay と M3 の `stop` は、4 を「残りを探して消す」きっかけに使える。
- **採らなかった案:** 4 にするのを、後始末の失敗がなければ 0 になる場合（取り消しによる停止）だけに限り、起動の失敗（2）と運転中の終了（3）は、後始末に失敗しても番号を変えずに、ログにだけ残す。ユーザーの決定の文言（停止の途中の後始末）には、こちらのほうが近い。採らなかったのは、2 や 3 で終わったときに「残っているかもしれない」ことが終了コードから分からなくなるため。2 と 3 の意味そのもの（後始末が済んでいる場合の番号）は、どちらの案でも変わらない。こちらに変える場合に直すのは、§6.3 の「優先する」の1行と、この表の注記、§8 の H のテストの期待値（`rm_fails,crash_after` が `PhaseRuntime` になる）だけで、宣言は変わらない。
- CLI（J1）: `mcp-repo-relay hub --config <file> --socket <path> [--name <n>]`。`cmd/mcp-repo-relay/main.go` が `signal.NotifyContext`（SIGINT、SIGTERM）で `ctx` を作り、`cli.Run` に渡す（`cli.Run` の引数に `ctx` が増える）。

## 8. テストの計画

| package | 確かめること | 代役 |
|---|---|---|
| `procenv` | §2.3 の各行（`CleanPath` の `removed` の中身と順番、絶対パスの `name` は PATH がなくても通ること、を含む） | op のモック（実行しない） |
| `config` | 正しい例、既定値、§3.1 の検証の各行、placeholder、壊れた入力で値が出ないこと | なし（`testdata/*.toml`） |
| `secret` | 正常、遅延、4種の失敗、期限切れで `op` が kill されること、呼び出しの回数と順番（`env` が先）、`Check` が全件を返すこと、`Env` が nil でも親の環境が渡らないこと、§4.2 の B の行 | op のモック（`m.Path()` を `OpProvider.Path` に渡す。名前で実行しない） |
| `upstream`（exec） | ready、`Stop`（graceful と強制、2回呼ぶ、別の goroutine から）、運転中の終了（`Done` と `Err`。終了コード 0 でも `*ExitError`）、ready の前の終了、ready の時間切れ、`ctx` の取り消し（起動中は止まる、起動後は止まらない）、どの失敗でもプロセスが残らないこと、子が終わっても孫が出力を持ち続けるときに `WaitDelay` で `Done` が閉じ、`Err()` が子の終了コードの `*ExitError` であること、`Done` の後の `Stop` が group の残り（その孫）を片づけること、`Done` の後に `Output` へ書かないこと、渡した環境だけが届くこと、redirect をたどらないこと | 偽 upstream（別プロセス）。偽 upstream にない動き（環境を返す、redirect を返す、孫プロセスを残す）は、C が `main_test.go` に自前の子の役を足す（偽 upstream は変えない） |
| `upstream`（docker） | 引数の形、`-e` が名前だけであること、`CLIEnv` と `ContainerEnv` の重ね方、port の取得（複数行と `0.0.0.0` は失敗）、停止の手順（どの経路でも最後に `rm -f`。`stop` が失敗しても進む）、`Done` の後の `Stop` も `rm -f` を呼ぶこと（`crash_after` の後で `Stop` を呼び、`Calls()` の最後が `rm -f <name>` であることを見る。偽では、コンテナが `docker run` のプロセスそのものなので、「CLI だけが終わってコンテナが残る」場面は作れない）、**`rm_fails` で、`Stop` のエラーと、起動の失敗（`rm_fails,exit_early`）のエラーが `ErrLeftBehind` を包むこと**、image なし、daemon なし、失敗でコンテナが残らないこと | 偽の `docker` |
| `hub`（Server） | §6.1 の表、§6.2 の 1〜4、`Connection: X-MCP-Tools` と `Connection: X-MCP-Tools, Authorization` で注入が残ること、`Connection: Upgrade` と `Upgrade` が届かないこと、§6.3 の表、`UpstreamDone` の後に dial しないこと（入口と `DialContext` を別々に）、`Drain` の後に転送中がないこと、SSE を溜めないこと、`Activity()`、§6.4 | 偽 upstream（プロセスの中）。SSE と dial の数は、テストの中の handler と listener で数える。**SSE のテスト:** handler が1つ目の event を流して flush し、テストが hub ごしにそれを読み終えたという合図を待ってから、2つ目を流す（溜めていれば、1つ目が届かずに止まる。時間に頼らない） |
| `hub`（Run）= **完了条件** | 下 | op のモック、偽 upstream（exec）、偽の `docker` |
| `cli` | `hub` サブコマンドの引数と、Phase から終了コードへの対応（§7 の表の 0〜4 の全部。`errors.Join` に包まれた `*hub.Error` でも取り出せること） | なし |

**完了条件のテスト（`internal/hub`）:** `t.TempDir()` に TOML を書き、`hub.Run` をテストのプロセスの中で動かす（`RunOptions.Env` は必要なものだけ）。unix socket ごしに、MCP Go SDK の client（`_test.go` だけ）で `initialize` → `tools/list` → `tools/call echo_headers` を送り、次を確かめる。exec（G）と docker（H）の両方で行う。この流れが proxy ごしに通ることは、レビューが縮小版で確かめている【レビューの実測】。

- `authorization.matches_expected` が true、`X-Mcp-Tools` が config の値、`host` が `127.0.0.1:<port>`。
- クライアントが付けた `Authorization` と `X-MCP-Toolsets` が、upstream に届いていない。
- `op read` の呼び出しが1回。ログとエラーの全文に、ダミーの token がない。
- `ctx` を取り消すと、upstream のプロセスが終わってから `Run` が nil で戻り、socket が消えている。
- upstream が自分で終わると、`Run` が `PhaseRuntime` で戻り、socket が消え、プロセス（コンテナ）が残っていない。終わらせ方: `Run` は pid を公開しないので、exec は `[inject.env]` で `FAKE_UPSTREAM_MAX_LIFETIME` を短くする（偽 upstream が終了コード 3 で自分から終わる）。docker は `crash_after`。health の 503（`upstream_exited`）は、ここでは見ない（`Run` は `Done` を見ると `Stop`、`Shutdown` と進むので、503 が返る時間の長さが決まらない。D のテストが、`UpstreamDone` を手で閉じて見る）。
- **後始末の失敗（H。docker と `rm_fails`）:** `ctx` を取り消すと、`Run` が nil ではなく `PhaseCleanup` で戻る。`rm_fails,crash_after=<duration>` では、`PhaseRuntime` ではなく `PhaseCleanup` で戻り、`Err` から `*upstream.ExitError` も取り出せる（`errors.As`）。どちらも、socket は消えていて、ログにコンテナ名を含む error の行がある。exec では、後始末の失敗を作る手段がない（SIGKILL は失敗しない）ので、G はこのテストを持たない。
- **PATH のログ（G）:** `RunOptions.Env` の PATH に空の要素と相対の要素を入れると、ログに warn の行が1つ出て、除いた要素が並んでいる。入れなければ、その行は出ない。exec の子に届いた PATH に、その要素がない（子の環境を返す、自前の子の役で見る）。
- `env:` の未設定と、`op` が PATH にない場合は、`op` の呼び出しが 0 回のまま `PhasePrecondition` で戻る。

制約の守り方（別プロセスは、テスト用バイナリの起動し直しと固定のスクリプトだけで、`go` を呼ばない）:

- `op` と `docker` の解決先: 名前での解決が起きるのは `procenv` だけなので、`hub.Run` のテストは、実行の前に `RunOptions.Env` の PATH を `opmock` と `fakedocker` の `RequireFirstInPath` に渡す。「`op` が見つからない」テストは、PATH を空のフォルダだけにして、`opmock.Resolve` の `ok` が false であることを確かめてから実行する（M1 は PATH を補わないので、これで本物に届かない。M3 で補完を入れるときに、差し替えの口を足す）。
- ダミーの token は `github_pat_dummy` で始める。socket は `t.TempDir()` の下の 0700 のフォルダに置く。この Mac の `$TMPDIR` は 49 文字【実測】で、`t.TempDir()` はその下に `<テスト名><乱数>/001/` を足す。macOS の上限に収まるように、socket を使うテストは名前を短くし、フォルダは `s`、socket は `h.sock` にする。helper が長さを見て、超えていたら理由つきで失敗させる。

代役に足すもの: 偽の `docker`（§5.3）だけ。op のモックは変えない（`op read` に決まったので、足すものがない。J2）。偽 upstream も変えない（SSE を小出しにする tool は、テストの中の handler で足りるので M1 では作らない）。

## 9. 実装の分け方

### 9.1 PR の一覧

| PR | ブランチ | 触るファイル | 依存 | テストの置き場所 | 完了条件 |
|---|---|---|---|---|---|
| P | `m1-procenv` | `internal/procenv/`（新規: `doc.go`、`procenv.go`） | - | `internal/procenv/procenv_test.go` | §2.2 の宣言どおり。§2.3 の各行がテストにある |
| A | `m1-config` | `internal/config/`、`go.mod`、`go.sum` | - | `internal/config/*_test.go`、`internal/config/testdata/` | §3 の検証の各行と、§4.2 の A の行 |
| B | `m1-secret` | `internal/secret/` | - | `internal/secret/*_test.go` | §4 の表と、§4.2 の B の行 |
| C | `m1-upstream-exec` | `internal/upstream/`（`doc.go`、`upstream.go`（`Upstream`、`Options`、`Env`、エラーの型、ready の確認、`PickLoopbackPort`）、`exec.go`、`main_test.go`（`fakeupstream.RunIfChild` と、自前の子の役）） | - | `internal/upstream/exec_test.go`、`upstream_test.go` | §2.4 と、§8 の exec の行 |
| D | `m1-hub-server` | `internal/hub/`（`doc.go`、`server.go`、`socket.go`） | - | `internal/hub/server_test.go`、`socket_test.go`（helper の `testSocketPath` もここ） | §6 と、§8 の Server の行 |
| E | `m1-fakedocker` | `internal/testutil/fakedocker/`（新規）、`docs/test-doubles.md`（冒頭の表に1行と、末尾に新しい節） | - | `internal/testutil/fakedocker/fakedocker_test.go` | §5.3 の表の各行 |
| F | `m1-upstream-docker` | `internal/upstream/`（`docker.go`: `DockerSpec`、`StartDocker`、`CheckDockerImage`。`main_test.go` に `fakedocker.RunIfChild` を足す） | C、E | `internal/upstream/docker_test.go` | §2.4、§5、§5.2 と、§8 の docker の行 |
| G | `m1-hub-run` | `internal/hub/`（`run.go`、`main_test.go`（`fakeupstream.RunIfChild`）） | P、A、B、C、D | `internal/hub/run_test.go` | §7 の順番。**exec で M1 の完了条件のテストが通る。** `kind = "docker"` は、H が入るまで `PhaseUpstream` と `errors.ErrUnsupported` を返す。PATH のログ（§8）。`PhaseCleanup` への振り分け（§6.3）を実装する（テストは H） |
| K | `m1-readme` | `README.md`、`docs/manual-test.md`、`docs/test-doubles.md` の §5 | E（同じファイルを触る）。コードには依存しない | - | §10.2 の全部。CLAUDE.md の変更の案は、PR の本文に書く |
| H | `m1-hub-run-docker` | `internal/hub/`（`run_docker.go`、`run.go` の分岐、`main_test.go` に `fakedocker.RunIfChild` を足す）、`README.md`（冒頭の Status と §12 の、M1 の状態だけ） | F、G、K | `internal/hub/run_docker_test.go` | docker でも完了条件のテストが通る。§7 の 3 と 4。後始末の失敗が `PhaseCleanup` になること（§8。`rm_fails`） |
| I | `m1-hub-cli` | `internal/cli/`、`cmd/mcp-repo-relay/main.go` | G | `internal/cli/cli_test.go` | §7 の CLI と終了コード（0〜4）。`scripts/build-darwin.sh` のバイナリで、偽 upstream を相手に手で動かして確かめる |

- **第1波（6本を並行）:** P、A、B、C、D、E。触るファイルが重ならない。
- **第2波（3本を並行）:** F、G、K。契約のずれは G で初めて出るので、G は第1波の merge の直後に始める。
- **第3波（2本を並行）:** H、I。
- `go.mod` と `go.sum` を触るのは A だけ（MCP Go SDK は、すでに直接の依存）。`.golangci.yml` と CI の workflow は、どの PR も触らない。README を触るのは K と H だけ。`TestMain`（`main_test.go`）と `doc.go` は、表に書いた PR が作り、後の PR が書き足す。
- **README への反映は、hub の組み立て（G）から外して、K にした。** 文書だけで、G のコードと触るファイルが重ならず、G のレビューが組み立てに集中できる。決定は出そろっているので、コードを待たずに書ける。
- **`procenv`（P）は、単独の PR のままにする。** B か D に同梱すればレビューが1回減るが、(1) PATH の解決は、本物の `op` に届くかどうかを左右する箇所（D20）で、規則（§2.3）だけを見るレビューにしたい。(2) B と D は第1波の中でレビューが重い2本で、同梱すると、関係のない指摘で `procenv` の merge が遅れ、G が始められない。(3) 宣言は3つで、依頼もレビューも短く済む。

### 9.2 どの PR にも共通の決まり

- **PR #6（このメモ）を main に入れてから依頼する。** 実装の PR は、このメモを触らない。§2 の契約や、ここに書いた決まりを変えたくなったら、実装の前に報告する（メモは作者が直す）。
- エラーの文言: 英語。小文字で始め、末尾に句点を付けない。値（secret、config の値、子の出力）を入れない。package 名の接頭辞は付けない（包む側が文脈を足す。CLI が先頭に `mcp-repo-relay: ` を付ける）。
- 公開する名前には、doc comment を書く（§2.2 の宣言のままでは、リポジトリの lint で doc comment の指摘が出る【レビューの実測】）。
- `scripts/dev.sh check` を通す。A と K 以外は `scripts/test-darwin.sh` も通す。作者とは別のワーカーがレビューする。
- 下の「任せる」は、担当者が決めてよい点。決めた内容は、PR の本文に1行ずつ書く。

### 9.3 PR ごとの決まりと、任せる点

**P（`m1-procenv`）**
- 決まり: §2.3 の全部（空の `name`、PATH がない場合と空の場合の扱い、`CleanPath` の `removed`、要素がすべて除かれたときに `PATH=` が残ること）。ログは出さない（`removed` を返すだけ。出すのは `hub.Run`）。
- 任せる: 内部の構成。

**A（`m1-config`）**
- 決まり:
  - fixture は §3 の種類の一覧。
  - duration の書式は Go の `time.ParseDuration`（`"30s"`、`"30m"`）。
  - `Problems` の並び: 構文エラーは、その1件だけ。それ以外は、`Key` のバイト順、同じ `Key` の中は `Message` のバイト順。
  - `Error()` は、1行に1件。`<source>: <key>: <message>`（構文エラーは `<source>:<line>: invalid TOML syntax`、行が分からなければ `<source>: invalid TOML syntax`）を改行でつなぐ。
  - `Headers` の「名前順」は、`http.CanonicalHeaderKey` に通した名前のバイト順（`Name` は書かれたとおりのまま）。`Env` は名前のバイト順。
- 任せる: 個々の `Message` の文言（§9.2 の方針の中で）、`Template` の内部の形、`testdata` の構成。

**B（`m1-secret`）**
- 決まり:
  - 期限切れと取り消しの signal は、`op` の process group に送る（SIGTERM、`KillGrace` の後の SIGKILL とも）。
  - `EnvProvider` は、同じ名前が複数あれば最後のものを使う（`procenv.Get` と同じ。B は `procenv` を import しないので、自分で書く）。
  - `Redactor` と `Value` のゼロ値は、§2.2 のコメントのとおり（行の中の一致、改行を含む値は行に分ける、8 バイト未満は対象外、同時の `Write`、ゼロ値の `Reveal()` は `""`）。
- 任せる: `Detail` の整形の細部、`Kind.String()` の文言、stdout の上限超えの見つけ方、64 KiB を超える行を置き換える文言。

**C（`m1-upstream-exec`）**
- 決まり:
  - `Options` や spec が不正なとき（`ReadyPath` が空、`ReadyTimeout` が 0 以下、`Port` が 0、`Path` が絶対パスでない）は、何も起動せずに `*StartError`（`StageSpawn`）を返す。
  - `ExitError.Signal` は、`syscall.Signal` の `String()` の値（`syscall.SIGKILL.String()` など。テストも、この式と比べる）。
  - `Output` の書き方、`cmd.WaitDelay` と、そのときの `Err()`、`Done` の後の `Stop`、`ErrLeftBehind` は、§2.4。`ErrLeftBehind` の宣言は `upstream.go` に置く（F も使う）。`ErrLeftBehind` を包むエラーの文言に、pid を入れる。
  - 偽 upstream にない動きのテスト（環境を返す、redirect を返す、出力を持ったままの孫を残す）は、`main_test.go` に自前の子の役を足して行う（§8）。偽 upstream は変えない。
- 任せる: ready の確認の実装、group に残りがないことの確かめ方、`WaitDelay` の値（F が同じ値を使えるように、package の中の定数にする）、ログの項目（§2.4 の「出してよいもの」の中で）。

**D（`m1-hub-server`）**
- 決まり:
  - §6 の全部（`pr.Out.Trailer = nil`、health への `GET` 以外は 405、`ErrorLog` の行き先、`Activity()` が数えるもの、親フォルダがないときのエラー、`CloseIdleConnections`）。
  - テストは `package hub`（内部のテスト）に置く。G と H が同じ helper を使えるようにするため。
  - socket のテスト用の helper は `testSocketPath(t testing.TB) string`（`socket_test.go`）。`t.TempDir()` の下に 0700 のフォルダ `s` を作り、`<フォルダ>/h.sock` を返す。OS の上限を超えていたら、理由つきでテストを失敗させる。
  - `UpstreamDone` の2つの確認は、別々に試す（§6.3）。SSE のテストのやり方は §8。
- 任せる: `Drain` の実装（応答中の数え方と、取り消し方）、エラーの本文の `message` の文言、ログのレベル。

**E（`m1-fakedocker`）**
- 決まり:
  - **`docs/test-doubles.md` の新しい節は、末尾に §6 として足す。既存の節の番号を変えない**（CLAUDE.md と README が「§1.1」「§2.3」「§3」を指している）。冒頭の表に1行足し、「偽の `docker` コマンドは、ここにはない」の1文を直す。§5 は触らない（K が直す）。
  - 偽 upstream は変えない。`fakeupstream.Main` は、自分で listen し、期待する `Authorization` を自分のプロセスの環境から読むので、そのままは使えない。`fakeupstream.NewHandler` を使い、引数の規則は写す。
  - 環境変数の名前: `FAKE_DOCKER_BIN`（shim が起動するテスト用バイナリ）、`FAKE_DOCKER_STATE`、`FAKE_DOCKER_CALL_LOG`、`FAKE_DOCKER_FAIL`、`FAKE_DOCKER_READY_DELAY`、`FAKE_DOCKER_MAX_LIFETIME`。
  - `crash_after` は `FAKE_DOCKER_FAIL=crash_after=<duration>` と書く。helper は、`SetFail(kinds ...FailKind)`（複数を渡すと、カンマでつなぐ。引数なしで解除）と別に `SetCrashAfter(d time.Duration)` を持ち、両方を設定したら1つの `FAKE_DOCKER_FAIL` にまとめる。
  - `rm_fails` と、`BinDir()` / `Path()` が絶対パスを返すことは、§5.3。
  - `FAKE_DOCKER_READY_DELAY` の間: 状態はすぐに書き、`docker port` は成功する。port は bind してあるが、遅延が過ぎるまで接続を受け付けない（ready の `GET` は、1回ごとの期限で失敗する）。F の「ready の時間切れ」のテストが、これに乗る。
- 任せる: 状態のファイルの形式、helper の内部、`docker stop` が待つ間隔。

**F（`m1-upstream-docker`）**
- 決まり:
  - `CheckDockerImage` が使う field（§2.2）。`docker stop -t` の秒（§5）。失敗の後始末で `rm -f` を繰り返すこと（§2.4）。`Stop` は、どの経路でも最後に `rm -f`（§2.4）。
  - `docker run` が ready の前に終わったとき: 終了コード 125 は `StageSpawn`、それ以外は `StageExited`。どちらも `Err` は `*ExitError`。
  - image がないときの案内文は持たない（H が持つ。§7）。
  - `rm -f` の終了コードを必ず見る。やり直しても 0 にならなければ、`Stop` と、起動の失敗のエラーは `ErrLeftBehind` を包み、文言にコンテナ名を入れる（§2.4）。`rm_fails` のテストを置く（§8）。`docker run` の CLI にも、C と同じ `cmd.WaitDelay` を設定する。
- 任せる: `rm -f` が 0 以外のときの待ち方と回数、`docker port` を繰り返す実装。

**G（`m1-hub-run`）、H（`m1-hub-run-docker`）、I（`m1-hub-cli`）、K（`m1-readme`）**
- 決まり: §7 と §8（G、H）。§7 の CLI（I）。§10.2（K）。G と H は README の本文を触らない（H は、M1 の状態の行だけ）。
  - G: `CleanPath` の `removed` のログ（§2.1。メッセージと属性の名前は、書いてあるとおり）。`PhaseCleanup` への振り分けと、そのログ（§6.3）。exec では後始末の失敗を作れないので、このテストは H が持つ。
  - H: 後始末の失敗のテスト（§8。`rm_fails`）。
  - G: `main_test.go` に、自前の子の役（環境を返す exec の upstream）を足してよい（§8 の PATH のテスト。偽 upstream は変えない）。
  - I: Phase から終了コードへの対応は §7 の表（0〜4）。既定のログのレベルは、warn と error が stderr に出るもの（§7）。
- 任せる: 子の出力を slog に流す writer とレベル（G）。CLI のログの形（I。text か JSON か）。README の文面の細部（K。§10.2 の内容の中で）。

## 10. ユーザーが決めた点と、README への反映

### 10.1 決定（2026-11-27）

J1〜J8 は、ユーザーがすべてこのメモの推奨どおりに決めた（経緯は `progress.md`）。README §10 の既存の判断（D1〜D20）を覆すものはない。

| # | 決定 | 理由と、引き換え | 採らなかった案 |
|---|---|---|---|
| J1 | M1 に、最小の `hub` サブコマンド（`mcp-repo-relay hub --config <file> --socket <path> [--name <n>]`、前景で動く）と、シグナルでの停止を入れる | 手で動かして確かめられ、M4 の準備にもなる。M3 の「シグナル処理」のうち、`ctx` につなぐ部分だけを前に出す。引数は M2 で変わりうる（内部用） | `hub.Run` だけにする |
| J2 | secret は、`op read` を参照ごとに呼んで解決する。M4 で承認が複数回出ると分かったら、`op inject` に切り替えられる作りにする | 失敗した参照を、文言を読まずに特定できる。モックが対応済み。切り替えで変わるのは `OpProvider` とモックだけ（`Provider.Resolve` が参照をまとめて受ける） | 最初から `op inject` |
| J3 | config のキーは §3.1 の形。`command`、`${port}`、`ready_path`、`ready_timeout` を足す。未知のキーと、使われない secret はエラー。`docker_args` は入れない。**docker で `[inject.env]` に `PATH`、`HOME`、`DOCKER_` で始まる名前を書くことと、`command` の相対パスは、エラー** | 理由は §3.3。引き換え: コンテナの `PATH` と `HOME` を config から設定できない（守りとしては補助で、config を書ける人は `image` で任意のコードを動かせる）。`./bin/server` の形は書けない（基準のフォルダを決めずに済む。後から足せる） | - |
| J4 | docker の image が手元になければ、失敗させて `docker pull` を案内する（`--pull=never`。自動で pull しない）。**image の有無は、secret の解決より前に `docker image inspect` で確かめる** | pull は時間が読めず、host の起動 timeout に当たる。事前に確かめないと、初めての利用者は 1Password を承認した後に「image がない」で失敗する。事前の確認は、「secret の解決の前は何も実行しない」の唯一の例外（§7 の 4） | 自動で pull する（いまの wrapper と同じ） |
| J5 | hub が受けるリクエストは、ヘッダは許可したものだけを通し（§6.2 の 2）、パスは `/mcp` だけにする。**新しい設計判断 D21 として記録する。** 「中継は中身を解釈しない」は、JSON-RPC の本文についての原則として残す | パスの制限は必須（§6.1 の実測。`/x/all` で allowlist が無効になる）。ヘッダを allowlist にすると、upstream ごとの危ないヘッダを hub が知らずに済む。README §5.2 の「絞り込みは `[inject.headers]` だけで行う」から導かれるので、既存の判断の変更ではない | すべて通し、危ないものだけ落とす |
| J6 | M1 では、運転中に upstream が終わったら、hub も終わる。**M2 で、relay の動きを決めるときに見直す** | fail-loud で、落ち続ける upstream で繰り返しにならない。引き換え: **upstream が落ちるたびに、次の hub の起動で 1Password の承認がもう一度出る。** 開いているセッションは、relay が hub を起動し直さない限り切れる。回数を限った起動し直しは、`Done` と `Err` の形のまま、後から足せる | hub が、secret を持ったまま upstream を起動し直す |
| J7 | exec の upstream に渡す環境変数は、最小限（`PATH`、`HOME`、`TMPDIR`、`USER`、`LANG`）と `[inject.env]` だけ。通す名前を config に並べる方法は、必要になったら足す | hub の環境は、最初に起動した host しだいで変わる。`GITHUB_*` が紛れると tool が黙って減る（調査メモ §3.3）。引き換え: proxy の要る環境では、値を `[inject.env]` に固定で書くことになる | hub の環境を継ぐ |
| J8 | exec の port の取り合いで残る危険（§5.1）は、受け入れて、README §7 に明記する | GitHub のプリセットは docker で、当たらない。exec は、偽 upstream での検証と、docker を使わない upstream のために要る。残る危険は、同じユーザーに限られる unix socket の前提（README §7）より重い: 相手に渡るのは raw の token で、相手は別のユーザーのプロセスでもよい | exec を v1 から外す。exec では secret の注入を断る |

**2026-11-28 の決定**（PR #6 の差分の確認で出た2点。ユーザーが決めた）

| # | 決定 | 理由と、引き換え | メモの箇所 |
|---|---|---|---|
| U1 | hub が起動する子プロセス（`op`、`docker`、exec の upstream）に渡す PATH からも、空の要素と、相対パスのフォルダを除く。除いたときは、hub のログ（stderr）に1行出す（何を除いたかが分かる形。secret は含まれない） | 今いるフォルダの同じ名前のコマンドが、意図せず実行されるのを防ぐ。引き換え: 相対の PATH に頼って自分の道具を探す upstream は、起動した後で、自分の中で失敗する（hub のエラーにはならない）。そのときに、ログの1行で原因を追える | §2.1、§2.3、§7 の 1、§8。D29 |
| U2 | 停止の途中で、upstream の後始末（`docker rm -f`、プロセスの終了待ちなど）に失敗したら、hub は 0 以外で終わり、ログに残す（fail-loud）。**終了コードは 4**（値は、このメモで決めた。理由は §7） | コンテナやプロセスが残ったかもしれないのに、終了コード 0 で静かに終わらない | §2.4（`ErrLeftBehind`）、§6.3、§7、§8。D30 |

### 10.2 README に入れる変更

README への反映は、K の PR（`m1-readme`）が行う。このメモの PR では README を触らない。冒頭の Status と §12 の M1 の状態だけは、M1 の最後になる H の PR で直す。

| README の節 | 書くこと |
|---|---|
| §4.2（hub の責務） | 「unix socket で Streamable HTTP を受け、upstream へ reverse proxy する」に、受けるパスは `/mcp` と `/_relay/health` だけで、クライアントのヘッダは許可したものだけを通すこと（D21）を足す |
| §5.1（MCP host 側） | PATH の箇条書きに足す: hub は、PATH の空の要素と相対の要素を、子プロセスの解決に使わず、子にも渡さない。除いたときは、ログに1行出す（D29）。相対の PATH に頼る upstream は、絶対パスで書く。補完の形を M3 で決める、という記述は変えない |
| §5.2（server 定義） | 例を §3.2 に差し替える。「v1 案。フォーマットは実装時に確定する」を消し、キーの表（§3.1）、予約名、placeholder の表を入れる。箇条書きを直す: exec の port は `${port}` で渡す（「書式は M1 で決める」を消す）。`command` は名前か絶対パス。docker の `[inject.env]` に書けない名前（J3）。未知のキーと使われない secret はエラー。エラーメッセージに値を出さない |
| §5.3（secret の解決） | 「どちらにするかは実装時に決める」を、J2 の決定と、切り替える条件（M4 の `docs/manual-test.md` #12）に置き換える。`env:` の未設定は、`op` の承認より前に検出する |
| §6.2（起動と再利用） | health check は `GET /_relay/health`（200 と `"status":"ok"`。§6.1）。relay の待ち時間は、secret の解決の上限（90s）と `ready_timeout` の合計より長くする（例の 120 秒を直す）。docker の image の有無は、secret の解決より前に確かめる（J4） |
| §6.3（終了） | 運転中に upstream が終わったら、hub は起動し直さずに終わる（J6）。落ちるたびに承認がもう一度出ることと、M2 で見直すことを書く。upstream の後始末に失敗したら、hub は終了コード 4 で終わり、残っているかもしれないもの（コンテナ名、pid）をログに出す（D30） |
| §7（セキュリティ） | 表に行を足す: (1) hub が受けるリクエスト（D21。パスの制限の理由として、`/x/all` で絞り込みが外れた実測を1行）。(2) docker では、環境変数を `-e NAME`（名前だけ）で渡し、値を引数に出さない。(3) exec 方式の port（J8。下の文面）。(4) socket の親フォルダは、自分の所有で、ほかのユーザーから見えないこと（§6.4）。「upstream の port」の行に、upstream が終わった後は転送しないことを足す |
| §8（CLI 案） | `hub` の行を、M1 の形（`mcp-repo-relay hub --config <file> --socket <path> [--name <n>]`。内部用で、M2 で変わりうる）にする。終了コードに、3（運転中に upstream が終わった）と 4（upstream の後始末に失敗した。残っているかもしれない）を足す（§7 の表） |
| §10（設計判断の記録） | 下の D21〜D33 を足す |
| §11（未決事項） | 4: `op` の呼び方は `op read`（J2）。確かめる項目は M4 のまま。8: `docker_args` は入れない、と結論を書く |
| §12（実装計画） | M1: 箇条書きに、最小の `hub` サブコマンドとシグナルでの停止（J1）、image の事前の確認（J4）を足す。M2: 「着手の前に」に、J6 の見直し（upstream が終わったときの relay と hub の動き）、relay の待ち時間、relay が key を計算した config の内容を hub に渡す口、コンテナの key の label を足す。M3: hub が kill -9 されたときに残る upstream（プロセスとコンテナ）の掃除を明記する |
| §14（開発・配布） | 依存に `github.com/BurntSushi/toml` を書く（候補の併記をやめる）。§14.1: 結合の行と制約に、偽の `docker`（`internal/testutil/fakedocker`）と、socket は `t.TempDir()` の下の 0700 のフォルダに置くことを足す |
| §15（申し送り） | 「中継は JSON-RPC の中身を解釈せず…素通しする」に、これは本文についての原則で、hub はパスとヘッダを制限する（D21）、と添える |

§7 に足す、exec 方式の port の行の文面（J8）:

> | exec 方式の port | hub が `127.0.0.1` の空き port を選んで upstream に渡す。選んでから upstream が bind するまでの間に、ほかのプロセスが同じ port を取ると、hub はその相手に、注入するヘッダ（token を含む）を付けて転送しうる。相手は、同じマシンの別のユーザーのプロセスでもよい。hub は、upstream のプロセスが生きていることを ready の条件にし、終わった後は転送しないが、upstream が生きたまま bind に失敗した場合は防げない。docker 方式は、port を Docker が取るので当たらない。token を注入する upstream には、docker 方式を勧める |

§10 に足す設計判断（文面は K の PR で整える。日付は、断りがなければ 2026-11-27）。確定している番号は D21 だけで、D22 以降は仮の番号。ほかの PR が先に README §10 へ足していたら、K が続きの番号に合わせる。D21〜D28 は、ユーザーが決めた J1〜J8。D29 の後半（U1）と、D30 の「後始末に失敗したら 0 以外で終わる」（U2）は、ユーザーが 2026-11-28 に決めた。**D29 の前半、D30 の 3 と 4 という番号、D31〜D33 は、ユーザーに聞かずにこのメモで決めた、利用者に見える点**（合意済みの方針の範囲内の細部）:

| # | 判断 | 理由 |
|---|---|---|
| D21 | hub は、socket で受けるパスを `/mcp` と `/_relay/health` に限り、転送先のパスを config の値に固定する。クライアントのヘッダは、`Content-Type`、`Accept`、`Last-Event-ID`、`Mcp-` で始まるものだけを通す。「中継は中身を解釈しない」は、JSON-RPC の本文についての原則として残す（J5） | github-mcp-server は、URL のパスでも toolset を選べる。`X-MCP-Tools: issue_read` を付けていても、`/x/all` は 94 tool（`merge_pull_request` を含む）を返した（PR #6 のレビューの実測）。任意のパスやヘッダを通すと、§5.2 の「絞り込みは `[inject.headers]` だけで行う」が成り立たない |
| D22 | M1 に、前景で動く最小の `hub` サブコマンドと、シグナルでの停止を入れる（J1） | §10.1 の J1 |
| D23 | secret は `op read` を参照ごとに呼ぶ。承認が複数回出ると分かったら `op inject` に切り替える（J2） | §10.1 の J2 |
| D24 | config のスキーマ（§5.2）。`docker_args` は入れない。docker の `[inject.env]` の `PATH`、`HOME`、`DOCKER_*` と、`command` の相対パスはエラー（J3） | §3.3、§10.1 の J3 |
| D25 | docker は `--pull=never`。image の有無は、secret の解決より前に `docker image inspect` で確かめる（J4） | §10.1 の J4 |
| D26 | M1 では、運転中に upstream が終わったら hub も終わる。M2 で見直す（J6） | §10.1 の J6 |
| D27 | exec の upstream に渡す環境変数は、最小限と `[inject.env]` だけ（J7） | §10.1 の J7 |
| D28 | exec 方式の port の取り合いで残る危険を受け入れ、§7 に明記する（J8） | §10.1 の J8、§5.1 |
| D29 | hub は、子プロセス（`op`、`docker`、exec の upstream）の実行ファイルを、渡された環境の PATH だけで探し、絶対パスで起動する。PATH の空の要素と、絶対パスでない要素は、解決に使わない（`internal/procenv`。§2.1、§2.3）。**hub が起動する子プロセスに渡す PATH からも、同じ要素を除き、除いたときは、hub のログ（stderr）に、何を除いたかを1行出す（secret は含まれない）（ユーザーの決定、2026-11-28）。** **決めるのは、M1 で実装する hub の分だけ。** relay が `git` などをどう解決するかは M2 で、PATH の補完の実装の形（自身の環境を書き換えるか、子に渡す環境だけを組み立てるか。relay と hub のどちらが補うか）は M3 で決める（D20 のまま） | 解決先が、hub の cwd（M2 以降は repo root）に置かれたファイルに左右されない。今いるフォルダの同じ名前のコマンドが、子の側の解決で意図せず実行されるのを防ぐ。相対の PATH に頼る upstream が自分の中で失敗したときは、ログの1行で原因を追える。テストが、解決先を実行の前に確かめられる（D20 のテストの決まり）。`procenv` は、渡された環境を読むだけで、要素を足さず、順番も変えないので、M3 のどの案とも両立する |
| D30 | hub の終了コードに、3（運転中に upstream が終わった）と 4（upstream の後始末に失敗した。プロセスかコンテナが残っているかもしれない）を足す。**後始末に失敗したら、どの経路でも 0 以外（4）で終わり、残っているかもしれないものをログに出す（ユーザーの決定、2026-11-28。4 という値は、このメモで決めた）** | 3 は、起動の失敗（2）と区別するため。4 は fail-loud: 何かが残ったかもしれないのに、0 で静かに終わらない。1〜3 は「なぜ止まったか」、4 は「止まった後に何かが残っているかもしれない」で、利用者が次にすること（残りを確かめて消す）が違うので、別の番号にする。元の原因が何であっても 4 を優先し、元の原因はログに残す |
| D31 | secret の解決の上限は 90 秒。M4 で、本物の `op` の承認の時間切れを測って見直す | `op` の承認待ちを含む。relay の待ち時間（§6.2）は、これと `ready_timeout` の合計より長くする |
| D32 | TOML の parser は `github.com/BurntSushi/toml`。parser の文言は利用者に見せず、行番号と自前の文言だけを出す | parser の文言には、引用符を付け忘れた値の先頭（場合によっては全体）が出る（PR #6 のレビューの実測）。誤って貼られた raw token を、エラーやログに写さない |
| D33 | hub は、socket の親フォルダが、自分の所有で、ほかのユーザーから見えない（mode の group と other が 0）ことを求める。そうでなければ、エラーで止まる。**`hub --socket` を `/tmp` の直下などに向けると失敗する** | bind の直後の socket は umask どおりの mode で、0600 にするまでの間、ほかのユーザーから接続できうる。親フォルダが自分だけのものなら届かない。§7 の「state dir も 0700」と同じ前提で、M2 が作る state dir では当たらない |

CLAUDE.md の変更の案（K の PR の本文に書き、ユーザーの承認を得てから、オーケストレーターが入れる）:

- 「レイアウト」に `internal/procenv` と `internal/testutil/fakedocker` を足す。
- 「実装上の原則」の「中継は JSON-RPC の中身を解釈せず素通しする」に、D21 への参照を添える。
- 「テストの書き方の制約」に、`docker` を名前で実行する前に解決先が偽の `docker` であることを確かめること、socket は `t.TempDir()` の下の 0700 のフォルダに置くことを足す。

## 11. リスクと、確かめていない前提

### 11.1 確かめたこと（2026-11-27）

- **【実測】:** `dev` コンテナ（Go 1.26.11、linux/arm64）の `/tmp` に作った使い捨ての module と、ホストの Docker Desktop 29.9.2（`golang:1.26.11` を `--pull never` で起動し、loopback の port だけを公開）で試した。リポジトリには何も足していない。
- **§2.2 の宣言のコンパイル:** このメモの5つの code block を、スクリプトで package ごとのファイルにそのまま写し（手を加えない）、`go build ./...` が通ること、`gofmt` で差分が出ないことを確かめた。あわせて、5つの package を使う `hub.Run` の下書き（§7 の順番で、約 250 行）を別の package に書き、build と `go vet` が通ること（型が噛み合うこと）を確かめた。本体のない関数をコンパイルするために、各 package に空の `.s` ファイルを置いている（確認のためだけの細工で、実装には要らない）。確かめたのは型だけで、§2.3、§2.4、§6.3 の規則（意味）は、実装のテストで確かめる。
- 宣言を直すたびに、同じスクリプトでやり直している（最後は、`CleanPath` の戻り値、`ErrLeftBehind`、`PhaseCleanup` を足した後。下書きには、後始末の失敗を `PhaseCleanup` にする分岐と、Phase から終了コードへの対応も入れた）。
- この改訂で足した【実測】: TOML を `map[string]any` に decode すると、値の出る入力がどれも `ParseError` になり行番号が取れること（§3）。`upstream.Env` の形の型が、fmt、slog（text と JSON）、`encoding/json` で名前だけになること（§2.4）。`Rewrite` で allowlist 以外を消してから注入する形での、ヘッダ、パスの変種、upstream が終わった後の dial の数（§6.1〜§6.3）。
- **【レビューの実測】:** PR #6 のレビュー（`f02a762` に対するもの）と再レビュー（`a387025` に対するもの）が、同じ `dev` コンテナとホストの Docker で試した結果。本物の image は、最初のレビューが `--network none` で起動し、外向きが止まっていることを確かめてから、`github_pat_dummyA1` で `tools/list` だけを送っている。再レビューは、本物の image を起動していない（`docker` の挙動は `golang:1.26.11` で測っている）。再レビューは、§2.2 の宣言のコンパイルも、別に作ったスクリプトでやり直して通している。
- 本物の `op`、MCP host は動かしていない。このメモの作業では、本物の image も起動していない。

### 11.2 リスクと未確認

- **本物の `op`:** 承認の回数（#12）、TTY のない hub からの承認（#13）、`--no-newline` と終了コードの想定（#1〜#4）は、すべて M4。hub は文言で分岐しないので、想定が外れても直すのは `Detail` の表示とモックに留まる見込み。`SecretTimeout`（90s）と `ready_timeout`（30s）の既定値は仮で、承認の時間切れ（#6）を測ってから見直す。
- **exec の port の取り合い（§5.1）:** 残る危険がある。受け入れると決めた（J8）。
- **推測のままの点:** 端末の SIGINT が docker の CLI に直接届くと停止が異常終了に見える、という §2.1 の理由（`Setpgid` と、`ctx` の取り消しを優先する規則で、どちらでも困らない形にした）。`Drain` と `Shutdown` の細部（`http.Server` の挙動に乗る部分）は、D の PR で確かめる。
- **macOS:** socket のパス長の上限、bind 直後の mode、親フォルダの検査、`Setpgid` と group への kill は、Mac では試していない。C と D の PR が `scripts/test-darwin.sh` で確かめる。
- **Docker Desktop 以外（colima、podman など）:** `docker port` が複数行や `0.0.0.0` を返すかもしれない。`127.0.0.1:<p>` の1行以外は失敗にする（偽の `docker` の `port_wildcard`、`port_multiline` で確かめる）。
- **偽の `docker` と本物の差:** 実物の Docker を hub 経由で動かすのは M4。このメモとレビューが測った Docker の挙動（125、`docker port`、`-e NAME`、`docker stop`、`image inspect`）は、K の PR で `docs/manual-test.md` に照合項目として足す（`docker rm -f` がいない名前でも 0 を返すこと、CLI を kill するとコンテナが残ることを含む）。
- **hub が kill -9 されたとき:** exec の子も、コンテナも残る。M3 で扱う（コンテナ名と label が手がかり。別のリポジトリの同じ名前の server と区別するための key の label は、M2 で足す）。
- **止まった upstream:** 応答ヘッダの timeout を置かないので、応答しない upstream へのリクエストは、クライアントが切るまで残る。
- **secret はメモリの中の Go の string。** 消去はしない。`[inject.env]` に入れた secret は、コンテナの環境として `docker inspect` で見える（README §7 の「必要な upstream を除く」の範囲）。`Redactor` は、同じバイト列だけを伏せる。8 バイト未満の値（改行を含む値では、8 バイト未満の行）と、形を変えて出された値（base64 など）は伏せない。
- **子に渡す PATH から要素を除くこと（§2.1、U1）:** 規則のとおりに実装でき、op のモックを PATH の先頭に置く前提を壊さないことは、レビューが試しの実装で確かめている【レビューの実測: 44 項目】。docker の CLI が、plugin や credential helper を cwd から実際に拾うかどうかは、試していない。相対の PATH に頼る upstream は、起動した後に自分の中で失敗する（ログの1行が手がかり）。
- **PATH の要素がすべて除かれたとき:** `PATH=`（空の値）が残り、子の側は cwd を探す【レビューの実測】。PATH が空と相対の要素だけ、という隅の場合で、除く前より悪くはならない。ログの1行（除いた要素の並び）で、この状態だと分かる。空の PATH を、存在しない絶対パスなどに置き換えて cwd の探索まで止める形は、入れていない（利用者の PATH に要素を足さない、という D20 の範囲を出るので、要るなら M3 で PATH の補完と一緒に決める）。
- **後始末の失敗（U2、終了コード 4）:** exec では、失敗を作る手段がなく（SIGKILL は失敗しない）、テストは docker（`rm_fails`）だけになる。docker で、`rm -f` が自動の削除と重なって 0 以外になる場面は、再レビューの 6 回では出ていない（F に待ち方を任せた）。これが実際に起きると、片づいているのに終了コード 4 になりうる。M4 で本物の Docker を通すときに見る。
- **exec の `WaitDelay`:** コンテナ（Linux）での実測だけで、Mac では試していない（C の `scripts/test-darwin.sh`）。子が終わった後に group に残りがある場合の片づけは、やり方を C に任せた。
- **hub が読む config と、relay が key を計算した内容のずれ:** hub は `ConfigPath` を自分で読むので、間に編集が入るとずれる。M2 で、`RunOptions` に内容（または key）を渡す口を足す。
