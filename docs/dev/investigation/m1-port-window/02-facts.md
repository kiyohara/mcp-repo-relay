# 2. 窓の事実（確かめ済みのもの）

出どころ:
- PR #31 のレビューのコメント（2つ）
- そのレビュー役のメモ（PR #32 のコメントの「別の窓（upstream が port を手放してから、hub が気づくまで）の確認」）
- `progress.md` の §1 の「M1 の残り」の行

この調査でも、同じ場面を自分の PoC で作り直した（§4 の A0 の行）。

**起動のとき（exec）【既知、この調査でも再現】**

- hub は `PickLoopbackPort` で port を選んで閉じ、子に渡す（`internal/upstream/upstream.go` の `PickLoopbackPort`、`internal/hub/run.go` の 6.）。
- 子が bind する前に、ほかのプロセスがその port を取って ready の確認に答えると、hub は ready になる。`waitReadyWith` の成功の条件は「応答があり、その時点で子がまだ生きている」だけ。
- ready の後の要求は、注入したヘッダつきで相手に届き、相手の応答がクライアントに返る。子が bind に失敗して終わると、hub は `PhaseRuntime`（終了コード 3）で止まる。
- `ready_path` が空なら、どの status でも ready。
- 外の相手が使えるのは、主に次の2つ。
  - 起動の遅い upstream（約 400 ms 後に bind）。
  - 子の起動の前に port を取れた場合。
- 速い upstream でも安全とは言えない。**同じ場面が、子の起動の ms 単位の差で入れ替わる**【レビュー実測】。
  - 同じコードで、`go test` から動かすと Linux の S2 は 0/10（起動の失敗 10）。テスト用バイナリを bind mount の上から実行すると 10/10、×50 で 49/50 で漏れた。
  - このときの子の起動から listen までは、中央値 3.2 ms（`go test`）と 4.0 ms（bind mount の上）だった。同じ回どうしの比較。注1 の 2.2 ms は別の回の測定。
  - 「速い upstream では、多くは起動の失敗になる」は崩れやすい。
- port は `args` に出るので、他のユーザーから見える（この Mac の `ps` で見えた。PR #31 のレビュー役の実測）。

**運転中・終了のとき（exec）【既知、この調査でも再現】**

- hub が転送をやめるのは、子の終了を検知した後だけ（`cmd.Wait` が戻り、`Done` が閉じた後。`internal/hub/server.go` の入口の確認と `DialContext`）。
- 窓の長さ:
  - 子が listener を閉じてすぐ終わる: 数 ms。
  - 孫が出力の pipe を持って残る: 約 500 ms（`WaitDelay`）。
  - 子が listener を閉じて生き続ける: 上限なし（hub は気づけない）。
  - hub 自身が止める: 窓なし（`Drain` が先）。

**docker【既知、読んだだけ】**

- hub は `docker port` で port を知り、`docker run` の CLI の終了で終わりに気づく。
- 本物の Docker で、host の port を誰がいつ持つかは確かめていない（M4。`progress.md` §4）。

**この調査で足した事実（github-mcp-server v2.3.0）**

- `HTTP server listening` のログを、`ListenAndServe` を呼ぶ**前**に出す（`pkg/http/server.go` の `RunHTTPServer`）。bind に失敗しても、この行は出る【読んだ】。
- `--listen-host` を省くと `:port`（全インターフェイス）に bind する【読んだ】。
- SIGTERM で止まるとき、`http.Server.Shutdown` を通る。listener を先に閉じ、接続の終わりを最大 5 秒待つ【読んだ】。
  - hub 以外が SIGTERM を送ると（利用者、OS）、最大 5 秒の R3 の形になる【推測】。
  - hub 自身が止めるときは `Drain` が先なので当たらない。
