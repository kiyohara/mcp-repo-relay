# 3. config（TOML）

parser は **`github.com/BurntSushi/toml` v1.6.0**。`go-toml/v2` v2.4.3 と同じ入力で比べた【実測】。どちらも外部の依存がなく、引用符つきのキー（`"X-MCP-Tools"`）の大文字小文字を保ち、キーと table の重複を構文エラーにする。BurntSushi を選ぶ理由は、型の誤りの扱いを自前にする下の形で、必要なもの（構文エラーの行番号）が `ParseError.Position` で足りること。

**parser の文言は、利用者に見せない。** BurntSushi のエラー文言は、引用符を付け忘れた値の先頭を含む（`T = QwErTyUiOpAsDfGh123456` で 16 文字が出る。数字だけの長い値と日付の形の値は全体が出る）【レビューの実測】。誤って貼られた raw token に引用符がない、という場面がこれに当たる。そこで、次の形にする。

1. `map[string]any` に decode する（型を指定しないので、型の誤りは parser からは出ない）。
2. エラーなら、`ParseError.Position.Line` だけを使い、問題を1件、`<file>:<line>: invalid TOML syntax` として返す。`ParseError.Message`、`ErrorWithPosition()`、`LastKey`、`Error()` は出さない。上の入力はどれも `ParseError` になり、行番号が取れる【実測】。`ParseError` でないエラーが返った場合も、同じ文言を行番号なし（`Line` は 0）で返し、parser の文言は出さない。`*Error` は parser のエラーを包まない（`errors.Unwrap` も `errors.As` も届かない。A のテストが固定している）。
   - 行番号は「parser が返す行」で、書いた行と合わないことがある【第1波の実測。PR #8】: 閉じていない複数行の文字列は、ファイルの最後の行になる。`"\`（引用符、バックスラッシュ、そこでファイルが終わる）は `Line` が 0 で、同じ形が3行目にあると2行目と報告される。どれも値は出ない。
3. 成功したら、map を自前でたどり、未知のキー、型（string、integer、配列、table）、§3.1 の検証を行って、問題をすべて集める。文言に値を入れない。

A は、次の種類の壊れた入力（値は作り物。本物の token の形と長さにしない）を fixture にし、どれも問題が1件で、行番号が parser の返す行と合うことと、エラーの全文に、値の 4 文字以上の部分列がどれも現れないことを確かめる。

- 引用符のない値: 英字と数字の並び、`github_pat_` で始まる値、16進の並び（**40 桁にはしない**。`docs/test-doubles.md` §3。A は 32 桁にした）、数字で始まる値、数字だけの長い値、日付の形、base64 の形（`+`、`/`、`=` を含む）
- `true` や `false` に続く裸の文字（`trueXXXX`）、配列の中の裸の値、inline table の中の裸の値
- 閉じていない文字列（basic、literal、複数行）、引用符の後ろのごみ
- キーの重複、table の重複、`=` のない行、キーだけの行
- NUL、不正な UTF-8、UTF-16 の BOM（A は、ファイルではなくテストの中のバイト列にした）

このうちいくつかで、parser の文言には値の一部か全体が出る【レビューの実測: 24 通りがどれも `ParseError` で、行番号が取れた】。A の 23 の入力では 8 種類だった（`ParseError.Error()` で測った【第1波の実測。PR #8】。前の版の「少なくとも 10 種類」は誤り）。

## 3.1 キー

| キー | 型 | 既定値 | 検証 |
|---|---|---|---|
| `upstream.kind` | string | 必須 | `"docker"` か `"exec"` |
| `upstream.image` | string | docker で必須 | exec では書けない。空でない。空白（Unicode の区分。`unicode.IsSpace`）なし、`-` で始まらない。NUL なし（D35。`m1-config-followup`、PR #19）。ほかの制御文字は見ない |
| `upstream.command` | string | exec で必須 | docker では書けない。空でない。`/` のない名前（PATH で探す）か絶対パス。相対パスは書けない（J3）。NUL なし（D35） |
| `upstream.args` | string の配列 | `[]`（書かなければ `Args` は nil） | `${port}` だけ使える。`[[upstream.args]]`（table の配列）は、要素ごとに型の誤り。要素に NUL なし（D35） |
| `upstream.port` | integer | docker で必須 | コンテナの中の listen port（1〜65535）。exec では書けない |
| `upstream.path` | string | `"/mcp"` | `/` で始まる。`?`、`#`、空白、制御文字なし（空白と制御文字は Unicode の区分。`unicode.IsSpace`、`unicode.IsControl`）。**`%` なし**（D36。`m1-config-followup`、PR #19。下の注）。`//` は通る |
| `upstream.ready_path` | string | なし | 同上。あれば `GET` が 200 で ready。なければ `path` への `GET` に HTTP の応答が返れば ready |
| `upstream.ready_timeout` | string（duration） | `"30s"` | 1s〜5m |
| `secrets.<NAME>` | string | - | NAME は `[A-Za-z_][A-Za-z0-9_]*`。値は `op://` か `env:` で始まる。どこからも参照されない secret はエラー |
| `inject.headers.<Name>` | string | - | Name は HTTP の token。大文字小文字を無視して重複なし。下の予約名は書けない。値の固定の部分は `CheckHeaderValue` を通す |
| `inject.env.<NAME>` | string | - | NAME は `[A-Za-z_][A-Za-z0-9_]*`。値に NUL なし。docker では `PATH`、`HOME`、`DOCKER_` で始まる名前は書けない（J3、§5.2）。exec では `PATH` も書けるが、子に渡す前に空と相対の要素を除く（D38。§2.1） |
| `lifecycle.idle_timeout` | string（duration） | `"30m"` | 正の値。M1 は読むだけ |

