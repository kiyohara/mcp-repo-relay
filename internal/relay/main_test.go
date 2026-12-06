package relay

import (
	"os"
	"testing"
)

// The test binary runs itself again in other roles, because tests must not
// call `go` at run time (README §14.1). The dispatch comes first, so that a
// role never runs the tests (docs/test-doubles.md, T8):
//
//   - relay-test-hub: the hub of this package's tests (see hubRoleMain).
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == hubRoleArg {
		os.Exit(hubRoleMain(os.Args[2:]))
	}
	os.Exit(m.Run())
}
