import { Skeleton } from '@radix-ui/themes'
import type { ReactNode } from 'react'

interface KpiTileProps {
  icon: ReactNode
  label: string
  // Null while loading: the tile shows skeletons instead.
  value: number | null
  detail: string
}

// One KPI: a label, a big number and a line of detail under it.
export function KpiTile({ icon, label, value, detail }: KpiTileProps) {
  const loading = value === null
  return (
    <section
      aria-label={label}
      aria-busy={loading || undefined}
      className="flex flex-col rounded-lg border border-border bg-app-surface p-5 shadow"
    >
      <div className="flex items-center gap-1.5 text-sm text-foreground-muted">
        <span aria-hidden>{icon}</span>
        {label}
      </div>
      {loading ? (
        <>
          <Skeleton className="mt-3" width="64px" height="26px" />
          <Skeleton className="mt-2.5" width="70%" height="10px" />
        </>
      ) : (
        <>
          <div className="mt-2 text-3xl font-semibold text-foreground tabular-nums">{value.toLocaleString()}</div>
          <div className="mt-1 text-sm text-foreground-muted">{detail}</div>
        </>
      )}
    </section>
  )
}
