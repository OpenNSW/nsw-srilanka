import { Theme } from '@radix-ui/themes'
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { getAllConsignments } from '@/features/consignment/service'
import type { ConsignmentListResult, ConsignmentSummary } from '@/features/consignment/types'
import { readPointer } from '@/components/List/jsonPointer'
import { ListScreen } from '@/components/List'
import { consignmentListView } from '@/features/consignment/listView'

// config.js sets this in the app; @/constants reads it as it loads.
vi.hoisted(() => {
  window.__APP_CONFIG__ = { API_BASE_URL: 'http://api.test' }
})

vi.mock('@/features/consignment/service', () => ({ getAllConsignments: vi.fn(), createConsignment: vi.fn() }))
// The consignment list needs a signed-in user granted to read consignments,
// and New Consignment one granted to write them.
vi.mock('react-oidc-context', () => ({
  useAuth: () => ({ user: { scope: 'openid consignment:read consignment:write' } }),
}))
// The keys are the text: what each test checks is which message shows, not its wording.
vi.mock('react-i18next', async (importOriginal) => ({
  ...(await importOriginal<typeof import('react-i18next')>()),
  useTranslation: () => ({ t: (key: string) => key }),
}))

const mockGetAll = vi.mocked(getAllConsignments)

function makeConsignment(id: string): ConsignmentSummary {
  return {
    id,
    name: `Shipment ${id}`,
    flow: 'EXPORT',
    traderId: 't-1',
    callerRoles: [],
    state: 'IN_PROGRESS',
    items: [],
    createdAt: '2026-06-15T12:00:00Z',
    updatedAt: '2026-06-15T12:00:00Z',
    workflowNodeCount: 0,
    completedWorkflowNodeCount: 0,
  }
}

function consignmentPage(offset: number, ids: string[]): ConsignmentListResult {
  return { items: ids.map(makeConsignment), total: 120, offset, limit: 50 }
}

function renderView(view: typeof consignmentListView) {
  render(
    <Theme>
      <MemoryRouter>
        <ListScreen view={view} />
      </MemoryRouter>
    </Theme>,
  )
}

