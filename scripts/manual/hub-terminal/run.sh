#!/bin/bash
# Manual checks #40 and #41 of docs/dev/manual-test/ (section 4), with the
# preparation and the judgement done by scripts. The only manual step is the
# one the check is about: pressing Ctrl-C (#40) or closing the terminal
# window (#41), when the line that starts with "[check] >>>" asks for it.
#
# usage:  scripts/manual/hub-terminal/run.sh 40   (press Ctrl-C when asked)
#         scripts/manual/hub-terminal/run.sh 41   (close the terminal window when asked)
#
# The report is written to bin/manual/hub-terminal/report-<40|41>.txt in the
# repository (bin/ is ignored by git). In #41 the terminal closes, so read the
# report from another terminal.
#
# It uses no real op (a recording stub is first in PATH; the config has no
# [secrets] and the token is a dummy), no Docker and no MCP host. The
# upstream is the test child of internal/hub (bin/darwin-test/internal/hub.test).
# It needs python3 (check.py) and installs nothing.
set -u

case "${1:-}" in
40 | 41) CASE=$1 ;;
*)
	echo "usage: $0 40|41" >&2
	exit 64
	;;
esac

HERE=$(cd "$(dirname "$0")" && pwd)
ROOT=$(cd "$HERE/../../.." && pwd)
HUB="$ROOT/bin/mcp-repo-relay"
CHILD="$ROOT/bin/darwin-test/internal/hub.test"
REPORT_DIR="$ROOT/bin/manual/hub-terminal"
REPORT="$REPORT_DIR/report-$CASE.txt"

# python3 runs check.py. On macOS, /usr/bin/python3 is only a shim that offers
# to install the Command Line Tools when they are missing: treat that as
# missing too, and install nothing.
PY=$(command -v python3) || PY=""
if [ "$PY" = "/usr/bin/python3" ] && ! xcode-select -p >/dev/null 2>&1; then
	PY=""
fi
if [ -z "$PY" ]; then
	echo "[run] python3 is not available; these checks need it (nothing was installed)" >&2
	exit 1
fi

if [ ! -x "$HUB" ] || [ ! -x "$CHILD" ]; then
	echo "[run] the binaries are missing. build them in $ROOT with:" >&2
	echo "[run]   scripts/build-darwin.sh" >&2
	echo "[run]   scripts/test-darwin.sh ./internal/hub -- -test.run '^\$'" >&2
	exit 1
fi
TTY=$(tty) || {
	echo "[run] run this in a terminal" >&2
	exit 1
}

mkdir -p "$REPORT_DIR" || exit 1
TMP=${TMPDIR:-/tmp}
D=$(mktemp -d "${TMP%/}/mrr.XXXXXX") || exit 1
mkdir -m 700 "$D/s" "$D/stubop" || exit 1
if [ $((${#D} + 9)) -gt 103 ]; then
	echo "[run] the socket path would be too long: $D/s/h.sock" >&2
	rm -rf "$D"
	exit 1
fi

# A recording stub of op, first in PATH: it must never be called.
cat >"$D/stubop/op" <<EOF
#!/bin/sh
echo "\$(date) op \$*" >> "$D/stubop/calls.log"
exit 97
EOF
chmod 700 "$D/stubop/op"
PATH="$D/stubop:$PATH"
export PATH

cat >"$D/srv.toml" <<EOF
[upstream]
kind = "exec"
command = "$CHILD"
args = ["hub-test-child", "-port", "\${port}", "-lifetime", "1h", "-close-after", "$D/close"]
path = "/mcp"
ready_path = "/.well-known/oauth-protected-resource"
ready_timeout = "60s"

[inject.headers]
"Authorization" = "Bearer github_pat_dummyMANUAL"
EOF

rm -f "$REPORT"
echo "[run] manual check #$CASE. work directory: $D"
echo "[run] the report will be written to: $REPORT"
echo "[run] starting the hub in the foreground of this terminal ($TTY)."
echo "[run] wait for the line that starts with \"[check] >>>\"; do nothing before it."

"$PY" "$HERE/check.py" --case "$CASE" --dir "$D" --tty "$TTY" --report "$REPORT" || {
	echo "[run] could not start the watcher (python3)" >&2
	rm -rf "$D"
	exit 1
}

# Ctrl-C goes to the whole foreground process group, this shell included: a
# handler (not "ignore", which the hub would inherit) keeps the shell alive
# to print the report.
trap : INT

"$HUB" hub --config "$D/srv.toml" --socket "$D/s/h.sock" 2>"$D/hub.log"
rc=$?
echo "$rc" >"$D/hub.rc"
echo
echo "[run] the hub exited with code $rc. waiting for the report..."

i=0
while [ ! -e "$D/report.done" ] && [ $i -lt 600 ]; do
	sleep 0.1
	i=$((i + 1))
done
echo
if [ -e "$REPORT" ]; then
	cat "$REPORT"
	echo "[run] report: $REPORT"
else
	echo "[run] no report was written; the hub's log follows" >&2
	cat "$D/hub.log" >&2
fi
rm -rf "$D"
