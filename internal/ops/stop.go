package ops

import "context"

// Stop asks the hubs of the targets to stop (docs/design/m3-lifecycle.md §7.3),
// and returns the exit code of §7.6. targets is what Select found for the
// command line (stop, stop <name>, --root, --all).
//
// Not yet: P7b fills in its body. Until then it does nothing to a target,
// writes one fixed line and returns ExitIncomplete.
func Stop(_ context.Context, o Options, targets *Targets) int {
	_ = targets
	errLine(o.Stderr, "stop is not implemented yet")
	return ExitIncomplete
}
