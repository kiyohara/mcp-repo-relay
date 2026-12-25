# progress.md の過去の記録（9/9）

決まっていることの場所、未決事項、運用ルール、ユーザー、リポジトリ（2026-12-25 の時点）。2026-12-25 までの `progress.md` を、文を変えずに分けたもの。呼び名とパスは当時のまま（[このフォルダの案内](README.md)）。

---

## 3. 決まっていることと、その場所

| 内容 | 場所 |
|---|---|
| 設計判断 D1〜D75 | README §10（M2 の判断は D54〜D75） |
| M1 の設計（hub） | `docs/design/m1-hub.md` |
| M2 の設計（relay、持ち主の確認）。ユーザーの決定は §14.1、オーケストレーターの決めは §14.2、README に入れた対応は §15、未決と M3、M4 への申し送りは §16 | `docs/design/m2-relay.md`、`docs/design/m2-owner-check.md` |
| MCP host の確認（手順と、2026-12-06 の結果） | `docs/host-protocol-probe.md`（結果は §6）、`scripts/manual/host-probe/` |
| 開発環境とコマンド（`scripts/dev.sh check` など）、テストの書き方の制約、確認が要る操作 | CLAUDE.md |
| github-mcp-server v2.3.0 の HTTP モードの挙動 | `docs/investigation/m0-github-mcp-server.md`、README §11-1 |
| hub が入口で断るときの挙動の調査（413 など） | `docs/investigation/m1-hub-entry-refusals.md` |
| テスト用の代役（op のモックと関門、偽 upstream、偽の `docker`、偽の `git`）の使い方 | `docs/test-doubles.md` |
| 手で確かめる項目（M4 で本物の `op`、host、upstream と照らす。#1〜#52） | `docs/manual-test.md` |
| PR ごとのレビューと確かめ | それぞれの PR の本文とコメント |

## 4. 未決事項

**M1 で決めたこと（済み。`docs/design/m1-hub.md` と README §10）**

- hub が secret を解決する方法（`op read` を reference ごとに呼ぶか、`op inject` で一括か）。op のモックは `op read` と `op --version` だけに対応している。決まったら必要な分を足す。
- config（TOML）のスキーマの確定（`[upstream]` の `exec` / `docker`、`[inject.headers]`、`[secrets]`）。
- `kind = "docker"` は、コンテナの中では偽の `docker` コマンドで引数と手順を検証し、実物はホストの E2E だけで検証する（合意済み）。偽の `docker` コマンドは M1 で作る。

**M2 で決めたこと（済み）**

- 予約名（D65）、`.golangci.yml`（足さない。B5）、macOS のランナー（足さない。darwin の vet と lint を Linux の CI に足した。D61）、socket のパス（D72、D75）、2026-07-28 のヘッダ（作らない。`server/discover` には `-32601`。D14）。

**M3 で決め、実装したこと（済み。設計メモ `docs/design/m3-lifecycle.md` の §8、§4〜§7、§9.3 と、README §10 の D76〜D98。下の3項目は、M3 の前の問いの形のまま残してある。答え: PATH は cli の入口で、子に渡す環境だけを組み立てる（D92）。残った upstream は、消さずに知らせる（D76）。`hub.pid` は作らず、`meta.json` と `leftovers` を作る（D95）。`RespawnsPath` を足した）**

- PATH の補完の実装の形（自身の環境を書き換えるか、子プロセスに渡す環境だけを組み立てるか。relay と hub のどちらが補うか）。補うフォルダはテストで差し替えられる形にする（D20）。いまの relay と hub は、PATH の空の要素と相対の要素を除くだけ。
- idle での hub の終了、`ps`、`stop`、`logs`、`doctor`、異常な終了の後に残った upstream（key の label）の掃除（README §12 の M3）。`stop`、掃除、`doctor` は `hub.lock` を消さない。`hub.pid`、`meta.json` を作るか。
- `state` に、`respawns` のパスを返す関数を足すか（いまは、relay の側にも名前を持っている）。

**M3 のレビューの候補だったもの（M2 で、直さずに残した限界）。結果: state dir の中のファイルの読み方は、M3 で直した（`state.OpenPrivate`。メモ §9.2。PR #76）。中継の3点と、ready の直後に終わった hub は、M3 では扱わないと決めた（メモ §9.1 に、1つずつ理由）。下は、M3 の前の形のまま**

