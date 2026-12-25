# 1. op のモック

## 1.1 使い方

テストごとに `opmock.New(t)` で設定を作り、テスト対象のプロセスに環境変数を渡す。PATH の先頭にモックのフォルダが入るので、テスト対象は本番と同じ `op` provider のコードで、名前 `op` を解決する。

```go
m := opmock.New(t)                                       // fixture と呼び出しの記録を t.TempDir() に作る
m.SetSecret("op://Vault/Item/token", "github_pat_dummy") // 参照と値を登録する（値の決まりは §3）
m.SetDelay(300 * time.Millisecond)                       // 承認待ちの遅延（任意）
m.SetGate()                                              // テストが開けるまで承認を待たせる（任意。下の「関門」）
m.SetFail(opmock.FailDenied)                             // 失敗の再現（任意）

// 土台の環境変数は、必要なものだけにする。os.Environ() をそのまま渡さない
base := []string{"PATH=/usr/bin:/bin", "HOME=" + t.TempDir(), "TMPDIR=" + os.Getenv("TMPDIR")}
cmd := exec.Command(hubBinary, args...)
cmd.Env = m.Env(base)                                    // PATH の先頭にモック、OP_MOCK_* を設定
...
if n := len(m.ReadCalls()); n != 1 { ... }               // op read が何回呼ばれたか
```

**本物の `op` に届かせないための決まり**（README §14.1）

開発機の Mac には本物の `op` が入っている（Homebrew なら `/opt/homebrew/bin/op`）。コンテナと CI にはないので、届いてしまう誤りは Mac でしか表に出ず、出たときには本物の承認ダイアログが開く。

- **テストは、`op` を名前で実行する前に、解決先がモックであることを確かめる。**
  - `m.RequireFirstInPath(t, pathList)` は、PATH の値を渡すと、`op` の解決先がこのモックでなければテストを失敗させる。何も実行しない。
  - `opmock.Resolve(pathList)` は、解決先のパスを返すだけの関数。hub が PATH を補った後の値を、`op` を実行せずに調べられる（PATH を補う処理を、実行を伴わない関数にしておくと比べやすい）。
- 土台の環境変数に `os.Environ()` をそのまま使わない。開発者の PATH（本物の `op` があるフォルダを含む）と、関係のない環境変数がテスト対象に渡る。上の例のように、必要なものだけを並べる。
- モックを直接実行するときは `m.Path()`（絶対パス）を使う。`exec.Command("op")` は、テストのプロセスの PATH で名前を解決する。
- relay と hub が PATH に補うフォルダ（`/opt/homebrew/bin`、`/usr/local/bin`）は、**末尾**に足す（README §5.1、§10 の D20）。先頭に足すと、モックより先に本物が見つかる。
- **モックを置かないテストは、末尾に足す決まりでは守れない。** 「`op` が見つからない」場合を確かめるテストなどは、PATH にモックを入れない。そのまま hub が `/opt/homebrew/bin` を補うと、Mac では本物の `op` が見つかる（先頭でも末尾でも同じ）。そのため、補うフォルダは、テストで差し替えられる形で実装する（M3 への要件。README §5.1）。テストは、補うフォルダを空のフォルダなどに差し替えたうえで、テスト対象が使う PATH を `opmock.Resolve` に渡し、**何も見つからないこと**（`ok` が false）を確かめてから実行する。

そのほか

- `SetDelay`、`SetGate`、`SetFail` は、その後に作った `Env` に効く。`SetSecret` と `OpenGate` はすぐに効く（スクリプトが呼び出しのたびにファイルを見るため）。
- **関門（`SetGate` と `OpenGate`）:** 承認待ちの間に何かが起きることを確かめるテストは、遅延（`SetDelay`）の秒数に頼らず、関門を使う（メモ §12.4）。
  - `SetGate()` の後に作った環境では、`op read` は、呼び出しを記録してから（遅延があれば、その後に）、テストが `OpenGate()` を呼ぶまで答えない。答えた後の動き（値を出す、`SetFail` の失敗）は、関門がないときと同じ。ただし、参照の形が正しくない呼び出しは、関門に着く前に失敗する（本物の CLI が、承認を求める前に失敗すると想定しているため）。
  - 関門のテストでは、参照の値を、関門を開ける直前に `SetSecret` で入れるとよい。関門で待たずに先に値を読んだモックは、成功できない（例: `internal/cli/relay_test.go` の `gatedTokenRef`）。
  - テストは、`m.GateWaits()` で `op read` が関門で止まっていることを見て、確かめたい状態（ほかの relay が待っている、relay が終わった、など）を見てから `OpenGate()` を呼ぶ。`GateWaits()` は、閉じた関門に着いて待ち始めた `op read` の数（モックが待ちの中で記録する）。`len(m.ReadCalls())` は呼ばれたことしか示さず、関門を無視するモックでも同じ値になるので、待ちの合図には使わない。一度開けた関門は開いたまま。
  - 関門は、テストの終わりにも開く（`t.Cleanup`）。その直後にテストの一時フォルダが消えて、モックが開いた関門を見落としても、関門のフォルダが消えたことを見て、終了コード 64 で終わる。待ちには上限 `opmock.GateLimit`（2 分）もあり、それまでに開かなければ、`op read` は終了コード 64 で終わる。テストが失敗しても、待っているモックが残り続けない。
  - 使用例: `internal/cli/relay_test.go` の `TestRelayApprovalWait`、`TestRelayEndWhileWaiting`。
