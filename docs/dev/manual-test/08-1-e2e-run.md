# 8. E2E（`scripts/manual/e2e/run.sh`。S1）

**2026-12-22、23 に、ユーザーが行った（結果は [results/m4.md](../results/m4.md) の §6）。** 下の文は、その前に書いたもの。フラグと端末の行は、PR #91（P2b）の `scripts/manual/e2e/run.sh` と `internal/e2e`、`internal/e2e/harness` の、`fe7ebba` の時点のもの（PR #91 は、2026-12-22 に、同じ中身で main に入った。後で名前や振る舞いが変わったら、この節を直す）。E2E の設計は、設計メモ §3。

## 8.0 最初の本物の run で起きそうなこと（起きやすい順）

PR #91 の本文の「Where the first real run may break」による。どれも推測で、まだ誰も見ていない。「止めて、渡す」は §8.6 のとおり。

| # | 起きること | 何が見えるか | 何をするか |
|---|---|---|---|
| 1 | 本物の server の答えの形が、偽物と違う（tool の一覧、404 の文、検索、Actions の答え） | ふつうは書く前に止まる。行は、止まった所で違う。**行 1（tool の一覧）:** `row 1 (tools/list): did not pass (...)` と `missing tool:` などの行、または `row 1 (tools/list): the answer could not be read (or it has a next page)`。**行 1a（merge の試し）:** `row 1a (allowlist probe): <passed でない語>`。1 か 1a が通らなければ、続けて `rows 1 and 1a did not pass: nothing is written`。**形の段（行 2〜5）:** `the read-only stage did not pass: nothing is written (no settling, no sweep, no group)` | 止めて、渡す。この run は、何も書いていない。端末の内容そのものは、PR やコメントに貼らない |
| 2 | hub の socket のパスが、Mac の上限（103 バイト）を超える | `y` の前の説明と、始めの `e2e: temporary folder for the socket: /tmp/mrr-e2e-...` | 何もしない（ハーネスが `/tmp/mrr-e2e-*`（0700）に切り替える。後片づけで消える）。失敗ではない |
| 3 | Docker の context の違いで、image が見つからない（ハーネスは `DOCKER_*` の変数なしの、HOME の Docker の設定で動く） | 書く前に止まる。`docker image inspect of the image of the preset did not end with 0, with the Docker settings of your HOME (no DOCKER_* variable): ...` | 止めて、渡す。`DOCKER_*` の変数を外した端末で `docker context show` と `docker image inspect --format '{{.Id}}' <image>` を見て（§7.1 の U5）、2つだけを添える: context が、image を pull した端末のものと同じか（同じ / 違う）、image があるか（ある / ない）。**context の名前は渡さない**（ユーザー名を含みうる） |
| 4 | 1Password の承認が遅れる、断られる、出ない | `e2e: approve the 1Password prompt now` の後、進まないか、relay A が起動しない（`relay A did not start: ...`） | 書き込みはない（承認は、読みより前）。secret の解決は 90 秒の枠。`initialize` には期限がないので、固まったら Ctrl-C（§8.7）。何秒で何が出たかを書き留める（§1 の #6 の材料）。止めて、渡す |
| 5 | 形の段は通ったが、最初の作成の後の、同一性の読みが合わない（形の段は、同一性とページ分けを確かめない） | `row 6 (create the issue): the item is not one of this run ...`（PR なら `rows 11 and 12 (create and label the pull request): ...`）。run は止まり、終わりの回収が、その番号をもう一度読んで閉じようとする。それでも確かめられなかったときだけ、`NOT RECOVERED:` の一覧が出る。続く `the run made an item and could not confirm it by reading it again: ...` の行は、一覧の全体に付くので、どの番号のことかは示さない | 止めて、渡す |
| 6 | 要求に答えがない（期限の 120 秒を過ぎた。または、その前に答えが失われた: relay が終わった、relay の出力を読めなかった、など） | 10 秒を過ぎると `e2e: waiting for the answer to <何> (it is given up after 2m0s)`（`<何>` は tool の名前。method があれば、空白と method が続く。tool の一覧なら `tools/list`）。期限が来ると `no answer to <何> within 2m0s: taken as no answer`、ほかの理由なら `no answer to <何>: <固定の誤り>`。run は、決まった境目（次の行や、次の組に進む前）で止まり、回収へ進む。もう始まっていた操作、掃き出し、回収は、その中の呼び出しを、まだ続けることがある（止まるときの行は `a request got no answer within 2m0s: the run stops (the recovery goes on)` か `a request got no answer: the run stops (the recovery goes on)`。作成の答えがなかったときなど、run がもう止まっていれば、この行は出ない）。答えがなかったものに write があれば、終わりに `a write got no answer: ...` と一覧（送っていないと分かっている要求は、出ない） | 止めて、渡す。その run は成功にならない（`FAIL: request-without-answer`）。**例外は、追加の段の要求（§8.3 の 3）:** 答えがなくても、run の判定も終了コードも変わらず、その段の結果だけが `failed` か `not-run` になる（§8.4） |
| 7 | `initialize`、server からの要求、relay の終わり方が、偽物と違う（PR #91 の本文の 6） | 別のプロトコルの版なら、relay の起動で止まる（`relay A did not start: ...`）。呼び出しの途中で、やりとりの封筒（JSON-RPC）として読めない行が来れば、6 と同じく「答えがない」として止まる。封筒は読めて、tool の結果の形が読めなければ、想定外の失敗（`unexpected`）になる | 止めて、渡す。起動で止まったなら、書き込みはない |
| 8 | 作成の答えが読めず、印の検索も、ちょうど1件を見つけられない（**`verdict: stopped` でも、番号の分からない issue か PR が、GitHub に残っていることがある**） | `row 6 (create the issue): the result of the creation is not known: the marker did not find exactly one item`（PR なら `rows 11 and 12 (create and label the pull request): ...`）。**`NOT RECOVERED:` も `a write got no answer: ...` も、出ないことがある** | 止めて、渡す。出た行がこれだけでも、片づいたと考えない |

