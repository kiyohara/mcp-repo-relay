# mcp-repo-relay

Share one MCP server per repository across agent sessions, with its secrets resolved once from 1Password.

MCP hosts such as Claude Code, Codex and Cursor usually start their own copy of a stdio MCP server in every session. If the server needs a token from 1Password, each session asks for approval again. With mcp-repo-relay, the sessions in one repository use the same running server, and 1Password asks when that server starts, not for each session. Another repository gets its own server, and can have its own token.

> **Status:** early. The first version is `v0.1.0`, and the format of the settings may change before `v1.0.0`. See [what has been tested](#what-has-been-tested).

## How it works

![Two repositories. Each has its own hub and upstream, and each session has its own relay. The two sessions in repository A share one hub](docs/images/overview.svg)

*Black lines: MCP messages. Blue lines: the path of the token. From the hub to the upstream, the token goes with the MCP requests.*

- The **relay** is what the MCP host starts, one per session. To the host it is an ordinary stdio MCP server.
- The **hub** runs in the background, one per repository and server definition. The first relay starts it. It reads the secrets, starts the upstream, and adds the configured headers (such as `Authorization`) to each request.
- The **upstream** is the real MCP server: a Docker container or a local command. It must speak MCP over Streamable HTTP; a server that only speaks stdio cannot be used. Notifications that the server sends outside the response to a request do not reach the host.

When no request is running and 30 minutes (the default) have passed since the last one ended, the hub stops the upstream and ends. With the GitHub preset, the next request starts a new hub, and 1Password may ask again.

## Requirements

- macOS. The binary for Intel Macs is built, but has never been run. There are Linux binaries too, tested less than macOS (see [below](#what-has-been-tested)).
- `git`.
- Docker, or an MCP server that you can run as a local command and that speaks HTTP. The GitHub preset uses Docker.
- The 1Password CLI (`op`), if you keep the secrets in 1Password. A secret can also come from an environment variable (`env:NAME`).

## Install

With Homebrew:

```sh
brew install --cask kiyohara/tap/mcp-repo-relay
```

Use the full name. The cask is not in one of Homebrew's own taps, so Homebrew says `Homebrew will trust and load this cask.` and asks you to confirm. With the full name, you trust this one cask only, not the whole tap. The binary is not signed or notarized by Apple, so the cask removes the quarantine attribute that can make macOS block it.

To build from source on a Mac, you need Docker with Compose, but not Go:

```sh
git clone https://github.com/kiyohara/mcp-repo-relay.git
cd mcp-repo-relay
scripts/build-darwin.sh
```

Then put `bin/mcp-repo-relay` in a folder that is in the `PATH` of your MCP host.

## Set up GitHub

1. In your repository, write the template of the GitHub preset. It runs GitHub's own [github-mcp-server](https://github.com/github/github-mcp-server) in Docker, with a list of 16 allowed tools.

   ```sh
   mcp-repo-relay init github
   ```

   If a template with other content is already there, `init` stops and does not replace it. Before you use that one, check its image, its command, and where it passes the token.

2. Copy `.config/mcp-repo-relay/github.toml.example` to `github.toml` in the same folder. In the copy, replace the placeholder with the reference to your token. Never write the token itself there.

   ```toml
   [secrets]
   GITHUB_TOKEN = "op://<VAULT>/<ITEM>/<FIELD>"
   ```

   Use a fine-grained personal access token, limited to the repositories that you need. The comments in the template list the permissions, and the two operations that do not work with them.

3. Add `.config/mcp-repo-relay/github.toml` to `.gitignore`. The template can be committed.
4. Run `docker pull` with the `image` in `github.toml`. The hub never pulls an image.
5. Run `mcp-repo-relay doctor`. It checks the definition, the image and the commands that are needed, without starting the server or asking 1Password.
6. Add the server to your MCP host (next section), and open the host in the root of the repository. When 1Password asks, approve it. Later sessions use the same hub, without another approval while it runs.

## Set up the MCP host

These files contain no secrets, so you can commit them.

Claude Code, `.mcp.json`:

```json
{
  "mcpServers": {
    "github": { "command": "mcp-repo-relay", "args": ["github"] }
  }
}
```

Cursor, `.cursor/mcp.json`:

```json
{
  "mcpServers": {
    "github": { "type": "stdio", "command": "mcp-repo-relay", "args": ["github"] }
  }
}
```

Codex, `.codex/config.toml`:

```toml
[mcp_servers.github]
command = "mcp-repo-relay"
args = ["github"]
startup_timeout_sec = 150
```

- Codex waits only 10 seconds for a server by default. With the default settings, the relay waits up to 140 seconds for each start of a Docker upstream, including the time that you take to approve. We have not confirmed in the Codex documentation that `startup_timeout_sec` belongs in this table.
- If a host gives up before you approve, the hub keeps starting. Approve within 90 seconds after the hub starts to read the secrets, then restart the server in the host (in Claude Code, with `/mcp`).
- If you set `XDG_STATE_HOME`, some hosts may not pass it on (Codex and `cursor-agent` pass only a few variables). Hosts that see different values may not share a hub.

## Commands

| Command | What it does |
|---|---|
| `mcp-repo-relay <name>` | The relay. The MCP host runs this; for `github.toml`, `<name>` is `github` |
| `mcp-repo-relay ps` | Lists the hubs that may be running, and what earlier hubs may have left |
| `mcp-repo-relay stop [<name>]` | Stops the hubs of this repository. `--all` stops the hubs of every repository (those with the same `XDG_STATE_HOME`) |
| `mcp-repo-relay logs <name>` | Shows the hub's own log lines. `-f` follows the log, `--raw` adds the output of the upstream |
| `mcp-repo-relay doctor [<name>]` | Checks what the servers of this repository need. Starts no server |
| `mcp-repo-relay init <preset>` | Writes the template of a preset. `github` is the only one |
| `mcp-repo-relay version` | Prints the version |

## Security

- **With a 1Password token sent in a header (as in the GitHub preset), only the hub keeps the token, in its memory.** It sends the token to the upstream with each request. The hub itself does not write it to a file, a log or a command line. The output of the upstream goes to the hub's log (`hub.log`) with the secrets masked, but a secret in another form, or shorter than 8 bytes (in a secret of several lines, a short line), is not masked. With `env:` or `[inject.env]`, or when the upstream puts the token in a response, the token is in other places too: see [docs/security.md](docs/security.md) (in Japanese).
- **Docker leaves a short gap on the port.** When a container ends, Docker frees its port on the Mac shortly before the hub notices. If the container ends without the hub stopping it, such as in a crash, another program on the same Mac can take the port in that time and receive a request with your token. That program can belong to another user, so think about this before you use a Docker upstream on a shared Mac.
- **Error output can show `op://` references.** When `op` fails, the relay's error output and `hub.log` can contain the reference, which names your vault and item. It is not the secret itself, but check before you share the output.
- **Programs that run as your user can reach the hub**, and use the MCP server through it.
- **Review changes to the server definition.** It decides which image or command runs on your machine.
- **A hub that is killed (`kill -9`) leaves its container running.** A container can also be left when the hub fails to remove it. To check, run `doctor` with the Docker that the hub used (the same `DOCKER_HOST` or context). If it names a container and says `it is the recorded container`, remove that one there with `docker rm -f <name>`.

If you find a vulnerability, report it privately, not in a public issue. [SECURITY.md](SECURITY.md) tells how.

## Updating

After `brew upgrade`, run `mcp-repo-relay stop --all`, and restart the server in your MCP hosts. A hub that is already running stays on the old version until it ends.

## What has been tested

- The automated tests pass on Linux and on macOS (Apple silicon).
- On one Apple silicon Mac, with the real Docker Desktop, 1Password and GitHub API, each of the 16 tools of the GitHub preset worked against a test repository, apart from the two operations that the template names. Claude Code, Codex, Cursor and `cursor-agent`, opened one after another, read pull requests, issues and CI results through one hub, with one approval. This was a build from source, before the first release.
- `v0.1.0` was installed with Homebrew on one Apple silicon Mac, and `mcp-repo-relay version` ran there.
- Not tested yet:
  - the binary from Homebrew with an MCP host and a real server
  - upgrading with Homebrew
  - Intel Macs
  - on Linux: Docker, 1Password, the GitHub API and the MCP hosts
  - github-mcp-server as a local command on macOS (on Linux, it started and listed its tools)
  - opening a host in a subfolder or a git worktree
  - how long Claude Code and Cursor wait for a server to start
  - another macOS user trying to take the port of the upstream
  - a host started from the Dock whose `PATH` lacks the Homebrew folders (the relay adds them when it looks for `op` and `docker`; only automated tests cover this)

## More

- [README.ja.md](README.ja.md) is this page in Japanese.
- [docs/README.md](docs/README.md) (in Japanese) lists the other documents, such as how it works, with figures.
- [CHANGELOG.md](CHANGELOG.md) lists the changes in each version.
- The license is [MIT](LICENSE). The licenses of the software in the released binaries are in [THIRD_PARTY_LICENSES](THIRD_PARTY_LICENSES).
