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
package e2e