- 未知のキーと table はエラー。型は厳密に見る（`"X-MCP-Readonly" = true` はエラーで、`"true"` と書くよう案内する）。
- `upstream.kind` が不明かないときは、kind に依る検査（必須のキー、他方の kind のキー、docker の `[inject.env]` の名前、exec の `${port}`）を飛ばし、値の形だけを見る（A の実装）。
- **キーの名前は、secret として扱わない**（U5。ユーザーの決定、2026-11-30）。エラーの文言には、未知のキー、`[secrets]` の名前、検査に落ちた名前が出る（キーがないと、どこが誤りか分からない）。`=` の左に token を書いた場合も同じで、裸の token の形の名前は、ヘッダ名としても環境変数の名前としても検証を通る（`[inject.env]` の名前は、docker では `-e NAME` でコマンドライン引数に出る）。この挙動を受け入れ、README §7 に明記する（§10.2）。A のテスト（`TestTokenWrittenAsKeyName`）が、いまの挙動を固定している。
- **値に raw の token を直接書くのは、誤った使い方**（U6。ユーザーの決定、2026-11-30）。`[inject.headers]`、`[inject.env]` の値と `args` に直接書いた token は検証を通る（`config` は、ほかの文字列と区別できない）。hub 自身の出力（ログ、エラー）には、これらの値（token を書きうる値。範囲は §4.2 の冒頭）を出さない（`image`、`command`、`path` などは出してよい）が、upstream の子の出力を伏せる `Redactor` は、解決した secret しか知らないので、直接書いた token は伏せない。伏せる対象は広げない。README §7 に明記する（§10.2）。
- **`image`、`command`、`args` の NUL は、config の検証で断る**（D35。オーケストレーターの判断、2026-11-30）。理由: NUL を含む引数は exec で必ず失敗する。起動のとき（secret の解決と承認ダイアログの後）ではなく、config を読んだときに、場所（キー）つきで知らせる（fail-loud。§4.1 の「承認ダイアログより前に、直せる誤りをすべて出す」）。`[inject.env]` の値の「NUL なし」と同じ形。A の最初の実装（PR #8）は通していた（PR #8 のレビューが確かめた）。**A の後追いの小さな PR `m1-config-followup`（PR #19）で実装済み**（§9.3 の A）。
- **`path` と `ready_path` の `%` は、config の検証で断る**（D36。オーケストレーターの判断、2026-11-30。PR #19 で実装済み）。理由: `%` を書いた人が percent-encoding を意図したかどうか（`%2F` を `/` の escape として送るか、`%` という文字として `%252F` で送るか）を決めていない。hub の転送（D）は、`UpstreamPath` を書かれたとおりの文字列として `URL.Path` に入れ、`RawPath` を空にする（escape 前のパスとして扱う。`%` は送るときに `%25` になる）。決める前に通すと、意図と違うパスを黙って叩きうる。percent-encoding が要る upstream が出てきたら、そのとき意味を決めて緩める。GitHub のプリセットは `%` を使わない。G は、`path` と `ready_path` をそのまま渡すだけでよい（escape しない）。
  - 経緯: 決めた時点（第1波の main）では、`%` の読み方が2か所で食い違っていた。ready の確認（C）は、`http://127.0.0.1:<port>` の後ろに `ReadyPath` をつないで URL として parse し（`%` を escape として読む）、parse できない値（`/x%zz`）は `StageSpawn`、`/a%20b` は `/a%20b` のまま送っていた。`ready_path` がないときは `path` が ready の確認にも使われるので、`%` を含む `path` は、転送先と ready の確認先が別のパスになった。D41（PR #18）で、ready の確認の URL を `url.URL{Scheme, Host, Path}` で組み立てる形に変え、転送と同じ escape になったので、この食い違いは消えた。D36 は、上の理由（意味を決めていない）で残す（PR #20 のレビュー）。
