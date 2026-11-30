import { ClockIcon, CubeIcon } from '@radix-ui/react-icons'
import { isAgencyMode } from '@/features/case/mode'
import type { DashboardCreatedToday, DashboardSummary } from '@/features/admin/types'
import { KpiTile } from '@/features/admin/components/dashboard/KpiTile'
import { QuickFindCard } from '@/features/admin/components/dashboard/QuickFindCard'
import { SectionError } from '@/features/admin/components/dashboard/SectionError'

const ICON_CLASS = 'w-4 h-4'

interface TileCopy {
  label: string
  value: (summary: DashboardSummary) => number
  detail: (summary: DashboardSummary) => string
}

// TNSW's first tile's detail: which flows the consignments created today are.
function createdTodayDetail({ byFlow }: DashboardCreatedToday): string {
  const exports = byFlow.EXPORT ?? 0
  const imports = byFlow.IMPORT ?? 0
  if (exports > 0 && imports > 0) return `${exports.toLocaleString()} exports · ${imports.toLocaleString()} imports`
  if (exports > 0) return 'Exports created since 00:00'
  if (imports > 0) return 'Imports created since 00:00'
  return 'Created since 00:00'
}

// TNSW counts consignments; an agency counts its own tasks.
const TILES: [TileCopy, TileCopy] = isAgencyMode
  ? [
      {
        label: 'Tasks today',
        value: (s) => s.createdToday.count,
        detail: (s) => `${s.inProgress.finishedToday.toLocaleString()} completed today`,
      },
      {
        label: 'Open tasks',
        value: (s) => s.inProgress.count,
        detail: (s) => `${s.inProgress.awaitingUser.toLocaleString()} waiting on officer`,
      },
    ]
  : [
      {
        label: 'Consignments today',
        value: (s) => s.createdToday.count,
        detail: (s) => createdTodayDetail(s.createdToday),
      },
      {
        label: 'In progress',
        value: (s) => s.inProgress.count,
        detail: (s) => `${s.inProgress.finishedToday.toLocaleString()} finished today`,
      },
    ]

const ICONS = [<CubeIcon key="today" className={ICON_CLASS} />, <ClockIcon key="open" className={ICON_CLASS} />]

interface KpiRowProps {
  // Null while loading or after a failure.
  summary: DashboardSummary | null
  error: boolean
  onRetry: () => void
}

// The dashboard's top row: the two KPI tiles, then the quick-find card. On a phone the tiles sit
// side by side above the card. A failed load replaces only the tiles, so the quick find still
// works.
export function KpiRow({ summary, error, onRetry }: KpiRowProps) {
  return (
    <div className="grid grid-cols-2 gap-3 md:grid-cols-[1fr_1fr_2.6fr] md:gap-4">
      {error ? (
        <SectionError onRetry={onRetry} className="col-span-2 self-start" />
      ) : (
        TILES.map((tile, i) => (
          <KpiTile
            key={tile.label}
            icon={ICONS[i]}
            label={tile.label}
            value={summary ? tile.value(summary) : null}
            detail={summary ? tile.detail(summary) : ''}
          />
        ))
      )}
      <div className="col-span-2 md:col-span-1">
        <QuickFindCard />
      </div>
    </div>
  )
}
