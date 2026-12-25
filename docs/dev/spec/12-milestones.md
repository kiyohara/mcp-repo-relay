# 12. 実装計画

各マイルストーンは PR 単位で進める。完了条件を満たしたら次へ進む。

## M0: 調査と雛形

- §11 の 1〜4 を調査し、結果をこの README に反映する。1 と 3 は調査済み（3 のうち、host が使うプロトコルバージョンの確認は M2 の前。D14。「M2 の前」は、D54 で「`server/discover` を扱う PR（stdio の中継）の前」に改めた。2026-12-06 に確かめた。結果は D14）。2 のうちサブフォルダと worktree から起動したときの cwd（repo root から起動したときの cwd は、2026-12-06 に確かめた。§11-2）と、4 は、本物の MCP host と 1Password が要るので M4 で確かめる。→ 4 は確かめた（2026-12-23。§11-4）。サブフォルダと worktree の cwd は、M4 では行わないと決めた（D109）。
- `go mod init github.com/kiyohara/mcp-repo-relay`、`cmd/mcp-repo-relay`、`internal/...` の骨組み。
- CI（`go test`、`go vet`、`golangci-lint`）。
- ローカル開発環境の整備（§14.2）: Docker の `dev` コンテナ、前提条件を確認するスクリプト、macOS 向けのクロスビルドとテスト用バイナリの実行、worktree への local 設定の配布。
- op のモック（`internal/testutil/opmock`。§14.3）と、テスト用の偽 upstream の雛形（`internal/testutil/fakeupstream`）。使い方は [docs/dev/test-doubles/](../test-doubles/README.md)。
- **完了条件:** 調査結果が README に反映されている。`dev` コンテナでビルド、vet、テスト、lint が通り、CI が緑。macOS 向けにクロスビルドしたバイナリとテスト用バイナリが、ホストの Mac で動く。github-mcp-server を HTTP モードで起動できる（`exec` 方式は cloud での調査で確認済み。ローカルでは、digest 指定の image が起動して ready になることを確認済み。§11-1）。

## M1: hub 単体（upstream の起動、中継、ヘッダ注入）

- config の読み込み（TOML）と検証。
- secret provider（`op` と `env`）。`op` provider は op のモックで、正常系に加えて遅延、拒否、timeout、存在しない参照をテストする。
- upstream の起動と監視（`exec`、次に `docker`）、health check、停止。
- unix socket で受ける reverse proxy とヘッダ注入。SSE をそのまま流す（バッファしない）。
- 前景で動く最小の `hub` サブコマンドと、SIGINT、SIGTERM、SIGHUP での停止（D22、D43。§8）。
- docker の image の有無を、secret の解決より前に確かめる（D25）。
- **完了条件:** テスト用の偽 upstream（Go で書いた最小の Streamable HTTP MCP server）に対し、`initialize` → `tools/list` → `tools/call` が hub 経由で通り、注入したヘッダが upstream に届く。これを自動テストにする。
- **状態: 完了（2026-11-30）。** 設計は [docs/dev/design/m1-hub/](../design/m1-hub/README.md)。PR #7〜#23。
  - **自動テストで確かめたこと:** 完了条件は、`exec`（偽 upstream）と `docker`（偽の `docker` コマンドの向こうの偽 upstream）の両方で、MCP Go SDK の client を hub の socket につないで通る（`internal/hub` の `TestRunFlow`、`TestDockerFlow`）。あわせて、secret の解決（op のモックで、正常、遅延、拒否、timeout、存在しない参照）、image の有無の確認を secret の解決より前に行うこと（D25）、停止と後始末（失敗したら終了コード 4。D30）、hub が書くログとエラーに secret と config の値が出ないこと、子に渡す PATH の掃除（D29）、`hub` サブコマンドの signal と終了コード（D43、D44、D46 と Phase ごとの終了コードは、hub のプロセスを起動して確かめる。D47 は単体のテストで確かめる。D48 の runtime による終了は自動テストがなく、PR #23 のレビューが手で確かめた）。CI（Linux）と、この Mac の `scripts/test-darwin.sh` で通る。
  - **実物でしか確かめられず、M4 に回したこと**（結果は [docs/dev/results/m4.md](../results/m4.md)。確かめずに残ったものは、その §7。偽物との差は `docs/dev/test-doubles/` §6.5、照合項目は `docs/dev/manual-test/`）:
    - Docker: `docker run` の CLI だけが kill されてもコンテナが残り、最後の `docker rm -f` で消えること。attached の `docker run` の、`docker stop` と `rm -f` の後の終了コード（137 の見込み）。ready の前の port の転送の挙動（EOF や reset）。`docker port` の出力の形（IPv6 の binding が足されないか）。`--rm` で消えかけているコンテナへの `docker stop` と `rm -f` の終了コード。daemon が固まったときの後始末の時間。`upstream.port` と `--port` が食い違ったときの挙動（ready にならない見込み）。
    - 本物の github-mcp-server の image を、hub 経由で起動して使うこと。
    - 本物の `op`: 承認の回数、TTY のない hub からの承認、出力形式と終了コード、成功の後に補助のプロセスが残るか。
    - MCP host から relay と hub を通して使うこと（M2 以降）。

## M2: relay（stdio ⇔ hub、起動と再利用）

