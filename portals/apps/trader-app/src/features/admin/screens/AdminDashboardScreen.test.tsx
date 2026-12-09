import { Theme } from '@radix-ui/themes'
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { createMemoryRouter, RouterProvider } from 'react-router-dom'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { formatClock } from '@/features/admin/components/dashboard/format'
import { AdminDashboardScreen } from '@/features/admin/screens/AdminDashboardScreen'
import {
  getCaseForAdmin,
  getConsignmentForAdmin,
  getDashboardAttention,
  getDashboardSummary,
} from '@/features/admin/service'
import type { AdminConsignmentDetail, DashboardSummary } from '@/features/admin/types'

// config.js sets this in the app; @/constants reads it as it loads.
vi.hoisted(() => {
  window.__APP_CONFIG__ = { API_BASE_URL: 'http://api.test' }
})

vi.mock('@/features/admin/service', () => ({
  getConsignmentForAdmin: vi.fn(),
  getCaseForAdmin: vi.fn(),
  getWorkflowEngineStatus: vi.fn(),
  getTaskWorkflowEngineStatus: vi.fn(),
  forceParkNode: vi.fn(),
  resolveAdminIntervention: vi.fn(),
  getDashboardSummary: vi.fn(),
  getDashboardAttention: vi.fn(),
}))

const mockGetConsignment = vi.mocked(getConsignmentForAdmin)
const mockGetSummary = vi.mocked(getDashboardSummary)
const mockGetAttention = vi.mocked(getDashboardAttention)

const SUMMARY: DashboardSummary = {
  mode: 'tnsw',
  createdToday: { count: 42, byFlow: { EXPORT: 42 } },
  inProgress: { count: 1318, finishedToday: 25, awaitingUser: 0 },
}

// A summary the test settles itself, to see the screen while it loads.
function deferred<T>() {
  let resolve!: (value: T) => void
  const promise = new Promise<T>((r) => {
    resolve = r
  })
  return { promise, resolve }
}

function makeConsignment(id: string): AdminConsignmentDetail {
  return {
    id,
    name: `Shipment ${id}`,
    flow: 'EXPORT',
    traderId: 't-1',
    state: 'IN_PROGRESS',
    items: [],
    globalContext: {} as AdminConsignmentDetail['globalContext'],
    createdAt: '2026-01-01T00:00:00Z',
    updatedAt: '2026-01-01T00:00:00Z',
    workflowNodes: [],
    flows: [],
  }
}

// The search tab and the debugger stand in for their screens.
function renderScreen() {
  const router = createMemoryRouter(
    [
      { path: '/admin', element: <AdminDashboardScreen /> },
      { path: '/admin/search', element: <p>Search tab</p> },
      { path: '/admin/consignments/:consignmentId', element: <p>Debugger</p> },
    ],
    { initialEntries: ['/admin'] },
  )
  render(
    <Theme>
      <RouterProvider router={router} />
    </Theme>,
  )
  return router
}

function search(id: string) {
  fireEvent.change(screen.getByLabelText('Find a consignment'), { target: { value: id } })
  fireEvent.click(screen.getByRole('button', { name: /Search/ }))
}

function tile(name: string) {
  return screen.getByRole('region', { name })
}

beforeEach(() => {
  mockGetSummary.mockResolvedValue(SUMMARY)
  mockGetAttention.mockResolvedValue({ items: [], total: 0, offset: 0, limit: 10 })
})

afterEach(() => {
  vi.clearAllMocks()
})

