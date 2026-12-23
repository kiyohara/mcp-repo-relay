# M5（配布）の設計メモ

M5（README §12）の、release の形と手順。2026-12-24 に書いた。決定は README §10 の D123〜D128。ユーザーの判断がまだ要る点は §6。

**ひとことで:** `v*` の tag を push すると、GitHub Actions の中の GoReleaser が、GitHub Release を作り、`kiyohara/homebrew-tap` の cask を更新する。

## 1. 配布の形

| 点 | 形 |
|---|---|
| 版 | 最初は `v0.1.0`（D125） |
| 対象 | darwin / linux × amd64 / arm64。`CGO_ENABLED=0`、`-trimpath`、`-s -w` |
| 版の埋め込み | `internal/version.version` に `v{{ .Version }}` を入れる。`mcp-repo-relay version` は `mcp-repo-relay v0.1.0` と出る（`go install` で入れたときと同じ、`v` つきの形） |
| archive | `mcp-repo-relay_<版>_<os>_<arch>.tar.gz`。中身は、バイナリ、`LICENSE`、`THIRD_PARTY_LICENSES` の3つ。README は大きいので入れない |
| checksum | `mcp-repo-relay_<版>_checksums.txt`（SHA-256） |
| 第三者のもの | 配るバイナリに入るのは、`github.com/BurntSushi/toml`（MIT）と、Go の runtime と標準ライブラリ（BSD）。MCP の Go SDK は入らない（テストと `tools/` だけ） |
| Homebrew | cask（D124）。macOS だけ。入れた後に、quarantine の属性を外す |
| release の本文 | `CHANGELOG.md` へのリンクだけ。GoReleaser の自動の一覧は、`progress.md` の commit で埋まるので使わない。`CHANGELOG.md` は後の PR で作り、最初の tag はその後に打つ |
| 起動 | `v*` の tag の push だけ（`.github/workflows/release.yml`） |
| 権限と secret | `contents: write` と、tap に書く credential 1つ（Actions の secret。名前は `HOMEBREW_TAP_TOKEN`） |
| 公開の前の守り | `go test ./...` と、tap の credential が生きているかの確かめ。どちらかが落ちれば、何も公開しない |
| 設定の検査 | `.goreleaser.yaml`、release の workflow、`go.mod`、ライセンスのファイルを変える PR で、`goreleaser check` と、公開しない `release --snapshot`（`.github/workflows/release-check.yml`） |
| 版の固定 | action は commit の SHA、GoReleaser は `v2.20.7`。上げるときは、2つの workflow を同じ PR で変える（検査が、その PR で新しい版を試す） |

**secret に届く道:**

- release の workflow は、tag の push でしか動かない。PR でも、手動でも動かない。fork からは、このリポジトリに tag を push できない。
- 検査の workflow は PR で動くが、secret を使わず、権限は `contents: read`。GitHub は、fork の PR の workflow に secret を渡さない。
- 残る道: このリポジトリに書ける人は、workflow を書き換えれば、登録した secret を読める（GitHub の文書）。いま書けるのは、ユーザーと、その権限で動くエージェントだけ。credential の権限を tap だけに絞るのは、このため。

## 2. release の手順

| 順 | すること | だれが | 先に要るもの |
|---|---|---|---|
| 0 | tap に書く credential を作り、secret に登録する（最初と、期限が切れたときだけ。§3） | **ユーザー本人だけ** | §6 の 1 |
| 1 | 版の番号の案と、`CHANGELOG.md` の PR を作る | エージェント | - |
| 2 | その PR を merge する | エージェント | ユーザーの承認 |
| 3 | tag を打つ commit が `main` にあり、その commit の CI が通っていることを確かめる。`progress.md` だけの commit には CI の結果がないことがあるので、そのときは直前の commit の結果を見る | エージェント | - |
| 4 | 署名つきの tag を作り、push する | エージェント | **ユーザーの承認（版と commit を示して聞く）** |
| 5 | workflow が、テスト、build、公開、cask の更新を行う | GitHub Actions | - |
| 6 | release の本文、archive の数、checksum、cask の版と SHA-256 を、`gh` で確かめて報告する | エージェント | - |

## 3. ユーザーが行うこと（credential。§6 の 1 で推奨を選んだとき）

