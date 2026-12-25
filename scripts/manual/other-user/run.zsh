#!/bin/zsh -f
# For the user. Whether another user of this Mac (here: the system user
# nobody, started with sudo) can take the port of an exec upstream, and
# whether the hub then sends it anything: #37 and #42 to #44 of
# docs/dev/manual-test/. See README.md.
#
# The user tells the orchestrator the last line only. However this ends (but
# for --help and --list), that line is one of the two of lastline; only the
# exit status varies in it.
lastline() {
  if [ "$1" -eq 0 ]; then print -r -- "other-user: DONE. Tell the orchestrator this line only"
  else print -r -- "other-user: STOPPED (exit status $1). Change nothing, start nothing, and tell the orchestrator this line only"; fi
}
LIB=${0:A:h:h}/lib
source "$LIB/narrow.zsh" && narrow "${0:A}" "$@" || { lastline 2; exit 2; }
shift
(( ${@[(I)--help|--list]} )) || zshexit() { lastline "$?"; }
source "$LIB/own.zsh" && source "$LIB/hub.zsh" && source "$LIB/report.zsh" && source "${0:A:h}/items.zsh" || exit 2
main "$@"
