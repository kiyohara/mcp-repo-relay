# 7. 偽の `git`

relay が repo root を求める `git rev-parse --show-toplevel`（`state.RepoRoot`）を、本物の `git` なしで試すための代役。仕様の出どころは設計メモ [m2-relay/](../design/m2-relay/README.md) の §4.1。`internal/state` のテストと、M2 の cli のテスト（relay の入口）が使うので、package 専用にせず `internal/testutil` に置く。本物の `git` での確認（worktree、submodule、Command Line Tools のない Mac の `/usr/bin/git`）は、M4 の手動の確認に回す（設計メモ §16）。→ worktree と submodule は、本物の `git` で確かめた（2026-12-23。[results/m4.md](../results/m4.md) の §9）。Command Line Tools のない Mac は、行わない（仕様 §10 の D109）。

- **POSIX の sh のスクリプト**（`testdata/bin/git`）。開発用のコンテナでは dash、macOS では bash 3.2（sh として）で動く。op のモックと同じく、リポジトリの中のファイルをそのまま使う（`New` が cwd から上にたどって探す。cwd を変える前に呼ぶ）。mode 100755 でコミットしてある。
- **受け付けるのは `rev-parse --show-toplevel` の2つの引数だけ。** ほかの引数（`-C`、`--git-dir`、引数の追加など）は、終了コード 64 と、`git mock:` で始まる stderr（偽物の使い方の誤り）。
- テスト用バイナリを起動し直す形（偽の `docker`）にしないのは、出力が1行だけで、Go で書くほどの検査がないため。`TestMain` に hook は要らない。

## 7.1 使い方

```go
g := fakegit.New(t)                          // スクリプトを探し、呼び出しの記録を t.TempDir() に作る
g.SetToplevel(repo)                          // rev-parse --show-toplevel が出すパス
g.SetExit(128, "fatal: ...")                 // 代わりに、この1行を stderr に出して 128 で終わる（任意。0 で解除）

// 土台の環境変数は、必要なものだけにする。os.Environ() をそのまま渡さない
env := g.Env([]string{"PATH=/usr/bin:/bin"}) // PATH の先頭にスクリプトのフォルダ、FAKE_GIT_* を設定
g.RequireFirstInPath(t, pathOf(env))         // `git` の解決先が偽物であることを、実行の前に確かめる
root, err := state.RepoRoot(ctx, dir, env)
calls := g.Calls()                           // 実行ごとの cwd（pwd の出力）と引数。順番どおり
```

**本物の `git` に届かせないための決まり**（op のモックの §1.1、偽の `docker` の §6.1 と同じ考え）

- 開発機の Mac にも、開発用のコンテナにも、CI にも、本物の `git` がある（`/usr/bin/git`）。偽物を PATH の先頭に置き、**`git` を名前で実行する前に、`g.RequireFirstInPath(t, pathList)` で解決先が偽物であることを確かめる**。`fakegit.Resolve(pathList)` は解決先を返すだけ。どちらも何も実行しない。
- 「`git` が PATH にない」場合を試すテストは、PATH を空のフォルダ（と、`procenv.LookPath` が使わない相対の要素）だけにし、`fakegit.Resolve` の `ok` が false であることを確かめてから実行する。
- 偽物を直接実行するときは `g.Path()`（絶対パス）を使う。`BinDir()` と `Path()` は絶対パスを返す（相対だと `procenv.LookPath` がその要素を使わず、本物に届く）。
- `Env` が返す環境は、その時点の設定で作る。後の `SetToplevel` と `SetExit` は、作り直した `Env` にだけ効く。`base` にあった `FAKE_GIT_*` は捨てる。

## 7.2 環境変数

| 環境変数 | 内容 |
|---|---|
| `FAKE_GIT_TOPLEVEL` | `rev-parse --show-toplevel` が、この値と改行を出す。`FAKE_GIT_EXIT` がない（か 0 の）ときに必須。なければ 64 |
| `FAKE_GIT_EXIT` | 0 でなければ、`FAKE_GIT_STDERR`（なければ本物に似せた `fatal: not a git repository ...`）を stderr に出し、この終了コードで終わる。数でなければ 64 |
| `FAKE_GIT_STDERR` | `FAKE_GIT_EXIT` のときの stderr の1行。テストは、目印の文字列を入れて、エラーにその文字列が入らないこと（git の文言を出さない決まり。設計メモ §3.1）を確かめる |
| `FAKE_GIT_CALL_LOG` | 呼び出しごとに1行を、引数を見る前に追記する（断った呼び出しも残る）。行は、`pwd` の出力と、引数をタブで区切ったもの。テストは、タブと改行を含む引数を渡さない（エスケープしない） |

## 7.3 本物と違うところ

- `rev-parse --show-toplevel` 以外は何もできない。`GIT_DIR`、`safe.directory`、worktree、submodule の扱いは、本物でしか確かめられない（M4 の手動の確認）。→ worktree と submodule は確かめた（2026-12-23。[results/m4.md](../results/m4.md) の §9）。`GIT_DIR` と `safe.directory` は、確かめていない。
- 本物は、git の外で終了コード 128 と `fatal: not a git repository ...` を出す。Command Line Tools のない Mac の `/usr/bin/git` は、インストールの案内を出して 0 でない終了コードで終わる【推測。この文書では試していない】。偽物は、どちらも `SetExit` で作る。relay は終了コードだけを見て、文言で分岐しない。
- 記録の cwd は `pwd` の出力なので、symlink を解いていないことがある。テストは `filepath.EvalSymlinks` を通して比べる。
