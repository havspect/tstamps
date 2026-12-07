<p>
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="web/public/favicon.svg">
    <img src="web/public/logo.svg" alt="Tstamps" width="48" height="48">
  </picture>
</p>

# Tstamps

**Team time tracking: log time by dragging on a timeline; whoever needs the
numbers reads a report.** One server binary holding the web timeline, the REST
API and one SQLite database holding every workspace, plus a CLI that every user
installs on their own machine and points at that server. Run it for one company,
or host several companies as separate workspaces. No per-seat subscription.

The manual lives in [docs/guide](docs/guide) and ships inside the server at
`/docs`. This README is the front door.

## Why Tstamps

- **Logging is a timeline, not a timesheet.** Drag on a lane to create an
  entry, drag its edges to retime it, press `space` to start and stop a running
  entry.
- **Your hours land in the day they happened.** Every entry records the
  timezone it was logged in, so a day worked from Sydney counts as Sydney's
  Monday ([ADR-0007](docs/adr/0007-entry-timezones-decide-buckets.md)).
- **Leads read the hours without asking for a form.** Anyone may log on any
  project, and a lead reads every hour booked on their team's projects
  ([ADR-0002](docs/adr/0002-teams-own-projects.md)).
- **The next month is a board, not a guess.** Leads plan hours per person,
  project and week against capacity; vacations lower that capacity for the
  working time they cover
  ([ADR-0023](docs/adr/0023-vacation-is-not-an-entry.md)).
- **Nothing disappears by accident.** Deleting hides, archiving keeps the
  hours, a leaver is deactivated; an admin restores any of it without a backup
  ([ADR-0004](docs/adr/0004-archive-projects-delete-entries.md)).
- **Yours to run.** One `tstamps-server` process on one VM, behind Caddy on the
  same host, and a backup that is a file copy
  ([ADR-0009](docs/adr/0009-deploy-on-one-vm.md)). Every workspace is a row in
  one SQLite database, scoped by `workspace_id`, so backup stays one file
  ([ADR-0019](docs/adr/0019-workspaces-share-one-sqlite-file.md)).

Not for you if you need approvals, public holidays, invoicing or rates; a managed
service or SSO; per-user erasure; several companies inside one workspace; or
realtime co-editing. The full scope is [docs/SPEC.md](docs/SPEC.md).

## Install the CLI

Take the archive for your machine from the
[latest release](https://github.com/havspect/tstamps/releases/latest). Linux
amd64 shown; `arm64`, macOS and the Windows zip work the same way:

```sh
curl -fsSL https://github.com/havspect/tstamps/releases/latest/download/tstamps_linux_amd64.tar.gz | tar -xz
sudo install -m 0755 tstamps /usr/local/bin/tstamps
```

Then log in against your workspace:

```sh
tstamps login --url https://time.example.com/w/example.com
tstamps whoami
```

The URL names the workspace, for example
`https://time.example.com/w/example.com`. All three platforms, checksums and
config paths: [Install the CLI](docs/guide/install-cli.md).

## Run a workspace

The server is built where it runs and targets Linux; it needs Go 1.26+, [pnpm](https://pnpm.io)
and [just](https://github.com/casey/just).

```sh
pnpm install
just build-prod
tstamps-server workspace create example.com --db ./tstamps.db \
  --email you@example.com --name "Your Name"
tstamps-server serve --addr :8080 --db ./tstamps.db
```

Open `http://localhost:8080/w/example.com/`, change the initial password, then
create teams, users and memberships under **/admin**. By default, workspaces are
created with `tstamps-server workspace create`; self-service web signup at
`/signup` requires email verification (`--email-api-key`, `--email-from`,
`--public-url`) and is disabled until those are set. Deployment with systemd and
Caddy is in [Server on Linux](docs/guide/server.md).

### Host several companies

One database holds them all; each workspace is a row and is selected by the slug
in the URL:

```sh
tstamps-server workspace create other.example --db ./tstamps.db \
  --email you@example.com --name "Your Name"
```

Each workspace has its own users and data at `/w/{slug}/`; the same email in two
workspaces is two accounts. With one workspace, `/login` redirects straight to
its sign-in page; with two or more it asks for the slug. Operators create
workspaces, or a server may offer self-service signup when it is given an email
API key, a From address and a public URL; without those it stays operator-only.
The full shape is in [Workspaces](docs/guide/workspaces.md).

## The manual

| Page | What it covers |
| --- | --- |
| [Overview](docs/guide/index.md) | The pieces, the roles and a quick start |
| [Install the CLI](docs/guide/install-cli.md) | Linux, macOS, Windows, checksums, config paths |
| [Timeline](docs/guide/timeline.md) | Dragging, keyboard, running entries, overlaps |
| [My hours](docs/guide/my-hours.md) | Your own hours as day, week or month bars, and the CSV |
| [Vacations](docs/guide/vacations.md) | Time off, partial days, and the capacity they lower |
| [Reports](docs/guide/reports.md) | Reading the table and the CSV |
| [Plan](docs/guide/plan.md) | Hours per person, project and week against capacity |
| [CLI reference](docs/guide/cli.md) | Every command on every platform |
| [MCP](docs/guide/mcp.md) | Agent setup, tools and permissions |
| [Agent skill](docs/guide/agents/index.md) | What the skill does, the routes and the clients |
| [Admin console](docs/guide/admin.md) | Users, teams, projects, restore |
| [Server on Linux](docs/guide/server.md) | Build, systemd, Caddy, settings |
| [Workspaces](docs/guide/workspaces.md) | Creation, email signup, slugs, isolation, backup |
| [Backup and upgrade](docs/guide/backup-upgrade.md) | Snapshots, restore, schema versions |
| [Legal pages (Germany)](docs/guide/legal.md) | Impressum, privacy notice, operator duties |

Vocabulary is [GLOSSARY.md](GLOSSARY.md); decisions worth not reversing are in
[docs/adr](docs/adr), including
[why the server and the CLI are two binaries](docs/adr/0008-user-cli-and-server-are-two-binaries.md).

## Development

```sh
pnpm install     # web and docs workspaces
brew install hivemind go-air   # `just dev` needs both
just check       # go vet, go test, svelte-check, vitest, docs build
just workspace-create example.com you@example.com "Your Name"
just dev         # API, Vite and the manual, all hot reloading
just dev-demo    # same, plus the seeded demo workspace in ./demo.db
just e2e         # build the server, then the Playwright walks for one workspace, two, and the demo
```

`just workspace-create` creates a local workspace in `./tstamps.db` and prints
its initial password (`just dev` runs without email settings, so `/signup` is
disabled unless you pass `--email-*` flags).
In `just dev`, Vite on `http://localhost:5173` is the front door for the UI, API
and OAuth/MCP discovery (the Go process on `:8080` runs without `-tags web`), so
point browsers, `tstamps login` and remote MCP clients at
`http://localhost:5173/w/example.com`.
`just docs-dev` previews the manual at `http://localhost:5174/docs/`.
`just e2e` needs the browser once:
`pnpm --dir web exec playwright install chromium`.

`go test ./...` passes offline with no external services. Time is injected
where "now" matters; tests never sleep. CI runs the same gate and the browser
smoke test on every push and pull request.

## License

AGPL-3.0-only; see [LICENSE](LICENSE).
