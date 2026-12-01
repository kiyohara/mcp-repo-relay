#!/usr/bin/env bash
# Run the Go tests natively on macOS without Go on the host (README §14.1).
#
#   scripts/test-darwin.sh                                  # all packages
#   scripts/test-darwin.sh ./internal/cli                   # some packages
#   scripts/test-darwin.sh ./... -- -test.v -test.run Foo   # flags for the test binaries
#   scripts/test-darwin.sh --race                           # with the race detector
#   scripts/test-darwin.sh --race ./internal/hub -- -test.count=3
#
# How it works:
#   1. In the development container, `go test -c` cross-compiles one test
#      binary per package (GOOS=darwin) into bin/darwin-test/
#      (with --race: `go test -c -race` into bin/darwin-test-race/).
#   2. On the Mac, each binary runs with its package directory as the working
#      directory, exactly as `go test` would run it.
#
# This is how macOS-specific behaviour is covered (unix socket path length,
# file locks, detaching processes, $TMPDIR). Tests therefore must not call
# `go` at run time; see "テストの書き方の制約" in CLAUDE.md.
#
# --race (opt-in; README §14.2): builds the test binaries with the race
# detector and runs them. It may come anywhere before `--`, before or after
# the packages; after `--` it would go to the test binaries. Before `--`,
# any other argument that starts with `-` is an error (exit status 1, before
# anything is built): a `-race` with one hyphen, or a flag meant for the test
# binaries, would otherwise reach only `go list` and be dropped without a
# word, and a run meant with the race detector would pass without it. Every
# argument that does not start with `-` is a package pattern. The race detector on darwin needs no cgo, so CGO_ENABLED stays 0
# and the binaries still depend on system libraries only. GORACE is not set
# here (the children of the tests: README §10 D42). Without --race, nothing
# changes: the same binaries in bin/darwin-test/ and the same output. With
# it, the summary says "race", and each failed package is named with its exit
# status. A race while the tests run fails the test (or the run, when it is
# outside a test) and the binary exits with 1. Exit status 66 is a race that
# the testing package did not see: one that starts after the tests, during
# the second of sleep at exit, so the binary prints PASS and then the report.
#
# Flags after `--` go to the test binaries, so they need the `-test.` prefix.
# Everything after `--` is passed on as it is.
# Exit status: 0 if every package passes, 1 otherwise (also for a wrong
# argument).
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

race=""
patterns=()
test_flags=()
while [ "$#" -gt 0 ]; do
  if [ "$1" = "--" ]; then
    shift
    test_flags=("$@")
    break
  fi
  if [ "$1" = "--race" ]; then
    race=1
    out_rel="bin/darwin-test-race"
    shift
    continue
  fi
  case "$1" in
    -race)
      echo "${self}: unknown option before --: -race (did you mean --race, with two hyphens? the race detector is chosen when the test binaries are built; the test binaries have no race flag to pass after --)" >&2
      echo "${self}: usage: scripts/test-darwin.sh [--race] [package...] [-- flags for the test binaries, e.g. -test.v]" >&2
      exit 1
      ;;
    -*)
      echo "${self}: unknown option before --: $1 (before --, only --race and packages are accepted; flags for the test binaries go after --, with the -test. prefix, e.g. -- -test.v)" >&2
      echo "${self}: usage: scripts/test-darwin.sh [--race] [package...] [-- flags for the test binaries, e.g. -test.v]" >&2
      exit 1
      ;;
  esac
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
# With --race, TEST_DARWIN_RACE=1 adds -race, and $out is bin/darwin-test-race.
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
  go test -c ${TEST_DARWIN_RACE:+-race} -o "$out/$dir.test" "./$dir"
done < "$out/packages.txt"'

if ! "${repo_root}/scripts/dev.sh" env GOOS=darwin GOARCH="${goarch}" ${race:+TEST_DARWIN_RACE=1} \
  sh -c "${build}" sh "${out_rel}" "${patterns[@]}"; then
  echo "${self}: listing the packages or compiling the test binaries failed (see the error above)" >&2
  exit 1
fi

out="${repo_root}/${out_rel}"
if [ ! -s "${out}/packages.txt" ]; then
  echo "${self}: no package with tests matches: ${patterns[*]}" >&2
  exit 1
fi

# Appended to the summary with --race, so that a race run is not taken for a
# plain one.
mode="darwin/${goarch}${race:+, race}"

failed=0
total=0
failed_dirs=""
while IFS= read -r dir; do
  total=$((total + 1))
  echo "==> ${dir}" >&2
  # The 10 minute default matches `go test`; a later -test.timeout overrides it.
  status=0
  (cd "${repo_root}/${dir}" && "${out}/${dir}.test" -test.timeout=10m ${test_flags[@]+"${test_flags[@]}"} </dev/null) || status=$?
  if [ "${status}" -ne 0 ]; then
    failed=$((failed + 1))
    if [ -n "${race}" ]; then
      if [ "${status}" -eq 66 ]; then
        note="exit status 66: the race detector found a race"
      else
        note="exit status ${status}"
      fi
      echo "${self}: FAIL ${dir} (${note})" >&2
      failed_dirs="${failed_dirs} ${dir}"
    fi
  fi
done < "${out}/packages.txt"

if [ "${failed}" -gt 0 ]; then
  if [ -n "${race}" ]; then
    echo "${self}: failed:${failed_dirs}" >&2
  fi
  echo "${self}: ${failed} of ${total} package(s) failed (${mode})" >&2
  exit 1
fi
echo "${self}: ${total} package(s) passed (${mode})" >&2
