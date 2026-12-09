# M4（GitHub プリセットと E2E）の設計メモ

M4（README §12）の設計。M1〜M3 のメモ（`docs/design/m1-hub.md`、`docs/design/m2-relay.md`、`docs/design/m2-owner-check.md`、`docs/design/m3-lifecycle.md`）と同じく、レビューとユーザーの判断を経て、M4 の実装と、立ち会いの回の手順の仕様になる。

- 作成: 2026-12-10（このメモの PR）。コードは書いていない。
- **直し: 2026-12-10（Codex のレビューの1回目への対応。E2E の安全に関わるもの）。** 判定は「直してから」。E2E がリポジトリと外に何をしうるかに関わる所を直した: allowlist の外の試しを、対象を持たない引数で、開いた PR のない時点に移した（§3.6）。書き込み先を、ハーネスの定数の1つのリポジトリに固定し、掃き出しを「run の印を持つもの」に戻し、印のないものは閉じずに止まる形にした（§3.4、§3.5、§3.9）。印を作る前に記録し、ラベルの失敗をすぐ閉じる組の失敗にし、閉じられなかったら「未回収あり」で終わる形にした（§3.5、§3.9）。`stop` と `logs` に同じ `--root` を渡し、hub が1つであることを `meta.json` と health で見る形にした（§3.4、§3.9）。`op` と `docker` の解決先を、ユーザーが絶対パスで確かめる形にした（「本物であることを確かめる」とは言わない。§3.2、§3.4）。記録を許した欄だけから組み立てる形にした（§3.10）。403 のやり直しを、行でなく依存の組で行う形にした（§3.8）。参照のファイルの確かめと、TOML の作り方を固くした（§3.3）。S1 の中の順を、使っている間に測るものが終わりの前に来る順にした（§3.7、§11.1）。
- 前提: README（§4〜§8、§9、§10 の D1〜D98、§11、§12 の M4、§13、§14.1、§14.3、§14.4、§15）、上の4つのメモ、`docs/test-doubles.md`、`docs/manual-test.md`、`docs/host-protocol-probe.md`、`docs/investigation/m0-github-mcp-server.md`。コードは `044e618`（このブランチの分かれ目）。
- **このメモの背骨は、実行の分類（§1.2）。** M4 の仕事の多くは、コードを書く所と、本物を動かす所に割れる。本物を動かす所は、だれが、いつ、何の確認のもとで行うかが先に決まらないと進まない。それで、対応表（§0）の各行に、コードと実行の分類を別々に書いた。
- 印: **【読んだ】** は文書かコードを読んで確かめたこと（出どころを添える。公開のソースを Web で読んだものは「要約経由」と添える。要約を返す道具を通したので、原文と1字ずつは照らしていない）。**【推測】** は読んでも試してもいないこと（立ち会いの回で測る一覧に入れた。§16.3）。**【実測】** はこのメモの作業で試したこと（`dev` コンテナでの小さな Go の試しだけ。§17）。
- 名前: R1 などは README §12 の M4 の箇条、N2 などは README §11 の項目、K1〜K7 は「M3 の後の候補」、J1〜J11 は判断点（§12）、P1〜P7 は実装の PR（§10）、S1〜S3 は立ち会いの回（§11）。手順書の番号は `docs/manual-test.md` の `#` の番号。
- このメモの作業では、本物の `op`、MCP host、`dev` 以外のコンテナ、E2E リポジトリのどれにも触れていない。github-mcp-server の image も起動していない。README と、このメモ以外の文書は、この PR では変えない。README に入れる変更は §14、手順書に入れる変更は §15。
- slapex（既存の `github-op-integrated`）からは、公開してよいもの（tool の名前、除外の方針、PAT の権限の注記、host の設定の形）だけを写した。写したものの一覧は §7.3。

## 0. 対応表

もとの資料の項目を1行ずつ並べる。分類（§1.2）: **(A)** ワーカーが `dev` コンテナか `scripts/test-darwin.sh` で行える。確認は要らない。**(B)** Mac で、毎回ユーザーの確認が要る（本物の `op`、E2E リポジトリへの write、`dev` 以外のコンテナ、`scripts/dev-doctor.sh --e2e`）。**(C)** ユーザーだけが行える（MCP host、slapex の置き換え、別の macOS ユーザー、GUI から起動した host）。「コード」はそのための実装か文書の分類、「実行」は確かめを動かす分類。**送る** は M4 では扱わず、行き先を書いたもの。**落とす** は扱わないと提案するもの。

### 0.1 README §12 の M4 の箇条

| # | 項目 | コード | 実行 | 節 |
|---|---|---|---|---|
| R1 | `init github` と `github.toml.example`（slapex の allowlist、除外方針、PAT 権限の注記を移植） | (A) P1 | (A)。slapex での試しは (C) S3 | §2 |
| R2 | 本物の github-mcp-server（digest 指定の image）と本物の GitHub API での E2E。token は本物の `op` で読む | (A) P2 | (B) S1 | §3 |
| R3 | allowlist の 16 tool をすべて呼ぶ（issue、PR、review、CI の read と log） | (A) P2 | (B) S1 | §3.5 |
| R4 | allowlist の外の tool が一覧に出ず、呼び出しも断られる | (A) P2 | (B) S1 | §3.6 |
| R5 | PAT の権限の検証（403 の洗い出しと、推奨の権限への反映） | (A) P2 の記録の形 | (B) S1。権限の変更は (C) | §3.8、J7 |
| R6 | `exec` 方式は偽 upstream で検証する | 済み（M1〜M3 のテスト） | (A) | §3.1 |
| R7 | Docker Desktop のコンテナから GitHub API に届く。追加の `docker` 引数が要らない（README §11-8） | なし（E2E が兼ねる） | (B) S1 | §4.1 |
| R8 | docker の port の窓の前提（D52）を確かめ、exec と docker のどちらを勧めるかを決める（D74）。手順書 #32、#33 | (A) P4（手順の直し） | (B) S2。勧めはデータの後にユーザーが決める | §4.2、J1、J8 |
| R9 | 本物の 1Password: TTY のない hub からの承認、承認の後、2セッション目で承認が出ない、op のモックとの照合、補助のプロセス、`KillGrace` + 1 秒 | (A) P6（結果しだいの直し） | (B) S1 | §5 |
| R10 | 持ち主の確認の自己試験が、host の sandbox の中で通るか（D57。#34） | なし | (C) S3 | §7.1 |
| R11 | 本物の github-mcp-server を exec で起動して確認が通るか（D59。#38） | (A) P4（手順） | (B) S2 | §4.3、J6 |
| R12 | macOS の別のユーザーとの共存（#37、#42〜#44） | なし | (C) S3 | §7.1 |
| R13 | MCP host ごとの起動時の cwd | なし | (C) S3 | §7.1 |
| R14 | GUI から起動した host での PATH の補完（#59） | (A) P4（手順の直し） | (C) S3 | §7.1、J1 |
| R15 | `hub.log` の量と回転（D78。#60） | 回転を入れるなら (A) M4 の後 | (C) S3 の後の日々の利用。E2E の量は (B) S1 | §6.1 |
| R16 | `doctor` の upstream の起動試験（D79） | (A) P3（J10 しだい） | (A)。gms の image では (B) S2 | §6.2、J10 |
| R17 | 本物の Docker での kill -9 の後の残りと、`stop` の時間（#57、#58） | (A) P4（手順の直し） | (B) S1 | §4.4、J1 |
| R18 | `idle_timeout` の既定（30 分）が合うか | 変えるなら (A) M4 の後 | (C) S3 の後の日々の利用 | §6.3 |
| R19 | M3 の後の候補（7件） | §0.7 | §0.7 | §0.7 |
| R20 | 完了条件: 並列の複数の relay から、1つの hub 経由で操作が通る | (A) P2 | (B) S1 | §3.4 |
| R21 | 完了条件: E2E は環境変数で有効にしたときだけ動き、CI と通常の `go test` では skip | (A) P2 | (A) で門を確かめる | §3.2、J3 |
| R22 | 完了条件: slapex で既存の `github-op-integrated` を置き換え、各 host から PR、issue、CI の read ができる | なし | (C) S3 | §7.2、J4 |
| R23 | 完了条件: 同じリポジトリの2セッション目で承認が出ない | なし | (B) S1（端末の relay）、(C) S3（host。#45） | §3.4 |
| R24 | 完了条件: 手で行う手順を `docs/manual-test.md` に残す | (A) P4、P7 | (A) | §15 |

### 0.2 README §11 の項目

| # | 項目 | コード | 実行 | 節 |
|---|---|---|---|---|
| N2 | host ごとの起動時の cwd（サブフォルダ、worktree、GUI。probe の §4.5、§4.6） | なし | (C) S3 | §7.1 |
| N4 | TTY のない detach したプロセスからの `op`（#13、#16。relay が起動した hub で） | なし | (B) S1 | §5 |
| N8 | Docker Desktop で `docker_args` が要らないこと（D24） | なし | (B) S1 | §4.1 |
| N9 | E2E のハーネスが本物の `op` をどう呼ぶか、`op://` をどこに書くか、op のモックとどう切り替えるか | (A) P2 | (B) S1 | §3.2、§3.3、J3、J5 |
| N10 | CI の macOS のランナー（D16） | 送る（M5。README のまま） | - | §16.4 |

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
| ready の誤りの文言（起動が遅いとき。M1 §11.2 の「推測のままの点」の近く） | P6（結果しだい） | (B) S1 | §4.4 |

### 0.4 M2 の relay のメモの M4 への申し送り（`docs/design/m2-relay.md` §16）

| 項目 | コード | 実行 | 節 |
|---|---|---|---|
| 本物の host から relay を使う、2つ目のセッション（#45） | なし | (C) S3 | §7.1 |
| host が起動の途中で relay を打ち切る（#46。C3） | なし | (C) S3 | §7.1 |
| 本物の `git` での key（#47）、大文字小文字（#48）、Command Line Tools のない Mac（#49） | なし | #47、#48 は端末からも行える（`[secrets]` のない定義なら `op` も Docker も要らない）。host から行う分と #49 は (C) S3 | §7.1 |
| 運転中の承認（#50） | P4（手順の直し） | (B) S1（端末の relay） | §3.7 |
| 起動し直しの上限 3 回 / 10 分（#51。D64） | 変えるならデータの後 | (B) S1 と、(C) S3 の後の日々の利用 | §6.4 |
| idle の接続を閉じる瞬間の 502（#52。D66） | なし | (B) S1 で軽く見る | §6.5 |
| host の確認のフラグの回（C3、C7、C8） | なし | (C) S3 | §7.1 |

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
| §11.6 の 1〜5 のうち #57〜#60 | P4（#57〜#59 の手順の直し） | #57、#58 は (B) S1。#59、#60 は (C) S3 | §4.4、§7.1 |
| `hub.log` の量と回転（U3。D78） | データの後 | (C) | §6.1 |
| `doctor` の起動試験（U4。D79） | P3 | (A)、(B) S2 | §6.2、J10 |
| `idle_timeout` の既定 | データの後 | (C) | §6.3 |
| M3 の後の候補 | §0.7 | §0.7 | §0.7 |

### 0.7 M3 の後の候補（README §12 の M4 の最後の箇条）

扱いは提案。決めるのはオーケストレーター（どれも README §10 の判断を変えない）。

| # | 候補 | 提案 | 理由 |
|---|---|---|---|
| K1 | `internal/state` の誤りの鎖に、記録から読んだパスが残る（PR #76） | 落とす（README の「分かっている限り」に残す） | 呼ぶ側は型と分類だけを出している（D34 は守られている）。鎖からパスを消すと、テストが見る手がかりも減る |
| K2 | 共有の Docker のコマンドの実行が、leader を回収した後に process group に signal を送りうる（PR #79） | 送る（M1 の U3 と同じ受け入れ） | 塞ぐには reap せずに終わりを知る作り（M1 §11.2）が要る。id が一周する必要があり、M4 の確かめの範囲を広げない |
| K3 | 知らないパスと `/mcp` の debug のログが、送り手のメソッドとパスを写す（PR #78） | M4 の P5 で小さく直す（固定の分類に替えるか、`%q` と長さの上限） | 送り手は同じユーザーのクライアントで、CLAUDE.md の「upstream が決められるバイト列」には当たらない。ただ、hub が自分で書く行に外のバイト列を写さない、という線にそろえる手間は小さい |
| K4 | health と 202 の欄の名前の大文字小文字（PR #79、#80） | 落とす | D33 の線で「備えは足さない」と決めた |
| K5 | op のモックに子の終わりを見る口 | 送る（要るテストが出たとき） | M4 の自動テストに、これを要するものがない |
| K6 | host の確認のスクリプトの改善 | S3 の準備で、ユーザーが使いにくい所を挙げたら P4 で直す。なければ送る | 何を直すかが資料に書かれていない |
| K7 | `docs/design/m1-hub.md` の 413 の注（M2 からの持ち越し） | P5 で直す（文書だけ） | D70 で relay が本文を送り切るようになった後の言い方に合わせるだけ |

### 0.8 手順書の番号のうち、M4 のもの

| # | 内容 | 実行 | 回 |
|---|---|---|---|
| 1〜12、14、15 | 本物の `op` とモックの照合（端末から） | (B) | S1 |
| 13、16 | relay が起動した hub からの `op` | (B) | S1（E2E の最初の起動で兼ねる） |
| 17〜28 | Docker の CLI の挙動（主に `golang:1.26.11`。§4.4） | (B) | S2 |
| 29〜31 | hub から本物の Docker | (B) | S1（本物の PAT で。J1） |
| 32、33 | docker の port の窓（`golang:1.26.11`） | (B) | S2（Linux の列は J8） |
| 34、35 | sandbox の自己試験、ソケットの見え方 | (C) | S3 |
| 36 | amd64 の offset | (C) | S3（Intel の Mac があれば） |
| 37、42〜44 | 別のユーザー | (C) | S3 |
| 38 | 本物の gms を exec で | (B) | S2（J6） |
| 39 | A5 の bind mount | 落とす（A5 は採っていない。手順書の行のとおり「採ると決めた場合だけ」） | - |
| 45〜49 | host、`git`、key | (C)（#47、#48 は端末からも） | S3 |
| 50 | 運転中の承認 | (B) | S1 |
| 51 | 起動し直しの上限 | (B)、(C) | S1、S3 の後 |
| 52 | idle の接続の 502 | (B) | S1 |
| 57、58 | 本物の Docker の kill -9、`stop` の時間 | (B) | S1 |
| 59 | GUI の host の PATH | (C) | S3 |
| 60 | `hub.log` の量 | (C) | S3 の後 |

## 1. 範囲と分類

### 1.1 M4 で入れるもの、入れないもの

