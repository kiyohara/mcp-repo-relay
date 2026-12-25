# 8. E2E（`scripts/manual/e2e/run.sh`。S1）（続き: 8.4〜8.8）

## 8.4 結果の読み方

**4つを、分けて読む。** (1) 判定（`verdict:` の語。GitHub に対して行ったことの結果）。(2) 終了の条件（`FAIL:` の語と終了コード。判定に、記録、後片づけ、hub の数、中断を足したもの）。(3) 追加の段の結果（`extra` の行。(1) にも (2) にも入らない）。(4) 行ごとの結果（`summary.tsv`。何が起きたかの細部）。

**`success` で終了コードが 0、のほかは、どの語でも、することは同じ: 止めて、渡す（§8.6）。** 下の2つの表は、語の意味の説明で、道ではない。

判定の語は、当てはまるもののうち、いちばん重いものが1つだけ出る。重い順に（`internal/e2e/verdict.go`）:

| `verdict:` の語 | 意味（設計メモ §3.8） |
|---|---|
| `unrecovered` | 作ったもの、または掃き出しか決着で引き受けたものに、回収を確かめられなかったものがある（開いたままだとは限らない） |
| `stopped` | 1 か 1a、形の段、決着、掃き出し、作成の確かめのどれかで止まった。または、答えのない要求（追加の段のものを除く）、Ctrl-C、`aborted` で止まった。**止まった run でも、回収を確かめられないものが残れば、`stopped` でなく `unrecovered` になる**（重いほうが先）。番号の分からない作成が、GitHub に残っていることがある |
| `failed` | 想定外の失敗（`unexpected`）の行がある。または、ほかは成功のはずの run で、記録の書き込みに失敗した |
| `permission-403` | 権限の 403 の行がある（§8.5） |
| `success` | 1 と 1a が合格し、作ったものの回収が全部確かめられ、表に `unexpected` と `permission-403` がない |

**終了コード 0** は、判定が `success` で、下の `FAIL:` の語が1つもないときだけ（`internal/e2e/harness/end.go` の `RunExit.Failed`）。欠けたものは、1つずつ `FAIL: <語>` の行で出る。`verdict: success` と `FAIL: interrupted` が並ぶこともある（後片づけの間の Ctrl-C）。

| `FAIL:` の語 | 欠けたもの |
|---|---|
| `verdict-<語>` | 判定が `success` でない |
| `record-not-whole` | 記録が全部書けなかった（`the record of the run was not written whole: ...`）。**ほかの何よりも先に §8.6.1** |
| `cleanup-not-confirmed` | 後片づけを確かめられなかった。一時のフォルダは残る（§8.7） |
| `temporary-folder-not-removed` | 後片づけは確かめたが、一時のフォルダを消せなかった（§8.7） |
| `hubs-not-one` | 追加の段より前に見た hub が、ちょうど1つでなかったか、読めなかった（`the hub after the calls is not the hub of relay A: it started again`、`the hub after the calls is not one hub of the key: ...`） |
| `interrupted` | Ctrl-C で中断した（後片づけの間のものも） |
| `request-without-answer` | 答えのない要求があった（期限の 120 秒を過ぎたものと、その前に答えが失われたもの。追加の段の要求は数えない） |
| `aborted` | relay が起動しなかった、relay A、B、C が1つの hub を使っていなかった、または、ハーネスが run の終わりの前に抜けた（`the harness leaves before the end of the run: ...`）。`hubs-not-one`、`interrupted`、`verdict-<語>` も一緒に出る（判定は `success` にならない）。その前に write を済ませていることがある（`the run ended before its recovery` は、回収を確かめていないものがある、という行。開いたままだとは限らない） |

