# M2: exec の upstream の listener の持ち主の確認（D53）の設計メモ

README §10 の D53（2026-12-01。ユーザーの決定）を実装するための基準。exec 方式の upstream の port の窓（README §7 の「exec 方式の port」）を、listener の持ち主の確認で閉じる。M2 の最初の PR（§9 の分け方では、続けて入れる2本の O1、O2。CI の検査を足す O0 は別に置く）になる。`docs/design/m1-hub.md`（以下「M1 のメモ」）と同じく、実装のワーカーとレビュー役は、§5 の宣言と規則を package 間の契約として扱う。

- 改訂: 2026-12-05。**ユーザーの決定（2026-12-05。§10.1）を入れた。** 判断点 1〜8 は、すべて推奨の選択肢に決まった（7 は (e)）。本文を決まった側に確定し、選ばなかった選択肢は §10.5（採らなかった案）に移した。主な変更: §7（upstream の子を `Setsid` で起動する形に確定。hub の `getsid` の確認、`RunOptions.AllowSharedSession`、`--allow-shared-session`、`session_*.go`、ready の行の `session_leader` は作らない）、§2（対応表の (B) を決定に）、§7.4 と §8.3（(e) のもとで J、G、G' を当て直すテストと、端末まわりのテスト）、§9（PR の分け方。CI の変更を O0 に分けた）、§10.3 と §10.3.1（口 (iii) と (iv) を採る。オーケストレーターの決め）、§10.4（README に入れる変更。決定済み）。PR #36 の3回目の確認の細部（§5.1 の (1) の、後始末に失敗したときの例外）を足した。冒頭の「§2 の宣言」を「§5 の宣言」に直した（宣言は §5 にある）。同じ日に、決定を入れた差分のレビュー（PR #36 のコメント）を受けて直した: README を直す PR を R にし、W0 を O0 → O1 → O2 にそろえた（オーケストレーターの決め。§10.1.3）。`processGroup` の comment の直し方（§7.1）、D-OC1、D-OC4、D-OC7 の書き方、端末の手動の確認の既定を O2 に（§7.4）、§8.4 の別 uid のテストを O1 に（印つき）、細部。続けて、その直しの再レビューを受けて、取り決めの第2版（lock を扱う手順、W0 の書き方、§11-10 を閉じないこと）に合わせ、端末の手動の確認をユーザーに伝えた時期の書き方を直した。さらに、Codex のレビュー（PR #36 のコメント。作者が1点ずつ確かめた）を受けて、D-OC1 の実測の書き方、§8.3 の S1 と S4 の子の役、§8.4（別 uid の必須の組、macOS の手動の確認の期待値）、O1 の着手と merge の書き分けと freebsd の vet を直した。
- 改訂: 2026-12-04。PR #36 のレビュー（PR のコメント）の指摘を反映した（作者の文脈が大きくなったので、別のワーカーが引き継いだ）。主な変更: 判断点 7 に、upstream の子を `Setsid` で起動する案 (e) を足した（§7）。latch による自己停止と `Err` の契約（§5.1、§6.2）。pid の使い回しへの直し（§3.2.1、§3.3.5）。relay のメモ（PR #37）の要求への返事（§10.3.1）。
- 作成: 2026-12-04。前提は README §3、§4.2、§5.2、§6.2、§6.3、§7、§8、§10（D21、D26、D28、D30、D33、D34、D37、D43〜D53）、§12 の M2、§14、§15、調査メモ `docs/investigation/m1-port-window.md`（以下「調査メモ」）とそのレビュー3つ（PR #33 のコメント）、運転中の窓の実測（PR #32 の最後のコメント）、PoC の原本（scratchpad。§11 の付記）、M1 のメモ、main のコード（`5324d30`）。
- **範囲:** hub と upstream の側（確認の仕組み、どこで確かめるか、失敗したときに hub が何を返し、どう終わるか）。relay の側（hub の起動、再利用、失敗の見せ方）は、もう1本の設計メモ `docs/design/m2-relay.md` が決める。2本の取り決めは §1.2、relay のメモへの要求は §10.3。
- **README は、このメモの PR では変えない。** 決定を受けて README に入れる変更は §10.4 に並べる（R、O0、O2 が入れる。R は §10.1.3）。
- 印: **【実測】** はこのメモの最初の作業で動かして確かめたこと（条件は §11.1）。**【改訂の実測】** は改訂の作業で動かして確かめたこと（条件は §11.1）。**【調査の実測】** は調査メモの作者の実測、**【レビューの実測】** は調査メモのレビュー役の実測（どちらも、もとの節を添える）。**【PR #36 のレビューの実測】** はこのメモのレビュー役の実測（PR #36 のコメント）。**【PR #36 のレビュー（2回目）の実測】** は改訂版の再レビューの役の実測。**【読んだ】** はコードや文書を読んだだけ。**【推測】** は確かめていないこと。**(A)** は決まっていること（D53、または合意済みの方針の範囲内でこのメモが決めたこと）、**決定** はユーザーが 2026-12-05 に決めたこと（§10.1 の判断点の番号を添える。前の版の **(B)**（ユーザーの判断が要る）は、すべて決定になった）、**(C)** は実装の後か M4 でないと確かめられないこと。
- 節の並び: §1 範囲と前提、§2 対応表、§3 確認の仕組み（OS ごと、自己試験、試作の実測、時点と費用）、§4 upstream の規則と config、§5 契約（宣言、終了コード、code とログ、docker）、§6 失敗したときの振る舞い、§7 upstream の子の session（判断点 7 = (e)）、§8 テスト、§9 PR の分け方、§10 ユーザーの決定・このメモが決めたこと・relay のメモへの要求・README に入れる変更・採らなかった案、§11 未確認と申し送り。
- **組んだ形（調査メモの A1b'）は、まだ製品のどこにも実装されていない。** このメモの作業で、A1b' の部品を1つの小さな試作（コミットしていない）に組み、テストのプロセスの中の listener で、G、G'、隙 A、DoS の行、自己試験、バッファの不足を当てた（§3.6、§11.1）。hub の流れ（`StartExec`、`hub.Server` の transport、`hub.Run`）には組んでいない。S1〜S4、R1〜R3 は、このメモの作業では当て直していない（調査の実測を引く）。J は、改訂の作業で、子を `Setpgid` で起動した形と `Setsid` で起動した形を、`setpgid` の成否だけで当てた（§7.2。確認の仕組みとは組んでいない）。**「閉じる」は、部品と試作の実測からの見込みで、組んだ後に当て直す。** (e) のもとで、場面 J、G、G' を当て直すのは O1 と O2 のテスト（§7.4、§8.3）。
- **判断点 7 は (e) に決まった（§10.1）。** 前の版で「7 が (a) なら／(e) なら」と書き分けていた箇所は、すべて (e) の側に確定した。(a)〜(c) の側で要った仕組み（hub の `getsid` の確認など）と、その理由は §10.5.7 に移した。

## 1. 範囲と前提

### 1.1 D53 の文面（変えない。広げない）

README §10 の D53 の「判断」の欄から、決まっていることだけを抜く（全文は README）:

- exec 方式の port の窓を、listener の持ち主の確認で閉じる（調査メモの案 X、A1b'）。hub は、upstream の port で listen しているものが、hub が起動した upstream の process group のものかを OS に問い合わせる（ready のときと、接続を張るたび）。
- D28 で受け入れた線を、「別のユーザー」と「hub の session の外の同じユーザー」まで引き上げる。hub の session の中（hub が session leader なら、hub の子孫）は守りの外。
- 実装は M2 の最初の PR。M2 の設計で、前提（relay が hub を session leader として起動する）と細部（前景で動かす hub の扱い、起動のときと運転中に確認が失敗したときの振る舞い、macOS の手段、upstream に課す規則、exec での注入を opt-in にする手を併せるか。調査メモ §9 の判断点 1、3〜6、9）を決める。
- 実装が入るまでは、D28 の受け入れのまま。
- docker 方式には、この確認はそのままでは効かない見込みで、本物の Docker での確認（M4）まで未確認のまま（docker の窓への手は、決めていない）。

**この節は D53 の写しで、文面は変えない。** ただし、そのうちの「前提（relay が hub を session leader として起動する）」と「hub の session の中（hub が session leader なら、hub の子孫）は守りの外」の2つは、判断点 7 = (e)（§10.1）で置き換わる: 確認の前提ではなくなり、守りの外は upstream の子孫に縮む（§1.3、§7、§10.4 の D-OC4）。

### 1.2 もう1本のメモ（`docs/design/m2-relay.md`）との取り決め

- relay は、hub を session leader として（`setsid`）起動する。やり方と理由（切り離し）は relay のメモが決める（relay のメモ §5.3）。**これは持ち主の確認の前提ではない**（判断点 7 = (e)）。hub は upstream の子を子だけの session で起動する（§7.1）ので、確認は hub がどう起動されたか（relay から、前景のシェルから、テストから）に依らない。D53 の「前提」の文は、README §10 に足す判断（§10.4 の D-OC4）で置き換える。
- 持ち主の確認が失敗したことは、(i) hub の終了コード、(ii) `X-Relay-Error` の code、(iii) hub のログ、で relay に伝わる。relay は、理由を知らなくても正しく振る舞う作りにする（知らない code は hub の失敗として扱う。README §12 の M2）。運転中の確認の失敗で止まった hub の後に、relay が起動し直さずに終わるための印は、(iii) のログの固定の行（§6.3 の 4。2本の間の契約。口 (iii)。§10.3.1）。
- **relay の側の振る舞い（hub を起動し直すか、host にどう見せるか）は、このメモの範囲の外。** このメモは、hub が何を返し、どう終わるかまでを決める。relay に求めたいことは §10.3。

### 1.3 守る相手と、守りの外（判断点 7 = (e) のもと。守りの外は D53 より狭い）

| 相手 | この確認で | 根拠 |
|---|---|---|
| 別のユーザー | 閉じる見込み | 確認は自分の group だけを読み、相手のソケットを見る必要がない。Linux は子が root、相手がふつうのユーザーの組だけを試した【レビューの実測。調査メモ §5.1.2】。macOS の別のユーザーは確かめていない（C。§11.2） |
| 同じユーザーで、hub の session の外 | 閉じる見込み | 別の session からの `setpgid` は `EPERM`【調査の実測・レビューの実測。調査メモ §5.1.3】。`SO_REUSEPORT` を使う形（G、G'）は、§3.4 の規則と試しの bind で断る【実測。§3.6】 |
| hub の session の中で、upstream の子孫でないもの（`op`、docker の CLI。前景の hub なら、同じ端末のほかの job も） | **閉じる見込み**（D53 では守りの外。(e) で守る相手に入る） | 子の group は子だけの session にあり、ほかの session からの `setpgid` は `EPERM`【改訂の実測・PR #36 のレビューの実測。§7.2】。確認の仕組みと組んだ形は O1 のテストで当てる（§7.4、§8.3 の J の行） |
| upstream の子孫（upstream 自身が起動したプロセス） | **守りの外** | 子の session の中から、子の group に入れる【改訂の実測。§7.2】。upstream 自身は、注入した `Authorization` を毎回受け取っているので、子孫が新しく得るものはない（D53 の見立て）。効くのは起動の窓だけ（調査メモ §4 の注5）。O1 のテストで、守りの外であることを記録する（§8.3 の J（子孫）） |
| 偶然の衝突（同じユーザーの別の hub など） | 閉じる見込み | 別の session のプロセスは group に入れず、確認が断る |
| 同じユーザーのほかの手 | 閉じない | 調査メモ §5.1.3 の「直した形でも残るもの」。この確認の範囲の外。port に効く例: hub のメモリを読む。Linux で ptrace か `pidfd_getfd` が許される設定なら、子の listener の fd を写して `accept` する（確認は、子の listener がそこにあるので通る）【読んだ: PR #36 のレビュー。試していない】 |
| root（同じ機械の管理者） | 閉じない | `CAP_NET_ADMIN`、eBPF の `sk_lookup`、pf などで接続の行き先を変えられる。この確認の範囲の外【読んだ: PR #36 のレビュー。試していない】 |

## 2. 対応表

調査メモ §9 の判断点 1〜9、§5.1.4 の直し方の表の各行、§10 の未確認のこと、README §12 の M2 の該当の項目を1行ずつ並べた。(A) 決まっている、**決定** ユーザーが 2026-12-05 に決めた（§10.1 の判断点の番号。前の版の (B)）、(C) 実装の後か M4 でないと確かめられない。

### 2.1 調査メモ §9 の判断点

| # | 項目 | 区分 | 中身 |
|---|---|---|---|
| 1 | D28 の線をどこまで引き上げるか | (A) | D53: 別のユーザーと、hub の session の外の同じユーザーまで。判断点 7 = (e) で、hub の session の中で upstream の子孫でないもの（`op` など）も守る相手に入る（§1.3） |
| 2 | 採る手 | (A) | D53: 案 X（A1b'） |
| 3 | 起動のときの確認が失敗したら | 決定（1） | 止まるだけ（判断点 1 = (a)。終了コード 2。§5.3、§6.1）。自己試験は入れる（§3.5。これは (A)） |
| 4 | 運転中に確認が失敗したら | 決定（2、3） | 以後の dial を断り（latch）、upstream を止め、hub も止まる（判断点 2 = (a)）。hub は運転中の終了と同じ経路で終わり、終了コードは 3 の意味を広げる（判断点 3 = (a)）。§5.3、§6.2 |
| 5 | macOS の手段 | 決定（4） | libproc を cgo なしで呼ぶ（判断点 4 = (a)。§3.3。amd64 のビルド、vet、lint は【実測】で通った） |
| 6 | upstream に課す規則 | 決定（5） | `127.0.0.1` ちょうど、`SO_REUSEPORT` なし、確かめは接続のたび（判断点 5 = (a)。Linux は試しの bind を、ready と、接続ごとの張る前と張った後の確認で）。hub が起動した process group の中で listen すること（R3）は D53 の規則（§3.4） |
| 7 | docker との組 | (A) | D53: docker の窓への手は決めない。この確認は exec だけ（§5.5） |
| 8 | 入れる時期 | (A) | D53: M2 の最初の PR。O1、O2 の2本に分け、CI の検査は O0 に分ける（§9。オーケストレーターの判断で足りる見立て） |
| 9 | A7（exec での注入を opt-in に） | 決定（6） | 入れない（判断点 6 = (a)） |

### 2.2 調査メモ §5.1.4 の直し方の表

| 行 | 区分 | このメモでの扱い |
|---|---|---|
| J（同じ session の相手が group に入る） | 決定（7） | upstream の子を子だけの session（`Setsid`）で起動する（判断点 7 = (e)。§7.1）。hub が session leader かは確かめない。確認の仕組みと組んだ形は O1 のテストで当てる（§7.4、§8.3）。前の版は (B) 7（確かめ方そのものが 7 の答えで変わったため） |
| G（Linux で子の `SO_REUSEPORT`） | 決定（5） | ready のときに試しの bind（§3.2.4）。部品は【調査の実測】、試作で【実測】 |
| G'（ready の後に `SO_REUSEPORT`） | 決定（5） | Linux は接続ごとに試しの bind（1回 約 2µs【実測】）。張る前と張った後の両方に入れることは (A)（§10.2）。macOS は再確認で `soi_options`（【実測】） |
| Linux の「行がちょうど1つ」の DoS | (A) | 数える行を、`127.0.0.1` への接続を受けうるものに絞る（§3.2.2）。規則を緩めず、漏れを作らない（試作で【実測】） |
| macOS のバッファの不足 | (A) | いっぱいなら大きくしてやり直す。上限を超えたら断る（§3.3.3。【実測】） |
| 自己試験 | (A) | secret の解決の前に行い、失敗は終了コード 1（§3.5） |
| macOS の生の trap | 決定（4） | 使わない（libproc。判断点 4 = (a)）。`SYS_PROC_INFO` の番号は非公開 |

### 2.3 調査メモ §10 の未確認のこと

| 項目 | 区分 | いつ、どう確かめるか |
|---|---|---|
| docker の全部（起動の窓の前提、運転中の窓、host の port の持ち主、bind mount） | (C) | M4。README §12 の M4 の項目のまま。このメモは docker に手を入れない |
| hub が MCP host の sandbox の中で `/proc`、`proc_info` を読めるか | (C) | M4（host から relay と hub を動かす回）。読めなければ自己試験が失敗し、exec の hub は終了コード 1 で起動を断る（§3.5）。`docs/manual-test.md` に1項目足す（O2。§10.4） |
| macOS で他人のソケットが見えないのが OS か sandbox か | (C) | この確認は自分の group しか読まないので、判断には効かない。調べるなら M4 の手動の確認 |
| macOS の amd64 とほかの版での offset、別のユーザーとの共存 | (C) | amd64 はビルドと vet と lint まで【実測】（実行はできない）。offset は自己試験が毎回確かめる（§3.5）。別のユーザーは手動（§8.4） |
| 本物の github-mcp-server を exec で起動して確認が通ること | (C) | M4（exec の E2E）か、`--network none` の写しで。`--listen-host 127.0.0.1` が要る（§4.3） |
| A1b' の組み込みと場面の当て直し | (C) | 実装の PR のテスト（§7.4、§8.3 の表）。部品の試作は【実測】（§3.6） |
| G' はレビュー役だけが実測 | (A)（済み） | このメモの試作で、Linux と macOS の両方で再現した【実測。§3.6】 |
| A1d、A4、A6、A8 は PoC なし | (A) | 採らない（D53 は A1b'）。A1d は §3.7 で比べるだけ |
| Linux の `sock_diag` で費用を下げられるか | (C) | 実装の後に、費用が問題になれば（§3.7）。v1 は `/proc/self/net/tcp{,6}` |
| Linux の別 uid の組で、子がふつうのユーザーの場合 | (C) | §8.4。`dev` コンテナ（root）で、確認の側と子を同じふつうの uid、相手だけを別の uid にした、root のときだけ走るテスト（O1。書けなければ PR の本文に理由） |

### 2.4 README §12 の M2 の該当の項目

| 項目（README §12 の M2） | 区分 | 中身 |
|---|---|---|
| 「着手の前に」の、持ち主の確認の前提と細部を M2 の設計メモで決める | (A)＋決定 | このメモ。細部のうち方針に関わるものは、ユーザーが 2026-12-05 に決めた（§10.1）。前提（relay が hub を session leader として起動する）は、判断点 7 = (e) で、確認の前提ではなくなった（§1.2） |
| 「exec の upstream の listener の持ち主の確認（D53）。M2 の最初の PR」 | (A) | §9（O1、O2。CI の検査は O0） |
| macOS 固有の挙動は `scripts/test-darwin.sh` で確かめる。CI に macOS のランナーを足すかを検討する（D16） | 決定（8） | darwin の vet と lint を、CI の Linux のランナーと `check` に足す（判断点 8 = (a)。§8.5。PR は O0。§9）。macOS のランナーは、M2 では足さない（relay のメモの B5。ユーザーの決定は「足さない。課金が増えるため」。README §11-10 は閉じず、M5 の前にもう一度考える項目として残す。オーケストレーターの扱い。§10.1.3） |
| hub の終了を待つときの終了コードの読み方（D48） | (A) | 持ち主の確認は終了コードの意味を 1〜4 の中に収める（§5.3。運転中の失敗は 3 の意味を広げる。判断点 3 = (a)）。D48 の「1 以外の 0 でない終了で残りを探す」は変わらない |
| relay が hub の応答を読むときの決まり（知らない code は hub の失敗） | (A) | 新しい code `upstream_not_verified`（§5.4）は、この決まりのまま relay に届く |

### 2.5 PR #36 のレビューで足した項目

| 項目 | 区分 | 中身 |
|---|---|---|
| pid の使い回し（Find が group のプロセスを見つけてから fd を読むまで） | (A) | fd を読んだ後に、そのプロセスの pgid と開始時刻を読み直す。Find の最後に、子がまだ reap されていないことを見る（§3.2.1、§3.3.5） |
| latch による自己停止と `Err`（確認の失敗が終了コード 0 になりうる） | (A) | latch の自己停止は `Stop` の呼び出しに数えない（§5.1、§6.2） |
| `/proc/net/tcp` の読みの途中で表が変わる（行の重なり） | (A) | 同じ inode の行は1つに数える（§3.2.2、§3.2.3） |

集計（34 行）: (A) 15 行、決定 10 行、(A) と決定の両方 1 行（README §12 の「着手の前に」）、(C) 8 行。2026-12-04 の版（(A) 15、(B) 10、両方 1、(C) 8）から、行と区分の数は変えず、(B) の 10 行と、両方の 1 行の (B) を、決定（2026-12-05）に置き換えた。ユーザーが決めた判断点は、§10.1 の 8 つ（すべて推奨どおり。7 は (e)）。

## 3. 確認の仕組み

### 3.1 全体の形

```
StartExec ──▶ waitReady（いまのまま）──▶ ready の確認: Find(pgid=子の pid, port)
                                            ├ 通る → 見つけた listener を覚える（Linux: inode、macOS: pid と fd と soi_so）
                                            └ 断る → StageOwner。子を止めて戻る（PhaseUpstream、終了コード 2）
hub.Server の transport の DialContext:
   UpstreamDone を見る（いまのまま）──▶ Upstream.Dial(ctx):
        ① 固定の失敗（latch）が立っていれば、dial せずに失敗
        ② 張る前の確認: Recheck(覚えた listener) ＋（Linux）試しの bind
        ③ dial（127.0.0.1:port）
        ④ 張った後の確認: Recheck ＋（Linux）試しの bind
        ②か④で断ったら: 接続を閉じ、latch を立て、upstream を止め始める（判断点 2）
   → DialContext が戻るまで、要求のバイト列は1つも書かれない
```

- **トークンが書かれるのは、④を通った後だけ。** `http.Transport` は `DialContext` が返した接続に要求を書く（TLS はない）。④で断った接続は、相手が `accept` していても、何も書かずに閉じる【読んだ: go1.26.11 の `net/http/transport.go`。PoC の `newForwarder` が同じ形で場面を当てた。調査メモ §5.1.1】。
- **keep-alive の接続は、確認しない。** 確認を通って張った接続の相手は、張った時点で子の listener だった（④）。使い回すのは同じ相手で、新しい相手には届かない。子が接続を閉じれば、次の要求は新しく dial し、確認を通る【調査メモ §2、PR #32 のコメント。読んだ】。**ただし、latch の後は使い回さない**【(A)。O2 の実装で分かった（2026-12-06）。オーケストレーターの許可】: idle の接続を使う要求は `Dial` を呼ばないので、latch だけでは断られない。`hub.Server` は、自分の `DialContext` で `ErrUpstreamNotVerified` を見たら、idle の接続を閉じ、それ以後の `/mcp` の要求を入口で断る（§6.3 の 2）。
- **latch を確認の中に置く理由:** `http.Transport` は、要求のために始めた dial が終わる前に idle の接続が空くと、要求をそちらに回し、終わった dial の**エラーを捨てる**（`dialConnFor` の `tryDeliver` が渡せなかったとき）【読んだ: go1.26.11 の `transport.go` の 1639 行から】。確認の失敗を `proxyError`（要求の失敗）で拾う作りでは、背景の dial の失敗が見えないことがある。確認の関数そのものが latch を立て、upstream を止め始めれば、どの dial で断っても確実に効く。

### 3.2 Linux

#### 3.2.1 読むもの

- `/proc/self/net/tcp` と `/proc/self/net/tcp6`（`/proc/net` は `/proc/self/net` への symlink。hub の network namespace の表を読む。hub が dial するのも同じ namespace なので、表と dial は食い違わない）。`tcp6` がない（IPv6 なしの kernel）ときは、`tcp` だけ。
- 子の process group のプロセス: `/proc/<pid>/stat` の pgrp の欄（`internal/upstream/exec.go` の `parseProcStat` をそのまま使う）。
- それぞれの `/proc/<pid>/fd/*` の `readlink` が `socket:[<inode>]` か。
- **pid の使い回しへの直し（(A)。PR #36 のレビューの必須 3）:**
  - 隙: Find は、`/proc/*/stat` で group のプロセスを見つけてから、`/proc/<pid>/fd` を読む。その間に、group のメンバー（子でないもの。孫など）が終わり、その pid が session の外の相手に割り当てられると、相手の fd が「group のプロセスの fd」として読まれ、相手の listener の inode と合えば Find が通る（理論上。作ってはいない。pid を狙って得るのは難しい）。子が reap された後は、pgid の番号そのものを相手が自分の group の番号にできる。
  - 直し: (1) プロセスごとに、fd を読む前の stat の pgrp（5 番目の欄）と starttime（22 番目の欄）を覚え、fd を読んだ後に stat を読み直し、pgrp が子の pid のままで、starttime が同じときだけ、その fd を数える。違えば、そのプロセスは数えない（終わったか、group を出た。listener がそこにしかなければ、断る）。(2) Find の最後に、子がまだ reap されていないこと（`processGroup.reaped()` が false）を確かめる。reap されていなければ、子の pid（＝ pgid の番号）は、ほかのプロセスに割り当てられない。
  - 【改訂の実測】`dev` コンテナで、starttime の欄は、同じプロセスを2回読んで同じ値。テストのプロセスと、その直後に起動した子が同じ値（784889）になった。単位は clock tick（ふつう 10ms）で、同じ tick の中で pid が一回りして使い回されれば starttime では見分けられないが、pgrp の読み直しだけでも閉じる見込み（§11.2）。
  - Recheck（inode を見るだけ。pid を読まない）には、この隙はない。
