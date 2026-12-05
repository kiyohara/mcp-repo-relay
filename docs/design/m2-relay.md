# M2（relay）の設計メモ

M2（README §12）の relay の側の設計。M1 の `docs/design/m1-hub.md` と同じく、レビューとユーザーの判断を経て、M2 の実装の仕様になる。実装のワーカーとレビュー役は、§3 の宣言と規則を package 間の契約として扱う。契約を変える必要が出たら、実装の前に報告する。

- 作成: 2026-12-04。ユーザーの決定（2026-12-04）により、MCP host の確認（`docs/host-protocol-probe.md`）を待たずに書いた。**host の確認に左右される箇所は「(C) 未決」として空けてある**（§0 の表の (C) と §10）。確認が済んだら、そこを埋める。**この決定が覆うのは、設計メモを書くことまで。** 実装の PR を確認の前に始めるかは、ユーザーへの問い（§14 の B6）として残す（README §12 の M2 の「着手の前に」の1行目と D14 は、確認を M2 の前に置いている）。
- 直し: 2026-12-04。PR #37 のレビュー（PR #37 のコメント）の指摘を入れ、入口で断る応答の調査（`docs/investigation/m1-hub-entry-refusals.md`）を反映した（§6.3、§7.5、§14 の B8、§15）。
- 対の設計メモ: `docs/design/m2-owner-check.md`（D53 の listener の持ち主の確認。hub と upstream の側。M2 の最初の PR）。このメモはその中身を設計しない。2本の間の取り決めは §11。
- 前提: README §3〜§8、§10（D1〜D53）、§11、§12 の M2 と M3、§14、§15。`docs/design/m1-hub.md`（M2 への申し送りの全部）。`progress.md` §2、§4。`docs/host-protocol-probe.md`、`docs/investigation/m0-github-mcp-server.md`、`docs/test-doubles.md`、`docs/manual-test.md`。main（`5324d30`）のコード。
- 印: **【実測】** はこのメモの作業で試したこと（条件は §17）。**【読んだ】** はコード、文書、仕様を読んだだけのこと（出どころを添える）。**【推測】** は試しても読んでもいないこと。ほかの人の実測は、出どころを添えて「PR #37 のレビューの実測」「調査の実測（`docs/investigation/m1-hub-entry-refusals.md`。調査のワーカー1人の実測で、レビューは経ていない）」と書く。印のない細部は、合意済みの方針の範囲内でここで決めたもの（§0 の (A)）。
- もう1本のメモの判断点は「もう1本の判断点 N（短い名前）」と書く。N は `m2-owner-check.md` の §10.1 の番号（判断点は 8 つ。2026-12-04 の直しの版。そのメモのレビューはまだ途中で、中身は変わりうる）。よく出るのは、判断点 1（起動のときに確認が失敗したら）、2（運転中に確認が失敗したら）、3（運転中の失敗の終了コード）、7（upstream の子の session と前景の hub。(a)〜(c) は子を `Setpgid` のままにして hub が session leader であることを前提にする形、(e) は子を `Setsid`（子だけの session）で起動する形で、もう1本の推奨は (e)。ユーザーはまだ決めていない）、8（darwin の `go vet` と lint を CI に）。
- README と、このメモ以外の文書は、この PR では変えない。README に入れる変更は §15 に案として並べる。

## 0. 対応表

もとの資料の項目を1行ずつ並べ、3つに分ける。**(A)** 合意済みの方針の範囲内で、このメモが決めた。**(B)** ユーザーの判断が要る（§14 の番号）。**(C)** MCP host の確認待ち（確認の何が決めるか、決まると変わる節）。「→」は、このメモの節。

### 0.1 README §12 の M2 の「着手の前に」

| # | 項目 | 分類 | 決めたこと、または問い |
|---|---|---|---|
| S1 | 各 host が使うプロトコルの版を先に確かめ、2026-07-28 のヘッダを作るかを決める（D14） | (C)、(B) B6、README の変更 | 2026-12-04 の決定で、設計メモは先に書く。確認で決まるのは `server/discover` に返す code と、ヘッダを作るか（§10）。実装の PR を確認の前に始めるかは B6。この行の文面を直す案は §15（B6 の答えごと） |
| S2 | 運転中に upstream が終わったときの relay と hub の動きの見直し（D26） | (B) B2 | 推奨: hub は D26 のまま。relay は、要求が来たときに hub がいなければ、もう一度 hub を起動する（idle の終了（M3）と同じ経路）。session を持つ upstream では起動し直さない。起動し直しの上限は key ごとに state dir で数える（K1b）。承認ダイアログの最悪の回数と、host の自動の起動し直し（C8）は §8、§14 →§8 |
| S3 | listener の持ち主の確認（D53）の前提と細部 | もう1本のメモ | relay は hub を `Setsid` で起動する（(A) →§5.3。理由は README §6.2 の切り離し）。それが持ち主の確認の前提でもあるのは、もう1本の判断点 7 が (a)〜(c) のときだけ（(e) なら前提でない）。細部は `m2-owner-check.md`。要求は §11 |
| S4 | relay が hub の ready を待つ時間を §6.2 の式で決める | (A) | 式を hub の側の関数 `hub.StartBudget` に置き、relay は余裕 5 秒を足す。既定の docker で 140 秒、exec で 131 秒（持ち主の確認の 1 秒を含む）→§5.5 |
| S5 | relay が key を計算した config の内容を hub に渡す口 | (A) | 内容を hub の stdin（pipe）で渡し、sha256 を引数で渡して hub が照らし合わせる（`--config-stdin`、`--config-sha256`）→§5.2 |
| S6 | コンテナに key の label を足す | (A) | `mcp-repo-relay.key=<key>`。`hub.RunOptions.Key` から →§3.4 |
| S7 | hub の stderr を pipe ではなくファイル（`hub.log`）に向ける | (A) | stdout と stderr の両方を `hub.log`（追記、0600）に向ける。relay は、起動の失敗のときだけ、その回の WARN と ERROR と `mcp-repo-relay: ` の行を自分の stderr に写す →§5.3、§5.7 |
| S8 | hub の終了を待つとき、1 以外の 0 でない終了で残りを探す（D48）。1 を除くか | (A) | M2 の relay が「探す」のは socket の掃除と、残りうるものの案内まで。コンテナとプロセスを消すのは M3。1 も除かない（どの 0 でない終了でも socket を片づける。違うのは案内の文と、relay の終了コード（hub の 1 は relay の 1、ほかは 2））→§5.7 |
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
| R4 | idle の接続が閉じる瞬間の POST の 502。relay の再試行か、hub の `idleConnTimeout` か | (B) B4 | 推奨: M2 では再試行しない（fail-loud）。M4 で本物の upstream で起きるかを見る。relay と hub の間の同じ問題は、hub が idle の接続を閉じないので、hub が止まる瞬間だけ（自動の `GetBody` で1バイトも書けなかった分は救われる）→§6.3、§7.5 |
| R5 | 413 `request_too_large` と 400 `bad_request`。知らない code は hub の失敗 | (A) | code ごとの扱いの表 →§7.1 |
| R6 | 200 の応答でも途中で終わりうる。`tools/call` は無条件に再試行しない | (A) | 応答が届く前に終わった本文は、その要求の失敗。再試行は「hub に要求を書き切れなかった」ときだけ →§7.3、§7.5 |
| R7 | 64 MiB を超える本文は relay が先に断る。hub への書き込みのエラーは「hub が受け付けなかった」 | (A) | 行の長さで断る（送らない）。書き切れなかったことは `httptrace` の `WroteRequest` で知る →§6.2、§7.5 |
| R8 | relay は、応答を待たずに本文を送り切る | (A) | Go の `http.Transport` のまま。本文は `bytes.Reader` で渡す。keep-alive を切らない（調査の結果。切ると hub の 503 と 413 が `EPIPE` に化けうる） →§6.3 |

### 0.3 README §12 の M2 の範囲の箇条書きと、完了条件

| # | 項目 | 分類 | 決めたこと |
|---|---|---|---|
| M1 | 持ち主の確認（M2 の最初の PR。hub を session leader として起動する前提） | もう1本のメモ | PR の順は §13。「session leader として起動する前提」は、もう1本の判断点 7 しだい（(e) なら前提でない。§5.3） |
| M2 | repo root と key の計算、state dir、flock、hub の spawn と ready 待ち、stale の掃除 | (A)、ただし lock の持ち方は (B) B1 | →§4、§5 |
| M3 | macOS 固有の挙動を `scripts/test-darwin.sh` で確かめる。CI に macOS のランナーを足すか（D16） | (A) と (B) B5 | テストは §12.5。ランナーは推奨「足さない」。もう1本の判断点 8（darwin の vet と lint を Linux の CI に）とは別のもので、組で聞く（§14） |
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
| H19 | §10.1 の U8（D43） | 切り離した hub が SIGHUP を受けたらどうするか | M3 | M2 では変えない（新しい session の leader は制御端末を持たないので、端末からは来ない【推測。setsid の一般の振る舞い。§17 の E4 で確かめたのは sid と pgid だけ】）→§16 |
| H20 | §11.2（kill -9） | 残る upstream の掃除 | M3 | M2 は socket だけを片づける。kill -9 の後に次の relay が hub を起動し直すことは M2 で成り立つ →§5.6 |
| H21 | §11.2（上限を超えた後の接続） | 入口で断る応答（404、405、415、503）に `Connection: close` がない。本文を送り終えていないクライアントには応答が届かない | (A) と (B) B8 | 調査（`docs/investigation/m1-hub-entry-refusals.md`）の結果: 届かないのは、本文の途中で止まって応答を待つクライアントだけ。**(A):** relay は応答を待たずに本文を送り切り、keep-alive を切らないので、いまの hub でも全部届く（§6.3）。**(B) B8:** hub の側で、本文のある要求を入口で断るときにだけ `Connection: close` を付けるか（調査の報告の案 (b)）。README と M1 のメモの「`broken pipe` を受けることが多い」の文に条件を足す案は §15 |

### 0.6 README §11（未決事項）のうち M2 に関わるもの

| # | 項目 | 分類 | 決めたこと |
|---|---|---|---|
| U1 | §11-2 host ごとの起動時の cwd | (C)（M4） | relay は cwd から `git` で repo root を求め、`--root` で上書きできる。cwd が repo root にならない host の回避策（`--root ${workspaceFolder}` など）は確認の後に README に書く →§4.1、§10 |
| U2 | §11-3 Go SDK を使う範囲 | (A) | relay は自前（`net/http` と行の読み書き）。SDK はテストだけ →§6 |
| U3 | §11-6 socket のパスの長さと配置 | (A) | P4 と同じ |
| U4 | §11-10 CI に macOS のランナー | (B) B5 | P3 と同じ |
| U5 | §11-4 `op` を非対話の detach プロセスから起動したときの挙動 | M4 | M2 で初めて、hub が `Setsid` で切り離された（制御端末のない）形で `op` を起動する。承認ダイアログが出るかは M4（`docs/manual-test.md` の #13、#16）。制御端末がなくなるので、M1 のメモ §11.2 の「`op` が `/dev/tty` を開こうとして SIGTTIN で止まる」の見立ては変わりうる（端末がなければ `/dev/tty` を開けずに失敗する、が近い見込み【推測】）→§16 |

### 0.7 README §4.3、§4.4、§6.1〜§6.4、§8、§14.1 の relay の振る舞いのうち、形が決まっていないもの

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
| A14 | §6.2 の 3、§6.3 の最後 | hub の起動が失敗したとき、同じ hub を待っていたほかの relay をどうするか（全部を失敗で終わらせるか、それぞれが起動を試して承認ダイアログを最大 N 回出すか） | (B) B7 | 推奨: 全部を失敗で終わらせる（`start-failed` の記録）。B1 と組で聞く →§5.8 |
| A15 | §14.1 の「テストの書き方の制約」 | macOS では `t.TempDir()` のパスが長く、unix socket のパスの上限に当たりうるので、それもテストで確かめる（M2） | (A) | `XDG_STATE_HOME` を `t.TempDir()` の下にしたテストで、`hub.sock` が上限を超えて代わりの置き場所（§4.4）を通ることを、ふつうの経路として試す。収まる経路は、短いフォルダの別のテストで試す →§12.2 |

### 0.8 MCP host の確認（`docs/host-protocol-probe.md`）から来るもの

| # | 項目 | 分類 | 確認が決めること → 変わる節 |
|---|---|---|---|
| C1 | 最初のメッセージ（`initialize` か `server/discover` か）と、error の後に `initialize` に戻るか、どの code で | (C) | relay が `server/discover` に返す code（いまは `-32601` を置く）→§10.2 |
| C2 | どの code でも戻らない host があるか | (C)、その後 (B) | ヘッダを作る（D14 の変更）か、その host を外すか →§10.3 |
| C3 | host が起動の待ちをどこで打ち切るか（Codex の `startup_timeout_sec` は既定 10 秒【読んだ: probe の手順書 §4.2】。Claude Code は stdio の server の起動に 3 秒を超えると新しい版で接続しないことがある【読んだ: 手順書 §10。原文は未確認】） | (A) と (C) | **(A):** Codex の `startup_timeout_sec` を延ばす案内（150 以上）は、ドキュメントで分かっているので、確認を待たずに README §5.1 に書ける。**(C):** host が実際に打ち切るか、何秒か、ほかの host の値。案内に足すかが変わる →§10.4、§15 |
| C4 | Claude Code の「新しい版を尋ねるのを 7 日間省く」が relay に効くか | (C) | relay の動きは変えない見込み。README に注記するか →§10.4 |
| C5 | Cursor に `type: "stdio"` が要るか | (C) | README §5.1 の例 →§15 |
| C6 | host が渡す環境（Codex の `env_vars` など）。PATH が狭いか | (C)（PATH は M4） | hub の環境は最初に起動した relay の環境（README §5.1 の注意）。relay は変えない →§10.4 |
| C7 | host が relay を止める手順（stdin を閉じるか、signal か）と stderr の扱い | (C) | relay は両方に備える（§9）。確かめるのは、それで足りるか |
| C8 | 運転中に server（relay）が自分で終わったとき、host がそれを自動で起動し直すか（何回、どの間隔で。利用者の操作が要るか） | (C)、B2 の材料 | relay が運転中に終わる場面（§8 の上限に当たった、session を失った）で、利用者が何をすれば戻るかの案内と、B2 の K3（relay も終わる）の費用が変わる →§8、§14 の B2。**手順書 `docs/host-protocol-probe.md` には、この手順がない**（§6.2 の項目 7 は「error の後に起動し直すか」だけ。運転中に probe が終わる手順がない）。手順書に足す必要がある（§16） |

### 0.9 集計

表の行は 80（直しで H21、A14、A15、C8 の4行を足した）。行に (C) が含まれれば (C)、(C) がなく (B) が含まれれば (B) として数えると、(A) 49 行、(B) 12 行（問いは B1〜B8 の8つ。行は S2、R4、M2、M3、P1、P3、H11、H21、U4、A1、A11、A14）、(C) 12 行（項目は C1〜C8 の8つ。ほかに S1（B6 も含む）、P5、H7、U1 がそれに当たる。C3 は (A) の部分を含む）、もう1本のメモに属するもの 3 行（S3、M1、H9）、M3 に回すもの 3 行（H19、H20、A13）、M4 に回すもの 1 行（U5）。B6（実装を host の確認の前に始めるか）は S1 の行に、B8（hub の入口の断りの `Connection: close`）は H21 の行に入っている。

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
                           │                                               └▶ config（Kind の型だけ）
                           ├▶ state、config（relay の入口: root、key、config.Parse は cli が行う。§3.3）
                           └▶ hub（hub サブコマンド。M1 のまま、§3.4 の口を足す）