1. GitHub の Settings → Developer settings → Fine-grained tokens で、token を1つ作る。対象は `kiyohara/homebrew-tap` だけ、権限は Contents の Read and write だけ。
2. 自分の端末で `gh secret set HOMEBREW_TAP_TOKEN --repo kiyohara/mcp-repo-relay` を実行し、聞かれたら貼る。

値は、エージェントに見せない。ファイルにも、コマンドの引数にも書かない。

## 4. 失敗したとき

**決まり: tag を別の commit に付け直さない。公開した版を、同じ番号で作り直さない。直して、次の番号（`v0.1.1`）にする。**

| 落ちた所 | 外から見える状態 | すること |
|---|---|---|
| テスト、credential の確かめ、build | 何も公開されていない | 直さずに通る見込み（たまに落ちるテスト、credential の期限切れ）なら、同じ workflow を走らせ直す。コードか設定を直すなら、次の番号 |
| archive の upload の途中 | GoReleaser は draft で作ってから upload するので、公開されていない。draft が残る | ユーザーの承認を得て draft を消し、走らせ直す（消さないと、draft がもう1つできる） |
| cask の更新（release の公開の後） | GitHub Release は公開済み。`brew` は前の版のまま | 原因を直し、次の番号にする。走らせ直しても、同じ名前のファイルがあるので upload で落ちる |
| 公開した後に、不具合が見つかった | 公開済み | 次の番号。急ぐときは、ユーザーの承認を得て、tap の cask を前の版に戻す |

## 5. 更新のときの注意（`brew upgrade`）

- **動いたままの hub は、古い版のまま。** relay は hub の版を比べないので、更新の後も、古い hub が idle で終わるまで使われる。README に「更新の後は `mcp-repo-relay stop`」と書く（後の PR）。
- **動いたままの relay は、次に hub を起動するとき、新しい版を起動する見込み。** relay は、自分のパス（`os.Executable`）で hub を起動する。macOS では、これは起動に使った link のパスを返す（この Mac で試した）。Homebrew の link は、更新で新しい版を指し直す【推測】。古い relay と新しい hub の組は、試していない。
- どちらも、`v0.1.1` を出すときに確かめる。

## 6. ユーザーの判断が要る点（4件）

### 1. Homebrew の置き場（tap）に書くための鍵を、どの形にするか

release のとき、GitHub Actions が、別のリポジトリ `kiyohara/homebrew-tap` を書き換える。そのための鍵が1つ要る。

- **(ア) tap だけに書ける token（fine-grained PAT）、期限 1 年（推奨）。** GitHub の画面で1つ作るだけで済む。漏れても、書けるのは tap だけで、1 年で止まる。引き換え: 1 年ごとに作り直す。切れていれば、release は公開の前に止まる。
- (イ) 同じ token を、期限なしで作る。作り直しは要らない。漏れると、気づいて消すまで使える。
- (ウ) tap だけに書ける SSH の鍵（deploy key）。期限はない。鍵を作る手間が増え、設定も変える（このメモの PR の後に、もう1つ PR）。

### 2. 完了条件の「slapex の設定から動く」を、何で満たすか

M5 の完了条件は「`brew install` で導入でき、slapex の設定から動く」。

- **(ア) slapex を実際に移行するときの、最初の host 1つで tool が答えれば、満たしたとする（推奨）。** 立ち会いが1回で済む。引き換え: M5 の完了は、移行を始めるまで待つ（README §13 は「M5 の後に移行」なので、最初の1つだけ先に始めることになる）。
- (イ) M4 の S3 と同じ、slapex の使い捨ての複製で確かめる。移行を待たずに M5 を閉じられる。引き換え: スクリプトの変更と、立ち会いが1回増える。

### 3. Intel の Mac 向けのバイナリを、配る前に実行して確かめるか

ビルドと静的な検査はしているが、実行したことがない。この Mac（Apple silicon）には、Intel のバイナリを動かす仕組み（Rosetta）が入っていない。

- **(ア) 検査の workflow（§1 の「設定の検査」）に、GitHub の Intel の Mac でテストを走らせる job を足し、最初の release の前に1回通す（推奨）。** 公開のリポジトリなので無料。その後も、release の設定か Go の版を変える PR で走る。引き換え: CI の変更の PR が1つ増える。
- (イ) 確かめずに配り、「Intel の Mac では動かしていない」と README に書く。
- (ウ) Intel の Mac 向けは配らない。