- 中継: 起動の失敗のとき、reader が先に読んだ1行に error が返らない。4xx の batch に、別の POST の id が混ざると、その id に答えが2回返りうる。host が stdout を読まないまま signal が来ると、`DELETE` が送られない（直すなら `(*loop).stop` の順番）。
- state dir の中のファイル（`hub.log`、`respawns`、`start-failed`、`socket-path`）が FIFO などのとき、読み取りが止まる（待たずに開き、通常のファイルであることを確かめる形に、そろえる）。
- ready の直後に終わった hub は、起動の失敗として扱われる（Q4 の動き）。

**M3 の前後で扱う候補だったもの（小さな作業）。残りは、§2 の「M3 の後の候補」と「M4 の前に、ユーザーに聞くこと」に移した**

- （2026-12-08）下の1つ目（テスト4本を関門に）は PR #71 で、3つ目の前半（メモ §15.2、§15.3 の印）は PR #69 で済んだ。残り: 子の終わりを見届ける口を op のモックに足す（PR #71 の Known limits）、`docs/design/m1-hub.md` の 413 の注、host の確認のスクリプト、手で確かめる #42〜#44。

- 遅延を「op が答えない」の意味で使い、上限の時間で判定するテスト4本を、関門に替える（`internal/secret/op_test.go` の `TestOpResolveDeadline`、`TestOpResolveCancel`、`internal/hub/run_test.go` の `TestRunOpTimeout`、`TestRunOpStop`）。
- host の確認のスクリプト（`scripts/manual/host-probe/`）の続き（1回でも止めた回のやり直し、案内の文の直し。`.git/orch-notes/host-probe-findings.md` の末尾と、PR #58 の受け入れた限界）。未測定の回（フラグの回、全部の回、Codex の SIGKILL、Cursor の起動し直しの繰り返し）を測るかは、M4 で決める。
- メモ §15.2、§15.3 のそれぞれの行に、「Q6（PR #67）で入れた」を添える。`docs/design/m1-hub.md` の 413 の実測の文（条件が未確認）に、注を添える。
- ユーザーが手で確かめる項目（`docs/manual-test.md` の #42〜#44。ターミナルでの確認。スクリプトは PR #50）。

**M4 で確かめる、決める**

- **M4 の前に、ユーザーに聞く:** README §12 の M4 の「exec で本物の github-mcp-server」と、D13（Docker image だけを使う。バイナリは入れない）の関係。E2E 用 PAT を 1Password に置く（ユーザーの作業）。
- 手で確かめる項目 #45〜#52（本物の host から relay を使う、起動の途中の打ち切り、本物の `git` での key、運転中の承認、起動し直しの上限の見直し、idle の接続の 502）。
- 承認ダイアログの出かた（`op://` の参照があるときに、起動、起動し直しで、何回出るか）。Cursor が、止まった server を 300 秒後に起動し直すときの承認。

- E2E のハーネスが本物の `op` をどう呼ぶか。fine-grained PAT の権限で 16 tool が通るか（Checks は付与できない、Contents は No access から始める）。
- TTY のない hub から `op` を呼んだときの承認ダイアログ、MCP host ごとの起動時の cwd、GUI 経由で起動した host の PATH。
- op のモックの出力形式と終了コードが本物の `op` と合うか（`docs/manual-test.md`）。`scripts/dev-doctor.sh --e2e` の実行。
- E2E の前に github-mcp-server の新しい版が出ていないか（上げる場合は実測をやり直す）。
- 本物の Docker で: `docker run -p 127.0.0.1::<port>`（host の port は Docker が選ぶ。hub は `docker port` で知る）が host の port を持ち続けること（README §7 と D28 の「docker 方式は当たらない」の前提。2026-12-01 の時点で未確認）。確かめ方: `docker port` が返した直後に host で `127.0.0.1:<p>` に bind して `EADDRINUSE` になること、`lsof` で持ち主が Docker であること。先に bind しておいた port を `-p` で公開すると `docker run` が 125 で失敗すること。Docker Desktop と、Linux の Docker Engine（`userland-proxy` の既定と `false`）の両方で。コンテナが終わる、または止まる途中に、host の port を誰が持つか（PR #31 のレビューで出た「別の窓」）: host でその port の bind を 1ms おきに試しながらコンテナを `docker kill` し、「bind に成功した時刻」と「`docker run` が終わった時刻」を比べる。コンテナの中の server だけを止めて、bind が失敗し続けるかも見る。

