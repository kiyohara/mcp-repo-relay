# M3（ライフサイクルと運用コマンド）の設計メモ

M3（README §12）の設計。M1 の `docs/design/m1-hub.md`、M2 の `docs/design/m2-relay.md` と同じく、レビューとユーザーの判断を経て、M3 の実装の仕様になる。実装のワーカーとレビュー役は、§2 の宣言と規則を package 間の契約として扱う。契約を変える必要が出たら、実装の前に報告する。

- 作成: 2026-12-07。**ユーザーに聞く判断点は §13 にまとめた（12 件）。** 判断点に関わる本文は、推奨の案で書き、その箇所に「（判断点 N）」と添えた。推奨と違う案に決まったら、その箇所を直す。
- 前提: README の全体（特に §4、§6、§7、§8、§10 の D1〜D75、§11、§12 の M3 と M4、§14、§15）。`docs/design/m1-hub.md`（M2 と M3 への申し送り）、`docs/design/m2-relay.md`（§3、§4、§5、§8、§9、§13、§14、§16、§17）、`docs/design/m2-owner-check.md` の §11.3。`docs/test-doubles.md`、`docs/manual-test.md`。main（`d536507`）のコード。
- 印: **【実測】** はこのメモの作業で試したこと（§17）。**【読んだ】** はコードと文書を読んだだけのこと（出どころを添える）。**【推測】** は試しても読んでもいないこと。印のない細部は、合意済みの方針の範囲内でここで決めたもの（§14 に理由を並べた）。
- 本物の Docker、本物の `op`、MCP host を使う確かめは、手順だけを書いた（§15.3）。このメモの作業では実行していない。
- README と、このメモ以外の文書は、この PR では変えない。README に入れる変更は §16 に並べ、入れる PR を添える。

## 0. 対応表

もとの資料の項目を1行ずつ並べ、3つに分ける。**(A)** 合意済みの方針の範囲内で、このメモが決めた（§14）。**(B)** ユーザーに聞く（§13 の判断点の番号）。**(D)** M3 では扱わない（理由と行き先を添える）。「→」は、このメモの節。

### 0.1 README §12 の M3 の箇条

| # | 項目 | 分類 | 決めたこと、または問い |
|---|---|---|---|
| R1 | idle での終了（活動の記録を使って、idle で終わる） | (A)、(B) 判断点 1、2 | hub が自分の時計で見張り、条件を満たしたら、新しい要求を断る印を付けてから止まる。止め方の順番は判断点 1、終了コードは判断点 2 →§3 |
| R2 | 最後のリクエストの時刻を「来た時刻」のままにするか、終わった時刻でも動かすか | (A) | 来た時刻と終わった時刻の遅いほう（`forward` の後始末でも動かす）→§3.2 |
| R3 | hub の本文の読みに期限を付けるか | (B) 判断点 4 | 推奨は、本文の読みにだけ 60 秒の期限 →§3.5 |
| R4 | kill -9 の後に残った upstream（exec のプロセスとコンテナ）の掃除。コンテナは key の label が手がかり | (A)、(B) 判断点 5、6、7 | hub が state dir の記録（`meta.json`）に upstream を書き、次の hub が起動のとき（secret の解決の前）と `stop` が、記録に照らして消す →§4 |
| R5 | `stop`、掃除、`doctor` は `hub.lock` を消さない。state dir ごと消すのは `LOCK_NB` で取れたときだけ。`respawns` は hub が動いていても消してよい | (A) | どのコマンドも `hub.lock` を消さない。state dir ごと消す操作は M3 では作らない（要る場面がない。§6.5）。`respawns` を消すコマンドも作らず、いまの案内（relay の stderr の「数え直すには消す」）のまま →§6.5、§10 |
| R6 | 後始末が固まったときの強制終了の口（watchdog） | (B) 判断点 8 | 推奨は、止め始めてから `StopBudget` + 5 秒で、ログより先に終了コード 4 →§5.1 |
| R7 | 切り離した hub が SIGHUP を受けたらどうするか（いまは止まる。D43） | (B) 判断点 9 | 推奨は、D43 のまま（止まる）→§5.2 |
| R8 | `ps` / `stop` / `logs` / `doctor` | (A)、(B) 判断点 11、12 | 入力、出力、終了コード →§6 |
| R9 | `stop` が待つ時間は `StopBudget` より長く | (A) | `StopBudget(kind)` + 10 秒（watchdog の 5 秒の外）→§6.3 |
| R10 | `stop` と `ps` は lock で生死を見る。`stop` は health の `pid` に SIGTERM を送り、lock が空くまで待つ | (A) | そのとおり。`pid` は `meta.json` の hub の記録（pid と開始時刻）と照らしてから送る →§6.2、§6.3 |
| R11 | `hub.pid` と `meta.json` は、`ps` の表示に要るなら足す | (A)、(B) 判断点 5 | `meta.json` を1つ足す（`hub.pid` は作らない）。`ps` の repo の欄、引数なしの `stop`、掃除に要る →§4.2 |
| R12 | PATH の補完（末尾に足す、テストで差し替えられる形、実装の形） | (A) | `procenv.CompletePath` を足し、cli の入口（relay、hub、運用コマンド）で、渡す環境の PATH を組み立てる。自分のプロセスの環境は書き換えない →§8 |
| R13 | 完了条件: idle 後に hub と upstream が消える | (A) | 完了のテスト1 →§11.1 |
| R14 | 完了条件: hub を kill -9 しても次の relay が復旧し、残った upstream が消える | (A) | 完了のテスト2 →§11.1 |

### 0.2 README §11 の項目のうち、M3 に関わるもの

| # | 項目 | 分類 | 決めたこと |
|---|---|---|---|
| U1 | §11-5 idle の判定基準（方針は決まった。実装は M3） | (A) | 方針（最後のリクエストの時刻と応答中の数。`Mcp-Session-Id` は数えない）のまま実装する →§3 |
| U2 | §11-4 `op` を切り離したプロセスから呼んだときの挙動 | (D) M4 | M3 は `op` の呼び方を変えない。掃除は secret の解決の前に行うので、`op` に新しい呼び方は増えない（§4.4） |
| U3 | §11-10 CI に macOS のランナーを足すか | (D) M5 の前 | M3 は足さない（D16 の決定のまま）。M3 のプロセスまわりの変更は `scripts/test-darwin.sh --race` で確かめる（§11.4） |
| U4 | §11-2 host ごとの cwd | (D) M4 | `stop` と `ps` の「今いる repo」は relay と同じ決め方（`git rev-parse` か `--root`）なので、§11-2 の結果に左右されない |
| U5 | §11-1、§11-3、§11-6〜§11-9 | (D) | M3 に関わらない（済んだもの、M4 のもの、記録だけのもの） |

### 0.3 M1 のメモ（`docs/design/m1-hub.md`）の M3 への申し送り

| # | 出どころ | 項目 | 分類 | 決めたこと |
|---|---|---|---|---|
| M1-1 | §1 の表（idle）、§6.3、§11.2 | `Activity()` の `last` を終わった時刻でも動かすか | (A) | R2 と同じ →§3.2 |
| M1-2 | §1 の表（停止）、§11.2 | kill -9 の後の孤児の掃除と復旧 | (A)、(B) | R4 と同じ →§4 |
| M1-3 | §1 の表（PATH）、§2.1、§8 | PATH の補完の形。テストの差し替えの口 | (A) | R12 と同じ →§8 |
| M1-4 | §1 の表（ログ） | `hub.log`、`meta.json` | (A)、(B) 判断点 5、10 | `meta.json` →§4.2、`hub.log` の大きさ →§7 |
| M1-5 | §1 の表（label） | 孤児を探す（key の label） | (B) 判断点 7 | 消すのは記録にあるコンテナだけ。label だけで探したものは消さず、`doctor` が案内する →§4.5 |
| M1-6 | §6.3、§11.2、D44 | watchdog（N 回目の signal より、上限 + 余裕で 4） | (B) 判断点 8 | R6 と同じ →§5.1 |
| M1-7 | §8、§11.2 | 詰まった stderr で停止が進まない | (A) | watchdog が受ける（前景の hub も含む）→§5.1 |
| M1-8 | §6.3、D37 | `stop` は全体の上限より長く待つ | (A) | R9 と同じ →§6.3 |
| M1-9 | §7、D48 | 1 以外の 0 でない終了では、待つ側が残りを探す | (A) | `stop` は終了コードを受け取れない（hub の親でない）ので、終了コードでなく `meta.json` の記録で残りを探す →§4.3、§6.3 |
| M1-10 | §11.2 | 本文の読みの期限 | (B) 判断点 4 | R3 と同じ →§3.5 |
| M1-11 | §11.2 | PATH の要素がすべて除かれたとき（`PATH=`）。要るなら補完と一緒に決める | (A) | 補完で `/opt/homebrew/bin` と `/usr/local/bin` が入るので、空でなくなる（cwd を探さなくなる）。テストは補うフォルダを空にするので、テストの中ではいまのまま（D20 の範囲を出ない）→§8.2 |
| M1-12 | §8（`op` のテスト） | 補完を入れるときに、差し替えの口を足す | (A) | `internal/cli` の unexported な変数。テストの役は空にする →§8.3 |
| M1-13 | §10.1 の U8（D43） | 切り離した hub の SIGHUP | (B) 判断点 9 | R7 と同じ →§5.2 |

### 0.4 M2 のメモ（`docs/design/m2-relay.md`）の M3 への申し送り

§16 の「M3 への申し送り」の全部と、本文に散らばった「M3」の項目。

| # | 出どころ | 項目 | 分類 | 決めたこと |
|---|---|---|---|---|
| M2-1 | §16 | idle の後、relay は次の要求で起動し直す（K1）。idle の判定は relay の要求の来かたを前提にしてよい | (A)、(B) 判断点 1、3 | relay は GET の SSE を張らないので、応答中の数は POST の応答だけ（§3.1）。起動し直しを K1b に数えるかは判断点 3 →§3.6 |
| M2-2 | §16、§4.3 | `stop` と `ps` の生死は `LOCK_NB`。`stop` は health の `pid` に SIGTERM。`hub.pid` と `meta.json` | (A) | R10、R11 と同じ →§6 |
| M2-3 | §16 | kill -9 の後の exec のプロセスとコンテナの掃除（label の key と server）。M2 の relay は socket だけを消す | (A)、(B) | R4 と同じ →§4 |
| M2-4 | §16 | `stop`、掃除、`doctor` は `hub.lock` を消さない。state dir ごとは lock が取れたときだけ。`respawns` は lock なしで消してよい | (A) | R5 と同じ →§6.5 |
| M2-5 | §16、§0 の H19 | 切り離した hub の SIGHUP | (B) 判断点 9 | R7 と同じ |
| M2-6 | §16、§0 の H20 | kill -9 の後の掃除 | (A)、(B) | R4 と同じ |
| M2-7 | §16、§0 の A13 | PATH の補完（relay の `git` の解決にも） | (A) | relay も、補った PATH で `git` を探す（末尾に足すので、`/usr/bin/git` が先に見つかる場合は変わらない）→§8.2 |
| M2-8 | §16 | watchdog、`hub.log` の大きさ | (B) 判断点 8、10 | →§5.1、§7 |
| M2-9 | §16（Q3 の2件の1） | 起動の失敗のとき、reader の先読みの1行に error が返らない | (D) 扱わない | §9.1 |
| M2-10 | §16（Q3 の2件の2） | 4xx の batch に別の POST の `id` が混ざると、その `id` に2回答える | (D) 扱わない | §9.1 |
| M2-11 | §16（Q5a の (a)） | 大きな config の引き渡しの途中の signal | (D) 扱わない（M2 でも未割り当て） | §9.1 |
| M2-12 | §16（Q5a の (b)） | 入口が戻った後、プロセスが終わる前の signal | (D) 扱わない（同） | §9.1 |
| M2-13 | §16（Q5a の (c)） | host が stdout を読まない間に signal が来ると、`DELETE` が送られない | (D) 扱わない | §9.1 |
| M2-14 | §16（Q5a の (d)） | 5 秒の窓 | (D) 済み（PR #65） | — |
| M2-15 | §16（Q5b の分かっている限り） | 記録が1行多い、D8、host の起動し直しを数えない | (D) M2 のまま | §9.1 |
| M2-16 | §16（Q5b の FIFO） | state dir の中のファイルの読み取りを、ブロックしない open と通常のファイルの確認に | (A) 扱う | `state.OpenRegular` を足し、読む側の全部と `hub.log` の書く側に使う →§9.2 |
| M2-17 | §8（PR #64 のコメント） | `state` に `respawns` のパスを返す関数を足す | (A) 扱う | `(*Dir).RespawnsPath` →§2.1、§9.3 |
| M2-18 | §8 | ready の直後に終わった hub が起動の失敗として扱われる | (D) 扱わない | 安全な側に倒れる。idle の終了では起きにくい →§9.1 |
| M2-19 | §16（dial の確認と upstream の自分の終了が重なる） | v1 では受け入れ、M3 で見直す候補 | (D) 受け入れたまま | M3 の設計はこの重なりに触れない →§9.1 |
| M2-20 | §16（版の食い違い） | Homebrew の更新で relay と hub の版が食い違う。`stop` で止める | (A)、M5 | `stop --all` で止められる。案内は M5 の配布の文書 →§6.3、§15.4 |
| M2-21 | §3.5 | `doctor` が `.config/mcp-repo-relay/` の予約名を警告 | (A) | →§6.6 |
| M2-22 | §5.7 の表 | 起動の失敗の案内の `docker ps --filter label=mcp-repo-relay.key=<key>` | (A) | `doctor` と `ps` も同じ案内を出す →§4.5 |
| M2-23 | §16（後の候補） | op のモックの遅延を使うテストを関門に置き換える | (D) 未割り当てのまま | M3 の範囲外 |
| M2-24 | §8 の帰結 | session を持つ upstream では、idle の終了の後の要求で relay が KindLost で終わる | (A) 帰結として書く | M2 の決定のまま →§3.6 |