state ─▶ procenv（git の解決）
```

- `relay` は `secret` と `upstream` を使わない（hub の package を import するので、バイナリには入る。同じバイナリなので問題はない）。relay が secret を扱わない（README §4.2）ことは、この import の形で守る: `config.Parse` を呼ぶのは cli の relay の入口で、その結果のうち使うのは `Upstream.Kind` と `Upstream.ReadyTimeout`（`hub.StartBudget` を通して）だけ。`relay` には `Kind` と待つ時間だけを渡す。
- `state` は `hub` も `relay` も import しない。socket のパスの上限は、`state` の関数に引数で渡す（`hub.SocketPathLimit()` を `relay` が渡す）。
- `internal/testutil` を import するのは `_test.go` だけ（いまのまま）。

## 3. 契約

M1 のメモ §2.2 と同じく、下の宣言は実装の PR が本体を書く。非公開の field は例。公開の名前、型、引数、戻り値は、変えるなら実装の前に報告する。**§3.1〜§3.4 の宣言は、一時 package に写して `go vet` が通ることを確かめた**【実測。§17 の E7】（直す前の版は、`relay.Error` に `Error()` がなく通らなかった。PR #37 のレビューの実測）。本体は書いていない。M1 の型（`RunOptions`、`Health` の既存の欄）は代わりの型で置き換えた。

### 3.1 `internal/state`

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
// 記録を読むたびに、記録のパスの親フォルダを Lstat で確かめる（symlink でないフォルダ、自分の所有、group と other が 0）。
// 違えばエラー。呼ぶ側は、hub を待つループの各回で呼び直す（記録は待っている間に書かれうる。§5.5）。
func (d *Dir) SocketPath(limit int) (path string, ok bool, err error)

// ChooseFallbackSocket は、<TMPDIR か /tmp>/mcp-repo-relay-<uid>/<key>.sock を選び、そのフォルダを 0700 で作って
// Lstat で確かめ（symlink でないフォルダ、自分の所有、group と other が 0。あれば作らずに同じ検査）、
// <Path>/socket-path に書く（0600、書き換えは rename で）。lock を持っている間だけ呼ぶ。limit に収まらなければエラー。
func (d *Dir) ChooseFallbackSocket(env []string, limit int) (string, error)

// RemoveStaleSocket は path が socket なら消す（Lstat。symlink や普通のファイルは消さずにエラー）。なければ何もしない。
func RemoveStaleSocket(path string) error

// Lock は hub.lock の flock（LOCK_EX）。hub.lock は誰も消さない（§5.1。消すと、次の relay が別のファイルの lock を取れてしまう）。
type Lock struct{ f *os.File }

// TryLock は LOCK_NB で取る。ほかが持っていれば ok=false（エラーではない）。
func (d *Dir) TryLock() (l *Lock, ok bool, err error)

// File は、hub に引き渡すための開いたファイル（exec.Cmd.ExtraFiles に入れる）。B1 の推奨の形でだけ使う。
func (l *Lock) File() *os.File

// Close は自分の fd を閉じる。hub に引き渡した後は、hub が持ち続けるので lock は残る。
func (l *Lock) Close() error

// MarkStartFailed は <Path>/start-failed に、起動の失敗を1行で書く（終了コードか "timeout" と時刻）。lock を持っている間だけ呼ぶ。
// B7 の答えで形が変わりうる（F1 はこのまま。F2 なら「起動し直し済み」の印が増える。F3 なら使わない）。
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
	StartBudget time.Duration // ready を待つ上限（cli が hub.StartBudget(cfg) + 5s を必ず渡す。relay は config を持たないので既定を計算できない。0 は誤り。§5.5）
	StopBudget  time.Duration // 時間切れの後に、自分が起動した hub の終了を待つ上限（cli が hub.StopBudget(kind) + 2s を渡す。§5.5）
	RespawnMinLifetime time.Duration // §8。0 なら 60s（K1a の形。B2 が K1b なら、窓の長さと回数の欄に替わる）
	MaxRespawns        int           // §8。0 なら 10（同上）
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
	// もう1本のメモの O2 が（非公開で）足す code。Q2 は O2 の後なので、公開の一覧に入れる（relay の §7.1 の名指しの行と、テストが使う）。
	CodeUpstreamNotVerified = "upstream_not_verified"
)

// StartBudget は、hub を起動してから ready になる（か、失敗して戻り始める）までの最悪の時間（README §6.2 の式）:
// docker なら image の確認の上限（10s）+ secret の解決の上限（90s）+ op を止めて戻るまで（2×KillGrace + 1s）+ cfg の ready_timeout。
// exec なら image の確認がなく、持ち主の確認が足す時間 upstream.OwnerCheckBudget（1s。もう1本のメモの O1 が公開する）を足す。
// もう1本の判断点 1 が (b)（hub の中で起動し直す）なら、1回目の子の後始末と ready_timeout と確認がもう1回分（§11.1）。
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
| `--lock-fd <n>` | B1 の推奨の形でだけ使う。hub は、最初に（子を起動する前に）その fd に `syscall.CloseOnExec(n)` で close-on-exec を立て、`flock(n, LOCK_EX\|LOCK_NB)` が通ることを確かめる（relay と同じ開いたファイルの記述なら通る【PR #37 のレビュー（2回目）の実測: Linux と macOS】）。**この検査で見分けられるのは、fd が開いていないこと（`EBADF`）と、同じ lock のファイルの別の記述であること（`EWOULDBLOCK`）だけ**で、どちらも終了コード 1。関係のない、lock されていないファイルの fd では `flock` が通ってしまう（同じ実測）ので、**「渡された fd が `hub.lock` の、relay が lock した記述である」ことは検査せず、relay の決まり（relay は `TryLock` で取った `hub.lock` の記述を fd 3 に渡す。§5.1）として守る**（見分けるには、hub に lock のパスを渡して `fstat` の dev と ino を比べる口が要る。M2 では足さない）。`*os.File` は作らない（GC の finalizer が閉じることを避けるため。プロセスが終わるまで fd は閉じない） |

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
- テストは本物の `git` を使わない。偽の `git`（`internal/testutil/fakegit`。Q5a の cli のテストも使うので、package 専用にしない。`rev-parse --show-toplevel` にだけ、`FAKE_GIT_TOPLEVEL` の値を出す sh のスクリプト。ほかの引数は終了コード 64）を PATH の先頭に置き、実行の前に解決先を確かめる（opmock の `RequireFirstInPath` と同じ考え）。本物の `git` での確認（worktree、submodule、`/usr/bin/git` の Command Line Tools の案内が出る Mac）は M4 の手動の確認に足す（§16）。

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
| `hub.lock` | relay が作る。B1 の推奨では hub が持ち続ける。**誰も消さない**（§5.1） | flock（§5.1） |
| `hub.log` | relay が開いて（追記、0600）、hub の stdout と stderr に渡す | hub のログ（M1 の形。upstream の出力は伏せた後） |
| `hub.sock` | hub（`ListenUnix`）。stale なら relay が消す | socket（§4.4） |
| `socket-path` | relay（lock を持っている間だけ） | §4.4 の代わりの置き場所を使うときだけ。socket のパス1行 |
| `start-failed` | relay（lock を持っている間だけ） | §5.8（B7 の答えで形が変わる） |
| `respawns` | relay（lock を持っている間だけ） | B2 が K1b のときだけ。運転中の起動し直しの時刻（§8） |

- `hub.pid` と `meta.json`（README §6.1）は M2 では作らない。M2 の relay は、生きているかを lock で（B1）、pid を health の `pid` で知る。M3 の `ps` と `stop` で要るなら、そのときに足す（§16）。
- `hub.log` は、M2 では大きさの上限も回転もない（M3 の `logs`。§16）。

### 4.4 socket のパス

- まず `<state dir>/hub.sock`。この長さは `HOME` の長さに依る（`/Users/<user>/.local/state/mcp-repo-relay/<16 桁>/hub.sock` は、ユーザー名が 8 文字で 69 バイト）。macOS の上限 103 バイト、Linux の 107 バイト（M1 の §6.4 の実測）に収まれば、これを使う。
- 収まらないとき（`HOME` か `XDG_STATE_HOME` が深い）は、`<TMPDIR か /tmp>/mcp-repo-relay-<uid>/<key>.sock`（README §6.1 の「`$TMPDIR` の下に作った 0700 のフォルダ」）。フォルダは relay が 0700 で作り、**`Lstat` で**、symlink でないフォルダで、自分の所有で、group と other が 0 であることを確かめる（ほかのユーザーが先に作っていれば、エラーで止まる。漏れではなく DoS。§16）。`Stat`（symlink をたどる）にしない理由: Linux の `/tmp` で、ほかのユーザーが `mcp-repo-relay-<uid>` を、被害者自身の 0700 のフォルダへの symlink として先に作ると、`Stat` の検査は通り、後で symlink を差し替えて、`socket-path` の記録を読んだ relay を偽の hub につながせうる（token は relay にないが、要求を読まれ、応答を偽られる）【推測。PR #37 のレビューの指摘。試していない】。記録を読むたびにも同じ検査をする（§3.1 の `SocketPath`）。macOS の `TMPDIR` は利用者ごとの 0700 のフォルダなので、当たらない。Linux で `TMPDIR` がないときの `/tmp` の直下には置かない（D33 の注意）。採らない案: Linux で `XDG_RUNTIME_DIR`（`/run/user/<uid>`。0700 で短い）を `TMPDIR` より先に使う（README §6.1 の「`$TMPDIR` の下」の変更になる。`Lstat` の検査で足りる）。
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

**決まり: `hub.lock` は誰も消さない**（relay、hub、M3 の `stop`、掃除、`doctor`）。消すと、hub が fd 3 で古いファイルの lock を持っている間に、次の relay が同じパスに新しいファイルを開いて lock を取れてしまい、L1 の保証（承認が二重に出ない、取れたら stale）が崩れる（PR #37 のレビューの実測: Linux と macOS で、消した後に新しい relay が lock を取れた）。state dir ごと消すのは、lock が取れたとき（hub がいないとき）だけ。L2 でも、消すと起動の排他が崩れるので、同じ決まりにする。

L1 の引き換え:
- hub に `--lock-fd` の口が増え、close-on-exec を忘れると上の 4 の失敗（relay が待つ時間を使い切ってから、エラーで止まる。fail-loud だが、利用者は hub が死んでいるのに使えない）。テストで、upstream の役が fd 3 を持っていないことを確かめる（§12.3）。
- README §4.3 の図と §6.2 の手順を書き換える（§15）。

### 5.2 config を hub に渡す口

- relay は、hub を `hub --config <path> --config-stdin --config-sha256 <hex> --name <name> --key <key> --socket <path> --lock-fd 3` で起動し、hub の stdin（pipe）に、key の計算に使った内容をそのまま書いて閉じる（`exec.Cmd.Stdin` に `bytes.Reader`）。hub（cli）は EOF まで読み、sha256 を照らし合わせてから `RunOptions.ConfigData` に渡す（§3.4）。
- 理由: README §12 の「内容を渡す口」のまま。hub が読む内容は、relay が key を計算した内容と、必ず同じになる（間に編集が入っても）。relay が書いている途中で死んでも、hub は digest が合わないので、途中までの config で起動しない。
- 採らなかった案: hub がファイルを読み、digest だけを照らし合わせる。digest が違えば終了コード 1 にする。作りは小さいが、編集と起動が重なると起動が失敗する（利用者は host で server を起動し直す）。README の文言（内容を渡す）からも外れる。
- 引き換え: README §6.2 の「stdio は `/dev/null` と log へ」の stdin が pipe になる（hub は config を読んだら stdin を使わない）。§15 に案。
- 別の手（PR #37 のレビューの案。手段の選択で、どちらでも成り立つ）: config を `ExtraFiles` の別の fd（4）の pipe で渡し、stdin は `/dev/null` のまま（README §6.2 の文のまま）。引き換えは、hub の引数に fd の番号がもう1つ増えること。このメモは stdin を推す（hub の前景の使い方（`--config-stdin` を手で試す）でも同じ口になり、fd の番号を管理しなくてよい）。

### 5.3 hub の起動（spawn）

- コマンドは `HubCommand`（既定は `[os.Executable(), "hub"]`）に §5.2 の引数を足したもの。cwd は repo root（exec の upstream の cwd もここになる。M1 のメモ §2.1 の「M2 以降は repo root」）。環境は `Options.Env` そのまま（cli は `os.Environ()`。hub は M1 のとおり `CleanPath` に通す）。
- `SysProcAttr{Setsid: true}`: hub は新しい session の leader になり、制御端末を持たない【実測: 子の sid と pgid が自分の pid になる。Linux と macOS】。理由は2つあり、分けて書く:
  - **切り離しのため（このメモが決める。もう1本の判断によらず残る）:** README §6.2 の「`setsid` で detach」。host の端末や process group への signal は hub に届かない（D43 の SIGHUP は、端末からは来ない）。relay が終わっても hub は動き続ける。
  - **持ち主の確認（D53）の前提のため（もう1本の判断点 7 の答えによる）:** いまの D53 の文面は、relay が hub を session leader として起動することを前提にしている。もう1本の判断点 7 が (a)〜(c) なら、この前提のまま。(e)（upstream の子を `Setsid` で起動する。もう1本の推奨）なら、守りの境界は upstream の子の session になり、hub が session leader であることは確認の前提でなくなる（hub の `getsid` の確認、`--allow-shared-session`、ready の行の `session_leader` も要らなくなる）。どちらに決まっても、relay は hub を `Setsid` で起動する（上の理由で）。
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

- 上限 `StartBudget` は `hub.StartBudget(cfg) + 5s`（cli が計算して渡す）。`hub.StartBudget` は README §6.2 の式（docker の `image inspect` 10 秒 + secret の解決 90 秒 + `op` を止めて戻るまで 5 秒 + `ready_timeout`。exec は `image inspect` がなく、持ち主の確認の `upstream.OwnerCheckBudget` 1 秒を足す（§11））。既定の `ready_timeout`（30 秒）で、**docker は 140 秒、exec は 131 秒**（もう1本の判断点 1 が (a) の場合）。余裕の 5 秒は、hub のプロセスの起動と、config の読み込みと、socket の listen の分。
- 待ち方（ループ。100ms おき）:

```
t0 = いま
loop:
  socket のパスを決め直す（hub.sock が収まらないなら、毎回 socket-path の記録を読み直す。§3.1 の SocketPath）
  health が「使える」 → つなぐ（自分が起動した hub なら、失敗の記録を消し、自分の lock の fd を閉じる）
  自分が起動した hub が終わった → §5.7
  自分が起動した hub がない:
    TryLock が取れた:
      start-failed が t0 以後 → lock を放し、終わる（B7 が F1 の場合。記録の終了コードが 1 なら KindPrecondition、ほかは KindStart。§5.8）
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
| 0 | 起こらないはず（ready の前の取り消し）。KindStart（終了コード 2） |
| 1（config、前提、コマンドラインの誤り。何も起動していない） | **KindPrecondition（終了コード 1）**。README §8 の relay の 1（設定や前提のエラー）に合わせる（`op` がない、`env:` の変数がない、持ち主の確認の自己試験の失敗、など）。案内は「hub は起動しなかった（設定か前提の誤り）」 |
| 2、3、4、signal による終了、そのほか | KindStart（終了コード 2）。案内に「upstream かコンテナが残っているかもしれない（コンテナは `docker ps --filter label=mcp-repo-relay.key=<key>`）」を足す |
| 待つ時間を超えた（§5.5） | KindStart（終了コード 2） |

- どの場合も、relay は、lock を持ったまま（自分の fd がある。§5.1 の 3）、`start-failed` を書き（§5.8）、stale な socket を消し（D48 の「残りを探す」のうち、M2 でやる分）、自分の fd を閉じ、`hub.log` のその回の分（§5.3 で控えた位置から後）から、hub が自分で書いた WARN と ERROR の行と、`mcp-repo-relay: ` で始まる行を、最大 50 行、16 KiB まで自分の stderr に写し、最後に `hub.log` のパスを出す。
- **行の選び方（契約）:** slog の text の行は、行頭が `time=<値> level=<値> ` の形（M1 の hub の CLI。`slog.TextHandler`）。**行頭の2つ目の欄がちょうど `level=WARN` か `level=ERROR` のときだけ**写す（行のどこかに `level=ERROR` があるか、では選ばない。`level=INFO msg="upstream output" line="... level=ERROR ..."` のような upstream の出力の行を写さないため）。`mcp-repo-relay: ` は行頭で比べる（upstream の出力の行は `time=` で始まるので当たらない）。どちらでもない行（panic の stack など）は写さない。テストは §12.3。
- 写す行を絞る理由: hub が自分で書く行（WARN、ERROR、エラーの行）は、D34 で secret と upstream のバイト列を含まない。`level=INFO` の `upstream output`（upstream の出力。解決した secret だけを伏せたもの）は含みうるので写さない（host は relay の stderr を自分のログに残す）。`op` が失敗したときの `Detail`（ERROR の行）は写す（D39。前景の hub でも stderr に出るもの）。
- **1 を除くか（D48 の申し送り）:** M2 では、どの 0 でない終了でも、socket を片づけて案内を出す（同じ扱い）。違うのは案内の文と relay の終了コード（上の表）だけ。理由: M2 の「探す」は socket だけで、何も残っていなくても無害（D48 と同じ考え）。`log.Fatalf` の稀な 1（M1 のメモ §11.2）も、socket はこれで片づく。コンテナとプロセスを探して消すのは M3（§16）。
- 起動の失敗の後は、そのまま終わる（終了コードは上の表のとおり 1 か 2）。host に送った要求（ふつうは `initialize`）には、§7.4 の error を返してから終わる。運転中に起動し直した hub の失敗（§8）も同じ表で扱う。
- 待っていたほかの relay は、hub の終了コードを受け取れないので、`start-failed` の1行に書かれた終了コードで同じ対応をする（1 なら 1、ほかは 2。B7 が F1 の場合。§5.8）。

### 5.8 起動に失敗したとき、待っていたほかの relay（B7。ユーザーの判断）

N 個の relay が同じ hub を待っていて、その起動が失敗すると、lock が空き、待っていた relay が順に lock を取る。そこで何をするかは、承認ダイアログの回数と、一時的な失敗からの戻りやすさの引き換えで、利用者の好みが関わる（§14 の B7。B1 と組で聞く）。

| 案 | 待っていた relay | 承認ダイアログ（1回の失敗につき） | 一時的な失敗（承認を誤って閉じた）のとき |
|---|---|---|---|
| **F1（推奨）: 全部が失敗で終わる** | lock を取ったとき、失敗の記録（`start-failed`）が自分の待ち始め（t0）以後なら、hub を起動せずに終わる | 最大 1 回（hub を起動した relay が先に死んだ場合は 2 回。下の「抜け」） | 待っていた全部の relay が失敗で終わる。利用者は host で server を起動し直す |
| F2: 1つだけが1回起動し直す | 記録に「起動し直し済み」がなければ、最初に lock を取った relay が1回だけ起動し直し、記録に印を付ける。ほかはそれを待つ。その起動も失敗したら全部が終わる | 最大 2 回（「抜け」の場面では、さらに 1 回多くなりうる） | 2回目が通れば、全部の relay が続けられる |
| F3: 全部が起動し直す（記録を作らない） | それぞれが lock を取って hub を起動する | 最大 N 回 | 誰かの起動が通れば、残りはそれを使う |

