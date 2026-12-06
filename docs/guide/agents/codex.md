# Codex

Codex CLI, Codex in the ChatGPT desktop app, and the IDE extension read skills
from `.agents/skills` and share the same MCP configuration in
`~/.codex/config.toml`. All three can use either MCP route: the workspace's
Streamable HTTP endpoint, or a local stdio server such as `tstamps mcp`.

## Prerequisites

```sh
tstamps login --url https://tstamps.example.com/w/example.com
tstamps whoami
tstamps tokens create agent     # for the agent, shown once
```

## Install the skill

```sh
gh skill install havspect/tstamps-skills tstamps --agent codex --scope user
```

Or copy it by hand to the user-wide location:

```sh
mkdir -p ~/.agents/skills
cp -R tstamps-skills/skills/tstamps ~/.agents/skills/
```

A repository can carry the skill in `.agents/skills/tstamps/`; Codex scans that
directory from the working directory up to the repository root. Restart Codex
if a new skill does not appear.

## Configure MCP

### Streamable HTTP

```sh
export TSTAMPS_TOKEN=ts_...
codex mcp add tstamps \
  --url https://tstamps.example.com/w/example.com/mcp \
  --bearer-token-env-var TSTAMPS_TOKEN
```

Pass `--bearer-token-env-var` in the same command. Without it Codex starts an
OAuth sign-in, which is not available yet. The command writes this entry to
`~/.codex/config.toml`:

```toml
[mcp_servers.tstamps]
url = "https://tstamps.example.com/w/example.com/mcp"
bearer_token_env_var = "TSTAMPS_TOKEN"
```

Codex sends that variable as `Authorization: Bearer ...`. Keep the token in the
environment; do not paste it into the file. `http_headers` takes a literal
header instead, if you need one.

### Local stdio

```sh
codex mcp add tstamps \
  --env TSTAMPS_URL=https://tstamps.example.com/w/example.com \
  --env TSTAMPS_TOKEN=ts_... \
  -- tstamps mcp
```

Without the `--env` pairs the server falls back to the config written by
`tstamps login` on this machine. The equivalent `~/.codex/config.toml` entry is:

```toml
[mcp_servers.tstamps]
command = "tstamps"
args = ["mcp"]

[mcp_servers.tstamps.env]
TSTAMPS_URL = "https://tstamps.example.com/w/example.com"
TSTAMPS_TOKEN = "ts_..."
```

The Codex app and the IDE extension use that same file. Configure the server
once with the CLI or by editing `config.toml`, then restart the app or select
**Restart extension** in the IDE. In the IDE you can also open the gear menu,
choose **MCP servers**, and add a STDIO or Streamable HTTP server. If the form
does not offer environment variables, set them in `config.toml` instead.

The HTTP route suits Codex running somewhere without the `tstamps` binary; the
stdio route reuses the login already on the machine.

A project can scope the server with `.codex/config.toml`, but only in a trusted
project.

## Verify

```sh
tstamps whoami
codex mcp list        # tstamps should be listed with its URL or command
```

In the Codex TUI run `/mcp` to see the connected server, and `/skills` to
confirm the skill is listed. Then ask:

> Call the tstamps whoami tool and tell me which workspace and user it returns.

In the app or IDE, run `/mcp` in the composer or check the MCP server list, then
ask the same question. `tstamps whoami` in a terminal with the same token is the
independent check: if it fails, the credential is the problem, not Codex.

## Limits

- ChatGPT on the web and ChatGPT Work do not read `~/.codex/config.toml` or
  local skills. They use plugins, and a plugin carries its own remote MCP
  server. Tstamps does not ship one, and the standalone skill is not a plugin,
  so these surfaces have no route to a workspace yet.
- Cloud Codex tasks may not have the local `tstamps` binary or your config.
  Configure the Streamable HTTP server there and put the token in the cloud
  environment; treat the local stdio server as a desktop and CLI feature.
- The `mcp.json` next to `SKILL.md` is read by Amp only. Codex ignores it.
