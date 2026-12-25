# 17. 実験と、確かめたこと

このメモの作業で行った実験（コミットしていない。ソースの写しは scratchpad の `m2-design-relay/exp-main.go`）。Linux は `dev` コンテナ（Go 1.26.11、linux/arm64）、macOS は `dev` コンテナでクロスビルドした darwin/arm64 のバイナリをこの Mac で実行した（PATH の先頭に、呼ばれたことを記録するだけの stub の `op` を置いた。記録は空だった）。

| # | 確かめたこと | Linux | macOS |
|---|---|---|---|
| E1 | 親が flock した開いたファイルを、`Setsid` の子に `ExtraFiles`（fd 3）で渡し、親が自分の fd を閉じた後も、lock は持たれたまま（別の記述からの `LOCK_NB` は `EWOULDBLOCK`） | そのとおり | そのとおり |
| E2 | 子が fd 3 に close-on-exec を立てずに孫（`sleep`、`Setpgid`）を起動し、子を SIGKILL すると、孫が lock を持ち続ける。孫が終わると空く | そのとおり | そのとおり |
| E3 | 子が close-on-exec を立ててから孫を起動すると、子の SIGKILL で lock が空く（孫は生きている） | そのとおり | そのとおり |
| E4 | `Setsid` で起動した子の sid と pgid は、子の pid | そのとおり | そのとおり |
| E5 | `Setsid` の子の終了コード（3）を、親が `Wait` で受け取れる | そのとおり | そのとおり |
| E6 | host の役が relay の役の stdout を pipe で読み、relay の役が `Setsid` の子（stdin は `/dev/null`、stdout と stderr はファイル、5 秒生きる）を残して終わると、host の役は relay の役が終わった時点（約 200ms）で EOF を読む | 209ms | 207ms |
| E7 | §3.1〜§3.4 の宣言（直した後の版）を一時 package（state、relay、hub、cli の4つ。本体は panic、M1 の型は代わりの型）に写し、`go vet` にかける（直しの作業。一時 package はコミットしていない）。2026-12-05 の直し（B2 の欄の `RespawnWindow`、`MaxRespawns`、`state` の `RespawnsWithin`、`RecordRespawn`、コメントの確定）の後にも、同じ形でかけ直した（cli の一時 package から、ほかの3つの宣言を使う形にした）。再レビューへの直し（`RecordRespawn` のコメントに書き直しの決まりを足した。宣言は同じ）の後にも、もう一度かけ直した | 通った（3回とも） | - |

PR #37 のレビューの実測（このメモの作業ではない。PR #37 のコメント）: E1〜E3 を Linux と macOS で再現した。relay の役が hub を起動した直後に SIGKILL で死んでも、hub が lock を持ち続けた。hub が持っている間に `hub.lock` を消すと、新しい relay が lock を取れた（§5.1 の決まりの根拠）。2回目のレビュー（直しの差分のレビュー）では、子に fd 3 で渡した記述の `flock(LOCK_EX|LOCK_NB)` は、親が lock を持つのと同じ記述なら通り、同じファイルの別の記述なら `EWOULDBLOCK`、関係のない lock されていないファイルなら通った（Linux と macOS。§3.4 の `--lock-fd` の検査の根拠）。また、keep-alive を切ると hub の 503 が `EPIPE` に化けることを、Linux と macOS で再現した（16 KiB と 300 KiB、各 20 回。keep-alive なら 20/20 で 503）。

Q5a（PR #62）の F1 の実測（このメモの作業ではない。PR #62 の本文の F1。2026-12-07。§5.3）:
- オーケストレーターが、macOS の `--race -test.count=10` の実行で、`TestRelayHostSequence/exec/socket/2025-06-18` の id 2 が 0.14 秒で `hub_unavailable` を受けたのを1回見た。
- 再現: `scripts/test-darwin.sh --race ./internal/cli -- -test.run TestRelayHostSequence -test.count=100` で、400 の subtest のうち 9 が失敗した。どれも relay が「cannot list the open descriptors of the relay to start the hub (system error 9)」を書いていた（KindPrecondition）。
- 使い捨ての確かめ（macOS。8 つの goroutine がファイルを開いて閉じる間に、一覧を 20000 回）: `os.ReadDir("/dev/fd")` は 14608 回、「bad file descriptor」で失敗した。`Open` と `Readdirnames(-1)` は 0 回。
- 回帰のテスト `TestCloseOnExecWhileClosing`（8 つの goroutine の間に `closeOnExec` を 2000 回。時間でなく回数で数える）: macOS で、直す前は 2000 回のうち 1490 回が失敗した（「fstatat /dev/fd: bad file descriptor」）。直した後は通る。Linux は、どちらでも通る。
- 直した後の同じ 100 回の実行: 400 の subtest がすべて通った。

