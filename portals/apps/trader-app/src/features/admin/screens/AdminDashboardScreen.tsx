import { useNavigate } from 'react-router-dom'
import { isAgencyMode } from '@/features/case/mode'
import { ROUTES } from '@/constants'
import { useAdminConsignmentLookup } from '@/features/admin/hooks'
import { LookupForm, type LookupFormCopy } from '@portals/ui'

// The screen's heading and the lookup's wording, per mode.
interface SearchCopy {
  title: string
  subtitle: string
  lookup: LookupFormCopy
}

const CONSIGNMENT_COPY: SearchCopy = {
  title: 'Consignment search',
  subtitle: 'Open a consignment a trader has referred you to.',
  lookup: {
    label: 'Consignment ID',
    placeholder: 'e.g. 0b6f3c2e-…',
    helper: 'Traders find this ID on their consignment list and detail screens. Exact match only.',
    notFound: 'Consignment not found. Check the ID with the trader.',
    error: "Couldn't look up the consignment. Please try again.",
  },
}

const CASE_COPY: SearchCopy = {
  title: 'Case search',
  subtitle: 'Open a case you have been referred to.',
  lookup: {
    label: 'Case ID',
    placeholder: 'e.g. 0b6f3c2e-…',
    helper: 'The ID is shown on the case list and detail screens. Exact match only.',
    notFound: 'Case not found. Check the ID and try again.',
    error: "Couldn't look up the case. Please try again.",
  },
}

const SEARCH_COPY = isAgencyMode ? CASE_COPY : CONSIGNMENT_COPY

// The admin's landing page (/admin), where an admin opens a consignment, or an agency's case,
// that someone referred them to. Admins can't browse or list them: every lookup starts from an
// ID. A search looks the ID up first, so a missing ID or a failed lookup is reported here; a
// found one opens the debugger, at /admin/consignments/{id} in TNSW or /admin/cases/{id} in an
// agency.
export function AdminDashboardScreen() {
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
