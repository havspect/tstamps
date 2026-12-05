// A history router small enough to read: path state plus push/replace and the
// back button. A hosted workspace keeps /w/{slug} as a fixed base while the
// application path below it selects a screen. The query holds view state, so a
// filter change replaces the history entry instead of filling the back stack.

import { readBootstrap } from './bootstrap'
import { buildURL, mergeQuery, split, splitTarget, type QueryValues } from './router-url'

function currentPath(): string {
  return location.pathname.replace(/\/+$/, '') || '/'
}

function currentSearch(): string {
  return location.search
}

const initial = split(currentPath())
// The shell bootstrap knows whether the server hosts many workspaces. The meta
// tag is the fallback for a server that predates it, and a /w/{slug} URL implies
// a hosted server either way.
const bootstrap = readBootstrap()
const hosted =
  bootstrap?.hosted ??
  (document.querySelector('meta[name="tstamps-hosted"]') !== null || initial.base !== '')

let base = $state(initial.base)
let path = $state(initial.path)
let search = $state(currentSearch())

// The browser is the source of truth for base, path and query: read them back
// after every history change instead of patching three pieces of state by hand.
function sync(): void {
  const next = split(currentPath())
  base = next.base
  path = next.path
  search = currentSearch()
}

export const router = {
  get hosted(): boolean {
    return hosted
  },
  get base(): string {
    return base
  },
  get path(): string {
    return path
  },
  get search(): string {
    return search
  },
  query(): URLSearchParams {
    return new URLSearchParams(search)
  },
  href(to: string): string {
    const target = splitTarget(to)
    return buildURL(base, target.path, target.search)
  },
  navigate(to: string, options: { replace?: boolean } = {}): void {
    const target = splitTarget(to)
    if (target.path === path && target.search === search) return
    const url = buildURL(base, target.path, target.search)
    if (options.replace) history.replaceState(null, '', url)
    else history.pushState(null, '', url)
    sync()
  },
  // setQuery merges view state into the URL. A filter change replaces the
  // current entry by default, so typing a filter does not fill the back stack.
  setQuery(updates: QueryValues, options: { replace?: boolean } = {}): void {
    const next = mergeQuery(search, updates)
    if (next.toString() === new URLSearchParams(search).toString()) return
    const url = buildURL(base, path, next)
    if (options.replace ?? true) history.replaceState(null, '', url)
    else history.pushState(null, '', url)
    sync()
  },
}

window.addEventListener('popstate', sync)
