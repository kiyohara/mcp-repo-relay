# dcleanup from another terminal than the one that started the relay: $1 = D, $2 = DI
T=${0:A:h}
source $T/safe.zsh && baseok && [[ "$1" == "$BASE"/w.??????/mrr-m3.scene1 ]] || { echo "not started by a scene: nothing is run"; exit 98; }
[ "$(command -v docker)" = "$T/fake/first/docker" ] && [ "$(command -v op)" = "$T/fake/first/op" ] || { echo "NOT THE FAKES: nothing is run"; exit 99; }
source $T/../own.zsh
DK=($T/fake/first/docker --context fake)
D=$1; DI=$2; B=$T/fake/relay; export XDG_STATE_HOME=$D/state
dcleanup
