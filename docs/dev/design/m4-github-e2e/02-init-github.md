# 2. `init github` と `github.toml.example`

## 2.1 何をするか

```
mcp-repo-relay init <preset>
```

- cwd の repo root（`doctor` と同じ `ops.FindRoot`。`--root` は付けない。README §8 の `doctor` と同じ）の `.config/mcp-repo-relay/<preset>.toml.example` を書く。いまのプリセットは `github` だけ。
- **書くのは `.toml.example` だけ。** `<preset>.toml`（参照を書く本物の定義）、`.gitignore`、host の設定は書かない（README §8 の「`.gitignore` への追記を案内する」のとおり。host の設定は J11）。
- 書いた後に、次の手順を stdout に出す: `.toml.example` を `<preset>.toml` に写して参照を書き換えること、`<preset>.toml` を `.gitignore` に足すこと、host の設定は README §5.1 を見ること（2026-12-24 に、英語の README の節の名前での案内に変えた）。
- **`.gitignore` の知らせは、`git` を呼ばない固定の案内にする（第一の案）。** 「`.config/mcp-repo-relay/<preset>.toml` を `.gitignore` に足す（すでに無視されているかは `git check-ignore -v <path>` で確かめられる）」の固定の文を出す。README §8 の「`.gitignore` への追記を案内する」は、この形で満たす（README §8 の `init` の行は「案内する」で、確かめるとは書いていない【読んだ】）。`init` は repo root を見つけるための `git rev-parse` のほかに `git` を呼ばず、偽の `git`（`fakegit` は `rev-parse --show-toplevel` のほかは、必ず終了コード 64 で終わる【読んだ: `internal/testutil/fakegit/fakegit.go`】）を広げずに済む。
  - 採らなかった案（P1 の作者が、README を読んで固定の案内では足りないと考えた場合だけ）: `git check-ignore -q` を、実際の `.toml` のパス（`.toml.example` でなく）で呼び、「無視されている」（終了コード 0）、「無視されていない」（1）、「照会に失敗した」（128 など、それ以外）を分けて1行で出す。照会の失敗は `init` の失敗にしない（書いたものは正しい）。この案を採るなら、fakegit に `check-ignore` の応答を足す変更を P1 に入れる。
- **終わりの条件（運用コマンドの決まり。0、1、2。`internal/ops/ops.go` の `ExitOK`、`ExitError`、`ExitIncomplete`。M3 の §7.6）:**
  - 0: 書いた。または、同じ中身の通常のファイルがすでにある（「already present」の1行。同時に2つの `init` が同じものを書いた場合も、後の方はこれになる）。
  - 1: 何も変えていない誤り。知らないプリセット（知っているプリセットの名前の一覧を添える）、repo root がない、置き場所のフォルダが symlink か、フォルダでない、最終の名前に、違う中身のファイルか、通常のファイルでないもの（symlink を含む）がある。最終の名前の検査は、書く前と、置くとき（下の link が「すでにある」で失敗したとき）の2回で、どちらも、こちらが作った一時のファイルは消してから終わる。
  - 2: 書き始めた後の失敗（一時のファイルの書き込み、`Sync`、`Close`、置くときの「すでにある」以外の失敗）。一時のファイルは消す。消せなければ、そのパスを stderr に出す。作ったフォルダ（`.config` など）は残る（空でも消さない。ほかの道具が同時に使いうるため）と、その旨を出す。
  - 置いた後の失敗（一時の名前を消せない（§2.2 の 5）、書いた後の案内を stdout に書けない）も、ほかの運用コマンドと同じく 2（最終の名前のファイルは書けている、と stderr に出す）。
- **上書きしない。** 違う中身のものがあれば、終了コード 1 で、「消してからもう一度」と案内する（`--force` は足さない。§13 の細部）。
- **予約名を作らない。** `init` が作るのは `<preset>.toml.example` で、`<preset>.toml` は利用者が作る。それでも、プリセットの名前は server 名の形で、予約名（D65）でないものに限る（`docs/design/m2-relay.md` の予約名の節の申し送り）。`preset.Names()` の全部が `state.ValidName` を通り、`state.Reserved` に入らないことをテストで確かめる（§2.4）。

