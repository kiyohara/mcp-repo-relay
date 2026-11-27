#!/usr/bin/env bash
# Run the Go tests natively on macOS without Go on the host (README §14.1).
#
#   scripts/test-darwin.sh                                  # all packages
#   scripts/test-darwin.sh ./internal/cli                   # some packages
#   scripts/test-darwin.sh ./... -- -test.v -test.run Foo   # flags for the test binaries
#
# How it works:
#   1. In the development container, `go test -c` cross-compiles one test
#      binary per package (GOOS=darwin) into bin/darwin-test/.
#   2. On the Mac, each binary runs with its package directory as the working
#      directory, exactly as `go test` would run it.
#
# This is how macOS-specific behaviour is covered (unix socket path length,
# file locks, detaching processes, $TMPDIR). Tests therefore must not call
# `go` at run time; see "テストの書き方の制約" in CLAUDE.md.
#
# Flags after `--` go to the test binaries, so they need the `-test.` prefix.
# Exit status: 0 if every package passes, 1 otherwise.
# Compatible with the bash 3.2 that ships with macOS.

set -euo pipefail

self="test-darwin"
repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
out_rel="bin/darwin-test"

if [ "$(uname -s)" != "Darwin" ]; then
  echo "${self}: this script runs the test binaries on macOS; this host is $(uname -s)" >&2
  exit 1
fi

case "$(uname -m)" in
  arm64) goarch=arm64 ;;
  x86_64) goarch=amd64 ;;
  *) echo "${self}: unsupported architecture: $(uname -m)" >&2; exit 1 ;;
esac

patterns=()
test_flags=()
while [ "$#" -gt 0 ]; do
  if [ "$1" = "--" ]; then
    shift
    test_flags=("$@")
    break
  fi
  patterns+=("$1")
  shift
done
if [ "${#patterns[@]}" -eq 0 ]; then
  patterns=(./...)
fi

# Runs in the container. Lists the packages that have tests (for GOOS=darwin)
# and compiles one test binary per package:
#   bin/darwin-test/packages.txt        package directories, relative to the repository root
#   bin/darwin-test/<package dir>.test  the test binary of that package
build='set -eu
out="$1"; shift
rm -rf "$out"
mkdir -p "$out"
# Not a pipeline: with `set -e` a failing `go list` stops here with its own
# message and exit status.
go list -f "{{if or .TestGoFiles .XTestGoFiles}}{{.Dir}}{{end}}" "$@" > "$out/packages.raw"
sed -e "/^\$/d" -e "s#^$PWD/##" -e "s#^$PWD\$#.#" "$out/packages.raw" > "$out/packages.txt"
rm -f "$out/packages.raw"
while IFS= read -r dir; do
  mkdir -p "$(dirname "$out/$dir.test")"
  go test -c -o "$out/$dir.test" "./$dir"
done < "$out/packages.txt"'

if ! "${repo_root}/scripts/dev.sh" env GOOS=darwin GOARCH="${goarch}" \
  sh -c "${build}" sh "${out_rel}" "${patterns[@]}"; then
  echo "${self}: listing the packages or compiling the test binaries failed (see the error above)" >&2
  exit 1
fi

out="${repo_root}/${out_rel}"
if [ ! -s "${out}/packages.txt" ]; then
  echo "${self}: no package with tests matches: ${patterns[*]}" >&2
  exit 1
fi

failed=0
total=0
while IFS= read -r dir; do
  total=$((total + 1))
  echo "==> ${dir}" >&2
  # The 10 minute default matches `go test`; a later -test.timeout overrides it.
  if ! (cd "${repo_root}/${dir}" && "${out}/${dir}.test" -test.timeout=10m ${test_flags[@]+"${test_flags[@]}"} </dev/null); then
    failed=$((failed + 1))
  fi
done < "${out}/packages.txt"

if [ "${failed}" -gt 0 ]; then
  echo "${self}: ${failed} of ${total} package(s) failed (darwin/${goarch})" >&2
  exit 1
fi
echo "${self}: ${total} package(s) passed (darwin/${goarch})" >&2
