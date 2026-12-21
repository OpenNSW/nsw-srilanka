import { describe, expect, it } from 'vitest'
import { humanizeStatus } from './formatStatus'

describe('humanizeStatus', () => {
  it('turns SCREAMING_SNAKE_CASE into title case with spaces', () => {
    expect(humanizeStatus('PENDING_USER')).toBe('Pending User')
    expect(humanizeStatus('AWAITING_REVIEW')).toBe('Awaiting Review')
  })

  it('capitalizes a single word', () => {
    expect(humanizeStatus('COMPLETED')).toBe('Completed')
  })

  it('returns an empty string unchanged', () => {
    expect(humanizeStatus('')).toBe('')
  })
})
