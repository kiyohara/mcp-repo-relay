package ops

import (
	"bytes"
	"fmt"
	"log"
	"os"
	"sync"
	"testing"

	"github.com/kiyohara/mcp-repo-relay/internal/testutil/fakedocker"
)

// TestMain runs the test binary as the fake docker when the shim of
// internal/testutil/fakedocker starts it so (docs/dev/test-doubles/ §6.1). In
// the test process, nothing may write to the standard logger: the commands of
// this package never set it, and none of what they call may write there.
func TestMain(m *testing.M) {
	fakedocker.RunIfChild()
	standardLog := &syncBuffer{}
	log.SetOutput(standardLog)
	code := m.Run()
	if written := standardLog.String(); written != "" {
		fmt.Fprintf(os.Stderr, "FAIL: %d bytes were written to the standard logger during the tests\n", len(written))
		if code == 0 {
			code = 1
		}
	}
	os.Exit(code)
}

// syncBuffer is a bytes.Buffer that several goroutines may write.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}
