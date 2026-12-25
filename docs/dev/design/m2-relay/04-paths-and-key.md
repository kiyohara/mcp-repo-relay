# 4. repo root、key、state dir、socket のパス

## 4.1 repo root

- `--root <dir>` があれば `state.ResolveRoot(dir)`。なければ、relay の cwd で `state.RepoRoot`（`git rev-parse --show-toplevel`、期限 10 秒）。git worktree では worktree の root になる（README §6.4。worktree ごとに別の hub）。
- `git` は、relay が受け取った環境の PATH を `procenv.CleanPath` に通したものだけで探す（D29 の relay の分。空と相対の要素は使わない。cwd の `git` を拾わない）。見つからなければ「`git` が PATH にない。`--root` を使う」の案内で終了コード 1。PATH は補わない（M3。D20）。
  - **注（2026-12-10。M4 の P5）:** PATH の補完は M3 で入った（PR #73。D92）。relay は、入口で補った環境の PATH で `git` を探す。補うフォルダは末尾に足すので、狭い PATH に `/usr/bin/git` があれば、そちらが先（`docs/design/m3-lifecycle.md` §0.4 の M2-7、§8.2）。
- 結果は `filepath.EvalSymlinks` で realpath にする（README §6.1 の `realpath(repo root)`。macOS の `/var` → `/private/var` などで key が分かれないように）。
- 理由: README §4.2 の決まり（`git rev-parse --show-toplevel`）のまま。`.git` を自分で上にたどる案は、`GIT_DIR` や `safe.directory`、submodule の扱いを自前で真似ることになるので採らない。
- テストは本物の `git` を使わない。偽の `git`（`internal/testutil/fakegit`。Q5a の cli のテストも使うので、package 専用にしない。`rev-parse --show-toplevel` にだけ、`FAKE_GIT_TOPLEVEL` の値を出す sh のスクリプト。ほかの引数は終了コード 64）を PATH の先頭に置き、実行の前に解決先を確かめる（opmock の `RequireFirstInPath` と同じ考え）。本物の `git` での確認（worktree、submodule、`/usr/bin/git` の Command Line Tools の案内が出る Mac）は M4 の手動の確認に足す（§16）。→ 足した（2026-12-07。Q6 = PR #67。`docs/manual-test.md` の §5 の #47 と #49）。

## 4.2 config と key

- config のパスは `--config` があればそれ（絶対パスにする）、なければ `<root>/.config/mcp-repo-relay/<name>.toml`。
- relay は config を最大 1 MiB まで読み（`state.ReadConfig`）、`config.Parse(data, path)` を通す。誤りは `*config.Error` の文言を行ごとに `mcp-repo-relay: ` を付けて stderr に出し、終了コード 1（hub を起動しない。承認ダイアログより前に直せる誤りを出す、の延長）。relay が parse の結果から読むのは `Upstream.Kind` と `Upstream.ReadyTimeout` だけ（待つ時間の計算。§5.5）。
- key は `state.Key(root, name, data)`（sha256 の先頭 16 桁の16進。64 bit）。config の内容（読んだバイト列そのもの。parse の後の値ではない）が key に入るので、空白やコメントの編集でも別の key になる（README §6.1 のとおり）。
- 名前に予約名や形の誤りがあれば終了コード 1（§3.5）。
- 理由（16 桁）: README の「先頭16文字程度」。state dir のパスを短く保ち（§4.4）、衝突は 2^-64 で無視できる。

## 4.3 state dir

- `<Home>/mcp-repo-relay/<key>/`。`Home` は `XDG_STATE_HOME`（絶対パスのとき）か `<HOME>/.local/state`（README §6.1）。どちらも relay が受け取った環境から読む。
- **host の確認（C6）しだいで直しうること（B6 = I2 に添えた但し書き。§14.1）:** この決め方は、host が relay に渡す環境に依る。host ごとに `HOME`、`XDG_STATE_HOME`、`TMPDIR` が違う（または欠ける）と分かれば、state dir と socket の置き場所（§4.4）の決め方を直すことがありうる（同じ key で hub が分かれる。§16 の危険）。Q1 は確認の前に進めるので、そのときは小さな手戻りになる。`state` の作り（§3.1 の宣言、lock、mode の検査）は変わらない見込み【推測】。
- `state.Open` がなければ 0700 で作る。あれば、自分の所有で group と other のビットが 0 であることを確かめ、違えばエラー（終了コード 1。chmod で直さない。fail-loud）。hub の socket の親フォルダの検査（D33）と同じ規則なので、state dir の下の socket は hub の検査を通る。
- M2 で置くもの:

| ファイル | 誰が | 内容 |
|---|---|---|
| `hub.lock` | relay が作り、hub に引き渡す（hub が終わるまで持ち続ける。B1 = L1）。**誰も消さない**（§5.1） | flock（§5.1） |
| `hub.log` | relay が開いて（追記、0600）、hub の stdout と stderr に渡す | hub のログ（M1 の形。upstream の出力は伏せた後） |
| `hub.sock` | hub（`ListenUnix`）。stale なら relay が消す | socket（§4.4） |
| `socket-path` | relay（lock を持っている間だけ） | §4.4 の代わりの置き場所を使うときだけ。socket のパス1行 |
| `start-failed` | relay（lock を持っている間だけ） | 起動の失敗の記録（B7 = F1。§5.8） |
| `respawns` | relay（lock を持っている間だけ） | 運転中の起動し直しの時刻（B2 の K1b。§8） |

