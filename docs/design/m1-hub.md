# M1（hub 単体）の設計メモ

M1（README §12）を複数のワーカーで並行して実装するための基準。実装のワーカーとレビュー役は、このメモの §2 の宣言を package 間の契約として扱う。契約を変える必要が出たら、実装の前に報告する。

- 作成: 2026-11-27。前提は README §3〜§8、§10（D1〜D20）、§14、調査メモ、`docs/test-doubles.md`。
- 印: **【実測】** はこのメモの作業で試したこと（§10.1 に条件）。**【推測】** は試していないこと。**（J1）** などは、ユーザーの判断が要る点（§9）で、本文には推奨の形を書いてある。印のない細部は、合意済みの方針の範囲内でここで決めたもの。

## 1. 範囲

完了条件（偽 upstream に `initialize` → `tools/list` → `tools/call` が hub 経由で通り、注入したヘッダが届く）を満たす最小の形にする。後のマイルストーンの分は、受け口だけを置く。

| 項目 | M1 でやること | 後に送るもの |
|---|---|---|
| 入口 | `hub.Run(ctx, RunOptions)` と、前景で動く最小の `hub` サブコマンド（J1） | `--key`、detach、relay からの起動（M2） |
| config | 全キーを読み、検証する（`[lifecycle]` も） | `idle_timeout` を使うのは M3 |
| socket | 渡されたパスに 0600 で listen する。既にあればエラー | パスの決定、state dir、lock、stale の掃除（M2） |
| idle | `Server.Activity()`（最後のリクエストの時刻、応答中の数）を公開するだけ | タイマーと終了（M3） |
| 停止 | `ctx` の取り消しで upstream を止めてから戻る。CLI は SIGINT と SIGTERM を `ctx` につなぐ（J1） | hub が kill -9 されたときの孤児の掃除、復旧（M3） |
| PATH の補完 | しない。ただし子プロセスの解決は、すべて明示の環境で行う（§2.1）。M3 は、その環境を組み立てる関数を足すだけで済む | 補完の実装（M3、D20） |
| ログ | `*slog.Logger` を受け取る。CLI は stderr に出す | `hub.log`、`meta.json`（M2、M3） |
| D14 | 何もしない（本文を読まない）。`Mcp-` で始まるヘッダは通す | `server/discover` の扱い（M2、relay） |

## 2. package の境界と interface

```
cli ─▶ hub.Run（組み立て）─▶ config    （外部の依存は TOML parser だけ）
            │              ─▶ secret    （標準ライブラリだけ）
            │              ─▶ upstream  （標準ライブラリだけ）
            │              ─▶ procenv   （新規。標準ライブラリだけ）
            └▶ hub.Server（proxy）: config、secret、upstream を import しない
```

- `config`、`secret`、`upstream`、`procenv` は互いを import しない。型の変換（`config` の値から `upstream` の Spec を作る、など）は `hub.Run` だけが行う。
- `hub.Server` には、注入するヘッダを関数で渡す。`upstream` には、環境変数を `[]string` で渡す。どちらも secret の型を知らない。

### 2.1 子プロセスの規則（`op`、`docker`、`exec` の `command` に共通）

- `secret` と `upstream` は、実行ファイルを**絶対パス**で受け取り、名前の解決をしない。`os.Getenv`、`os.Environ`、`exec.LookPath` を使わない。
- 名前の解決は `hub.Run` が `procenv.LookPath(name, env)` で行う。`env` は `RunOptions.Env`（CLI は `os.Environ()` を渡す）。必要なものだけを解決する（`op://` の参照がなければ `op` を探さない）。
- 理由: `exec.Command(name)` は `cmd.Env` ではなく、自分のプロセスの PATH で解決する【実測】。明示の環境で解決すれば、テストは PATH を並列に差し替えられ、`opmock.Resolve` で解決先を実行前に確かめられる。M3 の PATH の補完（D20）は、`RunOptions.Env` を作る箇所に関数を1つ挟めば入る。

### 2.2 宣言（契約）

