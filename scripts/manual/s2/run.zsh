#!/bin/zsh -f
# For the orchestrator (an agent). What the design assumes of the real Docker:
# #17 to #28, #32, #33 and #38 of docs/dev/manual-test/. See README.md.
LIB=${0:A:h:h}/lib
source "$LIB/narrow.zsh" && narrow "${0:A}" "$@" || exit 2
shift
source "$LIB/own.zsh" && source "$LIB/report.zsh" && source "${0:A:h}/items.zsh" || exit 2
main "$@"
