import { Theme } from '@radix-ui/themes'
import { fireEvent, render, screen, within } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { ListScreen } from '@/components/List'
import { readPointer } from '@/components/List/jsonPointer'
import { caseListView } from '@/features/case/listView'
import { getCases } from '@/features/case/service'
import type { CaseListResult, CaseSummary } from '@/features/case/types'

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

function makeCase(id: string): CaseSummary {
  return {
    id,
    name: `Case ${id}`,
    state: 'IN_PROGRESS',
    createdAt: '2026-06-15T12:00:00Z',
    updatedAt: '2026-06-15T12:00:00Z',
  }
}

function casePage(offset: number, ids: string[]): CaseListResult {
  return { items: ids.map(makeCase), total: 120, offset, limit: 50 }
}

function renderView() {
  render(
    <Theme>
      <MemoryRouter>
        <ListScreen view={caseListView} />
      </MemoryRouter>
    </Theme>,
  )
}

// jsdom applies no CSS, so each item renders both as a card (phones) and as a
// table row (md: up); the tests find an item by its text with the *All queries.
describe('caseListView', () => {
  afterEach(() => {
    mockGetCases.mockReset()
  })

  it('asks for a page of cases', async () => {
    const signal = new AbortController().signal
    const result = casePage(50, ['CS-51'])
    mockGetCases.mockResolvedValue(result)

    await expect(caseListView.fetchPage({ offset: 50, limit: 50, filters: {} }, signal)).resolves.toBe(result)

    expect(mockGetCases).toHaveBeenCalledWith(50, 50, signal)
  })

  it('opens a case on its detail page', () => {
    expect(caseListView.rowHref(makeCase('CS-1'))).toBe('/consignments/CS-1')
  })

  it.each(caseListView.columns)('has a $id column that reads a value from a case', (column) => {
    expect(readPointer(makeCase('CS-1'), column.field)).toBeDefined()
  })

  describe('on screen', () => {
    it('loads the first page', async () => {
      mockGetCases.mockResolvedValue(casePage(0, ['CS-1']))
      renderView()

      expect(await screen.findAllByText('Case CS-1')).toBeTruthy()
      expect(mockGetCases).toHaveBeenCalledWith(0, 50, expect.any(AbortSignal))
    })

    it('shows the columns Case, State and Created', async () => {
      mockGetCases.mockResolvedValue(casePage(0, ['CS-1']))
      renderView()
      await screen.findAllByText('Case CS-1')

      expect(screen.getAllByRole('columnheader').map((header) => header.textContent)).toEqual([
        'cases.list.table.id',
        'cases.list.table.state',
        'cases.list.table.created',
      ])
    })

    it('shows no trade flow, which a case has none of', async () => {
      mockGetCases.mockResolvedValue(casePage(0, ['CS-1']))
      renderView()
      await screen.findAllByText('Case CS-1')

      expect(screen.queryByText('consignments.tradeFlow.export')).toBeNull()
      expect(screen.queryByText('consignments.tradeFlow.import')).toBeNull()
    })

    it('opens a case from its card and from its table row', async () => {
      mockGetCases.mockResolvedValue(casePage(0, ['CS-1']))
      renderView()
      await screen.findAllByText('Case CS-1')

      expect(within(screen.getByRole('listitem')).getByRole('link').getAttribute('href')).toBe('/consignments/CS-1')
      expect(
        within(screen.getByRole('table'))
          .getByRole('link', { name: /Case CS-1/ })
          .getAttribute('href'),
      ).toBe('/consignments/CS-1')
    })

    it('has no create button, search box or filters', async () => {
      mockGetCases.mockResolvedValue(casePage(0, ['CS-1']))
      renderView()
      await screen.findAllByText('Case CS-1')

      expect(screen.queryByRole('button', { name: 'consignments.list.create' })).toBeNull()
      expect(screen.queryByRole('textbox')).toBeNull()
      expect(screen.queryByRole('combobox')).toBeNull()
    })

    it('shows the case messages', async () => {
      mockGetCases
        .mockRejectedValueOnce(new Error('offline'))
        .mockResolvedValue({ items: [], total: 0, offset: 0, limit: 50 })
      renderView()

      expect(await screen.findByText('cases.list.error')).toBeTruthy()

      fireEvent.click(screen.getByRole('button', { name: 'Try Again' }))
      expect(await screen.findByText('cases.list.empty')).toBeTruthy()
    })
  })
})
