import { describe, expect, it, vi } from 'vitest'
import { FROM_DASHBOARD, debuggerBack } from '@/features/admin/debuggerBack'

// config.js sets this in the app; @/constants reads it as it loads.
vi.hoisted(() => {
  window.__APP_CONFIG__ = { API_BASE_URL: 'http://api.test' }
})

describe('debuggerBack', () => {
  it('goes back to the dashboard when the debugger was opened from there', () => {
    expect(debuggerBack(FROM_DASHBOARD)).toEqual({ to: '/admin', label: 'Back to dashboard' })
  })

  it.each([
    ['no state (a pasted or reloaded link)', null],
    ['undefined state', undefined],
    ['some other state', { from: 'elsewhere' }],
    ['a non-object state', 'dashboard'],
  ])('goes back to the search with %s', (_, state) => {
    expect(debuggerBack(state)).toEqual({ to: '/admin/search', label: 'Back to search' })
  })
})
