# SPA first-load and URL-state plan

Status: accepted for implementation, 2026-12-03.

## Goal

Make the existing Svelte SPA ship less JavaScript on first load and make the
report, plan and timeline views survive a reload, a shared URL and the back
button. Keep the REST API, Huma, the session model and the single Go binary.

This is option 1 from the Inertia assessment: dynamic route imports, a
server-stamped bootstrap JSON script, URL-as-state, and an `html/template`
shell. It does not adopt Inertia or add server-rendered page props.

## Non-goals

- No Inertia, no Laravel Go, no SSR.
- No changes to `/api/v1` operations, OpenAPI generation or Huma handlers.
- No new state library. No router rewrite beyond query-string support.
- No change to the CLI, MCP or the Flutter contract.

## Baseline

Record these before the first change:

```sh
pnpm --dir web build
ls -lh web/dist/assets/*.js web/dist/assets/*.css
```

Known baseline from the assessment:

- one JS bundle of about 622.5 KB and one CSS file of about 135.7 KB;
- `App.svelte` statically imports 18 routes and 17 page components;
- `main.ts` eagerly imports 14 Web Awesome component modules;
- `chart.js` (about 200 KB) is imported only by `MyHours.svelte` but ships in
  the single bundle;
- `GET /api/v1/me` is a second round trip after the shell;
- the shell is patched with `bytes.Replace` in `web/handler.go`;
- Reports, MyHours, Plan and Timeline keep their view state in component state.

`just check` must be green before work starts.

## Workstream A: template shell and bootstrap

One worker owns A. It touches Go and the client bootstrap. It must finish
before B starts because B changes `App.svelte`.

### A1. Bootstrap payload

Add a bootstrap struct in `internal/httpapi` (new file
`internal/httpapi/bootstrap.go`):

```go
type Bootstrap struct {
    SessionLoaded bool          `json:"session_loaded"`
    User          *MeResponse   `json:"user"`
    Hosted        bool          `json:"hosted"`
    Workspace     string        `json:"workspace,omitempty"`
    Demo          []demo.Account `json:"demo,omitempty"`
    Legal         bool          `json:"legal"`
}
```

Build it per request from the same data the page already has:

- `Hosted`: true for `web.HostedHandler`, false for `web.Handler`.
- `Workspace`: the slug that the root handler resolved. Add a
  `WithWorkspaceSlug` context helper in `internal/httpapi` and set it in the
  `/w/` branch of the root handler next to `WithWorkspaceID`.
- `Demo`: `demo.Accounts()` when `deps.Demo` is set.
- `Legal`: `deps.LegalDir != ""`.
- `SessionLoaded`: true when this server rendered the shell. The Vite dev
  server sets it to false so the client still calls `/api/v1/me`.
- `User`: if a session cookie is present, call the existing
  `authenticateSession` and `buildMeResponse`. Do not add a second session
  decoder. If the session workspace differs from the slug workspace, set
  `User` to nil and log a warning. This closes the tenancy hole where
  `/w/other/timeline` with a session for `ws1` renders `ws1` data. A page must
  fail closed.

The bootstrap must be valid JSON for any user name or email. `json.Marshal`
escapes `<`, `>`, `&` by default. Do not disable that escaping.

### A2. Serve the shell with html/template

`web/index.html` becomes the single source for both Vite and Go:

- Replace the canonical, `og:url` and `og:image` origin with `{{.Origin}}`.
- Replace the injected `tstamps-hosted`, `tstamps-demo` and `tstamps-legal`
  meta tags with `{{.Head}}`.
- Add
  `<script type="application/json" id="tstamps-bootstrap">{{.Bootstrap}}</script>`
  before `</body>`.
- Keep the SEO meta, JSON-LD, `<noscript>` block and `#app` mount point.

`web/handler.go`:

- Parse `index.html` with `html/template` once, not on every request.
- Execute it with:
  - `Origin`: `requestOrigin(r)`
  - `Head`: escaped meta tags for hosted/demo/legal
  - `Bootstrap`: `template.JS` from the per-request bootstrap function
- Keep the existing `Cache-Control: no-store`, `X-Robots-Tag` and asset
  caching behavior.
