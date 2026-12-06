# Tstamps

Team time tracking in Go: one binary, SQLite, embedded Svelte timeline, REST API, CLI, MCP.

- What it does and what it does not: [docs/SPEC.md](docs/SPEC.md)
- Vocabulary: [GLOSSARY.md](GLOSSARY.md)
- Expensive-to-reverse decisions: [docs/adr](docs/adr)
- Build, test and run through the just recipes, not raw `go build`/`go run`: `just build`, `just check`, `just serve`, `just build-prod`, `just dev`.
- `just serve` takes `PORT` (default 8080): `PORT=8081 just serve --db ./tstamps.db`. The UI and the manual at `/docs` are embedded at compile time by `just build`; a binary built any other way, or before `pnpm --dir docs build`, serves a stub or 404s `/docs`.
- `just dev` takes the API port as its argument (default 8080, or `TSTAMPS_ADDR` when set): `just dev 8081`. The Vite dev server reads the same setting, so the UI proxy and the API stay on one port.
- Frontend toolchain: pnpm only — no npm, yarn or bun; `pnpm dlx`, not `npx`. Only `pnpm-lock.yaml` is committed. The pnpm version is pinned in the root `package.json` (`packageManager`) and Node in `.nvmrc`, and CI reads both.
- Frontend uses webawesome as a design system.

## Verifying a change

- `just check` proves the code without a browser: vet, gofmt, a tidy `go.mod`, the Go tests with the race detector, and the frontend checks, tests and build.
- An unused variable, an unused type, a Svelte warning or an unformatted Go file fails the same command, so fix it rather than adding an ignore.
- If the change touches the UI (`web/src`, `web/index.html`, `web/public`), run `just e2e`. It builds the server, walks the product in a browser and writes one PNG per screen to `web/test-results/shots/`. Open the PNGs of the screens you changed and look at them.
- A screen with no capture gets one in the same change: call `await shot(page, 'name')` in the test that reaches it.
- A failed browser test leaves its own screenshot, and CI keeps the directory as the `screenshots` artifact.

## Pull requests

- Write the title and body in STE-100 (Simplified Technical English). Use short sentences, one idea per sentence, and simple words. Do not use marketing language.
- Keep the body short: what changed, why, and how it was tested. Put details in the code, the docs or the commit message.
- Apply a label that names the scope before you open the PR. Use an existing label when one fits, or add a `scope:<area>` label.
- If the UI changed, attach a screenshot or a short video of the changed screen.
- Run the `ponytail-review` skill on the diff before you open the PR. Fix the findings, or list the remaining findings in the PR.

<!-- CODEGRAPH_START -->
## CodeGraph

In repositories indexed by CodeGraph (a `.codegraph/` directory exists at the repo root), reach for it BEFORE grep/find or reading files when you need to understand or locate code:

- **MCP tool** (when available): `codegraph_codegraph_explore` answers most code questions in one call — the relevant symbols' verbatim source plus the call paths between them, including dynamic-dispatch hops grep can't follow. Name a file or symbol in the query to read its current line-numbered source. If it's listed but deferred, load it by name via tool search.
- **Shell** (always works): `codegraph explore "<symbol names or question>"` prints the same output.

If there is no `.codegraph/` directory, skip CodeGraph entirely — indexing is the user's decision.

OpenCode puts the MCP server's key in front of each tool's name, so it lists this tool as `codegraph_codegraph_explore` where other agents list `codegraph_explore`; if the server is registered under another key, that key replaces the first `codegraph_`.
<!-- CODEGRAPH_END -->
