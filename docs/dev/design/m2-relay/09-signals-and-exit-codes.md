# 9. signal、終了コード、stderr

## 9.1 signal（S13、D45 の relay の分）

- relay の入口（`internal/cli` の `runRelay`）で捕まえる（D45 と同じ理由: テストが入口を直接呼ぶ）。signal の扱いは `main.go` に置かない（前の版は「`main.go` は変えない」。PR #62 は、`cli.Run` に `stdin` を渡すために `main.go` を変えたが、signal は置いていない）。
- SIGINT、SIGTERM、SIGHUP: 1回目で穏やかに止まる（stdin を読むのをやめ、待っている要求を取り消し、§6.7 の形で `DELETE` を試みて（`DELETE` 自体の期限は 1 秒。送れない場合は §16）、終了コード 0）。入口は、それを最大 1.5 秒待つ（下の `signalGrace`）。前の版は「session があれば DELETE を送って（期限 1 秒）」「全体の上限は約 1 秒」（Q5a の実装に合わせて直した。2026-12-07。PR #63 の Codex の照らし合わせ）。**2回目は、すぐに終わる**（hub と違い、relay には最後まで済ませる後始末がない。hub は止めない）。hub の処理（`stopOnSignals`）は流用しない（2回目を無視する作りなので）。
- hub の起動を待っている間の signal も同じ（hub は止めない。§5.5）。
- **入口の確定した形（Q5a の実装。PR #62。2026-12-07）:**
  - 1回目の signal: 入口は仕事を取り消し（`cancel()`）、入口の仕事（`relayMain`。その中の `relay.Run`）が戻るのを、最大 `signalGrace`（既定は `defaultSignalGrace` の 1.5 秒。`DELETE` の 1 秒と余裕。`internal/cli/relay.go`）待つ。上限を過ぎたら、待たずに終了コード 0 で戻る（stdout を読まない host が、relay の書き込みを止めうるため）。
  - 2回目の signal: すぐに終了コード 0 で戻る（後始末の途中でも）。
  - 1回目の signal の `DELETE` は、§6.7 の形で試みる。stdout への書き込みが詰まっている間は送られない（§16 の Q5a の分かっている限り）。
  - **signal の後の終了コード（オーケストレーターが 2026-12-07 に決めた。PR #62 のレビューの I1、I3）:** 入口が最初の signal を扱うときに、すでに届いていた結果は、その終了コード。それより後に届いた結果、2回目の signal、猶予の満了は、どれも終了コード 0（後に届いた結果は、`relay.Run` の `*relay.Error` も、入口の手順の失敗も）。実装では、`awaitRelay` が signal を受けたときに `done` を待たずに1回だけ確かめ、空なら印を立ててから `cancel()` を呼ぶ。そのため、確かめた後で `cancel()` の前に届いた結果も 0 になる（`internal/cli/relay.go`）。signal と結果がほぼ同時なら、確かめた時点で届いていた結果だけが、その終了コードになる（その結果は signal で起きたものではなく、外からは「結果が先に来た」と区別できない）。§5.7 の細部の「Q5a も付け替えない」は、これで取り下げた。
  - `os.Stdin` と `os.Stdout` は閉じない。まだ読み書きしているものは、プロセスの終わりとともに終わる。
  - signal の channel は、入口が戻るときに `signal.Stop` で放す（同じプロセスで呼んだ側に返すため）。入口が放すのは、自分の2つの channel（SIGPIPE と、止まる signal）だけ。入口が戻ってからプロセスが終わるまでに来た signal は、ふつうの CLI では既定の動き（止まる signal ではプロセスの終わり）になり、プロセスが signal で終わりうる（§16）。
  - 標準の `log` の向け先は、入口が戻っても戻さない（hub の入口と同じ。relay の `http.Transport` が、その後にも書きうるため。§9.3）。
- SIGPIPE: D46 と同じ形（誰も読まない channel で `Notify`）。stdout と stderr の書き込みは EPIPE を返すだけになる。
- relay は、自分が起動した hub に signal を送らない。例外は §5.5 の時間切れの SIGTERM だけ。

## 9.2 終了コード

