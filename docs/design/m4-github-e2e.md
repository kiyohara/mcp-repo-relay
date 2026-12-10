# M4（GitHub プリセットと E2E）の設計メモ

M4（README §12）の設計。M1〜M3 のメモ（`docs/design/m1-hub.md`、`docs/design/m2-relay.md`、`docs/design/m2-owner-check.md`、`docs/design/m3-lifecycle.md`）と同じく、レビューとユーザーの判断を経て、M4 の実装と、立ち会いの回の手順の仕様になる。

- 作成: 2026-12-10（このメモの PR）。コードは書いていない。
- **直し: 2026-12-10（Codex のレビューの1回目への対応。E2E の安全に関わるもの）。** 判定は「直してから」。E2E がリポジトリと外に何をしうるかに関わる所を直した: allowlist の外の試しを、対象を持たない引数で、開いた PR のない時点に移した（§3.6）。書き込み先を、ハーネスの定数の1つのリポジトリに固定し、掃き出しを「run の印を持つもの」に戻し、印のないものは閉じずに止まる形にした（§3.4、§3.5、§3.9）。印を作る前に記録し、ラベルの失敗をすぐ閉じる組の失敗にし、閉じられなかったら「未回収あり」で終わる形にした（§3.5、§3.9）。`stop` と `logs` に同じ `--root` を渡し、hub が1つであることを `meta.json` と health で見る形にした（§3.4、§3.9）。`op` と `docker` の解決先を、ユーザーが絶対パスで確かめる形にした（「本物であることを確かめる」とは言わない。§3.2、§3.4）。記録を許した欄だけから組み立てる形にした（§3.10）。403 のやり直しを、行でなく依存の組で行う形にした（§3.8）。参照のファイルの確かめと、TOML の作り方を固くした（§3.3）。S1 の中の順を、使っている間に測るものが終わりの前に来る順にした（§3.7、§11.1）。
- **直し: 2026-12-10（同じレビューの残り）。** `doctor` の起動試験（J10）を、回収の契約と手間の見積もりから作り直し、推奨を外してユーザーが T1 と T3 から選ぶ形にした（§6.2）。引数の形を、いまの CLI（名前が先）に合わせた。`init` の書き方を、一時のファイルから上書きしない形で置く形にし、`.gitignore` の知らせを `git` を呼ばない固定の案内にした（§2）。Docker の実測から言えることを狭めた（§4.2、§4.3）。J1 に、推奨を採ると `CLAUDE.md` の決まりに例外の文が要ることを書いた。#34 の手順を P4 に入れた。§12 の頭に、ユーザーに聞く形の一覧を置き、§13 と §3.8 から2つを判断点に上げた（J12、J13。`doctor` の起動試験の残った個体は J10 に入れた）。PR の分け方を直した（P1 と P3 の順、P2 の分け、`scripts/manual/e2e/` の持ち主、P7 の時期。§10）。どの (B)、(C) の項目も、ちょうど1つの回に入るようにした（§11）。対応表の抜け（§0）、手順書の番号の読み（§0.8、§5.1）、裏付けのない言い切りの印（§3.5、§4.3、§16）、relay の名前（要件の番号と重ならないように RA〜RC に変えた）と、J7 の案の名前（実装の PR と紛れないように V1〜V3 に変えた）を直した。
- **直し: 2026-12-10（Codex のレビューの2回目への対応）。** 確かめられないものは、閉じない、消さない、signal を送らずに止まる側に倒した。掃き出しが自動で閉じるのは、この worktree の記録に保存した、終わった run の印と完全に同じものだけにし、回収を「ラベル、closed、pending の review なし」の3つの読み直しで確かめる形にした（§3.5、§3.9）。1a が期待どおりに断られたときだけ write に進み、組の中の依存と、試しと回収の両方に使う呼び出しの記録と、run 全体の合否を1か所に書いた（§3.5、§3.6、§3.8）。#57 と #58 を E2E のスクリプトから外し、E2E の後に S1 の中で、使い捨ての git の repo で行う形にし、追加の段を作ったものの回収の後に置いた（§3.7、§11.1。オーケストレーターの決め）。hub の後片づけで、relay の終了と `hub.lock` が空いたことを確かめる形にした（§3.9）。参照のファイルを `O_NOFOLLOW` で開いて fd の上で確かめる形にし（§3.3、§9）、承認したパスの保証を1つの起動の中に限った（§3.2）。`init` の親を1段ずつ開いて固定し、言い過ぎと終了コードを直した（§2.1、§2.2、§13）。#38 を、隔離を確かめてから本物を起動する順にし（§4.3）、J1 の (W) を部分の確かめにした。`doctor` の起動試験の、記録の状態ごとの扱いと D93 の広げを書き（§6.2、J10）、回と PR の依存を §11 の1つの表にそろえた。判断点の印を直し（§12）、`WaitDelay` を §12.2 に、受け入れへの影響を J12 に移した。外の要約だけによる所に【推測】を付けた（§3.7、§4.3、§6.5、J9、§16.2）。
- **直し: 2026-12-10（ユーザーの決定を入れた）。** ユーザーが 2026-12-10 に J1〜J13 に答えた（推奨と違う答えはない。推奨を付けていなかった J10 は T3）。J4（F3 と (h2)）と J10（T3）は、マイルストーンの範囲の変更として決めた。§12 の頭に決定の表を置き、各 J に「決定」の行を足した（案と比べの文は経緯として残した）。§12.3 にオーケストレーターの決め（K1〜K10 は提案のとおり、`scripts/manual/e2e/` は P2b）と、残っている `CLAUDE.md` の例外の文を書いた。J10 = T3 に合わせて、P3 と `doctor` の起動試験を本文から外した（§0.1 の R16、§0.6、§1.1、§3.7、§3.9、§8、§9、§10.1、§10.2、§11 の表、§11.1 の 7、§11.2、§13、§16.3）。§6.2 の T1 の形と手間の見積もりは、後で決めるときの材料として残し、§16.4 から指した。§14 に、T3 と F3／(h2) による README の範囲の変更（§12 の M4 の起動試験の箇条と D79 の送り先、完了条件の slapex と host の文、§13 との食い違いの解き方）と、新しい D の案を書いた。ほかの節は、決定で言い方が変わる所だけを直した（設計の中身は変えていない）。
- 前提: README（§4〜§8、§9、§10 の D1〜D98、§11、§12 の M4、§13、§14.1、§14.3、§14.4、§15）、上の4つのメモ、`docs/test-doubles.md`、`docs/manual-test.md`、`docs/host-protocol-probe.md`、`docs/investigation/m0-github-mcp-server.md`。コードは `044e618`（このブランチの分かれ目）。
- **このメモの背骨は、実行の分類（§1.2）。** M4 の仕事の多くは、コードを書く所と、本物を動かす所に割れる。本物を動かす所は、だれが、いつ、何の確認のもとで行うかが先に決まらないと進まない。それで、対応表（§0）の各行に、コードと実行の分類を別々に書いた。
- 印: **【読んだ】** は文書かコードを読んで確かめたこと（出どころを添える。公開のソースを Web で読んだものは「要約経由」と添える。要約を返す道具を通したので、原文と1字ずつは照らしていない）。**【推測】** は読んでも試してもいないこと（立ち会いの回で測る一覧に入れた。§16.3）。**【実測】** はこのメモの作業で試したこと（`dev` コンテナでの小さな Go の試しだけ。§17）。
- 名前: R1 などは README §12 の M4 の箇条、N2 などは README §11 の項目、K1〜K7 は「M3 の後の候補」、K8〜K10 はオーケストレーターの引き継ぎノートにある、そのほかの候補（§0.7）、J1〜J13 は判断点（§12）、P1〜P7 は実装の PR（§10。P2 は P2a と P2b に分けた）、S1〜S3 は立ち会いの回（§11）、RA〜RC は E2E の relay（§3.4。要件の番号 R1〜R24 と重ならないように、この名前にした）。手順書の番号は `docs/manual-test.md` の `#` の番号。
- このメモの作業では、本物の `op`、MCP host、`dev` 以外のコンテナ、E2E リポジトリのどれにも触れていない。github-mcp-server の image も起動していない。README と、このメモ以外の文書は、この PR では変えない。README に入れる変更は §14、手順書に入れる変更は §15。
- slapex（既存の `github-op-integrated`）からは、公開してよいもの（tool の名前、除外の方針、PAT の権限の注記、host の設定の形）だけを写した。写したものの一覧は §7.3。

## 0. 対応表

もとの資料の項目を1行ずつ並べる。分類（§1.2）: **(A)** ワーカーが `dev` コンテナか `scripts/test-darwin.sh` で行える。確認は要らない。**(B)** Mac で、毎回ユーザーの確認が要る（本物の `op`、E2E リポジトリへの write、`dev` 以外のコンテナ、`scripts/dev-doctor.sh --e2e`）。**(C)** ユーザーだけが行える（MCP host、slapex の置き換え、別の macOS ユーザー、GUI から起動した host）。「コード」はそのための実装か文書の分類、「実行」は確かめを動かす分類。**送る** は M4 では扱わず、行き先を書いたもの。**落とす** は扱わないと提案するもの。

### 0.1 README §12 の M4 の箇条

| # | 項目 | コード | 実行 | 節 |
|---|---|---|---|---|
| R1 | `init github` と `github.toml.example`（slapex の allowlist、除外方針、PAT 権限の注記を移植） | (A) P1 | (A)。slapex での試しは (C) S3 | §2 |
| R2 | 本物の github-mcp-server（digest 指定の image）と本物の GitHub API での E2E。token は本物の `op` で読む | (A) P2a、P2b | (B) S1 | §3 |
| R3 | allowlist の 16 tool をすべて呼ぶ（issue、PR、review、CI の read と log） | (A) P2a、P2b | (B) S1 | §3.5 |
| R4 | allowlist の外の tool が一覧に出ず、呼び出しも断られる | (A) P2a、P2b | (B) S1 | §3.6 |
| R5 | PAT の権限の検証（403 の洗い出しと、推奨の権限への反映） | (A) P2a の記録の形 | (B) S1。権限の変更は (C) | §3.8、J7 |
| R6 | `exec` 方式は偽 upstream で検証する | 済み（M1〜M3 のテスト） | (A) | §3.1 |
| R7 | Docker Desktop のコンテナから GitHub API に届く。追加の `docker` 引数が要らない（README §11-8） | なし（E2E が兼ねる） | (B) S1 | §4.1 |
| R8 | docker の port の窓の前提（D52）を確かめ、exec と docker のどちらを勧めるかを決める（D74）。手順書 #32、#33 | (A) P4（手順の直し） | (B) S2。勧めはデータの後にユーザーが決める | §4.2、J1、J8 |
| R9 | 本物の 1Password: TTY のない hub からの承認、承認の後、2セッション目で承認が出ない、op のモックとの照合、補助のプロセス、`KillGrace` + 1 秒 | (A) P6（結果しだいの直し） | (B) S1 | §5 |
| R10 | 持ち主の確認の自己試験が、host の sandbox の中で通るか（D57。#34） | なし | (C) S3 | §7.1 |
| R11 | 本物の github-mcp-server を exec で起動して確認が通るか（D59。#38） | (A) P4（手順） | (B) S2 | §4.3、J6 |
| R12 | macOS の別のユーザーとの共存（#37、#42〜#44） | なし | (C) S3 | §7.1 |
| R13 | MCP host ごとの起動時の cwd | なし | (C) S3 | §7.1 |
| R14 | GUI から起動した host での PATH の補完（#59） | (A) P4（手順の直し） | (C) S3 | §7.1、J1 |
| R15 | `hub.log` の量と回転（D78。#60） | 回転を入れるなら (A) M4 の後 | (C) S3 の終わりの日々の利用（E2E の量は、S1 の記録を材料に使う） | §6.1 |
| R16 | `doctor` の upstream の起動試験（D79） | 送る（J10 = T3 の決定。M4 では作らない。M4 の後にあらためて決める） | 行わない（J10 = T3） | §6.2、J10、§16.4 |
| R17 | 本物の Docker での kill -9 の後の残りと、`stop` の時間（#57、#58） | (A) P4（手順の直し） | (B) S1 | §4.4、J1 |
| R18 | `idle_timeout` の既定（30 分）が合うか | 変えるなら (A) M4 の後 | (C) S3 の終わりの日々の利用 | §6.3 |
| R19 | M3 の後の候補（7件） | §0.7 | §0.7 | §0.7 |
| R20 | 完了条件: 並列の複数の relay から、1つの hub 経由で操作が通る | (A) P2a、P2b | (B) S1 | §3.4 |
| R21 | 完了条件: E2E は環境変数で有効にしたときだけ動き、CI と通常の `go test` では skip | (A) P2a、P2b | (A) で門を確かめる | §3.2、J3 |
| R22 | 完了条件: slapex で既存の `github-op-integrated` を置き換え、各 host から PR や issue の操作と CI の read ができる（README §12 の文のとおり。操作は read に限らない） | なし | (C) S3 | §7.2、J4 |
| R23 | 完了条件: 同じリポジトリの2セッション目で承認が出ない | なし | (B) S1（端末の relay）、(C) S3（host。#45） | §3.4 |
| R24 | 完了条件: 手で行う手順を `docs/manual-test.md` に残す | (A) P4、P7 | (A) | §15 |

### 0.2 README §11 の項目

| # | 項目 | コード | 実行 | 節 |
|---|---|---|---|---|
| N2 | host ごとの起動時の cwd（サブフォルダ、worktree、GUI。probe の §4.5、§4.6） | なし | (C) S3 | §7.1 |
| N4 | TTY のない detach したプロセスからの `op`（#13、#16。relay が起動した hub で） | なし | (B) S1 | §5 |
| N8 | Docker Desktop で `docker_args` が要らないこと（D24） | なし | (B) S1 | §4.1 |
| N9 | E2E のハーネスが本物の `op` をどう呼ぶか、`op://` をどこに書くか、op のモックとどう切り替えるか | (A) P2a、P2b | (B) S1 | §3.2、§3.3、J3、J5 |
| N7 | ライセンス（MIT 想定） | 送る（M5。README §12 の M5 の LICENSE） | - | §16.4 |
| N10 | CI の macOS のランナー（D16） | 送る（M5。README のまま）。見直すのは M5 の前（M4 の完了の記録のとき） | - | §16.4 |

### 0.3 M1 のメモの M4 への申し送り（`docs/design/m1-hub.md` §11.2）

| 項目 | コード | 実行 | 節 |
|---|---|---|---|
| 本物の `op` の承認の回数（#12）、TTY のない hub（#13）、`--no-newline` と終了コード（#1〜#4） | P6（結果しだい。D23 の切り替えを含む） | (B) S1 | §5 |
| `SecretTimeout`（90 秒。D31）と `ready_timeout`（30 秒）の既定を、承認の時間切れ（#6）を測って見直す | P6（結果しだい） | (B) S1 | §5.3 |
| docker の前提と、運転中・終了のときの窓（#32、#33） | P4 | (B) S2 | §4.2 |
| 偽の `docker` と本物の差（#17〜#31、`docs/test-doubles.md` §6.5） | P4（#29〜#31 の手順の直し）。違いが見つかれば P6 で偽物と §6.5 を直す | (B) S2（#17〜#28）、S1（#29〜#31） | §4.4 |
| `rm -f` が自動の削除と重なって終了コード 4 になる場面 | なし | (B) S1 で見る | §4.4 |
| `op` が成功の経路で補助のプロセスを残すか（#15）と `WaitDelay` | P6（結果しだい） | (B) S1 | §5.3 |
| `op` が `/dev/tty` を開いて SIGTTIN で止まるか（#16） | なし | (B) S1 | §5 |
| `op` の `Detail` の文と、bizdate のトラブルシュート表との照らし | 落とす（#4〜#10 の本物の文で、モックと `Detail` を直接照らす。§5.2） | - | §5.2 |
| 端末の SIGINT が docker の CLI に直接届くと、停止が異常終了に見える、という理由（M1 §11.2 の「推測のままの点」） | なし（`Setpgid` と取り消しの優先で、どちらでも困らない形。M1 §11.2） | (B)。#31 を手順書どおり端末の hub の SIGINT で行う場合に、終了コードとログで見る（§4.4。E2E の `stop` での代わりでは見えない） | §4.4 |
| ready の試行の誤りの残り方（docker では、公開した port の手前の proxy が接続を受けるので起きにくい見込み。本物の Docker では確かめていない。M1 §5 の ready の箇条） | P6（結果しだい） | (B) S1（E2E の起動の `hub.log` で、ready までの試行の誤りの分類を見る） | §4.4 |

### 0.4 M2 の relay のメモの M4 への申し送り（`docs/design/m2-relay.md` §16）

| 項目 | コード | 実行 | 節 |
|---|---|---|---|
| 本物の host から relay を使う、2つ目のセッション（#45） | なし | (C) S3 | §7.1 |
| host が起動の途中で relay を打ち切る（#46。C3） | なし | (C) S3 | §7.1 |
| 本物の `git` での key（#47）、大文字小文字（#48）、Command Line Tools のない Mac（#49） | なし | #47、#48 は端末からも行える（`[secrets]` のない定義なら `op` も Docker も要らない）。host から行う分と #49 は (C) S3 | §7.1 |
| 運転中の承認（#50） | P4（手順の直し） | (B) S1（端末の relay） | §3.7 |
| 起動し直しの上限 3 回 / 10 分（#51。D64） | 変えるならデータの後 | (C) S3 の終わりの日々の利用（S1 の #50 は材料の1つ） | §6.4 |
| idle の接続を閉じる瞬間の 502（#52。D66） | なし | (B) S1 で軽く見る | §6.5 |
| host の確認のフラグの回（C3、C7、C8） | なし | (C) S3 | §7.1 |
| M4 の `init` が予約名を作らないこと（`docs/design/m2-relay.md` の予約名の節の申し送り） | (A) P1（プリセットの名前が予約名でないことのテスト。§2.4） | (A) | §2.4 |

### 0.5 `docs/design/m2-owner-check.md` §11.3

| 項目 | コード | 実行 | 節 |
|---|---|---|---|
| sandbox の中の自己試験（#34） | なし | (C) S3 | §7.1 |
| 本物の github-mcp-server を exec で（#38） | P4（手順） | (B) S2 | §4.3、J6 |
| macOS の別のユーザー（#37、#42〜#44） | なし | (C) S3 | §7.1 |
| docker の窓と、docker を勧めるかの材料（#32、#33、D74） | P4 | (B) S2 | §4.2 |
| 他人のソケットが見えないのは OS か sandbox か（#35） | なし | (C) S3（Terminal と Claude Code のシェルの比べ） | §7.1 |
| amd64 の offset（#36） | なし | (C)。Intel の Mac がなければ「確かめられない」と記録する | §7.1 |
| 前景の hub の端末（手順書 §4） | 済み（#40、#41。2026-12-06） | - | - |

### 0.6 M3 のメモの M4 への申し送り（`docs/design/m3-lifecycle.md` §15.3）

| 項目 | コード | 実行 | 節 |
|---|---|---|---|
| §11.6 の 1〜5 のうち #57〜#60 | P4（#57〜#59 の手順の直し） | #57、#58 は (B) S1（E2E の後、使い捨ての git の repo で）。#59、#60 は (C) S3 | §4.4、§7.1、§11 の表 |
| `hub.log` の量と回転（U3。D78） | データの後 | (C) | §6.1 |
| `doctor` の起動試験（U4。D79） | 送る（J10 = T3 の決定。M4 の後にあらためて決める） | 行わない（J10 = T3） | §6.2、J10、§16.4 |
| `idle_timeout` の既定 | データの後 | (C) | §6.3 |
| M3 の後の候補 | §0.7 | §0.7 | §0.7 |

### 0.7 M3 の後の候補（README §12 の M4 の最後の箇条）

扱いは提案。決めるのはオーケストレーター（どれも README §10 の判断を変えない）。

| # | 候補 | 提案 | 理由 |
|---|---|---|---|
| K1 | `internal/state` の誤りの鎖に、記録から読んだパスが残る（PR #76） | 落とす（README の「分かっている限り」に残す） | 呼ぶ側は型と分類だけを出している（D34 は守られている）。鎖からパスを消すと、テストが見る手がかりも減る |
| K2 | 共有の Docker のコマンドの実行が、leader を回収した後に process group に signal を送りうる（PR #79） | 送る（M1 の U3 と同じ受け入れ） | 塞ぐには reap せずに終わりを知る作り（M1 §11.2）が要る。id が一周する必要があり、M4 の確かめの範囲を広げない |
| K3 | 知らないパスと `/mcp` の debug のログが、送り手のメソッドとパスを写す（PR #78） | M4 の P5 で小さく直す（固定の分類に替える。メソッドは既知の集合（`GET`、`POST`、`DELETE` など）の名前か「other」、パスは既知のパスの名前か「unknown」） | 送り手は同じユーザーのクライアントで、CLAUDE.md の「upstream が決められるバイト列」には当たらない。ただ、hub が自分で書く行に外のバイト列を写さない、という線（§8 の「外の package の誤りは固定の分類と型の名前だけ」）にそろえる。`%q` と長さの上限では、外のバイト列を写すことに変わりがない |
| K4 | health と 202 の欄の名前の大文字小文字（PR #79、#80） | 落とす | D33 の線で「備えは足さない」と決めた |
| K5 | op のモックに子の終わりを見る口 | 送る（要るテストが出たとき） | M4 の自動テストに、これを要するものがない |
| K6 | host の確認のスクリプトの改善 | P4 で直す（1回でも止めた回のやり直しの道と、案内の文の直し）。未測定の回（フラグの回など）を測るかは S3 の前にユーザーに聞く（§11.3） | 何を直すかは記録されている（PR #58 の受け入れた限界と、オーケストレーターの引き継ぎノートの M3 の後の候補の節）。S3 で使う前に直しておくと、ユーザーの手間が減る |
| K7 | `docs/design/m1-hub.md` の 413 の注（M2 からの持ち越し） | P5 で直す（文書だけ） | D70 で relay が本文を送り切るようになった後の言い方に合わせるだけ |
| K8 | 共有のテストの helper が、失敗の道で signal を送りうる（relay のテストの後片づけ、偽の Docker の後片づけ、など） | 送る（M4 の後。K2 と同じ受け入れ） | 失敗の道だけで、M4 の確かめの範囲を広げない |
| K9 | 古いメモ（m1、m2）に残る、M3 を未来形で書いた所 | P5 で直す（文書だけ） | M3 が済んだ後の言い方にそろえるだけ |
| K10 | 手順書 §6 の helper（`killhub`、`hubcheck`、`send`、`lockstate`、`cleanup`）の、確かめていない振る舞い（出力の形） | ユーザーが #53〜#56 を行った結果で、P4 で直す（S1 で #57 を行う前） | 違えば照らしが通らず、何もしない側に倒れる作りだが、S1 で使う前に確かめたい |

### 0.8 手順書の番号のうち、M4 のもの

| # | 内容 | 実行 | 回 |
|---|---|---|---|
| 1〜12 | 本物の `op` とモックの照合（端末から） | (B) | S1 |
| 13 | relay が起動した hub からの `op`（承認が出るか） | (B) | S1（E2E の最初の起動で兼ねる） |
| 14 | 承認の後、**同じ hub から**もう一度 `op read` したときと、別の hub からのとき | (B) | S1（端末。#13 の代用の形で続けて読む。E2E の2本目以降の relay は hub を使い回し、`op` を呼ばないので、#14 の代わりにならない。§5.1） |
| 15 | `op` の成功の後に、process group に補助のプロセスが残るか（pgid の列で見る） | (B) | S1（端末。§5.1） |
| 16 | 承認を待つ間の `op` のプロセスの状態（`T` で止まっていないか） | (B) | S1（E2E の最初の起動の、承認を待つ間に、ユーザーが `ps -o stat` で見る。起動が成功しただけでは足りない） |
| 17〜28 | Docker の CLI の挙動（主に `golang:1.26.11`。§4.4） | (B) | S2 |
| 29、30 | hub から本物の Docker（daemon が固まる、port の食い違い） | (B) | S1（本物の PAT で。J1 の 1b は (R) に決まった。いまの手順はダミーの token で、本物の `op` を使わないので、手順が変わる（P4））。#29 は別の image でもよい（手順書の行） |
| 31 | 本物の image を hub から起動して使う（SIGINT の後に残らない、終了コード 0） | (B) | S1（E2E が起動と `tools/list` を兼ねる。手順書は SIGINT と終了コードまで見るので、E2E の `stop` での代わりは部分の確かめ。SIGINT の行は、端末の前景の hub で行う場合だけ見られる） |
| 32、33 | docker の port の窓（`golang:1.26.11`） | (B) | S2（Linux の列は J8） |
| 34、35 | sandbox の自己試験、ソケットの見え方 | (C) | S3 |
| 36 | amd64 の offset | (C) | S3（Intel の Mac があれば） |
| 37、42〜44 | 別のユーザー | (C) | S3 |
| 38 | 本物の gms を exec で | (B) | S2（J6） |
| 39 | A5 の bind mount | 落とす（A5 は採っていない。手順書の行のとおり「採ると決めた場合だけ」） | - |
| 40、41 | 前景の hub の端末 | 済み（2026-12-06） | - |
| 45、46、49 | host、打ち切り、Command Line Tools のない Mac | (C) | S3 |
| 47 | 本物の `git` での key（`--root` なし） | (C)（`[secrets]` のない定義なら、端末からも行える。本物の `git` を使う） | S3 |
| 48 | 大文字小文字だけが違う `--root` | (C)（`[secrets]` のない定義なら、端末からも行える。`git` は使わない） | S3 |
| 50 | 運転中の承認 | (B)（いまの手順は host と本物の `op`。端末の relay に替えるのは手順の変更で、P4 で直す） | S1 |
| 51 | 起動し直しの上限 | (C)（日々の利用。S1 の #50 の `respawns` は材料の1つ） | S3（終わりの数日） |
| 52 | idle の接続の 502 | (B)（いまの手順は host と本物の `op`。端末の relay に替えるのは手順の変更で、P4 で直す） | S1 |
| 53〜56 | M3 の手での確かめ（偽 upstream。本物の `op`、Docker、MCP host を使わない。手順書の「いつ行うか」のとおり、いま行える。実測の欄はまだ空【読んだ】） | (C)（ユーザーが行う。M4 の項目ではないが、K10 の材料） | S1 の前（S1 の前提。K10 の直しはその結果で P4。3つの回には数えない） |
| 57、58 | 本物の Docker の kill -9、`stop` の時間 | (B)（いまの手順はダミーの token で、本物の `op` を使わない。J1 の 1b は (R) なので、本物の PAT に替わる。E2E のスクリプトには入れない） | S1（E2E の後。使い捨ての git の repo で、手順書 §6 のまま。§11.1 の 6） |
| 59 | GUI の host の PATH | (C)（いまの手順は `op://` のない定義。J1 の 1b は (R) なので本物の参照に替わる。S3 でユーザーが (W) を選べば、token を送らない定義で、認証の要らない ready まで（部分の確かめ）） | S3 |
| 60 | `hub.log` の量 | (C) | S3（終わりの数日） |

