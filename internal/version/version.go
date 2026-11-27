// Package version reports the build version of mcp-repo-relay.
package version

import "runtime/debug"

// version is set at release time with
// -ldflags "-X github.com/kiyohara/mcp-repo-relay/internal/version.version=v1.2.3".
var version = ""

// String returns the release version, falling back to the module version
// recorded by the Go toolchain (for `go install`), then to "dev".
func String() string {
	if version != "" {
		return version
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return info.Main.Version
	}
	return "dev"
}