- **着手の前に:**
  - 設計メモは host の確認の前に書いた（2026-12-04 のユーザーの決定）。確認の結果に依る箇所（`server/discover` に返す code、ヘッダを作るか、host の起動の待ち）は、設計メモで (C) として空け、確認の後に埋める。確認はユーザー本人が `docs/dev/host-protocol-probe/` で行う。**確認に左右されない PR（持ち主の確認、state dir と lock、hub に足す口、hub の起動。設計メモ `docs/dev/design/m2-relay/` §13.1）は、確認の前に進める。`server/discover` を扱う PR（stdio の中継）と、それに依る PR、仕様 §5.1 の host ごとの行は、確認の後**（2026-12-05 のユーザーの決定。D14、D54）。state dir の置き場所の決め方は、host が relay に渡す環境しだいで直すことがありうる。
  - **host の確認の最小限の回と続きの回は、2026-12-06 にユーザーが行った**（結果は手順書 `docs/dev/host-protocol-probe/` の §6 と D14）。設計メモの (C) のうち、`server/discover` に返す code（`-32601`）と、ヘッダを作らないことは決まった（設計メモ §10.3 の場合 2）。`server/discover` を扱う PR（stdio の中継）を始める条件（C1 と C2 の結果）はそろった。host の起動の待ち（C3）と、フラグの回、全部の回は、まだ行っていない（M4 でも行わないと決めた。D109）。仕様 §5.1 の host ごとの行は、まだ書いていない（材料は設計メモ §15.3）。→ 書いた（§5.1 の「host ごとの注意」。2026-12-07）。host が relay に渡す環境は、host ごとに違った（Codex と cursor-agent は、決まった少数の変数だけを渡す。`XDG_STATE_HOME`、`XDG_CONFIG_HOME`、`XDG_RUNTIME_DIR` は、どの host も渡さなかったが、確認に使ったターミナルにも設定がなかった）。state dir の置き場所の決め方は変えず、利用者が `XDG_STATE_HOME` を自分で設定した場合の注意を README に書く（Q6）（オーケストレーターの判断。2026-12-06。合意済みの方針の範囲内。理由: `HOME` と `TMPDIR` は4つの host で同じで、ずれるのは利用者が `XDG_STATE_HOME` を自分で設定した場合だけ。設計メモ §10.4、§14.2、§16）。→ 書いた（§6.1 の「注意（host が渡す環境）」。2026-12-07）。
  - 運転中に upstream が終わったときの relay と hub の動きを見直す（D26）。→ 決まった（D64）。
  - exec の port の窓を閉じる、listener の持ち主の確認（§7 の「exec 方式の port」、D53）の前提と細部を、M2 の設計メモで決める。→ 決まった（設計メモ [docs/dev/design/m2-owner-check/](../design/m2-owner-check/README.md)、D55〜D61。D53 の前提と守りの外は D58 で置き換えた）。細部は、前景で動かす hub（`hub` サブコマンドを端末から起動する形。D58）の扱い、起動のときと運転中に確認が失敗したときの振る舞い、macOS の手段、upstream に課す規則、exec での注入を opt-in にする手を併せるか（調査メモ `docs/dev/investigation/m1-port-window/` §9 の判断点 1、3〜6、9）。M2 の relay は ready の直後に `initialize` を送る見込みなので（§4.3）、起動のときの窓は M2 で重くなる。
  - relay が hub の ready を待つ時間を、§6.2 の式で決める。→ 設計メモ `docs/dev/design/m2-relay/` の §5.5
  - relay が key を計算した config の内容を hub に渡す口を足す（hub が config のファイルを自分で読むと、間に編集が入ったときに、relay が key を計算した内容とずれる）。→ 設計メモ `docs/dev/design/m2-relay/` の §5.2
  - コンテナに key の label を足す（別のリポジトリの同じ名前の server のコンテナと区別するため。M3 の掃除の手がかり）。→ 設計メモ `docs/dev/design/m2-relay/` の §3.4
  - hub の stderr は、pipe ではなくファイル（`hub.log`）に向ける。pipe だと、relay が先に終わった後のログは失われ、読まれないまま詰まると hub の停止が進まない（§8）。→ 設計メモ `docs/dev/design/m2-relay/` の §5.3、§5.7
  - hub の終了を待つときは、1 以外の 0 でない終了で、upstream や socket の残りを探す（D48。終了コード 2 は、後始末のされない runtime の終了でも出る）。1 を除くかも、ここで決める: ごくまれに、`net/http` の内部の矛盾による `log.Fatalf` で、後始末なしに 1 で終わりうる（§8。設計メモ [docs/dev/design/m1-hub/](../design/m1-hub/README.md) の §11.2）。→ 設計メモ `docs/dev/design/m2-relay/` の §5.7。→ 決まった: relay は 1 も除かず、自分の hub が ready の前に終われば socket の片づけを試み、プロセスとコンテナには案内を出すだけ（§8。PR #52）
  - 切り離した hub の終了コードを受け取れるのは、hub を起動した relay が生きている間だけ。`stop` は hub の親ではないので終了コードを知らず、「1 以外の 0 でない終了で残りを探す」（D48）は使えない。`stop` と掃除（M3）は、終了コードに頼らない方法で残りを探す（または、終了の状態を知る口を設計する）。→ 設計メモ `docs/dev/design/m2-relay/` の §5.1、§16
  - hub を止める側は、hub が止まるまでの待ちの予算の和（期限のない待ちを除く。既定で exec 約 28 秒、docker 約 48 秒。§8、D37）を待ってから SIGKILL を送る。hub は2回目以降の signal を無視する（D44）。SIGKILL では後始末がされず、upstream が残りうる。→ 設計メモ `docs/dev/design/m2-relay/` の §5.5。→ 決まった: SIGKILL は送らない。起動の待ちが切れた relay は、自分の子の hub に SIGTERM を1回送り、`StopBudget` + 2 秒まで終わりを待つだけ（§6.2）。`stop`（M3）も強制終了しない（D96）。異常終了の後の upstream は、記録して知らせる（D76）
  - relay（製品のコード）を子として起動するテストの harness は、子の出力を `raceexit.RequireNoReport` に渡す。relay の役には `GORACE` を渡さない（D42。§14.1）。→ 設計メモ `docs/dev/design/m2-relay/` の §12.2
  - hub が自分で返した失敗（下の「relay が hub の応答を読むときの決まり」。D51 で足した 413 `request_too_large` と 400 `bad_request` を含む）と、途中で切れた応答を、host にどう返すか（JSON-RPC の error の形）を決める。→ 設計メモ `docs/dev/design/m2-relay/` の §7
  - relay の signal の扱いを決める。M1 のレビューの申し送り: hub と同じく、サブコマンドの入口（`internal/cli`）で捕まえる形が合う（D45 は `hub` だけの決まり）。止まり方が hub（2回目以降を無視して後始末を待つ）と違うなら、hub の処理は流用しない。→ 設計メモ `docs/dev/design/m2-relay/` の §9
