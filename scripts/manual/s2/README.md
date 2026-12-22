# What the design assumes of the real Docker

For the orchestrator (an agent). Items #17 to #28, #32, #33 and #38 of `docs/manual-test.md`.

**Needs**: macOS, Docker running, and these images, which are never pulled: `golang:1.26.11`; for #38 also the github-mcp-server image of the preset and `mcp-repo-relay-dev`. No `DOCKER_` variable may be set. No `op`, no real token. #38 runs the real image only in a container without a network, after a check that nothing gets out of it.

**Run**: `scripts/manual/s2/run.zsh`, or some items only with `--only 26 --only 27`. `--list` shows the items. #33 waits on purpose and takes the longest.

**Read**: the last lines, or `summary.txt`. The verdicts and exit statuses are in `scripts/manual/lib/README.md`. #33 is a measurement: `pass` means that both times were read, and `free_minus_end_ms` is the result (below 0: the port was free before the end was seen).

**When something is left** (`unresolved`, exit 3): the row names the folder under `bin/` and the open numbers. A `<number>.cid` file there holds the complete container id. Remove only by that id, on the same Docker, and the folder after that. Without a `.cid` file, remove nothing by name; report it.
