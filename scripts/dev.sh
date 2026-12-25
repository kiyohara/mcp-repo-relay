#!/usr/bin/env bash
# Run a command in the development container (README §14.2).
#
#   scripts/dev.sh go test ./...
#   scripts/dev.sh golangci-lint run
#   scripts/dev.sh check        # build, vet, licenses, documents, test, race and lint (plus darwin vet and lint): run this before every push
#   scripts/dev.sh              # interactive shell (needs a terminal)
#
# Go and golangci-lint exist only in the container. The repository (or the git
# worktree this script lives in) is mounted at /work. The image is built on
# first use; after changing tools/dev/Dockerfile run `docker compose build dev`.
#
# The exit status is that of the command in the container.

set -euo pipefail

# Must match `image:` of the dev service in compose.yaml.
DEV_IMAGE="mcp-repo-relay-dev"

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "${repo_root}"

# The same steps as .github/workflows/ci.yml. The race detector needs cgo, so
# CGO_ENABLED=1 is set for that one command only; everything else keeps the
# CGO_ENABLED=0 of compose.yaml. The darwin code is vetted (arm64 and amd64)
# and linted (arm64) without being run, as CI does; the darwin tests run on the
# Mac with scripts/test-darwin.sh.
check='set -eux
go build ./...
go vet ./...
GOOS=darwin GOARCH=arm64 go vet ./...
GOOS=darwin GOARCH=amd64 go vet ./...
scripts/release/check-licenses.sh
go run ./tools/docscheck
go test ./...
CGO_ENABLED=1 go test -race ./...
golangci-lint run
GOOS=darwin GOARCH=arm64 golangci-lint run'

if [ "$#" -eq 0 ] && { [ ! -t 0 ] || [ ! -t 1 ]; }; then
  echo "dev: an interactive shell needs a terminal; pass a command, for example: scripts/dev.sh check" >&2
  exit 2
fi

# Build the image up front when it is missing, so that the progress is visible
# (the run below is quiet). Build output goes to stderr to keep stdout clean.
if ! docker image inspect "${DEV_IMAGE}" >/dev/null 2>&1; then
  echo "dev: building the development image (first use)" >&2
  docker compose build dev >&2
fi

run=(docker compose --progress quiet run --rm dev)

if [ "$#" -eq 0 ]; then
  exec "${run[@]}" bash
fi
if [ "$#" -eq 1 ] && [ "$1" = "check" ]; then
  exec "${run[@]}" sh -c "${check}"
fi
exec "${run[@]}" "$@"
