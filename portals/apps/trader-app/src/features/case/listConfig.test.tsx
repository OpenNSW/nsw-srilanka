import { Theme } from '@radix-ui/themes'
import { render, screen, within } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { ListScreen } from '@/features/case/list/ListScreen'
import { caseList } from '@/features/case/listConfig'
import { getCases } from '@/features/case/service'
import type { CaseListResult } from '@/features/case/types'

// config.js sets this in the app; @/constants reads it as it loads.
vi.hoisted(() => {
  window.__APP_CONFIG__ = { API_BASE_URL: 'http://api.test' }
})

vi.mock('@/features/case/service', () => ({ getCases: vi.fn() }))
// The keys are the text: what each test checks is which message shows, not its wording.
vi.mock('react-i18next', async (importOriginal) => ({
  ...(await importOriginal<typeof import('react-i18next')>()),
  useTranslation: () => ({ t: (key: string) => key }),
}))

const mockGetCases = vi.mocked(getCases)

const onePage: CaseListResult = {
  items: [
    {
      id: 'CS-1',
      name: 'Case CS-1',
      state: 'IN_PROGRESS',
      createdAt: '2026-01-01T00:00:00Z',
      updatedAt: '2026-01-01T00:00:00Z',
    },
  ],
  total: 1,
  offset: 0,
  limit: 50,
}

function renderList() {
  render(
    <Theme>
      <MemoryRouter>
        <ListScreen config={caseList} />
      </MemoryRouter>
    </Theme>,
  )
}

describe('caseList', () => {
  afterEach(() => {
    mockGetCases.mockReset()
  })

  it('shows the name, state and creation time of each case, opening it', async () => {
    mockGetCases.mockResolvedValue(onePage)
    renderList()
    await screen.findAllByText('Case CS-1')

    const table = screen.getByRole('table')
    expect(
      within(table)
        .getAllByRole('columnheader')
        .map((cell) => cell.textContent),
    ).toEqual(['cases.list.table.id', 'cases.list.table.state', 'cases.list.table.created'])
    expect(
      within(table)
        .getByRole('link', { name: /Case CS-1/ })
        .getAttribute('href'),
    ).toBe('/consignments/CS-1')
  })

  it('has no search box, state filter or create button', async () => {
    mockGetCases.mockResolvedValue(onePage)
    renderList()
    await screen.findAllByText('Case CS-1')

    expect(screen.queryByRole('textbox')).toBeNull()
    expect(screen.queryByRole('combobox')).toBeNull()
    expect(screen.queryByRole('button', { name: /create/i })).toBeNull()
  })

  it('asks the cases API for the page', async () => {
    mockGetCases.mockResolvedValue(onePage)
    const signal = new AbortController().signal

    await caseList.fetchPage({ offset: 50, limit: 50 }, signal)

    expect(mockGetCases).toHaveBeenCalledWith(50, 50, signal)
  })
})
