# M2（relay）の設計メモ

M2（README §12）の relay の側の設計。M1 の `docs/design/m1-hub.md` と同じく、レビューとユーザーの判断を経て、M2 の実装の仕様になる。実装のワーカーとレビュー役は、§3 の宣言と規則を package 間の契約として扱う。契約を変える必要が出たら、実装の前に報告する。

- 作成: 2026-12-04。ユーザーの決定（2026-12-04）により、MCP host の確認（`docs/host-protocol-probe.md`）を待たずに書いた。**host の確認に左右される箇所は「(C) 未決」として空けてある**（§0 の表の (C) と §10）。確認が済んだら、そこを埋める。
- 対の設計メモ: `docs/design/m2-owner-check.md`（D53 の listener の持ち主の確認。hub と upstream の側。M2 の最初の PR）。このメモはその中身を設計しない。2本の間の取り決めは §11。
- 前提: README §3〜§8、§10（D1〜D53）、§11、§12 の M2 と M3、§14、§15。`docs/design/m1-hub.md`（M2 への申し送りの全部）。`progress.md` §2、§4。`docs/host-protocol-probe.md`、`docs/investigation/m0-github-mcp-server.md`、`docs/test-doubles.md`、`docs/manual-test.md`。main（`5324d30`）のコード。
- 印: **【実測】** はこのメモの作業で試したこと（条件は §17）。**【読んだ】** はコード、文書、仕様を読んだだけのこと（出どころを添える）。**【推測】** は試しても読んでもいないこと。印のない細部は、合意済みの方針の範囲内でここで決めたもの（§0 の (A)）。
- README と、このメモ以外の文書は、この PR では変えない。README に入れる変更は §15 に案として並べる。

## 0. 対応表

もとの資料の項目を1行ずつ並べ、3つに分ける。**(A)** 合意済みの方針の範囲内で、このメモが決めた。**(B)** ユーザーの判断が要る（§14 の番号）。**(C)** MCP host の確認待ち（確認の何が決めるか、決まると変わる節）。「→」は、このメモの節。

### 0.1 README §12 の M2 の「着手の前に」

| # | 項目 | 分類 | 決めたこと、または問い |
|---|---|---|---|
| S1 | 各 host が使うプロトコルの版を先に確かめ、2026-07-28 のヘッダを作るかを決める（D14） | (C)、README の変更 | 2026-12-04 の決定で、設計メモは先に書く。確認で決まるのは `server/discover` に返す code と、ヘッダを作るか（§10）。この行の文面は §15 で直す案 |
| S2 | 運転中に upstream が終わったときの relay と hub の動きの見直し（D26） | (B) B2 | 推奨: hub は D26 のまま。relay は、要求が来たときに hub がいなければ、もう一度 hub を起動する（idle の終了（M3）と同じ経路）。session を持つ upstream では起動し直さない。起動に失敗したら繰り返さない →§8 |
| S3 | listener の持ち主の確認（D53）の前提と細部 | もう1本のメモ | relay の側で決めるのは、hub を session leader として起動する形だけ（(A) →§5.3）。細部は `m2-owner-check.md`。要求は §11 |
| S4 | relay が hub の ready を待つ時間を §6.2 の式で決める | (A) | 式を hub の側の関数 `hub.StartBudget` に置き、relay は余裕 5 秒を足す。既定の docker で 140 秒、exec で 130 秒 →§5.5 |
| S5 | relay が key を計算した config の内容を hub に渡す口 | (A) | 内容を hub の stdin（pipe）で渡し、sha256 を引数で渡して hub が照らし合わせる（`--config-stdin`、`--config-sha256`）→§5.2 |
| S6 | コンテナに key の label を足す | (A) | `mcp-repo-relay.key=<key>`。`hub.RunOptions.Key` から →§3.4 |
| S7 | hub の stderr を pipe ではなくファイル（`hub.log`）に向ける | (A) | stdout と stderr の両方を `hub.log`（追記、0600）に向ける。relay は、起動の失敗のときだけ、その回の WARN と ERROR と `mcp-repo-relay: ` の行を自分の stderr に写す →§5.3、§5.7 |
| S8 | hub の終了を待つとき、1 以外の 0 でない終了で残りを探す（D48）。1 を除くか | (A) | M2 の relay が「探す」のは socket の掃除と、残りうるものの案内まで。コンテナとプロセスを消すのは M3。1 も除かない（どの 0 でない終了でも同じ扱い。案内の文だけを分ける）→§5.7 |
| S9 | `stop` と掃除（M3）は終了コードに頼らない方法で残りを探す | (A)（B1 に依る） | B1 の推奨（hub が lock を持ち続ける）なら、「hub が生きているか」は lock で分かる。M3 の `stop` はこれを使える →§5.1、§16 |
| S10 | hub を止める側は、全体の上限を待ってから SIGKILL | (A) | relay が hub を止めるのは、自分が起動した hub が待つ時間を超えたときの SIGTERM だけ。SIGKILL は送らない →§5.5 |
| S11 | relay を子として起動するテストの harness は `raceexit.RequireNoReport`。relay の役には `GORACE` を渡さない（D42） | (A) | relay の stderr に加えて、切り離した hub の `hub.log` も渡す →§12.2 |
| S12 | hub が返した失敗と、途中で切れた応答を、host にどう返すか | (A) | relay が作る JSON-RPC の error の形を決めた（code -32603 と `data`）→§7 |
| S13 | relay の signal の扱い（`internal/cli` の入口で捕まえる。止まり方が違うなら hub の処理を流用しない） | (A) | relay の入口で捕まえる。1回目で穏やかに止まり（最大 1 秒）、2回目ですぐ終わる。SIGPIPE は hub と同じ形で受ける →§9 |

### 0.2 README §12 の M2 の「relay が hub の応答を読むときの決まり」

| # | 項目 | 分類 | 決めたこと |
|---|---|---|---|
| R1 | hub の印は、ヘッダの `X-Relay-Error` からだけ読む。trailer は見ない | (A) | そのとおり →§7.1 |
| R2 | 印のない 400、431、501 は upstream のものとは限らない | (A) | 印のない 2xx 以外は、すべて「hub か upstream が受け付けなかった」として、HTTP の status だけを入れた error にする。本文は、同じ id への JSON-RPC の応答のときだけ素通し →§7.2 |
| R3 | health の 503 には印がない | (A) | relay は health を、`/mcp` とは別の関数で読む（status と JSON の `status`）→§5.4 |
| R4 | idle の接続が閉じる瞬間の POST の 502。relay の再試行か、hub の `idleConnTimeout` か | (B) B4 | 推奨: M2 では再試行しない（fail-loud）。M4 で本物の upstream で起きるかを見る →§7.5 |
| R5 | 413 `request_too_large` と 400 `bad_request`。知らない code は hub の失敗 | (A) | code ごとの扱いの表 →§7.1 |
| R6 | 200 の応答でも途中で終わりうる。`tools/call` は無条件に再試行しない | (A) | 応答が届く前に終わった本文は、その要求の失敗。再試行は「hub に要求を書き切れなかった」ときだけ →§7.3、§7.5 |
| R7 | 64 MiB を超える本文は relay が先に断る。hub への書き込みのエラーは「hub が受け付けなかった」 | (A) | 行の長さで断る（送らない）。書き切れなかったことは `httptrace` の `WroteRequest` で知る →§6.2、§7.5 |
| R8 | relay は、応答を待たずに本文を送り切る | (A) | Go の `http.Transport` のまま。本文は `bytes.Reader` で渡す →§6.3 |

### 0.3 README §12 の M2 の範囲の箇条書きと、完了条件

| # | 項目 | 分類 | 決めたこと |
|---|---|---|---|
| M1 | 持ち主の確認（M2 の最初の PR。hub を session leader として起動する前提） | もう1本のメモ | PR の順は §13 |
| M2 | repo root と key の計算、state dir、flock、hub の spawn と ready 待ち、stale の掃除 | (A)、ただし lock の持ち方は (B) B1 | →§4、§5 |
| M3 | macOS 固有の挙動を `scripts/test-darwin.sh` で確かめる。CI に macOS のランナーを足すか（D16） | (A) と (B) B5 | テストは §12.4。ランナーは推奨「足さない」 |
| M4 | stdio ⇔ Streamable HTTP の中継（`Mcp-Session-Id`、SSE の応答と通知の書き出し） | (A) | →§6 |
| M5 | 完了条件: 並列に N 個の relay で hub は1つ、全セッションで tool 呼び出しが成功。別の repo root で別の hub。config を変えると別の key。自動テストにする | (A) | →§12.1 |

### 0.4 `progress.md` §4 の「M2 で決める」

| # | 項目 | 分類 | 決めたこと、または問い |
|---|---|---|---|
| P1 | server 名とサブコマンド名の衝突 | (B) B3 | 推奨: 予約名にする（CLI の形は変えない）→§3.5 |
| P2 | `.golangci.yml` の `fmt.Fprint*` の errcheck 免除の見直し | (A) | 免除は残す（stderr の診断用）。relay の stdout への書き込みは `fmt` を使わず、専用の writer がエラーを見る（契約）→§6.5 |
| P3 | CI に macOS のランナーを足すか | (B) B5 | 推奨: 足さない →§14 |
| P4 | socket のパスの長さと配置（README §6.1） | (A) | state dir の下に収まらないときは、`$TMPDIR` の下の 0700 のフォルダに置き、選んだパスを state dir に記録する →§4.4 |
| P5 | D14 の確認の結果で、2026-07-28 のヘッダを作るか | (C) | →§10 |

### 0.5 `docs/design/m1-hub.md` の M2 への申し送り

