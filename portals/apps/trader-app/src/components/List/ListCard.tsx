import { Link } from 'react-router-dom'
import { ListCell } from '@/components/List/cells'
import { readPointer } from '@/components/List/jsonPointer'
import type { ListCells, ListColumn, ListRow } from '@/components/List/types'
import { asText, formatDateValue } from '@/components/List/values'

interface ListCardProps {
  row: ListRow
  // Where the card opens.
  to: string
  columns: ListColumn[]
  cells?: ListCells
}

// A row in a list on a narrow screen, where the table's columns don't fit: a
// card that opens it. Its parent is a <ul>.
//
// The columns' displays set the layout, not their order: the first column is
// the heading, each other column with a value is a badge or text beneath it,
// and each date column is a line of its own at the bottom.
export function ListCard({ row, to, columns, cells }: ListCardProps) {
  const [heading, ...others] = columns
  const dates = others.filter((column) => column.display === 'date')
  const chips = others.filter(
    (column) => column.display !== 'date' && asText(readPointer(row, column.field)) !== undefined,
  )

  return (
    <li>
      <Link
        to={to}
        className="block rounded-xl border border-border bg-app-surface px-4 py-3 transition-colors hover:bg-primary-subtle focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary"
      >
        {heading && <ListCell row={row} column={heading} cells={cells} />}
        {chips.length > 0 && (
          <div className="mt-2 flex flex-wrap items-center gap-2">
            {chips.map((column) => (
              <ListCell key={column.id} row={row} column={column} cells={cells} />
            ))}
          </div>
        )}
        {dates.map((column) => (
          <p key={column.id} className="mt-1.5 text-xs text-foreground-muted">
            {formatDateValue(readPointer(row, column.field))}
          </p>
        ))}
      </Link>
    </li>
  )
}