### 0.5 `docs/design/m2-owner-check.md` §11.3

| # | 項目 | 分類 | 決めたこと |
|---|---|---|---|
| O1 | kill -9 の後に残る exec の子の掃除（手がかりはログの pid。子の pgid と sid は子の pid） | (A)、(B) 判断点 5 | 手がかりはログでなく `meta.json`（pid、開始時刻）。ログは upstream の出力の行を含むので、プロセスに signal を送る根拠にしない →§4.2 |
| O2 | 確認が upstream を止めた後の終わり方は、運転中の終了と同じ。idle と signal に新しい形は増えない | (A) | そのとおり（idle の止め方は §3.3。確認の失敗の止め方は変えない） |

### 0.6 集計

README §12 の M3 の箇条 14 件、README §11 の 5 件、M1 の申し送り 13 件、M2 の申し送り 24 件、もう1本の 2 件。扱わない (D) は、M2 から来た見直しの候補と分かっている限りのうち 8 件（M2-9〜M2-13、M2-15、M2-18、M2-19）、済んだもの 1 件（M2-14）、M3 の外のもの 5 件（U2〜U5、M2-23）。どれも理由と行き先を添えた。ほかは (A) か (B)。

## 1. 範囲と package の境界

### 1.1 M3 で入れるもの、入れないもの

| 領域 | M3 で入れる | 入れない（行き先） |
|---|---|---|
| idle | hub の見張り、idle での停止、`last` の定義、本文の読みの期限（判断点 4）、idle の終わりの固定の行 | `idle_timeout` の下限（§3.7。README の注意だけ） |
| 掃除 | `meta.json`、次の hub と `stop` による、記録にある upstream の掃除 | label だけで見つけたコンテナの削除（判断点 7。`doctor` の案内だけ）。記録の前に kill -9 された exec の子（§4.6 の限り） |
| 停止 | watchdog、SIGHUP の扱いの確定 | N 回目の signal での強制終了（判断点 8 で採らない案） |
| コマンド | `ps`、`stop`、`logs`、`doctor` | `init`（M4）。`doctor` の upstream の起動試験（判断点 12。推奨では M4 以降） |
| ログ | `hub.log` の世代交代（判断点 10） | hub 自身による交代 |
| PATH | `procenv.CompletePath` と、cli の入口での適用 | GUI 経由の host での確認（M4。README §12 の M4） |
| relay | 起動し直しの口の読み（判断点 3）、`hub.log` の世代交代、state dir の読み書きの FIFO 対策 | GET の SSE、`DELETE` の順番の直し（§9.1） |

### 1.2 package の境界

- `internal/state`: state dir の中のファイルの名前と形（`meta.json`、`hub.log.1`）、読み書き（ブロックしない open と通常のファイルの確認）、state dir の一覧。**プロセスにも Docker にも触らない。**
- `internal/hub`: idle の見張りと停止、本文の読みの期限、health の足した欄、upstream の記録を外に渡す口（`RunOptions` の関数）。**state dir を知らない**（M2 と同じ。記録のファイルを書くのは cli）。
- `internal/upstream`: 残った upstream を、記録に照らして止める関数（exec のプロセスの開始時刻の読み取りは、持ち主の確認のコードを使い回す）。**記録のファイルを知らない**（記録の中身を値で受け取る）。
- `internal/relay`: 起動し直しの口に idle の行を足す（判断点 3）、spawn の前の `hub.log` の世代交代（判断点 10）。
- `internal/cli`: hub の入口（state dir を開き、`meta.json` を書き、起動のときの掃除、watchdog、PATH の補完）、relay の入口（PATH の補完）、運用コマンド。コマンドの本体は `internal/ops`（新しい package）に置き、`internal/cli` は引数の解釈と終了コードだけにする。
- `internal/procenv`: `CompletePath`。
- `internal/testutil/fakedocker`: `ps`（label と名前の filter、`--format`）と、hub が kill -9 されても「コンテナ」が残る形（§11.3）。`internal/testutil/fakeupstream`: stdout と stderr が閉じても終わらない形（§11.3）。

## 2. 契約（宣言）

ここに書く名前と形は、PR の間の契約。細部（unexported な名前、内部の分け方）は実装に任せる。

### 2.1 `internal/state`

```go
// MetaName is the record of the hub of a state directory: meta.json.
// Only a hub started by a relay (with --lock-fd) writes it, under the lock.
const MetaName = "meta.json"

// Meta is the content of meta.json. Unknown fields are ignored when read
// (a newer hub may add some); a missing file is "no record".
type Meta struct {
	Version  int       `json:"version"`  // the version of this format: 1
	Root     string    `json:"root"`     // the repo root the key was made from
	Name     string    `json:"name"`     // the server name
	Kind     string    `json:"kind"`     // "exec" or "docker"
	Config   string    `json:"config"`   // the path of the server definition
	Hub      MetaProc  `json:"hub"`      // the hub process
	Started  time.Time `json:"started"`  // when the hub started (UTC)
	Upstream *MetaUpstream `json:"upstream,omitempty"` // nil: nothing of the upstream may be left
}

// MetaProc identifies a process: the pid and its start time, as the
// owner check reads it (internal/upstream). A pid alone is not enough to
// signal it: the start time must match too.
type MetaProc struct {
	PID   int    `json:"pid"`
	Start string `json:"start"` // opaque per OS; compared for equality only
}

// MetaUpstream is what the hub started, written before it is started
// (Container) or right after (Process), and removed once the hub has
// confirmed that nothing of it is left.
type MetaUpstream struct {
	Process   *MetaProc `json:"process,omitempty"`   // exec: the child (also the leader of its group); docker: the docker CLI
	Container string    `json:"container,omitempty"` // docker: the container name (D50)
}

func (d *Dir) ReadMeta() (*Meta, error)          // missing file: nil, nil
func (d *Dir) WriteMeta(m *Meta) error           // writeFileAtomic, 0600
func (d *Dir) RespawnsPath() string              // <dir>/respawns (M2-17)
func (d *Dir) RotateLog(limit int64) (bool, error) // hub.log -> hub.log.1 when larger than limit (§7)

// OpenRegular opens path for reading without blocking (O_NONBLOCK), and
// fails unless it is a regular file (M2-16). The non-blocking flag is
// cleared before it is returned.
func OpenRegular(path string) (*os.File, error)

// List returns the state directories below home that look like ones of
// this tool (a key of 16 hex digits). It creates nothing, and checks each
// like Open does, without creating.
func List(home string) ([]*Dir, error)

// Lookup opens the state directory of key below home without creating
// it: a missing directory is (nil, nil).
func Lookup(home, key string) (*Dir, error)
```

- `Meta.Start` の中身は、Linux は `/proc/<pid>/stat` の starttime、macOS は `proc_pidinfo` の開始時刻（秒とマイクロ秒）の文字列。持ち主の確認（`internal/upstream` の `owner_linux.go`、`owner_darwin.go`）が読んでいるものと同じ【読んだ】。比べるのは等しいかだけ。
- `Meta` に secret は入らない。`[inject.*]`、`args`、`env:` の名前も入れない（§10）。

### 2.2 `internal/hub`

```go
type RunOptions struct {
	// ... (M1, M2 のまま)

	// OnUpstream is called, when not nil, with what the hub is about to
	// start (docker: the container name, before `docker run`) and with what
	// it started (exec: the child; docker: the CLI), and with nil once the
	// stop of the upstream confirmed that nothing is left. It is called on
	// the goroutine of Run, and Run waits for it. An error stops the start
	// (PhasePrecondition before the upstream starts; PhaseStart after).
	OnUpstream func(u *UpstreamRecord) error

	// OnStopping is called, when not nil, once, as the hub begins to stop
	// for a reason of its own (idle, the upstream ended, the check failed,
	// a failure after ready), before anything is logged, with the limit of
	// the stop (StopBudget of the kind). The cli arms the watchdog (§5.1).
	// A stop by a signal is armed by the cli itself, at the signal.
	OnStopping func(budget time.Duration)
}

type UpstreamRecord struct {
	PID       int    // 0 before the process starts
	Start     string // the start time of PID, as the owner check reads it
	Container string // docker only
}

// Health gets two fields, added only (the relay ignores unknown fields).
type Health struct {
	// ... (M1, M2 のまま)
	LastRequest time.Time `json:"last_request,omitempty"` // the activity time of §3.2; zero: none since ready
	InFlight    int       `json:"in_flight"`
}
```

- idle の見張りは `Run` の中。外から見えるのは、`RunOptions` に新しい欄がないこと（`idle_timeout` は config から読む）と、idle の終わりの固定の行（§3.4）。
- `Activity()` は残す（意味は §3.2 に変わる）。

### 2.3 `internal/upstream`

```go
// Leftover is what a hub before this one recorded (state.MetaUpstream as
// values), and Key and Name are of the state directory.
type Leftover struct {
	Kind       config.Kind
	PID        int
	Start      string
	Container  string
	Key, Name  string
	DockerPath string   // resolved by the caller (procenv), docker only
	Env        []string // for docker
}

// StopLeftover stops what is left of l, with the limits of D37, and
// reports what it could not confirm gone (ErrLeftBehind), and what it
// left alone because it could not tell that it is ours (ErrNotOurs).
func StopLeftover(ctx context.Context, l Leftover, log *slog.Logger) error

// ProcessStart returns the start time of pid in the form of
// state.MetaProc.Start (the owner check's reading).
func ProcessStart(pid int) (string, error)
```

### 2.4 `internal/procenv`

```go
// CompletePath returns env with each of dirs that is not already an entry
// of PATH appended at its end, in order (D20). It never removes or moves
// an entry. A missing or empty PATH becomes the dirs. env is not changed.
func CompletePath(env []string, dirs []string) []string
```

### 2.5 `internal/cli` と `internal/ops`

- `internal/cli`: `ps`、`stop`、`logs`、`doctor` の引数の解釈（README §8 の形。`stop [<name>] [--root <dir>] [--all]`、`logs <name> [--root <dir>] [-f]`、`doctor [<name>]`、`ps` は引数なし）。`completeDirs`（unexported。既定は `/opt/homebrew/bin`、`/usr/local/bin`）。watchdog の時間（unexported。テストの役が縮める）。
- `internal/ops`: `PS`、`Stop`、`Logs`、`Doctor`。どれも `Env []string`（補った後）、`Stdout`、`Stderr` を受け取り、自分のプロセスの環境を読まない。
- 終了コード（運用コマンド。README §8 に足す）: 0 成功、1 使い方か前提の誤り（引数、state dir、config）、2 `stop` の待ちの時間切れ（hub がまだ動いている）、4 `stop` の後に残っているかもしれないものがある（D30 の 4 と同じ読み）。`ps`、`logs`、`doctor` は 0 と 1 だけ（`doctor` は、見つけた問題が1つでもあれば 1）。

## 3. idle での終了

### 3.1 前提

