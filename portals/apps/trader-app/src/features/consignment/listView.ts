import { ROUTES } from '@/constants'
import { CreateConsignmentButton } from '@/features/consignment/components/CreateConsignmentButton'
import { getAllConsignments } from '@/features/consignment/service'
import type { ConsignmentState } from '@/features/consignment/types'
import type { ListFilter, ListView } from '@/components/List'
import { consignmentListCells } from '@/features/consignment/listCells'

const stateFilter: ListFilter = {
  id: 'state',
  placeholder: 'consignments.list.filter.statePlaceholder',
  allLabel: 'consignments.list.filter.allStates',
  options: [
    { value: 'IN_PROGRESS', labelKey: 'consignments.list.filter.inProgress' },
    { value: 'FINISHED', labelKey: 'consignments.list.filter.finished' },
  ],
}

// A trader's consignments: searchable, filterable by state, with a button to create one.
export const consignmentListView: ListView = {
  queryKey: 'consignments',
  fetchPage: ({ offset, limit, q, filters }, signal) =>
    getAllConsignments(
      offset,
      limit,
      (filters.state as ConsignmentState | undefined) ?? 'all',
      // Every trade flow: the list has no trade-flow filter.
      undefined,
      q ?? '',
      signal,
    ),
  rowHref: (row) => ROUTES.CONSIGNMENT_DETAIL(row.id),
  messages: {
    title: 'consignments.list.title',
    loading: 'consignments.list.loading',
    error: 'consignments.list.error.loadFailed',
    empty: 'consignments.list.empty.none',
    emptyFiltered: 'consignments.list.empty.filtered',
  },
  actions: CreateConsignmentButton,
  search: { placeholder: 'consignments.list.searchPlaceholder' },
  filters: [stateFilter],
  cells: consignmentListCells,
  columns: [
    { id: 'consignment', labelKey: 'consignments.list.table.id', field: '/name', display: 'name' },
    { id: 'flow', labelKey: 'consignments.list.table.tradeFlow', field: '/flow', display: 'tradeFlow' },
    { id: 'state', labelKey: 'consignments.list.table.state', field: '/state', display: 'state' },
    { id: 'created', labelKey: 'consignments.list.table.created', field: '/createdAt', display: 'date' },
  ],
}