- **読まないもの:** `/proc/<pid>/comm`、`cmdline`、`environ`（相手が決められるバイト列。D34 の考え方で、ログに出す誘惑を作らない）。

#### 3.2.2 行の絞り方（DoS への直し）

- LISTEN（状態 `0A`）で、local port が upstream の port の行のうち、**`127.0.0.1:port` への接続を受けうる行**だけを「候補」として数える:
  - `tcp` の行で、local address が `127.0.0.1` か `0.0.0.0`。
  - `tcp6` の行で、local address が v4-mapped の `::ffff:127.0.0.1` か `::ffff:0.0.0.0`。
  - `tcp6` の `::`（`[::]`）の行は数えない。`/proc` は `IPV6_V6ONLY` を出さないが、dual-stack の `[::]` は、子の `127.0.0.1` と並べない（同じ uid でも別の uid でも `EADDRINUSE`。順番を問わない）【レビューの実測。調査メモ §5.1.2 の共存の表】。並べるのは v6only の `[::]` だけで、それは `127.0.0.1` への接続を受けない（0/40）。
  - `127.0.0.2` などほかの番地の行は、`127.0.0.1` への接続を受けないので数えない。
  - **同じ inode の行は1つに数える**（(A)。PR #36 のレビューの推奨 9）。`/proc/net/tcp` は seq_file で、読みの途中で表が変わると、行が重なったり抜けたりしうる【読んだ: PR #36 のレビュー（seq_file の一般の振る舞い）。試していない】。重なった行を2つと数えると、「候補が2つ」で断り、判断点 2 の (a) では hub が止まる。抜けは漏れにならない: 子の `127.0.0.1` の隣に並べられるのは、数えない v6only の `[::]` と、試しの bind が捕まえる `SO_REUSEPORT` だけ（§3.2.4、調査メモ §5.1.2）。読みは `os.ReadFile`（EOF まで繰り返して読む）で、1回の確認で1度だけ読む。同じ inode で中身の違う行が重なったときは、どちらが今の行か分からないので、読めない（`unreadable`）として断る。候補の inode を持つ行が、候補でない形（別の port、番地、state）で出たときも同じ（オーケストレーターの許可（2026-12-06）。PR #46 の Codex の確認の 2）（(A)。O1 の実装で分かった（2026-12-06）。オーケストレーターの許可。PR #46 の Codex のレビュー (7)）。
    - **注: 実装の後に分かったこと（2026-12-09。PR #83）。** 表を分けて読む間に、同じ port の別の listener（`SO_REUSEPORT` で隣に並んだ相手）が閉じると、子の行が抜けることがある。そのとき、候補は相手の行の1つだけに見え、張った後の確認は `changed` で断る（実際には、子の listener は残っていて、相手が閉じる途中）。断ることと、トークンが届かないことは変わらない（空でない理由は、どれも同じ道で接続を閉じて latch する）。理由の分類だけが、実際の状態と違いうる。製品のコードは変えない（オーケストレーターの決め）。
      - 【実測: Linux の `dev` コンテナ。一時的なテスト（コミットしていない）】owner の hook の `readFile` を、表を 150 バイトずつ読み、相手の行を読んだ直後に相手の listener を閉じる形に差し替えると、`recheckListener` は 200/200 で `changed` を返した。
      - 【推測。確かめていない】抜ける仕組みは、カーネルの一般の振る舞いについての理解による: 2回目以降の読みは、listener の hash の bucket の中の位置から再開し、`SO_REUSEPORT` の組では、後から listen した IPv4 の相手が bucket の先頭（子の行のすぐ前）に入る。カーネルのソースは読んでいない。上の 200/200 と合う、まで。
      - main の CI で一度だけ起きた `TestOwnerSceneGLateHook` の失敗（理由が `changed`）は、再現できていない（直す前の形で、Linux の 300 回は通った）。「確認が表を読む最中に相手が閉じた」は、もっともらしい説明で、CI での順そのものは確かめていない（確かめたのは、決めた時点で閉じれば `changed` を作れること（上の 200/200）と、`Serve` を遅らせると直す前は `other_listener` になること（50/50）まで）。相手が `afterDial` の後も開いていうる候補は、少なくとも2つある: `http.Server.Close` の時点で `Serve` の goroutine がまだ listener を登録しておらず、後で `Serve` が閉じる道と、並行するテストが fork したプロセスが listener の写しを exec まで持つ道。テストは、この2つを塞いだ（§8.3 の「G'（hook）」の行の注）。
- **ready の確認（Find）:** 候補が**ちょうど1つ**で、その番地が `127.0.0.1` で、その inode を子の group のどれかのプロセスの fd が指していて（pid の使い回しの直しを通ったものだけ。§3.2.1）、**その行の uid が hub の実効 uid と同じで**、試しの bind（§3.2.4）が `EADDRINUSE`。最後に、子がまだ reap されていない。
- **再確認（Recheck）:** 候補がちょうど1つで、inode が ready のときに覚えたもので、行の uid が hub の実効 uid と同じ。さらに試しの bind が `EADDRINUSE`（張る前と張った後の両方。§3.6 の注）。
- **行の uid の一致**（(A)。O1 の実装で分かった（2026-12-06）。オーケストレーターの許可。PR #46 の Codex のレビュー (1)）: `SO_REUSEPORT` で port を分け合えるのは、同じ実効 uid の socket だけ。試しの bind は hub の uid で行うので、group の中の listener の socket が別の uid のもの（子が setuid で uid を変えた、など）だと、相手が `SO_REUSEPORT` を立てていても試しは `EADDRINUSE` になり、その uid の別のプロセスは隣に並べられる。uid が違う行は、`unreadable` として断る。【実測: Linux の `dev` コンテナ（root）。uid 65534 の `SO_REUSEPORT` の listener に対して、root の試しの bind は `EADDRINUSE`（5/5）で、uid 65534 の2つ目の listener は bind できた（5/5）。このコンテナの root は別の uid の fd を読めず、group の照合で `no_listener` になったので、穴は組み合わせの `TestOwnerRowOtherUID`（行の uid だけを書き換える）で確かめた。直す前は Find が通った（3/3）】
- 【実測。§3.6】同じ uid で `[::]` の v6only を子の隣に並べると、LISTEN の行は 2 つになるが、絞った数え方では Find も Recheck も通った（調査メモの PoC の規則では、以後のすべての接続を断っていた）。

#### 3.2.3 読みの失敗

- **解析できない行は、飛ばさず、確認の失敗にする**（fail-closed。PoC の `listenRows` は飛ばしていた。調査メモ §5.1.4 の「Linux の解析の失敗は、断る方に倒す」）。使わない列も形を確かめる: 行の番号（`sl` の列の `N:`）が10進の数で、remote address が local address と同じ形（番地と port）であること（(A)。O1 の実装で分かった（2026-12-06）。オーケストレーターの許可。PR #46 の Codex のレビュー (7)）。**それより先の、判定に使わない列（queue、timer、再送の回数、timeout など）の中身は検証しない**: 確かめるのは、列の数と、判定に使う列（番地、port、state、uid、inode）。表はカーネルが書き、攻撃者は書けないので、使わない列を厳しく見ても守りは増えない。カーネルの版で書式が違うときに、正当な upstream を誤って断る危険だけが増える（オーケストレーターの許可（2026-12-06）。PR #46 の Codex の確認の 3）。
- `/proc/<pid>/stat` が消えた（`ENOENT`、`ESRCH`）プロセスは数えない（その間に終わった）。group のプロセスの `fd` が読めない（`EACCES`: 子が setuid で、dumpable でない、など）ときは、そのプロセスの fd は見えないので、listener が見つからず、断る（偽陽性。漏れではない）。
- `hidepid` のある `/proc` でも、自分と同じ uid のプロセスは見える【推測。§11.2】。子が別の uid になる（setuid）upstream は断られる。
- network namespace: 子が自分で別の namespace に移ると（特権が要る）、子の listener は hub の表に出ず、断る。

#### 3.2.4 試しの bind（`SO_REUSEPORT` の検出）

- hub が `AF_INET` の socket を作り、`SO_REUSEADDR` と `SO_REUSEPORT` を立てて、`127.0.0.1:port` に **bind だけ**を試す（`listen` しない）。すぐ閉じる。
- 結果の読み方: `EADDRINUSE` → 子は `SO_REUSEPORT` を立てていない（通る）。bind できた → `SO_REUSEPORT` を立てた listener がいる（か、何も listen していない）→ 断る。そのほかのエラー → 断る（分からない）。
- **試しの socket に `SO_REUSEADDR` も立てる**（(A)。O1 の実装で分かった（2026-12-06）。オーケストレーターの許可）。前の版は `SO_REUSEPORT` だけを立てていた。それでは、子が `SO_REUSEPORT` を立てる前に accept した接続を持ったまま、後から listener に `SO_REUSEPORT` を立てると、試しの bind はその接続（同じ port を持ち、`SO_REUSEPORT` がない）とぶつかって `EADDRINUSE` になり、Recheck が通った。一方で、同じ uid の相手は `SO_REUSEADDR` と `SO_REUSEPORT` の両方を立てれば、listen していない接続とはぶつからず、`SO_REUSEPORT` の listener と並べて bind できた（G' の穴。keep-alive の接続を持つ子で起きうる）【実測: Linux の `dev` コンテナ。前の版で、穴の場面のテスト（`TestOwnerLateReusePortWithAConnection`）の Recheck が 5/5 通った。相手の bind は 5/5 通った】。試しの socket を、相手が並べるのに使える旗と同じにすれば、相手が hub と同じ実効 uid で、同じ network namespace にいて、`127.0.0.1:port` に bind するときは、試しが bind できないなら相手も bind できない（(A)。PR #46 の Codex のレビュー (a)。条件の外: 別の uid は §3.2.2 の行の uid の一致で断り、別の namespace は hub の表に出ないので数えない。`[::]` の v6only は `127.0.0.1` への接続を受けない。§3.2.2）。直した版では、穴の場面の Recheck が `reuse_port` で断り（100/100）、ふつうの運転（子が `SO_REUSEPORT` なしで listen し、accept した接続と TIME_WAIT の接続を持つ）では、試しの bind は `EADDRINUSE` のままで、Find と Recheck が通った（100/100。`TestOwnerConnectionsHeld`）【実測: Linux の `dev` コンテナ、2026-12-06】。
- **順番: 行の確認を先、試しの bind を後。** 行の確認が「候補がちょうど1つで、覚えた inode」を確かめてからでないと、空いた port での試しの成功を `SO_REUSEPORT` と取り違える（どちらにしても断るので漏れではないが、理由の分類が狂う）。
- **試しの bind ができたときは、行を読み直す**（(A)。O1 の実装で分かった（2026-12-06）。オーケストレーターの許可）。行の確認と試しの bind の間に子の listener が閉じると、port に残った TIME_WAIT の接続と、`SO_REUSEADDR` つきの試しの socket は並べられるので、試しの bind ができ、それだけでは `SO_REUSEPORT` と読める（順番だけでは足りない）。読み直した行に覚えた inode がなければ、行の理由（`no_listener` など）を返す。どちらにしても断るので、変わるのは理由の分類だけ【実測: Linux の `dev` コンテナ。listener を閉じて TIME_WAIT の接続を残すと、試しの bind だけでは `reuse_port`、読み直しを入れると `no_listener`（100/100。`TestOwnerTrialBindAfterClose`）】。
- Linux では、bind だけの socket は接続を受けず、試しの間も接続は子に着いた【調査の実測・レビューの実測。調査メモ §5.1.4】。
- 費用: 1回 約 2µs（Linux、`dev` コンテナ、2000 回の平均）【実測】。接続ごとの張る前と張った後の確認に入れても、行の読み（約 0.5ms）に比べて無視できる。
- macOS では使わない（`soi_options` で見える。macOS では、試しの bind をしている間、接続が子に着かずに期限切れになる【調査の実測】）。

### 3.3 macOS

#### 3.3.1 手段（判断点 4 = (a)）

決定（2026-12-05）: libproc（`libSystem.B.dylib` の `proc_listpgrppids`、`proc_pidinfo`、`proc_pidfdinfo`）を **cgo なしで**呼ぶ形（`golang.org/x/sys/unix` と同じ trampoline の形）。比較は調査メモ §5.1.5。理由は、生の `SYS_PROC_INFO`（336）と call の番号（1、2、3）が公開のヘッダになく、番号が変わると別の syscall をポインタつきで呼びうること（fail-closed にならない）。libproc の関数名、flavor、構造体は、公開の `libproc.h`、`proc_info.h` にある。

#### 3.3.2 ファイルの構成

| ファイル | 中身 |
|---|---|
| `internal/upstream/owner_darwin.go` | `Find`、`Recheck`、構造体の offset の定数、`soi_options` の読み |
| `internal/upstream/libproc_darwin.go` | `//go:linkname syscallSyscall6 syscall.syscall6`、`//go:cgo_import_dynamic` の3行、trampoline の番地の変数、3つの薄い wrapper（arch を問わない） |
| `internal/upstream/libproc_darwin_arm64.s`、`libproc_darwin_amd64.s` | trampoline（`JMP libc_proc_xxx(SB)` と `GLOBL`／`DATA`。各 15 行。中身は2つで同じ綴り） |

- 【実測】この形（3つの関数）で、`GOOS=darwin` の `GOARCH=arm64` と `amd64` の両方で `go vet` が通り、`amd64` のテスト用バイナリが `go test -c` でできた（`CGO_ENABLED=0`）。`GOOS=darwin GOARCH=amd64 golangci-lint run`（リポジトリの `.golangci.yml`）は、`//go:linkname`、`//go:cgo_import_dynamic`、asm、`unsafe` の箇所に何も言わなかった（言ったのは試作の名前と errcheck だけ）。名前は revive の var-naming に合わせて下線なし（`syscallSyscall6`、`libcProcPidinfoTrampolineAddr`）にした（Go の名前を変えても asm の `·<名前>` を揃えれば通る【実測】）。
- 【実測】arm64 の Mac（macOS 27.2.1）で、race なしと `--race` の両方で動いた。amd64 は実行できない（C。§11.2）。
- 新しい依存はない。`go.mod` は変えない。`syscall.syscall6` は `//go:linkname` での外からの参照が許されている（Go 1.26.11 の `syscall_darwin.go` のコメント）【レビューの読んだ。調査メモ §5.1.5】。

#### 3.3.3 バッファと、黙って切れること

- `proc_pidinfo(pid, PROC_PIDLISTFDS, …)` は、バッファが足りないと、**エラーなしで、バッファの大きさだけ返す**（64 バイトで 64）【実測】。`proc_listpgrppids` は、件数を返し、バッファに入る件数で切る（4 バイトで 1、4096 バイトで 4）【実測】。
- 規則: 返った長さ（件数 × 4、または バイト数）が、バッファの大きさから1要素分を引いたものを超えたら、バッファを倍にしてやり直す。最初は 4 KiB、上限は 1 MiB（fd 約 13 万個、pid 約 26 万個分。それを超える group は、確認の失敗として断る）。【実測】最初のバッファを 64 バイトにし、自分のプロセスに 300 個の listener を開いた場面で、6 回やり直して自分の listener を見つけた。
- `proc_pidfdinfo(…, PROC_PIDFDSOCKETINFO, …)` は、返った長さが 792（`struct socket_fdinfo`）でなければ断る（小さいバッファは `ENOMEM`【調査の実測】。長さが違えば構造体が変わったとみなす）。

#### 3.3.4 失敗の向きと、errno が取れないこと

- **libproc の失敗は errno を返さない。** 失敗のとき libproc は 0 を返し、Go の `syscall.syscall6` は戻り値が -1 のときだけ errno を読むので、`err` は常に 0 になる【実測: 別のユーザー（pid 1）の fd の一覧、閉じた fd の socket の情報、ない group の一覧が、どれも 0 と errno 0】。そのため、「権限がない」「プロセスがない」「fd がない」を分けられない。**どれも 0（＝見つからない、または情報が短い）として断る**（fail-closed）。ログの理由は固定の語（§5.4）で、errno は出さない。
- 構造体の offset がずれたとき（OS の版が変わった）は、「listener が見つからない」か「情報の長さが違う」に倒れる（fail-closed）。ずれを「port を取られた」と取り違えないために、自己試験（§3.5）が毎回の起動で offset を確かめる。
- offset（arm64、macOS 27.2.1 で求め、公開のヘッダの並びと合う【調査の実測・レビューの読んだ】）: `soi_so` 0xa0、`soi_family` 0xb8、`soi_options` 0xbc、`soi_kind` 0x100、`insi_lport` 0x10c、`insi_vflag` 0x120、laddr の IPv4 0x144、`tcpsi_state` 0x158。

#### 3.3.5 判定

- ready の確認（Find）: 子の group のプロセスの、socket の fd の中に、TCP、LISTEN（`tcpsi_state` が 1 で `SO_ACCEPTCONN`）、`AF_INET`（`insi_vflag` の IPv4）、`127.0.0.1:port` のものがあり、`soi_options` に `SO_REUSEPORT`（0x200）がない。見つけたら (pid, fd, `soi_so`) と、そのプロセスの開始時刻を覚える。
- 再確認（Recheck）: 覚えた (pid, fd) の socket の情報を1回読み、`soi_so` が同じで、まだ上の条件（`SO_REUSEPORT` なしを含む）を満たす。その後に、そのプロセスの pgid と開始時刻を読み、覚えたものと同じことを確かめる（下の pid の使い回し）。【実測】G'（ready の後に子が `SO_REUSEPORT` を立てる）を、5/5 で断った（調査メモの PoC の再確認は 5/5 で通していた【レビューの実測】）。
- **pid の使い回し（(A)。PR #36 のレビューの必須 3）:** Linux と同じ形の隙がある（`proc_listpgrppids` で pid を得てから、`PROC_PIDLISTFDS` と `PROC_PIDFDSOCKETINFO` を読むまでの間に、メンバーが終わり、その pid を相手が得る。Recheck の (pid, fd) も同じ）。直し: プロセスごとに、fd を読む前と後に `proc_pidinfo(pid, PROC_PIDTBSDINFO)`（`struct proc_bsdinfo`。公開の `proc_info.h`）を読み、`pbi_pgid` が子の pid で、開始時刻（`pbi_start_tvsec`、`pbi_start_tvusec`）が同じときだけ数える。Find の最後に、子がまだ reap されていないことを見る（Linux と同じ）。呼ぶのは、すでに使う `proc_pidinfo` の flavor を1つ足すだけで、trampoline は増えない。
  - 【改訂の実測】arm64 の Mac（macOS 27.2.1）で、cgo なしの libproc から `PROC_PIDTBSDINFO`（3）を呼んだ: 返った長さは 136、`pbi_pid` は 0x0c、`pbi_ppid` は 0x10、`pbi_pgid` は 0x64（100）、`pbi_start_tvsec` は 0x78（120）、`pbi_start_tvusec` は 0x80（128）で、自分の pid、`getppid`、`getpgrp` と合い、開始時刻はテストの開始の約 0.3 秒前だった。`Setsid` で起動した子は `pbi_pgid` が子の pid で、2回読んだ開始時刻は同じ（µs まで）。reap した後の子と、別のユーザーの pid 1 は、長さ 0（errno 0。§3.3.4 のとおり理由は分けられない。どちらも断る側）。
  - 長さが 136 でなければ断る（§3.3.3 の `socket_fdinfo` と同じ考え）。offset は自己試験（§3.5）が毎回確かめる（hub 自身の pid と pgid が読めること）。
- **持ち主が複数のときは、開始時刻のいちばん古いプロセスを覚える**（(A)。O1 の実装で分かった（2026-12-06）。オーケストレーターの許可）。group のプロセスが fork した直後（exec か `setsid` の前）の子は、まだ同じ group にいて、親の fd を全部（close-on-exec のものも）写しで持つ。その間、同じ socket（同じ `soi_so`）が2つのプロセスに見える。Find がその一時の子の (pid, fd) を覚えると、その子が exec した後の Recheck は「変わった」で断る（漏れではないが、偽陽性で hub が止まる）。開始時刻の古い方は、fork した側（listener を作った側か、それに近い側）なので、それを覚える。【実測: macOS（`scripts/test-darwin.sh --race`、`-test.count=10`）。並行に子を起動するテストと一緒に流すと、自分の group で確かめるテストが、覚えた pid が別の（一時の）プロセスで、fd と `soi_so` は同じ、という形で落ちた。直す前は、listener を `ExtraFiles` で後から起動した子に渡す `TestOwnerOldestHolder` が 5/5 落ち（新しい方の pid を覚えた）、直した後は 20/20 通った】
  - **残る制約（PR #46 の Codex のレビュー (6)）:** 覚えた持ち主が listener を閉じるか終わっても、group のほかのプロセスが同じ socket を持ち続けて受けている場合（listener を継いだ worker の形）、Recheck は覚えた (pid, fd) で読むので「変わった」で断る。fail-closed（偽陽性で止まる）で、漏れではない。group の中で同じ `soi_so` を探し直すことはしない（`soi_so` はカーネルの番地で、閉じた後に別の socket が同じ値を得うるので、探し直すと同じものか分からない）。§3.4 の規則には足さず、§11.2 に挙げる。
- macOS では、子が `SO_REUSEPORT` なしで `127.0.0.1` に listen していれば、ほかのソケットは wildcard や v6only で並べても `127.0.0.1` への接続を受けない【レビューの実測。調査メモ §5.1.2】。行を数える必要はない。

### 3.4 upstream に課す規則（判断点 5 = (a)。R3 は D53）

- **(R1) `127.0.0.1` ちょうど**（`AF_INET` の `127.0.0.1`）に listen する。`0.0.0.0`、`[::]`、`[::1]`、`localhost` の名前解決に任せる形は断られる。両方の OS で揃える（Linux では wildcard を許しても漏れにはならないが、macOS では wildcard の子の隣に同じユーザーが `127.0.0.1` で並べるので、規則を OS で分けない）。
- **(R2) `SO_REUSEPORT` を立てない**（ready の後に立てることも含む）。
- **(R3) hub が起動した process group の中で listen する**（子自身か、group を出ない子孫）。`setsid` や `setpgid` で group を出て daemon になる upstream は断られる。子は session leader なので（判断点 7 = (e)。§7.1）、子自身は `setsid` も `setpgid` もできない（`EPERM`。`setpgid` は【改訂の実測】、`setsid` は group leader が呼ぶと `EPERM`【読んだ: POSIX の記憶】）。子孫は group を出られ、出た後に listen すれば断られる。
- 守らない upstream は、起動のとき（R1〜R3）か、運転中（R2 を後から破った場合）に断られる。どれも fail-loud で、漏れではない。
- config の検証では確かめられない（hub は `args` を読まない。D49 と同じ理由）。規則は README §5.2 と、起動の失敗のエラーの固定の案内（§5.4）で知らせる。

### 3.5 起動時の自己試験（A）

