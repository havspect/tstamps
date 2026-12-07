# MCP

An agent reaches Tstamps over MCP in one of two ways. Both serve the same tools with the same answers and the same permissions. They differ in where the process runs and how the credential travels.

| Route | Endpoint | Credential | Choose it when |
| --- | --- | --- | --- |
| Local stdio | `tstamps mcp` | `TSTAMPS_URL` and `TSTAMPS_TOKEN`, or the CLI config file | The client can start a local process and the `tstamps` binary is on that machine. |
| Streamable HTTP | `https://time.example.com/w/<slug>/mcp` | `Authorization: Bearer <token>` | The client runs elsewhere: a hosted chat, a container, another machine. |

The stdio route needs only the CLI to reach the server; the client never opens a connection of its own. The HTTP route needs the server to be reachable from wherever the client runs, which for a hosted client means a public HTTPS address.

Both routes act as one person. The token belongs to a user, and every tool runs with that user's role: a member reads their own entries, a lead also reads entries on their teams' projects, an admin reads everything. The shipped agent skill wraps this setup for Amp, Claude, Codex, Langdock and OpenCode: see [Agents](./agents/index.md).

## Give the agent its own token

Create a personal token named for the agent. It is shown once, and it works on either route.

::: code-group
```sh [Linux]
tstamps tokens create agent
```

```sh [macOS]
tstamps tokens create agent
```

```powershell [Windows]
tstamps tokens create agent
```
:::

The token acts as the user who created it. Revoke it with `tstamps tokens rm <id>` when the agent no longer needs it; the web UI lists the same tokens on **/tokens**. A token from one workspace is refused by another, so mint it in the workspace the agent should use.

If the client runs on the same machine as `tstamps login`, it can use that login instead; see the stdio route below.

## Route 1: local stdio (`tstamps mcp`)

Point the client at the `tstamps` binary and pass the workspace URL and the token as environment variables:

```json
{
  "mcpServers": {
    "tstamps": {
      "command": "tstamps",
      "args": ["mcp"],
      "env": {
        "TSTAMPS_URL": "https://time.example.com/w/example.com",
        "TSTAMPS_TOKEN": "ts_..."
      }
    }
  }
}
```

Put this in the MCP client's own config file. On Windows, use the full path to `tstamps.exe` if the client does not inherit `Path`, for example `%LOCALAPPDATA%\tstamps\tstamps.exe`.

Set `TSTAMPS_URL` to the workspace URL, `https://time.example.com/w/example.com`, and use a token from that workspace. See [Workspaces](./workspaces.md).

If `TSTAMPS_URL` and `TSTAMPS_TOKEN` are omitted, the MCP server falls back to the same rules as the CLI: flags, then environment, then `~/.config/tstamps/config.json`.

`tstamps mcp` talks to the HTTP API and never opens the database, so it needs no SQLite file, no server-side install and no write access to the server's disk. It blocks until the client closes the stream, and writes nothing to stdout but protocol frames.

## Route 2: Streamable HTTP

The endpoint is the workspace URL plus `/mcp`:

```text
https://time.example.com/w/example.com/mcp
```

Send the token as a bearer credential. In Claude Code's configuration an entry looks like this:

```json
{
  "mcpServers": {
    "tstamps": {
      "type": "http",
      "url": "https://time.example.com/w/example.com/mcp",
      "headers": {
        "Authorization": "Bearer ts_..."
      }
    }
  }
}
```

