# M1（hub 単体）の設計メモ

M1（README §12）を複数のワーカーで並行して実装するための基準。実装のワーカーとレビュー役は、§2 の宣言と規則を package 間の契約として扱う。契約を変える必要が出たら、実装の前に報告する。

- 作成: 2026-11-27。PR #6 のレビュー（2回と、差分の確認）と、ユーザーの決定（J1〜J8、2026-11-28 の U1、U2）を受けて改訂した。前提は README §3〜§8、§10（D1〜D20）、§14、調査メモ、`docs/test-doubles.md`。
- **2026-11-30 の改訂（第1波の後）:** 第1波の6本（P、A、B、C、D、E。PR #7〜#12）のレビューで分かった直しと、main に入ったコードとの食い違いを入れた。§2.2 の宣言のコメントは、main のコード（`6b5b93b`）の doc comment の契約に合わせた。あわせて、ユーザーが 2026-11-30 に決めた点（U3〜U7）、オーケストレーターが第1波で決めた点、新しい設計判断 D34〜D42 を入れた（§10.1、§10.2）。**メモとコードが食い違うときは、レビューを経た main のコードが正しい。** この改訂の途中で未決だった3点（`image` などの NUL、`path` の `%`、`Template` の表示）は、オーケストレーターが決めた（D35、D36、§3.1）。config の2点を入れるのは A の後追いの `m1-config-followup` で、それが入るまで main の config は通す。
- **2026-11-30 の改訂（M1 の実装の完了後）:** M1 の実装の PR（#7〜#23）がすべて main に入った後に、「実装中」「まだ」「H が広げる」のような途中の状態の記述を、main のコード（`f41052a`）に合わせて、いまの状態に直した。§2.2 の宣言は、main の `go doc -all` と名前ごとに比べた（F、G、H は §2.2 にない公開の名前を足していない。直したのはコメントだけ）。最後の PR（#21 の H、#23 の I）で決まったことを、§7、§8、§9.3 と、新しい設計判断 D43〜D50（§10.2）に入れた（README §10 に入れない細部は、§10.1 の第3波の表に番号なしで残した）。ユーザーが 2026-11-30 に決めた2点（SIGHUP で止まる、終了コード 2 の扱い）は §10.1 にある。D42 の文面は、`GORACE` を子に渡す PR #25（`m1-race-children`）のできあがった形に直した（§8）。§9 は経緯の記録なので、PR の番号と結果を添えるだけにした。
- **2026-12-01 の改訂（D51）:** ユーザーの決定（hub は、リクエストの本文を最後まで受け取ってから upstream に渡す。上限は 64 MiB）を、実装の PR（`m1-hub-buffer-body`）が §6.2、§6.3、§8、§10.1、§10.2、§11.2 に入れた。前の版の「本文は読まない」「本文の上限は hub では設けない」は、この決定で変わった。
- **2026-12-01 の改訂（D52）:** exec の port の窓について、守りが効く範囲を実際より広く書いていた記述を、PR #31 のレビューとその後の確認の実測に合わせて直した（§5.1、§6.3、§11.2）。当時の記録（§10.1 の J8、§10.2 の文面）は変えずに、注を足した。D52 の行を、§10.1 と §10.2 の表に足した。受け入れ（J8、D28）は変えていない。
- **2026-12-01 の改訂（D53）:** ユーザーが、port の窓を閉じる手（listener の持ち主の確認。実装は M2 の最初の PR）を決めた。§5.1、§10.1、§10.2、§11.2 に入れた。実装が入るまでは、受け入れ（J8、D28）のまま。
- **2026-12-10 の注（M4 の P5。`docs/design/m4-github-e2e.md` §0.7 の K3、K7、K9）:** 元の文は変えずに、「**注（2026-12-10。M4 の P5）**」で始まる行だけを足した。足したのは、M3 で入ったこと、決まったことの注（M3 を未来形で書いた所。M3 の PR と README §10 の D の番号。M3 での扱いの一覧は `docs/design/m3-lifecycle.md` §0.3 の M1-1〜M1-13、PR の番号は同 §12.1）、413 の注を D70 の後の言い方に合わせた注（§6.3、§11.2）、debug のログのメソッドとパスが固定の語になったことの注（§6.2）。§10 の決定と README への反映の表（当時の決定の記録）には足していない。
- 印: **【実測】** はこのメモの作業で試したこと。**【レビューの実測】** は PR #6 のレビューと再レビューが試したこと（条件はどちらも §11.1）。**【第1波の実測】** は、PR #7〜#12 の作者かレビュー役が試したこと（どの PR かを添える。条件は各 PR の本文とコメント）。**【推測】** は試していないこと。**（J1）** などは、ユーザーが 2026-11-27 に決めた点（§10。すべて、このメモの推奨どおり）。**（U1）**、**（U2）** は、2026-11-28 に決めた点、**（U3）**〜**（U10）** は、2026-11-30 に決めた点（どれも §10.1）。印のない細部は、合意済みの方針の範囲内でここで決めたもの。

## 1. 範囲

完了条件（偽 upstream に `initialize` → `tools/list` → `tools/call` が hub 経由で通り、注入したヘッダが届く）を満たす最小の形にする。後のマイルストーンの分は、受け口だけを置く。

| 項目 | M1 でやること | 後に送るもの |
|---|---|---|
| 入口 | `hub.Run(ctx, RunOptions)` と、前景で動く最小の `hub` サブコマンド（J1） | `--key`、detach、relay からの起動（M2） |
| config | 全キーを読み、検証する（`[lifecycle]` も） | `idle_timeout` を使うのは M3。relay が key を計算した内容を hub に渡す口は M2 |
| socket | 渡されたパスに 0600 で listen する。既にあればエラー | パスの決定、state dir、lock、stale の掃除（M2） |
| idle | `Server.Activity()`（入口の確認を通った最後の `/mcp` のリクエストが来た時刻、応答中の数。§6.3）を公開するだけ | タイマーと終了。`last` を終わった時刻でも動かすかを決める（M3。§6.3） |
| 停止 | `ctx` の取り消しで、転送をやめ、upstream を止めてから戻る。CLI は SIGINT と SIGTERM を `ctx` につなぐ（J1）。SIGHUP も足した（D43。§7） | hub が kill -9 されたときの孤児の掃除、復旧（M3） |
| PATH の補完 | しない。hub の子プロセスの解決は、すべて渡された環境で行う（§2.1） | 補完の実装と、その形（M3、D20）。relay の側の解決（M2） |
| ログ | `*slog.Logger` を受け取る。CLI は stderr に出す。hub 自身が書くものに、upstream が決められるバイト列を出さない。CLI は、標準の `log` の出力先を、中身を出さない writer に向ける（D34。§6.3） | `hub.log`、`meta.json`（M2、M3） |
| コンテナの label | `mcp-repo-relay.server=<name>` | key の label（M2。孤児を探すのは M3） |
| D14 | 何もしない（本文を解釈しない。D51 で本文を最後まで受け取るようになったが、中身は見ない）。`Mcp-` で始まるヘッダは通す | `server/discover` の扱い（M2、relay） |

**注（2026-12-10。M4 の P5）:** 上の表の「M3」の分は、M3 で次のようになった（`docs/design/m3-lifecycle.md` §0.3）。idle での終了は PR #75 で入り、`last` は、要求ごとに来た時刻と終わった時刻の遅いほうの最大になった（D94。時計は D84）。kill -9 の後の孤児は、プログラムが消さず、手がかりを記録して知らせるだけにした（D76。記録と知らせは PR #74、#76、#77、#79）。PATH の補完は、cli の入口で、自分が使い子に渡す環境を組み立てる形で入った（PR #73。D92）。記録は `meta.json` と `leftovers` で、`hub.pid` は作らない（PR #76、#77。D95、D93）。`hub.log` は M3 では回転せず、`ps` と `doctor` が大きさを出す（D78。PR #79）。key の label の付いたコンテナは、`doctor` が記録と照らして知らせるだけで、消さない（PR #79。D76、D97）。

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

### 2.2 宣言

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

### 2.3 `procenv.LookPath` の規則

- `name` が `/` を含む: 絶対パスなら、そのファイルを下の条件で確かめて返す。絶対パスでなければ `ErrRelativeName`。
- `name` が `/` を含まない: `env` の PATH（`Get` と同じく、最後の `PATH=`）を `:` で分け、順に `<要素>/<name>` を確かめる。**空の要素と、絶対パスでない要素は無視する**（`.` として扱わない）。hub の cwd は repo root になるので、PATH に `.` や空の要素があると、リポジトリに置かれた `op` や `docker` を実行しうるため（Go の `exec.LookPath` が `ErrDot` を返すのと同じ理由）。
- 実行できる条件: `os.Stat`（symlink はたどる）が成功し、フォルダではなく、mode の実行ビットがどれか立っている。返すのは `filepath.Join(<要素>, <name>)`（`.`、`..`、重なった `/` は字句的に畳む。`os/exec` と `opmock.Resolve` と同じ）で、symlink は解かない。絶対パスの `name` は、渡されたとおりに返す（畳まない。どちらも hub がそのまま実行するので害はない）。要素が絶対パスかどうかは、畳む前の要素で決める（PR #7）。
  - `Join` にする理由: `opmock.Resolve` と同じ綴りを返すので、D20 の事前の確認（`RequireFirstInPath` は文字列で比べる）が、`LookPath` の結果をそのまま予言する。symlink ごしの `..` を含む要素では、畳まない解決（shell、`execvp`）と解決先が変わりうる（§11.2）。
- `name` が空のときは、`ErrNotFound`。`/` を含まない `name` で、PATH がないとき、PATH が空のときも、`ErrNotFound`（絶対パスの `name` は、PATH を見ないので、PATH がなくても上の条件で確かめて返す）。
- `CleanPath` は、同じ規則で PATH の値を作り直す（空と相対の要素を除き、残りの順番は保つ。残る要素の綴りは変えない）。`PATH=` が複数あれば、最後のものを元にして、その位置に1つにまとめる。除いた要素は、元の順番で `removed` に入れる（空の要素は `""`。同じ要素が2回あれば2回）。
- **`PATH=`（空の値）は、空の要素が1つあるとみなす**（`:` で分けると要素が1つ。`PATH=:` は2つ）。`clean` は `PATH=` のまま、`removed` は `[""]` で、§2.1 の warn の行が出る（値は変わらない）。この場合に限り、`CleanPath` は `removed` について冪等でない（`PATH=.::bin` は `PATH=` になり、それをもう一度通すと、また `removed` が `[""]`）。`hub.Run` は1回しか呼ばないので、困らない。こう読む理由: 子の側も空の PATH を「空の要素が1つ」（cwd）として扱うので、「子に `PATH=` が渡るなら、必ず warn の行がある」が例外なく成り立つ（PR #7 の作者とレビュー）。
- 要素がすべて除かれたときは、`PATH=`（空の値）が残る。空の PATH を、子の側（shell や `execvp`）は cwd として扱う【レビューの実測】。PATH が空と相対の要素だけ、という隅の場合で、`CleanPath` に通す前より悪くはならず、warn の行（残った要素の数が 0）で分かる（§2.1、§11.2）。
- テスト: 絶対パスの要素だけからなる PATH では、`opmock.Resolve` と同じ結果になること。`opmock.Resolve` は空の要素を `.` として扱うので、空の要素と相対の要素は、別のテストで「無視されること」を確かめる。

### 2.4 `upstream` の規則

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

## 3. config（TOML）

parser は **`github.com/BurntSushi/toml` v1.6.0**。`go-toml/v2` v2.4.3 と同じ入力で比べた【実測】。どちらも外部の依存がなく、引用符つきのキー（`"X-MCP-Tools"`）の大文字小文字を保ち、キーと table の重複を構文エラーにする。BurntSushi を選ぶ理由は、型の誤りの扱いを自前にする下の形で、必要なもの（構文エラーの行番号）が `ParseError.Position` で足りること。

**parser の文言は、利用者に見せない。** BurntSushi のエラー文言は、引用符を付け忘れた値の先頭を含む（`T = QwErTyUiOpAsDfGh123456` で 16 文字が出る。数字だけの長い値と日付の形の値は全体が出る）【レビューの実測】。誤って貼られた raw token に引用符がない、という場面がこれに当たる。そこで、次の形にする。

1. `map[string]any` に decode する（型を指定しないので、型の誤りは parser からは出ない）。
2. エラーなら、`ParseError.Position.Line` だけを使い、問題を1件、`<file>:<line>: invalid TOML syntax` として返す。`ParseError.Message`、`ErrorWithPosition()`、`LastKey`、`Error()` は出さない。上の入力はどれも `ParseError` になり、行番号が取れる【実測】。`ParseError` でないエラーが返った場合も、同じ文言を行番号なし（`Line` は 0）で返し、parser の文言は出さない。`*Error` は parser のエラーを包まない（`errors.Unwrap` も `errors.As` も届かない。A のテストが固定している）。
   - 行番号は「parser が返す行」で、書いた行と合わないことがある【第1波の実測。PR #8】: 閉じていない複数行の文字列は、ファイルの最後の行になる。`"\`（引用符、バックスラッシュ、そこでファイルが終わる）は `Line` が 0 で、同じ形が3行目にあると2行目と報告される。どれも値は出ない。
3. 成功したら、map を自前でたどり、未知のキー、型（string、integer、配列、table）、§3.1 の検証を行って、問題をすべて集める。文言に値を入れない。

A は、次の種類の壊れた入力（値は作り物。本物の token の形と長さにしない）を fixture にし、どれも問題が1件で、行番号が parser の返す行と合うことと、エラーの全文に、値の 4 文字以上の部分列がどれも現れないことを確かめる。

- 引用符のない値: 英字と数字の並び、`github_pat_` で始まる値、16進の並び（**40 桁にはしない**。`docs/test-doubles.md` §3。A は 32 桁にした）、数字で始まる値、数字だけの長い値、日付の形、base64 の形（`+`、`/`、`=` を含む）
- `true` や `false` に続く裸の文字（`trueXXXX`）、配列の中の裸の値、inline table の中の裸の値
- 閉じていない文字列（basic、literal、複数行）、引用符の後ろのごみ
- キーの重複、table の重複、`=` のない行、キーだけの行
- NUL、不正な UTF-8、UTF-16 の BOM（A は、ファイルではなくテストの中のバイト列にした）

このうちいくつかで、parser の文言には値の一部か全体が出る【レビューの実測: 24 通りがどれも `ParseError` で、行番号が取れた】。A の 23 の入力では 8 種類だった（`ParseError.Error()` で測った【第1波の実測。PR #8】。前の版の「少なくとも 10 種類」は誤り）。

### 3.1 キー

| キー | 型 | 既定値 | 検証 |
|---|---|---|---|
| `upstream.kind` | string | 必須 | `"docker"` か `"exec"` |
| `upstream.image` | string | docker で必須 | exec では書けない。空でない。空白（Unicode の区分。`unicode.IsSpace`）なし、`-` で始まらない。NUL なし（D35。`m1-config-followup`、PR #19）。ほかの制御文字は見ない |
| `upstream.command` | string | exec で必須 | docker では書けない。空でない。`/` のない名前（PATH で探す）か絶対パス。相対パスは書けない（J3）。NUL なし（D35） |
| `upstream.args` | string の配列 | `[]`（書かなければ `Args` は nil） | `${port}` だけ使える。`[[upstream.args]]`（table の配列）は、要素ごとに型の誤り。要素に NUL なし（D35） |
| `upstream.port` | integer | docker で必須 | コンテナの中の listen port（1〜65535）。exec では書けない |
| `upstream.path` | string | `"/mcp"` | `/` で始まる。`?`、`#`、空白、制御文字なし（空白と制御文字は Unicode の区分。`unicode.IsSpace`、`unicode.IsControl`）。**`%` なし**（D36。`m1-config-followup`、PR #19。下の注）。`//` は通る |
| `upstream.ready_path` | string | なし | 同上。あれば `GET` が 200 で ready。なければ `path` への `GET` に HTTP の応答が返れば ready |
| `upstream.ready_timeout` | string（duration） | `"30s"` | 1s〜5m |
| `secrets.<NAME>` | string | - | NAME は `[A-Za-z_][A-Za-z0-9_]*`。値は `op://` か `env:` で始まる。どこからも参照されない secret はエラー |
| `inject.headers.<Name>` | string | - | Name は HTTP の token。大文字小文字を無視して重複なし。下の予約名は書けない。値の固定の部分は `CheckHeaderValue` を通す |
| `inject.env.<NAME>` | string | - | NAME は `[A-Za-z_][A-Za-z0-9_]*`。値に NUL なし。docker では `PATH`、`HOME`、`DOCKER_` で始まる名前は書けない（J3、§5.2）。exec では `PATH` も書けるが、子に渡す前に空と相対の要素を除く（D38。§2.1） |
| `lifecycle.idle_timeout` | string（duration） | `"30m"` | 正の値。M1 は読むだけ |

- 未知のキーと table はエラー。型は厳密に見る（`"X-MCP-Readonly" = true` はエラーで、`"true"` と書くよう案内する）。
- `upstream.kind` が不明かないときは、kind に依る検査（必須のキー、他方の kind のキー、docker の `[inject.env]` の名前、exec の `${port}`）を飛ばし、値の形だけを見る（A の実装）。
- **キーの名前は、secret として扱わない**（U5。ユーザーの決定、2026-11-30）。エラーの文言には、未知のキー、`[secrets]` の名前、検査に落ちた名前が出る（キーがないと、どこが誤りか分からない）。`=` の左に token を書いた場合も同じで、裸の token の形の名前は、ヘッダ名としても環境変数の名前としても検証を通る（`[inject.env]` の名前は、docker では `-e NAME` でコマンドライン引数に出る）。この挙動を受け入れ、README §7 に明記する（§10.2）。A のテスト（`TestTokenWrittenAsKeyName`）が、いまの挙動を固定している。
- **値に raw の token を直接書くのは、誤った使い方**（U6。ユーザーの決定、2026-11-30）。`[inject.headers]`、`[inject.env]` の値と `args` に直接書いた token は検証を通る（`config` は、ほかの文字列と区別できない）。hub 自身の出力（ログ、エラー）には、これらの値（token を書きうる値。範囲は §4.2 の冒頭）を出さない（`image`、`command`、`path` などは出してよい）が、upstream の子の出力を伏せる `Redactor` は、解決した secret しか知らないので、直接書いた token は伏せない。伏せる対象は広げない。README §7 に明記する（§10.2）。
- **`image`、`command`、`args` の NUL は、config の検証で断る**（D35。オーケストレーターの判断、2026-11-30）。理由: NUL を含む引数は exec で必ず失敗する。起動のとき（secret の解決と承認ダイアログの後）ではなく、config を読んだときに、場所（キー）つきで知らせる（fail-loud。§4.1 の「承認ダイアログより前に、直せる誤りをすべて出す」）。`[inject.env]` の値の「NUL なし」と同じ形。A の最初の実装（PR #8）は通していた（PR #8 のレビューが確かめた）。**A の後追いの小さな PR `m1-config-followup`（PR #19）で実装済み**（§9.3 の A）。
- **`path` と `ready_path` の `%` は、config の検証で断る**（D36。オーケストレーターの判断、2026-11-30。PR #19 で実装済み）。理由: `%` を書いた人が percent-encoding を意図したかどうか（`%2F` を `/` の escape として送るか、`%` という文字として `%252F` で送るか）を決めていない。hub の転送（D）は、`UpstreamPath` を書かれたとおりの文字列として `URL.Path` に入れ、`RawPath` を空にする（escape 前のパスとして扱う。`%` は送るときに `%25` になる）。決める前に通すと、意図と違うパスを黙って叩きうる。percent-encoding が要る upstream が出てきたら、そのとき意味を決めて緩める。GitHub のプリセットは `%` を使わない。G は、`path` と `ready_path` をそのまま渡すだけでよい（escape しない）。
  - 経緯: 決めた時点（第1波の main）では、`%` の読み方が2か所で食い違っていた。ready の確認（C）は、`http://127.0.0.1:<port>` の後ろに `ReadyPath` をつないで URL として parse し（`%` を escape として読む）、parse できない値（`/x%zz`）は `StageSpawn`、`/a%20b` は `/a%20b` のまま送っていた。`ready_path` がないときは `path` が ready の確認にも使われるので、`%` を含む `path` は、転送先と ready の確認先が別のパスになった。D41（PR #18）で、ready の確認の URL を `url.URL{Scheme, Host, Path}` で組み立てる形に変え、転送と同じ escape になったので、この食い違いは消えた。D36 は、上の理由（意味を決めていない）で残す（PR #20 のレビュー）。
- **`config.Template` に `fmt.Formatter` や `slog.LogValuer` は足さない**（M1。オーケストレーターの判断、2026-11-30）。理由: U6（直接書いた token は誤った使い方として明記し、守る対象を広げない）と同じ線。守りは、「`Template` などをログやエラーに渡さない」決まり（§4.2）と、G、H、I の漏れのテストで行う。レビューで漏れが見つかったら見直す。`Template.String()` の doc comment は、`m1-config-followup`（PR #19）が §2.2 のとおり「ログとエラーに出さない」に直した。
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
- timeout: 解決の全体で `SecretTimeout`（既定 90s。`hub.Run` が `ctx` に期限を付けて `Resolve` に渡す）。切れたら（取り消しでも）`op` の process group に SIGTERM。group の残りには、`KillGrace`（2s）の後か、`op` 本体が終わって出力を持つものがいなくなった時点の早いほうで、SIGKILL を送る。
  - **signal は B が自前で group に送る**（PR #10）。前の版の【実測: `cmd.Cancel` と `WaitDelay` で…】の仕組みは、猶予の後の kill が `Process.Kill`（`op` 本体だけ）で、§9.3 の「SIGKILL も group に」を満たせない。
  - SIGKILL の前に、group への signal 0 で残りを確かめる（ESRCH なら送らない）。group に member がいる間は id が使い回されないので、別のプロセスに届きうるのは、確かめてから送るまでの間と、group の外のものが pipe を持って `Wait` が戻らない間に group が先に空になった場合だけ（U3。§11.2）。
  - `op` 本体が SIGTERM ですぐ終わっても、TERM を無視して pipe を持たない子は、`op` が終わった時点で SIGKILL を受ける（猶予の残りはない。オーケストレーターの判断、2026-11-30。レビューの案 A）。**成功の経路（`ctx` が終わる前に `op` が終わった）では、group に何も送らない**（本物の `op` が補助のプロセスを残す作りかを確かめていない。M4。§11.2）。
  - `cmd.WaitDelay` は `KillGrace` + 1s（据え置き。オーケストレーターの判断、2026-11-30。縮める案は M4 で本物の `op` の所要を見てから）。group の外で出力を持つものがいるときだけ、これに当たる。
  - **期限切れから `Resolve` が戻るまでの最悪は、約 2×`KillGrace` + 1s**（既定で +5s。PR #10）。M2 の relay が hub の ready（health）を待つ時間は、docker の `image inspect`（最大 10s。§5）+ `SecretTimeout` + 2×`KillGrace` + 1s + `ready_timeout` より長くする（README §6.2 の例の 120 秒では余裕がない。§10.2）。起動に失敗した hub が終わるまで待つなら、後始末の上限（exec は `StopGrace` + 10s、docker は `StopGrace` + 30s。D37）も足す。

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

- `Detail` は stderr の最後の1行を、制御文字を空白に置き換えて 300 文字に切ったもの。表示専用。テストは `Kind` と `ExitCode == 1` を見て、`Detail` は `opmock.Msg*` を含むことだけを確かめる（モックの使い方の誤りは終了コード 64 なので、ここで見つかる）。同じ wrapper を使う別のリポジトリのトラブルシュート表との突き合わせは、このリポジトリからは読めないので M4 に残す。
- **`Detail` は `Error()` に入らない**（§9.2 の「子の出力をエラーの文言に入れない」のとおり。`Detail` は伏せられない）。そのため、**`hub.Run`（G）は、`errors.As` で `*secret.Error` を取り出し、`Kind == KindFailed` なら、error のレベルで1行出す**（属性は、secret の名前、終了コード、`Detail`。名前は G に任せる。`Ref` は別の属性にしない。§4.2）。そのあと `PhaseSecrets` で返す。この行は、下の `ctx` の確認の後に出す（止められた結果の失敗では出さない。PR #17）。CLI の既定のレベル（§7）で利用者に見える（PR #10）。**`Detail` に形の正しい `op://` の参照が出うることは受け入れる**（D39。オーケストレーターの判断、2026-11-30。PR #17 のレビュー）: op のモックの not found の文言も、本物の `op` の文言（`docs/manual-test.md` の #7）も参照を引用する。参照は secret ではなく、`Error()` も同じ参照を出す。`Detail` を作るのは `OpProvider` の `KindFailed` だけで、`op` は `Check` を通った参照でしか起動しないので、`env:` の名前や値、貼り間違えた token が `Detail` に入る経路はない。`Detail` は `op` の出力で伏せられない（失敗したときには値が分からない）が、表示専用の値として、この1行にだけ出す（§9.2）。
- **`Kind` は、`op` が終わった時点の結果で決まる。** `ctx` が終わる前に `op` が終わっていれば、`ctx` がその後に取り消されても `KindFailed` などになる。そのため、`hub.Run` は、`PhaseSecrets` に振る前に `Run` の `ctx`（`SecretTimeout` を付ける前のもの）を先に見て、終わっていれば取り消しとして扱う（表の「nil で戻る」。PR #10）。

### 4.2 secret を出さないための作りと、受け持ち

**hub 自身が書くもの（ログ、エラー、hub が返す応答）に出す値の範囲**（このメモの中の正本。オーケストレーターの判断、2026-11-30。PR #16 のレビューの案 A）。§2.4、§3.1、§7、§9.2 と、README §7 に写す文面（§10.2）は、この定義に従う。

- **出さない**（token を書きうる、または含みうる値）: `[inject.headers]` と `[inject.env]` の値（原文も、展開した後も）、`args` の各要素（原文も、展開した後も）、解決した secret、`env:` の参照の名前、upstream が決められるバイト列（D34）。形の誤った参照も出さない（貼り間違えた token でありうる。下の表）。
- **出してよい**: `image`、`command`（解決したパス）、`path`、`ready_path`、port、timeout の値、コンテナの名前、キーの名前（U5）、形の正しい `op://` の参照（secret のエラーと `Detail`。§4.1）、件数。`image` や `command` に token を書く使い方は想定しない。
- 出してよいものを出さない実装（PR #18 の F は image もログに出さない。G は `command` をエラーに入れない）は、この決まりに反しない。H の案内文の「`docker pull <image>` を実行する」は、そのまま（§7）。

| 決まり | 受け持つ package |
|---|---|
| `Value` は値を関数の中に持つ。string の field だと、非公開の field として入れ子になったときに `%v` で値が出る。関数ならアドレスしか出ない【実測】 | `secret` |
| `Reveal()` を呼ぶのは、`hub.Run` の中の関数1つだけ（G の実装は `lookup.all`。注入するヘッダと `[inject.env]` の展開の両方に使う。展開後のヘッダの値は1回だけ作って `CheckHeaderValue` を通し、`Inject` の closure の中にだけ持つ。前の版の「2か所」と効果は同じ。PR #17） | `hub.Run` |
| `Reveal()` した後の値を持つもの（`ExecSpec`、`DockerSpec`、`Env`、注入するヘッダ）を、ログ、エラー、`%v` に入れない（§2.4）。`[]string` のままだと `%+v` で値が出る【レビューの実測】ので、`upstream.Env` は表示で名前だけにする【実測】 | `upstream`、`hub` |
| upstream の出力は、`Redactor.Writer` を通してからログに書く。`hub.Run` が `red.Writer(ログへ書く writer)` を作って `Options.Output` に渡し、`Upstream.Stop` が戻った後に `Close` する。同時の書き込みは、両側で防ぐ（§2.4）: `upstream` は stdout と stderr に同じ writer を渡して `Done` の後は書かず、`Redactor.Writer` は同時の `Write` に耐える | `hub.Run`（つなぐ）、`upstream`（書き方）、`secret`（行に組み立てて伏せる） |
| エラーには、secret の名前、参照、ヘッダ名だけを入れる。**参照は、形の正しい `op://` だけ**: 形の誤った参照と、`env:` の参照は、エラーのどの `Kind` にも写さない（`env:` の後ろに token を貼り間違えると、変数の名前の形として通るため。オーケストレーターの判断、2026-11-30。PR #10。前の版の「参照を入れてよい」を `env:` について狭めた）。`Error.Ref` は生のまま持つので、`Ref` を別の属性としてログに出さず、`*secret.Error` を `%#v` で出さない | 全部（`Ref` の扱いは `hub.Run`） |
| `*config.Config`、`config.Pair`、`config.Template`、`[]config.Template` を、ログ、エラー、`%v`、`%#v` に渡さない（値に token が直接書かれていることがある。U6）。`Template.String()` もログに出さない。個々の欄を出すときは、この節の冒頭の「出してよい」に当たるものだけ（`Kind`、`Image`、`Command`、`Port`、`Path`、`ReadyPath`、timeout、secret の名前、ヘッダ名、env の名前、件数。PR #8） | `hub.Run`、CLI |
| **upstream が決められるバイト列（応答の中身、upstream が送ったヘッダ、それを引用する Go のエラーの文言 `err.Error()`）を、hub 自身が書くもの（ログ、エラー、hub の応答）に出さない。`Redactor` には頼らない**（D34。§6.3） | `hub`（Server、`hub.Run`）、CLI |
| 展開後のヘッダの値を `config.CheckHeaderValue` に通す。だめなら `PhaseSecrets`（切り詰めない） | `hub.Run` |
| 引数に secret を出さない（`args` での `${secrets.X}` を断る、docker は `-e NAME`） | `config`、`upstream` |
| **`Redactor` に渡すのは、解決した secret（`Resolver.Resolve` の値）だけ。** 展開した後の注入ヘッダの値や環境変数の値は入れない（U6。ユーザーの決定、2026-11-30。PR #9 のレビューと D の PR の本文は G に「入れる」よう申し送ったが、採らない。`X-MCP-Tools` の tool 名なども伏せられて、ログが読みにくくなるため）。config に直接書いた token は伏せられないので、誤った使い方として README §7 に書く | `hub.Run` |

**漏れのテスト**（ログの全文と、エラーの文字列の全文に、ダミーの token のどの部分列（8 文字以上）も現れないこと）は、成功の経路だけでなく、失敗の経路にも置く。

| PR | 置くテスト |
|---|---|
| A | §3 の壊れた入力と、raw token を `[secrets]` や `[inject.headers]` に直接書いた入力（構文は正しい）で、エラーに値が出ない（済み） |
| B | `Value` を fmt の各 verb、slog（text と JSON）、`encoding/json` で出す。`op` の失敗、時間切れのエラー。`Redactor.Writer` に、値の途中で切れた書き込みを渡す。`env:` の後ろの token の形の名前（済み） |
| C、F | `Env` に token を入れて、spawn の失敗、ready の時間切れ、ready の前の終了、運転中の終了を起こす |
| D | `Inject` が token を入れた状態で、正常、502、503、404 を起こす。upstream が、受け取った `Authorization` を壊れた応答に入れて返す（生の TCP。`TestBrokenResponses`）（済み） |
| G、H | 完了条件のテスト（成功）と、secret の解決の失敗、upstream の起動の失敗。**検証を通る config の、ヘッダの値と `args` にダミーの token を直接書いた場合**（`Redactor` は知らない値なので、防げるのは「出さない」だけ。PR #8） |
| I | hub のプロセス（CLI）を相手に、upstream の役が idle の接続に余分なバイト列（ダミーの token 入り）を書き、hub の stderr に出ないこと（D34。§8） |