- **何を:** hub 自身のプロセスで、`127.0.0.1:0` に3つの listener を作る（2つは素、1つは `SO_REUSEPORT` つき。2つ目の素の listener は、下の「同じものと分かる値」のため。(A)。O1 の実装で分かった（2026-12-06）。オーケストレーターの許可）。hub 自身の process group を相手に Find をかけ、(a) 素の listener が見つかり、Recheck（張った後の形。Linux は試しの bind も）が通ること、(b) `SO_REUSEPORT` つきの listener が `SO_REUSEPORT` の理由で断られること、(c) どちらでもない port（素の listener を閉じた後の port）が「listener がない」で断られること、を確かめる。作った listener は閉じる。Find の中の pid の使い回しの直し（§3.2.1、§3.3.5）も同じ経路を通るので、Linux の stat の欄と macOS の `proc_bsdinfo` の offset も、ここで確かめられる。自己試験の Find には「子がまだ reap されていない」の確かめはない（相手は hub 自身の group で、子ではない）。
- **同じものと分かる値かも確かめる**（(A)。O1 の実装で分かった（2026-12-06）。オーケストレーターの許可。PR #46 の Codex のレビュー (4)）: offset がずれても、読んだ値がたまたま0でなく、範囲に入ることがある（macOS で `soi_so` の位置に別の欄、開始時刻の位置に pgid を読む、など）。素の listener をもう1つ作って Find をかけ、2つの listener の覚えた値が、どちらも0でなく、互いに違うこと（macOS は `soi_so`、Linux は inode）と、macOS の開始時刻が今より前の妥当な範囲にあることを確かめる。【実測: macOS。offset のずれを模した2つの場合（`soi_so` に family の値、開始時刻に pgid の値）は、直す前は自己試験が通り、直した後は断った（3/3）】
- **自己試験の間は、hub は子を起動しない**（(A)。同上）: hub が自己試験の間に fork すると、fork した直後の子が hub の group にいて listener の写しを持つので（§3.3.5）、(c) の「閉じた後の port」に listener が見え、自己試験が偽って失敗する。`prepare` は何も実行しないので、いまの hub では起きない【読んだ: `internal/hub/run.go` の `prepare`】。`CheckOwnerSupport` の doc comment に書いた。
- **何が分かるか:** 確認の仕組みそのもの（Linux の `/proc` の形、macOS の libproc と offset、`soi_options` の旗の位置、試しの bind）が、この OS とこの環境（sandbox を含む）で働くこと。これが通った後の Find の失敗は、「確認が壊れた」ではなく「子の listener でない」と読める（調査メモ §5.1.4）。
- **いつ:** `hub.Run` の手順 2（`prepare`。何も実行しない検査の集まり）で、exec のときだけ。**secret の解決（1Password の承認）より前**。失敗は `PhasePrecondition`（終了コード 1。「何も起動していない」のまま正しい）で、ほかの前提の問題と一緒に集めて返す。
- 費用: Linux 約 0.5ms、macOS 約 15µs（1回の Find の実測【実測】。自己試験は Find 3回ほど）。
- 【実測】試作で (a)〜(c) を Linux と macOS の両方で確かめた（§3.6）。
- hub 自身の group を読むので、前景の hub では、hub の group（シェルの job）を、session leader の hub では hub 自身の group を読む。どちらも同じユーザーのプロセスだけ。

### 3.6 試作での実測（このメモの作業。部品を組んだ形。hub の流れには組んでいない）

worktree の一時フォルダに `ownerproto` の package を作り（コミットしていない。終わった後に消した）、§3.2〜§3.5 の形（Linux の行の絞り方と厳しい解析と試しの bind、macOS の libproc 3関数と `soi_options` の再確認とバッファのやり直し、session leader の確かめ方）を書いて、テストのプロセスの中の listener（自分の process group で確かめる。調査メモの `TestPerf`、レビュー役の `TestRVGap` と同じ作り）で当てた。Linux は `dev` コンテナ（arm64、root）、macOS は `scripts/test-darwin.sh`（macOS 27.2.1、arm64）。

| 場面 | Linux | macOS |
|---|---|---|
| 自己試験 (a)〜(c) | 3つとも期待どおり（Find 約 0.5ms） | 3つとも期待どおり（Find 約 13µs） |
| session leader の確かめ方（判断点 7 = (e) で、製品では使わない。記録として残す。§10.5.7） | テストのプロセスは leader でない。`Setsid` で起動した子は leader（`SYS_GETSID` の `RawSyscall`） | 同じ（`syscall.Getsid`） |
| DoS の行（同じ uid の `[::]` v6only を子の隣に） | 並べた。LISTEN の行は 2。絞った数え方で Find と Recheck は通った | 並べた。Find と Recheck は通った |
| G'（Find の後に子が `SO_REUSEPORT` を立て、相手が `SO_REUSEPORT` で bind） | 5/5: 相手が listen している間の Recheck は「別の listener」で断った。相手が閉じた後（G の当て逃げの形）は、試しの bind なしの Recheck は**通り**、試しの bind つきは断った | 5/5: Recheck は `SO_REUSEPORT` で断った（相手が閉じた後も） |
| G'＋当て逃げを transport ごと（hook で決定的に。張る前の確認の後に子が立て、相手が bind、accept、張った後の確認の前に閉じる。20 回） | トークンが相手に届いたのは 0。張った後の確認が 20/20 断った | 0。張った後の確認が 20/20 断った |
| G' の競争（hook なし。子は Find の後に立てる。相手は bind・300µs 受ける・閉じる、を 3 秒繰り返す。keep-alive なし） | 4573 件。相手が受けた接続 0、届いた 0。全件を張る前の確認（試しの bind）が断った（dial に進まなかったので、張った後の確認はこの場面では一度も働いていない） | 485989 件。相手が受けた接続 0、届いた 0。全件を張る前の確認が断った（同じく、張った後の確認は働いていない） |
| 隙 A（Find の後に子が閉じ、相手が `127.0.0.1:port` を取る） | Recheck は「別の listener」で断った | 同じ |
| バッファ（§3.3.3） | — | 64 バイトで黙って切れた。やり直しで 300 listener の中から見つけた（6 回） |
| libproc の errno（§3.3.4） | — | 失敗が 0 と errno 0 で返る |
| 費用（1回。2000 回の平均） | 試しの bind 2.1〜2.3µs、Recheck 約 0.49ms（試しの bind の有無で差なし）、素の dial 30µs | 試しの bind 6µs（macOS では使わない）、Recheck 約 1µs、素の dial 53µs |

- **張る前の試しの bind:** 試作は、張る前の確認でも試しの bind を行った（G' の競争で、それが全件を断った）。製品では、張る前の確認にも入れる（費用が小さく、相手に接続を受けさせる前に断れる）。調査メモの推奨（張った後で）より1つ多い。**区分は (A)**（§10.2）: 判断点 5 が問うたのは「接続ごとに試すか（G' を閉じるか）」で、ユーザーは「確かめは、接続のたびに行う」に決めた（判断点 5 = (a)）。張る前と張った後の両方に入れるのは、このメモが決めた細部（前の版は、判断点 5 の選択肢の中身にも書いて二重になっていた。PR #36 のレビューの推奨 10）。
- この試作は、J、起動の場面（S1〜S4）、運転中の場面（R1〜R3）、`StartExec` と `hub.Server` を通した形を当てていない（§8.3 で実装の PR が当てる）。
- **注: 上の表の G' は、子が接続を持たない形だった**（(A)。O1 の実装で分かった（2026-12-06）。オーケストレーターの許可）。子が `SO_REUSEPORT` を立てる前に accept した接続を持っていると、Linux の `SO_REUSEPORT` だけの試しの bind は `EADDRINUSE` になり、Recheck が通った（5/5）。相手が `SO_REUSEADDR` と `SO_REUSEPORT` で bind して閉じた後は、Recheck は `reuse_port` で断った（5/5）が、カーネルの bind の近道によるものらしく、当てにしない。試しの socket に `SO_REUSEADDR` も立てて直した（§3.2.4。直した版で 100/100 断った）【実測: Linux の `dev` コンテナ】。macOS は、接続を持つ形でも、Recheck が `soi_options` で `reuse_port` と断った（相手の bind の前も後も。直す前から。100/100）【実測: `scripts/test-darwin.sh`、macOS 27.2.1、arm64】。

### 3.7 確認の時点と費用

| 時点 | 何を | 費用（実測） |
|---|---|---|
| hub の起動（secret の前） | 自己試験 | Linux 約 1.5ms、macOS 約 50µs |
| `StartExec` の ready の直後 | Find（子の group）＋（Linux）試しの bind | Linux 約 0.5ms（group のプロセス 2 個。502 個で 3ms【調査の実測】）、macOS 13µs〜1.1ms【調査の実測】 |
| 新しい接続を張るたび | ① latch、② 張る前の Recheck（＋Linux 試しの bind）、③ dial、④ 張った後の Recheck（＋Linux 試しの bind） | Linux 約 1ms（Recheck 2回。`/proc/self/net/tcp{,6}` の全行に比例。ソケット 1000 個で 4ms【調査の実測】）、macOS 約 2µs |
| keep-alive の接続の使い回し | 確かめない | 0 |

- Linux の接続ごとの約 1ms は、新しい接続にだけかかる。hub の transport は keep-alive で、upstream が閉じない限り使い回す（`MaxIdleConnsPerHost` 32、`IdleConnTimeout` 90s。`internal/hub/server.go`）。MCP の tool 呼び出し（数百 ms〜秒）に比べて小さい。費用が問題になれば、netlink の `sock_diag` で port を絞って問う形に変えられる（C）。
- A1d（受けた側の socket を確かめる）は採らない。D53 は A1b'。A1d は子が `accept` するまで待つ必要があり、J も閉じない（調査メモ §5.3）。

## 4. upstream の側の規則と、config

### 4.1 config の検証

- 変えない。hub は `args` を読まない（D49 と同じ）ので、`--listen-host` の値や `SO_REUSEPORT` を config では確かめられない。exec の `args` か `[inject.env]` の値のどこかに `${port}` があることは、いまも検証している（`internal/config/validate.go` の `msgExecNeedsPort`。前の版は「`args` に」と書いていた。PR #36 のレビューの細部 12）。
- 規則（§3.4）は README §5.2 に書き、起動の失敗のエラーに固定の案内を足す（§5.4）。

### 4.2 いろいろな upstream の形

| 形 | 見込み | 根拠 |
|---|---|---|
| Go の `net.Listen("tcp", "127.0.0.1:<port>")`（偽 upstream、github-mcp-server の `--listen-host 127.0.0.1`） | 通る | 偽 upstream は `--listen-host` を必須にしている【読んだ: `internal/testutil/fakeupstream/process.go`】。Go は IPv4 の番地には `AF_INET` の socket を作り、`SO_REUSEPORT` を立てない。PoC の子（同じ形）は両方の OS で Find に通った【調査の実測】 |
| shell の wrapper が `exec` で server になる | 通る | 同じプロセス |
| shell の wrapper や `npx` が、孫を起動し、孫が listen する | 孫が group に残っていれば通る【推測】 | 調査メモ §5.1.7。shell も npm も、ふつうは子を同じ group で起動する【推測】 |
| `setsid`、自分で daemon になる server | 断られる（R3） | fail-loud。いまも `Stop` はこの形を止めず、気づかない（M1 のメモ §2.4） |
| wildcard（`0.0.0.0`、`[::]`）に bind する server | 断られる（R1） | github-mcp-server は `--listen-host` を省くと `:port`（dual-stack の wildcard）【読んだ。調査メモ §2】 |
| `SO_REUSEPORT` を立てる server（Node の `reusePort`、prefork 型など） | 断られる（R2） | |
| 子が別の uid になる（setuid） | 断られる（fd が読めない） | §3.2.3 |

### 4.3 github-mcp-server v2.3.0 を exec で使う場合

- `args = ["http", "--listen-host", "127.0.0.1", "--port", "${port}"]`（README §5.2 の exec の例と同じ）。**`--listen-host 127.0.0.1` は必須**になる（省くと R1 で断られる）。いまの README は「`--listen-host` を省くと全インターフェイスに bind する」と書くだけなので、「必須」と書く（§10.4。O2）。
- 本物の binary で確かめるのは M4 か、それより前の写しの確認（C）。D13 で、binary はホストに入れない。

## 5. 契約

### 5.1 package と宣言

```
cli（hub サブコマンド）─▶ hub.Run ─▶ prepare: upstream.CheckOwnerSupport()（自己試験）
                                     ─▶ upstream.StartExec（子を Setsid で起動。ready の後に Find）
                                     ─▶ hub.Server（ServerOptions.Dial に up.Dial を包んで渡す）
hub.Server は upstream を import しない（M1 のメモ §2 の境界のまま）。
```

- **子の session（判断点 7 = (e)）:** `StartExec` の `SysProcAttr` を `Setpgid: true` から `Setsid: true` に置き換え、`StartExec` と `processGroup` の doc comment を直す（細部は §7.1）。docker の CLI と `op` は `Setpgid` のまま。hub が session leader かを確かめる宣言（`sessionLeader()`、`session_*.go`、`RunOptions.AllowSharedSession`、cli の `--allow-shared-session`）は足さない（§10.5.7）。

**`internal/upstream`（足すもの）**

```go
// Upstream に1つ足す。
type Upstream interface {
	// ...（いまの URL、Done、Err、Stop）

	// Dial opens a new connection to the upstream's port. For exec, it checks
	// before and after the dial that the listener on 127.0.0.1:<port> is still
	// the one that was found in the process group of the child when it became
	// ready (and, on Linux, that no listener there has SO_REUSEPORT). If a
	// check fails, it closes the connection, returns an error that wraps
	// ErrNotVerified, and from then on fails every call without dialing; it
	// also starts to stop the child (§6.2), so that Done closes and Err wraps
	// ErrNotVerified (see Err). No byte has been written to a connection that
	// Dial returns, and none to a connection that Dial closed. The dial itself
	// is limited by ctx and by a limit of its own (10s, the dial timeout of
	// the M1 transport); the checks are not (they take milliseconds). For
	// docker, Dial is a plain dial with the same limit (D53: no check).
	Dial(ctx context.Context) (net.Conn, error)
}

// Err の doc comment（いまの文に足す。PR #36 のレビューの必須 2）:
//
//	Err is nil until Done is closed. After that it is nil if Stop was
//	called before Done closed, whatever the exit status; an *OwnerError
//	(wrapping ErrNotVerified) if a failed owner check latched before Done
//	closed and before any call of Stop; and otherwise an *ExitError, even
//	for exit code 0. The stop that the latch starts is not a call of Stop:
//	a later Stop shares it (and returns its result) but does not change Err.
//	A Stop after Done does not change it.

// OwnerCheckBudget is the time that the self-test and the check at ready are
// allowed in the start budget of the relay (hub.StartBudget) for an exec
// upstream. 1s（§10.3.1 の (4)）。見積もりで、実装の上限ではない（確認を途中で止めない）。
// （(A)。O1 の実装で分かった（2026-12-06）。オーケストレーターの許可。Codex のレビューの (3)）
const OwnerCheckBudget = time.Second

// StageOwner: the listener on the port is not the upstream's (exec only).
// The child has been stopped. Err wraps ErrNotVerified.
const StageOwner Stage = ... // StageExited の次

// ErrNotVerified is wrapped by every failure of the owner check.
var ErrNotVerified = errors.New("the listener on the upstream's port could not be verified as the upstream's")

// OwnerError is a failed owner check. Reason is one of the fixed words
// (OwnerReason*). Port is the upstream's port. Its message carries the
// reason, the port and a fixed hint, nothing else.
type OwnerError struct {
	Reason OwnerReason
	Port   int
}
func (e *OwnerError) Error() string
func (e *OwnerError) Unwrap() error // ErrNotVerified

type OwnerReason string
const (
	OwnerNoListener  OwnerReason = "no_listener"   // nothing of the group listens on exactly 127.0.0.1:<port>
	OwnerOther       OwnerReason = "other_listener" // (Linux) another listener can receive connections to 127.0.0.1:<port>
	OwnerReusePort   OwnerReason = "reuse_port"     // the listener has SO_REUSEPORT
	OwnerChanged     OwnerReason = "changed"        // the listener is not the one found at ready
	OwnerUnreadable  OwnerReason = "unreadable"     // the system did not tell (a read failed, an answer did not parse)
)

// CheckOwnerSupport is the self-test (§3.5). It runs nothing; it opens and
// closes two listeners on 127.0.0.1. An error means that the owner check
// does not work on this system. On a system other than Linux and macOS it
// always fails (exec is not supported there).
func CheckOwnerSupport() error
```

- 非公開: `ownerCheck`（Find と Recheck の OS ごとの実装。`owner_linux.go`、`owner_darwin.go`、`owner_other.go`（`//go:build !linux && !darwin`。常に `OwnerUnreadable` で断る））、`owner.go`（共通: 型、試しの bind、latch）。
- **テストの差し替え口（非公開。PR #36 のレビューの細部 15）:**
  - `execHooks` に `beforeDial`、`afterDial`（隙 A、G、G' を決定的に作るため。M1 の `execHooks` と同じ非公開の口）。
  - Linux: `/proc` の読み手（ファイルを読む関数。壊れた行で `unreadable` になること、2回目の stat の starttime や pgrp を変えて pid の使い回しの直しが断ることを見る）。
  - macOS: `socket_fdinfo` と `proc_bsdinfo` の offset の組（変数。壊すと自己試験が失敗することを見る）、一覧のバッファの最初の大きさ（変数。§3.3.3 のやり直しを見る）、`PROC_PIDTBSDINFO` の読み手（2回目の開始時刻を変える）。
  - `internal/hub` の `runHooks` に `checkOwnerSupport func() error`（既定は `upstream.CheckOwnerSupport`。自己試験の失敗を作る）。
- **latch による自己停止と `Err`（PR #36 のレビューの必須 2）:**
  - 問題: いまの `Err` は「`Stop` が `Done` より先なら nil」（`exec.go` の `stopFirst`）。latch が `Stop` を呼んで子を止めると、`stopFirst` が立ち、`Err` は nil になる。`hub.Run` は `PhaseRuntime` で `cause` を `up.Err()`（nil）にし、`finish` は `cause == nil` なら nil を返すので、**運転中の確認の失敗が終了コード 0 で終わる**【読んだ: `exec.go` の `Stop`（`stopFirst = running`）と `wait`（`requested` なら `exitErr` を入れない）、`run.go` の `phase, cause = PhaseRuntime, up.Err()` と `finish`。改訂の作業で確かめた】。
  - 契約（上の `Err` の doc comment）: **latch の自己停止は `Stop` の呼び出しに数えない。**
    - latch が `Done` より先で、それより前に `Stop` が呼ばれていなければ、`Err` は `*OwnerError`。latch の後に `Stop` が呼ばれても変わらない。latch の後、止め終わる前に子が自分で終わっても（終了コードによらず）、`*OwnerError` のまま（先に決まった原因を優先する。子の終了は、たいてい latch が送った SIGTERM の結果）。
    - `Stop` が latch より先なら、`Err` は nil（いまのまま。hub 自身が止めている途中で、`Drain` の後なので Dial はもう呼ばれない見込み）。
      - 【(A)。main の CI で分かった（2026-12-06）。オーケストレーターの許可】`Drain` の後も、`http.Transport` が要求の後も続けていた dial（§3.1）は `Dial` の中で進み、子が `Stop` で listener を閉じた後に確認が失敗しうる（`TestHubFlow` で1回、`level=ERROR` の行が出た）。そのため、**`Stop` が、`Done` が閉じるのと最初の latch の両方より先に呼ばれた場合（`stopFirst`。`Err` を nil にする呼び出し）、その後の確認の失敗は、持ち主の確認の失敗に数えない**（子が自分で終わって `Done` が閉じた後の、後始末の `Stop` は当たらない）: `latch` は、`mu` の中でそれを見て、latch を立てず、error の行（§5.4）を出さず（debug の行だけ）、自分の止め方も始めず、接続を閉じて、`ErrNotVerified` を包まない非公開のエラーを返す（hub は `upstream_not_verified` にせず、`checkFailed` も立たない。`Run` の流れでは、このエラーを受ける要求はない）。`Stop` なしに子が終わった場合と、listener だけを閉じた場合（R3）は、いままでどおり確認の失敗。
    - `Done` が latch より先なら、`Err` は `*ExitError`（いまのまま。latch は何も変えない）。
    - latch の自己停止と、後の `Stop` は、1つの terminate を共有する（いまの `stopOnce`）。後の `Stop` は、その結果を返す。確かめられなければ `ErrLeftBehind` を包み、`hub.Run` は `PhaseCleanup`（終了コード 4）にする（いまの `finish` のまま）。自己停止には呼び手の `ctx` がないので、`StopGrace` の後に SIGKILL へ進む。後の `Stop` の `ctx` が終われば、そこで強制の停止に進む（いまの `force`）。
    - **どちらが先かは、`mu` の中の1か所で決める**（PR #36 のレビュー（2回目）の推奨 1。前の版の例は、latch が `mu` の中で `ownerErr` を入れた後、`mu` の外で `stopOnce` を呼ぶ形で、その間に `Stop` が先に `stopOnce` を取ると `stopFirst` が立ち、`Err` が nil になって契約と食い違った）。実装の形の例:
      - `Stop` は、`stopOnce` を呼ぶ前に、`mu` の中で「`done` が閉じておらず、`ownerErr` がまだ入っていない」なら `stopFirst` を立てる（いまは `stopOnce` の中で `stopFirst = running` を決めている。それを `stopOnce` の前の `mu` の中に移す）。
      - latch は、`mu` の中で「`done` が閉じておらず、`stopFirst` が立っていない」なら `ownerErr` を入れる。その後に、`mu` の外で `stopOnce` で terminate を始める（`stopFirst` は立てない）。
      - `wait` は、`mu` の中で、`stopFirst` が立っていれば `Err` を nil に、そうでなく `ownerErr` があれば `ownerErr` に、どちらでもなければ `*ExitError` にする。
      - こうすると、`Err` の答えは `mu` の中で先に印を立てたほうで決まり、`stopOnce` をどちらが先に取ったか（terminate を誰が始めたか）には依らない。terminate は1つで、結果はどちらの呼び手にも同じ。
    - **`hub.Run` で latch と `Stop` が重なる場面**【読んだ: `run.go` の手順 9 と `finish`】: `hub.Run` が `Stop` を呼ぶのは、`select` で終わり方を決めた後だけ。(1) 取り消しと重なった場合は、`canceled` が先に決まり、`finish` は nil を返す（終了コード 0。利用者が止めた。ただし、その後の `Stop` が後始末を確かめられなければ、`finish` は `PhaseCleanup` を返し、終了コード 4。ほかの段落と同じく、いまの `finish` のまま。PR #36 の3回目の確認の細部）。(2) `Serve` の失敗と重なった場合は、`Done` がまだ閉じていなければ `PhaseListen`（終了コード 2）、閉じていれば `PhaseRuntime` で `cause` は latch の `*OwnerError`（`Stop` はまだ呼ばれていない。終了コード 3）。(3) `Done`（子の自分の終了）と重なった場合は、`*OwnerError` か `*ExitError` で、どちらも `cause` は nil でない（終了コード 3）。どの場面でも、確認の失敗が「何もなかった 0」になるのは、利用者の取り消しと重なり、後始末も済んだときだけ。【(A)。O2 のレビューで分かった（2026-12-06）。オーケストレーターの許可】`hub.Run` は、`select` から起きた時点で、`Stop` を待つ前に終わり方を決める。(1) は、`select` が取り消しを先に選んだ場合の話として残る。`hub.Server` の印（§6.2）で起きた場合は、`Stop` を待つ間に取り消しが届いても 0 にせず、`PhaseRuntime`（子が残りうれば `PhaseCleanup`）。ほかの分岐（`Serve` の失敗など）で起きたときも、印がもう立っていれば拾い、(2) の `PhaseListen` ではなく、確認の失敗として終わる。固定の行（§6.3 の 4）は1度だけ出す。
  - `hub.Run` は、`errors.Is(cause, upstream.ErrNotVerified)` のとき、ログの文を `the upstream was stopped because its port could not be verified` にする（いまの `the upstream exited while the hub was running` の代わり）。
- **既存の宣言で変わるところ:**
  - `Upstream` に `Dial` が増える。docker の `dockerUpstream`（`internal/upstream/docker.go`）は素の dial を返す。`internal/hub` のテストの偽物 `leftUpstream` と `cancelOnStop`（どちらも `run_test.go`）は `upstream.Upstream` を埋め込んでいるので、そのままコンパイルが通る（埋め込んだ本物の `Dial` が使われる）【読んだ。`cancelOnStop` は PR #36 のレビューの細部 11 で足した】。ほかに `Upstream` を満たす型は、テストにもない【読んだ: grep】。
  - `Upstream.Err` の doc comment: 上の契約。`errors.As(err, &*ExitError)` だけを見ていた呼び手は、この場合 false になる。いまの呼び手は `hub.Run` の `PhaseRuntime` だけで、`Err` をそのまま `cause` に入れている【読んだ】。
  - `StartExec` の doc comment に、ready の後の Find と `StageOwner` と、子を子だけの session で起動すること（§7.1）を足す。
  - `Stop`、`Done` の契約は変えない。確認の失敗で upstream が自分を止め始めた後も、`Stop` は残りがないことを確かめて戻る。
- `PickLoopbackPort` は変えない。

**`internal/hub`（足すもの、変えるもの）**

```go
type ServerOptions struct {
	// ...（いまのまま）

	// Dial opens a new connection to the upstream; the transport calls it
	// after its own look at UpstreamDone. Nil dials Upstream's host plainly
	// (the M1 behavior; for tests of the Server). An error that wraps
	// ErrUpstreamNotVerified is answered with 502 upstream_not_verified.
	Dial func(ctx context.Context) (net.Conn, error)
}

// ErrUpstreamNotVerified is wrapped by the Dial that Run gives the Server
// when the owner check of the upstream failed.
var ErrUpstreamNotVerified = errors.New("the upstream's listener could not be verified")
```

