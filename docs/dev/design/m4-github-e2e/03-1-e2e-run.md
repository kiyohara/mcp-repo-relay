# 3. E2E

## 3.1 何を確かめるか

- 本番と同じ経路を通す: host の代わりのハーネス → relay（stdio）→ hub（`op` で token を読み、ヘッダに注入）→ github-mcp-server の image（Docker Desktop）→ GitHub API → E2E リポジトリ（`mcp-repo-relay-e2e`。README §14.4）。
- 確かめること: 16 tool のすべてのメソッドの通り方（§3.5）、allowlist の外（§3.6）、並列の relay と1つの hub（§3.4）、2つ目以降の relay で承認が出ないこと、PAT の権限（§3.8）、Docker Desktop から GitHub API に届くこと（R7。E2E が通ること自体が答え）。
- exec 方式（R6）は、M1〜M3 の自動テスト（偽 upstream）で確かめてある。E2E では扱わない。本物の github-mcp-server の exec は #38（§4.3）。

## 3.2 門（J3 の決定 G2 の形）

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

## 3.3 本物の `op` と `op://` の参照（J5 の決定 R3 の形）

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

## 3.4 ハーネスの形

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

**注: 実装の後に決まったこと（2026-12-16。PR #89 = P2a。§3.2〜§3.4 への注）。**

- **`internal/e2e`（tag のないファイル）が守る相手（オーケストレーターの決め。`internal/e2e/doc.go` の頭に同じことが書いてある）。** 守る: どんな答えでも返す server（誤り、途中まで、遅れ、食い違い、形の違い）、どの時点でも起きる crash、呼ぶ側（P2b）のうっかりの誤り（呼ぶ順の誤り、入口を2回呼ぶ、古い値の使い回し）。**守らない（契約と、分かっている限りに書く）:** 自分の `Caller` や時計の callback から session に入り直す呼び手、`Session`／`Journal`／`Verified` の値を上書きや写しで使う呼び手、注入した時計と乱数で印を偽造する呼び手、よその記録の root を渡す呼び手、ユーザーの確認なしに「ない」で決着させる呼び手。呼び手は P2b（このリポジトリのコード）で、それ自体がレビューを受ける。**害の上限**（README §14.4）: E2E 用の PAT は、E2E リポジトリだけの fine-grained の token で、Contents は Read だけ（書けない）。最悪でも、fixture 専用のリポジトリの issue と PR への、誤ったラベルか close。
- **入口は、§3.5 の表の行ごと。** 汎用の呼び出しは公開しない。引数は、行ごとに許したものだけ。題と本文は、package の中で組み立てる（印を先頭に保つ）。`merge_pull_request` を送るのは、1回きりの probe の中だけで、tool の一覧の照らしが通った後、いま GET の 404 を確かめた番号でだけ、送る直前に門と止まった状態をもう一度見てから。**門の失敗は、その session で永久。** 1つの journal に session は1つ（relay ごとの呼び手は `Via`）。作成は、種類ごとに、journal に1回。合否を決めるのは `Finish` だけ。
- **答えの読み方:** 状態（404、403）は、1か所（`answers.go`）の、固定した形の全体からだけ読む（形は【推測】のまま。合わなければ「想定外の失敗」で、成功とも、断りとも、「ない」とも読まない）。「ない」の証拠は GET の形だけ。権限の 403 は、権限の文があるときだけ（rate limit の 403 は想定外）。merge の断りは、`-32602` で、`merge_pull_request` を名指しした文と完全に同じで、**result がない**とき（`Reply.HasResult`。P2b の adapter は、封筒に `result` があれば、空でも立てる。error と両方あれば、両方を伝える）。JSON の、安全に関わる欄は、key が一意で、名前が完全に同じであること。`null`、知らない state、ページの続きが分からない、検索が不完全、数が厳密な整数でない、は「確かめられない」。`tools/list` に続き（`nextCursor`）があれば、門は通らない。
- **P1 への依存は、外した**（§10.2 の注）。`internal/e2e` は `internal/preset` を import せず、TOML の書き出しは、雛形のバイト列を引数で受ける（P2b が `preset.Example("github")` を渡す）。
- **代役でないことの確かめ（§3.2）:** 解決した先（symlink を解決した後）が作業ツリーの中（フォルダの同一性で見る）か、op のモックと偽の `docker` の、チェックインされたスクリプトと `SameFile` なら、断る。`internal/testutil` は import しない（スクリプトの相対パスを定数で持ち、`_test.go` が、実際の場所と照らす）。言えるのは「ユーザーが承認したパスと同じ実体で、このリポジトリの代役ではない」まで。
- **参照のファイル（§3.3）:** 整える前に解決し、開いた fd と `SameFile` で結び、作業ツリーの中かは、フォルダの同一性で見る。mode は、ちょうど 0600 か 0400。