F1 の手順（推奨の形。F2 でも記録の書き方は同じで、印が1つ増える）:
- 失敗した hub を起動した relay は、lock を放す前に `start-failed` を書く（§5.7）。1行に、hub の終了コード（か `timeout`）と時刻。
- 待っていた relay は、lock を取ったとき、`start-failed` の時刻が t0 以後なら、hub を起動せずに終わる（「別のセッションで起動した hub が失敗した。`hub.log` を見る」）。終了コードは、記録の終了コードが 1 なら 1、ほかは 2（§5.7 と同じ対応。§9.2）。t0 より前の記録なら、記録は古いので、起動し直す（利用者が直した後の、新しい relay）。
- hub が ready になったら、起動した relay が `start-failed` を消す。
- 時刻は同じマシンの時計（ファイルの mtime と `time.Now`）で比べる。
- 推奨の理由: このツールの目的は承認ダイアログを減らすこと。起動の失敗の多くは、利用者の操作が要るもの（承認を断った、config の誤り、image がない、`op` がない）で、繰り返しても同じになる。fail-loud（README §15）の線にも合う。F2 は一時的な失敗に強いが、記録の形と待ち方が1段増える。
- B1 との組: L1（lock を hub に引き渡す）では、hub を起動した relay は、結果が出るまで自分の fd を持つ（§5.1 の 3）ので、記録を書く者が決まる。L2 では、relay が ready で lock を放す形のまま、失敗のときだけ記録を書いてから放す（同じ形で書ける）。
- 抜け（どの案でも）: hub を起動した relay が、hub より先に死ぬと（host が打ち切った）、その hub が失敗しても `start-failed` を書く者がいない。待っていた relay の1つが lock を取って、もう一度起動する（F1 でも承認は最大で2回）。hub 自身に書かせれば塞げるが、hub が relay の取り決めを知ることになるので、M2 では受け入れる（§16）。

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
- 1行の上限は 64 MiB（`hub.MaxRequestBody`。D51）。超えた行は、末尾の `\n` まで読み捨て（メモリに持たない）、hub に送らずに `{"jsonrpc":"2.0","id":null,"error":{"code":-32600,...}}` を返す（`id` は、読み捨てたので分からない。§7.4）。hub に 64 MiB を超える本文を送らない（D51 の申し送り）。理由: hub は必ず断るので、送る意味がない（64 MiB を読み書きする手間だけが残る）。M1 の申し送りの理由（「`Content-Length` つきでは 413 より先に `broken pipe` を受けることが多い」）は、クライアントが keep-alive を切った場合に限る可能性が高い（調査の実測: keep-alive の Go の Transport では、64 MiB + 1 でも 40/40 で 413 が届いた。§15 の README の案）が、理由が変わってもこの決まりは残る。
- 空の行と、空白だけの行は、無視する（送らない）。
- JSON として読めない行（`json.Valid` が false）は、送らずに `-32700`（Parse error、`id` は null）を返す。host は正しいメッセージしか書かない決まり（stdio の「MUST NOT write anything ... that is not a valid MCP message」【読んだ: 同】）なので、壊れた host の診断のため。オブジェクトでも配列でもない JSON は `-32600`（Invalid Request、`id` は null）。
- EOF の前の、`\n` で終わらない最後の行は、途中で切れたものとみなして捨て、stderr に1行出す。
- 読みは1つの goroutine で、読んだ行を channel で中継の側に渡す。ふだんは、中継の側が §6.6 の順に処理を終えてから次の行を受け取る。hub につながるまでの間（§5.5）は、読みの goroutine が読み続け、`server/discover` にはその場で答え、ほかの行は順に貯める（EOF と signal に気づくため。貯める量は行の数で 1024、合計 64 MiB まで。超えたら、読むのを止めて待つ）。つながったら、貯めた行を読んだ順に送る。
- メモリ: 1行は最大 64 MiB で、送るまでメモリにある。送った後も、その要求の応答が終わるまで本文を持つ（`bytes.Reader`）。同時に送っている要求の数に上限は置かない（host が決める。hub の D51 と同じ受け入れ）。

### 6.3 POST の作り方

- `POST http://mcp-repo-relay/mcp`（Host の名前は固定の文字列。hub は `Host` を upstream に流さない（M1 のメモ §6.2）ので、何でもよい）。接続は unix socket（`http.Transport` の `DialContext` で socket のパスに）。
- ヘッダ: `Content-Type: application/json`、`Accept: application/json, text/event-stream`、`User-Agent: mcp-repo-relay/<version>`、`Mcp-Session-Id`（あれば）、`MCP-Protocol-Version`（あれば。`initialize` には付けない）。これ以外は付けない（hub の許可リスト（D21）の中に収まる）。
- 本文は `bytes.Reader` を `http.NewRequestWithContext` に渡す（`Content-Length` が付く）。このとき `GetBody` は自動で設定される【読んだ: go1.26.11 の `net/http/request.go` の `NewRequestWithContext`。`*bytes.Reader` の場合に `GetBody` を作る】。**自動の `GetBody` は残す**（`nil` にしない）。transport がそれで送り直すのは、使い回した接続で、要求を1バイトも書けなかったとき（`nothingWrittenError`）だけ【読んだ: 同じ版の `transport.go` の `shouldRetryRequest`。新しい接続では送り直さない。書き始めた後は、POST は `isReplayable` でないので送り直さない】。1バイトも書いていないので、hub にも upstream にも何も届いておらず、安全（§7.5 の (1) と同じ理由）。この transport の送り直しは、§7.5 の relay の1回の送り直しとは別に起きうる（どちらも「何も届いていない」ときだけなので、合わせても二重の実行にはならない）。
- `http.Transport`: `Proxy: nil`、`DisableCompression: true`、dial の期限 5 秒、`ResponseHeaderTimeout` は置かない（transport 全体に効き、長い tool の呼び出しと SSE の要求にも当たるため。通知の期限は下の要求ごとの形）、idle の接続は 90 秒。
- **keep-alive を切らない（決まり）。** `DisableKeepAlives` も、要求ごとの `req.Close`（`Connection: close`）も使わない。理由: 切ると、hub が本文を読む前に断る応答（503 `upstream_exited`、503 `shutting_down`、413）が、64 MiB 以下の本文でも、書き込みのエラー（`EPIPE`）に化けうる（調査の実測（`docs/investigation/m1-hub-entry-refusals.md`）: `Content-Length` の本文で、Linux は 300 KiB で 14/20、macOS は 16 KiB で 13/20。keep-alive の Go の Transport では 0。仕組みは、要求に close があると、hub の HTTP server が残りの本文を読まずにすぐ接続を閉じるため【調査の報告が go1.26.11 のソースを読んだもの】）。`EPIPE` に化けると、relay は `upstream_exited` を見られず、§7.5 の (1)（書き切れなかった）として扱うことになる（安全だが、hub の印を失う）。hub の側の直し（§14 の B8）では、これは直らない。
- **応答を待たずに本文を送り切る**（Go の transport はそうしている。R8）。応答を待ってから残りを送る作りにすると、hub の入口の断り（404、405、415、503）で止まり、`Drain` でも解けない（入口の断りは転送中に数えられない）（調査の実測と、調査の報告の読み: 本文が残っている要求に断りを返すとき、hub の HTTP server は応答を書く前に残りを読み捨てようとするので、送るのを止めたクライアントには、残りが 256 KiB 未満なら応答が届かない）。
- relay と hub の間の idle の接続: hub の `http.Server` は `IdleTimeout` も `ReadTimeout` も置いていないので、idle の接続を自分からは閉じない（閉じるのは hub が止まるときの `Shutdown`）【読んだ: `internal/hub/server.go` と go1.26.11 の `net/http/server.go` の `idleTimeout`】。そのため、idle の接続が閉じる瞬間に要求が重なるのは、hub が止まる瞬間だけ。そのうち1バイトも書けなかった要求は、上の自動の `GetBody` で新しい接続に送り直され（hub がいなければ dial が失敗して §8 に入る）、書いた後に閉じられた要求は、その要求の失敗になる（§7.3。hub が止まる瞬間で、まれ）。hub と upstream の間の idle の接続の話（B4）とは別。
- **通知の POST には、応答ヘッダの期限を置く（30 秒）。** relay は、通知と host からの応答（応答の本文がないもの）の POST の status を待ってから次の行に進む（§6.6）ので、hub が答えないと、後の行（`notifications/cancelled` を含む）が全部止まる。期限は、その要求の context に付け、応答ヘッダが届いたら外す（要求ごと。transport の `ResponseHeaderTimeout` は使わない）。期限が切れたら、その要求を取り消し、stderr に1行（method の名前と「hub が通知に答えなかった」）を出して、次の行に進む（返す相手の `id` はない）。要求（`id` があるもの）には期限を置かない（長い tool の呼び出しと SSE）。

### 6.4 `Mcp-Session-Id` とプロトコルの版

- **記録の順番（決まり）:** session id と版は、`initialize` の応答を stdout に書く**前に**記録する。逆の順だと、host が応答を読んですぐ送った次の行が、ヘッダなしで hub に出うる。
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

- host の行は、読んだ順に送る。**次の行に進むのは:** 要求（`id` と `method` がある。batch で要求を含むものも）は、hub に本文を書き切った時点（`httptrace` の `WroteRequest` で `Err` がないもの。§7.5 の判定）か、送れなかった時点（`Do` がエラーで戻った時点）。通知と host からの応答（応答の本文がないもの）は、hub の HTTP の status が返った時点（ふつうは 202）か、送れなかった時点か、応答ヘッダの期限（30 秒。§6.3）が切れた時点。
- 応答の本文（SSE）は、要求ごとの goroutine が読む。長い `tools/call` の間も、次の行（別の要求、`notifications/cancelled`）を送れる。
- 理由: (1) 通知の 202 を待つので、`notifications/initialized` の後の `tools/list` が、upstream で `initialized` より先に処理されることはない（session を持つ upstream は、初期化の前の要求を断りうる）。(2) 要求の応答（の status）までは待たない。go-sdk（v1.8.0）の server は、POST の SSE の応答で、ヘッダを書き出す処理（`WriteHeader`、`Flush`）を自分では呼ばず、ヘッダは最初の本文の書き込み（最初の event）とともに出る【読んだ（要約ごし、未再確認）: 公開のソース（go-sdk v1.8.0 の `mcp/streamable.go` の `servePOST`）を、Web の取得の道具の要約で読んだ。`writeEvent` の中（flush するか）は見ていない。例外: event store があり、版が 2025-11-25 以上 2026-07-28 未満なら、最初に「prime」の event を書くので、ヘッダはすぐ出る】ので、status を待つと、通知を出さない長い tool の呼び出しの間、次の行が送れない（取り消しも届かない）。**この前提が崩れても（ヘッダがすぐ出る server でも）、設計は変わらない**: relay は `WroteRequest` で次に進むので、status がいつ来るかに依らない。崩れて変わるのは、この理由の文だけ（status を待つ作りでも困らない server がある、というだけ）。go-sdk と TypeScript の SDK の client は、status を待ってから次に進む【推測。go-sdk の client の `Write` は `Do` の戻りを待つ、と読んだ記憶だけで、このメモの作業では確かめていない】。relay はそれより先に進む。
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
| `upstream_not_verified`（502。もう1本のメモの O2 が足す） | 届いていない（もう1本の §5.4 の明記: POST と DELETE は、upstream にも port の相手にも、その要求のバイト列が届いていない。GET は transport が送り直しうるが、確認を通っていない相手には届かない。relay は GET を送らない（§6.7）） | error。**同じ hub には送り直さない**（hub は latch で以後の dial を断り、upstream を止め、終了コード 3 で終わる。もう1本の判断点 2 と 3 の推奨）。**新しい hub を起動して自動で送り直すこともしない**（下）。hub がその後に終われば、次の要求は §8 の起動し直し（上限つき）に入る |
| 知らない code（もう1本のメモが足すものを含む） | 分からない | hub の失敗として error。送り直さない（README §12 の決まり） |

- `upstream_not_verified` で、新しい hub を起動して自動で送り直さない理由: 「何も届いていない」ので、送り直しそのものは安全（`tools/call` を無条件に再試行しない、という決まりには当たらない）。しかし、確認の失敗は、port の取り合いか、upstream が規則（`127.0.0.1` ちょうど、など）を守っていない印で、起動し直しても同じになりうる。起動し直しには 1Password の承認が要るので、自動で送り直すと、利用者の操作なしに、通りそうにない起動のために承認ダイアログを出すことになる。relay は error を返し、次の要求（利用者かモデルの次の操作）で §8 の起動し直しに入る（承認は、その操作に結びつく。上限が連鎖を止める）。`upstream_exited`（下の §7.5 の (2)）は、upstream が自分で終わった、ふつうの「hub がいない」の経路なので、確かめ直して1回送り直す。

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

- **「書き切った」の判定（決まり）:** `WroteRequest` は、transport が要求を書く試みごとに呼ばれる（`Err` つきでも）【読んだ: go1.26.11 の `request.go` の `(*Request).write` の defer】。transport は、`Err` つきの試みの後に、自動の `GetBody` で送り直しうる（§6.3）。そのため、relay は「書き切った」を **`Err` のない `WroteRequest` を一度でも受けた**ことで判定し、`Err` つきの `WroteRequest` を最終の結果としない。「書き切れなかった」は、`Do` がエラーで戻り、`Err` のない `WroteRequest` を一度も受けていないこと。relay の送り直しは `Do` が戻った後なので、transport の送り直しと重ならない。
- **送り直すのは、upstream に何も届いていないと分かるときだけ、1回だけ:** (1) hub に要求を書き切れなかった（上の判定）。hub は本文を最後まで受け取ってから upstream を呼ぶ（D51）ので、upstream には何も届いていない。(2) `X-Relay-Error: upstream_exited`（§7.1）。どちらも、送り直す前に §8 の形で hub を確かめ直す（hub がいなければ、B2 の推奨なら起動し直す）。
- それ以外（書き切った後の失敗、502、503 `shutting_down`、`upstream_not_verified`、知らない code、途中で切れた応答）は送り直さない。`tools/call` に限らず、すべての要求で同じ（relay は method で分けない）。
- relay の1回とは別に、transport が自分で送り直すことがある（使い回した接続に1バイトも書けなかったとき。自動の `GetBody`。§6.3）。どちらも「何も届いていない」ときだけなので、合わせても二重の実行にはならない。
- (1) の「書き切れなかった」には、hub が本文を読む前に断って接続を閉じた場合（`EPIPE`）も入る。relay は keep-alive を切らない（§6.3）ので、64 MiB 以下の本文で hub の 503 が `EPIPE` に化けることはない見込み（調査の実測）。64 MiB を超える本文は送らない（§6.2）。
- **idle の接続が閉じる瞬間（B4）は、2つの区間で分けて考える:**
  - **hub と upstream の間（B4 の本体）:** upstream が idle の接続を閉じる瞬間に hub の転送が重なると、hub は 502 `upstream_unreachable` を返す（hub は `GetBody` を立てない。D51）。relay からは「書き切った後の 502」に見え、上の決まりでは送り直さない。推奨は、M2 ではこのまま（error を host に返す）にし、M4 で本物の upstream で起きるかを見ること。§14 の B4。
  - **relay と hub の間:** hub は idle の接続を自分からは閉じない（§6.3）ので、起きるのは hub が止まる瞬間だけ。1バイトも書けなかった要求は transport が自動の `GetBody` で送り直す。B4 の判断には入らない。

## 8. 運転中に hub や upstream が終わったとき（D26 の見直し。B2）

M1 の hub は、upstream が終わると自分も終わる（D26。終了コード 3）。M3 では、idle timeout でも hub は終わる。どちらの後も、host のセッション（relay）は続いている。

**推奨（K1）: D26 はそのまま。relay は、要求を送るときに hub がいなければ、もう一度 hub を確かめ、いなければ起動する（起動の手順は §5 と同じ。lock があるので、同じ key の relay のうち1つだけが起動し、ほかはそれを待つ）。** 細部:

- きっかけは「要求を送ろうとして hub につながらない（ENOENT、ECONNREFUSED）」か「`upstream_exited`」だけ。relay は hub を見張らない（hub が終わっても、次の要求まで何もしない）。待っている要求は §7 のとおり失敗する。
- 起動し直した hub には、送れなかった要求を1回だけ送る（§7.5 の (1)、(2)）。
- **session を持つ（`Mcp-Session-Id` を受け取った）relay は、起動し直さない。** 新しい upstream はその session を知らない。relay はその要求に `session_lost` を返し、KindLost（終了コード 3）で終わる。github-mcp-server は session を持たない（README §4.4）ので、当たらない。
- **起動し直した hub が ready の前に失敗したら**、最初の起動の失敗（§5.7）と同じ扱いで、relay は終わる（その要求に error を返す。終了コードは §5.7 の対応で 1 か 2。§9.2）。同じ hub を待っていたほかの relay は §5.8（B7）。relay が終わるので、「以後は起動し直さない」の決まりは要らない。承認ダイアログが要求のたびに出ることはない（モデルが tool を自動で繰り返し呼んでも、relay はもういない）。
- 起動し直すと、1Password の承認がもう一度出る（hub が secret を捨てたので、避けられない。D26 と README §7 の「長寿命の token」のとおり）。承認は、利用者が tool を使おうとしたときに出る。
- 起動し直しの間、その要求は、古い hub が止まり終わるまで（lock が空くまで。docker で最大約 48 秒。D37）と、新しい hub の起動（既定で最大 140 秒。§5.5）を待つ。host の要求の期限がそれより短ければ、host の側で失敗に見える。
- 別の relay が先に hub を起動し直していれば、この relay は、ただ新しい hub につながる（気づかない）。stateless の upstream では問題がない。session を持つ upstream では、次の要求が 404 になり、上の `session_lost` に入る。

**起動し直しの上限（K1 の細部。B2 の中の選択肢）**

運転中に終わった hub を起動し直し続けると、そのたびに承認ダイアログが出る。落ち続ける upstream、ready の後に決まって持ち主の確認を落とす upstream、port に居座る相手（もう1本のメモの判断点 2 で、運転中の確認の失敗で hub が止まる形なら）では、起動し直しが続く（**起動し直しの連鎖**）。上限の数え方を2つ並べる。

