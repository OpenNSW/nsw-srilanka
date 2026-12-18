import { Text } from '@radix-ui/themes'
import type { ListConfig } from '@/features/case/list/types'
import { ROUTES } from '@/constants'
import { ConsignmentName } from '@/features/consignment/components/ConsignmentName'
import { ConsignmentStateBadge } from '@/features/consignment/components/ConsignmentStateBadge'
import { CreateConsignmentButton } from '@/features/consignment/components/CreateConsignmentButton'
import { TradeFlowBadge } from '@/features/consignment/components/TradeFlowBadge'
import { getAllConsignments } from '@/features/consignment/service'
import type { ConsignmentSummary } from '@/features/consignment/types'
import { formatDateTime } from '@/features/consignment/utils'

// The trader's consignments (TNSW mode), as ListScreen shows them.
export const consignmentList: ListConfig<ConsignmentSummary> = {
  queryKey: 'consignments',
  // Every trade flow: the list has no trade-flow filter.
  fetchPage: ({ offset, limit, q, state }, signal) => getAllConsignments(offset, limit, state, undefined, q, signal),
  rowHref: (row) => ROUTES.CONSIGNMENT_DETAIL(row.id),
  messages: {
    title: 'consignments.list.title',
    loading: 'consignments.list.loading',
    error: 'consignments.list.error.loadFailed',
    empty: 'consignments.list.empty.none',
    emptyFiltered: 'consignments.list.empty.filtered',
  },
  search: { placeholder: 'consignments.list.searchPlaceholder' },
  stateFilter: true,
  actions: <CreateConsignmentButton />,
  columns: [
    {
      id: 'name',
      header: 'consignments.list.table.id',
      cell: (row) => <ConsignmentName name={row.name} id={row.id} />,
    },
    { id: 'flow', header: 'consignments.list.table.tradeFlow', cell: (row) => <TradeFlowBadge flow={row.flow} /> },
    {
      id: 'state',
      header: 'consignments.list.table.state',
      cell: (row) => <ConsignmentStateBadge state={row.state} />,
    },
    {
      id: 'created',
      header: 'consignments.list.table.created',
      cell: (row) => (
        <Text size="2" color="gray">
          {row.createdAt ? formatDateTime(row.createdAt) : '-'}
        </Text>
      ),
    },
  ],
}
