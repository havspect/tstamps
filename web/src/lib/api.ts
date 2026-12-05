import createClient from 'openapi-fetch'
import type { paths } from './api/schema'

// location is absent under Vitest's node environment.
const pathname = typeof location === 'undefined' ? '/' : location.pathname
const workspace = /^\/w\/([^/]+)/.exec(pathname)
export const workspaceBase = workspace ? `/w/${workspace[1]}` : ''

export const api = createClient<paths>({ baseUrl: workspaceBase })

// unauthorizedURN is the one answer that means the session is gone. Other 401s
// carry their own URN: a wrong password on the change-password form, a rejected
// device code. They leave the session alone.
const unauthorizedURN = 'urn:tstamps:error:unauthorized'

let unauthorized: (() => void) | null = null

// watchUnauthorized registers the one listener for an ended session. main.ts
// wires it to the session and the router, which keeps this module free of both
// and leaves no import cycle.
export function watchUnauthorized(handler: (() => void) | null): void {
  unauthorized = handler
}

// checkSession hands a 401 with the unauthorized URN to the registered listener.
// It reads a clone, so the caller still owns the response body. It is exported
// so the client test can drive it without a network round trip.
export async function checkSession(response: Response): Promise<void> {
  if (response.status !== 401 || !unauthorized) return
  const problem = (await response
    .clone()
    .json()
    .catch(() => null)) as Problem | null
  if (problem?.type === unauthorizedURN) unauthorized()
}

// Every response passes the guard; no caller has to remember a 401 branch.
api.use({ onResponse: ({ response }) => checkSession(response) })

// URNs are the stable part of a problem response; detail may be reworded.
const urnMessages: Record<string, string> = {
  'invalid-credentials': 'Email or password is incorrect.',
  'password-change-required': 'Change your password before continuing.',
  'timer-already-running': 'A timer is already running. Stop it first.',
  'entry-overlap': 'Another entry already covers that time on this project.',
  'entry-too-long': 'An entry may not be longer than 24 hours.',
  'last-admin': 'The last active admin cannot be demoted or deactivated.',
  'project-has-entries': 'A project with entries cannot change team.',
  'invalid-input': 'That input is not valid.',
  forbidden: 'You do not have permission for that.',
  'not-found': 'Not found.',
  'rate-limited': 'Too many attempts. Try again later.',
  'invalid-origin': 'The browser origin was rejected. Reload and try again.',
}

type Problem = { type?: string; title?: string; detail?: string }

// problemMessage turns an RFC 9457 body into prose. Detail wins unless it only
// repeats the URN slug ("forbidden"), which explains nothing; the URN map is the
// fallback when a proxy or an old server sends a bare problem.
export function problemMessage(error: unknown, response?: Response): string {
  const problem = (error ?? {}) as Problem
  const urn = problem.type?.replace(/^urn:tstamps:error:/, '')
  if (problem.detail && problem.detail !== urn) return problem.detail
  if (urn && urnMessages[urn]) return urnMessages[urn]
  return problem.title ?? (response ? `Request failed (${response.status}).` : 'Something went wrong.')
}
