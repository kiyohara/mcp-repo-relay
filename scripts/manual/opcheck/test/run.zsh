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

# Every last line that there is.
go_line="opcheck: NEXT: go on with command 2 of docs/dev/runbooks/s1.md"
stop_line="opcheck: NEXT: stop. Tell the orchestrator this line only"
lost_line="opcheck: NEXT: stop. The result was not written. Tell the orchestrator this line only"
left_line="opcheck: NEXT: stop. Temporary files are left. Tell the orchestrator this line only"
both_line="opcheck: NEXT: stop. The result was not written, and temporary files are left. Tell the orchestrator this line only"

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

# ends <exit status> <last line>: how the check ended.
ends() {
  check "exit status" $code $1
  check "last line" "$(tail -n 1 "$dir/terminal")" "$2"
}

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
printf '%s\n' "${!#}" >>"$here/refs"
env | sed 's/=.*//' | sort >"$here/env"
[ -t 0 ] && echo tty >>"$here/stdin"
export OP_MOCK_FIXTURES="$here/fixtures"
value=github_pat_dummy
case "$mode" in
  other-value | approved-other-value) value=not_the_dummy_value_SECRETMARK ;;
  dummy-prefix) value=github_pat_dummySECRETMARK ;;
esac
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
  op://no-such-vault-*)
    [ "$mode" = real-like ] && error "could not read secret '$last': \"no-such-vault\" isn't a vault in this account"
    [ "$mode" = unrelated ] && error "authorization prompt dismissed, please try again"
    ;;
  op://*/no-such-field-*)
    [ "$mode" = real-like ] && error "could not read secret '$last': item 'SECRETMARK' does not have a field 'x'"
    [ "$mode" = field-reads ] && { echo SECRETMARK; exit 0; }
    ;;
  */no-such-item-*)
    case "$mode" in
      real-like) error "could not read secret '$last': could not get item x: \"x\" isn't an item in the \"Private\" vault. SECRETMARK" ;;
      exit-status)
        status=6
        item=${last#op://Private/}
        error "could not read secret '$last': \"${item%/token}\" isn't an item in the \"Private\" vault"
        ;;
      two-lines) echo "a line before" >&2 ;;
      blank-line)
        "$(cat "$here/mock")" "$@"
        code=$?
        echo >&2
        exit "$code"
        ;;
      stdout-on-failure) echo SECRETMARK ;;
      missing-reads) echo SECRETMARK; exit 0 ;;
      missing-reads-dummy) echo github_pat_dummy; exit 0 ;;
    esac
    ;;
  op://?*/?*/?*)
    if [ ! -e "$here/refused" ]; then
      : >"$here/refused"
      case "$mode" in approved | approved-other-value) ;; *) export OP_MOCK_FAIL=denied ;; esac
    else
      case "$mode" in
        refused-twice) [ -e "$here/refused2" ] || { : >"$here/refused2"; export OP_MOCK_FAIL=denied; } ;;
        always-refused) export OP_MOCK_FAIL=denied ;;
        locked) export OP_MOCK_FAIL=locked ;;
        no-item) export OP_MOCK_FAIL=not_found ;;
        newline-kept) echo "$value"; exit 0 ;;
        n-keeps-newline) [ "$2" = -n ] && { echo "$value"; exit 0; } ;;
        read-without-newline) printf %s "$value"; exit 0 ;;
        two-newlines) printf '%s\n\n' "$value"; exit 0 ;;
        notice) echo "a notice SECRETMARK" >&2 ;;
        interrupt) kill -INT "$PPID" ;;
        terminate) kill -TERM "$PPID" ;;
        result-lost | result-lost-files-left) ln -sf /dev/null "$(echo "$here"/../results/opcheck-*)/result.tsv" ;;
        summary-lost) mkdir -p "$(echo "$here"/../results/opcheck-*)/summary.txt" ;;
        temporary-lost) rm -r "$TMPDIR"/mrr-opcheck.* ;;
      esac
      case "$mode" in *files-left) : >"$(echo "$TMPDIR"/mrr-opcheck.*)/extra" ;; esac
    fi
    ;;
  *)
    [ "$mode" = dialog-early ] && error "authorization prompt dismissed, please try again"
    [ "$mode" = malformed-reads ] && { echo SECRETMARK; exit 0; }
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
  [[ $mode != no-results-folder ]] || chmod 500 "$dir/results"
  env -i HOME="$dir/home" TMPDIR="$dir/tmp" PATH="$dir/fake:/usr/bin:/bin" OP_ACCOUNT=x \
    SCRIPT="$script" RESULTS="$dir/results" \
    /bin/zsh -f -c 'source "$SCRIPT"; require_terminal() { : }; results_root=$RESULTS; main "$@"' opcheck-test "$@" \
    <"$dir/typed" >"$dir/terminal" 2>&1
  code=$?

  # In every scene: nothing of the reference, the value or the text of op, no
  # path and no leftover folder; the last line is one of the fixed ones, and
  # there is no other line like it.
  check "leak in the result" "$(cat "$dir"/results/*/*(N.) /dev/null | grep -cE 'op://|mock-check|Private|My Vault|SECRETMARK|dummy|isn|ERROR|/')" 0
  check "value on the terminal" "$(grep -c github_pat "$dir/terminal")" 0
  if [[ $scene != help ]]; then # the help names the default check item
    check "leak on the terminal" "$(grep -cE 'mock-check|My Vault|SECRETMARK|isn.t|ERROR' "$dir/terminal")" 0
    check "one fixed last line" "$(tail -n 1 "$dir/terminal" | grep -cFx -e "$go_line" -e "$stop_line" -e "$lost_line" -e "$left_line" -e "$both_line") $(grep -c NEXT "$dir/terminal")" "1 1"
  fi
  if [[ $mode != *files-left ]]; then
    check "temporary folder" "$(ls "$dir/tmp")" ""
  fi
}

