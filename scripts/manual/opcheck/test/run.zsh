#!/bin/zsh -f
# Test scripts/manual/opcheck/run.zsh with a fake op. The real op is never
# reached: PATH holds the folder of the fake and /usr/bin:/bin only, and each
# scene first checks that the name op resolves to the fake.
#
#   scripts/manual/opcheck/test/run.zsh
#
# The fake (op below) keeps the state of the approval. It answers with the
# mock of the Go tests (internal/testutil/opmock/testdata/bin/op), so that the
# forms in run.zsh and the mock cannot drift apart, except where a scene asks
# for something else. The values are dummies.

emulate -R zsh
setopt no_unset
LC_ALL=C

here=${0:A:h}
repo_root=${here:h:h:h:h}
script=$repo_root/scripts/manual/opcheck/run.zsh
mock=$repo_root/internal/testutil/opmock/testdata/bin/op

PATH=/usr/bin:/bin
work=$(mktemp -d "${${TMPDIR:-/tmp}%/}/mrr-opcheck-test.XXXXXX") || exit 1
trap 'rm -rf -- "${work:?}"' EXIT

typeset -i checks=0 failures=0 scenes=0

check() {
  checks+=1
  if [[ $2 != "$3" ]]; then
    failures+=1
    print -r -- "FAIL $scene: $1: got <$2>, want <$3>"
  fi
}

# field <item> <column>: one field of result.tsv.
field() { awk -F '\t' -v i="$1" -v c="$2" '$1 == i { print $c }' "$dir"/results/opcheck-*/result.tsv }
summary() { awk -F '\t' -v k="$1" '$1 == k { print $2 }' "$dir"/results/opcheck-*/summary.txt }
verdicts() {
  local item
  local -a out
  for item in 3 10.1 10.2 5 1 2.1 2.2 7 8.1 8.2 4; do out+=($(field $item 2)); done
  print -r -- "$out"
}
calls() { [[ -e $dir/fake/calls ]] && wc -l <"$dir/fake/calls" | tr -d ' ' || print 0 }

# scene <name> <mode of the fake> <lines typed> [argument...]: run the check.
scene() {
  local mode=$2 typed=$3
  scene=$1
  shift 3
  scenes+=1
  dir=$work/$scene
  mkdir -p "$dir/fake" "$dir/tmp" "$dir/home" "$dir/results"
  print -r -- "$mode" >"$dir/fake/mode"
  print -r -- "$mock" >"$dir/fake/mock"
  cat >"$dir/fake/op" <<'EOF'
#!/bin/bash
# A fake op: the mock of the Go tests, with an approval that is refused once.
here=$(cd "$(dirname "$0")" && pwd)
mode=$(cat "$here/mode")
echo call >>"$here/calls"
env | sed 's/=.*//' | sort >"$here/env"
[ -t 0 ] && echo tty >>"$here/stdin"
export OP_MOCK_FIXTURES="$here/fixtures"
value=github_pat_dummy
[ "$mode" = other-value ] && value=not_the_dummy_value_SECRETMARK
{
  echo "op://Private/mcp-repo-relay-mock-check/token=$value"
  echo "op://My Vault/other/section/token=$value"
} >"$here/fixtures"
error() {
  echo "[ERROR] 2026/12/22 10:00:00 $*" >&2
  exit "${status:-1}"
}
last="${!#}"
if [ "$1" = --version ]; then
  [ "$mode" = version-text ] && { echo "op 2.42.0 of SECRETMARK"; exit 0; }
  exec "$(cat "$here/mock")" "$@"
fi
case "$last" in
  op://NoSuchVaultXyz/*)
    [ "$mode" = real-like ] && error "could not read secret '$last': \"NoSuchVaultXyz\" isn't a vault in this account"
    ;;
  */no-such-item-xyz/*)
    [ "$mode" = real-like ] && error "could not read secret '$last': could not get item Private/no-such-item-xyz: \"no-such-item-xyz\" isn't an item in the \"Private\" vault. SECRETMARK"
    [ "$mode" = exit-status ] && { status=6; error "could not read secret '$last': \"no-such-item-xyz\" isn't an item in the \"Private\" vault"; }
    [ "$mode" = two-lines ] && { echo "a line before" >&2; }
    [ "$mode" = stdout-on-failure ] && echo SECRETMARK
    ;;
  op://?*/?*/?*)
    if [ ! -e "$here/refused" ]; then
      : >"$here/refused"
      [ "$mode" != approved ] && export OP_MOCK_FAIL=denied
    elif [ "$mode" = refused-twice ]; then
      export OP_MOCK_FAIL=denied
    elif [ "$mode" = locked ]; then
      export OP_MOCK_FAIL=locked
    elif [ "$mode" = no-item ]; then
      export OP_MOCK_FAIL=not_found
    elif [ "$mode" = newline-kept ]; then
      echo "$value"
      exit 0
    elif [ "$mode" = notice ]; then
      echo "a notice SECRETMARK" >&2
    elif [ "$mode" = interrupt ]; then
      kill -INT "$PPID"
    fi
    ;;
  *)
    [ "$mode" = dialog-early ] && error "authorization prompt dismissed, please try again"
    ;;
