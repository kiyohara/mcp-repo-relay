# M2（relay）の設計メモ

M2（README §12）の relay の側の設計。M1 の `docs/design/m1-hub.md` と同じく、レビューとユーザーの判断を経て、M2 の実装の仕様になる。実装のワーカーとレビュー役は、§3 の宣言と規則を package 間の契約として扱う。契約を変える必要が出たら、実装の前に報告する。

- 作成: 2026-12-04。ユーザーの決定（2026-12-04）により、MCP host の確認（`docs/host-protocol-probe.md`）を待たずに書いた。**host の確認に左右される箇所は「(C) 未決」として空けてある**（§0 の表の (C) と §10）。確認が済んだら、そこを埋める。2026-12-04 の決定が覆ったのは、設計メモを書くことまで。実装の PR を確認の前に始めるかは、2026-12-05 の決定（B6 = I2。§14.1）で決まった。
- 直し: 2026-12-04。PR #37 のレビュー（PR #37 のコメント）の指摘を入れ、入口で断る応答の調査（`docs/investigation/m1-hub-entry-refusals.md`）を反映した（§6.3、§7.5、§14 の B8、§15）。
- **直し: 2026-12-05（ユーザーの決定を入れた）。** ユーザーが 2026-12-05 に、このメモの B1〜B8 と、もう1本のメモの判断点 1〜8 に「推奨どおり」と答えた。決定の記録（見せた文面の写し、判断点ごとの決定、採らなかった案）を §14 に置き、本文を決まった側に確定した（選択肢の書き分けを外し、採らなかった案は §14.4 に移した）。あわせて、§0 の対応表、§3 の宣言（B2 の欄、B1、B3、B7 のコメント、`StartBudget` のコメント）、§13 の PR の分け方（I2 の形）、§15（README に入れる変更。決定済み）、手順書と probe のいまの状態（PR #38、#39）を直した。PR #37 の最後の確認の細部（B2 の理由の「確実に」）も直した。
- **直し: 2026-12-05（決定の差分のレビューへの対応）。** オーケストレーターが2本のメモに同じ内容で入れた取り決め（W0 = O0 → O1 → O2、R の範囲と帰属）と、このメモだけの補足（B5 の時期の扱い、Q3 を始める条件）を §14.2 に分けて入れ、§13、§15 をそろえた。レビューの推奨 R3（Q4 の差し込み口）と R4（起動し直しの記録の書き直し）を、印 (A。レビューの後) で足した。最後に、Codex の最後の確認の3点を直した（式の部品の定数に `pipeGrace` と `defaultStopGrace`、§5.8 に「失敗の後に新しい relay が成功したとき」の分かっている場合、共有のファイルは `doc.go`（main にある）、`main_test.go`、`types.go` の3つ）。その前に、Codex のレビュー（PR #37 のコメント。A-1〜A-7、B-1〜B-4）を確かめて直した（Q2 は Q1 にも依る、`Options` も共有の `types.go` に、式の部品の定数は Q2 が公開する、Q4 単独で確かめる範囲、§8 の止め続ける条件と数え直し方、R の添えた1行を Q6 が外す、O1 の着手と merge）。その前に、Codex の試しのレビュー（PR #37 のコメント）の 3〜9 を確かめて直した（共有の型を Q4 に、§8 の帰結の2つの場合、D14 は参照を足す形、PR の順の古い説明、Q3 の条件のそろえ、§14.2 の共通と補足の分け）。その前に、再レビュー（PR #37 のコメント）に対応した: 取り決めの第2版（lock を扱う手順の節には「M2 で変わる」の1行だけを添える（§15.1）、W0 の書き方、§11-10 は閉じない）を §14.2、§13.3 に写し、差し込み口の位置と既定の書き方（N2、N3）、§3.1 の `RecordRespawn` のコメント、Q5b のテスト、§16 を直した。「server ごと」の注の本文は §14.2 に移した。
- **直し: 2026-12-06（main に入った実装と、もう1本のメモにそろえた。文書だけ）。** 印「(A)。実装にそろえた（2026-12-06）。オーケストレーターの許可」を付けた。設計は新しく決めていない。§7.1、§7.5、§11.2 の 2: `upstream_not_verified` は、どの method でも誰にも届いていない（GET の例外を外した。transport が書いた後に送り直した要求が確認で断られたら `upstream_unreachable`。もう1本の §5.4）。§7.1、§8、§11.2 の 9、§11.3 の 4、§13.3 の Q5b: 確認で止めた hub は、子を止めきれなければ終了コード 4 で終わり、固定の行は同じに出る。hub が自分で止め始めた後の確認の失敗では出ない（PR #51）。§5.5、§5.7: 実装の細部（lock を取る前の問い合わせの長さ、socket のパスを決める順、時間切れの Kind、`hub.log` から写す範囲の終わり）。§0.8、§10.4、§14.3、§16: 手順書（PR #40、#55）と D74 の後の状態。§15.4: D-relay-retry（README の D66）が成り立つことの注。続けて、オーケストレーターの判断（印「(A)。オーケストレーターの判断（2026-12-06）」）を入れた: §8 の口 (iii) の範囲と見分け方（§16 の未決の項を閉じ、§13.3 の Q5b から指す）と、§16 の「upstream が自分で終わる瞬間に、dial の確認が重なる」（受け入れる）。
- **直し: 2026-12-06（MCP host の確認の結果を反映した。文書だけ）。** ユーザーが 2026-12-06 に、手順書の最小限の回と続きの回を、本物の host で行った（結果は手順書 §6）。印「(A)。結果を反映（2026-12-06）。オーケストレーターの許可」を付けた。§0.8、§10.1〜§10.4: 結果（§10.3 の場合 2。code は `-32601` で確定。ヘッダは作らない）。§10.4、§16: relay への意味を、決定ではなく材料として。C6 の件は、オーケストレーターの判断（state dir の決め方は変えず、README の注意に書く。§14.2）として。§15.3: 分かった事実（Q6 の材料）。§14.3: 「MCP host の確認」を済んだ形に。§14.2: Q3 の実装の前にオーケストレーターが決めた3点と、C6 の扱い（2026-12-06。§6.1、§10.2、§13.3 の Q3 から指す）。あわせて、上の「直し: 2026-12-06（main に入った実装と…）」と本文の印の日付を直した（前の版は 2026-12-07 と書いていた。どれも 2026-12-06 の誤り）。
- **直し: 2026-12-07（Q3（PR #60）で決まったことと読みを入れた。文書だけ）。** 設計の決まりは変えていない。§14.2: Q3 の実装の中でオーケストレーターが決めたこと（D8、P7、標準の `log`、Codex のレビューの終え方）と、PR #60 の本文の外で決めたこと（Q5a の前の決め、M3 で見直す2件。PR #60 から来た申し送りとは分けて書いた）。§6.1、§6.2、§6.4〜§6.7、§7.1〜§7.5、§10.2: 実装で分かった読み（印「Q3 の実装で分かった（2026-12-07）」。正は main のコードと PR #60 の本文。読みは、PR #61 の Codex の照らし合わせで、main のコードに合わせて直した）。前からの文を、印を付けずに実装に合わせて書き直したのは、§6.4 の session の 404 の文、§6.5 の表の1行目と4行目、§7.4 の例、`http_error` と `message_too_large` の行、code の文、「要求ごとに1回だけ」の文（前の版は、それぞれ「session を持っているときに、応答が 404 なら」、「202、本文なし」と「その要求の失敗」だけ、「X-Relay-Error の code。あれば」、印のない 2xx でない応答だけ、「この場合だけ code は `-32600`」、「`-32603` にそろえる」、「同じ `id` に2つの応答を返さない」）。§13.3: Q3 の確定した形と、Q5a、Q5b への申し送り。§16: M3 のレビューで見直す2件。§0.1 の S1 と §13.1: merge 済みの行に、PR の番号と日付（日本時間）の印。Q5a と Q5b の行: Q3 の待ちが終わったこと。
- **直し: 2026-12-07（Q5a（PR #62）で決まったことと分かったことを入れた。文書だけ）。** 正は main のコード、PR #62 の本文、そのコメントの順。§5.7 の細部: 「Q5a も付け替えない」を取り下げた（オーケストレーターの判断（2026-12-07）。取り消し線で残した）。§9.1、§9.2: signal の後に届いた結果は終了コード 0（同じ判断）と、入口の確定した形。§3.3、§9.3: 入口の順番、stderr の包み方、フラグの誤り、相対の `--config`、`cli.Run` の `stdin`。§5.3: F1（`closeOnExec` の fd の一覧の取り方。Q4 の不具合を PR #62 で直した）。§12.1: health の `pid` の欄は直接には見ていないことと、代わりに見ているもの。§13.1、§13.3: Q5a は merge 済み、触ったファイルの実績、Q5b への申し送り。§14.2: 「Q5a の前に決めたこと」に確定した形を添えた。§16: Q5a の分かっている限り。§17: F1 の実測。PR #63 の Codex の照らし合わせで、実装に合わせて直した: signal の後の終了コードの文（オーケストレーターの確定の文）、§0.1 の S13 と §9.1 の前からの文（`DELETE` の期限 1 秒と入口の上限 1.5 秒を分けた。`main.go` の文）、§5.5 と §5.7 の表の前置き（config の引き渡しと、signal の後の 0）、§12.1（health の確かめ方と、`server/discover` の答えに `data` がないこと）、§12.2 の振り分けの文（確定した形を足した）、§13.1 の Q5a の行。前からの文を書き換えたのは、§0.1 の S13、§9.1 の2文、§12.1 の `server/discover` の行（この3か所は、前の版をその場に書いた）と、§9.2 の 0 の行（前の版は「signal で止まった」と、Kind の欄の「（nil）」だけ）、§13.1 の Q5a の行（前の版は「終了コード 3 で終わることだけを見る」）。
- **直し: 2026-12-07（Q5b（PR #64）と op のモックの関門（PR #65）で決まったことと分かったことを入れた。文書だけ）。** 正は main のコード、PR #64 と PR #65 の本文、それぞれのコメントの順。足した文の印は「Q5b の実装で分かった（2026-12-07）。PR #64」か、PR #65 の実績。オーケストレーターが決めたものには、日付とその旨を添えた。§5.5、§5.7、§8、§9.2、§13.3 の Q4: 口の戻り値を「断ると決めたときは KindLost、決めるために要る state を読めないか書けないときは KindPrecondition」に直した（オーケストレーターの判断（2026-12-07）。PR #64 のレビューの C1）。§8: 口の中の順番（Q5b の前のオーケストレーターの判断）、stderr の文、口 (iii) の読み取りの確定した形、分かっている限り、ready の直後に終わった hub の読み。§7.1: 確認に失敗した要求の後も relay が動き続けることの読み。§3.2: 負の `RespawnWindow`、`MaxRespawns`。§12.1: 承認待ちの2つの行（関門）と、Q5b の2つの行の実績、試していない窓。§12.2、§12.4: op のモックの関門、偽 upstream の役のフラグ、子の終わりの見方。§13.1、§13.3: Q5b は merge 済み、触ったファイルの実績、Q5a と Q5b の節の「Q5b で」の文を済んだ形に。Q6 の行: Q5b の待ちが終わったこと。§14.2: Q5b の前と PR #64 の中でオーケストレーターが決めたことの一覧。§16: Q5a の「5 秒の窓」は直った、Q5b の分かっている限り、M3 のレビューの候補（state dir の中のファイルの読み取り）、`hub.log` の行の契約を Q5b のテストで固定したこと、関門で置き換えられるテスト（後の候補）。前からの文を書き換えたのは、§5.5 の擬似コードの2行、§13.3 の Q4 の2文、§12.4 の「待っている」の文（どれも前の版をその場に書いた）と、§9.2 の 1 の行（前の版は「運転中の起動し直しのときも）」で終わり、state の失敗を書いていなかった。足した部分に印を付けた）。§16 の「5 秒の窓」は取り消し線で残した。PR #66 の Codex の照らし合わせ（1回目）で、main のコードに合わせて直した: このときに足した文（§3.2、§7.1、§8、§12.1 の表の下、§12.2、§12.4、§14.2、§16）の範囲と条件を狭め、前からの文では、§8 の「引き換え」と K1b の細部の「全部が止まる」（条件を足した）、§8 の判断点 2 と §11.2 の 3 の「承認がもう一度出る」、§12.1 の冒頭の「exec と docker の両方」（例外を足した）、§12.1 の表の3行の頭（「もとの計画」）と `server/discover` の行、§16 の「そのたびに承認が出る」を直した（どれも前の版をその場に書いた）。あわせて、C4 と C5（§0、§10.4、§15.3）に、オーケストレーターが 2026-12-07 に決めたことを入れた（前の「決まっていない」は取り消し線で残した）。2回目の照らし合わせで、§8 の FIFO の項（`socket-path` を読む条件）、口の項（代わりの socket の hub を使う時）、判断点 2 の項（追加の `op read` がないこと）、§11.2 の 3（session の条件）、§12.2（モックが待つ前に見つける誤り、後片づけの終わりの条件）を狭め、前からの §8 の2文（「承認がもう一度出る」と「そのたびに承認ダイアログが出る」）を「出うる」にそろえた（前の版はその場に書いた）。
- **直し: 2026-12-07（Q6（PR #67）で README に入ったことの印を付けた。文書だけ）。** §15.2 と §15.3 の各行に、README のどの節に入ったか（§15.2 の 413 の行は一部だけ）と、このメモの「変える文」と main の README が違う点を1文で添え、§15 の頭、§13.1 と §13.3 の Q6 を merge 済みの形にし、§14.1 の末尾に、ユーザーの 2026-12-07 の決定（README §10 の9つの判断の行の末尾に、実装の後の正確な範囲への参照を足し、行の文は変えない）を1項目で足した。前からの文は書き換えていない（足しただけ）。続けて（オーケストレーターの判断（2026-12-07））、「Q6 が書く」「Q6 で」「README に書く」「M4 で確かめる」の形のまま残っていた箇所（§0.6 の U1、§0.8 の C3〜C6 と C8、§4.1、§10.4、§11.3、§13.2、§13.3 の R、§14.2、§14.3、§15.1、§16 の C6 の2か所、`git` の解決、key のゆれ、M4 への申し送り）に、main の `README.md` と `docs/manual-test.md` で確かめて、済んだことの印か、入っていないこと、形が違うことを添えた（M4 への申し送りは、`docs/manual-test.md` の §5 の項目と1件ずつ照らした）。§15.2 の 413 の行の印には、main の `docs/design/m1-hub.md` に前の実測の文が残っていることを足した。PR #69 の Codex の照らし合わせ（1回目）で、この回に足した印の文だけを、main の `docs/manual-test.md`、`README.md`、コードに合わせて直した（M4 への申し送りの #45、#46、#50〜#52 の条件、§14.3 の入った先と未測定の書き方、C4 の扱い、§13.1 と §13.3 の Q6）。
- **注: 2026-12-10（M4 の P5。`docs/design/m4-github-e2e.md` §0.7 の K7、K9。文書だけ）。** 元の文は変えずに、「**注（2026-12-10。M4 の P5）**」で始まる行だけを足した。M3 を未来形で書いた所に、M3 で入ったこと、決まったこと、扱わなかったことを、M3 の PR と README §10 の D の番号で添えた（M3 での扱いの一覧は `docs/design/m3-lifecycle.md` §0.4 の M2-1〜M2-24、PR の番号は同 §12.1）。§15.2 の 413 の行には、`docs/design/m1-hub.md` に注を足したことを添えた。§13〜§15 の PR と決定の記録、ほかの節を指すだけの文、役の名前として「M3 の `stop`」などと書いた文には足していない。
- 対の設計メモ: `docs/design/m2-owner-check.md`（D53 の listener の持ち主の確認。hub と upstream の側。M2 の最初の PR）。このメモはその中身を設計しない。2本の間の取り決めは §11。
- 前提: README §3〜§8、§10（D1〜D53）、§11、§12 の M2 と M3、§14、§15。`docs/design/m1-hub.md`（M2 への申し送りの全部）。`progress.md` §2、§4。`docs/host-protocol-probe.md`、`docs/investigation/m0-github-mcp-server.md`、`docs/test-doubles.md`、`docs/manual-test.md`。main（`5324d30`）のコード。
- 印: **【実測】** はこのメモの作業で試したこと（条件は §17）。**【読んだ】** はコード、文書、仕様を読んだだけのこと（出どころを添える）。**【推測】** は試しても読んでもいないこと。ほかの人の実測は、出どころを添えて「PR #37 のレビューの実測」「調査の実測（`docs/investigation/m1-hub-entry-refusals.md`。調査のワーカー1人の実測で、レビューは経ていない）」と書く。印のない細部は、合意済みの方針の範囲内でここで決めたもの（§0 の (A)）。**（B1 = L1）** などは、ユーザーが 2026-12-05 に決めたこと（§14.1）。**(A。レビューの後)** は、2026-12-05 の決定の差分のレビュー（PR #37 のコメント）の後に足した (A) で、まだレビューを経ていない。
- もう1本のメモの判断点は「もう1本の判断点 N（短い名前）」と書く。N は `m2-owner-check.md` の §10.1 の番号（判断点は 8 つ）。2026-12-05 にユーザーが全部を推奨どおりに決めた（§14.1 の後半の表）。よく出るのは、判断点 1（起動のときに確認が失敗したら。**(a) 止まるだけ**）、2（運転中に確認が失敗したら。**(a) 以後を断り、upstream を止め、hub も止まる**）、3（運転中の失敗の終了コード。**(a) 3 の意味を広げる**）、7（upstream の子の session。**(e) 子を `Setsid`（子だけの session）で起動する**）、8（darwin の `go vet` と lint を CI に。**(a) 足す**）。
- README と、このメモ以外の文書は、この PR では変えない。README に入れる変更（決定済み）は §15 に並べ、入れる PR を添える。

## 0. 対応表

もとの資料の項目を1行ずつ並べ、3つに分ける。**(A)** 合意済みの方針の範囲内で、このメモが決めた。**決定（2026-12-05）** ユーザーが決めた（前の版の (B)。§14.1 の番号と、選んだ案）。**(C)** MCP host の確認待ち（確認の何が決めるか、決まると変わる節）。「→」は、このメモの節。

### 0.1 README §12 の M2 の「着手の前に」

| # | 項目 | 分類 | 決めたこと、または問い |
|---|---|---|---|
| S1 | 各 host が使うプロトコルの版を先に確かめ、2026-07-28 のヘッダを作るかを決める（D14） | (C)、決定（B6 = I2）、README の変更 | 2026-12-04 の決定で、設計メモは先に書いた。2026-12-05 の決定（B6 = I2）で、確認に左右されない PR（W0、Q1、Q2、Q4）は確認の前に進め、`server/discover` を扱う Q3 は確認を待つ（この待ちは、2026-12-06 に確認の結果が出て終わった。§14.3）。確認で決まるのは `server/discover` に返す code と、ヘッダを作るか（§10）。**結果（2026-12-06）:** code は `-32601`、ヘッダは作らない（§10.3 の場合 2）。Q3 は merge 済み（PR #60。2026-12-07。§13.3 の Q3）。この行と D14 の文面の直しは §15 |
| S2 | 運転中に upstream が終わったときの relay と hub の動きの見直し（D26） | 決定（B2 = K1、上限は K1b） | hub は D26 のまま。relay は、要求が来たときに hub がいなければ、もう一度 hub を起動する（idle の終了（M3）と同じ経路）。session を持つ upstream では起動し直さない。運転中の起動し直しは key ごとに state dir で数え、10 分に 3 回まで（K1b）。上限が効かない場合（ゆっくり落ち続ける upstream、host の自動の起動し直し（C8））と、口 (iii)＋(iv)（§14.2）は §8 →§8 |
| S3 | listener の持ち主の確認（D53）の前提と細部 | もう1本のメモ | relay は hub を `Setsid` で起動する（(A) →§5.3。理由は README §6.2 の切り離しだけ）。もう1本の判断点 7 が (e)（upstream の子を自分の session で起動する）に決まったので、持ち主の確認の前提ではない。細部は `m2-owner-check.md`。要求は §11 |
| S4 | relay が hub の ready を待つ時間を §6.2 の式で決める | (A) | 式を hub の側の関数 `hub.StartBudget` に置き、relay は余裕 5 秒を足す。既定の docker で 140 秒、exec で 131 秒（持ち主の確認の 1 秒を含む）→§5.5 |
| S5 | relay が key を計算した config の内容を hub に渡す口 | (A) | 内容を hub の stdin（pipe）で渡し、sha256 を引数で渡して hub が照らし合わせる（`--config-stdin`、`--config-sha256`）→§5.2 |
| S6 | コンテナに key の label を足す | (A) | `mcp-repo-relay.key=<key>`。`hub.RunOptions.Key` から →§3.4 |
| S7 | hub の stderr を pipe ではなくファイル（`hub.log`）に向ける | (A) | stdout と stderr の両方を `hub.log`（追記、0600）に向ける。relay は、起動の失敗のときだけ、その回の WARN と ERROR と `mcp-repo-relay: ` の行を自分の stderr に写す →§5.3、§5.7 |
| S8 | hub の終了を待つとき、1 以外の 0 でない終了で残りを探す（D48）。1 を除くか | (A) | M2 の relay が「探す」のは socket の掃除と、残りうるものの案内まで。コンテナとプロセスを消すのは M3。1 も除かない（どの 0 でない終了でも socket を片づける。違うのは案内の文と、relay の終了コード（hub の 1 は relay の 1、ほかは 2））→§5.7 |
| S9 | `stop` と掃除（M3）は終了コードに頼らない方法で残りを探す | (A)（B1 = L1 の上で） | hub が lock を持ち続ける（B1 = L1）ので、「hub が生きているか」は lock で分かる。M3 の `stop` はこれを使える →§5.1、§16 |
| S10 | hub を止める側は、全体の上限を待ってから SIGKILL | (A) | relay が hub を止めるのは、自分が起動した hub が待つ時間を超えたときの SIGTERM だけ。SIGKILL は送らない →§5.5 |
| S11 | relay を子として起動するテストの harness は `raceexit.RequireNoReport`。relay の役には `GORACE` を渡さない（D42） | (A) | relay の stderr に加えて、切り離した hub の `hub.log` も渡す →§12.2 |
| S12 | hub が返した失敗と、途中で切れた応答を、host にどう返すか | (A) | relay が作る JSON-RPC の error の形を決めた（code -32603 と `data`）→§7 |
| S13 | relay の signal の扱い（`internal/cli` の入口で捕まえる。止まり方が違うなら hub の処理を流用しない） | (A) | relay の入口で捕まえる。1回目で穏やかに止まり（`DELETE` 自体の期限は 1 秒、入口は最大 1.5 秒待つ。送る条件は §16。前の版は「最大 1 秒」）、2回目ですぐ終わる。SIGPIPE は hub と同じ形で受ける →§9 |

### 0.2 README §12 の M2 の「relay が hub の応答を読むときの決まり」

| # | 項目 | 分類 | 決めたこと |
|---|---|---|---|
| R1 | hub の印は、ヘッダの `X-Relay-Error` からだけ読む。trailer は見ない | (A) | そのとおり →§7.1 |
| R2 | 印のない 400、431、501 は upstream のものとは限らない | (A) | 印のない 2xx 以外は、すべて「hub か upstream が受け付けなかった」として、HTTP の status だけを入れた error にする。本文は、同じ id への JSON-RPC の応答のときだけ素通し →§7.2 |
| R3 | health の 503 には印がない | (A) | relay は health を、`/mcp` とは別の関数で読む（status と JSON の `status`）→§5.4 |
| R4 | idle の接続が閉じる瞬間の POST の 502。relay の再試行か、hub の `idleConnTimeout` か | 決定（B4 = P1） | M2 では再試行しない（fail-loud）。M4 で本物の upstream で起きるかを見る。relay と hub の間の同じ問題は、hub が idle の接続を閉じないので、hub が止まる瞬間だけ（自動の `GetBody` で1バイトも書けなかった分は救われる）→§6.3、§7.5 |
| R5 | 413 `request_too_large` と 400 `bad_request`。知らない code は hub の失敗 | (A) | code ごとの扱いの表 →§7.1 |
| R6 | 200 の応答でも途中で終わりうる。`tools/call` は無条件に再試行しない | (A) | 応答が届く前に終わった本文は、その要求の失敗。再試行は「hub に要求を書き切れなかった」ときだけ →§7.3、§7.5 |
| R7 | 64 MiB を超える本文は relay が先に断る。hub への書き込みのエラーは「hub が受け付けなかった」 | (A) | 行の長さで断る（送らない）。書き切れなかったことは `httptrace` の `WroteRequest` で知る →§6.2、§7.5 |
| R8 | relay は、応答を待たずに本文を送り切る | (A) | Go の `http.Transport` のまま。本文は `bytes.Reader` で渡す。keep-alive を切らない（調査の結果。切ると hub の 503 と 413 が `EPIPE` に化けうる） →§6.3 |

### 0.3 README §12 の M2 の範囲の箇条書きと、完了条件

| # | 項目 | 分類 | 決めたこと |
|---|---|---|---|
| M1 | 持ち主の確認（M2 の最初の PR。hub を session leader として起動する前提） | もう1本のメモ | PR の順は §13（W0）。「session leader として起動する前提」は、もう1本の判断点 7 が (e) に決まったので、なくなった（§5.3） |
| M2 | repo root と key の計算、state dir、flock、hub の spawn と ready 待ち、stale の掃除 | (A)、ただし lock の持ち方は決定（B1 = L1） | →§4、§5 |
| M3 | macOS 固有の挙動を `scripts/test-darwin.sh` で確かめる。CI に macOS のランナーを足すか（D16） | (A) と決定（B5 = 足さない） | テストは §12.5。ランナーは足さない（ユーザーの決定。M2 では足さず、M5 の前にもう一度考える項目として残すのは、オーケストレーターの扱い。§14.2）。もう1本の判断点 8（darwin の vet と lint を Linux の CI に）は別の決定で、足す（もう1本の O0。§14.1） |
| M4 | stdio ⇔ Streamable HTTP の中継（`Mcp-Session-Id`、SSE の応答と通知の書き出し） | (A) | →§6 |
| M5 | 完了条件: 並列に N 個の relay で hub は1つ、全セッションで tool 呼び出しが成功。別の repo root で別の hub。config を変えると別の key。自動テストにする | (A) | →§12.1 |

### 0.4 `progress.md` §4 の「M2 で決める」

| # | 項目 | 分類 | 決めたこと、または問い |
|---|---|---|---|
| P1 | server 名とサブコマンド名の衝突 | 決定（B3 = N1） | 予約名にする（CLI の形は変えない）→§3.5 |
| P2 | `.golangci.yml` の `fmt.Fprint*` の errcheck 免除の見直し | (A) | 免除は残す（stderr の診断用）。relay の stdout への書き込みは `fmt` を使わず、専用の writer がエラーを見る（契約）→§6.5 |
| P3 | CI に macOS のランナーを足すか | 決定（B5 = 足さない） | 足さない（README §11-10 は閉じない。M5 の前にもう一度考える。オーケストレーターの扱い。§14.2）→§12.5、§14.1 |
| P4 | socket のパスの長さと配置（README §6.1） | (A) | state dir の下に収まらないときは、`$TMPDIR` の下の 0700 のフォルダに置き、選んだパスを state dir に記録する →§4.4 |
| P5 | D14 の確認の結果で、2026-07-28 のヘッダを作るか | (C) | →§10。**結果（2026-12-06）:** 作らない（§10.3 の場合 2） |

### 0.5 `docs/design/m1-hub.md` の M2 への申し送り

| # | 出どころ（M1 のメモ） | 項目 | 分類 | 決めたこと |
|---|---|---|---|---|
| H1 | §1 入口の行 | `--key`、detach、relay からの起動 | (A) | hub の引数に `--key`、`--config-stdin`、`--config-sha256`、`--lock-fd`（B1 = L1）を足す →§3.4。detach は §5.3 |
| H2 | §1 config の行、§11.2 の最後 | relay が key を計算した内容を hub に渡す口 | (A) | S5 と同じ |
| H3 | §1 socket の行、§6.4 | パスの決定、state dir、lock、stale の掃除 | (A) | →§4、§5 |
| H4 | §1 PATH の行、D29 | relay の側の解決（`git`） | (A) | `procenv.LookPath` で、relay の環境の PATH（`CleanPath` の後）だけで探す →§4.1 |
| H5 | §1 ログの行 | `hub.log`、`meta.json` | (A) | `hub.log` は M2。`meta.json` と `hub.pid` は M3（M2 は health の `pid` で足りる）→§4.3 |
| H6 | §1 label の行、§5、D50 | key の label | (A) | S6 と同じ。乱数の衝突（2^-32）は D50 のまま |
| H7 | §1 D14 の行、§6.2 の末尾 | `server/discover` の扱い。`Mcp-` のヘッダを hub が通すこと | (A) と (C) | relay が自分で答え、hub に送らない（D14）。code は (C) →§10。**結果（2026-12-06）:** code は `-32601` で確定（§10.2） |
| H8 | §4 の末尾、D31 | ready 待ちの時間の式 | (A) | S4 と同じ |
| H9 | §5.1、D52 | relay は ready の直後に `initialize` を送る見込み | もう1本のメモ | relay は、ready の後に最初の要求を待たずに送る（遅らせない）。窓はもう1本が閉じる →§11 |
| H10 | §6.2（trailer）、§6.3（印） | 印はヘッダからだけ。印のない 400、431、501。`OPTIONS *` の 200 | (A) | R1、R2。relay は `OPTIONS` を送らない |
| H11 | §6.3（F と G のレビュー、D51 の補足） | idle の接続の 502。1バイトも書けなかった場合の区別 | 決定（B4 = P1） | R4 と同じ |
| H12 | §6.3（D51） | 知らない code、200 の途中の終わり、本文を送り切る、予告なしの切断、64 MiB の 413 が届かない | (A) | R5〜R8 と同じ。予告なしの切断は §7.3 |
| H13 | §6.3 の止め方の表、D37 | hub が止まるまでの全体の上限を待つ側の根拠に | (A) | `hub.StopBudget` に置く →§5.5 |
| H14 | §6.4 | state dir は 0700。親より上は見ない | (A) | →§4.3 |
| H15 | §7（D48、D47）、§11.2（`log.Fatalf`） | 1 以外の 0 でない終了で残りを探す。1 も探すか | (A) | S8 と同じ |
| H16 | §7（D45）、PR #23 の申し送り | relay の止まり方と signal | (A) | S13 と同じ |
| H17 | §8（stderr が詰まる） | hub の stderr をファイルへ | (A) | S7 と同じ |
| H18 | §8（D42） | relay の役に `GORACE` を渡さない。harness は出力を見る | (A) | S11 と同じ |
| H19 | §10.1 の U8（D43） | 切り離した hub が SIGHUP を受けたらどうするか | M3 | M2 では変えない（新しい session の leader は制御端末を持たないので、端末からは来ない【推測。setsid の一般の振る舞い。§17 の E4 で確かめたのは sid と pgid だけ】）→§16 |
| H20 | §11.2（kill -9） | 残る upstream の掃除 | M3 | M2 は socket だけを片づける。kill -9 の後に次の relay が hub を起動し直すことは M2 で成り立つ →§5.6 |
| H21 | §11.2（上限を超えた後の接続） | 入口で断る応答（404、405、415、503）に `Connection: close` がない。本文を送り終えていないクライアントには応答が届かない | (A) と決定（B8 = H1） | 調査（`docs/investigation/m1-hub-entry-refusals.md`）の結果: 届かないのは、本文の途中で止まって応答を待つクライアントだけ。**(A):** relay は応答を待たずに本文を送り切り、keep-alive を切らないので、いまの hub でも全部届く（§6.3）。**決定（B8 = H1）:** hub は、本文のある要求を入口で断るときにだけ `Connection: close` を付ける（調査の報告の案 (b)。急がない。入れる PR は Q2）。README と M1 のメモの「`broken pipe` を受けることが多い」の文に条件を足す案は §15 |

### 0.6 README §11（未決事項）のうち M2 に関わるもの

| # | 項目 | 分類 | 決めたこと |
|---|---|---|---|
| U1 | §11-2 host ごとの起動時の cwd | (C)（M4） | relay は cwd から `git` で repo root を求め、`--root` で上書きできる。cwd が repo root にならない host の回避策（`--root ${workspaceFolder}` など）は確認の後に README に書く →§4.1、§10。→ Q6（PR #67。2026-12-07）は回避策を書いていない。README §5.1 の「host ごとの注意」の「cwd」に、repo root で開いたときは4つの host とも cwd がそのフォルダだったことと、サブフォルダと worktree はまだ確かめていない（§11-2。M4）ことを書いた（§15.3 の U1 の行） |
| U2 | §11-3 Go SDK を使う範囲 | (A) | relay は自前（`net/http` と行の読み書き）。SDK はテストだけ →§6 |
| U3 | §11-6 socket のパスの長さと配置 | (A) | P4 と同じ |
| U4 | §11-10 CI に macOS のランナー | 決定（B5 = 足さない） | P3 と同じ |
| U5 | §11-4 `op` を非対話の detach プロセスから起動したときの挙動 | M4 | M2 で初めて、hub が `Setsid` で切り離された（制御端末のない）形で `op` を起動する。承認ダイアログが出るかは M4（`docs/manual-test.md` の #13、#16）。制御端末がなくなるので、M1 のメモ §11.2 の「`op` が `/dev/tty` を開こうとして SIGTTIN で止まる」の見立ては変わりうる（端末がなければ `/dev/tty` を開けずに失敗する、が近い見込み【推測】）→§16 |

### 0.7 README §4.3、§4.4、§6.1〜§6.4、§8、§14.1 の relay の振る舞いのうち、形が決まっていないもの

| # | 出どころ | 項目 | 分類 | 決めたこと |
|---|---|---|---|---|
| A1 | §4.2、§4.3 | relay は flock を取り、hub が ready になったら lock を放す | 決定（B1 = L1） | lock を hub に引き渡し、hub が終わるまで持たせる（README の手順の変更）→§5.1 |
| A2 | §4.4 | `Mcp-Session-Id` を覚えて以後の要求に付ける | (A) | `initialize` の応答のヘッダから。404 の扱い →§6.4 |
| A3 | §6.1 | key は sha256 の「先頭16文字程度」 | (A) | 先頭 16 桁の16進（64 bit）→§4.2 |
| A4 | §6.1 | state dir の置き場所と、`hub.sock`、`hub.pid`、`hub.lock`、`hub.log`、`meta.json` | (A) | M2 で作るのは `hub.lock`、`hub.log`、`hub.sock`（または §4.4 の記録）、`start-failed`。`hub.pid` と `meta.json` は M3 →§4.3 |
| A5 | §6.1 | socket だけを `$TMPDIR` の下に置く場合 | (A) | P4 と同じ |
| A6 | §6.2 の 2 | health check の読み方 | (A) | R3 と同じ。`key` の一致も見る →§5.4 |
| A7 | §6.2 の 2 | stale の掃除と、`setsid` で detach、stdio を `/dev/null` と log へ | (A)（stdin は README と違う） | stdin は config を渡す pipe（S5）。stdout と stderr は `hub.log` →§5.3 |
| A8 | §6.2 の 3 | 待つ間、stderr に「1Password の承認待ち」と出す | (A) | 起動を始めたときに1行（承認が出うること、最大で待つ秒数）→§5.5 |
| A9 | §6.3 の最後 | hub が異常終了しても、次の relay が stale を検知して起動し直す | (A) | lock が空いていれば hub はいない →§5.6 |
| A10 | §6.4 | key の単位は `--show-toplevel`（worktree ごと） | (A) | そのとおり。realpath に通す →§4.1 |
| A11 | §8 | relay の CLI（`<name> [--root] [--config]`）と終了コード | (A) と決定（B3 = N1） | 形は README のまま。予約名は server 名にできない。終了コードは 0〜3 →§3.5、§9.2 |
| A12 | §4.2 | relay は secret を一切扱わない | (A) | relay は config を parse するが、値を出さず、secret を解決しない →§4.2 |
| A13 | §5.1 | PATH の補完 | M3 | M2 の relay は補わない（`git` は relay の環境の PATH で探す）→§16 |
| A14 | §6.2 の 3、§6.3 の最後 | hub の起動が失敗したとき、同じ hub を待っていたほかの relay をどうするか（全部を失敗で終わらせるか、それぞれが起動を試して承認ダイアログを最大 N 回出すか） | 決定（B7 = F1） | 全部を失敗で終わらせる（`start-failed` の記録）→§5.8 |
| A15 | §14.1 の「テストの書き方の制約」 | macOS では `t.TempDir()` のパスが長く、unix socket のパスの上限に当たりうるので、それもテストで確かめる（M2） | (A) | `XDG_STATE_HOME` を `t.TempDir()` の下にしたテストで、`hub.sock` が上限を超えて代わりの置き場所（§4.4）を通ることを、ふつうの経路として試す。収まる経路は、短いフォルダの別のテストで試す →§12.2 |

### 0.8 MCP host の確認（`docs/host-protocol-probe.md`）から来るもの

| # | 項目 | 分類 | 確認が決めること → 変わる節 |
|---|---|---|---|
| C1 | 最初のメッセージ（`initialize` か `server/discover` か）と、error の後に `initialize` に戻るか、どの code で | (C) | relay が `server/discover` に返す code（確認の前は、仮に `-32601` を置いていた）→§10.2。**結果（(A)。結果を反映（2026-12-06）。オーケストレーターの許可）:** Claude Code と Codex が `server/discover` を先に送り、`-32601` の後に同じプロセスで `initialize` に戻った。Cursor（IDE）と cursor-agent は `initialize` から始める。§10.3 の場合 2。code は `-32601` で確定（§10.1、§10.2） |
| C2 | どの code でも戻らない host があるか | (C)、場合 4 ならユーザーの判断（当たらなかった） | ヘッダを作る（D14 の変更）か、その host を外すか →§10.3。**結果（同）:** どの code でも戻らない host はない（Codex は、`-32022` では server を起動し直してから `initialize` で始める）。場合 4 ではないので、ユーザーの判断は要らない。ヘッダは作らない（§10.3） |
| C3 | host が起動の待ちをどこで打ち切るか（Codex の `startup_timeout_sec` は既定 10 秒【読んだ: probe の手順書 §4.2】。Claude Code は stdio の server の起動に 3 秒を超えると新しい版で接続しないことがある【読んだ: 手順書 §10。原文は未確認】） | (A) と (C) | **(A):** Codex の `startup_timeout_sec` を延ばす案内（150 以上）は、ドキュメントで分かっているので、確認を待たずに README §5.1 に書ける。**(C):** host が実際に打ち切るか、何秒か、ほかの host の値。案内に足すかが変わる。手順書では §4.9（結果の欄は §6.2 の 20）。probe に `--initialize-delay` が入り（PR #39）、それを使う手順は手順書の §4.9 に入った（PR #40。(A)。実装にそろえた（2026-12-06）。オーケストレーターの許可。前の版は「手順は手順書にまだない」。§10.4） →§10.4、§15。**結果（(A)。結果を反映（2026-12-06）。オーケストレーターの許可）:** 未測定（フラグの回は、まだ行っていない）。→ Codex の案内は **入れた（2026-12-07。Q6 = PR #67。README §5.1 の「host ごとの注意」の「起動の待ち」）**。ほかの host は、README に「まだ測っていない」と書いた（§15.3 の C3 の行） |
| C4 | Claude Code の「新しい版を尋ねるのを 7 日間省く」が relay に効くか | (C) | relay の動きは変えない見込み。README に注記するか →§10.4。**結果（同）:** 2.1.337 では、error を返してふつうに閉じた後（D）にも、運転中に server を止めた後（D2）にも、省かれなかった。~~README に注記するかは決まっていない（§10.4）~~ README には書かない（オーケストレーターが 2026-12-07 に決めた。§15.3）。→ 結果は、前から（2026-12-06 の host の確認の結果を書く PR で）README §10 の D14 にある。Q6（PR #67。2026-12-07）は、D14 の末尾の「§5.1 などに注記するかは、まだ決めていない」を、この決めたこと（§5.1 には注記しない）に直し、§5.1 には書いていない |
| C5 | Cursor に `type: "stdio"` が要るか | (C) | README §5.1 の例 →§15。**結果（同）:** `type` がなくても、Cursor（IDE）と cursor-agent は起動して握手した。~~README の例を変えるかは決まっていない（Q6 が書くときに扱う。§15.3）~~ Cursor の例に `"type": "stdio"` を書く（オーケストレーターが 2026-12-07 に決めた。§15.3）。→ **入れた（2026-12-07。Q6 = PR #67。README §5.1 の Cursor の例）** |
| C6 | host が渡す環境（Codex の `env_vars` など）。PATH が狭いか | (C)（PATH は M4） | hub の環境は最初に起動した relay の環境（README §5.1 の注意）。relay は変えない。`HOME`、`TMPDIR`、`XDG_STATE_HOME` が host ごとに違えば、state dir と socket の置き場所の決め方（§4.3、§4.4。Q1）を直すことがありうる（B6 = I2 に添えた但し書き。§14.1） →§4.3、§10.4。**結果（同）:** §10.4。state dir の決め方は変えず、README の注意に書く（Q6。オーケストレーターの判断（2026-12-06）。§14.2）。→ **書いた（2026-12-07。Q6 = PR #67。README §6.1 の「注意（host が渡す環境）」と、§5.1 の「host ごとの注意」の「環境」）** |
| C7 | host が relay を止める手順（stdin を閉じるか、signal か）と stderr の扱い | (C) | relay は両方に備える（§9）。確かめるのは、それで足りるか。手順書では §4.8（結果の欄は §6.2 の 14、19）。probe に `--linger` が入り（PR #39）、それを使う手順は手順書の §4.8 に入った（PR #40。(A)。実装にそろえた（2026-12-06）。オーケストレーターの許可。前の版は「手順は手順書にまだない」）。**結果（(A)。結果を反映（2026-12-06）。オーケストレーターの許可）:** 最初の動きだけ分かった（§10.4）。`--linger` の回は未測定 |
| C8 | 運転中に server（relay）が自分で終わったとき、host がそれを自動で起動し直すか（何回、どの間隔で。利用者の操作が要るか） | (C) | relay が運転中に終わる場面（§8 の上限に当たった、session を失った）で、利用者が何をすれば戻るかの案内と、K1b の上限が効かない場合の承認の回数（host が起動し直すたびに 1 回足される。B2 の決定に添えた限定。§14.1）が変わる。relay の動きは変わらない →§8、§10.4。手順書では §4.7（probe を手で止める手順。結果の欄は §6.2 の 17、18。PR #38）。probe に、relay の終わり方にそろえて自分で終わるフラグ（`--exit-after`、`--exit-on-tool-call`、`--exit-code`、`--exit-max`）が入り（PR #39）、それを使う手順は手順書の §4.7 の「自分で終わる回」に入った（PR #40。(A)。実装にそろえた（2026-12-06）。オーケストレーターの許可。前の版は「手順は手順書にまだない」。§16）。**結果（(A)。結果を反映（2026-12-06）。オーケストレーターの許可）:** 手で止める回だけ分かった（§10.4）。自分で終わる回は未測定。→ 戻し方の案内は **入れた（2026-12-07。Q6 = PR #67。README §5.1 の「host ごとの注意」の「運転中に relay が終わったとき」。手で止めた回の結果であることも書いた）**（§15.3 の C8 の行） |

### 0.9 集計

表の行は 80（2026-12-04 の直しで H21、A14、A15、C8 の4行を足した。2026-12-05 の直しでは行を足していない）。行に (C) が含まれれば (C)、(C) がなく決定が含まれれば決定として数えると、(A) 49 行、決定（2026-12-05）12 行（判断点は B1〜B8 の8つ。行は S2、R4、M2、M3、P1、P3、H11、H21、U4、A1、A11、A14）、(C) 12 行（項目は C1〜C8 の8つ。ほかに S1（B6 の決定も含む）、P5、H7、U1 がそれに当たる。C3 は (A) の部分を含む）、もう1本のメモに属するもの 3 行（S3、M1、H9）、M3 に回すもの 3 行（H19、H20、A13）、M4 に回すもの 1 行（U5）。(A) の 49 行のうち S9 は、B1 = L1 の上で決めたもの。B6 の決定は S1 の行に、B8 の決定は H21 の行に入っている。ユーザーの判断を待つ行は、もうない（(C) は host の確認待ち）。この集計は、host の確認（2026-12-06）の前のもので、数え直していない。確認の結果は §0.8 の各行と §10。

**注（2026-12-10。M4 の P5）:** M3 に回した行（H19、H20、A13）と、ほかの行の M3 の分（S2、S8、S9、H5、A4）の M3 での扱いは、`docs/design/m3-lifecycle.md` §0.4 にある。H19（切り離した hub の SIGHUP）は変えないと決まった（D86）。H20 と S8（残った upstream）は、消さずに知らせる形になった（D76。PR #74、#76、#77、#79）。A13（PATH の補完）は PR #73 で入った（D92）。H5 と A4 の `meta.json` は、`leftovers` と一緒に入り、`hub.pid` は作らない（PR #76、#77。D95）。S9 の `stop` と `ps` は lock を試す（`state.ProbeLock`。PR #76、#79、#80）。S2 の idle の終了は PR #75 で入った（D94）。

## 1. 範囲

| 項目 | M2 でやること | 後に送るもの |
|---|---|---|
| relay の入口 | `mcp-repo-relay <name> [--root <dir>] [--config <file>]`。予約名（B3 = N1） | `--share-worktrees`（README §6.4。v2 の候補） |
| repo root、key、state dir | §4 の全部。socket の置き場所の決め方 | `hub.pid`、`meta.json`（M3 の `ps`） |
| hub の起動と再利用 | lock の引き渡し（B1 = L1）、spawn（`Setsid` で切り離す、`hub.log`）、ready 待ち、stale な socket の片づけ、起動の失敗の扱い（B7 = F1。§5） | 残ったコンテナとプロセスの掃除（M3。key の label は M2 で付ける） |
| 中継 | stdio ⇔ Streamable HTTP（§6）、hub の失敗の見せ方（§7） | GET の SSE、途中で切れた SSE の再開（§6.7。必要になったら） |
| 運転中に hub が終わったとき | 要求が来たときに起動し直す（B2 = K1。上限は K1b と口 (iii)。§8） | idle timeout そのもの（M3）。hub が upstream を起動し直す形（K2。採らなかった案。§14.4） |
| signal と終了コード | relay の分（§9） | hub の watchdog、切り離した hub の SIGHUP（M3） |
| プロトコルの版（D14） | `server/discover` に relay が自分で答える。code は `-32601`（2026-12-06 の確認の結果で確定。§10.2） | ヘッダは作らない（2026-12-06 の C2 の結果。§10.3 の場合 2） |
| PATH | relay は補わない。`git` は relay の環境の PATH だけで探す | 補完（M3。D20） |
| `ps`、`stop`、`logs`、`doctor`、`init` | なし（いまの「not implemented yet」のまま） | M3、M4 |
| hub の側 | relay が使う口だけを足す（§3.4）。持ち主の確認はもう1本 | - |

**M2 で最低限要るもの（stale な socket と lock）:** stale な socket は、M2 の relay が片づける（lock が空いていて、socket に接続できないとき。§5.6）。lock は、プロセスが死ねば kernel が放す（§17 の【実測】）ので、stale な lock は起きない。hub が kill -9 されたときに、次の relay が hub を起動し直すこと（README の M3 の完了条件の後半）は、M2 の形で成り立つ。残った upstream（exec のプロセス、コンテナ）を消すのは M3。

**注（2026-12-10。M4 の P5）:** 上の表と段落の「M3」の分は、M3 で次のようになった（`docs/design/m3-lifecycle.md` §0.4）。残った upstream は、プログラムが消さず、知らせるだけにした（D76。M3 の完了条件も「消える」から「知らせる」に狭めた）。`meta.json` は入り、`hub.pid` は作らない（D95）。idle timeout は PR #75 で入った（D82、D84、D94）。hub の watchdog は作らず、切り離した hub の SIGHUP の扱いは変えない（D86）。PATH の補完は PR #73 で入った（D92）。`ps`、`stop`、`logs`、`doctor` は M3 で入った（PR #79、#80。D87〜D89、D96〜D98）。`init` は M4（`docs/design/m4-github-e2e.md` §2）。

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

M1 のメモ §2.2 と同じく、下の宣言は実装の PR が本体を書く。非公開の field は例。公開の名前、型、引数、戻り値は、変えるなら実装の前に報告する。**§3.1〜§3.4 の宣言は、一時 package に写して `go vet` が通ることを確かめた**【実測。§17 の E7。2026-12-05 の直しの後にもかけ直した】（直す前の版は、`relay.Error` に `Error()` がなく通らなかった。PR #37 のレビューの実測）。本体は書いていない。M1 の型（`RunOptions`、`Health` の既存の欄）は代わりの型で置き換えた。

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

// Reserved は予約名（B3 = N1。一覧は §3.5 の (A): ps、stop、logs、doctor、init、hub、version、help、run、relay、status）。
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

// ChooseFallbackSocket は、<TMPDIR か /tmp>/mcp-repo-relay-<uid>/<hash>.sock を選び、そのフォルダを 0700 で作って
// Lstat で確かめ（symlink でないフォルダ、自分の所有、group と other が 0。あれば作らずに同じ検査）、
// <Path>/socket-path に書く（0600、書き換えは rename で）。lock を持っている間だけ呼ぶ。limit に収まらなければエラー。
// <hash> は state dir のパス（Path）の hash の先頭 16 桁（§4.4。(A)。Q4 のレビューで分かった（2026-12-06）。オーケストレーターの許可）。
func (d *Dir) ChooseFallbackSocket(env []string, limit int) (string, error)

// RemoveStaleSocket は path が socket なら消す（Lstat。symlink や普通のファイルは消さずにエラー）。なければ何もしない。
func RemoveStaleSocket(path string) error

// Lock は hub.lock の flock（LOCK_EX）。hub.lock は誰も消さない（§5.1。消すと、次の relay が別のファイルの lock を取れてしまう）。
type Lock struct{ f *os.File }

// TryLock は LOCK_NB で取る。ほかが持っていれば ok=false（エラーではない）。
func (d *Dir) TryLock() (l *Lock, ok bool, err error)

// File は、hub に引き渡すための開いたファイル（exec.Cmd.ExtraFiles に入れる。B1 = L1。§5.1）。
func (l *Lock) File() *os.File

// Close は自分の fd を閉じる。hub に引き渡した後は、hub が持ち続けるので lock は残る。
func (l *Lock) Close() error

// MarkStartFailed は <Path>/start-failed に、起動の失敗を1行で書く（終了コードか "timeout" と時刻）。lock を持っている間だけ呼ぶ（B7 = F1。§5.8）。
// ClearStartFailed は消す。StartFailedSince は、記録の時刻（記録の1行に書いた時刻。ファイルの mtime ではない）が t 以後なら true と、その1行を返す。
// 読めない記録と、形の違う記録はエラーで、呼ぶ側は「起動し直さない」として扱う（(A)。Q1 のレビューで分かった（2026-12-06）。オーケストレーターの許可。§5.8）。
func (d *Dir) MarkStartFailed(what string) error
func (d *Dir) ClearStartFailed() error
func (d *Dir) StartFailedSince(t time.Time) (bool, string, error)

// RespawnsWithin は <Path>/respawns の記録（運転中の起動し直しの時刻。1行に1つ。B2 の K1b。§8）のうち、
// now から window の中の行の数を返す。時刻が now より後の行と、読めない行も、窓の中として数える。ファイルがなければ 0。
// RecordRespawn は now を1行足し、window より古い行を落として書き直す（書き換えは rename で）。
// 書き直すとき、読めない行は落として代わりに now の行を置き（数を減らさない）、未来の時刻の行は残す（§8。(A。レビューの後)）。
// どちらも lock を持っている間だけ呼ぶ。
func (d *Dir) RespawnsWithin(now time.Time, window time.Duration) (int, error)
func (d *Dir) RecordRespawn(now time.Time, window time.Duration) error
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
	RespawnWindow time.Duration // §8 の K1b の窓。0 なら 10 分
	MaxRespawns   int           // §8 の K1b。窓の中の運転中の起動し直しの上限（key ごと）。0 なら 3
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
- `Options` の誤り（`Dir` か `Config` が nil、`StartBudget` か `StopBudget` が 0 以下）は、何もせずに、固定の文の KindPrecondition で終わる（(A)。Q4 の実装で分かった（2026-12-06）。オーケストレーターの許可）。
- **負の `RespawnWindow`、`MaxRespawns`（Q5b の実装で分かった（2026-12-07）。PR #64）:** これも `Options` の誤りで、`Run` の入口で、stdin を読む前に、何も起動せずに、固定の文（`the relay was called wrongly: a negative ...`）の KindPrecondition で終わる（`internal/relay/relay.go` の `checkRespawnOptions`。テストは `TestRunRespawnOptions`）。既定になるのは 0 だけ（10 分、3 回。§8）。本番の cli は 0 を渡す（`internal/cli/relay.go` の非公開の変数 `respawnWindow`、`maxRespawns` は、本番では 0 のまま。変えるのはテストの relay の役だけで、役は負の値も入れられる。§12.1）。PR #64 の Codex のレビューの C5 を受けて足した形。

### 3.3 `internal/cli`

```go
// Run は stdin を受け取るように変える（relay が使う）。main は os.Stdin を渡す。
func Run(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int
```

- relay の入口（`runRelay`。§9）は、`args[0]` が予約名でもフラグでもなければ、それを server 名として扱う。いまの `default` の分岐を置き換える。
- relay の入口でやること（順番）: SIGPIPE を受ける（D46 と同じ形）、標準の `log` を中身を出さない writer に向ける（D34 と同じ形。relay の `http.Transport` が hub ごしに届いた upstream のバイト列を引用しうるため）、signal を捕まえる（§9.1）、フラグ、root、config の読み込みと `config.Parse`（誤りは relay が出して終了コード 1。hub を起動しない）、`state.Open`、`relay.Run`。
- 終了コードの対応は §9.2。
- **確定した形（Q5a の実装。PR #62。2026-12-07）:**
  - 入口（`runRelay`）の順番: SIGPIPE を受ける、stderr を1回だけ lock つきの writer で包む、標準の `log` をその writer に固定の1行を書く writer に向ける、SIGINT、SIGTERM、SIGHUP を捕まえる。その後、別の goroutine（`relayMain`）で、フラグ、repo root（`--root` か、`CleanPath` を通した PATH での `git rev-parse`）、config の読み込みと `config.Parse`（hub を求める前）、key、state dir、`relay.Run`。signal の扱いは §9.1、stderr は §9.3。
  - 相対の `--config` は、作業フォルダを前に付けるだけで、`..` を消さずに開く（`filepath.Abs` や `Join` で `link/..` を消すと、開くファイルが変わりうるため。`--root` の `state.ResolveRoot` と同じ。§4.2。PR #62 のレビューの I5）。
  - `cli.Run` の `stdin` は、hub のサブコマンドにも渡る（`runHub`）。`--config-stdin` は `os.Stdin` ではなく、この `stdin` を読む（§3.4。PR #62 のレビューの I6）。
  - `relay.Options.Env` には、cli が `os.Environ()` を渡す（nil だと hub の環境が空になるため。§5.3）。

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
// 起動のときの確認の失敗で hub の中で起動し直すことはない（もう1本の判断点 1 = (a)）ので、ready_timeout は1回分。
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
| `--lock-fd <n>` | relay が `hub.lock` の lock を引き渡す fd（B1 = L1。§5.1）。hub は、最初に（子を起動する前に）その fd に `syscall.CloseOnExec(n)` で close-on-exec を立て、`flock(n, LOCK_EX\|LOCK_NB)` が通ることを確かめる（relay と同じ開いたファイルの記述なら通る【PR #37 のレビュー（2回目）の実測: Linux と macOS】）。**この検査で見分けられるのは、fd が開いていないこと（`EBADF`）と、同じ lock のファイルの別の記述であること（`EWOULDBLOCK`）だけ**で、どちらも終了コード 1。関係のない、lock されていないファイルの fd では `flock` が通ってしまう（同じ実測）ので、**「渡された fd が `hub.lock` の、relay が lock した記述である」ことは検査せず、relay の決まり（relay は `TryLock` で取った `hub.lock` の記述を fd 3 に渡す。§5.1）として守る**（見分けるには、hub に lock のパスを渡して `fstat` の dev と ino を比べる口が要る。M2 では足さない）。`*os.File` は作らない（GC の finalizer が閉じることを避けるため。プロセスが終わるまで fd は閉じない） |

- `--config-stdin` の読み込みと digest の照らし合わせは cli が行い、`RunOptions.ConfigData` に渡す（`hub.Run` は検証済みの内容を受け取る）。
- 前景で動かす hub（M1 の形）は、これらのフラグなしで、いままでどおり動く。

### 3.5 server 名と CLI の形（B3 = N1）

- 決定（B3 = N1）: サブコマンドの名前を予約名にする。CLI の形は README §8 のまま（`mcp-repo-relay <name>`）。`state.Reserved` の名前は server 名にできない（`mcp-repo-relay stop` は `stop` サブコマンドになる）。
- (A)（このメモが決めた細部）: 予約名には、いまのサブコマンド（`ps`、`stop`、`logs`、`doctor`、`init`、`hub`、`version`、`help`）に加えて、将来の候補（`run`、`relay`、`status`）を先に入れておく（後からサブコマンドを足しても、既存の名前を壊しにくい）。`-` で始まる名前は形の検査で断る。
- 予約名の `.toml` を置いても、relay からは使えない。M4 の `init` が予約名を作らないこと、M3 の `doctor` が `.config/mcp-repo-relay/` の予約名を警告すること、README §5.2 と §8 に予約名を書くことを申し送る。
  - **注（2026-12-10。M4 の P5）:** `doctor` の分は M3 で入った（PR #79。`docs/design/m3-lifecycle.md` §0.4 の M2-21、§7.5）。README の分は Q6（PR #67。D65）で入った。
- 採らなかった案（N2、N3）は §14.4。

## 4. repo root、key、state dir、socket のパス

### 4.1 repo root

- `--root <dir>` があれば `state.ResolveRoot(dir)`。なければ、relay の cwd で `state.RepoRoot`（`git rev-parse --show-toplevel`、期限 10 秒）。git worktree では worktree の root になる（README §6.4。worktree ごとに別の hub）。
- `git` は、relay が受け取った環境の PATH を `procenv.CleanPath` に通したものだけで探す（D29 の relay の分。空と相対の要素は使わない。cwd の `git` を拾わない）。見つからなければ「`git` が PATH にない。`--root` を使う」の案内で終了コード 1。PATH は補わない（M3。D20）。
  - **注（2026-12-10。M4 の P5）:** PATH の補完は M3 で入った（PR #73。D92）。relay は、入口で補った環境の PATH で `git` を探す。補うフォルダは末尾に足すので、狭い PATH に `/usr/bin/git` があれば、そちらが先（`docs/design/m3-lifecycle.md` §0.4 の M2-7、§8.2）。
- 結果は `filepath.EvalSymlinks` で realpath にする（README §6.1 の `realpath(repo root)`。macOS の `/var` → `/private/var` などで key が分かれないように）。
- 理由: README §4.2 の決まり（`git rev-parse --show-toplevel`）のまま。`.git` を自分で上にたどる案は、`GIT_DIR` や `safe.directory`、submodule の扱いを自前で真似ることになるので採らない。
- テストは本物の `git` を使わない。偽の `git`（`internal/testutil/fakegit`。Q5a の cli のテストも使うので、package 専用にしない。`rev-parse --show-toplevel` にだけ、`FAKE_GIT_TOPLEVEL` の値を出す sh のスクリプト。ほかの引数は終了コード 64）を PATH の先頭に置き、実行の前に解決先を確かめる（opmock の `RequireFirstInPath` と同じ考え）。本物の `git` での確認（worktree、submodule、`/usr/bin/git` の Command Line Tools の案内が出る Mac）は M4 の手動の確認に足す（§16）。→ 足した（2026-12-07。Q6 = PR #67。`docs/manual-test.md` の §5 の #47 と #49）。

### 4.2 config と key

- config のパスは `--config` があればそれ（絶対パスにする）、なければ `<root>/.config/mcp-repo-relay/<name>.toml`。
- relay は config を最大 1 MiB まで読み（`state.ReadConfig`）、`config.Parse(data, path)` を通す。誤りは `*config.Error` の文言を行ごとに `mcp-repo-relay: ` を付けて stderr に出し、終了コード 1（hub を起動しない。承認ダイアログより前に直せる誤りを出す、の延長）。relay が parse の結果から読むのは `Upstream.Kind` と `Upstream.ReadyTimeout` だけ（待つ時間の計算。§5.5）。
- key は `state.Key(root, name, data)`（sha256 の先頭 16 桁の16進。64 bit）。config の内容（読んだバイト列そのもの。parse の後の値ではない）が key に入るので、空白やコメントの編集でも別の key になる（README §6.1 のとおり）。
- 名前に予約名や形の誤りがあれば終了コード 1（§3.5）。
- 理由（16 桁）: README の「先頭16文字程度」。state dir のパスを短く保ち（§4.4）、衝突は 2^-64 で無視できる。

### 4.3 state dir

- `<Home>/mcp-repo-relay/<key>/`。`Home` は `XDG_STATE_HOME`（絶対パスのとき）か `<HOME>/.local/state`（README §6.1）。どちらも relay が受け取った環境から読む。
- **host の確認（C6）しだいで直しうること（B6 = I2 に添えた但し書き。§14.1）:** この決め方は、host が relay に渡す環境に依る。host ごとに `HOME`、`XDG_STATE_HOME`、`TMPDIR` が違う（または欠ける）と分かれば、state dir と socket の置き場所（§4.4）の決め方を直すことがありうる（同じ key で hub が分かれる。§16 の危険）。Q1 は確認の前に進めるので、そのときは小さな手戻りになる。`state` の作り（§3.1 の宣言、lock、mode の検査）は変わらない見込み【推測】。
- `state.Open` がなければ 0700 で作る。あれば、自分の所有で group と other のビットが 0 であることを確かめ、違えばエラー（終了コード 1。chmod で直さない。fail-loud）。hub の socket の親フォルダの検査（D33）と同じ規則なので、state dir の下の socket は hub の検査を通る。
- M2 で置くもの:

| ファイル | 誰が | 内容 |
|---|---|---|
| `hub.lock` | relay が作り、hub に引き渡す（hub が終わるまで持ち続ける。B1 = L1）。**誰も消さない**（§5.1） | flock（§5.1） |
| `hub.log` | relay が開いて（追記、0600）、hub の stdout と stderr に渡す | hub のログ（M1 の形。upstream の出力は伏せた後） |
| `hub.sock` | hub（`ListenUnix`）。stale なら relay が消す | socket（§4.4） |
| `socket-path` | relay（lock を持っている間だけ） | §4.4 の代わりの置き場所を使うときだけ。socket のパス1行 |
| `start-failed` | relay（lock を持っている間だけ） | 起動の失敗の記録（B7 = F1。§5.8） |
| `respawns` | relay（lock を持っている間だけ） | 運転中の起動し直しの時刻（B2 の K1b。§8） |

- `hub.pid` と `meta.json`（README §6.1）は M2 では作らない。M2 の relay は、生きているかを lock で（B1 = L1）、pid を health の `pid` で知る。M3 の `ps` と `stop` で要るなら、そのときに足す（§16）。
  - **注（2026-12-10。M4 の P5）:** M3 で、記録は `meta.json`（いまの hub）と `leftovers`（持ち越し）の別のファイルになり、`hub.pid` は作らない形に決まった（D95。PR #76、#77）。記録を書くのは、state dir と結びつけた hub だけ（D93）。
- `hub.log` は、M2 では大きさの上限も回転もない（M3 の `logs`。§16）。
  - **注（2026-12-10。M4 の P5）:** M3 でも回転は入れていない。`ps` と `doctor` が大きさを出す（D78。PR #79）。回転は、M4 で本物の upstream のログの量を測ってから決める（D78。`docs/design/m4-github-e2e.md` §6.1）。`logs` は M3 で入った（PR #79。D88、D89）。

### 4.4 socket のパス

- まず `<state dir>/hub.sock`。この長さは `HOME` の長さに依る（`/Users/<user>/.local/state/mcp-repo-relay/<16 桁>/hub.sock` は、ユーザー名が 8 文字で 69 バイト）。macOS の上限 103 バイト、Linux の 107 バイト（M1 の §6.4 の実測）に収まれば、これを使う。
- 収まらないとき（`HOME` か `XDG_STATE_HOME` が深い）は、`<TMPDIR か /tmp>/mcp-repo-relay-<uid>/<hash>.sock`（README §6.1 の「`$TMPDIR` の下に作った 0700 のフォルダ」）。`<hash>` は、`sha256("fallback-socket" + "\0" + state dir のパス)`（`Dir.Path`。key を含む絶対パス）の先頭 16 桁の16進。key だけで決めると、同じ key を別の state dir で使う2つの環境（`XDG_STATE_HOME` が違う、など）で、lock と記録は別なのに socket のパスだけが重なる。長さは `<key>.sock` と同じなので、上限の計算は変わらない（(A)。Q4 のレビューで分かった（2026-12-06）。オーケストレーターの許可。README §10 の D75）。フォルダは relay が 0700 で作り、**`Lstat` で**、symlink でないフォルダで、自分の所有で、group と other が 0 であることを確かめる（ほかのユーザーが先に作っていれば、エラーで止まる。漏れではなく DoS。§16）。`Stat`（symlink をたどる）にしない理由: Linux の `/tmp` で、ほかのユーザーが `mcp-repo-relay-<uid>` を、被害者自身の 0700 のフォルダへの symlink として先に作ると、`Stat` の検査は通り、後で symlink を差し替えて、`socket-path` の記録を読んだ relay を偽の hub につながせうる（token は relay にないが、要求を読まれ、応答を偽られる）【推測。PR #37 のレビューの指摘。試していない】。記録を読むたびにも同じ検査をする（§3.1 の `SocketPath`）。macOS の `TMPDIR` は利用者ごとの 0700 のフォルダなので、当たらない。Linux で `TMPDIR` がないときの `/tmp` の直下には置かない（D33 の注意）。採らない案: Linux で `XDG_RUNTIME_DIR`（`/run/user/<uid>`。0700 で短い）を `TMPDIR` より先に使う（README §6.1 の「`$TMPDIR` の下」の変更になる。`Lstat` の検査で足りる）。
- **選んだパスは `<state dir>/socket-path` に記録する**（hub を起動する relay が、lock を持っている間に書く）。ほかの relay は、`hub.sock` が収まらないときは、自分で `TMPDIR` から計算せず、この記録を読む。理由: host ごとに渡す環境が違いうる（GUI の host と端末で `TMPDIR` が違う、など）ので、各 relay が自分の環境から計算すると、lock は同じ（state dir は同じ）なのに socket のパスが違い、hub が生きているのに health が答えない状態になる。`hub.sock` が収まるかどうかは state dir のパスだけで決まるので、同じ state dir を使う relay の間で食い違わない。
- 記録のパスが上限に収まらない、または `/` で始まらないときはエラー（終了コード 1）。記録が古い（hub がいない）ときは、lock を取った relay が選び直して書き直す。
- `TMPDIR` の下でも収まらなければ、終了コード 1 と「`XDG_STATE_HOME` か `TMPDIR` を短くする」の案内。
- `mcp-repo-relay-<uid>` より上のフォルダにも、state home とその上と同じ検査（ほかのユーザーが途中の名前を差し替えられる置き場所を断る。sticky の `/tmp` と macOS の `TMPDIR` は通る）をする。選ぶとき（作る前と後）と、記録を読むときの両方で、断るときは同じ固定の案内（`chmod g-w`、`chmod go-w`）を出し、記録の中身は引用しない（オーケストレーターの許可（2026-12-06）。PR #44 の Codex の確認の 2）。

## 5. 起動と再利用

### 5.1 lock の持ち方（B1 = L1）

README §4.3、§6.2 の形（L2。採らなかった案。§14.4）は、relay が lock を取り、hub を起動し、ready を待ち、lock を放す。決定（B1 = L1。2026-12-05）は、**lock を hub に引き渡し、hub が終わるまで持たせる**。lock は「起動の排他」だけでなく「この key の hub が生きている（起動中か、動いているか、止まる途中）」の印になる。

L1 の手順:

1. relay は `hub.lock` を `LOCK_NB` で取る。取れたら、この key の hub は1つも生きていない（kernel は、持ち主が死ねば lock を放す【実測】）。
2. hub を起動するとき、lock のファイルを `ExtraFiles` で hub の fd 3 に渡す（`--lock-fd 3`）。flock は開いたファイルの記述（open file description）に付くので、relay の fd と hub の fd 3 は同じ lock を共有する【実測】。
3. relay は、hub が ready になるか、起動に失敗したと分かる（§5.7）まで、自分の fd を閉じない（その間に、失敗の記録（§5.8）を書くため）。ready になったら閉じる。hub の fd が残るので、lock は hub が終わるまで持たれたまま【実測】。
4. hub は、最初に fd 3 に close-on-exec を立てる。立てないと、hub が起動した upstream（とその子孫）が fd を継ぎ、hub が kill -9 されても lock が放されない【実測: 立てないと、hub を SIGKILL した後も孫が lock を持ち続けた。立てると、hub の SIGKILL で放された。Linux と macOS】。
5. 取れなかったら、この key の hub がどこかで生きている。relay は health を見ながら待つ（§5.5）。

L1 で得るもの:
- relay が起動の途中で終わっても（host の起動の待ちの打ち切り。Codex は既定 10 秒（C3））、hub は lock を持ったまま起動を続ける。次の relay は lock が取れないので、もう1つ hub を起動せず、その hub の ready を待って使う。**承認ダイアログが二重に出ない**（L2 では二重に出うる。§14.4）。
- stale の判定が、socket への接続の成否に頼らずに済む（lock が取れれば、socket は必ず stale。消してよい）。
- M3 の `stop` と `ps` は、lock を `LOCK_NB` で試すだけで「生きているか」が分かる（終了コードに頼らない方法。README §12 の M2 の申し送り。S9）。
  - **注（2026-12-10。M4 の P5）:** M3 で入った。運用コマンドは、lock のファイルを作らずに試す（`state.ProbeLock`。PR #76）。`ps` と `doctor` は PR #79、`stop` は PR #80 で入った。`stop` が、`/_relay/stop` を受けた hub（202 の答えの pid）の終わりを確かめたとするのは、2つの場合: lock が空いたとき（D93、D96）と、health に別の pid が答え、202 の答えの pid がもうないとき（`internal/ops/stop.go` の `watchStop`）。

**決まり: `hub.lock` は誰も消さない**（relay、hub、M3 の `stop`、掃除、`doctor`）。消すと、hub が fd 3 で古いファイルの lock を持っている間に、次の relay が同じパスに新しいファイルを開いて lock を取れてしまい、L1 の保証（承認が二重に出ない、取れたら stale）が崩れる（PR #37 のレビューの実測: Linux と macOS で、消した後に新しい relay が lock を取れた）。state dir ごと消すのは、lock が取れたとき（hub がいないとき）だけ。

L1 の引き換え:
- hub に `--lock-fd` の口が増え、close-on-exec を忘れると上の 4 の失敗（relay が待つ時間を使い切ってから、エラーで止まる。fail-loud だが、利用者は hub が死んでいるのに使えない）。テストで、upstream の役が fd 3 を持っていないことを確かめる（§12.3）。
- README §4.3 の図と §6.2 の手順を書き換える（§15）。

### 5.2 config を hub に渡す口

- relay は、hub を `hub --config <path> --config-stdin --config-sha256 <hex> --name <name> --key <key> --socket <path> --lock-fd 3` で起動し、hub の stdin（pipe）に、key の計算に使った内容をそのまま書いて閉じる（`exec.Cmd.Stdin` に `os.Pipe` の読む側を渡し、relay が書く側に上限つきで書く。§5.5 の config の書き込み。(A)。PR #52 の Codex のレビューで分かった（2026-12-06）。オーケストレーターの許可。前の版は `bytes.Reader`）。hub（cli）は EOF まで読み、sha256 を照らし合わせてから `RunOptions.ConfigData` に渡す（§3.4）。
- 理由: README §12 の「内容を渡す口」のまま。hub が読む内容は、relay が key を計算した内容と、必ず同じになる（間に編集が入っても）。relay が書いている途中で死んでも、hub は digest が合わないので、途中までの config で起動しない。
- 採らなかった案: hub がファイルを読み、digest だけを照らし合わせる。digest が違えば終了コード 1 にする。作りは小さいが、編集と起動が重なると起動が失敗する（利用者は host で server を起動し直す）。README の文言（内容を渡す）からも外れる。
- 引き換え: README §6.2 の「stdio は `/dev/null` と log へ」の stdin が pipe になる（hub は config を読んだら stdin を使わない）。§15 に案。
- 別の手（PR #37 のレビューの案。手段の選択で、どちらでも成り立つ）: config を `ExtraFiles` の別の fd（4）の pipe で渡し、stdin は `/dev/null` のまま（README §6.2 の文のまま）。引き換えは、hub の引数に fd の番号がもう1つ増えること。このメモは stdin を推す（hub の前景の使い方（`--config-stdin` を手で試す）でも同じ口になり、fd の番号を管理しなくてよい）。

### 5.3 hub の起動（spawn）

- コマンドは `HubCommand`（既定は `[os.Executable(), "hub"]`）に §5.2 の引数を足したもの。cwd は repo root（exec の upstream の cwd もここになる。M1 のメモ §2.1 の「M2 以降は repo root」）。環境は `Options.Env` そのまま（cli は `os.Environ()`。hub は M1 のとおり `CleanPath` に通す）。**注（2026-12-23）:** `PWD` だけは例外で、`Options.Root` に揃える（あれば置き換え、なければ足す。PR #102。README §10 の D110）。
- `SysProcAttr{Setsid: true}`: hub は新しい session の leader になり、制御端末を持たない【実測: 子の sid と pgid が自分の pid になる。Linux と macOS】。**理由は切り離しだけ**（README §6.2 の「`setsid` で detach」）: host の端末や process group への signal は hub に届かない（D43 の SIGHUP は、端末からは来ない）。relay が終わっても hub は動き続ける。
  - 持ち主の確認（D53）の前提ではない。もう1本の判断点 7 が (e)（hub が upstream の子を `Setsid`（子だけの session）で起動する）に決まり、守りの境界は upstream の子の session になった。hub が session leader であることは、確認の前提でなくなった（もう1本の §1.2、§7。前提にする形（(a)〜(c)）に伴うものは、採らなかった案。§14.4）。
- stdin は §5.2 の pipe、stdout と stderr は `hub.log`（`O_WRONLY|O_APPEND|O_CREATE`、0600）の `*os.File`。`*os.File` なので Go は pipe を作らずに fd を直接渡す。relay が終わっても、hub のログは失われず、読まれずに詰まることもない（M1 のメモ §8 の申し送り）。
- relay の stdin と stdout（host との pipe）は hub に継がれない（Go は close-on-exec の立った fd を継がせない。立っていない fd には、下の1文のとおり起動の前に立てる。(A)。Q4 のレビューで分かった（2026-12-06）。オーケストレーターの許可）。relay が終われば、hub が生きていても host は relay の stdout の EOF を見る【実測: 切り離した子を残して親が終わると、host の役は約 200ms（親の寿命）で EOF を読んだ。Linux と macOS】。
  - relay は、hub を起動する直前に、自分の 3 以上の fd のすべてに close-on-exec を立てる（Go は close-on-exec のない fd を子に継がせるので、host から close-on-exec なしで継いだ fd が hub に渡らないように。hub が受けるのは 0〜2 と、`ExtraFiles` で渡す lock だけ）（(A)。PR #52 の Codex のレビューで分かった（2026-12-06）。オーケストレーターの許可）。
  - **fd の一覧は、名前だけを読む（F1。Q5a の PR #62 のコミット `6b0610b` で直した Q4 の不具合。2026-12-07。オーケストレーターの許可）:** `closeOnExec` は、`/proc/self/fd`（読めなければ `/dev/fd`）を `os.Open` と `Readdirnames(-1)`（`readDirNames`）で読み、項目ごとの stat をしない。前は `os.ReadDir` で読んでいた。darwin の `/dev/fd` の項目には種類がないので、`os.ReadDir` は名前ごとに `lstat` を呼び、一覧を取ってから `lstat` までの間にほかの goroutine が閉じた fd で `EBADF`（「ない」ではない）を受けて、一覧の全体が失敗していた。relay は KindPrecondition（「cannot list the open descriptors of the relay to start the hub」）で終わり、待っていた要求は `hub_unavailable` を受けた。Linux の `/proc/self/fd` は種類を返すので、`lstat` を呼ばず、起きない。一覧を取った後に閉じられた fd は、`syscall.CloseOnExec` が誤りを無視するか、Go が新しく開いた fd（もとから close-on-exec が立っている）に立てるだけで、前と同じに扱える（PR #62 の本文の F1）。回帰のテストは `internal/relay` の `TestCloseOnExecWhileClosing`。数字は §17。
- relay は、自分が起動した hub を goroutine で `Wait` し、終了コードを受け取る（relay が生きている間だけ。setsid した子の終了コードも親が受け取れる【実測】）。relay が先に終われば、hub は init（launchd）の子になり、そちらが回収する。二重 fork はしない。
- spawn の直前に、`hub.log` の大きさを控える（§5.7 で、その回の行だけを読むため）。

### 5.4 health の読み方

- `GET /_relay/health` を socket に送る（1回 1 秒の期限。`/mcp` とは別の関数）。
- **使える:** 200、JSON の `status` が `ok`、`key` が自分の key と同じ。
- **待つ:** 接続できない（ENOENT、ECONNREFUSED）、503（`stopping`、`upstream_exited`。印はない。M1 のメモ §6.1）、期限切れ。
- **止まる（終了コード 1）:** 200 か 503 で、`key` が自分の key と違う（空も含む）。ほかの key の hub、または前景で動かした hub が、このパスで listen している。socket は消さない。
- 本文は 4 KiB まで読む。JSON でなければ「待つ」と同じに扱い、期限まで待つ（壊れた応答で止まらない）。
- リダイレクトはたどらず、最初の応答で判断する（3xx は「待つ」）。本文が 4 KiB を超えれば、先頭が正しい JSON でも「待つ」と同じに扱う（(A)。Q4 のレビューで分かった（2026-12-06）。オーケストレーターの許可）。

### 5.5 待つ時間と、待ち方

- 上限 `StartBudget` は `hub.StartBudget(cfg) + 5s`（cli が計算して渡す）。`hub.StartBudget` は README §6.2 の式（docker の `image inspect` 10 秒 + secret の解決 90 秒 + `op` を止めて戻るまで 5 秒 + `ready_timeout`。exec は `image inspect` がなく、持ち主の確認の `upstream.OwnerCheckBudget` 1 秒を足す（§11））。既定の `ready_timeout`（30 秒）で、**docker は 140 秒、exec は 131 秒**（もう1本の判断点 1 = (a) で、hub の中で起動し直さないので、`ready_timeout` は1回分）。余裕の 5 秒は、hub のプロセスの起動と、config の読み込みと、socket の listen の分。
- 待ち方（ループ。100ms おき）:

```
t0 = いま、期限 = t0 + StartBudget
loop:
  socket のパスを決め直す（hub.sock が収まらないなら、毎回 socket-path の記録を読み直す。§3.1 の SocketPath）
  health が「使える」 → つなぐ（自分が起動した hub なら、失敗の記録を消し、自分の lock の fd を閉じる）
  自分が起動した hub が終わった → §5.7
  自分が起動した hub がない:
    TryLock が取れた:
      start-failed が t0 以後 → lock を放し、終わる（B7 = F1。記録の終了コードが 1 なら KindPrecondition、ほかは KindStart。§5.8）
      health をもう一度見る。使えれば lock を放してつなぐ
      起動してよいかを差し込み口に聞く（運転中の起動し直しなら、§8 の session、口 (iii)、上限の順。Q5b。最初の起動では何もしない）（前の版は「§8 の口 (iii) と上限」。Q5b の実装（PR #64）で session を足した）
        だめ → lock を放し、start-failed を書かず、socket も消さずに、口が返した *Error で終わる（断ると決めたときは KindLost、決めるために要る state（hub.log、respawns）を読めない、書けないときは KindPrecondition。§8）（前の版は「口が返した KindLost で終わる」。Kind の分け方は、オーケストレーターが 2026-12-07 に決めた。PR #64 のレビューの C1）
      socket のパスを決め（代わりの socket を選び直したら、もう一度見る。§5.6）、stale な socket（と、古い記録の先）を消し、hub を起動する（§5.3）。期限 = 起動の時刻 + StartBudget（(A)。実装にそろえた（2026-12-06）。オーケストレーターの許可。前の版は「stale な socket を消し、socket のパスを決め」の順で書いていた。`internal/relay/start.go` の `underLock`）
      config を hub の stdin に書き切る（ctx を見ない。上限つき）
    取れない → 待つ（ほかの hub が起動中か、止まる途中）
  いま >= 期限 → 時間切れ（下）。期限の後は、新しい問い合わせを始めず、lock を取らず、起動しない（(A)。Q4 のレビューで分かった（2026-12-06）。オーケストレーターの許可）
```

- **期限の決まり（(A)。Q4 のレビューで分かった（2026-12-06）。オーケストレーターの許可）:** 期限は待つのをやめる時点で、期限の前に始めた health の問い合わせが期限をまたいで「使える」と答えたら、それを使う（lock の前でも、lock の中でも同じ。lock の中の問い合わせは、期限の前に lock を取ったときだけ始まる）。lock の中の問い合わせは、残りの時間で短くせず 1 秒のまま（短く切ると、答えの遅い socket を stale と取り違えうる）、期限は差し込み口の前と、hub を起動する直前に見る。ループの先頭の問い合わせ（lock を取る前の既知のパスと、自分が起動した hub の socket）は、1 秒と残りの時間の短いほうで切る（(A)。実装にそろえた（2026-12-06）。オーケストレーターの許可。前の版はこれらの問い合わせの長さを書いていなかった。`internal/relay/start.go` の `start` の `lookTimeout`）。
- **既知のパスと、選んだ代わりの socket（(A)。Q4 のレビューで分かった（2026-12-06）。オーケストレーターの許可）:** lock の中で、記録や `hub.sock` の既知のパスに「使える」hub がいれば、それを使う（擬似コードの「health をもう一度見る」）。代わりの socket を選び直したときは、古い記録と同じパスでも、選んだ後にもう一度見て、既知のパスと同じに読む（「使える」なら使い、それ以外で何かがいれば止まる。(A)。fallback の名前の PR で決めた（2026-12-06）。オーケストレーターの許可。§5.6）。
- 擬似コードの「差し込み口に聞く」の2行は (A。レビューの後)。口の位置、だめなときの終わり方、既定（nil なら起動してよい）は §13.3 の Q4。
- **期限の起点（(A)。Q4 の実装で分かった（2026-12-06）。オーケストレーターの許可）:** 自分の hub がない間の期限は t0 + StartBudget で、自分で起動したら「起動の時刻 + StartBudget」に置き直す（止まる途中の古い hub を待った後でも、自分の hub に StartBudget の全部を与えるため。§8 の待ちの見積もりと合う）。`start-failed` と比べる t0 は変えない。
- **config の書き込み（(A)。Q4 の実装で分かった（2026-12-06）。オーケストレーターの許可）:** config は、hub を起動した直後に `ctx` を見ずに書き切ってから待つ（取り消しの直後に relay が終わると、途中で切れた config で hub が 1 で終わり、記録する者がいなくなるため）。上限（5 秒）を超えたか書き込みが失敗したら時間切れと同じ扱いにし、hub が先に終わって `EPIPE` になったら、hub の終了コードで §5.7 の扱いにする。
- 時間切れ: 自分が起動した hub が生きていれば、SIGTERM を1回送り（hub は後始末をして止まる）、`hub.StopBudget(kind) + 2s` まで終了を待って、記録は `timeout`、Kind は KindStart で終わる（hub の終了コードは stderr に書くだけ。§5.7 の細部）（SIGKILL は送らない。S10）（(A)。実装にそろえた（2026-12-06）。オーケストレーターの許可。前の版は「終了コードを §5.7 のとおりに報告する」で、§5.7 の細部の「終わった場合も KindStart」と食い違って読めた。`internal/relay/start.go` の `timedOut`）。最悪は docker で約 190 秒。ほかの relay が起動した hub なら、signal を送らずに、KindStart で終わる（「別のセッションの hub が ready にならない。`hub.log` を見る」）。
- 待ち始めに、stderr に1行: 自分が起動するときは `mcp-repo-relay: starting the hub for "<name>"; 1Password may ask for approval (waiting up to <N>s)`。ほかの hub を待つときは `... waiting for the hub for "<name>" that another session is starting`。README §6.2 の「1Password の承認待ち」に当たる（relay は、hub が secret の段にいるかを知らないので、「出うる」と書く）。
- 待っている間も、stdin は読む（§6.2）。`server/discover` は hub を待たずに扱う（単独で `id` のあるものには、すぐ答える。batch と `id` のないものは §10.2 の決まりのとおり）。ほかのメッセージは、hub につながるまで待たせる（順番を保つ。§6.6）。待っている間に stdin が閉じるか signal が来たら、**hub は止めずに**、relay だけが終わる（hub は起動を続け、次の relay がそれを使う。これは config を全部 hub に引き渡せた場合。引き渡しの途中で relay のプロセスが終わった場合は §16 の Q5a の分かっている限り）。

### 5.6 stale な socket と、kill -9 の後

- lock が取れたときに socket（または `socket-path` の記録の先）が残っていれば、それは stale。`state.RemoveStaleSocket`（socket の種類のときだけ消す。普通のファイルや symlink ならエラーで止まる）。消す前に health をもう一度見るのは、lock を持たない hub（前景の hub を誤って同じパスに向けた場合）を消さないため（§5.4 の「止まる」になる）。
- lock の中で見た socket に何かがいれば、stale ではないとして、何も消さず、起動せず、lock を放して KindPrecondition で終わる（`XDG_STATE_HOME` か `TMPDIR` を変える案内。本文は出さない）。「何もいない」と読むのは、接続できなかった（`ENOENT`、`ECONNREFUSED`）ときだけ。接続はできたが答えが読めなかった（時間切れ、途中で切れた）ときと、ほかの失敗は、「何かがいる」と読む。既知のパスでは「使える」hub は使い（§5.5）、選び直した代わりの socket では、古い記録と同じパスでも選んだ後にもう一度見る（state dir の外のパスなので、手で起動した hub などがいても、この state dir の lock では分からないため）。選んだ後に見た結果は、既知のパスと同じに読む: 「使える」なら lock を放してそのパスを使い（起動しない）、別の key の hub なら止まり、それ以外で何かがいれば止まる。名前は state dir ごとに違うので（§4.4）、そこに答える同じ key の hub は、同じ key の別の state dir の hub ではなく、既知のパスと同じに使ってよい。前は「使える」でも使わずに止まっていたが、その記録が残り、次の relay はそれを使う、という食い違いがあった（(A)。fallback の名前の PR で決めた（2026-12-06）。オーケストレーターの許可）。起動の失敗の後に socket を消すときも、同じ読み方で、何かがいれば残す（(A)。Q4 のレビューで分かった（2026-12-06）。オーケストレーターの許可）。
- hub が kill -9 されたとき: lock は kernel が放し（upstream も close-on-exec で fd を持たない）、socket のファイルは残る。次の relay は lock を取り、stale な socket を消して、新しい hub を起動する。残った upstream（exec の子と、コンテナ）は残る（M3 の掃除。コンテナには `mcp-repo-relay.key=<key>` の label がある）。新しい hub は新しい port（exec）と新しいコンテナ名（D50）を使うので、ぶつからない。
  - **注（2026-12-10。M4 の P5）:** M3 は、残った upstream を消さず、知らせるだけにした（D76。`docs/design/m3-lifecycle.md` §0.4 の M2-3、M2-6、§5）。手がかりを記録し、次の hub が `hub.log` に数を、`ps` と `doctor` が中身を出す（PR #74、#76、#77、#79）。
- この規則（取れたら stale）は、B1 = L1 だから成り立つ（採らなかった L2 では、lock が取れても hub が起動中でありうる）。

### 5.7 hub が ready の前に終わったとき

relay が知るのは、自分が起動した hub の終了コードだけ（ほかの relay が起動した hub は、lock が空くことで分かる）。

下の表の終了コードは、ふつうの終わり（signal を扱う前に結果が出た場合）の対応。入口が最初の signal を扱った後に届いた結果は、どの Kind でも終了コード 0（§9.2 の「signal の後の結果」）。

| hub の終了 | relay の扱い |
|---|---|
| 0 | 起こらないはず（ready の前の取り消し）。KindStart（終了コード 2） |
| 1（config、前提、コマンドラインの誤り。何も起動していない） | **KindPrecondition（終了コード 1）**。README §8 の relay の 1（設定や前提のエラー）に合わせる（`op` がない、`env:` の変数がない、持ち主の確認の自己試験の失敗、など）。案内は「hub は起動しなかった（設定か前提の誤り）」 |
| 2、3、4、signal による終了、そのほか | KindStart（終了コード 2）。案内に「upstream かコンテナが残っているかもしれない（コンテナは `docker ps --filter label=mcp-repo-relay.key=<key>`）」を足す |
| 待つ時間を超えた（§5.5） | KindStart（終了コード 2） |

- どの場合も、relay は、lock を持ったまま（自分の fd がある。§5.1 の 3）、`start-failed` を書き（§5.8）、stale な socket を消し（D48 の「残りを探す」のうち、M2 でやる分）、自分の fd を閉じ、`hub.log` のその回の分（§5.3 で控えた位置から、自分の fd を閉じる直前に測った `hub.log` の大きさまで。fd を閉じた後に次に lock を取った relay が起動した hub の行を写さないため。【(A)。実装にそろえた（2026-12-06）。オーケストレーターの許可】前の版は終わりの位置を書いていなかった。`internal/relay/start.go` の `hubLogEnd`、`copyHubLog`）から、hub が自分で書いた WARN と ERROR の行と、`mcp-repo-relay: ` で始まる行を、最大 50 行、16 KiB まで自分の stderr に写し、最後に `hub.log` のパスを出す。
- **行の選び方（契約）:** slog の text の行は、行頭が `time=<値> level=<値> ` の形（M1 の hub の CLI。`slog.TextHandler`）。**行頭の2つ目の欄がちょうど `level=WARN` か `level=ERROR` のときだけ**写す（行のどこかに `level=ERROR` があるか、では選ばない。`level=INFO msg="upstream output" line="... level=ERROR ..."` のような upstream の出力の行を写さないため）。`mcp-repo-relay: ` は行頭で比べる（upstream の出力の行は `time=` で始まるので当たらない）。どちらでもない行（panic の stack など）は写さない。テストは §12.3。
- 写す行を絞る理由: hub が自分で書く行（WARN、ERROR、エラーの行）は、D34 で secret と upstream のバイト列を含まない。`level=INFO` の `upstream output`（upstream の出力。解決した secret だけを伏せたもの）は含みうるので写さない（host は relay の stderr を自分のログに残す）。`op` が失敗したときの `Detail`（ERROR の行）は写す（D39。前景の hub でも stderr に出るもの）。
- **1 を除くか（D48 の申し送り）:** M2 では、どの 0 でない終了でも、socket を片づけて案内を出す（同じ扱い）。違うのは案内の文と relay の終了コード（上の表）だけ。理由: M2 の「探す」は socket だけで、何も残っていなくても無害（D48 と同じ考え）。`log.Fatalf` の稀な 1（M1 のメモ §11.2）も、socket はこれで片づく。コンテナとプロセスを探して消すのは M3（§16）。
  - **注（2026-12-10。M4 の P5）:** M3 は、探して知らせるが、消さない（D76）。起動の失敗の案内の `docker ps --filter label=...` と同じ形で、`doctor` が知らせる（`docs/design/m3-lifecycle.md` §0.4 の M2-22、§5.4。PR #79）。
- 起動の失敗の後は、そのまま終わる（終了コードは上の表のとおり 1 か 2。signal を扱った後なら 0。§9.2）。host に送った要求（ふつうは `initialize`）には、§7.4 の error を返してから終わる。運転中に起動し直した hub の失敗（§8）も同じ表で扱う。
- 待っていたほかの relay は、hub の終了コードを受け取れないので、`start-failed` の1行に書かれた終了コードで同じ対応をする（1 なら 1、ほかは 2。B7 = F1。§5.8）。
- **細部（(A)。Q4 の実装で分かった（2026-12-06）。オーケストレーターの許可）:**
  - `StartFailedSince` がエラー（読めない記録）を返したら、lock を放し、KindPrecondition で終わる。文には記録のパスを書き、中身は引用しない。形の違う記録には「消す」の案内を添え、読み出しの失敗（開けない、読めない、大きさの上限を超える）には失敗の分類か上限だけを添え、「消す」は書かない（(A)。PR #52 の Codex のレビューで分かった（2026-12-06）。オーケストレーターの許可。前の版は、どちらにも「消す」を書く形だった）。
  - hub を起動できなかった（`cmd.Start` の失敗。hub は一度も動いていない）ときは、`start-failed` を書かずに lock を放し、KindPrecondition で終わる。
  - 時間切れの SIGTERM の後、`StopBudget` の間に hub が終わらなければ、`timeout` を書き、自分の fd を閉じ、socket は消さずに（hub が lock を持っているので stale ではない）、KindStart で終わる。終わった場合も、記録は `timeout`、Kind は KindStart で、終了コードは stderr に書くだけ。
  - SIGTERM を送った後の終わりの待ちの間に `ctx` が終わったら、待ちをすぐにやめ、`timeout` を書いて KindStart で終わる（時間切れが先に決まったので、取り消しの扱い（SIGTERM を送る前なら、SIGTERM も記録もなしに `ctx.Err()` を返す）にはしない）（(A)。PR #52 の Codex のレビューで分かった（2026-12-06）。オーケストレーターの判断）。~~Q5a も付け替えない~~（この部分は、オーケストレーターが 2026-12-07 に取り下げた。PR #62 のレビューの I1）。starter の動き（`timeout` を書き、KindStart を返し、stderr に行を書く）は、そのまま。変わったのは relay のプロセスの終了コードだけで、§9.2 の「signal の後の結果」の決まりで 0 になる: 中継（`proxy.go`）は、`ctx` が終わった後の `connect` の失敗を捨てて nil を返し（§13.3 の Q5a）、入口は、最初の signal を扱うときにまだ届いていなかった結果を、どれも終了コード 0 にする（§9.1、§9.2）。`connect` の `ctx` は、stdin の終わりでも中継が取り消す。そのときも中継は `connect` の戻りを待って受け取り、その値を捨てて（`stopConnect`）、nil を返す（`stop`）ので、終了コードは前から 0。取り下げの理由: §9.2 は「signal で止まった = 0」。付け替えないことを守るには `proxy.go` に例外の経路が要り、それで得るものは終了コードだけ。起動の失敗は、`start-failed` の記録と stderr の行で伝わる。
  - 起動の前の state の失敗（`TryLock`、`RemoveStaleSocket`、`hub.log` を開くこと、など）は KindPrecondition。運転中の起動し直しの口（§8）が、決めるために要る state（口 (iii) の `hub.log` の読み取り、`respawns` の読み取りと書き込み）に失敗したときも、同じ扱いで KindPrecondition（起動しない。`start-failed` も `respawns` も書かない）（オーケストレーターが 2026-12-07 に決めた。PR #64 のレビューの C1。§8 の「口の中の順番と戻り値」）。`MarkStartFailed` の失敗は stderr に1行を書き、もとの失敗の Kind で終わる。ready の後の `ClearStartFailed` の失敗は stderr に1行を書き、つなぐのは続ける。
  - `hub.log` から写す行が 50 行か 16 KiB を超えるときは、末尾を残す（hub の最後のエラーの行が後ろに来るため）。1行で 16 KiB を超える行は、切らずに飛ばす。

### 5.8 起動に失敗したとき、待っていたほかの relay（B7 = F1）

N 個の relay が同じ hub を待っていて、その起動が失敗すると、lock が空き、待っていた relay が順に lock を取る。決定（B7 = F1。2026-12-05）は、**全部が失敗で終わる**: lock を取ったとき、失敗の記録（`start-failed`）が自分の待ち始め（t0）以後なら、hub を起動せずに終わる。承認ダイアログは1回の失敗につき最大 1 回（hub を起動した relay が先に死んだ場合は 2 回。下の「抜け」）。承認を誤って閉じたような一時的な失敗でも、待っていた全部の relay が失敗で終わり、利用者は host で server を起動し直す。採らなかった案（F2、F3）は §14.4。

F1 の手順:
- 失敗した hub を起動した relay は、lock を放す前に `start-failed` を書く（§5.7）。1行に、hub の終了コード（か `timeout`）と時刻。
- 待っていた relay は、lock を取ったとき、`start-failed` の時刻が t0 以後なら、hub を起動せずに終わる（「別のセッションで起動した hub が失敗した。`hub.log` を見る」）。終了コードは、記録の終了コードが 1 なら 1、ほかは 2（§5.7 と同じ対応。§9.2）。t0 より前の記録なら、記録は古いので、起動し直す（利用者が直した後の、新しい relay）。
- hub が ready になったら、起動した relay が `start-failed` を消す。
- 時刻は同じマシンの時計（`start-failed` の1行に書いた `time.Now` と、待ち始めの `time.Now`）で比べる。ファイルの mtime では比べない。ファイルシステムが mtime を秒の精度でしか持たないと、待ち始めが `.400` 秒、記録が同じ秒の `.600` 秒のとき、mtime が `.000` 秒になり、失敗を見落とす。読めない記録と、形の違う記録はエラーで、待っていた relay は hub を起動し直さない（(A)。Q1 のレビューで分かった（2026-12-06）。オーケストレーターの許可）。
- 理由: このツールの目的は承認ダイアログを減らすこと。起動の失敗の多くは、利用者の操作が要るもの（承認を断った、config の誤り、image がない、`op` がない）で、繰り返しても同じになる。fail-loud（README §15）の線にも合う。
- B1 = L1 との組: hub を起動した relay は、結果が出るまで自分の fd を持つ（§5.1 の 3）ので、記録を書く者が決まる。
- 抜け: hub を起動した relay が、hub より先に死ぬと（host が打ち切った）、その hub が失敗しても `start-failed` を書く者がいない。待っていた relay の1つが lock を取って、もう一度起動する（F1 でも承認は最大で2回）。hub 自身に書かせれば塞げるが、hub が relay の取り決めを知ることになるので、M2 では受け入れる（§16）。
- **分かっている場合: 失敗の後に、新しい relay が起動に成功したとき（(A。レビューの後)。Codex の最後の確認の 2）。** 起動が失敗して lock が空いたとき、待っていた relay（t0 が失敗より前）より先に、新しい relay（host が server を起動し直したなど。t0 が失敗より後なので、`start-failed` は古い記録と読む）が lock を取ると、新しい relay は hub を起動する（承認が出る）。B1 = L1 で、新しい hub は終わるまで lock を持つので、待っていた relay は `TryLock` が取れず、`start-failed` を見ないまま、ループの先頭の health が「使える」になった時点で、その新しい hub につながる（§5.5。新しい relay が ready で `start-failed` を消すので、後から見ることもない）。
  - F1 との関係: F1 の「全部が失敗で終わる」は、失敗した起動の回を待っていて、lock を取って `start-failed` を見た relay についての決まり。この場合の待っていた relay は、その失敗を見る前に、別の起動の回が成功した hub につながる。このメモは、この場合を F1 の外の、分かっている場合として書く（F1 の文面は変えない）。
  - 承認の回数: 失敗した起動の回の承認は 1 回のまま。新しい hub の承認は、新しい relay の最初の起動の分（利用者か host が server を起動し直した操作に結びつく1回）で、待っていた relay がつながることでは増えない（待っていた relay が自分で起動し直すことはない）。F1 の目的（承認の回数を抑える）に反しない。
  - 害: 待っていた relay は、動いている hub につながるだけで、失敗した起動の回の誤り（承認を断った、など）を、利用者が見ないまま続けることになる。誤りが利用者の操作の要るものなら、新しい起動の回も同じように失敗するはずなので、この場合は起きにくい【推測】。
  - 直す案（採らない）: 待っていた起動の回の失敗を、次の成功の後も見分けられるようにする（たとえば `start-failed` を消さずに世代の番号を持たせる）。`start-failed` の形と §3.1 の宣言が変わるので、このメモでは入れない。
  - テスト: §12.3 の `relay`（起動）の行。
- **分かっている場合: 記録の時刻と、時計の巻き戻し（(A)。オーケストレーターの許可（2026-12-06）。PR #44 の Codex の確認）。** `start-failed` の1行の時刻は、rename で記録を置く前に採る。その間に待ち始めた relay と、時計が巻き戻ったときの relay は、新しい記録を古いと読み、hub をもう一度起動する。帰結は、多くて1回の余分な起動（承認が1回増える）で、受け入れる。

## 6. stdio ⇔ Streamable HTTP の中継

### 6.1 本文を見る範囲（「解釈しない」の境目）

README §15 の「中継は本文を解釈せず素通しする」を、relay では次の形にする。**relay は本文を書き換えず、作り直さない。hub に送るのは、host が書いた行のバイト列そのもの。** そのうえで、次のものだけを読む（decode するが、encode し直して送ることはしない）。

| 読むもの | どこから | 何に使う |
|---|---|---|
| `id` と `method` があるか、その値 | host の各行（batch なら各要素） | 要求、通知、応答の区別（§6.6）。relay が作る error の `id`（§7.4）。`server/discover` を hub に送らない（D14。§10） |
| 応答の `id` と、`result` か `error` があるか、`method` があるか | hub からの各メッセージ | 待っている要求への応答が届いたか（§7.3） |
| `initialize` の応答の `result.protocolVersion` | `initialize` の要求への応答 | 以後の要求の `MCP-Protocol-Version` ヘッダ（§6.4） |
| `Mcp-Session-Id` ヘッダ | `initialize` の要求への HTTP の応答 | 以後の要求のヘッダ（§6.4） |

- これを超えて読むもの（tool の名前、引数、`x-mcp-header` など）はない。2026-07-28 のヘッダを作ることになれば、ここが広がる（§10.3。D14 の変更で、ユーザーの判断）。host の確認の結果（2026-12-06）は場合 2 で、ヘッダは作らないので、広がらない（§10.3）。
- `server/discover` を含む batch と、`id` のない `server/discover` の扱いは、§10.2（オーケストレーターの判断（2026-12-06）。§14.2 の「Q3 の前の決め 2、3」）。
- **member の名前（読み。Q3 の実装で分かった（2026-12-07）。PR #60）:** 表の member（`id`、`method`、`result`、`error`、`protocolVersion`）は、名前が完全に一致するものだけを読む（大文字と小文字を同じとみなさない）。同じ名前が重なったら、最後のものを読む（`encoding/json` と JavaScript と同じ）。`result.protocolVersion` は文字列のときだけ版とみなす。ない、`null`、文字列でないときは、版を更新しない（前に記録した版があれば、それが残る。なければ `MCP-Protocol-Version` は付かない）。応答は、同じ答えの `Mcp-Session-Id` が §6.4 の P7 に当たらなければ渡す（当たれば、版がなくても断る）。
- stdout に書くときは、`json.Compact` を通す（改行を除き、正しい JSON かを確かめる）。値は変わらない（空白だけが変わる）。理由は §6.5。
- 根拠: M0 の調査メモ §4.1 の「relay が HTTP 側でやること」（自前の中継。README §11-3）と同じ範囲。`MCP-Protocol-Version` は MCP の仕様が求める（「the client MUST include the `MCP-Protocol-Version` header on all subsequent requests」【読んだ: 2025-11-25、Transports の Protocol Version Header】）。

### 6.2 stdin の読み方

- 1行（`\n` まで）が1つのメッセージ（「Messages are delimited by newlines, and MUST NOT contain embedded newlines」【読んだ: 2025-11-25、Transports の stdio】）。`\n` は送らない。行末の `\r` は JSON の空白なので、そのまま送る。
- 1行の上限は 64 MiB（`hub.MaxRequestBody`。D51）。超えた行は、末尾の `\n` まで読み捨て（メモリに持たない）、hub に送らずに `{"jsonrpc":"2.0","id":null,"error":{"code":-32600,...}}` を返す（`id` は、読み捨てたので分からない。§7.4）。hub に 64 MiB を超える本文を送らない（D51 の申し送り）。理由: hub は必ず断るので、送る意味がない（64 MiB を読み書きする手間だけが残る）。M1 の申し送りの理由（「`Content-Length` つきでは 413 より先に `broken pipe` を受けることが多い」）は、クライアントが keep-alive を切った場合に限る可能性が高い（調査の実測: keep-alive の Go の Transport では、64 MiB + 1 でも 40/40 で 413 が届いた。§15 の README の案）が、理由が変わってもこの決まりは残る。
- 空の行と、空白だけの行は、無視する（送らない）。
- JSON として読めない行（`json.Valid` が false）は、送らずに `-32700`（Parse error、`id` は null）を返す。host は正しいメッセージしか書かない決まり（stdio の「MUST NOT write anything ... that is not a valid MCP message」【読んだ: 同】）なので、壊れた host の診断のため。オブジェクトでも配列でもない JSON は `-32600`（Invalid Request、`id` は null）。
- EOF の前の、`\n` で終わらない最後の行は、途中で切れたものとみなして捨て、stderr に1行出す。
- 読みは1つの goroutine で、読んだ行を channel で中継の側に渡す。ふだんは、中継の側が §6.6 の順に処理を終えてから次の行を受け取る。hub につながるまでの間（§5.5）は、読みの goroutine が読み続け、`server/discover` はその場で扱い（単独で `id` のあるものには `-32601` を返す。batch と `id` のないものは §10.2 の決まりのとおりで、待っている間も同じ）、ほかの行は順に貯める（EOF と signal に気づくため。貯める量は行の数で 1024、合計 64 MiB まで。超えたら、読むのを止めて待つ）。つながったら、貯めた行を読んだ順に送る。
- **貯める量の上限の読み（Q3 の実装で分かった（2026-12-07）。PR #60）:** stdin から新しく受けた1行は、収まるときだけ待ち行列に入る（`server/discover` も、この判定の後に扱う。待ち行列がいっぱいなら、単独で `id` のある `server/discover` も待つ）。送り直す行（§7.5）は、上限の判定なしで待ち行列の先頭に戻るので、待ち行列は 64 MiB を超えうる（PR #60 の本文の「Known limits」の「Messages sent again」）。1024 行を超えうることは、コードからの読み（同じ理由）。収まるまでは中継の側が持ち、読みの goroutine も次の1行を先に読んで持つので、待ち行列（1024 行、64 MiB）のほかに、持っている行は2つまで。残りより大きい1行は、待ち行列が空のときに入る（1行の上限も 64 MiB）。中継が error で終わるときは、中継が持っている行も、貯めた行と同じに §7.4 の error を受ける（読みの goroutine が先に読んだ行は受けないことがある。§16 の「M3 への申し送り」の「起動の失敗のとき、先に読んだ1行に error が返らない」）。hub を確かめ直している間（§7.5、§8）も、最初の待ちと同じ形（`server/discover` はその場で扱い、ほかは貯める）。
- メモリ: 1行は最大 64 MiB で、送るまでメモリにある。送った後も、その要求の応答が終わるまで本文を持つ（`bytes.Reader`）。同時に送っている要求の数に上限は置かない（host が決める。hub の D51 と同じ受け入れ）。

### 6.3 POST の作り方

- `POST http://mcp-repo-relay/mcp`（Host の名前は固定の文字列。hub は `Host` を upstream に流さない（M1 のメモ §6.2）ので、何でもよい）。接続は unix socket（`http.Transport` の `DialContext` で socket のパスに）。
- ヘッダ: `Content-Type: application/json`、`Accept: application/json, text/event-stream`、`User-Agent: mcp-repo-relay/<version>`、`Mcp-Session-Id`（あれば）、`MCP-Protocol-Version`（あれば。`initialize` には付けない）。これ以外は付けない（hub の許可リスト（D21）の中に収まる）。
- 本文は `bytes.Reader` を `http.NewRequestWithContext` に渡す（`Content-Length` が付く）。このとき `GetBody` は自動で設定される【読んだ: go1.26.11 の `net/http/request.go` の `NewRequestWithContext`。`*bytes.Reader` の場合に `GetBody` を作る】。**自動の `GetBody` は残す**（`nil` にしない）。transport がそれで送り直すのは、使い回した接続で、要求を1バイトも書けなかったとき（`nothingWrittenError`）だけ【読んだ: 同じ版の `transport.go` の `shouldRetryRequest`。新しい接続では送り直さない。書き始めた後は、POST は `isReplayable` でないので送り直さない】。1バイトも書いていないので、hub にも upstream にも何も届いておらず、安全（§7.5 の (1) と同じ理由）。この transport の送り直しは、§7.5 の relay の1回の送り直しとは別に起きうる（どちらも「何も届いていない」ときだけなので、合わせても二重の実行にはならない）。
- `http.Transport`: `Proxy: nil`、`DisableCompression: true`、dial の期限 5 秒、`ResponseHeaderTimeout` は置かない（transport 全体に効き、長い tool の呼び出しと SSE の要求にも当たるため。通知の期限は下の要求ごとの形）、idle の接続は 90 秒。
- **keep-alive を切らない（決まり）。** `DisableKeepAlives` も、要求ごとの `req.Close`（`Connection: close`）も使わない。理由: 切ると、hub が本文を読む前に断る応答（503 `upstream_exited`、503 `shutting_down`、413）が、64 MiB 以下の本文でも、書き込みのエラー（`EPIPE`）に化けうる（調査の実測（`docs/investigation/m1-hub-entry-refusals.md`）: `Content-Length` の本文で、Linux は 300 KiB で 14/20、macOS は 16 KiB で 13/20。keep-alive の Go の Transport では 0。仕組みは、要求に close があると、hub の HTTP server が残りの本文を読まずにすぐ接続を閉じるため【調査の報告が go1.26.11 のソースを読んだもの】）。`EPIPE` に化けると、relay は `upstream_exited` を見られず、§7.5 の (1)（書き切れなかった）として扱うことになる（安全だが、hub の印を失う）。hub の側の直し（B8 = H1。§13.3 の Q2）では、これは直らない。
- **応答を待たずに本文を送り切る**（Go の transport はそうしている。R8）。応答を待ってから残りを送る作りにすると、hub の入口の断り（404、405、415、503）で止まり、`Drain` でも解けない（入口の断りは転送中に数えられない）（調査の実測と、調査の報告の読み: 本文が残っている要求に断りを返すとき、hub の HTTP server は応答を書く前に残りを読み捨てようとするので、送るのを止めたクライアントには、残りが 256 KiB 未満なら応答が届かない）。
- relay と hub の間の idle の接続: hub の `http.Server` は `IdleTimeout` も `ReadTimeout` も置いていないので、idle の接続を自分からは閉じない（閉じるのは hub が止まるときの `Shutdown`）【読んだ: `internal/hub/server.go` と go1.26.11 の `net/http/server.go` の `idleTimeout`】。そのため、idle の接続が閉じる瞬間に要求が重なるのは、hub が止まる瞬間だけ。そのうち1バイトも書けなかった要求は、上の自動の `GetBody` で新しい接続に送り直され（hub がいなければ dial が失敗して §8 に入る）、書いた後に閉じられた要求は、その要求の失敗になる（§7.3。hub が止まる瞬間で、まれ）。hub と upstream の間の idle の接続の話（B4）とは別。
- **通知の POST には、応答ヘッダの期限を置く（30 秒）。** relay は、通知と host からの応答（応答の本文がないもの）の POST の status を待ってから次の行に進む（§6.6）ので、hub が答えないと、後の行（`notifications/cancelled` を含む）が全部止まる。期限は、その要求の context に付け、応答ヘッダが届いたら外す（要求ごと。transport の `ResponseHeaderTimeout` は使わない）。期限が切れたら、その要求を取り消し、stderr に1行（method の名前と「hub が通知に答えなかった」）を出して、次の行に進む（返す相手の `id` はない）。要求（`id` があるもの）には期限を置かない（長い tool の呼び出しと SSE）。

### 6.4 `Mcp-Session-Id` とプロトコルの版

- **記録の順番（決まり）:** session id と版は、`initialize` の応答を stdout に書く**前に**記録する。逆の順だと、host が応答を読んですぐ送った次の行が、ヘッダなしで hub に出うる。
- `initialize`（method が `initialize` の要求）への HTTP の応答に `Mcp-Session-Id` があれば覚え、以後のすべての POST に付ける（「clients ... MUST include it in the `MCP-Session-Id` header on all of their subsequent HTTP requests」【読んだ: 2025-11-25、Transports の Session Management】）。github-mcp-server（v2.3.0）は発行しない（README §4.4）ので、付かない。
- `initialize` の応答の `result.protocolVersion` を覚え、以後の要求に `MCP-Protocol-Version` を付ける。応答に版がなければ付けない（upstream は 2025-03-26 とみなす決まり【読んだ: 同、Protocol Version Header】）。ここの「版がない」は、版を一度も記録していないとき。版のない（欠けた、`null`、文字列でない）答えは、版を更新しないので、前に記録した版があれば、それを付け続ける（読み。Q3 の実装で分かった（2026-12-07）。PR #60。§6.1）。
- **header に使えない値（オーケストレーターの判断（2026-12-07）。§14.2 の P7）:** `initialize` の 2xx の答えの `Mcp-Session-Id`（空の値を含む）か、文字列の `result.protocolVersion`（空を含む）が、header に使えない値（目に見える ASCII でない）なら、その答えは stdout に書かず、`initialize` の要求に §7.4 の `response_incomplete` を返す。session id の長さに上限は置かない（Q3 の実装で分かった（2026-12-07）。PR #60）。答えが batch の要素のときは、`initialize` の `id` に答える要素から版を読む（同）。
- `Mcp-Session-Id` を付けて送った POST に、印のない 404 が返ったら、session は upstream で終わっている（判定は、その POST に session id を付けたかで決まる。付けずに送った POST の 404 は、後から session ができても、これに当たらない。印つきの `not_found` は §7.1 の `hub_error`。読み。Q3 の実装で分かった（2026-12-07）。PR #60）（「MUST respond to requests containing that session ID with HTTP 404」【読んだ: 同】）。仕様では client が新しい `initialize` を送るべきだが、relay は host の代わりに `initialize` を作れない（本文を作ることになる）。そこで relay は、その要求に error を返し（「MCP の session が失われた。host で server を起動し直す」）、ほかの待っている要求にも error を返して、KindLost（終了コード 3）で終わる。host は server が終わったことに気づく（「The server MAY initiate shutdown by closing its output stream to the client and exiting」【読んだ: 2025-11-25、Lifecycle の Shutdown】）。

### 6.5 応答を stdout に書く

| hub の応答 | relay がすること |
|---|---|
| 202、本文なし。長さが 0 の 2xx（`Content-Length: 0`、204 など）も、`Content-Type` と status によらず、ここ（判定の順は下の「表の読み」） | 何も書かない（通知と、host からの応答。要求なら `response_incomplete`） |
| 2xx、`Content-Type: application/json` | 本文を 64 MiB まで読み、`json.Compact` を通して1行で書く。読めない、上限を超える、正しい JSON でない → その要求の失敗（§7.3） |
| 2xx、`Content-Type: text/event-stream` | SSE を event ごとに読む（下）。各 event の `data` を1つのメッセージとして書く |
| 2xx、そのほかの `Content-Type` | その要求の失敗（§7.2 と同じ形）。ただし、長さの分からない 202 で本文が空なら、上の「本文なし」（下の「表の読み」の (3)） |
| 2xx 以外 | §7 |

表の読み（Q3 の実装で分かった（2026-12-07）。PR #60）:
- **印のない 2xx の判定の順（本文のない 2xx を含む）:** (1) 長さが 0（Go の `resp.ContentLength == 0`。`Content-Length: 0` のほか、204 のような本文のない status も）なら、`Content-Type` と status によらず、本文を読まない。メッセージはない（要求なら、その結果は `response_incomplete`）。(2) 残りは `Content-Type` で分ける。`application/json` と `text/event-stream` は、status によらず（202 も）読む。(3) そのほかの `Content-Type` は、`Content-Length` の分からない 202 のときだけ、本文が空かを見るために最大 1 バイトを読み、空なら (1) と同じ（メッセージはない）。それ以外（202 でない、長さが分かっていて 0 より大きい、本文がある）は `http_error`（§7.4。通知と host からの応答なら、stderr に1行）。
- **hub のメッセージ:** `method` のあるオブジェクト、`id` と `result` か `error` のあるオブジェクト、またはそれらだけの空でない配列。それ以外の JSON（`null`、数、それらの member のないオブジェクト、空の配列）は正しくない本文（§7.3）で、何も書かず、読むのをやめ、待っている要求は `response_incomplete` を受ける。メッセージの形の判定では、`params` と `result` の中身は見ない（`initialize` の応答の版は §6.1 と §6.4）。
- **stdout に書けなくなったとき:** 送っている途中のものを取り消し、中継は nil で終わる。`DELETE` は送らない（下の「stdout への書き込み」に挙げたのは2つの手順だけで、`DELETE` は §6.7 と §9.1）。

SSE の読み方（[SSE の仕様](https://html.spec.whatwg.org/multipage/server-sent-events.html) の event の組み立てに従う）:
- 行は `\n`、`\r\n`、`\r` で区切る。`:` で始まる行は無視（go-sdk の `: ok` など）。空の行で1つの event が終わる。`data:` の行が複数あれば `\n` でつなぐ（仕様どおり）。
- `event` が `message` か空の event だけを扱う。ほかの event の名前は無視する。
- `data` が空の event（仕様の「prime」の event。「an SSE event consisting of an event ID and an empty `data` field」【読んだ: 2025-11-25、Transports の Sending Messages の 6】）は書かない。
- `data` を `json.Compact` に通す。`data:` の行が複数に分かれた JSON は、つないだ `\n` が JSON の空白なので、Compact で1行になる（stdio の「埋め込みの改行を含まない」を守る）。正しい JSON でなければ、その要求の失敗（§7.3）とし、その応答の残りは読まない。
- 1つの event の上限は 64 MiB。超えれば、その要求の失敗。上限は、1行にも、event の全部の行（`:` の行を含む）にも当たる。event の全部の行は、改行を1バイトと数えて足す（`\r\n` も1バイト。実際のバイト数ではない）。先頭の BOM は1つだけ読み飛ばす。最後の event が終わらずに本文が終わったら、その event は捨てる（仕様どおり）（読み。Q3 の実装で分かった（2026-12-07）。PR #60）。
- `id:` は覚える（§6.7 の再開の判断にだけ使う）。`retry:` は無視する。

stdout への書き込み:
- 1つの writer（mutex つき）が、メッセージ1つと `\n` を1回の `Write` で書き、エラーを見る（P2）。`fmt.Fprint*` は使わない（`.golangci.yml` の errcheck の免除はそのまま残す。免除は stderr の診断のため）。
- 書けなくなったら（host が stdout を閉じた）、中継をやめ、待っている要求を取り消して、終了コード 0 で終わる。SIGPIPE は D46 と同じ形で受けるので、書き込みは EPIPE を返すだけで、relay は死なない。

### 6.6 順番と並行

- host の行は、読んだ順に送る。**次の行に進むのは:** 要求（`id` と `method` がある。batch で要求を含むものも）は、hub に本文を書き切った時点（`httptrace` の `WroteRequest` で `Err` がないもの。§7.5 の判定）か、送れなかった時点（`Do` がエラーで戻った時点）。通知と host からの応答（応答の本文がないもの）は、hub の HTTP の status が返った時点（ふつうは 202）か、送れなかった時点か、応答ヘッダの期限（30 秒。§6.3）が切れた時点。
- 応答の本文（SSE）は、要求ごとの goroutine が読む。長い `tools/call` の間も、次の行（別の要求、`notifications/cancelled`）を送れる。
- 理由: (1) 通知の 202 を待つので、`notifications/initialized` の後の `tools/list` が、upstream で `initialized` より先に処理されることはない（session を持つ upstream は、初期化の前の要求を断りうる）。(2) 要求の応答（の status）までは待たない。go-sdk（v1.8.0）の server は、POST の SSE の応答で、ヘッダを書き出す処理（`WriteHeader`、`Flush`）を自分では呼ばず、ヘッダは最初の本文の書き込み（最初の event）とともに出る【読んだ（要約ごし、未再確認）: 公開のソース（go-sdk v1.8.0 の `mcp/streamable.go` の `servePOST`）を、Web の取得の道具の要約で読んだ。`writeEvent` の中（flush するか）は見ていない。例外: event store があり、版が 2025-11-25 以上 2026-07-28 未満なら、最初に「prime」の event を書くので、ヘッダはすぐ出る】ので、status を待つと、通知を出さない長い tool の呼び出しの間、次の行が送れない（取り消しも届かない）。**この前提が崩れても（ヘッダがすぐ出る server でも）、設計は変わらない**: relay は `WroteRequest` で次に進むので、status がいつ来るかに依らない。崩れて変わるのは、この理由の文だけ（status を待つ作りでも困らない server がある、というだけ）。go-sdk と TypeScript の SDK の client は、status を待ってから次に進む【推測。go-sdk の client の `Write` は `Do` の戻りを待つ、と読んだ記憶だけで、このメモの作業では確かめていない】。relay はそれより先に進む。
- **待つ間の読み（Q3 の実装で分かった（2026-12-07）。PR #60）:** 要求が次の行に進ませるのは、`Err` のない `WroteRequest` の時点。応答のほうが先に来て、`Err` のない `WroteRequest` がまだなければ、応答の処理と、本文を書く試みの両方が終わった時点（書く試みは `GotConn` から `WroteRequest` まで追う。試みの終わりで、送信の成功ではない。その後に `Err` のない `WroteRequest` が来れば、その時点）。通知の status を待つ間（応答ヘッダの期限は §6.3 の 30 秒）は、stdin の次の行を扱わない（後ろの `server/discover` も待つ）。ただし、stdin の終わり（§6.7 の 1 秒の待ちに入る）、signal（`ctx`）、stdout の失敗（§6.5）、ほかの exchange の致命的な出来事（session の 404 は中継を終える。§6.4）、`connect` の結果（§7.5）は、待つ間もすぐ受ける。本文の書き込みが終わらない間も同じだが、そのうえ2行が待っているときは、stdin の終わりに気づかない（PR #60 の本文の「Known limits」）。
- 引き換え: 要求どうしの、upstream での処理の順番は保たない（別々の HTTP の要求で、hub がそれぞれ本文を読み終えてから転送する）。MCP の Streamable HTTP では、要求ごとに別の POST が前提（「Every JSON-RPC message sent from the client MUST be a new HTTP POST request」【読んだ: 同】）。

### 6.7 GET、DELETE、stdin の終わり

- **GET の SSE は張らない**（v1）。仕様では client が「MAY」で張る【読んだ: 同、Listening for Messages from the Server】。github-mcp-server は 405（README §11-1）。張らないので、POST の応答の外で server が送る通知と要求は、host に届かない。必要な upstream が出てきたら足す（§16）。
- **途中で切れた SSE の再開はしない**（v1）。仕様は、server が event の id を送った後に接続を閉じ、client が GET と `Last-Event-ID` で再開する形を認めている（「the server MAY close the *connection* (without terminating the *SSE stream*) ... The client SHOULD then "poll" the SSE stream」【読んだ: 同、Sending Messages の 6】）。relay は、応答が届く前に SSE が終わったら、id の event を受けていたかによらず、その要求の失敗にする（§7.3）。id を受けていた場合は、stderr の診断に「再開の形は未対応」と出す（fail-loud。黙って待たない）。github-mcp-server は stateless で event の id を付けない【推測。event store を設定していないため】。
- **stdin の EOF:** 読むのをやめる。待っている要求は 1 秒だけ待ち（手で動かすときに、最後の応答を見られるように）、残りは取り消す（接続を閉じる。hub は upstream への要求を取り消す）。session があれば `DELETE /mcp`（`Mcp-Session-Id` つき、期限 1 秒、結果は見ない。「Clients that no longer need a particular session ... SHOULD send an HTTP DELETE」【読んだ: 同】）。終了コード 0。stdin の読みのエラー（EOF 以外）も同じ扱い（stderr に1行）。
- **stdin の終わりと `DELETE` の読み（Q3 の実装で分かった（2026-12-07）。PR #60）:** 読みの goroutine は、最後の行を渡した後に終わりを知らせ、中継はそれをすぐ受けて（行の「次に進む」を待つ間も。§6.6）、そこで 1 秒の待ちを始める（1 秒は、中継が終わりの知らせを受けた時点から数える。最後の応答が終わった時点からではない）。終わりの前に読んだ行は、その待ちの間に hub に送る。hub がまだいなければ、何も送らない（§5.5）。待ちは、送っているものが全部終わるか、1 秒が過ぎるまで。期限と待ち行列の処理が重なると、期限の後にもう1つ POST を始め、すぐに取り消すことがある（中継は、待ち行列から送ってから期限を見るため）。`DELETE` を試みるのは、stdin の終わりと signal（`ctx`）の後始末だけ。stdout が壊れて終わるとき（§6.5）と、error で終わるとき（§7.4 の error を返して終わる場合）は送らない。送る先は、最後に使った hub（確かめ直している間も）。`initialize` の 2xx の status が来た時点で、header に使える session id を、来た接続の hub とともに控える（控えるのは最後の1件だけ）。後始末のときに中継が session を持っていなければ（答えが §6.4 の P7 で断られた場合を含む）、最後に控えた id を、それを出した hub に `DELETE` で送る。`MCP-Protocol-Version` は、前に記録した版があればそれを付け、なければ付けない（控えた答えの版は記録していない）。控えが最後の1件だけなので、`initialize` が続けて断られると、`DELETE` で終えるのは最後の session だけ（PR #60 の本文の「Known limits」の「Two sessions refused in a row」）。どちらの `DELETE` も、結果は見ない。
- 取り消した要求に error は返さない（host は stdin を閉じた後、応答を読まない。stdio の終わり方は「closing the input stream ... waiting for the server to exit」【読んだ: Lifecycle の Shutdown】）。

## 7. hub の失敗と、途中で切れた応答

### 7.1 `X-Relay-Error` のある応答（R1、R5）

印は応答ヘッダの `X-Relay-Error` からだけ読む（trailer は見ない。upstream の trailer の `X-Relay-Error` は hub が消せずに届く）。本文（hub の JSON）は読まない（code ごとの文言は relay が持つ）。

- **読み（Q3 の実装で分かった（2026-12-07）。PR #60）:** 印つきの応答と、`Mcp-Session-Id` を付けて送った POST に対する印のない 404（§6.4）は、ヘッダだけで決め、本文を読まずに閉じる（読み捨てもしない）。本文を読まない応答は閉じるだけで、読み捨てるのは `DELETE` の答え（64 KiB まで、その 1 秒の中で）だけ。通知の stderr の行に code を書くときも、知らない code は「an unknown code」と書き、値を写さない（§7.4 の `data.relay_error` と同じ）。

| code | upstream に届いたか | relay の扱い |
|---|---|---|
| `request_too_large`（413） | 届いていない | error（relay は 64 MiB を超える行を送らないので、起きないはず。起きたら relay の不具合として stderr にも1行） |
| `bad_request`（400） | 届いていない | error |
| `unsupported_content_encoding`（415）、`not_found`（404）、`method_not_allowed`（405） | 届いていない | error（relay の不具合。stderr にも1行） |
| `upstream_exited`（503） | 届いていない（入口の確認か、dial を断った） | hub は終わる途中。§8 の「hub がいない」と同じに扱う（B2 = K1。hub を確かめ直して、1回だけ送り直す） |
| `shutting_down`（503） | 分からない（`Drain` が取り消した要求も、この code） | error。送り直さない |
| `upstream_unreachable`（502） | 分からない（idle の接続が閉じた瞬間の場合を含む。確認を通った接続に書いた要求を transport が送り直し、その dial が持ち主の確認で断られた場合も、この code（もう1本の §5.4 の「書いた後の送り直し」。hub のログの reason は `closed_before_response`）。【(A)。実装にそろえた（2026-12-06）。オーケストレーターの許可】relay の扱いは変わらない） | error。送り直さない（B4 = P1） |
| `upstream_not_verified`（502。もう1本のメモの O2（PR #48）で入った） | 届いていない（もう1本の §5.4 の明記: **どの method でも、誰にも届いていない**。断られた dial の要求は1バイトも書かれていない。transport が、確認を通って張った接続に書いた後に、新しい接続で送り直し、その dial が確認で断られた場合は、hub は `upstream_not_verified` ではなく 502 `upstream_unreachable` を返す（上の行）。【(A)。実装にそろえた（2026-12-06）。オーケストレーターの許可】前の版は「POST と DELETE は届いていない。GET は transport が送り直しうるが、確認を通っていない相手には届かない」で、GET を例外にしていた（もう1本の §5.4 の「書いた後の送り直し」、`internal/hub/server.go` の `proxyError` の `gotConn`）） | error。**同じ hub には送り直さない**（hub は latch で以後の dial を断り、upstream を止め、終了コード 3 で終わる。子を止めきれなければ終了コード 4。もう1本の判断点 2 = (a)、3 = (a)、§6.2。【(A)。実装にそろえた（2026-12-06）。オーケストレーターの許可】前の版は 3 だけを書いていた）。**新しい hub を起動して自動で送り直すこともしない**（下）。hub がその後に終われば、次の要求は §8 の起動し直し（上限と口 (iii) つき）に入る |
| 知らない code（もう1本のメモが足すものを含む） | 分からない | hub の失敗として error。送り直さない（README §12 の決まり） |

- `upstream_not_verified` で、新しい hub を起動して自動で送り直さない理由: 「何も届いていない」ので、送り直しそのものは安全（`tools/call` を無条件に再試行しない、という決まりには当たらない）。しかし、確認の失敗は、port の取り合いか、upstream が規則（`127.0.0.1` ちょうど、など）を守っていない印で、起動し直しても同じになりうる。起動し直しには 1Password の承認が要るので、自動で送り直すと、利用者の操作なしに、通りそうにない起動のために承認ダイアログを出すことになる。relay は error を返し、次の要求（利用者かモデルの次の操作）で §8 に入る（承認は、その操作に結びつく）。そこでは、前の hub が確認の失敗で止まった印（口 (iii)。`hub.log` の固定の行）を見つければ起動し直さずに終わり、印がなくても上限（K1b）に当たれば終わる（§8）。`upstream_exited`（下の §7.5 の (2)）は、upstream が自分で終わった、ふつうの「hub がいない」の経路なので、確かめ直して1回送り直す。
- **読み（Q5b の実装で分かった（2026-12-07）。PR #64。もとは Q5b の作者の観察で、main のコードとテストで確かめた）:** hub が 502 `upstream_not_verified` を返した要求は、`hub_error`（`data.relay_error` は `upstream_not_verified`）を受け、relay は動き続ける（確認を通った接続に書いた後の送り直しの dial が確認で断られた要求は、hub が `upstream_unreachable` を返すので、上の表の `upstream_unreachable` の行の扱いになる）（`internal/relay/proxy.go` の `refused` は、その要求を失敗にするだけ）。relay が終了コード 3 で終わるのは、その hub が終わって消えた後の次の要求で、§8 の口 (iii) が起動し直しを断ったとき。`TestRelayNotVerifiedHub`（exec、本物の hub）が、この順を見ている: 1つ目の要求は `-32603` の `hub_error`、hub の lock が空くのを待ってから送った2つ目の要求は `hub_unavailable` で、relay は 3 で終わる。502 を受けた後、hub が終わる前に次の要求が来た場合は、本物の hub では試していない（§12.1 の「試していない窓」）。

### 7.2 印のない、2xx でない応答（R2）

- `net/http` 自身の応答（400、431、501）でも upstream の応答でもありうる。relay は区別しない。
- 本文が `application/json` で、64 KiB 以内で、待っている要求と同じ `id` の JSON-RPC の応答（`error` を持つ）なら、それを素通しで書く（upstream が JSON-RPC の error を 4xx で返した場合。2xx の本文を素通しするのと同じ扱い）。
- それ以外は、本文を捨て、HTTP の status だけを入れた error を作る（§7.4）。upstream の本文（401 の `Unauthorized` など）は写さない。relay が作るものに upstream のバイト列を入れない（§3.2）。
- 通知の POST が 2xx 以外なら、返す相手（`id`）がないので、stderr に1行（method の名前と status）だけを出す。
- **本文を渡す条件と、batch の読み（Q3 の実装で分かった（2026-12-07）。PR #60）:** 印のない 2xx でない応答（4xx も 5xx も。ただし §6.4 の session の 404 を除く。それは本文を読む前に KindLost で終わる）の本文を渡すのは、次の全部を満たすときだけ。`Content-Type` が `application/json` で 64 KiB 以内。本文が error の応答だけでできている（1つのオブジェクトか batch で、どの要素も `id` と `error` を持ち、`result` も `method` も持たない。`result` の要素が混ざる batch は丸ごと渡さない）。待っている `id` に1つ以上答える。この POST の `id` への2つ目の error（もう待っていない `id` への error）を含まない。本文の中で、待っている `id` に合う error は hub（upstream）の答えとして扱い、error 1つが待っている `id` を1つ使う。渡すときは書き換えない（§6.1）。この POST のものでない `id` があっても渡す（2xx と同じ）。答えの来なかった `id` は `http_error` を受ける（§7.3 の「`id` ごと」）。別の POST の `id` が混ざったときの扱いは §16 の「M3 への申し送り」の「4xx の batch に、別の POST の `id` が混ざると、その `id` に答えが2回返りうる」。

### 7.3 途中で終わった応答（R6）

- 2xx の応答で、待っている要求への応答（同じ `id` で `result` か `error`）が届く前に本文が終わった（EOF、接続のエラー、上限超え、正しくない JSON）ら、その要求の失敗。error を作る（`data.reason` は `response_incomplete`）。送り直さない（`tools/call` は実行済みでありうる）。
- 応答が届いた後に本文が切れても、何もしない（応答は host に渡っている）。
- batch の要求は、要素ごとの `id` を待ち、届かなかった `id` ごとに error を作る（MCP 2025-06-18 以後は batch を送らない決まり（「The body of the POST request MUST be a single JSON-RPC request, notification, or response」【読んだ: 2025-11-25、Transports】）だが、古い版の host のために扱う）。
- 予告なしの切断（hub の停止、`Drain` の締め切り）も、ここに入る。
- **`id` の比べ方（読み。Q3 の実装で分かった（2026-12-07）。PR #60）:** 待っている `id` と応答の `id` は、値で比べる（文字列は decode した文字、数は値。数は、指数が ±10^9 の範囲なら正規化して比べ、それを超える指数の数は、詰めた綴りで比べる。それ以外の値も詰めた綴り）。relay が作る error の `id` には、host の要求の `id` の値を使う（JSON に書き出し直すので、元のバイトの綴りまでは保たない）。

### 7.4 relay が作る error の形（S12）

```json
{"jsonrpc":"2.0","id":<要求の id。分からなければ null>,"error":{"code":-32603,"message":"mcp-repo-relay: <固定の文>","data":{"source":"mcp-repo-relay","reason":"<下の表>","http_status":<あれば>,"relay_error":"<X-Relay-Error の code。relay が知っている code のときだけ>"}}}
```

| `reason` | いつ |
|---|---|
| `hub_unavailable` | hub につながらない、hub を起動できなかった（§5.7、§8）。中継と `Run` の間の口（`connect`）が失敗し、session がないとき（§14.2 の「Q3 の前の決め 1」） |
| `hub_error` | `X-Relay-Error` のある応答（§7.1） |
| `http_error` | 印のない 2xx でない応答（§7.2）。印のない 2xx で、長さが 0 でなく、`application/json` でも `text/event-stream` でもなく、空の本文の 202 でもないもの（§6.5 の「表の読み」の (1)〜(3)） |
| `response_incomplete` | §7.3 |
| `message_too_large` | 64 MiB を超える行（§6.2。code は `-32600`） |
| `session_lost` | §6.4 の 404。中継と `Run` の間の口（`connect`）が失敗し、session があるとき（§8、§14.2 の「Q3 の前の決め 1」） |
| `parse_error`、`invalid_request` | §6.2（code は `-32700`、`-32600`）。`server/discover` を含む batch の要求も `invalid_request`（§10.2。§14.2 の「Q3 の前の決め 2」） |

- code: relay が作る失敗の既定は `-32603`（Internal error）。MCP が意味を決めた code（`-32002` など）と取り違えないため。例外は、host の行そのものが正しくない場合で、`parse_error` は `-32700`、`invalid_request` と `message_too_large` は `-32600`（上の表）。`server/discover` への答え（`-32601`、`data` なし）は、この形の error ではない（§10.2）。host にとって大事なのは、要求が失敗したことと、`message` の文。
- `message` と `data` に、hub か upstream のバイト列、本文、ヘッダの値、Go の外の package のエラーの文言を入れない（§3.2）。
- 要求ごとに1回だけ作る（その POST で答えの済んだ要求に、relay が追加の error を作らない。hub が同じ `id` の応答を2回送ったとき（同じ POST の SSE を含む）は、どちらも素通しで書くので、host が同じ `id` の応答を2回受けることはありうる。POST をまたいで同じ `id` が混ざった場合も保証しない。§16 の「M3 への申し送り」の「4xx の batch に、別の POST の `id` が混ざると、その `id` に答えが2回返りうる」）。
- **`data.relay_error` の読み（Q3 の実装で分かった（2026-12-07）。PR #60）:** relay が知っている code だけを入れる。知らない code はヘッダの値で、§3.2 が写すなと言うものなので入れない（`reason` は `hub_error` のまま）。`message` は `reason` ごとの固定の文で、どれも `mcp-repo-relay: ` で始まる。

### 7.5 再試行（R4、R7、B4）

- **「書き切った」の判定（決まり）:** `WroteRequest` は、transport が要求を書く試みごとに呼ばれる（`Err` つきでも）【読んだ: go1.26.11 の `request.go` の `(*Request).write` の defer】。transport は、`Err` つきの試みの後に、自動の `GetBody` で送り直しうる（§6.3）。そのため、relay は「書き切った」を **`Err` のない `WroteRequest` を一度でも受けた**ことで判定し、`Err` つきの `WroteRequest` を最終の結果としない。「書き切れなかった」は、`Do` がエラーで戻り、`Err` のない `WroteRequest` を一度も受けていないこと。relay の送り直しは `Do` が戻った後なので、transport の送り直しと重ならない。
- **送り直すのは、upstream に何も届いていないと分かるときだけ、1回だけ:** (1) hub に要求を書き切れなかった（上の判定）。hub は本文を最後まで受け取ってから upstream を呼ぶ（D51）ので、upstream には何も届いていない。(2) `X-Relay-Error: upstream_exited`（§7.1）。どちらも、送り直す前に §8 の形で hub を確かめ直す（hub がいなければ起動し直す。B2 = K1。上限と口 (iii) は §8）。
- それ以外（書き切った後の失敗、502、503 `shutting_down`、`upstream_not_verified`、知らない code、途中で切れた応答）は送り直さない。`upstream_not_verified` は、どの method でも何も届いていないと分かる code だが、§7.1 の理由で送り直さない。hub と upstream の間で transport が送り直した要求が確認で断られた場合は、`upstream_unreachable`（502）で返るので、ここでも送り直さない（§7.1。【(A)。実装にそろえた（2026-12-06）。オーケストレーターの許可】）。`tools/call` に限らず、すべての要求で同じ（relay は method で分けない）。
- **読み（Q3 の実装で分かった（2026-12-07）。PR #60）:** 通知と host からの応答も、要求と同じに送り直す（method で分けない）。送り直しでも (1) か (2) で失敗したら、要求（batch で要求を含むものも）は error を受け（書けなければ `hub_unavailable`、2回目の `upstream_exited` は `hub_error` で、`relay_error` は `upstream_exited`）、要求を含まない行（通知と host からの応答）は stderr に1行（「could not be sent to the hub」）を出し、relay は動き続ける。送り直しの先から session の 404（§6.4）が返れば、ほかと同じに KindLost で終わる。relay が自分で取り消した POST（終わるとき）と、通知の期限（§6.3）が切れた POST は、(1) に当たらず、送り直さない。relay が error で終わる前には、答えのない要求の全部（貯めた、持っている、送っている途中、送り直しのために戻された）が §7.4 の error を受ける（§5.7、§6.4。例外は §16 の「M3 への申し送り」の「起動の失敗のとき、先に読んだ1行に error が返らない」）。hub を確かめ直す `connect` は、同じ hub で失敗したメッセージの間で共有する（それぞれの判定の時点で、session の有無が同じ間だけ。待ち行列を出てからヘッダを読むまでの間の変化は見ない。§14.2 の D8）。
- relay の1回とは別に、transport が自分で送り直すことがある（使い回した接続に1バイトも書けなかったとき。自動の `GetBody`。§6.3）。どちらも「何も届いていない」ときだけなので、合わせても二重の実行にはならない。
- (1) の「書き切れなかった」には、hub が本文を読む前に断って接続を閉じた場合（`EPIPE`）も入る。relay は keep-alive を切らない（§6.3）ので、64 MiB 以下の本文で hub の 503 が `EPIPE` に化けることはない見込み（調査の実測）。64 MiB を超える本文は送らない（§6.2）。
- **idle の接続が閉じる瞬間（B4）は、2つの区間で分けて考える:**
  - **hub と upstream の間（B4 の本体）:** upstream が idle の接続を閉じる瞬間に hub の転送が重なると、hub は 502 `upstream_unreachable` を返す（hub は `GetBody` を立てない。D51）。relay からは「書き切った後の 502」に見え、上の決まりでは送り直さない。決定（B4 = P1）: M2 ではこのまま（error を host に返す）にし、M4 で本物の upstream で起きるかを見る（採らなかった案は §14.4）。Go の `http.Server` の既定（`IdleTimeout` も `ReadTimeout` も 0）なら upstream は idle の接続を閉じない【推測。記憶による。このメモの作業では `net/http` を読み直していない。github-mcp-server が何を設定しているかも確かめていない】ので、github-mcp-server では起きない見込み【推測】。M4 で、github-mcp-server の HTTP server の idle timeout を、ソースか実測で確かめる（§16）。
  - **relay と hub の間:** hub は idle の接続を自分からは閉じない（§6.3）ので、起きるのは hub が止まる瞬間だけ。1バイトも書けなかった要求は transport が自動の `GetBody` で送り直す。B4 の判断には入らない。

## 8. 運転中に hub や upstream が終わったとき（D26 の見直し。B2 = K1、上限は K1b）

M1 の hub は、upstream が終わると自分も終わる（D26。終了コード 3）。M2 では、運転中の持ち主の確認の失敗でも hub は終わる（もう1本の判断点 2 = (a)）。M3 では、idle timeout でも hub は終わる。どちらの後も、host のセッション（relay）は続いている。

**注（2026-12-10。M4 の P5）:** idle での終了は M3 で入った（PR #75。D82、D84、D94）。idle の後の起動し直しも、起動し直しの上限（K1b。README の D64）に数える（D94。`docs/design/m3-lifecycle.md` §4.8）。

**決定（B2 = K1。2026-12-05）: D26 はそのまま。relay は、要求を送るときに hub がいなければ、もう一度 hub を確かめ、いなければ起動する（起動の手順は §5 と同じ。lock があるので、同じ key の relay のうち1つだけが起動し、ほかはそれを待つ）。** 起動し直しの前に、口 (iii)（前の hub が確認の失敗で止まった印）と上限（K1b）を見る（下）。採らなかった案（K1a、K2、K3）は §14.4。細部:

- きっかけは「要求を送ろうとして hub につながらない（ENOENT、ECONNREFUSED）」か「`upstream_exited`」だけ。relay は hub を見張らない（hub が終わっても、次の要求まで何もしない）。待っている要求は §7 のとおり失敗する。
- 起動し直した hub には、送れなかった要求を1回だけ送る（§7.5 の (1)、(2)）。
- **session を持つ（`Mcp-Session-Id` を受け取った）relay は、起動し直さない。** 新しい upstream はその session を知らない。relay はその要求に `session_lost` を返し、KindLost（終了コード 3）で終わる。github-mcp-server は session を持たない（README §4.4）ので、当たらない。
- **起動し直した hub が ready の前に失敗したら**、最初の起動の失敗（§5.7）と同じ扱いで、relay は終わる（その要求に error を返す。終了コードは §5.7 の対応で 1 か 2。§9.2）。同じ hub を待っていたほかの relay は §5.8（B7 = F1）。relay が終わるので、「以後は起動し直さない」の決まりは要らない。承認ダイアログが要求のたびに出ることはない（モデルが tool を自動で繰り返し呼んでも、relay はもういない）。
  - **ready の直後に終わった hub（読み。Q5b の実装で分かった（2026-12-07）。PR #64。もとは Q5b の作者の観察で、main のコードで確かめた）:** 自分が起動した hub が ready になった直後に終わっても（たとえば、ready の直後の運転中の確認の失敗で、終了コード 3 か 4）、relay がまだその hub を「使える」と見ていなければ、ready の前の失敗と同じ §5.7 の扱いになる（`internal/relay/start.go` の `start` は、自分の hub の health が「使える」でなく、その hub が終わっていれば `failed` に進む）。この relay は口 (iii) を見ずに終わる（口が呼ばれるのは起動の前だけ）。終了コードは §5.7 の表のとおり（hub が 1 で終われば 1、ほかは 2）。relay は lock を持ったまま `start-failed` を書こうとし、書けなくても元の Kind を返す（`start.go` の `failed` と `record`）。運転中の起動し直しでこうなったときは、口がすでに `respawns` に1行を書いた後（下の「口の中の順番と戻り値」）。ほかの relay がどうなるかは、短い ready を見たかでは決まらない。決めるのは、それぞれの `start` の呼び出しの `t0`、既知の socket の health、lock を取った後に読む `start-failed`。relay が使える hub を見れば、その `start` の呼び出しは成功する（短い ready の間に見た場合も、待つ間に別の relay が先に起動した hub を見た場合も。後者は `TestStartAfterNewSuccess`）。次の要求でつなぎ直しが要れば、§5.5 が新しい `t0` で始まる。lock を取った後に、`t0` 以後の `start-failed` があれば、口の前に §5.8 で終わる（一度つないだ relay でも、つなぎ直しを始めた後に starter が失敗を記録すれば、こうなる）。なければ、口（運転中の起動し直しなら、上限と口 (iii)）に進む。
- 起動し直すと、1Password の承認がもう一度出うる（hub が secret を捨てたので、secret のある config では、もう一度読む `op read` は避けられない。D26 と README §7 の「長寿命の token」のとおり）。承認は、利用者が tool を使おうとしたときに出うる。前の版は「承認がもう一度出る（…避けられない…）」「承認は…出る」。secret のない config では、hub は secret の解決を飛ばす【読んだ: `internal/hub/run.go` の `resolveSecrets`】。PR #66 の Codex の照らし合わせ（2回目）で、§16 の「出うる」にそろえた（2026-12-07）。
- 起動し直しの間、その要求は、古い hub が止まり終わるまで（lock が空くまで。docker で最大約 48 秒。D37）と、新しい hub の起動（既定で最大 140 秒。§5.5）を待つ。host の要求の期限がそれより短ければ、host の側で失敗に見える。
- 別の relay が先に hub を起動し直していれば、この relay は、ただ新しい hub につながる（気づかない）。stateless の upstream では問題がない。session を持つ upstream では、次の要求が 404 になり、上の `session_lost` に入る。

**起動し直しの上限（K1b。B2 の決定）**

運転中に終わった hub を起動し直し続けると、そのたびに承認ダイアログが出うる（前の版は「出る」。上の項と同じ理由で、PR #66 の Codex の照らし合わせ（2回目）でそろえた（2026-12-07））。落ち続ける upstream、ready の後に決まって持ち主の確認を落とす upstream、port に居座る相手（もう1本の判断点 2 = (a) で、運転中の確認の失敗で hub は止まる）では、起動し直しが続く（**起動し直しの連鎖**）。決定（B2 の上限 = K1b）は、これを key ごとに数える。

- **数え方:** key ごと。state dir に起動し直しの記録（`respawns`。時刻を1行ずつ。§3.1 の `RespawnsWithin`、`RecordRespawn`）を置き、運転中の起動し直しの前に、lock を持ったまま読む。直近 10 分に 3 回あれば起動し直さない。起動し直すときは時刻を書き足す。最初の起動は数えない（細部は下）。見せた文面の「server ごと」の server は、この key（hub の単位）のこと（§14.2 のオーケストレーターの注）。
- **承認ダイアログの回数（運転中の分）:** **上限が効く場合**（約 3.3 分より短い間隔で落ちる）は、開いているセッションの数によらず、key ごとに 10 分に 3 回で止まる。**上限が効かない場合**（ユーザーに見せた限定。§14.1）: (1) 約 3.3 分より長い間隔で落ち続ける upstream は止めない（使っている間、落ちるたびに承認。1時間なら最大で約 18 回）。(2) 上限に当たって relay が終わった後に、host が server を自動で起動し直すなら（C8）、そのたびに最初の起動として承認が1回足される（最初の起動は数えないため）。
- **引き換え:** state dir のファイルが1つ増える（M3 の掃除と `doctor` が知る）。上限に当たると、開いている全部のセッションが、次の要求で失敗して終わる（利用者は host で server を起動し直す。そのときの最初の起動は数えない）。ただし、上限を見るのは、既存の hub を再利用できず、運転中の起動し直しが要る relay だけ。新しい relay は、上限に当たっていても最初の起動ができ、ほかの relay は、その hub がある間は再利用できる（最初の起動は `TestRelayRespawnLimit` の3つ目の relay が見る。再利用は、口の前に使える hub を見つけた場合で、`start.go` の `start` と `underLock`【読んだ】。下の「口の中の順番と戻り値」）。前の版は、この条件を書いていなかった（PR #66 の Codex の照らし合わせで足した（2026-12-07））。
  - **注（2026-12-10。M4 の P5）:** M3 の運用コマンド（`ps`、`stop`、`logs`、`doctor`）は `respawns` を読まず、知らせない（`internal/ops` に `respawns` を読む所はない）。`respawns` の案内は、relay の stderr の「数え直すには消す」のまま（`docs/design/m3-lifecycle.md` §7.7）。

- 窓の長さと回数は目安。M4 で github-mcp-server の落ち方を見て直す（窓を長くする、回数を減らす、など）。
- **K1b の記録の細部:**
  - 書くのも読むのも、lock を持った relay だけ（B1 = L1 なので、起動し直す relay は `TryLock` で lock を持っていて、書き込みは lock で順番になる）。hub は数えない。上限に当たった後に来た relay も、順に lock を取って同じ記録を読むので、全部が止まる（運転中の起動し直しが要る relay について。新しい relay の最初の起動と、その hub の再利用は止まらない。上の「引き換え」。前の版は、この条件を書いていなかった（PR #66 の Codex の照らし合わせで足した（2026-12-07）））。
  - **「最初の起動」の定義:** その relay が、まだ一度もどの hub にもつながっていないときの起動（host が server を起動した直後の1回目）。数えるのは、つないだことのある relay が、hub がいなくなった後に行う起動し直しだけ。
  - **時計:** 壁時計（`time.Now` と記録の時刻）で比べる。時計が戻って記録の時刻が未来になったら、その行は窓の中として数える（上限を緩めない向き）。
  - **大きさ:** 書き足すときに、窓（10 分）より古い行を落として書き直す（`rename` で）。行は窓の回数の上限（3）を超えないので、ファイルは小さいまま。読めない行は窓の中として数える。
  - **書き直すときの、読めない行と未来の時刻の行（(A。レビューの後)。2026-12-05 の決定の差分のレビューの推奨 R4）:** `RecordRespawn` が書き直すとき、読めない行は落とし、代わりに now の行を1つずつ置く（数を減らさない。上限を緩めない向き）。未来の時刻の行は、そのまま残す（時計が戻った間は、上限が厳しくなる）。窓より古い行は落とす（上のとおり）。
  - **帰結（壊れた記録が起動し直しを止めること）:** 場合が2つある（(A。レビューの後)。Codex の試しのレビューの 4 で、条件を分けて書き直した）。
    - **止め続ける場合:** 読めない行だけで上限の数以上あるとき（(A。レビューの後)。Codex のレビューの A-1 で、条件を狭めた）。上限に当たっている間は `RecordRespawn` を呼ばないので、記録は書き直されず、読めない行は消されるまで、運転中の起動し直しを止め続ける。
    - **一時的に止まる場合:** それ以外で、窓の中に数える行が上限の数以上あるとき。読める行（過去の時刻の行は 10 分で、未来の時刻の行は時計がその時刻を過ぎてからさらに 10 分で）が窓を出れば、窓の中の数が上限を下回り、起動し直せる（未来の時刻の行が残るなら、10 分待っても戻らないことがある）。起動し直すとき、`RecordRespawn` が読めない行を now の行に置き換えるので、以後は読める行として 10 分で窓を出る。
    - どちらの場合も、最初の起動は数えないので、host で server を起動し直せば hub は起動して使える。KindLost で終わるのは、hub が終わった後の要求の時点で、窓の中の数が上限以上のとき（止まっている間は、運転中に hub が終わるたび（idle の終了（M3）を含む）に、開いているセッションが KindLost で終わる）。
    - **承認の回数:** 止まっている間、運転中の起動し直しの承認は出ない（fail-closed）。ただし、host が終わった server を自動で起動し直すなら（C8）、そのたびに最初の起動として承認が1回出る（上の「上限が効かない場合」の (2) と同じ）。
  - **直し方の案内:** 上限に当たった relay の stderr の1行に、記録のパスと直し方を入れる（「起動し直しの上限に当たった。`hub.log` を見る。数え直すには `<state dir>/respawns` を消す」）。利用者が消してよいのは `respawns` だけで、hub が動いていても消してよい（数え直しになるだけ。relay は lock を持って rename で書くので、消した後の書き込みは新しいファイルになる）。`hub.lock` と state dir は消さない（§5.1 の決まり）。**消すのと書き直しが重なる場合（(A。レビューの後)。Codex の試しのレビューの 8）:** 同じ key の relay が記録を読んでから rename するまでの間に利用者が消すと、古い行を含む記録が書き戻されうる【推測。手順からの推論】。その場合は数え直しにならないだけで、安全の向き（上限を緩めない）。案内の文は変えず、帰結としてここに書く。**確実に数え直すには、同じ key の書き手がいない時（その server を使っているセッションがない時）に `respawns` を消す**（(A。レビューの後)。Codex のレビューの A-2）。時間を待って戻るのは、上の「一時的に止まる場合」だけ（読めない行だけで上限以上なら、待っても戻らない。未来の時刻の行は、時計がその時刻を過ぎるまで窓を出ない）。読めない行がどこから来るかは、書き手が lock を持った relay だけなので、手で書き換えたか、書き込みの途中で終わった場合（rename で書くので起きない見込み【推測】）だけ。
  - state dir ごと消せば数え直しになるが、消してよいのは lock が取れたときだけ（§5.1 の決まり）なので、hub が動いている間には起きない。

- 上限に当たった relay は、その要求に error を返して KindLost（終了コード 3）で終わる（stderr に「起動し直しの上限に当たった。`hub.log` を見る。数え直すには `<state dir>/respawns` を消す」。上の直し方の案内）。relay は、ほかの relay が起動した hub の終了コードを知らないので、理由（upstream の終了、確認の失敗、idle の終了）では分けない（確認の失敗だけは、下の口 (iii) で分かる）。
- 理由（K1b）: 上限が効く場合の承認ダイアログの回数が、開いているセッションの数に比例しない（このツールの目的）。どの relay が気づいたかによらず同じ記録を見るので、K1a の穴（§14.4）がない。idle の終了（M3。既定 30 分）の後の起動し直しは、10 分の窓に収まらないので、ふつうの使い方では当たらない。**止められるのは、上限が効く速い連鎖まで。** ゆっくり落ち続ける形と、host の自動の起動し直しには効かない（上の「効かない場合」）。
- 数（10 分に 3 回）は目安（見せた限定のとおり、M4 で本物の upstream の落ち方を見て直す。窓を長くする、回数を減らす、など）。`relay.Options` の欄（§3.2 の `RespawnWindow`、`MaxRespawns`）にして、テストが変えられるようにする。

**host の自動の起動し直し（C8）:** relay が上限に当たって終わった後、または session を失って終わった後に、host が server を自動で起動し直すかは、まだ分からない（C8。relay が自分で終わる場合は未測定。手で止めた結果は §10.4）。起動し直すなら、そのたびに最初の起動として承認が出うる（K1b の記録では数えない。B2 の決定に添えた限定）。起動し直さないなら、利用者が host で server を起動し直す（案内は stderr の1行）。どちらでも relay の動きは変えない見込み。

**もう1本のメモの決定との関係:**
- もう1本の判断点 1 = (a)（起動のときに確認が失敗したら、止まるだけ）: ready の前の失敗で、relay は §5.7 のとおり終わる（起動し直さない）。`hub.StartBudget` の `ready_timeout` は1回分（§3.4）。
- もう1本の判断点 2 = (a)（運転中に確認が失敗したら、以後を断り、upstream を止め、hub も止まる）: K1 の起動し直しの経路に入る（次の要求で、relay は起動し直してよいかを確かめ、口 (iii) の印があれば終わる。前の版は「承認がもう一度出る」。確認の失敗のふつうの経路では、印で断られ、追加の `op read` はない（`TestRelayNotVerifiedHub` では計1回。secret のない config では、最初から 0 回。§7.1 の「読み」）。PR #66 の Codex の照らし合わせで直した（2026-12-07））。決まって落とす upstream や居座る相手での連鎖は、口 (iii)（確認の失敗の印。下）と上限（K1b）が止める。
- もう1本の判断点 3 = (a)（終了コード 3 の意味を広げる）: relay の動きは変わらない（relay は、自分が起動していない hub の終了コードを知らない）。確認の失敗で止まった hub は、子を止めきれなければ終了コード 4（`PhaseCleanup`）で終わる（もう1本の §6.2、§6.3 の 4。`internal/hub/run.go` の `finish`）が、これも relay の動きを変えない（下の口 (iii) は終了コードを見ない）【(A)。実装にそろえた（2026-12-06）。オーケストレーターの許可】。
- もう1本の判断点 7 = (e): K1 には効かない（§5.3、§11 に効いた）。

**「起動し直しても同じになる」を hub から relay に伝える口（もう1本のメモ §10.3.1 の案 (i)〜(iv)。案の名前はもう1本と同じ）: (iii) と (iv) の併用に決まった（オーケストレーターの決め。§14.2）。** 下の表は、決めたときの relay の側の評価（採らなかった (i) の単独と (ii) は §14.4 にも）:
- 口が届くべき相手は、**その hub を起動していない relay も含めた全部**。そうした relay は、hub がいなくなったことに、次の要求で（つながらない、か `upstream_exited`）気づくだけで、hub の終了コードも、health（hub が終わった後は答えない）も見られない。`X-Relay-Error` は、その瞬間に要求を送った relay にしか届かない。

| 案（もう1本の名前） | relay が受けられるか | relay の側の評価 |
|---|---|---|
| (i) code を見て止める（`upstream_not_verified` を受けた relay は、その key の hub を起動し直さずに KindLost で終わる） | 受けられる（hub の変更は要らない） | 届くのは、latch から `Done` までの間に要求を送った relay だけ。ほかのセッションの relay は起動し直す。一時的な失敗でも止まる。単独では足りない（採らなかった） |
| (ii) hub が理由を state dir のファイルに残す（`last-exit` など） | 受けられる。全部の relay に届く | hub に state dir のパスを渡す引数が要る（socket は §4.4 の代わりの置き場所で state dir の外に出うるので、socket のパスからは分からない）。hub が relay の取り決めを1つ知る（採らなかった） |
| **(iii) `hub.log` の固定の行（採った）** | 受けられる。全部の relay に届く（同じ key の relay は同じ `hub.log` を知っている。§4.3） | hub の変更は要らない。行の level と文の両方が、2本のメモの間の契約（下） |
| **(iv) 起動し直しの間隔で絞る（採った）** | 受けられる（hub の変更は要らない） | B2 の K1b（key ごとに 10 分に 3 回）がこの形。理由を知らずに、承認の回数を絞る。印の口ではないので、(iii) と併せて使う |

- **口 (iii) の決まり（契約）:** もう1本の §6.3 の 4 の固定の文（`the upstream was stopped because its port could not be verified`）を、hub は `level=ERROR` で、属性を付けずに出す（もう1本の契約。§11.2 の 9）。relay は、行頭の2つ目の欄がちょうど `level=ERROR` で、`msg=` がその文と一致する行だけを印とする（§5.7 と同じ選び方。もう1本の §5.4 の別の固定の文は印にしない）。level と文のどちらかを変えるときは、2本を同時に直す。
  - **行が出る場合と、出ない場合**【(A)。実装にそろえた（2026-12-06）。オーケストレーターの許可。前の版は、行が出る hub の終わり方を終了コード 3 だけとして書いていた】（もう1本の §5.1 の「latch による自己停止と `Err`」、§6.2、§6.3 の 4。`internal/hub/run.go` の `Run` と `finish`、`internal/upstream/exec.go` の `latch`）:
    - 出る: 運転中の確認の失敗で hub が upstream を止めたとき。子が止まれば終了コード 3、止め方が子の終わりを確かめられなければ終了コード 4（`PhaseCleanup`）で、どちらでも同じ行を1度だけ出す（4 のときは、続けて後始末の失敗の ERROR の行も出る）。どちらの場合も、hub は終わる前に socket を消し、終わると lock が空く。relay は行を印として読み、終了コードを見ないので、口 (iii) は 4 でも同じに成り立つ（新しい hub は新しい port を使う。子が残っていれば、M3 の掃除の対象）。
      - **注（2026-12-10。M4 の P5）:** M3 は、残った子を消さず、知らせるだけにした（D76。§5.6 の注）。
    - 出ない: hub が自分で upstream を止め始めた後（取り消し、signal などで `Stop` が latch より先に呼ばれた後）の確認の失敗。upstream は確認の失敗に数えず、latch を立てず、§5.4 の error の行も出さない（PR #51）。取り消しと確認の失敗が重なり、hub が取り消しを先に選んだ場合も、この行は出ない（終了コード 0。後始末に失敗すれば 4）。そのため、ふつうの停止の後に印は残らず、起動し直しは上限（K1b）だけで決まる。
- **読む時と範囲:** relay は、運転中の起動し直しの前に（lock を持ったまま、上限（K1b）を見る前に）、`hub.log` の末尾から、直近の `hub is ready` の行より後（前の hub の分）を読む（細部は下の「範囲と見分け方」。~~大きさの上限つき。上限を超えたら、印はないものとして扱い、上限（K1b）に任せる。~~ 前の版のこの扱いは、下の「ready の行が1つもなければ、読んだ範囲の全部を見る」に替えた（(A)。オーケストレーターの判断（2026-12-06））。印があれば、起動し直さずに、その要求に error を返して KindLost（終了コード 3）で終わる（stderr に「hub は upstream の port を確かめられずに止まった。`hub.log` を見る」）。印がなければ、上限（K1b）を見て、起動し直すかを決める。
- **範囲と見分け方（(A)。オーケストレーターの判断（2026-12-06）。B2 の決定の細部。前の版は §16 で未決としていた）:**
  - **読む範囲:** `hub.log` の末尾から、上限つきで読む。上限の値は Q5b が決める（64 KiB 以上）。読み始めが行の途中に当たったら、最初の欠けた行は捨てる。
  - **確定した形（Q5b の実装で分かった（2026-12-07）。PR #64。`internal/relay/relay.go` の `stoppedNotVerified`、`readyLine`、`fixedLine`。テストは `TestStoppedNotVerified`）:**
    - 上限は 64 KiB（定数 `markReadLimit`。メモの下限の値。Q5b の作者が「任せる」の範囲で決めた）。開いた `hub.log` の、その時点の大きさの末尾 64 KiB を読む（ファイルがそれより小さければ全部）。
    - 範囲の先頭が行の頭かどうかは、範囲の1バイト前を一緒に読んで決める（そのバイトが改行なら、最初の行は欠けていない）。行の途中なら、最初の改行までを捨てる。範囲の先頭が行の途中で、範囲に改行が1つもなければ（範囲が1行の一部だけなら）、印はない。最後の行は、改行で終わっていなくても1行として見る。
    - 行は改行で分け、頭から順に見る: ready の行で印を消し、固定の行で印を立てる（「最後の ready の行より後に固定の行がある」と同じ。ready の行が範囲になければ、範囲の全部を見る）。ready の行と固定の行の見分け方は、下の「`hub is ready` の行」と「固定の行」の項のとおり（属性のない ready の行も ready の行）。
    - `hub.log` がなければ、印はない（Q5b の作者が決め、オーケストレーターが PR #64 のレビューの扱いで認めた）。ほかの失敗（開けない、大きさを取れない、読めない。`hub.log` がフォルダのときを含む）は、起動の前の state の失敗で、KindPrecondition（§5.7 の細部。下の「口の中の順番と戻り値」）。そのエラーの文は、server 名、`hub.log` のパス、失敗の分類（`errorClass`）を含み、ログの中身は引かない（読んだ中身は、どこにも出さない）。
  - **境目:** 読んだ範囲の中の、最後の「`hub is ready` の行」より後を見る。読んだ範囲に「`hub is ready` の行」が1つもなければ、読んだ範囲の全部を見る（最後の ready の行は読んだ範囲より前にあるので、読んだ範囲は全部、その後に書かれたもの）。
  - **「`hub is ready` の行」:** 行を空白で分けた最初の欄が `time=` で始まり、2つ目の欄がちょうど `level=INFO`、その後ろが `msg="hub is ready"` で始まり、その直後が空白か行末の行。実装の行は `time=<時刻> level=INFO msg="hub is ready" name=<name> socket=<path> key=<key>` の形（`internal/cli/hub.go` の `slog.NewTextHandler`（`ReplaceAttr` も `With` もない）と、`internal/hub/run.go` の `log.Info(msgReady, readyAttrs...)`。`msgReady` は `hub is ready`。属性は `name`、`socket`、key があれば `key`）【読んだ】。
  - **固定の行:** 最初の欄が `time=` で始まり、残りがちょうど `level=ERROR msg="the upstream was stopped because its port could not be verified"` の行（引用符を含む。後ろに何も続かない。属性なしの契約）。実装の行はこの形（`run.go` の `log.Error(msgStoppedNotVerified)`。属性を渡していない）【読んだ】。hub の CLI が最後に stderr に書くエラーの行（`mcp-repo-relay: hub: the upstream was stopped because ...`）は `time=` で始まらないので、当たらない【読んだ: `internal/cli/hub.go`】。
  - **印:** 境目より後に固定の行が1つでもあれば、印あり（起動し直さない）。終了コード 4 の経路で、後ろに後始末の失敗の ERROR の行が続いても同じ。
  - **受け入れること:** upstream の出力も `hub.log` に入る。pipe を通した出力は、1行ずつ `level=INFO msg="upstream output" line="..."` の値に引用される（改行も逃がされる）ので、それだけでは `time=` で始まる行は作れない【読んだ: `internal/upstream/exec.go` の `cmd.Stdout`、`cmd.Stderr` と `run.go` の `msgUpstreamOutput` の行】。しかし upstream は利用者と同じユーザーで動くので、`hub.log` を自分で開いて、同じ形の行を書き足せる【推測。試していない】。そのため upstream は、境目を動かしたり、印を作ったりできる。upstream は token を渡す相手で、これでできるのは、自分の hub の起動し直しを止めるか、上限（K1b）つきで続けさせることだけなので、受け入れる。
  - **範囲が2つの hub にまたがる場合:** ready の前に失敗した hub は `hub is ready` の行を書かないので、範囲は、最後に ready になった hub と、その後に ready の前で失敗した hub の分にまたがりうる。固定の行は運転中の確認の失敗でだけ出る（ready のときの確認の失敗は `PhaseUpstream` で、固定の行は出ない。固定の行を出すのは `run.go` の、ready の行の後の `select` の後の2か所だけで、`Error.Error()` がこの文を使うのも `PhaseRuntime` のときだけ）【読んだ】ので、困らない。
- (iv)（K1b）が、印のない連鎖（落ち続ける upstream、一時的でない別の理由）を、上限が効く場合に止める。

**口の中の順番と戻り値（Q5b の確定した形。PR #64。2026-12-07）**

- 口は `internal/relay/relay.go` の `respawnGate`（starter の `allowStart`。§13.3 の Q4 の差し込み口）。`Run` は中継の `connect` を `newConnect` で作り、呼び出しごとの session の有無を口に渡す（中継は `connect` を同時に2回呼ばない）。口が呼ばれるのは、lock を取った後で、`start-failed` の確認と health の確かめ直しで使える hub が見つからず、期限と取り消しもまだのときだけ（§5.5 の擬似コード。口の前に確かめる経路（lock の前の既知のパス、lock の後の既知のパス）で使える hub が見つかれば、口を呼ばずにそれを使う。選び直した代わりの socket で初めて見つかった hub は、口が許した後（運転中の起動し直しなら、記録を書いた後。最初の起動では記録を書かない）に使われる（`start.go` の `underLock`）。`start-failed` が t0 以後なら、口の前に §5.8 で終わる）。
- **順番（オーケストレーターが Q5b の前に決めた（2026-12-07））:** (1) 最初の起動（`respawn=false`）は何も見ずに「よい」（数えない）。(2) session を持つなら KindLost（上の session の項、§6.4）。(3) 口 (iii) の印があれば KindLost。(4) 上限（K1b）: `RespawnsWithin` が、`RespawnWindow`（0 なら 10 分）の中に `MaxRespawns`（0 なら 3）以上を数えれば KindLost。(5) それ以外は、`RecordRespawn` で1行を書いてから「よい」。断るとき（(2)〜(4)）は、記録を書かない。テストは `TestRespawnGate`（`internal/relay`）。
- **戻り値（オーケストレーターが 2026-12-07 に決めた。PR #64 のレビューの C1）:** 口が断ると決めたとき（session、印、上限）は KindLost（終了コード 3）。決めるために要る state（`hub.log`、`respawns`）を読めない、書けないときは KindPrecondition（終了コード 1）。理由: starter の中のほかの state の失敗（`TryLock`、stale な socket の片づけ、`hub.log` を開くこと。§5.7 の細部）と同じ扱いにする。利用者が直すのは環境（state dir の中のファイル）で、stderr の行がパスを示す。`internal/relay/start.go` の `allowStart` のコメントは、PR #64 でこの文に合わせた（コメントだけ）。記録の中の読めない行は、これに当たらない（窓の中に数える。上の K1b の細部）。KindPrecondition になるのは、記録そのものを読めない（開けない、読めない、大きさの上限を超える）ときと、書けないとき。
- **stderr:** 口は stderr に何も書かない。断った理由は `*relay.Error` の文で、cli が接頭辞つきの1行で出す（`internal/cli/relay.go` の `relayExitCode`）。文（英語。Q5b の作者が「任せる」の範囲で決めた）:
  - 上限: `the hub for "<name>" reached the limit of <N> starts within <window> after it ended while running; the relay does not start it again; see "<hub.log>"; to count again, remove "<state dir>/respawns"`（上の「直し方の案内」。記録のファイルの名前 `respawns` は、relay の側でも定数に持つ。`state` にパスを返す関数を足すのは、後の PR の候補（オーケストレーターの答え。PR #64 のコメント））
  - 印: `the hub for "<name>" stopped because the port of its upstream could not be verified; the relay does not start it again; see "<hub.log>"`
  - session: `the hub for "<name>" ended while the relay held a session, which a new hub would not know; the relay does not start it again; restart the server in the host`
- 中継から見た形: 口が断ると `connect` が失敗する。ふつうの失敗の経路（`internal/relay/proxy.go` の `connectFailed` から `fail`）では、relay がすでに取り込んで、まだ答えていない要求が §7.4 の error（session があれば `session_lost`、なければ `hub_unavailable`）を受け、relay は口が返した元の Kind で終わる（§13.3 の Q5a）。親の `ctx` が取り消された後は、この経路を通らない（`stop` で終わる。§9.2）。reader がまだ渡していない1行は、error を受けない（§16）。

**分かっている限り（Q5b。PR #64 の本文の「Known limits」。2026-12-07）**

- **記録が、起動より1行多くなる（オーケストレーターが Q5b の前に受け入れると決めた（2026-12-07）。直さない）:** 口が「よい」と答えて記録を書いた後でも、起動しないことがある。PR #64 の本文の例は、新しく選んだ代わりの socket に何かが答える、期限、取り消し。ほかに、代わりの socket の選び直しの失敗、stale な socket の片づけの失敗、実行ファイルの解決、`hub.log` を開くことと stat、pipe を作ること、子に渡す fd の一覧、`cmd.Start` の失敗もある【読んだ: `start.go` の `underLock`、`spawn`】。「よい」と答えたが起動しなかった試みごとに、記録が1行多くなる。どれも、上限が厳しくなる向き。
- **D8（§14.2）:** 見に行く間に session が来た場合、その見に行き（`session=false`）が hub を起動し直していれば、記録を書いて起動した後（記録は1行）。D8 の2回目（`session=true`）は、その新しい hub がまだ使えれば、見つけて使う。その hub も止まっていれば、口が KindLost を返し、起動せず、記録を足さない（すでにある1行はそのまま）。口が断るのは、新しい起動が要るときだけ（`TestConnectRespawn/D8`）。
- **host が新しく起動した relay は数えない:** relay の側で共通なのは、新しいプロセスの最初の起動を数えないこと（上の「上限が効かない場合」の (2)。ユーザーに見せた限定）。§10.4 の例: Cursor（IDE）が、止まった server を 300 秒後に起動し直したこと（手で SIGTERM か SIGKILL を送った回の観測。relay が自分で終わる回は未測定）と、Codex の短い起動（tool の一覧を取るための起動を含む。「119 秒後」の件は、`/mcp` を開いたことによる起動と読んだ。オーケストレーターの読み）。Q5b は、これを止める仕組みを足していない（オーケストレーターが Q5b の前に決めた（2026-12-07））。
- **state dir の中のファイルが FIFO のとき（PR #64 の Codex のレビューの C2。直さない。オーケストレーターの判断（2026-12-07））:** `hub.log` か `respawns` が書き手のいない FIFO だと、口の読み取りの `open` が待ち続け、relay は key の lock を持ったまま止まる（PR #64 の本文）。同じ形は、`internal/state` の `readSmallFile` を通す読み取り（`start-failed`、`respawns`、`socket-path`）と、`start.go` の `hub.log` の読み取り（`hubLogLines`）にもあるので、口だけを直してもそろわない【読んだ: どれも待たない指定なしの `os.Open`。FIFO で実際に止まるかは、このメモの作業では試していない】。state dir は利用者だけのもの（作るときは 0700。既存のフォルダは §4.3 の条件: 自分の持ち物で、symlink でなく、group と other のビットが 0。`state.Open` が確かめる）。口の中で止まるのは、口が読む `hub.log` か `respawns` が FIFO のときだけ。`start-failed` と `socket-path` は、口の前に読む（`start.go` の `start` は lock の前に `socket-path` を、`underLock` は lock を取った後で口の前に `start-failed` と `socket-path` を読む）ので、これらが書き手のいない FIFO なら、口に着く前に止まりうる（lock の後の読み取りなら、lock を持ったまま）【推論。試していない】。ただし `socket-path` のファイルを読むのは、ふつうの `hub.sock` のパスが長さの上限を超えて、記録を読む場合だけ（収まれば、`state` の `SocketPath` はそのパスをすぐ返し、ファイルを開かない）。M3 のレビューの候補（§16）。
  - **注（2026-12-10。M4 の P5）:** M3 で直った（PR #76。`docs/design/m3-lifecycle.md` §0.4 の M2-16、§9.2）。state dir の中のファイルを読む所は `state.OpenPrivate` を通り、待たずに開き（`O_NONBLOCK`、`O_NOFOLLOW`）、開いた fd で、通常のファイルで、自分のもので、group と other のビットが 0 であることを確かめる。README §10 の D の番号はない。

## 9. signal、終了コード、stderr

### 9.1 signal（S13、D45 の relay の分）

- relay の入口（`internal/cli` の `runRelay`）で捕まえる（D45 と同じ理由: テストが入口を直接呼ぶ）。signal の扱いは `main.go` に置かない（前の版は「`main.go` は変えない」。PR #62 は、`cli.Run` に `stdin` を渡すために `main.go` を変えたが、signal は置いていない）。
- SIGINT、SIGTERM、SIGHUP: 1回目で穏やかに止まる（stdin を読むのをやめ、待っている要求を取り消し、§6.7 の形で `DELETE` を試みて（`DELETE` 自体の期限は 1 秒。送れない場合は §16）、終了コード 0）。入口は、それを最大 1.5 秒待つ（下の `signalGrace`）。前の版は「session があれば DELETE を送って（期限 1 秒）」「全体の上限は約 1 秒」（Q5a の実装に合わせて直した。2026-12-07。PR #63 の Codex の照らし合わせ）。**2回目は、すぐに終わる**（hub と違い、relay には最後まで済ませる後始末がない。hub は止めない）。hub の処理（`stopOnSignals`）は流用しない（2回目を無視する作りなので）。
- hub の起動を待っている間の signal も同じ（hub は止めない。§5.5）。
- **入口の確定した形（Q5a の実装。PR #62。2026-12-07）:**
  - 1回目の signal: 入口は仕事を取り消し（`cancel()`）、入口の仕事（`relayMain`。その中の `relay.Run`）が戻るのを、最大 `signalGrace`（既定は `defaultSignalGrace` の 1.5 秒。`DELETE` の 1 秒と余裕。`internal/cli/relay.go`）待つ。上限を過ぎたら、待たずに終了コード 0 で戻る（stdout を読まない host が、relay の書き込みを止めうるため）。
  - 2回目の signal: すぐに終了コード 0 で戻る（後始末の途中でも）。
  - 1回目の signal の `DELETE` は、§6.7 の形で試みる。stdout への書き込みが詰まっている間は送られない（§16 の Q5a の分かっている限り）。
  - **signal の後の終了コード（オーケストレーターが 2026-12-07 に決めた。PR #62 のレビューの I1、I3）:** 入口が最初の signal を扱うときに、すでに届いていた結果は、その終了コード。それより後に届いた結果、2回目の signal、猶予の満了は、どれも終了コード 0（後に届いた結果は、`relay.Run` の `*relay.Error` も、入口の手順の失敗も）。実装では、`awaitRelay` が signal を受けたときに `done` を待たずに1回だけ確かめ、空なら印を立ててから `cancel()` を呼ぶ。そのため、確かめた後で `cancel()` の前に届いた結果も 0 になる（`internal/cli/relay.go`）。signal と結果がほぼ同時なら、確かめた時点で届いていた結果だけが、その終了コードになる（その結果は signal で起きたものではなく、外からは「結果が先に来た」と区別できない）。§5.7 の細部の「Q5a も付け替えない」は、これで取り下げた。
  - `os.Stdin` と `os.Stdout` は閉じない。まだ読み書きしているものは、プロセスの終わりとともに終わる。
  - signal の channel は、入口が戻るときに `signal.Stop` で放す（同じプロセスで呼んだ側に返すため）。入口が放すのは、自分の2つの channel（SIGPIPE と、止まる signal）だけ。入口が戻ってからプロセスが終わるまでに来た signal は、ふつうの CLI では既定の動き（止まる signal ではプロセスの終わり）になり、プロセスが signal で終わりうる（§16）。
  - 標準の `log` の向け先は、入口が戻っても戻さない（hub の入口と同じ。relay の `http.Transport` が、その後にも書きうるため。§9.3）。
- SIGPIPE: D46 と同じ形（誰も読まない channel で `Notify`）。stdout と stderr の書き込みは EPIPE を返すだけになる。
- relay は、自分が起動した hub に signal を送らない。例外は §5.5 の時間切れの SIGTERM だけ。

### 9.2 終了コード

| 終了コード | 意味 | `relay.Error` の Kind |
|---|---|---|
| 0 | stdin が閉じた、host が stdout を閉じた、signal で止まった（入口が signal を扱った後は、Kind と結果の有無を問わない。下の「signal の後の結果」） | （nil。signal を扱った後は、どの Kind でも） |
| 1 | コマンドラインの誤り、予約名、repo root が分からない、config がない・読めない・誤り、state dir が自分だけのものでない、socket のパスが収まらない、socket に別の key の hub がいる、**hub が ready の前に終了コード 1 で終わった**（自分が起動した hub か、`start-failed` の記録で知った別のセッションの hub。運転中の起動し直しのときも）。**Q5b の反映で足した（2026-12-07）:** 起動の前の state の失敗（§5.7 の細部にある前からの決まりで、この表には書いていなかった）。運転中の起動し直しの口が、決めるために要る state（`hub.log`、`respawns`）を読めない、書けない（§8 の「口の中の順番と戻り値」。オーケストレーターが 2026-12-07 に決めた。PR #64 のレビューの C1） | KindPrecondition（と cli 自身の誤り） |
| 2 | hub を ready にできなかった（hub が ready の前に 1 以外で終わった、待つ時間を超えた、別のセッションの起動が 1 以外で失敗した。運転中の起動し直しのときも） | KindStart |
| 3 | 運転中に hub か session を失い、続けられない（§6.4、§8。起動し直さない場面と、起動し直しの上限に当たった場面） | KindLost |

- **signal の後の結果（オーケストレーターが 2026-12-07 に決めた。§9.1）:** 入口が最初の signal を扱うときに、すでに届いていた結果は、その終了コード。それより後に届いた結果、2回目の signal、猶予の満了は、どれも終了コード 0（「signal で止まった」）。上の表の Kind と、結果があるかによらない。中継は、`ctx` が終わった後の `connect` の失敗を捨てて nil を返し（§13.3 の Q5a）、入口の手順（`relayMain` の `fail` を通る失敗）も、`ctx` が終わった後は stderr に書かずに 0 を返す（`internal/cli/relay.go`）。starter が stderr に書いた行と、`start-failed` の記録は残る（§5.7）。
- `--help` は 0（hub と同じ）。README §8 の「0 = 正常、1 = 設定や前提のエラー、2 = hub の起動失敗や承認 timeout」に合う。3 は足す（§15）。
- host は終了コードをふつう見ない【推測】。利用者に見えるのは stderr（host のログ）。

### 9.3 stderr

- relay が書く行は、どれも `mcp-repo-relay: ` で始まる（usage を除く）。slog は使わない（relay のログは少なく、利用者が host のログで読むので、文の形にする）。例外は §5.7 で `hub.log` から写す行で、hub の行をそのまま写し、前に relay の1行、最後に `hub.log` のパスの1行（どちらも接頭辞つき）を置く（(A)。Q4 の実装で分かった（2026-12-06）。オーケストレーターの許可）。
- 出すもの: 起動の待ちの1行（§5.5）、起動の失敗と `hub.log` から写した行（§5.7）、hub を失ったこと、通知の失敗（§7.2）、relay の不具合と思われる応答（§7.1）、stdin の途中で切れた行。
- 出さないもの: §3.2 の規則のとおり。要求ごとのログは出さない（M2 では debug の口も作らない）。
- 標準の `log` は、relay の入口で、中身を出さず固定の1行だけを出す writer に向ける（hub の `withheldLogWriter` と同じ形。relay の `http.Transport` が、hub ごしに届いた upstream のバイト列を `Unsolicited response` で引用しうるため。D34 の考えを relay に当てる）。
- **入口の確定した形（Q5a の実装。PR #62。2026-12-07）:** 入口は stderr を1回だけ lock つきの writer で包み、標準の `log` の writer（固定の1行 `msgRelayStandardLogWithheld` を書く `relayLogWriter`）、cli の診断の行、`relay.Options.Stderr` が、その同じ writer に書く（オーケストレーターが 2026-12-07 に決めた。PR #62 のレビューの I7）。`relay.Run` の中の包み（起動と中継が共有する lock つきの writer。§13.3 の Q5a）も残る（同じく、オーケストレーターの判断）。`slog.SetDefault` は使わない。
- **フラグの誤り（Q5a の実装。PR #62 のレビューの I4 を受けて直した形）:** `flags.Parse` が失敗したとき、`flag` の文言（引数を引用し、改行も含みうる）は出さず、固定の1行（「the flags are not valid」）と usage を出して終了コード 1。フラグの後の余分な引数、明示的に空の `--config`、`-` で始まる最初の引数も、引数を写さずに、それぞれ別の固定の1行と usage で終了コード 1（§3.5）。relay のフラグの `--help` は usage を出して 0。第1引数の `-h`、`--help`、`--version` は、relay の入口より先に `cli.Run` が扱う。
- `*relay.Error` でないエラー（`relay.Run` の契約の外）は、型の名前だけを出して終了コード 1（`relayExitCode`）。

## 10. プロトコルの版（D14。(C)）

（2026-12-06）host の確認の最小限の回と続きの回の結果を、§10.1 の後半、§10.2、§10.3、§10.4 に入れた。この節の (C) のうち、C1、C2 は埋まった（場合 2）。C3 と、C7、C8 の一部は、まだ (C) のまま。

### 10.1 分かっていること（前半の箇条書きは host の確認の前から分かっていたこと。確認の結果は後半の表）

- Claude Code の新しい runtime は stdio の server に 2026-07-28 を尋ねることがあり、尋ねるのを 7 日間省くことがある【読んだ: `progress.md` §2、手順書 §4.1。公式ドキュメントの要約】。
- MCP の Go SDK v1.8.0 の client は、`server/discover` にどの error code を返しても `initialize`（2025-11-25）に戻る【読んだ: 手順書 §8。SDK での実測の記録】。host がこれと同じかは、確認の前は分からなかった（結果は下の表。Codex は `-32022` では同じプロセスで戻らない）。
- Codex の `startup_timeout_sec` の既定は 10 秒【読んだ: 手順書 §4.2】。Cursor のドキュメントは `type: "stdio"` を必須としている【読んだ: `progress.md` §2】。
- github-mcp-server（v2.3.0）は、`initialize` に 2026-07-28 を求められると 2025-11-25 で答える【読んだ: 調査メモ §3.5】。

**host の確認の結果（(A)。結果を反映（2026-12-06）。オーケストレーターの許可）。** ユーザーが本物の host で行った最小限の回と続きの回。詳細は手順書 §6.1、§6.2（このメモの作業では実行していない。【読んだ: 手順書と、オーケストレーターのまとめ】）。

| host（版） | 最初のメッセージ | `-32601` の後 | `-32022` の後 | `-32603` の後 |
|---|---|---|---|---|
| Claude Code（A は 2.1.332 で環境変数なし。B は 2.1.337 で `MCP_SDK_GENERATION=v2`、`MCP_PROTOCOL_NEGOTIATION=auto`。D、D2 も 2.1.337。A で試したのは `-32601` だけで、3つの code を比べたのは 2.1.337） | どの回も `server/discover`（`_meta` の版は 2026-07-28） | 同じプロセスで `initialize`（2025-11-25） | 同左 | 同左 |
| Codex（`codex-cli` 0.174.0） | `server/discover`（同） | 同じプロセスで `initialize`（2025-06-18） | 何も送らずに stdin を閉じ、約 260 ms 後に server を起動し直して、`initialize` から（毎回） | 同じプロセスで `initialize`（2025-06-18） |
| Cursor（IDE 3.33.23） | `initialize`（2025-11-25） | 送らないので対象外 | 同左 | 同左 |
| cursor-agent（2026.12.04-3564be9。対話） | `initialize`（2025-11-25） | 同上 | 同上 | 同上 |

- Cursor のドキュメントは `type: "stdio"` を必須としているが、`type` のない server も、Cursor（IDE）と cursor-agent で起動され、握手した（C5）。
- 上の Go SDK の client と違い、Codex は `-32022` では同じプロセスで戻らない。

### 10.2 確認の結果によらず決まっていること（実装はこのとおり）

- relay は `server/discover`（method の名前で見る）を hub に送らない（D14）。単独で `id` のある `server/discover` には、自分で JSON-RPC の error（下の code）を返す。**hub の起動を待たずに、すぐ返す**（§5.5。host の起動の待ち（C3）に当たらないように）。batch と `id` のないものは、下の2つの決まりのとおり（hub の起動を待っている間も同じ）。
- error の code と message は、relay の定数1か所に置く（確認の後に差し替えるだけにする）。**確定した値は `-32601`（`Method not found`。手順書 §6.3 の第一候補）**（(A)。結果を反映（2026-12-06）。オーケストレーターの許可。§10.3 の場合 2。code の選択はオーケストレーターの判断（2026-12-06）: `server/discover` を送る2つの host がどちらも同じプロセスで戻った code。`-32022` は、Codex が server を起動し直すので採らない。前の版は「仮の値は `-32601`」）。
- **`server/discover` を含む batch は、hub に送らない。** batch の中の要求（`id` のあるもの）の各 `id` に、`-32600`（Invalid Request）の error を返す（オーケストレーターの判断（2026-12-06）。§14.2 の「Q3 の前の決め 2」。§6.1）。
- **`id` のない `server/discover`（通知の形）は、hub に送らずに捨てる。** stderr にも出さない（同。§14.2 の「Q3 の前の決め 3」）。
- **読み（Q3 の実装で分かった（2026-12-07）。PR #60）:** code と message は `internal/relay/errors.go` の1か所にあり、message は `mcp-repo-relay: server/discover is not supported; use initialize`。単独の要求への答えには `data` を付けない（`code` と `message` だけ。§7.4 の `data` は付かない）。すぐ返すのは、中継がその行を取り込めたとき。通知の status を待つ間（§6.6）と、待ち行列がいっぱいの間（§6.2）は、その後ろの `server/discover` も待つ（「すぐ返す」は hub の起動を待たないという意味）。
- `initialize` は素通しする（host が 2026-07-28 を名乗っても、upstream が版を選ぶ）。relay は応答の版を読んで `MCP-Protocol-Version` を付ける（§6.4）。
- relay と hub は、2026-07-28 のヘッダ（`Mcp-Method`、`Mcp-Name`、`Mcp-Param-*`）を作らない。hub は `Mcp-` のヘッダを通す（M1）ので、作ることになっても hub は変えずに済む（M1 のメモ §6.2）。
- 新しい握手のメソッドが `server/discover` でなかった場合（手順書 §6.3 の最後の行）は、その名前を同じ定数の並びに足す。

### 10.3 確認の結果で変わること

| 場合 | 確認の結果 | relay の実装 | 変わる節 |
|---|---|---|---|
| 1 | どの host も、どの設定でも `initialize` を先に送る | 10.2 のまま（`server/discover` の扱いは予防として残す） | なし。README の D14 に結果を書く |
| 2 | `server/discover` を先に送る host があり、`-32601` で `initialize` に戻る（**2026-12-06 の結果は、これ**） | 10.2 のまま | なし。README の D14 に結果と code を書く（2026-12-06 に書いた） |
| 3 | 戻る host があるが、`-32601` では戻らず、別の code（例: `-32022` と `data.supported`）なら戻る。全部の host が戻る code がある | 定数の code（と `data`）を、全部の host が戻ったものに替える | §10.2 の仮の値 |
| 4 | どの code でも戻らない host がある（**2026-12-06 の結果は、これに当たらない**） | ユーザーの判断（README の D14 の変更）: (a) relay でヘッダを作る（§6.1 の読む範囲が広がる。`tools/list` の応答から `x-mcp-header` を覚え、`tools/call` ごとに `Mcp-Param-*` を作る。go-sdk の `mcp/streamable_headers.go` が参照の実装。調査メモ §4.3 の案2）、(b) その host を v1 の対象から外す、(c) host の設定で従来の握手に固定する（Claude Code の `MCP_PROTOCOL_NEGOTIATION=legacy`。手順書 §4.1 の C の回） | (a) を選んだときだけ: §6.1、§6.3、§12、§13（PR が1本増える。Q7）。(b)、(c) では relay の実装は変わらない（README の記述だけ） |

**結果（(A)。結果を反映（2026-12-06）。オーケストレーターの許可）:** 場合 2（§10.1 の表）。relay の実装は §10.2 のまま。code は `-32601` で確定し、2026-07-28 のヘッダは作らない（どの host も 2025-11-25 か 2025-06-18 で握手する）。Q7 は増えない。README の D14 に結果と code を書いた。

### 10.4 そのほか、確認で分かること

- C3（host の起動の待ち）: hub の起動は最大で約 140 秒かかる（承認待ち）。host がそれより短く打ち切ると、relay は終わるが、hub は起動を続け（§5.5）、次の relay（host が起動し直したとき）がそれを使う。**確認を待たずに書ける部分（(A)）:** Codex の `startup_timeout_sec` の既定は 10 秒とドキュメントで分かっているので、README §5.1 に「Codex なら `.codex/config.toml` の `startup_timeout_sec` を 150 以上にする」を書ける。**確認で決まる部分（(C)）:** host が実際に打ち切るか、何秒か、ほかの host（Claude Code、Cursor）に同じ案内が要るか。relay の実装は変わらない見込み（打ち切られても hub が二重に起動されないのは、B1 = L1 による）。手順書では §4.9（結果の欄は §6.2 の 20）。probe に、`initialize` への答えを遅らせる `--initialize-delay` が入った（PR #39）。それを使う手順は、手順書の §4.9（フラグの回）に入った（PR #40）。手順を案内するスクリプトも入った（PR #55）（(A)。実装にそろえた（2026-12-06）。オーケストレーターの許可。前の版は「手順を書き足す PR は、別のワーカーが作っている途中」）。
- C8（host が、運転中に終わった server を自動で起動し直すか）: relay が上限に当たって終わったとき（§8）と session を失って終わったとき（§6.4）に、利用者が何をすれば戻るかが変わる（自動で起動し直すなら、そのたびに最初の起動として承認が出うる。B2 の決定に添えた限定）。relay の実装は変わらない見込み。手順書には、C1〜C8 の対応表（手順書の冒頭）と、probe を手で止めて確かめる手順（§4.7。結果の欄は §6.2 の 17、18）がある（PR #38）。relay の終わり方（要求に error を返してから、終了コード 3 などで終わる）にそろえて probe が自分で終わるフラグ（`--exit-after`、`--exit-on-tool-call`、`--exit-code`、`--exit-max`）は PR #39 で入った。それを使う手順は、手順書の §4.7 の「自分で終わる回」に入った（PR #40。(A)。実装にそろえた（2026-12-06）。オーケストレーターの許可。前の版は「別のワーカーが作っている途中」。§16）。
- C7（host が relay を止める手順）: 手順書では §4.8（結果の欄は §6.2 の 14、19）。最初の動きの後に host が待つ時間を見る `--linger` が PR #39 で入った。それを使う手順は、C3、C8 と同じ PR #40 で手順書の §4.8 に入った（(A)。実装にそろえた（2026-12-06）。オーケストレーターの許可）。
- C4（7 日間省く）: 確認の前は、relay が `server/discover` に毎回同じ error を返すので、host の側の状態が変わり、利用者への影響（新しい版を使わなくなる）がありうると見ていた。結果は下（Claude Code 2.1.337 では省かれなかった。host の内部の状態は測っていない）。~~README に注記するかは決まっていない。~~ README には書かない（オーケストレーターが 2026-12-07 に決めた。§15.3）。
- C1 と C3 の組: Claude Code が「起動に 3 秒を超えた server は新しい版で接続しない」なら、承認待ちの relay は、いつも従来の握手になる。v1 は 2025-11-25 までなので、困らない見込み【推測】。
- C6（host が渡す環境）: hub の環境は、最初に hub を起動した relay の環境（README §5.1 の注意）。確認の前は、Codex が親の環境の一部しか渡さないなら、`HOME`、`TMPDIR`、`XDG_STATE_HOME` も欠けうると見ていた（§4.3、§4.4 の state dir と socket の置き場所が host ごとに変わり、同じ key でも hub が分かれる。§16）。結果は下: Codex は 9 個を渡し、`HOME` と `TMPDIR` はターミナルと同じだった。渡らない見込みなのは、利用者が自分で設定した `XDG_STATE_HOME`。

**確認の結果（(A)。結果を反映（2026-12-06）。オーケストレーターの許可）。** 手順書 §6.2 の欄の要約。下の「relay への意味」は、オーケストレーターの読みで、決定ではない（README §5.1 の案内と、§16 の材料）。

- C3: 未測定（フラグの回）。上の (C) の部分は、まだ決まらない。
- C4: Claude Code 2.1.337 では、D（B の後）でも D2（運転中に2つを止めた後）でも、3つの server とも `server/discover` から始まった（止めなかった対照も同じ）。この版では、error を返してふつうに閉じても、運転中に止めても、省かれなかった。~~README に注記するかは決まっていない。~~ README には書かない（オーケストレーターが 2026-12-07 に決めた。§15.3）。
- C6: cwd は、4つの host とも起動したフォルダ。`HOME` と `TMPDIR` は、4つともターミナルと同じ。`XDG_STATE_HOME`、`XDG_CONFIG_HOME`、`XDG_RUNTIME_DIR` は、どの host も渡さなかった。ただし、確認に使ったターミナルにも設定がなかった。Claude Code は親の環境をほぼ全部渡す。Codex は 9 個（`HOME`、`LANG`、`LOGNAME`、`PATH`、`SHELL`、`TERM`、`TMPDIR`、`USER`、`__CF_USER_TEXT_ENCODING`）、cursor-agent は 8 個（`HOME`、`LOGNAME`、`NODE_DISABLE_COMPILE_CACHE`、`PATH`、`SHELL`、`TERM`、`TMPDIR`、`USER`）だけを渡す。Cursor（IDE）は多め（ターミナルの環境の多くに、Cursor 固有の名前を足したもの）。
  - 読み: 利用者がシェルで `XDG_STATE_HOME` を設定していると、Codex と cursor-agent には渡らない見込み（渡した変数の一覧からの読み。`XDG_STATE_HOME` を設定した環境では測っていない）。そうなら、host ごとに state dir が分かれ、hub も分かれうる（§16 の危険のとおり）。`SSH_AUTH_SOCK` や `OP_*` も、Codex と cursor-agent には渡らない。Claude Code は、ほかの `XDG_*`（`XDG_DATA_DIRS`）を渡していた。
  - 決めたこと（オーケストレーターの判断（2026-12-06）。§14.2）: state dir の決め方は変えない。README の注意に書く（Q6）。理由: `HOME` と `TMPDIR` は4つの host で同じで、ずれるのは利用者が `XDG_STATE_HOME` を自分で設定した場合だけ。→ **書いた（2026-12-07。Q6 = PR #67。README §6.1 の「注意（host が渡す環境）」と、§5.1 の「host ごとの注意」の「環境」）。**
- C7: 最初の動きだけ分かった。Claude Code は閉じるときに SIGINT。Codex は、短い起動では stdin の EOF、session の間ずっと動いていた probe には SIGTERM。Cursor（IDE）と cursor-agent は stdin の EOF。stdio は、Codex だけが pipe で、ほかは socket。relay の止まり方で足りるかは、その後の動き（`--linger` の回。未測定）を見てから判断する。
- C8（手で止める回だけ。自分で終わる回は未測定）:
  - Claude Code 2.1.337: SIGTERM でも SIGKILL でも、自動では起動し直さない（見ていた間: SIGTERM は約 10 分、SIGKILL は約 4 分）。`/mcp` に failed（SIGTERM）か disconnected（SIGKILL）と出る。`/mcp` でその server を選んで reconnect すると戻る。
  - Codex 0.174.0: 起動のしかたが2通り見えた（原因は分からない）。(i) 起動から閉じるまで server を動かし続ける形では、SIGTERM の 4.8 秒後に、その server だけを起動し直し、握手と `tools/list` の後、約 2 秒で閉じた。(ii) 設定の全部の server を、tool の一覧を取るためだけに短く起動して閉じ（1.5〜2.2 秒）、tool を呼んだときにその server だけを起動して動かし続ける形では、SIGTERM の後 60 秒の間は新しい run がなく、`/mcp` は failed。tool を呼ぶと起動し直すかは未確認。SIGKILL は未測定。
    - 報告の判定: (ii) の SIGTERM の回で、スクリプトは「119 秒後に起動し直した」（`restarted: true`）と書いている。
    - 読みと根拠（オーケストレーターの読み）: それは起動し直しではなく、ユーザーが `/mcp` を開いたときの短い起動と読んだ。根拠は、その時に設定の全部の server が同時に、約 1.7 秒だけ起動したこと（(ii) の短い起動と同じ形）。
  - Cursor（IDE）3.33.23: SIGTERM でも SIGKILL でも、300 秒後に自動で起動し直した。止めた server は「Needs Attention」（「Error - Show Output」）になり、起動し直すと Connected に戻る。利用者の操作は要らなかった。繰り返すか（また終わったら、また 300 秒後か）は未測定。
    - 報告の判定: スクリプトの待ち（60 秒を2回と、画面を見た後）の間は新しい run がなかったので、報告は SIGTERM でも SIGKILL でも「起動し直さない」（`restarted: false`）と書いている。
    - 読みと根拠（オーケストレーターの読み）: 300 秒後の起動し直しは、スクリプトの判定ではなく、オーケストレーターの読み。根拠は、記録の時刻（SIGTERM は 14:03:56 UTC に止め、14:08:56 に新しい run。SIGKILL は 14:09:45 に止め、14:14:45 に新しい run）と、何もしなくても戻ったというユーザーの観察。
- **relay への意味（オーケストレーターの読み。決定ではない。README §5.1 の案内と §16 の材料）:**
  - Codex は、server を「tool の一覧を取るためだけに短く起動して閉じる」ことがある。relay は、短い間に何度も起動され、すぐ stdin の EOF を受けうる。最初の tool の呼び出しのときに、relay（と hub）が起動する形もある。
  - Cursor（IDE）は、終わった server を 300 秒後に自動で起動し直す。relay が上限に当たって終わった後（§8）も、Cursor が起動し直すので、そのたびに最初の起動として承認が出うる（B2 の決定に添えた限定のとおり。§14.1）。
  - Claude Code は起動し直さない。利用者が `/mcp` の reconnect で戻す。

## 11. もう1本のメモ（`m2-owner-check.md`）との取り決めと、要求

### 11.1 このメモが決めて、もう1本が前提にしてよいこと

- relay は hub を `Setsid` で起動する（新しい session の leader。制御端末なし。§5.3）。これは切り離しのため。もう1本の判断点 7 が (e) に決まったので、持ち主の確認の前提ではない: upstream の子は hub が `Setsid` で起動して自分の session に移り（`op` と docker の CLI は hub の session のまま）、確認は hub の起動のされ方に依らない。relay の側で落としたのは、hub の ready の行を確かめるテスト（§14.4）だけ。
- hub の stdin は config の pipe（読み終えたら使わない）、stdout と stderr は `hub.log`。cwd は repo root。環境は relay の環境。
- relay が hub に渡すもの: `--config <path> --config-stdin --config-sha256 <hex> --name <name> --key <key> --socket <path> --lock-fd 3`（§3.4、§5.2。`--lock-fd` は B1 = L1）。socket は state dir（0700）の下か、§4.4 の 0700 のフォルダの下。
- relay は、hub が ready の前に終わったら、どの終了コードでも、この relay では起動し直さず、待っていたほかの relay も失敗で終わる（B7 = F1。§5.8）。relay の終了コードは、hub の 1 なら 1、ほかは 2（§5.7）。運転中は、`X-Relay-Error` の知らない code を「hub の失敗。送り直さない」として扱う（§7.1）。`upstream_not_verified` も送り直さない（§7.1 の名指しの行）。接続が切れたら、その要求の失敗（§7.3）。hub がいなくなったら、次の要求で起動し直す（B2 = K1。口 (iii) と上限 K1b つき。§8）。
- `hub.StartBudget(cfg)` は関数なので、もう1本が足す時間（自己試験、ready のときの確認。`upstream.OwnerCheckBudget`）を、relay の側を変えずに受けられる（relay は関数の値に余裕 5 秒を足すだけ。§5.5）。もう1本の判断点 1 = (a)（hub の中で起動し直さない）なので、`ready_timeout` は1回分。式の部品が増えたら、Q2 の「部品の定数から計算した値と一致」のテスト（§12.3）を直す。
- macOS の CI: このメモの B5（CI に macOS のランナーを足すか。**足さない**）と、もう1本の判断点 8（darwin の `go vet` と lint を Linux のランナーの CI と `check` に足す。**足す**）は別のもの。判断点 8 は、macOS のコードがコンパイルと静的検査を通るかを見るだけで、macOS での実行（flock、setsid、socket のパスの長さ）は見ない。実行は、各 PR の `scripts/test-darwin.sh` で見る（§12.5）。判断点 8 の CI の変更は、もう1本の O0 が入れる。
- relay は、hub が ready になった直後に、待たせていた最初の要求（ふつうは `initialize`）を送る（遅らせない）。

### 11.2 owner check のメモへの要求

要求は、2026-12-04 の直しの版で出したもの。2026-12-05 の決定の後の扱いを、各項に添える。

1. **（もう1本の判断点 7 = (e) で、要らなくなった。）** 前の要求: hub を session leader として起動する形が入るのは relay の PR（§13 の Q4）なので、判断点 7 が (a)〜(c) なら、持ち主の確認の PR のテストは、自分で `Setsid` を付けて hub を起動する形で書く。(e) では、確認は hub の起動のされ方に依らないので、この要求はない（もう1本の §10.3.1 の (1)）。hub を `Setsid` で起動する形は、切り離しのために Q4 で入る。
2. **確認の失敗の伝え方:** ready の前なら hub の終了コード（既存の 1〜4 の中か、足す値か）、運転中なら `X-Relay-Error` の code。relay は理由を区別しないので、どちらでもよい。ただし、**足した code が「upstream に何も届いていない（送り直してよい）」意味なら、そう明記してほしい。** 明記がなければ、relay は送り直さない（§7.1 の「知らない code」）。`upstream_not_verified` は、直した版のもう1本の §5.4 で「誰にも届いていない」と明記された（どの method でも。transport が書いた後に送り直した要求が確認で断られた場合は、`upstream_not_verified` ではなく `upstream_unreachable` になる。§7.1。【(A)。実装にそろえた（2026-12-06）。オーケストレーターの許可】前の版は「POST と DELETE。GET の例外は §7.1」）。relay は、明記されても、その code では送り直さない（§7.1 の名指しの行。理由もそこ）。
3. **運転中の確認の失敗で hub が終わる形（もう1本の判断点 2 = (a) に決まった）:** relay は §8 の K1 で、次の要求で、起動し直してよいかを確かめ、口 (iii) の印があれば終わる（前の版は「次の要求で hub を起動し直す（承認がもう一度出る）」。確認の失敗のふつうの経路では、印で断られる（§7.1 の「読み」）。PR #66 の Codex の照らし合わせで直した（2026-12-07））。既存の hub を使えず、session がなく、印もなく、上限にも当たっていなければ、口は起動し直しを許す（session を持つなら、口は印と上限を読む前に KindLost を返す。§8）。起動し直した hub が ready の前に失敗したら、relay は終わる。ready の後に決まって確認を落とす upstream や、port に居座る相手での連鎖は、口 (iii)（`hub.log` の固定の行で、確認の失敗で止まった hub の後は起動し直さない）と、上限（B2 の K1b: key ごとに 10 分に 3 回）が止める。K1b は、約 3.3 分より長い間隔で落ち続ける場合には効かない（§8）。口は (iii) と (iv)（K1b）の併用に決まった（オーケストレーターの決め。§14.2）。終了コードと health は、その hub を起動していない relay には届かない。
4. **確認が起動に足す時間**（自己試験、ready のときの確認）を、`hub.StartBudget`（§3.4）に足してほしい（`upstream.OwnerCheckBudget`。もう1本は受けた）。relay はその関数だけを見る。もう1本の判断点 1 = (a) なので、`ready_timeout` の足し分はない（§11.1）。
5. **触るファイルが重なる:** 両方のメモが `internal/hub/run.go`（`RunOptions`）、`internal/cli/hub.go`（フラグ）、`Health` を変えうる。このメモが足す名前は `RunOptions.ConfigData`、`RunOptions.Key`、`Health.Key`、フラグ `--config-stdin`、`--config-sha256`、`--key`、`--lock-fd`、公開する定数と関数（§3.4）。同じ名前を別の意味で使わないでほしい。PR の順は §13（持ち主の確認が先、このメモの Q2 が後）。
6. **hub が「relay から起動された」ことを知る必要があるなら**（前景の hub と分けるため）、`--lock-fd` の有無で代用せず、もう1本のメモで明示の印（フラグなど）を決めてほしい。（もう1本の答え: 印は使わない。判断点 7 = (e) では、hub は起動のされ方を見ない。もう1本の §10.3.1 の (6)。`--lock-fd` は B1 = L1 で残るが、印には使わない。）
7. **health の JSON の形**は変えないでほしい（足すのはよい）。relay は `status` と `key` だけを読む。
8. relay の側で、もう1本の決め方で変わった箇所: §5.5 の待つ時間（4。`OwnerCheckBudget` だけ）、§7.1 の表（`upstream_not_verified` の名指しの行。終了コードは足さない（判断点 3 = (a)）ので、§5.7 の案内の文は変わらない）、§8 の起動し直しの止め方（3。口 (iii) と K1b）、§12.1 のテストの組（exec の完了条件のテストが、持ち主の確認を通ること）。
9. **口 (iii)（採った。§8、§14.2）:** もう1本の §6.3 の 4 の固定の文（`the upstream was stopped because its port could not be verified`）を、hub が `level=ERROR` で、属性を付けずに出すことを、もう1本のメモに契約として書いてほしい（level と文の両方。どちらかを変えるときは relay の側も同時に直す）。もう1本の決定の後の版（`589d6cd`）の §6.3 の 4 には、同じ level と文が「属性なし」で、契約として書かれている。O2 のレビューの後の版（もう1本の §6.2、§6.3 の 4）は、確認で止めた hub が子を止めきれないとき（終了コード 4）も同じ行を出すとし、PR #51 の後の §5.1 は、hub が自分で upstream を止め始めた後の確認の失敗では行を出さないとした。どちらも口 (iii) の読み方を変えない（§8 の「行が出る場合と、出ない場合」）【(A)。実装にそろえた（2026-12-06）。オーケストレーターの許可】。

### 11.3 もう1本のメモ（下書き。PR #36）からの要求への返事

最初の版は、もう1本のメモの 2026-12-04 の下書き（PR #36 の `9a82471`。要求は7つ）を読んで書いた。直しでは、PR #36 のレビューの後に直した版（2026-12-04。まだコミットされていない版を読んだ。そのメモのレビューは途中で、ユーザーの判断も経ていない）に合わせた。直した版の要求は8つ（8 は `hub.StartBudget` の `upstream.OwnerCheckBudget`。下の表の後）。下の表の番号は、下書きの番号のまま。「もう1本の判断点 N」は、そのメモの §10.1 の番号。2026-12-05 の決定（もう1本の判断点 1 = (a)、2 = (a)、3 = (a)、7 = (e)、このメモの B2 = K1 と K1b、B7 = F1）に合わせて、返事を確定した。

| # | もう1本の要求（§10.3） | 返事 | このメモの箇所 |
|---|---|---|---|
| 1 | hub は `SysProcAttr{Setsid: true}` で起動する。シェルを挟まない。`--allow-shared-session` を付けない | **要求がなくなった**（もう1本の §10.3 の 1 は、判断点 7 = (e) で「要求なし」になった。番号は残っている）。relay は、切り離しのために、`HubCommand`（既定は `[os.Executable(), "hub"]`）を直接 exec し、`Setsid` をコマンドによらず必ず立てる（テストで差し替えた役にも。§5.3）。前の要求の (a)〜(c) に伴う部分は、採らなかった案（§14.4） | §5.3 |
| 2 | ready の前の終了コード 1（自己試験の失敗、session leader でない、を含む）は前提の誤りで、起動し直しを繰り返さない | **受ける。** relay は、ready の前のどの終了でも、この relay では起動し直さない（§8）。待っていたほかの relay も、`start-failed` で止まる（B7 = F1。§5.8）。hub の 1 は relay の 1（設定や前提の誤り）にする（§5.7、§9.2）。案内の文は「hub は起動しなかった」。（判断点 7 = (e) なので、「session leader でない」の 1 は起きない） | §5.7、§5.8、§8 |
| 3 | 終了コード 2 に、起動のときの確認の失敗も入る（もう1本の判断点 1 = (a)）。起動し直すなら回数に上限 | **受ける。** ready の前の失敗では、この relay は1回も起動し直さない（上限 0）。新しい relay（host が server を起動し直した）は、もう一度起動する（承認は、利用者の操作1回につき1回） | §5.7、§8 |
| 4 | 終了コード 3 に、運転中の確認の失敗も入る（もう1本の判断点 3 = (a)）。起動し直しの回数に上限 | **条件つきで受ける（条件: relay は終了コード 3 を見て分けない。上限は置く）。** relay は、自分が起動していない hub の終了コードを知らない（lock が空くことで、いなくなったと分かるだけ）ので、終了コードでは分けない。§8 の K1 に、**運転中に終わった hub の起動し直しの上限**を置く（B2 = K1b: key ごとに 10 分に 3 回）。確認の失敗は、終了コードではなく口 (iii)（`hub.log` の固定の行）で知る（§8）。確認で止めた hub が子を止めきれなければ終了コード 4 になるが、行は同じに出る（もう1本の §6.2、§6.3 の 4。【(A)。実装にそろえた（2026-12-06）。オーケストレーターの許可】） | §8 |
| 5 | `X-Relay-Error: upstream_not_verified`（502）は、同じ hub に送り直さない | **受ける。** §7.1 に名指しの行を置く（同じ hub にも、新しく起動した hub にも、自動では送り直さない）。hub がその後に終われば、次の要求は §8 に入る（口 (iii) で止まるか、上限つきで起動し直す） | §7.1 |
| 6 | hub は ready の行に `session_leader` を出す。relay のテストは `hub.log` で確かめる | **要求がなくなった**（もう1本の §10.3 の 6 は、判断点 7 = (e) で「要求なし」になった。番号は残っている）。この行を確かめるテストは、採らなかった案（§14.4）に移した。relay の製品のコードは、もともとこの行を読まない | §12.1 |
| 7 | hub の stderr を `hub.log` に向ける | **受ける**（もともとの設計。stdout も同じファイル） | §5.3 |

受けられないものはない。

もう1本の情報への返事:
- **`Getsid`:** このメモの実験（§17 の E4）も、両方の OS で `syscall.RawSyscall(syscall.SYS_GETSID, 0, 0, 0)` を使い、`Setsid` で起動した子の sid と pgid が子の pid になった。もう1本の結果と食い違わない。relay の製品のコードは `getsid` を呼ばない（`Setsid` を立てるだけ）。
- **`http.Transport` が、要求に渡せなかった dial のエラーを捨てる（もう1本が読んだこと）:** relay の判断は dial のエラーの文言や型に頼らない。hub につながらないことは「要求が失敗し、`WroteRequest` が来なかった」で知り（§7.5）、hub がいるかは health と lock で確かめ直す（§8）ので、影響はない。
- **latch から `Done` までの health（もう1本の §6.3）:** その間の health は `ok` を返すので、relay は hub を使いうるが、要求は 502 `upstream_not_verified`、続いて 503 `upstream_exited` で断られる。relay は前者を送り直さず、後者で hub を確かめ直す（§7.1、§8）。受け入れる。
- **PR #36 のレビュー（2026-12-04）で出た、もう1本の判断点 7 の新しい選択肢 (e)（upstream の子を `Setsid` で起動する）:** 2026-12-05 にユーザーが (e) に決めた。このメモの §5.3、§11.1、§11.2 の 1、上の表の 1 と 6、§12.1 を (e) の形に確定した。
- **直した版のもう1本（2026-12-04。コミットの前の版を読んだ）の relay への要求の 8:** `hub.StartBudget` に、exec のときに `upstream.OwnerCheckBudget`（1 秒。もう1本の O1 が公開する）を足す。**受ける**（§3.4、§5.5）。
- **PR の順:** もう1本は、持ち主の確認を2本（O1 `m2-owner-check-upstream`、O2 `m2-owner-check-hub`）に分けた。2026-12-05 の決定の後の版（`589d6cd`）は、CI の検査（判断点 8）を O0 `m2-ci-darwin-vet` に分けた。§13 の W0 は、この3本（O0 → O1 → O2）を指す。relay の PR のうち、W0 の後でなければならないのは Q2（O2 の merge の後。`internal/hub/run.go`、`server.go` を両方が触る）と、Q2 に依る PR だけ。Q1 と R は W0 と並行してよい（§13.2）。README の担当は、2026-12-05 の取り決め（§14.2）で決まった: 決定の記録は R、実装した振る舞いの記述は、その実装の PR（もう1本は O0、O2。このメモは Q6）。→ このメモの分は、Q6（PR #67。2026-12-07）が入れた（§15.2、§15.3 の各行の印）。
- **名前の重なり:** もう1本が足す名前（`ServerOptions.Dial`、`ErrUpstreamNotVerified`、`upstream.Upstream.Dial`、`OwnerCheckBudget`、`CheckOwnerSupport` など。もう1本は `RunOptions` と cli のフラグを足さない）と、このメモの名前（§3.4）は重ならない。

## 12. テスト

### 12.1 完了条件のテスト（`internal/cli`）

README §12 の M2 の完了条件を、relay のプロセスを相手に自動テストにする。exec（偽 upstream）と docker（偽の `docker` の向こうの偽 upstream）の両方で行う。ただし、Q5b の表の行のテストのうち、次の3つは exec だけ（Q5b の実装で分かった（2026-12-07）。PR #64。前の版は、例外を書いていなかった）: `TestRelayRespawnWindow` と `TestRelayRespawnShared`（上限の窓と、同時に hub を失う2つの relay）、`TestRelayNotVerifiedHub`（本物の持ち主の確認の失敗。持ち主の確認は exec の upstream にだけある。README の D53、D55）。

| テスト | 確かめること |
|---|---|
| 並列の N 個 | 同じ root と server 名の relay を N 個（8）同時に起動し、それぞれで MCP Go SDK の client（`mcp.CommandTransport` で relay を子として起動する。host の役）から `initialize` → `tools/list` → `tools/call echo_headers`。全部が成功し、`authorization.matches_expected` が true。hub は1つ: op のモックの `op read` の呼び出しが1回、upstream の起動が1回（exec は `hub.log` の `hub is ready` の行が1つ、docker は偽の `docker` の `RunCalls()` の `run` が1回）、health の `pid` が全部の relay で同じ（Q5a の実装で確かめた形は、期待する state dir の socket の health が、8 つの session が開いている間の8回とも同じ正の `pid`。表の下） |
| 別の repo root | root を2つ（`--root` か偽の `git`）にすると、key と state dir が2つ、hub が2つ（`op read` が2回） |
| config を変える | 1つ目の relay の後で config の内容を変えると（空白でもよい）、次の relay は別の key で別の hub を起動する。前の hub は動いたまま（テストの後片づけで止める） |
| 承認を待つ間 | もとの計画: op のモックに遅延（`SetDelay`）を付け、その間に2つ目の relay を起動すると、2つ目は hub を起動せずに待ち、両方が成功する（`op read` は1回）。**実績（PR #65。2026-12-07）:** 遅延ではなく、op のモックの関門（`SetGate`。§12.2、§12.4）で承認を待たせる。`TestRelayApprovalWait/{exec,docker}` は、`op read` が関門で止まった（`GateWaits() == 1`）のを見てから2つ目の relay を起動し、関門を開ける前に、2つ目の stderr の「waiting for the hub for」、ready の行がまだないこと、1つ目の relay がまだ終わっていないことを見る。開けた後は、両方の session で、tool の一覧（echo の tool だけ）と、認証つきの `tools/call`（`requireEcho`）。`op read` は1回、ready の行は1つ |
| 待つ間に relay が終わる | 1つ目の relay の stdin を、hub の起動の途中で閉じる。relay は終了コード 0 で終わり、hub は起動を続ける。後から起動した relay がその hub を使う（`op read` は1回）。B1 = L1 の確かめ。**実績（PR #65。2026-12-07）:** `TestRelayEndWhileWaiting/{exec,docker}` は、`op read` が関門で止まっている間に stdin を閉じ、関門を開ける前に、relay が 0 で終わったこと、ready の行がまだないこと、hub がまだ lock を持っていることを見る。どちらのテストも、関門を開ける直前まで値のない token の参照（`gatedTokenRef`）を使う（待たずに読んだモックは成功できない） |
| 起動の失敗 | `OP_MOCK_FAIL=denied`: relay は `initialize` に error を返して終了コード 2、stderr に hub の `reading a secret failed` の行と `hub.log` のパス。待っていた2つ目の relay も、hub を起動せずに終了コード 2（`op read` は1回。§5.8。B7 = F1）。hub が 1 で終わる場面（`env:` の参照の変数を渡さない）では、relay も待っていた relay も終了コード 1（§5.7） |
| kill -9 の後 | hub に SIGKILL を送る。次の relay は lock を取り、stale な socket を消して新しい hub を起動し、成功する（M3 の完了条件の後半の先取り） |
| 運転中に hub が終わる（Q5b。Q5a では、終了コード 3 で終わることを見る） | もとの計画: `FAKE_UPSTREAM_MAX_LIFETIME`（exec）か `crash_after`（docker）で upstream を終わらせ、hub が終了コード 3 で終わった後の次の要求で、relay が hub を起動し直して成功する（B2 = K1。`op read` は2回。本番の既定の上限（10 分に 3 回）のままで通る）。`respawns` に1行が書かれる。session を持つ upstream の場合は、偽 upstream が session を発行しないので、relay の単体のテスト（§12.3）で見る。**実績（Q5b。PR #64）:** `TestRelayLostHub/{exec,docker}`。upstream の終わらせ方は、この行の `FAKE_UPSTREAM_MAX_LIFETIME` と `crash_after` ではない（表の下） |
| 起動し直しの上限と口 (iii)（Q5b） | もとの計画: **K1b:** 上限の欄（`RespawnWindow`、`MaxRespawns`）は、`internal/cli` の非公開の変数で、テストの役の入口だけが `Run` の前に設定する（本番の入口には口を作らない）。2つの relay で、上限（テストでは窓の中に 1 回）に当たった後の次の要求で、どちらの relay も起動し直さずに、その要求に error を返して終了コード 3（`op read` は2回）。**口 (iii):** `hub.log` に `level=ERROR` の固定の行（§8）を書いてから終わる hub の役で、次の要求で relay が起動し直さずに終了コード 3（上限には当たっていない）。同じ文を `level=INFO` の upstream の出力の行の中に書いた役では、印にならずに起動し直す。**上限に当たったとき（(A。レビューの後)）:** `respawns` を書き直さない（上限に当たる前と同じ内容のまま）。relay の stderr の1行に `respawns` のパスが入る（§8 の直し方の案内）。**実績（Q5b。PR #64）:** `TestRelayRespawnLimit/{exec,docker}`、`TestRelayRespawnWindow`（exec だけ）、`TestRelayNotVerifiedHub`（exec だけ）、`TestRelayStoppedNotVerified/{exec,docker}`、`TestRelayRespawnShared`（exec だけ）。口 (iii) は、この行の「固定の行を書いてから終わる hub の役」ではなく、本物の hub の確認の失敗（exec）と、hub が終わった後にテストが `hub.log` に書き足す行（exec と docker）で見る（表の下） |
| `server/discover` | host の役が `server/discover` を送ると、hub を待たずに（テストが hub の lock を持っている間に。前の版は「op のモックの遅延の間に」。`TestRelayHostSequence` は lock を持ったまま答えを受け、その後に放す。PR #66 の Codex の照らし合わせで直した（2026-12-07））§10.2 の定数の code の error（単独の要求への答えに `data` はない。§10.2。前の版は「（と `data`）」）が返り、hub には届かない（偽 upstream の記録にない）。期待値: `internal/relay` のテストは、主に定数（`discoverCode`、`discoverAnswer`）から取る（`TestClassify` の表は、答えの行を `-32601` で直に書く）。`internal/cli` のテストは `-32601` を直に書く（Q5a の実績。PR #62。前の版は「期待値は定数から取る」）（確定した値 `-32601`。2026-12-06 の C1、C2 の結果で、§10.3 の場合 2。前の版は「仮の値は `-32601`。場合 3 なら別の code に替わる」） |
| secret と upstream のバイト列 | relay の stderr の全文と、relay が作った error の全文に、ダミーの token（`github_pat_dummy...`）のどの 8 文字以上の部分列も現れない（成功、起動の失敗、運転中の失敗のそれぞれ） |

- **「health の `pid` が全部の relay で同じ」の確かめ方（Q5a の実装。PR #62 の本文の完了条件の表。2026-12-07）:** それぞれの relay が health で見た `pid` は、relay の外から見えない（聞く口がなく、製品に口は足さない。オーケストレーターの判断（2026-12-07））。そのため、この欄は直接には確かめていない。`TestRelayParallel/{exec,docker}` が代わりに見ているもの: `op read` が1回、upstream の起動が1回。テストは、root と server 名から期待する state dir を1つ開き、8 つの session が全部開いている間に、テストの側から、その state dir の socket の health を8回聞く。8回とも同じ正の `pid` が返る。その state dir の lock が持たれている。その `pid` に SIGTERM を送ると、lock が空く。state dir と socket の総数と、それぞれの relay が受けた `pid` は数えていない。
- **「運転中に hub が終わる」と「起動し直しの上限と口 (iii)」の実績（Q5b の実装。PR #64 の本文の完了条件の表。2026-12-07）:**
  - **upstream の終わらせ方（`TestRelayLostHub`）:** 表の `FAKE_UPSTREAM_MAX_LIFETIME` と `crash_after` は、どちらもタイマーで、起動し直した hub の upstream も同じように終わらせてしまう（`crash_after` は環境を通して、どのコンテナにも届く）ので使わない。exec は stop file（`fixtureOptions.stopFile`。偽 upstream を `cli-test-stoppable-upstream` の役で包む。hub が終わった後にテストが消すので、新しい upstream は生き続ける）、docker は偽の `docker` 自身の `docker stop`（パスで呼ぶ）で、upstream を終わらせる（`endUpstream`）。
  - **hub の終了コード 3 は、直接には見ていない**（切り離した hub の終了コードは、テストから見えない）。`endUpstream` は、lock が空いたこと、`hub.log` に `the upstream exited while the hub was running` の行が1つ増えたこと、`upstream cleanup failed` の行がないこと（hub が終了コード 3 で終わる経路）を見てから戻り、テストは次の要求を送る。次の要求は echo の tool の `tools/call`（`requireEcho`）で、新しい hub が答える（health の `pid` が変わる）。stdin を閉じると relay は 0 で終わる。`op read` は2回、`respawns` は1行、upstream の起動と ready の行は2つずつ（docker は `docker run` も2回）。
  - **ほかの cli のテストの hub の止め方:** 上限のテスト（`TestRelayRespawnLimit`、`TestRelayRespawnWindow`）、共有のテスト（`TestRelayRespawnShared`）、手で書いた印のテスト（`TestRelayStoppedNotVerified`）は、hub の終わり方ではなく口を見るので、直前に読んだ health の `pid` に SIGTERM を送って hub を止める（`endHub`）。本物の hub の印のテスト（`TestRelayNotVerifiedHub`）は、`endHub` を使わず、要求で確認を失敗させて、hub が自分で止まるのを待つ（下）。
  - **上限（K1b）:** `TestRelayRespawnLimit/{exec,docker}` は、テストの relay の役の環境変数で上限を 1 にし（`internal/cli` の `maxRespawns`）、2つの relay で1回の起動し直し（記録は1行）の後に hub をもう一度止める。どちらの relay も、次の要求に `-32603` の `hub_unavailable` を受けて 3 で終わり、接頭辞のある stderr の1行に、上限、`see "<hub.log>"`、`to count again, remove "<state dir>/respawns"` がこの順で入る。`op read` は2回のまま、記録はバイト単位で前と同じ。3つ目の新しい relay の最初の起動は、上限に当たっていても通り（`op read` は3回、記録は同じ）、その hub が終わると、その relay も 3 で終わる。`TestRelayRespawnWindow`（exec）は、窓 1 時間と上限 1 を役から渡し、時刻でない1行（時計によらず窓の中に数える）の記録で起動し直しが断られ、案内に `within 1h0m0s` が出ることを見る（20 分前の時刻が 1 時間の窓に入ることは、`internal/relay` の `TestRespawnGate/options` が固定の時計で見る）。`TestRelayRespawnShared`（exec）は、同じ key の2つの relay が同時に hub を失っても、起動し直しは1回、記録は1行、`op read` は2回であることを見る。
  - **口 (iii)、本物の hub（`TestRelayNotVerifiedHub`。exec だけ）:** 持ち主の確認は exec の upstream にだけある（README の D53、D55）ので、docker には本物の経路がない。upstream（`cli-test-upstream` の役。`-close-after` で、ready の後に listener を閉じて生き続ける）の hub に、relay の最初の要求が確認の失敗を起こす: その要求は `hub_error` を受け、hub は固定の行を書いて終わる。テストは、`hub.log` に `code=upstream_not_verified` と固定の行が1つずつあること、`upstream cleanup failed` がないこと、upstream のプロセスがもういないこと（`-pidfile` の pid に signal 0）を見てから、次の要求を送る。relay は 3 で終わり、`op read` は1回、記録はなく、upstream の起動は1回。hub は、子が止まったことを確かめられなかったときも同じ固定の行を書く（終了コード 4。§8）ので、子の終わりも見る（PR #64 の Codex のレビューの2回目）。
  - **口 (iii)、手で書いた行（`TestRelayStoppedNotVerified/{exec,docker}`）:** hub が終わった後に、テストが時刻つきの固定の行を `hub.log` に書き足すと、relay は 3 で終わる（`op read` は1回、記録なし）。続けて、新しい relay の最初の起動（印を見ない）の hub が終わった後に、固定の行を引用した upstream の出力の行（slog で書いた `msg="upstream output" line="..."`）、時刻のない固定の行、後ろに属性が続く固定の行を書き足すと、どれも印にならず、起動し直す（記録は1行）。表の「固定の行を書いてから終わる hub の役」と「upstream の出力の行の中に書いた役」は作っていない。
  - **session:** 偽 upstream は session を発行しないので、session を持つ relay が起動し直しを断ることは、cli のテストにはない（session つきの signal のテストは、偽の hub で cli にある）。`internal/relay` の `TestConnectRespawn/{session,D8}`（本物の口で KindLost、起動なし、記録を足さない、lock は空く。D8 の2回目でも、その hub がまだ使えれば使う）と、Q3 の `TestProxyRetry/lookfails/session=true`（偽の `connect` で、中継の `session_lost`）に分かれ、両方を通す1本のテストはない。
  - **試していない窓（PR #64 の本文の「Not run」。本物の hub では、わざと試していない）:** (1) upstream が終わった後、古い hub がまだ止まる途中（lock が空く前）に来た要求（503 `upstream_exited`）で、relay が lock を待ってから起動し直す流れ。起動し直しのテストは、lock が空いてから要求を送る。(2) 502 `upstream_not_verified` の後、それを答えた hub が終わる前に来た要求（`TestRelayNotVerifiedHub` は、lock を待ってから2つ目の要求を送る）。

### 12.2 harness（relay を子として起動する）

- relay の役: テスト用バイナリ自身を、第1引数 `cli-test-relay` で起動し直す。`TestMain` は `Run(ctx, os.Args[2:], os.Stdin, os.Stdout, os.Stderr)` を呼ぶ（main と同じ。relay の処理を役のコードに書き足さない）。
- **hub の役（自己起動の行き先）:** relay は本番と同じく `[os.Executable(), "hub", ...]` で hub を起動する。テスト用バイナリでは、これは `<test binary> hub ...` になるので、`internal/cli` の `TestMain` は、**第1引数が `hub` なら `Run(ctx, os.Args[1:], ...)` を呼ぶ**（main と同じ形）。この振り分けと、知らない役を断る処理（下）の両方がなければ、子がテストをもう一度走らせて自分の子を起動する（`docs/test-doubles.md` の T8 と同じ危険）ので、`TestMain` の最初に置き、役の振り分けを確かめるテストを1つ置く（前の版は「これを忘れると、子がテストをもう一度走らせて」）。確定した形（Q5a。PR #62）: `hub` の振り分けを外しても、いまの `TestMain` は、どの役にも当たらず `-` で始まらない第1引数を、`m.Run` の前に終了コード 64 で終わらせるので、子がテストを走らせ直すことはない（`TestHubRoleDispatch` が振り分けを確かめる。§13.3 の Q5a）。`internal/relay` の単体のテストは、`Options.HubCommand` を差し替えて、package 専用の役に向ける。
- 環境: `os.Environ()` を使わず、必要なものだけ（PATH の先頭に op のモックと偽の `docker` と偽の `git`、`HOME`、`TMPDIR`、`XDG_STATE_HOME`）。**`op`、`docker`、`git` の解決先を、実行の前に確かめる**（`opmock.RequireFirstInPath`、`fakedocker.RequireFirstInPath`、偽の `git` の同じ形の helper）。relay と hub（製品のコード）には `GORACE` を渡さない（D42）。偽 upstream と偽の `docker` には `raceexit.Entry` を足す（いまの helper のとおり）。
- **出力の確かめ:** relay の stderr と、各 state dir の `hub.log` を、`raceexit.RequireNoReport` に渡す（hub は切り離されているので、race の報告は `hub.log` に出る）。
- **後片づけ:** 切り離した hub は harness の外に出て、M2 には idle timeout がないので、自分では終わらない。各テストは `t.Cleanup` で、作った state dir ごとに、**後片づけの時点で** health を聞いて `pid` を取り、lock が持たれている（`TryLock` が取れない）ことを確かめてから、その `pid` に SIGTERM を送り（pid の使い回しで別のプロセスに送らないため。lock が空いていれば hub はもういないので送らない）、lock が取れる（hub が終わった）まで `hub.StopBudget(kind) + 5s` 待つ。取れなければテストを失敗にする（kill -9 は最後の手段として送り、その旨をログに出す）。`fakeupstream` と偽の `docker` の寿命の上限（10 分）は、そのまま保険として残る。`relay`（起動）のテストは、health の `pid` でなく、テストが起動した hub を起動の時から追跡し、その hub だけに SIGTERM を送って終わりを待つ（`Wait` を済ませた子には送らないので、pid の使い回しに当たらない）（(A)。Q4 のレビューで分かった（2026-12-06）。オーケストレーターの許可）。
- state dir とソケット: `XDG_STATE_HOME` を `t.TempDir()` の下にすると、macOS では `hub.sock` が上限を超え、§4.4 の代わりの置き場所（`TMPDIR` の下）を通る。**これをふつうの経路として試す**ため、`TMPDIR` もテストが作った短いフォルダ（`os.MkdirTemp` の短い名前、0700、`t.Cleanup` で消す。CLAUDE.md の「上限に収まらないときに限り」に当たる）にする。`hub.sock` に収まる経路は、`XDG_STATE_HOME` も短いフォルダにした別のテストで試す。
- **代役に足したもの（PR #65、PR #64。2026-12-07）:**
  - **op のモックの関門（PR #65）:** `SetGate()` の後に作った環境では、正しい参照の `op read` は、ふつうの経路では、呼び出しを記録してから（遅延があればその後に）、テストが `OpenGate()` を呼ぶまで答えない（モックが待つ前に見つける誤りは、参照の形、遅延の値、関門の期限、失敗のモードの誤り。`OP_MOCK_FIXTURES` が読めないことなどは、関門の後の値の引き当てで見つかる）。`GateWaits()` は、関門で待ち始めた `op read` の数（モックが待ちの中から書く）で、`ReadCalls()` が言えるのは呼ばれたことだけ。`SetGate` は `OpenGate` を `t.Cleanup` に登録する。開けられないままの関門は、`GateLimit`（2 分）か、関門のフォルダが消えたところで、終了コード 64 で終わる。待ちの中の polling の `sleep` が失敗したときも、64 で終わる（モックの `pause`）。承認待ちの間に何かが起きることを見るテストは、遅延の秒数ではなく関門で待つ（§12.4）。使い方と環境変数は `docs/test-doubles.md` の §1.1、§1.2。
  - **偽 upstream の役のフラグ（PR #64。`internal/cli/main_test.go` の `cli-test-upstream`）:** `-stop-file FILE`（FILE ができるのを、長くて 1 時間 polling し、できたら自分に SIGTERM を送り、hub の SIGTERM と同じに止まる）と、`-stopped-file FILE`（SIGTERM か SIGINT で終わるときの最後に FILE を書く。書けなくても何も出さない best effort）。hub が残したかもしれない子を、pid に signal を送らずに止め、その終わりを見るため（`TestRelayNotVerifiedHub` の後片づけ）。
  - **子の終わりの見方（`TestRelayNotVerifiedHub`）:** テストの本体と、残った子の後片づけで、見方が違う。
    - **テストの本体:** hub が終わった後に、upstream がもういないことを、`-pidfile` の pid への signal 0 だけで見る（hub は、終わる前に自分の子を回収している）。
    - **残った子の後片づけ（`t.Cleanup`）:** stop file を書き、子が自分で書く `-stopped-file` があれば待ちを終える。なければ、pid file（`-pidfile`）がないとき（upstream が listen しなかった）は signal 0 を送らずに待ちを終え、あるときは、`-stopped-file` か、signal 0 でプロセスが見つからないことの、どちらかを待つ。`dev` コンテナには init がなく、hub が残した子は、誰にも回収されずに zombie のまま残りうる（signal 0 はまだ届く）ので、signal 0 だけでは待ち続けうる。PR #64 の作者が、Codex のレビューの2回目の直しの途中で、signal 0 だけを待つ後片づけが 90 秒で時間切れになることを、子を残す変更（mutation）で見た（PR #64 の本文）。

### 12.3 単体のテスト

| package | 確かめること |
|---|---|
| `state` | key の固定の例（root、名前、内容から、決まった 16 桁）。内容を1バイト変えると変わる。`ResolveRoot`（symlink を解く、フォルダでなければエラー）。`RepoRoot`（偽の `git`。git がないとき、0 でない終了のとき、git の stderr をエラーに入れない）。`Open`（0700 で作る、ほかのユーザーが読める mode のフォルダを断る）。`SocketPath` と `ChooseFallbackSocket`（上限、`socket-path` の記録、`/` で始まらない記録を断る。代わりの置き場所のフォルダが symlink なら、選ぶときも記録を読むときも断る（自分の 0700 のフォルダへの symlink でも）。group か other のビットがあれば断る）。`RemoveStaleSocket`（socket だけを消す。普通のファイルと symlink はエラー）。`TryLock`（取れる、ほかの fd が持つと取れない、持ち主のプロセスが SIGKILL で死ぬと取れる（子のプロセスで））。`start-failed` の時刻の比べ方。`ValidName` と予約名。`RespawnsWithin` と `RecordRespawn`（窓の中の行だけを数える、時刻が未来の行と読めない行は窓の中に数える、書くときに窓より古い行を落とす。書くときに読めない行を now の行に置き換え、未来の時刻の行を残す（(A。レビューの後)。§8）。書き直した後の数は、置き換えた行と新しく足した行の両方を数える。§8 の帰結の2つの場合を、`now` を進めて確かめる: 読めない行だけで上限の数以上なら、`now` を窓より先に進めても、数は読めない行の数のまま（上限以上のまま）。読めない行が上限より少なく、ほかの行が窓を出た後なら上限を下回り、そこで `RecordRespawn` を呼ぶと読めない行が now の行になり、さらに窓を進めると数えられなくなる（(A。レビューの後)）。時刻は引数で渡すので、時間に頼らない） |
| `relay`（中継） | テストのプロセスの中で `hub.Server` を偽 upstream の前に立て、`Options.Stdin` と `Stdout` を pipe にする。§6.2（行、空の行、64 MiB の上限は小さくした上限で、壊れた JSON、`\n` のない最後の行）、§6.3（ヘッダ。hub の handler の手前で記録する）、§6.4（`Mcp-Session-Id` を発行するテストの upstream の役と、404 で `session_lost`）、§6.5（JSON と SSE、複数行の `data`、空の `data`、知らない event、`:` の行）、§6.6（通知の 202 を待ってから次を送る。長い要求の途中で次の行が送れる。どちらも、テストの upstream の役が合図を待つ形で、時間に頼らない）、§7 の表の全部（`X-Relay-Error` の各 code、知らない code、trailer の `X-Relay-Error` を読まない、印のない 400、JSON-RPC の本文の 4xx、途中で切れた SSE、batch）、§7.5（書き切れなかったときだけ1回送り直す。書き切った後の失敗は送り直さない。`upstream_not_verified` は送り直さない）、stdout の書き込みの失敗で終わる。**keep-alive（§6.3）:** hub の handler の手前で、relay の要求に `Connection: close` がなく（`r.Close` が false）、続けた要求が同じ接続で届く（hub の `ConnState` か、接続を数える listener で数える）こと。あわせて、`UpstreamDone` を閉じた hub に、`Content-Length` 16 KiB と 300 KiB の要求を各 20 回送り、全部が 503 `upstream_exited` として読めること（keep-alive を切ると macOS で多くが `EPIPE` になる場面。調査の実測。落ちるかは回数で見るので、keep-alive を切る変異で落ちることを、作った人が一度確かめる）。**通知の期限（§6.3）:** 通知に答えない hub の役で、期限（テストでは短くする）が切れた後に次の行が送られること。**§6.4 の順番:** `initialize` の応答を stdout で読んだ直後に host の役が送った次の要求に、`Mcp-Session-Id` と `MCP-Protocol-Version` が付いていること |
| `relay`（起動） | `HubCommand` を package 専用の役に向けて: lock の引き渡し（役が fd 3 を持つ）、ready を待つ、役が ready の前に終わる（終了コードごとの案内、`hub.log` から写す行が WARN と ERROR とエラーの行だけで INFO の行を写さないこと。**`level=INFO msg="upstream output" line="... level=ERROR ... github_pat_dummy..."` の行を写さないこと**を、その行を `hub.log` に書く役で確かめる）、待つ時間を超える（SIGTERM が届く）、key の違う health（終了コード 1、socket を消さない）、`start-failed`（B7 = F1: 記録の終了コードが 1 なら待っていた relay は終了コード 1、ほかは 2）、役が 1 で終わると relay も 1。**`socket-path` の読み直し:** `hub.sock` が収まらない state dir で、待っている relay が待ち始めた後に、別の relay（テストが lock を持って記録を書く）が記録を書き、hub の役がそこで listen すると、待っていた relay がつながる（待ち始めの1回だけ読む作りだと、待つ時間を超えて落ちる）。**差し込み口（(A。レビューの後)。§13.3 の Q4）:** 口が nil なら、そのまま起動する。「だめ」を返す口に差し替えると、lock を放し、hub を起動せず（役の起動が 0 回）、`start-failed` を書かず、stale な socket を消さずに、口が返した KindLost で終わる。口は `start-failed` の確認と health の確かめ直しの後に呼ばれる（`start-failed` が t0 以後なら、口は呼ばれない）。**失敗の後に新しい relay が成功した場合（(A。レビューの後)。§5.8 の分かっている場合）:** 待っている relay（t0 が失敗より前）を置いたまま、テストが失敗の記録を書いて lock を放し、続けて別の lock の持ち主（t0 が記録より後）が hub の役を起動して ready にすると、待っていた relay は `start-failed` を見ずに、その hub につながる（その間、待っていた relay は役を起動しない。役の起動は、新しい持ち主の1回だけ） |
| `hub`（足す口） | `ConfigData`（ファイルを読まない）、`Key` が label と health に入る（偽の `docker` の `RunCalls()` で `--label mcp-repo-relay.key=...`）、`StartBudget` と `StopBudget` の値（式の部品の公開の定数（Q2 が `secret`、`upstream` で公開したものと `hub` の定数）から計算した値と一致。§13.3 の Q2） |
| `cli`（hub のフラグ） | `--config-stdin` と `--config-sha256`（一致すれば起動、違えば終了コード 1 で何も起動しない、上限を超えれば終了コード 1）、`--lock-fd`（**upstream が lock を継いでいない**ことを、fd の番号を見ずに振る舞いで確かめる: hub を SIGKILL し、upstream の役が生きている間に、テストのプロセスから `TryLock` が取れる（§17 の E3 の形）。fd の番号で見ない理由: Go の upstream の役は listen の時点で netpoll などの fd を作り、空いていれば 3 になりうる【推測。PR #37 のレビューの指摘】。close-on-exec を外すと落ちることを、作った人が一度確かめる）、`--lock-fd` に開いていない fd と、同じ lock のファイルの別の記述（テストのプロセスが lock を持つ）を渡すと、どちらも終了コード 1 で何も起動しない（関係のないファイルの fd は見分けられないので、テストしない。§3.4）、hub を SIGKILL すると lock が空く |

### 12.4 時間に頼らない書き方

M1 のメモ §8 の注意を全部引き継ぐ（`readLoop` の 50ms、idle への戻りは `PutIdleConn` で確かめる、exec の port の衝突は ready の後にも起きる、ready の時間切れは試みの途中に来る）。M2 で足すもの:

- 「hub が1つ」は、時間ではなく、`op read` の回数、`hub.log` の `hub is ready` の行の数、health の `pid` で見る。
- 「待っている」は、op のモックの関門（§12.2。PR #65）で `op read` を止め、止まったこと（`GateWaits`）と、その間に起きたことを確かめてから、テストが関門を開ける。前の 5 秒の窓（遅延の中に収まること）には、もう頼らない。状態の待ちには、いまも上限（`internal/cli` の `relayWait`、90 秒）があり、関門にも `GateLimit`（2 分）がある。前の版は「op のモックの遅延の間に起きたことを、記録（`OP_MOCK_CALL_LOG` は遅延の前に書かれる）で確かめてから進める」（遅延の中に収まる前提の形。PR #62 のレビューの S2。§16）。呼び出しの記録は、遅延と関門の前に書かれるので、言えるのは呼ばれたことだけ。
- relay と hub は `GORACE` を渡さない（D42）ので、race のもとでは、終了コード 0 で終わるたびに約 1 秒眠る。並列の N 個のテストの上限と、後片づけの待ちには、その分を足す（1プロセスあたり 1 秒 × N）。`StartBudget` は本番の値のまま使い、短くしない（短くするのは、待つ時間を超えるテストだけ。そのテストは、超えることを op のモックの遅延で作り、`StartBudget` との差を 2 秒以上にする）。
- 偽 upstream の `listening on ...` の行に、relay や hub の実装を合わせない（`docs/test-doubles.md` §2.2）。

### 12.5 macOS

- `scripts/test-darwin.sh ./internal/state ./internal/relay ./internal/cli ./internal/hub` を、各 PR で通す。socket、lock、プロセスの切り離しを扱うので、**`--race` も**（CLAUDE.md の「プロセスを扱う変更の PR」）。プロセスを扱うテストを足した PR は、作者も `--race` を `-test.count` で繰り返す（`progress.md` の教訓）。
- macOS で確かめる点: socket の代わりの置き場所（§12.2）、flock の引き渡しと SIGKILL での解放（§17 で一度【実測】）、`Setsid`、`hub.log` への書き込み、`TMPDIR` の下のフォルダの mode。
- **CI に macOS のランナーは足さない（B5。2026-12-05 の決定。課金が増えるため）。** 時期の範囲（M2 では足さず、M5 の前にもう一度考える）は、ユーザーの決定ではなく、オーケストレーターの扱い（§14.2）。macOS での実行は、上の各 PR の `scripts/test-darwin.sh` で担保する。macOS のコードのコンパイルと静的検査（darwin の `go vet` と lint）は、もう1本の判断点 8 = (a) で、Linux の CI と `check` に足される（もう1本の O0）。

### 12.6 `.golangci.yml`（P2）

- `fmt.Fprint*` の errcheck の免除は残す（stderr の診断と usage）。relay の stdout への書き込みは `fmt` を通さず、§6.5 の writer がエラーを見る（契約。レビューで見る）。stdout の書き込みの失敗で relay が終わるテスト（§12.3）が、エラーを見ていることを固定する。
- 採らなかった案: 免除を外す（stderr への全部の書き込みに `_ =` が要り、得るものがない）。`forbidigo` で relay の package の `fmt.Fprint*` を禁じる（linter を足すことになり、`.golangci.yml` の変更が要る。レビューで足りる）。

## 13. PR の分け方

### 13.1 一覧

B6 = I2（2026-12-05 の決定）の形。最初の PR は、もう1本のメモの持ち主の確認（W0）。このメモの実装の PR は Q1〜Q5（Q5 は Q5a と Q5b の2本）と、実装の後の README の Q6。設計の判断を README に入れる R は、オーケストレーターが出す（§14.2）。「host の確認」の列は、MCP host の確認（C1〜C8。§0.8、§10）を待たずに進めるか、待つか。

| PR | ブランチ | 触るファイル | 依存 | host の確認 | 完了条件 |
|---|---|---|---|---|---|
| W0 | もう1本のメモの O0 `m2-ci-darwin-vet`、O1 `m2-owner-check-upstream`、O2 `m2-owner-check-hub`（O0 → O1 → O2 の3本。§14.2） | もう1本の §9.1（O0: `.github/workflows/ci.yml`、`scripts/dev.sh`、README §14.2 の `check` の行。O1: `internal/upstream`。O2: `internal/hub`、`internal/cli` のテストと doc comment（フラグは触らない）、README の実装の後に正しくなる文、`docs/manual-test.md`） | - | **先に進める**（左右されない） | もう1本のメモ。**merge 済み（O0 は PR #42。2026-12-05。O1 は PR #46、O2 は PR #48。どちらも 2026-12-06）** |
| R | `m2-readme-decisions`（オーケストレーターが出す。§14.2） | `README.md` だけ（このメモの §15.1 と §15.4、もう1本の §10.4 の決定の記録の分） | 2本のメモの merge の後。実装の第1波（O0、O1、Q1）と並行 | **先に進める**（左右されない） | このメモの §15.1 と §15.4 の全部と、もう1本の §10.4 の R の分。ユーザーの merge の確認が要る。**merge 済み（PR #43。2026-12-05）** |
| Q1 | `m2-state` | `internal/state/`（`doc.go` を置き換え、`state.go`、`lock.go`、`socket.go`、`respawns.go`）、`internal/testutil/fakegit/`（新規）、`docs/test-doubles.md`（偽の `git` の節） | なし。**W0 と並行してよい** | **先に進める**（作りは左右されない。ただし state dir の置き場所の決め方は、C6 しだいで小さく直すことがありうる。§4.3。B6 に添えた但し書き。C6 の結果（2026-12-06）では直さない。オーケストレーターの判断。§14.2） | §3.1 の宣言、§4、§12.3 の `state` の行。**merge 済み（PR #44。2026-12-06）** |
| Q2 | `m2-hub-relay-hooks` | `internal/hub/`（`run.go`、`run_docker.go`、`server.go`、`socket.go`、`budget.go`（新規））、`internal/cli/hub.go`、式の部品の定数を公開する `internal/secret/op.go`、`internal/upstream/upstream.go`、`docker.go`（§13.3 の Q2）。B8 = H1 の `Connection: close` もこの PR | **Q1 と O2 の merge の後**（O2 とは同じファイル。Q1 の `state.MaxConfigBytes` と `TryLock` を使う） | **先に進める**（左右されない） | §3.4、§12.3 の `hub` と `cli`（hub のフラグ）の行、B8 のテスト。**merge 済み（PR #49。2026-12-06）** |
| Q3 | `m2-relay-proxy` | `internal/relay/`（`doc.go`、`proxy.go`、`message.go`、`sse.go`、`errors.go`、`main_test.go`、`proxy_test.go`。Q4 より先なら `types.go` も。実績（PR #60）では、`main_test.go` と `types.go` は変更なし） | Q2（定数）と、**host の確認の結果**（C1 と C2 の結果が出れば始めてよい。場合 4 ならユーザーの判断の後。オーケストレーターの読み。§13.3 の Q3） | **待つ**（`server/discover` に返す code（§10.2）と、§6.1 の読む範囲が、host が最初に送るものに左右される。Q7 が増えるのは、場合 4（§10.3）でヘッダを作ると決めたときだけ）。**2026-12-06 に C1 と C2 の結果が出て、待ちは終わった**（場合 2。code は `-32601`。Q7 は増えない。§10.3） | §6、§7、§10.2、§12.3 の `relay`（中継）の行。**merge 済み（PR #60。2026-12-07。§13.3 の Q3）** |
| Q4 | `m2-relay-start` | `internal/relay/`（`start.go`、`start_test.go`、package 専用の hub の役、`types.go`（§3.2 の `Options`、`Kind`、`Error`。Q3 と共有）） | Q1、Q2。Q3 と並行してよい（共有のファイルの扱いは §13.3 の Q4） | **先に進める**（C3 で作りは変わらない） | §5、§12.3 の `relay`（起動）の行。**merge 済み（PR #52。2026-12-06）** |
| Q5a | `m2-relay-cli` | `internal/cli/`（`cli.go`、`relay.go`（新規）、`main_test.go`、`relay_test.go`）、`cmd/mcp-repo-relay/main.go`、`internal/relay/relay.go`。実績（PR #62）は §13.3 の Q5a | Q3、Q4 | **待つ**（中身は左右されないが、Q3 に依る。待つのは、host の確認ではなく Q3 の実装の PR）。Q3 は 2026-12-07 に merge され（PR #60）、待ちは終わった | §3.3、§3.5、§9、§12.1（「運転中に hub が終わる」は、起動し直さずに終了コード 3 で終わることを見る。実績の `TestRelayLostHub` は、次の要求への error（`-32603`、`hub_unavailable`）、stderr の「does not start it again」、`op read` が1回のままであることも見る。「起動し直しの上限と口 (iii)」は Q5b）、§12.2。**M2 の完了条件のテストが Linux と macOS（`--race`）で通る**。**merge 済み（PR #62。2026-12-07。§13.3 の Q5a）** |
| Q5b | `m2-relay-respawn` | `internal/relay/relay.go`（と、そのテスト）、`internal/cli/relay_test.go`。実績（PR #64）は §13.3 の Q5b | Q5a | **待つ**（中身は C8 に左右されないが、Q3 に依る。待つのは、host の確認ではなく Q3 の実装の PR）。Q3 は 2026-12-07 に merge され（PR #60）、Q3 の待ちは終わった（Q5b は Q5a を待つ）。Q5a も 2026-12-07 に merge され（PR #62）、待ちは終わった | §8、§12.1 の「運転中に hub が終わる」と「起動し直しの上限と口 (iii)」の行。**merge 済み（PR #64。2026-12-07。§13.3 の Q5b）** |
| Q6 | `m2-readme` | `README.md`、`docs/manual-test.md` | Q5b の後。host ごとの行は、host の確認の結果の後。Q5b は 2026-12-07 に merge され（PR #64）、Q5b の待ちは終わった | **一部が待つ**（§15.3 の行） | §15.2 と §15.3 の全部。**merge 済み（PR #67。2026-12-07。§13.3 の Q6）**。「host の確認」の欄の「一部が待つ」は、はじめの計画。実績は、host ごとの行を分けずに入れ、結果のない分の一部は「まだ測っていない」「まだ確かめていない」と書いて merge した（§13.2） |

- host の確認の結果が出たら: 場合 1〜3（§10.3）は、Q3 の定数（§10.2）を決める。場合 4 なら、Q3 の前に、ヘッダを作るかをユーザーが決める。Q7 `m2-relay-mcp-headers` が増えるのは、場合 4 で「作る」を選んだときだけ（§6.1 の範囲の変更）。C6 で state dir の置き場所の決め方を直すことになれば、Q1 の後の小さな PR（Q1 の前なら Q1 の中で）。**結果（2026-12-06）:** 場合 2。定数の code は `-32601` で、Q3 の実装の前に、オーケストレーターが決めた（§10.2、§14.2。前の版は「Q3 の中で決める」）。Q7 は増えない。C6 では state dir の決め方を直さない（オーケストレーターの判断。§14.2）。

### 13.2 波

B6 = I2 の形。host の確認を待たずに進めるのは、第1波から第3波の Q4 まで。

- **第1波（並行）:** O0、O1、Q1（取り決めの「実装の第1波」。§14.2）と、R（2本のメモの merge の後）。W0 の merge の順は O0 → O1 → O2。**O1 の着手は O0 の merge を待たない。O1 の merge は O0 の後**（O1 の完了条件が、O0 の足した darwin の検査に依るため。もう1本の §9.1、§9.3。O0 が入る前の作業中は、O1 が同じ検査のコマンドを手で回す）。
- **第2波:** O2（O1 の後）。続けて Q2（Q1 と O2 の merge の後。必須の条件。§13.3 の Q2）。
- **第3波:** Q4（Q1、Q2 の後）。Q3 は、Q2 の後で、host の確認の C1 と C2 の結果が出てから（場合 4 なら、さらにユーザーの判断の後。オーケストレーターの読み。§13.3 の Q3。確認が早く済めば、Q4 と並行）。C1 と C2 の結果は 2026-12-06 に出て、場合 4 ではなかったので、Q3 の確認の待ちは終わった。
- **第4波:** Q5a（Q3、Q4 の後）。M2 の区切りとして、`scripts/test-darwin.sh --race` の全 package を通す。
- **第5波:** Q5b（Q5a の後）。もう一度 `--race` の全 package。
- **最後:** Q6（Q5b の後）。host ごとの行（§15.3）は、その行の確認の項目の結果の後（結果が出そろう前に Q6 を出すときは、host ごとの行だけを後の小さな PR に分けてよい）。→ Q6 は、M2 の実装の PR（Q1〜Q5b）のすべての後に merge された（PR #67。2026-12-07）。host ごとの行は分けず、Q6 に入った。結果がまだない項目の一部（C3 の Claude Code と Cursor の打ち切り、サブフォルダと worktree の cwd など）は、README に「まだ測っていない」「まだ確かめていない」と書いた（§15.3 の各行の印）。
- `go.mod` は変えない（新しい依存はない。flock、setsid は `syscall`）。このメモの PR は、`.golangci.yml` と CI の workflow を変えない（B5 = 足さない。darwin の vet と lint は、もう1本の O0 が CI と `check` に足す）。
- 1つの PR が大きすぎないように、中継（Q3）と起動（Q4）を分け、cli の入口と完了条件のテスト（Q5a）と、運転中の起動し直し（Q5b）を分けた。Q3 は、テストの量が一番多い見込み。Q3 を待つ間に Q1、Q2、Q4 が進むので、確認がその間に済めば、待ちは生じない（確認の前の見込み。C1 と C2 の結果は 2026-12-06 に出た）。

### 13.3 PR ごとの決まりと、任せる点

実装のワーカーは、下の「共通の決まり」と、自分の PR の節を読めば足りるように書いた（節が指すこのメモの節は読む）。

**共通の決まり**
- このメモの PR（PR #37）を main に入れてから依頼する。実装の PR は、このメモを触らない。§3 の契約や、ここに書いた決まりを変えたくなったら、実装の前に報告する。
- 決まったこと（§14.1。B1 = L1、B2 = K1 と K1b、B3 = N1、B4 = P1、B5 = 足さない、B6 = I2、B7 = F1、B8 = H1、もう1本の判断点 1 = (a)、2 = (a)、3 = (a)、7 = (e)、8 = (a)）と、口 (iii)＋(iv)（§14.2）は、実装の PR では変えない。採らなかった案（§14.4）を実装しない。
- エラーの文言、コメント、スクリプトの出力は英語。relay が書くもの（stderr、`relay.Error` の文言、relay が作る JSON-RPC の error）に、本文、ヘッダの値、hub か upstream が決められるバイト列、外の package のエラーの文言、config の値（`[inject.*]` の値、`args`）を入れない（§3.2）。公開する名前には doc comment を書く。
- テスト: 本物の `op`、`docker`、`git` に届かないこと（名前で実行する前に、解決先が代役であることを確かめる。CLAUDE.md、§12.2）。ダミーの token は `github_pat_dummy` で始める。socket と lock は `t.TempDir()` の下（§12.2 の短いフォルダの例外を含む）。時間に頼らない（§12.4）。
- `scripts/dev.sh check` を通す。実装の PR（Q1〜Q5b）は、`scripts/test-darwin.sh` を、§12.5 のとおり `--race` も付けて通す（どれも socket、lock、プロセスのどれかを扱う）。R と Q6 は README と文書だけなので当たらない。作者とは別のワーカーがレビューする。
- 下の「任せる」は、担当者が決めてよい点。決めた内容は、PR の本文に1行ずつ書く。

**W0（もう1本のメモの O0 → O1 → O2）**
- 中身はもう1本のメモの §9 が正本。O0 は CI の workflow の変更（darwin の vet と lint を Linux の CI と `check` に足す。判断点 8 = (a)）。O1 は `internal/upstream`（判断点 7 = (e) で、`exec.go` が子を `Setsid` で起動する）。O2 は `internal/hub`、`internal/cli` のテストと doc comment、README の実装の後に正しくなる文、`docs/manual-test.md`。O2 は cli のフラグを触らない（判断点 7 = (e) で、足すフラグがない）。
- このメモに関わる点: O1 が `upstream.OwnerCheckBudget`（1 秒）を公開する（Q2 の `StartBudget` が使う）。O2 が `X-Relay-Error: upstream_not_verified`（502）を足し、運転中の確認の失敗で hub が止まるときに、`level=ERROR` の固定の行（`the upstream was stopped because its port could not be verified`。属性なし）を出す（口 (iii) の契約。§8。もう1本の §6.3 の 4）。O2 と Q2 は `internal/hub/run.go`、`server.go` を両方が触る（`internal/cli/hub.go` も、O2 の doc comment の分だけ小さく重なる。Q2 は README を触らない）ので、Q2 は O2 の後。B8 は Q2 に入れ、O2 には入れない。O0 は、このメモの PR とファイルが重ならない。

**R（`m2-readme-decisions`。オーケストレーターが出す。§14.2 の取り決め）**
- 触るファイル: `README.md` だけ。依存: 2本のメモの merge の後。実装の第1波（O0、O1、Q1）と並行。
- 中身（2本のメモの決定の記録の全部を、1本の PR で）: このメモの §15.1 の全部（D14、D16、D26 の文面と参照、§12 の M2 の「着手の前に」と応答を読むときの決まりとランナーの行、§11-6、§11-10）と、§15.4 の判断（§10 に足す）。もう1本のメモの §10.4 のうち R の分（D-OC1〜D-OC7、D53 の末尾の参照、§12 の M2 の持ち主の確認の前提の文、§11-10 の darwin の vet と lint の文）。実装の後の記述（このメモの §15.2、もう1本の O0、O2 の分）と、host の確認の後の記述（§15.3）は入れない。
- 決まり: §10 の判断の番号は、R が全部振る（2本のメモの仮の名前は使わない）。決まったことを、実装が済んだ事実のように書かない（「M2 で入れる」の形）。§11-10 は2本のメモが別々の文を出しているので、1つの項にまとめる（閉じない。ランナーに触れる文案（D-OC7 を含む）は、ランナーの話が閉じたように読めない形にする。§15.1）。README の lock を扱う手順の節（§4.3、§6.2）は、本文を書き換えず、「M2 で変わる」の1行を添えるだけ（§15.1。本文は Q6。→ Q6（PR #67。2026-12-07）が本文を書き換え、この1行を外した。§15.2 の §4.3 と §6.2 の行）。PR の本文で、ユーザーの merge の確認が要ること（D53 の前提と守りの外、D14 の文面、終了コード 3 の意味、lock を hub に引き渡す判断（README の lock を扱う手順が M2 で変わる））を明示する。

**Q1（`m2-state`）**
- 触るファイル: `internal/state/`（`doc.go` を置き換え、`state.go`、`lock.go`、`socket.go`、`respawns.go`。分け方は任せる）、`internal/testutil/fakegit/`（新規。偽の `git` の sh のスクリプトと、解決先を確かめる `RequireFirstInPath`。Q5a の cli のテストも使うので、package 専用にしない）、`docs/test-doubles.md`（偽の `git` の節を末尾に足す。既存の節の番号を変えない）。
- 依存: なし（`procenv` は main にある）。W0 と並行してよい。host の確認を待たない。
- 完了条件: §3.1 の宣言のとおり（`RespawnsWithin` と `RecordRespawn` を含む。使うのは Q5b）、§4、§12.3 の `state` の行。Linux と macOS（`--race` を含む）。
- 決まり: §3.1 の宣言と規則。自分のプロセスの環境を読まない。`git` の文言をエラーに入れない。偽の `git` は名前で実行する前に解決先を確かめる。テストの lock の持ち主は、子のプロセス（テスト用バイナリの役）で作る（同じプロセスの中の flock は、別の fd でも、OS によって振る舞いが違いうる【推測。macOS は flock を記述ごとに持つので同じ結果の見込み】）。`respawns` の数え方と書き直し方（未来の時刻と読めない行は窓の中、書くときに窓より古い行を落とし、読めない行を now の行に置き換える）は §8 の K1b の細部。
- 但し書き（B6 = I2）: state dir と socket の置き場所の決め方（`Home`、§4.4）は、host が relay に渡す環境（C6）しだいで、後から小さく直すことがありうる（§4.3）。作りは変えない。
- 任せる: ファイルの分け方、エラーの文言、`start-failed` と `respawns` の1行の書式。

**Q2（`m2-hub-relay-hooks`）**
- 触るファイル: `internal/hub/`（`run.go` の `RunOptions`、`run_docker.go` の label、`server.go` の定数の公開と `Health.Key` と入口の断りの `Connection: close`、`socket.go` の `SocketPathLimit`、`budget.go`（新規））と、そのテスト、`internal/cli/hub.go`（フラグ）と、そのテスト。式の部品の定数を公開する `internal/secret/op.go`、`internal/upstream/upstream.go`、`docker.go`（下の「式の部品の定数」。名前の公開だけ）。
- 依存: Q1 と O2 の merge の後。O2 とは同じファイル（`run.go`、`server.go`）を触る。Q1 の `state.MaxConfigBytes`（`--config-stdin` の上限。§3.4）と、`--lock-fd` のテストの `TryLock`（§12.3）を使う（(A。レビューの後)。Codex のレビューの B-1）。host の確認を待たない。
- 完了条件: §3.4、§12.3 の `hub` と `cli`（hub のフラグ）の行。前景の hub（フラグなし）は M1 と同じに動く（既存のテストがそのまま通る）。B8 のテスト（下）。
- 決まり: §3.4。`--lock-fd` の fd に close-on-exec を立てるのは、`hub.Run` を呼ぶ前（op や docker を起動する前）。`--config-stdin` で読むのは cli（`hub.Run` は `ConfigData` を受けるだけ）。`StartBudget` は exec のときに `upstream.OwnerCheckBudget` を足し、`ready_timeout` は1回分（もう1本の判断点 1 = (a)）。
- **B8 = H1（入れる。急がない。§14.1）:** hub が本文を読む前に断る応答（404、405、415、503 `shutting_down`、503 `upstream_exited`）のうち、本文のある要求（`Content-Length` が 0 でないか、chunked）への応答にだけ `Connection: close` を付ける（調査 `docs/investigation/m1-hub-entry-refusals.md` の案 (b)）。本文のない断りは keep-alive のまま。413 の close は M1 のまま。テストは `TestBodyLimit` の chunked の場面と同じ形で、本文の途中で止まったクライアントに印つきの応答が届くことと、本文のない断りでは接続が続くことを、時間に頼らずに見る。引き換え: close を無視して続けて書くクライアントの次の要求は、応答なしで切れる（upstream には届かない。Go は pipeline しない）。クライアントが自分で keep-alive を切ったときの `EPIPE` は、この直しでは直らない（relay は keep-alive を切らない。§6.3）。O2（持ち主の確認）の範囲を広げないために、Q2 に入れる（§14.2）。
- **式の部品の定数（(A。レビューの後)。Codex のレビューの B-3。前の版の「公開するか写すかは任せる」を決めた）:** `StartBudget` と `StopBudget` の部品のうち、ほかの package の非公開の定数は、Q2 がその package で公開する（値は変えない。写さない）。main で非公開のものは、`secret` の `defaultKillGrace`（2 秒。`op` を止めるときの SIGTERM から SIGKILL まで）と `pipeGrace`（1 秒。起動の式の「2×KillGrace + 1s」の 1 秒。`op.go` の `WaitDelay: grace + pipeGrace`）、`upstream` の `dockerCommandTimeout`（10 秒。`docker image inspect` の上限）、`defaultStopGrace`（5 秒。停止の式の既定の猶予）、`cleanupMargin`（10 秒。exec の後始末）、`dockerCleanupMargin`（30 秒。docker の後始末）【読んだ: main と同じ worktree のコード。`pipeGrace` と `defaultStopGrace` は Codex の最後の確認の 1 で足した】。`hub` の中の部品（`defaultSecretTimeout` など）は `hub` の定数のまま使う。`upstream.OwnerCheckBudget` は O1 が公開する。写さない理由: `hub` のテストから、ほかの package の非公開の定数の値を確かめられない（§12.3 の「部品の定数から計算した値と一致」が書けない）。触るファイルに `internal/secret/op.go`、`internal/upstream/upstream.go`、`internal/upstream/docker.go` が加わる（O1 も `upstream.go`、`docker.go` を触るが、Q2 は O2 の後なので、順番の上の衝突はない）。
- 任せる: `StartBudget` の実装の置き場所（`budget.go` の中の形）、公開する名前（`Default` を付けるなど。値と意味は変えない）。

**Q3（`m2-relay-proxy`）**
- 触るファイル: `internal/relay/`（`doc.go`、`proxy.go`、`message.go`、`sse.go`、`errors.go`（§7.4 の JSON-RPC の error だけ。§3.2 の `Options`、`Kind`、`Error` は Q4 の `types.go`。Q3 が先なら同じ中身で持つ。§13.3 の Q4）、`main_test.go`、`proxy_test.go`）。`doc.go`（main にある。更新する）、`main_test.go`、`types.go` の扱いは、§13.3 の Q4 の「共有のファイル」。実績（PR #60）では、`main_test.go`（新しい役が要らなかった）と `types.go`（そのまま使った）は変更なし。
- 依存: Q2（定数）と、**host の確認の結果**（B6 = I2。Q3 の中身を左右するのは C1、C2）。
- **始める条件（オーケストレーターの読み、2026-12-05。レビュー役の意見と同じ。決定（B6 = I2）の一部ではない。§14.2）:** 手順書の最小限の回で C1 と C2 の結果が出れば、始めてよい。場合 4（§10.3）なら、Q3 の前にユーザーの判断を待つ。ほかの C は Q3 の中身を変えない（C3、C4、C5、C8 は README の案内、C6 は Q1）。C7 が変えうるのは §6.7 の stdin の終わりの待ち（1 秒）の定数で、後から直せる。
- 完了条件: §6、§7、§10.2、§12.3 の `relay`（中継）の行。hub は起動しない（テストの中の `hub.Server`）。hub につながる前に行を貯め、`server/discover` はその場で扱い（§6.2、§10.2）、つながったら貯めた行を順に送る形（§6.2、§5.5 のうち中継の分。(A。レビューの後)。Codex のレビューの B-4。つながる時を差し替えられる形で確かめる）。
- 決まり: §6、§7（本文を書き換えない、読む範囲は §6.1 の表だけ）、§10.2（`server/discover` の code と message は relay の定数1か所。値は `-32601` で確定（2026-12-06 の確認の結果は §10.3 の場合 2。前の版は「値は確認の結果（§10.3 の場合 1〜3）で決める。場合 4 なら、Q3 の前にユーザーの判断を待つ」））。stdout は1つの writer。stderr とエラーに出さないもの（§3.2）。keep-alive を切らず、応答を待たずに本文を送り切る（§6.3）。送り直しは §7.5 だけ（`upstream_unreachable` と `upstream_not_verified` は送り直さない。B4 = P1）。
- 任せる: 要求ごとの goroutine と、待っている `id` の持ち方。SSE の読みの内部（`bufio` の使い方）。error の `message` の文言。
- **host の確認の結果（2026-12-06）と、Q3 の前の決め（§14.2）:** 場合 2 で、`server/discover` に返す code は `-32601`（§10.2、§10.3）。中継と `Run` の間は非公開の口 `connect func(ctx context.Context, respawn, session bool) (string, error)` で、中継は session の有無を渡すだけで、自分では打ち切らない（Q5b の範囲）。`connect` が失敗したときの `data.reason` は、session があれば `session_lost`、なければ `hub_unavailable`（ほかの失敗は §7.4 の表のまま）。`server/discover` を含む batch と、`id` のない `server/discover` は §10.2。~~口の名前や形は Q3 の PR で変わりうるので、Q3 の PR の本文が正。~~
- **merge 済み（PR #60。2026-12-07）。確定した形:** 中継は `internal/relay/proxy.go` の非公開の `proxy`。`newProxy(o Options, connect connectFunc)` で作り、`(*proxy).run(ctx) error` を1回呼ぶ。口は `type connectFunc func(ctx context.Context, respawn, session bool) (string, error)`（hub の socket のパスを返す）。`connect` が返した `*Error` は、そのまま `run` が返す（`*Error` を含まないエラーは KindStart に置き換える。親の `ctx` が終わっていれば nil。§13.3 の Q5a）。Q3 の実装の中で決めたこと（D8、P7）と、PR #60 の本文の外で決めたこと（Q5a の前の決め、M3 で見直す2件）は §14.2。§6、§7、§10.2 には、実装で分かった読みを「Q3 の実装で分かった（2026-12-07）」の印で足した。

**Q4（`m2-relay-start`）**
- 触るファイル: `internal/relay/`（`start.go`、`start_test.go`、package 専用の hub の役、`types.go`）。`doc.go` と `main_test.go` の扱いは、下の「共有のファイル」。
- **共有の宣言（(A。レビューの後)。Codex の試しのレビューの 3 と、Codex のレビューの B-2）:** §3.2 の `Options`（全部の欄）、`Kind`（`KindPrecondition`、`KindStart`、`KindLost`）と `Error` は、Q4 が `internal/relay/types.go` に、§3.2 の宣言のまま入れる（差し込み口が `*relay.Error` を返し、起動が `Options.HubCommand` などを使うので、Q4 だけでコンパイルできるように）。`Run` は入れない（Q5a）。Q3 も `Options`（`Stdin`、`Stdout`、`Stderr` など）を使う。Q3 の `errors.go` は、relay が作る JSON-RPC の error（§7.4）だけを置き、これらを宣言しない。Q3 が Q4 より先に要るときは、`types.go` を同じ中身で持ち、後に merge するほうが合わせる。欄の型（`config.Kind`、`*state.Dir`）は main と Q1 にあるので、Q3 と Q4 のどちらが先でもコンパイルできる（Q3 も Q2 を通して Q1 の後）。
- **共有のファイル（(A。レビューの後)。Codex のレビューの A-4 と、最後の確認の 3）:** Q3 と Q4 が共有するのは3つ。`doc.go` は main にすでにある（M0 の骨組み）ので、先に入るほうが更新し、後のほうは必要なら書き足す。`main_test.go`（`TestMain`）と `types.go`（上の共有の宣言）は、先に入るほうが足し、後のほうは既存の `TestMain` に自分の役（Q4 の package 専用の hub の役）を足し、`types.go` の宣言をそのまま使う（2つ目の `TestMain` も、同じ型の宣言も作らない）。
- 依存: Q1、Q2。Q3 と並行してよい（共有のファイルは上の3つ）。host の確認を待たない。
- 完了条件: §5、§12.3 の `relay`（起動）の行。**Q4 単独で確かめる範囲（(A。レビューの後)。Codex のレビューの B-4）:** lock の取り方と引き渡し、health の読み方、stale の片づけ、hub の spawn、ready を待つ、時間切れ、起動の失敗（`start-failed`、`hub.log` から写す行、終了コードの対応）、差し込み口、待っている間の取り消し（`ctx` の取り消しで、hub を止めずに戻る）。起動の結果は、呼ぶ側（Q5a の `Run`）に返すところまで。
- **Q4 の外に置くもの（(A。レビューの後)。同じく B-4）:** §5.5 の「待っている間も stdin を読み、`server/discover` には hub を待たずに答える。ほかの行は貯めて、つながったら順に送る」は、Q3 の中継（§6.2、§10.2）と Q5a の結合で確かめる（Q3 は貯める形と `server/discover` の即答、Q5a は起動の待ちと組み合わせた形。§12.1 の「`server/discover`」と「待つ間に relay が終わる」の行）。§5.7 の「host に送った要求には §7.4 の error を返してから終わる」は、error の形は Q3（§7.4）、起動の失敗と組み合わせた形は Q5a（§12.1 の「起動の失敗」の行）。
- 決まり: §5 の全部（上の「Q4 の外に置くもの」を除く）。lock は hub に引き渡す（B1 = L1。§5.1。`--lock-fd 3`、`hub.lock` を誰も消さない）。lock が取れたら stale（§5.6）。起動の失敗は `start-failed` に書き、待っていた relay も失敗で終わる（B7 = F1。§5.7、§5.8）。hub は必ず `Setsid` で起動する（切り離しのため。§5.3）。hub に signal を送るのは §5.5 の時間切れだけ。
- **Q5b の差し込み口（(A。レビューの後)。2026-12-05 の決定の差分のレビューの推奨 R3）:** 運転中の起動し直しの前の検査（§8 の口 (iii) と上限。Q5b）を差し込める非公開の口を置く。口は、lock を持った状態で呼ばれ、起動してよいか、だめなら返す `*relay.Error`（断ると決めたときは KindLost、決めるために要る state を読めない、書けないときは KindPrecondition。§8 の「口の中の順番と戻り値」）を返す形（関数の欄など）（前の版は「`*relay.Error`（KindLost）」だけ。Kind の分け方は、オーケストレーターが 2026-12-07 に決めた。PR #64 のレビューの C1）。Q5b は `start.go` を触らずに、この口に検査を入れる（実績: PR #64 は `start.go` の `allowStart` のコメントだけを、上の Kind の分け方に合わせて直した。オーケストレーターの許可。§13.3 の Q5b）。最初の起動（その relay がまだどの hub にもつながっていない）か、運転中の起動し直しかを、口に渡す。
- **口の位置（(A。レビューの後)。再レビューの推奨 N2）:** §5.5 のループの、`TryLock` が取れた後の `start-failed` の確認と health の確かめ直しの後、stale な socket を消す前（§5.5 の擬似コード）。前に置かない理由: ほかのセッションの起動が失敗した直後（F1 で終わるべき場面）に、起動し直しの記録を書かないため。口が「だめ」を返したら、lock を放し、`start-failed` を書かず（起動は失敗していない）、socket も消さずに（次に lock を取った relay が片づける）、その `*relay.Error` で終わる（Kind は口が決める。上の項。前の版は「その `*relay.Error`（KindLost）で終わる」）。
- **既定の口の書き方（(A。レビューの後)。再レビューの推奨 N3）:** 口は欄（関数の値）にし、**nil なら「起動してよい」と読む**。Q4 の時点では欄を設定しない（nil）。引数に名前のある、何もしない既定の関数は置かない（revive の `unused-parameter` に当たる。再レビューの実測）。
- 任せる: ループの間隔（100ms を目安）、stderr の文言、差し込み口の欄の名前と引数の形（上の決まりの範囲で）。

**Q5a（`m2-relay-cli`）**
- 触るファイル: `internal/cli/`（`cli.go`、`relay.go`（新規）、`main_test.go`、`relay_test.go`）、`cmd/mcp-repo-relay/main.go`、`internal/relay/relay.go`（`Run` が起動と中継をつなぐ。運転中に hub を失ったら KindLost で終わる形まで）。
- 依存: Q3、Q4（Q3 に依るので、host の確認の後）。
- 完了条件: 表（§13.1）の行のとおり。**M2 の完了条件のテストが Linux と macOS（`--race`）で通る。** Q4 の外に置いた、起動の待ちと中継を組み合わせた形（hub を待つ間の `server/discover` の即答、起動の失敗で §7.4 の error を返してから終わること）も、ここで確かめる（(A。レビューの後)。§13.3 の Q4）。
- 決まり: §3.3、§3.5（予約名。B3 = N1）、§9。`cli.Run` の引数に stdin を足す（`internal/cli` の既存のテストも直す）。`TestMain` の `hub` の振り分け（§12.2）。運転中に hub を失ったら、起動し直さずに KindLost で終わる（Q5b で起動し直しを足す。Q5a の merge から Q5b の merge までの main は、K3 と同じ動き）。Q5b は 2026-12-07 に merge され（PR #64）、起動し直しが入った（§13.3 の Q5b）。
- 任せる: relay のフラグの解析の細部（`flag` の使い方）。
- **merge 済み（PR #62。2026-12-07）。確定した形:**
  - `internal/relay/relay.go` の `Run(ctx, Options) error`: options を確かめ（stdin を読む前に KindPrecondition）、`Stderr` を1回だけ lock つきの writer で包んで起動と中継に渡し、`connect` を `starter.start(ctx, respawn)` にして中継を走らせる。Q5b までは、`allowStart` に `refuseRespawn` を置き、`respawn=true` を KindLost（「does not start it again」）で断る。`connect` は `session` の引数を使わない。Q5b（PR #64）で、`refuseRespawn` は `respawnGate` に替わり（`refuseRespawn` は main にもうない）、`connect` は `newConnect` が作って、session の有無を口に渡す（§8 の「口の中の順番と戻り値」、§13.3 の Q5b）。
  - 入口（`internal/cli/relay.go` の `runRelay`、`awaitRelay`、`relayMain`）は §3.3、§9.1、§9.3。`TestMain` は、第1引数の `hub` を、ほかの何より先に `Run` に振り分け（§12.2）、どの役にも当たらず `-` で始まらない第1引数では、テストを走らせずに、テスト用バイナリをすぐに終了コード 64 で終わらせる（suite を子で走らせ直さないため）。
  - 実績の触ったファイル（PR #62）: 割り当ての `internal/cli/`（`cli.go`、`relay.go`、`main_test.go`、`relay_test.go`）、`cmd/mcp-repo-relay/main.go`、`internal/relay/relay.go`。`relay.go` のテストの `internal/relay/relay_test.go`（新規）も足した（割り当てには書かれていなかった）。割り当ての外で触ったもの: `internal/relay/start.go`（`closeOnExec` の一覧の取り方だけ。F1。§5.3）と `start_test.go`、`internal/relay/doc.go`（`Run` の説明）、`internal/cli/hub.go`（`runHub` が `stdin` を受ける。§3.3）と `hub_test.go`、`internal/cli/cli_test.go`。このうち、PR #62 の本文がオーケストレーターの許可として明記しているのは、`start.go` の一覧の取り方だけ。
  - 決まりにない点で、オーケストレーターが 2026-12-07 に決めたこと: signal の後の終了コード（§9.1、§9.2。§5.7 の細部の「Q5a も付け替えない」の取り下げ）、stderr の包み方（§9.3）、§12.1 の health の `pid` のために製品に口を足さないこと（§12.1）、Q5a の分かっている限りの扱い（§16）。
- **Q3 からの申し送り（PR #60 の本文の「Notes for Q5a」の要点。2026-12-07）:**
  - `run` が返すのは、nil（stdin が終わった、`ctx` が終わった、stdout が壊れた。`connect` が失敗しても、親の `ctx` がすでに終わっていれば nil）、`connect` の失敗（下の「`connect` が失敗したら」）、または upstream が session を終えたとき（`Mcp-Session-Id` を付けて送った POST への印のない 404。§6.4）の KindLost の `*Error`。`run` は自分の goroutine を待って戻るが、stdin の読みの goroutine だけは、stdin が閉じるまで `Read` に留まりうる。
  - `connect` は、`run` の始めに `respawn=false, session=false`（最初の起動）ですぐ呼ばれ、メッセージを2回目に送る前（§7.5 の (1)、(2)）に `respawn=true` で呼ばれる。`session` は、中継が `Mcp-Session-Id` を持っているか。呼び出しは重ならない。中継が終わると `ctx` は取り消され、そのときの `ctx.Err()` は失敗ではない。中身は `starter.start(ctx, respawn)` が自然で、`allowStart` で `respawn=true` を KindLost で断れる（ここまでが PR #60 の申し送り）。Q5a の決まり（運転中は起動し直さない）は、この形にする（オーケストレーターが 2026-12-07 に決めた。§14.2 の「Q5a の前に決めたこと」の 1）。`start` は、既知の socket の hub がまだ使えるかを `allowStart` より先に見るので、再利用できれば口を呼ばずにそのまま使う。口が断るのは、新しい起動の許可が要るときだけ（新しく選ぶ fallback の socket の確認は、口の後。`internal/relay/start.go`）。
  - `connect` が戻る前: 中継は stdin を読み、`server/discover` は、中継がその行を取り込めたらその場で扱い（待ち行列がいっぱいなら待つ。§6.2）、ほかは貯める（§5.5）。stdin の EOF か `ctx` で nil を返し、`connect` の `ctx` を取り消す（hub は起動を続ける）。`connect` が失敗したら、答えのない要求の全部に §7.4 の error（`hub_unavailable`、session があれば `session_lost`）を書いてから、error を返す。返すのは、契約どおりの失敗なら `connect` が返した元の `*Error`。`*Error` を含まないエラーは、防御のため KindStart の `*Error`（「the hub could not be reached」）に置き換える。starter が出した診断は、中継はもう一度は出さない（starter には、`checkOptions` や `allowStart` の失敗のように、stderr に書かずに戻る経路もある）。例外は §16 の「M3 への申し送り」の「起動の失敗のとき、先に読んだ1行に error が返らない」。
  - signal（§9.1）: `ctx` を取り消すと、中継は送っている途中のものを取り消し、§6.7 の形で `DELETE`（1 秒）を試みて nil を返す。2回目の signal の扱いは中継にはなく、Q5a の入口が持つ。
  - 標準の `log`、stdin と stdout の持ち主、stderr を包む writer: PR #60 の申し送りは、stderr を `Run` が1回だけ包むことと、stdin と stdout の扱いを Q5a で決めること。決めた形は、PR #60 の後にオーケストレーターが 2026-12-07 に決めた §14.2 の「Q5a の前に決めたこと」と、§3.3、§9.3。PR #60 の本文は、標準の `log` について、hub の役が keep-alive の接続に余分なバイトを書き、stderr に固定の行だけが出て、そのバイトが出ないことを見るテストを Q5a に足すことを提案している（提案で、決まりではない）。

**Q5b（`m2-relay-respawn`）**
- 触るファイル: `internal/relay/relay.go`（§8 の起動し直し、口 (iii)、上限）と、そのテスト、`internal/cli/relay_test.go`。`internal/state` は触らない（`RespawnsWithin`、`RecordRespawn` は Q1 が作る）。`start.go` も触らない（検査は、Q4 が置く差し込み口に入れる。§13.3 の Q4）。実績は、この節の下の「merge 済み」（`start.go` はコメントだけを直した）。
- 依存: Q5a。
- 完了条件: §8、§12.1 の「運転中に hub が終わる」と「起動し直しの上限と口 (iii)」の行。
- 決まり: §8（B2 = K1、上限は K1b: key ごとに 10 分に 3 回。口 (iii)＋(iv)）。起動し直しの前に、lock を持ったまま、口 (iii)（`hub.log` の前の hub の分に、`level=ERROR` の固定の行があるか。行は hub の終了コード 3 でも 4 でも出て、hub が自分で止め始めた後には出ない。§8 の「行が出る場合と、出ない場合」。(A)。実装にそろえた（2026-12-06）。オーケストレーターの許可）を見て、次に上限（`RespawnsWithin`）を見る。最初の起動は数えない。session を持つ relay は起動し直さない（§6.4）。上限の数は `relay.Options` の欄（`RespawnWindow`、`MaxRespawns`）で、テストが変えられる。
- 口 (iii) の範囲、境目、行の見分け方、印の決め方は §8 の「範囲と見分け方」のとおり（(A)。オーケストレーターの判断（2026-12-06））。
- 任せる: `hub.log` の末尾を読む大きさの上限の値（64 KiB 以上。§8）、stderr の文言。→ Q5b の作者が決めた: 64 KiB（`markReadLimit`）と、§8 の「口の中の順番と戻り値」の3つの文。
- **Q3 からの申し送り（PR #60 の本文の「Notes for Q5b」の要点。2026-12-07）:** 「session を持つ relay は起動し直さない」（§8）は `relay.go` に置く。`connect` の `session` を読み、true なら `allowStart` から KindLost で断る。中継は、session を持つときの error の `reason` に、すでに `session_lost` を使っている。`proxy.go` は変えなくてよい。中継は、失った hub ごと（世代ごと）に `connect(ctx, true, …)` を1回呼ぶ。すでに替わった hub で失敗したメッセージは、もう呼ばずに新しい hub に送る。そのため、起動し直しの記録（K1b）が見るのは、失った hub と relay ごとに1回の起動で、失敗した要求ごとではない。例外は D8（§14.2）: 確かめの間か、送り直すメッセージが待ち行列を出る前に session の有無が変わると、いまの有無で `connect(ctx, true, session)` をもう一度呼ぶので、1つの hub について2回になりうる（session が来た場合、2回目は `session=true`。既知の socket の hub を再利用できれば `start` は口を呼ばないので、Q5b が KindLost で断るのは、新しい起動の許可が要るときだけ。§13.3 の Q5a）。比べるのは有無だけで、待ち行列を出てからヘッダを読むまでの間の変化は見ない（§14.2 の D8 の例外）。
- **Q5a からの申し送り（PR #62 の本文の「Notes for Q5b」の要点。2026-12-07）:**
  - 差し替える場所は `internal/relay/relay.go` の `refuseRespawn`。`allowStart(respawn)` に、起動し直しの上限（K1b。`RespawnsWithin`、`RecordRespawn`）と口 (iii) を入れる。→ 済んだ（PR #64。`respawnGate`）。
  - 上限の値（`relay.Options` の `RespawnWindow`、`MaxRespawns`）の渡し方は、`signalGrace` にならえる: `internal/cli` の非公開の変数にし、`relay_test.go` の `relayRole` だけが、`Run` の前に環境変数から設定する（§12.1 の「起動し直しの上限と口 (iii)」の行と同じ形）。→ 済んだ（PR #64。`internal/cli/relay.go` の `respawnWindow`、`maxRespawns`。環境変数の名前は `relay_respawn_test.go` にある）。
  - `TestRelayLostHub` は、いまは終了コード 3 と「does not start it again」を見ている。Q5b で、起動し直しが成功する形に変え、§12.1 の上限と口 (iii) の行を足す。→ 済んだ（PR #64。§12.1 の表の下の「実績」）。
  - `connect` は、いま `session` の引数を使っていない。session を失った場合（`session_lost`）に要るかもしれない。→ Q5b で使った（`newConnect` が、呼び出しごとの session の有無を口に渡す）。
- **merge 済み（PR #64。2026-12-07）。確定した形:**
  - 口は `internal/relay/relay.go` の `respawnGate`。順番、戻り値の Kind、stderr の文、口 (iii) の読み取りの形は §8（「口の中の順番と戻り値」と「範囲と見分け方」の「確定した形」）。`Run` は、負の `RespawnWindow`、`MaxRespawns` を入口で断る（§3.2）。分かっている限りは §8 と §16。
  - 実績の触ったファイル（PR #64）: 割り当ての `internal/relay/relay.go` とそのテスト（`relay_test.go`、`respawn_test.go`（新規））、`internal/cli/relay_test.go`。割り当ての外で触ったもの: `internal/cli/relay.go`（上限の非公開の変数。この節の「Q5a からの申し送り」の形）、`internal/cli/relay_respawn_test.go`（新規。cli のテスト）、`internal/cli/main_test.go`（コメント1つと、偽 upstream の役の `-stop-file`、`-stopped-file`。§12.2）、`internal/relay/doc.go`（運転中に失った hub は §8 の範囲で起動し直す、の説明）、`internal/relay/start.go`（`allowStart` のコメントだけ。§13.3 の Q4）。このうち、PR #64 のコメントがオーケストレーターの許可として明記しているのは、`start.go` のコメントと `doc.go`。`internal/state`、`proxy.go`、`types.go`、`internal/hub` は変えていない。
  - 決まりにない点で、オーケストレーターが決めたこと（2026-12-07）: 口の中の順番（Q5b の前）、口の Kind の分け方（PR #64 のレビューの C1）、記録が1行多くなることを受け入れること（Q5b の前）、host の自動の起動し直しを止める仕組みを足さないこと（Q5b の前）、state dir の中の FIFO を直さずに M3 のレビューの候補にすること（C2）。§14.2 にもまとめた。

**Q6（`m2-readme`）**
- 触るファイル: `README.md`、`docs/manual-test.md`（§16 の M4 の項目）。
- 依存: Q5b の後（実装の後の記述）。§15.3 の行は、host の確認の結果の後。
- 完了条件: §15.2 と §15.3 の全部。冒頭の Status と §12 の M2 の状態は、M2 の実装がすべて merge された後に直す（Q6 を最後に merge する）。
- 決まり: R（§15.1、§15.4）が入れた判断と食い違わない。実装と食い違えば、main のコードに合わせ、食い違いを報告に書く。
- 任せる: 文の細部、`docs/manual-test.md` の項目の番号。
- **merge 済み（PR #67。2026-12-07）。** 触ったファイルは割り当てどおり `README.md` と `docs/manual-test.md`（§16 の「M4 への申し送り」を受けて、§5 に #45〜#52 を足し、§1 の #13、#16 の表の後に、relay が起動した hub で行う注を足した）。冒頭の Status と §12 の M2 の状態も直した（M2 は完了）。§15.2 と §15.3 の行ごとの扱いと、このメモの「変える文」と README が違う行は、§15.2、§15.3 の各行の印に書いた。§15.2 の 413 の行は、条件が確かめられないままなので、一部だけを入れた。README §10 の D4、D6、D14、D21、D26、D56、D62、D63、D64 の末尾に、ユーザーの決定（2026-12-07）で「（実装の後の正確な範囲は §…）」の参照を足した（§14.1 の末尾）。README §10 に新しい番号は足していない（D1〜D75 のまま）。PR #67 の本文が挙げた、このメモとコードの違い（口が state を読み書きできないときの Kind、Q5b の欠け）は、PR #66 の直しで、このメモに入っている。

## 14. ユーザーの決定（2026-12-05）

### 14.1 決定

ユーザーは 2026-12-05 に、オーケストレーターが2本のメモ（このメモと `m2-owner-check.md`）から出した 16 の判断点に、「推奨どおり」と答えた。下の引用は、ユーザーに見せた文面のうち、このメモに関わる部分で、そのまま写した（写しの元はオーケストレーターの記録。一時フォルダにあり残らないので、この節を写しとして残す）。

**決定の範囲は、見せた文面を超えて広げない。** 見せた文面にない細部（予約名の一覧、K1b の記録の形、`--lock-fd` の検査、`start-failed` の書き方など）は、このメモが合意済みの方針の範囲内で決めたもの（(A)）で、決定とは分けて扱う。(A) はレビューを経ている（2026-12-05 の直しで足した細部（§3 の `RespawnWindow`、`RespawnsWithin`、`RecordRespawn`、`respawns` を Q1 が作ること、口 (iii) を上限より先に見る順番など）も、決定の差分のレビューで確かめられた）。例外は、そのレビューの後に足した細部で、印「(A。レビューの後)」を付けた。R（README を直す PR）の置き方は、(A) ではなく、オーケストレーターの決め（§14.2）。ユーザーは、このメモの PR の merge のときに、まとめて確かめる。

もう1本のメモの §10.1（10.1.1〜10.1.4）と同じ並びにした: 14.1.1 見せた文面、14.1.2 判断点ごとの決定、§14.2 オーケストレーターが決めたこと、§14.3 決まっていないこと。

#### 14.1.1 見せた文面（写し）

**冒頭の文（見せた文面）:**

> 「推奨どおり」とお答えいただくと、既存の判断や CI が、次のとおり変わる。D53 の前提と、守りの外の範囲（1段目の B）。D14 の「M2 の前に確かめる」の文面（1段目の A）。終了コード 3 の意味（広げる。2段目の 3）。README の、lock を扱う手順（2段目の 5）。CI の workflow（検査を足す。3段目の 14）。

**1段目の A（このメモの B6。見せた文面）:**

> **確認に左右されない PR を先に進める（推奨）:** port の持ち主の確認、state dir と lock、hub に足す口、hub の起動、を先に進めます。stdio の中継の PR は、確認を待ちます。host が最初に何を送るかに左右されるためです。

添えた但し書き（見せた文面）:

> メモは、state dir の PR を「確認に左右されない」としています。しかし、host が relay に渡す環境変数しだいで、state dir の置き場所の決め方を直すことになるかもしれません。先に進める分にも、小さな手戻りはありえます。

選ばなかった選択肢（見せた文面）: 確認の後に始める（いまの README と D14のまま）。全部を先に進める（確認の結果で、後から直す）。

**2段目（見せた表の「判断点」と「推奨」の文面。このメモに関わる行）:**

| | 判断点 | 決定（見せた「推奨」の文面） | このメモの番号 |
|---|---|---|---|
| 4 | 運転中に hub や upstream が終わったら | D26 は変えない。relay が、次のリクエストで hub を起動し直す。回数の上限は server ごとに数える（10分に3回まで） | B2 の K1、上限は K1b |
| 5 | hub の起動の lock | hub に引き渡して、hub が終わるまで持たせる | B1 の L1 |
| 6 | hub の起動が失敗したとき、待っていたほかのセッション | 全部が失敗で終わる（承認は最大1回。まれに2回） | B7 の F1 |

4 について、ユーザーに見せた限定（そのまま）:

> 上限は、すべての場合には効きません。数分より長い間隔で落ち続ける upstream は、止めません。落ちるたびに承認が出ます。host が、終わった server を自動で起動し直すなら、そのたびに承認が1回足されます。host がそうするかは、MCP host の確認待ちの項目です。窓の長さと回数は目安です。M4 で、本物の upstream の落ち方を見て直します。server ごとに数える案の細かい決まりは、レビュー役の最後の確認の後に足されたものです。

- （注: ここでの server の意味は、§14.2 のオーケストレーターの注）

**3段目（見せた表の文面。このメモに関わる行）:**

| | 判断点 | 決定（見せた「推奨」の文面） | このメモの番号 |
|---|---|---|---|
| 10 | server の名前がサブコマンドの名前と同じだったら | サブコマンドの名前を、予約名にする | B3 の N1 |
| 11 | upstream が、使っていない接続を閉じた瞬間に重なった 502 | M2 では送り直さない。M4 で、実際に起きるかを見る | B4 の P1 |
| 12 | hub が入口で断る応答に `Connection: close` を付けるか | 本文のあるリクエストにだけ付ける。急がない。付けなくても、relay には実害がない | B8 の H1（入れる） |
| 13 | CI に macOS のランナーを足すか | 足さない。課金が増えるため | B5（足さない） |

#### 14.1.2 判断点ごとの決定

M1 のメモ §10.1 の形。選ばなかった選択肢の中身と理由は §14.4。

| # | 決定 | 選ばなかった選択肢 | 理由と、引き換え | このメモの箇所 |
|---|---|---|---|---|
| B6 | **I2**: 確認に左右されない PR（W0、Q1、Q2、Q4）を先に進める。stdio の中継の PR（Q3）は host の確認を待つ。Q3 に依る Q5a、Q5b と、README の host ごとの行も、確認の後になる。D14 の「M2 の前に確かめる」の文面が変わる | I1、I3 | プロセスと OS の扱い（lock、spawn、state dir）は、確認を待たずに進められる。D14 が守りたいこと（プロトコルの扱いを、host の挙動を見てから決める）は、Q3 を待つことで守る。引き換え（添えた但し書き）: Q1 の state dir の置き場所の決め方は、host が relay に渡す環境（C6）しだいで直すことがありうる | §4.3、§13、§15 |
| B2 | **K1、上限は K1b**: D26 は変えない（hub は upstream を起動し直さずに終わる）。relay は、次の要求で hub がいなければ起動し直す。運転中の起動し直しは、key ごとに数えて 10 分に 3 回まで | K1a、K2、K3 | idle の終了（M3）の後は、どの形でも hub を起動し直すしかなく、その形が K1。上限が効く場合（約 3.3 分より短い間隔で落ちる）、承認の回数は開いているセッションの数に比例しない。引き換え（見せた限定）: 約 3.3 分より長い間隔で落ち続ける upstream は止めない（落ちるたびに承認）。host が自動で起動し直すなら（C8）、そのたびに承認が1回足される。窓と回数は目安で、M4 で直す | §8、§3.2、§12.1、§13 の Q5b |
| B1 | **L1**: hub の起動の lock を hub に引き渡し、hub が終わるまで持たせる。README の、lock を扱う手順（§4.3、§6.2）が変わる | L2 | host が relay を起動の途中で打ち切っても、hub が二重に起動されない（承認が二重に出ない）。lock が「この key の hub が生きている」の印になる。引き換え: hub に `--lock-fd` が増え、close-on-exec を忘れると、hub が死んでも lock が残る（テストで防ぐ） | §3.4、§5.1、§5.6、§13 の Q2、Q4 |
| B7 | **F1**: hub の起動が失敗したら、同じ hub を待っていたほかの relay も、全部が失敗で終わる（承認は最大 1 回。hub を起動した relay が先に死んだ場合は 2 回） | F2、F3 | 起動の失敗の多くは利用者の操作が要るもの（承認を断った、config の誤り、image がない、`op` がない）で、繰り返しても同じになる。fail-loud（README §15）。引き換え: 一時的な失敗でも、待っていた全部のセッションが失敗し、利用者が host で server を起動し直す | §5.7、§5.8、§13 の Q4 |
| B3 | **N1**: サブコマンドの名前を予約名にする（server 名にできない）。CLI の形（README §8）は変えない | N2、N3 | host の設定が短いまま。予約名の一覧（将来の候補を含む）は (A)（§3.5） | §3.1、§3.5、§13 の Q1、Q5a |
| B4 | **P1**: upstream が idle の接続を閉じた瞬間に重なった 502 は、M2 では送り直さない（relay は error を返す）。M4 で、実際に起きるかを見る | P2、P3（P4 は、もとから採れない案） | 起きる頻度が分からないまま、D51 の細部を変えない | §7.1、§7.5、§16 |
| B8 | **H1（入れる）**: hub が入口で断る応答に、本文のある要求にだけ `Connection: close` を付ける。急がない | H2 | 413 の close と一貫し、本文の途中で止まったクライアントにも印つきの応答が届く（fail-loud）。relay には、どちらでも実害がない（§6.3）。入れる PR は Q2（オーケストレーターの決め。§14.2） | §6.3、§13 の Q2 |
| B5 | **足さない**: CI に macOS のランナーを足さない（課金が増えるため） | 足す | macOS は、各 PR の `scripts/test-darwin.sh`（プロセスを扱う PR は `--race` も）で確かめる。もう1本の判断点 8（darwin の vet と lint を Linux の CI に足す）は別の決定で、足す（下の表） | §12.5 |

**もう1本のメモの決定のうち、このメモに関わるもの**（決定の中身はもう1本の §10.1。決定の欄は見せた文面）:

| もう1本の判断点 | 決定（見せた文面） | このメモへの影響 |
|---|---|---|
| 7（1段目の B） | 独立した session で起動する（(e)） | upstream の子が自分の session に入る。持ち主の確認のために「relay が hub を session leader として起動する」ことは要らなくなった。relay が hub を `Setsid` で起動するのは切り離しのため（README §6.2）で、そのまま残る。前提にする形に伴うものは、採らなかった案（§14.4）。§5.3、§11.1、§11.3 |
| 1（2段目の 7） | 止まるだけ（(a)） | 起動のときの確認の失敗で、hub は終わる（終了コード 2）。hub の中で起動し直さない。`hub.StartBudget` に足すのは `upstream.OwnerCheckBudget` だけ（§3.4、§5.5） |
| 2（2段目の 2） | 以後の転送を断り、upstream を止め、hub も止まる（(a)） | 運転中の確認の失敗の後、relay は K1 の起動し直しの経路に入り、上限（K1b）と口 (iii)（§14.2）がそれを止める（§7.1、§8） |
| 3（2段目の 3） | 3 の意味を広げる（(a)） | relay の動きは変わらない（relay は、自分が起動していない hub の終了コードを知らない） |
| 8（3段目の 14） | 足す（CI の workflow の変更）（(a)） | darwin の `go vet` と lint を、Linux の CI と `check` に足す。入れるのは、もう1本の O0（もう1本の §9。CI の workflow の変更）。このメモの PR は CI を変えない |

- **後のユーザーの決定（2026-12-07。Q6 = PR #67 の中で。上の 2026-12-05 の決定とは別で、その範囲を広げない。出どころは PR #67 の本文）:** README §10 のうち、実装より強いこと（承認の回数、共有の単位、「中身を解釈しない」など）を書いた判断の行（D4、D6、D14、D21、D26、D56、D62、D63、D64）は、この決定によって行の文を変えず、それぞれの行の末尾に「（実装の後の正確な範囲は §…）」の参照を1つ足した（D4 は §3.2 と §6.1、D6 は §6.2 と §6.3、D14 と D21 は D69 と §15、D26、D56、D64 は §6.3、D62 は §6.1 と §6.2、D63 は §6.2。README の §番号）。判断の中身と番号は変えていない。ただし Q6 は、この決定とは別に、D14 の末尾（7 日の件）、D62 の理由（「変える前の README §4.3、§6.2」）、D64 の末尾（PR #64 と §6.3 への参照）の文を直している（PR #67 の本文の「Sentences changed in README §10 and §11」）。

### 14.2 オーケストレーターが決めたこと（合意済みの方針の範囲内）

- **「起動し直しても同じになる」を hub から relay に伝える口（B2 の中。§8）:** (iii)（`hub.log` の固定の行）と (iv)（K1b）の併用。もう1本の §6.3 の 4 の、level（`ERROR`）と固定の文（`the upstream was stopped because its port could not be verified`）が、2本の間の契約になる（§11.2 の 9）。2026-12-05 にユーザーに伝えてある。
- **B8 を入れる PR は Q2**（もう1本の O2 には入れない）。ユーザーに伝えてある。
- **「server ごと」の注（オーケストレーターの注。§14.1.1 が指す）:** ユーザーに見せた「回数の上限は server ごとに数える」の server は、hub の単位（key = repo root、server 名、config の内容。§4.2）のこと。数えるのは key ごと（§8 の K1b）。key は、見せた「server ごと」を、メモの言葉で正確に言ったもので、決定を広げない。2026-12-05 にユーザーに伝えてある。

**2026-12-05、決定の差分のレビューの後に決めたこと**（2本のメモに同じ内容で入れた取り決め。第2版。文は2本で逐語には一致しない。ユーザーの決定でも、メモの (A) でもない。ユーザーには、メモの PR の merge の確認のときに伝える）:

- **W0 は O0 → O1 → O2 の3本**（もう1本の §9）。2本のメモで、「O0 → O1 → O2」の書き方にそろえる。
- **R（`m2-readme-decisions`）を置く。** オーケストレーターが、2本のメモの merge の後に、実装の第1波（O0、O1、Q1）と並行して出す。README だけを変える。**R の範囲は、決定の記録の全部で、2本のメモの分を1本の PR で入れる:**
  - README §10 に足す設計の判断（このメモの §15.4 と、もう1本の §10.4 の D-OC1〜D-OC7）。
  - 既存の判断への手当て（D53 に、前提と守りの外の範囲を置き換える判断への参照を足す。D53 の文面は変えない。D14 の「M2 の前に確かめる」の文面。D16 の「macOS のランナーを足すかは M2 で検討する」の文面）。
  - 計画と未決の文（§12 の M2 の「着手の前に」の文（host の確認と、持ち主の確認の前提の文の両方）、§12 の M2 の「ランナーを足すかを検討する」の行、§11 の 6 と 10）。**§11 の 10（macOS のランナー）は閉じない:** M2 では足さず、M5 の前にもう一度考える項目として残す（下の B5 の扱い）。ランナーに触れる文案（D-OC7 を含む）は、ランナーの話が閉じたように読めない形にする。
  - このメモの §15.1 が「すぐ入れられるもの」に挙げた、そのほかの行。
  - **lock を扱う手順:** R は、README の lock を扱う手順の節（§4.3、§6.2）の本文を書き換えない。各節に「M2 で変わる（lock を hub に引き渡す判断への参照）」の1行を添える（§15.1）。本文の書き換えは、実装の後の Q6（§15.2）。→ Q6（PR #67。2026-12-07）が書き換え、添えた1行を外した。
- **D の番号は、R が全部振る。** 実装の PR（O0、O1、O2、Q1〜Q6）は、README §10 に新しい判断を足さない。実装の中で判断を変えたくなったら、実装の前に報告する。
- **実装した振る舞いの記述は、その実装の PR が入れる。** O0 は README §14.2、O2 はもう1本が O2 に割り当てた記述と `docs/manual-test.md`、このメモの側は Q6（§15.2、§15.3）。R が入れた判断と食い違わないこと。→ このメモの側は、Q6（PR #67。2026-12-07）が入れた。README §10 に新しい番号は足していない（D1〜D75 のまま）。
- **R は、ユーザーの merge の確認が要る**（既存の判断や手順を変える判断を README に入れるため: D53 の前提と守りの外の範囲（参照で置き換える）、D14 の文面、終了コード 3 の意味、lock を hub に引き渡す判断（README の lock を扱う手順が、M2 で変わる））。PR の本文でそのことを明示する。
**このメモだけの補足**（上の共通の取り決めの外。オーケストレーターの扱いと読み。2026-12-05。ユーザーの決定でも、メモの (A) でもない）:

- **B5（macOS のランナー）の時期の範囲:** ユーザーの決定は、見せた文面のまま「足さない。課金が増えるため」（§14.1.1、§14.1.2）。決定の前の推奨の文面にあった範囲（M2 では。M5（配布）の前に、もう一度考える）は、ユーザーに見せていない。オーケストレーターの扱い（2026-12-05）: この答えで README §11-10 を閉じない。M2 では足さず、M5 の前にもう一度考える項目として残す（§15.1）。メモの PR の merge の確認のときに、ユーザーに伝える。
- **Q3 を始める条件（オーケストレーターの読み。レビュー役の意見と同じ。決定（B6 = I2）の一部ではない）:** Q3 は、手順書の最小限の回で C1 と C2 の結果が出れば、始めてよい。場合 4（§10.3）なら、Q3 の前にユーザーの判断を待つ。C7 が変えうるのは §6.7 の待ちの定数で、後から直せる（§13.3 の Q3）。メモの PR の merge の確認のときに、ユーザーに伝える。

**Q3 の実装の前に、オーケストレーターが決めたこと（2026-12-06）**（合意済みの方針の範囲内。ユーザーの決定でも、メモの (A) でもない。下の「Q3 の前の決め 1〜3」は、このメモの印 (A)、(C) や、ユーザーの決定 B1〜B8 とは別の呼び名）:

- **Q3 の前の決め 1（中継と `Run` の間の口）:** 中継と `Run` の間は、非公開の口 `connect func(ctx context.Context, respawn, session bool) (string, error)` でつなぐ。中継は session の有無を渡すだけで、自分では打ち切らない（Q5b の範囲。§8）。`connect` が失敗したとき、relay が作る error の `data.reason` は、session があれば `session_lost`、なければ `hub_unavailable`（§7.4、§13.3 の Q3）。ほかの失敗の `reason` は §7.4 の表のまま。
- **Q3 の前の決め 2（batch）:** `server/discover` を含む batch は、hub に送らず、batch の中の要求の各 `id` に `-32600` を返す（§6.1、§10.2）。
- **Q3 の前の決め 3（`id` のない `server/discover`）:** hub に送らずに捨て、stderr にも出さない（§6.1、§10.2）。
- ~~Q3 の PR は、この節を書いた時点では、まだ出ていない。口の名前や形は Q3 の PR で変わりうるので、**Q3 の PR の本文が正**。~~ Q3 は PR #60 で main に入った（2026-12-07）。口は決め 1 の形のまま（`internal/relay/proxy.go` の `connectFunc`。形は §13.3 の Q3、呼ばれ方は §13.3 の Q5a）。決め 2、3 も、そのとおりに入った。
- **C6 の結果の扱い（2026-12-06。同じく、オーケストレーターの判断）:** state dir の決め方は変えない。利用者が `XDG_STATE_HOME` を自分で設定した場合の注意を README に書く（Q6。§10.4、§15.3、§16）。理由: `HOME` と `TMPDIR` は4つの host でターミナルと同じで、host ごとに state dir がずれるのは、利用者が `XDG_STATE_HOME` を自分で設定した場合だけ。→ **書いた（2026-12-07。Q6 = PR #67。README §6.1 の「注意（host が渡す環境）」と、§5.1 の「host ごとの注意」の「環境」）。**

**Q3 の実装（PR #60）の中で、オーケストレーターが決めたこと（2026-12-07）**（合意済みの方針の範囲内。ユーザーの決定でも、メモの (A) でもない。D8、P7 は、PR #60 の Codex のレビューの指摘の番号。根拠の全文と、確かめたテストは PR #60 の本文）:

- **D8（hub を確かめ直す `connect` と session の状態）:** 同じ hub で失敗したメッセージの間で `connect`（`respawn=true`）の確かめを共有するのは、session の有無（session id を持っているか）が、その確かめを頼んだときと同じ間だけ。変わっていたら（確かめの間に session が来た、または無くなった）、送り直しの前に、いまの有無で `connect` をもう一度呼ぶ。比べるのは、確かめの結果が来たとき、ほかのメッセージが失敗したとき、送り直すメッセージが待ち行列から出るときの3つの時点で、比べるのは有無だけ（id の値は比べない）。例外: 送り直すメッセージが待ち行列を出てから、その POST のヘッダを読むまでの間に `initialize` の答えが記録されると、そのメッセージは、session なしで頼んだ確かめの後に、新しい session を付けて出る（PR #60 の本文の「Known limits」の「A resend while `initialize` is answered」。実際の host は、`initialize` の答えの前にほかの要求を送らない）。そのため、1つの hub について `connect` が2回呼ばれうる（session が来た場合、2回目は `session=true`。§13.3 の Q5b）。理由: 決め 1 は「送り直しの前に、いまの session の状態で聞く」。失敗したメッセージごとに呼ぶ形（案 (a)）は、同じ hub の失敗を要求の数だけ起動し直しに数え、Q5b の数え方（K1b）を崩す。
- **P7（`initialize` の答えの、header に使えない値）:** `initialize` の 2xx の答えの `Mcp-Session-Id`（空の値を含む）か、文字列の `result.protocolVersion`（空を含む）が header に使えない値（目に見える ASCII でない）のとき: その答えは stdout に書かず、`initialize` の要求に §7.4 の `response_incomplete` を返し、stderr に固定の1行（値は書かない）を出し、session も版も記録しない。**relay は動き続ける。** 前に検討した「KindLost で終わる」は取り下げた（§7.4 に合う `reason` がないため。新しい `reason` も新しい終わり方も要らず、host には error が見えるので黙って落とすことにもならない。`session_lost` は、持っていた session を失ったときの意味）。決めるのは答えを書く前で、session id は版と一緒に、答えが stdout に出る直前に記録する（§6.4 の順番）。答えが batch の要素なら、その要素から版を読む。空の値の `Mcp-Session-Id` を「使えない値」に数えるのは、空の版と同じ扱いの、実装者の読み。header に使える session id は、答えが版のせいで断られても控え、stdin の終わりと signal の後始末で、中継が session を持っていなければ、最後に控えた id を、それを出した hub に `DELETE` で送る（記録済みの版がなければ版ヘッダなし。stdout が壊れたときと error で終わるときは送らない。§6.7。main のコードの形）。
- **標準の `log`（D1）:** Q3 では、プロセス全体の logger を変えない（`http.Transport` には、その logger を替える欄がない）。relay の入口（Q5a）で、固定の1行だけを出す writer に向ける（§3.3、§9.3 にすでにあるとおり。食い違いはない）。
- **Codex のレビュー:** 3回で終えた。9件を、分かっている限り（known limits）として受け入れた（中身は PR #60 の本文の「Known limits」。3回分の指摘とオーケストレーターの扱いは、PR #60 の1件のコメントにまとまっている）。そのうち2件を M3 のレビューで見直すことは、下の「PR #60 の本文の外で決めたこと」。

**PR #60 の本文の外で、オーケストレーターが決めたこと（2026-12-07）**（合意済みの方針の範囲内。PR #60 の本文にはない）:

- 上の9件のうち2件を、M3 のレビューで見直す（§16 の「M3 への申し送り」）。PR #60 のコメントの、3回目のレビューの扱いで M3 の候補とし、このメモで M3 に割り当てた。
- 下の「Q5a の前に決めたこと」の 1〜3（PR #60 の後）。

**PR #60 の本文から来たのは、申し送りまで**（「Notes for Q5a」と「Notes for Q5b」。§13.3 の Q5a、Q5b）: `allowStart` の使い方（`respawn=true` を KindLost で断る口にする。session を持つときは Q5b で断る）、`Run` が stderr を1回だけ包むこと、stdin と stdout の扱いは Q5a で決めること。

**Q5a の前に、オーケストレーターが決めたこと（2026-12-07。PR #60 の後）**（同じく、合意済みの方針の範囲内。~~Q5a の実装の PR で形が変わりうるので、**Q5a の PR の本文が正**~~ Q5a は PR #62 で main に入った（2026-12-07）。確定した形は下の各項目の後ろと、§3.3、§9.1、§9.3、§13.3 の Q5a）:

1. Q5a の間は、差し込み口（`start.go` の `allowStart`）で、`respawn=true` の起動を KindLost で断る（運転中に hub を失ったら起動し直さずに終わる。ただし、既知の socket に使える hub があれば（ほかの relay が起動し直した hub など）、口を呼ばずにそれを使う。§13.3 の Q5a）。PR #60 の申し送りの使い方を、Q5a の決まりとして採った。確定した形: `internal/relay/relay.go` の `refuseRespawn`。Q5b（PR #64。2026-12-07）で、`respawnGate` に替わった（下の「Q5b の前と、Q5b の実装（PR #64）の中で、オーケストレーターが決めたこと」、§8）。
2. `Run` が `Options.Stderr` を1回だけ lock つきの writer で包み、起動（starter）と中継に同じものを渡す。PR #60 の申し送りを、そのまま採った。確定した形: そのとおり。そのうえ、入口が stderr を1回だけ包み、標準の `log` の writer、cli の診断、`relay.Options.Stderr` が同じものを使う（オーケストレーターが 2026-12-07 に、PR #62 のレビューの I7 で決めた。`relay.Run` の中の包みも残る。§9.3）。
3. PR #60 が Q5a に残した stdin と stdout の扱いを、次の形に決めた。`os.Stdin` と `os.Stdout` は閉じない。`relay.Run` が戻ったら、入口が終了コードを返し、プロセスの終了に任せる。1回目の signal の後は、入口が上限（§9.1 の「全体で約 1 秒」に合う定数）を持ち、`Run` が戻らなくても終了コード 0 で戻る。2回目の signal では、すぐに戻る（§9.1）。確定した形: そのとおり。上限の定数は `defaultSignalGrace`（1.5 秒）。signal の後に届いた結果の終了コードは、オーケストレーターが 2026-12-07 に、PR #62 のレビューの I1、I3 で決めた（§9.1、§9.2）。

**Q5b の前と、Q5b の実装（PR #64）の中で、オーケストレーターが決めたこと（2026-12-07）**（合意済みの方針の範囲内。ユーザーの決定でも、メモの (A) でもない。中身は本文の節にあり、ここは一覧）:

- **Q5b の前:** (1) 口の中の順番（最初の起動は何も見ない → session → 口 (iii) → 上限 → 記録して「よい」。断るときは記録を書かない。§8 の「口の中の順番と戻り値」）。(2) 口が「よい」と答えた後に起動が起きず、記録が1行多くなることを受け入れる（上限を緩めない向き。§8 の「分かっている限り」）。(3) host の自動の起動し直しは最初の起動で、数えない（relay の側では、host が新しく起動した relay の最初の起動を数えない。§10.4 の例は、手で止めた回の Cursor（IDE）の 300 秒後の起動し直しと、tool の一覧を取るための起動を含む Codex の短い起動。§8 の「分かっている限り」）。Q5b で、止める仕組みを足さない（§8 の「上限が効かない場合」の (2) のとおり）。
- **PR #64 のレビュー（Codex の1回目）の扱い:** C1 は、コードを変えない: 口が断ると決めたとき（session、印、上限）は KindLost、決めるために要る state を読めない、書けないときは KindPrecondition（§5.5、§5.7、§8、§9.2、§13.3 の Q4）。`start.go` の `allowStart` のコメントだけを、PR #64 で直してよいとした。C2（state dir の中のファイルが FIFO のとき）は、PR #64 では直さず、M3 のレビューの候補にする（§8 の「分かっている限り」、§16）。
- **Q5b の作者の問いへの答え（PR #64 のコメント）:** `hub.log` がなければ印はない、でよい（§8 の「範囲と見分け方」の「確定した形」）。記録のファイルの名前 `respawns` を relay の側にも持つのは、よい（`state` にパスを返す関数を足すのは、後の PR の候補）。`internal/relay/doc.go` の古い記述は、PR #64 で直してよい。

### 14.3 決まっていないこと

- ~~**MCP host の確認（C1〜C8。§0.8、§10）。** ユーザー本人が、これから行う。結果が出るまで (C) のまま。Q3 は C1 と C2 の結果を待つ（場合 4 なら、さらにユーザーの判断を待つ。§14.2 の補足、§13.3 の Q3）。README の host ごとの行（§15.3）は、その行の項目の結果を待つ。~~ 最小限の回と続きの回は、2026-12-06 にユーザーが行った（手順書 §6）。C1、C2 は埋まり、場合 2（§10.3。code は `-32601`、ヘッダは作らない）。Q3 を始める条件（§14.2 の補足）はそろった。残り: C3、C7 の `--linger`、C8 の自分で終わる回（どれもフラグの回）と、全部の回。ほかに、手で止める回の残り（Codex の SIGKILL と、止まった server を tool の呼び出しで起動し直すか、Cursor（IDE）の起動し直しの繰り返し、cursor-agent を手で止める回（任意））も未測定（手順書 §9）。README の host ごとの行（§15.3）は Q6 が書く（材料は §15.3 に置いた）（(A)。結果を反映（2026-12-06）。オーケストレーターの許可）。→ **書いた（2026-12-07。Q6 = PR #67。主な入った先は README §5.1 の「host ごとの注意」。Cursor の `type` はその見出しより前の §5.1 の設定の例と注、C4 の結果は §10 の D14、C6 は §6.1 の注意にもある。項目ごとの入った先は §15.3 の各行の印）。** 上の「残り」の回は、まだ行っていない。README は、残りのうちの一部（Claude Code と Cursor の起動の打ち切り、Cursor の起動し直しの繰り返し、Codex の起動し直しの条件と SIGKILL、relay が自分で終わる回）を、§5.1 で1つずつ「まだ測っていない」「まだ確かめていない」と書き、§12 の M2 で、フラグの回と全部の回をまとめて、まだ行っていないと書いた（C7 の `--linger` と、cursor-agent を手で止める回は、1つずつは挙げていない）。
- ~~README の「docker 方式を勧める」文の見直し（もう1本のメモの §10.1 の後の段落）。O2 を出すときにオーケストレーターが聞く。このメモは扱わない。~~ 決まった: 2026-12-06 のユーザーの決定で、中立の文に置き換えた（README の D74。もう1本の §10.1.4）。このメモは扱わない（(A)。実装にそろえた（2026-12-06）。オーケストレーターの許可）。

### 14.4 採らなかった案

| 案 | 判断点 | 中身 | 採らなかった理由 |
|---|---|---|---|
| I1 | B6 | 実装は host の確認の後に始める（いまの README と D14 のまま） | 確認が済むまで、確認に左右されず、いちばん時間のかかる部分（lock、spawn、state dir）も止まる |
| I3 | B6 | 全部を先に進め、確認の結果で直す（手戻りは、§10.3 の場合 1〜3 なら Q3 の定数1か所とテストの期待値。場合 4 なら Q7 が増える） | D14 が守りたいこと（プロトコルの扱いを、host の挙動を見てから決める）は、Q3 を待つことで守れる。確認がさらに遅れたときに I3 に切り替えるかは、改めてユーザーに聞く |
| L2 | B1 | README のとおり、relay が lock を取り、hub が ready になったら放す | relay が起動の途中で終わる（host の起動の待ちの打ち切り。Codex の既定は 10 秒（C3））と lock が空き、次の relay が2つ目の hub を起動しうる（承認が二重。先に listen したほうが勝ち、負けたほうは secret を解決した後で `ErrSocketExists` で終わる）。lock が取れても hub が起動中でありうるので「取れたら stale」が成り立たず、M3 の `stop` と `ps` は lock で生きているかを見られない |
| F2 | B7 | 待っていた relay のうち1つだけが、1回だけ起動し直す（`start-failed` に「起動し直し済み」の印を付ける）。その起動も失敗したら全部が終わる | 承認が最大 2 回（抜けの場面では、さらに 1 回多くなりうる）。記録の形と待ち方が1段増える。起動の失敗の多くは、繰り返しても同じになる |
| F3 | B7 | 待っていた relay が、それぞれ hub の起動を試す（記録を作らない） | 承認が最大 N 回（待っていたセッションの数） |
| K1a | B2 | 上限を relay ごとに数える（この relay がつないでいた hub が、つないでから 60 秒以内にいなくなったら起動し直さない。1つの relay が自分で起動し直すのは 10 回まで） | 上限が効く場合でも、承認が開いているセッションの数 N に比例する（約 10N 回）。60 秒より長く生きてから落ちる upstream は、各 relay の 10 回まで止めない。ほかの relay が起動し直した hub に気づかずにつながった relay は、60 秒の起点が古いまま残る。host が自動で起動し直すと（C8）、新しい relay は 0 回から数え直す |
| K2 | B2 | hub が secret を持ったまま upstream を起動し直す（回数を限って） | D26 の「採らなかった案」を採ることになる（D26 の変更）。hub に、落ち続ける upstream の扱い（回数、間隔）と、起動し直しの間の要求の扱いを足すことになる。idle の終了（M3）の後はどちらにしても承認が出るので、K1 の relay の動きは要る。K1 に後から足せる |
| K3 | B2 | hub がいなくなったら relay も終わる | idle timeout（M3。既定 30 分）のたびに、開いているセッションの server が落ちる。利用者の手間が、host の自動の起動し直し（C8）しだいになる。なお、Q5a の merge から Q5b の merge までの main は、この動きになる（§13.3 の Q5a） |
| 口 (i) を単独で | B2 の中 | `upstream_not_verified` を受けた relay が、その key の hub を起動し直さずに終わる | 届くのは、latch から `Done` までの間に要求を送った relay だけで、ほかのセッションの relay は起動し直す。一時的な失敗でも止まる |
| 口 (ii) | B2 の中 | hub が理由を state dir のファイル（`last-exit` など）に残す | 全部の relay に届くが、hub に state dir のパスを渡す引数が要り（socket は §4.4 の代わりの置き場所で state dir の外に出うるので、socket のパスからは分からない）、hub が relay の取り決めを1つ知る。(iii) より重い |
| N2 | B3 | relay を明示のサブコマンドにする（`mcp-repo-relay run github`） | host の設定（README §5.1）の `args` が変わり、移行（README §13）の手順も変わる |
| N3 | B3 | N1 に、`--` の後ろを必ず server 名として読む逃げ道を足す（`mcp-repo-relay -- stop`） | N1 で足りる（予約名は少なく、利用者が付ける名前（`github`、`slack`）とぶつかりにくい） |
| P2 | B4 | hub の転送で `GetBody` を設定する（transport が、1バイトも書けなかった POST だけを送り直す） | D51 の細部（「`GetBody` は設定しない」）の変更。起きる頻度が分からないまま変えない |
| P3 | B4 | hub の `idleConnTimeout`（90 秒）を短くする | upstream の idle timeout が分からないので、値を決められない |
| P4 | B4 | relay が 502 をいつも送り直す | `tools/call` が二重に実行されうるので採れない |
| H2 | B8 | 入れない（いまのまま。M1 のメモの「応答そのものが届かない」の文に、条件（止まったクライアントだけ）を足すだけ） | 本文の途中で止まったクライアントに、印つきの応答が届かないまま残る。413 の close と一貫しない |
| hub が session leader であることを前提にする形に伴うもの | もう1本の判断点 7（(a)〜(c)） | relay が `--allow-shared-session` を付けない決まり（もう1本の前の要求 1）。hub が ready の行に `session_leader` を出し、relay の完了条件のテスト（§12.1 の並列の N 個）が `hub.log` でそれを確かめること（前の要求 6）。もう1本の `RunOptions.AllowSharedSession`、hub の `getsid` の確認 | もう1本の判断点 7 が (e) に決まり、確認は hub の起動のされ方に依らなくなったので、要らない（もう1本の §10.3 の 1、6 は「要求なし」。もう1本の §10.5.7） |
| macOS のランナーを足す | B5 | CI に macOS のランナーを足し、macOS だけで起きる失敗（flock、setsid、socket のパスの長さ、`TMPDIR`）を PR ごとに見る | 課金が増える（見せた文面の理由）。CI の workflow の変更になる |

### 14.5 経緯

- 判断点は、2本のメモを合わせて3段（1段目: 進め方と前提（B6、もう1本の判断点 7）、2段目: 設計の中心（B2、B1、B7 と、もう1本の判断点 1〜6）、3段目: 小さいもの（B3、B4、B8、B5 と、もう1本の判断点 8））に分けて見せた（PR #37 の2回目のレビューの案を整えた順）。16 の判断点に、まとめて「推奨どおり」の答えを得た。
- 前の版の「片方の答えで消えるもの」は、答えで次のようになった。もう1本の判断点 2 が (a) なので、判断点 3 と、B2 の中の口が要る（口は §14.2）。判断点 4 が (a) なので、判断点 8 に意味がある（足す）。判断点 7 が (e) なので、このメモの側では `session_leader` の確かめが消えた（問いは増えも減りもしなかった）。B1 が L1 なので、`--lock-fd`（§3.4）が残る。B6 が I2 なので、§13.2 の波は I2 の形になった。

## 15. README に入れる変更（決定済み。README を直す PR で入れる）

README は、この PR では変えない。入れる PR は、時期で3つに分ける（§13.1、§14.2）。

- **§15.1 と §15.4 すぐ入れられるもの:** R（オーケストレーターが出す。2本のメモの merge の後、実装の第1波と並行。§14.2 の取り決め）。§12 の M2 の計画の文などと（§15.1）、README §10 に足す設計の判断（§15.4）。**R の範囲は、もう1本のメモの決定の記録の分（もう1本の §10.4 の D-OC1〜D-OC7、D53 の末尾の参照、§12 の M2 の持ち主の確認の前提の文、§11-10 の文）も含む**（2本の分を1本の PR で入れる。D の番号は R が全部振る）。
- **§15.2 実装の後に入れるもの:** Q6（Q5b の後）。relay の振る舞いの記述（§4、§5.2、§6、§8、§12 の M3、§14.1）と、Status。→ **Q6 は merge 済み（PR #67。2026-12-07）。** 行ごとの扱いは、§15.2 の各行の印（413 の行は一部だけ）。
- **§15.3 host の確認の後に入れるもの:** Q6（確認が遅れたら、後の小さな PR）。host ごとの行（Q6 が書く）。D14 の結果は、host の確認の結果を書いた PR（2026-12-06）で README に入れた。→ host ごとの行も Q6（PR #67。2026-12-07）で入った（後の小さな PR には分けなかった）。行ごとの扱いは、§15.3 の各行の印。

持ち主の確認の前提の文（README §12 の M2 と D53 の「relay が hub を session leader として起動する」）の文案は、もう1本のメモの §10.4（D-OC4）が出す（判断点 7 = (e)）。入れるのは R。このメモの側から添えるのは、「relay は、切り離しのために hub を `setsid` で起動する（M2）が、持ち主の確認の前提ではない」の1文だけ。

### 15.1 すぐ入れられるもの（R）

| 節 | いまの文（要約） | 変える文 |
|---|---|---|
| §12 の M2「着手の前に」の1行目 | 各 host の版をローカルで確かめ、ヘッダを作るかを決める（着手の前に） | 「設計メモは host の確認の前に書いた（2026-12-04 のユーザーの決定）。確認の結果に依る箇所（`server/discover` に返す code、ヘッダを作るか、host の起動の待ち）は、設計メモで (C) として空け、確認の後に埋める。確認はユーザー本人が `docs/host-protocol-probe.md` で行う。**確認に左右されない PR（持ち主の確認、state dir と lock、hub に足す口、hub の起動。設計メモ §13.1）は、確認の前に進める。`server/discover` を扱う PR（stdio の中継）と、それに依る PR、README §5.1 の host ごとの行は、確認の後**（2026-12-05 のユーザーの決定）。state dir の置き場所の決め方は、host が relay に渡す環境しだいで直すことがありうる」 |
| §10 の D14 | 「各 MCP host が stdio で実際に使うバージョンを **M2 の前に**確かめ」 | 「M2 の前に」を「`server/discover` を扱う PR（stdio の中継）の前に」に改める（B6 = I2。ユーザーに見せた文面の「D14 の『M2 の前に確かめる』の文面が変わる」）。**形は、参照を足す形に決める（(A。レビューの後)。Codex の試しのレビューの 5。D53 と D-OC4、D16、D26 と同じ形）:** D14 の行の文面は変えず、改めた中身は §15.4 の D-before-probe に書き、D14 の行の末尾に「『M2 の前に確かめる』は、D-before-probe で『`server/discover` を扱う PR（stdio の中継）の前に確かめる』に改めた」の参照を足す |
| §10 の D53 | （前提は relay が hub を session leader として起動すること。守りの外は hub の session の中） | D53 の文面は変えず、末尾に、前提と守りの外の範囲を置き換える判断（もう1本の §10.4 の D-OC4）への参照を足す（文案はもう1本の §10.4。「前提と守りの外は D-OC4 で置き換えた」） |
| §12 の M2 の、持ち主の確認の前提の文（2か所） | 「着手の前に」の持ち主の確認の項の「前提は、relay が hub を session leader として起動すること」と、本文の「exec の upstream の listener の持ち主の確認（D53）。…hub を session leader として起動することが前提」 | 2か所とも「前提は…」の文を消し、決まった細部（もう1本のメモと D-OC1〜D-OC7）への参照に置き換える（もう1本の §10.4 の §12 の M2 の行のとおり。持ち主の確認は W0（O0 → O1 → O2）） |
| §10 の D26 | 「M2 で relay の動きを決めるときに見直す」 | 末尾に「見直した（D-relay-respawn）。D26 は変えない」の参照を足す（D26 の文面は変えない） |
| §4.3（起動シーケンスの図）と §6.2（起動と再利用の 1〜4 の手順） | 図の `flock(state/<key>/lock)` … `unlock`、手順の「1. relay が `hub.lock` を排他で取る」…「4. lock を解放する」 | **本文と図は変えない**（書き換えは Q6。§15.2）。§4.3 は図の直後（§4.4 の見出しの前）、§6.2 は手順の 4 の直後に、それぞれ1行を添える（共通の取り決めの第2版。§14.2）: 「M2 で、relay は `hub.lock` の lock を hub に引き渡し、hub が終わるまで持たせる形に変わる（D-relay-lock）。この図（手順）は、その前の形」。→ 本文と図は、Q6（PR #67。2026-12-07）が書き換え、この1行を外した（§15.2 の §4.3 と §6.2 の行） |
| §12 の M2「着手の前に」のほかの行 | （各項目） | 決まったものに「→ 設計メモ `docs/design/m2-relay.md` の §n」を添える（行は消さない）。D26 の行は「決まった（D-relay-respawn）」 |
| §12 の M2（relay が hub の応答を読むときの決まり） | （keep-alive の決まりがない）。idle の接続の 502 は「M2 の設計で決める」 | 「relay は、hub への接続で keep-alive を切らない（`DisableKeepAlives` や `req.Close` を使わない）。切ると、64 MiB 以下の本文でも、hub の 503 と 413 が書き込みのエラーに化けうる」を足す。502 の行は「M2 では送り直さない。M4 で、実際に起きるかを見る（B4 = P1）」に |
| §11 | 6（socket のパス）、10（「CI に macOS のランナーを足すか（M2 で検討する。D16）」） | 6 は「M2 で決めた（D-relay-socket。設計メモ §4.4）」。10 は閉じずに、「M2 では足さない（2026-12-05 のユーザーの決定。課金が増えるため）。macOS での実行は、手元の `scripts/test-darwin.sh` で担保する。M5（配布）の前に、もう一度考える」に改める（時期の範囲はオーケストレーターの扱い。§14.2）。darwin の vet と lint を Linux の CI に足すこと（もう1本の判断点 8 = (a)。O0）は、もう1本の §10.4 の D-OC7 |
| §10 の D16 | 「macOS のランナーを足すかは M2 で検討する」 | D16 の文面は変えず、末尾に「M2 では足さないことにした（§11-10）」の参照を足す（D26 と同じ形） |
| §12 の M2 の本文 | 「CI に macOS のランナーを足すかを検討する（D16）」 | 「CI に macOS のランナーは、M2 では足さない（§11-10）」に改める |

### 15.2 実装の後に入れるもの（Q6）

| 節 | いまの文（要約） | 変える文 |
|---|---|---|
| §4.3 の図 | relay が flock → hub が ready → unlock | 「relay が `hub.lock` を取り、hub に引き渡す（hub が終わるまで持つ）」。図の `unlock` を「relay は自分の fd を閉じる（lock は hub が持ち続ける）」に（B1 = L1）。`server/discover` に relay が答える矢印を足す。R が図の直後に添えた「M2 で変わる」の1行は外す（(A。レビューの後)。§15.1）。**入れた（2026-12-07。Q6 = PR #67。README §4.3）。** 図は、lock を fd 3 で hub に引き渡し、relay は自分の lock の fd を閉じ、`server/discover` に `-32601` を返す形で、config を hub の stdin へ渡す矢印もある。「M2 で変わる」の1行は外した |
| §4.2 の relay | lock を取り、生きている hub があれば再利用、なければ detach して起動 | 「lock が取れなければ hub が生きている（起動中を含む）」を足す（B1 = L1）。config の内容を hub に渡すこと。**入れた（2026-12-07。Q6 = PR #67。README §4.2 の relay）。** 違い: README は「lock が取り合いになったら、ほかの relay か hub が持っている（hub を起動しようとしている relay や、起動の失敗を記録している relay を含む）ので、起動せずに待つ。lock を取ること自体のエラーは終了コード 1」と書いた（取り合いは、hub が生きている印とは限らない）。config は、key の計算に使った内容を hub の stdin で渡す（D68） |
| §6.1 | key は先頭16文字程度。`hub.pid`、`meta.json` | 「先頭 16 桁の16進」。M2 で作るのは `hub.lock`、`hub.log`、`hub.sock`（または `socket-path` の記録）、`start-failed`、`respawns`。`hub.pid` と `meta.json` は M3。socket の代わりの置き場所は `<TMPDIR か /tmp>/mcp-repo-relay-<uid>/<hash>.sock`（`<hash>` は state dir のパスの hash の先頭 16 桁。§4.4、README §10 の D75。(A)。fallback の名前の PR で決めた（2026-12-06）。オーケストレーターの許可）で、選んだパスを state dir に記録する。**入れた（2026-12-07。Q6 = PR #67。README §6.1）。** `hub.sock` と `socket-path` は別の項にし（`socket-path` は代わりの置き場所を使うときだけ）、`hub.pid` と `meta.json` は M2 では作らない、と書いた |
| §6.2 | 1〜4 の手順。stdio は `/dev/null` と log。待つ時間の式。「1Password の承認待ち」 | 手順を §5.5 の形に（lock の引き渡し。B1 = L1）。hub の stdin は config の pipe、stdout と stderr は `hub.log`。待つ時間は既定で docker 140 秒、exec 131 秒（式は `hub.StartBudget`）。起動に失敗したときは、待っていたほかの relay も失敗で終わる（承認は最大 1 回。hub を起動した relay が先に死んだ場合は 2 回。B7 = F1）。R が手順の 4 の直後に添えた「M2 で変わる」の1行は外す（(A。レビューの後)。§15.1）。**入れた（2026-12-07。Q6 = PR #67。README §6.2 の 1〜6）。** 違い: 承認の回数は書かず、「hub の起動の試みは、1回の失敗につき、ふつうは1回で済む」とし、待っていた relay がもう一度起動しうる3つの場合（起動した relay が記録を書く前に死んだ、記録を書けなかった、記録の時刻を取ってから書き終えるまでに待ち始めた）と、そのたびに `op://` の参照があれば承認が出うることを書いた。待つ時間は、値（140 秒、131 秒）は同じで、`hub.StartBudget`（135 秒、126 秒）に 5 秒を足したもの、1回の起動の待ちごとの予算で、この relay が spawn した時刻から取り直す、と書いた |
| §6.3 の「運転中に upstream が終わったら」 | M2 で relay の動きを見直す | 「relay は、次の要求で hub を起動し直す（承認がもう一度出る）。運転中の起動し直しは key ごとに 10 分に 3 回まで。前の hub が持ち主の確認の失敗で止まったときは起動し直さない。session を持つ upstream では、relay は終わる。上限は、数分より長い間隔で落ち続ける upstream と、host の自動の起動し直しには効かない」（B2 = K1、上限は K1b、口 (iii)）。**入れた（2026-12-07。Q6 = PR #67。README §6.3）。** 違い: 承認は「`op://` の参照があれば、もう一度出うる」、きっかけは要求を hub に書き切れなかったときと `upstream_exited` の印のときだけ、上限は「state dir ごと（同じ state home の中の key ごと）」、「数分」は「約 3.3 分」と書き、確かめる順（session、口 (iii)、上限）、上限に当たったときの stderr の全文、`hub.log` か `respawns` を読み書きできないときの終了コード 1（PR #64）、`respawns` が1行多くなりうる既知の限界を足した。idle の終了の箇条には M3 と添えた |
| §5.1 | host の設定例 | Codex の `startup_timeout_sec` を 150 以上にする案内（既定 10 秒はドキュメントで分かっている。C3 の (A)。host の確認を待たない）。**入れた（2026-12-07。Q6 = PR #67。README §5.1 の「host ごとの注意」の「起動の待ち」）。** キーを書く位置（server ごとの節の中か）はドキュメントで確かめていない、と添えた |
| §5.2、§8 | （server 名の決まりがない） | 予約名の一覧（`ps`、`stop`、`logs`、`doctor`、`init`、`hub`、`version`、`help`、`run`、`relay`、`status`。B3 = N1）と、名前の形 `[A-Za-z0-9][A-Za-z0-9_.-]{0,62}`。**入れた（2026-12-07。Q6 = PR #67。README §5.2、§8。D65）。** 予約名は完全一致（大文字小文字を区別）で比べる、と添えた |
| §8 | relay の終了コードは「0、1、2、など」。`hub` の行 | relay の終了コードの表（§9.2。3 を足す）。`hub` の行に内部用のフラグ（`--config-stdin`、`--config-sha256`、`--key`、`--lock-fd`）。relay の signal（1回目で穏やかに、2回目ですぐ）。**入れた（2026-12-07。Q6 = PR #67。README §8）。** relay の終了コードの表（0〜3）、`hub` の行のフラグ、relay の signal（1回目は最大 1.5 秒、どちらも終了コード 0、hub は止めない）。あわせて、relay の stderr の決まりと、`ps`、`stop`、`logs`、`doctor`、`init` が未実装で終了コード 1 であることを書いた |
| §12 の M3 | kill -9 の後の復旧、掃除 | 「kill -9 の後に次の relay が hub を起動し直すことは M2 で入った。M3 は、残った upstream（key の label）を消す」。`stop` は lock で生きているかを見られる（B1 = L1）。`stop`、掃除、`doctor` は `hub.lock` を消さない。**入れた（2026-12-07。Q6 = PR #67。README §12 の M3）。** 違い: README は「`stop` と `ps` は、hub がいないことを lock で見られる」と書いた（取れれば、この lock を引き継いだ hub は生きていない。取り合いなら、hub か、起動や失敗の記録の途中の relay が持っている。lock のエラーは取り合いと区別する）。`respawns` だけは hub が動いていても消してよい、と足し、`stop` が health の `pid` に SIGTERM を送る形は §16 の案として書いた |
| §14.1 | テストの層 | 結合の行に relay を足す。偽の `git`（`internal/testutil/fakegit`）。`internal/cli` の `TestMain` は `hub` を第1引数で振り分ける。**入れた（2026-12-07。Q6 = PR #67。README §14.1）。** 結合の行に加えて、「テストの書き方の制約」に、`git` を名前で実行する前に解決先が偽の `git` であることを確かめる（`fakegit` の `RequireFirstInPath` か `Resolve`）項を足した |
| §4.2 の 413 の箇条、§12 の M2 の「relay は、本文…が 64 MiB を超えるかを…自分で確かめて断る」 | 「`Content-Length` で超えると分かるときは…本文を送り続けているクライアントは、413 を読む前に書き込みのエラー（`broken pipe`）を受けることが多い（Go の `http.Transport` で、新しい接続ごとに 10 回中 8 回…）」。§12 も同じ趣旨（PR #30 のレビューの実測） | **条件を確かめてから直す。** 調査の実測では、keep-alive の Go の Transport（試行ごとに新しい Transport。新しい接続と、health の後に使い回した接続の各 20 回）で、64 MiB + 1 の 413 は 40/40 届き、keep-alive を切ると 10〜11/20 が `EPIPE` になった。PR #30 のレビューの「新しい接続ごと」が keep-alive を切った形だったかは、確かめられなかった（§17）。確かめられたら、条件を「クライアントが keep-alive を切った（`Connection: close` の）とき」に直す案: 「…`Content-Length` つきの本文を送り続けているクライアントが keep-alive を切っている（`Connection: close`）と、413 を読む前に書き込みのエラー（`broken pipe`）を受けることが多い（Go の `http.Transport` で 20 回中 10〜11 回。keep-alive のままなら 413 が届いた）」。§12 の relay の決まり（送る前に自分で断る）は、理由を「hub は必ず断るので送る意味がない」に替えて残す。`docs/design/m1-hub.md` の §6.3 と §11.2 の同じ文も同じ直し（このメモの範囲の外。Q6 か、B8 を入れる Q2 で）。**一部を入れた（2026-12-07。Q6 = PR #67。README §4.2 の 413 の箇条、§12 の M2 の「relay が hub の応答を読むときの決まり」）。** 条件（PR #30 のレビューの「新しい接続ごと」が keep-alive を切った形だったか）は確かめられないままなので、`Connection: close` を条件にする案の文は入れていない。§4.2 は、前の実測を残して、その条件が確かめられていないこと、keep-alive のままの調査では 413 が届いたこと、ふつうの relay は 64 MiB を超える本文を送る前に断ることを足し、§12 の relay の決まりは、理由を「hub は必ず断る（413）ので、送る意味がない」に替え、前の実測を条件の確かめられていないものとして残した。`docs/design/m1-hub.md` の §6.3 と §11.2 は、PR #67 では変えていない（main の `m1-hub.md` には、前の実測の文「新しい接続ごとに 64 MiB + 1 バイトで 10 回中 8 回」が残っていて、Q2 でも直っていない）。残っていること: 条件の確かめと、それに合わせた §4.2 と `m1-hub.md` の直し |
| §6.3 か §9 | （v1 の relay の制限の記述がない） | 「relay は GET の SSE を張らず、途中で切れた SSE の再開もしない（v1）。POST の応答の外で server が送る通知と要求は host に届かない」。**入れた（2026-12-07。Q6 = PR #67。README §9 の v1）。** §6.3 ではなく §9 に、この文のまま入れた |

**注（2026-12-10。M4 の P5）:** 上の表の 413 の行の `docs/design/m1-hub.md` の分（§6.3 と §11.2）は、元の文を残して注を足した（`docs/design/m4-github-e2e.md` §0.7 の K7）。注は README §4.2 の言い方に合わせ、前の実測の条件が確かめられていないこと、keep-alive のままの調査では 413 が届いたこと、relay が keep-alive を切らずに本文を送り切る（D70）ことと、64 MiB を超える本文を送る前に断る理由を書いた。条件の確かめそのものは、残っている。

### 15.3 host の確認の後に入れるもの（Q6 か、後の小さな PR）

| 節 | 書くこと | 確認の項目 |
|---|---|---|
| §10 の D14 | host ごとの結果、relay が `server/discover` に返す code、ヘッダを作るか（場合 4 ならユーザーの判断の結果） | C1、C2（§10.3）。**入れた（2026-12-06。host の確認の結果を書く PR `m2-host-probe-results`）**。Q6（PR #67。2026-12-07）は、D14 の末尾の 7 日の件の文を、C4 の決めたこと（§5.1 には注記しない）に直した（下の C4 の行） |
| §5.1 | ほかの host（Claude Code、Cursor）の起動の待ちの打ち切りと、要る案内 | C3。**分かったこと（2026-12-06）:** 未測定（フラグの回）。Codex の `startup_timeout_sec` の既定（10 秒）は、ドキュメントで分かっているまま。**入れた（2026-12-07。Q6 = PR #67。README §5.1 の「host ごとの注意」の「起動の待ち」）。** 違い: Claude Code と Cursor の打ち切りは案内を書かず、「まだ測っていない」と書いた |
| §5.1 | Cursor の例に `type: "stdio"` が要るか | C5。**分かったこと（2026-12-06）:** 要らない。`type` のない server も、Cursor（IDE）3.33.23 と cursor-agent 2026.12.04-3564be9 で起動され、握手した。~~例から外すか、残すかは決まっていない（Q6 が書くときに扱う。ドキュメントは必須としている）~~ **決めたこと（オーケストレーターが 2026-12-07 に決めた）:** Cursor の例に `"type": "stdio"` を書く。理由: Cursor のドキュメントが必須としているのに合わせる（実測では、なくても起動した）。**入れた（2026-12-07。Q6 = PR #67。README §5.1 の Cursor の例と、その下の箇条）** |
| §5.1 | cwd が repo root にならない host の回避策（`--root ${workspaceFolder}` など） | U1（M4）。**分かったこと（2026-12-06）:** repo root（確認用のフォルダ）で起動したときは、4つの host とも cwd がそのフォルダだった。サブフォルダと worktree は未測定。**入れた（2026-12-07。Q6 = PR #67。README §5.1 の「host ごとの注意」の「cwd」）。** 違い: 回避策（`--root ${workspaceFolder}` など）は書かず、repo root での結果と、サブフォルダや worktree はまだ確かめていない（§11-2。M4）ことを書いた |
| §5.1 | server（relay）が運転中に終わったときの戻し方（host が自動で起動し直すか。起動し直すなら、そのたびに承認が出うること） | C8。**分かったこと（2026-12-06。手で止める回だけ。§10.4）:** Claude Code 2.1.337 は自動では起動し直さず、`/mcp` でその server を選んで reconnect すると戻る（`/mcp` には failed か disconnected と出る）。Cursor（IDE）3.33.23 は、SIGTERM でも SIGKILL でも 300 秒後に自動で起動し直し、利用者の操作は要らない（その間は「Needs Attention」と「Error - Show Output」。起動し直すたびに承認が出うる。B2 の限定）。Codex 0.174.0 は、起動のしかたで分かれた（§10.4）。止まった server が failed のままの形の戻し方は未測定。cursor-agent は未測定（任意）。Cursor の 300 秒後と、Codex の「119 秒後」は、報告の判定とオーケストレーターの読みが違う（§10.4 の C8 の「報告の判定」と「読みと根拠」）。**入れた（2026-12-07。Q6 = PR #67。README §5.1 の「host ごとの注意」の「運転中に relay が終わったとき」）。** 違い: 承認は host ごとではなく箇条の頭に1回、「`op://` の参照があれば、1Password の承認が出うる。新しい relay の最初の起動は、起動し直しの上限に数えない」と書いた。Cursor の 300 秒後と Codex の動きは、オーケストレーターの読みの側で書き（Codex の「119 秒後」は書いていない）、報告の判定との違いには触れていない。手で止めた回だけの結果であることは書いた |
| §5.1 か §10.4 の注記 | Claude Code の「新しい版を尋ねるのを 7 日間省く」が relay に効くか | C4。**分かったこと（2026-12-06）:** 2.1.337 では、error を返した後にも、運転中に server が終わった後にも、省かれなかった。~~注記するかは決まっていない（Q6 が書くときに扱う）~~ **決めたこと（オーケストレーターが 2026-12-07 に決めた）:** README には書かない。理由: 起きなかったことの注記は要らない。**扱い（2026-12-07。Q6 = PR #67）:** 結果は、前から（2026-12-06）README §10 の D14 にある。Q6 は、D14 の末尾の「§5.1 などに注記するかは、まだ決めていない」を、この決めたこと（§5.1 には注記しない）に直し、§5.1 には書いていない |
| §6.1（と、必要なら §4.3、§4.4 の設計メモ） | host が渡す環境で state dir と socket の置き場所が host ごとに変わるか。変わるなら、決め方の直し（Q1 の後の小さな PR）と、README の注意 | C6。**分かったこと（2026-12-06。§10.4）:** `HOME` と `TMPDIR` は、4つの host ともターミナルと同じ。`XDG_STATE_HOME`、`XDG_CONFIG_HOME`、`XDG_RUNTIME_DIR` は、どの host も渡さなかった（ターミナルにも設定がなかった）。Codex（9 個）と cursor-agent（8 個）は、決まった少数の変数だけを渡すので、利用者がシェルで設定した `XDG_STATE_HOME` は渡らない見込み（読み。測っていない）。`SSH_AUTH_SOCK`、`OP_*` も渡らない。state dir の決め方は変えず、README に注意を書く（オーケストレーターの判断（2026-12-06）。§14.2）。注意の材料は、この欄と §10.4。**入れた（2026-12-07。Q6 = PR #67。README §6.1 の「注意（host が渡す環境）」と、§5.1 の「host ごとの注意」の「環境」）。** state dir の決め方は変えず、分かれると hub が2つ起動され、`op://` の参照があれば承認が二重に出うる、と書いた |

### 15.4 §10 に足す設計判断の文案（R が入れる。番号は R が振る）

下の名前は仮。判断の欄は、R がそのまま写せる形にした。「出どころ」は、ユーザーの決定（2026-12-05。§14.1）か、このメモの (A) か。

| 仮の名前 | 判断 | 理由と、引き換え | 出どころ |
|---|---|---|---|
| D-before-probe | M2 の実装の PR のうち、MCP host の確認に左右されないもの（持ち主の確認、state dir と lock、hub に足す口、hub の起動）は、確認の前に進める。`server/discover` を扱う PR（stdio の中継）と、それに依る PR、README の host ごとの行は、確認の後。D14 の「M2 の前に確かめる」を「`server/discover` を扱う PR の前に確かめる」に改める（D14 の文面は変えず、D14 の末尾からこの判断を参照する。§15.1） | プロセスと OS の扱いは確認に左右されず、先に進められる。D14 が守りたいこと（プロトコルの扱いを host の挙動を見てから決める）は、中継の PR を待つことで守る。引き換え: state dir の置き場所の決め方は、host が relay に渡す環境しだいで直すことがありうる（小さな手戻り）。採らなかった案: 確認の後に始める（D14 のまま）。全部を先に進め、確認の結果で直す | 決定（B6 = I2） |
| D-relay-lock | relay は `hub.lock` の flock を hub に引き渡し（fd 3。`--lock-fd`）、hub は close-on-exec を立てて、終わるまで持つ。lock が取れれば、この key の hub は生きていない（socket が残っていれば stale）。`hub.lock` は誰も消さない | host が relay を起動の途中で打ち切っても、hub が二重に起動されない（承認が二重に出ない）。stale の判定と、M3 の `stop` と `ps` の「生きているか」が lock で済む。引き換え: hub の引数が1つ増え、close-on-exec を忘れると hub が死んでも lock が残る（テストで防ぐ）。採らなかった案: README §4.3、§6.2 のとおり、ready で relay が放す | 決定（B1 = L1） |
| D-start-failed | hub の起動が失敗したら、それを起動した relay は state dir の `start-failed` に記録し、同じ hub を待っていたほかの relay は、起動し直さずに失敗で終わる | 承認は1回の失敗につき最大 1 回（hub を起動した relay が先に死んだ場合は 2 回）。起動の失敗の多くは利用者の操作が要り、繰り返しても同じになる。引き換え: 一時的な失敗でも、待っていた全部のセッションが失敗する。採らなかった案: 1つだけが1回起動し直す。それぞれが起動を試す | 決定（B7 = F1） |
| D-relay-respawn | D26 は変えない（hub は upstream を起動し直さずに終わる）。relay は、運転中に hub がいなくなったら、次の要求で hub を起動し直す（承認がもう一度出る）。session を持つ upstream では起動し直さずに終わる。運転中の起動し直しは、key ごとに state dir の記録（`respawns`）で数え、10 分に 3 回まで。前の hub が持ち主の確認の失敗で止まったことが `hub.log` の固定の行（`level=ERROR` の `the upstream was stopped because its port could not be verified`）で分かれば、起動し直さない | idle の終了（M3）の後は、どの形でも hub を起動し直すしかない。上限が効く場合、承認の回数が開いているセッションの数に比例しない。引き換え（限定）: 上限は、数分より長い間隔で落ち続ける upstream と、host の自動の起動し直し（そのたびに承認が1回足される）には効かない。窓の長さと回数は目安で、M4 で本物の upstream の落ち方を見て直す。採らなかった案: relay ごとに数える。hub が secret を持ったまま upstream を起動し直す（D26 の変更）。relay も終わる | 決定（B2 = K1、上限は K1b）。固定の行を印にすること（口 (iii)）はオーケストレーターの決め（§14.2） |
| D-reserved-names | サブコマンドの名前（`ps`、`stop`、`logs`、`doctor`、`init`、`hub`、`version`、`help`）と、将来の候補（`run`、`relay`、`status`）は予約名で、server 名にできない。CLI の形（`mcp-repo-relay <name>`）は変えない | host の設定が短いまま。予約名は少なく、利用者が付ける名前とぶつかりにくい。採らなかった案: relay を明示のサブコマンドにする（host の設定と移行の手順が変わる）。`--` の逃げ道 | 決定（B3 = N1）。一覧は (A) |
| D-relay-retry | relay が送り直すのは、upstream に何も届いていないと分かるとき（hub に書き切れなかった、`upstream_exited`）だけ、1回。`upstream_not_verified` は、何も届いていなくても、自動では送り直さない（起動し直しに承認が要り、同じ失敗になりうるため）。upstream が idle の接続を閉じた瞬間に重なった 502（`upstream_unreachable`）は、M2 では送り直さない。M4 で、実際に起きるかを見る | `tools/call` を二重に実行しない。502 の頻度が分からないまま D51 の細部（`GetBody` を設定しない）を変えない。採らなかった案（502 について）: hub が `GetBody` を設定する。hub の `idleConnTimeout` を短くする | (A)。502 は決定（B4 = P1） |
| D-hub-refuse-close | hub は、本文を読む前に断る応答（404、405、415、503）のうち、本文のある要求への応答にだけ `Connection: close` を付ける。本文のない断りは keep-alive のまま | 413 の close と一貫し、本文の途中で止まったクライアントにも印つきの応答が届く。relay には、付けても付けなくても実害がない（relay は本文を送り切る）。急がない。採らなかった案: 入れない | 決定（B8 = H1）。入れる PR は Q2（オーケストレーターの決め） |
| D-config-handoff | relay は key の計算に使った config の内容を hub の stdin で渡し、sha256 を引数で渡す。hub は照らし合わせ、違えば何も起動せずに終わる | hub が読む内容が、relay が key を計算した内容と必ず同じになる | (A)。§5.2 |
| D-relay-peek | relay は本文を書き換えず、作り直さない。読むのは §6.1 の表のものだけ（`id`、`method`、`initialize` の応答の版、`Mcp-Session-Id`）。stdout には `json.Compact` を通して1行で書く | D14、D21 の範囲の言い直し | (A)。§6.1 |
| D-relay-keepalive | relay は hub への接続で keep-alive を切らず、応答を待たずに本文を送り切る | 切ると、hub の 503 と 413 が書き込みのエラーに化けうる（調査 `docs/investigation/m1-hub-entry-refusals.md`） | (A)。§6.3 |
| D-relay-errors | relay が作る error は code `-32603` と `data.reason`。hub と upstream のバイト列を入れない | D34 を relay に当てる | (A)。§7.4 |
| D-relay-socket | socket が state dir に収まらなければ `TMPDIR` の下の 0700 のフォルダに置き、選んだパスを state dir に記録する | host ごとに `TMPDIR` が違っても、同じ state dir の relay が同じ socket を使う | (A)。§4.4 |
| D-relay-signals | relay の signal は入口で捕まえ、1回目で穏やかに、2回目ですぐ止まる。hub は止めない | relay には最後まで済ませる後始末がない | (A)。§9.1 |

- D-relay-retry は README の D66 として入った。文案は変えない: もう1本の §5.4 の「書いた後の送り直し」の決まり（transport が書いた後に送り直した要求が確認で断られたら、`upstream_not_verified` ではなく `upstream_unreachable`）の後も、「`upstream_not_verified` は何も届いていない」はどの method でも成り立ち、その場合の `upstream_unreachable` は、文案の 502 と同じく送り直さない（§7.1、§7.5）（(A)。実装にそろえた（2026-12-06）。オーケストレーターの許可）。
- README §11-10（CI の macOS のランナー。B5 = 足さない）は、§10 の判断にせず、§11 の文に書き、閉じない（M5 の前にもう一度考える。§15.1、§14.2）。D16 には参照を足す。M1 の U10 と同じ扱い。

## 16. 未決のこと、危険、M3 と M4 への申し送り

**未決（このメモの外の答え待ち）**
- (C) の全部（§0.8、§10）。~~MCP host の確認は、ユーザー本人がこれから行う（§14.3）。~~ B1〜B8 は 2026-12-05 に決まった（§14.1）。→ 最小限の回と続きの回は 2026-12-06 に行われ、C1、C2 は埋まった（場合 2）。残る (C) は、C3、C7 の `--linger`、C8 の自分で終わる回と、全部の回の項目。ほかに、手で止める回の残り（Codex の SIGKILL と、止まった server を tool の呼び出しで起動し直すか、Cursor（IDE）の起動し直しの繰り返し、cursor-agent を手で止める回（任意））も未測定（手順書 §9）（(A)。結果を反映（2026-12-06）。オーケストレーターの許可。§14.3）。
- ~~**C6 の結果から出た未決**~~ **C6 の結果（(A)。結果を反映（2026-12-06）。オーケストレーターの許可）:** Codex と cursor-agent は、決まった少数の変数だけを relay に渡す（§10.4）。利用者がシェルで `XDG_STATE_HOME` を設定していると、その host から起動した relay には渡らず、state dir が host ごとに分かれ、hub も分かれうる（下の「危険」の1つ目。渡した変数の一覧からの読みで、`XDG_STATE_HOME` を設定した環境では測っていない）。**決まった（オーケストレーターの判断（2026-12-06）。§14.2）:** state dir の決め方は変えず、README の注意に書く（Q6）。→ **書いた（2026-12-07。Q6 = PR #67。README §6.1 の「注意（host が渡す環境）」と、§5.1 の「host ごとの注意」の「環境」）。**
- **C8 の結果の、relay への意味（同。オーケストレーターの読み。決定ではない。§10.4）:** Codex の短い起動（relay が短い間に何度も起動され、すぐ stdin の EOF を受けうる。最初の tool の呼び出しで relay と hub が起動する形もある）、Cursor（IDE）の 300 秒後の起動し直し（§8 の上限に当たって relay が終わった後も起動し直し、そのたびに承認が出うる）、Claude Code の reconnect（自動では戻らない）。relay の動きを変えるかは決まっていない。
- **手順書 `docs/host-protocol-probe.md` と probe の状態（C3、C7、C8）:** 手順書には、C1〜C8 の対応表（手順書の冒頭）と、運転中に probe を手で止めて、host が自動で起動し直すかを見る手順（§4.7。C8。PR #38）がある。probe には、C3、C7、C8 を確かめるフラグ（`--initialize-delay`、`--linger`、`--exit-after`、`--exit-on-tool-call`、`--exit-code`、`--exit-max`）が入った（PR #39）。それらのフラグを使う手順は、手順書（§4.7 の「自分で終わる回」、§4.8、§4.9）に入った（PR #40）。手順を案内するスクリプトも入った（PR #55）（(A)。実装にそろえた（2026-12-06）。オーケストレーターの許可。前の版は「書き足す PR は、別のワーカーが作っている途中」）。~~確認は、まだ行われていない（手順書の §6.2 の結果の欄は空のまま）。~~ 最小限の回と続きの回は 2026-12-06 に行われ、手順書の §6.1〜§6.3 に結果がある。C3、C7、C8 のフラグの回は、まだ（(A)。結果を反映（2026-12-06）。オーケストレーターの許可）。
- ~~README の「docker 方式を勧める」文の見直し（もう1本のメモ。O2 のとき。§14.3）。~~ 決まった（2026-12-06。README の D74。§14.3）（(A)。実装にそろえた（2026-12-06）。オーケストレーターの許可）。
- ~~口 (iii) の読む範囲の境目の行（`hub is ready`）の選び方（§8）。Q5b の依頼の前に、オーケストレーターが決める。~~ §8 のとおりに決まった（2026-12-06。§8 の「範囲と見分け方」）（(A)。オーケストレーターの判断（2026-12-06））。

**危険（受け入れるか、確かめるもの）**
- **state dir と socket の置き場所は、relay の環境（`XDG_STATE_HOME`、`HOME`、`TMPDIR`）で決まる。** host ごとに環境が違うと、同じ key でも state dir が分かれ、hub が2つ起動されうる（承認が二重）。動きは正しい（壊れない）。~~C6 で確かめる。結果しだいで、決め方を直す（Q1 の後の小さな手戻り。B6 = I2 に添えた但し書き。§4.3）。~~ C6 の結果（2026-12-06）は §10.4 と、上の「C6 の結果」。決め方は直さず、利用者が `XDG_STATE_HOME` を自分で設定した場合の注意を README に書く（Q6。オーケストレーターの判断。§14.2）。→ **書いた（2026-12-07。Q6 = PR #67。README §6.1 の「注意（host が渡す環境）」）。**
- **macOS の `TMPDIR` の掃除:** 代わりの置き場所の socket が、長く動く hub の間に OS の掃除で消されうる【推測】。消えると、新しい relay は hub につながらず、lock は取れないので、待つ時間を超えて終わる（fail-loud）。state dir に収まる環境では当たらない。
- **代わりの置き場所の DoS:** Linux の `/tmp` で、ほかのユーザーが `mcp-repo-relay-<uid>` を先に作ると、relay は止まる（漏れはない）。
- **版の食い違い:** Homebrew で更新すると、動いている hub は古い版のまま、新しい relay がそれを使う（relay と hub の間は HTTP と health の JSON だけなので、壊れにくい見込み【推測】）。M3 の `stop`、M5 の更新の手順で扱う。
  - **注（2026-12-10。M4 の P5）:** M3 の `stop` の分は入った（PR #80。`docs/design/m3-lifecycle.md` §0.4 の M2-20、§7.3）。`/_relay/stop` のない古い hub には、止められないことと pid を出す。案内は M5。
- **`git` の解決:** relay は PATH を補わない（M3）。GUI の host の狭い PATH でも `/usr/bin/git` は見つかるが、Command Line Tools のない Mac では、それが案内のダイアログを出しうる【推測】。`GIT_DIR` などは、渡された環境のまま。→ 確かめる項目は、`docs/manual-test.md` の §5 の #49 に足した（2026-12-07。Q6 = PR #67。まだ行っていない）。
  - **注（2026-12-10。M4 の P5）:** PATH の補完は M3 で入った（PR #73。D92。§4.1 の注）。補うフォルダは末尾に足すので、狭い PATH に `/usr/bin/git` があれば、そちらが先のまま（`docs/design/m3-lifecycle.md` §8.2）。
- **`hub.log` の大きさ:** 上限も回転もない（M3）。
  - **注（2026-12-10。M4 の P5）:** M3 でも回転は入れていない。`ps` と `doctor` が大きさを出す（D78。PR #79）。回転は M4 で量を測ってから決める（D78）。
- **hub を起動した relay が先に死んだ後の起動の失敗:** `start-failed` が書かれず、待っていた relay の1つがもう一度起動する（承認は最大で2回。§5.8 の抜け）。
- **メモリ:** 1行は最大 64 MiB で、送っている要求の本文を応答が終わるまで持つ（hub の D51 と同じ受け入れ）。
- **GET の SSE と、SSE の再開は未対応**（§6.7）。必要な upstream が出てきたら足す。
- **lock を引き渡す hub（B1 = L1）が close-on-exec を忘れる**と、hub が死んでも lock が残り、relay は待つ時間を超えてから止まる（テストで防ぐ。§12.3）。
- **`hub.lock` を消すと、L1 の保証が崩れる**（§5.1 の決まり。PR #37 のレビューの実測）。利用者が手で state dir を消した場合も同じ（hub が動いている間に消すと、次の relay が2つ目の hub を起動しうる）。
- **key のゆれ（大文字小文字）:** macOS の大文字小文字を区別しないファイルシステムでは、`filepath.EvalSymlinks` は大文字小文字をそろえない見込み【推測】。`--root` の書き方（`/Users/a/Repo` と `/Users/a/repo`）しだいで、同じフォルダでも key が分かれ、hub が2つになりうる（壊れはしない。承認が二重）。`git rev-parse` の出力を使う既定の形では当たりにくい。M4 で確かめる。→ 確かめる項目は、`docs/manual-test.md` の §5 の #48 に足した（2026-12-07。Q6 = PR #67。まだ行っていない）。
- **起動し直しの連鎖（B2）:** ready の後に決まって持ち主の確認を落とす upstream や、port に居座る相手では、口 (iii)（`hub.log` の固定の行）が、確認の失敗で止まった hub の後の起動し直しを止める。印のない連鎖は、上限（K1b。key ごとに 10 分に 3 回）まで続き、そのたびに承認が出うる（前の版は「出る」。relay の stderr の行は `1Password may ask for approval` で、secret のない config では hub は secret の解決を丸ごと飛ばす【読んだ: `internal/relay/start.go`、`internal/hub/run.go` の `resolveSecrets`】。PR #66 の Codex の照らし合わせで直した（2026-12-07））。上限は、約 3.3 分より長い間隔で落ち続ける upstream と、host の自動の起動し直し（C8）には効かない（§8。ユーザーに見せた限定）。口 (iii) は `hub.log` の行の level と文の契約に頼るので、もう1本の側で文を変えると黙って効かなくなる（§11.2 の 9。Q5b のテストで固定する）。→ Q5b（PR #64）で固定した: `TestRelayNotVerifiedHub`（exec。本物の hub が書いた行を、本物の relay が読む）は、hub の固定の行に属性を足す変更で落ちる（PR #64 の本文の mutation 4）。docker には持ち主の確認がないので、この経路の固定は exec だけ（§12.1 の表の下）。行の形そのものは `internal/relay` の `TestStoppedNotVerified` が見る。
- **upstream が自分で終わる瞬間に、dial の確認が重なる（分かっている振る舞い。受け入れる。(A)。オーケストレーターの判断（2026-12-06））:** upstream が `Stop` なしに終わり始めて（listener を閉じて）から、hub が子の終わりを知るまでの間に、要求の dial の確認が走ると、確認の失敗として扱われ（もう1本の §5.1 の決まりどおり）、固定の行が出て、relay は起動し直さずに終わる（§8 の口 (iii)）。止まる向きの誤りで、漏れはない。利用者は host で MCP server をつなぎ直す。v1 では受け入れ、M3 で見直す候補にする。
  - **注（2026-12-10。M4 の P5）:** M3 では扱わず、受け入れたまま（`docs/design/m3-lifecycle.md` §0.4 の M2-19、§9.1）。idle との重なりは同 §4.4 で決めた。
  - 確かめたこと【読んだ: `internal/upstream/exec.go`。実行はしていない】: `done` を閉じるのは `wait` だけで、`cmd.Wait` が子の終わりと出力の pipe の読み終わり（または `WaitDelay`）を待ってから閉じる。`latch` は、`mu` の中で `done` が閉じておらず `stopFirst` が立っていなければ `ownerErr` を入れ、自分の止め方を始める。`wait` は、`stopFirst` がなく `ownerErr` があれば、`Err` を子の終了の結果ではなく `ownerErr`（`*OwnerError`。`ErrNotVerified` を包む）にする。`hub.Run` は `up.Err()` が `ErrNotVerified` なら（`Done` の側から起きても、`hub.Server` の印から起きても）固定の行を出す（`run.go` の `Run`）。`done` が先に閉じた後の確認の失敗は `ownerErr` を入れないので、この場合に当たらない。
  - 推測のままのこと: この間に dial が起きる頻度と、間の長さ（測っていない。dial が起きるのは、使い回せる idle の接続がなく、新しい接続を張る要求が来たときだけ。idle の接続に書いた要求は、子が終われば `upstream_unreachable` か途中で切れた応答になり、dial しない）。listener のない port の確認が、どの reason で失敗するかも、ここでは確かめていない（もう1本の §5.1 は「`Stop` なしに子が終わった場合と、listener だけを閉じた場合（R3）は確認の失敗」とする）。

**M3 への申し送り**
- idle timeout で hub が終わった後、relay は次の要求で起動し直す（B2 = K1）。idle の判定は、relay の要求の来かた（session ごとに1本の relay、要求ごとに1本の HTTP の要求）を前提にしてよい。
  - **注（2026-12-10。M4 の P5）:** M3 で入った（PR #75。D82、D84、D94）。idle の後の起動し直しも上限に数える（D94。`docs/design/m3-lifecycle.md` §0.4 の M2-1、§4.8）。
- `stop` と `ps`: lock を `LOCK_NB` で試せば生きているかが分かる（B1 = L1）。`stop` は health の `pid` に SIGTERM を送り、lock が空くまで `hub.StopBudget` + 余裕を待つ。`hub.pid` と `meta.json` は、`ps` の表示に要るなら足す。
  - **注（2026-12-10。M4 の P5）:** M3 で、`stop` は SIGTERM を送らない形になった。hub に `POST /_relay/stop` を足し（PR #78。D77）、`stop` はそれを1回送って、送った時から `StopBudget` + 10 秒を待つ。時間切れは知らせるだけ（PR #80。D96）。`ps` は PR #79 で入り、`REPO`、`SERVER`、`STARTED` は記録だけから出す（D98）。記録は `meta.json` と `leftovers` で、`hub.pid` は作らない（PR #76、#77。D95）。生きているかは lock を試して見る（§5.1 の注）。
- 掃除: kill -9 の後に残る exec のプロセスとコンテナ（label `mcp-repo-relay.key=<key>`、`mcp-repo-relay.server=<name>`）。M2 の relay は socket だけを消す。
  - **注（2026-12-10。M4 の P5）:** M3 は、残ったものを消さず、知らせるだけにした（D76。§5.6 の注）。消すコマンドも出さない（D97）。
- **`stop`、掃除、`doctor` は `hub.lock` を消さない**（§5.1 の決まり）。state dir ごと消すのは、lock が `LOCK_NB` で取れたとき（hub がいないとき）だけ。`start-failed` と起動し直しの記録（`respawns`。B2 の K1b）も state dir にあり、state dir ごと消すときは同じ条件で消える。ただし `respawns` だけは、利用者が数え直すために、hub が動いていても消してよい（§8 の直し方の案内）。M3 の掃除と `doctor` も、`respawns` だけを消すなら lock を見なくてよい。
  - **注（2026-12-10。M4 の P5）:** M3 の運用コマンドは、何も消さない（消すコマンドを作らない。lock のファイルも作らずに見る。`docs/design/m3-lifecycle.md` §0.4 の M2-4、§7.7）。`respawns` も読まない（§8 の「引き換え」の注）。M3 の記録（`meta.json` と `leftovers`）のうち、利用者が手で消すのは `leftovers` だけで、`meta.json` は消させない（D90）。`respawns` は、上のとおり、起動し直しの数を戻すために、利用者が手で消してよい（relay の stderr の案内のまま）。
- 切り離した hub が SIGHUP を受けたらどうするか（D43。端末からは来ない。M1 のメモ §10.1 の U8）。
  - **注（2026-12-10。M4 の P5）:** M3 で、扱いを変えないと決まった（切り離した hub も SIGHUP で止まる。D86。`docs/design/m3-lifecycle.md` §6.2）。
- watchdog（M1 のメモ §11.2）。`hub.log` の大きさ。PATH の補完（relay の `git` の解決にも効く）。
  - **注（2026-12-10。M4 の P5）:** watchdog は作らないと決まった（D86）。`hub.log` は回転せず、`ps` と `doctor` が大きさを出す（D78。PR #79）。PATH の補完は入った（PR #73。D92）。
- **Q3（PR #60）の分かっている限りのうち、M3 のレビューで見直す2件**（PR #60 のコメントでは M3 の候補。割り当ては §14.2 の「PR #60 の本文の外で決めたこと」。9件の全部は PR #60 の本文の「Known limits」。§14.2）:
  - **注（2026-12-10。M4 の P5）:** M3 では、下の2件とも扱わなかった（`docs/design/m3-lifecycle.md` §0.4 の M2-9、M2-10、§9.1。理由は同 §9.1 の表）。
  - **起動の失敗のとき、先に読んだ1行に error が返らない**（Codex の3回目のレビューの 2）: hub を起動している間に待ち行列がいっぱい（1024 行か 64 MiB）になると、中継が1行、読みの goroutine がもう1行を持つ（§6.2）。そこで起動が失敗すると、読みの goroutine が持っている行は error を受けない。本物の host は、`initialize` の答えの前に、それほど多くの要求を送らない。
  - **4xx の batch に、別の POST の `id` が混ざると、その `id` に答えが2回返りうる**（同じく 5）: upstream が、まだ待っている別の POST の `id` への error を、ある POST の 4xx の答えに入れ、§7.2 の渡す条件（§6.4 の session の 404 でないことを含む）も満たすと、batch はそのまま渡され、その `id` は、自分の POST が早く終わったときに2つ目の答え（`response_incomplete`）を受けうる。relay は、hub のメッセージが答える `id` を POST をまたいで確かめない（2xx でも同じ。本文を書き換えないため。§6.1）。
- **Q5a（PR #62）の分かっている限り**（中身は PR #62 の本文の「Known limits」。扱いは、オーケストレーターが 2026-12-07 に決めた。この節に置くが、M3 のレビューの候補は3つ目だけで、ほかの3つは M3 に割り当てていない）:
  - **大きな config の引き渡しの途中の signal**（PR #62 のレビューの I2。直さない）: config が pipe より大きく（ふつうの config は数 KiB）、新しい hub が読み終える前に signal が来ると、relay の書き込み（`writeConfig`）は取り消しの後も続くが、入口は 1.5 秒の上限（§9.1）で戻る。relay のプロセスが、全量を pipe に書き終える前に終わった場合に、hub は途中で切れた config を読む（書き終えていれば、digest は合う）。digest が合わないので、hub はそれで起動せずに 1 で終わり（§5.2 の設計どおり）、次の relay が新しい hub を起動する。入口の上限は 1.5 秒のまま。
  - **入口が戻ってからプロセスが終わるまでの signal:** 入口は自分の signal の channel をもう放してある（`signal.Stop`。§9.1）ので、ふつうの CLI では既定の動きになり、プロセスが signal で終わりうる。race detector のもとでは、プロセスの終わりが約 1 秒待つので、この間が長い。
  - **stdout への書き込みが詰まっている間の1回目の signal では、`DELETE` が送られない**（直さない。**M3 のレビューの候補**）: 中継の `(*loop).stop`（`proxy.go`）は、送っている途中のものを取り消した後に、その全部が終わるのを待ち（`cancelExchanges`）、それから `deleteSession` を呼ぶ。stdout への書き込みで止まった exchange は終わらないので、入口の上限（§9.1）までに待ちが終わらなければ、プロセスは `DELETE` なしで終わる。実装に応答の長さの判定はなく、host が stdout を開いたまま読まずに、stdout への書き込みが止まっていれば起きる（テストの再現は、大きな答えを途中まで書かせた形）。残るのは upstream の側の session 1つ。`TestRelaySignal` の2つの subtest は「DELETE of the session seen: false」をログに出す（出すだけで、どちらも期待していない）。stdout を読む `TestRelaySignalCleanup` は `DELETE` を見る。直すなら `proxy.go` の `(*loop).stop` の順番を変える。
    - **注（2026-12-10。M4 の P5）:** M3 では扱わなかった（`docs/design/m3-lifecycle.md` §0.4 の M2-13、§9.1。要るのは session を持つ upstream だけで、github-mcp-server は stateless）。
  - ~~**承認待ちのテストの 5 秒の窓**（PR #62 のレビューの S2）: `TestRelayApprovalWait` では2つ目の relay が、`TestRelayEndWhileWaiting` では relay の終わりが、op のモックの 5 秒の遅延（`approvalDelay`）の中に収まる必要がある（exec と docker の両方）。テストが握る承認の門を op のモックに足す、別の小さな PR（`m2-opmock-gate`）で直す。~~ 直った: PR #65（`m2-opmock-gate`。2026-12-07 に merge）が op のモックに関門を足し、2つのテストは関門で待つ形になった（`approvalDelay` は消えた。§12.1 の2つの行の「実績」、§12.2、§12.4）。
- **Q5b（PR #64）の分かっている限り**（中身は §8 の「分かっている限り」。PR #64 の本文の「Known limits」）: 記録が起動より1行多くなりうること、D8 で見に行く間に session が来た場合、host の自動の起動し直しは最初の起動で数えないこと、口が読む `hub.log` か `respawns` が書き手のいない FIFO のとき、口が lock を持ったまま止まること。M3 のレビューの候補は FIFO だけ（下）。
- **M3 のレビューの候補: state dir の中のファイルの読み取り（オーケストレーターが 2026-12-07 に決めた。PR #64 のレビューの C2）:** state dir の中のファイルの読み取りを、待たずに開き、通常のファイルであることを確かめる形にそろえる。決めた範囲は、`internal/state` の読み取り（PR #64 の本文とコメントが挙げるのは `start-failed`、`respawns`）と、`start.go` と `relay.go` の `hub.log` の読み取り。このメモの読み【読んだ: main のコード】: `internal/state` で同じ形の読み取りは `readSmallFile` で、`socket-path` の記録もこれを通る。`hub.log` の読み取りは `start.go` の `hubLogLines` と `relay.go` の `stoppedNotVerified`。同じ形は、`state.ReadConfig`（config のファイルの読み取り）がすでに使っている（`O_NONBLOCK` で開き、通常のファイルでなければ断る）。いまの帰結は §8 の「分かっている限り」。
  - **注（2026-12-10。M4 の P5）:** M3 で直った（PR #76。`state.OpenPrivate`。§8 の FIFO の項の注）。

**後の候補（割り当てていない）**
- **op のモックの遅延を「op が答えない」の意味で使うテスト（PR #65 の作者が見つけた。PR #65 の本文の「Same pattern elsewhere」。PR #65 では変えていない）:** `internal/secret/op_test.go` の `TestOpResolveDeadline`、`TestOpResolveCancel` と、`internal/hub/run_test.go` の `TestRunOpTimeout`、`TestRunOpStop` は、`SetDelay` の長い遅延を「op が時間内に答えない」の意味で使い、上限の時間で判定する。遅延を関門（§12.2）に置き換えられる。これらは長い遅延と待ちの期限を使う形だが、時間に依らないわけではない（たとえば `TestOpResolveDeadline` は、最初の `op read` の呼び出しが記録されていることを求め、その呼び出しは 300 ms の期限で止められるので、子の起動が遅く、期限までに記録されなければ、経過時間の上限（15 秒）の中でも落ちうる）【読んだ: `op_test.go`。試していない】。`TestOpResolveWaitsForApproval` は、経過時間の下限（400 ms 以上）を見るので遅延に依るが、遅い機械で不安定にはならない（PR #65 の本文）。

**M4 への申し送り**（`docs/manual-test.md` に足す案。Q6 か、M4 の前の PR で）→ **足した（2026-12-07。Q6 = PR #67。`docs/manual-test.md` の §5 の #45〜#52。項目と要点だけで、手順の細部は M4 で決める）。** 下の各項の印のとおり。§5 には、この一覧にない2つ（#48 と #49。この節の「key のゆれ（大文字小文字）」と、Command Line Tools のない Mac の `/usr/bin/git`）も入った。どの項目も、まだ行っていない。
- 本物の MCP host から relay を起動して使う（手順書の host ごとに）。host が起動の途中で relay を打ち切ったとき、hub が起動を続け、次の起動でそれが使われる（承認が1回）こと（C3、B1 = L1）。→ #45（4つの host で使う。2つ目のセッションは、同じ state dir なら動いている hub を使い、承認は最初のセッションだけ。host が渡す環境で state dir が分かれれば承認は2回で、どの host が分かれたかを記録する。README §6.1 の注意）と #46（打ち切り）。違い: #46 は、期待する結果の全部（承認は1回、起動し直した relay が動いている hub を使う、hub は1つ）を確かめるのを、host が secret の解決の期限（既定 90 秒）の中で relay を打ち切った回に限り（期限を過ぎた回は、何が起きたかを記録する）、各 host が何秒で打ち切るか、自分で起動し直すかも記録する。
- 本物の `git`: worktree、サブフォルダ、submodule、symlink の root で、key が期待どおりか。→ #47。
- 運転中の承認（B2 = K1）: idle の後か upstream の終了の後に、tool を使ったときに承認が出て、成功する。→ #50。違い: upstream の終了の後だけで、idle の後は入っていない（idle の終了は M3）。先に、state dir の `respawns` で上限に当たっていないことを確かめてから upstream を終わらせ、すでにつないでいた同じ relay が残っていて、起動し直しの条件（README §6.3）を通って成功したときに、今回の分が `respawns` に記録されたことを確かめる。
- 起動し直しの上限（K1b）の窓の長さと回数を、本物の upstream（github-mcp-server）の落ち方を見て直す（B2 の決定に添えた限定）。→ #51（E2E で集める分と、日々の利用の `hub.log` と `respawns` を読む分）。違い: この項は「直す」だが、#51 の行き先は、集めた結果から窓の長さと回数を「直すかを決める」。
- github-mcp-server の HTTP server の idle timeout（B4 = P1。502 が実際に起きるか）。→ #52（github-mcp-server の idle の接続の期限と、hub が upstream への idle の接続を閉じる 90 秒を比べる。github-mcp-server の期限のほうが短ければ、その期限の前後の間隔で試す。hub の 90 秒のほうが短ければ、hub が先に接続を閉じて競合は起きにくいので、そのことを記録する）。
- relay が `Setsid` で起動した hub（制御端末なし）から呼んだ本物の `op` で、承認ダイアログが出るか、`/dev/tty` を開こうとして失敗しないか（README §11-4。`docs/manual-test.md` の #13、#16 は、M2 の後は relay から起動した hub で行う。§0.6 の U5）。→ 新しい番号は作らず、`docs/manual-test.md` の §1 の #13、#16 の表の後に「M2 の後は、relay が起動した hub で行う（§5 の #45 の形）」の注を足した。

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
| E7 | §3.1〜§3.4 の宣言（直した後の版）を一時 package（state、relay、hub、cli の4つ。本体は panic、M1 の型は代わりの型）に写し、`go vet` にかける（直しの作業。一時 package はコミットしていない）。2026-12-05 の直し（B2 の欄の `RespawnWindow`、`MaxRespawns`、`state` の `RespawnsWithin`、`RecordRespawn`、コメントの確定）の後にも、同じ形でかけ直した（cli の一時 package から、ほかの3つの宣言を使う形にした）。再レビューへの直し（`RecordRespawn` のコメントに書き直しの決まりを足した。宣言は同じ）の後にも、もう一度かけ直した | 通った（3回とも） | - |

PR #37 のレビューの実測（このメモの作業ではない。PR #37 のコメント）: E1〜E3 を Linux と macOS で再現した。relay の役が hub を起動した直後に SIGKILL で死んでも、hub が lock を持ち続けた。hub が持っている間に `hub.lock` を消すと、新しい relay が lock を取れた（§5.1 の決まりの根拠）。2回目のレビュー（直しの差分のレビュー）では、子に fd 3 で渡した記述の `flock(LOCK_EX|LOCK_NB)` は、親が lock を持つのと同じ記述なら通り、同じファイルの別の記述なら `EWOULDBLOCK`、関係のない lock されていないファイルなら通った（Linux と macOS。§3.4 の `--lock-fd` の検査の根拠）。また、keep-alive を切ると hub の 503 が `EPIPE` に化けることを、Linux と macOS で再現した（16 KiB と 300 KiB、各 20 回。keep-alive なら 20/20 で 503）。

Q5a（PR #62）の F1 の実測（このメモの作業ではない。PR #62 の本文の F1。2026-12-07。§5.3）:
- オーケストレーターが、macOS の `--race -test.count=10` の実行で、`TestRelayHostSequence/exec/socket/2025-06-18` の id 2 が 0.14 秒で `hub_unavailable` を受けたのを1回見た。
- 再現: `scripts/test-darwin.sh --race ./internal/cli -- -test.run TestRelayHostSequence -test.count=100` で、400 の subtest のうち 9 が失敗した。どれも relay が「cannot list the open descriptors of the relay to start the hub (system error 9)」を書いていた（KindPrecondition）。
- 使い捨ての確かめ（macOS。8 つの goroutine がファイルを開いて閉じる間に、一覧を 20000 回）: `os.ReadDir("/dev/fd")` は 14608 回、「bad file descriptor」で失敗した。`Open` と `Readdirnames(-1)` は 0 回。
- 回帰のテスト `TestCloseOnExecWhileClosing`（8 つの goroutine の間に `closeOnExec` を 2000 回。時間でなく回数で数える）: macOS で、直す前は 2000 回のうち 1490 回が失敗した（「fstatat /dev/fd: bad file descriptor」）。直した後は通る。Linux は、どちらでも通る。
- 直した後の同じ 100 回の実行: 400 の subtest がすべて通った。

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


