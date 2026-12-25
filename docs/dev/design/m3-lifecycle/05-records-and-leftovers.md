# 5. 記録と、残りの知らせ

## 5.1 何が残るか

- **ready の前に hub が kill -9 された:** 起動した relay は、lock の同じ open file description を、ready か失敗の記録まで持つ【読: `internal/relay/start.go` の `ready`、`failed`、`timedOut`（それぞれの最後に relay の fd を閉じる）】。relay は hub の終わりを見て、`start-failed` を書き（D63）、stale な socket を消してから lock を放す。
- **ready の後に kill -9 された:** lock は kernel が放し、socket のファイルは残る（次の relay が stale として消す。README §6.2）。
- **exec:** 子は `Setsid` で自分の session と group を持ち、hub が kill されても残る【読: `internal/upstream/exec.go`】。記録にあるのは頭の子の pid だけで、頭が終わった後の子孫は記録から分からない。
- **docker:** `docker run` の CLI は自分の group にいる（`Setpgid`）【読: `docker.go`】。コンテナは CLI と別に動き、公開した port を持ったまま残る。CLI が生きている間は、コンテナを作る途中でありうる【推】。
- **token:** ヘッダで注入する形では、upstream 自身は secret を持たない。`[inject.env]` で secret を渡した upstream は持つ（README §7）。どちらでも、残った upstream は port を持ち、来た要求に答えうる。
- **前景の hub**（手で起動したもの）は記録を書かない（§5.2）。

## 5.2 `meta.json`

- **書く者:** relay が `--lock-fd` と `--state-dir` を渡して起動した hub の cli の入口。`--lock-fd` だけの起動（M2 の relay、`internal/cli/hub_relay_test.go` の lock の引き渡しのテスト）は、いまのまま動き、記録を書かない。hub のフラグは `flag.ContinueOnError` で読み、知らないフラグは使い方の誤り（1）なので、任意のフラグを足しても、いまの起動は壊れない【読: `internal/cli/hub.go`】。relay は hub として自分の実行ファイルを起動する【読: `start.go` の `spawn`】ので、新しい relay が古い版の hub を起動するのは、動いている間に版を戻したときくらいで、そのときは古い hub が 1 で終わり、relay も 1 を返す（前提の誤りとして見える）。`internal/relay/hubrole_test.go`（知らないフラグを断るテスト用の hub）は、同じ PR で直す。
- **前提:** `--state-dir` は、`--lock-fd`、`--key`、`--config-stdin` と組むときだけ使える（欠ければ使い方の誤りで 1）。
- **root（O の決め。§13.2）:** hub は `state.ResolveRoot(".")` で root を得る。relay は、symlink を解いた root（`ResolveRoot` か `RepoRoot`）で key を計算し、`cmd.Dir = o.Root` で hub を起動する【読: `internal/cli/relay.go`、`internal/relay/start.go` の `spawn`、`internal/state/state.go` の `ResolveRoot`】。`--config` のパス（repo の外を指しうる）からは root を作らない。
- **state dir と結びつける:** hub は `--state-dir` を `state.Lookup` で開き（作らない）、次を確かめる: `--lock-fd` の file と `<state-dir>/hub.lock` が同じもの（dev と inode）、フォルダの名前が `--key`、`state.Key(root, --name, 検証した config のバイト列)` が `--key`。違えば、記録を書かず、何も起動せずに 1（fail closed）。さらに、自分の `--socket` がその state dir の `BoundSocketPath` と同じときだけ `/_relay/stop` を受ける（違えば記録は書くが、`RequestStop` を渡さず 404。§6.1）。
- **kind を知る所:** cli は、検証した標準入力の config のバイト列（`--config-stdin`）を `config.Parse` で読む。`hub.Run` に渡すのと同じバイト列で、ファイルを読み直さない。
- **書く時（どれも hub のプロセスの中で、この順に1つずつ。並ばない）**【読: `internal/hub/run.go` の手順 7〜9 と `finish`】:
  1. 結びつけの後、`hub.Run` の前: 前の `meta.json` と `leftovers` を読む（読めなければ §5.3 の Y10）。前の `meta.json` の upstream が none でなければ `CarryOver`。その後で、新しい `meta.json`（hub の pid、`started`、upstream は none）を書く。
  2. upstream の起動の直前: pending（docker は、hub が決めたコンテナ名を添える【読: `internal/hub/run_docker.go` の `containerName`】）。
  3. `OnSpawn` を受けて: running と pid。
  4. none に戻す: (a) 起動が、`ErrLeftBehind` を包まない error を返した（何も起動しなかった場合と、起動して失敗し、その後始末が済んだ場合）。(b) `Stop` が nil を返した。`finish` が残りを判定するのと同じ条件。これがないと、ふつうの起動の失敗（2）のたびに「残っているかもしれない」が1件増える。
  - それ以外（kill -9、`ErrLeftBehind`、記録を書く前に終わった）では pending か running のまま残り、次の hub が持ち越す。