- **入れる（コード）:** `init github` と、そのプリセットの雛形（§2）。E2E のハーネスと、それを走らせるスクリプト（§3）。`doctor` の起動試験（§6.2。J10 しだい）。M3 の後の候補の小さな直し（§0.7 の K3、K7）。立ち会いの回の結果しだいの直し（§5.3、§4.4。P6）。
- **入れる（文書）:** 立ち会いの回の手順（`docs/manual-test.md`）。README の M4 の結果（§14）。
- **入れない:** host の設定の自動生成（README §9 の v2。J11）。`docker_args`（D24）。github-mcp-server のバイナリ（D13）。`hub.log` の回転と `idle_timeout` の既定の変更（データを集めてから。§6）。CI の macOS のランナー（N10。M5）。
- **package の境界:** 新しい package は2つ。`internal/preset`（プリセットの雛形を `embed` で持つだけ。ほかの package に依らない）と、`internal/e2e`（テストだけの package。§3.2）。`init` の本体は `internal/ops`（運用コマンドと同じ `Options` と終了コード）。`doctor` の起動試験は `internal/ops` から `internal/upstream` を呼ぶ（M3 の `doctor` と同じ向き）。

### 1.2 実行の分類

| 分類 | 何に触るか | だれが | 確認 |
|---|---|---|---|
| (A) | `dev` コンテナ（Go、golangci-lint）、`scripts/test-darwin.sh`（偽 upstream、op のモック、偽の `docker`、偽の `git`） | ワーカー | 要らない |
| (B) | 本物の `op`（`op --version` と `scripts/dev-doctor.sh --e2e` を含む。D18）、E2E リポジトリへの write、`dev` 以外のコンテナ（`golang:1.26.11` の小さな server と、github-mcp-server の image） | J2 の答えによる（推奨はユーザーが端末で実行する） | 毎回（J2 で単位を決める） |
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
- 書いた後に、次の手順を stdout に出す: `.toml.example` を `<preset>.toml` に写して参照を書き換えること、`<preset>.toml` を `.gitignore` に足すこと（`git check-ignore` で、すでに無視されているかを確かめて、その結果も1行で出す）、host の設定は README §5.1 を見ること。
- 終了コードは運用コマンドの決まり（D87）に合わせる。0: 書いた、または同じ中身のものがすでにある（「already present」の1行）。1: 何かをする前の誤り（知らないプリセット、repo root がない、違う中身の `.toml.example` がすでにある、置き場所が symlink か通常のファイルでない）。2: 書き始めた後に失敗した（書きかけのファイルは消す）。
- **上書きしない。** 違う中身のものがあれば、終了コード 1 で、「消してからもう一度」と案内する（`--force` は足さない。§13 の細部）。
- 知らないプリセットの誤りには、知っているプリセットの名前の一覧を添える。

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
// nothing but git (rev-parse, check-ignore).
func Init(ctx context.Context, o Options, r InitRequest) (code int)
```

- `internal/cli` の `case "init":` が、これを呼ぶ形に変わる（いまは `"init" is not implemented yet`）。
- 書き方: `.config` と `.config/mcp-repo-relay` を、`Lstat` で1つずつ確かめる（symlink は断る。repo の外に書かないため）。なければ 0755 で作る。ファイルは `O_CREATE|O_EXCL|O_WRONLY|O_NOFOLLOW`、0644 で開いて書く（コミットするファイルなので、ふつうの mode）。

### 2.3 `github.toml.example` の中身

- もとは README §5.2 の `github.toml` の例（digest、`args = ["http"]`、`port = 8082`、`ready_path`、`Authorization`、16 tool の `X-MCP-Tools`、注釈の `X-MCP-Readonly`）。`internal/config/testdata/valid/docker-github.toml` と同じ形。
- 参照は README §5.2 と同じ placeholder（`op://<VAULT>/<ITEM>/<FIELD>`）にする。この形は `secret.OpProvider.Check` を通る（`validOpRef` は `op://` の後の部分が3つか4つで、どれも空でないことと、制御文字がないことしか見ない。引用符や `\` は断らない【読んだ: `internal/secret/op.go` の `validOpRef`】）。写したまま書き換えずに使うと、本物の `op` に placeholder が渡る。そのときに承認のダイアログが先に出るかは分からない【推測】。S1 で測り、扱いは J11 の (b)。
- 注釈は英語（コードのコメントと同じ扱い）。slapex から移す注釈（§7.3）: 除外した tool の方針（`merge_pull_request`、ファイルの中身を branch に push する tool、`create_release`、`actions_run_trigger`、repository、branch protection、secrets、org の設定）。PAT の権限（README §14.4 の推奨。Checks は fine-grained PAT で選べないこと、Contents は No access から始めること、Actions: write を付けないこと）。read-only は `X-MCP-Readonly` のヘッダで行うこと（slapex の `GITHUB_READ_ONLY=1` は起動のときの上限で、ヘッダと混ぜると tool が黙って減る。README §11-1）。`X-MCP-Toolsets` を書かないこと。
- PAT の推奨の権限は、S1 の結果（J7）で変わりうる。変われば P7 で雛形と README を同時に直す。

### 2.4 テスト（(A)）

- `preset.Example("github")` を `config` で読むと、placeholder のまま通る（形の検査だけ。`op` は動かさない）。
- `X-MCP-Tools` の値が、README §5.2 の 16 tool と、並びまで同じ（README を `../../README.md` から読んで、code block の行と照らす。文書とずれたら落ちる）。`X-MCP-Toolsets` がない。
- `Init`: 新しく書く、同じ中身なら 0、違う中身なら 1 で何も変えない、symlink の置き場所は 1、知らないプリセットは 1 と一覧、repo root がないと 1。`git` は偽の `git`（`fakegit`。CLAUDE.md の決まり）。
- 書いた `.toml.example` は relay から server として読まれない（`<name>.toml` だけを読む。`doctor` の「server 名でない `.toml`」にも当たらない拡張子）ことを、`doctor` のテストで1つ確かめる。

## 3. E2E

### 3.1 何を確かめるか

- 本番と同じ経路を通す: host の代わりのハーネス → relay（stdio）→ hub（`op` で token を読み、ヘッダに注入）→ github-mcp-server の image（Docker Desktop）→ GitHub API → E2E リポジトリ（`mcp-repo-relay-e2e`。README §14.4）。
- 確かめること: 16 tool のすべてのメソッドの通り方（§3.5）、allowlist の外（§3.6）、並列の relay と1つの hub（§3.4）、2つ目以降の relay で承認が出ないこと、PAT の権限（§3.8）、Docker Desktop から GitHub API に届くこと（R7。E2E が通ること自体が答え）。
- exec 方式（R6）は、M1〜M3 の自動テスト（偽 upstream）で確かめてある。E2E では扱わない。本物の github-mcp-server の exec は #38（§4.3）。

### 3.2 門（J3 の推奨 G2 の形）

- **E2E のテストは `internal/e2e` の、`//go:build e2e` を付けたファイルだけに置く。** 通常の `go test ./...`、`scripts/dev.sh check`、CI、`scripts/test-darwin.sh` は、tag を付けないので、E2E をコンパイルしない【実測: §17。tag だけのテストのファイルは、`go test`、`go vet`、`go list` のどれでも、誤りなしに見えなくなる】。`scripts/test-darwin.sh` は `--` より前に `--race` とパッケージしか受けないので、tag を渡す道もない【読んだ: CLAUDE.md の「ビルドとテスト」、`scripts/test-darwin.sh`】。
- **tag を付けて作ったテスト用バイナリも、環境変数 `MCP_RELAY_E2E=1` がなければ、何もせずに skip する**（README §12 と §14.4 の「環境変数で明示的に有効にしたときだけ動く」）。加えて、§3.3 の参照のファイルのパスと、relay のバイナリのパスがなければ、何も起動せずに失敗する。
- **走らせるのは専用のスクリプト `scripts/manual/e2e/run.sh` だけ**（`scripts/manual/` はユーザーが手で行う確認のスクリプトの置き場。CLAUDE.md のレイアウト）。スクリプトは、`dev` コンテナで `go vet -tags e2e` と `golangci-lint run --build-tags e2e` を `./internal/e2e/...` に掛け（E2E は darwin でしか走らないので、`GOOS=darwin` でも掛ける。D61 と同じ向き）、`go test -c -tags e2e` で darwin のテスト用バイナリを作り（`scripts/test-darwin.sh` と同じやり方）、`scripts/build-darwin.sh` で relay を作り、環境変数を**その子のプロセスにだけ**付けて実行する。利用者のシェルに `export` させない。
- **(A) の走りが E2E に届かないことの確かめ:** `internal/e2e` に、tag のない `gate_test.go` を置く。リポジトリの `.go` のファイルを読み（`go/build/constraint` で行を解く。`go` コマンドは呼ばない）、(1) `e2e` の tag を持つファイルが `internal/e2e` の中だけにあること、(2) `internal/e2e` の中で、名前が `*_e2e_test.go` のファイルがすべて `//go:build e2e` を持つこと、(3) `internal/e2e` の中の tag のないファイルが、`os/exec` を import しないこと、を確かめる。これは通常の `go test`、`check`、CI、`test-darwin` で毎回走る。
- **印（環境変数）が残ったまま、の場合:** 利用者のシェルに `MCP_RELAY_E2E=1` が残っていても、通常の走りは E2E をコンパイルしないので、何も起きない。`dev` コンテナで誰かが `go test -tags e2e` を打っても、コンテナには `op` がないので、ハーネスは何も起動する前に「`op` が PATH にない」で失敗する（§3.4 の最初の確かめ）。
- **`op` と `docker` の解決先は、ユーザーが絶対パスで確かめる。** `opmock.Resolve` と `fakedocker.Resolve` が返すのは、PATH の中で最初の、実行できる `op`（`docker`）のファイルだけで、それが本物か、別のモックか、wrapper かは分からない【読んだ: `internal/testutil/opmock/opmock.go` と `internal/testutil/fakedocker/fakedocker.go` の `Resolve`】。それで、ハーネスが言えることは「このリポジトリのモック（偽物）ではない」までにとどめ、「本物であることを確かめた」とは書かない。形:
  1. ハーネスは、relay と hub に渡す環境（§3.4 の 2）から、relay と同じ手順で PATH を整え（`procenv.CompletePath` の後に `procenv.CleanPath`。`internal/cli` の relay の入口と同じ補うフォルダ）、`procenv.LookPath` で `op` と `docker` を解決し、その絶対パスを出す。**ここでは何も実行しない**（`op --version` も `docker version` も呼ばない）。
  2. スクリプトがそのパスを見せ、ユーザーが `y` で確かめる（「これが、この回で承認する 1Password CLI と Docker の CLI か」）。確かめたパスは、スクリプトが子のプロセスの環境変数（§13 の名前の表）でハーネスに渡す。
  3. ハーネスは、本番の段の前に、もう一度 1 と同じ手順で解決し、確かめたパスと同じファイル（`os.SameFile`。symlink の先でも同じ実体）でなければ、何も起動せずに止まる。あわせて、解決先が op のモックと偽の `docker`（このリポジトリの `internal/testutil` のもの）の置き場所でないことも見る（D20 の向きを逆にした、補助の確かめ）。
- `scripts/dev-doctor.sh --e2e` は、自分の PATH の `op --version` を実行する（D18）。これも上の確かめの**後**に、同じ PATH で実行する（§11.1。確かめた `op` と、`--version` を実行する `op` を揃える）。

### 3.3 本物の `op` と `op://` の参照（J5 の推奨 R3 の形）

- **参照は、リポジトリの外の、利用者が決めたファイルに1行で置く。** スクリプトは、そのパスを引数（`--op-ref-file <path>`）で受け、テスト用バイナリには環境変数 `MCP_RELAY_E2E_OP_REF_FILE` でパスだけを渡す。参照の文字列そのものは、コマンドライン引数にも環境変数にも置かない。
- ハーネスは、参照のファイルを次の順で確かめる。どれかが通らなければ、何も起動せずに止まる。
  1. 渡されたパスを `filepath.EvalSymlinks` で解決した後のパスが、このリポジトリの作業ツリー（と、その worktree の全部。`git` は呼ばないので、ハーネスのテスト用バイナリの cwd から上にたどった、`go.mod` のあるフォルダで判断する）の外にある。解決の前のパスも、同じく外にある。
  2. 解決した後のパスを `os.Lstat` で見て、通常のファイル（symlink、フォルダ、FIFO でない）で、持ち主が自分で、mode が 0600 か 0400。開くときは `O_NOFOLLOW` で開き、開いた後の `Stat` が `Lstat` と同じファイル（`os.SameFile`）であることを見る。
  3. 中身が、終わりの改行を除いて1行で、`secret.OpProvider.Check` を通る。
