# 2. package の境界と契約

```
cli ─▶ hub.Run（組み立て）─▶ config    （外部の依存は TOML parser だけ）
            │              ─▶ secret    （標準ライブラリだけ）
            │              ─▶ upstream  （標準ライブラリだけ）
            │              ─▶ procenv   （新規。標準ライブラリだけ）
            └▶ hub.Server（proxy）: config、secret、upstream、procenv を import しない
```

- `config`、`secret`、`upstream`、`procenv` は互いを import しない。型の変換（`config` の値から `upstream` の spec を作る、など）は `hub.Run` だけが行う。
- `hub.Server` には、注入するヘッダを関数で渡す。`upstream` には、環境変数を `upstream.Env` で渡す。どちらも secret の型を知らない。

## 2.1 子プロセスの規則（`op`、`docker`、`exec` の `command` に共通）

- `secret` と `upstream` は、実行ファイルを**絶対パス**で受け取り、名前の解決をしない。`os.Getenv`、`os.Environ`、`exec.LookPath`、`exec.Command(名前)` を使わない。
- 名前の解決は `hub.Run` が `procenv.LookPath(name, env)` で行う。`env` は、`RunOptions.Env`（CLI は `os.Environ()` を渡す）を下の `CleanPath` に通したもの。このメモで「`env`」と書くのは、これを指す。必要なものだけを解決する（`op://` の参照がなければ `op` を探さない）。
- **子に渡す PATH からも、空の要素と相対の要素を除く（ユーザーの決定、2026-11-28。D29）。** `hub.Run` は、最初に `env, removed = procenv.CleanPath(RunOptions.Env)` とし、以後の解決と、子（`op`、`docker`、exec の upstream）に渡す環境のすべてに、この `env` を使う。
  - 理由: 今いるフォルダ（M2 以降は repo root）にある同じ名前のコマンドが、意図せず実行されるのを防ぐ。`LookPath` はこれらの要素を使わないが、子が自分で名前を解決すると、cwd のファイルを拾いうる（docker の CLI が実際に拾うかどうかは【推測。試していない】）。除いておけば、解決に使った PATH と、子が見る PATH が同じ値になる。
  - **除いた要素があれば、hub のログに1行出す**（レベルは warn。CLI では stderr）。メッセージは `removed PATH entries that are empty or not absolute`、属性は、除いた要素の並び（`removed`。空の要素は `""`）と数、**掃除した後の PATH に残った要素の数**（オーケストレーターの判断、2026-11-30。PR #7 のレビュー）。PATH の要素はフォルダの名前で、secret を含まない。何も除かなければ（`removed` が nil なら）、何も出さない。相対の PATH に頼る upstream が、起動した後に自分の中で失敗したとき、この1行で原因を追える。
    - 残った要素の数を足す理由: `PATH=`（空の値）は「空の要素が1つ」とみなされ（§2.3）、値が変わらないのに `removed=[""]` の行が出る。残った数が 0 なら、要素がすべて除かれた場合も、もとから `PATH=` だった場合も、「子は cwd を探す」状態だと1行で分かる（§11.2）。
    - 数の2つの属性の名前は G に任せた（G は `removed_count` と `remaining_count`。PR #17）。
  - **exec の子に渡す最終の環境の `PATH` にも、出どころを問わず `CleanPath` をかける**（D38。オーケストレーターの判断、2026-11-30。PR #17 のレビュー）。exec の子の環境は、`env` の基本の変数に `[inject.env]` を重ねて作る（J7。同じ名前は `[inject.env]` が勝つ）。`[inject.env]` に `PATH` を書けば（exec では書ける。§3.1）、それが `env` の PATH を置き換えるので、重ねた後の環境にもう一度 `CleanPath` をかける。理由: U1 の「hub が起動する子に渡す PATH」を文字どおりに守る（重ねる前だけに掛けると、`[inject.env]` の `PATH` に書いた相対の要素が子に届く。PR #17 のレビューが確かめた）。
    - `[inject.env]` から来た `PATH` で要素を除いたときの warn は、**属性を数だけにする**（`removed` の並びを出さない。除いた要素は config の値で、§4.2 の「出さない」に当たる）。メッセージは hub の環境の分と分ける: `removed PATH entries that are empty or not absolute from inject.env.PATH`、属性は `removed_count` と `remaining_count` だけ（PR #17）。
    - `command` の解決は、これまでどおり `env`（hub の PATH）で行う（`[inject.env]` は secret の解決の後でないと展開できない）。そのため、`[inject.env]` に `PATH` を書いた場合は、「解決に使った PATH と子が見る PATH が同じ」は成り立たない（README §5.1 に1行。§10.2）。
    - **2回目の `CleanPath` と、その warn は、`[inject.env]` に `PATH` があるときだけ行う**（PR #17 の再レビューで決まった）。理由: hub の PATH が `PATH=` のとき、手順 1 の掃除の後にも「空の要素が1つ」が残る（§2.3）ので、毎回2回目をかけると、また「除いた」と報告して warn が二重に出る。
    - docker では、`[inject.env]` に `PATH` を書けない（J3）ので当たらない。**H は、docker では2回目の `CleanPath` をかけない**（`CLIEnv` は手順 1 で掃除した hub の環境そのまま。`ContainerEnv` の `PATH` は config が断っている）。H（PR #21）は、このとおりに実装した（`dockerSpec`。テストは `TestDockerChildEnv`）。
    - **PR #17 で実装済み**（テストは `TestRunChildEnv/path`。「`[inject.env]` に `PATH` があるときだけ」も main の `execSpec` に入っている）。
  - 要素を足したり、順番を変えたりはしない（PATH の補完は M3。D20）。