- hub が終わっても、プログラムは `meta.json` を消さない（`stop <name>` と `logs <name>` が、config を直した後の古い hub を root と名前で選ぶのに使う。README §8 の「cwd の repo の全 hub」）。
- **実装での決め（PR #77）:**
  - 結びつけの確かめ（この順。どれかに通らなければ、`mcp-repo-relay: hub: --state-dir: ...` の固定の1行を出して 1。記録を書かず、子を起動しない。その前に PATH の補完の INFO の行を書くことはある。記録と `/_relay/stop` の可否は、state dir、lock、key、socket の結びつきだけで決まり、前景か、親の pid か、では区別しない）: パスが絶対で clean で、最後の名前が `--key`。`state.Lookup(<パスの2つ上>, --key)` の `Path` がそのパス（1つ上のフォルダの名前は `mcp-repo-relay`。state home は環境からでなく、パスから求める）。`--lock-fd` の file と `<state-dir>/hub.lock` が同じ dev と inode。**`hub.lock` が、このユーザーの通常のファイル**（`ProbeLock` が受け入れるのと同じ範囲。§3.1。オーケストレーターの決め）。`hub.lock` がない、`Lstat` できないときも 1。`state.ResolveRoot(".")` の root から計算し直した key が `--key`。
  - **定義を parse できない hub は、結びつけだけを確かめ、記録を読み書きしない**（定義の誤りは `hub.Run` が出す。1）。
  - 記録の `name` は実際の名前（`--name`、なければ `--config` の名前の部分）。`root` は `ResolveRoot(".")`。
  - pending の失敗は、ctx を見ずに 1（`PhasePrecondition`）。running の失敗（`StageRecord`）は 2（確かめられなければ 4）。none を書けなかったときは、WARN の固定の行（`the end of the upstream could not be recorded; the next hub will report it as possibly left running`）だけで、終了コードは変えない。取り消しの見本は、none を書く前（出力を閉じた直後）に取る。
  - 記録の誤りは、`internal/state` の誤りを包まない固定の文（`the state of the upstream could not be recorded (<state>)` など）。
  - テストの役だけの口: `CLI_TEST_HUB_EXIT_DIR`、`CLI_TEST_HUB_CLOCK_DIR`、`CLI_TEST_HUB_HOLD_DIR`（`internal/cli` の `TestMain` の hub の役）。

## 5.3 `leftovers`

- 前の hub の upstream の手がかりを、`meta.json` の置き換えで失わないための、別のファイル（O の決め。§13.2）。持ち越すのは lock を持つ hub だけで、`ps`、`doctor`、`stop` は読むだけ。
- **持ち越し:** §5.2 の 1 で、前の `meta.json` の upstream が none でなければ1件足し、その後で `meta.json` を置き換える。hub が `CarryOver` と `WriteMeta` の間に終わると、次の hub が同じ `meta.json` をもう一度読むので、hub の pid と `started` が同じ項目は足さない。
- **上限:** 8 件。あふれたら古いものから落とし、落とした数を同じファイルの `dropped` に足す（`ps`、`doctor`、§5.4 の行が数を出す）。
- **外し方 〔Y9 = (a)〕:** 利用者が手で消すのは `leftovers` だけ。`meta.json` は消させない（消す間に relay が hub を起動すると、新しい hub の pending や running の記録を消しうる）。`leftovers` を消すと、`dropped` の数も含めて、全部の項目を片づけたことになる。案内の行は「その server を使う session がないときに消す」と書く。引き換え: その注意を守っても、消す間に起動した hub が足したばかりの項目を失うことが、まれにある。kill -9 の後にまだ次の hub が起動していなければ、手がかりは終わった hub の `meta.json` にあり、次の hub が持ち越すまで `ps` と `doctor` が出し続ける。
- **読めない記録（O の Y10。§13.2）:** 起動のときに、前の `meta.json` か `leftovers` が読めない、形が違う（`ReadMeta` か `ReadLeftovers` が断った）ときは、`SetAside` で `<name>.rejected` に名前を変えて脇に置き、WARN の固定の行を出して、起動を続ける。`ps` と `doctor` が `.rejected` があることを出す。**限り:** 残るのは直近の1つだけ（前の `.rejected` は置き換えて失う）。置き換える前に、行き先を lock を持ったまま `Lstat` で確かめ、自分の通常のファイルでなければ（link、フォルダなど）、置き換えずに 1（O-1）。名前の変更に失敗したときも、起動を続けず 1（§5.6）。
- **実装での決め（PR #76、#77）:** `dropped` は `math.MaxInt` で止まる。脇に置いた名前は `meta.json.rejected` と `leftovers.rejected`。行き先が FIFO、元のファイルの hard link、他人のファイルのときも、置き換えずに失敗する（§3.1 の注）。WARN の固定の行は `msg="a record of the state directory could not be used; it was set aside as .rejected"` で、欄は `record=`（`meta.json` か `leftovers`）だけ。