The field names are not universal: Claude Code calls the type `http`, OpenCode calls it `remote`, and Langdock asks for the URL in a form. The [client pages](./agents/index.md#clients) give the exact entry for each surface.

A personal token and the access token that `tstamps login` stores are both accepted. The endpoint also answers at `https://time.example.com/mcp`, where the token alone names the workspace; share the `/w/<slug>/mcp` form, because it names the workspace too and keeps the client's discovery on the right slug.

In local development (`just dev`), point the client at Vite on `http://localhost:5173/w/<slug>/mcp` rather than `:8080`, because Vite proxies `/w` and `/.well-known` and serves the workspace pages.

### Browser sign-in

A connector can sign in through the browser. The workspace publishes OAuth 2.1 discovery metadata at `/.well-known/oauth-authorization-server` and `/.well-known/oauth-protected-resource`, so the client finds the registration, authorization and token endpoints itself. It registers at `/api/v1/oauth/register`, and `/oauth2/authorize` opens the workspace consent page at `/w/<slug>/oauth/authorize`, where the signed-in user approves or denies the requested scopes. An anonymous request to `/mcp` answers `401` with a `WWW-Authenticate` header that names the metadata, and that is how the client starts the flow. Give the connector a bearer token as above when you do not want a browser step, or use the stdio route.

## Tools

| Tool | Needs | Does |
| --- | --- | --- |
| `whoami` | valid token | Current user, admin flag, team roles |
| `list_projects` | member | Projects to log against; `all` includes archived (admin) |
| `list_entries` | member | Entries the token may read, over a date range |
| `start_timer` | member | Start a running entry on a project |
| `stop_timer` | member | Stop the running entry |
| `add_entry` | member | Create a finished entry |
| `update_entry` | member | Move, retime, re-project, re-note or correct the timezone |
| `delete_entry` | member | Soft-delete an entry; only an admin restores it |
| `report` | member | Totals per person and project |
| `get_plan` | member | Planned hours per person, project and week, with vacation-adjusted capacity; defaults to next month |
| `set_plan` | lead | Set one person's hours on a project in one week; `0` clears it |
| `seed_plan` | lead | Fill a month from the previous month's logged hours, empty cells only |
| `repeat_plan` | lead | Copy one week's plan into the following weeks, empty cells only |
| `list_teams` | admin | Every team |
| `list_users` | admin | Every user |

Read tools are annotated read-only. Each tool description states the permission it needs, so an agent can explain a refusal instead of retrying.

Scopes mirror the API: a member reads their own entries, a lead also reads entries on their teams' projects, an admin reads everything.

## Skills

The skill that teaches an agent the rules these tools follow ships inside the server, not in a separate install. Every Tstamps MCP server publishes one skill, `tstamps`, as an MCP skill of the [Skills extension](https://modelcontextprotocol.io/extensions/skills/overview) (`io.modelcontextprotocol/skills`):

| File | URI |
| --- | --- |
| The skill | `skill://tstamps/SKILL.md` |
| Calendar walkthrough | `skill://tstamps/references/from-calendar.md` |
| Agent-history walkthrough | `skill://tstamps/references/from-agent-history.md` |

The server declares the extension, answers `skills/list` and `skills/get` with the skill's frontmatter and a SHA-256 digest for each file, and serves the files with the standard `resources/read`. A client that does not implement the extension loses the listing, not the text: the three `skill://` resources are still there to read.

The server's `instructions` name `skill://tstamps/SKILL.md`, so an agent finds the skill without discovery. The text is the same for every caller, whatever their role; the token still decides what a caller may do. The skill lives at `internal/skills/tstamps/` in this repository and is compiled into both binaries, so a change to it ships with the tools it describes ([ADR-0026](https://github.com/havspect/tstamps/blob/main/docs/adr/0026-the-skill-ships-in-the-mcp-server.md)).

## Timezones

Tools that create an entry take an IANA `timezone`, defaulting to your profile zone, or `UTC` when the profile names none. That zone decides the entry's local day and week. `add_entry` and `start_timer` store the zone as given; `update_entry` loads it and refuses one it cannot, so pass a name such as `Europe/Berlin`, not an offset such as `+02:00`.

## Dates and buckets

`list_entries` and `report` take `from` and `to` as plain dates, `from` inclusive and `to` exclusive. Both default to the current ISO week. `report` accepts `by`: `week`, `day` or `none`.

`get_plan` takes the same dates and defaults to next month. `set_plan` takes `week_start`, any date in the ISO week. `seed_plan` and `repeat_plan` accept `dry_run: true` to report what they would fill without writing. Vacations are added and read in the web UI or REST API; there are no vacation MCP tools yet.

## What the agent cannot do

MCP exposes logging and reading, not administration. Creating users, teams, memberships or projects from an agent is not part of v1. Do that in the [admin console](./admin.md) or the [CLI](./cli.md).
