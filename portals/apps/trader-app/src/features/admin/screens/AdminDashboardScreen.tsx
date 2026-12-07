import { Button } from '@radix-ui/themes'
import { ReloadIcon } from '@radix-ui/react-icons'
import { useDashboardSummary } from '@/features/admin/hooks'
import { formatClock } from '@/features/admin/components/dashboard/format'
import { KpiRow } from '@/features/admin/components/dashboard/KpiRow'
import { DASHBOARD_SUBTITLE } from '@/features/admin/components/search/copy'

// The admin's landing page (/admin): an operational overview of consignments, or an agency's
// cases, with a quick ID lookup. The search tab (/admin/search) has the full search. Every
// figure is read when the page opens; Refresh reads them again.
export function AdminDashboardScreen() {
  const summary = useDashboardSummary()

  return (
    <div className="p-4 md:p-6">
      <div className="max-w-7xl">
        <div className="mb-6 flex flex-wrap items-end justify-between gap-3">
          <div>
            <h1 className="text-xl font-semibold text-foreground">Dashboard</h1>
            <p className="mt-1 text-sm text-foreground-muted">{DASHBOARD_SUBTITLE}</p>
          </div>
          <div className="flex items-center gap-2 text-xs text-foreground-muted">
            <span aria-live="polite">
              {/* After a failed refresh the tiles show an error, so no "Updated" time beside it. */}
              {summary.isFetching
                ? 'Updating…'
                : !summary.error && summary.fetchedAt
                  ? `Updated ${formatClock(summary.fetchedAt)}`
                  : null}
            </span>
            <Button
              type="button"
              variant="ghost"
              color="gray"
              size="2"
              onClick={summary.refetch}
              disabled={summary.isFetching}
            >
              <ReloadIcon />
              Refresh
            </Button>
          </div>
        </div>
        <KpiRow summary={summary.summary} error={summary.error} onRetry={summary.refetch} />
      </div>
    </div>
  )
}
