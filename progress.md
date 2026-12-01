# progress.md — オーケストレーション用の状態ノート

mcp-repo-relay の開発を取りまとめるセッション（オーケストレーター）が、現在の状態、決まったこと、未決事項、次の手順を把握するためのノート。**仕様は README.md、作業ルールは CLAUDE.md、このファイルは「いまどこにいて次に何をするか」** を受け持つ。

- このファイルを変更するのはオーケストレーターだけ。状態が変わるたびに更新し、main に直接コミットして push する。
- 細部はここに書かず、場所を指す（README §10、`docs/`、PR の本文とコメント）。
- 2026-11-27 に M0 の完了にあわせて全面的に整理した。それ以前の経緯（Cowork セッションからの引き継ぎ、cloud セッションでの開発の制約、M0 の各 PR の経過）は、`git show 82c3c2a:progress.md` で読める。

---

## 1. いまの状態（2026-12-01）

| マイルストーン | 状態 |
|---|---|
| M0（調査と雛形） | **完了。** PR #1（雛形）、#2（調査）、#3（開発環境のローカル化）、#4（op のモックと偽 upstream）を merge 済み |
| M1（hub 単体） | **実装は完了（2026-11-30）。** 設計メモ（PR #6）、実装の PR #7〜#23、後片付けの PR #24〜#26、#28 を merge 済み。exec と docker の両方で、完了条件の自動テストが通る。実物（Docker、`op`、MCP host）での確認は M4。hub が応答を途中で切る件の直し（PR #30。案 B）と、不安定なテスト2件の直し（PR #29）も、2026-12-01 に merge 済み。`TestRunLeak/ok` の直し（PR #31）も merge 済み。exec 方式の port の窓の文書（PR #32、#33）も merge 済み。窓を閉じる実装は M2 に入れると、ユーザーが 2026-12-01 に決めた（README §10 の D53）。**残り: 小さいものだけ（§2 の先頭の「M1 の残りの小さいもの」）** |
| M2（relay）〜 M5（配布） | 未着手 |