- README §6.3 と §11-5 の方針: 応答中のリクエストがなく、最後のリクエストから `idle_timeout` を超えたら、upstream を止めてから終わる。`Mcp-Session-Id` は数えない。本文を受け取っている途中も応答中に数える（D51）【読んだ: README §6.3】。
- relay は GET の SSE を張らない【読んだ: `m2-relay.md` §6.7】。そのため、応答中の数に長く残るのは、POST の応答の SSE（長い tool の呼び出し）だけ。relay が開いているだけで hub が idle にならない、ということはない。
- `Activity()` の `last` は、入口の確認を通った `/mcp` の要求が来た時刻。`inFlight` は入口から handler が戻るまで【読んだ: `internal/hub/server.go` の `forward` と `Activity`】。health は数えない。

### 3.2 「最後のリクエストの時刻」（R2）

- **来た時刻と終わった時刻の遅いほう**にする。`forward` の後始末（flight を外すところ、`s.mu` の中）で `s.last = max(s.last, now)` とする。
- 理由: 来た時刻のままだと、長い SSE（たとえば 2 時間）が閉じた直後に、`inFlight` が 0 で `last` が 2 時間前になり、すぐ idle と見なす（M1 §6.3）。終わった時刻で動かせば、最後の応答が終わってから `idle_timeout` を数える。利用者の感覚（「最後に使ってから 30 分」）とも合う。
- 要求がまだ1つも来ていない hub の基準は、ready の時刻（ready の後、要求が来ないまま `idle_timeout` で終わる）。
- 時刻は壁時計で比べる（`time.Now().Round(0)`。monotonic の読みを外す）。理由: macOS と Linux の monotonic な時計は、機械が眠っている間に進まない【推測。Go の `runtime.nanotime` が darwin で `mach_absolute_time` 系、Linux で `CLOCK_MONOTONIC` を使うという記憶による。このメモの作業では確かめていない（§15.3 の手順 3）】。monotonic で比べると、8 時間眠った後の hub が、起きた後もさらに `idle_timeout` まで token を持ち続ける。§7 の「`idle_timeout` で上限を設ける」に合うのは壁時計。引き換え: 時計が後ろに戻ると（NTP の直し）、その分だけ長く生きる。前に飛ぶと早く終わる（次の要求で起動し直すだけ）。

### 3.3 見張りと止め方（判断点 1）

- `Run` は ready の後、見張りの goroutine を1つ起こす。間隔は `min(idle_timeout / 4, 30s)`（下限 10ms）。毎回、壁時計の今と `last` を比べる。眠りから起きた後の最初の tick で、すぐ判定される【推測。Go の timer は眠っている間を数えないので、tick は起きてから来る。手順 3 で確かめる】。
- 判定と印を1つの鍵の中で行う（`Server` に unexported な `drainIfIdle(cutoff time.Time) bool` を足す。`s.mu` の中で、flight が 0 で `last` が `cutoff` 以前なら、`draining` を立てて true）。判定と印の間に要求が入る競合をなくすため。
- 印を立てた後の順番（**推奨: 判断点 1 = (a) socket を先に閉じる**）:
  1. INFO の固定の行（§3.4）をログに出す。
  2. `Shutdown`（2 秒）。listener を閉じ、socket のファイルが消え、idle の接続を閉じる。応答中は 0 なので、すぐ戻る。
  3. `Serve` の戻りを待つ（5 秒）。
  4. `Upstream.Stop`（D37 の上限）。
  5. 終了コード 0（判断点 2）。
- (a) の利点: 印を立てた後に来る新しい接続は、socket がないので dial が失敗し、relay の起動し直しの経路（`m2-relay.md` §8）に入る。relay は lock が空くのを待ち（起動の待ちの上限は exec 131 秒、docker 140 秒で、`StopBudget` の 28 秒、48 秒より長い【読んだ: `internal/relay/start.go` の `start`、`internal/cli/relay.go`】）、新しい hub を起動して、要求を1回だけ送り直す（D66。何も届いていないので送り直してよい）。利用者には、待ちと承認が見えるだけで、error にならない。
- M1 の止め方（signal のとき。`Drain` → `Stop` → `Shutdown`）との違い: signal のときは応答中の要求を待つために `Drain` を先にする。idle のときは応答中が 0 なので `Drain` は要らず、listener を先に閉じても失うものがない。
- どちらの順でも残る窓: 印を立てた瞬間に、使い回した keep-alive の接続にすでに書かれた要求は、`Shutdown` に閉じられる。1バイトも書けなかった要求は、relay の transport が自動の `GetBody` で新しい接続に送り直す（dial が失敗して起動し直しに入る）【読んだ: `m2-relay.md` §6.3】。書いた後に閉じられた要求は、その要求の失敗になる（M2 の B4 と同じ種類。まれ）。(b) の順では、この窓が `Stop` の間（最大 28 秒、48 秒）に広がり、その間の要求は 503 `shutting_down` を受ける。relay は `shutting_down` では送り直さず、起動し直しもしない【読んだ: `m2-relay.md` §7.1 の表】ので、host に error が返る。
- 印を立てた後に upstream が終わった、確認が失敗した、などは、止め方を変えない（すでに止めている）。終了コードは、後始末の失敗（4）だけが idle の 0 に勝つ（D30）。

### 3.4 idle の終わりの固定の行

- hub は、idle で止め始めるとき、`level=INFO` の固定の行 `msg="stopping the hub because it was idle"` を1行出す。値（時刻、`idle_timeout`）は別の欄にする（`idle_timeout=30m0s`）。upstream が決められるバイト列は入らない。
- 使い道: 人が `hub.log` で理由を読む。判断点 3 で (b) に決まれば、relay の口がこの行を読む（§3.6）。

### 3.5 本文の読みの期限（判断点 4）

- **推奨: 判断点 4 = (b) 本文の読みにだけ 60 秒の期限。** `readBody` の前に `http.ResponseController.SetReadDeadline(now + 60s)` を付け、読み終えたら外す（`time.Time{}`）。期限に当たったら、upstream を呼ばずに、D51 の「本文を読めなかったとき」と同じ 400（`X-Relay-Error: bad_request`）を書いてみて（書き込みにも短い期限を付ける。相手が読まなければ書けずに終わる）、接続を閉じる。WARN の固定の行 `msg="the request body was not received in time"` を出す（本文は出さない）。D51 の 400 と違うのは、相手が読んでいない場合があるので、応答が届くとは限らないこと。relay は本文をメモリから書き切るので、この期限に当たらない。当たれば、`bad_request` は送り直さない error として host に返る（`m2-relay.md` §7.1 の表）【読んだ】。
- `Drain` の締め切りとぶつからない順番: `Drain` は、止め始めたときに応答中の接続に締め切りを付ける【読んだ: `m1-hub.md` §11.2】。読みの期限を外すときに、`Drain` が付けた締め切りを上書きしないよう、`Drain` が始まっていれば外さない（`s.mu` の中で `draining` を見る）。細部は実装に任せる。
- 60 秒の根拠: relay は本文をメモリから一度に書く（上限 64 MiB。D51）。unix socket で 64 MiB を書くのは、遅い機械でも 1 秒に収まる見込み【推測】。60 秒はその 60 倍の余裕で、止まったクライアントが hub を idle にさせない時間を、`idle_timeout`（既定 30 分）に比べて十分短くする。
- 引き換え: 60 秒より遅く本文を送る正当なクライアントは断られる（MCP のクライアントは応答を待たずに送り切るので、起きない見込み。D51 の理由）。

### 3.6 relay から見た idle の終了（K1 と K1b）

- idle で hub が終わった後、relay は次の要求で hub を起動し直す（K1。M2 で入った）。承認がもう一度出る。
- **session を持つ upstream では、開いている relay は KindLost（終了コード 3）で終わる**（口の 2 番目。`m2-relay.md` §8、`internal/relay/relay.go` の `respawnGate`）【読んだ】。idle の終了のたびに、そのセッションは host で起動し直すことになる。M2 の決定（D64 の「session を持つ upstream では起動し直さずに終わる」）のまま。github-mcp-server は stateless なので当たらない（README §4.4）。
- **起動し直しを K1b の上限に数えるか（判断点 3）。** いまの relay は数える（最初の起動でなければ、理由を分けずに数える。`m2-relay.md` §8 は「idle の後は 10 分の窓に収まらないので、ふつうは当たらない」とした）。ただし `idle_timeout` は正の値なら何でもよく（README §5.2）、§7 の目的で短く（たとえば `"2m"`）した利用者は、10 分に 3 回の idle の終了で上限に当たり、開いているセッションが KindLost で終わる。
  - **推奨: 判断点 3 = (b) idle の終わりの行の後の起動し直しは数えない。** relay の口に、口 (iii) と同じ読み方で1段足す: `hub.log` の最後の ready の行より後に、§3.4 の固定の行があれば、記録（`respawns`）に書かず、上限も見ずに許す。口 (iii) の読み取り（最後の 64 KiB、切れた行は捨てる）を使い回し、1回の読みで両方の印を見る。
  - 口の中の順番は、1 最初の起動、2 session、3 口 (iii)、**3' idle の行（足す）**、4 上限、5 記録。session を持つ relay は、idle の行があっても 2 で KindLost（上の帰結は変わらない）。口 (iii) の行と idle の行が両方あれば、後に出たほうで決める（確認の失敗で止め始めた hub は idle の行を出さず、idle で止め始めた hub は口 (iii) の行を出さない（「hub が自分で止め始めた後の確認の失敗では出ない」。`m2-relay.md` の直し 2026-12-06）ので、ふつうは片方だけ）【推測。実装の PR で、両方の行が出ないことをテストで固定する】。
  - (b) の限り: idle で止め始めた後に upstream の後始末が固まって watchdog（§5.1）で終わった場合も、行は出ているので数えない（害は小さい）。`stop`（SIGTERM）の後の起動し直しは数える（判断点 3 の (c) で、signal の行も数えない案を示した）。

### 3.7 `idle_timeout` の下限

- 下限は置かない（README §5.2 の「正の値」のまま）。ready の直後に終わるほど短い値（数秒より短い）は、relay の最初の要求の前に hub が終わり、起動し直しを繰り返しうる（判断点 3 = (b) なら上限にも当たらない）。README §5.2 に「数分より短い値は勧めない」の注意を足す（§16）。
- テストは、この自由を使って、config に `"300ms"` などを書く（§11.2）。

## 4. kill -9 の後に残った upstream の掃除

### 4.1 何が残るか

- hub が kill -9 されると、lock は kernel が放し、socket のファイルは残る（次の relay が stale として消す。M2）【読んだ: README §6.2】。
- **exec:** 子は `Setsid` で自分の session と group を持ち（pgid = sid = 子の pid）、親が死んでも残る（親は pid 1 になる）【読んだ: `m2-owner-check.md` §7.3、§11.3 の改訂の実測】。port を持ち、token をメモリに持ったまま。stdout と stderr の pipe の読み手（hub）がいないので、書いた時点で SIGPIPE か EPIPE を受ける【推測】。github-mcp-server が、書けないときに終わるかは分からない（§15.3 の手順 1）。
- **docker:** `docker run` の CLI は hub の session の中の自分の group にいて（`Setpgid`）、hub の死では signal を受けない【読んだ: `internal/upstream/docker.go`】。コンテナは CLI と別に動き続け、port を公開したまま残る（M1 §6.3）。CLI は出力を書いた時点で SIGPIPE を受けて死にうるが、コンテナは `--rm` でも止まらない【推測。§15.3 の手順 1】。
- M2 までは、これを誰も消さない。

### 4.2 記録（`meta.json`。判断点 5）

