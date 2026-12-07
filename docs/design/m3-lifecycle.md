# M3（ライフサイクルと運用コマンド）の設計メモ

M3（README §12）の設計。M1 の `docs/design/m1-hub.md`、M2 の `docs/design/m2-relay.md` と同じく、レビューとユーザーの判断を経て、M3 の実装の仕様になる。実装のワーカーとレビュー役は、§2 の宣言と規則を package 間の契約として扱う。契約を変える必要が出たら、実装の前に報告する。

- 作成: 2026-12-07（PR #70）。
- **直し: 2026-12-07（Codex のレビューの1回目への対応）。** 指摘を1件ずつ main のコードと README で確かめ、成り立ったものを直した。
  - 1回目の直し: コードについての事実（§3.1、§3.6、§4.1、§7）、契約（§2）、安全の土台（§4.0。オーケストレーターの決まり）、競合（§3.3、§6.3、§7）、対応表（§0）、PR の分け方（§12）。
  - 2回目の直し: ユーザーに聞く判断点を主題ごとに作り直した（§13）。作者の細部（§14）、テスト（§11）、手で確かめる手順（§15.3）、README に入れる変更の案（§16）も作り直した。
- 前提: README の全体（特に §4、§5.1、§6、§7、§8、§10 の D1〜D75、§11、§12 の M3 と M4、§14、§15）。`docs/design/m1-hub.md`（M2 と M3 への申し送り）、`docs/design/m2-relay.md`（§3、§4、§5、§8、§9、§13、§14、§16、§17）、`docs/design/m2-owner-check.md` の §7.2、§7.3、§11.3。`docs/test-doubles.md`、`docs/manual-test.md`。main（`d536507`）のコード。
- 印: **【実測】** はこのメモの作業で試したこと（ない。§17）。**【読んだ】** はコードと文書を読んだだけのこと（出どころを添える）。**【推測】** は試しても読んでもいないこと。印のない細部は、合意済みの方針の範囲内でここで決めたもの。
- 本物の Docker、本物の `op`、MCP host を使う確かめは、手順だけを書く（§15.3）。このメモの作業では実行していない。
- README と、このメモ以外の文書は、この PR では変えない。README に入れる変更は §16 に並べる。

## 0. 対応表

もとの資料の項目を1行ずつ並べ、3つに分ける。**(A)** 合意済みの方針の範囲内で、このメモが決めた。**(B)** ユーザーに聞く（§13 の判断点の番号を添える）。**(D)** M3 では扱わない（理由と行き先を添える）。「→」は、このメモの節。

### 0.1 README §12 の M3 の箇条

| # | 項目 | 分類 | 決めたこと、または問い |
|---|---|---|---|
| R1 | idle での終了（活動の記録を使って、idle で終わる） | (A)、(B) I1、I2 | hub が自分の時計で見張り、ほかの終わり方と同じ判定の所（`Run` の `select`）で idle を決める。確認の失敗（D56）と upstream の終了（D26）が先なら、それが勝つ →§3 |
| R2 | 最後のリクエストの時刻を「来た時刻」のままにするか、終わった時刻でも動かすか | (A) | 来た時刻と終わった時刻の遅いほう。要求のない hub の基準は ready の時刻（別に持つ）→§3.2。時計の種類は (B) T1 |
| R3 | hub の本文の読みに期限を付けるか | (B) I4 | →§3.5 |
| R4 | kill -9 の後に残った upstream（exec のプロセスとコンテナ）の掃除 | (A)、(B) C2、C3、C4 | 土台はオーケストレーターの決まり（§4.0。確かめられなければ、何もせずに知らせる）。記録と見分け方は (A) →§4 |
| R5 | `stop`、掃除、`doctor` は `hub.lock` を消さない。state dir ごと消すのは `LOCK_NB` で取れたときだけ。`respawns` は hub が動いていても消してよい | (A) | どのコマンドも `hub.lock` を消さず、作りもしない（§2.1 の `ProbeLock`）。state dir ごと消す操作は M3 では作らない。`respawns` を消すコマンドも作らない →§6.1、§6.5 |
| R6 | 後始末が固まったときの強制終了の口（watchdog） | (B) S3、S4 | hub の側の期限と終了コード（S3）と、`stop` の側の時間切れの扱い（S4）を分けた →§5.1、§6.3 |
| R7 | 切り離した hub が SIGHUP を受けたらどうするか（いまは止まる。D43） | (B) S5 | →§5.2 |
| R8 | `ps` / `stop` / `logs` / `doctor` | (A)、(B) O1〜O4、L2 | 入力、選び方、lock の見方は (A)。終了コード（O1）、`ps` の範囲（O2）、`logs` の相手（O3）と出すもの（L2）、`doctor` の範囲（O4）は (B) →§6 |
| R9 | `stop` が待つ時間は `StopBudget` より長く | (A) | `StopBudget(kind)` + 10 秒（watchdog の +5 秒の外）→§6.3 |
| R10 | `stop` と `ps` は lock で生死を見る。`stop` は health の `pid` に SIGTERM を送り、lock が空くまで待つ | (A)、(B) S1、S2 | lock と世代（`meta.json` と health の `generation`）で見る。health の `pid` への SIGTERM は、§4.0 の決まりで、その時点の相手を確かめられないので使わない。止め方の仕組みは S1 →§6.3 |
| R11 | `hub.pid` と `meta.json` は、`ps` の表示に要るなら足す | (A)、(B) C1 | `meta.json` を1つ足す（`hub.pid` は作らない）→§2.1、§4.2 |
| R12 | PATH の補完（末尾に足す、テストで差し替えられる形、実装の形） | (A)、(B) H1 | `procenv.CompletePath`。cli の入口で、使い、子に渡す環境を組み立てる →§8 |
| R13 | 完了条件: idle 後に hub と upstream が消える | (A) | idle の止め方で、hub が自分の upstream を止める（ふつうの `Stop`。§4 の決まりは要らない）→§3、§11.1 |
| R14 | 完了条件: hub を kill -9 しても次の relay が復旧し、残った upstream が消える | (A)、(B) K1 | 復旧（次の relay が hub を起動する）は M2 で入った。「残った upstream が消える」は、§4.0 の決まりのもとで狭まる →§4.6 |

### 0.2 README §11 の項目のうち、M3 に関わるもの

| # | 項目 | 分類 | 決めたこと |
|---|---|---|---|
| U1 | §11-5 idle の判定基準（方針は決まった。実装は M3） | (A) | 方針（最後のリクエストの時刻と応答中の数。`Mcp-Session-Id` は数えない）のまま →§3 |
| U2 | §11-6 socket パスの長さと配置（D72、D75） | (A) | 運用コマンドは、relay と同じ決まり（記録の `socket-path`、`hub.sock`、代わりの置き場所）で socket を見つける。`doctor` は、代わりの置き場所が使えない場合も error として出す（作らずに確かめる）→§6.1、§6.6 |
| U3 | §11-4 `op` を切り離したプロセスから呼んだときの挙動 | (D) M4 | M3 は `op` の呼び方を変えない（`doctor --start` を採れば、前景から呼ぶ。O4） |
| U4 | §11-10 CI に macOS のランナーを足すか | (D) M5 の前 | 足さない（D16 の決定のまま）。M3 のプロセスまわりの変更は `scripts/test-darwin.sh --race` で確かめる |
| U5 | §11-2 host ごとの cwd | (D) M4 | 運用コマンドの「今いる repo」は relay と同じ決め方（`git rev-parse` か `--root`）なので、§11-2 の結果に左右されない |
| U6 | §11-1、§11-3、§11-7〜§11-9 | (D) | M3 に関わらない: §11-1（github-mcp-server の HTTP モード）は調査済み、§11-3（Go SDK を使う範囲）は判断材料を整理済みで、中継の形は M1 と M2 で決まった、§11-7（ライセンス）は公開のときのこと、§11-8（cloud 環境の制約）は経緯の記録、§11-9（E2E が PAT を受け取る経路）は D19 で決まった【読んだ: README §11 の項目の見出し】 |

### 0.3 M1 のメモ（`docs/design/m1-hub.md`）の M3 への申し送り

| # | 出どころ | 項目 | 分類 | 決めたこと |
|---|---|---|---|---|
| M1-1 | §1 の表（idle）、§6.3、§11.2 | `Activity()` の `last` を終わった時刻でも動かすか | (A) | R2 と同じ →§3.2 |
| M1-2 | §1 の表（停止）、§11.2 | kill -9 の後の孤児の掃除と復旧 | (A)、(B) C2、C3、C4、K1 | R4、R14 と同じ →§4 |
| M1-3 | §1 の表（PATH）、§2.1、§8 | PATH の補完の形。テストの差し替えの口 | (A)、(B) H1 | R12 と同じ →§8 |
| M1-4 | §1 の表（ログ） | `hub.log`、`meta.json` | (A)、(B) L1 | `meta.json` →§2.1、§4.2。`hub.log` の大きさ →§7 |
| M1-5 | §1 の表（label） | 孤児を探す（key の label） | (A) | label だけで見つかったコンテナは消さない（§4.0 の決まりで、確かめられない）。`doctor` が「別の hub のものでありうる」と添えて知らせる →§4.5 |
| M1-6 | §6.3、§11.2、D44 | watchdog（N 回目の signal より、上限 + 余裕で 4） | (B) S3 | R6 と同じ →§5.1 |
| M1-7 | §8、§11.2 | 詰まった stderr で停止が進まない | (A)、(B) S3 | watchdog が受ける（前景の hub も）。始める所は §5.1 |
| M1-8 | §6.3、D37 | `stop` は全体の上限より長く待つ | (A) | R9 と同じ →§6.3 |
| M1-9 | §7、D48 | 1 以外の 0 でない終了では、待つ側が残りを探す | (A) | `stop` は hub の親でなく終了コードを受け取れないので、終了コードでなく記録と見分け（§4.4）で残りを探す →§4.3、§6.3 |
| M1-10 | §11.2 | 本文の読みの期限 | (B) I4 | R3 と同じ →§3.5 |
| M1-11 | §11.2 | PATH の要素がすべて除かれたとき（`PATH=`）。要るなら補完と一緒に決める | (A) | hub 自身の解決は、もとから空と相対の要素を使わない【読んだ: `internal/procenv/procenv.go` の `LookPath`】。cwd を探したのは `PATH=` を受けた子の側。補完の後は、子に渡す PATH が空でなくなる。`[inject.env]` の `PATH`（D38）には補完を当てないので、そちらはいまのまま空になりうる →§8.2 |
| M1-12 | §8（`op` のテスト） | 補完を入れるときに、差し替えの口を足す | (A) | `internal/cli` の unexported な変数。テストの役は空にする →§8.3 |
| M1-13 | §10.1 の U8（D43） | 切り離した hub の SIGHUP | (B) S5 | R7 と同じ |

### 0.4 M2 のメモ（`docs/design/m2-relay.md`）の M3 への申し送り

§16 の「M3 への申し送り」の全部と、本文に散らばった「M3」の項目。

| # | 出どころ | 項目 | 分類 | 決めたこと |
|---|---|---|---|---|
| M2-1 | §16 | idle の後、relay は次の要求で起動し直す（K1）。idle の判定は relay の要求の来かたを前提にしてよい | (A)、(B) I3 | relay が長く応答中に残すのは POST の SSE と、session の終わりの `DELETE` くらいで、GET の SSE は張らない。hub はほかのクライアントの GET も受けて数える（§3.1）。起動し直しの数え方は I3（D64）→§3.6 |
| M2-2 | §16、§4.3 | `stop` と `ps` の生死は `LOCK_NB`。`stop` は health の `pid` に SIGTERM。`hub.pid` と `meta.json` | (A)、(B) S1、C1 | R10、R11 と同じ →§6 |
| M2-3 | §16 | kill -9 の後の exec のプロセスとコンテナの掃除（label の key と server）。M2 の relay は socket だけを消す | (A)、(B) C2 | R4 と同じ →§4 |
| M2-4 | §16 | `stop`、掃除、`doctor` は `hub.lock` を消さない。state dir ごとは lock が取れたときだけ。`respawns` は lock なしで消してよい | (A) | R5 と同じ →§6.5 |
| M2-5 | §16、§0 の H19 | 切り離した hub の SIGHUP | (B) S5 | R7 と同じ |
| M2-6 | §16、§0 の H20 | kill -9 の後の掃除 | (A)、(B) C2 | R4 と同じ |
| M2-7 | §16、§0 の A13 | PATH の補完（relay の `git` の解決にも） | (A) | relay も、補った PATH で `git` を探す（末尾に足すので、狭い PATH に `/usr/bin/git` があれば、そちらが先）→§8.2 |
| M2-8 | §16 | watchdog、`hub.log` の大きさ | (B) S3、L1 | →§5.1、§7 |
| M2-9 | §16（Q3 の2件の1） | 起動の失敗のとき、読みの goroutine が持つ1行に error が返らない | (D) 扱わない | §9.1 |
| M2-10 | §16（Q3 の2件の2） | 4xx の batch に別の POST の `id` が混ざると、その `id` に2回答えうる | (D) 扱わない | §9.1 |
| M2-11 | §16（Q5a の (a)） | 大きな config の引き渡しの途中の signal | (D) 扱わない（M2 でも未割り当て） | §9.1 |
| M2-12 | §16（Q5a の (b)） | 入口が戻った後、プロセスが終わる前の signal | (D) 扱わない（同） | §9.1 |
| M2-13 | §16（Q5a の (c)） | host が stdout を読まない間に signal が来ると、`DELETE` が送られない | (D) 扱わない | §9.1 |
| M2-14 | §16（Q5a の (d)） | 5 秒の窓 | (D) 済み（PR #65） | — |
| M2-15 | §16（Q5b の分かっている限り） | 記録が1行多い、D8、host の起動し直しを数えない | (D) M2 のまま | §9.1 |
| M2-16 | §16（Q5b の FIFO） | state dir の中のファイルの読み取りを、ブロックしない open と通常のファイルの確認に | (A) 扱う | 待たない、link をたどらない、自分のもので他人が読めない通常のファイルだけを開く形にそろえる（読む所と `hub.log` の追記）→§2.1、§9.2 |
| M2-17 | §8（PR #64 のコメント） | `state` に `respawns` のパスを返す関数を足す | (A) 扱う | `(*Dir).RespawnsPath` →§2.1、§9.3 |
| M2-18 | §8 | ready の直後に終わった hub が起動の失敗として扱われる | (D) 扱わない | 安全な側に倒れる →§9.1 |
| M2-19 | §16（dial の確認と upstream の自分の終了が重なる） | v1 では受け入れ、M3 で見直す候補 | (D) 受け入れたまま | idle との重なりは §3.3 で別に決めた →§9.1 |
| M2-20 | §16（版の食い違い） | Homebrew の更新で relay と hub の版が食い違う。`stop` で止める | (A)、(B) C5、M5 | 記録のない古い版の hub は、`stop` が「確かめられない」と知らせる（§4.0）。扱いは C5。案内は M5 の配布の文書 →§6.3、§15.4 |
| M2-21 | §3.5 | `doctor` が `.config/mcp-repo-relay/` の予約名を警告 | (A) | →§6.6 |
| M2-22 | §5.7 の表 | 起動の失敗の案内の `docker ps --filter label=mcp-repo-relay.key=<key>` | (A) | `doctor` が同じ形で知らせる（`ps` は Docker に問い合わせない）→§4.5、§6.6 |
| M2-23 | §16（後の候補） | op のモックの遅延を使うテストを関門に置き換える | (D) 未割り当てのまま | M3 の範囲外 |
| M2-24 | §8 の帰結 | session を持つ upstream で、hub が終わった後の relay | (A) 帰結として書く | M2 の決定のまま。使い回し、起動を断る、session を失う、の3つを分けて書いた →§3.6 |

### 0.5 `docs/design/m2-owner-check.md` §11.3

| # | 項目 | 分類 | 決めたこと |
|---|---|---|---|
| OC1 | kill -9 の後に残る exec の子の掃除（手がかりはログの pid。子の pgid と sid は子の pid） | (A)、(B) C2 | 手がかりはログでなく `meta.json`。残った子に signal を送るかは §4.0 の決まりと C2 →§4.2、§4.4 |
| OC2 | 確認が upstream を止めた後の終わり方は、運転中の終了と同じ。idle と signal に新しい形は増えない | (A) | idle は判定の所で、確認の失敗に負ける（§3.3）。確認の失敗の止め方は変えない |

### 0.6 集計

README §12 の M3 の箇条 14 件、README §11 の 6 件、M1 の申し送り 13 件、M2 の申し送り 24 件、もう1本の 2 件。扱わない (D) は、M2 から来た見直しの候補と分かっている限りのうち 8 件（M2-9〜M2-13、M2-15、M2-18、M2-19）、済んだもの 1 件（M2-14）、M3 の外のもの 5 件（U3〜U6、M2-23）。どれも理由と行き先を添えた。ほかは (A) か (B)。(B) は §13 の 23 件（主題ごと）にまとめた。

## 1. 範囲と package の境界

### 1.1 M3 で入れるもの、入れないもの

| 領域 | M3 で入れる | 入れない（行き先） |
|---|---|---|
| idle | hub の見張り、判定の所での idle の決定と優先、idle での停止、`last` の定義、idle の終わりの固定の行。本文の読みの期限は I4 | `idle_timeout` の下限（§3.7。README の注意だけ） |
| 記録 | `meta.json`（state dir と key と世代に結びつけた記録）、upstream の起動の直後に upstream の package が知らせる口 | `hub.pid` |
| 掃除 | 残りを見分けて知らせること（§4.4）。壊す動作（signal、コンテナの削除）は C2 | label だけで見つけたコンテナの削除。確かめられないものへの signal |
| 停止 | watchdog（hub の側。S3）、SIGHUP の扱いの確定（S5）、`stop` の止め方（S1） | N 回目の signal での強制終了（S3 の比べる案） |
| コマンド | `ps`、`stop`、`logs`、`doctor` | `init`（M4） |
| ログ | `hub.log` の世代交代（L1。する場合も、診断の写しと印の読みを壊さない形） | hub 自身による交代（L1 の比べる案） |
| PATH | `procenv.CompletePath` と、cli の入口での適用 | GUI 経由の host での確認（M4） |
| relay | `hub.log` の読み書きの開き方、失敗の診断を起動のときの fd から読むこと、`--state-dir` を渡すこと。起動し直しの数え方の変更は I3 | GET の SSE、`DELETE` の順番の直し（§9.1） |

### 1.2 package の境界

