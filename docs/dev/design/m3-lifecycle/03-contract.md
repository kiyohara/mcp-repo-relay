# 3. 契約（宣言）

ここに書く名前と形は、PR の間の契約。細部（unexported な名前、内部の分け方）は実装に任せる。

## 3.1 `internal/state`

```go
// MetaName is the record of the current hub of a state directory. Only a hub
// that a relay started with --lock-fd and --state-dir writes it, while it
// holds the lock; it replaces the file at every start. Nothing removes it:
// neither the program nor, by its guidance, the user (§5.3).
const MetaName = "meta.json"

// LeftoversName is the record of what earlier hubs of the directory may have
// left behind (§5.3). Written by the same hubs, under the same lock.
const LeftoversName = "leftovers"

// MaxRecordBytes bounds meta.json and leftovers, on read and on write.
const MaxRecordBytes = 64 << 10

// MaxLeftovers bounds Leftovers.Entries.
const MaxLeftovers = 8

// Meta is the content of meta.json, version 1.
type Meta struct {
	Version  int          `json:"version"` // 1
	Key      string       `json:"key"`     // must equal the Dir's key
	Root     string       `json:"root"`    // the repo root the key was made from
	Name     string       `json:"name"`    // the server name
	Kind     string       `json:"kind"`    // "exec" or "docker"
	HubPID   int          `json:"hub_pid"`
	Started  time.Time    `json:"started"` // when the hub started (UTC)
	Upstream MetaUpstream `json:"upstream"`
}

// UpstreamState is what a record knows of an upstream (§5.2).
type UpstreamState string

const (
	UpstreamNone    UpstreamState = "none"    // nothing was started, or nothing of it is left (confirmed)
	UpstreamPending UpstreamState = "pending" // about to be started; exec: no pid yet
	UpstreamRunning UpstreamState = "running" // started; PID is set
)

type MetaUpstream struct {
	State     UpstreamState `json:"state"`
	PID       int           `json:"pid,omitempty"`       // the child (exec) or the docker CLI (docker)
	Container string        `json:"container,omitempty"` // docker: the name (D50), from pending on
}

// Leftovers is the content of leftovers, version 1.
type Leftovers struct {
	Version int        `json:"version"` // 1
	Key     string     `json:"key"`     // must equal the Dir's key
	Entries []Leftover `json:"entries"` // oldest first, at most MaxLeftovers
	Dropped int        `json:"dropped"` // entries dropped at MaxLeftovers, in all
}

// Leftover is the upstream of an earlier hub whose state was not none.
type Leftover struct {
	HubPID   int          `json:"hub_pid"`
	Started  time.Time    `json:"started"` // of that hub
	Name     string       `json:"name"`    // the server name of that hub (Meta.Name)
	Kind     string       `json:"kind"`
	Upstream MetaUpstream `json:"upstream"` // pending or running
}

// ReadMeta and ReadLeftovers read with OpenPrivate. A missing file is
// (nil, nil). Anything else that is not a valid record of this Dir is an
// error, and the file is left as it is.
func (d *Dir) ReadMeta() (*Meta, error)
func (d *Dir) ReadLeftovers() (*Leftovers, error)

// WriteMeta writes m atomically (0600). It sets Key, and refuses an m that
// is not valid or is larger than MaxRecordBytes.
func (d *Dir) WriteMeta(m *Meta) error

// CarryOver adds the upstream of prev to leftovers when its state is not
// none (§5.3). An entry with the HubPID and Started of one already there is
// not added again. Past MaxLeftovers the oldest go and Dropped grows.
func (d *Dir) CarryOver(prev *Meta) error

// SetAside renames name (MetaName or LeftoversName) to name+".rejected",
// replacing an earlier one (§5.3, Y10). Before that it checks an existing
// destination with Lstat: only a regular file of the current user may be
// replaced; anything else (a link, a directory) is an error, and nothing is
// renamed.
func (d *Dir) SetAside(name string) error

// OpenPrivate opens path for reading without blocking (O_NONBLOCK) and
// without following a symbolic link (O_NOFOLLOW). On the open file it checks
// that it is a regular file of the current user whose group and other bits
// are all 0, and then clears O_NONBLOCK.
func OpenPrivate(path string) (*os.File, error)

// RespawnsPath returns <dir>/respawns (M2-17).
func (d *Dir) RespawnsPath() string

type LockState int

const (
	LockMissing LockState = iota + 1 // no hub.lock was seen
	LockFree                         // it could be taken at that moment
	LockHeld                         // someone held it at that moment: a hub, a relay, another probe
	LockInvalid                      // hub.lock is not a regular file of the user
)

// ProbeLock looks at hub.lock without creating it (no O_CREATE): it tries
// the lock once and releases it at once. An error is none of the states.
func (d *Dir) ProbeLock() (LockState, error)

// List returns an entry per directory below <home>/mcp-repo-relay whose name
// is a key. It creates nothing; a missing <home>/mcp-repo-relay is an empty
// list. A directory that fails its own checks, or disappears, is an entry
// with Err set; it still has Key and Path, and the others are listed.
func List(home string) ([]ListEntry, error)

type ListEntry struct {
	Key  string
	Path string
	Dir  *Dir // nil when Err is set
	Err  error
}

// Lookup is Open without creating: a missing directory is (nil, nil).
func Lookup(home, key string) (*Dir, error)

// BoundSocketPath is SocketPath (M2) for the operation commands, with one
// more check: a recorded path counts only when its file name is this
// directory's fallback name (D75), which depends on Path. A recorded path
// with another name is an error. It creates nothing and does not read TMPDIR.
func (d *Dir) BoundSocketPath(limit int) (path string, ok bool, err error)
```