| 案 | 数え方 | 承認ダイアログの回数（運転中の分）: 上限が効く場合の最悪 / 上限が効かない場合 | 引き換え |
|---|---|---|---|
| K1a（直す前のメモの形） | relay ごと。この relay がつないでいた hub が、つないでから 60 秒以内にいなくなったら起動し直さない。この relay が自分で起動し直した回数は、合わせて 10 回まで（ほかの relay が起動し直した hub につなぎ直しただけの回は数えない） | **効く場合:** 開いているセッションが N 個なら、約 10N 回（セッションごとに 10 回）。**効かない場合:** 60 秒より長く生きてから落ちる upstream は、各 relay の 10 回まで止めない。ほかの relay が起動し直した hub に気づかずにつながった relay は、60 秒の起点が古いまま残る。host が自動で起動し直すなら（C8）、新しい relay は 0 回から数え直す | state dir に何も足さない。ただし上の穴がある |
| **K1b（推奨）** | key ごと。state dir に起動し直しの記録（`respawns`。時刻を1行ずつ）を置き、運転中の起動し直しの前に、lock を持ったまま読む。直近 10 分に 3 回あれば起動し直さない。起動し直すときは時刻を書き足す。最初の起動は数えない（細部は下） | **効く場合**（約 3.3 分より短い間隔で落ちる）: セッションの数によらず、key ごとに 10 分に 3 回。**効かない場合:** 約 3.3 分より長い間隔で落ち続ける upstream は止めない（落ちるたびに承認。1時間なら最大で約 18 回）。上限に当たった後に host が自動で起動し直すなら（C8）、そのたびに最初の起動として +1 | state dir のファイルが1つ増える（M3 の掃除と `doctor` が知る）。上限に当たると、開いている全部のセッションが、次の要求で失敗して終わる（利用者は host で server を起動し直す。そのときの最初の起動は数えない） |

- 窓の長さと回数は目安。M4 で github-mcp-server の落ち方を見て直す（窓を長くする、回数を減らす、など）。
- **K1b の記録の細部:**
  - 書くのも読むのも、lock を持った relay だけ（L1 なら、起動し直す relay は `TryLock` で lock を持っているので、書き込みは lock で順番になる）。hub は数えない。上限に当たった後に来た relay も、順に lock を取って同じ記録を読むので、全部が止まる。
  - **「最初の起動」の定義:** その relay が、まだ一度もどの hub にもつながっていないときの起動（host が server を起動した直後の1回目）。数えるのは、つないだことのある relay が、hub がいなくなった後に行う起動し直しだけ。
  - **時計:** 壁時計（`time.Now` と記録の時刻）で比べる。時計が戻って記録の時刻が未来になったら、その行は窓の中として数える（上限を緩めない向き）。
  - **大きさ:** 書き足すときに、窓（10 分）より古い行を落として書き直す（`rename` で）。行は窓の回数の上限（3）を超えないので、ファイルは小さいまま。読めない行は窓の中として数える。
  - state dir ごと消せば数え直しになるが、消してよいのは lock が取れたときだけ（§5.1 の決まり）なので、hub が動いている間には起きない。

- どちらでも、上限に当たった relay は、その要求に error を返して KindLost（終了コード 3）で終わる（stderr に「起動し直しの上限に当たった。`hub.log` を見る」）。relay は、ほかの relay が起動した hub の終了コードを知らないので、理由（upstream の終了、確認の失敗、idle の終了）では分けない。
- K1a の「つないでから」の測り方: relay がその hub（health の `pid` で見分ける）から初めて「使える」の health を受けた時刻から、relay が「いない」と気づいた時刻まで（要求が hub につながらなかったか、`upstream_exited` を受けた時刻）。relay は hub が実際に終わった時刻を知らないので、気づいた時刻で測る（idle の後に気づいた hub は、60 秒より長く生きていたことになり、起動し直す）。
- 推奨の理由（K1b）: 上限が効く場合の承認ダイアログの回数が、開いているセッションの数に比例しない（このツールの目的）。遅く落ち続ける upstream を止めないのは K1a も同じ（K1a はさらにセッションの数に比例する）。どの relay が気づいたかによらず同じ記録を見るので、K1a の穴がない。idle の終了（M3。既定 30 分）の後の起動し直しは、10 分の窓に収まらないので、ふつうの使い方では当たらない。もう1本のメモが「起動し直しても同じになる」の印を足すなら、同じ場所（state dir）で読める（下）。
- 数（60 秒と 10 回、10 分に 3 回）は、ここで決めた目安。`relay.Options` の欄にして、テストが変えられるようにする（§3.2 の `RespawnMinLifetime`、`MaxRespawns` は K1a の形。K1b なら、窓の長さと回数の欄に替わる。B2 の答えで §3.1 と §3.2 を直す）。M4 で見直す。

**host の自動の起動し直し（C8）:** relay が上限に当たって終わった後、または session を失って終わった後に、host が server を自動で起動し直すかは分からない（C8。host の確認待ち）。起動し直すなら、そのたびに最初の起動として承認が出うる（K1b の記録では数えない）。起動し直さないなら、利用者が host で server を起動し直す（案内は stderr の1行）。どちらでも relay の動きは変えない見込み。K3 の費用（下）も C8 で変わる。

**もう1本のメモの判断点との依存（組で読む）:**
- もう1本の判断点 1（起動のときに確認が失敗したら）: (a) 止まるだけなら、ready の前の失敗で、relay は §5.7 のとおり終わる（起動し直さない）。(b) hub の中で起動し直すなら、`hub.StartBudget` に `ready_timeout` が1回分増える（§3.4。relay は関数を見るだけ）。
- もう1本の判断点 2（運転中に確認が失敗したら）: (a) hub を止めるなら、K1 の起動し直しの経路に入る（承認がもう一度出る）。決まって落とす upstream や居座る相手では起動し直しの連鎖になり、上の上限（K1a か K1b）だけが止める。(c) hub を止めずに断り続けるなら、relay は hub がいるので起動し直さず、要求ごとに error を返し続ける（§7.1 の `upstream_not_verified`）。
- もう1本の判断点 3（運転中の失敗の終了コード。3 を広げるか、5 を足すか）: relay の動きは変わらない（relay は、自分が起動していない hub の終了コードを知らない）。
- もう1本の判断点 7（(a)〜(c) か (e) か）: K1 には効かない。§5.3、§11 に効く。

**「起動し直しても同じになる」を hub から relay に伝える口（もう1本のメモ §10.3.1 の案 (i)〜(iv)。案の名前はもう1本と同じ。relay の側から見て受けられるもの）:**
- 口が届くべき相手は、**その hub を起動していない relay も含めた全部**。そうした relay は、hub がいなくなったことに、次の要求で（つながらない、か `upstream_exited`）気づくだけで、hub の終了コードも、health（hub が終わった後は答えない）も見られない。`X-Relay-Error` は、その瞬間に要求を送った relay にしか届かない。

| 案（もう1本の名前） | relay が受けられるか | relay の側の評価 |
|---|---|---|
| (i) code を見て止める（`upstream_not_verified` を受けた relay は、その key の hub を起動し直さずに KindLost で終わる） | 受けられる（hub の変更は要らない） | 届くのは、latch から `Done` までの間に要求を送った relay だけ。ほかのセッションの relay は起動し直す。一時的な失敗でも止まる。単独では足りない。推さない |
| (ii) hub が理由を state dir のファイルに残す（`last-exit` など） | 受けられる。全部の relay に届く | hub に state dir のパスを渡す引数が要る（socket は §4.4 の代わりの置き場所で state dir の外に出うるので、socket のパスからは分からない）。hub が relay の取り決めを1つ知る。M3 の `stop` と `ps` も読める |
| **(iii) `hub.log` の固定の行（推す）** | 受けられる。全部の relay に届く（同じ key の relay は同じ `hub.log` を知っている。§4.3） | hub の変更は要らない。**(iii) を採るなら、行の level と文の両方を、2本のメモの間の契約にする:** もう1本の §6.3 の 4 の固定の文（`the upstream was stopped because its port could not be verified`）を、hub は `level=ERROR` で出す（もう1本に書いてもらう。§11.2 の 9）。relay は、行頭の2つ目の欄がちょうど `level=ERROR` で、`msg=` がその文と一致する行だけを印とする（§5.7 と同じ選び方。もう1本の §5.4 の別の固定の文は印にしない）。relay は、起動の失敗のときにすでに `hub.log` を読む（§5.7。行頭の `level=ERROR` と固定の文で選ぶ）。読む範囲は「前の hub の分」: relay が起動し直す前に、lock を持ったまま、`hub.log` の末尾から、直近の `hub is ready` の行より後を読む（大きさの上限つき。上限を超えたら、印はないものとして扱い、上限（K1a か K1b）に任せる） |
| (iv) 起動し直しの間隔で絞る | 受けられる（hub の変更は要らない） | このメモの B2 の K1b（key ごとに 10 分に 3 回）がこの形。理由を知らずに、承認の回数を絞る。印の口ではないが、(ii) か (iii) と併せて使う |

- relay の側の推奨: **(iii) と (iv)（K1b）の併用。** (iii) で、確認の失敗で止まった hub の後は、起動し直さずに KindLost で終わる（stderr に「hub は upstream の port を確かめられずに止まった。`hub.log` を見る」）。(iv) が、印のない連鎖（落ち続ける upstream、一時的でない別の理由）を止める。(ii) も受けられるが、hub の引数が増える分、(iii) より重い。
- 口を作るかは、もう1本の判断点 2（運転中に確認が失敗したら hub を止めるか）の答えと合わせて決める（(a) でなければ、hub は確認の失敗で止まらないので、口は要らない）。

採らない案:
- **K2: hub が secret を持ったまま upstream を起動し直す（回数を限って）。** 承認がもう一度出ない。D26 の「採らなかった案」を採ることになる（D26 の変更）。落ち続ける upstream の扱い（回数、間隔）と、起動し直しの間の要求の扱いを hub に足す。idle の終了（M3）の後は、どちらにしても承認が出るので、K1 の relay の動きは要る。K2 は K1 に後から足せる。
- **K3: hub がいなくなったら relay も終わる。** host が server を起動し直すか（C8）しだいで、利用者の手間が変わる。idle timeout（既定 30 分）のたびに、開いているセッションの server が落ちる。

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
| 1 | コマンドラインの誤り、予約名、repo root が分からない、config がない・読めない・誤り、state dir が自分だけのものでない、socket のパスが収まらない、socket に別の key の hub がいる、**hub が ready の前に終了コード 1 で終わった**（自分が起動した hub か、`start-failed` の記録で知った別のセッションの hub。運転中の起動し直しのときも） | KindPrecondition（と cli 自身の誤り） |
| 2 | hub を ready にできなかった（hub が ready の前に 1 以外で終わった、待つ時間を超えた、別のセッションの起動が 1 以外で失敗した。運転中の起動し直しのときも） | KindStart |
| 3 | 運転中に hub か session を失い、続けられない（§6.4、§8。起動し直さない場面と、起動し直しの上限に当たった場面） | KindLost |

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

- C3（host の起動の待ち）: hub の起動は最大で約 140 秒かかる（承認待ち）。host がそれより短く打ち切ると、relay は終わるが、hub は起動を続け（§5.5）、次の relay（host が起動し直したとき）がそれを使う。**確認を待たずに書ける部分（(A)）:** Codex の `startup_timeout_sec` の既定は 10 秒とドキュメントで分かっているので、README §5.1 に「Codex なら `.codex/config.toml` の `startup_timeout_sec` を 150 以上にする」を書ける。**確認で決まる部分（(C)）:** host が実際に打ち切るか、何秒か、ほかの host（Claude Code、Cursor）に同じ案内が要るか。relay の実装は変わらない見込み。
- C8（host が、運転中に終わった server を自動で起動し直すか）: relay が上限に当たって終わったとき（§8）と session を失って終わったとき（§6.4）に、利用者が何をすれば戻るかが変わる（自動で起動し直すなら、そのたびに最初の起動として承認が出うる）。relay の実装は変わらない見込み。手順書には、この手順がまだない（§16）。
- C4（7 日間省く）: relay は `server/discover` に毎回同じ error を返すので、host の側の状態を変える。利用者への影響（新しい版を使わなくなる）は README に注記するか、確認の後で決める。
- C1 と C3 の組: Claude Code が「起動に 3 秒を超えた server は新しい版で接続しない」なら、承認待ちの relay は、いつも従来の握手になる。v1 は 2025-11-25 までなので、困らない見込み【推測】。
- C6（host が渡す環境）: hub の環境は、最初に hub を起動した relay の環境（README §5.1 の注意）。Codex が親の環境の一部しか渡さないなら、`HOME`、`TMPDIR`、`XDG_STATE_HOME` も欠けうる（§4.3、§4.4 の state dir と socket の置き場所が host ごとに変わり、同じ key でも hub が分かれる。§16）。

## 11. もう1本のメモ（`m2-owner-check.md`）との取り決めと、要求

### 11.1 このメモが決めて、もう1本が前提にしてよいこと

- relay は hub を `Setsid` で起動する（新しい session の leader。制御端末なし。§5.3）。これは切り離しのためで、もう1本の判断点 7 の答えによらず残る。**もう1本の判断点 7 が (a)〜(c)（hub が session leader であることを確認の前提にする）なら:** hub の子孫（upstream、`op`、docker の CLI）は hub の session にいる（hub の子は `Setpgid` で自分の group に入るが、session は変えない）ことを、もう1本は前提にしてよい。**(e)（もう1本の推奨）なら:** upstream の子は自分の session に移る（`op` と docker の CLI は hub の session のまま）。relay の側に変わるところは、`session_leader` の行を確かめるテスト（§12.1）を落とすことだけ（relay は hub を `Setsid` で起動し続ける）。
- hub の stdin は config の pipe（読み終えたら使わない）、stdout と stderr は `hub.log`。cwd は repo root。環境は relay の環境。
- relay が hub に渡すもの: `--config <path> --config-stdin --config-sha256 <hex> --name <name> --key <key> --socket <path> --lock-fd 3`（§3.4、§5.2。`--lock-fd` は B1 が L1 のときだけ）。socket は state dir（0700）の下か、§4.4 の 0700 のフォルダの下。
- relay は、hub が ready の前に終わったら、どの終了コードでも、この relay では起動し直さず、待っていたほかの relay の扱いは B7（§5.8）。relay の終了コードは、hub の 1 なら 1、ほかは 2（§5.7）。運転中は、`X-Relay-Error` の知らない code を「hub の失敗。送り直さない」として扱う（§7.1）。`upstream_not_verified` も送り直さない（§7.1 の名指しの行）。接続が切れたら、その要求の失敗（§7.3）。hub がいなくなったら、B2 の推奨では、次の要求で起動し直す（上限つき。§8）。
- `hub.StartBudget(cfg)` は関数なので、もう1本が足す時間（自己試験、ready のときの確認）と、もう1本の判断点 1（起動のときに確認が失敗したら）で (b)（hub の中で起動し直す）を選んだときの `ready_timeout` 1回分を、relay の側を変えずに受けられる（relay は関数の値に余裕 5 秒を足すだけ。§5.5）。式の部品が増えたら、Q2 の「部品の定数から計算した値と一致」のテスト（§12.3）を直す。
- macOS の CI: このメモの B5（CI に macOS のランナーを足すか）と、もう1本の判断点 8（darwin の `go vet` と lint を Linux のランナーの CI と `check` に足す）は別のもの。判断点 8 は、macOS のコードがコンパイルと静的検査を通るかを見るだけで、macOS での実行（flock、setsid、socket のパスの長さ）は見ない。B5 は実行を見る。どちらも CI の workflow の変更なので、組で聞く（§14）。
- relay は、hub が ready になった直後に、待たせていた最初の要求（ふつうは `initialize`）を送る（遅らせない）。

### 11.2 owner check のメモへの要求

