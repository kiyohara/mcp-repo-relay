# 手動で確かめる項目

自動テストでは確かめられないことの手順書（README §12 の M4、§15）。確かめたら、結果の欄を埋め、必要なら代役や README を直す。

**本物の `op` を呼ぶ手順は、ユーザーの確認を得てから、ユーザーが在席しているときに行う（CLAUDE.md）。** 承認ダイアログが出る。

## 1. op のモックが想定した挙動を、本物の `op` と照合する

op のモック（[test-doubles.md](test-doubles.md) の §1）は、本物の `op` の出力形式、メッセージ、終了コードを想定で作ってある。hub の `op` provider とそのテストは、この想定に乗っている。本物と違っていたら、スクリプト（`internal/testutil/opmock/testdata/bin/op`）、定数（`opmock.Msg*`）、テスト、test-doubles.md の §1.3 を直す。

### 準備

- 値を見られても困らない、照合用の項目を 1Password に作る（例: vault `Private`、item `mcp-repo-relay-mock-check`、field `token`、値 `github_pat_dummy`）。本物の PAT の項目は使わない。以下では、その参照を `$REF` と書く（`REF='op://Private/mcp-repo-relay-mock-check/token'`）。
- 版を記録する: `op --version`。モックの想定は 2.42.0 の時点のもの（実測ではない）。
- 出力の取り方（値を画面に出さない。stderr と終了コードだけを見る）:

  ```bash
  op read "$REF" >/tmp/op-check.out 2>/tmp/op-check.err; echo "exit=$?"
  cat /tmp/op-check.err                   # メッセージ
  tail -c 1 /tmp/op-check.out | xxd -p    # 末尾の1バイト（改行なら 0a）
  wc -c </tmp/op-check.out                # stdout のバイト数（失敗時は 0 のはず）
  rm -f /tmp/op-check.out /tmp/op-check.err
  ```

### 照合する項目

| # | 場面 | 再現の手順 | モックの想定 | 実測（版、日付） |
|---|---|---|---|---|
| 1 | 成功 | `op read "$REF"` を承認する | stdout は値と改行。stderr は空。終了コード 0 | |
| 2 | 改行なし | `op read -n "$REF"`、`op read --no-newline "$REF"` | stdout は値だけ（末尾が `0a` でない） | |
| 3 | 版の表示 | `op --version` | 版の番号だけの1行（例: `2.42.0`） | |
| 4 | 失敗時の形式 | 5〜9 のどれか | stdout は空。stderr は `[ERROR] YYYY/MM/DD HH:MM:SS <メッセージ>` の1行。終了コード 1 | |
| 5 | 承認を拒否（`denied`） | `op read "$REF"` のダイアログを閉じる（キャンセルする） | `authorization prompt dismissed, please try again`、終了コード 1 | |
| 6 | 承認が時間切れ（`timeout`） | `op read "$REF"` のダイアログを放置する。時間切れまでの秒数も記録する | `authorization timeout`、終了コード 1 | |
| 7 | 存在しない項目（`not_found`） | `op read "op://Private/no-such-item-xyz/token"` | `could not read secret 'op://Private/no-such-item-xyz/token': "no-such-item-xyz" isn't an item in the "Private" vault`、終了コード 1 | |
| 8 | 存在しない vault、存在しない field | `op read "op://NoSuchVaultXyz/item/token"`、`op read "op://Private/mcp-repo-relay-mock-check/no-such-field"` | モックは 7 と同じ形のメッセージしか出さない。本物の文言を記録し、hub が読み分ける必要があるかを決める | |
| 9 | アプリが lock されている、届かない（`locked`） | (a) 1Password アプリを lock して `op read "$REF"`（unlock を求められたら閉じる）。(b) アプリを終了して実行。(c) 設定の「1Password CLI と連携」を切って実行（確認後に戻す） | `connecting to desktop app: read: connection reset, make sure the CLI is correctly installed and Settings > Developer > Integrate with 1Password CLI is enabled in the 1Password app`、終了コード 1。**根拠が弱い想定。** (a)〜(c) で文言が違うはずなので、それぞれ記録する | |
| 10 | 参照の形式が不正 | `op read "Private/item/token"`、`op read "op://Private/item"` | `could not read secret '<参照>': invalid secret reference '<参照>': secret references should match op://<vault>/<item>[/<section>]/<field>`、終了コード 1。承認ダイアログは出ない | |
| 11 | 承認待ちの間に kill | `op read "$REF"` を背景で実行し、ダイアログが出ている間に `kill -TERM`、別の回で `kill -KILL` | モックはシグナルで終わる（終了コードではなく、シグナルによる終了）。本物では、ダイアログが残るか、次の `op read` に影響するかも記録する | |
| 12 | 複数の参照を続けて読む | 別々の参照で `op read` を2回続けて実行する（同じシェルから。次に、別々のプロセスから） | モックは何も想定していない。承認が何回求められるかを記録する。hub が `op read` を参照ごとに呼ぶか、`op inject` でまとめるか（README §5.3）の判断材料 | |

5、6、9 は、先に bizdate の README のトラブルシュート表（README §11-4 と §15 が参照先に挙げている）と突き合わせる。

### モックでは再現できないこと（README §11-4）

| # | 確かめること | 手順 | 実測 |
|---|---|---|---|
| 13 | TTY のない常駐プロセスから `op read` を呼んだときに、承認ダイアログが出るか | hub（M1 以降）を detach して起動する。hub がまだなければ、`nohup sh -c 'op read "$REF" >/dev/null 2>/tmp/op-check.err; echo "exit=$?" >>/tmp/op-check.err' </dev/null >/dev/null 2>&1 &` で代用する | |
| 14 | 承認した後、同じ hub からの2回目の `op read` で承認が求められないか。別の hub からではどうか | 13 に続けて実行する | |