```go
package procenv
func LookPath(name string, env []string) (string, error) // env の PATH だけで探す。"/" を含む name は絶対パスだけ可。なければ ErrNotFound

package config
func Load(path string) (*Config, error)
func Parse(data []byte, source string) (*Config, error) // M2 の relay は、key の計算に使った内容をそのまま渡せる
type Config struct {
	Upstream  Upstream
	Secrets   map[string]string // 名前 → 参照。ここでは形だけを検査する
	Headers   []Pair            // [inject.headers]。名前順
	Env       []Pair            // [inject.env]。名前順
	Lifecycle struct{ IdleTimeout time.Duration }
}
type Upstream struct {
	Kind            Kind // KindDocker | KindExec
	Image, Command  string
	Args            []Template
	Port            int
	Path, ReadyPath string // ReadyPath が空なら Path を使い、どのステータスでも ready とみなす
	ReadyTimeout    time.Duration
}
type Pair struct{ Name string; Value Template }
type Template struct{ /* 解析済みの、placeholder 入りの文字列 */ }
func (t Template) Refs() []Ref
func (t Template) Expand(lookup func(Ref) (string, bool)) (string, error)
type Ref struct{ Namespace, Name string } // {"secrets","GITHUB_TOKEN"}、{"","port"}
type Error struct{ Source string; Problems []Problem } // 見つけた問題をすべて返す
type Problem struct{ Key string; Line int; Message string } // Key は "upstream.image" の形。Line は 0 なら不明

package secret
type Value struct{ /* 値は関数の中に閉じ込める */ }
func NewValue(s string) Value
func (v Value) Reveal() string // 呼ぶのは hub.Run の2か所だけ（ヘッダ、環境変数）
// Format、LogValue、MarshalText、MarshalJSON は "[REDACTED]" を返す
type Provider interface {
	Scheme() string                                              // "op"、"env"
	Check(ref string) error                                      // 形だけを見る。何も実行しない
	Resolve(ctx context.Context, refs []string) ([]Value, error) // 重複のない参照をまとめて受ける
}
type OpProvider struct{ Path string; Env []string; KillGrace time.Duration }
type EnvProvider struct{ Env []string }
func NewResolver(p ...Provider) *Resolver
func (r *Resolver) Check(named map[string]string) error
func (r *Resolver) Resolve(ctx context.Context, named map[string]string) (map[string]Value, error)
func Redactor(values ...Value) func(line []byte) []byte // 出力の中の値を "[REDACTED]" に置き換える
type Error struct{ Kind Kind; Name, Ref string; ExitCode int; Detail string; Err error }
// Kind: InvalidRef、UnsupportedScheme、Unavailable、Timeout、Canceled、Failed、NotSet、InvalidValue

package upstream
type Upstream interface {
	URL() *url.URL                  // http://127.0.0.1:<port>
	Done() <-chan struct{}          // プロセス（コンテナ）が終わると閉じる
	Err() error                     // Done の後。Stop によるものは nil、それ以外は *ExitError
	Stop(ctx context.Context) error // 何度呼んでもよい。graceful → 強制
}
type Options struct {
	ReadyPath               string
	ReadyAnyStatus          bool
	ReadyTimeout, StopGrace time.Duration // StopGrace の既定は 5s
	Output                  io.Writer     // upstream の stdout と stderr
	Logger                  *slog.Logger
}
type ExecSpec struct{ Path string; Args, Env []string; Dir string; Port int }
type DockerSpec struct {
	DockerPath, Image, Name string
	Args                    []string
	ContainerPort           int
	CLIEnv                  []string // docker コマンド自身の環境
	ContainerEnv            []string // "NAME=value"。コンテナには -e NAME（名前だけ）で渡す
	Labels                  map[string]string
}
func PickLoopbackPort() (int, error)
func StartExec(ctx context.Context, s ExecSpec, o Options) (Upstream, error)     // ready になってから戻る
func StartDocker(ctx context.Context, s DockerSpec, o Options) (Upstream, error)
type StartError struct{ Stage Stage; Err error } // Spawn、Port、Ready（時間切れ）、Exited（ready の前に終了）
type ExitError struct{ Code int; Signal string }

package hub
type ServerOptions struct {
	Upstream     *url.URL
	UpstreamPath string
	Inject       func(h http.Header) // 転送の直前に呼ぶ。注入するヘッダを Set する
	Health       Health              // GET /_relay/health がそのまま JSON で返す
	Logger       *slog.Logger
}
type Health struct{ Name, Version, UpstreamKind string; PID int } // secret と、その参照は入れない
func NewServer(o ServerOptions) *Server // Serve(net.Listener) error、Shutdown(ctx) error を持つ
func (s *Server) Activity() (last time.Time, inFlight int)
func ListenUnix(path string) (net.Listener, error) // 0600。ErrSocketExists、ErrSocketPathTooLong
type RunOptions struct {
	ConfigPath, Name, SocketPath, WorkDir string
	Env           []string
	Logger        *slog.Logger
	SecretTimeout time.Duration // 既定 90s
	OnReady       func()        // listen を始めた直後に呼ぶ
}
func Run(ctx context.Context, o RunOptions) error // ctx が取り消されるまで動く。戻る前に upstream を止める
type Error struct{ Phase Phase; Err error } // Config、Precondition、Secrets、Upstream、Listen、Runtime
```

`hub.Run` の順番: config の読み込みと検証 → 参照の形の検査、実行ファイルの解決、socket のパスの検査（ここまでは何も実行しない。承認ダイアログの前に、直せる誤りをすべて出す）→ secret の解決 → upstream の起動と ready 待ち → listen → `OnReady`。

