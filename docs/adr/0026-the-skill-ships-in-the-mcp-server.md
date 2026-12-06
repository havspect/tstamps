# The agent skill ships in the MCP server

Status: accepted, 2026-12-06. Supersedes [ADR-0012](0012-agent-skills-live-in-their-own-repo.md).

The `tstamps` agent skill is compiled into the binary from
`internal/skills/tstamps/` and served over MCP as a skill of the protocol's
Skills extension (`io.modelcontextprotocol/skills`, SEP-2640, specified against
MCP revision `2026-07-28`). The SKILL.md and the two references beside it are
resources under `skill://tstamps/`, `skills/list` and `skills/get` describe them
with a SHA-256 digest per file, the extension is declared in the server's
capabilities, and the server's instructions point at
`skill://tstamps/SKILL.md`. Both transports serve it, so `tstamps mcp` and
`/w/<slug>/mcp` answer the same, and a client without the extension still reads
the URIs as ordinary resources.

Why: the skill says what the tools mean. ADR-0012 shipped the text from a
separate repository and accepted, in its own consequences, that a renamed tool
or a changed default would not fail that repository's CI. Serving the text from
the binary it describes closes that gap: one release moves the tools and their
instructions together, connecting to the server is enough to get the skill, and
no client needs a second install or its own `mcp.json`. It is also what the
extension exists for: instructions too large for `instructions`, bound to the
server that carries the tools.

## Considered Options

- **Keep the plugin repository and copy its text into the binary at build
  time.** Rejected: two sources for one text, and either the build needs the
  network or the copy drifts silently.
- **Keep the repository as the source and vendor a copy with a sync recipe and
  a drift check.** Rejected: the check catches a stale copy only after someone
  edits the other repository, and the skill describes this binary's tools, so
  the binary is the place it changes.
- **Serve the skill as a prompt.** A prompt is rendered into one message, with
  arguments, at the client's choosing. A skill is a directory read on demand,
  whose supporting files are loaded only when the agent needs them. The
  extension keeps that shape; a prompt would flatten it.
- **Serve only the resources and let the instructions do the discovery.**
  Rejected: `skills/list` is what lets a host show the skill, bind a user's
  approval to the exact file set, and verify every later read against a digest.
- **Implement `resources/directory/read` as well.** The extension makes it
  optional, and the skill names its two references explicitly, so the manifest
  in `skills/list` already answers what `references/` contains.

## Consequences

- Changing the skill text needs a release of the binary, not of a plugin.
  `havspect/tstamps-skills` is no longer the source of the text: it either
  re-exports this one or is retired.
- The skill is served to every caller of either transport, member or admin. The
  text is the same for everyone; what a caller may do is still decided by the
  tools and the token's role.
- A client without the extension loses discovery, not reading: it sees three
  ordinary `skill://` resources.
- The digests come from the embedded bytes, so a host verifies a read against
  the same bytes the binary carries, and a mismatch means the read is stale,
  not that the server changed.
- The Go SDK has no skills support, so the two methods are registered with
  `AddReceivingCustomMethod` and the extension with
  `ServerCapabilities.AddExtension`. The SDK marks only its own result types
  complete, so a skill entry carries `resultType` in a field of its own. If the
  SDK gains the extension, that glue in `internal/mcpserver/skills.go` goes and
  nothing else does.
- Creating or editing a skill is editing Markdown in this repository and
  rebuilding. `just check` runs the package's tests, which parse the embedded
  text and fail on a broken frontmatter, a name that does not match its
  directory, or a skill over the extension's limits.
