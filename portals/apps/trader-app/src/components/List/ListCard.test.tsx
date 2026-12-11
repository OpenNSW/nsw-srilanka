import { Theme } from '@radix-ui/themes'
import { render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { describe, expect, it, vi } from 'vitest'
import { ListCard } from '@/components/List/ListCard'
import type { ListCells, ListColumn, ListRow } from '@/components/List/types'

// The keys are the text: what each test checks is which label shows, not its wording.
vi.mock('react-i18next', async (importOriginal) => ({
  ...(await importOriginal<typeof import('react-i18next')>()),
  useTranslation: () => ({ t: (key: string) => key }),
}))

// The cells a list's view would supply. The card knows no list's cells, so
// these stand in for them: a heading, and a badge that shows what it is given.
const cells: ListCells = {
  name: ({ row: cellRow, text }) => (
    <div>
      {text}
      <span>{cellRow.id}</span>
    </div>
  ),
  state: ({ text }) => (text ? <span>{text}</span> : <span>-</span>),
  tradeFlow: ({ text }) => (text ? <span>flow:{text}</span> : <span>-</span>),
}

const name: ListColumn = { id: 'name', labelKey: 'consignments.list.table.id', field: '/name', display: 'name' }
const flow: ListColumn = {
  id: 'flow',
  labelKey: 'consignments.list.table.tradeFlow',
  field: '/flow',
  display: 'tradeFlow',
}
const state: ListColumn = { id: 'state', labelKey: 'consignments.list.table.state', field: '/state', display: 'state' }
const created: ListColumn = {
  id: 'created',
  labelKey: 'consignments.list.table.created',
  field: '/createdAt',
  display: 'date',
}

const row = {
  id: 'CN-1',
  name: 'Shipment CN-1',
  flow: 'EXPORT',
  state: 'IN_PROGRESS',
  createdAt: '2026-06-15T12:00:00Z',
  note: 'Perishable',
}

// A row of any shape with an id, as a list's rows are.
function renderCard(columns: ListColumn[], cardRow: ListRow & Record<string, unknown> = row) {
  render(
    <Theme>
      <MemoryRouter>
        <ul>
          <ListCard row={cardRow} to="/consignments/CN-1" columns={columns} cells={cells} />
        </ul>
      </MemoryRouter>
    </Theme>,
  )
}

describe('ListCard', () => {
  it('is one link to the row', () => {
    renderCard([name, flow, state, created])

    const link = screen.getByRole('link')
    expect(link.getAttribute('href')).toBe('/consignments/CN-1')
    expect(link.textContent).toContain('Shipment CN-1')
    expect(link.textContent).toContain('CN-1')
  })

  it("shows a consignment's trade flow", () => {
    renderCard([name, flow, state, created])

    expect(screen.getByText('flow:EXPORT')).toBeTruthy()
  })

  it('leaves out a column the list does not have, as for a case, which has no trade flow', () => {
    renderCard([name, state, created])

    expect(screen.queryByText('flow:EXPORT')).toBeNull()
    expect(screen.queryByText('flow:IMPORT')).toBeNull()
  })

  it('leaves out a badge whose value is missing', () => {
    renderCard([name, flow, state, created], { ...row, flow: undefined })

    expect(screen.queryByText('flow:EXPORT')).toBeNull()
    expect(screen.queryByText('-')).toBeNull()
    expect(screen.getByText('IN_PROGRESS')).toBeTruthy()
  })

  it('shows a dash when there is no created time', () => {
    renderCard([name, state, created], { ...row, createdAt: undefined })

    expect(screen.getByText('-')).toBeTruthy()
  })

  it('shows the date as its own muted line', () => {
    renderCard([name, state, created])

    const date = screen.getByText(/2026/)
    expect(date.tagName).toBe('P')
    expect(date.className).toContain('text-foreground-muted')
  })

  it('shows a text column as a chip', () => {
    renderCard([name, { id: 'note', labelKey: 'consignments.list.table.id', field: '/note' }, state])

    expect(screen.getByText('Perishable')).toBeTruthy()
  })

  it('puts the date last whatever its column position', () => {
    renderCard([name, created, state])

    const text = screen.getByRole('link').textContent ?? ''
    expect(text.indexOf('IN_PROGRESS')).toBeGreaterThan(text.indexOf('Shipment CN-1'))
    expect(text.indexOf('2026')).toBeGreaterThan(text.indexOf('IN_PROGRESS'))
  })

  it('shows no heading when the list has no columns', () => {
    renderCard([])

    expect(screen.getByRole('link').textContent).toBe('')
  })
})
