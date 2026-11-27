#!/usr/bin/env bash
# Per-session preparation for Claude Code cloud sessions (README §14.2).
#
# Idempotent: safe to run any number of times. Run it at the start of every
# session, because SessionStart hooks do not fire in multi-repository sessions.
#
#   - starts dockerd if it is not running and waits for `docker info`
#   - checks the github-mcp-server binary (exec transport)
#   - checks the github-mcp-server Docker image (docker transport)
#   - checks that MCP_RELAY_E2E_GITHUB_TOKEN is set (the value is never printed)
#
# Exit status: 0 if everything is ready, 1 if anything is missing.
# All output goes to stderr.

set -uo pipefail

GITHUB_MCP_SERVER_IMAGE="${GITHUB_MCP_SERVER_IMAGE:-ghcr.io/github/github-mcp-server:latest}"
DOCKERD_LOG="${DOCKERD_LOG:-/tmp/dockerd-session.log}"
DOCKER_WAIT_SECONDS="${DOCKER_WAIT_SECONDS:-30}"

failures=0

ok()   { printf '[ ok ] %s\n' "$*" >&2; }
info() { printf '[info] %s\n' "$*" >&2; }
fail() { printf '[FAIL] %s\n' "$*" >&2; failures=$((failures + 1)); }

docker_ready() { docker info >/dev/null 2>&1; }

ensure_dockerd() {
  if ! command -v docker >/dev/null 2>&1; then
    fail "docker CLI not found in PATH"
    return 1
  fi
  if docker_ready; then
    ok "dockerd is already running"
    return 0
  fi
  if ! command -v dockerd >/dev/null 2>&1; then
    fail "dockerd not found in PATH"
    return 1
  fi
  if pgrep -x dockerd >/dev/null 2>&1; then
    info "dockerd process exists but is not ready yet; waiting"
  else
    info "starting dockerd (log: ${DOCKERD_LOG})"
    nohup dockerd >"${DOCKERD_LOG}" 2>&1 </dev/null &
    disown || true
  fi
  local i
  for ((i = 0; i < DOCKER_WAIT_SECONDS; i++)); do
    if docker_ready; then
      ok "dockerd is ready"
      return 0
    fi
    sleep 1
  done
  fail "dockerd did not become ready within ${DOCKER_WAIT_SECONDS}s (see ${DOCKERD_LOG})"
  return 1
}

check_binary() {
  local path
  if ! path="$(command -v github-mcp-server)"; then
    fail "github-mcp-server binary not found in PATH (the environment setup script should install it; README §14.2)"
    return
  fi
  local detail=""
  if command -v go >/dev/null 2>&1; then
    # The binary's own --version is not stamped by `go install`; read the module version instead.
    detail="$(go version -m "${path}" 2>/dev/null | awk '$1 == "mod" { print $3; exit }')"
  fi
  ok "github-mcp-server binary: ${path}${detail:+ (${detail})}"
}

check_image() {
  if ! docker_ready; then
    fail "cannot check Docker image ${GITHUB_MCP_SERVER_IMAGE}: dockerd is not available"
    return
  fi
  local id
  if ! id="$(docker image inspect --format '{{.Id}}' "${GITHUB_MCP_SERVER_IMAGE}" 2>/dev/null)"; then
    fail "Docker image ${GITHUB_MCP_SERVER_IMAGE} is not present (try: docker pull ${GITHUB_MCP_SERVER_IMAGE})"
    return
  fi
  ok "Docker image ${GITHUB_MCP_SERVER_IMAGE}: ${id}"
}

check_token() {
  # Presence only. Never print the value.
  if [ -n "${MCP_RELAY_E2E_GITHUB_TOKEN:-}" ]; then
    ok "MCP_RELAY_E2E_GITHUB_TOKEN is set"
  else
    fail "MCP_RELAY_E2E_GITHUB_TOKEN is not set (e2e tests will be skipped; README §14.4)"
  fi
}

ensure_dockerd
check_binary
check_image
check_token

if [ "${failures}" -gt 0 ]; then
  printf '%d check(s) failed\n' "${failures}" >&2
  exit 1
fi
printf 'cloud session is ready\n' >&2