読んだだけのこと（【読んだ】の出どころ）:
- MCP の仕様 2025-11-25 の Transports（stdio、Sending Messages、Listening、Resumability、Session Management、Protocol Version Header）と Lifecycle（Shutdown、Timeouts）。2026-12-04 に公開のページを読んだ。
- go-sdk v1.8.0 の `mcp/streamable.go`: 最初の版は「`dev` コンテナの module cache で、POST の SSE のヘッダは最初の event を書くときに書かれる」と書いた。直しの作業で、公開のソース（v1.8.0 の同じファイル）を Web の取得の道具の要約で読み直した（module cache を読むコマンドは、パスに含まれる語のために道具に拒否された）: `servePOST` の SSE の枝は `Content-Type` などを設定するだけで、`WriteHeader` も `Flush` も呼ばない。ヘッダは最初の本文の書き込み（最初の event）とともに出る。例外として、event store があり版が範囲内なら、最初に「prime」の event を書く。GET の stream だけは `WriteHeader` と `: ok` と `Flush` を先にする。`writeEvent`（別のファイル）の中は見ていない。【読んだ（要約ごし、未再確認）】。崩れたときの影響は §6.6（設計は変わらない）。
- go1.26.11 の `net/http`（`dev` コンテナの GOROOT）: `request.go` の `NewRequestWithContext`（`*bytes.Reader` に `GetBody` を作る）、`transport.go` の `shouldRetryRequest`（使い回した接続で `nothingWrittenError` のときだけ、`GetBody` があれば本文つきの要求も送り直す。新しい接続では送り直さない）、`server.go` の `idleTimeout`（`IdleTimeout` も `ReadTimeout` も 0 なら、idle の接続に期限を置かない）。直しの作業で読んだ。
- PR #30 のレビューの測り方（§15 の README の案のため。直しの作業で読んだ）: PR #30 のレビューのコメントは、「既定の上限で 64 MiB + 1 バイト、新しい接続ごと: `Content-Length` つきは 10 回中 8 回が `broken pipe`」「keep-alive のクライアントでは、どちらも 10/10 で 413 だった」と書き分けている。「新しい接続ごと」を `DisableKeepAlives`（か `Connection: close`）で作ったのか、試行ごとに新しい Transport（keep-alive のまま）で作ったのかは、書かれていない。そのときの一時テストは、レビュー役の作業の写しにも残っていない（確かめられなかった）。上限を 1024 に下げた 8 MiB の 12/20 も、接続の作り方が書かれていない。一方、調査（`docs/dev/investigation/m1-hub-entry-refusals.md`）は、試行ごとに新しい Transport（keep-alive のまま）で 64 MiB + 1 を 40/40 届かせ（生データでは、新しい接続の 20 回も、Linux と macOS のどちらも 20/20 が 413）、keep-alive を切ると 10〜11/20 が `EPIPE` になった。そのため、PR #30 の「新しい接続ごと」は keep-alive を切った形だった可能性が高いが、確かめられていない。

確かめていないこと:
- macOS の別のユーザーからの見え方（socket の代わりの置き場所の mode。D53 の調査と同じく、別のユーザーのアカウントは作っていない）。
- amd64。
- §3 の宣言の本体と、M1 の型に足した形でのコンパイル（E7 は代わりの型で確かめた。実装の PR が型を確かめる）。
- `Lstat` の検査で防ぐ symlink の破り方（§4.4。試していない）。
- 本物の MCP host、本物の `git` の worktree と submodule、本物の `op`、本物の Docker（どれも使っていない）。