## 1. 範囲と分類

### 1.1 M4 で入れるもの、入れないもの

- **入れる（コード）:** `init github` と、そのプリセットの雛形（§2）。E2E のハーネスと、それを走らせるスクリプト（§3）。M3 の後の候補の小さな直し（§0.7 の K3、K7、K9。K6、K10 は P4）。立ち会いの回の結果しだいの直し（§5.3、§4.4。P6）。
- **入れる（文書）:** 立ち会いの回の手順（`docs/manual-test.md`）。README の M4 の結果（§14）。
- **入れない:** `doctor` の起動試験（J10 = T3 の決定。§6.2 は後で決めるときの材料として残す。§16.4）。host の設定の自動生成（README §9 の v2。J11）。`docker_args`（D24）。github-mcp-server のバイナリ（D13）。`hub.log` の回転と `idle_timeout` の既定の変更（データを集めてから。§6）。CI の macOS のランナー（N10。M5）。
- **package の境界:** 新しい package は2つ。`internal/preset`（プリセットの雛形を `embed` で持つだけ。ほかの package に依らない）と、`internal/e2e`（テストだけの package。§3.2）。`init` の本体は `internal/ops`（運用コマンドと同じ `Options` と終了コード）。

### 1.2 実行の分類

| 分類 | 何に触るか | だれが | 確認 |
|---|---|---|---|
| (A) | `dev` コンテナ（Go、golangci-lint）、`scripts/test-darwin.sh`（偽 upstream、op のモック、偽の `docker`、偽の `git`） | ワーカー | 要らない |
| (B) | 本物の `op`（`op --version` と `scripts/dev-doctor.sh --e2e` を含む。D18）、E2E リポジトリへの write、`dev` 以外のコンテナ（`golang:1.26.11` の小さな server と、github-mcp-server の image） | ユーザーが端末で実行する（J2 = L2） | ユーザーが実行すること自体が確認（J2） |
| (C) | MCP host、slapex の置き換え、別の macOS ユーザー、GUI から起動した host、日々の利用で集めるデータ | ユーザーだけ | - |

- 分類は「その手順が何に触るか」で付ける。文書のどの節にあるかでは決めない。たとえば #47、#48 は、`[secrets]` のない定義で端末から行えば、本物の `op`、Docker、host のどれにも触らない（本物の `git` は使う。Mac の端末で行うので、(A) のテストの決まり（偽の `git`）には当たらない）。
- `golang:1.26.11` は合意済みの image だが、ワーカーの決まり（`dev` 以外のコンテナを動かさない）があるので、(B) に入れた。#17〜#28、#32、#33 は token を使わない。それでも、`dev` 以外のコンテナであることに変わりはない（J1 の 1c）。

## 2. `init github` と `github.toml.example`

### 2.1 何をするか

```
mcp-repo-relay init <preset>
```

- cwd の repo root（`doctor` と同じ `ops.FindRoot`。`--root` は付けない。README §8 の `doctor` と同じ）の `.config/mcp-repo-relay/<preset>.toml.example` を書く。いまのプリセットは `github` だけ。
- **書くのは `.toml.example` だけ。** `<preset>.toml`（参照を書く本物の定義）、`.gitignore`、host の設定は書かない（README §8 の「`.gitignore` への追記を案内する」のとおり。host の設定は J11）。
- 書いた後に、次の手順を stdout に出す: `.toml.example` を `<preset>.toml` に写して参照を書き換えること、`<preset>.toml` を `.gitignore` に足すこと、host の設定は README §5.1 を見ること。
- **`.gitignore` の知らせは、`git` を呼ばない固定の案内にする（第一の案）。** 「`.config/mcp-repo-relay/<preset>.toml` を `.gitignore` に足す（すでに無視されているかは `git check-ignore -v <path>` で確かめられる）」の固定の文を出す。README §8 の「`.gitignore` への追記を案内する」は、この形で満たす（README §8 の `init` の行は「案内する」で、確かめるとは書いていない【読んだ】）。`init` は repo root を見つけるための `git rev-parse` のほかに `git` を呼ばず、偽の `git`（`fakegit` は `rev-parse --show-toplevel` のほかは、必ず終了コード 64 で終わる【読んだ: `internal/testutil/fakegit/fakegit.go`】）を広げずに済む。
  - 採らなかった案（P1 の作者が、README を読んで固定の案内では足りないと考えた場合だけ）: `git check-ignore -q` を、実際の `.toml` のパス（`.toml.example` でなく）で呼び、「無視されている」（終了コード 0）、「無視されていない」（1）、「照会に失敗した」（128 など、それ以外）を分けて1行で出す。照会の失敗は `init` の失敗にしない（書いたものは正しい）。この案を採るなら、fakegit に `check-ignore` の応答を足す変更を P1 に入れる。
- **終わりの条件（運用コマンドの決まり。0、1、2。`internal/ops/ops.go` の `ExitOK`、`ExitError`、`ExitIncomplete`。M3 の §7.6）:**
  - 0: 書いた。または、同じ中身の通常のファイルがすでにある（「already present」の1行。同時に2つの `init` が同じものを書いた場合も、後の方はこれになる）。
  - 1: 何も変えていない誤り。知らないプリセット（知っているプリセットの名前の一覧を添える）、repo root がない、置き場所のフォルダが symlink か、フォルダでない、最終の名前に、違う中身のファイルか、通常のファイルでないもの（symlink を含む）がある。最終の名前の検査は、書く前と、置くとき（下の link が「すでにある」で失敗したとき）の2回で、どちらも、こちらが作った一時のファイルは消してから終わる。
  - 2: 書き始めた後の失敗（一時のファイルの書き込み、`Sync`、`Close`、置くときの「すでにある」以外の失敗）。一時のファイルは消す。消せなければ、そのパスを stderr に出す。作ったフォルダ（`.config` など）は残る（空でも消さない。ほかの道具が同時に使いうるため）と、その旨を出す。
  - 置いた後の失敗（一時の名前を消せない（§2.2 の 5）、書いた後の案内を stdout に書けない）も、ほかの運用コマンドと同じく 2（最終の名前のファイルは書けている、と stderr に出す）。
- **上書きしない。** 違う中身のものがあれば、終了コード 1 で、「消してからもう一度」と案内する（`--force` は足さない。§13 の細部）。
- **予約名を作らない。** `init` が作るのは `<preset>.toml.example` で、`<preset>.toml` は利用者が作る。それでも、プリセットの名前は server 名の形で、予約名（D65）でないものに限る（`docs/design/m2-relay.md` の予約名の節の申し送り）。`preset.Names()` の全部が `state.ValidName` を通り、`state.Reserved` に入らないことをテストで確かめる（§2.4）。

### 2.2 宣言

```go
package preset

// Names returns the names of the presets, sorted.
func Names() []string

// Example returns the bytes of <name>.toml.example, and false when there is
// no preset of that name. The bytes are the embedded file, never modified.
func Example(name string) ([]byte, bool)
```

```go
package ops

// InitRequest is what init is asked: the name of a preset.
type InitRequest struct {
	Preset string
}

// Init writes <preset>.toml.example into .config/mcp-repo-relay/ of the repo
// of o.Dir. It never overwrites a file, writes nothing else, and starts
// nothing but git rev-parse --show-toplevel.
func Init(ctx context.Context, o Options, r InitRequest) (code int)
```

- `internal/cli` の `case "init":` が、これを呼ぶ形に変わる（いまは `"init" is not implemented yet`）。
- **書き方（途中で止まっても、部分のファイルを最終の名前に残さない。repo root の外には書かない）:** 守れるのは、この2つまで。書き込み先のフォルダ（`.config/mcp-repo-relay`）の中の名前（一時の名前と最終の名前）は、`Link` まで名前で参照し直すので、そのフォルダに書ける別のプロセスが同時に名前を差し替えることには負ける。**書き込み先のフォルダは、利用者だけが書けるものとして信頼する前提**で、それ以上は言わない。
  1. repo root を `os.OpenRoot` で開き、以後の操作は、すべてその `*os.Root` の上で、root からの相対のパスで行う（`os.Root` は、root の外に出る名前の解決を断る【読んだ: `go doc os.Root`。`dev` コンテナの Go 1.26.11】）。`Lstat` の後に親のフォルダが symlink に差し替えられても、root の外には書かない。
  2. **親を1段ずつ開いて固定する:** `.config` を `Root.Lstat` で確かめ（symlink とフォルダでないものは断る。なければ `Root.Mkdir`（0755）で作り、「すでにある」ならもう一度 `Lstat`。同時の `init` のため）、`Root.OpenRoot(".config")` で開き、開いたフォルダの `Stat` が `Lstat` と同じフォルダ（`os.SameFile`）であることを見る。同じことを、その開いた `.config` の上で `mcp-repo-relay` について行う。以後は、最後に開いたフォルダ（descriptor）の上でだけ書く（`os.Root` は root の中を指す symlink をたどる【読んだ: 同】ので、名前でなく、開いたフォルダで固定する）。
  3. その開いたフォルダに、一時の名前（`.<preset>.toml.example.tmp-<乱数>`）のファイルを `O_CREATE|O_EXCL|O_WRONLY`、0644 で作り（コミットするファイルなので、ふつうの mode）、中身を書き、`Sync` して `Close` する。**`Close` が失敗したら、置かずに** 一時の名前を消し、2。
  4. `Root.Link(一時の名前, 最終の名前)` で置く（hard link は、最終の名前がすでにあれば「すでにある」で失敗し、上書きしない。素の rename は、すでにあるファイルを黙って置き換えるので使わない）【読んだ: `go doc os.Root.Link`。上書きしないことは `link(2)` の決まりで、Go の文書には書かれていない。P1 で、すでにある通常のファイルと symlink に対して確かめる】。
  5. 一時の名前を消す（成功でも失敗でも）。**link が成功した後に、一時の名前を消せなかったときは 2**（最終の名前は正しく書けている、と、残った一時の名前のパスを stderr に出す）。
  - 「すでにある」で失敗したとき（と、書く前の検査で最終の名前があったとき）は、最終の名前を **symlink をたどらずに開き**（`O_NOFOLLOW`。開いた fd の上で通常のファイルであることを見る）、その fd から読んだ中身が同じなら 0、そうでなければ 1（§2.1）。symlink は、指す先の中身が同じでも 1。
  - `os.Root` と link のどちらかが、ある環境で使えないと分かったら（たとえば link を許さないファイルシステム）、`O_EXCL` で最終の名前に直接書く形に替える案を、P1 の作者が理由とともに出す（そのときは、途中で止まると部分のファイルが残ることを、案内に書く）。

### 2.3 `github.toml.example` の中身

- もとは README §5.2 の `github.toml` の例（digest、`args = ["http"]`、`port = 8082`、`ready_path`、`Authorization`、16 tool の `X-MCP-Tools`、注釈の `X-MCP-Readonly`）。`internal/config/testdata/valid/docker-github.toml` と同じ形。
- 参照は README §5.2 と同じ placeholder（`op://<VAULT>/<ITEM>/<FIELD>`）にする。この形は `secret.OpProvider.Check` を通る（`validOpRef` は `op://` の後の部分が3つか4つで、どれも空でないことと、制御文字がないことしか見ない。引用符や `\` は断らない【読んだ: `internal/secret/op.go` の `validOpRef`】）。写したまま書き換えずに使うと、本物の `op` に placeholder が渡る。そのときに承認のダイアログが先に出るかは分からない【推測】。S1 で測り、扱いは J11 の (b)。
- 注釈は英語（コードのコメントと同じ扱い）。slapex から移す注釈（§7.3）: 除外した tool の方針（`merge_pull_request`、ファイルの中身を branch に push する tool、`create_release`、`actions_run_trigger`、repository、branch protection、secrets、org の設定）。PAT の権限（README §14.4 の推奨。Checks は fine-grained PAT で選べないこと、Contents は No access から始めること、Actions: write を付けないこと）。read-only は `X-MCP-Readonly` のヘッダで行うこと（slapex の `GITHUB_READ_ONLY=1` は起動のときの上限で、ヘッダと混ぜると tool が黙って減る。README §11-1）。`X-MCP-Toolsets` を書かないこと。
- PAT の推奨の権限は、S1 の結果（J7）で変わりうる。変われば P7 で雛形と README を同時に直す。

### 2.4 テスト（(A)）

- `preset.Example("github")` を `config` で読むと、placeholder のまま通る（形の検査だけ。`op` は動かさない）。
- `X-MCP-Tools` の値が、README §5.2 の 16 tool と、並びまで同じ（README を `../../README.md` から読んで、code block の行と照らす。文書とずれたら落ちる）。`X-MCP-Toolsets` がない。
- `Init`: 新しく書く、同じ中身なら 0、違う中身なら 1 で何も変えない、最終の名前が symlink なら（指す先の中身が同じでも）1、置き場所のフォルダが symlink なら 1、知らないプリセットは 1 と一覧、repo root がないと 1。書いた後に一時の名前のファイルが残らない。link の直前に、同じ名前のファイル（同じ中身と違う中身）を置く口（テスト用の差し込み）で、0 と 1 になり、置いた側のファイルが変わらない。書き込みの失敗の口で 2 になり、最終の名前にファイルがない。案内の文は固定の文で、`git` は `rev-parse` のほかに呼ばれない（呼べば fakegit が 64 で終わるので、偽の `git` を変えずに、結果の違いとして見える）。`git` は偽の `git`（`fakegit`。CLAUDE.md の決まり）。
- `preset.Names()` のすべてが `state.ValidName` を通り、`state.Reserved` に入らない（§2.1）。
- 書いた `.toml.example` は relay から server として読まれない（`<name>.toml` だけを読む。`doctor` の「server 名でない `.toml`」にも当たらない拡張子）ことを、`doctor` のテストで1つ確かめる。

## 3. E2E

### 3.1 何を確かめるか

- 本番と同じ経路を通す: host の代わりのハーネス → relay（stdio）→ hub（`op` で token を読み、ヘッダに注入）→ github-mcp-server の image（Docker Desktop）→ GitHub API → E2E リポジトリ（`mcp-repo-relay-e2e`。README §14.4）。
- 確かめること: 16 tool のすべてのメソッドの通り方（§3.5）、allowlist の外（§3.6）、並列の relay と1つの hub（§3.4）、2つ目以降の relay で承認が出ないこと、PAT の権限（§3.8）、Docker Desktop から GitHub API に届くこと（R7。E2E が通ること自体が答え）。
- exec 方式（R6）は、M1〜M3 の自動テスト（偽 upstream）で確かめてある。E2E では扱わない。本物の github-mcp-server の exec は #38（§4.3）。

### 3.2 門（J3 の決定 G2 の形）

- **E2E のテストは `internal/e2e` の、`//go:build e2e` を付けたファイルだけに置く。** 通常の `go test ./...`、`scripts/dev.sh check`、CI、`scripts/test-darwin.sh` は、tag を付けないので、E2E をコンパイルしない【実測: §17。tag だけのテストのファイルは、`go test`、`go vet`、`go list` のどれでも、誤りなしに見えなくなる】。`scripts/test-darwin.sh` は `--` より前に `--race` とパッケージしか受けないので、tag を渡す道もない【読んだ: CLAUDE.md の「ビルドとテスト」、`scripts/test-darwin.sh`】。
- **tag を付けて作ったテスト用バイナリも、環境変数 `MCP_RELAY_E2E=1` がなければ、何もせずに skip する**（README §12 と §14.4 の「環境変数で明示的に有効にしたときだけ動く」）。加えて、§3.3 の参照のファイルのパスと、relay のバイナリのパスがなければ、何も起動せずに失敗する。
- **走らせる入口は、専用のスクリプト `scripts/manual/e2e/run.sh` と決める**（`scripts/manual/` はユーザーが手で行う確認のスクリプトの置き場。CLAUDE.md のレイアウト）。これは**決まりであって、強制ではない**: tag を付けて作ったテスト用バイナリに、要る環境変数を直接与えれば、スクリプトを通らずに同じ入口に届く。保証できるのは「通常の走り（tag のない `go test`、`check`、CI、`test-darwin`）は E2E に届かない」ことまでで、手で tag と環境変数をそろえる人を止める仕組みはない（そのときも、§3.2 の解決先の確かめと、§3.4 の 1 の確かめは、ハーネスの中で走る）。スクリプトは、`dev` コンテナで `go vet -tags e2e` と `golangci-lint run --build-tags e2e` を `./internal/e2e/...` に掛け（E2E は darwin でしか走らないので、`GOOS=darwin` でも掛ける。D61 と同じ向き）、`go test -c -tags e2e` で darwin のテスト用バイナリを作り（`scripts/test-darwin.sh` と同じやり方）、`scripts/build-darwin.sh` で relay を作り、環境変数を**その子のプロセスにだけ**付けて実行する。利用者のシェルに `export` させない。
- **(A) の走りが E2E に届かないことの確かめ:** `internal/e2e` に、tag のない `gate_test.go` を置く。リポジトリの `.go` のファイルを読み（`go/build/constraint` で行を解く。`go` コマンドは呼ばない）、(1) `e2e` の tag を持つファイルが `internal/e2e` の中だけにあること、(2) `internal/e2e` の中で、名前が `*_e2e_test.go` のファイルがすべて `//go:build e2e` を持つこと、(3) `internal/e2e` の中の tag のないファイルが、`os/exec` を import しないこと、を確かめる。これは通常の `go test`、`check`、CI、`test-darwin` で毎回走る。この検査が示すのは、ファイルの名前と tag と、直接の import までで、tag のないファイルから、ほかの package を経た間接の呼び出し（たとえば、プロセスを起動する package の関数）までは示さない。tag のないファイルが呼んでよいのは、§9 の、プロセスを起動しない関数だけ、と決まりにして、レビューで見る。
- **印（環境変数）が残ったまま、の場合:** 利用者のシェルに `MCP_RELAY_E2E=1` が残っていても、通常の走りは E2E をコンパイルしないので、何も起きない。`dev` コンテナで誰かが `go test -tags e2e` を打っても、コンテナには `op` がないので、ハーネスは何も起動する前に「`op` が PATH にない」で失敗する（§3.4 の最初の確かめ）。
- **`op` と `docker` の解決先は、ユーザーが絶対パスで確かめる。** `opmock.Resolve` と `fakedocker.Resolve` が返すのは、PATH の中で最初の、実行できる `op`（`docker`）のファイルだけで、それが本物か、別のモックか、wrapper かは分からない【読んだ: `internal/testutil/opmock/opmock.go` と `internal/testutil/fakedocker/fakedocker.go` の `Resolve`】。それで、ハーネスが言えることは「このリポジトリのモック（偽物）ではない」までにとどめ、「本物であることを確かめた」とは書かない。形:
  1. ハーネスは、relay と hub に渡す環境（§3.4 の 2）から、relay と同じ手順で PATH を整え（`procenv.CompletePath` の後に `procenv.CleanPath`。`internal/cli` の relay の入口と同じ補うフォルダ。その一覧は `internal/cli` の非公開の `completeDirs` なので、ハーネスが同じ一覧を使う形（公開の関数にするか、`procenv` に移すか）は P2a の作者が決める。違う一覧では、この確かめの意味がない）、`procenv.LookPath` で `op` と `docker` を解決し、その絶対パスを出す。**ここでは何も実行しない**（`op --version` も `docker version` も呼ばない）。
  2. スクリプトがそのパスを見せ、ユーザーが `y` で確かめる（「これが、この回で承認する 1Password CLI と Docker の CLI か」）。**見せる、`y` を待つ、そのパスを使う、は1つの起動の中で行う。** 別の起動（たとえば前に打った `--resolve-only`）の結果は引き継がない（`--resolve-only` は、見せて終わるだけの下見で、その後の本番の起動は、もう一度見せて `y` を待つ）。確かめたパスは、同じ起動の中で、スクリプトが子のプロセスの環境変数（§13 の名前の表）でハーネスに渡す。
  3. ハーネスは、本番の段の前に、もう一度 1 と同じ手順で解決し、確かめたパスと同じファイル（`os.SameFile`。symlink の先でも同じ実体）でなければ、何も起動せずに止まる。あわせて、解決先が op のモックと偽の `docker`（このリポジトリの `internal/testutil` のもの）の置き場所でないことも見る（D20 の向きを逆にした、補助の確かめ）。**保証は「ユーザーがこの起動で承認したパスの実行ファイルを使う」まで**で、そのファイルの中身や、Docker の CLI がどの daemon（context）に話すかまでは保証しない（Docker の context は §3.7 の #50 で照らす）。
- `scripts/dev-doctor.sh --e2e` は、自分の PATH の `op --version` を実行する（D18）。これも上の確かめの**後**に、同じ PATH で実行する（§11.1。確かめた `op` と、`--version` を実行する `op` を揃える）。

### 3.3 本物の `op` と `op://` の参照（J5 の決定 R3 の形）

- **参照は、リポジトリの外の、利用者が決めたファイルに1行で置く。** スクリプトは、そのパスを引数（`--op-ref-file <path>`）で受け、テスト用バイナリには環境変数 `MCP_RELAY_E2E_OP_REF_FILE` でパスだけを渡す。参照の文字列そのものは、コマンドライン引数にも環境変数にも置かない。
- ハーネスは、参照のファイルを次の順で確かめる。どれかが通らなければ、何も起動せずに止まる。
  1. **渡された名前のまま**、`O_RDONLY|O_NONBLOCK|O_NOFOLLOW` で開く（名前の最後が symlink なら、ここで断られる。先をたどって確かめ直すことはしない）。**開いた fd の上で** `Stat` し、通常のファイル（フォルダ、FIFO でない）で、持ち主が自分で、group と other の bit が全部 0（0600 か 0400）であることを見る。`internal/state` の `OpenPrivate` と同じ形【読んだ: `internal/state/private.go` の `OpenPrivate`】。以後は、この fd からだけ読む。
  2. 置き場所: 渡されたパスを絶対のパスにして、`filepath.EvalSymlinks` で解いた後も、**このスクリプトを実行している作業ツリーの中でない**ことを見る（`run.sh` が自分の置き場所から求めた作業ツリーの根。`git` は呼ばない）。確かめるのはここまで。ほかの worktree や、別の clone の中に置かないことは、**ユーザーへの決まり**として手順書に書き、ハーネスは検査しない（`git` を呼ばずに、ほかの worktree の場所は分からない）。
  3. 中身が、終わりの改行を除いて1行で、`secret.OpProvider.Check` を通る。
