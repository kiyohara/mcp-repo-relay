# M2: exec の upstream の listener の持ち主の確認（D53）の設計メモ

README §10 の D53（2026-12-01。ユーザーの決定）を実装するための基準。exec 方式の upstream の port の窓（README §7 の「exec 方式の port」）を、listener の持ち主の確認で閉じる。M2 の最初の PR（§9 の分け方では、続けて入れる2本）になる。`docs/design/m1-hub.md`（以下「M1 のメモ」）と同じく、実装のワーカーとレビュー役は、§2 の宣言と規則を package 間の契約として扱う。

- 改訂: 2026-12-04。PR #36 のレビュー（PR のコメント）の指摘を反映した（作者の文脈が大きくなったので、別のワーカーが引き継いだ）。主な変更: 判断点 7 に、upstream の子を `Setsid` で起動する案 (e) を足した（§7）。latch による自己停止と `Err` の契約（§5.1、§6.2）。pid の使い回しへの直し（§3.2.1、§3.3.5）。relay のメモ（PR #37）の要求への返事（§10.3.1）。
- 作成: 2026-12-04。前提は README §3、§4.2、§5.2、§6.2、§6.3、§7、§8、§10（D21、D26、D28、D30、D33、D34、D37、D43〜D53）、§12 の M2、§14、§15、調査メモ `docs/investigation/m1-port-window.md`（以下「調査メモ」）とそのレビュー3つ（PR #33 のコメント）、運転中の窓の実測（PR #32 の最後のコメント）、PoC の原本（scratchpad。§11 の付記）、M1 のメモ、main のコード（`5324d30`）。
- **範囲:** hub と upstream の側（確認の仕組み、どこで確かめるか、失敗したときに hub が何を返し、どう終わるか）。relay の側（hub の起動、再利用、失敗の見せ方）は、もう1本の設計メモ `docs/design/m2-relay.md` が決める。2本の取り決めは §1.2、relay のメモへの要求は §10.3。
- **README は変えない。** 変える案は §10.4 に並べる。
- 印: **【実測】** はこのメモの最初の作業で動かして確かめたこと（条件は §11.1）。**【改訂の実測】** は改訂の作業で動かして確かめたこと（条件は §11.1）。**【調査の実測】** は調査メモの作者の実測、**【レビューの実測】** は調査メモのレビュー役の実測（どちらも、もとの節を添える）。**【PR #36 のレビューの実測】** はこのメモのレビュー役の実測（PR #36 のコメント）。**【PR #36 のレビュー（2回目）の実測】** は改訂版の再レビューの役の実測。**【読んだ】** はコードや文書を読んだだけ。**【推測】** は確かめていないこと。**(A)** は決まっていること（D53、または合意済みの方針の範囲内でこのメモが決めたこと）、**(B)** はユーザーの判断が要ること（§10.1 に番号つきで並べる）、**(C)** は実装の後か M4 でないと確かめられないこと。
- 節の並び: §1 範囲と前提、§2 対応表、§3 確認の仕組み（OS ごと、自己試験、試作の実測、時点と費用）、§4 upstream の規則と config、§5 契約（宣言、終了コード、code とログ、docker）、§6 失敗したときの振る舞い、§7 前景で動かす hub と、upstream の子の session（判断点 7）、§8 テスト、§9 PR の分け方、§10 ユーザーに決めてほしい点・relay のメモへの要求・README の変更の案、§11 未確認と申し送り。
- **組んだ形（調査メモの A1b'）は、まだ製品のどこにも実装されていない。** このメモの作業で、A1b' の部品を1つの小さな試作（コミットしていない）に組み、テストのプロセスの中の listener で、G、G'、隙 A、DoS の行、自己試験、バッファの不足を当てた（§3.6、§11.1）。hub の流れ（`StartExec`、`hub.Server` の transport、`hub.Run`）には組んでいない。S1〜S4、R1〜R3 は、このメモの作業では当て直していない（調査の実測を引く）。J は、改訂の作業で、子を `Setpgid` で起動した形と `Setsid` で起動した形を、`setpgid` の成否だけで当てた（§7.2。確認の仕組みとは組んでいない）。**「閉じる」は、部品と試作の実測からの見込みで、組んだ後に当て直す**（§8.3）。
- **判断点 7 の答えで変わる箇所が多い。** 本文は、7 の答えで変わる箇所を「7 が (a) なら」「7 が (e) なら」の形で書き分けた（§7.4 に一覧）。

## 1. 範囲と前提

### 1.1 D53 の文面（変えない。広げない）

README §10 の D53 の「判断」の欄から、決まっていることだけを抜く（全文は README）:

- exec 方式の port の窓を、listener の持ち主の確認で閉じる（調査メモの案 X、A1b'）。hub は、upstream の port で listen しているものが、hub が起動した upstream の process group のものかを OS に問い合わせる（ready のときと、接続を張るたび）。
- D28 で受け入れた線を、「別のユーザー」と「hub の session の外の同じユーザー」まで引き上げる。hub の session の中（hub が session leader なら、hub の子孫）は守りの外。
- 実装は M2 の最初の PR。M2 の設計で、前提（relay が hub を session leader として起動する）と細部（前景で動かす hub の扱い、起動のときと運転中に確認が失敗したときの振る舞い、macOS の手段、upstream に課す規則、exec での注入を opt-in にする手を併せるか。調査メモ §9 の判断点 1、3〜6、9）を決める。
- 実装が入るまでは、D28 の受け入れのまま。
- docker 方式には、この確認はそのままでは効かない見込みで、本物の Docker での確認（M4）まで未確認のまま（docker の窓への手は、決めていない）。

### 1.2 もう1本のメモ（`docs/design/m2-relay.md`）との取り決め

- relay は、hub を **session leader として**（`setsid`）起動する。やり方は relay のメモが決める（relay のメモ §5.3。切り離しのためにも要る）。
  - **7 が (a)〜(c) なら:** これは持ち主の確認の前提（D53 のまま）。hub の側で、自分が session leader かを確かめる方法と、そうでないとき（前景の hub）の扱いは、このメモ（§5.1、§7）。
  - **7 が (e) なら:** 持ち主の確認の前提ではなくなる。hub は、upstream の子を子だけの session で起動する（§7.1）ので、hub がどう起動されたかに依らない。relay の `setsid` は、切り離しのためだけに残る。D53 の「前提」の文を変えることになる（§10.4 の D-OC4）。
- 持ち主の確認が失敗したことは、(i) hub の終了コード、(ii) `X-Relay-Error` の code、(iii) hub のログ、で relay に伝わる。relay は、理由を知らなくても正しく振る舞う作りにする（知らない code は hub の失敗として扱う。README §12 の M2）。
- **relay の側の振る舞い（hub を起動し直すか、host にどう見せるか）は、このメモの範囲の外。** このメモは、hub が何を返し、どう終わるかまでを決める。relay に求めたいことは §10.3。

### 1.3 守る相手と、守りの外（判断点 7 の答えで変わる。(a)〜(c) なら D53 のまま）

| 相手 | この確認で | 根拠 |
|---|---|---|
| 別のユーザー | 閉じる見込み | 確認は自分の group だけを読み、相手のソケットを見る必要がない。Linux は子が root、相手がふつうのユーザーの組だけを試した【レビューの実測。調査メモ §5.1.2】。macOS の別のユーザーは確かめていない（C。§11.2） |
| 同じユーザーで、hub の session の外 | 閉じる見込み | 別の session からの `setpgid` は `EPERM`【調査の実測・レビューの実測。調査メモ §5.1.3】。`SO_REUSEPORT` を使う形（G、G'）は、§3.4 の規則と試しの bind で断る【実測。§3.6】 |
| hub の session の中で、upstream の子孫でないもの（`op`、docker の CLI。前景の hub なら、同じ端末のほかの job も） | **7 が (a)〜(c) なら守りの外**（D53。前景の hub の扱いは §7）。**7 が (e) なら閉じる見込み** | (a)〜(c): 子は hub の session の中の group にいるので、J（子の group に入る）ができる。(e): 子の group は子だけの session にあり、ほかの session からの `setpgid` は `EPERM`【改訂の実測・PR #36 のレビューの実測。§7.2】 |
| upstream の子孫（upstream 自身が起動したプロセス） | **守りの外**（どの答えでも） | 子の session の中から、子の group に入れる【改訂の実測。§7.2】。upstream 自身は、注入した `Authorization` を毎回受け取っているので、子孫が新しく得るものはない（D53 の見立て）。効くのは起動の窓だけ（調査メモ §4 の注5） |
| 偶然の衝突（同じユーザーの別の hub など） | 閉じる見込み | 別の session のプロセスは group に入れず、確認が断る |
| 同じユーザーのほかの手 | 閉じない | 調査メモ §5.1.3 の「直した形でも残るもの」。この確認の範囲の外。port に効く例: hub のメモリを読む。Linux で ptrace か `pidfd_getfd` が許される設定なら、子の listener の fd を写して `accept` する（確認は、子の listener がそこにあるので通る）【読んだ: PR #36 のレビュー。試していない】 |
| root（同じ機械の管理者） | 閉じない | `CAP_NET_ADMIN`、eBPF の `sk_lookup`、pf などで接続の行き先を変えられる。この確認の範囲の外【読んだ: PR #36 のレビュー。試していない】 |

## 2. 対応表

調査メモ §9 の判断点 1〜9、§5.1.4 の直し方の表の各行、§10 の未確認のこと、README §12 の M2 の該当の項目を1行ずつ並べた。(A) 決まっている、(B) ユーザーの判断が要る（§10.1 の番号）、(C) 実装の後か M4 でないと確かめられない。

### 2.1 調査メモ §9 の判断点

| # | 項目 | 区分 | 中身 |
|---|---|---|---|
| 1 | D28 の線をどこまで引き上げるか | (A) | D53: 別のユーザーと、hub の session の外の同じユーザーまで（§1.3） |
| 2 | 採る手 | (A) | D53: 案 X（A1b'） |
| 3 | 起動のときの確認が失敗したら | (B) 1 | 推奨: 止まるだけ（終了コード 2）。自己試験は入れる（§3.5。これは (A)） |
| 4 | 運転中に確認が失敗したら | (B) 2、3 | 推奨: 以後の dial を断り（固定）、upstream を止め、hub は運転中の終了と同じ経路で終わる（終了コード 3 の意味を広げる） |
| 5 | macOS の手段 | (B) 4 | 推奨: libproc を cgo なしで呼ぶ（§3.3。amd64 のビルド、vet、lint は【実測】で通った） |
| 6 | upstream に課す規則 | (B) 5 | 推奨: `127.0.0.1` ちょうど、`SO_REUSEPORT` なし（Linux は試しの bind を、ready と、接続ごとの張る前と張った後の確認で）、hub が起動した process group の中で listen |
| 7 | docker との組 | (A) | D53: docker の窓への手は決めない。この確認は exec だけ（§5.5） |
| 8 | 入れる時期 | (A) | D53: M2 の最初の PR。2本に分ける案は §9（オーケストレーターの判断で足りる見立て） |
| 9 | A7（exec での注入を opt-in に） | (B) 6 | 推奨: 入れない |

### 2.2 調査メモ §5.1.4 の直し方の表

| 行 | 区分 | このメモでの扱い |
|---|---|---|
| J（同じ session の相手が group に入る） | (B) 7 | 7 が (a)〜(c) なら、session leader であることを前提にし、hub が `getsid(0) == getpid()` を確かめる（§5.1）。7 が (e) なら、子を子だけの session で起動し、hub の確かめは要らない（§7.1）。前の版は「(A) と (B) 7」としていたが、確かめ方そのものが 7 の答えで変わるので、(B) 7 に寄せた |
| G（Linux で子の `SO_REUSEPORT`） | (B) 5 | ready のときに試しの bind（§3.2.4）。部品は【調査の実測】、試作で【実測】 |
| G'（ready の後に `SO_REUSEPORT`） | (B) 5 | Linux は接続ごとに試しの bind（1回 約 2µs【実測】）。張る前と張った後の両方に入れることは (A)（§10.2）。macOS は再確認で `soi_options`（【実測】） |
| Linux の「行がちょうど1つ」の DoS | (A) | 数える行を、`127.0.0.1` への接続を受けうるものに絞る（§3.2.2）。規則を緩めず、漏れを作らない（試作で【実測】） |
| macOS のバッファの不足 | (A) | いっぱいなら大きくしてやり直す。上限を超えたら断る（§3.3.3。【実測】） |
| 自己試験 | (A) | secret の解決の前に行い、失敗は終了コード 1（§3.5） |
| macOS の生の trap | (B) 4 | 推奨は使わない（libproc）。`SYS_PROC_INFO` の番号は非公開 |

### 2.3 調査メモ §10 の未確認のこと

| 項目 | 区分 | いつ、どう確かめるか |
|---|---|---|
| docker の全部（起動の窓の前提、運転中の窓、host の port の持ち主、bind mount） | (C) | M4。README §12 の M4 の項目のまま。このメモは docker に手を入れない |
| hub が MCP host の sandbox の中で `/proc`、`proc_info` を読めるか | (C) | M4（host から relay と hub を動かす回）。読めなければ自己試験が失敗し、exec の hub は終了コード 1 で起動を断る（§3.5）。`docs/manual-test.md` に1項目足す案（§10.4） |
| macOS で他人のソケットが見えないのが OS か sandbox か | (C) | この確認は自分の group しか読まないので、判断には効かない。調べるなら M4 の手動の確認 |
| macOS の amd64 とほかの版での offset、別のユーザーとの共存 | (C) | amd64 はビルドと vet と lint まで【実測】（実行はできない）。offset は自己試験が毎回確かめる（§3.5）。別のユーザーは手動（§8.4） |
| 本物の github-mcp-server を exec で起動して確認が通ること | (C) | M4（exec の E2E）か、`--network none` の写しで。`--listen-host 127.0.0.1` が要る（§4.3） |
| A1b' の組み込みと場面の当て直し | (C) | 実装の PR のテスト（§8.3 の表）。部品の試作は【実測】（§3.6） |
| G' はレビュー役だけが実測 | (A)（済み） | このメモの試作で、Linux と macOS の両方で再現した【実測。§3.6】 |
| A1d、A4、A6、A8 は PoC なし | (A) | 採らない（D53 は A1b'）。A1d は §3.7 で比べるだけ |
| Linux の `sock_diag` で費用を下げられるか | (C) | 実装の後に、費用が問題になれば（§3.7）。v1 は `/proc/self/net/tcp{,6}` |
| Linux の別 uid の組で、子がふつうのユーザーの場合 | (C) | §8.4。`dev` コンテナ（root）で、子と相手を別のふつうの uid にした手動の確認か、root のときだけ走るテスト |

