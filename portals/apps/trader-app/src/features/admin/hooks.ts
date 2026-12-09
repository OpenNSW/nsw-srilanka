import { useCallback, useEffect, useRef, useState } from 'react'
import type { LookupStatus } from '@portals/ui'
import { useMutation } from '@/hooks/useMutation'
import { useQuery, type UseQueryResult } from '@/hooks/useQuery'
import { isAgencyMode } from '@/features/case/mode'
import type { FetchError } from '@/features/admin/components/engine/shared'
import { startOfLocalDay } from '@/features/admin/components/dashboard/format'
import {
  forceParkNode,
  getCaseForAdmin,
  getConsignmentForAdmin,
  getDashboardAttention,
  getDashboardSummary,
  getTaskWorkflowEngineStatus,
  getWorkflowEngineStatus,
  resolveAdminIntervention,
} from '@/features/admin/service'
import type {
  AdminConsignmentDetail,
  AdminWorkflowKind,
  DashboardAttentionPage,
  DashboardSummary,
  EngineStatus,
} from '@/features/admin/types'

// getConsignmentForAdmin in TNSW, getCaseForAdmin in an agency: the same AdminConsignmentDetail
// shape either way (see getCaseForAdmin), minus the trade-only fields.
const fetchAdminDetail = isAgencyMode ? getCaseForAdmin : getConsignmentForAdmin

// A flow and a child branch are both read through the workflows route; a task workflow is a
// separate ID space with its own route.
const ENGINE_STATUS_FETCHER: Record<
  AdminWorkflowKind,
  (workflowId: string, signal: AbortSignal) => Promise<EngineStatus | null>
> = {
  workflow: getWorkflowEngineStatus,
  task: getTaskWorkflowEngineStatus,
}

// The admin fetchers resolve to null on a 404: null is notFound, a rejection is loadFailed.
function fetchErrorOf<T>(query: UseQueryResult<T | null>): FetchError {
  if (query.status === 'error') return 'loadFailed'
  if (query.status === 'success' && query.data === null) return 'notFound'
  return null
}

export interface UseAdminConsignmentResult {
  consignment: AdminConsignmentDetail | null
  error: FetchError
  // No result yet: the first load, or a retry after a failure.
  loading: boolean
  refetch: () => void
}

// The consignment (or an agency's case) the debugger shows. A new ID drops the old one's data.
export function useAdminConsignment(consignmentId: string | undefined): UseAdminConsignmentResult {
  const query = useQuery(consignmentId ? ['admin-consignment', consignmentId] : null, (signal) =>
    fetchAdminDetail(consignmentId!, signal),
  )

  return {
    consignment: query.data ?? null,
    error: fetchErrorOf(query),
    loading: query.status === 'pending',
    refetch: () => void query.refetch(),
  }
}

export interface UseEngineStatusOptions {
  enabled?: boolean
  // Part of the query key: a new value reloads from scratch.
  attempt?: number
}

export interface UseEngineStatusResult {
  status: EngineStatus | null
  error: FetchError
  // No result yet: the first load, or a retry after a failure.
  loading: boolean
  // Any load in flight, including a refresh.
  isFetching: boolean
  refetch: () => void
}

// One workflow instance's raw engine state. An empty workflowId never loads.
export function useEngineStatus(
  workflowId: string,
  kind: AdminWorkflowKind,
  { enabled = true, attempt = 0 }: UseEngineStatusOptions = {},
): UseEngineStatusResult {
  const query = useQuery(
    workflowId ? ['admin-engine-status', kind, workflowId, attempt] : null,
    (signal) => ENGINE_STATUS_FETCHER[kind](workflowId, signal),
    { enabled },
  )

  return {
    status: query.data ?? null,
    error: fetchErrorOf(query),
    loading: query.status === 'pending',
    isFetching: query.isFetching,
    refetch: () => void query.refetch(),
  }
}

// See forceParkNode. mutate rejects on failure; error keeps it until the next attempt.
export function useForcePark() {
  return useMutation(forceParkNode)
}

// See resolveAdminIntervention. mutate rejects on failure; error keeps it until the next attempt.
export function useResolveAdminIntervention() {
  return useMutation(resolveAdminIntervention)
}

