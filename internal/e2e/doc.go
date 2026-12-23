// Package e2e holds the end-to-end test of the GitHub preset
// (docs/design/m4-github-e2e.md §3).
//
// The files without a build tag, which every ordinary `go test`, `check`, CI
// run and `scripts/test-darwin.sh` compiles, hold only the rules that keep the
// E2E repository safe, and nothing that can reach it: the pinned target
// (owner, repo, branches, label), the run marker, the choice of what a sweep
// may close, the judgement of a recovery, the classes of a result and the
// verdict of a run, the records built from allowed fields only, the checks
// of the reference file, the TOML that the harness writes, the check of the
// resolved op and docker, and the length of the socket path. A tool call is a
// [Caller], an interface that the caller supplies; these files never start a
// process and never import os/exec (gate_test.go checks it on every run).
//
// The order of the calls and the start of the real relay, hub and upstream
// live in the files with the e2e build tag (§3.2), which only
// scripts/manual/e2e/run.sh builds and runs.
//
// # What it holds against, and what it does not
//
// The PAT of the E2E is fine-grained, for the E2E repository only, and can
// read its contents but not write them (README §10, D103): at worst, a
// mistake labels or closes an issue or a pull request of the E2E repository.
// Within that, the package holds:
//
//   - against any answer of the server (any text, any shape, an error with a
//     result, no answer): what it cannot read as the fixed form is not
//     taken as a success, a refusal or "not there";
//   - against a crash at any point: every line of the record that a later
//     run needs is durable before the act it announces;
//   - against the mistakes of its caller: entries in a wrong order, an
//     entry called twice (a second NewSession on one journal, a second
//     creation of a kind, a second Finish), an old value (a Verified of
//     another session or of a recovered item).
//
// It does not hold against a caller that works against it. The caller (the
// files with the e2e tag) keeps this contract:
//
//   - one caller sends the writes: no entry is called from the Caller, from
//     the clock given to NewSession or CreateJournal, or from another
//     goroutine while a write of the run is out; Finish is called after
//     every call of the run has returned;
//   - a Session, a Journal and a Verified are used only as the pointers that
//     the package returned: never copied, overwritten or made as zero values
//     (a zero Session panics; a zero Journal is refused by NewSession);
//   - the clock and the random source are time.Now and crypto/rand.Reader
//     (with another clock and random source, a caller can make a marker of
//     an earlier run again; the sweep then stops on two runs of one marker,
//     but a marker that it does not see is not caught);
//   - the records root is the one of the worktree (another root is another
//     set of records: the sweep cannot see the runs that it does not hold);
//   - the Versions given to Finish are what the caller read itself: the
//     relay and image digest of its build, the docker server and op
//     versions from their version commands (the record only checks their
//     form);
//   - the settling of a creation as "nothing was made"
//     (SettleCreationNone) is called only when the user confirmed it.
package e2e