## 5.4 知らせ

- **次の hub:** §5.2 の 1 の後、`leftovers` に項目があるか `dropped` が 0 でなければ、WARN の固定の行を1つ出す（O の決め。§13.2）: `msg="an earlier hub may have left its upstream running; see doctor"`、欄は `entries=<n>`、`dropped=<n>` だけ。pid、コンテナ名、消し方はこの行に出さず、`ps` と `doctor` が出す。〔Y9 = (a)〕 なので、利用者が消すまで、起動のたびに出る。
- **読む順:** `ps`、`doctor`、`stop` は、`meta.json` を読んでから `leftovers` を読み、hub の pid と `started` が同じ項目は1つにする。hub は `leftovers` に足してから `meta.json` を置き換える（§5.2 の 1）ので、この順なら、間に hub が何回起動しても、読んだ `meta.json` の手がかりは、どちらかのファイルに見える（上限で落ちた分は `dropped` に数が出る）。逆の順では、間の置き換えで失いうる。
- **`meta.json` の upstream を「残り」とする条件:** 記録を読む前と後の2回 `ProbeLock` を見て、2回とも空くか見えず、かつ読んだ記録の upstream が none でないとき（lock がない場合も詳しいことを出す）。2回の結果が違う、後で持たれていた → 「分からない（入れ替わりの途中かもしれない）」と出し、消し方を添えない。`leftovers` の項目は、前の hub が lock を放した後に持ち越されたものなので、この見直しは要らない。
- **`ps`:** state dir の行の下に、`leftovers` の項目と、上の条件の `meta.json` の upstream を字下げして出す。exec の子と docker の CLI の pid は「ある（使い回された別のプロセスかもしれない）」「ない」「分からない」のどれか（§2.2 の確かめ方。ローカルの読みだけ）。コンテナは「確かめていない（`doctor` で確かめる）」。exec の pending は「pid の分からない upstream があるかもしれない」。
- **`doctor`:** `ps` と同じものに加えて、docker の key ごとに1回だけ、いまの環境の daemon に `docker ps -a --filter label=mcp-repo-relay.key=<key>` を問い合わせる（上限は `upstream.DockerCommandTimeout`、10 秒。項目の数で延びない）。記録の名前が、名前と2つの label の合うコンテナとして出れば「記録のコンテナ（いまの Docker の上で）」。この名前は、その hub が使った Docker（`DOCKER_HOST`、context）の上でだけ意味がある。記録はどの Docker かを持たず、label も Docker を示さない【読: `internal/hub/run_docker.go`】。名前は起動ごとの乱数（4 バイト）を含む（D50）ので、同じ key と label を使う別の state home の hub のコンテナとは、名前が重ならない（D50 が受け入れた 2^-32 の重なりと、記録を写した場合を除く）。出なければ「いまの daemon には見えない（別の daemon にはありうる）」。問い合わせの失敗、切れた出力、形の合わない行は「分からない」。key の label を持ち、記録にない名前は「記録にない（別の state home の hub か、手で起動した hub のものでありうる）」。
- **消し方の案内（行に添える。O の決め。§13.2）:** 引数や環境を出すもの（`docker inspect` の生の出力、`ps -o command`）は案内に使わない（token が出うる。README §7）。見分けられなければ、案内は「分からない」で終える。
  - docker: プログラムの出力（`ps`、`doctor`、`stop`、hub の WARN）には `docker rm -f` を出さない（O の決め。§13.2）。`doctor` の「記録のコンテナ」にだけ、記録のコンテナ名と「確かめ方と消し方は README の該当の節」という案内を添える。確かめ方と `docker rm -f <name>` は、README と手順書に「その hub が使った Docker の上で」の条件つきで書く（§16）。「見えない」「分からない」「記録にない」には添えない。
  - exec: プログラムには、pid が同じプロセスかを見分けられないので「分からない（pid <pid> はある）」で終え、引数と環境を出さない見方（`ps -p <pid> -o lstart=,comm=`。開始時刻が記録の `started` の後で近いか、実行ファイルがその server のものか）だけを添える。pending と「ない」には何も添えない。
  - どれも、確かめるのは利用者で、プログラムは何もしない（U1）。
