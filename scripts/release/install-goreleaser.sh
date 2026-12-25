#!/usr/bin/env bash
# Install the pinned GoReleaser in GitHub Actions (docs/dev/design/m5-release.md §1).
#
# The archive must match the SHA-256 below before anything in it runs.
# goreleaser-action does not guarantee that: when it cannot download the list
# of checksums, it only warns.
#
# release.yml and release-check.yml both use this script, so a pull request
# tries a new version first. To upgrade, change the version and the SHA-256
# (from checksums.txt of the GoReleaser release) together.

set -euo pipefail

version="v2.20.7"
sha256="64e922d54505a8ac65e01b8d494833092c28310c49f4601a41a9d5bc7cda8553"
archive="goreleaser_Linux_x86_64.tar.gz"

dir="${RUNNER_TEMP:?runs only in GitHub Actions}/goreleaser"
mkdir "${dir}"
cd "${dir}"

curl --fail --silent --show-error --location --retry 3 --output "${archive}" \
  "https://github.com/goreleaser/goreleaser/releases/download/${version}/${archive}"
echo "${sha256}  ${archive}" | sha256sum --check --strict
tar -xzf "${archive}" goreleaser
./goreleaser --version

echo "${dir}" >>"${GITHUB_PATH:?runs only in GitHub Actions}"