## 5. upstream の起動と監視

| | exec | docker |
|---|---|---|
| 起動 | `<絶対パス> <args>`。cwd は `Dir` | `docker run --rm --pull=never --name <n> --label k=v ... -p 127.0.0.1::<port> -e NAME ... <image> <args>`。attached（`-d`、`-i`、`-t` なし）。label と `-e` は名前順 |
| port | `hub.Run` が `PickLoopbackPort` で取り、`${port}` で渡す | Docker が選ぶ。`docker port <n> <port>/tcp` を 100ms おきに呼び、`127.0.0.1:<p>` の1行だけを受け付ける。コンテナができる前は終了コード 1【実測】なので、`ReadyTimeout` まで繰り返す |
| 環境変数 | `Env` がすべて。`hub.Run` は、§2.1 の `env` のうち `PATH`、`HOME`、`TMPDIR`、`USER`、`LANG` と、`[inject.env]` だけを入れる（J7。同じ名前は `[inject.env]` が勝つ）。重ねた後の `PATH` にもう一度 `CleanPath` をかける（D38。§2.1） | §5.2 |
| ready | ready の URL に `GET`。100ms おき、1回 2s、全体で `ReadyTimeout`。子が終わっていたら、その時点で失敗。時間切れのエラーの `last attempt` は、**期限の前に終わった最後の試み**のもの（期限で切れた試みは、それより前の試みのエラーを上書きしない。前の試みがなければ、切れた試みのもの。2026-12-01。下の注） | 同じ（`docker run` が終わっていたら失敗）。接続の EOF と reset は「待って繰り返す」（§2.4） |
| 停止 | group に SIGTERM → `StopGrace` → group に SIGKILL。子が先に終わっていても、group に残りがないことを確かめる | `docker stop -t <秒> <n>`（秒は `StopGrace` の切り上げで、1 以上）→ `docker run` の終了を待つ → **どの経路でも、最後に `docker rm -f <n>`**（終了コード 0 が「いない」の確認。§2.4） |
| 異常終了の検知 | `cmd.Wait` | `docker run` の終了【実測: `docker stop` で、attached の `docker run` はコンテナの終了コードで終わり、`--rm` でコンテナが消える】。125 は docker 自身の失敗【実測: image がない】 |
| ログ | stdout と stderr を `Options.Output` へ | 同じ（コンテナの出力と、docker のエラー） |

- attached にする理由: 1つのプロセスで、終了の検知、終了コード、ログが揃う（`docker wait` と `docker logs -f` が要らない）。
- `--pull=never`（J4）: image がなければ 125 で失敗する【実測】。その前に `CheckDockerImage`（`docker image inspect <image>`。あれば 0、なければ 1。digest 指定でも同じ。daemon に届かない場合も 1【レビューの実測】）で確かめるので、案内は「image が手元にないか、Docker が動いていない。`docker pull <image>` を実行する」になる。
- コンテナ名と label は `hub.Run` が作って `DockerSpec` に入れる。名前は `mcp-repo-relay-<Name>-<乱数8桁の16進>`、label は `mcp-repo-relay.server=<Name>`。`upstream` は名前を作らない（検証はする。下の F の検証の行）。H（PR #21）の実装: 乱数は `crypto/rand` の 4 バイト（D50）。名前は、image の確認（§7 の 4）の前に1回だけ作る。乱数の部分が既存のコンテナと衝突すると（2^-32）、`docker run` は 125 で失敗し、起動の失敗の後片づけの `rm -f <name>` が相手のコンテナを消す。確率から見て受け入れた（PR #21 のレビュー。key の label を足す M2 で思い出す）。
- **`${port}` と、コンテナの側の port（`-p 127.0.0.1::<port>`）は、どちらも `upstream.port`**（D49。H の実装）。hub は `args` を読まない（フラグの名前を知らない。§3.3）ので、`args` に `--port` を書くなら `${port}` で書き、`upstream.port` と揃える。食い違うと、本物の upstream は公開していない port で listen し、ready にならないまま `ready_timeout` で `StageReady` になる見込み（偽物は、起動の時点で終了コード 2 で断り、`StageExited` になる。§5.3）。`StageReady` で失敗したときだけ、hub は固定の案内を足す（D49。§7）。
- `docker port`、`docker stop`、`docker rm`、`docker image inspect` は、1回 10s（`stop` は grace + 10s）の期限で動かす。後始末の中では、さらに後始末の全体の期限（`StopGrace` + 30s。D37。§2.4）の残りで切る。
- **port の待ち（`docker port` の繰り返し）と ready の待ちは、`ReadyTimeout` の1つの予算を分け合う**（F の実装。PR #18。メモの前の版は書いていなかった）。
- **ready の時間切れのエラーは、原因を消さない**（2026-12-01。オーケストレーターの判断。fail-loud の一部）。全体の期限は、試みの途中か、100ms の待ちの途中に来る。前の版は、試みの途中に来たとき、期限で切れた試みのエラー（`timed out`）が、それまでに分かっていた原因（`answered with status 401` など）を上書きしていた。起きる確率は、1回の試みの時間 ÷（100ms + 試みの時間）ほど（CI の回は試みが約 1ms で約 1%、30ms 遅れて答える server では 13〜26%【実測】）で、`ReadyTimeout` を延ばしても下がらない【実測。CI（PR #32 の run 46663876946）で `TestDockerReadyStatus/only_200_is_ready` が1回落ちた原因】。いまは、期限の後に終わった試み（試みの上限は期限の残りなので、期限で切れた試みは期限より前には終わらない）は、ready でない結果なら、期限の前に終わった試みのエラーを上書きしない（`waitReadyWith`）。期限の前に終わった試みがなければ、切れた試みのエラー（`timed out`）になる。
  - 変わらない点: 期限の後に成功した試み（200。`ReadyAnyStatus` なら任意の HTTP 応答）は、前の版と同じく ready になる（成功の判定が期限の判定より前にある）。捨てるのは、期限の後に終わった試みの ready でない結果だけ。
  - 引き換え: 期限の前に終わった古いエラーが、その後の、より先まで進んだ試みより後まで残りうる。たとえば、はじめは listen しておらず（`connection refused`）、期限の近くで接続は受けるが答えない upstream では、エラーは `connection refused` になる（前の版は `timed out`）【PR #34 のレビューの実測: 期限 1s、300ms の後は接続を受けるが答えない listener で、PR は `connection refused`、main は `timed out`】。残りうるのは、upstream の様子が期限の前の min(`ReadyTimeout`, 2s) の内に変わった場合だけ（1回の試みの上限は 2s なので、それより前に始まった、接続できたが答えない試みは、期限の前に `timed out` で終わり、そちらが残る。コードを読んだ）。既定の 30s では最後の 2s だが、下限の `ready_timeout = "1s"` では全体になる。exec では D49 の port の案内が付かないので、「listen していない」「port が違う」と読まれうる。docker では、公開した port の手前の proxy が接続を受けるので、起きにくい見込み（本物の Docker では確かめていない。M4）。
  - 採らなかった変形: 前の試みのエラーを返すときに、「その後の試みが期限で切れた」ことを固定の語で併記する（PR #34 のレビューの推奨 2）。M1 では足さない。M4 で本物の upstream の起動の遅さを見て決める。
  - 同じ形の上書き（期限で切れた試みが前の結果を上書きする）は、`docker port` の待ちと `docker rm -f` の繰り返しにもある（直していない。文言を見るテストもない。StagePort の文言を見るテストを書くときに思い出す）。
  - あわせて、dial の期限切れを `timed out` に分類する: 期限が来たとき、poller の `os.ErrDeadlineExceeded` が `ctx` の終わりより先に返ることがあり、これは `context.DeadlineExceeded` ではないので、前の版は `got no valid HTTP response` と誤って名付けていた【実測。go1.26.11、Linux と macOS】（`readyFailure`）。
  - メッセージの `last attempt` という語は変えていない（exec と docker の両方の文言で、期限の前に終わった最後の試み、という意味になる）。
- `upstream`（F）は、`Name` が空かを見るだけでなく、起動の前に、コンテナの名前の形、image、label のキー、`ContainerEnv` の名前も検証する（PR #18。config の検証と食い違わず、config を通った値がここで落ちることはない）。

### 5.1 exec の port の取り合い（J8）

空きを取ってから upstream が bind するまでに、ほかのプロセスが同じ port を取ると、hub はその相手に、注入したヘッダ（raw の token）を付けて転送しうる。相手は別のユーザーのプロセスでもよい。

**2026-12-01 に、下の「対策」と「残る危険」を訂正した**（PR #31 のレビューとその後の確認での実測。README の D52）。前の版は、「子が生きたまま bind に失敗した場合」だけが残り、終わった後の転送は「子の終了を検知したら転送をやめる」ことで防げる、と読めた。どちらも、守りが効く範囲を実際より広く書いていた。

- 対策（main のコード）: ready の条件に「子が生きていること」を入れる（ready の確認が成功した後にも、子が終わっていないかを見る。`waitReadyWith`）。`UpstreamDone` が閉じた後（子の終了を検知した後）は転送しない（§6.3）。hub 自身が止めるときは、`Drain` の後に upstream を止める（§6.3）。再試行はしない（bind の失敗とほかの失敗を、文言を読まずに区別できない）。
- 残る危険（起動のとき）:
  - 起動の直後の子は、まだ bind を試しておらず、生きている。その間に、ほかのプロセスが port を取って ready の確認に 200 を返すと、hub は ready になる。`ready_path` が空なら、どの status の HTTP 応答でも ready になる（§3.1。`run.go` が `ReadyAnyStatus` を立てる）。
  - その後、子が bind に失敗して普通に終わっても、終了を検知するまでに来た要求は、注入したヘッダつきで相手に届き、相手の応答はそのままクライアントに返る（応答を偽れる）。子が bind に失敗して生き続ければ、届き続ける。
  - 外の相手（子の起動を見てから port を取る相手）にとっては、起動の遅い upstream ほど狙いやすい（相手が bind してから、次の ready の確認（100ms おき）までに、子が bind に失敗しない場合）。ただし、起動の速い upstream なら安全、とは言えない。速い子では、結果が ms の単位の差で入れ替わる（多くが起動の失敗になる条件も、ほとんど届く条件もある）。子の起動の前に port を取る順番は、外の相手には作りにくい（hub は空きを選んだ直後に子を起動する。port を前もって予測できるかは確かめていない）が、偶然の衝突（ほかのプロセスが、たまたま同じ port を先に取る）では起こりうる。
    - 【PR #31 のレビューの実測（Linux と macOS、各 10 回）】子の起動の前に取った場面（テストの hook で作った順番）は 10/10 で届いた。子の起動を見てから 1ms おきに bind を試す場面では、速い子（数 ms で bind する）は 0〜1/10（残りは起動の失敗）、約 400ms 後に bind する子は 10/10。
    - 【調査メモ（`docs/investigation/m1-port-window.md`）のレビューの実測（2026-12-01）】同じ場面（子の起動を見てから 1ms おきに bind。いまの hub と同じ守り）で、Linux では、`go test` から動かすと 0/10（起動の失敗 10）、同じコードのテスト用バイナリを bind mount の上から実行すると 10/10、50 回で 49/50 届いた。子の起動から listen までの中央値は、それぞれ 3.2 ms と 4.0 ms（この差が入れ替わりの原因というのは推測）。macOS では 10/10 届いた（その子の起動から listen までは、相手なしの測定で中央値 5.5 ms、最大 11.6 ms。macOS で届く理由は分かっていない）。
  - `${port}` を `args` に書くと（§3.2 の exec の例の形）、port は引数に出て、他のユーザーから見える。この Mac では、`ps` で他のユーザーの引数が見えた【PR #31 のレビューの実測】。Linux の `/proc/<pid>/cmdline`（`hidepid` がなければ読める）は、読んだだけ。`[inject.env]` だけで渡す形もある（§3.1）が、それで port がほかのユーザーから隠れるとは限らない（listen している間の port については、下の docker の項）。
  - M2 の relay は、hub が ready になった直後に `initialize` を送る見込み（README §4.3）なので、場面が成り立てば、ほぼ確実に当たる（PR #31 のレビューの見立て。ready の直後に1つ送る場面で 10/10）。
- 残る危険（運転中・終了のとき）:
  - upstream が port を手放してから（終わる、または listener を閉じる）、hub がその終了を検知する（`UpstreamDone` が閉じる）までの間、新しい接続は、その port を取った相手に張られる。届く要求には注入したヘッダが付き、相手の応答はクライアントに返る。keep-alive の接続は守りにならない（子が接続を閉じれば、次の要求は新しく dial する）。
  - `UpstreamDone` が閉じるのは、`cmd.Wait` が戻った後（子が終わり、出力の pipe が EOF になった後。ほかのプロセスが pipe を持っていれば、子の終了から `WaitDelay` の後）。
  - 窓の長さ【PR #31 のレビュー役の追加の確認の実測（2026-12-01。PR のコメントの外）。Linux と macOS、各 10 回。相手は 200µs おきに bind を試し、クライアントは 2ms おきに POST】: 子が listener を閉じてすぐ終わる場合は数 ms（届いたのは 4/10。listener を閉じてから終わるまでの時間も足される）。孫が出力の pipe を持ったまま残る場合は約 500 ms（`WaitDelay`。10/10。孫が port も持っていれば、port は空かない）。子が listener を閉じて生き続ける場合は、子が終わるまで（1 秒生き続けた場面で 10/10）。hub に、listener が閉じたことを知る手段はないので、上限はない（コードを読んだ）。listener を閉じてから終わるまで待つ upstream（graceful shutdown の待ち時間）は、この形になる（追加の確認の見立て）。
  - 相手には、port を知っていて、bind を試し続けることが要る。費用は小さい（追加の確認の見立て）。
  - hub 自身が止めるとき（signal、`ctx` の取り消し）は、`Drain` が先なので、窓はない（コードを読んだ。同じ追加の確認の実測で 0/10。Linux だけ）。
- docker:
  - 起動のとき: hub は自分で port を選ばず、`docker port` が `127.0.0.1:<p>` を返すまで port を知らない（コードを読んだ）。Docker が、公開した host の port を、`docker port` が返す前から持ち続けるなら、当たらない。この前提は、本物の Docker では確かめていない（M4 で確かめる。README §12 の M4）。
  - 運転中・終了のとき: hub は `docker run` の CLI の終了で気づく（コードを読んだ）。host の port が空いてから CLI が終わるまでの間があれば、同じ形の窓がある。本物の Docker では確かめていない（同じく M4）。偽の `docker` での結果は、偽物では `docker run` のプロセス自身が port を持つので、本物の窓の長さを表さない。コンテナの中の server が listener を閉じて生き続ける場合は、Docker が host の port を持ち続けるなら、当たらない見込み（確かめていない）。
  - host の port は、`docker run` の引数に出ない（`-p 127.0.0.1::<port>`。コードを読んだ）。相手がほかの手段で port を知りうるかは、確かめていない。listen している間の port は、引数を見なくても、listen 中の一覧からほかのユーザーにも見えうる（Linux の `/proc/net/tcp` は誰でも読める mode【PR #32 のレビューの確認。mode だけで、ほかのユーザーから見えることは試していない】。macOS は確かめていない）。そのため、README §7 は、引数に出ないことを docker を勧める理由にしていない。
- 閉じる手: M2 の設計の前に調べた（ユーザーの決定、2026-12-01。D52。調査メモは `docs/investigation/m1-port-window.md`）。前の版の見立ては「listener の持ち主の pid を調べるのは OS ごとの実装になり、fd を渡す方式は upstream の対応が要る」。
  - **ユーザーが決めた（2026-12-01。README の D53）:** listener の持ち主の確認で閉じる（調査メモの案 X、A1b'）。hub は、upstream の port で listen しているものが、hub が起動した upstream の process group のものかを OS に問い合わせる（ready のときと、接続を張るたび）。守る相手は「別のユーザー」と「hub の session の外の同じユーザー」まで（D28 の線の引き上げ）。hub の session の中（hub が session leader なら、hub の子孫）は守りの外。
  - 実装は M2 の最初の PR。前提（relay が hub を session leader として起動する）と細部（前景で動かす hub（`hub` サブコマンドを端末から起動する形。同じ session のほかのプロセスが守りの外に残る。調査メモ §5.1.4 の J）の扱い、確認が失敗したときの振る舞い、macOS の手段、upstream に課す規則、exec での注入を opt-in にする手を併せるか。調査メモ §9 の判断点 1、3〜6、9）は、M2 の設計で決める。PoC（A1b）が upstream に求めたのは `127.0.0.1` への bind だけだが、A1b' は、`127.0.0.1` ちょうどへの bind、`SO_REUSEPORT` を立てないこと、hub が起動した process group の中で listen することを求める（規則の中身は M2 で決める）。A1b' は組んでおらず、「閉じる」は見込み（組んだ後に、調査メモの場面 J、G、G' を含めて当て直す）。
  - 実装が入るまでは、受け入れ（J8、D28）のまま。docker 方式には、この確認はそのままでは効かない見込みで、本物の Docker での確認（M4）まで未確認のまま（docker の窓への手は、決めていない）。
- GitHub のプリセットは docker なので、起動のときの窓には、上の前提のもとで当たらない。運転中・終了のときの窓に当たるかは、本物の Docker で確かめるまで分からない。この危険は受け入れて、README §7 に明記する（J8。当時の文面は §10.2。2026-12-01 の訂正の後の文面は README §7 の「exec 方式の port」と「docker 方式の port」の2行にある）。

### 5.2 docker の環境変数

- `hub.Run` は、`CLIEnv`（§2.1 の `env` のまま）と `ContainerEnv`（`[inject.env]` を展開したもの）を分けて渡す。
- `upstream` が、`docker run` のプロセスの環境を、`CLIEnv` に `ContainerEnv` を重ねて作り、`ContainerEnv` の名前ごとに `-e NAME` を付ける【実測: 値が渡る。環境にない名前は渡らない】。値は引数に出ない。
- 重ねた名前は docker コマンド自身にも見える。そこで `config` が、`kind = "docker"` の `[inject.env]` で `PATH`、`HOME`、`DOCKER_` で始まる名前を断る（docker コマンドの接続先や設定を、config から変えさせない）。コンテナの `PATH` と `HOME` を設定できない、という利用者に見える制限になる（J3）。
- `docker port`、`docker stop`、`docker rm`、`docker image inspect` は `CLIEnv` だけで動かす。

### 5.3 偽の `docker` コマンド（`internal/testutil/fakedocker`）

**2026-11-30:** E（PR #11）は merge 済み。使い方と細部の正本は `docs/test-doubles.md` §6（helper の一覧、検査の順番、本物との違い）。この節は、E の後で決まった点を入れて、要点だけを残す。

- 形: リポジトリに置いた固定の shim（`testdata/bin/docker`。`FAKE_DOCKER_BIN` が実行できるファイルの絶対パスかを検査し（違えば 64）、`exec "$FAKE_DOCKER_BIN" fake-docker "$@"` する bash。検査と `exec` だけ）と、テスト用バイナリ自身を `fake-docker` の役で起動し直す Go の実装。`TestMain` で `fakedocker.RunIfChild()` を呼ぶ（`fakeupstream.RunIfChild()` と順番は問わない。第1引数の役の名前が違う）。理由: 引数の検査を bash 3.2 で書くより確かで、偽 upstream を同じプロセスの中で動かせる。shim を固定のファイルにするのは、op のモックと同じ（T2）。
- helper（`_test.go` から使う）: `New(t) *Fake`、`(*Fake).Env(base []string) []string`（PATH の先頭に shim のフォルダ、`FAKE_DOCKER_*` を設定）、`Path()`、`BinDir()`、`SetFail(kinds...)`、`SetCrashAfter(d)`、`SetReadyDelay(d)`、`Calls() [][]string`、`RequireFirstInPath(t, pathList)`、`Resolve(pathList)`。op のモックの helper と同じ形にする。**`BinDir()` と `Path()` は絶対パスを返す**（`opmock` と同じ。相対だと、`RequireFirstInPath` は通るのに `LookPath` と `CleanPath` は無視し、Mac では本物の `docker` に届く）。
  - E が足した helper（PR #11。どれも `docs/test-doubles.md` §6.1）: `Containers()`（いま動いているコンテナ。F と H の「残っていない」の確かめ方）、`RunCalls()`（`docker run` ごとに、`-e` の名前が docker コマンドの環境にあったか。§8 の「`CLIEnv` と `ContainerEnv` の重ね方」に使う）、`StatePath()`、`CallLogPath()`（調べもの用）。`New` は、`TestMain` が `RunIfChild` を呼んでいなければテストを失敗させ、テストの終わりに残ったコンテナを kill する。
- 終了コード: 64 と `docker mock:` で始まる stderr は、モックの使い方の誤り（op のモックと同じ区別）。それ以外は、本物に合わせる（下）。
- 検査の順番は、どのコマンドでも、記録 → `FAKE_DOCKER_*` の値（不正は 64）→ 引数の形（不正は 64）→ 失敗の再現 → 本来の動き。`daemon_down` でも、引数の誤りは 64 で出る。

| コマンド | 動き |
|---|---|
| `docker run ...` | §5 の形の引数だけを受け付ける（綴りも §5 のとおり。`--name=<n>`、`--pull never`、`--env`、`--publish` も 64）。`-e NAME=value`、`-d`、`-i`、`-t`、`-p` の loopback 以外、`--rm` なし、`--pull=never` なし、`--name` なし、知らないフラグは 64。受け付けたら、`127.0.0.1:0` で偽 upstream を自分の中で動かし、状態（名前、pid、host の port、コンテナの port）を `FAKE_DOCKER_STATE` のフォルダに書く。SIGTERM で終了コード 0。同じ名前のコンテナが動いていれば 125（本物と同じ） |
| コンテナの環境 | **`-e` で名前が渡された変数だけ**を、コンテナの環境として読む。偽 upstream の `ExpectedAuthorization` は、`-e FAKE_UPSTREAM_EXPECT_AUTHORIZATION` があるときだけ、その値になる（テストは `[inject.env]` で渡す）。`-e` のない変数は、自分の環境にあっても使わない。`-e FAKE_UPSTREAM_MAX_LIFETIME` は読まない（寿命は `FAKE_DOCKER_MAX_LIFETIME`） |
| image の後ろの引数 | 偽 upstream の `Main` と同じ規則で読む（最初が `http`、フラグは `--listen-host` と `--port`）。upstream が listen する port（`--port` の値。**省略したら、本物と同じ 8082**）が、`-p` のコンテナの port と同じでなければ、本物の upstream と同じく、起動に失敗して終了コード 2（モックの誤りではない。コンテナはできない）。**`--listen-host` は省略でき、付けたときの扱いは本物のコンテナと逆**（偽物は loopback を通し、`0.0.0.0` を 2 で断る。本物では loopback は届かず、`0.0.0.0` が正しい）。docker の upstream の `args` には `--listen-host` を付けない（プリセットも付けない） |
| `docker port <n> <port>/tcp` | `127.0.0.1:<p>` を出す。コンテナがなければ終了コード 1 |
| `docker stop [-t N] <n>` | SIGTERM を送り、N 秒（1 以上。`-t` がなければ 10）まで終了を待ち、残っていれば SIGKILL。プロセスが消えてから、名前を出して終了コード 0。なければ 1。**`-t 0` は 64**（hub は秒を切り上げて 1 以上にする。§5）。`-t` は名前の前だけ |
| `docker rm -f <n>` | SIGKILL して状態を消す。**なくても終了コード 0 で、何も出さない**【レビューの実測: 本物は、いない名前でも、`stop` の直後でも 0】。`daemon_down` と `rm_fails` では、何もせずに 1 |
| `docker image inspect <image>` | 終了コード 0。`image_missing` と `daemon_down` では 1 |

- 失敗の再現（`FAKE_DOCKER_FAIL`）: `daemon_down`（全コマンドが終了コード 1。`run` も 1【レビューの実測】）、`image_missing`（`run` が 125、`image inspect` が 1）、`exit_early`（ready の前に終了コード 1。これだけならコンテナはできず、`docker port` は一度も成功しない。**`FAKE_DOCKER_READY_DELAY` と重ねると、コンテナができて `docker port` が成功し、遅延が過ぎた時点で、接続を一度も受け付けないまま終了コード 1**。「port は得られたが ready の前に終わる」場面。オーケストレーターの判断、2026-11-30）、`crash_after=<duration>`（運転中に終了コード 1。**時間は、最初のリクエストに応答した後から数える**（どのリクエストでもよい。hub にとっては ready の `GET`）。リクエストが来なければ終わらない。ready の確認と競わない。オーケストレーターの判断、2026-11-30。`FAKE_DOCKER_READY_DELAY` と重ねると、遅延の間にあきらめた `GET` も最初の応答に数えられ、ready の前に終わりうるので、重ねない）、`stop_fails`（`stop` が何もせずに終了コード 1。`rm -f` に進む経路）、`rm_fails`（`rm -f` が何もせずに終了コード 1。起動には成功した後で、後始末だけを失敗させる。`rm -f` の終了コードを見ない実装を、テストで見つけるため）、`port_wildcard`（`port` が `0.0.0.0:<p>` を出す）、`port_multiline`（`port` が `0.0.0.0:<p>` と `[::]:<p>` の2行を出す）。`FAKE_DOCKER_READY_DELAY` で ready を遅らせる（その間も `docker port` は成功し、接続は受け付けない。§9.3 の E）。`FAKE_DOCKER_FAIL` には、カンマで区切って複数を書ける（`rm_fails,crash_after=200ms`、`rm_fails,exit_early` など。後始末の失敗は、ほかの失敗と重ねて試す）。`FAKE_DOCKER_FAIL` は `CLIEnv` で渡るので、起動の後で切り替えることはできない。
- 寿命の上限: `docker run` は、`FAKE_DOCKER_MAX_LIFETIME`（既定 `10m`、`0` で無効）が過ぎると終了コード 3 で終わる（偽 upstream と同じ。失敗したテストがプロセスを残さないため）。
- 呼び出しの記録: 1回1行、引数をタブ区切り（op のモックと同じ書式）。`run` では、引数の後ろに `%env` の欄を置き、`-e` の名前ごとに、環境にあったかどうか（`NAME=set|unset`）を書く（`Calls()` は引数だけ、`RunCalls()` がこの欄を読む）。値は書かない（誤った `-e NAME=value` も `[REDACTED]`）。
- 偽物に合わせた期待値を置かない点（`docs/test-doubles.md` §6.5）: `--listen-host` の扱い、ready の遅延の間の失敗の形（偽物は期限切れ、本物は EOF や reset の見込み）、SIGKILL された `docker run` の終了コード（偽物は -1、本物は 137 の見込み）。
- この Mac には本物の `docker` があるので、テストは実行の前に `RequireFirstInPath` で解決先を確かめる。

## 6. hub の HTTP

### 6.1 endpoint

unix socket で受ける。**`http.ServeMux` は使わず**、`r.URL.Path` の完全一致で分ける（ServeMux は `//mcp` などを直して redirect する）。query は捨てる。

| リクエスト | 動作 |
|---|---|
| `GET /_relay/health` | `Health` の JSON。200 と `"status":"ok"`。停止の途中（`Drain` か `Shutdown` の後）は 503 と `"stopping"`、upstream が終わった後は 503 と `"upstream_exited"`（両方なら `"stopping"`）。listen しているなら、secret は解決済みで upstream は ready。**health の 503 には `X-Relay-Error` を付けない**（本文はエラーの JSON ではなく `Health`。relay は、health を hub に聞くと分かって送る。PR #9） |
| `POST`、`GET`、`DELETE` の `/mcp` | upstream の `UpstreamPath` へ転送する。転送先のパスはリクエストから作らない |
| `/mcp` へのほかのメソッド、`/_relay/health` への `GET` 以外 | 405（hub が返す。`Allow` を付ける） |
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
- 応答は、ステータス、ヘッダ、本文をそのまま返す。ただし `X-Relay-Error` は upstream の応答から消す（`ModifyResponse`。1xx は `ModifyResponse` を通らないので、handler の側で消す）。**trailer の `X-Relay-Error` は消えない**（trailer の値は本文の後に入るので、確実には消せない。PR #9）。M2 の relay は、hub の印をヘッダからだけ読む（§6.3）。
- upstream の 101（Switching Protocols）は `ModifyResponse` で断る（hub は `Upgrade` を転送しないので、切り替える先がない。断ると、proxy が upstream の接続を閉じる。放っておくと、proxy は 101 を断るが接続を開いたまま残す。PR #9）。
- 届くヘッダ（POST の実測。PR #9）: `Accept`、`Authorization`（注入）、`Content-Length`、`Content-Type`、`User-Agent` と、注入したもの、クライアントの `Mcp-*` と `Last-Event-ID`。
- `FlushInterval: -1`。専用の `http.Transport`（`Proxy: nil`、`DisableCompression: true`、応答ヘッダの timeout なし、dial は 10s、idle の接続は 90s で最大 32。**keep-alive は使う**）。SSE は、最初の event が、2つ目を upstream が書く前にクライアントに届く【実測】。クライアントが切れると、upstream へのリクエストも取り消される【実測】。
- `http.Server` は `ReadHeaderTimeout`（10s）だけを設定する。本文の上限は、`http.Server` ではなく、下の「本文は最後まで受け取ってから渡す」の 64 MiB（D51）。
- **`http.Server` と `ReverseProxy` の `ErrorLog` は、文言を捨てて、固定の1行を `ServerOptions.Logger` に warn で出す writer にする**（メッセージは `net/http reported an error; details withheld`、属性は `source`（`proxy` か `server`）と、捨てた文言の長さ `bytes`）。既定の標準 `log`（stderr）には出さない。`ReverseProxy` の `ErrorLog` には、upstream の壊れた応答を引用した文言（`httputil: ReverseProxy read error during body copy: malformed MIME header: ...`）が来るため（D34。PR #9 のレビューが、注入した `Authorization` が出ることを再現した）。前の版の「`slog.NewLogLogger` で向ける」は採らない。
- リクエストごとのログ（debug）: メソッド、hub 側のパス、ステータス、時間、`X-Relay-Error` の code（応答が途中で切れたら `aborted`）。**ヘッダの値、query、本文は出さない**（README §7）。パスはクライアントが決めるもので、404 になったパスも出る（upstream のバイト列ではないので D34 に当たらない）。`status` は「書こうとした値」で、送れたとは限らない。
  - **注（2026-12-10。M4 の P5）:** メソッドとパスは、送り手のバイト列を写さない固定の語になった（`docs/design/m4-github-e2e.md` §0.7 の K3）。メソッドは `net/http` の9つのメソッドの名前か `other`（M3 で `/_relay/stop` にだけ入っていた決まりを、全部のパスに広げた）。パスは、hub が受けるパスの名前（`/mcp`、`/_relay/health`、`/_relay/stop` を受ける hub の `/_relay/stop`）か `unknown`。hub は、この語で振り分けるので、受けるパスとログの語は同じ所から決まる。hub の振り分けで 404 になったパスは `unknown` と出る（`/mcp` を転送して upstream が返した 404 は `/mcp` と出る）。

