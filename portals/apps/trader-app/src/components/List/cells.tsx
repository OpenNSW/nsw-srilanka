import { Text } from '@radix-ui/themes'
import { readPointer } from '@/components/List/jsonPointer'
import type { ListCells, ListColumn, ListRow } from '@/components/List/types'
import { asText, formatDateValue } from '@/components/List/values'

// What a cell shows for a missing value. Custom cells use it too, so every
// list shows a missing value the same way.
export function EmptyCell() {
  return (
    <Text size="2" color="gray">
      -
    </Text>
  )
}

// A column's value on a row, shown the way the column's display says. A
// missing value shows as a dash. 'text' and 'date' are built in; any other
// display is a cell from `cells`, which the list's view supplies, so this
// knows nothing of what any list holds. One that isn't there shows as text.
export function ListCell({ row, column, cells }: { row: ListRow; column: ListColumn; cells?: ListCells }) {
  const value = readPointer(row, column.field)
  const text = asText(value)
  const display = column.display ?? 'text'

  if (display === 'date') {
    return (
      <Text size="2" color="gray">
        {formatDateValue(value)}
      </Text>
    )
  }

  const Custom = display === 'text' ? undefined : cells?.[display]
  if (Custom) return <Custom row={row} text={text} />

  return text ? <Text size="2">{text}</Text> : <EmptyCell />
}
