# 6. ライフサイクル

## 6.1 key と state dir

- `key = sha256(realpath(repo root) + "\0" + server 名 + "\0" + config ファイルの内容)` の先頭 16 桁の16進。
  - config の内容（読んだバイト列そのもの）を key に含めるので、`.toml` を編集すると（空白やコメントだけでも）、次の relay は別の hub を起動する。古い hub は idle timeout で消える。
  - 同じ key でも、state dir の置き場所（下の `XDG_STATE_HOME` か `HOME`）が違えば、lock も socket も別になり、hub を共有しない（下の「注意（host が渡す環境）」）。
- state dir は `${XDG_STATE_HOME:-~/.local/state}/mcp-repo-relay/<key>/`（`XDG_STATE_HOME` は絶対パスのときだけ使う）。relay が 0700 で作る。すでにあれば、自分の所有で、group と other のビットが 0 であることを確かめ、違えばエラーで止まる（chmod で直さない）。M2 で置くもの:
  - `hub.lock`: flock。relay が作って取り、hub に引き渡す（hub が終わるまで持つ）。lock が取れれば、この lock を引き継いだ hub は生きていない（D62。lock を持っている間も、relay は socket を確かめる）。取り合いになれば、ほかの relay か hub が持っている（§6.2 の 2）。lock のファイルを開けない、flock のエラー、などは取り合いではなく、エラー。**誰も消さない**（消すと、動いている hub がいるのに、次の relay が lock を取れてしまう）
  - `hub.log`: hub の stdout と stderr（relay が追記、0600 で開いて渡す）。回転はない。大きさは `ps` と `doctor` が出す。回転は、slapex の移行の最初の数日でログの量を測ってから決める（D78、D108）
  - `hub.sock`: unix socket（0600）。hub が作る。stale なら relay が消す
  - `socket-path`: socket を下の代わりの置き場所に置くときだけ、そのパスの記録
  - `start-failed`: hub の起動の失敗の記録（D63。§6.2）
  - `respawns`: 運転中の hub の起動し直しの時刻の記録（D64。§6.3）
  - M3 で足したもの（PR #76、#77。D95）。書くのは、`--state-dir` の確かめ（state dir、`hub.lock`、key。§8）を通って state dir と結びついた hub だけ（lock を持つ hub。relay は hub を起動するとき、いつも `--state-dir` を渡す。D93）。`--state-dir` なしで起動した hub（M2 の relay が起動した hub、ふつうに前景で動かした hub）と、config を読めなかった hub は書かない。`meta.json` と `leftovers` は、決まった項目だけを書き、secret を書かない（`[inject.*]` の値、`args`、`env:` の名前、config のパスも入れない）。`.rejected` は、読めなかったファイルを、そのまま脇に置いたもの（中身は、このプログラムが書いたものとは限らない）:
    - `meta.json`: いまの hub（か、最後の hub）の記録。hub の pid、起動時刻（`started`。UTC）、repo root、server 名、upstream の kind と状態（none、pending、running）、exec の子か docker の CLI の pid、docker のコンテナ名。hub が起動のたびに置き換え、終わっても消さない（`stop <name>` と `logs <name>` が、config を直した後の古い hub を、root と名前で選ぶのに使う）。
    - `leftovers`: 前の hub の upstream が none で終わらなかった（kill -9 など）ときの持ち越しの記録。次の hub が、`meta.json` を置き換える前に足す。最大 8 件で、あふれた古いものは落として数（`dropped`）だけを残す。
    - `meta.json.rejected` と `leftovers.rejected`: 起動のときに読めなかった、形の違った記録を、名前を変えて脇に置いたもの（中身は読まない。直近の1つだけ。D91）。
    - プログラムはどれも消さない。**手で消してよいのは `leftovers` だけ**（残りを片づけた後、その server を使う session がないときに。消すと `dropped` を含めて全部を片づけたことになる。D90）。`meta.json` は消さない（消す間に relay が hub を起動すると、新しい hub の記録を消しうる）。
    - `hub.pid` は作らない（hub の pid は `meta.json` と health の `pid` で読める）。M2 の relay は、health の応答（200 か 503、上限の長さの中の JSON）を hub の health の形として読めた後に、使える hub かを、HTTP の status と `status` と `key` で決める。形として読めない応答（`pid` が文字列、など）は使わない。