### 2.4 README §12 の M2 の該当の項目

| 項目（README §12 の M2） | 区分 | 中身 |
|---|---|---|
| 「着手の前に」の、持ち主の確認の前提と細部を M2 の設計メモで決める | (A)＋(B) | このメモ。細部のうち方針に関わるものは §10.1 |
| 「exec の upstream の listener の持ち主の確認（D53）。M2 の最初の PR」 | (A) | §9 |
| macOS 固有の挙動は `scripts/test-darwin.sh` で確かめる。CI に macOS のランナーを足すかを検討する（D16） | (B) 8 | darwin の vet と lint を CI の Linux のランナーで回す案（§8.5）。macOS のランナーは足さない |
| hub の終了を待つときの終了コードの読み方（D48） | (A) | 持ち主の確認は終了コードの意味を 1〜4 の中に収める（§5.3）。D48 の「1 以外の 0 でない終了で残りを探す」は変わらない |
| relay が hub の応答を読むときの決まり（知らない code は hub の失敗） | (A) | 新しい code `upstream_not_verified`（§5.4）は、この決まりのまま relay に届く |

### 2.5 PR #36 のレビューで足した項目

| 項目 | 区分 | 中身 |
|---|---|---|
| pid の使い回し（Find が group のプロセスを見つけてから fd を読むまで） | (A) | fd を読んだ後に、そのプロセスの pgid と開始時刻を読み直す。Find の最後に、子がまだ reap されていないことを見る（§3.2.1、§3.3.5） |
| latch による自己停止と `Err`（確認の失敗が終了コード 0 になりうる） | (A) | latch の自己停止は `Stop` の呼び出しに数えない（§5.1、§6.2） |
| `/proc/net/tcp` の読みの途中で表が変わる（行の重なり） | (A) | 同じ inode の行は1つに数える（§3.2.2、§3.2.3） |

集計（34 行）: (A) 15 行、(B) 10 行、(A) と (B) の両方 1 行（README §12 の「着手の前に」）、(C) 8 行。前の版（31 行。(A) 12、(B) 9、両方 2、(C) 8）から、J の行を (B) に寄せ、§2.5 の 3 行を足した。ユーザーに聞く点は、§10.1 の 8 つにまとめた（7 に選択肢 (e) を足した）。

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
        ②か④で断ったら: 接続を閉じ、latch を立て、upstream を止め始める（B 2）
   → DialContext が戻るまで、要求のバイト列は1つも書かれない
```

- **トークンが書かれるのは、④を通った後だけ。** `http.Transport` は `DialContext` が返した接続に要求を書く（TLS はない）。④で断った接続は、相手が `accept` していても、何も書かずに閉じる【読んだ: go1.26.11 の `net/http/transport.go`。PoC の `newForwarder` が同じ形で場面を当てた。調査メモ §5.1.1】。
- **keep-alive の接続は、確認しない。** 確認を通って張った接続の相手は、張った時点で子の listener だった（④）。使い回すのは同じ相手で、新しい相手には届かない。子が接続を閉じれば、次の要求は新しく dial し、確認を通る【調査メモ §2、PR #32 のコメント。読んだ】。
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
  - **同じ inode の行は1つに数える**（(A)。PR #36 のレビューの推奨 9）。`/proc/net/tcp` は seq_file で、読みの途中で表が変わると、行が重なったり抜けたりしうる【読んだ: PR #36 のレビュー（seq_file の一般の振る舞い）。試していない】。重なった行を2つと数えると、「候補が2つ」で断り、判断点 2 の (a) では hub が止まる。抜けは漏れにならない: 子の `127.0.0.1` の隣に並べられるのは、数えない v6only の `[::]` と、試しの bind が捕まえる `SO_REUSEPORT` だけ（§3.2.4、調査メモ §5.1.2）。読みは `os.ReadFile`（EOF まで繰り返して読む）で、1回の確認で1度だけ読む。
- **ready の確認（Find）:** 候補が**ちょうど1つ**で、その番地が `127.0.0.1` で、その inode を子の group のどれかのプロセスの fd が指していて（pid の使い回しの直しを通ったものだけ。§3.2.1）、試しの bind（§3.2.4）が `EADDRINUSE`。最後に、子がまだ reap されていない。
- **再確認（Recheck）:** 候補がちょうど1つで、inode が ready のときに覚えたもの。さらに試しの bind が `EADDRINUSE`（張る前と張った後の両方。§3.6 の注）。
- 【実測。§3.6】同じ uid で `[::]` の v6only を子の隣に並べると、LISTEN の行は 2 つになるが、絞った数え方では Find も Recheck も通った（調査メモの PoC の規則では、以後のすべての接続を断っていた）。

#### 3.2.3 読みの失敗

- **解析できない行は、飛ばさず、確認の失敗にする**（fail-closed。PoC の `listenRows` は飛ばしていた。調査メモ §5.1.4 の「Linux の解析の失敗は、断る方に倒す」）。
- `/proc/<pid>/stat` が消えた（`ENOENT`、`ESRCH`）プロセスは数えない（その間に終わった）。group のプロセスの `fd` が読めない（`EACCES`: 子が setuid で、dumpable でない、など）ときは、そのプロセスの fd は見えないので、listener が見つからず、断る（偽陽性。漏れではない）。
- `hidepid` のある `/proc` でも、自分と同じ uid のプロセスは見える【推測。§11.2】。子が別の uid になる（setuid）upstream は断られる。
- network namespace: 子が自分で別の namespace に移ると（特権が要る）、子の listener は hub の表に出ず、断る。

#### 3.2.4 試しの bind（`SO_REUSEPORT` の検出）

- hub が `AF_INET` の socket を作り、`SO_REUSEPORT` を立てて、`127.0.0.1:port` に **bind だけ**を試す（`listen` しない）。すぐ閉じる。
- 結果の読み方: `EADDRINUSE` → 子は `SO_REUSEPORT` を立てていない（通る）。bind できた → `SO_REUSEPORT` を立てた listener がいる（か、何も listen していない）→ 断る。そのほかのエラー → 断る（分からない）。
- **順番: 行の確認を先、試しの bind を後。** 行の確認が「候補がちょうど1つで、覚えた inode」を確かめてからでないと、空いた port での試しの成功を `SO_REUSEPORT` と取り違える（どちらにしても断るので漏れではないが、理由の分類が狂う）。
- Linux では、bind だけの socket は接続を受けず、試しの間も接続は子に着いた【調査の実測・レビューの実測。調査メモ §5.1.4】。
- 費用: 1回 約 2µs（Linux、`dev` コンテナ、2000 回の平均）【実測】。接続ごとの張る前と張った後の確認に入れても、行の読み（約 0.5ms）に比べて無視できる。
- macOS では使わない（`soi_options` で見える。macOS では、試しの bind をしている間、接続が子に着かずに期限切れになる【調査の実測】）。

### 3.3 macOS

#### 3.3.1 手段（B 4）

推奨は、libproc（`libSystem.B.dylib` の `proc_listpgrppids`、`proc_pidinfo`、`proc_pidfdinfo`）を **cgo なしで**呼ぶ形（`golang.org/x/sys/unix` と同じ trampoline の形）。比較は調査メモ §5.1.5。推奨の理由は、生の `SYS_PROC_INFO`（336）と call の番号（1、2、3）が公開のヘッダになく、番号が変わると別の syscall をポインタつきで呼びうること（fail-closed にならない）。libproc の関数名、flavor、構造体は、公開の `libproc.h`、`proc_info.h` にある。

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
- macOS では、子が `SO_REUSEPORT` なしで `127.0.0.1` に listen していれば、ほかのソケットは wildcard や v6only で並べても `127.0.0.1` への接続を受けない【レビューの実測。調査メモ §5.1.2】。行を数える必要はない。

### 3.4 upstream に課す規則（B 5）

- **(R1) `127.0.0.1` ちょうど**（`AF_INET` の `127.0.0.1`）に listen する。`0.0.0.0`、`[::]`、`[::1]`、`localhost` の名前解決に任せる形は断られる。両方の OS で揃える（Linux では wildcard を許しても漏れにはならないが、macOS では wildcard の子の隣に同じユーザーが `127.0.0.1` で並べるので、規則を OS で分けない）。
- **(R2) `SO_REUSEPORT` を立てない**（ready の後に立てることも含む）。
- **(R3) hub が起動した process group の中で listen する**（子自身か、group を出ない子孫）。`setsid` や `setpgid` で group を出て daemon になる upstream は断られる。7 が (e) なら、子は session leader になるので、子自身は `setsid` も `setpgid` もできない（`EPERM`。`setpgid` は【改訂の実測】、`setsid` は group leader が呼ぶと `EPERM`【読んだ: POSIX の記憶】）。子孫は group を出られ、出た後に listen すれば断られる。
- 守らない upstream は、起動のとき（R1〜R3）か、運転中（R2 を後から破った場合）に断られる。どれも fail-loud で、漏れではない。
- config の検証では確かめられない（hub は `args` を読まない。D49 と同じ理由）。規則は README §5.2 と、起動の失敗のエラーの固定の案内（§5.4）で知らせる。

### 3.5 起動時の自己試験（A）

- **何を:** hub 自身のプロセスで、`127.0.0.1:0` に2つの listener を作る（1つは素、1つは `SO_REUSEPORT` つき）。hub 自身の process group を相手に Find をかけ、(a) 素の listener が見つかり、Recheck（張った後の形。Linux は試しの bind も）が通ること、(b) `SO_REUSEPORT` つきの listener が `SO_REUSEPORT` の理由で断られること、(c) どちらでもない port（素の listener を閉じた後の port）が「listener がない」で断られること、を確かめる。作った listener は閉じる。Find の中の pid の使い回しの直し（§3.2.1、§3.3.5）も同じ経路を通るので、Linux の stat の欄と macOS の `proc_bsdinfo` の offset も、ここで確かめられる。自己試験の Find には「子がまだ reap されていない」の確かめはない（相手は hub 自身の group で、子ではない）。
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
| session leader の確かめ方 | テストのプロセスは leader でない。`Setsid` で起動した子は leader（`SYS_GETSID` の `RawSyscall`） | 同じ（`syscall.Getsid`） |
| DoS の行（同じ uid の `[::]` v6only を子の隣に） | 並べた。LISTEN の行は 2。絞った数え方で Find と Recheck は通った | 並べた。Find と Recheck は通った |
| G'（Find の後に子が `SO_REUSEPORT` を立て、相手が `SO_REUSEPORT` で bind） | 5/5: 相手が listen している間の Recheck は「別の listener」で断った。相手が閉じた後（G の当て逃げの形）は、試しの bind なしの Recheck は**通り**、試しの bind つきは断った | 5/5: Recheck は `SO_REUSEPORT` で断った（相手が閉じた後も） |
| G'＋当て逃げを transport ごと（hook で決定的に。張る前の確認の後に子が立て、相手が bind、accept、張った後の確認の前に閉じる。20 回） | トークンが相手に届いたのは 0。張った後の確認が 20/20 断った | 0。張った後の確認が 20/20 断った |
| G' の競争（hook なし。子は Find の後に立てる。相手は bind・300µs 受ける・閉じる、を 3 秒繰り返す。keep-alive なし） | 4573 件。相手が受けた接続 0、届いた 0。全件を張る前の確認（試しの bind）が断った（dial に進まなかったので、張った後の確認はこの場面では一度も働いていない） | 485989 件。相手が受けた接続 0、届いた 0。全件を張る前の確認が断った（同じく、張った後の確認は働いていない） |
| 隙 A（Find の後に子が閉じ、相手が `127.0.0.1:port` を取る） | Recheck は「別の listener」で断った | 同じ |
| バッファ（§3.3.3） | — | 64 バイトで黙って切れた。やり直しで 300 listener の中から見つけた（6 回） |
| libproc の errno（§3.3.4） | — | 失敗が 0 と errno 0 で返る |
| 費用（1回。2000 回の平均） | 試しの bind 2.1〜2.3µs、Recheck 約 0.49ms（試しの bind の有無で差なし）、素の dial 30µs | 試しの bind 6µs（macOS では使わない）、Recheck 約 1µs、素の dial 53µs |

- **張る前の試しの bind:** 試作は、張る前の確認でも試しの bind を行った（G' の競争で、それが全件を断った）。製品では、張る前の確認にも入れる（費用が小さく、相手に接続を受けさせる前に断れる）。調査メモの推奨（張った後で）より1つ多い。**区分は (A)**（§10.2）: 判断点 5 が問うのは「接続ごとに試すか（G' を閉じるか）」で、接続ごとに試すなら、張る前と張った後の両方に入れるのは、このメモが決めた細部（前の版は、判断点 5 の選択肢の中身にも書いて二重になっていた。PR #36 のレビューの推奨 10）。
- この試作は、J、起動の場面（S1〜S4）、運転中の場面（R1〜R3）、`StartExec` と `hub.Server` を通した形を当てていない（§8.3 で実装の PR が当てる）。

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

- `args = ["http", "--listen-host", "127.0.0.1", "--port", "${port}"]`（README §5.2 の exec の例と同じ）。**`--listen-host 127.0.0.1` は必須**になる（省くと R1 で断られる）。いまの README は「`--listen-host` を省くと全インターフェイスに bind する」と書くだけなので、「必須」と書く案を §10.4 に入れる。
- 本物の binary で確かめるのは M4 か、それより前の写しの確認（C）。D13 で、binary はホストに入れない。

## 5. 契約

### 5.1 package と宣言

```
cli（hub サブコマンド）─▶ hub.Run ─▶ prepare: upstream.CheckOwnerSupport()（自己試験）、sessionLeader()（7 が (a)〜(c) のときだけ）
                                     ─▶ upstream.StartExec（7 が (e) なら子を Setsid で起動。ready の後に Find）
                                     ─▶ hub.Server（ServerOptions.Dial に up.Dial を包んで渡す）