- `internal/state`: state dir の中のファイルの名前と形（`meta.json`）、読み書き（待たない、link をたどらない、自分の通常のファイルだけ）、state dir の一覧、作らない lock の見方。**プロセスにも Docker にも触らない。** 環境は、いまと同じく引数で受け取る（自分のプロセスの環境を読まない）【読んだ: `internal/state/state.go` の `Home`】。
- `internal/hub`: idle の見張りと停止、判定の所の優先、health の足す欄、upstream の記録を外に渡す口（`RunOptions` の関数）。S1 = (a) なら、自分で止まる口。**state dir を知らない**（M2 と同じ。記録のファイルを書くのは cli）。
- `internal/upstream`: 起動の直後に、子（exec）か `docker run` の CLI の pid と開始時刻を知らせる口（upstream が持つ型）。残ったものの見分け（§4.4）。壊す動作を入れるなら、その関数（C2）。**標準ライブラリだけに依る、いまの形を保つ**（`config.Kind` を import しない）【読んだ: `internal/upstream` の import】。
- `internal/relay`: `--state-dir` を渡す、`hub.log` の開き方、失敗の診断を起動のときの fd から読む、世代交代をするなら、その決まり（§7）。
- `internal/cli`: hub の入口（state dir を開き、lock と結びつけ、config を解釈して kind を知り、`meta.json` を書き、watchdog、PATH の補完）、relay の入口（PATH の補完）、運用コマンドの引数と終了コード。
- `internal/ops`（新規）: 運用コマンドの本体。`Env`、`Stdout`、`Stderr` を受け取り、自分のプロセスの環境を読まない。
- `internal/procenv`: `CompletePath`。
- `internal/testutil`: `fakedocker` と `fakeupstream` に足すもの（§11.4）。import するのは `_test.go` だけ（CLAUDE.md）。

## 2. 契約（宣言）

ここに書く名前と形は、PR の間の契約。細部（unexported な名前、内部の分け方）は実装に任せる。壊す動作の関数と、自分で止まる口の形は、判断点（C2、S1）の答えで決まるので、ここには見分けの関数だけを書く。

### 2.1 `internal/state`

```go
// MetaName is the record of the hub of a state directory: meta.json. Only a
// hub that a relay started with --lock-fd and --state-dir writes it, under
// the lock.
const MetaName = "meta.json"

// MaxMetaBytes bounds what is read of meta.json.
const MaxMetaBytes = 64 << 10

// Meta is the content of meta.json, version 1.
type Meta struct {
	Version    int           `json:"version"`    // 1
	Key        string        `json:"key"`        // must equal the Dir's key
	StateDir   string        `json:"state_dir"`  // must equal the Dir's path
	Generation string        `json:"generation"` // 32 hex digits, random per hub; also in health
	Root       string        `json:"root"`       // the repo root the key was made from
	Name       string        `json:"name"`       // the server name
	Kind       string        `json:"kind"`       // "exec" or "docker"
	Config     string        `json:"config"`     // the path of the server definition
	Hub        MetaProc      `json:"hub"`        // the hub process
	Started    time.Time     `json:"started"`    // when the hub started (UTC)
	StartBudget string       `json:"start_budget"` // the relay's budget for its start (hub.StartBudget + 5s), as a Go duration; stop waits this long for a starting hub
	Upstream   *MetaUpstream `json:"upstream,omitempty"` // nil: the hub confirmed that nothing of its upstream is left
	Leftovers  []MetaLeftover `json:"leftovers,omitempty"` // what earlier hubs of this Dir may have left, carried forward (§4.2)
}

// MetaLeftover is the upstream of an earlier hub of this Dir that was not
// confirmed gone. A new hub copies the earlier record's Upstream (when not
// nil) and Leftovers into its own record before it starts anything, keeps
// at most MaxLeftovers of them (the oldest go first, with a WARN line), and
// drops an entry only as §4.2 says.
type MetaLeftover struct {
	Generation string       `json:"generation"`
	Started    time.Time    `json:"started"`
	Upstream   MetaUpstream `json:"upstream"`
}

// MaxLeftovers bounds Meta.Leftovers.
const MaxLeftovers = 8

// MetaProc is what was observed of a process when it was recorded: the pid
// and its start time as the owner check reads it. It identifies nothing by
// itself later on (docs/design/m3-lifecycle.md §4.0).
type MetaProc struct {
	PID   int    `json:"pid"`
	Start string `json:"start"` // opaque per OS; compared for equality only
}

// MetaUpstream is what the hub started. Container is written before
// `docker run`; Process right after the start of the child (exec) or of the
// docker CLI (docker).
type MetaUpstream struct {
	Process   *MetaProc `json:"process,omitempty"`
	Container string    `json:"container,omitempty"` // the name (D50)
}

// ReadMeta reads meta.json with OpenPrivate. A missing file (Lstat says it
// does not exist) is (nil, nil). Everything else that is not a valid record
// of this Dir is an error, and the file is left as it is: a symbolic link
// (also a dangling one), not a regular file, not owned by the user, readable
// by others, larger than MaxMetaBytes, not JSON, another version, a missing
// or malformed field, a Key or StateDir that is not this Dir's. No caller
// acts on a record that ReadMeta refused.
func (d *Dir) ReadMeta() (*Meta, error)

// WriteMeta writes m with writeFileAtomic (0600). It sets Key and StateDir.
func (d *Dir) WriteMeta(m *Meta) error

// OpenPrivate opens path for reading without blocking (O_NONBLOCK) and
// without following a symbolic link (O_NOFOLLOW), and fails unless it is a
// regular file of the current user that the group and others cannot read.
// The non-blocking flag is cleared before it is returned. The appending
// open of hub.log uses the same checks (OpenLogAppend).
func OpenPrivate(path string) (*os.File, error)
func (d *Dir) OpenLogAppend() (*os.File, error)

// RespawnsPath returns <dir>/respawns (M2-17).
func (d *Dir) RespawnsPath() string

// ProbeLock tells, without creating anything, whether a hub may hold the
// lock: LockFree (taken and released at once), LockBusy, or LockMissing
// (no hub.lock: no hub was ever started on this Dir, or it is not complete).
// An error is neither of them.
func (d *Dir) ProbeLock() (LockState, error)

// List returns the state directories below <home>/mcp-repo-relay, one
// entry per directory whose name is a key (16 hex digits). It creates
// nothing. A missing <home>/mcp-repo-relay is an empty list. The checks of
// Open (owner, mode, nothing replaceable on the way) apply to
// <home>/mcp-repo-relay as a whole: when they fail, List fails. A directory
// that fails its own checks, or that disappears, is an entry with Err set;
// the others are still listed.
func List(home string) ([]ListEntry, error)

type ListEntry struct {
	Dir *Dir
	Err error
}

// Lookup is Open without creating: a missing directory is (nil, nil).
func Lookup(home, key string) (*Dir, error)
```

- `Meta.Start` の中身は、Linux は `/proc/<pid>/stat` の starttime（clock tick）、macOS は `proc_pidinfo` の開始時刻（秒とマイクロ秒）の文字列。持ち主の確認が読んでいるものと同じ【読んだ: `internal/upstream/owner_linux.go` の `readStat`、`owner_darwin.go` の `readStamp`】。
- `Meta` に secret は入らない。`[inject.*]` の値、`args`、`env:` の名前も入れない（§10）。
- コンテナの ID と、起動のときの daemon を見分ける手がかりは、いまの形には入れない。C2 で ID で消す案を採れば足す（そのときは、版を上げずに欄を足すか、版を 2 にするかも決める）。
- `TryLock`（M2）は `hub.lock` を `O_CREATE` で開く【読んだ: `internal/state/lock.go`】。運用コマンドの見る所は `ProbeLock` を使い、lock を作らない。`stop` が lock を取る所（見分けのとき）だけは `TryLock` を使う。

### 2.2 `internal/hub`

```go
type RunOptions struct {
	// ... (M1, M2 のまま)

	// Generation is the generation of this hub (Meta.Generation), reported
	// in health. Empty for a hub without a record.
	Generation string

	// OnUpstream is called, when not nil, with what the hub is about to
	// start or started, translated from the upstream package's own value
	// (§2.3): the container name before `docker run`, and the process right
	// after it started. It is called with nil once the stop of the upstream
	// confirmed that nothing is left. Run waits for it. An error before the
	// upstream starts ends Run with PhasePrecondition; an error right after
	// the start makes the upstream package stop what it started (as after a
	// failed start, D37) and ends Run with PhaseUpstream, or PhaseCleanup
	// when that stop could not confirm the end. The phases (and so the exit
	// codes) of a failed record follow judgement C4 (§13.3); only
	// "PhaseCleanup wins when the stop could not confirm the end" is fixed.
	OnUpstream func(u *UpstreamRecord) error

	// OnStopping is called, when not nil, once, at the moment Run decides to
	// stop for a reason of its own (idle, the upstream ended, the owner check
	// failed, serving failed), before anything is logged, with the limit of
	// the stop (StopBudget of the kind). The cli arms the watchdog (§5.1).
	OnStopping func(budget time.Duration)
}

type UpstreamRecord struct {
	PID       int    // 0 before the process starts
	Start     string // the start time of PID, as the owner check reads it
	Container string // docker only
}

// Health gets two fields, added only (the relay decodes with
// json.Unmarshal and ignores unknown fields, and reads at most 4 KiB).
type Health struct {
	// ... (M1, M2 のまま)
	Generation string          `json:"generation,omitempty"`
	Activity   *HealthActivity `json:"activity,omitempty"` // always set by an M3 hub; absent from an older one
}

type HealthActivity struct {
	LastRequest string `json:"last_request"` // RFC 3339 (UTC); "" when no request came since ready
	InFlight    int    `json:"in_flight"`
}
```

- 終了の段（`Phase`）は、いまの `PhaseConfig`、`PhasePrecondition`、`PhaseSecrets`、`PhaseUpstream`、`PhaseListen`、`PhaseRuntime`、`PhaseCleanup` の中で使う（新しい段は足さない）【読んだ: `internal/hub/run.go`】。
- health の `Activity` を構造体の指し示しにしたのは、「M3 より前の hub（欄がない）」と「M3 の hub で、ready の後に要求がない（`last_request` が空）」を分けるため。`time.Time` に `omitempty` を付けても、ゼロの時刻は省かれない【推測。`encoding/json` の `omitempty` は構造体に効かない、という読み】ので、文字列にした。実際に出る JSON は、テストで確かめる（§11.3）。
- idle の見張りは `Run` の中。`idle_timeout` は config から読む。
- `Activity()` は残す（意味は §3.2 に変わる）。

### 2.3 `internal/upstream`

```go
// SpawnInfo is what the upstream package tells its caller right after it
// started a process: the child (exec) or the docker CLI (docker).
type SpawnInfo struct {
	PID   int
	Start string // the start time of PID, as the owner check reads it; "" when it could not be read
}

// In ExecSpec and DockerSpec (or their Options):
//
//	OnSpawn func(SpawnInfo) error
//
// called right after cmd.Start, before the wait for ready. An error makes
// the start fail: what was started is stopped as after a failed start
// (D37), and the error is a *StartError of a new stage StageRecord, or
// wraps ErrLeftBehind when that stop could not confirm the end. The stage
// follows judgement C4; wrapping ErrLeftBehind when the end is not
// confirmed is fixed.

// ProcState is what ProcessStart could observe of a pid.
type ProcState int

const (
	ProcGone       ProcState = iota + 1 // no such process
	ProcRunning                         // a process with that pid; Start is its start time
	ProcZombie                          // exited, not reaped (Linux: state Z)
	ProcUnreadable                      // it may exist, but could not be read (EPERM, short data)
)

// ProcessStart observes pid once. It signals nothing.
func ProcessStart(pid int) (start string, state ProcState, err error)

// BootTime returns when the system started, to tell that a record is older
// than the last boot (every pid of it is gone then).
func BootTime() (time.Time, error)
```

- いまの `StartExec` と `StartDocker` は、ready を待ってから戻り、`cmd.Start` と pid は package の中にある【読んだ: `internal/upstream/exec.go` の `StartExec`、`docker.go`】。起動の直後に記録するには、upstream の package が持つ口が要る（hub の型を upstream が import すると循環する）。hub は `SpawnInfo` を `UpstreamRecord` に写して `OnUpstream` を呼ぶ。
- macOS の `readStamp` は、プロセスがないときと、読めないとき（短いデータなど）を分けない【読んだ: `internal/upstream/owner_darwin.go`】。`ProcessStart` は、分けられないものを `ProcUnreadable` にする（`ProcGone` にしない）。分ける手段（`kill(pid, 0)` の `ESRCH` との組み合わせ）は実装に任せるが、分けられなければ「分からない」の側に倒す。
- 壊す動作（残った子への signal、コンテナの削除）の関数は、C2 の答えで形が決まる。

### 2.4 `internal/procenv`

```go
// CompletePath returns a copy of env in which PATH has each of dirs that is
// not already one of its entries appended at its end, in order (D20). It
// never removes or moves an entry. PATH is the last "PATH=" entry of env, as
// in Get; earlier ones are dropped, as CleanPath does. A missing PATH and an
// empty PATH become the dirs. env is not changed.
func CompletePath(env []string, dirs []string) []string
```

### 2.5 `internal/cli` と `internal/ops`

- `internal/cli`: `ps`、`stop`、`logs`、`doctor` の引数の解釈（README §8 の形。O4 = (d) なら `doctor --start`、L2 = (b) なら `logs --raw` が増える）。`completeDirs`（unexported。既定は `/opt/homebrew/bin`、`/usr/local/bin`）。watchdog の時間（unexported。テストの役が縮める）。
- 引数の組み合わせ: `stop --all` は `<name>` とも `--root` とも組まない（組めば使い方の誤り）。`ps` は引数を取らず、repo を決めない（`git` を実行しない）。`stop`（引数なし）、`stop <name>`、`logs <name>`、`doctor`、`doctor <name>` は repo を決める（`--root` か `git rev-parse`）。`<name>` は `state.ValidName` を通るものだけ（予約名は D65 のとおり、完全一致で断る）。
- `internal/ops`: `PS`、`Stop`、`Logs`、`Doctor`。
- 終了コード: 公開の契約なので、O1（§13.5）。

## 3. idle での終了

### 3.1 前提

- README §6.3 と §11-5 の方針: 応答中のリクエストがなく、最後のリクエストから `idle_timeout` を超えたら、upstream を止めてから終わる。`Mcp-Session-Id` は数えない。本文を受け取っている途中も応答中に数える（D51）【読んだ: README §6.3】。
- **応答中に数えるもの**【読んだ: `internal/hub/server.go` の `forward`、`Activity` のコメント】: 入口の確認を通った `/mcp` の POST、GET、DELETE。入口の確認の後から handler が戻るまで（本文の受け取り、ふつうの応答、SSE の応答の全部）。入口の後に hub の 400、413、502、dial の失敗の 503 で終わった要求も、数えた後。数えないのは health と、入口で断った要求（404、405、415、長さの 413、止まる途中と upstream の終了の後の 503、確認の失敗の 502）。
- relay は GET の SSE を張らない【読んだ: `m2-relay.md` §6.7】が、session を持つ upstream では、終わりに `DELETE` を送る。hub は、同じ socket に来るほかのクライアントの GET も受けて数える（長い GET の SSE を開いたクライアントがあれば、その間 hub は idle にならない）。
- `Drain` は、まず `draining` を立てて応答中の要求を待ち、待ちの期限（`drainTimeout`、5 秒）が過ぎてから、残った要求を取り消し、その接続に読みと書きの締め切り（`drainGrace`、1 秒）を付ける【読んだ: `internal/hub/server.go` の `Drain`、`run.go` の定数】。

### 3.2 「最後のリクエストの時刻」と基準（R2）

- **`last` は、来た時刻と終わった時刻の遅いほう**にする。`forward` の後始末（flight を外すところ、`s.mu` の中）で `s.last = max(s.last, now)` とする。理由: 来た時刻のままだと、長い SSE が閉じた直後に、`inFlight` が 0 で `last` が昔になり、すぐ idle と見なす（M1 §6.3）。
- **idle の基準は `last` と別に持つ:** `base = max(readyAt, last)`。`readyAt` は、`Run` が ready の行を出す直前に `Server` に渡す時刻。`last` のゼロ値（要求がない）をそのまま比べると、要求のない hub が最初の tick で終わる。`Serve` を始めてから ready の行までの間に来た要求は `last` を動かすので、`max` で失われない（`Serve` は ready の行の前に始まる【読んだ: `internal/hub/run.go` の手順 9】）。
- health の `activity.last_request` は `last`（ready の後に要求がなければ空）。基準の `readyAt` は出さない。
- 時刻の比べ方（壁時計か、monotonic か、両方か）は T1（§13.2）。

### 3.3 判定の所、優先、止め方

- **判定の所:** idle は、いまの `Run` の `select`（`ctx.Done()`、`up.Done()`、`srv.checkFailed()`、`served`）に、もう1つの場合として入れる【読んだ: `internal/hub/run.go` の手順 9 の後】。見張りの goroutine は、tick ごとに `Server` の `claimIdle(cutoff)` を呼ぶ: `s.mu` の中で、flight が 0 で `base` が `cutoff` 以前、かつ `draining` でも `failed` でもなければ、`draining` を立てて true を返し、見張りは idle の channel を閉じる。判定（数と時刻を見る）と印（`draining`）が1つの鍵の中なので、その間に要求が入ることはない（入口の判定も同じ鍵の中【読んだ: `forward`】）。
- **優先（どの理由で止まるか）:**
  1. いまの決まりのまま: `select` が目を覚ました時点で、取り消し（signal）、upstream の終了、確認の失敗を、いまの順で決める【読んだ: `run.go` の `canceled`、`upstreamGone`、`checkFailed`】。idle は、そのどれでもないときだけ。
  2. idle に決めた後でも、プロセスが終わる前に確認の失敗が latch されたこと（`srv.checkFailed()` が閉じた、または `up.Err()` が `ErrNotVerified`）が見えたら、**確認の失敗が勝つ**: 印 (iii) の固定の行を出し、終了コード 3（D56）。理由: `claimIdle` の後も、使い終わった要求のために transport が始めた dial が残りうる（`DialContext` のコメント【読んだ: `server.go`】）。M2 の口 (iii) は「確認で止まった hub を起動し直さない」ための印で、idle の印に隠されてはいけない。この重なりは、テストで確かめる（§11.3。「両方の行が出ない」とは決めない）。
  3. idle に決めた後に、upstream が自分で終わった（確認の失敗でない）場合は、idle のまま（止めようとしていたものが先に終わった）。取り消しが upstream の終了に勝つ、いまの決まり【読んだ: `run.go` のコメント】と同じ考え。
  4. 後始末が残りを確かめられなければ、いつも `PhaseCleanup`（4）が勝つ（D30。`finish` のまま）。
