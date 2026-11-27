// Command mcp-repo-relay is a per-repository relay and hub for MCP servers.
package main

import (
	"os"

	"github.com/kiyohara/mcp-repo-relay/internal/cli"
)

func main() {
	os.Exit(cli.Run(os.Args[1:], os.Stdout, os.Stderr))
}
