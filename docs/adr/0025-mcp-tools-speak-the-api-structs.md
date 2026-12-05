# The MCP tools speak the API's structs, and the HTTP transport adapts per request

Status: accepted, 2026-12-06.

Every tool calls one port, `mcpserver.API`, whose methods take and return the
structs in `internal/apitypes`: the same structs the CLI's HTTP client decodes,
so one definition serves both transports. `*client.Client` satisfies the port
as it is, which is what `tstamps mcp` passes; the server's own `/w/{slug}/mcp`
passes a thin adapter over the workspace's feature services, built once per
request because the request context carries the workspace and the caller.

Why: with two adapter-shaped interfaces, each transport had its own idea of
what a tool is, and the stdio adapter had no plan service at all. The four plan
tools then answered with an empty board and no error, and about 200 lines of
type-to-type shim existed only because the port was shaped like the server's
modules rather than like its answers.

## Considered Options

- **Add the missing plan service to the stdio adapter.** The smallest fix, and
  it keeps the two interfaces drifting apart: each new field on a plan cell or
  a report row must be mapped twice.
- **Let `mcpserver` import `internal/client` for its DTOs.** No new package, but
  the server binary would then depend on the HTTP client, and the seam would be
  named for the transport on the far side of it.
- **Make the HTTP transport read the API over loopback.** One adapter only, but
  every tool call would become an HTTP round trip inside the same process, and
  it would need a credential the request already carries.

## Consequences

- A tool's answer is whatever the REST API would answer; there is no second
  place to change a field.
- The port carries no context: an adapter is bound to one request or one token.
  The HTTP transport therefore builds its adapter per request, and a future
  stateful MCP session cannot reuse one across requests.
- A server started without a backend fails every call with an error instead of
  answering empty, so a wiring mistake is visible to the agent that calls it.
