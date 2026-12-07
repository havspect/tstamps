import { describe, expect, it } from 'vitest'
import { buildURL, mergeQuery, safeNext, split, splitTarget } from './router-url'

describe('split', () => {
  it('leaves a plain path without a base', () => {
    expect(split('/reports')).toEqual({ base: '', path: '/reports' })
  })

  it('separates the workspace base from the path below it', () => {
    expect(split('/w/example.com/reports')).toEqual({ base: '/w/example.com', path: '/reports' })
  })

  it('gives a bare workspace URL the root path', () => {
    expect(split('/w/example.com')).toEqual({ base: '/w/example.com', path: '/' })
  })
})

describe('splitTarget', () => {
  it('keeps a query out of the path', () => {
    expect(splitTarget('/reports?preset=last-week')).toEqual({
      path: '/reports',
      search: '?preset=last-week',
    })
  })

  it('adds the leading slash of a relative target', () => {
    expect(splitTarget('my-hours')).toEqual({ path: '/my-hours', search: '' })
  })

  it('drops a trailing slash and an empty query', () => {
    expect(splitTarget('/reports/')).toEqual({ path: '/reports', search: '' })
    expect(splitTarget('/reports?')).toEqual({ path: '/reports', search: '' })
  })
})

describe('mergeQuery', () => {
  it('keeps the filters that are not updated', () => {
    const next = mergeQuery('?preset=last-week&by=day', { by: 'week' })

    expect(next.get('preset')).toBe('last-week')
    expect(next.get('by')).toBe('week')
  })

  it('drops null, undefined and empty values so the URL carries live filters only', () => {
    const next = mergeQuery('?preset=last-week&team=3&from=2026-01-01', {
      team: '',
      from: null,
      to: undefined,
    })

    expect(next.toString()).toBe('preset=last-week')
  })

  it('writes numbers as strings', () => {
    expect(mergeQuery('', { team: 7 }).toString()).toBe('team=7')
  })
})

describe('buildURL', () => {
  it('keeps the workspace base in front of the path', () => {
    expect(buildURL('/w/example.com', '/reports', '?by=week')).toBe('/w/example.com/reports?by=week')
  })

  it('leaves the question mark out when there is no query', () => {
    expect(buildURL('/w/example.com', '/reports', '')).toBe('/w/example.com/reports')
    expect(buildURL('', '/', new URLSearchParams())).toBe('/')
  })

  it('accepts a query with or without its question mark', () => {
    expect(buildURL('', '/reports', 'preset=last-week')).toBe('/reports?preset=last-week')
    expect(buildURL('', '/reports', '?preset=last-week')).toBe('/reports?preset=last-week')
  })
})

describe('safeNext', () => {
  it('returns workspace-relative paths with their query string intact', () => {
    expect(safeNext('?next=%2Foauth%2Fauthorize%3Fclient_id%3Dabc%26state%3D123')).toBe(
      '/oauth/authorize?client_id=abc&state=123',
    )
  })

  it('falls back to /timeline when next is missing or empty', () => {
    expect(safeNext('')).toBe('/timeline')
    expect(safeNext('?next=')).toBe('/timeline')
  })

  it('rejects off-origin, protocol-relative, and non-rooted paths', () => {
    expect(safeNext('?next=https%3A%2F%2Fevil.example%2Foauth')).toBe('/timeline')
    expect(safeNext('?next=%2F%2Fevil.example%2Foauth')).toBe('/timeline')
    expect(safeNext('?next=oauth%2Fauthorize')).toBe('/timeline')
  })
})
