import { Link } from 'react-router-dom'
import { Badge, Button, Skeleton } from '@radix-ui/themes'
import { CheckIcon, ChevronRightIcon } from '@radix-ui/react-icons'
import { CopyButton, PaginationControl } from '@portals/ui'
import { ROUTES } from '@/constants'
import { isAgencyMode } from '@/features/case/mode'
import type { AttentionItem, AttentionReason } from '@/features/admin/types'
import { ATTENTION_PAGE_SIZE, type UseDashboardAttentionResult } from '@/features/admin/hooks'
import { formatAge, shortId } from '@/features/admin/components/dashboard/format'
import { FROM_DASHBOARD } from '@/features/admin/debuggerBack'
import { SectionError } from '@/features/admin/components/dashboard/SectionError'

// A failed task is solid, so it stands apart from a rejection in the same red.
const REASON_BADGE: Record<AttentionReason, { label: string; color: 'amber' | 'red'; variant: 'soft' | 'solid' }> = {
  ON_HOLD: { label: 'On hold', color: 'amber', variant: 'soft' },
  TASK_FAILED: { label: 'Failed', color: 'red', variant: 'solid' },
  ASYCUDA_REJECTED: { label: 'ASYCUDA rejected', color: 'red', variant: 'soft' },
}

const ID_HEADING = isAgencyMode ? 'Case' : 'Consignment'
const ID_LABEL = `${ID_HEADING} ID`
const SKELETON_ROWS = 5

// The debugger for an item's consignment (a case in an agency). Encoded so an ID like "a/b"
// can't open another route. Its links pass FROM_DASHBOARD, so the debugger's back button returns
// here.
function debuggerPath(item: AttentionItem): string {
  return ROUTES.ADMIN_CONSIGNMENT(encodeURIComponent(item.caseId))
}

function ReasonBadge({ reason }: { reason: AttentionReason }) {
  const { label, color, variant } = REASON_BADGE[reason]
  return (
    <Badge color={color} variant={variant}>
      {label}
    </Badge>
  )
}

function AgencyBadge({ agency }: { agency?: string }) {
  if (!agency) return null
  return (
    <Badge color="gray" variant="soft" radius="full">
      {agency}
    </Badge>
  )
}

// The ID, cut short to fit, with a button that copies all of it. The button sits above a phone
// row's stretched link (see ItemList), so a tap on it copies instead of opening the debugger.
function ItemId({ id }: { id: string }) {
  return (
    <span className="inline-flex items-center gap-1">
      <span className="font-mono text-xs text-foreground" title={id}>
        {shortId(id)}
      </span>
      <span className="relative z-10 inline-flex">
        <CopyButton value={id} label={ID_LABEL} />
      </span>
    </span>
  )
}

const CELL = 'px-5 py-3'
const HEADER_CELL = 'px-5 h-9 text-left text-xs font-medium text-foreground-muted'

// Wider screens: a table, each row with an Open button. In an agency every task is its own, so
// there's no Agency column.
function ItemTable({ items, loading, now }: { items: AttentionItem[]; loading: boolean; now: Date }) {
  return (
    <div className="hidden md:block">
      <table className="w-full table-fixed text-sm">
        <colgroup>
          <col className="w-44" />
          <col className="w-40" />
          <col />
          {!isAgencyMode && <col className="w-32" />}
          <col className="w-24" />
          <col className="w-24" />
        </colgroup>
        <thead>
          <tr className="border-t border-border bg-app-surface-muted">
            <th scope="col" className={HEADER_CELL}>
              Reason
            </th>
            <th scope="col" className={HEADER_CELL}>
              {ID_HEADING}
            </th>
            <th scope="col" className={HEADER_CELL}>
              Task
            </th>
            {!isAgencyMode && (
              <th scope="col" className={HEADER_CELL}>
                Agency
              </th>
            )}
            <th scope="col" className={HEADER_CELL}>
              Waiting
            </th>
            <th scope="col" className={HEADER_CELL}>
              <span className="sr-only">Action</span>
            </th>
          </tr>
        </thead>
        <tbody>
          {loading
            ? Array.from({ length: SKELETON_ROWS }, (_, i) => (
                <tr key={i} className="h-12 border-t border-border">
                  <td className={CELL} colSpan={isAgencyMode ? 5 : 6}>
                    <Skeleton height="16px" />
                  </td>
                </tr>
              ))
            : items.map((item) => (
                <tr key={`${item.reason}:${item.itemId}`} className="border-t border-border">
                  <td className={CELL}>
                    <ReasonBadge reason={item.reason} />
                  </td>
                  <td className={CELL}>
                    <ItemId id={item.caseId} />
                  </td>
                  <td className={`${CELL} truncate text-foreground`} title={item.taskName}>
                    {item.taskName}
                  </td>
                  {!isAgencyMode && (
                    <td className={CELL}>
                      <AgencyBadge agency={item.agency} />
                    </td>
                  )}
                  <td className={`${CELL} whitespace-nowrap text-foreground-muted tabular-nums`}>
                    {formatAge(item.since, now)}
                  </td>
                  <td className={`${CELL} text-right`}>
                    <Button variant="outline" color="gray" size="1" asChild>
                      <Link to={debuggerPath(item)} state={FROM_DASHBOARD} aria-label={`Open ${item.caseId}`}>
                        Open
                        <ChevronRightIcon />
                      </Link>
                    </Button>
                  </td>
                </tr>
              ))}
        </tbody>
      </table>
    </div>
  )
}

