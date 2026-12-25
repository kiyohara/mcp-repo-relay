# M3（ライフサイクルと運用コマンド）の設計メモ

M3（README §12）の設計。M1 の `docs/design/m1-hub.md`、M2 の `docs/design/m2-relay.md` と同じく、レビューとユーザーの判断を経て、M3 の実装の仕様になる。実装のワーカーとレビュー役は、§3 の宣言と規則を package 間の契約として扱う。契約を変える必要が出たら、実装の前に報告する。

- 作成: 2026-12-07（PR #70）。直し: 2026-12-07（Codex のレビューの1回目への対応）。
- **書き直し: 2026-12-07（Codex のレビューの2回目の後）。** 2回目も「実装の前に直す」だった。原因は、範囲が開いたまま仕組みを足したこと。ユーザーが範囲を狭め（U1〜U4。§2.1）、オーケストレーターが土台と、そこから決まることを決めた（O-1〜O-3 と Y1、Y6、Y7、Y10。§2.2、§13.2）。残す仕組みを、1つずつ要求と対にして選び直し、要求のないものを消した（§0.6）。6件の判断点（Y2、Y3、Y4、Y5、Y8、Y9）は、ユーザーが決めた（2026-12-08。§13.1）。
- **直し: 2026-12-07（Codex のレビューの3回目への対応）。** 仕組みは戻さず、主張を観察したことに限り、順番と優先を決めた。扱いは §0.7。4回目と5回目への対応も同じ方針で、扱いは同じ表。
- **判断点の答え: 2026-12-08。** 6件とも、推奨の案をユーザーが選んだ（§13.1）。設計の中身は変えず、印を答えの印に替えた。未決の判断点はない。
- 前提: README（§4、§5.1、§5.2、§6、§7、§8、§10 の D1〜D75、§11、§12 の M3 と M4、§14.1）。`docs/design/m1-hub.md`、`docs/design/m2-relay.md`、`docs/design/m2-owner-check.md` の §11.3、`docs/test-doubles.md`、`docs/manual-test.md`。コードは `d536507`（このブランチの分かれ目。いまの main とは、`internal/` と README に差がない）。
- 印: **【読】** はコードか文書を読んで確かめたこと（出どころを添える）。**【推】** は読んでも試してもいないこと。**【実測】** はこのメモの作業で試したこと（ない。§17）。**〔Y4 = (a)〕** のような印は、ユーザーが決めた判断点（2026-12-08）と、その答えに依る所。印のない細部は、合意済みの方針の範囲内でこのメモが決めたもの（§14）。
- 名前: U1〜U4 はユーザーの決定、O-1〜O-3 はオーケストレーターの決定、Y1〜Y10 は判断点（§13）、N1〜N6 は README §11 の項目（前の版の U1〜U6）、P1 などは実装の PR（§12）。
- 本物の Docker、本物の `op`、MCP host を使う確かめは、手順だけを書く（§11.6）。README と、このメモ以外の文書は、この PR では変えない。README に入れる変更は §16。
- **確定: 2026-12-09（M3 の実装が main に入った）。** このメモの設計は、実装の仕様として閉じた。main に入った PR: P1 が #73、P2 が #76、P3 が #75、P4 が #74（どれも 2026-12-08）、P5a が #77（2026-12-08）、P10 が #78、P7a が #79、P7b が #80、P9 が #82（どれも 2026-12-09。日付は日本時間）。README には、§16 の変更を P8（#81）で入れ、P9 が main に入った後に、README §12 の M3 を「完了」にした（2026-12-09）。
- **直し: 2026-12-09（実装での決めを注として足した。文書だけ）。** 本文は書き換えず、該当の節の末尾に「**実装での決め（PR #nn）:**」の注を足した。正は main のコード、PR の本文、そのコメント（レビューの記録とオーケストレーターの決め）の順。足した節: §3.1〜§3.5、§4.2、§4.4、§5.2〜§5.4、§7.1〜§7.6、§8.2、§11.1、§11.4、§11.6、§15.3、§16。1回目のレビューの後、これらの注をコードに合わせて直した（§16 の注）。

## 0. 対応表

もとの資料の項目を1行ずつ並べる。扱い: **(A)** このメモが決めた。**(U)** ユーザーの決定。**(O)** オーケストレーターの決定。**(Y)** 判断点（どれもユーザーが決めた。2026-12-08）。**(D)** M3 では扱わない。U と O で前の版から変わった行だけ、変わった点を書く。

### 0.1 README §12 の M3 の箇条

| # | 項目 | 扱い | 節 |
|---|---|---|---|
| R1 | idle での終了 | (A)、(O) Y1 = 0 | §4 |
| R2 | 最後のリクエストの時刻（来た時刻か、終わった時刻でも動かすか） | (A) 遅いほう | §4.2 |
| R3 | 本文の読みの期限 | (Y) Y2 = (a) | §4.7 |
| R4 | kill -9 の後に残った upstream の掃除 | **(U) U1 で「知らせるだけ」に変わった。** 消さず、signal も送らない。記録と知らせ方は (A)、起動のときに調べないのは (O) O-2 | §5 |
| R5 | `hub.lock` を消さない。state dir ごと消すのは lock が取れたときだけ。`respawns` は消してよい | (A) 消すコマンドを作らない。lock は作らずに見る | §7.1、§7.7 |
| R6 | 後始末が固まったときの強制終了の口（watchdog） | (Y) Y5 = (c) | §6.3 |
| R7 | 切り離した hub の SIGHUP | (O) O-3 の S5。D43 のまま止まる | §6.2 |
| R8 | `ps` / `stop` / `logs` / `doctor` | (A)。終了コードは (O) Y6、`logs` の相手は (O) Y7、既定で出すものは (Y) Y8 = (b)。**(U) U4 で、`doctor` の起動試験は M4 に移った** | §7 |
| R9 | `stop` の待ちは `StopBudget` より長く | (A) `StopBudget(kind)` + 10 秒 | §7.3 |
| R10 | `stop` と `ps` は lock で生死を見る。`stop` は health の `pid` に SIGTERM | **(U) U2 で、`stop` は socket に `POST /_relay/stop` を送る形に変わった。** pid に signal を送らない。lock で見るのは (A) | §6.1、§7.3 |
| R11 | `hub.pid` と `meta.json` | (A) `meta.json` と `leftovers` を置く。`hub.pid` は作らない | §5.2、§5.3 |
| R12 | PATH の補完 | (O) O-3 の H1 | §8 |
| R13 | 完了条件: idle の後に hub と upstream が消える | (A) | §4、§11.1 |
| R14 | 完了条件: kill -9 の後に次の relay が復旧し、残った upstream も消える | **(U) U1 で狭まった。** 記録に手がかりのある残りを知らせる。記録されない場合を名前で挙げる | §5.5 |

### 0.2 README §11 の項目（N1〜N6）

| # | 項目 | 扱い |
|---|---|---|
| N1 | §11-5 idle の判定基準 | (A) 方針のまま（最後のリクエストの時刻と応答中の数。`Mcp-Session-Id` は数えない）→§4 |
| N2 | §11-6 socket パスの長さと配置（D72、D75） | (A) 運用コマンドは relay と同じ決まりで socket を見つける。`doctor` が作らずに確かめる →§7.1、§7.5 |
| N3 | §11-4 切り離したプロセスからの `op` | (D) M4。M3 は `op` の呼び方を変えない（U4 で、`doctor` も `op` を実行しない） |
| N4 | §11-10 CI に macOS のランナー | (D) M5 の前。D16 のまま。M3 は `scripts/test-darwin.sh --race` で確かめる |
| N5 | §11-2 host ごとの cwd | (D) M4。運用コマンドの repo の決め方は relay と同じ |
| N6 | §11-1、§11-3、§11-7〜§11-9 | (D) M3 に関わらない |

### 0.3 M1 のメモ（`docs/design/m1-hub.md`）の M3 への申し送り

| # | 項目 | 扱い |
|---|---|---|
| M1-1 | `last` を終わった時刻でも動かすか | (A) R2 と同じ →§4.2 |
| M1-2 | kill -9 の後の孤児の掃除と復旧 | (U) U1。R4 と同じ →§5 |
| M1-3 | PATH の補完の形と、テストの差し替えの口 | (O) H1 →§8 |
| M1-4 | `hub.log`、`meta.json` | (A) `meta.json` →§5.2。**(U) U3 で、`hub.log` は回転せず、大きさを出すだけ** →§7.2、§7.5 |
| M1-5 | key の label で孤児を探す | (A) `doctor` が、記録の名前と label が合うものを「記録のコンテナ」、記録にないものを「記録にない」と知らせるだけ →§5.4 |
| M1-6 | watchdog | (Y) Y5 = (c) →§6.3 |
| M1-7 | 詰まった stderr で停止が進まない | (Y) Y5 = (c)。relay が起動した hub はファイルに書くので詰まらない →§6.3 |
| M1-8 | `stop` は全体の上限より長く待つ | (A) R9 と同じ →§7.3 |
| M1-9 | 1 以外の 0 でない終了で、待つ側が残りを探す | (A) `stop` は終了コードを受け取れないので、記録で知らせる →§5.4、§7.3 |
| M1-10 | 本文の読みの期限 | (Y) Y2 = (a) →§4.7 |
| M1-11 | PATH の要素がすべて除かれたとき | (A) 補完の後は、子に渡す PATH が空でなくなる。`[inject.env]` の `PATH` は補わない →§8.2 |
| M1-12 | 補完を入れるときの差し替えの口 | (A) `internal/cli` の `completeDirs` →§8.3 |
| M1-13 | 切り離した hub の SIGHUP | (O) R7 と同じ →§6.2 |

### 0.4 M2 のメモ（`docs/design/m2-relay.md`）の M3 への申し送り

| # | 項目 | 扱い |
|---|---|---|
| M2-1 | idle の後は relay が次の要求で起動し直す。idle の判定は relay の要求の来かたを前提にしてよい | (A)。起動し直しは数える（O-3 の I3）→§4.8 |
| M2-2 | `stop` と `ps` の生死、`stop` の SIGTERM、`hub.pid` と `meta.json` | (U) U2、(A) R10、R11 と同じ →§6.1、§7 |
| M2-3 | kill -9 の後の exec のプロセスとコンテナの掃除 | (U) U1 →§5 |
| M2-4 | `hub.lock` を消さない、`respawns` は消してよい | (A) R5 と同じ →§7.7 |
| M2-5 | 切り離した hub の SIGHUP | (O) R7 と同じ →§6.2 |
| M2-6 | kill -9 の後の掃除 | (U) U1 →§5 |
| M2-7 | relay の `git` の解決にも PATH の補完 | (A) 補った PATH で探す →§8.2 |
| M2-8 | watchdog、`hub.log` の大きさ | (Y) Y5 = (c)、(U) U3 →§6.3、§7.2 |
| M2-9 | 起動の失敗のとき、読みの goroutine が持つ1行に error が返らない | (D) →§9.1 |
| M2-10 | 4xx の batch に別の POST の `id` が混ざる | (D) →§9.1 |
| M2-11 | 大きな config の引き渡しの途中の signal | (D) →§9.1 |
| M2-12 | 入口が戻った後、プロセスが終わる前の signal | (D) →§9.1 |
| M2-13 | host が stdout を読まない間の signal で `DELETE` が送られない | (D) →§9.1 |
| M2-14 | 5 秒の窓 | (D) 済み（PR #65） |
| M2-15 | 記録が1行多い、D8、host の起動し直しを数えない | (D) →§9.1 |
| M2-16 | state dir の中のファイルの読み取りを、待たない open と通常のファイルの確認に | (A) 読む所だけ（`OpenPrivate`）→§9.2 |
| M2-17 | `respawns` のパスを返す関数 | (A) `RespawnsPath` →§9.3 |
| M2-18 | ready の直後に終わった hub が起動の失敗に扱われる | (D) →§9.1 |
| M2-19 | dial の確認と upstream の自分の終了が重なる | (D) 受け入れたまま →§9.1 |
| M2-20 | 版の食い違い。`stop` で止める | (A) `/_relay/stop` のない古い hub には「止められない」と pid を出す →§7.3。案内は M5 |
| M2-21 | `doctor` が予約名の `.toml` を警告 | (A) →§7.5 |
| M2-22 | 起動の失敗の案内の `docker ps --filter label=...` | (A) `doctor` が同じ形で知らせる →§5.4 |
| M2-23 | op のモックの遅延を関門に置き換える | (D) M3 の範囲外 |
| M2-24 | session を持つ upstream で、hub が終わった後の relay | (A) 帰結として書く →§4.8 |

### 0.5 `docs/design/m2-owner-check.md` §11.3

| # | 項目 | 扱い |
|---|---|---|
| OC1 | kill -9 の後に残る exec の子の掃除 | (U) U1。手がかりは `meta.json` の pid。消さない →§5 |
| OC2 | 確認が upstream を止めた後の終わり方は、運転中の終了と同じ | (A) idle は判定の所で確認の失敗に負ける →§4.4 |

### 0.6 消した仕組みと、Codex の2回目の指摘

前の版にあって消した仕組み（理由）: 世代（`generation`。`stop` の対象は、止まれの要求を受けて 202 を返した hub そのもので足りる。§6.1、§7.3）、`start_budget`（Y4 の上限は今の config から出せる。§13.1）、`meta.json` の `state_dir` と `config`（key と、state dir の中に置くことで足りる）、開始時刻の印、`ProcessStart`、`BootTime`、pidfd、`--cidfile` と daemon の記録（U1 で、壊す動作がなくなった）、`hub.log` の回転と `logs -f` の開き直し、失敗の写しを起動のときの fd から読むこと（U3）、`doctor --start`（U4）、`OnStopping` と watchdog（〔Y5 = (c)〕）、`hub.log` の追記の open の確かめ（M2-16 は読み取りの項目なので、読む所だけにした）。

| 指摘 | 扱い |
|---|---|
| B1 止まれの口の呼び手と契約 | 呼び手は U2 で決まった。世代の照合は消えた。残る契約は §6.1 |
| B2 壊す動作の持ち主の確かめ | 消えた（U1）。R13 と D50 は O-1 の範囲の外（§2.2） |
| B3 回転と2つの読み手 | 消えた（U3） |
| B4 持ち越しで残りを忘れる | `leftovers` を別のファイルにし（§5.3）、外し方は 〔Y9 = (a)〕。プログラムは消し方（`docker rm -f`）を出さず、`doctor` の「記録のコンテナ」（記録の名前と label が合うコンテナ）にだけ、コンテナ名と README の節への案内を添える（5回目の決め。§5.4、§13.2）。書くのは lock を持つ hub だけで、hub の中の書き込みは並ばない（§5.2） |
| B5 「手がかりがない」と「片づいた」が混ざる | upstream の状態を none / pending / running に分けた（§5.2）。読めない記録は Y10（§5.3）。最後の書き込みの失敗は §5.6。開いた fd で確かめる（§3.1） |
| B6 `ProbeLock` と `stop` が1つの観察でない | 世代を使わず、答えた hub と、その後の観察で言う（§7.3）。`stop` は lock を取らない。lock は作らずに見て、5つに分ける（§3.1）。`List` は誤りの行にも key とパスを残す |
| B7 予算 | 起動の予算は変わらない（O-2。§2.3）。`start_budget` は消えた。`doctor` の Docker の問い合わせは key ごとに1回（§7.5） |
| B8 watchdog の掛け始め | Y5 による。作らない（〔Y5 = (c)〕。§6.3） |
| B9 idle の決まりの食い違い | 失敗の結果を条件つきに（§4.5）、3 分 20 秒を限った（§4.8）、2つの比べ方を式で（§4.3。〔Y3 = (c)〕）、`last_request` を1つの定義に（§4.2）、確認の失敗の latch を最後に見る（§4.4） |
| B10 `logs` の絞り込み | Y8 による。欄の単位の決まり（§7.4。〔Y8 = (b)〕） |
| B11 `doctor --start` | ほぼ消えた（U4）。既定の `doctor` の自己試験の注だけ残す（§7.5） |
| B12 対象の選び方と終了コードのまとめ方 | 記録で選ぶものと今の config の key の和（§7.1）。終了コードは Y6（§7.6） |
| D1 T-idle が実時間に頼る | 子の hub の時計と tick を関門で進める（§11.1） |
| D2 テストの観測 | 回転と印、世代のテストは消えた。残りは §11.3 |
| D3 手で確かめる手順 | `lstart` の手順は消えた。直しは §11.6 |
| D4 PR の依存 | 作り直した（§12） |

### 0.7 Codex の3回目から5回目の指摘

先頭の数字が回（3-、4-、5-）。

| 指摘 | 扱い |
|---|---|
| 3-1 止まり始めと終わり方の決めの順 | handler が `s.mu` の中で決まった終わり方を見て、立っていれば cancel を呼ばない。cli は signal と要求で止まり始めの状態を共有。重なりの残りは M2 の決まりのまま、と限った。D67 と D34 を当てた（§3.2、§6.1） |
| 3-2 答えが届かない POST | 送るのは1回。後は見るだけで、結果が分からなければ 2。期限は段ごと（§7.3） |
| 3-3 lock と health から言えること | 見た時点のことだけを言う。503 を `status` で分ける。送る socket はこの state dir のものだけ（`BoundSocketPath`）。結びつけた hub だけが要求を受ける。`ps` は記録と health の pid が違えば混ぜない（§3.1、§6.1、§7.1〜§7.3） |
| 3-4 持ち越しの記録の形と、消し方 | 項目に `name` を持たせ、形の決まりを足した。`meta.json` を消させない。Y10 の限りを書いた（§3.1、§5.3、Y9 の選択肢） |
| 3-5 残りを必ず見せる | 行を出すかを、記録と誤りを読んだ後に決める。読む順を決めた。`stop` の終わりに記録を読み直す。WARN は数と `doctor` への案内だけ（§5.4、§7.2、§7.3） |
| 3-6 消し方の案内と出力の決まり | 引数と環境を出すコマンドを使わない。D34 と D71 の書き方を、いまの契約のとおりに直した（§5.4、§10.2） |
| 3-7 idle の結果を決める所 | `Stop` の後に見える失敗だけを拾う、と限った。`StopBudget` を合計の上限と言わない。3 分 20 秒の前提を書いた（§4.4、§4.5、§4.8） |
| 3-8 記録の失敗と取り消し | 4 → 記録の失敗 → 取り消し、の順にした（§5.6、§14） |
| 3 決め・細部・テスト | U4 の言い方（§2.1）、Y3 の細部（§4.3）、`CarryOver` の戻り値、25% の主張、root の得方（§5.2）、テストの関門と観測（§11）、P1 → P5a と `ps` の確かめの置き場（§12） |
| 4-新 最初の POST と選んだ相手 | 仕組みは足さず、主張を変えた。相手は POST を受けた hub で、pid は 202 の pid。health は相手を選ばない。食い違いは1行で知らせる。テストを入れ替わりの形に（§7.3、§11.3、§13.2） |
| 4-1 止まり始めの境 | server に届いた失敗か `up.Done()` で見える失敗、と限った（§6.1） |
| 4-3 結びつきと 503 | `--socket` が `BoundSocketPath` と同じ hub だけが受ける。503 の枝は別の期限で、pid がなくなってから「終わった」（§5.2、§6.1、§7.3） |
| 4-4 `.rejected` の置き換え | 行き先を `Lstat` で確かめ、資格がなければ 1（§3.1、§5.3） |
| 4-5 lock がないときと見直し | 詳しいことを出す。読んだ後に lock を見直し、食い違えば「分からない」で案内なし（§5.4） |
| 4-6 Docker の案内 | その hub の Docker の上でだけ。確かめられなければ `rm -f` を出さない（§5.4、§11.3、§11.6、§16 の D50） |
| 4-7 テストの前提と 28/48 秒 | idle のテストに前提を書いた。README の言い方の直しを §16 に（D の行は注）（§4.4、§11.3、§16） |
| 4 手順 | 58 秒は POST から、140 秒は既定で、`docker ps` は `--format` で名前だけ（§11.6） |
| 4 `--root` | 消した。hub は `state.ResolveRoot(".")` で root を得て key を計算し直す（§5.2） |
| 5 Y4 の待ちの間の 503 | 確かめた 503 を得たら、すぐ 503 の枝に移る（§7.3） |
| 5 503 の枝の終わり | pid がなくなったら、終わりの読み直し（手順 5）に合流し、残りを出す（§7.3） |
| 5 404 と 409 の pid | 答えに pid はないので「直前の health で見た pid」と書く。404 の理由は「この socket では、止まれの要求を受け付けない」（§2.4、§7.3） |
| 5 Docker の案内 | プログラムの出力に `docker rm -f` を出さず、名前と README の節への案内まで。コマンドは README と手順書に条件つきで（§5.4、§11.3、§11.6、§13.2、§16、A16） |

## 1. 範囲と package の境界

### 1.1 M3 で入れるもの、入れないもの