- **記録の形の決まり（読むときも書くときも）:** 版は 1。`key` はその state dir の key。`root` は絶対パス。`name` は `ValidName` を通る。`kind` は `exec` か `docker`。pid は 2 以上。`none` は pid もコンテナ名も持たない。`running` は pid を持つ。docker の `pending` と `running` は、コンテナ名が `mcp-repo-relay-<name>-<8 桁の16進>` で、`<name>` が記録の `name`（D50）。exec はコンテナ名を持たない。`pending` は pid を持たない。`started` は 0 でない。`leftovers` の項目は `pending` か `running` で、項目ごとに `name` を持ち（docker のコンテナ名の `<name>` は、その項目の `name`）、`meta.json` がなくても、脇に置かれていても、それだけで確かめられる。数は `MaxLeftovers` まで、`dropped` は 0 以上。大きさは `MaxRecordBytes` まで。
- 記録に secret は入らない。`[inject.*]` の値、`args`、`env:` の名前、config のパスも入れない（§10）。
- `TryLock`（M2）は `hub.lock` を `O_CREATE` で開く【読: `internal/state/lock.go`】。relay はそのまま使う。運用コマンドは `ProbeLock` だけを使い、lock を作らず、作業のために持たない。`ProbeLock` が一瞬 lock を持つ間に来た relay は、「待っている」の行を1回出して、次の問い合わせで進む（害はない）【読: `internal/relay/start.go` の `start`】。
- **実装での決め（PR #76）:**
  - 記録は、decode した値を、この版の書き方（字下げした JSON、時刻は UTC、最後に改行）で encode し直したバイト列と、完全に同じときだけ使う（オーケストレーターの決め）。書く前にも、encode と decode で同じ値に戻ることを確かめ、戻らなければ固定の誤り（UTF-8 でない root などを断る）。引き換え: 後の版が書き方を変えると、古い版はその記録を脇に置く（Y10）。
  - `Started` は UTC で書く。`dropped` は `math.MaxInt` で止まる（そこからは「少なくとも」の意味）。
  - `List` は、key の形の名前（16 桁の小文字の16進）の symlink を、`Err` つきの項目として返す。フォルダでないもの（通常のファイル）は並べない。`<home>/mcp-repo-relay` が `Open` の確かめに通らなければ、`List` が誤りを返す。
  - `ProbeLock` は、開けない `hub.lock` を `Lstat` で分ける（socket や、他人の通常のファイルは `LockInvalid`。途中の誤りは error）。
  - `SetAside` は、行き先が FIFO、元のファイルの hard link、他人のファイルのときも、何も変えずに失敗する。脇に置いた名前は `meta.json.rejected` と `leftovers.rejected`（公開の定数はない）。`CarryOver` は、前の記録がない、または upstream が none なら、何も読み直さず何も書かない。持ち越すものがあるときだけ `leftovers` を読み直し、読めなければ何も書かずに誤りを返す。
  - 分かっている限り: `internal/state` の誤りの鎖には、記録から読んだパスが残りうる（呼ぶ側は型と分類だけを出す。M3 の後の候補。§15.3）。
