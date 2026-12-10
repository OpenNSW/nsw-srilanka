import type { StatusTone } from '@portals/ui'
import type { ConsignmentState } from './types'
import i18n from '@/i18n'
import { humanizeStatus } from '@/utils/formatStatus'

/**
 * The StatusBadge tone for a consignment state. In progress is info, as an
 * in-progress task is (workflowStatusTone), so the same label never shows in
 * two colors on one page.
 */
export function getStateTone(state: ConsignmentState): StatusTone {
  switch (state) {
    case 'IN_PROGRESS':
      return 'info'
    case 'FINISHED':
      return 'success'
    default:
      return 'neutral'
  }
}

/**
 * Format a consignment state for display
 * Converts underscore-separated uppercase to title case with spaces
 * Example: IN_PROGRESS -> In Progress
 */
export function formatState(state: ConsignmentState): string {
  switch (state) {
    case 'IN_PROGRESS':
      return i18n.t('consignments.state.inProgress')
    case 'FINISHED':
      return i18n.t('consignments.state.finished')
    default:
      return humanizeStatus(state)
  }
}