| 領域 | M3 で入れる | 入れない（行き先） |
|---|---|---|
| idle | 見張り、判定の所と優先、止め方、`last` の定義、固定の行、health の `activity` | 本文の読みの期限（〔Y2 = (a)〕）、`idle_timeout` の下限 |
| 記録 | `meta.json`、`leftovers`、upstream の状態、起動の直後の `OnSpawn` | `hub.pid`、開始時刻の印、daemon の記録 |
| 残り | 記録から知らせる（次の hub の WARN、`ps`、`doctor`） | signal、削除（U1） |
| 停止 | `POST /_relay/stop`（U2）。SIGHUP は D43 のまま | watchdog（〔Y5 = (c)〕）、N 回目の signal |
| コマンド | `ps`、`stop`、`logs`、`doctor`（起動を伴わない確かめ） | `doctor` の起動試験（U4。M4）、`init`（M4） |
| ログ | `ps` と `doctor` が `hub.log` の大きさを出す | 回転（U3。M4 で量を測ってから） |
| PATH | `procenv.CompletePath` と、cli の入口での適用 | GUI 経由の host での確かめ（M4） |
| relay | `--state-dir` を渡す。state dir のファイルの読み方（`OpenPrivate`）、`RespawnsPath` | 起動し直しの数え方の変更（O-3 の I3）、M2 の見直しの候補（§9.1） |

### 1.2 package の境界

- `internal/state`: state dir の中のファイルの名前と形（`meta.json`、`leftovers`）、読み書き（待たない、link をたどらない、自分の通常のファイルだけ）、一覧、作らない lock の見方。**プロセスにも Docker にも触らない。** 環境は引数で受け取る【読: `internal/state/state.go` の `Home`】。
- `internal/hub`: idle の見張りと止め方、判定の所の優先、health の `activity`、`/_relay/stop`、upstream の記録を外に渡す口（`RunOptions.OnUpstream`）。**state dir を知らない**（M2 と同じ。記録のファイルを書くのは cli）。
- `internal/upstream`: 起動の直後に pid を知らせる口（`Options.OnSpawn`）。**標準ライブラリだけに依る、いまの形を保つ**【読: `internal/upstream` の import】。
- `internal/relay`: hub に `--state-dir` を渡す。state dir のファイルを `OpenPrivate` で読む。
- `internal/cli`: hub の入口（state dir を開いて lock と結びつけ、config を解釈して kind を知り、記録を書く。PATH の補完）、relay の入口（PATH の補完）、運用コマンドの引数と終了コード。
- `internal/ops`（新規）: 運用コマンドの本体。環境、stdout、stderr を引数で受け取り、自分のプロセスの環境を読まない。
- `internal/procenv`: `CompletePath`。
- `internal/testutil`: `fakedocker` と `fakeupstream` に足すもの（§11.4）。import するのは `_test.go` だけ。

## 2. 決まったこと

選択肢と引き換えと理由は §13。ここには、本文が前提にする形だけを書く。

### 2.1 ユーザーが決めたこと（2026-12-07、2026-12-08）

- **U1 残った upstream: 知らせるだけ。** hub が kill -9 などで終わった後に残った upstream（exec のプロセス、docker のコンテナ）は、起動のときに手がかりを記録しておき、次の hub、`ps`、`doctor` が「残っているかもしれない」と、消し方の案内つきで知らせる（次の hub は数だけ。§5.4）。自動では signal を送らず、消さない。M3 の完了条件は「見分けて知らせる」に狭まる（§5.5）。
- **U2 `stop`: hub の socket に「止まれ」の口を1つ足す**（`POST /_relay/stop`。§6.1）。hub が、自分で、いつもの手順で止まる。`stop` は pid に signal を送らない。D21 が変わる（§16）。socket に届く同じユーザーのプロセスなら誰でも hub を止められることは、受け入れた（いまも kill できる範囲と同じ）。別の管理用の経路や credential は作らない。
- **U3 `hub.log` の回転: M3 では入れない。** `ps` と `doctor` が大きさを出す。回転は、M4 で本物の upstream のログの量を測ってから決める。
- **U4 `doctor` の起動試験: M4 に回す。** M3 の `doctor` は、hub、upstream、コンテナ、`op` を起動せず、記録にある相手に signal を送らず、何も消さない（O の言い方。§13.2）。診断のための `git` と `docker` の子（と、その時間切れの後始末）は、これに反しない（§7.5）。
- **Y2、Y3、Y4、Y5、Y8、Y9（2026-12-08）:** 6件とも作者が推奨した案。Y2 = (a) 本文の読みの期限を付けない、Y3 = (c) 壁時計と monotonic の両方で数える、Y4 = (a) 起動の途中の hub は ready まで待って止める、Y5 = (c) watchdog を作らない、Y8 = (b) `logs` は既定で hub の行だけ（`--raw` で全部）、Y9 = (a) 利用者が `leftovers` を手で消す（§13.1）。

### 2.2 オーケストレーターが決めたこと（2026-12-07）

- **O-1 安全の土台と、その範囲。** 決まり: その動作の時点で、相手が自分のもの（この state dir の hub が起動した upstream、この state dir の hub）だと確かめられないなら、signal を送らず、消さず、「分からない」と報告する。**範囲は、M3 が新しく足す動作だけ**（前のプロセスが残したものへの動作と、別のプロセスである hub への動作）。動いている hub が、自分が起動して監督している upstream を止める M1 の手順（D37 の上限、process group への signal、自分が付けた名前への `docker rm -f`、D50 が受け入れた 2^-32 の名前の重なり）は、この決まりの外で、変えない。
  - **「signal を送らず」は、相手に何かを届ける signal のこと。** 存在を確かめるだけの signal 0（`kill(pid, 0)`。何も届けない）は、決まりに反しない。`/proc` か libproc を読む形でもよく、どちらにするかは実装の PR に任せる（簡単なほう）。どちらでも、「ある」には「使い回された別のプロセスかもしれない」と添える。
  - U1 と U2 のもとでは、M3 が足す、プロセスとコンテナへの壊す動作は残らない。ファイルについては残る（Y10 の名前の変更と、前の `.rejected` の置き換え。`leftovers` の上限で落とす項目）。どれも lock を持つ hub だけが行い、落とした数は残す（§5.3）。
- **O-2 起動のときに、残りを調べる問い合わせを足さない。** 次の hub は前の記録を読むだけで、固定の行で知らせ、記録を持ち越す。実際に調べるのは `ps` と `doctor`。成り立つことを §2.3 で確かめた。
- **O-3 Codex が「作者が決めてよい」とした8件は、Codex の推奨のとおり。** I1（idle では listener を先に閉じる。失敗の結果は条件つきで書く。§4.5）、I3（idle の後の起動し直しも数える。D64 に例外を作らない。§4.8）、C1（任意の `--state-dir` と記録の形。§5.2）、C5（`stop` は残りを消さない。分からないものは見分け方を案内し、kill の手順は出さない。見分け方は、3回目のレビューの後の決めで、引数と環境を出さないものだけ。§5.4、§7.3）、S4（時間切れは知らせるだけ。§7.3）、S5（切り離した hub の SIGHUP は止まる。D43 のまま。§6.2）、O2（`ps` は動いているもの、残りがありうるもの、読めないものを出す。§7.2）、H1（PATH。D20 のまま。§8）。8件とも、D の文面とコードに照らして合った（照らした所は各節の【読】）。
- **Y1、Y6、Y7、Y10** と、そのほかの決め（`/_relay/stop` で hub が自分に SIGTERM を送らないこと、`leftovers` を別のファイルにすること、`ps` の状態の名前、世代と `start_budget` を消すこと）は §13.2。

### 2.3 O-2 が成り立つ根拠

- **起動の予算は変わらない**（hub 126/135 秒、relay 131/140 秒（exec/docker）。README §5.1 の Codex の 150 の案内も変わらない）。
  - `hub.StartBudget` は、secret 90 秒 + `op` の停止 5 秒 + `ready_timeout` + docker の image の確認 10 秒か exec の持ち主の確認 1 秒で、記録の読み書きの枠を持たない【読: `internal/hub/budget.go`】。relay の `startBudgetMargin` 5 秒は「hub のプロセスの起動、定義の読み、listen」の分【読: `internal/cli/relay.go` の定数のコメント】。
  - 記録の読み書きはローカルのファイルだけで、場所は `runHub` の `takeLockFD` の後で `hub.Run` の前、upstream の起動の直前と直後、停止の後【読: `internal/cli/hub.go`、`internal/hub/run.go` の手順 7〜9】。この時間が margin の 5 秒に収まるのは【推】で、`writeFileAtomic` の fsync には期限がない（§15.2）。
- **残りは次の起動を妨げない**【読】: コンテナ名は起動ごとの乱数（`internal/hub/run_docker.go` の `containerName`）。docker の port は Docker が選ぶ（`internal/upstream/docker.go` の `-p 127.0.0.1::<port>`）。exec の port は `PickLoopbackPort` で空きを選ぶ。子の stdio は pipe。lock は close-on-exec（D62）。

### 2.4 そこから決まること

- 残りを調べるのは `ps` と `doctor` だけ。hub は、起動のときも ready の後も調べない（§5.4）。
- 前の記録に残りの手がかりがあっても、hub は起動を続ける（調べないので、断る根拠がない）。手がかりがあれば、WARN の固定の行を1つ出す（§5.4）。
- 記録を書けないときの終了コード（§5.6）。
- `stop` の時間切れは知らせるだけで、最後に見たもの（lock、health の pid）を言う。`stop` は残りを消さない。この socket では止まれの要求を受け付けない hub（404。古い hub、結びつけのない hub、socket が合わない hub）と key の違う hub は「止められない、確かめられない」と出し、pid は「直前の health で見た pid」として出す。kill の手順と、引数や環境を出すコマンドの案内は出さない（§7.3、§10.2）。
- 完了条件の文面と、記録されない場合の一覧（§5.5）。

## 3. 契約（宣言）

ここに書く名前と形は、PR の間の契約。細部（unexported な名前、内部の分け方）は実装に任せる。

### 3.1 `internal/state`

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

### 3.2 `internal/hub`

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

### 3.3 `internal/upstream`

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

### 3.4 `internal/procenv`

```go
// CompletePath returns a copy of env in which PATH has each of dirs that is
// not already one of its entries appended at its end, in order (D20). It
// never removes or moves an entry. PATH is the last "PATH=" entry of env, as
// in Get; earlier ones are dropped, as CleanPath does. A missing PATH and an
// empty PATH become the dirs. env is not changed.
func CompletePath(env []string, dirs []string) []string
```

- **実装での決め（PR #73）:** 足すものがなければ（`dirs` が空か、全部がもう PATH にある）、ない PATH はないまま（`PATH=` を作らない。オーケストレーターの決め）。比べるのは綴りの完全一致。`dirs` に2回あるものは1回だけ足す。空の PATH に足すときは、先頭に `:` を付けない。`dirs` の要素は `:` を含まない前提。

### 3.5 `internal/cli` と `internal/ops`

- 引数（README §8 の形）: `ps`（引数なし。repo を決めず、`git` を実行しない）、`stop [<name>] [--root <dir>] [--all]`、`logs <name> [--root <dir>] [-f]`（`--raw` が増える。〔Y8 = (b)〕）、`doctor [<name>]`。`stop --all` は `<name>` とも `--root` とも組まない（組めば使い方の誤り）。`stop --all` も `git` を実行しない。repo を決めるもの（`stop`、`stop <name>`、`logs`、`doctor`）は `--root` か `git rev-parse`。`<name>` は `state.ValidName` を通るものだけ（予約名は D65 のとおり完全一致で断る）。
- hub の内部用のフラグに、任意の `--state-dir <dir>` を足す（§5.2）。
- `internal/ops`: `PS`、`Stop`、`Logs`、`Doctor`。終了コードは §7.6。
- `completeDirs`（unexported。既定は `/opt/homebrew/bin`、`/usr/local/bin`。§8.3）。
- **実装での決め（PR #79、#77）:**
  - 振り分けは `internal/cli/ops.go`（使い方の文もそこ）。`<name>` は先頭に置き、フラグはその後（名前の後に名前でない引数があれば `unexpected arguments` で 1）。`--help`（`-h`）は、名前の後のフラグの並びにあれば使い方を出して 0（名前の前でも、名前と見なされずにフラグとして読まれる）。フラグの読みは最初のフラグでない引数で止まり、`--root --help` の `--help` は `--root` の値になる。`ps` は名前を取らないので、`ps gh --help` は `unexpected arguments` で 1。`logs -f gh` も 1。
  - 明示の空の名前（`stop ""`、`logs ""`、`doctor ""`）は、名前の誤りで 1（`""` で選ぶ範囲を repo の全部に広げない）。`--root ""` は `--root must not be empty` で 1。
  - 運用コマンドは、標準の `log` を relay と同じ固定の1行の writer に向ける。SIGINT と SIGTERM を捕まえるのは `logs -f` だけ。
  - hub の `--state-dir` は、`--lock-fd`、空でない `--key`、`--config-stdin` と組むときだけ（欠ければ使い方の誤りで 1。PR #77）。

## 4. idle での終了

### 4.1 前提

- README §6.3 と N1: 応答中のリクエストがなく、最後のリクエストから `idle_timeout` を超えたら、upstream を止めてから終わる。`Mcp-Session-Id` は数えない。本文を受け取っている途中も応答中に数える（D51）。
- **応答中に数えるもの**【読: `internal/hub/server.go` の `forward`】: 入口の確認を通った `/mcp` の POST、GET、DELETE の、確認の後から handler が戻るまで（本文の受け取りと、SSE を含む応答の全部）。数えないのは、health、`/_relay/stop`、入口で断った要求。
- relay は GET の SSE を張らないが、session を持つ upstream では終わりに `DELETE` を送る【読: `m2-relay.md` §6.7】。同じ socket に来るほかのクライアントの GET も数える。
- `Drain` は、`draining` を立てて応答中の要求を待ち（`drainTimeout`、5 秒）、残った要求を取り消して接続に読み書きの締め切り（`drainGrace`、1 秒）を付け、その後、handler が戻るのを**期限なしで**待つ【読: `server.go` の `Drain` の最後の `waitFlights(nil, waiting)`】。

### 4.2 `last_request` と基準

- **`last_request` の定義（1つ）:** 入口の確認を通った要求ごとに、来た時刻と終わった時刻の遅いほう。その最大。hub が受け始めてからの全部の要求を含み、ready の前の要求も含む。要求がなければ空。来たときと、`forward` の後始末（flight を外す所、`s.mu` の中）で、`last = max(last, now)` とする。理由: 来た時刻だけだと、長い SSE が閉じた直後に idle と見なす（M1 §6.3）。
- **idle の基準:** `base = max(readyAt, last)`。`readyAt` は、`Run` が ready の行を出す直前の時刻。要求のない hub が最初の tick で終わらない。
- health の `activity`: `last_request` は上の `last`（RFC 3339、UTC。なければ空）、`in_flight` は応答中の数。`readyAt` は出さない。
- **実装での決め（PR #75）:** monotonic の読みが同じ2つの組では、後に見たほうを取る。`base` の `max` で `readyAt` と `last` が同じなら `last`。`last_request` は秒まで（`time.RFC3339`）。

### 4.3 時計 〔Y3 = (c)〕

- 決め (c): 時刻はどれも、壁時計の値と monotonic の値を同時に取った組にする（既定は `time.Now()` から取る。テストは `RunOptions.Clock` で替える）。**次のどちらかが成り立てば idle:** `now.mono - base.mono >= idle_timeout`（monotonic の差）、`now.wall.Sub(base.wall) >= idle_timeout`（壁時計の差）。`wall` は monotonic の読みを外した `time.Time`（`Round(0)`）で持つ。外さないと `Sub` が monotonic で比べ、壁時計の差にならない。`last` と `base` の `max` は、どちらも monotonic で比べて組ごと選ぶ（壁時計が戻っても、古い時刻の組が選ばれない）。
- 効き目: 眠りの間は、壁時計の差が進む（monotonic は眠りの間に進まない【推】）。壁時計が後ろに戻っても、monotonic の差が進む。前に飛ぶと早く止まる（安全な側）。**限り:** 眠りと後ろへの飛びが重なると、どちらの差も進まず、延びうる。
- 見張りの間隔は `min(idle_timeout / 4, 30 秒)`、下限 10ms（§14）。遅れは、ふつう間隔の分まで（`idle_timeout` が 40ms より短いと下限が効いて 25% を超え、スケジューラの遅れも足される）。

### 4.4 判定の所と優先

- **判定の所:** idle は、いまの `Run` の `select`（`ctx.Done()`、`up.Done()`、`srv.checkFailed()`、`served`）に、もう1つの場合として入れる【読: `internal/hub/run.go` の手順 9】。見張りは tick ごとに `Server` の `claimIdle(now)` を呼ぶ。`s.mu` の中で、flight が 0 で、§4.3 の条件が成り立ち、`draining` でも確認の失敗でも `stopAccepted`（§6.1）でもなければ、`draining` を立てて true を返し、見張りは idle の channel を閉じる。判定と印が1つの鍵の中なので、その間に要求は入らない（入口の判定も同じ鍵の中）。
- **優先:**
  1. `select` が目を覚ました時点の決め方は、いまのまま（取り消し、upstream の終了、確認の失敗）【読: `run.go` の `canceled`、`upstreamGone`、`checkFailed`】。idle は、そのどれでもないときだけ。
  2. idle に決めた後、`Upstream.Stop` が戻ってから、その時点で見える確認の失敗を1回だけ見る: `isDone(srv.checkFailed())`、または `up.Done()` が閉じていて `up.Err()` が `ErrNotVerified`。見えれば**確認の失敗が勝つ**: 固定の行（口 (iii)）を1回出し、終了コード 3（D56）。後始末を確かめられなければ 4 が先（下の 4）。
     - 拾えるのは、exec の upstream が `Stop` より前に latch した失敗だけ。`Stop` の中で `u.mu` の下に「`Stop` が先か latch が先か」が決まり、latch が先なら `up.Err()` がそれを返す【読: `internal/upstream/exec.go` の `Stop`、`latch`、`wait`】。`Stop` が先（`done` が開いていて、持ち主の失敗がまだ記録されていない時に `Stop` が来て、`stopFirst` が立った）なら、その後の dial の失敗は「止める途中」（`errStopping`）で latch されず、確認の失敗ではない（M2 の決まり。`m2-owner-check.md` §5.1）。Server の印は `Dial` が戻った後に立つので遅れうるが、`up.Err()` が先に見せる。「`claimIdle` の後のすべての dial の失敗が勝つ」とは言わない。
  3. idle に決めた後に upstream が自分で終わった（確認の失敗でない）場合は、idle のまま。
  4. 後始末を確かめられなければ、4（`PhaseCleanup`。D30。`finish` のまま）。
- **実装での決め（PR #75）:**
  - `claimIdle` は引数の `now` を取らない（`claimIdle(ready, timeout)`）。flight、`draining`、確認の失敗を見た後に、`s.mu` の中で自分の時計を読む。upstream の終了は見ない（オーケストレーターの決め。`select` の優先で扱う）。
  - 終わりの理由は、`select` の直後に取った状態から、純関数（`decideEnd`）で決める。見張りの goroutine を待つ間に取り消しが来ても、決めた終わりは変えない。
  - idle 以外が勝ったときは、`unclaimIdle` で、claim だけが立てた `draining` を戻す（`Drain` と `Shutdown` が立てたものは戻さない）。そのため、`Drain` のない道（upstream の終了、確認の失敗）では、後始末の間に来た要求は `shutting_down` でなく、`upstream_exited`、`upstream_not_verified`、dial の失敗のどれかを受ける。`Drain` のある道（取り消し、`Serve` の失敗）では、idle 以外でも、`Drain` の間は `shutting_down` を受ける。
  - idle の固定の行の前に、`Shutdown` に加えて listener を明示して閉じる。idle で起きた後に見た `Serve` の誤りは、WARN の行（`the server stopped with an error`）になり、結果は変えない。`Serve` の終わりで起き、起きた時点で、取り消し、確認の失敗、upstream の終了のどれも見えなかったときは `PhaseListen`（どれかが見えれば、`decideEnd` の順で、そちらの終わりになる）。
  - idle の判定は、どちらかの時計の差が期限に達したら（`>=`）。見張りの間隔は `max(10ms, min(timeout/4, 30s))`。確認の失敗が勝ったときの終了コードは、後始末が済めば 3、済まなければ 4。
  - 分かっている限り: claim と別の起きる理由が同じ瞬間だと、`draining` が一瞬立ち、その間の要求は 503 `shutting_down` を受ける。darwin の monotonic の時計（`mach_absolute_time`）が眠りの間に進まないことは、読んだだけ【推】。

### 4.5 止め方（O-3 の I1）

- 順番: `claimIdle` → `Shutdown`（listener を閉じる。socket のファイルも消える【読: `run.go` の「Serve has closed the listener, which removed the socket file」】）→ idle の固定の行 → `Serve` の戻り → `Upstream.Stop` → §4.4 の 2 → `finish`。signal のとき（`Drain` → `Stop` → `Shutdown`）の並べ替えで、段ごとの待ちの予算（`StopBudget` の数字）は D37 のまま。期限のない待ち（signal のときの `Drain` の最後、記録の fsync）は残り、合計の上限は約束しない（§6.3）。
- `claimIdle` から listener を閉じるまでに、使い回した接続で来た要求は 503 `shutting_down` を受け、relay は送り直さない（D66）ので、host に error が返る。書き切った後に切れた要求は、その要求の失敗（`response_incomplete`）。
- listener を閉じた後の要求は、dial に失敗する。relay は、何も書けなかった要求を、hub を見直してから1回だけ送り直す【読: `internal/relay/proxy.go` の、書いていない失敗を `retry` に渡す所と `onEvent`】。hub が upstream を止めている間（exec 15 秒、docker 35 秒）は、lock が持たれて socket がないので、relay は起動の途中の hub と同じに見て待つ【読: `internal/relay/start.go` の `start`】。lock が空けば、起動し直しの口を通って新しい hub を起動し、送り直す。
- **それでも host に error が返る場合:** session を持つ relay（起動し直さずに終了コード 3）、起動し直しの上限、新しい hub の起動の失敗、host の要求の期限が「止まるのを待つ時間 + 起動の待ち」より短いとき。新しい hub が `op://` を解決すれば、承認が出うる。
- この間、`ps` には `busy` と出る（§7.2）。

