import { Text } from '@radix-ui/themes'
import type { ListConfig } from '@/features/case/list/types'
import { ROUTES } from '@/constants'
import { getCases } from '@/features/case/service'
import type { CaseSummary } from '@/features/case/types'
import { ConsignmentName } from '@/features/consignment/components/ConsignmentName'
import { ConsignmentStateBadge } from '@/features/consignment/components/ConsignmentStateBadge'
import { formatDateTime } from '@/features/consignment/utils'

// The officer's cases (agency mode), as ListScreen shows them. A case's name is
// the trader company that applied, which the agency's config.yaml copies in.
export const caseList: ListConfig<CaseSummary> = {
  queryKey: 'cases',
  fetchPage: getCases,
  rowHref: (row) => ROUTES.CONSIGNMENT_DETAIL(row.id),
  messages: {
    title: 'cases.list.title',
    loading: 'cases.list.loading',
    error: 'cases.list.error',
    empty: 'cases.list.empty',
    emptyFiltered: 'cases.list.emptyFiltered',
  },
  search: { placeholder: 'cases.list.searchPlaceholder' },
  stateFilter: true,
  columns: [
    { id: 'name', header: 'cases.list.table.id', cell: (row) => <ConsignmentName name={row.name} id={row.id} /> },
    { id: 'state', header: 'cases.list.table.state', cell: (row) => <ConsignmentStateBadge state={row.state} /> },
    {
      id: 'created',
      header: 'cases.list.table.created',
      cell: (row) => (
        <Text size="2" color="gray">
          {row.createdAt ? formatDateTime(row.createdAt) : '-'}
        </Text>
      ),
    },
  ],
}