1. **hub を session leader として起動する形が入るのは、relay の PR（§13 の Q4）。** 持ち主の確認の PR（M2 の最初の PR）が先に入るので、もう1本の判断点 7 が (a)〜(c) なら、その PR のテストは、テストが自分で `Setsid` を付けて hub（か `hub.Run` を動かすテスト用のプロセス）を起動する形で書く。前景の hub（session leader でない）の扱いも、その PR で決める（relay は前景の hub を起動しない）。(e) なら、この要求は要らない（もう1本は答えている。もう1本の §10.3.1 の (1)）。
2. **確認の失敗の伝え方:** ready の前なら hub の終了コード（既存の 1〜4 の中か、足す値か）、運転中なら `X-Relay-Error` の code。relay は理由を区別しないので、どちらでもよい。ただし、**足した code が「upstream に何も届いていない（送り直してよい）」意味なら、そう明記してほしい。** 明記がなければ、relay は送り直さない（§7.1 の「知らない code」）。`upstream_not_verified` は、直した版のもう1本の §5.4 で「誰にも届いていない」と明記された（POST と DELETE。GET の例外は §7.1）。relay は、明記されても、その code では送り直さない（§7.1 の名指しの行。理由もそこ）。
3. **運転中の確認の失敗で hub が終わる形にするなら**（もう1本の判断点 2 の推奨 (a)）、relay は §8 の K1 で、次の要求で hub を起動し直す（承認がもう一度出る）。起動し直した hub が ready の前に失敗したら、relay は終わる。運転中の起動し直しは、上限（B2 の K1a: relay ごとに 60 秒と 10 回。K1b: key ごとに 10 分に 3 回）で止まる。ready の後に決まって確認を落とす upstream や、port に居座る相手では、上限まで起動し直しが続く（起動し直しの連鎖。上限が効く場合、K1a なら開いているセッションの数 N に比例して約 10N 回の承認、K1b なら key ごとに 10 分に 3 回。約 3.3 分より長い間隔で落ち続ける場合は、K1b の上限は効かない。§8 の表）。「起動し直しても同じになる」を relay に伝える口（もう1本の §10.3.1 の案 (i)〜(iv)）について、relay の側の評価は §8 の最後の表。全部の relay に届くのは (ii)（state dir のファイル）と (iii)（`hub.log` の固定の行）で、relay の側の推奨は (iii) と (iv)（K1b）の併用。(i) は、その瞬間に要求を送った relay にしか届かない。終了コードと health は、その hub を起動していない relay には届かない。
4. **確認が起動に足す時間**（自己試験、ready のときの確認）を、`hub.StartBudget`（§3.4）に足してほしい。relay はその関数だけを見る（もう1本の判断点 1 で (b) なら、`ready_timeout` の1回分も。§11.1）。
5. **触るファイルが重なる:** 両方のメモが `internal/hub/run.go`（`RunOptions`）、`internal/cli/hub.go`（フラグ）、`Health` を変えうる。このメモが足す名前は `RunOptions.ConfigData`、`RunOptions.Key`、`Health.Key`、フラグ `--config-stdin`、`--config-sha256`、`--key`、`--lock-fd`、公開する定数と関数（§3.4）。同じ名前を別の意味で使わないでほしい。PR の順は §13（持ち主の確認が先、このメモの Q2 が後）。
6. **hub が「relay から起動された」ことを知る必要があるなら**（前景の hub と分けるため）、`--lock-fd` の有無で代用せず、もう1本のメモで明示の印（フラグなど）を決めてほしい。`--lock-fd` は B1 の答えしだいで無くなりうる。
7. **health の JSON の形**は変えないでほしい（足すのはよい）。relay は `status` と `key` だけを読む。
8. relay の側で、もう1本の決め方しだいで変わる箇所: §5.5 の待つ時間（4）、§5.7 の案内の文（終了コードを足すなら）、§7.1 の表（code を足すなら、送り直すかの列）、§8 の起動し直しの止め方（3）、§12.1 のテストの組（exec の完了条件のテストが、持ち主の確認を通ること）。
9. **口 (iii) を採る場合（§8）:** もう1本の §6.3 の 4 の固定の文（`the upstream was stopped because its port could not be verified`）を、hub が `level=ERROR` で出すことを、もう1本のメモに契約として書いてほしい（level と文の両方。どちらかを変えるときは relay の側も直す）。

### 11.3 もう1本のメモ（下書き。PR #36）からの要求への返事

最初の版は、もう1本のメモの 2026-12-04 の下書き（PR #36 の `9a82471`。要求は7つ）を読んで書いた。直しでは、PR #36 のレビューの後に直した版（2026-12-04。まだコミットされていない版を読んだ。そのメモのレビューは途中で、ユーザーの判断も経ていない）に合わせた。直した版の要求は8つ（8 は `hub.StartBudget` の `upstream.OwnerCheckBudget`。下の表の後）。下の表の番号は、下書きの番号のまま。「もう1本の判断点 N」は、そのメモの §10.1 の番号。

| # | もう1本の要求（§10.3） | 返事 | このメモの箇所 |
|---|---|---|---|
| 1 | hub は `SysProcAttr{Setsid: true}` で起動する。シェルを挟まない。`--allow-shared-session` を付けない | **受ける。** relay は `HubCommand`（既定は `[os.Executable(), "hub"]`）を直接 exec し、`Setsid` はコマンドによらず必ず立てる（テストで差し替えた役にも）。`Setsid` は切り離しのために、もう1本の判断点 7 の答えによらず立てる（§5.3）。`--allow-shared-session`（もう1本の判断点 7 が (a) の場合のフラグ）は relay が組み立てる引数に入れない（(e) なら、フラグそのものがない。もう1本の §10.3 の 1 も「(e) なら持ち主の確認のための要求はない」） | §5.3 |
| 2 | ready の前の終了コード 1（自己試験の失敗、session leader でない、を含む）は前提の誤りで、起動し直しを繰り返さない | **受ける。** relay は、ready の前のどの終了でも、この relay では起動し直さない（§8）。待っていたほかの relay の扱いは B7（推奨は `start-failed` で止める。§5.8）。hub の 1 は relay の 1（設定や前提の誤り）にする（§5.7、§9.2）。案内の文は「hub は起動しなかった」 | §5.7、§5.8、§8 |
| 3 | 終了コード 2 に、起動のときの確認の失敗も入る（もう1本の判断点 1 の推奨）。起動し直すなら回数に上限 | **受ける。** ready の前の失敗では、この relay は1回も起動し直さない（上限 0）。新しい relay（host が server を起動し直した）は、もう一度起動する（承認は、利用者の操作1回につき1回） | §5.7、§8 |
| 4 | 終了コード 3 に、運転中の確認の失敗も入る（もう1本の判断点 3 の推奨。別の案は 5 を足す）。起動し直しの回数に上限 | **条件つきで受ける。** relay は、自分が起動していない hub の終了コードを知らない（lock が空くことで、いなくなったと分かるだけ）ので、終了コードでは分けない。§8 の K1 に、**運転中に終わった hub の起動し直しの上限**を置く（B2 の中の選択肢: K1a は relay ごとに 60 秒と 10 回、K1b（推奨）は key ごとに 10 分に 3 回）。条件: もう1本の判断点 2 が (a)（hub が止まる）で、判断点 3 が (b)（5 を足す）になっても、relay は同じ扱いでよい（区別しない） | §8 |
| 5 | `X-Relay-Error: upstream_not_verified`（502）は、同じ hub に送り直さない | **受ける。** §7.1 に名指しの行を置く（同じ hub にも、新しく起動した hub にも、自動では送り直さない）。hub がその後に終われば、次の要求は §8 の起動し直し（上限つき）に入る | §7.1 |
| 6 | hub は ready の行に `session_leader` を出す。relay のテストは `hub.log` で確かめる | **もう1本の判断点 7 が (a)〜(c) なら受ける。** §12.1 の並列の N 個のテストで、`hub.log` の `hub is ready` の行に `session_leader=true` があることを見る（もう1本の PR が入った後の Q5a で）。relay の製品のコードは、この行を読まない。(e) なら、hub はこの属性を出さない（もう1本の §5.4）ので、テストの行も落とす | §12.1 |
| 7 | hub の stderr を `hub.log` に向ける | **受ける**（もともとの設計。stdout も同じファイル） | §5.3 |

受けられないものはない。

もう1本の情報への返事:
- **`Getsid`:** このメモの実験（§17 の E4）も、両方の OS で `syscall.RawSyscall(syscall.SYS_GETSID, 0, 0, 0)` を使い、`Setsid` で起動した子の sid と pgid が子の pid になった。もう1本の結果と食い違わない。relay の製品のコードは `getsid` を呼ばない（`Setsid` を立てるだけ）。
- **`http.Transport` が、要求に渡せなかった dial のエラーを捨てる（もう1本が読んだこと）:** relay の判断は dial のエラーの文言や型に頼らない。hub につながらないことは「要求が失敗し、`WroteRequest` が来なかった」で知り（§7.5）、hub がいるかは health と lock で確かめ直す（§8）ので、影響はない。
- **latch から `Done` までの health（もう1本の §6.3）:** その間の health は `ok` を返すので、relay は hub を使いうるが、要求は 502 `upstream_not_verified`、続いて 503 `upstream_exited` で断られる。relay は前者を送り直さず、後者で hub を確かめ直す（§7.1、§8）。受け入れる。
- **PR #36 のレビュー（2026-12-04）で出た、もう1本の判断点 7 の新しい選択肢 (e)（upstream の子を `Setsid` で起動する。直した版では、もう1本の推奨）:** ユーザーはまだ決めていない。このメモは、(a)〜(c) でも (e) でも成り立つように書いた（§5.3、§11.1、§11.2 の 1、上の表の 1 と 6、§12.1）。
- **直した版のもう1本（2026-12-04。コミットの前の版を読んだ）の relay への要求の 8:** `hub.StartBudget` に、exec のときに `upstream.OwnerCheckBudget`（1 秒。もう1本の O1 が公開する）を足す。**受ける**（§3.4、§5.5）。
- **PR の順:** もう1本は、持ち主の確認を2本（O1 `m2-owner-check-upstream`、O2 `m2-owner-check-hub`）に分け、どちらも relay より前とする。§13 の W0 は、この2本を指す。O2 は `internal/hub/run.go`、`server.go`、`internal/cli/hub.go`、`README.md` を触るので、このメモの Q2（同じファイル）と Q6（README）は O2 の後。README の M2 の節をどちらが書き換えるかは、オーケストレーターが決める（もう1本の §9 と同じ）。
- **名前の重なり:** もう1本が足す名前（`ServerOptions.Dial`、`RunOptions.AllowSharedSession`、`ErrUpstreamNotVerified`、`upstream.Upstream.Dial` など）と、このメモの名前（§3.4）は重ならない。

## 12. テスト

### 12.1 完了条件のテスト（`internal/cli`）

README §12 の M2 の完了条件を、relay のプロセスを相手に自動テストにする。exec（偽 upstream）と docker（偽の `docker` の向こうの偽 upstream）の両方で行う。

| テスト | 確かめること |
|---|---|
| 並列の N 個 | 同じ root と server 名の relay を N 個（8）同時に起動し、それぞれで MCP Go SDK の client（`mcp.CommandTransport` で relay を子として起動する。host の役）から `initialize` → `tools/list` → `tools/call echo_headers`。全部が成功し、`authorization.matches_expected` が true。hub は1つ: op のモックの `op read` の呼び出しが1回、upstream の起動が1回（exec は `hub.log` の `hub is ready` の行が1つ、docker は偽の `docker` の `RunCalls()` の `run` が1回）、health の `pid` が全部の relay で同じ。もう1本の判断点 7 が (a)〜(c) なら、もう1本の PR が入った後は、`hub.log` の `hub is ready` の行に `session_leader=true` がある（§11.3 の 6。(e) なら、この確かめはない） |
| 別の repo root | root を2つ（`--root` か偽の `git`）にすると、key と state dir が2つ、hub が2つ（`op read` が2回） |
| config を変える | 1つ目の relay の後で config の内容を変えると（空白でもよい）、次の relay は別の key で別の hub を起動する。前の hub は動いたまま（テストの後片づけで止める） |
| 承認を待つ間 | op のモックに遅延（`SetDelay`）を付け、その間に2つ目の relay を起動すると、2つ目は hub を起動せずに待ち、両方が成功する（`op read` は1回） |
| 待つ間に relay が終わる | 1つ目の relay の stdin を、hub の起動の途中で閉じる。relay は終了コード 0 で終わり、hub は起動を続ける。後から起動した relay がその hub を使う（`op read` は1回）。L1（B1）の確かめ |
| 起動の失敗 | `OP_MOCK_FAIL=denied`: relay は `initialize` に error を返して終了コード 2、stderr に hub の `reading a secret failed` の行と `hub.log` のパス。待っていた2つ目の relay も、hub を起動せずに終了コード 2（`op read` は1回。§5.8。B7 が F1 の場合）。hub が 1 で終わる場面（`env:` の参照の変数を渡さない）では、relay も待っていた relay も終了コード 1（§5.7） |
| kill -9 の後 | hub に SIGKILL を送る。次の relay は lock を取り、stale な socket を消して新しい hub を起動し、成功する（M3 の完了条件の後半の先取り） |
| 運転中に hub が終わる（Q5b。Q5a では、終了コード 3 で終わることを見る） | `FAKE_UPSTREAM_MAX_LIFETIME`（exec）か `crash_after`（docker）で upstream を終わらせ、hub が終了コード 3 で終わった後の次の要求で、relay が hub を起動し直して成功する（B2 の K1。`op read` は2回）。上限の欄（K1a なら `RespawnMinLifetime` を短く、たとえば 1ms。K1b なら窓の回数）は、`internal/cli` の非公開の変数で、テストの役の入口だけが `Run` の前に設定する（本番の入口には口を作らない。K1a の本番の既定の 60 秒のままだと、この場面は次の行の上限に当たる）。session を持つ upstream の場合は、偽 upstream が session を発行しないので、relay の単体のテスト（§12.3）で見る |
| 起動し直しの上限（Q5b。B2 の答えの形で） | K1a なら: 同じ場面を既定の `RespawnMinLifetime`（60 秒）で起こすと、relay は起動し直さずに、その要求に error を返して終了コード 3（`op read` は1回）。`MaxRespawns` を 1 にして2回終わらせると、2回目で終了コード 3。K1b なら: 2つの relay で、上限（テストでは窓の中に 1 回）に当たった後の次の要求で、どちらの relay も起動し直さずに終了コード 3（`op read` は2回）。(iii) の口を入れるなら、`hub.log` に固定の行を書く hub の役で、起動し直さないこと |
| `server/discover` | host の役が `server/discover` を送ると、hub を待たずに（op のモックの遅延の間に）`-32601` が返り、hub には届かない（偽 upstream の記録にない） |
| secret と upstream のバイト列 | relay の stderr の全文と、relay が作った error の全文に、ダミーの token（`github_pat_dummy...`）のどの 8 文字以上の部分列も現れない（成功、起動の失敗、運転中の失敗のそれぞれ） |

### 12.2 harness（relay を子として起動する）

- relay の役: テスト用バイナリ自身を、第1引数 `cli-test-relay` で起動し直す。`TestMain` は `Run(ctx, os.Args[2:], os.Stdin, os.Stdout, os.Stderr)` を呼ぶ（main と同じ。relay の処理を役のコードに書き足さない）。
- **hub の役（自己起動の行き先）:** relay は本番と同じく `[os.Executable(), "hub", ...]` で hub を起動する。テスト用バイナリでは、これは `<test binary> hub ...` になるので、`internal/cli` の `TestMain` は、**第1引数が `hub` なら `Run(ctx, os.Args[1:], ...)` を呼ぶ**（main と同じ形）。これを忘れると、子がテストをもう一度走らせて自分の子を起動する（`docs/test-doubles.md` の T8 と同じ危険）ので、`TestMain` の最初に置き、役の振り分けを確かめるテストを1つ置く。`internal/relay` の単体のテストは、`Options.HubCommand` を差し替えて、package 専用の役に向ける。
- 環境: `os.Environ()` を使わず、必要なものだけ（PATH の先頭に op のモックと偽の `docker` と偽の `git`、`HOME`、`TMPDIR`、`XDG_STATE_HOME`）。**`op`、`docker`、`git` の解決先を、実行の前に確かめる**（`opmock.RequireFirstInPath`、`fakedocker.RequireFirstInPath`、偽の `git` の同じ形の helper）。relay と hub（製品のコード）には `GORACE` を渡さない（D42）。偽 upstream と偽の `docker` には `raceexit.Entry` を足す（いまの helper のとおり）。
- **出力の確かめ:** relay の stderr と、各 state dir の `hub.log` を、`raceexit.RequireNoReport` に渡す（hub は切り離されているので、race の報告は `hub.log` に出る）。
- **後片づけ:** 切り離した hub は harness の外に出て、M2 には idle timeout がないので、自分では終わらない。各テストは `t.Cleanup` で、作った state dir ごとに、**後片づけの時点で** health を聞いて `pid` を取り、lock が持たれている（`TryLock` が取れない）ことを確かめてから、その `pid` に SIGTERM を送り（pid の使い回しで別のプロセスに送らないため。lock が空いていれば hub はもういないので送らない）、lock が取れる（hub が終わった）まで `hub.StopBudget(kind) + 5s` 待つ。取れなければテストを失敗にする（kill -9 は最後の手段として送り、その旨をログに出す）。`fakeupstream` と偽の `docker` の寿命の上限（10 分）は、そのまま保険として残る。
- state dir とソケット: `XDG_STATE_HOME` を `t.TempDir()` の下にすると、macOS では `hub.sock` が上限を超え、§4.4 の代わりの置き場所（`TMPDIR` の下）を通る。**これをふつうの経路として試す**ため、`TMPDIR` もテストが作った短いフォルダ（`os.MkdirTemp` の短い名前、0700、`t.Cleanup` で消す。CLAUDE.md の「上限に収まらないときに限り」に当たる）にする。`hub.sock` に収まる経路は、`XDG_STATE_HOME` も短いフォルダにした別のテストで試す。

### 12.3 単体のテスト