- **止め方の順番は I1（§13.1）。** どちらの案でも残ること: 印を立ててから listener を閉じるまでの間に来た新しい接続の要求は、503 `shutting_down` を受け、relay は送り直さない【読んだ: `m2-relay.md` §7.1 の表、`proxy.go` の送り直しの条件（書けなかった、`upstream_exited`）】。使い回した接続に書き切った後に閉じられた要求は、その要求の失敗（`response_incomplete`）になる。flight が 0 でも、`http.Server` が受けた接続の全部が終わったとは限らない（ヘッダを読んでいる途中の接続は、`Shutdown` が待つ側）【推測: `net/http` の `Shutdown` は、idle でない接続を待つ】。
- listener を閉じた後に来た接続は、dial が失敗し（socket がない）、relay の起動し直しの経路に入る（lock が空くのを、起動の待ちの上限まで待つ【読んだ: `internal/relay/start.go` の `start`】）。
- 終了コードは I2（§13.1）。

### 3.4 idle の終わりの固定の行

- hub は、idle で止めるとき、`level=INFO` の固定の行 `msg="stopping the hub because it was idle"` を1行出す。値は別の欄（`idle_timeout=30m0s`）。upstream が決められるバイト列は入らない。
- **この行は「止めるつもり」の印で、「きれいに終わった」の証拠ではない。** この後に、後始末の失敗、watchdog、kill -9 がありうる。relay の口がこの行を根拠に使うことはしない（I3 の (b) は、別の「終わった」の行を使う形で書いた）。

### 3.5 本文の読みの期限（付けるかは I4）

付ける場合の形:

- `readBody` の前に読みの期限（案は 60 秒）を付け、読み終えたら外す。**期限の付け外しは `s.mu` の中で行い、`Drain` が締め切りを付けた後の flight には触らない**（flight に「`Drain` が締め切りを付けた」印を持たせる。`Drain` は締め切りを `s.mu` の中で付ける【読んだ: `Drain`】）。付ける時点ですでに `draining` なら、付けない（`Drain` の締め切りに任せる）。
- 期限に当たったら、upstream を呼ばずに、400（`X-Relay-Error: bad_request`。D51 の「本文を読めなかったとき」と同じ code）を書いてみて（書き込みにも短い期限を付ける。これも `s.mu` の中で、`Drain` の印を見てから）、接続を閉じる。相手が読んでいなければ届かない（D51 の 400 との違い）。`Drain` の取り消しで読めなかった場合は、いまの応答（503）のまま。WARN の固定の行 `msg="the request body was not received in time"` を出す（本文は出さない）。
- relay は本文をメモリから書き切る（上限 64 MiB）ので、この期限に当たらない見込み【推測。64 MiB を unix socket に書く時間は測っていない】。当たれば、`bad_request` は送り直さない error として host に返る【読んだ: `m2-relay.md` §7.1 の表】。
- 効き目の限り: 本文の途中で止まったクライアントが、hub を idle にさせないことは防ぐ。開いたままの応答（長い SSE、GET の SSE）は、いまのまま応答中に数えるので、idle を止め続けうる。`idle_timeout` が token の寿命の絶対の上限になるわけではない。

### 3.6 relay から見た idle の終了（K1 と K1b）

- idle で hub が終わった後、relay は次の要求で hub を必要とする。そのときの relay の動き【読んだ: `internal/relay/start.go` の `start`、`underLock`、`relay.go` の `respawnGate`、`proxy.go`】:
  - **使い回す:** 記録の socket に、ほかの relay がすでに起動した新しい hub が答えれば、その relay はそれを使う。lock を取った後にも、起動の失敗の記録と health をもう一度見て、使える hub があれば使う。**どちらも、起動し直しの口（`respawnGate`）を通らない**（口は、使える hub がなく、起動する直前に聞かれる）。
  - **起動を断る:** 使える hub がなく、自分が起動する番になったときだけ、口が聞かれる。session を持つ relay はそこで KindLost（終了コード 3）。
  - **session を失う:** session を持つ relay が、ほかの relay の起動した新しい hub を使い回すと、古い `Mcp-Session-Id` を送り、upstream が印のない 404 を返せば、KindLost で終わる【読んだ: `proxy.go` の 404 の扱い】。
  - **承認:** 出るのは、新しい hub が `op://` の参照を実際に解決するときだけ。使い回した relay には出ない。
- github-mcp-server は stateless なので、session の場合は当たらない（README §4.4）。
- **K1b の数え方:** いまの relay は、最初の起動でなければ、理由を分けずに数える。記録が上限（3）以上なら断るので、窓（10 分）の中で記録された起動し直しが3回あった後の、4回目の起動し直しが断られる【読んだ: `respawnGate` の `n >= limit`、README §6.3 の 3】。**土台は「数える（いまのまま。D64）」。** idle での終了が窓の中に3回入るには、各回の間に `idle_timeout` 以上の無活動が要るので、`idle_timeout` が 10 分 / 3（約 3 分 20 秒）より短いときだけ起きる。外す案は I3（§13.1）。

### 3.7 `idle_timeout` の下限

- 下限は置かない（README §5.2 の「正の値」のまま）。とても短い値は、relay の最初の要求の前に hub が終わり、起動し直しを繰り返しうる（K1b を数えるいまの形なら、上限で止まる）。README §5.2 に「数分より短い値は勧めない」の注意を足す案（§16）。
- テストは、この自由を使って、config に短い値を書く（§11）。

## 4. kill -9 の後に残った upstream の掃除

### 4.0 安全の土台（オーケストレーターの決まり）

**その動作の時点で、相手が自分のもの（この state dir の hub が起動した upstream、この state dir の hub）だと確かめられないなら、signal を送らず、消さず、「分からない」と報告する。** pid、pgid、開始時刻、コンテナの名前や label、health の `pid`、`meta.json` の中身は、どれも、それだけでは、その時点の相手を保証しない（見たときと動くときの間に、相手が終わって、番号や名前が使い回されうる）。

壊す動作ごとに、仕組みの案と「何もせずに知らせる」案を並べる。どれを採るかは、C2（残った upstream）と S1（`stop`）。

| 壊す動作 | その時点で確かめられる仕組みの案 | 何もせずに知らせる案 |
|---|---|---|
| 残った exec の子への signal | Linux: プロセスを指す handle（pidfd）を開いてから開始時刻を確かめ、その handle で送る。handle は開いたプロセスを指し続けるので、間の使い回しに当たらない【推測。Go 1.23 以降の `os.FindProcess` が Linux で pidfd を使う、という記憶による。確かめていない】。group（`-pgid`）への signal は、この形で結びつけられないので、頭の子だけに送る。macOS: 同じ手段がないので、確かめられない | `ps` と `doctor` が、記録の pid と、いま見えるもの（§4.4 の分類）を出し、利用者が自分で止める |
| 残ったコンテナの削除 | 名前でなく、変わらない識別子（コンテナの ID。64 桁の16進）で消す。ID は `docker run --cidfile` で、作られた時に state dir に書かせる（`docker run` の引数が1つ増える。D50 の決まり（名前と label）に足す形）。消すときは、起動のときと同じ daemon に対して（それを確かめる手段と、そのために何を記録するかも、この案の一部。`DOCKER_HOST` は利用者名とホストを含みうるので、そのままは記録しない）、ID と2つの label が合うことを確かめてから、ID で消す。CLI が生きていれば、後からコンテナを作りうるので、CLI がもういないと確かめられるまで「分からない」 | `doctor` が、記録の名前と label で見つけたものを出し、利用者が自分で消す |
| `stop` の hub への停止の求め | hub の socket に「止まれ」の要求を送り、hub が自分に signal を送る（socket に答えるのは、その時点の hub そのもの。pid を介さない）。hub が受けるパスを `/mcp` と `/_relay/health` に限る D21 を変える。Linux だけなら pidfd も | `stop` が、確かめた health の `pid` と世代を出し、利用者が自分で SIGTERM を送る |
| watchdog の終了 | 自分のプロセスなので、確かめは要らない | — |
| state dir の中のファイルの書き換え（`meta.json`、`hub.log` の名前の変更、stale な socket の削除） | lock を自分が持っている間だけ行う（M2 と同じ）。lock を持つ者は、この state dir に1人だけなので、lock を持つことが、その時点の確かめになる（ほかに書き換える者がいない） | 要らない（確かめられる）。名前の変更をしない案は L1 |

- 前の版の「pid と開始時刻が同じなら、group に SIGTERM、待って SIGKILL」「pgid が違えば pid にだけ送る」「health の key が合えば `pid` に送る」は、この決まりに反するので取り下げた。label だけで見つけたコンテナを消すことも、この決まりで行わない（§4.5）。
- この決まりで、M3 の完了条件の「残った upstream も消える」が狭まる（§4.6）。受け入れるかは K1。

### 4.1 何が残るか

- **hub が ready の前に kill -9 された場合:** 起動した relay は、lock の同じ open file description を、ready（か失敗の記録）まで持っている【読んだ: `internal/relay/start.go` の `ready`、`failed`、`timedOut`（それぞれの最後に relay の fd を閉じる）、`internal/state/lock.go`】。そのため、lock は relay が自分の fd を閉じるまで空かない。relay は hub の終わりを見て、起動の失敗を記録し（D63）、stale な socket を消してから lock を放す。
- **ready の後に kill -9 された場合:** lock は kernel が放し（hub だけが持っている）、socket のファイルは残る（次の relay が stale として消す。M2）【読んだ: README §6.2】。
- **exec:** 子は `Setsid` で自分の session と group を持つ（pgid = sid = 子の pid）【読んだ: `exec.go`】。親（hub）が kill されても子は残り、親は pid 1 になった【読んだ: `m2-owner-check.md` §7.2 の改訂の実測。`dev` コンテナと Mac の、そのテストの形での観察】。stdout と stderr の pipe の読み手（hub）がいないので、書いた時点で SIGPIPE か EPIPE を受ける【推測】。
- **token を持っているか:** ヘッダで注入する形（`[inject.headers]`）では、upstream 自身は secret を持たない【読んだ: README §7 の「upstream の port」の行】。残った upstream が token を持つのは、`[inject.env]` で secret を環境に入れた場合（README §7 の「docker への環境変数」の行）。どちらでも、残った upstream は port を持ち、そこに来た要求に答えうる。
- **docker:** `docker run` の CLI は hub の session の中の自分の group にいる（`Setpgid`）【読んだ: `docker.go`】。コンテナは CLI と別に動き続け、port を公開したまま残る（M1 §6.3）。CLI が生きている間は、コンテナを作る途中でありうる（作るのが hub の kill の後になりうる）【推測】。
- **前景の hub（手で起動したもの）:** 記録を書かない（§4.2）ので、残ったものは、この設計では見つからない。

### 4.2 記録（`meta.json`）

- 手がかりは、hub が state dir に書く `meta.json`（§2.1）。`hub.log` は使わない。理由: ログは世代交代（§7）で消え、runtime の出力のような形のない行も混ざり、exec の子の開始時刻もない。docker の名前と CLI の pid は `docker run started` の行にある【読んだ: `docker.go`】が、上の理由で、根拠にはしない。
- **書く者:** relay が `--lock-fd` と `--state-dir` を渡して起動した hub の cli の入口。`--lock-fd` だけの起動（M2 の relay、`internal/cli/hub_relay_test.go` の lock の引き渡しのテスト）は、いまのまま動き、記録を書かない【読んだ: `hub_relay_test.go`、`internal/relay/hubrole_test.go`（知らないフラグを断るテスト用の hub）】。
- **版の組み合わせ:** relay は hub として自分の実行ファイル（`os.Executable()`）を起動する【読んだ: `start.go` の `spawn`】ので、新しい relay が起動する hub は、ふつう新しい版。古い relay（M2）が新しい版を起動すると、`--lock-fd` だけの起動になり、記録は書かれない。新しい relay が古い版を起動するのは、動いている間に古い版へ戻したときくらいで【推測。macOS の `os.Executable` が、link を解いたパスと解かないパスのどちらを返すかは確かめていない】、古い hub は `--state-dir` を知らずに使い方の誤り（1）で終わり、relay は前提の誤り（1）を返す。扱いは C1。
- **state dir と結びつける:** hub は `--state-dir` を `state.Lookup` 相当で開き（作らない）、`--lock-fd` の file と `<state-dir>/hub.lock` が同じもの（dev と inode）であること、ディレクトリの名前が `--key` であることを確かめる。違えば、何も起動せずに 1。`meta.json` には `key` と `state_dir` を書き、読む側は、それが開いた state dir と合わなければ使わない（§2.1 の `ReadMeta`）。
- **kind を知る所:** cli は、検証した標準入力の config のバイト列（`--config-stdin`。relay はいつもこれで渡す）を `config.Parse` で読み、kind を知る。`hub.Run` に渡すのと同じバイト列なので、config のファイルを読み直さない【読んだ: `internal/cli/hub.go`（いまは `hub.Run` が計画を作る）】。
- **世代:** 起動ごとに乱数の `generation`（32 桁の16進）を作り、`meta.json` と health（`RunOptions.Generation`）に入れる。`stop` と `ps` が、「記録の hub」と「いま答えた hub」が同じ起動のものかを見分けるため。
- **書く時:**
  1. lock と state dir を確かめた直後に、前の記録を読む（§4.3 の見分けに使う）。
  2. 新しい記録（`upstream` なし）を書く。前の記録の `upstream`（あれば）と `leftovers` は、見分けずに、新しい記録の `leftovers` に写す（前の記録を上書きしても、残りの手がかりが消えないように。起動が ready の前に失敗しても、手がかりは記録に残る）。ここまでは secret の解決の前。
  3. docker: `docker run` の前に `upstream.container`（D50 の名前。hub が決める【読んだ: `run_docker.go` の `containerName`】）を書く。exec と docker の CLI: upstream の package の `OnSpawn`（§2.3）を受けて、`upstream.process` を書く。
  4. `Upstream.Stop` が「何も残っていない」と確かめたら、`upstream` を外す（`OnUpstream(nil)`）。
  5. hub が終わっても `meta.json` は消さない（引数なしの `stop` と `logs` が、config を直した後の古い hub を、root と名前で見つけるのに使う。`ps` の表示は O2）。
- **`leftovers` の項目を外す時:** 見分け（§4.4。C3 の答えの所で行う）の結果で、exec の子か docker の CLI が「もういない」になった項目と、docker のコンテナで、いまの環境の daemon の `docker ps` が空だった項目（「いまの daemon には見えない」と1回知らせてから外す。別の daemon にはまだありうることを、その行に書く）。外すのは、lock を持つ者（hub か `stop`）が記録を書き直すときだけ。数が `MaxLeftovers` を超えたら、古いものから外し、WARN の行で知らせる。壊す動作はしない（C2 = (a) のとき）。これは記録の整理で、§4.0 の「消す」（相手に対する壊す動作）ではない。
- **書けなかったときの終了コード:** C4。起動の後の失敗で、upstream の package が止めたものを確かめられなければ、いつも `PhaseCleanup`（4）が勝つことは変えない（D30）。

### 4.3 担い手と時期

- 前の記録の見分け（§4.4）を、どこで、いつ行うかは C3。壊す動作をするか（C2）と、見分けの結果で起動を断るか（C4）に依る。
- relay は見分けない（いまの境界のまま）。

### 4.4 見分け（壊す動作の前に、いつも行う）

記録の各々を、次のどれかに分ける。壊す動作をするかは C2。どの場合も、分けた結果を `hub.log`（次の hub）か stdout（コマンド）に出す。

**exec の子（記録の `process`）:**

- 記録の `started` が、いまの OS の起動（`BootTime`）より前なら「もういない」（起動し直した後は、記録のどの pid も別物）。
- `ProcessStart(pid)` が `ProcGone` なら「もういない」。
- `ProcRunning` で、開始時刻が記録と違えば「もういない」（pid が使い回された。記録のプロセスはもう終わった）。ただし、その子が作った group の残り（孫）は分からない（下）。
- `ProcRunning` で、開始時刻が記録と同じなら「残っている（見たとき）」。pgid が pid と違えば「分からない」（`Setsid` の子は session の頭なので、pgid は pid のはず。違えば、記録と違うものを見ている）。
- `ProcZombie` なら、頭は終わっている。group の残りは分からないので「分からない」。
- `ProcUnreadable` なら「分からない」。
- **group の残り:** 頭がいないのに、同じ group の孫が残る場合は、確かめる手段（group の全員の持ち主と開始時刻を、それぞれの時点で結びつける手段）がないので「分からない」。

**コンテナ（記録の `container`）:**

- いまの環境の daemon に `docker ps -a --filter name=^<name>$ --filter label=mcp-repo-relay.key=<key> --filter label=mcp-repo-relay.server=<name> --format {{.ID}} {{.Names}}` を問い合わせる（上限は `upstream.DockerCommandTimeout`、10 秒）。コマンドが失敗した、出力が切れた、形が合わない、2つ以上出た、は「分からない」。1つなら「残っている（見たとき）」。
- **空でも「分からない」:** `meta.json` は daemon を記録しない（§2.1）ので、起動のときと同じ daemon に問い合わせたとは言えない（`DOCKER_HOST` や `DOCKER_CONTEXT` が変わっていれば、別の daemon で作られたものは見えない）。CLI が生きていれば、後から作りうることもある。daemon を確かめる手段を入れるかは C2 で、入れた場合に限り、空で、CLI がもういないと確かめられたときを「もういない」にする。
- 同じ key は、別の state home の hub でも使われうる（D75 の理由と同じ）。名前の乱数の部分が重なることも、D50 で受け入れている（2^-32）。そのため、名前と label が合っても、その時点で自分のものとは言えない（§4.0）。

**docker の CLI（記録の `process`）:** exec の子と同じ分け方。

### 4.5 label だけで見つかるコンテナ

- key の label だけで探して消すことはしない（§4.0 の決まり）。同じ key のコンテナが、別の state dir の hub（`XDG_STATE_HOME` が違う環境）のものでも、`--key` を付けて手で起動した hub のもの（同じ key の label を持つ【読んだ: `run_docker.go` の `containerLabels`】）でもありうる。どちらも、lock では見分けられない。
- `doctor` が `docker ps --filter label=mcp-repo-relay.key=<key>` で見つけ、記録にない名前を出す。案内の文は「別の state dir の hub か、手で起動した hub のものでありうる。その key の hub がどこにも動いていないことを確かめてから `docker rm -f <name>` で消す」。

### 4.6 完了条件との関係（狭まる場合）

§4.0 の決まりと §4.4 の見分けのもとで、「残った upstream が消える」が成り立たない場合を並べる。受け入れるかは K1。

