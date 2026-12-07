// Pure URL helpers for the history router. Keeping them out of the router
// module lets the parsing rules be tested without a browser location.

export type QueryValues = Record<string, string | number | null | undefined>

// split separates a hosted workspace base from the application path below it.
// A /w/{slug} URL carries its workspace in the prefix, so a link below it stays
// inside the workspace.
export function split(pathname: string): { base: string; path: string } {
  const match = /^\/w\/([^/]+)(\/.*)?$/.exec(pathname)
  if (!match) return { base: '', path: pathname }
  return { base: `/w/${match[1]}`, path: match[2] ?? '/' }
}

// splitTarget separates a navigation target into its path and its query, so a
// "?filter" in a link never becomes part of the path. The path is absolute and
// without a trailing slash; a target without a query clears the current one.
export function splitTarget(to: string): { path: string; search: string } {
  const index = to.indexOf('?')
  const rawPath = index === -1 ? to : to.slice(0, index)
  const rawQuery = index === -1 ? '' : to.slice(index + 1)
  const query = new URLSearchParams(rawQuery).toString()
  const path = (rawPath.startsWith('/') ? rawPath : `/${rawPath}`).replace(/\/+$/, '') || '/'
  return { path, search: query ? `?${query}` : '' }
}

// mergeQuery applies updates on top of the current query. A null, undefined or
// empty value drops the key, so the URL only carries filters that are in use.
export function mergeQuery(current: URLSearchParams | string, updates: QueryValues): URLSearchParams {
  const next = new URLSearchParams(current)
  for (const [key, value] of Object.entries(updates)) {
    if (value === null || value === undefined || value === '') next.delete(key)
    else next.set(key, String(value))
  }
  return next
}

// buildURL joins the workspace base, the application path and a query. An empty
// query leaves no trailing "?" behind.
export function buildURL(base: string, path: string, query: URLSearchParams | string = ''): string {
  const raw = typeof query === 'string' ? query : query.toString()
  const search = raw === '' || raw === '?' ? '' : raw.startsWith('?') ? raw : `?${raw}`
  return `${base}${path}${search}`
}

// safeNext reads the post-login destination from a query string. Only
// workspace-relative paths are accepted so login never redirects off-origin.
export function safeNext(search: string, fallback = '/timeline'): string {
  const next = new URLSearchParams(search).get('next')
  if (next && next.startsWith('/') && !next.startsWith('//')) {
    return next
  }
  return fallback
}