### 4.6 終了コードと固定の行

- **終了コードは 0**（O の Y1。§13.2）: idle で止まり、後始末も済んだ。確かめられなければ 4、確認の失敗が勝てば 3。
- idle で止めるとき、`level=INFO` の固定の行 `msg="stopping the hub because it was idle"` を1行出す。値は別の欄（`idle_timeout=30m0s`）。この行は「止めるつもり」の印で、「きれいに終わった」の証拠ではない。relay はこの行を使わない。

### 4.7 本文の読みの期限 〔Y2 = (a)〕

- 決め (a): 付けない。本文の途中で止まったクライアントがいると、hub は idle で終わらない。relay は本文をメモリから一度に書き切るので、当たらない【読: `m2-relay.md` §6.3】。開いた SSE も hub を生かすので、`idle_timeout` は、どのみち token の寿命の絶対の上限ではない。README §7 にそう書く（§16）。

### 4.8 relay から見た idle の後

- idle で hub が終わった後の relay の動き【読: `internal/relay/start.go` の `start`、`underLock`、`relay.go` の `respawnGate`、`proxy.go`】:
  - **使い回す:** ほかの relay が起動した新しい hub が答えれば、それを使う（起動し直しの口を通らない）。
  - **起動を断る:** 自分が起動する番になったときだけ口が聞かれ、session を持つ relay は終了コード 3。
  - **session を失う:** session を持つ relay が新しい hub を使い回すと、upstream の印のない 404 で終わる。github-mcp-server は stateless なので当たらない。
- **起動し直しは数える（O-3 の I3。D64 のまま）:** relay は、最初の起動のほかは、理由を分けずに数える【読: `respawnGate`】。10 分の窓に3回あれば、4回目を断る。起動し直しが全部 idle により、時計がふつうに進み、`respawns` の行がどれも読めて過去の時刻なら、`idle_timeout` が 10 分 / 3（約 3 分 20 秒）より短いときだけ当たる。窓の中にほかの理由の起動し直しがあるとき、`respawns` に未来の時刻か読めない行があるとき（どちらも窓の中に数える【読: `internal/state/respawns.go` の `RespawnsWithin`】）、壁時計が前に飛んで idle が早まったとき（§4.3）は、それより長い `idle_timeout` でも当たりうる。
- `idle_timeout` に下限は置かない（README §5.2 の「正の値」のまま）。README §5.2 に「数分より短い値は勧めない」と書く（§16）。テストは短い値を書く。

## 5. 記録と、残りの知らせ

### 5.1 何が残るか

- **ready の前に hub が kill -9 された:** 起動した relay は、lock の同じ open file description を、ready か失敗の記録まで持つ【読: `internal/relay/start.go` の `ready`、`failed`、`timedOut`（それぞれの最後に relay の fd を閉じる）】。relay は hub の終わりを見て、`start-failed` を書き（D63）、stale な socket を消してから lock を放す。
- **ready の後に kill -9 された:** lock は kernel が放し、socket のファイルは残る（次の relay が stale として消す。README §6.2）。
- **exec:** 子は `Setsid` で自分の session と group を持ち、hub が kill されても残る【読: `internal/upstream/exec.go`】。記録にあるのは頭の子の pid だけで、頭が終わった後の子孫は記録から分からない。
- **docker:** `docker run` の CLI は自分の group にいる（`Setpgid`）【読: `docker.go`】。コンテナは CLI と別に動き、公開した port を持ったまま残る。CLI が生きている間は、コンテナを作る途中でありうる【推】。
- **token:** ヘッダで注入する形では、upstream 自身は secret を持たない。`[inject.env]` で secret を渡した upstream は持つ（README §7）。どちらでも、残った upstream は port を持ち、来た要求に答えうる。
- **前景の hub**（手で起動したもの）は記録を書かない（§5.2）。

### 5.2 `meta.json`

- **書く者:** relay が `--lock-fd` と `--state-dir` を渡して起動した hub の cli の入口。`--lock-fd` だけの起動（M2 の relay、`internal/cli/hub_relay_test.go` の lock の引き渡しのテスト）は、いまのまま動き、記録を書かない。hub のフラグは `flag.ContinueOnError` で読み、知らないフラグは使い方の誤り（1）なので、任意のフラグを足しても、いまの起動は壊れない【読: `internal/cli/hub.go`】。relay は hub として自分の実行ファイルを起動する【読: `start.go` の `spawn`】ので、新しい relay が古い版の hub を起動するのは、動いている間に版を戻したときくらいで、そのときは古い hub が 1 で終わり、relay も 1 を返す（前提の誤りとして見える）。`internal/relay/hubrole_test.go`（知らないフラグを断るテスト用の hub）は、同じ PR で直す。
- **前提:** `--state-dir` は、`--lock-fd`、`--key`、`--config-stdin` と組むときだけ使える（欠ければ使い方の誤りで 1）。
- **root（O の決め。§13.2）:** hub は `state.ResolveRoot(".")` で root を得る。relay は、symlink を解いた root（`ResolveRoot` か `RepoRoot`）で key を計算し、`cmd.Dir = o.Root` で hub を起動する【読: `internal/cli/relay.go`、`internal/relay/start.go` の `spawn`、`internal/state/state.go` の `ResolveRoot`】。`--config` のパス（repo の外を指しうる）からは root を作らない。
- **state dir と結びつける:** hub は `--state-dir` を `state.Lookup` で開き（作らない）、次を確かめる: `--lock-fd` の file と `<state-dir>/hub.lock` が同じもの（dev と inode）、フォルダの名前が `--key`、`state.Key(root, --name, 検証した config のバイト列)` が `--key`。違えば、記録を書かず、何も起動せずに 1（fail closed）。さらに、自分の `--socket` がその state dir の `BoundSocketPath` と同じときだけ `/_relay/stop` を受ける（違えば記録は書くが、`RequestStop` を渡さず 404。§6.1）。
- **kind を知る所:** cli は、検証した標準入力の config のバイト列（`--config-stdin`）を `config.Parse` で読む。`hub.Run` に渡すのと同じバイト列で、ファイルを読み直さない。
- **書く時（どれも hub のプロセスの中で、この順に1つずつ。並ばない）**【読: `internal/hub/run.go` の手順 7〜9 と `finish`】:
  1. 結びつけの後、`hub.Run` の前: 前の `meta.json` と `leftovers` を読む（読めなければ §5.3 の Y10）。前の `meta.json` の upstream が none でなければ `CarryOver`。その後で、新しい `meta.json`（hub の pid、`started`、upstream は none）を書く。
  2. upstream の起動の直前: pending（docker は、hub が決めたコンテナ名を添える【読: `internal/hub/run_docker.go` の `containerName`】）。
  3. `OnSpawn` を受けて: running と pid。
  4. none に戻す: (a) 起動が、`ErrLeftBehind` を包まない error を返した（何も起動しなかった場合と、起動して失敗し、その後始末が済んだ場合）。(b) `Stop` が nil を返した。`finish` が残りを判定するのと同じ条件。これがないと、ふつうの起動の失敗（2）のたびに「残っているかもしれない」が1件増える。
  - それ以外（kill -9、`ErrLeftBehind`、記録を書く前に終わった）では pending か running のまま残り、次の hub が持ち越す。
- hub が終わっても、プログラムは `meta.json` を消さない（`stop <name>` と `logs <name>` が、config を直した後の古い hub を root と名前で選ぶのに使う。README §8 の「cwd の repo の全 hub」）。
- **実装での決め（PR #77）:**
  - 結びつけの確かめ（この順。どれかに通らなければ、`mcp-repo-relay: hub: --state-dir: ...` の固定の1行を出して 1。記録を書かず、子を起動しない。その前に PATH の補完の INFO の行を書くことはある。記録と `/_relay/stop` の可否は、state dir、lock、key、socket の結びつきだけで決まり、前景か、親の pid か、では区別しない）: パスが絶対で clean で、最後の名前が `--key`。`state.Lookup(<パスの2つ上>, --key)` の `Path` がそのパス（1つ上のフォルダの名前は `mcp-repo-relay`。state home は環境からでなく、パスから求める）。`--lock-fd` の file と `<state-dir>/hub.lock` が同じ dev と inode。**`hub.lock` が、このユーザーの通常のファイル**（`ProbeLock` が受け入れるのと同じ範囲。§3.1。オーケストレーターの決め）。`hub.lock` がない、`Lstat` できないときも 1。`state.ResolveRoot(".")` の root から計算し直した key が `--key`。
  - **定義を parse できない hub は、結びつけだけを確かめ、記録を読み書きしない**（定義の誤りは `hub.Run` が出す。1）。
  - 記録の `name` は実際の名前（`--name`、なければ `--config` の名前の部分）。`root` は `ResolveRoot(".")`。
  - pending の失敗は、ctx を見ずに 1（`PhasePrecondition`）。running の失敗（`StageRecord`）は 2（確かめられなければ 4）。none を書けなかったときは、WARN の固定の行（`the end of the upstream could not be recorded; the next hub will report it as possibly left running`）だけで、終了コードは変えない。取り消しの見本は、none を書く前（出力を閉じた直後）に取る。
  - 記録の誤りは、`internal/state` の誤りを包まない固定の文（`the state of the upstream could not be recorded (<state>)` など）。
  - テストの役だけの口: `CLI_TEST_HUB_EXIT_DIR`、`CLI_TEST_HUB_CLOCK_DIR`、`CLI_TEST_HUB_HOLD_DIR`（`internal/cli` の `TestMain` の hub の役）。

### 5.3 `leftovers`

- 前の hub の upstream の手がかりを、`meta.json` の置き換えで失わないための、別のファイル（O の決め。§13.2）。持ち越すのは lock を持つ hub だけで、`ps`、`doctor`、`stop` は読むだけ。
- **持ち越し:** §5.2 の 1 で、前の `meta.json` の upstream が none でなければ1件足し、その後で `meta.json` を置き換える。hub が `CarryOver` と `WriteMeta` の間に終わると、次の hub が同じ `meta.json` をもう一度読むので、hub の pid と `started` が同じ項目は足さない。
- **上限:** 8 件。あふれたら古いものから落とし、落とした数を同じファイルの `dropped` に足す（`ps`、`doctor`、§5.4 の行が数を出す）。
- **外し方 〔Y9 = (a)〕:** 利用者が手で消すのは `leftovers` だけ。`meta.json` は消させない（消す間に relay が hub を起動すると、新しい hub の pending や running の記録を消しうる）。`leftovers` を消すと、`dropped` の数も含めて、全部の項目を片づけたことになる。案内の行は「その server を使う session がないときに消す」と書く。引き換え: その注意を守っても、消す間に起動した hub が足したばかりの項目を失うことが、まれにある。kill -9 の後にまだ次の hub が起動していなければ、手がかりは終わった hub の `meta.json` にあり、次の hub が持ち越すまで `ps` と `doctor` が出し続ける。
- **読めない記録（O の Y10。§13.2）:** 起動のときに、前の `meta.json` か `leftovers` が読めない、形が違う（`ReadMeta` か `ReadLeftovers` が断った）ときは、`SetAside` で `<name>.rejected` に名前を変えて脇に置き、WARN の固定の行を出して、起動を続ける。`ps` と `doctor` が `.rejected` があることを出す。**限り:** 残るのは直近の1つだけ（前の `.rejected` は置き換えて失う）。置き換える前に、行き先を lock を持ったまま `Lstat` で確かめ、自分の通常のファイルでなければ（link、フォルダなど）、置き換えずに 1（O-1）。名前の変更に失敗したときも、起動を続けず 1（§5.6）。
- **実装での決め（PR #76、#77）:** `dropped` は `math.MaxInt` で止まる。脇に置いた名前は `meta.json.rejected` と `leftovers.rejected`。行き先が FIFO、元のファイルの hard link、他人のファイルのときも、置き換えずに失敗する（§3.1 の注）。WARN の固定の行は `msg="a record of the state directory could not be used; it was set aside as .rejected"` で、欄は `record=`（`meta.json` か `leftovers`）だけ。

### 5.4 知らせ

- **次の hub:** §5.2 の 1 の後、`leftovers` に項目があるか `dropped` が 0 でなければ、WARN の固定の行を1つ出す（O の決め。§13.2）: `msg="an earlier hub may have left its upstream running; see doctor"`、欄は `entries=<n>`、`dropped=<n>` だけ。pid、コンテナ名、消し方はこの行に出さず、`ps` と `doctor` が出す。〔Y9 = (a)〕 なので、利用者が消すまで、起動のたびに出る。
- **読む順:** `ps`、`doctor`、`stop` は、`meta.json` を読んでから `leftovers` を読み、hub の pid と `started` が同じ項目は1つにする。hub は `leftovers` に足してから `meta.json` を置き換える（§5.2 の 1）ので、この順なら、間に hub が何回起動しても、読んだ `meta.json` の手がかりは、どちらかのファイルに見える（上限で落ちた分は `dropped` に数が出る）。逆の順では、間の置き換えで失いうる。
- **`meta.json` の upstream を「残り」とする条件:** 記録を読む前と後の2回 `ProbeLock` を見て、2回とも空くか見えず、かつ読んだ記録の upstream が none でないとき（lock がない場合も詳しいことを出す）。2回の結果が違う、後で持たれていた → 「分からない（入れ替わりの途中かもしれない）」と出し、消し方を添えない。`leftovers` の項目は、前の hub が lock を放した後に持ち越されたものなので、この見直しは要らない。
- **`ps`:** state dir の行の下に、`leftovers` の項目と、上の条件の `meta.json` の upstream を字下げして出す。exec の子と docker の CLI の pid は「ある（使い回された別のプロセスかもしれない）」「ない」「分からない」のどれか（§2.2 の確かめ方。ローカルの読みだけ）。コンテナは「確かめていない（`doctor` で確かめる）」。exec の pending は「pid の分からない upstream があるかもしれない」。
- **`doctor`:** `ps` と同じものに加えて、docker の key ごとに1回だけ、いまの環境の daemon に `docker ps -a --filter label=mcp-repo-relay.key=<key>` を問い合わせる（上限は `upstream.DockerCommandTimeout`、10 秒。項目の数で延びない）。記録の名前が、名前と2つの label の合うコンテナとして出れば「記録のコンテナ（いまの Docker の上で）」。この名前は、その hub が使った Docker（`DOCKER_HOST`、context）の上でだけ意味がある。記録はどの Docker かを持たず、label も Docker を示さない【読: `internal/hub/run_docker.go`】。名前は起動ごとの乱数（4 バイト）を含む（D50）ので、同じ key と label を使う別の state home の hub のコンテナとは、名前が重ならない（D50 が受け入れた 2^-32 の重なりと、記録を写した場合を除く）。出なければ「いまの daemon には見えない（別の daemon にはありうる）」。問い合わせの失敗、切れた出力、形の合わない行は「分からない」。key の label を持ち、記録にない名前は「記録にない（別の state home の hub か、手で起動した hub のものでありうる）」。
- **消し方の案内（行に添える。O の決め。§13.2）:** 引数や環境を出すもの（`docker inspect` の生の出力、`ps -o command`）は案内に使わない（token が出うる。README §7）。見分けられなければ、案内は「分からない」で終える。
  - docker: プログラムの出力（`ps`、`doctor`、`stop`、hub の WARN）には `docker rm -f` を出さない（O の決め。§13.2）。`doctor` の「記録のコンテナ」にだけ、記録のコンテナ名と「確かめ方と消し方は README の該当の節」という案内を添える。確かめ方と `docker rm -f <name>` は、README と手順書に「その hub が使った Docker の上で」の条件つきで書く（§16）。「見えない」「分からない」「記録にない」には添えない。
  - exec: プログラムには、pid が同じプロセスかを見分けられないので「分からない（pid <pid> はある）」で終え、引数と環境を出さない見方（`ps -p <pid> -o lstart=,comm=`。開始時刻が記録の `started` の後で近いか、実行ファイルがその server のものか）だけを添える。pending と「ない」には何も添えない。
  - どれも、確かめるのは利用者で、プログラムは何もしない（U1）。
- `doctor` も `ps` も、記録を書き換えない。
- **実装での決め（PR #77、#79、#80）:**
  - 次の hub の WARN は、持ち越しと `meta.json` の書き込みの後に `leftovers` を読み直して出す。読み直せなければ 1（PR #77）。
  - `ps` と `doctor` の行の文（PR #79）: exec の pid が「ある」ときは `exec: upstream pid <pid> exists (it may be another process that reused the pid); to tell whether it is the upstream, look at its start time and command name with: ps -p <pid> -o lstart=,comm=`。docker は `the container is not checked (doctor checks it)`（`ps`）。exec の pending は `exec: an upstream whose pid is unknown may be running`。`doctor` の「記録のコンテナ」は `it is the recorded container, on the current Docker` に、README の §7 の行を指す固定の案内を添える。
  - lock が2回の見方の間に「ない」と「空き」の間で変わったとき、持たれていたものが空いたときも「分からない」。どちらも `ps` は 2。`leftovers` の項目は、そのときも出す（PR #79）。
  - `doctor` の `docker ps` の出力は 64 KiB まで。key の合わない行、切れた出力、重なった名前は、全体を「分からない」にする（PR #79）。
  - `stop` の終わりの読み（§7.3 の 5）: 2回の見方の間に lock が変わったか、見られなかったときは、`it cannot be told whether it is left (from meta.json; <why>): ...` の固定の行を出す（終了コードは 0 のまま）。新しい hub が別の pid で答えたことは、`ps` の `metaOther` と違って、それだけではこの行を出さない（出すのは、前後の lock の見え方が食い違ったか、見られなかったときだけ。そのときは、別の pid の答えがあっても出す）。同じ記録（hub の pid と `started`）を `leftovers` から出したときは、`meta.json` の分を省く（1回だけ出す。PR #80）。

### 5.5 完了条件と、記録されない場合

- **完了条件の文面（README §12 の M3。U1）:** 「idle の後に hub と upstream が消える。hub を kill -9 しても次の relay が復旧し、記録に手がかりのある残りは、次の hub が `hub.log` に数で、`ps` と `doctor` が中身と消し方の案内つきで知らせる（見分けられないものは「分からない」）。自動では消さない」。
- **記録されない場合（この一覧の残りは、知らせられない）:**
  - 前景の hub（手で起動したもの）。
  - `--state-dir` なしで起動した hub（M2 の relay が起動した hub、`--lock-fd` だけの起動）。
  - M3 より前の hub が残したもの（docker は `doctor` の「記録にない」で見つかりうる。exec は見つからない）。
  - 記録が読めないとき（Y10 で脇に置いた `.rejected` の中身は使わない。あることだけを出す）。
  - 別の state home（`XDG_STATE_HOME` が違う環境）の hub。
  - 上限を超えて落とした項目（数だけ残る）。
  - exec の頭の子が終わった後の子孫。
- **記録はあるが、中身が少ない場合:** exec の起動から pid の記録までの間に hub が終わると、pending のまま残り、「pid の分からない upstream があるかもしれない」と知らせる（失わない）。停止の後に none を書けなければ、次に「残っているかもしれない」と出る（安全な側）。

### 5.6 記録を書けないとき

- upstream の起動の前（§5.2 の 1、2、Y10 の `SetAside`）: upstream を起動せずに 1。§5.2 の 2（pending）の失敗は、docker の image の確かめと secret の解決（`op`）の後に起きるので、約束できるのは「upstream は起動していない」だけ。state dir は前提で、relay の「記録を読み書きできない → 1」と同じ扱い。relay も 1 を返す（D63）。
- 起動の直後（§5.2 の 3）: `OnSpawn` の error で、upstream の package が止める。止まったと確かめられれば 2、確かめられなければ 4（D30。4 が勝つ）。
- **取り消しと重なったとき（作者の決め。§14）:** いまの起動の失敗の経路は `finish(ctx.Err() != nil, ...)` で、同じ時に取り消しが来ていると、後始末の済んだ失敗が 0 になる【読: `internal/hub/run.go` の手順 7 と `finish`】。記録の失敗はこれに当てない。順は、4（後始末を確かめられない。D30）→ 記録の失敗（起動の前は 1、`StageRecord` は 2）→ 取り消し（0）→ ほかの失敗。hub の境目で、pending の失敗は `ctx` を見ずに `PhasePrecondition`（1）の `*Error` として返し、`finish` は `StageRecord` の起動の失敗について `canceled` を見ない（`PhaseUpstream`、2。`ErrLeftBehind` を包めば 4）。理由: 0 は「何も問題がない」で、書けない state dir を隠すと、残りの知らせ（§5.4）が当てにならないことに、利用者が気づけない。
- 停止の後（§5.2 の 4）: WARN の行だけ。終了コードは変えない。

