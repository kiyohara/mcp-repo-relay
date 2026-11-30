// Package raceexit keeps child processes of the tests from sleeping at exit
// under the race detector (README §10 D42).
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
// Tests that compare the environment of a child exactly do not add it, so
// that what they check stays the same. The shim of the fake docker sets it
// on its own (internal/testutil/fakedocker/testdata/bin/docker).
package raceexit

import "strings"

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