**本文は解釈しない。** JSON-RPC の解釈（D14 の `server/discover` を含む）は hub に入れない。`Mcp-` で始まるヘッダを通すので、M2 で「relay が 2026-07-28 のヘッダを作る」と決まっても、hub は変えずに済む。

**本文は最後まで受け取ってから渡す（D51。ユーザーの決定、2026-12-01。PR #27 の経緯）。** 前の版の「本文は読まない（流しながら渡す）」と「本文の上限は hub では設けない」は、この形に変えた。

- `forward` は、入口の確認（§6.3 の順番）を通った後、flight に登録してから、本文を `io.ReadAll` で最後まで読む。それから、本文を `bytes.Reader`（空なら `http.NoBody`）にし、`ContentLength` をその長さにし、`TransferEncoding` を空にして、reverse proxy に渡す。upstream には `Content-Length` つきで届く（chunked で受けたものも）。本文がそろうまで、upstream には何も送らない（dial もしない）。GET、DELETE と、本文のない POST（`Content-Length: 0`。サーバーの `Body` が `http.NoBody`）は、何も読まずにそのまま渡す。
- 中身は解釈しない（JSON として読まない）。README §15 の「バイト列またはメッセージ単位で素通しする」の、メッセージ単位。MCP の POST の本文が1つの完結したメッセージ（か batch）であることは、MCP の Go SDK（`github.com/modelcontextprotocol/go-sdk` v1.8.0、`mcp/streamable.go`）のソースで確かめた: server の `servePOST` は `io.ReadAll` で全部を読んでから解釈し、client は1つのメッセージを marshal して `bytes.NewReader` で送る（PR #27 の比較）。**MCP の仕様の原文は確かめていない**（流しながら送る本文を仕様が禁じているかは分からない）。github-mcp-server（v2.3.0）がこの SDK で本文を読むかも、確かめていない。
- **`GetBody` は設定しない。** transport は、`GetBody` があると、keep-alive の接続にリクエストを書く前に失敗したとき（1バイトも書けなかったとき）に、POST を新しい接続で送り直す（go1.26.11 の `transport.go` の `shouldRetryRequest`。書いた後の失敗では、`GetBody` があっても POST は送り直さない）。hub は、本文のあるリクエストを upstream に2回送らない、という前の形を保つ（`TestOutgoingBody` が見る）。本文のないリクエスト（長さ 0）は、1バイトも書けなかったときに、`GetBody` なしでも送り直されうる（前から。何も届いていないので害はない）。D51 で、空の chunked の POST も長さ 0 になったので、これに入るようになった。GET は前から、ほかの場合（`errServerClosedIdle` など）にも送り直されうる（PR #30 のレビュー）。
- **上限は 64 MiB**（hub の定数 `maxRequestBody`）。壊れたクライアントが hub のメモリを使い切るのを防ぐ安全弁で、upstream の上限には合わせない（github-mcp-server は 5 MiB。5 MiB を超えて 64 MiB 以下の本文は、これまでどおり upstream に渡り、upstream の 413 がそのまま返る。`TestBodySize`）。超えたら hub が 413 `request_too_large` で断る（§6.3）。
  - `Content-Length` が上限を超えているリクエストは、入口の確認（`Content-Encoding` の次）で、読む前に断る。`Activity()` に数えない（415 と同じ）。
  - chunked の本文は、`http.MaxBytesReader` で読み、上限を超えた時点で断る。`Activity()` には数える（入口の確認は通っているので。§6.3 の `Activity()`）。`MaxBytesReader` には、handler の writer（`statusRecorder`）をそのまま渡す。`MaxBytesReader` は、上限に当たったことを、HTTP server が作った writer の非公開のメソッド（`requestTooLarge`）でも伝えようとするが（go1.26.11 の `request.go`。`Unwrap` はたどらない）、hub はそれに頼らない。読み捨てを止めるのは、下の `Connection: close`（PR #30 のレビューが、どちらか一方で足りること、ラッパーを外す作りは Go の内部の型アサートに頼り、効かなくなっても気づくテストがないことを確かめた。そのため、ラッパーを外す作りはやめた）。
  - どちらの 413 にも `Connection: close` を付ける。付けないと、HTTP server は、handler が戻った後に応答を書き出す時点で、残りの本文を読み捨てて（chunked なら最大 256 KiB、`Content-Length` の残りが 256 KiB 未満ならその全部）接続を残そうとする（go1.26.11 の `server.go` の `(*chunkWriter).writeHeader`。2 KiB 未満の応答は handler の中では書き出されない）。本文を送るのをやめたクライアントでは、その読みで接続の goroutine が止まり、**413 が届かない**（`TestBodyLimit` の chunked の場面が見る。`Connection: close` を外すと、そこで落ちる）。本番の上限（64 MiB）での `Content-Length` の 413 は、残りが 256 KiB を超えるので、`net/http` が自分で `Connection: close` にする。付けると、応答の後に、server は、chunked の本文なら最大 256 KiB を読み、`Content-Length` の残りが 256 KiB を超えていれば読まずに、接続を閉じる（`(*body).Close`）。そのため、上限を超えた後も送り続けるクライアントは、413 の代わりに接続の reset を見ることがある（§6.3 の M2 への申し送り）。
- 本文の読みが失敗したとき（壊れた chunked、クライアントが途中で切った、`Drain` の締め切り）は、upstream を呼ばずに hub が答える（§6.3 の表と、`reason` の表）。
- 上限のテストは、上限を非公開の口（`Server` のフィールド `maxBody`。`startHubWith` の `prepare` で差し替える）で 1024 バイトに下げて行う（64 MiB の本文を作らない）。公開の宣言（§2.2）は変えていない。
- 本文は、そのリクエストの handler が戻るまで（SSE の応答なら、ストリームが閉じるまで）メモリに残る（§11.2）。

**Go の HTTP の部品の、本文に関わる挙動**（D51 の理由。go1.26.11 のソースと、PR #27 のレビューと比較の実測）:

- hub の `http.Server` は full duplex でない。handler が応答のヘッダを書く時点で、受けた本文が EOF まで読まれていないと、未読が 256 KiB 未満なら読み捨てて本文を閉じ、256 KiB 以上なら `Connection: close` にする（`(*chunkWriter).writeHeader`）。本文を流しながら渡していたときは、upstream が本文を読み終える前に応答を始めると、hub の `Transport` の `writeLoop` が閉じた本文を読んで失敗し（`http.ErrBodyReadAfterClose`）、upstream の接続が閉じられて、**200 の応答が途中で切れた**（PR #27 の比較の S1: 10 KiB と 100 KiB で、およそ半分の回）。
- 本文を全部受け取ってから渡すと、受け取りと転送が1つの読み手を共有しないので、この経路がなくなる。あわせて、クライアントと upstream がどちらも書き終えてから読む組で固まること（S3）と、本文の途中で止まった、または切れたクライアントのリクエストが途中まで upstream に届くこと（S4、S5）もなくなる。
- 採らなかった直し（full duplex。PR #27、保留）は、§10.1 の D51 の行。

### 6.3 hub が返すエラーと、止まり方

hub が自分で返す応答には、`X-Relay-Error: <code>` と、JSON の本文（`{"error":{"code":"...","message":"..."}}`）を付ける。M2 の relay は、このヘッダで upstream の応答と区別する。ヘッダ名は、通す対象の `Mcp-` の外に置く。upstream 自身の 4xx と 5xx は、印を付けずにそのまま返す。

| 状況 | ステータス | code |
|---|---|---|
| パスが違う / メソッドが違う | 404 / 405 | `not_found` / `method_not_allowed` |
| `Content-Encoding` がある | 415 | `unsupported_content_encoding` |
| 本文が 64 MiB を超える（`Content-Length` で分かれば入口で、読む前に。chunked なら読んでいる途中で。どちらも `Connection: close`。D51。§6.2） | 413 | `request_too_large` |
| 本文を読めない（壊れた chunked。クライアントが本文の途中で接続を閉じた場合も。D51） | 400 | `bad_request` |
| upstream に接続できない、応答ヘッダの前に切れた、応答が壊れている | 502【実測: `ErrorHandler` が呼ばれる】 | `upstream_unreachable` |
| `Drain` の後（`Drain` が取り消した、応答ヘッダを待っているリクエストと、本文を読んでいる途中のリクエストも） | 503 | `shutting_down` |
| `UpstreamDone` が閉じた後（入口の確認。`DialContext` が dial を断った場合も、502 ではなくこれ。PR #9） | 503 | `upstream_exited` |

- `/mcp` の判定の順番: パス、メソッド、停止中、upstream の終了、`Content-Encoding`、`Content-Length` が上限を超えるか（D51 で足した。最後）。ここまでが入口の確認で、通ったら flight に登録して本文を読む（§6.2）。**停止中と upstream の終了が重なったら、停止中を優先する**（`/mcp` は `shutting_down`、health は `"stopping"`。`Run` の「取り消しを優先する」と合う。PR #9）。
- **本文の読みの失敗（D51）:** upstream は呼ばない（dial もしない）。分類は、`ctx` と型だけで、上から順に見る: `Drain` の締め切り（`context.Cause` が `errDraining`）→ 503 `shutting_down`、`reason` は `shutting_down`。クライアントが切れた（`ctx` が取り消された）→ 400 `bad_request`、`reason` は `client_gone`（誰も読まない応答）。上限（`*http.MaxBytesError`）→ 413 `request_too_large`（ログの行は出さない。入口の 415 と同じく、hub の決まりで断ったもので、失敗ではない。リクエストのログの `relay_error` には出る）。それ以外 → 400 `bad_request`、`reason` は `bad_request`（実際には、壊れた chunked）。D51 の前は、壊れた chunked は upstream に渡り、502 `upstream_unreachable`（`reason` は `bad_response`）になっていた（upstream のせいに見えた）。
- **足した code と `reason` を最小にした理由（D51）:** code は2つ（413 と 400。どちらもクライアントのリクエストの問題で、既存の code（`upstream_unreachable` など）では upstream のせいに見える）。`reason` は1つ（`bad_request`）で、`Drain` と取り消しは既存の `shutting_down` と `client_gone` をそのまま使う。クライアントが切れたときの code を `bad_request` にしたのは、本文が完結しなかったのは事実で、誰も読まない応答に新しい code を足す理由がないため。
- **M2 への申し送り（PR #9）:** relay は、hub の印を**ヘッダの `X-Relay-Error` からだけ**読む（trailer は見ない。§6.2）。印のない 400、431、501 は、upstream のものとは限らない: `net/http` 自身が返す応答（壊れたヘッダ行や Host が2つで 400、巨大なヘッダで 431、`Transfer-Encoding: gzip, chunked` で 501）には印がない。`OPTIONS *` には `net/http` が 200 を返す（hub の handler にも upstream にも届かない）。health の 503 にも印がない（§6.1）。
- **M2 への申し送り（F と G のレビュー）:** upstream が idle の接続を閉じる瞬間に POST が重なると、client は 502（`upstream_unreachable`）を受ける（`net/http` は POST を再送しない）。relay に再試行を持たせるか、hub の `idleConnTimeout`（90s）を upstream の idle timeout より短くするかを、M2 の設計で決める。
  - 補足（D51 の PR）: このうち、hub の transport が1バイトも書けずに失敗した場合（upstream の reset を先に受けていた、など）は、upstream に何も届いていないので、送り直しても安全。`GetBody` を設定すれば transport が送り直すが、D51 は設定しない形を選んだ（hub は本文のあるリクエストを2回送らない、という前の形を保つ。§6.2）。M2 で 502 の扱いを決めるときに、この区別を使うかを検討できる。書いた後に接続が閉じた場合（upstream が読んだかもしれない）は、どちらにしても送り直さない。
- **M2 への申し送り（D51。PR #27 のレビューと比較）:**
  - hub が本文の扱いで返す code は、413 `request_too_large` と 400 `bad_request`。どちらも upstream は呼ばれていない。**知らない `X-Relay-Error` の code は、hub の失敗として扱う**（hub が code を足しても、upstream の応答と取り違えない）。
  - **200 の応答でも、途中で終わりうる**（upstream が途中で切った、`Drain` が取り消した。ヘッダの後なので印は付かない）。終わりまで届かなかった応答は、そのリクエストの失敗として扱う。`tools/call` は、tool が実行済みでありうるので、無条件に再試行しない。
  - hub は本文を最後まで受け取ってから upstream を呼ぶので、relay は、応答を待たずに本文を送り切る形にする（Go の `http.Transport` はそうなっている。本文を書いている途中でも応答を読める）。応答を待ってから本文の残りを送る作りにはしない（`Drain` まで止まる）。
  - 接続は予告なしに閉じられうる（413 の後の `Connection: close` は予告つき。`Drain` の締め切りや、hub の停止では予告がない）。
  - **64 MiB を超える本文の 413 は、クライアントに届かないことが多い**（PR #30 のレビューの実測。unix socket で、Linux と macOS で同じ傾向）。`Content-Length` つきの本文を Go の `http.Transport` で送ると、hub は入口で、本文を1バイトも読まずに 413 を返し、約 0.5 秒後に接続を閉じる（`closeWriteAndWait`）。Transport はその間も本文を書き続け、書き込みの `broken pipe` を 413 より先に受けて、それを返すことが多い（新しい接続ごとに 64 MiB + 1 バイトで 10 回中 8 回。上限を 1024 に下げた 8 MiB で 20 回中 12 回。keep-alive の接続では 10/10 で 413 が届いた。Transport の中で何が先に返るかは、結果からの推測）。chunked の本文では 413 が届いた（10/10、20/20）。生の socket のクライアントは、書き込みが失敗した後に 413 を読めた（20/20）。そのため、**relay は、本文（メモリにある完結したメッセージ）が 64 MiB を超えるかを、送る前に自分で確かめて断る。** あわせて、hub への本文の書き込みのエラーは、「hub が受け付けなかった（upstream には何も届いていない）」失敗として扱える（hub は本文がそろうまで upstream を呼ばないため）。
    - **注（2026-12-10。M4 の P5）:** この項の「新しい接続ごと」の実測（PR #30 のレビュー）は、条件（keep-alive を切った形だったか）が確かめられていない（`docs/design/m2-relay.md` §15.2 の 413 の行、§17）。keep-alive のままの Go の `http.Transport` で測った調査（`docs/investigation/m1-hub-entry-refusals.md`）では、64 MiB + 1 バイトの 413 が 40 回中 40 回届き、keep-alive を切ると 20 回中 10〜11 回が書き込みのエラー（`EPIPE`）になった。M2 の relay は、hub への接続で keep-alive を切らず、応答を待たずに本文を送り切る（README §10 の D70。`docs/design/m2-relay.md` §6.3）。64 MiB を超える本文を送る前に relay が断る決まりは残り、理由は「hub は必ず断る（413）ので、送る意味がない」に替わった（README §4.2 の 413 の箇条、§12 の M2。relay の分は PR #60、README の文は PR #67）。前の実測の文は、条件が確かめられていないものとして残す。

応答の途中で upstream が切れたら、ストリームを閉じる（ヘッダは送信済み）。

**転送の失敗のログ（D34）:** `ErrorHandler`（`proxyError`）は、`err.Error()` を出さない。メッセージ `forwarding to the upstream failed` に、`code`、固定の分類 `reason`、エラーの Go の型の名前 `error_type`（`%T`。コンパイル時に決まり、相手の文字列は入らない）だけを付けて、warn で出す（クライアントが切れたときと `Drain` が取り消したときは debug）。`reason` は `errors.Is`、`errors.As`、`OpError.Op`、`ctx` だけで決め、文言は見ない。PR #9 のレビューが、upstream の壊れた応答（status 行、`:` のないヘッダ行、`Content-Length`、`Transfer-Encoding`、101 の `Upgrade`、壊れた trailer など）が、Go のエラーの文言ごしに、注入した `Authorization` を Logger に出すことを再現し、D がこの形に直した（`TestBrokenResponses`）。

| `reason` | 意味 |
|---|---|
| `upstream_exited` | `UpstreamDone` が閉じていて、dial しなかった |
| `shutting_down` | `Drain` が取り消した |
| `client_gone` | クライアントが接続を閉じた |
| `connection_refused` | upstream の port で誰も listen していない |
| `timeout` | 接続に時間がかかりすぎた |
| `connect_failed` | そのほかの接続の失敗 |
| `closed_before_response` | 応答の前に upstream が接続を閉じた（`io.EOF`、`io.ErrUnexpectedEOF`、ECONNRESET、EPIPE、`net.ErrClosed`）。**`net.ErrClosed` は PR #15（`m1-hub-closed-early`）で足した**（それまでは `bad_response`）。仕組み（PR #15 の本文。レビューで確定）: upstream が本文を読まずに閉じると、hub の transport の読む側が EOF か reset を見て接続を閉じる。そのときリクエストの本文をまだ書いていると、書き込みが `net.ErrClosed` で失敗し、transport はそれ（`*net.OpError{readfrom}` → `*net.OpError{write}` → `net.ErrClosed`）を読む側のエラーより先に返す。どちらも 502 `upstream_unreachable` で、変わるのはログの `reason` だけ |
| `bad_response` | ほかのすべて（実際には、HTTP として正しくない応答） |
| `bad_request` | クライアントのリクエストの本文を読めなかった（実際には、壊れた chunked）。upstream には何も送っていない（D51。この1つだけ、本文の読みの失敗の行で使う） |

分類は表の上から順に見る（main の `forwardFailure`）。`ctx` の確認（`shutting_down`、`client_gone`）は、接続のエラーの分類（`connection_refused` 以下）より先なので、取り消しは PR #15 の後も `client_gone` か `shutting_down` のまま。

**本文の読みの失敗も、同じメッセージの行で出す**（D51。`bodyError`）: `forwarding to the upstream failed` に、`code`、`reason`、`error_type`。`reason` は `shutting_down`、`client_gone`、`bad_request` のどれか（分類は上の「本文の読みの失敗」）。レベルの決まりも同じ（`bad_request` は warn、ほかの2つは debug）。上限で断った 413 は、この行を出さない。

**upstream の終了を検知した後（`UpstreamDone` が閉じた後）は、dial しない。** 空いた port を別のプロセスが取ると、注入したヘッダがそこへ届くため。`Server` は `UpstreamDone` を2か所で見る: handler の入口（閉じていれば 503）と、`Transport` の `DialContext`（閉じていれば dial せずにエラー。入口の確認と dial の間を塞ぐ）【実測: 閉じた後のリクエストは 503 で、dial は 0 回】。docker でも同じ（hub が気づくのは `docker run` の終了）。**upstream が port を手放してから、`UpstreamDone` が閉じるまでの間は、この確認では守れない**（§5.1 の「運転中・終了のとき」。2026-12-01 に訂正。前の版は「upstream が終わった後は、dial しない」「docker でも同じ（コンテナが終わると、port が空く）」と書き、検知までの間を書いていなかった。docker で host の port がいつ空くかは、本物の Docker では確かめていない）。

- この 503 は入口の確認によるもの。`DialContext` の確認が止めるのは新しい接続だけで、keep-alive で残っている接続は通る【レビューの実測】（残っている接続は、`UpstreamDone` が閉じる前に dial したもので、この経路が新しい相手に dial することはない。ただし、その相手が upstream だとは限らない: §5.1 の窓の中で dial した接続なら、相手は port を取ったほかのプロセス。2026-12-01 に訂正。前の版は「upstream が生きていた間に dial した相手なので、token が別のプロセスへ渡る経路にはならない」と書いていた）。そのため、**テストは2つの確認を別々に試す**（入口の確認を通った後で `UpstreamDone` を閉じる経路を作り、`DialContext` が断ることを見る）。
- `UpstreamDone` が閉じたら、`Transport.CloseIdleConnections()` を呼んで、残っている接続も片づける（転送が終わるたびにも、upstream が終わっていれば呼ぶ）。

**標準の `log` に出る経路（D34。I が塞いだ。PR #23）:** `http.Transport` は、idle の接続（keep-alive で残っていて、応答を待っていない接続）に upstream がバイト列を書くと、標準の `log` package に `Unsolicited response received on idle HTTP channel starting with "..."` と、その先頭を引用して出す。そのバイト列は、その接続で hub が送ったヘッダ（注入した `Authorization`）を写しうる（PR #9 のレビューが再現。ダミーの token が出た）。標準の `log` は global で、`ServerOptions.Logger` でも `ErrorLog` でも向きを変えられない。Go の `net/http` の server（github-mcp-server）は通常これをしないが、exec の upstream は何でもよい。

- **keep-alive はやめない**（オーケストレーターの判断、2026-11-30。レビューの案 A の `DisableKeepAlives` は採らない: 経路が狭まるだけで消えず、upstream に届くヘッダに `Connection: close` が増えて §6.2 が変わる）。
- **hub のプロセスの入口（I の CLI）で、`Run` の前に、標準の `log` の出力先を「中身を出さず、固定の1行だけを出す writer」に向ける**（`log.SetOutput`）。**置く場所は `internal/cli` の `hub` サブコマンドの入口で、`cli.Run` から届く所（`hub.Run` を呼ぶ前）。`cmd/mcp-repo-relay/main.go` には置かない**（オーケストレーターの判断、2026-11-30。PR #16 のレビュー。I のテストは `internal/cli` のテスト用バイナリを hub の役で起動し直すので、`main.go` を通らない。`main.go` に置くと、テストが落ちるか、役のコードに同じ行を書き足して本番の配線を確かめない空振りになる）。固定の1行の行き先（stderr か、CLI の Logger か）と文言は I に任せた。`Run` の中ではグローバルの logger を差し替えない（`Run` はテストの中で並べて動かす）。
  - **I の実装（PR #23。`internal/cli/hub.go` の `withheldLogWriter`）:** 標準の `log` への書き込みのたびに、CLI の Logger に固定の warn を1件出す（メッセージ `a library wrote to the standard logger; its text is withheld because it may quote bytes sent by the upstream`、属性 `source=standard_log` と、捨てた文言の長さ `bytes`。hub の `ErrorLog` の固定の1行と同じ形）。文言は捨てる。**元に戻さない**（`Run` が戻った後にも `Transport` が書きうる。hub のサブコマンドはプロセスの最後の仕事）。件数は、転送1回につき高々1件（`Transport` は、idle の接続に来たバイト列を引用した後、その接続を必ず閉じる。新しい接続は転送のときにしか張られず、ready の確認は `Transport` を使わない。PR #23 のレビューがソースを読んで確かめた）。テストは `TestHubLog`（§8）。
- **hub のプロセスでは `slog.SetDefault` を使わない**（slog の既定と標準の `log` はつながっていて、標準の `log` の出力先まで変わる。D の `TestNilLogger` も、テストのプロセスで誰も `slog.SetDefault` を呼ばないことを前提にしている）。
- G の `main_test.go` の `TestMain` は、標準の logger に何か書かれたらテストを失敗させる（C の `TestMain` と同じ形。ほかの部品が標準の `log` に書く場合の網）。そのため、「upstream の役が余分なバイト列を書き、hub の stderr に出ない」テストは、**G ではなく I が持つ**（プロセスの入口の対処を確かめるもので、G の見張りにも掛かるため）。
- `Redactor` には頼らない（config に token を直接書いた場合、`Redactor` はその値を知らない。U6）。

`Server` の3つの操作:

| 操作 | 意味 |
|---|---|
| `Drain(ctx)` | 「停止中」の印を立てる。以後の `/mcp` は 503 `shutting_down`、health は 503 `"stopping"`。応答中の `/mcp` が終わるのを `ctx` まで待ち、残っていれば、その upstream へのリクエストを取り消す。**戻ったときには、転送中のリクエストはない**。取り消したリクエストのクライアントの接続に、読み書きの締め切り（今 + 約 1s）を付けて、読まなくなったクライアントでも、本文を送らなくなったクライアントでも、handler が戻るようにする（本文を読んでいる途中のリクエストは、upstream に何も送らずに終わる。D51）。そのため、**`Drain` は `ctx` から最大で約 1s 遅れて戻る**（PR #9。【第1波の実測: ctx 20ms で 1.02s】）。締め切りは、その接続に残る（停止の途中なので害はない） |
| `Shutdown(ctx)` | listener を閉じ、接続が終わるのを `ctx` まで待ち、残りを閉じる。`Serve` は nil で戻る。「停止中」の印も立てるが、upstream へのリクエストは取り消さない（先に `Drain` を呼ぶ）。`ctx` の後に接続を閉じたことはエラーにしない |
| `Activity()` | **入口の確認（パス、メソッド、停止中、upstream の終了、`Content-Encoding`、`Content-Length` の上限）を通った `/mcp` のリクエスト**ごとに、来た時刻を記録し、本文を読んでいる間から handler が戻るまで（SSE が閉じるまで）を応答中として数える（D51: アップロードの途中で idle と見なさない）。確認を通った後の hub 自身の 400、413（chunked の本文が読んでいる途中で上限を超えた）、502 と、dial を断った 503 `upstream_exited` も数える（クライアントが upstream を使おうとした事実なので。PR #9 のレビュー）。health と、入口で断ったリクエスト（404、405、415、`Content-Length` が上限を超える 413、停止中と upstream の終了の 503）は数えない |

**`Activity()` の `last` は、リクエストが来た時刻**（main のコード。終わった時刻では動かない）。そのため、長い SSE（たとえば2時間）が閉じた直後に `Activity()` を見ると、`inFlight` は 0 で、`last` は2時間前になる。M3 が `inFlight == 0 && now - last > idle_timeout` で判定すると、長い応答が終わった直後に idle と見なしうる。**M1 では実装を変えない**（使うのは M3）。直し方（`forward` の後始末で `last` も更新し「来た時刻か終わった時刻の遅いほう」にする、または M3 の側で終わった時刻を数える）は、**M3 の idle 判定を設計するときに決める**（§11.2）。

**注（2026-12-10。M4 の P5）:** M3 で、前者の形に決まり、入った（PR #75。D94。`docs/design/m3-lifecycle.md` §4.2）。`Activity()` の `last` は、数える要求の、来たことと終わったことのうち、monotonic の時計の読みでいちばん新しい出来事の、壁時計の時刻になり、長い応答の終わりでも動く（壁時計の時刻そのものは、時計が戻されれば前より早くなりうる。`internal/hub/server.go` の `later`）。idle の判定の基準は ready の時刻との遅いほうで、壁時計と monotonic の時計の両方で数える（D84）。

`hub.Run` の止め方（どちらも、この順番を守る。逆だと、止めた直後の port に転送しうる）:

| きっかけ | 順番 | 戻り値 |
|---|---|---|
| `ctx` の取り消し | `Drain`（5s。最大で約 6s かかる）→ `Upstream.Stop`（exec は `StopGrace` + 10s、docker は `StopGrace` + 30s。D37）→ `Redactor.Writer` を `Close` → `Shutdown`（2s）→ `Serve` が戻るのを待つ（5s）→ socket を消す | nil（後始末に失敗したら、下の `PhaseCleanup`） |
| upstream が自分で終わった（`Done`） | （`Server` は、もう転送していない）→ **`Upstream.Stop`（同じ上限。残りがないことを確かめる。§2.4）** → `Close` → `Shutdown`（2s）→ `Serve` を待つ → socket を消す | `*Error`（`PhaseRuntime`、`Err` は `*upstream.ExitError`。後始末に失敗したら、下の `PhaseCleanup`） |

- **`Run` が止まるまでの全体の上限**（D37。M2 の relay と M3 の `stop` が hub を待つ時間の根拠）: `Drain` 約 6s + `Stop`（exec は `StopGrace` + 10s、docker は `StopGrace` + 30s）+ `Shutdown` 2s + `Serve` の戻りを待つ 5s。既定の `StopGrace`（5s）で、exec は約 28s、docker は約 48s。M3 の `stop` は、これより長く待ってから kill する。
  - **注（2026-12-10。M4 の P5）:** M3 の `stop` は kill しない形で入った（PR #78、#80。D77、D96）。hub に `POST /_relay/stop` を1回送って止まってもらい、送った時から `StopBudget` + 10 秒を待つ。時間切れは知らせるだけで、強制しない（確かめられない相手に signal を送らない。D80）。
- `Serve` が予期せず戻ったときは `PhaseListen`。**ただし upstream も終わっていれば（同時に見えたときも、`select` がどちらを選んだかによらず）`PhaseRuntime`**（PR #17。理由: upstream が先に終わったのが原因のことが多く、利用者に要るのはその終了コード）。そのときは、`Serve` のエラーがあったことを warn で1行、固定の文言と型の名前だけで残す（`err.Error()` は出さない。PR #17 で実装済み。メッセージは `serving on the socket stopped as well`、属性は `error_type`）。`PhaseListen` のときも、ログ（error）は固定の文言と型の名前だけ。
- `Close`（`Redactor.Writer`）は、main では `Stop` の直後に、`Stop` と同じ関数（`stopUpstream`）の中で呼ぶ（`Stop` が戻れば upstream はもう書かない。§2.4）。前の版の表は `Shutdown` の後に置いていた。

- **どちらの経路でも `Upstream.Stop` を呼ぶ。** docker では、`docker run` の CLI だけが死ぬと、コンテナが port を公開したまま残る。hub は `PhaseRuntime` で終わり、次の hub は別の名前のコンテナを作るので、ここで消さないと M3 まで誰も消さない。
  - **注（2026-12-10。M4 の P5）:** M3 でも、残ったコンテナとプロセスをプログラムが自動では消さない形に決まった（D76）。hub は手がかり（コンテナ名、exec の pid）を記録し、次の hub が `hub.log` に数を、`ps` と `doctor` が中身を知らせる（PR #74、#76、#77、#79）。消すのは利用者で、消すコマンドは出さない（D97）。ここで `Upstream.Stop` を呼ぶことは変わらない。
- **後始末に失敗したら、hub は 0 以外で終わり、ログに残す（ユーザーの決定、2026-11-28。D30）。** `Upstream.Stop` がエラーを返したとき（残りがないことを確かめられなかった）と、起動の失敗のエラーが `upstream.ErrLeftBehind` を包んでいるときが当たる。
  - `Run` は、残りの手順（`Shutdown`、`Close`、socket を消す）を最後まで進めてから、`*Error`（**`PhaseCleanup`**）を返す。`Err` は、元の原因（あれば。`*upstream.ExitError` や起動の失敗）と後始末のエラーを `errors.Join` したもの。
  - **`PhaseCleanup` は、ほかの結果より優先する。** 取り消しの経路でも nil にせず、`Done` の経路でも `PhaseRuntime` にせず、起動の失敗でも `PhaseUpstream` や `PhaseListen` にしない。終了コードは 4（§7）。
  - ログ（error）には、何が残っているかもしれないかを出す: docker はコンテナ名（`docker rm -f <name>` で消せる、と分かる形）、exec は pid。どちらも、`upstream` が返すエラーの文言に入っている（§2.4）ので、`Run` はそのエラーをログに出せば足りる。secret は含まれない。
  - 理由: fail-loud。コンテナが port を公開したまま残ったかもしれないのに、終了コード 0 で静かに終わると、利用者も M2 の relay も気づけない。
