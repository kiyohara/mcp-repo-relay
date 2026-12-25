# 3. 準備

ターミナルで、§3.1 から §3.3 までを上から順に実行する（§3.4 は説明だけ。§3.5 は、フラグの回の前と後に行う）。**確認用のフォルダは使い捨てにする。** このリポジトリ、slapex、E2E リポジトリでは行わない。

**コードブロックの決まり**

- ブロックは、1行ずつ貼り付けても、まとめて貼り付けてもよい。
- **ブロックの中にコメント（`#`）は入れていない。** macOS の既定のシェル（対話の zsh）は、既定では `#` 以降をコメントとして扱わず、コマンドの引数にしてしまう。説明は、ブロックの外に書いてある。
- 変数は `"${CHECK:?}"` の形で使ってある。host を起動する行は、`cd "${CHECK:?}" && claude` のように、フォルダへの移動と起動を1行にしてある。変数が空のとき（代入を飛ばした、別のターミナルを開いた）、その行は `parameter not set`（bash では `parameter null or not set`）のエラーで止まり、何も実行されない。このエラーが出たら、先に進まずに §3.1 と §3.2 の代入をやり直す。
- §3.2 以降のブロックは、§3.1 と §3.2 の変数が入ったままの、同じターミナルで実行する。

## 3.1 probe を作る

前提: `~/projects/mcp-repo-relay` が、`tools/mcp-host-probe/` のある checkout であること（この道具を入れた PR が merge された後の `main`、または branch `m2-host-protocol-probe`）。別の場所にあるなら、1行目のパスを変える。**そのパスは、英数字と `/`、`-`、`_`、`.` だけでできた場所にする**（空白、`(`、`[`、`+`、`*` などを含めない）。§4.7 では、probe のパス（`PROBE`）を、`pgrep` と `grep` が正規表現として読むので、そうした文字があると、正規表現の誤りで何も見つからず、何も止められない。

```sh
REPO="$HOME/projects/mcp-repo-relay"
ls "${REPO:?}/tools/mcp-host-probe/build-darwin.sh"
```

2行目でファイルの名前が出れば、場所は合っている。次の1行で、dev コンテナでクロスビルドして `bin/mcp-host-probe` を作る（ホストに Go は要らない）。**この行は単独で実行し、`build-darwin: wrote bin/mcp-host-probe` と出るまで待つ。** ほかの行と一緒に貼り付けると、続きの行を、ビルド中のコンテナが入力として読み取ってしまう。

```sh
"${REPO:?}/tools/mcp-host-probe/build-darwin.sh"
```

## 3.2 変数とフォルダを用意する

確認用のものは、すべて1つのフォルダ（`BASE`）の下に作る。片付けは、このフォルダを消すだけで済む。

```sh
PROBE="${REPO:?}/bin/mcp-host-probe"
BASE="$HOME/mcp-host-probe-check"
CHECK="${BASE:?}/check"
LOGDIR="${BASE:?}/log"
printf '%s\n' "PROBE=${PROBE:?}" "BASE=${BASE:?}" "CHECK=${CHECK:?}" "LOGDIR=${LOGDIR:?}"
```

**最後の行の出力を見る。** 4行とも、`=` の右に `/Users/` で始まる絶対パスが出ていること。エラーが出た、または途中から始まるパス（`/check` など）が出た場合は、先に進まない。

| 変数 | 内容 |
|---|---|
| `PROBE` | §3.1 で作った probe |
| `BASE` | 確認用のものをまとめるフォルダ（場所と名前は任意。既存のリポジトリの外にする） |
| `CHECK` | host に開かせる、確認用のプロジェクト |
| `LOGDIR` | ログの置き場（確認用のプロジェクトの外） |

```sh
ls -d "${BASE:?}"
```

`No such file or directory` と出れば、まだ無い（それでよい）。すでにあるなら、`BASE` を別の名前にして、上のブロックからやり直す。

```sh
mkdir -p "${CHECK:?}/sub/dir" "${LOGDIR:?}"
git init "${CHECK:?}"
"${PROBE:?}" help
```

最後の行で probe の使い方（`Usage:` で始まる）が出れば、動いている。

**設定ファイルには、probe とログの絶対パスが入る。** README §5.1 は「絶対パスを書かない」としているが、ここではわざと変えている。cwd と PATH が確かめる対象なので、どちらにも頼らずに probe を起動し、記録を書けるようにするため。設定の形（`command` と `args`）は §5.1 と同じ。

## 3.3 設定ファイルを作る（最初は `probe` だけ）

次の3つのブロックを貼り付けると、絶対パスの入った設定ファイルができる。ログは host ごとに分ける（`claude-code.jsonl`、`codex.jsonl`、`cursor.jsonl`）。

Claude Code（`.mcp.json`）:

```sh
cat > "${CHECK:?}/.mcp.json" <<EOF
{
  "mcpServers": {
    "probe": {
      "command": "${PROBE:?}",
      "args": ["serve", "--log", "${LOGDIR:?}/claude-code.jsonl", "--label", "claude-code",
               "--record-env", "MCP_PROTOCOL_NEGOTIATION", "--record-env", "MCP_SDK_GENERATION"]
    }
  }
}
EOF
```

Codex（`.codex/config.toml`）:

```sh
mkdir -p "${CHECK:?}/.codex"
cat > "${CHECK:?}/.codex/config.toml" <<EOF
[mcp_servers.probe]
command = "${PROBE:?}"
args = ["serve", "--log", "${LOGDIR:?}/codex.jsonl", "--label", "codex"]
EOF
```

Cursor（IDE と cursor-agent で共通。`.cursor/mcp.json`）:

```sh
mkdir -p "${CHECK:?}/.cursor"
cat > "${CHECK:?}/.cursor/mcp.json" <<EOF
{
  "mcpServers": {
    "probe": {
      "type": "stdio",
      "command": "${PROBE:?}",
      "args": ["serve", "--log", "${LOGDIR:?}/cursor.jsonl", "--label", "cursor"]
    },
    "probe-notype": {
      "command": "${PROBE:?}",
      "args": ["serve", "--log", "${LOGDIR:?}/cursor.jsonl", "--label", "cursor notype"]
    }
  }
}
EOF
```

できたものを確かめる。3つのファイルの中に、`/Users/` で始まる probe のパスとログのパスが入っていること。

```sh
cat "${CHECK:?}/.mcp.json" "${CHECK:?}/.codex/config.toml" "${CHECK:?}/.cursor/mcp.json"
```

- Claude Code の `--record-env` は、起動のたびに、プロトコルの設定（§4.1）が probe に届いたかを記録に残すためのもの（値は `auto`、`legacy`、`v2` などの短い語なので、§2.3 の条件を通る）。
- Cursor のドキュメントは、stdio の server に `type: "stdio"` を必須としている。`probe` は `type` を付け、`probe-notype` は README §5.1 と同じ形（`type` なし）にしてある。`probe-notype` の記録も増えれば、§5.1 の形のままで動く。`probe` だけが増えるなら、README §5.1 の Cursor の例に `type` を足す必要がある。2つを分けておかないと、「`type` がなくて読み込まれなかった」のか「起動されたが何も送られなかった」のかを区別できない。
- IDE と cursor-agent は同じファイルを読むので、ログも同じ `cursor.jsonl` になる。片方ずつ実行し、IDE を終えた時点でログの名前を変える（§4.3 の 6）。

## 3.4 変種の意味（コマンドは §4 の各節にある）

`server/discover` の error code の変種は、**server を複数登録して**一度の起動で試す。同じ probe を、フラグの違う別の server として並べる（ログは共有し、`--label` で見分ける）。

| server 名 | 返す error | 何を見るか |
|---|---|---|
| `probe` | `-32601 Method not found`（既定） | 第一候補。`server/discover` を知らない server が返す、ふつうの error |
| `probe-32022` | `-32022 unsupported protocol version`、`data` に対応する版の一覧 | 2026-07-28 の仕様が定める「その版は未対応」の error（MCP Go SDK v1.8.0 の `CodeUnsupportedProtocolVersion`） |
| `probe-32603` | `-32603 Internal error` | 「未対応」以外の error でも `initialize` に戻るか |

変種入りの設定に置き換えるのは、次の場合だけ。置き換えるコマンドは、host ごとの節にある。

- Codex、Cursor: 最初の起動の要約（§5）で、`first message` が `server/discover` だった場合。
- **Claude Code: 最初の回（§4.1 の A）の結果によらず、B の回の前に必ず置き換える。** Claude Code は、1回の起動の `initialize` からは「`server/discover` を使わない」と言えないため（§4.1）。

host は、設定ファイルを変えると、足した server について、承認をもう一度求めることがある。

## 3.5 フラグの回の設定ファイルを保存する、戻す

フラグの回（§4.7 の自分で終わる回、§4.8、§4.9）は、host ごとの設定ファイルを、その回だけの server（`probe-exit`、`probe-delay150`、`probe-linger60` など）にした専用のものに置き換える。server の名前とログを新しくするので、最小限と続きの回の記録には混ざらない。server の状態（Claude Code の「7 日間省く」状態、Cursor の有効・無効）にも左右されない見込み（状態が server ごとに持たれる、という見立てに立つ【推測】。§1.1）。

**フラグの回を始める前に、いまの設定ファイルを保存する**（最小限と続きの回で使ったもの。変種入りに置き換えていれば、それ）。§3 のターミナルで実行する。

```sh
mkdir -p "${BASE:?}/saved"
cp -n "${CHECK:?}/.mcp.json" "${BASE:?}/saved/claude-code.mcp.json"
cp -n "${CHECK:?}/.codex/config.toml" "${BASE:?}/saved/codex.config.toml"
cp -n "${CHECK:?}/.cursor/mcp.json" "${BASE:?}/saved/cursor.mcp.json"
ls "${BASE:?}/saved"
```

最後の行で3つのファイルの名前が出れば、保存できている。`cp -n` は、すでにあるファイルを上書きしないので、2回目からは何もしない（最初に保存したものが残る。§4.8 の前にもう一度実行してよい）。

**フラグの回を終えたら、全部の回（C、§4.5、§4.6）に進む前に戻す。** §4.8 の (1)、(2)（全部の回）は、その host の全部の回の最後に、§4.8 のブロックで linger の設定に置き換えてから行い、終えたら、もう一度戻す。全部の回を行わないなら、戻さなくてよい（§7 で、まとめて消える）。

```sh
cp "${BASE:?}/saved/claude-code.mcp.json" "${CHECK:?}/.mcp.json"
cp "${BASE:?}/saved/codex.config.toml" "${CHECK:?}/.codex/config.toml"
cp "${BASE:?}/saved/cursor.mcp.json" "${CHECK:?}/.cursor/mcp.json"
cat "${CHECK:?}/.mcp.json" "${CHECK:?}/.codex/config.toml" "${CHECK:?}/.cursor/mcp.json"
```

最後の行で、保存したときの中身（`probe` などの server）が出れば、戻っている。保存していない（`saved` のファイルがない）ときは、`cp` が `No such file or directory` を出し、設定ファイルは変わらない。戻した後に host を開くと、フラグの回の server は設定から消え、host が承認をもう一度求めることがある。
