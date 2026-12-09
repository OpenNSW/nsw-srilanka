import { Theme } from '@radix-ui/themes'
import { render, screen, within } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { NeedsAttentionCard } from '@/features/admin/components/dashboard/NeedsAttentionCard'

// An agency lists its own cases. isAgencyMode is read once as the card module loads, so this
// case gets a file of its own.
vi.mock('@/features/case/mode', () => ({ isAgencyMode: true }))

// config.js sets this in the app; @/constants reads it as it loads.
vi.hoisted(() => {
  window.__APP_CONFIG__ = { API_BASE_URL: 'http://api.test' }
})

describe('NeedsAttentionCard in an agency', () => {
  afterEach(() => {
    Object.defineProperty(navigator, 'clipboard', { value: undefined, configurable: true })
  })

  it('heads the ID column Case, has no Agency column and opens the case debugger', () => {
    Object.defineProperty(navigator, 'clipboard', { value: { writeText: vi.fn() }, configurable: true })
    render(
      <Theme>
        <MemoryRouter>
          <NeedsAttentionCard
            attention={{
              page: {
                items: [
                  {
                    reason: 'ON_HOLD',
                    caseId: 'case-1',
                    itemId: 't-1',
                    taskId: 't-1',
                    taskName: 'Inspection booking',
                    since: new Date().toISOString(),
                  },
                ],
                total: 1,
                offset: 0,
                limit: 10,
              },
              loading: false,
              error: false,
              isFetching: false,
              fetchedAt: null,
              refetch: vi.fn(),
            }}
            page={0}
            onPageChange={vi.fn()}
            expanded={false}
            onExpandedChange={vi.fn()}
          />
        </MemoryRouter>
      </Theme>,
    )

    const headers = within(screen.getByRole('table'))
      .getAllByRole('columnheader')
      .map((th) => th.textContent)
    expect(headers).toEqual(['Reason', 'Case', 'Task', 'Waiting', 'Action'])
    expect(within(screen.getByRole('table')).getByRole('link', { name: 'Open case-1' }).getAttribute('href')).toBe(
      '/admin/cases/case-1',
    )
    expect(within(screen.getByRole('list')).getByRole('link').textContent).toContain('Inspection booking · <1 min')
    expect(within(screen.getByRole('table')).getByRole('button', { name: 'Copy Case ID' })).toBeTruthy()
  })
})
