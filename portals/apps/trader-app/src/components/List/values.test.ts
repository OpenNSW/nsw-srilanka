import { describe, expect, it } from 'vitest'
import { asText, formatDateValue } from '@/components/List/values'

describe('asText', () => {
  it('returns a string as it is', () => {
    expect(asText('EXPORT')).toBe('EXPORT')
  })

  it('returns a number as its digits, zero included', () => {
    expect(asText(42)).toBe('42')
    expect(asText(0)).toBe('0')
  })

  it('returns nothing for an empty string', () => {
    expect(asText('')).toBeUndefined()
  })

  it('returns nothing for a value that is not a string or a number', () => {
    expect(asText(undefined)).toBeUndefined()
    expect(asText(null)).toBeUndefined()
    expect(asText(true)).toBeUndefined()
    expect(asText({ name: 'x' })).toBeUndefined()
    expect(asText(['x'])).toBeUndefined()
  })
})

describe('formatDateValue', () => {
  it('formats a timestamp as a date and time', () => {
    // Mid-year and midday, so the year holds in every time zone.
    expect(formatDateValue('2026-06-15T12:00:00Z')).toContain('2026')
  })

  it('is a dash when there is no timestamp', () => {
    expect(formatDateValue(undefined)).toBe('-')
    expect(formatDateValue('')).toBe('-')
    expect(formatDateValue(null)).toBe('-')
  })

  it('is a dash when the value is not a date', () => {
    expect(formatDateValue('not a date')).toBe('-')
  })
})
