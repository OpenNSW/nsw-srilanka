import type { ComponentType } from 'react'
import type { ParseKeysWithoutVariables } from 'i18next'
import type { PaginatedResponse } from '@/services/types/common'

// A translation key. Typing the keys a view names checks them against the
// locale files at compile time, as the navigation's labelKey does.
export type MessageKey = ParseKeysWithoutVariables

// A request for one page of a list, narrowed by its search text and filters.
export interface ListParams {
  offset: number
  limit: number
  // The debounced search text; absent when the search box is empty.
  q?: string
  // The chosen value of each filter set to something other than "all", by filter id.
  filters: Record<string, string>
}

// The least a list needs of a row. Every other value a column shows is read
// from the row by pointer, so a row of any shape can be listed.
export interface ListRow {
  id: string
}

// How a column shows its value: 'text' or 'date', which every list has, or the
// name of a cell the list's view supplies in ListView.cells. A name the view
// doesn't supply shows as text.
export type ListDisplay = string

// What a cell is given: the row, and the column's value in it as text (see asText).
export interface ListCellProps {
  row: ListRow
  text: string | undefined
}

// Shows one value of a row, for a display the engine has no case for.
export type ListCellRenderer = ComponentType<ListCellProps>

// A list's own cells, by the display name a column asks for.
export type ListCells = Record<string, ListCellRenderer>

export interface ListColumn {
  id: string
  // The header's translation key.
  labelKey: MessageKey
  // A JSON Pointer to the value in the row, e.g. '/flow'.
  field: string
  // 'text' when absent.
  display?: ListDisplay
}

// A dropdown that narrows the list to the rows with one of its values. Its
// first item, allLabel, leaves the list unfiltered.
export interface ListFilter {
  // The key of the chosen value in ListParams.filters.
  id: string
  placeholder: MessageKey
  allLabel: MessageKey
  options: { value: string; labelKey: MessageKey }[]
}

// What differs between the lists ListScreen can show: where its rows come
// from, what they say and which columns they have. columns, search and
// filters hold only data, so they can be read from a file.
export interface ListView {
  // Names the list's cached pages.
  queryKey: string
  fetchPage: (params: ListParams, signal: AbortSignal) => Promise<PaginatedResponse<ListRow>>
  // Where a row opens.
  rowHref: (row: ListRow) => string
  messages: {
    title: MessageKey
    loading: MessageKey
    error: MessageKey
    empty: MessageKey
    // Shown instead of empty while a search or filter is active.
    emptyFiltered?: MessageKey
  }
  // Rendered in the page header.
  actions?: ComponentType
  // Leave out for a list without a search box.
  search?: { placeholder: MessageKey }
  // Leave out for a list without dropdowns.
  filters?: ListFilter[]
  columns: ListColumn[]
  // The cells for the displays the columns use beyond 'text' and 'date'.
  cells?: ListCells
}