- `op` provider をテストのプロセスの中で動かす場合は、`m.Setenv(t)` を使う（`t.Setenv` と同じく、並列のテストでは使えない）。この場合も、実行の前に `m.RequireFirstInPath(t, os.Getenv("PATH"))` で確かめる。
- `opmock.New` は、cwd から上にたどってリポジトリの中のスクリプトを探す。cwd を変える前に呼ぶ。
- fixture と `OP_MOCK_VALUE__*` に入れるのは、テスト用の偽の値だけ（§3）。

## 1.2 対応するコマンドと環境変数

| コマンド | 内容 |
|---|---|
| `op read [-n\|--no-newline] <op://VAULT/ITEM/FIELD>` | 値を stdout に出す |
| `op --version` | 版の番号だけを出す |
| それ以外（`op inject`、`op run` を含む） | 終了コード 64 で失敗する（未対応） |

| 環境変数 | 内容 |
|---|---|
| `OP_MOCK_FIXTURES=<file>` | `op://VAULT/ITEM/FIELD=value` の行を並べたファイル。`<参照>=` で始まる最初の行を使い、行の残りが値になる。ほかの行（コメントや空行）は無視する。値に改行は入れられない |
| `OP_MOCK_VALUE__VAULT__ITEM__FIELD=<value>` | 参照1つ分の値。名前は、参照から `op://` を除き、`/` を `__` に、それ以外の `[A-Za-z0-9_]` でないバイトを `_` に置き換えたもの（ASCII でない1文字は、複数の `_` になる）。fixture より優先する |
| `OP_MOCK_DELAY=<秒>` | `op read` が答える前に待つ（小数も可）。承認ダイアログの代わり |
| `OP_MOCK_GATE=<file>` | 遅延の後（あれば）、`<file>` ができるまで `op read` が答えない（関門。`SetGate`、`OpenGate`）。参照の形が正しくないときは、関門の前に失敗する。0.05 秒ごとに見る。`<file>` のフォルダが消えたら、`op mock:` の行を出して終了コード 64 で終わる |
| `OP_MOCK_GATE_LOG=<file>` | `op read` が閉じた関門に着いて待ち始めたとき、`held` の1行を追記する（1回の呼び出しにつき1行。`m.GateWaits()` が数える） |
| `OP_MOCK_GATE_LIMIT=<秒>` | 関門で待つ上限（1 から 999999 の整数。先頭に 0 を付けない。既定は 120）。過ぎたら `op mock:` の行を出して終了コード 64 で終わる。シェルの秒の数え方（`SECONDS` は整数の秒で、最初の繰り上がりがすぐ来うる）のため、1 秒を足して数える。待ちが上限より短くなることはない。終わるのは上限の後で、どれだけ遅れるかは決めていない（`SECONDS` の分の最大 1 秒に、0.05 秒ごとの確認と、プロセスのスケジュールの分が加わる） |
| `OP_MOCK_FAIL=denied\|timeout\|not_found\|locked` | `op read` を、本物に近いメッセージで失敗させる（遅延と関門の後） |
| `OP_MOCK_CALL_LOG=<file>` | 呼び出しごとに1行を追記する。行は、`op` と引数をタブで区切ったもの。引数の中の `%`、タブ、改行、復帰は `%25`、`%09`、`%0A`、`%0D` と書く（`m.Calls()` が元に戻す）。遅延と関門の前に書く。解決した値は書かない |

