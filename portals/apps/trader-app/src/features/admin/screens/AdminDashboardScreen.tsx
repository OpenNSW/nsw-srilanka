import { useState } from 'react'
import { Button } from '@radix-ui/themes'
import { ReloadIcon } from '@radix-ui/react-icons'
import { useDashboardAttention, useDashboardSummary } from '@/features/admin/hooks'
import { formatClock } from '@/features/admin/components/dashboard/format'
import { KpiRow } from '@/features/admin/components/dashboard/KpiRow'
import { DASHBOARD_SUBTITLE } from '@/features/admin/components/search/copy'
import { NeedsAttentionCard } from '@/features/admin/components/dashboard/NeedsAttentionCard'

// The admin's landing page (/admin): an operational overview of consignments, or an agency's
// cases, with a quick ID lookup and the work waiting on an admin. The search tab (/admin/search)
// has the full search. Every figure is read when the page opens; Refresh reads them all again.
export function AdminDashboardScreen() {
  const summary = useDashboardSummary()
  const [attentionPage, setAttentionPage] = useState(0)
  const attention = useDashboardAttention(attentionPage)

  // A refresh can empty the page on screen (its items were dealt with): go back to the first.
  if (attentionPage > 0 && !attention.isFetching && attention.page?.items.length === 0) {
    setAttentionPage(0)
  }

  const isFetching = summary.isFetching || attention.isFetching

  function refresh() {
    summary.refetch()
    attention.refetch()
  }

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
              {isFetching
                ? 'Updating…'
                : !summary.error && summary.fetchedAt
                  ? `Updated ${formatClock(summary.fetchedAt)}`
                  : null}
            </span>
            <Button type="button" variant="ghost" color="gray" size="2" onClick={refresh} disabled={isFetching}>
              <ReloadIcon />
              Refresh
            </Button>
          </div>
        </div>
        <KpiRow summary={summary.summary} error={summary.error} onRetry={summary.refetch} />
        <div className="mt-4">
          <NeedsAttentionCard attention={attention} page={attentionPage} onPageChange={setAttentionPage} />
        </div>
      </div>
    </div>
  )
}