- **`verdict:` も `FAIL:` も出ない、0 でない終了がある:** 始める前の断り（`e2e-run: ...` か `e2e: ...` の固定の文が出て終わる）と、強制終了（§8.7 の 3）。どちらかを自分で決めずに、§8.6.2 の「`verdict:` の行がなければ」のとおりに渡す。
- `unfixable-403`（足せる権限がない）と `not-run`（行わなかった）は、それだけでは run を失敗にしない。完了には数えない（J12）。`unfixable-403` は2つ: Checks の `get_check_runs`（HTTP の欄が 403、理由の欄が `-`）と、行 15 の、PR を draft にするほう（HTTP の欄が `none`、理由の欄が `tool-error:graphql-permission`）。`count unfixable-403` は、その合計。後のほうが出たら、行 15 の「戻す」が `ok` でも、draft の切り替えが通った証拠にはならない（変わっていなければ、tool は何も呼ばない）。
- 行の理由の欄（`summary.tsv` の最後の欄）の語は、設計メモ §3.10 の後の注（README §10 の D102、D104）。
- 行 10（作った issue の検索）は、検索に出るまで、10 秒おきに最大 8 回送る。行は1つで、時間は待ちを含む。
- 記録の `swept` は「回収のために引き取った」という意味で、GitHub を変えたとは限らない。`recovered` は、その番号の、その時点での最新の結果。

## 8.5 権限の 403 のとき（設計メモ §3.8、J7、J12）

1. **止めて、渡す**（§8.6）。403 の行ごとの、行の番号、tool、メソッド、分類、HTTP の3桁は、オーケストレーターが、渡された名前の記録の `summary.tsv` で読む。
2. オーケストレーターが、**足す権限**を返す（1つ目の指示。run は、まだ始めない）。足すのは、その 403 に要る権限だけ。Contents: write、Actions: write、Administration、Secrets、Workflows は足さない（README §14.4）。
3. **PAT の権限を変えるのは、ユーザー**（GitHub の画面の、fine-grained の token の編集の Repository permissions）。指示された権限だけを変え、変えたことを渡して、止まる。権限を変えても token の値は変わらない見込み【推測】。変わったら、1Password の item を直してから渡す。
4. **次に走らせるものは、別の指示（2つ目）を待つ。** 指示された run だけを行う（新しい hub と承認。先に門と形の段が走る）。**その run も成功でなければ、また §8.6 に戻る**（止めて、渡す。続けて権限を変えない、もう一度走らせない）。
5. **終わりに、足した権限を外すか、推奨に入れるかを決める。** 403 だった行を完了に数えてよいのは、J12 の (q1) のとおり、**広げた権限での run が成功し、かつ、その権限を推奨に入れると決めたとき**だけ（入れるのは、P7 で README §14.4 と雛形の注記に）。外すなら、その行は「権限の 403 のまま」と書き、完了に数えない。**やり直した run で、同じ要求がもう出なかった行は、「確かめていない」と数える**（回収の途中の 403 など）。権限を変えたまま S1 を終えない。

`unexpected` と `unfixable-403` の行では、権限を変えない（PAT を広げる根拠にならない）。GitHub は、足りない権限を、403 でなく 422 で返すことがある（`unexpected` の `tool-error:validation` になる）が、この決まりは同じ。2026-12-22 に Contents: Read を足したのは、ユーザーの決定で、そのときに限る（README §10 の D103）。

## 8.6 成功でない run の後（止めて、渡す）

**端末に、次の行が出たら、ここに来る:** `change nothing on GitHub by hand yet, and start no other run: follow docs/manual-test.md §8.6 (never merge)`（未回収、遅れた write、止まった掃き出しの案内の終わりに出る）。この行が出なくても、成功でない run の後は、いつもここに来る。

### 8.6.1 決まり

**`verdict: success` で、終了コードが 0、のほかの終わり方をした run の後は、いつも同じ: 止めて、渡す。**

- **GitHub の上で、何も変えない**（閉じない、ラベルを付けない、review を消さない、merge しない）。
- **記録（`bin/e2e-records/`）を、動かさない、書き換えない、消さない。**
- **`run.sh` を、どのフラグでも起動しない**（`--resolve-only` も、指示があるときだけ）。S1 のほかの起動（#57、#58、#29〜#31）も、オーケストレーターが止めを解くまで始めない。
- 下の「渡すもの」をオーケストレーターに渡し、**次の一手の指示を待つ。** 指示は、1回に1つ（どのフラグで走らせるか、手で何を変えるか、PAT のどの権限を変えるか、のどれか1つ）。その1つを終えたら、結果を渡して、また待つ。指示された run が成功でなければ、ここの初めに戻る。

E2E リポジトリに issue や PR が開いたまま残っても、急がない（private で、E2E 専用）。

