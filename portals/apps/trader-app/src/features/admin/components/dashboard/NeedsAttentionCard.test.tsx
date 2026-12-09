import { Theme } from '@radix-ui/themes'
import { fireEvent, render, screen, within } from '@testing-library/react'
import { createMemoryRouter, MemoryRouter, RouterProvider, useLocation } from 'react-router-dom'
import { useState } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { NeedsAttentionCard } from '@/features/admin/components/dashboard/NeedsAttentionCard'
import type { UseDashboardAttentionResult } from '@/features/admin/hooks'
import type { AttentionItem } from '@/features/admin/types'

// config.js sets this in the app; @/constants reads it as it loads.
vi.hoisted(() => {
  window.__APP_CONFIG__ = { API_BASE_URL: 'http://api.test' }
})

const HOUR = 60 * 60 * 1000

const ON_HOLD: AttentionItem = {
  reason: 'ON_HOLD',
  caseId: '0b6f3c2e-9a41-4c7d-b2e8-5d0c6a1f1f34',
  itemId: 't-1',
  taskId: 't-1',
  taskName: 'Phytosanitary certificate review',
  agency: 'NPQS',
  since: new Date(Date.now() - (2 * 24 + 4) * HOUR - 60_000).toISOString(),
}

const REJECTED: AttentionItem = {
  reason: 'ASYCUDA_REJECTED',
  caseId: 'a/b',
  itemId: 'cusdec-1',
  taskName: 'CusDec submission',
  agency: 'Customs',
  since: new Date(Date.now() - 26 * HOUR - 60_000).toISOString(),
}

function attention(overrides: Partial<UseDashboardAttentionResult> = {}): UseDashboardAttentionResult {
  return {
    page: { items: [ON_HOLD, REJECTED], total: 2, offset: 0, limit: 10 },
    loading: false,
    error: false,
    isFetching: false,
    fetchedAt: null,
    refetch: vi.fn(),
    ...overrides,
  }
}

// The card with its expanded state held as the dashboard holds it, starting as expanded says.
function Card({
  result,
  page,
  onPageChange,
  expanded: initiallyExpanded,
}: {
  result: UseDashboardAttentionResult
  page: number
  onPageChange: (page: number) => void
  expanded: boolean
}) {
  const [expanded, setExpanded] = useState(initiallyExpanded)
  return (
    <NeedsAttentionCard
      attention={result}
      page={page}
      onPageChange={onPageChange}
      expanded={expanded}
      onExpandedChange={setExpanded}
    />
  )
}

function renderCard(result: UseDashboardAttentionResult, page = 0, onPageChange = vi.fn(), expanded = false) {
  render(
    <Theme>
      <MemoryRouter>
        <Card result={result} page={page} onPageChange={onPageChange} expanded={expanded} />
      </MemoryRouter>
    </Theme>,
  )
  return onPageChange
}

// jsdom applies no CSS, so the table and the phone list are both on screen; each test reads one.
function table() {
  return screen.getByRole('table')
}

function phoneList() {
  return screen.getByRole('list')
}