- 手がかりは、hub が state dir に書く `meta.json`（§2.1）。ログ（`hub.log`）は使わない。理由: プロセスに signal を送る根拠には、hub だけが書くファイルを使う。`hub.log` の upstream の出力は slog の欄に引用されるので行を偽れない【読んだ: `internal/hub/run.go` の `logLines`】が、Go の runtime の出力（panic）などの形のない行も入り、切り詰め（§7）で消えうる。
- **書く者:** relay が起動した hub（`--lock-fd` と `--state-dir` があるとき）の cli の入口。手で起動した hub は書かない（掃除の対象にもならない。前景で動き、D43 で端末を閉じれば止まる）。
- **state dir の知り方（推奨: 判断点 5 = (b)）:** relay が新しい内部の引数 `--state-dir <path>` を渡す。hub は、`--lock-fd` の file と `<path>/hub.lock` が同じもの（`fstat` と `stat` の dev と inode）であることを確かめ、違えば何も起動せずに終了コード 1。`--state-dir` は `--lock-fd` と組でだけ受ける。
- **書く時と中身:**
  1. hub の入口が lock を確かめた直後、掃除（§4.3）の前に、前の記録を読む。
  2. 掃除が済んだら、新しい記録を書く: `root`（hub の cwd。relay は hub を repo root で起動する【読んだ: `internal/relay/start.go` の `spawn` の `cmd.Dir`】）、`name`、`kind`、`config`、`hub`（自分の pid と開始時刻）、`started`。`upstream` はなし。ここまでは secret の解決の前。
  3. docker: `docker run` の前に `upstream.container`（D50 の名前）を書く。exec: 子が起動した直後に `upstream.process`（pid と開始時刻）を書く。docker の CLI の pid と開始時刻も、起動の直後に足す。どれも `RunOptions.OnUpstream` から。
  4. `Upstream.Stop` が「何も残っていない」と確かめたら、`upstream` を外す（`OnUpstream(nil)`）。
  5. hub が終わっても `meta.json` は消さない（`ps`、`logs`、引数なしの `stop` が、止まった hub の repo と server を知るため）。
- **書けなかったとき:** 1〜2 は終了コード 1（何も起動していない。secret の前）。3 は、upstream を起動する前なら 1、起動した後なら upstream を止めて 2（起動の失敗）。4 は WARN を出すだけで、終了コードを変えない（記録が「残っているかもしれない」と言い続けるだけで、次の掃除が「もういない」と確かめて外す。§4.4）。
- 書き方は `writeFileAtomic`（M2 の `respawns` と同じ。0600）【読んだ: `internal/state/state.go`】。

### 4.3 担い手と時期（判断点 6）

- **推奨: 判断点 6 = (a) 新しい hub が起動のとき（secret の解決の前）に掃除し、`stop` も掃除する。**
  - hub: §4.2 の 1 の後。lock を持っているので、ほかに同じ state dir を触る者はいない。`docker` の解決（PATH の補完の後）と、D37 の上限を使える。ログは `hub.log` に出る。
  - `stop`: lock が取れた（hub がいない）とき、または hub が止まって lock が空いた後に、記録に `upstream` が残っていれば掃除する（hub が後始末に失敗した（4）、watchdog で終わった（§5.1）、kill -9 された）。
  - relay は掃除しない（relay は upstream の package を使わず、`docker` を探さない。いまの境界のまま）。
- **完了条件との関係:** kill -9 の後の次の relay は、stale な socket を消して hub を起動し（M2）、その hub が secret の前に残りを消す（M3）。これで「次の relay が復旧し、残った upstream も消える」。
- **掃除に失敗したら:** hub は何も起動せずに終了コード 1 で終わる（ログに、残っているものの pid かコンテナ名と、`mcp-repo-relay stop` で試し直せることを出す）。理由: 残りは token を持ったまま動いている。黙って新しい upstream を起動すると、token を持つプロセスが2つになり、利用者は気づかない（fail-loud）。1 は「何も起動していない」の意味のままで使える（D30 の番号の意味を変えない）。
- **時間:** 掃除の上限は D37 のまま（exec `StopGrace` + 10 秒、docker `StopGrace` + 30 秒）。relay の起動の待ち（`StartBudget`。README §6.2 の式）に、この分を足す（exec 15 秒、docker 35 秒。§16）。残りがないときは、記録を読むだけで済む。

### 4.4 止め方と、間違って止めないための確かめ

**exec**（`upstream.StopLeftover`）:

1. 記録の pid の開始時刻を読む（`ProcessStart`）。プロセスがなければ「もういない」。開始時刻が記録と違えば、pid が使い回された（記録のプロセスはもう終わった）として「もういない」。どちらも signal を送らない。
2. 開始時刻が同じなら、記録のプロセス（hub が `Setsid` で起動した子）。pgid が pid と同じことを確かめ、group（`-pid`）に SIGTERM、`StopGrace` の間待ち、残れば SIGKILL、`CleanupMargin` の間待つ（hub の `Stop` と同じ形）。pgid が違えば（子が自分で group を変えた）、その pid にだけ送る。
3. 待っても残れば `ErrLeftBehind`。
- 送らない場合: pid が 1 以下、記録の形が壊れている（数でない、など）。uid は見ない（他人のプロセスには kill が EPERM で失敗し、それも「止められなかった」になる）。
- **group の残り:** 子（group の頭）がもういないのに、同じ group の孫が残る場合は、確かめる手段（group の全員の uid と開始時刻）がないので、signal を送らない。限りとして書く（§4.6）。

**docker**（同じ関数の docker の枝）:

1. `docker ps -a --filter name=^<container>$ --filter label=mcp-repo-relay.key=<key> --format {{.Names}}` で、記録の名前で、かつ key の label が同じコンテナがあるかを見る。なければ「もういない」。
2. あれば、`docker stop -t <StopGrace> <name>`、`docker rm -f <name>`、1 でもう一度確かめる（D37 の全体の期限と、最後の確認の取り置き 10 秒）。
3. CLI のプロセスが記録にあり、開始時刻が同じなら、SIGTERM（exec の 2 と同じ待ち）。
- label の確かめは、乱数の名前の重なり（2^-32。D50）と、記録のファイルが壊れた場合への備え。

### 4.5 label だけで見つかるコンテナ（判断点 7）

- **推奨: 判断点 7 = (a) 消すのは記録にある名前のコンテナだけ。** key の label だけで探して消すことはしない。
- 理由: 同じ key のコンテナが、別の state dir の hub のものでありうる（`XDG_STATE_HOME` の違う2つの環境。D75 の理由と同じ）。`--key` を付けて手で起動した hub のコンテナも、同じ key の label を持つ【読んだ: `internal/hub/run_docker.go` の `containerLabels`】。どちらも生きている hub のもので、lock では見分けられない（lock は state dir ごと、手の hub は lock を持たない）。
- 記録にないもの（M3 より前の hub が残したもの、記録の前に kill -9 されたもの）は、`doctor` が `docker ps --filter label=mcp-repo-relay.key=<key>` で見つけ、記録にない名前を出す（消さない）。案内の文は「別の state dir の hub か、手で起動した hub のものでありうる。その key の hub がどこにも動いていないことを確かめてから `docker rm -f <name>` で消す」にする（上の理由で、利用者にしか見分けられない）。M2 の起動の失敗の案内（`m2-relay.md` §5.7）と同じ種類。

### 4.6 限り

- exec の子が起動してから、記録を書くまでの間に kill -9 されると、その子は記録に残らない（時間は短い【推測】）。docker は、名前を `docker run` の前に書くので当たらない（CLI のプロセスだけが漏れうる。コンテナを消せば CLI も終わる【推測】）。
- 子がもういないのに残った孫（§4.4）。
- M3 より前の hub が残したもの（記録がない）。docker は `doctor` の案内で見つかる。exec は見つける手段がない。
- 記録を書く hub の `--state-dir` と lock が食い違う場合は起動しないので、他人の state dir の記録を書くことはない。
- 同じ利用者が、記録の `pid` と同じ開始時刻を持つ別のプロセスを作ることはできない（pid と開始時刻の組は、OS の上で一意）【推測。開始時刻の細かさ（Linux は clock tick、macOS はマイクロ秒）の中で同じ pid が2回使われることはない、という読み】。

## 5. 停止の強制（watchdog）と SIGHUP

### 5.1 watchdog（判断点 8）

- **推奨: 判断点 8 = (a) 止め始めてから `StopBudget(kind)` + 5 秒たっても終わらなければ、何も書かずに終了コード 4 で終わる。**
- 始める時: 最初の停止の signal を受けたとき（cli の `stopOnSignals`。`ctx` を取り消す直前）と、hub が自分で止め始めたとき（`RunOptions.OnStopping`）。どちらも1回だけ（先に来たほう）。signal が config を読む前に来て kind が分からなければ、docker の上限（大きいほう）を使う。
- 時間切れのとき: `os.Exit(4)`。ログも stderr も書かない（詰まった stderr への書き込みで止まらないため。M1 §8）。`meta.json` の `upstream` は残ったままなので、次の hub か `stop` が掃除する（§4.3）。socket は残り、次の relay が stale として消す。
- 前景の hub（stderr が詰まる場合。M1 §8）も、relay が起動した hub も同じ。
- 5 秒の根拠: `StopBudget` は各手順の上限の和で、それぞれの上限に当たって次に進むまでの遅れ（goroutine の切り替え、ログの書き込み）を吸収する余裕。relay は `StopBudget` + 2 秒（`stopBudgetMargin`）を使う【読んだ: `internal/cli/relay.go`】。watchdog はそれより遅く（+5 秒）、`stop` はさらに遅く（+10 秒）する。`stop` は watchdog の後まで待つので、watchdog で終わった hub も「止まった」と見て、残りを掃除できる。どの待つ側も SIGKILL を送らない。
- D44（2回目以降の signal は無視）は変えない。watchdog があるので、待つ側が SIGKILL を使わずに、上限 + 5 秒で必ず終わりが来る。
- **`stop` が時間切れになったとき**（判断点 8 の後半）: SIGKILL は送らない。終了コード 2 で、「hub がまだ止まっていない。`ps` で見る」と出す。理由: watchdog が `StopBudget` + 5 秒で hub を終わらせるので、`stop` の待ち（+10 秒）を過ぎても動いている hub は、watchdog も効かない異常（kernel の中で止まっている、など）で、SIGKILL でも終わらないか、upstream を残すだけ。

### 5.2 切り離した hub の SIGHUP（判断点 9）

- **推奨: 判断点 9 = (a) D43 のまま（SIGHUP でも後始末をして止まる）。**
- relay が起動した hub は `Setsid` で制御端末を持たない【読んだ: `internal/relay/start.go` の `spawn`】ので、端末から SIGHUP は来ない。来るのは、誰かが `kill -HUP` を送ったときだけで、その意図は「止める」と読むのが自然（ほかの意味（ログを開き直す）は、§7 の世代交代の形では要らない）。

## 6. 運用コマンド

### 6.1 共通

- 環境: `procenv.CompletePath(os.Environ(), completeDirs)`（§8）を1回作り、それだけを使う。
- 「今いる repo」: relay と同じ（`--root`、なければ `git rev-parse --show-toplevel`。補完と掃除の後の PATH で `git` を探す）。
- 対象の state dir: `state.Home(env)` の下を `state.List` で並べ、`meta.json` の `root` と `name` で選ぶ。`meta.json` のない state dir（M3 より前の hub だけが使ったもの）は、今の config から計算した key と一致するときだけ対象にする。**state dir を作らない**（`state.Open` でなく `state.Lookup`）。
- 生死: `TryLock`。取れれば、その場で放し、hub はいない。取れなければ、hub か、起動の途中の relay が持っている。lock のエラーは、取り合いと区別して error にする（README §12 の M3）。`ps` が lock を一瞬持つ間に relay が来ると、その relay は「待っている」の行を1回出して、次の問い合わせで進む【読んだ: `internal/relay/start.go` の `start`】。害はない。
- どのコマンドも `hub.lock` を消さない。

### 6.2 `ps`

- 入力: 引数なし（README §8）。全部の state dir を見る。
- 出力（stdout。1行に1つの state dir。欄は空白で揃える）: `KEY`、`REPO`、`SERVER`、`STATE`、`STARTED`、`LAST REQUEST`、`UPSTREAM`。
  - `STATE`: `running`（lock が持たれ、health が `ok`）、`stopping`（health が 503 `stopping`、`upstream_exited`）、`starting`（lock が持たれ、health が答えない）、`stopped`（lock が取れ、記録に `upstream` がない）、`left`（lock が取れ、記録に `upstream` がある。`stop` で消せる）、`unknown`（`meta.json` がない）。
  - `LAST REQUEST`: health の `last_request`（§2.2）。`running` のときだけ。
  - `UPSTREAM`: `exec pid=<pid>` か `docker <container>`。記録から。
  - health の `pid` が記録の hub の pid と違えば、`STATE` に `?` を付ける（記録の後に手で何かした、など）。
- 終了コード: 0。state home が読めないなどは 1。
- `ps` は何も消さず、signal も送らない。

### 6.3 `stop`

