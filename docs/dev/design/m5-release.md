# M5（配布）の設計メモ

M5（README §12）の、release の形と手順。2026-12-24 に書いた。決定は README §10 の D123〜D133。

**ひとことで:** `v*` の tag を push すると、GitHub Actions の中の GoReleaser が、GitHub Release を作る。安定版の tag（`v0.1.0` など）なら、続けて `kiyohara/homebrew-tap` の cask を更新する。prerelease の tag（`v0.1.0-rc1` など）では、cask を更新しない。

## 1. 配布の形

| 点 | 形 |
|---|---|
| 版 | 最初は `v0.1.0`（D125） |
| 対象 | darwin / linux × amd64 / arm64。`CGO_ENABLED=0`、`-trimpath`、`-s -w`。Intel の Mac 向けは、実行して確かめずに配る（D131） |
| 版の埋め込み | `internal/version.version` に `v{{ .Version }}` を入れる。`mcp-repo-relay version` は `mcp-repo-relay v0.1.0` と出る（`go install` で入れたときと同じ、`v` つきの形） |
| archive | `mcp-repo-relay_<版>_<os>_<arch>.tar.gz`。中身は、バイナリ、`LICENSE`、`THIRD_PARTY_LICENSES` の3つ。README は大きいので入れない |
| checksum | `mcp-repo-relay_<版>_checksums.txt`（SHA-256） |
| 第三者のもの | 配るバイナリに入るのは、`github.com/BurntSushi/toml`（MIT）と、Go の runtime と標準ライブラリ（BSD）。MCP の Go SDK は入らない（テストと `tools/` だけ） |
| Homebrew | cask（D124）。macOS だけ。入れた後に、quarantine の属性を外す。更新するのは安定版の tag だけ（`.goreleaser.yaml` の `skip_upload: auto`） |
| release の本文 | `CHANGELOG.md` へのリンクだけ。GoReleaser の自動の一覧は、`progress.md` の commit で埋まるので使わない。`CHANGELOG.md` は、最初の tag の前に作った（2026-12-24。版ごとに1つの節。見出しは `## v0.1.0` の形で、日付は書かない） |
| 公開した版の固定 | GitHub の immutable releases を有効にした（D132）。公開した release のファイルと tag は変えられない。release を消しても、同じ tag の名前は使えない。本文は直せる。release の証明（release attestation）が自動で付く |
| 起動 | workflow の起動の条件は、`v*` の tag の push だけ（`.github/workflows/release.yml`）。GitHub は、tag を作ったときだけでなく、消したときと、付け直した（移した）ときも、push の event を送る。それを分けるのは、job と step の守り: 消したときは job を動かさず、付け直したときは最初の step で失敗にする |
| 権限と secret | `contents: write` と、tap に書く credential 1つ（Actions の secret。名前は `HOMEBREW_TAP_TOKEN`。§3） |
| 公開の前の守り | 下の「公開の前に確かめること」。どれかが落ちれば、何も公開しない |
| 設定の検査 | `.goreleaser.yaml`、2つの workflow、`scripts/release/`、`go.mod`、ライセンスのファイルを変える PR で、`goreleaser check` と、公開しない `release --snapshot` を走らせ、できたものを、期待する値と比べる（`.github/workflows/release-check.yml`、`scripts/release/check-dist.sh`） |
| 版の固定 | action は commit の SHA。GoReleaser は `v2.20.7` で、`scripts/release/install-goreleaser.sh` が取り、同じファイルに書いた SHA-256 と合わなければ、実行せずに止まる。GoReleaser の action は使わない（checksum の一覧を取れないとき、警告だけで、確かめていないバイナリを実行するため）。上げるときは、版と SHA-256 を同じ PR で変える（検査が、その PR で新しい版を試す） |

**公開の前に確かめること（`release.yml` の順）:**

1. この push が tag を新しく作ったこと（上の「起動」）。
2. GitHub の上の tag が、いまも checkout した commit を指していること、その commit が `main` にあること、その tag の release が公開済みでないこと（`scripts/release/check-tag.sh`）。分からないとき（git か API の誤り）も止める。
3. tap の credential が登録されていて、GitHub がそれを受け付けること。**分かるのは、token が生きていることだけ。tap に書けるかは、書くまで分からない。**
4. `go test ./...`。
5. 配るバイナリに入る module が、`THIRD_PARTY_LICENSES` に全部あること（`scripts/release/check-licenses.sh`。一覧が空なら失敗）。コードの変更だけで変わりうるので、release の設定を変える PR の検査だけに頼らない。同じ照合を、CI（`ci.yml`）の `test` の job と `scripts/dev.sh check` でも行い、release の前に気づけるようにした（2026-12-24）。
6. GoReleaser の SHA-256。
7. 2 をもう一度。テストに数分かかり、その間に tag が動かされたり消されたりしうるため。
8. GoReleaser には、起動した tag を `GORELEASER_CURRENT_TAG` で渡す。渡さないと、同じ commit に tag が複数あるとき、GoReleaser が自分で1つを選ぶ。