| 場合 | 何が起きるか |
|---|---|
| exec の子が起動してから記録を書くまでに、hub が kill -9 された | 記録がないので、見つからない。`OnSpawn` は `cmd.Start` の直後なので、間は短い【推測】 |
| 頭の子が終わり、孫だけが残った | 「分からない」 |
| macOS の exec の子（§4.0 で、確かめる仕組みがない） | 「残っている（見たとき）」と知らせるだけ |
| C2 で「何もせずに知らせる」を採った場合の、全部の残り | 知らせるだけ |
| `docker run` の CLI が生きている、daemon を確かめられない | 「分からない」 |
| 前景の hub、`--lock-fd` だけで起動した hub（M2 の relay） | 記録がない |
| M3 より前の hub が残したもの | 記録がない。docker は `doctor` の label の案内で見つかる。exec は見つからない |
| 記録が読めない、形が違う（`ReadMeta` が断った） | 使わない（ファイルは残し、`doctor` が出す） |

## 5. 停止の強制（watchdog）と SIGHUP

### 5.1 watchdog

- hub の側の形（S3 の案 (a)）: 止め始めてから `StopBudget(kind)` + 5 秒たっても終わらなければ、何も書かずに終了コード 4 で終わる。**4 の意味は「後始末を終えられなかった。何が残ったかは分からない」**で、残りを回収できることは意味しない。
- **始める所（どれも、ログや後始末で止まりうる処理より前）:**
  1. 最初の停止の signal: cli の `stopOnSignals` が `ctx` を取り消す直前【読んだ: `internal/cli/hub.go`】。
  2. hub が自分で止めると決めた時: `Run` の `select` の後、ログより前に `OnStopping`（§2.2）。idle、upstream の終了、確認の失敗、`Serve` の失敗のどれでも。
  3. 起動の途中の失敗: `StartExec` と `StartDocker` は、失敗すると `Run` に戻る前に自分の中で後始末を始める【読んだ: `exec.go`、`docker.go`】。運転中の確認の失敗も、upstream の latch の中で止め始める。これらは、いまの上限（D37）で区切られているが、ログの書き込みでは止まりうる。ここで始めるには、upstream の package に「止め始めた」を知らせる口が要る。入れるかは S3。
- signal が config を読む前に来て kind が分からなければ、docker の上限（大きいほう）を使う。
- **回収の限り:** 前景の hub は記録を書かないので、watchdog で終わった後に残ったものは、見つからない。記録の途中で終わった hub（§4.6 の1行目）も同じ。socket は、`Shutdown` の前なら残り（次の relay が stale として消す）、後なら消えている。`meta.json` の `upstream` が残っていれば、次の hub か `stop` か `doctor` が見分けて知らせる（§4.4）。
- 5 秒の根拠: 各手順の上限に当たって次に進むまでの遅れの余裕。relay は `StopBudget` + 2 秒（`stopBudgetMargin`）を使う【読んだ: `internal/cli/relay.go`】。watchdog はそれより遅く、`stop` はさらに遅く（+10 秒）する。
- `stop` の側の時間切れの扱いは S4。

### 5.2 切り離した hub の SIGHUP

- relay が起動した hub は `Setsid` で制御端末を持たない【読んだ: `start.go` の `spawn`】ので、端末からの SIGHUP は来ない。来るのは、ほかのプロセスが送ったとき。切り離しは、送り手が誰かも、その意図も教えない。
- 扱いは S5。

## 6. 運用コマンド

### 6.1 共通

- **環境:** `procenv.CompletePath(os.Environ(), completeDirs)`（§8）を1回作り、`CleanPath` を通してから使う。Docker のコマンドも、この環境で探して実行する。
- **state home:** `state.Home(env)` の1つだけ。`--all` も、その state home の中だけ（別の `XDG_STATE_HOME` の hub は見えない）。
- **一覧:** `state.List`（`<Home>/mcp-repo-relay` の下だけ。祖先の確かめは `Open` と同じ）。1つの state dir の誤り（読めない、消えた、記録が壊れている）は、その行の「分からない」として出し、ほかの state dir は続ける。`<Home>/mcp-repo-relay` がなければ、何もない。
- **対象の選び方:** `meta.json` の `root` と `name` で選ぶ。`meta.json` のない state dir（M3 より前の hub、`--lock-fd` だけで起動した hub）は、今の config から計算した key と一致するときだけ対象にし、「記録なし」と出す（config を直した後の、記録のない古い hub は見つからない）。
- **生死:** `ProbeLock`（作らない）。`LockFree` なら hub はいない。`LockBusy` なら、hub か、起動の途中か失敗の記録の途中の relay が持っている（どちらかは health で見る）。`LockMissing` は「起動されたことがない、または途中」。lock のエラーは、取り合いと区別して「分からない」にする（README §12 の M3）。`ProbeLock` が lock を一瞬持つ間に relay が来ると、その relay は「待っている」の行を1回出して、次の問い合わせで進む【読んだ: `start.go` の `start`】。
- **socket:** relay と同じ決まりで見つける（記録の `socket-path` か `hub.sock`。D72、D75。`state.(*Dir).SocketPath` を使う）【読んだ: `internal/state/socket.go`】。記録が別の場所を指していて確かめに通らなければ、その state dir は「分からない」。
- **health:** 答えの `key` がその state dir の key と同じで、`generation` が記録と同じなら「記録の hub」。`generation` がなければ「記録のない hub（古い版）」。違えば「別の世代」。
- どのコマンドも `hub.lock` を消さず、作らない（見分けの lock を取る `stop` を除き、`TryLock` を使わない）。

### 6.2 `ps`

- 入力: 引数なし。repo を決めない（`git` を実行しない）。Docker に問い合わせない。
- 出力（stdout。1行に1つの state dir）: `KEY`、`REPO`、`SERVER`、`STATE`、`STARTED`、`LAST REQUEST`、`UPSTREAM`。
  - `STATE`: `running`（lock が持たれ、health が `ok` で記録の世代）、`stopping`（health が 503）、`starting`（lock が持たれ、health が答えない）、`other`（health が別の世代か、記録がない）、`left`（lock が空き、記録に `upstream` か `leftovers` がある）、`unknown`（§6.1 の誤り）。
  - `LAST REQUEST`: health の `activity.last_request`。`activity` がない（古い版）なら `?`、空なら `-`。
  - `UPSTREAM`: 記録から（`exec pid=<pid>` か `docker <name>`）。
  - 残り: 記録の `leftovers`（と、lock が空いているときの `upstream`）を、state dir の行の下に1つずつ字下げして出す。exec の子と docker の CLI は、`ProcessStart` で見分けた結果（§4.4。ローカルの読みだけ）を添える。コンテナは Docker に問い合わせないので「確かめていない（`doctor` で確かめる）」と添える。動いている hub（`running`）の state dir にも、前の hub の残りがあれば出す。
- 止まった hub（lock が空き、記録に `upstream` がない）を出すかは O2。
- 表示する欄は、§10.2 の決まりで、記録の値を確かめてから、制御文字を逃がして1行に収める。
- 終了コードは O1。`ps` は何も消さず、signal も送らない。

### 6.3 `stop`

- 入力: `stop`（今いる repo の全部の hub）、`stop <name>`（今いる repo のその server。config を直して key が変わった古い hub も、記録の `root` と `name` で含まれる）、`--root <dir>`、`--all`（state home の全部）。
- **世代で考える:** 入口で、対象の state dir ごとに「止める世代」を決める（記録の `generation` と、health が同じ世代を答えたこと）。以後の判断は、その世代についてだけ行う。
- 手順（state dir ごと。複数は並べて行う）:
  1. `ProbeLock`。`LockFree` なら、`TryLock` で lock を取り、記録を読み直し、`upstream` と `leftovers` に §4.4 の見分けを行い、結果を出し、§4.2 の決まりで項目を外して記録を書き直し、lock を放す（壊す動作は C2）。
  2. `LockBusy` なら、health を聞く。答えなければ、lock と health を交互に見ながら待つ（起動の途中の hub は、secret の解決の間、socket を持たない）。待つ長さは S2（記録の `start_budget`。記録がなければ docker の既定の 140 秒）。その間に lock が空けば 1 へ。答えないまま時間切れなら「起動の途中か、答えない」。
  3. health が答えたら、§6.1 の見分け。「記録の hub」なら、止める世代はそれ。「記録のない hub」「別の世代」なら、§4.0 の決まりで「確かめられない」と出す（扱いは C5）。
  4. 止める世代に、停止を求める（仕組みは S1。何もしない案なら、ここで pid と世代を出して終わる）。
  5. 待つ: `ProbeLock` を 200ms ごとに、`StopBudget(kind)` + 10 秒まで（exec 38 秒、docker 58 秒）。空いたら `TryLock` で取り、**記録を読み直し、`generation` が止める世代と同じなら**「止まった」として §4.4 の見分けへ。違えば（間にほかの relay が新しい hub を起動して終わった、など）「止めた世代は終わった。別の世代の記録がある」と出す。
  6. 待つ間に lock が持たれたまま health が別の世代を答えたら、「止めた世代は終わり、新しい hub が動いている」と出す（新しい hub は止めない）。
  7. 時間切れなら「まだ止まっていない」と出す（その後は S4）。
- **結果の種類:** 止まった（残りなし）、止まった（残りの見分けの結果つき）、動いていなかった、新しい世代が動いている、起動の途中か答えない、確かめられない、時間切れ。終了コードへのまとめ方は O1。
- 出力: state dir ごとに1行（stderr。固定の形。表示する値は §10.2 で逃がす）。
- `stop` の後も、host の relay は次の要求で hub を起動し直す（K1）。`stop` は「いまの token を捨てる」ためのもので、次の利用を止めない（README §7 の表）。

### 6.4 `logs`

- 入力: `logs <name> [--root <dir>] [-f]`（L2 = (b) なら `--raw` が増える）。
- **対象:** O3。どれを選んだか（key）を stderr に1行出す。
- 読み: `state.OpenPrivate`（§2.1）。`-f` は 200ms ごとに大きさを見て、増えた分を書く。`hub.log` の名前が別のファイルを指すようになったら（inode が変わったら。§7）、新しいほうを開き直す。SIGINT、SIGTERM で終わる。
- 何を出すかは L2。

### 6.5 消すもの

- M3 のどのコマンドも、`hub.lock` と state dir を消さない。README §12 の M3 は「state dir ごと消すのは、lock が取れたときだけ」と条件を決めているが、M3 には消す場面を作らない。消すコマンドが要るとなったら、その条件で足す（§15.4）。
- `respawns`: いまの案内（relay の stderr の「数え直すには消す」）のまま。消すコマンドは作らない。

### 6.6 `doctor`

- 入力: `doctor`（今いる repo の `.config/mcp-repo-relay/` の全部の server）、`doctor <name>`（その server）。O4 = (d) なら `--start` が増える。
- **既定で行うこと（副作用）:** `git rev-parse`（repo を決める。いまの上限 `gitTimeout`、10 秒）、`docker image inspect <image>`（docker の server。pull しない）、`docker ps --filter label=...`（docker の server。§4.5）、exec の server があれば持ち主の確認の自己試験（`upstream.CheckOwnerSupport`。`127.0.0.1` に listener を3つ開いて閉じる。**ほかのプロセスを起動する前に呼ぶ**。起動した直後のプロセスが fd を持つと、誤って失敗するため【読んだ: `upstream.go` のコメント】）。Docker のコマンドには、それぞれ上限（`upstream.DockerCommandTimeout`、10 秒）を付ける。`op` は実行しない。secret を解決しない。upstream を起動しない。
- 確かめること（1つにつき1行。結果と固定の文。結果は `ok`、`warn`、`error` のどれか）:
  1. `git`、`docker` が補った PATH で見つかるか（`procenv.LookPath`）。`op` は、`op://` の参照を使う server があるときだけ、見つからなければ `error`（使わなければ出さない）。
  2. config: 読めるか、構文と値（`config.Parse` の error の行）、server 名が使えるか（`state.ValidName`）、`.config/mcp-repo-relay/` に予約名（`state.Reserved`）の `.toml` があれば `warn`（`m2-relay.md` §3.5）。
  3. exec: `command` が見つかるか、持ち主の確認が働くか。
  4. docker: image があるか。
  5. state dir と socket（U2）: state home と state dir の持ち主と mode（作らずに）。`hub.sock` が上限に収まるか。収まらなければ、代わりの置き場所（D72、D75）を、relay と同じ決まりで、作らずに確かめ、使えなければ `error`。記録の `socket-path` があれば、その確かめ。
  6. 残り: 記録の `leftovers`（いつも）と、lock が空いているときの記録の `upstream` → §4.4 の見分けの結果（`warn`）。`doctor` は記録を書き直さない（項目を外すのは lock を持つ者だけ。§4.2）。docker の server で、key の label のコンテナのうち記録にない名前 → §4.5 の文（`warn`）。記録が読めない（`ReadMeta` が断った）→ その旨（`warn`）。
- 出力: stdout。§10.2 の決まり。
- 何も消さない。lock は `ProbeLock` で一瞬だけ持つ。

## 7. `hub.log` の大きさ

世代交代をするかは L1。する場合に、いまの2つの決まりを壊さない形を先に決めた。

### 7.1 いまの読み手

- **起動の失敗の写し**（`hubLogLines`）: その起動の範囲（起動のときの大きさから、終わりを見た時の大きさまで）の全部を読み、写す行の条件に合う最後の行を、50 行、16 KiB まで写す【読んだ: `start.go` の `maxCopiedLines`、`maxCopiedBytes`、`hubLogLines`】。
- **口 (iii)**（`stoppedNotVerified`）: 最後の 64 KiB を読み、最後の ready の行より後を見る（ready の行がなければ読んだ全部）【読んだ: `relay.go`】。
- **写しの順番:** relay は、終わりの大きさを見て、**lock を放してから**、`hub.log` を名前で開き直して写す【読んだ: `start.go` の `failed`、`timedOut`】。

### 7.2 壊さない形（世代交代をする場合）

1. **写しは、起動のときに開いた fd から読む:** relay は `spawn` で `hub.log` を追記で開いている（hub の stdout と stderr になる fd）。それを閉じずに持ち、失敗の写しはその fd から位置を指定して読む（名前で開き直さない）。lock を放した後に、ほかの relay が名前を変えても、写す範囲は同じファイルの中にある。これは世代交代をしなくても無害な直し（P2 に入れる）。
2. **印があるときは名前を変えない:** 名前を変えるのは、relay が lock を持ち、hub を起動する直前（口の後）だけ。そのとき、口 (iii) と同じ読み方で、最後の ready の行より後に印の行があれば、名前を変えない。これで、口が `hub.log.1` を読む必要がなくなり、古い `.1` の印が新しい世代に混ざることもない。
3. 動いている hub の書き手は、lock を持っている間は名前の変更に会わない（変えるのは、lock を取った relay だけ）。hub の fd は、名前が変わっても同じファイルを指す（D62 の fd の引き渡しと同じ）。
4. 閾値（案は 10 MiB）は名前を変えるきっかけで、ディスクの上限ではない（1つの hub の寿命の間は増え続ける）。

## 8. PATH の補完（D20）

### 8.1 形

- `procenv.CompletePath(env, dirs)`（§2.4）を足す。PATH の要素を足すだけで、除かない（除くのは `CleanPath`。D29）。複数の `PATH=` があれば最後のもの（`Get` と同じ）を使い、前のものは落とす（`CleanPath` と同じ）。PATH がない、空、はどちらも補うフォルダだけになる。
- **適用する場所（H1 の案 (a)）:** cli の入口で、自分が使い、子に渡す環境を1回組み立てる。relay（`relayMain` の `env := os.Environ()` の所）、hub（`runHub` の `RunOptions.Env`）、運用コマンド。自分のプロセスの環境（`os.Setenv`）は書き換えない。D20 は、補うのは「relay と hub 自身のプロセスの PATH」とし、形は M3 で決めるとしている【読んだ: README D20、D29】。いまのコードは、解決も子への受け渡しも明示の環境で行う（D29、M1 §2.1）ので、組み立てた環境が、自分のプロセスの PATH を補ったのと同じ働きをする。
- relay は補った環境を hub に渡すので、hub の補完は何も足さない（重ならない）。
- hub は、足したフォルダをログに1行出す（固定のフォルダ名。`CleanPath` の行と並ぶ）。

### 8.2 帰結

- relay の `git` の解決も補った PATH になる（M2-7）。末尾に足すので、狭い PATH にも `/usr/bin/git` があれば、そちらが先（D20 の引き換えのまま）。
- `PATH=`（空）や PATH がない環境: hub と relay 自身の解決（`LookPath`）は、もとから空と相対の要素を使わず、cwd を探さない【読んだ: `procenv.go`】。cwd を探したのは `PATH=` を受けた子の側（M1 §11.2）。補完の後は、子に渡す PATH が補うフォルダを持つので、空でなくなる。
- exec の `[inject.env]` に `PATH` を書いた場合、それは子に渡す前に除く処理（D38）を通るだけで、補完は当てない。すべての要素が除かれれば、子の PATH はいまのまま空になりうる（`command` の解決は hub の PATH で行う）。

### 8.3 テストの差し替えの口

- 補うフォルダは `internal/cli` の unexported な変数 `completeDirs`（既定は `/opt/homebrew/bin`、`/usr/local/bin`）。`internal/cli` の `TestMain` が、どの役でも最初に空にする（この Mac の `/opt/homebrew/bin` の本物の `op` に届かないため。D20 の理由）【読んだ: `internal/cli/main_test.go` がある】。補完そのものを確かめるテストは §11.5。
- `procenv.CompletePath` は、渡された引数だけを読む関数なので、表のテストで確かめる。

## 9. M2 から来た見直しの候補

### 9.1 扱わないもの（理由）

