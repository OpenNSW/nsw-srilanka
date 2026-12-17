import { Fragment } from 'react'
import { Link } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import type { Column } from '@/features/case/list/types'

interface ListCardProps<T> {
  row: T
  // Where the card opens.
  to: string
  columns: Column<T>[]
}

// A row of a list on a narrow screen, where the table's columns don't fit: a
// card that opens it. The first column is its heading; each other column is a
// label and value beneath. Its parent is a <ul>.
export function ListCard<T>({ row, to, columns }: ListCardProps<T>) {
  const { t } = useTranslation()
  const [heading, ...details] = columns

  return (
    <li>
      <Link
        to={to}
        className="block rounded-xl border border-border bg-app-surface px-4 py-3 transition-colors hover:bg-primary-subtle focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary"
      >
        {heading.cell(row)}
        {details.length > 0 && (
          <dl className="mt-2 grid grid-cols-[auto_1fr] items-center gap-x-3 gap-y-1.5 text-xs">
            {details.map((column) => (
              <Fragment key={column.id}>
                <dt className="text-foreground-muted">{t(column.header)}</dt>
                <dd>{column.cell(row)}</dd>
              </Fragment>
            ))}
          </dl>
        )}
      </Link>
    </li>
  )
}
