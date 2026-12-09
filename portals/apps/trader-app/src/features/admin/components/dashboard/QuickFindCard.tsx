import { Link, useNavigate } from 'react-router-dom'
import { LookupForm } from '@portals/ui'
import { ROUTES } from '@/constants'
import { useAdminConsignmentLookup } from '@/features/admin/hooks'
import { FROM_DASHBOARD } from '@/features/admin/debuggerBack'
import { QUICK_FIND_COPY, SEARCH_LINK_LABEL } from '@/features/admin/components/search/copy'

// The dashboard's ID lookup: the search tab's lookup in a card, with a link to that tab. It opens
// the debugger with FROM_DASHBOARD, so the debugger's back button returns to the dashboard.
export function QuickFindCard() {
  const navigate = useNavigate()
  // Opens the ID the server returned, encoded so an ID like "a/b" can't open another route.
  const lookup = useAdminConsignmentLookup(
    (found) => void navigate(ROUTES.ADMIN_CONSIGNMENT(encodeURIComponent(found.id)), { state: FROM_DASHBOARD }),
  )

  return (
    <LookupForm
      copy={QUICK_FIND_COPY}
      font="mono"
      onSearch={lookup.search}
      pending={lookup.isPending}
      status={lookup.status}
      onRetry={lookup.retry}
      onChange={lookup.clear}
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
