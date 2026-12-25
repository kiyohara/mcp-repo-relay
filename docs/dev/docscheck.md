# 文書の確認（docscheck）

`tools/docscheck` は、リポジトリの `*.md` の、リンクと決まりを確かめる。`scripts/dev.sh check` と CI の Linux の job で、毎回走る。文書だけを直したときは、これだけを走らせてもよい。

```sh
scripts/dev.sh go run ./tools/docscheck
```

問題は、`path:line: message` の形で1行ずつ出る。終了コードは、問題がなければ 0、あれば 1、確かめられなければ 2。

## 見るもの

- **リンク:** `[text](path)`、`![alt](path)`、`[text][ref]` と `[ref]: path`、`<a href>`、`<img src>`。指す先のファイルかフォルダがあること（大文字と小文字も区別する）。`http:`、`https:`、`mailto:` は見ない。通信はしない。
- **アンカー:** `path#anchor` と `#anchor`。GitHub が見出しに付ける名前か、`<a id>`、`<a name>` にあること。
- **決まり:** `tools/docscheck/rules.go` の表で、ファイルごとに決める（大きさの上限、設計判断の番号と `§` を書かないこと、リンクを張ってはいけないフォルダ）。いまの表は次のとおり。

| 対象 | 上限 | 番号と `§` | `docs/dev/` へのリンク |
|---|---|---|---|
| 人間向け（`README.md`、`README.ja.md`、`SECURITY.md`、`CHANGELOG.md`、`docs/*.md`） | 20KB | 書かない | 張らない（入口の `docs/README.md` を除く） |
| AI と開発者向け（`docs/dev/**`） | 60KB | 書いてよい | 張ってよい |

コードブロック、インラインのコード、HTML のコメントの中は見ない。`bin/`、`dist/`、`.claude/worktrees/`、`.orch-out/`、`testdata/` の下の文書も見ない。

## 決まりを変える

`rules.go` の `rules` に、対象のファイルと決まりを書く。`docs/*.md` は直下だけ、`docs/dev/**` は下の全部を指す。決まりから外す文書は、`except` に書く。どの文書にも当たらない対象は、エラーになる（ファイルを移したときに、決まりが黙って外れないように）。