- **relay が hub の応答を読むときの決まり:**
  - hub が自分で返した応答の印は、ヘッダの `X-Relay-Error` からだけ読む。trailer は見ない（upstream の trailer の `X-Relay-Error` は、hub が消せずに届く）。
  - 印のない 400、431、501 は、upstream のものとは限らない。`net/http` 自身の応答（壊れたヘッダ行で 400、巨大なヘッダで 431 など）でもありうる。
  - health の 503 には印がない（本文はエラーではなく health の JSON。§6.2）。
  - upstream が idle の接続を閉じる瞬間に POST が重なると、client は 502 を受ける（`net/http` は POST を再送しない）。M2 では送り直さない。M4 で、実際に起きるかを見る（D66。設計メモ `docs/dev/design/m2-relay/` の B4 = P1）。→ 見た（D66 の注）。送り直しは足さない（2026-12-23。ユーザーの決定）。
  - hub が本文の扱いで返す code（D51）: 413 `request_too_large`（本文が 64 MiB を超えた）、400 `bad_request`（本文を読めなかった）。どちらも upstream は呼ばれていない。code の一覧は設計メモ [docs/dev/design/m1-hub/](../design/m1-hub/README.md) の §6.3。**知らない `X-Relay-Error` の code は、hub の失敗として扱う**（hub が後から code を足しても、upstream の応答と取り違えない）。
  - **200 の応答でも、途中で終わりうる**（upstream が応答の途中で切れた、`Drain` が取り消した、など。ヘッダは送った後なので、hub は印を付けられない）。本文が終わりまで届かなかった応答は、そのリクエストの失敗として扱う。`tools/call` は、tool が実行済みでありうるので、無条件に再試行しない。
  - relay は、本文（メモリにある完結したメッセージ）が 64 MiB を超えるかを、hub に送る前に自分で確かめて断る。hub は必ず断る（413）ので、送る意味がない（理由の言い直し。設計メモ `docs/dev/design/m2-relay/` §15.2。M2 で入った: relay は 64 MiB を超える stdin の行を hub に送らない。PR #60）。以下は、前の理由の実測（条件（keep-alive を切った形だったか）は確かめられていない。同 §17）: `Content-Length` つきで超える本文を送ると、hub は読む前に 413 を返して接続を閉じるが、Go の `http.Transport` は、413 より先に本文の書き込みのエラー（`broken pipe`）を受けることが多い（D51。PR #30 のレビューの実測）。hub への本文の書き込みのエラーは、「hub が受け付けなかった（upstream には何も届いていない）」失敗として扱える（hub は本文がそろうまで upstream を呼ばない）。
  - hub は本文を最後まで受け取ってから upstream を呼ぶ（D51）。relay は、応答を待たずに本文を送り切る形にする（Go の `http.Transport` はそうなっている）。応答を待ってから本文の残りを送る作りにはしない（`Drain` まで止まる）。
  - relay は、hub への接続で keep-alive を切らない（`DisableKeepAlives` や `req.Close` を使わない）。切ると、64 MiB 以下の本文でも、hub の 503 と 413 が書き込みのエラーに化けうる（D70）。
- exec の upstream の listener の持ち主の確認（D53。ready のときと、接続を張るたび）。細部は設計メモ [docs/dev/design/m2-owner-check/](../design/m2-owner-check/README.md) と D55〜D61（D53 の前提と守りの外は D58 で置き換えた）。持ち主の確認は W0（O0 → O1 → O2）で、relay の Q1 と R は W0 と並行してよく、relay の Q2 は O2 の後（設計メモ `docs/dev/design/m2-relay/` の §13）。
- repo root と key の計算、state dir、flock、hub の spawn と ready 待ち、stale の掃除。
- macOS 固有の挙動（socket のパス長、flock、プロセスの切り離し）は `scripts/test-darwin.sh` で確かめる。CI に macOS のランナーは、M2 では足さない（§11-10）。
- stdio ⇔ Streamable HTTP の中継（`Mcp-Session-Id` の保持、SSE の応答と通知の stdout への書き出し）。
- **完了条件:** relay を並列に N 個起動しても hub は1つだけ立ち、すべてのセッションで tool 呼び出しが成功する。別の repo root では別の hub が立つ。config を変えると別の key になる。これらを自動テストにする。
- **状態: 完了（2026-12-07）。** 設計は [docs/dev/design/m2-owner-check/](../design/m2-owner-check/README.md)（exec の upstream の listener の持ち主の確認）と [docs/dev/design/m2-relay/](../design/m2-relay/README.md)（relay）。PR は、持ち主の確認（W0）が #42、#46、#48、R（README の先行の直し）が #43、state dir と lock（Q1）が #44、hub に足す口（Q2）が #49、hub の起動（Q4）が #52、stdio の中継（Q3）が #60、relay の入口（Q5a）が #62、運転中の起動し直し（Q5b）が #64。ほかに #51（持ち主の確認の直し）、#54（代わりの socket の名前。D75）、#65（op のモックの承認の門）。
  - **自動テストで確かめたこと:** 完了条件は、`internal/cli` のテストが、テスト用バイナリを relay と hub のプロセスとして起動して確かめる（`exec`（偽 upstream）と `docker`（偽の `docker` コマンド）の両方）。relay を 8 個同時に起動して、hub が1つ（health の pid が1つ、`op read` が1回）で、すべてのセッションで MCP Go SDK の client の `tools/list` と `tools/call` が通る（`TestRelayParallel`）。別の repo root（`git` と `--root`）で別の key と hub（`TestRelayRoots`）。config に改行を1つ足すと別の key（`TestRelayConfigChange`）。ほかに、承認待ちの間の2つ目の relay（`TestRelayApprovalWait`、`TestRelayEndWhileWaiting`）、起動の失敗（`TestRelayStartFailure`）、kill -9 の後の起動し直し（`TestRelayKilledHub`）、運転中の起動し直しとその上限（`TestRelayLostHub`、`TestRelayRespawnLimit`、`TestRelayRespawnWindow`、`TestRelayRespawnShared`、`TestRelayStoppedNotVerified`、`TestRelayNotVerifiedHub`）、host の握手の順（`TestRelayHostSequence`）、signal（`TestRelaySignal`、`TestRelaySecondSignal`、`TestRelaySignalCleanup`）。CI（Linux）と `scripts/dev.sh check`（race detector つき）と、この Mac の `scripts/test-darwin.sh`（`--race` つきを含む）で通る（PR #64 の確認と、merge の後の main の CI。2026-12-07）。
  - **M4 に回したこと**（[docs/dev/manual-test/](../manual-test/README.md) の §5。結果は [docs/dev/results/m4.md](../results/m4.md)。行わなかったものは D109、移行の後へ送ったものは D108）: 本物の MCP host から relay を起動して使うこと（起動の途中で打ち切られたときを含む）。本物の `git` での key（worktree、サブフォルダ、submodule、symlink、`--root` の大文字小文字、Command Line Tools のない Mac の `/usr/bin/git`）。運転中の起動し直しの承認。起動し直しの上限の窓と回数の見直し。github-mcp-server の idle の接続の 502（D66）。relay が起動した hub（制御端末なし）から呼んだ本物の `op`（#13、#16。§11-4）。

