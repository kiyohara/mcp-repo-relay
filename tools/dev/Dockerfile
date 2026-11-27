# Development image for mcp-repo-relay (README §14.2).
#
# Go and golangci-lint are not installed on the host; everything runs in this
# image through the `dev` service in compose.yaml.
#
# Keep the two versions below in sync with the rest of the repository.
# scripts/dev-doctor.sh fails when they drift:
#   - Go:            go.mod (`toolchain` line)
#   - golangci-lint: .github/workflows/ci.yml (golangci-lint-action `version`)

# The official image ships the binary at /usr/bin/golangci-lint and publishes
# linux/amd64 and linux/arm64 (checked 2026-11-27).
FROM golangci/golangci-lint:v2.15.0 AS golangci-lint

FROM golang:1.26.11

COPY --from=golangci-lint /usr/bin/golangci-lint /usr/local/bin/golangci-lint

WORKDIR /work