- **環境が nil でも、親の環境を継がせない。** Go は `cmd.Env == nil` のとき親の環境を渡すので、`secret` と `upstream` は、必ず nil でない slice（空なら `[]string{}`）を `cmd.Env` に入れる。
- 子プロセス（`op`、exec の upstream、`docker` の全コマンド）は、どれも自分の process group（`Setpgid`）で起動する。前景の hub で Ctrl-C を押したときに、端末の SIGINT が子に直接届かないようにするため（docker の CLI に直接届くと、ふつうの停止が「upstream の異常終了」に見えうる【推測】）。
- 理由: `exec.Command(name)` は `cmd.Env` ではなく、自分のプロセスの PATH で解決する【実測】。明示の環境で解決すれば、テストは PATH を並列に差し替えられ、`opmock.Resolve` で解決先を実行前に確かめられる。PATH の補完（D20）の実装の形は、M3 で決める。`hub.Run` の外で補う形なら、補った PATH は `RunOptions.Env` を通って来るので、`hub.Run` も変えずに済む見込み。`hub.Run` の中で補う形でも、`secret` と `upstream` は環境を受け取るだけなので、変えずに済む。
  - **注（2026-12-10。M4 の P5）:** PATH の補完は、M3 で、`hub.Run` の外で補う形で入った（PR #73。D92）。cli の入口（relay、hub、運用コマンド）が、自分が使い子に渡す環境を1回組み立て、自分の環境（`os.Setenv`）は書き換えない。要素を足すだけで、除くのは前と同じく `CleanPath`（`docs/design/m3-lifecycle.md` §8.1）。上の「要素を足したり、順番を変えたりはしない」は、`hub.Run` と、そこから呼ぶ `secret` と `upstream` については、いまもそのまま。

## 2.2 宣言

下の5つの code block は、package ごとのファイルにそのまま写してコンパイルできる【実測。§11.1】。関数に本体がないのは宣言だからで、実装の PR が本体を書く。非公開の field は例で、変えてよい。公開の名前、型、引数、戻り値は変えない。エラーの型は、どれもポインタで返す（`errors.As(err, &target)` の `target` は `*config.Error` などのポインタ）。

**2026-11-30:** 第1波の5つの package（`procenv`、`config`、`secret`、`upstream` の exec の分、`hub` の Server と socket）は main にある。名前、型、引数、戻り値は、下の宣言と一致する（`go doc -all` と比べた。§11.1）。コメントは、main の doc comment の契約に合わせて直した。**宣言とコードが食い違うときは、コードが正しい。** 細部の正本は main の doc comment で、下のコメントはその要約。

**2026-11-30（M1 の実装の完了後）:** F（PR #18）、G（PR #17）、H（PR #21）の分（`DockerSpec`、`StartDocker`、`CheckDockerImage`、`RunOptions`、`Run`、`Phase`、`Error`）も main にある。main（`f41052a`）の5つの package の `go doc -all` と名前ごとに比べ、公開の名前、型、引数、戻り値が下の宣言と一致することを確かめた（F、G、H は、下にない公開の名前を足していない）。docker と `hub.Run` のコメントを、main の doc comment に合わせて直した。この改訂では、code block のコンパイルをやり直していない（§11.1）。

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
// PATH の要素から作った結果は filepath.Join(<要素>, name)（字句的に畳む）。絶対パスの name は渡されたとおりに返す。
// エラーは素の sentinel（ErrNotFound、ErrRelativeName）で、name を含まない。文脈は包む側が足す。
func LookPath(name string, env []string) (string, error)

// Get は env（"NAME=value" の並び）から key の値を返す。同じ key が複数あれば最後のもの（os/exec と同じ）。
// "=" のない要素は、どの key にも当たらない。
func Get(env []string, key string) (string, bool)

// CleanPath は env の写し（clean）を返す。PATH は、空の要素と、絶対パスでない要素を除いた値の1つだけになる（§2.3）。
// 残る要素は1バイトも変えない（"/usr/bin/" は "/usr/bin/" のまま）。PATH= が複数あれば、最後のものを掃除して、その位置に残す。
// PATH がなければ、何も足さない。ほかの変数と、PATH の要素の順番は変えない。env が nil でも、clean は nil でない。
// removed は、除いた要素を元の順番で並べたもの（空の要素は ""）。何も除かなければ nil。
// "PATH="（空の値）は、空の要素が1つとみなす: clean は "PATH=" のまま、removed は [""]（§2.3）。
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

// Config は検証を通った定義。値に raw の token が直接書かれていることがあるので、
// *Config、Pair、Template、[]Template を、ログ、エラー、%v、%#v に渡さない（§4.2）。
// Args、Headers、Env は、書かれていなければ nil。Secrets は nil にならない。
type Config struct {
	Upstream  Upstream
	Secrets   map[string]string // 名前 → 参照。ここでは "op://" か "env:" で始まることだけを見る（残りは secret が見る）
	Headers   []Pair            // [inject.headers]。Name は書かれたとおり。http.CanonicalHeaderKey(Name) のバイト順
	Env       []Pair            // [inject.env]。名前のバイト順
	Lifecycle Lifecycle
}