- **`ctx` の取り消しを優先する。** `ctx.Done()` と `Done()` の両方が見えたら、取り消しとして扱う（停止の途中で upstream が先に終わっても、`PhaseRuntime` にしない）。
- **upstream が終わっても、hub は起動し直さない**（J6）。次の relay が新しい hub を起動する（README §6.3）。

### 6.4 `ListenUnix`

- **検査は4つで、この順番**（D の実装。PR #9）: (1) 空のパス、`@` で始まるパス、NUL を含むパスは、非公開のエラー（`errSocketPathInvalid`）で断る（Linux では、`@` や NUL で始まる名前は abstract socket になり、ファイルも権限もない）。(2) 長さ。(3) 親フォルダ。(4) 既にあるか。親フォルダを「既にあるか」より先に見るのは、安全上の問題（親フォルダ）が、ほかの問題に隠れないようにするため。
- パスが長すぎれば `ErrSocketPathTooLong`（上限は、Linux が 107 バイト【実測】、macOS が 103 バイト【第1波の実測。PR #9: 103 で bind でき、104 は断られる】。`runtime.GOOS` で分ける）。既にあれば（`Lstat` が成功すれば）`ErrSocketExists`。消さない（stale の掃除は M2）。
- **親フォルダが、自分の所有で、mode の group と other のビットがすべて 0 でなければ `ErrSocketDirNotPrivate`。** `net.Listen("unix")` の直後の socket は umask どおりの mode（022 で 0755【実測】、002 で 0775【レビューの実測】）で、`Chmod(0600)` までの間、ほかのユーザーから接続できうる。親フォルダが自分だけのものなら、その間も届かない。README §7 は state dir を 0700 としているので、M2 の形と合う。umask を一時的に変える方法は取らない（並列のテストが作るファイルの mode を巻き込む）。
- 親フォルダがないときは、3つの sentinel ではなく、`os` のエラーを包んで返す（`errors.Is(err, fs.ErrNotExist)` が真）。
- 親フォルダは `os.Stat` で見る（symlink はたどる）。**親より上のフォルダは見ない。** ほかの人が書けるフォルダに置いた symlink を親にすると、検査と bind の間に向き先を差し替えられうる【推測。PR #9 のレビューが読んだだけ】。パスを選ぶ側が、自分のフォルダの下を選ぶ（M2 の state dir はそう）。`CheckSocketPath` の doc comment に書いてある。
- bind の直後の mode は、macOS でも umask どおり（022 で 0755）【第1波の実測。PR #9】。
- bind の後に `Chmod(0600)`。返した listener の `Close` は、socket のファイルを消す。
- `CheckSocketPath` は、上の4つの検査だけを行う（`hub.Run` が、secret の解決より前に呼ぶ）。`ListenUnix` も同じ検査をもう一度行う。`hub.Run` は、`CheckSocketPath` のエラーを**すべて** `PhasePrecondition` にする（3つの sentinel、非公開の4つ目、親フォルダがないときの OS のエラー。空の `SocketPath` も4つ目に当たる。G の実装。PR #17。§7）。
- テストは、`t.TempDir()` の下に 0700 のフォルダを1つ作って、その中に置く（`t.TempDir()` が返すフォルダは 0755【レビューの実測】）。helper は D の `testSocketPath(t)`（`<t.TempDir()>/s/h.sock`）。**この Mac では、テスト名（サブテストを含む）が約 31 文字を超えると、macOS の上限に収まらない**（PR #9）。**パスが OS の上限に収まらないときに限り、`os.MkdirTemp` で作った短い名前のフォルダ（0700）に置き、`t.Cleanup` で消してよい**（U7。ユーザーの決定、2026-11-30。CLAUDE.md への追記は PR #13。リポジトリのフォルダには置かない）。

## 7. `hub.Run` の組み立て

順番。1〜3 は何も実行しない。4 だけが、secret の解決より前に実行するコマンドになる。

| # | やること | 失敗の Phase |
|---|---|---|
| 1 | `env, removed = procenv.CleanPath(RunOptions.Env)`（以後は、この `env` だけを使う。`removed` が空でなければ、ログに1行。§2.1）。`config.Load`。`Name` の既定値と形の検査 | Config |
| 2 | `Resolver.Check`（参照の形、`env:` の有無。**必ず通す**: `config` は `op://` だけの参照も通すので、形を見るのは `secret`）。`procenv.LookPath` で `op`（`op://` があるとき）、`docker` か `command` を解決。`hub.CheckSocketPath`（§6.4 の順番: パスの形、長さ、親フォルダ、既にあるか） | Config / Precondition。**ここまでの問題は、すべて集めて1回で返す**（`Err` は `errors.Join`。Phase は、Config の問題が1つでもあれば Config、なければ Precondition） |
| 3 | docker のとき、コンテナ名と label を作る（§5。D50） | - |
| 4 | docker のとき、`upstream.CheckDockerImage`（J4）。最中に `Run` の `ctx` が終わったら、nil で戻る（下の「H が決めたこと」） | Precondition |
| 5 | `Resolver.Resolve`（`SecretTimeout`）。失敗したら、Phase に振る前に `Run` の `ctx` を見る（§4.1）。`ctx` が終わっていなければ、`KindFailed` は `Detail` と `ExitCode` をログに1行出してから Phase に振る（止められた結果の失敗では出さない。§4.1） | Secrets（`Unavailable` は Precondition。`Run` の `ctx` が終わっていれば取り消し） |
| 6 | `Redactor` を作る。`${port}` の値を決める（exec は `PickLoopbackPort`、docker は `upstream.port`）。ヘッダ、環境変数、引数を展開する。展開後のヘッダの値を検査する（`CheckHeaderValue`）。**展開後の `[inject.env]` の値に NUL があれば、起動の前に断る**（G の実装。PR #17。H（PR #21）は、同じ関数 `expandEnv` を docker でも使う） | Secrets（`PickLoopbackPort` の失敗は Upstream） |
| 7 | `StartExec` か `StartDocker`（`ctx` は `Run` のもの。§2.4 のとおり、起動だけを区切る） | Upstream |
| 8 | `NewServer`（`UpstreamDone` に `Done()`）、`ListenUnix` | Listen（upstream を止めてから戻る） |
| 9 | `Serve` を始め、`OnReady` を呼ぶ。`ctx` と `Done()` を待つ | §6.3 |

- 起動の途中（4〜8）で `ctx` が取り消されたら、作ったものを止めて nil で戻る（後始末に失敗したら `PhaseCleanup`）。`StartExec` が取り消しで返すエラーは `*StartError` ではない（§2.4）。`errors.Is(err, upstream.ErrLeftBehind)` を先に見て、次に取り消しかを見る。main（`finish`）は、取り消しを `errors.Is(err, context.Canceled)` ではなく `Run` の `ctx`（`ctx.Err() != nil`）で判定する（4 の image の確認と同じ線。下の「H が決めたこと」）。
- ログとエラーに出してよいもの、出さないものは §4.2（`*config.Config` などを渡さない。upstream のバイト列を出さない。D34）。`ExecSpec`、`DockerSpec` も渡さない（§2.4）。**`hub.Run` は URL を自分で作らない**（G の実装。PR #17）: base の URL は `upstream.URL()` から、パスは `ServerOptions.UpstreamPath` と `Options.ReadyPath` に、escape せずにそのまま渡す（`%` は config が断る。D36）。URL を組み立てるのは C の `readyTarget`（`url.URL{...}`。D41）と D の `rewrite`（`URL.Path`）。
- **標準の `log` の出力先は `Run` の中で変えない。** CLI（I）が、`Run` より前に、中身を出さない writer に向ける（D34。§6.3）。`slog.SetDefault` は使わない。I の writer は、書き込みのたびに、固定の warn を1件出す（`source=standard_log` と `bytes` つき）。元に戻さない（§6.3）。
- 4 の時点の `DockerSpec` は、`DockerPath`、`CLIEnv`、`Image`、`Name`、`Labels` だけが入っている（`Args` と `ContainerEnv` は 6 で入る）。`CheckDockerImage` が使うのは、最初の3つだけ。
- 4 が失敗したときの案内文（「image が手元にないか、Docker が動いていない。`docker pull <image>` を実行する」の英語）を持つのは `hub.Run`（H）。`upstream` は `*StartError`（`StagePreflight`）を返すだけ。
- **H（PR #21）が決めたこと**（細部は §9.3 の H の「結果」）:
  - **4 の最中の取り消しは、`Run` の `ctx` だけを見て判定する**（`ctx.Err() != nil` なら nil）。`CheckDockerImage` が返すエラーが `context.Canceled` や `DeadlineExceeded` を包んでいるかでは判定しない。`image inspect` 自身の上限（10s）の時間切れなどを「止められた」と読むと、固まった docker が終了コード 0 の停止に化けるため。`Run` の `ctx` の期限切れも停止として扱う（secret の解決と同じ）。前の版の「`errors.Is(err, context.Canceled)` を先に見る」（§9.3 の H への申し送り）は、PR #21 のレビューで、この形に狭めた。
  - **4 の案内は、docker が実行されて「ない」と答えたときだけ**。docker を起動できない（起動のエラーが `syscall.Errno` を包む。ENOENT、EACCES、ENOEXEC）ときは、`the docker command could not be run: ...` で、`docker pull` の案内を出さない（docker のコマンドそのものの問題に `docker pull` を案内すると、利用者を誤った方向へ向けるため）。どちらも `PhasePrecondition`。errno のない起動の失敗（実際の環境では起きない、環境変数の NUL など）には案内が付く。
  - **`${port}` は `upstream.port`**（D49。§5）。docker では `PickLoopbackPort` を呼ばない。
  - **7 の docker の起動が `StageReady` で失敗したときだけ、固定の案内を足す**（D49）: ``the upstream may listen on another port inside the container than upstream.port, or may need more time to start: check that upstream.port is that port (for example, pass it with `--port ${port}` in args), and that ready_timeout is long enough``（その後ろに `: <元のエラー>`。`%w` で包むので、`errors.As` で `StageReady` を取り出せる）。定義の値は入れない。`StagePort` には足さない: `docker port` が答えるのは `-p` で公開した対応表で、中で誰が listen しているかに依らないので、port の食い違いは `StagePort` にならない。`StagePort` は、`docker port` が 127.0.0.1 の1行以外を返したか、`ReadyTimeout` までにコンテナができなかった場合で、port を確かめよという案内は原因から遠ざける（PR #21 の再レビュー）。exec と、ほかの失敗には足さない。
  - **`Upstream.Stop` を待つ時間は kind ごと**（exec 15s、docker 35s。§2.4）。hub が止まるまでの全体の上限は、既定で exec 約 28s、docker 約 48s（§6.3）。
  - `prepare`（2）が `LookPath("docker")` も行い、ほかの前提の問題と一緒に集める（`TestDockerCollect`）。起動の後の終わり方は、exec と同じく、すべて `finish` を通る。
- 子の出力を slog に流す writer と、そのレベルは G に任せた（G は Info の `upstream output`）。CLI のログの形は I に任せた（I は text。`slog.TextHandler` で stderr へ）。**CLI の既定のレベルは Info**（オーケストレーターの判断、2026-11-30。D40）。warn と error が stderr に出ないと、U1 と U2 の「ログに残す」が成り立たない（除いた PATH の1行は warn、後始末の失敗は error）。さらに、G は upstream の子の出力を Info（メッセージ `upstream output`、属性 `line`）で出す（PR #17）ので、既定が warn だと、起動の失敗（`StageExited`）の原因（`address already in use`、token の誤りなど）が利用者に見えない。
- 7 と 8 で、起動の失敗のエラーが `upstream.ErrLeftBehind` を包んでいるか、`Listen` の失敗の後の `Stop` がエラーを返したら、`PhaseCleanup` で返す（§6.3）。
- 終了コード（CLI）。3 と 4 は README §8 への追加:

| 終了コード | Phase | 意味 |
|---|---|---|
| 0 | （`Run` が nil） | 取り消しで止まり、後始末も済んだ |
| 1 | `Config`、`Precondition` | 設定や前提の誤り。何も起動していない（docker では `image inspect` だけ実行している）。コマンドラインの誤りも 1（I の実装。`--help` は 0） |
| 2 | `Secrets`、`Upstream`、`Listen` | 起動の失敗 |
| 3 | `Runtime` | 運転中に upstream が終わった。後始末は済んだ |
| 4 | `Cleanup` | **upstream の後始末に失敗した。プロセスかコンテナが残っているかもしれない**。`*hub.Error` を1つも含まないエラーと、知らない Phase も 4（D47） |

- **I の実装（PR #23）:** `exitCode` は、エラーの木（`Unwrap() error` と `Unwrap() []error`）を全部たどる。どこかに `PhaseCleanup` があれば 4。なければ、最初の `*hub.Error`（`errors.As` がたどる順）で決める。`*hub.Error` が1つもないエラー（`hub.Run` の契約の外）と、知らない Phase は 4（D47）: 1 や 2 は「何も起動していない」「後始末は済んだ」を意味し、分からない状態でそれを名乗ると、待つ側が残りを探さなくなる。4 なら、何も残っていなくても、待つ側の反応（残りを探す）は無害。専用の番号は足さない（起きないはずのことのために契約が増える）。表示（`printError`）は、終了コードとは別に、いちばん外のエラーの型で決める: `*hub.Error` でなければ、文言を出さず、固定の文言と型の名前だけ（`mcp-repo-relay: internal error: the hub ended with an error of type %T`。外の package の文言は upstream のバイト列を引用しうるため。D34）。`*hub.Error` なら、知らない Phase でも、その `Error()` を行ごとに出す（このリポジトリの package の文言）。そのため、`*hub.Error` を包んだだけのエラー（`hub.Run` は返さない）は、固定の1行を出し、終了コードは包まれた Phase で決まる。
- **終了コード 2 は、Go の runtime による終了（panic、fatal error、SIGQUIT）でも出る**（D48。ユーザーの決定、2026-11-30。§10.1）。このときは後始末がされず、upstream や socket が残りうる（PR #23 のレビューが、POST の後の `kill -QUIT` で、upstream と socket が残ることを確かめた。stack の dump に token の断片はなかった）。番号は変えない（D30 のまま）。hub の終了を待つ側（M2 の relay、M3 の `stop`）は、「1 以外の 0 でない終了では、upstream や socket が残っていることがある」として、残りを探す。
  - **注（2026-12-10。M4 の P5）:** M3 の `stop` は、hub の終了コードを受け取れない（hub は relay が切り離して起動する）ので、終了コードでなく記録で残りを知らせる形になった（`docs/design/m3-lifecycle.md` §0.3 の M1-9、§5.4、§7.3。PR #80。D76、D96）。消さない（D76）。

- **4 にした理由:** (1) 既存の割り当て（1、2、3）は「なぜ止まったか」を表す。後始末の失敗は「止まった後に、何かが残っているかもしれない」という別の種類の事実で、利用者が次にすること（残りを確かめて消す）も違うので、同じ番号に混ぜない。(2) 0〜3 の意味は変えずに、番号を1つ足すだけで済む（3 の次の空き番号）。(3) 元の原因が何であっても 4 を優先するのは、手で片づける必要があるのが、この場合だけだから。元の原因は、ログと `Err`（`errors.Join`）に残る。M2 の relay と M3 の `stop` は、4 を「残りを探して消す」きっかけに使える。
  - **注（2026-12-10。M4 の P5）:** M3 の `stop` は 4 を受け取らず（上の終了コード 2 の項の注）、残りを消さない（D76。知らせるだけ）。4 は、前景で動かした人、テスト、hub を起動した relay（生きている間）が受け取る（D82 の理由）。
- **採らなかった案:** 4 にするのを、後始末の失敗がなければ 0 になる場合（取り消しによる停止）だけに限り、起動の失敗（2）と運転中の終了（3）は、後始末に失敗しても番号を変えずに、ログにだけ残す。ユーザーの決定の文言（停止の途中の後始末）には、こちらのほうが近い。採らなかったのは、2 や 3 で終わったときに「残っているかもしれない」ことが終了コードから分からなくなるため。2 と 3 の意味そのもの（後始末が済んでいる場合の番号）は、どちらの案でも変わらない。こちらに変える場合に直すのは、§6.3 の「優先する」の1行と、この表の注記、§8 の H のテストの期待値（`rm_fails,crash_after` が `PhaseRuntime` になる）だけで、宣言は変わらない。
- CLI（J1）: `mcp-repo-relay hub --config <file> --socket <path> [--name <n>]`。`cli.Run(ctx, args, stdout, stderr)` は `ctx` を受け取る。`internal/cli` の `hub` サブコマンドの入口（`cli.Run` から届く所。`main.go` ではない。§6.3）で、`hub.Run` を呼ぶ前に、標準の `log` を中身を出さない writer に向ける（D34）。
  - **signal は、`internal/cli` の `hub` サブコマンドの入口で捕まえる**（D45。I の実装、PR #23）。`main.go` は `context.Background()` を渡す。前の版の「`main.go` が `signal.NotifyContext` で `ctx` を作る」は採らなかった。理由は D34 の置き場所と同じ: テストは `cli.Run` を直接呼んでテスト用バイナリを hub の役で動かすので、`main.go` に置くと、役のコードに同じ行を書き足すことになり、本番の配線を確かめない。D45 は `hub` の subcommand だけの決まりで、relay の止まり方は M2 で決める（README §12。PR #23 のレビューは、relay は hub と止まり方が違いうるので subcommand ごとに持つのがよい、と申し送った）。`cli.Run` の `ctx` は、テストのプロセスの中から取り消す口として残る。
  - **止まる signal は SIGINT、SIGTERM、SIGHUP**（D43。D22 の「SIGINT と SIGTERM」に足す。ユーザーの決定、2026-11-30）。SIGHUP は、前景の hub の端末（ssh、terminal のタブ）を閉じたときに届く。Go の既定では SIGHUP で即死し（終了コード 129 に当たる）、upstream（自分の process group にいて SIGHUP を受けない）と socket が残る（PR #23 のレビューがコンテナで再現した）。relay が hub を切り離して起動する（M2。README §6.2。§1）と、端末からは来なくなるが、足しておいて害はない。
  - **1回目の signal は、ログより先に `ctx` を取り消す**（stderr への書き込みが詰まっても、停止を待たせない）。**2回目以降の signal は、後始末が済むまで無視する**（D44。warn を1件ずつ出す: `already stopping; waiting for the cleanup of the upstream (SIGKILL would leave the upstream running)`）。後始末（`hub.Run` が上限で区切る。exec 約 28s、docker 約 48s）を必ず最後まで済ませるため。`signal.Stop` は呼ばない: `Run` が戻った後、プロセスが終わるまでに来た signal で、終了コードが signal による死に変わらないように。後始末が固まったときの強制終了の口（watchdog）は M3 で検討する（§11.2）。
    - **注（2026-12-10。M4 の P5）:** M3 で検討し、watchdog は作らないと決まった（D86。`docs/design/m3-lifecycle.md` §6.3）。SIGHUP の扱いも変えない（切り離した hub も SIGHUP で止まる。D43、D86）。
  - **SIGPIPE は、誰も読まない別の channel で受ける**（`signal.Notify(make(chan os.Signal, 1), syscall.SIGPIPE)`。D46）。Go は、fd 1 と 2 への書き込みが EPIPE になると SIGPIPE でプロセスを終わらせるが、SIGPIPE を Notify していれば、書き込みが EPIPE を返すだけになる。stderr の読み手がいなくなっても（`hub … 2>&1 | tee` で Ctrl-C を押し、`tee` が先に終わる）、hub が即死して upstream と socket を残さないため（PR #23 のレビューが再現: 終了 141 で、upstream と socket が残った）。停止の channel には入れない（Notify すると、どの fd の SIGPIPE も届く。クライアントが切れた socket への書き込みでも届き、クライアントの切断で hub が止まってしまう）。`signal.Ignore` は使わない（SIG_IGN は exec をまたいで子に継がれる。実測で、`Ignore` の後に起動した `sh` の `SigIgn` は `0x1000`、`Notify` の後は `0`）。
  - **stdout には何も書かない**（README §15 の「stdout は MCP 専用」を hub に当てはめた。`OnReady` は使わない。`hub.Run` が `hub is ready` を socket のパスつきでログに出す）。**hub が動いている間に自分で stderr に書く行は2種類**: slog の text の行（`time=… level=… msg=…`）と、`mcp-repo-relay: ` で始まるエラーの行（例外は、usage（`--help` とコマンドラインの誤り）と、Go の runtime による終了のときの panic や stack の dump）。`hub.Run` のエラーは、`*config.Error`（1行に1件）や `errors.Join`（1件に1行以上）で複数行になりうるので、**行ごとに** `mcp-repo-relay: ` を付ける（PR #8 で I に任せた点）。コマンドラインの誤りは `mcp-repo-relay: hub: <problem>` と usage で、終了コード 1。`--config` と `--socket` は必須（空も不足）。位置引数は、値を写さずに断る。
  - `RunOptions` は、`Env` に `os.Environ()`、`WorkDir` は空（hub の cwd）、`SecretTimeout` は 0（90s）、Logger は `slog.TextHandler`（stderr、Info）。

## 8. テストの計画

| package | 確かめること | 代役 |
|---|---|---|
| `procenv` | §2.3 の各行（`CleanPath` の `removed` の中身と順番、絶対パスの `name` は PATH がなくても通ること、を含む） | op のモック（実行しない） |
| `config` | 正しい例、既定値、§3.1 の検証の各行、placeholder、壊れた入力で値が出ないこと | なし（`testdata/*.toml`） |
| `secret` | 正常、遅延、4種の失敗、期限切れで `op` が kill されること、呼び出しの回数と順番（`env` が先）、`Check` が全件を返すこと、`Env` が nil でも親の環境が渡らないこと、§4.2 の B の行。group の signal（SIGTERM が group に届く、TERM を無視する子に `KillGrace` の後の SIGKILL、`op` が終わった時点で、pipe を持たない子も SIGKILL） | op のモック（`m.Path()` を `OpProvider.Path` に渡す。名前で実行しない）。**`internal/secret/testdata/bin/fake-op`**（B が足した、この package 専用の代役。POSIX の sh の固定のスクリプトで、名前は `op` ではなく、絶対パスでだけ実行する。op のモックにない動き（process group、任意の出力と終了コード、環境を返す）のため。op のモックは変えていない。`docs/test-doubles.md` への記載は K） |
| `upstream`（exec） | ready、`Stop`（graceful と強制、2回呼ぶ、別の goroutine から）、運転中の終了（`Done` と `Err`。終了コード 0 でも `*ExitError`）、ready の前の終了、ready の時間切れ、`ctx` の取り消し（起動中は止まる、起動後は止まらない）、どの失敗でもプロセスが残らないこと、子が終わっても孫が出力を持ち続けるときに `WaitDelay` で `Done` が閉じ、`Err()` が子の終了コードの `*ExitError` であること、`Done` の後の `Stop` が group の残り（その孫）を片づけること、`Done` の後に `Output` へ書かないこと、渡した環境だけが届くこと、redirect をたどらないこと。reap と `Done` の間の `Stop` が空の group に signal を送らないこと、成功した ready の要求の後でも終わった子を ready にしないこと。**後始末の確認の失敗（`ErrLeftBehind`）は、kill の差し替え口（非公開の `execHooks`）で作る**（`TestLeftBehind`） | 偽 upstream（別プロセス）。偽 upstream にない動き（環境を返す、redirect を返す、孫プロセスを残す）は、C が `main_test.go` に自前の子の役を足す（偽 upstream は変えない）。子の生存は、port ではなく `t.TempDir()` の下のファイルの lock で示す。テストの harness は、port が取られていたら（`address already in use`）別の port でやり直す（テストだけ。`StartExec` はやり直さない。§5.1） |
| `upstream`（docker） | 引数の形、`-e` が名前だけであること、`CLIEnv` と `ContainerEnv` の重ね方、port の取得（複数行と `0.0.0.0` は失敗）、停止の手順（どの経路でも最後に `rm -f`。`stop` が失敗しても進む）、`Done` の後の `Stop` も `rm -f` を呼ぶこと（`crash_after` の後で `Stop` を呼び、`Calls()` の最後が `rm -f <name>` であることを見る。偽では、コンテナが `docker run` のプロセスそのものなので、「CLI だけが終わってコンテナが残る」場面は作れない）、**`rm_fails` で、`Stop` のエラーと、起動の失敗（`rm_fails,exit_early`）のエラーが `ErrLeftBehind` を包むこと**、image なし、daemon なし、失敗でコンテナが残らないこと（`Stop` の直後に `Containers()` が空）。「port は得られたが ready の前に終わる」（`exit_early` + ready の遅延）で `StageExited` になり、戻るまでの時間が `ReadyTimeout` より十分短いこと（細部は §9.3 の F） | 偽の `docker` |
| `hub`（Server） | §6.1 の表、§6.2 の 1〜4、`Connection: X-MCP-Tools` と `Connection: X-MCP-Tools, Authorization` で注入が残ること、`Connection: Upgrade` と `Upgrade` が届かないこと、§6.3 の表、`UpstreamDone` の後に dial しないこと（入口と `DialContext` を別々に）、`Drain` の後に転送中がないこと、SSE を溜めないこと、`Activity()`、§6.4、壊れた応答が Logger と `ErrorLog` に値を出さないこと（§6.3。生の TCP の upstream の役）、Logger が nil でも `slog.Default()` と標準の `log` に落ちないこと。**本文を最後まで受け取ってから渡すこと（D51。PR #27 の比較の S1〜S7 を、時間に頼らない形で）:** `TestBodyBeforeUpstream`（S1。本文を読む前に応答を始める upstream で、本文がそろうまで upstream が呼ばれず、応答が切れず、upstream が本文を全部受け取る）、`TestBodyKeepAlive`（S2。本文を読まずに答える upstream でも、同じ接続の次のリクエストが 200）、`TestBodyNoDeadlock`（S3。書き終えてから読むクライアントと、本文を読む前に 8 MiB を返す upstream で固まらない）、`TestDrainStalledClient` の upload（S4。本文の途中で止まったまま `Drain` すると、期限の内に解け、upstream は呼ばれない）、`TestBodyClientGone`（S5）、`TestExpectContinue`（S6）、`TestBodyMalformed`（S7。400 `bad_request`）、`TestBodyLimit`（上限ちょうどは通り、1 バイト超えは 413。`Content-Length` は読む前に、chunked は終わりを待たずに）、`TestOutgoingBody`（transport に渡すリクエストに `GetBody` がなく、長さが付き、chunked でない。空の chunked は `Content-Length: 0`）。S1 などで upstream が早く呼ばれないことを見るために、20ms だけ待つ所がある（その時間に頼って通るのではなく、D51 の前の形が upstream を早く呼ぶ時間を与えるだけ） | 偽 upstream（プロセスの中）。SSE と dial の数は、テストの中の handler と listener で数える。**SSE のテスト:** handler が1つ目の event を流して flush し、テストが hub ごしにそれを読み終えたという合図を待ってから、2つ目を流す（溜めていれば、1つ目が届かずに止まる。時間に頼らない） |
| `hub`（Run）= **完了条件** | 下 | op のモック、偽 upstream（exec）、偽の `docker` |
| `cli` | `hub` サブコマンドの引数と、Phase から終了コードへの対応（§7 の表の 0〜4 の全部。`errors.Join` に包まれた `*hub.Error` でも取り出せること）。**標準の `log` の向け先（D34）: hub のプロセスを相手に、upstream の役が idle の接続に余分なバイト列（ダミーの token 入り）を書き、hub のプロセスの stderr に出ないこと**。signal（D43、D44、D46）: SIGINT、SIGHUP で終了 0 と後始末、2回目の signal の warn、stderr の読み手が閉じた後の SIGINT でも終了 0 で何も残らないこと | 下の「I のテスト」 |

**完了条件のテスト（`internal/hub`）:** `t.TempDir()` に TOML を書き、`hub.Run` をテストのプロセスの中で動かす（`RunOptions.Env` は必要なものだけ）。unix socket ごしに、MCP Go SDK の client（`_test.go` だけ）で `initialize` → `tools/list` → `tools/call echo_headers` を送り、次を確かめる。exec（G）と docker（H）の両方で行う。この流れが proxy ごしに通ることは、レビューが縮小版で確かめている【レビューの実測】。

