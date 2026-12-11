import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useDebounce } from '@/hooks/useDebounce'
import { useQuery } from '@/hooks/useQuery'
import { LinkRow, LoadingOverlay, PageHeader, PageState, PaginationControl, RowLink, Surface, Table } from '@portals/ui'
import { ListCell } from '@/components/List/cells'
import { ListCard } from '@/components/List/ListCard'
import { ListToolbar } from '@/components/List/ListToolbar'
import type { ListView } from '@/components/List/types'

const PAGE_SIZE = 50
// How long the search text must rest before it is sent, so a request doesn't go out per keystroke.
const SEARCH_DEBOUNCE_MS = 400

// A page that lists rows, 50 at a time, with the search box, filters and
// create-style actions its view asks for. The view says where the rows come
// from and what they look like; this says everything else.
export function ListScreen({ view }: { view: ListView }) {
  const { t } = useTranslation()
  const [page, setPage] = useState(0)

  const [searchText, setSearchText] = useState('')
  const debouncedSearchText = useDebounce(searchText, SEARCH_DEBOUNCE_MS)
  // The chosen value of each filter that is on, by filter id.
  const [filters, setFilters] = useState<Record<string, string>>({})

  // A new search starts again from the first page.
  const [prevDebouncedSearchText, setPrevDebouncedSearchText] = useState(debouncedSearchText)
  if (debouncedSearchText !== prevDebouncedSearchText) {
    setPrevDebouncedSearchText(debouncedSearchText)
    setPage(0)
  }

  const handleFilterChange = (id: string, value: string | undefined) => {
    setFilters((current) => {
      const next = { ...current }
      if (value === undefined) {
        delete next[id]
      } else {
        next[id] = value
      }
      return next
    })
    setPage(0)
  }

  const {
    data,
    error: loadError,
    isFetching: loading,
    refetch,
  } = useQuery(
    [view.queryKey, page, filters, debouncedSearchText],
    (signal) =>
      view.fetchPage(
        {
          offset: page * PAGE_SIZE,
          limit: PAGE_SIZE,
          q: debouncedSearchText === '' ? undefined : debouncedSearchText,
          filters,
        },
        signal,
      ),
    { keepPreviousData: true },
  )
  // A failure is not an empty list. Show no rows from the previous page.
  const rows = loadError ? [] : (data?.items ?? [])
  const totalCount = loadError ? 0 : (data?.total ?? 0)

  const narrowed = debouncedSearchText !== '' || Object.keys(filters).length > 0
  const emptyMessage = narrowed ? (view.messages.emptyFiltered ?? view.messages.empty) : view.messages.empty

  const Actions = view.actions

  return (
    <div style={{ minHeight: 'calc(100vh - var(--app-top-offset))' }} className="px-4 py-6 sm:px-6 lg:px-8">
      <PageHeader title={t(view.messages.title)} count={totalCount} actions={Actions && <Actions />} />

      <Surface className="overflow-hidden">
        <ListToolbar
          search={view.search}
          searchText={searchText}
          onSearchTextChange={setSearchText}
          loading={loading}
          filters={view.filters}
          filterValues={filters}
          onFilterChange={handleFilterChange}
        />

        <div className="relative min-h-[400px]">
          {loading && <LoadingOverlay message={t(view.messages.loading)} />}
          {loadError ? (
            <PageState variant="error" title={t(view.messages.error)} onRetry={() => void refetch()} />
          ) : rows.length === 0 ? (
            <PageState variant="empty" title={t(emptyMessage)} />
          ) : (
            <>
              <ul className="flex flex-col gap-3 p-4 md:hidden">
                {rows.map((row) => (
                  <ListCard key={row.id} row={row} to={view.rowHref(row)} columns={view.columns} cells={view.cells} />
                ))}
              </ul>
              <div className="hidden md:block">
                <Table>
                  <Table.Header>
                    {view.columns.map((column) => (
                      <Table.HeaderCell key={column.id}>{t(column.labelKey)}</Table.HeaderCell>
                    ))}
                  </Table.Header>
                  <Table.Body>
                    {rows.map((row) => {
                      const href = view.rowHref(row)
                      return (
                        <LinkRow key={row.id} to={href}>
                          {view.columns.map((column, index) => (
                            <Table.Cell key={column.id}>
                              {/* The first cell holds the link that keyboard users reach the row by. */}
                              {index === 0 ? (
                                <RowLink to={href}>
                                  <ListCell row={row} column={column} cells={view.cells} />
                                </RowLink>
                              ) : (
                                <ListCell row={row} column={column} cells={view.cells} />
                              )}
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
