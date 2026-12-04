import { Theme } from '@radix-ui/themes'
import { fireEvent, render, screen } from '@testing-library/react'
import { createMemoryRouter, RouterProvider } from 'react-router-dom'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AdminDashboardScreen } from '@/features/admin/screens/AdminDashboardScreen'
import { getCaseForAdmin, getConsignmentForAdmin } from '@/features/admin/service'
import type { AdminConsignmentDetail } from '@/features/admin/types'

// An agency deployment finds cases. isAgencyMode is read once as the copy module loads, so this
// case gets a file of its own.
vi.mock('@/features/case/mode', () => ({ isAgencyMode: true }))
vi.mock('@/features/admin/service', () => ({
  getConsignmentForAdmin: vi.fn(),
  getCaseForAdmin: vi.fn(),
  getWorkflowEngineStatus: vi.fn(),
  getTaskWorkflowEngineStatus: vi.fn(),
  forceParkNode: vi.fn(),
  resolveAdminIntervention: vi.fn(),
}))

// config.js sets this in the app; @/constants reads it as it loads.
vi.hoisted(() => {
  window.__APP_CONFIG__ = { API_BASE_URL: 'http://api.test' }
})

const mockGetCase = vi.mocked(getCaseForAdmin)

function renderScreen() {
  const router = createMemoryRouter(
    [
      { path: '/admin', element: <AdminDashboardScreen /> },
      { path: '/admin/cases/:consignmentId', element: <p>Debugger</p> },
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

afterEach(() => {
  vi.clearAllMocks()
})

describe('AdminDashboardScreen in an agency', () => {
  it('describes an overview of cases, not consignments', () => {
    renderScreen()
    expect(screen.getByText('Operational overview of cases and workflows.')).toBeTruthy()
    expect(screen.queryByText(/consignments/)).toBeNull()
  })

  it('finds a case and links to the case search tab', () => {
    renderScreen()
    expect(screen.getByLabelText('Find a case')).toBeTruthy()
    expect(screen.getByRole('link', { name: 'Go to Case search →' }).getAttribute('href')).toBe('/admin/search')
  })

  it('looks the case up through the admin cases endpoint and opens its debugger', async () => {
    mockGetCase.mockResolvedValue({ id: 'abc-123' } as AdminConsignmentDetail)
    const router = renderScreen()
    fireEvent.change(screen.getByLabelText('Find a case'), { target: { value: 'abc-123' } })
    fireEvent.click(screen.getByRole('button', { name: /Search/ }))
    expect(await screen.findByText('Debugger')).toBeTruthy()
    expect(router.state.location.pathname).toBe('/admin/cases/abc-123')
    expect(mockGetCase).toHaveBeenCalledWith('abc-123', expect.any(AbortSignal))
    expect(getConsignmentForAdmin).not.toHaveBeenCalled()
  })
})