| package | 確かめること |
|---|---|
| `state` | key の固定の例（root、名前、内容から、決まった 16 桁）。内容を1バイト変えると変わる。`ResolveRoot`（symlink を解く、フォルダでなければエラー）。`RepoRoot`（偽の `git`。git がないとき、0 でない終了のとき、git の stderr をエラーに入れない）。`Open`（0700 で作る、ほかのユーザーが読める mode のフォルダを断る）。`SocketPath` と `ChooseFallbackSocket`（上限、`socket-path` の記録、`/` で始まらない記録を断る。代わりの置き場所のフォルダが symlink なら、選ぶときも記録を読むときも断る（自分の 0700 のフォルダへの symlink でも）。group か other のビットがあれば断る）。`RemoveStaleSocket`（socket だけを消す。普通のファイルと symlink はエラー）。`TryLock`（取れる、ほかの fd が持つと取れない、持ち主のプロセスが SIGKILL で死ぬと取れる（子のプロセスで））。`start-failed` の時刻の比べ方。`ValidName` と予約名 |
| `relay`（中継） | テストのプロセスの中で `hub.Server` を偽 upstream の前に立て、`Options.Stdin` と `Stdout` を pipe にする。§6.2（行、空の行、64 MiB の上限は小さくした上限で、壊れた JSON、`\n` のない最後の行）、§6.3（ヘッダ。hub の handler の手前で記録する）、§6.4（`Mcp-Session-Id` を発行するテストの upstream の役と、404 で `session_lost`）、§6.5（JSON と SSE、複数行の `data`、空の `data`、知らない event、`:` の行）、§6.6（通知の 202 を待ってから次を送る。長い要求の途中で次の行が送れる。どちらも、テストの upstream の役が合図を待つ形で、時間に頼らない）、§7 の表の全部（`X-Relay-Error` の各 code、知らない code、trailer の `X-Relay-Error` を読まない、印のない 400、JSON-RPC の本文の 4xx、途中で切れた SSE、batch）、§7.5（書き切れなかったときだけ1回送り直す。書き切った後の失敗は送り直さない。`upstream_not_verified` は送り直さない）、stdout の書き込みの失敗で終わる。**keep-alive（§6.3）:** hub の handler の手前で、relay の要求に `Connection: close` がなく（`r.Close` が false）、続けた要求が同じ接続で届く（hub の `ConnState` か、接続を数える listener で数える）こと。あわせて、`UpstreamDone` を閉じた hub に、`Content-Length` 16 KiB と 300 KiB の要求を各 20 回送り、全部が 503 `upstream_exited` として読めること（keep-alive を切ると macOS で多くが `EPIPE` になる場面。調査の実測。落ちるかは回数で見るので、keep-alive を切る変異で落ちることを、作った人が一度確かめる）。**通知の期限（§6.3）:** 通知に答えない hub の役で、期限（テストでは短くする）が切れた後に次の行が送られること。**§6.4 の順番:** `initialize` の応答を stdout で読んだ直後に host の役が送った次の要求に、`Mcp-Session-Id` と `MCP-Protocol-Version` が付いていること |
| `relay`（起動） | `HubCommand` を package 専用の役に向けて: lock の引き渡し（役が fd 3 を持つ）、ready を待つ、役が ready の前に終わる（終了コードごとの案内、`hub.log` から写す行が WARN と ERROR とエラーの行だけで INFO の行を写さないこと。**`level=INFO msg="upstream output" line="... level=ERROR ... github_pat_dummy..."` の行を写さないこと**を、その行を `hub.log` に書く役で確かめる）、待つ時間を超える（SIGTERM が届く）、key の違う health（終了コード 1、socket を消さない）、`start-failed`（B7 が F1 なら: 記録の終了コードが 1 なら待っていた relay は終了コード 1、ほかは 2）、役が 1 で終わると relay も 1。**`socket-path` の読み直し:** `hub.sock` が収まらない state dir で、待っている relay が待ち始めた後に、別の relay（テストが lock を持って記録を書く）が記録を書き、hub の役がそこで listen すると、待っていた relay がつながる（待ち始めの1回だけ読む作りだと、待つ時間を超えて落ちる） |
| `hub`（足す口） | `ConfigData`（ファイルを読まない）、`Key` が label と health に入る（偽の `docker` の `RunCalls()` で `--label mcp-repo-relay.key=...`）、`StartBudget` と `StopBudget` の値（式の部品の定数から計算した値と一致） |
| `cli`（hub のフラグ） | `--config-stdin` と `--config-sha256`（一致すれば起動、違えば終了コード 1 で何も起動しない、上限を超えれば終了コード 1）、`--lock-fd`（**upstream が lock を継いでいない**ことを、fd の番号を見ずに振る舞いで確かめる: hub を SIGKILL し、upstream の役が生きている間に、テストのプロセスから `TryLock` が取れる（§17 の E3 の形）。fd の番号で見ない理由: Go の upstream の役は listen の時点で netpoll などの fd を作り、空いていれば 3 になりうる【推測。PR #37 のレビューの指摘】。close-on-exec を外すと落ちることを、作った人が一度確かめる）、`--lock-fd` に開いていない fd と、同じ lock のファイルの別の記述（テストのプロセスが lock を持つ）を渡すと、どちらも終了コード 1 で何も起動しない（関係のないファイルの fd は見分けられないので、テストしない。§3.4）、hub を SIGKILL すると lock が空く |

### 12.4 時間に頼らない書き方

M1 のメモ §8 の注意を全部引き継ぐ（`readLoop` の 50ms、idle への戻りは `PutIdleConn` で確かめる、exec の port の衝突は ready の後にも起きる、ready の時間切れは試みの途中に来る）。M2 で足すもの:

- 「hub が1つ」は、時間ではなく、`op read` の回数、`hub.log` の `hub is ready` の行の数、health の `pid` で見る。
- 「待っている」は、op のモックの遅延の間に起きたことを、記録（`OP_MOCK_CALL_LOG` は遅延の前に書かれる）で確かめてから進める。
- relay と hub は `GORACE` を渡さない（D42）ので、race のもとでは、終了コード 0 で終わるたびに約 1 秒眠る。並列の N 個のテストの上限と、後片づけの待ちには、その分を足す（1プロセスあたり 1 秒 × N）。`StartBudget` は本番の値のまま使い、短くしない（短くするのは、待つ時間を超えるテストだけ。そのテストは、超えることを op のモックの遅延で作り、`StartBudget` との差を 2 秒以上にする）。
- 偽 upstream の `listening on ...` の行に、relay や hub の実装を合わせない（`docs/test-doubles.md` §2.2）。

### 12.5 macOS

- `scripts/test-darwin.sh ./internal/state ./internal/relay ./internal/cli ./internal/hub` を、各 PR で通す。socket、lock、プロセスの切り離しを扱うので、**`--race` も**（CLAUDE.md の「プロセスを扱う変更の PR」）。プロセスを扱うテストを足した PR は、作者も `--race` を `-test.count` で繰り返す（`progress.md` の教訓）。
- macOS で確かめる点: socket の代わりの置き場所（§12.2）、flock の引き渡しと SIGKILL での解放（§17 で一度【実測】）、`Setsid`、`hub.log` への書き込み、`TMPDIR` の下のフォルダの mode。
- **CI に macOS のランナーを足すか（B5）:** 推奨は足さない。§14。

### 12.6 `.golangci.yml`（P2）

- `fmt.Fprint*` の errcheck の免除は残す（stderr の診断と usage）。relay の stdout への書き込みは `fmt` を通さず、§6.5 の writer がエラーを見る（契約。レビューで見る）。stdout の書き込みの失敗で relay が終わるテスト（§12.3）が、エラーを見ていることを固定する。
- 採らなかった案: 免除を外す（stderr への全部の書き込みに `_ =` が要り、得るものがない）。`forbidigo` で relay の package の `fmt.Fprint*` を禁じる（linter を足すことになり、`.golangci.yml` の変更が要る。レビューで足りる）。

## 13. PR の分け方

### 13.1 一覧

最初の PR は、もう1本のメモの持ち主の確認（W0）。このメモの PR は Q1〜Q6（Q5 は Q5a と Q5b の2本）。「(C) に左右されるか」の列は、host の確認（§0.8、§10）の結果で中身が変わるかで、B6 の答えで、どの PR を確認の前に始めるかが決まる。

| PR | ブランチ | 触るファイル | 依存 | (C) に左右されるか | 完了条件 |
|---|---|---|---|---|---|
| W0 | もう1本のメモの O1 `m2-owner-check-upstream` と O2 `m2-owner-check-hub`（下書きの §9。続けて入れる2本） | `internal/upstream`、`internal/hub`、`internal/cli/hub.go`、`README.md` など（もう1本が決める） | - | 左右されない | もう1本のメモ |
| Q1 | `m2-state` | `internal/state/`（`doc.go` を置き換え、`state.go`、`lock.go`、`socket.go`）、`internal/testutil/fakegit/`（新規。偽の `git` の sh のスクリプトと、解決先を確かめる `RequireFirstInPath`。Q5a の cli のテストも使うので、package 専用にしない）、`docs/test-doubles.md`（偽の `git` の節） | なし（`procenv` は main にある）。**W0 と並行してよい** | 左右されない | §3.1 の宣言、§4、§12.3 の `state` の行。Linux と macOS（`--race` を含む） |
| Q2 | `m2-hub-relay-hooks` | `internal/hub/`（`run.go` の `RunOptions`、`run_docker.go` の label、`server.go` の定数の公開と `Health.Key`、`socket.go` の `SocketPathLimit`、`budget.go`（新規））、`internal/cli/hub.go`（フラグ）。**B8 が「入れる」なら、この PR に入れる**（`server.go` の入口の断りの `Connection: close` とそのテスト。Q2 は relay の側が hub に足す口の PR で、同じファイルを触る。O2（持ち主の確認）の範囲を広げない） | **W0 の merge の後**（同じファイル） | 左右されない | §3.4、§12.3 の `hub` と `cli`（hub のフラグ）の行。前景の hub の挙動は変わらない |
| Q3 | `m2-relay-proxy` | `internal/relay/`（`doc.go`、`proxy.go`、`message.go`、`sse.go`、`errors.go`、`main_test.go`、`proxy_test.go`） | Q2（定数） | **左右される**: `server/discover` に返す code（§10.2 の定数1か所とテストの期待値）。場合 4（§10.3）なら Q7 が増える | §6、§7、§10.2、§12.3 の `relay`（中継）の行。hub は起動しない（テストの中の `hub.Server`） |
| Q4 | `m2-relay-start` | `internal/relay/`（`start.go`、`start_test.go`、package 専用の hub の役） | Q1、Q2、B1 と B7 の答え。**Q3 と並行してよい**（ファイルが重ならない。`doc.go` と `main_test.go` は Q3 が作り、Q4 は書き足す。後に merge するほうが合わせる） | 左右されない（C3 は B1 の材料で、作りは変えない） | §5、§12.3 の `relay`（起動）の行 |
| Q5a | `m2-relay-cli` | `internal/cli/`（`cli.go`、`relay.go`（新規）、`main_test.go`、`relay_test.go`）、`cmd/mcp-repo-relay/main.go`、`internal/relay/relay.go`（`Run` が起動と中継をつなぐ。運転中に hub を失ったら KindLost で終わる形まで） | Q3、Q4 | 左右されない（C7 の止め方は両方に備える。§9）。ただし Q3 に依るので、B6 が I2 なら Q3 の後 | §3.3、§3.5、§9、§12.1 の「運転中に hub が終わる」「起動し直しの上限」を除く行、§12.2。**M2 の完了条件のテストが Linux と macOS（`--race`）で通る** |
| Q5b | `m2-relay-respawn` | `internal/relay/relay.go`（§8 の起動し直しと上限）、K1b なら `internal/state/`（起動し直しの記録）、`internal/cli/relay_test.go` | Q5a、B2 の答え | 左右されない（C8 は B2 の材料。Q3 に依るので、B6 が I2 なら Q3 の後） | §8、§12.1 の「運転中に hub が終わる」「起動し直しの上限」の行 |
| Q6 | `m2-readme` | `README.md`、`docs/manual-test.md`（§16 の M4 の項目） | ユーザーの判断（§14）の後。Q5a と並行してよい（コードに依らない） | **一部が左右される**: README §5.1 の host ごとの行（C3 の打ち切り、C5、U1）。Codex の `startup_timeout_sec` の案内は左右されない | §15 の採った案の全部。Status は Q5b の merge の後に直す（Q6 を最後に merge するか、Q5b が Status の行だけを直す） |

- (C) の結果が出たら: 場合 1〜3（§10.3）は、Q3 の定数を替える（Q3 の前に出ていれば Q3 の中で。後なら小さな PR）。場合 4 で「ヘッダを作る」になれば、Q7 `m2-relay-mcp-headers` を足す（§6.1 の範囲の変更。ユーザーの判断の後）。

### 13.2 波

- 下の波は、B6 が I2 か I3 であることを前提にしている。**B6 が I1 なら、全部の波が host の確認の後**（順番は同じ）。
- **第1波:** W0 と Q1（並行）。
- **第2波:** Q2（W0 の後）。
- **第3波:** Q3 と Q4（並行）。B6 が I2 なら、Q3 は host の確認を待つ（Q4 は先に進む）。Q6 はユーザーの判断が出ていれば、ここから並行（host に関わる行は確認を待つ）。
- **第4波:** Q5a。M2 の区切りとして、`scripts/test-darwin.sh --race` の全 package を通す。
- **第5波:** Q5b（B2 の答えの後）。もう一度 `--race` の全 package。
- `go.mod` は変えない（新しい依存はない。flock、setsid は `syscall`）。`.golangci.yml` と CI の workflow は変えない（B5 で「足す」になれば、別の PR で、ユーザーの確認を得てから）。
- 1つの PR が大きすぎないように、中継（Q3）と起動（Q4）を分け、cli の入口と完了条件のテスト（Q5a）と、運転中の起動し直し（Q5b）を分けた。Q5b は B2 の答えに依るので、Q5a は B2 を待たずに出せる。Q3 は、テストの量が一番多い見込み。

### 13.3 PR ごとの決まりと、任せる点

**Q1（`m2-state`）**
- 決まり: §3.1 の宣言。自分のプロセスの環境を読まない。`git` の文言をエラーに入れない。偽の `git` は名前で実行する前に解決先を確かめる。テストの lock の持ち主は、子のプロセス（テスト用バイナリの役）で作る（同じプロセスの中の flock は、別の fd でも、OS によって振る舞いが違いうる【推測。macOS は flock を記述ごとに持つので同じ結果の見込み】）。
- 任せる: ファイルの分け方、エラーの文言、`start-failed` の1行の書式。

**Q2（`m2-hub-relay-hooks`）**
- 決まり: §3.4。前景の hub（フラグなし）は M1 と同じに動く（既存のテストがそのまま通る）。`--lock-fd` の fd に close-on-exec を立てるのは、`hub.Run` を呼ぶ前（op や docker を起動する前）。`--config-stdin` で読むのは cli（`hub.Run` は `ConfigData` を受けるだけ）。
- 任せる: `StartBudget` の実装の置き場所（部品の定数を `secret`、`upstream` から公開するか、`hub` に写すか。写すなら、値が一致することをテストで固定する）。

**Q3（`m2-relay-proxy`）**
- 決まり: §6、§7（本文を書き換えない、読む範囲は §6.1 の表だけ）、§10.2 の定数の置き場所。stdout は1つの writer。stderr とエラーに出さないもの（§3.2）。
- 任せる: 要求ごとの goroutine と、待っている `id` の持ち方。SSE の読みの内部（`bufio` の使い方）。error の `message` の文言。

**Q4（`m2-relay-start`）**
- 決まり: §5 の全部（L1 の手順は B1 の答えしだい。B1 が L2 なら、§5.1 の採らない案の形で組み、§5.6 の「取れたら stale」を「接続できなければ stale」に変える）。hub に signal を送るのは §5.5 の時間切れだけ。
- 任せる: ループの間隔（100ms を目安）、stderr の文言。

**Q5a（`m2-relay-cli`）**
- 決まり: §3.3、§3.5、§9。`cli.Run` の引数に stdin を足す（`internal/cli` の既存のテストも直す）。`TestMain` の `hub` の振り分け（§12.2）。運転中に hub を失ったら、起動し直さずに KindLost で終わる（Q5b で起動し直しを足す。それまでの main は K3 と同じ動き）。
- 任せる: relay のフラグの解析の細部（`flag` の使い方）。

**Q5b（`m2-relay-respawn`）**
- 決まり: §8（B2 の答えの形。K1b なら記録の書き方は §8 の表）。上限の数は `relay.Options` の欄で、テストが変えられる。
- 任せる: 記録のファイルの1行の書式（時計、古い行を落とすこと、「最初の起動」の定義は §8 の K1b の細部で決めた）。

## 14. ユーザーに決めてほしい点

番号は付けた順（B1〜B5 は最初の版の番号のまま）。下の「聞く順」は、このメモの B1〜B8 と、もう1本のメモ（`m2-owner-check.md`）の判断点 1〜8 と、docker 方式を勧める文の見直しを合わせたもの（PR #37 の2回目のレビューの案を整えた）。

**聞く順（2本のメモを合わせて、3回に分ける）**
1. **1回目: 進め方と前提**
   - このメモの B6（実装の PR を host の確認の前に始めるか）。
   - もう1本の判断点 7（upstream の子の session と前景の hub。守りの前提で、2本の契約と PR の中身が変わる）。
2. **2回目: 設計の中心**
   - 組 A: もう1本の判断点 5（upstream に課す規則）→ 2（運転中に確認が失敗したら）→ 3（運転中の失敗の終了コード。2 が (a) のときだけ）と、このメモの B2（運転中の起動し直し。K1a か K1b、口 (iii)）。
   - 組 B: このメモの B1（lock の持ち方）と B7（起動の失敗のとき、待っていた relay）。
   - もう1本の判断点 1（起動のときに確認が失敗したら）、4（macOS の手段）、6（A7）。
3. **3回目: 小さいもの**
   - このメモの B3（server 名と予約名）、B4（idle の接続の 502）、B8（入口の断りに `Connection: close` を入れるか）。
   - 組 C: このメモの B5（CI に macOS のランナー）と、もう1本の判断点 8（darwin の vet と lint を Linux の CI に）。
   - docker 方式を勧める文の見直し（もう1本のメモのとおり、O2 を出すとき）。

**片方の答えで消えるもの、変わるもの**
- もう1本の判断点 2 が (b) か (c) なら: 判断点 3 が消える。このメモの B2 の中の口 (iii)（`hub.log` の固定の行。§8）も要らなくなる。K1a か K1b の問いは残る（落ち続ける upstream と、idle の終了（M3）の後のため）。
- もう1本の判断点 4 が (c) か (d) なら: 判断点 8 は意味がない（darwin に固有のコードがない）。組 C は B5 だけになる。
- もう1本の判断点 7 が (e) なら: このメモの側で消えるのは、`session_leader` の行を確かめるテスト（§12.1、§11.3 の 6）だけ。問いは増えも減りもしない。
- このメモの B1 が L2 なら: `--lock-fd`（§3.4）が消える。B7 は残る（記録の書き方は同じ。§5.8）。
- このメモの B6 が I1 なら: §13.2 の波が全部、host の確認の後になる。

