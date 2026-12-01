// Package raceexit handles the race detector in child processes of the
// tests: it keeps them from sleeping at exit (README §10 D42), and
// [RequireNoReport] makes a race found in a child fail the test.
//
// A race in a child does not fail the test by itself. The child prints a
// report on its stderr and, if it would have exited with 0, exits with 66;
// but the stop of an upstream does not look at its exit code, and its
// stderr only reaches a log or a buffer of the harness. So every harness
// that collects the output of a child calls [RequireNoReport] on it at the
// end of the test.
//
// A binary built with -race sleeps for a second when it exits with status 0
// (atexit_sleep_ms of GORACE, 1000 by default), to give other goroutines a
// last chance to run into a race. The tests here start the test binary
// itself again as a child (the fake upstream, the fake docker, the roles of
// a package's own), and every child that ends with 0 adds that second.
// The children get a short, explicit environment, so a GORACE of the test
// process does not reach them: the tests add [Entry] where they build that
// environment. It only turns off the sleep; races in the child are still
// detected and reported on its stderr, and a child that found one still
// exits with status 66 instead of 0.
//
// Which children get it:
//
//   - Test doubles do: the fake upstream, the fake docker, and the roles of
//     a package's own that stand in for an upstream. The shim of the fake
//     docker sets it on its own
//     (internal/testutil/fakedocker/testdata/bin/docker). The op mock is a
//     shell script and needs nothing. The probe of tools/mcp-host-probe, a
//     development tool and not product code, gets it as well.
//   - Roles that run product code do not: the hub role of internal/cli
//     (cli.Run and hub.Run), and the relay in M2. The sleep is the last
//     window in which a race that starts late in that code, after the work
//     is done, can still be found, and some of that code (signal handling,
//     log.SetOutput of the hub subcommand) runs nowhere else. The window
//     exists only when the child exits with status 0: a child that ends
//     with another status or by a signal does not sleep, so a race that
//     would start after that point is not found, sleep kept or not. With
//     the sleep turned off, such a race in the hub role went unnoticed;
//     with it, the child exited with 66 and the tests failed. It costs
//     about a second per such child.
//   - Tests that compare the environment of a child exactly do not add it,
//     so that what they check stays the same.
package raceexit

import (
	"strings"
	"testing"
)

// Report starts every report of the race detector. The runtime prints it
// on stderr, on a line of its own, for each race it finds.
const Report = "WARNING: DATA RACE"

// reportEnd is the line of '=' that ends a report.
const reportEnd = "=================="

// maxReport bounds what RequireNoReport prints.
const maxReport = 8000

// RequireNoReport fails the test when output, the output of one or more
// children collected by a harness (as it is, or as lines of a log), has a
// race report. what names the output in the message. Only the reports are
// printed, not the rest of the output.
func RequireNoReport(t testing.TB, what, output string) {
	t.Helper()
	if !strings.Contains(output, Report) {
		return
	}
	var reports strings.Builder
	in := false
	for line := range strings.Lines(output) {
		if strings.Contains(line, Report) {
			in = true
		}
		if in {
			reports.WriteString(line)
			if !strings.Contains(line, Report) && strings.Contains(line, reportEnd) {
				in = false
			}
		}
	}
	text := reports.String()
	if len(text) > maxReport {
		text = text[:maxReport] + "\n... (truncated)"
	}
	t.Errorf("the race detector reported %d race(s) in a child process (%s):\n%s",
		strings.Count(output, Report), what, text)
}

const (
	// Name is the variable that the race runtime reads.
	Name = "GORACE"
	// Value turns off the sleep at exit.
	Value = "atexit_sleep_ms=0"
	// Entry is Name=Value, for an environment list.
	Entry = Name + "=" + Value
)

// Env returns a copy of env with [Entry] added at the end, unless env sets
// GORACE already: a value that the caller chose is kept.
func Env(env []string) []string {
	out := append(make([]string, 0, len(env)+1), env...)
	for _, kv := range env {
		if strings.HasPrefix(kv, Name+"=") {
			return out
		}
	}
	return append(out, Entry)
}