| # | 出どころ（M1 のメモ） | 項目 | 分類 | 決めたこと |
|---|---|---|---|---|
| H1 | §1 入口の行 | `--key`、detach、relay からの起動 | (A) | hub の引数に `--key`、`--config-stdin`、`--config-sha256`、`--lock-fd` を足す →§3.4。detach は §5.3 |
| H2 | §1 config の行、§11.2 の最後 | relay が key を計算した内容を hub に渡す口 | (A) | S5 と同じ |
| H3 | §1 socket の行、§6.4 | パスの決定、state dir、lock、stale の掃除 | (A) | →§4、§5 |
| H4 | §1 PATH の行、D29 | relay の側の解決（`git`） | (A) | `procenv.LookPath` で、relay の環境の PATH（`CleanPath` の後）だけで探す →§4.1 |
| H5 | §1 ログの行 | `hub.log`、`meta.json` | (A) | `hub.log` は M2。`meta.json` と `hub.pid` は M3（M2 は health の `pid` で足りる）→§4.3 |
| H6 | §1 label の行、§5、D50 | key の label | (A) | S6 と同じ。乱数の衝突（2^-32）は D50 のまま |
| H7 | §1 D14 の行、§6.2 の末尾 | `server/discover` の扱い。`Mcp-` のヘッダを hub が通すこと | (A) と (C) | relay が自分で答え、hub に送らない（D14）。code は (C) →§10 |
| H8 | §4 の末尾、D31 | ready 待ちの時間の式 | (A) | S4 と同じ |
| H9 | §5.1、D52 | relay は ready の直後に `initialize` を送る見込み | もう1本のメモ | relay は、ready の後に最初の要求を待たずに送る（遅らせない）。窓はもう1本が閉じる →§11 |
| H10 | §6.2（trailer）、§6.3（印） | 印はヘッダからだけ。印のない 400、431、501。`OPTIONS *` の 200 | (A) | R1、R2。relay は `OPTIONS` を送らない |
| H11 | §6.3（F と G のレビュー、D51 の補足） | idle の接続の 502。1バイトも書けなかった場合の区別 | (B) B4 | R4 と同じ |
| H12 | §6.3（D51） | 知らない code、200 の途中の終わり、本文を送り切る、予告なしの切断、64 MiB の 413 が届かない | (A) | R5〜R8 と同じ。予告なしの切断は §7.3 |
| H13 | §6.3 の止め方の表、D37 | hub が止まるまでの全体の上限を待つ側の根拠に | (A) | `hub.StopBudget` に置く →§5.5 |
| H14 | §6.4 | state dir は 0700。親より上は見ない | (A) | →§4.3 |
| H15 | §7（D48、D47）、§11.2（`log.Fatalf`） | 1 以外の 0 でない終了で残りを探す。1 も探すか | (A) | S8 と同じ |
| H16 | §7（D45）、PR #23 の申し送り | relay の止まり方と signal | (A) | S13 と同じ |
| H17 | §8（stderr が詰まる） | hub の stderr をファイルへ | (A) | S7 と同じ |
| H18 | §8（D42） | relay の役に `GORACE` を渡さない。harness は出力を見る | (A) | S11 と同じ |
| H19 | §10.1 の U8（D43） | 切り離した hub が SIGHUP を受けたらどうするか | M3 | M2 では変えない（session leader で制御端末がないので、端末からは来ない【読んだ: setsid(2)】）→§16 |
| H20 | §11.2（kill -9） | 残る upstream の掃除 | M3 | M2 は socket だけを片づける。kill -9 の後に次の relay が hub を起動し直すことは M2 で成り立つ →§5.6 |

### 0.6 README §11（未決事項）のうち M2 に関わるもの

| # | 項目 | 分類 | 決めたこと |
|---|---|---|---|
| U1 | §11-2 host ごとの起動時の cwd | (C)（M4） | relay は cwd から `git` で repo root を求め、`--root` で上書きできる。cwd が repo root にならない host の回避策（`--root ${workspaceFolder}` など）は確認の後に README に書く →§4.1、§10 |
| U2 | §11-3 Go SDK を使う範囲 | (A) | relay は自前（`net/http` と行の読み書き）。SDK はテストだけ →§6 |
| U3 | §11-6 socket のパスの長さと配置 | (A) | P4 と同じ |
| U4 | §11-10 CI に macOS のランナー | (B) B5 | P3 と同じ |

### 0.7 README §4.3、§4.4、§6.1〜§6.4、§8 の relay の振る舞いのうち、形が決まっていないもの

| # | 出どころ | 項目 | 分類 | 決めたこと |
|---|---|---|---|---|
| A1 | §4.2、§4.3 | relay は flock を取り、hub が ready になったら lock を放す | (B) B1 | 推奨: lock を hub に引き渡し、hub が終わるまで持たせる（README の順の変更）→§5.1 |
| A2 | §4.4 | `Mcp-Session-Id` を覚えて以後の要求に付ける | (A) | `initialize` の応答のヘッダから。404 の扱い →§6.4 |
| A3 | §6.1 | key は sha256 の「先頭16文字程度」 | (A) | 先頭 16 桁の16進（64 bit）→§4.2 |
| A4 | §6.1 | state dir の置き場所と、`hub.sock`、`hub.pid`、`hub.lock`、`hub.log`、`meta.json` | (A) | M2 で作るのは `hub.lock`、`hub.log`、`hub.sock`（または §4.4 の記録）、`start-failed`。`hub.pid` と `meta.json` は M3 →§4.3 |
| A5 | §6.1 | socket だけを `$TMPDIR` の下に置く場合 | (A) | P4 と同じ |
| A6 | §6.2 の 2 | health check の読み方 | (A) | R3 と同じ。`key` の一致も見る →§5.4 |
| A7 | §6.2 の 2 | stale の掃除と、`setsid` で detach、stdio を `/dev/null` と log へ | (A)（stdin は README と違う） | stdin は config を渡す pipe（S5）。stdout と stderr は `hub.log` →§5.3 |
| A8 | §6.2 の 3 | 待つ間、stderr に「1Password の承認待ち」と出す | (A) | 起動を始めたときに1行（承認が出うること、最大で待つ秒数）→§5.5 |
| A9 | §6.3 の最後 | hub が異常終了しても、次の relay が stale を検知して起動し直す | (A) | lock が空いていれば hub はいない →§5.6 |
| A10 | §6.4 | key の単位は `--show-toplevel`（worktree ごと） | (A) | そのとおり。realpath に通す →§4.1 |
| A11 | §8 | relay の CLI（`<name> [--root] [--config]`）と終了コード | (A) と (B) B3 | 形は README のまま。終了コードは 0〜3 →§3.5、§9.2 |
| A12 | §4.2 | relay は secret を一切扱わない | (A) | relay は config を parse するが、値を出さず、secret を解決しない →§4.2 |
| A13 | §5.1 | PATH の補完 | M3 | M2 の relay は補わない（`git` は relay の環境の PATH で探す）→§16 |

### 0.8 MCP host の確認（`docs/host-protocol-probe.md`）から来るもの

| # | 項目 | 分類 | 確認が決めること → 変わる節 |
|---|---|---|---|
| C1 | 最初のメッセージ（`initialize` か `server/discover` か）と、error の後に `initialize` に戻るか、どの code で | (C) | relay が `server/discover` に返す code（いまは `-32601` を置く）→§10.2 |
| C2 | どの code でも戻らない host があるか | (C)、その後 (B) | ヘッダを作る（D14 の変更）か、その host を外すか →§10.3 |
| C3 | host が起動の待ちをどこで打ち切るか（Codex の `startup_timeout_sec` は既定 10 秒【読んだ: probe の手順書 §4.2】。Claude Code は stdio の server の起動に 3 秒を超えると新しい版で接続しないことがある【読んだ: 手順書 §10。原文は未確認】） | (C) | README §5.1 に書く案内（Codex の `startup_timeout_sec` を延ばす、など）→§10.4、§15 |
| C4 | Claude Code の「新しい版を尋ねるのを 7 日間省く」が relay に効くか | (C) | relay の動きは変えない見込み。README に注記するか →§10.4 |
| C5 | Cursor に `type: "stdio"` が要るか | (C) | README §5.1 の例 →§15 |
| C6 | host が渡す環境（Codex の `env_vars` など）。PATH が狭いか | (C)（PATH は M4） | hub の環境は最初に起動した relay の環境（README §5.1 の注意）。relay は変えない →§10.4 |
| C7 | host が relay を止める手順（stdin を閉じるか、signal か）と stderr の扱い | (C) | relay は両方に備える（§9）。確かめるのは、それで足りるか |

### 0.9 集計

表の行は 80。主な分類で数えると、(A) 59 行、(B) 10 行（問いは B1〜B5 の5つ）、(C) 11 行（項目は C1〜C7 の7つと、それに当たる S1、P5、U1、H7 の一部）。もう1本のメモに属するものは 3 行（S3、M1、H9）、M3 に回すものは 3 行（H19、H20、A13）。(A) と (C) の両方に当たる行（H7）は (C) に数えた。

## 1. 範囲