- **実装での決め（PR #79）:** `(*Dir).CheckFallbackSocket(env []string, limit int) (string, error)` を足した。`ChooseFallbackSocket` と同じ確かめを同じ順で行い、作らず、書かず、変えない（`Mkdir` の代わりに、親があってフォルダで、`access(2)` で書きと検索ができることを確かめる）。`d` はまだない state dir でもよい。記録 `socket-path` を書けるかは言わない。`doctor` が使う（§7.5）。

## 3.2 `internal/hub`

```go
type RunOptions struct {
	// ... (M1, M2 のまま)

	// OnUpstream is called, when not nil, as the state of the upstream
	// changes (§5.2): pending right before the start (with the container
	// name for docker), running right after the process started (from
	// upstream.Options.OnSpawn), and none after a start that returned an
	// error not wrapping upstream.ErrLeftBehind, or a Stop that returned nil.
	// Run calls it from its own goroutine only, and waits for it. Its error:
	// §5.6.
	OnUpstream func(UpstreamRecord) error

	// RequestStop is called, when not nil, at most once, when the Server
	// accepts POST /_relay/stop (§6.1). The cli passes it only to a hub that
	// it has bound to its state directory and whose socket is that directory's
	// (§5.2); it is the cancel of the ctx
	// it gives Run, behind the one "stopping" state that its signal handling
	// shares. When nil, the Server answers /_relay/stop with 404, as it does
	// an unknown path.
	RequestStop func()

	// Clock and IdleTick replace, when not nil, the clock and the ticker of
	// the idle watch. Clock returns a wall-clock time and a monotonic reading
	// taken together (§4.3). Only tests set them (§11.1, §11.2).
	Clock    func() (wall time.Time, mono time.Duration)
	IdleTick <-chan time.Time
}

type UpstreamRecord struct {
	State     string // "none", "pending" or "running"
	PID       int    // running only
	Container string // docker, pending and running
}

// Health gets one field, added only (the relay decodes with json.Unmarshal,
// ignores unknown fields, and reads at most 4 KiB).
type Health struct {
	// ... (M1, M2 のまま)
	Activity *HealthActivity `json:"activity,omitempty"` // set by an M3 hub; absent from an older one
}

type HealthActivity struct {
	LastRequest string `json:"last_request"` // RFC 3339 (UTC); "" when no request came (§4.2)
	InFlight    int    `json:"in_flight"`
}
```