**M5、公開前**

- ライセンス（MIT 想定）、名前の衝突の最終確認（D10）、README の英語化。
- このファイルの扱い（削除する、公開しない場所へ移す、公開用に書き直す）。secret の値は含まないが、ローカルのパスや運用の内情が書かれている。
- 移行時に server 名を `github-op-integrated` のまま残すか（README §13）。

**そのほか**

- ユーザーの片付け: cloud 環境 `mcp-repo-relay` の環境変数（E2E 用 PAT）の削除（ユーザーが行うと回答済み。完了は未確認）、PAT の 1Password への保管（控えはある）。
- `scripts/worktree-setup.sh` でコピーした local 設定が、サブエージェントに実際に効くかは未確認。サブエージェントの worktree には `.claude/settings.local.json` がなかった。
- このファイルだけの push でも main の CI が走る。止めるには CI の workflow の変更が要る（ユーザーの確認が要る）。
- `ci.yml` は main への push の実行を取り消さない設定にしたが、待ちの実行は1件しか保持されないので、merge が3回続くと中間の実行が取り消されることがある（ドキュメント上の挙動。未実測）。
- PR #3 と PR #4 のレビューで「merge 後でよい」とされ、未対応のもの: `scripts/worktree-setup.sh` の `--dry-run` が、親フォルダのない symlink で `would copy` と表示する。偽 upstream と本物で、判定の順番が違う組み合わせが2つある（`docs/test-doubles.md` に記載済み）。

## 5. 運用ルール

### 5.1 役割と線引き（2026-11-27 にユーザーが指示）

**役割**

- オーケストレーターは、計画、作業の切り出しと割り振り、成果の確認、判断事項の整理、状態の記録に徹する。自分で手を動かすのは、このファイルの更新、依頼文の作成、PR の merge などの取りまとめの操作だけ。
- 実装、調査、ドキュメントの書き換え、テストの実行、レビューはワーカーに任せる。ワーカーは、worktree で分けたサブエージェントか、ユーザーに起動を頼む別のローカルセッション。並行させるワーカー同士は、触るファイルを重ねない。
- 依頼文には、目的、担当範囲、ブランチ名、読むべき資料、触ってはいけないもの、完了の条件、報告の形式を入れる。資料は場所を指すだけにして、中身を書き写さない。
- オーケストレーターは要約だけを受け取る。差分の詳細な確認はレビュー役のワーカーに任せる。細部は README §10、`docs/`、PR の本文に残させる。

**自分の判断で進めてよいこと**

- 作業の割り振りと成果の受け取り。作業ブランチの作成、コミット、push、draft PR の作成と更新。自分たちが作った worktree の作成と削除。
- このファイルだけを変えるコミットの、main への直接コミットと push。
- 合意済みの image の Docker での pull（`golang:1.26.11`、`golangci/golangci-lint:v2.15.0`、github-mcp-server v2.3.0 の digest 指定の image）。
- 合意済みの方針（README §10）の範囲内での細かな設計判断。内容と理由をリポジトリに記録する。

**必ずユーザーに確認すること**

- main への merge（CI の設定変更を含む PR は、その旨を明示し、差分を見せる）。
- 設計の方針を変える判断（README §10 の既存の判断を覆すもの、マイルストーンの順番や範囲の変更、選択肢があってユーザーの好みが関わるもの）。
- 本物の `op` を呼ぶ操作と、E2E リポジトリへの write。
- 外部に影響する操作、取り消せない操作（release や tag、リポジトリの公開、Homebrew tap への push、GitHub の設定変更、PAT や secret に関わる操作、課金が増えるもの）。
- このリポジトリと E2E リポジトリ以外への変更（slapex などは参照のみ）。
- ホストの Mac へのツールのインストールや設定変更。
- ユーザーに別のローカルセッションを起動してもらうとき（依頼文と起動の手順を添える）。
- CLAUDE.md の変更（下の 5.2）。

**報告と相談**

- 確認が必要なことが出たら、そこで止まって相談する。選択肢と、推奨とその理由を添え、複数あればまとめて聞く。それ以外は、区切り（PR ができたとき、マイルストーンの区切り）でまとめて短く報告する。
- コミットは 1Password 経由の SSH 署名。承認が得られないとき（ユーザーが不在）は、署名を外さず、その時点の状態を記録して待つ。