## 2.2 宣言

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
// nothing but git rev-parse --show-toplevel.
func Init(ctx context.Context, o Options, r InitRequest) (code int)
```

- `internal/cli` の `case "init":` が、これを呼ぶ形に変わる（いまは `"init" is not implemented yet`）。
- **書き方（途中で止まっても、部分のファイルを最終の名前に残さない。repo root の外には書かない）:** 守れるのは、この2つまで。書き込み先のフォルダ（`.config/mcp-repo-relay`）の中の名前（一時の名前と最終の名前）は、`Link` まで名前で参照し直すので、そのフォルダに書ける別のプロセスが同時に名前を差し替えることには負ける。**書き込み先のフォルダは、利用者だけが書けるものとして信頼する前提**で、それ以上は言わない。
  1. repo root を `os.OpenRoot` で開き、以後の操作は、すべてその `*os.Root` の上で、root からの相対のパスで行う（`os.Root` は、root の外に出る名前の解決を断る【読んだ: `go doc os.Root`。`dev` コンテナの Go 1.26.11】）。`Lstat` の後に親のフォルダが symlink に差し替えられても、root の外には書かない。
  2. **親を1段ずつ開いて固定する:** `.config` を `Root.Lstat` で確かめ（symlink とフォルダでないものは断る。なければ `Root.Mkdir`（0755）で作り、「すでにある」ならもう一度 `Lstat`。同時の `init` のため）、`Root.OpenRoot(".config")` で開き、開いたフォルダの `Stat` が `Lstat` と同じフォルダ（`os.SameFile`）であることを見る。同じことを、その開いた `.config` の上で `mcp-repo-relay` について行う。以後は、最後に開いたフォルダ（descriptor）の上でだけ書く（`os.Root` は root の中を指す symlink をたどる【読んだ: 同】ので、名前でなく、開いたフォルダで固定する）。
  3. その開いたフォルダに、一時の名前（`.<preset>.toml.example.tmp-<乱数>`）のファイルを `O_CREATE|O_EXCL|O_WRONLY`、0644 で作り（コミットするファイルなので、ふつうの mode）、中身を書き、`Sync` して `Close` する。**`Close` が失敗したら、置かずに** 一時の名前を消し、2。
  4. `Root.Link(一時の名前, 最終の名前)` で置く（hard link は、最終の名前がすでにあれば「すでにある」で失敗し、上書きしない。素の rename は、すでにあるファイルを黙って置き換えるので使わない）【読んだ: `go doc os.Root.Link`。上書きしないことは `link(2)` の決まりで、Go の文書には書かれていない。P1 で、すでにある通常のファイルと symlink に対して確かめる】。
  5. 一時の名前を消す（成功でも失敗でも）。**link が成功した後に、一時の名前を消せなかったときは 2**（最終の名前は正しく書けている、と、残った一時の名前のパスを stderr に出す）。
  - 「すでにある」で失敗したとき（と、書く前の検査で最終の名前があったとき）は、最終の名前を **symlink をたどらずに開き**（`O_NOFOLLOW`。開いた fd の上で通常のファイルであることを見る）、その fd から読んだ中身が同じなら 0、そうでなければ 1（§2.1）。symlink は、指す先の中身が同じでも 1。
  - `os.Root` と link のどちらかが、ある環境で使えないと分かったら（たとえば link を許さないファイルシステム）、`O_EXCL` で最終の名前に直接書く形に替える案を、P1 の作者が理由とともに出す（そのときは、途中で止まると部分のファイルが残ることを、案内に書く）。

**注: 実装の後に分かったこと（2026-12-16。PR #88。§2.1、§2.2、§2.4 への注）。**

- **§2.2 の「`os.Root` の中で `O_NOFOLLOW`」は、そのとおりには書けなかった。** `Root.OpenFile` は、`O_NOFOLLOW` を渡しても、root の中の symlink をたどる【実測: PR #88 のテスト `TestRootOpenFollowsLinks`。Linux の `dev` コンテナと macOS で同じ結果。パスで `O_NOFOLLOW` を付けて開くと `ELOOP` で断られる】。darwin の標準の `syscall` には、公開された `Openat` がない。`golang.org/x/sys` は、直接 import しない（`docs/design/m2-owner-check.md` の libproc の決めと同じ: 標準の `syscall` だけ。`go.mod` は変えていない）。実装の形: 親は、開いた親からの相対で `Lstat`、なければ作り、開き、`os.SameFile` で固定する。最終の名前は、固定したフォルダで `Lstat` し、通常のファイルのときだけ、**パスで `O_NOFOLLOW|O_NONBLOCK` を付けて開き**（`internal/state` の `OpenPrivate` と同じ形）、開いた fd が通常のファイルで、`Lstat` の結果と `SameFile` であることを確かめる。symlink は、指す先の中身が同じでも 1（契約は保っている）。
- **終了コードの不変条件（§2.1 を、こう読み替える。オーケストレーターの決め）: 1 は、この実行が何も変えていないときだけ。** フォルダか、一時のファイルを1つでも作った後は、断るときも 2 で、作ったフォルダの名前を出す。だから、§2.1 の「置くとき（link が『すでにある』で失敗したとき）に、違う中身があれば 1」と、§2.4 の同じ場面は、**2** になる（一時のファイルを作った後のため。フォルダを先に作っておいた、書く前の検査での違う中身は、1 のまま）。親のフォルダの `Mkdir` の失敗は 2（書こうとして失敗した）。既にある親を、見られない、開けないときは、何も変えていなければ 1。断りの文は3種類に分かれる: 既にあるものがプリセットのファイルでない（消す案内を出すのは、これだけ）、見ている間に変わった、見られなかった（誤りの分類だけ）。
- **0 を言う前の見直し:** 置いた後、出すパス（root から、名前でたどった最終の名前）が、置いたファイルと同じもの（`SameFile`）であることを見る。違えば 2。これは、気づくための確かめで、場所の保証ではない。
- **守る範囲（オーケストレーターの決め）:** `init` が守る相手は、動かない状態（前からある symlink、FIFO、違う中身のファイル。リポジトリの中身は信頼しない）と、協力する同時の `init`。**同じユーザーの別のプロセスが、実行の最中に、フォルダやファイルを差し替えることには、備えない**（README §10 の D33 の線と同じ向き）。そのとき、`init` の書き込みは、**開いたフォルダからの相対**で行われる（`os.Root` が固定するのは、フォルダという物で、場所ではない。フォルダがリポジトリの外へ動かされれば、書き込みも一緒に動く）。上書きはしない。置けていないと気づけたら、0 を言わない。「リポジトリの外に書かない」と言い切るのは、実行の間、リポジトリが動かない場合。Linux では、消して作り直したフォルダが古い inode を引き継いで、`SameFile` の固定をすり抜けうる（同じ範囲の限り）。
- **`.gitignore` の案内:** 固定の文で、`git` を呼ばない（第一の案のまま）。`git check-ignore` は、リポジトリの root で実行する、と書いてある（案内の文と、雛形の注釈）。知らないプリセットの誤りの文は、渡された引数を写さない固定の文。
- **分かっている限り（運用コマンドの全部に共通。候補として §16 の注）:** 出力先の pipe が閉じていると、終了コード 2 でなく、SIGPIPE で終わりうる（ファイルは置かれている）。`ops.FindRoot` の誤りの文は `--root` を勧めるが、`init` と `doctor` に `--root` はない。

## 2.3 `github.toml.example` の中身

- もとは README §5.2 の `github.toml` の例（digest、`args = ["http"]`、`port = 8082`、`ready_path`、`Authorization`、16 tool の `X-MCP-Tools`、注釈の `X-MCP-Readonly`）。`internal/config/testdata/valid/docker-github.toml` と同じ形。
- 参照は README §5.2 と同じ placeholder（`op://<VAULT>/<ITEM>/<FIELD>`）にする。この形は `secret.OpProvider.Check` を通る（`validOpRef` は `op://` の後の部分が3つか4つで、どれも空でないことと、制御文字がないことしか見ない。引用符や `\` は断らない【読んだ: `internal/secret/op.go` の `validOpRef`】）。写したまま書き換えずに使うと、本物の `op` に placeholder が渡る。そのときに承認のダイアログが先に出るかは分からない【推測】。S1 で測り、扱いは J11 の (b)。
- 注釈は英語（コードのコメントと同じ扱い）。slapex から移す注釈（§7.3）: 除外した tool の方針（`merge_pull_request`、ファイルの中身を branch に push する tool、`create_release`、`actions_run_trigger`、repository、branch protection、secrets、org の設定）。PAT の権限（README §14.4 の推奨。Checks は fine-grained PAT で選べないこと、Contents は Read までにすること（D103）、Actions: write を付けないこと）。read-only は `X-MCP-Readonly` のヘッダで行うこと（slapex の `GITHUB_READ_ONLY=1` は起動のときの上限で、ヘッダと混ぜると tool が黙って減る。README §11-1）。`X-MCP-Toolsets` を書かないこと。
- PAT の推奨の権限は、S1 の結果（J7）で変わりうる。変われば P7 で雛形と README を同時に直す。

