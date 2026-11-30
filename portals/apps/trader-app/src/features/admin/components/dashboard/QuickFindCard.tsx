import { Link } from 'react-router-dom'
import { ROUTES } from '@/constants'
import { useAdminIdSearch } from '@/features/admin/hooks'
import { FROM_DASHBOARD } from '@/features/admin/debuggerBack'
import { ConsignmentSearchCard } from '@/features/admin/components/search/ConsignmentSearchCard'
import { QUICK_FIND_COPY, SEARCH_LINK_LABEL } from '@/features/admin/components/search/copy'

// The dashboard's ID lookup: the search tab's lookup in a card, with a link to that tab. It opens
// the debugger with FROM_DASHBOARD, so the debugger's back button returns to the dashboard.
export function QuickFindCard() {
  const { search, retry, reset, status, isPending } = useAdminIdSearch(FROM_DASHBOARD)

  return (
    <ConsignmentSearchCard
      copy={QUICK_FIND_COPY}
      onSearch={search}
      pending={isPending}
      status={status}
      onRetry={retry}
      onChange={reset}
      footer={
        <Link
          to={ROUTES.ADMIN_SEARCH}
          className="mt-3 inline-flex items-center text-sm font-medium text-primary-strong hover:underline"
        >
          {SEARCH_LINK_LABEL}
        </Link>
      }
    />
  )
}