## 6. 停止

### 6.1 `POST /_relay/stop`（U2）

- **受ける形:** パスは `/_relay/stop` に完全一致、メソッドは POST だけ（ほかは 405。`Allow: POST`）。本文は JSON の `{"key":"<key>"}` だけで、1 KiB まで（超えれば 413）。読めない、形が違えば 400。upstream に渡さず、ヘッダを注入せず、応答中の数にも数えない。誤りの答えは、hub のほかの断りと同じ形（`X-Relay-Error` と、本文の `code`）。本文を読む前の断り（404、405、`Content-Length` で分かる 413）は `refuseUnread` と同じく、本文があれば `Connection: close`（D67）。答えとログに、要求のバイト列と JSON の decoder の誤りの文言を出さない（固定の code と型の名前だけ。D34）。
- **受ける hub:** `RequestStop` があるのは、§5.2 の結びつけが済み、自分の `--socket` がその state dir の `BoundSocketPath` と同じ hub だけ。前景の hub、`--lock-fd` だけで起動した hub、socket の違う hub は 404（古い hub と同じに見える）。202 を返す hub は、この state dir の lock を持ち（確かめ済み）、この state dir の socket で受けているので、その hub が終われば lock が空く（§7.3）。
- **key:** 本文の key が hub の key（`RunOptions.Key`）と違えば 409（`key_mismatch`）で、止めない（key のない hub は結びつけがなく、404）。
- **止まり始めは1回だけ。順番:** handler は `s.mu` の中で、前の要求を受けた印（`stopAccepted`）、`draining`（idle の判定か `Drain`）、確認の失敗（`failed`）、upstream の終了のどれかが立っているかを見る。立っていれば、`RequestStop` を呼ばずに 202 を返す（終わり方はもう決まっている）。どれも立っていなければ、同じ鍵の中で `stopAccepted` を立て、鍵の外で `RequestStop` を呼んで 202 を返す。`Run` が `draining` を立てる前に来た2つ目の要求も、`stopAccepted` で止まる。答えは `{"status":"stopping","pid":<hub の pid>}`。health は確認の失敗の間も `ok` を返しうる【読: `server.go` の `serveHealth`】ので、この判定は health に頼らない。
  - `RequestStop` は cli の止まり始めの状態（signal と共有。§3.2）を通るので、signal が先なら何もしない。
  - `RequestStop` を呼んだ後は、signal と同じ取り消し。hub はいつもの手順（`Drain` → `Stop` → `Shutdown`）で止まり、後始末が済めば 0、確かめられなければ 4（D30。202 の後も同じ）。
  - **言えるのはここまで:** handler が拾うのは、見た時点で server に届いている失敗（`failed`）か、`up.Done()` で見える終わりだけ。exec の upstream は latch を先に記録し、server の `failed` は `Dial` が戻った後に立つ【読: `internal/upstream/exec.go` の `latch`、`server.go` の `DialContext`】ので、latch 済みでまだ届いていない失敗は拾えない。そのときと、handler が見た後で失敗が起きたときに、`select` が取り消しを先に選べば、取り消しが勝ち、固定の行（口 (iii)）は出ない。signal と同じ、M2 で決めた扱い（`m2-owner-check.md` の `hub.Run` で latch と `Stop` が重なる場面の (1)）で、変えない。
- **hub は自分に SIGTERM を送らない**（O の決め。§13.2）: 重ねて来た要求が「無視した signal」の warn にならず、終わり方を決める所が `Run` の1か所のまま。
- **古い hub**（M2）は、知らないパスとして 404 を返す【読: `internal/hub/server.go` の `handle`】。listener を閉じた後の hub には、つながらない。`stop` の扱いは §7.3。
- **呼べる者:** socket に届く同じユーザーのプロセスなら誰でも（U2。kill できる範囲と同じ）。
- 本文の上限 1 KiB と code の名前 `key_mismatch` は、このメモが決めた（§14）。

### 6.2 SIGHUP（O-3 の S5）

- D43 のまま、切り離した hub も SIGHUP で止まる【読: `internal/cli/hub.go` の `stopOnSignals` は SIGHUP を含む】。relay が起動した hub は `Setsid` で制御端末を持たないので、端末からは来ない。来るのは、ほかのプロセスが送ったときだけ。

### 6.3 watchdog 〔Y5 = (c)〕

- 決め (c): 作らない。`OnStopping` も作らない。
- 理由: 上限のある段は、upstream の停止（D37）、shutdown（2 秒）、`Serve` の戻り（5 秒）。固まりやすいのは前景の hub の stderr で、relay が起動した hub はログをファイルに書くので詰まらない（README §8）。前景には人がいる（SIGKILL。D44 の引き換えのまま）。
- **引き換え（残るもの）:** `Drain` の最後の待ちには期限がない【読: §4.1】。記録の書き込み（fsync）にも期限がない【推】。切り離した hub がそこで固まることも含む。固まった hub は `/_relay/stop` に答えることも（後始末で固まっても HTTP には答えうる）答えないこともあり、`stop` は時間切れを知らせるだけ（§7.3）。
- README §12 の M3 の「検討する」の結論として、D44 に一文を足す（§16）。

## 7. 運用コマンド

### 7.1 共通

- **環境:** `procenv.CompletePath(os.Environ(), completeDirs)`（§8）を1回作り、`CleanPath` を通してから使う。`git` と `docker` も、この環境で探して実行する。
- **state home:** `state.Home(env)` の1つだけ。`--all` も、その中だけ。
- **一覧:** `state.List`。誤りのある state dir は、key とパスを添えた「分からない」の行にして、ほかを続ける。
- **対象の選び方:** `stop`、`stop <name>`、`logs <name>`、`doctor` の対象は、`meta.json` の `root`（と `name`）が合う state dir と、今の config から計算した key の state dir の和。今の config が読めなくても、記録で選べる対象は続ける（その config の誤りは行で出す）。`meta.json` のない state dir（M3 より前の hub、`--lock-fd` だけで起動した hub）は、今の config の key と一致するときだけ対象にし、「記録なし」と出す。`--all` と `ps` は全部。
- **生死（見た時点のことだけを言う）:** `ProbeLock`。ない → 「lock が見えない」（起動されたことがない、とは言わない）。空き → その時点で lock を持つ者はいない。持たれている → 誰かが持っている（hub、起動の途中か失敗の記録の途中の relay、ほかのコマンドの一瞬の見回り）【読: `internal/state/lock.go`、`internal/relay/start.go` の `start`】。lock のファイルが不正か、エラー → 「分からない」（取り合いと区別する。README §12 の M3）。
- **socket（O の決め。§13.2）:** この state dir から決まる socket だけを使う: `state.(*Dir).BoundSocketPath`（`hub.sock` か、名前がこの state dir の D75 の名前である記録のパス。§3.1）【読: `internal/state/socket.go` の `SocketPath`、`fallbackSocketName`】。記録のパスの名前が違う、確かめに通らない → 「分からない」で、何も送らない。
- **health:** relay と同じ上限で読み、redirect に従わない【読: `internal/relay/start.go` の `checkHealth`】。答えを使う前に、本文の形、`key`（state dir の key と同じ）、`pid`（2 以上）、`upstream.kind` を確かめる。違えば「分からない」にし、何もしない。503 は `status` で分ける: `stopping` は止まる途中、`upstream_exited` は「upstream が終わり、hub が終わる途中」（このコマンドが止めたのではない）【読: `server.go` の `Health`、`serveHealth`】。ほかの `status` は「分からない」。`status` や `name` など health の文字列は、決まった値のときだけそのまま出し、ほかは出さない（§10.2）。
- どのコマンドも `hub.lock`、state dir、記録を作らず、消さない。表示する値は §10.2 の決まりで逃がす。
- **実装での決め（PR #79）:**
  - health の確かめは、本文を指し示しの欄で decode し、`status`、`pid`、`key`、`upstream.kind` があって型が合うこと、`activity` があるなら形が正しいこと（`last_request` が空か RFC 3339、`in_flight` が 0 以上）。M2 の hub の答えも通る。pid は 2 から `math.MaxInt32` まで（外れれば「分からない」）。
  - 答えは3つに分ける: 使える、使えない（1バイトでも受けた後に失敗した。`unknown`）、答えがない（1バイトも受けない。`busy`）。
  - pid の確かめは signal 0: nil か `EPERM` なら「ある」、`ESRCH` なら「ない」、ほかは「分からない」。
  - 選ぶ範囲に入るかもしれないが、誰のものか分からない state dir（使えない state dir と、`meta.json` を使えない state dir で、今の config の key でないもの）は、選ばずに、key とパスを添えた知らせの行だけを出す（`... it cannot be told whose it is`。何もしない。終了コードは変えない）。選んだ state dir に記録がなければ `(no record)`、`meta.json` を使えなければ `(its meta.json cannot be used: <分類>)` の注（`stop` では、今の定義の key の、既にある state dir だけに付く）。
  - `<name>.toml` がないのは「定義がない」。あって読めない（フォルダを含む）のは、問題の行。

### 7.2 `ps`

- 入力: 引数なし。repo を決めない（`git` を実行しない）。Docker に問い合わせない。
- 出力（stdout。1行に1つの state dir）: `KEY`、`REPO`、`SERVER`、`STATE`、`STARTED`、`LAST REQUEST`、`UPSTREAM`、`LOG`。
  - `STATE`: `running`（lock が持たれ、health が 200 と `ok`）、`stopping`（health が 503 の `stopping` か `upstream_exited`）、`busy`（lock が持たれ、health が答えない。起動か停止の途中。§4.5）、`left`（lock が空くか見えず、記録に none でない upstream か `leftovers` の項目がある）、`stopped`（lock が空くか見えず、upstream の手がかりがない。下の `.rejected` などだけで出る行）、`unknown`（§7.1 の「分からない」）。
  - **出すかどうかは、記録と誤りを読んだ後に決める。** 出さないのは、lock が空くか見えず、`meta.json` の upstream が none か記録がなく、`leftovers` の項目がなく、`dropped` が 0 で、`.rejected` がなく、読めない記録も誤りもない state dir だけ（O-3 の O2）。`.rejected`、読めない記録、0 でない `dropped` は、生死の分け方と別に、どの行でも出す。
  - **記録と health の hub を混ぜない:** `meta.json` の `hub_pid` と health の `pid` が違えば（入れ違いの起動、記録を書かない `--lock-fd` だけの hub が古い `meta.json` を残した場合）、`STARTED` と `UPSTREAM` は `?` にし、記録は「別の hub（pid <pid>）の記録」として字下げして出す【読: `internal/hub/run.go` の `Health.PID`】。
  - `REPO`、`SERVER`、`STARTED` は `meta.json` から（記録がなければ `?`。`SERVER` は health の `name` があればそれ）。`LAST REQUEST` は health の `activity.last_request`（欄がない古い hub は `?`、空は `-`）。`UPSTREAM` は記録から（`exec pid=<pid>`、`docker <name>`、`-`）。`LOG` は `hub.log` の大きさ（`Lstat` だけ。U3）。
  - 残り（§5.4）を、state dir の行の下に字下げして出す。`dropped` と `.rejected` もここに出す。
- `ps` は signal を送らず（存在の確かめの signal 0 を除く）、何も消さない。
- **実装での決め（PR #79）:**
  - **`SERVER` は記録（`meta.json` の `name`）だけから出し、記録がなければ `?`。health の `name` は表示しない**（オーケストレーターの決め。上の「`SERVER` は health の `name` があればそれ」と違う。health の文字列は hub が決められるバイト列なので、§10.2 の決まりを取った）。`REPO` は記録の `root` を引用符つきで出す。
  - 記録の `hub_pid` と health の `pid` の食い違いは、upstream が none であることや lock の変化より先に知らせる。
  - lock が2回の見方の間に「ない」と「空き」の間で変わったとき、持たれていたものが空いたときは `unknown`（どちらも終了コード 2）。
  - `LAST REQUEST` は、確かめた答えが「要求がない」と言ったときだけ `-`。ほかの答えのない場合（聞いていない、答えない、古い hub）は `?`。`LOG` の大きさは `12B`、`1.5KiB` の形で、ファイルがなければ `-`。時刻は UTC の RFC 3339。
  - 503 の `stopping` と `upstream_exited` は、どちらも `stopping` と出す。stdout か stderr に書けなければ 2（前提の誤りの 1 は、出力に失敗しても 1 のまま）。

### 7.3 `stop`

- 入力: `stop`（今いる repo の全部の hub）、`stop <name>`、`--root <dir>`、`--all`（state home の全部）。
- **手順（state dir ごと。複数は並べて行う）:**
  1. `ProbeLock`。ない、空き → 「動いていない（lock を持つ者が見えない）」。不正、エラー → 「分からない」。
  2. 持たれていれば health を聞く（§7.1 の確かめを通った答えだけを使う）。health は相手を選ばない。使うのは、送るかを決めることと、表示と、Y4 の待ちだけ。
     - `ok` で答えた → 3 へ。
     - 503 の `stopping` か `upstream_exited` → 送らない。その 503 を確かめた時から、別の1つの期限（`StopBudget(kind)` + 10 秒）で、その 503 の `pid` の存在を見る（§2.2 の確かめ方）。なくなれば「pid <pid> の hub は終わった」で、5 へ（残りの記録を読む）。503 を返した hub は lock を持つとは限らない（前景の hub も答えうる）ので、lock の空きを根拠にしない。時間切れは 4 と同じ。
     - 確かめに通らない（別の key、形が違う）→ 「分からない」。何もしない。
     - 答えない（起動か停止の途中）→ 〔Y4 = (a)〕: その state dir の key が今の config の key と同じなら、relay と同じ予算（`hub.StartBudget(cfg)` + 5 秒。既定で exec 131 秒、docker 140 秒。`ready_timeout` が上限の 5 分なら 401/410 秒【読: `internal/config/validate.go`、`internal/cli/relay.go`】）まで、200ms ごとに lock と health を見ながら待つ（待つことを stderr に1行出す）。この待ちの間に `ok` の答えがあれば、2 の初めに戻って 3 で送る（相手は、POST を受けた hub）。確かめた 503（`stopping` か `upstream_exited`）を得たら、待ちを終え、すぐ上の 503 の枝に移る（lock の空きで「終わった」と言わない）。lock が空けば「起動か停止の途中で終わった」。時間切れなら「起動の途中か、答えない」。key が今の config のものでない（古い key、`--all`）なら、待たずに「起動か停止の途中。止めていない」。
  3. **送る（1回だけ。O の決め。§13.2）:** `POST /_relay/stop`（本文はその key）を、§7.1 の socket に、redirect に従わず、答えの本文の上限つきで送る。この時点から、**もう一度 POST しない**（2 に戻らない）。**止める相手は、POST を受けた時点でこの state dir の socket を持っている hub で、その pid は 202 の答えの pid**（O の決め。§13.2）。
     - 202 で、本文の形と `pid`（2 以上）を確かめられた → 4 へ。2 の health の pid と違っても誤りにせず、1行で知らせる: 「前に見た hub（pid <pid>）は入れ替わり、いまの hub（pid <pid>）を止めた」。
     - 404 → 「止められない: この socket では、止まれの要求を受け付けない（古い hub、結びつけのない hub、socket が合わない hub。直前の health で見た pid <pid>）」。409 → 「確かめられない（答えた hub が、この state dir の key のものでない）」。404 と 409 の答えに pid はない【読: `server.go` の `refuse`】ので、pid を出すときは「直前の health で見た pid」と書く。kill の手順は出さない（O-3 の C5）。
     - 答えが届かない、切れた、形が違う → 「停止の要求の結果は分からない」で、4 の見方だけを行い、結果がどうでも 2 で終える。
  4. **見るだけ（送らない）:** 200ms ごとに `ProbeLock` と health を見る。lock が空けば「止まった（pid <202 の pid>）」（202 を返すのは lock を持つ結びつけた hub だけなので、lock が空くのは、その hub が終わった後。§6.1）。health が 202 の pid と別の pid を答えたときは、答えた hub が lock を持つとは言えない（手で起動した hub が同じ socket で答えうる）ので、202 の pid の存在を見る（§2.2 の確かめ方）: なければ「止めた hub（pid <pid>）は終わった。別の hub（pid <pid>）が答えている」、あれば見回りを続ける（使い回された pid なら、時間切れまで「確かめられなかった」になる）。別の hub は止めない。時間切れなら「pid <pid> の hub が終わったことを確かめられなかった」と、最後に見たもの（lock が持たれていた、health の pid か、答えなかった）を出す。強制しない（O-3 の S4）。
  5. **終わりの読み:** 4 で止まったと分かったとき（と、2 の 503 の枝で pid がなくなったとき、1 の「動いていない」）は、§5.4 の順で記録をもう一度読み、残りがあればその行を添える（hub が 4 で終わっても lock は空く）。終了コードは 0 のまま（§7.6）。
- **期限は1つ（O の決め）:** POST を送る時から、期限は1つ: `StopBudget(kind)` + 10 秒（kind は health の `upstream.kind`。exec 38 秒、docker 58 秒）。答えの読みと 4 の見回りを、この中で行い、やり直しで延びない（3 からは戻らない）。POST の前の 2 の待ち（Y4）と、2 の 503 の枝は、それぞれ別の1つの期限で、2 に戻っても延びない（作者の読み。§14 の A18）。
- pid が使い回されて、別の hub が同じ pid を持つと、「終わったことを確かめられなかった」と言いうる。誤るのはその向きだけで、何もしない。
- +10 秒: hub の待ちの予算（D37）は、止め始めてから終わるまでで、要求の往復、見回りの遅れ、プロセスが終わってから lock が空くまでを含まない。その余裕（このメモの決め。測っていない。§14）。期限のない待ち（§6.3）があるので、上限ではなく、見るのをやめる時。
- `stop` は記録を書き換えず、残りを消さない（O-3 の C5）。出力は stderr に state dir ごとに1行（固定の形。値は §10.2 で逃がす）。
- `stop` の後も、host の relay は次の要求で hub を起動し直す（D64）。`stop` は、いまの token を捨てるためのもので、次の利用を止めない。
- **実装での決め（PR #80）:**
  - 期限は、待つ段ごと（Y4 の待ち、503 の見回り、送ってから後）に、段の入口で1回だけ作る。pause と health の要求は、その段の残りの時間で切る。期限の時かその後に見たものからは、送信にも「止まった」「終わった」にも進まず、その段は期限で終わる。Y4 の期限は、送る直前まで引き継ぎ、socket を見つけた後にもう一度確かめる。
  - 期限の値: 送った時から `StopBudget(kind)` + 10 秒（既定で exec 38 秒、docker 58 秒）。Y4 の待ちは `StartBudget(cfg)` + 5 秒で、待つ行に `waiting up to 2m11s for it to answer`（既定の exec。docker は `2m20s`）の形で出す。
  - 答えの `X-Relay-Error` は `Header.Values` で読む。202 はその欄がない（空の値もあるに数える）ときだけ。404 と 409 は、値がちょうど1つで、その code と合うときだけ。
  - 行は stderr に `mcp-repo-relay: stop: key <key> (server <name>): ` で始まる（名前が分からなければ `key <key>: `）。今の定義の key の、既にある state dir に記録がなければ、ラベルの後に `(no record)`（`meta.json` を使えなければ `(its meta.json cannot be used: <分類>)`）。Y4 の待つ行はすぐに出し、ほかは state dir ごとにまとめて出す。全体の行（定義の問題、誰のものか分からない dir、対象がない）は、key の接頭辞なしで `mcp-repo-relay: stop: ` の後に続く。
  - 「動いていない」は、state dir がない（`(the state directory "<path>" does not exist)`、終わりの読みをしない）、`hub.lock` のファイルがない（`(the file hub.lock was not seen)`）、lock が空いている、で文が分かれる。
  - 対象が1つもなければ、`no state directory of the selection was found; nothing was sent` の1行。終了コードは、定義の問題があれば 2、なければ 0。
  - 送るのは、keep-alive なし、redirect に従わない、`Expect` なしの、新しい transport で。
  - 分かっている限り（PR #80 の本文）: 202 の奇妙な形は Go の decoder の読みに従う。SIGINT は ctx の取り消しにならない（受けた要求の効き目は残る）。重なりと入れ替わりのテストは偽の hub で行った。結果が分からないときは、lock と、lock が空いていなければ health を見る（もう一度 POST はしない）。lock が空いても「止まった」とは言わず、結果がどうでも 2。HTTP は、段の入口で残っていた時間で切る。

### 7.4 `logs`