**secret に届く道:**

- release の workflow は、tag の push でしか動かない。PR でも、手動でも動かない。fork からは、このリポジトリに tag を push できない。
- 検査の workflow は PR で動くが、登録した secret を使わず、権限は `contents: read`。fork の PR の workflow には、読み取りだけの `GITHUB_TOKEN` は渡るが、リポジトリに登録した secret（tap の credential を含む）は渡らない。
- 残る道: このリポジトリに書ける人は、workflow を書き換えれば、登録した secret を読める（GitHub の文書）。いま書けるのは、ユーザーと、その権限で動くエージェントだけ。
- **上の1〜8は、間違いを止めるもので、workflow を書き換えられる人には効かない。** 動くのは、tag の commit に入っている workflow とスクリプトなので、確かめごと消せる。これを止めるには、GitHub の設定（`v*` の tag を作れる人を縛る ruleset、承認つきの environment）が要る。手作業が増えるので入れず、後の候補にする（README §12）。

## 2. release の手順

**release は1つずつ。前の release の workflow が終わってから、次の tag を push する。** 待っている release が次の tag で取り消されないように、`queue: max` を設定してある。ただし、一度に4つ以上の tag を push すると、GitHub は event を作らず、workflow は動かない。

**release の workflow が走っている間は、その tag を動かさない、消さない。** 最後の確かめ（§1 の7）から公開までの間（build と upload）に tag が変わっても、workflow は気づかない。公開のときに tag がなければ、GitHub は、同じ名前の tag を default branch の先頭に作る（REST API の `target_commitish` の既定）。

| 順 | すること | だれが | 先に要るもの |
|---|---|---|---|
| 0 | tap に書く credential を、secret に登録する（最初と、token を入れ替えたときだけ。§3） | **ユーザー本人だけ** | - |
| 1 | 版の番号の案と、`CHANGELOG.md` の PR を作る | エージェント | - |
| 2 | その PR を merge する | エージェント | ユーザーの承認 |
| 3 | tag を打つ commit が `main` にあり、その commit の CI が通っていることを確かめる。`progress.md` だけの commit には CI の結果がないことがあるので、そのときは直前の commit の結果を見る | エージェント | - |
| 4 | 署名つきの tag を作り、push する | エージェント | **ユーザーの承認（版と commit を示して聞く）** |
| 5 | workflow が、確かめ、テスト、build、公開、cask の更新を行う | GitHub Actions | - |
| 6 | release の本文、archive の数、checksum、immutable になったこと、cask の版と SHA-256 を、`gh` で確かめて報告する | エージェント | - |

## 3. ユーザーが行うこと（tap に書く credential。D129）

slapex の release のために作ってある token を流用する。新しい token は作らない。

1. 自分の端末で `gh secret set HOMEBREW_TAP_TOKEN --repo kiyohara/mcp-repo-relay` を実行し、聞かれたら、手元に控えてある値を貼る。

- 値は、エージェントに見せない。ファイルにも、コマンドの引数にも書かない。
- **値が手元にあることが前提。** GitHub は、登録した secret の値を見せない。手元になければ、token を作り直し、slapex の secret も入れ替える。
- 期限と権限は、その token のもので、エージェントは知らない。切れていれば、release は公開の前に止まる。tap に書く権限がなければ、公開の後、cask の更新で落ちる。
- 1つの token を、2つのリポジトリの release が使う。入れ替えるときは、両方の secret を入れ替える。

## 4. 失敗したとき

**決まり: tag を別の commit に付け直さない。公開した版を、同じ番号で作り直さない。直して、次の番号（`v0.1.1`）にする。** 公開した後は、GitHub（immutable releases）と、公開の前の確かめの両方が、これを守らせる。公開の前に落ちた tag は、immutable releases の対象ではないので、付け直しを止めるのは workflow の確かめだけ。

| 落ちた所 | 外から見える状態 | すること |
|---|---|---|
| 公開の前の確かめ、テスト、build | 何も公開されていない | 直さずに通る見込み（たまに落ちるテスト、API の誤り、credential の入れ替え）なら、同じ workflow を走らせ直す。コードか設定を直すなら、次の番号 |
| archive の upload の途中 | GoReleaser は draft で作ってから upload するので、公開されていない。draft が残る。draft はまだ固定されていない | ユーザーの承認を得て draft を消し、走らせ直す（消さないと、draft がもう1つできる。公開済みの確かめは、draft を見ない） |
| cask の更新（release の公開の後） | GitHub Release は公開済みで、固定されている。`brew` は、前の版のままのことも、新しい版になっていることもある | **先に、tap の実際の commit を見る**（書き込みは済んで、応答だけが失われた場合がある）。cask が新しい版で、SHA-256 が合っていれば、済んでいる。更新されていなければ、原因を直し、次の番号にする。走らせ直しても、公開済みの確かめで止まる |
| 公開した後に、不具合が見つかった | 公開済みで、ファイルは直せない | 次の番号。急ぐときは、ユーザーの承認を得て、tap の cask を前の版に戻す |