- unix socket のパス長制限（macOS は 103 バイト、Linux は 107 バイト）に注意する。`<state dir>/hub.sock` が収まらないとき（`HOME` か `XDG_STATE_HOME` が深い）は、socket だけを `<TMPDIR か /tmp>/mcp-repo-relay-<uid>/<hash>.sock` に置く（`<hash>` は state dir のパスの hash の先頭 16 桁の16進。D72、D75）。フォルダは relay が 0700 で作り、symlink でなく、自分の所有で、ほかのユーザーから見えないことを確かめる（ほかのユーザーが先に作っていれば、エラーで止まる）。選んだパスは state dir の `socket-path` に記録し、ほかの relay は自分の `TMPDIR` から計算せずに、この記録を読む（host ごとに `TMPDIR` が違っても、同じ socket を使う）。それでも収まらなければ、`XDG_STATE_HOME` か `TMPDIR` を短くするよう案内して、終了コード 1。hub は socket の親フォルダが自分の所有で、ほかのユーザーから見えないことを求める（§7 の「socket の親フォルダ」、D33）。macOS の `$TMPDIR` は利用者ごとの 0700 のフォルダだが、Linux で `TMPDIR` が未設定なら一時フォルダは `/tmp`（1777）になり、その直下には置かない（`/tmp/mcp-repo-relay-<uid>/` の中に置く）。
- **注意（host が渡す環境）:** state dir の置き場所は、relay が host から受け取った環境の `XDG_STATE_HOME`（なければ `HOME`）で決まる。Codex と cursor-agent は、決まった少数の環境変数（`HOME`、`PATH`、`TMPDIR` など）しか server に渡さない（2026-12-06 の host の確認。§5.1）。そのため、利用者がシェルで `XDG_STATE_HOME` を設定していると、その host から起動した relay には届かず、state dir が host ごとに分かれうる（渡した変数の一覧からの読みで、`XDG_STATE_HOME` を設定した環境では測っていない）。分かれると、同じリポジトリと server 名でも hub が2つ起動され、secret もそれぞれが解決する（`op://` の参照があれば、1Password の承認が二重に出うる。壊れはしない）。`HOME` と `TMPDIR` は、確かめた4つの host で、ターミナルと同じだった。state dir の決め方は変えない（2026-12-06 のオーケストレーターの判断。設計メモ §10.4、§16）。

## 6.2 起動と再利用

relay は、hub を使えるようになるまで、次を 100ms おきに繰り返す（設計メモ [docs/dev/design/m2-relay/](../design/m2-relay/README.md) の §5）。

1. 既知の socket（`hub.sock` か、`socket-path` の記録の先）に health check（`GET /_relay/health`）を試す。hub は、200 と `"status":"ok"` を含む JSON を返す。停止の途中なら 503 と `"stopping"`、upstream が終わった後なら 503 と `"upstream_exited"` を返す（止まる途中では `stopping` が先）。hub は、secret を解決し、upstream の ready を一度確かめてから、socket で listen を始める。listen している間も、止まる途中や upstream が終わった後は 503 を返す。
   - 下の2つは、応答を hub の health の形として読めた（200 か 503 で、上限の長さの中の、形の正しい JSON）ときだけ当てはめる。読めない応答は、使える hub ではない（何かがいるので、stale とも見なさない）。
   - 200、`ok`、自分の key（health の `key`）なら、その hub を使う（再利用）。
   - 別の key の hub（か、key のない hub）が答えたら、何も消さずに終了コード 1 で止まる。
2. `hub.lock` を `LOCK_NB` で取る。**取り合いになったら、ほかの relay か hub が持っている**（起動中か、動いているか、止まる途中の hub、hub を起動しようとしている relay、起動の失敗を記録している relay）。起動せずに 1 に戻って待つ（stderr に `waiting for the hub for "<name>" that another session is starting` を1回出す）。lock を取ること自体のエラー（ファイルを開けない、など）は、待たずに終了コード 1。
3. 取れたら、この lock を引き継いだ hub は生きていない。lock を持ったまま:
   - `start-failed` の記録が、自分が待ち始めた時刻か、それより後のものなら、別のセッションが起動した hub が失敗したので、起動せずに失敗で終わる（記録の hub の終了コードが 1 なら終了コード 1、ほかは 2。D63）。記録を読めない、または relay が書く形でなければ、起動せずに終了コード 1。
   - health をもう一度見て、使える hub がいれば、lock を放してそれを使う。
   - 運転中の起動し直しなら、起動してよいかを確かめる（§6.3）。
   - stale な socket を消す（socket の種類のファイルだけを消す。何かが答えれば、消さずに止まる）。
