import type { ListView } from '@/components/List'
import { ROUTES } from '@/constants'
import { getCases } from '@/features/case/service'
import { consignmentListCells } from '@/features/consignment/listCells'

// An agency officer's cases: every case they may see. Officers don't create
// cases, and the cases API takes no search text or filters, so the list has
// neither a create button nor a toolbar.
export const caseListView: ListView = {
  queryKey: 'cases',
  fetchPage: ({ offset, limit }, signal) => getCases(offset, limit, signal),
  rowHref: (row) => ROUTES.CONSIGNMENT_DETAIL(row.id),
  messages: {
    title: 'cases.list.title',
    loading: 'cases.list.loading',
    error: 'cases.list.error',
    empty: 'cases.list.empty',
  },
  columns: [
    { id: 'case', labelKey: 'cases.list.table.id', field: '/name', display: 'name' },
    { id: 'state', labelKey: 'cases.list.table.state', field: '/state', display: 'state' },
    { id: 'created', labelKey: 'cases.list.table.created', field: '/createdAt', display: 'date' },
  ],
  // A case is listed with the cells a consignment is.
  cells: consignmentListCells,
}