esac
exec "$(cat "$here/mock")" "$@"
EOF
  chmod 700 "$dir/fake/op"
  print -rn -- "$typed" >"$dir/typed"

  # The name op has to be the fake before anything runs.
  if [[ $(PATH="$dir/fake:/usr/bin:/bin" whence -p op) != "$dir/fake/op" ]]; then
    print -r -- "FAIL $scene: op is not the fake; nothing was run"
    exit 1
  fi
  env -i HOME="$dir/home" TMPDIR="$dir/tmp" PATH="$dir/fake:/usr/bin:/bin" OP_ACCOUNT=x \
    SCRIPT="$script" RESULTS="$dir/results" \
    /bin/zsh -f -c 'source "$SCRIPT"; require_terminal() { : }; results_root=$RESULTS; main "$@"' opcheck-test "$@" \
    <"$dir/typed" >"$dir/terminal" 2>&1
  code=$?

  # In every scene: nothing of the reference, the value or the text of op, no
  # path and no leftover folder.
  check "leak in the result" "$(cat "$dir"/results/*/*(N) /dev/null | grep -cE 'op://|mock-check|Private|My Vault|SECRETMARK|dummy|isn|ERROR|/')" 0
  if [[ $scene != help ]]; then # the help names the default check item
    check "leak on the terminal" "$(grep -cE 'mock-check|My Vault|SECRETMARK|isn.t|ERROR' "$dir/terminal")" 0
  fi
  check "temporary folder" "$(ls "$dir/tmp")" ""
}

all_pass="pass pass pass pass pass pass pass pass pass pass pass"
yes3=$'y\ny\ny\n'

scene matches match $yes3
check "exit status" $code 0
check verdicts "$(verdicts)" "$all_pass"
check "calls of op" "$(calls)" 10
check "version" "$(summary op_version)" 2.42.0
check "next" "$(summary next)" go-on
check "how" "$(summary how)" complete
check "counts" "$(summary pass) $(summary fail) $(summary not-run)" "11 0 7"
check "item 1" "$(field 1 3) $(field 1 6) $(field 1 7)" "0 17 0a"
check "item 2.2" "$(field 2.2 3) $(field 2.2 6) $(field 2.2 7)" "0 16 79"
check "item 5" "$(field 5 3) $(field 5 4) $(field 5 5) $(field 5 6)" "1 yes denied 0"
check "item 4" "$(field 4 8)" 6-of-6
check "cut items" "$(awk -F '\t' '$8 == "cut-2026-12-22" && $2 == "not-run" { print $1 }' "$dir"/results/*/result.tsv | tr '\n' ' ')" "6 9 10a 11 12 14 15 "
check "columns" "$(awk -F '\t' '{ print NF }' "$dir"/results/*/result.tsv | sort -u)" 8
check "variables of op" "$(grep -vE '^(PWD|SHLVL|_|OLDPWD)$' "$dir/fake/env" | tr '\n' ' ')" "HOME PATH TMPDIR "
check "stdin of op" "$([[ -e $dir/fake/stdin ]] && print tty)" ""
check "NEXT line" "$(grep -c '^opcheck: NEXT: go on' "$dir/terminal")" 1
check "asks to cancel" "$(grep -c 'CANCEL the next 1Password dialog' "$dir/terminal")" 1
check "asks to approve" "$(grep -c 'APPROVE the next 1Password dialog' "$dir/terminal")" 1

scene other-forms real-like $yes3
check "exit status" $code 2
check verdicts "$(verdicts)" "pass pass pass pass pass pass pass fail pass pass pass"
check "item 7" "$(field 7 4) $(field 7 5) $(field 7 8)" "no no-item message"
check "item 8.1" "$(field 8.1 4) $(field 8.1 5) $(field 8.1 8)" "no no-vault message"
check "next" "$(summary next)" go-on