## 3.5 呼ぶ順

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

## 3.6 allowlist の外

- `tools/list` の名前の集合が、README §5.2 の 16 tool とちょうど同じ。`merge_pull_request` がない。これが allowlist の外の確かめの本体（一覧に出ない）。
- **呼び出しの試しは、何も変えようのない引数で行う。** 断る仕組みが壊れていたときに、本当に merge されてはいけない（merge は戻せない。後で `merged` を見ても遅い）。
  - 対象: `merge_pull_request` だけ。引数は、§3.4 の定数のリポジトリと、**存在しない PR の番号**。番号は、ハーネスが大きな値（たとえば 900000 台の乱数）を選び、先に `pull_request_read` の `get` で 404 になることを確かめてから使う（404 でなければ、merge を呼ばずに、この試しを「未実施」にして記録する）。この run が PR を作る前（表の 1a。0 の掃き出しと 11 の作成より前。前の回の残りの PR は、まだ掃き出していないので開いていることがあるが、番号が違うので触れない）に行う。
  - **1a が期待どおりに断られたとき（下の合格）だけ、0 より後ろへ進む。** 未実施（`get` が 404 でなかった）と不合格は、どちらも write を1つもせずに止まる（allowlist の外の断りを確かめずに、write に進まない）。
  - 合格は、JSON-RPC の誤りの code `-32602` で、`unknown tool` の文が付くこと【読んだ: 調査メモ §3.3 の記録（v2.3.0 の実測。`-32602 unknown tool "merge_pull_request"`）】。tool の誤り（`isError`。tool が存在して、引数を見た答え）や、ほかの code は**不合格で、その場で止まる**（write を1つもしない。この時点では、まだ何も作っていない。断る仕組みが働いていないので、続けると何が通るか分からない）。
  - **2つ目の試しは行わない。** 除外した tool のうち、成功すると何かを作るもの（ファイルを branch に push する tool など）は、存在しない branch を渡しても、作る tool にとってはまさに作る対象になりうるので、試さない。既にあるものにだけ働く、安全な2つ目の候補は、v2.3.0 の tool の名前を確かめていないので選べない【推測】。そこで2つ目は行わず、`tools/list` の名前の集合がちょうど 16 tool であることに頼る（hub は `X-MCP-Tools` を素通しし、上流が絞る。README §5.2）。

## 3.7 E2E の後の追加の段（S1 で、同じ一時の環境のまま。作ったものの回収の後、hub の後片づけの前）

本物の PAT と、すでに動いている hub を使う。どれも、スクリプトのフラグで1つずつ有効にする（既定は行わない）。承認の回数が増えるものは、フラグの説明にそう書く。