- 入力: `stop`（今いる repo の全部の hub）、`stop <name>`（今いる repo のその server。config を編集して key が変わった古い hub も、`meta.json` の `root` と `name` で含まれる）、`--root <dir>`、`--all`（全部の state dir）。
- 手順（state dir ごと。複数は並べて行う）:
  1. `TryLock`。取れれば、記録に `upstream` があれば掃除（§4.4）して放す。なければ「動いていない」。
  2. 取れなければ、socket（記録の `socket-path` か `hub.sock`）に health を聞く（1 秒）。答えなければ、200ms ごとに 5 秒まで聞き直す（relay が起動の途中なら、ready になる）。それでも答えなければ「起動の途中か、答えない hub」として、その state dir は終了コード 2 の扱い。
  3. health の `key` がその state dir の key と同じことを確かめる。`meta.json` があれば、health の `pid` が記録の hub の pid と同じで、その開始時刻も記録と同じことも確かめる。違えば signal を送らず、終了コード 1 の扱い（「記録と違う hub が答えた」）。`meta.json` がない（M3 より前の版の hub。M2-20 の版の食い違いの場合）ときは、lock が持たれていて、いま health に同じ key で答えた、ということを根拠に、その `pid` に送る（M2 のテストの後片づけと同じ根拠。`m2-relay.md` §12.2）。この場合、止まった後の掃除はできない（記録がない）ので、「残りは分からない。`doctor` で見る」と出し、終了コードは 4 にする（残っているかもしれない）。
  4. その pid に SIGTERM。lock が取れるまで、200ms ごとに `StopBudget(kind)` + 10 秒まで試す（R9。watchdog の +5 秒の外）。
  5. 取れたら、記録に `upstream` が残っていれば掃除する（§4.3）。
  6. 時間切れなら、SIGKILL を送らず終了コード 2（§5.1）。
- 出力: state dir ごとに1行（stderr。`stopped "<name>" (<repo>)` など、固定の形）。
- 終了コード（§2.5）: 全部が止まり、残りもなければ 0。待ちの時間切れか、答えない hub があれば 2。残っているかもしれないものがあれば 4（4 が 2 に勝つ）。引数の誤り、state dir や記録が読めないものは 1。
- `stop` の後も、host の relay は次の要求で hub を起動し直す（K1。承認が出る）。`stop` は「いまの token を捨てる」ためのもので、次の利用を止めない（README §7 の表）。起動し直しを K1b に数えるかは判断点 3 の (c)。
- 版の食い違い（M2-20）: Homebrew で更新した後は `stop --all` で古い hub を止める、という案内は M5 の配布の文書に書く。

### 6.4 `logs`

- 入力: `logs <name> [--root <dir>] [-f]`。
- 対象: §6.1 で選んだ state dir のうち、lock が持たれているもの（いま動いている hub）。なければ `meta.json` の `started` が最も新しいもの。
- 出力（推奨: 判断点 11 = (a)）: `hub.log` の中身を、そのまま stdout に書く。upstream の出力の行も含む。`hub.log.1` があれば、stderr にそのパスを1行出す（中身は出さない）。
- `-f`: 書いた後、200ms ごとに大きさを見て、増えた分を書く。`hub.log` が置き換わったら（inode が変わったら。§7）、新しいほうを開き直す。SIGINT、SIGTERM で終了コード 0。
- 読みは `state.OpenRegular`（§9.2）。
- 終了コード: 0。対象がない、読めないは 1。

### 6.5 消すもの

- M3 のどのコマンドも、`hub.lock` と state dir を消さない。README §12 の M3 は「state dir ごと消すのは、lock が取れたときだけ」と条件を決めているが、M3 には消す場面を作らない（残った state dir は小さく、消すと `ps` から止まった hub の記録が消える）。消すコマンドが要るとなったら、その条件で足す（§15.4）。
- `respawns`: いまの案内（relay の stderr の「数え直すには消す」）のまま。消すコマンドは作らない。

### 6.6 `doctor`（判断点 12）

- **推奨: 判断点 12 = (a) 静的な確かめだけ。** `op` を実行せず、secret を解決せず、upstream を起動しない。
- 入力: `doctor`（今いる repo の `.config/mcp-repo-relay/` の全部の server）、`doctor <name>`（その server）。
- 確かめること（1つにつき1行。`ok`、`warn`、`error` と固定の文）:
  1. `git`、`op`、`docker` が補った PATH で見つかるか（`procenv.LookPath`。**実行しない**。`docker` は docker の server があるときだけ要る）。
  2. config: 読めるか、構文と値（`config.Parse` の error の行。値を含まない【読んだ: `internal/cli/relay.go` のコメント「without a value of the definition」】）、server 名が使えるか（`state.ValidName`）、`.config/mcp-repo-relay/` に予約名（`state.Reserved`）の `.toml` があれば warn（`m2-relay.md` §3.5）。
  3. exec: `command` が見つかるか、持ち主の確認が使える OS か（`upstream.CheckOwnerSupport`）。
  4. docker: image があるか（`docker image inspect`。hub の起動の手順 4 と同じ。pull しない）。
  5. state dir: state home と state dir の持ち主と mode（`state.Open` と同じ確かめを、作らずに）。`hub.sock` が socket の長さの上限に収まるか（収まらなければ、代わりの置き場所を使う、と warn）。
  6. 残り: 記録に `upstream` があり lock が取れる → warn（`stop` で消せる）。docker の server で、key の label のコンテナのうち記録にない名前 → warn（生きている別の hub のものでありうること、確かめてから `docker rm -f <name>` で消せること。§4.5 の文）。
- 出力: stdout。`[inject.*]` の値、`args`、`env:` の名前、secret の参照を出さない（§10）。
- 終了コード: error が1つもなければ 0（warn は 0）、あれば 1。
- 何も消さず、lock は `TryLock` で一瞬だけ持つ。

## 7. `hub.log` の大きさ（判断点 10）

- **推奨: 判断点 10 = (a) relay が hub を起動する直前（lock の中、口の後）に、`hub.log` が 10 MiB を超えていれば `hub.log.1` に名前を変える（前の `.1` は上書き）。** hub が書いている間には変えない（hub が動いていれば、relay は起動しない）。
- 口の読み（`m2-relay.md` §8 の口 (iii) と §3.6 の idle の行）との関係: 名前を変えるのは口の後なので、その起動の口は前のファイルを読む。次の口のために、口の読みを「`hub.log` の最後の 64 KiB に ready の行がなければ、`hub.log.1` の最後の 64 KiB を、その前に続くものとして読む」に広げる。これで、最初の起動（口を通らない）で名前が変わり、その hub が ready の前に失敗した場合も、前の hub の印が次の口に見える。
- 起動の失敗のときに relay が `hub.log` から写す範囲（`logOffset` から）は、名前を変えた後に開いたファイルの大きさから数えるので、変わらない【読んだ: `internal/relay/start.go` の `spawn`】。
- 10 MiB と 1 世代の根拠: key ごとの上限は約 20 MiB に、1つの hub の寿命の間に増えた分を足したもの。M2 の口と起動の失敗の写しは、最後の 64 KiB しか読まないので足りる。数字は目安で、M4 で本物の upstream の出力の量を見て直す（§15.3）。
- 限り: 1つの hub の寿命の間は大きさに上限がない（出力の多い upstream が長く動くと増える）。

## 8. PATH の補完（D20）

### 8.1 形

- `procenv.CompletePath(env, dirs)`（§2.4）を足す。PATH の要素を足すだけで、除かない（除くのは `CleanPath`。D29）。
- **適用する場所:** cli の入口で、自分が使い、子に渡す環境を1回組み立てる。relay（`relayMain` の `env := os.Environ()` の所）、hub（`runHub` の `RunOptions.Env`）、運用コマンド。**自分のプロセスの環境（`os.Setenv`）は書き換えない。** relay は補った環境を hub に渡すので、hub の補完は何も足さない（重ならない）。
- 理由: いまのコードは、子の解決も子への受け渡しも、明示の環境で行う（D29、M1 §2.1）ので、明示の環境を組み立てれば、自分のプロセスの PATH を補ったのと同じ効き目になる。プロセスの環境を書き換えると、同じテスト用バイナリの中で並ぶテストにもれる。
- hub は、補ったフォルダの名前をログに1行出す（固定のフォルダ名なので secret でない。`CleanPath` の行と並ぶ）。

### 8.2 帰結

- relay の `git` の解決も補った PATH になる（M2-7）。末尾に足すので、狭い PATH にも `/usr/bin/git` があれば、そちらが先（D20 の引き換えのまま）。
- `PATH=`（空）や PATH がない環境は、補うフォルダだけの PATH になる（M1-11）。cwd を探さなくなる。

### 8.3 テストの差し替えの口

- 補うフォルダは `internal/cli` の unexported な変数 `completeDirs`（既定は `/opt/homebrew/bin`、`/usr/local/bin`）。`internal/cli` の `TestMain` が、どの役でも最初に空にする（この Mac の `/opt/homebrew/bin` の本物の `op` に届かないため。D20 の理由）。補完そのものを確かめるテストは、`t.TempDir()` の下のフォルダを入れた子の役で行い、`opmock.RequireFirstInPath` には補った後の PATH を渡す（CLAUDE.md の決まり）。
- `procenv.CompletePath` は、渡された引数だけを読む純粋な関数なので、表のテストで確かめる。
- `internal/ops` は `Env` を受け取るだけで、補わない（補うのは cli）。

## 9. M2 から来た見直しの候補

### 9.1 扱わないもの（理由）

| # | 候補 | 扱い | 理由 |
|---|---|---|---|
| M2-9 | 起動の失敗のとき、reader の先読みの1行に error が返らない | 扱わない | host は `initialize` の答えを待ってから次を送るので、起動の途中に2行目を先読みしているのは、`initialize` の前に通知を送る host だけ【推測】。その行は host に答えのない通知で、失う害が小さい。直すと reader と起動の経路の取り決めが増える |
| M2-10 | 4xx の batch に別の POST の `id` が混ざると、2回答える | 扱わない | 直すには、POST をまたいで `id` を覚える必要があり、本文を解釈しない（README §15）の外に出る。MCP の host は batch を送らない（2025-06-18 以降の版で batch は外された）【推測。仕様の版の記憶による】 |
| M2-11、M2-12 | 大きな config の引き渡しの途中、入口が戻った後の signal | 扱わない | M2 でも未割り当て。M3 の idle と掃除で起きやすくならない。kill -9 と同じ形で残ったものは、M3 の掃除が受ける |
| M2-13 | host が stdout を読まない間に signal が来ると `DELETE` が送られない | 扱わない | `DELETE` が要るのは session を持つ upstream だけで、github-mcp-server は stateless。直すと `proxy.go` の `(*loop).stop` の順番を変える（M2 の Q5a の確定した形に触れる）。session を持つ upstream の側は、hub の idle の終了で、いずれ upstream ごと止まる |
| M2-15 | 記録が1行多い、D8、host の起動し直しを数えない | 扱わない | M2 の分かっている限りのまま。M3 の変更（判断点 3）で悪くならない |
| M2-18 | ready の直後に終わった hub が起動の失敗に扱われる | 扱わない | 起動の失敗に倒れる（`start-failed` を書き、待っていた relay も終わる）のは安全な側。idle での終了は ready の後 `idle_timeout` まで起きないので、§3.7 の極端な値のときだけ |
| M2-19 | dial の確認と upstream の自分の終了が重なる | 受け入れたまま | M3 の設計はこの重なりに触れない。オーケストレーターの判断（2026-12-06）のまま |

### 9.2 state dir の中のファイルの読み取り（M2-16。扱う）

- `state.OpenRegular`（§2.1）を足し、state dir の中のファイルを開く全部の所で使う: `internal/state` の `readSmallFile`（`start-failed`、`respawns`、`socket-path`）、`internal/relay/start.go` の `hubLogLines`（`hubLogEnd` は `os.Stat` だけで開かない）、`internal/relay/relay.go` の `stoppedNotVerified`、M3 で足す `ReadMeta`、`logs`。`state.ReadConfig` は、すでに同じことをしている（`O_RDONLY|syscall.O_NONBLOCK`）【読んだ: `internal/state/state.go`】。
- `hub.log` を書く側（relay の `spawn` の `O_WRONLY|O_APPEND|O_CREATE`）も、FIFO だと読み手が来るまで open で止まるので、`O_NONBLOCK` を足して開き、通常のファイルでなければ断ってから、`O_NONBLOCK` を外す（hub が書く fd になるため）【推測。FIFO の書き手の open が読み手なしで止まるのは POSIX の決まり。`O_NONBLOCK` では `ENXIO` で失敗する】。
- state dir は 0700 で利用者のものなので、FIFO を置けるのは利用者自身だけ。害は「固まる」だけで、直すのは安く、M3 で記録のファイルが増えるので、ここでそろえる。