| 終了コード | 意味 | `relay.Error` の Kind |
|---|---|---|
| 0 | stdin が閉じた、host が stdout を閉じた、signal で止まった（入口が signal を扱った後は、Kind と結果の有無を問わない。下の「signal の後の結果」） | （nil。signal を扱った後は、どの Kind でも） |
| 1 | コマンドラインの誤り、予約名、repo root が分からない、config がない・読めない・誤り、state dir が自分だけのものでない、socket のパスが収まらない、socket に別の key の hub がいる、**hub が ready の前に終了コード 1 で終わった**（自分が起動した hub か、`start-failed` の記録で知った別のセッションの hub。運転中の起動し直しのときも）。**Q5b の反映で足した（2026-12-07）:** 起動の前の state の失敗（§5.7 の細部にある前からの決まりで、この表には書いていなかった）。運転中の起動し直しの口が、決めるために要る state（`hub.log`、`respawns`）を読めない、書けない（§8 の「口の中の順番と戻り値」。オーケストレーターが 2026-12-07 に決めた。PR #64 のレビューの C1） | KindPrecondition（と cli 自身の誤り） |
| 2 | hub を ready にできなかった（hub が ready の前に 1 以外で終わった、待つ時間を超えた、別のセッションの起動が 1 以外で失敗した。運転中の起動し直しのときも） | KindStart |
| 3 | 運転中に hub か session を失い、続けられない（§6.4、§8。起動し直さない場面と、起動し直しの上限に当たった場面） | KindLost |

- **signal の後の結果（オーケストレーターが 2026-12-07 に決めた。§9.1）:** 入口が最初の signal を扱うときに、すでに届いていた結果は、その終了コード。それより後に届いた結果、2回目の signal、猶予の満了は、どれも終了コード 0（「signal で止まった」）。上の表の Kind と、結果があるかによらない。中継は、`ctx` が終わった後の `connect` の失敗を捨てて nil を返し（§13.3 の Q5a）、入口の手順（`relayMain` の `fail` を通る失敗）も、`ctx` が終わった後は stderr に書かずに 0 を返す（`internal/cli/relay.go`）。starter が stderr に書いた行と、`start-failed` の記録は残る（§5.7）。
- `--help` は 0（hub と同じ）。README §8 の「0 = 正常、1 = 設定や前提のエラー、2 = hub の起動失敗や承認 timeout」に合う。3 は足す（§15）。
- host は終了コードをふつう見ない【推測】。利用者に見えるのは stderr（host のログ）。

## 9.3 stderr

- relay が書く行は、どれも `mcp-repo-relay: ` で始まる（usage を除く）。slog は使わない（relay のログは少なく、利用者が host のログで読むので、文の形にする）。例外は §5.7 で `hub.log` から写す行で、hub の行をそのまま写し、前に relay の1行、最後に `hub.log` のパスの1行（どちらも接頭辞つき）を置く（(A)。Q4 の実装で分かった（2026-12-06）。オーケストレーターの許可）。
- 出すもの: 起動の待ちの1行（§5.5）、起動の失敗と `hub.log` から写した行（§5.7）、hub を失ったこと、通知の失敗（§7.2）、relay の不具合と思われる応答（§7.1）、stdin の途中で切れた行。
- 出さないもの: §3.2 の規則のとおり。要求ごとのログは出さない（M2 では debug の口も作らない）。
- 標準の `log` は、relay の入口で、中身を出さず固定の1行だけを出す writer に向ける（hub の `withheldLogWriter` と同じ形。relay の `http.Transport` が、hub ごしに届いた upstream のバイト列を `Unsolicited response` で引用しうるため。D34 の考えを relay に当てる）。
- **入口の確定した形（Q5a の実装。PR #62。2026-12-07）:** 入口は stderr を1回だけ lock つきの writer で包み、標準の `log` の writer（固定の1行 `msgRelayStandardLogWithheld` を書く `relayLogWriter`）、cli の診断の行、`relay.Options.Stderr` が、その同じ writer に書く（オーケストレーターが 2026-12-07 に決めた。PR #62 のレビューの I7）。`relay.Run` の中の包み（起動と中継が共有する lock つきの writer。§13.3 の Q5a）も残る（同じく、オーケストレーターの判断）。`slog.SetDefault` は使わない。
- **フラグの誤り（Q5a の実装。PR #62 のレビューの I4 を受けて直した形）:** `flags.Parse` が失敗したとき、`flag` の文言（引数を引用し、改行も含みうる）は出さず、固定の1行（「the flags are not valid」）と usage を出して終了コード 1。フラグの後の余分な引数、明示的に空の `--config`、`-` で始まる最初の引数も、引数を写さずに、それぞれ別の固定の1行と usage で終了コード 1（§3.5）。relay のフラグの `--help` は usage を出して 0。第1引数の `-h`、`--help`、`--version` は、relay の入口より先に `cli.Run` が扱う。
- `*relay.Error` でないエラー（`relay.Run` の契約の外）は、型の名前だけを出して終了コード 1（`relayExitCode`）。