- 参照の文字列は、どの出力にも出さない（誤りの文も「the reference file is not usable: <固定の語>」だけ。固定の語は、上の段の名前）。
- ハーネスは、一時のフォルダ（0700。`os.MkdirTemp` で、利用者の `TMPDIR` の下。このスクリプトの作業ツリーの外であることを、2 と同じ方法で確かめる）に repo root の代わりのフォルダを作り、`.config/mcp-repo-relay/github.toml`（0600）を書く。**placeholder の文字列を置き換えない。** `validOpRef` は引用符と `\` を断らない（§2.3）ので、文字列の置き換えでは、正しい参照でも TOML の文字列を壊しうる。代わりに、`preset.Example("github")` を `config.Parse` で読み、`[secrets]` の参照の値だけを、TOML の基本の文字列として符号化した値（引用符と `\` と制御文字をエスケープした形）に替えて書く。書いた後に、そのファイルを `config.Parse` で読み直し、得た参照が、ファイルから読んだ元の値と、メモリの中で1字も違わないことを確かめる（違えば止まる。比べた値は出さない）。ほかの行は雛形のまま。E2E が通ることは、雛形がそのまま使えることの確かめにもなる。【推測: 置き換えの細部（行を書き換えるか、決まった形で組み立て直すか）は P2a の作者が決める。条件は、元の値と読み直した値の一致】
- **異常な終わりの後に残るもの:** 一時のフォルダには、参照の入った `github.toml` と、一時の state home（`hub.log` を含む）が入る。ふつうの終わりでは、後片づけ（§3.9）の最後に消す。SIGKILL、2回目の Ctrl-C、後片づけの確かめが通らないとき（§3.9）は、消さずに残る（0700 なので、ほかのユーザーには読めない）。スクリプトは、始めに一時のフォルダのパスを出し、終わりに「消した」か「残した。消し方は `rm -rf <パス>`。hub とコンテナが止まっていることを確かめてから」を出す。次の回の始めにも、前の回の一時のフォルダ（スクリプトが決めた接頭辞の名前）が残っていれば、その一覧を出す（消すのはユーザー。中に動いている hub の socket があるかもしれないため）。
- **テストのプロセスは token を持たない。** token を読むのは hub だけ（D6、D19）。ハーネスが受け取るのは JSON-RPC の答えだけ。
- 承認は、最初の hub の起動で1回（S1 では、ユーザーがダイアログを承認する）。スクリプトは、起動の前に「approve the 1Password prompt now」の1行を出す。

### 3.4 ハーネスの形

1. **前の確かめ（hub も relay もコンテナも起動しない）:** `op` と `docker` の解決先（§3.2。ここでは何も実行しない）。repo の外の参照のファイル（§3.3）。前の回の lock（利用者の `TMPDIR` の下の固定の名前のファイルを flock。同時に2つの E2E を走らせない。§3.9）。image が手元にあること（`docker image inspect`。pull しない）。**`docker image inspect` は、確かめたパスの `docker` を実行する**ので、ユーザーが §3.2 の 2 でパスを確かめた**後**に行う。
2. **環境:** ハーネスが relay に渡す環境は、必要なものだけ: `PATH`（ユーザーが確かめた `op` と `docker` のフォルダと、`/usr/bin:/bin:/usr/sbin:/sbin`。relay と hub はこれを補って整える。§3.2 の解決は、補った後の PATH で行う）、`HOME`（`op` と Docker の CLI の設定のため）、`TMPDIR` と `XDG_STATE_HOME`（どちらも一時のフォルダ。利用者のふだんの hub と state home を分ける）。`os.Environ()` をそのまま渡さない（CLAUDE.md）。Docker の CLI の設定（`DOCKER_CONTEXT`、`DOCKER_HOST`、`DOCKER_CONFIG`）は渡さない（ユーザーの `HOME` の設定の context を使う。それが対話のシェルの context と同じことは、§3.7 の #50 で照らす）。
   - **socket の長さ:** 一時の `TMPDIR` の下の fallback の socket のパス（`<TMPDIR>/mcp-repo-relay-<uid>/<名前>`）は、macOS の上限（103 バイト）を超えうる【読んだ: `internal/state/socket.go` の `ChooseFallbackSocket`。超えると relay が誤りで止まる】。ハーネスは、起動の前に、relay が使うことになる socket のパスの長さを同じ式で求め、上限に収まる短い置き場所を一時のフォルダに選ぶ（置き場所の形は P2a が決める。条件は、収まらなければ何も起動せずに止まること）。
3. **relay の起動:** `bin/mcp-repo-relay github --root <一時の repo root>` を3本（RA、RB、RC）。`--root` を使うので、relay は `git` を呼ばない。RA が `initialize` を送り、hub の起動と承認を待つ。RA が ready になった後、RB と RC を同時に起動し、`initialize` を送る。
4. **1つの hub の確かめ:** 一時の state home の中の、その key の state dir の `meta.json`（`hub_pid` と `started`）を、RA が ready になった後と、RB、RC の `initialize` の後と、§3.5 の呼び出しの終わりに読み、どれも同じであることを見る。あわせて、同じ state dir の socket の health の `pid` が `hub_pid` と同じであることを見る（`ps` の行には hub の pid の欄がない。`ps` の列は D98。`ps` は git も `--root` も要らずに state home の全部を見るので、同じ環境で実行して「key の行が1つ」を補助に記録してよい）。一時の state home の中の state dir が1つだけであることも見る。承認の回数は、ハーネスからは見えない。最後に、スクリプトがユーザーに「承認のダイアログを何回見たか」を尋ね、記録する（期待は 1）。
5. **呼び出し:** §3.5 の順。write の順は RA で直列に行い、read だけの呼び出しを RB と RC から同時に送る（並列の relay と、1つの hub の多重を同時に見る）。
6. **作ったものの回収:** §3.9 の前半（22、23 と、1つずつの読み直し）。追加の段より前に済ませる。
7. **追加の段:** 有効にしたものだけ（§3.7）。read だけを送る。hub とコンテナが動いている間に測るものは、すべてここで行う。
8. **hub と一時のフォルダの後片づけ:** §3.9 の後半。hub を止め、一時のフォルダを消すのは、この段の最後だけ。

- **書き込み先は1つに固定する。** E2E が触る `owner/repo` は、ハーネスの定数（README §14.4 と CLAUDE.md の「リポジトリ」の節が名指す E2E リポジトリ）だけ。write、検索、読み直し、再試行、掃き出しの全部の呼び出しが、この定数から引数を作る。引数、環境変数、参照のファイル、tool の答え（検索の結果を含む）から `owner/repo` を取らない。広すぎる PAT を誤って選んでも、E2E が触る相手は広がらない。tool の答えに出る番号は、次の write に渡す前に、`issue_read` か `pull_request_read` の `get` で読み直し、印（§3.5）と、リポジトリ（答えの中の、リポジトリを示す欄が定数と同じ）を確かめる。どの欄で見るか（URL の欄か、リポジトリの欄か）は【推測】で、P2a の作者が v2.3.0 の答えの形を読んで決め、S1 の1回目で確かめる（§16.3）。**リポジトリを（PR なら head と base のリポジトリも）確かめられない番号には、write をしない。** 止まって、番号を出して、ユーザーに返す（印だけでは、書いてよい証拠にしない）。
- **lock の限り:** 利用者の `TMPDIR` の lock は、同じ `TMPDIR` を使う実行どうしにしか効かない（別のユーザー、別の Mac、別の `TMPDIR` の実行は見えない）。正しさは lock には頼らない。共通の接頭辞を持つことも、閉じてよい証拠にしない。閉じてよいのは、**この作業ツリーの記録（§3.10）に保存された印と完全に同じ印**を持ち、その記録の run が終わっているものだけ（§3.9）。

### 3.5 呼ぶ順

- **呼ぶ順は 1 → 1a → 0 → 2 以降。** 表の 1（`tools/list`）と 1a（allowlist の外の試し。§3.6）は、0（掃き出し。close を伴う）より前に行う。照らしで止まるときは、掃き出しの close も含めて、write を1つもしない。`tools/list` の答えの `inputSchema` から、各 tool の `method`（ある tool だけ）の列挙を読み、下の表で呼ぶつもりのメソッドがすべてあることを確かめる。なければ、write を1つもせずに失敗する（v2.3.0 のメソッドの名前は、調査メモ §5 の表から取った【読んだ】。`pull_request_review_write` のメソッドの名前（`create`、`submit_pending`、`delete_pending`）は、調査メモに一覧がなく【推測】）。照らしは逆向きも記録する: schema にあって、表が呼ばないメソッドと、引数の列挙の値の**数だけ**を `run.txt` に書く（名前は upstream が決める文字列なので、記録に入れない。§3.10。名前は、ハーネスがユーザーの端末にだけ出す。失敗にはしない。§13 の「呼ばないメソッド」と、J7 の範囲の材料）。
- **各回の印（run の印）:** タイトルの先頭に、決まった接頭辞 `[mcp-repo-relay-e2e run <UTC の時刻>-<乱数>]` を置き、本文にも同じ印を入れ、`e2e` ラベルを付ける（README §14.4）。後片づけと次の回の掃き出しは、**記録に保存した印と、タイトルの先頭の印が完全に同じこと**で自分の作ったものを見分ける（ラベルだけでも、共通の接頭辞だけでも見分けない。ラベルは、別の利用者や手で作ったものにも付きうる。接頭辞は、別の Mac や別の作業ツリーの実行も同じ）。
  - **印は、作る前に記録する。** ハーネスは、6（issue の作成）と 11（PR の作成）の**前**に、その回の印を記録のファイル（一時のフォルダの外の、§3.10 の記録の置き場所。作った番号も、作った直後に足す）に書く。**印を保存できたときだけ、作る**（保存に失敗したら、作らずに止まる）。作成の答えを失って番号が分からないときは、保存した印で探して（`repo:` で絞った検索。閉じたものも含める）、ちょうど1件のときだけ、その番号を記録に足す（0 件か2件以上なら、印を記録に残して止まる）。回収の判定は §3.9。
  - **印は、更新の後も保つ。** 9（issue の本文の更新）はタイトルを変えない。14（PR のタイトルと本文の更新）は、新しいタイトルの先頭にも同じ接頭辞を置き、本文にも印を残す。
- **検索もリポジトリで絞る。** 2 と 10 の `search_issues` と `search_pull_requests` は、検索の文字列に、§3.4 の定数から作った `repo:<owner>/<repo>` を必ず入れる（広すぎる PAT のとき、絞らない検索は、ほかのリポジトリの中身をハーネスに引き込む）。検索の結果の番号は、そのまま write に渡さない（§3.4 の読み直し）。
- **依存の組（§3.8）:** read の組（2）、actions の組（3〜5）、issue の組（6〜10、23）、PR の組（11〜15、22）、review の組（16〜21。PR の組に依る）。組は、自分の前提を自分で作る（たとえば review の組だけを2回目に走らせるときは、PR の組の作成とラベルも、その組の前提として走らせ直す）。
- 組の中の行の依存（前の行が ok でなければ、後ろの行は「未実施（依存で飛ばした）」）:
  - review の組: 16 → 17 → 18 → 19 → 20（20 の `add_reply_to_pull_request_comment` は、17 で作り、18 で submit し、19 で得た id のコメントが要る）。21 は、16〜20 に依らず、PR だけに依る（自分で pending を作って消す）。
  - actions の組: 3 で、終わった run の id と、その job の id を選ぶ。選べなければ（run がない、終わった run がない）、4 と 5 は依存で飛ばす。run は E2E リポジトリの `e2e-ci.yml` の、すでにある終わった run を使う。1つもないときは、PR の組の 11 の後に、actions の組を1回だけやり直す（11 の PR で走る run を、§16.2 の上限まで待つ）。それでもなければ、未実施で記録する。
  - issue の組: 6 → 7〜10。PR の組: 11 → 12 → 13〜15。
  - `search_issues` の GraphQL の経路は、結果が1件以上のときだけ通る（調査メモ §5）。

| 順 | relay | tool | メソッド / 条件 | 通るべき API（調査メモ §5） | 備考 |
|---|---|---|---|---|---|
| 0 | RA | `list_issues`、`list_pull_requests`、`issue_read`、`pull_request_read` | 開いている `e2e` ラベルの issue と、開いた PR（head `e2e-fixture`、base `main`）を一覧にし、1件ずつ `get` で読み直す | GraphQL、REST | 前の回の残りの掃き出し（§3.9）。閉じるのは、記録に保存した、終わった run の印と完全に同じ印を持つものだけ。ほかのものがあれば、write を1つもせずに止まる。`list_issues` などの 403 は、回収の失敗として扱い、権限の表にも「掃き出しで呼んだ」と目的を添えて残す（§3.8） |
| 1 | RA | （`tools/list`） | - | - | 16 tool ちょうど。§3.6 |
| 1a | RA | `pull_request_read`、（`tools/call` の `merge_pull_request`） | 存在しない PR の番号で `get`（404 を見る）の後、同じ番号で merge を呼ぶ | REST（`get` だけ） | allowlist の外の試し（§3.6）。合格は JSON-RPC の `-32602` だけ |
| 2 | RB、RC | `list_pull_requests`、`search_pull_requests`、`search_issues`（0 件になる印と `repo:` の絞りで） | - | REST | 並列 |
| 3 | RB、RC | `actions_list` | `list_workflows`、`list_workflow_runs`、`list_workflow_jobs`、`list_workflow_run_artifacts` | REST | 終わった run を1つ選ぶ |
| 4 | RB、RC | `actions_get` | `get_workflow`、`get_workflow_run`、`get_workflow_job`、`get_workflow_run_usage`、`get_workflow_run_logs_url`、`download_workflow_run_artifact` | REST（log と artifact は 302 を期待） | artifact はない見込み【推測。E2E リポジトリの workflow は echo するだけ（README §14.4）だが、実行のときに artifact がないことは確かめていない】で、そのときは 404 を期待（記録） |
| 5 | RB | `get_job_logs` | `job_id`、`run_id` + `failed_only` | REST | 失敗した job はない見込み【推測。同上】で、そのときは `failed_only` は「なし」の答えを期待（記録） |
| 6 | RA | `issue_write` | `create`（親なし。ラベル `e2e`。タイトルの先頭に run の印） | REST | 作る前に印を記録する。作った後、ラベルが実際に付いたかを `get` で確かめる（付いていなければ、すぐに 23 で閉じ、issue の組の残りを依存で飛ばす。ラベルの付け直しは §3.9） |
| 7 | RA | `issue_read` | `get`、`get_comments`、`get_sub_issues`、`get_labels`、`get_parent` | REST と GraphQL | `get_parent` は「親なし」の答えを期待。その答えの形（空、誤り、`null`）は【推測】で、記録して分類する |
| 8 | RA | `add_issue_comment` | コメントの追加 | REST | |
| 9 | RA | `issue_write` | `update`（本文） | REST | |
| 10 | RC | `search_issues` | 6 の印と `repo:` の絞りで（1 件以上） | REST の後に GraphQL | |
| 11 | RA | `create_pull_request` | `e2e-fixture` → `main`。タイトルの先頭に run の印 | REST | 同じ head と base の開いた PR は1つしか作れない見込み【推測】。0 の掃き出しが前提。作る前に印を記録する |
| 12 | RA | `issue_write` | `update`（11 の PR の番号に `e2e` ラベル） | REST | `create_pull_request` にラベルの引数がない見込み【推測】。PR の番号に `issue_write` でラベルを付けられることも【推測】（GitHub の API では PR は issue の一種だが、v2.3.0 の tool が PR の番号を受けるかは確かめていない）。失敗したら、すぐに 22 で PR を閉じ、PR の組と review の組の残りを「依存で飛ばした」にする（§3.8） |
| 13 | RB、RC | `pull_request_read` | `get`、`get_diff`、`get_status`、`get_files`、`get_commits`、`get_reviews`、`get_comments`、`get_check_runs` | REST | `get_check_runs` は Checks の権限で 403 になりうる（§3.8） |
| 14 | RA | `update_pull_request` | タイトルと本文 | REST | 新しいタイトルの先頭にも run の印を置く |
| 15 | RA | `update_pull_request` | `draft` の切り替え（draft にして、戻す） | GraphQL | |
| 16 | RA | `pull_request_review_write` | `create`（pending） | GraphQL | 自分の PR への review は COMMENT だけ通る見込み【推測】 |
| 17 | RA | `add_comment_to_pending_review` | `fixture.txt` の1行目 | GraphQL | review のコメントを作る |
| 18 | RA | `pull_request_review_write` | `submit_pending`（COMMENT） | GraphQL | 17 のコメントを出す |
| 19 | RB | `pull_request_read` | `get_review_comments` | GraphQL | 17 で作り 18 で出したコメントの id を得る |
| 20 | RA | `add_reply_to_pull_request_comment` | 19 のコメントに返信 | REST | |
| 21 | RA | `pull_request_review_write` | `create`（pending）の後に `delete_pending` | GraphQL | |
| 22 | RA | `update_pull_request` | `state` を closed | REST | 後片づけ（§3.9）も同じ呼び出し |
| 23 | RA | `issue_write` | `update` で `state` を closed（`state_reason` は completed） | REST の後に GraphQL | 同上。`state_reason` の値の名前（`completed`）が v2.3.0 の schema にあるかは【推測】で、`tools/list` の照らし（上）で確かめる |

- 表の「通るべき API」は、調査メモからの**見込み**で、観測ではない。ハーネスは API を直接見ない（見えるのは tool の答えだけ）。tool が成功したことと、誤りの文の HTTP の3桁からは、中で GraphQL が呼ばれて成功したか、302 をたどったかは見えない。答えは「ok」「tool の誤り（`isError`）」「JSON-RPC の誤り（code）」に分け、tool の誤りの文から HTTP の状態の3桁だけを取り出して記録する（§3.10）。記録の分類は §3.8。
- `issue_write` の `create` に親を付ける経路（GraphQL）と、`add_issue_comment` の `reaction` は、E2E では呼ばない（issue を2つ作ることになり、後片づけが増える。通り方は、ほかの GraphQL と REST の経路で足りる、と考えた。§13）。

### 3.6 allowlist の外

- `tools/list` の名前の集合が、README §5.2 の 16 tool とちょうど同じ。`merge_pull_request` がない。これが allowlist の外の確かめの本体（一覧に出ない）。
- **呼び出しの試しは、何も変えようのない引数で行う。** 断る仕組みが壊れていたときに、本当に merge されてはいけない（merge は戻せない。後で `merged` を見ても遅い）。
  - 対象: `merge_pull_request` だけ。引数は、§3.4 の定数のリポジトリと、**存在しない PR の番号**。番号は、ハーネスが大きな値（たとえば 900000 台の乱数）を選び、先に `pull_request_read` の `get` で 404 になることを確かめてから使う（404 でなければ、merge を呼ばずに、この試しを「未実施」にして記録する）。この run が PR を作る前（表の 1a。0 の掃き出しと 11 の作成より前。前の回の残りの PR は、まだ掃き出していないので開いていることがあるが、番号が違うので触れない）に行う。
  - **1a が期待どおりに断られたとき（下の合格）だけ、0 より後ろへ進む。** 未実施（`get` が 404 でなかった）と不合格は、どちらも write を1つもせずに止まる（allowlist の外の断りを確かめずに、write に進まない）。
  - 合格は、JSON-RPC の誤りの code `-32602` で、`unknown tool` の文が付くこと【読んだ: 調査メモ §3.3 の記録（v2.3.0 の実測。`-32602 unknown tool "merge_pull_request"`）】。tool の誤り（`isError`。tool が存在して、引数を見た答え）や、ほかの code は**不合格で、その場で止まる**（write を1つもしない。この時点では、まだ何も作っていない。断る仕組みが働いていないので、続けると何が通るか分からない）。
  - **2つ目の試しは行わない。** 除外した tool のうち、成功すると何かを作るもの（ファイルを branch に push する tool など）は、存在しない branch を渡しても、作る tool にとってはまさに作る対象になりうるので、試さない。既にあるものにだけ働く、安全な2つ目の候補は、v2.3.0 の tool の名前を確かめていないので選べない【推測】。そこで2つ目は行わず、`tools/list` の名前の集合がちょうど 16 tool であることに頼る（hub は `X-MCP-Tools` を素通しし、上流が絞る。README §5.2）。

### 3.7 E2E の後の追加の段（S1 で、同じ一時の環境のまま。作ったものの回収の後、hub の後片づけの前）

本物の PAT と、すでに動いている hub を使う。どれも、スクリプトのフラグで1つずつ有効にする（既定は行わない）。承認の回数が増えるものは、フラグの説明にそう書く。

- **置き場所:** 追加の段は、§3.4 の 7 で、§3.5 の呼び出しと、§3.9 の前半（作ったものを閉じて読み直す）を**済ませた後**、§3.9 の後半（hub を止め、一時のフォルダを消す）の**前**に行う。追加の段は read だけを送るので、E2E リポジトリに開いたものを残したまま障害を起こすことはない。動いている hub とコンテナを使って測るもの（下の段と、§4.2 の port の持ち主の観測）は、すべてこの中に置く。後片づけの後には、何も測らない。
- **並び:** (1) port の持ち主の観測（§4.2。`--pause-for-port` で、スクリプトが port を出して、ユーザーの Enter を待つ）→ (2) #52 → (3) #50（upstream を止めるので最後）。`doctor` の起動試験は行わない（J10 = T3）。#30 と #29 は、別の run（下）。
- **#57 と #58 は、E2E のスクリプトに入れない。** 手順書 §6 の手順のまま、E2E の後に、S1 の中で、ユーザーが作る使い捨ての git の repo（リポジトリの外の、`git init` したフォルダ）で行う（§11.1）。そこでは、ふつうの `doctor` が「記録のコンテナ」を出せるので、手順書のとおり、控えた ID と照らしてから消せる（E2E の一時の root は git の repo でなく、いまの `doctor` は動かない）。
- **別の run になるもの:** `--only <組>`（§3.8 の2回目）と #30 は、同じ hub を使わない。新しい一時の root と state home、新しい hub、新しい承認で走る別の run で、スクリプトは、始める前に、この run で何をするか（E2E リポジトリへの write、本物の `op` の承認、本物のコンテナ）をもう一度出して `y` を待つ。その run の fixture（作る issue と PR）は、その run の組が自分で作る（§3.8）。
- **#52（502）:** 1回だけ、read だけの呼び出しの間を 100 秒あける。github-mcp-server v2.3.0 の HTTP server は `ReadHeaderTimeout` だけを持ち、`IdleTimeout` と `ReadTimeout` は 0【推測。外の要約だけによる（v2.3.0 の `pkg/http/server.go` を要約した結果）。手元のソースでも実測でも確かめていない】。Go の `http.Server` は、`IdleTimeout` と `ReadTimeout` が 0 なら idle の接続を切らない【読んだ: `go doc net/http.Server.IdleTimeout`】。hub の 90 秒（`internal/hub/server.go` の `idleConnTimeout`）が先に閉じるので、502 は起きない見込み。100 秒の後の呼び出しが通ることと、その呼び出しの結果の分類（502 でないこと）を記録する。分かるのは、hub が閉じた後の新しい接続の試しが通ることまでで、idle の切断と要求が重なる競合は確かめない（§6.5）。
- **#50（運転中の承認）:** `docker kill` で、hub の upstream のコンテナを止める。コンテナは、hub の記録で選ぶ: `meta.json` の `upstream.container`（コンテナの名前。D50。記録にあるのは名前で、ID ではない【読んだ: `internal/state/records.go` の `MetaUpstream`】）と key から、`docker ps -aq --filter label=mcp-repo-relay.key=<key> --filter name=^<名前>$` で ID を得て、ちょうど1行のときだけ、その ID を `docker kill` に渡す（名前では kill しない。`name` の filter の書き方（完全一致にする正規表現の細部）は【推測】で、P2b の作者が決め、S1 の始めに確かめる）。kill の前に、ユーザーの対話のシェルの `docker context show` と、ハーネスが hub と同じ環境で実行した `docker context show` が同じであることを照らす（違えば、#50 を行わずに未実施で記録する。§3.4 の 2）。hub は upstream の終了で終わり（D26）、RA の次の要求（read だけ）で relay が hub を起動し直す（D64）。承認が1回出て、要求が通ることを見る。`respawns` の行は、記録する（#51 の材料。窓の外の古い行は書き直しで落ちるので、ちょうど1つ増えるとは限らない。手順書の #50）。
- **#30（`upstream.port` の食い違い）:** 別の run（上）で、別の一時の root に `port = 9000` の定義を置く。ready にならず、承認の後に `ready_timeout` で終わる。この run の承認は1回。E2E リポジトリには何も書かない。行うかは S1 の時間で決める。
- **#29（daemon が固まる）:** Docker Desktop を一時停止する。ほかのコンテナにも効くので、ユーザーがその場で決める（既定は行わない）。

### 3.8 PAT の権限の確かめ方（J7 の決定 V2 の形）

- **E2E の1回目は「記録の型」で走る。** 3.5 の各呼び出しの結果を、tool、メソッド、結果の分類、HTTP の状態で表にする。結果の分類は6つ: **ok**、**期待した拒否**（1a の `-32602` のように、表が拒否を期待した行）、**権限の 403**（tool の誤りの文から HTTP の 403 が読み取れたもの）、**権限では直せない 403**（Checks の `get_check_runs` の 403。足せる権限がない）、**想定外の失敗**（それ以外の全部: 403 の読めない tool の誤り、通信の障害、引数の誤り、JSON-RPC の誤り、ほかの HTTP の状態。読めた3桁を添える）、**未実施**（依存で飛ばした、止まった後で呼ばなかった、試しの前提が整わなかった。理由の固定の語を添える）。403 は、その場では止まらず、表に残して続ける。
- **run 全体の合否（ここだけで決める）:** run は、次の全部を満たすときだけ「成功」で、終了コード 0。(1) 1（`tools/list`）と 1a が合格した（どちらかが通らなければ、write を1つもせずに止まり、「止まった」で終わる）。(2) 作ったものの回収が全部確かめられた（§3.9。1つでも確かめられなければ「未回収あり」で、0 でない終了。ほかの結果に関わらない）。(3) 表の行に、想定外の失敗と、権限の 403 がない。権限の 403 があれば「権限の 403 あり」（0 でない終了。§3.8 の2回目の材料）、想定外の失敗があれば「失敗」（0 でない終了。権限は変えない）。権限では直せない 403 と、依存で飛ばした未実施は、それだけでは run を失敗にしないが、`run.txt` に数を書き、M4 の受け入れに数えるかは J12 で決める。追加の段（§3.7）の結果は、表とは別に記録し、run の合否に入れない。
- **やり直しの単位は、行でなく依存の組**（§3.5 の組）。作成（6 か 11）が失敗したときは、その組の残りと、その組に依る組（PR の組なら review の組）を「未実施（依存で飛ばした）」にする。2回目は、組ごとに走らせ、組は自分の前提（作成、ラベル、pending の review、コメントの id）を作り直す（6 や 11 の作成だけをやり直しても、飛ばした行は確かめられないため）。閉じた PR、消した pending の review、前の run のコメントの id は、使い回さない。
- **試しと回収の両方に使う呼び出し:** 掃き出し（0 の `list_issues` など）、ラベル（12）、後片づけ（22、23 と `delete_pending`）は、呼んだ**目的**（「試し」か「回収」か）と**結果**を、別々の欄に記録する。結果は権限の表からも消さない（`list_issues` や `delete_pending` の 403 は、権限の材料にもなる）。回収の目的で失敗したときの扱いは §3.9（12 の失敗は、すぐに PR を閉じる。22、23 の失敗は「未回収あり」）。
- PAT は README §14.4 の推奨（Metadata: Read、Issues: Read and write、Pull requests: Read and write、Actions: Read、Commit statuses: Read。Contents: No access。Checks は選べない）で始める。
- **権限を足してやり直すのは、権限の 403 の組だけ。** 想定外の失敗（通信の障害、引数の誤り、403 の読めない誤り）では、権限を変えない（PAT を広げる根拠にならない。原因を見て、ユーザーとオーケストレーターに返す）。権限の 403 の組があれば、ユーザーが GitHub の画面で権限を足し（たとえば Contents: Read）、**同じ立ち会いの回のうちに**、その組だけを2回目として走らせる（スクリプトの `--only <組の名前>`。§3.7 の「別の run」。新しい hub と承認）。fine-grained PAT の権限を後から変えても、token の値は変わらない見込み【推測】。変わるなら、ユーザーが 1Password の item を直してから2回目を走らせる。
- 403 が Checks によるもの（`get_check_runs`）なら、「権限では直せない 403」で、やり直さない。README と雛形の注記に「このメソッドは fine-grained PAT では 403」と書く（README §14.4 の予想のとおりかを確かめる）。
- 権限を足した場合は、2回目の後に、足した権限を外すか、推奨に入れるかを、ユーザーが決める（P7 で README §14.4 と雛形に反映）。

### 3.9 後片づけと残り

前半（作ったものの回収。§3.4 の 6）と、後半（hub と一時のフォルダ。§3.4 の 8）に分ける。

- **作ったものは、成功でも失敗でも閉じる。** 印は作る前に、番号は作った直後に、記録のファイルに書く（§3.5）。テストの `t.Cleanup` で、開いたままのものを閉じる。手順は、(1) pending の review が残っていれば `delete_pending` で消す、(2) ラベル（`e2e`）が付いていなければ付け直す（README §14.4 の「必ず `e2e` ラベル」。付け直せなくても、閉じることは続ける）、(3) PR は 22、issue は 23 で閉じる。
- **回収が済んだ、と言える条件（不変条件）:** 作ったもの1つずつについて、**ラベルが付いている、closed である、（PR なら）pending の review が残っていない**、の3つを、閉じた後に、それぞれ読み直して確かめる（`get`、`get_labels`、`get_reviews` など。呼ぶ形は P2a／P2b が決める）。1つでも確かめられなければ、そのものの印と番号を「未回収」として記録に残し、run は 0 でない終了（§3.8 の合否）。close が通っても、ラベルの付け直しが失敗したものは「未回収（ラベルなし）」で、回収が済んだとは言わない。
- **未回収の直し:** 次の回の始めと `--sweep-only` は、開いたものの検索だけに頼らず、**記録に残した番号と印**から、1つずつ同じ3つを読み直し、足りないものだけを直す（閉じたがラベルのないものにはラベルを付け、開いたものは閉じる）。番号のない印は、§3.5 のとおり、印で探して番号を得てから直す（ちょうど1件でなければ止まる）。
- **`t.Cleanup` で戻せない終わり:** SIGKILL、2回目の Ctrl-C、承認の拒否（後片づけの hub が起動しない）、hub の起動の失敗。どれも、作った後で記録の前に止まることはない（印は作る前に記録してある）。最初の Ctrl-C と、承認の拒否と起動の失敗では、ハーネスが記録に「中断」の終わりの行を書く。SIGKILL と2回目の Ctrl-C では、終わりの行が残らない。残ったものは、次の回の始めの掃き出しか、`--sweep-only` が、記録から同じ判定で直す（下の「終わった run」の扱い）。
- **Ctrl-C:** ハーネスは SIGINT を受けて取り消しを始め、後片づけを行ってから終わる（2回目の Ctrl-C ですぐ終わる。そのときは、上の「戻せない終わり」）。relay は端末の SIGINT で終わるが、hub は切り離されているので生きていて（D73）、後片づけは新しい relay で hub に届く。
- **hub が死んでいたとき:** 後片づけの新しい relay が hub を起動し直す（承認がもう1回出る）。承認できなかったとき、または起動に失敗したときは、閉じられなかったものを、下の「未回収あり」の形で出して終わる。
- **閉じられなかったもの（未回収あり）:** 後片づけで閉じられなかったもの、閉じた後の読み直しで閉じていなかったものがあれば、その回は**成功にしない**。スクリプトは、番号と、手で閉じる手順（GitHub の画面で、その番号の issue か PR を閉じる。PR は merge しない。`main` と `e2e-fixture` は変えない）か `run.sh --sweep-only` を出し、終了コードを 0 以外にして、`run.txt` に「未回収あり」と番号を書く。
- **始めの掃き出し（と `--sweep-only`）:** 自動で閉じてよいのは、次の全部を満たすものだけ（README §14.4 の「E2E が作るもの」を、確かめられる範囲に狭めた形）:
  - タイトルの先頭の印が、**この作業ツリーの記録（`bin/e2e-records/`）に保存された印と完全に同じ**（共通の接頭辞だけでは足りない）。
  - その印の run が**終わっている**: 記録に終わりの行（ふつうの終わりか「中断」）がある。終わりの行がない記録（SIGKILL、2回目の Ctrl-C、まだ動いている run）は「動いているか分からない」で、自動では閉じない。ユーザーが、その run が動いていないことを確かめて、`--sweep-only` にその印を明示したとき（フラグの形は P2b が決める）だけ、終わったものとして扱う。
  - issue と PR が §3.4 の定数のリポジトリのもので、PR なら head のリポジトリと base のリポジトリがどちらもそのリポジトリ（fork の同名の head でない）で、head が `e2e-fixture`、base が `main`。**この欄を答えから確かめられなければ、閉じてよい証拠にしない。**
  - 手順は、(1) 記録に残した番号と印（上の「未回収の直し」）と、開いた `e2e` ラベルの issue と、開いた PR（head `e2e-fixture`、base `main`）の一覧を、§3.4 の定数のリポジトリで集める（全ページ）、(2) **全部の候補**を `get` で読み直して、上の条件で分ける、(3) 条件を満たさない候補が1つでもあれば、**どれも閉じずに**、その番号と印（あれば）を出して、write を1つもせずに止まる（ユーザーに返す）、(4) 全部が条件を満たすときだけ、最初の close を始め、上の手順（pending の review の削除、ラベルの付け直し、close、3つの読み直し）で直し、結果を記録する。候補の検査を全部済ませる前に、close をしない。
  - 止まる相手の例: 記録にない印（別の作業ツリー、別の Mac の実行）、終わりの行のない印、リポジトリを確かめられない PR、印のない `e2e` の issue と PR（別の利用者、手で作ったもの）。同じ head と base の開いた PR は1つしか作れない見込み【推測】なので、11 の作成が失敗するのを待たずに、ここで止める。
  - 同じ理由で、E2E を同時に2つ走らせない（§3.4 の lock。lock の限りは §3.4）。
- **hub とコンテナ:** 最後に、同じ環境で `mcp-repo-relay stop github --root <一時の repo root>` を実行する（`stop` と `logs` は、`--root` を省くと cwd で `git rev-parse` を実行し、別の root を選びうる。`--root` を持つのは `stop` と `logs` だけ【読んだ: `internal/cli/ops.go` の `parseOps`】。対象の hub がないときの `stop` は 0 で終わりうるので、終了コードだけでは止まったと言えない）。止まったことは、次の全部で見る（`upstream.state` が `none` であることと health の無応答は、起動の途中の hub でも成り立つので、それだけでは足りない）: (1) ハーネスが起動した relay（RA〜RC と、後片づけで起動した relay）のプロセスが全部終わった（ハーネスが待って、終わりを受け取った）、(2) `stop` の終了コードが 0、(3) その state dir の `hub.lock` が空いている（`internal/state` の `ProbeLock` と同じ見方: 作らずに開き、`LOCK_EX|LOCK_NB` を1回試して、すぐ放す。`LockFree` か `LockMissing` のときだけ。`LockHeld` と `LockInvalid` と誤りは「止まったと言えない」【読んだ: `internal/state/probe.go` の `ProbeLock`】）、(4) `meta.json` の `hub_pid` のプロセスがもういない。コンテナは、`meta.json` の `upstream.container` の名前と key で `docker ps -aq --filter label=mcp-repo-relay.key=<key>` を実行し、何も出ない（`-q` なのでヘッダの行も出ない）ことを確かめる（#50 で記録した ID があれば、それも `docker ps -aq --filter id=<ID>` で見る）。どれも確かめられたときだけ、一時のフォルダを消す。確かめられなければ、消さずにパスを出す（README §7 の「残った upstream」の手順で、ユーザーが片づける。§3.3 の「異常な終わりの後に残るもの」）。
- **E2E は本物の `git` を呼ばない。** relay にも `stop` にも `logs` にも `--root` を渡すので、どれも `git` を実行しない。`ps` は `git` を呼ばない。`doctor` は、いまは `--root` を持たず、cwd で `git rev-parse` を実行するので、E2E の一時の root では使わない。ふつうの `doctor` を使う #57 と #58 は、E2E の外の、使い捨ての git の repo で行う（§3.7）。
- `main` と `e2e-fixture` の中身は変えない（PAT に Contents: write がないので、変えられない。README §14.4）。

### 3.10 記録と、出してよいもの

- 記録の置き場所: `bin/e2e-records/<UTC の時刻>/`（`bin/` は `.gitignore` 済み）。
- **記録は、許した欄だけから組み立てる。** 伏せる処理（文字列の置き換え）には頼らない。参照の全体を置き換えても、vault や item の名前だけの引用、エスケープされた形、途中で切れた形は残りうるため。記録に入れてよいのは、次の欄だけ: 版（relay の `version`、image の digest、Docker の Server の版、`op --version` の版の文字列だけ（形が版の形でなければ「unknown」））、数（承認の回数（ユーザーの答え）、hub の数、呼び出しの数、後片づけの前の `hub.log` の大きさのバイト数（§6.1））、固定の分類（§3.8 の6つ、run 全体の合否、未実施の理由の固定の語、呼んだ目的（試しか回収か））、HTTP の状態の3桁（誤りの文から、3桁の数だけを取り出す。取り出せなければ「none」）、時間（ミリ秒）、番号（作った issue と PR の番号、閉じた番号、未回収の番号）、**run の印**（ハーネスが自分で作った文字列。回収に要る）と、終わりの行（ふつう／中断）、tool とメソッドの名前（§3.5 の表の、ハーネスの定数だけ）。upstream の答えから来る値（schema の中の、表にないメソッドの名前や、列挙の値など）は、**固定の分類と数だけ**を入れ、名前は入れない。中身: `summary.tsv`（3.5 の各行の tool、メソッド、目的、結果の分類、HTTP の状態、時間）と `run.txt`（上の版、数、印、番号、合否、「未回収あり」か）。§3.5 の印の記録と、J13 の回収の記録も、この決まりの中で書く（別の書き方を作らない）。
- **記録に取り込まないもの:** tool の答えの本文、誤りの文そのもの、relay と hub の stderr、`hub.log` の生の行、`mcp-repo-relay logs` の出力。hub は `op` の失敗の `detail` を `hub.log` に生のまま書き【読んだ: `internal/hub/run.go` の `reading a secret failed` の行】、relay は起動の失敗と時間切れのとき、`hub.log` の WARN と ERROR の行と、`mcp-repo-relay: ` で始まる行を stderr に写す【読んだ: `internal/relay/start.go` の `copyHubLog`】。`logs` の既定の絞り（D89）が `detail` を落とすのは、`logs` の出力という別の道で【読んだ: `internal/ops/logs.go` の `detailKey` を飛ばす所】、relay の stderr には効かない。前の版の `hub-logs.txt`（`logs github` の出力）は、記録から外した。
- **relay の stderr:** ハーネスは relay の stderr を、ユーザーの端末にだけ流す（スクリプトもハーネスも、ファイルに保存しない）。端末の内容を PR やコメントに貼らない（参照や `op` の文が出うる）。
- **一時のフォルダの中にだけあるもの:** 参照の入った `github.toml`、一時の state home（`hub.log`、`meta.json` など）。ふつうの終わりでは後片づけで消え、異常な終わりでは残る（§3.3）。`--keep` を付けたときは、ふつうの終わりでも消さずに、パスと消し方を出す。生の `hub.log` は、ユーザーが自分の画面で見るだけにし、PR やコメントに貼らない（`detail` に参照が出うる。D39）。
- 念のための伏せる処理（参照の文字列と、token の形の語（`github_pat_`、`ghp_`、`gho_`、`ghs_`、`ghu_`、`ghr_` で始まる語）の置き換え）は、テストの失敗の文にだけ掛ける（失敗の文には、許した欄のほかに、固定の文を入れるだけにする）。
- **PR やコメントに書いてよいもの:** `summary.tsv` の表、`run.txt` の版と数、合否、時間（どちらも上の許した欄だけでできている）。書かないもの: 参照、vault と item の名前、ホームのパス、ユーザー名、tool の答えの本文、生の `hub.log`。E2E リポジトリの名前と、issue と PR の番号は書いてよい（README に名前がある）。

## 4. Docker

### 4.1 Docker Desktop から GitHub API（R7、N8）

- E2E（S1）が通れば、Docker Desktop のコンテナから GitHub API に届き、`docker_args` が要らないことが分かる（D24 のまま）。cloud で要った `--network host`、`HTTPS_PROXY`、CA bundle は付けない（README §11-8 の、Docker の bridge network の箇条）。
- 記録: `run.txt` の Docker Desktop の版。通らなかったときは、3.5 の表の順（1 → 1a → 0）で、最初に GitHub に届く呼び出し（1a の `get`、または 0 の一覧）で失敗するはず（`tools/list` は GitHub に届かずに答えうる【推測】）。その行の結果の分類と HTTP の3桁を記録する（§3.10。生のログは記録に取り込まず、ユーザーが自分の画面で見る）。そのとき D24 を変えるかは、ユーザーが決める（変えれば README §10 に新しい D）。

### 4.2 port の窓の前提（R8。#32、#33。D52、D74）

- 手順は、手順書 §3（#32、#33）のまま。使う image は `golang:1.26.11` と、その中で作る小さな server だけで、token も github-mcp-server の image も使わない。この手順で進めてよいかは J1 の 1c、Linux の列は J8。
- S1 で、本物の github-mcp-server のコンテナについても1つだけ見る: E2E の hub が動いている間に（§3.7 の追加の段の (1)。後片づけの前）、ユーザーが `docker port <コンテナ> 8082/tcp` の port を `lsof -nP -iTCP:<p> -sTCP:LISTEN` で見て、持ち主のプロセスの名前を記録する（#32 の 4 と同じ見方。手順書 §3 の材料）。
- 勧め（exec か docker か。D74）は、#32、#33 の結果を見てからユーザーが決める（§12.2）。このメモは、結果ごとの読み方だけを書く。**この測り方から言えることは狭い:**
  - #33 の `bound` − `end` が正なのは、「1 ms おきの bind の試しが、`end` より前に通らなかった」という結果で、窓がないことの証明ではない（1 ms より短い窓は見逃しうる）。言えるのは「この間隔では捉えなかった」まで。
  - #33 の d（server だけが listener を閉じる）で比べる相手は `end` でなく、kill の `sent`（手順書 #33 の d の行）。
  - #32 は、起動の前（2）だけでなく、server が答えるようになった後（3）、`SO_REUSEPORT` を立てた形（`rp`）、逆の向き（5。先に持った port を公開する）も見る。どれか1つでも bind が通れば、その場面の窓がありうる。`rp` だけが通るなら、同じ uid の相手が隣に並べる見込み（手順書 #32 の想定）。
  - 「docker は exec と同じか、それより狭い」は、この結果だけからは決まらない（exec の窓は D52 の読みで、同じ測り方で測っていない）。結果は、場面ごとに「捉えた / この間隔では捉えなかった」を並べてユーザーに渡し、勧めはユーザーが決める。
  - 窓を捉えたら、README §7 の「docker 方式の port」の行と D52 を直し、docker の窓への手を決める（手順書 §3 の最後の箇条のとおり）。

### 4.3 本物の github-mcp-server を exec で（R11。#38。J6 の決定 E1 の形）

- D13 で、バイナリはホストに入れない。代わりに、github-mcp-server の image の中で、linux 向けに作った relay（静的なバイナリ）を動かし、relay が hub を、hub が exec で `/server/github-mcp-server http --listen-host 127.0.0.1 --port ${port}` を起動する。
- image は distroless で shell がなく、`ENTRYPOINT` は `/server/github-mcp-server`【読んだ: 調査メモ §2.2（実測）。v2.3.0 の `Dockerfile` の外の要約とも合う】。最後の段の base が `gcr.io/distroless/base-debian12` であることと、`USER` がない（root で動く）ことは【推測。外の要約だけによる。S2 の始めに `docker image inspect` の `Config`（`Entrypoint`、`User`）で確かめる】。shell がないので、`--entrypoint` に relay を指す。
- 形（下書き。S2 で確かめながら直す）: `docker run --rm -i --pull=never --network container:<隔離の入れ物> --tmpfs /tmp --entrypoint /relay -v <linux の relay>:/relay:ro -v <定義のフォルダ>:/repo/.config/mcp-repo-relay:ro -e HOME=/tmp -e XDG_STATE_HOME=/tmp/state -e E2E_DUMMY_TOKEN <digest> github --root /repo`。定義は exec の形（`command = "/server/github-mcp-server"`、`args` は README §5.2 の exec の例）で、`[secrets]` は `env:E2E_DUMMY_TOKEN`（値は `github_pat_dummy` で始まる短いもの）。stdin に `initialize`、`notifications/initialized`、`tools/list` を送り、16 tool が返ることと、hub の行に持ち主の確認の失敗（`upstream_not_verified` と D64 の固定の行）がないことを見る。tool は呼ばない（外向きのない network なので、呼んでも外には出ない）。
- **順（本物を起動する前に、隔離を確かめる）:** relay は stdin を読み始めると同時に hub の起動を始め、hub は ready の HTTP の要求を upstream に送る。それで、本物のコンテナを起動した後では、「本物に何かを送る前」の確かめにならない（stdin の `initialize` を待たせても足りない）。次の順にする:
  1. 外向きのない network namespace を、先に用意する: `golang:1.26.11` を `--network none` で、何もしない形（`sleep`）で起動する（「隔離の入れ物」。`-p` が要らないので使える。test-doubles §2.3 の形）。
  2. その入れ物に `--network container:<隔離の入れ物>` で `golang:1.26.11` の側車を付けて、3つとも確かめる: `/proc/net/route` に経路がないこと、`/proc/net/if_inet6` に `lo` だけがあること（IPv6）、TEST-NET-1 への `curl` がすぐに接続の失敗（exit 7）で終わること（timeout なら止まっていない）。1つでも通らなければ、本物は起動しない。
  3. 通ったら、同じ namespace に（`--network container:<隔離の入れ物>`）、上の形で本物のコンテナを起動する。
  4. 終わったら、本物のコンテナ（`--rm`）、側車、隔離の入れ物を消す（名前は手順書の決まりの接頭辞）。
- linux の relay は `dev` コンテナで `GOOS=linux` で作る（`bin/` の下。Mac の Docker Desktop の arm64 なら `GOARCH=arm64`）。固定の digest が linux/amd64 と linux/arm64 を持つ multi-arch の index であることは、調査メモ §7 に記録がある【読んだ】。distroless の image の中で、静的な relay と hub が動くか（`/tmp` の tmpfs、root で動くこと）は、別の未確認【推測】（§16.3）。
- 確かめられるのは Linux の確認（`/proc`）だけ。macOS の確認（`proc_info`）は、偽 upstream の exec のテストと #34 に残る。
- このメモの作業では、image の中身を `docker image inspect` でも見ていない。

### 4.4 偽の `docker` と本物の差、kill -9、`stop`（#17〜#31、#57、#58）

- #17〜#28（Docker の CLI の挙動）は、全部 S2 で行う（ほかの回には回さない）。主に `golang:1.26.11` で行う。github-mcp-server の image が要る行は、`-p` の要らない形なら `--network none` で行う。`-p` が要る形は、同じ CLI の挙動を `golang:1.26.11` で見る形に替え、替えられなければ「未実施」と理由を記録する（token を送らないので、外向きの例外は要らない）。
- #29〜#31 は、本物の github-mcp-server の image を hub から動かす。J1 の決定（1b を R にする）で、ダミーの token をやめて、S1 の E2E の環境（本物の PAT）で行う（§3.7）。#57、#58 は、E2E の後に、S1 の中で、使い捨ての git の repo で、手順書 §6 のとおりに行う（§3.7、§11.1）。#31 は E2E が一部を兼ねる（ready、`tools/list` の 16 tool、止めた後にコンテナが残らない）。手順書の #31 は、前景の hub を SIGINT で止めたときの終了コード 0 まで見るので、E2E の `stop` での代わりは部分の確かめ。SIGINT と終了コードは、端末の前景の hub で #31 を行う場合だけ見られる（§0.8）。部分の確かめで #31 を済んだと数えるかは、受け入れの条件に関わるので J12 で決める。
- 本物で見るもの（M1 §11.2 と test-doubles §6.5 の「確かめていない」）: kill -9 の後に `docker run` の CLI が残るか（#57。`ps` の `docker CLI pid <pid> exists` / `does not exist`）、`--rm` のコンテナが `stop` の後に消えるまでの時間（#58）、`rm -f` が自動の削除と重なって 0 以外になるか（hub の終了コード 4 と、ログの `docker rm -f did not confirm` の行）、ready の前の転送が接続をすぐ閉じるか（E2E の起動の `hub.log` で、ready までの試行の誤りの分類を、ユーザーが自分の画面で見る。記録には分類の名前だけを写す。§3.10）。
- 違いが見つかれば、P6 で偽の `docker`、テスト、test-doubles §6.5 を直す。

## 5. 本物の 1Password（R9、N4）

### 5.1 どこで何を見るか

| 何を | どこで | 手順書 |
|---|---|---|
| `op read` の出力の形、`--no-newline`、終了コード、誤りの文 | S1 の最初、端末から（ユーザー） | #1〜#11 |
| 続けて読むと承認が何回出るか | S1、端末から | #12 |
| TTY のない、relay が起動した hub からの承認 | S1、E2E の RA の起動 | #13 |
| 承認を待つ間の `op` のプロセスの状態（SIGTTIN で止まっていないか） | S1、E2E の RA の起動で、承認のダイアログが出ている間に、ユーザーが `ps -o stat` で見る（起動が成功しただけでは足りない） | #16 |
| 承認の後、**同じ hub から**もう一度 `op read` したとき（と、別の hub から） | S1、端末から（#13 の代用の形で続けて読む）。E2E の RB、RC は hub を使い回し、`op` を呼ばないので、#14 にならない。別の hub からの方は #50 の起動し直しも材料になる | #14 |
| 成功の後の補助のプロセス | S1、端末から（`op` を承認した直後に、process group の残りを pgid の列で。hub の pgid が要るので、#13 の代用の形で行う） | #15 |
| `op --version`（D18） | S1 の始めの `scripts/dev-doctor.sh --e2e`（スクリプトが呼ぶ） | #3 |
| placeholder の参照で何が起きるか | S1、端末から（`op read 'op://<VAULT>/<ITEM>/<FIELD>'`） | 新しい行（§15） |

### 5.2 照らし方

- #1〜#11 の本物の文と終了コードを、op のモック（README §14.3）の fixture と、`internal/secret/op.go` の `detailFromStderr` が切り出す行に照らす。bizdate のトラブルシュート表は使わない（本物の文が、表より直接の材料になる）。
- 結果をモックと手順書に写すときは、本物の文を写して参照を置き換えるのでなく、**固定の文の型から例を作る**: 本物の文から読み取るのは、文の形（`[ERROR] YYYY/MM/DD HH:MM:SS <メッセージ>`）、メッセージの決まった部分の型（どの位置に参照や vault の名前が入るか）、終了コードだけで、例の文は、その型に placeholder（`op://<vault>/<item>/<field>`、`<vault>`）を入れて作る。こうすれば、vault の名前だけの引用やエスケープされた形が、置き換えの漏れとして残ることがない。