- `RunOptions` は変えない（判断点 7 = (e)。`AllowSharedSession` は足さない。§10.5.7）。
- `hub.Run`（`run.go`）: `prepare`（手順 2）で、exec のとき、`upstream.CheckOwnerSupport()` を行い、問題をほかの前提と一緒に集める（`PhasePrecondition`）。手順 8 で、`ServerOptions.Dial` に `up.Dial` を包んで渡す（`upstream.ErrNotVerified` を `ErrUpstreamNotVerified` に包み直す。`hub.Server` が `upstream` を import しないため）。
- `ServerOptions.Dial` は、いまの transport の `net.Dialer{Timeout: dialTimeout}`（10s）の dial を置き換える。上限は `Upstream.Dial` が持つ（同じ 10s と `ctx`。上の doc comment）。`Dial` が nil のときは、いまの dialer のまま（PR #36 のレビューの細部 14）。
- hub の session leader の確かめ方（`getsid`）と、「`getsid(0) == getpid()` は必要条件でしかない」の問題は、判断点 7 = (e) で要らなくなった（§10.5.7 に記録として移した）。
- `hub.Server`（`server.go`）: transport の `DialContext` は、いまの `UpstreamDone` の確認の後に、`opts.Dial` があればそれを呼ぶ。`forwardFailure` に、`ErrUpstreamNotVerified` を最初に見る行を足す（`reason` は `upstream_not_verified`）。`proxyError` は、その `reason` を 502 と code `upstream_not_verified` にする。
- **`Phase` は足さない。** 起動のときの失敗は `PhaseUpstream`（`StartError{Stage: StageOwner}`）、運転中の失敗は `PhaseRuntime`（`Err` は `ErrNotVerified` を包む。判断点 3 = (a)）、自己試験の失敗は `PhasePrecondition`。`PhaseRuntime` の doc comment（「Err holds the *upstream.ExitError」）は、「または、upstream の port の確認の失敗（`upstream.ErrNotVerified`）」に広げる。

**`internal/cli`（`hub.go`）**

- `hub` サブコマンドにフラグは足さない（判断点 7 = (e)。`--allow-shared-session` は §10.5.7）。
- 終了コードの表（`exitCode`）は変えない（§5.3）。`ExitUpstreamExited` の doc comment を広げる（判断点 3 = (a)）。

### 5.2 OS の分け方（ビルドタグ）

- ファイル名の接尾辞（`_linux.go`、`_darwin.go`、`_darwin_arm64.s`、`_darwin_amd64.s`）で分ける。`owner_other.go` だけ `//go:build !linux && !darwin`。
- いまの `exec.go` は `runtime.GOOS` で分けている（`probe`）。新しいコードは、OS に固有の syscall の定数（`SO_REUSEPORT` は Linux 15、macOS 0x200）と asm を使うので、ファイルで分ける。

### 5.3 終了コード（D30 の 1〜4 に収める）

| 失敗 | Phase | 終了コード | 区分 |
|---|---|---|---|
| 自己試験の失敗（確認が働かない環境） | `PhasePrecondition` | 1 | (A)。「何も起動していない」のまま正しい。secret の解決の前 |
| ready のときの確認の失敗 | `PhaseUpstream`（`StageOwner`） | 2 | 決定（1）で止まるだけ。番号は (A)。「起動の失敗。後始末は済んだ」のまま正しい |
| 運転中の確認の失敗 | `PhaseRuntime` | 3 | 決定（3）。「運転中に upstream が終わった」の意味を「運転中に upstream を失った（終わった、または port の確認が失敗して hub が止めた）」に広げる |
| どれでも、後始末に失敗 | `PhaseCleanup` | 4 | (A)。いまのまま |

- 新しい番号は足さない（判断点 3 = (a)。番号 5 を足す案は §10.5.3）。前の版の「session leader でない（前景の hub）」の行（終了コード 1）は、判断点 7 = (e) でなくなった（§10.5.7）。

### 5.4 `X-Relay-Error` の code、ログ、エラーの文言（D34）

- **code:** `upstream_not_verified`（502）。確認が断った要求に返す。本文の `message` は `the hub could not verify that the upstream's port is held by the upstream`。latch の後の要求も、`UpstreamDone` が閉じるまでは同じ code（閉じた後は、いまの `upstream_exited`）。relay は知らない code を hub の失敗として扱う（README §12 の M2）ので、relay の側に知識は要らない。
- **`upstream_not_verified` の要求は、誰にも届いていない（設計の上の保証。relay のメモ §11.2 の 2 への答え）:**
  - その要求の dial が断られたので、`http.Transport` は要求を1バイトも書いていない（`DialContext` が返した接続にだけ書く。TLS はない。§3.1）。断り方は3つで、どれも書かない: ② で断れば dial しない。④ で断れば、張った接続に何も書かずに閉じる（相手には、接続が張られて閉じたことだけが見える）。latch の後は dial しない（§3.1 の ①）。
  - 本文のある POST は、transport が送り直さない（hub は `GetBody` を立てない。D51。`net/http` の `shouldRetryRequest` は、書き始めた後の本文つきの要求も、`GetBody` のない本文つきの要求も送り直さない【改訂の読んだ: go1.26.11 の `transport.go` の `shouldRetryRequest` と `request.go` の `isReplayable`】）。そのため、POST と DELETE の `upstream_not_verified` は、upstream にも port の相手にも、その要求のバイト列が届いていない。
  - 書いた後の送り直し【(A)。O2 のレビューで分かった（2026-12-06）。オーケストレーターの許可。PR #48 の Codex のレビュー (2)】: transport は、本文のない要求のうち、GET（SSE を開く要求）と、`Idempotency-Key` か `X-Idempotency-Key` のヘッダを持つ要求（`[inject.headers]` で注入できる。DELETE と、本文が空の POST も当たる）を、使い回した keep-alive の接続で書いた後に失敗すると、新しい接続で送り直しうる（`isReplayable`）。その新しい dial が確認で断られても、最初の試みは、確認を通って張った接続（相手は子）に書かれている。hub は、要求ごとに、transport がその要求のために接続を得たか（httptrace の `GotConn`。書き始める前の時点なので、ヘッダの途中まで書いて切れた試みも見落とさない）を記録し、接続を得た後の送り直しが確認で断られたときは、`upstream_not_verified` ではなく、502 `upstream_unreachable`（reason `closed_before_response`）を返す。そのため、**`upstream_not_verified` の要求は、どの method でも、誰にも届いていない。** 前の版は、GET だけを例外として `upstream_not_verified` を返す、としていて、注入した冪等性キーのある要求を見ていなかった。**確認を通っていない相手に届いたものはない**、はどの method でも成り立つ。
  - relay への意味: 同じ hub に送り直しても latch で断られる（hub はまもなく終わる）。新しい hub に送り直しても、`tools/call` が二重に実行されることはない（POST は届いていない）。送り直すかは relay のメモが決める。
  - relay の側の扱い（relay のメモ §7.1）: `upstream_not_verified` を受けたら、同じ hub にも、新しく起動した hub にも、自動では送り直さない（起動し直しには承認が要り、同じ失敗になりうるため）。error を返し、次の要求で relay のメモ §8 の起動し直し（上限つき）に入る。
- **ログ（error。確認が初めて断ったとき1回）:** メッセージ `the listener on the upstream's port could not be verified; stopping the upstream`、属性は `reason`（§5.1 の固定の語）、`port`、`pid`（子の pid）、`when`（`ready`、`before_dial`、`after_dial`）。Linux で候補の行が増えたときは、増えた行の `uid`（数字）も出してよい（別のユーザーか同じユーザーかの手がかり）。
- **ready のログ:** 変えない（`hub is ready` の行に `session_leader` は足さない。判断点 7 = (e)。§10.5.7、§10.3 の 6）。
- **出さないもの:** errno の文言（macOS では取れない。Linux も固定の語に畳む）、相手のプロセスの名前やコマンドライン（読まない。§3.2.1）、upstream の応答（読まない）。
- **出してよい OS の数字:** port、子の pid、`/proc` の行の uid。どれも secret でも、upstream が決められるバイト列でもない（port と pid は、いまも `upstream process started` の行に出ている【読んだ】）。相手の pid は分からない（Linux は inode から pid を探すのは自分の group の中だけ）ので出ない。
- **エラーの文言:** `*OwnerError` は、`the listener on 127.0.0.1:<port> is not the upstream's (<reason>)` の形に、ready のときだけ固定の案内を足す: `the upstream must listen on exactly 127.0.0.1:${port}, without SO_REUSEPORT, from the process group the hub started (for github-mcp-server: --listen-host 127.0.0.1)`。config の値は入れない。
- 自己試験の失敗の文言: `the owner check of the upstream's port does not work on this system (<what failed>); an exec upstream cannot be used here`。`<what failed>` は固定の語（`own listener not found`、`SO_REUSEPORT not detected`、`a free port was accepted`、`not supported on this system`）。

### 5.5 docker 方式（この確認をしない。(A)）

- この確認は exec だけに入れる。`dockerUpstream.Dial` は素の dial（M1 の transport の dial と同じ）で、`StartDocker` は Find をしない。自己試験も、exec のときだけ（docker の hub は、前景でも relay からでも、いまと同じ）。子を `Setsid` で起動するのも exec の子だけ（docker の CLI は `Setpgid` のまま。§7.1）。
- 理由: host の port を持つのは、子の group ではなく Docker の側のプロセスの見込みで、確認はそのままでは当たらない（D53）。D53 は docker の窓への手を決めていないので、このメモも決めない。M4 で本物の Docker を確かめた後に、別に決める。M4 で確かめることは README §12 の M4 のまま。
- コードの上の分かれ目は、`upstream` の `Upstream.Dial` の実装（exec と docker）と、`hub.Run` の `prepare` の kind の分岐の2か所。`hub.Server` は kind を知らない（`Dial` を呼ぶだけ）。

## 6. 確認が失敗したときの振る舞い

### 6.1 起動のとき（判断点 1 = (a)）

- 決定（2026-12-05）: **止まるだけ。** `StartExec` が子を止め（いまの後始末の経路）、`StageOwner` で戻る。hub は `PhaseUpstream`（終了コード 2）で終わる。
- 費用: secret の解決は起動の前にある（手順 5。port を選ぶのは手順 6、起動は 7）。そのため、**起動のときの確認で終わるたびに、次の hub の起動で 1Password の承認がもう一度出る**（調査メモは、この費用を運転中についてだけ書いていた）。`op` の secret がない config（`env:` だけ、または secret なし）では、この費用はない。relay は ready の前の失敗では起動し直さない（relay のメモ §5.7、§8、§11.3 の 3）ので、承認がもう一度出るのは、host が server を起動し直す1回につき1回。
- 新しい port で起動し直す案（hub の中で、secret を持ったまま。承認は出ない）は採らなかった（理由は §10.5.1）。実際の衝突の頻度は測っていない（M4 で起きるかを見る）。

### 6.2 運転中（判断点 2 = (a)、判断点 3 = (a)）

- 決定（2026-12-05）: **(i) latch を立て、以後の `Dial` を dial せずに断る。(ii) upstream が自分の子を止め始める**（`Stop` と同じ terminate の経路。SIGTERM → `StopGrace` → SIGKILL。ただし `Stop` の呼び出しには数えない。§5.1 の「latch による自己停止と `Err`」）。`Done` が閉じ、`Err` は `*OwnerError`（`ErrNotVerified` を包む）。(iii) `hub.Run` は、いまの「upstream が自分で終わった」の経路を通る（`Drain` しない。`Stop` で残りを確かめる。`PhaseRuntime` で、`cause` は nil でない。終了コード 3）。~~hub の側の select は変えない。~~ hub の側の select に、`hub.Server` が `Dial` の `ErrUpstreamNotVerified` を見た印を足す。印を見たら、`Run` は `Stop` で latch の止め方の結果を受け取る（`Stop` はそれを共有する）。子が止まって `Done` が閉じれば、上のとおり `PhaseRuntime`（終了コード 3）。止め方が終わりを確かめられず（`ErrLeftBehind`）、`Done` が閉じなければ、`Done` を待たずに `PhaseCleanup`（終了コード 4）で終わり、socket を消す（固定の行（§6.3 の 4）も出す）【(A)。O2 のレビューで分かった（2026-12-06）。オーケストレーターの許可。前の版は `Done` だけを待ち、この場合に `Run` が終わらなかった】。
- 理由: R3 の形（子が listener を閉じて生き続ける）では、要求だけを断ると、新しい接続がすべて失敗し続け、利用者が気づきにくい（調査メモ §9 の判断点 4）。latch がないと、当て逃げ（G）を次の dial でまた試せる。D26 と揃う。
- 費用: (a) hub が止まるたびに、次の hub の起動で 1Password の承認がもう一度出る（D26 と同じ引き換え）。(b) 開いている接続（確認を通って張った、本物の upstream への接続）の要求は、子が止まると切れる。(c) 確認そのものが一時的に失敗する頻度は分かっていない。Linux は `/proc` の読みの失敗（fd の使い切りなど）と、`/proc/net/tcp` の読みの途中の表の変化（重なりは §3.2.2 で吸収する。それ以外の形は分かっていない）、macOS は libproc が errno を返さないので理由を分けられない（§3.3.4）。多ければ厳しすぎる。
- **起動し直しが続く場面（relay のメモ §11.2 の 3）:** ready の後に決まって確認を落とす upstream（ready の後に `SO_REUSEPORT` を立てる、listener を作り直す、など。R2 を後から破る形）や、port に居座る相手（子が listener を閉じた後に port を取り続ける同じユーザーの相手）では、hub は毎回 ready の後に止まる。relay は、運転中に hub がいなくなれば次の要求で起動し直し、上限で止める（relay のメモ §8）。上限は relay のメモの B2 の K1b（ユーザーの決定。見せた文面は「回数の上限は server ごとに数える（10分に3回まで）」。数え方の細部（key ごとに state dir で数える）は relay のメモ §8。上限がすべての場合には効かないことも、ユーザーに見せてある。§10.1.1）。確認の失敗で止まった hub の後は、hub が `hub.log` に出す固定の行（§6.3 の 4）を relay が読み、起動し直さずに終わる（口 (iii)。relay のメモ §8 の読み方。K1b（口 (iv)）と併せる。オーケストレーターの決め。§10.1.3、§10.3.1）。K1b は、その行のない連鎖（落ち続ける upstream など）を止める。
- DoS: 行の絞り方（§3.2.2）で、`[::]` の v6only を並べられても止まらない（同じ uid で並べた場面を【実測】。別の uid が並べられるのが v6only だけであることは【レビューの実測】で、その組み合わせからの見込み）。同じユーザーの相手は、port に何かを並べて止められるが、その相手は hub の socket にも届く（README §7 の「relay と hub の通信」）ので、新しく得るものはない。

### 6.3 hub が返すものの順番（運転中に断ったとき）

1. 断った要求: 502 `upstream_not_verified`（`proxyError`。背景の dial なら誰にも返らない）。
2. latch の後、`Done` が閉じるまでの要求: 502 `upstream_not_verified`。`hub.Server` は、`Dial` が `ErrUpstreamNotVerified` で断ったのを見た時点で idle の接続を閉じ、それ以後の要求を入口で断る（dial しない。idle の接続も使わない。`Activity` には数えない）【(A)。O2 の実装で分かった（2026-12-06）。オーケストレーターの許可。前の版は「入口の確認は通り、`Dial` が即座に断る」で、idle の接続を使う要求が `Dial` を呼ばないことを見ていなかった】。`Server` がそれを見る前に入口を通った要求は、前の版のとおり `Dial` が断る（確認を通って張った接続を使えば、子に届く）。
3. `Done` の後: 503 `upstream_exited`（いまのまま）。health は `upstream_exited`。
4. hub の終了: 終了コード 3（判断点 3 = (a)）。ログに §5.4 の error の行と、**level ERROR**（slog の text の行で `level=ERROR`）の行 `msg="the upstream was stopped because its port could not be verified"` を出す（§5.1。いまの `the upstream exited while the hub was running`（同じく ERROR）の代わり）。この行には属性を付けない（理由や port、pid は §5.4 の error の行に出す）。【(A)。O2 のレビューで分かった（2026-12-06）。オーケストレーターの許可】latch の止め方が子の終わりを確かめられず、子が残りうる場合（§6.2）も、この行を出し、終了コードは 4（`PhaseCleanup`）になる。relay は、行を「確認で止めた」の印として、終了コードを後始末の結果として読む。
   - **relay との契約（口 (iii)。オーケストレーターの決め、2026-12-05。§10.1.3、§10.3.1）:** relay は、起動し直す前に `hub.log` の前の hub の分から、この行を読む（relay のメモ §8。行頭の2つ目の欄がちょうど `level=ERROR` で、`msg` が上の文と一致する行）。そのため、**level（ERROR）と文（上の固定の文字列）の両方が、2本のメモの間の契約になる。** どちらかを変えるときは、relay のメモと同時に変える。
   - この文は、英語の固定の文字列で、upstream が決められるバイト列（応答の中身、ヘッダ、それを引用するエラーの文言）も、token を書きうる config の値（`[inject.headers]` と `[inject.env]` の値、`args`）も、`env:` の参照の名前も含まない（D34、CLAUDE.md の「secret の扱い」）。そのため、relay がこの行を自分の stderr に写しても（relay のメモ §5.7 の写し方）、secret や upstream のバイト列は出ない。

- **latch から `Done` までの health:** 【(A)。O2 の実装とレビューで分かった（2026-12-06）。オーケストレーターの許可】`hub.Server` は upstream の latch そのものは知らない。自分の `Dial` が `ErrUpstreamNotVerified` を見た時点から、/mcp を入口で断り（2）、`Run` に印を知らせる（§6.2）が、health は変えない。そのため、latch から `Done` までの間（最長で `StopGrace` の既定 5 秒と後始末の時間）の `GET /_relay/health` は `ok` を返す。その間に来た relay は hub を再利用しうるが、要求は 502 `upstream_not_verified`、続いて 503 `upstream_exited` で断られ、トークンは流れない。**受け入れる**（health に状態を足すと、relay との契約が増える。relay は知らない code を hub の失敗として扱う）。間が問題になると分かったら、`hub.Server` の印（上）を health に映す形を検討する。

## 7. upstream の子の session（判断点 7 = (e)。§10.1）

`hub` サブコマンドを端末から動かす形（M1 の形、手動の確認、テスト）では、hub はシェルの session の中にいて、session leader でない。M1 の `StartExec` は子を `Setpgid`（hub の session の中の新しい group）で起動するので、同じ session のほかのプロセス（同じ端末の別の job）は、子の group に入れる（J）。relay が hub を session leader として起動しても、hub の子孫（`op` など）は同じ session にいるので、J ができる（D53 はこれを守りの外とした）。

`setpgid(pid, pgid)` は、呼んだプロセスと同じ session に、その group がないと `EPERM` になる。J の境界は「子の group がある session」で決まる。PR #36 のレビューが、子を `Setsid`（子だけの session）で起動する形 (e) を挙げ、**ユーザーは 2026-12-05 に (e) に決めた**（§10.1）。選ばなかった形（子は `Setpgid` のまま、hub が session leader であることを前提にする (a)〜(c)。hub が自分で `setsid` する (d)）と、その理由は §10.5.7。

### 7.1 upstream の子を `Setsid` で起動する（決定）

- `StartExec` の `SysProcAttr` を `Setpgid: true` から `Setsid: true` に置き換える。両方を立てると、Go は子の中で `setsid` の後に `setpgid(0, 0)` を呼び、`EPERM` で起動に失敗する【改訂の実測。Linux と macOS】ので、併用しない。子は新しい session の leader で、その session のただ1つの group の leader になる。pgid も sid も子の pid【改訂の実測】。
- `StartExec` の doc comment（「in its own process group」）を「in a session of its own (Setsid), whose process group id is its pid」に直す。`processGroup` の doc comment（「started in a process group of its own (Setpgid), so that the id of the group is its pid: the child of StartExec, and every docker command of StartDocker」）は、docker の側が `Setpgid` のまま（`docker.go` の2か所）なので、両方に正しい形にする: 「started in a process group of its own (Setpgid: every docker command of StartDocker) or in a session of its own (Setsid: the child of StartExec); either way the id of the group is its pid」【読んだ: `exec.go` の `processGroup` の comment、`docker.go` の `SysProcAttr`。PR #36 の決定の後のレビューの推奨 2】。`SysProcAttr` の行のコメント（端末の SIGINT が子に直接は届かない理由。D43）も、session の形に合わせて直す。
- 子の group に入れるのは、子の session の中のプロセス、つまり子の子孫（子の session を出ていないもの）だけ。hub がどう起動されたか（relay から `setsid` で、前景のシェルから、テストのプロセスから）に依らない。
- **hub は、自分が session leader かを確かめない。** hub の `getsid` の確認、`RunOptions.AllowSharedSession`、cli の `--allow-shared-session`、ready の行の `session_leader` は作らない（(a)〜(c) で要ったもの。§10.5.7）。relay は、切り離しのために hub を `setsid` で起動する（relay のメモ §5.3）が、確認の前提ではない。
- docker の CLI（`docker.go` の2か所）と `op`（`internal/secret/op.go`）は `Setpgid` のまま変えない。持ち主の確認は exec の子の group だけを見るので、ほかの子の session は関係しない。docker の窓は D53 のとおり決めない（§5.5）。

### 7.2 改訂の実測（J の形と、(e) の影響）

一時 package（worktree の一時フォルダ。コミットしていない。終わった後に消した。写しは scratchpad の `m2-design-owner-check-rev/`）。`dev` コンテナ（Linux arm64、root）と、この Mac（macOS 27.2.1 arm64。`scripts/test-darwin.sh`）。結果は2つの OS で同じだった。判断の材料として測ったので、選ばなかった `Setpgid` の列も、記録として残す。

| 試したこと（各 5 回。signal と kill -9 は各 1 回） | 子が `Setpgid`（M1 の形） | 子が `Setsid`（(e)。決定） |
|---|---|---|
| 子の pgid と sid | pgid = 子の pid、sid = テストのプロセスの sid | pgid = sid = 子の pid |
| テストのプロセスの session の別のプロセスが `setpgid(0, 子)` | 5/5 成功 | 5/5 `EPERM` |
| 「hub の役」（session leader でない）が子を起動し、hub の役の別の子（`op` に当たる）が `setpgid(0, 子)` | 5/5 成功 | 5/5 `EPERM` |
| 同じ。hub の役を `Setsid` で起動（session leader。relay から起動した形） | 5/5 成功（hub の子孫は入れる。D53 の守りの外） | 5/5 `EPERM` |
| 同じ。hub の役が leader のとき、テストのプロセスの session から | 5/5 `EPERM` | 5/5 `EPERM` |
| 子の子孫が `setpgid(0, 0)` で group を出てから、`setpgid(0, 子)` で戻る | — | 5/5 成功（子の session の中なので入れる。(e) の守りの外） |
| 子の子孫が `setsid` で session を出てから、`setpgid(0, 子)` | — | 5/5 `EPERM`（出た子孫は戻れない） |
| `Setsid` と `Setpgid` を両方立てて起動 | — | 起動が `EPERM` で失敗 |
| 子の group への SIGTERM（`kill(-pid)`）と、reap の後の `kill(-pid, 0)` | — | 届いた。reap の後は `ESRCH` |
| hub の役の group に SIGINT と SIGHUP（端末が前景の job に送るもの。hub の役は捕まえる） | 子は生きていた | 子は生きていた |
| hub の役を SIGKILL | 子は残った（親は pid 1） | 子は残った（親は pid 1） |

- **止める経路:** `internal/upstream` を一時フォルダに写し、`exec.go` の1行だけを `Setsid: true` に変えて、そのテストを全部回した。Linux（race なしと `-race`）と macOS（race なしと `--race`）で、すべて通った。`StartExec` の停止（SIGTERM、`StopGrace`、SIGKILL、group の残りの確認）、孫が出力の pipe を持って残る形（`-linger`、`-linger-ignore-term`）、孫が自分の session に出る形（`-linger-setsid`）、`WaitDelay` を含む【改訂の実測】。`processGroup` の `signal` と `probe`（`kill(-pid, …)`、Linux の `/proc` の pgrp）は、pgid が子の pid であることだけに頼っている【読んだ: `exec.go`】ので、変える所はない。
- **`internal/hub` と `internal/cli` のテストも通る【PR #36 のレビュー（2回目）の実測】:** レビュー役が、自分の worktree で `exec.go` の `Setpgid: true` を一時的に `Setsid: true` に変え、`internal/upstream`、`internal/hub`、`internal/cli` のテストを、Linux（race なしと `-race`）と macOS で回して、すべて通った（停止、`-linger` の孫、終了コードと signal の cli のテスト（D43〜D47）を含む）。
- この実測は、`setpgid` の成否と、子の止め方と、いまのテストが通ることを見た。確認の仕組み（Find、Recheck）と組んだ形と、端末まわりの振る舞い（§7.3 の【推測】）は、O1 と O2 のテストで当てる（§7.4）。本物の github-mcp-server と、`op` を中で使う upstream は M4。

### 7.3 (e) で変わること、変わらないこと