- 参照の文字列は、どの出力にも出さない（誤りの文も「the reference file is not usable: <固定の語>」だけ。固定の語は、上の段の名前）。
- ハーネスは、一時のフォルダ（0700。`os.MkdirTemp` で、利用者の `TMPDIR` の下。リポジトリの作業ツリーの外であることを、1 と同じ方法で確かめる）に repo root の代わりのフォルダを作り、`.config/mcp-repo-relay/github.toml`（0600）を書く。**placeholder の文字列を置き換えない。** `validOpRef` は引用符と `\` を断らない（§2.3）ので、文字列の置き換えでは、正しい参照でも TOML の文字列を壊しうる。代わりに、`preset.Example("github")` を `config.Parse` で読み、`[secrets]` の参照の値だけを、TOML の基本の文字列として符号化した値（引用符と `\` と制御文字をエスケープした形）に替えて書く。書いた後に、そのファイルを `config.Parse` で読み直し、得た参照が、ファイルから読んだ元の値と、メモリの中で1字も違わないことを確かめる（違えば止まる。比べた値は出さない）。ほかの行は雛形のまま。E2E が通ることは、雛形がそのまま使えることの確かめにもなる。【推測: 置き換えの細部（行を書き換えるか、決まった形で組み立て直すか）は P2 の作者が決める。条件は、元の値と読み直した値の一致】
- **異常な終わりの後に残るもの:** 一時のフォルダには、参照の入った `github.toml` と、一時の state home（`hub.log` を含む）が入る。ふつうの終わりでは、後片づけ（§3.9）の最後に消す。SIGKILL、2回目の Ctrl-C、後片づけの確かめが通らないとき（§3.9）は、消さずに残る（0700 なので、ほかのユーザーには読めない）。スクリプトは、始めに一時のフォルダのパスを出し、終わりに「消した」か「残した。消し方は `rm -rf <パス>`。hub とコンテナが止まっていることを確かめてから」を出す。次の回の始めにも、前の回の一時のフォルダ（スクリプトが決めた接頭辞の名前）が残っていれば、その一覧を出す（消すのはユーザー。中に動いている hub の socket があるかもしれないため）。
- **テストのプロセスは token を持たない。** token を読むのは hub だけ（D6、D19）。ハーネスが受け取るのは JSON-RPC の答えだけ。
- 承認は、最初の hub の起動で1回（S1 では、ユーザーがダイアログを承認する）。スクリプトは、起動の前に「approve the 1Password prompt now」の1行を出す。

### 3.4 ハーネスの形

1. **前の確かめ（hub も relay もコンテナも起動しない）:** `op` と `docker` の解決先（§3.2。ここでは何も実行しない）。repo の外の参照のファイル（§3.3）。前の回の lock（利用者の `TMPDIR` の下の固定の名前のファイルを flock。同時に2つの E2E を走らせない。§3.9）。image が手元にあること（`docker image inspect`。pull しない）。**`docker image inspect` は、確かめたパスの `docker` を実行する**ので、ユーザーが §3.2 の 2 でパスを確かめた**後**に行う。
2. **環境:** ハーネスが relay に渡す環境は、必要なものだけ: `PATH`（ユーザーが確かめた `op` と `docker` のフォルダと、`/usr/bin:/bin:/usr/sbin:/sbin`。relay と hub はこれを補って整える。§3.2 の解決は、補った後の PATH で行う）、`HOME`（`op` と Docker の CLI の設定のため）、`TMPDIR` と `XDG_STATE_HOME`（どちらも一時のフォルダ。利用者のふだんの hub と state home を分ける）。`os.Environ()` をそのまま渡さない（CLAUDE.md）。
3. **relay の起動:** `bin/mcp-repo-relay github --root <一時の repo root>` を3本（R1〜R3）。`--root` を使うので、relay は `git` を呼ばない。R1 が `initialize` を送り、hub の起動と承認を待つ。R1 が ready になった後、R2 と R3 を同時に起動し、`initialize` を送る。
4. **1つの hub の確かめ:** 一時の state home の中の、その key の state dir の `meta.json`（`hub_pid` と `started`）を、R1 が ready になった後と、R2、R3 の `initialize` の後と、§3.5 の呼び出しの終わりに読み、どれも同じであることを見る。あわせて、同じ state dir の socket の health の `pid` が `hub_pid` と同じであることを見る（`ps` の行には hub の pid の欄がない。`ps` の列は D98。`ps` は git も `--root` も要らずに state home の全部を見るので、同じ環境で実行して「key の行が1つ」を補助に記録してよい）。一時の state home の中の state dir が1つだけであることも見る。承認の回数は、ハーネスからは見えない。最後に、スクリプトがユーザーに「承認のダイアログを何回見たか」を尋ね、記録する（期待は 1）。
5. **呼び出し:** §3.5 の順。write の順は R1 で直列に行い、read だけの呼び出しを R2 と R3 から同時に送る（並列の relay と、1つの hub の多重を同時に見る）。
6. **追加の段:** 有効にしたものだけ（§3.7）。hub とコンテナが動いている間に測るものは、すべてここで行い、後片づけより前に置く。
7. **後片づけ:** §3.9。hub を止め、一時のフォルダを消すのは、この段の最後だけ。

- **書き込み先は1つに固定する。** E2E が触る `owner/repo` は、ハーネスの定数（README §14.4 の `kiyohara/mcp-repo-relay-e2e`）だけ。write、検索、読み直し、再試行、掃き出しの全部の呼び出しが、この定数から引数を作る。引数、環境変数、参照のファイル、tool の答え（検索の結果を含む）から `owner/repo` を取らない。広すぎる PAT を誤って選んでも、E2E が触る相手は広がらない。tool の答えに出る番号は、次の write に渡す前に、`issue_read` か `pull_request_read` の `get` で読み直し、印（§3.5）と、リポジトリ（答えの中の、リポジトリを示す欄が定数と同じ）を確かめる。どの欄で見るか（URL の欄か、リポジトリの欄か）は【推測】で、P2 の作者が v2.3.0 の答えの形を読んで決め、S1 の1回目で確かめる（§16.3）。リポジトリを示す欄がなければ、読み直しは印だけで見て、その旨を記録に残す。
- **lock の限り:** 利用者の `TMPDIR` の lock は、同じ `TMPDIR` を使う実行どうしにしか効かない（別のユーザー、別の Mac、別の `TMPDIR` の実行は見えない）。正しさは lock には頼らず、印で見分けること（§3.5）と、印のないものがあれば止まること（§3.9）で保つ。

### 3.5 呼ぶ順

- **呼ぶ順は 1 → 1a → 0 → 2 以降。** 表の 1（`tools/list`）と 1a（allowlist の外の試し。§3.6）は、0（掃き出し。close を伴う）より前に行う。照らしで止まるときは、掃き出しの close も含めて、write を1つもしない。`tools/list` の答えの `inputSchema` から、各 tool の `method`（ある tool だけ）の列挙を読み、下の表で呼ぶつもりのメソッドがすべてあることを確かめる。なければ、write を1つもせずに失敗する（v2.3.0 のメソッドの名前は、調査メモ §5 の表から取った【読んだ】。`pull_request_review_write` のメソッドの名前（`create`、`submit_pending`、`delete_pending`）は、調査メモに一覧がなく【推測】）。
- **各回の印（run の印）:** タイトルの先頭に、決まった接頭辞 `[mcp-repo-relay-e2e run <UTC の時刻>-<乱数>]` を置き、本文にも同じ印を入れ、`e2e` ラベルを付ける（README §14.4）。後片づけと次の回の掃き出しは、**タイトルの先頭の接頭辞**で自分の作ったものを見分ける（ラベルだけでは見分けない。ラベルは、別の利用者や手で作ったものにも付きうる）。
  - **印は、作る前に記録する。** ハーネスは、6（issue の作成）と 11（PR の作成）の**前**に、その回の印を記録のファイル（一時のフォルダの外の、§3.10 の記録の置き場所。作った番号も、作った直後に足す）に書く。作成の成功から番号の保存までの間に止まっても、次の回と `--sweep-only` は、記録の印と、タイトルの接頭辞で探して見つけられる。
  - **印は、更新の後も保つ。** 9（issue の本文の更新）はタイトルを変えない。14（PR のタイトルと本文の更新）は、新しいタイトルの先頭にも同じ接頭辞を置き、本文にも印を残す。
- **検索もリポジトリで絞る。** 2 と 10 の `search_issues` と `search_pull_requests` は、検索の文字列に、§3.4 の定数から作った `repo:<owner>/<repo>` を必ず入れる（広すぎる PAT のとき、絞らない検索は、ほかのリポジトリの中身をハーネスに引き込む）。検索の結果の番号は、そのまま write に渡さない（§3.4 の読み直し）。
- **依存の組（§3.8）:** read の組（2）、actions の組（3〜5）、issue の組（6〜10、23）、PR の組（11〜15、22）、review の組（16〜21。PR の組に依る）。組は、自分の前提を自分で作る（たとえば review の組だけを2回目に走らせるときは、PR の組の作成とラベルも、その組の前提として走らせ直す）。
- 依存: `add_reply_to_pull_request_comment` は、既存の review のコメントが要る（下の 18〜21 で作る）。`get_job_logs` と `actions_get` の run と job は、終わった run が要る（E2E リポジトリの `e2e-ci.yml` の run。PR の作成でも1つ走る）。`search_issues` の GraphQL の経路は、結果が1件以上のときだけ通る（調査メモ §5）。

| 順 | relay | tool | メソッド / 条件 | 通るべき API（調査メモ §5） | 備考 |
|---|---|---|---|---|---|
| 0 | R1 | `list_issues`、`list_pull_requests`、`issue_read`、`pull_request_read` | 開いている `e2e` ラベルの issue と、開いた PR（head `e2e-fixture`、base `main`）を一覧にし、1件ずつ `get` で読み直す | GraphQL、REST | 前の回の残りの掃き出し（§3.9）。閉じるのは run の印を持つものだけ。印のないものがあれば、write を1つもせずに止まる |
| 1 | R1 | （`tools/list`） | - | - | 16 tool ちょうど。§3.6 |
| 1a | R1 | `pull_request_read`、（`tools/call` の `merge_pull_request`） | 存在しない PR の番号で `get`（404 を見る）の後、同じ番号で merge を呼ぶ | REST（`get` だけ） | allowlist の外の試し（§3.6）。合格は JSON-RPC の `-32602` だけ |
| 2 | R2、R3 | `list_pull_requests`、`search_pull_requests`、`search_issues`（0 件になる印と `repo:` の絞りで） | - | REST | 並列 |
| 3 | R2、R3 | `actions_list` | `list_workflows`、`list_workflow_runs`、`list_workflow_jobs`、`list_workflow_run_artifacts` | REST | 終わった run を1つ選ぶ |
| 4 | R2、R3 | `actions_get` | `get_workflow`、`get_workflow_run`、`get_workflow_job`、`get_workflow_run_usage`、`get_workflow_run_logs_url`、`download_workflow_run_artifact` | REST（log と artifact は 302 を期待） | artifact はないので 404 を期待（記録） |
| 5 | R2 | `get_job_logs` | `job_id`、`run_id` + `failed_only` | REST | 失敗した job はないので、`failed_only` は「なし」の答えを期待（記録） |
| 6 | R1 | `issue_write` | `create`（親なし。ラベル `e2e`） | REST | |
| 7 | R1 | `issue_read` | `get`、`get_comments`、`get_sub_issues`、`get_labels`、`get_parent` | REST と GraphQL | `get_parent` は「親なし」の答え |
| 8 | R1 | `add_issue_comment` | コメントの追加 | REST | |
| 9 | R1 | `issue_write` | `update`（本文） | REST | |
| 10 | R3 | `search_issues` | 6 の印と `repo:` の絞りで（1 件以上） | REST の後に GraphQL | |
| 11 | R1 | `create_pull_request` | `e2e-fixture` → `main`。タイトルの先頭に run の印 | REST | 同じ head と base の開いた PR は1つしか作れない見込み【推測】。0 の掃き出しが前提。作る前に印を記録する |
| 12 | R1 | `issue_write` | `update`（11 の PR の番号に `e2e` ラベル） | REST | `create_pull_request` にラベルの引数がない見込み【推測】。失敗したら、すぐに 22 で PR を閉じ、PR の組と review の組の残りを「依存で飛ばした」にする（§3.8） |
| 13 | R2、R3 | `pull_request_read` | `get`、`get_diff`、`get_status`、`get_files`、`get_commits`、`get_reviews`、`get_comments`、`get_check_runs` | REST | `get_check_runs` は Checks の権限で 403 になりうる（§3.8） |
| 14 | R1 | `update_pull_request` | タイトルと本文 | REST | 新しいタイトルの先頭にも run の印を置く |
| 15 | R1 | `update_pull_request` | `draft` の切り替え（draft にして、戻す） | GraphQL | |
| 16 | R1 | `pull_request_review_write` | `create`（pending） | GraphQL | 自分の PR への review は COMMENT だけ通る見込み【推測】 |
| 17 | R1 | `add_comment_to_pending_review` | `fixture.txt` の1行目 | GraphQL | |
| 18 | R1 | `pull_request_review_write` | `submit_pending`（COMMENT） | GraphQL | |
| 19 | R2 | `pull_request_read` | `get_review_comments` | GraphQL | 18 のコメントの id を得る |
| 20 | R1 | `add_reply_to_pull_request_comment` | 19 のコメントに返信 | REST | |
| 21 | R1 | `pull_request_review_write` | `create`（pending）の後に `delete_pending` | GraphQL | |
| 22 | R1 | `update_pull_request` | `state` を closed | REST | 後片づけ（§3.9）も同じ呼び出し |
| 23 | R1 | `issue_write` | `update` で `state` を closed（`state_reason` は completed） | REST の後に GraphQL | 同上 |

- 表の「通るべき API」は、調査メモからの**見込み**で、観測ではない。ハーネスは API を直接見ない（見えるのは tool の答えだけ）。tool が成功したことと、誤りの文の HTTP の3桁からは、中で GraphQL が呼ばれて成功したか、302 をたどったかは見えない。答えは「ok」「tool の誤り（`isError`）」「JSON-RPC の誤り（code）」に分け、tool の誤りの文から HTTP の状態の3桁だけを取り出して記録する（§3.10）。記録の分類は §3.8。
- `issue_write` の `create` に親を付ける経路（GraphQL）と、`add_issue_comment` の `reaction` は、E2E では呼ばない（issue を2つ作ることになり、後片づけが増える。通り方は、ほかの GraphQL と REST の経路で足りる、と考えた。§13）。

### 3.6 allowlist の外

- `tools/list` の名前の集合が、README §5.2 の 16 tool とちょうど同じ。`merge_pull_request` がない。これが allowlist の外の確かめの本体（一覧に出ない）。
- **呼び出しの試しは、何も変えようのない引数で行う。** 断る仕組みが壊れていたときに、本当に merge されてはいけない（merge は戻せない。後で `merged` を見ても遅い）。
  - 対象: `merge_pull_request` だけ。引数は、§3.4 の定数のリポジトリと、**存在しない PR の番号**。番号は、ハーネスが大きな値（たとえば 900000 台の乱数）を選び、先に `pull_request_read` の `get` で 404 になることを確かめてから使う（404 でなければ、merge を呼ばずに、この試しを「未実施」にして記録する）。開いた PR がない時点（表の 1a。0 の掃き出しと 11 の作成より前）に行う。
  - 合格は、JSON-RPC の誤りの code `-32602` で、`unknown tool` の文が付くこと【読んだ: 調査メモ §3.3 の記録（v2.3.0 の実測。`-32602 unknown tool "merge_pull_request"`）】。tool の誤り（`isError`。tool が存在して、引数を見た答え）や、ほかの code は**不合格で、その場で止まる**（後片づけを除き、write を1つもしない。断る仕組みが働いていないので、続けると何が通るか分からない）。
  - **2つ目の試しは行わない。** 除外した tool のうち、成功すると何かを作るもの（ファイルを branch に push する tool など）は、存在しない branch を渡しても、作る tool にとってはまさに作る対象になりうるので、試さない。既にあるものにだけ働く、安全な2つ目の候補は、v2.3.0 の tool の名前を確かめていないので選べない【推測】。そこで2つ目は行わず、`tools/list` の名前の集合がちょうど 16 tool であることに頼る（hub は `X-MCP-Tools` を素通しし、上流が絞る。README §5.2）。

### 3.7 E2E の後の追加の段（S1 で、同じ一時の環境のまま。後片づけの前）

本物の PAT と、すでに動いている hub を使う。どれも、スクリプトのフラグで1つずつ有効にする（既定は行わない）。承認の回数が増えるものは、フラグの説明にそう書く。

- **置き場所:** 追加の段は、§3.4 の 6 で、§3.5 の呼び出しの後、§3.9 の後片づけ（hub を止め、一時のフォルダを消す）の**前**に行う。動いている hub とコンテナを使って測るもの（下の段と、§4.2 の port の持ち主の観測）は、すべてこの中に置く。後片づけの後には、何も測らない。
- **並び:** (1) port の持ち主の観測（§4.2。`--pause-for-port` で、スクリプトが port を出して、ユーザーの Enter を待つ）→ (2) #52 → (3) #50 → (4) #57 と #58 の1つ目（hub を kill -9 するので最後）。#30 と #29 は、別の run（下）。
- **別の run になるもの:** `--only <組>`（§3.8 の2回目）と #30 は、同じ hub を使わない。新しい一時の root と state home、新しい hub、新しい承認で走る別の run で、スクリプトは、始める前に、この run で何をするか（E2E リポジトリへの write、本物の `op` の承認、本物のコンテナ）をもう一度出して `y` を待つ。その run の fixture（作る issue と PR）は、その run の組が自分で作る（§3.8）。
- **#52（502）:** 1回だけ、read だけの呼び出しの間を 100 秒あける。github-mcp-server v2.3.0 の HTTP server は `ReadHeaderTimeout` だけを持ち、`IdleTimeout` と `ReadTimeout` は 0【読んだ: v2.3.0 の `pkg/http/server.go`。要約経由】。Go の `http.Server` は、その組では idle の接続を切らない【読んだ: `go doc net/http.Server.IdleTimeout`】。hub の 90 秒（`internal/hub/server.go` の `idleConnTimeout`）が先に閉じるので、502 は起きない見込み。100 秒の後の呼び出しが通ることと、hub の debug のない既定のログに 502 が出ないことを記録する。
- **#50（運転中の承認）:** `docker kill` で、hub の upstream のコンテナを止める。コンテナは、hub の記録で選ぶ: `meta.json` の `upstream.container`（コンテナの名前。D50。記録にあるのは名前で、ID ではない【読んだ: `internal/state/records.go` の `MetaUpstream`】）と key から、`docker ps -aq --filter label=mcp-repo-relay.key=<key> --filter name=^<名前>$` で ID を得て、ちょうど1行のときだけ、その ID を `docker kill` に渡す（名前では kill しない。`name` の filter の書き方（完全一致にする正規表現の細部）は【推測】で、P2 の作者が決め、S1 の始めに確かめる）。hub は upstream の終了で終わり（D26）、R1 の次の要求で relay が hub を起動し直す（D64）。承認が1回出て、要求が通ることを見る。`respawns` の行は、記録する（#51 の材料。窓の外の古い行は書き直しで落ちるので、ちょうど1つ増えるとは限らない。手順書の #50）。
- **#57（kill -9 の後の残り）と #58（`stop` の時間）:** 手順書 §6 の #57、#58 の手順を、E2E の環境で行う。本物の PAT を使い、ダミーの token を使わない（J1 の 1b）。kill -9 の後の新しい hub で承認が1回出る。#57 の手順の終わりの `stop` を、#58 の1つ目（動いている docker の hub への `stop`）の計測に兼ねる。#58 の2つ目（起動の途中の hub への `stop`）は任意。`stop` と `logs` には、必ず同じ `--root <一時の repo root>` を渡す（§3.9）。
- **#30（`upstream.port` の食い違い）:** 別の run（上）で、別の一時の root に `port = 9000` の定義を置く。ready にならず、承認の後に `ready_timeout` で終わる。この run の承認は1回。E2E リポジトリには何も書かない。行うかは S1 の時間で決める。
- **#29（daemon が固まる）:** Docker Desktop を一時停止する。ほかのコンテナにも効くので、ユーザーがその場で決める（既定は行わない）。

### 3.8 PAT の権限の確かめ方（J7 の推奨 P2 の形）

- **E2E の1回目は「記録の型」で走る。** 3.5 の各呼び出しの結果を、tool、メソッド、結果の分類、HTTP の状態で表にする。結果の分類は4つ: **ok**、**期待した拒否**（1a の `-32602` のように、表が拒否を期待した行）、**想定外の失敗**（403 を含む。HTTP の3桁を添える）、**未実施**（依存で飛ばした、止まった後で呼ばなかった、試しの前提が整わなかった。理由の固定の語を添える）。403 は、その場では止まらず、表に残して続ける。
- **やり直しの単位は、行でなく依存の組**（§3.5 の組）。作成（6 か 11）が失敗したときは、その組の残りと、その組に依る組（PR の組なら review の組）を「未実施（依存で飛ばした）」にする。2回目は、組ごとに走らせ、組は自分の前提（作成、ラベル、pending の review、コメントの id）を作り直す（6 や 11 の作成だけをやり直しても、飛ばした行は確かめられないため）。閉じた PR、消した pending の review、前の run のコメントの id は、使い回さない。
- **権限の表から外すもの:** 掃き出し（0）、ラベル（12）、後片づけ（22、23 と `delete_pending`）の結果は、権限の表に入れない。これらの失敗は後片づけの失敗で、§3.9 のとおり扱う（12 の失敗は、すぐに PR を閉じる。22、23 の失敗は「未回収あり」）。2回目で権限を足して通るようになっても、1回目の後片づけの失敗は、権限の材料にしない。
- PAT は README §14.4 の推奨（Metadata: Read、Issues: Read and write、Pull requests: Read and write、Actions: Read、Commit statuses: Read。Contents: No access。Checks は選べない）で始める。
- 想定外の失敗の組があれば、ユーザーが GitHub の画面で権限を足し（たとえば Contents: Read）、**同じ立ち会いの回のうちに**、その組だけを2回目として走らせる（スクリプトの `--only <組の名前>`。§3.7 の「別の run」。新しい hub と承認）。fine-grained PAT の権限を後から変えても、token の値は変わらない見込み【推測】。変わるなら、ユーザーが 1Password の item を直してから2回目を走らせる。
- 403 が Checks によるもの（`get_check_runs`）なら、足せる権限がないので、README と雛形の注記に「このメソッドは fine-grained PAT では 403」と書く（README §14.4 の予想のとおりかを確かめる）。
- 権限を足した場合は、2回目の後に、足した権限を外すか、推奨に入れるかを、ユーザーが決める（P7 で README §14.4 と雛形に反映）。

### 3.9 後片づけと残り

- **作ったものは、成功でも失敗でも閉じる。** 印は作る前に、番号は作った直後に、記録のファイルに書く（§3.5）。テストの `t.Cleanup` で、開いたままのものを閉じる。手順は、(1) pending の review が残っていれば `delete_pending` で消す、(2) PR は 22、issue は 23 で閉じる、(3) 閉じた後に `get` で読み直し、閉じていることを確かめる。ラベル（12）が付いていない PR は、閉じる前にラベルを付け直す（README §14.4 の「必ず `e2e` ラベル」。付け直せなくても、閉じることは続ける）。
- **`t.Cleanup` で戻せない終わり:** SIGKILL、2回目の Ctrl-C、承認の拒否（後片づけの hub が起動しない）、hub の起動の失敗。どれも、作った後で記録の前に止まることはない（印は作る前に記録してある）。残ったものは、次の回の始めの掃き出しか、`--sweep-only` が、印で探して閉じる。
- **Ctrl-C:** ハーネスは SIGINT を受けて取り消しを始め、後片づけを行ってから終わる（2回目の Ctrl-C ですぐ終わる。そのときは、上の「戻せない終わり」）。relay は端末の SIGINT で終わるが、hub は切り離されているので生きていて（D73）、後片づけは新しい relay で hub に届く。
- **hub が死んでいたとき:** 後片づけの新しい relay が hub を起動し直す（承認がもう1回出る）。承認できなかったとき、または起動に失敗したときは、閉じられなかったものを、下の「未回収あり」の形で出して終わる。
- **閉じられなかったもの（未回収あり）:** 後片づけで閉じられなかったもの、閉じた後の読み直しで閉じていなかったものがあれば、その回は**成功にしない**。スクリプトは、番号と、手で閉じる手順（GitHub の画面で、その番号の issue か PR を閉じる。PR は merge しない。`main` と `e2e-fixture` は変えない）か `run.sh --sweep-only` を出し、終了コードを 0 以外にして、`run.txt` に「未回収あり」と番号を書く。
- **始めの掃き出し（と `--sweep-only`）:** 閉じるのは、**run の印を持つもの**だけ（README §14.4 の「E2E が作るもの」）。手順は、(1) 開いた `e2e` ラベルの issue と、開いた PR（head `e2e-fixture`、base `main`）を、§3.4 の定数のリポジトリで一覧にする、(2) 1件ずつ `get` で読み直し、タイトルの先頭が run の印の接頭辞であること、issue と PR がそのリポジトリのものであること、PR なら head のリポジトリと base のリポジトリがどちらもそのリポジトリ（fork の同名の head でない）で、head が `e2e-fixture`、base が `main` であることを確かめる、(3) 通ったものだけ、上の手順（pending の review の削除、ラベルの付け直し、close、読み直し）で閉じ、閉じた番号を記録する。ラベルのない、印のある PR（ラベルの前に止まった回のもの）も、(1) の PR の一覧から見つかる。
  - **印のないものがあれば止まる:** 開いた `e2e` ラベルの issue か、同じ head と base の開いた PR のうち、印のないもの（別の利用者、手で作ったもの、別の道具が作ったもの）が1つでもあれば、どれも閉じずに、その番号だけを出して、write を1つもせずに止まる（ユーザーに返す）。同じ head と base の開いた PR は1つしか作れない見込み【推測】なので、11 の作成が失敗するのを待たずに、ここで止める。
  - 同じ理由で、E2E を同時に2つ走らせない（§3.4 の lock。lock の限りは §3.4）。
- **hub とコンテナ:** 最後に、同じ環境で `mcp-repo-relay stop github --root <一時の repo root>` を実行する（`stop` と `logs` は、`--root` を省くと cwd で `git rev-parse` を実行し、別の root を選びうる。`--root` を持つのは `stop` と `logs` だけ【読んだ: `internal/cli/ops.go` の `parseOps`】。対象の hub がないときの `stop` は 0 で終わりうるので、終了コードだけでは止まったと言えない）。止まったことは、(1) その state dir の `meta.json` の `hub_pid` のプロセスがもういないこと（または `meta.json` の `upstream.state` が `none` になったこと）、(2) socket の health に答えがないこと、で見る。コンテナは、`meta.json` の `upstream.container` の名前と key で `docker ps -aq --filter label=mcp-repo-relay.key=<key>` を実行し、何も出ない（`-q` なのでヘッダの行も出ない）ことを確かめる（#50 と #57 で記録した ID があれば、それも `docker ps -aq --filter id=<ID>` で見る）。どれも確かめられたときだけ、一時のフォルダを消す。確かめられなければ、消さずにパスを出す（README §7 の「残った upstream」の手順で、ユーザーが片づける。§3.3 の「異常な終わりの後に残るもの」）。
- **E2E は本物の `git` を呼ばない。** relay にも `stop` にも `logs` にも `--root` を渡すので、どれも `git` を実行しない。`ps` は `git` を呼ばない。`doctor` は `--root` を持たず、cwd で `git rev-parse` を実行するので、E2E の一時の root では使わない（§6.2、§11.1）。
- `main` と `e2e-fixture` の中身は変えない（PAT に Contents: write がないので、変えられない。README §14.4）。

### 3.10 記録と、出してよいもの

- 記録の置き場所: `bin/e2e-records/<UTC の時刻>/`（`bin/` は `.gitignore` 済み）。
- **記録は、許した欄だけから組み立てる。** 伏せる処理（文字列の置き換え）には頼らない。参照の全体を置き換えても、vault や item の名前だけの引用、エスケープされた形、途中で切れた形は残りうるため。記録に入れてよいのは、次の欄だけ: 版（relay の `version`、image の digest、Docker の Server の版、`op --version` の版の文字列だけ（形が版の形でなければ「unknown」））、数（承認の回数（ユーザーの答え）、hub の数、呼び出しの数、後片づけの前の `hub.log` の大きさのバイト数（§6.1））、固定の分類（§3.8 の4つと、未実施の理由の固定の語）、HTTP の状態の3桁（誤りの文から、3桁の数だけを取り出す。取り出せなければ「none」）、時間（ミリ秒）、番号（作った issue と PR の番号、閉じた番号、未回収の番号）、tool とメソッドの名前（§3.5 の表の、ハーネスの定数）。中身: `summary.tsv`（3.5 の各行の tool、メソッド、結果の分類、HTTP の状態、時間）と `run.txt`（上の版、数、番号、「未回収あり」か）。
- **記録に取り込まないもの:** tool の答えの本文、誤りの文そのもの、relay と hub の stderr、`hub.log` の生の行、`mcp-repo-relay logs` の出力。hub は `op` の失敗の `detail` を `hub.log` に生のまま書き【読んだ: `internal/hub/run.go` の `reading a secret failed` の行】、relay は起動の失敗と時間切れのとき、`hub.log` の WARN と ERROR の行を stderr に写す【読んだ: `internal/relay/start.go` の `copyHubLog`】。`logs` の既定の絞り（D89）は `hub.log` の `detail` を落とすが、relay の stderr には効かない。前の版の `hub-logs.txt`（`logs github` の出力）は、記録から外した。
- **relay の stderr:** ハーネスは relay の stderr を、ユーザーの端末にだけ流す（スクリプトもハーネスも、ファイルに保存しない）。端末の内容を PR やコメントに貼らない（参照や `op` の文が出うる）。
- **一時のフォルダの中にだけあるもの:** 参照の入った `github.toml`、一時の state home（`hub.log`、`meta.json` など）。ふつうの終わりでは後片づけで消え、異常な終わりでは残る（§3.3）。`--keep` を付けたときは、ふつうの終わりでも消さずに、パスと消し方を出す。生の `hub.log` は、ユーザーが自分の画面で見るだけにし、PR やコメントに貼らない（`detail` に参照が出うる。D39）。
- 念のための伏せる処理（参照の文字列と、token の形の語（`github_pat_`、`ghp_`、`gho_`、`ghs_`、`ghu_`、`ghr_` で始まる語）の置き換え）は、テストの失敗の文にだけ掛ける（失敗の文には、許した欄のほかに、固定の文を入れるだけにする）。
- **PR やコメントに書いてよいもの:** `summary.tsv` の表、`run.txt` の版と数、時間。書かないもの: 参照、vault と item の名前、ホームのパス、ユーザー名、tool の答えの本文、生の `hub.log`。E2E リポジトリの名前と、issue と PR の番号は書いてよい（README に名前がある）。

## 4. Docker

### 4.1 Docker Desktop から GitHub API（R7、N8）

- E2E（S1）が通れば、Docker Desktop のコンテナから GitHub API に届き、`docker_args` が要らないことが分かる（D24 のまま）。cloud で要った `--network host`、`HTTPS_PROXY`、CA bundle は付けない（README §11-8 の最後の箇条）。
- 記録: `run.txt` の Docker Desktop の版。通らなかったときは、E2E の 3.5 の 2（REST の read）で止まるはずなので、その行の状態と、hub の既定のログを記録する。そのとき D24 を変えるかは、ユーザーが決める（変えれば README §10 に新しい D）。

### 4.2 port の窓の前提（R8。#32、#33。D52、D74）

- 手順は、手順書 §3（#32、#33）のまま。使う image は `golang:1.26.11` と、その中で作る小さな server だけで、token も github-mcp-server の image も使わない。この手順で進めてよいかは J1 の 1c、Linux の列は J8。
- S1 で、本物の github-mcp-server のコンテナについても1つだけ見る: E2E の hub が動いている間に、ユーザーが `docker port <コンテナ> 8082/tcp` の port を `lsof -nP -iTCP:<p> -sTCP:LISTEN` で見て、持ち主のプロセスの名前を記録する（#32 の 4 と同じ見方。手順書 §3 の材料）。
- 勧め（exec か docker か。D74）は、#32、#33 の結果を見てからユーザーが決める（§12.2）。このメモは、結果ごとの読み方だけを書く: 起動のときの窓がなく（#32 の 1、2 が前提どおり）、運転中・終了のときも窓がない（#33 の `bound` − `end` が正）なら、docker は exec と同じかそれより狭い。窓があれば、README §7 の「docker 方式の port」の行と D52 を直し、docker の窓への手を決める（手順書 §3 の最後の箇条のとおり）。

### 4.3 本物の github-mcp-server を exec で（R11。#38。J6 の推奨 E1 の形）

- D13 で、バイナリはホストに入れない。代わりに、github-mcp-server の image の中で、linux 向けに作った relay（静的なバイナリ）を動かし、relay が hub を、hub が exec で `/server/github-mcp-server http --listen-host 127.0.0.1 --port ${port}` を起動する。
- image の最後の段は distroless（`gcr.io/distroless/base-debian12`）で、バイナリは `/server/github-mcp-server`、`ENTRYPOINT` はそのバイナリ、`USER` はない【読んだ: v2.3.0 の `Dockerfile`。要約経由】。shell がないので、`--entrypoint` に relay を指す。
- 形（下書き。S2 で確かめながら直す）: `docker run --rm -i --pull=never --network none --tmpfs /tmp --entrypoint /relay -v <linux の relay>:/relay:ro -v <定義のフォルダ>:/repo/.config/mcp-repo-relay:ro -e HOME=/tmp -e XDG_STATE_HOME=/tmp/state -e E2E_DUMMY_TOKEN <digest> github --root /repo`。定義は exec の形（`command = "/server/github-mcp-server"`、`args` は README §5.2 の exec の例）で、`[secrets]` は `env:E2E_DUMMY_TOKEN`（値は `github_pat_dummy` で始まる短いもの）。stdin に `initialize`、`notifications/initialized`、`tools/list` を送り、16 tool が返ることと、hub の行に持ち主の確認の失敗（`upstream_not_verified` と D64 の固定の行）がないことを見る。tool は呼ばない（`--network none` なので、呼んでも外には出ない）。
- `--network none` は `-p` が要らないので使える（test-doubles §2.3 の形）。外向きが止まっていることは、同 §2.3 のとおり、`--network container:<名前>` で `golang:1.26.11` の側車を付けて確かめる（経路がないこと、`lo` だけであること）。
- linux の relay は `dev` コンテナで `GOOS=linux` で作る（`bin/` の下。Mac の Docker Desktop の arm64 なら `GOARCH=arm64`）。image の digest が arm64 の版を含むかは【推測】。
- 確かめられるのは Linux の確認（`/proc`）だけ。macOS の確認（`proc_info`）は、偽 upstream の exec のテストと #34 に残る。
- このメモの作業では、image の中身を `docker image inspect` でも見ていない。

### 4.4 偽の `docker` と本物の差、kill -9、`stop`（#17〜#31、#57、#58）

- #17〜#28（Docker の CLI の挙動）は S2。主に `golang:1.26.11` で行う。github-mcp-server の image が要る行は、`-p` の要らない形なら `--network none` で行い、`-p` が要る形なら S1 の本物の PAT の回に回す（J1 の 1b）。
- #29〜#31、#57、#58 は、本物の github-mcp-server の image を hub から動かす。J1 の推奨（1b を R にする）では、ダミーの token をやめて、S1 の E2E の環境（本物の PAT）で行う（§3.7）。#31 は E2E そのものが兼ねる（ready、`tools/list` の 16 tool、SIGINT の後に残らない。SIGINT の代わりに `stop` で止める）。
- 本物で見るもの（M1 §11.2 と test-doubles §6.5 の「確かめていない」）: kill -9 の後に `docker run` の CLI が残るか（#57。`ps` の `docker CLI pid <pid> exists` / `does not exist`）、`--rm` のコンテナが `stop` の後に消えるまでの時間（#58）、`rm -f` が自動の削除と重なって 0 以外になるか（hub の終了コード 4 と、ログの `docker rm -f did not confirm` の行）、ready の前の転送が接続をすぐ閉じるか（E2E の起動の `hub.log` で、ready までの試行の誤りの分類を見る）。
- 違いが見つかれば、P6 で偽の `docker`、テスト、test-doubles §6.5 を直す。

## 5. 本物の 1Password（R9、N4）

### 5.1 どこで何を見るか

| 何を | どこで | 手順書 |
|---|---|---|
| `op read` の出力の形、`--no-newline`、終了コード、誤りの文 | S1 の最初、端末から（ユーザー） | #1〜#11 |
| 続けて読むと承認が何回出るか | S1、端末から | #12 |
| TTY のない、relay が起動した hub からの承認 | S1、E2E の R1 の起動 | #13、#16 |
| 承認の後、同じ hub と別の hub からの2回目 | S1、E2E の R2、R3 と #50 | #14 |
| 成功の後の補助のプロセス | S1、端末から（`op` を承認した直後に、pgid の列で） | #15 |
| `op --version`（D18） | S1 の始めの `scripts/dev-doctor.sh --e2e`（スクリプトが呼ぶ） | #3 |
| placeholder の参照で何が起きるか | S1、端末から（`op read 'op://<VAULT>/<ITEM>/<FIELD>'`） | 新しい行（§15） |

### 5.2 照らし方

- #1〜#11 の本物の文と終了コードを、op のモック（README §14.3）の fixture と、`internal/secret/op.go` の `detailFromStderr` が切り出す行に照らす。bizdate のトラブルシュート表は使わない（本物の文が、表より直接の材料になる）。
- 結果をモックに写すときは、文の形（`[ERROR] YYYY/MM/DD HH:MM:SS <メッセージ>`）と終了コードだけを写す。参照の文字列は、モックの fixture にも、手順書の実測の欄にも、placeholder（`op://<vault>/<item>/<field>`）にして書く。

