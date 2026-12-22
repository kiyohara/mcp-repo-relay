#!/bin/zsh -f
# Compare the real 1Password CLI with what the mock of op assumes
# (docs/manual-test.md section 1; the mock: internal/testutil/opmock and
# docs/test-doubles.md section 1.3). Only the user runs it, from a terminal:
# it calls the real op, and 1Password asks for approval.
#
#   scripts/manual/opcheck/run.zsh [--ask-ref]
#
# The user does four things: answers "y" to the path of op, cancels one
# dialog, approves one dialog, and says that it ended. The script judges.
#
# It reads the check item only (a dummy value, made for this check), never the
# item of the E2E token. The order keeps the dialogs few: what fails before an
# approval first, then the refusal on the first dialog, then the reads that
# one approval covers.
#
#   step       item of docs/manual-test.md section 1            dialog
#   3          op --version                                     none
#   10.1 10.2  a malformed reference (two forms)                none
#   5          the approval is refused                          1, cancel it
#   1          a read                                           1, approve it
#   2.1 2.2    a read with -n, with --no-newline                none
#   7          an item that does not exist                      none
#   8.1 8.2    a vault, a field that does not exist             none
#   4          the common form of the failures above (derived)  none
#
# Items 6, 9, 10a, 11, 12, 14 and 15 are recorded as not run
# (cut-2026-12-22).
#
# The result goes to bin/manual-results/opcheck-<UTC time>/ (bin/ is ignored
# by git): result.tsv and summary.txt. They hold fixed words, numbers and the
# version of op only. Never there, and never on the terminal: the reference,
# the names of the vault and the item, the text that op printed, a value. A
# value that is not the dummy one has not even its length written.
#
# op gets HOME, PATH and TMPDIR only, as in the E2E, and /dev/null as stdin.
#
# Exit status: 0 when every step passed; 2 when the check ran to its end, the
# reads worked and something else differs from the mock (a finding: go on);
# 1 when the user has to stop (a read did not work, the check was stopped, or
# it could not start).

emulate -R zsh
setopt no_unset
LC_ALL=C

self=opcheck
here=${0:A:h}
repo_root=${here:h:h:h}
results_root=$repo_root/bin/manual-results

dummy=github_pat_dummy
ref=op://Private/mcp-repo-relay-mock-check/token
cut_reason=cut-2026-12-22

steps=(3 10.1 10.2 5 1 2.1 2.2 7 8.1 8.2 4)
cut_items=(6 9 10a 11 12 14 15)
typeset -A verdict xcode form kind bytes last note common

op_path=
op_env_path=
result_dir=
tmp_dir=
started=
op_version=unknown
# bad_reads counts the reads (steps 1, 2.1, 2.2) that did not give the value.
typeset -i bad_reads=0

usage() {
  print -r -- "Usage: scripts/manual/opcheck/run.zsh [--ask-ref]

Compares the real 1Password CLI with what the mock of op assumes. It calls the
real op: cancel the first 1Password dialog and approve the second one, when the
script asks for it. Use a new terminal window (an approval lasts for a while).

  --ask-ref   ask for the reference of the check item (it is not shown), when
              the item is not op://Private/mcp-repo-relay-mock-check/token.
              Its value must be the dummy one, github_pat_dummy.
              Never give the item of the E2E token
  --help      show this text and end (nothing is run)

The result is written to bin/manual-results/opcheck-<UTC time>/."
}

say() { print -r -- "$self: $*" }

# Before anything of the check exists: say why, and end.
fail() {
  print -r -u2 -- "$self: $*"
  exit 1
}

require_terminal() {
  [[ -t 0 && -t 1 && -t 2 ]] || fail "run it from a terminal (do not redirect or pipe it)"
}

