import { Theme } from '@radix-ui/themes'
import { render, screen, within } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { ListScreen } from '@/features/case/list/ListScreen'
import { consignmentList } from '@/features/consignment/listConfig'
import { getAllConsignments } from '@/features/consignment/service'
import type { ConsignmentListResult } from '@/features/consignment/types'

// config.js sets this in the app; @/constants reads it as it loads.
vi.hoisted(() => {
  window.__APP_CONFIG__ = { API_BASE_URL: 'http://api.test' }
})

vi.mock('@/features/consignment/service', () => ({ getAllConsignments: vi.fn(), createConsignment: vi.fn() }))
// New Consignment needs a signed-in user granted to write consignments.
vi.mock('react-oidc-context', () => ({
  useAuth: () => ({ user: { scope: 'openid consignment:read consignment:write' } }),
}))
// The keys are the text: what each test checks is which message shows, not its wording.
vi.mock('react-i18next', async (importOriginal) => ({
  ...(await importOriginal<typeof import('react-i18next')>()),
  useTranslation: () => ({ t: (key: string) => key }),
}))

const mockGetAll = vi.mocked(getAllConsignments)

const onePage: ConsignmentListResult = {
  items: [
    {
      id: 'CN-1',
      name: 'Shipment CN-1',
      flow: 'EXPORT',
      state: 'IN_PROGRESS',
      items: [],
      createdAt: '2026-01-01T00:00:00Z',
      updatedAt: '2026-01-01T00:00:00Z',
      workflowNodeCount: 0,
      completedWorkflowNodeCount: 0,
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
        <ListScreen config={consignmentList} />
      </MemoryRouter>
    </Theme>,
  )
}

describe('consignmentList', () => {
  afterEach(() => {
    mockGetAll.mockReset()
  })

  it('shows the name, trade flow, state and creation time of each consignment, opening it', async () => {
    mockGetAll.mockResolvedValue(onePage)
    renderList()
    await screen.findAllByText('Shipment CN-1')

    const table = screen.getByRole('table')
    expect(
      within(table)
        .getAllByRole('columnheader')
        .map((cell) => cell.textContent),
    ).toEqual([
      'consignments.list.table.id',
      'consignments.list.table.tradeFlow',
      'consignments.list.table.state',
      'consignments.list.table.created',
    ])
    expect(
      within(table)
        .getByRole('link', { name: /Shipment CN-1/ })
        .getAttribute('href'),
    ).toBe('/consignments/CN-1')
  })

  it('offers to create a consignment in its header', async () => {
    mockGetAll.mockResolvedValue(onePage)
    renderList()
    await screen.findAllByText('Shipment CN-1')

    expect(screen.getByRole('button', { name: 'consignments.list.create' })).toBeTruthy()
  })

  it('has a search box and a state filter', async () => {
    mockGetAll.mockResolvedValue(onePage)
    renderList()
    await screen.findAllByText('Shipment CN-1')

    expect(screen.getByPlaceholderText('consignments.list.searchPlaceholder')).toBeTruthy()
    expect(screen.getByRole('combobox')).toBeTruthy()
  })

  it('asks the consignments API for the page, search and state, of every trade flow', async () => {
    mockGetAll.mockResolvedValue(onePage)
    const signal = new AbortController().signal

    await consignmentList.fetchPage({ offset: 50, limit: 50, q: 'tea', state: 'FINISHED' }, signal)
    expect(mockGetAll).toHaveBeenLastCalledWith(50, 50, 'FINISHED', undefined, 'tea', signal)

    await consignmentList.fetchPage({ offset: 0, limit: 50 }, signal)
    expect(mockGetAll).toHaveBeenLastCalledWith(0, 50, undefined, undefined, undefined, signal)
  })
})
