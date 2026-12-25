#!/bin/bash
# Walk through the MCP host probe of docs/dev/host-protocol-probe/, one step at a
# time, in your own terminal: stage 1 is the minimal round, stage 2 the
# follow-up round (section 1.1 of the procedure). It prepares the check folder
# (section 3), starts each host the way the procedure says, tells you what to
# do on the host's screen before it starts, reads the probe's record with
# "mcp-host-probe summary", and writes a report for the orchestrator.
#
# usage:  scripts/manual/host-probe/run.sh stage1    the minimal round
#         scripts/manual/host-probe/run.sh stage2    the follow-up round (within 7 days of B)
#         scripts/manual/host-probe/run.sh stop      in a second terminal, when stage 2 asks
#         scripts/manual/host-probe/run.sh status    what is done, what is next
#         scripts/manual/host-probe/run.sh cleanup   section 7: leftover probes, then BASE
#         scripts/manual/host-probe/run.sh help
#
# Options (before the command): --base DIR (default ~/mcp-host-probe-check).
# The reports go to bin/manual/host-probe/report-1.txt and report-2.txt in the
# repository (bin/ is ignored by git); user names are masked in them.
#
# Run it from the main checkout, not from a worktree that may be removed: the
# config files hold the absolute path of this checkout's bin/mcp-host-probe,
# and stage 2 and cleanup need it.
#
# It starts the hosts with the environment of your terminal, unchanged, plus
# only the variables the procedure sets for that round. It installs nothing,
# uses no op and no Docker (except the probe's own build script, if you ask
# for it), and refuses to run when stdin or stdout is not a terminal.
#
# The simulation (sim.py in this folder) runs the same steps against the mock
# host of this folder (--sim-host simhost.sh); it never resolves a host by name.
#
# This script uses no shell variable of its own: an exported variable of the
# terminal with the same name would reach the hosts with the script's value.
#
# What it shows in the terminal is in Japanese, at the user's request (the
# repository's rule is English output); the reports stay in English.
set -u

case "${1:-help}" in
help | -h | --help)
	cat <<'EOF'
docs/dev/host-protocol-probe/ の MCP host の確認を、自分のターミナルで1歩ずつ進めます。
段 1 は最小限の回、段 2 は続きの回です（手順書の §1.1）。確認用のフォルダを準備し（§3）、
手順のとおりに各 host を起動し、起動の前に host の画面ですることを出します。probe の記録は
"mcp-host-probe summary" で読み、オーケストレーターに渡す報告を書きます。

使い方:  scripts/manual/host-probe/run.sh stage1    最小限の回
         scripts/manual/host-probe/run.sh stage2    続きの回（B から 7 日以内）
         scripts/manual/host-probe/run.sh stop      段 2 が案内したときに、2つ目のターミナルで
         scripts/manual/host-probe/run.sh status    済んだこと、次にすること
         scripts/manual/host-probe/run.sh cleanup   §7: 残った probe を確かめてから、BASE を消す
         scripts/manual/host-probe/run.sh help

Cursor（IDE）の回で probe が一度も起動しなかったときは、段 1 の後に stage1 をもう一度
実行すると、その回だけをやり直せます（段 2 の後なら、続けて stage2 で止める回だけを行います）。

オプション（コマンドの前に書く）: --base DIR（既定は ~/mcp-host-probe-check）。
報告は、リポジトリの bin/manual/host-probe/report-1.txt と report-2.txt に書きます
（bin/ は git の対象外）。報告の中のユーザー名は伏せます。

main の checkout から実行してください。消すことのある worktree からは実行しません。
設定ファイルが、この checkout の bin/mcp-host-probe の絶対パスを持ち、段 2 と片付けも
それを使います。

host は、このターミナルの環境をそのまま受け取ります。足すのは、手順がその回に設定する
変数だけです。何もインストールせず、op も Docker も使いません（probe を作るスクリプトを、
頼まれたときに実行するのは別）。stdin か stdout が端末でなければ、実行しません。

模擬（このフォルダの sim.py）は、同じ手順を、このフォルダの模擬の host
（--sim-host simhost.sh）を相手に進めます。host を名前で探すことはありません。

このスクリプトは、自分のシェル変数を使いません。同じ名前の変数がターミナルで export
されていると、スクリプトの値のまま host に届いてしまうためです。
EOF
	exit 0
	;;
esac

if [ ! -t 0 ] || [ ! -t 1 ]; then
	echo "[host-probe] stdin と stdout が端末ではありません。何も起動していません。" >&2
	echo "[host-probe] ターミナルのウィンドウで、自分で実行してください。" >&2
	exit 1
fi

# python3 runs the steps. On macOS, /usr/bin/python3 is only a shim that offers
# to install the Command Line Tools when they are missing: treat that as
# missing too, and install nothing.
if ! command -v python3 >/dev/null 2>&1; then
	echo "[host-probe] python3 がありません。この手順には python3 が要ります（何もインストールしていません）" >&2
	exit 1
fi
if [ "$(command -v python3)" = "/usr/bin/python3" ] && ! xcode-select -p >/dev/null 2>&1; then
	echo "[host-probe] python3 がありません。この手順には python3 が要ります（何もインストールしていません）" >&2
	exit 1
fi

# The hosts must get the environment of this terminal, unchanged. The python3
# shim of macOS and Python itself add or change variables at startup, so hand
# walk.py the environment this shell gives its children, on fd 3: env -0
# writes it NUL separated, and an end mark follows only when env succeeded
# (walk.py starts nothing without the mark). No shell variable is used.
exec python3 "$(dirname "$0")/walk.py" "$@" 3< <(/usr/bin/env -0 && printf '%s\0' "__HOST_PROBE_ENV_END__=1")