# valid_ref reports whether $1 has the form op://<vault>/<item>[/<section>]/<field>.
valid_ref() {
  [[ $1 == op://* && $1 != *[[:cntrl:]]* ]] || return 1
  [[ ${1#op://} =~ '^[^/]+/[^/]+/[^/]+(/[^/]+)?$' ]]
}

# wait_ready asks until the answer is y. The end of the input stops the check.
wait_ready() {
  local answer
  while true; do
    print -rn -- "Ready? Type y and press Enter: "
    read -r answer || { print; finish stopped }
    [[ $answer == y ]] && return 0
  done
}

# run_op runs op with the arguments; its output goes to two files of the
# temporary folder. rc is its exit status.
run_op() {
  local -a vars
  vars=("HOME=$HOME" "PATH=$op_env_path")
  [[ -n ${TMPDIR:-} ]] && vars+=("TMPDIR=$TMPDIR")
  rm -f -- "$tmp_dir/out" "$tmp_dir/err"
  env -i "${vars[@]}" "$op_path" "$@" </dev/null >"$tmp_dir/out" 2>"$tmp_dir/err"
  rc=$?
}

size_of() { local n; n=$(wc -c <"$1"); print -r -- ${n//[^0-9]/} }
last_of() { local b; b=$(tail -c 1 "$1" | od -An -tx1); print -r -- ${b//[^0-9a-f]/} }

# measure_out notes the length and the last byte of stdout. A value that does
# not begin with the dummy one is not described at all.
measure_out() {
  local step=$1 n
  n=$(size_of "$tmp_dir/out")
  if (( n == 0 )); then
    bytes[$step]=0 last[$step]=-
  elif head -c $#dummy "$tmp_dir/out" | cmp -s - "$tmp_dir/want.n"; then
    bytes[$step]=$n last[$step]=$(last_of "$tmp_dir/out")
  else
    bytes[$step]=withheld last[$step]=withheld
  fi
}

# classify prints one fixed word for the text in stderr. It is a wide look: a
# text can have the word of a form and still differ from the form.
classify() {
  local text
  text=$(<"$tmp_dir/err")
  case $text in
    '') print none ;;
    *'authorization prompt dismissed'*) print denied ;;
    *'authorization timeout'*) print timeout ;;
    *'invalid secret reference'* | *'secret references should match'*) print invalid-ref ;;
    *"isn't an item"*) print no-item ;;
    *"isn't a vault"*) print no-vault ;;
    *"isn't a field"* | *'have a field'*) print no-field ;;
    *'connecting to desktop app'*) print app-unreachable ;;
    *'signed in'* | *'No accounts'* | *'no account'*) print not-signed-in ;;
    *) print other ;;
  esac
}