**Known limit（計画したが、入っていないもの。PR #91 の本文の Known limits にもある）:** E2E リポジトリに、終わった workflow の run が1つもないと、`actions` の組のうち、終わった run を要る呼び出し（run、job、log、artifact）は、`not-run`（理由 `precondition`）と記録されて終わる。設計メモ §3.5 は、PR を作った後に `actions` の組をやり直すと書くが、ハーネスは、やり直さない。それだけでは run は失敗にならず、行わなかった行は完了に数えない（J12）。終わった run は、もうあるので、ふつうは当たらない見込み。当たったら、E2E リポジトリの workflow が1回終わった後に `--only actions` を行うかを、オーケストレーターと決める（`--only actions` も掃き出しを行う。§8.2）。

## 8.1 決まり

- **実行するのはユーザー本人だけ**（J2）。エージェントは実行しない。
- **コマンドは、どれも、作業する checkout の root（`scripts/` のあるフォルダ）で、`scripts/manual/e2e/run.sh` と打つ。** `run.sh` だけでは、zsh の PATH にないので動かない（下の文で `run.sh` と書くのは、このスクリプトの名前）。
- **端末から実行し、出力をファイルや pipe に向けない。** `run.sh` は、`--help`（`-h`）を除き、stdin、stdout、stderr の3つが全部端末でなければ、何もビルドせずに 1 で終わる（`run it from a terminal: stdout is not one (do not redirect or pipe it)` など）。server の答えと、relay と 1Password の診断が、端末にだけ出るようにするため。
- `run.sh` を実行すると、何をするかの一覧（`This run:`。渡したフラグで行が変わる。§8.2 の終わりの表）を出して `y` を待つ。`y` の後は、【本物の op】【E2E への write】【本物のコンテナ】【外向きを止めない】（`--resolve-only` と `--help` を除く。`--shapes-only` は E2E リポジトリを読むだけで、書かない）。送る token は、参照のファイルの E2E 用の PAT だけ。PR を merge しない（表の 1a が、いま無いと確かめた番号の PR の merge を1回だけ試し、断られることを見る）。`main` と `e2e-fixture` は変えない（PAT に Contents: write がない）。
- **run が始まるたびに、新しい一時の state home と、新しい hub が立つ。** 始まらない起動（`--resolve-only`、`--help`、`y` のほかの答え、始める前の検査で断られたもの）のほかは、起動ごとに承認のダイアログが1回出る見込み（`--kill-upstream` では、もう1回。relay A が終わったか、relay A との接続が使えなくなって、回収のために新しい relay を起動したときも、出うる）【推測。何回出るかは、S1 で測るものの1つ】。
- **書き込みを出しうる全部のモード**（全体、`--only`、`--sweep-only`、`--sweep-run`、`--settle`、`--settle-none`）で、先に、表の 1、1a と、2〜5 の読みだけの段（形の段）を通す。通らなければ、決着も掃き出しも組も行わずに止まる（何も書かない）。「通る」は、1 と 1a が合格し、全部の要求に答えがあり、2〜5 の読みに想定外の失敗（`unexpected`。形が合わないものを含む）がないこと。権限で断られた読み（403）、読むものがなくて行わなかった読み、artifact の download への答え（どんな答えでも）は、write を止めない（記録には残る）。
- 起動のたびに（`--help` と、フラグや端末の検査で断られたときを除く）、`dev` コンテナで、tag つきの vet と lint、darwin のテスト用バイナリ（`bin/e2e/harness.test`）と `bin/mcp-repo-relay` のビルドを行う（数分かかりうる【推測】）。
- **呼び出しごとの期限は 120 秒**（10 秒を過ぎると、何を待っているかの1行が出る）。答えのない要求が1つでもあれば（期限切れに限らない）、run は、次の境目で止まり、回収へ進む（§8.0 の 6。追加の段の要求は例外で、回収はもう済んでいて、その段の結果だけに出る。§8.4）。
- **期限のない待ちは2つ**（どちらも 1Password の承認を待つ）: 各 relay の起動（`initialize`）と、`--kill-upstream` の後の `tools/list`。固まったら Ctrl-C で抜ける（§8.7）。**例外は、回収のための新しい relay の起動:** 1回目の Ctrl-C では、この待ちは終わらない。2回目は run の全体をすぐに終わらせ、作ったものが開いたまま残りうる（§8.7 の 2）。
- **始まった run ごとに（`--shapes-only` も）、一時のフォルダのパスを、組にして控える:** 始めに出る `temporary folder: <パス>` と、出れば `temporary folder for the socket: <パス>` の、1つか2つ。だいたいの開始の時刻も添える。異常な終わりの後に、どのフォルダがどの run のものかを示すのは、この控えだけ（§8.7）。**控えは、自分だけが見る所に置く**（パスは、PR にも、オーケストレーターにも渡さない）。
- **同時に2つ走らせない。** ハーネスは lock を1つ取るが、その lock が防ぐのは、同じ Mac の、同じ `TMPDIR` の run どうしだけ。別の Mac や、`TMPDIR` の違う端末の run は、ユーザーが、走らせないことで守る。
- **`bin/e2e-records/` のフォルダを、消さない、動かさない、書き換えない。** 掃き出しと決着は、起動のたびに、ここの記録の全部を読む（設計メモ §3.9）。1つのフォルダは、その run が作ったものだけでなく、前の run のものの回収と決着の行も持つので、1つでも抜けると、ほかの記録が指す相手がなくなる。S1 の `run.sh` は、全部同じ checkout から実行する。
- **E2E の PR に、手で review を書かない。** 回収は、その PR に pending の review があれば消す（テストのものかは、確かめない）。
- 端末の行の頭は、`run.sh` の行が `e2e-run: `、ハーネスの行が `e2e: `（下では、この頭を省いて書く）。relay の stderr、hub の行、`e2e: [terminal only, not recorded] ...` のかたまりは、端末にだけ出る。端末の内容を、PR やコメントに貼らない（参照や `op` の文が出うる）。

