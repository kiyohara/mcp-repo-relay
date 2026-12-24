# Changelog

## v0.1.0

The first release.

- Sessions of Claude Code, Codex and Cursor in the same repository share one running MCP server. It starts with the first session, and stops after 30 minutes without requests (the default).
- Secrets are read from 1Password (`op://` references) or environment variables when the server starts, and are added to the requests as headers or passed to the server as environment variables.
- The MCP server can be a Docker container or a local command.
- `init github` writes a template for GitHub's github-mcp-server with 16 allowed tools.
- `ps`, `stop`, `logs` and `doctor` show, stop and check the running servers.
- Binaries for macOS and Linux (amd64 and arm64), and a Homebrew cask for macOS.

Known limits:

- The MCP server must speak Streamable HTTP. Servers that only speak stdio are not supported.
- When a Docker container ends unexpectedly, another program on the same machine can take its port for a moment and receive a request with the token. See [Security](README.md#security).
- The binary for Intel Macs has never been run. On Linux, the automated tests pass, but it has not been tried with Docker, 1Password, the GitHub API or an MCP host.
- The binaries are not signed by Apple. The Homebrew cask removes the quarantine attribute, so that macOS does not block them.
