import { describe, expect, it } from 'vitest'
import { formatAge, formatClock, shortId, startOfLocalDay } from '@/features/admin/components/dashboard/format'

const NOW = new Date('2026-11-30T10:42:00Z')

function ago(ms: number): string {
  return new Date(NOW.getTime() - ms).toISOString()
}

const MINUTE = 60_000
const HOUR = 60 * MINUTE
const DAY = 24 * HOUR

describe('formatAge', () => {
  it.each([
    [0, '<1 min'],
    [59_999, '<1 min'],
    [MINUTE, '1 min'],
    [12 * MINUTE + 30_000, '12 min'],
    [HOUR, '1h'],
    [18 * HOUR + 59 * MINUTE, '18h'],
    [DAY, '1d'],
    [DAY + 9 * HOUR, '1d 9h'],
    [2 * DAY + 4 * HOUR + 30 * MINUTE, '2d 4h'],
  ])('shows a wait of %d ms as %s', (elapsed, expected) => {
    expect(formatAge(ago(elapsed), NOW)).toBe(expected)
  })

  it('counts a time in the future as no wait', () => {
    expect(formatAge(ago(-5 * MINUTE), NOW)).toBe('<1 min')
  })

  it('shows an invalid time as a dash', () => {
    expect(formatAge('not a time', NOW)).toBe('-')
  })
})

describe('startOfLocalDay', () => {
  it("is local midnight of the date's day", () => {
    const start = startOfLocalDay(new Date(2026, 10, 30, 15, 20, 5, 7))
    expect(start).toEqual(new Date(2026, 10, 30, 0, 0, 0, 0))
  })
})

describe('formatClock', () => {
  const date = new Date(2026, 10, 30, 9, 5, 42)

  it("shows the hours and minutes in the browser's locale", () => {
    expect(formatClock(date)).toBe(date.toLocaleTimeString(undefined, { hour: '2-digit', minute: '2-digit' }))
  })

  it('pads the hour and minute, and leaves out the seconds', () => {
    expect(formatClock(date)).toMatch(/\b09[:.]05\b/)
    expect(formatClock(date)).not.toContain('42')
  })
})

describe('shortId', () => {
  it('cuts a long ID to its first 8 and last 4 characters', () => {
    expect(shortId('0b6f3c2e-9a41-4c7d-b2e8-5d0c6a1f1f34')).toBe('0b6f3c2e…1f34')
  })

  it('leaves a short ID whole', () => {
    expect(shortId('case-123')).toBe('case-123')
  })
})