all_pass="pass pass pass pass pass pass pass pass pass pass pass"
yes3=$'y\ny\ny\n'

scene matches match $yes3
ends 0 "$go_line"
check verdicts "$(verdicts)" "$all_pass"
check "calls of op" "$(calls)" 10
check "version" "$(summary op_version)" 2.42.0
check "summary" "$(summary next) $(summary how) $(summary reason) $(summary trouble)" "go-on complete none none"
check "counts" "$(summary pass) $(summary fail) $(summary not-run)" "11 0 7"
check "item 1" "$(field 1 3) $(field 1 6) $(field 1 7)" "0 17 0a"
check "item 2.2" "$(field 2.2 3) $(field 2.2 6) $(field 2.2 7)" "0 16 79"
check "item 5" "$(field 5 3) $(field 5 4) $(field 5 5) $(field 5 6)" "1 yes denied 0"
check "item 4" "$(field 4 8)" 6-of-6
check "cut items" "$(awk -F '\t' '$8 == "cut-2026-12-22" && $2 == "not-run" { print $1 }' "$dir"/results/*/result.tsv | tr '\n' ' ')" "6 9 10a 11 12 14 15 "
check "columns" "$(awk -F '\t' '{ print NF }' "$dir"/results/*/result.tsv | sort -u)" 8
check "variables of op" "$(grep -vE '^(PWD|SHLVL|_|OLDPWD)$' "$dir/fake/env" | tr '\n' ' ')" "HOME PATH TMPDIR "
check "stdin of op" "$([[ -e $dir/fake/stdin ]] && print tty)" ""
check "asks to cancel" "$(grep -c 'CANCEL the next 1Password dialog' "$dir/terminal")" 1
check "asks to approve" "$(grep -c 'APPROVE the next 1Password dialog' "$dir/terminal")" 1
random='[0-9a-f]{32}'
check "random names" "$(grep -cE "^op://(Private/no-such-item-$random/token|no-such-vault-$random/no-such-item-$random/token|Private/mcp-repo-relay-mock-check/no-such-field-$random)$" "$dir/fake/refs")" 3
first=$(tail -n 1 "$dir/fake/refs")

scene new-names-each-time match $yes3
ends 0 "$go_line"
check "other names" "$([[ $(tail -n 1 "$dir/fake/refs") != "$first" ]] && print yes)" yes