### 4. 公開した版を、後から差し替えられないようにするか（GitHub の設定）

いまは、tag も、release のファイルも、書ける人なら後から差し替えられる。

- **(ア) GitHub の「immutable releases」を有効にする（推奨）。** 公開した release のファイルと tag が固定され、同じ番号は二度と使えない（§4 の決まりを、GitHub が守らせる形）。release の出どころの証明も自動で付く。引き換え: 失敗した版も直せないので、必ず次の番号になる。
- (イ) `v*` の tag の、移動と削除を禁止する ruleset を入れる。tag は守れるが、release のファイルは差し替えられる。
- (ウ) 入れない。§4 の決まりだけで守る。

## 7. 完了条件の確かめ方

1. ユーザーの承認を得て、エージェントが、この Mac で `brew install --cask kiyohara/tap/mcp-repo-relay` と `mcp-repo-relay version` を実行する。macOS の警告なしに、版が出ること。
2. README §12 の文面どおりの、`--cask` のない形でも入ること。
3. slapex の設定から動くこと（§6 の 2）。
4. 結果を `docs/results/` に残す。

README には、全部の名前（`kiyohara/tap/mcp-repo-relay`）で書く。Homebrew は、公式でない tap に明示の信頼を求め、全部の名前で入れると、その1つだけが信頼されるため。

## 8. 確かめたものと、確かめていないもの

**公式の文書かソースの原文で確かめた（2026-12-24。GoReleaser は v2.20.7、Homebrew は 7.0.22 の tag の原文）**

- `homebrew_casks` の鍵、`install_steps`、quarantine の注意、formula の非推奨。[casks](https://goreleaser.com/customization/publish/homebrew_casks/)、[deprecations](https://goreleaser.com/resources/deprecations/)
- archive、checksum、changelog、release の本文、snapshot の鍵。[archives](https://goreleaser.com/customization/package/archives/)、[changelog](https://goreleaser.com/customization/publish/changelog/)、[releases](https://goreleaser.com/customization/publish/scm/)
- 公開の順（draft → upload → 公開 → cask）と、tap の credential が使われる時点、走らせ直したときの動き。GoReleaser のソース（`internal/pipe/publish/publish.go`、`internal/pipe/cask/cask.go`、`internal/client/github.go`）
- `GITHUB_TOKEN` はほかのリポジトリに書けないこと。action の版の固定と checksum の照合。[actions](https://goreleaser.com/customization/ci/actions/)、[goreleaser-action](https://github.com/goreleaser/goreleaser-action)
- Homebrew の `run` の step と `{{staged_path}}`、tap の信頼、`--cask` なしでも、同じ名前の formula がなければ cask が選ばれて信頼されること（`cli/named_args.rb`、`trust/taps.rb`）。[Cask Cookbook](https://docs.brew.sh/Cask-Cookbook)、[Tap Trust](https://docs.brew.sh/Tap-Trust)
- GitHub: fork と secret、書ける人が secret を読めること、[immutable releases](https://docs.github.com/en/code-security/concepts/supply-chain-security/immutable-releases)、[deploy key](https://docs.github.com/en/authentication/connecting-to-github-with-ssh/managing-deploy-keys) に期限がないこと、[secure use](https://docs.github.com/en/actions/reference/security/secure-use)

**動かして確かめた**

- 検査の workflow（PR #106 の CI）: `goreleaser check` と snapshot が通ること。archive が4つで、中身がどれも §1 の3つであること。linux/amd64 のバイナリが、埋め込んだ版を出すこと。4つとも Go 1.26.11 で作られること。cask の文が Ruby として読めること。
- この Mac（arm64）で、release と同じ flag のバイナリが `version` を出すこと。同じ `-s -w` で作った `internal/upstream` のテストが通ること。
- `xattr -dr` は、属性がないファイルでも 0 で終わること（`run` が失敗すると、install が止まるため）。

**確かめていない【推測】**

- release の workflow の全体（tag を打つまで動かない）。期限の切れた token で、credential の確かめが落ちること。書けない token は、この確かめを通ってしまう。
- cask での install、quarantine が外れること、`brew upgrade` の動き（slapex は、同じ step で動いている。ただし、生のバイナリで配っている）。
- 古い Homebrew での install（cask の `zap :not_required` は 7.0.11 から）。
- Intel の Mac と、Linux の arm64 での実行。
