#!/bin/zsh -f
# For the orchestrator (an agent). Which key, and so which hub, a server gets
# with the real git (the root, a subfolder, a worktree, a submodule, a linked
# root), and with a --root that differs only in upper and lower case: #47 and
# #48 of docs/dev/manual-test/. See README.md.
LIB=${0:A:h:h}/lib
source "$LIB/narrow.zsh" && narrow "${0:A}" "$@" || exit 2
shift
source "$LIB/own.zsh" && source "$LIB/hub.zsh" && source "$LIB/report.zsh" && source "${0:A:h}/items.zsh" || exit 2
main "$@"
