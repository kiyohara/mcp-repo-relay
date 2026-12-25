#!/usr/bin/env bash
# Cross-build mcp-host-probe for this Mac in the development container
# (docs/dev/host-protocol-probe/).
#
#   tools/mcp-host-probe/build-darwin.sh   # writes bin/mcp-host-probe
#   bin/mcp-host-probe help                # run it on the Mac
#
# It follows scripts/build-darwin.sh: GOARCH defaults to the architecture of
# this machine (arm64 or amd64), and Go is not needed on the host. The probe is
# a development tool and is built separately from bin/mcp-repo-relay.

set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"

host_goarch() {
  case "$(uname -m)" in
    arm64|aarch64) echo arm64 ;;
    x86_64) echo amd64 ;;
    *) echo "build-darwin: unsupported architecture: $(uname -m)" >&2; return 1 ;;
  esac
}

goarch="${GOARCH:-$(host_goarch)}"

"${repo_root}/scripts/dev.sh" env GOOS=darwin GOARCH="${goarch}" \
  go build -o bin/mcp-host-probe ./tools/mcp-host-probe
echo "build-darwin: wrote bin/mcp-host-probe (darwin/${goarch})" >&2
