#!/usr/bin/env bash
# Check that THIRD_PARTY_LICENSES names every module that is linked into the
# released binaries, with its version (docs/dev/design/m5-release.md §1).
#
# Any change of the code can start to import another module of go.mod, so
# ci.yml and `scripts/dev.sh check` run this for every change. release-check.yml
# runs it in pull requests that change the release configuration, and
# release.yml runs it again before publishing.

set -euo pipefail

cd "$(dirname "${BASH_SOURCE[0]}")/../.."

status=0
for os in darwin linux; do
  for arch in amd64 arm64; do
    modules="$(GOOS="${os}" GOARCH="${arch}" go list -deps \
      -f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}}{{end}}{{end}}' \
      ./cmd/mcp-repo-relay | sort -u)"
    # The TOML parser is always there. An empty list means that this check is
    # broken, not that there is nothing to check.
    if [ -z "${modules}" ]; then
      echo "::error::found no module for ${os}/${arch}"
      status=1
      continue
    fi
    while read -r module; do
      if grep -qxF "${module}" THIRD_PARTY_LICENSES; then
        echo "${os}/${arch}: ${module}: listed"
      else
        echo "::error::THIRD_PARTY_LICENSES has no line for ${os}/${arch}: ${module}"
        status=1
      fi
    done <<<"${modules}"
  done
done
exit "${status}"