**次のどれかが出たら、ほかの何よりも先に、この決まりに従う**（記録が欠けているか、読めないので、どの指示も、記録を調べた後になる）:

- `FAIL: record-not-whole`、`the record of the run was not written whole: ...`、`the record could not take ...`、`the record of the run could not take the stage ...`
- `sweep:` の行の理由の語が `records-unreadable`、`record-write`、`marker-reused`
- 決着の断り `the settling of the ... was refused: ...` の終わりが `a record of an earlier run cannot be read` か `the settling could not be written to the record`

オーケストレーターは、次の順で道を決める: 動いていないことと手元の片づけ、記録と持ち主、止めている理由と未解決の作成、残る状態、残る番号、遅れた write、その後にだけ新しい作成。

事実として: 読み直しで確かめられなかった item は、後の掃き出しでも閉じられないことがある（掃き出しも、同じ読み方で確かめるため）。

### 8.6.2 渡すもの、渡さないもの

渡すもの（出たものだけ。`e2e: ` の行の、固定の部分）:

- `verdict: <語>` と、記録のフォルダの名前（`bin/e2e-records/` の下の、時刻の名前だけ）。
- `FAIL:` の語の全部と、終了コード（`e2e-run: the test binary ended with <n>`）。
- `sweep:` の行の、種類と番号と、括弧の中の理由の語。item のない行は、番号の所が `-`（そのまま `-` と渡す）。
- `NOT RECOVERED:` の一覧の、種類と番号。
- `a write got no answer:` の一覧の、tool の名前と番号。答えのない作成の行には、番号がない（「番号なし」と渡す。`whose title starts with` の後の印は、写さなくてよい）。
- `cleanup:` の行（パスは除く）。`... did not end within ...` の行（§8.7）。
- ほかに出た案内の行が、どれであったか（固定の文の部分）。

**`verdict:` の行がなければ、** 端末の最後の行をそのまま写さず（パスや、端末だけの文を含みうる）、次の4つを渡す。**どれも「分からない」でよい:**

- 出た行のうち、最後の「この手順書（§8）に書いてある固定の行」が、どれか（固定の部分だけ。`<パス>` などの所は書かない）。どれとも合わなければ「この手順書にない行」とだけ書く。
- あれば、wrapper の終了の行（`e2e-run: the test binary ended with <n>`）。
- その run の、だいたいの開始の時刻。
- 分かれば、その起動の記録のフォルダの名前。

判定がないことは、強制終了の証拠にも、何も書いていない証拠にもならない。run id を自分で作らない（印を保存する前に終わった run には、run id がない）。

渡さないもの: server の答えの文（`[terminal only, not recorded]` のかたまり。`answer of ...` の後）、relay の stderr と hub の行、一時のフォルダの中身、token、参照、vault と item の名前、ユーザー名、パス（ホームも、一時のフォルダも）、Docker の context の名前（「同じか」だけを渡す。§8.0 の 3）。

記録のファイルは、オーケストレーターが、checkout の中で読む。ユーザーは、写さない。`grep` などで読んで、自分で判断しない。

### 8.6.3 手で何かを変えるときの確かめ

**手で変えるのは、オーケストレーターの指示があるときだけ。** そのときも、番号1つごとに、次を**全部**満たすこと。例外はない。

オーケストレーターが記録で確かめ、指示に書くもの:

1. **元の印**（その番号を作った run の印）を持つ run の記録が、この checkout に、ちょうど1つある（後の run の記録に出てくるだけでは足りない）。
2. **種類と番号**が、記録と合う。番号が記録にないなら、その run に、その種類の、まだ片のついていない作成の予告がある。
3. その run が、動いていない（ほかの Mac でも）。

**1 と 2 は、その run の記録だけでなく、この checkout の、読める記録の全部（`bin/e2e-records/` の全部のフォルダ）にわたって、食い違いがないことを確かめる。** 次の1つでも当てはまれば、指示を出さずに断る:

- 記録の全部で、その番号に、違う印か、違う種類が結びついている（番号ごとに、印と種類は、ちょうど1つ）。
- 記録の全部で、その印と種類に、違う番号が結びついている（印と種類ごとに、番号は、ちょうど1つ。2 の「番号が記録にない」ときは、どの記録にも番号がないこと。同じ印で、題の印がなくなった2つ目は、画面では見落とすため）。
- 元の run の記録に、その結果と合う（同じ種類の）作成の予告がない。後の run の `swept` や決着の行だけでは、元の run がその作成を試したことにならない。
- 食い違う決着がある（別の番号、または「作られなかった」（`--settle-none`）の決着）か、元の run の記録で、その種類の結果が「作られなかった」（`notcreated` の行）になっている。後の run の `swept` の行が番号を与えていても、断る。
- 読めない記録が1つでもある（食い違いがないと言えない）。

ユーザーが、GitHub の画面で確かめるもの:

4. リポジトリが `kiyohara/mcp-repo-relay-e2e` で、種類と番号が、指示と同じ。
5. 題の先頭が、元の印の**全体**（`[` から `]` まで）で、`]` のすぐ後が、空白か、題の終わり。指示にある印を、画面の検索（Command-F）に貼って見る。**印のない item は、どれも触らない**（出どころに心当たりがあっても）。
6. PR なら、`e2e-fixture` → `main` で、両方とも、このリポジトリ（E2E）のもの（fork ではない）。
7. 同じ印の、同じ種類のものが、ほかに1つもない。開いたものと閉じたものの両方を、ラベルで絞らずに見る。検索は、索引が遅れるので、それだけでは足りない（4 で見えている item が検索に出なければ、その検索は不完全）。issue と PR の一覧を、開いたものと閉じたものの両方で、その run の時刻より前まで見る。見きれなければ、満たさない。
8. pending の review を消すなら、テストのものだという証拠がある: コメントが全部、`fixture.txt` の 1 行目に付いていて、本文の全体が `<元の印> A review comment of the E2E.`。**空の review と、ほかのコメントが混ざった review は、触らない。**

- **全部満たしたら、指示された変更だけを行う。** PR は merge しない。題を書き換えない、`e2e` ラベルを外さない、`main` と `e2e-fixture` を変えない。画面を開き直して、変わったことを見て、番号、種類、変えたことを渡す。
- **1つでも満たせないか、分からなければ、何も変えずに**、番号、種類、満たせなかったものの番号（1〜8）と、見えたこと（「同じ印の issue が2つ」など。題や本文は写さない）を渡す。

### 8.6.4 S1 の終わりの確かめ

**「何も残っていない」は、端末に行が出なかったことでは決めない。** S1 の終わりに、オーケストレーターが、記録の全部（`bin/e2e-records/` の全部のフォルダ）から、次の3つが、どれも空であることを確かめ、ユーザーに知らせる: 残っている番号、番号の分からない未解決の作成、遅れて効くかもしれない write の見直し。空でなければ、S1 は終わっていない（§8.6.1 のまま、指示を待つ）。

### 8.6.5 記録を、run の前に読んで確かめる（オーケストレーター）

次の run の掃き出しは、`bin/e2e-records/` の記録を全部読み、読めない記録が1つでもあれば止まる。ユーザーに run を頼む前に、ハーネスの読み手で、同じ記録を読んでおく。**読むだけ**（GitHub、`op`、Docker に触らず、記録も変えない）。`scripts/test-darwin.sh` を、stub の `op` を PATH の先頭に置いて実行する:

```sh
env MCP_RELAY_E2E_RECORDS_DIR=<記録のフォルダの絶対パス> scripts/test-darwin.sh ./internal/e2e -- -test.v -test.run '^TestRecordsFolder$'
```

`records: ` の行が結果（環境変数がなければ skip。`SKIP` は、確かめていないということ）:

| 語 | 意味 |
|---|---|
| `folders <n>`、`records <n>` | フォルダの数と、そのうち `run.txt` のあるものの数 |
| `readable all` | 全部読めた |
| `unsettled-creation <issue か pr> <印>` | 番号のない、未解決の作成。印の検索が、ちょうど1件でなければ、掃き出しは止まる（§8.6.1） |
| `not-recovered <issue か pr> <番号>` | 回収を確かめていない番号。次の掃き出しが引き取る |
| `not-ended <印>` | 終わりの行のない run。その印のものが開いていれば、掃き出しは止まる |
| `stops the sweep: <語>` | **掃き出しを必ず止めるもの**（テストは FAIL）: `records-unreadable folder <名前の順の番号>`、`marker-reused <印>`、`marker-mismatch`、`kind-mismatch`、`number-mismatch` と番号 |
| `nothing in the records alone stops the sweep` | 記録だけから分かる、止めるものはない（GitHub の側の状態は、見ていない） |