## M3: ライフサイクルと運用コマンド

- idle での終了と、異常な終了の後の掃除。signal で止まること、止まるときに upstream を止めること、idle の判定に使う活動の記録（最後のリクエストが来た時刻と、処理中の数）は、M1 で入っている。M3 は、その記録を使って idle で終わることと、hub が kill -9 などで終わった後に残った upstream を掃除すること。→ 変わった: 掃除はせず、記録して知らせる（D76。下の箇条）
  - idle の判定を設計する前に、最後のリクエストの時刻を「来た時刻」のままにするか、終わった時刻でも動かすかを決める（来た時刻のままだと、長い SSE が閉じた直後に idle と見なしうる）。→ 決まった: 来た時刻と終わった時刻の遅いほう（§6.3、D94）
  - hub の本文の読みに期限を付けるかを決める。いまは期限がなく、本文の途中で止まったクライアント（少しずつ送り続けるクライアントも）は、`Drain` まで応答中として残り、そのあいだ hub は idle で終わらない（D51 の前も同じ）。D51 で本文を handler の中で読むようになったので、本文の読みにだけ期限を付けるのは簡単になった（設計メモ [docs/dev/design/m1-hub/](../design/m1-hub/README.md) の §11.2）。→ 決まった: 付けない（D83）
  - hub が kill -9 されたときに残る upstream（exec のプロセスとコンテナ）を掃除する（コンテナ名と label が手がかり。D50）。kill -9 の後に次の relay が hub を起動し直すこと（stale な socket を消して起動する）は M2 で入った（PR #52）。M3 は、残った upstream（コンテナは key の label `mcp-repo-relay.key=<key>`）を消す。→ 変わった: 消さずに知らせる（2026-12-07 のユーザーの決定。D76）。手がかりを記録し、次の hub が `hub.log` に数で、`ps` と `doctor` が中身と見分け方の案内つきで知らせる（§6.2 の kill -9 の段落）。確かめ方と消し方は、利用者が §7 の「残った upstream」の行で行う
  - **`stop`、掃除、`doctor` は `hub.lock` を消さない**（D62）。state dir ごと消すのは、lock が `LOCK_NB` で取れたとき（この lock を引き継いだ hub がいないとき。開けない、flock のエラー、などは取れたことにならない）だけ。起動し直しの記録（`respawns`）だけは、利用者が数え直すために、hub が動いていても消してよい（§6.3）。→ M3 のどのコマンドも、`hub.lock`、state dir、記録を消さない。手で消してよいのは `respawns` と `leftovers`（D90）。state dir ごと消すときの条件は、消すコマンドを作るときの条件として残す（M5 で要るかを考える）
  - 後始末が固まったときの強制終了の口（watchdog）を検討する。最初の signal から、hub が止まるまでの上限に余裕を足した時間が過ぎても止まらなければ、ログより先に終了コード 4 で終わる、など（stderr が詰まると、ログの書き込みで止まるため。§8、D44）。M2 で切り離した hub が SIGHUP を受けたらどうするか（いまは止まる。D43）も、ここで決める。→ 決まった: watchdog は作らず、SIGHUP の扱いも変えない（D86）
- `ps` / `stop` / `logs` / `doctor`。→ 入った（§8。PR #79、#80）
  - `stop` が hub を待つ時間は、hub が止まるまでの待ちの予算の和（期限のない待ちを除く。既定で exec 約 28 秒、docker 約 48 秒。§8、D37）より長くする。→ POST を送った時から `StopBudget` + 10 秒（exec 38 秒、docker 58 秒。D96）
  - `stop` と `ps` は、hub がいないことを lock で見られる（`hub.lock` を `LOCK_NB` で試し、取れれば、この lock を引き継いだ hub は生きていない。取り合いになれば、hub か、起動の途中や失敗の記録の途中の relay が持っている。lock のエラーは、取り合いと区別する。D62、§6.1）。案（設計メモ `docs/dev/design/m2-relay/` §16 の M3 への申し送り）: `stop` は health の `pid` に SIGTERM を送り、lock が空くまで待つ。`hub.pid` と `meta.json` は、`ps` の表示に要るなら足す（M2 では作らない。§6.1）。→ 変わった: `stop` は signal を送らず、hub に `POST /_relay/stop` で止まってもらい（1回だけ）、lock が空くまで見る（2026-12-07 のユーザーの決定。D77、D96）。`meta.json` と `leftovers` を足し、`hub.pid` は作らない（§6.1。D95）