- If the bootstrap function fails, inject
  `{"session_loaded":false,"hosted":<hosted>}` so the client falls back to
  `/api/v1/me`. Log the failure.
- Add `Bootstrap func(*http.Request) ([]byte, error)` to `web.Options`.
  `httpapi` passes a closure; `web` must not import `httpapi`.
- `web.Handler()` becomes variadic (`opts ...Options`) so existing callers keep
  working.

`web/vite.config.ts`:

- In `transformIndexHtml`, when `command === 'serve'`, replace `{{.Origin}}`
  with `http://localhost:5173`, `{{.Head}}` with the hosted marker, and
  `{{.Bootstrap}}` with
  `{"session_loaded":false,"hosted":true,"user":null}`.
- In build, leave the actions in place. Verify that
  `web/dist/index.html` still contains `{{.Origin}}` and `{{.Bootstrap}}`
  after `vite build`; if Vite rewrites them, use a separate
  `web/shell.html.tmpl` embedded by Go and keep `index.html` as the Vite
  entry, with a test that the two stay in sync.

### A3. Client bootstrap

Add `web/src/lib/bootstrap.ts`:

```ts
export type Bootstrap = {
  session_loaded: boolean
  user: Me | null
  hosted: boolean
  workspace?: string
  demo?: { email: string; password: string; name?: string }[]
  legal?: boolean
}

export function readBootstrap(): Bootstrap | null
```

- Parse `script#tstamps-bootstrap` once. Return null when the script is
  missing or invalid.
- `session.svelte.ts` initializes `user` from the bootstrap and exposes
  `loaded`. `load()` returns early when `session_loaded` is true. Keep the
  current `GET /api/v1/me` path for the dev fallback and for anonymous
  sessions.
- `router.svelte.ts` reads `hosted` from the bootstrap first, then the meta
  tag, then the `/w/` base.
- `demo.ts` reads accounts from the bootstrap first, then the meta tag.
- `LegalLinks.svelte` reads `legal` from the bootstrap first, then the meta
  tag.
- Do not remove the meta tags yet. They are the fallback for an old server
  and for tests.

### A4. Tests for A

- `web/route_test.go`: the shell contains the bootstrap script, the origin
  replaces canonical/OG URLs, the bootstrap JSON is escaped, and `/docs` and
  asset caching behavior is unchanged.
- `internal/httpapi/bootstrap_test.go`: anonymous, signed-in, and
  session/workspace mismatch cases. Reuse the test helpers in
  `internal/httpapi/server_test.go`.
- `web/src/lib/bootstrap.test.ts`: valid JSON, missing script, invalid JSON.
- Run `gofmt`, `go test ./...`, `pnpm --dir web check`,
  `pnpm --dir web test`.

## Workstream B: route splitting and Web Awesome

One worker owns B. Start only after A is committed or at least green.

### B1. Dynamic route imports

`web/src/App.svelte`:

- Keep `Home.svelte` static: it is the public landing page and the first
  paint there matters.
- Replace every other static page import with
  `() => import('./pages/Name.svelte')`.
- Add a `Page` state and a loader with a monotonically increasing request id,
  so a fast second click cannot render the first page's component.
- Render a small loading state while the chunk loads, and an error state with
  a retry button if the import rejects.
- Keep the existing route table, the hosted-root branching, the `allowed`
  allow list and the password/role redirects unchanged.
- Keep `NotFound` as the fallback.

### B2. Web Awesome imports

Remove page-specific imports from `main.ts`. Keep:

- `@awesome.me/webawesome/dist/styles/webawesome.css`
- `icon/icon.js`, `registerIconLibrary` and the default icon library; the
  shell and Home use icons on first paint.

Add the import to the component that renders the tag:

- `lib/ui/Button.svelte`: `button/button.js`
- `lib/ui/Input.svelte`: `input/input.js`, `checkbox/checkbox.js`
- `lib/ui/Select.svelte`: `select/select.js`, `option/option.js`
- `lib/ui/Textarea.svelte`: `textarea/textarea.js`
- `lib/ReportTable.svelte`: `scroller/scroller.js`
- `App.svelte`: `toast/toast.js`
- `Home.svelte`: `page/page.js`, `button/button.js` (it uses `<wa-button>`
  directly), and `icon/icon.js` is already in the main chunk