終了コード（CLI）: 0 = 取り消しによる停止、1 = `Config` と `Precondition`、2 = `Secrets`、`Upstream`、`Listen`、3 = `Runtime`（運転中に upstream が終わった）。3 は README §8 への追加。

## 3. config（TOML）

parser は **`github.com/BurntSushi/toml` v1.6.0**。`go-toml/v2` v2.4.3 と同じ入力で比べた【実測】。

| 観点 | BurntSushi | go-toml/v2 |
|---|---|---|
| 未知のキー | `Undecoded()` が全件をキーの形（`upstream.imagee`）で返す。行番号はない | strict モードが全件を行番号つきで返す |
| 型の誤り | `line 4 (last key "upstream.port"): ... TOML value has type string; destination has type integer` | `cannot decode TOML string into struct field main.Upstream.Port of type int`（Go の型名が利用者に見える） |
| 既定値の判定 | `IsDefined(key...)` | ポインタの field |
| 外部の依存 | なし | なし |

決め手は、利用者に見える文言が TOML のキーで書かれることと、`IsDefined`。未知のキーに行番号が付かない点は、ファイルが短いので受け入れる。どちらも、引用符つきのキー（`"X-MCP-Tools"`）の大文字小文字を保ち、キーと table の重複を構文エラーにする。大文字小文字だけが違うヘッダ名の重複は検出しないので、自前で検証する。

### 3.1 キー

| キー | 型 | 既定値 | 検証 |
|---|---|---|---|
| `upstream.kind` | string | 必須 | `"docker"` か `"exec"` |
| `upstream.image` | string | docker で必須 | exec では書けない。空白なし、`-` で始まらない |
| `upstream.command` | string | exec で必須 | docker では書けない。`/` のない名前（PATH で探す）か絶対パス |
| `upstream.args` | string の配列 | `[]` | `${port}` だけ使える |
| `upstream.port` | integer | docker で必須 | コンテナの中の listen port（1〜65535）。exec では書けない |
| `upstream.path` | string | `"/mcp"` | `/` で始まる。`?`、`#`、空白なし |
| `upstream.ready_path` | string | なし | 同上。あれば `GET` が 200 で ready。なければ `path` への `GET` に HTTP の応答が返れば ready |
| `upstream.ready_timeout` | string（duration） | `"30s"` | 1s〜5m |
| `secrets.<NAME>` | string | - | NAME は `[A-Za-z_][A-Za-z0-9_]*`。値は `op://...` か `env:<NAME>`。どこからも参照されない secret はエラー |
| `inject.headers.<Name>` | string | - | Name は HTTP の token。大文字小文字を無視して重複なし。下の予約名は書けない |
| `inject.env.<NAME>` | string | - | NAME は `[A-Za-z_][A-Za-z0-9_]*`。docker では `PATH`、`HOME`、`DOCKER_` で始まる名前は書けない（§5） |
| `lifecycle.idle_timeout` | string（duration） | `"30m"` | 正の値。M1 は読むだけ |

- 未知のキーと table はエラー。型は厳密に見る（`"X-MCP-Readonly" = true` はエラーで、`"true"` と書くよう案内する）。
- 予約名（`[inject.headers]` に書けない）: `Host`、`Content-Length`、`Content-Type`、`Accept`、`Last-Event-ID`、`Connection`、`Transfer-Encoding`、`Upgrade`、`TE`、`Trailer`、`Keep-Alive`、`Proxy-` で始まるもの、`Mcp-` で始まるもの、`X-Relay-Error`。クライアントか hub が決めるヘッダなので、注入と混ぜない（§6）。
- placeholder は `${secrets.<NAME>}` と `${port}` だけ。`$$` は `$` 1文字。それ以外の `${...}` はエラー。展開は1回だけで、展開後の値をもう一度走査しない。

| 場所 | `${secrets.X}` | `${port}` |
|---|---|---|
| `inject.headers` の値 | 可 | 不可 |
| `inject.env` の値 | 可 | 可 |
| `upstream.args` | 不可（コマンドライン引数に secret を出さない。README §7） | 可 |

- `${port}` は「upstream が listen すべき port」。exec では hub が選んだ port、docker では `upstream.port` の値。exec で `args` にも `inject.env` にも `${port}` がなければエラー（upstream に port を伝える手段がない）。
- エラーメッセージ（英語）: 問題をすべて並べる。形は `<file>: <key>: <message>`（行が分かれば `<file>:<line>:`）。**値と、ソースの抜粋は出さない**（誤って貼られた raw token を stderr やログに写さないため。parser の抜粋つきの表示は使わない）。`[secrets]` の値が参照の形でないときも、値を出さずに「`op://` か `env:` の参照を書く」と案内する。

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