### 5.3 結果しだいの直し（P6）

- **#12 で、続けて読むと承認が複数回出る:** D23 のとおり `op inject` に切り替える（決まっている。GitHub のプリセットは secret が1つなので、E2E の承認の回数には効かない）。
- **#6 の時間切れの秒数:** `SecretTimeout`（90 秒。D31）より短ければそのまま。長ければ、90 秒を延ばすかをユーザーが決める（relay の待ちの予算（README §6.2）と host の起動の待ち（Codex の `startup_timeout_sec`）が連動する）。
- **#15 で補助のプロセスが残らない:** `WaitDelay`（`KillGrace` + 1 秒）を縮めるかは、README §12 の M4 がユーザーに残した判断（§12.2）。縮める得（成功の経路では待たない）が小さく、縮めると遅い Mac で値の読み残しが起きうるので、維持を推奨する。残るなら、成功の経路の扱いをユーザーに諮る（M1 で、成功の経路では group を kill しないと決めた）。
- **#16 で SIGTTIN で止まる:** hub の `op` の起動の形（背景の process group、stdin は `/dev/null`）を見直す。どう直すかは、そのときに諮る。

## 6. M3 から送られたもの

### 6.1 `hub.log` の量と回転（R15。D78。#60）

- 材料は2つ。S1 の E2E の1回の `hub.log` の大きさと、3.5 の呼び出しの数（1呼び出しあたりの増え方。既定のログのレベル Info。D40）。S3 の終わりの数日に、ユーザーがふだん使った後の `doctor` の `hub.log is <size>`（#60。使った日数とセッションの数も）。
- 回転を入れるか、入れるならどの形か（D78 の「採らなかった案」を含む）は、そのデータの後にユーザーが決める（§12.2）。M4 の P の中には入れない。

### 6.2 `doctor` の起動試験（R16。D79。J10）

**M4 では作らない（決定。2026-12-10。ユーザー。J10 = T3）。** D79 の起動試験は、M4 の後（M5 の前後か v2）に、あらためて決める。P3 はない。この節の下の T1（回収つき）の形と手間の見積もりは、そのときの材料として残す（§16.4 から指す）。下の文の「P3」は、そのときに作る PR を指す読みに置き換えて読む。

決める前の文: 作るかどうかは J10 でユーザーが決める（推奨は付けていない。T1 と T3 を、下の手間の見積もりで比べる）。この節は、T1（回収つき）を採る場合の形と、その手間を書く。T1 か T2 を採れば、その実装は P3 に入る（T2 の形は、採ったときに、この節に書き足す）。T3 なら P3 はなく、この節は M5 か v2 への申し送りになる（§16.4）。

**T1 の形（案）**