4. stderr に `starting the hub for "<name>"; 1Password may ask for approval (waiting up to <N>s)` を出し（relay は hub がどの段にいるかを知らず、secret に `op://` があるかも見ないので、「出うる」と書く）、hub を spawn する（`<relay 自身の実行ファイル> hub --config <path> --config-stdin --config-sha256 <hex> --name <name> --key <key> --socket <path> --lock-fd 3 --state-dir <state dir>`。§8。`--state-dir` は M3 で足した。D93）。spawn できなければ（実行ファイルが分からない、`hub.log` を開けない、起動の失敗など）、終了コード 1。
   - `setsid` で detach する（新しい session の leader で、制御端末を持たない。relay が終わっても動き続ける）。cwd は repo root、環境は relay が受け取った環境のまま（例外は2つ: PATH の補完（§5.1）と、repo root に揃える `PWD`（D110））。
   - `hub.lock` の lock を fd 3 で hub に引き渡す。hub は、子を起動する前に fd 3 に close-on-exec を立て、終わるまで持つ（D62）。relay の stdin と stdout（host との pipe）は、hub に継がれない。
   - hub の stdin は pipe で、relay は、key の計算に使った config の内容を書いて閉じる。hub は、`--config-sha256` と照らし合わせ、違えば何も起動せずに終了コード 1 で終わる（D68）。
   - hub の stdout と stderr は `hub.log`（追記）。relay が先に終わっても、hub のログは失われず、読まれずに詰まることもない。
5. hub が ready になるまで待つ。ready になったら、`start-failed` を消し（消せなければ stderr に警告を出すだけ）、自分の lock の fd を閉じる（lock は hub が持ち続ける）。
   - **待つ時間は、docker の `image inspect`（最大 10 秒）+ secret の解決の上限（90 秒。D31）+ 2×`KillGrace` + 1 秒（期限切れの後、`op` を止めて戻るまでの最悪。`KillGrace` は `op` に SIGTERM を送ってから SIGKILL までの猶予で 2 秒なので、約 5 秒）+ `ready_timeout` より長くする。** hub の側の見積もり（`hub.StartBudget`）は、既定値の docker で 10 + 90 + 5 + 30 = 135 秒、exec で `image inspect` の代わりに持ち主の確認の 1 秒を足して 126 秒。relay は、これに hub のプロセスの起動、config の読み込み、socket の listen の分の 5 秒を足して、既定で docker は 140 秒、exec は 131 秒を予算にする（以前の例の 120 秒では足りない）。予算は1回の起動の待ちごとのもので、待ち始めた時刻から数え、この relay が自分で hub を spawn したときに、その時刻から取り直す。
   - docker の upstream では、hub は image が手元にあるかを、secret の解決より前に確かめる（D25）。image がなければ、1Password の承認を求めずに失敗し、`docker pull <image>` を案内する（Docker が動いていないときも、同じ失敗になる。案内は「image が手元にないか、Docker が動いていない」）。
   - 待っている間も stdin を読む。読んだ行は、hub を待つ行の待ち行列（1,024 行、合わせて 64 MiB まで）に収まるときに扱い、自分で答える行（`server/discover` など）にはすぐ答え、hub に送る行は貯めて、hub につながってから順に送る。次の行が待ち行列に収まらなければ（64 MiB に達する前でも、残りにその行が収まらなければ）、自分で答える行でも、空きができるまで、答えを待つ（§4.2）。待っている間に stdin が閉じるか signal が来たら、**hub は止めずに**、relay だけが終わる（hub は起動を続け、次の relay がそれを使う）。
