# Claude

Claude Code can use either MCP route: the workspace's Streamable HTTP endpoint,
or `tstamps mcp` as a local stdio server. claude.ai and the desktop app add a
custom connector to the HTTP endpoint, and the desktop app can also start the
stdio server. None of the chat surfaces reads a skill folder from disk: upload
the skill as a ZIP.

## Prerequisites

```sh
tstamps login --url https://tstamps.example.com/w/example.com
tstamps whoami
tstamps tokens create agent     # for the agent, shown once
```

The token needs the permissions for the work you will ask for. A member token
reads and writes only its own entries; a lead token also reads its teams'
projects.

The HTTP route needs an address that Anthropic's cloud can reach. The stdio
route needs the local `tstamps` binary, and reads the login only when no token is
passed.

## Install the skill

Claude Code, user scope:

```sh
gh skill install havspect/tstamps-skills tstamps --agent claude-code --scope user
```

Or copy it by hand:

```sh
mkdir -p ~/.claude/skills
cp -R tstamps-skills/skills/tstamps ~/.claude/skills/
```

Project scope uses `.claude/skills/tstamps/` and is picked up by sessions in that
repository.

For the desktop chat app, package the folder and upload it:

```sh
cd tstamps-skills/skills
zip -r tstamps.zip tstamps
```

Then open **Customize > Skills**, add a skill, and upload `tstamps.zip`. The
desktop app does not read `~/.claude/skills`; a skill copied there is invisible
to the chat surface.

## Configure MCP

### Claude Code, HTTP route

```sh
claude mcp add --scope user --transport http tstamps \
  https://tstamps.example.com/w/example.com/mcp \
  --header "Authorization: Bearer ts_..."
```

Claude Code sends the header on every request and needs no local binary.
`claude mcp remove tstamps` deletes the entry and the credentials stored with
it.

### Claude Code, stdio route

```sh
claude mcp add --scope user \
  --env TSTAMPS_URL=https://tstamps.example.com/w/example.com \
  --env TSTAMPS_TOKEN=ts_... \
  --transport stdio tstamps -- tstamps mcp
```

If the machine already ran `tstamps login` and you want the agent to use that
config, drop both `--env` flags:

```sh
claude mcp add --scope user --transport stdio tstamps -- tstamps mcp
```

### claude.ai and the desktop app, custom connector

Open **Settings > Connectors**, add a custom connector, and enter the workspace
endpoint:

```text
https://tstamps.example.com/w/example.com/mcp
```

The connector connects from Anthropic's cloud, not from your machine, so the
address must be reachable from the internet. Choose **API key**; if the dialog
does not offer it, choose **No sign-in** and add `Authorization: Bearer ts_...`
under **Request headers**. A connector cannot start a local process, so the
stdio server is not an option on these surfaces.

### Desktop app, stdio server

Open **Settings > Developer > Edit Config** and add the server to
`claude_desktop_config.json`:

```json
{
  "mcpServers": {
    "tstamps": {
      "command": "tstamps",
      "args": ["mcp"],
      "env": {
        "TSTAMPS_URL": "https://tstamps.example.com/w/example.com",
        "TSTAMPS_TOKEN": "ts_..."
      }
    }
  }
}
```

Restart the app after saving. If the server shows as failed, give `command` the
absolute path to the binary; apps launched from the desktop do not always inherit
your shell `PATH`.

The desktop app's Code tab reads Claude Code's configuration as well, so a
server added with `claude mcp add` is available there too.

## Verify

```sh
tstamps whoami          # the account the token belongs to
claude mcp list         # tstamps should be Connected
```

In a Claude Code session run `/mcp` and confirm `tstamps` is connected, then ask:

> Call the tstamps whoami tool and tell me which workspace and user it returns.

In claude.ai and the desktop app, enable the connector in a new chat and ask the
same question. A tool error naming the workspace or the token means the
connector reached the server with a wrong credential; a connector that never
appears means the address is not reachable from Anthropic.

When the desktop app starts the stdio server itself, the server appears in its
MCP list. A tool error naming the URL or token means it started with a wrong
credential; no tools at all means it did not start.

## Limits

- The desktop chat app has no shell, so the CLI fallback in the skill cannot
  run there. Only the MCP tools work.
- Skills in the desktop chat app need code execution and file creation enabled
  under **Settings > Capabilities**.
- An organization can disable local MCP servers, custom connectors or skill
  uploads on managed devices; if the setting is missing or the server never
  starts, that policy is the first thing to check.
- The desktop chat app stores skills in your Claude account, not on the machine.
  An uploaded skill appears on every device you sign in to, including ones
  without the `tstamps` binary.
- claude.ai in the browser cannot start a local stdio server at all. It reaches
  Tstamps only through a custom connector to the workspace's `/mcp` endpoint, so
  that endpoint must be public and the connector must carry the header.
- The `mcp.json` next to `SKILL.md` is read by Amp only. Claude ignores it.
- Cloud sessions run elsewhere. A committed `.mcp.json` is read there, but
  `tstamps mcp` would need the binary and a login in that environment; project
  cloud threads use claude.ai connectors instead.