- 引数は、いまの CLI の形（名前が先、フラグはその後。README §8、`internal/cli/ops.go` の `parseOps`）に合わせて `mcp-repo-relay doctor <name> --start`。`<name>` は必須。**upstream だけを起動し、secret は解決しない**（`op` を呼ばない。承認は出ない）。`[inject.env]` が secret を参照していれば、起動せずに `error`（「この upstream は secret を env で受けるので、起動試験はできない」）。`args` は、config の検査が secret の参照をすでに断る【読んだ: `internal/config/validate.go` の `upstream.args` の検査（`${port}` だけを許す）】ので、`doctor` が見る必要はない。GitHub のプリセットは、secret を `[inject.headers]`（hub が要求に付けるもの）でだけ使うので、起動試験ができる。
- **回収の契約（hub と同じ記録の道に乗る）:**
  - `doctor` は、その key の state dir の `hub.lock` を、hub と同じ形で取る。取れなければ（hub が動いているか、起動の途中）、何も起動せずに `error` で断る（「この server の hub が動いている。`stop` の後にもう一度」）。動いている hub と、その記録には触らない。
  - lock を取った後、hub の起動と同じ手順で、前の記録を引き継ぐ（`meta.json` の upstream が `none` でなければ、`leftovers` に移す。M3 の §5.2〜§5.4 の道）。そのうえで、`meta.json` に、`doctor` のプロセスの pid と時刻を `hub_pid` と `started` として書き、upstream を `pending`（docker はコンテナの名前）→ `running`（pid）→ `none` と、hub と同じ順で書く（`upstream.StageRecord` の扱いも hub と同じ。記録できなければ、起動を失敗にする）。終わりに、upstream が `none` の `meta.json` を残す（ふつうに止まった hub と同じ形）。
  - **決まりの広げ:** いま記録を書くのは、relay が結びつけた hub だけ（D93）で、記録の調停（引き継ぎ、取り分け、書き込み）は `internal/cli` の hub の役の非公開の処理にある【読んだ: `internal/cli/hub.go` の `hubRecords`】。T1 は、D93 を「lock を持つ `doctor <name> --start` も書く」に広げる判断を要する（README §10 に新しい D。T1 を採るときに一緒に決める。M4 では T3 に決まった）。
  - **通常の終わり:** ready → 停止（`hub.StopBudget(kind)`）→ 後始末の確かめ（docker はコンテナが消えたこと）→ `none` を書く → lock を放す。各段を1行（`ok` / `error`）で出す。
  - **起動の途中の中断（SIGINT、SIGTERM、SIGHUP）:** `doctor` は、いまは signal を取り消しに変えない（変えるのは `logs -f` だけ【読んだ: `internal/cli/ops.go` の `runOps`】）。`--start` のときだけ、hub と同じく signal を取り消しにつなぎ、起動の途中でも upstream を止めて回収し、終了コード 2 で終わる。2回目以降の signal は、hub の D44 と同じく、回収が済むまで無視する（warn を1行出す。回収は `StopBudget` で区切られる）。**止まったことを確かめられなければ、記録は `pending` か `running` のまま残す**（下の「記録の状態ごとの扱い」）。
  - **記録の状態ごとの扱い（不変条件）:** `none` は、回収を確かめた後（exec は子の終わりを受け取った、docker はコンテナが消えたことを見た）にだけ書く。残った記録の扱いは、M3 の決まりと同じ向きで、**自動では signal を送らない**:
    - `pending`: 子の開始から記録（`OnSpawn`）までに `doctor` が死ぬと、記録に子の pid はない。「pid 不明」として扱い、signal を送らない。知らせと、手での回収の案内（下）だけ。docker は、記録のコンテナの名前で照らせる。
    - `running`: 記録の pid は、同じ記録から来たもので、そのプロセスを独立に見分けたものではない（pid の再利用がありうる）。手での回収を案内するのは、そのプロセスの開始の時刻と実行ファイルが記録と合うときだけで、ここでも自動では signal を送らない。
  - **SIGKILL（と、回収が上限で区切られて済まなかったとき）:** 記録が `pending` か `running` のまま残り、upstream（exec の子、docker のコンテナ）も残りうる。次にその key の hub（または `doctor <name> --start`）が lock を取ったとき、M3 の道で `leftovers` に引き継がれ、`ps`、`doctor`、`stop` の「may be left」の行と、次の hub の WARN で知らされる（知らせるだけで、回収はしない）。docker のコンテナは、`doctor` の「記録のコンテナ」の行で照らせる（記録の名前と key の label）。
  - **試験の個体の見分け方:** docker のコンテナには、ふつうの hub と同じ label（`mcp-repo-relay.server`、`mcp-repo-relay.key`）に加えて、試験の印の label（たとえば `mcp-repo-relay.role=doctor-start`）を付ける（`doctor` と `ps` の読みは key の label だけで選ぶので、増やしても読みは変わらない【推測。P3 で確かめる】）。exec の子には label がないので、記録（`hub_pid` が `doctor` のプロセスだった）だけが手がかり。記録の `hub_pid` のプロセスがもういなければ、M3 の残りの知らせのとおりに扱う。
  - **照らせないときの手での回収:** README §7 の「残った upstream」の行の手順（docker は、記録の名前と key で照らしてから ID で消す。exec は、`running` の記録の pid のプロセスの開始の時刻と実行ファイルが記録と合うことを、ユーザーが `ps` で照らしてから止める。`pending` の exec の子は、pid が分からないので、ユーザーが `ps` で探して判断する）。
  - **試験の間に、ほかのものから見える形:** `doctor` が lock を持ち、socket はない。
    - relay: lock が取れないので、「another session is starting」の行を出して、hub の socket を `StartBudget` まで待つ【読んだ: `internal/relay/start.go` の `start`】。試験が先に終われば、relay が lock を取って自分の hub を起動する。試験が `StartBudget` より長いと、relay は待ちの時間切れで失敗する。起動試験は ready（`ready_timeout`）と停止（`StopBudget`）で区切られるので、多くは間に合う見込みだが、試験の間にその server の relay を起動しない、と `doctor` の説明と出力の1行に書く【推測。P3 で、試験の長さの上限と照らす】。
    - `stop`: lock が持たれていて、socket に答えがないので、起動の途中の hub を待つ扱いになり、signal は送らない【読んだ: `internal/ops/stop.go` の `Stop` の説明】。試験は止まらない（止めるのは Ctrl-C）。`stop` が待ちの後に何と言うかは【推測。P3 で確かめる】。
    - `ps` と `doctor`: `meta.json` の `hub_pid` が生きているので、起動の途中の hub のように見える見込み【推測。P3 で確かめ、要れば `role` の印を読む行を足す（足すなら README §8 の変更）】。
  - **ふつうの hub の記録を壊さない:** lock を取れたときだけ書き、書くのは hub が起動のときに書くものと同じ形（引き継ぎを含む）。`meta.json` の形（版 1）は変えない。
- 手順: 定義を読む → secret を起動に使う upstream なら断る → docker は image の確かめ（既存の `CheckDockerImage`）、exec は持ち主の確認の自己試験（既存の `CheckOwnerSupport`）→ lock と記録の引き継ぎ → `upstream.StartDocker` / `upstream.StartExec` → ready（`ready_timeout`）→ 停止 → 後始末の確かめ → 記録を `none` → lock を放す。
- 外向き: github-mcp-server は、要求のない起動では GitHub に何も送らない見込み【推測】。起動試験は要求を送らない（ready の `GET` だけ）。
- **repo root:** `doctor` は `--root` を持たず、cwd で `git rev-parse` を実行する【読んだ: `internal/ops/doctor.go` の `Doctor`】ので、git の repo でない E2E の一時の root では動かない。本物の image で試す場所は2つある: (a) `doctor` に `--root` を足し（P3 の手間に入る。README §8 の「`--root` はない」を変える）、S1 の E2E の一時の root で、hub の後片づけの中で試す（§3.9）。(b) `--root` を足さず、S1 の中の #57、#58 のために作る使い捨ての git の repo（§3.7、§11.1）で、#57、#58 の後に、ユーザーが手で `doctor github --start` を1回実行する（起動試験は secret を解決しないので、その repo の定義のままでよい）。#57 はふつうの `doctor` を使う使い捨ての repo で行うので、`--root` は #57 のためには要らない。(a) が要るのは、T1 の試しを E2E の一時の root で行いたいときだけ。T1 を採る場合の推奨は (b)（CLI を変えずに済み、同じ S1 の中で試せる）。J10 の付け足し。
- テスト（(A)）: 偽の `docker` と偽 upstream で、各段の成功と失敗、secret を起動に使う定義で断ること、lock を取れないときに何も起動しないこと、記録の `pending` → `running` → `none`、前の記録の引き継ぎ、signal の中断で回収を確かめてから `none`、止まったことを確かめられないとき（偽物の停止の失敗）は `pending` / `running` を残して signal を送らないこと、テストの子を SIGKILL した後に、次の hub か `doctor` が `leftovers` に引き継ぐこと、後始末の失敗が `error` になること。`scripts/test-darwin.sh` と `--race`（プロセスを扱う変更。CLAUDE.md）。

**T1 の手間（見積もり【推測】）**

| 部分 | いまあるもの | 足す手間 |
|---|---|---|
| 起動の形の組み立て（実行のパス、port の選び方、`args` と env の展開、ready の既定、コンテナの名前と label） | `internal/hub` の非公開の処理（`prepare`、`execSpec`、`dockerSpec`、`expandArgs`、`expandEnv`、`containerName`、`containerLabels`）【読んだ: `internal/hub/run.go`、`internal/hub/run_docker.go`】。`StartBudget` と `StopBudget` は公開【読んだ: `internal/hub/budget.go`】 | 共有にする（`internal/hub` から secret なしの形を公開する関数を出す）か、`internal/ops` に同じ処理を持つ。共有なら、hub の起動の道のテストを壊さない形にする手間。同じ処理を持つなら、ずれる危険（D49 の案内、port の選び方）。推奨は共有 |
| lock と記録（引き継ぎ、`pending` → `running` → `none`、`StageRecord`） | hub の役の `OnUpstream` と、`internal/state` の記録の関数。記録の調停は `internal/cli/hub.go` の非公開の `hubRecords`。lock を取る道は relay と hub の役にある | `hubRecords` の調停を、`doctor` からも呼べる場所に移すか共有にする。D93 を広げる判断（上）。M3 の記録の決まり（M3 のメモの §3.1 の検査）に乗るので、新しい記録の形は作らない |
| signal と回収 | `internal/cli` は `logs -f` だけ signal を取り消しにつなぐ | `doctor <name> --start` に足す。2回目以降の signal は回収が済むまで無視する（hub の D44 と同じ形） |
| CLI | `parseOps` は `doctor` に名前だけを受ける | `--start`（と、(a) なら `--root`）、usage、README §8 |
| テスト | 偽の `docker`、偽 upstream、op のモック | 上のテストの全部。darwin での実行と `--race` |

- 合わせて、M3 の1つの PR（たとえば `stop` の PR）と同じくらいか、それより大きい【推測】。レビューの回数も、プロセスと記録を扱う PR と同じく数回を見込む。

### 6.3 `idle_timeout` の既定（R18）

- 材料は、S3 の終わりの日々の利用だけ。ユーザーが、idle の後の起動し直しで承認が出た回数（`hub.log` の idle の行と起動の行の数で数えられる）と、それが煩わしかったかを記録する。既定を変えるかは、その後にユーザーが決める（§12.2）。

### 6.4 起動し直しの上限（#51。D64）

- 材料は、S1 の #50（`respawns` の行。窓の外の古い行は書き直しで落ちるので、ちょうど1件増えるとは限らない）と、日々の利用の `hub.log`（hub が終わった理由）と `respawns`。github-mcp-server がふだんの利用で自分から落ちるかを見る。落ちなければ、上限は変えない（データの後にユーザーが決める。§12.2）。

### 6.5 idle の接続の 502（#52。D66）

- §3.7 のとおり、github-mcp-server v2.3.0 には idle の接続の期限がない見込み【推測。外の要約だけによる】。hub の 90 秒が先に閉じるので、D66 の競合は起きにくい見込み。S1 で、100 秒の間の後の呼び出しが通ることだけを見る。**これで分かるのは、hub が閉じた後の新しい接続の試しが通ることまで**で、idle の切断と要求が重なる競合そのもの（D66）は確かめない（重なる瞬間を作る手順ではない）。手順書の #52 の行は、この読みに合わせて直す（§15）。

## 7. host、slapex、ほかのユーザー（(C)）

### 7.1 ユーザーが行う確かめ（S3）

| 何を | 手順 | 結果の戻し方 |
|---|---|---|
| host ごとの cwd（サブフォルダ、worktree、GUI） | `docs/host-protocol-probe.md` の §4.5、§4.6（probe の行 9、10、12） | 手順書の結果の欄に、ユーザーが書くか、ワーカーに渡す |
| host の確認のフラグの回（C3、C7、C8） | 同 §4.7〜§4.9 | 同上 |
| 本物の host から relay（4つの host、2つ目のセッション）（#45）、打ち切り（#46） | 手順書 §5 | 手順書の実測の欄 |
| `git` と key（#47、#48、#49） | 手順書 §5 | 同上 |
| sandbox の自己試験（#34）。exec の定義は偽 upstream のバイナリ（手順書 §6 の #53〜#56 で使ったもの） | 手順書 §3 の #34（いまは「M4。relay が入ってから手順を埋める」のまま。P4 で、host ごとの手順を埋める。§15） | 同上 |
| ソケットの見え方（#35） | 手順書 §3 | 行の数だけ |
| 別のユーザー（#37、#42〜#44） | 手順書 §4 | 手順書の実測の欄 |
| amd64（#36） | Intel の Mac があれば | なければ「確かめられない」 |
| GUI の host の PATH（#59） | 手順書 §6（J1 の 1b で直した形） | 手順書の実測の欄 |
| slapex での試し（R22） | §7.2 | 手順書の新しい節（§15） |
| 日々の利用のデータ（#51、#60、`idle_timeout`） | S3 の終わりの数日 | `doctor` の行と、承認の回数 |

- 結果は、ユーザーが手順書の欄に直接書くか、記録をワーカーに渡してワーカーが写す。どちらの場合も、§3.10 の「書かないもの」を守る。
- **probe の生の記録は写さない。** host の確認の probe の生の記録には、環境変数の名前の全部や `HOME` のパスが入る。手順書と README に写すのは、観測の結果（どの host が、どの cwd で、何を送ったか、などの分類と数）だけにする。

### 7.2 slapex での置き換え（R22。J4）

- README §13 は、移行を「M4 と M5 の後」とする。README §12 の M4 の完了条件は「slapex で既存の `github-op-integrated` を置き換え」を含む。この2つの食い違いが J4（F3 と (h2) に決まった。README は §12 の側を直す。§14）。
- M5 の前は、Homebrew の配布がない。slapex の host の設定は、個人の環境に依る絶対パスを書かない決まり（slapex の README）で、relay を PATH に置く必要がある。PATH に置くのはホストへのインストールで、ユーザーの確認が要る（CLAUDE.md）。
- J4 の決定（F3 と (h2)）の形: M4 では、slapex の worktree で、コミットしない host の設定（または host の user scope の設定）で試し、各 host から PR、issue、CI の read ができることを確かめる（host からは read だけ。(h2)。write の通り方は S1 の E2E で確かめる）。slapex へのコミットは、README §13 のとおり M5 の後。
- slapex の host の設定から引き継ぐときの注意（§7.3 の写したもの）: Codex の `startup_timeout_sec` は 30 になっている。relay の待ちは docker で最大 140 秒（`StartBudget` + 5 秒）なので、README §5.1 のとおり 150 以上にする。`tool_timeout_sec = 60` は、`get_job_logs` の大きな log で足りるかを S3 で見る【推測】。server 名を `github-op-integrated` のままにするかは、README §13 の 2 のとおり、移行のときに決める。

### 7.3 slapex から写したもの

| 写したもの | 行き先 | 公開してよい理由 |
|---|---|---|
| 16 tool の名前と並び | すでに README §5.2 にある。雛形も同じ | github-mcp-server の公開の tool の名前 |
| 除外の方針（`merge_pull_request`、ファイルの中身を branch に push する tool、`create_release`、`actions_run_trigger`、repository、branch protection、secrets、org の設定） | 雛形の注釈（§2.3） | 方針だけで、固有の名前を含まない |
| PAT の注記（Actions: Read、Commit statuses: Read、Actions: write を付けない。slapex の「Checks: Read」は README §14.4 のとおり不正確なので、写さずに直す） | 雛形の注釈、README §14.4 | 権限の種類の名前だけ |
| read-only を `GITHUB_READ_ONLY=1` で行う運用 | 写さない。ヘッダ（`X-MCP-Readonly`）で行う、と雛形に書く | 起動のときの上限とヘッダを混ぜない（README §11-1） |
| host の設定の形（Cursor と Claude Code は `type = stdio` と相対の `command`、Codex は server ごとの表に `startup_timeout_sec` と `tool_timeout_sec`） | §7.2 の注意、S3 の手順 | 設定のキーの名前だけ |

- 写していないもの: 組織、リポジトリ、vault、item の名前、`op://` の参照の文字列、slapex の中のパスとガイドラインの文書の名前（README §13 に、すでに書かれているものを除く）。

## 8. secret と安全

- **token を持つのは hub だけ**（D6、D19）。E2E のハーネス、スクリプト、`init` は token を持たない。`init` は `op` を呼ばない。
- **参照（`op://`）は secret ではない**が、vault と item の名前を含み、このリポジトリは公開する予定なので、コミット、PR、コメント、記録に書かない。参照はリポジトリの外のファイルにだけ置く（§3.3）。`hub.log` の `detail` に参照が出うる（D39）ので、生の `hub.log` を貼らない（§3.10）。`.worktreeinclude` に参照だけの設定を載せることは README §14.2 が許すが【読んだ】、E2E は使わない（リポジトリの外に置くので要らない）。
- hub と relay が自分で書くものの決まり（CLAUDE.md、D34、D71、D73）は、M4 の変更でも同じ。`init` の誤りの文も、外の package の誤りは固定の分類と型の名前だけにする。
- E2E のハーネスが残す記録は、許した欄だけから組み立てる（§3.10）。relay の stderr と生の `hub.log` は、記録に取り込まない。テストの失敗の文にも、tool の答えの本文と誤りの文を入れない（状態の3桁と分類と固定の文だけ。念のための伏せる処理も掛ける）。
- **ダミーの token を本物の image に送る確かめは、外向きを止めた形（`--network none`）だけで行う**（test-doubles §2.3 のまま）。§4.3 の #38 は、この形。J1 の 1b の項目（#29〜#31、#57〜#59）のうち外向きを止められない形（`-p` が要るもの）は、本物の PAT に替えるか、行わない（J1）。#17〜#28 の `-p` が要る形は、ほかの回に回さず、`golang:1.26.11` に替えるか未実施にする（§4.4）。
- E2E が write するのは E2E リポジトリの issue と PR だけ。`owner/repo` はハーネスの定数で、ほかの出どころから取らない（§3.4）。PAT の範囲もそのリポジトリだけ（README §14.4）だが、PAT を誤って選んでも対象が広がらないことは、PAT の範囲でなく、ハーネスの定数で保つ。merge しない。allowlist の外の確かめ（§3.6）は、存在しない PR の番号で、断られることを見るだけ（断られなければ、その場で止まる）。閉じるのは、記録に保存した、終わった run の印と完全に同じ印を持つものだけ（§3.9）。

## 9. テスト（(A)）