**B6. 実装の PR を、MCP host の確認（`docs/host-protocol-probe.md`）の前に始めるか（README §12 の M2「着手の前に」の1行目、D14）**
- 背景: 2026-12-04 にユーザーが選んだ選択肢の文面は「先に始める（推奨）: 確認に左右される部分は『未決』として空けたまま、設計メモを書き始めます。確認が済んだら、そこを埋めます。」。この決定が覆うのは設計メモを書くことまでで、実装には触れていない。README §12 の M2 の「着手の前に」の1行目と D14 は、host の確認を M2 の前に置いている。
- I1: 実装は確認の後に始める（いまの README と D14 のまま）。待つ時間は、ユーザーが確認を済ませるまで（2026-11-30 に依頼。まだ）。手戻りはない。
- **I2（推奨）: 確認に左右されない PR は先に進め、左右される PR は確認を待つ。** どの PR が左右されるかは §13.1 の列。先に進めるのは W0（もう1本のメモの O1、O2）、Q1、Q2、Q4。待つのは Q3（`server/discover` に返す code と、§6.1 の読む範囲。場合 4 なら Q7 が増える）と、Q6 のうち host に関わる行（README §5.1）。Q5a と Q5b は、それ自体は確認に左右されないが、Q3 に依るので、Q3 の後になる（Q5b は B2 の答えも待つ）。手戻りはない。待つ時間は、Q3 が始められるまで（Q1、Q2、Q4 が進む間に確認が済めば、待ちは生じない）。M2 の PR の一部を確認の前に始めるので、D14 の「M2 の前に確かめる」の文面は、I2 でも直す（§15）。
- I3: 全部を先に進め、確認の結果で直す。手戻りは、場合 1〜3（§10.3）なら Q3 の定数1か所とそのテストの期待値。場合 4 なら Q7（ヘッダを作る）が増えるが、Q3 の作りは捨てない（§6.1 の読む範囲が広がる）。待つ時間はない。D14 の「M2 の前に確かめる」の文面を直す。
- 推奨の理由: 左右されない PR（lock、spawn、state dir）は、プロセスと OS の扱いで、いちばん時間のかかる部分なので、先に進める益が大きい。左右される部分は Q3 に集まっていて、Q3 を待っても、Q1、Q2、Q4 が進む間に確認が済めば遅れない。D14 が守りたいこと（プロトコルの扱いを、host の挙動を見てから決める）は、Q3 を待つことで守れる。I3 の手戻りも小さいので、確認がさらに遅れるなら、I3 に切り替えてよい。
- 答えで変わるもの: §13 の波、§15 の README §12 の1行目の案。

**B1. hub の lock を、起動の間だけ relay が持つか、hub に引き渡して hub が終わるまで持たせるか（README §4.3、§6.2 の手順の変更）**
- L1（推奨）: hub に引き渡す（§5.1）。lock が「この key の hub が生きている」の印になる。
- L2: README のとおり（ready になったら relay が放す）。
- 何が変わるか: L1 では、host が relay を起動の途中で打ち切っても（Codex の既定 10 秒など）、もう1つ hub が起動されず、承認ダイアログが二重に出ない。stale の判定が確実になり、M3 の `stop` と `ps` は lock で「生きているか」が分かる。引き換えに、hub に `--lock-fd` が増え、close-on-exec を忘れると、hub が死んでも lock が残る失敗がありうる（テストで防ぐ）。L2 では、打ち切りのたびに hub が2つ起動されうる（承認が二重、片方は secret を解決した後に listen で失敗する）。
- 推奨の理由: このツールの目的（承認ダイアログを減らす）に直に効き、host の起動の待ちが短いこと（C3）が分かっている。L1 の手順は Linux と macOS で【実測】した。
- 足りない材料: host が実際にどれだけで打ち切るか（C3）。
- B7 と組で聞く（`start-failed` を誰が書くかは、lock の持ち方に依る）。

**B7. hub の起動が失敗したとき、同じ hub を待っていたほかの relay をどうするか（§5.8）**
- **F1（推奨）: 全部が失敗で終わる。** 起動した relay が `start-failed` を書き、待っていた relay は hub を起動せずに終わる。承認ダイアログは1回の失敗につき最大 1 回（hub を起動した relay が、hub より先に死んだ場合は、記録を書く者がいないので最大 2 回）。承認を誤って閉じたような一時的な失敗でも、待っていた全部のセッションが失敗し、利用者が host で server を起動し直す。
- F2: 待っていた relay のうち1つだけが、1回だけ起動し直す。承認は最大 2 回（同じ抜けの場面では、さらに 1 回多くなりうる）。2回目が通れば、全部のセッションが続けられる。記録と待ち方が1段増える。
- F3: 待っていた relay がそれぞれ起動を試す。承認は最大 N 回（待っていたセッションの数）。
- 推奨の理由: このツールの目的は承認ダイアログを減らすこと。起動の失敗の多くは、利用者の操作が要るもの（承認を断った、config の誤り、image がない、`op` がない）で、繰り返しても同じになる。fail-loud の線に合う。
- B1 との組: L1 でも L2 でも同じ形で書ける（§5.8）。どの案でも、hub を起動した relay が先に死んだ場合の抜け（承認が最大 2 回）は残る。

**B2. 運転中に upstream や hub が終わったときの動き（D26 の見直し）**
- K1（推奨）: D26 はそのまま（hub は upstream を起動し直さずに終わる）。relay は、次の要求で hub がいなければ起動し直す（承認がもう一度出る）。session を持つ upstream では起動し直さずに終わる。起動し直した hub が ready の前に失敗したら、relay は終わる（§5.7 と同じ）。起動し直しには上限を置く。上限の数え方は2つ（§8）:
  - **K1b（推奨）: key ごとに state dir で数える（直近 10 分に 3 回まで）。** 承認ダイアログの回数（運転中の起動し直しの分）: **上限が効く場合**（10 分に 3 回より速く落ちる。約 3.3 分より短い間隔）は、開いているセッションの数によらず、key ごとに 10 分に 3 回で止まる。**上限が効かない場合:** (1) それより遅く落ち続ける upstream（約 3.3 分より長い間隔）は止めない。使っている間、落ちるたびに承認が出続ける（1時間なら最大で約 18 回）。(2) 上限に当たって relay が終わった後に、host が server を自動で起動し直すなら（C8）、そのたびに最初の起動として承認が1回足される（最初の起動は数えないため）。
  - K1a: relay ごとに数える（つないでから 60 秒以内にいなくなったら起動し直さない。1つの relay で 10 回まで）。**上限が効く場合**の最悪は、開いているセッションが N 個なら約 10N 回（セッションごとに 10 回）。**上限が効かない場合:** (1) 60 秒より長く生きてから落ちる upstream は、1つの relay の 10 回に当たるまで止めない（N 個のセッションで約 10N 回）。(2) ほかの relay が起動し直した hub に気づかずにつながった relay は、60 秒の起点が古いまま残る（すり抜けうる）。(3) host が自動で起動し直すなら（C8）、新しい relay は 0 回から数え直すので、そのたびに最大 10 回が足されうる。
  - どちらでも、窓の長さと回数（10 分に 3 回、60 秒と 10 回）は目安で、M4 で github-mcp-server の落ち方を見て直す材料にする（窓を長くする、回数を減らす、など）。
- K2: hub が secret を持ったまま upstream を起動し直す（回数を限る）。D26 の変更。
- K3: hub がいなくなったら relay も終わる。
- 何が変わるか: K1 なら、M3 の idle timeout の後も、開いているセッションがそのまま使える（使ったときに承認が出る）。起動し直しの間、その要求は古い hub の停止（docker で最大約 48 秒）と新しい hub の起動（最大 140 秒）を待つ。K2 は、upstream が落ちても承認が出ないが、hub が複雑になり、idle の後は K1 の動きも要る。K3 は、idle timeout のたびにセッションの server が落ちる。
- 推奨の理由: idle timeout（M3）の後には、どの案でも hub を起動し直すしかなく、その形は K1。上限を key ごとに数えれば、承認の回数がセッションの数に比例せず、起動し直しの連鎖（下）を確実に止められる。K2 は K1 に後から足せる。
- **もう1本のメモの判断点と組で聞く:** もう1本の判断点 2（運転中に確認が失敗したら hub を止めるか）が (a) なら、ready の後に決まって確認を落とす upstream や、port に居座る相手で、起動し直しの連鎖が起きる（そのたびに承認）。止めるのは上限だけ（K1a なら relay ごとに 10 回、K1b なら key ごとに 10 分に 3 回。どちらも、ゆっくり落ち続ける形は止めきれない。上の最悪の回数）。「起動し直しても同じになる」を伝える口（もう1本の §10.3.1 の案 (i)〜(iv)）のうち、全部の relay に届くのは state dir に残るもの（(ii)、(iii)）と、relay の側の間隔（(iv)）。relay の側の推奨は (iii)（`hub.log` の固定の行）と (iv)（K1b）の併用（§8 の最後）。もう1本の判断点 3（終了コード）の答えは relay の動きを変えない。
- 足りない材料: github-mcp-server がどれほど落ちるか（M4）。host が終わった server を自動で起動し直すか（**C8**。手順書にこの手順はまだない）。持ち主の確認が一時的に失敗する頻度（もう1本のメモ）。

**B3. server 名とサブコマンド名の衝突**
- N1（推奨）: 予約名にする（`ps`、`stop`、`logs`、`doctor`、`init`、`hub`、`version`、`help` と、将来の `run`、`relay`、`status`）。CLI の形は README §8 のまま。
- N2: relay を明示のサブコマンドにする（`mcp-repo-relay run github`）。host の設定（README §5.1）の `args` が変わり、移行（README §13）の手順も変わる。名前の衝突はなくなる。
- N3: N1 に、`--` の後ろを必ず server 名として読む逃げ道を足す（`mcp-repo-relay -- stop`）。
- 推奨の理由: host の設定が短いまま（README §5.1、slapex の設定）。予約名は少なく、利用者が付ける名前（`github`、`slack`）とぶつかりにくい。将来の名前を先に予約すれば、後からサブコマンドを足しても既存の名前を壊しにくい。

**B4. idle の接続が閉じる瞬間の 502**
- P1（推奨）: M2 では送り直さない（relay は error を返す）。M4 で本物の upstream で起きるかを見る。
- P2: hub の転送で `GetBody` を設定する（transport が、1バイトも書けなかった POST だけを送り直す）。D51 の細部（「`GetBody` は設定しない」）の変更。
- P3: hub の `idleConnTimeout`（90 秒）を短くする。upstream の idle timeout が分からないので、値を決められない。
- P4: relay が 502 をいつも送り直す。`tools/call` が二重に実行されうるので採れない。
- 推奨の理由: 起きる頻度が分からないまま D51 の細部を変えない。Go の `http.Server` の既定（`IdleTimeout` も `ReadTimeout` も 0）なら upstream は idle の接続を閉じない【推測。記憶による。このメモの作業では `net/http` を読み直していない。github-mcp-server が何を設定しているかも確かめていない】ので、github-mcp-server では起きない見込み【推測】。
- 足りない材料: github-mcp-server の HTTP server の idle timeout（M4 で、ソースか実測で）。

**B5. CI に macOS のランナーを足すか（D16）**
- 推奨: 足さない（M2 では）。macOS は、各 PR で `scripts/test-darwin.sh`（プロセスを扱う PR では `--race` も）で確かめる。M5（配布）の前に、もう一度考える。
- 足すと: macOS だけで起きる失敗（flock、setsid、socket のパスの長さ、`TMPDIR`）を、PR ごとに CI が見る。課金が増える（GitHub の macOS のランナーは Linux より高い倍率【推測。倍率はこのメモの作業では確かめていない。`progress.md` §4 のとおり、足すときに確かめる】）。CI の workflow の変更になる。
- 足りない材料: 倍率と、private リポジトリの無料の枠。
- **もう1本の判断点 8 と組で聞く。** 判断点 8（darwin の arm64 と amd64 の `go vet` と、darwin の lint を、Linux のランナーの CI と `check` に足す）は、B5 とは別のもの: macOS のコードがコンパイルと静的検査を通るかだけを見て、macOS での実行（flock、setsid、socket のパスの長さ、`TMPDIR`）は見ない。費用は Linux のランナーの数十秒【推測。もう1本のメモ】。B5 は実行を見るが、macOS のランナーの費用がかかる。判断点 8 を足して B5 を足さない組み合わせがありうる（このメモの推奨は B5 を足さない。判断点 8 には意見を持たない）。どちらも CI の workflow の変更。

**B8. hub が入口で断る応答に `Connection: close` を付けるか（小さい項目。M1 の残り。調査 `docs/investigation/m1-hub-entry-refusals.md`）**
- 背景: hub が本文を読む前に断る応答（404、405、415、503 `shutting_down`、503 `upstream_exited`）は、本文の途中で止まって応答を待つクライアント（`Content-Length` の残りが 256 KiB 未満か、chunked の終端の前）には届かない（調査の実測。Linux と macOS）。本文を送り切るクライアントには、いまでも全部届く。relay は送り切り、keep-alive を切らない（§6.3）ので、**どちらを選んでも relay には実害がない**。
- **H1（推奨）: 入れる。** 本文のある要求（`Content-Length` が 0 でないか chunked）を入口で断るときにだけ `Connection: close` を付ける（調査の報告の案 (b)）。急がない。入れる PR は Q2（§13.1。オーケストレーターの決め）。
- H2: 入れない（いまのまま）。M1 のメモの「応答そのものが届かない」の文に条件（止まったクライアントだけ）を足すだけ。
- 推奨の理由（調査の報告の推奨と同じ）: 413 の close と一貫する。止まったクライアントにも印つきの応答が届く（fail-loud）。予告のない close を持ち込まない（調査の実測で 0）。本文のない断りは keep-alive のまま。テストは `TestBodyLimit` の chunked の場面と同じ形で、時間に頼らずに書ける。
- 引き換え: close を無視して続けて書くクライアントの次の要求は、応答なしで切れる（upstream には届かない。Go は pipeline しない）。クライアントが自分で keep-alive を切ったときの `EPIPE` は、この直しでは直らない（relay の決まりで避ける）。

## 15. README に入れる変更の案

README は、この PR では変えない（Q6 で入れる。採った案だけ）。

| 節 | いまの文（要約） | 変える案 |
|---|---|---|
| §12 の M2「着手の前に」の1行目 | 各 host の版をローカルで確かめ、ヘッダを作るかを決める（着手の前に） | **B6 の答えで決まる。** どの答えでも足す文: 「設計メモは host の確認の前に書いた（2026-12-04 のユーザーの決定）。確認の結果に依る箇所（`server/discover` に返す code、ヘッダを作るか、host の起動の待ち）は、設計メモで (C) として空け、確認の後に埋める。確認はユーザー本人が `docs/host-protocol-probe.md` で行う」。そのうえで、I1 なら「実装は確認の後に始める」を残す（いまの文のまま）。I2 なら「確認に左右されない PR（設計メモ §13.1 の列）は確認の前に始めてよい。`server/discover` を扱う PR（Q3）と、README §5.1 の host ごとの行は、確認の後」（D14 の「M2 の前に」も、「`server/discover` を扱う PR の前に」に直す）。I3 なら「実装は確認の前に始め、確認の結果で直す」（D14 の「M2 の前に」も直す）。**B6 の答えが出るまでは、「実装は確認の後」を残す** |
| §12 の M2「着手の前に」のほかの行 | （各項目） | 決まったものに「→ 設計メモ `docs/design/m2-relay.md` の §n」を添える（行は消さない） |
| §4.3 の図 | relay が flock → hub が ready → unlock | B1 が L1 なら: 「relay が `hub.lock` を取り、hub に引き渡す（hub が終わるまで持つ）」。図の `unlock` を「relay は自分の fd を閉じる（lock は hub が持ち続ける）」に。`server/discover` に relay が答える矢印を足す |
| §4.2 の relay | lock を取り、生きている hub があれば再利用、なければ detach して起動 | 「lock が取れなければ hub が生きている（起動中を含む）」を足す（L1）。config の内容を hub に渡すこと |
| §6.1 | key は先頭16文字程度。`hub.pid`、`meta.json` | 「先頭 16 桁の16進」。M2 で作るのは `hub.lock`、`hub.log`、`hub.sock`（または `socket-path` の記録）、`start-failed`。`hub.pid` と `meta.json` は M3。socket の代わりの置き場所は `<TMPDIR か /tmp>/mcp-repo-relay-<uid>/<key>.sock` で、選んだパスを state dir に記録する |
| §6.2 | 1〜4 の手順。stdio は `/dev/null` と log。待つ時間の式。「1Password の承認待ち」 | 手順を §5.5 の形に（L1 なら lock の引き渡し）。hub の stdin は config の pipe、stdout と stderr は `hub.log`。待つ時間は既定で docker 140 秒、exec 131 秒（式は `hub.StartBudget`）。起動に失敗したときの、待っていたほかの relay の扱い（B7 の結果） |
| §6.3 の「運転中に upstream が終わったら」 | M2 で relay の動きを見直す | B2 の結果（推奨なら: relay は次の要求で hub を起動し直す。承認がもう一度出る。起動し直しは key ごとに 10 分に 3 回まで。session を持つ upstream では、relay は終わる） |
| §5.1 | host の設定例 | **確認を待たずに書ける:** Codex の `startup_timeout_sec` を 150 以上にする案内（既定 10 秒はドキュメントで分かっている。C3 の (A)）。**確認の後:** C3 のほかの host の打ち切り、C5 の結果（Cursor の `type: "stdio"`）、`--root ${workspaceFolder}` の回避策（C、M4）、C8 の結果（server が終わったときの戻し方） |
| §5.2、§8 | （server 名の決まりがない） | B3 の結果（推奨なら予約名の一覧と、名前の形 `[A-Za-z0-9][A-Za-z0-9_.-]{0,62}`） |
| §8 | relay の終了コードは「0、1、2、など」。`hub` の行 | relay の終了コードの表（§9.2。3 を足す）。`hub` の行に内部用のフラグ（`--config-stdin`、`--config-sha256`、`--key`、`--lock-fd`）。relay の signal（1回目で穏やかに、2回目ですぐ） |
| §11 | 6（socket のパス）、10（macOS のランナー） | 6 は「M2 で決めた（設計メモ §4.4）」。10 は B5 の結果 |
| §12 の M3 | kill -9 の後の復旧、掃除 | 「kill -9 の後に次の relay が hub を起動し直すことは M2 で入った。M3 は、残った upstream（key の label）を消す」。`stop` は lock で生きているかを見られる（L1） |
| §14.1 | テストの層 | 結合の行に relay を足す。偽の `git`（`internal/testutil/fakegit`）。`internal/cli` の `TestMain` は `hub` を第1引数で振り分ける |
| §4.2 の 413 の箇条、§12 の M2 の「relay は、本文…が 64 MiB を超えるかを…自分で確かめて断る」 | 「`Content-Length` で超えると分かるときは…本文を送り続けているクライアントは、413 を読む前に書き込みのエラー（`broken pipe`）を受けることが多い（Go の `http.Transport` で、新しい接続ごとに 10 回中 8 回…）」。§12 も同じ趣旨（PR #30 のレビューの実測） | **条件を確かめてから直す。** 調査の実測では、keep-alive の Go の Transport（試行ごとに新しい Transport。新しい接続と、health の後に使い回した接続の各 20 回）で、64 MiB + 1 の 413 は 40/40 届き、keep-alive を切ると 10〜11/20 が `EPIPE` になった。PR #30 のレビューの「新しい接続ごと」が keep-alive を切った形だったかは、確かめられなかった（§17）。確かめられたら、条件を「クライアントが keep-alive を切った（`Connection: close` の）とき」に直す案: 「…`Content-Length` つきの本文を送り続けているクライアントが keep-alive を切っている（`Connection: close`）と、413 を読む前に書き込みのエラー（`broken pipe`）を受けることが多い（Go の `http.Transport` で 20 回中 10〜11 回。keep-alive のままなら 413 が届いた）」。§12 の relay の決まり（送る前に自分で断る）は、理由を「hub は必ず断るので送る意味がない」に替えて残す。`docs/design/m1-hub.md` の §6.3 と §11.2 の同じ文も同じ直し（このメモの範囲の外。Q6 か、B8 の PR で） |
| §12 の M2（relay が hub の応答を読むときの決まり） | （keep-alive の決まりがない） | 「relay は、hub への接続で keep-alive を切らない（`DisableKeepAlives` や `req.Close` を使わない）。切ると、64 MiB 以下の本文でも、hub の 503 と 413 が書き込みのエラーに化けうる」を足す |
| §6.3 か §9 | （v1 の relay の制限の記述がない） | 「relay は GET の SSE を張らず、途中で切れた SSE の再開もしない（v1）。POST の応答の外で server が送る通知と要求は host に届かない」 |