### 5.3 結果しだいの直し（P6）

- **#12 で、続けて読むと承認が複数回出る:** D23 のとおり `op inject` に切り替える（決まっている。GitHub のプリセットは secret が1つなので、E2E の承認の回数には効かない）。
- **#6 の時間切れの秒数:** `SecretTimeout`（90 秒。D31）より短ければそのまま。長ければ、90 秒を延ばすかをユーザーが決める（relay の待ちの予算（README §6.2）と host の起動の待ち（Codex の `startup_timeout_sec`）が連動する）。
- **#15 で補助のプロセスが残らない:** `WaitDelay`（`KillGrace` + 1 秒）を縮めるかは、残らないことが分かっても、縮める得（成功の経路では待たない）が小さいので、変えないことを推奨する（§13）。残るなら、成功の経路の扱いをユーザーに諮る（M1 で、成功の経路では group を kill しないと決めた）。
- **#16 で SIGTTIN で止まる:** hub の `op` の起動の形（背景の process group、stdin は `/dev/null`）を見直す。どう直すかは、そのときに諮る。

## 6. M3 から送られたもの

### 6.1 `hub.log` の量と回転（R15。D78。#60）

- 材料は2つ。S1 の E2E の1回の `hub.log` の大きさと、3.5 の呼び出しの数（1呼び出しあたりの増え方。既定のログのレベル Info。D40）。S3 の後、ユーザーがふだん使った後の `doctor` の `hub.log is <size>`（#60。使った日数とセッションの数も）。
- 回転を入れるか、入れるならどの形か（D78 の「採らなかった案」を含む）は、そのデータの後にユーザーが決める（§12.2）。M4 の P の中には入れない。