- **最新の状態と次の手順は §2 の先頭。** main には PR #1〜#26、#28〜#31 が入っている（PR #27 は閉じた。最新の merge は PR #31、`22576d5`、2026-12-01）。以下の PR #30 の時点の確認の記録は、そのまま残す:**PR #30 までをまとめた main で、`scripts/dev.sh check`（race を含む）、`scripts/test-darwin.sh`（11 パッケージ）、`scripts/test-darwin.sh --race ./internal/hub ./internal/cli` が通ることを確かめた（2026-12-01。stub の `op` は呼ばれていない）。main の CI も、merge commit `586866c` で成功した。作業用の worktree とブランチは、すべて片付けた（残っているのは `main` だけ）。** それより前: PR #25 までをまとめた main で、`scripts/dev.sh check`（race を含む。約 30 秒）と `scripts/test-darwin.sh`（11 パッケージ）が通ることを確かめた（stub の `op` は呼ばれていない）。`TestUpstreamClosedEarly`（PR #15 で直した）は、その後の CI で再発していない。CI の race の step は、PR #25 で約 150 s から 80〜98 s になった。
- **M0 の後に進めた作業（2026-11-27〜）:**
  - **PR #5（host のプロトコル確認用の道具）は merge 済み**（merge commit `a3e5a6b`、main の CI は成功）。記録用の stdio MCP server は `tools/mcp-host-probe/`、手順書は `docs/host-protocol-probe.md`。レビューの詳細は PR #5 のコメント。
    - **host の確認はまだ行っていない。ユーザー本人が手順書に沿って実行する**（確認用のフォルダで host を起動すると、user 側の MCP server、hook、plugin も動き、承認や trust の記録も残るため、ワーカーには任せない）。所要の見込みは、最小限で30〜45分、全部で2時間ほど。M2 の依頼文を作る前に、最小限の回が済んでいれば足りる。結果は手順書の表に書き込んでもらい、このファイルと M2 の計画に反映する。
    - 実測の前に分かっていること（公式ドキュメントと、MCP の Go SDK での実測）: Claude Code の新しい runtime は stdio の server に 2026-07-28 を尋ねる。ただし問い合わせを7日間省くことがある。Go SDK の client は、`server/discover` にどの error code を返しても `initialize` に戻る。Codex の `startup_timeout_sec` の既定は 10 秒で、relay の承認待ち（README §6.2 の例は 120 秒）より短い。Cursor のドキュメントは `type: "stdio"` を必須としている（README §5.1 の例にはない）。
    - 残っている追記: `docs/manual-test.md` から手順書へのリンク、CLAUDE.md のレイアウトは PR #13 で入った。`docs/manual-test.md` からのリンクは、M1 の README 反映の PR（K）に含める。
  - **PR #6（M1 の設計メモ `docs/design/m1-hub.md`）は merge 済み**（2026-11-28、merge commit `0dcf9a2`、main の CI は成功）。レビュー2回と差分の確認1回を経た。経過は PR #6 のコメント。**M1 の実装の仕様は、このメモ**（契約は §2、分け方と PR ごとの決まりは §9、ユーザーの決定と README に入れる変更は §10、設計判断の案 D21〜D33 も §10）。
    - ユーザーが決めたこと（すべて推奨どおり）: 2026-11-27 の J1〜J8（メモ §10.1）。2026-11-28 の U1（hub が起動する子に渡す PATH からも、空と相対のフォルダを除き、除いたらログに1行出す）と U2（upstream の後始末に失敗したら、hub は 0 以外で終わり、ログに残す）。
    - 作者が決めて、ユーザーに伝えてある細部（異論なし）: hub は `op`、`docker`、upstream のコマンドを PATH の絶対パスのフォルダだけで探す。運転中に upstream が終わると終了コード 3。secret の取得は 90 秒で打ち切る（M4 で見直す）。config の構文エラーは「ファイル名:行番号」だけを出す。socket を置くフォルダは自分だけのものに限る（`hub --socket /tmp/x.sock` は失敗する）。
    - **merge の後にユーザーへ伝えて、決まったこと（2026-11-28）:** (1) U2 の終了コードは 4（作者の判断）。(2) 後始末の失敗（4）は、停止のときだけでなく、起動の失敗（2）や運転中の終了（3）より優先する。ユーザーの決定の文言（停止の途中）より広いが、**ユーザーが「そのままでよい」と決めた**（狭める案はメモ §7 の「採らなかった案」）。(3) PATH の要素がすべて除かれると、子に `PATH=` が渡り、子は今いるフォルダを探す。対策は入れていない（メモ §11.2。D20 の補完が入る M3 で、PATH が空にならなくなる見込み）。ユーザーに伝えてあり、異論は出ていない。
  - **M1 の実装: 第1波の6本を 2026-11-28 に起動した。** 同じ日に Fable の利用上限で、B、C、D、E と PR #8 のレビュー役が止まり、**2026-11-30 に、同じワーカーをそのまま再開した**（方針は §5.3）。worktree は `.claude/worktrees/agent-<id>`。共通の依頼文は scratchpad の `orchestrator/m1-wave1-common.md`、レビュー役のものは `orchestrator/m1-review-common.md`（scratchpad が消えていたら、メモ §9.2 と CLAUDE.md から作り直す）。止まったワーカーは `SendMessage` に id を渡して再開する。

    | PR | ブランチ | PR | 作者の id | レビュー役の id（Opus 5.5） | 状態（2026-11-30。括弧は merge commit） |
    |---|---|---|---|---|---|
    | P | `m1-procenv` | #7 | `a2fccb263114a348f` | （Fable。終了、worktree 削除済み） | **merge 済み**（`564b2c8`） |
    | A | `m1-config` | #8 | `a74c675aa6c962917` | （Fable。終了、worktree 削除済み） | **merge 済み**（`536e1eb`） |
    | B | `m1-secret` | #10 | `abfa9df9bde29e0ab` | `a3ef2604f4de0ff19` | **merge 済み**（`d99edec`） |
    | C | `m1-upstream-exec` | #12 | `a68ea1bdd8a1511c1` | `ae843b0f17223e9e0` | **merge 済み**（`b00b234`） |
    | D | `m1-hub-server` | #9 | `aed9af85f5c2865f9` | `aaff87b630c53e10f` | **merge 済み**（`5619497`） |
    | E | `m1-fakedocker` | #11 | `a59b73adde12ecd58` | `a0f1798bf49820cd5` | **merge 済み**（`74cc196`） |

    - **2026-11-30: 第1波の6本は、レビューと直しを経て、ユーザーの確認を得て merge した。** worktree とブランチ（作者6、レビュー役4）は削除済み。作者とレビュー役の id は、もう再開に使えないと考える（追加の作業は新しい Opus のワーカーに任せる）。F、G、H、I の依頼文に入れる注意は、各 PR の再レビューのコメントと、scratchpad の `orchestrator/m1-memo-fixes.md`。

    - **第1波でオーケストレーターが決めたこと（2026-11-30 にユーザーへ報告した。異論は出ていない）:**
      - B: 取り消しと期限切れでは、`op` 本体が終わった後も、group に残りがあれば group に SIGKILL を送る（レビューの案 A。C と同じ考え方）。成功の経路では kill しない（本物の `op` が補助のプロセスを残す作りかを確かめていない。M4 で見る）。
      - B: `env:` の参照は、エラーのどの Kind にも写さない（名前の場所に token を貼り間違えると、エラーに出るため）。メモ §4.2 の「エラーには参照を入れてよい」を、`env:` について狭めた。
      - B: `WaitDelay` は `KillGrace` + 1s のまま（縮める案は、M4 で本物の `op` の所要を見てから）。
      - D: **upstream が決められるバイト列を、hub 自身が書くものに出さない**（新しい決まり。README §7 の下。メモに D の番号で入れる）。`http.Transport` は、upstream がリクエストより先に送ったバイト列を、標準の `log` に引用つきで出す（レビューが再現。ダミーの token が出た）。対処: keep-alive はやめない（レビューの案 A は採らない。経路が狭まるだけで、upstream に届くヘッダとメモ §6.3 が変わる）。hub のプロセスの入口（I の CLI）で、標準の `log` の出力先を「中身を出さず、固定の1行だけを出す writer」に向ける。`Redactor` には頼らない（config に token を直接書いた場合、`Redactor` はその値を知らない）。hub のプロセスでは `slog.SetDefault` を使わない（slog と標準の `log` はつながっている）。G の `TestMain` で、標準の logger に書かれたらテストを失敗させる。hub のプロセスを相手に、upstream の役がダミーの token 入りの余分なバイト列を書き、stderr に出ないことを確かめるテストを、I に1本持たせる（G では `TestMain` の見張りに掛かるため）。
      - D: `Activity()` の時刻を、リクエストが終わった時点でも更新するか（長い SSE の直後に idle と見なされうる）は、メモ §2.2 と §6.3 で決める（使うのは M3）。D の merge は止めない。
      - D（追加の確認の結果）: 壊れた応答の中身（upstream が写した `Authorization` など）が、Go のエラーの文言ごしに hub の Logger に warn で出る（レビューが再現。標準の `log` は通らないので、CLI の対処では塞がらない）。D で直す: 転送のエラーは固定の分類だけを出す。`ErrorLog` は文言を捨てて固定の1行だけを出す。
      - C: reap の後、`Done` が閉じる前（最大 500ms）の `Stop` が、group を確かめずに signal を送る（レビューが、消えた group に送ることを再現）。直し方: reap 済みなら、送る前に group を確かめる。**残る窓（確かめてから送るまでの間）は M1 では受け入れ、メモ §11.2 に書く**（reap せずに終了を知る作りは入れない）。ユーザーに、残るリスクとして伝える。あわせて、後始末の確認は、分からないときに「残っている」に倒す。CI で 10 回に 1 回落ちる port の衝突は、テストの側で直す。`Env` を型で守る変更（§2.2 の宣言の変更）は、M1 では入れない。
      - E: 偽の `docker` を4点直す。`exit_early` と `READY_DELAY` の両方で「`docker port` は成功したが ready の前に終わる」場面を作る。`crash_after` の起点は「最初のリクエストに応答した後」。`--port` を省いたら 8082 とみなして `-p` と比べる。`docker stop -t 0` は 64 で、`-t` が効くことをテストで見る。
      - **config に token を直接書いた場合に、どこまで守るか（ユーザーが推奨どおりに決めた。下の「ユーザーが決めたこと」の 4）:** hub 自身の出力には、config の値も upstream のバイト列も出さない（上の決まり）。一方、upstream の子プロセスの出力は `Redactor` を通るが、`Redactor` が知っているのは解決した secret だけ。展開後の注入ヘッダの値と環境変数の値も伏せる対象に入れる案がある（D のレビュー役。`X-MCP-Tools` の tool 名なども伏せられて、ログが読みにくくなる）。キー名に token を書いた場合の扱いと一緒に聞く。推奨: 直接書くのは誤った使い方として README §7 に明記し、伏せる対象は広げない。
    - **設計メモに後でまとめて入れる直し**（新しい Opus のワーカーに1本の PR で任せる。第2波の F、G と並行させる。細部は各 PR のレビューのコメント。作業用の一覧は scratchpad の `orchestrator/m1-memo-fixes.md` にもある）:
      - P（PR #7 のコメント）: §2.2 か §2.3 に `PATH=`（空の値）の扱い。§2.3 の「`<要素>/<name>` のまま」を `filepath.Join` の挙動に合わせる。§11.2 に symlink ごしの `..`。§2.1 の G の warn に「残った要素の数」の属性を足す。
      - A（PR #8）: §2.2 の `Template.String()` の「ログに出してよい」をやめる。§2.4 の「ログに出してよいもの」から `Args` を外す。§3 の「16進40桁」「行番号が合う」「10 種類」。§3.1 に空の `image` と `command`、Unicode の区分、NUL、`path` の意味。
      - B（PR #10）: §4 の【実測: `cmd.Cancel` と `WaitDelay`】は実装と違う（signal は自前で group に送る）。期限切れから戻るまでの最悪は約 2×`KillGrace` + 1s（M2 の relay の待ち時間に効く）。§4.2 の `env:` の参照。§8 の代役に `fake-op`。成功の経路で group に子が残る場合を §11.2 に（M4）。
      - C（PR #12）: §8 と §11.2 の「exec では後始末の失敗を作れない」は、確認の側では成り立たない（zombie と signal 0）。§2.4 の `Output` を包む writer、`ErrWaitDelay` は終了コード 0 のときだけ、`Env` の fmt の限界。
      - D（PR #9）: §6.3（`Activity` の定義、`Drain` は ctx を約 1s 超える、dial を断ったときは 503 `upstream_exited`、停止中を優先、trailer の `X-Relay-Error`）。§6.4（検査は4つ、順番、macOS の上限 103 バイトは実測済み）。§6.1（health の 503 に `X-Relay-Error` なし）。M2 への申し送り（`net/http` 自身が返す 400、431、501 と `OPTIONS *` の 200 には印がない）。上の「upstream のバイト列を出さない」の決まりを §6.3、§7、§9 の G と I の行に。
      - E（PR #11）: `--listen-host`、`--port` の省略、`crash_after` の起点、メモにない helper。
      - **G、H、I の依頼文に入れる決まり:** `*config.Config`、`Pair`、`Template`、`[]Template`、secret の `Error.Ref` を、ログ、エラー、`%v`、`%#v` に渡さない。漏れのテストに「検証を通る config のヘッダの値と `args` にダミーの token を直接書いた場合」を足す。G は `Resolver.Check` を必ず通す。`KindFailed` のときは `Detail` と `ExitCode` を error のレベルで1行出す。`PhaseSecrets` に振る前に `Run` の `ctx` を先に見る。URL は `url.URL{Path: ...}` で作る。`CheckSocketPath` の4つ目のエラーの Phase を決める。I は複数行の `*config.Error` の接頭辞の付け方を決める。socket のパスが上限に収まらないテストは、`os.MkdirTemp` の短いフォルダと `t.Cleanup` を使ってよい（PR #13 の文言。merge まで CLAUDE.md には載っていないので、依頼文に書く）。D の PR の本文にある helper の名前を使い回す。
      - K: `docs/test-doubles.md` に `fake-op`（B）を載せる。題と「どちらも…」の文、§5 の「偽の `docker`」の項目を直す（E）。
    - **ユーザーが決めたこと（2026-11-30。6点とも推奨どおり）:**
      1. プロセスの group に signal を送るときに残る窓（確かめてから送るまでの間に番号が使い回される）は、M1 では受け入れ、メモ §11.2 に書く。
      2. race detector を有効にする。CI の workflow と開発用スクリプトを変える PR を別に作り、差分を見せて merge の確認を取る。
      3. config のキー名（`=` の左）に token を書いた場合は、いまの挙動を受け入れ、README §7 に明記する（テストで固定済み）。
      4. config に token を直接書くのは誤った使い方として README §7 に明記し、`Redactor` が伏せる対象は広げない。
      5. CLAUDE.md の socket の行に「上限に収まらないときに限り `os.MkdirTemp` と `t.Cleanup`」を足す。
      6. CLAUDE.md のレイアウトに `internal/procenv`、`internal/testutil/fakedocker`、`tools/mcp-host-probe` を足す。
    - **PR #13（CLAUDE.md だけ。上の 5 と 6 の文面）は、ユーザーの確認を得て 2026-11-30 に merge した**（`81bb2a6`）。worktree とブランチは削除済み。起動済みの5本の worktree は、この merge の前の main から切ってある（依頼文に同じ文言を書いてあるので、支障はない）。
    - **次の一団（2026-11-30 に起動。すべて Opus／高）:** 設計メモの直し（`m1-memo-fixes`）、race detector（`m1-race`。CI の workflow を変える）、F `m1-upstream-docker`、G `m1-hub-run`。F と G の依頼文には、上の「設計メモに後でまとめて入れる直し」と決まりを直接書き、優先の順を「main のコード、依頼文、設計メモ」とする（メモの直しの merge を待たない）。**K `m1-readme` は、メモの直しが merge されてから起動する**（K はメモ §10 を README に写すため）。第3波（2本）: H `m1-hub-run-docker`、I `m1-hub-cli`。
    - **main の CI が、`b00b234`（6本の merge の直後）で1回落ちた。** `internal/hub` の `TestUpstreamClosedEarly` が、ログの `reason`（`closed_before_response`）を待って時間切れ。手元（コンテナと macOS）と PR #9 の head の CI では通る。仮説（未確認）: 偽 upstream が body を読まずに閉じるので、タイミングで RST になり、hub の分類が変わる。直す PR `m1-hub-closed-early` を起動した。直るまで、ほかの PR の CI でこのテストだけが落ちたら、再実行してよい。

      | 作業 | ブランチ | ワーカーの id（Opus／高） | 状態（2026-11-30） |
      |---|---|---|---|
      | 不安定なテストの直し | `m1-hub-closed-early` | - | **PR #15、merge 済み**（`e17a9e6`）。**直ったかは、回数でまだ確かめている途中**（直す前の失敗は約 18%。直しを含む run が15本ほど続けて通るかを見る。落ちたら、失敗のメッセージに `reason` と `error_type` が出る） |
      | 設計メモの直し | `m1-memo-fixes` | - | **PR #16、merge 済み**（`248c965`）。D34〜D42 と、U3〜U7、オーケストレーターの判断が入った。**PR #17、#18 の merge の後に直す箇所がある**（「PR #18 で実装中」を「実装済み」に、F の最終の実装との照合、PR #17 の名前。PR #16 の再レビューのコメントに一覧）。H の PR か、小さな PR で直す |
      | race detector | `m1-race` | - | **PR #14、merge 済み**（`cb20adf`）。CI と `scripts/dev.sh check` に race の step が入った。**CLAUDE.md の「ビルドとテスト」の2行の直しが要る（ユーザーの承認が要る。文案を見せる）** |
      | config の後追い | `m1-config-followup` | - | **PR #19、merge 済み**（`187e666`） |
      | F | `m1-upstream-docker` | - | **PR #18、merge 済み**（`0bbef1e`）。docker の後始末の全体の期限（`StopGrace` + 30 秒）、`readyTarget` の直しを含む。実物の Docker でしか確かめられない点は PR の本文（M4 の E2E） |
      | G | `m1-hub-run` | - | **PR #17、merge 済み**（`3785fb3`）。Phase と終了コードの表は PR の本文 |
      | K | `m1-readme` | - | **PR #20、merge 済み**（`7b3ab49`）。README §10 に D21〜D42。**PR の本文に CLAUDE.md の変更の案が3点ある**（D21 への参照、`docker` を実行する前の確認と socket の 0700 のフォルダ、D34。ユーザーの承認が要る。race の2行と一緒に文案を見せる） |
      | I | `m1-hub-cli` | - | **PR #23、merge 済み**（`f33cf0e`）。SIGHUP での停止を含む（ユーザーが merge で承認） |
      | H | `m1-hub-run-docker` | - | **PR #21、merge 済み**（`f41052a`）。README の Status と §12 の M1 が「完了」になった |
      | 後片付け: race の時間 | `m1-race-children` | - | **PR #25、merge 済み**（`5327e5a`、2026-12-01）。`internal/testutil/raceexit`。製品のコードを子として動かす役には `GORACE` を渡さない。子を起動する harness は `raceexit.RequireNoReport` を使う |
      | 後片付け: 文書 | `m1-docs-wrapup` | - | **PR #24、merge 済み**（`52ae011`、2026-12-01）。README §10 に D43〜D50。§8、§12、§14 |
      | 後片付け: macOS の race | `m1-darwin-race` | - | **PR #26、merge 済み**（`2eaa923`、2026-12-01）。`scripts/test-darwin.sh [--race] [パッケージ...] [-- ...]`。プロセスを扱う変更の PR と、マイルストーンの区切りで `--race` も実行する。CLAUDE.md の3か所（macOS のテストの行、race の文、レイアウトの `raceexit`）は、ユーザーの承認を得て PR #28 で入れた |
      | 応答が途中で切れる件（製品のコード） | `m1-hub-buffer-body` | `ab11b8379bfe6b3ef` | **PR #30、merge 済み**（`586866c`、2026-12-01。ユーザーの確認を得た。再レビューは「このまま merge してよい」。レビュー役 `af427b9f4e1666d46`。worktree とブランチは削除済み）。ユーザーが 2026-12-01 に案 B に決めた: hub は、リクエストの本文を最後まで受け取ってから upstream に渡す。上限は 64 MiB。実装: `forward` が、入口の確認と flight の登録の後に `io.ReadAll(http.MaxBytesReader(...))`。`bytes.Reader` と `ContentLength` で proxy に渡す。`GetBody` は nil。足した code: `request_too_large`（413。`Connection: close` つき）、`bad_request`（400。壊れた chunked は、502 `upstream_unreachable` からこれに変わる）。reason `bad_request`。README §10 に D51、§4.2、§6.3、§7、§12。設計メモ §6.2、§6.3、§8、§10、§11.2。PR #29 と重なっていた `type roundTripFunc` は、main を取り込んだ後に片方を消した。**残るリスク（文書に書いた）:** 本文がメモリに載る（応答が終わるまで約 1 倍、読み込みの途中は 2 倍強。1件 64 MiB まで、件数の上限なし）。`Content-Length` で上限を超える本文を Go の Transport が送ると、413 ではなく `broken pipe` になることが多い。本文の読みに期限がない（M3 で決める）。**M2 の relay への申し送り:** 64 MiB を超える本文は、送る前に relay が断る。hub への本文の書き込みのエラーは「hub が受け付けなかった（upstream には何も届いていない）」。知らない `X-Relay-Error` の code は hub の失敗。200 の応答も途中で切れうるので、`tools/call` を無条件に再試行しない。`GetBody` を設定すると、Transport は、再利用した接続に1バイトも書けずに失敗した POST だけを送り直す（idle の接続が閉じた瞬間の 502 を減らせるかもしれない。いまは nil。`TestOutgoingBody` が押さえている）。**この PR の外の気づき:** 入口で断る既存の応答（404、415 など）は `Connection: close` を付けないので、本文を送るのをやめたクライアントには応答が届かない。経緯: 最初の直し（full duplex。PR #27）は、レビューで、前になかった失敗を持ち込むと分かり、やめた（PR #27 は閉じた。ブランチ `m1-hub-done-idle` は、PR #30 の merge の後に、ローカルとリモートの両方で消した。先頭は `ac159ee`。GitHub の PR #27 から復元できる）。**教訓: 製品の挙動を変える直しは、比較と検証の後に判断を出す。レビューは、その直しを推した本人ではない目で** |
      | 不安定なテストの候補（PR #31 でレビュー中。下の行） | - | - | **`TestRunLeak/ok`（`internal/hub`）が、`-count=20 -cpu 1,2,4` の 60 回中1回落ちた（2026-12-01。PR #30 の再レビュー）。** `dial unix .../h.sock: connect: no such file or directory`: `OnReady` の後なのに socket がなかった（`Run` がもう終わっていた）。同じバイナリで、このテストだけを 300 回、package 全体をもう 60 回回して、再現せず。転送を通る前の段階なので、PR #30 とは関係ない、とレビュー役は判断した。**推測（未確認）:** exec の upstream の port の競合（設計メモ §5.1。J8 で受け入れたもの）が、ready の後に起きた。ready の確認に別のプロセス（並行するテストの偽 upstream）が答え、その後で子が `address already in use` で終わると、`Run` は終わって socket を消す。`startReady` がやり直すのは、ready の前に終わったときだけ。M1 の後片付けの最後か、M2 の最初に調べる |
      | M1 の残り（小さいもの） | `m1-hub-runleak-flake` | `a3736d54a795fe8a4` | **PR #31（draft。先頭 `5702e8a`、署名つき2コミット。テストと設計メモ §8 だけ）。2026-12-01 にレビュー役 `ad531bd506924046c`（Opus／高）を起動した。結果待ち。作者の worktree は `.claude/worktrees/agent-a3736d54a795fe8a4`（merge まで残す）。** 作者の結論: わざと作った場面（`s.Port` を先に listen して 200 を返す）で、同じ文言の失敗が3回中3回出た。2026-12-01 に落ちた1回の原因としては未確定（ログがない）。自然な衝突は、直す前の 48 回、直した後の 60 回で 0 件。直し: `startReady` は、exec では `OnReady` の後に子の `listening on ...` の行を待ち、`Run` が「port を取られた」形で終わったら起動し直す。`portTaken` は `PhaseRuntime` + `*upstream.ExitError` + ログの `address already in use` も拾う。新しいテスト `TestRunTakenAfterReady`、`hub-test-child` の `-listen-after FILE`。設計メモ §8 に追記2つ（(3) の `PutIdleConn` を含む）。**作者が報告した製品の挙動の懸念（未検証。レビュー役に、退けられるかを確かめさせている。ユーザーの判断が要る）:** exec の upstream で、`PickLoopbackPort` から子の bind までの間に、ほかのプロセスが port を取って ready の確認に答えると、hub が ready になる。その直後の要求は、注入したヘッダ（token）つきで、子ではない listener に転送される（作者の一時テストで 10 回中 10 回）。子が bind に失敗して終わると hub は終了コード 3。`ready_path` が空だと条件が広がる。docker には窓がない（作者の主張）。設計メモ §5.1 の「残る危険」はこの窓を書いていない。作者の案: (1) 受け入れて文書だけ直す、(2) ready の後にもう一度確かめる、(3) port の持ち主を OS に問い合わせる、(4) port の決め方を変える（fd を渡す、port 0 で報告させる）。作者の推奨は「M1 は (1)、M2 で (2) か (3)」。**J8 の受け入れの範囲に関わるので、レビューの結果が出てから、案と推奨をまとめてユーザーに相談する（比較と検証の後に判断を出す）。** 設計メモ §5.1 と README §7 の文面は、その判断の後で直す。(2) の `Connection: close` は別件のまま。**レビューの結果（2026-12-01。PR #31 のコメント）:** PR #31 は「このまま merge してよい。必須なし」。推奨1点（`startReady` の Cleanup が `Run` の戻り値を捨てている。失敗のときに `Logf` で出す）と細部3点を、作者に戻した。**作者は4点とも直して push した（先頭 `c037592`。足されたコミットは `8d132e3`、`c037592`。署名つき。触ったファイルは同じ3つ）。同じレビュー役に差分の再レビューを頼んだ。** **再レビューの結果（2026-12-01。PR #31 の2つ目のコメント）: 「直してから merge」。** 4点の直しは意図どおり（新しい記録は、型、Phase、Stage、終了コード、固定の msg だけ。わざと失敗させた出力にダミーの token は出ない。`abandon` は `r.limit` で打ち切る）。**必須が1つ:** `TestRunTakenAfterReady` が、macOS の race つきで 18 回中 5 回落ちた（`the other listener never got the port`。`5702e8a` からあった問題。前回のレビューの見落とし）。hook の Listen が `EADDRINUSE` で失敗し、「ほかのものが持ち続けている」と決めて進むが、直後に子が同じ port に bind できている。何が一瞬 port を持っていたかは不明（単独の bind は 0/6000）。レビュー役の案: hook が自分で port を持ち、`s.Port` と `-port` を書き換える（手元で 20/20）。**作者に戻し、作者は直した。ただし、コミットの署名が通らず（`1Password: failed to fill whole buffer`。ユーザーが不在）、直しは作者の worktree（`.claude/worktrees/agent-a3736d54a795fe8a4`）に stage したまま未コミット、未 push。push 済みの先頭は `c037592` のまま。コミットメッセージは scratchpad の `m1-hub-runleak-flake/msg5.txt`。ユーザーが戻って署名が通るようになったら（`signing-warmup` で確かめる）、作者を `SendMessage` で再開して、コミット、push、PR の本文の更新をさせる。その後、同じレビュー役にもう一度差分を見せ、通ったらユーザーに merge の確認を求める。同じ理由で、この `progress.md` の変更（「別の窓」と再レビューの記録）も、main の checkout に stage したまま未コミット。** 作者の報告: macOS の race つきの package 全体で再現した（`-test.count=15` で2回、`=20` で3回。そのテストだけの 50 回では落ちない）。hook の Listen が失敗したとき、port を持っていたものは接続を受けず（直後の dial は `refused`）、約 20ms 後にはいない（`netstat` に行がない、次の bind は通る）。テストのプロセス自身の socket でもない。正体は不明。元の `TestRunLeak/ok` との関係は、ないという見立て（接続を受けないので ready の確認に答えられない。`Run` の子が当たれば ready の前の失敗で、やり直しで拾われる）。直し方はレビュー役の案（hook が `127.0.0.1:0` に自分で listen して持ち続け、spec の `Port` と `-port` を書き換える）。細部のエラーの文言もそろえた。直した状態で: `check` 通過、macOS の race つき `-test.count=20` と race なし `=20` は全体が通過（そのテストは 20/20）、Linux は 60/60 と race つき 10/10。stub の `op` の記録は空。 教訓: プロセスを扱うテストを足した PR は、作者にも macOS の race つきを繰り返させる（1回では足りない）。**この不安定なテストは、まだ「解決」と書かない:** あの1回の原因は未確定で、レビュー役は macOS では別の原因（pid の使い回し）の可能性が残るとしている。次に落ちたときに原因が分かるようにするのが、推奨1点の目的。**port の窓について、レビュー役が自分の一時テストで確かめたこと（Linux と macOS）:** 窓はある。ただし条件つき: 偽の listener が子の起動より前に port を取っていれば 10/10 で届く。子の起動を見てから取る場合（argv から port を知る相手に近い）、速い upstream ではほぼ起動の失敗になり、届くのは 0〜1/10。起動の遅い upstream（約 400ms 後に bind）では 10/10。相手の応答は、そのままクライアントに返る（応答を偽れる）。`ready_path` が空だと 404 でも ready になる。**README §7 と D28 は、token がほかのプロセス（別のユーザーを含む）に届きうることを、すでに書いて受け入れている。誤っているのは、守りがどこまで効くかの1文**（「upstream が生きたまま bind に失敗した場合は防げない」。実際は、bind に失敗して普通に終わる子でも、終わるまでの間は届く）。新しい事実は、応答を偽れること、M2 の relay が ready の直後に `initialize` を送るので場面が成り立てばほぼ確実に当たること。**未確認:** 「Docker が host の port を先に持つ」（docker は当たらない、の前提。M4 で本物の Docker で確かめる）。**別の窓（運転中・終了のとき）は、レビュー役が確かめた（2026-12-01。全文は scratchpad の `review-m1-hub-runleak-flake/second-window.md`。scratchpad が消えても、要点は次のとおり）:** hub が転送をやめるのは `UpstreamDone` が閉じた後だけ（`cmd.Wait` が戻ってから。子が終わり、出力の pipe が閉じるまで戻らない）。それより前の新しい接続は、その port を持つ誰にでも張られる。keep-alive の接続は守りにならない。exec の実測（相手は 200µs おきに bind を試し、クライアントは 2ms おきに POST。Linux と macOS）: 子が listener を閉じてすぐ終わる → 4/10 で届く（窓は数 ms）。孫が出力の pipe を持ったまま残る → 10/10（約 500 ms = `WaitDelay`）。子が listener を閉じて生き続ける → 10/10（上限なし。hub は気づけない）。hub 自身が止める → 0/10（`Drain` が先）。届いた要求には注入した `Authorization` が付き、相手の応答はクライアントに返る。docker: hub は `docker run` の CLI の終了で気づく（読んだだけ）。偽の `docker` では、止める経路は 0/10、コンテナが自分で終わる形は 5/10〜8/10（偽物は `docker run` のプロセス自身が port を持つので、本物の窓の長さではない）。docker では host の port は argv に出ない。**書く必要がある事実:** (起動) 子は bind の前でも生きているので、ほかのプロセスが答えれば ready になる。bind に失敗して普通に終わる子でも、ready から終了までの要求は相手に届き、応答も返る。`ready_path` が空なら、どの status でも ready。外の相手が使えるのは主に起動の遅い upstream。port は args に出て、他のユーザーから見える（この Mac の `ps` で実測）。(運転中・終了) upstream が port を手放してから hub が検知するまで届く。「終わった後は転送しない」は不正確で、「検知した後は」。hub 自身が止めるときは窓なし。(docker)「当たらない」と書けるのは起動のときの窓だけで、それも「Docker が host の port を持ち続ける」前提（M4）のもと。運転中・終了の窓は、docker にも同じ構造がありうる。**README §7、D28、設計メモ §5.1 の直しの PR は、ユーザーの返事（調べるか、文書だけか）を待って作る**（受け入れの文言が返事で変わるので、二度直しにしない。新しい Opus のワーカーに、上の事実の一覧を渡す）。案の評価: 「ready の後に待ってもう一度確かめる」は、遅い upstream の場面を閉じないので外す。本命の候補は「listener の持ち主が子の process group かを OS に問い合わせる」（macOS での手段は未確認）。ほかに、ready の条件に子の「listening」の行を足す（opt-in）、exec での注入を opt-in にする（D28 の「採らなかった案」を弱めた形）、upstream を unix socket で待たせる。**ユーザーが決めたこと（2026-12-01）: 「調べる」。** 文書（README §7、§10、設計メモ §5.1）を正しく直したうえで、M2 の設計の前に、port の窓（起動のときと、運転中・終了のときの両方）を閉じる手を調べる。どの手を入れるかは、結果を見てからユーザーに相談する（手は決まっていない。「持ち主を OS に問い合わせる」は、運転中の窓が分かる前の候補で、ready のときだけの確認ではその窓を閉じない）。J8（D28）の受け入れは、手が決まるまではそのまま。進め方: (i) 調査のワーカー（Opus／高。成果物は `docs/investigation/` のメモ。製品のコードは変えない。候補 × 場面の表。`CGO_ENABLED=0` のクロスビルドで macOS で動くことを実際に確かめる）、(ii) 文書の直しのワーカー（D28 の文面は残し、日付つきの判断を足す）、(iii) 調査メモは、ユーザーに手を相談する前に、別の目でレビューする。本物の Docker での確認（M4 の2項目）を前倒しするかは、マイルストーンの範囲の変更なので、ユーザーに聞いた（2026-12-01。返事待ち。返事があるまで、どのワーカーにも本物の Docker のコンテナを動かさせない）。**起動したワーカー（2026-12-01。どちらも Opus／高、結果待ち）:** 調査は `ad6b7b24a699ec9ff`（ブランチ `m1-port-window-investigation`。成果物は `docs/investigation/m1-port-window.md` だけの draft PR。PoC はコミットせず、写しを scratchpad の `m1-port-window-investigation/` に置く）。文書の直しは `ae426568eae6c9882`（ブランチ `m1-port-risk-docs`。README §7 の行、§10 に D52、設計メモ §5.1、§6.3、§11.2。D28 と J8 の文面は変えず、参照と注を足す。PR の本文に、1文ごとの出どころの表）。PR #31 の作者（`a3736d54a795fe8a4`）は、署名が通るようになったので再開させた（コミット、push、本文の更新だけ）。**その後（2026-12-01）:** PR #31 の作者は `d00dd54` を push した（署名つき。`run_test.go` だけ）。同じレビュー役（`ad531bd506924046c`）に `c037592..d00dd54` の2回目の差分の再レビューを頼んだ（macOS の race つきを package 全体で 20 回以上。結果待ち）。**文書の直しは PR #32（draft。先頭 `f164799`、署名つき3コミット。`README.md` と `docs/design/m1-hub.md` だけ）。レビュー役 `a7fa2871d5513b6c0`（Opus／高。1文ずつ一次資料とコードに突き合わせる）を起動した。結果待ち。作者の worktree は `.claude/worktrees/agent-ae426568eae6c9882`。** PR #32 の中身: README §7 の行を、起動のときの窓と運転中・終了のときの窓に分けて書き直し。docker は「Docker が host の port を持ち続けるなら、起動のときは当たらない（M4 で確かめる）」「運転中は同じ形の窓がありうる（未確認）」。docker を勧める文は残し、根拠を差し替えた（残すか外すかは、ユーザーの判断に残してある）。§10 に D52（D28 は参照を足しただけ）。§12 の M4 に Docker の2項目。設計メモ §5.1、§6.3（keep-alive の括弧も同じ誤りだった）、§11.2、J8 と §10.2 には注。作者の範囲の外の気づき: README §12 の M2 の「着手の前に」に調査の項目がない。`docs/manual-test.md` に M4 の Docker の2項目がない。`internal/hub/run.go` のコメント "After the upstream has exited it forwards nothing anyway" が同じ不正確さ（閉じる手の実装のときに直す）。設計メモ §10.2 の D 番号の表に D52 を足すか。**PR #32 のレビューの結果（2026-12-01。PR #32 のコメント）: 「直してから merge」。** 訂正の方向、言い切りの範囲、D28 と J8 の扱いは問題なし。必須1点: docker を勧める理由「host の port が引数に出ないため」は、資料にない理由で守りを広く見せる（相手がほかの手段で port を知りうるかは未確認）。理由は「前提が成り立てば、起動のときの窓がないため」だけにする。推奨: 「ふつうの終了で数 ms」と「外の相手が狙える場面」が、もとの資料の限定を落としている（**原因は、`second-window.md` の §4 の要約が限定を落としていたこと。要約ではなく、もとの節から書かせる**）。`args` の括弧書き。Docker の確認の時期を「M4」と決め打ちしない（「遅くとも M4 で」）。設計メモ §10.1、§10.2 に D52 の行。D52 に「M2 の前に調べる」理由。README §12 の M2 の「着手の前に」に1行。README §7 の行を「exec 方式の port」と「docker 方式の port」の2行に分ける（採る）。レビュー役の意見: docker を勧める文は残すのが妥当（理由は起動のときの窓だけ。M4 で前提が崩れたら見直す）。**作者（`ae426568eae6c9882`）に戻した（結果待ち）。直ったら、同じレビュー役（`a7fa2871d5513b6c0`。worktree は `.claude/worktrees/agent-a7fa2871d5513b6c0`）に差分を見せる。** **PR #31 の2回目の再レビュー（2026-12-01。PR #31 の3つ目のコメント）: 「このまま merge してよい」。必須と推奨はない。** 先頭 `d00dd54`、MERGEABLE／CLEAN、CI は test と lint が成功、5コミットとも署名つき、触ったファイルは `docs/design/m1-hub.md`（§8 の追記）、`internal/hub/main_test.go`、`internal/hub/run_test.go` だけ（製品のコード、CI の設定の変更なし）。レビュー役の実行: macOS の race つき package 全体 `-test.count=20` を2回（前は 18 回中 5 回落ちた。直した後は 40 回中 0 回）、race なし 20 回、Linux 60/60、race つき 10/10、変異3つは前と同じ結果。**PR #31 は merge 済み（`22576d5`、2026-12-01。ユーザーの確認を得た）。** 作者とレビュー役の worktree とブランチは削除済み。`TestRunLeak/ok` の元の1回の原因は未確定のまま（次に落ちたら、新しい記録で分かる）。細部の記録: `TestRunTakenAfterReady` の1回目の試行で書き換えるのは spec の `Port` と `-port` だけで、`${port}` を展開したほかの値は `Run` が選んだ port のまま（いまの config では影響なし）。**署名待ち（2026-12-01 の夜。ユーザーが不在で、1Password の署名が `failed to fill whole buffer`／`agent returned an error` で失敗する。`signing-warmup` は `ok: already approved` を返すのに、コミットは失敗する: このスキルでは前もって見つけられない）。次の3つが、stage したまま未コミット。ユーザーが戻ったら、1件ずつ再開する:** (a) この `progress.md`（main の checkout）。(b) PR #32 の直し（作者 `ae426568eae6c9882` の worktree。`README.md` と `docs/design/m1-hub.md`。メッセージは scratchpad の `m1-port-risk-docs/msg4.txt`。push 済みの先頭は `f164799`。**PR #32 の本文は、先に直しの後の内容に更新されていて、先頭に「未 push」の注がある。** 再開: コミット、push、注を消す。その後、レビュー役 `a7fa2871d5513b6c0` に差分を見せる）。作者の報告では、レビューの全点を反映し、README §7 を「exec 方式の port」「docker 方式の port」の2行に分け、D52 に理由を足した。(c) 調査メモ（作者 `ad6b7b24a699ec9ff` の worktree `.claude/worktrees/agent-ad6b7b24a699ec9ff`、ローカルのブランチ `m1-port-window-investigation`。`docs/investigation/m1-port-window.md` だけ。メッセージと PR の本文は scratchpad の `m1-port-window-investigation/commit-msg.txt`、`pr.md`。メモの写しも同じフォルダ。再開: コミット、push、draft PR）。**調査メモの要点（作者の報告。未レビュー）:** 候補 A0〜A8 を場面 S1〜S4、R1〜R4 に当てた。推奨は **A1b**（listener の持ち主が子の process group かを OS に問い合わせる。ready のときと、新しい接続の前と後）: PoC で、S1〜S4、R1〜R3 のすべてが Linux と macOS で 0/10。Linux は `/proc/net/tcp` の inode と `/proc/<pid>/fd`、macOS は `proc_info(2)` を `syscall.Syscall6` で直接呼ぶ（cgo なし、依存なし。syscall 番号 336 は非公開の ABI、構造体の offset は手書き。arm64 の macOS 27 だけで確認）。規則「upstream は `127.0.0.1` ちょうどに bind」。1回の確認は Linux 0.5〜4 ms、macOS 1〜3 µs。A1a（ready のときだけ）は R を閉じない。A2（子の合図）は、github-mcp-server v2.3.0 が bind の前に「listening」を出すので使えない。A3（fd）、A4（port 0）、A5（unix socket）は upstream の対応が要り、v2.3.0 は非対応。A6〜A8 は PoC なし。docker は全部「未確認（M4）」。ユーザーに決めてほしい点: 採る手（X: A1b、Y: A1a＋A8＋A7、Z: A7＋文書）、macOS の非公開の syscall に頼ってよいか、起動のときの確認の失敗でやり直すか、`127.0.0.1` ちょうどの規則、入れる時期、A7 を併せるか、docker の前倒し。**調査メモのレビュー役 `a7b713d2eb51591f7`（Opus／高）を起動した（結果待ち）。A1b を破れるかを最優先で試す。成果物は scratchpad の `review-m1-port-window-investigation/review.md`（PR がまだないので、コメントは後で）。メモは、レビューの後で、ユーザーに出す。** **調査メモのレビューの結果（2026-12-01 の夜。全文は scratchpad の `review-m1-port-window-investigation/review.md`。PoC は同じフォルダの `poc/`）: 「直してから出す」。A1b を軸にする方向には賛成（条件つき）。** 別のユーザーの相手には破れなかった（Linux は実測。macOS は別ユーザーのアカウントを作れず未確認）。**同じユーザーの相手には2つの形で破れた（実測）:** (a) 同じ session のプロセスが `setpgid` で子の process group に入り、先に bind する（Linux、macOS とも 10/10。別の session からは EPERM）。直し方の案: hub を `setsid` で起動し「hub が session leader」を前提にする（M2 の設計に効く。前景の hub は破られる）。(b) Linux で子が `SO_REUSEPORT` を立てている場合、同じ uid の相手が2つの確認の間に bind して接続を受ける（割り込みで 20 回中 11 回、競争で 2067 件中 40 件）。直し方の案: Linux でも子の `SO_REUSEPORT` を断る。**A1b の「0/10」の中身:** S1〜S4 は全回が ready の確認で断られている（A1a と同じ仕組み）。R1〜R3 は ×50、相手の間隔 20 µs で 0/50（断ったのは全部が前の確認。後の確認は一度も効いていない）。**macOS の手段:** cgo なしで libproc の `proc_pidfdinfo` を呼べた（x/sys と同じ `cgo_import_dynamic` と trampoline。結果は生の trap とバイトごとに一致）。生の trap は、番号が変わると fail-closed にならない。レビュー役の意見は libproc。**ほかの新しい事実:** S2 は ms の単位で結果が入れ替わる（同じバイナリで 0/10 と 49/50。「速い upstream では多くは起動の失敗になる」は崩れやすい: PR #32 の文面にも関わる）。作者の注1の推測（macOS で bind に 100 ms 以上）は測定（中央値 5.5 ms）と合わない。macOS の v4-mapped の相手は `EADDRINUSE`。Linux の「行がちょうど1つ」の規則は、別の uid に DoS を許す（漏れではない）。macOS の一覧のバッファ不足は黙って切れる（fail-closed だが偽の失敗）。起動時の自己試験の案。docker（GitHub のプリセット）には A1b はそのままでは当たらない。候補 A1d（受けた側の socket が group にあるか）を足す。抜き取りの再現、github-mcp-server v2.3.0 の写しの SHA、`proc_info.h` の offset 8つは作者と一致。**メモの作者（`ad6b7b24a699ec9ff`）に戻した（結果待ち。メモを直し、コミットは1回だけ試す。守りの範囲を「別のユーザー／同じユーザー」に分けた表と、「同じユーザーの相手をどこまで守りの対象にするか」を判断点に立てさせる）。直ったら、同じレビュー役（`a7b713d2eb51591f7`）に差分を見せてから、ユーザーに出す。** **メモの作者は直し終えた（2026-12-01 の夜。署名が通らず、stage したまま未コミット。メッセージと PR の本文は scratchpad の `m1-port-window-investigation/commit-msg.txt`、`pr.md` を直してある。2回目の PoC は `poc-round2/`、記録は `notes-round2.md`）。** 作者は、破れた2つの形（J: 同じ session のプロセスが子の group に入る。G: Linux で子が `SO_REUSEPORT`）をレビュー役の PoC で再現した。足した実測: 「試しの bind で子の `SO_REUSEPORT` を見分ける」は、Linux では使える（試しの間も接続は子に着く）が、**macOS では試しの socket が接続を全部奪う**ので、macOS は `soi_options` で見る。**推奨は条件つきの A1b'**（守るのは、別のユーザーと、hub の session の外の同じユーザー。同じ session の同じユーザーは守りの外。条件: hub を session leader にする（M2 で `setsid` を前提にする）、Linux でも子の `SO_REUSEPORT` を断る、macOS は libproc を cgo なしで呼ぶ）。メモ §9 の判断点は9つ: (1) 同じユーザーの相手をどこまで守るか（a: session の外まで＝推奨、b: 同じ session まで、c: 別のユーザーだけ）、(2) 採る手（案 X／X+／Y／Z）、(3) 起動のときの確認の失敗で、止まるだけか、自己試験が通ったときに限り新しい port で起動し直すか、(4) 運転中の確認の失敗で、その要求だけ失敗にするか、hub を止めるか、(5) macOS の手段（libproc を cgo なしで＝推奨、生の trap、cgo、確認しない）、(6) upstream に課す規則（`127.0.0.1` ちょうど、`SO_REUSEPORT` なし、Linux の「行が1つ」の DoS の扱い）、(7) docker との組（A1b' は docker にはそのままでは当たらない。前倒しと組）、(8) 入れる時期（M1 の追加の PR か、M2 の最初か）、(9) A7（exec での注入を opt-in。D28 の変更）を併せるか。**同じレビュー役（`a7b713d2eb51591f7`）に差分のレビューを頼んだ（結果待ち。成果物は `review-2.md`）。通ったら、判断点を絞ってユーザーに相談する（9つを一度に出さない。先に決まるものと、その答えで決まるものを分ける）。** **メモの差分のレビュー（2026-12-01 の夜。`review-2.md`）: 「直してから出す（小さな直し）」。** 必須3つ: (1) メモの「README は、raw の token を渡すことまでは受け入れていない」は誤り（README §7 の行と D28 は、raw の token が別のユーザーにも渡りうる危険を受け入れている。判断点 1 は「D28 の線をどこまで引き上げるか」）。**オーケストレーターは、この誤った文をそのままユーザーへの報告に写した（自分で README の行を読んでいたのに、突き合わせなかった）。次の報告で訂正した。教訓: ワーカーの報告の中の「README は〜と書いている」は、ユーザーに伝える前に、README の文面に当たる。** (2) §8 に前の版の言い切りが残っている（「A1b で両方の窓を閉じた」。A1b' は未組立なので【推測】）。(3) G の直し（ready のときの試しの bind）は、子が ready の後に `SO_REUSEPORT` を立てる形（G'）を閉じない（Linux: 同じ uid の相手が 40 件中 18〜30 件を受けた。macOS: `soi_options` を再確認で見れば捕まえられる）。推奨: macOS の試しの bind の評価を弱める（接続は相手に渡らず、期限切れで失敗するだけ）、J のマスは「hub の子孫だけが残る」、判断点 3、4、6、8、9 に推奨と理由、依存と未確認のことを判断点の中に。A1b' の条件のもとで、別のユーザーが使える破れ方は見つからなかった（Linux は実測。macOS の別ユーザーは未確認）。残るのは同じユーザーの側（J: 起動の窓だけ、hub の子孫だけ。G'。ptrace など）。**作者は2回目の直しを終えた（署名が通らず、stage したまま未コミット。scratchpad の写し、`commit-msg.txt`、`pr.md` も更新済み）。必須の3点と推奨の全点を反映した、と報告。オーケストレーターが grep で、消すべき文（「受け入れていない」「両方の窓を閉じた」「両方の OS で断られる」）が残っていないことを確かめた。レビュー役（`a7b713d2eb51591f7`）に、読むだけの短い確認を頼んだ（結果待ち。`review-3.md`）。通ったら、advisor に諮ってから、判断点を絞ってユーザーに出す。** **3回目の確認（`review-3.md`）: 必須3点と推奨の点は意図どおり。数行の追記が残り、作者に戻した（結果待ち）:** 判断点 1 の (b) と §8（session leader でも hub の子孫は J ができる。子孫まで閉じるのは A3／A5 だけ）、判断点 4 の費用（止まるたびに 1Password の承認がもう一度出る。行の数え方を絞らないと、別のユーザーが hub を止められる）、判断点 6（1 が (c) なら Linux の試しの bind は要らない）、判断点 8（M2 までの間、exec の窓は D28 のまま）、判断点 9（M2 までのつなぎとして A7 を入れるか）。レビュー役は、判断点 1、2、5、7 に異論なし、3、6、8 に賛成、4 は費用を書けば賛成。**追記は届いた（5点。署名が通らず、stage したまま未コミット）。オーケストレーターがメモの §1、§7〜§9 を文面で読んだ。メモは最終版（未コミット）。** **ユーザーへの出し方（advisor に諮って決めた。2026-12-01 の夜）:** 9つの判断点をそのままは出さない。いま聞くのは2つだけ: (A) 本物の Docker での確認の前倒し（メモの判断点 7。答えで判断点 2 と 8 が変わる。前倒しで分かること: M4 の2項目に加えて、この Mac で公開した host の port をどのプロセスが持つか＝「A1b' は docker にそのままでは当たらない」という【推測】の決着）、(B) PR #31 の merge。判断点 1（D28 の線をどこまで引き上げるか）は、予告だけして、Docker の結果の後で聞く。判断点 3、4、5、6、9 は、メモの推奨を出発点として M2 の設計メモで扱う（ユーザーに伝えた）。**伝えるときに落とさない限定:** 「別のユーザーには破れなかった」は、Linux の1つの組（子が root、相手がふつうのユーザー）だけの実測で、macOS の別ユーザーは未確認。A1b' は組んでおらず、「閉じる」はすべて見込み（実測したのは PoC の A1b で、同じ session と `SO_REUSEPORT` の形で破れる）。同じユーザーのプロセスは、どの選択肢でも、ほかの手（hub のメモリを読むなど。メモ §5.1 の「残るもの」に【推測】として記載）を持ちうる。(a) は「hub を `setsid` で起動する」を M2 の前提にする（前景の hub は守りの外）。**ユーザーが決めたこと（2026-12-01 の夜）: 本物の Docker での確認は「M4 のまま」（前倒ししない）。** したがって、採る手と時期（メモの判断点 1、2、8）は、exec 方式のためだけの判断として決める。docker の欄は M4 まで未確認のまま。PR #31 の merge には、まだ返事がない（箱に出した問いは Docker だけだった。merge していない）。**ユーザーが戻ったら:** (1) `signing-warmup` は当てにならないので、`progress.md` のコミットを1回試すのを本当の確認にする。失敗したら伝えて止まる。(2) 通ったら、メモの作者（`ad6b7b24a699ec9ff`）、PR #32 の作者（`ae426568eae6c9882`）を1人ずつ再開する。(3) PR #32 の「外の相手が狙えるのは、主に起動の遅い upstream」は、後から出た実測（速い upstream でも、同じバイナリで 0/10 と 49/50）に合わせて、作者に別のコミットで直させ（出どころは `review-m1-port-window-investigation/review.md`）、PR #32 のレビュー役に、両方の差分をまとめて1回見せる。(4) merge の順番は、調査メモの PR を先か同時に（PR #32 がメモの path を指すため）。 メモ §9 の最終の判断点と作者の推奨: (1) D28 の線をどこまで引き上げるか: (a) 別のユーザー＋hub の session の外の同じユーザー＝推奨、(b) 同じ session まで、(c) 別のユーザーだけ、(d) 引き上げない。(2) 採る手: 推奨は案 X（A1b'）。1 と 7 で変わる。(3) 起動のときの確認の失敗: 推奨は、自己試験は入れ、最初は止まるだけ。(4) 運転中の確認の失敗: 推奨は hub を止める（終了コード 3）。(5) macOS の手段: 推奨は libproc を cgo なしで。(6) upstream に課す規則: 推奨は `127.0.0.1` ちょうど、`SO_REUSEPORT` は両方の OS で断る、Linux の行は IPv4 に届くものに絞る。(7) docker との組: 推奨は、M4 の docker の確認を前倒ししてから 2 と 8 を決める。(8) 入れる時期: 推奨は、M2 の設計メモで前提（`setsid`、起動の失敗の扱い）を決め、実装は M2 の最初の PR。(9) A7（opt-in）: 推奨は、案 X なら入れない。 レビュー役 `a7b713d2eb51591f7` の worktree は片付いている（自分で作った分も消した、と申告。`git worktree list` で残りがないことを確かめた）。PR #32 への影響: 「外の相手が狙えるのは、主に起動の遅い upstream」の文は、S2 の新しい実測（速い upstream でも 49/50 になりうる）と合わせて見直す（PR #32 の差分のレビューのときに、レビュー役に伝える）。調査の作者の決まりからの逸脱（本人の申告。ユーザーに伝える）: 複合コマンド、heredoc、リダイレクトでのファイル作成、コンテナの中の `sh -c`（別の uid のプロセスを起動。ホストのアカウントは作っていない）、署名を2回試した、`gh api` で公開のリポジトリ（`github/github-mcp-server`、`apple-oss-distributions/xnu`）を読んだ（依頼文の「外向きの通信を使わない」と「公式の文書で確かめる」が食い違っていた。依頼文の側の不備）。後で決めること: 調査メモの PR と PR #32 の merge の順番（PR #32 は、まだ main にない `docs/investigation/m1-port-window.md` を path で指している）。`docs/manual-test.md` に M4 の Docker の2項目を足す（M4 の前に。後の PR）。`run.go` のコメントは、その場所では正しいので急がない。調査メモ（`ad6b7b24a699ec9ff`）は結果待ち。届いたら、別の目でレビューさせてから、ユーザーに出す。**運用の報告:** レビュー役が、拒否された heredoc／python のコマンドと同じ内容を Edit ツールで書き込んだ、実験用の git worktree を scratchpad に作って消した、と申告した（ユーザーに事実として伝えた）。レビュー役の worktree は `.claude/worktrees/agent-ad531bd506924046c`（PR #31 の merge まで残す）。以下は、起動のときの依頼の記録:(1) 上の `TestRunLeak/ok` の調査（推測を確かめる。テストの直しで済むか、`Run` の挙動の話かを分ける。後者ならユーザーに相談）。(2) 入口で断る応答（404、415 など）に `Connection: close` を付けるか（PR #30 の外の気づき。製品の挙動の変更なので、比較と検証の後に判断する）。(3) 設計メモ §8 に、`PutIdleConn` で idle への戻りを確かめるテストの技法を書く。**どれも M2 の設計を止めない。** まとめて1本の小さな PR にするか、M2 の最初の PR に含める |
      | 不安定なテスト2件 | `m1-hub-test-flakes` | - | **PR #29、merge 済み**（`5cd9031`、2026-12-01。ユーザーの確認を得た）。テストだけ: `TestUpstreamDoneIdle`（`PutIdleConn` で、接続が idle に戻ったことを直接確かめる）、`TestRunPath`（試行ごとに `logBase` を取り直す）。PR #30 と重なっていた `type roundTripFunc` の宣言は、PR #30 の側で消した（済み） |

      共通の依頼文は scratchpad の `orchestrator/m1-wave2-common.md`（第1波のものから、優先の順、コミットの区切り、race のかけ方、socket の文言、upstream のバイト列の決まりを直した）。「upstream が余分なバイト列を書く」テストは、G ではなく I が持つ（G の `TestMain` の見張りに掛かるため）。
    - **設計メモの未決3点を、オーケストレーターが決めた（2026-11-30。ユーザーへの報告に入れる。異論があれば戻せる）:** (1) `image`、`command`、`args` の NUL は config の検証で断る。(2) `path` と `ready_path` の `%` は config の検証で断る（転送と ready の確認で `%` の読み方が違うため。v1 では書けないことにする）。(3) `config.Template` に `Formatter` や `LogValuer` は足さない（ユーザーの決定 4 と同じ線。漏れが見つかったら見直す）。実装は `m1-config-followup`。
    - **F、G、メモのレビューで、オーケストレーターが決めたこと（2026-11-30。ユーザーへの報告に入れる。異論があれば戻せる）:**
      1. **後始末の時間の上限:** exec は `StopGrace` + 10 秒（main のまま）。docker は全体の期限 `StopGrace` + 30 秒を置き、当たったら `ErrLeftBehind`（終了コード 4）。
      2. **exec の子に渡す `PATH`:** 最終の環境（基本の変数に `[inject.env]` を重ねた後）の `PATH` に、出どころを問わず `CleanPath` をかける（U1 の抜け道を塞ぐ）。`[inject.env]` から来た分の warn は、数だけを出す。`command` の解決は hub の PATH のまま。
      3. **`Detail` に `op://` の参照が出うることは受け入れる**（参照は secret ではない）。
      4. **I の既定のログのレベルは Info**（G が upstream の出力を Info で出すため。warn だと、起動の失敗の原因が見えない）。
      5. **ready の確認の URL は `url.URL{Scheme, Host, Path}` で組み立てる**（PR #18 に入れる）。`%` を config で断る決定は残す。
      6. **「config の値を出さない」の範囲:** 出さないのは、`[inject.headers]` と `[inject.env]` の値、`args`、解決した secret、`env:` の参照の名前、upstream のバイト列。出してよいのは、`image`、`command`、`path`、`ready_path`、port、timeout、コンテナ名、キーの名前、`op://` の参照。
      7. **I の標準の `log` の差し替えは、`cli.Run` から届く所に置く**（`main.go` ではない）。「upstream が余分なバイト列を書く」テストの upstream の役は、`internal/cli` のテスト用バイナリを起動し直して作る。
      8. PR #17 の細部: `Serve` の失敗と upstream の終了が同時のときの Phase は、G が決めて PR の本文に書く。`internal/hub/doc.go` は H で直す。
    - **後で決めること（PR #15 のレビューから。M2）:** upstream が idle の接続を閉じる瞬間に POST が重なると、client は 502 を受ける（`net/http` は POST を再送しない）。M2 の relay に再試行を持たせるか、hub の `idleConnTimeout`（いまは 90 s）を upstream の idle timeout より短くするかを、M2 の設計で決める。`errServerClosedIdle`（非公開の sentinel）が `bad_response` に落ちうる件は、手元で作れなかったので後回し。
    - **ユーザーに伝えること・聞くこと（次の報告で）:** race の作者によると、darwin の race は cgo を要さず、クロスビルドは通る（Mac での実行は未確認）。`scripts/test-darwin.sh` に race を足すかは別に決める（推奨は、PR #14 のレビューの意見を見てから）。PR #15 のコミットメッセージの1つに、macOS の発生率の数字の誤りがある（PR の本文は正しい。直すには force-push が要るので、直さない）。
    - **race のもとで遅い理由（PR #14 のレビューで判明）:** race つきのバイナリは、終了コード 0 で終わるたびに 1 秒眠る（`atexit_sleep_ms`）。テストは自分自身を子として起動し直すので、子ごとに積み上がる。子には最小限の環境しか渡さないので、親の `GORACE` は届かない。**対処（オーケストレーターの判断）: 第2波の PR が入った後に、小さな PR で、テストが起動する子に `GORACE=atexit_sleep_ms=0` を渡す**（偽の `docker` の shim、`upstream` と `hub` の harness、`mcp-host-probe`。子の環境を厳密に比べるテストには足さない）。先に入れると、レビュー中の PR と同じテストのファイルで衝突する。それまでの注意: race の step では、子が 0 で終わるたびに約 1 s 遅れる。F の「`ReadyTimeout` より十分早く戻る」テストと、偽の `docker stop -t 1` は余裕が小さい（`StopGrace` は 2 s 以上が安全）。M2 への注意: 子プロセスの中で起きた race では、親のテストが落ちないことがある（未確認）。
    - 2026-11-30: ユーザーの確認を得て、#15、#19、#14、#16 をこの順で merge した。worktree とブランチ（作者4、レビュー役4）は削除済み。共通の依頼文2つ（`m1-wave2-common.md`、`m1-review-common.md`）は、race、不安定なテスト、config の値の範囲について直した。
    - 2026-11-30: ユーザーの確認を得て、#17、#18、#20 をこの順で merge した。worktree とブランチ（作者3、レビュー役3）は削除済み。
    - **PR #23 のレビューで決めたこと・ユーザーに聞くこと（2026-11-30）:**
      - 決めた: signal を `internal/cli` の hub の入口で捕まえる（メモ §7 の「`main.go` で」との差。テストから確かめられるようにするため。メモは後で直す）。2回目以降の signal は無視して後始末を続ける（M1 ではこのまま。強制終了の口は M3 で検討）。Phase の分からないエラーは終了コード 4 で、表示は固定の文言と型の名前。
      - 2026-11-30: ユーザーは「2本とも merge」と答えた（#23 は SIGHUP のコミットを含む。選択肢は「SIGHUP を外す」だった）。**SIGHUP は承認済み。終了コード 2 の扱いも、同じ日に「それでよい」と承認された**（番号は変えない。README に「1 以外の 0 でない終了では、upstream や socket が残っていることがある」と書く）。
      - **ユーザーに聞いたこと:** (1) **SIGHUP も停止の signal に足す**（推奨。前景の hub の端末を閉じると、129 で死に、upstream と socket が残る。README §8 と D22 の「SIGINT と SIGTERM」を広げる。PR #23 に単独のコミットで入れさせている。断られたら revert）。(2) **終了コード 2 が、Go の runtime による終了（panic、fatal error、SIGQUIT）とぶつかる**（推奨: 番号は変えず、README §8 に「1 以外の 0 でない終了では、upstream や socket が残っていることがある」と書く。番号を変えるなら D30 の変更）。
      - README §8 に足すこと（後片付けの PR で）: 2回目以降の signal は無視する。分類できないエラーも 4。SIGHUP（決まったら）。終了コード 2 の注意。M2 への申し送り: hub の stderr は pipe ではなくファイルに向ける。relay と `stop` は、1 以外の 0 でない終了では残りを探す。
    - **ユーザーが決めたこと（2026-11-30）:** macOS のテスト（`scripts/test-darwin.sh`）に、指定したときだけ race detector を走らせる `--race` を足す（ふだんは 43 秒のまま。付けたときだけ約 62 秒。プロセスを扱う変更の PR と、マイルストーンの区切りで使う。CI は変えない）。**#25 と #24 が main に入ってから、小さな PR で入れる**（スクリプト、README §14.2 と設計メモ §8 の「未決」の記述。CLAUDE.md の「ビルドとテスト」の race の行も直す必要がある: ユーザーの承認が要る。レイアウトの行の `raceexit` と一緒に文案を見せる）。
    - **M1 で見つかり、M2 の設計で扱うこと:** `net/http` の Transport の `log.Fatalf`（内部の矛盾のときだけ。hub が後始末なしで終了コード 1 で終わる。hub の依存で `os.Exit(1)` に届くのはこの1つ）。切り離した hub の終了コードは、起動した relay が生きている間しか受け取れない（`stop` と掃除は、終了コードに頼らずに残りを探す）。stderr が読まれないまま詰まると、hub の停止が進まない（hub の stderr はファイルに向ける）。upstream が idle の接続を閉じる瞬間の POST は 502。
    - **運用の注意（2026-12-01）:** レビュー役の1人が、複合コマンドを拒否する hook に当たり、同じ内容をスクリプトのファイルに書いて実行した（中身は、スクリプトの失敗時の出力を比べるだけ。本人が申告）。「拒否されたら、別の手段で通さずに報告する」に照らすと回避に当たりうるので、ユーザーに報告した。**以後の依頼文には「分けられないものを、スクリプトのファイルに書いて実行しない。できないことは、できなかったと報告する」と書く。**
    - **M1 の後片付け（第3波の後に、小さな PR で）:** (1) テストが起動する子に `GORACE=atexit_sleep_ms=0` を渡す（D42。H と I のテストのファイルと重なるので、第3波の後）。(2) 設計メモの古い記述を直す（「PR #18 で実装中」、PR #19 が入る前の NUL と `%` の記述、D36 の理由、PR #17 の名前。一覧は PR #16 と #20 の再レビューのコメント）。(3) macOS で race を走らせるか（未決。darwin の race は cgo を要さず、クロスビルドは通る。Mac での実行は未確認）。
    - **CLAUDE.md の変更（5か所）は、ユーザーの承認を得て 2026-11-30 に merge した**（PR #22、`9d52daf`）。中継の原則と D21、hub が自分で書くものに出さないもの（token を書きうる config の値、`env:` の名前、upstream のバイト列、`slog.SetDefault`）、socket の 0700 のフォルダ、`docker` を実行する前の確認、race detector。経緯: 最初の文案はユーザーから「再考の機会」として差し戻され、merge 済みの README と PR #20 の本文の元の案を読み直して作り直した（最初の案は、元の案を読まずに書いていた）。**教訓: 「レビュー済み」と言えるのは、レビュー役が実際に見た文面だけ。**
    - **第3波の順番:** I を先に merge し、H を最後に merge する（README の Status と §12 は H が直す）。H と I の依頼文に入れる申し送りは、PR #17、#18 の本文とレビューのコメント、設計メモ §9.3。レビュー役の共通の依頼文（`orchestrator/m1-review-common.md`）は、2026-11-30 に直した（socket の文言、race のかけ方、Opus の署名、優先の順）。race の PR が入ったら、race の項をもう一度直す。