## 5. 更新のときの注意（`brew upgrade`）

- **動いたままの hub は、古い版のまま。** relay は hub の版を比べないので、更新の後も、古い hub が idle で終わるまで使われる。README に「更新の後は `mcp-repo-relay stop`」と書いた（2026-12-24。英語の `README.md` の Updating）。
- **動いたままの relay は、次に hub を起動するとき、新しい版を起動する見込み。** relay は、自分のパス（`os.Executable`）で hub を起動する。macOS では、これは起動に使った link のパスを返す（この Mac で試した）。Homebrew の link は、更新で新しい版を指し直す【推測】。古い relay と新しい hub の組は、試していない。
- どちらも、`v0.1.1` を出すときに確かめる。

## 6. ユーザーが決めたこと（2026-12-24）

採らなかった案と理由は、README §10。

| 点 | 決定 |
|---|---|
| tap に書く鍵 | slapex の release の token を流用する（D129。§3） |
| 完了条件の「slapex の設定から動く」 | slapex を実際に移行するときの、最初の host 1つで tool が答えれば、満たしたとする（D130） |
| Intel の Mac 向け | 確かめずに配り、README にそう書く（D131） |
| 公開した版の固定 | GitHub の immutable releases を有効にした（D132） |

## 7. 完了条件の確かめ方

1. ユーザーの承認を得て、エージェントが、この Mac で `brew install --cask kiyohara/tap/mcp-repo-relay` と `mcp-repo-relay version` を実行する。macOS の警告なしに、版が出ること。
2. README §12 の文面どおりの、`--cask` のない形でも入ること。
3. slapex を移行するときの、最初の host 1つで tool が答えること（README §13。D130）。M5 の完了は、これを待つ。
4. 結果を `docs/results/` に残す。

**注（2026-12-24。`v0.1.0` の release の後）:** 結果は [results/m5.md](../results/m5.md)。

- 1 は済んだ。実行したのは、エージェントでなく、ユーザー本人。macOS に止められずに `mcp-repo-relay v0.1.0` が出た。Homebrew は、入れる前に、この cask を信頼するかを `[y/n]` で聞いた。
- 2 は、試していない。
- 3 は、まだ。M5 の完了は、これを待つ。
- 4 は済んだ。

README には、全部の名前（`kiyohara/tap/mcp-repo-relay`）で書く。Homebrew は、公式でない tap に明示の信頼を求め、全部の名前で入れると、その1つだけが信頼されるため。

## 8. 確かめたものと、確かめていないもの

**公式の文書かソースの原文で確かめた（2026-12-24。GoReleaser は v2.20.7、Homebrew は 7.0.22 の tag の原文）**