hub.Server は upstream を import しない（M1 のメモ §2 の境界のまま）。
```

- **7 の答えで変わる宣言:** (a)〜(c) なら、下の `RunOptions.AllowSharedSession`（(a) だけ）、`sessionLeader()` と `session_*.go`、cli の `--allow-shared-session`（(a) だけ）が要る。**(e) なら、どれも要らない。** 代わりに `StartExec` の `SysProcAttr` を `Setpgid: true` から `Setsid: true` に置き換える（両方を立てると、Go は子の中で `setsid` の後に `setpgid(0, 0)` を呼び、`EPERM` で起動に失敗する【改訂の実測。Linux と macOS】）。`StartExec` と `processGroup` の doc comment（「in its own process group」「started in a process group of its own (Setpgid)」）を「in a session of its own (Setsid), whose process group id is its pid」に直す。docker の CLI と `op` は `Setpgid` のまま（§7.1）。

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
	// also starts to stop the child (B 2), so that Done closes and Err wraps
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

// OwnerCheckBudget is an upper bound of the time that the self-test and the
// check at ready add to the start of an exec upstream, for the start budget
// of the relay (hub.StartBudget). 1s（§10.3.1 の (4)）。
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
  - `internal/hub` の `runHooks` に `checkOwnerSupport func() error`（既定は `upstream.CheckOwnerSupport`。自己試験の失敗を作る）。7 が (a)〜(c) なら `sessionLeader func() bool` も。
- **latch による自己停止と `Err`（PR #36 のレビューの必須 2）:**
  - 問題: いまの `Err` は「`Stop` が `Done` より先なら nil」（`exec.go` の `stopFirst`）。latch が `Stop` を呼んで子を止めると、`stopFirst` が立ち、`Err` は nil になる。`hub.Run` は `PhaseRuntime` で `cause` を `up.Err()`（nil）にし、`finish` は `cause == nil` なら nil を返すので、**運転中の確認の失敗が終了コード 0 で終わる**【読んだ: `exec.go` の `Stop`（`stopFirst = running`）と `wait`（`requested` なら `exitErr` を入れない）、`run.go` の `phase, cause = PhaseRuntime, up.Err()` と `finish`。改訂の作業で確かめた】。
  - 契約（上の `Err` の doc comment）: **latch の自己停止は `Stop` の呼び出しに数えない。**
    - latch が `Done` より先で、それより前に `Stop` が呼ばれていなければ、`Err` は `*OwnerError`。latch の後に `Stop` が呼ばれても変わらない。latch の後、止め終わる前に子が自分で終わっても（終了コードによらず）、`*OwnerError` のまま（先に決まった原因を優先する。子の終了は、たいてい latch が送った SIGTERM の結果）。
    - `Stop` が latch より先なら、`Err` は nil（いまのまま。hub 自身が止めている途中で、`Drain` の後なので Dial はもう呼ばれない見込み）。
    - `Done` が latch より先なら、`Err` は `*ExitError`（いまのまま。latch は何も変えない）。
    - latch の自己停止と、後の `Stop` は、1つの terminate を共有する（いまの `stopOnce`）。後の `Stop` は、その結果を返す。確かめられなければ `ErrLeftBehind` を包み、`hub.Run` は `PhaseCleanup`（終了コード 4）にする（いまの `finish` のまま）。自己停止には呼び手の `ctx` がないので、`StopGrace` の後に SIGKILL へ進む。後の `Stop` の `ctx` が終われば、そこで強制の停止に進む（いまの `force`）。
    - **どちらが先かは、`mu` の中の1か所で決める**（PR #36 のレビュー（2回目）の推奨 1。前の版の例は、latch が `mu` の中で `ownerErr` を入れた後、`mu` の外で `stopOnce` を呼ぶ形で、その間に `Stop` が先に `stopOnce` を取ると `stopFirst` が立ち、`Err` が nil になって契約と食い違った）。実装の形の例:
      - `Stop` は、`stopOnce` を呼ぶ前に、`mu` の中で「`done` が閉じておらず、`ownerErr` がまだ入っていない」なら `stopFirst` を立てる（いまは `stopOnce` の中で `stopFirst = running` を決めている。それを `stopOnce` の前の `mu` の中に移す）。
      - latch は、`mu` の中で「`done` が閉じておらず、`stopFirst` が立っていない」なら `ownerErr` を入れる。その後に、`mu` の外で `stopOnce` で terminate を始める（`stopFirst` は立てない）。
      - `wait` は、`mu` の中で、`stopFirst` が立っていれば `Err` を nil に、そうでなく `ownerErr` があれば `ownerErr` に、どちらでもなければ `*ExitError` にする。
      - こうすると、`Err` の答えは `mu` の中で先に印を立てたほうで決まり、`stopOnce` をどちらが先に取ったか（terminate を誰が始めたか）には依らない。terminate は1つで、結果はどちらの呼び手にも同じ。
    - **`hub.Run` で latch と `Stop` が重なる場面**【読んだ: `run.go` の手順 9 と `finish`】: `hub.Run` が `Stop` を呼ぶのは、`select` で終わり方を決めた後だけ。(1) 取り消しと重なった場合は、`canceled` が先に決まり、`finish` は nil を返す（終了コード 0。利用者が止めた）。(2) `Serve` の失敗と重なった場合は、`Done` がまだ閉じていなければ `PhaseListen`（終了コード 2）、閉じていれば `PhaseRuntime` で `cause` は latch の `*OwnerError`（`Stop` はまだ呼ばれていない。終了コード 3）。(3) `Done`（子の自分の終了）と重なった場合は、`*OwnerError` か `*ExitError` で、どちらも `cause` は nil でない（終了コード 3）。どの場面でも、確認の失敗が「何もなかった 0」になるのは、利用者の取り消しと重なったときだけ。
  - `hub.Run` は、`errors.Is(cause, upstream.ErrNotVerified)` のとき、ログの文を `the upstream was stopped because its port could not be verified` にする（いまの `the upstream exited while the hub was running` の代わり）。
- **既存の宣言で変わるところ:**
  - `Upstream` に `Dial` が増える。docker の `dockerUpstream`（`internal/upstream/docker.go`）は素の dial を返す。`internal/hub` のテストの偽物 `leftUpstream` と `cancelOnStop`（どちらも `run_test.go`）は `upstream.Upstream` を埋め込んでいるので、そのままコンパイルが通る（埋め込んだ本物の `Dial` が使われる）【読んだ。`cancelOnStop` は PR #36 のレビューの細部 11 で足した】。ほかに `Upstream` を満たす型は、テストにもない【読んだ: grep】。
  - `Upstream.Err` の doc comment: 上の契約。`errors.As(err, &*ExitError)` だけを見ていた呼び手は、この場合 false になる。いまの呼び手は `hub.Run` の `PhaseRuntime` だけで、`Err` をそのまま `cause` に入れている【読んだ】。
  - `StartExec` の doc comment に、ready の後の Find と `StageOwner` を足す（7 が (e) なら、子の session のことも）。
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

// 7 が (a) のときだけ。(b)、(c)、(e) では足さない。
type RunOptions struct {
	// ...（いまのまま）

	// AllowSharedSession lets an exec upstream run when the hub is not the
	// leader of its session (B 7). The owner check then does not protect
	// against the other processes of the session. Ignored for docker.
	AllowSharedSession bool
}
```

- `hub.Run`（`run.go`）: `prepare`（手順 2）で、exec のとき、`upstream.CheckOwnerSupport()` を行い（7 が (a)〜(c) なら、session leader の確認も。(a) では `AllowSharedSession` が false のときだけ）、問題をほかの前提と一緒に集める（`PhasePrecondition`）。手順 8 で、`ServerOptions.Dial` に `up.Dial` を包んで渡す（`upstream.ErrNotVerified` を `ErrUpstreamNotVerified` に包み直す。`hub.Server` が `upstream` を import しないため）。
- `ServerOptions.Dial` は、いまの transport の `net.Dialer{Timeout: dialTimeout}`（10s）の dial を置き換える。上限は `Upstream.Dial` が持つ（同じ 10s と `ctx`。上の doc comment）。`Dial` が nil のときは、いまの dialer のまま（PR #36 のレビューの細部 14）。
- 以下の2項は、**7 が (a)〜(c) のときだけ**（(e) では要らない）。
- session leader の確かめ方: `session_linux.go` は `syscall.RawSyscall(syscall.SYS_GETSID, 0, 0, 0)`（**Linux の標準の `syscall` には `Getsid` がない**。`SYS_GETSID` の定数だけがある【実測: go1.26.11 のソース】）、`session_darwin.go` は `syscall.Getsid(0)`。どちらも `getpid()` と比べる。`golang.org/x/sys/unix.Getsid` は使わない（`go.mod` の indirect を direct に変えることになる）。【実測】両方の OS で、テストのプロセスは leader でなく、`Setsid` で起動した子は leader と答えた。
- **`getsid(0) == getpid()` は、必要条件で、十分条件ではない。** たとえば、シェルが `exec mcp-repo-relay hub …` すると、hub はシェルの session の leader のまま、シェルが前に起動した背景の job が同じ session に残りうる【推測】。relay が `setsid` で起動する形（§1.2）では、hub の session にいるのは hub の子孫だけになる。この差は守りの外として README に書く（§10.4）。
- `hub.Server`（`server.go`）: transport の `DialContext` は、いまの `UpstreamDone` の確認の後に、`opts.Dial` があればそれを呼ぶ。`forwardFailure` に、`ErrUpstreamNotVerified` を最初に見る行を足す（`reason` は `upstream_not_verified`）。`proxyError` は、その `reason` を 502 と code `upstream_not_verified` にする。
- **`Phase` は足さない。** 起動のときの失敗は `PhaseUpstream`（`StartError{Stage: StageOwner}`）、運転中の失敗は `PhaseRuntime`（`Err` は `ErrNotVerified` を包む。B 3）、自己試験の失敗（7 が (a)〜(c) なら session の失敗も）は `PhasePrecondition`。`PhaseRuntime` の doc comment（「Err holds the *upstream.ExitError」）は、「または、upstream の port の確認の失敗（`upstream.ErrNotVerified`）」に広げる。

**`internal/cli`（`hub.go`）**

- 7 が (a) なら: `hub` サブコマンドに `--allow-shared-session` を足す。`RunOptions.AllowSharedSession` に渡す。付けたときは、起動時に warn を1行出す（固定の文: `the hub is not the leader of its session; the owner check of the upstream's port does not protect against the other processes of this session`）。(b)、(c)、(e) では足さない。
- 終了コードの表（`exitCode`）は変えない（§5.3）。`ExitUpstreamExited` の doc comment を広げる（3 が (a) の場合）。

### 5.2 OS の分け方（ビルドタグ）

- ファイル名の接尾辞（`_linux.go`、`_darwin.go`、`_darwin_arm64.s`、`_darwin_amd64.s`）で分ける。`owner_other.go` だけ `//go:build !linux && !darwin`。
- いまの `exec.go` は `runtime.GOOS` で分けている（`probe`）。新しいコードは、OS に固有の syscall の定数（`SO_REUSEPORT` は Linux 15、macOS 0x200）と asm を使うので、ファイルで分ける。

### 5.3 終了コード（D30 の 1〜4 に収める）

| 失敗 | Phase | 終了コード | 区分 |
|---|---|---|---|
| 自己試験の失敗（確認が働かない環境） | `PhasePrecondition` | 1 | (A)。「何も起動していない」のまま正しい。secret の解決の前 |
| session leader でない（前景の hub。7 が (a) でフラグなし、または (c) の場合。(b) と (e) では、この行はない） | `PhasePrecondition` | 1 | (B) 7 |
| ready のときの確認の失敗 | `PhaseUpstream`（`StageOwner`） | 2 | (A)。「起動の失敗。後始末は済んだ」のまま正しい |
| 運転中の確認の失敗 | `PhaseRuntime` | 3 | (B) 3。「運転中に upstream が終わった」の意味を「運転中に upstream を失った（終わった、または port の確認が失敗して hub が止めた）」に広げる |
| どれでも、後始末に失敗 | `PhaseCleanup` | 4 | (A)。いまのまま |

- 新しい番号は足さない。足す案は B 3 の選択肢に入れる。

### 5.4 `X-Relay-Error` の code、ログ、エラーの文言（D34）

- **code:** `upstream_not_verified`（502）。確認が断った要求に返す。本文の `message` は `the hub could not verify that the upstream's port is held by the upstream`。latch の後の要求も、`UpstreamDone` が閉じるまでは同じ code（閉じた後は、いまの `upstream_exited`）。relay は知らない code を hub の失敗として扱う（README §12 の M2）ので、relay の側に知識は要らない。
- **`upstream_not_verified` の要求は、誰にも届いていない（設計の上の保証。relay のメモ §11.2 の 2 への答え）:**
  - その要求の dial が断られたので、`http.Transport` は要求を1バイトも書いていない（`DialContext` が返した接続にだけ書く。TLS はない。§3.1）。断り方は3つで、どれも書かない: ② で断れば dial しない。④ で断れば、張った接続に何も書かずに閉じる（相手には、接続が張られて閉じたことだけが見える）。latch の後は dial しない（§3.1 の ①）。
  - 本文のある POST は、transport が送り直さない（hub は `GetBody` を立てない。D51。`net/http` の `shouldRetryRequest` は、書き始めた後の本文つきの要求も、`GetBody` のない本文つきの要求も送り直さない【改訂の読んだ: go1.26.11 の `transport.go` の `shouldRetryRequest` と `request.go` の `isReplayable`】）。そのため、POST と DELETE の `upstream_not_verified` は、upstream にも port の相手にも、その要求のバイト列が届いていない。
  - 例外は GET（SSE を開く要求）だけ: transport は、本文のない GET を、使い回した keep-alive の接続で書いた後に失敗すると、新しい接続で送り直しうる（`isReplayable`）。その新しい dial が断られると `upstream_not_verified` になるが、最初の試みは、確認を通って張った接続（相手は子）に書かれている。**確認を通っていない相手に届いたものはない**、はどの method でも成り立つ。
  - relay への意味: 同じ hub に送り直しても latch で断られる（hub はまもなく終わる）。新しい hub に送り直しても、`tools/call` が二重に実行されることはない（POST は届いていない）。送り直すかは relay のメモが決める。
  - relay の側の扱い（relay のメモ §7.1）: `upstream_not_verified` を受けたら、同じ hub にも、新しく起動した hub にも、自動では送り直さない（起動し直しには承認が要り、同じ失敗になりうるため）。error を返し、次の要求で relay のメモ §8 の起動し直し（上限つき）に入る。