- `authorization.matches_expected` が true、`X-Mcp-Tools` が config の値、`host` が `127.0.0.1:<port>`。
- クライアントが付けた `Authorization` と `X-MCP-Toolsets` が、upstream に届いていない。
- `op read` の呼び出しが1回。ログとエラーの全文に、ダミーの token がない。**別のテストで、検証を通る config の、ヘッダの値と `args` にダミーの token を直接書き**（`${secrets.X}` を使わない）、ログとエラーの全文にその token がないことも見る（§4.2。`Redactor` は知らない値なので、`hub.Run` が config の値を出していないことだけが守り）。
- `ctx` を取り消すと、upstream のプロセスが終わってから `Run` が nil で戻り、socket が消えている。
- upstream が自分で終わると、`Run` が `PhaseRuntime` で戻り、socket が消え、プロセス（コンテナ）が残っていない。終わらせ方: `Run` は pid を公開しないので、exec は `[inject.env]` で `FAKE_UPSTREAM_MAX_LIFETIME` を短くする（偽 upstream が終了コード 3 で自分から終わる）。docker は `crash_after`。health の 503（`upstream_exited`）は、ここでは見ない（`Run` は `Done` を見ると `Stop`、`Shutdown` と進むので、503 が返る時間の長さが決まらない。D のテストが、`UpstreamDone` を手で閉じて見る）。
- **後始末の失敗（H。docker と `rm_fails`）:** `ctx` を取り消すと、`Run` が nil ではなく `PhaseCleanup` で戻る。`rm_fails,crash_after=<duration>` では、`PhaseRuntime` ではなく `PhaseCleanup` で戻り、`Err` から `*upstream.ExitError` も取り出せる（`errors.As`）。どちらも、socket は消えていて、ログにコンテナ名を含む error の行がある。exec では、SIGKILL は失敗しないが、**確認は失敗しうる**（Linux で `/proc` が member を見せない、別のユーザーの member で EPERM が続く、など。§2.4）。C は、その経路を kill の差し替え口で作って試している（`TestLeftBehind`）。`hub.Run` からはその口に届かない。**G は、`hub.Run` の差し替え口（非公開の `runHooks`）で、`Stop` や起動が `ErrLeftBehind` を返す upstream を模したテスト（`TestRunLeft`。取り消し、自分で終わった、起動の失敗、listen の失敗）を持つ**（PR #17）。本物の後始末の失敗（docker の `rm_fails`）は H が試す。H は `runHooks` に docker の口（`startDocker`、`checkDockerImage`）を足した（PR #21。`TestDockerLeft` が、取り消し、`crash_after` による終了、`exit_early` による起動の失敗の3つで `PhaseCleanup` を見る）。
- **PATH のログ（G）:** `RunOptions.Env` の PATH に空の要素と相対の要素を入れると、ログに warn の行が1つ出て、除いた要素と、残った要素の数が並んでいる。入れなければ、その行は出ない。exec の子に届いた PATH に、その要素がない（子の環境を返す、自前の子の役で見る）。**`[inject.env]` に空と相対の要素を含む `PATH` を書いた場合も、子に届いた PATH にその要素がなく、warn の行が数だけ（除いた要素を出さない）であること**（D38。G の `TestRunChildEnv/path`）。あわせて、J7 の5つの基本の変数だけが子に届くことと、`[inject.env]` の同じ名前が勝つこと（`TestRunChildEnv`。PR #17 のレビューの推奨 4）。
- `env:` の未設定と、`op` が PATH にない場合は、`op` の呼び出しが 0 回のまま `PhasePrecondition` で戻る。
- **`docker` が PATH にない場合（H）:** `image inspect` も含めて何も実行せず、`PhasePrecondition` で戻る。PATH は空のフォルダだけにし、実行の前に `fakedocker.Resolve` の `ok` が false であることを確かめる（CI の `ubuntu-latest` の `/usr/bin` に `docker` があるかもしれない）。F の `upstream` は絶対パスの `DockerPath` を受け取るだけで名前を解決しないので、このテストは H が持つ（PR #16 のレビュー）。
- **標準の logger の見張り（G）:** `internal/hub/main_test.go` の `TestMain` は、`m.Run()` の間に標準の `log` に何か書かれたら、テストを失敗させる（C の `TestMain` と同じ形。§6.3）。`slog.SetDefault` は呼ばない。`fakeupstream.RunIfChild()`（H は `fakedocker.RunIfChild()` も）は、見張りより前に置く。
- **exec の port の衝突（G）:** `hub.Run` は port を自分で選ぶので、exec の `Run` のテストは、まれに `address already in use` で `PhaseUpstream` になりうる（C のテストでは、Linux で 50 回に 1 回。いまは C の witness が lock のファイルに変わり、衝突の元が減った。PR #12）。C の harness のやり直しは使えない。テストの中だけで `Run` をやり直すか、確率を受け入れるかは G に任せる（`hub.Run` 自身はやり直さない。§5.1）。
- **テストの注意: exec の port の衝突は、ready の後にも起きる**（2026-12-01。`TestRunLeak/ok` が1回落ちた件の、見込みの原因。その回のログはなく、確定はしていない。わざと作った場面では、同じ失敗の文言が出た）。ready の確認は「子が生きている間に、その port で 200（`ready_path` が空なら、HTTP の応答なら status を問わない）が返った」ことしか見ず、起動の直後の子は、生きているが、まだ bind していない。その間に、テスト用バイナリのほかの listener（並行する `Run` の upstream など）がその port を取って ready に答えると、`Run` は ready になり、直後に子が `address already in use` で終わって、`Run` は `PhaseRuntime` で socket を消す（テストの次の dial は `connect: no such file or directory`）。そこで `startReady` は、exec では、ready の後に子自身の `listening on 127.0.0.1:<port>` の行を待ち、その前に `Run` がこの形で終わったら、やり直す（`portTaken` もこの形を拾う）。`TestRunTakenAfterReady` が確かめる。exec の `Run` を ready まで進める helper を新しく作るときも、ready だけで子が listen していると決めない。
- **テストの注意: ready の時間切れは、試みの途中に来ることがある**（2026-12-01。`TestDockerReadyStatus/only_200_is_ready` が CI で1回落ちた件。§5 の注）。どれだけ `ReadyTimeout` を延ばしても、最後の試みが期限で切れることは避けられない（確率は、1回の試みの時間 ÷（100ms + 試みの時間）ほど。実測で約 1〜25%）。時間切れのエラーの中身（status など）を見るテストは、それが「期限の前に終わった最後の試み」のものであることに頼る（`waitReadyWith`）。この規則と、期限の後の成功が ready になることは、試みを差し替えた `TestWaitReadyKeepsTheCauseWhenTheTimeoutCutsAnAttempt` が確かめる（期限の後に終わる試みは、渡された期限の残りまで待ってから返すので、期限の後に終わることは時間に頼らない。前の試みはすぐ返り、1s の期限の内に終わる必要がある）。期限を延ばして通すテストを書かない。

**I のテスト（`internal/cli`）:** 標準の `log` の向け先（D34）は、プロセスの入口の対処なので、`hub.Run` をテストのプロセスの中で動かすテストでは確かめられない。I は、テスト用バイナリ自身を hub のプロセスの役で起動し直す（`internal/cli/main_test.go` の `TestMain` に役の hook を置く。`go` は呼ばない）。**hub の役は、本番と同じ入口（`cli.Run` に `hub --config … --socket …`）を呼ぶ**（標準の `log` の差し替えを役のコードに書き足さない。§6.3）。**upstream の役も、同じテスト用バイナリを upstream の役で起動し直したもの**（hub は config から upstream を自分で起動して port を選ぶので、テストのプロセスの中の handler は upstream の役になれない）。config は `kind = "exec"` で、その役を `command` に書く。upstream の役は、生の TCP の listener で受け、応答の後に、受け取った `Authorization` を含む余分なバイト列を idle の接続に書く。役のコードは `internal/cli` の `_test.go` の中に置く（偽 upstream `internal/testutil/fakeupstream` は変えない）。hub のプロセスの stderr の全文にダミーの token がないことを見る。テストが空振りしていないこと（その経路が実際に通ったこと）の確かめ方と、役の名前などの細部は I に任せる（たとえば、向け先を変えない対照で `Unsolicited response` が出ることを見る）。

- **I の結果（PR #23）:** 役は `cli-test-hub`（`cli.Run` をそのまま呼ぶ）と `cli-test-upstream`（生の TCP）。`TestHubLog` は、固定の1行が stderr に出ること（`Transport` が実際に標準の `log` に書いたこと。空振りでない証拠）と、token の断片がないことを見る。ほかに `TestHubArgs`、`TestExitCode`、`TestPrintError`、`TestHubExit`（Config、Precondition、Secrets、Upstream、Runtime。Listen と Cleanup は `internal/hub` の外からは作れないので `TestExitCode` だけ）、`TestHubStop`（2回目の SIGINT）、`TestHubPipe`（stderr の読み手を閉じてから SIGINT。D46）、`TestHubHangup`（D43）。
- **テストの注意: `net/http` の `readLoop` の 50ms**（`TestHubLog` が Mac で1回落ちた原因。PR #23 のレビューが、go1.26.11 の `transport.go` を読み、実物で再現した）。`Transport` は、応答の本文を読み終えた後、writeLoop がリクエストを書き終えたという報告を `maxWriteWaitBeforeConnReuse`（**50ms**）しか待たない。過ぎると、接続を idle に戻さず、**何もログに出さずに閉じる**。そのため、upstream の役が書いた余分なバイト列は閉じた接続に届き、固定の1行は出ない（役の `write` は成功する）。見かけは「別の経路に漏れた」と区別できない。I は、(a) 余分なバイト列を書くときは、役が応答の前に 200ms 待つ（writeLoop の報告を先に来させる）、(b) 書く前に、hub が接続を閉じたかを `Peek`（10ms の締め切り）で見て、閉じていれば書かずに報告する、の両方を入れ、テストは (b) の報告があったときだけ送り直す（最大3回）。(b) の報告なしに1行が来なければ、すぐ失敗にする（送り直しで本物の漏れを覆わない）。同じ形のテスト（idle の接続に書く upstream の役）を作るときは、この2つを写す。
- **テストの技法: 接続が idle に戻ったかは、`httptrace` の `PutIdleConn` で直接確かめる**（PR #29 の `TestUpstreamDoneIdle`。`internal/hub/server_test.go`）。上の 50ms の理由で、`Transport` が応答の後に接続を idle の pool に戻すかは決まらない（負荷のある機械では、何もログに出さずに閉じる）。upstream の側から見た「接続が閉じた」は、hub の反応と区別できない。`PutIdleConn` は、接続を pool に戻したときに呼ばれ（`err` は nil）、捨てたときは呼ばれない（helper の `traceIdle` が、reverse proxy の `RoundTripper` を包んで `httptrace.WithClientTrace` を付ける。`Transport` そのものは替えない）。そこで、テストは hub の handler が戻るのを待ってから、呼ばれた回数と値を見て、0 回のときだけ（新しい接続で）送り直し（上限つき）、それ以外の結果は失敗にする。時間を延ばして通すのではなく、前提が成り立ったことを確かめてから本題を見る。idle の接続を前提にするテストを作るときは、この形を使う。
- **stderr が「読まれないまま詰まっている」と、hub の停止は進まない**（PR #23 の再レビューの実測: 読み手はいるが読まない pipe を 64 KiB 以上埋めてから SIGINT すると、60 秒たっても止まらず、upstream も socket も残った。読み手を終わらせると EPIPE で進み、終了 0 で何も残らなかった）。1回目の signal はログより先に取り消すが、`hub.Run` 自身のログ（`stopping the hub` など）は、書けるまで止まる。**M1 では直さない。** M2 で、relay は hub の stderr を pipe ではなくファイル（`hub.log`）に向ける。M3 で、上限を過ぎても `Run` が戻らなければ、ログより先に終了コード 4 で終わる watchdog を検討する（§11.2）。
  - **注（2026-12-10。M4 の P5）:** M3 で検討し、watchdog は作らないと決まった（D86）。relay が起動した hub は stderr をファイル（`hub.log`）に書くので詰まらず、詰まりうるのは前景の hub の stderr で、そこには人がいる（SIGKILL）、という理由（`docs/design/m3-lifecycle.md` §0.3 の M1-7、§6.3）。この項の振る舞いは、前景の hub ではそのまま。

制約の守り方（別プロセスは、テスト用バイナリの起動し直しと固定のスクリプトだけで、`go` を呼ばない）:

- `op` と `docker` の解決先: 名前での解決が起きるのは `procenv` だけなので、`hub.Run` のテストは、実行の前に `RunOptions.Env` の PATH を `opmock` と `fakedocker` の `RequireFirstInPath` に渡す。「`op` が見つからない」テストは、PATH を空のフォルダだけにして、`opmock.Resolve` の `ok` が false であることを確かめてから実行する（M1 は PATH を補わないので、これで本物に届かない。M3 で補完を入れるときに、差し替えの口を足す）。
  - **注（2026-12-10。M4 の P5）:** M3 で入った（PR #73。D92）。補うフォルダは `internal/cli` の unexported な変数 `completeDirs` で、`internal/cli` の `TestMain` が、どの役でも最初に空にする（`docs/design/m3-lifecycle.md` §8.3）。補うのは cli の入口だけで、`hub.Run` は補わないので、`internal/hub` のこの形は変わらない。
- ダミーの token は `github_pat_dummy` で始める。socket は `t.TempDir()` の下の 0700 のフォルダに置く。この Mac の `$TMPDIR` は 49 文字【実測】で、`t.TempDir()` はその下に `<テスト名><乱数>/001/` を足す。macOS の上限に収まるように、socket を使うテストは名前を短くし、フォルダは `s`、socket は `h.sock` にする。helper が長さを見て、超えていたら理由つきで失敗させる。**それでも上限に収まらないときに限り、`os.MkdirTemp` の短い名前のフォルダ（0700）に置き、`t.Cleanup` で消してよい**（U7。§6.4）。
- **race detector:** 第1波では、`dev` コンテナと CI が `CGO_ENABLED=0` で、`-race` は走っていない（作者の一部が `CGO_ENABLED=1` を付けて手で実行しただけ）。有効にする（U4。ユーザーの決定、2026-11-30）。形（`m1-race`、PR #14）: 全体は `CGO_ENABLED=0` のまま、Linux だけの step で `CGO_ENABLED=1 go test -race ./...` を、CI の `test` job と `scripts/dev.sh check` に足す。`dev` の image は変えない（gcc は image にある。CI の ubuntu でも動いた）。macOS では、**`scripts/test-darwin.sh --race`**（opt-in）で、race つきのテスト用バイナリを `dev` コンテナでクロスビルドし（darwin の race は cgo を要さないので `CGO_ENABLED=0` のまま）、Mac で実行する（**U10**。ユーザーの決定、2026-11-30。`m1-darwin-race`、PR #26）。ふだんは付けず、プロセスを扱う変更（socket、lock、子プロセスの起動と停止、signal）の PR と、マイルストーンの区切りで使う。CI は変えない（Linux だけ）。race つきのバイナリは `bin/darwin-test-race/` に置き、race なしの `bin/darwin-test/` と分ける。時間は、race なしの約 42 秒に対して約 61 秒（README §14.2）。クロスビルドと、Mac の上で全 package が通ること、検出が効くこと（テストの中の race、子の役の中の race、テストの後に始まる race の終了コード 66）は、PR #25 のレビューと PR #26 が確かめた。PR #14 は merge 済み（第2波の途中）。それより前の PR は、自分の package に `scripts/dev.sh env CGO_ENABLED=1 go test -race -count=1 ./internal/<pkg>/` を1回かけていた。
- **race のもとでの時間**（D42。オーケストレーターの判断、2026-11-30）: race つきのバイナリは、終了コード 0 で終わるたびに約 1 秒眠る（`GORACE` の `atexit_sleep_ms` の既定）。このリポジトリのテストは、テスト用バイナリ自身を子として起動し直す（偽 upstream、偽の `docker`、自前の子の役、I の hub の役）ので、子ごとに積み上がる。**`m1-race-children`（PR #25）の形:**
  - テスト用の代役（偽 upstream、偽の `docker`、package 専用の upstream の役、`tools/mcp-host-probe` の子）には `GORACE=atexit_sleep_ms=0` を渡す。helper は `internal/testutil/raceexit`（`Entry`、`Env`。`Env` は、呼ぶ側が設定した `GORACE` を、空でも残す）。偽の `docker` の shim は自分で設定する（すでに設定されていれば残す）。op のモックはシェルスクリプトなので要らない。
  - **製品のコードを子として動かす役には渡さない**（`internal/cli` の hub の役。M2 では relay）。眠りは、処理の後に遅れて起きる race を見つける最後の機会で、hub の役のコードの一部（signal、`log.SetOutput`）はほかのテストでは動かない。渡すと、`hub.run` が戻ってから 300ms 後の race を、cli のテストが見逃した（PR #25 のレビューの実測。オーケストレーターの判断）。子の環境を厳密に比べるテスト（`TestRunChildEnv`、`TestRunPath`、`TestChildStartRecord` など）にも渡さない。
  - **子を起動する harness は、集めた子の出力を `raceexit.RequireNoReport` に渡す**（`WARNING: DATA RACE` があればテストを落とす）。子の中の race は、子の stderr に報告が出て、終了コード 0 の代わりに 66 で終わるだけで、upstream の停止は終了コードを見ず、stderr はログか harness の buffer にしか届かないので、親が見ていなければ見逃される。M2 の harness（relay を子として起動するもの）も同じにする。
  - 効果: 2 CPU で、race つきの全体が約 119 s から約 53 s。CI の race の step は約 150 s から約 98 s。
  - 渡していない子を使う、時間に余裕のないテスト（「`ReadyTimeout` より十分早く戻る」、`docker stop -t 1` など）は、`StopGrace` を 2 秒以上、時間の上限を 10 秒程度にする（F、H、I。§9.3）。

代役に足すもの: 偽の `docker`（§5.3）だけ。op のモックは変えない（`op read` に決まったので、足すものがない。J2）。偽 upstream も変えない（SSE を小出しにする tool は、テストの中の handler で足りるので M1 では作らない）。package 専用の代役（op のモックや偽 upstream にない動きのためのもの）は、その package の `testdata/` か `main_test.go` に置いてよい（B の `fake-op`、C と G の自前の子の役、I の hub の役）。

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
| G | `m1-hub-run` | `internal/hub/`（`run.go`、`main_test.go`（`fakeupstream.RunIfChild` と、標準の logger の見張り）） | P、A、B、C、D | `internal/hub/run_test.go` | §7 の順番。**exec で M1 の完了条件のテストが通る。** `kind = "docker"` は、H が入るまで `PhaseUpstream` と `errors.ErrUnsupported` を返す（H、PR #21 が、この分岐を docker の実装に置き換え、`TestRunDocker` を消した）。PATH のログ（§8）。`PhaseCleanup` への振り分け（§6.3）を実装する（模したテストは G の `TestRunLeft`、本物の失敗は H）。`TestMain` の標準の logger の見張り（§8） |
| K | `m1-readme` | `README.md`、`docs/manual-test.md`、`docs/test-doubles.md`（題、冒頭の「どちらも…」の文と表、§5） | E（同じファイルを触る）。メモの直し（`m1-memo-fixes`）の merge の後。コードには依存しない | - | §10.2 の全部（README の外の分も）。CLAUDE.md の変更の案は、PR の本文に書く |
| H | `m1-hub-run-docker` | `internal/hub/`（`run_docker.go`、`run.go` の分岐、`main_test.go` に `fakedocker.RunIfChild` を足す）、`README.md`（冒頭の Status と §12 の、M1 の状態だけ） | F、G、K | `internal/hub/run_docker_test.go` | docker でも完了条件のテストが通る。§7 の 3 と 4。後始末の失敗が `PhaseCleanup` になること（§8。`rm_fails`） |
| I | `m1-hub-cli` | `internal/cli/`（`main_test.go` を含む）、`cmd/mcp-repo-relay/main.go` | G | `internal/cli/cli_test.go` と、標準の `log` のテスト（置くファイルは I に任せる。`internal/cli/` の `_test.go`。hub の役と upstream の役も） | §7 の CLI と終了コード（0〜4）。標準の `log` の向け先（`internal/cli` の `hub` の入口。`main.go` ではない）と、そのテスト（D34。§8 の「I のテスト」）。`scripts/build-darwin.sh` のバイナリで、偽 upstream を相手に手で動かして確かめる |

- **第1波（6本を並行）:** P、A、B、C、D、E。触るファイルが重ならない。**2026-11-30 に6本とも merge 済み**（PR #7〜#12）。
- **第2波（3本を並行）:** F、G、K。契約のずれは G で初めて出るので、G は第1波の merge の直後に始める。K は、このメモの直し（`m1-memo-fixes`）が merge されてから始める（§10.2 を README に写すため）。第2波と並行して、`m1-memo-fixes`（このメモ）、`m1-race`（race detector。U4。PR #14）、`m1-hub-closed-early`（`TestUpstreamClosedEarly` の不安定の直し。PR #15）、`m1-config-followup`（A の後追い。触るのは `internal/config/` だけ。§9.3 の A）が進む。
- **第3波（2本を並行）:** H、I。実装は並行するが、**merge は I を先に、H を最後にする**（H が README の M1 の状態を直すため。§10.2）。
- **結果（2026-11-30）:** 第2波と第3波もすべて merge 済み。PR の番号は、G が #17、F が #18、`m1-config-followup` が #19、K が #20、H が #21、CLAUDE.md の M1 の決まり（`docs-claude-md-m1-rules`）が #22、I が #23（I を #23 で先に、H を #21 で最後に merge した）。`m1-memo-fixes` は #16、`m1-race` は #14、`m1-hub-closed-early` は #15。M1 の完了は README §12。この節の表と下の §9.3 は、依頼したときの決まりを残し、各 PR の「結果」を添えた。
- `go.mod` と `go.sum` を触るのは A だけ（MCP Go SDK は、すでに直接の依存）。`.golangci.yml` と CI の workflow は、表のどの PR も触らない（CI の workflow は `m1-race` が変える）。README を触るのは K と H だけ（例外: `m1-race`（PR #14）が README §14.2 を変える）。`TestMain`（`main_test.go`）と `doc.go` は、表に書いた PR が作り、後の PR が書き足す。
- **README への反映は、hub の組み立て（G）から外して、K にした。** 文書だけで、G のコードと触るファイルが重ならず、G のレビューが組み立てに集中できる。決定は出そろっているので、コードを待たずに書ける。
- **`procenv`（P）は、単独の PR のままにする。** B か D に同梱すればレビューが1回減るが、(1) PATH の解決は、本物の `op` に届くかどうかを左右する箇所（D20）で、規則（§2.3）だけを見るレビューにしたい。(2) B と D は第1波の中でレビューが重い2本で、同梱すると、関係のない指摘で `procenv` の merge が遅れ、G が始められない。(3) 宣言は3つで、依頼もレビューも短く済む。

### 9.2 どの PR にも共通の決まり

- **PR #6（このメモ）を main に入れてから依頼する。** 実装の PR は、このメモを触らない。§2 の契約や、ここに書いた決まりを変えたくなったら、実装の前に報告する（メモは作者が直す）。
- エラーの文言: 英語。小文字で始め、末尾に句点を付けない。値（secret、§4.2 の冒頭の「出さない」値、子の出力）を入れない（`config` 自身のエラーは、どの値も入れない。§3）。package 名の接頭辞は付けない（包む側が文脈を足す。CLI が先頭に `mcp-repo-relay: ` を付ける）。
- 公開する名前には、doc comment を書く（§2.2 の宣言のままでは、リポジトリの lint で doc comment の指摘が出る【レビューの実測】）。
- **secret と upstream のバイト列（第1波で決まったこと。例外なし）:** hub 自身が書くもの（ログ、エラー、応答）に、(a) token を書きうる config の値（`[inject.headers]` と `[inject.env]` の値、`args` の各要素。原文も展開した後も）と `env:` の参照の名前、(b) secret、(c) upstream が決められるバイト列（応答の中身、upstream が送ったヘッダ、それを引用する Go のエラーの文言 `err.Error()`）を出さない。`image`、`command`、`path`、`ready_path`、port、timeout、コンテナの名前、キーの名前、形の正しい `op://` の参照は出してよい（範囲の正本は §4.2 の冒頭。出さない実装も決まりに反しない）。`Redactor` には頼らない。**upstream のバイト列を引用しうるエラー**（`net/http`、transport、parser など、このリポジトリの外のエラー）をログに出すときは、`err.Error()` を出さず、固定の分類の文字列と型の名前だけにする（`internal/hub/server.go` の `proxyError` が手本）。このリポジトリの package が返すエラー（`upstream` の `ErrLeftBehind` を包むエラー（pid、コンテナ名）、`secret.Error`、`config.Error`）は、文言に値を入れない決まり（§9.2 の上の行）なので、その文言はログに出してよい（§6.3 の後始末の失敗のログ）。`secret.Error.Detail` は `op` の stderr で、upstream のバイト列ではないが、伏せられない表示専用の値として §4.1 の1行にだけ出す。細部は §4.2、§6.3（D34）。
- `scripts/dev.sh check` を通す。A と K 以外は `scripts/test-darwin.sh` も通す。`m1-race`（PR #14）が入れば、`check` が Linux で `-race` もかける（PR #14 は merge 済み。いまの `check` は race も含む）。入るまでは、自分の package に `-race` を1回かける（§8）。作者とは別のワーカーがレビューする。
- **第2波から: 食い違ったときの優先は、main のコード、依頼文、このメモの順**（第1波のコードはレビューを経て merge 済み）。食い違いは報告に書く。
- 下の「任せる」は、担当者が決めてよい点。決めた内容は、PR の本文に1行ずつ書く。

### 9.3 PR ごとの決まりと、任せる点

**P（`m1-procenv`）**
- 決まり: §2.3 の全部（空の `name`、PATH がない場合と空の場合の扱い、`CleanPath` の `removed`、要素がすべて除かれたときに `PATH=` が残ること）。ログは出さない（`removed` を返すだけ。出すのは `hub.Run`）。
- 任せる: 内部の構成。
- **結果（PR #7、merge 済み）:** メモの抜け2つは、作者の読みで決まり、§2.2 と §2.3 に入れた（`PATH=` は空の要素1つ。`filepath.Join` で畳む）。自分のプロセスの PATH を読まないことは `TestLookPathIgnoresProcessPath` が固定している。G の warn に残った要素の数を足すこと（§2.1）は、このレビューから。

**A（`m1-config`）**
- 決まり:
  - fixture は §3 の種類の一覧。
  - duration の書式は Go の `time.ParseDuration`（`"30s"`、`"30m"`）。
  - `Problems` の並び: 構文エラーは、その1件だけ。それ以外は、`Key` のバイト順、同じ `Key` の中は `Message` のバイト順。
  - `Error()` は、1行に1件。`<source>: <key>: <message>`（構文エラーは `<source>:<line>: invalid TOML syntax`、行が分からなければ `<source>: invalid TOML syntax`）を改行でつなぐ。
  - `Headers` の「名前順」は、`http.CanonicalHeaderKey` に通した名前のバイト順（`Name` は書かれたとおりのまま）。`Env` は名前のバイト順。
- 任せる: 個々の `Message` の文言（§9.2 の方針の中で）、`Template` の内部の形、`testdata` の構成。
- **結果（PR #8、merge 済み）:** 空の `image` と `command` を断る、空白と制御文字は Unicode の区分、kind が不明なら kind に依る検査を飛ばす、`Problem.Key` の形（§2.2）、キーの名前はエラーに出す（U5）。§3 の「16進40桁」「行番号が合う」「10 種類」は直した。
- **A の後追い: `m1-config-followup`**（`internal/config/` だけ。オーケストレーターの判断、2026-11-30。§3.1）: (1) `image`、`command`、`args` の NUL を断る（D35）。(2) `path` と `ready_path` の `%` を断る（D36）。(3) `Template.String()` の doc comment（「ログに出してよい」）を、§2.2 のとおり「ログとエラーに出さない」に直す。`Template` に `fmt.Formatter` や `slog.LogValuer` は足さない（M1）。G と並行してよい（G は `path` をそのまま渡すだけで、この PR の挙動に依らない）。**結果（PR #19、merge 済み）:** 3点とも入った（`validate.go` の `msgNUL`、`msgPathPercent`、`template.go` の doc comment）。

**B（`m1-secret`）**
- 決まり:
  - 期限切れと取り消しの signal は、`op` の process group に送る（SIGTERM、`KillGrace` の後の SIGKILL とも）。
  - `EnvProvider` は、同じ名前が複数あれば最後のものを使う（`procenv.Get` と同じ。B は `procenv` を import しないので、自分で書く）。
  - `Redactor` と `Value` のゼロ値は、§2.2 のコメントのとおり（行の中の一致、改行を含む値は行に分ける、8 バイト未満は対象外、同時の `Write`、ゼロ値の `Reveal()` は `""`）。
- 任せる: `Detail` の整形の細部、`Kind.String()` の文言、stdout の上限超えの見つけ方、64 KiB を超える行を置き換える文言。
- **結果（PR #10、merge 済み）:** signal は自前で group に送る（§4）。取り消しと期限切れでは、`op` の後に group に残りがあれば SIGKILL、成功の経路では kill しない（オーケストレーターの判断。M4 で見る）。`env:` の参照はエラーに写さない（オーケストレーターの判断。§4.2）。`WaitDelay` は `KillGrace` + 1s のまま（M4）。`Detail` は `Error()` に入れない（G がログに出す。§4.1）。代役 `fake-op`（§8）。

**C（`m1-upstream-exec`）**
- 決まり:
  - `Options` や spec が不正なとき（`ReadyPath` が空、`ReadyTimeout` が 0 以下、`Port` が 0、`Path` が絶対パスでない）は、何も起動せずに `*StartError`（`StageSpawn`）を返す。
  - `ExitError.Signal` は、`syscall.Signal` の `String()` の値（`syscall.SIGKILL.String()` など。テストも、この式と比べる）。
  - `Output` の書き方、`cmd.WaitDelay` と、そのときの `Err()`、`Done` の後の `Stop`、`ErrLeftBehind` は、§2.4。`ErrLeftBehind` の宣言は `upstream.go` に置く（F も使う）。`ErrLeftBehind` を包むエラーの文言に、pid を入れる。
  - 偽 upstream にない動きのテスト（環境を返す、redirect を返す、出力を持ったままの孫を残す）は、`main_test.go` に自前の子の役を足して行う（§8）。偽 upstream は変えない。
- 任せる: ready の確認の実装、group に残りがないことの確かめ方、`WaitDelay` の値（F が同じ値を使えるように、package の中の定数にする）、ログの項目（§2.4 の「出してよいもの」の中で）。
- **結果（PR #12、merge 済み）:** `WaitDelay` は 500ms（`waitDelay`）。ready の確認は `http.Client` を使わない。group の確かめ方と、reap の後の signal の規則（§2.4。残る窓は U3）。分からないときは「残っている」に倒す。取り消しのエラーは `*StartError` ではない。`Output` は包む。`Env` を型で守る変更（§2.2 の宣言の変更）は M1 では入れない（オーケストレーターの判断）。CI で 10 回に 1 回落ちた port の衝突は、テストの側で直した（§8）。F が使う非公開の部品は PR #12 の本文の「For the next PRs」（`waitReady`、`readyTarget`、`outputWriter`、`waitDelay`、`cleanupMargin` など。harness と `signalRecorder` は `exec_test.go`）。

**D（`m1-hub-server`）**
- 決まり:
  - §6 の全部（`pr.Out.Trailer = nil`、health への `GET` 以外は 405、`ErrorLog` の行き先、`Activity()` が数えるもの、親フォルダがないときのエラー、`CloseIdleConnections`）。
  - テストは `package hub`（内部のテスト）に置く。G と H が同じ helper を使えるようにするため。
  - socket のテスト用の helper は `testSocketPath(t testing.TB) string`（`socket_test.go`）。`t.TempDir()` の下に 0700 のフォルダ `s` を作り、`<フォルダ>/h.sock` を返す。OS の上限を超えていたら、理由つきでテストを失敗させる。
  - `UpstreamDone` の2つの確認は、別々に試す（§6.3）。SSE のテストのやり方は §8。
- 任せる: `Drain` の実装（応答中の数え方と、取り消し方）、エラーの本文の `message` の文言、ログのレベル。
- **結果（PR #9、merge 済み）:** §6 に入れた（`Drain` の約 1s、`Activity` の定義、dial を断ったら 503、停止中を優先、trailer、101、4つ目の検査と順番、macOS の 103 バイト、転送の失敗のログと `ErrorLog` の固定の1行）。標準の `log` の経路は I に回した（D34）。G と H は、D のテストの helper（`startHub`、`testHub`、`startUpstream`、`requireNoSecret`、`logBuffer`、`startBrokenUpstream` など。一覧は PR #9 の本文の「For the next PRs」）を使い回し、同じ名前を宣言し直さない。

**E（`m1-fakedocker`）**
- 決まり:
  - **`docs/test-doubles.md` の新しい節は、末尾に §6 として足す。既存の節の番号を変えない**（CLAUDE.md と README が「§1.1」「§2.3」「§3」を指している）。冒頭の表に1行足し、「偽の `docker` コマンドは、ここにはない」の1文を直す。§5 は触らない（K が直す）。
  - 偽 upstream は変えない。`fakeupstream.Main` は、自分で listen し、期待する `Authorization` を自分のプロセスの環境から読むので、そのままは使えない。`fakeupstream.NewHandler` を使い、引数の規則は写す。
  - 環境変数の名前: `FAKE_DOCKER_BIN`（shim が起動するテスト用バイナリ）、`FAKE_DOCKER_STATE`、`FAKE_DOCKER_CALL_LOG`、`FAKE_DOCKER_FAIL`、`FAKE_DOCKER_READY_DELAY`、`FAKE_DOCKER_MAX_LIFETIME`。
  - `crash_after` は `FAKE_DOCKER_FAIL=crash_after=<duration>` と書く。helper は、`SetFail(kinds ...FailKind)`（複数を渡すと、カンマでつなぐ。引数なしで解除）と別に `SetCrashAfter(d time.Duration)` を持ち、両方を設定したら1つの `FAKE_DOCKER_FAIL` にまとめる。
  - `rm_fails` と、`BinDir()` / `Path()` が絶対パスを返すことは、§5.3。
  - `FAKE_DOCKER_READY_DELAY` の間: 状態はすぐに書き、`docker port` は成功する。port は bind してあるが、遅延が過ぎるまで接続を受け付けない（ready の `GET` は、1回ごとの期限で失敗する）。F の「ready の時間切れ」のテストが、これに乗る。
