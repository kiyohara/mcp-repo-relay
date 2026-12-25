# 4. upstream の側の規則と、config

## 4.1 config の検証

- 変えない。hub は `args` を読まない（D49 と同じ）ので、`--listen-host` の値や `SO_REUSEPORT` を config では確かめられない。exec の `args` か `[inject.env]` の値のどこかに `${port}` があることは、いまも検証している（`internal/config/validate.go` の `msgExecNeedsPort`。前の版は「`args` に」と書いていた。PR #36 のレビューの細部 12）。
- 規則（§3.4）は README §5.2 に書き、起動の失敗のエラーに固定の案内を足す（§5.4）。

## 4.2 いろいろな upstream の形

| 形 | 見込み | 根拠 |
|---|---|---|
| Go の `net.Listen("tcp", "127.0.0.1:<port>")`（偽 upstream、github-mcp-server の `--listen-host 127.0.0.1`） | 通る | 偽 upstream は `--listen-host` を必須にしている【読んだ: `internal/testutil/fakeupstream/process.go`】。Go は IPv4 の番地には `AF_INET` の socket を作り、`SO_REUSEPORT` を立てない。PoC の子（同じ形）は両方の OS で Find に通った【調査の実測】 |
| shell の wrapper が `exec` で server になる | 通る | 同じプロセス |
| shell の wrapper や `npx` が、孫を起動し、孫が listen する | 孫が group に残っていれば通る【推測】 | 調査メモ §5.1.7。shell も npm も、ふつうは子を同じ group で起動する【推測】 |
| `setsid`、自分で daemon になる server | 断られる（R3） | fail-loud。いまも `Stop` はこの形を止めず、気づかない（M1 のメモ §2.4） |
| wildcard（`0.0.0.0`、`[::]`）に bind する server | 断られる（R1） | github-mcp-server は `--listen-host` を省くと `:port`（dual-stack の wildcard）【読んだ。調査メモ §2】 |
| `SO_REUSEPORT` を立てる server（Node の `reusePort`、prefork 型など） | 断られる（R2） | |
| 子が別の uid になる（setuid） | 断られる（fd が読めない） | §3.2.3 |

## 4.3 github-mcp-server v2.3.0 を exec で使う場合

- `args = ["http", "--listen-host", "127.0.0.1", "--port", "${port}"]`（README §5.2 の exec の例と同じ）。**`--listen-host 127.0.0.1` は必須**になる（省くと R1 で断られる）。いまの README は「`--listen-host` を省くと全インターフェイスに bind する」と書くだけなので、「必須」と書く（§10.4。O2）。
- 本物の binary で確かめるのは M4 か、それより前の写しの確認（C）。D13 で、binary はホストに入れない。