- 終了の段（`Phase`）は足さない【読: `internal/hub/run.go`】。
- `Activity` を指し示しにしたのは、古い hub（欄がない）と、要求の来ていない M3 の hub（`last_request` が空）を分けるため。
- cli の `stopOnSignals` と `RequestStop` は、止まり始めの状態を1つ共有する（いまの goroutine の中の `stopping` を、両方から見える1つに移す）。先に来たほうが cancel を呼び、後のものは何もしない（signal は D44 の2回目以降と同じに warn、要求は何も書かない）。cli の側の変更は P10（§12）が持つ。
- **実装での決め（PR #78）:**
  - 公開の名前を足した: `StopPath`（`"/_relay/stop"`）、`CodeKeyMismatch`（`"key_mismatch"`）、`StopStatus`（`"stopping"`）、`StopAnswer`（202 の本文の型）。本文の上限は unexported な `maxStopBody`（1 KiB）。
  - 本文は、`key` がちょうど1つの JSON の object だけ（正しい UTF-8 で、token ごとに読む。`"key"` は大文字小文字を区別して1回、null でない文字列。その後は空白だけ）。ほかは 400。1 KiB を超える本文は 413（`Content-Length` で分かれば読む前に）。key が合わなければ 409。key が合えば 202 で、`requestStop` を呼ぶのは、hub の終わりがまだ決まっていないとき（前の受け付け、`Drain`、idle の claim、確認の失敗、upstream の終了のどれもないとき）だけ。決まっていても 202 を返す。
  - `/_relay/stop` の debug のログのメソッドは、`net/http` の9つのメソッドの名前か `other` の固定の語（送り手の書いたバイト列を写さない）。
  - cli は、結びつけが済み、定義を parse でき、`BoundSocketPath` が誤りなく返したパスが自分の `--socket` と同じときだけ `RequestStop` を渡す。止まり始めの状態は `atomic.Bool` で signal と共有する。受け付けた要求に固有のログの行はない。止まり始めを決めた要求のときだけ、`Run` が signal のときと同じ `stopping the hub` の行を出す（202 ごとに停止の行が出るとは限らない）。
  - 分かっている限り: latch 済みでまだ server に届いていない確認の失敗は見えない（§6.1 のとおり）。202 から `Drain` までの間、health は `ok` のことがあり、`/mcp` は転送されうる（どちらも保証されない）。`/mcp` と知らないパスの debug のログは、送り手のメソッドとパスをそのまま写す（M3 の後の候補。§15.3）。1 KiB と時間は測っていない。
- **実装での決め（PR #75）:** `Server.Activity` のコメントを §4.2 の定義にそろえた。health の `last_request` は、秒までの RFC 3339（UTC）。

## 3.3 `internal/upstream`

```go
// SpawnInfo is what the upstream package tells its caller right after it
// started a process: the child (exec) or the docker CLI (docker).
type SpawnInfo struct {
	PID int
}

// In Options:
//
//	OnSpawn func(SpawnInfo) error
//
// called, when not nil, right after cmd.Start and before the wait for ready,
// in the goroutine of StartExec or StartDocker. An error makes the start
// fail: what was started is stopped as after any failed start (D37), and the
// error is a *StartError of a new stage StageRecord, joined with an error
// that wraps ErrLeftBehind when that stop could not confirm the end.
```

- いまの `StartExec` と `StartDocker` は、ready を待ってから戻り、pid は package の中にある。失敗のときは、自分で止めてから戻り、止まったと確かめられなければ `ErrLeftBehind` を包む。`cmd.Start` の前の誤り（引数の検証、終わった ctx）と `cmd.Start` の失敗では、何も起動していない【読: `internal/upstream/exec.go` の `startExec`、`docker.go` の `startDocker` とそのコメント】。hub は `SpawnInfo` を `UpstreamRecord` に写して `OnUpstream` を呼ぶ（hub の型を upstream が import すると循環する）。
- pid の「ある / ない」の確かめ（§2.2 の signal 0 か `/proc`・libproc）は `internal/ops` の unexported な関数に置き、upstream の package には足さない。
- **実装での決め（PR #74）:** `OnSpawn` は `cmd.Start` の後、port、ready、持ち主の確認の前に、ctx がどうでも呼ばれる。何も起動しなかったときは呼ばれない。`StageRecord` は 7（`record`）。その `StartError` の文言は固定で、フックの error の文を出さない（`Err` と `Unwrap` では残る）。
- **実装での決め（PR #79）:** `DockerPS(ctx context.Context, dockerPath string, env Env, keep int, args ...string) ([]byte, error)` を足した（`doctor` の `docker ps` 用。§5.4、§7.5）。`docker ps <args>` だけを、絶対パスの `dockerPath` で、`env` を環境の全部として、自分の process group で、`DockerCommandTimeout`（10 秒）と ctx の短いほうの間だけ実行し、その後は group に SIGKILL を送って回収する（10 秒は1回の実行の予算で、kill と回収を含む実時間の上限ではない）。stderr は捨て、stdout は `keep` バイトまで。誤りは docker の出力を持たない（固定の語と終了コードのほか、起動の OS の error、ctx の原因、出力の上限の値は含みうる）。終了コード 0 でも stdout を終わりまで読めなければ、固定の失敗（`the output of docker ps was not read to its end`）。分かっている限り: 共有の Docker の実行が、leader を回収した後に、その process group に signal を送りうる隙間がある（PR #79 の K1。M3 の後の候補。§15.3）。