- **端末からの signal:** 前景の hub で Ctrl-C を押すと、端末は前景の job（hub の group）に SIGINT を送る。M1 の `Setpgid` の子も、すでにその group の外にいて、端末の SIGINT は子に直接は届かない（`exec.go` の `SysProcAttr` のコメント、D43 の理由の欄）【改訂の実測: 上の表の signal の行】。hub が SIGINT を捕まえて子の group を止める（D43〜D46）のは、どちらの形でも同じ。**(e) で変わらない。**
- **端末を閉じたときの SIGHUP:** kernel は、端末の session の制御プロセス（シェル）と前景の job に SIGHUP を送る。子はどちらの形でも前景の job でなく、(e) では制御端末そのものを持たない。hub が SIGHUP を捕まえて子を止める（D43）のは同じ【SIGHUP の行き先は読んだ（記憶）。hub の group に送った形だけを実測】。
- **制御端末:** (e) の子は制御端末を持たない。`/dev/tty` を開くと失敗する見込み【推測】。M1 の形では、前景の hub の子は端末を開けるが、背景の group なので、読むと SIGTTIN で止まる【推測】。relay から起動した hub（制御端末なし）の子は、どちらの形でも制御端末を持たないので、**本番の形は変わらない**。Linux では、session leader が `O_NOCTTY` なしで端末を開くと、それが子の制御端末になりうる【推測】（端末を開く upstream だけの話。`op` を中で呼ぶ upstream で試していない）。子が制御端末を持たないことは、O1 のテストで確かめる（§7.4）。
- **orphaned process group:** (e) では、子の group の親（hub）が別の session にいるので、子の group は最初から orphaned になる。orphaned で変わるのは、端末の job control の signal だけ（端末からの停止の signal（SIGTSTP、SIGTTIN、SIGTTOU）が捨てられる、orphaned になった瞬間に止まっているメンバーへ SIGHUP と SIGCONT が送られる、が起きない）で、制御端末のない upstream には効かない【読んだ: PR #36 のレビュー（2回目）と POSIX の記憶。試していない】。M1 の `Setpgid` の形でも、hub が kill -9 されると子の group は orphaned になる。
- **stdio の pipe、`WaitDelay`、孫が pipe を持って残る場合（R2）:** fd の継ぎ方は session に依らない。上の「止める経路」のテストで、変わらないことを確かめた【改訂の実測】。
- **hub が kill -9 されたとき:** 子は、どちらの形でも残る（親は pid 1）【改訂の実測】。M3 の掃除の手がかりは変わらない（ログの pid。残った子の pgid と sid は子の pid）。
- **守りの外に残るもの:** 「hub の session の中（`op`、docker の CLI、前景の hub なら同じ端末のほかの job）」（D53）から、「upstream の子孫（子の session の中にいるもの）」に縮む【改訂の実測。PR #36 のレビューの見立てと一致】。子孫が group を出て戻る形は守りの外のまま（上の表）。子孫が `setsid` で session を出ると、もう戻れない（出た後に listen すれば R3 で断られる）。同じユーザーのほかの手と root は範囲の外（§1.3）。
- **作らないもの（(a)〜(c) で要ったもの。§10.5.7）:** hub の session leader の確認（`getsid`。`session_linux.go`、`session_darwin.go`、`session_other.go`）、`RunOptions.AllowSharedSession`、cli の `--allow-shared-session` と warn、ready の行の `session_leader`、relay への要求の 1 の後半（`--allow-shared-session` を付けない）と 6、テストの `AllowSharedSession: true` と、cli の hub の役を `Setsid` で起動すること（relay の PR の harness は、切り離しのために `Setsid` を使ってよい）。「`getsid == getpid` は必要条件でしかない」の問題も、なくなる。
- **docker の経路:** 変えない。docker の CLI の group に誰かが入っても、持ち主の確認は docker には効かない（§5.5）ので、守りは変わらない。docker の窓の手は D53 のとおり決めない。

### 7.4 (e) のもとで確かめること（D53 の「組んだ後に、場面 J、G、G' を含めて当て直す」）

ユーザーに見せた文面は「まだ確かめていないのは、端末まわりの振る舞いと、確認の仕組みと組み合わせた形です。確認の仕組みそのものも、まだ組み立てていません。実装の PR のテストで確かめます」（§10.1.1）。それぞれを、どの PR のどのテストが担うかを、ここで決める（(A)）。

| 確かめること | PR | テスト（§8.3 の行） | 見ること |
|---|---|---|---|
| 確認の仕組みと (e) を組んだ形で、J が閉じること | O1 | J（同じ session）、J（別の session） | テストのプロセス（session leader でない。前景の hub の同じ端末の job と、hub の子の `op` に当たる）からも、`Setsid` で起動した別の session の役からも、`setpgid(0, 子)` が `EPERM`。相手の役が port を取っても、確認が断る。トークンが届いた数が 0 |
| 守りの外（upstream の子孫）の記録 | O1 | J（子孫） | 子の子孫は group に戻れ、確認は破れる（守りの外であることを、テストで固定する） |
| G、G'、隙 A | O1 | G、G'（hook）、G'（競争）、隙 A | (e) の子で、確認が断ること。届いた 0 |
| 端末まわりの振る舞い | O1 | 子の session と端末 | 子の sid と pgid が子の pid。子が制御端末を持たない（`/dev/tty` を開けない）。`StartExec` を動かす hub の役の group に送った SIGINT と SIGHUP が子に直接届かず、hub の役の `Stop` で子が止まる |
| hub の流れでの当て直し | O2 | hub の流れ（運転中の失敗）、hub の流れ（G' か隙 A を transport ごと）、cli の2行 | `hub.Run` と `hub` サブコマンドで、子が `Setsid` で起動された形のまま、確認が働き、終了コードが 3 になること |
| 前景の hub の Ctrl-C と、端末を閉じる操作 | O2（手順）、ユーザー（手動） | — | `docs/manual-test.md` に手順を足す（O2）。exec の upstream で、前景の hub を Ctrl-C で止める、端末を閉じる、のどちらでも、hub が子を止め、子が残らない。手動でしか確かめられない（CLAUDE.md）。**既定は O2:** O2 の merge の確認のときに、オーケストレーターがユーザーに実行を頼む（「端末まわりは、自動のテストで見られない部分があり、実装の PR のときに手動の確認をお願いする」は、2026-12-05 にユーザーに伝えてあり、このメモの PR の merge の確認のときにも添える。オーケストレーター）。M4 に回すのは、ユーザーがそう選んだときだけ |

- 実行: 両方の OS（Linux の `check`、`scripts/test-darwin.sh` の race なしと `--race`）。CI（Linux）では macOS の分は見えない（§8.1）。
- **D53 の「組んだ後に、場面 J、G、G' を含めて当て直す」は、O1 の上の行（両方の OS、`--race` を含む）と、O2 の hub の流れの行が担う。** O1 だけでは、`hub.Run` と `hub.Server` の transport を通した形は当たらない（O2 で当てる）。
- **制御端末を持つ hub の役を、テストの中で作れるか（pty を開くか）は確かめていない【推測】。** 作れれば、「hub の役は端末を持ち、子は持たない」を自動で見る。作れなければ、子が端末を持たないこと（テストのプロセスが端末を持たなくても成り立つ）と、hub の役の group に送った signal の行を自動で見て、端末そのものからの signal は手動の確認（上の最後の行）に回す。どちらにするかは O1 に任せる（§9.3）。

## 8. テスト

### 8.1 制約（CLAUDE.md、README §14.1）

- テスト中に `go` を呼ばない。別のプロセスは、テスト用バイナリの起動し直し（`internal/upstream/main_test.go` の子の役に足す）。`internal/testutil` は `_test.go` だけ。
- **時間に頼らない:** 場面は、`execHooks` の `beforeDial`、`afterDial`（決定的な順番）、子の役の合図の行（`listening on`、`closed`）、ファイルの lock で作る。競争の形（G' の競争）は、回数と「届いた数が 0」を見るもので、時間で通るテストにしない（上限の時間は打ち切りにだけ使う）。
- socket は `t.TempDir()` の下の 0700 のフォルダ（いまの helper）。
- ダミーの token は `github_pat_dummy` で始める。相手の役は `Authorization` がそれで始まるかだけを数える。
- macOS の確認は CI（Linux）では見えない。**`scripts/test-darwin.sh ./internal/upstream ./internal/hub ./internal/cli` と、`--race` を付けた同じ実行を、この PR では必ず回す**（プロセスと socket を扱う変更。CLAUDE.md）。

### 8.2 単体（`internal/upstream`。テストのプロセスの中の listener、自分の group で確かめる）

| テスト | 確かめること | OS |
|---|---|---|
| `TestOwnerSelf` | 自己試験の (a)〜(c)。`CheckOwnerSupport` が nil | 両方 |
| `TestOwnerFindRules` | 素の `127.0.0.1` は通る。`SO_REUSEPORT` は `reuse_port`。`0.0.0.0` と `[::]` の子は `no_listener`。空いた port は `no_listener` | 両方 |
| `TestOwnerRowsNarrow` | 同じ uid の `[::]` v6only を子の隣に並べても、Find と Recheck が通る（DoS の行） | Linux |
| `TestOwnerRowsStrict` | 壊れた行（差し替えた読み手）は `unreadable`。同じ inode の行が重なっても1つに数える | Linux |
| `TestOwnerPidReuse` | 差し替えた読み手で、fd を読んだ後の stat（Linux）か `proc_bsdinfo`（macOS）の開始時刻か pgid を変えると、そのプロセスの fd を数えず、Find が断る。子が reap された後の Find は断る | 両方 |
| `TestOwnerLatchErr` | latch の後の `Err` が `*OwnerError`（`ErrNotVerified`）で、その後に `Stop` を呼んでも変わらない。`Stop` が latch より先なら nil。latch の後に子が自分で終わっても `*OwnerError`。`Done` の後の latch は `*ExitError` を変えない。latch の自己停止と後の `Stop` が同じ結果を返す（kill の差し替えで `ErrLeftBehind` を作り、両方に出る） | 両方 |
| `TestOwnerLateReusePort` | G': Find の後に子が `SO_REUSEPORT` を立てると、相手が閉じた後でも Recheck が `reuse_port` | 両方 |
| `TestOwnerGapA` | 隙 A: Find の後に子が閉じ、相手が取ると `changed` | 両方 |
| `TestOwnerBuffers` | 最初のバッファを小さくした差し替えで、300 listener の中から見つける。上限で断る | macOS |
| `TestOwnerOffsetsBroken` | offset を差し替えた（壊した）とき、自己試験が失敗する（「port を取られた」と取り違えない） | macOS |
| `TestOwnerUnsupported` | `owner_other.go` は常に断る（ビルドタグのため、そのOSでしか走らない。CI では走らない。ビルドだけ確かめる。確かめ方は O1 の完了条件の freebsd の vet。§9.1【(A)。2026-12-05 のレビューの後に足した。まだレビューを経ていない】） | — |

### 8.3 場面（調査メモの場面を自動テストに。D53 の「組んだ後に、場面 J、G、G' を含めて当て直す」を担う。§7.4）

`StartExec` で子の役（`internal/upstream/main_test.go` に足す）を起動し、`Upstream.Dial` を `http.Transport` の `DialContext` にした client で要求を送る。相手の役はテストのプロセスの中の listener。各場面は、断った時点（ready／張る前／張った後）を数え、「トークンが相手に届いた数が 0」と「確認が断った」を両方見る。子は、製品と同じく `Setsid` で起動される（判断点 7 = (e)。§7.1）。

| 場面 | 作り方（時間に頼らない形） | 期待 |
|---|---|---|
| S1 | port を選んだ後、子の起動の前に相手が取る（`StartExec` の前に bind）。**子の役は、bind に失敗しても終わらず、`StartExec` が止めるまで生きる形にする**（`waitReadyWith` は ready の応答の後にも子の終了を見て、終わっていれば `StageExited` にする【読んだ: `upstream.go` の `waitReadyWith`】。子が bind の失敗で先に終わると、Find の前に `StageExited` になり、`StageOwner` に決まらない）【(A)。2026-12-05 のレビューの後に足した。まだレビューを経ていない】 | `StageOwner`（`no_listener` か `other_listener`）。届いた 0 |
| S2、S3 | 子の役に「合図のファイルができるまで listen しない」を足し、相手が取ってから合図を作る | `StageExited` か `StageOwner`。届いた 0 |
| S4 | S1 で相手が 404、`ReadyAnyStatus`（子の役は S1 と同じく、Find まで生きる形） | `StageOwner` |
| R1 | 子の役に「`/close` を受けたら listener を閉じて `closed` を出して終わる」を足す。`closed` を見てから相手が取り、要求を送る | `Dial` が `changed` か `no_listener` で断り、latch。`Done` が閉じる。`Err` は、latch が `Done` より先なら `*OwnerError`、子が先に終わって `Done` が先に閉じれば `*ExitError`（§5.1 の契約。どちらになったかをテストが記録し、どちらでも終了コード 3 の経路）。届いた 0 |
| R2 | R1 に、孫が出力の pipe を持つ形（いまの子の役の `-linger` の形） | 同じ |
| R3 | 子が listener を閉じて生き続ける（`closed` の後も終わらない） | `Dial` が断り、upstream が子を止める。`Err` が `ErrNotVerified`。届いた 0 |
| J（同じ session） | テストのプロセスから、`setpgid(0, 子の pid)` する役を起動（同じ session。テストのプロセスは leader でない。前景の hub の同じ端末の job と、hub の子の `op` に当たる） | `EPERM`。相手の役が port を取っても、確認が断る。届いた 0 |
| J（別の session） | 同じ役を `Setsid` で起動 | `setpgid` が `EPERM`、起動の確認が断る |
| J（子孫） | 子の役が起動した孫が、`setpgid(0, 0)` で group を出てから戻り、先に port を取る | **破れる**ことを確かめる（守りの外の記録。upstream の子孫） |
| 子の session と端末 | 子の役が、自分の sid と pgid と、`/dev/tty` を開いた結果を報告する。`StartExec` を動かす hub の役（テスト用バイナリの起動し直し。SIGINT と SIGHUP を捕まえる）の group に、SIGINT と SIGHUP を送る | sid = pgid = 子の pid。`/dev/tty` は開けない。子は signal の後も生きていて、hub の役の `Stop` で止まり、残らない。hub の役に制御端末を持たせるか（pty）は O1 に任せる（§7.4） |
| G | 子の役が最初から `SO_REUSEPORT` | `StageOwner`（`reuse_port`） |
| G'（hook） | `beforeDial` で子の役に `SO_REUSEPORT` を立てさせ（合図）、相手が bind、`afterDial` の前に閉じる | 張った後の確認が断る。届いた 0 |
| G'（競争） | 子が後から立て、相手が bind・accept・閉じるを繰り返す。要求の回数で打ち切る | 届いた 0 |
| 隙 A | `beforeDial` で子の役が listener を閉じ、相手が取る | 張った後の確認が断る。届いた 0 |
| 自己試験の失敗 | 差し替えで自己試験を失敗させた `hub.Run` | `PhasePrecondition`。`op` の呼び出し 0 回（op のモックの記録） |
| hub の流れ（運転中の失敗） | 確認が運転中に断った `hub.Run`（子の役が ready の後に `SO_REUSEPORT` を立てる、か listener を閉じて生き続ける） | 502 `upstream_not_verified` → `PhaseRuntime` で、`errors.Is(err, upstream.ErrNotVerified)`（`Run` が nil を返さない。§5.1 の必須 2 の契約）、socket が消え、子が残らない。ログとエラーにダミーの token がない |
| hub の流れ（G' か隙 A を transport ごと） | `runHooks.startExec` で本物の `Upstream` を包み、包んだ `Dial` の中で、本物の `Dial` を呼ぶ前に子の役と相手の役を動かす（隙 A: 子が listener を閉じ、相手が取る。G': 子が `SO_REUSEPORT` を立て、相手が bind する）。`hub.Server` の transport、注入ヘッダ、`requireNoLeak` を通して当てる（両方の OS。PR #36 のレビューの推奨 8） | 張る前の確認が断る。相手に届いた 0。502 `upstream_not_verified`。張った後の確認（④）を hub の流れで決定的に当てる口は、`upstream` の非公開の `execHooks` に `internal/hub` のテストから届かないので、O1 の単体（G'（hook）、隙 A）に任せる。hub の流れでも要ると分かれば、口の形は O2 で決める |
| cli（終了コード） | hub の役で、運転中に確認が断る形（上の子の役） | **終了コード 3**（判断点 3 = (a)）。`Phase` だけでなく、プロセスの終了コードで見る |
| cli（完了条件） | hub の役で、exec の完了条件の流れが通る（`initialize` → `tools/list` → `tools/call`）。役の起動はいまのまま（子の `Setsid` は `StartExec` の中） | |

- **注: 「G'（hook）」の行（`TestOwnerSceneGLateHook`）。実装の後に分かったこと（2026-12-09。PR #83）。** main の CI で一度、張った後の確認が `reuse_port` でなく `changed` で断った。確認は断った（ログの行と、upstream の停止が見えた）。トークンが届かないことは、`Dial` のコード（`exec.go` の張った後の確認。空でない理由は、どれも、何も書く前に接続を閉じて latch する）から言える。ただし、あの実行は、理由の確かめで先に止まり、ログ、`Err`、届いた数の確かめまで進んでいない。もっともらしい説明は、相手が `afterDial` の後も開いていて、確認が表を読む最中に閉じたこと（§3.2.2 の注。CI での順そのものは確かめていない）。テストは、相手の `Close` が listener そのものも閉じてから戻る形にし（`http.Server.Close` は、`Serve` が登録した後の listener しか閉じない）、テストを直列にした（並行するテストが fork したプロセスは、exec まで listener の写しを持つ。`owner_unit_test.go` の `ownGroup` のコメントと同じ理由）。受け入れる理由（`reuse_port` か `other_listener`）と、安全の側の確かめは変えていない。【実測: Linux の `dev` コンテナ。`Serve` を一時的に 20ms 遅らせると、直す前は `other_listener` が 50/50、直した後は `reuse_port` が 50/50】
- いまの exec の `hub.Run` のテスト（`TestRunFlow` など）は、何も足さずに確認を通る見込み。テストの子の役（偽 upstream、`internal/upstream` と `internal/hub` と `internal/cli` の `main_test.go` の upstream の役）は、どれも `127.0.0.1:<port>` に Go の既定の形で listen している【読んだ】ので、R1〜R3 を守る。
- **例外: `internal/hub` の `TestRunTakenAfterReady`**（(A)。O1 の実装で分かった（2026-12-06）。オーケストレーターの許可）。このテストは S2 の形（別の listener が ready の確かめに答え、子はまだ listen していない）を作り、`Run` が ready になってから子の bind の失敗で終わることを期待していた。O1 の ready の後の Find で、`Run` は ready の前に `PhaseUpstream`、`StageOwner` で終わるので、O1 だけの main ではこのテストが落ちる【実測: Linux と macOS、race の有無とも】。**O1 がこのテストを書き換える**（期待: `PhaseUpstream`、`StageOwner`、`ErrNotVerified` で終わり、別の listener には ready の確かめだけが届き、注入ヘッダは届かない）。hub の製品のコードは触らない。テストの helper の `portTaken`（`startReady` と `runOnce` が、port を取られた起動をやり直す判定）は変えない（PR #46 の Codex のレビュー (b)。`StageOwner` で理由が `no_listener` の終わり方は、port の競合と正当な子の見落としを分けられないので、やり直しの対象に足すと、後者の断続的な回帰がやり直しで隠れる。ほかのテストの listener に port を取られた起動の扱いは O2 に任せる）。
- `internal/cli` の hub の役（`hub_test.go` の `hubSetup.start`）は、いまのまま `SysProcAttr` なしで起動する【読んだ】。子の `Setsid` は `StartExec` の中にあるので、cli のテストの起動を変える必要はない（いまの cli のテストが `Setsid` の子で通ることは【PR #36 のレビュー（2回目）の実測】）。

### 8.4 別の uid（自動にできるか）

- **Linux:** `dev` コンテナは root で動くので、`SysProcAttr.Credential` で uid 65534 の相手を起動できる。ただし、`go test` のテスト用バイナリはコンテナの `/tmp` の 0700 のフォルダにあり、uid 65534 は実行できない【レビューの実測。PR #33 のコメント §11】。テストの中で、テスト用バイナリを `os.MkdirTemp` のフォルダに写し、そのフォルダを `chmod 0755` にして起動する形なら書ける【推測】（`os.MkdirTemp` が作るフォルダは 0700 なので、chmod が要る。PR #36 のレビューの細部 16）。**root のときだけ走らせ、そうでなければ skip** する（CI の ubuntu のランナーは root でない【推測: GitHub の hosted runner は `runner` ユーザー】ので、CI では走らない。`scripts/dev.sh check` では走る）。子がふつうのユーザーの組（調査メモ §10）も、同じ形で書ける【推測】。ただし、**確認の側（Find を行うプロセス）と子は同じふつうの uid にし、相手だけを別の uid にする**（本番と同じ形。子だけを別の uid にすると、§4.2 の「子が別の uid になる」の条件になり、別のことを試すことになる）。テストのプロセス（root）から、写しのテスト用バイナリを uid X で起動し、その中で `StartExec` と Find を行い、相手を uid Y（X と別）で起動する形【推測】。書くのは O1（§9.1）。**必須の組:** (1) 確認の側と子が root、相手が uid 65534。(2) 確認の側と子が同じふつうの uid、相手が別のふつうの uid。(1) が書けないときは、O1 を merge に出す前にオーケストレーターに報告する。(2) が書けないときは、O1 の PR の本文に理由を書き、§11.2 の未確認に残す【(A)。2026-12-05 のレビューの後に足した。まだレビューを経ていない】。O1 への手がかり: uid 65534 で起動する相手の `Dir` は、写しを置いた 0755 のフォルダにする（既定のままだと、cwd がテスト用バイナリの cwd（`dev` コンテナでは bind mount のパッケージのフォルダ）になり、uid 65534 がそこに `chdir` できない恐れがある）【(A)。2026-12-05 のレビューの後に足した。まだレビューを経ていない】。
- **macOS:** 別のアカウントが要る（ホストにアカウントを作らない決まり）。**手動の手順として `docs/manual-test.md` に足す**（O2。§10.4）: 2つ目のユーザーで、各形（`127.0.0.1` の素、`127.0.0.1` の `SO_REUSEPORT`、wildcard、v6only の `[::]`）の bind を試し、場合ごとに期待値を分けて見る【(A)。2026-12-05 のレビューの後に足した。まだレビューを経ていない】:
  - **相手の bind が失敗した**（子が listen している port に、`127.0.0.1` の素か `SO_REUSEPORT` で並べようとした。`EADDRINUSE` の見込み）: hub の確認は通り、hub 経由の要求は子に届く。
  - **相手が子と並べた**（wildcard、v6only。§3.3.5 のとおり、`127.0.0.1` への接続は受けない見込み）: hub の確認は通り、hub 経由の要求は子に届き、相手が受けた接続は 0。
  - **相手だけが port を持つ**（子の起動の前に取った、子が listener を閉じた後に取った）: 確認が断る形を見るには、手順で条件をそろえる。起動のとき: 相手が有効な ready の応答を返し（`ready_path` の 200。空なら何でも）、子は bind に失敗しても Find まで生きている（§8.3 の S1 と同じ子の役）→ `StageOwner`。運転中: 子は listener を閉じても生きていて、hub への新しい要求が新しい接続で Recheck に進む（§8.3 の R3 と同じ形）→ 502 `upstream_not_verified`。子が先に終わったときに見える結果（起動のときの `StageExited`、運転中の `Done` の後の 503 `upstream_exited`。§6.3 の 3）も正しい結果（hub は相手に転送していない）。どの場合も、相手に届いたトークンは 0（④で断った接続は、張られた後に何も書かれずに閉じる。§3.1）【(A)。2026-12-05 のレビューの後に足した。まだレビューを経ていない】。
  - 上のどれにも当たらない結果（たとえば、子が listen している間に相手の `127.0.0.1` の bind が通った）は、記録して報告する（確認の前提が崩れている）。

### 8.5 macOS のコードを CI で見えるようにする（判断点 8 = (a)。PR は O0）