| 項目 | M2 でやること | 後に送るもの |
|---|---|---|
| relay の入口 | `mcp-repo-relay <name> [--root <dir>] [--config <file>]`。予約名（B3） | `--share-worktrees`（README §6.4。v2 の候補） |
| repo root、key、state dir | §4 の全部。socket の置き場所の決め方 | `hub.pid`、`meta.json`（M3 の `ps`） |
| hub の起動と再利用 | lock、spawn（session leader、`hub.log`）、ready 待ち、stale な socket の片づけ、起動の失敗の扱い（§5） | 残ったコンテナとプロセスの掃除（M3。key の label は M2 で付ける） |
| 中継 | stdio ⇔ Streamable HTTP（§6）、hub の失敗の見せ方（§7） | GET の SSE、途中で切れた SSE の再開（§6.7。必要になったら） |
| 運転中に hub が終わったとき | 要求が来たときに起動し直す（B2 の推奨。§8） | idle timeout そのもの（M3）。hub が upstream を起動し直す形（B2 の採らない案） |
| signal と終了コード | relay の分（§9） | hub の watchdog、切り離した hub の SIGHUP（M3） |
| プロトコルの版（D14） | `server/discover` に relay が自分で答える。code は (C) の仮置き（§10） | ヘッダを作る（C2 の結果しだい） |
| PATH | relay は補わない。`git` は relay の環境の PATH だけで探す | 補完（M3。D20） |
| `ps`、`stop`、`logs`、`doctor`、`init` | なし（いまの「not implemented yet」のまま） | M3、M4 |
| hub の側 | relay が使う口だけを足す（§3.4）。持ち主の確認はもう1本 | - |

**M2 で最低限要るもの（stale な socket と lock）:** stale な socket は、M2 の relay が片づける（lock が空いていて、socket に接続できないとき。§5.6）。lock は、プロセスが死ねば kernel が放す（§17 の【実測】）ので、stale な lock は起きない。hub が kill -9 されたときに、次の relay が hub を起動し直すこと（README の M3 の完了条件の後半）は、M2 の形で成り立つ。残った upstream（exec のプロセス、コンテナ）を消すのは M3。

## 2. package の境界

```
cmd/mcp-repo-relay ─▶ cli ─┬▶ relay（新規。stdio ⇔ hub、hub の起動と再利用）─┬▶ state（新規。root、key、state dir、lock、socket のパス）
                           │                                               ├▶ hub（定数と、待つ時間の関数だけを使う）
                           │                                               └▶ config（Parse だけ）
                           └▶ hub（hub サブコマンド。M1 のまま、§3.4 の口を足す）
state ─▶ procenv（git の解決）
```

- `relay` は `secret` と `upstream` を使わない（hub の package を import するので、バイナリには入る。同じバイナリなので問題はない）。relay が secret を扱わない（README §4.2）ことは、この import の形で守る: relay は `config.Parse` の結果のうち `Upstream.Kind` と `Upstream.ReadyTimeout` しか読まない。
- `state` は `hub` も `relay` も import しない。socket のパスの上限は、`state` の関数に引数で渡す（`hub.SocketPathLimit()` を `relay` が渡す）。
- `internal/testutil` を import するのは `_test.go` だけ（いまのまま）。

## 3. 契約

M1 のメモ §2.2 と同じく、下の宣言は実装の PR が本体を書く。非公開の field は例。公開の名前、型、引数、戻り値は、変えるなら実装の前に報告する。宣言はコンパイルして確かめていない（M1 のメモ §11.1 のような下書きの build はしていない）。

### 3.1 `internal/state`

```go
package state

// ResolveRoot は --root の値を、絶対パスにして symlink を解いた（filepath.EvalSymlinks）フォルダのパスにする。
// フォルダでなければエラー。git は実行しない。
func ResolveRoot(dir string) (string, error)

// RepoRoot は dir で `git rev-parse --show-toplevel` を実行し、その出力を ResolveRoot に通して返す。
// git は env の PATH だけで探す（procenv.LookPath。env は CleanPath の後のもの）。子に渡す環境は env、stdin は /dev/null、
// stdout は 4 KiB まで、stderr は捨てる。期限は ctx（呼ぶ側が 10s を付ける）。git の文言はエラーに入れない
// （終了コードだけ。"not inside a git repository (git exited with status 128); use --root"）。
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

// Reserved は予約名（B3 の推奨: ps、stop、logs、doctor、init、hub、version、help、run、relay、status）。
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
func (d *Dir) SocketPath(limit int) (path string, ok bool, err error)

// ChooseFallbackSocket は、<TMPDIR か /tmp>/mcp-repo-relay-<uid>/<key>.sock を選び、そのフォルダを 0700 で作って確かめ、
// <Path>/socket-path に書く（0600、書き換えは rename で）。lock を持っている間だけ呼ぶ。limit に収まらなければエラー。
func (d *Dir) ChooseFallbackSocket(env []string, limit int) (string, error)

// RemoveStaleSocket は path が socket なら消す（Lstat。symlink や普通のファイルは消さずにエラー）。なければ何もしない。
func RemoveStaleSocket(path string) error

// Lock は hub.lock の flock（LOCK_EX）。
type Lock struct{ f *os.File }

// TryLock は LOCK_NB で取る。ほかが持っていれば ok=false（エラーではない）。
func (d *Dir) TryLock() (l *Lock, ok bool, err error)

// File は、hub に引き渡すための開いたファイル（exec.Cmd.ExtraFiles に入れる）。B1 の推奨の形でだけ使う。
func (l *Lock) File() *os.File

// Close は自分の fd を閉じる。hub に引き渡した後は、hub が持ち続けるので lock は残る。
func (l *Lock) Close() error

// MarkStartFailed は <Path>/start-failed に、起動の失敗を1行で書く（終了コードか "timeout" と時刻）。lock を持っている間だけ呼ぶ。
// ClearStartFailed は消す。StartFailedSince は、記録の時刻（ファイルの mtime）が t 以後なら true と、その1行を返す。
func (d *Dir) MarkStartFailed(what string) error
func (d *Dir) ClearStartFailed() error
func (d *Dir) StartFailedSince(t time.Time) (bool, string, error)
```

- 規則: `state` は自分のプロセスの環境を読まない（`os.Getenv` を使わない。hub の `RunOptions.Env` と同じ考え）。テストが環境を並列に差し替えられるため。
- `git` の解決は `procenv.LookPath`（D29 の relay の分）。`GIT_DIR` などの `GIT_*` は、渡された環境のまま（取り除かない。利用者が意図して設定したものと読む。§16）。

### 3.2 `internal/relay`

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
	StartBudget time.Duration // ready を待つ上限（既定は hub.StartBudget に余裕 5s を足したもの。§5.5）
	Stdin  io.Reader // host からの JSON-RPC（行区切り）
	Stdout io.Writer // host への JSON-RPC だけ。relay は専用の writer を通してだけ書く（§6.5）
	Stderr io.Writer // 診断（`mcp-repo-relay: ` で始まる行）
}

// Run は stdin が閉じるか ctx が終わるまで中継する。正常な終わり（stdin の EOF、ctx の取り消し）は nil。
// それ以外は *Error。Run は hub を止めない（hub は共有）。
func Run(ctx context.Context, o Options) error

type Kind int

const (
	KindPrecondition Kind = iota + 1 // socket のパス、key の違う hub が socket にいる、など（終了コード 1）
	KindStart                        // hub を ready にできなかった（終了コード 2）
	KindLost                         // 運転中に hub か session を失い、続けられない（終了コード 3）
)