- PATH の補完（`/opt/homebrew/bin`、`/usr/local/bin` を末尾に足す。補うフォルダはテストで差し替えられる形にし、実装の形はここで決める。§5.1、D20）。→ 入った（§5.1。D92。PR #73）
- **完了条件:** idle の後に hub と upstream が消える。hub を kill -9 しても次の relay が復旧し、記録に手がかりのある残りは、次の hub が `hub.log` に数で、`ps` と `doctor` が中身と見分け方の案内つきで知らせる（見分けられないものは「分からない」。Docker の消し方を示す §7 への案内は `doctor` が出し、`ps` は `doctor` を案内する）。自動では消さない（D76。設計メモ [docs/dev/design/m3-lifecycle/](../design/m3-lifecycle/README.md) §5.5。前の文面は「idle 後に hub と upstream が消える。hub を kill -9 しても次の relay が復旧する（hub の起動し直しは M2 で入った。M3 では、残った upstream も消える）」）。
- **状態: 完了（2026-12-09）。** 設計は [docs/dev/design/m3-lifecycle/](../design/m3-lifecycle/README.md)。PR は、PATH の補完（P1）が #73、upstream の口と代役（P4）が #74、idle（P3）が #75、state の記録（P2）が #76、hub の記録（P5a）が #77、`/_relay/stop`（P10）が #78、`ps`、`logs`、`doctor`（P7a）が #79、`stop`（P7b）が #80、この README と手順書（P8）が #81、完了条件のテスト（P9）が #82。
  - **自動テストで確かめたこと:** 完了条件は、`internal/cli` の受け入れのテスト（`internal/cli/acceptance_test.go`）が、テスト用バイナリを relay と hub のプロセスとして起動して確かめる。どれも `exec`（偽 upstream）と `docker`（偽の `docker` コマンド）の両方。
    - `TestAcceptIdle`: relay を通した `initialize` と `ping` の後、テストの口で hub の時計を `idle_timeout` だけ進めると、hub が終了コード 0 で終わり、lock が空き、`hub.log` に idle の行が1回、`meta.json` の upstream が none、upstream が終わり、socket が消える。同じ relay の次の `ping` で、新しい hub（別の pid）が答える。
    - `TestAcceptKill9`: relay が起動した hub を kill -9 で終わらせる（テストの hub の役が、テストの置く合図のファイルを見て、自分に SIGKILL を送る。テストは、ファイルや health から読んだ pid に signal を送らない）。upstream は残る。同じ relay の次の `ping` で新しい hub が答え（復旧）、`leftovers` に kill された hub の1項目が入り、`hub.log` に数だけの WARN（`entries=1 dropped=0`）が1回出る。`ps` と `doctor` の stdout の全体が、決まった文面（「may be left」の行と `leftovers` の消し方の行。docker は、`doctor` の「記録のコンテナ」の行と README への案内）と同じで、stderr は空、終了コード 0。`stop --all` の終わりの読みも、同じ「may be left」の行を出す。残りには何もしない（docker の `rm`、`stop`、`kill` がなく、exec の upstream は、新しい hub を止めた後も動いている）。
    - `TestAcceptStop`: relay が起動した hub を、repo で `stop`（引数なし）が止める（代わりの置き場所の socket で。Linux と macOS）。`stopped: the hub pid <pid> has ended (nobody holds hub.lock)` の1行と 0。hub は 0 で終わり、`meta.json` は none、upstream が終わり、`hub.log` に `stopping the hub` の行が1回。次の `ping` で新しい hub が起動する（D64）。
    - どの経路でも、関係のないもの（別の state home の、同じ key の state dir と、その動いている upstream。手で起動した前景の hub）が、そのまま残る。
    - kill -9 の後の新しい relay での起動し直しは、M2 の `TestRelayKilledHub`。idle の閾値の直前で hub が生きていることは、`internal/hub` の時計のテスト。
    - CI（Linux）と `scripts/dev.sh check`（race detector つき）と、この Mac の `scripts/test-darwin.sh`（`--race` つきを含む）で通る（PR #82 の確認。2026-12-09）。
  - **自動テストで確かめていないこと:** 本物の Docker（docker の「CLI の pid がある」は、偽の `docker` の CLI が hub の後も生き続ける形を写したもの。本物の `docker run` の CLI も、hub の後に生き続けることを、M4 で確かめた。2026-12-22。[docs/dev/results/m4.md](../results/m4.md) の §3）、本物の `op`、MCP host、Mac の眠りと idle の時計（手順書の #56）。偽 upstream で端末から行う確かめ（#53〜#56）と、M4 の #57〜#60 は、次の箇条。
  - **手で確かめること**（[docs/dev/manual-test/](../manual-test/README.md) の §6。ユーザーが行う。2026-12-09 のオーケストレーターの決めで、#53〜#56 はいま、#57〜#60 は M4）: #53〜#56 は、偽 upstream（exec）で、本物の `op`、Docker、MCP host を使わずに行える（ビルドには `dev` コンテナの Docker が要る）: kill -9 の後の残りと知らせ、`ps`、`doctor`、`stop`、`logs`、idle の終了、Mac の眠りと idle。**M4 に回したこと**（#57〜#60。下の M4）: 本物の Docker での kill -9 の後の残りと、`stop` の時間（外向きの通信の止め方が決まってから）。GUI から起動した host での PATH の補完。`hub.log` の量と回転。`doctor` の起動試験。→ 結果と送り先は、下の M4 の箇条（`doctor` の起動試験は、M4 では作らない。D116）。

## M4: GitHub プリセットと E2E（ローカルの Mac）

以前は M4a（cloud）と M4b（ローカル）に分けていた。開発をローカルへ移したので、1つにまとめた（D12）。本物の `op` を呼ぶ操作と、E2E リポジトリへの write は、ユーザーの確認を得てから行う（CLAUDE.md）。