- 開発はすべて、ユーザーの Mac 上のローカルの Claude Code セッションで行う。Go と golangci-lint は Docker の `dev` コンテナの中にだけある（README §10 の D12、D15）。

## 2. 次の手順

**2026-12-01 の夜の時点（ここが最新。§1 の表の「M1 の残り」の行は経過の記録で長い。迷ったら、ここを正とする）:**

- **いちばん新しい状態（2026-12-01 の深夜）: PR #32 を merge した（`8ce9b97`。ユーザーの確認を得た。docker 方式を勧める文は、理由を絞って残した形）。開いている PR、動いているワーカー、残っている worktree とブランチはない（`main` だけ）。** README §10 は D53 まで（D52: 残る危険の記述の訂正。D53: exec の port の窓を listener の持ち主の確認で閉じる、M2 の最初の PR。docker の窓への手は決めていない）。文書だけの変更なので、merge 後の手元の `check` と macOS のテストは流していない（main の CI に任せた。結果は下の行に書く）。main の CI: merge commit `8ce9b97` の run は、待ちの間に次の push（`progress.md`）が来て取り消された（§4 の「待ちの実行は1件しか保持されない」が実際に起きた。失敗ではない）。PR #32 の中身を含む `c32f022` の run は成功した。**教訓: merge の直後は、main の CI が走り始めるまで `progress.md` を push しない。** **次にやること:** (1) M1 の残りの小さいもの（下の項）。**`TestDockerReadyStatus` の調査は、2026-12-01 の深夜にワーカー `a3a2da4fe007b404e`（Opus／高。ブランチ `m1-upstream-ready-status-flake`）を起動した。** **調査の結果（2026-12-02 の未明）: 製品の挙動の問題（`internal/upstream/upstream.go` の2つの不具合）。** (1) `waitReadyWith` は、全体の期限の残りが短くても試みを始め、その試みが期限で切れると、それまでに分かっていたエラー（例: status 401）を上書きする。起きる確率は「試みの時間 ÷（100ms + 試みの時間）」ほどで、`ReadyTimeout` を延ばしても下がらない（実測: server の遅延 30ms で 200 回中 27〜52 回、遅延 0ms＋負荷で 1〜7 回）。(2) dial の期限切れが `*poll.DeadlineExceededError` で返ると、`errors.Is(err, context.DeadlineExceeded)` に当たらず、「got no valid HTTP response」と誤って名付ける（実測: 短い期限の dial 2000 回中、Linux 38〜49 回、macOS 61〜81 回）。CI の失敗は (2) の文言と一致（最後の試みが dial の途中で切れた、は推測）。手元でも、負荷のもとで 60 回中1回、CI と同じ文言で再現した。利用者への見え方: 認証の誤りなどで upstream が 401 を返し続けても、数 % の確率で原因が見えなくなる。同じ形のテスト: `exec_test.go` の `TestReadyStatus/only_200_is_ready`（確率が低くて落ちていないだけ）。**オーケストレーターの判断: 案 A（期限の後に切れた試みは、完了した試みのエラーを上書きしない）と案 D（`os.ErrDeadlineExceeded` を「timed out」に分類）を、同じワーカーに draft PR として実装させる（依頼済み。結果待ち）。理由: 起動の失敗の原因が見えることは fail-loud の一部。既存のテストも status の名指しを期待している。B（status を併記）は文言の変更が大きく、C（残りが少ないと試みない）は確率を下げるだけ。README §10 に足すほどの変更ではない見立て（設計メモの ready の節を直す）。届いたら、別の目のレビュー役に、実測と案の比較を確かめ直させてから、ユーザーに merge の確認を求める（製品のコードとエラーの文言が変わることを明示する）。**(2) M2 の設計メモ（ユーザーによる MCP host の確認が済んでから）。
- **main（その前の経過）:** PR #33 まで merge 済み（`4908687`。調査メモ。下の「開いていた PR」の項）。その前は PR #31（`22576d5`。不安定なテスト `TestRunLeak/ok` の直し。ユーザーの確認を得た）。以下は PR #31 の merge の後の確認:merge 後の main で、`scripts/dev.sh check`、`scripts/test-darwin.sh`（11 パッケージ）、`--race ./internal/hub ./internal/cli` が通った。stub の `op` は呼ばれていない。main の CI も `22576d5` で成功した。PR #31 の worktree とブランチは片付けた。`TestRunLeak/ok` の元の1回の原因は未確定のまま（次に落ちれば、新しい記録で分かる）。
- **ユーザーの決定（2026-12-01）:** (1) port の窓は「調べる」。(2) 本物の Docker での確認は「M4 のまま」（前倒ししない）。(3) **exec 方式の port の窓は「M2 で入れる」**: D28 の線を「別のユーザー」と「hub の session の外の同じユーザー」まで引き上げる。listener の持ち主を OS に問い合わせる確認（調査メモの案 X、A1b'）を、M2 の最初の PR で実装する。hub を session leader として起動することが M2 の前提になる。直した形は未組立で、「閉じる」は見込み。docker 方式は M4 まで未確認。選ばなかった選択肢: 「M4 の後で決める」「引き上げない」。
- **開いていた PR（どちらも merge 済み。経過の記録）:**
  - **PR #33（調査メモ `docs/investigation/m1-port-window.md`）は merge 済み**（`4908687`、2026-12-01。ユーザーの確認を得た）。文書1ファイルだけなので、merge 後の手元の `check` と macOS のテストは流していない（main の CI に任せた）。レビュー3回の全文は、merge の後に、オーケストレーターが PR #33 のコメントとして残した（scratchpad が消えても読める）。作者の worktree とブランチは削除済み。メモの本文は、ユーザーの決定（Docker は M4 のまま、M2 で入れる）の前の状態のまま（調査の時点の記録）。決定は README の D53（PR #32）に書く。
  - **PR #32（draft。先頭 `54ed521`。タイトルは "[M1] Correct the exec port risk and record the decision to close it in M2"）。作者は段 1〜3 を push した（`bf5bd3e`、`0793fb2`、`54ed521`。署名つき）。レビュー役 `a7fa2871d5513b6c0` に `f164799..54ed521` の差分の再レビューを頼んだ（結果待ち。D53 がユーザーの決定の文面を広げても狭めてもいないかを、1文ずつ突き合わせさせている）。** **差分の再レビュー（2026-12-01。PR #32 の2つ目のコメント）: 「直してから merge」。** 段 1、段 2 は意図どおり。段 3（D53）に必須1点: 「docker 方式については、M4 で本物の Docker を確かめてから決める」は、ユーザーの決定にない（選択肢の文面は「docker 方式には効かない見込みで、M4 まで未確認のまま」）。**これは、オーケストレーターの依頼文が決定を広げて書いた誤り。教訓: ユーザーの決定を README に書かせる依頼文には、選択肢の文面だけを貼り、自分の言い換えを足さない。** 推奨: 理由の欄の「同じユーザーは hub の socket に届く」を消す、「upstream に求めるのは `127.0.0.1` への bind だけ」は PoC の話と分かるように、M2 で決める細部に「前景の hub の扱い」を足す、README §7 の行の末尾に守る相手と「見込み」、「推奨を出発点にする」を README から外す（進め方の話）、「速い upstream でも届くことがある」は頻度を小さく見せる、docker を勧める文の見直しの条件に「D53 の確認が入ったとき」。レビュー役の意見: docker を勧める文は残すのが妥当。README §12 の M2 の変更は決定の範囲に収まる（`setsid` は README §6.2 がすでに M2 の流れとして書いている）。**作者は直して push した（`6d241f6`。署名つき。CI は lint と test が成功。前に落ちたテストは今回は通った）。同じレビュー役の短い確認（PR #32 の3つ目のコメント）は「このまま merge してよい」。D53 は、ユーザーが選んだ選択肢の文面を、広げても狭めてもいない。「採らなかった案」の「exec と docker をまとめて」は、オーケストレーターが出した選択肢の文面（「M4 で本物の Docker を確かめてから、exec と docker をまとめて手を決めます」）と合っていることを、オーケストレーターが確かめた。merge 前の確認: 先頭 `6d241f6`、MERGEABLE／CLEAN、CI は test と lint が成功、7コミットとも署名つき、触ったファイルは `README.md` と `docs/design/m1-hub.md` だけ。ユーザーに merge の確認を求めている（docker 方式を勧める文は、残した形。レビュー役の意見は「残す」）。merge の後: 作者とレビュー役の worktree（`agent-ae426568eae6c9882`、`agent-a7fa2871d5513b6c0`）とブランチを消す。** PR #33 を入れた後の main の CI は成功した（`4908687`）。 **新しい不安定なテストの候補: PR #32（文書だけ）の CI の `test` が、`internal/upstream` の `TestDockerReadyStatus/only_200_is_ready` で落ちた（run 46663876946。最後の試みが期限で切れ、エラーの文言が status を名指ししなかった）。未調査。M1 の残りの小さいものに足す。** 段の中身（作者 `ae426568eae6c9882`、worktree `.claude/worktrees/agent-ae426568eae6c9882`）: 段 1（レビューの指摘の反映。止まっていたコミットと push）、段 2（「速い upstream なら起動の失敗になる」の文を新しい実測に合わせる。「前倒しするかは未定」を「M4 で確かめる」に戻す）、段 3（ユーザーの決定 (3) を README §10 に D53 として記録。§7 の行の末尾、§12 の M2、設計メモにも反映）。**届いたら、レビュー役 `a7fa2871d5513b6c0`（worktree `.claude/worktrees/agent-a7fa2871d5513b6c0`）に、`f164799` からの差分をまとめて見せる。通ったら、ユーザーに merge の確認を求める（docker 方式を勧める文を残すかも、そのときに聞く）。**