### 5.2 M0 で分かった進め方のこつ

- **merge:** 方法は merge commit。merge 後にブランチと worktree を削除する。前の PR のブランチを土台にした PR は、base を前の PR のブランチにして作り、前の PR の merge 後に base を `main` に付け替えてからブランチを消す。
- **レビュー:** ワーカーの完了報告は自己申告として扱い、別のワーカーに独立にレビューさせる（結論、直す点、実測の合否だけを受け取る）。修正が入ったら、修正分だけを再レビューさせる。レビュー役は、詳細を PR にコメント1つで残す。
- **CLAUDE.md の変更:** ワーカーは、オーケストレーターの依頼や記録だけを根拠に CLAUDE.md を書き換えない。案を PR の本文に書かせ、ユーザーが承認した文面を、オーケストレーターが自分で入れる。
- **依頼文に必ず入れる注意:**
  - ホストでテストやスクリプトを実行する前に、呼び出しを記録するだけの stub の `op` を PATH の先頭に置く（M0 で、本物の `op --version` が2回、意図せず動いた）。
  - 本物の github-mcp-server の image を起動するときは、外向きの通信を止め、`github_pat_` で始まるダミーだけを送る（方法は `docs/test-doubles.md`。M0 で、`ghp_` 形式のダミー token が GitHub に届いた可能性がある）。
  - 一時ファイルは scratchpad の下の自分専用のサブフォルダに置く（scratchpad はワーカー間で共有されている）。
  - 複合コマンドが hook に拒否されたら、単純なコマンドに分ける。拒否された操作を別の手段で回避しない。
  - 署名に失敗したら、署名を外さずに報告して止まる。
  - CLAUDE.md はディスク上の版を自分で読む（サブエージェントのコンテキストに入る CLAUDE.md は、セッション開始時の古い内容のことがある）。
- **利用上限で止まったワーカー:** 作業は worktree に残る。上限の解除後に、同じワーカーへ連絡して続きから再開させる（新しく起動し直さない）。

### 5.3 サブエージェントのモデルと、消費の抑え方（2026-11-30 にユーザーが決定）

- **2026-12-22 にユーザーが変えたこと（下の箇条より、こちらが優先）:**
  - **advisor は使わない**（廃止になる見通しのため。Claude Code の文書では、2027-01-05（UTC）に止まる）。取りまとめも、ワーカーも、`advisor` のツールが見えていても呼ばない。ワーカーへの依頼文に、その1行を書く（ワーカーの定義の行が main に入るまで）。ユーザー設定の `advisorModel`（全プロジェクトに効く）は、ユーザーの確認を得て外した（2026-12-22）。
  - **ワーカーのモデルは Opus 5.6。** ワーカーの定義（`.claude/agents/relay-worker.md`）の `model` を、PR #93 で `claude-opus-5-6` に固定した（merge 済み。§2 の 2026-12-22 の箇条）。`relay-worker` を起動するとき、Agent ツールの `model` は付けない（付けると、定義より優先される。別名 `opus` の指す先は Claude Code の版で変わる）。2026-12-22 の試しでは、別名 `opus` で起動したエージェントは `claude-opus-5-6` で動いた（記録の `"model"` で確かめた）。2026-12-16 までのワーカーは `claude-opus-5-5`。
  - **止まっているワーカー（5.5）を再開すると、5.5 のまま続く見込み。** PR #91 と #92 の続きは、新しいワーカー（5.6）に、同じ依頼文と指摘のファイルで頼む（オーケストレーターの解釈。ユーザーに伝えた）。

