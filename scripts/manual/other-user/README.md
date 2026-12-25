# Another user of this Mac at the port of the upstream

For the user, because it needs `sudo`. Items #42 to #44 of `docs/dev/manual-test/`, and #37 as their sum: whether another user can bind the port of an exec upstream, and whether the hub then sends that user anything.

**Needs**: macOS, a user who may use `sudo`, and two binaries that the orchestrator builds before (the script builds nothing): `scripts/build-darwin.sh`, and `scripts/test-darwin.sh ./internal/hub -- -test.run '^$'`. The script cannot tell an old binary from a new one. No `op`, no Docker, no MCP host.

**Run**: `scripts/manual/other-user/run.zsh`, in a terminal of your own (a few seconds after the password; about 3 minutes at most). It shows what it does with `sudo`, and goes on only after `y`. Then `sudo` asks for the password of the Mac, once. Tell the orchestrator the last line, and nothing else:

- `other-user: DONE. Tell the orchestrator this line only`
- `other-user: STOPPED (exit status N). Change nothing, start nothing, and tell the orchestrator this line only`

**The other user** is the system user `nobody`: one perl that runs `opponent.pl`, which it gets on its standard input (nothing is put in a shared folder). No account is made. `sudo` is called in two places of `items.zsh`, always as `/usr/bin/sudo` and with `-u nobody`:

| what | when |
|---|---|
| `/usr/bin/sudo -u nobody /usr/bin/perl - mrr-other-user` | once, after `y` |
| `/usr/bin/sudo -n -u nobody /bin/kill -TERM <pid>` | only when that perl does not end when it is told to, and only for its noted pid (user, start time and parents are looked at first) |

That perl ends when it is told to, when the script is gone, and after 5 minutes in any case.

**Verdicts**: without `y`, or without the password, the items are `not-run`; that is no failure, but the exit status is 1. The rest is in `scripts/manual/lib/README.md`.

**What it removes**: the work folder that it made, `/tmp/mrr-ou.XXXXXX`, and only after the hub and its upstream have ended.

**When something is left** (`unresolved`, exit 3): the row names the work folder, or the pid of the other user. Kill nothing by name. The other user ends by itself after 5 minutes, and the upstream after 10; the hub then ends too.

**Test**: `scripts/manual/other-user/test/run.zsh` runs every branch with a fake `sudo`, which runs the program as the same user. The real `sudo` is never called there.