scene not-refused approved $yes3
check "exit status" $code 2
check verdicts "$(verdicts)" "pass pass pass fail pass pass pass pass pass pass pass"
check "item 5" "$(field 5 3) $(field 5 5) $(field 5 8)" "0 none not-refused"
check "item 4" "$(field 4 8)" 5-of-5

scene refused-twice refused-twice $yes3
check "exit status" $code 1
check verdicts "$(verdicts)" "pass pass pass pass fail not-run not-run not-run not-run not-run pass"
check "item 1" "$(field 1 5) $(field 1 8)" "denied exit,stdout,stderr"
check "item 7" "$(field 7 8)" stopped
check "next" "$(summary next)" stop
check "calls of op" "$(calls)" 5

scene no-item no-item $yes3
check "exit status" $code 1
check "item 1" "$(field 1 5)" no-item
check "hint" "$(grep -c -- '--ask-ref' "$dir/terminal")" 1

scene locked locked $yes3
check "exit status" $code 1
check "item 1" "$(field 1 5)" app-unreachable

scene other-value other-value $yes3
check "exit status" $code 1
check "item 1" "$(field 1 2) $(field 1 6) $(field 1 7) $(field 1 8)" "fail withheld withheld other-value"
check "calls of op" "$(calls)" 5

scene newline-kept newline-kept $yes3
check "exit status" $code 1
check "item 2.1" "$(field 2.1 2) $(field 2.1 6) $(field 2.1 7) $(field 2.1 8)" "fail 17 0a stdout"
check "next" "$(summary next)" stop
check "how" "$(summary how)" complete

scene notice-on-success notice $yes3
check "exit status" $code 2
check "item 1" "$(field 1 2) $(field 1 5) $(field 1 6) $(field 1 8)" "fail other 17 stderr"
check "next" "$(summary next)" go-on

scene exit-status exit-status $yes3
check "exit status" $code 2
check "item 7" "$(field 7 2) $(field 7 3) $(field 7 8)" "fail 6 exit"
check "item 4" "$(field 4 2) $(field 4 8)" "fail 5-of-6"

scene two-lines two-lines $yes3
check "exit status" $code 2
check "item 7" "$(field 7 2) $(field 7 8)" "fail stderr-lines,stderr-head,message"

scene stdout-on-failure stdout-on-failure $yes3
check "exit status" $code 2
check "item 7" "$(field 7 2) $(field 7 6) $(field 7 8)" "fail withheld stdout"

scene version-text version-text $yes3
check "exit status" $code 2
check "item 3" "$(field 3 2) $(field 3 6) $(field 3 8)" "fail withheld stdout"
check "version" "$(summary op_version)" unknown

scene dialog-early dialog-early $yes3
check "exit status" $code 2
check "item 10.1" "$(field 10.1 2) $(field 10.1 5) $(field 10.1 8)" "fail denied message,dialog-opened"

scene interrupt interrupt $yes3
check "exit status" $code 1
check "how" "$(summary how)" interrupted
check "item 1" "$(field 1 2) $(field 1 8)" "not-run interrupted"

scene not-confirmed match $'n\n'
check "exit status" $code 1
check "calls of op" "$(calls)" 0
check "no result" "$(ls "$dir/results")" ""

scene stopped-before-the-dialog match $'y\n'
check "exit status" $code 1
check "how" "$(summary how)" stopped
check "calls of op" "$(calls)" 3

scene asked-again match $'y\nn\n\ny\ny\n'
check "exit status" $code 0
check verdicts "$(verdicts)" "$all_pass"

scene ask-ref match $'"op://My Vault/other/section/token"\n'$yes3 --ask-ref
check "exit status" $code 0
check verdicts "$(verdicts)" "$all_pass"

for bad in 'My Vault/other/token' 'op://My Vault/other' 'op://a//b' 'op://a/b/c/d/e' ''; do
  scene bad-ref-$((scenes)) match "$bad"$'\n'$yes3 --ask-ref
  check "exit status" $code 1
  check "calls of op" "$(calls)" 0
done

scene unknown-argument match '' op://My/ref/given
check "exit status" $code 1
check "calls of op" "$(calls)" 0

scene help match '' --help
check "exit status" $code 0
check "calls of op" "$(calls)" 0

print -r -- "opcheck test: $scenes scenes, $checks checks, $failures failures"
(( failures == 0 ))
