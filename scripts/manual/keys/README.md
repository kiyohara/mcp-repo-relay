# The key of a server with the real git

For the orchestrator (an agent). Items #47 and #48 of `docs/dev/manual-test/`.

- #47: a relay without `--root` in the root of a repository, a subfolder, a worktree, a submodule, and a link to the root. The key must be the one that the rule of the README gives for the root that `git` tells; the script computes it by itself.
- #48: the same folder in two spellings that differ only in upper and lower case. Which key each gives is told (`key_of`), and is not a condition. Each relay must get an answer.

**Needs**: macOS, `git`, and two binaries that are built before (the script builds nothing, and cannot tell an old binary from a new one): `scripts/build-darwin.sh`, and `scripts/test-darwin.sh ./internal/hub -- -test.run '^$'`. The upstream is the fake one of `internal/hub`; no `op`, no `sudo`, no Docker, no MCP host.

**Run**: `scripts/manual/keys/run.zsh` (a few seconds). `--only 47` runs one item, `--list` shows them.

**Read**: the last lines, or `summary.txt`. The verdicts and exit statuses are in `scripts/manual/lib/README.md`. In #48, `error=hub-computes-another-key` says that the hub refused to start because the root that it computes from its working directory is spelled in another way than the one of the relay.

**What it makes and removes**: small repositories in a work folder of its own, `/tmp/mrr-m3.XXXXXX`, one for each item. The git that makes them does not read the settings of the user. The folder is removed only after the hubs were stopped and the upstreams have ended.

**When something is left** (`unresolved`, exit 3): the row names the work folder. Its state home is `state`. With `XDG_STATE_HOME` set to it, `bin/mcp-repo-relay ps` tells what runs and `stop` ends it. The file `obs/stop` ends the fake upstreams. Remove the folder only when every `obs/*.lock` is free.

**Test**: `scripts/manual/keys/test/run.zsh` runs the branches; `op`, `docker` and `sudo` are fakes there, and must not be called.