- いまの CI と `scripts/dev.sh check` は、darwin のファイル（`_darwin.go`、`.s`）をコンパイルしない【読んだ: `.github/workflows/ci.yml`、`scripts/dev.sh`】。`scripts/test-darwin.sh` を回さない PR では、macOS のコードが壊れても気づけない。
- 決定: CI の Linux のランナーと `check` に、darwin の静的検査を足す（実行はしない。ビルドと静的検査だけ）。足すコマンドは、`GOOS=darwin GOARCH=arm64 go vet ./...`、`GOOS=darwin GOARCH=amd64 go vet ./...`、`GOOS=darwin golangci-lint run`（コマンドの形はこのメモの (A)。見せた文面は「macOS 向けのコードの静的な検査を、Linux の CI に足す」）。【実測】いまの main（`5324d30`）に対して、この3つ（lint は `GOARCH=arm64`）は `dev` コンテナで通った（vet は何も言わず、lint は `0 issues`。ネットワークも macOS の SDK も要らない）。試作の package では、darwin amd64 の vet と `go test -c` が通り、lint は試作の書き方（errcheck、gofmt、revive）だけを言い、libproc の部分（linkname、`cgo_import_dynamic`、asm）には何も言わなかった。
- **CI の workflow の変更になる。** ほかの変更と分けて O0 に置く（§9）。PR の本文と報告で明示し、merge にはユーザーの確認が要る（CLAUDE.md）。macOS のランナーは足さない（relay のメモの B5。ユーザーの決定）。

## 9. PR の分け方

1本にすると、製品のコード（約 600〜800 行【推測】）とテスト（約 600 行【推測】）に、3つの package と README、CI が混ざる。**持ち主の確認は2本（O1、O2）に分け、続けて入れる。CI の workflow の変更（判断点 8）は、ほかの変更と分けて O0 にする。** 決定の記録（README §10 など）は、R（`m2-readme-decisions`。オーケストレーターが出す。§10.1.3）が入れる（§10.4）。どれも MCP host の確認（C1〜C8）に左右されない（ユーザーの決定で、port の持ち主の確認は、確認を待たずに先に進める側。§10.1.1 の「relay の側の決定」の A）。

- **D53 の「M2 の最初の PR」を、O1＋O2 の2本の組と読む**（PR #36 のレビューの細部 19）。O0 は CI の検査だけで、持ち主の確認そのものではない。オーケストレーターの判断で足りる見立てだが、ユーザーへの報告で一言添える。
- **O1 だけが入った main は壊れない**【読んだ: `run.go` と `server.go`】: O1 は子の `Setsid`、`StartExec` の ready の後の Find と、`Upstream.Dial` を足すが、`hub.Server` はまだ `Dial` を使わない（いまの transport の dial のまま）。そのため、O1 だけの main では、子の session と ready のときの確認だけが効き、運転中の確認と自己試験はまだない。確認が働かない環境では、自己試験の終了コード 1 ではなく、`StageOwner` の終了コード 2 で起動を断る（fail-closed のまま。ただし secret の解決の後なので、1Password の承認が出た後に断る）。子の `Setsid` だけでは、いまのテストは変わらない【改訂の実測・PR #36 のレビュー（2回目）の実測。§7.2】。テストの子の役は確認を通る（§8.3 の表の後の注）。**ただし、ready の後の Find で、`internal/hub` の `TestRunTakenAfterReady` は落ちる。O1 がこのテストを書き換える（helper の `portTaken` は変えない）**（(A)。O1 の実装で分かった（2026-12-06）。オーケストレーターの許可。§8.3 の表の後の注）。

### 9.1 PR の一覧

| PR | ブランチ（案） | 触るファイル | 依存 | 完了条件 |
|---|---|---|---|---|
| O0 | `m2-ci-darwin-vet` | `.github/workflows/ci.yml`、`scripts/dev.sh`（`check` の中身）、`README.md` の §14.2 の `check` の行（中身の説明だけ） | なし（いまの main で、足すコマンドが通る【実測。§8.5】） | CI と `check` が、§8.5 の3つのコマンドを回して通る。PR の本文の先頭に「CI の workflow の変更を含む」と書く |
| O1 | `m2-owner-check-upstream` | `internal/upstream/`（`owner.go`、`owner_linux.go`、`owner_darwin.go`、`owner_other.go`、`libproc_darwin.go`、`libproc_darwin_arm64.s`、`libproc_darwin_amd64.s`、`exec.go`（子を `Setsid` で起動、その doc comment、ready の後の Find、`Dial`、latch と `Err` の契約、hooks）、`docker.go`（素の `Dial`）、`upstream.go`（`StageOwner`、`ErrNotVerified`、`OwnerError`、`OwnerCheckBudget`、`CheckOwnerSupport`、`Upstream.Dial`、`Err` の doc comment）、`main_test.go`（子の役の合図、子の session と端末の報告、hub の役）、`owner_test.go` ほか）。`internal/hub` は、`hub.Server` が `Dial` を使うまで触らない（`leftUpstream` と `cancelOnStop` は埋め込みで通る）。例外は `internal/hub/run_test.go` の `TestRunTakenAfterReady` の書き換え（(A)。O1 の実装で分かった（2026-12-06）。オーケストレーターの許可。§8.3 の表の後の注） | 着手: なし（O0 の merge を待たない）。merge: O0 の後（W0。下） | §8.2 と、§8.3 のうち `upstream` で作れる場面（S1〜S4、R1〜R3、J の3行、子の session と端末、G、G'、隙 A）。Linux の `check`、`scripts/test-darwin.sh`（`--race` を含む）。O0 の merge の後の main に合わせて、CI と `check` の darwin の vet と lint（O0 が足したもの）が通る（O0 の merge の前の作業中は、§8.5 の3つのコマンドを `scripts/dev.sh` で手で回す）。`owner_other.go` のビルド: `scripts/dev.sh env GOOS=freebsd GOARCH=amd64 go vet ./internal/upstream/`（テストのファイルも含めてコンパイルする。いまの main で通ることを確かめた【実測。2026-12-05】）。§8.4 の Linux の別 uid のテスト（必須の組と、書けなかったときの扱いは §8.4）【(A)。2026-12-05 のレビューの後に足した。まだレビューを経ていない】 |
| O2 | `m2-owner-check-hub` | `internal/hub/`（`run.go`（prepare の自己試験、`Dial` の受け渡し、`runHooks`、運転中の失敗のログの文）、`server.go`（`Dial`、code、reason）、テスト）、`internal/cli/`（終了コードのテスト。`ExitUpstreamExited` の doc comment。`hub.go` のフラグは触らない）、`README.md`（§10.4 の O2 の分）、`docs/manual-test.md`（§8.4 の手順と、前景の hub の端末の手順。§7.4） | O1 | §8.3 の hub と cli の行。exec の完了条件のテストが、確認を通って通る。`scripts/test-darwin.sh ./internal/upstream ./internal/hub ./internal/cli`（`--race` を含む）。`docs/manual-test.md` に前景の hub の端末の手順を足す（O2 の merge の確認のときに、オーケストレーターがユーザーに実行を頼む。§7.4） |

- **O0 を別の PR にする理由（このメモの判断。(A)）と、順番（オーケストレーターの取り決め。§10.1.3）:** CI の workflow の変更は、ほかの変更と分けて O0 にする。理由: (1) CI の workflow の変更を含む PR は、merge のときに PR の本文と報告で明示し、ユーザーの確認を得る（CLAUDE.md）。分ければ、O1、O2 の merge は CI の変更を含まず、O0 の差分は数行で、ユーザーが見分けやすい。(2) 先例: M1 の race detector（M1 のメモの U4）は、CI の workflow を変える PR（`m1-race`、PR #14）を別に作り、差分を見せて merge の確認を取った。(3) O1 に依らない（いまの main で通る【実測】）ので、先に入れられる。**merge の順は O0 → O1 → O2**（W0。オーケストレーターの取り決め。§10.1.3）。**着手は、O1 も O0 の merge を待たない**（実装の第1波は O0、O1、Q1。relay のメモ §13.2 と同じ）。O1 の merge が O0 の後なのは、O1 の完了条件が O0 の足した darwin の検査に依るため（O1 の darwin のコード（libproc、asm）を、O1 の PR の CI が見る）。D53 の「M2 の最初の PR」は、持ち主の確認そのものの O1、O2 を指す。
- **relay の PR（relay のメモ §13）との順番:** W0 は O0 → O1 → O2 の3本（オーケストレーターの取り決め。§10.1.3。relay のメモ §13.1 の W0 も同じ書き方）。relay の Q1 と R は W0 と並行してよい。**Q2 は O2 の merge の後**（`internal/hub/run.go`、`server.go` を両方が触る）。名前は重ならない（§10.3.1 の (5)）。O2 は `internal/cli/hub.go` のフラグを触らない（判断点 7 = (e)）ので、Q2 との重なりは `run.go`、`server.go`、README と、`hub.go` の小さな部分（O2 は `ExitUpstreamExited` の doc comment を直す）。**hub の入口の断りの `Connection: close`（relay のメモの B8。ユーザーの決定で入れる）は、Q2 に入れ、O2 には入れない**（オーケストレーターの決め。§10.1.3）。
- **relay がない間:** 確認は hub の起動のされ方に依らないので、`hub.Run` のテスト、cli のテスト、手動の確認は、いまの形のまま確認を通る。relay の PR が持ち主の確認のために確かめることはない（relay のメモの `session_leader` のテストは要らない。§10.3 の 6）。
- **README:** 決定の記録（§10 の判断、D53 の末尾の参照、§11、§12 の M2 の前提の文）は、R が入れる（2本のメモの分を1本で。D の番号は R が全部振る。§10.1.3）。実装が入って初めて正しくなる文（§5.2、§7 の exec の行、§8 の終了コード 3、§12 の M4、§14.1）は O2 が入れる。§14.2 の `check` の行は O0 が入れる（§10.4 の表の「入れる PR」の列）。O0、O1、O2 は、README §10 に新しい判断を足さない。

### 9.2 どの PR にも共通の決まり

- このメモの PR（#36）を main に入れてから依頼する。実装の PR は、このメモを触らない。§5 の契約や、ここに書いた決まりを変えたくなったら、実装の前に報告する。
- hub が書くもの（ログ、エラー、応答）に出さないものは、§5.4 と CLAUDE.md の「secret の扱い」のとおり。テストのダミーの token は `github_pat_dummy` で始める（§8.1）。
- `scripts/dev.sh check` を通す。O1 と O2 は、`scripts/test-darwin.sh ./internal/upstream ./internal/hub ./internal/cli` と、`--race` を付けた同じ実行も通す（§8.1）。
- 本物の `op`、Docker のコンテナ（`dev` 以外）、MCP host は使わない。`op` と `docker` を名前で実行するテストは、解決先が代役であることを確かめる（CLAUDE.md）。
- 下の「任せる」は、担当者が決めてよい点。決めた内容は、PR の本文に1行ずつ書く。

### 9.3 PR ごとの決まりと、任せる点

**O0（`m2-ci-darwin-vet`）**
- 決まり: §8.5 の3つのコマンドを、CI の Linux のジョブと `scripts/dev.sh check` の両方に足す（CI と `check` は同じ内容にする。CLAUDE.md）。macOS のランナーは足さない。実行はしない。`go.mod`、`.golangci.yml`、Go と golangci-lint の版は変えない（新しい image の pull はない）。PR の本文の先頭に「CI の workflow の変更を含む」と書く。CLAUDE.md の `check` の説明（build、vet、test、race、lint）を直す案は、PR の本文に書く（CLAUDE.md は触らない）。
- 任せる: CI の step の置き場所（vet のジョブに足すか、lint のジョブに足すか）、`check` の中の順番。lint の `GOARCH` の扱い（`GOARCH` なしの `GOOS=darwin golangci-lint run` は、`dev` コンテナ（arm64）では darwin/arm64、CI の ubuntu（amd64）では darwin/amd64 を見る。「CI と `check` は同じ内容」を文字どおりにするなら、`GOARCH` を固定するか、両方を回す）。

**O1（`m2-owner-check-upstream`）**
- 決まり: §3（確認の仕組み）、§5.1 の `internal/upstream` の宣言と契約（`Dial`、`Err`、`OwnerError`、`StageOwner`、`OwnerCheckBudget`、`CheckOwnerSupport`、非公開の差し替え口）、§5.2、§7.1（子を `Setsid` で起動する。`Setpgid` と併用しない。docker の CLI と `op` は変えない）、§8.1〜§8.3 の O1 の行と §7.4 の O1 の行。§8.4 の Linux の別 uid のテスト【(A)。2026-12-05 のレビューの後に足した。まだレビューを経ていない】。`internal/hub` を触らない。着手は O0 の merge を待たない。merge は O0 の後（完了条件が O0 の足した検査に依る）。`owner_other.go` は、第三の `GOOS`（freebsd）の vet でビルドを確かめる（CI には足さない。足すなら CI の workflow の変更で O0 の範囲になり、判断点 8 の見せた文面（macOS 向けのコードの静的な検査）を超える。`owner_other.go` は常に断るだけの小さなファイルで、O1 の手での確認で足りる）【(A)。2026-12-05 のレビューの後に足した。まだレビューを経ていない】。
- 任せる: ファイルの内部の構成。テストの差し替え口の細かな形（§5.1 の非公開の口の範囲で）。「子の session と端末」のテストで、hub の役に制御端末を持たせるか（pty を開けるか。§7.4）。

**O2（`m2-owner-check-hub`）**
- 決まり: §5.1 の `internal/hub` の宣言（`ServerOptions.Dial`、`ErrUpstreamNotVerified`、`runHooks.checkOwnerSupport`）と `internal/cli` の分、§5.3、§5.4（code、ログの固定の文）、§6.3 の 4（level ERROR と固定の文は relay との契約。変えない）。`RunOptions` と cli のフラグは足さない（判断点 7 = (e)）。README と `docs/manual-test.md` は §10.4 の O2 の分だけ（README §10 に新しい判断を足さない。判断は R）。前景の hub の端末の手順は、O2 の PR の本文に「merge の確認のときに、ユーザーに実行を頼む」と書く（§7.4）。その確認でユーザーが M4 に回すことを選んだら、O2 の README の文（§12 の M4 の行）を、その場で O2 の中で直す。hub の入口の断りの `Connection: close` は入れない（Q2）。**O2 を出す前に、オーケストレーターが「docker 方式を勧める」文の見直しをユーザーに聞く**（§10.1.4）。README §7 の docker の行は、その答えに合わせる。
- 任せる: `hub.Run` の中の包み方（`upstream.ErrNotVerified` を `ErrUpstreamNotVerified` に包み直す形）。張った後の確認（④）を hub の流れで当てる口が要るか（§8.3。要るなら、口の形は O2 で決める）。

## 10. ユーザーの決定、このメモが決めたこと、relay のメモへの要求、README に入れる変更、採らなかった案

### 10.1 ユーザーの決定（2026-12-05）

ユーザーは 2026-12-05 に、オーケストレーターが2本の設計メモ（このメモと relay のメモ）から整えた 16 の判断点に、「推奨どおり」と答えた。このメモの判断点 1〜8 は、すべて前の版の推奨の選択肢に決まった（7 は (e)）。

下に、ユーザーに見せた文面のうち、このメモに関わるものを、そのまま写す。出どころは、オーケストレーターの記録（scratchpad の `orchestrator/m2-decisions.md`。一時フォルダにあり、日をまたぐと消えるので、ここに写した）。**決定の範囲は、見せた文面を超えて広げない。** 見せた文面にない細部（終了コードの番号、検査のコマンド、テストの形など）は、このメモの (A) で、ユーザーの決定の一部ではない（レビューを通っていて、ユーザーはこのメモの PR の merge のときに、まとめて確認する）。

#### 10.1.1 見せた文面（写し）

**冒頭（オーケストレーターがユーザーに伝えた文）:**

> 「推奨どおり」とお答えいただくと、既存の判断や CI が、次のとおり変わる。D53 の前提と、守りの外の範囲（1段目の B）。D14 の「M2 の前に確かめる」の文面（1段目の A）。終了コード 3 の意味（広げる。2段目の 3）。README の、lock を扱う手順（2段目の 5）。CI の workflow（検査を足す。3段目の 14）。

**1段目の B. upstream を、独立した session で起動するか（D53 の前提の置き換え）**（このメモの判断点 7）

> 決定（見せた文面）: **独立した session で起動する（推奨）:** hub が upstream を起動するときの設定を、1行変えます。
> - 守りの外に残るのは、upstream 自身の子孫だけになります。D53 で守ると決めた相手は、そのまま守ります。`op` や、同じ端末のほかのプロセスも、守る側に入ります。
> - 端末で直接動かす hub でも、守りが効きます。専用のフラグは要りません。
> - 2人が別々に確かめました。同じ端末の流れのプロセスは、upstream の一族に入れませんでした（Linux と macOS で、5回中5回拒否）。既存のテストは、この形ですべて通りました。
> - まだ確かめていないのは、端末まわりの振る舞いと、確認の仕組みと組み合わせた形です。確認の仕組みそのものも、まだ組み立てていません。実装の PR のテストで確かめます。
>
> 選ばなかった選択肢: D53 のまま（hub が端末から切り離されていることを前提にする。端末で直接動かす hub は、既定では exec 方式を断り、専用のフラグを付けたときだけ、警告を出して続ける）。

**2段目（見せた表の「判断点」と「推奨」の文面。このメモに関わる行）**

| 見せた番号 | 判断点 | 決定（見せた「推奨」の文面） | このメモの判断点 |
|---|---|---|---|
| 1 | upstream に課す規則 | `127.0.0.1` ちょうどで待ち受ける。port の共有を許さない。確かめは、接続のたびに行う | 5 の (a) |
| 2 | 運転中に確認が失敗したら | 以後の転送を断り、upstream を止め、hub も止まる | 2 の (a) |
| 3 | そのときの終了コード | 3 の意味を広げる | 3 の (a) |
| 7 | 起動のときに確認が失敗したら | 止まるだけ | 1 の (a) |
| 8 | macOS での実装の手段 | 公開されている OS のライブラリを、cgo なしで呼ぶ | 4 の (a) |
| 9 | exec 方式で、secret の注入を利用者の了承つきにするか | 入れない | 6 の (a) |

**3段目（見せた表の文面。このメモに関わる行）**

| 見せた番号 | 判断点 | 決定（見せた「推奨」の文面） | このメモの判断点 |
|---|---|---|---|
| 14 | macOS 向けのコードの静的な検査を、Linux の CI に足すか | 足す（CI の workflow の変更）。8 で OS のライブラリを使うときだけ、意味があります | 8 の (a) |

**relay の側の決定（参照。このメモの §2.4、§6.2、§6.3、§8.5、§9、§10.3、§10.3.1、§10.4 が引く。見せた文面のまま）**

| 見せた番号 | 判断点 | 決定（見せた「推奨」の文面） | 対応 |
|---|---|---|---|
| 1段目の A | 実装を、MCP host の確認の前に始めるか | **確認に左右されない PR を先に進める（推奨）:** port の持ち主の確認、state dir と lock、hub に足す口、hub の起動、を先に進めます。stdio の中継の PR は、確認を待ちます。host が最初に何を送るかに左右されるためです。 | relay のメモの B6 の I2 |
| 2段目の 4 | 運転中に hub や upstream が終わったら | D26 は変えない。relay が、次のリクエストで hub を起動し直す。回数の上限は server ごとに数える（10分に3回まで） | relay のメモの B2 の K1、上限は K1b |
| 2段目の 5 | hub の起動の lock | hub に引き渡して、hub が終わるまで持たせる | relay のメモの B1 の L1 |
| 2段目の 6 | hub の起動が失敗したとき、待っていたほかのセッション | 全部が失敗で終わる（承認は最大1回。まれに2回） | relay のメモの B7 の F1 |
| 3段目の 12 | hub が入口で断る応答に `Connection: close` を付けるか | 本文のあるリクエストにだけ付ける。急がない。付けなくても、relay には実害がない | relay のメモの B8 の H1（入れる） |
| 3段目の 13 | CI に macOS のランナーを足すか | 足さない。課金が増えるため | relay のメモの B5（足さない） |

2段目の 4 について、ユーザーに見せた限定（そのまま）:

> 上限は、すべての場合には効きません。数分より長い間隔で落ち続ける upstream は、止めません。落ちるたびに承認が出ます。host が、終わった server を自動で起動し直すなら、そのたびに承認が1回足されます。host がそうするかは、MCP host の確認待ちの項目です。窓の長さと回数は目安です。M4 で、本物の upstream の落ち方を見て直します。server ごとに数える案の細かい決まりは、レビュー役の最後の確認の後に足されたものです。

#### 10.1.2 判断点ごとの決定

M1 のメモ §10.1 の形。「理由と、引き換え」は前の版の推奨の理由（レビューを通ったもの）。選ばなかった選択肢の中身と理由は §10.5。

| # | 決定（2026-12-05） | 理由と、引き換え | 採らなかった案（§10.5） | メモの箇所 |
|---|---|---|---|---|
| 1 | **(a)** 起動のときに確認が失敗したら、止まるだけ（このメモの (A) で、終了コード 2） | 偶然の衝突はまれ（頻度は未測定）で、攻めの場面ではやり直しても狙われる。引き換え: 失敗のたびに、次の起動で 1Password の承認がもう一度出る（`op` の secret がない config では出ない） | (b) hub の中で、新しい port で1回だけ起動し直す | §5.3、§6.1 |
| 2 | **(a)** 運転中に確認が失敗したら、以後の転送を断り（latch）、upstream を止め、hub も止まる | fail-loud。D26 と揃う。latch がないと当て逃げ（G）を何度でも試せる。引き換え: 止まるたびに承認がもう一度出る。ready の後に決まって確認を落とす upstream や port に居座る相手では、relay の起動し直しの上限（K1b）と口 (iii) が止める（§6.2、§10.3.1） | (b) その要求だけを失敗にする（latch なし）。(c) latch で断り続けるが、hub は止めない | §5.1、§6.2、§6.3 |
| 3 | **(a)** そのときの終了コードは、3 の意味を広げる（「運転中に upstream を失った（終わった、または port の確認が失敗して hub が止めた）」） | relay の動きは番号で変わらない（relay は自分が起動していない hub の終了コードを知らない）。人には hub のログの固定の文で原因が分かる（D47 で専用の番号を足さなかったのと同じ考え）。引き換え: README §8 の表の 3 の文と、`PhaseRuntime` の `Err` の型の契約が変わる | (b) 新しい番号 5 を足す | §5.3 |
| 4 | **(a)** macOS は、公開されている OS のライブラリ（libproc）を、cgo なしで呼ぶ | 関数名、flavor、構造体が公開のヘッダにある。arm64 の実行と `--race`、amd64 のビルド、vet、lint まで【実測】。引き換え: libproc は errno を返さず、失敗の理由を分けられない（どれも断る）。amd64 の実行は未確認 | (b) 生の `SYS_PROC_INFO` の trap。(c) cgo。(d) macOS では確認しない | §3.3 |
| 5 | **(a)** upstream は `127.0.0.1` ちょうどで待ち受ける。port の共有（`SO_REUSEPORT`）を許さない。確かめは、接続のたびに行う（hub が起動した process group の中で listen すること（R3）は D53 の規則） | OS で規則を揃える。G' を閉じる費用は 1回 約 2µs【実測】。引き換え: wildcard や `SO_REUSEPORT` の upstream は断られる（github-mcp-server は `--listen-host 127.0.0.1` が要る） | (b) Linux では wildcard を許す。(c) Linux の試しの bind を ready のときだけにする | §3.2、§3.4 |
| 6 | **(a)** A7（exec での secret の注入を、利用者の了承つきにする）は、入れない | 確認が入れば、A7 が足す守りは、守りの外に残る upstream の子孫だけで、了承を書く手間に見合わない（調査メモ §9） | (b) 入れる | — |
| 7 | **(e)** upstream の子を、独立した session（`Setsid`）で起動する。D53 の前提と、守りの外の範囲を置き換える | 守りの外が upstream の子孫だけに縮み、`op` と同じ端末のほかのプロセスも守る相手に入る。hub の起動のされ方を確かめる仕組みとフラグが要らない。子の止め方は変わらない（いまのテストが両方の OS と race で通った）。引き換え: D53 の前提の文を置き換える（README の D-OC4。§10.4）。前景の hub の子が端末を開けなくなる。端末まわりと、確認の仕組みと組んだ形は、実装の PR のテストで確かめる（§7.4） | (a) 子は `Setpgid` のまま。前景の hub は既定で exec を断り、フラグで続ける（見せた「選ばなかった選択肢」）。(b)、(c)、(d)（ユーザーには見せていない、メモの中の選択肢） | §1.2、§1.3、§7 |
| 8 | **(a)** macOS 向けのコードの静的な検査（darwin の `go vet` と lint）を、Linux の CI と `check` に足す（CI の workflow の変更） | macOS の確認は守りの半分で、`scripts/test-darwin.sh` を回さない PR でも、壊れたことに気づける。費用は CI の数十秒【推測】。引き換え: CI の workflow の変更（O0。merge のときに明示する）。amd64 は vet だけで、実行はしない | (b) 足さず、`scripts/test-darwin.sh` に頼る | §8.5、§9 の O0 |

- **既存の判断や CI が変わるもの**（冒頭の文のうち、このメモの分）: D53 の前提と守りの外（7。README の D-OC4 と、D53 の末尾の参照）、終了コード 3 の意味（3。D30 の 3 の文）、CI の workflow（8。O0）。README に入れる文は §10.4。