- **新しく起動するサブエージェントは、Opus／エフォート高**（Agent ツールの `model: "opus"`、`effort: "high"`）。最初の1本の通知で、実際のモデル名を確かめる。取りまとめのセッションは Fable／エフォート高、アドバイザーは Fable のままで、回数も絞らない。同時に動かす数は絞らない。
- **すでに動いている（止まっている）サブエージェントは、置き換えずにそのまま再開する**（再開にはモデルの指定がなく、元のモデルで続く見込み）。レビューの指摘の差し戻しも、元の作者を再開して戻す。例外: 文脈が大きくなった作者（設計メモの作者）への追加の作業は、新しい Opus のワーカーに任せる。
- **確認の重複を省く。** コードを壊してテストが落ちるかを見る確認は、作者には依頼文が名指しした点だけをさせ、広い確認はレビュー役に任せる。
- **コミットは、意味のある区切りだけ。** 保全のためだけの途中コミットはさせない（ユーザーの指示）。途中で止まる危険には、worktree を残すことで備える（merge が済むまで消さない）。
- 重い PR（`m1-hub-run` など）は Opus で進め、レビューで深さが足りないと分かった1本だけ、Fable に上げるかをユーザーに相談する。
- 背景: 2026-11-28 に、Fable のワーカー6本とレビュー役を並行させて Fable の上限に達し、取りまとめも含めて 2026-11-30 の朝まで止まった。Fable が尽きると、ワーカー、アドバイザー、取りまとめが同時に止まる。

### 5.4 M2 で分かった進め方のこつ

- **レビューは Codex（`Agent` の `subagent_type: codex:codex-rescue`。読むだけ）。** 1回目は全体、2回目は「must-fix が閉じたかと、直しで入った新しい must-fix だけ」。仕様書（README）は3回。依頼文に入れる: 前景で実行して Codex の文を返す（裏に回ったら、終わるまで待って、1回だけ返す）、何も変えない、`git --no-optional-locks`、テストも host も動かさない、見てほしい点、決めたので報告しなくてよい点。結果は、オーケストレーターが `.git/orch-notes/<名前>-codex-N.md` に、扱いと一緒に書き、作者には、そのファイルを読ませる。最後に、PR のコメントに残す。
- **指摘は、作者が、1件ずつ、コードで成り立つかを確かめてから直す。** 文書の PR では、「実装より強い言い方」「例外の抜け」「同じことを書いた別の場所が残る」が多い。直した後に、同じ言い回しを `git grep` で探させる。
- **オーケストレーターの確かめ（コードの PR）:** 記録するだけの stub の `op` を PATH の先頭に置いて、`scripts/dev.sh check`、`scripts/test-darwin.sh`（全 package）、`--race`、10 回の繰り返し（macOS と Linux）を、1本の裏のコマンドで順に流す（15〜20 分）。前後で tree が同じこと、stub が呼ばれていないこと、テストの子のプロセスが残っていないこと（役の引数や hub のフラグを書いたファイルを `grep -F -f` に渡して `ps` を引く）を見る。**自分の確かめが走っている worktree の作者を、終わる前に再開しない。** 繰り返しで1回でも落ちたら、待ちを足して隠さず、原因を突き止めさせる（Q5a では、ここから `start.go` の darwin の不具合が見つかった）。
- **merge:** head と CI を読み直す → `gh pr ready` → `gh pr merge --merge --match-head-commit <sha>` → `git pull --ff-only` → main と PR の head の差分が `progress.md` だけであることを見る → remote のブランチを消す → main の CI を、裏の `gh run watch` 1本で待って読む。**main の CI が走っている間に、`progress.md` を push しない**（走っている実行が取り消される）。
- **同じファイルを触る PR が2本あるとき:** 小さいほうを先に merge し、もう片方に main を取り込ませ（merge commit。force-push しない）、合わせた head で確かめをやり直す。
- **署名:** プロセスごとに、最初の1回で承認が要る。サブエージェントも同じプロセス。ユーザーが戻ったら、`signing-warmup` を流す。署名が失敗したら、staged のまま、下書きを残して待つ（作者にも、そうさせる）。
- **ユーザーの「merge する」は、どの確認への答えかを確かめる。** 前に出した確認の箱への答えが、後から届くことがある。準備のできていない PR は、merge しない。
- **日付と時刻を書く前に、`date` を見る**（何度か、違う時刻を書いた）。
- **依頼文を書く前に、`progress.md` を「<PR の役>の依頼文に入れること」で検索する**（Q5a で、入れ忘れた）。
- **`cd` で worktree に入ると、セッションの作業フォルダが変わる。** Bash では、毎回、絶対パスで `cd` する。同じ worktree で、git のコマンドを並行させない（index の lock がぶつかる）。

### 5.5 M3 で分かった進め方のこつ