| # | 候補 | 扱い | 理由 |
|---|---|---|---|
| M2-9 | 起動の失敗のとき、読みの goroutine が持つ1行に error が返らない | 扱わない | 起きるのは、hub を起動している間に待ち行列がいっぱい（1024 行か 64 MiB）になり、中継が1行、読みの goroutine がもう1行を持った状態で起動が失敗した場合【読んだ: `m2-relay.md` §16】。その行は答えの要る要求でありうる。M2 の理由（本物の host は、`initialize` の答えの前に、それほど多くの要求を送らない）のまま、扱わない。M3 の変更で起きやすくならない |
| M2-10 | 4xx の batch に別の POST の `id` が混ざると、2回答えうる | 扱わない | 起きるのは、upstream が、まだ待っている別の POST の `id` への error を、ある POST の 4xx の答えに入れた場合【読んだ: `m2-relay.md` §16】。直すには、POST をまたいで `id` を確かめる必要があり、本文を書き換えない、読む欄を限る（D69）の外に出る |
| M2-11、M2-12 | 大きな config の引き渡しの途中、入口が戻った後の signal | 扱わない | M2 でも未割り当て。M3 の idle と掃除で起きやすくならない |
| M2-13 | host が stdout を読まない間に signal が来ると `DELETE` が送られない | 扱わない | `DELETE` が要るのは session を持つ upstream だけで、github-mcp-server は stateless。直すと `proxy.go` の `(*loop).stop` の順番を変える（M2 の Q5a の確定した形に触れる）。session を持つ upstream の側は、hub の idle の終了で、いずれ upstream ごと止まる |
| M2-15 | 記録が1行多い、D8、host の起動し直しを数えない | 扱わない | M2 の分かっている限りのまま |
| M2-18 | ready の直後に終わった hub が起動の失敗に扱われる | 扱わない | 起動の失敗に倒れる（`start-failed` を書き、待っていた relay も終わる）のは安全な側。idle での終了は ready の後 `idle_timeout` まで起きない（基準は ready の時刻。§3.2）ので、極端に短い値のときだけ |
| M2-19 | dial の確認と upstream の自分の終了が重なる | 受け入れたまま | オーケストレーターの判断（2026-12-06）のまま。idle との重なりは、§3.3 の優先で別に決めた |

### 9.2 state dir の中のファイルの開き方（M2-16。扱う）

- `state.OpenPrivate`（§2.1）を足し、state dir の中のファイルを読む全部の所で使う: `internal/state` の `readSmallFile`（`start-failed`、`respawns`、`socket-path`）、`internal/relay/start.go` の `hubLogLines`（`hubLogEnd` は `os.Stat` だけで開かない。§7.2 の 1 の後は fd から読む）、`internal/relay/relay.go` の `stoppedNotVerified`、M3 で足す `ReadMeta`、`logs`。`state.ReadConfig` は、すでに待たない open と通常のファイルの確かめをしている（`O_RDONLY|syscall.O_NONBLOCK`）【読んだ: `internal/state/state.go`】。
- 足す確かめ: link をたどらない（`O_NOFOLLOW`。`ReadConfig` の open は link をたどる）、自分のもの、group と others が読めない。
- `hub.log` を追記で開く側（relay の `spawn` の `O_WRONLY|O_APPEND|O_CREATE`）も、FIFO だと読み手が来るまで open で止まるので、`O_NONBLOCK|O_NOFOLLOW` を足して開き、確かめてから `O_NONBLOCK` を外す（`(*Dir).OpenLogAppend`）【推測。FIFO の書き手の open が読み手なしで止まり、`O_NONBLOCK` では `ENXIO` で失敗するのは POSIX の決まり、という記憶】。
- state dir は 0700 で利用者のものなので、ここに FIFO や link を置けるのは利用者自身だけ。害は「固まる」「別のファイルを読む」で、直すのは安く、M3 で記録のファイルが増えるので、ここでそろえる。

### 9.3 `respawns` のパスの関数（M2-17。扱う）

- `(*state.Dir).RespawnsPath()` を足し、relay の口の文（`internal/relay/relay.go` の `respawnsName` の定数）をそれに替える。`internal/state/respawns.go` の定数と、relay の定数の2重を1つにする。

## 10. secret と安全

### 10.1 他人のものに signal を送らない、消さない

- §4.0 の決まりが土台。壊す動作は、その動作の時点で相手が自分のものだと確かめられる仕組みがあるときだけ行い、ないときは「分からない」と出す。
- `ps`、`logs`、`doctor` は signal を送らず、何も消さない（`doctor` の Docker のコマンドは `docker ps` と `docker image inspect` だけ）。
- 記録（`meta.json`）は、§2.1 の `ReadMeta` が通したものだけを使う。断ったものは使わず、ファイルも残す（証拠として）。pid は 2 以上、コンテナ名は `mcp-repo-relay-<name>-<8 桁の16進>` で `<name>` が記録の `name`、などの形も確かめる。

### 10.2 出してよいもの、いけないもの

- hub と運用コマンドが自分で書くもの（ログ、error、表）に、README §7 と CLAUDE.md の決まりのとおり、`[inject.*]` の値、`args`、`env:` の名前、upstream が決められるバイト列を入れない。外の package（`docker` の出力、`os` の error）は、固定の分類と型の名前だけ（D34）。relay が作る error（D71）も同じ。
- **表示する欄を、行の形で読む利用者とプログラムに安全にする:** パス、server 名、記録の値、`config.Error` の行（呼んだ側のパスとキーの名前を含み、未知のキーの名前も含みうる【読んだ: `internal/config` の `Error`】）は、どれも1行の固定の形の中に置き、制御文字と改行を逃がす（Go の `%q` の形）。キーの名前と image 名は出してよい（README §7 の「config のキーの名前」の行）。
- `meta.json` には secret も上の値も入らない（§2.1）。`ps` はその中身を、上の決まりで出す。
- `docker ps` の出力は、§10.1 の形に合う名前と ID だけを使い、出力そのものは出さない（合わない行は「読めない行があった」の数だけ）。
- **`hub.log` は、secret が出ないことを保証しない:** upstream の出力を伏せる仕組み（Redactor）は、hub が解決した secret の値と同じバイト列だけを伏せ、8 バイトより短い値（か値の1行）は伏せない【読んだ: `internal/secret/redactor.go`】。形を変えて出力された値（base64 など）と、config に直に書かれた token（README §7 の「config に直接書いた token」の行）は、そのまま残る。`hub.log` には、upstream の出力の行（slog の欄に引用されたもの）、Go の runtime の出力（panic）、`op` の診断の一部も入りうる。**`logs` が `hub.log` を出すことは、ファイルの中身を見せることで、secret が出ないことは言えない。** `logs` の既定は L2。
- `doctor` は、見つけた実行ファイルのパス、config のパス、server 名、image 名、キーの名前だけを出す。

## 11. テスト

### 11.1 完了条件のテスト（P9）

どちらも `internal/cli` のプロセスのテスト（M2 と同じく、テスト用バイナリの役で relay と hub を動かす）。exec（`fakeupstream`）と docker（`fakedocker`）の両方で行う。実時間は、テストの失敗の上限にだけ使い、合否は出来事（ファイルが現れる、lock が空く、観測の口の値）で決める。

- **終了の観測の口:** relay は自分が起動した hub を自分の中で待ち、ready の後は終了コードを外に出さない【読んだ: `start.go`】。lock が空いたことでは、0、4、SIGKILL を分けられない。そこで、`internal/cli` の `TestMain` の hub の役が、`runHub` の戻り値を、テストが渡したフォルダ（環境変数で指す。`t.TempDir()` の下）に `<pid>.exit` として書いてから終わる（テストの役だけの口。本番のコードは変えない）。
- **upstream の生死の観測（ProcessStart に頼らない）:** `fakeupstream` に、起動したら渡されたファイルに `flock` を持ち続ける形（`-hold-lock FILE`）を足す。テストは `LOCK_NB` で見て、取れれば「終わった」（zombie になった頭も、fd は閉じているので取れる）、取れなければ「動いている」。偽の Docker は、コンテナの生死を state のファイルで出す（§11.4）。
- **T-idle（R13）:** config に `idle_timeout = "2s"`。relay の役に `initialize` と `ping` を送り、答えを受ける。遅い実行（`--race`）で、最初の要求の前に hub が idle で終わっても、relay が起動し直すので答えは返る。そのため、合否は最後の観測だけで決め、hub が何回起動したかは見ない（K1b の上限に当たって断られたら、その旨の固定の文でテストを失敗にする）。観測: hub の `<pid>.exit` が現れて 0（I2 = (a) のとき）、`hub.log` に §3.4 の固定の行、`meta.json` の `upstream` がない、upstream の観測が「終わった」、socket がない。続けて、同じ relay にもう一度 `ping` を送り、答えが返る（起動し直し）。**新しい relay** を起動して `ping` を送る場合も確かめる（使い回しと起動の両方の経路）。
- **T-kill9（R14）:** relay の役で hub を起動し、`meta.json` から hub と upstream の pid を読む。lock が持たれていることを確かめてから、hub の pid に SIGKILL。upstream の観測が「動いている」ことを確かめる（前提）。relay にもう一度 `ping` を送り、答えが返る。新しい relay からも確かめる。合否は K1 と C2 の答えに従う（K1 = (a)、C2 = (a) なら: 前の upstream が新しい hub の `meta.json` の `leftovers` に写り、`ps` と `doctor` に「残っている（見たとき）」として出ること、新しい hub の起動が ready の前に失敗した場合も `leftovers` が残ること、そして**残ったものに何もしないこと**（upstream の観測が「動いている」のまま）。テストの最後に、テスト自身が子を止める）。
- **別の state home の、同じ key のもの**を並べて置き、どの経路でも、それが残ることを確かめる。

### 11.2 時間に頼らない形（単体）

- hub（P3）: 見張りの時計と tick を `runHooks` に足して差し替える（`now func() time.Time` と、tick の channel をテストが送る形）。`claimIdle` は `cutoff` を渡して直接確かめる。`last` が終わった時刻で動くこと、要求のない hub が最初の tick で終わらないこと、`Serve` から ready の行までの間に来た要求が失われないこと。T1 = (c) なら、壁時計と monotonic の時計を別々に動かすテスト（後ろに戻す、前に飛ばす）。
- 本文の読みの期限（I4 = (b) のとき）: unexported な変数をテストが縮め、期限の付け外しと `Drain` の締め切りの順番を、関門（channel）で決めて確かめる。
- watchdog（P5c）: 時間は unexported な変数をテストの役が縮める。stderr を、読み手はいるが読まない pipe にして詰まらせた hub の役に SIGTERM を送り、`<pid>.exit` がなく（何も書かずに終わる）、終了コード 4 で終わることを、親としてテストが見る。
- `stop` の待ち（P7b）: `internal/ops` の時計と見回りの間隔を差し替える。

### 11.3 入れ違いの順番のテスト

関門（channel かファイル）で順番を決めて、正しい順番だけでなく壊れた順番も確かめる。どの場合も、**関係のないもの（別の世代、別の state home、手の hub）が残ること**を確かめる。

- 要求と idle: `claimIdle` の直前と直後に要求が入る（入口の判定と印が1つの鍵の中であること）。
- 確認の失敗と idle: idle に決めた後に、残っていた dial が確認に失敗する（印 (iii) と終了コード 3 が勝つ）。
- `stop` と新しい世代: `stop` が lock を見る前に、止めた世代が終わり、ほかの relay が新しい hub を起動する（新しい hub を止めないこと。結果が「新しい世代が動いている」）。
- 世代交代と写し（P2、P6）: relay が lock を放してから写すまでの間に、ほかの relay が名前を変える（その起動の行を写すこと）。
- 古い印: 最後の ready の行が 64 KiB の外に押し出され、その前に古い印がある（L1 の決まりで名前を変えないこと。口の判断が前の版と同じこと）。
- watchdog と生きた upstream: 止まらない upstream で watchdog が 4 で終わり、記録の `upstream` が残る（次の hub か `doctor` が「残っている」と出す）。
- 記録の形: link（先が通常のファイル、先がない）、FIFO、他人が読める mode、壊れた JSON、版 2、`key` か `state_dir` の食い違い、上限を超える大きさ（どれも使わず、ファイルを残す）。
- 古い hub: 記録がない、health に `generation` も `activity` もない（`ps` の `?`、`stop` の「確かめられない」）。health の JSON に `activity` があり `last_request` が空（`-`）。
- exec の group: 頭だけが終わり孫が残る（「分からない」）。zombie の頭（「分からない」）。pid が別のプロセスに使い回された（開始時刻が違う。「もういない」として、そのプロセスに何もしない）。
- docker: コンテナが CLI の後から作られる、`ps` が失敗する、出力が切れる、2つ出る、CLI の記録がない、`rm` が失敗する（どれも「分からない」か、C2 で決まった形）。

### 11.4 テスト用の代役に足すもの（P4 が持つ）

- `fakedocker`: **CLI とコンテナの寿命を分ける。** いまの偽物は `docker run` のプロセスがそのままコンテナになっている【読んだ: `docs/test-doubles.md` §6】ので、CLI を止めるとコンテナも消え、コンテナの掃除が壊れていても通ってしまう。足す形: `run` はコンテナの state（state のフォルダのファイル）と、port を持つ別のプロセス（自分の process group）を作り、CLI はそれを見張るだけにする。コンテナは `rm -f` か `stop` か、テストの後始末でだけ消える。`ps -a --filter name=... --filter label=... --format ...`。`run` の label を state に記録する。作るのを遅らせる口（関門のファイルが現れるまで作らない）、`ps` と `rm` の失敗の口。C2 で ID を採れば `--cidfile`。
- `fakeupstream`: `-hold-lock FILE`（§11.1）。孫を起動して自分は先に終わる形（`-spawn-grandchild`。group の残りのテスト）。stdout と stderr が閉じても終わらないこと。
- `docs/test-doubles.md` に、足した使い方を書く。
- op のモックは変えない。

### 11.5 名前で実行する前の解決先の確かめ

- 運用コマンドと hub と relay は、補った後の PATH（`CompletePath` の結果）で `op`、`docker`、`git` を探す。テストは、テスト対象に渡す**最終の PATH**（補完の後）を、`opmock.RequireFirstInPath`、`fakedocker.RequireFirstInPath`、`fakegit.RequireFirstInPath` に渡してから実行する（CLAUDE.md、`docs/test-doubles.md` §1.1、§6、§7）。
- 補完のテスト: `completeDirs` に `t.TempDir()` の下のフォルダを入れた子の役で、(1) 補うフォルダの偽物が、PATH の前のほうの偽物より後になること（末尾に足す）、(2) PATH がない、空、重複した `PATH=` のとき、(3) `doctor` と `stop` が Docker を、渡された環境で探し、`os.Environ()` を読まないこと（否定のケース: テストのプロセスの PATH にだけ別の偽物がある）。
- `ps` と `stop --all` は `git` を実行しない（偽の `git` が呼ばれないことを、その記録で確かめる）。

### 11.6 macOS

- `ProcessStart` の macOS の枝（ない、読めない、の分け方）、`OpenPrivate`、`ProbeLock`、watchdog、idle の見張り、`stop` は、`scripts/test-darwin.sh` で確かめる。プロセスと signal を扱う PR は `--race` も付ける（CLAUDE.md）。
- socket は M2 と同じく `t.TempDir()` の下の 0700 のフォルダ。

## 12. 実装の PR の分け方

### 12.1 PR の表

判断点の答えに依る部分は、依存の列に判断点の番号を書いた。答えによらない部分を先に進める。

| PR | ブランチ | 触るファイル | 依存 | 波 | 完了条件 |
|---|---|---|---|---|---|
| P1 | `m3-path` | `internal/procenv`（`CompletePath`）、`internal/cli/relay.go` と `hub.go`（入口で補う）、`internal/cli/main_test.go`（`completeDirs` を空に。このファイルの持ち主は P1） | H1 | 1 | 表のテスト。cli のテストの全部が、補うフォルダなしで通る。§11.5 |
| P2 | `m3-state` | `internal/state`（`Meta`、`ReadMeta`、`WriteMeta`、`OpenPrivate`、`OpenLogAppend`、`RespawnsPath`、`ProbeLock`、`List`、`Lookup`）、`internal/relay/relay.go` と `start.go`（読む所と追記の開き方、失敗の写しを起動のときの fd から読む、`RespawnsPath`） | なし | 1 | 単体のテスト（§11.3 の記録の形）。写しの fd のテスト。`test-darwin.sh` の state と relay |
| P3 | `m3-hub-idle` | `internal/hub`（見張り、`claimIdle`、基準、判定の所と優先、idle の止め方、固定の行、health の `activity`、`OnStopping`、本文の読みの期限） | I1、I2、I4、T1 | 1 | hub の単体（§11.2、§11.3 の要求と idle、確認の失敗と idle）。`--race` |
| P4 | `m3-upstream-spawn` | `internal/upstream`（`OnSpawn` と、その失敗の後始末、`ProcessStart`、`BootTime`、見分け）、`internal/testutil/fakedocker` と `fakeupstream`（§11.4）、`docs/test-doubles.md` | なし | 1 | `OnSpawn` が ready の前に呼ばれ、失敗で子が止まり、確かめられなければ `ErrLeftBehind`。見分けの単体（§4.4 の各分類）。偽の Docker の CLI とコンテナが別に消えること。Linux と macOS。`--race` |
| P5a | `m3-hub-records` | `internal/cli/hub.go`（`--state-dir`（任意）、lock と state dir の結びつけ、config の解釈で kind、世代、`meta.json` を書く）、`internal/hub/run.go` と `server.go`（`OnUpstream` を P4 の `OnSpawn` につなぐ、`RunOptions.Generation` と health の `generation`。世代はこの PR だけが持つ）、`internal/relay/start.go`（`--state-dir` を渡す）、`internal/relay/hubrole_test.go`（新しいフラグを受ける）、`internal/cli/hub_relay_test.go`（`--lock-fd` だけの起動がいまのまま動くこと、両方のときの記録）、`internal/cli/main_test.go`（hub の役の終了の観測の口。§11.1） | P2、P3、P4、C1、C4 | 2 | 記録のテスト。組み合わせのテスト（lock だけ、両方、`--state-dir` と lock の食い違い）。`--race` |
| P5c | `m3-watchdog` | `internal/cli/hub.go` の signal の所と新しいファイル（watchdog）。S3 で起動の途中の経路も入れるなら、`internal/upstream` の口も | P3、S3 | 2 | §11.2 の watchdog。始める所ごとのテスト。`--race`。P5a と同じファイルを触るので、先に merge した方に合わせる |
| P5b | `m3-leftover` | 前の記録の見分けを行う所（C3）、その結果の扱い（C4）、壊す動作の仕組み（C2 で採れば）。C3 で起動の前に行うなら `internal/hub/budget.go`、`budget_test.go`、`internal/cli/relay.go` | P5a、C2、C3、C4 | 3 | §11.3 の exec の group と docker の項目。他人のもの（同じ key の別の state home、使い回された pid）が残ること |
| P6 | `m3-relay-logs` | `internal/relay`（L1 で採れば世代交代（§7.2）。I3 で数え方を変えれば、その口） | P2、P5a、L1、I3 | 3 | 名前を変えた後も、口と写しが前と同じに働く（§11.3 の世代交代と古い印） |
| P7a | `m3-ops-read` | `internal/ops`（`ps`、`logs`、`doctor` の既定の確かめ）、`internal/cli/cli.go` と新しいファイル（引数）。テストは新しいファイル | P5a、O1、O2、O3、O4、L2 | 3 | 表示と選び方の単体。何も消さず、lock を作らないこと。表示の逃がし。§11.5。`--race` |
| P7b | `m3-ops-stop` | `internal/ops`（`stop`）、`internal/cli` の新しいファイル。S1 = (a) なら `internal/hub/server.go`（自分で止まる口）と、その経路のテスト | P7a、P5b、S1、S2、S4、C5、O1 | 4 | 世代の手順の各結果（§6.3）。新しい世代を止めないこと。`--race` |
| P7c | `m3-doctor-start` | O4 = (d) のときだけ。`internal/ops`（`doctor --start`）と、その引数 | P7a、O4 | 4 | 起動と停止の試験が、明示の指定のときだけ走ること。op のモックで承認の経路を確かめる |
| P9 | `m3-acceptance` | `internal/cli` の新しいテストのファイル（T-idle、T-kill9、`logs -f` と世代交代のまたがり） | P5b、P5c、P6、P7b、K1 | 5 | §11.1 |
| P8 | `m3-readme` | README（§16）、`docs/manual-test.md`（§15.3）、このメモ（確定の印） | P1〜P9 | 6 | 文書だけ |

