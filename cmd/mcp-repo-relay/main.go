// Command mcp-repo-relay is a per-repository relay and hub for MCP servers.
package main

import (
	"context"
	"os"

	"github.com/kiyohara/mcp-repo-relay/internal/cli"
)

func main() {
	// Signals are handled by the subcommands (internal/cli), so that the
	// tests, which run cli.Run without this function, cover them.
	os.Exit(cli.Run(context.Background(), os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}
