import type { ChangeEvent } from 'react'
import { Select, Spinner, TextField } from '@radix-ui/themes'
import { MagnifyingGlassIcon } from '@radix-ui/react-icons'
import { useTranslation } from 'react-i18next'
import type { MessageKey } from '@/features/case/list/types'
import type { CaseState } from '@/features/case/types'

// The dropdown item that shows every state. Radix gives no item an empty
// value, so it needs one of its own, which no state may use.
const ALL_STATES = 'all'

const STATE_OPTIONS: { value: CaseState; labelKey: MessageKey }[] = [
  { value: 'IN_PROGRESS', labelKey: 'common.stateFilter.inProgress' },
  { value: 'FINISHED', labelKey: 'common.stateFilter.finished' },
]

interface ListToolbarProps {
  // Leave out for a list without a search box.
  searchPlaceholder?: MessageKey
  searchText: string
  onSearchTextChange: (text: string) => void
  // While a page loads, a spinner replaces the search icon if there is text to search for.
  loading: boolean
  stateFilter: boolean
  // undefined while every state is shown.
  state: CaseState | undefined
  onStateChange: (state: CaseState | undefined) => void
}

// The search box and state dropdown above a list. A list with neither has no toolbar.
export function ListToolbar({
  searchPlaceholder,
  searchText,
  onSearchTextChange,
  loading,
  stateFilter,
  state,
  onStateChange,
}: ListToolbarProps) {
  const { t } = useTranslation()
  if (searchPlaceholder === undefined && !stateFilter) return null

  return (
    <div className="p-4 bg-app-surface/60">
      <div className="flex flex-col md:flex-row gap-4">
        {searchPlaceholder !== undefined && (
          <div className="flex-1">
            <TextField.Root
              size="2"
              placeholder={t(searchPlaceholder)}
              value={searchText}
              onChange={(e: ChangeEvent<HTMLInputElement>) => onSearchTextChange(e.target.value)}
            >
              <TextField.Slot>
                {loading && searchText !== '' ? <Spinner size="1" /> : <MagnifyingGlassIcon height="16" width="16" />}
              </TextField.Slot>
            </TextField.Root>
          </div>
        )}
        {stateFilter && (
          <div className="grid grid-cols-1 gap-3 sm:flex sm:flex-wrap">
            <Select.Root
              value={state ?? ALL_STATES}
              onValueChange={(value: string) => onStateChange(STATE_OPTIONS.find((o) => o.value === value)?.value)}
            >
              <Select.Trigger placeholder={t('common.stateFilter.placeholder')} />
              <Select.Content>
                <Select.Item value={ALL_STATES}>{t('common.stateFilter.all')}</Select.Item>
                {STATE_OPTIONS.map((option) => (
                  <Select.Item key={option.value} value={option.value}>
                    {t(option.labelKey)}
                  </Select.Item>
                ))}
              </Select.Content>
            </Select.Root>
          </div>
        )}
      </div>
    </div>
  )
}