// jsdom applies no CSS, so each item renders both as a card (phones) and as a
// table row (md: up); the tests find an item by its text with the *All queries.
describe('consignmentListView', () => {
  afterEach(() => {
    mockGetAll.mockReset()
  })

  describe('fetchPage', () => {
    const signal = new AbortController().signal

    it('asks for the page of every state and every trade flow when nothing is searched or filtered', async () => {
      const result = consignmentPage(0, ['CN-1'])
      mockGetAll.mockResolvedValue(result)

      await expect(consignmentListView.fetchPage({ offset: 0, limit: 50, filters: {} }, signal)).resolves.toBe(result)

      expect(mockGetAll).toHaveBeenCalledWith(0, 50, 'all', undefined, '', signal)
    })

    it('passes on the page, the search text and the state filter', async () => {
      mockGetAll.mockResolvedValue(consignmentPage(100, ['CN-101']))

      await consignmentListView.fetchPage({ offset: 100, limit: 50, q: 'tea', filters: { state: 'FINISHED' } }, signal)

      expect(mockGetAll).toHaveBeenCalledWith(100, 50, 'FINISHED', undefined, 'tea', signal)
    })
  })

  it('opens a consignment on its detail page', () => {
    expect(consignmentListView.rowHref(makeConsignment('CN-1'))).toBe('/consignments/CN-1')
  })

  it.each(consignmentListView.columns)('has a $id column that reads a value from a consignment', (column) => {
    expect(readPointer(makeConsignment('CN-1'), column.field)).toBeDefined()
  })

  describe('on screen', () => {
    it('loads the first page with no filters', async () => {
      mockGetAll.mockResolvedValue(consignmentPage(0, ['CN-1']))
      renderView(consignmentListView)

      expect(await screen.findAllByText('Shipment CN-1')).toBeTruthy()
      expect(mockGetAll).toHaveBeenCalledWith(0, 50, 'all', undefined, '', expect.any(AbortSignal))
    })

    it('shows the columns Consignment, Trade Flow, State and Created', async () => {
      mockGetAll.mockResolvedValue(consignmentPage(0, ['CN-1']))
      renderView(consignmentListView)
      await screen.findAllByText('Shipment CN-1')

      expect(screen.getAllByRole('columnheader').map((header) => header.textContent)).toEqual([
        'consignments.list.table.id',
        'consignments.list.table.tradeFlow',
        'consignments.list.table.state',
        'consignments.list.table.created',
      ])
    })

    it("shows a consignment's trade flow on its card and its table row", async () => {
      mockGetAll.mockResolvedValue(consignmentPage(0, ['CN-1']))
      renderView(consignmentListView)
      await screen.findAllByText('Shipment CN-1')

      expect(within(screen.getByRole('listitem')).getByText('consignments.tradeFlow.export')).toBeTruthy()
      expect(within(screen.getByRole('table')).getByText('consignments.tradeFlow.export')).toBeTruthy()
    })

    it('opens a consignment from its card and from its table row', async () => {
      mockGetAll.mockResolvedValue(consignmentPage(0, ['CN-1']))
      renderView(consignmentListView)
      await screen.findAllByText('Shipment CN-1')

      expect(within(screen.getByRole('listitem')).getByRole('link').getAttribute('href')).toBe('/consignments/CN-1')
      expect(
        within(screen.getByRole('table'))
          .getByRole('link', { name: /Shipment CN-1/ })
          .getAttribute('href'),
      ).toBe('/consignments/CN-1')
    })

    it('offers to create a consignment, to search and to filter by state', async () => {
      mockGetAll.mockResolvedValue(consignmentPage(0, ['CN-1']))
      renderView(consignmentListView)
      await screen.findAllByText('Shipment CN-1')

      expect(screen.getByRole('button', { name: 'consignments.list.create' })).toBeTruthy()
      expect(screen.getByPlaceholderText('consignments.list.searchPlaceholder')).toBeTruthy()
      expect(screen.getAllByRole('combobox')).toHaveLength(1)
    })

    it('searches by the text typed', async () => {
      mockGetAll.mockImplementation((offset = 0) => Promise.resolve(consignmentPage(offset, [`CN-${offset + 1}`])))
      renderView(consignmentListView)
      await screen.findAllByText('Shipment CN-1')
      fireEvent.click(screen.getByRole('button', { name: 'Next' }))
      await screen.findAllByText('Shipment CN-51')

      fireEvent.change(screen.getByPlaceholderText('consignments.list.searchPlaceholder'), {
        target: { value: 'tea' },
      })

      // The search is debounced, so the request waits for typing to pause.
      await waitFor(() =>
        expect(mockGetAll).toHaveBeenLastCalledWith(0, 50, 'all', undefined, 'tea', expect.any(AbortSignal)),
      )
    })

    it('filters by the state chosen', async () => {
      mockGetAll.mockImplementation((offset = 0) => Promise.resolve(consignmentPage(offset, [`CN-${offset + 1}`])))
      renderView(consignmentListView)
      await screen.findAllByText('Shipment CN-1')
      fireEvent.click(screen.getByRole('button', { name: 'Next' }))
      await screen.findAllByText('Shipment CN-51')

      fireEvent.keyDown(screen.getByRole('combobox'), { key: 'Enter' })
      fireEvent.keyDown(await screen.findByRole('option', { name: 'consignments.list.filter.finished' }), {
        key: 'Enter',
      })

      await waitFor(() =>
        expect(mockGetAll).toHaveBeenLastCalledWith(0, 50, 'FINISHED', undefined, '', expect.any(AbortSignal)),
      )
    })

    it('shows the consignment messages', async () => {
      mockGetAll
        .mockRejectedValueOnce(new Error('offline'))
        .mockResolvedValue({ items: [], total: 0, offset: 0, limit: 50 })
      renderView(consignmentListView)

      expect(await screen.findByText('consignments.list.error.loadFailed')).toBeTruthy()

      fireEvent.click(screen.getByRole('button', { name: 'Try Again' }))
      expect(await screen.findByText('consignments.list.empty.none')).toBeTruthy()
    })
  })
})