- 入力: `logs <name> [--root <dir>] [-f]`（`--raw` が増える。〔Y8 = (b)〕）。
- **相手（O の Y7。§13.2）:** 今の config の key の state dir に `hub.log` があれば、それ。なければ、記録の `root` と `name` が合うもののうち、`started` が新しいもの（同じなら key の順）。選んだ key と、ほかの候補の key を、stderr に1行ずつ出す。フラグは足さない。
- 読み: `state.OpenPrivate`。`-f` は、開いた fd から、200ms ごとに増えた分を書く（M3 は回転しないので、開き直さない）。SIGINT、SIGTERM で終わる。
- **既定で出すもの 〔Y8 = (b)〕:** hub が自分で書いた行だけ。slog の text の行（`time=` で始まる）のうち、msg が `upstream output` の行を除き、msg が `reading a secret failed` の行からは `detail` の欄を落とす【読: `internal/hub/run.go` の `msgUpstreamOutput`、`msgSecretFailed` の行の `detail`】。`mcp-repo-relay: ` で始まる行は残す。ほかの形のない行（runtime の出力など）と、欄を読めない行は除く。欄は、引用された値も含めて1行を全部読んでから分ける。`-f` は、終わりの改行のない行を、分けられるまで持つ。`--raw` で全部。この絞り込みは、出る量を減らすもので、出したものに secret がないことは保証しない（§10.2）。
- **実装での決め（PR #79）:**
  - 既定で通すのは、`msg` の欄がちょうど1つの slog の行（引用のない値の読み方は token の決まりに従い、どちらとも読める行は全体を落とす）と、`mcp-repo-relay: ` で始まる行。1 MiB（`maxLogLine`）を超える行は、終わりまで落とす。
  - 選んだ log は stderr に `mcp-repo-relay: logs: the log of the hub of key <key>: "<state dir>/hub.log"`、ほかの候補は `mcp-repo-relay: logs: another hub of the server has key <key>: "<state dir>"` の1行ずつ（パスは、選んだものは `hub.log`、ほかは state dir。どちらにも §7.1 の記録の注が付きうる）。log が1つも選ばれないときは、選んだ範囲の state dir を1つずつ（key、パス、`(no record)` か `(not created yet)`）出してから、`mcp-repo-relay: logs: no log of the server "<name>" was found` で 2。
  - `-f` は、開いた fd から 200ms ごとに読む。stdout が読まれなくても、SIGINT と SIGTERM で終わる。

### 7.5 `doctor`

- 入力: `doctor`（今いる repo の `.config/mcp-repo-relay/` の全部の server）、`doctor <name>`。起動試験はしない（U4。M4）。
- **副作用:** `git rev-parse`（`gitTimeout`、10 秒）、docker の server の `docker image inspect <image>`（pull しない）と、key ごとに1回の `docker ps -a --filter label=...`（§5.4）、exec の server があれば持ち主の確認の自己試験（`upstream.CheckOwnerSupport`。`127.0.0.1` に listener を3つ開いて閉じる）。Docker のコマンドには、それぞれ 10 秒の上限（`upstream.DockerCommandTimeout`）。hub、upstream、コンテナ、`op` を起動せず、secret を解決せず、記録にある相手に signal を送らない。時間切れの `git` と `docker` の子を、それぞれの helper が止める（`RepoRoot` は自分の子を、docker の helper は自分のコマンドの group を）のは、U4 に反しない（O の言い方。§2.1）【読: `internal/state/state.go` の `RepoRoot`、`internal/upstream/docker.go` の時間切れの扱い】。
- **自己試験の間は、子を並べて起動しない**【読: `internal/upstream/upstream.go` の `CheckOwnerSupport` のコメント。fork した直後の子は、exec するまで fd の写しを持ち、閉じた listener が開いたままに見える】。先に終わった `git rev-parse` はよい（exec の後に終わり、何も持たない）。自己試験は、Docker のコマンドと並べず、前か後に1回行う。
- 確かめること（1つにつき1行。結果は `ok`、`warn`、`error`）:
  1. `git`、`docker` が補った PATH で見つかるか。`op` は、`op://` の参照を使う server があるときだけ（見つからなければ `error`）。
  2. config: 読めるか、構文と値（`config.Error` の行）、server 名が使えるか、`.config/mcp-repo-relay/` の予約名の `.toml`（`warn`。M2-21）。
  3. exec: `command` が見つかるか、持ち主の確認が働くか。docker: image があるか。
  4. state home と state dir の持ち主と mode（作らずに）。`hub.sock` が上限に収まるか、収まらなければ代わりの置き場所（D72、D75）を作らずに確かめ、使えなければ `error`。記録の `socket-path` の確かめ。
  5. 記録: §5.4 の残り（`warn`）、`.rejected` と読めない記録（`warn`）、`hub.log` の大きさ（U3）。
- 出力: stdout。§10.2 の決まり。何も消さない。
- **実装での決め（PR #79）:**
  - 行の形は `ok   `、`warn `、`error` の5文字の後に空白と文。
  - 4 の代わりの置き場所は、`hub.sock` が収まらない state dir なら、まだない dir と使えない dir も含めて、どれもパスで `CheckFallbackSocket`（§3.1）で確かめる（オーケストレーターの決め）。使えなければ `error`。収まる dir は `fits` の1行だけ（state dir そのものが使えなければ、その誤りの行だけで、`fits` の行は出さない）。
  - Docker に問い合わせる key は、今の定義の kind か、記録（`meta.json`、`leftovers` の項目）のどれかの kind が docker のもの（state dir がない、upstream が none、記録にコンテナがない場合も）。`docker` が見つからなければ、その key に `the containers of the key cannot be asked for: docker is not in PATH`（`warn`）。
  - 「記録のコンテナ」の行は `... it is the recorded container, on the current Docker; to check it and remove it, see the README (section "Security"), on the Docker that the hub used`（2026-12-24 に、英語の README の節の名前に変えた。前は `(section 7, the row on upstreams left behind)`）。ほかは `the current Docker daemon does not show the container (another daemon may have it)`、`it cannot be told whether the container exists (...)`、`the container "<name>" is not in the records (...)`。
  - state home は、確かめの前に置いて並べる。置けない、使えないときは stderr だけに出して 1（§7.6 の「state home が使えない」）。repo root が分からないときも 1。
  - exec の `command` が見つからない行は、値を出さない（`upstream.command was not found in PATH, or is not an executable file`）。
  - stdout か stderr に書けなければ 2（ただし、前提の誤りの 1 は、出力に失敗しても 1 のまま）。
  - 分かっている限り: `access(2)` は実 UID で見る。`CheckFallbackSocket` は記録 `socket-path` を書けるかを言わない。health の欄の名前は大文字小文字を区別せずに一致し、重なった欄も受ける（Go の `encoding/json`。形を偽る同じ UID の hub への備えは足さない。D33）。

### 7.6 終了コード（O の Y6。§13.2）

| コード | 意味 |
|---|---|
| 0 | 頼まれたことが済んだ。残りは行で知らせる（`stop`: 止まった、動いていなかった、待つ間に終わった、止めた hub が終わり（pid がない）別の hub が答えている。`doctor`: `error` がない。`ps`、`logs`: 出せた） |
| 1 | 何かをする前の誤り（引数、repo root が分からない、state home が使えない）。何もしていない |
| 2 | 済まなかった（`stop`: 終わったことを確かめられなかった、停止の要求の結果が分からない、起動の途中、確かめられない、止まれの口のない hub。`doctor`: `error` が1つ以上。`logs`: 対象がない、開けない。今の config が読めなかった。`ps`: `unknown` の行がある） |

- 対象が複数なら、2 > 0 で強いほうを返す。`doctor` の config の誤りは、1 でなく `error` の行（2）。
- `ps` の `unknown` と、読めない config を 2 にしたのは、このメモの決め（§14）。
- **実装での決め（PR #79、#80）:** 明示の空の名前（`stop ""` など）と `ps gh --help` は 1（§3.5 の注）。`ps`、`doctor`、`stop` は、stdout か stderr に書けなければ 2（`ps` と `doctor` の前提の誤りの 1 は、1 のまま）。`logs` は、診断の stderr に書けないことだけでは 2 にしない（log を写せなかったときは 2）。`logs` は、古い log を出せても、今の定義の問題か、候補の問題があれば 2。`stop` の対象が1つもないときは、定義の問題がなければ 0、あれば 2（§7.3 の注）。`stop` の「待つ間に lock が放された」も 0。

### 7.7 消すもの

- M3 のどのコマンドも、`hub.lock`、state dir、記録を消さない。README §12 の M3 の「state dir ごと消すのは lock が取れたときだけ」は、消すコマンドを作るときの条件として残す（§15.3）。
- `respawns`: いまの案内（relay の stderr の「数え直すには消す」）のまま。

## 8. PATH の補完（O-3 の H1。D20）

### 8.1 形

- `procenv.CompletePath(env, dirs)`（§3.4）は要素を足すだけで、除かない（除くのは `CleanPath`。D29）。
- **適用する場所:** cli の入口で、自分が使い、子に渡す環境を1回組み立てる。relay（`relayMain` の環境）、hub（`RunOptions.Env`）、運用コマンド。自分のプロセスの環境（`os.Setenv`）は書き換えない。いまのコードは、解決も子への受け渡しも明示の環境で行う（D29）ので、組み立てた環境が、自分の PATH を補ったのと同じ働きをする【読: README D20、D29】。
- relay は補った環境を hub に渡すので、hub の補完は何も足さない。hub は、足したフォルダをログに1行出す。

### 8.2 帰結

- relay の `git` の解決も補った PATH になる（M2-7）。末尾に足すので、狭い PATH に `/usr/bin/git` があれば、そちらが先（D20 の引き換えのまま）。
- `PATH=`（空）や PATH がない環境: hub と relay 自身の解決は、もとから空と相対の要素を使わない【読: `internal/procenv/procenv.go` の `LookPath`】。補完の後は、子に渡す PATH が空でなくなる。exec の `[inject.env]` の `PATH`（D38）には補完を当てない。
- **実装での決め（PR #73）:** 足すフォルダがないとき（テストの `completeDirs` が空のときを含む）は、ない PATH はないまま（§3.4 の注）。hub は、実際に足したときだけ `level=INFO msg="added directories at the end of PATH"` の行を出し、欄は `added=`。relay は行を出さない。relay が起動した hub は、relay が補った環境を受けるので、ふつうは何も足さず、この行もない。この行は、`--state-dir` の結びつけより前に出ることがある。`internal/cli` の `TestMain` は、どの役でも最初に `completeDirs` を空にし、補完のテストは専用の子の役で行う。分かっている限り: GUI から起動した host では試していない（M4）。

### 8.3 テストの差し替えの口

- 補うフォルダは `internal/cli` の unexported な変数 `completeDirs`。`internal/cli` の `TestMain` が、どの役でも最初に空にする（この Mac の `/opt/homebrew/bin` の本物の `op` に届かないため。D20）。`CompletePath` は引数だけを読むので、表のテストで確かめる。

## 9. M2 から来た見直しの候補

### 9.1 扱わないもの

| # | 候補 | 理由 |
|---|---|---|
| M2-9 | 起動の失敗のとき、読みの goroutine が持つ1行に error が返らない | 待ち行列がいっぱいになるほどの要求を、本物の host は `initialize` の答えの前に送らない（M2 の理由のまま）。M3 で起きやすくならない |
| M2-10 | 4xx の batch に別の POST の `id` が混ざる | 直すには POST をまたいで `id` を確かめる必要があり、D69 の外に出る |
| M2-11、M2-12 | 大きな config の引き渡しの途中、入口が戻った後の signal | M2 でも未割り当て。M3 で起きやすくならない |
| M2-13 | host が stdout を読まない間の signal で `DELETE` が送られない | 要るのは session を持つ upstream だけで、github-mcp-server は stateless。その側も、hub の idle の終了で upstream ごと止まる |
| M2-15 | 記録が1行多い、D8、host の起動し直しを数えない | M2 の分かっている限りのまま |
| M2-18 | ready の直後に終わった hub が起動の失敗に扱われる | 安全な側。idle での終了は ready の後 `idle_timeout` まで起きない（§4.2 の基準） |
| M2-19 | dial の確認と upstream の自分の終了が重なる | オーケストレーターの判断（2026-12-06）のまま。idle との重なりは §4.4 で決めた |

### 9.2 state dir の中のファイルの読み方（M2-16）

- `state.OpenPrivate`（§3.1）を、state dir の中のファイルを読む全部の所で使う: `internal/state` の `readSmallFile`（`start-failed`、`respawns`、`socket-path`）、`internal/relay/start.go` の `hubLogLines`、`internal/relay/relay.go` の `stoppedNotVerified`、M3 の `ReadMeta`、`ReadLeftovers`、`logs`【読: `internal/state/state.go`、`internal/relay`】。足す確かめは、link をたどらない、自分のもの、group と other のビットが 0、を開いた fd で。
- `hub.log` を追記で開く側（relay の `spawn`）は変えない（M2-16 は読み取りの項目。骨子にない。§15.1）。

### 9.3 `respawns` のパスの関数（M2-17）

- `(*state.Dir).RespawnsPath()` を足し、`internal/relay/relay.go` の `respawnsName` と `internal/state/respawns.go` の定数の2重を1つにする。

## 10. secret と安全

### 10.1 他人のものに触らない

- O-1 が土台（§2.2）。`ps`、`stop`、`logs`、`doctor` は、記録にある相手に、存在を確かめる signal 0 のほかの signal を送らず、何も消さない。`stop` が hub に止まってもらうのは `/_relay/stop` だけ（U2）。`doctor` の Docker のコマンドは `docker ps` と `docker image inspect` だけ。
- 記録は、§3.1 の形の決まりを通ったものだけを使う。断ったものは使わず、ファイルも残す（Y10 では名前を変えて残す）。

### 10.2 出してよいもの、いけないもの

- いまの決まりは変えない: hub は、upstream が決められる HTTP のバイト列とそれを引用するエラーの文言を、自分が書くものに出さない（D34）。upstream の子の stdout と stderr は別の扱いで、解決した secret を伏せてから `hub.log` に入る（D34 の後半）。relay が作る JSON-RPC の error は D71。
- 運用コマンドが自分で書くもの（表、行、error）は、relay と同じ形の決まりに従う: `[inject.*]` の値、`args`、`env:` の名前、hub か upstream が決められるバイト列（health の文字列のうち決まった値でないもの、`docker` の生の出力、`.rejected` の中身）、外の package の error の文言を出さない（固定の分類と型の名前だけ）。`logs` だけは `hub.log` の行そのものを出すもので、既定と `--raw` の決まりは §7.4（〔Y8 = (b)〕）。
- **表示する欄の形:** パス、server 名、記録の値、`config.Error` の行（キーの名前を含みうる）は、1行の固定の形の中に置き、制御文字と改行を逃がす（Go の `%q` の形）。`%q` は行の形を守るだけで、値を隠さない。出してよい値を選ぶのは、上の決まり。キーの名前と image 名は出してよい（README §7）。
- `docker ps` の出力は、§3.1 の形に合う名前と ID だけを使い、出力そのものは出さない（合わない行は数だけ）。
- **`hub.log` は、secret が出ないことを保証しない:** upstream の出力を伏せる仕組みは、解決した secret と同じバイト列だけを伏せ、8 バイトより短い値は伏せない【読: `internal/secret/redactor.go`】。形を変えた値、config に直に書いた token、Go の runtime の出力、`op` の診断（`reading a secret failed` の行の `detail` の欄）も入りうる。`logs` が既定で何を出すかは Y8（〔Y8 = (b)〕。§7.4）。
- `doctor` が出す値は、見つけた実行ファイルのパス、config のパス、server 名、image 名、キーの名前と、§5.4 と §7.5 が出すもの（決まった状態の語、数、pid、記録のコンテナ名、`hub.log` の大きさ）。

## 11. テスト

### 11.1 完了条件のテスト（P9）

`internal/cli` のプロセスのテスト（M2 と同じく、テスト用バイナリの役で relay と hub を動かす）。exec（`fakeupstream`）と docker（`fakedocker`）の両方で行う。合否は出来事（ファイルが現れる、lock が空く、観測の口の値）で決め、実時間は失敗の上限にだけ使う。

- **hub の終わりの観測:** relay は、ready の後の hub の終了コードを外に出さない【読: `internal/relay/start.go`】。そこで、`internal/cli` の `TestMain` の hub の役が、`runHub` の戻り値を、テストが渡したフォルダ（環境変数で指す。`t.TempDir()` の下）に `<pid>.exit` として書いてから終わる（テストの役だけの口）。このファイルはプロセスが終わる前に書かれるので、「終わった」は `<pid>.exit` と lock が空いたことの両方で決める。
- **時計の関門（Codex の D1）:** `TestMain` の hub の役は、`RunOptions.Clock` と `IdleTick` を、テストが置く関門のファイルで動くものに替える（`internal/cli` の unexported な変数で渡す。テストの役だけ）。関門は hub の子ごとに別（pid ごとのフォルダ）。答えを受けた時点では、hub がまだ flight を外していないことがある（応答を書き切った後に `forward` の後始末が走る【読: `internal/hub/server.go` の `forward`】）。そこでテストは、最後の要求の答えを受けた後、health の `activity.in_flight` が 0 になるのを待ってから、時計を `idle_timeout` 進め、tick を1回送る。実時間の idle に頼らないので、最初の要求の前に終わることも、起動し直しの上限に当たることもない。
- **upstream の生死の観測（hub ごと）:** `fakeupstream` の `-hold-lock DIR` は、`DIR/<自分の pid>.lock` に flock を持ち続け、`DIR/stop` が現れたら終わる（§11.4）。テストは、`meta.json` の pid から、その hub の upstream のファイルを選んで `LOCK_NB` で見る（取れれば終わった）。古い upstream と新しい upstream が同じ lock を取り合わない。偽の Docker は、コンテナの生死を自分の state で出す（§11.4）。
- **T-idle（R13）:** relay の役に `initialize` と `ping` を送り、`meta.json` から running の upstream の pid を控え、その upstream の観測が「動いている」ことを確かめる。上の手順で関門を進める。観測: その hub の `<pid>.exit` が 0（Y1）と lock が空いたこと、`hub.log` に §4.6 の行、`meta.json` の upstream が none、控えた upstream の観測が「終わった」、socket がない。それを見てから、同じ relay にもう一度 `ping` を送って答えが返ること（起動し直し）を確かめる。新しい relay の `ping` は使い回しを確かめるだけで、起動を確かめるなら、hub のいない別の場合として行う。
- **T-kill9（R14）:** relay の役で hub を起動し、`meta.json` から hub と upstream の pid を読む。lock が持たれていることを確かめてから、hub の pid に SIGKILL。upstream の観測が「動いている」ことを確かめ、relay にもう一度 `ping` を送って答えが返る。新しい hub の `leftovers` に前の upstream が入り、`hub.log` に §5.4 の固定の行（数だけ）があり、`ps` と `doctor` が中身を出す。**残ったものに何もしない:** docker は、偽の Docker の `Calls` に、残ったコンテナへの `rm`、`stop`、`kill` がないこと。exec は、観測が「動いている」のままであることだけを言う（signal を送らなかったことの証拠にはしない）。後始末は、テストが `DIR/stop` を置く（pid に signal を送らない）。docker は、偽の Docker の `rm -f` で消す。
- **関係のないもの:** 別の state home の同じ key の記録とコンテナ、前景の hub を並べて置き、どの経路でも残ることを確かめる。
- **実装での決め（オーケストレーターの決め。P9 の前）:** T-kill9 の kill -9 は、テストが hub の pid に signal を送る形ではなく、テストの hub の役が、テストの置く合図のファイルを見て、自分に SIGKILL を送る形で行う。
- **実装での決め（PR #82）:**
  - テストは `internal/cli/acceptance_test.go` の `TestAcceptIdle`（T-idle）、`TestAcceptKill9`（T-kill9）、`TestAcceptStop`（relay が起動した hub の `stop`。代わりの置き場所の socket で）。どれも exec と docker（偽の `docker`）の両方。
  - kill -9 は、上の決めのとおり、hub の役が `<dir>/<hubpid>.kill9`（`dir` は環境変数 `CLI_TEST_HUB_KILL9_DIR`。テストの役だけが読み、製品のコードは読まない）ができたのを見て、自分に SIGKILL を送る（`internal/cli/hub_self_kill_test.go`）。hub は relay の子で、テストは、ファイルや health から読んだ pid に signal を送らない。テストがファイルを置くのは、lock が持たれ、health の pid が `meta.json` の `hub_pid` と同じことを確かめた後。
  - T-kill9 は、`ps` と `doctor` の stdout の全体を、決まった文面（値を埋めたもの）と比べ、stderr が空で終了コード 0 であることを見る。
  - 受け入れのテストが運用コマンド（`ps`、`doctor`、`stop`）に渡す PATH は、テストのフォルダだけ（偽の `git`、op のモック、docker では偽の `docker`、空のフォルダ）。CI のランナーの `/usr/bin/docker` を `doctor` が名前で見つけ、`doctor` の出力の全体の比べでテストが落ちたため（`doctor` は見つけただけで実行していない。製品の誤りではない）。
  - 分かっている限り（PR #82 の本文）: 1回の tick で時計を `idle_timeout` だけ進めるので、閾値の直前に生きていることは、`internal/hub` の時計のテストに任せる。docker の「CLI の pid がある」は、偽の `docker` の CLI が hub の後も生き続ける形を写したもので、本物の CLI は M4 で手で確かめる。共有のテストの部品が、失敗の道で signal を送りうる（M3 の後の候補）。

### 11.2 単体のテスト（時間に頼らない形）

