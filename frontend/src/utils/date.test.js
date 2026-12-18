import { describe, it, expect } from 'vitest'
import { formatDate, isoDay, shiftDay, previousMonth } from './date.js'

describe('date helpers', () => {
  it('formats in the given locale', () => {
    expect(formatDate('2026-11-01T23:30:00Z', 'en')).toBe('Nov 1, 2026')
    expect(formatDate('2026-11-01T23:30:00Z', 'de')).toBe('01.11.2026')
  })
  it('shifts across month ends', () => {
    expect(shiftDay('2026-11-24', -30)).toBe('2026-10-25')
    expect(shiftDay('2026-11-30', 1)).toBe('2026-12-01')
    expect(isoDay(new Date('2026-11-24T23:59:00Z'))).toBe('2026-11-24')
  })
  it('names the previous month in UTC, across the year end', () => {
    expect(previousMonth(new Date('2026-11-24T10:00:00Z'))).toBe('2026-10')
    expect(previousMonth(new Date('2026-01-01T00:30:00Z'))).toBe('2025-12')
    expect(previousMonth(new Date('2026-03-31T23:59:00Z'))).toBe('2026-02')
  })
})
