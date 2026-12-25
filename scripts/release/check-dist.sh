#!/usr/bin/env bash
# Check what GoReleaser wrote to dist/ (docs/dev/design/m5-release.md §1).
# release-check.yml runs this after `goreleaser release --snapshot`.
#
# Every check compares with a value that is written here or computed from the
# files, and prints it. A difference stops the script.

set -euo pipefail

cd "$(dirname "${BASH_SOURCE[0]}")/../.."

name="mcp-repo-relay"
version="$(jq -er .version dist/metadata.json)"
tag="$(jq -er .tag dist/metadata.json)"
toolchain="$(awk '$1 == "toolchain" { print $2 }' go.mod)"
work="$(mktemp -d)"
trap 'rm -rf "${work}"' EXIT

echo "== version ${version}, tag ${tag}, ${toolchain:?no toolchain line in go.mod}"

echo "== the four archives, on disk and in the list of checksums"
for target in darwin_amd64 darwin_arm64 linux_amd64 linux_arm64; do
  echo "${name}_${version}_${target}.tar.gz"
done >"${work}/expected"
cat "${work}/expected"
(cd dist && ls -- *.tar.gz) | LC_ALL=C sort | diff "${work}/expected" -
checksums="${name}_${version}_checksums.txt"
awk '{ print $2 }' "dist/${checksums}" | LC_ALL=C sort | diff "${work}/expected" -
(cd dist && sha256sum --check --strict "${checksums}")

for target in darwin_amd64 darwin_arm64 linux_amd64 linux_arm64; do
  echo "== ${target}: files, Go version and build settings"
  archive="dist/${name}_${version}_${target}.tar.gz"
  printf '%s\n' LICENSE THIRD_PARTY_LICENSES "${name}" >"${work}/expected"
  tar -tzf "${archive}" | LC_ALL=C sort | diff "${work}/expected" -
  mkdir "${work}/${target}"
  tar -xzf "${archive}" -C "${work}/${target}"

  printf '%s\n' "${toolchain}" -trimpath=true CGO_ENABLED=0 \
    "GOARCH=${target#*_}" "GOOS=${target%_*}" >"${work}/expected"
  go version -m "${work}/${target}/${name}" >"${work}/buildinfo"
  {
    awk 'NR == 1 { print $NF }' "${work}/buildinfo"
    awk '$1 == "build" { print $2 }' "${work}/buildinfo" |
      grep -E '^(-trimpath|CGO_ENABLED|GOARCH|GOOS)=' | LC_ALL=C sort
  } >"${work}/actual"
  cat "${work}/actual"
  diff "${work}/expected" "${work}/actual"
done

echo "== the version that the binary for this machine prints"
actual="$("${work}/linux_$(go env GOHOSTARCH)/${name}" version)"
echo "${actual}"
test "${actual}" = "${name} v${version}"

echo "== the cask"
cask="dist/homebrew/Casks/${name}.rb"
cat "${cask}"
ruby -c "${cask}"

# The SHA-256 of the archive itself, not the one in the list of checksums.
sum() {
  sha256sum "dist/${name}_${version}_$1.tar.gz" | awk '{ print $1 }'
}
# Not inside the text below: a failure there would not stop the script.
sum_arm64="$(sum darwin_arm64)"
sum_amd64="$(sum darwin_amd64)"
url="https://github.com/kiyohara/${name}/releases/download/${tag}/${name}_${version}"
cat >"${work}/expected" <<EOF
  version "${version}"
  on_macos do
    on_arm do
      sha256 "${sum_arm64}"
      url "${url}_darwin_arm64.tar.gz"
    end
    on_intel do
      sha256 "${sum_amd64}"
      url "${url}_darwin_amd64.tar.gz"
    end
  end
  binary "${name}"
EOF
# The same lines of the cask, with its #{version} filled in. Another url, sha256
# or binary line anywhere in the cask is a difference too.
awk -v version="${version}" '
  { gsub(/#\{version\}/, version) }
  /^  on_macos do$/ { block = 1 }
  block || /^ *(version|url|sha256|binary) / { print }
  /^  end$/ { block = 0 }
' "${cask}" >"${work}/actual"
diff "${work}/expected" "${work}/actual"
echo "the version, the URLs, the SHA-256 and the binary of the cask match the archives"