- **ログ（error。確認が初めて断ったとき1回）:** メッセージ `the listener on the upstream's port could not be verified; stopping the upstream`、属性は `reason`（§5.1 の固定の語）、`port`、`pid`（子の pid）、`when`（`ready`、`before_dial`、`after_dial`）。Linux で候補の行が増えたときは、増えた行の `uid`（数字）も出してよい（別のユーザーか同じユーザーかの手がかり）。
- **ready のログ（7 が (a)〜(c) のときだけ。PR #36 のレビューの推奨 7）:** `hub is ready` の行に属性 `session_leader`（`true` か `false`。exec のときだけ）を足す。relay のテストが `hub.log` で確かめる（§10.3 の 6）。7 が (e) なら足さない。
- **出さないもの:** errno の文言（macOS では取れない。Linux も固定の語に畳む）、相手のプロセスの名前やコマンドライン（読まない。§3.2.1）、upstream の応答（読まない）。
- **出してよい OS の数字:** port、子の pid、`/proc` の行の uid。どれも secret でも、upstream が決められるバイト列でもない（port と pid は、いまも `upstream process started` の行に出ている【読んだ】）。相手の pid は分からない（Linux は inode から pid を探すのは自分の group の中だけ）ので出ない。
- **エラーの文言:** `*OwnerError` は、`the listener on 127.0.0.1:<port> is not the upstream's (<reason>)` の形に、ready のときだけ固定の案内を足す: `the upstream must listen on exactly 127.0.0.1:${port}, without SO_REUSEPORT, from the process group the hub started (for github-mcp-server: --listen-host 127.0.0.1)`。config の値は入れない。
- 自己試験の失敗の文言: `the owner check of the upstream's port does not work on this system (<what failed>); an exec upstream cannot be used here`。`<what failed>` は固定の語（`own listener not found`、`SO_REUSEPORT not detected`、`a free port was accepted`、`not supported on this system`）。

### 5.5 docker 方式（この確認をしない。(A)）

- この確認は exec だけに入れる。`dockerUpstream.Dial` は素の dial（M1 の transport の dial と同じ）で、`StartDocker` は Find をしない。自己試験と session leader の確認（7 が (a)〜(c) のとき）も、exec のときだけ（docker の hub は、前景でも relay からでも、いまと同じ）。
- 理由: host の port を持つのは、子の group ではなく Docker の側のプロセスの見込みで、確認はそのままでは当たらない（D53）。D53 は docker の窓への手を決めていないので、このメモも決めない。M4 で本物の Docker を確かめた後に、別に決める。M4 で確かめることは README §12 の M4 のまま。
- コードの上の分かれ目は、`upstream` の `Upstream.Dial` の実装（exec と docker）と、`hub.Run` の `prepare` の kind の分岐の2か所。`hub.Server` は kind を知らない（`Dial` を呼ぶだけ）。

## 6. 確認が失敗したときの振る舞い

### 6.1 起動のとき（B 1）

- 推奨: **止まるだけ。** `StartExec` が子を止め（いまの後始末の経路）、`StageOwner` で戻る。hub は `PhaseUpstream`（終了コード 2）で終わる。
- 費用: secret の解決は起動の前にある（手順 5。port を選ぶのは手順 6、起動は 7）。そのため、**起動のときの確認で終わるたびに、次の hub の起動で 1Password の承認がもう一度出る**（調査メモは、この費用を運転中についてだけ書いていた）。`op` の secret がない config（`env:` だけ、または secret なし）では、この費用はない。relay は ready の前の失敗では起動し直さない（relay のメモ §5.7、§8、§11.3 の 3）ので、承認がもう一度出るのは、host が server を起動し直す1回につき1回。
- 新しい port で起動し直す案（hub の中で、secret を持ったまま、上限つき）なら、承認は出ない。採らない理由: 偶然の衝突はまれ（頻度は測っていない）。攻めの場面では、やり直しても相手は次の port を狙える（port は `args` か `[inject.env]` の値に出て、`args` に書けばほかのユーザーからも見える）。やり直しの経路は、M1 のメモ §5.1 の「再試行しない」を変え、テストの組み合わせを増やす。relay の再起動（relay のメモ）と二重になる。この案では、起動の上限（`hub.StartBudget`）に、1回目の子の後始末（`StopGrace` + 10 秒）と、2回目の `ready_timeout` と確認がもう1回分要る（§10.3.1 の (4)）。
- 決めるのに足りない材料: 実際の衝突の頻度。

### 6.2 運転中（B 2）

- 推奨: **(i) latch を立て、以後の `Dial` を dial せずに断る。(ii) upstream が自分の子を止め始める**（`Stop` と同じ terminate の経路。SIGTERM → `StopGrace` → SIGKILL。ただし `Stop` の呼び出しには数えない。§5.1 の「latch による自己停止と `Err`」）。`Done` が閉じ、`Err` は `*OwnerError`（`ErrNotVerified` を包む）。(iii) `hub.Run` は、いまの「upstream が自分で終わった」の経路を通る（`Drain` しない。`Stop` で残りを確かめる。`PhaseRuntime` で、`cause` は nil でない。終了コード 3）。hub の側の select は変えない。
- 理由: R3 の形（子が listener を閉じて生き続ける）では、要求だけを断ると、新しい接続がすべて失敗し続け、利用者が気づきにくい（調査メモ §9 の判断点 4）。latch がないと、当て逃げ（G）を次の dial でまた試せる。D26 と揃う。
- 費用: (a) hub が止まるたびに、次の hub の起動で 1Password の承認がもう一度出る（D26 と同じ引き換え）。(b) 開いている接続（確認を通って張った、本物の upstream への接続）の要求は、子が止まると切れる。(c) 確認そのものが一時的に失敗する頻度は分かっていない。Linux は `/proc` の読みの失敗（fd の使い切りなど）と、`/proc/net/tcp` の読みの途中の表の変化（重なりは §3.2.2 で吸収する。それ以外の形は分かっていない）、macOS は libproc が errno を返さないので理由を分けられない（§3.3.4）。多ければ厳しすぎる。
- **起動し直しが続く場面（relay のメモ §11.2 の 3）:** ready の後に決まって確認を落とす upstream（ready の後に `SO_REUSEPORT` を立てる、listener を作り直す、など。R2 を後から破る形）や、port に居座る相手（子が listener を閉じた後に port を取り続ける同じユーザーの相手）では、hub は毎回 ready の後に止まる。relay は、運転中に hub がいなくなれば次の要求で起動し直し、上限で止める（relay のメモ §8）。上限の数え方は、relay のメモの B2 による: K1a（relay ごとに、つないでから 60 秒と 10 回。セッションが N 個なら、承認は最悪で約 10N 回）か、K1b（key ごとに state dir で数え、10 分に 3 回。relay のメモの推奨）。上限に当たるまで、要求のたびに起動し直しと承認が続きうる。hub の側からは「起動し直しても同じになる」を relay に伝える口がいまはない。口の案は §10.3.1 の (3)（relay のメモと相談する点）。
- DoS: 行の絞り方（§3.2.2）で、`[::]` の v6only を並べられても止まらない（同じ uid で並べた場面を【実測】。別の uid が並べられるのが v6only だけであることは【レビューの実測】で、その組み合わせからの見込み）。同じユーザーの相手は、port に何かを並べて止められるが、その相手は hub の socket にも届く（README §7 の「relay と hub の通信」）ので、新しく得るものはない。

### 6.3 hub が返すものの順番（運転中に断ったとき）

1. 断った要求: 502 `upstream_not_verified`（`proxyError`。背景の dial なら誰にも返らない）。
2. latch の後、`Done` が閉じるまでの要求: 入口の確認は通り、`Dial` が即座に断るので、502 `upstream_not_verified`。
3. `Done` の後: 503 `upstream_exited`（いまのまま）。health は `upstream_exited`。
4. hub の終了: 終了コード 3（B 3）。ログに §5.4 の error の行と、**level ERROR**（slog の text の行で `level=ERROR`）の行 `msg="the upstream was stopped because its port could not be verified"` を出す（§5.1。いまの `the upstream exited while the hub was running`（同じく ERROR）の代わり）。この行には属性を付けない（理由や port、pid は §5.4 の error の行に出す）。
   - **relay との契約（relay のメモの B2 で、口の案 (iii) を採った場合。§10.3.1）:** relay は、起動し直す前に `hub.log` の前の hub の分から、この行を読む（relay のメモ §8。行頭の2つ目の欄がちょうど `level=ERROR` で、`msg` が上の文と一致する行）。そのため、**level（ERROR）と文（上の固定の文字列）の両方が、2本のメモの間の契約になる。** どちらかを変えるときは、relay のメモと同時に変える。案 (iii) を採るかは、ユーザーの判断（relay のメモの B2）。
   - この文は、英語の固定の文字列で、upstream が決められるバイト列（応答の中身、ヘッダ、それを引用するエラーの文言）も、token を書きうる config の値（`[inject.headers]` と `[inject.env]` の値、`args`）も、`env:` の参照の名前も含まない（D34、CLAUDE.md の「secret の扱い」）。そのため、relay がこの行を自分の stderr に写しても（relay のメモ §5.7 の写し方）、secret や upstream のバイト列は出ない。

- **latch から `Done` までの health:** `hub.Server` は latch を知らないので、その間（最長で `StopGrace` の既定 5 秒と後始末の時間）の `GET /_relay/health` は `ok` を返す。その間に来た relay は hub を再利用しうるが、要求は 502 `upstream_not_verified`、続いて 503 `upstream_exited` で断られ、トークンは流れない。**受け入れる**（health に状態を足すには、`hub.Server` が upstream の latch を知る口が要り、契約が増える。relay は知らない code を hub の失敗として扱う）。実装の PR で、間が問題になると分かったら、`ServerOptions` に「見限った」の印の channel を足す形を検討する。

## 7. 前景で動かす hub と、upstream の子の session（B 7）

`hub` サブコマンドを端末から動かす形（M1 の形、手動の確認、テスト）では、hub はシェルの session の中にいて、session leader でない。いまの `StartExec` は子を `Setpgid`（hub の session の中の新しい group）で起動するので、同じ session のほかのプロセス（同じ端末の別の job）は、子の group に入れる（J）。relay が hub を session leader として起動しても、hub の子孫（`op` など）は同じ session にいるので、J ができる（D53 はこれを守りの外とした）。

`setpgid(pid, pgid)` は、呼んだプロセスと同じ session に、その group がないと `EPERM` になる。J の境界は「子の group がある session」で決まる。PR #36 のレビューは、子を `Setsid`（子だけの session）で起動する選択肢 (e) を挙げた。

### 7.1 選択肢 (e): upstream の子を `Setsid` で起動する

- `StartExec` の `SysProcAttr` を `Setpgid: true` から `Setsid: true` に置き換える（併用はできない。§5.1）。子は新しい session の leader で、その session のただ1つの group の leader になる。pgid も sid も子の pid【改訂の実測】。
- 子の group に入れるのは、子の session の中のプロセス、つまり子の子孫（子の session を出ていないもの）だけ。hub がどう起動されたか（relay から `setsid` で、前景のシェルから、テストのプロセスから）に依らない。
- docker の CLI（`docker.go` の2か所）と `op`（`internal/secret/op.go`）は `Setpgid` のまま変えない。持ち主の確認は exec の子の group だけを見るので、ほかの子の session は関係しない。docker の窓は D53 のとおり決めない（§5.5）。

### 7.2 改訂の実測（J の形と、(e) の影響）

一時 package（worktree の一時フォルダ。コミットしていない。終わった後に消した。写しは scratchpad の `m2-design-owner-check-rev/`）。`dev` コンテナ（Linux arm64、root）と、この Mac（macOS 27.2.1 arm64。`scripts/test-darwin.sh`）。結果は2つの OS で同じだった。

| 試したこと（各 5 回。signal と kill -9 は各 1 回） | 子が `Setpgid`（いま） | 子が `Setsid`（(e)） |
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
- この実測は、`setpgid` の成否と、子の止め方と、いまのテストが通ることを見た。確認の仕組み（Find、Recheck）と組んだ形は、O1 のテスト（§8.3 の J の行）で当てる。制御端末の振る舞い（§7.3 の【推測】）は、本番（relay から起動した hub）では変わらないので、実装の PR か M4 で見る。本物の github-mcp-server と、`op` を中で使う upstream は M4。

### 7.3 (e) で変わること、変わらないこと

