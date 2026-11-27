#!/usr/bin/env bash
# Check the prerequisites of the local development environment (README §14.2).
#
#   scripts/dev-doctor.sh          # development in the container
#   scripts/dev-doctor.sh --e2e    # also require what the host-side E2E needs
#
# What it checks:
#   - docker and docker compose on the host, and that the daemon answers
#   - tools/dev/Dockerfile pins the Go version of go.mod and the golangci-lint
#     version of .github/workflows/ci.yml
#   - if the dev image is built: the versions inside it match as well (a stale
#     image is possible because every worktree shares one image)
#   - the digest-pinned github-mcp-server image, `op` and `gh`
#     (warnings; failures with --e2e)
#
# Go and golangci-lint are not expected on the host. This script never
# installs or pulls anything and never reads a secret.
#
# The real `op` is never executed without --e2e: the default run only looks
# for it in PATH. With --e2e the script runs `op --version` (no sign-in, no
# approval dialog). Because that executes the real 1Password CLI, agents must
# get the user's confirmation before running with --e2e (CLAUDE.md, README
# §10 D18).
#
# Exit status: 0 if there is no failure (warnings are allowed), 1 otherwise.
# Compatible with the bash 3.2 that ships with macOS.

set -uo pipefail

# github-mcp-server v2.3.0 (multi-arch index). README §10 D13.
GITHUB_MCP_SERVER_IMAGE="ghcr.io/github/github-mcp-server@sha256:f8ee4dedc7d5c8cb32854ab91cc92a31c55a8a5510708cf8742e9f9427588ca6"
DEV_IMAGE="mcp-repo-relay-dev"

usage() {
  cat <<'EOF'
usage: dev-doctor.sh [--e2e]

Checks the prerequisites of the local development environment.

options:
  --e2e       treat what the host-side E2E needs (op, the pinned
              github-mcp-server image) as required instead of optional,
              and report the op version. This executes the real `op`
              (`op --version`); agents need the user's confirmation first
  -h, --help  show this help
EOF
}

e2e=0
while [ "$#" -gt 0 ]; do
  case "$1" in
    --e2e) e2e=1; shift ;;
    -h|--help) usage; exit 0 ;;
    *) echo "dev-doctor: unknown argument: $1" >&2; usage >&2; exit 2 ;;
  esac
done

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
go_mod="${repo_root}/go.mod"
dockerfile="${repo_root}/tools/dev/Dockerfile"
ci_workflow="${repo_root}/.github/workflows/ci.yml"

failures=0
warnings=0

ok()   { printf '[ ok ] %s\n' "$*"; }
info() { printf '[info] %s\n' "$*"; }
warn() { printf '[warn] %s\n' "$*"; warnings=$((warnings + 1)); }
fail() { printf '[FAIL] %s\n' "$*"; failures=$((failures + 1)); }

# Required only for the E2E on the host: a warning by default.
e2e_missing() {
  if [ "${e2e}" -eq 1 ]; then fail "$@"; else warn "$@"; fi
}

first_line() { head -n 1; }

# --- Docker ------------------------------------------------------------------

docker_ready=0
if ! command -v docker >/dev/null 2>&1; then
  fail "docker CLI not found in PATH (Docker Desktop is required)"
elif ! server_version="$(docker version --format '{{.Server.Version}}' 2>/dev/null)"; then
  fail "docker daemon does not answer (is Docker Desktop running?)"
else
  docker_ready=1
  ok "docker ${server_version} ($(docker version --format '{{.Server.Os}}/{{.Server.Arch}}' 2>/dev/null))"
fi

if [ "${docker_ready}" -eq 1 ]; then
  if compose_version="$(docker compose version --short 2>/dev/null)"; then
    ok "docker compose ${compose_version}"
  else
    fail "docker compose is not available"
  fi
fi

# --- Version pins ------------------------------------------------------------

want_go=""
want_lint=""

if [ ! -f "${go_mod}" ] || [ ! -f "${dockerfile}" ] || [ ! -f "${ci_workflow}" ]; then
  fail "cannot compare versions: go.mod, tools/dev/Dockerfile or .github/workflows/ci.yml is missing"
