import { EmptyCell } from '@/components/List'
import type { ListCells } from '@/components/List'
import { ConsignmentName } from '@/features/consignment/components/ConsignmentName'
import { ConsignmentStateBadge } from '@/features/consignment/components/ConsignmentStateBadge'
import { TradeFlowBadge } from '@/features/consignment/components/TradeFlowBadge'
import type { ConsignmentState, TradeFlow } from '@/features/consignment/types'

// The displays a consignment's or case's columns use beyond 'text' and 'date'.
// Both lists show consignment-shaped rows, so both use these.
export const consignmentListCells: ListCells = {
  name: ({ row, text }) => <ConsignmentName name={text} id={row.id} />,
  state: ({ text }) => (text ? <ConsignmentStateBadge state={text as ConsignmentState} /> : <EmptyCell />),
  tradeFlow: ({ text }) => (text ? <TradeFlowBadge flow={text as TradeFlow} /> : <EmptyCell />),
}