## 8.7 異常な終わりで残るもの

1. **1回目の Ctrl-C:** `interrupted: the run stops its calls, recovers what it made and stops the hub (Ctrl-C again ends at once, leaving them)` が出る（出るのは、記録のフォルダを作った後。その前の Ctrl-C は、その場で run を終わらせる）。ハーネスは、次の操作を始めずに、回収と後片づけへ進む。**もう始まっていた操作は、最後まで進み、その中で呼び出しをさらに送ることがある**（作成の後の確かめとラベル、掃き出しの残りの close）。答えを待つ問い（承認の数など）は、この後は出ない。期限のない待ち（relay の起動の `initialize` と、`--kill-upstream` の後の `tools/list`。どちらも承認の待ち）も、これで抜ける（例外は 2）。後片づけの間に押しても、後片づけは最後まで進み、run は `FAIL: interrupted` で終わる。
2. **回収のための新しい relay:** 回収の前に、relay A が終わっているか、relay A との接続がもう使えないと、`relay A has ended, or gives no answer any more; a new relay is started for the recovery (approve the 1Password prompt if one opens)` と `the first Ctrl-C does not end this wait. A second one does, and it ends the whole run at once: what the run made stays open` の2行が出る。ダイアログが出たら承認する（hub がまだ動いていれば、出ない見込み【推測】）。**この待ちには期限がなく、1回目の Ctrl-C では抜けない。** 2回目（1回目をもう押した後なら、次の1回）は、3 の強制終了になる。だから、先に、ダイアログがほかのウィンドウの後ろに隠れていないかを見る。新しい relay が起動しなければ `the relay for the recovery did not start: ...` が出る。
3. **強制終了**（2回目の Ctrl-C、ハーネスの kill、Mac の再起動）。すぐに終わる。`verdict:` と `FAIL:` の行は、ふつう出ない（それより前に、記録を書き終えていることもある）。issue と PR、hub、コンテナ、一時のフォルダが残りうる。
4. **残った hub、コンテナ、一時のフォルダには、触らない**（signal を送らない、`stop` や `docker rm` を打たない、フォルダを消さない）。端末の案内が `rm -rf` を示しても、同じ。フォルダの中の記録が、残ったコンテナを探す手がかりになる。片づけは、オーケストレーターの指示で行う。hub は、要求が来なくなって 30 分（`idle_timeout` の既定。E2E の定義は変えていない）ほどで、コンテナを止めて自分で終わる（README §6.3）ので、急がない。ただし、時間がたったことは、コンテナが消えた証拠にはならない。

次の行が出たら、何もせずに、行の固定の部分を渡す（§8.6.2）:

- `cleanup: not confirmed (<確かめの名前>). Left the temporary folders: ...`。名前は `relays-ended`、`stop-exit-0`、`hub-lock-free`、`hub-gone`、`no-container` で、コンマで並ぶことがある（全部渡す）。
- `cleanup: the hub is stopped, but the temporary folders could not be removed: ...`。
- `<コマンド> did not end within <期限>. It was not stopped: it may still be running, and may still take effect later`（例: `docker kill did not end within 1m0s. ...`）。補助のコマンドが、まだ走っているかもしれない、という行。後片づけの結果とは別に、run のどこででも出る（後片づけが成功した run でも）。
- `a temporary folder of an earlier run is still there: <パス> ...`（次の run が、始めに出す）。渡すのは、行の数だけ。この一覧は、どの run のものかを示さない。

**見るだけのコマンド。** 強制終了の後と、`cleanup: not confirmed` の後に、オーケストレーターが、残ったものの数を知るために使う。何も変えない。2つ目の端末で、1つずつ:

```sh
setopt INTERACTIVE_COMMENTS
T='<その run の temporary folder: の行のパス>'
DOCKER='<その run の docker: の行の絶対パス>'
# 動いているプロセスのうち、実行ファイルの名前が $1 のものの数。ps と grep の両方の終了コードを見る
cnt() {
  local n; local -a st
  n=$(ps -axww -o comm= | grep -c -E "(^|/)$1\$"; st=(${pipestatus}); print -r -- "ps=${st[1]} grep=${st[2]}")
  st=(${(f)n})
  if [ "${#st}" -eq 2 ] && [[ "${st[1]}" =~ '^[0-9]+$' ]] && [[ "${st[2]}" =~ '^ps=0 grep=[01]$' ]]; then echo "$1: ${st[1]}"; else echo "$1: failed (${st[-1]})"; return 1; fi
}
# key $1 のコンテナの状態。1行がコンテナ1つ。終わりの行が ok のときだけ使える
dcnt() {
  [[ "$1" =~ '^[0-9a-f]{16}$' ]] || { echo "containers: failed (not a key of 16 hex digits)"; return 1; }
  ( unset -m 'DOCKER_*' && [ -z "$(typeset +m 'DOCKER_*')" ] || { echo "containers: failed (the DOCKER_ variables are still set)"; exit 1; }
    "$DOCKER" ps -a --no-trunc --filter "label=mcp-repo-relay.key=$1" --format '{{.State}}' && echo "containers: ok" || { echo "containers: failed (docker ps)"; exit 1; } )
}
ls "$T/s/mcp-repo-relay"; echo "exit=$?"     # 名前（16桁の16進）が key。ふつうは1つ
cnt 'harness\.test'                          # 動いているハーネスの数
cnt mcp-repo-relay                           # hub と relay の数（E2E のほかの分も入る）
```

```sh
dcnt '<出た key>'
```

- **渡すのは、key、出た数、コンテナの行の数と状態の語、`ls` の `exit`、`ok` か `failed` かだけ**（パスは渡さない）。`exit` が 0 でないか、`failed` なら、その数は使えない。「失敗した」と渡す（「ない」とは書かない）。
- `ls` で何も出ないことは、hub がない証拠にならない。そのときは、2つ目の塊を打たずに、そのまま渡す。

`--keep` を付けた run は、ふつうに終わっても一時のフォルダを残す（`cleanup: the hub is stopped; the temporary folders are kept: ...`）。S1 の手順では使わない。中に、参照の入った `github.toml` と、生の `hub.log` があるので、中身を貼らない。

## 8.8 記録と、オーケストレーターに渡してよいもの

- 記録は、作業する checkout の `bin/e2e-records/<UTC の時刻>/` の `run.txt` と `summary.tsv`（`bin/` は gitignore 済み）。どちらも、ハーネスが許した欄（固定の語、数、時間、番号、run の印、版の文字列）だけでできている（設計メモ §3.10）。**ユーザーが渡すのは、記録のフォルダの名前だけ。** 中身は、オーケストレーターが、checkout の中で読む（`summary.tsv` の表と、`run.txt` の版、数、合否、時間を、PR やコメントに書くのも、オーケストレーター）。`run.txt` の最後の行が `end` でも、記録が全部書けた証拠にはならない（`FAIL: record-not-whole` を見る。§8.4）。
- 端末の行から渡すもの、渡さないものは、§8.6.2。
- `run.txt` には、追加の段の結果 `extra <pause-for-port|wait-idle|kill-upstream> <passed|failed|not-run>`（頼んだ段ごとに1行。走らなかった段は `not-run`。`failed` のときは、4つ目の欄に理由の語: `kill-failed`、`hub-not-ended`、`no-answer`、`answered-error:<種類>`、`same-hub`、`not-one-hub`。2026-12-22 までの記録には、この欄がない）と、`note <identity-not-checked|paging-not-checked|write-may-apply-late>` の行も入る。#50 と #52 の実測の欄には、この `extra` の行の結果（オーケストレーターが読んで知らせる）と、端末の固定の行（`answered (<ms> ms)` など）を書く。
- 記録のファイルに入らないもの（端末にだけ出る）: #32 の port の持ち主（`lsof` の COMMAND、PID と、USER の種類 `self`、`root`、`other`。ユーザー名は書かない。ユーザーが §3 の #32 の 4 の行に書く）、`not run: ...` の理由の語、`respawns` の行の数（読んだ時 = 承認の数の問いの間、と一緒に書く。§8.3 の 3）。