## 8.2 フラグ（PR #91 の本文の一覧）

| フラグ | 意味 |
|---|---|
| `--op-ref-file <path>` | 必須。参照のファイル（§7.1 の U3）。ハーネスに渡るのはパスだけ |
| `--help`、`-h` | フラグを出して終わる。端末の検査の前に答える。何もビルドせず、何も実行しない |
| `--resolve-only` | `This run:` の一覧と `y` の問いの**前**に終わる。門（1、1a）も形の段も走らない。一緒に渡したほかのフラグの組が正しいかは、一部しか見ない（下の「フラグの組」）。`dev` コンテナで、vet、lint、テスト用バイナリと relay のビルドを行い、テスト用バイナリを resolve の形で実行する（`op` と `docker` の解決、参照のファイル、relay のバイナリを確かめる）。2つの絶対パスを出して 0 で終わる。Docker が動かすのは `dev` コンテナだけ（端末の PATH の `docker` で）。本物の `op`、upstream のコンテナ、GitHub は使わない |
| `--shapes-only` | 表の 1、1a と、2〜5 の読みだけ（形の段）。何も書かない |
| `--only <組>` | `read`、`actions`、`issue`、`pr`、`review`（`review` は `pr` も行う）。くり返してよいが、同じ組を2回渡さない。先に形の段、その後に掃き出し、その後に組。`--only read` と `--only actions` は何も作らないが、**掃き出しは行う**（前の run が残したものに書く） |
| `--sweep-only` | 1、1a、形の段、掃き出し（表の 0）。前の run が残したものを閉じる（書く。作らない）。1〜5 が通ったときだけ。掃き出しの後は、そのまま終わりの回収へ進む |
| `--sweep-run <run id>` | 終わりの行のないその run を、**今回の掃き出しに限って**「終わった」とみなす（動いていないことを問われる）。記録に終わりの行は足さない。掃き出しは、その run だけでなく、残り全部を見る。くり返してよいが、同じ run id を2回渡さない。`--sweep-only` を含む。オーケストレーターの指示があるときだけ使う（§8.6） |
| `--settle <run id> <issue\|pr> <number>` | その run の、番号の分からない作成は `<number>` だった、と決着する。その後に掃き出し。`--sweep-only` を含む。オーケストレーターの指示があるときだけ使う（§8.6） |
| `--settle-none <run id> <issue\|pr>` | その run の、番号の分からない作成は、作られなかった、と決着する。その後に掃き出し。`--sweep-only` を含む。**以後、その作成を印で探さなくなる。** オーケストレーターの指示があるときだけ使う（§8.6） |
| `--keep` | ふつうに終わっても、一時のフォルダを消さない |
| `--pause-for-port` | 追加の段: upstream のコンテナを出して、Enter を待つ（`docker port`、`lsof`） |
| `--wait-idle` | 追加の段: 100 秒、要求を送らず、その後に `tools/list`（#52。期限は 120 秒。答えがなければ、続く `--kill-upstream` は行わない） |
| `--kill-upstream` | 追加の段: upstream のコンテナを `docker kill` し、その後に `tools/list`（#50。承認が、もう1回出る見込み。出たかを記録するが、#50 の合格の条件ではない。この `tools/list` には期限がない） |

