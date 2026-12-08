import { describe, expect, it } from 'vitest'
import { formatClock, startOfLocalDay } from '@/features/admin/components/dashboard/format'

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
