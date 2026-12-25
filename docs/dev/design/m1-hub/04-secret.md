# 4. secret の解決

| 観点 | `op read` を参照ごとに直列で（**採用**、J2） | `op inject` で一括 |
|---|---|---|
| 承認ダイアログ | 1回の見込み【推測】。本物では未実測（`docs/manual-test.md` の #12） | 1プロセスなので1回【推測】 |
| 失敗の切り分け | 失敗した呼び出し = 失敗した参照。文言を読まずに特定できる | 全体が失敗する。どの参照かは stderr の文言を読まないと分からない |
| 値の受け渡し | stdout が値そのもの（`--no-newline`） | 出力から値を切り出す。値に改行や区切りがあると壊れるので、工夫が要る |
| モック | 対応済み（正常、遅延、4種の失敗、呼び出しの記録） | 未対応。足すと M4 の照合項目も増える |

- GitHub のプリセットは secret が1つなので、どちらでも差が出ない。**切り替える条件:** M4 の #12 で、続けて読むと承認が複数回になると分かったら `op inject` にする。`Provider.Resolve` が参照をまとめて受けるので、変わるのは `OpProvider` の中とモックだけ。
- 呼び方: `<op の絶対パス> read --no-newline <ref>`。stdin は `/dev/null`。環境は `OpProvider.Env`（`hub.Run` は、§2.1 の `env` をそのまま渡す）。stdout は 64 KiB、stderr は 4 KiB まで。
- 参照の形: `op://` で始まり、`/` で区切った空でない要素が3つか4つ、制御文字なし。`env:<NAME>` の NAME は `[A-Za-z_][A-Za-z0-9_]*` で、`EnvProvider.Env` から読む。
- timeout: 解決の全体で `SecretTimeout`（既定 90s。`hub.Run` が `ctx` に期限を付けて `Resolve` に渡す）。切れたら（取り消しでも）`op` の process group に SIGTERM。group の残りには、`KillGrace`（2s）の後か、`op` 本体が終わって出力を持つものがいなくなった時点の早いほうで、SIGKILL を送る。
  - **signal は B が自前で group に送る**（PR #10）。前の版の【実測: `cmd.Cancel` と `WaitDelay` で…】の仕組みは、猶予の後の kill が `Process.Kill`（`op` 本体だけ）で、§9.3 の「SIGKILL も group に」を満たせない。
  - SIGKILL の前に、group への signal 0 で残りを確かめる（ESRCH なら送らない）。group に member がいる間は id が使い回されないので、別のプロセスに届きうるのは、確かめてから送るまでの間と、group の外のものが pipe を持って `Wait` が戻らない間に group が先に空になった場合だけ（U3。§11.2）。
  - `op` 本体が SIGTERM ですぐ終わっても、TERM を無視して pipe を持たない子は、`op` が終わった時点で SIGKILL を受ける（猶予の残りはない。オーケストレーターの判断、2026-11-30。レビューの案 A）。**成功の経路（`ctx` が終わる前に `op` が終わった）では、group に何も送らない**（本物の `op` が補助のプロセスを残す作りかを確かめていない。M4。§11.2）。
  - `cmd.WaitDelay` は `KillGrace` + 1s（据え置き。オーケストレーターの判断、2026-11-30。縮める案は M4 で本物の `op` の所要を見てから）。group の外で出力を持つものがいるときだけ、これに当たる。
  - **期限切れから `Resolve` が戻るまでの最悪は、約 2×`KillGrace` + 1s**（既定で +5s。PR #10）。M2 の relay が hub の ready（health）を待つ時間は、docker の `image inspect`（最大 10s。§5）+ `SecretTimeout` + 2×`KillGrace` + 1s + `ready_timeout` より長くする（README §6.2 の例の 120 秒では余裕がない。§10.2）。起動に失敗した hub が終わるまで待つなら、後始末の上限（exec は `StopGrace` + 10s、docker は `StopGrace` + 30s。D37）も足す。

## 4.1 順番と、失敗の分類

**承認ダイアログより前に、直せる誤りをすべて出す。** そのために:

- `Resolver.Check` が、解決の前に全部の参照を見る。`EnvProvider.Check` は、変数が未設定か空なら `KindNotSet` を返す（環境を読むだけで、何も実行しない）。これで、`env:` の未設定は `op` を呼ぶ前に分かる。
- `hub.Run` は、`NewResolver(envProvider, opProvider)` の順で渡す。`Resolve` は `env` を先に、次に `op` を、それぞれ名前順に解決する。同じ参照は1回だけ。最初の失敗で止める（承認を続けて求めない）。
- `hub.Run` が `op` を探すのは、`SchemeOf` が `"op"` を返す参照が1つでもあるときだけ。見つからなければ `PhasePrecondition`（`OpProvider` は `Check` のために、`Path` が空のまま登録してよい。`Resolve` には進まない）。