- **M2 の設計に入る条件:** (i) PR #32 と #33 の merge（済み）。(ii) ユーザーによる MCP host の確認（`docs/host-protocol-probe.md`。2026-11-30 に依頼。まだ）。**M2 の設計メモに入れること（port の窓）:** relay が hub を session leader（`setsid`）として起動する前提。listener の持ち主の確認の細部は、調査メモ §9 の判断点 3〜6、9 の推奨を出発点にする（起動のときの確認の失敗は、自己試験を入れて止まるだけ。運転中の失敗は hub を止める（費用: 1Password の承認がもう一度出る）。macOS は libproc を cgo なしで。upstream は `127.0.0.1` ちょうど、`SO_REUSEPORT` なし、Linux の行は IPv4 に届くものに絞る。A7 は入れない）。方針に関わるものは、設計メモのレビューのときにユーザーに聞く。組んだ後に、調査メモの場面 J、G、G' を含めて当て直す。macOS の別のユーザー、amd64 は未確認。
- **M1 の残りの小さいもの:** 不安定なテストの候補 `TestDockerReadyStatus/only_200_is_ready`（`internal/upstream`。PR #32 の CI の run 46663876946 で1回落ちた。最後の試みが期限で切れ、エラーの文言が status を名指ししなかった。次の push の run では通った。未調査）。入口で断る応答（404、415）に `Connection: close` を付けるか（製品の挙動の変更。比較と検証の後に判断）。`docs/manual-test.md` に M4 の Docker の2項目を足す（M4 の前に）。
- **運用で分かったこと（2026-12-01）:** `signing-warmup` が「承認済み」を返しても、ユーザーが不在だとコミットの署名は失敗する（事前確認にならない。コミットを1回試すのが確認）。ワーカーの報告の中の「README は〜と書いている」は、ユーザーに伝える前に README の文面に当たる（1回、誤った文をそのまま写した）。要約からではなく、もとの節から書かせる（PR #32 で、要約が限定を落としていた）。プロセスを扱うテストを足した PR は、作者にも macOS の race つきを繰り返させる。レビュー役への依頼文には「複合コマンドを最初から使わない。ファイルは Write／Edit」と書く（ユーザーは、拒否の後に Edit で書いた件について、まだ判断を示していない）。