**状態: 完了（2026-12-24）。** Docker の前提の確かめ（S2）、本物の 1Password と GitHub API での E2E（S1）、4つの MCP host からの、slapex の複製での置き換え（S3。D106）で、下の完了条件を満たした。結果は [docs/dev/results/m4.md](../results/m4.md)。設計は [docs/dev/design/m4-github-e2e/](../design/m4-github-e2e/README.md)。次は、確かめないまま残して閉じた: GUI から起動した host での PATH の補完は未測定、macOS の別のユーザーの確かめ（任意）は未実施（D112）。数日の利用が要るものは §13 の移行に送り（D108）、行わないと決めたものは D101 と D109、範囲を絞った `op` の照合は D100 にある。

- `init github` と `github.toml.example`（slapex の allowlist、除外方針、PAT 権限の注記を移植）。→ 入った（PR #88）。
- 本物の github-mcp-server（digest 指定の Docker image。D13）と本物の GitHub API での E2E。対象はテスト専用リポジトリ `kiyohara/mcp-repo-relay-e2e`。token は、1Password に保管したテスト用 PAT を本物の `op` で読む（§14.4、D19）。→ **通った（2026-12-23。5回目の全体の run。結果の文書の §6.2 に、行ごとの表）。** 作った issue と PR は、全部閉じてある。
  - allowlist の 16 tool すべてを一通り呼ぶ。issue の作成、コメント、close。PR の作成、更新、close。review 系。CI の read と log の取得。→ 済み（通らなかった2つは、下の PAT の権限の箇条）。
  - allowlist 外の tool（例: `merge_pull_request`）が一覧に出ず、呼び出しも拒否されることを確認する。→ 済み。
  - **PAT の権限の検証:** 推奨する権限（Checks なし、Contents: Read。始めは No access で、2026-12-22 に足した。D103）で、各 tool とメソッドが通るかを確かめる。403 になるものを洗い出し、推奨する権限と README に反映する。→ 確かめた（2026-12-23）: 16 tool は、どれも通る。通らなかったのは、`pull_request_read` の `get_check_runs` と、`update_pull_request` で PR を draft にする変更の2つ（§14.4）。推奨する権限は、いまのまま。
  - `exec` 方式は偽 upstream で検証する（github-mcp-server のバイナリは入れない。D13）。→ 済み（自動テスト）。
  - Docker Desktop のコンテナから GitHub API に届くこと、追加の `docker` 引数が要らないことを確かめる（§11-8）。→ 確かめた（2026-12-23）。
  - port の窓についての docker の前提を確かめる（§7 の「docker 方式の port」、D52）。その結果を見て、token を注入する upstream に、exec 方式と docker 方式のどちらを勧めるかを決める（§7 の「docker 方式の port」の行。D74）。(1) `-p 127.0.0.1::<port>` で公開した host の port を、`docker port` が返した時点で Docker が持っていて、ほかのプロセスが bind できないこと（`EADDRINUSE`。持ち主を `lsof` で見る）。先に bind しておいた port を `-p 127.0.0.1:<p>:<port>` で公開すると、`docker run` が失敗すること。(2) コンテナが終わるとき、host の port が空く時刻と、`docker run` が終わる時刻のどちらが先か（host でその port の bind を 1ms おきに試しながら、コンテナを `docker kill` する）。コンテナの中の server だけが listener を閉じたとき、host の port が持たれたままか。Docker Desktop と、Linux の Docker Engine（`userland-proxy` の既定と `false`）の両方で確かめるのが望ましい（手順は [docs/dev/manual-test/](../manual-test/README.md) の #32、#33）。→ Docker Desktop で測った（2026-12-22。結果の文書の §2.2）。Linux の Docker Engine は測らない（設計メモ [docs/dev/design/m4-github-e2e/](../design/m4-github-e2e/README.md) の J8）。**決定（2026-12-23。D105）: 勧めは中立のまま。残る危険を §7 に書いた。docker の窓を閉じる手は、いまは入れず、設計を M5 の前の候補として残す。**
- 本物の 1Password: TTY のない hub からの承認ダイアログ、承認後の動作、2セッション目で承認が出ないこと。op のモックが想定した形式と終了コードのうち、要点（成功の形、承認の拒否、ない項目、不正な参照、`op --version`）を、本物の `op` と照合する（§14.3、D100。結果は [docs/dev/results/m4.md](../results/m4.md) の §5。注: 2026-12-22 に範囲を絞った。直す前の文は「op のモックが想定した出力形式と終了コードを、本物の `op` と照合する（§14.3）。」。次の2つ（補助のプロセスと、読み取りを待つ時間）も、今回は測らない）。成功したとき、`op` が自分の process group に補助のプロセスを残すか（hub は、成功の経路では group を kill しない）。`op` の終了の後に出力の読み取りを待つ時間（`KillGrace` + 1 秒）を縮めるか。→ 前の2つは行った（2026-12-22、23）: TTY のない hub からダイアログが出て、承認すると進み、同じ hub を使う2つ目と3つ目の relay では承認が出ない（どれも端末の relay）。MCP host からも、4つの host を順に開いて、承認は最初の host での 1 回だけだった（2026-12-23。S3。結果の文書の §10.2）。照合は、終了コード、stdout、失敗の種類が、想定のとおり。エラーの文言は、想定の文と、ちょうどは同じでない（結果の文書の §5。hub は文言で分岐しない）。補助のプロセスと、読み取りを待つ時間は、測っていない（D100）。
- exec の upstream の listener の持ち主の確認（D53、D55〜D59）:
  - MCP host から起動された hub で、確認の自己試験が通ること（host の sandbox の中。D57。通らなければ、その host では exec の hub が終了コード 1 で起動しない。[docs/dev/manual-test/](../manual-test/README.md) の #34。S3 の `s3.sh` が、host ごとに見る。D106）。→ 通った（2026-12-23。macOS。4つの host とも。結果の文書の §10.1）。
  - 本物の github-mcp-server を exec で起動して、確認が通ること（`--listen-host 127.0.0.1`。D59）。D13 で binary はホストに入れないので、どう起動して確かめるかは M4 で決める。→ image の中で、外向きの通信を止めて確かめた（2026-12-22。#38。結果の文書の §2.3）。確かめたのは Linux の確認だけで、macOS の上の本物の exec は未確認。
  - macOS の別のユーザーとの共存（[docs/dev/manual-test/](../manual-test/README.md) の #42〜#44。`scripts/manual/other-user/run.zsh`。D107）。→ **未実施**のまま M4 を閉じた（任意の項目。2026-12-24。D112）。
