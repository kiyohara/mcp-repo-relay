#!/bin/zsh -f
# For the orchestrator (an agent). ps, doctor, logs and stop on a running hub,
# kill -9 of the hub, and the idle end: #53 to #55 of docs/dev/manual-test/.
# See README.md.
LIB=${0:A:h:h}/lib
source "$LIB/narrow.zsh" && narrow "${0:A}" "$@" || exit 2
shift
source "$LIB/own.zsh" && source "$LIB/hub.zsh" && source "$LIB/report.zsh" && source "${0:A:h}/items.zsh" || exit 2
main "$@"