| 観点 | `op read` を参照ごとに直列で（推奨、J2） | `op inject` で一括 |
|---|---|---|
| 承認ダイアログ | 1回の見込み【推測】。本物では未実測（`docs/manual-test.md` の #12） | 1プロセスなので1回【推測】 |
| 失敗の切り分け | 失敗した呼び出し = 失敗した参照。文言を読まずに特定できる | 全体が失敗する。どの参照かは stderr の文言を読まないと分からない |
| 値の受け渡し | stdout が値そのもの（`--no-newline`） | 出力から値を切り出す。値に改行や区切りがあると壊れるので、工夫が要る |
| モック | 対応済み（正常、遅延、4種の失敗、呼び出しの記録） | 未対応。足すと M4 の照合項目も増える |

- GitHub のプリセットは secret が1つなので、どちらでも差が出ない。**切り替える条件:** M4 の #12 で、続けて読むと承認が複数回になると分かったら `op inject` にする。`Provider.Resolve` が参照をまとめて受けるので、変わるのは `OpProvider` の中とモックだけ。
- 呼び方: `<op の絶対パス> read --no-newline <ref>`。stdin は `/dev/null`。環境は `RunOptions.Env`。名前順に1つずつ、同じ参照は1回だけ。最初の失敗で止める（承認を続けて求めない）。stdout は 64 KiB、stderr は 4 KiB まで。
- 参照の形（実行の前に検査）: `op://` で始まり、`/` で区切った空でない要素が3つか4つ、制御文字なし。`env:<NAME>` は `RunOptions.Env` から読む（未設定と空は `NotSet`）。
- timeout: 解決の全体で `SecretTimeout`（既定 90s）。切れたら SIGTERM、`KillGrace`（2s）後に SIGKILL【実測: `cmd.Cancel` と `WaitDelay` で、trap つきの子が SIGTERM を受けて終わる】。M2 の relay の待ち時間は、`SecretTimeout` + `ready_timeout` より長くする（README §6.2 の例の 120 秒では余裕がない）。
- 失敗の分類は、起動の成否、`ctx` の状態、終了コード、出力の形だけで決める。**`op` の文言で分岐しない。**

| 状況 | Kind | hub の Phase |
|---|---|---|
| 実行ファイルを起動できない | `Unavailable` | Precondition |
| 期限切れ / hub の停止 | `Timeout` / `Canceled` | Secrets / - |
| 終了コードが 0 でない（拒否、時間切れ、参照なし、lock のどれも） | `Failed`（`ExitCode` と `Detail`） | Secrets |
| 終了コード 0 で、stdout が空か上限超え | `InvalidValue` | Secrets |
| `env:` の変数が未設定か空 | `NotSet` | Precondition |

- `Detail` は stderr の最後の1行を、制御文字を除いて 300 文字に切ったもの。表示専用。テストは `Kind` と `ExitCode == 1` を見て、`Detail` は `opmock.Msg*` を含むことだけを確かめる（モックの使い方の誤りは終了コード 64 なので、ここで見つかる）。bizdate のトラブルシュート表との突き合わせは、このリポジトリからは読めないので M4 に残す。
- secret を出さないための作り:
  - `Value` は値を関数の中に持つ。string の field だと、非公開の field として入れ子になったときに `%v` で値が出る。関数ならアドレスしか出ない【実測】。`Reveal()` を呼ぶのは `hub.Run` の2か所（`Inject` の closure、環境変数の組み立て）だけ。
  - upstream の出力は、`Redactor` を通してからログに書く（upstream がヘッダを記録する実装でも、hub のログに値を残さない）。エラーには、secret の名前、参照、ヘッダ名だけを入れる。
  - 展開後のヘッダの値に CR、LF、NUL などの制御文字があればエラー（切り詰めない）。結合テストで、ログとエラーの全文にダミーの token が現れないことを確かめる。

## 5. upstream の起動と監視

| | exec | docker |
|---|---|---|
| 起動 | `<絶対パス> <args>`。自分の process group（`Setpgid`）。cwd は `WorkDir` | `docker run --rm --pull=never --name <n> --label mcp-repo-relay.server=<name> -p 127.0.0.1::<port> -e NAME ... <image> <args>`。attached（`-d`、`-i`、`-t` なし） |
| port | hub が `127.0.0.1:0` で空きを取って閉じ、`${port}` で渡す | Docker が選ぶ。`docker port <n> <port>/tcp` を 100ms おきに呼び、`127.0.0.1:<p>` の1行だけを受け付ける【実測: コンテナができる前は終了コード 1】 |
| 環境変数 | `RunOptions.Env` のうち `PATH`、`HOME`、`TMPDIR`、`USER`、`LANG` と、`[inject.env]`。hub の環境は継がない（J7） | docker コマンドには `RunOptions.Env` と `[inject.env]` の値。コンテナには `-e NAME` で名前だけ【実測: 値が渡る。未設定の名前は渡らない】。値は引数に出ない |
| ready | ready の URL に `GET`。100ms おき、1回 2s、全体で `ready_timeout`。**子が終わっていたら、その時点で失敗** | 同じ（`docker run` が終わっていたら失敗） |
| 停止 | group に SIGTERM → `StopGrace` → SIGKILL | `docker stop -t <grace> <n>` → `docker run` の終了を待つ → 残っていれば `docker rm -f <n>` |
| 異常終了の検知 | `cmd.Wait` | `docker run` の終了【実測: `docker stop` で、attached の `docker run` はコンテナの終了コードで終わり、`--rm` でコンテナが消える】。125 は docker 自身の失敗【実測: image がない】 |
| ログ | stdout と stderr を `Options.Output` へ | 同じ（コンテナの出力と、docker のエラー） |

