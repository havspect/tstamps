import { describe, expect, it } from 'vitest'
import { currentWeek, formatDuration, isCalendarDay } from './format'

describe('formatDuration', () => {
  it('rounds to the minute', () => {
    expect(formatDuration(0)).toBe('0m')
    expect(formatDuration(29)).toBe('0m')
    expect(formatDuration(90)).toBe('2m')
  })

  it('splits hours and minutes', () => {
    expect(formatDuration(300)).toBe('5m')
    expect(formatDuration(3600)).toBe('1h 0m')
    expect(formatDuration(27000)).toBe('7h 30m')
  })
})

describe('isCalendarDay', () => {
  it('accepts a real calendar date', () => {
    expect(isCalendarDay('2026-01-07')).toBe(true)
    expect(isCalendarDay('2024-02-29')).toBe(true)
  })

  it('rejects a date that is written right but does not exist', () => {
    expect(isCalendarDay('2026-02-31')).toBe(false)
    expect(isCalendarDay('2026-13-01')).toBe(false)
    expect(isCalendarDay('2025-02-29')).toBe(false)
  })

  it('rejects another format and a missing value', () => {
    expect(isCalendarDay(null)).toBe(false)
    expect(isCalendarDay('')).toBe(false)
    expect(isCalendarDay('2026-1-7')).toBe(false)
    expect(isCalendarDay('2026-01-07T00:00')).toBe(false)
  })
})

describe('currentWeek', () => {
  it('starts on Monday and ends the next Monday', () => {
    // Friday 23 October 2026.
    const week = currentWeek('UTC', new Date('2026-10-23T12:00:00Z'))
    expect(week).toEqual({ from: '2026-10-19', to: '2026-10-26' })
  })

  it('uses the given timezone, not the machine zone', () => {
    // Sunday 22:30 UTC is already Monday in Tokyo.
    const week = currentWeek('Asia/Tokyo', new Date('2026-10-25T22:30:00Z'))
    expect(week).toEqual({ from: '2026-10-26', to: '2026-11-02' })
  })
})