- **端末からの signal:** 前景の hub で Ctrl-C を押すと、端末は前景の job（hub の group）に SIGINT を送る。いまの `Setpgid` の子も、すでにその group の外にいて、端末の SIGINT は子に直接は届かない（`exec.go` の `SysProcAttr` のコメント、D43 の理由の欄）【改訂の実測: 上の表の signal の行】。hub が SIGINT を捕まえて子の group を止める（D43〜D46）のは、どちらの形でも同じ。**(e) で変わらない。**
- **端末を閉じたときの SIGHUP:** kernel は、端末の session の制御プロセス（シェル）と前景の job に SIGHUP を送る。子はどちらの形でも前景の job でなく、(e) では制御端末そのものを持たない。hub が SIGHUP を捕まえて子を止める（D43）のは同じ【SIGHUP の行き先は読んだ（記憶）。hub の group に送った形だけを実測】。
- **制御端末:** (e) の子は制御端末を持たない。`/dev/tty` を開くと失敗する見込み【推測】。いまの形では、前景の hub の子は端末を開けるが、背景の group なので、読むと SIGTTIN で止まる【推測】。relay から起動した hub（制御端末なし）の子は、どちらの形でも制御端末を持たないので、**本番の形は変わらない**。Linux では、session leader が `O_NOCTTY` なしで端末を開くと、それが子の制御端末になりうる【推測】（端末を開く upstream だけの話。`op` を中で呼ぶ upstream で試していない）。
- **orphaned process group:** (e) では、子の group の親（hub）が別の session にいるので、子の group は最初から orphaned になる。orphaned で変わるのは、端末の job control の signal だけ（端末からの停止の signal（SIGTSTP、SIGTTIN、SIGTTOU）が捨てられる、orphaned になった瞬間に止まっているメンバーへ SIGHUP と SIGCONT が送られる、が起きない）で、制御端末のない upstream には効かない【読んだ: PR #36 のレビュー（2回目）と POSIX の記憶。試していない】。いまの `Setpgid` の形でも、hub が kill -9 されると子の group は orphaned になる。
- **stdio の pipe、`WaitDelay`、孫が pipe を持って残る場合（R2）:** fd の継ぎ方は session に依らない。上の「止める経路」のテストで、変わらないことを確かめた【改訂の実測】。
- **hub が kill -9 されたとき:** 子は、どちらの形でも残る（親は pid 1）【改訂の実測】。M3 の掃除の手がかりは変わらない（ログの pid。残った子の pgid は子の pid で、(e) では sid も子の pid）。
- **守りの外に残るもの:** 「hub の session の中（`op`、docker の CLI、前景の hub なら同じ端末のほかの job）」から、「upstream の子孫（子の session の中にいるもの）」に縮む【改訂の実測。PR #36 のレビューの見立てと一致】。子孫が group を出て戻る形は守りの外のまま（上の表）。子孫が `setsid` で session を出ると、もう戻れない（出た後に listen すれば R3 で断られる）。同じユーザーのほかの手と root は、どの形でも範囲の外（§1.3）。
- **要らなくなるもの:** hub の session leader の確認（`getsid`。`session_linux.go`、`session_darwin.go`、`session_other.go`）、`RunOptions.AllowSharedSession`、cli の `--allow-shared-session` と warn、「`getsid == getpid` は必要条件でしかない」の問題（§5.1、§11.2）、relay への要求の 1 の後半（`--allow-shared-session` を付けない）と 6（`session_leader` のログ）、テストの `AllowSharedSession: true` と、cli の hub の役を `Setsid` で起動すること（relay の PR の harness は、切り離しのために `Setsid` を使ってよい）。
- **docker の経路:** この PR では変えない、でよい。docker の CLI の group に誰かが入っても、持ち主の確認は docker には効かない（§5.5）ので、守りは変わらない。docker の窓の手は D53 のとおり決めない。

### 7.4 選択肢と推奨

| 選択肢 | 守りの外に残るもの | 足すもの / 足さずに済むもの | D53 の文面 | M1 の使い方への影響 |
|---|---|---|---|---|
| (a) 子は `Setpgid` のまま。exec では、hub が session leader でなければ既定で起動を断る（終了コード 1、secret の前）。`--allow-shared-session` を付けたときだけ、warn を出して続ける | relay から起動した hub: hub の子孫（`op`、upstream とその子孫）。前景の hub でフラグを付けた場合: 同じ session のほかのプロセスも | 足す: `getsid` の確認と `session_*.go`、`AllowSharedSession`、cli のフラグと warn、relay への要求 1 と 6、テストのフラグと cli の役の `Setsid`。「`getsid == getpid` は必要条件」は残る | 変えない（前提のまま）。§10 に前景の扱いを足す | 手動の確認は、フラグを付けるか、Linux なら `setsid mcp-repo-relay hub …`（macOS には `setsid(1)` がない【推測】）。docker には影響しない |
| (b) 子は `Setpgid` のまま。warn だけ出して続ける | 前景の hub で、同じ session のほかのプロセスが黙って残る。relay からは (a) と同じ | 足す: `getsid` の確認と warn | 変えない | 変わらない |
| (c) 子は `Setpgid` のまま。常に断る（フラグなし） | relay から起動した hub の子孫 | 足す: `getsid` の確認 | 変えない | macOS で exec を手で動かす手段が、relay ができるまでない |
| (d) hub が自分で `setsid` する | — | — | — | 採れない: 対話のシェルの job は group leader なので `setsid` は `EPERM`【読んだ: POSIX】。成功しても端末から切れ、Ctrl-C が届かない |
| **(e) 子を `Setsid` で起動する（推奨）** | **upstream の子孫だけ**（hub の起動のされ方に依らない） | 足す: `exec.go` の1行と doc comment。足さずに済む: (a) の全部（§7.3 の「要らなくなるもの」） | 前提（「relay が hub を session leader として起動する」）と、守りの外の文（「hub の session の中は守りの外」）を置き換える。D53 の文面は変えず、§10 に新しい判断（D-OC4）を足し、D53 に参照を足す（§10.4） | 変わらない（前景の hub でも、フラグなしで守りが効く） |

- **推奨は (e)。** 理由: (1) 守りの外が、D53 が「新しく得るものがない」とした upstream 自身とその子孫だけに縮み、`op` と前景の hub の同じ session のプロセスも閉じる。(2) hub がどう起動されたかを確かめなくてよくなり、`getsid` の確認、フラグ、「必要条件でしかない」の問題が消える。(3) 子の止め方は変わらない（いまの `internal/upstream` のテストが両方の OS と race で通った）。(4) 本番（relay から起動した hub）では、子の制御端末の有無も変わらない。引き換え: D53 の「前提」の文を置き換えるのでユーザーの判断が要る（守りを狭めるのではなく、守りの外を狭める向き）。前景の hub の子が端末を開けなくなる（端末を使う upstream は想定していない）。確認の仕組みと組んだ形は、O1 のテストで当て直す。
- (a)〜(c) から選ぶ場合の推奨は (a)（前の版の推奨。黙って守りが外れるより、明示させる）。
- **テスト:**
  - 7 が (a) なら: `internal/hub` の `hub.Run` のテスト（テストのプロセスの中。leader でない）は、exec で `AllowSharedSession: true` を付ける。`internal/cli` の hub の役（`cli-test-hub`）は、`SysProcAttr{Setsid: true}` で起動する（本番の relay と同じ形。`Setsid` の子は leader【実測】）。「断る」の経路は、`Setsid` なしで起動した役で確かめる。
  - 7 が (e) なら: テストに足すものはない（いまの exec のテストは、そのまま確認を通る見込み）。J の行（§8.3）は、テストのプロセスの session から `EPERM` になること、子孫は入れること（守りの外の記録）を見る。
- **7 の答えで変わる箇所の一覧:** §1.2、§1.3 の表、§2.2 の J の行、§5.1（`AllowSharedSession`、`session_*.go`、`getsid` の段落、`runHooks`）、§5.3 の表、§7、§8.3（J、前景、cli の行と表の後の注）、§9 の O1 と O2 の触るファイル、§10.2 の session の行、§10.3 の 1、2、6、§10.4（§6.2、§7、§8、§10（D-OC4）、§12 の M2、§14.1 の行）、§11.2（制御端末、`getsid`）。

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
| `TestOwnerUnsupported` | `owner_other.go` は常に断る（ビルドタグのため、そのOSでしか走らない。CI では走らない。ビルドだけ確かめる） | — |

### 8.3 場面（調査メモの場面を自動テストに。D53 の「組んだ後に、場面 J、G、G' を含めて当て直す」を担う）

`StartExec` で子の役（`internal/upstream/main_test.go` に足す）を起動し、`Upstream.Dial` を `http.Transport` の `DialContext` にした client で要求を送る。相手の役はテストのプロセスの中の listener。各場面は、断った時点（ready／張る前／張った後）を数え、「トークンが相手に届いた数が 0」と「確認が断った」を両方見る。

| 場面 | 作り方（時間に頼らない形） | 期待 |
|---|---|---|
| S1 | port を選んだ後、子の起動の前に相手が取る（`StartExec` の前に bind） | `StageOwner`（`no_listener` か `other_listener`）。届いた 0 |
| S2、S3 | 子の役に「合図のファイルができるまで listen しない」を足し、相手が取ってから合図を作る | `StageExited` か `StageOwner`。届いた 0 |
| S4 | S1 で相手が 404、`ReadyAnyStatus` | `StageOwner` |
| R1 | 子の役に「`/close` を受けたら listener を閉じて `closed` を出して終わる」を足す。`closed` を見てから相手が取り、要求を送る | `Dial` が `changed` か `no_listener` で断り、latch。`Done` が閉じる。`Err` は、latch が `Done` より先なら `*OwnerError`、子が先に終わって `Done` が先に閉じれば `*ExitError`（§5.1 の契約。どちらになったかをテストが記録し、どちらでも終了コード 3 の経路）。届いた 0 |
| R2 | R1 に、孫が出力の pipe を持つ形（いまの子の役の `-linger` の形） | 同じ |
| R3 | 子が listener を閉じて生き続ける（`closed` の後も終わらない） | `Dial` が断り、upstream が子を止める。`Err` が `ErrNotVerified`。届いた 0 |
| J（同じ session） | テストのプロセスから、`setpgid(0, 子の pid)` する役を起動（同じ session。テストのプロセスは leader でない） | 7 が (a)〜(c): **破れる**ことを確かめる（守りの外の記録。(a) の `AllowSharedSession` の意味）。7 が (e): `EPERM`、確認が断る。届いた 0 |
| J（別の session） | 同じ役を `Setsid` で起動 | `setpgid` が `EPERM`、起動の確認が断る |
| J（hub が leader） | 7 が (a)〜(c) のときだけ: `Setsid` で起動した「hub の役」（`StartExec` を動かす）の外から、テストのプロセスが `setpgid` を試す | `EPERM`。hub の役の確認が断る |
| J（子孫） | 7 が (e) のときだけ: 子の役が起動した孫が、`setpgid(0, 0)` で group を出てから戻り、先に port を取る | **破れる**ことを確かめる（守りの外の記録。upstream の子孫） |
| G | 子の役が最初から `SO_REUSEPORT` | `StageOwner`（`reuse_port`） |
| G'（hook） | `beforeDial` で子の役に `SO_REUSEPORT` を立てさせ（合図）、相手が bind、`afterDial` の前に閉じる | 張った後の確認が断る。届いた 0 |
| G'（競争） | 子が後から立て、相手が bind・accept・閉じるを繰り返す。要求の回数で打ち切る | 届いた 0 |
| 隙 A | `beforeDial` で子の役が listener を閉じ、相手が取る | 張った後の確認が断る。届いた 0 |
| 自己試験の失敗 | 差し替えで自己試験を失敗させた `hub.Run` | `PhasePrecondition`。`op` の呼び出し 0 回（op のモックの記録） |
| 前景 | 7 が (a) か (c) のときだけ: `AllowSharedSession` なしの `hub.Run`（テストのプロセスは leader でない）で exec | `PhasePrecondition`。`op` の呼び出し 0 回 |
| hub の流れ（運転中の失敗） | 確認が運転中に断った `hub.Run`（子の役が ready の後に `SO_REUSEPORT` を立てる、か listener を閉じて生き続ける） | 502 `upstream_not_verified` → `PhaseRuntime` で、`errors.Is(err, upstream.ErrNotVerified)`（`Run` が nil を返さない。§5.1 の必須 2 の契約）、socket が消え、子が残らない。ログとエラーにダミーの token がない |
| hub の流れ（G' か隙 A を transport ごと） | `runHooks.startExec` で本物の `Upstream` を包み、包んだ `Dial` の中で、本物の `Dial` を呼ぶ前に子の役と相手の役を動かす（隙 A: 子が listener を閉じ、相手が取る。G': 子が `SO_REUSEPORT` を立て、相手が bind する）。`hub.Server` の transport、注入ヘッダ、`requireNoLeak` を通して当てる（両方の OS。PR #36 のレビューの推奨 8） | 張る前の確認が断る。相手に届いた 0。502 `upstream_not_verified`。張った後の確認（④）を hub の流れで決定的に当てる口は、`upstream` の非公開の `execHooks` に `internal/hub` のテストから届かないので、O1 の単体（G'（hook）、隙 A）に任せる。hub の流れでも要ると分かれば、口の形は O2 で決める |
| cli（終了コード） | hub の役で、運転中に確認が断る形（上の子の役） | **終了コード 3**（判断点 3 が (a) の場合。(b) なら 5。どちらでも 0 でない）。`Phase` だけでなく、プロセスの終了コードで見る |
| cli（完了条件） | hub の役で、exec の完了条件の流れが通る（`initialize` → `tools/list` → `tools/call`）。7 が (a) なら、役を `Setsid` で起動し、`Setsid` なしの役は終了コード 1。7 が (e) なら、役の起動はいまのまま | |

- いまの exec の `hub.Run` のテスト（`TestRunFlow` など）は、確認を通る見込み（7 が (a) なら `AllowSharedSession: true` を足す。(e) なら何も足さない）。テストの子の役（偽 upstream、`internal/upstream` と `internal/hub` と `internal/cli` の `main_test.go` の upstream の役）は、どれも `127.0.0.1:<port>` に Go の既定の形で listen している【読んだ】ので、R1〜R3 を守る。
- 7 が (a) なら: `internal/cli` の hub の役は、いま `exec.Command` で `SysProcAttr` なしに起動している（`hub_test.go` の `hubSetup.start`）【読んだ】。exec の役のテストは `Setsid: true` を足す。`Setsid` の子は端末の session から外れるので、その役に端末の signal を送るテスト（いまの SIGINT、SIGHUP のテストは `cmd.Process.Signal` で直接送る見込み）に影響がないかを、実装の PR で確かめる。7 が (e) なら、hub の役の起動は変えない（子の `Setsid` は `StartExec` の中）。

### 8.4 別の uid（自動にできるか）

