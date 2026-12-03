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

(A) 63 行、(B) 5 問（B1〜B5。表では 11 行が当たる）、(C) 7 項目（C1〜C7。表では S1、P5、H7、U1 を含む）。もう1本のメモに属するものは 3 行（S3、M1、H9）、M3 に回すものは 3 行（H19、H20、A13）。
