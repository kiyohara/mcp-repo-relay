# progress.md — オーケストレーション用の状態ノート

mcp-repo-relay の開発を取りまとめるセッション（オーケストレーター）が、現在の状態、決まったこと、未決事項、次の手順を把握するためのノート。**仕様は README.md、作業ルールは CLAUDE.md、このファイルは「いまどこにいて次に何をするか」** を受け持つ。

- このファイルを変更するのはオーケストレーターだけ。状態が変わるたびに更新し、main に直接コミットして push する。
- 細部はここに書かず、場所を指す（README §10、`docs/`、PR の本文とコメント）。
- 2026-11-27 に M0 の完了にあわせて全面的に整理した。それ以前の経緯（Cowork セッションからの引き継ぎ、cloud セッションでの開発の制約、M0 の各 PR の経過）は、`git show 82c3c2a:progress.md` で読める。

---

## 1. いまの状態（2026-11-27）

| マイルストーン | 状態 |
|---|---|
| M0（調査と雛形） | **完了。** PR #1（雛形）、#2（調査）、#3（開発環境のローカル化）、#4（op のモックと偽 upstream）を merge 済み |
| M1（hub 単体） | 未着手。次に着手する |
| M2（relay）〜 M5（配布） | 未着手 |

- main には PR #1〜#5 が入っている（最新の merge は PR #5 の `a3e5a6b`）。CI は成功。
- **M0 の後に進めた作業（2026-11-27）:**
  - **PR #5（host のプロトコル確認用の道具）は merge 済み**（merge commit `a3e5a6b`、main の CI は成功）。記録用の stdio MCP server は `tools/mcp-host-probe/`、手順書は `docs/host-protocol-probe.md`。レビューの詳細は PR #5 のコメント。
    - **host の確認はまだ行っていない。ユーザー本人が手順書に沿って実行する**（確認用のフォルダで host を起動すると、user 側の MCP server、hook、plugin も動き、承認や trust の記録も残るため、ワーカーには任せない）。所要の見込みは、最小限で30〜45分、全部で2時間ほど。M2 の依頼文を作る前に、最小限の回が済んでいれば足りる。結果は手順書の表に書き込んでもらい、このファイルと M2 の計画に反映する。
    - 実測の前に分かっていること（公式ドキュメントと、MCP の Go SDK での実測）: Claude Code の新しい runtime は stdio の server に 2026-07-28 を尋ねる。ただし問い合わせを7日間省くことがある。Go SDK の client は、`server/discover` にどの error code を返しても `initialize` に戻る。Codex の `startup_timeout_sec` の既定は 10 秒で、relay の承認待ち（README §6.2 の例は 120 秒）より短い。Cursor のドキュメントは `type: "stdio"` を必須としている（README §5.1 の例にはない）。
    - 残っている追記: `docs/manual-test.md` から手順書へのリンク、CLAUDE.md のレイアウトに `tools/mcp-host-probe`（CLAUDE.md の変更はユーザーの承認が要る）。M1 の README 反映の PR に含める。
  - **PR #6（M1 の設計メモ `docs/design/m1-hub.md`）は draft**（ブランチ `m1-design`、HEAD `99912fe`）。レビューを2回行った。骨組みは成り立ち、D1〜D20 を覆す箇所はない。2回目の結論は「設計の変更はなく、追記3か所（upstream が自分で終わったときの後始末、upstream の出力への同時書き込みと secret を伏せる writer、偽の `docker` の仕様）を入れてから第1波を依頼する」。作者のワーカーが追記中。入ったら差分を確認させ、ユーザーに merge の確認を求める。
    - ユーザーが 2026-11-27 に決めたこと（J1〜J8。すべて推奨どおり）: 最小の `hub` サブコマンドとシグナル停止を M1 に入れる。`op read` を reference ごとに呼ぶ。config のキーは提案の形（`command`、`${port}`、`ready_path`、`ready_timeout`。未知のキーと使われない secret はエラー。`docker_args` なし）。image がなければ失敗させて案内する（有無は secret の解決より前に確かめる）。hub が受けるリクエストは、ヘッダは許可したものだけ、パスは `/mcp` だけ（D21。パスを通すと `X-MCP-Tools` の絞り込みが外れることを実測した）。M1 では upstream が終わったら hub も終了する（M2 で見直す）。exec の子の環境は最小限と `[inject.env]`。exec 方式の port の取り合いで残る危険は受け入れて README §7 に明記する。
    - **追記と差分の確認（2026-11-28）:** 2回目のレビューの追記3か所は入った（HEAD `8cb970f`。分け方は11本、3波になり、README の反映は `m1-readme` に分かれた）。差分の確認の結論は「1行の追記が3か所（R1〜R3）残る。設計の変更は不要で、入った後の再確認は要らない」（PR #6 の最新のコメント）。R1 は `procenv` の PATH が空のときの規則の限定、R2 は `cmd.WaitDelay`（孫プロセスが出力の pipe を持つと終了を検知できない。実測）、R3 は偽の `docker` に `rm -f` を失敗させる手段。依頼文に1行ずつ入れる点が6つ（m1〜m6。同じコメント）。
    - 作者がユーザーに聞かずに決めた設計判断の案（D29〜D33）。差分の確認役の評価では、D29 の後半を除いて合意の範囲内: D29 前半 = hub は `op`、`docker`、upstream のコマンドを PATH の絶対パスのフォルダだけで探す。D30 = 運転中に upstream が終わると hub は終了コード 3。D31 = secret の取得は 90 秒で打ち切る（M4 で見直す）。D32 = config の構文エラーは「ファイル名:行番号」だけを出す（貼り間違えた token がエラーに写らないように）。D33 = socket を置くフォルダは自分だけが見えるものに限る（`hub --socket /tmp/x.sock` は失敗する）。
    - **ユーザーが 2026-11-28 に決めたこと（すべて推奨どおり）:** (1) D29 の後半 = hub が起動する子プロセスに渡す PATH からも、空と相対のフォルダを除く。除いたらログに1行出す。(2) 停止の途中で upstream の後始末に失敗したら、hub は 0 以外で終わり、ログに残す（fail-loud）。(3) R1〜R3 と上の2点が入り、CI が通ったら PR #6 を merge してよい（再確認は挟まない）。D30〜D33 は利用者に見える形で伝えてあり、異論は出ていない。
    - 実装の分け方（メモの案。追記で少し変わる）: 第1波は6本を並行（`m1-procenv`、`m1-config`、`m1-secret`、`m1-upstream-exec`、`m1-hub-server`、`m1-fakedocker`）、第2波は `m1-upstream-docker` と `m1-hub-run`、第3波は `m1-hub-run-docker` と `m1-hub-cli`。README への反映は別の PR。各 PR は、作者とは別のワーカーにレビューさせてから、ユーザーに merge の確認を求める。
- 開発はすべて、ユーザーの Mac 上のローカルの Claude Code セッションで行う。Go と golangci-lint は Docker の `dev` コンテナの中にだけある（README §10 の D12、D15）。

## 2. 次の手順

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