scene other-forms real-like $yes3
ends 2 "$go_line"
check verdicts "$(verdicts)" "pass pass pass pass pass pass pass fail pass pass pass"
check "item 7" "$(field 7 4) $(field 7 5) $(field 7 8)" "no no-item message"
check "item 8.1" "$(field 8.1 4) $(field 8.1 5) $(field 8.1 8)" "no no-vault message"
check "item 8.2" "$(field 8.2 4) $(field 8.2 5) $(field 8.2 8)" "no no-field message"

scene unrelated-failure unrelated $yes3
ends 2 "$go_line"
check "item 8.1" "$(field 8.1 2) $(field 8.1 5) $(field 8.1 8)" "fail denied message,unrelated"

scene not-refused approved $yes3
ends 2 "$go_line"
check verdicts "$(verdicts)" "pass pass pass fail pass pass pass pass pass pass pass"
check "item 5" "$(field 5 3) $(field 5 5) $(field 5 8)" "0 none not-refused"
check "item 4" "$(field 4 8)" 5-of-5

scene not-refused-other-value approved-other-value $yes3
ends 1 "$stop_line"
check "item 5" "$(field 5 2) $(field 5 6) $(field 5 7)" "fail withheld withheld"
check "summary" "$(summary next) $(summary reason)" "stop other-value"
check "calls of op" "$(calls)" 4

# A cancel too many: the next read asks again, and the hub form works.
scene refused-twice refused-twice $yes3
ends 2 "$go_line"
check "item 1" "$(field 1 2) $(field 1 5) $(field 1 8)" "fail denied exit,stdout,stderr"
check "item 2.2" "$(field 2.2 2)" pass

scene always-refused always-refused $yes3
ends 1 "$stop_line"
check verdicts "$(verdicts)" "pass pass pass pass fail fail fail not-run not-run not-run pass"
check "item 7" "$(field 7 8)" stopped
check "summary" "$(summary next) $(summary reason)" "stop hub-form"
check "calls of op" "$(calls)" 7

scene no-item no-item $yes3
ends 1 "$stop_line"
check "item 2.2" "$(field 2.2 5)" no-item

scene locked locked $yes3
ends 1 "$stop_line"
check "item 2.2" "$(field 2.2 5)" app-unreachable

for mode in other-value dummy-prefix two-newlines; do
  scene value-$mode $mode $yes3
  ends 1 "$stop_line"
  check "item 1" "$(field 1 2) $(field 1 6) $(field 1 7) $(field 1 8)" "fail withheld withheld other-value"
  check "summary" "$(summary next) $(summary reason)" "stop other-value"
  check "calls of op" "$(calls)" 5
done

scene newline-kept newline-kept $yes3
ends 1 "$stop_line"
check "item 2.2" "$(field 2.2 2) $(field 2.2 6) $(field 2.2 7) $(field 2.2 8)" "fail 17 0a stdout"
check "summary" "$(summary next) $(summary reason)" "stop hub-form"

scene n-keeps-newline n-keeps-newline $yes3
ends 2 "$go_line"
check "item 2.1" "$(field 2.1 2) $(field 2.1 6) $(field 2.1 8)" "fail 17 stdout"

scene read-without-newline read-without-newline $yes3
ends 2 "$go_line"
check "item 1" "$(field 1 2) $(field 1 6) $(field 1 8)" "fail 16 stdout"

scene notice-on-success notice $yes3
ends 2 "$go_line"
check "item 1" "$(field 1 2) $(field 1 5) $(field 1 6) $(field 1 8)" "fail other 17 stderr"

scene exit-status exit-status $yes3
ends 2 "$go_line"
check "item 7" "$(field 7 2) $(field 7 3) $(field 7 8)" "fail 6 exit"
check "item 4" "$(field 4 2) $(field 4 8)" "fail 5-of-6"

scene two-lines two-lines $yes3
ends 2 "$go_line"
check "item 7" "$(field 7 2) $(field 7 8)" "fail stderr-lines,stderr-head,message"

