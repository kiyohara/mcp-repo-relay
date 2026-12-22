# Common parts of the scripts that the orchestrator runs

For the orchestrator (an agent). Nothing here is run by hand, except the tests.

- `narrow.zsh`: the start of every script. It starts itself again with an environment of its own (below).
- `own.zsh`: the guards. Only what a script made, and can still show that it made, is stopped, killed or removed. The rules are at the top of the file.
- `hub.zsh`: a hub in a temporary folder, and the checks before it is killed with SIGKILL.
- `report.zsh`: the arguments, the result files, the recording stub of `op`, and the clean-up on a signal.
- `attended.zsh`: functions of the hand steps that no script calls; they are kept with their tests.
- `tools.pl`: small tools (binding a port, one HTTP request, times, JSON).

## Environment and Docker

A script takes over only `HOME`, `TMPDIR`, `USER`, and from `PATH` the folder of `docker`. Everything else is dropped, also `DOCKER_`, `GIT_` and `XDG_` variables. Dropped `DOCKER_` variables are told on stderr, because the daemon can then be another one than in the shell of the caller.

`docker` is resolved to an absolute path, and the name of the current context is noted, both once at the start. Every docker call of the scripts names that context. The hub and `scripts/dev.sh` call `docker` by its name; before each start of them the script checks that the current context is still the noted one. Before anything is stopped or removed, the ID of the daemon must be the one noted as well.

The images that the chosen items need are looked for at the start. When one is missing, nothing is started (exit status 2). No script pulls.

## Results

`bin/manual-results/<script>-<UTC time>/result.tsv` has the columns `item`, `scene`, `verdict` and `observed`; `summary.txt` has the counts and every row that did not pass.

| verdict | meaning |
|---|---|
| `pass` | every condition held |
| `fail` | something was observed that is not as expected; `not_as_expected=` or `stage=` names it |
| `not-run` | it could not be observed, or something that it needs was missing (`stage=`): this says nothing about Docker or the relay |
| `unresolved` | something was, or may be, left; see the README of the script |

| exit status | meaning |
|---|---|
| 0 | every scene passed |
| 1 | a scene failed or was not run |
| 2 | nothing was run: a prerequisite is missing |
| 3 | something is unresolved |
| 4 | the results could not be written whole: do not use them |
| 64 | wrong arguments |
| 130 | stopped by a signal, after the clean-up |

The results hold only short words and numbers. When something did not pass, `bin/m4-run.*/trace` keeps the output of the commands: it has paths, so do not publish it.

## Two things that are so on purpose

- The scripts use the standard build tools of the repository, so a run makes `bin/darwin-test` and `bin/mcp-repo-relay` anew. Both are build output, which these tools replace on every use. Do not run a script while something else uses them.
- The hub stops and removes its own container by name, not by id. That is the design of the product, and just what #57 checks, so no wrapper is put before `docker`. The name has the key of the repository, which is a new temporary folder in each run; and the hub is started only when a query that succeeded shows no container with that key. What the scripts themselves remove, they remove by id; the one exception is #17 of `s2`.

## Tests

`scripts/manual/lib/test/run.zsh` runs every scene against a fake `docker` and a fake `op`, and ends with a status other than 0 when a scene has a `[BAD]`. Each scene first checks that both names resolve to the fakes, and otherwise runs nothing.

The scenes must do no harm even when a function that they try is wrong (`test/safe.zsh`). `HOME`, `TMPDIR` and everything that a scene makes are in one new folder of the run; a link points only to a decoy in there. A scene removes and moves only with `del` and `move`, which refuse any other path, and sends a signal only with `endkid`, to a child that it noted. The fakes write only in the folder of the scene, and the simulator of Docker runs only `sleep`, `true` and three fixed `sh -c` texts.

The `sim-leftover` scenes need `bin/mcp-repo-relay` (`scripts/build-darwin.sh`).