export interface UseAdminConsignmentLookupResult {
  // Looks the ID up; onFound gets what the server returned if it exists, else status reports
  // why not.
  search: (id: string) => void
  // Looks the last ID up again.
  retry: () => void
  // Back to idle, e.g. once the ID is edited.
  clear: () => void
  status: LookupStatus
  isPending: boolean
}

// The admin search: looks an ID up before the debugger opens, so a missing ID or a failed
// lookup is reported on the search screen. A new search cancels the one before it, and leaving
// the screen cancels the one in flight, so onFound only ever runs for the latest search while
// the screen is open.
export function useAdminConsignmentLookup(
  onFound: (detail: AdminConsignmentDetail) => void,
): UseAdminConsignmentLookupResult {
  const [status, setStatus] = useState<LookupStatus>('idle')
  const [isPending, setIsPending] = useState(false)
  const controllerRef = useRef<AbortController | null>(null)
  const lastIdRef = useRef('')
  const onFoundRef = useRef(onFound)
  useEffect(() => {
    onFoundRef.current = onFound
  })
  useEffect(() => () => controllerRef.current?.abort(), [])

  const search = useCallback((id: string) => {
    controllerRef.current?.abort()
    const controller = new AbortController()
    controllerRef.current = controller
    lastIdRef.current = id
    setStatus('idle')
    setIsPending(true)

    void fetchAdminDetail(id, controller.signal)
      .then((detail) => {
        if (controller.signal.aborted) return
        if (detail) onFoundRef.current(detail)
        else setStatus('notFound')
      })
      .catch(() => {
        if (!controller.signal.aborted) setStatus('error')
      })
      .finally(() => {
        if (!controller.signal.aborted) setIsPending(false)
      })
  }, [])

  const retry = useCallback(() => search(lastIdRef.current), [search])
  const clear = useCallback(() => setStatus('idle'), [])

  return { search, retry, clear, status, isPending }
}

export interface UseDashboardSummaryResult {
  // Null until the first load succeeds: the tiles show skeletons until then.
  summary: DashboardSummary | null
  error: boolean
  // Any load in flight, including a refresh that keeps the current figures on screen.
  isFetching: boolean
  // When the figures on screen arrived, for the header's "Updated hh:mm".
  fetchedAt: Date | null
  refetch: () => void
}

// The dashboard's KPI tiles. "Today" starts at the admin's local midnight, worked out again on
// each render. Nothing re-renders at midnight, so a dashboard left open overnight keeps the
// previous day's counts until the next Refresh loads the new day.
export function useDashboardSummary(): UseDashboardSummaryResult {
  const since = startOfLocalDay(new Date()).toISOString()
  const query = useQuery(['admin-dashboard-summary', since], async (signal) => ({
    summary: await getDashboardSummary(since, signal),
    fetchedAt: new Date(),
  }))

  return {
    summary: query.data?.summary ?? null,
    error: query.status === 'error',
    isFetching: query.isFetching,
    fetchedAt: query.data?.fetchedAt ?? null,
    refetch: () => void query.refetch(),
  }
}

// How many needs-attention items the dashboard shows at a time.
export const ATTENTION_PAGE_SIZE = 10

export interface UseDashboardAttentionResult {
  // The page on screen: while the next page loads, still the previous one.
  page: DashboardAttentionPage | null
  // No result yet: the first load, or a retry after a failure.
  loading: boolean
  error: boolean
  isFetching: boolean
  // When the page on screen arrived, for the dashboard's "Updated hh:mm".
  fetchedAt: Date | null
  refetch: () => void
}

// A page of the dashboard's needs-attention list, page counting from 0.
export function useDashboardAttention(page: number): UseDashboardAttentionResult {
  const offset = page * ATTENTION_PAGE_SIZE
  const query = useQuery(
    ['admin-dashboard-attention', offset],
    async (signal) => ({
      page: await getDashboardAttention({ offset, limit: ATTENTION_PAGE_SIZE }, signal),
      fetchedAt: new Date(),
    }),
    { keepPreviousData: true },
  )

  return {
    page: query.data?.page ?? null,
    loading: query.status === 'pending',
    error: query.status === 'error',
    isFetching: query.isFetching,
    fetchedAt: query.data?.fetchedAt ?? null,
    refetch: () => void query.refetch(),
  }
}