- 任せる: 状態のファイルの形式、helper の内部、`docker stop` が待つ間隔。
- **結果（PR #11、merge 済み）:** レビューの後に4点を直した（オーケストレーターの判断。§5.3）: `exit_early` と `READY_DELAY` の両方で「`docker port` は成功したが ready の前に終わる」場面を作る。`crash_after` の起点は最初のリクエストに応答した後。`--port` を省いたら 8082 とみなして `-p` と比べる。`docker stop -t 0` は 64 で、`-t` が上限として効くことをテストで見る。メモにない helper と細部も §5.3 に入れた。`docs/test-doubles.md` の題、冒頭の文、§5 は K が直す。

**F（`m1-upstream-docker`）**
- 決まり:
  - `CheckDockerImage` が使う field（§2.2）。`docker stop -t` の秒（§5）。失敗の後始末で `rm -f` を繰り返すこと（§2.4）。`Stop` は、どの経路でも最後に `rm -f`（§2.4）。
  - `docker run` が ready の前に終わったとき: 終了コード 125 は `StageSpawn`、それ以外は `StageExited`。どちらも `Err` は `*ExitError`。
  - image がないときの案内文は持たない（H が持つ。§7）。
  - `rm -f` の終了コードを必ず見る。やり直しても 0 にならなければ、`Stop` と、起動の失敗のエラーは `ErrLeftBehind` を包み、文言にコンテナ名を入れる（§2.4）。`rm_fails` のテストを置く（§8）。`docker run` の CLI にも、C と同じ `cmd.WaitDelay`（`waitDelay`、500ms）を設定する。
  - **`docker run` の CLI の process group に signal を送るなら、C と同じ規則**（reap の後は、group に member がいると確かめてから送る。C の `signalGroup` を通す。§2.4）。
  - ready のループ: 接続の EOF と reset も「待って繰り返す」として扱う（§2.4。偽の `docker` ではこの形は出ないので、偽物で通っても安心しない）。
  - `main_test.go` の `TestMain` に `fakedocker.RunIfChild()` を足す（標準の logger の見張りより前）。`f.Env(...)` を `CLIEnv` に渡し、名前で実行する前に `f.RequireFirstInPath`。（「`docker` が PATH にない」テストは F ではなく H が持つ。§8）
  - `Stop` の直後に `f.Containers()` が空であることを見る。
  - **「port は得られたが ready の前に終わる」**は、`SetFail(FailExitEarly)` + `SetReadyDelay(d)`（`d` は 300ms〜1s）で作る。期待値は `StageExited`。あわせて、**`StartDocker` が戻るまでの時間が `ReadyTimeout` より十分短いこと**も見る（`ReadyTimeout` は `d` より数秒長くする。stage だけでは、`ReadyTimeout` の後でまとめて `Done` を見る実装を見逃す）。`exit_early` だけなら、port の段階の終了（`StageExited`）。
  - `crash_after` は最初の応答（ready の `GET`）から数える。`SetReadyDelay` と重ねない。値は 100ms 以上。
  - `docker stop -t` は 1 以上（`-t 0` は偽物で 64）。`-p` のコンテナの port と upstream の port を揃える（`--port` がなければ 8082）。docker の upstream の `args` に `--listen-host` を付けない。
  - 偽物に合わせた期待値を置かない: ready の遅延の間の失敗の形、SIGKILL された `docker run` の終了コード（偽物では -1）（§5.3）。
  - テストの port の衝突には、C の harness のやり直し（`exec_test.go` の `run`）を使える。
  - 後始末の全体の期限（`StopGrace` + 30s、最後の `rm -f` に 10s を取り置き、期限で `ErrLeftBehind`。D37。§2.4）。ready の確認の URL は `url.URL{Scheme, Host, Path}`（D41）。
  - race のもとでの時間（D42。§8）: 時間に余裕のないテストは、`StopGrace` を 2 秒以上、時間の上限を 10 秒程度にする。
- 任せる: `rm -f` が 0 以外のときの待ち方と回数、`docker port` を繰り返す実装。
- **結果（PR #18、merge 済み）:** 決まりのとおり。D37 の後始末の期限は、内訳と、SIGKILL の後の CLI の待ちに取り置きから最低 500ms を借りる例外を含めて §2.4 に入れた。port の待ちと ready の待ちは `ReadyTimeout` の1つの予算（§5）。起動の前に、コンテナの名前の形、image、label のキー、`ContainerEnv` の名前も検証する（§5）。ready の確認の URL は `url.URL{Scheme, Host, Path}`（D41。C の `readyTarget` を直した）。image をログに出さない。

**G（`m1-hub-run`）、H（`m1-hub-run-docker`）、I（`m1-hub-cli`）、K（`m1-readme`）**
- 決まり: §7 と §8（G、H）。§7 の CLI（I）。§10.2（K）。G と H は README の本文を触らない（H は、M1 の状態の行だけ）。
  - G: `CleanPath` の `removed` のログ（§2.1。メッセージと `removed` の名前は、書いてあるとおり。除いた数と残った数の属性も出す）。`PhaseCleanup` への振り分けと、そのログ（§6.3）。G は差し替え口で模した後始末の失敗のテスト（`TestRunLeft`）を持ち、本物の失敗（docker の `rm_fails`）は H が持つ（§8）。
  - H: 後始末の失敗のテスト（§8。`rm_fails`）。
  - G: `main_test.go` に、自前の子の役（環境を返す exec の upstream）を足してよい（§8 の PATH のテスト。偽 upstream は変えない）。
  - **G と H のログとエラー（§4.2。PR #8、#9、#10、#12）:**
    - `*config.Config`、`config.Pair`、`config.Template`、`[]config.Template`、`Template.String()`、secret の `Error.Ref`、`ExecSpec`、`DockerSpec` を、ログ、エラー、`%v`、`%#v` に渡さない。
    - upstream が決められるバイト列を出さない（D34）。`Server` の Logger は `Redactor` を通らないが、`Server` は upstream のバイト列を出さないので、それでよい。
    - **`Redactor` に渡すのは、解決した secret だけ**（U6。PR #9 のレビューと D の PR の本文の「展開した値も入れる」は採らない。§4.2）。
    - 漏れのテストに、検証を通る config のヘッダの値と `args` にダミーの token を直接書いた場合を足す（§8）。
  - **G の `hub.Run`（§4.1、§7。PR #8、#10、#12）:** `Resolver.Check` を必ず通す。`KindUnavailable` は `PhasePrecondition`。`op` を探さないときは `OpProvider{}`（`Path` は空）のまま登録してよい。`PhaseSecrets` に振る前に `Run` の `ctx` を先に見る。`KindFailed` は `Detail` と `ExitCode` を error のレベルで1行出す（**`ctx` を見た後に出す。止められた結果の失敗では出さない**。PR #17）。`StartExec` のエラーは `ErrLeftBehind` を先に見る（取り消しは `*StartError` ではない）。`CheckSocketPath` のエラーは、すべて `PhasePrecondition`。`Drain(5s)` は最大で約 6s。`Template` には constructor がないので、テストは TOML を `Parse` して `Config` を作る。`Expand` の `lookup` は、`Headers` では secret だけ、`Env` と `Args` では `RefPort` にも答える。URL は自分で作らず、`path` と `ready_path` はそのまま渡す（`%` は config が断る。D36）。展開後の `[inject.env]` の値の NUL は `PhaseSecrets`。`Serve` の失敗と upstream の終了が同時なら `PhaseRuntime`（§6.3）。テストの Logger は JSON と text の両方（`slog.NewMultiHandler`）で、漏れの検査は両方の全文を見る。差し替え口 `runHooks` は `startExec` と `newResolver` を持つ（PR #17）。`stopTimeout` と `runWait` は exec の数字だった（D37。H、PR #21 が kind ごとにした。§2.4）。exec の子の最終の環境の `PATH` の掃除（D38。PR #17 で実装済み）。
  - **G のテスト（§8）:** `TestMain` の標準の logger の見張り。`slog.SetDefault` を呼ばない。D の helper を使い回す（§9.3 の D）。socket を使うテストの名前は短くし、収まらなければ `os.MkdirTemp`（U7）。exec の port の衝突の扱い（§8）。「upstream が余分なバイト列を書く」テストは G ではなく I が持つ。
  - **H:** F の決まりのうち、偽の `docker` の使い方（`RunIfChild`、`RequireFirstInPath`、`crash_after` と `SetReadyDelay` を重ねない、`-t`、port、`--listen-host`、偽物に合わせた期待値を置かない）は、H にも当てはまる。`PhaseRuntime` のテストの `crash_after` には、ready の後の `Run` の組み立て（listen など）の分の余裕（500ms〜1s）を持たせる。`[inject.env]` の名前は `-e NAME` でコマンドライン引数に出る（U5）。
  - **H への申し送り（PR #17、#18 のレビュー。オーケストレーターの判断、2026-11-30）:**
    - `CheckDockerImage` は、`ctx` の取り消しでも `*StartError`（`StagePreflight`。`ctx.Err()` を包む）を返す。`PhasePrecondition` に振る前に、`errors.Is(err, context.Canceled)`（と `Run` の `ctx`）を先に見る（`image inspect` の最中の Ctrl-C で、終了コードが 0 ではなく 1 にならないように）。→ **PR #21 のレビューで、`Run` の `ctx` だけを見る形に狭めた**（§7。オーケストレーターの判断）。
    - 「image がない。`docker pull <image>` を実行する」の案内は、docker を起動できないエラー（`fs.ErrNotExist`、`fs.ErrPermission` を包むもの）には出さない。→ H は `syscall.Errno` を包むかで見分けた（§7）。
    - port の待ちと ready の待ちは、`ReadyTimeout` の1つの予算（§5）。
    - 「`docker` が PATH にない」テストは H が持つ（§8）。
    - `stopTimeout` と `runWait` を kind ごとにする（docker の後始末は `StopGrace` + 30s。D37）。`runHooks` に docker の口を足し、`prepare` に `LookPath("docker")` を足す。起動の後の終わり方は、すべて G の `finish` を通す。
    - 展開後の `[inject.env]` の値の NUL は、`-e` で渡す前に断る（G と同じ検査。§7 の 6）。
    - docker では、子の環境の `PATH` に2回目の `CleanPath` をかけない（`CLIEnv` は手順 1 で掃除した hub の環境そのまま。`ContainerEnv` の `PATH` は config が断っている。D38。§2.1）。
    - G のテストの Logger は JSON と text の両方（`slog.NewMultiHandler`）で、漏れの検査は両方の全文を見る（PR #17）。H も、docker の経路に同じ検査をかける。
    - `internal/hub/doc.go` に `Run` を説明する段落を足す（PR #17 のレビュー）。
    - race のもとでの時間（D42。§8）: 時間に余裕のないテストは、`StopGrace` を 2 秒以上、時間の上限を 10 秒程度にする。
  - I: Phase から終了コードへの対応は §7 の表（0〜4）。**既定のログのレベルは Info**（§7。G の子の出力が Info のため。D40）。text の形を選ぶなら、G の漏れのテストが TextHandler でも動いていることが前提（PR #17 のレビューの必須 1）。`OnReady` は `Run` の goroutine で同期的に呼ばれるので、ブロックしない。`Run` の `Err` は `errors.Join` でありうる。I のテストは hub の役と upstream の役を起動し直すので、race のもとでは子ごとに約 1 秒延びる（D42。§8）。時間の上限に余裕を持たせる。
  - **I: 標準の `log`（D34）。** `internal/cli` の `hub` サブコマンドの入口（`cli.Run` から届く所。`main.go` ではない）で、`hub.Run` の前に、`log.SetOutput` を「中身を出さず、固定の1行だけを出す writer」に向ける。`slog.SetDefault` は使わない。テストは §8 の「I のテスト」（I が持つ。G ではない。hub の役は `cli.Run` を呼び、upstream の役も同じテスト用バイナリ）。
  - **K:** §10.2 の全部（README の外の分も）。
- 任せる: 子の出力を slog に流す writer とレベル（G。G は Info の `upstream output`）。exec の `Run` のテストの port の衝突の扱い（G。§8）。PATH の warn の数の属性の名前（G。§2.1。G は `removed_count`、`remaining_count`）。CLI のログの形（I。text か JSON か）。複数行の `*config.Error` の接頭辞の付け方（I。§7）。標準の `log` の固定の1行の行き先と文言（I。§6.3。置く場所は決まっている）。README の文面の細部（K。§10.2 の内容の中で）。
- **G の結果（PR #17、merge 済み）:** exec で完了条件のテスト（`TestRunFlow`）が通った。細部は §10.1 の「G の実装の細部」の行と、§2.1、§4.2、§6.3、§6.4、§7、§8 に入れた。名前: 差し替え口 `runHooks`、secret の値を出す関数 `lookup.all`、起動の後の終わり方を決める `finish`、模した後始末の失敗のテスト `TestRunLeft`。
- **K の結果（PR #20、merge 済み）:** §10.2 の全部を README と `docs/test-doubles.md`、`docs/manual-test.md` に入れた（D21〜D42）。レビューで、D36 の理由を「`%` の意味を決めていない」に寄せた（§3.1）。PR #19 の後に古くなったメモの3点（§3.1 の NUL の注、§11.2 の `Template.String()` と `path` の `%`）は、この改訂で直した。
- **H の結果（PR #21、merge 済み）:** docker で完了条件のテスト（`TestDockerFlow`）が通った。決めたことは §7（「H が決めたこと」）と D49、D50（README §10 に入れなかった細部は §10.1 の第3波の表）: `${port}` は `upstream.port`、`StageReady` だけに port の案内、image の確認の最中の取り消しは `Run` の `ctx` だけで判定、docker を起動できないときは案内なし、`Upstream.Stop` を待つ時間は kind ごと（exec 15s、docker 35s）、コンテナ名の乱数は `crypto/rand`。`run_test.go` を最小限だけ触った（`TestRunDocker` を消し、`runWait` を kind ごとに）。README の冒頭の Status と §12 の M1 を「完了」にした。漏れのテスト `TestDockerLeak` は、成功の経路の `args` も見る。
- **I の結果（PR #23、merge 済み）:** §7 の CLI の項（signal は `internal/cli` で捕まえる、SIGHUP、2回目以降の signal、SIGPIPE、stdout に書かない、stderr の行の2種類、接頭辞は行ごと）と、終了コードの補足（D47、D48）、§6.3 の標準の `log` の writer、§8 の「I の結果」とテストの注意。ログの形は text（Info。D40）。`scripts/build-darwin.sh` のバイナリで、偽 upstream を相手に手で動かして確かめた（`initialize`、`tools/list`、`tools/call`、SIGINT で終了 0）。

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

**J8 への注（2026-12-01）:** J8 は、当時の §5.1 の「残る危険」の記述をもとに決めた。その記述は、守りが効く範囲を実際より広く書いていた（窓は起動のときにも、運転中・終了のときにもある。「GitHub のプリセットは docker で、当たらない」は、起動のときの窓に限り、本物の Docker で確かめていない前提のもとでしか言えない）。2026-12-01 に §5.1 を訂正した（README の D52）。J8 の文面は、当時の記録として変えない。受け入れは、閉じる手が決まるまでそのまま。閉じる手は、2026-12-01 にユーザーが決めた（README の D53。実装は M2 の最初の PR。それまでは受け入れのまま）。

**2026-11-28 の決定**（PR #6 の差分の確認で出た2点。ユーザーが決めた）

| # | 決定 | 理由と、引き換え | メモの箇所 |
|---|---|---|---|
| U1 | hub が起動する子プロセス（`op`、`docker`、exec の upstream）に渡す PATH からも、空の要素と、相対パスのフォルダを除く。除いたときは、hub のログ（stderr）に1行出す（何を除いたかが分かる形。secret は含まれない） | 今いるフォルダの同じ名前のコマンドが、意図せず実行されるのを防ぐ。引き換え: 相対の PATH に頼って自分の道具を探す upstream は、起動した後で、自分の中で失敗する（hub のエラーにはならない）。そのときに、ログの1行で原因を追える | §2.1、§2.3、§7 の 1、§8。D29 |
| U2 | 停止の途中で、upstream の後始末（`docker rm -f`、プロセスの終了待ちなど）に失敗したら、hub は 0 以外で終わり、ログに残す（fail-loud）。**終了コードは 4**（値は、このメモで決めた。理由は §7） | コンテナやプロセスが残ったかもしれないのに、終了コード 0 で静かに終わらない | §2.4（`ErrLeftBehind`）、§6.3、§7、§8。D30 |

**2026-11-30 の決定**（第1波のレビューで出た点。ユーザーが6点とも推奨どおりに決めた。番号は `progress.md` の 1〜6。6 は CLAUDE.md のレイアウトの行だけなので、このメモでは番号を付けない）

| # | 決定 | 理由と、引き換え | メモの箇所 |
|---|---|---|---|
| U3 | プロセスの group に signal を送るときに残る窓（group を確かめてから送るまでの間に、その id が別の group に使い回される）は、M1 では受け入れる | 塞ぐには、子の終了を reap せずに知る作り（Linux の `waitid(WNOWAIT)`、macOS の kqueue）が要り、OS ごとの実装になる。窓は数回のシステムコールの長さで、id が一周する必要がある | §2.4、§4、§11.2 |
| U4 | race detector を有効にする。CI の workflow と開発用のスクリプトを変える PR（`m1-race`）を別に作り、差分を見せて merge の確認を取る（PR #14。Linux だけの step。§8） | 第1波は `CGO_ENABLED=0` で、`-race` が走っていない。同時実行の多い package（`secret` の writer、`upstream`、`hub` の Server）がある | §8 |
| U5 | config のキーの名前（`=` の左）に token を書いた場合は、いまの挙動を受け入れ、README §7 に明記する（A のテストで固定済み） | キーの名前は、エラー、ログ、`docker run -e NAME` に出る。名前を出さないと、未知のキーの指摘が役に立たない。token の形で断る案は、GitHub に固有の知識を config に入れ、守られているという誤解も生む | §3.1、§9.3 の A |
| U6 | config に token を直接書くのは誤った使い方として README §7 に明記し、`Redactor` が伏せる対象は広げない | hub 自身の出力には、token を書きうる config の値を出さない（範囲は §4.2 の冒頭）。upstream の子の出力は `Redactor` を通るが、`Redactor` が知っているのは解決した secret だけ。展開した後の注入ヘッダや環境変数の値も伏せる案は、`X-MCP-Tools` の tool 名なども伏せて、ログが読みにくくなる | §3.1、§4.2、§9.3 の G |
| U7 | socket のテストは、パスが OS の上限に収まらないときに限り、`os.MkdirTemp` で作った短い名前のフォルダに置き、`t.Cleanup` で消す（CLAUDE.md の socket の行に足す。PR #13） | `t.TempDir()` の下では、テスト名が約 31 文字を超えると macOS の上限（103 バイト）に収まらない。H のテスト名で当たる | §6.4、§8 |

**2026-11-30 の決定（第3波）**（PR #23 のレビューで出た2点。ユーザーが、オーケストレーターの推奨どおりに決めた）

| # | 決定 | 理由と、引き換え | メモの箇所 |
|---|---|---|---|
| U8 | `hub` サブコマンドは、SIGINT、SIGTERM に加えて、SIGHUP でも後始末をして止まる（D22 の「SIGINT と SIGTERM」を広げる。**D43**） | 前景の hub の端末を閉じると SIGHUP が届き、Go の既定では即死して、upstream と socket が残る。引き換えはない（relay が hub を切り離して起動する（M2）と、端末からは来なくなる。前の版の「M3 で切り離す」は誤りで、切り離しは M2。README §6.2） | §1、§7、§8 |
| U9 | 終了コード 2 は、Go の runtime による終了（panic、fatal error、SIGQUIT）でも出る。このときは後始末がされず、upstream や socket が残りうる。番号は変えない（D30 のまま）。README に「1 以外の 0 でない終了では、upstream や socket が残っていることがある」と書き、hub の終了を待つ側（M2 の relay、M3 の `stop`）は、その前提で残りを探す（**D48**） | runtime の終了コードは hub からは変えられない。番号を変えると D30 の変更になる。待つ側が残りを探すのは、何も残っていなくても無害 | §7、README §8、§12 |

**2026-11-30 の決定（M1 の後片付け）**（PR #25 のレビューの後。ユーザーが決めた）

| # | 決定 | 理由と、引き換え | メモの箇所 |
|---|---|---|---|
| U10 | macOS のテスト（`scripts/test-darwin.sh`）に、指定したときだけ race detector を走らせる `--race` を足す。ふだんは付けない。プロセスを扱う変更（socket、lock、子プロセスの起動と停止、signal）の PR と、マイルストーンの区切りで使う。CI は変えない（Linux だけ）。開発の手順の決定なので、README §10 に D は足さない（README §14.2 に書く） | macOS だけで起きる競合を見つける手段を持つ。ふだんの実行の時間（約 43 秒）は増やさず、付けたときだけ約 62 秒。使うのは、プロセスを扱う変更の PR と、マイルストーンの区切り。引き換え: 毎回は付けないので、ふだんの PR では macOS の race は走らない。採らなかった案: 「いつも両方（race なしと race つき）を走らせる」は、毎回の待ちが倍以上（約 105 秒）になる。補足（macOS だけの経路の例。決定の理由とは別）: `upstream` の、プロセスの group が空かを確かめる処理は、macOS では `/proc` を使わない側を通り、その側は Linux の race では動かない | §8 |

**2026-12-01 の決定**（PR #27 の保留と、直し方の比較（案 A: full duplex と本文の guard、案 B: 本文を最後まで受け取ってから渡す、案 C: そのまま）の後。ユーザーが決めた）

| # | 決定 | 理由と、引き換え | メモの箇所 |
|---|---|---|---|
| D51 | hub は、リクエストの本文を最後まで受け取ってから upstream に渡す（案 B）。本文の上限は 64 MiB（hub の定数）。超えたら hub の 413（`request_too_large`）。本文を読めなければ、upstream を呼ばずに 400（`bad_request`）。`GetBody` は設定しない。full duplex は使わず、`internal_error` の code も足さない | 受け取りと転送が1つの読み手を共有すると、応答が途中で切れる、固まる、upstream が途中までのリクエストを受け取る、という失敗が起きた（S1〜S5）。案 A は応答の切れを直すが、接続が 502 を返し続ける失敗を持ち込み、遅くなり（400 件で 0.08 秒が約 2.8 秒）、固まる場面は解けない。引き換え: 本文がメモリに載る。応答が来るまで本文の残りを送らないクライアントは `Drain` まで止まる（§11.2）。上限を upstream（5 MiB）に合わせないのは、hub が upstream ごとの決まりを知らずに済むため | §6.2、§6.3、§8、§11.2 |

**2026-12-01 の決定（exec の port の窓）**（PR #31 のレビューとその後の確認で、§5.1 の記述が守りの範囲を広く書いていたと分かった後。ユーザーに「調べる」と「文書だけ直す」を出し、ユーザーが「調べる」を選んだ）

| # | 決定 | 理由と、引き換え | メモの箇所 |
|---|---|---|---|
| D52 | exec の port の窓の記述（§5.1、README §7）を訂正し、M2 の設計の前に、窓（起動のときと、運転中・終了のとき）を閉じる手を調べる。どの手を入れるかは、結果を見てからユーザーが決める（2026-12-01 に決めた。D53）。受け入れ（J8、D28）は、それまでそのまま。docker の前提と、docker での運転中・終了のときの窓は、M4 で、本物の Docker で確かめる | 記述は、守りが効く範囲を実際より広く書いていた（§5.1）。M2 の relay は ready の直後に `initialize` を送る見込み（README §4.3）なので、起動のときの窓の重さは M2 で上がる。前に挙がった「port の持ち主を OS に問い合わせる」は、ready のときだけの確認では運転中・終了のときの窓を閉じない。採らなかった案: 文書だけ直す | §5.1、§6.3、§11.2 |

**2026-12-01 の決定（窓を閉じる手）**（調査メモ `docs/investigation/m1-port-window.md`（PR #33）の後。オーケストレーターが「M2 で入れる」「M4 の後で決める」「引き上げない」の3つを出し、ユーザーが「M2 で入れる」を選んだ）

| # | 決定 | 理由と、引き換え | メモの箇所 |
|---|---|---|---|
| D53 | exec の port の窓を、listener の持ち主の確認で閉じる（調査メモの案 X、A1b'。ready のときと、接続を張るたび、upstream の process group のものかを OS に問い合わせる）。D28 の線を「別のユーザー」と「hub の session の外の同じユーザー」まで引き上げる。hub の session の中は守りの外。実装は M2 の最初の PR。前提（relay が hub を session leader として起動する）と細部（前景で動かす hub の扱い。調査メモ §9 の判断点 1、3〜6、9）は M2 の設計で決める。それまでは D28 のまま。docker には効かない見込みで、M4 まで未確認（docker の窓への手は決めていない） | PoC（A1b）は、両方の窓の場面を Linux と macOS で 0/10 にした。A1b' は組んでおらず、「閉じる」は見込み（組んだ後に場面 J、G、G' を含めて当て直す）。別のユーザーに破られなかったのは Linux の1つの組の実測で、macOS は未確認。hub の子孫は新しく得るものを持たない見立て。M2 で relay が hub を session leader として起動するのと組。引き換え: M2 の範囲が増える。docker にはそのままでは当たらない見込み。採らなかった案: M4 の後で exec と docker をまとめて決める。引き上げない | §5.1、§11.2 |

**第1波でオーケストレーターが決めた点**（2026-11-30。ユーザーに伝えてあり、異論は出ていない。合意済みの方針の範囲内の細部）

| 点 | 決めたこと | メモの箇所 |
|---|---|---|
| upstream のバイト列（D） | hub 自身が書くものに出さない。keep-alive はやめず、標準の `log` は I の CLI で向け先を変える。`slog.SetDefault` を使わない。転送の失敗のログは固定の `reason` と型の名前だけ。`ErrorLog` は文言を捨てる。**新しい設計判断 D34**（§10.2） | §4.2、§6.2、§6.3、§7、§8、§9.3 |
| `env:` の参照（B） | エラーのどの `Kind` にも写さない（メモの前の版の「エラーには参照を入れてよい」を、`env:` について狭めた） | §2.2、§4.2 |
| `op` の group（B） | 取り消しと期限切れでは、`op` が終わった後も group に残りがあれば SIGKILL。成功の経路では kill しない（M4 で、本物の `op` が補助のプロセスを残すかを確かめる） | §4、§11.2 |
| `WaitDelay`（B） | `KillGrace` + 1s のまま（縮める案は M4 で本物の `op` の所要を見てから） | §4 |
| group の確認（C） | reap 済みなら、送る前に group を確かめる。残る窓は受け入れる（U3）。確認は、分からないときに「残っている」に倒す。`Env` を型で守る変更は M1 では入れない | §2.2、§2.4 |
| 偽の `docker`（E） | 4点を直す（`exit_early` と `READY_DELAY`、`crash_after` の起点、`--port` の省略は 8082、`stop -t 0` は 64） | §5.3 |
| PATH の warn（P） | 残った要素の数の属性を足す（U1 の「ログに1行」の範囲内の細部） | §2.1 |
| `Activity()`（D） | M1 では実装を変えない。`last` の意味は、M3 の idle 判定を設計するときに決める | §6.3、§11.2 |
| config の NUL（A） | `image`、`command`、`args` の NUL を config の検証で断る。**D35**（§10.2）。実装は `m1-config-followup` | §3.1、§9.3 の A |
| `path` の `%`（A、C、D） | `path` と `ready_path` の `%` を config の検証で断る（v1。必要になったら意味を決めて緩める）。**D36**（§10.2）。実装は `m1-config-followup`。G は escape せずに渡す | §3.1、§7 |
| `Template` の表示（A） | `fmt.Formatter` や `slog.LogValuer` を足さない（M1。U6 と同じ線。守りは「渡さない」決まりと漏れのテスト。漏れが見つかったら見直す）。`String()` の doc comment は `m1-config-followup` が直す（→ PR #19 で済み） | §2.2、§3.1 |
| hub の出力に出す値の範囲（PR #16 のレビュー） | 出さないのは token を書きうる、または含みうる値（`[inject.headers]` と `[inject.env]` の値、`args`、解決した secret、`env:` の参照の名前、upstream のバイト列）。`image`、`command`、`path`、`ready_path`、port、timeout、コンテナの名前、キーの名前、形の正しい `op://` の参照は出してよい。出さない実装も決まりに反しない（レビューの案 A） | §4.2 の冒頭、§2.4、§3.1、§9.2、§10.2 |
| 標準の `log` の差し替えの場所（PR #16 のレビュー） | `internal/cli` の `hub` の入口（`cli.Run` から届く所）。`main.go` には置かない。I のテストの upstream の役も、同じテスト用バイナリ | §6.3、§7、§8、§9.1、§9.3 の I |
| 後始末の時間の上限（F。PR #18 のレビュー） | exec は `StopGrace` + 10s、docker は全体の期限 `StopGrace` + 30s。**D37** | §2.4、§5、§6.3、§9.3 の F と H、§10.2 |
| exec の子の `PATH`（G。PR #17 のレビュー） | 最終の環境の `PATH` に出どころを問わず `CleanPath`。`[inject.env]` の分の warn は数だけ（`... from inject.env.PATH`）。PR #17 で実装済み。**D38** | §2.1、§3.1、§5、§8 |
| `Detail` の `op://` の参照（G） | 受け入れる。**D39** | §4.1 |
| I の既定のログのレベル（G のレビュー） | Info。**D40** | §7、§9.3 の I |
| ready の確認の URL（F。PR #19 のレビュー） | `url.URL{Scheme, Host, Path}` で組み立てる（PR #18 で実装済み）。D36 は残す。**D41** | §2.4、§3.1、§7 |
| G の実装の細部（PR #17） | `CheckSocketPath` のエラーはすべて Precondition。`Reveal()` は関数1つ。G は URL を作らない。G は `TestRunLeft` を持つ。展開後の `[inject.env]` の NUL は `PhaseSecrets`。`Serve` の失敗と upstream の終了が同時なら Runtime。`KindFailed` の行は `ctx` を見た後。テストの Logger は JSON と text の両方。`runHooks` に `newResolver`。D38 は PR #17 で実装済み | §4.2、§6.3、§6.4、§7、§8、§9.3 の G |
| H への申し送り（PR #17、#18） | `CheckDockerImage` の取り消しを先に見る（→ PR #21 のレビューで、`Run` の `ctx` だけを見る形に狭めた。第3波の表）。案内は docker を起動できないエラーに出さない。port と ready は1つの予算。「`docker` が PATH にない」テストは H。`daemon_down` の終了コード 4 は、いまのまま妥当 | §5、§8、§9.3 の H、§11.2 |
| race のもとでの時間 | 第2波の後の小さな PR で子に `GORACE=atexit_sleep_ms=0`。それまでは `StopGrace` 2s 以上、上限 10s 程度（→ PR #25 で入った。製品のコードの役には渡さず、harness が子の race の報告を見る形になった。§8）。**D42** | §8、§9.3 の F、H、I |
| M2 への申し送り（F、G のレビュー） | idle の接続が閉じる瞬間の POST の 502。relay の再試行か `idleConnTimeout` の短縮かを M2 で決める | §6.3、§10.2 の README §12 |
| 「upstream が余分なバイト列を書く」テスト | G ではなく I が持つ（G の `TestMain` の見張りに掛かるため） | §8、§9.3 |