### 12.2 波と並び

- 波 1 の P1〜P4 は、触るファイルが重ならない（P1 は `internal/cli` の入口の数行と `main_test.go`、P2 は `internal/state` と `internal/relay` の読み書きの所、P3 は `internal/hub`、P4 は `internal/upstream` と `testutil`）。
- 起動の直後の口は upstream の package の中にしか置けない（§2.3）ので、P4 に置き、hub の側のつなぎ（`OnUpstream`）を P5a に置いた。
- P5a と P5c は同じ `internal/cli/hub.go` を触る。P5c は signal の所と新しいファイルだけにして、小さく保つ。
- P6 と P7a は並べてよい（`internal/relay` と、`internal/ops` と `internal/cli` の新しいファイル）。共有のテストの部品（`internal/cli/main_test.go` の役）は P1 と P5a が持ち、P6、P7 は新しいファイルに置く。両方をまたぐ確かめは P9 に置く。
- S1 = (a) の自分で止まる口は `internal/hub/server.go` を触るので、P3 と P5a の後（P7b）に置いた。
- C2 と C3 が「何もせずに知らせる」なら、P5b は小さくなる（見分けを出すだけ。P5a に寄せてもよい）。

### 12.3 PR ごとの決まりと、任せる点

- どの PR も、§2 の宣言を変えるなら実装の前に報告する。`go test` は本物の `op` も本物の `docker` も呼ばない（CLAUDE.md）。
- P3: `claimIdle` の鍵の中の手順、`Drain` の締め切りと本文の期限の上書きの避け方の細部は任せる。§3.3 の優先は変えない。
- P4: `OnSpawn` の失敗の後の止め方は、いまの起動の失敗の後始末（D37）にそろえる。
- P5a: `meta.json` を書く時（§4.2 の 1〜5）は変えない。書けなかったときの終了コードは C4 の答えに従う。
- P7a: 表の欄の幅、文の細部は任せる。出してよいもの（§10.2）は変えない。

## 13. ユーザーに聞く判断点

主題ごとに並べる。1件ずつ、何を決めるか、選択肢（壊す動作には「何もせずに知らせる」案を含む）、引き換え、推奨と理由、触れる D の番号と README の節、決めないと進められない PR。推奨は、§3〜§10 の本文と合わせてある。待つ時間の数字は `internal/hub/budget.go` と `internal/cli/relay.go` から出した（§13.9）。

### 13.0 一覧

| # | 主題 | 問い | 推奨 | 触れる D、README | 待つ PR |
|---|---|---|---|---|---|
| I1 | idle | idle で止めるときの順番 | (a) listener を先に閉じる | D37（上限の内訳は同じ）、README §6.3 | P3 |
| I2 | idle | idle で終わったときの hub の終了コード | (a) 0 | D30、D47、D56、README §8 | P3 |
| I3 | idle | idle の後の起動し直しを、K1b の上限に数えるか | (a) 数える（いまのまま） | D64、README §6.3、§5.2 | P6 |
| I4 | idle | 本文の読みに期限を付けるか | (b) 60 秒 | D51、README §6.3 | P3 |
| T1 | 時計 | 眠りと時計の飛びのとき、idle をどの時計で数えるか | (c) 壁時計と monotonic の早いほう | README §6.3、§7 | P3 |
| C1 | 掃除と持ち主 | 記録と、hub が state dir を知る形、版の組み合わせ | (b) 任意の `--state-dir` | D62、D63、README §6.1、§6.2、§8 | P5a |
| C2 | 掃除と持ち主 | 残った upstream に、壊す動作をするか | (a) 何もせずに知らせる | D37、D48、D50、README §6.2、§8、§12 | P5b、P9 |
| C3 | 掃除と持ち主 | 前の記録の見分けを、どこで、いつ行うか | (b) ready の後に hub が知らせる、と運用コマンド | README §5.1、§6.2 | P5b |
| C4 | 掃除と持ち主 | 残りや記録の失敗で、起動を断るか、どの終了コードか | (a) 起動を続けて知らせる。記録の失敗は起動の前 1、後 2 か 4 | D30、D37、D63、README §8 | P5a、P5b |
| C5 | 掃除と持ち主 | 持ち主を確かめられない hub、古い版の hub と記録 | (a) 「確かめられない」と、自分で止める案内 | D21、README §8、M2-20 | P7b |
| S1 | 止め方と watchdog | `stop` が hub に止まってもらう仕組み | (a) socket への「止まれ」の要求 | D21、D43、README §4.2、§7、§8、§12 | P7b |
| S2 | 止め方と watchdog | 起動の途中の hub を、`stop` がどれだけ待つか | (a) 起動の待ちの予算まで | README §8 | P7b |
| S3 | 止め方と watchdog | hub の側の強い期限と終了コード | (a) 上限 + 5 秒で、書かずに 4。始める所は 1、2 だけ | D30、D37、D44、README §6.3、§8 | P5c |
| S4 | 止め方と watchdog | `stop` が時間切れになったときの扱い | (a) 時間切れを知らせるだけ | README §8 | P7b |
| S5 | 止め方と watchdog | 切り離した hub の SIGHUP | (a) D43 のまま止まる | D43 | P5c |
| O1 | 運用コマンド | 運用コマンドの終了コードと、まとめ方 | (a) 0、1、2、4 と、2 > 4 > 0 のまとめ方 | README §8 | P7a、P7b |
| O2 | 運用コマンド | `ps` が出す範囲 | (a) 動いている hub と、残りがありうるものだけ | README §8 | P7a |
| O3 | 運用コマンド | 同じ root と名前の hub が2つあるときの `logs <name>` の相手 | (a) 今の config の key を先に、なければ最も新しい記録 | README §8 | P7a |
| O4 | 運用コマンド | `doctor` の範囲 | (d) 既定は静的、`--start` で起動も試す | D18、README §8 | P7a、P7c |
| L1 | ログ | `hub.log` の大きさ | (a) relay が起動の前に 10 MiB で交代（§7.2 の決まりつき） | D62、README §6.1 | P6 |
| L2 | ログ | `logs` が既定で出すもの | (b) 既定は hub の行だけ、`--raw` で全部 | D34、README §7、§8 | P7a |
| H1 | PATH | PATH の補完の形 | (a) cli の入口で、子に渡す環境を組み立てる | D20、D29、D38、README §5.1 | P1 |
| K1 | 完了条件 | M3 の完了条件を狭めることを受け入れるか | (a) 受け入れる（見分けて知らせるまで） | D48、README §8、§12 | P9 |

### 13.1 idle

**I1（idle で止めるときの順番）**

- (a) listener を先に閉じる（`claimIdle` → `OnStopping` → `Shutdown` → 行 → `Serve` の戻り → `Upstream.Stop`）: 印から listener を閉じるまでが短い。閉じた後の新しい接続は dial に失敗し、relay の起動し直し（lock を待って新しい hub）に入るので、host に error は返らない（待ちと、新しい hub の承認は出る）。
- (b) signal と同じ（`Drain` → `Stop` → `Shutdown`）: 止め方が1通り。upstream を止める間（`StopBudget` のうち upstream の分、exec 15 秒、docker 35 秒）に来た要求は 503 `shutting_down` を受け、relay は送り直さない（M2 の決定）ので、host に error が返る。idle の後の最初の要求は、この間に来やすい（利用者が戻ってきた瞬間）。
- どちらでも残ること: 印から listener を閉じるまでに来た要求の 503、使い回した接続に書き切った後に閉じられた要求の失敗（§3.3）。(a) は、これをなくすのでなく、短くする。
- 推奨 (a)。理由: idle の終了は利用者の操作ではないので、その後の要求を error にしにくい方がよい。idle に決めた時点で応答中は 0 なので、`Drain` を先にする理由が薄い。上限の内訳（D37）は同じ手順の並べ替えで、合計は変わらない。
- 触れる: README §6.3（止め方の文）。D37 の上限の内訳は変えない。待つ PR: P3。

**I2（idle で終わったときの hub の終了コード）**

- (a) 0: README §8 の 0 の意味を「取り消しか idle で止まり、後始末も済んだ」に広げる。後始末を確かめられなければ 4（D30）、確認の失敗が勝てば 3（D56）は変わらない。
- (b) 新しい 5: 区別できるが、公開の番号が増える。relay は自分が起動していない hub の終了コードを知らず（M2）、`stop` も親でないので、番号を分けて得をするのはログを読む人と、テストの観測の口だけで、どちらも §3.4 の行で分かる。D47 と D56 で専用の番号を足さなかった考えとも合わない。
- 推奨 (a)。
- 触れる: D30（番号の意味）、D47、D56、README §8 の hub の表。待つ PR: P3。

**I3（idle の後の起動し直しを、K1b の上限に数えるか）**

- 前提: 土台は「数える（いまのまま。D64）」。idle の終了が窓（10 分）の中に3回入るのは、`idle_timeout` が約 3 分 20 秒より短いときだけ（§3.6）。既定の 30 分では当たらない。
- (a) 数える（いまのまま）: 変更なし。引き換え: `idle_timeout` をとても短くした利用者は、4回目の起動し直しで断られ（session がなくても、その要求は失敗する）、`respawns` を消す案内を受ける。
- (b) 条件つきで外す: 次の3つを全部満たすときだけ、その起動し直しを数えない。(1) その hub の世代が**きれいに終わった証拠**: hub が `Upstream.Stop` で何も残らないと確かめた後に、世代つきの固定の行（例: `msg="the hub stopped after it was idle" generation=<g>`）を出し、relay は最後の ready の行より後にその行があり、その後に印 (iii) がないことを、口 (iii) と同じ読み方で確かめる（§3.4 の「止めるつもり」の行は使わない）。(2) 承認の回数の上限: 外した起動し直しも別の記録で数え、例えば 1 時間に 6 回を超えたら数える側に戻す。(3) 印 (iii) は、どんな場合も優先する（(iii) があれば断る）。引き換え: hub と relay の取り決め（固定の行）が1つ増え、記録も1つ増える。短い `idle_timeout` で同じ時間に出る承認の回数が、(a) より多くなりうる（上限 (2) まで）。
- (c) (a) のまま、`idle_timeout` に下限（例: 5 分）を置く: 当たる場合がなくなる。引き換え: README §5.2 の「正の値」を変え、テストが短い値を書けなくなる（テスト用の口が要る）。
- 推奨 (a)。理由: 当たるのは、既定から大きく外れた短い値のときだけで、そのときに上限で止まることは、承認が繰り返されないための守り（D64 の目的）にかなう。(b) の取り決めを増やす益が小さい。README §5.2 に「数分より短い値は勧めない」と書く（§3.7）。
- 触れる: D64、README §6.3 の 3、§5.2。待つ PR: P6（(b) のとき）。

**I4（本文の読みに期限を付けるか）**

- (a) 付けない: 変更なし。引き換え: 本文の途中で止まったクライアントが1つあると、hub は idle で終わらない。relay はそうならないが、同じ socket に来るほかのクライアント（同じ利用者のプロセス）はありうる。
- (b) 60 秒（本文の読みだけ。§3.5 の形）: 上の穴をふさぐ。引き換え: 60 秒より遅い送り手が断られる。開いた応答（SSE）は、いまのまま idle を止め続けうるので、token の寿命の絶対の上限にはならない。期限と `Drain` の順番を守る実装が要る（§3.5）。
- (c) 期限で切らず、idle の判定だけで、本文を読んでいる途中の要求を一定時間の後に数えない: 接続を切らないが、止まったクライアントが hub の止まるまで残り、`Drain` まで待つことになる。
- 推奨 (b)。理由: 本文だけの期限なので、長い応答を妨げずに、止まった送り手が hub を生かし続けることを防ぐ。60 秒は案で、relay の 64 MiB の書き込みに足りるかは測っていない【推測】。
- 触れる: D51（本文を受け取っている途中を数える）に補足、README §6.3。待つ PR: P3。

### 13.2 時計

**T1（眠りと時計の飛び）**

- (a) 壁時計（`time.Now().Round(0)`）: Mac の眠りの間も数える（起きた直後に idle で止まる）。引き換え: 時計が後ろに戻ると、その分だけ長く token を持ち、前に飛ぶと早く止まる。
- (b) monotonic: 時計の飛びに影響されない。引き換え: 眠りの間に進まないなら【推測。macOS と Linux の monotonic の時計は、眠りの間に進まない、という記憶。確かめていない】、眠りの後に token をさらに `idle_timeout` まで持つ。
- (c) 両方で数え、どちらかが `idle_timeout` を超えたら idle: 眠りは壁時計で、後ろへの飛びは monotonic で効く（token の寿命が延びない）。引き換え: 前への飛びで早く止まる（次の要求で起動し直しと承認が出る）。実装とテストが少し増える。
- 推奨 (c)。理由: token の寿命が延びる向きの誤りを両方とも防ぎ、誤りは「早く止まる」（安全な側）に寄る。
- 触れる: README §6.3（`last` の定義の文）、§7 の「長寿命の token」の行。D の変更はない。待つ PR: P3。確かめ: §15.3 の 3。

### 13.3 掃除と持ち主

**C1（記録と、hub が state dir を知る形、版の組み合わせ）**

- (a) hub が環境（`XDG_STATE_HOME`、`HOME`）と `--key` から state dir を求める: 引数が増えない。引き換え: relay と hub の環境が同じであることに頼り、どこを state dir と見たかが暗黙になる。
- (b) 任意の `--state-dir`（§4.2）: 明示で、lock と同じものかを確かめられる。`--lock-fd` だけの起動（M2 の relay、既存のテスト）は、記録なしで、いまのまま動く。新しい relay が古い版を起動した場合（版を戻したとき）は、古い hub が使い方の誤り（1）で終わり、relay は前提の誤り（1）を返す（見分けない）。
- (c) `hub.log` の行から読む: 新しいファイルが要らない。引き換え: ログは交代で消え、exec の子の開始時刻がなく、`ps` の repo の欄も取れない。
- (d) 記録を作らない: 見分けも `ps` の repo の欄も、引数なしの `stop` の古い hub もできない。
- 記録の形の決まり（どの案でも）: 知らない版や壊れた記録は使わず、ファイルを残す（§2.1）。
- 推奨 (b)。理由: 結びつけを確かめられ、既存の起動を壊さない。版を戻したときの失敗は、まれで、前提の誤りとして見える（黙らない）。
- 触れる: D62（lock の引き渡し）、D63（`start-failed` の伝わり方。古い hub の 1 は前提の誤りとして伝わる）、README §6.1、§6.2、§8 の hub の内部のフラグ。待つ PR: P5a。

**C2（残った upstream に、壊す動作をするか）**

- (a) 何もせずに知らせる: `ps`（`left`）、`doctor`、次の hub の `hub.log` が §4.4 の見分けの結果を出し、利用者が自分で止める（exec は pid、docker は名前を出す）。引き換え: 片づけは利用者の手になる。完了条件の「残った upstream も消える」が成り立たない（K1）。README §8 の「消すのは M3」の文を変える。
- (b) 仕組みを入れる（§4.0 の表）: Linux の exec は pidfd で頭の子に signal、macOS の exec は知らせるだけ（同じ手段がない）、docker は `--cidfile` の ID と daemon の確かめで消す。引き換え: 主に使う macOS の exec では、どのみち知らせるだけになる。docker は `docker run` の引数（D50）と記録の形が増え、daemon をどう確かめるかを決める必要がある。CLI が生きている間は「分からない」が残る。最後の確かめの順番と時間は D37 の docker の確かめ（10 秒の `docker rm -f`）と同じ形にそろえる必要がある。
- (c) docker だけ (b)、exec は (a): docker は OS によらず確かめられる（ID が変わらない）。引き換え: (b) の docker の引き換えはそのまま。
- 推奨 (a)。理由: 仕組みは OS ごとに揃わず（macOS の exec は確かめられない）、docker の仕組みは D50 と D37 の確かめの形に触れて、README §12 の M3 の範囲を超える。kill -9 の後に残るのは、まれな出来事で、見分けて知らせれば利用者が片づけられる。
- 触れる: D48（待つ側が残りを探す）、D50（(b)、(c) のとき、`docker run` の引数と記録）、D37（docker の確かめの順番と時間）、README §6.2、§8（「消すのは M3」の文）、§12 の M3。待つ PR: P5b、P9。

**C3（前の記録の見分けを、どこで、いつ行うか）**

- (a) 次の hub が起動のとき（secret の前）: 起動の前に分かる。引き換え: 起動の待ちが延びる（§13.9。見分けだけなら docker で最大 10 秒、C2 = (b) で壊す動作もするなら、exec 15 秒、docker 45 秒）。relay の既定の予算は、exec 131 秒が 131 秒（見分けだけ）か 146 秒（壊す動作も）に、docker 140 秒が 150 秒か 185 秒になり、README §5.1 の Codex の `startup_timeout_sec` の案内（150 以上）は、150 では余裕がなくなるか、足りなくなる。
- (b) 次の hub が ready の後に見分けて、`hub.log` に WARN で出す。加えて、運用コマンド（`ps`、`doctor`、`stop`）が見分ける: 起動の待ちは変わらない。引き換え: C2 = (a) のときだけ使える（壊す動作を ready の後にすると、新旧の upstream が並ぶ）。利用者が `hub.log` か `doctor` を見るまで気づかない。
- (c) 運用コマンドだけ: 簡単。引き換え: 利用者がコマンドを実行するまで、誰も気づかない。
- (d) relay が起動の前に: hub の起動は速いまま。引き換え: relay が upstream の package と `docker` の解決を持つ（M2 の境界を広げる）。結果が host の stderr に出て、`hub.log` に残らない。
- 推奨 (b)。理由: C2 = (a) と合わせて、README §5.1 の host の設定の案内を変えずに済む。
- 触れる: README §5.1（(a) のとき、131 / 140 秒と、Codex の案内の値）、§6.2（待ちの式）。待つ PR: P5b。

