import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

const { get, post } = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn() }))

vi.mock('./api', async (importOriginal) => {
  const actual = await importOriginal<typeof import('./api')>()
  return { ...actual, api: { ...actual.api, GET: get, POST: post } }
})

import { session } from './session.svelte'
import type { Me } from './session.svelte'

const me = {
  id: 1,
  email: 'ada@example.com',
  name: 'Ada Lovelace',
  timezone: 'UTC',
  weekly_hours: 40,
  is_admin: false,
  must_change_password: false,
  memberships: [],
}

beforeEach(() => {
  post.mockReset()
})

afterEach(() => {
  get.mockReset()
  vi.unstubAllGlobals()
})

describe('session.logout', () => {
  it('clears the user when the server ends the session', async () => {
    post.mockResolvedValueOnce({ data: me, response: new Response(null, { status: 200 }) })
    await session.login('ada@example.com', 'secret123')
    post.mockResolvedValueOnce({ response: new Response(null, { status: 204 }) })

    await session.logout()

    expect(post).toHaveBeenLastCalledWith('/api/v1/auth/logout')
    expect(session.user).toBeNull()
  })

  it('keeps the user when the server fails to end the session', async () => {
    post.mockResolvedValueOnce({ data: me, response: new Response(null, { status: 200 }) })
    await session.login('ada@example.com', 'secret123')
    post.mockResolvedValueOnce({
      error: { type: 'urn:tstamps:error:internal', detail: 'internal error' },
      response: new Response(null, { status: 500 }),
    })

    await expect(session.logout()).rejects.toThrow('internal error')
    expect(session.user).toEqual(me)
  })

  it('clears the user when the session already ended', async () => {
    post.mockResolvedValueOnce({ data: me, response: new Response(null, { status: 200 }) })
    await session.login('ada@example.com', 'secret123')
    post.mockResolvedValueOnce({
      error: { type: 'urn:tstamps:error:unauthorized', detail: 'authentication required' },
      response: new Response(null, { status: 401 }),
    })

    await session.logout()

    expect(session.user).toBeNull()
  })
})

const payload = {
  session_loaded: true,
  user: { ...me, name: 'Ada Lovelace', is_admin: true },
  hosted: true,
  workspace: 'acme',
}

// importSession loads the module against a shell that stamped the given script,
// so each case starts from an unfetched session.
async function importSession(script: string | null) {
  vi.stubGlobal('document', {
    querySelector: (selector: string) =>
      selector === 'script#tstamps-bootstrap' && script !== null ? { textContent: script } : null,
  })
  vi.resetModules()
  return import('./session.svelte')
}

describe('session bootstrap', () => {
  it('takes the user from the shell without asking /api/v1/me', async () => {
    const { session } = await importSession(JSON.stringify(payload))

    expect(session.user?.email).toBe('ada@example.com')
    expect(session.loaded).toBe(true)
    await session.load()
    expect(get).not.toHaveBeenCalled()
  })

  it('asks /api/v1/me when the shell has no session', async () => {
    get.mockResolvedValue({ data: payload.user as Me, response: { status: 200 } })
    const { session } = await importSession(
      JSON.stringify({ ...payload, session_loaded: false, user: null }),
    )

    expect(session.loaded).toBe(false)
    await session.load()
    expect(get).toHaveBeenCalledWith('/api/v1/me')
    expect(session.user?.email).toBe('ada@example.com')
    expect(session.loaded).toBe(true)
  })

  it('asks /api/v1/me again when a later caller refreshes the session', async () => {
    const refreshed = { ...payload.user, name: 'Ada New' }
    get.mockResolvedValue({ data: refreshed, response: { status: 200 } })
    const { session } = await importSession(JSON.stringify(payload))

    await session.load() // answered by the shell
    expect(get).not.toHaveBeenCalled()
    await session.load() // an explicit refresh, such as after a password change
    expect(get).toHaveBeenCalledTimes(1)
    expect(session.user?.name).toBe('Ada New')
  })

  it('forgets a session the server ended, and asks again on the next load', async () => {
    get.mockResolvedValue({ data: null, response: { status: 401 } })
    const { session } = await importSession(JSON.stringify(payload))

    session.expire()
    expect(session.user).toBeNull()
    expect(session.loaded).toBe(true)

    await session.load()
    expect(get).toHaveBeenCalledTimes(1)
    expect(session.user).toBeNull()
  })
})