else
  want_go="$(awk '$1 == "toolchain" { sub(/^go/, "", $2); print $2; exit }' "${go_mod}")"
  dockerfile_go="$(sed -n 's/^FROM golang:\([0-9][0-9.]*\).*/\1/p' "${dockerfile}" | first_line)"
  if [ -z "${want_go}" ]; then
    fail "go.mod has no toolchain line"
  elif [ "${want_go}" = "${dockerfile_go}" ]; then
    ok "Go ${want_go}: go.mod and tools/dev/Dockerfile agree"
  else
    fail "Go version differs: go.mod toolchain is ${want_go}, tools/dev/Dockerfile uses golang:${dockerfile_go:-<not found>}"
  fi

  want_lint="$(awk '/golangci\/golangci-lint-action/ { found = 1 } found && $1 == "version:" { sub(/^v/, "", $2); print $2; exit }' "${ci_workflow}")"
  dockerfile_lint="$(sed -n 's/^FROM golangci\/golangci-lint:v\([0-9][0-9.]*\).*/\1/p' "${dockerfile}" | first_line)"
  if [ -z "${want_lint}" ]; then
    fail "cannot find the golangci-lint version in .github/workflows/ci.yml"
  elif [ "${want_lint}" = "${dockerfile_lint}" ]; then
    ok "golangci-lint ${want_lint}: .github/workflows/ci.yml and tools/dev/Dockerfile agree"
  else
    fail "golangci-lint version differs: ci.yml uses ${want_lint}, tools/dev/Dockerfile uses ${dockerfile_lint:-<not found>}"
  fi
fi

# --- Dev image (shared by all worktrees, so it can be stale) -----------------

if [ "${docker_ready}" -eq 1 ]; then
  if ! docker image inspect "${DEV_IMAGE}" >/dev/null 2>&1; then
    info "dev image ${DEV_IMAGE} is not built yet (scripts/dev.sh builds it on first use)"
  else
    image_go="$(docker run --rm -e GOTOOLCHAIN=local "${DEV_IMAGE}" go version 2>/dev/null | awk '{ sub(/^go/, "", $3); print $3 }')"
    if [ -n "${want_go}" ] && [ "${image_go}" = "${want_go}" ]; then
      ok "dev image has Go ${image_go}"
    else
      fail "dev image has Go ${image_go:-<unknown>}, want ${want_go:-<unknown>} (run: docker compose build dev)"
    fi
    image_lint="$(docker run --rm "${DEV_IMAGE}" golangci-lint version --short 2>/dev/null | first_line)"
    image_lint="${image_lint#v}"
    if [ -n "${want_lint}" ] && [ "${image_lint}" = "${want_lint}" ]; then
      ok "dev image has golangci-lint ${image_lint}"
    else
      fail "dev image has golangci-lint ${image_lint:-<unknown>}, want ${want_lint:-<unknown>} (run: docker compose build dev)"
    fi
  fi
fi

# --- Host-side E2E prerequisites ---------------------------------------------

if [ "${docker_ready}" -eq 1 ]; then
  if docker image inspect "${GITHUB_MCP_SERVER_IMAGE}" >/dev/null 2>&1; then
    ok "github-mcp-server v2.3.0 image is present (digest-pinned)"
  else
    e2e_missing "github-mcp-server v2.3.0 image is not present (pull it with: docker pull ${GITHUB_MCP_SERVER_IMAGE})"
  fi
fi

if op_path="$(command -v op 2>/dev/null)"; then
  if [ "${e2e}" -eq 1 ]; then
    # The only place that executes `op`. It does not sign in or read anything.
    if op_version="$(op --version 2>/dev/null | first_line)" && [ -n "${op_version}" ]; then
      ok "op ${op_version}"
    else
      fail "op is in PATH (${op_path}) but \`op --version\` failed"
    fi
  else
    ok "op found in PATH (not executed; --e2e also checks its version)"
  fi
else
  e2e_missing "op (1Password CLI) not found in PATH (needed for manual checks and the E2E, not for the container)"
fi

if command -v gh >/dev/null 2>&1; then
  ok "$(gh --version 2>/dev/null | first_line)"
else
  warn "gh not found in PATH (needed to work with pull requests and CI)"
fi

# --- Summary -----------------------------------------------------------------

if [ "${failures}" -gt 0 ]; then
  printf '%d check(s) failed, %d warning(s)\n' "${failures}" "${warnings}"
  exit 1
fi
printf 'development environment is ready (%d warning(s))\n' "${warnings}"