- run id は、印 `[mcp-repo-relay-e2e run <UTC の時刻>-<乱数>]` の `run ` と `]` の間（例: `20261216T120000Z-0a1b2c3d`）。
- **フラグの組**（`internal/e2e/harness/plan.go` の `ParsePlan`）:
  - `--shapes-only` は、`--sweep-only`（`--sweep-run`、`--settle`、`--settle-none` に含まれる形も）、`--only`、追加の段の3つと、一緒に渡さない。
  - `--sweep-only`（含まれる形も）は、`--only`、追加の段の3つと、一緒に渡さない。
  - `--settle` と `--settle-none` は、合わせて1つまで。`--sweep-run` とは一緒に渡してよい。
  - `--only` の同じ組、`--sweep-run` の同じ run id を、2回渡さない。
  - 形の悪い引数と、2つ目の `--settle`／`--settle-none` は、`run.sh` が、始めに `e2e-run: ...` の行で断る（`--resolve-only` でも）。ほかの正しくない組は、`y` などの問いの後に、ハーネスが `e2e: the flags of the run are not ones the harness takes, or do not go together` で断る（relay も `op` も起動しない）。`--kill-upstream` を渡していると、断られる前に、`run.sh` が `docker context show` を1回実行する。
- **問いの順:** (1) `op` と `docker` のパス（下の表の後の問い）→ (2) `--sweep-run` ごとの、その run が動いていないことの確かめ → (3) 決着の確かめ。どれも `y` のほかの答えなら、始めずに終わる。
- **run の中の順:** 門（1、1a）→ 形の段（`read` と `actions` の2つの組。行 2〜5）→ 決着 → 掃き出し → 書く組（`issue`、`pr`、`review`）→ 回収 → 追加の段 → 承認の数の問い → 後片づけ。読むだけの2つの組は、どのフラグでも、いつも両方が、掃き出しの前に走る。掃き出しの後に、もう一度は走らない（`--only read` でも `--only actions` でも、違いは出ない）。