- **Linux:** `dev` コンテナは root で動くので、`SysProcAttr.Credential` で uid 65534 の相手を起動できる。ただし、`go test` のテスト用バイナリはコンテナの `/tmp` の 0700 のフォルダにあり、uid 65534 は実行できない【レビューの実測。PR #33 のコメント §11】。テストの中で、テスト用バイナリを `os.MkdirTemp` のフォルダに写し、そのフォルダを `chmod 0755` にして起動する形なら書ける【推測】（`os.MkdirTemp` が作るフォルダは 0700 なので、chmod が要る。PR #36 のレビューの細部 16）。**root のときだけ走らせ、そうでなければ skip** する（CI の ubuntu のランナーは root でない【推測: GitHub の hosted runner は `runner` ユーザー】ので、CI では走らない。`scripts/dev.sh check` では走る）。子がふつうのユーザーの組（調査メモ §10）も、同じ形で、子と相手の両方を別のふつうの uid にすれば書ける【推測】。
- **macOS:** 別のアカウントが要る（ホストにアカウントを作らない決まり）。**手動の手順として `docs/manual-test.md` に足す案**（§10.4）: 2つ目のユーザーで `127.0.0.1:<p>` の各形（素、`SO_REUSEPORT`、wildcard、v6only）を bind し、hub の確認が断ること、受けた接続が 0 であることを見る。

### 8.5 macOS のコードを CI で見えるようにする（B 8）

- いまの CI と `scripts/dev.sh check` は、darwin のファイル（`_darwin.go`、`.s`）をコンパイルしない【読んだ: `.github/workflows/ci.yml`、`scripts/dev.sh`】。`scripts/test-darwin.sh` を回さない PR では、macOS のコードが壊れても気づけない。
- 案: CI の Linux のランナーと `check` に、`GOOS=darwin GOARCH=arm64 go vet ./...`、`GOOS=darwin GOARCH=amd64 go vet ./...`、`GOOS=darwin golangci-lint run` を足す（実行はしない。ビルドと静的検査だけ）。【実測】いまの main（`5324d30`）に対して、この3つ（lint は `GOARCH=arm64`）は `dev` コンテナで通った（vet は何も言わず、lint は `0 issues`。ネットワークも macOS の SDK も要らない）。試作の package では、darwin amd64 の vet と `go test -c` が通り、lint は試作の書き方（errcheck、gofmt、revive）だけを言い、libproc の部分（linkname、`cgo_import_dynamic`、asm）には何も言わなかった。
- **CI の workflow の変更になる**（PR の本文と報告で明示し、ユーザーの確認が要る。CLAUDE.md）。macOS のランナーは足さない（D16 の検討は続ける）。

## 9. PR の分け方

1本にすると、製品のコード（約 600〜800 行【推測】）とテスト（約 600 行【推測】）に、3つの package と README、CI が混ざる。**2本に分け、続けて入れる**（どちらも relay より前）。

- **D53 の「M2 の最初の PR」を、O1＋O2 の2本の組と読む**（PR #36 のレビューの細部 19）。オーケストレーターの判断で足りる見立てだが、ユーザーへの報告で一言添える。
- **O1 だけが入った main は壊れない**【読んだ: `run.go` と `server.go`】: O1 は `StartExec` の ready の後の Find と `Upstream.Dial` を足すが、`hub.Server` はまだ `Dial` を使わない（いまの transport の dial のまま）。そのため、O1 だけの main では、ready のときの確認（と、7 が (e) なら子の `Setsid`）だけが効き、運転中の確認と自己試験はまだない。確認が働かない環境では、自己試験の終了コード 1 ではなく、`StageOwner` の終了コード 2 で起動を断る（fail-closed のまま。ただし secret の解決の後なので、1Password の承認が出た後に断る）。テストの子の役は確認を通る（§8.3 の表の後の注）。

| PR | ブランチ（案） | 触るファイル | 依存 | 完了条件 |
|---|---|---|---|---|
| O1 | `m2-owner-check-upstream` | `internal/upstream/`（`owner.go`、`owner_linux.go`、`owner_darwin.go`、`owner_other.go`、`libproc_darwin.go`、`libproc_darwin_arm64.s`、`libproc_darwin_amd64.s`、`exec.go`（ready の後の Find、`Dial`、latch と `Err` の契約、hooks。7 が (e) なら `Setsid`）、`docker.go`（素の `Dial`）、`upstream.go`（`StageOwner`、`ErrNotVerified`、`OwnerError`、`OwnerCheckBudget`、`Upstream.Dial`、`Err` の doc comment）、`main_test.go`（子の役の合図）、`owner_test.go` ほか）。`internal/hub` は、`hub.Server` が `Dial` を使うまで触らない（`leftUpstream` と `cancelOnStop` は埋め込みで通る） | - | §8.2 と、§8.3 のうち `upstream` で作れる場面（S1〜S4、R1〜R3、J、G、G'、隙 A）。Linux の `check`、`test-darwin.sh`（`--race` を含む）、darwin amd64 の vet |
| O2 | `m2-owner-check-hub` | `internal/hub/`（`run.go`（prepare の自己試験、`Dial` の受け渡し、`runHooks`、運転中の失敗のログの文）、`server.go`（`Dial`、code、reason）、テスト）、`internal/cli/`（終了コードのテスト。`ExitUpstreamExited` の doc comment）、`README.md`（§10.4 の決まった分）、`docs/manual-test.md`（§8.4 の手順）、`.github/workflows/ci.yml` と `scripts/dev.sh`（B 8 で決まった場合）。**7 が (a)〜(c) なら**、加えて `internal/hub/session_linux.go`、`session_darwin.go`、`session_other.go`、`run.go` の session の確認、`internal/cli/hub.go` の `--allow-shared-session`（(a)）、cli のテストの役を `Setsid` で起動 | O1 | §8.3 の hub と cli の行。exec の完了条件のテストが、確認を通って通る |

- **relay（もう1本のメモの PR）との前後:** O1、O2 が先（relay のメモ §13 の W0）。relay がない間、確認は `hub.Run` と `hub` サブコマンドの中で動き、次のように確かめる。
  - 7 が (a) なら: (i) `hub.Run` のテストは `AllowSharedSession: true`（前景と同じ形）。(ii) session leader の経路は、`internal/cli` のテストで `Setsid` で起動した hub の役が担う（本番の relay と同じ起動のしかた）。(iii) 手動の確認（M1 の形）は `--allow-shared-session` を付ける。relay の PR は、hub を `Setsid` で起動し、そのテストが「hub が session leader であること」を hub のログ（§10.3 の 6）で確かめる。
  - 7 が (e) なら: 確認は hub の起動のされ方に依らないので、`hub.Run` のテスト、cli のテスト、手動の確認は、いまの形のまま確認を通る。relay の PR が確かめることは増えない。
- **ファイルの重なりと順番（relay のメモ §11.2 の 5）:** 名前は重ならない（§10.3.1 の (5)）が、`internal/hub/run.go`、`internal/cli/hub.go`、README §8 は、O2 と relay の Q2 の両方が触る。**順番は W0（O1 → O2）の後に Q2**（relay のメモ §13.1 と一致）。7 が (e) なら、O2 は `internal/cli/hub.go` のフラグを触らない（doc comment だけ）ので、重なりは小さくなる。
- O2 が README を触るので、relay の PR と README の競合がありうる。README の M2 の節の書き換えは、O2 と relay の PR のどちらが持つかを、オーケストレーターが決める。

## 10. ユーザーに決めてほしい点、relay のメモへの要求、README の変更の案

### 10.1 ユーザーに決めてほしい点

1. **起動のときに確認が失敗したら（調査メモの判断点 3）。**
   - (a) 止まるだけ（終了コード 2）。**推奨。** (b) hub の中で、新しい port で1回だけ起動し直す（secret を持ったまま。承認は出ない）。
   - 変わること: (a) では、失敗のたびに次の起動で 1Password の承認がもう一度出る（secret の解決が起動より前のため）。`op` の secret がない config では、この費用はない。relay は ready の前の失敗では起動し直さないので、承認は host が server を起動し直す1回につき1回（§6.1）。(b) は承認が出ないが、M1 の「再試行しない」を変え、relay の再起動と二重になる。(b) では、relay が待つ上限（`hub.StartBudget`）に、1回目の子の後始末と、`ready_timeout` と確認がもう1回分要る（§10.3.1 の (4)）。
   - 推奨の理由: 偶然の衝突はまれ（頻度は未測定）で、攻めの場面ではやり直しても狙われる。足りない材料: 衝突の頻度。
   - 依存: なし。
2. **運転中に確認が失敗したら（判断点 4）。**
   - (a) 以後の dial を断り（latch）、upstream を止め、hub は運転中の終了と同じ経路で終わる。**推奨。** (b) その要求だけを失敗にし、次の dial でまた確かめる（latch なし）。(c) latch で以後を断り続けるが、hub は止めない。
   - 変わること: (a) は hub が止まるたびに承認がもう一度出る。ready の後に決まって確認を落とす upstream や、port に居座る相手では、relay の起動し直しと承認が、relay の上限（relay のメモの B2 の K1a か K1b）に当たるまで続きうる（§6.2。relay に伝える口は §10.3.1 の (3) で相談）。(b) は R3 の形で失敗が続き、当て逃げ（G）を何度でも試せる。(c) は hub が、要求をすべて断るまま生き続ける。
   - 推奨の理由: fail-loud、D26 と揃う。足りない材料: 確認そのものが一時的に失敗する頻度。
   - 依存: **5 に依存する**（規則が厳しいほど止まる回数が増え、承認がそのたびに出る）。(a) の latch の自己停止と `Err` の契約は §5.1（(A)）。
3. **運転中の失敗の終了コード（D30 に関わる）。**
   - (a) 3 のまま、意味を「運転中に upstream を失った（終わった、または port の確認が失敗して hub が止めた）」に広げる。**推奨。** (b) 新しい番号 5 を足す。
   - 変わること: (a) は README §8 の表の 3 の行の文と、`PhaseRuntime` の `Err` の型の契約が変わる。(b) は D30 に番号を足し、`stop` と人の読み方が1つ増える。**relay の動きは、どちらでも変わらない**: relay は、自分が起動していない hub の終了コードを知らず、運転中に hub がいなくなったことを lock と health で知るだけで、理由では分けない（relay のメモ §8、§11.3 の 4）。番号を分ける益があるのは、人（ログと終了コードを読む利用者）と、M3 の `stop`（ただし `stop` も hub の親でなく、終了コードを受け取れない。README §12 の M2）だけ。
   - 推奨の理由: 待つ側（relay）の反応が同じで、人には hub のログの固定の文（§5.4、§6.3）で原因が分かるので、番号を分ける益が小さい（D47 で専用の番号を足さなかったのと同じ考え）。
   - 依存: **2 が (a) のときだけ要る**（(b)、(c) では hub は確認の失敗で終わらない）。
4. **macOS の手段（判断点 5）。**
   - (a) libproc を cgo なしで（trampoline）。**推奨。** (b) 生の `SYS_PROC_INFO` の trap。(c) cgo。(d) macOS では確認しない（exec を断るか、窓を残す）。
   - 推奨の理由: (b) は番号が非公開で、変わると別の syscall を呼びうる。(a) は【実測】で arm64 の実行と `--race`、amd64 のビルド、vet、lint まで通った。pid の使い回しの直しに要る `PROC_PIDTBSDINFO` も、同じ形で呼べた【改訂の実測。§3.3.5】。引き換え: libproc は errno を返さず、失敗の理由を分けられない（どれも断る）。amd64 の実行は未確認。
   - 依存: なし。
5. **upstream に課す規則（判断点 6）。**
   - (a) `127.0.0.1` ちょうど（両方の OS）、`SO_REUSEPORT` なし（Linux は試しの bind を ready と接続ごとに。macOS は `soi_options` を ready と接続ごとに）、process group の中で listen。**推奨。** (b) Linux では wildcard を許す。(c) Linux の試しの bind を ready のときだけにする（接続ごとに試さない。G' を受け入れる）。
   - 推奨の理由: OS で規則を揃える。G' を閉じる費用は 1回 約 2µs【実測】。
   - このメモが決めた細部（(A)。§10.2）: 接続ごとに試すなら、張る前と張った後の両方に入れる（前の版は、これを (a) の中身にも書いて二重だった）。行の絞り方（DoS への直し）は、規則を緩めずに漏れも作らない。
   - 依存: なし（2 がこれに依存する）。
6. **A7（exec での secret のヘッダ注入を opt-in にする。D28 の変更。判断点 9）。**
   - (a) 入れない。**推奨。** (b) 入れる。
   - 推奨の理由: 確認が入れば、A7 が足す守りは、守りの外に残る相手（7 が (e) なら upstream の子孫だけ。(a)〜(c) なら hub の子孫と前景の hub の場合）だけで、了承を書く手間に見合わない（調査メモ §9）。
   - 依存: 7 の答えで、A7 が足す守りの範囲が変わる（どちらでも推奨は (a)）。