- `Timeline.svelte`: `callout/callout.js`, `dialog/dialog.js`,
  `option/option.js`
- `WorkspaceSelect.svelte`: `callout/callout.js`
- `AdminProjects.svelte`, `AdminTeams.svelte`, `AdminUsers.svelte`,
  `AdminEntries.svelte`, `Tokens.svelte`, `Vacations.svelte`, `Plan.svelte`,
  `MyHours.svelte`, `Reports.svelte`: add `scroller/scroller.js`,
  `option/option.js`, `checkbox/checkbox.js` only where the file uses the
  tag. Remove imports that no file uses (`badge`, `tag` if unused).

The route loader awaits the chunk before setting `Page`, so the custom
elements are registered before the page renders.

### B3. Bundle check

- Enable `build.manifest = true` in `web/vite.config.ts`.
- Add `web/scripts/check-bundle.mjs`. It reads
  `web/dist/.vite/manifest.json`, finds the entry for `src/main.ts`, and
  asserts:
  - no static import `src` contains `pages/` or `chart.js`;
  - at least 10 route chunks are reachable through `dynamicImports`;
  - `MyHours` and `chart.js` are in a dynamic chunk.
- Change the `build` script in `web/package.json` to
  `vite build && node scripts/check-bundle.mjs`.
- Run `pnpm --dir web build` and record the new sizes in the commit message.

### B4. Tests for B

- Existing `pnpm --dir web check` and `pnpm --dir web test`.
- `pnpm --dir web build` must pass the bundle check.
- Add a unit test only if a pure helper is extracted; the loader itself is
  covered by the browser smoke test.

## Workstream C1: router query support, Reports and MyHours

One worker owns C1. Start after B.

### C1.1 Router query API

`web/src/lib/router.svelte.ts`:

- Parse a `?query` in `navigate(to)`. Today a query in `to` becomes part of
  `path`; fix that.
- Expose `query(): URLSearchParams`.
- Add
  `setQuery(updates: Record<string, string | number | null | undefined>, options?: { replace?: boolean })`.
  It merges with the current query, drops null/undefined/empty values, builds
  the path with the query, and defaults to `replace: true`.
- Keep `href()` and the `/w/{slug}` base behavior. `href('/reports?x=1')`
  must keep the base.
- Extract pure helpers (`buildURL`, `mergeQuery`, `split`) into
  `web/src/lib/router-url.ts` and test them. Do not test `location` in Node.

### C1.2 Reports

`web/src/pages/Reports.svelte`:

- On mount, read `preset`, `from`, `to`, `by`, `team` from `router.query()`.
  Validate them against the existing types and date format. Invalid values
  fall back to the current defaults and normalize the URL.
- On every filter change, call `router.setQuery(...)` with `replace: true`.
  Do not push a history entry per keystroke.
- Keep `load()` and `csvHref` behavior. The CSV link must include the current
  filters.
- Add an effect that re-reads the query when `router.search` changes (back and
  forward). Guard against the loop by remembering the last applied query
  string.

`web/src/pages/MyHours.svelte`:

- Same treatment for `preset`, `from`, `to` and `by`. There is no team filter.
- The user is always the session user; do not put a user id in the URL.

### C1.3 Tests for C1

- `web/src/lib/router-url.test.ts`: base prefix, query merge, empty values.
- Playwright:
  - open `/w/<slug>/reports?preset=last-week&by=week`, assert the controls;
  - reload, assert the same view;
  - change a filter, assert the URL changed and no extra history entry is
    added (use `replace`);
  - open `/w/<slug>/my-hours?preset=last-month`, assert the controls.

## Workstream C2: Plan and Timeline URL state

One worker owns C2. Start after C1 because it uses the new router API.

### C2.1 Plan

`web/src/pages/Plan.svelte`:

- Read `period`, `day` and `view` from the query on mount. Validate:
  `period` in `month|week|quarter`, `day` is `YYYY-MM-DD`, `view` in
  `person|project`.
- Default to the current values when the query is missing or invalid.
- `choosePeriod`, `jumpMonth`, the date input and the person/project toggle
  call `router.setQuery(...)` with `replace: true`.