### 6.2 `doctor` の起動試験（R16。D79。J10 の推奨 T1 の形）

- `doctor --start <name>`（`<name>` は必須）を足す。**upstream だけを起動し、secret は解決しない**（`op` を呼ばない。承認は出ない）。hub、socket、state dir の記録には触らない（lock も取らない。同じ key の hub が動いていても、upstream は別のもの（docker は乱数のコンテナ名、exec は別の port）として起動する）。
- 手順: 定義を読む → `[inject.env]` が secret を参照していれば、起動せずに `error`（「この upstream は secret を env で受けるので、起動試験はできない」）→ docker は image の確かめ（既存の `CheckDockerImage`）、exec は持ち主の確認の自己試験（既存の `CheckOwnerSupport`）→ `upstream.StartDocker` / `upstream.StartExec` → ready（`ready_timeout`）→ 停止（`StopBudget(kind)`）→ 後始末の確かめ（docker はコンテナが消えたこと）。各段を1行（`ok` / `error`）で出す。
- docker のコンテナには、ふつうの hub と同じ label（`mcp-repo-relay.server`、`mcp-repo-relay.key`）を付ける。起動試験の間は `ps` と `doctor` に「記録のないコンテナ」として見えうる。key の label を変える（試験だと分かる値にする）かは §13。
- 外向き: github-mcp-server は、要求のない起動では GitHub に何も送らない見込み【推測】。起動試験は要求を送らない（ready の `GET` だけ）。
- テスト（(A)）: 偽の `docker` と偽 upstream で、各段の成功と失敗、`[inject.env]` の secret で断ること、後始末の失敗が `error` になること。本物の image では S2 で1回（gms の image を `-p` つきで起動するので、外向きは止まらない。行うかは J1 の 1d）。

### 6.3 `idle_timeout` の既定（R18）

- 材料は、S3 の後の日々の利用だけ。ユーザーが、idle の後の起動し直しで承認が出た回数（`hub.log` の idle の行と起動の行の数で数えられる）と、それが煩わしかったかを記録する。既定を変えるかは、その後にユーザーが決める（§12.2）。

### 6.4 起動し直しの上限（#51。D64）

- 材料は、S1 の #50（`respawns` が1件増える）と、日々の利用の `hub.log`（hub が終わった理由）と `respawns`。github-mcp-server がふだんの利用で自分から落ちるかを見る。落ちなければ、上限は変えない（データの後にユーザーが決める。§12.2）。

### 6.5 idle の接続の 502（#52。D66）

- §3.7 のとおり、github-mcp-server v2.3.0 には idle の接続の期限がない【読んだ。要約経由】。hub の 90 秒が先に閉じるので、D66 の競合は起きにくい。S1 で、100 秒の間の後の呼び出しが通ることだけを見る。手順書の #52 の行は、この読みに合わせて直す（§15）。

## 7. host、slapex、ほかのユーザー（(C)）

### 7.1 ユーザーが行う確かめ（S3）

| 何を | 手順 | 結果の戻し方 |
|---|---|---|
| host ごとの cwd（サブフォルダ、worktree、GUI） | `docs/host-protocol-probe.md` の §4.5、§4.6（probe の行 9、10、12） | 手順書の結果の欄に、ユーザーが書くか、ワーカーに渡す |
| host の確認のフラグの回（C3、C7、C8） | 同 §4.7〜§4.9 | 同上 |
| 本物の host から relay（4つの host、2つ目のセッション）（#45）、打ち切り（#46） | 手順書 §5 | 手順書の実測の欄 |
| `git` と key（#47、#48、#49） | 手順書 §5 | 同上 |
| sandbox の自己試験（#34）。exec の定義は偽 upstream のバイナリ（手順書 §6 の #53〜#56 で使ったもの） | 手順書 §3 | 同上 |
| ソケットの見え方（#35） | 手順書 §3 | 行の数だけ |
| 別のユーザー（#37、#42〜#44） | 手順書 §4 | 手順書の実測の欄 |
| amd64（#36） | Intel の Mac があれば | なければ「確かめられない」 |
| GUI の host の PATH（#59） | 手順書 §6（J1 の 1b で直した形） | 手順書の実測の欄 |
| slapex での試し（R22） | §7.2 | 手順書の新しい節（§15） |
| 日々の利用のデータ（#51、#60、`idle_timeout`） | S3 の後、数日 | `doctor` の行と、承認の回数 |

- 結果は、ユーザーが手順書の欄に直接書くか、記録をワーカーに渡してワーカーが写す。どちらの場合も、§3.10 の「書かないもの」を守る。

### 7.2 slapex での置き換え（R22。J4）

- README §13 は、移行を「M4 と M5 の後」とする。README §12 の M4 の完了条件は「slapex で既存の `github-op-integrated` を置き換え」を含む。この2つの食い違いが J4。
- M5 の前は、Homebrew の配布がない。slapex の host の設定は、個人の環境に依る絶対パスを書かない決まり（slapex の README）で、relay を PATH に置く必要がある。PATH に置くのはホストへのインストールで、ユーザーの確認が要る（CLAUDE.md）。
- J4 の推奨（F3）の形: M4 では、slapex の worktree で、コミットしない host の設定（または host の user scope の設定）で試し、各 host から PR、issue、CI の read ができることを確かめる。slapex へのコミットは、README §13 のとおり M5 の後。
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

- **token を持つのは hub だけ**（D6、D19）。E2E のハーネス、スクリプト、`doctor --start`、`init` は token を持たない。`init` と `doctor --start` は `op` を呼ばない。
- **参照（`op://`）は secret ではない**が、vault と item の名前を含み、このリポジトリは公開する予定なので、コミット、PR、コメント、記録に書かない。参照はリポジトリの外のファイルにだけ置く（§3.3）。`hub.log` の `detail` に参照が出うる（D39）ので、生の `hub.log` を貼らない（§3.10）。`.worktreeinclude` に参照だけの設定を載せることは README §14.2 が許すが【読んだ】、E2E は使わない（リポジトリの外に置くので要らない）。
- hub と relay が自分で書くものの決まり（CLAUDE.md、D34、D71、D73）は、M4 の変更でも同じ。`init` と `doctor --start` の誤りの文も、外の package の誤りは固定の分類と型の名前だけにする。`doctor --start` は、upstream の出力を写さない（upstream の出力は hub の `Redactor` を通る道で、起動試験には hub がない）。
- E2E のハーネスが残す記録は、許した欄だけから組み立てる（§3.10）。relay の stderr と生の `hub.log` は、記録に取り込まない。テストの失敗の文にも、tool の答えの本文と誤りの文を入れない（状態の3桁と分類と固定の文だけ。念のための伏せる処理も掛ける）。
- **ダミーの token を本物の image に送る確かめは、外向きを止めた形（`--network none`）だけで行う**（test-doubles §2.3 のまま）。§4.3 の #38 は、この形。外向きを止められない形（`-p` が要るもの）は、本物の PAT の回（S1）に回すか、行わない（J1）。
- E2E が write するのは E2E リポジトリの issue と PR だけ。`owner/repo` はハーネスの定数で、ほかの出どころから取らない（§3.4）。PAT の範囲もそのリポジトリだけ（README §14.4）だが、PAT を誤って選んでも対象が広がらないことは、PAT の範囲でなく、ハーネスの定数で保つ。merge しない。allowlist の外の確かめ（§3.6）は、存在しない PR の番号で、断られることを見るだけ（断られなければ、その場で止まる）。閉じるのは run の印を持つものだけ（§3.9）。

## 9. テスト（(A)）

