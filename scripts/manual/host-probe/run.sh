#!/bin/bash
# Walk through the MCP host probe of docs/host-protocol-probe.md, one step at a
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
set -u

case "${1:-help}" in
help | -h | --help)
	sed -n '2,33p' "$0" | sed 's/^# \{0,1\}//'
	exit 0
	;;
esac

if [ ! -t 0 ] || [ ! -t 1 ]; then
	echo "[host-probe] stdin and stdout must be a terminal; nothing was started." >&2
	echo "[host-probe] run this yourself, in a terminal window." >&2
	exit 1
fi

# python3 runs the steps. On macOS, /usr/bin/python3 is only a shim that offers
# to install the Command Line Tools when they are missing: treat that as
# missing too, and install nothing.
if ! command -v python3 >/dev/null 2>&1; then
	echo "[host-probe] python3 is not available; these steps need it (nothing was installed)" >&2
	exit 1
fi
if [ "$(command -v python3)" = "/usr/bin/python3" ] && ! xcode-select -p >/dev/null 2>&1; then
	echo "[host-probe] python3 is not available; these steps need it (nothing was installed)" >&2
	exit 1
fi

# The hosts must get the environment of this terminal, unchanged. The python3
# shim of macOS and Python itself add or change variables at startup, so hand
# walk.py the environment this shell gives its children, on fd 3: env -0
# writes it NUL separated, and an end mark follows only when env succeeded
# (walk.py starts nothing without the mark). No shell variable is used.
exec python3 "$(dirname "$0")/walk.py" "$@" 3< <(/usr/bin/env -0 && printf '%s\0' "__HOST_PROBE_ENV_END__=1")