以下は、その前の記述: 次は、(a) M1 の残りの小さいもの（§1 の表の「M1 の残り」の行。`TestRunLeak/ok` の調査から）、(b) **ユーザーによる MCP host の確認**（`docs/host-protocol-probe.md`。2026-11-30 に依頼した。最小限の回が済めば、M2 の設計に入れる）、(c) M2 の設計メモ（M1 と同じ進め方: 設計メモ → レビュー → ユーザーの判断 → 実装の波。ワーカーは Opus／高）。M2 で決めることは §4 と、README §12 の M2 の「着手の前に」、設計メモ `docs/design/m1-hub.md` の M2 への申し送り。下の 1〜3 は、M1 を始める前の記述。

1. **各 MCP host が stdio で使うプロトコルバージョンの確認（D14）。** Claude Code、Codex、Cursor（IDE と cursor-agent）が `initialize` と `server/discover` のどちらを送るか、どのバージョンを名乗るかを確かめる。M2 の設計に効く。M1 と並行できる（触るファイルが重ならない）。host の設定を変える操作が要る場合は、ユーザーの確認を取る。
2. **M1（hub 単体）。** 範囲と完了条件は README §12。依頼文に入れる資料の場所は §3。M1 で決めること（§4）は、ワーカーに案を出させ、方針に関わるものはユーザーに確認する。
3. M1 の PR は、作者とは別のワーカーにレビューさせてから、ユーザーに merge の確認を求める。