- `doctor` も `ps` も、記録を書き換えない。
- **実装での決め（PR #77、#79、#80）:**
  - 次の hub の WARN は、持ち越しと `meta.json` の書き込みの後に `leftovers` を読み直して出す。読み直せなければ 1（PR #77）。
  - `ps` と `doctor` の行の文（PR #79）: exec の pid が「ある」ときは `exec: upstream pid <pid> exists (it may be another process that reused the pid); to tell whether it is the upstream, look at its start time and command name with: ps -p <pid> -o lstart=,comm=`。docker は `the container is not checked (doctor checks it)`（`ps`）。exec の pending は `exec: an upstream whose pid is unknown may be running`。`doctor` の「記録のコンテナ」は `it is the recorded container, on the current Docker` に、README の §7 の行を指す固定の案内を添える。
  - lock が2回の見方の間に「ない」と「空き」の間で変わったとき、持たれていたものが空いたときも「分からない」。どちらも `ps` は 2。`leftovers` の項目は、そのときも出す（PR #79）。
  - `doctor` の `docker ps` の出力は 64 KiB まで。key の合わない行、切れた出力、重なった名前は、全体を「分からない」にする（PR #79）。
  - `stop` の終わりの読み（§7.3 の 5）: 2回の見方の間に lock が変わったか、見られなかったときは、`it cannot be told whether it is left (from meta.json; <why>): ...` の固定の行を出す（終了コードは 0 のまま）。新しい hub が別の pid で答えたことは、`ps` の `metaOther` と違って、それだけではこの行を出さない（出すのは、前後の lock の見え方が食い違ったか、見られなかったときだけ。そのときは、別の pid の答えがあっても出す）。同じ記録（hub の pid と `started`）を `leftovers` から出したときは、`meta.json` の分を省く（1回だけ出す。PR #80）。

## 5.5 完了条件と、記録されない場合

- **完了条件の文面（README §12 の M3。U1）:** 「idle の後に hub と upstream が消える。hub を kill -9 しても次の relay が復旧し、記録に手がかりのある残りは、次の hub が `hub.log` に数で、`ps` と `doctor` が中身と消し方の案内つきで知らせる（見分けられないものは「分からない」）。自動では消さない」。
- **記録されない場合（この一覧の残りは、知らせられない）:**
  - 前景の hub（手で起動したもの）。
  - `--state-dir` なしで起動した hub（M2 の relay が起動した hub、`--lock-fd` だけの起動）。
  - M3 より前の hub が残したもの（docker は `doctor` の「記録にない」で見つかりうる。exec は見つからない）。
  - 記録が読めないとき（Y10 で脇に置いた `.rejected` の中身は使わない。あることだけを出す）。
  - 別の state home（`XDG_STATE_HOME` が違う環境）の hub。
  - 上限を超えて落とした項目（数だけ残る）。
  - exec の頭の子が終わった後の子孫。
- **記録はあるが、中身が少ない場合:** exec の起動から pid の記録までの間に hub が終わると、pending のまま残り、「pid の分からない upstream があるかもしれない」と知らせる（失わない）。停止の後に none を書けなければ、次に「残っているかもしれない」と出る（安全な側）。

## 5.6 記録を書けないとき

- upstream の起動の前（§5.2 の 1、2、Y10 の `SetAside`）: upstream を起動せずに 1。§5.2 の 2（pending）の失敗は、docker の image の確かめと secret の解決（`op`）の後に起きるので、約束できるのは「upstream は起動していない」だけ。state dir は前提で、relay の「記録を読み書きできない → 1」と同じ扱い。relay も 1 を返す（D63）。
- 起動の直後（§5.2 の 3）: `OnSpawn` の error で、upstream の package が止める。止まったと確かめられれば 2、確かめられなければ 4（D30。4 が勝つ）。
- **取り消しと重なったとき（作者の決め。§14）:** いまの起動の失敗の経路は `finish(ctx.Err() != nil, ...)` で、同じ時に取り消しが来ていると、後始末の済んだ失敗が 0 になる【読: `internal/hub/run.go` の手順 7 と `finish`】。記録の失敗はこれに当てない。順は、4（後始末を確かめられない。D30）→ 記録の失敗（起動の前は 1、`StageRecord` は 2）→ 取り消し（0）→ ほかの失敗。hub の境目で、pending の失敗は `ctx` を見ずに `PhasePrecondition`（1）の `*Error` として返し、`finish` は `StageRecord` の起動の失敗について `canceled` を見ない（`PhaseUpstream`、2。`ErrLeftBehind` を包めば 4）。理由: 0 は「何も問題がない」で、書けない state dir を隠すと、残りの知らせ（§5.4）が当てにならないことに、利用者が気づけない。
- 停止の後（§5.2 の 4）: WARN の行だけ。終了コードは変えない。