### 9.3 `respawns` のパスの関数（M2-17。扱う）

- `(*state.Dir).RespawnsPath()` を足し、relay の口の文（`internal/relay/relay.go` の `respawnsName` の定数）をそれに替える。`internal/state/respawns.go` の定数と、relay の定数の2重を1つにする。

## 10. secret と安全

### 10.1 他人のものに signal を送らない、消さない

- signal を送るのは、次のどちらかのときだけ:
  - 自分が lock を取った state dir の記録（`meta.json`）の upstream で、pid と開始時刻が記録と同じとき（§4.4）。
  - `stop` が、lock が持たれている state dir の health の `pid` に送るときで、health の `key` がその state dir の key と同じで、`meta.json` があればその pid と開始時刻が記録の hub と同じとき（§6.3。記録のない古い版の hub は、lock と、いま答えた health の key だけが根拠になる）。
- 消すコンテナは、記録の名前で、key の label が同じものだけ（§4.4、§4.5）。
- `ps`、`logs`、`doctor` は signal を送らず、何も消さない（`doctor` の docker の確かめは `docker ps` と `docker image inspect` だけ）。
- 記録の中身は、使う前に形を確かめる（pid は 2 以上、コンテナ名は `mcp-repo-relay-<name>-<8 桁の16進>` で `<name>` が記録の `name`、など）。state dir は 0700 で利用者のものなので、記録を書き換えられるのは利用者だけだが、壊れたファイルで他のものに当たらないため。

### 10.2 出してよいもの、いけないもの

- hub と運用コマンドが自分で書くもの（ログ、error、表）に、README §7 と CLAUDE.md の決まりのとおり、`[inject.*]` の値、`args`、`env:` の名前、upstream が決められるバイト列を入れない。外の package（`docker` の出力、`os` の error）は、固定の分類と型の名前だけ（D34）。
- `meta.json` には secret も上の値も入らない（§2.1）。`ps` はその中身だけを出す。
- `docker ps` の出力は、§10.1 の形に合う名前だけを使い、出力そのものは出さない（合わない行は「読めない行があった」の数だけ）。
- `logs` は `hub.log` をそのまま出す。`hub.log` の upstream の出力の行は、hub が解決した secret だけを伏せたもの（README §6.2 の手順 6 で relay が写さない行）で、upstream が自分で得た情報（API の答えの断片など）を含みうる。これを出すかが判断点 11。
- `doctor` は、見つけた実行ファイルのパスと、config のパスと server 名と image 名だけを出す。
- relay が作る error の形（D71）は変えない。

## 11. テスト

### 11.1 完了条件のテスト

どちらも `internal/cli` のプロセスのテスト（M2 と同じく、テスト用バイナリの役で relay と hub を動かす）。exec（`fakeupstream`）と docker（`fakedocker`）の両方で行う。

- **T-idle（R13）:** config に `idle_timeout = "500ms"`。relay の役に `initialize` と `ping` を送り、答えを受ける。その後、待つだけにして、lock が取れるまで（上限 `StopBudget(kind)` + 5 秒）待つ。確かめること: `hub.log` に §3.4 の固定の行がある、hub の終了コードが 0（判断点 2。relay が起動した hub の終わり方は、relay の役の記録で見る）、`meta.json` の `upstream` がない、記録の upstream の pid がもういない（`ProcessStart` が失敗するか、開始時刻が違う）か、偽の Docker の state にコンテナがない、socket がない。続けて同じ relay にもう一度 `ping` を送り、答えが返る（起動し直し）。判断点 3 = (b) なら `respawns` に記録がない。
- **T-kill9（R14）:** relay の役で hub を起動し、`meta.json` から hub と upstream の pid を読む。lock が持たれていることを確かめてから、hub の pid に SIGKILL。**upstream が生きていることを確かめる**（前提。死んでいたら、偽物の作りの誤りとしてテストを失敗にする。黙って通さない）。relay にもう一度 `ping` を送り、答えが返る。確かめること: 前の upstream がもういない（exec）、偽の Docker の呼び出しの記録に、記録の名前での `ps`、`stop`、`rm -f` がある（docker）、新しい `meta.json` の upstream が新しいもの。

### 11.2 時間に頼らない書き方

- idle は config の値を小さくする（§3.7）。待ちは「lock が取れる」「ファイルが現れる」などの出来事を、上限つきで見張る形にし、`time.Sleep` の後の確かめを合否にしない。上限は `StopBudget` などの式から作る（M2 のテストの決まりのまま）。
- hub の単体のテスト: 見張りの時計と tick を `runHooks` に足して差し替える（`now func() time.Time`、`tick <-chan time.Time`）。`drainIfIdle` は `cutoff` を渡して直接確かめる（応答中が 1 のとき false、`last` が後のとき false、印の後の新しい要求が 503 になる）。`last` が終わった時刻で動くこと（長い SSE を偽 upstream で作り、閉じた直後の `Activity()`）。
- 本文の読みの期限: unexported な変数（`bodyReadTimeout`）をテストが縮め、本文の途中で止まるクライアントで、接続が閉じられ、upstream が呼ばれないことを見る。
- watchdog: cli の unexported な時間をテストの役が縮める。stderr を、読み手はいるが読まない pipe にして詰まらせた hub の役（M1 §8 の再現の形）に SIGTERM を送り、終了コード 4 で、その時間の中で終わることを見る。
- `stop`: hub を relay の役で起動し、`ops.Stop` の役を子として動かす（`XDG_STATE_HOME` を `t.TempDir()` の下にした `Env`）。SIGTERM の前の確かめ（記録と違う pid には送らない）は、記録の開始時刻を書き換えて確かめる。
- 間違って止めないことのテスト: (1) 記録の pid が、テストが起動した無関係の子（開始時刻が違う）を指すとき、`StopLeftover` は signal を送らず、子は生きている。(2) 記録の名前のコンテナの key の label が違うとき、消さない。(3) `ps`、`logs`、`doctor` の後に、何も消えていない。

### 11.3 テスト用の代役に足すもの

- `fakedocker`: `ps -a --filter name=^<name>$ --filter label=<k>=<v> --format {{.Names}}`（filter は名前と label の完全一致だけ）。`run` の label を state に記録する。**hub が kill -9 されても「コンテナ」が残る形**（環境変数で選ぶ。`docker run` のプロセスが SIGPIPE を無視し、stdout が閉じても終わらない。`docker stop` と `rm -f` で終わる）。いまの偽物は「CLI が死んでもコンテナが残る」を再現せず、リクエストごとに stderr に書くので、hub が死んだ後に書けば SIGPIPE で終わりうる【読んだ: `docs/test-doubles.md` §6.2、§6.5】【推測: SIGPIPE で終わること】ので、T-kill9 の docker の分に要る。
- `fakeupstream`: stdout と stderr が閉じても終わらないこと（いまの作りで起動の後に書かなければ、そのまま残る【推測】。残らなければ、SIGPIPE を無視するフラグを足す）。
- `docs/test-doubles.md` に、足した使い方を書く（§6 と §2）。
- 偽の `git`: `ps` 以外の運用コマンドは、今いる repo を決めるために `git` を実行する（`--root` がなければ）。そのテストは、relay のテストと同じく、`fakegit.RequireFirstInPath` に、補った後の PATH を渡してから実行する（CLAUDE.md、`docs/test-doubles.md` §7）。`doctor` の「`git` が見つかるか」の確かめ（探すだけ）も、テストでは偽物を見つけさせる。
- op のモックは変えない。掃除は secret の前なので、`op` を呼ばない。T-idle と T-kill9 の起動し直しは `op` を呼ぶので、M2 と同じく `opmock.RequireFirstInPath` に補った後の PATH を渡す。

### 11.4 macOS

- `ProcessStart` の macOS の枝（持ち主の確認の `readStamp` の使い回し）、`StopLeftover`、watchdog、idle の見張り、`stop` は、`scripts/test-darwin.sh` で確かめる。プロセスと signal を扱う PR（§12 の P3、P4、P5、P7）は `--race` も付ける（CLAUDE.md）。
- socket は M2 と同じく `t.TempDir()` の下の 0700 のフォルダ。

## 12. 実装の PR の分け方

### 12.1 PR の表

| PR | ブランチ | 触るファイル | 依存 | 波 | 完了条件 |
|---|---|---|---|---|---|
| P1 | `m3-path` | `internal/procenv`（`CompletePath`）、`internal/cli/relay.go` と `hub.go`（入口で補う）、`internal/cli/main_test.go`（`completeDirs` を空に） | なし | 1 | 表のテスト。cli のテストの全部が、補うフォルダなしで通る。補完のテストは子の役で |
| P2 | `m3-state` | `internal/state`（`Meta`、`ReadMeta`、`WriteMeta`、`OpenRegular`、`RespawnsPath`、`RotateLog`、`List`、`Lookup`）、`internal/relay/relay.go` と `start.go`（読む所を `OpenRegular` と `RespawnsPath` に、`hub.log` の open） | なし | 1 | 単体のテスト（FIFO で止まらない、を含む）。`test-darwin.sh` の state と relay |
| P3 | `m3-hub-idle` | `internal/hub`（見張り、`drainIfIdle`、`last`、idle の止め方、固定の行、本文の読みの期限、health の欄、`OnUpstream` と `OnStopping` を呼ぶ所） | なし | 1 | §11.2 の hub の単体。idle の終了コード 0。`--race` |
| P4 | `m3-leftover` | `internal/upstream`（`StopLeftover`、`ProcessStart`）、`internal/testutil/fakedocker`、`fakeupstream`（要れば）、`docs/test-doubles.md` | なし | 1 | 間違って止めないテスト（§11.2 の (1)(2)）。`--race` |
| P5 | `m3-hub-records` | `internal/cli/hub.go`（`--state-dir`、lock の照合、`meta.json`、起動のときの掃除、watchdog）、`internal/relay/start.go`（`--state-dir` を渡す）、`internal/hub/budget.go`（`CleanupBudget`）、`internal/cli/relay.go`（待ちの式） | P1〜P4 | 2 | T-kill9。watchdog のテスト。`--race` |
| P6 | `m3-relay-gate` | `internal/relay/relay.go`（口に idle の行。`hub.log.1` の読み）、`internal/relay/start.go`（世代交代） | P2、P3、P5 | 3 | T-idle。口の単体（両方の印、`.1` の読み） |
| P7 | `m3-commands` | `internal/ops`（新規）、`internal/cli/cli.go` と新しいファイル（`ps`、`stop`、`logs`、`doctor`） | P5 | 3 | §6 の全部の単体と、`stop` のプロセスのテスト。`--race` |
| P8 | `m3-readme` | README（§16）、`docs/manual-test.md`（§15.3）、このメモ（確定の印） | P1〜P7 | 4 | 文書だけ |

### 12.2 波と並び

- 波 1 の P1〜P4 は、触るファイルが重ならないので並べてよい（P1 は `internal/cli` の入口の数行、P2 は `internal/relay` の読む所の数行。P5 と P6 はその後に同じファイルを触るので、波を分けた）。
- P6 と P7 は並べてよい（`internal/relay` と、`internal/ops` と `internal/cli` の新しいファイル）。
- P5 が一番大きい。大きすぎれば、watchdog（`internal/cli/hub.go` の signal の所）を P5b に分ける。

### 12.3 PR ごとの決まりと、任せる点

- どの PR も、§2 の宣言を変えるなら実装の前に報告する。`go test` は本物の `op` も本物の `docker` も呼ばない（CLAUDE.md）。
- P3: `drainIfIdle` の鍵の中の手順、`Drain` の締め切りと本文の期限の上書きの避け方は任せる。止め方の順番（判断点 1）は変えない。
- P4: docker の各コマンドの上限の配り方は、M1 の `terminate` にそろえる（D37）。fakedocker の `ps` の出力の形は任せる（本物と同じ `{{.Names}}` の1行1つ）。
- P5: `meta.json` を書く時（§4.2 の 1〜5）と、書けなかったときの終了コードは変えない。cli の中の分け方は任せる。
- P7: 表の欄の幅、文の細部は任せる。出してよいもの（§10.2）と終了コード（§2.5）は変えない。

## 13. ユーザーに聞く判断点

各点の推奨で本文を書いた。推奨と違う案に決まれば、示した節を直す。数字（60 秒、+5 秒、+10 秒、10 MiB）は根拠を添えた目安で、M4 で直しうる。

### 13.1 一覧