## 3.4 `internal/procenv`

```go
// CompletePath returns a copy of env in which PATH has each of dirs that is
// not already one of its entries appended at its end, in order (D20). It
// never removes or moves an entry. PATH is the last "PATH=" entry of env, as
// in Get; earlier ones are dropped, as CleanPath does. A missing PATH and an
// empty PATH become the dirs. env is not changed.
func CompletePath(env []string, dirs []string) []string
```

- **実装での決め（PR #73）:** 足すものがなければ（`dirs` が空か、全部がもう PATH にある）、ない PATH はないまま（`PATH=` を作らない。オーケストレーターの決め）。比べるのは綴りの完全一致。`dirs` に2回あるものは1回だけ足す。空の PATH に足すときは、先頭に `:` を付けない。`dirs` の要素は `:` を含まない前提。

## 3.5 `internal/cli` と `internal/ops`

- 引数（README §8 の形）: `ps`（引数なし。repo を決めず、`git` を実行しない）、`stop [<name>] [--root <dir>] [--all]`、`logs <name> [--root <dir>] [-f]`（`--raw` が増える。〔Y8 = (b)〕）、`doctor [<name>]`。`stop --all` は `<name>` とも `--root` とも組まない（組めば使い方の誤り）。`stop --all` も `git` を実行しない。repo を決めるもの（`stop`、`stop <name>`、`logs`、`doctor`）は `--root` か `git rev-parse`。`<name>` は `state.ValidName` を通るものだけ（予約名は D65 のとおり完全一致で断る）。
- hub の内部用のフラグに、任意の `--state-dir <dir>` を足す（§5.2）。
- `internal/ops`: `PS`、`Stop`、`Logs`、`Doctor`。終了コードは §7.6。
- `completeDirs`（unexported。既定は `/opt/homebrew/bin`、`/usr/local/bin`。§8.3）。
- **実装での決め（PR #79、#77）:**
  - 振り分けは `internal/cli/ops.go`（使い方の文もそこ）。`<name>` は先頭に置き、フラグはその後（名前の後に名前でない引数があれば `unexpected arguments` で 1）。`--help`（`-h`）は、名前の後のフラグの並びにあれば使い方を出して 0（名前の前でも、名前と見なされずにフラグとして読まれる）。フラグの読みは最初のフラグでない引数で止まり、`--root --help` の `--help` は `--root` の値になる。`ps` は名前を取らないので、`ps gh --help` は `unexpected arguments` で 1。`logs -f gh` も 1。
  - 明示の空の名前（`stop ""`、`logs ""`、`doctor ""`）は、名前の誤りで 1（`""` で選ぶ範囲を repo の全部に広げない）。`--root ""` は `--root must not be empty` で 1。
  - 運用コマンドは、標準の `log` を relay と同じ固定の1行の writer に向ける。SIGINT と SIGTERM を捕まえるのは `logs -f` だけ。
  - hub の `--state-dir` は、`--lock-fd`、空でない `--key`、`--config-stdin` と組むときだけ（欠ければ使い方の誤りで 1。PR #77）。