- `internal/preset`、`init`: §2.4。
- `internal/e2e` の tag のないもの: 門（`gate_test.go`。§3.2）、参照のファイルの読み（元の名前が symlink なら `O_NOFOLLOW` で断られる、開いた fd の上で通常のファイル・持ち主・mode を見る、このスクリプトの作業ツリーの中なら断る（ほかの worktree の中は検査しない。§3.3）、1行、形。誤りの文に参照が出ないこと）、socket のパスの長さが上限を超えるなら何も起動せずに止まること（§3.4 の 2）、TOML の書き出し（引用符と `\` を含む参照でも、`config.Parse` で読み直した値が元と同じ。§3.3）、解決先の確かめ（確かめたパスと違う実体なら止まる。op のモックと偽の `docker` の置き場所なら止まる。§3.2）、記録の組み立て（許した欄だけ。誤りの文に参照や token の形の語を入れても、記録に出ないこと。`github_pat_dummy` で始まるダミーで確かめる）、`tools/list` の答えとメソッドの表の照らし（記録した形の小さな fixture で）、`summary.tsv` の形。
- **対象の固定と回収（偽物の tool の答えで）:** 掃き出しの選び方（記録に保存した、終わった run の印と完全に同じものだけを閉じる。記録にない印、終わりの行のない印、印のない `e2e` の issue、同じ head と base の印のない PR、fork の同名の head、別の base、リポジトリの欄のない答えが1つでもあれば、どれも閉じずに止まる。全部の候補を見てから最初の close をする）、検索の引数に `repo:` の絞りが必ず入ること、引数の `owner/repo` が定数だけから作られること、印を保存できなければ作らないこと、作成の答えを失ったときに印で番号を得ること（ちょうど1件でなければ止まる）、12 の失敗で PR をすぐ閉じること、回収の3つ（ラベル、closed、pending の review なし）のどれかを確かめられなければ「未回収」で 0 でない終了になること、閉じたがラベルのないものを記録から直せること、1a が合格でなければ（未実施を含む）write を1つもせずに止まること、組の中の依存で後ろの行が飛ぶこと、403 の読めない失敗を「権限の 403」にしないこと、run 全体の合否（§3.8）。tool の答えは、ハーネスの中の偽物（MCP の client の役の差し替え）で作り、GitHub には何も送らない。
- これらは、E2E のテストから呼ぶ関数を、tag のないファイルに置いて試す（tag のあるファイルは、呼び出しの順と本物の起動だけを持つ）。
- M3 の後の候補の直し（K3）: debug のログの行が、送り手のメソッドとパスをそのまま写さず、固定の分類だけを書くこと（既存の debug のログのテストを直す）。
- **E2E 本体は (A) では走らない**（§3.2）。`go vet -tags e2e` と lint は、`run.sh` の最初と、P2b のワーカーが `scripts/dev.sh go vet -tags e2e ./internal/e2e/...` で確かめる。`check` と CI には足さない（J3 の決定）。
- macOS: `init` の書き方（`os.Root`、親を1段ずつ開く、`O_NOFOLLOW`、link で置く）と、参照のファイルの開き方は、`scripts/test-darwin.sh` で走らせる（パスとプロセスに関わる変更。CLAUDE.md）。

## 10. 実装の PR の分け方

### 10.1 PR の表

(A) の PR を先にすべて出し、(B) と (C) の回は、その PR が main に入ってから行う（P6 と P7 だけが、回の後）。P3（`doctor` の起動試験）はない（J10 = T3 の決定。番号は詰めない）。

| PR | ブランチ（例） | 触るファイル | 依存 | 分類 | 完了の条件 |
|---|---|---|---|---|---|
| P1 | `m4-init-github` | `internal/preset/`（新規。`github.toml.example` を含む）、`internal/ops/init.go`、`internal/cli/cli.go` の `init` の振り分けと usage、それぞれのテスト | なし | (A) | §2.4 のテストと `check`、`test-darwin` が通る |
| P2a | `m4-e2e-core` | `internal/e2e/` の tag のないファイルだけ（書き込み先の定数、run の印、掃き出しの選び方、依存の組、記録の組み立て、参照のファイルの確かめ、TOML の書き出し、解決先の確かめ、`gate_test.go`）と、そのテスト。補うフォルダの一覧を共有にする小さな変更（§3.2。要るなら `internal/cli` か `internal/procenv`） | P1（`preset.Example` を使う）。J3、J5、J12、J13 の決定（そろった） | (A) | §9 の tag のないテスト（対象の固定と回収を、偽物の tool の答えで）と `gate_test.go` が、`check` と `test-darwin` で通る。GitHub にも本物の `op` にも届く道がない（tag のあるファイルがまだない） |
| P2b | `m4-e2e-run` | `internal/e2e/` の tag のあるファイル（呼ぶ順と、本物の起動）、`scripts/manual/e2e/run.sh`（新規。フラグの契約を持つ。`scripts/manual/e2e/` の持ち主は P2b） | P2a。J2、J7 の決定（そろった） | (A)。走らせるのは (B) S1 | `go vet -tags e2e` と lint が通る。tag つきのテスト用バイナリを、`dev` コンテナで印（`MCP_RELAY_E2E=1` とパスの環境変数）つきで実行すると、`op` がないので、何も起動せずに失敗する（§3.4 の 1 で止まる）。印がなければ skip する。PR の本文に、`run.sh` のフラグの一覧（§11.1 の名前）を書く |
| P4 | `m4-manual-steps` | `docs/manual-test.md`（#34 の host ごとの手順を含む）、`docs/test-doubles.md` §2.3（E2E の例外の1文）、`scripts/manual/` のうち `scripts/manual/e2e/` 以外の小さな補助（要るなら。K6 の host の確認のスクリプトの直し、K10 の helper の直し） | J1、J2、J4、J6、J8、J10、J11 の決定（§12 の頭の表）。P2b の `run.sh` のフラグの一覧。`CLAUDE.md` の例外の文（J1。オーケストレーターがユーザーの承認を得て入れる）が先に入っていること | (A)（文書） | §15 の変更が入る。S1〜S3 の手順が、前提、行うこと、承認すること、記録、戻し方の順で書かれている。`docs/test-doubles.md` と `CLAUDE.md` の決まりが食い違わない |
| P5 | `m4-m3-candidates` | K3 のログの直し（`internal/hub` の該当の箇所）、K7 の注（`docs/design/m1-hub.md`）、K9 の未来形（m1、m2 のメモ） | オーケストレーターの §0.7 の決め | (A) | `check`、`test-darwin` が通る |
| P6 | `m4-after-s1`（S1、S2 の結果しだいで 0〜数本） | `internal/secret`（D23 の切り替え、モックの fixture）、`internal/testutil/opmock`、`internal/testutil/fakedocker`、`docs/test-doubles.md` §6.5、placeholder の扱い（J11 の (b)） | S1、S2 の結果 | (A) | 直したものごとのテスト |
| P7 | `m4-docs-wrapup` | README（§14 の変更）、`docs/manual-test.md` の実測の欄、雛形の PAT の注記（J7 の結果で変われば） | S1〜S3 の結果、J4 の決定（F3 と (h2)）。P6 と、P6 の後の確かめ直し（P6 が雛形や `op` の扱いを変えたら、その分の S1 の行をやり直した結果）の後 | (A)（文書） | README §12 の M4 の完了の記録（J4 の形で） |

### 10.2 並びと並行

- 第1波（並行できる）: P1、P5。P2a は P1 の `preset.Example` の宣言（§2.2）に依るので、P1 と同時に書き始めてよいが、main に入れるのは P1 の後。
- 第2波: P2a の後に P2b。P4 は、P2b のフラグの一覧と、`CLAUDE.md` の例外の文の後（J の答えはそろった。§12 の頭の表）。
- S2 は P4（#38 と #17〜#28 の手順）の後。S1 は P1、P2a、P2b、P4 の後。回と PR の依存の全部は §11 の表。S3 は P1 の後（slapex の試しに `init` を使う）と、S1 の後（本物の PAT で tool が通ることを先に確かめる）。
- P6 は S1、S2 の後。P7 は、P6 と、その後の確かめ直しの後で、最後。
- P2b と P4 は、`run.sh` のフラグの名前で結びつく。フラグの契約と `scripts/manual/e2e/` は P2b が持ち（オーケストレーターの決め）、P2b の PR の本文に、フラグの一覧を書き、P4 はそれを引く。
- CI の workflow は、どの PR でも変えない（J3 の決定で、CI に `go vet -tags e2e` を足さない）。

## 11. 立ち会いの回

回は3つ。S1 と S2 は (B) で、ユーザーが Mac の前にいるときに行う。S3 は (C) で、ユーザーだけが行い、何回かに分けてよい（終わりの数日の日々の利用も S3 に含める）。どの回も、J2 の決定（L2）のとおり、ユーザーが自分の端末でスクリプトかコマンドを実行し、ワーカーは準備と、記録の読み取り、文書への写しを受け持つ。

- **どの (B)、(C) の項目も、ちょうど1つの回に入れる。** 任意の項目（#29、#30、#58 の2つ目）も、行う回を1つに決め、その回で行わなければ「行わなかった」と記録する（ほかの回に回さない。回すなら、ユーザーが決めて、この節を直す）。S1 の中の、PAT の権限の変更（§3.8）は、ユーザーだけが行える (C) の操作で、S1 の中で行う。
- **項目と回と PR の依存（この表が正。§0.8、§10.2 はこれに合わせる）:**

| 項目 | 回 | 前に main に入っている PR と、ほかの前提 |
|---|---|---|
| #1〜#16（端末と E2E の起動） | S1 | P1、P2a、P2b、P4。`CLAUDE.md` の J1 の例外 |
| E2E（§3.4〜§3.10）と追加の段（#52、#50、port の持ち主） | S1 | 同上 |
| #29〜#31 | S1（#29、#30 は任意） | 同上 |
| #57、#58 | S1（E2E の後。使い捨ての git の repo で、手順書 §6 のまま） | 同上と、K10 の helper の直し（P4） |
| `doctor` の起動試験 | 行わない（J10 = T3。M4 の後にあらためて決める） | - |
| #17〜#28、#32、#33、#38 | S2 | P4 |
| #34〜#37、#42〜#49、#59、slapex の試し、host の確かめ | S3 | P1、P4（#34 の手順、K6 の直し）。S1 が済んでいる |
| #51、#60、`idle_timeout` の材料 | S3（終わりの数日） | 同上 |
| #53〜#56 | 3つの回に数えない（M3 の手での確かめ。S1 の前提として、ユーザーが S1 の前に行う） | なし |
| #39、#40、#41 | なし（§0.8） | - |

### 11.1 S1: 1Password と E2E（(B)。見込み 1.5〜2 時間）

- **前提:** P1、P2a、P2b、P4 が main に入っている。`CLAUDE.md` に、J1 の例外の文が入っている（J1）。ユーザーが #53〜#56 を行い、その結果で K10 の helper の直しが済んでいる（#57 で使う。§0.8）。github-mcp-server の image（D13 の digest）が手元にある（`docker pull` は合意済み。ユーザーが行う）。v2.3.x の patch が出ていないことを、回の前にワーカーが確かめる（D13。J9）。E2E 用の PAT が README §14.4 の推奨の権限で作られ、1Password にある（ユーザー）。参照のファイルを、リポジトリの外に、0600 で置いてある（ユーザー。§3.3）。照合用の 1Password の item（手順書 §1 の準備）がある。
- **行うこと（順に）:**
  1. **パスの下見（何も実行しない）:** `run.sh --resolve-only --op-ref-file <path>`（§3.2 の 1、2）。hub が使うことになる PATH（補った後）で解決した `op` と `docker` の絶対パスが出るので、ユーザーが、それが自分の 1Password CLI と Docker の CLI であることを見る。違えば、ここで止める。この結果は、後の起動に引き継がない（4 の起動が、もう一度見せて `y` を待つ。§3.2 の 2）。
  2. `scripts/dev-doctor.sh --e2e`（本物の `op --version`。D18）を、1 で見たパスが先に来る PATH で実行する（§3.2 の最後の箇条）。
  3. 手順書 §1 の #1〜#12、#14、#15（端末。placeholder の参照の行（§15 の新しい行）も）。
  4. `scripts/manual/e2e/run.sh --op-ref-file <path>`（記録の型の1回目。§3.4〜§3.6、§3.8〜§3.10）。始めにパスを見せて `y` を待ち、そのパスを使う。#13、#16 はこの最初の起動で見る。追加の段（§3.7）は、この run の中で、作ったものの回収の後、hub の後片づけの前に行う: `--pause-for-port`（§4.2 の port の持ち主を `lsof` で見る）、`--wait-idle`（#52）、`--kill-upstream`（#50）。
  5. 権限の 403 の組があれば（§3.8。想定外の失敗では権限を変えない）: ユーザーが PAT の権限を変え（(C) の操作）、`run.sh --only <組>` で2回目（別の run。新しい一時の root、新しい hub、新しい承認。始めに、この run で行うことをもう一度確かめる）。
  6. **#57 と #58（E2E の後。手順書 §6 のまま）:** ユーザーが、リポジトリの外に使い捨てのフォルダを作って `git init` し、#57、#58 の定義を置いて、手順書 §6 の手順で行う（ふつうの `doctor` が「記録のコンテナ」を出せるので、手順書のとおり、控えた ID と照らしてから消す）。token は J1 の 1b の決定（(R)）のとおり本物の参照で、承認が出る。終わったら、手順書の後始末で hub とコンテナを止め、フォルダを消す。
  7. `doctor` の起動試験は行わない（J10 = T3）。
  8. 任意: #30（別の run。§3.7）と #29（ユーザーがその場で決める）。行わなければ、手順書の行に「行わなかった」と書く。
- **ユーザーが承認するもの:** 4 と 5 の起動ごとのパス（`y`）。1Password のダイアログ（#1〜#15 で 10 回前後、E2E の1回目で1回、2回目で1回、#50 で1回、#57 の使い捨ての repo で2回（最初の hub と、kill -9 の後の hub）、#30 で1回。数は【推測】）。E2E リポジトリへの write（4 と 5 の実行そのもの。run ごとに `y`）。PAT の権限の変更（5。ユーザーが GitHub の画面で行う）。
- **記録:** 手順書 §1 の実測の欄（文の形と終了コード。例の文は、固定の文の型に placeholder を入れて作る。§5.2）。`bin/e2e-records/<時刻>/` の `summary.tsv`、`run.txt`（§3.10。許した欄だけ）。#50、#52、#57、#58 の結果（数と分類と時間）。承認のダイアログの回数。
- **失敗したときの戻し方:** E2E が途中で止まったら、スクリプトの後片づけ（§3.9）が issue と PR を閉じる。回収を確かめられなかったものは「未回収」として印と番号が記録に残り、画面にも出るので、`run.sh --sweep-only`（記録から直すだけ。承認1回）を実行するか、GitHub の画面で直す（ラベルを付けて閉じる）。記録にない印、終わりの行のない印、印のないものが見つかって止まったときは、ユーザーがその番号を見て決める（E2E は閉じない。§3.9）。hub とコンテナは、同じスクリプトが `stop github --root <一時の repo root>` と、relay の終了、`hub.lock` が空いていること、`docker ps -aq --filter label=mcp-repo-relay.key=<key>` で確かめる（§3.9）。残ったら README §7 の「残った upstream」の手順で消し、一時のフォルダは §3.3 のとおり消す。PAT の権限を変えたまま終わらない（推奨に戻すか、推奨に入れるかを、その場で決める）。

### 11.2 S2: Docker の前提（(B)。`op` なし、E2E リポジトリなし。見込み 1 時間）

- **前提:** P4 が main に入っている。J1 の 1c、J6、J8 は決まった（(i)、E1、(iii)）。`golang:1.26.11` と github-mcp-server の image が手元にある。
- **行うこと:** 手順書 §2 の #17〜#28。§3 の #32、#33（Docker Desktop の列）。#38（§4.3 の順。本物を起動する前に、隔離の入れ物を作り、側車で外向きが止まっていることを3つとも確かめ、それから同じ namespace に本物を起動する）。`doctor` の起動試験は行わない（J10 = T3）。
- **ユーザーが承認するもの:** `dev` 以外のコンテナを動かすこと（回のはじめに、この回で動かす image と手順の一覧で1回。実行するのはユーザー。J1 の 1c、J2）。
- **記録:** 手順書 §2、§3 の実測の欄。#38 の結果（16 tool が返ったか、hub の行に持ち主の確認の失敗がないか）。
- **失敗したときの戻し方:** 手順書 §3 の「作ったコンテナは、終わったら消す」のとおり、`mrr-port-check` などの名前のコンテナを消す。#38 は、本物のコンテナ（`--rm`）、側車、隔離の入れ物の3つを消す。残れば `docker ps -a` で名前を見て消す。

### 11.3 S3: host とユーザーの確かめ（(C)。ユーザーだけ。何回かに分けてよい）

- **前提:** S1 が済んでいる（本物の PAT で tool が通る）。P1 と P4（#34 の host ごとの手順、K6 の直し）が main に入っている。`bin/mcp-repo-relay` を、ユーザーが決めた形で host から呼べる（PATH に置くか、host の設定に絶対パスを書いた、コミットしない設定。J4）。host の確認の、未測定の回（フラグの回など）を測るかを、回の前にユーザーに聞く（K6）。
- **行うこと:** §7.1 の表。slapex での試しは §7.2。
- **ユーザーが承認するもの:** 1Password（host から起動した最初の hub ごと）。host の trust と承認（host の画面）。
- **記録:** 手順書の各行の実測の欄。probe の結果は `docs/host-protocol-probe.md` の §6（観測の結果だけ。§7.1）。slapex の試しは、手順書の新しい節（§15）に、host ごとに「PR、issue、CI の read ができたか」（J4 の (h2)。host からは read だけで完了とする、と書く）だけを書く（slapex の中の名前は書かない）。
- **失敗したときの戻し方:** slapex の試しは、コミットしない設定で行うので、設定を消せば元に戻る。hub は `mcp-repo-relay stop github`。別のユーザーの回は、手順書 §4 の「後始末」。
- **終わりの数日（S3 の一部）:** ふだんどおり使い、#51、#60、`idle_timeout` の材料を集める（§6）。S1 の #50 の `respawns` は、#51 の材料の1つ。

## 12. 判断点

ユーザーに決めてもらった点。J1〜J13 は、2026-12-10 にユーザーが決めた（下の決定の表）。推奨と違う答えはない。J10 は推奨を付けていなかった問いで、T3（M4 では作らない）に決まったので、本文（§0、§1.1、§3.7、§3.9、§6.2、§8〜§11、§13〜§16）を T3 に合わせた。下の問いの一覧と §12.1 の案と比べの文は、経緯として残す（決まった案は、各 J の頭の「決定」の行）。

**決定の表**

| J | 決まったこと | 決めた人と日付 |
|---|---|---|
| J1 | 1a は (i)（S1 で、E2E 用の PAT で、外向きを止めずに）。1b は (R)（#29〜#31、#57、#58 は S1、#59 は S3 で、本物の PAT に替える。#59 の (W) は、S3 でユーザーが選んでもよい）。1c は (i)（手順書のまま。ユーザーが S2 で実行）。1d は、J10 が T3 なので、ない。`CLAUDE.md` の例外の文は、オーケストレーターが文面を提案し、ユーザーの承認を得て入れる（まだ入っていない。P4 と S1 はその後） | ユーザー。2026-12-10 |
| J2 | L2（ユーザーが自分の端末で実行する。実行が確認になる） | ユーザー。2026-12-10 |
| J3 | G2（build tag + 環境変数 + 専用のスクリプト）。CI には足さない | ユーザー。2026-12-10 |
| J4 | F3 と (h2)（ワーカーの側とユーザーの側を分けて記録。slapex はコミットしない設定で試すまで。slapex へのコミットは M5 の後。host からは read だけ）。マイルストーンの範囲の変更 | ユーザー。2026-12-10 |
| J5 | R3（リポジトリの外の、利用者が決めたファイル） | ユーザー。2026-12-10 |
| J6 | E1（image の中で、外向きを止めて） | ユーザー。2026-12-10 |
| J7 | V2。(r1)〜(r4) は、どれも通さない（README に「確かめていない経路」と書く） | ユーザー。2026-12-10 |
| J8 | (iii)（測らずに「Linux は未確認」と書く） | ユーザー。2026-12-10 |
| J9 | security の修正でなければ (i)（v2.3.0 のまま） | ユーザー。2026-12-10 |
| J10 | T3（M4 では作らない）。マイルストーンの範囲の変更。D79 の起動試験は、M4 の後（M5 の前後か v2）に、あらためて決める。メモは推奨を付けておらず、T3 はオーケストレーターの推奨をユーザーが選んだもの | ユーザー。2026-12-10 |
| J11 | (a) は (i)（host の設定は生成しない）。(b) は、S1 で本物の `op` の振る舞いを見てから（(i) か (iv)） | ユーザー。2026-12-10 |
| J12 | (q1)。権限では直せない 403、依存で飛ばした行、#31 の部分の確かめは、完了に数えず、そのまま書く | ユーザー。2026-12-10 |
| J13 | (k2) | ユーザー。2026-12-10 |

**問いの一覧**（決める前のもの。経緯として残す。1行ずつ。【決まり】は `CLAUDE.md` などの決まりを緩めるか変える案を含むもの、【範囲】はマイルストーンの範囲を変える案を含むもの。印は、推奨そのものがそれに当たるときは「推奨が」と添える）

- J1. 本物の image を、外向きを止めずに動かしてよいか（1a 本物の PAT の E2E、1b ダミーの token の項目、1c `golang` だけの項目、1d `doctor` の起動試験）。→ 推奨: 1a は (i) S1 で行う、1b は (R) 本物の PAT に替える（#59 は部分の確かめの (W) も可）、1c は (i) 手順書のまま、1d は (ii) S1 で。【決まり。推奨が: `CLAUDE.md` に外向きの例外の文が要る。範囲は S1 と、1b の #59 の S3】
- J2. E2E を誰が起動し、確認をどの単位で取るか。→ 推奨: L2（ユーザーが自分の端末で `run.sh` を実行し、実行が確認になる）。【決まり。L1、L3（主に、ワーカーが `dev` の外のコンテナを動かす）、U2 を採る場合だけ】
- J3. 本物に届く E2E の門をどう作るか。CI に `go vet -tags e2e` を足すか。→ 推奨: G2（build tag + 環境変数 + 専用のスクリプト）。CI には足さない。【決まり。G1 を採る場合だけ（D20 とぶつかる）】
- J4. M4 の完了をどう言うか。host からの確かめを read だけで完了とするか。→ 推奨: F3（ワーカーの側とユーザーの側に分け、slapex は worktree でコミットせずに試す）と (h2)（host からは read だけ）。【範囲。推奨が】
- J5. `op://` の参照をどこに置くか。→ 推奨: R3（リポジトリの外の、利用者が決めたファイル）。
- J6. 本物の github-mcp-server を exec で確かめるか（#38）。→ 推奨: E1（image の中で、外向きを止めて）。macOS の本物は未確認のまま残る。【範囲。E2 を採る場合だけ（README §12 の M4 の箇条を省く）】
- J7. PAT の権限をどう確かめ、どの経路を通さずにおくか。→ 推奨: V2（記録の型で、403 の組だけ走らせ直す）。親つきの作成、reaction、reviewers、artifact と失敗した job の経路は、どれも通さない（どれも、メソッドの中の任意の引数か経路で、メソッドそのものは呼ぶ）。【範囲。必須のメソッドそのものを、未実施のまま合格と数える場合だけ（推奨は当たらない）】
- J8. #32、#33 の Linux の列を測るか。→ 推奨: (iii) 測らずに「Linux は未確認」と書く。
- J9. v2.3.x の patch が出ていたらどうするか。→ 推奨: security の修正でなければ v2.3.0 のまま。
- J10. `doctor` の起動試験を M4 で作るか、作るならどの形か。→ 推奨は付けない（手間の見積もりの後、T1（回収つき）と T3（M4 では作らない）を比べてユーザーが決める）。T1 なら、`--root` を足さず、S1 の #57、#58 の使い捨ての git の repo で試す (b) を推奨。T1 は D93 を `doctor` に広げる判断を伴う。【範囲。T3 を採る場合】【決まり。T1 を採る場合（README §10 の D93 を広げる）】
- J11. `init` が host の設定を生成するか。placeholder をどう扱うか。→ 推奨: 生成しない。placeholder は S1 で本物の `op` の振る舞いを見てから（(i) か (iv)）。【範囲。(a) で (ii)（README §9 の v2 を M4 に移す）を採る場合】
- ほかに、ユーザーの確認が要る変更を伴う案（決まりやマイルストーンの範囲は変えない）: J3 の付け足しで CI に足す案（CI の workflow の変更）、J8 の (i)（ホストへの導入）と (ii)（CI の workflow の変更）、J9 の (ii)（合意済みでない image の pull）、J7 の (r3) と (r4) の fixture の変更（E2E リポジトリの設定と `main` の変更）、J6 の E3（D13 を覆す）。
- J12. 権限の 403 で走らせ直して通った組を、合格と数えるか。権限では直せない 403、依存で飛ばした行、#31 の部分の確かめを、完了に数えるか。→ 推奨: (q1) 合格とし、足した権限を推奨に入れる。後の3つは、数えずに未確認か部分として書く。【範囲。未実施の行か、権限では直せない 403 か、#31 の部分の確かめを、完了に数える案を採る場合】
- J13. 回収の記録をどこまで残すか（新）。→ 推奨: (k2) 印、番号、閉じたか、各段の時刻、後始末の分類。

1回目の直しで変えた判断点: J1（決まりの変更と #59 の (W)、遮断の確かめ）、J2（決まりの変更）、J3（「唯一」の直しと、保証の範囲）、J4（(h1)/(h2) の付け足し、F2 の定義）、J5（一時の TOML と生のログを含めた比べ）、J6（macOS の未確認）、J7（経路を4つに分けた）、J10（作り直し、推奨を外した）、J11（(iv) を足した）、J12、J13（新）。

2回目の直しで変えた判断点: J1（(W) を部分の確かめに、例外の範囲に S3 の #59、1d に P3 の前提と、T2 では当たらないこと）、J2（印の中身）、J3（G1 の印）、J6（E2 の印）、J7（印。任意の引数の省略は範囲の変更でない）、J9（【推測】）、J10（D93、`args`、T2 の手間、付け足しの推奨を (b) に）、J12（権限の 403 の言い方、受け入れへの影響）。

### 12.1 判断点

#### J1. 本物のコンテナと外向きの通信

**決定（2026-12-10。ユーザー）: 推奨どおり。** 1a は (i)、1b は (R)（#59 の (W) は、S3 でユーザーが選んでもよい）、1c は (i)、1d はない（J10 = T3）。`CLAUDE.md` の例外の文は、オーケストレーターが文面を提案し、ユーザーの承認を得て入れる（まだ入っていない）。

ぶつかるもの: ワーカーの決まり（`dev` 以外のコンテナを動かさない）と、test-doubles §2.3（本物の image に何かを送るときは外向きを止める）。§2.3 の止め方（`--network none`、`--internal`）は `-p` と両立しない【読んだ: 手順書 §3 の「決まり」、test-doubles §2.3】。hub は `--network` を足す口を持たない（D24）。3つに分ける。

- **1a. 本物の PAT の E2E。** 外向きは目的そのもの（GitHub API に届くことを確かめる）。
  - 案: (i) S1 でだけ、ユーザーの立ち会いのもとで、D13 の digest の image を、hub から（`-p 127.0.0.1::8082`）、外向きを止めずに動かす。送る token は E2E 用の PAT（範囲は E2E リポジトリだけ）。(ii) 行わない（README §12 の M4 が成り立たない）。
  - **推奨は (i)。** README §12 が求めている確かめそのもの。§2.3 の決まりはダミーの token のためのもので、E2E はその外にある、と test-doubles §2.3 に1文足す（P4）。
  - **決まりの変更が要る:** 推奨を採ると、`CLAUDE.md` の「テストの書き方の制約」の、本物の upstream に送るときは外向きを止める、という文（と、`dev` 以外のコンテナを動かさない、というワーカーの決まりの読み方）に、「ユーザーが立ち会う S1 の E2E は例外」の文を足す必要がある。`docs/test-doubles.md` だけを直すと、2つの決まりが食い違う。文面はオーケストレーターが提案し、ユーザーの承認を得て入れる（このメモと、P の作者は `CLAUDE.md` を触らない）。P4 と S1 は、その文が入った後（§10.1、§11.1）。
- **1b. ダミーの token で本物の image を動かす項目**（#29〜#31、#57〜#59。手順書は「止め方が決まるまで行わない」）。
  - 案: (R) 本物の PAT に替え、S1（#29〜#31、#57、#58）と S3（#59）で行う。外向きは 1a と同じ扱い。承認が増える（§11.1）。(D) ダミーの token のまま、外向きを止めずに行い、`initialize` と `tools/list` だけを送る（`github_pat_` で始まる値は scope の取得を起こさない【読んだ: README §11-1】。tool は呼ばない）。#59 の「tool が使える」は確かめられない。外に何も出ないことは、確かめられない【推測】。(N) Mac の外向きそのもの（Wi-Fi など）を、その間だけ切る。Docker Desktop の外向きも止まるはずだが【推測】、Mac のほかの作業も止まる。止まったことの確かめは、側車で test-doubles §2.3 の3つ（経路、IPv6、接続の失敗の exit 7）を見る。`curl` が届かないことだけでは、遮断の証拠にしない（名前の解決の失敗や timeout でも届かない）。(W) #59 だけは、token を送らない形にする: gms の docker の定義から `[inject.headers]` を外す（token を持たない）。**確かめられるのは、補った PATH の `docker` でコンテナが起動し、認証の要らない ready の確かめが通るところまで**の、部分の確かめ。gms は `Authorization` のない `POST` に 401 を返す【読んだ: 調査メモ §3.1 の表（実測）】ので、`initialize` と `tools/list` は通らない。#59 の「tool が使える」は確かめられない。token のない起動で gms が外に何かを送るかは【推測】（§16.3）。(S) 行わない。手順書の行を「行わない」にする。
  - **推奨は (R)。** ダミーの token を外に出しうる形を作らずに済み、確かめたいこと（残るコンテナ、`stop` の時間、GUI の PATH）は token の種類に依らない。承認が数回増えるのが引き換え。#59 は、(R) で本物の `op` の承認と外向きの例外を S3 に足したくなければ、部分の確かめの (W) でもよい（ユーザーが選ぶ）。**#59 は、(R) でも (W) でも、本物の image を外向きを止めずに S3 で動かすので、1a の `CLAUDE.md` の例外の文は、S1 だけでなく、S3 の #59 にも及ぶ形にする**（(W) なら、送る token はない）。いまの手順書の #29〜#31、#57〜#59 は本物の `op` を使わない形なので、(R) を採ると、手順が変わる（P4）。
- **1c. `golang:1.26.11` だけの項目**（#17〜#28、#32、#33。token なし、gms の image なし）。
  - 案: (i) 手順書 §3 の「決まり」のまま進めてよい（外向きは止まっていないが、送るものがない）。ユーザーが S2 で実行する。(ii) (i) に加えて、ワーカーが S2 の回の間だけ、この一覧のコマンドを走らせてよい（ユーザーの確認は回のはじめに1回）。(iii) 行わない。
  - **推奨は (i)。** 手順書 §3 が「M4 でユーザーが決める」とした点に、そのまま答える形。ワーカーに `dev` 以外のコンテナを動かさせる例外は作らない（J2 と同じ理由）。
- **1d. `doctor <name> --start` を本物の image で1回**（**J10 = T3 に決まったので、この項はない。** 下は決める前の文）（§6.2。J10 が T1 のとき。T3 なら、この項はない。T2 は secret を解決するので、この項の読み（token を送らない）が当たらない。T2 を採ったら、形と回を、そのときに書く）。token は送らず、要求は ready の `GET` だけ。`-p` が要るので外向きは止まらない。github-mcp-server が要求のない起動で外に何かを送るかは【推測】（§16.3）。
  - 案: (i) S2 で、このまま行う（外に出うるのは、token のない起動の通信だけ。P3 が S2 の前に main に入っていること）。(ii) S1 に回す（1a と同じ、本物の PAT を扱う回の中で行う。場所は J10 の付け足しの (a) か (b)。起動試験そのものは token を使わない）。(iii) 本物の image では行わず、偽の `docker` のテストだけにする。行う回は §11 の表。
  - **推奨は (ii)。** 外向きを止めない本物の image の起動を、1a で許す回（S1）にまとめ、S2 は token も外向きも関わらない回のままにする。

#### J2. だれが E2E を起動するか、確認の単位

**決定（2026-12-10。ユーザー）: L2。** ユーザーが自分の端末で実行し、実行が確認になる。

- 案: (L1) ワーカーが、毎回ユーザーの確認を得てから実行する。(L2) ユーザーが自分の端末で `scripts/manual/e2e/run.sh` を実行する。ワーカーは準備と、記録の読み取りと、文書への写しを受け持つ。(L3) ワーカーが、立ち会いの回の間だけ、回のはじめに確認した一覧のコマンドを実行する。
- 確認の単位: (U1) 1回の実行ごと（CLAUDE.md の文のとおり）。(U2) 立ち会いの回ごと（回のはじめに、行う一覧を見せて1回）。
- 比べ: L1 はワーカーのツールの決まり（本物の `op` を呼ばない、`dev` 以外のコンテナを動かさない）に例外を作る。承認のダイアログはどのみちユーザーの画面に出る。L3 は L1 と同じ例外を、回の中に限る形。L2 は例外を作らず、ワーカーが本物に届く道がない。L2 の引き換えは、ユーザーの手間（コマンドを打つ、記録を渡す）。
- **決まりの変更が要るもの:** 本物の `op` を呼ぶ操作は、いまの決まりでも、ユーザーの確認を得れば行える（毎回の確認）。L1 と L3 の変更点は、主に、ワーカーが `dev` の外のコンテナ（本物の image）を動かすことで、`CLAUDE.md` のその決まりの変更を要る。U2（回ごとに1回の確認）は、`CLAUDE.md` の「本物の `op` を呼ぶ操作と、E2E リポジトリへの write は、確認が要る」を、操作ごとの確認と読む今の運用の変更を要る。どちらも、採るならオーケストレーターが文面を提案し、ユーザーが承認する。L2 と U1 は、決まりを変えない。
- **推奨は L2。確認の単位は、ユーザーが実行すること自体が確認になる**（`run.sh` は、何をするか（E2E リポジトリへの write、本物の `op` の承認、本物のコンテナ）を最初に出し、`y` を待つ）。回の一覧（§11）は、前もってユーザーに見せる。`scripts/dev-doctor.sh --e2e` も、S1 の始めにユーザーが実行する（D18 のまま）。

#### J3. 門と、D20 の守りとの共存

**決定（2026-12-10。ユーザー）: G2。CI には足さない。**

通常の `go test`、`scripts/dev.sh check`、CI、`scripts/test-darwin.sh` は、何が起きても本物の `op` に届いてはいけない（D20）。とくに `test-darwin` は、全 package のテスト用バイナリを、本物の `op` がある Mac で実行する。各案を「印が漏れたとき、`test-darwin` から本物に届くか」で比べる。