| # | 問い | 推奨 | ほかの案 | 関わる節 | README の変わる所 |
|---|---|---|---|---|---|
| 1 | idle で止めるときの順番 | (a) socket を先に閉じ、upstream を後に止める | (b) signal と同じ（`Drain` → `Stop` → `Shutdown`） | §3.3 | §6.3 |
| 2 | idle で終わったときの hub の終了コード | (a) 0（README §8 の 0 の意味を「signal か idle で止まり、後始末が済んだ」に広げる） | (b) 新しい番号 5 | §3.3 | §8、§10 |
| 3 | idle の後の起動し直しを、K1b の上限に数えるか | (b) 数えない（idle の固定の行を口が読む） | (a) 数える（いまのまま）、(c) `stop` の後も数えない | §3.6、§7 | §6.3、D64 の補足 |
| 4 | 本文の読みに期限を付けるか | (b) 60 秒 | (a) 付けない（いまのまま）、(c) 期限は付けず、idle の判定で、本文を読んでいる途中の要求を一定時間の後に数えない | §3.5 | §6.3、D51 の補足 |
| 5 | 掃除の記録（`meta.json`）と、hub が state dir を知る形 | (b) 新しい内部の引数 `--state-dir`（lock と同じものかを確かめる） | (a) 環境と key から hub が自分で求める、(c) `hub.log` の行から読む、(d) 記録を作らず exec は掃除しない | §4.2 | §6.1、§6.2 |
| 6 | 掃除の担い手と時期 | (a) 次の hub が起動のとき（secret の前）と `stop` | (b) relay が起動の前に、(c) `stop` だけ | §4.3 | §6.2（待ちの式）、§6.3 |
| 7 | label だけで見つかるコンテナを消すか | (a) 消さない（記録の名前だけ消す。`doctor` が案内） | (b) key の label で探して消す、(c) state dir を表す label を足して、それで探して消す（D50 の変更） | §4.5 | §6.3 |
| 8 | 後始末が固まったときの強制終了と、`stop` の時間切れ | (a) watchdog（止め始めから `StopBudget` + 5 秒で、書かずに 4）。`stop` は SIGKILL を送らない | (b) 3 回目の signal で 4、(c) 何もしない（`stop` が SIGKILL） | §5.1、§6.3 | §6.3、§8、D44 の補足 |
| 9 | 切り離した hub の SIGHUP | (a) D43 のまま止まる | (b) 制御端末がなければ無視、(c) ログを開き直す | §5.2 | なし（D43 の補足だけ） |
| 10 | `hub.log` の大きさ | (a) relay が起動の前に、10 MiB を超えていれば `hub.log.1` へ（1 世代） | (b) 上限を置かない（いまのまま）、(c) hub が自分で交代する | §7 | §6.1 |
| 11 | `logs` が出すもの | (a) `hub.log` をそのまま（upstream の出力の行も） | (b) 既定は hub の行だけ、フラグで全部 | §6.4、§10.2 | §8 |
| 12 | `doctor` の範囲 | (a) 静的な確かめだけ（`op` を実行しない、upstream を起動しない） | (b) secret なしで upstream を起動してみる、(c) 承認つきで全部を起動してみる | §6.6 | §8（「upstream の起動試験」を外す） |

### 13.2 各点の引き換えと理由

**判断点 1（idle の止め方の順番）**

- (a) socket を先に閉じる: 止め始めた後の新しい要求は dial に失敗し、relay の起動し直し（lock を待って新しい hub）に入るので、host には error が返らない（待ちと承認は出る）。引き換え: signal のときと順番が違い、hub の止め方が2通りになる（テストが増える）。
- (b) signal と同じ: 実装が1通り。引き換え: upstream を止める間（最大 28 秒、48 秒）に来た要求は 503 `shutting_down` で、relay は送り直さない（M2 の決定）ので host に error が返る。idle の後の最初の要求は、まさにこの窓に来やすい（利用者が戻ってきた瞬間）。
- どちらでも残る窓: 使い回した接続に書いた直後に閉じられた要求（まれ。§3.3）。
- 推奨 (a)。理由: idle の終了は利用者の操作でなく、その後の要求を error にしない方がよい。idle のときは応答中が 0 なので、`Drain` を先にする理由がない。

**判断点 2（idle の終了コード）**

- (a) 0: 「求められて（signal）か、自分の決まりで（idle）、後始末を済ませて止まった」。README §8 の 0 の意味を広げる。relay は自分が起動していない hub の終了コードを知らず（M2）、`stop` も親でないので、番号を分けて得をするのはログを読む人だけで、それは §3.4 の固定の行で分かる。
- (b) 5: 区別できるが、契約が増える。D47、D56 で専用の番号を足さなかった考えと合わない。
- 推奨 (a)。

**判断点 3（K1b に数えるか）**

- (a) 数える（いまのまま）: 変更なし。引き換え: `idle_timeout` を短くした利用者（§7 の目的で token の寿命を縮めたい人）が、10 分に 3 回の idle の終了で上限に当たり、開いているセッションが KindLost で終わる。
- (b) idle の行の後は数えない: 上の不利がない。relay が `hub.log` の固定の行をもう1つ知る（口 (iii) と同じ読み。M2 で口 (iii) を採ったときの「hub と relay の取り決めが1つ増える」と同じ種類）。D64 の「運転中の起動し直しは数える」に「idle の終わりは除く」を足す（D64 の範囲の変更）。
- (c) (b) に加えて、signal（`stop`）の後も数えない: hub が signal で止まったときの固定の行（いまの `stopping the hub`）も口が読む。`stop` を何度も使う利用者に優しいが、`kill` で止め続ける外の仕組み（落ち続けるのと同じ見え方）も数えなくなる。
- 推奨 (b)。理由: 上限は「落ち続ける upstream」のためのもので、idle の終了は落ちたのではない。`stop` は利用者の操作なので、上限に当たったら `respawns` を消す案内で足りる。

**判断点 4（本文の読みの期限）**

- (a) 付けない: 変更なし。引き換え: 本文の途中で止まったクライアントが1つあると、hub は idle で終わらず、token が `idle_timeout` を超えて残る（§7 の上限が効かない）。relay はそうならないが、同じ socket に来るほかのクライアント（同じ利用者のプロセス）はありうる。
- (b) 60 秒: 上の穴をふさぐ。引き換え: 60 秒より遅いクライアントが断られる（MCP のクライアントは送り切るので、起きない見込み。D51 の理由）。
- (c) 数えない: 期限で切らずに、idle の判定だけで数えない。止まったクライアントが hub の止まるまで残り、`Drain` まで待つことになり、止め方が複雑になる。
- 推奨 (b)。理由: 1 行の設定で済み、§7 の上限が必ず効く。

**判断点 5（記録と、hub が state dir を知る形）**

- 前提: `ps` の repo の欄、引数なしの `stop`（config を変えて key が変わった古い hub も含む）、exec の掃除（pid と開始時刻）には、hub が死んだ後も残る記録が要る。M2 は `hub.pid` と `meta.json` を「要るなら M3」とした。
- (a) hub が環境（`XDG_STATE_HOME`、`HOME`）と `--key` から state dir を求める: 引数が増えない。引き換え: relay と hub の環境が同じであることに頼る（いまは同じ。relay は自分の環境をそのまま渡す）。どこを state dir と見たかが暗黙になる。
- (b) `--state-dir` を渡す: 明示で、lock と同じものかを確かめられる。引き換え: hub の内部の引数が1つ増える（M2 は口 (ii) をこの重さで採らなかったが、M3 では記録が要るので、増やす理由がある）。
- (c) `hub.log` の行（`upstream process started` の pid）から読む: 新しいファイルが要らない。引き換え: ログは世代交代（§7）で消え、runtime の出力のような形のない行も混ざる。exec の子の開始時刻はログにない（pid の使い回しを見分けられない）。signal を送る根拠にするには弱い。docker のコンテナ名と CLI の pid は、`docker run started` の行にある【読んだ: `internal/upstream/docker.go`】。`ps` の repo の欄も、ログからは取れない。
- (d) 記録を作らず、exec は掃除しない: 完了条件の「残った upstream も消える」を exec で満たさない（範囲の変更）。
- 推奨 (b)。

**判断点 6（掃除の担い手）**

- (a) 次の hub（secret の前）と `stop`: 完了条件を満たす。lock の中で、`docker` を探せる者が行う。引き換え: relay の起動の待ちの上限に掃除の分（exec 15 秒、docker 35 秒）を足す（README §6.2 の式の変更）。残りがあれば起動が遅れる。
- (b) relay が起動の前に: hub の起動は速いまま。引き換え: relay が upstream の package と `docker` の解決を持つ（M2 の境界を広げる）。掃除のログが host の stderr に出る（`hub.log` に残らない）。
- (c) `stop` だけ: 簡単。引き換え: 完了条件の「次の relay が復旧し、残りも消える」を満たさない（利用者が `stop` を打つまで残る）。
- 推奨 (a)。掃除に失敗したら、hub は何も起動せず終了コード 1（§4.3）。

**判断点 7（label だけのコンテナ）**

- (a) 記録の名前だけ: 他の state dir の hub や、手で起動した hub のコンテナに当たらない。引き換え: 記録のないもの（M3 より前、記録の前の kill -9）は残り、`doctor` の案内で利用者が消す。
- (b) key の label で探して消す: 記録がなくても消える。引き換え: 同じ key を別の state dir で使う環境（D75 と同じ場合）と、`--key` の手の hub で、生きているコンテナを消しうる。lock では見分けられない。
- (c) state dir を表す label（例: `mcp-repo-relay.state=<state dir のパスの hash>`）を足して探す: (b) の誤りがなく、記録がなくても消える。引き換え: D50 の label の決まりを変える。手の hub には付かない。記録があれば要らない。
- 推奨 (a)。

**判断点 8（watchdog と `stop` の時間切れ）**

- (a) watchdog: 待つ側が SIGKILL を使わずに、上限 + 5 秒で必ず終わりが来る。記録が残るので、次の hub か `stop` が消す。引き換え: stderr が詰まった場合などに、最後のログが残らない（何も書かないのが目的）。`stop` は時間切れでも SIGKILL を送らず、終了コード 2 で知らせる。
- (b) 3 回目の signal で 4: 人が Ctrl-C を続けて押せば止まる。引き換え: 誰かが signal を送らないと止まらない（relay が起動した hub には、送る人がいない）。D44 の「2回目以降は無視」を変える。
- (c) 何もしない: `stop` が上限の後に SIGKILL。引き換え: SIGKILL の後は終了コード 4 もログも出ず、何が残ったかが記録にしか残らない。
- 推奨 (a)。

**判断点 9（SIGHUP）**

- (a) D43 のまま止まる: 変更なし。切り離した hub に SIGHUP を送るのは人だけで、意図は止めることと読める。
- (b) 制御端末がなければ無視: 「端末を閉じたら止まる」と「切り離したら止まらない」の両方を満たすが、`kill -HUP` で止める手段がなくなる。
- (c) ログを開き直す（よくある daemon の慣習）: §7 の推奨では要らない。判断点 10 で (c) を選ぶなら、こちらも要る。
- 推奨 (a)。

**判断点 10（`hub.log` の大きさ）**

- (a) relay が起動の前に 10 MiB で交代（1 世代）: hub が書いている最中には触らない。M2 の口の読みは `.1` まで広げる（§7）。引き換え: 1つの hub の寿命の間は上限がない。
- (b) 置かない: 変更なし。引き換え: 長く使うと増え続ける。
- (c) hub が自分で交代: 寿命の間も上限が効く。引き換え: hub が state dir を知り、stdout と stderr の付け替え（`dup2`）が要り、runtime の出力（panic）の行き先が変わる。口の読みとの取り決めも増える。
- 推奨 (a)。10 MiB は、口と起動の失敗の写しが読む 64 KiB の 160 倍で、ふつうの hub の寿命の出力を1つ以上収める見込み【推測】。

**判断点 11（`logs` が出すもの）**

- (a) そのまま: ログを見るためのコマンドとして素直。ファイルは利用者のもので、`cat` でも読める。引き換え: AI のエージェントが `logs` を実行すると、upstream の出力（API の答えの断片など）がエージェントの文脈に入る。hub が解決した secret は伏せてある。
- (b) 既定は hub の行だけ: エージェントに渡る量が減る。引き換え: upstream の問題を見るときにフラグが要る。README §8 の形（`logs <name> [--root] [-f]`）にフラグが増える。
- 推奨 (a)。理由: 守りたいもの（hub が解決した secret）は、どちらでも出ない。(b) は、ファイルが読めることを変えないので、守りにならない。