- P2 `internal/state`: 記録の形（link（先がある、ない）、FIFO、group か other のビットが立つ mode（書きのビットを含む）、他人のもの、壊れた JSON、版 2、key の食い違い、上限を超える大きさ、書くときに断る形）。どれも使わず、ファイルを残す。`leftovers` の項目の形（`name` がない、pid のある pending、0 の `started`、負の `dropped`）と、`meta.json` なしで読めること。`CarryOver` の重なりの除外、上限と `dropped`。`SetAside` の置き換えと、行き先が link かフォルダのときに何も変えずに失敗すること。`BoundSocketPath` が名前の違う記録のパスを断ること。`ProbeLock` の5つの結果と、ファイルを作らないこと。`List` の誤りの行が key とパスを持つこと。
- P3 `internal/hub`: `Clock` と `IdleTick` を替えて、`claimIdle` の直前と直後の要求、`last` が終わった時刻で動くこと、要求のない hub が最初の tick で終わらないこと、ready の前の要求が数えられること、health の `activity` の JSON（欄があり、要求がなければ空）。〔Y3 = (c)〕 なので、壁時計と monotonic を別々に進め、戻す。
- P4 `internal/upstream`: `OnSpawn` が ready の前に呼ばれること、error で子が止まり、確かめられなければ `ErrLeftBehind` を包むこと。
- P10: `/_relay/stop` のメソッド、大きさ、壊れた本文、key の食い違い、本文のある断りの `Connection: close`、答えとログに要求のバイト列が出ないこと、結びつけのない hub の 404、`RequestStop` が1回だけ呼ばれること、前の要求の受け付け・`draining`・確認の失敗・upstream の終了が立った後の要求が `RequestStop` を呼ばずに 202 になること（`Run` が `draining` を立てる前の2つ目の要求と、確認の失敗の後も health が `ok` の間を含む）、受け付けの後に `claimIdle` が true を返さないこと、signal が先のときの要求と、要求が先のときの signal が何もしないこと、202 の後も後始末の失敗が 4 になること。
- P7b: `internal/ops` の時計と見回りの間隔を替える。

### 11.3 入れ違いと観測のテスト

関門（channel かファイル）で順番を決める。どの場合も、関係のないものが残ることを確かめる。

- 確認の失敗と idle（P3）: idle に決めた後、`Stop` の前に exec の upstream が latch する（口 (iii) と終了コード 3 が勝つ）。`done` が開いていて持ち主の失敗が記録されていない時に `Stop` が来た場合、その後の dial の失敗は latch されず、idle の 0 のまま。後始末を確かめられなければ 4。
- none に戻す3つの場合と、戻さない場合（kill -9、`ErrLeftBehind`）。起動の失敗の後の次の起動で、`leftovers` が増えないこと（P5a）。
- 記録の失敗と取り消し（P5a）: `StageRecord` の失敗と取り消しを同時に起こし、後始末が済めば 2、確かめられなければ 4。pending の失敗は、取り消しと重なっても 1。
- pending のままの exec: pending を書いた後、`OnSpawn` の前に hub を止める（関門）。P5a は、次の hub の `leftovers` の項目と WARN の行（数だけ）を確かめる。`ps` が「pid の分からない upstream があるかもしれない」と出すことは P7a が確かめる。
- 9 件目の持ち越し: 古いものが落ち、`dropped` が増え、WARN の行が数を出す（P5a）。`ps` と `doctor` が数を出す（P7a）。
- Y10: 壊れた `meta.json` か `leftovers` で、`.rejected` に名前が変わり、WARN が出て、起動が続く。2回目で前の `.rejected` が置き換わる。名前の変更に失敗すれば 1（P5a）。
- `ps` の表示（P7a）: `.rejected` だけの state dir、`dropped` だけの state dir、読めない記録、lock のない記録が、どれも行に出ること。記録の `hub_pid` と health の `pid` が違うとき、記録の欄を `?` にすること。Docker の残りに「確かめていない」と出すこと。
- `doctor`（P7a）: 偽の Docker で「記録のコンテナ」「いまの daemon には見えない」「分からない」（失敗、切れた出力、2つ出る）「記録にない」を分け、「記録のコンテナ」にだけ、コンテナ名と README の節への案内を添えること。`ps`、`doctor`、`stop`、hub の WARN のどの出力にも `rm -f` がなく、偽の Docker の `Calls` に `rm`、`stop`、`kill` がないこと。
- CLI が終わり、コンテナが生きている（偽の Docker の CLI とコンテナを分けた形。§11.4）。
- `stop`（P7b）: 偽の Docker の `Calls` が空であること（`stop` は Docker に問い合わせない）。
- 重ねた `stop`（P7b）: 2つの `stop` が同時に来る。関門で2つの 202 を両方届けた場合は、`RequestStop` は1回で、どちらも「止まった」を見る。別に、答えを失わせた場合（hub は受けて止まり、`stop` には 202 が届かない）に、関門で別の hub を起動させ、`stop` が2回目の POST を送らず、「停止の要求の結果は分からない」と 2 を返し、別の hub が動き続けること。
- 入れ替わり（P7b）: health で hub A を見た後、POST の前に関門で A を終わらせ、hub B を起動する。B が 202 を返し、`stop` は B の pid を報告し（入れ替わりの1行）、B の終わりを見ること。`busy` を待つ間に hub が `ok` になったら送ること（〔Y4 = (a)〕 の経路）。止めた後に、別の relay が新しい hub を起動する（止めた hub の pid がなければ「別の hub が答えている」と出し、止めない）。503 の `upstream_exited` に送らず、その pid がなくなってから「終わった」と言うこと（lock の空きを使わない）。503 の枝: その pid がなくなった後、残りの記録が出ること。
- 古い hub: health に `activity` がない（`ps` の `?`）、`/_relay/stop` が 404（`stop` の「止められない」と、終了コード 2）。

### 11.4 テスト用の代役に足すもの（P4 が持つ）

- `fakedocker`: **CLI とコンテナの寿命を分ける。** いまの偽物は `docker run` のプロセスがコンテナで、そのプロセスが state のファイルの lock を持つ【読: `internal/testutil/fakedocker/state.go`】。足す形: `run` は、port と state の lock を持つ別のプロセス（自分の process group）をコンテナとして作り、CLI はそれを見張るだけにする。コンテナは `rm -f`、`stop`、テストの後始末でだけ消える。`ps -a --filter label=... --format ...`、`run` の label の記録、`ps` の失敗と切れた出力の口。実行したコマンドの記録は、いまの `Calls` を使う【読: `internal/testutil/fakedocker/fakedocker.go`】。
- `fakeupstream`: `-hold-lock DIR`（§11.1）。stdout と stderr が閉じても終わらないこと。
- `docs/test-doubles.md` に使い方を書く。op のモックは変えない。
- **実装での決め（PR #74）:** 足した形（CLI とコンテナの分け方、`ps -a` の口、`-hold-lock` ほか）は `docs/test-doubles.md` にある（§6 と、偽 upstream の節）。分かっている限り: 本物の Docker で、作る途中に CLI が kill されたときにコンテナが残るかは確かめていない【推】。`{{.Labels}}` の並びは決まっていないものとして扱う。

### 11.5 名前で実行する前の解決先の確かめ

- 運用コマンドと hub と relay は、補った後の PATH で `op`、`docker`、`git` を探す。テストは、テスト対象に渡す**補完の後の PATH** を、`opmock.RequireFirstInPath`、`fakedocker.RequireFirstInPath`、`fakegit.RequireFirstInPath` に渡してから実行する（CLAUDE.md、`docs/test-doubles.md` §1.1、§6、§7）。
- 補完のテスト: `completeDirs` に `t.TempDir()` の下のフォルダを入れた子の役で、(1) 補うフォルダの偽物が PATH の前の偽物より後になること、(2) PATH がない、空、重複した `PATH=`、(3) `doctor` が Docker を渡された環境で探し、`os.Environ()` を読まないこと（否定のケース: テストのプロセスの PATH にだけ別の偽物がある）。`stop` は Docker を呼ばない（§11.3）。`ps` と `stop --all` は `git` を実行しない（偽の `git` の記録で確かめる）。
- 持ち分（Codex の D4）: P1 は relay と hub の分、P7a は `ps`、`logs`、`doctor` の分、P7b は `stop` の分。

### 11.6 本物を使う確かめ（手順だけ。P8 が `docs/manual-test.md` に足す）

どれもユーザーの確認の後に、ユーザーの Mac で行う。github-mcp-server のバイナリはホストに入れない（D13）。exec は、テスト用バイナリの子とダミーの token（`github_pat_dummy` で始まる値）で行い、本物の `op` を使わない。

1. **kill -9 の後に何が残るか:** exec: 一時の repo で hub を起動し、`ps` で `running` を見て、`meta.json` の hub と子の pid を控える。hub に `kill -9`。子が残ることを、子の役の観測のファイル（§11.1 と同じ形）で見る（開始時刻の比べは使わない）。もう一度要求を送り、新しい hub の `hub.log` の WARN、`ps`、`doctor` を見る。最後に、子の役の `stop` のファイルで子を止める（pid に signal を送らない）。docker: 本物の image を動かすので、外向きの通信の止め方が M4 で決まるまで行わない（`docs/manual-test.md` の M4 の前提のまま）。決まった後: kill の後、`docker ps --filter label=mcp-repo-relay.key=<key> --format '{{.Names}}'` でコンテナが残るかを見る（名前だけ。既定の `COMMAND` の欄は config の引数を出しうる）。`docker ps` は host の CLI のプロセスを見ないので、CLI は `ps` の行の pid の「ある / ない」で見る。`doctor` の「記録のコンテナ」の行の名前を、README の節の手順（その hub が使った Docker の上で `docker rm -f <name>`）で消す。
2. **`stop` の時間（本物の Docker）:** 動いている hub に対する `stop` の、始めから結果の行までの時間を、利用者の側で測って記録する（合否の基準にしない）。58 秒（`StopBudget` + 10 秒）は POST を送る時からの期限で、コマンドの始めからの時間ではない。結果の行と終了コードを見る。起動の途中の hub を待つ時間（〔Y4 = (a)〕 で、既定で 140 秒まで。`ready_timeout` が上限なら 410 秒）は別に記録する。前提は 1 の docker と同じ（M4）。
3. **眠りと idle（macOS。〔Y3 = (c)〕）:** `idle_timeout = "2m"` で hub を起動し、Mac を 10 分ほど眠らせる。起きた後、idle の行の時刻が、起きた時刻の直後（見張りの間隔、30 秒以内）であること。時刻を手で戻す確かめは、システムの設定の変更なので行わない。
4. **GUI の host での PATH の補完:** M4（README §12 の M4）。host が起動した relay と hub で、補ったフォルダの `docker` が使われることを見る。`op://` を使う確かめは本物の `op` を呼ぶので、ユーザーの確認が要る（D18）。端末から実行した `doctor` は、host の環境を見ない。
5. **`hub.log` の量:** M4（U3）。本物の host で使った後の大きさを記録し、回転を決める材料にする。

- **P8 で手順書に入れた形（2026-12-09。`docs/manual-test.md` の §6）:** exec の 1 と 3 は #53〜#56（偽 upstream。いま行える）、docker の 1、2、4、5 は #57〜#60（M4）。オーケストレーターの決め（§15.3）。
  - 1 の kill -9 は、記録か health の pid だけを根拠にしない。専用の state home に、自分で起動した hub に限り、起動の直後に key、pid、開始時刻を控え、送る直前の2回の照らしの両方で、その控えと、`meta.json` の `hub_pid`、health（HTTP 200 で、その key）の `pid`、実行ファイル、開始時刻、fd 3 がその state dir の `hub.lock` であることを比べてから送る。最後の照らしの後にも、pid が使い回される隙間は 0 ではない。自動のテスト（P9。#82）は、テストの hub が自分に SIGKILL を送る形で、同じ場面を確かめた（§11.1 の注）。kill の直後の手がかりは `meta.json` にあり、`leftovers` は次の結びつけた hub が起動してからできる。M3 の知らせには `docker rm -f` が出ないが、hub のログには、hub 自身の後始末の `docker rm -f did not confirm ...` の WARN が出うる（D97）。
  - 3 の時間（2 分 30 秒、起きた後の 30 秒）は目安で、見張りの時刻と後始末の時間は保証されない（§4.4 の注）。idle の行は、listener を閉じた後、upstream を止めて記録を書く**前**に出る。今回の idle の行、lock の解放、`upstream.state=none` を、この順に見て、実時刻を書き留める。ログからは、どちらの時計で idle になったかは分からない。
  - 4 は、`op://` のない定義で行い、補ったフォルダにだけある `docker` が relay を通して使えることを見る。relay が起動した hub は補った環境を受けるので、`hub.log` に `added directories at the end of PATH` の行は出ない（§8.2 の注）。5 の大きさは `doctor` で読む（きれいに止まった key は `ps` に出ない）。

### 11.7 macOS

- `OpenPrivate`、`ProbeLock`、pid の存在の確かめ、idle の見張り、`/_relay/stop`、`stop` は、`scripts/test-darwin.sh` で確かめる。プロセスと signal を扱う PR は `--race` も付ける（CLAUDE.md）。socket は `t.TempDir()` の下の 0700 のフォルダ。

## 12. 実装の PR の分け方

### 12.1 PR の表

| PR | ブランチ | 触るファイル | 依存 | 波 | 完了条件 |
|---|---|---|---|---|---|
| P1 | `m3-path` | `internal/procenv`（`CompletePath`）、`internal/cli/relay.go` と `hub.go`（入口で補う）、`internal/cli/main_test.go`（`completeDirs` を空に。このファイルの持ち主は P1） | なし | 1 | 表のテスト。cli のテストの全部が、補うフォルダなしで通る。§11.5 の relay と hub の分 |
| P2 | `m3-state` | `internal/state`（§3.1 の全部。`BoundSocketPath` を含む）、`internal/relay/relay.go` と `start.go`（読む所を `OpenPrivate` に、`RespawnsPath`） | なし（〔Y9 = (a)〕。項目を外す関数は作らない） | 1 | §11.2 の state。`test-darwin.sh` の state と relay |
| P3 | `m3-hub-idle` | `internal/hub`（見張り、`claimIdle`、`last` と基準、時計、判定と優先、止め方、固定の行、health の `activity`、`Clock` と `IdleTick`） | なし（〔Y2 = (a)〕、〔Y3 = (c)〕で中身が決まる） | 1 | §11.2 の hub、§11.3 の確認の失敗と idle。`--race` |
| P4 | `m3-upstream-spawn` | `internal/upstream`（`OnSpawn`、`StageRecord`）、`internal/testutil/fakedocker` と `fakeupstream`（§11.4）、`docs/test-doubles.md` | なし | 1 | §11.2 の upstream。偽の Docker の CLI とコンテナが別に終わること。Linux と macOS。`--race` |
| P5a | `m3-hub-records` | `internal/cli/hub.go`（`--state-dir`、root と結びつけ、kind、§5.2 の書く時、Y10）、`internal/hub/run.go`（`OnUpstream`、none に戻す条件、§5.6 の取り消しとの順）、`internal/relay/start.go`（`--state-dir` を渡す）、`internal/relay/hubrole_test.go`、`internal/cli/hub_relay_test.go`、`internal/cli/main_test.go`（終了の観測の口と時計の関門） | P1（同じ `internal/cli/hub.go` と `main_test.go`）、P2、P3、P4 | 2 | 記録のテスト（lock だけ、両方、食い違い、作業フォルダから計算し直した key の食い違い）。§11.3 のうち P5a の印のもの（`ps` を使わない）。`--race` |
| P10 | `m3-hub-stop` | `internal/hub/server.go`（`/_relay/stop`）、`internal/hub/run.go`（`RequestStop` の受け渡し）、`internal/cli/hub.go`（cancel を渡す。stop の後の signal） | P3、P5a（同じ `internal/cli/hub.go` と `run.go`） | 2（P5a の後） | §11.2 の P10。`--race` |
| P7a | `m3-ops-read` | `internal/ops`（`ps`、`logs`、`doctor`、共通の選び方）、`internal/cli/cli.go` と新しいファイル（4つのコマンドの引数と振り分け。`stop` の振り分けもここ） | P5a | 3 | 表示と選び方の単体。何も消さず、lock を作らないこと。表示の逃がし。§11.3 のうち P7a の印のもの。§11.5 の分。`--race` |
| P7b | `m3-ops-stop` | `internal/ops`（`stop`）、`internal/cli` の `stop` のファイル | P7a、P10 | 3（P7a の後） | §7.3 の各結果。§11.3 の重ねた stop と入れ替わり。§11.5 の分。`--race` |
| P9 | `m3-acceptance` | `internal/cli` の新しいテストのファイル（T-idle、T-kill9） | P5a、P10、P7a、P7b | 4 | §11.1 |
| P8 | `m3-readme` | README（§16）、`docs/manual-test.md`（§11.6）、このメモ（確定の印） | P1〜P4、P5a、P10、P7a、P7b、P9 | 5 | 文書だけ |

- 10 本（前の版は 13 本）。消えた PR: P5b（起動の前後の見分けと壊す動作）、P6（回転）、P7c（`doctor --start`）、P5c（watchdog。〔Y5 = (c)〕）。新しい PR: P10（stop の口。U2）。縮んだ PR: P2（fd からの写しがない）、P4（`ProcessStart`、`BootTime`、見分けがなく、`OnSpawn` と偽物だけ）。
- **実装での決め（PR の番号。2026-12-09）:** P1 は #73、P4 は #74、P3 は #75、P2 は #76、P5a は #77、P10 は #78、P7a は #79、P7b は #80、P8 は #81、P9 は #82。P9 は、表の T-idle と T-kill9 に加えて、relay が起動した hub の `stop` のテスト（`TestAcceptStop`）を足し、テストの hub の役の自死の口（`internal/cli/hub_self_kill_test.go`）を置いた（§11.1 の注）。

### 12.2 波と並び

- 波 1 の P1〜P4 は、触るファイルが重ならない。起動の直後の口は upstream の package にしか置けない（§3.3）ので P4 に置き、hub の側のつなぎを P5a に置いた。
- P1 と P5a は `internal/cli/hub.go` と `internal/cli/main_test.go` を共有するので、P5a は P1 の後。P5a と P10 は、`internal/cli/hub.go` と `internal/hub/run.go` を共有するので、P10 は P5a の merge の後に出す（書き始めは並べてよい）。
- P5a の受け入れは `ps` を使わない（`ps` は P7a）。`ps` で見る確かめは P7a と P9 に置いた。
- コマンドの振り分けは P7a が1回で持ち、P7b は `stop` の本体と、そのファイルだけを足す。そのため P7b は P7a の後。
- 共有のテストの部品（`internal/cli/main_test.go` の役）は P1 と P5a が持ち、P7a、P7b、P9 は新しいファイルに置く。
- P8 は、自分を除く全部の後。

### 12.3 PR ごとの決まりと、任せる点

- どの PR も、§3 の宣言を変えるなら実装の前に報告する。`go test` は本物の `op` も本物の `docker` も呼ばない（CLAUDE.md）。
- P3: `claimIdle` の鍵の中の手順の細部は任せる。§4.4 の優先と §4.5 の順番は変えない。
- P4: `OnSpawn` の失敗の後の止め方は、いまの起動の失敗の後始末（D37）にそろえる。
- P5a: §5.2 の書く時と順番、§5.6 の終了コードは変えない。
- P7a: 表の欄の幅と文の細部は任せる。§10.2 は変えない。
- pid の存在の確かめ方（signal 0 か `/proc`・libproc）は、P7a が簡単なほうを選ぶ（§2.2）。

## 13. 判断点

誰が決めたかで分ける。どれも、選択肢、引き換え、決めと理由を残す。番号は、前の版の判断点（C2、S1 など）を括弧に添えた。

### 13.1 ユーザーが決めたこと（U1〜U4 は 2026-12-07、Y2〜Y9 の6件は 2026-12-08）

**U1 残った upstream（前の版の C2 と K1）**
- 選択肢: C2 (a) 何もせずに知らせる。(b) 確かめる仕組みを入れて消す（Linux の exec は pidfd で頭の子に signal、macOS の exec は知らせるだけ、docker は `--cidfile` の ID と daemon の確かめで消す）。(c) docker だけ (b)。K1 (a) 完了条件を「見分けて知らせる」に狭める。(b) 狭めない（C2 (b) が要り、それでも macOS の exec、記録の前の kill -9、前景の hub では成り立たない）。(c) docker だけ消す。
- 引き換え: (a) は片づけが利用者の手になり、完了条件が狭まる。(b) は主に使う macOS の exec で、どのみち知らせるだけになり、docker は D50 の引数と記録と daemon の確かめが増える。
- **決め: C2 (a) と K1 (a)。** 壊す仕組み（pidfd、`--cidfile`、daemon の確かめ、開始時刻での見分け）は、全部消した。本文は §5。

**U2 `stop` の止め方（前の版の S1）**
- 選択肢: (a) socket への「止まれ」の要求。(b) Linux だけ pidfd、macOS は (c)。(c) 何もせずに知らせる（pid を出し、利用者が SIGTERM を送る）。Codex が足した選択肢: 呼び手を狭める、別の管理用の経路か credential を作る。
- 引き換え: (a) は D21 が変わり、socket に届く同じユーザーのプロセスなら誰でも止められる。(b) は macOS で止められない。(c) は `stop` が止めるコマンドでなくなる。
- **決め: (a)。** 呼び手は狭めない（kill できる範囲と同じ）。別の経路や credential は作らない。本文は §6.1、§7.3。