type Upstream struct {
	Kind         Kind
	Image        string // docker
	Command      string // exec
	Args         []Template
	Port         int    // docker: コンテナの中の port
	Path         string // 既定 "/mcp"。書かれたとおりの文字列。% は書けない（D36。§3.1）
	ReadyPath    string // 空なら Path を使い、どのステータスでも ready とみなす
	ReadyTimeout time.Duration
}

type Lifecycle struct{ IdleTimeout time.Duration }

type Pair struct {
	Name  string
	Value Template
}

// Template は、placeholder を解析済みの文字列。解決した secret の値は持たない。
// ただし、利用者が値に raw の token を直接書いていることがある（検証は通る）。
type Template struct{ raw string }

// Refs は placeholder を、最初に現れた順に1回ずつ返す。なければ nil。
func (t Template) Refs() []Ref

// Expand は placeholder を lookup の値に置き換える。ok が false なら（lookup が nil でも）、ErrUnresolved を包んだエラーを返す。
// 展開した後の値は、もう一度走査しない。
func (t Template) Expand(lookup func(Ref) (value string, ok bool)) (string, error)

// String は、書かれたとおりの文字列（展開前）を返す。**ログとエラーに出さない**（raw の token が直接書かれていることがある。§4.2）。
// main の doc comment も同じことを書いている（m1-config-followup、PR #19 で直した。§9.3 の A）。
// Template に Formatter や LogValuer は足さない（M1。§3.1）。
func (t Template) String() string

// Ref は placeholder 1つ。${secrets.X} は Ref{NamespaceSecrets, "X"}、${port} は RefPort。
type Ref struct{ Namespace, Name string }

const NamespaceSecrets = "secrets"

var (
	RefPort       = Ref{Name: "port"}
	ErrUnresolved = errors.New("unresolved placeholder")
)

// CheckHeaderValue は、ヘッダの値に使えない文字（0x00〜0x1F、0x7F）があればエラーを返す。エラーに v を入れない。
// HTTP が許す tab（0x09）も断る（意図的。注入するヘッダに tab は要らず、展開後の値に tab があれば壊れた値とみる）。
// config は値の固定の部分に使い、hub.Run は展開後の値に使う。
func CheckHeaderValue(v string) error

// Error は1つの定義の問題の全部。Unwrap を持たない（parser のエラーには届かない）。
type Error struct {
	Source   string
	Problems []Problem // 空にならない。構文エラーは、その1件だけ
}

// Error は1行に1件。"<source>: <key>: <message>"、構文エラーは "<source>:<line>: invalid TOML syntax"
// （行が分からなければ "<source>: invalid TOML syntax"）。複数行になりうる（CLI の接頭辞の付け方は I。§9.3）。
func (e *Error) Error() string

type Problem struct {
	Key     string // "upstream.image" の形。upstream.args の要素は "upstream.args[0]"。裸のキーでない部分は引用して escape する（inject.headers."X Bad"）。構文エラーでは空
	Line    int    // 構文エラーだけ。0 なら不明
	Message string // 値と、parser の文言を含まない（キーの名前は出る。§3.1 の注）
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
	Kind Kind
	Name string // secret の名前。Resolver が入れる（Provider は空のまま返す）
	// Ref は渡されたとおりの参照。Error() が出すのは、形の正しい op:// の参照だけ。
	// 形の誤った参照（KindInvalidRef、KindUnsupportedScheme）と env: の参照は出さない（貼り間違えた token でありうる。§4.2）。
	// Ref を別の属性としてログに出さない。*Error を %#v で出さない（値の %v も同じ）。
	Ref      string
	ExitCode int    // KindFailed だけ。signal で終わったときは -1
	Detail   string // KindFailed だけ。stderr の最後の行。表示専用で、Error() には入らない。分岐に使わない
	Err      error
}

// Error は secret の名前と、形の正しい op:// の参照だけを出す。値、子の出力（Detail）、環境変数の名前は出さない。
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
	// Check は何も実行しない。op は参照の形を、env は形と、変数があること（KindNotSet）を見る。エラーは Name が空の *Error。
	Check(ref string) error
	// Resolve は、重複のない参照を、渡された順に解決する。最初の失敗で止め、Name が空の *Error を返す。
	Resolve(ctx context.Context, refs []string) ([]Value, error)
}

type OpProvider struct {
	Path      string        // op の絶対パス
	Env       []string      // op に渡す環境の全体。nil は空として扱う
	KillGrace time.Duration // SIGTERM から SIGKILL まで。0 なら 2s
}

func (p *OpProvider) Scheme() string
func (p *OpProvider) Check(ref string) error

// Resolve は、すべての参照の形が正しく、Path が絶対パスのときだけ op を起動する。
// ctx が終わったら、op の process group に SIGTERM。group の残りには、KillGrace の後か、
// op 本体が終わって出力を持つものがいなくなった時点で SIGKILL（§4）。結果は KindTimeout か KindCanceled。
// ctx が終わる前に op が終わっていれば、終了コードと出力で判断し、op が起動したものには触らない（§11.2）。
func (p *OpProvider) Resolve(ctx context.Context, refs []string) ([]Value, error)