失敗の分類は、起動の成否、`ctx` の状態、終了コード、出力の形だけで決める。**`op` の文言で分岐しない。**

| 状況 | Kind | 分かる時点 | hub の Phase |
|---|---|---|---|
| 参照の形が違う / scheme の Provider がない | `InvalidRef` / `UnsupportedScheme` | `Check` | Config |
| `env:` の変数が未設定か空 | `NotSet` | `Check` | Precondition |
| 実行ファイルを起動できない | `Unavailable` | `Resolve` | Precondition |
| 期限切れ / hub の停止 | `Timeout` / `Canceled` | `Resolve` | Secrets / （取り消しなので nil で戻る） |
| 終了コードが 0 でない（拒否、時間切れ、参照なし、lock のどれも） | `Failed`（`ExitCode` と `Detail`） | `Resolve` | Secrets |
| 終了コード 0 で、stdout が空か上限超え | `InvalidValue` | `Resolve` | Secrets |

- `Detail` は stderr の最後の1行を、制御文字を空白に置き換えて 300 文字に切ったもの。表示専用。テストは `Kind` と `ExitCode == 1` を見て、`Detail` は `opmock.Msg*` を含むことだけを確かめる（モックの使い方の誤りは終了コード 64 なので、ここで見つかる）。同じ wrapper を使う別のリポジトリのトラブルシュート表との突き合わせは、このリポジトリからは読めないので M4 に残す。
- **`Detail` は `Error()` に入らない**（§9.2 の「子の出力をエラーの文言に入れない」のとおり。`Detail` は伏せられない）。そのため、**`hub.Run`（G）は、`errors.As` で `*secret.Error` を取り出し、`Kind == KindFailed` なら、error のレベルで1行出す**（属性は、secret の名前、終了コード、`Detail`。名前は G に任せる。`Ref` は別の属性にしない。§4.2）。そのあと `PhaseSecrets` で返す。この行は、下の `ctx` の確認の後に出す（止められた結果の失敗では出さない。PR #17）。CLI の既定のレベル（§7）で利用者に見える（PR #10）。**`Detail` に形の正しい `op://` の参照が出うることは受け入れる**（D39。オーケストレーターの判断、2026-11-30。PR #17 のレビュー）: op のモックの not found の文言も、本物の `op` の文言（`docs/manual-test.md` の #7）も参照を引用する。参照は secret ではなく、`Error()` も同じ参照を出す。`Detail` を作るのは `OpProvider` の `KindFailed` だけで、`op` は `Check` を通った参照でしか起動しないので、`env:` の名前や値、貼り間違えた token が `Detail` に入る経路はない。`Detail` は `op` の出力で伏せられない（失敗したときには値が分からない）が、表示専用の値として、この1行にだけ出す（§9.2）。
- **`Kind` は、`op` が終わった時点の結果で決まる。** `ctx` が終わる前に `op` が終わっていれば、`ctx` がその後に取り消されても `KindFailed` などになる。そのため、`hub.Run` は、`PhaseSecrets` に振る前に `Run` の `ctx`（`SecretTimeout` を付ける前のもの）を先に見て、終わっていれば取り消しとして扱う（表の「nil で戻る」。PR #10）。

## 4.2 secret を出さないための作りと、受け持ち

**hub 自身が書くもの（ログ、エラー、hub が返す応答）に出す値の範囲**（このメモの中の正本。オーケストレーターの判断、2026-11-30。PR #16 のレビューの案 A）。§2.4、§3.1、§7、§9.2 と、README §7 に写す文面（§10.2）は、この定義に従う。

- **出さない**（token を書きうる、または含みうる値）: `[inject.headers]` と `[inject.env]` の値（原文も、展開した後も）、`args` の各要素（原文も、展開した後も）、解決した secret、`env:` の参照の名前、upstream が決められるバイト列（D34）。形の誤った参照も出さない（貼り間違えた token でありうる。下の表）。
- **出してよい**: `image`、`command`（解決したパス）、`path`、`ready_path`、port、timeout の値、コンテナの名前、キーの名前（U5）、形の正しい `op://` の参照（secret のエラーと `Detail`。§4.1）、件数。`image` や `command` に token を書く使い方は想定しない。
- 出してよいものを出さない実装（PR #18 の F は image もログに出さない。G は `command` をエラーに入れない）は、この決まりに反しない。H の案内文の「`docker pull <image>` を実行する」は、そのまま（§7）。

