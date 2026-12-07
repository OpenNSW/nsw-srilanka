import { useState } from 'react'
import { Button } from '@radix-ui/themes'
import { ReloadIcon } from '@radix-ui/react-icons'
import { ATTENTION_PAGE_SIZE, useDashboardAttention, useDashboardSummary } from '@/features/admin/hooks'
import { formatClock } from '@/features/admin/components/dashboard/format'
import { KpiRow } from '@/features/admin/components/dashboard/KpiRow'
import { DASHBOARD_SUBTITLE } from '@/features/admin/components/search/copy'
import { NeedsAttentionCard } from '@/features/admin/components/dashboard/NeedsAttentionCard'

// The later of two load times, either of which may be missing.
function latestOf(a: Date | null, b: Date | null): Date | null {
  if (!a || !b) return a ?? b
  return a > b ? a : b
}

// The admin's landing page (/admin): an operational overview of consignments, or an agency's
// cases, with a quick ID lookup and the work waiting on an admin. The search tab (/admin/search)
// has the full search. Every figure is read when the page opens; Refresh reads them all again.
//
// The screen owns the needs-attention list's page and whether it is expanded, and keeps them in
// step with what a load brought back: once the list fits on one page it collapses, and it goes
// back to the first page when the page on screen empties or the list collapses. An empty list
// stays where it is, since the card shows all clear and the first page has nothing more to show.
//
// The header's "Updated hh:mm" is the latest load of a section that isn't showing an error, so a
// failed section doesn't hold it back and a retried one moves it on. With both failed it is hidden.
export function AdminDashboardScreen() {
  const summary = useDashboardSummary()
  const [attentionPage, setAttentionPage] = useState(0)
  const [attentionExpanded, setAttentionExpanded] = useState(false)
  const attention = useDashboardAttention(attentionPage)

  const settled = !attention.isFetching && !attention.error ? attention.page : null
  if (settled) {
    if (attentionExpanded && settled.total <= ATTENTION_PAGE_SIZE) {
      setAttentionExpanded(false)
    }
    if (attentionPage > 0 && settled.total > 0 && (settled.items.length === 0 || !attentionExpanded)) {
      setAttentionPage(0)
    }
  }

  const isFetching = summary.isFetching || attention.isFetching
  const updatedAt = latestOf(summary.error ? null : summary.fetchedAt, attention.error ? null : attention.fetchedAt)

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
              {isFetching ? 'Updating…' : updatedAt ? `Updated ${formatClock(updatedAt)}` : null}
            </span>
            <Button type="button" variant="ghost" color="gray" size="2" onClick={refresh} disabled={isFetching}>
              <ReloadIcon />
              Refresh
            </Button>
          </div>
        </div>
        <KpiRow summary={summary.summary} error={summary.error} onRetry={summary.refetch} />
        <div className="mt-4">
          <NeedsAttentionCard
            attention={attention}
            page={attentionPage}
            onPageChange={setAttentionPage}
            expanded={attentionExpanded}
            onExpandedChange={setAttentionExpanded}
          />
        </div>
      </div>
    </div>
  )
}
