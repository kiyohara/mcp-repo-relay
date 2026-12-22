#!/bin/zsh -f
# The scenes of ../run.zsh, with a fake sudo: the other user is then a process
# of the same user, so nothing here says anything about #37 or #42 to #44.
# The real sudo is never called. See runner.zsh.
T=${0:A:h}
source $T/runner.zsh