scene blank-line-at-the-end blank-line $yes3
ends 2 "$go_line"
check "item 7" "$(field 7 2) $(field 7 8)" "fail stderr-lines"

for mode in missing-reads missing-reads-dummy stdout-on-failure; do
  scene $mode $mode $yes3
  ends 1 "$stop_line"
  check "item 7" "$(field 7 2) $(field 7 6) $(field 7 7) $(field 7 8)" "fail withheld withheld read-something"
  check "summary" "$(summary next) $(summary reason)" "stop read-something"
  check "calls of op" "$(calls)" 8
done

scene missing-field-reads field-reads $yes3
ends 1 "$stop_line"
check "item 8.2" "$(field 8.2 2) $(field 8.2 6) $(field 8.2 8)" "fail withheld read-something"

scene malformed-reads malformed-reads $yes3
ends 1 "$stop_line"
check "item 10.1" "$(field 10.1 2) $(field 10.1 6) $(field 10.1 8)" "fail withheld read-something"
check "calls of op" "$(calls)" 2

scene version-text version-text $yes3
ends 2 "$go_line"
check "item 3" "$(field 3 2) $(field 3 6) $(field 3 8)" "fail withheld stdout"
check "version" "$(summary op_version)" unknown

scene dialog-early dialog-early $yes3
ends 2 "$go_line"
check "item 10.1" "$(field 10.1 2) $(field 10.1 5) $(field 10.1 8)" "fail denied message,dialog-opened"

for mode in interrupt terminate; do
  scene $mode $mode $yes3
  ends 1 "$stop_line"
  check "summary" "$(summary how) $(summary reason)" "interrupted signal"
  check "item 1" "$(field 1 2) $(field 1 8)" "not-run interrupted"
done

# What the check leaves behind: no "go on" without the result, or with
# temporary files left.
scene result-lost result-lost $yes3
ends 1 "$lost_line"
check "summary" "$(summary next) $(summary trouble)" "stop no-result"

scene summary-lost summary-lost $yes3
ends 1 "$lost_line"

scene files-left files-left $yes3
ends 1 "$left_line"
check "summary" "$(summary next) $(summary trouble)" "stop files-left"
check "name of the folder" "$(grep -cE '^opcheck: temporary files are left in the folder mrr-opcheck\.[A-Za-z0-9]+ of your TMPDIR$' "$dir/terminal")" 1
check "only the extra file" "$(ls "$dir"/tmp/mrr-opcheck.*)" extra

scene both result-lost-files-left $yes3
ends 1 "$both_line"

scene temporary-lost temporary-lost $yes3
check "exit status" $code 1
check "summary" "$(summary next)" stop

scene no-results-folder no-results-folder $yes3
ends 1 "$stop_line"
check "calls of op" "$(calls)" 0
chmod 700 "$dir/results"

scene not-confirmed match $'n\n'
ends 1 "$stop_line"
check "calls of op" "$(calls)" 0
check "no result" "$(ls "$dir/results")" ""

scene stopped-before-the-dialog match $'y\n'
ends 1 "$stop_line"
check "summary" "$(summary how) $(summary reason)" "stopped input-ended"
check "calls of op" "$(calls)" 3

scene asked-again match $'y\nn\n\ny\ny\n'
ends 0 "$go_line"
check verdicts "$(verdicts)" "$all_pass"

scene ask-ref match $'"op://My Vault/other/section/token"\n'$yes3 --ask-ref
ends 0 "$go_line"
check verdicts "$(verdicts)" "$all_pass"

for bad in 'My Vault/other/token' 'op://My Vault/other' 'op://a//b' 'op://a/b/c/d/e' ''; do
  scene bad-ref-$((scenes)) match "$bad"$'\n'$yes3 --ask-ref
  ends 1 "$stop_line"
  check "calls of op" "$(calls)" 0
done

scene unknown-argument match '' op://My/ref/given
ends 1 "$stop_line"
check "calls of op" "$(calls)" 0

scene help match '' --help
check "exit status" $code 0
check "calls of op" "$(calls)" 0

print -r -- "opcheck test: $scenes scenes, $checks checks, $failures failures"
(( failures == 0 ))