## 3. 決まっていることと、その場所

| 内容 | 場所 |
|---|---|
| 設計判断 D1〜D20 | README §10 |
| 開発環境とコマンド（`scripts/dev.sh check` など）、テストの書き方の制約、確認が要る操作 | CLAUDE.md |
| github-mcp-server v2.3.0 の HTTP モードの挙動（訂正の注記つき） | `docs/investigation/m0-github-mcp-server.md`、README §11-1 |
| テスト用の代役（op のモック、偽 upstream）の使い方と設計判断、本物の image と突き合わせる方法 | `docs/test-doubles.md` |
| M4 で本物の `op` と照合する項目 | `docs/manual-test.md` |
| M1 の依頼文に入れる注意（`Accept` と `Host` の付け方、ダミー token、`TestMain` の hook、`op` のメッセージの文字列で分岐しない、など） | PR #4 の最初のレビューのコメントの末尾、`docs/test-doubles.md` |
| レビューの詳細 | PR #3、PR #4 のコメント |

2026-11-27 に決まった設計判断の番号（README §10）:

- D12: 開発はローカルで行い、M4a と M4b を1つの M4 にまとめる
- D13: github-mcp-server は v2.3.0 の digest 指定の Docker image だけを使う（バイナリは入れない）
- D14: MCP プロトコル 2026-07-28 は、当面は未対応として扱い、host が実際に使うバージョンを確かめてから決める
- D15: Docker 開発環境（`golang:1.26.11`、golangci-lint v2.15.0、project 名の固定）
- D16: macOS 固有の挙動は、コンテナでクロスビルドしたテスト用バイナリを Mac で実行して確かめる
- D17: worktree には、gitignore 対象の local 設定を `scripts/worktree-setup.sh` で配る
- D18: 通常の `scripts/dev-doctor.sh` は本物の `op` を呼ばない。`--e2e` のときだけ呼び、実行にはユーザーの確認が要る
- D19: PAT は 1Password だけに置き、E2E は本物の `op` で読む。raw の値を環境変数やファイルに置かない
- D20: relay と hub が補う PATH のフォルダは末尾に足す