**`y` の前に出る `This run:` の一覧。** 渡したフラグで行が変わる。`y` を打つ前に、下の表の「出るとき」と照らし、思っていた run と違えば `y` を打たない。`y` のほかの答えを打って Enter を押せば、`e2e-run: not confirmed; the run did not start (the real op, the upstream container and GitHub were not used)` を出して 1 で終わる（`dev` コンテナでのビルドは済んでいる）。Ctrl-D で閉じると、この行なしに終わる（run は始まっていない）。

| 出るとき | 行の始まり（端末では、途中で折り返す） | 意味 |
|---|---|---|
| いつも | `reads the E2E repository (kiyohara/mcp-repo-relay-e2e), and tries one merge of a pull` | E2E リポジトリを読む。いま無いと確かめた番号の PR の merge を1回試し、断られることを見る（表の 1a） |
| `--shapes-only` | `--shapes-only: ends after these reads; it creates, changes and closes nothing` | 読むだけで終わる |
| `--shapes-only` のほか | `then writes to it: closes what earlier runs of this working tree left open (the sweep:` | 掃き出し（ラベルを付けて閉じる。merge しない） |
| 組 `issue` | `creates one issue with the label e2e, comments on it and edits it, and closes it` | issue を1つ作って閉じる |
| 組 `pr`、`review` | `creates one pull request (e2e-fixture to main), puts the label e2e on it, edits it, and` | PR を1つ作って閉じる（merge しない） |
| 組 `review` | `reviews that pull request: a submitted review with a comment and a reply, and a pending` | その PR に review を付ける（pending の review は消す） |
| 掃き出しだけの run、`--only read`、`--only actions` | `creates nothing` | 何も作らない（掃き出しは閉じる） |
| `--shapes-only` のほか | `writes nothing when tools/list or that merge is not as expected, when a read before the` | write に進まない条件と、write を止めない読み（§8.1） |
| いつも | `runs the 1Password CLI above: approve its dialog when the run asks (one per hub)` | 本物の `op` |
| いつも | `runs a real container of the github-mcp-server image with the Docker CLI above (one per` | 本物のコンテナ。終わりに止める |
| `--pause-for-port` | `--pause-for-port: after the calls, when nothing is left to recover, shows the upstream` | 追加の段 |
| `--wait-idle` | `--wait-idle: after the calls, when nothing is left to recover, waits 100 s and sends` | 追加の段 |
| `--kill-upstream` | `--kill-upstream: after the calls, when nothing is left to recover, kills the upstream` | 追加の段。承認が、もう1回出る見込み（§8.3 の 3） |
| いつも | `gives up a request that gets no answer within 120 s. The waits for your 1Password approval` | 期限と、期限のない待ち（`--kill-upstream` なら2つ、なければ relay の起動だけ）。続けて `One start is different: the new relay that the recovery starts when relay A has ended or` で、Ctrl-C の例外（§8.7） |
| いつも | `makes its temporary folder in <TMPDIR> (mrr-e2e-*) and, when the socket path of the` | 一時のフォルダ。続きは、`--keep` なら `--keep: they are kept at the end`、なければ `they are removed at the end, unless a check of the cleanup fails` |

