#!/usr/bin/env bash
# Cross-build the macOS binary in the development container (README §14.2).
#
#   scripts/build-darwin.sh        # writes bin/mcp-repo-relay
#   bin/mcp-repo-relay version     # run it on the Mac
#
# GOARCH defaults to the architecture of this machine (arm64 or amd64).
# Go is not needed on the host.

set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"

host_goarch() {
  case "$(uname -m)" in
    arm64|aarch64) echo arm64 ;;
    x86_64) echo amd64 ;;
    *) echo "build-darwin: unsupported architecture: $(uname -m)" >&2; return 1 ;;
  esac
}

goarch="${GOARCH:-$(host_goarch)}"

"${repo_root}/scripts/dev.sh" env GOOS=darwin GOARCH="${goarch}" \
  go build -o bin/mcp-repo-relay ./cmd/mcp-repo-relay
echo "build-darwin: wrote bin/mcp-repo-relay (darwin/${goarch})" >&2