- **実装の PR を、依存の順の波に分ける**（触るファイルが重ならないものを並べる。同じ package にテストを足す2本は、2本目の merge の前に、合わせた状態で `check` と macOS の `--race` を流す）。
- **Codex への依頼文には、`-` で始まる語とバッククォートを書かない**（補助のスクリプトが、オプションとして読む）。転送役が、時間の上限で先に戻ることがある。依頼文に「裏に回ったら、終わりを待ってから、1回だけ戻す」と書く。戻りが空なら、転送役の裏のコマンドの出力のファイルを読む。
- **Codex の指摘の全文は、オーケストレーターの文脈にしかない。** 受け取ったら、項目ごとに、場所、何が起きるか、直す形を、`.git/orch-notes/<PR>-codex-N.md` に書き出し、作者には、そのファイルを指す（1行の要約だけを渡さない）。
- **指摘は、「直すもの」と「直さず、Known limits に書くもの」に分ける。** 線は、(a) 利用者に見える誤りと、その PR が入れた後戻りは直す、(b) 同じ UID の、形を偽る相手への備えは足さない（D33）、(c) 共有の部品の作り替えは、その PR でしない（後の候補に書く）。
- **レビューを出す前か、遅くとも直しを頼む前に、その head の CI の結果を読む**（P9 で、test が失敗していたのに、実行中のまま次に進んだ）。**出力の全体を比べるテストは、PATH の探し先など、環境に依る行を、決めた環境で作る。**
- **テストは、回収した後の pid や process group、ファイルから読んだ pid に、signal を送らない。** 子は、signal の後に回収する。残った子は、子の側の口（stop のファイルなど）で終わらせる。kill -9 の場面は、テストの役が、合図で自分に送る。何度も差し戻しになったので、依頼文に最初から書く。
- **作者の文脈が 30 万を超えたら、直しは新しいワーカーに頼む**（作者の worktree を、変更がないことを確かめて消し、新しいワーカーが、push 済みのブランチから始める）。直しが小さく、圧縮の直後なら、同じ作者でよい。大きな直しは、checklist のファイルを作らせ、まとまりごとに push させる。
- **main への `progress.md` の push は、実行中の main の CI を取り消す。** merge の後は、main の CI の結果を読んでから push する。
- **時刻は、`date` を `now.txt` に書いてから、そこから入れる。** 「ごろ」の時刻を手で書かない。
- **署名の鍵が変わった（2026-12-08）。** ECDSA の鍵でも、`git log -1 --show-signature` が Good なら進める。承認の出方は、まだ聞けていない。

## 6. ユーザーについて

- kiyohara（Tomokazu Kiyohara）。判断、merge の承認、GitHub の UI 操作、実機確認を担う。
- 報告は日本語。コード、コメント、コミットメッセージ、エラーメッセージは英語。
- 実装言語は Go（slapex で Go、GoReleaser、Homebrew の知見がある）。Python はあまり好まない。
- コミットメッセージに `Co-Authored-By: Claude ...` 行を付けてよい。
- 将来 GitHub で公開する可能性がある（いまは private）。

## 7. リポジトリと参照

| リポジトリ | ローカル | 内容 |
|---|---|---|
| `kiyohara/mcp-repo-relay` | `~/projects/mcp-repo-relay` | 本体（private） |
| `kiyohara/mcp-repo-relay-e2e` | `~/projects/mcp-repo-relay-e2e` | E2E の操作対象（private）。`main` と `e2e-fixture` branch、`e2e` ラベルがある。issue と PR は 0 件 |

- E2E 用の fine-grained PAT は、Repository access が `mcp-repo-relay-e2e` だけ。権限は Actions: Read、Commit statuses: Read、Issues: Read and write、Pull requests: Read and write、Metadata: Read。
- 移行元の資料（参照のみ）: `~/projects/slapex` の `.agents/mcp/github-op-integrated/`、`doc/design/decision-log/0023`、`0051`、`0053`、`.goreleaser.yaml`、`.github/workflows/release.yml`。同じ wrapper を使う、ほかのリポジトリの README（トラブルシュート表）と、PATH の補完の改善。背景は README §1。
- Homebrew tap: `~/projects/homebrew-tap`（`kiyohara/homebrew-tap`）。
- この Mac にあるもの: Docker Desktop、1Password CLI、`gh`、Codex の plugin（レビュー用）、MCP host（`claude`、`codex`、`cursor`、`cursor-agent`。**ワーカーもオーケストレーターも起動しない。host を使う手順は、ユーザー本人が行う**）。Go、golangci-lint、github-mcp-server のバイナリはない。