- attached にする理由: 1つのプロセスで、終了の検知、終了コード、ログが揃う（`docker wait` と `docker logs -f` が要らない）。コンテナ名は `mcp-repo-relay-<name>-<乱数8桁の16進>`。label は、M3 が孤児を探すための受け口。
- **docker の環境変数の受け持ち:** `hub.Run` は `CLIEnv`（`RunOptions.Env` のまま）と `ContainerEnv`（`[inject.env]` を展開したもの）を分けて渡す。`upstream` が、`docker run` のプロセスの環境を `CLIEnv` に `ContainerEnv` を重ねて作り、名前ごとに `-e NAME` を付ける。重ねた名前は docker コマンド自身にも見えるので、`config` が、`kind = "docker"` の `[inject.env]` で `PATH`、`HOME`、`DOCKER_` で始まる名前を断る（docker コマンドの接続先や設定を、config から変えさせない）。`docker port`、`docker stop`、`docker rm` は `CLIEnv` だけで動かす。
- **exec の port の取り合い:** 空きを取ってから upstream が bind するまでに、ほかのプロセスが同じ port を取ると、hub はその相手に token を注入しうる。ready の条件に「子が生きていること」を入れ、子の終了を検知したら転送をやめる（§6）。再試行はしない（bind の失敗とほかの失敗を、文言を読まずに区別できない）。子が生きたまま bind に失敗し、別のプロセスが ready の URL に応答する、という重なりは防げない。GitHub のプリセットは docker（port は Docker が取る）なので当たらない。

### 5.1 偽の `docker` コマンド（`internal/testutil/fakedocker`）

- 形: リポジトリに置いた固定の shim（`testdata/bin/docker`。`exec "$FAKE_DOCKER_BIN" fake-docker "$@"` だけの bash）と、テスト用バイナリ自身を `fake-docker` の役で起動し直す Go の実装。`TestMain` で `fakedocker.RunIfChild()` を呼ぶ（`fakeupstream.RunIfChild()` と順番は問わない。第1引数の役の名前が違う）。理由: 引数の検査を bash 3.2 で書くより確かで、偽 upstream を同じプロセスの中で動かせる。shim を固定のファイルにするのは、op のモックと同じ（T2）。
- `docker run`: 上の形の引数だけを受け付ける。`-e NAME=value`、`-d`、`-p` の loopback 以外、知らないフラグは、終了コード 64 と `docker mock:` で始まる stderr（モックの使い方の誤り。op のモックと同じ区別）。受け付けたら、`127.0.0.1:0` で偽 upstream（`fakeupstream.NewHandler`）を自分の中で動かし、状態（名前、pid、port）を `FAKE_DOCKER_STATE` のフォルダに書く。SIGTERM で終了コード 0。
- `docker port <n> <port>/tcp`: `127.0.0.1:<p>` を出す。コンテナがなければ終了コード 1。
- `docker stop [-t N] <n>`: SIGTERM を送って終了を待つ。なければ終了コード 1。`docker rm -f <n>`: SIGKILL して状態を消す。
- 失敗の再現（`FAKE_DOCKER_FAIL`）: `daemon_down`（全コマンドが終了コード 1）、`image_missing`（`run` が 125）、`exit_early`（ready の前に終了コード 1）、`crash_after=<duration>`（運転中に終了）。`FAKE_DOCKER_READY_DELAY` で ready を遅らせる。
- 呼び出しの記録: 1回1行、引数をタブ区切り（op のモックと同じ書式）。`-e` の名前ごとに、環境にあったかどうかも書く。値は書かない。
- 解決先の確認: `fakedocker.RequireFirstInPath`（この Mac には本物の `docker` がある）。

## 6. hub の HTTP

unix socket で受ける endpoint。パスは完全一致で、query は捨てる。

| リクエスト | 動作 |
|---|---|
| `GET /_relay/health` | 200、JSON（`status`、`name`、`version`、`pid`、upstream の `kind`）。listen しているなら、secret は解決済みで upstream は ready |
| `POST`、`GET`、`DELETE` の `/mcp` | upstream の `path` へ転送する |
| `/mcp` へのほかのメソッド / ほかのパス | 405 / 404（hub が返す） |

