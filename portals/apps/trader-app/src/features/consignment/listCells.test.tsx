import { Theme } from '@radix-ui/themes'
import { render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { ListCell } from '@/components/List/cells'
import type { ListColumn } from '@/components/List/types'
import { consignmentListCells } from '@/features/consignment/listCells'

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

function renderCell(field: string, display: string) {
  const column: ListColumn = { id: 'c', labelKey: 'consignments.list.table.id', field, display }
  render(
    <Theme>
      <ListCell row={row} column={column} cells={consignmentListCells} />
    </Theme>,
  )
}

describe('consignmentListCells', () => {
  describe('name', () => {
    it('shows the name over the id', () => {
      renderCell('/name', 'name')

      expect(screen.getByText('Shipment CN-1')).toBeTruthy()
      expect(screen.getByText('CN-1')).toBeTruthy()
    })

    it('shows the id alone when there is no name', () => {
      renderCell('/missing', 'name')

      expect(screen.getByText('CN-1')).toBeTruthy()
      expect(screen.queryByText('Shipment CN-1')).toBeNull()
    })
  })

  describe('state', () => {
    it("shows the state's badge", () => {
      renderCell('/state', 'state')

      expect(screen.getByText('In Progress')).toBeTruthy()
    })

    it('shows a dash when the value is missing', () => {
      renderCell('/missing', 'state')

      expect(screen.getByText('-')).toBeTruthy()
    })
  })

  describe('tradeFlow', () => {
    it("shows the flow's badge", () => {
      renderCell('/flow', 'tradeFlow')

      expect(screen.getByText('consignments.tradeFlow.export')).toBeTruthy()
    })

    it('reads a value nested in the row', () => {
      renderCell('/attributes/flow', 'tradeFlow')

      expect(screen.getByText('consignments.tradeFlow.import')).toBeTruthy()
    })

    it('shows a dash when the value is missing', () => {
      renderCell('/missing', 'tradeFlow')

      expect(screen.getByText('-')).toBeTruthy()
      expect(screen.queryByText('consignments.tradeFlow.export')).toBeNull()
    })
  })
})