type Error struct {
	Kind Kind
	Err  error
}
```

- 規則（stdout）: relay が stdout に書くのは、1行に1つの JSON-RPC のメッセージだけ。書き込みは1つの writer（mutex つき）を通し、エラーを見る。書けなくなったら、中継をやめて nil で戻る（host がいなくなった）。
- 規則（stderr とエラー）: relay が書くもの（stderr、`Error` の文言、relay が作る JSON-RPC の error）に、メッセージの本文、ヘッダの値、hub か upstream が決められるバイト列、`net/http` のエラーの文言を入れない（D34 を relay にも当てる。外の package のエラーは固定の分類と型の名前だけ）。例外は、起動の失敗のときに `hub.log` から写す行（§5.7。hub が自分で書いた行だけ）。
- relay は secret を扱わない。config の値（`[inject.*]` の値、`args`）を出さない。出してよいのは、server 名、root、config のパス、key、state dir と socket のパス、終了コード、method の名前。

### 3.3 `internal/cli`

```go
// Run は stdin を受け取るように変える（relay が使う）。main は os.Stdin を渡す。
func Run(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int
```

- relay の入口（`runRelay`。§9）は、`args[0]` が予約名でもフラグでもなければ、それを server 名として扱う。いまの `default` の分岐を置き換える。
- relay の入口でやること（順番）: SIGPIPE を受ける（D46 と同じ形）、標準の `log` を中身を出さない writer に向ける（D34 と同じ形。relay の `http.Transport` が hub ごしに届いた upstream のバイト列を引用しうるため）、signal を捕まえる（§9.1）、フラグ、root、config の読み込みと `config.Parse`（誤りは relay が出して終了コード 1。hub を起動しない）、`state.Open`、`relay.Run`。
- 終了コードの対応は §9.2。

### 3.4 hub の側に足す口（このメモが決める分）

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
)

// StartBudget は、hub を起動してから ready になる（か、失敗して戻り始める）までの最悪の時間（README §6.2 の式）:
// docker なら image の確認の上限（10s）+ secret の解決の上限（90s）+ op を止めて戻るまで（2×KillGrace + 1s）+ cfg の ready_timeout
// + 持ち主の確認が足す時間（もう1本のメモ。§11）。式の部品の値は、それぞれの package の定数から取る。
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
| `--lock-fd <n>` | B1 の推奨の形でだけ使う。hub は、最初に（子を起動する前に）その fd に close-on-exec を立て、プロセスが終わるまで閉じない（`os.NewFile` の `*os.File` を、GC の finalizer が閉じないように、プロセスの終わりまで参照を持つ）。fd が開いていなければ終了コード 1 |

- `--config-stdin` の読み込みと digest の照らし合わせは cli が行い、`RunOptions.ConfigData` に渡す（`hub.Run` は検証済みの内容を受け取る）。
- 前景で動かす hub（M1 の形）は、これらのフラグなしで、いままでどおり動く。

### 3.5 server 名と CLI の形（B3）

- 推奨（N1）: CLI の形は README §8 のまま（`mcp-repo-relay <name>`）。`state.Reserved` の名前は server 名にできない（`mcp-repo-relay stop` は `stop` サブコマンドになる）。予約名には、いまのサブコマンドに加えて、将来の候補（`run`、`relay`、`status`）を先に入れておく。`-` で始まる名前は形の検査で断る。
- 予約名の `.toml` を置いても、relay からは使えない。M4 の `init` が予約名を作らないこと、M3 の `doctor` が `.config/mcp-repo-relay/` の予約名を警告すること、README §5.2 と §8 に予約名を書くことを申し送る。
- 採らない案は §14 の B3。

## 4. repo root、key、state dir、socket のパス

### 4.1 repo root

- `--root <dir>` があれば `state.ResolveRoot(dir)`。なければ、relay の cwd で `state.RepoRoot`（`git rev-parse --show-toplevel`、期限 10 秒）。git worktree では worktree の root になる（README §6.4。worktree ごとに別の hub）。
- `git` は、relay が受け取った環境の PATH を `procenv.CleanPath` に通したものだけで探す（D29 の relay の分。空と相対の要素は使わない。cwd の `git` を拾わない）。見つからなければ「`git` が PATH にない。`--root` を使う」の案内で終了コード 1。PATH は補わない（M3。D20）。
- 結果は `filepath.EvalSymlinks` で realpath にする（README §6.1 の `realpath(repo root)`。macOS の `/var` → `/private/var` などで key が分かれないように）。
- 理由: README §4.2 の決まり（`git rev-parse --show-toplevel`）のまま。`.git` を自分で上にたどる案は、`GIT_DIR` や `safe.directory`、submodule の扱いを自前で真似ることになるので採らない。
- テストは本物の `git` を使わない。偽の `git`（`internal/state/testdata/bin/git`。`rev-parse --show-toplevel` にだけ、`FAKE_GIT_TOPLEVEL` の値を出す sh のスクリプト。ほかの引数は終了コード 64）を PATH の先頭に置き、実行の前に解決先を確かめる（opmock の `RequireFirstInPath` と同じ考え）。本物の `git` での確認（worktree、submodule、`/usr/bin/git` の Command Line Tools の案内が出る Mac）は M4 の手動の確認に足す（§16）。

### 4.2 config と key

- config のパスは `--config` があればそれ（絶対パスにする）、なければ `<root>/.config/mcp-repo-relay/<name>.toml`。
- relay は config を最大 1 MiB まで読み（`state.ReadConfig`）、`config.Parse(data, path)` を通す。誤りは `*config.Error` の文言を行ごとに `mcp-repo-relay: ` を付けて stderr に出し、終了コード 1（hub を起動しない。承認ダイアログより前に直せる誤りを出す、の延長）。relay が parse の結果から読むのは `Upstream.Kind` と `Upstream.ReadyTimeout` だけ（待つ時間の計算。§5.5）。
- key は `state.Key(root, name, data)`（sha256 の先頭 16 桁の16進。64 bit）。config の内容（読んだバイト列そのもの。parse の後の値ではない）が key に入るので、空白やコメントの編集でも別の key になる（README §6.1 のとおり）。
- 名前に予約名や形の誤りがあれば終了コード 1（§3.5）。
- 理由（16 桁）: README の「先頭16文字程度」。state dir のパスを短く保ち（§4.4）、衝突は 2^-64 で無視できる。

### 4.3 state dir

- `<Home>/mcp-repo-relay/<key>/`。`Home` は `XDG_STATE_HOME`（絶対パスのとき）か `<HOME>/.local/state`（README §6.1）。どちらも relay が受け取った環境から読む。
- `state.Open` がなければ 0700 で作る。あれば、自分の所有で group と other のビットが 0 であることを確かめ、違えばエラー（終了コード 1。chmod で直さない。fail-loud）。hub の socket の親フォルダの検査（D33）と同じ規則なので、state dir の下の socket は hub の検査を通る。
- M2 で置くもの:

| ファイル | 誰が | 内容 |
|---|---|---|
| `hub.lock` | relay が作る。B1 の推奨では hub が持ち続ける | flock（§5.1） |
| `hub.log` | relay が開いて（追記、0600）、hub の stdout と stderr に渡す | hub のログ（M1 の形。upstream の出力は伏せた後） |
| `hub.sock` | hub（`ListenUnix`）。stale なら relay が消す | socket（§4.4） |
| `socket-path` | relay（lock を持っている間だけ） | §4.4 の代わりの置き場所を使うときだけ。socket のパス1行 |
| `start-failed` | relay（lock を持っている間だけ） | §5.8 |

- `hub.pid` と `meta.json`（README §6.1）は M2 では作らない。M2 の relay は、生きているかを lock で（B1）、pid を health の `pid` で知る。M3 の `ps` と `stop` で要るなら、そのときに足す（§16）。
- `hub.log` は、M2 では大きさの上限も回転もない（M3 の `logs`。§16）。

### 4.4 socket のパス

- まず `<state dir>/hub.sock`。この長さは `HOME` の長さに依る（`/Users/<user>/.local/state/mcp-repo-relay/<16 桁>/hub.sock` は、ユーザー名が 8 文字で 69 バイト）。macOS の上限 103 バイト、Linux の 107 バイト（M1 の §6.4 の実測）に収まれば、これを使う。
- 収まらないとき（`HOME` か `XDG_STATE_HOME` が深い）は、`<TMPDIR か /tmp>/mcp-repo-relay-<uid>/<key>.sock`（README §6.1 の「`$TMPDIR` の下に作った 0700 のフォルダ」）。フォルダは relay が 0700 で作り、自分の所有で group と other が 0 であることを確かめる（ほかのユーザーが先に作っていれば、エラーで止まる。漏れではなく DoS。§16）。Linux で `TMPDIR` がないときの `/tmp` の直下には置かない（D33 の注意）。
- **選んだパスは `<state dir>/socket-path` に記録する**（hub を起動する relay が、lock を持っている間に書く）。ほかの relay は、`hub.sock` が収まらないときは、自分で `TMPDIR` から計算せず、この記録を読む。理由: host ごとに渡す環境が違いうる（GUI の host と端末で `TMPDIR` が違う、など）ので、各 relay が自分の環境から計算すると、lock は同じ（state dir は同じ）なのに socket のパスが違い、hub が生きているのに health が答えない状態になる。`hub.sock` が収まるかどうかは state dir のパスだけで決まるので、同じ state dir を使う relay の間で食い違わない。
- 記録のパスが上限に収まらない、または `/` で始まらないときはエラー（終了コード 1）。記録が古い（hub がいない）ときは、lock を取った relay が選び直して書き直す。
- `TMPDIR` の下でも収まらなければ、終了コード 1 と「`XDG_STATE_HOME` か `TMPDIR` を短くする」の案内。

## 5. 起動と再利用

### 5.1 lock の持ち方（B1）

README §4.3、§6.2 の形（以下 L2）は、relay が lock を取り、hub を起動し、ready を待ち、lock を放す。このメモの推奨（L1）は、**lock を hub に引き渡し、hub が終わるまで持たせる**。lock は「起動の排他」だけでなく「この key の hub が生きている（起動中か、動いているか、止まる途中）」の印になる。

L1 の手順:

1. relay は `hub.lock` を `LOCK_NB` で取る。取れたら、この key の hub は1つも生きていない（kernel は、持ち主が死ねば lock を放す【実測】）。
2. hub を起動するとき、lock のファイルを `ExtraFiles` で hub の fd 3 に渡す（`--lock-fd 3`）。flock は開いたファイルの記述（open file description）に付くので、relay の fd と hub の fd 3 は同じ lock を共有する【実測】。
3. relay は、hub が ready になるか、起動に失敗したと分かる（§5.7）まで、自分の fd を閉じない（その間に、失敗の記録（§5.8）を書くため）。ready になったら閉じる。hub の fd が残るので、lock は hub が終わるまで持たれたまま【実測】。
4. hub は、最初に fd 3 に close-on-exec を立てる。立てないと、hub が起動した upstream（とその子孫）が fd を継ぎ、hub が kill -9 されても lock が放されない【実測: 立てないと、hub を SIGKILL した後も孫が lock を持ち続けた。立てると、hub の SIGKILL で放された。Linux と macOS】。
5. 取れなかったら、この key の hub がどこかで生きている。relay は health を見ながら待つ（§5.5）。

L1 で得るもの:
- relay が起動の途中で終わっても（host の起動の待ちの打ち切り。Codex は既定 10 秒（C3））、hub は lock を持ったまま起動を続ける。次の relay は lock が取れないので、もう1つ hub を起動せず、その hub の ready を待って使う。**承認ダイアログが二重に出ない。** L2 では、relay が死ぬと lock が空き、次の relay は socket がまだないので2つ目の hub を起動する（承認がもう一度出て、先に listen したほうが勝ち、負けたほうは secret を解決した後で `ErrSocketExists` で終わる）。
- stale の判定が、socket への接続の成否に頼らずに済む（lock が取れれば、socket は必ず stale。消してよい）。
- M3 の `stop` と `ps` は、lock を `LOCK_NB` で試すだけで「生きているか」が分かる（終了コードに頼らない方法。README §12 の M2 の申し送り。S9）。

L1 の引き換え:
- hub に `--lock-fd` の口が増え、close-on-exec を忘れると上の 4 の失敗（relay が待つ時間を使い切ってから、エラーで止まる。fail-loud だが、利用者は hub が死んでいるのに使えない）。テストで、upstream の役が fd 3 を持っていないことを確かめる（§12.3）。
- README §4.3 の図と §6.2 の手順を書き換える（§15）。

### 5.2 config を hub に渡す口

- relay は、hub を `hub --config <path> --config-stdin --config-sha256 <hex> --name <name> --key <key> --socket <path> --lock-fd 3` で起動し、hub の stdin（pipe）に、key の計算に使った内容をそのまま書いて閉じる（`exec.Cmd.Stdin` に `bytes.Reader`）。hub（cli）は EOF まで読み、sha256 を照らし合わせてから `RunOptions.ConfigData` に渡す（§3.4）。
- 理由: README §12 の「内容を渡す口」のまま。hub が読む内容は、relay が key を計算した内容と、必ず同じになる（間に編集が入っても）。relay が書いている途中で死んでも、hub は digest が合わないので、途中までの config で起動しない。
- 採らなかった案: hub がファイルを読み、digest だけを照らし合わせる。digest が違えば終了コード 1 にする。作りは小さいが、編集と起動が重なると起動が失敗する（利用者は host で server を起動し直す）。README の文言（内容を渡す）からも外れる。
- 引き換え: README §6.2 の「stdio は `/dev/null` と log へ」の stdin が pipe になる（hub は config を読んだら stdin を使わない）。§15 に案。

### 5.3 hub の起動（spawn）

- コマンドは `HubCommand`（既定は `[os.Executable(), "hub"]`）に §5.2 の引数を足したもの。cwd は repo root（exec の upstream の cwd もここになる。M1 のメモ §2.1 の「M2 以降は repo root」）。環境は `Options.Env` そのまま（cli は `os.Environ()`。hub は M1 のとおり `CleanPath` に通す）。
- `SysProcAttr{Setsid: true}`: hub は新しい session の leader になり、制御端末を持たない【実測: 子の sid と pgid が自分の pid になる。Linux と macOS】。host の端末や process group への signal は hub に届かない（D43 の SIGHUP は、端末からは来ない）。この形が、持ち主の確認（D53）の前提（§11）。
- stdin は §5.2 の pipe、stdout と stderr は `hub.log`（`O_WRONLY|O_APPEND|O_CREATE`、0600）の `*os.File`。`*os.File` なので Go は pipe を作らずに fd を直接渡す。relay が終わっても、hub のログは失われず、読まれずに詰まることもない（M1 のメモ §8 の申し送り）。
- relay の stdin と stdout（host との pipe）は hub に継がれない（Go は `ExtraFiles` 以外の fd を継がせない）。relay が終われば、hub が生きていても host は relay の stdout の EOF を見る【実測: 切り離した子を残して親が終わると、host の役は約 200ms（親の寿命）で EOF を読んだ。Linux と macOS】。
- relay は、自分が起動した hub を goroutine で `Wait` し、終了コードを受け取る（relay が生きている間だけ。setsid した子の終了コードも親が受け取れる【実測】）。relay が先に終われば、hub は init（launchd）の子になり、そちらが回収する。二重 fork はしない。
- spawn の直前に、`hub.log` の大きさを控える（§5.7 で、その回の行だけを読むため）。

### 5.4 health の読み方

- `GET /_relay/health` を socket に送る（1回 1 秒の期限。`/mcp` とは別の関数）。
- **使える:** 200、JSON の `status` が `ok`、`key` が自分の key と同じ。
- **待つ:** 接続できない（ENOENT、ECONNREFUSED）、503（`stopping`、`upstream_exited`。印はない。M1 のメモ §6.1）、期限切れ。
- **止まる（終了コード 1）:** 200 か 503 で、`key` が自分の key と違う（空も含む）。ほかの key の hub、または前景で動かした hub が、このパスで listen している。socket は消さない。
- 本文は 4 KiB まで読む。JSON でなければ「待つ」と同じに扱い、期限まで待つ（壊れた応答で止まらない）。

### 5.5 待つ時間と、待ち方

- 上限 `StartBudget` は `hub.StartBudget(cfg) + 5s`（cli が計算して渡す）。`hub.StartBudget` は README §6.2 の式（docker の `image inspect` 10 秒 + secret の解決 90 秒 + `op` を止めて戻るまで 5 秒 + `ready_timeout` + 持ち主の確認の分（§11））。既定の `ready_timeout`（30 秒）で、**docker は 140 秒、exec は 130 秒**。余裕の 5 秒は、hub のプロセスの起動と、config の読み込みと、socket の listen の分。
- 待ち方（ループ。100ms おき）:

```
t0 = いま
loop:
  health が「使える」 → つなぐ（自分が起動した hub なら、失敗の記録を消し、自分の lock の fd を閉じる）
  自分が起動した hub が終わった → §5.7
  自分が起動した hub がない:
    TryLock が取れた:
      start-failed が t0 以後 → lock を放し、KindStart で終わる（§5.8）
      health をもう一度見る。使えれば lock を放してつなぐ
      stale な socket（と socket-path）を消し、socket のパスを決め、hub を起動する（§5.3）
    取れない → 待つ（ほかの hub が起動中か、止まる途中）
  いま > t0 + StartBudget → 時間切れ（下）
```

- 時間切れ: 自分が起動した hub が生きていれば、SIGTERM を1回送り（hub は後始末をして止まる）、`hub.StopBudget(kind) + 2s` まで終了を待って、終了コードを §5.7 のとおりに報告する（SIGKILL は送らない。S10）。最悪は docker で約 190 秒。ほかの relay が起動した hub なら、signal を送らずに、KindStart で終わる（「別のセッションの hub が ready にならない。`hub.log` を見る」）。
- 待ち始めに、stderr に1行: 自分が起動するときは `mcp-repo-relay: starting the hub for "<name>"; 1Password may ask for approval (waiting up to <N>s)`。ほかの hub を待つときは `... waiting for the hub for "<name>" that another session is starting`。README §6.2 の「1Password の承認待ち」に当たる（relay は、hub が secret の段にいるかを知らないので、「出うる」と書く）。
- 待っている間も、stdin は読む（§6.2）。`server/discover` には hub を待たずに答える（§10）。ほかのメッセージは、hub につながるまで待たせる（順番を保つ。§6.6）。待っている間に stdin が閉じるか signal が来たら、**hub は止めずに**、relay だけが終わる（hub は起動を続け、次の relay がそれを使う）。

### 5.6 stale な socket と、kill -9 の後

- lock が取れたときに socket（または `socket-path` の記録の先）が残っていれば、それは stale。`state.RemoveStaleSocket`（socket の種類のときだけ消す。普通のファイルや symlink ならエラーで止まる）。消す前に health をもう一度見るのは、lock を持たない hub（前景の hub を誤って同じパスに向けた場合）を消さないため（§5.4 の「止まる」になる）。
- hub が kill -9 されたとき: lock は kernel が放し（upstream も close-on-exec で fd を持たない）、socket のファイルは残る。次の relay は lock を取り、stale な socket を消して、新しい hub を起動する。残った upstream（exec の子と、コンテナ）は残る（M3 の掃除。コンテナには `mcp-repo-relay.key=<key>` の label がある）。新しい hub は新しい port（exec）と新しいコンテナ名（D50）を使うので、ぶつからない。
- L2（B1 の採らない案）では、lock が取れても hub が起動中でありうるので、この規則（取れたら stale）が成り立たない。

### 5.7 hub が ready の前に終わったとき

relay が知るのは、自分が起動した hub の終了コードだけ（ほかの relay が起動した hub は、lock が空くことで分かる）。

| hub の終了 | relay の扱い |
|---|---|
| 0 | 起こらないはず（ready の前の取り消し）。ほかと同じく KindStart |
| 1（config、前提、コマンドラインの誤り。何も起動していない） | KindStart（終了コード 2）。案内は「hub は起動しなかった」 |
| 2、3、4、signal による終了、そのほか | KindStart（終了コード 2）。案内に「upstream かコンテナが残っているかもしれない（コンテナは `docker ps --filter label=mcp-repo-relay.key=<key>`）」を足す |

- どの場合も、relay は、lock を持ったまま（自分の fd がある。§5.1 の 3）、`start-failed` を書き（§5.8）、stale な socket を消し（D48 の「残りを探す」のうち、M2 でやる分）、自分の fd を閉じ、`hub.log` のその回の分（§5.3 で控えた位置から後）から、`level=WARN`、`level=ERROR` の行と `mcp-repo-relay: ` で始まる行を、最大 50 行、16 KiB まで自分の stderr に写し、最後に `hub.log` のパスを出す。
- 写す行を絞る理由: hub が自分で書く行（WARN、ERROR、エラーの行）は、D34 で secret と upstream のバイト列を含まない。`level=INFO` の `upstream output`（upstream の出力。解決した secret だけを伏せたもの）は含みうるので写さない（host は relay の stderr を自分のログに残す）。`op` が失敗したときの `Detail`（ERROR の行）は写す（D39。前景の hub でも stderr に出るもの）。
- **1 を除くか（D48 の申し送り）:** M2 では、どの 0 でない終了でも、socket を片づけて案内を出す（同じ扱い）。違うのは案内の文だけ。理由: M2 の「探す」は socket だけで、何も残っていなくても無害（D48 と同じ考え）。`log.Fatalf` の稀な 1（M1 のメモ §11.2）も、socket はこれで片づく。コンテナとプロセスを探して消すのは M3（§16）。
- 起動の失敗の後は、そのまま終わる（終了コード 2）。host に送った要求（ふつうは `initialize`）には、§7.4 の error を返してから終わる。

### 5.8 起動に失敗したとき、待っていたほかの relay

- N 個の relay が同じ hub を待っていて、その起動が失敗すると、lock が空き、待っていた relay が順に lock を取って、それぞれ hub を起動する（承認ダイアログが N 回出る）。これを避けるため、失敗した hub を起動した relay は、lock を放す前に `start-failed` を書く（§5.7）。
- 待っていた relay は、lock を取ったとき、`start-failed` の時刻が自分が待ち始めた時刻（t0）以後なら、hub を起動せずに KindStart で終わる（「別のセッションで起動した hub が失敗した。`hub.log` を見る」）。t0 より前の記録なら、記録は古いので、起動し直す（利用者が直した後の、新しい relay）。
- hub が ready になったら、起動した relay が `start-failed` を消す。
- 引き換え: 待ち始めた後の失敗は、一時的なもの（承認を誤って閉じた）でも、待っていた全部の relay が失敗で終わる（host で server を起動し直す）。承認ダイアログが続けて出るよりよい、と判断した。時刻は同じマシンの時計（ファイルの mtime と `time.Now`）で比べる。

## 6. stdio ⇔ Streamable HTTP の中継

### 6.1 本文を見る範囲（「解釈しない」の境目）

README §15 の「中継は本文を解釈せず素通しする」を、relay では次の形にする。**relay は本文を書き換えず、作り直さない。hub に送るのは、host が書いた行のバイト列そのもの。** そのうえで、次のものだけを読む（decode するが、encode し直して送ることはしない）。

| 読むもの | どこから | 何に使う |
|---|---|---|
| `id` と `method` があるか、その値 | host の各行（batch なら各要素） | 要求、通知、応答の区別（§6.6）。relay が作る error の `id`（§7.4）。`server/discover` を hub に送らない（D14。§10） |
| 応答の `id` と、`result` か `error` があるか、`method` があるか | hub からの各メッセージ | 待っている要求への応答が届いたか（§7.3） |
| `initialize` の応答の `result.protocolVersion` | `initialize` の要求への応答 | 以後の要求の `MCP-Protocol-Version` ヘッダ（§6.4） |
| `Mcp-Session-Id` ヘッダ | `initialize` の要求への HTTP の応答 | 以後の要求のヘッダ（§6.4） |

- これを超えて読むもの（tool の名前、引数、`x-mcp-header` など）はない。2026-07-28 のヘッダを作ることになれば、ここが広がる（§10.3。D14 の変更で、ユーザーの判断）。
- stdout に書くときは、`json.Compact` を通す（改行を除き、正しい JSON かを確かめる）。値は変わらない（空白だけが変わる）。理由は §6.5。
- 根拠: M0 の調査メモ §4.1 の「relay が HTTP 側でやること」（自前の中継。README §11-3）と同じ範囲。`MCP-Protocol-Version` は MCP の仕様が求める（「the client MUST include the `MCP-Protocol-Version` header on all subsequent requests」【読んだ: 2025-11-25、Transports の Protocol Version Header】）。

### 6.2 stdin の読み方

- 1行（`\n` まで）が1つのメッセージ（「Messages are delimited by newlines, and MUST NOT contain embedded newlines」【読んだ: 2025-11-25、Transports の stdio】）。`\n` は送らない。行末の `\r` は JSON の空白なので、そのまま送る。
- 1行の上限は 64 MiB（`hub.MaxRequestBody`。D51）。超えた行は、末尾の `\n` まで読み捨て（メモリに持たない）、hub に送らずに `{"jsonrpc":"2.0","id":null,"error":{"code":-32600,...}}` を返す（`id` は、読み捨てたので分からない。§7.4）。hub に 64 MiB を超える本文を送らない（D51 の申し送り。413 は届かないことが多い）。
- 空の行と、空白だけの行は、無視する（送らない）。
- JSON として読めない行（`json.Valid` が false）は、送らずに `-32700`（Parse error、`id` は null）を返す。host は正しいメッセージしか書かない決まり（stdio の「MUST NOT write anything ... that is not a valid MCP message」【読んだ: 同】）なので、壊れた host の診断のため。オブジェクトでも配列でもない JSON は `-32600`（Invalid Request、`id` は null）。
- EOF の前の、`\n` で終わらない最後の行は、途中で切れたものとみなして捨て、stderr に1行出す。
- 読みは1つの goroutine。行を読んだら §6.6 の順に処理してから、次の行を読む。hub につながるまでの間（§5.5）も読み続ける（EOF と `server/discover` に気づくため）。読んだ行は、つながるまで待たせる（先読みは1行だけ）。
- メモリ: 1行は最大 64 MiB で、送るまでメモリにある。送った後も、その要求の応答が終わるまで本文を持つ（`bytes.Reader`）。同時に送っている要求の数に上限は置かない（host が決める。hub の D51 と同じ受け入れ）。

### 6.3 POST の作り方

- `POST http://mcp-repo-relay/mcp`（Host の名前は固定の文字列。hub は `Host` を upstream に流さない（M1 のメモ §6.2）ので、何でもよい）。接続は unix socket（`http.Transport` の `DialContext` で socket のパスに）。
- ヘッダ: `Content-Type: application/json`、`Accept: application/json, text/event-stream`、`User-Agent: mcp-repo-relay/<version>`、`Mcp-Session-Id`（あれば）、`MCP-Protocol-Version`（あれば。`initialize` には付けない）。これ以外は付けない（hub の許可リスト（D21）の中に収まる）。
- 本文は `bytes.Reader`（`Content-Length` が付く）。`GetBody` は設定しない（transport が勝手に送り直さないように。再試行は relay が決める。§7.5）。
- `http.Transport`: `Proxy: nil`、`DisableCompression: true`、dial の期限 5 秒、応答ヘッダの期限なし（長い tool の呼び出しと SSE）、keep-alive は使う、idle の接続は 90 秒（hub の側と同じ値。relay と hub の間は同じユーザーの unix socket なので、idle の接続が閉じる瞬間の問題は hub と upstream の間ほど起きない【推測】）。
- 応答を待たずに本文を送り切る（Go の transport はそうしている。R8）。

### 6.4 `Mcp-Session-Id` とプロトコルの版

- `initialize`（method が `initialize` の要求）への HTTP の応答に `Mcp-Session-Id` があれば覚え、以後のすべての POST に付ける（「clients ... MUST include it in the `MCP-Session-Id` header on all of their subsequent HTTP requests」【読んだ: 2025-11-25、Transports の Session Management】）。github-mcp-server（v2.3.0）は発行しない（README §4.4）ので、付かない。
- `initialize` の応答の `result.protocolVersion` を覚え、以後の要求に `MCP-Protocol-Version` を付ける。応答に版がなければ付けない（upstream は 2025-03-26 とみなす決まり【読んだ: 同、Protocol Version Header】）。
- session を持っているときに、応答が 404 なら、session は upstream で終わっている（「MUST respond to requests containing that session ID with HTTP 404」【読んだ: 同】）。仕様では client が新しい `initialize` を送るべきだが、relay は host の代わりに `initialize` を作れない（本文を作ることになる）。そこで relay は、その要求に error を返し（「MCP の session が失われた。host で server を起動し直す」）、ほかの待っている要求にも error を返して、KindLost（終了コード 3）で終わる。host は server が終わったことに気づく（「The server MAY initiate shutdown by closing its output stream to the client and exiting」【読んだ: 2025-11-25、Lifecycle の Shutdown】）。

### 6.5 応答を stdout に書く

| hub の応答 | relay がすること |
|---|---|
| 202、本文なし | 何も書かない（通知と、host からの応答） |
| 2xx、`Content-Type: application/json` | 本文を 64 MiB まで読み、`json.Compact` を通して1行で書く。読めない、上限を超える、正しい JSON でない → その要求の失敗（§7.3） |
| 2xx、`Content-Type: text/event-stream` | SSE を event ごとに読む（下）。各 event の `data` を1つのメッセージとして書く |
| 2xx、そのほかの `Content-Type` | その要求の失敗（§7.2 と同じ形） |
| 2xx 以外 | §7 |

SSE の読み方（[SSE の仕様](https://html.spec.whatwg.org/multipage/server-sent-events.html) の event の組み立てに従う）:
- 行は `\n`、`\r\n`、`\r` で区切る。`:` で始まる行は無視（go-sdk の `: ok` など）。空の行で1つの event が終わる。`data:` の行が複数あれば `\n` でつなぐ（仕様どおり）。
- `event` が `message` か空の event だけを扱う。ほかの event の名前は無視する。
- `data` が空の event（仕様の「prime」の event。「an SSE event consisting of an event ID and an empty `data` field」【読んだ: 2025-11-25、Transports の Sending Messages の 6】）は書かない。
- `data` を `json.Compact` に通す。`data:` の行が複数に分かれた JSON は、つないだ `\n` が JSON の空白なので、Compact で1行になる（stdio の「埋め込みの改行を含まない」を守る）。正しい JSON でなければ、その要求の失敗（§7.3）とし、その応答の残りは読まない。
- 1つの event の上限は 64 MiB。超えれば、その要求の失敗。
- `id:` は覚える（§6.7 の再開の判断にだけ使う）。`retry:` は無視する。

stdout への書き込み:
- 1つの writer（mutex つき）が、メッセージ1つと `\n` を1回の `Write` で書き、エラーを見る（P2）。`fmt.Fprint*` は使わない（`.golangci.yml` の errcheck の免除はそのまま残す。免除は stderr の診断のため）。
- 書けなくなったら（host が stdout を閉じた）、中継をやめ、待っている要求を取り消して、終了コード 0 で終わる。SIGPIPE は D46 と同じ形で受けるので、書き込みは EPIPE を返すだけで、relay は死なない。

### 6.6 順番と並行

- host の行は、読んだ順に送る。**次の行に進むのは:** 要求（`id` と `method` がある。batch で要求を含むものも）は、hub に本文を書き切った時点（`httptrace` の `WroteRequest`）か、送れなかった時点。通知と host からの応答（応答の本文がないもの）は、hub の HTTP の status が返った時点（ふつうは 202）か、送れなかった時点。
- 応答の本文（SSE）は、要求ごとの goroutine が読む。長い `tools/call` の間も、次の行（別の要求、`notifications/cancelled`）を送れる。
- 理由: (1) 通知の 202 を待つので、`notifications/initialized` の後の `tools/list` が、upstream で `initialized` より先に処理されることはない（session を持つ upstream は、初期化の前の要求を断りうる）。(2) 要求の応答（の status）までは待たない。go-sdk（v1.8.0）の server は、POST の SSE のヘッダを、最初の event を書くときに書く【読んだ: go-sdk `mcp/streamable.go` の `servePOST`。`WriteHeader` を呼ぶのは最初の event のとき】ので、status を待つと、通知を出さない長い tool の呼び出しの間、次の行が送れない（取り消しも届かない）。go-sdk と TypeScript の SDK の client は、status を待ってから次に進む【推測。go-sdk の client の `Write` は `Do` の戻りを待つ、と読んだ記憶だけで、このメモの作業では確かめていない】。relay はそれより先に進む。
- 引き換え: 要求どうしの、upstream での処理の順番は保たない（別々の HTTP の要求で、hub がそれぞれ本文を読み終えてから転送する）。MCP の Streamable HTTP では、要求ごとに別の POST が前提（「Every JSON-RPC message sent from the client MUST be a new HTTP POST request」【読んだ: 同】）。

### 6.7 GET、DELETE、stdin の終わり

- **GET の SSE は張らない**（v1）。仕様では client が「MAY」で張る【読んだ: 同、Listening for Messages from the Server】。github-mcp-server は 405（README §11-1）。張らないので、POST の応答の外で server が送る通知と要求は、host に届かない。必要な upstream が出てきたら足す（§16）。
- **途中で切れた SSE の再開はしない**（v1）。仕様は、server が event の id を送った後に接続を閉じ、client が GET と `Last-Event-ID` で再開する形を認めている（「the server MAY close the *connection* (without terminating the *SSE stream*) ... The client SHOULD then "poll" the SSE stream」【読んだ: 同、Sending Messages の 6】）。relay は、応答が届く前に SSE が終わったら、id の event を受けていたかによらず、その要求の失敗にする（§7.3）。id を受けていた場合は、stderr の診断に「再開の形は未対応」と出す（fail-loud。黙って待たない）。github-mcp-server は stateless で event の id を付けない【推測。event store を設定していないため】。
- **stdin の EOF:** 読むのをやめる。待っている要求は 1 秒だけ待ち（手で動かすときに、最後の応答を見られるように）、残りは取り消す（接続を閉じる。hub は upstream への要求を取り消す）。session があれば `DELETE /mcp`（`Mcp-Session-Id` つき、期限 1 秒、結果は見ない。「Clients that no longer need a particular session ... SHOULD send an HTTP DELETE」【読んだ: 同】）。終了コード 0。stdin の読みのエラー（EOF 以外）も同じ扱い（stderr に1行）。
- 取り消した要求に error は返さない（host は stdin を閉じた後、応答を読まない。stdio の終わり方は「closing the input stream ... waiting for the server to exit」【読んだ: Lifecycle の Shutdown】）。

## 7. hub の失敗と、途中で切れた応答

### 7.1 `X-Relay-Error` のある応答（R1、R5）

印は応答ヘッダの `X-Relay-Error` からだけ読む（trailer は見ない。upstream の trailer の `X-Relay-Error` は hub が消せずに届く）。本文（hub の JSON）は読まない（code ごとの文言は relay が持つ）。

| code | upstream に届いたか | relay の扱い |
|---|---|---|
| `request_too_large`（413） | 届いていない | error（relay は 64 MiB を超える行を送らないので、起きないはず。起きたら relay の不具合として stderr にも1行） |
| `bad_request`（400） | 届いていない | error |
| `unsupported_content_encoding`（415）、`not_found`（404）、`method_not_allowed`（405） | 届いていない | error（relay の不具合。stderr にも1行） |
| `upstream_exited`（503） | 届いていない（入口の確認か、dial を断った） | hub は終わる途中。§8 の「hub がいない」と同じに扱う（B2 の推奨なら、hub を確かめ直して、1回だけ送り直す） |
| `shutting_down`（503） | 分からない（`Drain` が取り消した要求も、この code） | error。送り直さない |
| `upstream_unreachable`（502） | 分からない（idle の接続が閉じた瞬間の場合を含む） | error。送り直さない（B4） |
| 知らない code（もう1本のメモが足すものを含む） | 分からない | hub の失敗として error。送り直さない（README §12 の決まり） |

### 7.2 印のない、2xx でない応答（R2）

- `net/http` 自身の応答（400、431、501）でも upstream の応答でもありうる。relay は区別しない。
- 本文が `application/json` で、64 KiB 以内で、待っている要求と同じ `id` の JSON-RPC の応答（`error` を持つ）なら、それを素通しで書く（upstream が JSON-RPC の error を 4xx で返した場合。2xx の本文を素通しするのと同じ扱い）。
- それ以外は、本文を捨て、HTTP の status だけを入れた error を作る（§7.4）。upstream の本文（401 の `Unauthorized` など）は写さない。relay が作るものに upstream のバイト列を入れない（§3.2）。
- 通知の POST が 2xx 以外なら、返す相手（`id`）がないので、stderr に1行（method の名前と status）だけを出す。

### 7.3 途中で終わった応答（R6）

- 2xx の応答で、待っている要求への応答（同じ `id` で `result` か `error`）が届く前に本文が終わった（EOF、接続のエラー、上限超え、正しくない JSON）ら、その要求の失敗。error を作る（`data.reason` は `response_incomplete`）。送り直さない（`tools/call` は実行済みでありうる）。
- 応答が届いた後に本文が切れても、何もしない（応答は host に渡っている）。
- batch の要求は、要素ごとの `id` を待ち、届かなかった `id` ごとに error を作る（MCP 2025-06-18 以後は batch を送らない決まり（「The body of the POST request MUST be a single JSON-RPC request, notification, or response」【読んだ: 2025-11-25、Transports】）だが、古い版の host のために扱う）。
- 予告なしの切断（hub の停止、`Drain` の締め切り）も、ここに入る。

### 7.4 relay が作る error の形（S12）

```json
{"jsonrpc":"2.0","id":<要求の id。分からなければ null>,"error":{"code":-32603,"message":"mcp-repo-relay: <固定の文>","data":{"source":"mcp-repo-relay","reason":"<下の表>","http_status":<あれば>,"relay_error":"<X-Relay-Error の code。あれば>"}}}
```

| `reason` | いつ |
|---|---|
| `hub_unavailable` | hub につながらない、hub を起動できなかった（§5.7、§8） |
| `hub_error` | `X-Relay-Error` のある応答（§7.1） |
| `http_error` | 印のない 2xx でない応答（§7.2） |
| `response_incomplete` | §7.3 |
| `message_too_large` | 64 MiB を超える行（§6.2。この場合だけ code は `-32600`） |
| `session_lost` | §6.4 の 404 |
| `parse_error`、`invalid_request` | §6.2（code は `-32700`、`-32600`） |

- code: relay が作る失敗は `-32603`（Internal error）にそろえる。MCP が意味を決めた code（`-32002` など）と取り違えないため。host にとって大事なのは、要求が失敗したことと、`message` の文。
- `message` と `data` に、hub か upstream のバイト列、本文、ヘッダの値、Go の外の package のエラーの文言を入れない（§3.2）。
- 要求ごとに1回だけ作る（同じ `id` に2つの応答を返さない）。

### 7.5 再試行（R4、R7、B4）

- **送り直すのは、upstream に何も届いていないと分かるときだけ、1回だけ:** (1) hub に要求を書き切れなかった（`WroteRequest` が来ないか、`Err` つき）。hub は本文を最後まで受け取ってから upstream を呼ぶ（D51）ので、upstream には何も届いていない。(2) `X-Relay-Error: upstream_exited`（§7.1）。どちらも、送り直す前に §8 の形で hub を確かめ直す（hub がいなければ、B2 の推奨なら起動し直す）。
- それ以外（書き切った後の失敗、502、503 `shutting_down`、知らない code、途中で切れた応答）は送り直さない。`tools/call` に限らず、すべての要求で同じ（relay は method で分けない）。
- **idle の接続が閉じる瞬間の 502（B4）:** hub と upstream の間の話で、relay からは「書き切った後の 502 `upstream_unreachable`」に見え、上の決まりでは送り直さない。推奨は、M2 ではこのまま（error を host に返す）にし、M4 で本物の upstream で起きるかを見ること。§14 の B4。

## 8. 運転中に hub や upstream が終わったとき（D26 の見直し。B2）

M1 の hub は、upstream が終わると自分も終わる（D26。終了コード 3）。M3 では、idle timeout でも hub は終わる。どちらの後も、host のセッション（relay）は続いている。

**推奨（K1）: D26 はそのまま。relay は、要求を送るときに hub がいなければ、もう一度 hub を確かめ、いなければ起動する（起動の手順は §5 と同じ。lock があるので、同じ key の relay のうち1つだけが起動し、ほかはそれを待つ）。** 細部:

- きっかけは「要求を送ろうとして hub につながらない（ENOENT、ECONNREFUSED）」か「`upstream_exited`」だけ。relay は hub を見張らない（hub が終わっても、次の要求まで何もしない）。待っている要求は §7 のとおり失敗する。
- 起動し直した hub には、送れなかった要求を1回だけ送る（§7.5 の (1)、(2)）。
- **session を持つ（`Mcp-Session-Id` を受け取った）relay は、起動し直さない。** 新しい upstream はその session を知らない。relay はその要求に `session_lost` を返し、KindLost（終了コード 3）で終わる。github-mcp-server は session を持たない（README §4.4）ので、当たらない。
- **この relay が起動した hub が、ready の前に失敗したら（§5.7）、以後は起動し直さない**（その要求に error を返し、KindLost で終わる）。承認ダイアログが要求のたびに出ることを避ける（モデルが tool を自動で繰り返し呼ぶと、ダイアログが続く）。ほかの relay は §5.8 で止まる。
- 起動し直すと、1Password の承認がもう一度出る（hub が secret を捨てたので、避けられない。D26 と README §7 の「長寿命の token」のとおり）。承認は、利用者が tool を使おうとしたときに出る。
- 別の relay が先に hub を起動し直していれば、この relay は、ただ新しい hub につながる（気づかない）。stateless の upstream では問題がない。session を持つ upstream では、次の要求が 404 になり、上の `session_lost` に入る。

採らない案:
- **K2: hub が secret を持ったまま upstream を起動し直す（回数を限って）。** 承認がもう一度出ない。D26 の「採らなかった案」を採ることになる（D26 の変更）。落ち続ける upstream の扱い（回数、間隔）と、起動し直しの間の要求の扱いを hub に足す。idle の終了（M3）の後は、どちらにしても承認が出るので、K1 の relay の動きは要る。K2 は K1 に後から足せる。
- **K3: hub がいなくなったら relay も終わる。** host が server を起動し直す（host によっては自動では起動し直さない【推測】）。idle timeout（既定 30 分）のたびに、開いているセッションの server が落ちる。

## 9. signal、終了コード、stderr

### 9.1 signal（S13、D45 の relay の分）

- relay の入口（`internal/cli` の `runRelay`）で捕まえる（D45 と同じ理由: テストが入口を直接呼ぶ）。`main.go` は変えない。
- SIGINT、SIGTERM、SIGHUP: 1回目で穏やかに止まる（stdin を読むのをやめ、待っている要求を取り消し、session があれば DELETE を送って（期限 1 秒）、終了コード 0）。全体の上限は約 1 秒。**2回目は、すぐに終わる**（hub と違い、relay には最後まで済ませる後始末がない。hub は止めない）。hub の処理（`stopOnSignals`）は流用しない（2回目を無視する作りなので）。
- hub の起動を待っている間の signal も同じ（hub は止めない。§5.5）。
- SIGPIPE: D46 と同じ形（誰も読まない channel で `Notify`）。stdout と stderr の書き込みは EPIPE を返すだけになる。
- relay は、自分が起動した hub に signal を送らない。例外は §5.5 の時間切れの SIGTERM だけ。

### 9.2 終了コード

| 終了コード | 意味 | `relay.Error` の Kind |
|---|---|---|
| 0 | stdin が閉じた、host が stdout を閉じた、signal で止まった | （nil） |
| 1 | コマンドラインの誤り、予約名、repo root が分からない、config がない・読めない・誤り、state dir が自分だけのものでない、socket のパスが収まらない、socket に別の key の hub がいる | KindPrecondition（と cli 自身の誤り） |
| 2 | hub を ready にできなかった（hub が ready の前に終わった、待つ時間を超えた、別のセッションの起動が失敗した） | KindStart |
| 3 | 運転中に hub か session を失い、続けられない（§6.4、§8） | KindLost |

- `--help` は 0（hub と同じ）。README §8 の「0 = 正常、1 = 設定や前提のエラー、2 = hub の起動失敗や承認 timeout」に合う。3 は足す（§15）。
- host は終了コードをふつう見ない【推測】。利用者に見えるのは stderr（host のログ）。

### 9.3 stderr

- relay が書く行は、どれも `mcp-repo-relay: ` で始まる（usage を除く）。slog は使わない（relay のログは少なく、利用者が host のログで読むので、文の形にする）。
- 出すもの: 起動の待ちの1行（§5.5）、起動の失敗と `hub.log` から写した行（§5.7）、hub を失ったこと、通知の失敗（§7.2）、relay の不具合と思われる応答（§7.1）、stdin の途中で切れた行。
- 出さないもの: §3.2 の規則のとおり。要求ごとのログは出さない（M2 では debug の口も作らない）。
- 標準の `log` は、relay の入口で、中身を出さず固定の1行だけを出す writer に向ける（hub の `withheldLogWriter` と同じ形。relay の `http.Transport` が、hub ごしに届いた upstream のバイト列を `Unsolicited response` で引用しうるため。D34 の考えを relay に当てる）。

## 10. プロトコルの版（D14。(C)）

### 10.1 分かっていること（host の確認の結果ではない）

- Claude Code の新しい runtime は stdio の server に 2026-07-28 を尋ねることがあり、尋ねるのを 7 日間省くことがある【読んだ: `progress.md` §2、手順書 §4.1。公式ドキュメントの要約】。
- MCP の Go SDK v1.8.0 の client は、`server/discover` にどの error code を返しても `initialize`（2025-11-25）に戻る【読んだ: 手順書 §8。SDK での実測の記録】。host がこれと同じかは分からない。
- Codex の `startup_timeout_sec` の既定は 10 秒【読んだ: 手順書 §4.2】。Cursor のドキュメントは `type: "stdio"` を必須としている【読んだ: `progress.md` §2】。
- github-mcp-server（v2.3.0）は、`initialize` に 2026-07-28 を求められると 2025-11-25 で答える【読んだ: 調査メモ §3.5】。

### 10.2 確認の結果によらず決まっていること（実装はこのとおり）

- relay は `server/discover`（method の名前で見る）を hub に送らず、自分で JSON-RPC の error を返す（D14）。**hub の起動を待たずに、すぐ返す**（§5.5。host の起動の待ち（C3）に当たらないように）。
- error の code と message は、relay の定数1か所に置く（確認の後に差し替えるだけにする）。仮の値は `-32601`（`Method not found`。手順書 §6.3 の第一候補）。
- `initialize` は素通しする（host が 2026-07-28 を名乗っても、upstream が版を選ぶ）。relay は応答の版を読んで `MCP-Protocol-Version` を付ける（§6.4）。
- relay と hub は、2026-07-28 のヘッダ（`Mcp-Method`、`Mcp-Name`、`Mcp-Param-*`）を作らない。hub は `Mcp-` のヘッダを通す（M1）ので、作ることになっても hub は変えずに済む（M1 のメモ §6.2）。
- 新しい握手のメソッドが `server/discover` でなかった場合（手順書 §6.3 の最後の行）は、その名前を同じ定数の並びに足す。

### 10.3 確認の結果で変わること

| 場合 | 確認の結果 | relay の実装 | 変わる節 |
|---|---|---|---|
| 1 | どの host も、どの設定でも `initialize` を先に送る | 10.2 のまま（`server/discover` の扱いは予防として残す） | なし。README の D14 に結果を書く |
| 2 | `server/discover` を先に送る host があり、`-32601` で `initialize` に戻る | 10.2 のまま | なし。README の D14 に結果と code を書く |
| 3 | 戻る host があるが、`-32601` では戻らず、別の code（例: `-32022` と `data.supported`）なら戻る。全部の host が戻る code がある | 定数の code（と `data`）を、全部の host が戻ったものに替える | §10.2 の仮の値 |
| 4 | どの code でも戻らない host がある | ユーザーの判断（README の D14 の変更）: (a) relay でヘッダを作る（§6.1 の読む範囲が広がる。`tools/list` の応答から `x-mcp-header` を覚え、`tools/call` ごとに `Mcp-Param-*` を作る。go-sdk の `mcp/streamable_headers.go` が参照の実装。調査メモ §4.3 の案2）、(b) その host を v1 の対象から外す、(c) host の設定で従来の握手に固定する（Claude Code の `MCP_PROTOCOL_NEGOTIATION=legacy`。手順書 §4.1 の C の回） | §6.1、§6.3、§12、§13（PR が1本増える） |

### 10.4 そのほか、確認で分かること

- C3（host の起動の待ち）: hub の起動は最大で約 140 秒かかる（承認待ち）。host がそれより短く打ち切ると、relay は終わるが、hub は起動を続け（§5.5）、次の relay（host が起動し直したとき）がそれを使う。確認で決まるのは、README §5.1 に書く案内（Codex なら `.codex/config.toml` の `startup_timeout_sec` を 150 以上にする、など）。relay の実装は変わらない見込み。
- C4（7 日間省く）: relay は `server/discover` に毎回同じ error を返すので、host の側の状態を変える。利用者への影響（新しい版を使わなくなる）は README に注記するか、確認の後で決める。
- C1 と C3 の組: Claude Code が「起動に 3 秒を超えた server は新しい版で接続しない」なら、承認待ちの relay は、いつも従来の握手になる。v1 は 2025-11-25 までなので、困らない見込み【推測】。
- C6（host が渡す環境）: hub の環境は、最初に hub を起動した relay の環境（README §5.1 の注意）。Codex が親の環境の一部しか渡さないなら、`HOME`、`TMPDIR`、`XDG_STATE_HOME` も欠けうる（§4.3、§4.4 の state dir と socket の置き場所が host ごとに変わり、同じ key でも hub が分かれる。§16）。