- `hub.pid` と `meta.json`（README §6.1）は M2 では作らない。M2 の relay は、生きているかを lock で（B1 = L1）、pid を health の `pid` で知る。M3 の `ps` と `stop` で要るなら、そのときに足す（§16）。
  - **注（2026-12-10。M4 の P5）:** M3 で、記録は `meta.json`（いまの hub）と `leftovers`（持ち越し）の別のファイルになり、`hub.pid` は作らない形に決まった（D95。PR #76、#77）。記録を書くのは、state dir と結びつけた hub だけ（D93）。
- `hub.log` は、M2 では大きさの上限も回転もない（M3 の `logs`。§16）。
  - **注（2026-12-10。M4 の P5）:** M3 でも回転は入れていない。`ps` と `doctor` が大きさを出す（D78。PR #79）。回転は、M4 で本物の upstream のログの量を測ってから決める（D78。`docs/design/m4-github-e2e.md` §6.1）。`logs` は M3 で入った（PR #79。D88、D89）。

## 4.4 socket のパス

- まず `<state dir>/hub.sock`。この長さは `HOME` の長さに依る（`/Users/<user>/.local/state/mcp-repo-relay/<16 桁>/hub.sock` は、ユーザー名が 8 文字で 69 バイト）。macOS の上限 103 バイト、Linux の 107 バイト（M1 の §6.4 の実測）に収まれば、これを使う。
- 収まらないとき（`HOME` か `XDG_STATE_HOME` が深い）は、`<TMPDIR か /tmp>/mcp-repo-relay-<uid>/<hash>.sock`（README §6.1 の「`$TMPDIR` の下に作った 0700 のフォルダ」）。`<hash>` は、`sha256("fallback-socket" + "\0" + state dir のパス)`（`Dir.Path`。key を含む絶対パス）の先頭 16 桁の16進。key だけで決めると、同じ key を別の state dir で使う2つの環境（`XDG_STATE_HOME` が違う、など）で、lock と記録は別なのに socket のパスだけが重なる。長さは `<key>.sock` と同じなので、上限の計算は変わらない（(A)。Q4 のレビューで分かった（2026-12-06）。オーケストレーターの許可。README §10 の D75）。フォルダは relay が 0700 で作り、**`Lstat` で**、symlink でないフォルダで、自分の所有で、group と other が 0 であることを確かめる（ほかのユーザーが先に作っていれば、エラーで止まる。漏れではなく DoS。§16）。`Stat`（symlink をたどる）にしない理由: Linux の `/tmp` で、ほかのユーザーが `mcp-repo-relay-<uid>` を、被害者自身の 0700 のフォルダへの symlink として先に作ると、`Stat` の検査は通り、後で symlink を差し替えて、`socket-path` の記録を読んだ relay を偽の hub につながせうる（token は relay にないが、要求を読まれ、応答を偽られる）【推測。PR #37 のレビューの指摘。試していない】。記録を読むたびにも同じ検査をする（§3.1 の `SocketPath`）。macOS の `TMPDIR` は利用者ごとの 0700 のフォルダなので、当たらない。Linux で `TMPDIR` がないときの `/tmp` の直下には置かない（D33 の注意）。採らない案: Linux で `XDG_RUNTIME_DIR`（`/run/user/<uid>`。0700 で短い）を `TMPDIR` より先に使う（README §6.1 の「`$TMPDIR` の下」の変更になる。`Lstat` の検査で足りる）。
- **選んだパスは `<state dir>/socket-path` に記録する**（hub を起動する relay が、lock を持っている間に書く）。ほかの relay は、`hub.sock` が収まらないときは、自分で `TMPDIR` から計算せず、この記録を読む。理由: host ごとに渡す環境が違いうる（GUI の host と端末で `TMPDIR` が違う、など）ので、各 relay が自分の環境から計算すると、lock は同じ（state dir は同じ）なのに socket のパスが違い、hub が生きているのに health が答えない状態になる。`hub.sock` が収まるかどうかは state dir のパスだけで決まるので、同じ state dir を使う relay の間で食い違わない。
- 記録のパスが上限に収まらない、または `/` で始まらないときはエラー（終了コード 1）。記録が古い（hub がいない）ときは、lock を取った relay が選び直して書き直す。
- `TMPDIR` の下でも収まらなければ、終了コード 1 と「`XDG_STATE_HOME` か `TMPDIR` を短くする」の案内。
- `mcp-repo-relay-<uid>` より上のフォルダにも、state home とその上と同じ検査（ほかのユーザーが途中の名前を差し替えられる置き場所を断る。sticky の `/tmp` と macOS の `TMPDIR` は通る）をする。選ぶとき（作る前と後）と、記録を読むときの両方で、断るときは同じ固定の案内（`chmod g-w`、`chmod go-w`）を出し、記録の中身は引用しない（オーケストレーターの許可（2026-12-06）。PR #44 の Codex の確認の 2）。
