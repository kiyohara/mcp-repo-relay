# 6. 確認が失敗したときの振る舞い

## 6.1 起動のとき（判断点 1 = (a)）

- 決定（2026-12-05）: **止まるだけ。** `StartExec` が子を止め（いまの後始末の経路）、`StageOwner` で戻る。hub は `PhaseUpstream`（終了コード 2）で終わる。
- 費用: secret の解決は起動の前にある（手順 5。port を選ぶのは手順 6、起動は 7）。そのため、**起動のときの確認で終わるたびに、次の hub の起動で 1Password の承認がもう一度出る**（調査メモは、この費用を運転中についてだけ書いていた）。`op` の secret がない config（`env:` だけ、または secret なし）では、この費用はない。relay は ready の前の失敗では起動し直さない（relay のメモ §5.7、§8、§11.3 の 3）ので、承認がもう一度出るのは、host が server を起動し直す1回につき1回。
- 新しい port で起動し直す案（hub の中で、secret を持ったまま。承認は出ない）は採らなかった（理由は §10.5.1）。実際の衝突の頻度は測っていない（M4 で起きるかを見る）。

## 6.2 運転中（判断点 2 = (a)、判断点 3 = (a)）

- 決定（2026-12-05）: **(i) latch を立て、以後の `Dial` を dial せずに断る。(ii) upstream が自分の子を止め始める**（`Stop` と同じ terminate の経路。SIGTERM → `StopGrace` → SIGKILL。ただし `Stop` の呼び出しには数えない。§5.1 の「latch による自己停止と `Err`」）。`Done` が閉じ、`Err` は `*OwnerError`（`ErrNotVerified` を包む）。(iii) `hub.Run` は、いまの「upstream が自分で終わった」の経路を通る（`Drain` しない。`Stop` で残りを確かめる。`PhaseRuntime` で、`cause` は nil でない。終了コード 3）。~~hub の側の select は変えない。~~ hub の側の select に、`hub.Server` が `Dial` の `ErrUpstreamNotVerified` を見た印を足す。印を見たら、`Run` は `Stop` で latch の止め方の結果を受け取る（`Stop` はそれを共有する）。子が止まって `Done` が閉じれば、上のとおり `PhaseRuntime`（終了コード 3）。止め方が終わりを確かめられず（`ErrLeftBehind`）、`Done` が閉じなければ、`Done` を待たずに `PhaseCleanup`（終了コード 4）で終わり、socket を消す（固定の行（§6.3 の 4）も出す）【(A)。O2 のレビューで分かった（2026-12-06）。オーケストレーターの許可。前の版は `Done` だけを待ち、この場合に `Run` が終わらなかった】。
- 理由: R3 の形（子が listener を閉じて生き続ける）では、要求だけを断ると、新しい接続がすべて失敗し続け、利用者が気づきにくい（調査メモ §9 の判断点 4）。latch がないと、当て逃げ（G）を次の dial でまた試せる。D26 と揃う。
- 費用: (a) hub が止まるたびに、次の hub の起動で 1Password の承認がもう一度出る（D26 と同じ引き換え）。(b) 開いている接続（確認を通って張った、本物の upstream への接続）の要求は、子が止まると切れる。(c) 確認そのものが一時的に失敗する頻度は分かっていない。Linux は `/proc` の読みの失敗（fd の使い切りなど）と、`/proc/net/tcp` の読みの途中の表の変化（重なりは §3.2.2 で吸収する。それ以外の形は分かっていない）、macOS は libproc が errno を返さないので理由を分けられない（§3.3.4）。多ければ厳しすぎる。
- **起動し直しが続く場面（relay のメモ §11.2 の 3）:** ready の後に決まって確認を落とす upstream（ready の後に `SO_REUSEPORT` を立てる、listener を作り直す、など。R2 を後から破る形）や、port に居座る相手（子が listener を閉じた後に port を取り続ける同じユーザーの相手）では、hub は毎回 ready の後に止まる。relay は、運転中に hub がいなくなれば次の要求で起動し直し、上限で止める（relay のメモ §8）。上限は relay のメモの B2 の K1b（ユーザーの決定。見せた文面は「回数の上限は server ごとに数える（10分に3回まで）」。数え方の細部（key ごとに state dir で数える）は relay のメモ §8。上限がすべての場合には効かないことも、ユーザーに見せてある。§10.1.1）。確認の失敗で止まった hub の後は、hub が `hub.log` に出す固定の行（§6.3 の 4）を relay が読み、起動し直さずに終わる（口 (iii)。relay のメモ §8 の読み方。K1b（口 (iv)）と併せる。オーケストレーターの決め。§10.1.3、§10.3.1）。K1b は、その行のない連鎖（落ち続ける upstream など）を止める。
- DoS: 行の絞り方（§3.2.2）で、`[::]` の v6only を並べられても止まらない（同じ uid で並べた場面を【実測】。別の uid が並べられるのが v6only だけであることは【レビューの実測】で、その組み合わせからの見込み）。同じユーザーの相手は、port に何かを並べて止められるが、その相手は hub の socket にも届く（README §7 の「relay と hub の通信」）ので、新しく得るものはない。

