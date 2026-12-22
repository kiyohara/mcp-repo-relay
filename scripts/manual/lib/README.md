# Common parts of the scripts that the orchestrator runs

For the orchestrator (an agent). Nothing here is run by hand, except the tests.

- `own.zsh`: the guards. Only what a script made, and can still show that it made, is stopped, killed or removed. The rules are at the top of the file.
- `hub.zsh`: a hub in a temporary folder, and the checks before it is killed with SIGKILL.
- `report.zsh`: the arguments, the result files, the recording stub of `op`, and the clean-up on a signal.
- `attended.zsh`: functions of the hand steps that no script calls; they are kept with their tests.
- `tools.pl`: small tools (binding a port, one HTTP request, times, JSON).

## Results

`bin/manual-results/<script>-<UTC time>/result.tsv` has the columns `item`, `scene`, `verdict` and `observed`; `summary.txt` has the counts and every row that did not pass.

| verdict | meaning |
|---|---|
| `pass` | every condition held |
| `fail` | `not_as_expected=` or `stage=` names what did not |
| `not-run` | something that it needs was missing (`stage=`) |
| `unresolved` | something was, or may be, left; see the README of the script |

| exit status | meaning |
|---|---|
| 0 | every scene passed |
| 1 | a scene failed or was not run |
| 2 | nothing was run: a prerequisite is missing |
| 3 | something is unresolved |
| 64 | wrong arguments |
| 130 | stopped by a signal, after the clean-up |

The results hold only short words and numbers. When something did not pass, `bin/m4-run.*/trace` keeps the output of the commands: it has paths, so do not publish it.

## Tests

`scripts/manual/lib/test/run.zsh` runs every scene against a fake `docker` and a fake `op`, and ends with a status other than 0 when a scene has a `[BAD]`. Each scene first checks that both names resolve to the fakes, and otherwise runs nothing.

The scenes must do no harm even when a function that they try is wrong (`test/safe.zsh`). `HOME`, `TMPDIR` and everything that a scene makes are in one new folder of the run; a link points only to a decoy in there. A scene removes and moves only with `del` and `move`, which refuse any other path, and sends a signal only with `endkid`, to a child that it noted.

The `sim-leftover` scenes need `bin/mcp-repo-relay` (`scripts/build-darwin.sh`).
