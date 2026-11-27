#!/usr/bin/env bash
# Run a command in the development container (README §14.2).
#
#   scripts/dev.sh go test ./...
#   scripts/dev.sh golangci-lint run
#   scripts/dev.sh check        # build, vet, test and lint: run this before every push
#   scripts/dev.sh              # interactive shell (needs a terminal)
#
# Go and golangci-lint exist only in the container. The repository (or the git
# worktree this script lives in) is mounted at /work. The image is built on
# first use; after changing tools/dev/Dockerfile run `docker compose build dev`.

set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "${repo_root}"

# The same steps as .github/workflows/ci.yml.
check='set -eux
go build ./...
go vet ./...
go test ./...
golangci-lint run'

run=(docker compose --progress quiet run --rm dev)

if [ "$#" -eq 0 ]; then
  exec "${run[@]}" bash
fi
if [ "$#" -eq 1 ] && [ "$1" = "check" ]; then
  exec "${run[@]}" sh -c "${check}"
fi
exec "${run[@]}" "$@"
