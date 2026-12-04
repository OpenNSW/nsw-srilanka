import { QuickFindCard } from '@/features/admin/components/dashboard/QuickFindCard'
import { DASHBOARD_SUBTITLE } from '@/features/admin/components/search/copy'

// The admin's landing page (/admin): an operational overview of consignments, or an agency's
// cases, with a quick ID lookup. The search tab (/admin/search) has the full search.
export function AdminDashboardScreen() {
  return (
    <div className="p-4 md:p-6">
      <div className="max-w-7xl">
        <div className="mb-6">
          <h1 className="text-xl font-semibold text-foreground">Dashboard</h1>
          <p className="mt-1 text-sm text-foreground-muted">{DASHBOARD_SUBTITLE}</p>
        </div>
        <QuickFindCard />
      </div>
    </div>
  )
}