- MCP host ごとの起動時の cwd（Claude Code / Codex / Cursor の IDE と cursor-agent）。S3 で見るのは、リポジトリの root を開いたときだけ（D106）。サブフォルダと worktree は行わない（D109）。→ root を開いたとき、4つの host とも、cwd はその root だった（2026-12-23。S3）。
- GUI 経由で起動した host での PATH の補完（host が起動した relay と hub で、補ったフォルダの `docker` が使われるか。端末から実行した `doctor` は host の環境を見ない。[docs/dev/manual-test/](../manual-test/README.md) の #59。S3 の最初の host で見る。D106）。→ **補完は未測定**（2026-12-23。S3）: Dock から開いた Cursor が渡した PATH で、`docker` はもう見つかり、補完は要らなかった。server は起動し、tool も使えた（結果の文書の §10.3）。未測定のまま M4 を閉じた（2026-12-24。D112）。
- M3 から送ったもの（設計メモ [docs/dev/design/m3-lifecycle/](../design/m3-lifecycle/README.md) §15.3）:
  - `hub.log` の量を、本物の host で使った後に測り、回転を入れるか、入れるならどの形かを決める（D78）。→ M4 では行わない。§13 の移行の最初の数日に送った（2026-12-23。D108）。
  - `doctor` の upstream の起動試験（D79。起動と後始末の契約と、承認の扱いを決めてから）。→ M4 では作らない。M4 の後に、あらためて決める（2026-12-10。D116）。
  - 本物の Docker での、kill -9 の後に残るコンテナの確かめ方と消し方、`stop` の時間（[docs/dev/manual-test/](../manual-test/README.md) の §6 の #57、#58。github-mcp-server の image を動かすので、外向きの通信の止め方が決まってから）。GUI から起動した host での PATH の補完（#59）と、`hub.log` の量（#60）も、手順書の §6 にある。手順書 §6 の #53〜#56（偽 upstream。Mac の眠りは #56）は M3 のうちに行え、#57〜#60 は M4 で行う（2026-12-09。オーケストレーターの決め）。→ #53〜#55、#57 と、#58 の1つ目（動いている hub の `stop`。0.2 秒）は行った（2026-12-22。結果の文書の §3、§4）。#56 と、#58 の2つ目（起動の途中の hub の `stop`）は、行わない（2026-12-22。D101）。#59 は S3 で行ったが、補完は未測定（上の箇条）。#60 は §13 の移行に送った（D108）。
  - `idle_timeout` の既定（30 分）が、実際の使い方に合うか。→ M4 では行わない。§13 の移行の最初の数日に送った（2026-12-23。D108）。
  - **M3 の後の候補（未決。実装の PR の「分かっている限り」から）:** `internal/state` の誤りの鎖に、記録から読んだパスが残る（呼ぶ側は型と分類だけを出しているが、性質として残る。PR #76）。共有の Docker のコマンドの実行が、leader を回収した後に、その process group に signal を送りうる隙間（PR #79）。知らないパスと `/mcp` の debug のログが、送り手のメソッドとパスをそのまま写す（PR #78）。health と 202 の答えの欄の名前が大文字小文字を区別せずに一致し、重なった欄も受ける（形を偽る同じ UID の hub への備えは足さないと決めた。D33）。op のモックに子の終わりを見る口を足すか。host の確認のスクリプトの改善。`docs/dev/design/m1-hub/` の 413 の注。→ 仕分けた（2026-12-24）: 知らないパスと `/mcp` の debug のログは、固定の語に直した（PR #87）。413 の注も直した（PR #87）。host の確認のスクリプトは、分かっていた直しを入れた（PR #92）。health と 202 の欄の名前は、このままにする（D33 の線）。残りは、下の「後の候補」に移した。
- **完了条件:** relay を並列に起動した複数セッションから、1つの hub 経由で上記の操作が成功する。E2E は、build tag と環境変数で明示的に有効にしたときだけ動き、CI と通常の `go test` では、コンパイルもされない（D114。前の文面は「環境変数で明示的に有効にしたときだけ動き、CI と通常の `go test` では skip される」）。slapex で既存の `github-op-integrated` を置き換え、各 host から PR や issue の操作と CI の read ができる。同じリポジトリの2セッション目で 1Password の承認が出ない。手動で行う手順は `docs/dev/manual-test/` に残す。
  - 完了条件の読み方（2026-12-23。D106）: 「slapex で置き換え、各 host から」は、slapex の使い捨ての複製の中で、4つの host から、E2E リポジトリの PR、issue、CI の read ができることで満たす。slapex 自身のリポジトリに届くことは含まない（§13 で確かめる）。write は、S1 の E2E（端末の relay）で通っている。→ この読み方の「各 host から」は、S3 で満たした（2026-12-23。結果の文書の §10）。
  - ほかの条件も満たした: 同時に動く3つの relay が、1つの hub 経由で操作できた（S1。結果の文書の §6）。2つ目からのセッションで、承認は出なかった（S1、S3）。手順は `docs/dev/manual-test/` にある。完了に数えていないもの（通らなかった2つの操作、部分の確かめ、確かめていない経路）は、§14.4 と、結果の文書の §7（D120）。

## M5: 配布