**§10 に足す設計判断の案**（番号は振らない。仮の名前）:

| 仮の名前 | 判断 | 理由 |
|---|---|---|
| D-relay-lock | （B1 が L1 なら）relay は `hub.lock` を hub に引き渡し、hub は終わるまで持つ（close-on-exec を立てて）。lock が取れれば、この key の hub は生きていない | §5.1、§14 の B1 |
| D-config-handoff | relay は key の計算に使った config の内容を hub の stdin で渡し、sha256 を引数で渡す。hub は照らし合わせ、違えば何も起動せずに終わる | §5.2 |
| D-relay-peek | relay は本文を書き換えず、作り直さない。読むのは §6.1 の表のものだけ（`id`、`method`、`initialize` の応答の版、`Mcp-Session-Id`）。stdout には `json.Compact` を通して1行で書く | §6.1。D14、D21 の範囲の言い直し |
| D-relay-retry | relay が送り直すのは、upstream に何も届いていないと分かるとき（hub に書き切れなかった、`upstream_exited`）だけ、1回。`upstream_not_verified` は、何も届いていなくても、自動では送り直さない（起動し直しに承認が要り、同じ失敗になりうるため） | §7.1、§7.5 |
| D-relay-keepalive | relay は hub への接続で keep-alive を切らず、応答を待たずに本文を送り切る | §6.3。調査 `docs/investigation/m1-hub-entry-refusals.md` |
| D-hub-refuse-close | （B8 の結果。H1 なら: hub は、本文のある要求を入口で断るときにだけ `Connection: close` を付ける） | §14 の B8 |
| D-relay-errors | relay が作る error は code `-32603` と `data.reason`。hub と upstream のバイト列を入れない | §7.4 |
| D-relay-respawn | （B2 の結果） | §8 |
| D-reserved-names | （B3 の結果） | §3.5 |
| D-relay-socket | socket が state dir に収まらなければ `TMPDIR` の下の 0700 のフォルダに置き、選んだパスを state dir に記録する | §4.4 |
| D-start-failed | （B7 の結果。F1 なら: 起動に失敗した hub を起動した relay は `start-failed` を書き、待っていたほかの relay は起動し直さない） | §5.8 |
| D-before-probe | （B6 の結果。実装の PR のうち、どれを host の確認の前に始めるか） | §13.1、§14 の B6 |
| D-relay-signals | relay の signal は入口で捕まえ、1回目で穏やかに、2回目ですぐ止まる。hub は止めない | §9.1 |

## 16. 未決のこと、危険、M3 と M4 への申し送り

**未決（このメモの外の答え待ち）**
- (C) の全部（§0.8、§10）。B1〜B8（§14）。
- **手順書 `docs/host-protocol-probe.md` に足す必要がある手順（C8）:** 運転中に server が自分で終わったとき、host がそれを自動で起動し直すか。いまの手順書には、運転中に probe が終わる手順がない（§6.2 の項目 7 は「error の後に起動し直すか」だけ）。probe を運転中に終わらせる手段（手で probe のプロセスを止める手順、または probe に「N 件の後に終わる」の口を足す）が要る。このメモの作業では手順書を変えていない。
- 入口で断る応答（404、415 など）に `Connection: close` を付けるか（§14 の B8。調査の結果は `docs/investigation/m1-hub-entry-refusals.md`。relay の側の結論は §6.3 の「keep-alive を切らない」と「送り切る」で、どちらの答えでも relay には実害がない）。

**危険（受け入れるか、確かめるもの）**
- **state dir と socket の置き場所は、relay の環境（`XDG_STATE_HOME`、`HOME`、`TMPDIR`）で決まる。** host ごとに環境が違うと、同じ key でも state dir が分かれ、hub が2つ起動されうる（承認が二重）。動きは正しい（壊れない）。C6 で確かめる。
- **macOS の `TMPDIR` の掃除:** 代わりの置き場所の socket が、長く動く hub の間に OS の掃除で消されうる【推測】。消えると、新しい relay は hub につながらず、lock は取れないので、待つ時間を超えて終わる（fail-loud）。state dir に収まる環境では当たらない。
- **代わりの置き場所の DoS:** Linux の `/tmp` で、ほかのユーザーが `mcp-repo-relay-<uid>` を先に作ると、relay は止まる（漏れはない）。
- **版の食い違い:** Homebrew で更新すると、動いている hub は古い版のまま、新しい relay がそれを使う（relay と hub の間は HTTP と health の JSON だけなので、壊れにくい見込み【推測】）。M3 の `stop`、M5 の更新の手順で扱う。
- **`git` の解決:** relay は PATH を補わない（M3）。GUI の host の狭い PATH でも `/usr/bin/git` は見つかるが、Command Line Tools のない Mac では、それが案内のダイアログを出しうる【推測】。`GIT_DIR` などは、渡された環境のまま。
- **`hub.log` の大きさ:** 上限も回転もない（M3）。
- **hub を起動した relay が先に死んだ後の起動の失敗:** `start-failed` が書かれず、待っていた relay の1つがもう一度起動する（承認は最大で2回。§5.8 の抜け）。
- **メモリ:** 1行は最大 64 MiB で、送っている要求の本文を応答が終わるまで持つ（hub の D51 と同じ受け入れ）。
- **GET の SSE と、SSE の再開は未対応**（§6.7）。必要な upstream が出てきたら足す。
- **L1 の close-on-exec を忘れる**と、hub が死んでも lock が残り、relay は待つ時間を超えてから止まる（テストで防ぐ。§12.3）。
- **`hub.lock` を消すと、L1 の保証が崩れる**（§5.1 の決まり。PR #37 のレビューの実測）。利用者が手で state dir を消した場合も同じ（hub が動いている間に消すと、次の relay が2つ目の hub を起動しうる）。
- **key のゆれ（大文字小文字）:** macOS の大文字小文字を区別しないファイルシステムでは、`filepath.EvalSymlinks` は大文字小文字をそろえない見込み【推測】。`--root` の書き方（`/Users/a/Repo` と `/Users/a/repo`）しだいで、同じフォルダでも key が分かれ、hub が2つになりうる（壊れはしない。承認が二重）。`git rev-parse` の出力を使う既定の形では当たりにくい。M4 で確かめる。
- **起動し直しの連鎖（B2）:** ready の後に決まって持ち主の確認を落とす upstream や、port に居座る相手では、起動し直しが上限まで続き、そのたびに承認が出る（§8）。

**M3 への申し送り**
- idle timeout で hub が終わった後、relay は次の要求で起動し直す（B2 の K1）。idle の判定は、relay の要求の来かた（session ごとに1本の relay、要求ごとに1本の HTTP の要求）を前提にしてよい。
- `stop` と `ps`: L1 なら、lock を `LOCK_NB` で試せば生きているかが分かる。`stop` は health の `pid` に SIGTERM を送り、lock が空くまで `hub.StopBudget` + 余裕を待つ。`hub.pid` と `meta.json` は、`ps` の表示に要るなら足す。
- 掃除: kill -9 の後に残る exec のプロセスとコンテナ（label `mcp-repo-relay.key=<key>`、`mcp-repo-relay.server=<name>`）。M2 の relay は socket だけを消す。
- **`stop`、掃除、`doctor` は `hub.lock` を消さない**（§5.1 の決まり）。state dir ごと消すのは、lock が `LOCK_NB` で取れたとき（hub がいないとき）だけ。B2 が K1b なら、起動し直しの記録（`respawns`）も state dir にある（消すのは同じ条件で）。
- 切り離した hub が SIGHUP を受けたらどうするか（D43。端末からは来ない。M1 のメモ §10.1 の U8）。
- watchdog（M1 のメモ §11.2）。`hub.log` の大きさ。PATH の補完（relay の `git` の解決にも効く）。

**M4 への申し送り**（`docs/manual-test.md` に足す案。Q6 か、M4 の前の PR で）
- 本物の MCP host から relay を起動して使う（手順書の host ごとに）。host が起動の途中で relay を打ち切ったとき、hub が起動を続け、次の起動でそれが使われる（承認が1回）こと（C3、B1）。
- 本物の `git`: worktree、サブフォルダ、submodule、symlink の root で、key が期待どおりか。
- 運転中の承認（B2 の K1）: idle の後か upstream の終了の後に、tool を使ったときに承認が出て、成功する。
- github-mcp-server の HTTP server の idle timeout（B4）。
- relay が `Setsid` で起動した hub（制御端末なし）から呼んだ本物の `op` で、承認ダイアログが出るか、`/dev/tty` を開こうとして失敗しないか（README §11-4。`docs/manual-test.md` の #13、#16 は、M2 の後は relay から起動した hub で行う。§0.6 の U5）。

## 17. 実験と、確かめたこと

このメモの作業で行った実験（コミットしていない。ソースの写しは scratchpad の `m2-design-relay/exp-main.go`）。Linux は `dev` コンテナ（Go 1.26.11、linux/arm64）、macOS は `dev` コンテナでクロスビルドした darwin/arm64 のバイナリをこの Mac で実行した（PATH の先頭に、呼ばれたことを記録するだけの stub の `op` を置いた。記録は空だった）。

| # | 確かめたこと | Linux | macOS |
|---|---|---|---|
| E1 | 親が flock した開いたファイルを、`Setsid` の子に `ExtraFiles`（fd 3）で渡し、親が自分の fd を閉じた後も、lock は持たれたまま（別の記述からの `LOCK_NB` は `EWOULDBLOCK`） | そのとおり | そのとおり |
| E2 | 子が fd 3 に close-on-exec を立てずに孫（`sleep`、`Setpgid`）を起動し、子を SIGKILL すると、孫が lock を持ち続ける。孫が終わると空く | そのとおり | そのとおり |
| E3 | 子が close-on-exec を立ててから孫を起動すると、子の SIGKILL で lock が空く（孫は生きている） | そのとおり | そのとおり |
| E4 | `Setsid` で起動した子の sid と pgid は、子の pid | そのとおり | そのとおり |
| E5 | `Setsid` の子の終了コード（3）を、親が `Wait` で受け取れる | そのとおり | そのとおり |
| E6 | host の役が relay の役の stdout を pipe で読み、relay の役が `Setsid` の子（stdin は `/dev/null`、stdout と stderr はファイル、5 秒生きる）を残して終わると、host の役は relay の役が終わった時点（約 200ms）で EOF を読む | 209ms | 207ms |
| E7 | §3.1〜§3.4 の宣言（直した後の版）を一時 package（state、relay、hub、cli の4つ。本体は panic、M1 の型は代わりの型）に写し、`go vet` にかける（直しの作業。一時 package はコミットしていない） | 通った | - |

PR #37 のレビューの実測（このメモの作業ではない。PR #37 のコメント）: E1〜E3 を Linux と macOS で再現した。relay の役が hub を起動した直後に SIGKILL で死んでも、hub が lock を持ち続けた。hub が持っている間に `hub.lock` を消すと、新しい relay が lock を取れた（§5.1 の決まりの根拠）。2回目のレビュー（直しの差分のレビュー）では、子に fd 3 で渡した記述の `flock(LOCK_EX|LOCK_NB)` は、親が lock を持つのと同じ記述なら通り、同じファイルの別の記述なら `EWOULDBLOCK`、関係のない lock されていないファイルなら通った（Linux と macOS。§3.4 の `--lock-fd` の検査の根拠）。また、keep-alive を切ると hub の 503 が `EPIPE` に化けることを、Linux と macOS で再現した（16 KiB と 300 KiB、各 20 回。keep-alive なら 20/20 で 503）。

読んだだけのこと（【読んだ】の出どころ）:
- MCP の仕様 2025-11-25 の Transports（stdio、Sending Messages、Listening、Resumability、Session Management、Protocol Version Header）と Lifecycle（Shutdown、Timeouts）。2026-12-04 に公開のページを読んだ。
- go-sdk v1.8.0 の `mcp/streamable.go`: 最初の版は「`dev` コンテナの module cache で、POST の SSE のヘッダは最初の event を書くときに書かれる」と書いた。直しの作業で、公開のソース（v1.8.0 の同じファイル）を Web の取得の道具の要約で読み直した（module cache を読むコマンドは、パスに含まれる語のために道具に拒否された）: `servePOST` の SSE の枝は `Content-Type` などを設定するだけで、`WriteHeader` も `Flush` も呼ばない。ヘッダは最初の本文の書き込み（最初の event）とともに出る。例外として、event store があり版が範囲内なら、最初に「prime」の event を書く。GET の stream だけは `WriteHeader` と `: ok` と `Flush` を先にする。`writeEvent`（別のファイル）の中は見ていない。【読んだ（要約ごし、未再確認）】。崩れたときの影響は §6.6（設計は変わらない）。
- go1.26.11 の `net/http`（`dev` コンテナの GOROOT）: `request.go` の `NewRequestWithContext`（`*bytes.Reader` に `GetBody` を作る）、`transport.go` の `shouldRetryRequest`（使い回した接続で `nothingWrittenError` のときだけ、`GetBody` があれば本文つきの要求も送り直す。新しい接続では送り直さない）、`server.go` の `idleTimeout`（`IdleTimeout` も `ReadTimeout` も 0 なら、idle の接続に期限を置かない）。直しの作業で読んだ。
- PR #30 のレビューの測り方（§15 の README の案のため。直しの作業で読んだ）: PR #30 のレビューのコメントは、「既定の上限で 64 MiB + 1 バイト、新しい接続ごと: `Content-Length` つきは 10 回中 8 回が `broken pipe`」「keep-alive のクライアントでは、どちらも 10/10 で 413 だった」と書き分けている。「新しい接続ごと」を `DisableKeepAlives`（か `Connection: close`）で作ったのか、試行ごとに新しい Transport（keep-alive のまま）で作ったのかは、書かれていない。そのときの一時テストは、レビュー役の作業の写しにも残っていない（確かめられなかった）。上限を 1024 に下げた 8 MiB の 12/20 も、接続の作り方が書かれていない。一方、調査（`docs/investigation/m1-hub-entry-refusals.md`）は、試行ごとに新しい Transport（keep-alive のまま）で 64 MiB + 1 を 40/40 届かせ（生データでは、新しい接続の 20 回も、Linux と macOS のどちらも 20/20 が 413）、keep-alive を切ると 10〜11/20 が `EPIPE` になった。そのため、PR #30 の「新しい接続ごと」は keep-alive を切った形だった可能性が高いが、確かめられていない。

確かめていないこと:
- macOS の別のユーザーからの見え方（socket の代わりの置き場所の mode。D53 の調査と同じく、別のユーザーのアカウントは作っていない）。
- amd64。
- §3 の宣言の本体と、M1 の型に足した形でのコンパイル（E7 は代わりの型で確かめた。実装の PR が型を確かめる）。
- `Lstat` の検査で防ぐ symlink の破り方（§4.4。試していない）。
- 本物の MCP host、本物の `git` の worktree と submodule、本物の `op`、本物の Docker（どれも使っていない）。