describe('NeedsAttentionCard', () => {
  it('lists each item with its reason, ID, task, agency and wait', () => {
    renderCard(attention())
    const [, holdRow, rejectedRow] = within(table()).getAllByRole('row')

    expect(within(holdRow).getByText('On hold')).toBeTruthy()
    expect(within(holdRow).getByText('0b6f3c2e…1f34').getAttribute('title')).toBe(ON_HOLD.caseId)
    expect(within(holdRow).getByText('Phytosanitary certificate review')).toBeTruthy()
    expect(within(holdRow).getByText('NPQS')).toBeTruthy()
    expect(within(holdRow).getByText('2d 4h')).toBeTruthy()

    expect(within(rejectedRow).getByText('ASYCUDA rejected')).toBeTruthy()
    expect(within(rejectedRow).getByText('Customs')).toBeTruthy()
    expect(within(rejectedRow).getByText('1d 2h')).toBeTruthy()
  })

  it('marks a task whose workflow failed as Failed', () => {
    renderCard(attention({ page: { items: [{ ...ON_HOLD, reason: 'TASK_FAILED' }], total: 1, offset: 0, limit: 10 } }))
    const [, row] = within(table()).getAllByRole('row')
    expect(within(row).getByText('Failed')).toBeTruthy()
    expect(within(row).queryByText('On hold')).toBeNull()
    expect(within(row).getByRole('link', { name: `Open ${ON_HOLD.caseId}` })).toBeTruthy()
    expect(within(phoneList()).getByText('Failed')).toBeTruthy()
  })

  it("opens each item's debugger, with the ID encoded", () => {
    renderCard(attention())
    expect(
      within(table())
        .getByRole('link', { name: `Open ${ON_HOLD.caseId}` })
        .getAttribute('href'),
    ).toBe(`/admin/consignments/${ON_HOLD.caseId}`)
    expect(within(table()).getByRole('link', { name: 'Open a/b' }).getAttribute('href')).toBe(
      '/admin/consignments/a%2Fb',
    )
  })

  it('makes each phone row a link to the debugger', () => {
    renderCard(attention())
    const links = within(phoneList()).getAllByRole('link')
    expect(links.map((link) => link.getAttribute('href'))).toEqual([
      `/admin/consignments/${ON_HOLD.caseId}`,
      '/admin/consignments/a%2Fb',
    ])
    expect(links[0].textContent).toContain('Phytosanitary certificate review · NPQS · 2d 4h')
  })

  it("shows the whole list's size in the count pill", () => {
    renderCard(attention({ page: { items: [ON_HOLD], total: 9, offset: 0, limit: 10 } }))
    expect(screen.getByLabelText('9 items').textContent).toBe('9')
  })

  it('shows skeletons and no count while loading', () => {
    renderCard(attention({ page: null, loading: true, isFetching: true }))
    expect(screen.getByRole('region', { name: 'Needs attention' }).getAttribute('aria-busy')).toBe('true')
    expect(within(table()).getAllByRole('row')).toHaveLength(6)
    expect(screen.queryByLabelText(/items$/)).toBeNull()
  })

  it('says all is clear when nothing needs attention', () => {
    renderCard(attention({ page: { items: [], total: 0, offset: 0, limit: 10 } }))
    expect(screen.getByText('Nothing needs attention right now.')).toBeTruthy()
    expect(screen.queryByRole('table')).toBeNull()
    expect(screen.queryByLabelText(/items$/)).toBeNull()
  })

  it('shows a section error whose Retry reloads the list', () => {
    const result = attention({ page: null, error: true })
    renderCard(result)
    expect(screen.getByRole('alert').textContent).toContain("Couldn't load this section.")
    expect(screen.queryByRole('table')).toBeNull()

    fireEvent.click(screen.getByRole('button', { name: 'Retry' }))
    expect(result.refetch).toHaveBeenCalledTimes(1)
  })

  it('offers View all only when there is more than a page', () => {
    renderCard(attention())
    expect(screen.queryByRole('button', { name: 'View all →' })).toBeNull()
  })

  it('pages through the list once expanded, and goes back to the first page when collapsed', () => {
    const onPageChange = renderCard(attention({ page: { items: [ON_HOLD], total: 25, offset: 0, limit: 10 } }))
    expect(screen.queryByRole('button', { name: /Next/ })).toBeNull()

    fireEvent.click(screen.getByRole('button', { name: 'View all →' }))
    expect(screen.getByText('Page 1 of 3')).toBeTruthy()
    fireEvent.click(screen.getByRole('button', { name: /Next/ }))
    expect(onPageChange).toHaveBeenLastCalledWith(1)

    fireEvent.click(screen.getByRole('button', { name: 'Show less' }))
    expect(onPageChange).toHaveBeenLastCalledWith(0)
    expect(screen.queryByRole('button', { name: /Next/ })).toBeNull()
  })

  it('shows no pager or Show less while expanded once the list fits on one page', () => {
    renderCard(attention({ page: { items: [ON_HOLD], total: 5, offset: 0, limit: 10 } }), 0, vi.fn(), true)
    expect(screen.queryByText(/^Page \d+ of/)).toBeNull()
    expect(screen.queryByRole('button', { name: 'Show less' })).toBeNull()
    expect(screen.queryByRole('button', { name: 'View all →' })).toBeNull()
  })

  describe('copying an ID', () => {
    afterEach(() => {
      Object.defineProperty(navigator, 'clipboard', { value: undefined, configurable: true })
    })

    function stubClipboard() {
      const writeText = vi.fn().mockResolvedValue(undefined)
      Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true })
      return writeText
    }

    it('copies the whole ID from a table row', () => {
      const writeText = stubClipboard()
      renderCard(attention())
      const [, holdRow] = within(table()).getAllByRole('row')

      fireEvent.click(within(holdRow).getByRole('button', { name: 'Copy Consignment ID' }))
      expect(writeText).toHaveBeenCalledWith(ON_HOLD.caseId)
    })

    it("copies from a phone row without opening the debugger: the button isn't inside the row's link", () => {
      const writeText = stubClipboard()
      renderCard(attention())
      const [firstRow] = within(phoneList()).getAllByRole('listitem')
      const copy = within(firstRow).getByRole('button', { name: 'Copy Consignment ID' })

      expect(within(firstRow).getByRole('link').contains(copy)).toBe(false)
      fireEvent.click(copy)
      expect(writeText).toHaveBeenCalledWith(ON_HOLD.caseId)
    })

    it('shows no copy button where the clipboard is unavailable', () => {
      renderCard(attention())
      expect(screen.queryByRole('button', { name: 'Copy Consignment ID' })).toBeNull()
      expect(within(table()).getByText('0b6f3c2e…1f34')).toBeTruthy()
    })
  })

  describe('opening the debugger', () => {
    // Shows the location state the debugger was opened with.
    function Debugger() {
      return <p>Debugger from {JSON.stringify(useLocation().state)}</p>
    }

    function renderInRouter() {
      const router = createMemoryRouter(
        [
          {
            path: '/admin',
            element: <Card result={attention()} page={0} onPageChange={vi.fn()} expanded={false} />,
          },
          { path: '/admin/consignments/:consignmentId', element: <Debugger /> },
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

    it("tells the debugger it was opened from the dashboard, so Back returns here: the table's Open", async () => {
      renderInRouter()
      fireEvent.click(within(table()).getByRole('link', { name: `Open ${ON_HOLD.caseId}` }))
      expect(await screen.findByText('Debugger from {"from":"dashboard"}')).toBeTruthy()
    })

    it('tells the debugger it was opened from the dashboard, so Back returns here: a phone row', async () => {
      renderInRouter()
      fireEvent.click(within(phoneList()).getAllByRole('link')[0])
      expect(await screen.findByText('Debugger from {"from":"dashboard"}')).toBeTruthy()
    })
  })
})