**U3 `hub.log` の回転（前の版の L1）**
- 選択肢: (a) relay が起動の前に 10 MiB で名前を変える。(b) 置かない。(c) hub が自分で交代する。
- 引き換え: (a) と (c) は、失敗の写しと口 (iii) の読み手を壊さない決まり（fd からの写し、印の窓、開き直し）が要る。(b) は長く使うと増える。
- **決め: M3 では入れない。** `ps` と `doctor` が大きさを出す。回転は、M4 で本物の upstream のログの量を測ってから決める。本文は §7.2、§7.5。

**U4 `doctor` の起動試験（前の版の O4）**
- 選択肢: (a) 静的な確かめだけ。(b) secret なしで起動してみる。(c) 毎回、承認つきで起動する。(d) 既定は (a)、`doctor --start` で (c)。
- 引き換え: (a) は起動して初めて分かる問題を見つけない。(d) は起動と後始末の契約（Codex の B11）が要る。
- **決め: M4 に回す。** M3 の `doctor` は、起動を伴わない確かめだけ。言い方は §13.2（3回目のレビューの後）。README §8 の「起動試験」を M4 に直す（§16）。本文は §7.5。

次の6件は、2026-12-08 にユーザーが決めた（どれも、作者が推奨した案）。

**Y2 本文の読みの期限**（依る所: §1.1、§4.7、§10.2、§12.1 の P3、§16）
- 問い: 本文を送りかけて止まったクライアントがいると、hub は idle で終わらない。期限を付けるか。
- (a) 付けない。relay は本文を一度に書き切る。開いた SSE も hub を生かすので、`idle_timeout` はどのみち token の寿命の絶対の上限ではない（README に書く）。
- (b) 本文だけに 60 秒。穴を1つふさぐ。`Drain` との順番を守る実装が要る。60 秒は測っていない。
- (c) (b) の期限を config で変えられるようにする（既定は付けないか 60 秒）。
- (d) idle の判定でだけ、本文の途中の要求を、一定の時間の後に数えない。
- **決め (a)（2026-12-08）。** 理由: 足しても、守りは絶対にならない。触れる: D51、README §6.3、§7。

**Y3 idle の時計**（依る所: §3.2 の `Clock`、§4.3、§11.2、§11.6 の 3、§12.1 の P3、§16）
- 問い: Mac が眠っている間と、時計が飛んだときに、idle の時間をどう数えるか。
- (a) 壁時計。眠りも数える。時計が戻ると、その分だけ長く token を持つ。
- (b) monotonic。時計の飛びには強い。眠りの間に進まないなら【推】、起きてから、さらに `idle_timeout` だけ持つ。
- (c) 両方で数え、どちらかが超えたら idle。基準は同時に取った2つの時刻。眠りと後ろへの飛びが重なると延びうる、と限って書く。
- **決め (c)（2026-12-08）。** 理由: token の寿命が延びる向きの誤りを、重なりのとき以外は防ぎ、誤りは早く止まる側に寄る。触れる: README §6.3、§7。

**Y4 起動の途中の hub への `stop`**（依る所: §7.3 の「答えない」、§11.3、§11.6 の 2、§16）
- 前提: 承認を待つ間、hub は socket を持たない。idle で止まる間も、同じに見える（§4.5）。
- (a) 今の config から relay と同じ予算（既定 131/140 秒。`ready_timeout` の上限 5 分では 401/410 秒）まで待ち、待つ間に `ok` の答えがあれば止まれの要求を送る（止めるのは、POST を受けた hub。§7.3）。config がない古い key と `--all` では (b)。
- (b) すぐ「起動か停止の途中」と知らせる。黙って lock を持つ hub は、起動の途中なら後で token を持ちうるが、止まる途中のこともあり、どちらかは分からない。
- (c) 短く待つ（10 秒など）。承認待ちには足りない。
- **決め (a)（2026-12-08）。** 理由: `stop` の目的は、いまの token を捨てること。引き換え: `stop` が2分以上戻らないことがある（待つことを1行出す）。触れる: README §8。

**Y5 watchdog**（依る所: §0.1 の R6、§1.1、§6.3、§12.1 の P5c と本数、§16）
- 問い: 止める途中で固まった hub を、期限で強制的に終わらせる口を作るか。
- (a) 作る。始めるのは、取り消し（signal と stop の要求）、`Run` が自分で止めると決めたとき、listen の失敗のとき。`StopBudget` + 5 秒で、何も書かずに 4。`Start*` の中と、運転中の確認の latch の中で始まる後始末は範囲の外、と書く。
- (b) (a) に加えて、upstream の package に「止め始めた」を知らせる口。
- (d) 3回目の signal で 4（D44 の変更）。
- (c) 作らない。relay が起動した hub はログをファイルに書くので、stderr では詰まらない。upstream の停止（D37）、shutdown（2 秒）、`Serve` の戻り（5 秒）には上限がある。ただし `Drain` の最後の待ちには期限がない【読】。固まりやすいのは前景の hub の stderr で、そこには人がいる（SIGKILL。D44 の引き換えのまま）。
- **決め (c)（2026-12-08）。** 理由: 要求に当たる場面がほぼ前景だけ。P5c と `OnStopping` の契約が消える。引き換え: `Drain` の最後の待ちと、記録の書き込みが戻らない場合は残る（切り離した hub が state の I/O で固まる場合を含む）。固まった hub は、stop の要求に答えることも答えないこともあり、`stop` は時間切れを知らせるだけ。時間切れから、hub が生きているとも、答えられないとも言えない。触れる: D44、README §12 の M3 の「検討する」の結論。

**Y8 `logs` が既定で出すもの**（依る所: §3.5、§7.4、§10.2、§16）
- 問い: `hub.log` には、upstream の出力と、伏せきれない値（短い値、形を変えた値、config に直に書いた token）が入りうる。既定で全部を出すか。
- (a) 全部を出す。ファイルの中身を見せることだ、と README に書く。
- (b) 既定は、hub が書いた行だけ。slog の行から msg が `upstream output` の行を除き、`reading a secret failed` の `detail` 欄を落とす。`mcp-repo-relay: ` で始まる行は残し、形のない行は除く。`--raw` で全部。
- (c) (b) だけで、`--raw` は作らない（全部を見るなら `cat`）。
- **決め (b)（2026-12-08）。** 理由: `logs` は案内される経路で、エージェントも使う。ファイルは利用者のもので `cat` でも読めるので、守りの壁ではなく、既定で外に出る量を減らすもの。触れる: D34、README §7、§8。

**Y9 持ち越しの記録の項目を、いつ外すか**（依る所: §5.3、§5.4、§12.1 の P2、§16）
- 問い: 残りを手で片づけた後、その知らせを止めるのは誰か。
- (a) 利用者が手で消すのは `leftovers` だけ（`respawns` と同じ。知らせの行に消し方を書く）。`meta.json` は消させない（消す間に relay が hub を起動すると、新しい記録を消しうる）。消すと `dropped` も含めて全部を片づけたことになる。注意として「その server を使う session がないときに」と書く。引き換え: まれな入れ違いで、足されたばかりの項目を失いうる。自動では外さない。
- (b) lock を持ち、記録を読み直してから項目を消す、小さなコマンド。作らずに lock を取る口が要り、`ps` と `doctor` の「読むだけ」の外に、書くコマンドが1つ増える。
- (c) 自動（exec だけ）: lock を持つ者が、pid がないと確かめた exec の項目を外す。頭の子がなくても子孫が残りうる（§5.1）ので、「ない」は子孫の不確かさを消さない。docker は (a) のまま（いまの daemon は、別の daemon の手がかりを消せない）。
- 次の hub が起動のときに調べて外す形は O-2 の外なので、選択肢に入れない。
- **決め (a)（2026-12-08）。** 理由: `ps` と `doctor` を読むだけに保てる。daemon を見分けられない問題も起きない。引き換え: 片づけた後も、消すまで、起動のたびに WARN が1行出る。消す前に、その server を使う session がなくなるのを待つ必要がある。触れる: README §6.1、§12 の完了条件。

### 13.2 オーケストレーターが決めたこと（2026-12-07）

**O-1 安全の土台の範囲**
- 選択肢: 決まりを M3 が足す動作だけに及ぼす。M1 の監督下の停止（D37、group への signal、D50 の名前の重なり）にも及ぼす。
- **決め: M3 が足す動作だけ**（§2.2）。M1 の手順は変えない。Codex の B2 の末尾と R13 は、これで閉じる。
- signal 0（骨子の迷った点）: 「signal を送らず」の文面に引っかかって見えた。選択肢は、`/proc` と libproc を読む形に限る、文面で signal 0 を除く。**決め: signal 0 は何も届けないので決まりに反しない。どちらの形でもよく、実装の PR が簡単なほうを選ぶ。** どちらでも「ある」には「使い回された別のプロセスかもしれない」と添える。

**O-2 起動のときの問い合わせ**
- 選択肢: (a) 足さない（記録を読むだけ）。(b) 次の hub が起動のときに調べる（docker で 10 秒以上、起動の予算と README §5.1 の案内が変わる）。
- **決め: (a)。** 成り立つことを §2.3 で確かめた。exec の pid の確かめは予算に効かないかもしれない【推】が、起動のときには足さない側にそろえ、Y9 の選択肢からも外した。

**O-3 作者が決めてよい8件**
- I1 (a) listener を先に閉じる（(b) signal と同じ順）。I3 (a) 数える（(b) 条件つきで外す、(c) 下限を置く）。C1 (b) 任意の `--state-dir`（(a) 環境から求める、(c) `hub.log` から読む、(d) 記録を作らない）。C5: 分からないものは見分け方を案内し、kill の手順を出さない（見分け方の形は下の3回目の後の決め）。S4 (a) 時間切れを知らせるだけ（(b) SIGKILL）。S5 (a) D43 のまま止まる（(b) 制御端末がなければ無視、(c) ログを開き直す）。O2 (a) 動いているもの、残りがありうるもの、読めないものを出す（(b) 止まった hub の履歴も、(c) きれいに終わったら `meta.json` を消す）。H1 (a) cli の入口で子に渡す環境を組み立てる（(b) `os.Setenv`、(c) hub だけ）。
- **決め: 括弧の前の案（Codex の推奨）。** 8件とも、D の文面とコードに照らして合った。

**Y1 idle で止まった hub の終了コード**
- 問い: 使われずに自分で止まった hub は、成功（0）か、別の番号か。
- 選択肢: (a) 0。README §8 の 0 の意味に「idle で止まり、後始末も済んだ」を足す。(b) 新しい番号 5。区別はできるが、hub の終了コードを受け取るのは、前景で動かした人とテストだけ。
- **決め: (a)。** D30 は覆さず、0 の意味を足すだけ。触れる: README §8 の hub の表（§16）。

**Y6 運用コマンドの終了コード**
- 選択肢: (a) 0 / 1 / 2 / 4。4 は「止まったが、記録に残りがある」。まとめは 2 > 4 > 0。(b) 0 / 1 / 2。0 は頼まれたことが済んだ（残りは行で知らせる）。1 は何かをする前の誤り。2 は済まなかった。対象が複数なら 2 > 0。(c) 0 と 1 だけ。
- **決め: (b)。** 理由: U1 では残りを調べずに記録から知らせるだけで、hub の 4（自分の後始末の失敗）と意味が違う。config が読めなくても、記録で選べる対象は続ける（Codex の B12）。本文は §7.6。

**Y7 `logs <name>` の相手**
- 問い: config を直した後に、同じ repo と名前の hub が2つあるとき。
- 選択肢: (a) 今の config の key を先に。なければ記録の `started` が新しいもの（同じなら key の順）。ほかの候補の key を1行ずつ出す。(b) 2つ以上なら出さずに一覧を出し、`--key` を求める。(c) 時刻の順に混ぜて出す。(d) (a) を既定にし、任意の `--key` でほかも選べる。
- **決め: (a)。** フラグを足さない。古い hub のログは、候補の key の state dir の `hub.log` を開けば読める。本文は §7.4。

**Y10 起動のときに、前の記録が読めない、形が違う**
- 選択肢: (a) 名前を変えて脇に置き（`.rejected`。前のものは置き換える）、WARN を出して起動を続ける。`ps` と `doctor` が出す。残るのは直近の1つだけで、名前の変更に失敗すれば 1（約束を弱めて書く。3回目のレビューの後の O の決め）。(b) 起動を断る（1）。利用者が直すまで、その server が使えない。待っていた relay にも 1 が伝わる（D63）。(c) 起動を続け、そのファイルに触らず、この hub は記録しない。
- **決め: (a)。** 理由: この記録は知らせのためのもので、安全の上限の判定（M2 の `respawns`）とは違う。手がかりを消さず、server を使えなくもしない。本文は §5.3。

**そのほかの決め**
- `/_relay/stop` で、hub は自分に SIGTERM を送らず（前の版の形）、signal と同じ cancel を呼ぶ（§6.1）。
- `leftovers` を `meta.json` と別のファイルにする（§5.3）。`ps` と `doctor` を読むだけに保ち、外す者を利用者にするため。
- `ps` の状態の名前は `busy`（起動か停止の途中）。idle で止まる間は、起動の途中と同じに見えるため（§4.5）。
- 世代と `start_budget` を消す。`stop` の対象は、止まれの要求を受けて 202 を返した hub で足り（§7.3）、Y4 のどの答えでも、上限は今の config から出せる。
- 記録の書き込み（fsync）に期限がないことは、危険に書く（§15.2）。

**3回目のレビュー（Codex）の後の決め（2026-12-07）**
- U4 の言い方: 「hub、upstream、コンテナ、`op` を起動しない。記録にある相手に signal を送らない」。診断のための `git` と `docker` の子（と、その時間切れの後始末）は、これに反しない（§2.1、§7.5）。
- `stop` が要求を送る相手は、この state dir から決まる socket（D75）だけ。記録にあるパスでも、名前がこの state dir のものでなければ送らない。確かめられない相手には送らず「分からない」（§7.1）。hub の側の前提は、作者が小さいほうを選んだ: 結びつけの済んだ hub だけが `/_relay/stop` を受ける（§6.1）。
- 答えが届かなかった POST: 一度送ったら、その後は見るだけで、2回目の POST をしない。結果が分からなければ「停止の要求の結果は分からない」で 2。期限は1つ（やり直しで延びない）（§7.3）。
- hub の WARN は、数と「`doctor` を見よ」だけの固定の行。詳しいことは `ps` と `doctor`（§5.4）。
- 消し方の案内に、`docker inspect` の生の出力や `ps -o command` を使わない（token が出うる。README §7）。見分けられなければ、案内は「分からない」で終える（§5.4）。
- Y10 の限り（`.rejected` は直近の1つだけ。名前の変更に失敗したら 1）を書き、約束を弱める（§5.3）。
- Y9 の選択肢を、手で消すときの入れ違いが分かる形に直す（いまは §13.1）。

**4回目のレビュー（Codex）の後の決め（2026-12-07）**
- **`stop <name>` の相手は、POST を受けた時点で、この state dir の socket を持っている hub。その pid は 202 の答えの pid。** POST の前の health は相手を選ばない（表示と Y4 の待ちだけ）。前に見た health の pid と 202 の pid が違っても誤りにせず、1行で知らせる。理由: 利用者が頼んだのは「この repo の、この server の hub を止める（いまの token を捨てる）」で、入れ替わった後の hub を止めても頼まれたことに合う。「同じ接続で health と POST」は要らない（§7.3）。
- 止まり始めの境は、「確かめた時点で、server に届いている失敗か、`up.Done()` で見える失敗」（§6.1）。
- hub は、自分の `--socket` が自分の state dir の `BoundSocketPath` と同じときだけ止まれを受ける。503 の枝は、その 503 を確かめた時から別の期限で見て、その pid がなくなってから「終わった」と言う（§5.2、§7.3）。
- `.rejected` の置き換えの前に行き先を `Lstat` で確かめ、資格がなければ 1（§3.1、§5.3）。
- lock がない場合も残りの詳しいことを出し、記録を読んだ後で lock の状態を見直してから「残り」と分類する。食い違えば「分からない」で、消し方を出さない（§5.4）。
- Docker の「記録のコンテナ」は、その hub が使った Docker の上でだけ意味がある（§5.4。出力の形は、下の5回目の決め）。
- `--root` は消す。hub は `state.ResolveRoot(".")` で root を得て key を計算し直し、合わなければ記録せずに断る（§5.2）。
- README の 28/48 秒を「hub 全体の上限」と言う所を直す。§10 の D の行は文面を変えず、末尾に注を添える（ユーザーの 2026-12-07 の決定。§16）。

**5回目のレビュー（Codex）の後の決め（2026-12-07）**
- **プログラムの出力（`ps`、`doctor`、`stop`、hub の WARN）には、`docker rm -f` を出さない。** 出すのは、記録のコンテナ名と、「確かめ方と消し方は README の該当の節」という案内まで。確かめ方と `docker rm -f <name>` は、README と手順書に「その hub が使った Docker の上で」の条件つきで書く。理由: プログラムは、その hub が使った Docker の daemon を確かめられない（記録も label も daemon を示さない）（§5.4、§16）。

### 13.3 未決

未決の判断点はない（2026-12-08）。

## 14. 作者が決めた細部

合意済みの方針の範囲内で、このメモが決めたもの。

| # | 決めたこと | 理由 | 節 |
|---|---|---|---|
| A1 | `last_request` は、来た時刻と終わった時刻の遅いほうの最大。ready の前の要求も含む | 長い SSE の直後に idle にしない。定義を1つにする（Codex の B9） | §4.2 |
| A2 | idle の基準は `max(readyAt, last)` | 要求のない hub が最初の tick で終わらない | §4.2 |
| A3 | 見張りの間隔は `min(idle_timeout / 4, 30 秒)`、下限 10ms | 遅れは、ふつう間隔の分（既定で 30 秒）。40ms より短い `idle_timeout` では下限が効く。テストの短い値でも回る | §4.3 |
| A4 | 判定と印を1つの鍵の中で行う（`claimIdle`） | 判定と印の間に要求が入らない | §4.4 |
| A5 | 優先と、`Stop` の後の latch の見直し | D26、D56、口 (iii) を守る | §4.4 |
| A6 | idle の固定の行（印で、証拠ではない） | 人が読む。relay は使わない | §4.6 |
| A7 | health の `activity`（指し示し、`last_request` は文字列） | 古い hub と、要求のない hub を分ける | §3.2 |
| A8 | `meta.json` の欄（消した欄は §0.6） | `ps` の REPO と STARTED、`stop` と `logs` の選び方、残りの手がかり | §3.1、§5.2 |
| A9 | upstream の状態 none / pending / running と、none に戻す条件（`finish` と同じ） | 「手がかりがない」と「片づいた」を分ける（Codex の B5） | §5.2 |
| A10 | `leftovers` の上限 8、重なりの除外、`dropped` | 手がかりを失わず、大きさを限る（Codex の B4） | §5.3 |
| A11 | 記録の形の決まり（読みと書きの両方。開いた fd で、group と other のビットが 0） | Codex の B5 | §3.1 |
| A12 | `ProbeLock` の結果の分け方と、`List` の誤りの行の key とパス | Codex の B6 | §3.1 |
| A13 | `OnSpawn` の失敗は新しい段 `StageRecord` | 起動そのものの失敗と分ける | §3.3 |
| A14 | 次の hub の WARN の固定の行の文言（数と `doctor` への案内だけ） | O の決め（§13.2）を行の形にした | §5.4 |
| A15 | `doctor` の Docker の問い合わせは key ごとに1回、10 秒 | 項目の数で延びない（Codex の B7） | §5.4 |
| A16 | 消し方の案内は、docker は「記録のコンテナ」にだけ（名前と README の節への案内。`rm -f` は出さない）、exec は「分からない」と引数を出さない見方だけ | U1 と O の決め。確かめるのは利用者 | §5.4 |
| A17 | `/_relay/stop` の細部（本文 1 KiB、405、400、413、409 `key_mismatch`、202 の本文）。1 KiB は測っていない | Codex の B1 の契約を、いまの hub の断りの形にそろえる | §6.1 |
| A18 | `stop` の手順と結果の種類。O の「期限は1つ」を、POST からの1つ（`StopBudget(kind)` + 10 秒。答えの読みと見回りを含む。測っていない）と読み、POST の前の Y4 の待ちと 503 の枝は、それぞれ別の1つの期限にした | 202 を返した hub と、その後の観察で言う。送った後は選び直さない | §7.3 |
| A19 | `ps` の欄と状態の名前（`LOG` を足した） | README §8 の欄と U3 | §7.2 |
| A20 | `ps` の `unknown` の行と、読めない config を 2 にする | Y6 の「確かめられない」 | §7.6 |
| A21 | `logs -f` は開いた fd から読み、開き直さない | M3 は回転しない | §7.4 |
| A22 | 引数の組み合わせ（`--all` は `<name>` と `--root` と組まない、`ps` と `stop --all` は `git` を実行しない、予約名は完全一致） | 曖昧さをなくす。D65 のまま | §3.5 |
| A23 | `doctor` の確かめの一覧と、自己試験を Docker のコマンドと並べないこと | `CheckOwnerSupport` のコメント | §7.5 |
| A24 | 表示の逃がし（`%q` の形、1行） | 行の形で読む利用者とプログラムを守る | §10.2 |
| A25 | 差し替えの口は `completeDirs`。`TestMain` が空にする | D20 の理由 | §8.3 |
| A26 | `OpenPrivate` を読む所の全部に使う。追記の open は変えない | M2-16 は読み取りの項目 | §9.2 |
| A27 | `RespawnsPath` | M2-17 | §9.3 |
| A28 | コマンドの本体を `internal/ops` に置く | `internal/cli` を引数と終了コードだけにし、テストで直接呼べる形 | §1.2 |
| A29 | M2 の見直しの候補の扱い | 各行の理由 | §9.1 |
| A30 | テストの口（`<pid>.exit`、時計の関門、`-hold-lock DIR` と `stop` のファイル） | Codex の D1、D2 | §11 |
| A31 | `SetAside` に失敗したら、起動の前の「書けない」と同じく 1 | state dir は前提 | §5.6 |
| A32 | 記録の失敗と取り消しの順: 4 → 記録の失敗（1 か 2）→ 取り消し（0） | D30 の範囲で、4 を先に保つ。0 で書けない state dir を隠さない（Codex の3回目の 8） | §5.6 |
| A33 | hub の側の前提は、結びつけの済んだ hub だけが `/_relay/stop` を受けること。運用コマンドの側は `BoundSocketPath` | 2つの小さな確かめで、key が合うだけの相手と、記録のパスの付け替えを断る。世代は要らない（Codex の3回目の 3） | §3.1、§6.1、§7.1 |
| A34 | hub は root を `state.ResolveRoot(".")` で得て key を計算し直し、合わなければ記録せずに 1。`--config` からは作らない。自分の `--socket` が `BoundSocketPath` と同じときだけ止まれを受ける | フラグを足さずに、key と socket を state dir に結びつける（Codex の3回目の should-fix と4回目。O の決め） | §5.2 |
| A35 | `ps` の行を出すかを、記録と誤りを読んだ後に決める。状態 `stopped`。記録を読む順は `meta.json` → `leftovers` | 残りを必ず見せる（Codex の3回目の 5） | §5.4、§7.2 |