- Keep `load()` behavior. A query-driven period/day change must trigger one
  load, not two.
- An effect re-reads the query on `router.search` change, with the same
  last-applied guard as Reports.

### C2.2 Timeline

`web/src/pages/Timeline.svelte`:

- Read `day` from the query on mount. Validate `YYYY-MM-DD`. Default to
  `localDate(tz, Date.now())`.
- `shiftDay` and `goToday` call `router.setQuery({ day }, { replace: true })`.
- On mount, if the query has no day, write the default day with
  `replace: true` so the URL is shareable.
- Do not put the selected entry, drag state, lane order or scroll position in
  the URL. Lane order stays in `localStorage`.
- An effect re-reads `day` when `router.search` changes, with the same guard.
  A URL-driven day change must trigger one load through the existing `day`
  effect.

### C2.3 Tests for C2

- Playwright:
  - open `/w/<slug>/plan?period=week&view=project&day=<date>`, assert the
    week/project view and the date;
  - change the period, assert the URL and the board;
  - open `/w/<slug>/timeline?day=<date>`, assert the date label;
  - click the next-day button, assert the URL and the label;
  - reload and assert the same day.

## Workstream D: verification

One reviewer runs after all writers. It is read-only and reports findings.

- `just check`
- `just build`
- `pnpm --dir web e2e`
- `git diff --stat` and a review of every changed file.
- Check the acceptance criteria below.

The parent fixes reviewer findings, then runs the full gate again.

## Acceptance criteria

1. `just check` passes.
2. `just build` passes. The initial JS bundle is smaller than the baseline,
   at least 10 page chunks exist, and `chart.js` is not in the initial bundle.
3. A signed-in first load does not call `GET /api/v1/me` when the bootstrap
   says `session_loaded: true`. Anonymous and dev fallback still work.
4. Reports and MyHours filters, Plan period/day/view and Timeline day survive
   a reload, a copied URL and back/forward.
5. Existing e2e tests pass, and the new URL-state tests pass.
6. No CSP regression, no `Cache-Control` regression, `/docs` unchanged.
7. `web/route_test.go` covers bootstrap injection, origin rewriting and
   escaping.

## Risks and mitigations

- `html/template` parsing the Vite-built `index.html`: verify the actions
  survive `vite build`; fall back to a separate embedded template if they do
  not.
- The bootstrap is a second copy of `/me`: reuse `authenticateSession` and
  `buildMeResponse`, and keep `/me` as the fallback. Test the mismatch case.
- The shell handler runs outside `withAuth`: do not apply CSRF or scope checks
  there. The bootstrap is read-only and only reads the session.
- Dynamic imports: await the module before rendering, so Web Awesome elements
  are defined before the page appears. Show an error and retry on a failed
  chunk.
- URL state: use `replace` for filter changes, and guard the query effect to
  avoid loops. Do not put high-frequency drag state in the URL.
- `just check` runs `pnpm --dir web check`, which regenerates the API types.
  Do not edit `schema.d.ts` by hand.

## Lane order

1. A: template shell and bootstrap.
2. B: route splitting and Web Awesome.
3. C1: router query, Reports and MyHours.
4. C2: Plan and Timeline.
5. D: review and full gate.

One writer in the repository at a time. Each lane starts only after the
previous lane's checks are green.

## Result

Implemented on 2026-12-03.

- `just check` passes when the pre-existing untracked `agents/` scratch tree is
  moved out of Go's package walk. With `agents/` in place, `go vet ./...` fails
  in `agents/v01/scratch` (`undefined: setupTestServer`) before any project
  check runs. The tree was left untouched.
- `just build` passes. Initial JS is about 268 kB (the baseline was about
  669 kB), 18 page chunks load on demand, and chart.js is only in the MyHours
  chunk.
- Unit tests: 129 pass. Playwright: 22 pass.
- Review fixes: the Vite manifest is not served, the bootstrap takes the
  hosted flag, a signed-in root page does not log a tenancy warning, impossible
  report dates fall back, the dist template actions are checked, and the plan
  date field cannot feed an empty day to `planRange`.
