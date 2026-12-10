package e2e

import (
	"os"
	"testing"

	"github.com/kiyohara/mcp-repo-relay/internal/testutil/fakedocker"
)

// TestMain lets fakedocker.New find the fake docker of this repository
// (resolve_test.go compares its place with the constants of resolve.go).
// Nothing of this package runs docker.
func TestMain(m *testing.M) {
	fakedocker.RunIfChild()
	os.Exit(m.Run())
}
