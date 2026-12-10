import { Theme } from '@radix-ui/themes'
import { render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { ListCell } from '@/components/List/cells'
import type { ListCells, ListColumn, ListDisplay } from '@/components/List/types'

// The keys are the text: what each test checks is which label shows, not its wording.
vi.mock('react-i18next', async (importOriginal) => ({
  ...(await importOriginal<typeof import('react-i18next')>()),
  useTranslation: () => ({ t: (key: string) => key }),
}))

const row = {
  id: 'CN-1',
  name: 'Shipment CN-1',
  flow: 'EXPORT',
  state: 'IN_PROGRESS',
  createdAt: '2026-06-15T12:00:00Z',
  note: 'Perishable',
  attributes: { flow: 'IMPORT' },
}

const cells: ListCells = {
  badge: ({ row: cellRow, text }) => (
    <b>
      badge:{cellRow.id}:{text ?? 'none'}
    </b>
  ),
}

function renderCell(field: string, display?: ListDisplay, cellRow: { id: string } = row) {
  const column: ListColumn = { id: 'c', labelKey: 'consignments.list.table.id', field, display }
  render(
    <Theme>
      <ListCell row={cellRow} column={column} cells={cells} />
    </Theme>,
  )
}

describe('ListCell', () => {
  describe('text', () => {
    it('shows the value', () => {
      renderCell('/note', 'text')

      expect(screen.getByText('Perishable')).toBeTruthy()
    })

    it('is the display when the column names none', () => {
      renderCell('/note')

      expect(screen.getByText('Perishable')).toBeTruthy()
    })

    it('shows a dash when the value is missing', () => {
      renderCell('/missing', 'text')

      expect(screen.getByText('-')).toBeTruthy()
    })
  })

  describe('date', () => {
    it('shows the date and time', () => {
      renderCell('/createdAt', 'date')

      expect(screen.getByText(/2026/)).toBeTruthy()
    })

    it('shows a dash when the value is missing', () => {
      renderCell('/missing', 'date')

      expect(screen.getByText('-')).toBeTruthy()
    })
  })

  describe('a display the view supplies', () => {
    it("is shown by the view's cell, given the row and the value as text", () => {
      renderCell('/note', 'badge')

      expect(screen.getByText('badge:CN-1:Perishable')).toBeTruthy()
    })

    it('is given no text when the value is missing', () => {
      renderCell('/missing', 'badge')

      expect(screen.getByText('badge:CN-1:none')).toBeTruthy()
    })

    it('shows as text when the view has no cell by that name', () => {
      renderCell('/note', 'unknown')

      expect(screen.getByText('Perishable')).toBeTruthy()
    })
  })
})
