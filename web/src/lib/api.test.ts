import { afterEach, describe, expect, it, vi } from 'vitest'
import { checkSession, problemMessage, watchUnauthorized } from './api'

describe('problemMessage', () => {
  it('prefers a detail that says something', () => {
    expect(problemMessage({ type: 'urn:tstamps:error:plan-week-frozen', detail: 'the week has ended' })).toBe(
      'the week has ended',
    )
  })

  it('falls back to the URN sentence when the detail only repeats the slug', () => {
    expect(problemMessage({ type: 'urn:tstamps:error:forbidden', detail: 'forbidden' })).toBe(
      'You do not have permission for that.',
    )
  })

  it('falls back to the title, then to the response status', () => {
    expect(problemMessage({ title: 'Unprocessable Entity' })).toBe('Unprocessable Entity')
    expect(problemMessage(undefined, new Response(null, { status: 500 }))).toBe('Request failed (500).')
    expect(problemMessage(undefined)).toBe('Something went wrong.')
  })
})

// answer401 stands in for the server: a problem document with the given URN.
function answer401(type: string): Response {
  return new Response(JSON.stringify({ type, title: 'Unauthorized', status: 401 }), {
    status: 401,
    headers: { 'content-type': 'application/problem+json' },
  })
}

describe('checkSession', () => {
  afterEach(() => {
    watchUnauthorized(null)
  })

  it('reports a session the server no longer accepts', async () => {
    const handler = vi.fn()
    watchUnauthorized(handler)

    await checkSession(answer401('urn:tstamps:error:unauthorized'))
    expect(handler).toHaveBeenCalledOnce()
  })

  it('leaves the session alone when the 401 names another problem', async () => {
    const handler = vi.fn()
    watchUnauthorized(handler)

    await checkSession(answer401('urn:tstamps:error:invalid-credentials'))
    expect(handler).not.toHaveBeenCalled()
  })

  it('ignores a response that is not a 401', async () => {
    const handler = vi.fn()
    watchUnauthorized(handler)

    await checkSession(new Response('{}', { status: 200 }))
    expect(handler).not.toHaveBeenCalled()
  })

  it('leaves the response body for the caller', async () => {
    watchUnauthorized(vi.fn())
    const response = answer401('urn:tstamps:error:unauthorized')

    await checkSession(response)
    await expect(response.json()).resolves.toMatchObject({ status: 401 })
  })

  it('survives a 401 without a JSON body', async () => {
    const handler = vi.fn()
    watchUnauthorized(handler)

    await expect(checkSession(new Response('not json', { status: 401 }))).resolves.toBeUndefined()
    expect(handler).not.toHaveBeenCalled()
  })
})