- フラグなしの全体の run では、組は全部（`issue`、`pr`、`review` の3行が出る）。`--sweep-run`、`--settle`、`--settle-none` は、掃き出しだけの run。
- この一覧の後の最初の問いは `Are these the 1Password CLI and the Docker CLI that you approve for this run? [y/N]`。`--sweep-run` と決着の問いは、その後に続く（上の「問いの順」）。

## 8.3 順: `--resolve-only` → `--shapes-only` → 全体

1. **パスの下見。** `scripts/manual/e2e/run.sh --resolve-only --op-ref-file <参照のファイル>`
   - 合格: `The run would use (resolved with the PATH that the relay completes; the resolution ran neither):` の後に `op:` と `docker:` の絶対パスが出て、`e2e-run: --resolve-only: the checks, the builds and the resolution ran. The dev container ran`、`with the docker of your PATH; the real op, the upstream container and GitHub were not used.`、`A run shows these paths again and asks.` の3行で終わる（終了コード 0）。2つのパスが、自分の 1Password CLI と Docker の CLI であることを見る（違えば止める）。この結果は後の起動に引き継がれない（どの起動も、もう一度見せて `y` を待つ）。
   - `op, docker, the reference file or the relay binary did not pass the checks (see above)` で終わったら、**何も変えずに（参照のファイルも、その権限も）止めて、その上の固定の行を渡す（§8.6）。直すのも、やり直すのも、オーケストレーターの指示があってから。** 参照のファイルの段なら `the reference file is not usable: <語>` で、語は `open`（ないか、symlink）、`not-regular`、`owner`、`mode`（0600 か 0400 でない）、`resolve`、`inside-worktree`、`read`、`not-one-line`、`form`（`op://` の参照の形でない）のどれか（`internal/e2e/reffile.go`）。
2. **【本物の op】【本物のコンテナ】【外向きを止めない】形の照らし（最初の本物の run。何も書かない）。** relay A と hub、本物のコンテナ、E2E のハーネスによる `op` と承認が、ここで初めて動く。E2E リポジトリは読むだけ。`scripts/manual/e2e/run.sh --shapes-only --op-ref-file <参照のファイル>`
   - `y` の後、始めに出る一時のフォルダのパスを、組にして控える（§8.1）。`approve the 1Password prompt now` が出たら承認する。終わりに、見たダイアログの数を聞かれたら、数を打つ。
   - 合格（見込み）: `row 1 (tools/list): passed`、`row 1a (allowlist probe): passed`、`the read-only stage checked: the tool list, the probe, and the forms of rows 2 to 5 (the first page of each list and search)`、`not checked before the first creation: the identity of an item (...), and the next page of a list or a search`、`--shapes-only: the read-only stage passed; the run ends before any write`、`cleanup: the hub is stopped and the temporary folders are removed`、`verdict: success (record: <記録のフォルダ>)`、`e2e-run: the test binary ended with 0`。記録の `run.txt` に `note identity-not-checked` と `note paging-not-checked` の行が入る（形の段が確かめないもの。失敗ではない）。
   - **それ以外なら、全体の run（3）に進まない。止めて、渡す（§8.6）。** 合わなかった行は、オーケストレーターが `summary.tsv` で読む。**何かを直した後（形を直した版、PAT の権限）は、オーケストレーターの指示で、全体の run の前に、この `--shapes-only` をやり直し、合格を見てから 3 へ進む（やり直しも合格しなければ、また止めて、渡す）。**`--shapes-only: the read-only stage passed; ...` が出ていても、`verdict:` が `success` でないことがある（write を止めない 403 や、artifact の download の行。§8.1）。そのときも、先に渡す。
   - 形の段が見ないもの（端末の `not checked ...` の行と、PR #91 の本文）: issue と PR の同一性の欄（リポジトリ、PR の head と base）と、2ページ目より後の一覧。同一性の欄は、全体の run の最初の作成で（残りものがあれば掃き出しで）、一覧の2ページ目は掃き出しで、初めて読まれる（合わなければ、run は止まる。§8.6）。検索は、2ページ目を読まない: 結果が1ページで完結していなければ、読めない答えとして扱う（`internal/e2e/answers.go`）。