**第3波でオーケストレーターが決めた点、と I、H の作者が「任せる」の中で決めた点**（2026-11-30。PR #21、#23 のレビューを受けて。合意済みの方針の範囲内の細部）

| 点 | 決めたこと | メモの箇所 |
|---|---|---|
| signal を捕まえる場所（I） | `internal/cli` の `hub` の入口。`main.go` は `context.Background()` を渡す（メモの前の版の「`main.go` の `signal.NotifyContext`」から変えた）。**D45** | §7 |
| 2回目以降の signal（I） | 後始末が済むまで無視し、warn を出す。`signal.Stop` は呼ばない。強制終了の口は M3。**D44** | §7、§11.2 |
| SIGPIPE（I。PR #23 のレビューの必須 1） | 誰も読まない別の channel で Notify する。`signal.Ignore` は使わない。**D46** | §7 |
| 分類できないエラー（I） | `*hub.Error` を含まないエラーと知らない Phase は終了コード 4。`*hub.Error` でないエラーの表示は、固定の文言と型の名前だけ。**D47** | §7 |
| 標準の `log` の writer（I） | 書き込みのたびに固定の warn を1件（`source`、`bytes`）。元に戻さない。D34 の実装の細部（新しい D にしない） | §6.3、§7 |
| `${port}` とコンテナの port（H） | どちらも `upstream.port`。hub は `args` を読まない。**D49** | §5、§7 |
| port の案内（H。PR #21 のレビューと再レビュー） | `StageReady` のときだけ、固定の案内を足す。`StagePort` には足さない。**D49 にまとめた** | §7 |
| image の確認の最中の取り消し（H。PR #21 のレビュー） | `Run` の `ctx` だけを見て判定する（H への申し送りの「`errors.Is(err, context.Canceled)` を先に見る」を狭めた）。番号なし（README §10 には入れない。外の利用者や relay は依らない） | §7、§9.3 の H |
| docker を起動できないとき（H） | `docker pull` の案内を出さない（errno で見分ける）。番号なし（D25 の細部。README §10 には入れない） | §7 |
| `Upstream.Stop` を待つ時間（H） | kind ごと（exec 15s、docker 35s）。既定の `StopGrace` での後始末の上限と同じ長さを待ち、graceful な停止が時間を使い切れるようにする。番号なし（D37 の言い直し。README §10 には入れない） | §2.4、§7 |
| コンテナ名（H） | `mcp-repo-relay-<name>-<crypto/rand の 8 桁の16進>`、label `mcp-repo-relay.server=<name>`。乱数の衝突（2^-32）は受け入れる。**D50** | §5 |
| テストの注意（I） | `net/http` の `readLoop` の 50ms と、詰まった stderr（M2 でファイルに向け、M3 で watchdog を検討） | §8、§11.2 |

### 10.2 README に入れる変更

README への反映は、K の PR（`m1-readme`）が行う。このメモの PR では README を触らない。冒頭の Status と §12 の M1 の状態だけは、H の PR で直す。**H の実装は I と並行するが、merge は H が最後**（第3波では I を先に merge する。オーケストレーターの判断、2026-11-30。PR #16 のレビューの細部 10。M1 の完了の表示が、I より先に出ないように）。

**2026-11-30（M1 の実装の完了後）:** K は PR #20 で下の表の全部を入れ、H は PR #21 で Status と §12 の M1 を「完了」にした（どちらも merge 済み）。第3波で決まったこと（D43〜D50、README §8 の signal と終了コードの補足、§12 の M2、M3 の「着手の前に」、`docs/manual-test.md` の Docker の項目）は、メモの直しの PR（`m1-docs-wrapup`）が、メモと README に同時に入れた。下の表は、K への依頼の記録として残す。

| README の節 | 書くこと |
|---|---|
| §4.2（hub の責務） | 「unix socket で Streamable HTTP を受け、upstream へ reverse proxy する」に、受けるパスは `/mcp` と `/_relay/health` だけで、クライアントのヘッダは許可したものだけを通すこと（D21）を足す |
| §5.1（MCP host 側） | PATH の箇条書きに足す: hub は、PATH の空の要素と相対の要素を、子プロセスの解決に使わず、子にも渡さない。除いたときは、ログに1行出す（D29）。exec の `[inject.env]` に `PATH` を書いた場合も、子に渡す前に同じ要素を除く（D38。ログには除いた数だけを出す）。その場合、`command` の解決は hub の PATH で行うので、解決に使う PATH と子が見る PATH は違う。相対の PATH に頼る upstream は、絶対パスで書く。補完の形を M3 で決める、という記述は変えない |
| §5.2（server 定義） | 例を §3.2 に差し替える。「v1 案。フォーマットは実装時に確定する」を消し、キーの表（§3.1）、予約名、placeholder の表を入れる。箇条書きを直す: exec の port は `${port}` で渡す（「書式は M1 で決める」を消す）。`command` は名前か絶対パス。docker の `[inject.env]` に書けない名前（J3）。未知のキーと使われない secret はエラー。エラーメッセージに値を出さない（キーの名前は出る。U5）。**token は `[secrets]` の参照（`op://`、`env:`）で渡し、値に直接書かない**（U6。§7 の行を指す）。キーの表に、`image`、`command`、`args` に NUL を書けないこと（D35）と、`path` と `ready_path` に `%` を書けないこと（D36。percent-encoding が要る upstream が出てきたら、意味を決めて緩める）を入れる |
| §5.3（secret の解決） | 「どちらにするかは実装時に決める」を、J2 の決定と、切り替える条件（M4 の `docs/manual-test.md` #12）に置き換える。`env:` の未設定は、`op` の承認より前に検出する。`op` が失敗したときは、`op` の stderr の最後の1行を、エラーとは別の行でログに出す（§4.1）。その行には、形の正しい `op://` の参照が出うる（参照は secret ではない。D39） |
| §6.2（起動と再利用） | health check は `GET /_relay/health`（200 と `"status":"ok"`。§6.1）。**relay が hub の ready を待つ時間は、docker の `image inspect`（最大 10s）+ `SecretTimeout`（90s）+ 2×`KillGrace` + 1s（既定で約 5s。期限切れの後、`op` を止めて戻るまでの最悪。§4）+ `ready_timeout` より長くする**（例の 120 秒を直す）。起動に失敗した hub の終了まで待つなら、後始末の上限（exec は `StopGrace` + 10s、docker は `StopGrace` + 30s。D37）も足す。docker の image の有無は、secret の解決より前に確かめる（J4） |
| §6.3（終了） | 運転中に upstream が終わったら、hub は起動し直さずに終わる（J6）。落ちるたびに承認がもう一度出ることと、M2 で見直すことを書く。upstream の後始末に失敗したら、hub は終了コード 4 で終わり、残っているかもしれないもの（コンテナ名、pid）をログに出す（D30） |
| §7（セキュリティ） | 表に行を足す: (1) hub が受けるリクエスト（D21。パスの制限の理由として、`/x/all` で絞り込みが外れた実測を1行）。(2) docker では、環境変数を `-e NAME`（名前だけ）で渡し、値を引数に出さない。(3) exec 方式の port（J8。下の文面）。(4) socket の親フォルダは、自分の所有で、ほかのユーザーから見えないこと（§6.4。親より上のフォルダは見ないので、パスは自分のフォルダの下に置く）。(5) **upstream のバイト列**（D34。下の文面）。(6) **config のキーの名前は secret として扱わない**（U5。下の文面）。(7) **config に token を直接書くのは誤った使い方**（U6。下の文面）。「upstream の port」の行に、upstream が終わった後は転送しないことを足す |
| §8（CLI 案） | `hub` の行を、M1 の形（`mcp-repo-relay hub --config <file> --socket <path> [--name <n>]`。内部用で、M2 で変わりうる）にする。終了コードに、3（運転中に upstream が終わった）と 4（upstream の後始末に失敗した。残っているかもしれない）を足す（§7 の表）。`hub` のログの既定のレベルは Info（D40）。後始末の上限と、`hub` が止まるまでの全体の上限（既定で exec 約 28s、docker 約 48s。D37。§6.3）を書く |
| §10（設計判断の記録） | 下の D21〜D42 を足す |
| §11（未決事項） | 4: `op` の呼び方は `op read`（J2）。確かめる項目は M4 のまま。8: `docker_args` は入れない、と結論を書く |
| §12（実装計画） | M1: 箇条書きに、最小の `hub` サブコマンドとシグナルでの停止（J1）、image の事前の確認（J4）を足す。M2: 「着手の前に」に、J6 の見直し（upstream が終わったときの relay と hub の動き）、relay の待ち時間（§6.2 の式）、relay が key を計算した config の内容を hub に渡す口、コンテナの key の label を足す。**M2 の relay が hub の応答を読むときの決まり**を足す: hub の印はヘッダの `X-Relay-Error` からだけ読む（trailer は見ない。upstream の trailer の `X-Relay-Error` は消えずに届く）。印のない 400、431、501 は、`net/http` 自身の応答でもありうる。health の 503 には印がない（§6.1、§6.3）。**upstream が idle の接続を閉じる瞬間に POST が重なると、client は 502 を受ける**（`net/http` は POST を再送しない）。relay に再試行を持たせるか、hub の `idleConnTimeout`（90s）を upstream の idle timeout より短くするかを、M2 の設計で決める（F と G のレビュー）。M3: hub が kill -9 されたときに残る upstream（プロセスとコンテナ）の掃除を明記する。**`stop` が hub を待つ時間は、`Run` が止まるまでの全体の上限（既定で exec 約 28s、docker 約 48s。§6.3、D37）より長くする。****idle の判定の前に、`Activity()` の `last` を「来た時刻」のままにするか、終わった時刻でも動かすかを決める**（長い SSE の直後に idle と見なしうる。§6.3）。M4: 確かめる項目に、成功の経路で `op` が group に補助のプロセスを残すか（hub は kill しない。§4）、`op` の `WaitDelay`（`KillGrace` + 1s）を縮めるか、を足す |
| §14（開発・配布） | 依存に `github.com/BurntSushi/toml` を書く（候補の併記をやめる）。§14.1: 結合の行と制約に、偽の `docker`（`internal/testutil/fakedocker`）、package 専用の代役（`internal/secret/testdata/bin/fake-op`。名前は `op` ではなく、絶対パスでだけ実行する）、socket は `t.TempDir()` の下の 0700 のフォルダに置くこと（**パスが OS の上限に収まらないときに限り `os.MkdirTemp` の短いフォルダと `t.Cleanup`**。U7）を足す。§14.2 の race detector（U4）は、`m1-race`（PR #14）が直したので、K は触らない（形は §8: Linux だけの step で `CGO_ENABLED=1 go test -race ./...`。K の時点では、macOS では走らせておらず、足すかは未決だった。その後、U10 で `scripts/test-darwin.sh --race`（opt-in）に決まった。§8）。**§14.3:** 「`op inject` と `op run --env-file` は未対応で、M1 で hub がどちらを使うかを決めてから足す」を、「J2 で `op read` に決まったので、モックに足すものはない」に直す（PR #16 のレビュー） |
| §15（申し送り） | 「中継は JSON-RPC の中身を解釈せず…素通しする」に、これは本文についての原則で、hub はパスとヘッダを制限する（D21）、と添える |

§7 に足す、exec 方式の port の行の文面（J8）:

> | exec 方式の port | hub が `127.0.0.1` の空き port を選んで upstream に渡す。選んでから upstream が bind するまでの間に、ほかのプロセスが同じ port を取ると、hub はその相手に、注入するヘッダ（token を含む）を付けて転送しうる。相手は、同じマシンの別のユーザーのプロセスでもよい。hub は、upstream のプロセスが生きていることを ready の条件にし、終わった後は転送しないが、upstream が生きたまま bind に失敗した場合は防げない。docker 方式は、port を Docker が取るので当たらない。token を注入する upstream には、docker 方式を勧める |

注（2026-12-01）: 上の文面は、K への依頼の記録として変えない。「upstream が生きたまま bind に失敗した場合は防げない」「終わった後は転送しない」「docker 方式は、port を Docker が取るので当たらない」は、守りが効く範囲を実際より広く書いていたので、README §7 の行を訂正した（README の D52。このメモの §5.1）。上の表の §7 の行の「「upstream の port」の行に、upstream が終わった後は転送しないことを足す」も同じで、README の「upstream の port」の行は「終了を検知した後は」に直した。

§7 に足す、D34、U5、U6 の行の文面（K が整える。内容はこのとおり）:

> | upstream のバイト列 | hub が自分で書くもの（ログ、エラー、hub が返す応答）には、upstream が決められるバイト列（応答の中身、upstream が送ったヘッダ、それを引用する Go のエラーの文言）を入れない。upstream は、受け取った `Authorization` を写して返しうるため。転送の失敗は、固定の分類と型の名前だけをログに出す。Go の `http.Transport` が標準の `log` に出す文言（`Unsolicited response ...`）は、hub のプロセスが中身を出さない writer に向ける。upstream の応答そのものは、クライアントにそのまま返す（素通し）。upstream の子プロセスの出力（stdout、stderr）は、解決した secret を伏せてからログに書く |
> | config のキーの名前 | キーの名前（`=` の左。`[secrets]`、`[inject.headers]`、`[inject.env]` の名前、未知のキー）は secret として扱わない。エラーやログに出る。docker では、`[inject.env]` の名前が `docker run -e NAME` のコマンドライン引数に出る。キーの名前に token を書かない |
> | config に直接書いた token | token は `[secrets]` の参照（`op://` か `env:`）で渡す。`[inject.headers]` や `[inject.env]` の値、`args` に token を直接書くのは誤った使い方。config の検証は、ほかの文字列と区別できないので通す。hub 自身は、token を書きうる値（`[inject.headers]` と `[inject.env]` の値、`args`。展開した後も）をログやエラーに出さない（`image`、`command`、`path` などは出る）が、upstream の子プロセスの出力を伏せる仕組みが知っているのは、解決した secret の値だけなので、upstream が直接書かれた token を出力すると、そのままログに残る |

§10 に足す設計判断（文面は K の PR で整える。日付は、断りがなければ 2026-11-27）。番号は、K（PR #20）が README §10 に入れた番号で確定した（D21〜D42。下の表と同じ）。D21〜D28 は、ユーザーが決めた J1〜J8。D29 の後半（U1）と、D30 の「後始末に失敗したら 0 以外で終わる」（U2）は、ユーザーが 2026-11-28 に決めた。**D29 の前半、D30 の 3 と 4 という番号、D31〜D33 は、ユーザーに聞かずにこのメモで決めた、利用者に見える点**（合意済みの方針の範囲内の細部）。**D34〜D42 は、オーケストレーターが 2026-11-30 に第1波と第2波のレビューを受けて、合意済みの方針の範囲内の細部として決めた**（D34 はユーザーに伝えてあり、異論なし）。日付は 2026-11-30。**D43〜D50 は、第3波（PR #21、#23）とそのレビューで決まった点**（日付は 2026-11-30）。**D51 は、ユーザーが 2026-12-01 に決めた**（PR #27 の比較の後。実装の PR `m1-hub-buffer-body` が、README と同時に入れた）。**D52 と D53 も、ユーザーが 2026-12-01 に決めた**（D52 は PR #31 のレビューの後、D53 は調査メモの後。どちらも、文書の直しの PR `m1-port-risk-docs` が、README と同時に入れた）。README §10 に入れるのは、`internal/hub` の外（利用者、relay、`stop`、M3 の掃除）が依る判断だけにした（オーケストレーターの判断。PR #24 のレビュー）。image の確認の最中の取り消しの判定、docker を起動できないときの案内、`Upstream.Stop` を待つ時間は、§10.1 の第3波の表に番号なしで残した。D43（U8）と D48（U9）は、ユーザーが 2026-11-30 に決めた。ほかは、オーケストレーターの判断か、作者が「任せる」の中で決めてレビューが認めた、合意済みの方針の範囲内の細部（§10.1 の第3波の表）:

| # | 判断 | 理由 |
|---|---|---|
| D21 | hub は、socket で受けるパスを `/mcp` と `/_relay/health` に限り、転送先のパスを config の値に固定する。クライアントのヘッダは、`Content-Type`、`Accept`、`Last-Event-ID`、`Mcp-` で始まるものだけを通す。「中継は中身を解釈しない」は、JSON-RPC の本文についての原則として残す（J5） | github-mcp-server は、URL のパスでも toolset を選べる。`X-MCP-Tools: issue_read` を付けていても、`/x/all` は 94 tool（`merge_pull_request` を含む）を返した（PR #6 のレビューの実測）。任意のパスやヘッダを通すと、§5.2 の「絞り込みは `[inject.headers]` だけで行う」が成り立たない |
| D22 | M1 に、前景で動く最小の `hub` サブコマンドと、シグナルでの停止を入れる（J1） | §10.1 の J1 |
| D23 | secret は `op read` を参照ごとに呼ぶ。承認が複数回出ると分かったら `op inject` に切り替える（J2） | §10.1 の J2 |
| D24 | config のスキーマ（§5.2）。`docker_args` は入れない。docker の `[inject.env]` の `PATH`、`HOME`、`DOCKER_*` と、`command` の相対パスはエラー（J3） | §3.3、§10.1 の J3 |
| D25 | docker は `--pull=never`。image の有無は、secret の解決より前に `docker image inspect` で確かめる（J4） | §10.1 の J4 |
| D26 | M1 では、運転中に upstream が終わったら hub も終わる。M2 で見直す（J6） | §10.1 の J6 |
| D27 | exec の upstream に渡す環境変数は、最小限と `[inject.env]` だけ（J7） | §10.1 の J7 |
| D28 | exec 方式の port の取り合いで残る危険を受け入れ、§7 に明記する（J8）。残る危険の記述は、2026-12-01 に訂正した（D52）。窓を閉じる手は、2026-12-01 に決めた（D53） | §10.1 の J8、§5.1 |
| D29 | hub は、子プロセス（`op`、`docker`、exec の upstream）の実行ファイルを、渡された環境の PATH だけで探し、絶対パスで起動する。PATH の空の要素と、絶対パスでない要素は、解決に使わない（`internal/procenv`。§2.1、§2.3）。**hub が起動する子プロセスに渡す PATH からも、同じ要素を除き、除いたときは、hub のログ（stderr）に、何を除いたかを1行出す（secret は含まれない）（ユーザーの決定、2026-11-28）。** **決めるのは、M1 で実装する hub の分だけ。** relay が `git` などをどう解決するかは M2 で、PATH の補完の実装の形（自身の環境を書き換えるか、子に渡す環境だけを組み立てるか。relay と hub のどちらが補うか）は M3 で決める（D20 のまま） | 解決先が、hub の cwd（M2 以降は repo root）に置かれたファイルに左右されない。今いるフォルダの同じ名前のコマンドが、子の側の解決で意図せず実行されるのを防ぐ。相対の PATH に頼る upstream が自分の中で失敗したときは、ログの1行で原因を追える。テストが、解決先を実行の前に確かめられる（D20 のテストの決まり）。`procenv` は、渡された環境を読むだけで、要素を足さず、順番も変えないので、M3 のどの案とも両立する |
| D30 | hub の終了コードに、3（運転中に upstream が終わった）と 4（upstream の後始末に失敗した。プロセスかコンテナが残っているかもしれない）を足す。**後始末に失敗したら、どの経路でも 0 以外（4）で終わり、残っているかもしれないものをログに出す（ユーザーの決定、2026-11-28。4 という値は、このメモで決めた）** | 3 は、起動の失敗（2）と区別するため。4 は fail-loud: 何かが残ったかもしれないのに、0 で静かに終わらない。1〜3 は「なぜ止まったか」、4 は「止まった後に何かが残っているかもしれない」で、利用者が次にすること（残りを確かめて消す）が違うので、別の番号にする。元の原因が何であっても 4 を優先し、元の原因はログに残す |
| D31 | secret の解決の上限は 90 秒。M4 で、本物の `op` の承認の時間切れを測って見直す | `op` の承認待ちを含む。期限切れの後、`op` を止めて戻るまでに、最悪で 2×`KillGrace` + 1s（既定で約 5s）かかる。relay の待ち時間（§6.2）は、これらと、docker の `image inspect`（最大 10s）と `ready_timeout` の合計より長くする |
| D32 | TOML の parser は `github.com/BurntSushi/toml`。parser の文言は利用者に見せず、行番号と自前の文言だけを出す | parser の文言には、引用符を付け忘れた値の先頭（場合によっては全体）が出る（PR #6 のレビューの実測）。誤って貼られた raw token を、エラーやログに写さない |
| D33 | hub は、socket の親フォルダが、自分の所有で、ほかのユーザーから見えない（mode の group と other が 0）ことを求める。そうでなければ、エラーで止まる。**`hub --socket` を `/tmp` の直下などに向けると失敗する** | bind の直後の socket は umask どおりの mode で、0600 にするまでの間、ほかのユーザーから接続できうる。親フォルダが自分だけのものなら届かない。§7 の「state dir も 0700」と同じ前提で、M2 が作る state dir では当たらない |
| D34 | **hub は、upstream が決められるバイト列（応答の中身、upstream が送ったヘッダ、それを引用する Go のエラーの文言）を、自分が書くもの（ログ、エラー、hub が返す応答）に出さない。`Redactor` には頼らない。** 転送の失敗は、固定の分類（`reason`）と型の名前だけをログに出し、`net/http` の `ErrorLog` は文言を捨てて固定の1行を出す。Go の `http.Transport` が標準の `log` に出す `Unsolicited response ...` は、hub のプロセスの入口（CLI の `hub` サブコマンドの入口）が、`Run` の前に、標準の `log` を中身を出さず固定の1行だけを出す writer に向けて塞ぐ。keep-alive はやめない。hub のプロセスでは `slog.SetDefault` を使わない。upstream の応答そのものは、クライアントにそのまま返す（README §7、D21 の範囲）。**ここで言う「upstream のバイト列」は、HTTP の応答と、それを引用するエラーの文言。upstream の子プロセスの stdout と stderr は別で、解決した secret を `Redactor` で伏せてからログに出す（U6 の範囲）** | upstream は、受け取った `Authorization` を写して返しうる。Go の transport や parser は、壊れた応答をエラーの文言に引用し、`http.Transport` は idle の接続に来たバイト列を標準の `log` に引用する（PR #9 のレビューが、どちらもダミーの token が出ることを再現した）。`Redactor` は解決した secret しか知らず、config に直接書かれた token（U6）は伏せられないので、伏せるのではなく出さない。keep-alive をやめても経路は狭まるだけで消えず、upstream に届くヘッダ（§6.2）が変わる。slog の既定と標準の `log` はつながっているので、`slog.SetDefault` は標準の `log` の向け先まで変える |
| D35 | config の検証で、`upstream.image`、`upstream.command`、`upstream.args` の NUL を断る（`[inject.env]` の値と同じ） | NUL を含む引数は exec で必ず失敗する。起動のとき（secret の解決と 1Password の承認の後）ではなく、config を読んだときに、キーつきで知らせる（fail-loud。承認より前に直せる誤りを出す） |
| D36 | config の検証で、`upstream.path` と `upstream.ready_path` の `%` を断る（v1）。percent-encoding が要る upstream が出てきたら、そのとき意味を決めて緩める | `%` を書いた人が percent-encoding を意図したかどうか（`%2F` を `/` の escape として送るか、`%` という文字として `%252F` で送るか）を決めていない。hub の転送は、書かれたとおりのパスとして扱い、`%` を `%25` で送る。決める前に通すと、意図と違うパスを黙って叩きうる。決めた当初は、ready の確認が `%` を escape として読み、`%` を含む `path` では転送先と ready の確認先が別のパスになる食い違いもあった（D41 で消えた）。D41 の後も、`%` の意味を決めるまでは断る（PR #20 のレビューで、理由をこちらに寄せた。README の D36 と同じ） |
| D37 | upstream の後始末（`Stop` と、起動の失敗の後の片づけ）の時間の上限は、exec が `StopGrace` + 10 秒、docker が `StopGrace` + 30 秒。docker は全体の期限を1つ置き、各コマンドの上限を残り時間で切り、最後の確認の `docker rm -f` に 10 秒を取り置く。期限に当たったら、残っているかもしれないとして終了コード 4（D30）。hub が止まるまでの全体の上限（既定で exec 約 28 秒、docker 約 48 秒）を、relay と `stop` が hub を待つ時間の根拠にする | 上限を置かないと、Docker の daemon が固まったときに最悪で約 `StopGrace` + 60 秒かかり、それより短く待つ側（M3 の `stop`、launchd）が hub を kill すると、コンテナが残って終了コード 4 も出ない。上限が1つの数字なら、待つ側が時間を決められる。各コマンドの上限を縮めて 10 秒に収める案は、遅い Docker Desktop で、残っていないのに「残っているかもしれない」になる誤りが増えるので採らない |
| D38 | exec の upstream に渡す最終の環境（基本の変数に `[inject.env]` を重ねた後）の `PATH` にも、出どころを問わず、空の要素と相対の要素を除く掃除をかける（D29 の続き）。`[inject.env]` の `PATH` で除いたときのログは、除いた数だけを出す。実行ファイルの解決は hub の PATH のまま | D29（U1）の「hub が起動する子に渡す PATH」を文字どおりに守る。重ねる前だけに掛けると、`[inject.env]` に書いた相対の要素が子に届く。除いた要素は config の値で、token を書きうる値の扱い（§4.2 の冒頭）に揃えて、ログには出さない |
| D39 | `op` が失敗したときに出す stderr の最後の行（表示専用）に、形の正しい `op://` の参照が含まれうることを受け入れる | 参照は secret ではなく、エラーの文言にも同じ参照が出る。この行を作るのは `op` の失敗だけで、`op` は形を確かめた参照でしか起動しないので、`env:` の名前や値、貼り間違えた token が入る経路はない |
| D40 | `hub` サブコマンドのログの既定のレベルは Info | warn（PATH の掃除）と error（後始末の失敗、secret の失敗）が既定で出ないと、D29 と D30 の「ログに残す」が成り立たない。upstream の子プロセスの出力は Info で出るので、既定が warn だと、起動の失敗の原因（upstream 自身のエラー）が利用者に見えない |
| D41 | upstream の ready の確認の URL は、文字列をつないで parse せず、scheme、host、path を分けて組み立てる | 文字列をつないで parse すると、`!`、`'`、`(`、`)`、`*`、`[`、`]` を含むパスで、転送と ready の確認が upstream に送るバイト列が違った（PR #19 のレビュー）。転送の側と同じ組み立て方に揃える。`%` は D36 のまま断る |
| D42 | race detector のもとで、テストが起動する子のうち、テスト用の代役（偽 upstream、偽の `docker`、package 専用の upstream の役、`tools/mcp-host-probe` の子）には `GORACE=atexit_sleep_ms=0` を渡し、終了のたびの約 1 秒の眠りを切る（helper は `internal/testutil/raceexit` の `Entry` と `Env`。偽の `docker` の shim は自分で設定する。op のモックはシェルスクリプトなので要らない）。製品のコードを子として動かす役（`internal/cli` の hub の役。M2 では relay）と、子の環境を厳密に比べるテストには渡さない。子を起動して出力を集める harness は、集めた出力を `raceexit.RequireNoReport` に渡し、race の報告（`WARNING: DATA RACE`）があればテストを落とす。渡していない子を使う、時間に余裕のないテスト（「`ready_timeout` より十分早く戻る」、`docker stop -t 1` など）は、`StopGrace` を 2 秒以上、時間の上限を 10 秒程度にする（2026-11-30） | race つきのバイナリは、終了コード 0 で終わるたびに約 1 秒眠る（`GORACE` の `atexit_sleep_ms` の既定）。テストはテスト用バイナリ自身を子として起動し直すので、子ごとに積み上がり、時間に頼るテストが不安定になる（切ると、2 CPU で race つきの全体が約 119 秒から約 53 秒になった）。製品のコードの役に渡さないのは、その眠りが、処理の後に遅れて起きる race を見つける最後の機会だから（渡すと、`hub.Run` が戻ってから 300ms 後の race を、`internal/cli` のテストが見逃した。PR #25 のレビューの実測）。子の中の race は、子の stderr に報告が出て、終了コード 0 の代わりに 66 で終わるだけで、親が終了コードや出力を見ていなければ見逃されるので、harness が出力を確かめる |
| D43 | `hub` サブコマンドは、SIGINT、SIGTERM に加えて、SIGHUP でも後始末をして止まる（D22 に足す。D22 の「SIGINT と SIGTERM」を広げる）（2026-11-30） | 前景の hub の端末（ssh、ターミナルのタブ）を閉じると SIGHUP が届く。Go の既定では SIGHUP で即死し、後始末がされず、upstream（自分の process group にいて SIGHUP を受けない）と socket が残る。relay が hub を切り離して起動する（M2。README §6.2）と、端末からは来なくなるが、足しておいて害はない |
| D44 | `hub` サブコマンドは、最初の停止の signal で停止を始め、2回目以降の signal は、upstream の後始末が済むまで無視する（warn をログに出す）。signal は、プロセスが終わるまで捕まえたままにする。後始末が固まったときの強制終了の口は M3 で検討する（2026-11-30） | 後始末（hub が上限で区切る。README §8）を必ず最後まで済ませるため。Ctrl-C を続けて押して後始末の途中で止まると、upstream が残る。捕まえたままにするのは、hub の処理が終わった後に来た signal で、終了コードが signal による死に変わらないようにするため。引き換え: 後始末の途中の hub を止める手段は、上限まで待つか、SIGKILL（upstream が残りうる）になる |
| D45 | `hub` サブコマンドの signal は、`internal/cli` の、そのサブコマンドの入口で捕まえる（`main.go` では捕まえない）（2026-11-30） | テストは、サブコマンドの入口を直接呼んで、テスト用バイナリを hub のプロセスとして動かす。`main.go` に置くと、本番の配線をテストで確かめられない（D34 の標準の `log` と同じ理由）。relay は止まり方が hub と違いうる（M2 で決める。README §12）。採らなかった案: `main.go` で signal を context につなぐ |
| D46 | `hub` サブコマンドは、SIGPIPE を、誰も読まない別の channel で受ける（Go の `signal.Notify`）。停止の signal にはしない。`signal.Ignore` は使わない（2026-11-30） | Go は、stdout と stderr への書き込みが EPIPE になると、SIGPIPE でプロセスを終わらせる。stderr の読み手がいなくなると（hub の出力を `tee` に流して Ctrl-C を押し、`tee` が先に終わるなど）、hub が後始末の前に即死し、upstream と socket が残る。受けていれば、書き込みが EPIPE を返すだけになり、後始末は進む。停止の signal にしないのは、クライアントが切れた socket への書き込みでも SIGPIPE が届くため。`signal.Ignore` の SIG_IGN は、exec をまたいで子（upstream）に継がれる |
| D47 | `hub` サブコマンドが、分類できないエラー（Phase つきのエラー（`hub.Run` が返すはずの型）を1つも含まないもの、知らない Phase のもの）で終わった場合も、終了コードは 4（2026-11-30） | 起きないはずの場合だが、1（何も起動していない）や 2（起動に失敗し、後始末は済んだ）を名乗ると、待つ側が残りを探さなくなる。4 なら、何も残っていなくても、待つ側の反応（残りを探す）は無害。専用の番号を足すと、起きないはずのことのために契約が増える。表示（従の決まり）: `hub.Run` が返したエラーそのものがその型でないときは、文言を出さず、固定の文言と型の名前だけを出す。どこから来たか分からないエラーの文言は、upstream のバイト列を引用しうる（D34。README §8） |
| D48 | 終了コード 2 は、Go の runtime による終了（panic、fatal error、SIGQUIT）でも出る。このときは後始末がされず、upstream や socket が残りうる。番号は変えない（D30 のまま）。hub の終了を待つ側（relay、`stop`）は、1 以外の 0 でない終了では、upstream や socket が残っていることがあるとして、残りを探す（2026-11-30） | runtime の終了コードは hub から変えられず、起動の失敗の 2 とぶつかる。番号を変えると D30 の変更になる。待つ側が残りを探すのは、何も残っていなくても無害 |
| D49 | docker の upstream では、`${port}` と、コンテナの側の port（公開する port）は、どちらも `upstream.port`。hub は `args` を読まない（フラグの名前を知らない）。`args` に `--port` を書くなら `${port}` で書く。起動が ready の時間切れで失敗したときだけ、hub は固定の案内（`upstream.port` がコンテナの中で listen する port か、`ready_timeout` が足りているか）をエラーの先頭に足す（2026-11-30） | `upstream.port` を「コンテナの中の listen port」とした config のスキーマ（D24）に合う。hub が `args` からフラグを読むと、upstream ごとのフラグの名前を hub が知ることになる（`${port}` を入れた理由と逆）。config の検証で `args` の `${port}` を必須にできないのは、GitHub のプリセットが `--port` を書かずに既定の 8082 に頼るため。引き換え: 食い違うと、upstream は公開していない port で listen し、ready にならないまま `ready_timeout` で失敗する見込み（本物の Docker では確かめていない。M4。`docs/manual-test.md` の #30）。案内を ready の時間切れだけに付けるのは、`docker port` が答えるのは `-p` で公開した対応表で、中で誰が listen しているかに依らず、その段の失敗（127.0.0.1 の1行以外の答え、時間内にコンテナができない）は port の食い違いでは起きないため。案内には定義の値を入れない |
| D50 | docker の upstream のコンテナ名は `mcp-repo-relay-<server 名>-<乱数8桁の16進>`、label は `mcp-repo-relay.server=<server 名>`（2026-11-30） | 乱数の部分で、同じ server の hub が2つあってもコンテナ名が重ならない。名前と label は、後始末の失敗のログ（`docker rm -f <name>` で消せる形）と、hub が kill -9 されたときの掃除（M3）の手がかりになる（key の label は M2 で足す）。引き換え: 乱数の部分が既存のコンテナと重なると（2^-32）、起動が失敗し、その後片づけが相手のコンテナを消しうる。確率から見て受け入れる |
| D51 | hub は、`/mcp` のリクエストの本文を最後まで受け取ってから upstream に渡す。`Content-Length` を付けて渡し（chunked で受けたものも）、本文は解釈しない。本文がそろうまで、upstream には何も送らない。1件の本文の上限は 64 MiB（hub の定数。upstream の上限には合わせない）。超えたら、upstream に渡さずに 413（`request_too_large`）で断り、接続を閉じる（`Content-Length` で分かるときは、読む前に断る）。本文を読めなかったとき（壊れた chunked）は、upstream を呼ばずに 400（`bad_request`）を返す。本文のあるリクエストを upstream に2回送らない（2026-12-01。ユーザーの決定） | README §10 の D51 と同じ文面（理由: 応答が途中で切れる、固まる、upstream が途中までのリクエストを受け取る。採らなかった案: full duplex。引き換え: 本文がメモリに載る、応答を待ってから本文の残りを送るクライアントは `Drain` まで止まる）。経緯は PR #27 のコメント（レビューと比較） |
| D52 | README §7 の「exec 方式の port」の、残る危険の記述を訂正し、docker 方式についての記述を「docker 方式の port」の行に分ける（D28 の文面は変えない）。受け入れ（D28）は、閉じる手が決まるまでそのまま。閉じる手は、M2 の設計の前に、両方の窓について調べ、結果を見てからユーザーが決める（2026-12-01 に決めた。D53）。docker の前提と、docker での運転中・終了のときの窓は、M4 で、本物の Docker で確かめる。前提が崩れたら、docker 方式を勧める文を見直す（2026-12-01。ユーザーの決定） | README §10 の D52 と同じ文面（理由: 記述が守りの範囲を広く書いていた。M2 の relay が ready の直後に `initialize` を送る見込みで、起動のときの窓が M2 で重くなる。ready のときだけの確認では運転中・終了のときの窓を閉じない。採らなかった案: 記述だけを直して、閉じる手を調べない）。経緯は PR #31 のコメント（レビュー）と、§5.1 |
| D53 | exec 方式の port の窓を、listener の持ち主の確認で閉じる（調査メモの案 X、A1b'。ready のときと、接続を張るたび）。D28 で受け入れた線を、「別のユーザー」と「hub の session の外の同じユーザー」まで引き上げる。hub の session の中は守りの外。実装は M2 の最初の PR。前提（relay が hub を session leader として起動する）と細部（前景で動かす hub の扱い。調査メモ §9 の判断点 1、3〜6、9）は M2 の設計で決める。実装が入るまでは、D28 の受け入れのまま。docker 方式には、この確認はそのままでは効かない見込みで、本物の Docker での確認（M4）まで未確認のまま（docker の窓への手は、決めていない）（2026-12-01。ユーザーの決定） | README §10 の D53 と同じ文面（理由: PoC の A1b は両方の窓の場面を両方の OS で 0/10 にした。A1b' は組んでおらず「閉じる」は見込み。別のユーザーは Linux の1つの組だけの実測。M2 の relay が hub を session leader として起動するのと組。採らなかった案: M4 の後で exec と docker をまとめて決める。引き上げない）。経緯は調査メモ（PR #33）の §1、§7、§8、§9 |