| 案 | 形 | 印が漏れたとき | 引き換え |
|---|---|---|---|
| G1 | 環境変数だけ（tag なし。`MCP_RELAY_E2E=1` がなければ skip） | 利用者のシェルに印が残っていると、`test-darwin` が E2E を走らせ、本物の `op` と E2E リポジトリへの write に届く（D20 の「通常のテストは本物の `op` に届かない」とぶつかる。採るなら決まりの変更） | いちばん簡単。vet と lint が通常どおり見る |
| G2 | `e2e` の build tag + 環境変数 + 専用のスクリプト（§3.2） | 届かない（tag がなければコンパイルされない【実測】） | vet と lint が tag のファイルを見ない。`run.sh` の中で `-tags e2e` の vet と lint を掛ける。`check` と CI に足すなら CI の変更（ユーザーの確認） |
| G3 | テストでない別のプログラム（`tools/` の下）+ スクリプト | 届かない（`go test` の外） | README §12、§14.4 の「`go test` では skip」の言い方から離れる。テストの道具（`t.Cleanup` など）を自分で書く |
| G4 | G1 + 回ごとの印（スクリプトが一時のファイルに乱数を書き、環境変数と一致したときだけ動く） | 残った環境変数だけでは動かない | `test-darwin` の中で E2E のコードがコンパイルされ、関数としては存在する |

- **推奨は G2。** 漏れても届かない案は G2 と G3 で、そのうち README の「環境変数で明示的に有効にしたときだけ動き、CI と通常の `go test` では skip」も満たすのは G2（tag がない走りではコンパイルされないので、skip より強い。README の言い方を「コンパイルもされない」に直す案は §14）。
- G2 で保証できるのは、**通常の走り（`go test`、`check`、CI、`test-darwin`）が届かないこと**まで。`run.sh` だけが走らせる、は決まりで、強制ではない（tag つきのテスト用バイナリと、要る環境変数を手で与えれば、同じ入口に届く。§3.2）。`gate_test.go` のファイルの名前と直接の import の検査は、間接の呼び出しまでは示さない。
- 付け足し（任意）: `scripts/dev.sh check` と CI に `go vet -tags e2e ./internal/e2e/...` を足すか。足すと、tag のファイルの壊れに、E2E を走らせる前に気づける。CI の workflow の変更になるので、ユーザーの確認が要る。**推奨は足さない**（`run.sh` の最初と、P2b のワーカーが掛ける。tag のファイルは `internal/e2e` だけで、変える人も限られる）。
- D20 との関係: E2E は、D19 で決めた「本物の `op` で読む」の自動の確かめの場所（ほかは手での確かめ）で、D20 の例外ではなく、D20 の外（通常のテストでない）に置く。ハーネスは逆向きの確かめ（モックでないこと）を行う（§3.2）。README §10 に、この形を新しい D として足す（§14）。

#### J4. 完了の言い方

**決定（2026-12-10。ユーザー）: F3 と (h2)。マイルストーンの範囲の変更として決めた。** ワーカーの側とユーザーの側を分けて記録する。slapex はコミットしない設定で試すまでで、slapex へのコミットは M5 の後。host からは read だけ。README への入れ方は §14。

README §12 の M4 の完了条件は、slapex の置き換えと、host ごとの確かめを含む。どちらもワーカーにはできない。README §13 は、移行を「M4 と M5 の後」とし、README §12 と食い違う。

- 案: (F1) README のまま。ユーザーの (C) の結果がそろうまで M4 は終わらない。slapex の置き換えは M5 の前に、PATH に置いた `bin/mcp-repo-relay` で行い、slapex にコミットする。(F2) 2つに分けて記録する。「M4（ワーカーの側）」は P1〜P6 と S1、S2 が済んだとき（P7 は S3 の結果を写すので、ワーカーの側の完了に含めない）。「M4（ユーザーの側）」は S3 の結果がそろい、P7 がそれを写したとき。M4 の完了は、両方がそろったときにユーザーが言う。(F3) F2 に加えて、完了条件の「slapex で置き換え」を「slapex の worktree で、コミットしない設定で試し、各 host から操作できる」に改め、slapex へのコミットは README §13 のとおり M5 の後にする。
- **推奨は F3。** README §12 と §13 の食い違いが消え、M5 の前にホストへのインストールや slapex へのコミットを求めない。何が済んだかを、ワーカーとユーザーの側で分けて書ける。マイルストーンの範囲の変更なので、ユーザーの決定が要る。
- 付け足し（F2、F3 のとき）: host ごとの確かめを、何で完了とするか。案: (h1) README §12 のとおり、各 host から PR と issue の操作（write を含む。相手は E2E リポジトリで、`e2e` ラベルと close の決まりを守る）と CI の read。(h2) 各 host からは read だけ（write の通り方は S1 の E2E で確かめ済み、として、host からの write は省く）。**推奨は (h2)**: host の違いは relay の起動と中継に出るもので、tool の種類には依らない見込み【推測】。host から E2E リポジトリに write すると、印と掃き出しの仕組み（§3.5、§3.9）の外の write になる。(h2) は README §12 の完了条件を狭めるので、F3 と同じく、マイルストーンの範囲の変更。

#### J5. `op://` の参照の置き場所（README §11-9）

**決定（2026-12-10。ユーザー）: R3。**

- 案: (R1) リポジトリの中の、`.gitignore` した設定（例: `.config/mcp-repo-relay/` の下）。worktree には `.worktreeinclude` で写す（README §14.2 が許す）。(R2) 環境変数に参照の文字列を置く。(R3) リポジトリの外の、利用者が決めたファイル（パスを `run.sh` の引数で渡す）。(R4) 実行のたびに端末で入力する。
- 比べ: R1 は、`.gitignore` の書き漏れでコミットされうる（いまの `.gitignore` に `.config/mcp-repo-relay/` の行はない【読んだ】）。worktree ごとに写す手間もある。R2 は、シェルの設定に置くと、すべてのプロセスに見える（参照は secret ではないが、vault と item の名前を含む）。G1 の印と同じく、残りやすい。R3 は、リポジトリにも環境にも入らない。R4 は、置き場所がないが、打ち間違いと毎回の手間がある。
- 参照が置かれる場所は、元の置き場所のほかに2つある。どの案でも、ハーネスが一時の root に書く TOML（`[secrets]` に参照が入る）と、hub の生のログ（`op` の失敗の `detail` に、参照の一部が出うる。§3.10）。どちらも一時のフォルダ（0700、リポジトリの外）の中だけにあり、ふつうの終わりでは消える。**異常な終わり（SIGKILL、2回目の Ctrl-C）では残る**（§3.3 の「残るもの」と消し方）。この2つは案によって変わらないので、比べは元の置き場所の差だけになる。R1 は、残った一時のフォルダのほかに、リポジトリの中にも置き場所がある。R3 と R4 は、リポジトリの中に何も置かない。
- **推奨は R3**（§3.3）。

#### J6. 本物の github-mcp-server を exec で確かめるか（#38。D13、D59）

**決定（2026-12-10。ユーザー）: E1。**

- 案: (E1) image の中で linux の relay と hub を動かし、`--network none` で確かめる（§4.3）。(E2) 確かめない。README に「本物の github-mcp-server の exec は未確認。exec の確認は偽 upstream で確かめた」と書く。(E3) ホストにバイナリを入れる（D13 を変える）。
- **推奨は E1。** D13 とぶつからず、token を外に出さず、手間は S2 の中の1項目。確かめられるのは Linux の確認だけ、という限定を README に書く。**macOS の上の本物の github-mcp-server を exec で動かすことは、E1 でも未確認のまま残る**（macOS の持ち主の確認は、偽 upstream で確かめたもの）。E3 は、D13 を覆すので勧めない。E2 は、README §12 の M4 の箇条（本物の github-mcp-server の exec の確かめ）を省くので、範囲の変更（ユーザーの決定が要る）。

#### J7. PAT の権限の確かめ方

**決定（2026-12-10。ユーザー）: V2。(r1)〜(r4) は、どれも通さない**（README に「確かめていない経路」と書く。§14）。

- 案（実装の PR の P1〜P7 と紛れないよう、V1〜V3 と呼ぶ）: (V1) 403 を失敗にする。ユーザーが権限を足し、全体を走らせ直す（回が増えうる）。(V2) 記録の型。403 を表に残して続け、同じ回のうちに、権限を変えて 403 の組だけを走らせ直す（§3.8。行でなく依存の組で）。(V3) 権限の違う PAT を2つ用意して比べる（1Password の item と参照が増える）。
- **推奨は V2。** 1回の立ち会いで表が埋まる。権限を変えるのはユーザーだけ（GitHub の設定の変更）。
- 付け足し: README §12 は「各 tool とメソッド」の通り方を求める。下の4つは、どれも tool かメソッドの中の任意の引数か経路で、tool とメソッドそのもの（`issue_write` の `create`、`add_issue_comment`、`create_pull_request`、`actions_get` の `download_workflow_run_artifact`、`get_job_logs`）は §3.5 の行で呼ぶ。省いても、ただちに範囲の変更ではない。**範囲の変更になるのは、必須のメソッドそのものを、未実施のまま合格と数える場合**（§3.8 では、未実施の行は合格の行に数えない。受け入れに数えるかは J12）。このメモが通さない経路は4つあり、別々に選べる。
  - (r1) `issue_write` の親つきの `create`（sub-issue。issue が1つ増える）。案: 呼ぶ / 呼ばない。
  - (r2) `add_issue_comment` の `reaction`。案: 呼ぶ / 呼ばない。
  - (r3) `create_pull_request` の `reviewers`（`POST .../requested_reviewers` の経路。調査メモ §5 に実測がある【読んだ】）。自分の PR に自分を reviewer に頼むことは GitHub が断る見込み【推測】ので、通すには別の利用者か team が要る。案: 呼ばない（調査メモの実測に任せる）/ 別の利用者を collaborator に足して呼ぶ（E2E リポジトリの設定の変更で、ユーザーだけが行える）。
  - (r4) artifact の 302（`download_workflow_run_artifact`）と、失敗した job の log（`get_job_logs`）。E2E リポジトリに artifact と失敗した job がない見込み【推測。§3.5 の 5 と 4 が実行のときに確かめる】。そのときの 404 と「なし」は、表が期待した結果（§3.8 の「期待した拒否」）で、メソッドそのものは呼んでいる。302 の経路と失敗した job の log の経路は通っていないので、合格の経路には数えず、欠けとして記録する（§16.2）。案: このまま / fixture を変える（ユーザーが E2E リポジトリに artifact を出す workflow と、失敗する job を足す。E2E からは足せない。`main` を変えるのはユーザーだけ）。
  - **推奨は、4つとも「呼ばない、変えない」。** README に「確かめていない経路」として書く。通る経路の種類（REST、GraphQL、302 の扱い）は、ほかの行と調査メモの実測で確かめられている。(r1)、(r2) は、issue の組の中で数行増えるだけなので、ユーザーが望めば足しやすい。
  - 保護 branch（`main` の保護など）を E2E リポジトリに入れて、merge が断られることを確かめる案は、ここで選ばない。E2E リポジトリの方針の判断（設定の変更）で、この J の範囲の外。

#### J8. #32、#33 の Linux の列

**決定（2026-12-10。ユーザー）: (iii)。**

- 案（手順書 §3 のまま）: (i) Linux の VM（ホストへの導入）。(ii) 手で起動する GitHub Actions の workflow（CI の workflow の変更。private のリポジトリでは Actions の分が課金に数えられうる【推測】）。(iii) 行わずに、README §7 に「Linux は未確認」と書く。
- **推奨は (iii)。** 主に使うのは macOS の Docker Desktop で、Linux の利用者が出てきたときに確かめれば足りる。(i)、(ii) は、どちらもユーザーの確認が要る変更を伴う。

#### J9. v2.3.x の patch

**決定（2026-12-10。ユーザー）: security の修正でなければ (i)。**

- 2026-12-10 の時点で、v2.3.0 より新しい release はない見込み【推測。github-mcp-server の release の一覧の、外の要約だけによる】。S1 の前に、もう一度確かめる（D13）。
- 出ていたときの案: (i) v2.3.0 のまま E2E を行う。(ii) 上げて、調査メモ §3、§5 の実測をやり直してから E2E（新しい digest の pull は合意済みでないので、ユーザーの確認が要る）。
- **推奨は、security の修正でなければ (i)。** E2E の結果は v2.3.0 のもので、上げるのは別の作業にする。

#### J10. `doctor` の起動試験（D79）

**決定（2026-12-10。ユーザー）: T3（M4 では作らない）。マイルストーンの範囲の変更として決めた。** D79 の起動試験は、M4 の後（M5 の前後か v2）に、あらためて決める。このメモは推奨を付けておらず、T3 は、オーケストレーターの推奨をユーザーが選んだもの。P3 はない。§6.2 の T1 の形と手間の見積もりは、そのときの材料として残す（§16.4）。下の付け足し（(a)、(b)）と J1 の 1d は、T3 なので、ない。

D79 は、`doctor` を起動を伴わない確かめだけにし、README §12 の M4 は、起動試験を「起動と後始末の契約と、承認の扱いを決めてから」とした【読んだ: README §10 の D79、§12 の M4】。起動試験は、upstream（exec の子、docker のコンテナ）を作るので、試験の途中で `doctor` が死んだときに、だれがそれを見つけて回収するか（持ち主と回収の契約）を決めないと、M3 で塞いだ「記録のない残り」を、`doctor` 自身が作りうる。

- 案:
  - (T1) `mcp-repo-relay doctor <name> --start`。upstream だけを起動し、secret を解決しない。**hub と同じ lock と記録の道に乗る**（§6.2: hub が動いていれば断る、`meta.json` に `pending` → `running` → `none` を書く、中断では回収して `none`、SIGKILL の残りは次の hub か `doctor` が M3 の道で `leftovers` に引き継ぐ、試験の印の label、手での回収。止まったことを確かめられない記録は残し、自動では signal を送らない）。`[inject.env]` に secret を使う upstream は断る（`args` の secret は config がすでに断る）。D93（記録を書くのは relay が結びつけた hub だけ）を `doctor` に広げる判断を伴う。
  - (T2) hub まで起動し、secret も解決する（承認が出る）。記録と回収は hub そのものに任せられるが、relay の起動とほとんど同じで、`doctor` の「起動しない」とのちがいが大きい。
  - (T3) M4 では作らない。D79 の起動試験を、M5 か v2 に送る。それまでの起動の確かめは、E2E（S1）と、ふだんの relay の起動（失敗すれば hub の記録と `doctor` の行に出る）に任せる。
- 手間（§6.2 の表。【推測】）:
  - T1: `internal/hub` の非公開の起動の組み立て（`prepare`、`execSpec`、`dockerSpec`、`expandArgs`、`expandEnv`、`containerName`、`containerLabels`）を共有にする変更と、lock と記録の道の呼び出し（記録の調停の `internal/cli/hub.go` の非公開の `hubRecords` を共有にする変更と、D93 を広げる判断）、signal と回収、CLI（`--start`、要れば `--root`）、偽物でのテストの全部と、darwin での実行と `--race`。M3 の1つの PR と同じくらいか、それより大きい。P3 として、P1 の後に順に入る（§10）。
  - T2: hub の起動の道をそのまま使えるが、まだ数えていない手間がある: すでに動いている hub を使い回さず、止めもしない持ち主の扱い（試験の hub と、ふだんの hub の区別）、承認を拒否されたときの終わり方、中断の後の回収。これらを含めると、T1 より小さいとは言えない【推測】。また `doctor` が承認を出すことになり、D79 の「`doctor` は起動しない」の書き直しが大きい。T2 を採れば、実装は P3 に入り、形と、本物の image で試す回（secret を解決するので、1d の読みは当たらない）は、そのときに §6.2 と §11 に書く。
  - T3: M4 の手間はない。README §12 の M4 の範囲と D79 の「M4」を変える（文書の直し）。
- 比べ: T1 は承認が出ず、image、port、ready、後始末の不具合を見つけられる。token が要る不具合（ヘッダ、権限）は見つからない。その確かめは、E2E が本物の PAT で行う。T1 で見つけられる不具合の多くは、S1 の E2E の起動でも見つかる（同じ image、同じ ready、同じ後始末）。T1 が足すのは、利用者が自分の定義を、承認なしで、いつでも試せることで、M4 の E2E の代わりではない。
- **推奨は付けない（ユーザーが決める）。** 手間で比べると T3 が小さく、M4 の確かめは E2E で足りる。利用者の道具として T1 を M4 に入れる価値は、ユーザーの好みに依る。**T3 はマイルストーンの範囲の変更**（D79 が M4 に送ったものを、さらに送る）なので、ユーザーの決定が要る。T1 を採るなら、README §8 の `doctor` の説明に「`--start` のときだけ upstream を起動する」と書き足し、README §10 に新しい D を足す（D79 を覆さず、D79 が M4 に送った起動試験の形と、持ち主と回収の契約を決める）。T3 を採るなら、§6.2 は M5 か v2 への申し送りとして §16.4 に移し、P3 はなくなる。
- 付け足し（T1 で、1d が (ii) のとき。**T3 に決まったので、ない。** 下は決める前の文）: S1 のどこで試すか。(a) `doctor` に `--root` を足し（P3 の手間に入る。README §8 を変える）、E2E の一時の root で、hub の後片づけの中で試す。(b) `--root` を足さず、S1 の中の #57、#58 のための使い捨ての git の repo で、#57、#58 の後に、ユーザーが手で試す（§6.2 の「repo root」、§11.1 の 7）。#57、#58 はふつうの `doctor` を使うので、`--root` は #57 のためには要らない。(a) が要るのは、起動試験を E2E の一時の root で行いたいときだけ。**推奨は (b)**（CLI を変えずに済み、同じ S1 の中で試せる）。
- `doctor` の残った個体（T1 で、試験の途中で死んだときの upstream）の見つけ方と回収は、T1 の契約の中に入れた（§6.2）。別の J にしない。

#### J11. `init` の範囲

**決定（2026-12-10。ユーザー）: (a) は (i)（host の設定は生成しない）。(b) は、S1 で本物の `op` の振る舞いを見てから（(i) か (iv)）。**

- (a) host の設定（`.mcp.json`、`.codex/config.toml`、`.cursor/mcp.json`）を生成するか。案: (i) 生成しない。README §5.1 を案内する（README §9 の v2 のまま）。(ii) 生成する（README §9 の v2 から M4 に移す）。**推奨は (i)**。host ごとの設定の形と、既存の設定への書き足し方（上書きしない、合わせる）が、host の版で変わりうる。
- (b) 雛形の placeholder（`op://<VAULT>/<ITEM>/<FIELD>`）を、書き換えずに使ったとき。案: (i) そのまま。本物の `op` の誤りに任せる。(ii) hub が、`<` か `>` を含む参照を、`op` を呼ぶ前に断る（承認の前に止まる。ただし、`<` を名前に含む vault や item が使えなくなる）。(iii) placeholder を、`secret.OpProvider.Check` を通らない形（例: 部分が足りない形）に変える（README §5.2 の例も変わる）。(iv) hub が、雛形の placeholder と**完全に同じ文字列**の参照だけを、`op` を呼ぶ前に断る（ほかの参照には何も足さない。`<` を名前に含む vault や item も使える。雛形の文字列を変えたら、断る文字列も合わせる）。**推奨は、S1 で本物の `op` の振る舞いを見てから決める**（承認のダイアログの前に `op` が断るなら (i)、ダイアログが出るなら (iv)。(iv) は (ii) より狭く、(iii) と違って README §5.2 の例を変えない）。

#### J12. 403 を合格とする条件（§3.8）

**決定（2026-12-10。ユーザー）: (q1)。** 権限では直せない 403、依存で飛ばした行、#31 の部分の確かめは、完了に数えず、そのまま書く。

S1 の E2E は、誤りの文から 403 が読めたものを「権限の 403」として表に残し、ユーザーが PAT の権限を変えて、その組を走らせ直す（§3.8。想定外の失敗では権限を変えない）。走らせ直しで通った組を、M4 の完了の条件（README §12 の「各 tool とメソッドの通り方」）で合格と数えるかは、前もって決めておかないと、結果を読む人によって完了の判断が変わる。allowlist の tool は、README §14.4 の推奨の権限ですべて通る前提なので、推奨の権限での 403 は「推奨の権限が足りない」ことを示す。

- 案:
  - (q1) 走らせ直しで通れば、その組は合格。足した権限を README §14.4 と雛形の注記の推奨に入れる（P7）。推奨を変えたので、変えた後の推奨の権限で、もう一度その組を走らせた結果（S1 の中の 5 の2回目がそれに当たる）を記録とする。
  - (q2) (q1) に加えて、推奨を変えたら、全部の組を、変えた後の推奨の権限で走らせ直してから合格とする（権限を足したことで、ほかの組の結果が変わっていないことも見る）。承認と時間が増える。
  - (q3) 推奨の権限を変えない。走らせ直しで通った組は「推奨の権限では通らない」と README に書き、その tool かメソッドは、推奨の権限では使えないものとして扱う（合格には数えない）。
- **推奨は (q1)。** 権限は足すだけで、ほかの組の通り方を狭めないので、(q2) の全部のやり直しは要らない見込み【推測】。掃き出し、ラベル、回収に使う呼び出しの 403 も、権限の表に残す（目的と結果を別々に記録。§3.8）。回収の目的で失敗したものは、同時に回収の失敗で、PAT を直してから `--sweep-only` で回収し、記録する（§3.9）。
- **受け入れの条件への影響（同じ J で決める）:** 次の3つは、run を失敗にしないが、M4 の完了（README §12 の「各 tool とメソッドの通り方」）に数えるかで、完了の判断が変わる。案は、それぞれ「数える / 数えず、README に未確認として書く」。
  - 権限では直せない 403（Checks。§3.8）と、依存で飛ばした未実施の行。推奨: 数えず、未確認として書く（未実施を合格にすると、J7 の範囲の変更になる）。
  - #31 を、E2E の `stop` での部分の確かめで済んだとするか（§4.4。SIGINT と終了コード 0 は見ない）。推奨: 数えず、部分の確かめとして書く。SIGINT と終了コード 0 まで見たいなら、S1 で端末の前景の hub で #31 を行う（§0.8）。
  - 試しと回収の両方に使う呼び出しの、必須のメソッドの結果（§13）。推奨: ほかの行と同じく数える（権限の表に残すので、外さない）。

#### J13. 回収の記録をどこまで残すか（§3.9、§3.10）

**決定（2026-12-10。ユーザー）: (k2)。**

E2E の記録（`bin/e2e-records/`）は許した欄だけから組み立てる（§3.10）。回収（印の記録、掃き出し、閉じた番号、残ったもの）の記録を、どこまで残すかは、細部でなく、後から「E2E が作ったものが残っていないか」を確かめる手がかりの範囲の判断になる。

- 案: (k1) 最小: run の印、作った issue と PR の番号、閉じたかどうか（閉じた / 未回収）、掃き出しで閉じた番号。(k2) (k1) に加えて、各段の時刻と、hub とコンテナの後始末の結果（固定の分類）。(k3) (k2) に加えて、`hub.log` の WARN と ERROR の行の分類の数。
- **推奨は (k2)。** 回収の失敗を後から調べるのに、時刻と後始末の分類が要る。(k3) は §3.10 の「生のログを入れない」に近づくので勧めない（分類の数だけでも、どの分類を数えるかの決まりが増える）。記録はリポジトリの `bin/`（`.gitignore` 済み）の下に残り、コミットされない。

### 12.2 データを見てから決めること（いまは決めない）

| 何を | 材料 | 決める人 |
|---|---|---|
| token を注入する upstream に exec と docker のどちらを勧めるか（D74） | #32、#33（S2） | ユーザー |
| `hub.log` の回転（D78） | S1 の量、#60（S3 の終わりの数日） | ユーザー |
| `idle_timeout` の既定 | S3 の終わりの数日の利用 | ユーザー |
| 起動し直しの上限（D64） | #50、#51 | ユーザー |
| `SecretTimeout` 90 秒（D31） | #6 | ユーザー |
| `op` の補助のプロセスの扱い | #15 | ユーザー（残る場合だけ） |
| `WaitDelay`（`KillGrace` + 1 秒）を縮めるか（README §12 の M4） | #15（残らなかった場合も） | ユーザー（推奨は維持。§5.3） |
| PAT の推奨の権限 | §3.8 の表 | ユーザー |
| `docker_args` が要るか（D24） | E2E（S1） | ユーザー（要る場合だけ） |
| `ready_timeout` の既定（30 秒。M1 が見直すとしたもの。§0.3 の行） | #6 と、S1 の E2E の起動から ready までの時間（`run.txt` の時間の欄） | ユーザー（既定が足りない場合だけ） |
| `op inject` への切り替え | #12 | 決まっている（D23） |

### 12.3 オーケストレーターの決め

- 決まったこと（2026-12-10。オーケストレーター）: §0.7 の M3 の後の候補の扱い（K1〜K10）は、メモの提案のとおり。
- 決まったこと: `scripts/manual/e2e/` と `run.sh` のフラグの契約は P2b が持つ（オーケストレーターの決め。§10）。
- 残っていること: J1 の決定による `CLAUDE.md` の例外の文面（S1 と、#59 の S3）。オーケストレーターが提案し、ユーザーの承認を得て入れる（まだ入っていない。P4 と S1 は、その後）。J2 は L2 なので、決まりの変更は要らない。

## 13. 作者が決めた細部

合意済みの方針の範囲で、このメモが決めたもの。判断点（§12）とは分けた。変えたければ、レビューで指摘してほしい。