6. 起動に失敗したとき:
   - **hub が ready の前に終わった:** relay は、lock を持ったまま `start-failed` に hub の終わり方（終了コードか signal）を書き（書けなければ stderr に警告を出すだけ）、stale な socket を消し（何かが答えれば残す）、自分の fd を閉じる。`hub.log` のその回の分から、hub が自分で書いた WARN と ERROR の行と `mcp-repo-relay: ` で始まる行を、最大 50 行、16 KiB まで stderr に写し、`hub.log` のパスを出す（upstream の出力の行は写さない）。host が送った要求（ふつうは `initialize`）には JSON-RPC の error を返してから終わる。hub の終了コードが 1（config や前提の誤り。ふつうは何も起動していない。§8）なら relay も終了コード 1、ほかは 2（signal で終わった場合を含む。upstream かコンテナが残っているかもしれないことを案内するだけで、消さない。コンテナは `docker ps --filter label=mcp-repo-relay.key=<key>`）。
   - **待つ時間を超えた:** 自分が起動した hub に SIGTERM を1回送り、hub が止まるまでの待ちの予算の和（`hub.StopBudget`。期限のない待ちを除く。§8、D37）+ 2 秒まで終わりを待ち、`start-failed` に `timeout` を書いて、終了コード 2。SIGKILL は送らない。別のセッションが起動した hub を待っていたなら、signal を送らずに終了コード 2。
   - **同じ hub を待っていたほかの relay** は、lock を取ったときに `start-failed` を見て、その失敗の記録（待ち始めた時刻か、それより後のもの）をエラーなく読めれば、起動し直さずに、同じ対応（1 か 2）で終わる（D63）。そのため、hub の起動の試みは、1回の失敗につき、ふつうは1回で済む。ただし、次の場合は、待っていた relay がもう一度 hub を起動しうる: hub を起動した relay が、記録を書く前に死んだ。記録を書けなかった。記録の時刻を取ってから書き終えるまでの間に、ほかの relay が待ち始めた（設計メモ §5.8）。起動のたびに secret を解決するので、`op://` の参照があれば、そのたびに 1Password の承認が出うる。利用者は、直してから host で server を起動し直す。

hub が kill -9 されたときは、lock は kernel が放し（upstream も close-on-exec で fd を持たない）、socket のファイルは残る。新しい relay の最初の起動か、§6.3 の起動し直しの条件を通った relay が、lock を取り、stale な socket を消して、新しい hub を起動する（すでにつないでいた relay は、§6.3 の条件に当たれば、起動し直さずに終了コード 3 で終わる）。残った upstream（exec のプロセスとコンテナ）は残る。プログラムは自動では消さない（D76）。手がかりは記録され（§6.1 の `meta.json`）、次の hub が `leftovers` に持ち越して、`hub.log` に数だけの WARN（`an earlier hub may have left its upstream running; see doctor`、欄は `entries` と `dropped`）を出し、`ps` と `doctor` が中身（hub の pid と起動時刻、exec の pid、docker のコンテナ名）と見分け方の案内つきで知らせる。見分けられないものは「分からない」と出す。確かめ方と消し方は §7 の「残った upstream」。記録されない場合がある: `--state-dir` のない、ふつうの前景の hub（正しく結びつけた hub は、前景でも記録を書く）、`--state-dir` なしで起動した hub（M2 の relay が起動したもの）、M3 より前の hub、記録が読めないとき、別の state home の hub、上限で落ちた項目（数だけ残る）、exec の頭の子が終わった後の子孫（設計メモ [docs/dev/design/m3-lifecycle/](../design/m3-lifecycle/README.md) §5.5）。

## 6.3 終了