CLAUDE.md の変更の案（K の PR の本文に書き、ユーザーの承認を得てから、オーケストレーターが入れる。**結果:** ユーザーの承認を得て、PR #22 で CLAUDE.md に入った。2026-11-30）:

- （「レイアウト」に `internal/procenv`、`internal/testutil/fakedocker`、`tools/mcp-host-probe` を足すことは、PR #13 が入れた（`81bb2a6` で merge 済み。ユーザーの決定、2026-11-30 の 6）。案から外す。）
- 「実装上の原則」の「中継は JSON-RPC の中身を解釈せず素通しする」に、D21 への参照を添える。
- 「テストの書き方の制約」に、`docker` を名前で実行する前に解決先が偽の `docker` であることを確かめること、socket は `t.TempDir()` の下の 0700 のフォルダに置くことを足す。socket の「上限に収まらないときに限り `os.MkdirTemp` と `t.Cleanup`」は **PR #13 が入れた**（U7。merge 済み）。
- 「secret の扱い」か「実装上の原則」に、D34（upstream のバイト列を hub 自身が書くものに出さない。`Redactor` に頼らない。`slog.SetDefault` を使わない）を足す。
- 「ビルドとテスト」の race detector の行（`check` が Linux で `-race` もかけること）は、`m1-race`（PR #14）の扱いに任せる。K は、PR #14 が CLAUDE.md の案を出していなければ、案に1行足す。

**README の古い記述（上の表にない。K が同じ節を触るときに直す。PR #16 のレビュー）:**

- §6.1 の「macOS は約104バイト」: 実測は 103 バイト（§6.4）。
- §7 の「debug モードでも `Authorization` はマスクする」: hub は debug でもヘッダの値を出さない（§6.2、D34）。
- §10 の「テスト用の代役の設計判断（T1〜T16）は `docs/test-doubles.md` の §4」: T17〜T29 は同じ文書の §6.6 にある。

**README の外で K が直すもの:**

- `docs/test-doubles.md`: 題と、冒頭の「どちらも…」の文（代役が2つの前提。偽の `docker` を含める）。§5 の「M1 以降で足すもの」に偽の `docker` が残っているのを直す（E）。冒頭の表に、package 専用の代役 `internal/secret/testdata/bin/fake-op` を1行（名前は `op` ではなく、絶対パスでだけ実行する。op のモックにない動きのため）（B）。§1〜§6 の節の番号は変えない。
- `docs/manual-test.md`: 手順書 `docs/host-protocol-probe.md` へのリンク（`progress.md`）。照合項目に、§11.2 の「偽の `docker` と本物の差」の Docker の挙動（`docker rm -f` がいない名前でも 0、CLI を kill するとコンテナが残る、SIGKILL された attached の `docker run` の終了コード（137 の見込み）、ready の前の port の転送が接続をすぐ閉じるか（EOF や reset）、`--listen-host` の loopback では届かないこと）と、`op` の項目（成功の経路で group に補助のプロセスが残るか、TTY のない hub から `op` が `/dev/tty` を開いて SIGTTIN で止まらないか）を足す。

## 11. リスクと、確かめていない前提

### 11.1 確かめたこと（2026-11-27）

- **【実測】:** `dev` コンテナ（Go 1.26.11、linux/arm64）の `/tmp` に作った使い捨ての module と、ホストの Docker Desktop 29.9.2（`golang:1.26.11` を `--pull never` で起動し、loopback の port だけを公開）で試した。リポジトリには何も足していない。
- **§2.2 の宣言のコンパイル:** このメモの5つの code block を、スクリプトで package ごとのファイルにそのまま写し（手を加えない）、`go build ./...` が通ること、`gofmt` で差分が出ないことを確かめた。あわせて、5つの package を使う `hub.Run` の下書き（§7 の順番で、約 250 行）を別の package に書き、build と `go vet` が通ること（型が噛み合うこと）を確かめた。本体のない関数をコンパイルするために、各 package に空の `.s` ファイルを置いている（確認のためだけの細工で、実装には要らない）。確かめたのは型だけで、§2.3、§2.4、§6.3 の規則（意味）は、実装のテストで確かめる。
- 宣言を直すたびに、同じスクリプトでやり直している（最後は、`CleanPath` の戻り値、`ErrLeftBehind`、`PhaseCleanup` を足した後。下書きには、後始末の失敗を `PhaseCleanup` にする分岐と、Phase から終了コードへの対応も入れた）。
- この改訂で足した【実測】: TOML を `map[string]any` に decode すると、値の出る入力がどれも `ParseError` になり行番号が取れること（§3）。`upstream.Env` の形の型が、fmt、slog（text と JSON）、`encoding/json` で名前だけになること（§2.4）。`Rewrite` で allowlist 以外を消してから注入する形での、ヘッダ、パスの変種、upstream が終わった後の dial の数（§6.1〜§6.3）。
- **【レビューの実測】:** PR #6 のレビュー（`f02a762` に対するもの）と再レビュー（`a387025` に対するもの）が、同じ `dev` コンテナとホストの Docker で試した結果。本物の image は、最初のレビューが `--network none` で起動し、外向きが止まっていることを確かめてから、`github_pat_dummyA1` で `tools/list` だけを送っている。再レビューは、本物の image を起動していない（`docker` の挙動は `golang:1.26.11` で測っている）。再レビューは、§2.2 の宣言のコンパイルも、別に作ったスクリプトでやり直して通している。
- 本物の `op`、MCP host は動かしていない。このメモの作業では、本物の image も起動していない。
- **2026-11-30 の改訂:** §2.2 の宣言は、コメントだけを変えた（名前、型、引数、戻り値は変えていない）。main（`6b5b93b`）の5つの package の `go doc -all` と、公開の名前と signature が一致することを、読み比べて確かめた。5つの code block を同じやり方（package ごとのファイルにそのまま写し、空の `.s` を置く）で `dev` コンテナでやり直し、`go build ./...` が通り、`gofmt -l` が空であることを確かめた【実測】（`hub.Run` の下書きは、やり直していない）。**2026-11-30 の2回目の改訂（M1 の実装の完了後）:** main（`f41052a`）の5つの package の `go doc -all` を `dev` コンテナで出し、§2.2 と名前ごとに比べた（一致。F、G、H は §2.2 にない公開の名前を足していない）。コメントだけを直し、code block のコンパイルは、やり直していない。第1波の【第1波の実測】は、各 PR の作者とレビュー役が `dev` コンテナ（Linux）と、この Mac（`scripts/test-darwin.sh`）で試したもので、このメモの作業では再実行していない。

### 11.2 リスクと未確認

- **本物の `op`:** 承認の回数（#12）、TTY のない hub からの承認（#13）、`--no-newline` と終了コードの想定（#1〜#4）は、すべて M4。hub は文言で分岐しないので、想定が外れても直すのは `Detail` の表示とモックに留まる見込み。`SecretTimeout`（90s）と `ready_timeout`（30s）の既定値は仮で、承認の時間切れ（#6）を測ってから見直す。
- **exec の port の取り合い（§5.1）:** 残る危険がある。受け入れると決めた（J8）。2026-12-01 に、残る危険の範囲を訂正した（README の D52）: 窓は、起動のとき（bind の前の子も生きているので、ほかのプロセスが答えれば ready になり、子が bind に失敗して終わっても、終了を検知するまでの要求が届く）と、運転中・終了のとき（子が port を手放してから、終了を検知するまで）の2つ。閉じる手は、M2 の設計の前に調べた（`docs/investigation/m1-port-window.md`）。ユーザーが、listener の持ち主の確認で閉じると決めた（README の D53。2026-12-01。D28 の線を「別のユーザー」と「hub の session の外の同じユーザー」まで引き上げ、hub の session の中は守りの外）。実装は M2 の最初の PR で、それまでは受け入れのまま。A1b' は組んでおらず、「閉じる」は見込み。前提と細部は M2 の設計で決める。docker の前提（Docker が host の port を持ち続けるので、起動のときの窓がない）と、docker での運転中・終了のときの窓は、M4 で、本物の Docker で確かめる。
- **推測のままの点:** 端末の SIGINT が docker の CLI に直接届くと停止が異常終了に見える、という §2.1 の理由（`Setpgid` と、`ctx` の取り消しを優先する規則で、どちらでも困らない形にした）。`Drain` と `Shutdown` の細部（`http.Server` の挙動に乗る部分）は、D の PR（#9）で確かめた（§6.3）。
- **macOS:** socket のパス長の上限（103 バイト）、bind 直後の mode（0755）、親フォルダの検査、`Setpgid` と group への kill は、第1波の PR が `scripts/test-darwin.sh` で確かめた（B、C、D）。
- **Docker Desktop 以外（colima、podman など）:** `docker port` が複数行や `0.0.0.0` を返すかもしれない。`127.0.0.1:<p>` の1行以外は失敗にする（偽の `docker` の `port_wildcard`、`port_multiline` で確かめる）。
- **偽の `docker` と本物の差:** 実物の Docker を hub 経由で動かすのは M4。このメモとレビューが測った Docker の挙動（125、`docker port`、`-e NAME`、`docker stop`、`image inspect`）は、K の PR（#20）が `docs/manual-test.md` に照合項目として足した（#17〜#25。`docker rm -f` がいない名前でも 0 を返すこと、CLI を kill するとコンテナが残ることを含む）。F と H（PR #18、#21）の後に分かった、実物の Docker でしか確かめられない点は、`m1-docs-wrapup` が足した: docker のコマンドを直接動かす #26〜#28（`--rm` で消えかけているコンテナへの `stop` と `rm -f`、`docker port` が一時的に 0 で別の形を返すか、`docker port` の IPv6 の binding）と、hub から動かす #29〜#31（daemon が固まったときの後始末の時間、`upstream.port` と `--port` の食い違い、本物の image を hub から起動すること。外向きの通信の止め方は M4 でユーザーが決める）。
- **hub が kill -9 されたとき:** exec の子も、コンテナも残る。M3 で扱う（コンテナ名と label が手がかり。別のリポジトリの同じ名前の server と区別するための key の label は、M2 で足す）。
  - **注（2026-12-10。M4 の P5）:** M3 で、消さずに知らせる形に決まった（D76。`docs/design/m3-lifecycle.md` §5）。hub は手がかり（hub の pid と起動時刻、exec の pid、コンテナ名）を記録し、次の hub が `hub.log` に数で、`ps` と `doctor` が中身と見分け方の案内つきで知らせる（PR #74、#76、#77、#79）。kill -9 の後に次の relay が hub を起動し直すことは M2 で入っている。
- **止まった upstream:** 応答ヘッダの timeout を置かないので、応答しない upstream へのリクエストは、クライアントが切るまで残る。
- **本文がメモリに載る（D51）:** hub は、転送中のリクエストの本文を全部メモリに持つ。合計は、同時に転送中のリクエストの本文の合計（1件 64 MiB まで。件数の上限はない）。本文は、そのリクエストの handler が戻るまで（SSE の応答なら、ストリームが閉じるまで）放さない（transport が送り終えた時点で放す作りにはしていない）。量は、PR #30 のレビューの実測で、応答が終わるまで本文の約 1 倍。読み込みの途中は、`io.ReadAll` が伸ばしながら読むので、確保の合計が一時的に本文の 2 倍強（約 2.2〜2.5 倍）になる。hub のクライアントは同じユーザーのプロセスだけで、MCP の POST の本文はふつう数 KiB〜数百 KiB なので、受け入れる。`Content-Length` だけを大きく宣言して止まるクライアントは、`io.ReadAll` が届いた分だけを持つので、宣言の分は取らない。
- **応答が来るまで本文の残りを送らないクライアント（D51）:** hub は本文がそろうまで upstream を呼ばないので、そのクライアントは `Drain`（の締め切り）まで止まる。本文の途中で止まったクライアントも同じ（応答中として数えるので、M3 の idle の判定でも止まったまま残る）。MCP のクライアント（Go の `http.Transport`、MCP の Go SDK）は応答を待たずに本文を送り切るので、起きない使い方。読みの timeout（`http.Server` の `ReadTimeout`）は置いていない（SSE の応答を切らないため。§6.2）。
- **本文の読みに期限がない（D51 の後も、前と同じ。PR #30 のレビューの推奨 3）:** 本文の途中で止まったクライアント、いつまでも少しずつ送るクライアントは、`Drain` まで flight に残る（upstream は呼ばれない。D51 の前も、transport が本文を待つ間、flight に残っていた）。そのあいだ、M3 の idle の判定（応答中が 0 であること）では、hub は終わらない。D51 で本文を handler の中で読むようになったので、本文の読みにだけ期限を付けるのは簡単になった（読む前に `ResponseController.SetReadDeadline` を付け、読み終えたら外す。SSE の応答には効かない。`Drain` が付ける締め切りと重ならない順番にする必要がある）。入れるかどうかは M3 で決める（README §12 の M3）。
  - **注（2026-12-10。M4 の P5）:** M3 で、期限を付けないと決まった（D83。`docs/design/m3-lifecycle.md` §4.7）。受け付けた `/mcp` の要求の本文の途中で止まったクライアントがいると、hub は idle で終わらない。`idle_timeout` は token の寿命の絶対の上限ではない、と README §7 に書いた。
- **上限を超えた後の接続（D51）:** 413 の後、HTTP server は接続を閉じるが、その前に、chunked の本文なら最大 256 KiB を読む。上限を超えた直後に本文を送るのをやめたクライアントの接続は、そのクライアントが閉じるか、hub の `Shutdown` まで残る（handler は戻っているので、`Drain` と `Activity()` には関わらない）。そのとき、hub の停止が最大 2 秒（`Run` の `Shutdown` の期限）延びる。これは既存の停止の上限（§6.3。exec 約 28 秒、docker 約 48 秒）の内に入っている（PR #30 のレビューの実測）。入口で断る既存の応答（404、405、415、503）にも同じことがあり、しかも `Connection: close` がないので、本文を送り終えていないクライアントには応答そのものが届かない（D51 の前からある。この PR の範囲の外。直すかは別の判断）。上限を超えた後も送り続けるクライアントは、413 の代わりに接続の reset を見ることがある。`Content-Length` で入口で断った 413 は、Go の `http.Transport` には届かないことが多い（§6.3 の M2 への申し送り）。
  - **注（2026-12-10。M4 の P5）:** 最後の文の「届かないことが多い」は、条件（keep-alive を切った形だったか）が確かめられていない実測による。keep-alive のままの Go の `http.Transport` では 413 が届いた調査がある（§6.3 の M2 への申し送りの注）。relay は keep-alive を切らずに本文を送り切り（D70）、64 MiB を超える本文は送る前に断る（README §4.2、§12 の M2）。
- **MCP の POST の本文の単位（D51）:** 「1つの完結したメッセージ」は MCP の Go SDK のソースで確かめただけで、MCP の仕様の原文と、github-mcp-server（v2.3.0）が本文をどう読むかは確かめていない（§6.2）。
- **secret はメモリの中の Go の string。** 消去はしない。`[inject.env]` に入れた secret は、コンテナの環境として `docker inspect` で見える（README §7 の「必要な upstream を除く」の範囲）。`Redactor` は、同じバイト列だけを伏せる。8 バイト未満の値（改行を含む値では、8 バイト未満の行）と、形を変えて出された値（base64 など）は伏せない。
- **子に渡す PATH から要素を除くこと（§2.1、U1）:** 規則のとおりに実装でき、op のモックを PATH の先頭に置く前提を壊さないことは、レビューが試しの実装で確かめている【レビューの実測: 44 項目】。docker の CLI が、plugin や credential helper を cwd から実際に拾うかどうかは、試していない。相対の PATH に頼る upstream は、起動した後に自分の中で失敗する（ログの1行が手がかり）。exec の `[inject.env]` の `PATH` も、子に渡す前に掃除する（D38。PR #17 で実装済み。§2.1）。
- **PATH の要素がすべて除かれたとき:** `PATH=`（空の値）が残り、子の側は cwd を探す【レビューの実測】。PATH が空と相対の要素だけ、という隅の場合で、除く前より悪くはならない。ログの1行（除いた要素の並びと、残った要素の数 0）で、この状態だと分かる。もとから `PATH=` だった場合も、同じ行が出る（§2.3）。空の PATH を、存在しない絶対パスなどに置き換えて cwd の探索まで止める形は、入れていない（利用者の PATH に要素を足さない、という D20 の範囲を出るので、要るなら M3 で PATH の補完と一緒に決める）。
  - **注（2026-12-10。M4 の P5）:** M3 の PATH の補完（PR #73。D92）は、要素を末尾に足すだけで、空の PATH を置き換える形は入っていない（`docs/design/m3-lifecycle.md` §8.1、§8.2）。補うフォルダがあれば、補完の後は子に渡す PATH が空でなくなる。exec の `[inject.env]` の `PATH`（D38）には補完を当てないので、そこが空と相対の要素だけなら、この項のまま。
- **後始末の失敗（U2、終了コード 4）:** exec では、SIGKILL は失敗しないが、**確認は失敗しうる**（Linux で `/proc` が読めないか member を見せない（`hidepid` の mount など）、別のユーザーの member（setuid など）で EPERM が続く）。そのときは「残っている」に倒して `ErrLeftBehind` を返す（fail-loud。§2.4）。ふつうの環境（Mac、CI、`dev` コンテナ）では誤検知は出ていない【第1波の実測。PR #12】。C は kill の差し替え口でこの経路を試している。`hub.Run` の側では、G が差し替え口で模したテスト（`TestRunLeft`）を持ち、本物の失敗は docker（`rm_fails`）で H が試す。docker で、`rm -f` が自動の削除と重なって 0 以外になる場面は、再レビューの 6 回では出ていない（F に待ち方を任せた）。これが実際に起きると、片づいているのに終了コード 4 になりうる。M4 で本物の Docker を通すときに見る。**`daemon_down` で終了コード 4 に見える件は、いまのまま妥当**（オーケストレーターの判断、2026-11-30。PR #18 のレビュー）: ふつうは先に `CheckDockerImage` が止める（終了コード 1）。`image inspect` と起動の間（secret の解決、最大 90s）に Docker が止まった場合だけ 4 になり、`rm -f` で確かめられない以上「残っているかもしれない」は正しい。docker の後始末は、daemon が固まっても `StopGrace` + 30s で打ち切る（D37）。
- **exec の `WaitDelay`:** 500ms。Linux と Mac の両方で確かめた（C）。子が終わった後に group に残りがある場合は、`Done` の後の `Stop` が SIGKILL で片づける（§2.4）。
- **group への signal に残る窓（U3。M1 では受け入れる）:** 何が残るか:
  - **exec の upstream（`Upstream.Stop`）:** 子が reap された後は、group に member がいることを signal 0 で確かめてから SIGTERM、SIGKILL を送る。確かめてから送るまで（数回のシステムコールの間）に、子が reap されるか最後の member が終わり、その id が新しい group に渡ると、signal が無関係な group に届く。macOS では、`os.Process` が reap の後に印を付けるので、その差も同じ窓に入る。
  - **`op`（`OpProvider.Resolve` の取り消しと期限切れ）:** SIGKILL の前に signal 0 で確かめる。同じ窓に加えて、`op` 本体が回収され、group が空なのに、group の外のものが pipe を持っていて `Wait` が戻らない間は、signal 0 が「その id の group がある」としか分からず、それが `op` の group かどうかは分からない（PR #10 の再レビュー。前の版より広がってはいない）。
  - **偽の `docker`（テストだけ）:** `flock` を持つ pid だけに signal を送るので、窓は lock を確かめてから kill までの間（マイクロ秒）。
  - 塞ぐには、子の終了を reap せずに知る作り（Linux の `waitid(WNOWAIT)`、macOS の kqueue の `NOTE_EXIT`）が要る。入れていない。id が一周する必要があり、起きる確率は低い。
- **group を抜けた子孫:** exec の upstream が `setsid` などで group を抜けた子孫（自分で daemon になる server）は、`Stop` が止めず、残りとしても数えない。hub が終わった後も動き続けうる（§2.4）。docker では、コンテナの中のことなので当たらない。
- **`op` が成功の経路で残すもの:** `op` が終了コード 0 で終わったときは、group に何も送らない。`op` が補助のプロセスを残す作りなら、それは残る。stdout を持ち続ける子がいれば、`Wait` は `WaitDelay`（`KillGrace` + 1s）の後に戻り、値は受け入れられる。本物の `op` がそうするかは確かめていない（M4。オーケストレーターの判断で、M1 では kill しない）。
- **`op` と端末:** `op` は自分の process group（背景の group）で動き、stdin は `/dev/null`。本物の `op` が `/dev/tty` を直接開いて読もうとすると、SIGTTIN で止まり、`KindTimeout` で終わりうる【推測】（M4）。
- **symlink ごしの `..` を含む PATH の要素:** `LookPath` は `filepath.Join` で字句的に畳むので、symlink の先の `..` を含む要素（`/a/link/..`）では、畳まない解決（shell、`execvp`）と解決先が変わりうる【第1波の実測。PR #7】。どちらも絶対パスで、cwd には届かない。hub が実行するのは `LookPath` の結果なので、hub が起動するものは一意に決まる。
- **`Activity()` の `last`:** リクエストが来た時刻で、終わった時刻では動かない（§6.3）。長い SSE の直後に idle と見なしうる。M3 の idle 判定を設計するときに決める。
  - **注（2026-12-10。M4 の P5）:** M3 で、来た時刻と終わった時刻の遅いほうに決まり、入った（PR #75。D94。§6.3 の注）。
- **`Template.String()` の doc comment:** `m1-config-followup`（PR #19）が「ログとエラーに出さない」に直した（§2.2）。`Template` の表示を伏せる保険は入れない（§3.1）ので、`Template` を渡さない決まりが破れると、そのまま値が出る。守りは G、H、I の漏れのテスト。
- **`path` の `%`:** `m1-config-followup`（PR #19）で、config が断るようになった（D36）。ready の確認の URL も、転送と同じ組み立て方になった（D41。PR #18）。
- **詰まった stderr（M1 では直さない）:** hub の stderr が、読み手はいるが読まれない pipe で詰まると、`hub.Run` のログの書き込みで止まり、停止が進まない（upstream も socket も残ったまま。§8）。1回目の signal はログより先に取り消すが、それでは足りない。2回目以降の signal も無視する（D44）ので、外から止める手段は SIGKILL だけになる。M2 で hub の stderr をファイルに向け、M3 で、上限（exec 約 28s、docker 約 48s）と余裕が過ぎても `Run` が戻らなければ、ログより先に終了コード 4 で終わる watchdog を検討する（N 回目の signal で強制終了する形より、待つ側が SIGKILL を使わずに 4 を受け取れる。PR #23 のレビューの提案）。
  - **注（2026-12-10。M4 の P5）:** M2 で hub の stderr はファイルに向いた。M3 で検討し、watchdog は作らないと決まった（D86。`docs/design/m3-lifecycle.md` §6.3）。引き換えとして、`Drain` の最後の待ちと記録の書き込み（fsync）には期限がなく、そこで固まった hub は残る（`stop` は時間切れを知らせるだけ）。
- **Go の runtime による終了（D48）:** panic、fatal error、SIGQUIT では、後始末がされず、終了コードは 2（起動の失敗と同じ番号）。upstream と socket が残りうる。待つ側は、1 以外の 0 でない終了で残りを探す（README §8）。
- **標準の `log` の `Fatalf`（Go のソースで確かめた。実行はしていない。PR #24 のレビュー）:** go1.26.11 の `net/http` の `transport.go` の `tryPutIdleConn` に `log.Fatalf("dup idle pconn %p in freelist", pconn)` があり、同じ接続を2回 idle の一覧に入れようとしたとき（`net/http` の内部の矛盾）だけ呼ばれる。`log.Fatalf`（`log.go`）は、出力先によらず（`io.Discard` でも）、出力の後に `os.Exit(1)` を呼ぶ。hub では、`withheldLogWriter` が固定の warn を1件出した直後に、後始末なしに終了コード 1 で終わる（upstream と socket が残りうる）。「1 = 何も起動していない」に、ごくまれな穴がある（README §8 に1文）。hub のバイナリの依存（`go list -deps ./cmd/mcp-repo-relay` の全 `GoFiles`）で、`os.Exit(1)` に届くのはこれ1つ（レビュー役が grep で確かめた。`flag` の `os.Exit` は `ExitOnError` のときだけで、hub は `ContinueOnError`。`x/text` の `log.Panic` は panic なので 2）。M1 では扱わない。D48 の「待つ側が残りを探す」の範囲を 1 に広げるかは、M2 の設計で決める（README §12 の M2）。
- **hub が読む config と、relay が key を計算した内容のずれ:** hub は `ConfigPath` を自分で読むので、間に編集が入るとずれる。M2 で、`RunOptions` に内容（または key）を渡す口を足す。