## 2.4 テスト（(A)）

- `preset.Example("github")` を `config` で読むと、placeholder のまま通る（形の検査だけ。`op` は動かさない）。
- `X-MCP-Tools` の値が、README §5.2 の 16 tool と、並びまで同じ（README を `../../README.ja.md` から読んで、code block の行と照らす。文書とずれたら落ちる）。`X-MCP-Toolsets` がない。
- `Init`: 新しく書く、同じ中身なら 0、違う中身なら 1 で何も変えない、最終の名前が symlink なら（指す先の中身が同じでも）1、置き場所のフォルダが symlink なら 1、知らないプリセットは 1 と一覧、repo root がないと 1。書いた後に一時の名前のファイルが残らない。link の直前に、同じ名前のファイル（同じ中身と違う中身）を置く口（テスト用の差し込み）で、0 と 1 になり、置いた側のファイルが変わらない。書き込みの失敗の口で 2 になり、最終の名前にファイルがない。案内の文は固定の文で、`git` は `rev-parse` のほかに呼ばれない（呼べば fakegit が 64 で終わるので、偽の `git` を変えずに、結果の違いとして見える）。`git` は偽の `git`（`fakegit`。CLAUDE.md の決まり）。
- `preset.Names()` のすべてが `state.ValidName` を通り、`state.Reserved` に入らない（§2.1）。
- 書いた `.toml.example` は relay から server として読まれない（`<name>.toml` だけを読む。`doctor` の「server 名でない `.toml`」にも当たらない拡張子）ことを、`doctor` のテストで1つ確かめる。
