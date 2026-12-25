# 3. 場面と候補

## 3.1 場面（PR #31 のレビュー役と同じ作り）

共通の作り:
- 偽の listener は、テストのプロセスの中に置く。
- token は `github_pat_dummy` で始まるダミー。偽の listener は、`Authorization` がそれで始まるかだけを数える。

| 場面 | 作り方 |
|---|---|
| S1 | 偽の listener が、子の起動より前に port を持っている（200 を返す） |
| S2 | 子の起動（`upstream process started` の記録）を見てから、1 ms おきに bind を試す。速い子 |
| S3 | S2 と同じで、子は起動から約 400 ms 後に bind する |
| S4 | S1 と同じで、偽の listener は 404 を返し、`ready_path` が空（どの status でも ready） |
| R1 | ready の後、子が listener を閉じてすぐ終わる。偽の listener は 200 µs おきに bind を試し、クライアントは 2 ms おきに POST |
| R2 | R1 と同じで、孫（`/bin/sleep`）が出力の pipe を持ったまま残る |
| R3 | R1 と同じで、子は listener を閉じた後 1 秒生き続ける |
| R4 | hub 自身が止める（ctx の取り消し） |
| D-起動 / D-運転中 | docker の upstream の、起動の窓と運転中・終了の窓 |
| J | **同じ session** のプロセスが `setpgid(0, 子の pid)` で子の group に入り、遅い子（400 ms）より先に bind する。比較のため、別の session（`Setsid`）からも試す |
| G | **Linux で子が `SO_REUSEPORT`** を立てている。同じ uid の相手が、前の確認と後の確認の間に `SO_REUSEPORT` で bind し、接続を受け、閉じる。hook で決定的に作る形と、hook なしの競争の形 |

## 3.2 候補

- **A0** 何もしない（文書だけ直す）。比較の基準。
- **A1** listener の持ち主を OS に問い合わせる。
  - **A1a** process group で、ready のときだけ: `127.0.0.1:<port>` で listen しているソケットが、子の process group のプロセスのものかを1回確かめる。違えば起動の失敗にする。
  - **A1b** process group で、ready と接続ごと: A1a に加えて、upstream への**新しい接続を張るたびに**、張る前と張った後に確かめる。中身は「ready のときに見つけた listener が、まだそこで listen しているか」。違えば、その接続を捨てて、要求を失敗にする。
  - **A1b'** A1b を、レビューで見つかった弱点に合わせて直した形（§5.1.4）。
  - **A1c** uid だけ: listener の持ち主の uid が hub と同じかを見る。
  - **A1d** 受けた側を確かめる（PoC なし。レビューの案）: dial の後、要求を書く前に、この接続の相手側の socket が子の group のプロセスの fd にあるかを確かめる。相手側の socket は、local port が upstream の port、remote port が hub の local port のもの。
- **A2** ready の条件に、子自身の合図を足す（stdout／stderr の決まった行、ファイル、pipe）。config で opt-in。
- **A3** hub が `127.0.0.1:0` で listen し、その fd を子に継がせる（`LISTEN_FDS` の形）。hub は自分の写しを、子の終了を検知するまで持ち続ける。
- **A4** 子に port 0 で listen させ、実際の port を報告させる（出力の行、ファイル）。
- **A5** upstream を unix socket で待たせる。hub は、自分が作った 0700 のフォルダの中の socket に繋ぐ。docker なら socket の bind mount。
- **A6** hub と子だけが知る値で、相手を確かめる。たとえば、ready の応答に nonce を返させる。hub が作った証明書で TLS を張り、pin する。
- **A7** exec では、`[inject.headers]` に secret を使うのを既定で断る。config で明示して了承すれば許す（D28 の「採らなかった案」を弱めた形）。もっと弱い形は warn だけ。
- **A8** 運転中に、upstream への dial が一度 `connection refused` になったら、upstream は終わったとみなし、以後 dial しない。