## 15. 未決のこと、危険、M4 と M5 への申し送り

### 15.1 未決のこと

- 判断点の未決はない（Y2、Y3、Y4、Y5、Y8、Y9 は 2026-12-08 にユーザーが決めた。§13.1）。
- `hub.log` を追記で開く所（relay の `spawn`）にも、待たない open と通常のファイルの確かめを当てるか。FIFO なら open で止まりうる【推】。M2-16 は読み取りの項目で、骨子にないので入れていない。
- CLAUDE.md のレイアウトの行に `internal/ops` を足すことは、実装の PR のときにユーザーに聞く。
- §4.4 の優先の重なりは、P3 のテストで確かめる。

### 15.2 危険

- 記録の書き込み（`writeFileAtomic` の fsync）に期限がない。ファイルシステムが固まると、起動も停止も固まる【推】。〔Y5 = (c)〕 なので、強制で終わらせる口もない。
- 記録の読み書きが relay の `startBudgetMargin` 5 秒に収まるのは【推】（§2.3）。
- 〔Y3 = (c)〕 でも、眠りと後ろへの飛びが重なると、idle が延びる。
- 起動のたびに `meta.json` を書くので、state dir が書けない環境では M2 より早く失敗する。M2 も `respawns` と `start-failed` を書くので、新しい要件ではない。
- 残りの片づけは利用者の手（U1）。気づくのは、WARN の行、`ps`、`doctor` から。〔Y9 = (a)〕 なので、消すまで WARN が出続ける。
- `stop` の +10 秒と、`/_relay/stop` の本文の上限 1 KiB は、測っていない。
- 止まれの要求か signal と、確認の失敗が重なると、取り消しが勝ち、口 (iii) が出ないことがある（M2 の決まりのまま。§6.1）。そのとき relay は hub を起動し直しうる。新しい hub は新しい upstream を起動し、その port の持ち主を確かめる【推】。
- `leftovers` を手で消す間に hub が起動すると、足されたばかりの項目を失いうる（〔Y9 = (a)〕 の引き換え。§5.3）。

### 15.3 M4 と M5 への申し送り

**注（2026-12-24。M4 を閉じた後の行き先。下の文は、書いた時点のまま）:**

- `hub.log` の量と回転、`idle_timeout` の既定、#60: slapex の移行の最初の数日で見る（README §10 の D108）。
- `doctor` の起動試験: M4 では作らなかった。M4 の後に、あらためて決める（D116）。
- 手で行う確かめ: #53〜#55、#57、#58 の1つ目は済んだ（[results/m4.md](../results/m4.md) の §3、§4）。#56 と #58 の2つ目は行わない（D101）。#59 は、S3 で測れず、未測定（D112）。
- 実装での決め: `/mcp` と知らないパスの debug のログと、413 の注は直した（PR #87）。host の確認のスクリプトは、分かっていた直しを入れた（PR #92）。残りは README §12 の「後の候補」。

- M4: §11.6 の 1〜5。`hub.log` の量と回転（U3）。`doctor` の起動試験（U4）。`idle_timeout` の既定（30 分）が実際の使い方に合うか。
- M5: 版の食い違い（M2-20）。`/_relay/stop` のない古い hub は、`stop` が「止められない」と pid を出すだけなので、配布の文書に案内を書く。macOS のランナー（N4）。state dir や記録を消すコマンドが要るか（§7.7）。
- **手で行う確かめの配分（2026-12-09、オーケストレーターの決め）:** Mac の眠り（§11.6 の 3）と、exec の kill -9（§11.6 の 1 の exec）は、偽 upstream で、M3 の間に行える（手順書の #53〜#56）。本物の Docker と GUI の host などの #57〜#60（§11.6 の 1 の docker、2、4、5）は M4。上の「§11.6 の 1〜5」は、このうちの #57〜#60 の分。README §12 の M3 と M4 にも書いた。
- **実装での決め（PR #73〜#80 の「分かっている限り」から。M3 の後の候補）:** README §12 の M4 に未決として書いた（P8）。`internal/state` の誤りの鎖に記録から読んだパスが残る（PR #76）。共有の Docker の実行が、leader を回収した後に、その process group に signal を送りうる（PR #79 の K1）。`/mcp` と知らないパスの debug のログが、送り手のメソッドとパスをそのまま写す（PR #78）。health と 202 の答えの欄の名前が大文字小文字を区別せずに一致し、重なった欄も受ける（PR #79、#80。形を偽る同じ UID の hub への備えは足さない。D33）。op のモックに子の終わりを見る口、host の確認のスクリプトの改善、`docs/design/m1-hub.md` の 413 の注（M2 からの持ち越し）。

## 16. README に入れる変更（P8 で入れる）

〔Y? = (x)〕の印の行は、ユーザーが決めた答え（2026-12-08）で書いた。D の番号は、P8 のときに D76 から振る。

| 節 | いまの文（要旨） | 変える形 | 依る決め |
|---|---|---|---|
| 冒頭の状態 | M3 以降は未実装。idle、運用コマンド、PATH の補完は、まだない | M3 で入ったこと（idle、記録と知らせ、`ps`、`stop`、`logs`、`doctor`、PATH の補完）に。`init` は M4 | — |
| §4.2 relay の `git` | PATH は補わない（M3） | 補った PATH で探す（末尾に足す） | O-3 の H1 |
| §4.2 hub の受けるパス | `/mcp` と `/_relay/health` だけ | `/_relay/stop`（POST。本文の key が合えば止まる。upstream に渡さない）を足す | U2 |
| §4.2 hub の idle | idle の終了は M3 で入れる | 「`idle_timeout` の後に upstream ごと終わる（§6.3）」 | — |
| §5.1 PATH の補完の3つの文 | M3 で入れる。形は M3 で決める。差し替えは M3 への要件 | 入った。cli の入口で、自分が使い子に渡す環境の PATH の末尾に足し、自分の環境は書き換えない。差し替えの口は `completeDirs` | O-3 の H1 |
| §5.1 起動の待ちと Codex の 150 | 131 / 140 秒、150 以上 | 変えない | O-2 |
| §5.2 `lifecycle.idle_timeout` | 正の値 | 「正の値。数分より短い値は勧めない（起動し直しの上限に当たりうる）」 | O-3 の I3 |
| §6.1 key の箇条 | 古い hub は idle timeout で消える（M3。いまは終わらない） | 括弧を外す | — |
| §6.1 `hub.log` | 大きさの上限と回転は、まだない（M3） | 回転はない。大きさは `ps` と `doctor` が出す。回転は M4 で量を測ってから決める | U3 |
| §6.1 `hub.pid` と `meta.json` | M3 の `ps` と `stop` で要るなら足す | `meta.json`（いまの hub の記録。secret なし）、`leftovers`（持ち越しの記録）、`*.rejected`（読めなかった記録）を並べに足す。書くのは lock を持つ hub だけ、プログラムは消さない、手で消してよいのは `leftovers` だけ（〔Y9 = (a)〕）。`.rejected` は直近の1つだけ。`hub.pid` は作らない | U1、Y10、〔Y9 = (a)〕 |
| §6.2 の 4 の spawn の引数 | `--lock-fd 3` まで | `--state-dir <dir>` を足す | O-3 の C1 |
| §6.2 の kill -9 の段落 | 残った upstream は残る（M3 の掃除） | 「残る。手がかりは記録され、次の hub が `hub.log` に数で、`ps` と `doctor` が中身と消し方の案内つきで知らせる（見分けられないものは「分からない」）。自動では消さない。記録されない場合がある（設計メモ §5.5）」 | U1 |
| §6.3 idle の箇条 | ここから下は M3 で入れる | `last_request` の定義と基準、時計（〔Y3 = (c)〕）、判定の所と優先、止め方（listener を先に閉じる）と、その後の要求の扱い（条件つき）、終了コード 0、固定の行、本文の期限（〔Y2 = (a)〕） | Y1、O-3 の I1、〔Y2 = (a)〕、〔Y3 = (c)〕 |
| §6.3 起動し直しの上限 | — | idle の後の起動し直しも数えることを一文 | O-3 の I3 |
| §7 hub が受けるリクエスト | `/mcp` と `/_relay/health` に限る | `/_relay/stop` を足し、socket に届く同じユーザーのプロセスなら誰でも hub を止められること（kill できる範囲と同じ） | U2 |
| §7 長寿命の token | `idle_timeout` と `stop` は、どちらも M3 | 入った。`idle_timeout` は絶対の上限でない（開いた応答と、〔Y2 = (a)〕 の本文）。`stop` は `/_relay/stop` で止める | U2、〔Y2 = (a)〕 |
| §7 新しい行「残った upstream」 | — | kill -9 の後の upstream は自動では消さず知らせる。確かめられない相手に signal を送らない決まり（O-1）と、その範囲。docker の確かめ方（`docker ps --filter label=... --format '{{.Names}}'`）と消し方（`docker rm -f <name>`）を、「その hub が使った Docker の上で」の条件つきで書く。プログラムはこのコマンドを出さず、この節を指す（`docs/manual-test.md` にも同じ条件で） | U1、§13.2 の5回目 |
| §8 `ps` | 稼働中の hub を一覧表示（欄） | 動いている hub、残りがありうるもの、読めないものの一覧。欄に状態と `hub.log` の大きさ | O-3 の O2、U3 |
| §8 `stop` | hub を停止する | `/_relay/stop` で止まってもらい（送るのは1回）、lock が空くまで見る。起動の途中の hub の扱い（〔Y4 = (a)〕）。残りは消さない | U2、〔Y4 = (a)〕 |
| §8 `logs` | hub の log を表示する | 相手の選び方。既定で出すものと `--raw`（〔Y8 = (b)〕） | Y7、〔Y8 = (b)〕 |
| §8 `doctor` | upstream の起動試験を含む | 起動試験を外して「（M4）」と書く。起動を伴わない確かめの一覧 | U4 |
| §8 `hub` の引数と内部用のフラグ | `--lock-fd` など | `[--state-dir <dir>]`（任意。`--lock-fd` と同じ `hub.lock` であること、作業フォルダの root から計算し直した key が合うことを確かめる。結びつけた hub だけが記録を書き、socket も合えば `/_relay/stop` を受ける） | O-3 の C1 |
| §8 いま動くもの | `ps`、`stop`、`logs`、`doctor`、`init` は not implemented で 1 | 4つは動く。`init` は M4 | — |
| §8 新しい表 | — | 運用コマンドの終了コード（§7.6） | Y6 |
| §8 hub の終了コード 0 | 取り消しで止まり、後始末も済んだ | 「取り消し（signal、`/_relay/stop`）か idle で止まり、後始末も済んだ」 | Y1、U2 |
| §8 D48 の箇条の末尾 | `stop` は M3。消すのは M3 | `stop` は hub の親でなく終了コードを受け取れないので、記録で知らせる。プロセスとコンテナは自動では消さない | U1 |
| §8 signal の箇条 | — | `/_relay/stop` の受け付けは最初の signal と同じに扱い、その後の signal は2回目以降（D44）。強制終了の口の結論（〔Y5 = (c)〕） | U2、〔Y5 = (c)〕 |
| §10 の D の行（全部） | — | **文面は変えず、末尾に注を添える**。中身は下の行と、新しい D | ユーザーの決定（2026-12-07） |
| §10 D21 | 受けるパスは `/mcp` と `/_relay/health` | 注: 「M3 で `/_relay/stop` を足した（POST だけ。state dir と socket の結びついた hub だけが受け、本文の key が合えば signal と同じ手順で止まり始める。upstream に渡さず、ヘッダを注入しない。socket に届く同じユーザーのプロセスなら誰でも止められる）。新しい D」。ヘッダの決まりは変えない | U2 |
| §10 D37 | hub が止まるまでの全体の上限（exec 約 28 秒、docker 約 48 秒） | 注: 「28 / 48 秒は段ごとの待ちの予算の和で、全体の上限ではない。期限のない待ち（`Drain` の最後、記録の fsync）がある（設計メモ §4.5、§6.3）」 | §13.2 の4回目 |
| §8 hub の停止の上限の箇条 | 全体の上限は、既定で exec 約 28 秒、docker 約 48 秒 | 「全体の上限」を「待ちの予算の和（期限のない待ちを除く）」に。数字は変えない。§12 の M2、M3 の同じ言い方もそろえる | §13.2 の4回目 |
| §10 D44 | 強制終了の口は M3 で検討する | 注: 結論の一文（〔Y5 = (c)〕: 「作らない」と理由と残るもの） | 〔Y5 = (c)〕 |
| §10 D48 | 待つ側（relay、`stop`）は残りを探す | 注: `stop` は終了コードでなく記録で知らせる | U1 |
| §10 D50 | 掃除（M3）の手がかり | 注: 「M3 では知らせるだけの手がかり。記録の名前（乱数を含む）と label が合えば、その hub が使った Docker の上でだけ、その記録のコンテナ」 | U1 |
| §10 D20、D29 | 実装の形は M3 で決める | 注: 決まった形（§8.1）を指す一文 | O-3 の H1 |
| §10 D30 | — | 変えない（0 の意味は §8 の表に足すだけ） | Y1 |
| §10 新しい D | — | U1〜U4、Y1、Y6、Y7、Y10、O-1 の範囲と signal 0、§13.2 のそのほかの決め、Y2〜Y5、Y8、Y9 の答え | 全部 |
| §12 の M3 | 着手の前の箇条と完了条件 | 「完了」にし、このメモを指す。掃除の箇条を「知らせる」に、`stop` の案を U2 の形に、watchdog の「検討する」に結論（〔Y5 = (c)〕）。完了条件を §5.5 の文面に | U1、U2、〔Y5 = (c)〕 |
| §12 の M4 | — | 足す: `hub.log` の量を測って回転を決める、`doctor` の起動試験、§11.6 の手順 | U3、U4 |
| §14.1 | PATH の補完が入ったら、補うフォルダを差し替える | 差し替えの口の名前（`completeDirs`）と、`TestMain` が空にすること | O-3 の H1 |

- **P8 で入れた（2026-12-09）:** どの行も README に入れた。D の番号は D76〜D98（README §10）。行ごとの入れた所と、実装に合わせて変えた点は、P8 の PR の本文。実装に合わせて変えた主な点: §8 の `ps` の `SERVER` は記録だけから（§7.2 の注）。`doctor` の案内が指す README の行の名前は「残った upstream（upstreams left behind）」（§7 の表の行）。§12 の M3 の「完了」と、P9 の自動テストの記録は、P9（#82）が main に入った後に、同じ P8 の PR で足した（2026-12-09。確かめたことと、確かめていないことを分けて書いた）。§12 の M4 の行の「§11.6 の手順」は、#57〜#60 の分だけを M4 に置いた（#53〜#56 は M3 の間に行える。§15.3 の注）。完了条件の「消し方の案内」は、README では「見分け方の案内」とした（M3 の知らせは消すコマンドを出さず、`doctor` だけが README §7 を指し、`ps` と `stop` は `doctor` を指す。§5.5 の本文は変えていない）。
- **1回目のレビュー（Codex）の後の直し（2026-12-09）:** README と手順書を、コードに合わせて直した。新しい D のうち、D77、D79、D81、D82、D83、D84、D87、D88、D93、D97 の理由と言い方を直した（結論は変えていない）。このメモは、§3.1、§3.2、§3.3、§4.4、§5.2、§5.4、§7.1〜§7.6、§8.2、§11.6、§15.3、§16 の注を直すか足した（本文は変えていない）。2回目のレビューの後、§4.4 と、この注を直し、§11.6 の注に、手順書の kill -9 の形を足した。

## 17. 確かめたこと

- 【実測】はない。このメモの作業では、Go の試しも、テストも実行していない。
- **この書き直しで読み直したもの**【読】: `internal/relay/proxy.go`（書けなかった要求を `retry` に渡す所、`onEvent` の送り直しと見直し）、`internal/upstream/upstream.go` の `CheckOwnerSupport` のコメント、`internal/upstream/exec.go` の `startExec` と `docker.go` の `startDocker`（失敗の後始末と `ErrLeftBehind`、`cmd.Start` の前後）、`internal/hub/server.go`（`Drain`、`handle`、`Health`）、`internal/hub/run.go`（手順 7〜9、`finish`、ログの msg の定数）、`internal/hub/budget.go`、`internal/relay/start.go`（`start`、`ready`、`failed`、`timedOut`）、`internal/cli/relay.go` の定数、`internal/cli/hub.go` の関数の名前と `ContinueOnError`、`internal/testutil/fakedocker/state.go` のコメント、README の §4.2、§6、§7、§8、§10 の D20〜D66 の該当の行、§12 の M3 と M4。
- **骨子（第1段）と前の版の【読】を引き継いだもの:** `internal/state`（`lock.go` の `O_CREATE`、`socket.go`、`state.go` の `Home`）、`internal/hub/run_docker.go` の `containerName`、`internal/upstream/docker.go` の `-p 127.0.0.1::<port>`、`PickLoopbackPort`、`internal/config/validate.go` の `ready_timeout` の上限、`internal/relay/relay.go` の `respawnGate`、`internal/secret/redactor.go`、`internal/procenv/procenv.go`、`m2-relay.md` §6.3、§6.7。
- 【推】のまま残したもの: monotonic の時計が眠りの間に進まないこと、記録の読み書きが 5 秒の margin に収まること、fsync が固まりうること、`docker run` の CLI がコンテナを後から作りうること、FIFO の追記の open が止まること。
- **3回目のレビューへの直しで読んだもの**【読】: `internal/cli/hub.go` の `stopOnSignals`、`exitCode`、`takeLockFD`、`internal/hub/run.go` の手順 5〜9 と `finish`、`internal/hub/server.go`（`serveHealth`、`forward`、`notVerified`、`refuseUnread`、`DialContext`）、`internal/upstream/exec.go`（`Stop`、`latch`、`wait`、`Err`）、`internal/upstream/docker.go` の `run`、`internal/state/socket.go`（`SocketPath`、`ChooseFallbackSocket`、`fallbackSocketName`）、`internal/state/state.go`（`RepoRoot`、`writeFileAtomic`）、`internal/state/respawns.go` の `RespawnsWithin`、`internal/relay/start.go`（`checkHealth`、`spawn` の引数と `cmd.Dir`、記録のパスの付け替え）、`internal/cli/relay.go` の config のパス、`internal/hub/run_docker.go`、`internal/testutil/fakedocker`（`Calls`、`rm`、`stop`）、`docs/manual-test.md` の M4 の前提、`m2-owner-check.md` の `hub.Run` の重なりの段落、README の D30、D34、D67、D71。
- **4回目のレビューへの直しで読んだもの**【読】: `internal/state/state.go` の `ResolveRoot`、`internal/cli/relay.go` の root の決め方、`internal/cli/hub.go` のフラグと `hub.Run` に渡す `SocketPath`、`internal/upstream/exec.go` の `Stop` と `latch`、README の §8（停止の上限の箇条）、§10 の D37、§12 の M2 と M3。
- Codex の2回目の指摘の扱いは §0.6、3回目から5回目は §0.7。5回目の直しで読んだもの【読】: `internal/hub/server.go` の `refuse`（断りの本文に pid がない）。