3. **【本物の op】【E2E への write】【本物のコンテナ】【外向きを止めない】最初の全体の run（記録の型の1回目）。** `scripts/manual/e2e/run.sh --op-ref-file <参照のファイル> --pause-for-port --wait-idle --kill-upstream`
   - `--kill-upstream` を付けると、`y` の後に、`run.sh` が自分のシェルの環境で `docker context show` を1回実行する（本物の Docker の CLI。コンテナは動かさない）。ハーネスは、hub の環境の context と照らし、違えば kill しない。
   - 始めに `temporary folder: <パス>`（と、短い socket の置き場所を使うときは `temporary folder for the socket: <パス>`）が出る。**この1つか2つのパスを、run ごとに組にして控える**（§8.1）。前の run の一時のフォルダが残っていれば、その一覧も出る（§8.7）。
   - `approve the 1Password prompt now` の後: #13 と #16 を見てから承認する（§1 の「M4（2026-12-16）」の箇条）。
   - 形の段（2 と同じ行が、もう一度出る）の後に、掃き出し、issue、PR、review の組、回収が続く。作成の行は `row 6: created <issue と番号>`、`row 11: created <PR と番号>`。**前の run のものを片づけられなければ、何も作らずに止まる。** 形は2つ: 掃き出しそのものが止まった（`sweep: may not close ... (<理由の語>); nothing was closed after it` の後に `the sweep stopped at the items above`）か、掃き出しは終わりまで進んだが、回収を確かめられなかったものがある（`the sweep could not confirm the recovery of an item: the run stops before it creates anything (the recovery goes on)`）。どちらも、終わりの回収がうまくいっても、その run は成功にならず、追加の段も走らない（§8.6）。止まる前の候補は、もう変わっていることがある（理由の語が `record-write` か `recovery-unverified` のとき。後のほうは、その item を閉じた後にも出る）。
   - **追加の段が走る条件**（`internal/e2e/harness/extras.go` の `ExtrasAllowed`）: 門（1、1a）が通り、run が止まらず（形の段、決着、掃き出し、同一性の確かめで止まらない）、中断も、答えのない要求もなく、未回収がない。そうでなければ、追加の段を頼んだ run では `the extra stage does not run: the run did not pass, stopped, was interrupted, got no answer to a request, or left an item unrecovered` が出て、頼んだ段は全部 `not-run` と記録される。組の行の `permission-403` や `unexpected` は、それだけでは追加の段を止めない（コードを読んだだけで、実際の run では見ていない）。追加の段が `not-run` になったときに、#32、#50、#52 をどの run で測り直すか（`--only` の run に追加の段のフラグを付けるか、全体の run をもう1回行うか）は、まだ決まっていない。そのときは、オーケストレーターに伝える。
   - 追加の段（作ったものの回収の後、hub の後片づけの前。この順）:
     - `--pause-for-port: the upstream container is <名前>. In another terminal, run` の後、2つ目の端末で、出た2つのコマンド（`docker port <名前> 8082/tcp`、`lsof -nP -iTCP:<that port> -sTCP:LISTEN`。`<that port>` は、1つ目で出た port に置き換える）を実行し、COMMAND、PID と、USER の種類（`self` = 自分、`root`、`other` = ほか。**ユーザー名は書かない**）を §3 の #32 の 4 の行に書く。`Press Enter when done:` で Enter。`--pause-for-port: the container of the hub could not be read; not run` が出たら、することはない（待たずに次の段へ進む）。#32 の 4 に「測れなかった」と、この固定の行を書き、オーケストレーターに伝える。
     - `--wait-idle: no request for 100 s (#52)` の後、100 秒待つ。**#52 の合格は、`--wait-idle: tools/list after the wait: answered (<ms> ms)` の全体の形（`answered` のすぐ後に、時間の括弧）と、記録の `extra wait-idle passed` の両方。** `answered with an error (<誤りの種類>) (<ms> ms)` と `no answer (...)` は不合格で、その固定の語を #52 の実測の欄に書く。この `tools/list` の期限は 120 秒で、1回目の Ctrl-C でもやめる。中断でなく、答えがなければ、続く `--kill-upstream` は何も kill せずに `--kill-upstream: not run: a request of the extra stage before it got no answer` で `not-run` になる（#50 は未実施）。
     - `--kill-upstream: killed <ID>`、`--kill-upstream: the hub ended (<ms> ms after the kill)`、`--kill-upstream: approve the 1Password prompt now (the relay starts the hub again; no deadline, Ctrl-C gives it up)` の3行の後、承認する（この後の `tools/list` には期限がない。承認が出ずに固まったら Ctrl-C）。**#50 の合格は、`--kill-upstream: tools/list after the kill: answered (<ms> ms)` の全体の形、`--kill-upstream: a new hub runs (see the files respawns and hub.log in the state folder <パス>, on your screen only, before you answer the next question: the cleanup may remove the folder)`（パスを読めなければ、`<パス>` の所が `of the hub` になる。そのときは、始めに控えた一時のフォルダの中を見る。次の箇条）、記録の `extra kill-upstream passed` の3つがそろうこと。** 実際に承認のダイアログがもう1回出たかは、ハーネスには分からないので、別に、自分で見たとおりに書く（出た / 出なかった。出なくても、#50 の結果の語は変えない）。`not run: ...` の行（docker の context が違う、hub とコンテナが読めない、id と名前と key の label が全部合うコンテナがちょうど1つでない）なら、#50 は未実施で、その固定の語を書く。`docker kill did not end with 0 (or within its deadline)`、`the hub did not end within 10s of the kill of its upstream: tools/list was not sent`（hub が終わらない。何も送っていない）、`the hub is the same as before the kill`、`the hub after the kill is not one hub of the key: ...` なら、その行を書く。`docker kill did not end within 1m0s. It was not stopped: it may still be running, and may still take effect later` も出ていれば、その kill は後から効くことがある（#50 は数えない。行を渡す。§8.7）。
     - **`respawns`（起動し直しの記録）を読む時:** 承認の数の問い（次の箇条の `How many ...`）が待っている間に、答える**前**に、2つ目の端末で読む（答えると、後片づけがフォルダを消す）。`mcp-repo-relay ps` に、この欄はない。`wc -l <state のフォルダ>/respawns`（`<state のフォルダ>` は、上の `a new hub runs ...` の行のパス。行が出ないか、パスがなければ、この run の始めに控えた一時のフォルダの `s/mcp-repo-relay/` の下の、ただ1つのフォルダ。1行が、起動し直し1回の時刻）。ファイルがなければ「なし」と書く。行の数を #51 の材料として控える（「1件増える」とは言い切らない）。#50 の合格の条件には入れない。
     - 追加の段の途中の Ctrl-C（1回目）: 後の段は `--<段>: not run: the run was interrupted` で `not-run` になり、何も kill しない（この行は、「前の追加の段に答えがない」の行より先に決まる）。いまの段の結果は、取り消しが届いた所で決まる（誤りの答えの後でも `not-run` になることがある。kill の直後なら `--kill-upstream: interrupted after the kill: tools/list was not sent`）。run は `FAIL: interrupted` で終わる。
     - 3つの段の結果は、記録の `run.txt` に `extra <pause-for-port|wait-idle|kill-upstream> <passed|failed|not-run>` の行で残る（`failed` には、理由の語が続く。§8.8。判定は変えない）。#32 の持ち主（`lsof` の COMMAND、PID、USER の種類）は、ユーザーが自分で書く。
   - 終わりに `How many 1Password approval dialogs did you see in this run? Type the number and Enter:` が出たら、先に上の `respawns` を読み、その後に、この run で見たダイアログの数を、見たとおりに打つ（見込みは 2【推測】。回収のために新しい relay を起動したら（`relay A has ended, or gives no answer any more; a new relay is started for the recovery (approve the 1Password prompt if one opens)`。§8.7）、もう1回ありうる）。Ctrl-C の後は、この問いは出ない（数は「分からない」になる）。
   - 結果: ふつうの終わりでは、`verdict: <語> (record: <記録のフォルダ>)`、0 でないときは `FAIL: <語>` の行、`e2e-run: the test binary ended with <n>`。読み方は §8.4。