#### 10.1.3 オーケストレーターが決めたこと（合意済みの方針の範囲内）

- **「起動し直しても同じになる」を hub から relay に伝える口:** 口 (iii)（`hub.log` の固定の行）と (iv)（relay のメモの K1b。上限はユーザーの決定）を併せて採る（2本のメモの推奨。2026-12-05 にユーザーに伝えてある。オーケストレーター）。このメモの §6.3 の 4 の、level（ERROR）と固定の文が、2本の間の契約になる（§10.3.1）。
- **hub の入口の断りの `Connection: close`（relay のメモの B8。ユーザーの決定で入れる）を入れる PR は、relay の側の Q2**（O2 には入れない。ユーザーに伝えてある）。§9。

**オーケストレーターが決めたこと（2026-12-05。レビューの後）: README を直す PR の取り決め。** 決定を入れた差分のレビューの後に、オーケストレーターが決めた。ユーザーの決定ではなく、このメモの (A) でもない。ユーザーには、このメモの PR の merge の確認のときに伝える。relay のメモにも、同じ内容が入る（取り決めの第2版）。

1. **W0 は、O0 → O1 → O2 の3本**（§9）。2本のメモで、「O0 → O1 → O2」の書き方にそろえる（「O0、O1 → O2」とは書かない）。
2. **R（`m2-readme-decisions`）を置く。** オーケストレーターが、2本のメモの merge の後に、実装の第1波（O0、O1、Q1）と並行して出す。README だけを変える。
3. **R の範囲は、決定の記録の全部**（2本のメモの分を、1本の PR で）: README §10 に足す設計の判断（relay のメモの §15.4 の文案と、このメモの D-OC1〜D-OC7）。既存の判断への手当て（D53 に、前提と守りの外の範囲を置き換える判断への参照を足す。D53 の文面は変えない。D14 の「M2 の前に確かめる」の文面。D16 の「macOS のランナーを足すかは M2 で検討する」の文面）。計画と未決の文（§12 の M2 の「着手の前に」の文（host の確認と、持ち主の確認の前提の文の両方）、§12 の M2 の「ランナーを足すかを検討する」の行、§11 の 6 と 10）。**§11 の 10（macOS のランナー）は閉じない:** M2 では足さず、M5 の前にもう一度考える項目として残す（relay のメモの §14.2 の、オーケストレーターの扱い）。ランナーに触れる文案（D-OC7 を含む）は、ランナーの話が閉じたように読めない形にする。relay のメモの §15.1 が「すぐ入れられるもの」に挙げた、そのほかの行。**lock を扱う手順:** R は、README の lock を扱う手順の節（§4.3、§6.2）の本文を書き換えない。各節に「M2 で変わる（lock を hub に引き渡す判断への参照）」の1行を添える。本文の書き換えは、実装の後の Q6。
4. **D の番号は、R が全部振る。** 実装の PR（O0、O1、O2、Q1〜Q6）は、README §10 に新しい判断を足さない。実装の中で判断を変えたくなったら、実装の前に報告する。
5. **実装した振る舞いの記述は、その実装の PR が入れる。** O0 は README §14.2。O2 は、このメモが O2 に割り当てた README の記述（§10.4）と `docs/manual-test.md`。relay の側は Q6。R が入れた判断と食い違わないこと。
6. **R は、ユーザーの merge の確認が要る**（既存の判断や手順を変える判断を、README に入れるため: D53 の前提と守りの外の範囲（参照で置き換える）、D14 の文面、終了コード 3 の意味、lock を hub に引き渡す判断（README の lock を扱う手順が、M2 で変わる））。PR の本文で、そのことを明示する。

**オーケストレーターの扱い（2026-12-05）: B5（macOS のランナー）の時期の範囲。** ユーザーの決定は、見せた文面のまま「足さない。課金が増えるため」（§10.1.1 の 3段目の 13）。決定の前の推奨の文面にあった範囲（M2 では。M5 の前にもう一度考える）は、ユーザーに見せていないので、決定としては書かない。この答えで README §11-10 を閉じず、M2 では足さず、M5 の前にもう一度考える項目として残す（relay のメモの §14.2 と同じ扱い）。このメモの PR の merge の確認のときに、ユーザーに伝える。

#### 10.1.4 決まっていないこと

- **README の「docker 方式を勧める」文の見直し: 決定（2026-12-06。中立にする）**【(A)。O2 の実装の間に、ユーザーが決めた（2026-12-06）。オーケストレーターの許可】。README §7 の「docker 方式の port」の行を、「token を注入する upstream に、どちらの方式を勧めるかは、M4 で本物の Docker を確かめるまで決めない」に置き換えた（O2）。以下は、決める前の記録（README §7 の「docker 方式の port」の行は「D53 の確認が exec に入ったときに、この勧めを見直す」と書いていた）。O2 の PR を出すときに、オーケストレーターがユーザーに聞く。このメモは案を出さない（D53 は docker の窓への手を決めていない）。見直す材料: exec は、この確認で別のユーザーと session の外（(e) で、hub の session の中の upstream の子孫でないものも）を閉じる見込み。docker は、起動の窓は「Docker が host の port を持ち続ける」という前提のもとで、ない見込み（本物の Docker では確かめていない）。運転中の窓は M4 まで未確認。
- **docker の窓への手:** D53 のとおり、決めていない（§5.5）。
- **MCP host の確認（C1〜C8）の結果:** ユーザー本人がこれから行う。このメモの実装の PR（O0〜O2）は、確認に左右されない（§10.1.1 の 1段目の A）。

### 10.2 このメモが決めたこと（合意済みの方針の範囲内。(A)）

| 決めたこと | 理由 |
|---|---|
| 自己試験を `prepare` に置き、失敗は終了コード 1（secret の前） | 承認より前に直せる誤りを出す（README §5.3）。「何も起動していない」のまま正しい |
| Linux の行の絞り方（`127.0.0.1`、`0.0.0.0` と、その v4-mapped だけを数える）。同じ inode の行は1つに数える | 別のユーザーの DoS をなくし、漏れを作らない（§3.2.2。【実測】）。seq_file の読みの重なりで止まらない |
| Linux の解析の失敗、macOS の情報の長さの違い、バッファの上限は、すべて断る | fail-closed |
| 張る前の確認にも Linux の試しの bind を入れる（判断点 5 = (a) で、接続ごとに試すことになったため） | 費用 2µs で、相手に接続を受けさせる前に断れる（【実測】） |
| pid の使い回しの直し（fd を読んだ後に pgid と開始時刻を読み直す。Find の最後に子が reap されていないことを見る） | Find の中の隙を閉じる（§3.2.1、§3.3.5。macOS の読み方は【改訂の実測】） |
| latch を確認の中に置く | 背景の dial のエラーは要求に届かないことがある（§3.1） |
| latch の自己停止は `Stop` の呼び出しに数えない（`Err` は `*OwnerError`） | 確認の失敗が終了コード 0 にならないように（§5.1） |
| `upstream.OwnerCheckBudget`（1 秒）を公開し、relay の `hub.StartBudget` に足してもらう | relay は関数しか見ない（§10.3.1 の (4)） |
| 新しい Phase を足さない。新しい code `upstream_not_verified`（502） | 終了コードを 1〜4 に収める。relay は知らない code を汎用に扱う |
| 出してよいもの: port、子の pid、`/proc` の行の uid。相手のプロセスの名前やコマンドラインは読まない | D34 の考え方 |
| Linux 以外と macOS 以外では、exec を断る（自己試験が常に失敗） | fail-closed。配布は darwin と linux（README §12 の M5） |
| (e) のもとで、J、G、G' と端末まわりを当て直すテストと、その PR（§7.4、§8.3） | ユーザーに見せた文面の「実装の PR のテストで確かめます」を、どの PR のどのテストが担うかを決める |
| CI の workflow の変更を、ほかの変更と分けて O0 に置く（§9） | merge のときに CI の変更を見分けやすい。M1 の `m1-race` の先例 |

### 10.3 relay のメモへの要求

番号は前の版のまま（relay のメモ §11.3 が、この番号で返事をしている）。判断点 7 = (e) で要らなくなった要求は、番号を残して「要求なし」と書く。

1. **要求なし**（判断点 7 = (e)）。持ち主の確認は、hub の起動のされ方に依らない。relay は、切り離しのために hub を `Setsid` で起動してよい（relay のメモ §5.3 のまま）。前の版の「シェル（`sh -c`）などの間のプロセスを挟まない」「`--allow-shared-session` を付けない」は、(a)〜(c) のときの要求で、採らない（§10.5.7）。
2. ready の前に hub が終了コード 1 で終わったら、それは設定か前提の誤り（自己試験の失敗を含む）。起動し直しで直らないので、繰り返さない。
   - relay のメモの返事: ready の前のどの終了でも、その relay は起動し直さない。hub が 1 で終わったら、relay も終了コード 1（設定や前提の誤り）で終わる（relay のメモ §5.7、§9.2、§11.3 の 2）。待っていたほかの relay の扱いは relay のメモの B7（ユーザーの決定で F1）。
3. 終了コード 2 には、port の確認の失敗（`StageOwner`）も入る（判断点 1 = (a)）。起動し直すと 1Password の承認がもう一度出る。起動し直すなら、回数に上限を置く（承認のダイアログが続けて出ないように）。
4. 終了コード 3 には、運転中の port の確認の失敗も入る（判断点 3 = (a)）。扱いは「運転中に upstream が終わった」と同じでよい。
5. `X-Relay-Error: upstream_not_verified`（502）は、hub がその upstream を見限った印で、hub はまもなく終わる。その要求を同じ hub に送り直さない（知らない code を hub の失敗として扱う決まりのままでよい）。その要求は誰にも届いていない（§5.4）。
6. **要求なし**（判断点 7 = (e)）。前の版の「hub は ready の行に `session_leader` を出し、relay のテストは `hub.log` でそれを確かめる」は、(a)〜(c) のときの要求で、採らない（§10.5.7）。relay のメモの `session_leader` のテスト（relay のメモ §12.1、§11.3 の 6）も要らない。
7. hub の stderr をファイル（`hub.log`）に向ける（README §12 の M2 のまま）。確認の失敗の error の行と、§6.3 の 4 の固定の行は、そこに残る。
8. `hub.StartBudget`（relay の Q2 が作る）に、`upstream.OwnerCheckBudget`（O1 が公開する）を、exec のときに足す（§10.3.1 の (4)）。

#### 10.3.1 relay のメモ（PR #37。`origin/m2-design-relay` の §11.2）の要求への返事

| # | relay の要求 | 返事 | このメモの箇所 |
|---|---|---|---|
| (1) | 持ち主の確認の PR のテストは、自分で `Setsid` を付けて hub を起動する。前景の hub の扱いも、その PR で決める | **答えている。** 判断点 7 = (e) で、`Setsid` は確認に要らず、テストの起動はいまのまま。前景の hub も、フラグなしで守りが効く | §7、§8.3、§9 |
| (2) | 足した code が「upstream に何も届いていない（送り直してよい）」意味なら、明記してほしい | **明記した。** `upstream_not_verified` の要求は、upstream にも port の相手にも届いていない（POST と DELETE。GET だけは、確認を通った接続で先に書かれたものを transport が送り直した場合がありうるが、確認を通っていない相手には届かない）。同じ hub に送り直しても latch で断られる。新しい hub に送り直すかは relay が決める（relay のメモ §7.1 は、どちらにも自動では送り直さない、とした） | §5.4 |
| (3) | 運転中の確認の失敗で hub が終わるなら、起動し直しが続く場面を見てほしい。足りなければ「起動し直しても同じになる」を伝える口を相談したい | **決まった。** 続く場面はある（§6.2。判断点 2 = (a)）。口は (iii)（`hub.log` の固定の行）と (iv)（K1b）を併せて採る（オーケストレーターの決め、2026-12-05。§10.1.3）。hub の側の契約は §6.3 の 4（level ERROR と固定の文） | §6.2、§6.3 |
| (4) | 確認が起動に足す時間を `hub.StartBudget` に入れてほしい | **受ける。** 自己試験（Linux 約 1.5ms、macOS 約 50µs）と ready の Find（数 ms。group のプロセスが多いと増え、502 個で約 3ms【調査の実測】）は小さいが、余裕をもって `upstream.OwnerCheckBudget`（1 秒）を O1 が公開し、relay の Q2 が `hub.StartBudget` で exec のときに足す（`hub.StartBudget` は Q2 が作るので、O1、O2 の時点ではない）。判断点 1 = (a)（起動し直さない）なので、`ready_timeout` の2回目は要らない | §5.1、§6.1 |
| (5) | 名前とファイルの重なり | 名前は重ならない（このメモ: `Upstream.Dial`、`ServerOptions.Dial`、`ErrUpstreamNotVerified`、`OwnerCheckBudget`、`StageOwner`、`CheckOwnerSupport`、code `upstream_not_verified`。relay のメモ: `ConfigData`、`Key`、`Health.Key`、`--config-stdin` など）。このメモは `RunOptions` と cli のフラグを足さない（判断点 7 = (e)）。`internal/hub/run.go`、`server.go`、README は両方が触る（`internal/cli/hub.go` も、O2 の doc comment の分だけ小さく重なる）。順番は W0（O0 → O1 → O2）の後に Q2 | §9 |
| (6) | hub が「relay から起動された」ことを知る必要があるなら、明示の印を決めてほしい | **印は使わない。** hub は起動のされ方を見ない（判断点 7 = (e)） | §7.1 |
| (7) | health の JSON の形を変えない | **変えない**（latch から `Done` までの health に状態を足さない。§6.3） | §6.3 |
| (9) | 口 (iii) を採るなら、§6.3 の 4 の固定の文を、hub が `level=ERROR` で出すことを、契約として書いてほしい（level と文の両方） | **書いた**（§6.3 の 4。口 (iii) は採った。上の (3)） | §6.3 |
| `--lock-fd` | lock を fd 3 で hub に引き渡す案（relay のメモ §3.4、§5.1。ユーザーの決定で L1） | 持ち主の確認には影響しない。確認が見るのは socket の inode（Linux）と socket の fd（macOS）だけで、lock のファイルの fd は対象にならない。fd が upstream の子に漏れないこと（close-on-exec）は relay のメモの責任。macOS の fd の一覧のバッファは、fd が増えても §3.3.3 のやり直しで足りる | §3.2、§3.3 |

**(3) の口（採るのは (iii) と (iv)。オーケストレーターの決め、2026-12-05）:**

| 案 | 形 | 長所 | 短所 | 扱い |
|---|---|---|---|---|
| (i) code を見て止める | relay が `X-Relay-Error: upstream_not_verified` を受けたら、その relay の中では、その key の hub を起動し直さない（KindLost で終わる） | relay の中だけで閉じる。hub の変更が要らない | 一時的な失敗（§6.2 の (c)）でも止まる。ほかの relay（別のセッション）は起動し直す。`Drain` などで code を受けずに hub がいなくなった場合は分からない | 採らない（単独では足りない） |
| (ii) hub が理由を残す | hub が、運転中の確認の失敗で終わるとき、理由を state dir のファイル（例: `last-exit`。固定の語と時刻）に書く。relay は起動し直す前に読む | どの relay にも届く。M3 の `stop` と `ps` も読める | hub が state dir を知る口が要る（いまは socket のパスだけ。socket は relay のメモ §4.4 のフォールバックで state dir の外に出うる）。relay の取り決めを hub が知る | 採らない（hub の引数が増える分、(iii) より重い） |
| **(iii) `hub.log` の固定の行** | relay が起動し直す前に、`hub.log` の前の hub の行から、運転中の確認の失敗の固定の文（§6.3 の 4）を探す。level（ERROR）と文の両方が契約になる（§6.3 の 4） | hub の変更が要らない（ログの文を契約にするだけ）。relay はすでに起動の失敗で `hub.log` を読む（relay のメモ §5.7） | ログの文が契約になる。読む範囲（前の hub の分）を決める必要がある（relay のメモ §8 が決めた） | **採る** |
| **(iv) 起動し直しの間隔** | relay の起動し直しの上限（relay のメモの B2 の K1b。ユーザーの決定で、server ごとに 10 分に 3 回まで。細部は relay のメモ §8）で、確認の失敗に限らず絞る | 理由を知らなくてよい | 承認が出る回数は減るが、なくならない（ユーザーに見せた限定。§10.1.1） | **採る**（(iii) と併せる） |

- hub の側の終了コード（3。判断点 3 = (a)）は、どの口でも relay に届かない（relay は自分が起動していない hub の終了コードを知らない）。
- **relay の側の評価（relay のメモ §8 の最後の表と §14 の B2）:** (iii) と (iv) の併用。(i) は、latch から `Done` までの間に要求を送った relay にしか届かないので、単独では足りない。全部の relay に届くのは (ii) と (iii)。(iii) を採るので、§6.3 の 4 のログの行の level（ERROR）と固定の文（`the upstream was stopped because its port could not be verified`）が relay との契約になる。

### 10.4 README に入れる変更（決定済み。R、O0、O2 で入れる）

このメモの PR では README を触らない。「入れる PR」の列のとおりに分ける（§9）: 決定の記録は R（`m2-readme-decisions`。オーケストレーターが、2本のメモの merge の後に、2本の分を1本で出す。D の番号は R が全部振る。§10.1.3）、実装が入って初めて正しくなる文は O2、`check` の説明は O0。

| 節 | いまの文（要点） | 入れること | 入れる PR |
|---|---|---|---|
| §5.2 の exec の例と箇条書き | 「github-mcp-server なら `args = ["http", "--listen-host", "127.0.0.1", "--port", "${port}"]` になる（`--listen-host` を省くと全インターフェイスに bind する）」 | 「`--listen-host 127.0.0.1` は必須」に。exec の upstream の規則（`127.0.0.1` ちょうど、`SO_REUSEPORT` なし（ready の後も）、hub が起動した process group の中で listen。確かめは接続のたび。守らないと起動か運転中に断られる）を1つの箇条で足す | O2 |
| §6.2 | 「`setsid` で detach」 | 変えない（`setsid` は切り離しのため。持ち主の確認は hub の起動のされ方に依らない。判断点 7 = (e)） | — |
| §7「exec 方式の port」 | 窓の記述と「閉じる手として、listener の持ち主の確認を M2 で入れると決めた（守る相手は、別のユーザーと、hub の session の外の同じユーザー。…D53）。それまでは、この危険を受け入れている（D28、D52）」 | 実装の後の形: 確認の形（ready のときと、接続を張るたびの前と後）。守る相手（別のユーザー、hub の session の外の同じユーザー、hub の session の中で upstream の子孫でないもの（`op`、前景の hub の同じ端末のほかのプロセス））。守りの外（upstream の子孫。同じユーザーのほかの手と root は範囲の外）。確認が働かない環境（sandbox など）では exec の hub が起動しないこと。「それまでは、この危険を受け入れている（D28、D52）」を、実装が入ったことに合わせて直す | O2 |
| §7「docker 方式の port」 | 「…D53 の確認が exec に入ったときに、この勧めを見直す」 | **決定（2026-12-06。中立にする）**【(A)。O2 の実装の間に、ユーザーが決めた。オーケストレーターの許可】: どちらの方式を勧めるかは、M4 で本物の Docker を確かめるまで決めない（§10.1.4） | O2 |
| §8 の `hub` の行と終了コードの表 | `hub --config <file> --socket <path> [--name <n>]`。3 = 運転中に upstream が終わった | `hub` の行は変えない（フラグを足さない）。3 の意味を「運転中に upstream を失った（終わった、または upstream の port の確認が失敗して hub が止めた）。後始末は済んだ」に広げる。1 の例に自己試験の失敗（確認が働かない環境）を足す | O2 |
| §10 | D53 まで | 下の D-OC1〜D-OC7 の文案（番号は R が、その時の最後の番号の次から振る）と、D53 の末尾の参照 | R |
| §11 | 10（CI の macOS のランナー） | darwin の vet と lint を、Linux の CI と `check` で回すことにした（判断点 8。D-OC7。O0）。macOS のランナーは、M2 では足さない（relay のメモの B5）。項は閉じず、M5 の前にもう一度考える（オーケストレーターの扱い。§10.1.3）。relay のメモの §15.1 の表の「§11」の行（10 の文案）と、1つの項にまとめる | R |
| §12 の M2 | 「着手の前に」の持ち主の確認の項（「前提は、relay が hub を session leader として起動すること」）、本文の「exec の upstream の listener の持ち主の確認（D53）。…hub を session leader として起動することが前提」 | 「前提は…」の2か所を消し、決まった細部（このメモと D-OC1〜D-OC7）への参照に置き換える。持ち主の確認は W0（O0 → O1 → O2）で、relay の Q1 と R は W0 と並行してよく、relay の Q2 は O2 の後 | R |
| §12 の M4 | — | 確かめる項目に足す: MCP host から起動された hub で自己試験が通ること（sandbox）。本物の github-mcp-server を exec で起動して確認が通ること（`--listen-host 127.0.0.1`）。macOS の別のユーザーとの共存（手動）。前景の hub の端末の手動の確認は、ユーザーが M4 に回すことを選んだときだけ足す（既定は O2 の merge の確認のとき。§7.4） | O2 |
| §14.1 | テストの書き方の制約 | `_darwin.go` のテストは `scripts/test-darwin.sh` でしか走らないこと。別の uid のテストは root のときだけ走ること | O2 |
| §14.2 | `check` の行（「CI と同じ内容: build、vet、test、race detector つきの test、lint」） | darwin の vet と lint を足す | O0 |
| `docs/manual-test.md` | — | macOS の別のユーザーとの共存（§8.4）。MCP host の sandbox の中の自己試験。前景の hub の Ctrl-C と、端末を閉じる操作（§7.4） | O2 |

**README §10 に足す判断の文案**（R が入れる。仮の名前 D-OC1〜D-OC7。番号は R が振る。かぎ括弧の中が「判断」の欄、その後が「理由」の欄の案。括弧の日付は、ユーザーの決定の日）