`/mcp` だけにする理由（J5）: github-mcp-server は `/readonly`、`/x/{toolset}` などを別の設定として受ける（調査メモ §3.1）。`X-MCP-Toolsets` ヘッダは `X-MCP-Tools` との和集合になる（同 §3.3、実測）。URL の toolset でも同じになると見ている【推測】。任意のパスを通すと、allowlist の外の tool に届きうる。

ヘッダの規則（クライアント → upstream）:

1. 通すのは、`Content-Type`、`Accept`、`Last-Event-ID`、`Mcp-` で始まるもの（`Mcp-Session-Id`、`MCP-Protocol-Version`、2026-07-28 の `Mcp-Method` など）だけ。ほかは捨てる（`Authorization`、`X-MCP-*`、`Cookie`、`Accept-Encoding`、`User-Agent`、`X-Forwarded-*`）。`Rewrite` を使うと `X-Forwarded-For` は消えるが、それ以外（`X-MCP-Toolsets`、クライアントの `Accept-Encoding`）はそのまま upstream に届く【実測】ので、自前で落とす。
2. `Accept` がなければ `application/json, text/event-stream` を付ける（ないと upstream は 400）。あればそのまま。
3. `Host` は `127.0.0.1:<port>` になる（`Rewrite` と `SetURL`【実測】）。`User-Agent` は `mcp-repo-relay/<version>`。
4. 最後に `Inject(h)` を呼ぶ。注入は `Set`（上書き）。1 と名前が重ならないことは、config の予約名で保証する。
5. 応答は、ステータス、ヘッダ、本文をそのまま返す。ただし `X-Relay-Error` は upstream の応答から消す。

実装: `httputil.ReverseProxy`（`Rewrite`、`FlushInterval: -1`）と専用の `http.Transport`（`Proxy: nil`、`DisableCompression: true`、応答ヘッダの timeout なし）。SSE は、最初の event が、2つ目を upstream が書く前にクライアントに届く【実測】。クライアントが切れると、upstream へのリクエストも取り消される【実測】。`http.Server` は `ReadHeaderTimeout` だけを設定する。本文の上限は hub では設けない（upstream が 5 MiB で断る）。

**本文は読まない。** JSON-RPC の解釈（D14 の `server/discover` を含む）は hub に入れない。`Mcp-` で始まるヘッダを通すので、M2 で「relay が 2026-07-28 のヘッダを作る」と決まっても、hub は変えずに済む。

hub が自分で返すエラーには、`X-Relay-Error: <code>` と、JSON の本文（`{"error":{"code":...,"message":...}}`）を付ける。M2 の relay は、このヘッダで upstream の応答と区別する。ヘッダ名は、通す対象の `Mcp-` の外に置く。

| 状況 | ステータス | code |
|---|---|---|
| パスが違う / メソッドが違う | 404 / 405 | `not_found` / `method_not_allowed` |
| upstream に接続できない、応答ヘッダの前に切れた | 502【実測: `ErrorHandler` が呼ばれる】 | `upstream_unreachable` |
| 停止の途中 | 503 | `shutting_down` |

- upstream 自身の 4xx と 5xx は、印を付けずにそのまま返す。応答の途中で upstream が切れたら、ストリームを閉じる（ヘッダは送信済み）。
- **upstream のプロセスが終わったら、hub は再起動せず、受け付けをやめて `Runtime` のエラーで終わる**（J6）。次の relay が新しい hub を起動する（README §6.3）。
- `Activity()`: `/mcp` のリクエストごとに時刻を記録し、handler が戻るまで（SSE が閉じるまで）を応答中として数える。health は数えない。

## 7. テストの計画

| package | 確かめること | 代役 |
|---|---|---|
| `config` | 正しい例、既定値、§3.1 の検証の各行、placeholder、エラーに値が出ないこと | なし（`testdata/*.toml`） |
| `secret` | 正常、遅延、4種の失敗、期限切れで `op` が kill されること、呼び出し回数と順番、`env`、`Value` を各 verb と slog と JSON で出しても値が出ないこと、`Redactor` | op のモック（`m.Path()` を `OpProvider.Path` に渡す。名前で実行しない） |
| `procenv` | 明示の PATH での解決。`opmock.Resolve` と同じ結果になること | op のモック（実行しない） |
| `upstream`（exec） | ready、停止、運転中の終了（`Done` と `Err`）、ready の前の終了、ready の時間切れ、渡した環境だけが届くこと | 偽 upstream（別プロセス） |
| `upstream`（docker） | 引数の形、`-e` が名前だけであること、port の取得、停止の手順、image なし、daemon なし | 偽の `docker` |
| `hub`（Server） | §6 のヘッダの規則の各行、パスとメソッド、エラーの表、SSE を溜めないこと、`Activity()` | 偽 upstream（プロセスの中）。SSE は、テストの中の handler が1つ目の event を流し、テストが読み終えるのを待ってから2つ目を流す |
| `hub`（Run）= **完了条件** | 下 | op のモック、偽 upstream（exec）、偽の `docker` |
| `cli` | `hub` サブコマンドの引数と終了コード | なし |

