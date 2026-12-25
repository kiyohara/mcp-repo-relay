# 8. PATH の補完（O-3 の H1。D20）

## 8.1 形

- `procenv.CompletePath(env, dirs)`（§3.4）は要素を足すだけで、除かない（除くのは `CleanPath`。D29）。
- **適用する場所:** cli の入口で、自分が使い、子に渡す環境を1回組み立てる。relay（`relayMain` の環境）、hub（`RunOptions.Env`）、運用コマンド。自分のプロセスの環境（`os.Setenv`）は書き換えない。いまのコードは、解決も子への受け渡しも明示の環境で行う（D29）ので、組み立てた環境が、自分の PATH を補ったのと同じ働きをする【読: README D20、D29】。
- relay は補った環境を hub に渡すので、hub の補完は何も足さない。hub は、足したフォルダをログに1行出す。

## 8.2 帰結

- relay の `git` の解決も補った PATH になる（M2-7）。末尾に足すので、狭い PATH に `/usr/bin/git` があれば、そちらが先（D20 の引き換えのまま）。
- `PATH=`（空）や PATH がない環境: hub と relay 自身の解決は、もとから空と相対の要素を使わない【読: `internal/procenv/procenv.go` の `LookPath`】。補完の後は、子に渡す PATH が空でなくなる。exec の `[inject.env]` の `PATH`（D38）には補完を当てない。
- **実装での決め（PR #73）:** 足すフォルダがないとき（テストの `completeDirs` が空のときを含む）は、ない PATH はないまま（§3.4 の注）。hub は、実際に足したときだけ `level=INFO msg="added directories at the end of PATH"` の行を出し、欄は `added=`。relay は行を出さない。relay が起動した hub は、relay が補った環境を受けるので、ふつうは何も足さず、この行もない。この行は、`--state-dir` の結びつけより前に出ることがある。`internal/cli` の `TestMain` は、どの役でも最初に `completeDirs` を空にし、補完のテストは専用の子の役で行う。分かっている限り: GUI から起動した host では試していない（M4）。

## 8.3 テストの差し替えの口

- 補うフォルダは `internal/cli` の unexported な変数 `completeDirs`。`internal/cli` の `TestMain` が、どの役でも最初に空にする（この Mac の `/opt/homebrew/bin` の本物の `op` に届かないため。D20）。`CompletePath` は引数だけを読むので、表のテストで確かめる。