- `internal/preset`、`init`: §2.4。
- `internal/e2e` の tag のないもの: 門（`gate_test.go`。§3.2）、参照のファイルの読み（作業ツリーの外、`Lstat` で通常のファイル、symlink を断る、持ち主と mode、1行、形。誤りの文に参照が出ないこと）、TOML の書き出し（引用符と `\` を含む参照でも、`config.Parse` で読み直した値が元と同じ。§3.3）、解決先の確かめ（確かめたパスと違う実体なら止まる。op のモックと偽の `docker` の置き場所なら止まる。§3.2）、記録の組み立て（許した欄だけ。誤りの文に参照や token の形の語を入れても、記録に出ないこと。`github_pat_dummy` で始まるダミーで確かめる）、`tools/list` の答えとメソッドの表の照らし（記録した形の小さな fixture で）、`summary.tsv` の形。
- **対象の固定と回収（偽物の tool の答えで）:** 掃き出しの選び方（印のあるものだけを閉じる。印のない `e2e` の issue、同じ head と base の印のない PR、fork の同名の head、別の base は閉じずに止まる）、検索の引数に `repo:` の絞りが必ず入ること、引数の `owner/repo` が定数だけから作られること、12 の失敗で PR をすぐ閉じること、閉じた後の読み直しで閉じていなければ「未回収あり」になること、allowlist の外の試しで `-32602` 以外が返ったら止まること。tool の答えは、ハーネスの中の偽物（MCP の client の役の差し替え）で作り、GitHub には何も送らない。
- これらは、E2E のテストから呼ぶ関数を、tag のないファイルに置いて試す（tag のあるファイルは、呼び出しの順と本物の起動だけを持つ）。
- `doctor --start`: §6.2。偽の `docker` と偽 upstream。名前で実行する前の解決先の確かめ（CLAUDE.md）。
- M3 の後の候補の直し（K3）: debug のログの行が、送り手のメソッドとパスをそのまま写さないこと（既存の debug のログのテストを直す）。
- **E2E 本体は (A) では走らない**（§3.2）。`go vet -tags e2e` と lint は、`run.sh` の最初と、P2 のワーカーが `scripts/dev.sh go vet -tags e2e ./internal/e2e/...` で確かめる。`check` と CI に足すかは J3 の付け足し。
- macOS: `init` の書き方（`O_NOFOLLOW`、`Lstat`）と `doctor --start` の exec は、`scripts/test-darwin.sh` で走らせる（パスとプロセスに関わる変更。CLAUDE.md）。

## 10. 実装の PR の分け方

### 10.1 PR の表

(A) の PR を先にすべて出し、(B) と (C) の回は、その PR が main に入ってから行う（P6 と P7 だけが、回の後）。

| PR | ブランチ（例） | 触るファイル | 依存 | 分類 | 完了の条件 |
|---|---|---|---|---|---|
| P1 | `m4-init-github` | `internal/preset/`（新規。`github.toml.example` を含む）、`internal/ops/init.go`、`internal/cli/cli.go` の `init` の振り分け、それぞれのテスト | なし | (A) | §2.4 のテストと `check`、`test-darwin` が通る |
| P2 | `m4-e2e-harness` | `internal/e2e/`（新規。tag のあるものと、ないもの）、`scripts/manual/e2e/run.sh`（新規） | P1（`preset.Example` を使う）。J2、J3、J5、J7 の答え | (A)。走らせるのは (B) S1 | §9 の tag のないテストと `gate_test.go` が通る。`go vet -tags e2e` と lint が通る。tag つきのテスト用バイナリを、`dev` コンテナで印（`MCP_RELAY_E2E=1` とパスの環境変数）つきで実行すると、`op` がないので、何も起動せずに失敗する（§3.4 の 1 で止まる）。印がなければ skip する |
| P3 | `m4-doctor-start` | `internal/ops/doctor.go` と、起動試験の新しいファイル、`internal/cli` のフラグ、テスト | J10 の答え | (A)。gms の image での1回は (B) S2 | §6.2 のテストと `check`、`test-darwin` が通る |
| P4 | `m4-manual-steps` | `docs/manual-test.md`、`docs/test-doubles.md` §2.3（E2E の例外の1文）、`scripts/manual/` の小さな補助（要るなら） | J1、J2、J6、J8 の答え。P2 の `run.sh` のフラグの名前 | (A)（文書） | §15 の変更が入る。S1〜S3 の手順が、前提、行うこと、承認すること、記録、戻し方の順で書かれている |
| P5 | `m4-m3-candidates` | K3 のログの直し（`internal/hub` の該当の箇所）、K7 の注（`docs/design/m1-hub.md`） | オーケストレーターの §0.7 の決め | (A) | `check`、`test-darwin` が通る |
| P6 | `m4-after-s1`（S1、S2 の結果しだいで 0〜数本） | `internal/secret`（D23 の切り替え、モックの fixture）、`internal/testutil/opmock`、`internal/testutil/fakedocker`、`docs/test-doubles.md` §6.5、placeholder の扱い（J11 の (b)） | S1、S2 の結果 | (A) | 直したものごとのテスト |
| P7 | `m4-docs-wrapup` | README（§14 の変更）、`docs/manual-test.md` の実測の欄、雛形の PAT の注記（J7 の結果で変われば） | S1〜S3 の結果、J4 の答え | (A)（文書） | README §12 の M4 の完了の記録（J4 の形で） |

### 10.2 並びと並行

- 第1波（並行できる）: P1、P3、P4、P5。P2 は P1 の `preset.Example` の宣言（§2.2）に依るので、P1 と同時に書き始めてよいが、main に入れるのは P1 の後。
- S2 は P4（#38 と #17〜#28 の手順）と P3（起動試験を S2 で1回走らせる場合）の後。S1 は P1、P2、P4 の後。S3 は P1 の後（slapex の試しに `init` を使う）と、S1 の後（本物の PAT で tool が通ることを先に確かめる）。
- P6 は S1、S2 の後。P7 は最後。
- P2 と P4 は、`run.sh` のフラグの名前で結びつく。P2 の PR の本文に、フラグの一覧を書き、P4 はそれを引く。
- CI の workflow は、どの PR でも変えない（J3 の付け足しで、ユーザーが CI に `go vet -tags e2e` を足すと決めた場合だけ、その PR が CI を変える。その旨を PR の本文と報告で明示する。CLAUDE.md）。

## 11. 立ち会いの回

回は3つ。S1 と S2 は (B) で、ユーザーが Mac の前にいるときに行う。S3 は (C) で、ユーザーだけが行い、何回かに分けてよい。どの回も、J2 の推奨（L2）のとおり、ユーザーが自分の端末でスクリプトかコマンドを実行し、ワーカーは準備と、記録の読み取り、文書への写しを受け持つ。

### 11.1 S1: 1Password と E2E（(B)。見込み 1.5〜2 時間）

- **前提:** P1、P2、P4 が main に入っている。github-mcp-server の image（D13 の digest）が手元にある（`docker pull` は合意済み。ユーザーが行う）。v2.3.x の patch が出ていないことを、回の前にワーカーが確かめる（D13。J9）。E2E 用の PAT が README §14.4 の推奨の権限で作られ、1Password にある（ユーザー）。参照のファイルを、リポジトリの外に、0600 で置いてある（ユーザー。§3.3）。照合用の 1Password の item（手順書 §1 の準備）がある。
- **行うこと（順に）:**
  1. **パスの確かめ（何も実行しない）:** `run.sh --resolve-only --op-ref-file <path>`（§3.2 の 1、2）。hub が使うことになる PATH（補った後）で解決した `op` と `docker` の絶対パスが出るので、ユーザーが、それが自分の 1Password CLI と Docker の CLI であることを見て `y` で答える。違えば、ここで止める。
  2. `scripts/dev-doctor.sh --e2e`（本物の `op --version`。D18）を、1 で確かめたパスが先に来る PATH で実行する（§3.2 の最後の箇条）。
  3. 手順書 §1 の #1〜#12、#14、#15（端末。placeholder の参照の行（§15 の新しい行）も）。
  4. `scripts/manual/e2e/run.sh --op-ref-file <path>`（記録の型の1回目。§3.4〜§3.6、§3.8〜§3.10）。#13、#16 はこの最初の起動で見る。追加の段（§3.7）は、この run の中で、後片づけの前に行う: `--pause-for-port`（§4.2 の port の持ち主を `lsof` で見る）、`--wait-idle`（#52）、`--kill-upstream`（#50）、`--kill-hub`（#57 と #58 の1つ目）。
  5. 想定外の失敗の組があれば: ユーザーが PAT の権限を変え、`run.sh --only <組>` で2回目（§3.8。別の run。新しい一時の root、新しい hub、新しい承認。始めに、この run で行うことをもう一度確かめる）。
  6. 時間があれば #30（別の run。§3.7）。#29 はユーザーがその場で決める。
  7. `doctor` の起動試験は、J10 しだい。`doctor` は `--root` を持たず、cwd で `git rev-parse` を実行するので、E2E の一時の root（git の repo でない）では動かない【読んだ: `internal/ops/doctor.go` の `Doctor`、`internal/cli/ops.go` の usage】。行う場合の形は §6.2 と J10。
- **ユーザーが承認するもの:** 1 のパス（`y`）。1Password のダイアログ（#1〜#15 で 10 回前後、E2E の1回目で1回、2回目で1回、#50 で1回、#57 で1回、#30 で1回。数は【推測】）。E2E リポジトリへの write（4 と 5 の実行そのもの。run ごとに `y`）。
- **記録:** 手順書 §1 の実測の欄（文の形と終了コード。参照は placeholder にする）。`bin/e2e-records/<時刻>/` の `summary.tsv`、`run.txt`（§3.10。許した欄だけ）。#50、#52、#57、#58 の結果（数と分類と時間）。承認のダイアログの回数。
- **失敗したときの戻し方:** E2E が途中で止まったら、スクリプトの後片づけ（§3.9）が issue と PR を閉じる。閉じられなかったものは「未回収あり」として番号が出るので、`run.sh --sweep-only`（印のあるものの掃き出しだけ。承認1回）を実行するか、GitHub の画面で閉じる。印のないものが見つかって止まったときは、ユーザーがその番号を見て決める（E2E は閉じない）。hub とコンテナは、同じスクリプトが `stop github --root <一時の repo root>` と、`meta.json` と health、`docker ps -aq --filter label=mcp-repo-relay.key=<key>` で確かめる（§3.9）。残ったら README §7 の「残った upstream」の手順で消し、一時のフォルダは §3.3 のとおり消す。PAT の権限を変えたまま終わらない（推奨に戻すか、推奨に入れるかを、その場で決める）。

### 11.2 S2: Docker の前提（(B)。`op` なし、E2E リポジトリなし。見込み 1 時間）

- **前提:** P4 が main に入っている。J1 の 1c、J6、J8 の答え。`golang:1.26.11` と github-mcp-server の image が手元にある。
- **行うこと:** 手順書 §2 の #17〜#28。§3 の #32、#33（Docker Desktop の列）。#38（§4.3 の形。`--network none` と側車での確かめ）。`doctor --start github` は、J1 の 1d の推奨（ii）では S1 で行う（(i) を選べば、ここで行う）。
- **ユーザーが承認するもの:** `dev` 以外のコンテナを動かすこと（回のはじめに、この回で動かす image と手順の一覧で1回）。J2 で、ワーカーがこの回を走らせてよいと決めた場合も、同じ一覧で1回。
- **記録:** 手順書 §2、§3 の実測の欄。#38 の結果（16 tool が返ったか、hub の行に持ち主の確認の失敗がないか）。
- **失敗したときの戻し方:** 手順書 §3 の「作ったコンテナは、終わったら消す」のとおり、`mrr-port-check` などの名前のコンテナを消す。#38 は `--rm` なので、残れば `docker ps -a` で名前を見て消す。

### 11.3 S3: host とユーザーの確かめ（(C)。ユーザーだけ。何回かに分けてよい）

- **前提:** S1 が済んでいる（本物の PAT で tool が通る）。P1 が main に入っている。`bin/mcp-repo-relay` を、ユーザーが決めた形で host から呼べる（PATH に置くか、host の設定に絶対パスを書いた、コミットしない設定。J4）。
- **行うこと:** §7.1 の表。slapex での試しは §7.2。
- **ユーザーが承認するもの:** 1Password（host から起動した最初の hub ごと）。host の trust と承認（host の画面）。
- **記録:** 手順書の各行の実測の欄。probe の結果は `docs/host-protocol-probe.md` の §6。slapex の試しは、手順書の新しい節（§15）に、host ごとに「PR の read、issue の操作、CI の read ができたか」だけを書く（slapex の中の名前は書かない）。
- **失敗したときの戻し方:** slapex の試しは、コミットしない設定で行うので、設定を消せば元に戻る。hub は `mcp-repo-relay stop github`。別のユーザーの回は、手順書 §4 の「後始末」。
- **その後の数日:** ふだんどおり使い、#51、#60、`idle_timeout` の材料を集める（§6）。

## 12. 判断点

ユーザーに決めてもらう点。どれも、このメモでは決めていない。本文（§2〜§11）は推奨の案で書いてあり、別の案が選ばれたら、その節を直す。

### 12.1 判断点

#### J1. 本物のコンテナと外向きの通信

ぶつかるもの: ワーカーの決まり（`dev` 以外のコンテナを動かさない）と、test-doubles §2.3（本物の image に何かを送るときは外向きを止める）。§2.3 の止め方（`--network none`、`--internal`）は `-p` と両立しない【読んだ: 手順書 §3 の「決まり」、test-doubles §2.3】。hub は `--network` を足す口を持たない（D24）。3つに分ける。

- **1a. 本物の PAT の E2E。** 外向きは目的そのもの（GitHub API に届くことを確かめる）。
  - 案: (i) S1 でだけ、ユーザーの立ち会いのもとで、D13 の digest の image を、hub から（`-p 127.0.0.1::8082`）、外向きを止めずに動かす。送る token は E2E 用の PAT（範囲は E2E リポジトリだけ）。(ii) 行わない（README §12 の M4 が成り立たない）。
  - **推奨は (i)。** README §12 が求めている確かめそのもの。§2.3 の決まりはダミーの token のためのもので、E2E はその外にある、と test-doubles §2.3 に1文足す（P4）。
- **1b. ダミーの token で本物の image を動かす項目**（#29〜#31、#57〜#59。手順書は「止め方が決まるまで行わない」）。
  - 案: (R) 本物の PAT に替え、S1（#29〜#31、#57、#58）と S3（#59）で行う。外向きは 1a と同じ扱い。承認が増える（§11.1）。(D) ダミーの token のまま、外向きを止めずに行い、`initialize` と `tools/list` だけを送る（`github_pat_` で始まる値は scope の取得を起こさない【読んだ: README §11-1】。tool は呼ばない）。#59 の「tool が使える」は確かめられない。外に何も出ないことは、確かめられない【推測】。(N) Mac の外向きそのもの（Wi-Fi など）を、その間だけ切る。Docker Desktop の外向きも止まるはずだが【推測】、Mac のほかの作業も止まる。止まったことの確かめは、側車で `curl` が届かないこと。(S) 行わない。手順書の行を「行わない」にする。
  - **推奨は (R)。** ダミーの token を外に出しうる形を作らずに済み、確かめたいこと（残るコンテナ、`stop` の時間、GUI の PATH）は token の種類に依らない。承認が数回増えるのが引き換え。
- **1c. `golang:1.26.11` だけの項目**（#17〜#28、#32、#33。token なし、gms の image なし）。
  - 案: (i) 手順書 §3 の「決まり」のまま進めてよい（外向きは止まっていないが、送るものがない）。ユーザーが S2 で実行する。(ii) (i) に加えて、ワーカーが S2 の回の間だけ、この一覧のコマンドを走らせてよい（ユーザーの確認は回のはじめに1回）。(iii) 行わない。
  - **推奨は (i)。** 手順書 §3 が「M4 でユーザーが決める」とした点に、そのまま答える形。ワーカーに `dev` 以外のコンテナを動かさせる例外は作らない（J2 と同じ理由）。
- **1d. `doctor --start` を本物の image で1回**（§6.2。J10 が T1 のとき）。token は送らず、要求は ready の `GET` だけ。`-p` が要るので外向きは止まらない。github-mcp-server が要求のない起動で外に何かを送るかは【推測】（§16.3）。
  - 案: (i) S2 で、このまま行う（外に出うるのは、token のない起動の通信だけ）。(ii) S1 に回す（1a と同じ、本物の PAT を扱う回の中で行う。起動試験そのものは token を使わない）。(iii) 本物の image では行わず、偽の `docker` のテストだけにする。
  - **推奨は (ii)。** 外向きを止めない本物の image の起動を、1a で許す回（S1）にまとめ、S2 は token も外向きも関わらない回のままにする。

#### J2. だれが E2E を起動するか、確認の単位

- 案: (L1) ワーカーが、毎回ユーザーの確認を得てから実行する。(L2) ユーザーが自分の端末で `scripts/manual/e2e/run.sh` を実行する。ワーカーは準備と、記録の読み取りと、文書への写しを受け持つ。(L3) ワーカーが、立ち会いの回の間だけ、回のはじめに確認した一覧のコマンドを実行する。
- 確認の単位: (U1) 1回の実行ごと（CLAUDE.md の文のとおり）。(U2) 立ち会いの回ごと（回のはじめに、行う一覧を見せて1回）。
- 比べ: L1 はワーカーのツールの決まり（本物の `op` を呼ばない、`dev` 以外のコンテナを動かさない）に例外を作る。承認のダイアログはどのみちユーザーの画面に出る。L3 は L1 と同じ例外を、回の中に限る形。L2 は例外を作らず、ワーカーが本物に届く道がない。L2 の引き換えは、ユーザーの手間（コマンドを打つ、記録を渡す）。
- **推奨は L2。確認の単位は、ユーザーが実行すること自体が確認になる**（`run.sh` は、何をするか（E2E リポジトリへの write、本物の `op` の承認、本物のコンテナ）を最初に出し、`y` を待つ）。回の一覧（§11）は、前もってユーザーに見せる。`scripts/dev-doctor.sh --e2e` も、S1 の始めにユーザーが実行する（D18 のまま）。

#### J3. 門と、D20 の守りとの共存

通常の `go test`、`scripts/dev.sh check`、CI、`scripts/test-darwin.sh` は、何が起きても本物の `op` に届いてはいけない（D20）。とくに `test-darwin` は、全 package のテスト用バイナリを、本物の `op` がある Mac で実行する。各案を「印が漏れたとき、`test-darwin` から本物に届くか」で比べる。

| 案 | 形 | 印が漏れたとき | 引き換え |
|---|---|---|---|
| G1 | 環境変数だけ（tag なし。`MCP_RELAY_E2E=1` がなければ skip） | 利用者のシェルに印が残っていると、`test-darwin` が E2E を走らせ、本物の `op` と E2E リポジトリへの write に届く | いちばん簡単。vet と lint が通常どおり見る |
| G2 | `e2e` の build tag + 環境変数 + 専用のスクリプト（§3.2） | 届かない（tag がなければコンパイルされない【実測】） | vet と lint が tag のファイルを見ない。`run.sh` の中で `-tags e2e` の vet と lint を掛ける。`check` と CI に足すなら CI の変更（ユーザーの確認） |
| G3 | テストでない別のプログラム（`tools/` の下）+ スクリプト | 届かない（`go test` の外） | README §12、§14.4 の「`go test` では skip」の言い方から離れる。テストの道具（`t.Cleanup` など）を自分で書く |
| G4 | G1 + 回ごとの印（スクリプトが一時のファイルに乱数を書き、環境変数と一致したときだけ動く） | 残った環境変数だけでは動かない | `test-darwin` の中で E2E のコードがコンパイルされ、関数としては存在する |

- **推奨は G2。** 漏れても届かない唯一の案で、README の「環境変数で明示的に有効にしたときだけ動き、CI と通常の `go test` では skip」も満たす（tag がない走りではコンパイルされないので、skip より強い。README の言い方を「コンパイルもされない」に直す案は §14）。
- 付け足し（任意）: `scripts/dev.sh check` と CI に `go vet -tags e2e ./internal/e2e/...` を足すか。足すと、tag のファイルの壊れに、E2E を走らせる前に気づける。CI の workflow の変更になるので、ユーザーの確認が要る。**推奨は足さない**（`run.sh` の最初と、P2 のワーカーが掛ける。tag のファイルは `internal/e2e` だけで、変える人も限られる）。
- D20 との関係: E2E は、D19 で決めた「本物の `op` で読む」の唯一の場所で、D20 の例外ではなく、D20 の外（通常のテストでない）に置く。ハーネスは逆向きの確かめ（モックでないこと）を行う（§3.2）。README §10 に、この形を新しい D として足す（§14）。

#### J4. 完了の言い方

README §12 の M4 の完了条件は、slapex の置き換えと、host ごとの確かめを含む。どちらもワーカーにはできない。README §13 は、移行を「M4 と M5 の後」とし、README §12 と食い違う。

- 案: (F1) README のまま。ユーザーの (C) の結果がそろうまで M4 は終わらない。slapex の置き換えは M5 の前に、PATH に置いた `bin/mcp-repo-relay` で行い、slapex にコミットする。(F2) 2つに分けて記録する。「M4（ワーカーの側）」は P1〜P7 と S1、S2 が済んだとき。「M4（ユーザーの側）」は S3 の結果がそろったとき。M4 の完了は、両方がそろったときにユーザーが言う。(F3) F2 に加えて、完了条件の「slapex で置き換え」を「slapex の worktree で、コミットしない設定で試し、各 host から操作できる」に改め、slapex へのコミットは README §13 のとおり M5 の後にする。
- **推奨は F3。** README §12 と §13 の食い違いが消え、M5 の前にホストへのインストールや slapex へのコミットを求めない。何が済んだかを、ワーカーとユーザーの側で分けて書ける。マイルストーンの範囲の変更なので、ユーザーの決定が要る。

#### J5. `op://` の参照の置き場所（README §11-9）

