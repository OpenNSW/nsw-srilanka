import type { ReactNode } from 'react'
import type { ParseKeysWithoutVariables } from 'i18next'
import type { PaginatedResponse } from '@/services/types/common'

// A translation key. Typing the keys a list names checks them against the
// locale files at compile time, as the navigation's labelKey does.
export type MessageKey = ParseKeysWithoutVariables

// The states the state filter offers: the states a case can be in.
export type ListState = 'IN_PROGRESS' | 'FINISHED'

// One column of a list: its header, and what it shows for a row.
export interface Column<T> {
  id: string
  header: MessageKey
  cell: (row: T) => ReactNode
}

// A request for one page of a list, narrowed by its search text and state filter.
export interface ListParams {
  offset: number
  limit: number
  // The debounced search text; absent when the search box is empty.
  q?: string
  // Absent while the filter shows every state.
  state?: ListState
}

// What differs between the lists ListScreen shows: where the rows come from,
// what the page says and which columns it has.
export interface ListConfig<T extends { id: string }> {
  // Names the list's cached pages.
  queryKey: string
  fetchPage: (params: ListParams, signal: AbortSignal) => Promise<PaginatedResponse<T>>
  // Where a row opens.
  rowHref: (row: T) => string
  messages: {
    title: MessageKey
    loading: MessageKey
    error: MessageKey
    empty: MessageKey
    // Shown instead of empty while a search or the state filter narrows the list.
    emptyFiltered?: MessageKey
  }
  // The first column heads a row's card on a phone, and its table cell holds
  // the link keyboard users reach the row by.
  columns: Column<T>[]
  // Leave out for a list without a search box.
  search?: { placeholder: MessageKey }
  // Shows the IN_PROGRESS / FINISHED dropdown.
  stateFilter?: boolean
  // Rendered in the page header, e.g. a create button.
  actions?: ReactNode
}