describe('AdminDashboardScreen', () => {
  it('shows the header and the quick-find card', () => {
    renderScreen()
    expect(screen.getByRole('heading', { name: 'Dashboard' })).toBeTruthy()
    expect(screen.getByText('Operational overview of consignments and workflows.')).toBeTruthy()
    expect(screen.getByLabelText('Find a consignment')).toBeTruthy()
    expect(screen.getByText('Exact ID match · opens the debugger')).toBeTruthy()
  })

  it('sets the quick-find ID in mono without taking focus', () => {
    renderScreen()
    const field = screen.getByLabelText('Find a consignment')
    expect(field.closest('.font-mono')).not.toBeNull()
    expect(document.activeElement).not.toBe(field)
  })

  it('links to the consignment search tab', async () => {
    const router = renderScreen()
    const link = screen.getByRole('link', { name: 'Go to Consignment search →' })
    expect(link.getAttribute('href')).toBe('/admin/search')

    fireEvent.click(link)
    expect(await screen.findByText('Search tab')).toBeTruthy()
    expect(router.state.location.pathname).toBe('/admin/search')
  })

  it('looks the trimmed ID up and opens the debugger when it exists', async () => {
    mockGetConsignment.mockResolvedValue(makeConsignment('abc-123'))
    const router = renderScreen()
    search('  abc-123  ')
    expect(await screen.findByText('Debugger')).toBeTruthy()
    expect(router.state.location.pathname).toBe('/admin/consignments/abc-123')
    // So the debugger's back button returns to the dashboard.
    expect(router.state.location.state).toEqual({ from: 'dashboard' })
    expect(mockGetConsignment).toHaveBeenCalledWith('abc-123', expect.any(AbortSignal))
    expect(getCaseForAdmin).not.toHaveBeenCalled()
  })

  it('reports a missing consignment on the dashboard', async () => {
    mockGetConsignment.mockResolvedValue(null)
    const router = renderScreen()
    search('missing-1')
    expect((await screen.findByRole('alert')).textContent).toContain(
      'Consignment not found. Check the ID with the trader.',
    )
    expect(router.state.location.pathname).toBe('/admin')
  })

  it('reports a failed lookup, and Try Again looks the same ID up again', async () => {
    mockGetConsignment.mockRejectedValueOnce(new Error('network down'))
    mockGetConsignment.mockResolvedValueOnce(makeConsignment('abc-123'))
    const router = renderScreen()
    search('abc-123')
    expect(await screen.findByText("Couldn't look up the consignment. Please try again.")).toBeTruthy()

    fireEvent.click(screen.getByRole('button', { name: 'Try Again' }))
    expect(await screen.findByText('Debugger')).toBeTruthy()
    expect(mockGetConsignment).toHaveBeenCalledTimes(2)
    expect(mockGetConsignment).toHaveBeenLastCalledWith('abc-123', expect.any(AbortSignal))
    expect(router.state.location.pathname).toBe('/admin/consignments/abc-123')
  })

  describe('KPI tiles', () => {
    it("shows skeletons while loading, then today's figures", async () => {
      const pending = deferred<DashboardSummary>()
      mockGetSummary.mockReturnValue(pending.promise)
      renderScreen()
      expect(tile('Consignments today').getAttribute('aria-busy')).toBe('true')
      expect(tile('In progress').getAttribute('aria-busy')).toBe('true')
      expect(screen.getByText('Updating…')).toBeTruthy()

      pending.resolve(SUMMARY)
      await waitFor(() => expect(tile('Consignments today').getAttribute('aria-busy')).toBeNull())
      expect(within(tile('Consignments today')).getByText('42')).toBeTruthy()
      expect(within(tile('Consignments today')).getByText('Exports created since 00:00')).toBeTruthy()
      expect(within(tile('In progress')).getByText((1318).toLocaleString())).toBeTruthy()
      expect(within(tile('In progress')).getByText('25 finished today')).toBeTruthy()
      expect(screen.getByText(/^Updated /)).toBeTruthy()
    })

    it("asks for today's figures from the admin's local midnight", async () => {
      renderScreen()
      await screen.findByText('42')
      const since = new Date(mockGetSummary.mock.calls[0][0])
      expect([since.getHours(), since.getMinutes(), since.getSeconds()]).toEqual([0, 0, 0])
      expect(Date.now() - since.getTime()).toBeLessThan(24 * 60 * 60 * 1000)
    })

    it('words both flows when consignments of each were created today', async () => {
      mockGetSummary.mockResolvedValue({ ...SUMMARY, createdToday: { count: 5, byFlow: { EXPORT: 3, IMPORT: 2 } } })
      renderScreen()
      expect(await screen.findByText('3 exports · 2 imports')).toBeTruthy()
    })

    it('shows a section error that Retry recovers from, and keeps the quick find', async () => {
      mockGetSummary.mockRejectedValueOnce(new Error('server down'))
      renderScreen()
      expect((await screen.findByRole('alert')).textContent).toContain("Couldn't load this section.")
      expect(screen.queryByRole('region', { name: 'Consignments today' })).toBeNull()
      expect(screen.getByLabelText('Find a consignment')).toBeTruthy()

      fireEvent.click(screen.getByRole('button', { name: 'Retry' }))
      expect(await screen.findByText('42')).toBeTruthy()
      expect(screen.queryByRole('alert')).toBeNull()
      expect(mockGetSummary).toHaveBeenCalledTimes(2)
    })

    it('drops the Updated time when a refresh fails in both sections, so it never sits beside an error', async () => {
      renderScreen()
      expect(await screen.findByText('42')).toBeTruthy()
      expect(screen.getByText(/^Updated /)).toBeTruthy()

      mockGetSummary.mockRejectedValueOnce(new Error('server down'))
      mockGetAttention.mockRejectedValueOnce(new Error('server down'))
      fireEvent.click(screen.getByRole('button', { name: 'Refresh' }))
      await waitFor(() => expect(screen.getAllByRole('alert')).toHaveLength(2))
      expect(screen.queryByText(/^Updated /)).toBeNull()
      expect(screen.queryByText('Updating…')).toBeNull()
    })

    describe('the Updated time', () => {
      const NINE = new Date(2026, 11, 7, 9, 0)
      const NINE_SEVEN = new Date(2026, 11, 7, 9, 7)

      beforeEach(() => {
        vi.useFakeTimers({ toFake: ['Date'] })
        vi.setSystemTime(NINE)
      })

      afterEach(() => {
        vi.useRealTimers()
      })

      it("shows the list's time when only the summary failed", async () => {
        mockGetSummary.mockRejectedValueOnce(new Error('server down'))
        renderScreen()
        expect(await screen.findByText(`Updated ${formatClock(NINE)}`)).toBeTruthy()
        expect(within(screen.getByRole('region', { name: 'Needs attention' })).queryByRole('alert')).toBeNull()
      })

      it('shows no time when both sections failed', async () => {
        mockGetSummary.mockRejectedValueOnce(new Error('server down'))
        mockGetAttention.mockRejectedValueOnce(new Error('server down'))
        renderScreen()
        await waitFor(() => expect(screen.getAllByRole('alert')).toHaveLength(2))
        expect(screen.queryByText(/^Updated /)).toBeNull()
      })

      it("moves on when the list's Retry loads it", async () => {
        mockGetAttention.mockRejectedValueOnce(new Error('server down'))
        renderScreen()
        expect(await screen.findByText(`Updated ${formatClock(NINE)}`)).toBeTruthy()
        const card = screen.getByRole('region', { name: 'Needs attention' })
        expect(await within(card).findByRole('alert')).toBeTruthy()

        vi.setSystemTime(NINE_SEVEN)
        fireEvent.click(within(card).getByRole('button', { name: 'Retry' }))
        expect(await screen.findByText(`Updated ${formatClock(NINE_SEVEN)}`)).toBeTruthy()
        expect(mockGetSummary).toHaveBeenCalledTimes(1)
      })
    })

    it('reads the figures again on Refresh', async () => {
      renderScreen()
      expect(await screen.findByText('42')).toBeTruthy()

      mockGetSummary.mockResolvedValue({ ...SUMMARY, createdToday: { count: 43, byFlow: { EXPORT: 43 } } })
      fireEvent.click(screen.getByRole('button', { name: 'Refresh' }))
      expect(await screen.findByText('43')).toBeTruthy()
      expect(mockGetSummary).toHaveBeenCalledTimes(2)
    })
  })

  describe('Needs attention', () => {
    const ITEM = {
      reason: 'ON_HOLD' as const,
      caseId: 'c-1',
      itemId: 't-1',
      taskId: 't-1',
      taskName: 'Export permit',
      agency: 'CDA',
      since: new Date().toISOString(),
    }

    it("asks for the list's first page of 10", async () => {
      renderScreen()
      expect(await screen.findByText('Nothing needs attention right now.')).toBeTruthy()
      expect(mockGetAttention).toHaveBeenCalledWith({ offset: 0, limit: 10 }, expect.any(AbortSignal))
    })

    it('fails on its own, leaving the KPIs and the quick find on screen', async () => {
      mockGetAttention.mockRejectedValueOnce(new Error('server down'))
      renderScreen()
      const card = screen.getByRole('region', { name: 'Needs attention' })
      expect((await within(card).findByRole('alert')).textContent).toContain("Couldn't load this section.")
      expect(await within(tile('Consignments today')).findByText('42')).toBeTruthy()
      expect(screen.getByLabelText('Find a consignment')).toBeTruthy()
    })

    it('reloads with the KPIs on Refresh', async () => {
      renderScreen()
      expect(await screen.findByText('Nothing needs attention right now.')).toBeTruthy()

      mockGetAttention.mockResolvedValue({ items: [ITEM], total: 1, offset: 0, limit: 10 })
      fireEvent.click(screen.getByRole('button', { name: 'Refresh' }))
      expect(await screen.findByRole('cell', { name: 'Export permit' })).toBeTruthy()
      expect(mockGetAttention).toHaveBeenCalledTimes(2)
      expect(mockGetSummary).toHaveBeenCalledTimes(2)
    })

    it('fetches the next page by offset', async () => {
      mockGetAttention.mockResolvedValue({ items: [ITEM], total: 25, offset: 0, limit: 10 })
      renderScreen()
      fireEvent.click(await screen.findByRole('button', { name: 'View all →' }))
      fireEvent.click(screen.getByRole('button', { name: /Next/ }))
      await waitFor(() =>
        expect(mockGetAttention).toHaveBeenLastCalledWith({ offset: 10, limit: 10 }, expect.any(AbortSignal)),
      )
    })

    // Expands a 25-item list and moves to its second page, which holds second.
    async function openSecondPage(second = ITEM) {
      mockGetAttention.mockImplementation(({ offset }) =>
        Promise.resolve({ items: [offset === 0 ? ITEM : second], total: 25, offset, limit: 10 }),
      )
      renderScreen()
      fireEvent.click(await screen.findByRole('button', { name: 'View all →' }))
      fireEvent.click(screen.getByRole('button', { name: /Next/ }))
      expect(await screen.findByText('Page 2 of 3')).toBeTruthy()
    }

    it('drops the pager and Show less once a refresh fits the list on one page', async () => {
      mockGetAttention.mockResolvedValue({ items: [ITEM], total: 25, offset: 0, limit: 10 })
      renderScreen()
      fireEvent.click(await screen.findByRole('button', { name: 'View all →' }))
      expect(screen.getByText('Page 1 of 3')).toBeTruthy()

      mockGetAttention.mockResolvedValue({ items: [ITEM], total: 8, offset: 0, limit: 10 })
      fireEvent.click(screen.getByRole('button', { name: 'Refresh' }))
      await waitFor(() => expect(screen.queryByText(/^Page \d+ of/)).toBeNull())
      expect(screen.queryByRole('button', { name: 'Show less' })).toBeNull()
      expect(screen.queryByRole('button', { name: 'View all →' })).toBeNull()
      expect(screen.getByRole('cell', { name: 'Export permit' })).toBeTruthy()
    })

    it('goes back to the first page when a refresh empties the page on screen', async () => {
      await openSecondPage({ ...ITEM, itemId: 't-2', taskName: 'Import licence' })
      expect(await screen.findByRole('cell', { name: 'Import licence' })).toBeTruthy()

      mockGetAttention.mockImplementation(({ offset }) =>
        Promise.resolve({ items: offset === 0 ? [ITEM] : [], total: 5, offset, limit: 10 }),
      )
      fireEvent.click(screen.getByRole('button', { name: 'Refresh' }))
      expect(await screen.findByRole('cell', { name: 'Export permit' })).toBeTruthy()
      expect(mockGetAttention).toHaveBeenLastCalledWith({ offset: 0, limit: 10 }, expect.any(AbortSignal))
      expect(screen.queryByText(/^Page \d+ of/)).toBeNull()
    })

    it('shows all clear without asking for the first page when a refresh empties the whole list', async () => {
      await openSecondPage()

      mockGetAttention.mockImplementation(({ offset }) => Promise.resolve({ items: [], total: 0, offset, limit: 10 }))
      fireEvent.click(screen.getByRole('button', { name: 'Refresh' }))
      expect(await screen.findByText('Nothing needs attention right now.')).toBeTruthy()
      const calls = mockGetAttention.mock.calls.length
      await new Promise((resolve) => setTimeout(resolve, 50))
      expect(mockGetAttention).toHaveBeenCalledTimes(calls)
      expect(mockGetAttention).toHaveBeenLastCalledWith({ offset: 10, limit: 10 }, expect.any(AbortSignal))
    })
  })
})
