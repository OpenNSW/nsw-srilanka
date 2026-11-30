import { Theme } from '@radix-ui/themes'
import { fireEvent, render, screen } from '@testing-library/react'
import { createMemoryRouter, RouterProvider } from 'react-router-dom'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AdminDashboardScreen } from '@/features/admin/screens/AdminDashboardScreen'
import { getCaseForAdmin, getConsignmentForAdmin } from '@/features/admin/service'
import type { AdminConsignmentDetail } from '@/features/admin/types'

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
}))

const mockGetConsignment = vi.mocked(getConsignmentForAdmin)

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
})
