# What the design assumes of the real Docker

For the orchestrator (an agent). Items #17 to #28, #32, #33 and #38 of `docs/dev/manual-test/`.

**Needs**: macOS, Docker running, and these images, which are never pulled: `golang:1.26.11`; for #38 also the github-mcp-server image of the preset and `mcp-repo-relay-dev`. No `op`, no real token. #38 runs the real image only in a container without a network, after a check that nothing gets out of it; when any part of that check cannot be read, the row is `not-run` and the image is not started.

**Run**: `scripts/manual/s2/run.zsh`, or some items only with `--only 26 --only 27`. `--list` shows the items. #33 waits on purpose and takes the longest.

**Read**: the last lines, or `summary.txt`. The verdicts and exit statuses are in `scripts/manual/lib/README.md`. #33 is a measurement: `pass` means that both times were read, and `free_minus_end_ms` is the result (below 0: the port was free before the end was seen). In #32, `owner=not-seen` only says that `lsof` did not show who listens; it is no verdict.

**By name**: everything is stopped and removed by its complete id, but for one call in #17. It asks what `docker rm -f` answers for a name that is not there, so it needs a name: a random one of this run, and only after a query that succeeded shows no such container.

**When something is left** (`unresolved`, exit 3): the row names the folder under `bin/` and the open numbers. A `<number>.cid` file there holds the complete container id. Remove only by that id, on the same Docker, and the folder after that. Without a `.cid` file, remove nothing by name; report it.