**完了条件のテスト（`internal/hub`）:** `t.TempDir()` に TOML を書き、`hub.Run` をテストのプロセスの中で動かす（`RunOptions.Env` は必要なものだけ）。unix socket ごしに、MCP Go SDK の client（`_test.go` だけ）で `initialize` → `tools/list` → `tools/call echo_headers` を送り、次を確かめる。exec と docker の両方で行う。

- `authorization.matches_expected` が true、`X-Mcp-Tools` が config の値、`host` が `127.0.0.1:<port>`。
- クライアントが付けた `Authorization` と `X-MCP-Toolsets` が、upstream に届いていない。
- `op read` の呼び出しが1回。ログとエラーの全文に、ダミーの token がない。
- `ctx` を取り消すと、upstream のプロセスが終わってから `Run` が戻る。

制約の守り方（別プロセスは、テスト用バイナリの起動し直しと固定のスクリプトだけで、`go` を呼ばない）:

- `op` と `docker` の解決先: `hub.Run` のテストは、実行の前に `RunOptions.Env` の PATH を `opmock` と `fakedocker` の `RequireFirstInPath` に渡す。「`op` が見つからない」テストは、PATH を空のフォルダだけにして、`opmock.Resolve` の `ok` が false であることを確かめてから実行する（M1 は PATH を補わないので、これで本物に届かない。M3 で補完を入れるときに、差し替えの口を足す）。
- ダミーの token は `github_pat_dummy` で始める。socket は `t.TempDir()` の下。`ListenUnix` は、長すぎるパスを `ErrSocketPathTooLong` で断る。この Mac の `$TMPDIR` は 49 文字【実測】で、`t.TempDir()` はその下に `<テスト名><乱数>/001/` を足す。macOS の上限は 103 バイト【推測: 未実測。Linux は 107 バイトまで通った】なので、socket を使うテストは名前を短くし、socket 名は `h.sock` にする。helper が長さを見て、超えていたら理由つきで失敗させる。

代役に足すもの: 偽の `docker`（§5.1）だけ。op のモックは変えない（`op read` を選ぶ場合）。偽 upstream も変えない（SSE を小出しにする tool は、上の handler で足りるので M1 では作らない）。`docs/test-doubles.md` には、偽の `docker` の節と、§5 の更新を入れる。

## 8. 実装の分け方

| PR | ブランチ | 触るもの | 先に要るもの | 完了条件 |
|---|---|---|---|---|
| A | `m1-config` | `internal/config/`、`go.mod`、`go.sum` | - | §3 の検証がテストで固定されている |
| B | `m1-secret` | `internal/secret/` | - | §4 の表がテストで固定され、Mac でも通る |
| C | `m1-upstream-exec` | `internal/upstream/`（exec と共通部分） | - | §7 の exec の行。Mac でも通る |
| D | `m1-hub-server` | `internal/hub/`（`server*.go`、`socket*.go`） | - | §6 の表と規則がテストで固定されている |
| E | `m1-fakedocker` | `internal/testutil/fakedocker/`、`docs/test-doubles.md`（新しい節） | - | §5.1 の仕様と、自身のテスト。Mac でも通る |
| F | `m1-upstream-docker` | `internal/upstream/`（`docker*.go`） | C、E | §7 の docker の行 |
| G | `m1-hub-run` | `internal/procenv/`、`internal/hub/`（`run*.go`）、`internal/cli/`、README、`docs/test-doubles.md` の §5、`docs/manual-test.md` | A〜D（docker の分は F） | **M1 の完了条件のテスト**。README への反映（§9 の下） |

- **第1波: A、B、C、D、E を並行**（触るファイルが重ならない。`go.mod` を触るのは A だけ）。**第2波: F と G を並行。** G は exec で完了条件を満たし、F の merge 後に docker の分を足す。
- J1 で「ライブラリだけ」を選んだ場合は、G から `internal/cli/` を外す。ほかは変わらない。
- どの PR も、`scripts/dev.sh check` と、A 以外は `scripts/test-darwin.sh` を通し、作者とは別のワーカーがレビューする。§2.2 の宣言を変えたくなったら、実装の前に報告する。README を触るのは G だけにする（衝突を避ける）。

## 9. ユーザーの判断が要る点