- **`config.Template` に `fmt.Formatter` や `slog.LogValuer` は足さない**（M1。オーケストレーターの判断、2026-11-30）。理由: U6（直接書いた token は誤った使い方として明記し、守る対象を広げない）と同じ線。守りは、「`Template` などをログやエラーに渡さない」決まり（§4.2）と、G、H、I の漏れのテストで行う。レビューで漏れが見つかったら見直す。`Template.String()` の doc comment は、`m1-config-followup`（PR #19）が §2.2 のとおり「ログとエラーに出さない」に直した。
- 予約名（`[inject.headers]` に書けない。大文字小文字を無視）: `Host`、`Content-Length`、`Content-Type`、`Content-Encoding`、`Accept`、`Accept-Encoding`、`Expect`、`Last-Event-ID`、`Connection`、`Transfer-Encoding`、`Upgrade`、`TE`、`Trailer`、`Keep-Alive`、`Proxy-` で始まるもの、`Mcp-` で始まるもの、`X-Relay-Error`。クライアントか hub が決めるヘッダなので、注入と混ぜない（§6）。`Accept-Encoding` を注入すると、圧縮された応答が relay に届く。
- placeholder は `${secrets.<NAME>}` と `${port}` だけ。`$$` は `$` 1文字。それ以外の `${...}` と、閉じていない `${` はエラー。後ろが `{` でも `$` でもない単独の `$` は、そのままの文字。展開は1回だけで、展開後の値をもう一度走査しない。未定義の secret を指す placeholder はエラー。

| 場所 | `${secrets.X}` | `${port}` |
|---|---|---|
| `inject.headers` の値 | 可 | 不可 |
| `inject.env` の値 | 可 | 可 |
| `upstream.args` | 不可（コマンドライン引数に secret を出さない。README §7） | 可 |

- `${port}` は「upstream が listen すべき port」。exec では hub が選んだ port、docker では `upstream.port` の値。exec で `args` にも `inject.env` にも `${port}` がなければエラー（upstream に port を伝える手段がない）。
- エラーメッセージ（英語）: 問題をすべて並べる。形は `<file>: <key>: <message>`（構文エラーは `<file>:<line>: invalid TOML syntax`）。**値は出さない。** `[secrets]` の値が参照の形でないときも、値を出さずに「`op://` か `env:` の参照を書く」と案内する。

## 3.2 例

```toml
# GitHub のプリセット（M4 の github.toml.example の元）
[upstream]
kind       = "docker"
image      = "ghcr.io/github/github-mcp-server@sha256:f8ee4dedc7d5c8cb32854ab91cc92a31c55a8a5510708cf8742e9f9427588ca6" # v2.3.0（D13）
args       = ["http"]     # 絞り込みのフラグや env は付けない
port       = 8082
ready_path = "/.well-known/oauth-protected-resource"

[secrets]
GITHUB_TOKEN = "op://<VAULT>/<ITEM>/<FIELD>"

[inject.headers]
"Authorization" = "Bearer ${secrets.GITHUB_TOKEN}"
"X-MCP-Tools"   = "list_pull_requests,search_pull_requests,pull_request_read,create_pull_request,update_pull_request,issue_read,list_issues,search_issues,issue_write,add_issue_comment,add_reply_to_pull_request_comment,pull_request_review_write,add_comment_to_pending_review,actions_get,actions_list,get_job_logs"
# "X-MCP-Readonly" = "true"
# X-MCP-Toolsets は書かない（X-MCP-Tools との和集合になる。調査メモ §3.3）

# exec の例（[upstream] だけ）
# kind    = "exec"
# command = "github-mcp-server"
# args    = ["http", "--listen-host", "127.0.0.1", "--port", "${port}"]
```

## 3.3 README §5.2 から変える点（J3）

| 変更 | 理由 |
|---|---|
| `upstream.command` を足す | exec の実行ファイル。§5.2 の例にはなかった |
| `${port}` を足す（`args` と `inject.env`） | §5.2 が「M1 で決める」とした、port を渡す書式。フラグの名前を hub が知らなくて済む |
| `upstream.ready_path`、`ready_timeout` を足す | ready 判定の URL は upstream ごとに違う（GitHub は well-known。調査メモ §1） |
| `path` に既定値 `"/mcp"` | 省略できるようにする |
| 未知のキー、kind に合わないキー、使われない secret をエラーにする | fail-loud。打ち間違いを黙って無視しない |
| `inject.env` で `${secrets.X}` と `${port}` を使える、と明記する | §5.2 の注記（secret を env で渡す upstream 用）を仕様にする |
| `docker_args`（§11-8 の案）は入れない | ローカルの Docker Desktop では不要の見込み（M4 で確かめる）。`-v` や `--network host` を config から足せる口は、後から足せるが、消しにくい |