// Phones: a stacked row per item. The row's link stretches over the whole row, so a tap anywhere
// opens the debugger; the copy button sits above it, since a button can't go inside a link.
function ItemList({ items, loading, now }: { items: AttentionItem[]; loading: boolean; now: Date }) {
  return (
    <ul className="md:hidden">
      {loading
        ? Array.from({ length: SKELETON_ROWS }, (_, i) => (
            <li key={i} className="space-y-2 border-t border-border px-4 py-3.5">
              <Skeleton width="60%" height="12px" />
              <Skeleton width="80%" height="10px" />
            </li>
          ))
        : items.map((item) => (
            <li
              key={`${item.reason}:${item.itemId}`}
              className="relative flex items-center gap-3 border-t border-border px-4 py-3 hover:bg-app-surface-muted"
            >
              <div className="min-w-0 flex-1 space-y-1.5">
                <div className="flex items-center gap-2">
                  <ReasonBadge reason={item.reason} />
                  <ItemId id={item.caseId} />
                </div>
                <Link
                  to={debuggerPath(item)}
                  state={FROM_DASHBOARD}
                  className="block truncate text-sm text-foreground-muted after:absolute after:inset-0 focus-visible:outline-none focus-visible:after:ring-2 focus-visible:after:ring-inset focus-visible:after:ring-primary"
                >
                  {[item.taskName, item.agency, formatAge(item.since, now)].filter(Boolean).join(' · ')}
                </Link>
              </div>
              <ChevronRightIcon aria-hidden className="shrink-0 text-foreground-muted" />
            </li>
          ))}
    </ul>
  )
}

function AllClear() {
  return (
    <div className="flex flex-col items-center gap-3 border-t border-border py-12">
      <div className="grid h-10 w-10 place-items-center rounded-full bg-success-subtle text-success-strong">
        <CheckIcon width="18" height="18" />
      </div>
      <p className="text-sm font-medium text-foreground">Nothing needs attention right now.</p>
    </div>
  )
}

interface NeedsAttentionCardProps {
  attention: UseDashboardAttentionResult
  // The page on screen, counting from 0, and how to move it.
  page: number
  onPageChange: (page: number) => void
  expanded: boolean
  onExpandedChange: (expanded: boolean) => void
}

// The dashboard's needs-attention list: tasks parked for an admin (or failed while parked) and,
// in TNSW, consignments ASYCUDA rejected a declaration for, newest first. It shows its first page; "View all" pages
// through the rest in place. The dashboard owns the page and whether the list is expanded; the
// pager shows only while there is more than a page, so it can't outlast "Show less".
export function NeedsAttentionCard({
  attention,
  page,
  onPageChange,
  expanded,
  onExpandedChange,
}: NeedsAttentionCardProps) {
  const now = new Date()
  const items = attention.page?.items ?? []
  const total = attention.page?.total ?? 0
  const showCount = !attention.loading && !attention.error && total > 0
  const canExpand = !attention.error && total > ATTENTION_PAGE_SIZE

  function toggleExpanded() {
    if (expanded) onPageChange(0)
    onExpandedChange(!expanded)
  }

  return (
    <section
      aria-labelledby="needs-attention-title"
      aria-busy={attention.isFetching || undefined}
      className="overflow-hidden rounded-lg border border-border bg-app-surface shadow"
    >
      <div className="flex h-14 items-center gap-2 px-5">
        <h2 id="needs-attention-title" className="text-base font-semibold text-foreground">
          Needs attention
        </h2>
        {showCount && (
          <span
            aria-label={`${total} items`}
            className="grid h-5 min-w-[22px] place-items-center rounded-full bg-error-subtle px-1.5 text-xs font-semibold text-error-strong tabular-nums"
          >
            {total.toLocaleString()}
          </span>
        )}
        {canExpand && (
          <button
            type="button"
            onClick={toggleExpanded}
            aria-expanded={expanded}
            className="ml-auto cursor-pointer text-sm font-medium text-primary-strong hover:underline"
          >
            {expanded ? 'Show less' : 'View all →'}
          </button>
        )}
      </div>

      {attention.error ? (
        <div className="border-t border-border p-5">
          <SectionError onRetry={attention.refetch} />
        </div>
      ) : !attention.loading && items.length === 0 ? (
        <AllClear />
      ) : (
        <>
          <ItemTable items={items} loading={attention.loading} now={now} />
          <ItemList items={items} loading={attention.loading} now={now} />
          {expanded && canExpand && (
            <div className="border-t border-border">
              <PaginationControl
                currentPage={page + 1}
                totalPages={Math.ceil(total / ATTENTION_PAGE_SIZE)}
                onPageChange={(p) => onPageChange(p - 1)}
                hasNext={(page + 1) * ATTENTION_PAGE_SIZE < total}
                hasPrev={page > 0}
                totalCount={total}
              />
            </div>
          )}
        </>
      )}
    </section>
  )
}