| # | 論点 | 選択肢 | 推奨と理由 |
|---|---|---|---|
| J1 | M1 に `hub` サブコマンドと、シグナルでの停止を入れるか | (a) 入れる: `mcp-repo-relay hub --config <file> --socket <path> [--name <n>]`、前景で動く (b) `hub.Run` だけ | (a)。手で動かして確かめられ、M4 の準備にもなる。M3 の「シグナル処理」のうち、`ctx` につなぐ部分だけを前に出すことになる。引数は M2 で変わりうる（内部用） |
| J2 | secret の解決 | (a) `op read` を参照ごとに (b) `op inject` で一括 | (a)。失敗した参照を文言を読まずに特定でき、モックが対応済み。承認の回数は M4 で確かめ、複数回なら (b) に切り替える（§4） |
| J3 | config のキー（§3.3） | (a) `command`、`${port}`、`ready_path`、`ready_timeout` を足し、`docker_args` は入れず、未知のキーと使われない secret をエラーにする (b) 個別に変える | (a)。利用者に見える形なので、名前の好みがあれば、実装の前に直す |
| J4 | docker の image が手元にないとき | (a) `--pull=never` で失敗させ、`docker pull` を案内する (b) 自動で pull する（いまの wrapper と同じ） | (a)。pull は時間が読めず、host の起動 timeout（Codex の設定例は 30 秒）に当たる。失敗の理由も分かりやすい |
| J5 | クライアントのヘッダとパス | (a) allowlist と `/mcp` だけ (b) すべて通し、危ないものだけ落とす | (a)。allowlist の外の tool に届く経路を閉じる。README §15 の「素通し」を、本文だけの話に狭めることになる（D21 として記録する案） |
| J6 | 運転中に upstream が終わったとき | (a) hub も終わる (b) hub が起動し直す | (a)。fail-loud。次の relay が起動し直す。(b) は、落ち続ける upstream で繰り返しになる |
| J7 | exec の upstream の環境変数 | (a) 最小限と `[inject.env]` だけ (b) hub の環境を継ぐ | (a)。hub の環境は、最初に起動した host しだいで変わる。`GITHUB_*` が紛れると tool が黙って減る |

README §10 の既存の判断（D1〜D20）を覆すものはない。

**README に入れる変更**（G の PR で。このメモの PR では触らない）

- §5.2: キーの表と placeholder（§3.1）、例（§3.2）、「フォーマットは実装時に確定する」の削除。§5.3: J2 の結論と、切り替える条件。
- §7: クライアントのヘッダの allowlist、docker では `-e NAME` で値を引数に出さないこと。§8: `hub` サブコマンドの引数（J1）、終了コード 3。
- §10: J1〜J7 の結論を D21 以降に。§11-8: `docker_args` は入れない。§12: M1 の状態。§14: TOML parser、偽の `docker`。
- CLAUDE.md の「レイアウト」に `internal/procenv` と `internal/testutil/fakedocker` を足す案（文面は G の PR の本文に書き、ユーザーの承認を得る）。

## 10. リスクと、確かめていない前提

### 10.1 このメモの作業で確かめたこと（2026-11-27）

本文の【実測】は、`dev` コンテナ（Go 1.26.11、linux/arm64）の `/tmp` に作った使い捨ての module と、ホストの Docker Desktop 29.9.2（`golang:1.26.11` を `--pull never` で起動し、loopback の port だけを公開）で試した結果。リポジトリには何も足していない。本文にないもの: `net.Listen("unix")` の直後の socket は 0755（umask 022）だったので、`ListenUnix` で 0600 にする。

### 10.2 リスクと未確認

- **本物の `op`:** 承認の回数（#12）、TTY のない hub からの承認（#13）、`--no-newline` と終了コードの想定（#1〜#4）は、すべて M4。hub は文言で分岐しないので、想定が外れても直すのは `Detail` の表示とモックに留まる見込み。`SecretTimeout`（90s）と `ready_timeout`（30s）の既定値は仮で、承認の時間切れ（#6）を測ってから見直す。
- **本文で推測とした点:** exec の port の取り合いで残る危険（§5）、URL の toolset との和集合（§6。J5 の (a) なら、どちらでも安全）。
- **macOS:** socket のパス長の上限、`Setpgid` と group への kill は、Mac では試していない。C と D の PR が `scripts/test-darwin.sh` で確かめる。
- **Docker Desktop 以外（colima、podman など）:** `docker port` が複数行や `0.0.0.0` を返すかもしれない。`127.0.0.1:<p>` の1行以外は失敗にする。
- **偽の `docker` と本物の差:** 実物の Docker を hub 経由で動かすのは M4。§10.1 の Docker の項目は、G の PR で `docs/manual-test.md` に照合項目として足す。
- **hub が kill -9 されたとき:** exec の子も、コンテナも残る。M3 で扱う（label とコンテナ名が手がかり）。
- **止まった upstream:** 応答ヘッダの timeout を置かないので、応答しない upstream へのリクエストは、クライアントが切るまで残る。
- **secret はメモリの中の Go の string。** 消去はしない。`[inject.env]` に入れた secret は、コンテナの環境として `docker inspect` で見える（README §7 の「必要な upstream を除く」の範囲）。- **並行する PR の契約のずれ:** §2.2 の宣言は、コンパイルして確かめたものではない。G で噛み合わない箇所が出たら、小さな修正の PR で合わせる。
