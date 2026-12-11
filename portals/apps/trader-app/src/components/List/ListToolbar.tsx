import type { ChangeEvent } from 'react'
import { Select, Spinner, TextField } from '@radix-ui/themes'
import { MagnifyingGlassIcon } from '@radix-ui/react-icons'
import { useTranslation } from 'react-i18next'
import type { ListView } from '@/components/List/types'

// The dropdown item that leaves a filter off. Radix gives no empty value to an
// item, so it needs one of its own, which no filter option may use.
const ALL = 'all'

interface ListToolbarProps {
  search: ListView['search']
  searchText: string
  onSearchTextChange: (text: string) => void
  // While a page loads, a spinner replaces the search icon if there is text to search for.
  loading: boolean
  filters: ListView['filters']
  // The chosen value of each filter, by id. A filter with none chosen is off.
  filterValues: Record<string, string>
  // The value is undefined when the filter is turned off.
  onFilterChange: (id: string, value: string | undefined) => void
}

// The search box and filter dropdowns above a list. A list with neither has no toolbar.
export function ListToolbar({
  search,
  searchText,
  onSearchTextChange,
  loading,
  filters,
  filterValues,
  onFilterChange,
}: ListToolbarProps) {
  const { t } = useTranslation()
  const hasFilters = filters !== undefined && filters.length > 0
  if (!search && !hasFilters) return null

  return (
    <div className="p-4 bg-app-surface/60">
      <div className="flex flex-col md:flex-row gap-4">
        {search && (
          <div className="flex-1">
            <TextField.Root
              size="2"
              placeholder={t(search.placeholder)}
              value={searchText}
              onChange={(e: ChangeEvent<HTMLInputElement>) => onSearchTextChange(e.target.value)}
            >
              <TextField.Slot>
                {loading && searchText !== '' ? <Spinner size="1" /> : <MagnifyingGlassIcon height="16" width="16" />}
              </TextField.Slot>
            </TextField.Root>
          </div>
        )}
        {hasFilters && (
          <div className="grid grid-cols-1 gap-3 sm:flex sm:flex-wrap">
            {filters.map((filter) => (
              <Select.Root
                key={filter.id}
                value={filterValues[filter.id] ?? ALL}
                onValueChange={(value: string) => onFilterChange(filter.id, value === ALL ? undefined : value)}
              >
                <Select.Trigger placeholder={t(filter.placeholder)} />
                <Select.Content>
                  <Select.Item value={ALL}>{t(filter.allLabel)}</Select.Item>
                  {filter.options.map((option) => (
                    <Select.Item key={option.value} value={option.value}>
                      {t(option.labelKey)}
                    </Select.Item>
                  ))}
                </Select.Content>
              </Select.Root>
            ))}
          </div>
        )}
      </div>
    </div>
  )
}
