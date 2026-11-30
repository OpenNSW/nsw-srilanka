import { useEffect, useRef, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { ROUTES } from '@/constants'
import { useMutation } from '@/hooks/useMutation'
import { useQuery, type UseQueryResult } from '@/hooks/useQuery'
import { isAgencyMode } from '@/features/case/mode'
import type { FetchError } from '@/features/admin/components/engine/shared'
import type { SearchStatus } from '@/features/admin/components/search/ConsignmentSearchCard'
import { startOfLocalDay } from '@/features/admin/components/dashboard/format'
import type { DebuggerOrigin } from '@/features/admin/debuggerBack'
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
  // Resolves to the consignment (a case in agency mode), or null when there is none with that
  // ID; rejects when the lookup fails.
  lookup: (id: string) => Promise<AdminConsignmentDetail | null>
  isPending: boolean
}

// A one-off lookup by ID, for the admin search to check an ID exists before opening the
// debugger.
export function useAdminConsignmentLookup(): UseAdminConsignmentLookupResult {
  const { mutate, isPending } = useMutation((id: string) => fetchAdminDetail(id))
  return { lookup: mutate, isPending }
}

export interface UseAdminIdSearchResult {
  // Looks the ID up (trimmed) and opens its debugger when it exists.
  search: (id: string) => void
  // Looks the last searched ID up again.
  retry: () => void
  // Back to idle, for when the ID is edited.
  reset: () => void
  status: SearchStatus
  isPending: boolean
}

// The admin ID search, shared by the search screen and the dashboard's quick-find card. A search
// looks the ID up first, so a missing ID or a failed lookup is reported where it was typed; a
// found one opens the debugger, at /admin/consignments/{id} in TNSW or /admin/cases/{id} in an
// agency. origin, when given, is passed to the debugger as location state, so its back button
// returns to the screen the search was made on (see debuggerBack).
export function useAdminIdSearch(origin?: DebuggerOrigin): UseAdminIdSearchResult {
  const navigate = useNavigate()
  const { lookup, isPending } = useAdminConsignmentLookup()
  const [status, setStatus] = useState<SearchStatus>('idle')
  const lastIdRef = useRef('')
  // Set while a lookup runs, so a second submit before the re-render can't start another.
  const inFlightRef = useRef(false)
  // False once the screen unmounts, so a lookup that settles later leaves it alone.
  const mountedRef = useRef(true)
  useEffect(() => {
    mountedRef.current = true
    return () => {
      mountedRef.current = false
    }
  }, [])

  async function run(id: string) {
    if (inFlightRef.current) return
    inFlightRef.current = true
    lastIdRef.current = id
    setStatus('idle')
    try {
      const found = await lookup(id)
      if (!mountedRef.current) return
      // Encoded so an ID like "a/b" can't open another route.
      if (found) void navigate(ROUTES.ADMIN_CONSIGNMENT(encodeURIComponent(id)), { state: origin })
      else setStatus('notFound')
    } catch {
      if (mountedRef.current) setStatus('error')
    } finally {
      inFlightRef.current = false
    }
  }

  return {
    search: (id) => void run(id.trim()),
    retry: () => void run(lastIdRef.current),
    reset: () => setStatus('idle'),
    status,
    isPending,
  }
}

export interface UseDashboardSummaryResult {
  summary: DashboardSummary | null
  // No result yet: the first load, or a retry after a failure.
  loading: boolean
  error: boolean
  // Any load in flight, including a refresh that keeps the current figures on screen.
  isFetching: boolean
  // When the figures on screen arrived, for the header's "Updated hh:mm".
  fetchedAt: Date | null
  refetch: () => void
}

// The dashboard's KPI tiles. "Today" starts at the admin's local midnight; the key changes with
// the day, so a dashboard left open past midnight reloads for the new day.
export function useDashboardSummary(): UseDashboardSummaryResult {
  const since = startOfLocalDay(new Date()).toISOString()
  const query = useQuery(['admin-dashboard-summary', since], async (signal) => ({
    summary: await getDashboardSummary(since, signal),
    fetchedAt: new Date(),
  }))

  return {
    summary: query.data?.summary ?? null,
    loading: query.status === 'pending',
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
  refetch: () => void
}

// A page of the dashboard's needs-attention list, page counting from 0.
export function useDashboardAttention(page: number): UseDashboardAttentionResult {
  const offset = page * ATTENTION_PAGE_SIZE
  const query = useQuery(
    ['admin-dashboard-attention', offset],
    (signal) => getDashboardAttention({ offset, limit: ATTENTION_PAGE_SIZE }, signal),
    { keepPreviousData: true },
  )

  return {
    page: query.data ?? null,
    loading: query.status === 'pending',
    error: query.status === 'error',
    isFetching: query.isFetching,
    refetch: () => void query.refetch(),
  }
}