type EnvProvider struct{ Env []string }

func (p *EnvProvider) Scheme() string
func (p *EnvProvider) Check(ref string) error
func (p *EnvProvider) Resolve(ctx context.Context, refs []string) ([]Value, error)

type Resolver struct{ providers []Provider }

// NewResolver は、同じ scheme の Provider が2つあれば、先のものを使う。
func NewResolver(providers ...Provider) *Resolver

// Check は全部の参照を見て、問題をすべて返す（errors.Join。名前順。要素は *Error で、Name が入る）。何も実行しない。
func (r *Resolver) Check(named map[string]string) error

// Resolve は、まず Check と同じ確認を全部の参照に行い（承認の要らない誤りを先に出す）、
// 次に NewResolver に渡した Provider の順に、それぞれ名前順で解決する。同じ参照は1回だけ
// （Name は、その参照を持つ最初の名前）。最初の失敗で止める。
func (r *Resolver) Resolve(ctx context.Context, named map[string]string) (map[string]Value, error)

// Redactor は、行の中の、値と同じバイト列を "[REDACTED]" に置き換える（重なるか接する一致は1つの "[REDACTED]"）。
// 値に改行があれば行に分け、行ごとに対象にする（行末の \r は落とす）。8 バイト未満の値（行）は対象にしない（短い値は、関係のない箇所まで消す）。
// 知っているのは NewRedactor に渡した値（解決した secret）だけ。config に直接書かれた token は伏せない（U6。§4.2）。
type Redactor struct{ values []string }

func NewRedactor(values ...Value) *Redactor
func (r *Redactor) Redact(line []byte) []byte

// Writer は、任意の切れ目で書かれたバイト列を行に組み立て、行ごとに Redact して w に書く。
// 64 KiB を超える行は、中身を捨てて、捨てたことを示す1行に置き換える。Close は、残りを流す。
// 返す writer の Write と Close は、どの goroutine から同時に呼んでもよい（w への書き込みは、1行ずつ直列になる）。
// Write は w の最初のエラーを返すが、入力は全部受け取る。Close の後の Write は os.ErrClosed。Close は w を閉じない。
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
// これは保険で、保証ではない。struct、slice、map の中のポインタ（*ExecSpec の field、[]*ExecSpec）を、
// fmt がポインタに合わないと報告する verb（%s、%q、%t など）で出すと、Format を呼ばずに値まで出る（§2.4）。
// 規則は「Env と、それを持つ spec を、印字するものに渡さない」。型で防ぐ変更（§2.2 の宣言の変更）は M1 では入れない。
type Env []string

func (e Env) Format(f fmt.State, verb rune)
func (e Env) LogValue() slog.Value
func (e Env) MarshalJSON() ([]byte, error)

type Upstream interface {
	URL() *url.URL         // http://127.0.0.1:<port>（パスなし）
	Done() <-chan struct{} // 起動したプロセス（exec の子、docker run の CLI）が終わり、出力の読み取りも終わると閉じる（§2.4）
	Err() error            // 規則は §2.4
	// Stop の規則は §2.4。「残りがない」の範囲は、起動したもの（exec は子の process group）。
	// group を抜けたもの（setsid、setpgid、自分で daemon になる server）は、止めず、気づかない。
	// exec の group への signal は、子が reap される前か、group に member がいると確かめた直後だけ送る。
	// 確かめてから送るまでの間に id が別の group に渡る窓は残る（U3。§11.2）。
	Stop(ctx context.Context) error
}