**判断点 12（`doctor` の範囲）**

- (a) 静的だけ: 承認が出ず、副作用がない。いつ実行してもよい。引き換え: README §8 の「upstream の起動試験」を外す（文面の変更）。起動して初めて分かる問題（token の権限、image の中の誤り）は見つからない。
- (b) secret なしで起動してみる: 承認は出ない。引き換え: secret なしで起動できない upstream（github-mcp-server は token が要る）では、失敗が「正常」になり、読み分けが要る。
- (c) 承認つきで全部を起動: 本当の確かめになる。引き換え: `doctor` を実行するたびに承認が出て、token を持つプロセスが一時的に増える。
- 推奨 (a)。起動の試験が要るなら、M4 以降に `doctor --start` のような明示の形で足す（§15.4）。

## 14. 作者が決めた細部（合意済みの方針の範囲内）

| # | 決めたこと | 理由 | 節 |
|---|---|---|---|
| A1 | `last` は来た時刻と終わった時刻の遅いほう | 長い SSE の直後に idle にしない（M1 §6.3 の問題） | §3.2 |
| A2 | 要求のない hub の基準は ready の時刻 | 要求が来ないまま token を持ち続けない | §3.2 |
| A3 | 壁時計で比べる | 眠りの間も `idle_timeout` を数える（§7 の上限） | §3.2 |
| A4 | 見張りの間隔は `min(idle_timeout / 4, 30s)`、下限 10ms | 遅れは最大 25%（既定で 30 秒の遅れ）。テストの短い値でも回る | §3.3 |
| A5 | 判定と印を1つの鍵の中で行う（`drainIfIdle`） | 判定と印の間に要求が入る競合をなくす | §3.3 |
| A6 | idle の固定の行（`stopping the hub because it was idle`） | 人と、判断点 3 の口が読む | §3.4 |
| A7 | health に `last_request` と `in_flight` を足す | `ps` の欄。relay は知らない欄を無視する【読んだ: `internal/relay/start.go` の `checkHealth`（`json.Unmarshal`）】 | §2.2 |
| A8 | 記録は `meta.json` の1つ（`hub.pid` は作らない） | pid も記録に入る。ファイルを分ける益がない | §2.1 |
| A9 | `meta.json` は hub が終わっても消さない | 止まった hub の repo と server を `ps`、`logs`、`stop` が知るため | §4.2 |
| A10 | 書く時と、書けなかったときの終了コード（1、2、WARN） | 何も起動していなければ 1、起動の後は起動の失敗（D30 の番号の意味を変えない） | §4.2 |
| A11 | 掃除に失敗したら、hub は何も起動せず 1 | token を持つプロセスを黙って2つにしない（fail-loud）。1 の意味を変えない | §4.3 |
| A12 | exec の確かめ（pid と開始時刻、pgid、pid > 1） | pid の使い回しで他のプロセスに当たらない | §4.4 |
| A13 | docker の確かめ（名前と key の label の両方で `docker ps`） | 名前の重なりと壊れた記録への備え | §4.4 |
| A14 | watchdog を始める時（最初の signal か `OnStopping`。kind が分からなければ docker の上限） | どの止まり方でも1回 | §5.1 |
| A15 | 運用コマンドの終了コード（0、1、2、4） | 4 は D30 と同じ読み。2 は「まだ動いている」 | §2.5 |
| A16 | `ps` の欄と状態の名前 | README §8 の欄（key、repo、server、開始時刻、最後のリクエスト、upstream）に状態を足した | §6.2 |
| A17 | `stop` の手順（health が答えるまで 5 秒、記録と照らす、+10 秒待つ、並べて止める） | R9、R10 | §6.3 |
| A18 | `logs` の対象の選び方、`-f` の見張り（200ms、inode の変化で開き直す） | 動いている hub を先に。交代についていく | §6.4 |
| A19 | 消すコマンドを作らない | 要る場面がない。消すと記録が消える | §6.5 |
| A20 | `doctor` の確かめの一覧（判断点 12 = (a) の中身） | README §8 の項目と M2 の申し送り | §6.6 |
| A21 | PATH の補完の形（`CompletePath`、cli の入口で環境を組み立てる、`os.Setenv` を使わない） | D20 が M3 に任せた形。いまの明示の環境の作りに合う | §8.1 |
| A22 | 差し替えの口は `internal/cli` の `completeDirs`。`TestMain` が空にする | D20 の理由（この Mac の本物の `op`） | §8.3 |
| A23 | `OpenRegular` を全部の読む所と `hub.log` の open に | M2-16 | §9.2 |
| A24 | `RespawnsPath` | M2-17 | §9.3 |
| A25 | コマンドの本体を `internal/ops` に置く | `internal/cli` を引数と終了コードだけにし、テストで直接呼べる形 | §1.2 |
| A26 | M2 の見直しの候補の扱い（§9.1） | 各行の理由 | §9.1 |

## 15. 未決のこと、危険、M4 と M5 への申し送り

### 15.1 未決のこと

- §13 の判断点の全部。
- 判断点 3 = (b) のとき、口 (iii) の行と idle の行が両方出る場合がないこと（§3.6）は、実装の PR のテストで固定する。

### 15.2 危険

- `ps` と `doctor` が lock を一瞬持つ間に、relay が「待っている」の行を出す（害はない。§6.1）。
- 掃除に失敗すると、hub は起動しない（判断点 6 の (a) の引き換え）。Docker Desktop が止まっているときに、前のコンテナの記録が残っていると、docker の server が使えない（Docker が止まっていれば、どちらにしても起動できない）。
- 壁時計が後ろに戻ると、その分だけ長く token を持つ（§3.2）。
- `meta.json` を毎回の起動で書くので、state dir が書けない環境では、M2 より早く（起動の前に）失敗する。M2 でも `respawns` と `start-failed` を書くので、新しい要件ではない。

### 15.3 本物を使う確かめ（手順だけ。M4 の手順書に足す）

`docs/manual-test.md` に「M3」の節を足す案（P8 で入れる）。どれも本物の Docker か upstream を使うので、ユーザーの確認の後に、ユーザーの Mac で行う。本物の `op` を使う手順は、承認が出ることを書き添える。

1. **kill -9 の後に何が残るか（本物の Docker と github-mcp-server）:** relay で hub を起動し、`ps` で `running` を見る。health の `pid` に `kill -9`。`docker ps --filter label=mcp-repo-relay.key=<key>` でコンテナが残ることと、`docker run` の CLI のプロセスが残るか、を見る。数分待ち、github-mcp-server（exec の形）とコンテナが、出力を書いたときに終わるかを見る。次に host から tool を使い、新しい hub が残りを消すこと（`hub.log` の掃除の行、`docker ps` に前の名前がない）を見る。
2. **`stop` の時間（本物の Docker）:** `stop` が `StopBudget` の中で戻ること、終了コード 0、`docker ps` に残らないこと。Docker Desktop を止めた状態での `stop`（終了コード 2 か 4 と、案内）。
3. **眠りと idle（macOS）:** `idle_timeout = "2m"` で hub を起動し、すぐに Mac を 10 分ほど眠らせる。起きた後、`hub.log` の idle の行の時刻が、起きた時刻の直後（30 秒以内）であることを見る（§3.2、§3.3 の【推測】の確かめ）。
4. **GUI の host での PATH の補完:** README §12 の M4 の項目のまま（`/opt/homebrew/bin` の `op` と `docker` が見つかる）。`doctor` の出力で、どこで見つけたかを見る。
5. **`hub.log` の大きさ:** github-mcp-server を1日使った後の `hub.log` の大きさを記録し、判断点 10 の 10 MiB を直すかを決める。

### 15.4 M4 と M5 への申し送り

- M4: §15.3 の 1〜5。`doctor --start` のような起動の試験が要るか（判断点 12）。`idle_timeout` の既定（30 分）が実際の使い方に合うか。
- M5: 版の食い違い（M2-20）の案内（`stop --all`）。macOS のランナー（README §11-10）。state dir を消すコマンドが要るか（§6.5）。

## 16. README に入れる変更（P8 で入れる。判断点の推奨のとき）

| 節 | いまの文 | 変える形 |
|---|---|---|
| 冒頭の状態の段落（8 行目） | idle での終了、運用コマンド、PATH の補完は、まだない | M3 で入ったこと（idle、掃除、`ps`/`stop`/`logs`/`doctor`、PATH の補完）に書き換える |
| §4.2 hub | idle の終了は M3 で入れる | 「`idle_timeout` 後に upstream ごと終了する」に（括弧を外す） |
| §5.1 PATH | 実装の形は M3 で決める | 「relay、hub、運用コマンドの入口で、子に渡す環境の PATH の末尾に足す。自分のプロセスの環境は書き換えない」（§8.1） |
| §5.2 `idle_timeout` の行 | 正の値 | 「正の値。数分より短い値は勧めない（ready の直後に終わりうる）」（§3.7） |
| §6.1 state dir | `hub.pid` と `meta.json` は M3 で足す（ps が要るなら） | `meta.json`（§2.1 の欄。secret を含まない）と `hub.log.1` を並べに足す。`hub.log` の大きさの行（判断点 10） |
| §6.2 起動 | 待ちの式、手順 | 待ちの式に掃除の上限を足す（判断点 6）。hub が secret の前に記録の残りを掃除すること、`--state-dir`（判断点 5） |
| §6.3 終了 | idle の終了は M3 で入れる。後始末が固まったときは M3 で検討 | `last` の定義（§3.2）、本文の読みの期限（判断点 4）、idle の止め方と終了コード（判断点 1、2）、固定の行、口が idle の行を読むこと（判断点 3）、watchdog（判断点 8）、SIGHUP（判断点 9） |
| §7 の表 | 長寿命の token: `idle_timeout` と `stop` は M3 | 「M3 で入った」に。掃除が他人のものに当たらない決まり（§10.1）の行を足す |
| §8 | `ps`、`stop`、`logs`、`doctor` の説明。`doctor` の「upstream の起動試験」。hub の終了コード 0 の意味 | §6 の入力、出力、終了コード（§2.5）。`doctor` は静的な確かめだけ（判断点 12）。0 の意味を「signal か idle で止まり、後始末が済んだ」に（判断点 2） |
| §10 | — | D76 以降に、判断点 1〜12 の決定を足す。D20 の「実装の形は M3 で決める」と D44 の「強制終了の口は M3 で検討する」に、決まった形を指す一文を足す。D43 に「切り離した hub でも同じ」（判断点 9）、D51 に読みの期限（判断点 4）、D64 に idle の除外（判断点 3）の補足 |
| §12 の M3 | 着手の前の箇条 | 「完了」にし、決まったことの節を指す |
| §14.1 | PATH の補完が入ったら、テストは補うフォルダを差し替える | 差し替えの口の名前（`completeDirs`）と、`TestMain` が空にすること |

CLAUDE.md のレイアウトの行（`internal/ops` を足す）は、オーケストレーターに報告する（このメモは変えない）。

## 17. 確かめたこと

- 【実測】はない。このメモの作業では、Go の試しも、テストも実行していない。
- 【読んだ】の出どころ: README（§4〜§8、§10 の D20、D26、D30、D37、D43、D44、D47、D48、D50、D51、D56、D62〜D64、D66、D71、D72、D75、§11、§12 の M3 と M4）、`docs/design/m1-hub.md`（§1、§2.1、§6.3、§8、§10.1、§11.2）、`docs/design/m2-relay.md`（§0、§1、§3.5、§4.3、§5.7、§6.3、§6.7、§7.1、§8、§16）、`docs/design/m2-owner-check.md`（§7.3、§10.3.1 の口 (ii)、§11.3）、`docs/test-doubles.md`（§2.2、§6）、`docs/manual-test.md`（節の見出し）。main（`d536507`）のコード: `internal/hub`（`run.go`、`server.go`、`budget.go`、`run_docker.go`）、`internal/relay`（`relay.go` の `respawnGate` と `stoppedNotVerified`、`start.go` の `start`、`underLock`、`spawn`、`hubLogEnd`、`hubLogLines`）、`internal/cli`（`cli.go`、`hub.go`、`relay.go`）、`internal/state`（宣言の一覧、`Home`、`Dir`、`Open`）、`internal/procenv`（宣言の一覧）、`internal/upstream`（`exec.go`、`docker.go` の該当の行、`CheckOwnerSupport`）、`internal/config`（`idle_timeout` の既定と検証）。

