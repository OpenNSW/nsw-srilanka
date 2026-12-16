import { useNavigate } from 'react-router-dom'
import { LookupForm } from '@portals/ui'
import { ROUTES } from '@/constants'
import { useAdminConsignmentLookup } from '@/features/admin/hooks'
import { SEARCH_COPY } from '@/features/admin/components/search/copy'

// The admin search tab (/admin/search), where an admin opens a consignment, or an agency's case,
// that someone referred them to. Admins can't browse or list them: every lookup starts from an
// ID. A search looks the ID up first, so a missing ID or a failed lookup is reported here; a
// found one opens the debugger, at /admin/consignments/{id} in TNSW or /admin/cases/{id} in an
// agency.
export function AdminSearchScreen() {
  const navigate = useNavigate()
  // Opens the ID the server returned, encoded so an ID like "a/b" can't open another route.
  const lookup = useAdminConsignmentLookup(
    (found) => void navigate(ROUTES.ADMIN_CONSIGNMENT(encodeURIComponent(found.id))),
  )

  return (
    <div className="p-4 md:p-6">
      <div className="max-w-2xl">
        <h1 className="text-xl font-semibold text-foreground">{SEARCH_COPY.title}</h1>
        <p className="mt-1 mb-4 text-sm text-foreground-muted">{SEARCH_COPY.subtitle}</p>
        <LookupForm
          copy={SEARCH_COPY.lookup}
          autoFocus
          font="mono"
          onSearch={lookup.search}
          pending={lookup.isPending}
          status={lookup.status}
          onRetry={lookup.retry}
          onChange={lookup.clear}
        />
      </div>
    </div>
  )
}