- `homebrew_casks` の鍵、`install_steps`、quarantine の注意、formula の非推奨。[casks](https://goreleaser.com/customization/publish/homebrew_casks/)、[deprecations](https://goreleaser.com/resources/deprecations/)
- archive、checksum、changelog、release の本文、snapshot の鍵。[archives](https://goreleaser.com/customization/package/archives/)、[changelog](https://goreleaser.com/customization/publish/changelog/)、[releases](https://goreleaser.com/customization/publish/scm/)
- 公開の順（draft → upload → 公開 → cask）と、tap の credential が使われる時点、走らせ直したときの動き。GoReleaser のソース（`internal/pipe/publish/publish.go`、`internal/pipe/cask/cask.go`、`internal/client/github.go`）
- tag の選び方。`GORELEASER_CURRENT_TAG` が先で、なければ HEAD を指す tag を版の順に並べた先頭（`internal/pipe/git/git.go`）
- immutable releases と GoReleaser の両立。GitHub が勧める順（draft → ファイルを付ける → 公開）と、GoReleaser の順が同じ。GoReleaser は、公開済みで immutable な release があれば、誤りで止まる（`internal/client/github.go`）。GoReleaser 自身の v2.20.7 の release も immutable。[immutable releases](https://docs.github.com/en/code-security/concepts/supply-chain-security/immutable-releases)
- GoReleaser の action は、checksum の一覧を取れないと、警告だけで先へ進む（v7.3.0 の `src/goreleaser.ts` の `verifyChecksum`）。固定した SHA-256 は、GoReleaser の release の `checksums.txt` と、GitHub の API が返す digest の両方と同じ
- `GITHUB_TOKEN` はほかのリポジトリに書けないこと。[actions](https://goreleaser.com/customization/ci/actions/)
- Homebrew の `run` の step と `{{staged_path}}`、tap の信頼、`--cask` なしでも、同じ名前の formula がなければ cask が選ばれて信頼されること（`cli/named_args.rb`、`trust/taps.rb`）。[Cask Cookbook](https://docs.brew.sh/Cask-Cookbook)、[Tap Trust](https://docs.brew.sh/Tap-Trust)
- GitHub: fork と secret、書ける人が secret を読めること（[secure use](https://docs.github.com/en/actions/reference/security/secure-use)）、tag を消したときも push の event が出ることと `created` / `deleted` の欄（[webhook](https://docs.github.com/en/webhooks/webhook-events-and-payloads#push)）、4つ以上の tag の push（[events](https://docs.github.com/en/actions/reference/workflows-and-actions/events-that-trigger-workflows#push)）、`queue: max`（[concurrency](https://docs.github.com/en/actions/how-tos/write-workflows/choose-when-workflows-run/control-workflow-concurrency)）

**動かして確かめた**

- 検査の workflow（PR #106 の CI）: SHA-256 の照合を通った GoReleaser で、`goreleaser check` と snapshot が通ること。4つの archive の名前、中身、checksum、4つのバイナリの Go の版、GOOS、GOARCH、`CGO_ENABLED`、`-trimpath`、cask の版、URL、SHA-256、`binary` の行が、期待する値と同じこと。linux/amd64 のバイナリが、埋め込んだ版を出すこと。
- `scripts/release/` のスクリプトが、止まるべきときに止まること。`dev` コンテナで、偽の `gh`、`curl`、`go` と、手で作った `dist/` を使って試した（コミットしていない）: `main` にない commit、公開済み、API の誤り、違う SHA-256（中のバイナリは実行されない）、空の module の一覧、欠けた archive、違う GOARCH、cask の違う SHA-256 など。checkout の後に tag が動かされた、消された、リモートに届かない場面は、コンテナの中の bare リポジトリを GitHub の代わりにして試した。`check-tag.sh` の公開済みの確かめは、この Mac の本物の `gh` でも、404、公開済み（GoReleaser の release）、つながらない API の3つを試した。
- 公開のリポジトリの tag を、credential なしの `git ls-remote` で読めること（注釈つきの tag は、commit を指す `^{}` の行も出る）。
- この Mac（arm64）で、release と同じ flag のバイナリが `version` を出すこと。同じ `-s -w` で作った `internal/upstream` のテストが通ること。
- `xattr -dr` は、属性がないファイルでも 0 で終わること（`run` が失敗すると、install が止まるため）。

**確かめていない【推測】。最初の release で確かめる**

- release の workflow の全体（tag を打つまで動かない）。tag の削除と付け直しで、job が動かないことと、止まること。期限の切れた token で、credential の確かめが落ちること。
- 流用する token で、tap に書けること。
- immutable releases のもとで、この設定の release が最後まで通り、immutable になること。
- cask での install、quarantine が外れること、`brew upgrade` の動き（slapex は、同じ step で動いている。ただし、生のバイナリで配っている）。
- 古い Homebrew での install（cask の `zap :not_required` は 7.0.11 から）。
- Intel の Mac と、Linux の arm64 での実行（Intel の Mac は、確かめずに配ると決めた。D131）。

**注（2026-12-24。最初の release の後）: 上の一覧のうち、確かめたもの。** 詳しくは [results/m5.md](../results/m5.md)。

- release の workflow の全体。`v0.1.0-rc1` と `v0.1.0` の2回とも、最後まで成功した。
- 流用した token で、tap に書けた（`v0.1.0` の cask）。prerelease の `v0.1.0-rc1` では、tap は変わらなかった。
- immutable releases のもとで、2回とも公開まで通り、immutable になった。`v0.1.0` は、release の証明も `gh release verify` で通った。
- 同じ commit に tag が2つあっても、起動した tag の版で出た（`GORELEASER_CURRENT_TAG`）。
- cask での install（Apple silicon の Mac 1台、Homebrew 7.0.22）。入れた後のバイナリとフォルダに、quarantine の属性はない。
- tap の信頼の出方。全部の名前で入れると、Homebrew は、この cask を信頼するかを `[y/n]` で聞く。

**まだ確かめていないもの:** tag の削除と付け直しでの、job と step の守り（GitHub Actions の中で）。期限の切れた token。quarantine を外す段がなければ止められていたこと（外す前の状態は見ていない）。`brew upgrade`。古い Homebrew。Intel の Mac。公開した Linux のバイナリの実行。