- 案: (R1) リポジトリの中の、`.gitignore` した設定（例: `.config/mcp-repo-relay/` の下）。worktree には `.worktreeinclude` で写す（README §14.2 が許す）。(R2) 環境変数に参照の文字列を置く。(R3) リポジトリの外の、利用者が決めたファイル（パスを `run.sh` の引数で渡す）。(R4) 実行のたびに端末で入力する。
- 比べ: R1 は、`.gitignore` の書き漏れでコミットされうる（いまの `.gitignore` に `.config/mcp-repo-relay/` の行はない【読んだ】）。worktree ごとに写す手間もある。R2 は、シェルの設定に置くと、すべてのプロセスに見える（参照は secret ではないが、vault と item の名前を含む）。G1 の印と同じく、残りやすい。R3 は、リポジトリにも環境にも入らない。R4 は、置き場所がないが、打ち間違いと毎回の手間がある。
- **推奨は R3**（§3.3）。

#### J6. 本物の github-mcp-server を exec で確かめるか（#38。D13、D59）

- 案: (E1) image の中で linux の relay と hub を動かし、`--network none` で確かめる（§4.3）。(E2) 確かめない。README に「本物の github-mcp-server の exec は未確認。exec の確認は偽 upstream で確かめた」と書く。(E3) ホストにバイナリを入れる（D13 を変える）。
- **推奨は E1。** D13 とぶつからず、token を外に出さず、手間は S2 の中の1項目。確かめられるのは Linux の確認だけ、という限定を README に書く。E3 は、D13 を覆すので勧めない。

#### J7. PAT の権限の確かめ方

- 案: (P1) 403 を失敗にする。ユーザーが権限を足し、全体を走らせ直す（回が増えうる）。(P2) 記録の型。403 を表に残して続け、同じ回のうちに、権限を変えて 403 の行だけを走らせ直す（§3.8）。(P3) 権限の違う PAT を2つ用意して比べる（1Password の item と参照が増える）。
- **推奨は P2。** 1回の立ち会いで表が埋まる。権限を変えるのはユーザーだけ（GitHub の設定の変更）。
- 付け足し（範囲）: README §12 は「各 tool とメソッド」の通り方を求める。このメモは、`issue_write` の親つきの `create` と、`add_issue_comment` の `reaction` を呼ばない（§13）。また、E2E リポジトリに artifact と失敗した job がないので、`download_workflow_run_artifact` の 302 と、`get_job_logs` の失敗した job の log の経路は、通せない（§16.2）。案: (i) このまま。README に「確かめていない経路」として書く。(ii) 2つのメソッドも呼ぶ（issue が1つ増える）。fixture は、ユーザーが E2E リポジトリに artifact を出す workflow と、失敗する job を足す（E2E からは足せない。`main` を変えるのはユーザーだけ）。**推奨は (i)。** 通る経路の種類（REST、GraphQL、302）は、ほかの行で確かめられる。

#### J8. #32、#33 の Linux の列

- 案（手順書 §3 のまま）: (i) Linux の VM（ホストへの導入）。(ii) 手で起動する GitHub Actions の workflow（CI の workflow の変更。private のリポジトリでは Actions の分が課金に数えられうる【推測】）。(iii) 行わずに、README §7 に「Linux は未確認」と書く。
- **推奨は (iii)。** 主に使うのは macOS の Docker Desktop で、Linux の利用者が出てきたときに確かめれば足りる。(i)、(ii) は、どちらもユーザーの確認が要る変更を伴う。

#### J9. v2.3.x の patch

- 2026-12-10 の時点で、v2.3.0 より新しい release はない【読んだ: github-mcp-server の release の一覧。要約経由】。S1 の前に、もう一度確かめる（D13）。
- 出ていたときの案: (i) v2.3.0 のまま E2E を行う。(ii) 上げて、調査メモ §3、§5 の実測をやり直してから E2E（新しい digest の pull は合意済みでないので、ユーザーの確認が要る）。
- **推奨は、security の修正でなければ (i)。** E2E の結果は v2.3.0 のもので、上げるのは別の作業にする。

#### J10. `doctor` の起動試験（D79）

- 案: (T1) `doctor --start <name>`。upstream だけを起動し、secret を解決しない（§6.2）。`[inject.env]` に secret を参照する upstream は断る。(T2) hub まで起動し、secret も解決する（承認が出る）。(T3) M4 では作らない（D79 の「起動試験は M4」を v2 に送る）。
- 比べ: T1 は承認が出ず、image、port、ready、後始末の不具合を見つけられる。token が要る不具合（ヘッダ、権限）は見つからない。T2 は relay の起動とほとんど同じで、`doctor` の「起動しない」とのちがいが大きい。T3 は手間がない。
- **推奨は T1。** README §8 の `doctor` の説明に「`--start` のときだけ upstream を起動する」と書き足し、README §10 に新しい D を足す（D79 を覆さず、D79 が M4 に送った起動試験の形を決める）。

#### J11. `init` の範囲

- (a) host の設定（`.mcp.json`、`.codex/config.toml`、`.cursor/mcp.json`）を生成するか。案: (i) 生成しない。README §5.1 を案内する（README §9 の v2 のまま）。(ii) 生成する（README §9 の v2 から M4 に移す）。**推奨は (i)**。host ごとの設定の形と、既存の設定への書き足し方（上書きしない、合わせる）が、host の版で変わりうる。
- (b) 雛形の placeholder（`op://<VAULT>/<ITEM>/<FIELD>`）を、書き換えずに使ったとき。案: (i) そのまま。本物の `op` の誤りに任せる。(ii) hub が、`<` か `>` を含む参照を、`op` を呼ぶ前に断る（承認の前に止まる。ただし、`<` を名前に含む vault や item が使えなくなる）。(iii) placeholder を、`secret.OpProvider.Check` を通らない形（例: 部分が足りない形）に変える（README §5.2 の例も変わる）。**推奨は、S1 で本物の `op` の振る舞いを見てから決める**（承認のダイアログの前に `op` が断るなら (i)、ダイアログが出るなら (iii)）。

### 12.2 データを見てから決めること（いまは決めない）

| 何を | 材料 | 決める人 |
|---|---|---|
| token を注入する upstream に exec と docker のどちらを勧めるか（D74） | #32、#33（S2） | ユーザー |
| `hub.log` の回転（D78） | S1 の量、#60（S3 の後） | ユーザー |
| `idle_timeout` の既定 | S3 の後の利用 | ユーザー |
| 起動し直しの上限（D64） | #50、#51 | ユーザー |
| `SecretTimeout` 90 秒（D31） | #6 | ユーザー |
| `op` の補助のプロセスの扱い | #15 | ユーザー（残る場合だけ） |
| PAT の推奨の権限 | §3.8 の表 | ユーザー |
| `docker_args` が要るか（D24） | E2E（S1） | ユーザー（要る場合だけ） |
| `op inject` への切り替え | #12 | 決まっている（D23） |

### 12.3 オーケストレーターに決めてほしいこと

- §0.7 の M3 の後の候補の扱い（K1〜K7）。
- P4 と P2 のどちらが `scripts/manual/e2e/` の補助を持つか（このメモは P2 とした）。

## 13. 作者が決めた細部

合意済みの方針の範囲で、このメモが決めたもの。判断点（§12）とは分けた。変えたければ、レビューで指摘してほしい。