# judge_failure <step> <message> <strict|loose>: the last op had to fail with
# this message. The common form (item 4) is: exit status 1, nothing on stdout,
# and one line "[ERROR] YYYY/MM/DD HH:MM:SS <message>" on stderr. With loose,
# another message is noted and does not fail the step.
judge_failure() {
  local step=$1 want=$2 how=$3 text
  local -a wrong
  text=$(<"$tmp_dir/err")
  measure_out $step
  xcode[$step]=$rc
  kind[$step]=$(classify)
  (( rc == 1 )) || wrong+=(exit)
  [[ ${bytes[$step]} == 0 ]] || wrong+=(stdout)
  if [[ ! -s $tmp_dir/err ]]; then
    wrong+=(stderr-empty)
  elif [[ $text == *$'\n'* || $(last_of "$tmp_dir/err") != 0a ]]; then
    wrong+=(stderr-lines)
  fi
  if [[ $text =~ '^\[ERROR\] [0-9]{4}/[0-9]{2}/[0-9]{2} [0-9]{2}:[0-9]{2}:[0-9]{2} ' ]]; then
    text=${text:$#MATCH}
  else
    [[ -s $tmp_dir/err ]] && wrong+=(stderr-head)
    text=
  fi
  if (( rc != 0 )); then
    common[$step]=$(( $#wrong == 0 ))
  fi
  form[$step]=yes
  if (( $#wrong > 0 )) || [[ $text != "$want" ]]; then
    form[$step]=no
  fi
  verdict[$step]=pass
  if (( $#wrong > 0 )) || [[ $how == strict && ${form[$step]} == no ]]; then
    verdict[$step]=fail
  fi
  [[ $text == "$want" ]] || wrong+=(message)
  note[$step]=${(j:,:)wrong:--}
}

# judge_read <step> <file>: the last op had to print exactly the file.
judge_read() {
  local step=$1 want=$2
  local -a wrong
  measure_out $step
  xcode[$step]=$rc
  kind[$step]=$(classify)
  (( rc == 0 )) || wrong+=(exit)
  if [[ ${bytes[$step]} == withheld ]]; then
    wrong+=(other-value)
  elif ! cmp -s "$tmp_dir/out" "$want"; then
    wrong+=(stdout)
  fi
  (( $#wrong == 0 )) || bad_reads+=1
  # Text on stderr differs from the mock, but the hub does not look at it.
  [[ ! -s $tmp_dir/err ]] || wrong+=(stderr)
  form[$step]=yes verdict[$step]=pass
  if (( $#wrong > 0 )); then
    form[$step]=no verdict[$step]=fail
  fi
  note[$step]=${(j:,:)wrong:--}
}

judge_version() {
  local text
  local -a wrong
  text=$(<"$tmp_dir/out")
  xcode[3]=$rc
  kind[3]=$(classify)
  bytes[3]=withheld last[3]=withheld
  (( rc == 0 )) || wrong+=(exit)
  if [[ $text =~ '^[0-9]{1,4}\.[0-9]{1,4}\.[0-9]{1,4}(-beta\.[0-9]{1,4})?$' ]]; then
    op_version=$text
    bytes[3]=$(size_of "$tmp_dir/out") last[3]=$(last_of "$tmp_dir/out")
    (( bytes[3] == $#text + 1 )) && [[ ${last[3]} == 0a ]] || wrong+=(stdout)
  else
    wrong+=(stdout)
  fi
  [[ ! -s $tmp_dir/err ]] || wrong+=(stderr)
  form[3]=yes verdict[3]=pass
  if (( $#wrong > 0 )); then
    form[3]=no verdict[3]=fail
  fi
  note[3]=${(j:,:)wrong:--}
}

# judge_common: item 4, from the steps where op failed.
judge_common() {
  local step
  local -i n=0 good=0
  for step in ${(k)common}; do
    n+=1 good+=${common[$step]}
  done
  (( n > 0 )) || return 0
  verdict[4]=fail form[4]=no
  if (( good == n )); then
    verdict[4]=pass form[4]=yes
  fi
  note[4]=$good-of-$n
}

row() { print -r -- "${(pj:\t:)@}" }

# finish <complete|stopped|interrupted>: write the result, remove the
# temporary folder, say what to do next, and end.
finish() {
  local how=$1 step next=stop
  local -i passed=0 failed=0 skipped=0 st=1
  trap '' INT TERM HUP
  judge_common
  for step in $steps; do
    if [[ ${verdict[$step]} == not-run ]]; then note[$step]=$how; fi
    case ${verdict[$step]} in
      pass) passed+=1 ;;
      fail) failed+=1 ;;
      *) skipped+=1 ;;
    esac
  done
  skipped+=$#cut_items
  if [[ $how == complete ]] && (( bad_reads == 0 )); then
    next=go-on
    st=$(( failed > 0 ? 2 : 0 ))
  fi
  {
    row item verdict exit form kind stdout_bytes stdout_last note
    for step in $steps; do
      row $step ${verdict[$step]} ${xcode[$step]} ${form[$step]} ${kind[$step]} ${bytes[$step]} ${last[$step]} ${note[$step]}
    done
    for step in $cut_items; do
      row $step not-run - - - - - $cut_reason
    done
  } >"$result_dir/result.tsv" || { say "the result could not be written"; next=stop st=1 }
  {
    row format 1
    row started $started
    row ended $(date -u +%Y%m%dT%H%M%SZ)
    row op_version $op_version
    row how $how
    row pass $passed
    row fail $failed
    row not-run $skipped
    row next $next
  } >"$result_dir/summary.txt" || { say "the summary could not be written"; next=stop st=1 }
  rm -f -- "$tmp_dir/out" "$tmp_dir/err" "$tmp_dir/want" "$tmp_dir/want.n"
  rmdir -- "$tmp_dir" || say "the temporary folder could not be removed"
  print
  say "$passed passed, $failed failed, $skipped not run"
  say "result: bin/manual-results/${result_dir:t}"
  if (( failed > 0 )) && [[ $next == go-on ]]; then
    say "a failed step is a finding for the orchestrator, not a mistake of yours"
  fi
  if [[ $next == go-on ]]; then
    say "NEXT: go on with the next command of docs/runbooks/s1.md"
  else
    say "NEXT: stop here, and tell the orchestrator this line and the result line"
  fi
  exit $st
}

main() {
  local arg answer vault item bad
  local -i ask_ref=0 rc=0
  for arg in "$@"; do
    case $arg in
      --help | -h) usage; exit 0 ;;
      --ask-ref) ask_ref=1 ;;
      *) fail "unknown argument (see --help)" ;;
    esac
  done
  require_terminal
  [[ -n ${HOME:-} ]] || fail "HOME is not set"
  op_path=$(whence -p op) || fail "op is not in PATH"
  [[ $op_path == /* ]] || fail "the path of op is not absolute"
  op_env_path=$PATH
  # The tools of this script are the ones of macOS.
  path=(/usr/bin /bin /usr/sbin /sbin)

  if (( ask_ref )); then
    print -rn -- "Paste the reference of the check item (not shown), then press Enter: "
    read -rs ref || fail "no reference was given"
    print
    ref=${${ref#\"}%\"}
    valid_ref "$ref" || fail "that is not a reference (op://<vault>/<item>/<field>)"
  fi
  vault=${${ref#op://}%%/*}
  item=${${${ref#op://}#*/}%%/*}

  print -r -- "This check runs the real 1Password CLI:"
  print -r -- "  op: $op_path"
  print -r -- "It reads the check item with the dummy value only. Two dialogs are expected:"
  print -r -- "you cancel the first and approve the second, when the script asks for it."
  print -rn -- "Is this your 1Password CLI? [y/N] "
  read -r answer || answer=
  [[ $answer == y ]] || fail "not confirmed; op was not run"

  umask 077
  started=$(date -u +%Y%m%dT%H%M%SZ)
  mkdir -p -- "$results_root" || fail "the folder of the results could not be made"
  result_dir=$results_root/opcheck-$started
  mkdir -- "$result_dir" || fail "the folder of the result could not be made; start again"
  tmp_dir=$(mktemp -d "${${TMPDIR:-/tmp}%/}/mrr-opcheck.XXXXXX") || fail "the temporary folder could not be made"
  for arg in $steps; do
    verdict[$arg]=not-run xcode[$arg]=- form[$arg]=- kind[$arg]=- bytes[$arg]=- last[$arg]=- note[$arg]=-
  done
  trap 'finish interrupted' INT TERM HUP
  print -r -- $dummy >"$tmp_dir/want"
  print -rn -- $dummy >"$tmp_dir/want.n"

  print
  say "part 1 of 3: no dialog is expected. If one opens, CANCEL it."
  run_op --version
  judge_version
  for arg bad in 10.1 Private/item/token 10.2 op://Private/item; do
    run_op read "$bad"
    judge_failure $arg "could not read secret '$bad': invalid secret reference '$bad': secret references should match op://<vault>/<item>[/<section>]/<field>" strict
    [[ ${kind[$arg]} != denied ]] || note[$arg]+=,dialog-opened
  done

  print
  say "part 2 of 3: CANCEL the next 1Password dialog."
  wait_ready
  run_op read "$ref"
  judge_failure 5 "authorization prompt dismissed, please try again" strict
  if (( rc == 0 )); then
    note[5]=not-refused
    say "that read was not refused; going on"
  fi

  print
  say "part 3 of 3: APPROVE the next 1Password dialog (and any later one)."
  wait_ready
  run_op read "$ref"
  judge_read 1 "$tmp_dir/want"
  if (( rc != 0 )) || [[ ${bytes[1]} == withheld ]]; then
    case ${kind[1]} in
      no-item | no-vault | no-field)
        say "the check item was not found (for an item in another place, there is --ask-ref)"
        ;;
      denied) say "the dialog that had to be approved was canceled" ;;
      *) [[ ${bytes[1]} != withheld ]] || say "the value of that item is not the dummy one, github_pat_dummy" ;;
    esac
    finish stopped
  fi
  run_op read -n "$ref"
  judge_read 2.1 "$tmp_dir/want.n"
  run_op read --no-newline "$ref"
  judge_read 2.2 "$tmp_dir/want.n"

  bad="op://$vault/no-such-item-xyz/token"
  run_op read "$bad"
  judge_failure 7 "could not read secret '$bad': \"no-such-item-xyz\" isn't an item in the \"$vault\" vault" strict
  # The mock has no form of its own for these two: it answers as for 7.
  bad="op://NoSuchVaultXyz/item/token"
  run_op read "$bad"
  judge_failure 8.1 "could not read secret '$bad': \"item\" isn't an item in the \"NoSuchVaultXyz\" vault" loose
  bad="${ref%/*}/no-such-field"
  run_op read "$bad"
  judge_failure 8.2 "could not read secret '$bad': \"$item\" isn't an item in the \"$vault\" vault" loose

  finish complete
}

# A test sources this file and calls main with its own require_terminal and
# results_root.
if [[ $ZSH_EVAL_CONTEXT == toplevel ]]; then
  main "$@"
fi
