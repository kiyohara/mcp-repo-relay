#!/bin/zsh -f
# For the orchestrator (an agent). The container that is left after kill -9 of
# the hub, and the time of stop, on the real Docker, without a token: #57 and
# the first part of #58 of docs/dev/manual-test/. See README.md.
LIB=${0:A:h:h}/lib
source "$LIB/narrow.zsh" && narrow "${0:A}" "$@" || exit 2
shift
source "$LIB/own.zsh" && source "$LIB/hub.zsh" && source "$LIB/report.zsh" && source "${0:A:h}/items.zsh" || exit 2
main "$@"
