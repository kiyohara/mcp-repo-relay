#!/bin/sh
# Prints the op and the docker that a relay started from here would use, as
# "op <path>" and "docker <path>". It runs neither of them. The rules for PATH
# are not written again here: the test binary of internal/e2e/harness finds
# them, as for run.sh --resolve-only. s3.sh puts a copy of this file in bin/ of
# its work folder; s3.sh and s3-front.sh run that copy.
#
# The binary also wants a reference file. It gets the work folder's own no-ref,
# which names nothing: the user's file is not read here.
#
# It fails, and prints nothing, when there is anything else than the two lines:
# with a line break in PATH, a path could be cut.
set -u
work=${0%/bin/s3-resolve.sh}
nl='
'
case "${PATH:-}" in *"$nl"*) exit 1 ;; esac
IFS= read -r folder <"$work/harness-folder" || exit 1
out=$(cd "$folder" && exec /usr/bin/env -i HOME="${HOME:-}" PATH="${PATH:-}" TMPDIR="${TMPDIR:-/tmp}" \
  MCP_RELAY_E2E=1 MCP_RELAY_E2E_MODE=resolve \
  MCP_RELAY_E2E_OP_REF_FILE="$work/no-ref" MCP_RELAY_E2E_BIN="$work/bin/mcp-repo-relay" \
  "$work/bin/harness.test" -test.run '^TestE2E$' -test.timeout=2m 2>/dev/null </dev/null) || exit 1
# The last line of a test binary that ended well.
case "$out" in *"${nl}PASS") ;; *) exit 1 ;; esac
out=${out%"${nl}PASS"}
case "$out" in
  *"$nl"*"$nl"*) exit 1 ;;
  "e2e-resolved: op /"?*"${nl}e2e-resolved: docker /"?*) ;;
  *) exit 1 ;;
esac
printf '%s\n' "$out" | /usr/bin/sed 's/^e2e-resolved: //'