type Options struct {
	ReadyPath      string        // 必須。"/" で始まる
	ReadyAnyStatus bool          // true なら HTTP の応答があれば ready。false なら 200 だけ
	ReadyTimeout   time.Duration // 必須（正の値）
	StopGrace      time.Duration // graceful から強制まで。0 なら 5s。負はエラー（StageSpawn）
	Output         io.Writer     // upstream の stdout と stderr（任意の切れ目）。同時に Write を呼ばず、Done の後は呼ばない。書き方の決まりは §2.4。nil なら捨てる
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
// 起動の途中で ctx が終わったときのエラーは *StartError ではなく、ctx.Err() を包んだ素のエラー
// （"upstream start canceled: ..."。後始末に失敗すれば ErrLeftBehind も errors.Join で包む）。
// StartDocker の ReadyTimeout は、port の待ち（docker port）と ready の待ちの両方を区切る（§5）。
// docker run が ready の前に終わったら、終了コード 125 は StageSpawn、それ以外は StageExited（どちらも Err は *ExitError）。
func StartExec(ctx context.Context, s ExecSpec, o Options) (Upstream, error)
func StartDocker(ctx context.Context, s DockerSpec, o Options) (Upstream, error)

// CheckDockerImage は、docker image inspect で image が手元にあることを確かめる（J4）。
// 失敗はすべて *StartError（StagePreflight）: spec の誤り、docker を起動できない、0 以外の終了
// （image がない場合も daemon に届かない場合も 1）、ctx の終わり（このときは ctx.Err() も包む）。
// 文言には終了コードを入れ、docker の出力は入れない。
// 使うのは s の DockerPath、CLIEnv、Image だけ（ほかの field は、空でよい）。
func CheckDockerImage(ctx context.Context, s DockerSpec) error

type Stage int

const (
	StagePreflight Stage = iota + 1 // CheckDockerImage が失敗した
	StageSpawn                      // プロセスを起動できない。spec か Options が不正（何も起動しない）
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
	Inject       func(h http.Header) // 転送の直前に呼ぶ。注入するヘッダを Set する。複数の goroutine から同時に呼ばれる。nil なら何もしない
	Health       Health              // Status 以外を呼ぶ側が埋める
	Logger       *slog.Logger        // nil なら捨てる（slog.Default() に落ちない）。ヘッダの値、query、本文、net/http のエラーの文言は出さない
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

// Server が自分で書くもの（ログ、エラーの応答）には、upstream が決められるバイト列を入れない（D34。§6.3）。
// 標準の log に出る経路（http.Transport の "Unsolicited response ..."）は Server の外で、プロセス（I の CLI）が塞ぐ。
type Server struct{ opts ServerOptions }

// NewServer は、Upstream が nil か UpstreamPath が "/" で始まらなければ panic する（呼ぶ側の誤り）。
func NewServer(o ServerOptions) *Server

// Serve は l で受け付ける。Shutdown で止まったときは nil を返す。l は戻る前に閉じる。1回だけ呼べる。
func (s *Server) Serve(l net.Listener) error

// Drain、Shutdown、Activity の意味は §6.3。Drain は ctx から最大で約 1s 遅れて戻りうる。
// Shutdown も「停止中」の印を立てるが、upstream へのリクエストは取り消さない（先に Drain を呼ぶ）。
// Activity は、入口の確認を通った /mcp の、最後のリクエストが来た時刻と、応答中の数（終わった時刻では動かない）。
func (s *Server) Drain(ctx context.Context)
func (s *Server) Shutdown(ctx context.Context) error
func (s *Server) Activity() (last time.Time, inFlight int)

var (
	ErrSocketExists        = errors.New("socket path already exists")
	ErrSocketPathTooLong   = errors.New("socket path is too long")
	ErrSocketDirNotPrivate = errors.New("socket directory must be owned by the current user and not accessible to others")
)

// ListenUnix の規則は §6.4。CheckSocketPath は、同じ検査（3つの sentinel と、非公開のエラーの1つ。§6.4）だけを行い、何も作らない。
func ListenUnix(path string) (net.Listener, error)
func CheckSocketPath(path string) error

// ---- run.go（PR G、#17。docker の分は H、#21 の run_docker.go） ----

type RunOptions struct {
	ConfigPath    string        // 必須
	SocketPath    string        // 必須
	Name          string        // 空なら ConfigPath のファイル名から ".toml" を除いたもの。[A-Za-z0-9][A-Za-z0-9_.-]{0,62}
	WorkDir       string        // exec の upstream の cwd。空なら hub の cwd
	Env           []string      // 子プロセスの解決と起動に使う環境。nil は空として扱う（自分のプロセスの環境は読まない）。CLI は os.Environ() を渡す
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
	PhaseCleanup                       // upstream の後始末に失敗した（残っているかもしれない）。ほかの Phase より優先する（取り消しによる停止よりも）。Err は元の原因（あれば）と後始末のエラーの errors.Join
)

func (p Phase) String() string

type Error struct {
	Phase Phase
	Err   error // 問題が複数のときは errors.Join
}

func (e *Error) Error() string
func (e *Error) Unwrap() error
```

## 2.3 `procenv.LookPath` の規則

- `name` が `/` を含む: 絶対パスなら、そのファイルを下の条件で確かめて返す。絶対パスでなければ `ErrRelativeName`。
- `name` が `/` を含まない: `env` の PATH（`Get` と同じく、最後の `PATH=`）を `:` で分け、順に `<要素>/<name>` を確かめる。**空の要素と、絶対パスでない要素は無視する**（`.` として扱わない）。hub の cwd は repo root になるので、PATH に `.` や空の要素があると、リポジトリに置かれた `op` や `docker` を実行しうるため（Go の `exec.LookPath` が `ErrDot` を返すのと同じ理由）。
- 実行できる条件: `os.Stat`（symlink はたどる）が成功し、フォルダではなく、mode の実行ビットがどれか立っている。返すのは `filepath.Join(<要素>, <name>)`（`.`、`..`、重なった `/` は字句的に畳む。`os/exec` と `opmock.Resolve` と同じ）で、symlink は解かない。絶対パスの `name` は、渡されたとおりに返す（畳まない。どちらも hub がそのまま実行するので害はない）。要素が絶対パスかどうかは、畳む前の要素で決める（PR #7）。
  - `Join` にする理由: `opmock.Resolve` と同じ綴りを返すので、D20 の事前の確認（`RequireFirstInPath` は文字列で比べる）が、`LookPath` の結果をそのまま予言する。symlink ごしの `..` を含む要素では、畳まない解決（shell、`execvp`）と解決先が変わりうる（§11.2）。
- `name` が空のときは、`ErrNotFound`。`/` を含まない `name` で、PATH がないとき、PATH が空のときも、`ErrNotFound`（絶対パスの `name` は、PATH を見ないので、PATH がなくても上の条件で確かめて返す）。
- `CleanPath` は、同じ規則で PATH の値を作り直す（空と相対の要素を除き、残りの順番は保つ。残る要素の綴りは変えない）。`PATH=` が複数あれば、最後のものを元にして、その位置に1つにまとめる。除いた要素は、元の順番で `removed` に入れる（空の要素は `""`。同じ要素が2回あれば2回）。
- **`PATH=`（空の値）は、空の要素が1つあるとみなす**（`:` で分けると要素が1つ。`PATH=:` は2つ）。`clean` は `PATH=` のまま、`removed` は `[""]` で、§2.1 の warn の行が出る（値は変わらない）。この場合に限り、`CleanPath` は `removed` について冪等でない（`PATH=.::bin` は `PATH=` になり、それをもう一度通すと、また `removed` が `[""]`）。`hub.Run` は1回しか呼ばないので、困らない。こう読む理由: 子の側も空の PATH を「空の要素が1つ」（cwd）として扱うので、「子に `PATH=` が渡るなら、必ず warn の行がある」が例外なく成り立つ（PR #7 の作者とレビュー）。
- 要素がすべて除かれたときは、`PATH=`（空の値）が残る。空の PATH を、子の側（shell や `execvp`）は cwd として扱う【レビューの実測】。PATH が空と相対の要素だけ、という隅の場合で、`CleanPath` に通す前より悪くはならず、warn の行（残った要素の数が 0）で分かる（§2.1、§11.2）。
- テスト: 絶対パスの要素だけからなる PATH では、`opmock.Resolve` と同じ結果になること。`opmock.Resolve` は空の要素を `.` として扱うので、空の要素と相対の要素は、別のテストで「無視されること」を確かめる。

## 2.4 `upstream` の規則

- **`StartExec` と `StartDocker` の `ctx` は、起動と ready 待ちだけを区切る。** 戻った後、子は `Stop` が呼ばれるか、自分で終わるまで生きる。`ctx` を後から取り消しても子には何も起きない（`exec.CommandContext` にこの `ctx` を渡さない）。
- 起動の途中で `ctx` が取り消されたら、子を止めてから、`ctx.Err()` を包んだエラー（`errors.Is(err, context.Canceled)` が真）を返す。**このエラーは `*StartError` ではない**（`Stage` がない = 取り消し。C の実装。PR #12）。`ctx` が終わり、子も終わっていたら、`ctx` を優先する。後始末に失敗すれば `ErrLeftBehind` も `errors.Join` で包むので、`hub.Run` は `errors.Is(err, ErrLeftBehind)` を先に見る（§7）。
- spawn のエラーの文言には、実行ファイルのパスを入れない（`fork/exec: no such file or directory` の形。パスは debug のログへ）。Linux では、`Dir` がない場合も `fork/exec` になり、文言では区別できない（PR #12）。
- **エラーで戻るときは、子を残さない。** exec は group に SIGTERM、`StopGrace` 後に SIGKILL して、終了を待つ。docker は `docker stop`、だめなら `docker rm -f` でコンテナを消してから、`docker run` のプロセスの終了を待つ（CLI を kill するだけでは、コンテナが残る）。後始末は、渡された `ctx` とは別の期限で行う（exec は `StopGrace` + 10s、docker は全体の期限 `StopGrace` + 30s。D37。下の行）。docker の後始末は、コンテナができる前にも走る（`docker stop` も `rm -f` も「ない」で成功し、その後で `docker run` がコンテナを作る、という順番がありうる）。そのため、**`docker run` のプロセスが終わるまで `rm -f` を繰り返し、終わった後にもう一度呼ぶ。** 片づけても残りがないことを確かめられなかったときは、返すエラー（`*StartError` など）に `ErrLeftBehind` も包む（`errors.Join`。`errors.Is(err, ErrLeftBehind)` が真になる）。
- `Stop(ctx)`: graceful に止め、`StopGrace` で強制に進み、**残りがないこと**を確かめてから nil を返す。`ctx` は呼ぶ側が待てる上限で、切れたら、すぐ強制に進む（それでも、残りがないことを確かめてから戻る）。確かめられなかったときだけエラーを返し、そのエラーは `ErrLeftBehind` を包む（docker の `rm -f` が、やり直しても 0 以外で終わる。プロセスの終了を待ちきれない、など）。**`ErrLeftBehind` を包むエラーの文言には、残っているかもしれないものの手がかりを入れる**（exec は pid、docker はコンテナ名。起動の失敗の後の片づけでも同じ。secret は含まない）。`hub.Run` は pid を知らないので、手がかりを運ぶのは `upstream` のエラーで、`Run` はそれをログに出す。`Run` の `ctx` は停止の時点で取り消し済みなので、`Run` は別の `ctx` を作って渡す。
- **後始末（`Stop` と、起動の失敗の後の片づけ）の時間の上限**（D37。オーケストレーターの判断、2026-11-30。PR #18 のレビュー）:
  - **exec: `StopGrace` + 10s**（main のまま。SIGKILL の後の終了待ちと group の確認が、同じ 10s の timer を使う）。
  - **docker: `StopGrace` + 30s。** docker の `terminate` に全体の期限を1つ置く。各コマンドの上限は min(そのコマンドの上限, 残り時間)。最後の確認の `rm -f` のために 10s を取り置き（それより前の手順は「期限 − 10s」までに終える）、確認は期限まで繰り返す。期限に当たったら、コンテナ名を入れて `ErrLeftBehind` を返す。上限を置かないと、daemon が固まったときに最悪で約 `StopGrace` + 60s かかり、M3 の `stop` や launchd がそれより短く待って hub を kill すると、コンテナが残って終了コード 4 も出ない。Docker が正常に応答する場合の動きは変わらない。
    - F の実装（PR #18。`internal/upstream/docker.go` の `dockerCleanupMargin` のコメント）: 内訳は、`docker stop -t <grace>` に `StopGrace` + 10s、`docker run` の終了待ちと `rm -f` の繰り返しに 5s、SIGKILL の後の CLI に 2s、最後の `rm -f` に 10s（取り置き。`dockerConfirmReserve`）で、`StopGrace` + 27s に 3s の余り。例外が1つ: 前の手順が時間を使い切っても、SIGKILL の後の CLI の終了待ちには最低 500ms（`dockerKillWaitFloor`）を取り置きから借りる（reap が遅いだけの CLI を「SIGKILL でも残った」と報告しないため）。そのとき最後の `rm -f` は最低 9.5s。
  - `Stop(ctx)` の `ctx` が切れても、強制に進むだけで、上の上限までは戻らない（残りの確認を待つ）。`hub.Run` の `stopTimeout` は「強制に進むきっかけ」で、後始末そのものの上限ではない。**H（PR #21）が kind ごとにした**: `stopTimeoutExec` は 15s（5s + 10s）、`stopTimeoutDocker` は 35s（5s + 30s）。既定の `StopGrace` での後始末の上限と同じ長さを待つので、graceful な停止が時間を使い切れる（§10.1 の第3波の表。README §10 の D にはしていない）。テストの `runWait` は exec が 30s、`runWaitDocker` が 60s（hub が止まるまでの上限、約 28s と約 48s に余裕を足したもの）。
- **`Stop` は、`Done` が閉じた後（子が自分で終わった後）に呼ばれても、残りがないことを確かめる。** `Done` が示すのは「起動したプロセスが終わった」ことで、「何も残っていない」ことではない。
  - docker: `docker run` の CLI だけが死ぬと、コンテナは port を公開したまま動き続ける【レビューの実測: CLI を SIGKILL すると、コンテナは Up のまま】。`Stop` は、どの経路でも最後に `docker rm -f <name>` を呼び、終了コード 0 を「いない」の確認に使う（いない名前でも、`docker stop` の直後でも 0。daemon に届かないときは 1【レビューの実測】。文言を読まずに済む）。0 以外のときに短く待ってもう一度呼ぶかどうかは、F に任せる。
  - exec: 子の process group に残りがあれば、SIGKILL する。やり方は C に任せた（決まりは「残りがないこと」）。C の実装（PR #12）:
    - 「残りがない」の範囲は、子の process group。group を抜けたもの（`setsid`、自分で daemon になる server）は、止めず、残りとしても数えない（`Upstream.Stop` の doc comment に書いてある）。
    - group が空かは、group への signal 0 を 10ms おきに見る（ESRCH で空）。Linux は zombie だけの group にも成功を返すので、`/proc/<pid>/stat` で member を探し、member が見えて全部が zombie のときだけ空とみなす。member が1つも見えない、stat が読めない・解析できないときは「分からない」として見続ける。macOS の EPERM も「分からない」（約 10ms で ESRCH に変わる）。**分からないときは「残っている」に倒す**: SIGKILL の後、`cleanupMargin`（10s）で打ち切って `ErrLeftBehind` を返す（オーケストレーターの判断、2026-11-30）。
    - **group への signal（SIGTERM、SIGKILL）は、子が reap される前か、group に member がいると確かめた直後だけ送る。** 子は `cmd.Wait` の中で reap され、`Done` が閉じるのは最大 `WaitDelay` 後なので、`Done` では reap を判断できない（PR #12 のレビューが、`Done` の前の `Stop` が空の group id に signal を送ることを再現した）。確かめてから送るまでの間に、子が reap されるか最後の member が終わり、id が新しい group に渡る窓は残る。**M1 では受け入れる**（U3。§11.2）。reap せずに終了を知る作り（Linux の `waitid(WNOWAIT)`、macOS の kqueue）は入れない。
    - 子が自分で終わって group が空だったら、後の `Stop` は group id を見も signal もしない（id は使い回されうる）。
- `Stop`、`Done`、`Err` は、どの goroutine から、何度呼んでもよい。2回目以降の `Stop` は、1回目と同じ結果を返す。
- `Err()`: `Done` が閉じる前は nil。閉じた後は、`Stop` が**`Done` より先に**呼ばれていれば nil（終了コードによらない）、そうでなければ `*ExitError`（**終了コードが 0 でも**。頼んでいない終了は、すべて異常として扱う）。`Done` の後で `Stop` を呼んでも、`Err()` は `*ExitError` のまま変わらない。
- **`cmd.WaitDelay` を設定する**（exec の子と、`docker run` の CLI の両方。値は C に任せ、F は同じ値を使う）。設定しないと、子が終わっても、孫が出力の pipe を持っている間は `cmd.Wait` が戻らず、`Done` が閉じない【レビューの実測: `sh -c 'sleep 4 & exit 0'` で、`WaitDelay` なしは 4 秒後、500ms なら 500ms で戻り、group に孫が残る】。その間、hub は upstream の終了に気づけず、`Done` の後の `Stop` が group の残りを片づける決まりにも届かない。
  - `Done` は、子が終わって出力の読み取りが終わったとき、または、子が終わってから `WaitDelay` が過ぎたときに閉じる。後者では、`os/exec` が pipe を閉じるので、その後は `Output` に書かれない。
  - `WaitDelay` で打ち切られたとき（`cmd.Wait` が `exec.ErrWaitDelay` を返す）の `Err()` も、上と同じ規則: `Stop` が先なら nil、そうでなければ `*ExitError` で、`Code` と `Signal` は子のもの（子が終了コード 0 で終わっていれば `Code` は 0）。`exec.ErrWaitDelay` は、`ExitError` には入れない（ログに1行出す）。**`os/exec` が `ErrWaitDelay` を返すのは、子が終了コード 0 で終わったときだけ**（それ以外では打ち切りを知らせない。Go 1.26.11 の `os/exec` を読んだ。PR #12）。そのため、ログの1行が出るのも、その場合だけ。`Err()` は、どちらでも正しい。
  - 値は 500ms（`upstream` の package の定数 `waitDelay`。F も同じ値を使う）。
- **`Options.Output` への書き込み:** `upstream` は、子の stdout と stderr に**同じ writer** を渡し、自分ではそこに書かない。その writer は、`Output` を包んだ非公開の writer（C の実装。PR #12）。包む理由: `*os.File` をそのまま渡すと、`os/exec` はそのファイルを子に直接渡すので、孫が `Done` の後も書けてしまう（`WaitDelay` で切る pipe がない）。包めば、`*os.File` でも pipe ごしに読む。包んだ writer は `Output` の書き込みエラーを捨てる（`os/exec` は最初の書き込みエラーで pipe を閉じ、upstream が SIGPIPE で死ぬか止まるため。`Output` が壊れるのは hub の stderr が壊れたときで、同じ stderr に出す warn も届かないので、ログも出さない）。`os/exec` は、`Stdout` と `Stderr` が同じ writer なら `Write` を同時に呼ばない。切れ目は任意でよい。**`Done` が閉じた後は、`Output` に書かない**（`Done` は、出力の読み取りが終わるか、`WaitDelay` で打ち切ってから閉じる）。docker の補助のコマンド（`docker port`、`stop`、`rm`、`image inspect`）の出力は、`Output` に流さない（`Stop` の中の `rm -f` は、`Done` の後に動く）。`hub.Run` は、これを根拠に、`Stop` が戻った後で `Redactor.Writer` を `Close` する。受け側の `Redactor.Writer` も、同時の `Write` に耐える（§2.2）。両側で守るのは、片方の実装が変わっても、値をまたいだ書き込みが伏せられずに出ることがないようにするため。
- ready の `GET` は、redirect をたどらず、proxy の環境変数を使わない。`ReadyAnyStatus` が false のときは、200 だけを ready とする。子が終わっていたら、その時点で `StageExited` で失敗する。成功した応答の後にも、子が終わっていないかをもう一度見る（§5.1）。
  - C は ready の確認に `http.Client` を使わず、新しい接続に自分で `GET` を書く（PR #12）。`http.Transport` は、相手がリクエストより先に送ったバイト列を、標準の `log` に引用つきで出すため（D34。§6.3）。**ready の確認の URL は、`readyTarget` が `url.URL{Scheme, Host, Path}` で組み立てる**（D41。オーケストレーターの判断、2026-11-30。PR #18 で実装済み。`internal/upstream/upstream.go`。C の最初の実装（PR #12）は、`base + ReadyPath` の文字列をつないで parse していた）。理由: 文字列をつないで parse する作りだと、`!`、`'`、`(`、`)`、`*`、`[`、`]` を含むパスで、転送（D。`URL.Path` に入れる）と ready の確認が送るバイト列が違った（PR #19 のレビューで判明）。`%` を config で断る D36 は、そのまま残す。ready のエラーの文言も固定の語だけ（`timed out`、`connection refused`、`got no valid HTTP response`、`answered with status N`）で、net/http の文言（URL や相手が送ったバイト列を引用する）は使わない。
  - 接続の EOF と reset は、ready の前は「待って繰り返す」として扱う（Docker Desktop の port の転送は、コンテナの中で誰も listen していないとき、接続を受けてすぐ閉じると思われる【推測】。偽の `docker` ではこの形は出ない。§5.3、§9.3 の F）。
- **spec を、ログ、エラー、`%v` に入れない。** `Env` は表示で名前だけになる【実測】が、これは保険で、規則は「渡さない」。`Env` の表示の限界（ポインタに合わない verb で値が出る）は §2.2 の `Env` のコメント【第1波の実測。PR #12】。ログに出してよいのは、実行ファイルのパス、`Args` の数、image、コンテナ名、port、`Env` の名前（§4.2 の冒頭の「出してよい」の範囲。出さない実装も決まりに反しない。F は image も出さない）。**`Args` の中身は出さない**（`${secrets.X}` は `args` に書けないが、token を直接書いた `args` は config を通る。PR #8。C は `Args` を出していない）。`Options.Output` に来る子の出力を、`upstream` は自分のログやエラーに写さない（伏せるのは `hub.Run` が渡す writer の役目。§4.2）。
