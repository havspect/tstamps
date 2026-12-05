import type { DemoAccount } from './demo'
import type { Me } from './session.svelte'

// The Go shell stamps this payload into script#tstamps-bootstrap before the SPA
// starts, so a signed-in first load needs no round trip to /api/v1/me. The Vite
// dev server fills the same script with session_loaded: false, and an old server
// has no script at all: both fall back to /api/v1/me and the meta tags.
export type Bootstrap = {
  session_loaded: boolean
  user: Me | null
  hosted: boolean
  workspace?: string
  demo?: DemoAccount[]
  legal?: boolean
}

// parseBootstrap reads the JSON text of the shell script. Anything that is not a
// bootstrap object is nothing, so callers keep their fallbacks.
export function parseBootstrap(content: string | null | undefined): Bootstrap | null {
  if (!content) return null
  try {
    const parsed: unknown = JSON.parse(content)
    if (typeof parsed !== 'object' || parsed === null || Array.isArray(parsed)) return null
    const bootstrap = parsed as Bootstrap
    if (typeof bootstrap.session_loaded !== 'boolean') return null
    return bootstrap
  } catch {
    return null
  }
}

let cached: Bootstrap | null | undefined

// readBootstrap parses the shell script once and shares the result with the
// session, the router, the demo accounts and the legal links.
export function readBootstrap(): Bootstrap | null {
  if (cached !== undefined) return cached
  cached = null
  if (typeof document !== 'undefined') {
    const script = document.querySelector<HTMLScriptElement>('script#tstamps-bootstrap')
    cached = parseBootstrap(script?.textContent)
  }
  return cached
}
