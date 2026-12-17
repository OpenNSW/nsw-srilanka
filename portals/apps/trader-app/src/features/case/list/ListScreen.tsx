import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useDebounce } from '@/hooks/useDebounce'
import { useQuery } from '@/hooks/useQuery'
import { LinkRow, LoadingOverlay, PageHeader, PageState, PaginationControl, RowLink, Surface, Table } from '@opennsw/ui'
import { ListCard } from '@/features/case/list/ListCard'
import { ListToolbar } from '@/features/case/list/ListToolbar'
import type { ListConfig } from '@/features/case/list/types'
import type { CaseState } from '@/features/case/types'

const PAGE_SIZE = 50
// How long the search text must rest before it is sent, so a request doesn't go out per keystroke.
const SEARCH_DEBOUNCE_MS = 400

// A page that lists rows, 50 at a time, with the search box, state filter and
// header actions its config asks for. The config says where the rows come from
// and what their columns show; this says everything else.
export function ListScreen<T extends { id: string }>({ config }: { config: ListConfig<T> }) {
  const { t } = useTranslation()
  const [page, setPage] = useState(0)

  const [searchText, setSearchText] = useState('')
  const debouncedSearchText = useDebounce(searchText, SEARCH_DEBOUNCE_MS)
  const [state, setState] = useState<CaseState | undefined>(undefined)

  // A new search starts again from the first page.
  const [prevDebouncedSearchText, setPrevDebouncedSearchText] = useState(debouncedSearchText)
  if (debouncedSearchText !== prevDebouncedSearchText) {
    setPrevDebouncedSearchText(debouncedSearchText)
    setPage(0)
  }

  const handleStateChange = (next: CaseState | undefined) => {
    setState(next)
    setPage(0)
  }

  const q = debouncedSearchText === '' ? undefined : debouncedSearchText
  const {
    data,
    error: loadError,
    isFetching: loading,
    refetch,
  } = useQuery(
    [config.queryKey, page, state, q],
    (signal) => config.fetchPage({ offset: page * PAGE_SIZE, limit: PAGE_SIZE, q, state }, signal),
    { keepPreviousData: true },
  )
  // A failure is not an empty list. Show no rows from the previous page.
  const rows = loadError ? [] : (data?.items ?? [])
  const totalCount = loadError ? 0 : (data?.total ?? 0)

  const narrowed = q !== undefined || state !== undefined
  const emptyMessage = narrowed ? (config.messages.emptyFiltered ?? config.messages.empty) : config.messages.empty

  return (
    <div style={{ minHeight: 'calc(100vh - var(--app-top-offset))' }} className="px-4 py-6 sm:px-6 lg:px-8">
      <PageHeader title={t(config.messages.title)} count={totalCount} actions={config.actions} />

      <Surface className="overflow-hidden">
        <ListToolbar
          searchPlaceholder={config.search?.placeholder}
          searchText={searchText}
          onSearchTextChange={setSearchText}
          loading={loading}
          stateFilter={config.stateFilter ?? false}
          state={state}
          onStateChange={handleStateChange}
        />

        <div className="relative min-h-[400px]">
          {loading && <LoadingOverlay message={t(config.messages.loading)} />}
          {loadError ? (
            <PageState variant="error" title={t(config.messages.error)} onRetry={() => void refetch()} />
          ) : rows.length === 0 ? (
            <PageState variant="empty" title={t(emptyMessage)} />
          ) : (
            <>
              <ul className="flex flex-col gap-3 p-4 md:hidden">
                {rows.map((row) => (
                  <ListCard key={row.id} row={row} to={config.rowHref(row)} columns={config.columns} />
                ))}
              </ul>
              <div className="hidden md:block">
                <Table>
                  <Table.Header>
                    {config.columns.map((column) => (
                      <Table.HeaderCell key={column.id}>{t(column.header)}</Table.HeaderCell>
                    ))}
                  </Table.Header>
                  <Table.Body>
                    {rows.map((row) => {
                      const href = config.rowHref(row)
                      return (
                        <LinkRow key={row.id} to={href}>
                          {config.columns.map((column, index) => (
                            <Table.Cell key={column.id}>
                              {/* The first cell holds the link keyboard users reach the row by. */}
                              {index === 0 ? <RowLink to={href}>{column.cell(row)}</RowLink> : column.cell(row)}
                            </Table.Cell>
                          ))}
                        </LinkRow>
                      )
                    })}
                  </Table.Body>
                </Table>
              </div>
            </>
          )}
        </div>
        <div className="bg-app-surface/60">
          <PaginationControl
            currentPage={page + 1}
            totalPages={Math.ceil(totalCount / PAGE_SIZE)}
            onPageChange={(p) => setPage(p - 1)}
            hasNext={(page + 1) * PAGE_SIZE < totalCount}
            hasPrev={page > 0}
            totalCount={totalCount}
          />
        </div>
      </Surface>
    </div>
  )
}
