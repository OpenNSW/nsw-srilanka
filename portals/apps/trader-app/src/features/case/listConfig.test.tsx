import { Theme } from '@radix-ui/themes'
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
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

  it('has a search box and a state filter, but no create button', async () => {
    mockGetCases.mockResolvedValue(onePage)
    renderList()
    await screen.findAllByText('Case CS-1')

    expect(screen.getByPlaceholderText('cases.list.searchPlaceholder')).toBeTruthy()
    expect(screen.getByRole('combobox')).toBeTruthy()
    expect(screen.queryByRole('button', { name: /create/i })).toBeNull()
  })

  it('searches and filters by state from the first page', async () => {
    mockGetCases.mockResolvedValue(onePage)
    renderList()
    await screen.findAllByText('Case CS-1')

    fireEvent.change(screen.getByPlaceholderText('cases.list.searchPlaceholder'), { target: { value: 'adam' } })
    await waitFor(() =>
      expect(mockGetCases).toHaveBeenLastCalledWith(
        { offset: 0, limit: 50, q: 'adam', state: undefined },
        expect.any(AbortSignal),
      ),
    )

    fireEvent.keyDown(screen.getByRole('combobox'), { key: 'Enter' })
    fireEvent.keyDown(await screen.findByRole('option', { name: 'common.stateFilter.finished' }), { key: 'Enter' })
    await waitFor(() =>
      expect(mockGetCases).toHaveBeenLastCalledWith(
        { offset: 0, limit: 50, q: 'adam', state: 'FINISHED' },
        expect.any(AbortSignal),
      ),
    )
  })

  it('says when no case matches the search', async () => {
    mockGetCases.mockResolvedValue({ items: [], total: 0, offset: 0, limit: 50 })
    renderList()
    expect(await screen.findByText('cases.list.empty')).toBeTruthy()

    fireEvent.change(screen.getByPlaceholderText('cases.list.searchPlaceholder'), { target: { value: 'adam' } })

    expect(await screen.findByText('cases.list.emptyFiltered')).toBeTruthy()
  })
})