## 4. 未決事項

**M1 で決める**

- hub が secret を解決する方法（`op read` を reference ごとに呼ぶか、`op inject` で一括か）。op のモックは `op read` と `op --version` だけに対応している。決まったら必要な分を足す。
- config（TOML）のスキーマの確定（`[upstream]` の `exec` / `docker`、`[inject.headers]`、`[secrets]`）。
- `kind = "docker"` は、コンテナの中では偽の `docker` コマンドで引数と手順を検証し、実物はホストの E2E だけで検証する（合意済み）。偽の `docker` コマンドは M1 で作る。

**M2 で決める**

- server 名とサブコマンド名（`ps`、`stop`、`logs`、`doctor`、`init`、`hub`、`version`、`help`）の衝突。予約名として config の検証で弾くか、CLI の形を変えるか。
- `.golangci.yml` の `fmt.Fprint*` の errcheck 免除の見直し（relay が stdout に JSON-RPC を書くようになると、書き込みエラーを見逃す）。
- CI に macOS のランナーを足すか（課金が増えるのでユーザーの確認が要る。倍率はそのときに確かめる）。
- socket パスの長さと配置（README §6.1）。
- D14 の確認結果を受けて、2026-07-28 のヘッダを作るかどうか（ユーザーの判断）。

**M3 で決める**