- **D-OC1（確認の形と手段）:** 「exec の upstream の listener の持ち主の確認（D53）は、ready のときに、upstream の子の process group から `127.0.0.1:<port>` で listen している listener を探し（Find）、新しい接続を張るたびに、張る前と張った後に、同じ listener のままかを確かめる（Recheck）。確認が一度断ったら、以後の転送を断る（latch）。Linux は `/proc/self/net/tcp{,6}` と `/proc/<pid>/fd` を読み（`127.0.0.1:<port>` への接続を受けうる行だけを数え、同じ inode の行は1つに数える）、`SO_REUSEPORT` を試しの bind で見つける。macOS は、公開されている libproc を cgo なしで呼び、`soi_options` を見る。pid の使い回しには、fd を読んだ後に pgid と開始時刻を読み直し、子がまだ reap されていないことを見る。詳細は `docs/design/m2-owner-check.md` §3（2026-12-05。ユーザーの決定は「macOS は、公開されている OS のライブラリを、cgo なしで呼ぶ」の1つ。ready のときと接続を張るたびに確かめることと A1b' は D53。残り（Find と Recheck の形、latch、Linux の読み方と試しの bind、pid の使い回しの直し）は設計メモが決めた）」。理由: 調査メモの A1b' の部品と、設計メモの試作の実測（Linux と macOS で、G'（相手が閉じた後も）と隙 A は Recheck が断り、transport を通した G' と当て逃げでは相手に届いたトークンが 0。DoS の行（同じ uid の `[::]` v6only を子の隣に並べた形）では、絞った数え方で Find と Recheck が通った。設計メモ §3.6）。macOS の手段は、関数名と構造体が公開のヘッダにあり、番号の変わる非公開の trap を呼ばないため。採らなかった案: A1d（受けた側の socket を確かめる）。macOS で生の `SYS_PROC_INFO` を呼ぶ、cgo、macOS では確認しない。
- **D-OC2（失敗の振る舞いと終了コード）:** 「起動のとき（ready）に確認が失敗したら、hub は止まるだけ（終了コード 2。hub の中で起動し直さない）。運転中に失敗したら、以後の転送を断り、upstream を止め、hub も止まる。そのときの終了コードは 3 で、3 の意味を『運転中に upstream を失った（終わった、または upstream の port の確認が失敗して hub が止めた）』に広げる（D30 の 3 の意味の変更）。確認の失敗で upstream が自分を止めることは、hub が `Stop` を呼んだことに数えず、終了コード 0 にしない（2026-12-05。ユーザーの決定は「止まるだけ」「hub も止まる」「3 の意味を広げる」の3つ。終了コード 2 と最後の文は設計メモが決めた）」。理由: fail-loud で、D26 と揃う。latch がないと、当て逃げを何度でも試せる。relay は自分が起動していない hub の終了コードを知らないので、番号を分ける益が小さい。引き換え: 止まるたびに、次の hub の起動で 1Password の承認がもう一度出る（運転中の分は、relay の起動し直しの上限と、`hub.log` の固定の行で止める。relay のメモ §8）。採らなかった案: hub の中で新しい port で起動し直す。その要求だけを失敗にする。hub を止めずに断り続ける。新しい番号 5 を足す。
- **D-OC3（自己試験）:** 「exec のとき、hub は secret の解決の前に、確認の仕組みが働くかを、自分の listener で確かめる。失敗は終了コード 1（何も起動していない）。確認が働かない環境（MCP host の sandbox など）では、exec の hub は起動しない」。理由: 承認より前に直せる誤りを出す。その後の確認の失敗を、『確認が壊れた』でなく『子の listener でない』と読める。
- **D-OC4（upstream の子の session。D53 の前提の置き換え）:** 「**D53 の前提（relay が hub を session leader として起動する）を、hub が exec の upstream の子を子だけの session で起動する（`Setsid`）形に置き換える。** 子の group に入れるのは子の session の中のプロセス（upstream の子孫）だけになり、hub の起動のされ方（relay から、前景のシェルから、テストから）に依らずに、hub の session のほかのプロセス（`op`、前景の hub の同じ端末のほかのプロセス）も守る相手に入る。守りの外は、upstream の子孫に縮む（D53 が『新しく得るものがない』とした相手。同じユーザーのほかの手と root は、この確認の範囲の外のまま）。前景で動かす hub でも守りが効き、専用のフラグは要らない。relay は、切り離しのために hub を `setsid` で起動する（M2）が、持ち主の確認の前提ではない（2026-12-05。ユーザーの決定）」。理由: 別の session からの `setpgid` は `EPERM` で、子を `Setsid` で起動すると、J（同じ session のプロセスが子の group に入る）は、hub が session leader かどうかによらず閉じた（Linux と macOS で 5/5。PR #36 のレビューと設計メモの改訂の実測）。hub が session leader かを確かめる仕組みと、前景の hub のフラグが要らなくなる。子の止め方（group への signal）は変わらず、いまのテストがこの形で通った。D53 の理由の欄の「同じ session の同じユーザーまで閉じるのは、port を手放さない手（upstream の対応が要る）だけ」という見立ても、(e) で変わった（upstream の対応なしに、同じ session のプロセスも閉じる）。引き換え: 子は制御端末を持たない（relay から起動した hub の子は、もともと持たない）。端末まわりの振る舞いと、確認の仕組みと組んだ形は、実装の PR のテストで確かめる（設計メモ §7.4）。採らなかった案: 子は `Setpgid` のまま、hub が session leader でなければ exec を既定で断り、専用のフラグを付けたときだけ警告を出して続ける。あわせて、**D53 の行の末尾に参照を足す**（D53 の文面は変えない。D28 の「訂正した（D52）」と同じ形）: 「前提と守りの外は D-OC4 で置き換えた」。
- **D-OC5（upstream に課す規則）:** 「exec の upstream は、`127.0.0.1` ちょうどで listen し、port の共有（`SO_REUSEPORT`）を許さない（ready の後に立てることも含む）。確かめは、接続のたびに行う（2026-12-05。ユーザーの決定）。hub が起動した process group の中で listen すること（D53）。守らない upstream は、起動のときか運転中に断られる。github-mcp-server は `--listen-host 127.0.0.1` が必須」。理由: OS で規則を揃える（macOS では wildcard の子の隣に、同じユーザーが `127.0.0.1` で並べる）。接続ごとの確かめの費用は小さい（Linux の試しの bind は約 2µs）。採らなかった案: Linux では wildcard を許す。Linux の試しの bind を ready のときだけにする。
- **D-OC6（A7）:** 「exec で secret のヘッダ注入を、利用者の了承つきにする手（調査メモの A7）は、入れない（2026-12-05。ユーザーの決定）」。理由: 持ち主の確認が入れば、A7 が足す守りは、守りの外に残る upstream の子孫だけで、了承を書く手間に見合わない。採らなかった案: 入れる（D28 の変更）。
- **D-OC7（macOS のコードの静的な検査）:** 「macOS 向けのコードの静的な検査（darwin の arm64 と amd64 の `go vet`、darwin の `golangci-lint`）を、Linux の CI と `scripts/dev.sh check` に足す（実行はしない）。macOS のランナーは、M2 では足さない（§11-10。閉じずに、M5 の前にもう一度考える）（2026-12-05。ユーザーの決定は「macOS 向けのコードの静的な検査を、Linux の CI に足す」と、relay の側の「CI に macOS のランナーを足すか: 足さない」の2つ。具体のコマンド（arm64 と amd64 の vet、lint）と `check` に足すことは設計メモが決めた。ランナーの時期の範囲は、オーケストレーターの扱い）」。理由: 持ち主の確認の半分は macOS の libproc のコードで、`scripts/test-darwin.sh` を回さない PR でも、壊れたことに気づける。費用は Linux のランナーの数十秒。引き換え: macOS での実行は見ない（`scripts/test-darwin.sh` で担保する。D16）。採らなかった案: 足さずに `scripts/test-darwin.sh` に頼る。

### 10.5 採らなかった案（2026-12-05 の決定で選ばなかったもの）

番号は §10.1 の判断点。理由は、前の版の推奨の理由（レビューを通ったもの）。

#### 10.5.1 判断点 1: (b) hub の中で、新しい port で1回だけ起動し直す

- 形: 起動のときの確認が失敗したら、hub の中で、secret を持ったまま、新しい port で1回だけ起動し直す（承認は出ない）。
- 採らない理由: 偶然の衝突はまれ（頻度は測っていない）。攻めの場面では、やり直しても相手は次の port を狙える（port は `args` か `[inject.env]` の値に出て、`args` に書けばほかのユーザーからも見える）。やり直しの経路は、M1 のメモ §5.1 の「再試行しない」を変え、テストの組み合わせを増やす。relay の再起動（relay のメモ）と二重になる。この案では、起動の上限（`hub.StartBudget`）に、1回目の子の後始末（`StopGrace` + 10 秒）と、2回目の `ready_timeout` と確認がもう1回分要る。
- 見直す材料: 実際の衝突の頻度（M4 で起きるかを見る）。

#### 10.5.2 判断点 2: (b) その要求だけを失敗にする、(c) hub を止めずに断り続ける

- (b): 確認が断った要求だけを失敗にし、次の dial でまた確かめる（latch なし）。R3 の形（子が listener を閉じて生き続ける）では、新しい接続がすべて失敗し続け、利用者が気づきにくい。当て逃げ（G）を何度でも試せる。
- (c): latch で以後を断り続けるが、hub は止めない。hub が、要求をすべて断るまま生き続ける（relay は hub がいるので起動し直さず、要求ごとに error を返し続ける）。
- 見直す材料: 確認そのものが一時的に失敗する頻度（§6.2 の (c)）。多ければ、(a) は厳しすぎる。

#### 10.5.3 判断点 3: (b) 新しい番号 5 を足す

- D30 に番号を足し、`stop` と人の読み方が1つ増える。relay の動きは、どちらでも変わらない（relay は、自分が起動していない hub の終了コードを知らず、理由では分けない。relay のメモ §8、§11.3 の 4）。番号を分ける益があるのは、人と M3 の `stop` だけで（`stop` も hub の親でなく、終了コードを受け取れない。README §12 の M2）、hub のログの固定の文（§5.4、§6.3）で原因が分かるので、益が小さい（D47 で専用の番号を足さなかったのと同じ考え）。

#### 10.5.4 判断点 4: (b) 生の trap、(c) cgo、(d) macOS では確認しない

- (b) 生の `SYS_PROC_INFO`（336）と call の番号（1、2、3）は公開のヘッダになく、番号が変わると別の syscall をポインタつきで呼びうる（fail-closed にならない）。
- (c) cgo、(d) macOS では確認しない（exec を断るか、窓を残す）: 比較は調査メモ §5.1.5（このメモは、そこでの比較を引く。前の版も、(a) を推す理由は (b) との比較だけを書いていた）。

#### 10.5.5 判断点 5: (b) Linux では wildcard を許す、(c) Linux の試しの bind を ready のときだけにする

- (b): Linux では wildcard を許しても漏れにはならないが、macOS では wildcard の子の隣に同じユーザーが `127.0.0.1` で並べるので、規則を OS で分けることになる。
- (c): G'（ready の後に子が `SO_REUSEPORT` を立てる形）を受け入れることになる。閉じる費用は 1回 約 2µs【実測】で小さい。

#### 10.5.6 判断点 6: (b) A7 を入れる

- 確認が入れば、A7 が足す守りは、守りの外に残る相手（判断点 7 = (e) で、upstream の子孫だけ）に限られ、了承を書く手間に見合わない（調査メモ §9）。D28 の変更にもなる。

#### 10.5.7 判断点 7: (a)〜(c)（子は `Setpgid` のまま、hub が session leader であることを前提にする）と (d)

| 選択肢 | 守りの外に残るもの | 足すもの | D53 の文面 | M1 の使い方への影響 |
|---|---|---|---|---|
| (a) 子は `Setpgid` のまま。exec では、hub が session leader でなければ既定で起動を断る（終了コード 1、secret の前）。`--allow-shared-session` を付けたときだけ、warn を出して続ける（ユーザーに見せた「選ばなかった選択肢」） | relay から起動した hub: hub の子孫（`op`、upstream とその子孫）。前景の hub でフラグを付けた場合: 同じ session のほかのプロセスも | `getsid` の確認と `session_*.go`、`AllowSharedSession`、cli のフラグと warn、relay への要求 1 と 6、テストのフラグと cli の役の `Setsid`。「`getsid == getpid` は必要条件」は残る | 変えない（前提のまま）。§10 に前景の扱いを足す | 手動の確認は、フラグを付けるか、Linux なら `setsid mcp-repo-relay hub …`（macOS には `setsid(1)` がない【推測】）。docker には影響しない |
| (b) 子は `Setpgid` のまま。warn だけ出して続ける | 前景の hub で、同じ session のほかのプロセスが黙って残る。relay からは (a) と同じ | `getsid` の確認と warn | 変えない | 変わらない |
| (c) 子は `Setpgid` のまま。常に断る（フラグなし） | relay から起動した hub の子孫 | `getsid` の確認 | 変えない | macOS で exec を手で動かす手段が、relay ができるまでない |
| (d) hub が自分で `setsid` する | — | — | — | 採れない: 対話のシェルの job は group leader なので `setsid` は `EPERM`【読んだ: POSIX】。成功しても端末から切れ、Ctrl-C が届かない |

- 採らない理由（(e) を選んだ理由の裏返し）: (a)〜(c) は、守りの外に hub の子孫（`op` など）が残り、前景の hub の扱いに仕組み（確認、フラグ、warn）が要る。(e) は、守りの外を upstream の子孫だけに縮め、それらを要らなくする（§7）。(a)〜(c) から選ぶなら (a) が推奨だった（黙って守りが外れるより、明示させる）。
- **(a)〜(c) で作るはずだったもの（作らない。記録として残す）:**
  - hub の session leader の確かめ方: `internal/hub/session_linux.go` は `syscall.RawSyscall(syscall.SYS_GETSID, 0, 0, 0)`（Linux の標準の `syscall` には `Getsid` がなく、`SYS_GETSID` の定数だけがある【実測: go1.26.11 のソース】）、`session_darwin.go` は `syscall.Getsid(0)`、`session_other.go`。どちらも `getpid()` と比べる。`golang.org/x/sys/unix.Getsid` は使わない（`go.mod` の indirect を direct に変えることになる）。【実測】両方の OS で、テストのプロセスは leader でなく、`Setsid` で起動した子は leader と答えた（§3.6）。
  - **`getsid(0) == getpid()` は必要条件で、十分条件ではない**: シェルが `exec mcp-repo-relay hub …` すると、hub はシェルの session の leader のまま、シェルが前に起動した背景の job が同じ session に残りうる【推測】。(e) では、この問題はない。
  - `RunOptions.AllowSharedSession`（(a) だけ）: 「AllowSharedSession lets an exec upstream run when the hub is not the leader of its session. The owner check then does not protect against the other processes of the session. Ignored for docker.」
  - cli の `--allow-shared-session`（(a) だけ）と、付けたときの warn の固定の文（`the hub is not the leader of its session; the owner check of the upstream's port does not protect against the other processes of this session`）。
  - `hub.Run` の `prepare` の session の確認（`PhasePrecondition`、終了コード 1。§5.3 の表の「session leader でない」の行）と、`runHooks` の `sessionLeader func() bool`。
  - ready のログの属性 `session_leader`（`hub is ready` の行。exec のときだけ）と、relay への要求の 6（relay のテストが `hub.log` で確かめる）。relay への要求の 1（hub を `SysProcAttr{Setsid: true}` で起動する。シェルなどの間のプロセスを挟まない。`--allow-shared-session` を付けない）。
  - テスト: `hub.Run` のテストに `AllowSharedSession: true`。`internal/cli` の hub の役を `SysProcAttr{Setsid: true}` で起動し、`Setsid` なしの役で「断る」の経路を見る。§8.3 の「J（hub が leader）」（`Setsid` で起動した hub の役の外から `setpgid` を試して `EPERM`）と「前景」（`AllowSharedSession` なしの `hub.Run` で `PhasePrecondition`）の行。
  - README: §6.2 に「hub は session leader であることを前提にし、exec では、そうでなければ起動を断る」。§8 の `hub` の行に `--allow-shared-session`。§14.1 に「exec の `hub.Run` のテストは `AllowSharedSession` を付ける」。

#### 10.5.8 判断点 8: (b) 足さず、`scripts/test-darwin.sh` に頼る

- macOS のコードが壊れても、`scripts/test-darwin.sh` を回さない PR では気づけない。macOS の確認は守りの半分なので、静的な検査だけでも CI で見る。macOS のランナー（実行を見る）は、relay のメモの B5（ユーザーの決定で、足さない）。

## 11. 未確認のこと、危険、M3 と M4 への申し送り

### 11.1 このメモの作業で確かめたこと（条件）

- **【実測】の条件:** `dev` コンテナ（Linux arm64、Go 1.26.11、root）と、この Mac（macOS 27.2.1、arm64。`scripts/test-darwin.sh` でクロスビルドしたテスト用バイナリ。race なしと `--race`）。worktree の一時フォルダの試作の package（コミットしていない。終わった後に消した）。stub の `op` を PATH の先頭に置いた（記録は空）。本物の `op`、Docker のコンテナ（`dev` 以外）、MCP host は使っていない。
- 確かめたこと: §3.6 の表。あわせて、Linux の標準の `syscall` に `Getsid` がないこと（`SYS_GETSID` の定数だけ。darwin にはある）。darwin の arm64 と amd64 の `go vet`、amd64 の `go test -c`、darwin amd64 の `golangci-lint`。`net/http` の `dialConnFor` が、渡せなかった dial のエラーを捨てること（読んだ）。
- 試作で確かめていないこと: J、S1〜S4、R1〜R3（調査の実測を引いた）、`StartExec`、`hub.Server`、`hub.Run` に組んだ形。
- PoC の原本は、いまは main の `docs/investigation/m1-port-window-poc/` にある（このメモの最初の作業の時点では scratchpad にしかなかった）。このメモが引く PoC の数字は、調査メモの節から引いた。
- **【改訂の実測】の条件:** 同じ `dev` コンテナと Mac（race なしと `--race`。`--race` は `internal/upstream` の写しだけ）。worktree の一時フォルダの package 2つ（コミットしていない。終わった後に消した。写しは scratchpad の `m2-design-owner-check-rev/`）: (1) J の形と `Setsid` の影響を見る package（§7.2 の表）と、macOS の `PROC_PIDTBSDINFO`、Linux の stat の starttime の読み（§3.2.1、§3.3.5）。(2) `internal/upstream` の写しで、`exec.go` の `Setpgid: true` を `Setsid: true` に変えただけのもの（そのテストを全部回した）。stub の `op` を PATH の先頭に置いた（記録は空）。本物の `op`、Docker のコンテナ（`dev` 以外）、MCP host は使っていない。
- 改訂で確かめていないこと: 確認の仕組みと `Setsid` を組んだ形（O1 のテストで当てる）、制御端末の振る舞い（§7.3 の【推測】。O1 のテストと、O2 が足す手動の手順で見る。§7.4）、pid の使い回しの直しを入れた Find（読み方の部品だけ。O1 の `TestOwnerPidReuse`）。`hub.Run` と cli を `Setsid` の子で回すことは、PR #36 のレビュー（2回目）が `internal/hub` と `internal/cli` のテストで確かめた（§7.2）。
- 改訂で読んで確かめたこと: latch が `Stop` を通ると終了コード 0 になる経路（§5.1）。`net/http` の `shouldRetryRequest` と `isReplayable`（§5.4）。

### 11.2 未確認と危険

- **組んだ形の「閉じる」は見込み。** 部品と試作の実測からの見込みで、O1 と O2 のテスト（§8.3）で当て直す。
- **macOS の別のユーザーとの共存:** 確かめていない（アカウントを作れない）。確認は自分の group しか読まないので判定はできるが、別のユーザーが `127.0.0.1` に並べられるかは、同じユーザーでの共存の実測と XNU の記憶に頼っている。手動の確認（§8.4）。
- **macOS の amd64:** ビルド、vet、lint まで。実行していない（offset は固定長の型と LP64 で同じ見込み【レビューの読んだ】。自己試験が毎回の起動で確かめる）。
- **macOS のほかの版:** offset は 27.2.1 の arm64 で求めた。版が変わってずれれば、自己試験が失敗して exec の hub は起動を断る（漏れにはならない）。
- **libproc の errno:** 取れないので、失敗の理由（権限、プロセスがない、fd がない）をログで分けられない。
- **sandbox の中の hub:** MCP host の sandbox の中で `/proc` や `proc_info` が読めないと、自己試験が失敗し、exec は使えない（M4）。docker は影響を受けない。
- **本物の github-mcp-server を exec で:** M4。
- **確認の一時的な失敗の頻度:** 分かっていない。多ければ、運転中の失敗で hub を止める決定（判断点 2 = (a)）は厳しすぎる（見直す材料。§10.5.2）。
- **Linux の `hidepid`、dumpable でない upstream、別の network namespace:** 断る方に倒れる見込み【推測】。試していない。`hidepid` のある `/proc` は、自動テストにも PoC にも入っていない。
- **自動テストにも PoC にも入っていない場面（ほかのレビューから）:** Linux の別 uid の組で、子がふつうのユーザーの場合（調査で実測したのは、子が root の組だけ。O1 の、root のときだけ走るテストで当てる。必須の組は §8.4）。孫だけが listen する upstream（shell の wrapper、`npx`。孫が group に残っていれば通る見込み【推測】。§4.2）。`hidepid` のある `/proc`（上）。
- **Linux の費用:** 接続ごとに約 1ms（`/proc` の全行に比例）。ソケットの多い機械では増える。必要なら `sock_diag`（C）。
- **pid の使い回し（直した後に残る隙）:** Find の中の隙は、pgid と開始時刻の読み直しと「子が reap されていない」の確かめで閉じる（§3.2.1、§3.3.5。(A)）。読み直しの pgid だけでも閉じる見込み【推測。コードと POSIX の記憶から】: 子が reap されていない間、子の pid（＝ group の番号）はほかに割り当てられず、その group に入れるのは同じ session のプロセス、つまり子の子孫だけ（守りの外。判断点 7 = (e)）なので、pid を得た session の外の相手の pgrp は子の pid にならない。開始時刻は二重の守り（Linux の starttime は clock tick（ふつう 10ms）の単位、macOS は µs の単位【改訂の実測】）。残るのは、(2) Linux の Recheck は inode だけを見る。子の listener が閉じた後に、別の socket が同じ inode の番号を得て、同じ port で listen する場合（inode の番号は増えていく数で、使い回しは現実的でない見込み【推測】）。作ってはいない。(3) macOS で「子がまだ reap されていない」を `processGroup.reaped()`（`os.Process.Signal(0)`）で見るとき、`wait4` が戻ってから Go の `os` が done の印を立てるまでの、ごく短い間は、`kill(pid, 0)` が使い回された pid に当たりうる【推測: PR #36 のレビュー（2回目）。Go の `os` の darwin の作りの記憶。Linux は pidfd なので当たらない見込み】。数 µs の間に同じ pid が使い回される必要があり、実害はない見込み。
- **子が張る前と張った後の間だけ `SO_REUSEPORT` を立てて戻す形（PR #36 のレビューの細部 13）:** ② と ④ は、その時点の検査。子が ② の後に `SO_REUSEPORT` を立て、相手が bind・accept・close し、④ の前に子が旗を外すと、④ の試しの bind は `EADDRINUSE` で通りうる（Linux は立てた後に外せる【PR #36 のレビュー。試していない】）。upstream 自身の普通でない動き（規則 R2 を、確認の間だけ破る）で、守りの外の upstream が協力する形なので、受け入れて書くだけにする。macOS も、④ の時点の `soi_options` を見るだけなので同じ形【推測】。
- **Linux の試しの bind と、子が持つ接続（§3.2.4）:** (A)。O1 の実装で分かった（2026-12-06）。オーケストレーターの許可。`SO_REUSEADDR` を立てた試しの socket が、子の接続で隠れない形は、子の listener に `SO_REUSEADDR` がある（Go の既定）場合で確かめた。子の listener に `SO_REUSEADDR` がない場合は、accept した接続にもなく、試しの bind はその接続とぶつかるが、同じ uid の相手もぶつかって並べられない見込み【推測: Linux の bind の衝突の規則の記憶。試していない】。別の uid の相手は、`SO_REUSEPORT` で並べられない（uid が違う）ので、この穴に当たらない見込み【推測】。接続を持つ子で、別の uid の組は当てていない。
- **listener を継いだ worker の形（macOS）:** (A)。O1 の実装で分かった（2026-12-06）。オーケストレーターの許可。PR #46 の Codex のレビュー (6)。Find が覚えた (pid, fd) の持ち主が listener を閉じるか終わると、group のほかのプロセスが同じ socket で受け続けていても、Recheck は「変わった」で hub を止める（§3.3.5 の残る制約）。偽陽性で、漏れではない。Find は開始時刻のいちばん古い持ち主を覚えるので、親が listener を持ったまま worker を作る形（よくある prefork）は当たらない見込み【推測】。親が listener を worker に渡して閉じる形は当たる。Linux は inode で見るので当たらない。
- **fork の直後の子と、自己試験:** (A)。同上。hub が自己試験の間に子を fork すると、自己試験が偽って失敗しうる（§3.5）。いまの `prepare` は何も実行しないので起きない【読んだ】。O2 が自己試験の呼び出しを組むときに、何も起動していない間に呼ぶこと（§3.5、`CheckOwnerSupport` の doc comment）。
- **Linux の別の uid の listener と、`dev` コンテナの root:** (A)。同上。PR #46 の Codex のレビュー (1)。行の uid の一致（§3.2.2）を足した。このコンテナの root は別の uid のプロセスの fd を読めず（`CAP_SYS_PTRACE` がない見込み【推測】）、group の照合で先に断るので、uid の違う listener が group の照合を通る場面は、実際のプロセスでは作れていない。行の uid を書き換えたテスト（`TestOwnerRowOtherUID`）で、判定の分岐だけを確かめた。
- **制御端末:** relay は hub を session leader として起動する（切り離し。relay のメモ §5.3）ので、hub の session には制御端末がなく、hub と、hub の session にいる子（`op`）が端末を開くと、Linux ではそれが hub の session の制御端末になりうる【推測】（`op` が `/dev/tty` を開く場合など。M1 のメモ §11.2 の「`op` と端末」）。upstream の子も自分の session の leader なので、同じことが子の session についても言える（§7.3）。子が制御端末を持たないことは O1 のテストで見る（§7.4）。端末を開く upstream、`op` を中で呼ぶ upstream、relay の側は、relay のメモと M4 で見る。
- **端末まわりのテストの形:** 制御端末を持つ hub の役をテストの中で作れるか（pty）は確かめていない【推測】。作れなければ、端末そのものからの signal（Ctrl-C、端末を閉じる）は手動の確認だけになる（§7.4。既定では、O2 の merge の確認のときにユーザーに頼む）。
- **docker:** この確認は docker に当たらない（D53。§5.5 の扱い）。docker の窓は M4 まで未確認のまま。

### 11.3 M3、M4 への申し送り

- M3: hub が kill -9 されたときに残る exec の子の掃除（いまのまま。子を `Setsid` で起動しても、子が残ることと手がかり（ログの pid）は変わらない【改訂の実測。§7.3】）。確認が upstream を止めた後の終わり方は、運転中の終了と同じなので、M3 の idle と signal の設計に新しい形は増えない見込み。
- M4: §10.4 の M4 の行（sandbox の自己試験、本物の github-mcp-server を exec で、macOS の別のユーザー。前景の hub の端末の手動の確認は、既定では O2 で頼み、ユーザーが M4 に回すことを選んだときだけ M4。§7.4）。docker の窓の確認（README §12 の M4 のまま）。docker を勧める文の見直しの材料。