| 細部 | 決め | 理由 |
|---|---|---|
| `init` の上書き | しない。`--force` も足さない。違う中身なら終了コード 1 で「消してからもう一度」。同じ中身の通常のファイルなら 0（「already present」） | 利用者が直した雛形を消さない。フラグを増やさない（消すのは1つのコマンドで済む）。同時の2つの `init` も、後の方が 0 か 1 で終わる |
| `init` の書き方 | `os.Root` の中で、親を1段ずつ開いて固定し、一時の名前（`O_EXCL`）に書いて閉じ、`Root.Link` で最終の名前に置き、一時の名前を消す（§2.2） | 途中で止まっても、最終の名前に部分のファイルが残らない。link は、すでにある名前を上書きしない。repo root の外には書かない（書き込み先のフォルダは信頼する前提。§2.2） |
| `init` の終了コード | 運用コマンドの 0 / 1 / 2（D87）。書き込みの失敗（置く前）は 2 で、最終の名前にファイルを残さない。置いた後の失敗（一時の名前を消せない、案内を stdout に書けない）も 2 で、最終の名前のファイルは書けている、と stderr に出す（§2.1、§2.2） | 運用コマンドと同じ読み方にする |
| `init` の置き場所の symlink | 断る（`os.Root` の中の `Lstat`。最終の名前が symlink なら、指す先の中身が同じでも 1） | repo の外に書かない |
| `init` の `.gitignore` | 書かない。`git` を呼ばずに、固定の案内を1行出す（§2.1。`git check-ignore` の案は採らなかった案として §2.1 に残す） | README §8 の「案内する」のとおり。利用者のファイルを書き換えない。`init` が `git` の照会に依らず、fakegit を広げない |
| 雛形の注釈の言語 | 英語 | コードのコメントと同じ扱い（CLAUDE.md） |
| プリセットの持ち方 | `internal/preset` に `embed` で持つ | `init` と E2E（§3.3）が同じバイト列を使い、E2E が雛形そのものを確かめる |
| E2E の package の場所 | `internal/e2e` | テストだけの package。`internal/testutil` は代役の置き場で、本物を呼ぶものを置かない |
| E2E の環境変数の名前 | `MCP_RELAY_E2E`、`MCP_RELAY_E2E_OP_REF_FILE`、`MCP_RELAY_E2E_BIN`、`MCP_RELAY_E2E_RECORD`、`MCP_RELAY_E2E_OP_PATH`、`MCP_RELAY_E2E_DOCKER_PATH`（ユーザーが確かめた絶対パス。§3.2） | 以前の cloud の `MCP_RELAY_E2E_GITHUB_TOKEN` と同じ接頭辞。token と参照を入れる変数は作らない |
| 書き込み先 | ハーネスの定数（README §14.4 のリポジトリ）だけ。引数、環境変数、答えから取らない | PAT を誤って選んでも、触る相手が広がらない（§3.4） |
| relay の数 | 3本 | 1本が write の直列、2本が read の並列で、1つの hub の多重と「2つ目以降で承認が出ない」を同時に見られる最小の数 |
| `--root` を使う | 使う。relay、`stop`、`logs` の全部に同じ `--root` を渡す（どれも `git` を呼ばない）。`doctor` は、いまは `--root` を持たないので、E2E の一時の root では使わない | E2E に本物の `git` を混ぜず、別の root を選ばない。`git` の key は #47 で別に見る |
| 呼ばない引数の組み合わせ（J7 の決定で、(r1)〜(r4) は通さない） | `issue_write` の `create` の親つきの形、`add_issue_comment` の `reaction` | issue が増えて後片づけが増える。メソッドそのもの（`create`、`add_issue_comment`）は、ほかの行で呼ぶ |
| 試しと回収の両方に使う呼び出し | 掃き出し（0）、ラベル（12）、後片づけ（22、23、`delete_pending`）は、目的（試し / 回収）と結果を別々に記録し、権限の表からは消さない。回収の目的の失敗は、後片づけの失敗（§3.8、§3.9） | 回収できないことはすぐ分かる必要があり、同時に、その 403 も権限の材料になる。必須のメソッドの結果は、ほかの行と同じく評価に入れる（J12 の決定。推奨どおり） |
| 始めの掃き出し | run の印を持つ、開いた `e2e` の issue と、開いた PR（head も base も E2E リポジトリ、head `e2e-fixture`、base `main`）だけを閉じる。印のないものがあれば、閉じずに止まる | README §14.4 の「E2E が作るもの」に限る。別の利用者や手で作ったものを閉じない。PR の重なりを避ける |
| 記録の置き場所 | `bin/e2e-records/<時刻>/` | `.gitignore` 済みで、worktree の中に残り、コミットされない |
| `doctor <name> --start` の label（J10 で T1 のとき。T3 に決まったので M4 では使わない。後で決めるときの材料） | ふつうの hub と同じ label（`server`、`key`）に、試験の印の label を足す。key の label の値は変えない | 残ったコンテナを、記録（`meta.json` の名前）と key の label で、M3 の道のまま照らせる。印の label は、手で回収するときに、試験の個体と分かるため。見つけられるのは、記録を書いてから死んだ場合（§6.2）で、label だけでは「記録にないコンテナ」まで |
| `doctor <name> --start` の引数の形（J10 で T1 のとき。T3 に決まったので M4 では使わない。後で決めるときの材料） | `<name>` を必須にし、いまの CLI のとおり名前を先、`--start` を後にする | 全部の server を一度に起動しない（時間と、外への影響を1つずつにする）。`stop`、`logs` と同じ形 |

## 14. README に入れる変更（P7 で入れる。案）

- **§5.1:** Codex の `startup_timeout_sec` を 150 以上にする注意（slapex の 30 から引き継ぐときに当たる）。S3 の cwd の結果（サブフォルダ、worktree、GUI）。
- **§5.2:** PAT の推奨の権限（J7 の結果）。`init github` で雛形を作れること。J11 の (b) で placeholder を変えたら、その形。
- **§7:** 「docker 方式の port」の行（#32、#33 の結果と、D74 の勧め。J8 の (iii) なので「Linux は未確認」）。「残った upstream」の行に、本物の Docker での #57 の結果（CLI が残るか）。exec の本物の github-mcp-server（J6 の結果と、Linux だけという限定）。
- **§8:** `init` の説明（書くもの、書かないもの、終了コード、`.gitignore` の固定の案内、予約の名前を作らないこと）。`doctor` の説明の「upstream の起動試験は M4（D79）」と、コマンドの一覧の `doctor` の行の「upstream の起動試験は M4。」を、M4 では作らず、M4 の後にあらためて決める、に直す（J10 = T3。`doctor` の `--root` と `--start` は足さない）。「いま動くのは」の行から `init` の未実装を消す。
- **§10 の D79:** 「upstream の起動試験は M4 に回す」の送り先を、「M4 では作らず、M4 の後（M5 の前後か v2）にあらためて決める（2026-12-10。ユーザーの決定。J10）」に直す（行を覆さず、送り先だけを書き足す形）。
- **§10 の新しい D の案（番号は P7 が振る）:** 次の決定を、それぞれ D にする（どれも 2026-12-10。ユーザーの決定）。
  - J1: 本物の image を外向きを止めずに動かすのは、S1 の E2E 用の PAT の回（1a、1b の #29〜#31、#57、#58）と、S3 の #59 だけ。ダミーの token は、外向きを止めた形でだけ送る。`CLAUDE.md` の例外の文と対にする。
  - J2: E2E と立ち会いの回のコマンドは、ユーザーが自分の端末で実行し、実行が確認になる。
  - J3: E2E の門は、`e2e` の build tag、環境変数、専用のスクリプトの3つ。CI と `check` には足さない。D20 の外に置き、ハーネスは逆向きの確かめ（モックでないこと）を行う。
  - J4: M4 の完了は、ワーカーの側とユーザーの側を分けて記録する。slapex はコミットしない設定で試すまで、host からは read だけ（範囲の変更）。
  - J5: `op://` の参照は、リポジトリの外の、利用者が決めたファイルに置く。
  - J6: 本物の github-mcp-server の exec は、image の中で、外向きを止めて確かめる（Linux の確認だけ。macOS は未確認）。
  - J7: PAT の権限は記録の型（V2）で確かめる。(r1)〜(r4) は通さず、「確かめていない経路」として書く。
  - J10: `doctor` の起動試験は M4 では作らない（範囲の変更。上の D79 の直しと対）。
  - J12: 権限の 403 の走らせ直しで通った組は合格とし、足した権限を推奨に入れる。権限では直せない 403、依存で飛ばした行、#31 の部分の確かめは、完了に数えず、そのまま書く。
  - J8、J9、J11、J13 は、D にするか、§12 の M4 の結果の記録に書くかを、P7 で決める。データの後の決め（§12.2）は、決まったときに D にする。
- **§11:** N2（cwd）、N4（TTY のない `op`）、N8（`docker_args` が要らない）、N9（ハーネス）を、結果で閉じる。
- **§12 の M4（範囲の変更。J4、J10）:**
  - 「`doctor` の upstream の起動試験（D79。起動と後始末の契約と、承認の扱いを決めてから）」の箇条を、M4 から外し、M4 の後にあらためて決める、と書く（J10）。§12 の M3 の「M4 に回したこと」の `doctor` の起動試験にも、同じ送り先を添える。
  - 完了条件の「slapex で既存の `github-op-integrated` を置き換え、各 host から PR や issue の操作と CI の read ができる」を、「slapex の worktree で、コミットしない設定で試し、各 host から read（PR、issue、CI）ができる。slapex へのコミット（置き換え）は M5 の後（§13）」に直す（J4 の F3 と (h2)）。完了の記録は、ワーカーの側（P1〜P6、S1、S2）とユーザーの側（S3 と P7）に分けて書く。
  - 各箇条の結果と、完了の記録。E2E の言い方を「tag と環境変数で有効にしたときだけ動き、CI と通常の `go test` ではコンパイルされない」に直す（J3）。
  - 確かめていない経路（J7 の (r1)〜(r4)）と、完了に数えなかったもの（J12）を書く。
- **§13:** README §12 の M4（置き換え）と §13（移行は M4 と M5 の後）の食い違いを、§12 の側を直して解く（J4）。移行の手順の1に「M4 で、コミットしない設定で試した」を書き、M4 と M5 の後に行うことは変えない。Codex の `startup_timeout_sec` の注意。
- **§14.3:** 本物の `op` との照合の結果（#1〜#16）。
- **§14.4:** PAT の推奨の権限と、403 になったメソッド（J7、J12）。`e2e` の掃き出しの決まり（§3.9。run の印を持つものだけ）。参照の置き場所（J5）。確かめていない経路（J7 の (r1)〜(r4)）。

## 15. 手順書に入れる変更（P4 で入れる。案）

- **§1:** placeholder の参照で `op read` を呼ぶ行を足す（承認のダイアログが出る前に断られるか。J11 の (b) の材料）。#13 の手順を「E2E の RA の起動で見る」に寄せる。#16 は、RA の起動で承認のダイアログが出ている間に `ps -o stat` で見る手順にする（起動の成功だけでは足りない）。#14（同じ hub からもう一度 `op read`）と #15（pgid の残り）は、端末の、#13 の代用の形のまま行う（E2E の RB、RC は `op` を呼ばないので兼ねない。§5.1）。
- **§2 の前提の箇条（hub から本物の Docker を動かす項目）:** 「止め方は M4 でユーザーが決める」を、J1 の決定（1b = (R)）に置き換える。#29〜#31 の token を本物の PAT にし、S1 の E2E の環境で行う形にする。#31 は E2E が一部を兼ねる（SIGINT と終了コードは、前景の hub で行う場合だけ。§4.4）、と書く。#29 は別の image でよい、と書く。
- **§3:** 「この手順で進めてよいかは、M4 でユーザーが決める」を J1 の 1c の決定（(i)。ユーザーが S2 で実行）に、Linux の列を J8 の決定（(iii)。「Linux は未確認」）に置き換える。github-mcp-server のコンテナの host の port の持ち主を `lsof` で見る1行を足す（§4.2）。#32、#33 の結果の読み方を §4.2 の狭い形にする（「この間隔では捉えなかった」）。
- **#34:** 「M4。relay が入ってから手順を埋める」を、host ごとの手順に埋める（sandbox の自己試験。exec の定義は偽 upstream のバイナリ。§7.1）。
- **#38:** §4.3 の形の手順（先に `--network none` の隔離の入れ物を作り、側車で3つ（経路、IPv6、接続の失敗の exit 7）を確かめてから、同じ namespace に本物を起動する順、`docker image inspect` の `Config` の確かめ、image の中のバイナリのパス）。
- **#39:** 「A5 は採っていない」の1文。
- **§5 の #50:** いまの手順は、本物の host と本物の `op` で行う形。これを「E2E の環境の端末の relay で行う（S1 の `--kill-upstream`）。host からは行わない（ちょうど1つの回。§11）」に変えるのは、**手順の変更**として書く（J1 と J2 は決まった）。`respawns` は、窓の外の古い行が落ちうるので、「1件増える」と言い切らない。
- **§5 の #52:** github-mcp-server v2.3.0 に idle の期限がない見込み（§3.7。要約経由）を書き、手順を「100 秒の後の呼び出しが通ること」にする。分かるのは新しい接続の試しが通ることまでで、競合は確かめない、と書く（§6.5）。#50 と同じく、host と本物の `op` から端末に替えるのは手順の変更として書く。
- **§5 の #47、#48:** そのまま（#47 は本物の `git`、#48 は `--root`。E2E は本物の `git` を呼ばないので兼ねない）。
- **§6 の #57、#58:** 「外向きの止め方が決まるまで行わない」を J1 の決定に置き換える。行う場所は、E2E の後に、S1 の中で、ユーザーが作る使い捨ての git の repo（リポジトリの外の `git init` したフォルダ）で、手順はいまの §6 のまま（ふつうの `doctor` の「記録のコンテナ」と、控えた ID を照らしてから消す）。J1 の 1b は (R) なので、定義の token を本物の参照にし、承認が出る、と書く。終わったら、フォルダを消す。
- **§6 の #59:** J1 の 1b は (R) なので、`op://` のない定義を、本物の参照の定義に替え、承認が出ると書く。S3 でユーザーが (W) を選べるように、その形も書く: token を送らない定義（`[inject.headers]` なし）で、補った PATH の `docker` で起動し、認証の要らない ready の確かめが通るところまでを見る形にする（部分の確かめ。`tools/list` は 401 で通らない）。
- **§6 の helper（K10）:** `notehub`、`killhub` などの、未確認の振る舞いの直し（#57 で使う前に）。
- **新しい節（E2E。S1）:** `run.sh` の使い方、フラグ（P2b の一覧）、記録、伏せ方、失敗のときの戻し方、異常な終わりで残るものと消し方（§3、§11.1）。
- **新しい節（slapex での試し。S3）:** コミットしない設定で行うこと、host ごとに書く欄（§7.2、§11.3）。probe の生の記録を写さないこと（§7.1）。
- **docs/test-doubles.md §2.3:** 「本物の PAT の E2E（S1）と、J1 の 1b の決定の #59（S3）は外向きを止めない。ダミーの token は、外向きを止めた形でだけ送る」の1文（J1 の 1a、1b）。**`CLAUDE.md` の同じ決まりにも、例外の文が要る**（J1。文面はオーケストレーターが提案し、ユーザーの承認を得て入れる。P4 の前に入っていること）。`docs/test-doubles.md` だけを直して、2つの決まりを食い違わせない。

## 16. 未決のこと、危険、測る一覧、M5 への申し送り

### 16.1 未決のこと

- 判断点 J1〜J13 は決まった（2026-12-10。§12 の頭の表）。残るのは、データの後に決めること（§12.2）と、J11 の (b)（S1 の後）と、J1 の決定による `CLAUDE.md` の例外の文（§12.3）。
- オーケストレーターの決め（§12.3）。

### 16.2 危険

- **E2E が GitHub の側の状態に依る:** E2E リポジトリの workflow の run が1つもない、または Actions が止まっていると、3.5 の 3〜5 が「なし」になる。ハーネスは「run がない」を失敗ではなく記録にし、終わった run がないときは、PR の組の 11 で PR を作った後に、その PR で走る run を最大 5 分待ち、actions の組を1回だけやり直す（§3.5。まだ作っていない PR の run は待たない）【推測。run が終わるまでの時間は測っていない】。
- **fixture がなくて通せない経路:** `download_workflow_run_artifact` の 302（artifact がないので 404 になる見込み）と、`get_job_logs` の失敗した job の log（失敗した job がない見込み）【推測。E2E リポジトリの実際の run は、§3.5 の 4、5 が実行のときに見る】。README §12 の R3、R5 に対する欠けとして記録する（J7 の決定。「確かめていない経路」）。`get_workflow_run_logs_url` と `job_id` の `get_job_logs` は、server が 302 を期待する経路（§3.5 の 4、5 の「REST（log と artifact は 302 を期待）」）で、302 が実際に返って通るかは、実行のときの記録で見る【推測】。
- **閉じられない残り:** 承認を拒んだ、hub が起動しない、SIGKILL、2回目の Ctrl-C などで後片づけが通らないと、issue と PR が開いたまま残る。その回は「未回収あり」で終わり（成功にしない）、印と番号が記録に残る。次の回の掃き出しか `--sweep-only`（記録に保存した印と番号から直す）か、ユーザーの手で閉じる（§3.9）。記録にない印、終わりの行のない印（SIGKILL の後など。ユーザーが `--sweep-only` に印を名指しすれば直せる）、印のない開いたものがあると、E2E は write をせずに止まって、ユーザーに返す。
- **lock の届かない同時の実行:** 別の `TMPDIR`、別のユーザー、別の Mac の E2E は、lock で見えない。掃き出しが自動で閉じるのは、この worktree の記録に保存した、終わった run の印と完全に同じものだけなので、動いている別の回の issue と PR は、記録にないか、終わりの行がなく、閉じずに止まる（§3.9）。そのとき、こちらの回は write をせずに止まり、ユーザーに返す。同時に走らせないことは、決まり（S1 はユーザーが1つの端末で行う）でも保つ。
- **PAT の権限を変えたまま:** §3.8 の2回目の後に、戻し忘れると、推奨より広い権限の PAT が残る。`run.sh` の終わりに、「PAT の権限を変えたなら、戻すか、推奨に入れるかを決める」の1行を出す。
- **本物の `op` の文がモックとずれる:** hub は文で分岐しないので、ずれても直すのは `Detail` の表示とモックに留まる見込み（M1 §11.2）。
- **自分の PR への review:** GitHub が、自分の PR への review の一部を断る見込み【推測】。COMMENT で通らなければ、review の組（§3.5 の 16〜21 の行。tool は `pull_request_review_write`、`add_comment_to_pending_review`、`pull_request_read` の `get_review_comments`、`add_reply_to_pull_request_comment` の4つ）は、E2E では確かめられないことになる（そのときは、ユーザーの別のアカウントが要るか、を諮る）。
- **v2.3.0 のメソッドの名前:** §3.5 の表のうち【推測】のもの。ハーネスは write の前に照らして止まるので、壊れはしない。

### 16.3 立ち会いの回で測る一覧（このメモの【推測】）

| 何を | どの回 | 何が分かるか |
|---|---|---|
| placeholder の参照で、本物の `op` が承認の前に断るか | S1 | J11 の (b) |
| 同じ head と base の開いた PR が2つ作れないか | S1（掃き出しの前の状態を見るだけ。わざと2つ目を作らない。開いた PR があれば、作成の誤りの状態を記録） | 掃き出しが正しさの条件か |
| `create_pull_request` にラベルの引数がないこと | S1（`tools/list` の schema） | 3.5 の 12 が要るか |
| `issue_read` と `pull_request_read` の `get` の答えに、リポジトリと、PR の head と base のリポジトリを示す欄があるか | P2a で v2.3.0 のソースを読み、S1 の1回目で確かめる（掃き出しの読み直し。§3.4、§3.9） | 読み直しで、リポジトリと fork を見分けられるか。欄がなければ、掃き出しは閉じずに止まる（§3.9）ので、そのときの回収の形を、S1 の前にオーケストレーターに諮る |
| `pull_request_review_write` のメソッドの名前 | S1（`tools/list` の schema） | 3.5 の 16〜21 |
| 自分の PR に COMMENT の review が通るか | S1 | review 系の確かめ方 |
| fine-grained PAT の権限を変えても token の値が変わらないか | S1（権限を変えた場合） | §3.8 の2回目の前に、1Password の item を直す要るか |
| github-mcp-server が、要求のない起動で外に何も送らないか | S2（起動試験を外向きを止めた形で試せないので、#38 の外向きのない network の回で、起動のログに外向きの失敗が出ないかを見る） | J1 の 1b の (W)（S3 でユーザーが選ぶとき）。後で `doctor` の起動試験を決めるときの外向きの読み（J10 = T3） |
| Mac の Docker Desktop で、固定の digest の index から linux/arm64 の版が選ばれること（index に linux/amd64 と linux/arm64 があることは調査メモ §7 に記録済み） | S2（#38） | linux の relay の `GOARCH` |
| image の `Entrypoint` と `User`（要約経由の読み） | S2 の始め（`docker image inspect` の `Config`） | §4.3 の `--entrypoint` の形 |
| distroless の image の中で relay と hub が動くか（`/tmp` の tmpfs、root で動くこと） | S2（#38） | J6 の E1 が成り立つか |
| E2E リポジトリの workflow の run が終わるまでの時間 | S1 | §16.2 の待ちの上限 |
| `tool_timeout_sec = 60` で `get_job_logs` が足りるか | S3（Codex） | §7.2 |

### 16.4 M5 への申し送り

- slapex へのコミットと、bizdate、asahimaru、seeos への移行（README §13。J4 の F3 の決定）。
- CI の macOS のランナー（N10。README §11-10）。M5 の前に見直す。
- ライセンス（N7。README §11-7）。公開と Homebrew の配布の前に決める（M5）。
- `doctor` の起動試験（J10 = T3 の決定。2026-12-10。M4 の後（M5 の前後か v2）に、あらためて決める。§6.2 の T1 の形と手間の見積もり、§13 の `doctor <name> --start` の2行、§16.3 から外した「`--start` の lock と記録の道が `ps` と `doctor` の読みを変えないか」の確かめを、そのときの材料として申し送る）。
- `init` で host の設定を生成するか（J11 の (a) は (i) に決まった。README §9 の v2）。
- M3 から: 版の食い違い、`/_relay/stop` のない古い hub、state dir を消すコマンド（m3-lifecycle §15.3 のまま）。

## 17. 確かめたこと

- **【実測】（このメモの作業。2026-12-10。`dev` コンテナ、Go 1.26.11）:** worktree の `bin/` の下に使い捨ての module を作り、(1) tag のテストのファイルだけを持つ package と、(2) tag のない `doc.go` と tag のテストのファイルを持つ package で、`go vet ./...`、`go test ./...`、`go list -f '{{.TestGoFiles}}' ./...` を tag なしで実行した。(1) は、どのコマンドにも出ず、誤りもなかった。(2) は `go test` が `[no test files]`、`go list` が `TestGoFiles` を空、`IgnoredGoFiles` に tag のファイルを出した。`-tags e2e` を付けると、両方のテストが走った。golangci-lint は試していない。module は試した後に消した。**この実測で分かったのは、tag のファイルが tag なしの走りから除かれることまで**で、ハーネスの振る舞い、lint、`test-darwin` のテスト用バイナリの作り方を実測したものではない。
- **【読んだ】（直しの作業。2026-12-10）:** `internal/cli/ops.go`（`parseOps`、`--root` は `stop` と `logs` だけ、signal を取り消しにつなぐのは `logs -f` だけ）、`internal/ops/ps.go`（`ps` は state home の全部を読み、`git` を呼ばない）、`internal/ops/doctor.go`（cwd で `git rev-parse`）、`internal/hub/budget.go`（`StartBudget`、`StopBudget` は公開）、`internal/hub/run.go` と `run_docker.go`（起動の組み立ては非公開）、`internal/state/records.go`（`meta.json` はコンテナの名前を持ち、ID を持たない）、`internal/hub/server.go`（health の pid）、`internal/relay/start.go`（起動の失敗のときに `hub.log` の WARN と ERROR の行と、`mcp-repo-relay: ` で始まる行を stderr に写す（`copyHubLog`）。`logs` の `detail` の除去は別の道（`internal/ops/logs.go`））、`internal/secret/op.go`（`validOpRef`）、`internal/testutil/fakegit`（`rev-parse` だけに答える）、`internal/testutil/opmock` と `fakedocker` の `Resolve`。`go doc os.Root`、`go doc os.Root.Link`（`dev` コンテナ）。README §8、§11-7、§11-8、§12 の M4、§14.4。`docs/manual-test.md` の #13〜#16、#29〜#34、#38、#47〜#52、#57〜#59。`docs/test-doubles.md` §2.3。`docs/design/m1-hub.md` §5、§11.2、`docs/design/m2-relay.md` §16。`docs/investigation/m0-github-mcp-server.md` §3.3、§5、§7。
- **【読んだ】（2回目の直しの作業。2026-12-10）:** `internal/state/private.go`（`OpenPrivate`: `O_NOFOLLOW` で開き、開いた fd の上で通常のファイル、持ち主、mode を見る）、`internal/state/socket.go`（`ChooseFallbackSocket`: fallback の socket のパスの長さの上限）、`internal/state/probe.go`（`ProbeLock`）、`internal/ops/logs.go`（`detail` の除去）、`internal/config/validate.go`（`args` は `${port}` だけを許す）、`internal/cli/hub.go`（記録の調停 `hubRecords` は非公開）、README の D93。`docs/investigation/m0-github-mcp-server.md` §2.2（ENTRYPOINT、distroless）と §3.1（`Authorization` のない `POST` は 401）。
- **【読んだ】:** README（§5.1、§5.2、§8、§9、§10 の D13、D18〜D20、D23、D24、D26、D31、D37〜D48 の頭、D50、D52、D60〜D98 の頭、§11、§12 の M3 の終わりと M4、§13、§14.4）。`docs/design/m1-hub.md` §11.2、`docs/design/m2-relay.md` §16、`docs/design/m2-owner-check.md` §11.3 と対応表、`docs/design/m3-lifecycle.md` の頭と §15.3、`docs/test-doubles.md` §6.5、`docs/manual-test.md` の §1〜§3、§5、§6 の #57〜#60、`docs/investigation/m0-github-mcp-server.md` §5。コード: `internal/cli/cli.go`（`init` の未実装）、`internal/ops/doctor.go`、`internal/ops/ops.go` の `Options`、`internal/secret/op.go`（`validOpRef`、`OpProvider`）、`internal/upstream/docker.go`（`dockerRunArgs`）、`internal/hub/server.go` の `idleConnTimeout`、`.github/workflows/ci.yml`、`scripts/dev.sh`、`scripts/dev-doctor.sh`、`scripts/test-darwin.sh`、`.golangci.yml`、`.gitignore`。slapex の `github-op-integrated` の README、host の設定の例、設定の雛形（参照の行を除いて読んだ）。
- **【読んだ。要約経由】（公開の Web。2026-12-10）:** github-mcp-server v2.3.0 の `pkg/http/server.go`（`http.Server` は `ReadHeaderTimeout` だけ。SIGINT と SIGTERM で 5 秒の `Shutdown`）、`Dockerfile`（最後の段）、release の一覧（v2.3.0 が最新）。どれも外の要約を通した読みで、ソースを手元で開いたものでも、実測でもない（§16.3 で確かめる）。
- このメモの作業では、本物の `op`、MCP host、`dev` 以外のコンテナ、E2E リポジトリ、github-mcp-server の image を使っていない。