| 細部 | 決め | 理由 |
|---|---|---|
| `init` の上書き | しない。`--force` も足さない。違う中身なら終了コード 1 で「消してからもう一度」 | 利用者が直した雛形を消さない。フラグを増やさない（消すのは1つのコマンドで済む） |
| `init` の終了コード | 運用コマンドの 0 / 1 / 2（D87） | 運用コマンドと同じ読み方にする |
| `init` の置き場所の symlink | 断る（`Lstat` と `O_NOFOLLOW`） | repo の外に書かない |
| `init` の `.gitignore` | 書かない。`git check-ignore` の結果を1行で知らせる | README §8 の「案内する」のとおり。利用者のファイルを書き換えない |
| 雛形の注釈の言語 | 英語 | コードのコメントと同じ扱い（CLAUDE.md） |
| プリセットの持ち方 | `internal/preset` に `embed` で持つ | `init` と E2E（§3.3）が同じバイト列を使い、E2E が雛形そのものを確かめる |
| E2E の package の場所 | `internal/e2e` | テストだけの package。`internal/testutil` は代役の置き場で、本物を呼ぶものを置かない |
| E2E の環境変数の名前 | `MCP_RELAY_E2E`、`MCP_RELAY_E2E_OP_REF_FILE`、`MCP_RELAY_E2E_BIN`、`MCP_RELAY_E2E_RECORD`、`MCP_RELAY_E2E_OP_PATH`、`MCP_RELAY_E2E_DOCKER_PATH`（ユーザーが確かめた絶対パス。§3.2） | 以前の cloud の `MCP_RELAY_E2E_GITHUB_TOKEN` と同じ接頭辞。token と参照を入れる変数は作らない |
| 書き込み先 | ハーネスの定数（README §14.4 のリポジトリ）だけ。引数、環境変数、答えから取らない | PAT を誤って選んでも、触る相手が広がらない（§3.4） |
| relay の数 | 3本 | 1本が write の直列、2本が read の並列で、1つの hub の多重と「2つ目以降で承認が出ない」を同時に見られる最小の数 |
| `--root` を使う | 使う。relay、`stop`、`logs` の全部に同じ `--root` を渡す（どれも `git` を呼ばない）。`doctor` は E2E の一時の root では使わない | E2E に本物の `git` を混ぜず、別の root を選ばない。`git` の key は #47 で別に見る |
| 呼ばないメソッド（案。範囲を狭めるので J7 の付け足しでユーザーが決める） | `issue_write` の親つきの `create`、`add_issue_comment` の `reaction` | issue が増えて後片づけが増える。同じ API の種類（GraphQL、REST）は、ほかの行で通る |
| 権限の表に入れない行 | 掃き出し（0）、ラベル（12）、後片づけ（22、23、`delete_pending`）。これらの失敗は後片づけの失敗（§3.9） | 後片づけができないことは、すぐ分かる必要があり、権限の材料と混ぜない |
| 始めの掃き出し | run の印を持つ、開いた `e2e` の issue と、開いた PR（head も base も E2E リポジトリ、head `e2e-fixture`、base `main`）だけを閉じる。印のないものがあれば、閉じずに止まる | README §14.4 の「E2E が作るもの」に限る。別の利用者や手で作ったものを閉じない。PR の重なりを避ける |
| 記録の置き場所 | `bin/e2e-records/<時刻>/` | `.gitignore` 済みで、worktree の中に残り、コミットされない |
| `WaitDelay` | #15 で残らないと分かっても、縮めない（推奨。§5.3） | 成功の経路では待たないので、縮める得が小さい。縮めると、遅い Mac で値の読み残しが起きうる |
| `doctor --start` の label | ふつうの hub と同じ label を付ける | 起動試験のコンテナが残ったときも、M3 の知らせと案内で見つけられる。試験だと分かる値に変えると、`doctor` の「記録のコンテナ」の読みが増える |
| `doctor --start` の名前 | `<name>` を必須にする | 全部の server を一度に起動しない（時間と、外への影響を1つずつにする） |

## 14. README に入れる変更（P7 で入れる。案）

- **§5.1:** Codex の `startup_timeout_sec` を 150 以上にする注意（slapex の 30 から引き継ぐときに当たる）。S3 の cwd の結果（サブフォルダ、worktree、GUI）。
- **§5.2:** PAT の推奨の権限（J7 の結果）。`init github` で雛形を作れること。J11 の (b) で placeholder を変えたら、その形。
- **§7:** 「docker 方式の port」の行（#32、#33 の結果と、D74 の勧め。J8 の (iii) なら「Linux は未確認」）。「残った upstream」の行に、本物の Docker での #57 の結果（CLI が残るか）。exec の本物の github-mcp-server（J6 の結果と、Linux だけという限定）。
- **§8:** `init` の説明（書くもの、書かないもの、終了コード）。`doctor --start`（J10）。「いま動くのは」の行から `init` の未実装を消す。
- **§10 の新しい D（番号は P7 のときの次の番号）:** E2E の門の形（J3）。参照の置き場所（J5）。外向きの扱い（J1）。完了の言い方（J4）。`doctor --start`（J10）。#38 の確かめ方（J6）。データの後の決め（§12.2）は、決まったときに D にする。
- **§11:** N2（cwd）、N4（TTY のない `op`）、N8（`docker_args` が要らない）、N9（ハーネス）を、結果で閉じる。
- **§12 の M4:** 各箇条の結果と、完了の記録（J4 の形）。E2E の言い方を「tag と環境変数で有効にしたときだけ動き、CI と通常の `go test` ではコンパイルされない」に直す（J3 の G2 のとき）。
- **§13:** J4 で F3 のとき、移行の手順の1に「M4 で、コミットしない設定で試した」を書き、M4 と M5 の後に行うことは変えない。Codex の `startup_timeout_sec` の注意。
- **§14.3:** 本物の `op` との照合の結果（#1〜#16）。
- **§14.4:** PAT の推奨の権限と、403 になったメソッド（J7）。`e2e` の掃き出しの決まり（§3.9）。参照の置き場所（J5）。

## 15. 手順書に入れる変更（P4 で入れる。案）

- **§1:** placeholder の参照で `op read` を呼ぶ行を足す（承認のダイアログが出る前に断られるか。J11 の (b) の材料）。#13、#16 の手順を「E2E の R1 の起動で見る」に寄せる。
- **§2 の前提の箇条（hub から本物の Docker を動かす項目）:** 「止め方は M4 でユーザーが決める」を、J1 の答え（推奨は 1b = (R)）に置き換える。#29〜#31 の token を本物の PAT にし、S1 の E2E の環境で行う形にする（#31 は E2E が兼ねる、と書く）。
- **§3:** 「この手順で進めてよいかは、M4 でユーザーが決める」を J1 の 1c の答えに、Linux の列を J8 の答えに置き換える。github-mcp-server のコンテナの host の port の持ち主を `lsof` で見る1行を足す（§4.2）。
- **#38:** §4.3 の形の手順（`--network none`、側車での確かめ、image の中のバイナリのパス）。
- **#39:** 「A5 は採っていない」の1文。
- **§5 の #50:** 「本物の host は、ユーザーが起動する」を、「E2E の環境の端末の relay で行う（S1 の `--kill-upstream`）。host から行う回は S3 で任意」に直す。
- **§5 の #52:** github-mcp-server v2.3.0 に idle の期限がないこと（§3.7）を書き、手順を「100 秒の後の呼び出しが通ること」にする。
- **§6 の #57、#58:** 「外向きの止め方が決まるまで行わない」を J1 の答えに置き換え、本物の PAT で、E2E の環境で行う形にする（承認が出る、と書く）。
- **§6 の #59:** `op://` のない定義を、本物の参照の定義に替える（J1 の 1b = (R)）。承認が出ると書く。
- **新しい節（E2E。S1）:** `run.sh` の使い方、フラグ、記録、伏せ方、失敗のときの戻し方（§3、§11.1）。
- **新しい節（slapex での試し。S3）:** コミットしない設定で行うこと、host ごとに書く欄（§7.2、§11.3）。
- **docs/test-doubles.md §2.3:** 「本物の PAT の E2E（S1）は外向きを止めない。ダミーの token は、外向きを止めた形でだけ送る」の1文（J1 の 1a）。

## 16. 未決のこと、危険、測る一覧、M5 への申し送り

### 16.1 未決のこと

- 判断点 J1〜J11（§12.1）と、データの後に決めること（§12.2）。
- オーケストレーターの決め（§12.3）。

### 16.2 危険

- **E2E が GitHub の側の状態に依る:** E2E リポジトリの workflow の run が1つもない、または Actions が止まっていると、3.5 の 3〜5 が「なし」になる。ハーネスは「run がない」を失敗ではなく記録にし、終わった run がないときは、PR の作成で走る run を最大 5 分待つ【推測。run が終わるまでの時間は測っていない】。
- **fixture がなくて通せない経路:** `download_workflow_run_artifact` の 302（artifact がないので 404 になる）と、`get_job_logs` の失敗した job の log（失敗した job がない）。README §12 の R3、R5 に対する欠けとして記録する（J7 の付け足し）。`get_workflow_run_logs_url` と `job_id` の `get_job_logs` で、302 の経路そのものは通る。
- **閉じられない残り:** 承認を拒んだ、hub が起動しない、SIGKILL、2回目の Ctrl-C などで後片づけが通らないと、issue と PR が開いたまま残る。その回は「未回収あり」で終わり（成功にしない）、次の回の掃き出しか `--sweep-only`（印で探す）か、ユーザーの手で閉じる（§3.9）。印のない開いたものがあると、E2E は止まって、ユーザーに返す。
- **lock の届かない同時の実行:** 別の `TMPDIR`、別のユーザー、別の Mac の E2E は、lock で見えない。掃き出しは、印の接頭辞を持つものを、どの回のものでも閉じるので、動いている別の回の issue と PR を閉じうる（その回は失敗する）。閉じる相手は、E2E リポジトリの、印を持つものに限られ、印のないものには触らない。同時に走らせないことは、決まり（S1 はユーザーが1つの端末で行う）で保つ。
- **PAT の権限を変えたまま:** §3.8 の2回目の後に、戻し忘れると、推奨より広い権限の PAT が残る。`run.sh` の終わりに、「PAT の権限を変えたなら、戻すか、推奨に入れるかを決める」の1行を出す。
- **本物の `op` の文がモックとずれる:** hub は文で分岐しないので、ずれても直すのは `Detail` の表示とモックに留まる見込み（M1 §11.2）。
- **自分の PR への review:** GitHub が、自分の PR への review の一部を断る見込み【推測】。COMMENT で通らなければ、review 系の3つ（16〜18、21）は、E2E では確かめられないことになる（そのときは、ユーザーの別のアカウントが要るか、を諮る）。
- **v2.3.0 のメソッドの名前:** §3.5 の表のうち【推測】のもの。ハーネスは write の前に照らして止まるので、壊れはしない。

### 16.3 立ち会いの回で測る一覧（このメモの【推測】）

| 何を | どの回 | 何が分かるか |
|---|---|---|
| placeholder の参照で、本物の `op` が承認の前に断るか | S1 | J11 の (b) |
| 同じ head と base の開いた PR が2つ作れないか | S1（掃き出しの前の状態を見るだけ。わざと2つ目を作らない。開いた PR があれば、作成の誤りの状態を記録） | 掃き出しが正しさの条件か |
| `create_pull_request` にラベルの引数がないこと | S1（`tools/list` の schema） | 3.5 の 12 が要るか |
| `issue_read` と `pull_request_read` の `get` の答えに、リポジトリと、PR の head と base のリポジトリを示す欄があるか | P2 で v2.3.0 のソースを読み、S1 の1回目で確かめる（掃き出しの読み直し。§3.4、§3.9） | 読み直しで、リポジトリと fork を見分けられるか。欄がなければ、掃き出しの形（記録の番号だけを閉じる、など）を、S1 の前にオーケストレーターに諮る |
| `pull_request_review_write` のメソッドの名前 | S1（`tools/list` の schema） | 3.5 の 16〜21 |
| 自分の PR に COMMENT の review が通るか | S1 | review 系の確かめ方 |
| fine-grained PAT の権限を変えても token の値が変わらないか | S1（権限を変えた場合） | §3.8 の2回目の前に、1Password の item を直す要るか |
| github-mcp-server が、要求のない起動で外に何も送らないか | S2（`doctor --start` を外向きを止めた形で試せないので、#38 の `--network none` の回で、起動のログに外向きの失敗が出ないかを見る） | J1 の 1d と、J10 の T1 の外向きの読み |
| image の digest が arm64 を含むか | S2（#38） | linux の relay の `GOARCH` |
| distroless の image の中で relay と hub が動くか（`/tmp` の tmpfs、root で動くこと） | S2（#38） | J6 の E1 が成り立つか |
| E2E リポジトリの workflow の run が終わるまでの時間 | S1 | §16.2 の待ちの上限 |
| `tool_timeout_sec = 60` で `get_job_logs` が足りるか | S3（Codex） | §7.2 |
| Mac の外向きを切ったときに Docker Desktop のコンテナの外向きも止まるか | J1 の 1b で (N) を選んだ場合だけ | (N) が止め方になるか |

### 16.4 M5 への申し送り

- slapex へのコミットと、bizdate、asahimaru、seeos への移行（README §13。J4 で F3 のとき）。
- CI の macOS のランナー（N10。README §11-10）。
- `init` で host の設定を生成するか（J11 の (a) で (i) のとき。README §9 の v2）。
- M3 から: 版の食い違い、`/_relay/stop` のない古い hub、state dir を消すコマンド（m3-lifecycle §15.3 のまま）。

## 17. 確かめたこと

- **【実測】（このメモの作業。2026-12-10。`dev` コンテナ、Go 1.26.11）:** worktree の `bin/` の下に使い捨ての module を作り、(1) tag のテストのファイルだけを持つ package と、(2) tag のない `doc.go` と tag のテストのファイルを持つ package で、`go vet ./...`、`go test ./...`、`go list -f '{{.TestGoFiles}}' ./...` を tag なしで実行した。(1) は、どのコマンドにも出ず、誤りもなかった。(2) は `go test` が `[no test files]`、`go list` が `TestGoFiles` を空、`IgnoredGoFiles` に tag のファイルを出した。`-tags e2e` を付けると、両方のテストが走った。golangci-lint は試していない。module は試した後に消した。
- **【読んだ】:** README（§5.1、§5.2、§8、§9、§10 の D13、D18〜D20、D23、D24、D26、D31、D37〜D48 の頭、D50、D52、D60〜D98 の頭、§11、§12 の M3 の終わりと M4、§13、§14.4）。`docs/design/m1-hub.md` §11.2、`docs/design/m2-relay.md` §16、`docs/design/m2-owner-check.md` §11.3 と対応表、`docs/design/m3-lifecycle.md` の頭と §15.3、`docs/test-doubles.md` §6.5、`docs/manual-test.md` の §1〜§3、§5、§6 の #57〜#60、`docs/investigation/m0-github-mcp-server.md` §5。コード: `internal/cli/cli.go`（`init` の未実装）、`internal/ops/doctor.go`、`internal/ops/ops.go` の `Options`、`internal/secret/op.go`（`validOpRef`、`OpProvider`）、`internal/upstream/docker.go`（`dockerRunArgs`）、`internal/hub/server.go` の `idleConnTimeout`、`.github/workflows/ci.yml`、`scripts/dev.sh`、`scripts/dev-doctor.sh`、`scripts/test-darwin.sh`、`.golangci.yml`、`.gitignore`。slapex の `github-op-integrated` の README、host の設定の例、設定の雛形（参照の行を除いて読んだ）。
- **【読んだ。要約経由】（公開の Web。2026-12-10）:** github-mcp-server v2.3.0 の `pkg/http/server.go`（`http.Server` は `ReadHeaderTimeout` だけ。SIGINT と SIGTERM で 5 秒の `Shutdown`）、`Dockerfile`（最後の段）、release の一覧（v2.3.0 が最新）。
- このメモの作業では、本物の `op`、MCP host、`dev` 以外のコンテナ、E2E リポジトリ、github-mcp-server の image を使っていない。

