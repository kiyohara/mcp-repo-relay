# The container that is left after kill -9 of the hub

For the orchestrator (an agent). Item #57 and the first part of #58 of `docs/manual-test.md`, on the real Docker.

**Needs**: macOS, `git`, Docker running, the github-mcp-server image of the preset (never pulled), and the `dev` container for the build. No `DOCKER_` variable may be set. The definition has no `[secrets]` and no `Authorization`, and no message is sent to the server, so there is no token, no `op` and no tool call. The container does have a network.

**Run**: `scripts/manual/leftover/run.zsh`. `--only 58` runs one item, `--list` shows them.

**Read**: the last lines, or `summary.txt`. The verdicts and exit statuses are in `scripts/manual/lib/README.md`. `seconds` of the `stop` scenes is the time that #58 asks for.

**When something is left** (`unresolved`, exit 3): the row names the work folder, which is under `/tmp`. Its file `ids` has one line per start: the Docker daemon, the key, the number of the start and the complete container id. Remove a container only by that id, on the same daemon. A start in `keys` without a line in `ids` is unresolved: remove nothing by name; report it.
