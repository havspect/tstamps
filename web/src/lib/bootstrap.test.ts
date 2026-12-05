import { afterEach, describe, expect, it, vi } from 'vitest'
import { parseBootstrap, readBootstrap } from './bootstrap'

const payload = {
  session_loaded: true,
  user: {
    id: 1,
    email: 'ada@example.com',
    name: 'Ada Lovelace',
    timezone: 'UTC',
    weekly_hours: 40,
    is_admin: true,
    must_change_password: false,
    memberships: [],
  },
  hosted: true,
  workspace: 'acme',
  legal: false,
}

describe('parseBootstrap', () => {
  it('reads the shell payload', () => {
    expect(parseBootstrap(JSON.stringify(payload))).toEqual(payload)
  })

  it('returns nothing without a script', () => {
    expect(parseBootstrap(null)).toBeNull()
    expect(parseBootstrap(undefined)).toBeNull()
    expect(parseBootstrap('')).toBeNull()
  })

  it('returns nothing for invalid JSON or another shape', () => {
    expect(parseBootstrap('not json')).toBeNull()
    expect(parseBootstrap('[]')).toBeNull()
    expect(parseBootstrap('"text"')).toBeNull()
    expect(parseBootstrap('{"hosted":true}')).toBeNull()
  })
})

describe('readBootstrap', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('returns nothing when the shell has no bootstrap script', () => {
    // Node has no document: the same as a page without script#tstamps-bootstrap.
    expect(readBootstrap()).toBeNull()
  })

  it('reads the bootstrap script once', async () => {
    vi.stubGlobal('document', {
      querySelector: (selector: string) =>
        selector === 'script#tstamps-bootstrap' ? { textContent: JSON.stringify(payload) } : null,
    })
    vi.resetModules()
    const fresh = await import('./bootstrap')
    expect(fresh.readBootstrap()).toEqual(payload)
    expect(fresh.readBootstrap()).toEqual(payload)
  })
})