- **置き場所:** 追加の段は、§3.4 の 7 で、§3.5 の呼び出しと、§3.9 の前半（作ったものを閉じて読み直す）を**済ませた後**、§3.9 の後半（hub を止め、一時のフォルダを消す）の**前**に行う。追加の段は read だけを送るので、E2E リポジトリに開いたものを残したまま障害を起こすことはない。動いている hub とコンテナを使って測るもの（下の段と、§4.2 の port の持ち主の観測）は、すべてこの中に置く。後片づけの後には、何も測らない。
- **並び:** (1) port の持ち主の観測（§4.2。`--pause-for-port` で、スクリプトが port を出して、ユーザーの Enter を待つ）→ (2) #52 → (3) #50（upstream を止めるので最後）。`doctor` の起動試験は行わない（J10 = T3）。#30 と #29 は、別の run（下）。
- **#57 と #58 は、E2E のスクリプトに入れない。** 手順書 §6 の手順のまま、E2E の後に、S1 の中で、ユーザーが作る使い捨ての git の repo（リポジトリの外の、`git init` したフォルダ）で行う（§11.1）。そこでは、ふつうの `doctor` が「記録のコンテナ」を出せるので、手順書のとおり、控えた ID と照らしてから消せる（E2E の一時の root は git の repo でなく、いまの `doctor` は動かない）。
- **別の run になるもの:** `--only <組>`（§3.8 の2回目）と #30 は、同じ hub を使わない。新しい一時の root と state home、新しい hub、新しい承認で走る別の run で、スクリプトは、始める前に、この run で何をするか（E2E リポジトリへの write、本物の `op` の承認、本物のコンテナ）をもう一度出して `y` を待つ。その run の fixture（作る issue と PR）は、その run の組が自分で作る（§3.8）。
- **#52（502）:** 1回だけ、read だけの呼び出しの間を 100 秒あける。github-mcp-server v2.3.0 の HTTP server は `ReadHeaderTimeout` だけを持ち、`IdleTimeout` と `ReadTimeout` は 0【推測。外の要約だけによる（v2.3.0 の `pkg/http/server.go` を要約した結果）。手元のソースでも実測でも確かめていない】。Go の `http.Server` は、`IdleTimeout` と `ReadTimeout` が 0 なら idle の接続を切らない【読んだ: `go doc net/http.Server.IdleTimeout`】。hub の 90 秒（`internal/hub/server.go` の `idleConnTimeout`）が先に閉じるので、502 は起きない見込み。100 秒の後の呼び出しが通ることと、その呼び出しの結果の分類（502 でないこと）を記録する。分かるのは、hub が閉じた後の新しい接続の試しが通ることまでで、idle の切断と要求が重なる競合は確かめない（§6.5）。
- **#50（運転中の承認）:** `docker kill` で、hub の upstream のコンテナを止める。コンテナは、hub の記録で選ぶ: `meta.json` の `upstream.container`（コンテナの名前。D50。記録にあるのは名前で、ID ではない【読んだ: `internal/state/records.go` の `MetaUpstream`】）と key から、`docker ps -aq --filter label=mcp-repo-relay.key=<key> --filter name=^<名前>$` で ID を得て、ちょうど1行のときだけ、その ID を `docker kill` に渡す（名前では kill しない。`name` の filter の書き方（完全一致にする正規表現の細部）は【推測】で、P2b の作者が決め、S1 の始めに確かめる）。kill の前に、ユーザーの対話のシェルの `docker context show` と、ハーネスが hub と同じ環境で実行した `docker context show` が同じであることを照らす（違えば、#50 を行わずに未実施で記録する。§3.4 の 2）。hub は upstream の終了で終わり（D26）、RA の次の要求（read だけ）で relay が hub を起動し直す（D64）。承認が1回出て、要求が通ることを見る。`respawns` の行は、記録する（#51 の材料。窓の外の古い行は書き直しで落ちるので、ちょうど1つ増えるとは限らない。手順書の #50）。
- **#30（`upstream.port` の食い違い）:** 別の run（上）で、別の一時の root に `port = 9000` の定義を置く。ready にならず、承認の後に `ready_timeout` で終わる。この run の承認は1回。E2E リポジトリには何も書かない。行うかは S1 の時間で決める。
- **#29（daemon が固まる）:** Docker Desktop を一時停止する。ほかのコンテナにも効くので、ユーザーがその場で決める（既定は行わない）。