**C4（残りや記録の失敗で、起動を断るか、どの終了コードか）**

- 問いは2つ。(i) 見分けの結果が「残っている」か「分からない」のとき、hub は起動するか。(ii) `meta.json` を書けなかったとき、hub はどの終了コードで終わるか。
- (i) の案:
  - (a) 起動を続けて、WARN で知らせる: 使えなくならない。引き換え: token を持つ upstream が、前の残りと新しいもので2つになりうる（前のものは要求を受けないが、port を持つ）。
  - (b) 起動を断り、終了コード 4: README の 4 の意味（後始末を確かめられない、残っているかもしれない）に合う。relay は 2（起動できなかった）と残りの案内を出し、`start-failed`（D63）で待っている relay も同じ失敗で終わる。引き換え: C2 = (a) では、利用者が片づけるまで、その server が使えない。docker は daemon を確かめないので「分からない」がふつうに出て、kill -9 の後は毎回起動を断ることになる。
  - (c) 起動を断り、終了コード 1: 前提の誤りとして見える。引き換え: relay は前提の誤りの道に入り、残りの案内（`leftBehind`）を失う。1 は「ふつうは何も起動していない」の意味で、残りを示さない。
- (ii) の案: 起動の前（upstream を起動していない）なら 1（state dir に書けないのは前提の誤り。relay の「記録を読み書きできない」の 1 と同じ扱い）。`OnSpawn` の後なら、upstream の package が止め、確かめられれば 2（起動の失敗）、確かめられなければ 4（D30。いつも 4 が勝つ）。
- 推奨: (i) は (a)、(ii) は上の案。理由: (i) で断ると、§4.0 の決まりで「分からない」が多く出る docker が、kill -9 の後に使えなくなる。(ii) は、いまの番号の意味（D30）を変えない。
- 触れる: D30（番号の意味と、4 が勝つこと）、D37、D63（`start-failed` の伝わり方）、README §8 の hub の表。待つ PR: P5a（(ii)）、P5b（(i)）。

**C5（持ち主を確かめられない hub、古い版の hub と記録）**

- 対象: 記録のない hub（M3 より前の版、`--lock-fd` だけで起動した hub）、health に `generation` がない hub、記録が読めない state dir。§4.0 の決まりで、signal は送れない。残る選択は、何を知らせるか。
- (a) 「確かめられない」と、自分で止める案内を出す（health が答えた `pid` と、「その pid が `mcp-repo-relay hub` であることを確かめてから SIGTERM を送る」の文）: 決まりに沿う。引き換え: 版を上げた直後に、古い hub を止めるには、利用者の手が要る（一度だけ）。
- (b) (a) に加えて、S1 = (a) の口を持つ hub なら止める: 新しい版どうしは止められる。古い版には口がないので (a) と同じ。(a) と矛盾しない（S1 の答えに従うだけ）。
- (c) 何も出さず、対象から外す: 簡単。引き換え: 古い hub が動いていることに気づかない。
- 推奨 (a)（S1 = (a) なら、新しい版には (b) が自然に当たる）。
- 触れる: D21（(b) のとき）、README §8（`stop` の説明）、M2-20 の M5 の案内。待つ PR: P7b。

### 13.4 止め方と watchdog

**S1（`stop` が hub に止まってもらう仕組み）**

- (a) socket への「止まれ」の要求（例: `POST /_relay/stop`。本文に止める世代を入れ、hub は自分の世代と同じときだけ、202 を答えてから自分のプロセスに本物の SIGTERM を送る。cli の `stopOnSignals` がそれを受けるので、止め方、ログ、watchdog の始める所（§5.1 の 1）は signal のときと同じになり、`OnStopping` の一覧は変わらない）: その時点で socket に答えるのは hub そのものなので、pid の使い回しに当たらない。macOS と Linux で同じ。引き換え: hub が受けるパスを `/mcp` と `/_relay/health` に限る D21 を変える。socket は 0700 のフォルダの中で、同じ利用者のプロセスしか届かない（同じ利用者は、どのみち hub に signal を送れる）ので、守りは弱くならない。
- (b) Linux だけ pidfd、macOS は (c): 引き換え: 主に使う macOS で `stop` が止められない。
- (c) 何もせずに知らせる（health の `pid` と世代を出し、利用者が SIGTERM を送る）: 決まりに沿う。引き換え: `stop` が「止める」コマンドでなくなり、README §8 と §12 の M3（「`stop` は health の pid に SIGTERM を送る」）の意味が変わる。
- 推奨 (a)。理由: 決まりに沿ったまま、OS によらず `stop` が働く。D21 の変更は、パスを1つ足し、ほかの決まり（クライアントのヘッダの制限）は変えない形にする。
- 触れる: D21、D43（止め方は SIGTERM と同じ）、README §4.2 と §7 の表（hub が受けるパス）、§8、§12 の M3 の箇条。待つ PR: P7b。

**S2（起動の途中の hub を、`stop` がどれだけ待つか）**

- 前提: 起動の途中の hub は、secret の解決（承認を含む）の間、socket を持たない。
- (a) 起動の待ちの予算（relay と同じ。既定で exec 131 秒、docker 140 秒。`ready_timeout` で変わるので、hub が記録の `start_budget` に書いた値を使う。記録がなければ 140 秒）まで待ち、ready になれば止める: `stop` の後に hub が起動し終えて token を持つ、ということがない。引き換え: `stop` が2分以上戻らないことがある（待っている旨を stderr に1行出す）。
- (b) すぐに「起動の途中」と知らせて終わる: 速い。引き換え: その hub は後で ready になり、token を持つ（`stop` の目的に合わない）。
- (c) 短く待つ（例: 10 秒）: 中間。引き換え: 承認待ちの hub には足りない。
- 推奨 (a)。理由: `stop` の目的（いまの token を捨てる）に合う。
- 触れる: README §8（`stop` の説明）。待つ PR: P7b。

**S3（hub の側の強い期限と終了コード）**

- (a) watchdog: 止め始めてから `StopBudget(kind)` + 5 秒（exec 33 秒、docker 53 秒）で、何も書かずに 4（§5.1）。引き換え: 最後のログが残らない（何も書かないのが目的）。4 は「何が残ったかは分からない」で、前景の hub と記録の途中の hub の残りは見つからない。
- (b) 3 回目の signal で 4: 人が続けて Ctrl-C を押せば止まる。引き換え: relay が起動した hub には送る人がいない。D44 の「2回目以降は無視」を変える。
- (c) 何もしない: 変更なし。引き換え: 固まった hub は、誰かが SIGKILL を送るまで残る（S4 の (b) は、§4.0 の決まりで、確かめる仕組みがなければ送れない）。
- 始める所（(a) のとき）: §5.1 の 1 と 2 は入れる。3（`Start*` の中と、運転中の確認の失敗の latch の中で始まる後始末）は、upstream の package に「止め始めた」の口を足すことになる。relay が起動した hub はログをファイルに書く（詰まらない）ので、3 で固まるのは前景の hub くらい【読んだ: README §8 の stderr の箇条】。
- 推奨 (a)、始める所は 1 と 2 だけ。理由: 固まった後始末を必ず終わらせ、D44 を変えない。3 の口は益が小さく、契約が増える。
- 触れる: D30（4 の意味の補足）、D37（上限）、D44（(b) のとき）、README §6.3、§8。待つ PR: P5c。

**S4（`stop` が時間切れになったときの扱い）**

- 前提: `stop` は `StopBudget(kind)` + 10 秒（exec 38 秒、docker 58 秒）待つ。S3 = (a) なら、hub はその前に必ず終わるはずなので、時間切れは watchdog も働かなかった、まれな場合。
- (a) 時間切れを知らせるだけ（pid と世代を出す）: 決まりに沿う。引き換え: 利用者が自分で止める。
- (b) SIGKILL を送る: 確かめる仕組み（S1 の口は、固まった hub には効かない。Linux の pidfd）がなければ、§4.0 の決まりで送れない。macOS では使えない。
- 推奨 (a)。
- 触れる: README §8。待つ PR: P7b。

**S5（切り離した hub の SIGHUP）**

- (a) D43 のまま止まる: 変更なし。「SIGHUP で止まる」の契約が、前景でも切り離した hub でも同じ。
- (b) 制御端末がなければ無視: 端末を閉じたときの止まり方は保ち、切り離した hub は止まらない。引き換え: `kill -HUP` で止める手段がなくなる。送り手が誰かは、切り離しからは分からない（§5.2）ので、無視する根拠も弱い。
- (c) ログを開き直す: hub が自分で `hub.log` を交代する形（L1 の (c)）を採る場合に、その合図として使える。L1 の (c) を採らなければ要らない。L1 の (c) も、SIGHUP なしで（大きさを見て）開き直せるので、(c) は L1 の (c) と別の選択。
- 推奨 (a)。
- 触れる: D43。待つ PR: P5c（(b)、(c) のとき）。

### 13.5 運用コマンド

**O1（運用コマンドの終了コードと、まとめ方）**

- (a) 4つの番号と1つのまとめ方:
  - 0: 頼まれたことが済んだ（`stop`: 対象の世代が止まった、か動いていなかった。止めた後に新しい世代が動いていても、止めた世代については 0 で、新しい世代のことは行で知らせる。`doctor`: `error` がない（`warn` だけなら 0）。`ps`、`logs`: 出せた）。
  - 1: 使い方と前提の誤り（引数、repo root が分からない、`stop <name>` と `logs <name>` で対象の config が読めない、state home が使えない）。何もしていない。`doctor` だけは例外で、config や state home の誤りは確かめの結果（`error`、つまり 2）にし、1 は引数と repo root の誤りに限る（`doctor` の仕事は、その誤りを見つけること）。
  - 2: 頼まれたことが済まなかった（`stop`: 時間切れ、起動の途中のまま、確かめられない。`doctor`: `error` が1つ以上。`logs`: 対象がない）。
  - 4: 止まったが、残りがあるかもしれない（`stop` の見分けで「残っている」か「分からない」。README の hub の 4 と同じ読み）。
  - まとめ方: 1 は、何かをする前に決まり、ほかの結果と混ざらない。複数の state dir の結果は、2 > 4 > 0 の順で強いものを返す（動いたままの hub は、残りより重い）。
- (b) 0 と 1 だけ（済んだか、それ以外か。詳しくは行で）: 簡単。引き換え: スクリプトが「まだ動いている」と「残りがある」を分けられない。
- (c) コマンドごとに別の番号: 細かい。引き換え: 覚えにくく、まとめ方が増える。
- 推奨 (a)。理由: hub の表（D30）の 4 の読みと合わせ、`stop` で大事な「止まらなかった」を分ける。前の版の、2 に2つの意味が重なる形と、`doctor` の食い違いを直した。
- 触れる: README §8（公開の契約。いまは「not implemented で 1」）。待つ PR: P7a、P7b。

**O2（`ps` が出す範囲）**

- (a) 動いている hub（`running`、`stopping`、`starting`、`other`）と、残りがありうるもの（`left`）と、読めないもの（`unknown`）だけ。止まって何も残っていない state dir は出さない。`meta.json` は消さない（`logs` と `stop` が使う）: README §8 の「稼働中の hub の一覧」に近い。
- (b) 止まった hub の履歴も出す（`stopped`）: 前に何を使ったかが分かる。引き換え: README §8 の意味が変わる。repo と config のパスが、表示に残り続ける。
- (c) (a) に加えて、hub がきれいに終わったら `meta.json` を消す: 何も残さない。引き換え: config を直した後の古い hub の `logs`（O3）と、止まった後の残りの手がかりが減る。
- 推奨 (a)。
- 触れる: README §8。待つ PR: P7a。

**O3（同じ root と名前の hub が2つあるときの `logs <name>` の相手）**

- 前提: config を直すと key が変わり、古い hub と新しい hub が同時に動きうる。
- (a) 今の config から計算した key の state dir に `hub.log` があれば、それ。なければ、記録の `root` と `name` が合うもののうち、記録の `started` が最も新しいもの。選んだ key と、ほかの候補の key を stderr に1行ずつ出す: 決まった答えが出る。引き換え: 古い hub のログを見るには、`--root` などで絞れない（候補の key が分かるだけ）。
- (b) 候補が2つ以上なら、出さずに候補の一覧を出し、`--key <key>` を求める: 誤解がない。引き換え: README §8 の形にフラグが増える。
- (c) 両方を時刻で混ぜて出す: 引き換え: どちらの行か分からない。
- 推奨 (a)。理由: ふつうに見たいのは、今の config の hub のログ。候補を行で知らせれば、気づける。
- 触れる: README §8。待つ PR: P7a。

**O4（`doctor` の範囲）**

- (a) 静的な確かめだけ（§6.6 の既定）: 承認が出ない。引き換え: README §8 の「upstream の起動試験」を外す。token の権限、image の中の誤りなど、起動して初めて分かる問題は見つからない。§6.6 の既定も、`git`、`docker image inspect`、`docker ps` を実行し、loopback に listener を開く（副作用がないわけではない）。
- (b) secret なしで起動してみる: 承認は出ない。引き換え: token が要る upstream（github-mcp-server）では失敗が「正常」になり、読み分けが要る。
- (c) 承認つきで全部を起動する（毎回）: 本当の確かめ。引き換え: `doctor` のたびに承認が出て、token を持つプロセスが一時的に増える。
- (d) 既定は (a)、`doctor --start [<name>]` で (c) を明示のときだけ行う（前景で hub と同じ手順で起動し、ready を見て止める。本物の `op` を呼ぶので承認が出る）: README §8 の「起動試験」を残し、ふだんは承認が出ない。引き換え: 実装が1つ増える（P7c）。
- 推奨 (d)。理由: 既定の安さと、README の起動試験の両方を保つ。M3 に入れるのが重ければ、(a) にして README から「起動試験」を外し、`--start` を M4 に回す（その場合も、ユーザーの判断が要る）。
- 触れる: README §8、D18（本物の `op` を呼ぶ操作。`--start` は利用者が自分で実行するもので、開発のテストは op のモックを使う）。待つ PR: P7a、P7c。

### 13.6 ログ

**L1（`hub.log` の大きさ）**

- (a) relay が、lock を持って hub を起動する直前に、10 MiB を超えていれば `hub.log.1` へ名前を変える（1 世代。§7.2 の決まり: 写しは起動のときの fd から、印が最後の ready の後にあれば変えない）: 動いている hub の書き手に触らない。引き換え: 1つの hub の寿命の間は上限がない。印 (iii) が立っている間は交代しない。
- (b) 置かない（いまのまま）: 引き換え: 長く使うと増え続ける。
- (c) hub が自分で交代する（大きさを見て、stdout と stderr を付け替える）: 寿命の間も上限が効く。引き換え: hub が state dir を知り、`dup2` での付け替えと、runtime の出力（panic）の行き先の扱い、口の読みとの取り決めが増える。SIGHUP は要らない（S5 と別）。
- 推奨 (a)。10 MiB は、口が読む 64 KiB と写しの上限よりずっと大きく、ふつうの hub の寿命の出力を収める見込み【推測。§15.3 の 5 で測る】。
- 触れる: D62（hub の fd は名前が変わっても同じファイル）、README §6.1（state dir のファイル）。待つ PR: P6。

**L2（`logs` が既定で出すもの）**

- 前提: `hub.log` をそのまま出すことは、ファイルの中身を見せることで、secret が出ないとは言えない（§10.2）。AI のエージェントが `logs` を実行すると、upstream の出力（API の答えの断片、伏せる仕組みを通った短い値や形を変えた値）がエージェントの文脈に入る。
- (a) そのまま出す: 素直。引き換え: 上の中身が既定で出る。ファイルは利用者のもので `cat` でも読めるので、(b) も守りの壁にはならない。
- (b) 既定は hub が自分で書いた行だけ（upstream の出力を引用した行、runtime の出力、形のない行を除く）。`--raw` で全部: 既定で外に出る量が減る。引き換え: upstream の問題を見るときに `--raw` が要る。README §8 の形にフラグが増える。どの行が「hub の行」かの決まりが要る（D34 の、hub が書く診断と子の出力の区別）。案: `time=` で始まる slog の行のうち、upstream の出力を引用する固定の msg の行を除いたもの。形のない行（runtime の出力、`op` の診断）は除く。relay の失敗の写しの決まり（`copiedLine`: `time=` で始まり level が WARN か ERROR の行と、`mcp-repo-relay: ` で始まる行）【読んだ: `start.go`】に近く、level で絞らない点と、upstream の出力の行を除く点が違う。引用の msg の名前は、実装の PR が `internal/hub` から決める（このメモでは確かめていない）。
- 推奨 (b)。理由: `logs` は案内される経路で、エージェントも使う。既定で出る量を減らすことには意味があり、全部を見る手段も残る。
- 触れる: D34、README §7（`hub.log` の行）、§8。待つ PR: P7a。

### 13.7 PATH

**H1（PATH の補完の形）**

- 前提: D20 は、補うフォルダ（`/opt/homebrew/bin`、`/usr/local/bin`。末尾に、重ねずに）と、テストで差し替えられることを決め、形を M3 に任せた。
- (a) cli の入口で、自分が使い、子に渡す環境を組み立てる（§8.1）。自分のプロセスの環境は書き換えない: いまの明示の環境の作り（D29）に合い、テストで差し替えやすい。
- (b) 起動の最初に `os.Setenv` で自分の PATH を補う: 簡単。引き換え: テストのプロセスの環境を書き換えることになり、並べて走るテストに漏れる。
- (c) hub だけ（relay は補わない）: 引き換え: relay の `git` の解決（M2-7）が補われない。
- `[inject.env]` の `PATH`（D38）: どの案でも補わない（利用者が書いたものを尊重する）。
- 推奨 (a)。作者の判断で進めてよい範囲（D20 が任せた）だが、D20 が「M3 で決める」とした点なので、ここに置いた。
- 触れる: D20、D29、D38、README §5.1。待つ PR: P1。

### 13.8 完了条件

**K1（M3 の完了条件を狭めることを受け入れるか）**

- 前提: README §12 の M3 の完了条件は「hub を kill -9 しても、次の relay が復旧し、残った upstream も消える」。§4.0 の決まりのもとでは、§4.6 の場合に「消える」が成り立たない。C2 = (a) なら、全部の場合に成り立たない。
- (a) 受け入れる: 完了条件を「次の relay が復旧し、残った upstream があれば、見分けて知らせる（`ps`、`doctor`、`hub.log`）。自分のものと確かめられないものには、何もしない」に変える。T-kill9 はこの形で確かめる（§11.1）。
- (b) 受け入れない: C2 = (b) が要り、それでも macOS の exec と、記録の前の kill -9、前景の hub、M3 より前の残りでは成り立たない。README §12 の範囲を超える仕組み（D50 の変更など）が要る。
- (c) 一部だけ（docker だけ消す）: C2 = (c) と組む。
- 推奨 (a)（C2 = (a) と組む）。
- 触れる: D48、README §8（「消すのは M3」）、§12 の M3 の完了条件。待つ PR: P9。

