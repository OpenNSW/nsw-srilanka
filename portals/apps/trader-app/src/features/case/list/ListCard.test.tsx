import { render, screen, within } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { describe, expect, it, vi } from 'vitest'
import { ListCard } from '@/features/case/list/ListCard'
import type { Column } from '@/features/case/list/types'

vi.mock('react-i18next', async (importOriginal) => ({
  ...(await importOriginal<typeof import('react-i18next')>()),
  useTranslation: () => ({ t: (key: string) => key }),
}))

interface Row {
  id: string
  name: string
  state: string
}

const columns: Column<Row>[] = [
  { id: 'name', header: 'cases.list.table.id', cell: (row) => <strong>{row.name}</strong> },
  { id: 'state', header: 'cases.list.table.state', cell: (row) => row.state },
]

function renderCard(cardColumns: Column<Row>[]) {
  render(
    <MemoryRouter>
      <ul>
        <ListCard row={{ id: 'CS-1', name: 'Case CS-1', state: 'FINISHED' }} to="/cases/CS-1" columns={cardColumns} />
      </ul>
    </MemoryRouter>,
  )
  return screen.getByRole('link')
}

describe('ListCard', () => {
  it('heads the card with the first column and lists the others by their headers', () => {
    const card = renderCard(columns)

    expect(card.getAttribute('href')).toBe('/cases/CS-1')
    expect(card.firstElementChild?.textContent).toBe('Case CS-1')
    expect(within(card).getByRole('term').textContent).toBe('cases.list.table.state')
    expect(within(card).getByRole('definition').textContent).toBe('FINISHED')
    // The heading has no label.
    expect(within(card).queryByText('cases.list.table.id')).toBeNull()
  })

  it('has no list of details when the heading is the only column', () => {
    const card = renderCard(columns.slice(0, 1))

    expect(card.textContent).toBe('Case CS-1')
    expect(within(card).queryByRole('term')).toBeNull()
  })
})