`OP_MOCK_DELAY`、`OP_MOCK_GATE`、`OP_MOCK_FAIL` が効くのは `op read` だけ（`op --version` は、遅延も関門も失敗もしない）。関門で待つ間も、遅延と同じく、SIGTERM と SIGINT ではすぐに終わり、出力の pipe を持ったままの子プロセスを残さない（`sleep` を起動してから pid を控えるまでに届いた signal は、控えた後で扱い、その `sleep` も止める）。待ちに使う `sleep` が失敗したら、`op mock:` の行を出して終了コード 64 で終わる。記録（`OP_MOCK_CALL_LOG`、`OP_MOCK_GATE_LOG`）を書けないときも、終了コード 64 で、stderr は `op mock:` の1行だけ。

## 1.3 出力形式と終了コード（想定）

**本物の `op` とは、要点だけを照合した**（2026-12-22。`op` 2.42.0。README §10 の D100。結果は [results/m4.md](results/m4.md) の §5）。

- **想定のとおりだったもの:** 成功の stdout と終了コード 0。失敗（承認の拒否、ない項目、不正な参照。ほかに、ない vault とない欄）の終了コード 1、空の stdout、時刻つきの `[ERROR]` の1行という形。
- **違ったもの:** エラーの文言。承認の拒否、ない項目、不正な参照のどれも、下の表の文と、ちょうどは同じでない。本物の文言は、参照を含みうるので記録しておらず、表とモックの文は、まだ直していない。
- **照合していないもの:** `timeout` と `locked` の行の全部、`op` が残す補助のプロセス、読み取りを待つ時間。

下の表は、照合の前の想定のままで、スクリプトの冒頭とテスト（`opmock_test.go`）にも同じ内容を書いてある。照合の項目は [manual-test.md](manual-test.md) の §1。メッセージは `opmock.Msg*` の定数にあり、hub のテストはそれを参照する（文字列を写さない）。

| 場面 | stdout | stderr | 終了コード |
|---|---|---|---|
| 成功 | 値と改行（`-n` なら改行なし） | なし | 0 |
| 失敗（共通） | なし | `[ERROR] YYYY/MM/DD HH:MM:SS <メッセージ>` の1行 | 1 |
| `denied`（承認を拒否） | | `authorization prompt dismissed, please try again` | 1 |
| `timeout`（承認が時間切れ） | | `authorization timeout` | 1 |
| `not_found`、または登録のない参照 | | `could not read secret '<参照>': "<ITEM>" isn't an item in the "<VAULT>" vault` | 1 |
| `locked`（アプリが lock されている、届かない） | | `connecting to desktop app: read: connection reset, make sure the CLI is correctly installed and Settings > Developer > Integrate with 1Password CLI is enabled in the 1Password app` | 1 |
| 参照の形式が不正 | | `could not read secret '<参照>': invalid secret reference '<参照>': secret references should match op://<vault>/<item>[/<section>]/<field>` | 1 |
| モックの使い方の誤り（未対応のコマンド、`OP_MOCK_*` の値が不正など） | なし | `op mock: <内容>` | 64 |

- `locked` のメッセージは、特に根拠が弱い。「アプリに届かない」ときの文言を当てているだけで、lock 中に本物が何を出すかは分かっていない。
- `denied` と `timeout` のメッセージは、同じ wrapper を使う別のリポジトリの README のトラブルシュート表（README §15）と突き合わせていない（このブランチの作業では、ほかのリポジトリを読めなかった）。M1 で hub のエラー処理を書くときに確かめる。
- hub は、メッセージの文字列で分岐しない（照合で、文言が想定と違うことも分かった）。

## 1.4 モックで確かめられないこと

- TTY のない常駐プロセスから呼んだときに、承認ダイアログが本当に出るか（README §11-4。M4）。→ 出ることを、本物で確かめた（2026-12-23。[results/m4.md](results/m4.md) の §6.4）。
- 複数の参照を続けて `op read` したときに、承認が何回求められるか。`op read` を参照ごとに呼ぶか、`op inject` でまとめるか（README §5.3）の判断材料になるので、[manual-test.md](manual-test.md) の §1 に入れた。M1 で `op read` に決まった（README §10 の D23）ので、いまは `op inject` に切り替える条件の確認になる（承認が複数回なら切り替える）。→ M4 では行わなかった（#12。README §10 の D100）。切り替えるかは未決のまま。