- hub は、最後にリクエストを受けた時刻と、応答中のリクエスト（入口の確認を通って受け付けた `/mcp` の要求のうち、まだ終わっていないもの。開いている SSE ストリームを含む）の数を追跡する。応答中のリクエストがなく、最後のリクエストから `idle_timeout` に達したら（以上）、upstream を止めてから自分も終了する（M3 で入った。PR #75。D94）。`Mcp-Session-Id` は数えない（github-mcp-server は stateless で、発行しない。§4.4）。本文を受け取っている途中のリクエストも、応答中として数える（D51）。
  - **最後のリクエストの時刻（`last_request`）:** 入口の確認を通った要求ごとに、来た時刻と終わった時刻の遅いほうの、最大。長い SSE が閉じた直後に idle と見なさないため。ready の前の要求も含む。health の `activity.last_request`（UTC の RFC 3339、秒まで。要求がなければ空）と `activity.in_flight`（応答中の数）で読める。応答中に数えるのは、入口の確認を通った `/mcp` の要求で、health と `/_relay/stop` は数えない。
  - **基準:** 最後のリクエストの時刻と、hub が ready になった時刻の遅いほう（要求のない hub が、ready の直後に終わらない）。
  - **時計（D84）:** 壁時計と monotonic の時計の両方で数え、どちらかの差が `idle_timeout` に達したら idle。Mac が眠っている間（monotonic が進まない見込み）は壁時計が、壁時計が後ろに戻ったときは monotonic が進める。眠りと後ろへの飛びが重なると、どちらも進まず、延びうる。見張りの間隔は `idle_timeout` の 1/4 を 10 ms 以上 30 秒以下に収めた値（`max(10ms, min(idle_timeout/4, 30s))`）で、判定はその見張りの時にだけ行う。そのため、止まり始めるのは期限の後で、遅れはふつう見張りの間隔まで（目安。眠りの後の見張りの時刻は保証しない）。
  - **優先:** 取り消し（signal、`/_relay/stop`）、upstream の終了、upstream の port の確認の失敗が、idle より先。idle に決めた後で、upstream を止めた時点で確認の失敗が見えれば、確認の失敗が勝つ（後始末が済めば終了コード 3、済まなければ 4）。
  - **止め方:** idle に決めたら、先に listener を閉じ（socket のファイルも消える）、`level=INFO msg="stopping the hub because it was idle" idle_timeout=<値>` の1行を出し、upstream を止めて、記録（`meta.json` の upstream を none に）を書く。この行は止まり始めの印で、後始末が済んだことは言わない。決めてから listener を閉じるまでに、使い回した接続で来た要求は 503（`shutting_down`）を受け、relay は送り直さない（host に error が返る。signal などで止まるときの `Drain` の間も、同じ 503）。閉じた後の要求は hub につながらない。relay は、何も書けなかった要求を、下の起動し直しの箇条の条件を通れば、hub を見直してから1回だけ送り直す（古い hub が止まり終わるのを待ち、新しい hub を起動する。条件に当たれば、送り直さずに終わる。上限も当たる。`op://` の参照があれば、承認がもう一度出うる）。止まる間の `ps` の表示は、見た時点で変わる（listener が閉じ、lock がまだ持たれている間の `busy` が典型。lock が空けば、その行は出ないか、知らせることがあれば `stopped` か `left`）。idle に決めた後に、socket で受けるのをやめた処理がエラーを返すと、WARN の行が出ることがある。
  - **終了コードは 0**（後始末も済んだとき。確かめられなければ 4。D82）。
  - **本文の読みに期限はない**（D83）。受け付けた `/mcp` の要求の本文の途中で止まったクライアントがいると、hub は idle で終わらない。relay は、host の1行を読み終えてから、その行をメモリから POST するので、host が行の途中で入力を止めても、hub に未完成の本文を送り始めることはない。