- PATH の補完の実装の形（自身の環境を書き換えるか、子プロセスに渡す環境だけを組み立てるか。relay と hub のどちらが補うか）。補うフォルダはテストで差し替えられる形にする（D20）。

**M4 で確かめる、決める**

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

- **新しく起動するサブエージェントは、Opus／エフォート高**（Agent ツールの `model: "opus"`、`effort: "high"`）。最初の1本の通知で、実際のモデル名を確かめる。取りまとめのセッションは Fable／エフォート高、アドバイザーは Fable のままで、回数も絞らない。同時に動かす数は絞らない。
- **すでに動いている（止まっている）サブエージェントは、置き換えずにそのまま再開する**（再開にはモデルの指定がなく、元のモデルで続く見込み）。レビューの指摘の差し戻しも、元の作者を再開して戻す。例外: 文脈が大きくなった作者（設計メモの作者）への追加の作業は、新しい Opus のワーカーに任せる。
- **確認の重複を省く。** コードを壊してテストが落ちるかを見る確認は、作者には依頼文が名指しした点だけをさせ、広い確認はレビュー役に任せる。
- **コミットは、意味のある区切りだけ。** 保全のためだけの途中コミットはさせない（ユーザーの指示）。途中で止まる危険には、worktree を残すことで備える（merge が済むまで消さない）。
- 重い PR（`m1-hub-run` など）は Opus で進め、レビューで深さが足りないと分かった1本だけ、Fable に上げるかをユーザーに相談する。
- 背景: 2026-11-28 に、Fable のワーカー6本とレビュー役を並行させて Fable の上限に達し、取りまとめも含めて 2026-11-30 の朝まで止まった。Fable が尽きると、ワーカー、アドバイザー、取りまとめが同時に止まる。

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
- 移行元の資料（参照のみ）: `~/projects/slapex` の `.agents/mcp/github-op-integrated/`、`doc/design/decision-log/0023`、`0051`、`0053`、`.goreleaser.yaml`、`.github/workflows/release.yml`。bizdate の `.agents/mcp/github-op-integrated/README.md`（トラブルシュート表）。asahimaru の `support-antigravity` branch の `7c1f695`。背景は README §1。
- Homebrew tap: `~/projects/homebrew-tap`（`kiyohara/homebrew-tap`）。
- この Mac にあるもの: Docker Desktop、1Password CLI、`gh`、MCP host（`claude`、`codex`、`cursor`、`cursor-agent`）。Go、golangci-lint、github-mcp-server のバイナリはない。