7. **upstream の子の session と、前景の hub（session leader でない hub）の扱い。D53 の前提に関わる。**
   - (a) 子は `Setpgid` のまま。exec では、hub が session leader でなければ既定で起動を断り（終了コード 1、承認の前）、`--allow-shared-session` で明示したときだけ warn を出して続ける。(b) 子は `Setpgid` のまま。warn だけで続ける。(c) 子は `Setpgid` のまま。常に断る。(d) hub が自分で `setsid` する（採れない。§7.4）。**(e) 子を `Setsid`（子だけの session）で起動する。推奨。**
   - 守りの外に残るもの: (a)〜(c) は、relay から起動した hub の子孫（`op`、upstream とその子孫）。(a) でフラグを付けた前景の hub と (b) の前景の hub では、同じ端末の session のほかのプロセスも。(e) は、hub の起動のされ方に依らず、upstream の子孫だけ（子の session の中から子の group に入れるのは子孫だけ。ほかの session からは `EPERM`【改訂の実測・PR #36 のレビューの実測。両方の OS で 5/5】）。
   - 足すもの: (a) は hub の `getsid` の確認、`AllowSharedSession`、`--allow-shared-session`、relay への要求（`Setsid`、`session_leader` のログ）、テストのフラグ。(b)、(c) は `getsid` の確認。(e) は `exec.go` の `SysProcAttr` の1行と doc comment だけで、(a) で足すものはどれも要らない。子の止め方は変わらない（いまの `internal/upstream` のテストが、`Setsid` に変えた写しで、両方の OS と race で通った【改訂の実測】。`internal/hub` と `internal/cli` のテストも通った【PR #36 のレビュー（2回目）の実測】）。
   - D53 の文面: (a)〜(c) は変えない（前提のまま）。(e) は、D53 の「前提（relay が hub を session leader として起動する）」を「upstream の子を子だけの session で起動する」に置き換え、「守りの外」の文（「hub の session の中（hub が session leader なら、hub の子孫）」）を「upstream の子孫」に狭める。D53 の文面は変えず、§10 に新しい判断（D-OC4）を足し、D53 の末尾に参照を足す（§10.4）。
   - 変わること（使い方）: (a) は M1 の手動の確認でフラグが要る。(c) は relay ができるまで、macOS で exec を手で動かせない。(b) は前景で J が黙って開く。(e) は変わらない。前景の hub の子が端末を開けなくなる（本番の relay から起動した hub は、もともと制御端末がない）。docker はどれでも変わらない。
   - 推奨の理由: (e) は、守りの外を D53 が「新しく得るものがない」とした相手（upstream 自身とその子孫）だけに縮め、hub がどう起動されたかを確かめる仕組みとフラグを要らなくする（§7.4）。守りを狭めるのではなく、守りの外を狭める向きの変更。(a)〜(c) から選ぶなら (a)。
   - 依存: **7 の答えで、§10.3（relay への要求）と O2（§9。`session_*.go` と cli のフラグ）が変わる**。ほかに変わる箇所の一覧は §7.4。
8. **macOS のコードを CI で見えるようにするか（CI の workflow の変更）。**
   - (a) CI と `check` に、darwin の arm64 と amd64 の `go vet` と、darwin の `golangci-lint` を足す。**推奨。** (b) 足さず、`scripts/test-darwin.sh` に頼る。
   - 推奨の理由: macOS の確認は守りの半分で、実行しない PR でも壊れたことに気づける。費用は CI の数十秒【推測】。引き換え: workflow の変更（ユーザーの確認が要る）。amd64 は vet だけで、実行はしない。
   - 依存: 4 が (a) か (b) のとき（darwin に固有のコードがあるとき）だけ意味がある。relay のメモの B5（CI に macOS のランナーを足すか。実行を見る）とは別のもので、どちらも CI の workflow の変更なので、組で聞く（relay のメモ §11.1、§14 の B5）。

**このほかに、README の「docker 方式を勧める」文の扱い**も、この確認が入るときに見直す条件に当たる（README §7 の「docker 方式の port」の行は「D53 の確認が exec に入ったときに、この勧めを見直す」と書く）。D53 は docker の窓への手を決めていないので、このメモは案を出さない。O2 の PR を出すときに、オーケストレーターがユーザーに聞く（見直す材料: exec は、この確認で別のユーザーと session の外を閉じる見込み。docker は、起動の窓は「Docker が host の port を持ち続ける」という前提のもとで、ない見込み（本物の Docker では確かめていない）。運転中の窓は M4 まで未確認）。

### 10.2 このメモが決めたこと（合意済みの方針の範囲内。(A)）

| 決めたこと | 理由 |
|---|---|
| 自己試験を `prepare` に置き、失敗は終了コード 1（secret の前） | 承認より前に直せる誤りを出す（README §5.3）。「何も起動していない」のまま正しい |
| session leader の確認も `prepare`（7 が (a) で断る場合と (c)。(e) では確認がない） | 同じ |
| Linux の行の絞り方（`127.0.0.1`、`0.0.0.0` と、その v4-mapped だけを数える）。同じ inode の行は1つに数える | 別のユーザーの DoS をなくし、漏れを作らない（§3.2.2。【実測】）。seq_file の読みの重なりで止まらない |
| Linux の解析の失敗、macOS の情報の長さの違い、バッファの上限は、すべて断る | fail-closed |
| 接続ごとに試すなら、張る前の確認にも Linux の試しの bind を入れる（判断点 5 が (a) の場合） | 費用 2µs で、相手に接続を受けさせる前に断れる（【実測】） |
| pid の使い回しの直し（fd を読んだ後に pgid と開始時刻を読み直す。Find の最後に子が reap されていないことを見る） | Find の中の隙を閉じる（§3.2.1、§3.3.5。macOS の読み方は【改訂の実測】） |
| latch を確認の中に置く | 背景の dial のエラーは要求に届かないことがある（§3.1） |
| latch の自己停止は `Stop` の呼び出しに数えない（`Err` は `*OwnerError`） | 確認の失敗が終了コード 0 にならないように（§5.1） |
| `upstream.OwnerCheckBudget`（1 秒）を公開し、relay の `hub.StartBudget` に足してもらう | relay は関数しか見ない（§10.3.1 の (4)） |
| 新しい Phase を足さない。新しい code `upstream_not_verified`（502） | 終了コードを 1〜4 に収める。relay は知らない code を汎用に扱う |
| 出してよいもの: port、子の pid、`/proc` の行の uid。相手のプロセスの名前やコマンドラインは読まない | D34 の考え方 |
| `x/sys` を使わず、Linux は `SYS_GETSID`、macOS は `syscall.Getsid`（7 が (a)〜(c) のときだけ） | `go.mod` を変えない |
| Linux 以外と macOS 以外では、exec を断る（自己試験が常に失敗） | fail-closed。配布は darwin と linux（README §12 の M5） |

### 10.3 relay のメモへの要求

1. 7 が (a)〜(c) なら: hub は `SysProcAttr{Setsid: true}` で起動する（`Setpgid` ではない）。シェル（`sh -c`）などの間のプロセスを挟まない。`--allow-shared-session` を付けない（(a) の場合）。7 が (e) なら: 持ち主の確認のための要求はない（relay は切り離しのために `Setsid` で起動してよい。relay のメモ §5.3 のまま）。
2. ready の前に hub が終了コード 1 で終わったら、それは設定か前提の誤り（自己試験の失敗を含む。7 が (a) か (c) なら、session leader でないことも）。起動し直しで直らないので、繰り返さない。
   - relay のメモの返事: ready の前のどの終了でも、その relay は起動し直さない。hub が 1 で終わったら、relay も終了コード 1（設定や前提の誤り）で終わる（relay のメモ §5.7、§9.2、§11.3 の 2）。待っていたほかの relay の扱いは relay のメモの B7。
3. 終了コード 2 には、port の確認の失敗（`StageOwner`）も入る。起動し直すと 1Password の承認がもう一度出る。起動し直すなら、回数に上限を置く（承認のダイアログが続けて出ないように）。
4. 終了コード 3 には、運転中の port の確認の失敗も入る（3 が (a) の場合）。扱いは「運転中に upstream が終わった」と同じでよい。
5. `X-Relay-Error: upstream_not_verified`（502）は、hub がその upstream を見限った印で、hub はまもなく終わる。その要求を同じ hub に送り直さない（知らない code を hub の失敗として扱う決まりのままでよい）。その要求は誰にも届いていない（§5.4）。
6. 7 が (a)〜(c) なら: hub は、起動のログの1行に、自分が session leader かを出す（`hub is ready` の属性 `session_leader`。§5.4 のログに足す。O2 で入れる）。relay のテストは、`hub.log` でそれを確かめる。7 が (e) なら: この要求はない（hub は session leader かを見ない）。
7. hub の stderr をファイル（`hub.log`）に向ける（README §12 の M2 のまま）。確認の失敗の error の行は、そこに残る。
8. `hub.StartBudget`（relay の Q2 が作る）に、`upstream.OwnerCheckBudget`（O1 が公開する）を、exec のときに足す（§10.3.1 の (4)）。

#### 10.3.1 relay のメモ（PR #37。`origin/m2-design-relay` の §11.2）の要求への返事

| # | relay の要求 | 返事 | このメモの箇所 |
|---|---|---|---|
| (1) | 持ち主の確認の PR のテストは、自分で `Setsid` を付けて hub を起動する。前景の hub の扱いも、その PR で決める | **答えている。** 7 が (a) なら、cli のテストの hub の役を `Setsid` で起動し、`hub.Run` のテストは `AllowSharedSession` を付ける。7 が (e) なら、`Setsid` は確認に要らず、テストの起動はいまのまま | §7.4、§8.3、§9 |
| (2) | 足した code が「upstream に何も届いていない（送り直してよい）」意味なら、明記してほしい | **明記した。** `upstream_not_verified` の要求は、upstream にも port の相手にも届いていない（POST と DELETE。GET だけは、確認を通った接続で先に書かれたものを transport が送り直した場合がありうるが、確認を通っていない相手には届かない）。同じ hub に送り直しても latch で断られる。新しい hub に送り直すかは relay が決める（relay のメモ §7.1 は、どちらにも自動では送り直さない、とした） | §5.4 |
| (3) | 運転中の確認の失敗で hub が終わるなら、起動し直しが続く場面を見てほしい。足りなければ「起動し直しても同じになる」を伝える口を相談したい | **相談する点として残す（このメモは決めない）。** 続く場面はある（§6.2）。口の案は下 | §6.2 |
| (4) | 確認が起動に足す時間を `hub.StartBudget` に入れてほしい | **受ける。** 自己試験（Linux 約 1.5ms、macOS 約 50µs）と ready の Find（数 ms。group のプロセスが多いと増え、502 個で約 3ms【調査の実測】）は小さいが、余裕をもって `upstream.OwnerCheckBudget`（1 秒）を O1 が公開し、relay の Q2 が `hub.StartBudget` で exec のときに足す（`hub.StartBudget` は Q2 が作るので、O1、O2 の時点ではない）。1 が (b)（起動し直す）になれば、1回目の子の後始末（exec は `StopGrace` + 10 秒）、2回目の `ready_timeout`、確認がもう1回分要る | §5.1、§6.1 |
| (5) | 名前とファイルの重なり | 名前は重ならない（このメモ: `Upstream.Dial`、`ServerOptions.Dial`、`ErrUpstreamNotVerified`、`OwnerCheckBudget`、`StageOwner`、code `upstream_not_verified`、7 が (a) なら `AllowSharedSession` と `--allow-shared-session`。relay のメモ: `ConfigData`、`Key`、`Health.Key`、`--config-stdin` など）。`internal/hub/run.go`、`internal/cli/hub.go`、README §8 は両方が触る。順番は W0（O1 → O2）の後に Q2 | §9 |
| (6) | hub が「relay から起動された」ことを知る必要があるなら、明示の印を決めてほしい | **印は使わない。** 7 が (a)〜(c) なら `getsid(0) == getpid()` で見る。7 が (e) なら、起動のされ方を見ない | §5.1、§7 |
| (7) | health の JSON の形を変えない | **変えない**（latch から `Done` までの health に状態を足さない。§6.3） | §6.3 |
| `--lock-fd` | lock を fd 3 で hub に引き渡す案（relay のメモ §3.4、§5.1） | 持ち主の確認には影響しない。確認が見るのは socket の inode（Linux）と socket の fd（macOS）だけで、lock のファイルの fd は対象にならない。fd が upstream の子に漏れないこと（close-on-exec）は relay のメモの責任。macOS の fd の一覧のバッファは、fd が増えても §3.3.3 のやり直しで足りる | §3.2、§3.3 |

**(3) の口の案（relay のメモと相談する点。このメモは決めない）:**

| 案 | 形 | 長所 | 短所 |
|---|---|---|---|
| (i) code を見て止める | relay が `X-Relay-Error: upstream_not_verified` を受けたら、その relay の中では、その key の hub を起動し直さない（KindLost で終わる） | relay の中だけで閉じる。hub の変更が要らない | 一時的な失敗（§6.2 の (c)）でも止まる。ほかの relay（別のセッション）は起動し直す。`Drain` などで code を受けずに hub がいなくなった場合は分からない |
| (ii) hub が理由を残す | hub が、運転中の確認の失敗で終わるとき、理由を state dir のファイル（例: `last-exit`。固定の語と時刻）に書く。relay は起動し直す前に読む | どの relay にも届く。M3 の `stop` と `ps` も読める | hub が state dir を知る口が要る（いまは socket のパスだけ。socket は §4.4 のフォールバックで state dir の外に出うる）。relay の取り決めを hub が知る |
| (iii) `hub.log` の固定の行 | relay が起動し直す前に、`hub.log` の前の hub の行から、運転中の確認の失敗の固定の文（§6.3 の 4）を探す。level（ERROR）と文の両方が契約になる（§6.3 の 4） | hub の変更が要らない（ログの文を契約にするだけ）。relay はすでに起動の失敗で `hub.log` を読む（relay のメモ §5.7） | ログの文が契約になる。読む範囲（前の hub の分）を決める必要がある |
| (iv) 起動し直しの間隔 | relay の起動し直しの上限（relay のメモの B2 の K1a か K1b による）を、確認の失敗に限らず、時間の間隔で絞る | 理由を知らなくてよい | 承認が出る回数は減るが、なくならない |

- どの案でも、hub の側の終了コード（3 か 5。判断点 3）は relay に届かない（relay は自分が起動していない hub の終了コードを知らない）。(ii) と (iii) は、hub の側の小さな変更か、ログの文の契約が要る。決めるのは relay のメモと、ユーザー（承認が続けて出る場面をどこまで受け入れるか）。
- **relay の側の評価（relay のメモ §8 の最後の表と §14 の B2）:** 推奨は (iii)（`hub.log` の固定の行）と (iv)（K1b。key ごとに 10 分に 3 回）の併用。(i) は、latch から `Done` までの間に要求を送った relay にしか届かないので、単独では足りない。全部の relay に届くのは (ii) と (iii)。(iii) を採るなら、§6.3 の 4 のログの行の level（ERROR）と固定の文（`the upstream was stopped because its port could not be verified`）が relay との契約になる。

### 10.4 README に入れる変更の案（README は変えない。ここに並べるだけ）