- 運転中の起動し直しの上限（下の箇条）は、idle で終わった hub の起動し直しも数える（D94）。そのため、`idle_timeout` を約 3 分 20 秒（10 分 / 3）より短くすると、ふつうに使っていても上限に当たりうる（§5.2）。
- SIGTERM、SIGINT、SIGHUP を受けたら upstream を確実に止める（Docker なら `docker stop`、exec なら process group ごと kill。D43）。2回目以降の signal は、後始末が済むまで無視する（D44。§8）。
- **運転中に upstream が終わったら、hub は upstream を起動し直さずに、自分も終わる**（D26。終了コード 3。§8）。exec の upstream の port の確認が運転中に失敗したときも、hub は upstream を止めて、同じく終わる（D56。§7 の「exec 方式の port」）。引き換えに、upstream が落ちるたびに、次の hub の起動で secret を解決し直す（`op://` の参照があれば、1Password の承認がもう一度出うる）。M2 で、D26 を変えずに、relay が hub を起動し直す形にした（D64。下の箇条）。
- **運転中に hub がいなくなったら、relay は、次の要求で hub を起動し直す**（D64）。きっかけは、要求を hub に書き切れなかったとき（hub につながらない場合を含む）か、hub の応答に `X-Relay-Error: upstream_exited` の印があったときだけ（relay は HTTP の status を比べず、hub を見張らない）。そのとき relay は hub を確かめ直し、使える hub がいなければ起動する。起動の手順は §6.2 と同じで、同じ key の relay のうち1つだけが起動し、ほかはそれを待つ。その要求は、確かめ直しで見つけた使える hub（ほかの relay が起動したものを含む）か、自分が起動した hub に、1回だけ送り直す（upstream に何も届いていないと分かる、この2つの場合だけ。D66）。書き切った後に応答が切れた要求は、upstream に届いたかもしれないので、送り直さずに error を返す。
  - hub が secret を捨てたので、**起動し直すと secret を解決し直す**（`op://` の参照があれば、1Password の承認がもう一度出うる。本物の `op` で、起動し直した hub で承認がもう1回出ることを確かめた。2026-12-23。[docs/dev/results/m4.md](../results/m4.md) の §6.4）。
  - 起動し直す前に、lock を持ったまま、次の順に確かめ、どれかに当たれば起動し直さずに、その要求に error を返して終了コード 3 で終わる（stderr に理由の1行）。
    1. **session を持つ relay**（`Mcp-Session-Id` を受け取った relay）は、起動し直さない（新しい upstream はその session を知らない。stderr は「host で server を起動し直す」）。github-mcp-server は session を持たないので、当たらない。
    2. **前の hub が、upstream の port の確認の失敗で止まった**ことが `hub.log` で分かれば（hub が `level=ERROR` で出す固定の行 `the upstream was stopped because its port could not be verified`。`hub.log` の末尾 64 KiB の、途中で切れていない行だけを見て、その中の直近の `hub is ready` の行より後を探す。範囲に ready の行がなければ範囲の全部を探す。`hub.log` がなければ印はない）、起動し直さない。起動し直しても同じになりうるため。
    3. **起動し直しの上限:** state dir ごと（同じ state home の中の key ごと）に、直近 10 分に 3 回起動し直していれば、起動し直さない。数えるのは、つないだことのある relay が、hub を失った後に行う起動し直しだけで、host が server を起動した直後の、relay の最初の起動は数えない。記録は state dir の `respawns`（1行に1つの時刻。lock を持った relay だけが書く。書くときに窓の外の行は落とす。ファイルがなければ 0 件）。上限に当たったときの stderr の1行は、`hub.log` と `respawns` のパスと、数え直す方法を示す（既定の値での全文: `mcp-repo-relay: the hub for "<name>" reached the limit of 3 starts within 10m0s after it ended while running; the relay does not start it again; see "<hub.log>"; to count again, remove "<state dir>/respawns"`）。数え直すには `respawns` を消す（hub が動いていても消してよい。数え直しになるだけ）。`hub.lock` と state dir は消さない。
  - 上の判断に要る記録（`hub.log`、`respawns`）を読めない、または書けないときは、起動せずに終了コード 1（前提の誤り）で終わる。
  - 起動し直した hub が ready の前に失敗したら、最初の起動の失敗（§6.2 の 6）と同じ扱いで、relay は終わる（終了コード 1 か 2）。
  - **上限が効かない場合（D64 の限定）:** 上限が止めるのは、約 3.3 分より短い間隔で落ち続ける速い連鎖まで。それより長い間隔で落ち続ける upstream では、上限は、hub を失った後の次の、条件に当たる要求（上の箇条のきっかけ）での起動し直しを許す（起動し直すたびに承認が出うる）。上限に当たって relay が終わった後に、host か利用者が server を起動し直すと（Cursor（IDE）は 300 秒後に自動で起動し直した。§5.1）、それは最初の起動なので数えず、そのたびに承認が出うる。窓の長さと回数は目安で、ふだんの利用での落ち方を見て直すかを決める（slapex の移行の最初の数日。D108、§13）。
  - 既知の限界: 起動し直しの許可の後に、起動が行われない場合がある（代わりの置き場所の socket に何かが答えた、など）ので、`respawns` が実際の起動より1行多くなることがある（上限は厳しくなる向き）。
  - 起動し直しの間、その要求は、古い hub が止まり終わるのと（lock が空くまで。古い hub の停止の予算は、docker で約 48 秒。D37）、新しい hub の起動（§6.2）を待つ。relay は lock の待ちに別のタイマーを持たない。§6.2 の起動の待ちの予算（140 / 131 秒）は、待ち始めた時刻から数え、この relay が新しい hub を spawn したら、その時刻から丸ごと取り直す（§6.2 の 5 と同じ）。そのため、その要求は、予算の1回分より長く待ちうる。host の要求の期限がそれより短ければ、host の側で失敗に見える。
- **upstream の後始末（`docker rm -f`、プロセスの終了待ちなど）に失敗したら、hub は終了コード 4 で終わり、残っているかもしれないもの（docker はコンテナ名、exec は pid）をログに出す**（D30）。
- hub が異常終了しても、新しい relay の最初の起動か、上の起動し直しの条件を通った relay が、stale を検知して起動し直す。

## 6.4 worktree

- 既定の key の単位は `--show-toplevel`（worktree ごとに別の hub）。`.config/mcp-repo-relay/*.toml` は gitignore されていて worktree ごとに配置されるため、worktree 単位の分離が自然。
- 将来、`--share-worktrees`（`--git-common-dir` 単位）を選べるようにする余地を残す。