- **配布の前に**（M4 から送ったもの。2026-12-24）:
  - docker 方式の port の窓（運転中と終了のとき）を閉じる手を、配布の前に入れるかを決める（D105、D113）。→ 閉じずに配布する（2026-12-24。D123）。閉じる手は、下の「後の候補」。
  - まれに失敗する自動テスト2つを直す: `TestProxyRelayErrors`（`internal/relay`。relay の終わりを待たずに stderr を読む）と、`TestRelayLostHub`（`internal/cli`。`address already in use` が1回出た。原因は、まだ確かめていない）。→ 直した（2026-12-24。テストの側だけ）。`TestProxyRelayErrors` は、通知の失敗を告げる stderr の行を、relay が次の要求へ進んだ後に書くことが原因だった（relay にわざと遅れを入れて再現した）。`TestRelayLostHub` の原因は、確定していない（失敗したときの `hub.log` が残っていない）。見込みは、hub が exec の upstream のために選んだ空き port を、upstream が bind する前に、並列のほかのテストが取ること【推測】。`hub.log` に upstream の bind の失敗があったときだけ、テストを最初からやり直す（3 回まで。`internal/cli/relay_test.go` の `retryTakenPort`）。hub の起動し直しの形は、変えていない。
  - `--root` のない `init` と `doctor` が、repo root を決められないときに `use --root` と案内する文言を直す（`internal/ops/ops.go` の `FindRoot`）。→ 直した（2026-12-24）。git のリポジトリの中で実行することを案内し、`git` が PATH にないときは、git を入れるか PATH を直すことを案内する。
  - GitHub の設定を整える（ユーザーの確認が要る）: リポジトリの description と topics、`main` の保護、`progress.md` だけの push でも CI が走る点。→ `progress.md` だけの push では、CI を走らせないことにした（2026-12-24。D122）。description と topics、`main` の保護も済んだ（2026-12-24。D127）。
  - CI に macOS のランナーを足すかを、もう一度考える（§11-10、D16）。→ 足した（2026-12-24。D122）。
- 設計メモ: [docs/dev/design/m5-release.md](../design/m5-release.md)（配布の形、release の手順、失敗したときの扱い、完了条件の確かめ方）。最初の版は `v0.1.0`（D125）。
- GoReleaser（`.goreleaser.yaml`。darwin / linux、amd64 / arm64）と、GitHub Actions の release の workflow（D128、D133）。配るバイナリに入る第三者のもののライセンスは、`THIRD_PARTY_LICENSES`。公開した版は、GitHub の immutable releases で固定する（D132）。Intel の Mac 向けは、実行して確かめずに配る（D131）。→ 済んだ（2026-12-24）: `v0.1.0-rc1`（prerelease）と `v0.1.0` を公開した。どちらも immutable（[docs/dev/results/m5.md](../results/m5.md) の §2、§3）。
- `kiyohara/homebrew-tap` への cask の公開（D124。安定版の tag だけ）。書くための token は、slapex のものを流用する（D129）。→ 済んだ（2026-12-24）: 流用した token で、`v0.1.0` の cask が書かれた。`v0.1.0-rc1` では、tap は変わらなかった（結果の文書の §3）。
- 英語の短い README と、日本語の全文の `README.ja.md` への移動（D126）、CHANGELOG。LICENSE は、M4 の終わりに置いた（D111）。→ 済んだ（2026-12-24）: 英語の `README.md`、この `README.ja.md`、`CHANGELOG.md`（`v0.1.0` の節）。`THIRD_PARTY_LICENSES` の照合を、CI の `test` の job と `scripts/dev.sh check` にも足した。`init` と `doctor` の案内は、英語の README の節の名前にした。
- **完了条件:** `brew install kiyohara/tap/mcp-repo-relay` で導入でき、slapex の設定から動く。
  - 完了条件の読み方（2026-12-24。D130）: 「slapex の設定から動く」は、slapex を実際に移行するとき（§13）の、最初の host 1つで tool が答えれば、満たしたとする。M5 の完了は、移行のこの最初の1つを待つ。
  - いまの状態（2026-12-24）: 前半の導入は、`brew install --cask kiyohara/tap/mcp-repo-relay` で確かめた（Apple silicon の Mac 1台。結果の文書の §4）。上の文面どおりの、`--cask` を付けない形は、試していない。後半は、まだ。

## 後の候補（時期は決めていない）

M4 までに出た候補のうち、M5 の条件にしないもの（2026-12-24）。機能の候補は §9 の「v2 以降の候補」。

- **docker 方式の port の窓を閉じる手**（§7、D105、D123）。
- **配布:** Apple の署名と公証（D124）。Homebrew を使わない人のための install script。どの workflow がビルドしたかの証明（build provenance。release の証明は、immutable releases が自動で付ける。D132）。`v*` の tag を作れる人を縛る ruleset と、release の job に承認を求める environment（D133）。
- **`doctor` の upstream の起動試験**（D79、D116）。M5 の前後か v2 に、あらためて決める。
- **secret の解決と表示:** 参照が2つ以上のときの承認の回数を確かめ、要れば `op inject` に切り替える（D23）。雛形の placeholder を書き換えずに使ったときの扱い（D121）。relay が写す行から、`op` の最後の行（`detail`）を落とす案（D39、D113）。
- **op のモックの文言:** 本物の `op` 2.42.0 の誤りの文言と、ちょうどは同じでない（§14.3）。hub は文言で分岐しない。直すには、参照を伏せて本物の文言を控える手だてと、ユーザーの承認の操作が要る。モックに、子の終わりを見る口を足すかも、要るテストが出たときに考える。
- **E2E と手動の確かめの道具:** 「作られなかった」と読む条件を広げる案（D104、D113）。rate limit で失敗したときの固定の語。`scripts/manual/lib/hub.zsh` の `send` が、relay の終わりを期限なしで待つこと。PR #91 の本文の「Known limits」。次に、その道具を触るときに直す。
- **運用コマンドと SIGPIPE:** 運用コマンドは、閉じた pipe に書くと、決めた終了コード（D87）でなく、SIGPIPE で終わりうる。
- **signal の小さな隙間:** 共有の Docker のコマンドの実行が、leader を回収した後に、その process group に signal を送りうる（PR #79）。共有のテストの helper も、失敗の道で signal を送りうる。
- **`internal/state` の誤りの鎖に、記録から読んだパスが残る**（PR #76）。呼ぶ側は、型と分類だけを出す。