| 節 | いまの文（要点） | 変える案 |
|---|---|---|
| §5.2 の exec の例と箇条書き | 「github-mcp-server なら `args = ["http", "--listen-host", "127.0.0.1", "--port", "${port}"]` になる（`--listen-host` を省くと全インターフェイスに bind する）」 | 「`--listen-host 127.0.0.1` は必須」に。exec の upstream の規則（`127.0.0.1` ちょうど、`SO_REUSEPORT` なし、hub が起動した process group の中で listen。守らないと起動か運転中に断られる）を1つの箇条で足す |
| §6.2 | 「`setsid` で detach」 | 7 が (a)〜(c) なら: hub は session leader であることを前提にし、exec では、そうでなければ起動を断る（(a) はフラグで続けられる）。7 が (e) なら: 変えない（`setsid` は切り離しのため。持ち主の確認は hub の起動のされ方に依らない） |
| §7「exec 方式の port」 | 窓の記述と「閉じる手として、listener の持ち主の確認を M2 で入れると決めた（守る相手は、別のユーザーと、hub の session の外の同じユーザー。…D53）。それまでは、この危険を受け入れている（D28、D52）」 | 実装の後: 確認の形（ready のときと接続ごと）、守る相手と守りの外、確認が働かない環境（sandbox など）では exec の hub が起動しないこと。守りの外は、7 が (a)〜(c) なら「hub の session の中（hub の子孫。前景の hub で `--allow-shared-session` を付けた場合は同じ session のほかのプロセスも）。`getsid == getpid` は必要条件でしかない」、7 が (e) なら「upstream の子孫（upstream が起動したプロセス）」。どちらも、同じユーザーのほかの手と root は範囲の外 |
| §7「docker 方式の port」 | 「…D53 の確認が exec に入ったときに、この勧めを見直す」 | 見直しの結果（§10.1 の後の段落。ユーザーが決める） |
| §8 の `hub` の行と終了コードの表 | `hub --config <file> --socket <path> [--name <n>]`。3 = 運転中に upstream が終わった | 7 が (a) なら `--allow-shared-session`。3 の意味を広げる（3 が (a) の場合）。1 に自己試験の失敗（7 が (a) か (c) なら session の失敗も）を例として足す |
| §10 | D53 まで | 仮の名前で足す: **D-OC1**（確認の形: ready の Find と、接続ごとの張る前・張った後の Recheck、latch、Linux の行の絞り方と試しの bind、macOS の libproc と `soi_options`、pid の使い回しの直し）、**D-OC2**（失敗の振る舞いと終了コード。B 1〜3。latch の自己停止と `Err`）、**D-OC3**（自己試験を secret の前に）、**D-OC4**（B 7。下の行）、**D-OC5**（upstream の規則。B 5）、**D-OC6**（A7 は入れない。B 6）、**D-OC7**（darwin の静的検査を CI に。B 8） |
| §10 の D-OC4（7 の答えで中身が変わる） | — | 7 が (a) なら: 「前景で動かす hub（session leader でない hub）は、exec では既定で起動を断る。`--allow-shared-session` で明示したときだけ warn を出して続ける」。7 が (e) なら（文案）: 「**D53 の前提（relay が hub を session leader として起動する）を、hub が exec の upstream の子を子だけの session で起動する（`Setsid`）形に置き換える。** 子の group に入れるのは子の session の中のプロセス（upstream の子孫）だけになり、hub の起動のされ方（relay から、前景のシェルから、テストから）に依らずに、hub の session のほかのプロセス（`op`、前景の hub の同じ端末の job）も守る相手に入る。守りの外は upstream の子孫に縮む（D53 が『新しく得るものがない』とした相手）。relay は、切り離しのために hub を `setsid` で起動する（M2）が、持ち主の確認の前提ではない。理由: 別の session からの `setpgid` は `EPERM` で、子を `Setsid` で起動すると J は hub が session leader かどうかによらず閉じた（Linux と macOS で 5/5。PR #36 のレビューと改訂の実測）。hub が session leader かを確かめる仕組みと前景の hub のフラグが要らなくなる。子の止め方（group への signal）は変わらない。引き換え: 子は制御端末を持たない（relay から起動した hub の子は、もともと持たない）。採らなかった案: 子は `Setpgid` のまま、hub が session leader でなければ起動を断る（前の推奨）」。あわせて、**D53 の行の末尾に参照を足す**（D53 の文面は変えない。D28 の「訂正した（D52）」と同じ形）: 「前提と守りの外は D-OC4 で置き換えた」（(e) では、D53 の「hub の session の中（hub が session leader なら、hub の子孫）は守りの外」の文も、「upstream の子孫は守りの外」に狭まるため。PR #36 のレビュー（2回目）の推奨 2） |
| §11 | — | 10（CI の macOS のランナー）に、darwin の vet と lint を Linux で回す形（B 8）を書く |
| §12 の M2 | 「着手の前に」の持ち主の確認の項（「前提は、relay が hub を session leader として起動すること」）、本文の「exec の upstream の listener の持ち主の確認（D53）。…hub を session leader として起動することが前提」 | 決まった細部への参照（このメモ）に置き換える。O1、O2 の2本。relay の PR より前。7 が (e) なら、「前提は…」の2か所を消す（D-OC4 を参照） |
| §12 の M4 | — | 確かめる項目に足す: MCP host から起動された hub で自己試験が通ること（sandbox）。本物の github-mcp-server を exec で起動して確認が通ること（`--listen-host 127.0.0.1`）。macOS の別のユーザーとの共存（手動） |
| §14.1 | テストの書き方の制約 | `_darwin.go` のテストは `scripts/test-darwin.sh` でしか走らないこと。7 が (a) なら、exec の `hub.Run` のテストは `AllowSharedSession` を付けること。別の uid のテストは root のときだけ |
| `docs/manual-test.md` | — | macOS の別のユーザーとの共存（§8.4）。MCP host の sandbox の中の自己試験 |

## 11. 未確認のこと、危険、M3 と M4 への申し送り

### 11.1 このメモの作業で確かめたこと（条件）

- **【実測】の条件:** `dev` コンテナ（Linux arm64、Go 1.26.11、root）と、この Mac（macOS 27.2.1、arm64。`scripts/test-darwin.sh` でクロスビルドしたテスト用バイナリ。race なしと `--race`）。worktree の一時フォルダの試作の package（コミットしていない。終わった後に消した）。stub の `op` を PATH の先頭に置いた（記録は空）。本物の `op`、Docker のコンテナ（`dev` 以外）、MCP host は使っていない。
- 確かめたこと: §3.6 の表。あわせて、Linux の標準の `syscall` に `Getsid` がないこと（`SYS_GETSID` の定数だけ。darwin にはある）。darwin の arm64 と amd64 の `go vet`、amd64 の `go test -c`、darwin amd64 の `golangci-lint`。`net/http` の `dialConnFor` が、渡せなかった dial のエラーを捨てること（読んだ）。
- 試作で確かめていないこと: J、S1〜S4、R1〜R3（調査の実測を引いた）、`StartExec`、`hub.Server`、`hub.Run` に組んだ形。
- PoC の原本は、まだ scratchpad にしかない（別のワーカーが `docs/investigation/m1-port-window-poc/` に残す PR を作っている）。このメモが引く PoC の数字は、調査メモの節から引いた。
- **【改訂の実測】の条件:** 同じ `dev` コンテナと Mac（race なしと `--race`。`--race` は `internal/upstream` の写しだけ）。worktree の一時フォルダの package 2つ（コミットしていない。終わった後に消した。写しは scratchpad の `m2-design-owner-check-rev/`）: (1) J の形と `Setsid` の影響を見る package（§7.2 の表）と、macOS の `PROC_PIDTBSDINFO`、Linux の stat の starttime の読み（§3.2.1、§3.3.5）。(2) `internal/upstream` の写しで、`exec.go` の `Setpgid: true` を `Setsid: true` に変えただけのもの（そのテストを全部回した）。stub の `op` を PATH の先頭に置いた（記録は空）。本物の `op`、Docker のコンテナ（`dev` 以外）、MCP host は使っていない。
- 改訂で確かめていないこと: 確認の仕組みと `Setsid` を組んだ形（O1 のテストで当てる）、制御端末の振る舞い（§7.3 の【推測】。実装の PR か M4 で見る）、pid の使い回しの直しを入れた Find（読み方の部品だけ。O1 の `TestOwnerPidReuse`）。`hub.Run` と cli を `Setsid` の子で回すことは、PR #36 のレビュー（2回目）が `internal/hub` と `internal/cli` のテストで確かめた（§7.2）。
- 改訂で読んで確かめたこと: latch が `Stop` を通ると終了コード 0 になる経路（§5.1）。`net/http` の `shouldRetryRequest` と `isReplayable`（§5.4）。

### 11.2 未確認と危険

- **組んだ形の「閉じる」は見込み。** 部品と試作の実測からの見込みで、O1 と O2 のテスト（§8.3）で当て直す。
- **macOS の別のユーザーとの共存:** 確かめていない（アカウントを作れない）。確認は自分の group しか読まないので判定はできるが、別のユーザーが `127.0.0.1` に並べられるかは、同じユーザーでの共存の実測と XNU の記憶に頼っている。手動の確認（§8.4）。
- **macOS の amd64:** ビルド、vet、lint まで。実行していない（offset は固定長の型と LP64 で同じ見込み【レビューの読んだ】。自己試験が毎回の起動で確かめる）。
- **macOS のほかの版:** offset は 27.2.1 の arm64 で求めた。版が変わってずれれば、自己試験が失敗して exec の hub は起動を断る（漏れにはならない）。
- **libproc の errno:** 取れないので、失敗の理由（権限、プロセスがない、fd がない）をログで分けられない。
- **sandbox の中の hub:** MCP host の sandbox の中で `/proc` や `proc_info` が読めないと、自己試験が失敗し、exec は使えない（M4）。docker は影響を受けない。
- **本物の github-mcp-server を exec で:** M4。
- **確認の一時的な失敗の頻度:** 分かっていない。多ければ、運転中の失敗で hub を止めるのは厳しすぎる（B 2）。
- **Linux の `hidepid`、dumpable でない upstream、別の network namespace:** 断る方に倒れる見込み【推測】。試していない。`hidepid` のある `/proc` は、自動テストにも PoC にも入っていない。
- **自動テストにも PoC にも入っていない場面（ほかのレビューから）:** Linux の別 uid の組で、子がふつうのユーザーの場合（調査で実測したのは、子が root の組だけ。§8.4 で root のときだけ走るテストの案）。孫だけが listen する upstream（shell の wrapper、`npx`。孫が group に残っていれば通る見込み【推測】。§4.2）。`hidepid` のある `/proc`（上）。
- **Linux の費用:** 接続ごとに約 1ms（`/proc` の全行に比例）。ソケットの多い機械では増える。必要なら `sock_diag`（C）。
- **pid の使い回し（直した後に残る隙）:** Find の中の隙は、pgid と開始時刻の読み直しと「子が reap されていない」の確かめで閉じる（§3.2.1、§3.3.5。(A)）。読み直しの pgid だけでも閉じる見込み【推測。コードと POSIX の記憶から】: 子が reap されていない間、子の pid（＝ group の番号）はほかに割り当てられず、その group に入れるのは同じ session のプロセスだけ（7 が (e) なら子の子孫、(a)〜(c) なら hub の session のプロセス。どちらも守りの外）なので、pid を得た session の外の相手の pgrp は子の pid にならない。開始時刻は二重の守り（Linux の starttime は clock tick（ふつう 10ms）の単位、macOS は µs の単位【改訂の実測】）。残るのは、(2) Linux の Recheck は inode だけを見る。子の listener が閉じた後に、別の socket が同じ inode の番号を得て、同じ port で listen する場合（inode の番号は増えていく数で、使い回しは現実的でない見込み【推測】）。作ってはいない。(3) macOS で「子がまだ reap されていない」を `processGroup.reaped()`（`os.Process.Signal(0)`）で見るとき、`wait4` が戻ってから Go の `os` が done の印を立てるまでの、ごく短い間は、`kill(pid, 0)` が使い回された pid に当たりうる【推測: PR #36 のレビュー（2回目）。Go の `os` の darwin の作りの記憶。Linux は pidfd なので当たらない見込み】。数 µs の間に同じ pid が使い回される必要があり、実害はない見込み。
- **子が張る前と張った後の間だけ `SO_REUSEPORT` を立てて戻す形（PR #36 のレビューの細部 13）:** ② と ④ は、その時点の検査。子が ② の後に `SO_REUSEPORT` を立て、相手が bind・accept・close し、④ の前に子が旗を外すと、④ の試しの bind は `EADDRINUSE` で通りうる（Linux は立てた後に外せる【PR #36 のレビュー。試していない】）。upstream 自身の普通でない動き（規則 R2 を、確認の間だけ破る）で、守りの外の upstream が協力する形なので、受け入れて書くだけにする。macOS も、④ の時点の `soi_options` を見るだけなので同じ形【推測】。
- **制御端末:** 7 が (a)〜(c) なら、hub が session leader になったことで、制御端末がないので、hub と子孫が端末を開くと、Linux ではそれが hub の session の制御端末になりうる【推測】（`op` が `/dev/tty` を開く場合など。M1 のメモ §11.2 の「`op` と端末」）。7 が (e) なら、同じことが upstream の子の session についても言える（§7.3）。relay のメモと M4 で見る。
- **`getsid == getpid` は必要条件（7 が (a)〜(c) のときだけ）:** シェルの `exec` で起動した hub は leader でも、session に背景の job が残りうる（§5.1）。7 が (e) なら、この問題はない。
- **docker:** この確認は docker に当たらない（D53。§7 の扱い）。docker の窓は M4 まで未確認のまま。

### 11.3 M3、M4 への申し送り

- M3: hub が kill -9 されたときに残る exec の子の掃除（いまのまま。7 が (e) でも、子が残ることと手がかり（ログの pid）は変わらない【改訂の実測。§7.3】）。確認が upstream を止めた後の終わり方は、運転中の終了と同じなので、M3 の idle と signal の設計に新しい形は増えない見込み。
- M4: §10.4 の M4 の行（sandbox の自己試験、本物の github-mcp-server を exec で、macOS の別のユーザー）。docker の窓の確認（README §12 の M4 のまま）。docker を勧める文の見直しの材料。
