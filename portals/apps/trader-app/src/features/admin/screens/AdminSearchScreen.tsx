import { useAdminIdSearch } from '@/features/admin/hooks'
import { ConsignmentSearchCard } from '@/features/admin/components/search/ConsignmentSearchCard'
import { SEARCH_COPY } from '@/features/admin/components/search/copy'

// The admin search tab (/admin/search), where an admin opens a consignment, or an agency's case,
// that someone referred them to. Admins can't browse or list them: every lookup starts from an
// ID. See useAdminIdSearch for what a search does.
export function AdminSearchScreen() {
  const { search, retry, reset, status, isPending } = useAdminIdSearch()

  return (
    <div className="p-4 md:p-6">
      <div className="max-w-2xl">
        <h1 className="text-xl font-semibold text-foreground">{SEARCH_COPY.title}</h1>
        <p className="mt-1 mb-4 text-sm text-foreground-muted">{SEARCH_COPY.subtitle}</p>
        <ConsignmentSearchCard
          copy={SEARCH_COPY}
          onSearch={search}
          pending={isPending}
          status={status}
          onRetry={retry}
          onChange={reset}
        />
      </div>
    </div>
  )
}
