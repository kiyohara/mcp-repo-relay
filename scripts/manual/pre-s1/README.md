# ps, doctor, logs, stop, kill -9 and the idle end

For the orchestrator (an agent). Items #53 to #55 of `docs/dev/manual-test/` (not #56, the sleep of the Mac).

**Needs**: macOS, `git`, Docker running, and the image `mcp-repo-relay-dev` for the build (never built or pulled here). The upstream is the fake one of `internal/hub`; no `op`, no upstream container, no MCP host.

**Run**: `scripts/manual/pre-s1/run.zsh` (about 3 minutes; #55 waits for the idle end). `--only 53` runs one item, `--list` shows them.

**Read**: the last lines, or `summary.txt`. The verdicts and exit statuses are in `scripts/manual/lib/README.md`.

**When something is left** (`unresolved`, exit 3): the row names the work folder, which is under `/tmp`. Its state home is `state`, and its repository is `repo`. In that repository, with `XDG_STATE_HOME` set to that state home, `bin/mcp-repo-relay ps` tells what runs and `stop` ends it. The file `obs/stop` ends the fake upstreams. Remove the folder only when every `obs/*.lock` is free.