| 決まり | 受け持つ package |
|---|---|
| `Value` は値を関数の中に持つ。string の field だと、非公開の field として入れ子になったときに `%v` で値が出る。関数ならアドレスしか出ない【実測】 | `secret` |
| `Reveal()` を呼ぶのは、`hub.Run` の中の関数1つだけ（G の実装は `lookup.all`。注入するヘッダと `[inject.env]` の展開の両方に使う。展開後のヘッダの値は1回だけ作って `CheckHeaderValue` を通し、`Inject` の closure の中にだけ持つ。前の版の「2か所」と効果は同じ。PR #17） | `hub.Run` |
| `Reveal()` した後の値を持つもの（`ExecSpec`、`DockerSpec`、`Env`、注入するヘッダ）を、ログ、エラー、`%v` に入れない（§2.4）。`[]string` のままだと `%+v` で値が出る【レビューの実測】ので、`upstream.Env` は表示で名前だけにする【実測】 | `upstream`、`hub` |
| upstream の出力は、`Redactor.Writer` を通してからログに書く。`hub.Run` が `red.Writer(ログへ書く writer)` を作って `Options.Output` に渡し、`Upstream.Stop` が戻った後に `Close` する。同時の書き込みは、両側で防ぐ（§2.4）: `upstream` は stdout と stderr に同じ writer を渡して `Done` の後は書かず、`Redactor.Writer` は同時の `Write` に耐える | `hub.Run`（つなぐ）、`upstream`（書き方）、`secret`（行に組み立てて伏せる） |
| エラーには、secret の名前、参照、ヘッダ名だけを入れる。**参照は、形の正しい `op://` だけ**: 形の誤った参照と、`env:` の参照は、エラーのどの `Kind` にも写さない（`env:` の後ろに token を貼り間違えると、変数の名前の形として通るため。オーケストレーターの判断、2026-11-30。PR #10。前の版の「参照を入れてよい」を `env:` について狭めた）。`Error.Ref` は生のまま持つので、`Ref` を別の属性としてログに出さず、`*secret.Error` を `%#v` で出さない | 全部（`Ref` の扱いは `hub.Run`） |
| `*config.Config`、`config.Pair`、`config.Template`、`[]config.Template` を、ログ、エラー、`%v`、`%#v` に渡さない（値に token が直接書かれていることがある。U6）。`Template.String()` もログに出さない。個々の欄を出すときは、この節の冒頭の「出してよい」に当たるものだけ（`Kind`、`Image`、`Command`、`Port`、`Path`、`ReadyPath`、timeout、secret の名前、ヘッダ名、env の名前、件数。PR #8） | `hub.Run`、CLI |
| **upstream が決められるバイト列（応答の中身、upstream が送ったヘッダ、それを引用する Go のエラーの文言 `err.Error()`）を、hub 自身が書くもの（ログ、エラー、hub の応答）に出さない。`Redactor` には頼らない**（D34。§6.3） | `hub`（Server、`hub.Run`）、CLI |
| 展開後のヘッダの値を `config.CheckHeaderValue` に通す。だめなら `PhaseSecrets`（切り詰めない） | `hub.Run` |
| 引数に secret を出さない（`args` での `${secrets.X}` を断る、docker は `-e NAME`） | `config`、`upstream` |
| **`Redactor` に渡すのは、解決した secret（`Resolver.Resolve` の値）だけ。** 展開した後の注入ヘッダの値や環境変数の値は入れない（U6。ユーザーの決定、2026-11-30。PR #9 のレビューと D の PR の本文は G に「入れる」よう申し送ったが、採らない。`X-MCP-Tools` の tool 名なども伏せられて、ログが読みにくくなるため）。config に直接書いた token は伏せられないので、誤った使い方として README §7 に書く | `hub.Run` |

**漏れのテスト**（ログの全文と、エラーの文字列の全文に、ダミーの token のどの部分列（8 文字以上）も現れないこと）は、成功の経路だけでなく、失敗の経路にも置く。

| PR | 置くテスト |
|---|---|
| A | §3 の壊れた入力と、raw token を `[secrets]` や `[inject.headers]` に直接書いた入力（構文は正しい）で、エラーに値が出ない（済み） |
| B | `Value` を fmt の各 verb、slog（text と JSON）、`encoding/json` で出す。`op` の失敗、時間切れのエラー。`Redactor.Writer` に、値の途中で切れた書き込みを渡す。`env:` の後ろの token の形の名前（済み） |
| C、F | `Env` に token を入れて、spawn の失敗、ready の時間切れ、ready の前の終了、運転中の終了を起こす |
| D | `Inject` が token を入れた状態で、正常、502、503、404 を起こす。upstream が、受け取った `Authorization` を壊れた応答に入れて返す（生の TCP。`TestBrokenResponses`）（済み） |
| G、H | 完了条件のテスト（成功）と、secret の解決の失敗、upstream の起動の失敗。**検証を通る config の、ヘッダの値と `args` にダミーの token を直接書いた場合**（`Redactor` は知らない値なので、防げるのは「出さない」だけ。PR #8） |
| I | hub のプロセス（CLI）を相手に、upstream の役が idle の接続に余分なバイト列（ダミーの token 入り）を書き、hub の stderr に出ないこと（D34。§8） |