### 13.9 待つ時間の数字（判断点で使ったもの）

【読んだ: `internal/hub/budget.go`、`internal/hub/run.go` の定数、`internal/cli/relay.go`、`internal/upstream` の定数】

| 量 | exec | docker | 出どころ |
|---|---|---|---|
| `hub.StartBudget`（既定の `ready_timeout` 30 秒） | 126 秒 | 135 秒 | secret 90 + `op` を止める 5 + `ready_timeout` 30 + 持ち主の確認 1（exec）か `image inspect` 10（docker） |
| relay の起動の待ちの予算 | 131 秒 | 140 秒 | 上 + `startBudgetMargin` 5 秒 |
| `hub.StopBudget` | 28 秒 | 48 秒 | drain 5 + 1、upstream の停止（exec 15 = 5 + 10、docker 35 = 5 + 30）、shutdown 2、`Serve` の戻り 5 |
| relay が時間切れの hub を待つ | 30 秒 | 50 秒 | `StopBudget` + `stopBudgetMargin` 2 秒 |
| watchdog（S3 = (a)） | 33 秒 | 53 秒 | `StopBudget` + 5 秒 |
| `stop` の待ち | 38 秒 | 58 秒 | `StopBudget` + 10 秒 |
| C3 = (a) で、見分けだけを起動の前に行う | 131 秒（見分けは `/proc` か `proc_pidinfo` を読むだけ【推測: 1 秒より十分短い】） | 150 秒 | docker は `docker ps` の上限 `DockerCommandTimeout` 10 秒を足す |
| C3 = (a) で、壊す動作も起動の前に行う（C2 = (b)） | 146 秒 | 185 秒 | upstream の停止の分（exec 15、docker 35）を足す。docker は見分けの `docker ps` の 10 秒も足す |

- README §5.1 は、Codex の `startup_timeout_sec` を 150 以上にするよう案内している【読んだ: README §5.1】。C3 = (a) で見分けだけなら、docker の既定の 150 秒は案内の値と同じで余裕がない。壊す動作もするなら、docker の 185 秒に対して 150 では足りない。案内の値は、docker の予算に 10 秒の余裕を足して、見分けだけなら 160 以上、壊す動作もするなら 195 以上に変える（§16）。exec の 146 秒は 150 に収まるが、余裕は 4 秒。ほかの host（Claude Code、Cursor）の起動の待ちは、README に値がない（確かめていない）。
- 起動し直しの要求は、古い hub の停止（lock が空くまで、docker で約 48 秒）と新しい hub の起動を待つので、予算の1回分より長く待ちうる（README §6.3）。C3 = (a) は、これをさらに延ばす。
- 推奨の組（C2 = (a)、C3 = (b)）では、どの数字も変わらない。

## 14. 作者が決めた細部

合意済みの方針の範囲内で決めたもの。ユーザーの判断に当たるもの（前の版の A3、A9〜A18 の一部）は §13 に移した。

| # | 決めたこと | 理由 | 節 |
|---|---|---|---|
| A1 | `last` は来た時刻と終わった時刻の遅いほう | 長い SSE の直後に idle にしない（M1 §6.3） | §3.2 |
| A2 | idle の基準は `max(readyAt, last)` | 要求のない hub が最初の tick で終わらず、ready の前の要求も失わない | §3.2 |
| A3 | 見張りの間隔は `min(idle_timeout / 4, 30s)`、下限 10ms | 遅れは `idle_timeout` が 40ms 以上なら最大 25%（既定で 30 秒）。40ms より短い値では下限の 10ms が勝つ。テストの短い値でも回る | §3.3 |
| A4 | 判定と印を1つの鍵の中で行う（`claimIdle`） | 判定と印の間に要求が入る競合をなくす | §3.3 |
| A5 | idle の判定の所と優先（取り消し、upstream の終了、確認の失敗が先。idle の後でも確認の失敗が勝つ） | D26、D56 と口 (iii) を守る | §3.3 |
| A6 | idle の固定の行 | 人が読む。証拠としては使わない | §3.4 |
| A7 | health に `generation` と `activity`（構造体、`last_request` は文字列） | 古い hub と要求のない hub を分ける。relay は知らない欄を無視する | §2.2 |
| A8 | 記録は `meta.json` の1つ（`hub.pid` は作らない）。世代は乱数 | pid も記録に入る。ファイルを分ける益がない | §2.1 |
| A8b | 前の hub の残りを `leftovers` に写し続ける（8 件まで）。外すのは「もういない」か、いまの daemon に見えないときだけ | 新しい hub が記録を上書きしても、知らせる手がかりを失わない | §2.1、§4.2 |
| A8c | 記録に `start_budget` を書く | `stop` が起動の途中の hub を待つ長さ（S2）を、今の config に頼らずに決める | §2.1、§6.3 |
| A9 | `meta.json` の読みの決まり（link をたどらない、自分の、他人が読めない、64 KiB まで、版と欄と結びつけの確かめ、断ったものは残す） | 別の state dir を指す記録や壊れた記録に動かされない | §2.1 |
| A10 | `ProbeLock`（作らない）と `List` の誤りの扱い（state dir ごと） | 見るだけで `hub.lock` を作らない。1つの壊れた state dir で全部を止めない | §2.1、§6.1 |
| A11 | 見分けの分類（§4.4）。分けられないものは「分からない」 | §4.0 の決まり | §4.4 |
| A12 | label だけで見つけたコンテナは消さず、`doctor` が案内する | §4.0 の決まり（確かめられない） | §4.5 |
| A13 | `stop` の世代の手順と結果の種類 | 新しい世代を止めず、止めた世代の結果だけを言う | §6.3 |
| A14 | `ps` の欄と状態の名前 | README §8 の欄に状態を足した | §6.2 |
| A15 | `logs -f` の見張り（200ms、inode の変化で開き直す） | 交代についていく | §6.4 |
| A16 | 引数の組み合わせ（`--all` は `<name>` と `--root` と組まない、`ps` と `stop --all` は `git` を実行しない、予約名は完全一致） | 曖昧さをなくす。D65 のまま | §2.5 |
| A17 | 消すコマンドを作らない | 要る場面がない。消すと記録が消える | §6.5 |
| A18 | `doctor` の既定の確かめの一覧と、副作用と上限 | README §8 の項目と M2 の申し送り。O4 の (a) の部分 | §6.6 |
| A19 | 表示の逃がし（`%q` の形、1行） | 行の形で読む利用者とプログラムを守る | §10.2 |
| A20 | 差し替えの口は `internal/cli` の `completeDirs`。`TestMain` が空にする | D20 の理由（この Mac の本物の `op`） | §8.3 |
| A21 | `OpenPrivate` を全部の読む所と `hub.log` の追記に | M2-16 | §9.2 |
| A22 | `RespawnsPath` | M2-17 | §9.3 |
| A23 | コマンドの本体を `internal/ops` に置く | `internal/cli` を引数と終了コードだけにし、テストで直接呼べる形 | §1.2 |
| A24 | M2 の見直しの候補の扱い | 各行の理由 | §9.1 |
| A25 | 失敗の写しを、起動のときの fd から読む | 交代をしなくても無害で、交代をするなら要る | §7.2 |

## 15. 未決のこと、危険、M4 と M5 への申し送り

### 15.1 未決のこと

- §13 の判断点の全部。
- 優先（§3.3）の重なりは、実装の PR のテストで確かめる（§11.3）。

### 15.2 危険

- `ps` と `doctor` が lock を一瞬持つ間に、relay が「待っている」の行を出す（害はない。§6.1）。
- T1 = (a) なら、壁時計が後ろに戻ると、その分だけ長く token を持つ（§13.2）。
- `meta.json` を毎回の起動で書くので、state dir が書けない環境では、M2 より早く（起動の前に）失敗する。M2 でも `respawns` と `start-failed` を書くので、新しい要件ではない。
- C2 = (a) なら、kill -9 の後に残ったものの片づけは利用者の手になる。気づくのは `ps`、`doctor`、`hub.log` から。

### 15.3 本物を使う確かめ（手順だけ。M4 の手順書に足す）

`docs/manual-test.md` に「M3」の節を足す案（P8 で入れる）。どれも本物の Docker か本物の MCP host を使うので、ユーザーの確認の後に、ユーザーの Mac で行う。**github-mcp-server のバイナリはホストに入れない（D13）。** exec の確かめは、`docs/manual-test.md` §4 と同じく、テスト用バイナリの子（`hub.test hub-test-child`）とダミーの token（`github_pat_dummy` で始まる値）で行い、本物の `op` を使わない。本物の github-mcp-server を exec で起動する確かめは、`docs/manual-test.md` の #38 のとおり、M4 でユーザーが決める。

1. **kill -9 の後に何が残るか:** exec と docker を別々に行う。
   - exec: 一時の repo に、上のテスト用の子を exec で起動する config を置き、relay に JSON-RPC の行を手で送って hub を起動する。`ps` で `running` を見て、**kill の前に** `meta.json` から hub と子の pid と開始時刻を控える。hub の pid に `kill -9`。子が残ることを、控えた pid と開始時刻（`ps -o lstart= -p <pid>`）で見る。relay にもう一度要求を送り、新しい hub が起動し、`hub.log` に見分けの結果（C3 の答えの場所）が出ることを見る。`ps`、`doctor` の出力を見る。最後に、控えた pid と開始時刻が同じであることを確かめてから、子を手で止める（確かめに失敗したら止めない）。
   - docker: 本物の github-mcp-server の image とダミーの token で、外向きの通信を止めて行う（`docs/test-doubles.md` §2.3 の形を使えるかは、手順を書くときに確かめる）。kill の前に、記録のコンテナ名と `docker ps` の ID を控える。kill の後、`docker ps --filter label=mcp-repo-relay.key=<key>` でコンテナが残ること、`docker run` の CLI のプロセスが残るかを見る。`doctor` の案内を見る。最後に、控えた ID で手で消す。
2. **`stop` の時間（本物の Docker）:** `stop` の各段（health を聞く、止まってもらう、lock が空く、見分け）の時刻を、`stop` の stderr と `hub.log` の行の時刻で測る。全体が `StopBudget` + 10 秒（58 秒）に収まること、結果の行と終了コード（O1）。Docker Desktop を止めた状態での `stop`（見分けが「分からない」になり、終了コード 4 と案内）。
3. **眠りと idle（macOS）:** `idle_timeout = "2m"` で hub を起動し、すぐに Mac を 10 分ほど眠らせる。起きた後、`hub.log` の idle の行の時刻が、起きた時刻の直後（見張りの間隔、30 秒以内）であることを見る（T1 の【推測】の確かめ）。時刻を手で戻す確かめは、システムの設定の変更になるので行わない。
4. **GUI の host での PATH の補完:** README §12 の M4 の項目のまま。端末から実行した `doctor` は、端末の環境を見るだけで、host が渡した環境は分からない。host から起動された relay と hub の環境で見る: hub の `hub.log` の PATH の補完の行（足したフォルダ）と、`/opt/homebrew/bin` の `op` と `docker` が見つかったこと（起動が通ること）。
5. **`hub.log` の大きさ:** 本物の host で1日使った後の `hub.log` の大きさを記録し、L1 の 10 MiB を直すかを決める。

### 15.4 M4 と M5 への申し送り

- M4: §15.3 の 1〜5。`idle_timeout` の既定（30 分）が実際の使い方に合うか。O4 = (a) を選んだ場合の `doctor --start`。
- M5: 版の食い違い（M2-20）の案内（古い hub は C5 の案内で手で止める）。macOS のランナー（README §11-10）。state dir を消すコマンドが要るか（§6.5）。

## 16. README に入れる変更（P8 で入れる。推奨の組のとき）

判断点の答えが推奨と違えば、その行を答えに合わせる。

| 節 | いまの文 | 変える形 | 依る判断点 |
|---|---|---|---|
| 冒頭の状態の段落 | idle での終了、運用コマンド、PATH の補完は、まだない | M3 で入ったこと（idle、見分けと案内、`ps`/`stop`/`logs`/`doctor`、PATH の補完）に書き換える | — |
| §4.2 hub | idle の終了は M3 で入れる | 「`idle_timeout` 後に upstream ごと終了する」に | — |
| §5.1 PATH | 実装の形は M3 で決める | 「relay、hub、運用コマンドの入口で、子に渡す環境の PATH の末尾に足す。自分のプロセスの環境は書き換えない」（§8.1） | H1 |
| §5.1 起動の待ち | 131 / 140 秒、Codex の `startup_timeout_sec` は 150 以上 | 推奨の組では変えない。C3 = (a) なら、値を §13.9 の表に合わせ、Codex の案内を docker の値より大きく（見分けだけなら 160 以上、壊す動作もするなら 195 以上） | C2、C3 |
| §5.2 `idle_timeout` の行 | 正の値 | 「正の値。数分より短い値は勧めない（ready の直後に終わりうる。起動し直しの上限に当たりうる）」 | I3 |
| §6.1 state dir | `hub.pid` と `meta.json` は M3 で足す（ps が要るなら）。hub が受けるパス | `meta.json`（§2.1 の欄。secret を含まない）と `hub.log.1` を並べに足す。`hub.log` の交代の行 | C1、L1 |
| §4.2 hub、§7 の表 | 受けるパスは `/mcp` と `/_relay/health` だけ | `/_relay/stop`（世代つき。§13.4 の S1）を足す | S1 |
| §6.2 起動 | 待ちの式、手順 | `--state-dir`、記録を書くこと。推奨の組では待ちの式は変えない | C1、C3 |
| §6.3 終了 | idle の終了は M3 で入れる。後始末が固まったときは M3 で検討 | `last` の定義と基準（§3.2）と時計（T1）、本文の読みの期限（I4）、idle の判定の所と優先（§3.3）、止め方（I1）と終了コード（I2）、固定の行、watchdog（S3）、SIGHUP（S5）、K1b の数え方（I3） | I1〜I4、T1、S3、S5 |
| §7 の表 | 長寿命の token: `idle_timeout` と `stop` は M3 | 「M3 で入った」に。`idle_timeout` は絶対の上限でないこと（開いた応答）。`hub.log` は secret が出ないとは言えないこと（§10.2）。他人のものに signal を送らない、消さない決まり（§4.0）の行 | I4、L2 |
| §8 コマンドの一覧 | `ps`、`stop`、`logs`、`doctor` の説明。`doctor` の「upstream の起動試験」。「not implemented で 1」 | §6 の入力と出力。`stop` の止め方（S1）と待ち（S2）。`logs --raw`（L2）。`doctor --start`（O4）。運用コマンドの終了コードの表（O1） | O1〜O4、L2、S1、S2 |
| §8 hub の表と箇条 | 0 の意味、4 の意味。「プロセスとコンテナには案内を出すだけで、消さない（消すのは M3）」 | 0 に idle を足す（I2）。4 に watchdog を足す（S3）。「消すのは M3」を「M3 は見分けて知らせる。自分のものと確かめられないものには何もしない」に（C2） | I2、S3、C2 |
| §8 hub の内部のフラグ | `--lock-fd` など | `--state-dir`（任意。`--lock-fd` と同じ `hub.lock` であることを確かめる） | C1 |
| §10 | — | D76 以降に、§13 の決定を足す。D20 の「形は M3 で決める」、D44 の「強制終了の口は M3 で検討する」に、決まった形を指す一文。D21 に `/_relay/stop`（S1）。D51 に読みの期限（I4）。D64 に idle の扱い（I3）。D43 は (a) なら補足だけ | 全部 |
| §12 の M3 | 着手の前の箇条、完了条件 | 「完了」にし、決まったことの節を指す。完了条件を K1 の形に | K1 |
| §14.1 | PATH の補完が入ったら、テストは補うフォルダを差し替える | 差し替えの口の名前（`completeDirs`）と、`TestMain` が空にすること | H1 |

CLAUDE.md のレイアウトの行（`internal/ops` を足す）は、実装の PR のときにユーザーに聞く（オーケストレーターの扱い）。

## 17. 確かめたこと

- 【実測】はない。このメモの作業では、Go の試しも、テストも実行していない。
- 【読んだ】の出どころ: README（§4〜§8、§10 の D20、D21、D26、D29、D30、D37、D38、D43、D44、D47、D48、D50、D51、D56、D62〜D66、D69、D71〜D75、§11、§12 の M3 と M4、§14）、`docs/design/m1-hub.md`（§1、§2.1、§6.3、§8、§10.1、§11.2）、`docs/design/m2-relay.md`（§0、§1、§3.5、§4.3、§5.7、§6.3、§6.7、§7.1、§8、§12.2、§16）、`docs/design/m2-owner-check.md`（§7.2、§7.3、§10.3.1 の口 (ii)、§11.3）、`docs/test-doubles.md`（§1.1、§2.2、§2.3、§6、§7）、`docs/manual-test.md`（節の見出し、§4 の準備、#38）。main（`d536507`）のコード: `internal/hub`（`run.go` の手順 9、`finish`、定数、`server.go` の `Drain`、`Shutdown`、`Activity`、`forward`、`proxyError`、`serveHealth`、transport の `DialContext`、`budget.go`、`run_docker.go`）、`internal/relay`（`relay.go` の `respawnGate` と `stoppedNotVerified`、`start.go` の `start`、`underLock`、`spawn`（`os.Executable`）、`ready`、`failed`、`timedOut`、`hubLogEnd`、`hubLogLines` と写しの上限、health の読みの上限、`proxy.go` の送り直しと session の 404、`hubrole_test.go` のフラグ）、`internal/cli`（`cli.go`、`hub.go`、`relay.go` の定数、ファイルの一覧）、`internal/state`（宣言の一覧、`Home`、`Dir`、`Open`、`TryLock`、`Reserved`、`ValidName`、`SocketPath`）、`internal/procenv`（`LookPath`、`Get`、`CleanPath`）、`internal/upstream`（`exec.go` の `StartExec`、`docker.go` のログの行と定数、`owner_darwin.go` の `readStamp`、`upstream.go` の `CheckOwnerSupport` と定数）、`internal/secret/redactor.go`、`internal/config`（`idle_timeout` の既定と検証）。
- Codex のレビュー（1回目）の指摘は、上のコードで1件ずつ確かめてから直した。確かめた結果は PR の本文の表。