## 6.3 hub が返すものの順番（運転中に断ったとき）

1. 断った要求: 502 `upstream_not_verified`（`proxyError`。背景の dial なら誰にも返らない）。
2. latch の後、`Done` が閉じるまでの要求: 502 `upstream_not_verified`。`hub.Server` は、`Dial` が `ErrUpstreamNotVerified` で断ったのを見た時点で idle の接続を閉じ、それ以後の要求を入口で断る（dial しない。idle の接続も使わない。`Activity` には数えない）【(A)。O2 の実装で分かった（2026-12-06）。オーケストレーターの許可。前の版は「入口の確認は通り、`Dial` が即座に断る」で、idle の接続を使う要求が `Dial` を呼ばないことを見ていなかった】。`Server` がそれを見る前に入口を通った要求は、前の版のとおり `Dial` が断る（確認を通って張った接続を使えば、子に届く）。
3. `Done` の後: 503 `upstream_exited`（いまのまま）。health は `upstream_exited`。
4. hub の終了: 終了コード 3（判断点 3 = (a)）。ログに §5.4 の error の行と、**level ERROR**（slog の text の行で `level=ERROR`）の行 `msg="the upstream was stopped because its port could not be verified"` を出す（§5.1。いまの `the upstream exited while the hub was running`（同じく ERROR）の代わり）。この行には属性を付けない（理由や port、pid は §5.4 の error の行に出す）。【(A)。O2 のレビューで分かった（2026-12-06）。オーケストレーターの許可】latch の止め方が子の終わりを確かめられず、子が残りうる場合（§6.2）も、この行を出し、終了コードは 4（`PhaseCleanup`）になる。relay は、行を「確認で止めた」の印として、終了コードを後始末の結果として読む。
   - **relay との契約（口 (iii)。オーケストレーターの決め、2026-12-05。§10.1.3、§10.3.1）:** relay は、起動し直す前に `hub.log` の前の hub の分から、この行を読む（relay のメモ §8。行頭の2つ目の欄がちょうど `level=ERROR` で、`msg` が上の文と一致する行）。そのため、**level（ERROR）と文（上の固定の文字列）の両方が、2本のメモの間の契約になる。** どちらかを変えるときは、relay のメモと同時に変える。
   - この文は、英語の固定の文字列で、upstream が決められるバイト列（応答の中身、ヘッダ、それを引用するエラーの文言）も、token を書きうる config の値（`[inject.headers]` と `[inject.env]` の値、`args`）も、`env:` の参照の名前も含まない（D34、CLAUDE.md の「secret の扱い」）。そのため、relay がこの行を自分の stderr に写しても（relay のメモ §5.7 の写し方）、secret や upstream のバイト列は出ない。

- **latch から `Done` までの health:** 【(A)。O2 の実装とレビューで分かった（2026-12-06）。オーケストレーターの許可】`hub.Server` は upstream の latch そのものは知らない。自分の `Dial` が `ErrUpstreamNotVerified` を見た時点から、/mcp を入口で断り（2）、`Run` に印を知らせる（§6.2）が、health は変えない。そのため、latch から `Done` までの間（最長で `StopGrace` の既定 5 秒と後始末の時間）の `GET /_relay/health` は `ok` を返す。その間に来た relay は hub を再利用しうるが、要求は 502 `upstream_not_verified`、続いて 503 `upstream_exited` で断られ、トークンは流れない。**受け入れる**（health に状態を足すと、relay との契約が増える。relay は知らない code を hub の失敗として扱う）。間が問題になると分かったら、`hub.Server` の印（上）を health に映す形を検討する。
